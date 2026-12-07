// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wire

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/nacl/box"
)

// SecretSize is the length of a registration's secret in bytes.
const SecretSize = 32

// HKDF labels, one per derived key. Fixed by the protocol.
const (
	labelSigning = "aurelion connector signing"
	labelSealing = "aurelion connector sealing"
)

// ErrBadSecret is a registration secret of the wrong length.
var ErrBadSecret = errors.New("wire: secret must be 32 bytes")

// ConnectorKeys are the public halves of a connector's two key pairs —
// all the backplane keeps of a registration once the string is shown.
type ConnectorKeys struct {
	// Signing checks the connector's heartbeats and results.
	Signing ed25519.PublicKey
	// Sealing is what a task's target is sealed for.
	Sealing [32]byte
}

// DeriveConnectorKeys computes the public keys a connector will derive
// from the same secret: HKDF-SHA256 with no salt, one label per key.
func DeriveConnectorKeys(secret []byte) (ConnectorKeys, error) {
	if len(secret) != SecretSize {
		return ConnectorKeys{}, ErrBadSecret
	}
	seed, err := hkdf.Key(sha256.New, secret, nil, labelSigning, ed25519.SeedSize)
	if err != nil {
		return ConnectorKeys{}, fmt.Errorf("wire: derive signing key: %w", err)
	}
	private, err := hkdf.Key(sha256.New, secret, nil, labelSealing, 32)
	if err != nil {
		return ConnectorKeys{}, fmt.Errorf("wire: derive sealing key: %w", err)
	}
	public, err := curve25519.X25519(private, curve25519.Basepoint)
	if err != nil {
		return ConnectorKeys{}, fmt.Errorf("wire: derive sealing public key: %w", err)
	}
	keys := ConnectorKeys{Signing: ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)}
	copy(keys.Sealing[:], public)
	return keys, nil
}

// SigningBase64 is the signing key as a heartbeat announces it.
func (k ConnectorKeys) SigningBase64() string {
	return base64.StdEncoding.EncodeToString(k.Signing)
}

// SealingBase64 is the sealing key as a heartbeat announces it.
func (k ConnectorKeys) SealingBase64() string {
	return base64.StdEncoding.EncodeToString(k.Sealing[:])
}

// SealTarget seals a task's target for one connector (a libsodium sealed
// box). Only the holder of the registration secret can open it; the
// broker and anyone reading it see noise.
func SealTarget(target []byte, sealing [32]byte) ([]byte, error) {
	return sealTarget(target, sealing, rand.Reader)
}

func sealTarget(target []byte, sealing [32]byte, random io.Reader) ([]byte, error) {
	out, err := box.SealAnonymous(nil, target, &sealing, random)
	if err != nil {
		return nil, fmt.Errorf("wire: seal target: %w", err)
	}
	return out, nil
}

// CenterKey is the backplane's signing key, from the base64 of its
// 32-byte seed as the settings carry it.
func CenterKey(seedB64 string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(seedB64)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("signing_key_b64 must be %d bytes of base64", ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}
