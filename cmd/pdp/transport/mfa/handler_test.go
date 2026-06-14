// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mfa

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
	"github.com/pquerna/otp/totp"

	"github.com/aurelion-solutions/backplane/internal/core/crypto"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
)

var tenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

// memFactors is an in-memory auth_mfa.FactorStore.
type memFactors struct {
	m map[uuid.UUID]*auth_mfa.StoredFactor
}

func (s memFactors) Upsert(_ context.Context, f *auth_mfa.StoredFactor) error {
	if f.ID == uuid.Nil {
		f.ID = uuid.New()
	}
	cp := *f
	s.m[f.SubjectID] = &cp
	return nil
}
func (s memFactors) GetBySubject(_ context.Context, _, subject uuid.UUID) (*auth_mfa.StoredFactor, error) {
	if f, ok := s.m[subject]; ok {
		return f, nil
	}
	return nil, auth_mfa.ErrNoFactor
}
func (s memFactors) GetActive(_ context.Context, _, subject uuid.UUID) (*auth_mfa.StoredFactor, error) {
	if f, ok := s.m[subject]; ok && f.Status == auth_mfa.StatusActive {
		return f, nil
	}
	return nil, auth_mfa.ErrNoFactor
}
func (s memFactors) Activate(_ context.Context, id uuid.UUID, at time.Time) error {
	for _, f := range s.m {
		if f.ID == id {
			f.Status = auth_mfa.StatusActive
			f.ConfirmedAt = &at
		}
	}
	return nil
}
func (s memFactors) TouchLastUsed(_ context.Context, _ uuid.UUID, _ time.Time) error { return nil }
func (s memFactors) Delete(_ context.Context, _, subject uuid.UUID) error {
	delete(s.m, subject)
	return nil
}

// fakeSessions resolves one cookie value to a fixed subject.
type fakeSessions struct {
	token   string
	subject *Subject
}

func (f fakeSessions) Resolve(_ context.Context, _ uuid.UUID, token string) (*Subject, error) {
	if token == f.token {
		return f.subject, nil
	}
	return nil, errNoSession
}

type sentinel struct{ s string }

func (e sentinel) Error() string { return e.s }

var errNoSession = sentinel{"no session"}

func newServer(t *testing.T) *echo.Echo {
	t.Helper()
	key, _ := crypto.NewEphemeralKey()
	svc, err := auth_mfa.NewService(memFactors{m: map[uuid.UUID]*auth_mfa.StoredFactor{}}, key, "Test")
	if err != nil {
		t.Fatalf("svc: %v", err)
	}
	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{
		MFA:           svc,
		Sessions:      fakeSessions{token: "good", subject: &Subject{ID: uuid.New(), Username: "alex.rivera"}},
		DefaultTenant: tenant,
	})
	return e
}

func req(e *echo.Echo, method, path, body string, withCookie bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	if withCookie {
		r.AddCookie(&http.Cookie{Name: DefaultCookieName, Value: "good"})
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, r)
	return rec
}

func TestEnrollConfirmStatus(t *testing.T) {
	e := newServer(t)

	// Status before enrol.
	st := req(e, http.MethodGet, "/mfa", "", true)
	if st.Code != http.StatusOK || !strings.Contains(st.Body.String(), `"enrolled":false`) {
		t.Fatalf("status before = %d %s", st.Code, st.Body.String())
	}

	// Enrol → secret + otpauth_url.
	en := req(e, http.MethodPost, "/mfa/totp/enroll", "", true)
	if en.Code != http.StatusOK {
		t.Fatalf("enroll = %d %s", en.Code, en.Body.String())
	}
	var body struct {
		Secret     string `json:"secret"`
		OtpauthURL string `json:"otpauth_url"`
	}
	if err := json.Unmarshal(en.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Secret == "" || !strings.HasPrefix(body.OtpauthURL, "otpauth://totp/") {
		t.Fatalf("bad enroll body: %+v", body)
	}

	// Still not enrolled until confirmed.
	if st := req(e, http.MethodGet, "/mfa", "", true); !strings.Contains(st.Body.String(), `"enrolled":false`) {
		t.Fatalf("enrolled true before confirm: %s", st.Body.String())
	}

	// Confirm with a valid code → 204, then status active.
	code, _ := totp.GenerateCode(body.Secret, time.Now())
	cf := req(e, http.MethodPost, "/mfa/totp/confirm", `{"code":"`+code+`"}`, true)
	if cf.Code != http.StatusNoContent {
		t.Fatalf("confirm = %d %s", cf.Code, cf.Body.String())
	}
	if st := req(e, http.MethodGet, "/mfa", "", true); !strings.Contains(st.Body.String(), `"enrolled":true`) {
		t.Fatalf("enrolled false after confirm: %s", st.Body.String())
	}
}

func TestEnrollRequiresSession(t *testing.T) {
	e := newServer(t)
	if rec := req(e, http.MethodPost, "/mfa/totp/enroll", "", false); rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestConfirmRejectsWrongCode(t *testing.T) {
	e := newServer(t)
	req(e, http.MethodPost, "/mfa/totp/enroll", "", true)
	bad := req(e, http.MethodPost, "/mfa/totp/confirm", `{"code":"000000"}`, true)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", bad.Code)
	}
}
