// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package packages keeps the files connectors ask the backplane for —
// the agent's installers, a scanner — and hands one to the connector
// that asks.
//
// A file is known by the SHA-256 of its content. A connector that needs
// one sends a signed fetch naming that hash and gets the content back
// in signed parts, each small enough for any broker, sent to the one
// instance that asked. What a file is for is its caller's to know:
// nothing here reads a name or a content.
package packages
