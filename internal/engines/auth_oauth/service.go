// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

// Supported grant_type / response_type values.
const (
	GrantClientCredentials = "client_credentials"
	GrantAuthorizationCode = "authorization_code"
	ResponseTypeCode       = "code"

	// pkceMethodS256 is the only PKCE method accepted (OAuth 2.1 forbids
	// "plain").
	pkceMethodS256 = "S256"
	// scopeOpenID triggers id_token minting on the authorization-code
	// grant.
	scopeOpenID = "openid"
	// scopeEmail and scopeProfile put the email and the name in it.
	scopeEmail   = "email"
	scopeProfile = "profile"
)

// ClientStore is the narrow port the engine reads clients through. The
// composition root wires the inventory/oauth_clients repository behind
// it, keeping the engine free of inventory / bun imports.
type ClientStore interface {
	Lookup(ctx context.Context, tenantID uuid.UUID, clientID string) (*Client, error)
}

// CodeStore is the narrow port for authorization-code persistence. Save
// stores a freshly minted code; Consume atomically reads-and-deletes it
// (single-use), returning ErrInvalidGrant when none matches.
type CodeStore interface {
	Save(ctx context.Context, code *StoredCode) error
	Consume(ctx context.Context, tenantID uuid.UUID, codeHash string) (*StoredCode, error)
}

// PeopleStore is the narrow port the engine reads people through: who
// the subject is now and their role in the client. Returns
// ErrAccessDenied for a subject who is suspended or gone.
type PeopleStore interface {
	Person(ctx context.Context, tenantID, subjectID uuid.UUID, clientID string) (*Person, error)
}

// Service is the authorization-server engine. It is stateless beyond its
// dependencies and safe for concurrent use.
type Service struct {
	clients ClientStore
	codes   CodeStore
	people  PeopleStore
	signer  *Signer
	issuer  string
	ttl     time.Duration
	codeTTL time.Duration
	now     func() time.Time
}

// NewService wires the engine. issuer is the token iss claim and the
// audience for issued tokens; ttl is the access-token lifetime; codeTTL is
// the authorization-code lifetime (~1m). codes and people may be nil for a
// client_credentials-only deployment.
func NewService(clients ClientStore, codes CodeStore, people PeopleStore, signer *Signer, issuer string, ttl, codeTTL time.Duration) *Service {
	return &Service{
		clients: clients,
		codes:   codes,
		people:  people,
		signer:  signer,
		issuer:  issuer,
		ttl:     ttl,
		codeTTL: codeTTL,
		now:     time.Now,
	}
}

// Issuer returns the configured issuer URL.
func (s *Service) Issuer() string { return s.issuer }

// JWKS returns the public key set served at the jwks endpoint.
func (s *Service) JWKS() jwk.Set { return s.signer.PublicSet() }

// IssueClientCredentials authenticates a confidential client and mints a
// signed access token. Lookup failure, wrong secret, and wrong client
// type all collapse to ErrInvalidClient — the caller must not learn
// which.
func (s *Service) IssueClientCredentials(ctx context.Context, req ClientCredentialsRequest) (*TokenResponse, error) {
	c, err := s.AuthenticateClient(ctx, req.TenantID, req.ClientID, req.ClientSecret)
	if err != nil {
		return nil, err
	}
	if !contains(c.GrantTypes, GrantClientCredentials) {
		return nil, ErrUnauthorizedClient
	}

	scope, err := resolveScope(req.Scope, c.Scopes)
	if err != nil {
		return nil, err
	}

	now := s.now()
	tok, err := jwt.NewBuilder().
		Issuer(s.issuer).
		Subject(c.ClientID).
		Audience([]string{s.issuer}).
		IssuedAt(now).
		Expiration(now.Add(s.ttl)).
		JwtID(uuid.NewString()).
		Claim("scope", scope).
		Claim("client_id", c.ClientID).
		Claim("tenant", c.TenantID.String()).
		Build()
	if err != nil {
		return nil, err
	}
	signed, err := s.signer.Sign(tok)
	if err != nil {
		return nil, err
	}
	return &TokenResponse{
		AccessToken: signed,
		TokenType:   "Bearer",
		ExpiresIn:   int(s.ttl.Seconds()),
		Scope:       scope,
	}, nil
}

// Validate verifies a token's signature, expiry, and issuer, returning
// its claims. Any failure collapses to ErrInvalidToken.
func (s *Service) Validate(_ context.Context, raw string) (*Claims, error) {
	return verifyToken(s.signer.PublicSet(), s.issuer, raw)
}

// verifySecret hashes provided with SHA-256 and constant-time compares
// against the stored hex digest.
func verifySecret(storedHex, provided string) bool {
	sum := sha256.Sum256([]byte(provided))
	got := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(storedHex)) == 1
}

func contains(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

// resolveScope grants all allowed scopes when the request is empty,
// otherwise each requested scope must be in the allowed set.
func resolveScope(requested string, allowed []string) (string, error) {
	if strings.TrimSpace(requested) == "" {
		return strings.Join(allowed, " "), nil
	}
	for _, r := range strings.Fields(requested) {
		if !contains(allowed, r) {
			return "", ErrInvalidScope
		}
	}
	return strings.Join(strings.Fields(requested), " "), nil
}
