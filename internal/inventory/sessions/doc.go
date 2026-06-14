// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package sessions is the persistence slice for browser-bound SSO
// sessions — the auth-runtime state behind Glyph's human login.
//
// It holds the bun model and repository only; lifecycle (create, resolve,
// idle/absolute expiry, revoke) and event emission live in the
// engines/auth_session engine, which reads this slice through a
// narrow port so it imports neither inventory nor bun. This mirrors how
// auth_oauth reads oauth_clients.
//
// A session is keyed internally by id; the browser cookie carries a
// high-entropy opaque token whose SHA-256 digest is stored as token_hash
// (never the token itself), so a leaked database row cannot be replayed
// as a cookie. Natural lookup is by (tenant_id, token_hash).
package sessions
