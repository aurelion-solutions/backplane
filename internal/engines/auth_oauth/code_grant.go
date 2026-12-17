// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

// Authorize validates an authorization request from a human who already
// holds an SSO session (the transport resolved SubjectID before calling), mints a single-use code bound to the client, the exact
// redirect_uri, the PKCE challenge, the granted scope, and the OIDC nonce,
// persists its hash, and returns what the transport needs to redirect the
// browser back to the client.
//
// Validation order matters: client identity and redirect_uri are checked
// first because a bad client_id or an unregistered redirect_uri is FATAL —
// the server must never redirect to an unvalidated URI. Everything after a
// valid redirect_uri is a *redirectable* error (the transport sends the
// RFC 6749 §4.1.2.1 error back to the client with state).
func (s *Service) Authorize(ctx context.Context, req AuthorizeRequest) (*AuthorizeResult, error) {
	c, err := s.clients.Lookup(ctx, req.TenantID, req.ClientID)
	if err != nil {
		return nil, ErrInvalidClient
	}
	if !redirectRegistered(c.RedirectURIs, req.RedirectURI) {
		return nil, ErrInvalidRedirectURI
	}
	// --- past here, errors are redirectable back to the client ---
	if req.ResponseType != ResponseTypeCode {
		return nil, ErrUnsupportedResponseType
	}
	if !contains(c.GrantTypes, GrantAuthorizationCode) {
		return nil, ErrUnauthorizedClient
	}
	// OAuth 2.1 mandates PKCE for every authorization-code flow; only S256.
	if req.CodeChallenge == "" || req.CodeChallengeMethod != pkceMethodS256 {
		return nil, ErrInvalidRequest
	}

	scope, err := resolveScope(req.Scope, c.Scopes)
	if err != nil {
		return nil, err
	}

	if _, err := s.admit(ctx, req.TenantID, req.SubjectID, c); err != nil {
		return nil, err
	}

	rawCode, err := randomToken()
	if err != nil {
		return nil, err
	}
	now := s.now()
	if err := s.codes.Save(ctx, &StoredCode{
		TenantID:            req.TenantID,
		CodeHash:            hashToken(rawCode),
		ClientID:            c.ClientID,
		RedirectURI:         req.RedirectURI,
		SubjectID:           req.SubjectID,
		SessionID:           req.SessionID,
		Scope:               scope,
		CodeChallenge:       req.CodeChallenge,
		CodeChallengeMethod: req.CodeChallengeMethod,
		Nonce:               req.Nonce,
		ExpiresAt:           now.Add(s.codeTTL),
	}); err != nil {
		return nil, err
	}

	return &AuthorizeResult{Code: rawCode, State: req.State, RedirectURI: req.RedirectURI}, nil
}

// ExchangeCode runs the authorization_code grant: it consumes the code
// (single-use), verifies the PKCE code_verifier, the redirect_uri / client
// binding, and the client secret for confidential clients, then mints an
// access token (sub = the human's directory-user id) and, when the granted
// scope includes "openid", a signed OIDC id_token. Every binding failure
// collapses to ErrInvalidGrant — the caller must not learn which.
func (s *Service) ExchangeCode(ctx context.Context, req CodeExchangeRequest) (*TokenResponse, error) {
	stored, err := s.codes.Consume(ctx, req.TenantID, hashToken(req.Code))
	if err != nil {
		return nil, ErrInvalidGrant
	}
	now := s.now()
	if now.After(stored.ExpiresAt) {
		return nil, ErrInvalidGrant
	}
	if stored.ClientID != req.ClientID || stored.RedirectURI != req.RedirectURI {
		return nil, ErrInvalidGrant
	}

	c, err := s.clients.Lookup(ctx, req.TenantID, req.ClientID)
	if err != nil {
		return nil, ErrInvalidClient
	}
	// Confidential clients authenticate at the token endpoint; public
	// clients rely on PKCE alone.
	if c.Type == TypeConfidential {
		if c.SecretHash == "" || !verifySecret(c.SecretHash, req.ClientSecret) {
			return nil, ErrInvalidClient
		}
	}
	if !verifyPKCE(stored.CodeChallenge, req.CodeVerifier) {
		return nil, ErrInvalidGrant
	}

	// Again here: the person may have been suspended, or lost their role,
	// since the code was minted.
	person, err := s.admit(ctx, stored.TenantID, stored.SubjectID, c)
	if err != nil {
		return nil, ErrInvalidGrant
	}

	access, err := s.mintAccessToken(now, stored.SubjectID.String(), c.ClientID, stored.Scope, stored.TenantID)
	if err != nil {
		return nil, err
	}
	resp := &TokenResponse{
		AccessToken: access,
		TokenType:   "Bearer",
		ExpiresIn:   int(s.ttl.Seconds()),
		Scope:       stored.Scope,
	}
	if scopeContains(stored.Scope, scopeOpenID) {
		idToken, err := s.mintIDToken(now, stored, c.ClientID, person)
		if err != nil {
			return nil, err
		}
		resp.IDToken = idToken
	}
	return resp, nil
}

// SignedIn tells a client, by its own secret, who a person signed in to it
// is now: the same answer the id_token gave, asked for anew. ErrAccessDenied
// when they may no longer be let in.
func (s *Service) SignedIn(ctx context.Context, tenantID, subjectID uuid.UUID, c *Client) (*Person, error) {
	return s.admit(ctx, tenantID, subjectID, c)
}

// AuthenticateClient checks a confidential client's id and secret.
func (s *Service) AuthenticateClient(ctx context.Context, tenantID uuid.UUID, clientID, secret string) (*Client, error) {
	c, err := s.clients.Lookup(ctx, tenantID, clientID)
	if err != nil || c.Type != TypeConfidential || c.SecretHash == "" || !verifySecret(c.SecretHash, secret) {
		return nil, ErrInvalidClient
	}
	return c, nil
}

// admit tells who the subject is in client c, or ErrAccessDenied when they
// may not be let into it.
func (s *Service) admit(ctx context.Context, tenantID, subjectID uuid.UUID, c *Client) (*Person, error) {
	p, err := s.people.Person(ctx, tenantID, subjectID, c.ClientID)
	if err != nil {
		return nil, err
	}
	if len(c.Roles) == 0 {
		p.Role = ""
	} else if !contains(c.Roles, p.Role) {
		return nil, ErrAccessDenied
	}
	return p, nil
}

// mintAccessToken issues a human-subject access token. Same claim shape as
// the client_credentials token, but sub is the directory user, not the
// client.
func (s *Service) mintAccessToken(now time.Time, sub, clientID, scope string, tenantID uuid.UUID) (string, error) {
	tok, err := jwt.NewBuilder().
		Issuer(s.issuer).
		Subject(sub).
		Audience([]string{s.issuer}).
		IssuedAt(now).
		Expiration(now.Add(s.ttl)).
		JwtID(uuid.NewString()).
		Claim("scope", scope).
		Claim("client_id", clientID).
		Claim("tenant", tenantID.String()).
		Build()
	if err != nil {
		return "", err
	}
	return s.signer.Sign(tok)
}

// mintIDToken issues the OIDC id_token: who the person is and, for a
// client that declares roles, their `role` in it. sid names the SSO
// session, by which a client asks whether the person is still signed in. aud is the client; nonce is echoed
// when the client sent one; auth_time approximates "now" (a finer auth_time
// arrives with the session's authenticated-at timestamp in a later cut).
func (s *Service) mintIDToken(now time.Time, stored *StoredCode, clientID string, p *Person) (string, error) {
	b := jwt.NewBuilder().
		Issuer(s.issuer).
		Subject(stored.SubjectID.String()).
		Audience([]string{clientID}).
		IssuedAt(now).
		Expiration(now.Add(s.ttl)).
		Claim("auth_time", now.Unix()).
		Claim("sid", stored.SessionID.String()).
		Claim("preferred_username", p.Username)
	for _, claim := range []struct{ scope, name, value string }{
		{scopeEmail, "email", p.Email},
		{scopeProfile, "name", p.DisplayName},
		{scopeOpenID, "role", p.Role},
	} {
		if claim.value != "" && scopeContains(stored.Scope, claim.scope) {
			b = b.Claim(claim.name, claim.value)
		}
	}
	if stored.Nonce != "" {
		b = b.Claim("nonce", stored.Nonce)
	}
	tok, err := b.Build()
	if err != nil {
		return "", err
	}
	return s.signer.Sign(tok)
}

// redirectRegistered reports whether uri matches one of the client's
// registered redirect URIs: exactly, with no prefix and no wildcard
// (OAuth 2.1 §1.5). The one allowance is a loopback IP address: a program
// on the person's machine listens on whatever port is free, so for a
// registered http://127.0.0.1/... or http://[::1]/... any port matches as
// long as everything else is the same (RFC 8252 §7.3).
func redirectRegistered(registered []string, uri string) bool {
	if uri == "" {
		return false
	}
	for _, r := range registered {
		if r == uri || loopbackMatch(r, uri) {
			return true
		}
	}
	return false
}

// loopbackMatch reports whether uri is the registered loopback redirect
// with a port added. The registered one must name no port of its own.
func loopbackMatch(registered, uri string) bool {
	r, err := url.Parse(registered)
	if err != nil || r.Scheme != "http" || r.Port() != "" || !isLoopbackIP(r.Hostname()) {
		return false
	}
	u, err := url.Parse(uri)
	if err != nil || u.Port() == "" {
		return false
	}
	return u.Scheme == r.Scheme && u.Hostname() == r.Hostname() &&
		u.EscapedPath() == r.EscapedPath() && u.RawQuery == r.RawQuery &&
		u.User == nil && u.Fragment == ""
}

func isLoopbackIP(host string) bool {
	return host == "127.0.0.1" || host == "::1"
}

// verifyPKCE checks that BASE64URL(SHA256(verifier)) equals the stored
// challenge, constant-time.
func verifyPKCE(challenge, verifier string) bool {
	if challenge == "" || verifier == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}

// randomToken returns a 32-byte URL-safe random string — the raw
// authorization code.
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashToken is the SHA-256 hex digest stored / looked up for a code.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// scopeContains reports whether a space-delimited scope string contains
// want.
func scopeContains(scope, want string) bool {
	for _, s := range strings.Fields(scope) {
		if s == want {
			return true
		}
	}
	return false
}
