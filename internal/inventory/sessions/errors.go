// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sessions

import "errors"

// ErrNotFound is returned when no session matches the lookup key.
var ErrNotFound = errors.New("sessions: session not found")
