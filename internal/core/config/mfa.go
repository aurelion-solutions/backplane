// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import "github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"

// MFA is the bootstrap section for multi-factor auth (internal/engines/
// auth_mfa).
//
// EncryptionKeyB64 is a base64-encoded 32-byte AES-256 key used to seal
// TOTP shared secrets at rest (they are recoverable by design — a hash will
// not do). When empty the engine generates an ephemeral key at boot — fine
// for local dev, but enrolled factors then stop decrypting after a restart.
// Real deployments supply a stable key via the secret manager.
//
// The authenticator-app issuer label is not here — it is the IdP's display
// identity (config.OAuth.DisplayName), shared with the passkey + magic-link
// surfaces.
//
// Resolution priority:
//  1. secret "mfa" → JSON {"encryption_key_b64"}
//  2. DefaultMFA()
type MFA struct {
	EncryptionKeyB64 string `json:"encryption_key_b64"`
}

// DefaultMFA leaves the key empty (ephemeral dev key at boot).
func DefaultMFA() MFA {
	return MFA{}
}

func loadMFA(sm secretmanagers.Manager) (MFA, error) {
	m := DefaultMFA()
	if err := decodeOptional(sm, "mfa", &m); err != nil {
		return MFA{}, err
	}
	return m, nil
}
