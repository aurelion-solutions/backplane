// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package access_generate works out what accounts a principal is to have,
// by the rules of the cartridges, and keeps the answer as initiatives.
//
// Recompute is asked about one principal, sees the world as it is at that
// moment and writes the difference from the initiatives that stand. It
// subscribes to no event and touches no account: access_plan compares the
// initiatives with the accounts there are, and access_apply changes them.
package access_generate
