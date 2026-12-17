// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"time"

	"github.com/google/uuid"
)

// Client type — mirrors inventory/oauth_clients but kept engine-local so
// the engine does not import inventory.
const (
	TypeConfidential = "confidential"
	TypePublic       = "public"
)

// Client is the engine's view of a registered client, returned by the
// ClientStore port. Decoupled from the inventory row so the engine has
// no bun / inventory dependency.
type Client struct {
	TenantID     uuid.UUID
	ClientID     string
	Type         string
	SecretHash   string
	GrantTypes   []string
	Scopes       []string
	RedirectURIs []string
	// Roles are what a person may be in this client. When it declares any,
	// only people given one of them get in.
	Roles []string
}

// Person is who a token is minted for, as they are now.
type Person struct {
	Username    string
	Email       string
	DisplayName string
	// Role is what the person is in the client asking; empty when nothing.
	Role string
}

// ClientCredentialsRequest is the input to the client_credentials grant.
// Scope is a space-delimited subset of the client's allowed scopes;
// empty means "all allowed scopes".
type ClientCredentialsRequest struct {
	TenantID     uuid.UUID
	ClientID     string
	ClientSecret string
	Scope        string
}

// TokenResponse is the RFC 6749 token endpoint success body. IDToken is
// present only for the authorization-code grant when the granted scope
// includes "openid".
type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Scope       string `json:"scope,omitempty"`
	IDToken     string `json:"id_token,omitempty"`
}

// AuthorizeRequest is the input to the /authorize endpoint. The transport
// has already resolved the human's SSO session into SubjectID /
// SubjectUsername before calling — the engine never touches cookies.
type AuthorizeRequest struct {
	TenantID            uuid.UUID
	ClientID            string
	RedirectURI         string
	ResponseType        string
	Scope               string
	State               string
	CodeChallenge       string
	CodeChallengeMethod string
	Nonce               string
	SubjectID           uuid.UUID
	// SessionID is the SSO session the person came with.
	SessionID uuid.UUID
}

// AuthorizeResult is what the transport needs to redirect the browser back
// to the client: RedirectURI?code=Code&state=State.
type AuthorizeResult struct {
	Code        string
	State       string
	RedirectURI string
}

// CodeExchangeRequest is the input to the authorization_code grant at
// /token. ClientSecret is empty for public (PKCE-only) clients.
type CodeExchangeRequest struct {
	TenantID     uuid.UUID
	Code         string
	RedirectURI  string
	ClientID     string
	ClientSecret string
	CodeVerifier string
}

// StoredCode is the engine's view of a persisted authorization code,
// carried across the CodeStore port. CodeHash is the SHA-256 hex of the
// opaque code — the engine hashes before persisting and before consuming,
// so the store never sees the raw code.
type StoredCode struct {
	TenantID            uuid.UUID
	CodeHash            string
	ClientID            string
	RedirectURI         string
	SubjectID           uuid.UUID
	SessionID           uuid.UUID
	Scope               string
	CodeChallenge       string
	CodeChallengeMethod string
	Nonce               string
	ExpiresAt           time.Time
}

// Claims is the validated content of an access token.
type Claims struct {
	Issuer    string
	Subject   string
	Audience  []string
	Scope     string
	TenantID  string
	ClientID  string
	JwtID     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}
