// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package passkey

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_passkey"
)

var tenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

type memStore struct {
	rows []*auth_passkey.StoredCredential
}

func (s *memStore) Create(_ context.Context, c *auth_passkey.StoredCredential) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	s.rows = append(s.rows, c)
	return nil
}
func (s *memStore) ListBySubject(_ context.Context, _, subject uuid.UUID) ([]*auth_passkey.StoredCredential, error) {
	var out []*auth_passkey.StoredCredential
	for _, r := range s.rows {
		if r.SubjectID == subject {
			out = append(out, r)
		}
	}
	return out, nil
}
func (s *memStore) GetByCredentialID(_ context.Context, _ []byte) (*auth_passkey.StoredCredential, error) {
	return nil, auth_passkey.ErrUnknownCredential
}
func (s *memStore) UpdateAfterLogin(_ context.Context, _ uuid.UUID, _ []byte, _ time.Time) error {
	return nil
}
func (s *memStore) Delete(_ context.Context, _, subject, id uuid.UUID) error {
	for i, r := range s.rows {
		if r.ID == id && r.SubjectID == subject {
			s.rows = append(s.rows[:i], s.rows[i+1:]...)
			return nil
		}
	}
	return auth_passkey.ErrNotFound
}

type memUsers struct{}

func (memUsers) ByID(_ context.Context, t, s uuid.UUID) (*auth_passkey.DirectoryUser, error) {
	return &auth_passkey.DirectoryUser{ID: s, TenantID: t, Username: "alex.rivera"}, nil
}

type fakeSessions struct {
	token   string
	subject *Subject
}

func (f fakeSessions) Resolve(_ context.Context, _ uuid.UUID, token string) (*Subject, error) {
	if token == f.token {
		return f.subject, nil
	}
	return nil, sentinel{"no session"}
}

type sentinel struct{ s string }

func (e sentinel) Error() string { return e.s }

func newServer(t *testing.T) (*echo.Echo, *memStore, uuid.UUID) {
	t.Helper()
	wa, err := webauthn.New(&webauthn.Config{
		RPID: "localhost", RPDisplayName: "Test", RPOrigins: []string{"http://localhost:3004"},
	})
	if err != nil {
		t.Fatalf("webauthn: %v", err)
	}
	store := &memStore{}
	svc := auth_passkey.NewService(wa, store, memUsers{}, []byte("0123456789abcdef0123456789abcdef"))
	subjectID := uuid.New()
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{
		Passkey:       svc,
		Sessions:      fakeSessions{token: "good", subject: &Subject{ID: subjectID, Username: "alex.rivera"}},
		DefaultTenant: tenant,
	})
	return e, store, subjectID
}

func do(e *echo.Echo, method, path, body string, withCookie bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if withCookie {
		r.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: "good"})
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r)
	return rec
}

func TestRoutesRequireSession(t *testing.T) {
	e, _, _ := newServer(t)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/passkeys"},
		{http.MethodPost, "/passkeys/register/begin"},
		{http.MethodPost, "/passkeys/register/finish"},
		{http.MethodDelete, "/passkeys/" + uuid.New().String()},
	} {
		if rec := do(e, tc.method, tc.path, "{}", false); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s no-cookie = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}
}

func TestListEmpty(t *testing.T) {
	e, _, _ := newServer(t)
	rec := do(e, http.MethodGet, "/passkeys", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
		t.Fatalf("body = %q, want []", got)
	}
}

func TestRegisterBeginReturnsOptionsAndStateCookie(t *testing.T) {
	e, _, _ := newServer(t)
	rec := do(e, http.MethodPost, "/passkeys/register/begin", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	for _, want := range []string{`"publicKey"`, `"challenge"`, `"rp"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("options missing %q: %s", want, rec.Body.String())
		}
	}
	var hasState bool
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == stateCookie && ck.Value != "" {
			hasState = true
		}
	}
	if !hasState {
		t.Error("register/begin did not set the ceremony-state cookie")
	}
}

func TestDeleteUnknownIsNotFound(t *testing.T) {
	e, _, _ := newServer(t)
	rec := do(e, http.MethodDelete, "/passkeys/"+uuid.New().String(), "", true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
