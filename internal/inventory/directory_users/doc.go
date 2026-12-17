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
// A directory user also has a role in each product they may use: the
// product is an OAuth client, the role one of those the client declares.
//
// It deliberately
// holds **no** principal FK: the link to a business identity is produced
// by reconciliation — the directory is projected into an
// Account(application = Glyph) → Principal, the same way every other
// connected system's accounts are. The directory is observed into the
// inventory, never the other way around.
//
// Service is the only writer of people and their roles and the only
// emitter of their events. Password verification lives in the
// engines/auth_password engine, which reads this slice through a narrow
// port.
package directory_users
