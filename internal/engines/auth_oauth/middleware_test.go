// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

const issuer = "https://issuer.test"

// apiClient is allowed both backplane scopes; each test asks for the ones it needs.
func apiClient(tenant uuid.UUID) *Client {
	c := demoClient(tenant)
	c.Scopes = []string{ScopeRead, ScopeWrite}
	return c
}

func token(t *testing.T, svc *Service, tenant uuid.UUID, scope string) string {
	t.Helper()
	resp, err := svc.IssueClientCredentials(context.Background(), ClientCredentialsRequest{
		TenantID: tenant, ClientID: "demo", ClientSecret: "s3cret", Scope: scope,
	})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	return resp.AccessToken
}

// call sends method /thing through RequireToken(v) with the given token.
func call(v *Verifier, method, tok string) *httptest.ResponseRecorder {
	e := echo.New()
	e.Group("", RequireToken(v)).Any("/thing", func(c echo.Context) error {
		return c.String(http.StatusOK, c.Get(ClaimsKey).(*Claims).Subject)
	})
	req := httptest.NewRequest(method, "/thing", nil)
	if tok != "" {
		req.Header.Set(echo.HeaderAuthorization, "Bearer "+tok)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestRequireTokenRefusesARequestWithoutAToken(t *testing.T) {
	svc := newTestService(t, nil)
	rec := call(NewVerifier(svc.JWKS(), issuer), http.MethodGet, "")
	if rec.Code != http.StatusUnauthorized || !strings.HasPrefix(rec.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("got %d %q, want 401 with a Bearer challenge", rec.Code, rec.Header().Get("WWW-Authenticate"))
	}
}

func TestRequireTokenRefusesATokenFromAnotherKeyOrIssuer(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, apiClient(tenant))
	tok := token(t, svc, tenant, ScopeWrite)

	stranger := newTestService(t, nil)
	if rec := call(NewVerifier(stranger.JWKS(), issuer), http.MethodGet, tok); rec.Code != http.StatusUnauthorized {
		t.Errorf("a token signed by another key: got %d, want 401", rec.Code)
	}
	if rec := call(NewVerifier(svc.JWKS(), "https://elsewhere.test"), http.MethodGet, tok); rec.Code != http.StatusUnauthorized {
		t.Errorf("a token from another issuer: got %d, want 401", rec.Code)
	}
}

func TestRequireTokenLetsReadOnlyTokensReadButNotWrite(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, apiClient(tenant))
	v := NewVerifier(svc.JWKS(), issuer)
	read := token(t, svc, tenant, ScopeRead)

	if rec := call(v, http.MethodGet, read); rec.Code != http.StatusOK || rec.Body.String() != "demo" {
		t.Errorf("GET with %s: got %d %q, want 200 for demo", ScopeRead, rec.Code, rec.Body.String())
	}
	rec := call(v, http.MethodPost, read)
	var body map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusForbidden || !strings.Contains(body["detail"], ScopeWrite) {
		t.Errorf("POST with %s: got %d %v, want 403 naming %s", ScopeRead, rec.Code, body, ScopeWrite)
	}
}

func TestRequireTokenLetsWriteTokensReadAndWrite(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, apiClient(tenant))
	v := NewVerifier(svc.JWKS(), issuer)
	write := token(t, svc, tenant, ScopeWrite)
	for _, m := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		if rec := call(v, m, write); rec.Code != http.StatusOK {
			t.Errorf("%s with %s: got %d, want 200", m, ScopeWrite, rec.Code)
		}
	}
}

func TestRemoteVerifierAcceptsTokensOnceItHasFetchedTheKeys(t *testing.T) {
	tenant := uuid.New()
	svc := newTestService(t, apiClient(tenant))
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(svc.JWKS())
	}))
	defer jwks.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v, err := NewRemoteVerifier(ctx, jwks.URL, issuer, time.Minute)
	if err != nil {
		t.Fatalf("NewRemoteVerifier: %v", err)
	}
	tok := token(t, svc, tenant, ScopeRead)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := v.Verify(tok); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the token was still refused 5s after the verifier started")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
