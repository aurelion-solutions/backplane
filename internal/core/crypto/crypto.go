// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package crypto is the platform's symmetric envelope for secrets that must
// be recoverable at rest — values a hash cannot protect because the system
// needs the plaintext back (a TOTP shared secret, an upstream API key).
//
// It is AES-256-GCM with a random 96-bit nonce per message; the nonce is
// prepended to the ciphertext and the whole blob is base64-encoded. The key
// is a 32-byte secret supplied at boot (secret manager) — never stored
// beside the ciphertext. Passwords do NOT belong here: those are one-way
// (bcrypt), never decrypted.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// ErrDecrypt is returned for any open failure — wrong key, tampered or
// truncated ciphertext. Deliberately indistinct.
var ErrDecrypt = errors.New("crypto: decrypt failed")

// Cipher seals and opens secrets with one AES-256 key. Safe for concurrent
// use.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher builds a Cipher from a 32-byte key (AES-256). Any other length
// is an error.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("crypto: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("crypto: new cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("crypto: new gcm: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// NewEphemeralKey returns a random 32-byte key — a dev fallback when none
// is configured. Secrets sealed with it do not survive a restart.
func NewEphemeralKey() ([]byte, error) {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return nil, fmt.Errorf("crypto: generate key: %w", err)
	}
	return k, nil
}

// Seal encrypts plaintext and returns a base64 string (nonce ‖ ciphertext).
func (c *Cipher) Seal(plaintext string) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("crypto: nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Open reverses Seal. Any failure collapses to ErrDecrypt.
func (c *Cipher) Open(blob string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(blob)
	if err != nil {
		return "", ErrDecrypt
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns {
		return "", ErrDecrypt
	}
	nonce, ciphertext := raw[:ns], raw[ns:]
	plain, err := c.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", ErrDecrypt
	}
	return string(plain), nil
}
