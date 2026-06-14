// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login_tokens

import "errors"

// ErrNotFound is returned by Consume when no token matches — already used,
// expired-and-swept, or never issued. The engine collapses this to an
// invalid-token result; the caller must not learn which.
var ErrNotFound = errors.New("login_tokens: not found")
