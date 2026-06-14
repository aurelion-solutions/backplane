// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth_clients

import (
	"context"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/inventory/oauth_clients"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

var devTenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// --- fakes ---

// fakeProvider serves a fixed bundle → clients map. Only List + Clients are
// exercised; the rest satisfy the interface.
type fakeProvider struct {
	clients map[string]map[string]cartridges.ClientManifest // ref → client_id → manifest
}

func (f *fakeProvider) List() ([]cartridges.Ref, error) {
	out := make([]cartridges.Ref, 0, len(f.clients))
	for ref := range f.clients {
		out = append(out, cartridges.Ref{ID: ref})
	}
	return out, nil
}
func (f *fakeProvider) Clients(ref cartridges.Ref) (map[string]cartridges.ClientManifest, error) {
	if c, ok := f.clients[ref.ID]; ok {
		return c, nil
	}
	return map[string]cartridges.ClientManifest{}, nil
}
func (f *fakeProvider) Materialize(cartridges.Ref) (string, error) { return "", nil }
func (f *fakeProvider) Policies(cartridges.Ref) (map[string]cartridges.Manifest, error) {
	return nil, nil
}
func (f *fakeProvider) Pipelines(cartridges.Ref) ([]string, error) { return nil, nil }
func (f *fakeProvider) Apps(cartridges.Ref) (map[string]cartridges.AppCartridge, error) {
	return nil, nil
}
func (f *fakeProvider) Config(cartridges.Ref) (cartridges.ConfigFragment, error) {
	return cartridges.ConfigFragment{}, nil
}

// memRepo is an in-memory oauth_clients.Repository (ignores the bun.IDB).
type memRepo struct {
	rows map[string]*oauth_clients.OAuthClient
} // client_id → row

func newMemRepo() *memRepo { return &memRepo{rows: map[string]*oauth_clients.OAuthClient{}} }

func (r *memRepo) GetByClientID(_ context.Context, _ bun.IDB, _ uuid.UUID, clientID string) (*oauth_clients.OAuthClient, error) {
	if row, ok := r.rows[clientID]; ok && row.IsActive {
		return row, nil
	}
	return nil, oauth_clients.ErrNotFound
}
func (r *memRepo) Create(_ context.Context, _ bun.IDB, c *oauth_clients.OAuthClient) error {
	r.rows[c.ClientID] = c
	return nil
}
func (r *memRepo) List(_ context.Context, _ bun.IDB, _ uuid.UUID, _, _ int) ([]*oauth_clients.OAuthClient, int, error) {
	return nil, 0, nil
}
func (r *memRepo) Upsert(_ context.Context, _ bun.IDB, c *oauth_clients.OAuthClient) error {
	if existing, ok := r.rows[c.ClientID]; ok {
		c.ID = existing.ID // adoption keeps the original row id
	}
	c.IsActive = true
	c.RemovedAt = nil
	r.rows[c.ClientID] = c
	return nil
}
func (r *memRepo) ListActiveByCartridge(_ context.Context, _ bun.IDB, ref string) ([]*oauth_clients.OAuthClient, error) {
	var out []*oauth_clients.OAuthClient
	for _, row := range r.rows {
		if row.CartridgeRef == ref && row.IsActive {
			out = append(out, row)
		}
	}
	return out, nil
}
func (r *memRepo) ListActiveManaged(_ context.Context, _ bun.IDB) ([]*oauth_clients.OAuthClient, error) {
	var out []*oauth_clients.OAuthClient
	for _, row := range r.rows {
		if row.CartridgeRef != "" && row.IsActive {
			out = append(out, row)
		}
	}
	return out, nil
}
func (r *memRepo) MarkRemoved(_ context.Context, _ bun.IDB, id uuid.UUID, at time.Time) error {
	for _, row := range r.rows {
		if row.ID == id {
			row.IsActive = false
			row.RemovedAt = &at
		}
	}
	return nil
}

func newManager(p cartridges.Provider, repo oauth_clients.Repository) *Manager {
	return New(Deps{Provider: p, Repo: repo, Tenant: devTenant})
}

// fakeSecrets resolves a fixed ref → secret; anything else errors.
type fakeSecrets struct{ m map[string]string }

func (f fakeSecrets) Resolve(ref string) (string, error) {
	if s, ok := f.m[ref]; ok {
		return s, nil
	}
	return "", errNoSecret
}

type sentinel struct{ s string }

func (e sentinel) Error() string { return e.s }

var errNoSecret = sentinel{"no secret"}

func newManagerWithSecrets(p cartridges.Provider, repo oauth_clients.Repository, s SecretResolver) *Manager {
	return New(Deps{Provider: p, Repo: repo, Tenant: devTenant, Secrets: s})
}

func confidentialClient(id, secretRef string) cartridges.ClientManifest {
	return cartridges.ClientManifest{
		ClientID: id, Name: id, Type: "confidential", SecretRef: secretRef,
		GrantTypes: []string{"client_credentials"}, Scopes: []string{"api:read"},
	}
}

func publicClient(id string) cartridges.ClientManifest {
	return cartridges.ClientManifest{
		ClientID: id, Name: id, Type: "public",
		GrantTypes: []string{"authorization_code"}, Scopes: []string{"openid"},
		RedirectURIs: []string{"http://localhost:3004/callback"},
	}
}

func TestSync_UpsertsPublicClient(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"glyph-spa": publicClient("glyph-spa")},
	}}
	rep, err := newManager(p, repo).Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if rep.Upserted != 1 {
		t.Fatalf("upserted = %d, want 1", rep.Upserted)
	}
	row := repo.rows["glyph-spa"]
	if row == nil || row.CartridgeRef != "glyph" || !row.IsActive {
		t.Fatalf("bad row: %+v", row)
	}
}

func TestSync_AdoptsExistingSeedRow(t *testing.T) {
	repo := newMemRepo()
	seedID := uuid.New()
	repo.rows["glyph-spa"] = &oauth_clients.OAuthClient{
		ID: seedID, TenantID: devTenant, ClientID: "glyph-spa", Type: "public", IsActive: true,
		// no cartridge_ref — a manual/seed row
	}
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"glyph-spa": publicClient("glyph-spa")},
	}}
	if _, err := newManager(p, repo).Sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
	row := repo.rows["glyph-spa"]
	if row.ID != seedID {
		t.Errorf("adoption changed row id: %s != %s", row.ID, seedID)
	}
	if row.CartridgeRef != "glyph" {
		t.Errorf("seed not adopted: cartridge_ref = %q", row.CartridgeRef)
	}
}

func TestSync_ConflictFailsClosed(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph":   {"shared": publicClient("shared")},
		"popular": {"shared": publicClient("shared")},
	}}
	rep, err := newManager(p, repo).Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if rep.Conflicts != 1 {
		t.Errorf("conflicts = %d, want 1", rep.Conflicts)
	}
	if rep.Upserted != 0 {
		t.Errorf("upserted = %d, want 0 (ambiguous client not synced)", rep.Upserted)
	}
	if _, ok := repo.rows["shared"]; ok {
		t.Error("conflicting client was synced despite fail-closed")
	}
}

func TestSync_RemovesWhenGone(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"glyph-spa": publicClient("glyph-spa")},
	}}
	m := newManager(p, repo)
	if _, err := m.Sync(context.Background()); err != nil {
		t.Fatalf("sync 1: %v", err)
	}
	// Remove the client from the cartridge, re-sync.
	p.clients["glyph"] = map[string]cartridges.ClientManifest{}
	rep, err := m.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync 2: %v", err)
	}
	if rep.Removed != 1 {
		t.Errorf("removed = %d, want 1", rep.Removed)
	}
	if repo.rows["glyph-spa"].IsActive {
		t.Error("client still active after removal from git")
	}
}

func TestSync_RemovesWhenBundleDeleted(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"keycloak-acme": {"acme-spa": publicClient("acme-spa")},
	}}
	m := newManager(p, repo)
	if _, err := m.Sync(context.Background()); err != nil {
		t.Fatalf("sync 1: %v", err)
	}
	// The whole bundle vanishes (e.g. its directory is deleted) — its ref no
	// longer appears at all, not just its clients.
	delete(p.clients, "keycloak-acme")
	rep, err := m.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync 2: %v", err)
	}
	if rep.Removed != 1 {
		t.Errorf("removed = %d, want 1 (orphaned by bundle deletion)", rep.Removed)
	}
	if repo.rows["acme-spa"].IsActive {
		t.Error("client from a deleted bundle is still active")
	}
}

func TestSync_SkipsConfidentialWithoutResolver(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"conf": confidentialClient("conf", "some_ref")},
	}}
	// newManager wires no SecretResolver.
	rep, err := newManager(p, repo).Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if rep.Upserted != 0 || len(repo.rows) != 0 {
		t.Errorf("confidential synced without a resolver (upserted=%d)", rep.Upserted)
	}
}

func TestSync_ConfidentialResolvesSecret(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"glyph-demo": confidentialClient("glyph-demo", "demo_secret")},
	}}
	secrets := fakeSecrets{m: map[string]string{"demo_secret": "s3cret"}}
	rep, err := newManagerWithSecrets(p, repo, secrets).Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if rep.Upserted != 1 {
		t.Fatalf("upserted = %d, want 1", rep.Upserted)
	}
	row := repo.rows["glyph-demo"]
	if row.SecretHash != hashSecret("s3cret") {
		t.Errorf("secret_hash = %q, want sha256(s3cret)", row.SecretHash)
	}
}

func TestSync_ConfidentialMissingRef(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"conf": confidentialClient("conf", "")}, // no secret_ref
	}}
	rep, _ := newManagerWithSecrets(p, repo, fakeSecrets{m: map[string]string{}}).Sync(context.Background())
	if rep.Upserted != 0 || len(repo.rows) != 0 {
		t.Errorf("confidential without secret_ref synced (upserted=%d)", rep.Upserted)
	}
}

func TestSync_ConfidentialUnresolvableRefFailsClosed(t *testing.T) {
	repo := newMemRepo()
	p := &fakeProvider{clients: map[string]map[string]cartridges.ClientManifest{
		"glyph": {"conf": confidentialClient("conf", "missing_ref")},
	}}
	// resolver has no such key → fail-closed, not synced.
	rep, _ := newManagerWithSecrets(p, repo, fakeSecrets{m: map[string]string{}}).Sync(context.Background())
	if rep.Upserted != 0 || len(repo.rows) != 0 {
		t.Errorf("client synced despite unresolvable secret_ref (upserted=%d)", rep.Upserted)
	}
}
