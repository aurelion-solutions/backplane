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
	"github.com/pquerna/otp/totp"

	"github.com/aurelion-solutions/backplane/internal/core/crypto"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
)

// memFactors is an in-memory auth_mfa.FactorStore keyed by subject.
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

// newMFAServer wires a login server whose single user has an active TOTP
// factor, and returns the server plus the factor's secret (to mint codes).
func newMFAServer(t *testing.T) (*echo.Echo, string) {
	t.Helper()
	userID := uuid.New()
	hash, _ := auth_password.HashPassword("glyph-demo-password")
	pwd := auth_password.NewService(fakeUsers{u: &auth_password.User{
		ID: userID, TenantID: tenant, Username: "alex.rivera",
		PasswordHash: hash, Status: auth_password.StatusActive,
	}}, nil, nil)
	sess := auth_session.NewService(auth_session.Deps{
		Store: &fakeSessions{rows: map[uuid.UUID]*auth_session.Session{}},
		Config: func() auth_session.Config {
			return auth_session.Config{IdleTimeout: 30 * time.Minute, AbsoluteTimeout: 8 * time.Hour}
		},
	})

	key, _ := crypto.NewEphemeralKey()
	mfaSvc, err := auth_mfa.NewService(memFactors{m: map[uuid.UUID]*auth_mfa.StoredFactor{}}, key, "Test")
	if err != nil {
		t.Fatalf("mfa service: %v", err)
	}
	// Enrol + confirm so the user has an active factor.
	enroll, err := mfaSvc.BeginEnroll(context.Background(), tenant, userID, "alex.rivera")
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	code, _ := totp.GenerateCode(enroll.Secret, time.Now())
	if err := mfaSvc.ConfirmEnroll(context.Background(), tenant, userID, code); err != nil {
		t.Fatalf("confirm: %v", err)
	}

	e := echo.New()
	RegisterRoutes(e.Group(""), Deps{
		Password: pwd, Sessions: sess, MFA: mfaSvc, DefaultTenant: tenant,
	})
	return e, enroll.Secret
}

func TestLogin_MFARequiredThenCompletes(t *testing.T) {
	e, secret := newMFAServer(t)

	// Step one: correct password → mfa_required, a pending cookie, and NO
	// session cookie yet.
	step1 := post(e, "/login", `{"username":"alex.rivera","password":"glyph-demo-password"}`, nil)
	if step1.Code != http.StatusOK {
		t.Fatalf("login status = %d, body=%s", step1.Code, step1.Body.String())
	}
	if !strings.Contains(step1.Body.String(), `"mfa_required":true`) {
		t.Fatalf("expected mfa_required, got %s", step1.Body.String())
	}
	var pending *http.Cookie
	for _, ck := range step1.Result().Cookies() {
		if ck.Name == DefaultPendingCookie && ck.Value != "" {
			pending = ck
		}
		if ck.Name == DefaultCookieName && ck.Value != "" {
			t.Fatal("session cookie set before MFA completed")
		}
	}
	if pending == nil {
		t.Fatal("no pending cookie set")
	}

	// Step two, wrong code → 401, still no session.
	bad := post(e, "/login/mfa", `{"code":"000000"}`, []*http.Cookie{pending})
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("bad code status = %d, want 401", bad.Code)
	}

	// Step two, correct code → session cookie, whoami works.
	code, _ := totp.GenerateCode(secret, time.Now())
	ok := post(e, "/login/mfa", `{"code":"`+code+`"}`, []*http.Cookie{pending})
	if ok.Code != http.StatusOK {
		t.Fatalf("mfa status = %d, body=%s", ok.Code, ok.Body.String())
	}
	var session *http.Cookie
	for _, ck := range ok.Result().Cookies() {
		if ck.Name == DefaultCookieName && ck.Value != "" {
			session = ck
		}
	}
	if session == nil {
		t.Fatal("no session cookie after MFA")
	}
	who := get(e, "/session", []*http.Cookie{session})
	if who.Code != http.StatusOK || !strings.Contains(who.Body.String(), "alex.rivera") {
		t.Fatalf("whoami after mfa = %d %s", who.Code, who.Body.String())
	}
}

func TestLoginMFA_NoPendingCookie(t *testing.T) {
	e, _ := newMFAServer(t)
	rec := post(e, "/login/mfa", `{"code":"123456"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
