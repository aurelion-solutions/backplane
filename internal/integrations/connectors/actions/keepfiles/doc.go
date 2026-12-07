// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package keepfiles ships the pipeline action connectors.keep_files: it
// reads a batch of agents' files messages from the lake and keeps each
// in connector_files.
//
// It runs when the ingest engine says a batch of the dataset type
// files.DatasetType was received. Run again on the same batch it keeps
// nothing twice.
package keepfiles
