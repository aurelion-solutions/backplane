// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package login_tokens is the short-lived state behind passwordless email
// login (magic link / one-time code): a row minted when a link is requested
// and consumed exactly once when the link is followed.
//
// A token is a single-use bearer credential (~15m lifetime). Only its
// SHA-256 hash is stored — the raw token lives solely in the emailed link —
// and Consume deletes the row atomically so a replay finds nothing. The
// slice is persistence only: the auth_magiclink engine owns the lifetime /
// no-enumeration rules through its narrow TokenStore port.
package login_tokens
