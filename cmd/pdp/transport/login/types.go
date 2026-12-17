// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login

import (
	"context"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_magiclink"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_passkey"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_session"
)

// DefaultCookieName is the session cookie's name when Deps.CookieName is
// empty. DefaultPendingCookie holds the between-steps MFA token.
const (
	DefaultCookieName    = "aurelion_session"
	DefaultPendingCookie = "aurelion_mfa_pending"
)

// Sign-in attempt outcomes recorded by the ceremony.
const (
	OutcomeSuccess  = "success"
	OutcomeFailed   = "failed"
	methodPassword  = "password"
	methodTOTP      = "totp"
	methodMagicLink = "magic_link"
	methodPasskey   = "passkey"
)

// SignInRecorder persists a sign-in attempt (success or failure) for the
// audit log. Optional — a nil recorder skips recording. Recording is
// never allowed to fail the login itself.
type SignInRecorder interface {
	Record(ctx context.Context, in SignInRecord) error
}

// SignInRecord is one attempt to record.
type SignInRecord struct {
	TenantID uuid.UUID
	// SubjectID is who signed in; zero for a failed attempt.
	SubjectID uuid.UUID
	Username  string
	Method    string
	Outcome   string
	IP        string
	UserAgent string
}

// Deps bundles what the login surface needs from the host process.
type Deps struct {
	Password *auth_password.Service
	Sessions *auth_session.Service
	// MFA gates the session on a second factor when the subject has one.
	// Nil disables the second step (password-only login).
	MFA *auth_mfa.Service
	// MagicLink powers passwordless email login. Nil disables it.
	MagicLink *auth_magiclink.Service
	// Passkey powers WebAuthn (discoverable) login. Nil disables it.
	Passkey *auth_passkey.Service
	// DefaultTenant scopes login until per-tenant realm resolution lands
	// (realm = tenant).
	DefaultTenant uuid.UUID
	// Recorder writes the sign-in log (optional).
	Recorder SignInRecorder
	// CookieName overrides DefaultCookieName.
	CookieName string
	// Secure sets the cookie Secure flag. False in local dev (plain
	// http), true behind TLS.
	Secure bool
}

func (d Deps) cookieName() string {
	if d.CookieName != "" {
		return d.CookieName
	}
	return DefaultCookieName
}

// mfaRequest is the POST /login/mfa body (the second step). RememberMe is
// re-sent from the first step so the minted session honours it.
type mfaRequest struct {
	Code       string `json:"code"`
	RememberMe bool   `json:"remember_me"`
}

// mfaRequiredBody tells the client the password step passed but a second
// factor is needed; it should now POST the code to /login/mfa.
type mfaRequiredBody struct {
	MFARequired bool `json:"mfa_required"`
}

// magicStartRequest is the POST /login/magic-link/start body.
type magicStartRequest struct {
	Email string `json:"email"`
	// ReturnTo is the page of the sign-in UI the link goes on to.
	ReturnTo string `json:"return_to"`
}

// magicVerifyRequest is the POST /login/magic-link/verify body.
type magicVerifyRequest struct {
	Token string `json:"token"`
}

// loginRequest is the POST /login body.
type loginRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	RememberMe bool   `json:"remember_me"`
}

// setPasswordRequest is the POST /account/password body. CurrentPassword is
// required only when the signed-in user already has a password.
type setPasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// securityStatusBody is returned by GET /account/security so the UI can
// choose between "set a password" and "change password".
type securityStatusBody struct {
	HasPassword bool `json:"has_password"`
}

// userBody is the public view of the authenticated user.
type userBody struct {
	Username    string `json:"username"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

// sessionBody is returned by POST /login and GET /session.
type sessionBody struct {
	SID        string   `json:"sid,omitempty"`
	User       userBody `json:"user"`
	ExpiresAt  string   `json:"expires_at"`
	LastSeenAt string   `json:"last_seen_at,omitempty"`
}

// errorBody is the error envelope, mirroring the oauth transport shape.
type errorBody struct {
	Error       string `json:"error"`
	Description string `json:"error_description,omitempty"`
}
