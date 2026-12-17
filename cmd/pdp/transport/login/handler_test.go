// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
)

var tenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// --- fakes ---

type fakeUsers struct{ u *auth_password.User }

func (f fakeUsers) Lookup(_ context.Context, _ uuid.UUID, username string) (*auth_password.User, error) {
	if f.u != nil && f.u.Username == username {
		return f.u, nil
	}
	return nil, nil
}

type fakeSessions struct {
	rows map[uuid.UUID]*auth_session.Session
	// refuse is what Create answers instead of keeping the session.
	refuse error
}

func (f *fakeSessions) Create(_ context.Context, s *auth_session.Session) error {
	if f.refuse != nil {
		return f.refuse
	}
	cp := *s
	f.rows[s.ID] = &cp
	return nil
}

func (f *fakeSessions) GetByTokenHash(_ context.Context, tenantID uuid.UUID, hash string) (*auth_session.Session, error) {
	for _, s := range f.rows {
		if s.TenantID == tenantID && s.TokenHash == hash {
			cp := *s
			return &cp, nil
		}
	}
	return nil, nil
}

func (f *fakeSessions) GetByID(_ context.Context, tenantID, id uuid.UUID) (*auth_session.Session, error) {
	if s, ok := f.rows[id]; ok && s.TenantID == tenantID {
		cp := *s
		return &cp, nil
	}
	return nil, nil
}

func (f *fakeSessions) Touch(_ context.Context, id uuid.UUID, t time.Time) error {
	if s, ok := f.rows[id]; ok {
		s.LastSeenAt = t
	}
	return nil
}

func (f *fakeSessions) Revoke(_ context.Context, id uuid.UUID, t time.Time) error {
	if s, ok := f.rows[id]; ok {
		s.RevokedAt = &t
	}
	return nil
}

func (f *fakeSessions) ListActiveBySubject(_ context.Context, _, _ uuid.UUID, _ time.Time) ([]*auth_session.Session, error) {
	return nil, nil
}

type fakeRecorder struct{ records []SignInRecord }

func (r *fakeRecorder) Record(_ context.Context, in SignInRecord) error {
	r.records = append(r.records, in)
	return nil
}

func newServer(t *testing.T) *echo.Echo {
	t.Helper()
	e, _ := newServerWithRecorder(t)
	return e
}

func newServerWithRecorder(t *testing.T) (*echo.Echo, *fakeRecorder) {
	t.Helper()
	return newServerWithSessions(t, &fakeSessions{rows: map[uuid.UUID]*auth_session.Session{}})
}

func newServerWithSessions(t *testing.T, store *fakeSessions) (*echo.Echo, *fakeRecorder) {
	t.Helper()
	hash, err := auth_password.HashPassword("glyph-demo-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	pwd := auth_password.NewService(fakeUsers{u: &auth_password.User{
		ID:           uuid.New(),
		TenantID:     tenant,
		Username:     "alex.rivera",
		Email:        "alex.rivera@example.com",
		DisplayName:  "Alex Rivera",
		PasswordHash: hash,
		Status:       auth_password.StatusActive,
	}}, nil, nil)
	sess := auth_session.NewService(auth_session.Deps{
		Store: store,
		Config: func() auth_session.Config {
			return auth_session.Config{
				IdleTimeout:     30 * time.Minute,
				AbsoluteTimeout: 8 * time.Hour,
			}
		},
	})

	rec := &fakeRecorder{}
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{
		Password:      pwd,
		Sessions:      sess,
		DefaultTenant: tenant,
		Recorder:      rec,
	})
	return e, rec
}

func post(e *echo.Echo, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func get(e *echo.Echo, path string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for _, ck := range cookies {
		req.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestLogin_ASuspendedPersonGetsNoSessionWhateverTheyProved(t *testing.T) {
	e, log := newServerWithSessions(t, &fakeSessions{refuse: auth_session.ErrSubjectRefused})
	rec := post(e, "/login", `{"username":"alex.rivera","password":"glyph-demo-password"}`, nil)
	if rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("status = %d, cookies = %v; want 401 and none", rec.Code, rec.Result().Cookies())
	}
	if len(log.records) != 1 || log.records[0].Outcome != OutcomeFailed {
		t.Fatalf("sign-in log = %+v, want one failed attempt", log.records)
	}
}

func TestLogin_SetsCookieAndWhoami(t *testing.T) {
	e := newServer(t)

	rec := post(e, "/login", `{"username":"alex.rivera","password":"glyph-demo-password"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Value == "" {
		t.Fatal("login did not set a session cookie")
	}
	if !cookies[0].HttpOnly {
		t.Fatal("session cookie must be HttpOnly")
	}

	// whoami with the cookie
	who := get(e, "/session", cookies)
	if who.Code != http.StatusOK {
		t.Fatalf("session status = %d, body=%s", who.Code, who.Body.String())
	}
	if !strings.Contains(who.Body.String(), "alex.rivera") {
		t.Fatalf("whoami missing user: %s", who.Body.String())
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	e := newServer(t)
	rec := post(e, "/login", `{"username":"alex.rivera","password":"wrong"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("failed login must not set a cookie")
	}
}

func TestWhoami_NoCookie(t *testing.T) {
	e := newServer(t)
	rec := get(e, "/session", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestLogout_RevokesSession(t *testing.T) {
	e := newServer(t)
	login := post(e, "/login", `{"username":"alex.rivera","password":"glyph-demo-password"}`, nil)
	cookies := login.Result().Cookies()

	out := post(e, "/logout", "", cookies)
	if out.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d", out.Code)
	}
	// the original cookie must no longer resolve
	who := get(e, "/session", cookies)
	if who.Code != http.StatusUnauthorized {
		t.Fatalf("session after logout = %d, want 401", who.Code)
	}
}

func TestLogin_RecordsAttempts(t *testing.T) {
	e, rec := newServerWithRecorder(t)

	post(e, "/login", `{"username":"alex.rivera","password":"glyph-demo-password"}`, nil)
	post(e, "/login", `{"username":"ghost","password":"nope"}`, nil)

	if len(rec.records) != 2 {
		t.Fatalf("recorded %d attempts, want 2", len(rec.records))
	}
	if rec.records[0].Outcome != OutcomeSuccess || rec.records[0].Username != "alex.rivera" {
		t.Fatalf("first record = %+v, want success/alex.rivera", rec.records[0])
	}
	if rec.records[1].Outcome != OutcomeFailed || rec.records[1].Username != "ghost" {
		t.Fatalf("second record = %+v, want failed/ghost (unknown user still recorded)", rec.records[1])
	}
}
