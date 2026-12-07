// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/google/uuid"
)

type memRepo struct {
	rows map[string]*ConnectorInstance
}

func newMemRepo() *memRepo { return &memRepo{rows: map[string]*ConnectorInstance{}} }

func (r *memRepo) GetByInstanceID(_ context.Context, id string) (*ConnectorInstance, error) {
	if row, ok := r.rows[id]; ok {
		return row, nil
	}
	return nil, ErrInstanceNotFound
}
func (r *memRepo) List(_ context.Context) ([]*ConnectorInstance, error) {
	out := make([]*ConnectorInstance, 0, len(r.rows))
	for _, v := range r.rows {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].InstanceID < out[j].InstanceID })
	return out, nil
}
func (r *memRepo) ListOnline(ctx context.Context, now time.Time) ([]*ConnectorInstance, error) {
	all, _ := r.List(ctx)
	out := make([]*ConnectorInstance, 0, len(all))
	for _, v := range all {
		if v.IsOnlineAt(now) {
			out = append(out, v)
		}
	}
	return out, nil
}
func (r *memRepo) Register(_ context.Context, id string, signing, sealing []byte, tags []string, now time.Time) (*ConnectorInstance, error) {
	row, ok := r.rows[id]
	if !ok {
		row = &ConnectorInstance{ID: uuid.New(), InstanceID: id, Tags: []string{}, CreatedAt: now}
		r.rows[id] = row
	}
	if tags != nil {
		row.Tags = tags
	}
	row.SigningKey, row.SealingKey = signing, sealing
	row.LastSeenAt = time.Time{}
	row.UpdatedAt = now
	return row, nil
}
func (r *memRepo) SetTags(_ context.Context, id string, tags []string, now time.Time) (*ConnectorInstance, error) {
	row, ok := r.rows[id]
	if !ok {
		return nil, ErrInstanceNotFound
	}
	row.Tags, row.UpdatedAt = tags, now
	return row, nil
}
func (r *memRepo) RecordHeartbeat(_ context.Context, id string, facts HeartbeatFacts, now time.Time) (*ConnectorInstance, error) {
	row, ok := r.rows[id]
	if !ok {
		return nil, ErrInstanceNotFound
	}
	row.Kind, row.Software, row.Operations, row.Target = facts.Kind, facts.Software, facts.Operations, facts.Target
	row.LastSeenAt, row.UpdatedAt = now, now
	return row, nil
}
func (r *memRepo) Alive(context.Context, string, time.Time) ([]string, error) { return nil, nil }
func (r *memRepo) Delete(_ context.Context, id string) error {
	if _, ok := r.rows[id]; !ok {
		return ErrInstanceNotFound
	}
	delete(r.rows, id)
	return nil
}

var testNow = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

func centerPublic() ed25519.PublicKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x42}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
}

func newTestService(t *testing.T) (*Service, *memRepo) {
	t.Helper()
	repo := newMemRepo()
	svc, err := NewService(repo, centerPublic(), func() time.Time { return testNow })
	if err != nil {
		t.Fatal(err)
	}
	return svc, repo
}

// fakeConnector is the connector's side of a registration: it holds the
// registration string and does with it what a real connector does.
type fakeConnector struct {
	name    string
	signing ed25519.PrivateKey
	keys    wire.ConnectorKeys
}

func connectorFrom(t *testing.T, registration string) fakeConnector {
	t.Helper()
	parsed, err := wire.ParseRegistration(registration)
	if err != nil {
		t.Fatal(err)
	}
	seed, err := hkdf.Key(sha256.New, parsed.Secret, nil, "aurelion connector signing", ed25519.SeedSize)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := wire.DeriveConnectorKeys(parsed.Secret)
	if err != nil {
		t.Fatal(err)
	}
	return fakeConnector{name: parsed.Name, signing: ed25519.NewKeyFromSeed(seed), keys: keys}
}

func (c fakeConnector) message(t *testing.T, typ string, body any) []byte {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	out, err := wire.Sign(wire.Envelope{
		Type: typ, ID: wire.NewID(), CorrelationID: wire.NewID(),
		From: c.name, To: wire.Center, At: testNow, Body: raw,
	}, c.signing)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (c fakeConnector) heartbeat(t *testing.T) []byte {
	return c.message(t, wire.TypeHeartbeat, wire.Heartbeat{
		Kind: "linux", Software: "0.2.0", Operations: []string{"collect"},
		SigningKey: c.keys.SigningBase64(), SealingKey: c.keys.SealingBase64(),
	})
}

func TestARegisteredConnectorComesOnlineWithItsFirstSignedHeartbeat(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()

	inst, registration, err := svc.Register(ctx, "linux.msk-1", []string{"linux", "msk"})
	if err != nil {
		t.Fatal(err)
	}
	if inst.IsOnlineAt(testNow) {
		t.Fatal("online before any heartbeat")
	}
	if _, err := svc.SelectFor(ctx, []string{"linux"}, "collect"); !errors.Is(err, ErrNoMatchingInstance) {
		t.Fatalf("chosen before any heartbeat: %v", err)
	}

	got, err := svc.AcceptHeartbeat(ctx, connectorFrom(t, registration).heartbeat(t))
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsOnlineAt(testNow) || got.Kind != "linux" || got.Software != "0.2.0" ||
		len(got.Tags) != 2 || len(got.Operations) != 1 {
		t.Fatalf("recorded %+v", got)
	}
	pick, err := svc.SelectFor(ctx, []string{"msk", "linux"}, "collect")
	if err != nil || pick.InstanceID != "linux.msk-1" {
		t.Fatalf("selected %+v, %v", pick, err)
	}
}

func TestAConnectorCannotGiveItselfTags(t *testing.T) {
	// Whoever holds a registration may not widen what it is sent: a
	// connector registered for Jira that says it is for AD gets no AD task.
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, err := svc.Register(ctx, "jira.partner", []string{"jira"})
	if err != nil {
		t.Fatal(err)
	}
	c := connectorFrom(t, registration)
	raw := c.message(t, wire.TypeHeartbeat, map[string]any{
		"kind": "jira", "software": "1.0.0", "tags": []string{"microsoft_ad"}, "operations": []string{"list_accounts"},
		"signingKey": c.keys.SigningBase64(), "sealingKey": c.keys.SealingBase64(),
	})

	got, err := svc.AcceptHeartbeat(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Tags) != 1 || got.Tags[0] != "jira" {
		t.Fatalf("its tags became %q", got.Tags)
	}
	if pick, err := svc.SelectFor(ctx, []string{"microsoft_ad"}, "list_accounts"); !errors.Is(err, ErrNoMatchingInstance) {
		t.Fatalf("an AD task would go to %+v, %v", pick, err)
	}
	if pick, err := svc.SelectFor(ctx, []string{"jira"}, "list_accounts"); err != nil || pick.InstanceID != "jira.partner" {
		t.Fatalf("a Jira task would go to %+v, %v", pick, err)
	}
}

func TestTagsAreChangedWithoutRegisteringAgain(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	c := connectorFrom(t, registration)
	if _, err := svc.AcceptHeartbeat(ctx, c.heartbeat(t)); err != nil {
		t.Fatal(err)
	}

	got, err := svc.SetTags(ctx, "linux.msk-1", []string{" linux", "msk", "linux"})
	if err != nil || len(got.Tags) != 2 || got.Tags[1] != "msk" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := svc.AcceptHeartbeat(ctx, c.heartbeat(t)); err != nil {
		t.Fatalf("the registration stopped working: %v", err)
	}
	if _, err := svc.SetTags(ctx, "linux.nobody", []string{"linux"}); !errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("tags for a name nobody registered: %v", err)
	}
}

func TestRegisteringANameAgainKeepsItsTagsUnlessNewOnesAreGiven(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	if _, _, err := svc.Register(ctx, "linux.msk-1", []string{"linux", "msk"}); err != nil {
		t.Fatal(err)
	}
	again, _, err := svc.Register(ctx, "linux.msk-1", nil)
	if err != nil || len(again.Tags) != 2 {
		t.Fatalf("registered again with no tags named: %+v, %v", again, err)
	}
	again, _, err = svc.Register(ctx, "linux.msk-1", []string{"spb"})
	if err != nil || len(again.Tags) != 1 || again.Tags[0] != "spb" {
		t.Fatalf("registered again with new tags: %+v, %v", again, err)
	}
}

func TestAHeartbeatFromANameNobodyRegisteredIsRefused(t *testing.T) {
	svc, repo := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	stranger := connectorFrom(t, registration)
	stranger.name = "linux.rogue"

	if _, err := svc.AcceptHeartbeat(ctx, stranger.heartbeat(t)); !errors.Is(err, ErrHeartbeatRefused) {
		t.Fatalf("got %v", err)
	}
	if len(repo.rows) != 1 {
		t.Fatal("a heartbeat registered a connector")
	}
}

func TestAHeartbeatSignedWithAnotherKeyIsRefused(t *testing.T) {
	// Someone with write access to the broker, without the registration.
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	impostor := connectorFrom(t, registration)
	impostor.signing = ed25519.NewKeyFromSeed(bytes.Repeat([]byte{0x66}, ed25519.SeedSize))

	if _, err := svc.AcceptHeartbeat(ctx, impostor.heartbeat(t)); !errors.Is(err, ErrHeartbeatRefused) {
		t.Fatalf("got %v", err)
	}
	if inst, _ := svc.Get(ctx, "linux.msk-1"); inst.IsOnlineAt(testNow) {
		t.Fatal("the impostor brought it online")
	}
}

func TestAHeartbeatAnnouncingOtherKeysIsRefused(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	c := connectorFrom(t, registration)
	other, _ := wire.DeriveConnectorKeys(bytes.Repeat([]byte{0x09}, wire.SecretSize))
	c.keys.Sealing = other.Sealing

	if _, err := svc.AcceptHeartbeat(ctx, c.heartbeat(t)); !errors.Is(err, ErrHeartbeatRefused) {
		t.Fatalf("got %v", err)
	}
}

func TestASignedMessageThatIsNotAHeartbeatIsRefused(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	c := connectorFrom(t, registration)

	raw := c.message(t, wire.TypeResult, map[string]string{"status": "ok"})
	if _, err := svc.AcceptHeartbeat(ctx, raw); !errors.Is(err, ErrHeartbeatRefused) {
		t.Fatalf("got %v", err)
	}
}

func TestRegisteringANameAgainCutsOffTheOldRegistration(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, first, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	old := connectorFrom(t, first)
	if _, err := svc.AcceptHeartbeat(ctx, old.heartbeat(t)); err != nil {
		t.Fatal(err)
	}

	inst, second, err := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	if err != nil {
		t.Fatal(err)
	}
	if inst.IsOnlineAt(testNow) {
		t.Fatal("still online on the old registration's word")
	}
	if _, err := svc.AcceptHeartbeat(ctx, old.heartbeat(t)); !errors.Is(err, ErrHeartbeatRefused) {
		t.Fatalf("the old registration still works: %v", err)
	}
	if _, err := svc.AcceptHeartbeat(ctx, connectorFrom(t, second).heartbeat(t)); err != nil {
		t.Fatalf("the new registration does not work: %v", err)
	}
}

func TestARemovedConnectorIsNoLongerHeard(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})

	if err := svc.Remove(ctx, "linux.msk-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AcceptHeartbeat(ctx, connectorFrom(t, registration).heartbeat(t)); !errors.Is(err, ErrHeartbeatRefused) {
		t.Fatalf("got %v", err)
	}
	if err := svc.Remove(ctx, "linux.msk-1"); !errors.Is(err, ErrInstanceNotFound) {
		t.Fatalf("removing it twice: %v", err)
	}
}

func TestRegisterRefusesANameThatCannotBeAQueue(t *testing.T) {
	svc, repo := newTestService(t)
	if _, _, err := svc.Register(context.Background(), "Linux MSK", nil); !errors.Is(err, ErrInvalidName) {
		t.Fatalf("got %v", err)
	}
	if len(repo.rows) != 0 {
		t.Fatal("stored anyway")
	}
}

func TestNoTaskGoesToAConnectorThatWentSilent(t *testing.T) {
	repo := newMemRepo()
	now := testNow
	svc, _ := NewService(repo, centerPublic(), func() time.Time { return now })
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	if _, err := svc.AcceptHeartbeat(ctx, connectorFrom(t, registration).heartbeat(t)); err != nil {
		t.Fatal(err)
	}

	now = testNow.Add(3 * time.Minute)
	if _, err := svc.SelectFor(ctx, []string{"linux"}, "collect"); !errors.Is(err, ErrNoMatchingInstance) {
		t.Fatalf("got %v", err)
	}
	if all, _ := svc.List(ctx); len(all) != 1 {
		t.Fatal("a silent connector lost its registration")
	}
}

func (c fakeConnector) heartbeatWithTarget(t *testing.T, target []wire.TargetField) []byte {
	return c.message(t, wire.TypeHeartbeat, wire.Heartbeat{
		Kind: "vcenter", Software: "0.2.0", Operations: []string{"collect"},
		SigningKey: c.keys.SigningBase64(), SealingKey: c.keys.SealingBase64(),
		Target: target,
	})
}

func TestAHeartbeatSaysWhatATargetOfTheConnectorHolds(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "vcenter.msk-1", []string{"vcenter"})
	target := []wire.TargetField{
		{Name: "url", Type: wire.FieldString, Required: true},
		{Name: "password", Type: wire.FieldString, Secret: true, Required: true},
	}

	got, err := svc.AcceptHeartbeat(ctx, connectorFrom(t, registration).heartbeatWithTarget(t, target))
	if err != nil {
		t.Fatal(err)
	}
	if wired := NewInstanceWire(got).Target; len(wired) != 2 || wired[1] != target[1] {
		t.Fatalf("target as served: %+v", wired)
	}
}

func TestAHeartbeatWithATargetNoFormCanBeDrawnFromIsRefused(t *testing.T) {
	cases := map[string][]wire.TargetField{
		"unknown type": {{Name: "url", Type: "url"}},
		"bad name":     {{Name: "Url", Type: wire.FieldString}},
		"twice":        {{Name: "url", Type: wire.FieldString}, {Name: "url", Type: wire.FieldString}},
	}
	for name, target := range cases {
		t.Run(name, func(t *testing.T) {
			svc, _ := newTestService(t)
			ctx := context.Background()
			_, registration, _ := svc.Register(ctx, "vcenter.msk-1", []string{"vcenter"})
			c := connectorFrom(t, registration)
			if _, err := svc.AcceptHeartbeat(ctx, c.heartbeatWithTarget(t, target)); !errors.Is(err, ErrHeartbeatRefused) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestAConnectorThatSaysNothingOfItsTargetServesAnEmptyOne(t *testing.T) {
	svc, _ := newTestService(t)
	ctx := context.Background()
	_, registration, _ := svc.Register(ctx, "linux.msk-1", []string{"linux"})
	got, err := svc.AcceptHeartbeat(ctx, connectorFrom(t, registration).heartbeat(t))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(NewInstanceWire(got))
	if !strings.Contains(string(raw), `"target":[]`) {
		t.Fatalf("target not [] in %s", raw)
	}
}
