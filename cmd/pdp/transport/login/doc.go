// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package login is the human authentication-ceremony surface, hosted in
// the SLO-isolated pdp process (the auth ceremony origin, per brainstorm
// L2).
//
// It wires two engines: auth_password verifies the first factor, and
// auth_session mints / resolves / revokes the browser-bound SSO
// session. The session token lives in an httpOnly cookie; only its hash
// is stored.
//
//	POST /login    — username + password → Set-Cookie session, returns the user
//	POST /logout   — revoke the current session, clear the cookie (idempotent)
//	GET  /session  — whoami: resolve the cookie → the current user, or 401
//
// This is the session half of "human logs in for real". Turning a session
// into OAuth tokens (authorization_code + PKCE) is a later cut that sits
// on top of this surface.
package login
