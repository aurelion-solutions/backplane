// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_passkey

import "errors"

var (
	// ErrInvalidState is returned when the ceremony state (the signed
	// between-steps blob) is missing, tampered, or unparseable.
	ErrInvalidState = errors.New("auth_passkey: invalid ceremony state")

	// ErrCeremonyFailed is the single failure surfaced for any WebAuthn
	// verification error — bad signature, challenge mismatch, wrong origin,
	// cloned-authenticator sign-count regression. The caller never learns
	// which, mirroring the password engine's no-oracle stance.
	ErrCeremonyFailed = errors.New("auth_passkey: ceremony verification failed")

	// ErrUnknownCredential is returned during login when the asserted
	// credential is not registered to any user.
	ErrUnknownCredential = errors.New("auth_passkey: unknown credential")

	// ErrNotFound is returned by Delete when no matching credential exists.
	ErrNotFound = errors.New("auth_passkey: passkey not found")
)
