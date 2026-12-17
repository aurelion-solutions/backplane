// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package teams keeps the teams people work in: those who take an
// incident together, whatever product it came from. A team is the
// platform's own, not a product's, and is not a unit of the customer's
// organisation — that is inventory/org_units.
//
// Service is the only writer and the only emitter of team events.
package teams
