// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_magiclink

import "errors"

// ErrInvalidToken — the magic-link token is unknown, expired, or already
// used. Deliberately indistinct: the caller must not learn which.
var ErrInvalidToken = errors.New("auth_magiclink: invalid token")
