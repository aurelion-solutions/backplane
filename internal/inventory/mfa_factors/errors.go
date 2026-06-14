// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mfa_factors

import "errors"

// ErrNotFound is returned when no factor matches the lookup.
var ErrNotFound = errors.New("mfa_factors: not found")
