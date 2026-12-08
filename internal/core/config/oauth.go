// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import (
	"os"

	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
)

// OAuth is the bootstrap section for the OAuth 2.1 / OIDC authorization
// server hosted in the pdp process (internal/engines/auth_oauth).
//
// Issuer is the IdP's PUBLIC origin, not pdp's bind address: Glyph fronts
// the browser-facing OIDC surface (/authorize, /token, /jwks, discovery)
// through its BFF, so the issuer — and every iss claim and discovered
// endpoint — is Glyph's URL. pdp signs and runs the ceremony behind it,
// never reached directly by a browser or a relying party.
//
// Resolution priority:
//  1. AURELION_OAUTH_ISSUER env var (issuer only)
//  2. secret "oauth" → JSON {"issuer","jwks_url","access_token_ttl_seconds",
//     "signing_key_pem","signing_key_id"}
//  3. DefaultOAuth()
//
// SigningKeyPEM is an optional PKCS#8 / PKCS#1 RSA private key in PEM
// form. When empty the engine generates an ephemeral key at boot — fine
// for local dev, but tokens then do not survive a restart. Real
// deployments supply a stable key via the secret manager.
type OAuth struct {
	Issuer             string `json:"issuer"`
	AccessTokenTTLSecs int    `json:"access_token_ttl_seconds"`
	AuthCodeTTLSecs    int    `json:"auth_code_ttl_seconds"`
	SigningKeyPEM      string `json:"signing_key_pem"`
	SigningKeyID       string `json:"signing_key_id"`
	// LoginURL is the human login UI the /authorize endpoint bounces an
	// unauthenticated browser to (with ?return_to=). Defaults to Glyph's
	// dev login page.
	LoginURL string `json:"login_url"`
	// DisplayName is this IdP's human name, shown where the backend mints an
	// identity-bearing artifact: the authenticator-app issuer (TOTP), the
	// passkey relying-party name, and the magic-link email. It is the
	// deploying operator's identity — a partner running a rebranded IdP sets
	// their own — so it lives in deployment config, not in the platform.
	// Defaults to the reference product for local dev.
	DisplayName string `json:"display_name"`
	// JWKSURL is where the backplane fetches pdp's public keys to check
	// the bearer tokens on /api/v0: pdp's own address, not the issuer's.
	JWKSURL string `json:"jwks_url"`
}

// DefaultOAuth points the issuer at Glyph's dev origin (the IdP's public
// face) and issues one-hour access tokens / one-minute authorization codes.
func DefaultOAuth() OAuth {
	return OAuth{
		Issuer:             "http://localhost:3004",
		AccessTokenTTLSecs: 3600,
		AuthCodeTTLSecs:    60,
		SigningKeyID:       "glyph-dev",
		LoginURL:           "http://localhost:3004/login",
		DisplayName:        "Aurelion Glyph",
		JWKSURL:            "http://localhost:8100/jwks.json",
	}
}

func loadOAuth(sm secretmanagers.Manager) (OAuth, error) {
	o := DefaultOAuth()
	if err := decodeOptional(sm, "oauth", &o); err != nil {
		return OAuth{}, err
	}
	if v := os.Getenv("AURELION_OAUTH_ISSUER"); v != "" {
		o.Issuer = v
	}
	return o, nil
}
