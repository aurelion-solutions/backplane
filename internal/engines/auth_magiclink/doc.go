// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package auth_magiclink is the passwordless email-login engine: a human
// requests a sign-in link, follows it, and gets a session — no password.
//
// It is the alternate first factor to auth_password, and the way an
// `invited` user (e.g. one imported from Keycloak without a credential)
// first gets in. Start mints a single-use token and hands a link to a
// Delivery port; Verify consumes the token and returns the subject for the
// session ceremony. Lookups are no-enumeration: Start always succeeds
// whether or not the email exists, sending a link only when it does. Reads
// users + tokens through narrow ports, so it imports neither inventory nor
// bun.
//
// Delivery is pluggable. There is no email backend yet, so the default is a
// log delivery (the link is logged, not mailed) — real SMTP is a later
// platform backend.
package auth_magiclink
