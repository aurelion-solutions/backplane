// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package access_plans keeps what is to be done so that a principal has
// the accounts it is to have: a plan and its items, one for each change
// of one account. engines/access_plan makes plans and
// engines/access_apply carries them out; a product shows them and passes
// on a person's approval.
//
// A plan that blocks or deletes anything waits until a person approves
// it. That is kept here, in the status, so no caller can go around it.
package access_plans
