// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package auth_session owns browser-bound SSO sessions for the
// platform's authentication ceremony (the pdp human-login path).
//
// It is also the first consumer of the tunable-config plane
// (internal/core/tunables, ADR-011): it registers the "session" section
// schema — idle/absolute timeouts, remember-me, browser-binding mode —
// and reads the resolved, provenance-bearing values live on every call.
// The engine vendors all binding capabilities into code; which one is
// active is a config choice, not a code change.
//
// The Service is the sole writer of session state and the sole emitter of
// session events (auth.session.created / .revoked). It reads and writes
// sessions through the narrow SessionStore port — the composition root
// wires inventory/sessions behind it — so the engine imports neither
// inventory nor bun. Persistence and migration live in
// internal/inventory/sessions; the HTTP ceremony lives in
// cmd/pdp/transport/login.
//
// Turning a session into OAuth tokens (authorization_code + PKCE) is a
// later cut that sits on top of this engine.
package auth_session
