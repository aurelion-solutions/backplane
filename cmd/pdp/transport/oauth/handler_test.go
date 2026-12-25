// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_oauth"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

var devTenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

type fakeStore struct{}

func (fakeStore) Lookup(_ context.Context, _ uuid.UUID, clientID string) (*auth_oauth.Client, error) {
	if clientID != "glyph-demo" {
		return nil, errors.New("not found")
	}
	sum := sha256.Sum256([]byte("glyph-demo-secret"))
	return &auth_oauth.Client{
		TenantID:   devTenant,
		ClientID:   "glyph-demo",
		Type:       auth_oauth.TypeConfidential,
		SecretHash: hex.EncodeToString(sum[:]),
		GrantTypes: []string{auth_oauth.GrantClientCredentials},
		Scopes:     []string{"api:read"},
	}, nil
}

func newServer(t *testing.T) *echo.Echo {
	t.Helper()
	signer, err := auth_oauth.NewSigner("")
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	svc := auth_oauth.NewService(fakeStore{}, nil, nil, signer, "http://localhost:4020", time.Hour, time.Minute)
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{Service: svc, DefaultTenant: devTenant})
	return e
}

func postForm(e *echo.Echo, path string, form url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestTokenHappyPath(t *testing.T) {
	e := newServer(t)
	rec := postForm(e, "/token", url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"glyph-demo"},
		"client_secret": {"glyph-demo-secret"},
		"scope":         {"api:read"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp auth_oauth.TokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.AccessToken == "" || resp.TokenType != "Bearer" {
		t.Fatalf("bad token response: %+v", resp)
	}

	// the issued token must introspect as active
	rec2 := postForm(e, "/introspect", url.Values{"token": {resp.AccessToken}})
	var intro introspectBody
	if err := json.Unmarshal(rec2.Body.Bytes(), &intro); err != nil {
		t.Fatalf("decode introspect: %v", err)
	}
	if !intro.Active || intro.ClientID != "glyph-demo" || intro.Scope != "api:read" {
		t.Fatalf("introspect = %+v", intro)
	}
}

func TestTokenBasicAuth(t *testing.T) {
	e := newServer(t)
	req := httptest.NewRequest(http.MethodPost, "/token",
		strings.NewReader(url.Values{"grant_type": {"client_credentials"}}.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	// Form-encoded, as RFC 6749 §2.3.1 has it and strict clients send it.
	req.SetBasicAuth("glyph%2Ddemo", "glyph%2Ddemo%2Dsecret")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestTokenInvalidSecret(t *testing.T) {
	e := newServer(t)
	rec := postForm(e, "/token", url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {"glyph-demo"},
		"client_secret": {"wrong"},
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	var body errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Error != "invalid_client" {
		t.Fatalf("error = %q, want invalid_client", body.Error)
	}
}

func TestTokenUnsupportedGrant(t *testing.T) {
	e := newServer(t)
	rec := postForm(e, "/token", url.Values{"grant_type": {"password"}})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var body errorBody
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if body.Error != "unsupported_grant_type" {
		t.Fatalf("error = %q", body.Error)
	}
}

func TestIntrospectInactiveForGarbage(t *testing.T) {
	e := newServer(t)
	rec := postForm(e, "/introspect", url.Values{"token": {"not.a.jwt"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var intro introspectBody
	_ = json.Unmarshal(rec.Body.Bytes(), &intro)
	if intro.Active {
		t.Fatalf("garbage token reported active")
	}
}

func TestJWKS(t *testing.T) {
	e := newServer(t)
	req := httptest.NewRequest(http.MethodGet, "/jwks.json", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var set map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &set); err != nil {
		t.Fatalf("decode: %v", err)
	}
	keys, ok := set["keys"].([]any)
	if !ok || len(keys) != 1 {
		t.Fatalf("jwks keys = %v", set["keys"])
	}
}

func TestMetadata(t *testing.T) {
	e := newServer(t)
	req := httptest.NewRequest(http.MethodGet, "/.well-known/openid-configuration", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var md metadataBody
	if err := json.Unmarshal(rec.Body.Bytes(), &md); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if md.TokenEndpoint != "http://localhost:4020/token" || md.JwksURI != "http://localhost:4020/jwks.json" {
		t.Fatalf("metadata = %+v", md)
	}
}
