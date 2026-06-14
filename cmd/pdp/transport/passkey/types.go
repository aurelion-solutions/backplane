// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package passkey

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_passkey"
)

// DefaultCookieName is the SSO-session cookie these self-service routes
// authenticate with — the same cookie the login ceremony sets.
const DefaultCookieName = "aurelion_session"

// stateCookie holds the signed, short-lived registration ceremony state
// between begin and finish (the challenge, not a session).
const stateCookie = "aurelion_passkey_reg"

// SessionResolver turns the SSO cookie into the acting subject.
type SessionResolver interface {
	Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*Subject, error)
}

// Subject is the authenticated human managing their own passkeys.
type Subject struct {
	ID       uuid.UUID
	Username string
}

// Deps bundles what the passkey self-service surface needs.
type Deps struct {
	Passkey       *auth_passkey.Service
	Sessions      SessionResolver
	DefaultTenant uuid.UUID
	CookieName    string
	// Secure sets the ceremony-state cookie's Secure flag (false in dev).
	Secure bool
}

func (d Deps) cookieName() string {
	if d.CookieName != "" {
		return d.CookieName
	}
	return DefaultCookieName
}

// registerFinishRequest is the POST /passkeys/register/finish body: the
// user's chosen label plus the raw authenticator attestation response.
type registerFinishRequest struct {
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response"`
}

// errorBody is the error envelope, mirroring the other pdp transports.
type errorBody struct {
	Error string `json:"error"`
}
