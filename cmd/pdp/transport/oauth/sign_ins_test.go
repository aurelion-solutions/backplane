// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_oauth"
)

// askSignIn asks about a sign-in as glyph-demo with the secret given.
func askSignIn(t *testing.T, sessions fakeSessions, method, sid, secret string) *httptest.ResponseRecorder {
	t.Helper()
	signer, err := auth_oauth.NewSigner("")
	if err != nil {
		t.Fatal(err)
	}
	svc := auth_oauth.NewService(fakeStore{}, nil, fakePeople{}, signer, "http://localhost:4020", time.Hour, time.Minute)
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{Service: svc, DefaultTenant: devTenant, Sessions: sessions})
	req := httptest.NewRequestWithContext(context.Background(), method, "/sign-ins/"+sid, nil)
	req.SetBasicAuth("glyph-demo", secret)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestAProductIsToldWhoIsSignedInToItNow(t *testing.T) {
	alice := &Subject{ID: uuid.New(), SessionID: uuid.New()}
	rec := askSignIn(t, fakeSessions{subject: alice}, http.MethodGet, alice.SessionID.String(), "glyph-demo-secret")
	var got signInBody
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got.Sub != alice.ID.String() || got.Username != "alice" {
		t.Fatalf("told %+v", got)
	}
}

func TestAProductIsToldWhenAPersonIsNoLongerSignedIn(t *testing.T) {
	suspended := &Subject{ID: refused, SessionID: uuid.New()}
	for name, c := range map[string]struct {
		sessions fakeSessions
		sid      string
		secret   string
		want     int
	}{
		"the session is over":           {fakeSessions{}, uuid.NewString(), "glyph-demo-secret", http.StatusNotFound},
		"the person is refused":         {fakeSessions{subject: suspended}, suspended.SessionID.String(), "glyph-demo-secret", http.StatusNotFound},
		"not a session id":              {fakeSessions{}, "x", "glyph-demo-secret", http.StatusNotFound},
		"a wrong secret":                {fakeSessions{subject: suspended}, suspended.SessionID.String(), "wrong", http.StatusUnauthorized},
		"nobody can tell at the moment": {fakeSessions{down: true}, uuid.NewString(), "glyph-demo-secret", http.StatusInternalServerError},
	} {
		if rec := askSignIn(t, c.sessions, http.MethodGet, c.sid, c.secret); rec.Code != c.want {
			t.Errorf("%s: %d, want %d", name, rec.Code, c.want)
		}
	}
}

func TestOnlyTheProductItselfSignsAPersonOut(t *testing.T) {
	sid, ended := uuid.New(), map[uuid.UUID]bool{}
	if rec := askSignIn(t, fakeSessions{ended: ended}, http.MethodDelete, sid.String(), "wrong"); rec.Code != http.StatusUnauthorized || ended[sid] {
		t.Fatalf("a wrong secret: %d, ended %v", rec.Code, ended[sid])
	}
	if rec := askSignIn(t, fakeSessions{ended: ended}, http.MethodDelete, sid.String(), "glyph-demo-secret"); rec.Code != http.StatusNoContent || !ended[sid] {
		t.Fatalf("%d, ended %v", rec.Code, ended[sid])
	}
}
