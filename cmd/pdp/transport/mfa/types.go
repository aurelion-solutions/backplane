// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mfa

import (
	"context"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
)

// DefaultCookieName is the SSO-session cookie these self-service routes
// authenticate with — the same cookie the login ceremony sets.
const DefaultCookieName = "aurelion_session"

// SessionResolver turns the SSO cookie into the acting subject. The login
// ceremony's auth_session.Service is wired behind it.
type SessionResolver interface {
	Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*Subject, error)
}

// Subject is the authenticated human managing their own factors.
type Subject struct {
	ID       uuid.UUID
	Username string
}

// Deps bundles what the MFA self-service surface needs.
type Deps struct {
	MFA           *auth_mfa.Service
	Sessions      SessionResolver
	DefaultTenant uuid.UUID
	CookieName    string
}

func (d Deps) cookieName() string {
	if d.CookieName != "" {
		return d.CookieName
	}
	return DefaultCookieName
}

// enrollBody is returned by POST /mfa/totp/enroll — what the client renders
// as a QR (otpauth_url) and a manual key (secret).
type enrollBody struct {
	Secret     string `json:"secret"`
	OtpauthURL string `json:"otpauth_url"`
}

// codeRequest is the POST /mfa/totp/confirm body.
type codeRequest struct {
	Code string `json:"code"`
}

// statusBody is returned by GET /mfa.
type statusBody struct {
	Enrolled bool `json:"enrolled"`
}

type errorBody struct {
	Error string `json:"error"`
}
