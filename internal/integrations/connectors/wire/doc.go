// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package wire is the signed connector protocol, version 2, as the
// backplane speaks it: the envelope every message travels in, the
// registration string an admin hands to a connector, and the sealed box
// a task's target goes in.
//
// The backplane is the side the protocol calls "dashboard": it signs
// tasks with its own Ed25519 key, takes heartbeats and results only when
// they are signed with the keys it derived for a registered name, and
// seals each target for the one connector it goes to.
//
// Names on the wire ("au_v1", "dashboard", the HKDF labels) are fixed by
// the protocol: a connector built against it works unchanged.
//
// This package is pure: no broker, no database, no clock of its own.
package wire
