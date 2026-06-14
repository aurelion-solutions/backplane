// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package auth_mfa is the second-factor engine: TOTP enrolment,
// confirmation, and verification (RFC 6238, via pquerna/otp).
//
// It is the sole authority on a factor's lifecycle (pending → active) and
// the only place a TOTP secret is sealed / opened. The login ceremony asks
// it whether a subject has an active factor and, if so, defers the session
// until Verify passes; a short-lived signed "pending" token carries the
// "password done, awaiting second factor" state statelessly between the two
// login steps. Reads / writes factors through a narrow FactorStore port, so
// the engine imports neither inventory nor bun.
package auth_mfa
