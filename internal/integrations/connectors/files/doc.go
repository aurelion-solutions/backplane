// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package files keeps what agents say of the files they watch.
//
// An agent is a connector that speaks first: it sends a signed "files"
// message whenever a watched file changes, with no task asking for it.
// The message comes in over the ingest exchange under the dataset type
// DatasetType, is checked against the key the agent is registered with,
// lands in the lake as it came, and is then kept in connector_files in
// the order it was kept — the archive a product reads from the place it
// stopped at. Nothing here interprets a message's body.
package files
