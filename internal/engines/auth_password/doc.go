// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package auth_password verifies a human's first factor — a password —
// against Glyph's user directory and returns an authenticated subject.
//
// It is deliberately separate from the authorization server
// (engines/auth_oauth): per the AS design, "password storage, MFA, passkey
// verification are separate capabilities; the AS consumes their
// assertions and turns them into tokens." This engine produces the
// assertion ("user X authenticated with a password"); the AS and the
// login ceremony consume it.
//
// Passwords are stored as bcrypt hashes (cost + salt embedded) and
// compared constant-time. Failures collapse to ErrInvalidCredentials —
// unknown user, wrong password, and disabled account are indistinct, and
// an unknown-user path still pays the bcrypt cost so response time does
// not leak account existence.
//
// Users are read through the narrow UserStore port; the composition root
// wires the inventory/directory_users repository in, so the engine
// imports neither inventory nor bun. MFA, lockout, and password policy
// are later cuts.
package auth_password
