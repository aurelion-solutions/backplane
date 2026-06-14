// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_mfa

import "errors"

var (
	// ErrInvalidCode — a submitted TOTP code did not verify. The same value
	// for a wrong code at confirm and at login (no oracle).
	ErrInvalidCode = errors.New("auth_mfa: invalid code")
	// ErrNoFactor — the subject has no active factor (login verify) or no
	// pending factor (confirm).
	ErrNoFactor = errors.New("auth_mfa: no factor")
	// ErrInvalidPending — the pending (between-steps) token is malformed,
	// tampered, or expired.
	ErrInvalidPending = errors.New("auth_mfa: invalid pending token")
)
