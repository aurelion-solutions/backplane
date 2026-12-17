// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"

	"github.com/lestrrat-go/jwx/v3/jwa"
	"github.com/lestrrat-go/jwx/v3/jwk"
	"github.com/lestrrat-go/jwx/v3/jwt"
)

// Signer holds the RS256 signing key as a private/public jwk.Key pair,
// both tagged with the same kid so issued tokens carry it in the header
// and the public set advertises it at the jwks endpoint.
type Signer struct {
	priv jwk.Key
	pub  jwk.Key
	alg  jwa.SignatureAlgorithm
}

// NewSigner builds an RS256 signer. An empty pemKey generates an
// ephemeral 2048-bit RSA key (dev only — tokens stop validating after a
// restart). The kid is the key's thumbprint (RFC 7638): another key has
// another kid, so whoever keeps the public set fetches it again instead
// of holding a good token to a key that is gone.
func NewSigner(pemKey string) (*Signer, error) {
	var raw *rsa.PrivateKey
	if pemKey == "" {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return nil, fmt.Errorf("auth_oauth: generate signing key: %w", err)
		}
		raw = k
	} else {
		k, err := parseRSAPrivateKey(pemKey)
		if err != nil {
			return nil, err
		}
		raw = k
	}
	return newSignerFromRSA(raw)
}

func newSignerFromRSA(raw *rsa.PrivateKey) (*Signer, error) {
	alg := jwa.RS256()
	priv, err := jwk.Import(raw)
	if err != nil {
		return nil, fmt.Errorf("auth_oauth: import signing key: %w", err)
	}
	if err := setKeyMeta(priv, alg); err != nil {
		return nil, err
	}
	pub, err := jwk.PublicKeyOf(priv)
	if err != nil {
		return nil, fmt.Errorf("auth_oauth: derive public key: %w", err)
	}
	if err := setKeyMeta(pub, alg); err != nil {
		return nil, err
	}
	return &Signer{priv: priv, pub: pub, alg: alg}, nil
}

func setKeyMeta(k jwk.Key, alg jwa.SignatureAlgorithm) error {
	if err := jwk.AssignKeyID(k); err != nil {
		return err
	}
	if err := k.Set(jwk.AlgorithmKey, alg); err != nil {
		return err
	}
	return nil
}

// Sign serialises tok into a compact JWS using the private key.
func (s *Signer) Sign(tok jwt.Token) (string, error) {
	b, err := jwt.Sign(tok, jwt.WithKey(s.alg, s.priv))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// PublicSet returns a fresh jwk.Set holding the public key — served at
// the jwks endpoint and used to verify tokens.
func (s *Signer) PublicSet() jwk.Set {
	set := jwk.NewSet()
	_ = set.AddKey(s.pub)
	return set
}

func parseRSAPrivateKey(pemKey string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil {
		return nil, fmt.Errorf("auth_oauth: signing key is not valid PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	keyAny, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("auth_oauth: parse signing key: %w", err)
	}
	rsaKey, ok := keyAny.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("auth_oauth: signing key is not RSA")
	}
	return rsaKey, nil
}
