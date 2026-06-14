// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package keycloak is the importer provider for Keycloak. It decodes a
// `realm-export.json` into the neutral importer.Payload — nothing else; the
// engine does the landing.
//
// Users carry username, email, first+last → display name, and enabled. A
// password credential migrates as a portable PBKDF2 hash string
// ("<algorithm>$<iterations>$<salt_b64>$<value_b64>") reusing Keycloak's own
// base64 salt + value — verified once at login, then lazily re-hashed to
// bcrypt. Clients map Keycloak's flow flags to Glyph grants. Groups are
// counted only (no auth-group model yet).
package keycloak
