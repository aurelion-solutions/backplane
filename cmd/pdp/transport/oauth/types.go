// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth

import (
	"context"

	"github.com/google/uuid"
)

// DefaultCookieName is the session cookie read at /authorize when
// Deps.CookieName is empty. It mirrors the login transport's default.
const DefaultCookieName = "aurelion_session"

// SessionResolver resolves the human's SSO-session cookie into the subject
// the authorization code will be minted for. The login ceremony's
// auth_session.Service is wired behind it; an unresolvable token (absent,
// expired, revoked) returns an error so /authorize redirects to login.
type SessionResolver interface {
	Resolve(ctx context.Context, tenantID uuid.UUID, token string) (*Subject, error)
}

// Subject is the minimal identity the authorize endpoint needs.
type Subject struct {
	ID       uuid.UUID
	Username string
}

// errorBody is the RFC 6749 §5.2 token error response.
type errorBody struct {
	Error       string `json:"error"`
	Description string `json:"error_description,omitempty"`
}

// introspectBody is the RFC 7662 introspection response. Active is the
// only required field; the rest are present only when active.
type introspectBody struct {
	Active   bool     `json:"active"`
	Scope    string   `json:"scope,omitempty"`
	ClientID string   `json:"client_id,omitempty"`
	Sub      string   `json:"sub,omitempty"`
	Aud      []string `json:"aud,omitempty"`
	Iss      string   `json:"iss,omitempty"`
	Exp      int64    `json:"exp,omitempty"`
	Iat      int64    `json:"iat,omitempty"`
	Jti      string   `json:"jti,omitempty"`
	Tenant   string   `json:"tenant,omitempty"`
}

// metadataBody is the OIDC discovery / RFC 8414 metadata document, cut
// to what this thin server actually implements.
type metadataBody struct {
	Issuer                            string   `json:"issuer"`
	AuthorizationEndpoint             string   `json:"authorization_endpoint,omitempty"`
	TokenEndpoint                     string   `json:"token_endpoint"`
	IntrospectionEndpoint             string   `json:"introspection_endpoint"`
	JwksURI                           string   `json:"jwks_uri"`
	GrantTypesSupported               []string `json:"grant_types_supported"`
	TokenEndpointAuthMethodsSupported []string `json:"token_endpoint_auth_methods_supported"`
	ResponseTypesSupported            []string `json:"response_types_supported"`
	CodeChallengeMethodsSupported     []string `json:"code_challenge_methods_supported,omitempty"`
	ScopesSupported                   []string `json:"scopes_supported,omitempty"`
	SigningAlgValuesSupported         []string `json:"id_token_signing_alg_values_supported"`
}
