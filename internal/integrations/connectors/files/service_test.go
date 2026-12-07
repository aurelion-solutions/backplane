// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

var testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// memRepo keeps messages in memory, with the rule the table holds: a
// message's id is kept once.
type memRepo struct{ kept []*Message }

func (r *memRepo) Keep(_ context.Context, _ bun.IDB, messages []*Message) (int, error) {
	n := 0
	for _, m := range messages {
		known := false
		for _, k := range r.kept {
			known = known || k.ID == m.ID
		}
		if known {
			continue
		}
		m.Seq = int64(len(r.kept) + 1)
		r.kept = append(r.kept, m)
		n++
	}
	return n, nil
}

func (r *memRepo) List(_ context.Context, after int64, limit int) ([]*Message, error) {
	out := []*Message{}
	for _, m := range r.kept {
		if m.Seq > after && len(out) < limit {
			out = append(out, m)
		}
	}
	return out, nil
}

// registry is the connector registry: who is registered, with which key.
type registry map[string]*connectors.ConnectorInstance

func (r registry) GetByInstanceID(_ context.Context, id string) (*connectors.ConnectorInstance, error) {
	if inst, ok := r[id]; ok {
		return inst, nil
	}
	return nil, connectors.ErrInstanceNotFound
}

// agent signs as a registered agent does: with the key derived from
// its registration's secret.
type agent struct {
	name string
	key  ed25519.PrivateKey
}

func newAgent(t *testing.T, name string, fill byte) agent {
	t.Helper()
	seed, err := hkdf.Key(sha256.New, bytes.Repeat([]byte{fill}, wire.SecretSize), nil, "aurelion connector signing", ed25519.SeedSize)
	if err != nil {
		t.Fatal(err)
	}
	return agent{name: name, key: ed25519.NewKeyFromSeed(seed)}
}

func (a agent) instance() *connectors.ConnectorInstance {
	return &connectors.ConnectorInstance{InstanceID: a.name, SigningKey: a.key.Public().(ed25519.PublicKey)}
}

// says is a message of the agent's: of the type, under the id, as from.
func (a agent) says(t *testing.T, typ, id, from, body string) []byte {
	t.Helper()
	raw, err := wire.Sign(wire.Envelope{
		Type: typ, ID: id, CorrelationID: id, From: from, To: wire.Center,
		At: testNow.Add(-time.Hour), Body: json.RawMessage(body),
	}, a.key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

const (
	first  = "019b0000-0000-7000-8000-000000000001"
	second = "019b0000-0000-7000-8000-000000000002"
)

func newService(t *testing.T) (*Service, *memRepo, agent, agent) {
	t.Helper()
	web := newAgent(t, "agent.web-1", 0x01)
	db := newAgent(t, "agent.db-1", 0x02)
	repo := &memRepo{}
	svc := NewService(repo, registry{web.name: web.instance(), db.name: db.instance()}, func() time.Time { return testNow })
	return svc, repo, web, db
}

func TestAMessageSignedByItsAgentIsOpenedHoweverLongItWaited(t *testing.T) {
	svc, _, web, _ := newService(t)
	raw := web.says(t, wire.TypeFiles, first, web.name, `{"machine":"linux:abc:machine"}`)

	source, record, err := svc.Open(t.Context(), raw)
	if err != nil {
		t.Fatal(err)
	}
	if source != web.name || record["external_id"] != first {
		t.Fatalf("source %q record %v", source, record)
	}
}

func TestAMessageThatIsNotItsAgentsIsRefused(t *testing.T) {
	svc, _, web, db := newService(t)
	stranger := newAgent(t, "agent.nobody", 0x03)
	for name, raw := range map[string][]byte{
		"signed with another agent's key": db.says(t, wire.TypeFiles, first, web.name, `{}`),
		"from a name nobody registered":   stranger.says(t, wire.TypeFiles, first, stranger.name, `{}`),
		"not a files message":             web.says(t, wire.TypeHeartbeat, first, web.name, `{}`),
		"not an envelope":                 []byte(`{"external_id":"x"}`),
	} {
		if _, _, err := svc.Open(t.Context(), raw); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMessagesAreKeptOnceInTheOrderSentAndAForgedRecordIsNot(t *testing.T) {
	svc, repo, web, db := newService(t)
	record := func(raw []byte) map[string]any {
		return map[string]any{"external_id": "any", "envelope": string(raw)}
	}
	later := record(web.says(t, wire.TypeFiles, second, web.name, `{"kind":"changes"}`))
	earlier := record(web.says(t, wire.TypeFiles, first, web.name, `{"kind":"snapshot"}`))
	forged := record(db.says(t, wire.TypeFiles, first, web.name, `{"kind":"forged"}`))

	kept, refused, err := svc.Keep(t.Context(), nil, []map[string]any{later, forged, earlier, {"external_id": "bare"}})
	if err != nil {
		t.Fatal(err)
	}
	if kept != 2 || refused != 2 {
		t.Fatalf("kept %d refused %d", kept, refused)
	}
	if repo.kept[0].ID.String() != first || repo.kept[1].ID.String() != second {
		t.Fatalf("order %s, %s", repo.kept[0].ID, repo.kept[1].ID)
	}
	if repo.kept[0].Connector != web.name || string(repo.kept[0].Body) != `{"kind":"snapshot"}` {
		t.Fatalf("kept %+v", repo.kept[0])
	}

	if kept, _, _ := svc.Keep(t.Context(), nil, []map[string]any{later}); kept != 0 {
		t.Fatalf("the same message was kept again")
	}
}

func TestAReaderGetsWhatIsAfterThePlaceItStoppedAt(t *testing.T) {
	svc, _, web, _ := newService(t)
	for _, id := range []string{first, second} {
		raw := web.says(t, wire.TypeFiles, id, web.name, `{"kind":"changes"}`)
		if _, _, err := svc.Keep(t.Context(), nil, []map[string]any{{"envelope": string(raw)}}); err != nil {
			t.Fatal(err)
		}
	}
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), svc)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	rec := get("/api/v0/connector-files?after=1")
	var got []MessageWire
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(got) != 1 || got[0].Seq != 2 || got[0].ID != second ||
		got[0].Connector != web.name || string(got[0].Body) != `{"kind":"changes"}` {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if rec := get("/api/v0/connector-files?after=soon"); rec.Code != http.StatusBadRequest {
		t.Fatalf("status %d", rec.Code)
	}
}
