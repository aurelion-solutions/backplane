// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package importer

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// memSink is an in-memory DirectorySink keyed by username.
type memSink struct{ users map[string]*ImportedUser }

func newMemSink() *memSink { return &memSink{users: map[string]*ImportedUser{}} }

func (s *memSink) Exists(_ context.Context, _ uuid.UUID, username string) (bool, error) {
	_, ok := s.users[username]
	return ok, nil
}
func (s *memSink) Create(_ context.Context, u *ImportedUser) error {
	s.users[u.Username] = u
	return nil
}

func samplePayload() *Payload {
	return &Payload{
		Group: "acme",
		Users: []ImportUser{
			{Username: "alice", Email: "alice@acme.test", DisplayName: "Alice Ng", Enabled: true},
			{Username: "bob", Email: "bob@acme.test", DisplayName: "bob", Enabled: false},
			{Username: "", Enabled: true}, // skipped (no username)
		},
		Clients:     []ImportClient{{ClientID: "web"}, {ClientID: "mobile"}}, // no grants
		GroupsFound: 1,
	}
}

func TestImport_CreatesUsersWithStatusAndCounts(t *testing.T) {
	sink := newMemSink()
	tenant := uuid.New()
	rep, err := NewService(sink, nil, nil).Import(context.Background(), tenant, "keycloak", samplePayload())
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if rep.Provider != "keycloak" || rep.Group != "acme" {
		t.Errorf("provider/group = %q/%q", rep.Provider, rep.Group)
	}
	if rep.UsersImported != 2 {
		t.Fatalf("imported = %d, want 2 (empty-username skipped)", rep.UsersImported)
	}
	// No cartridge writer + the sample clients have no grant → all skipped.
	if rep.ClientsImported != 0 || rep.ClientsSkipped != 2 || rep.GroupsFound != 1 {
		t.Errorf("counts: imported=%d skipped=%d groups=%d, want 0/2/1",
			rep.ClientsImported, rep.ClientsSkipped, rep.GroupsFound)
	}
	if sink.users["alice"].Status != statusInvited {
		t.Errorf("alice status = %q, want invited", sink.users["alice"].Status)
	}
	if sink.users["bob"].Status != statusSuspended {
		t.Errorf("bob status = %q, want suspended (disabled)", sink.users["bob"].Status)
	}
}

func TestImport_StatusFromMigratedPassword(t *testing.T) {
	sink := newMemSink()
	payload := &Payload{
		Users: []ImportUser{
			{Username: "dave", PasswordHash: "pbkdf2-sha256$27500$c2FsdA==$aGFzaA==", Enabled: true},
			{Username: "erin", Enabled: true}, // no hash → invited
		},
	}
	if _, err := NewService(sink, nil, nil).Import(context.Background(), uuid.New(), "keycloak", payload); err != nil {
		t.Fatalf("import: %v", err)
	}
	if sink.users["dave"].Status != statusActive {
		t.Errorf("dave status = %q, want active (password migrated)", sink.users["dave"].Status)
	}
	if sink.users["erin"].Status != statusInvited || sink.users["erin"].PasswordHash != "" {
		t.Errorf("erin = %+v, want invited + no hash", sink.users["erin"])
	}
}

type fakeCartridge struct{ files map[string]string } // "<customer>/<id>" → yaml
type fakeSecrets struct{ secrets map[string]string }

func (c *fakeCartridge) WriteClient(customer, clientID, yaml string) error {
	c.files[customer+"/"+clientID] = yaml
	return nil
}
func (s *fakeSecrets) PutSecret(ref, value string) error {
	s.secrets[ref] = value
	return nil
}

func TestImport_GeneratesClientCartridge(t *testing.T) {
	cart := &fakeCartridge{files: map[string]string{}}
	sec := &fakeSecrets{secrets: map[string]string{}}
	payload := &Payload{
		Group: "acme",
		Clients: []ImportClient{
			{ClientID: "spa", Public: true, GrantTypes: []string{"authorization_code"}, RedirectURIs: []string{"https://spa/cb"}},
			{ClientID: "svc", Public: false, Secret: "s3cret", GrantTypes: []string{"client_credentials"}},
			{ClientID: "no-grant", Public: true}, // no grant → skipped
		},
	}
	rep, err := NewService(newMemSink(), cart, sec).Import(context.Background(), uuid.New(), "keycloak", payload)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if rep.ClientsImported != 2 || rep.ClientsSkipped != 1 {
		t.Fatalf("imported=%d skipped=%d, want 2/1", rep.ClientsImported, rep.ClientsSkipped)
	}
	if rep.Customer != "keycloak-acme" {
		t.Errorf("customer = %q, want keycloak-acme", rep.Customer)
	}
	spa := cart.files["keycloak-acme/spa"]
	if !strings.Contains(spa, "type: public") || !strings.Contains(spa, "authorization_code") {
		t.Errorf("spa yaml:\n%s", spa)
	}
	svc := cart.files["keycloak-acme/svc"]
	if !strings.Contains(svc, "type: confidential") || !strings.Contains(svc, "secret_ref:") {
		t.Errorf("svc yaml:\n%s", svc)
	}
	// The confidential secret went to the secret manager, not the YAML.
	if ref := secretRef("keycloak-acme", "svc"); sec.secrets[ref] != "s3cret" {
		t.Errorf("secret %q = %q, want s3cret", ref, sec.secrets[ref])
	}
	if strings.Contains(svc, "s3cret") {
		t.Error("plaintext secret leaked into the YAML")
	}
}

func TestImport_Idempotent(t *testing.T) {
	sink := newMemSink()
	tenant := uuid.New()
	svc := NewService(sink, nil, nil)
	if _, err := svc.Import(context.Background(), tenant, "keycloak", samplePayload()); err != nil {
		t.Fatalf("import 1: %v", err)
	}
	rep, err := svc.Import(context.Background(), tenant, "keycloak", samplePayload())
	if err != nil {
		t.Fatalf("import 2: %v", err)
	}
	if rep.UsersImported != 0 || rep.UsersSkipped != 2 {
		t.Errorf("re-import: imported=%d skipped=%d, want 0/2", rep.UsersImported, rep.UsersSkipped)
	}
}

func TestCustomerName_FallsBackWithoutGroup(t *testing.T) {
	if got := customerName("keycloak", ""); got != "keycloak-import" {
		t.Errorf("customerName no group = %q, want keycloak-import", got)
	}
	if got := customerName("keycloak", "Acme Corp"); got != "keycloak-acme-corp" {
		t.Errorf("customerName = %q, want keycloak-acme-corp", got)
	}
}
