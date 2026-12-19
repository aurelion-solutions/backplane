// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package environments keeps the environments a customer runs — "Prod",
// "Test 2" — and the systems that stand in each. Every product sees the
// same ones; what a product knows of a system in an environment it keeps
// itself, by the ids given here.
//
// Service is the only writer and the only emitter of their events.
package environments
