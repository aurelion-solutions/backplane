// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package directory_users is the human side of Glyph's authentication
// directory: the local user records a person authenticates AS.
//
// This is the auth **source of truth** ("who may sign in, and with what
// credentials"), distinct from the governance warehouse
// (inventory/principals + inventory/accounts). It sits in the platform
// (per brainstorm L3 — auth survives even if the Glyph product is
// deleted), not in the product's database.
//
// A directory user carries authentication state (today: a password
// hash; later: MFA enrolments, passkeys, lockout). It deliberately
// holds **no** principal FK: the link to a business identity is produced
// by reconciliation — the directory is projected into an
// Account(application = Glyph) → Principal, the same way every other
// connected system's accounts are. The directory is observed into the
// inventory, never the other way around.
//
// State only: model + repository, no business logic. Password
// verification lives in the engines/auth_password engine, which reads
// this slice through a narrow port.
package directory_users
