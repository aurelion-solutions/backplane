// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package keycloak

import (
	"reflect"
	"testing"
)

func TestParse_UsersDisplayNameAndStatusInputs(t *testing.T) {
	raw := []byte(`{
		"realm": "acme",
		"users": [
			{"username": "alice", "email": "alice@acme.test", "firstName": "Alice", "lastName": "Ng", "enabled": true},
			{"username": "bob", "enabled": false}
		],
		"groups": [{"name": "admins"}]
	}`)
	p, err := New().Parse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Group != "acme" || p.GroupsFound != 1 {
		t.Errorf("group=%q groupsFound=%d", p.Group, p.GroupsFound)
	}
	if len(p.Users) != 2 {
		t.Fatalf("users = %d, want 2", len(p.Users))
	}
	if p.Users[0].DisplayName != "Alice Ng" || !p.Users[0].Enabled {
		t.Errorf("alice = %+v", p.Users[0])
	}
	if p.Users[1].DisplayName != "bob" || p.Users[1].Enabled {
		t.Errorf("bob display = %q (want username fallback), enabled=%v", p.Users[1].DisplayName, p.Users[1].Enabled)
	}
}

func TestParse_MigratesPasswordCredential(t *testing.T) {
	raw := []byte(`{
		"realm": "acme",
		"users": [
			{"username": "dave", "enabled": true, "credentials": [
				{"type": "password",
				 "secretData": "{\"value\":\"aGFzaA==\",\"salt\":\"c2FsdA==\"}",
				 "credentialData": "{\"hashIterations\":27500,\"algorithm\":\"pbkdf2-sha256\"}"}
			]},
			{"username": "erin", "enabled": true}
		]
	}`)
	p, err := New().Parse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if p.Users[0].PasswordHash != "pbkdf2-sha256$27500$c2FsdA==$aGFzaA==" {
		t.Errorf("dave hash = %q", p.Users[0].PasswordHash)
	}
	if p.Users[1].PasswordHash != "" {
		t.Errorf("erin hash = %q, want empty", p.Users[1].PasswordHash)
	}
}

func TestParse_ClientGrantsAndScopes(t *testing.T) {
	raw := []byte(`{
		"realm": "acme",
		"clients": [
			{"clientId": "spa", "publicClient": true, "standardFlowEnabled": true, "redirectUris": ["https://spa/cb"]},
			{"clientId": "svc", "publicClient": false, "secret": "s3cret", "serviceAccountsEnabled": true},
			{"clientId": "implicit-only", "publicClient": true}
		]
	}`)
	p, err := New().Parse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(p.Clients) != 3 {
		t.Fatalf("clients = %d, want 3", len(p.Clients))
	}
	spa := p.Clients[0]
	if !reflect.DeepEqual(spa.GrantTypes, []string{"authorization_code"}) {
		t.Errorf("spa grants = %v", spa.GrantTypes)
	}
	if !reflect.DeepEqual(spa.Scopes, []string{"openid", "profile", "email"}) {
		t.Errorf("spa scopes = %v, want default interactive set", spa.Scopes)
	}
	svc := p.Clients[1]
	if !reflect.DeepEqual(svc.GrantTypes, []string{"client_credentials"}) || svc.Secret != "s3cret" {
		t.Errorf("svc = %+v", svc)
	}
	// No usable flow → no grants; the engine skips it.
	if len(p.Clients[2].GrantTypes) != 0 {
		t.Errorf("implicit-only grants = %v, want none", p.Clients[2].GrantTypes)
	}
}

func TestParse_RejectsInvalidJSON(t *testing.T) {
	if _, err := New().Parse([]byte("not json")); err == nil {
		t.Fatal("want error on invalid JSON")
	}
}
