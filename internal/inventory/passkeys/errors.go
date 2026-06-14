// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package passkeys

import "errors"

// ErrNotFound is returned when no credential matches the lookup.
var ErrNotFound = errors.New("passkeys: not found")
