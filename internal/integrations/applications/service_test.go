// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	"github.com/google/uuid"
)

type memRepo struct {
	rows map[uuid.UUID]*Application
}

func newMemRepo() *memRepo { return &memRepo{rows: map[uuid.UUID]*Application{}} }

func (r *memRepo) GetByID(_ context.Context, id uuid.UUID) (*Application, error) {
	if row, ok := r.rows[id]; ok {
		return row, nil
	}
	return nil, ErrNotFound
}
func (r *memRepo) GetByCode(_ context.Context, code string) (*Application, error) {
	for _, row := range r.rows {
		if row.Code == code {
			return row, nil
		}
	}
	return nil, ErrNotFound
}
func (r *memRepo) List(_ context.Context) ([]*Application, error) {
	out := make([]*Application, 0, len(r.rows))
	for _, v := range r.rows {
		out = append(out, v)
	}
	return out, nil
}
func (r *memRepo) Insert(_ context.Context, app *Application) error {
	for _, existing := range r.rows {
		if existing.Code == app.Code {
			return errors.New("uq_applications_code: simulated")
		}
	}
	r.rows[app.ID] = app
	return nil
}
func (r *memRepo) Update(_ context.Context, app *Application) error {
	r.rows[app.ID] = app
	return nil
}
func (r *memRepo) Delete(_ context.Context, id uuid.UUID) error {
	delete(r.rows, id)
	return nil
}

type recordingSink struct{ envelopes []events.Envelope }

func (s *recordingSink) Emit(_ context.Context, e events.Envelope) error {
	s.envelopes = append(s.envelopes, e)
	return nil
}

func TestCreate_Defaults(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo, nil, nil, func() time.Time { return time.Unix(0, 0).UTC() })

	app, err := svc.Create(context.Background(), CreatePayload{Name: "Salesforce", Code: "salesforce"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !app.IsActive {
		t.Fatalf("default IsActive must be true")
	}
	if app.Config == nil || app.RequiredConnectorTags == nil {
		t.Fatalf("Config and RequiredConnectorTags must be non-nil zero values, got %+v", app)
	}
}

func TestUpdate_NotFound(t *testing.T) {
	svc := NewService(newMemRepo(), nil, nil, nil)
	name := "X"
	_, err := svc.Update(context.Background(), uuid.New(), PatchPayload{Name: &name})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestUpdate_PatchAppliesOnlyProvidedFields(t *testing.T) {
	repo := newMemRepo()
	svc := NewService(repo, nil, nil, func() time.Time { return time.Unix(0, 0).UTC() })

	app, _ := svc.Create(context.Background(), CreatePayload{Name: "old", Code: "x"})
	newName := "renamed"
	updated, err := svc.Update(context.Background(), app.ID, PatchPayload{Name: &newName})
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if updated.Name != "renamed" {
		t.Fatalf("name not updated: %q", updated.Name)
	}
	if updated.Code != "x" {
		t.Fatalf("untouched code must remain: %q", updated.Code)
	}
}

func TestDecommission_EmitsEvent_WithCorrelationFromContext(t *testing.T) {
	repo := newMemRepo()
	sink := &recordingSink{}
	svc := NewService(repo, sink, nil, func() time.Time { return time.Unix(0, 0).UTC() })

	app, _ := svc.Create(context.Background(), CreatePayload{Name: "x", Code: "x"})
	ctx := correlation.WithID(context.Background(), "test-cid")
	updated, err := svc.Decommission(ctx, app.ID)
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if updated.IsActive {
		t.Fatalf("decommission must set IsActive=false")
	}
	if len(sink.envelopes) != 1 {
		t.Fatalf("expected one event, got %d", len(sink.envelopes))
	}
	env := sink.envelopes[0]
	if env.EventType != "inventory.application.decommissioned" {
		t.Fatalf("unexpected event_type %q", env.EventType)
	}
	if env.CorrelationID != "test-cid" {
		t.Fatalf("correlation_id from ctx must propagate, got %q", env.CorrelationID)
	}
	if env.Payload["application_id"] != app.ID.String() {
		t.Fatalf("payload must carry application_id")
	}
}

// withSecrets is a service over an empty catalog that keeps secrets in
// a file of a temporary directory.
func withSecrets(t *testing.T) (*Service, *secretmanagers.File) {
	t.Helper()
	secrets := secretmanagers.NewFile(filepath.Join(t.TempDir(), "secrets.json"))
	return NewService(newMemRepo(), nil, secrets, func() time.Time { return time.Unix(0, 0).UTC() }), secrets
}

func TestSecretsAreKeptApartNeverShownAndLaidOverTheConfigForATask(t *testing.T) {
	svc, secrets := withSecrets(t)
	ctx := context.Background()
	app, err := svc.Create(ctx, CreatePayload{
		Name: "Web 01", Code: "web01", RequiredConnectorTags: []string{"linux"},
		Config:  map[string]any{"hosts": []any{"10.0.0.5"}, "username": "reader", "password": "in the open by mistake"},
		Secrets: map[string]any{"password": "s3cret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	shown, _ := json.Marshal(app)
	if !app.HasSecrets || strings.Contains(string(shown), "s3cret") {
		t.Fatalf("shown as %s", shown)
	}
	if kept, err := secrets.Get(SecretKey(app.ID)); err != nil || !strings.Contains(kept, "s3cret") {
		t.Fatalf("the secret manager holds %q, %v", kept, err)
	}

	for _, ref := range []string{"web01", app.ID.String()} {
		_, input, err := svc.Open(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(input, &got); err != nil {
			t.Fatal(err)
		}
		if got["password"] != "s3cret" || got["username"] != "reader" {
			t.Fatalf("opened by %s: %s", ref, input)
		}
	}
	if _, _, err := svc.Open(ctx, "web02"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an application that is not there: %v", err)
	}
}

func TestSecretsLeftOutOfAPatchStayAndAnEmptyObjectForgetsThem(t *testing.T) {
	svc, secrets := withSecrets(t)
	ctx := context.Background()
	app, _ := svc.Create(ctx, CreatePayload{Name: "Web 01", Code: "web01", Secrets: map[string]any{"password": "s3cret"}})

	renamed := "Web 1"
	got, err := svc.Update(ctx, app.ID, PatchPayload{Name: &renamed})
	if err != nil || !got.HasSecrets {
		t.Fatalf("after a rename: %+v, %v", got, err)
	}
	got, err = svc.Update(ctx, app.ID, PatchPayload{Secrets: map[string]any{}})
	if err != nil || got.HasSecrets {
		t.Fatalf("after forgetting: %+v, %v", got, err)
	}
	if _, err := secrets.Get(SecretKey(app.ID)); !errors.Is(err, secretmanagers.ErrNotFound) {
		t.Fatalf("still kept: %v", err)
	}
}

func TestDeletingAnApplicationForgetsItsSecrets(t *testing.T) {
	svc, secrets := withSecrets(t)
	ctx := context.Background()
	app, _ := svc.Create(ctx, CreatePayload{Name: "Web 01", Code: "web01", Secrets: map[string]any{"password": "s3cret"}})

	if err := svc.Delete(ctx, app.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := secrets.Get(SecretKey(app.ID)); !errors.Is(err, secretmanagers.ErrNotFound) {
		t.Fatalf("still kept: %v", err)
	}
}

func TestConnectorTagsAreTrimmedKeptOnceAndBounded(t *testing.T) {
	svc, _ := withSecrets(t)
	ctx := context.Background()
	app, err := svc.Create(ctx, CreatePayload{Name: "Web 01", Code: "web01", RequiredConnectorTags: []string{" linux", "msk", "linux", ""}})
	if err != nil || len(app.RequiredConnectorTags) != 2 || app.RequiredConnectorTags[0] != "linux" {
		t.Fatalf("got %+v, %v", app, err)
	}
	_, err = svc.Create(ctx, CreatePayload{Name: "Web 02", Code: "web02", RequiredConnectorTags: []string{strings.Repeat("x", 65)}})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("a tag of 65 characters: %v", err)
	}
}

func TestCarryingFindsTheApplicationsInServiceWithEveryTag(t *testing.T) {
	svc, _ := withSecrets(t)
	ctx := context.Background()
	off := false
	for _, in := range []CreatePayload{
		{Name: "a", Code: "a", RequiredConnectorTags: []string{"linux", "msk"}},
		{Name: "b", Code: "b", RequiredConnectorTags: []string{"linux", "spb"}},
		{Name: "c", Code: "c", RequiredConnectorTags: []string{"linux", "msk"}, IsActive: &off},
		{Name: "d", Code: "d", RequiredConnectorTags: []string{"msk"}},
	} {
		if _, err := svc.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	got, err := svc.Carrying(ctx, []string{"msk", "linux"})
	if err != nil || len(got) != 1 || got[0].Code != "a" {
		t.Fatalf("got %d, %v", len(got), err)
	}
	if none, _ := svc.Carrying(ctx, nil); len(none) != 0 {
		t.Fatalf("no tags found %d", len(none))
	}
}

// foundObjects is the estate as applications sees it: the addresses of
// each object a system can be made of.
type foundObjects map[string][]string

func (f foundObjects) Addresses(_ context.Context, id string) ([]string, error) {
	addrs, ok := f[id]
	if !ok {
		return nil, ErrNoObject
	}
	return addrs, nil
}

func TestASystemMadeOfAnObjectFoundIsReachedAtItsAddresses(t *testing.T) {
	svc := NewService(newMemRepo(), nil, nil, nil).WithObjects(foundObjects{"vm-7": {"10.0.0.7", "web1.local"}})
	ctx := context.Background()
	obj := "vm-7"

	app, err := svc.Create(ctx, CreatePayload{Name: "Web 1", Code: "web1", ObjectID: &obj})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if app.ObjectID == nil || *app.ObjectID != "vm-7" {
		t.Errorf("object = %v, want the system linked to vm-7", app.ObjectID)
	}
	if hosts, _ := app.Config["hosts"].([]string); len(hosts) != 2 || hosts[0] != "10.0.0.7" {
		t.Errorf("hosts = %v, want the object's addresses", app.Config["hosts"])
	}

	if _, err := svc.Create(ctx, CreatePayload{Name: "Web 1 again", Code: "web1-again", ObjectID: &obj}); !errors.Is(err, ErrObjectLinked) {
		t.Errorf("a second system of the same object: err = %v, want ErrObjectLinked", err)
	}
	linked, _ := svc.LinkedObjects(ctx)
	if !linked["vm-7"] || len(linked) != 1 {
		t.Errorf("linked = %v, want vm-7 alone", linked)
	}
}

func TestHostsGivenWinOverTheObjectsAddresses(t *testing.T) {
	svc := NewService(newMemRepo(), nil, nil, nil).WithObjects(foundObjects{"vm-7": {"10.0.0.7"}})
	obj := "vm-7"
	app, err := svc.Create(context.Background(), CreatePayload{
		Name: "Web 1", Code: "web1", ObjectID: &obj, Config: map[string]any{"hosts": []any{"10.9.9.9"}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if hosts, _ := app.Config["hosts"].([]any); len(hosts) != 1 || hosts[0] != "10.9.9.9" {
		t.Errorf("hosts = %v, want the ones given", app.Config["hosts"])
	}
}

func TestASystemOfNoObjectFoundIsRefused(t *testing.T) {
	svc := NewService(newMemRepo(), nil, nil, nil).WithObjects(foundObjects{})
	obj := "vm-gone"
	if _, err := svc.Create(context.Background(), CreatePayload{Name: "X", Code: "x", ObjectID: &obj}); !errors.Is(err, ErrInvalid) {
		t.Errorf("err = %v, want ErrInvalid", err)
	}
}
