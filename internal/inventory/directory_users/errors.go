// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import "errors"

// ErrNotFound is returned when no user matches (tenant_id, username).
var ErrNotFound = errors.New("directory_users: user not found")
