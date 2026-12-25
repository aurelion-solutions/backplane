// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_oauth"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// authCodeClientStore returns a public client allowing the
// authorization_code grant with one registered redirect_uri.
type authCodeClientStore struct{}

func (authCodeClientStore) Lookup(_ context.Context, _ uuid.UUID, clientID string) (*auth_oauth.Client, error) {
	if clientID != "app" {
		return nil, errNoClient
	}
	return &auth_oauth.Client{
		TenantID:     devTenant,
		ClientID:     "app",
		Type:         auth_oauth.TypePublic,
		GrantTypes:   []string{auth_oauth.GrantAuthorizationCode},
		Scopes:       []string{"openid", "profile"},
		RedirectURIs: []string{"https://app.example/cb"},
	}, nil
}

var errNoClient = &lookupErr{}

type lookupErr struct{}

func (*lookupErr) Error() string { return "not found" }

type memCodes struct {
	mu sync.Mutex
	m  map[string]*auth_oauth.StoredCode
}

func newMemCodes() *memCodes { return &memCodes{m: map[string]*auth_oauth.StoredCode{}} }

func (s *memCodes) Save(_ context.Context, c *auth_oauth.StoredCode) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *c
	s.m[c.CodeHash] = &cp
	return nil
}

func (s *memCodes) Consume(_ context.Context, _ uuid.UUID, h string) (*auth_oauth.StoredCode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.m[h]
	if !ok {
		return nil, errNoClient
	}
	delete(s.m, h)
	return c, nil
}

// fakeSessions resolves exactly one token to a subject; anything else is an
// error (no session).
type fakeSessions struct {
	token   string
	subject *Subject
	ended   map[uuid.UUID]bool
	down    bool
}

func (f fakeSessions) Resolve(_ context.Context, _ uuid.UUID, token string) (*Subject, error) {
	if token == f.token {
		return f.subject, nil
	}
	return nil, ErrNoSession
}

func (f fakeSessions) ResolveByID(_ context.Context, _, id uuid.UUID) (*Subject, error) {
	if f.down {
		return nil, errors.New("the database is away")
	}
	if f.subject != nil && id == f.subject.SessionID {
		return f.subject, nil
	}
	return nil, ErrNoSession
}

func (f fakeSessions) End(_ context.Context, _, id uuid.UUID) error {
	f.ended[id] = true
	return nil
}

// fakePeople lets everyone in but the subject refused.
type fakePeople struct{}

var refused = uuid.New()

func (fakePeople) Person(_ context.Context, _, subjectID uuid.UUID, _ string) (*auth_oauth.Person, error) {
	if subjectID == refused {
		return nil, auth_oauth.ErrAccessDenied
	}
	return &auth_oauth.Person{Username: "alice"}, nil
}

func authzServer(t *testing.T, sessions SessionResolver) *echo.Echo {
	t.Helper()
	signer, err := auth_oauth.NewSigner("")
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	svc := auth_oauth.NewService(authCodeClientStore{}, newMemCodes(), fakePeople{}, signer,
		"http://localhost:4020", time.Hour, time.Minute)
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{
		Service:       svc,
		DefaultTenant: devTenant,
		Sessions:      sessions,
		LoginURL:      "http://localhost:4110/login",
	})
	return e
}

func authorizeURL() string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {"app"},
		"redirect_uri":          {"https://app.example/cb"},
		"scope":                 {"openid profile"},
		"state":                 {"xyz"},
		"code_challenge":        {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
		"code_challenge_method": {"S256"},
		"nonce":                 {"n-1"},
	}
	return "/authorize?" + q.Encode()
}

func TestAuthorizeRedirectsToClientWithCode(t *testing.T) {
	subjID := uuid.New()
	e := authzServer(t, fakeSessions{token: "good", subject: &Subject{ID: subjID}})

	req := httptest.NewRequest(http.MethodGet, authorizeURL(), nil)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: "good"})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("bad Location: %v", err)
	}
	if loc.Host != "app.example" || loc.Path != "/cb" {
		t.Errorf("redirect host/path = %s%s, want app.example/cb", loc.Host, loc.Path)
	}
	if loc.Query().Get("code") == "" {
		t.Error("no code in redirect")
	}
	if loc.Query().Get("state") != "xyz" {
		t.Errorf("state = %q, want xyz", loc.Query().Get("state"))
	}
}

func TestAuthorizeSendsARefusedPersonBackWithAccessDenied(t *testing.T) {
	e := authzServer(t, fakeSessions{token: "good", subject: &Subject{ID: refused}})
	req := httptest.NewRequest(http.MethodGet, authorizeURL(), nil)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: "good"})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || loc.Host != "app.example" {
		t.Fatalf("Location = %q, want the client", rec.Header().Get("Location"))
	}
	if q := loc.Query(); q.Get("error") != "access_denied" || q.Get("code") != "" {
		t.Fatalf("redirect = %s, want access_denied and no code", loc)
	}
}

func TestAuthorizeBouncesToLoginWithoutSession(t *testing.T) {
	e := authzServer(t, fakeSessions{token: "good", subject: &Subject{ID: uuid.New()}})

	req := httptest.NewRequest(http.MethodGet, authorizeURL(), nil) // no cookie
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("bad Location: %v", err)
	}
	if loc.Host != "localhost:4110" || loc.Path != "/login" {
		t.Errorf("login redirect = %s%s, want localhost:4110/login", loc.Host, loc.Path)
	}
	if loc.Query().Get("return_to") == "" {
		t.Error("login redirect missing return_to")
	}
}

func TestAuthorizeRejectsUnregisteredRedirect(t *testing.T) {
	e := authzServer(t, fakeSessions{token: "good", subject: &Subject{ID: uuid.New()}})

	q := url.Values{
		"response_type": {"code"}, "client_id": {"app"},
		"redirect_uri":          {"https://evil.example/cb"},
		"scope":                 {"openid"},
		"code_challenge":        {"E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"},
		"code_challenge_method": {"S256"},
	}
	req := httptest.NewRequest(http.MethodGet, "/authorize?"+q.Encode(), nil)
	req.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: "good"})
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	// Fatal: must NOT redirect to the unregistered URI.
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}
