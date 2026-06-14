// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package sign_in_attempts is the audit slice for human authentication
// attempts — the data behind Glyph's sign-in log.
//
// A row is written by the login ceremony (cmd/pdp/transport/login) for
// every attempt, success or failure, including failures against unknown
// usernames — seeing those is the whole point of a sign-in log. It holds
// the model and repository only; the ceremony records through a narrow
// port, the admin console reads through a backplane route.
//
// This is a direct audit write at the source, not an event projection:
// there is no general event store to project from yet (that is the
// audit-stream capability). When it lands, this slice becomes one of its
// projections.
package sign_in_attempts
