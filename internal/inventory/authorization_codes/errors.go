// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package authorization_codes

import "errors"

// ErrNotFound is returned by Consume when no code matches — already used,
// expired-and-swept, or never issued. The engine collapses this to
// invalid_grant; the caller must not learn which.
var ErrNotFound = errors.New("authorization_codes: not found")
