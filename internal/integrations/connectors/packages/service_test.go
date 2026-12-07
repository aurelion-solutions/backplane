// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
)

var testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

var centerKey = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x42}, ed25519.SeedSize))

// memRepo keeps packages in memory, with the rules the Postgres
// repository holds in SQL.
type memRepo struct {
	kept    map[string]*Package
	content map[string][]byte
	err     error
}

func (r *memRepo) Add(_ context.Context, p *Package, content []byte) error {
	if _, ok := r.kept[p.SHA256]; !ok {
		r.kept[p.SHA256], r.content[p.SHA256] = p, content
	}
	return nil
}
func (r *memRepo) Get(_ context.Context, sha string) (*Package, error) {
	if p, ok := r.kept[sha]; ok {
		return p, nil
	}
	return nil, ErrPackageNotFound
}
func (r *memRepo) List(context.Context) ([]*Package, error) {
	out := []*Package{}
	for _, p := range r.kept {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (r *memRepo) Content(_ context.Context, sha string) ([]byte, error) {
	if r.err != nil {
		return nil, r.err
	}
	if c, ok := r.content[sha]; ok {
		return c, nil
	}
	return nil, ErrPackageNotFound
}
func (r *memRepo) Delete(_ context.Context, sha string) error {
	if _, ok := r.kept[sha]; !ok {
		return ErrPackageNotFound
	}
	delete(r.kept, sha)
	delete(r.content, sha)
	return nil
}

type registry map[string]*connectors.ConnectorInstance

func (r registry) GetByInstanceID(_ context.Context, id string) (*connectors.ConnectorInstance, error) {
	if inst, ok := r[id]; ok {
		return inst, nil
	}
	return nil, connectors.ErrInstanceNotFound
}

// line is the broker: what went to which instance.
type line struct {
	to   []string
	sent [][]byte
}

func (l *line) Publish(_ context.Context, connector, instance string, raw []byte) error {
	l.to = append(l.to, connector+"."+instance)
	l.sent = append(l.sent, raw)
	return nil
}

type fixture struct {
	svc  *Service
	repo *memRepo
	line *line
	key  ed25519.PrivateKey // the connector linux.msk-1's
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		repo: &memRepo{kept: map[string]*Package{}, content: map[string][]byte{}},
		line: &line{},
		key:  ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x07}, ed25519.SeedSize)),
	}
	reg := registry{"linux.msk-1": {InstanceID: "linux.msk-1", SigningKey: f.key.Public().(ed25519.PublicKey)}}
	svc, err := NewService(f.repo, reg, f.line, centerKey, func() time.Time { return testNow })
	if err != nil {
		t.Fatal(err)
	}
	f.svc = svc
	return f
}

// fetch is a fetch as a connector signs it.
func fetch(t *testing.T, from string, key ed25519.PrivateKey, typ, sha string, at time.Time) []byte {
	t.Helper()
	body, err := json.Marshal(wire.Fetch{SHA256: sha, Instance: "host-a"})
	if err != nil {
		t.Fatal(err)
	}
	task := "019b0000-0000-7000-8000-000000000001"
	raw, err := wire.Sign(wire.Envelope{
		Type: typ, ID: wire.NewID(), CorrelationID: "story-1", CausationID: &task,
		From: from, To: wire.Center, At: at, Body: body,
	}, key)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// parts reads what was sent as the connector would: only what the
// backplane signed for it, in the story of its fetch.
func (f *fixture) parts(t *testing.T) []wire.PackagePart {
	t.Helper()
	var out []wire.PackagePart
	for _, raw := range f.line.sent {
		env, err := wire.Read(raw, wire.Center, "linux.msk-1", centerKey.Public().(ed25519.PublicKey), testNow)
		if err != nil {
			t.Fatalf("the connector does not trust the part: %v", err)
		}
		if env.Type != wire.TypePackage || env.CorrelationID != "story-1" {
			t.Fatalf("a part of type %q in story %q", env.Type, env.CorrelationID)
		}
		var p wire.PackagePart
		if err := json.Unmarshal(env.Body, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func TestAPackageAskedForComesBackWholeInPartsToTheInstanceThatAsked(t *testing.T) {
	f := newFixture(t)
	content := bytes.Repeat([]byte("agent"), (2*PartBytes+17)/5+1)
	kept, err := f.svc.Add(t.Context(), "agent_0.2.0_amd64.deb", content)
	if err != nil {
		t.Fatal(err)
	}

	sent, err := f.svc.Answer(t.Context(), fetch(t, "linux.msk-1", f.key, wire.TypeFetch, kept.SHA256, testNow))
	if err != nil {
		t.Fatal(err)
	}
	if sent.Parts != 3 || sent.Instance != "host-a" {
		t.Fatalf("sent %+v", sent)
	}
	var whole []byte
	for i, p := range f.parts(t) {
		if p.Part != i+1 || p.Parts != 3 || p.SHA256 != kept.SHA256 || len(p.Data) > PartBytes {
			t.Fatalf("part %d: %d of %d, %d bytes", i, p.Part, p.Parts, len(p.Data))
		}
		if f.line.to[i] != "linux.msk-1.host-a" {
			t.Fatalf("part %d went to %s", i, f.line.to[i])
		}
		whole = append(whole, p.Data...)
	}
	sum := sha256.Sum256(whole)
	if hex.EncodeToString(sum[:]) != kept.SHA256 || int64(len(whole)) != kept.Size {
		t.Fatal("what came back is not what was kept")
	}
}

func TestAPackageThatIsNotKeptIsAnsweredAtOnceWithNoParts(t *testing.T) {
	f := newFixture(t)
	sha := hex.EncodeToString(bytes.Repeat([]byte{0xab}, 32))
	sent, err := f.svc.Answer(t.Context(), fetch(t, "linux.msk-1", f.key, wire.TypeFetch, sha, testNow))
	if err != nil {
		t.Fatal(err)
	}
	parts := f.parts(t)
	if sent.Parts != 0 || len(parts) != 1 || parts[0].Part != 0 || parts[0].Parts != 0 || parts[0].SHA256 != sha {
		t.Fatalf("sent %+v, parts %+v", sent, parts)
	}
}

func TestAFetchThatMustNotBeAnsweredSendsNothing(t *testing.T) {
	stranger := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x09}, ed25519.SeedSize))
	sha := hex.EncodeToString(bytes.Repeat([]byte{0xab}, 32))
	cases := map[string]func(t *testing.T, f *fixture) []byte{
		"from a name nobody registered": func(t *testing.T, _ *fixture) []byte {
			return fetch(t, "ghost", stranger, wire.TypeFetch, sha, testNow)
		},
		"signed with another key": func(t *testing.T, _ *fixture) []byte {
			return fetch(t, "linux.msk-1", stranger, wire.TypeFetch, sha, testNow)
		},
		"sent too long ago": func(t *testing.T, f *fixture) []byte {
			return fetch(t, "linux.msk-1", f.key, wire.TypeFetch, sha, testNow.Add(-wire.MaxSkew-time.Second))
		},
		"a result, not a fetch": func(t *testing.T, f *fixture) []byte {
			return fetch(t, "linux.msk-1", f.key, wire.TypeResult, sha, testNow)
		},
		"naming no hash": func(t *testing.T, f *fixture) []byte {
			return fetch(t, "linux.msk-1", f.key, wire.TypeFetch, "../../etc/passwd", testNow)
		},
		"not an envelope": func(*testing.T, *fixture) []byte { return []byte("{") },
	}
	for name, make := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			if _, err := f.svc.Answer(t.Context(), make(t, f)); !errors.Is(err, ErrFetchRefused) {
				t.Fatalf("got %v", err)
			}
			if len(f.line.sent) != 0 {
				t.Fatal("something was sent")
			}
		})
	}
}

func TestAStoreThatIsAwayIsAnErrorNotAPackageThatIsNotKept(t *testing.T) {
	f := newFixture(t)
	f.repo.err = errors.New("the database is away")
	sha := hex.EncodeToString(bytes.Repeat([]byte{0xab}, 32))
	_, err := f.svc.Answer(t.Context(), fetch(t, "linux.msk-1", f.key, wire.TypeFetch, sha, testNow))
	if err == nil || errors.Is(err, ErrFetchRefused) || len(f.line.sent) != 0 {
		t.Fatalf("got %v, sent %d", err, len(f.line.sent))
	}
}

func TestTheSameContentAddedTwiceIsKeptOnceUnderItsFirstName(t *testing.T) {
	f := newFixture(t)
	first, err := f.svc.Add(t.Context(), "agent.deb", []byte("content"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.Add(t.Context(), "renamed.deb", []byte("content"))
	if err != nil {
		t.Fatal(err)
	}
	all, err := f.svc.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || second.SHA256 != first.SHA256 || second.Name != "agent.deb" {
		t.Fatalf("kept %d, second %+v", len(all), second)
	}
}

func TestAFileThatCannotBeKeptIsTurnedAway(t *testing.T) {
	f := newFixture(t)
	cases := map[string]struct {
		name    string
		content []byte
	}{
		"no name":            {"  ", []byte("x")},
		"a path, not a name": {"../agent.deb", []byte("x")},
		"no content":         {"agent.deb", nil},
		"too large":          {"agent.deb", make([]byte, MaxBytes+1)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := f.svc.Add(t.Context(), tc.name, tc.content); !errors.Is(err, ErrInvalidPackage) {
				t.Fatalf("got %v", err)
			}
		})
	}
	if len(f.repo.kept) != 0 {
		t.Fatal("something was kept")
	}
}
