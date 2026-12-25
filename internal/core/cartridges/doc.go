// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package cartridges is the source-agnostic provider for the cartridges,
// which live outside the backplane git repo (default:
// ../cartridges relative to backplane root, `cartridges.root` of the
// settings says another).
//
// A cartridge is a directory of static files; where it stands says what it
// is and whose:
//
//	shared/platform/
//	shared/{products,apps,checks,frameworks}/<name>/
//	clients/<customer>/…                              the same shelves
//
// This package knows nothing about the grammar of a workflow or rego semantics —
// it only enumerates cartridge ids and materializes files on disk.
// Higher layers (core/workflows, policy_assessment) parse the contents.
//
// The Provider interface is deliberately generic so a future git/oci/zip
// implementation can drop in alongside FilesystemProvider without
// touching callers.
package cartridges
