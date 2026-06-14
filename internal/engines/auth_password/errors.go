// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import "errors"

// ErrInvalidCredentials is the single failure surfaced to callers.
// Unknown user, wrong password, and disabled account all collapse to it
// — the caller must never learn which, to prevent account enumeration.
var ErrInvalidCredentials = errors.New("auth_password: invalid credentials")

// ErrWeakPassword is returned by SetPassword when the new password is
// shorter than MinPasswordLength.
var ErrWeakPassword = errors.New("auth_password: new password too weak")

// ErrPasswordUnavailable is returned by SetPassword when the engine was
// wired without a CredentialSetter (password changes are not configured).
var ErrPasswordUnavailable = errors.New("auth_password: password changes are not configured")
