// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package access_plan compares what accounts a principal is to have with
// what it has, and writes the difference down as a plan
// (inventory/access_plans). It changes no account itself; access_apply
// does.
//
// It knows nothing of why it is asked. Someone hired, someone gone and
// someone moved are the same question to it.
package access_plan
