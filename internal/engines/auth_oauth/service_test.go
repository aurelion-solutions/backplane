// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeStore struct{ c *Client }

func (f fakeStore) Lookup(_ context.Context, _ uuid.UUID, clientID string) (*Client, error) {
	if f.c != nil && f.c.ClientID == clientID {
		return f.c, nil
	}
	return nil, errors.New("not found")
}

func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func newTestService(t *testing.T, c *Client) *Service {
	t.Helper()
	signer, err := NewSigner("", "test-kid")
	if err != nil {
		t.Fatalf("NewSigner: %v", err)
	}
	return NewService(fakeStore{c: c}, nil, signer, "https://issuer.test", time.Hour, time.Minute)
}

func demoClient(tenant uuid.UUID) *Client {
	return &Client{
		TenantID:   tenant,
		ClientID:   "demo",
		Type:       TypeConfidential,
		SecretHash: hashSecret("s3cret"),
		GrantTypes: []string{GrantClientCredentials},
		Scopes:     []string{"api:read", "api:write"},
	}
}

func TestIssueAndValidateRoundtrip(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, demoClient(tenant))

	resp, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID:     tenant,
		ClientID:     "demo",
		ClientSecret: "s3cret",
		Scope:        "api:read",
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if resp.TokenType != "Bearer" {
		t.Errorf("token_type = %q, want Bearer", resp.TokenType)
	}
	if resp.ExpiresIn != 3600 {
		t.Errorf("expires_in = %d, want 3600", resp.ExpiresIn)
	}
	if resp.Scope != "api:read" {
		t.Errorf("scope = %q, want api:read", resp.Scope)
	}

	claims, err := svc.Validate(context.Background(), resp.AccessToken)
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if claims.Subject != "demo" {
		t.Errorf("sub = %q, want demo", claims.Subject)
	}
	if claims.Issuer != "https://issuer.test" {
		t.Errorf("iss = %q", claims.Issuer)
	}
	if claims.TenantID != tenant.String() {
		t.Errorf("tenant = %q, want %s", claims.TenantID, tenant)
	}
	if claims.Scope != "api:read" {
		t.Errorf("scope = %q, want api:read", claims.Scope)
	}
	if claims.ClientID != "demo" {
		t.Errorf("client_id = %q, want demo", claims.ClientID)
	}
}

func TestEmptyScopeGrantsAllAllowed(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, demoClient(tenant))
	resp, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "demo", ClientSecret: "s3cret",
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if resp.Scope != "api:read api:write" {
		t.Errorf("scope = %q, want all allowed", resp.Scope)
	}
}

func TestWrongSecretRejected(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, demoClient(tenant))
	_, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "demo", ClientSecret: "nope",
	})
	if !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("err = %v, want ErrInvalidClient", err)
	}
}

func TestUnknownClientRejected(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, demoClient(tenant))
	_, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "ghost", ClientSecret: "s3cret",
	})
	if !errors.Is(err, ErrInvalidClient) {
		t.Fatalf("err = %v, want ErrInvalidClient", err)
	}
}

func TestDisallowedScopeRejected(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, demoClient(tenant))
	_, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "demo", ClientSecret: "s3cret", Scope: "api:admin",
	})
	if !errors.Is(err, ErrInvalidScope) {
		t.Fatalf("err = %v, want ErrInvalidScope", err)
	}
}

func TestGrantNotAllowed(t *testing.T) {
	tenant := uuid.New()
	c := demoClient(tenant)
	c.GrantTypes = []string{"authorization_code"}
	svc := newTestService(t, c)
	_, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "demo", ClientSecret: "s3cret",
	})
	if !errors.Is(err, ErrUnauthorizedClient) {
		t.Fatalf("err = %v, want ErrUnauthorizedClient", err)
	}
}

func TestTamperedTokenRejected(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, demoClient(tenant))
	if _, err := svc.Validate(context.Background(), "not.a.jwt"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken", err)
	}
}

func TestForeignKeyTokenRejected(t *testing.T) {
	tenant := uuid.New()
	issuer := newTestService(t, demoClient(tenant))
	resp, err := issuer.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "demo", ClientSecret: "s3cret",
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	// A second service with a different signing key must reject the token.
	other := newTestService(t, demoClient(tenant))
	if _, err := other.Validate(context.Background(), resp.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want ErrInvalidToken (foreign key)", err)
	}
}
