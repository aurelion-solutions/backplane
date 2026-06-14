// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth_clients

import "errors"

// ErrNotFound is returned when no client matches (tenant_id, client_id).
var ErrNotFound = errors.New("oauth_clients: client not found")
