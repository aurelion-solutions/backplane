// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package authorization_codes is the short-lived state behind the OAuth
// 2.1 authorization-code grant: a row minted at the /authorize endpoint
// and consumed exactly once at /token.
//
// A code is a single-use bearer credential with a ~60s lifetime. Only its
// SHA-256 hash is stored — the raw code lives solely in the redirect back
// to the client — and Consume deletes the row atomically so a replay finds
// nothing. The slice is persistence only: the auth_oauth engine owns the
// PKCE / redirect_uri / expiry rules through its narrow CodeStore port.
package authorization_codes
