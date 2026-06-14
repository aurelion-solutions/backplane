// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
)

type fakeSetter struct {
	called bool
	hash   string
}

func (s *fakeSetter) SetCredential(_ context.Context, _ uuid.UUID, hash string) error {
	s.called = true
	s.hash = hash
	return nil
}

// newServerWithSetter mounts the login surface with a password Service that
// can set credentials, returning the server and the capturing setter.
func newServerWithSetter(t *testing.T) (*echo.Echo, *fakeSetter) {
	t.Helper()
	hash, err := auth_password.HashPassword("glyph-demo-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	setter := &fakeSetter{}
	pwd := auth_password.NewService(fakeUsers{u: &auth_password.User{
		ID:           uuid.New(),
		TenantID:     tenant,
		Username:     "alex.rivera",
		Email:        "alex.rivera@example.com",
		PasswordHash: hash,
		Status:       auth_password.StatusActive,
	}}, nil, setter)
	sess := auth_session.NewService(auth_session.Deps{
		Store: &fakeSessions{rows: map[uuid.UUID]*auth_session.Session{}},
		Config: func() auth_session.Config {
			return auth_session.Config{IdleTimeout: 30 * time.Minute, AbsoluteTimeout: 8 * time.Hour}
		},
	})
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{Password: pwd, Sessions: sess, DefaultTenant: tenant})
	return e, setter
}

func loginCookies(t *testing.T, e *echo.Echo) []*http.Cookie {
	t.Helper()
	rec := post(e, "/login", `{"username":"alex.rivera","password":"glyph-demo-password"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, body=%s", rec.Code, rec.Body.String())
	}
	return rec.Result().Cookies()
}

func TestAccountSecurity_RequiresSession(t *testing.T) {
	e, _ := newServerWithSetter(t)
	if rec := get(e, "/account/security", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /account/security no-cookie = %d, want 401", rec.Code)
	}
	if rec := post(e, "/account/password", `{"new_password":"x"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("POST /account/password no-cookie = %d, want 401", rec.Code)
	}
}

func TestAccountSecurity_ReportsHasPassword(t *testing.T) {
	e, _ := newServerWithSetter(t)
	cookies := loginCookies(t, e)
	rec := get(e, "/account/security", cookies)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"has_password":true`) {
		t.Fatalf("body = %s, want has_password:true", rec.Body.String())
	}
}

func TestSetPassword_ChangeWithCorrectCurrent(t *testing.T) {
	e, setter := newServerWithSetter(t)
	cookies := loginCookies(t, e)

	rec := post(e, "/account/password",
		`{"current_password":"glyph-demo-password","new_password":"brand-new-pass"}`, cookies)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if !setter.called {
		t.Fatal("setter not invoked")
	}
	if bcrypt.CompareHashAndPassword([]byte(setter.hash), []byte("brand-new-pass")) != nil {
		t.Error("stored hash does not verify the new password")
	}
}

func TestSetPassword_WrongCurrentRejected(t *testing.T) {
	e, setter := newServerWithSetter(t)
	cookies := loginCookies(t, e)

	rec := post(e, "/account/password",
		`{"current_password":"nope","new_password":"brand-new-pass"}`, cookies)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if setter.called {
		t.Error("setter must not run on a wrong current password")
	}
}

func TestSetPassword_WeakRejected(t *testing.T) {
	e, setter := newServerWithSetter(t)
	cookies := loginCookies(t, e)

	rec := post(e, "/account/password",
		`{"current_password":"glyph-demo-password","new_password":"short"}`, cookies)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if setter.called {
		t.Error("setter must not run for a weak password")
	}
}
