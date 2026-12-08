// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"context"
	"fmt"
	"time"

	"github.com/lestrrat-go/httprc/v3"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

// Verifier checks tokens this engine issued, in a process that does not
// sign them (the backplane): against the public keys pdp serves at
// /jwks.json, and the issuer pdp signs as.
type Verifier struct {
	keys   jwk.Set
	issuer string
}

// NewVerifier checks tokens against keys.
func NewVerifier(keys jwk.Set, issuer string) *Verifier {
	return &Verifier{keys: keys, issuer: issuer}
}

// NewRemoteVerifier checks tokens against the key set at jwksURL, fetched
// in the background and refetched at least every refresh. It does not
// wait for the first fetch: until the keys arrive every token is refused,
// so a process that starts before pdp still starts.
func NewRemoteVerifier(ctx context.Context, jwksURL, issuer string, refresh time.Duration) (*Verifier, error) {
	cache, err := jwk.NewCache(ctx, httprc.NewClient())
	if err != nil {
		return nil, fmt.Errorf("jwks cache: %w", err)
	}
	if err := cache.Register(ctx, jwksURL, jwk.WithWaitReady(false), jwk.WithMinInterval(refresh)); err != nil {
		return nil, fmt.Errorf("jwks %s: %w", jwksURL, err)
	}
	keys, err := cache.CachedSet(jwksURL)
	if err != nil {
		return nil, fmt.Errorf("jwks %s: %w", jwksURL, err)
	}
	return NewVerifier(keys, issuer), nil
}

// Verify returns the claims of a token signed by one of the keys, not
// expired, and issued by the issuer; anything else is ErrInvalidToken.
func (v *Verifier) Verify(raw string) (*Claims, error) {
	return verifyToken(v.keys, v.issuer, raw)
}

func verifyToken(keys jwk.Set, issuer, raw string) (*Claims, error) {
	tok, err := jwt.Parse([]byte(raw), jwt.WithKeySet(keys), jwt.WithValidate(true))
	if err != nil {
		return nil, ErrInvalidToken
	}
	iss, _ := tok.Issuer()
	if iss != issuer {
		return nil, ErrInvalidToken
	}

	sub, _ := tok.Subject()
	aud, _ := tok.Audience()
	exp, _ := tok.Expiration()
	iat, _ := tok.IssuedAt()

	var scope, tenant, clientID, jti string
	_ = tok.Get("scope", &scope)
	_ = tok.Get("tenant", &tenant)
	_ = tok.Get("client_id", &clientID)
	_ = tok.Get("jti", &jti)

	return &Claims{
		Issuer:    iss,
		Subject:   sub,
		Audience:  aud,
		Scope:     scope,
		TenantID:  tenant,
		ClientID:  clientID,
		JwtID:     jti,
		IssuedAt:  iat,
		ExpiresAt: exp,
	}, nil
}
