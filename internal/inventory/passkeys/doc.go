// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package passkeys is the persistence slice for WebAuthn credentials —
// the stored half of passwordless / phishing-resistant sign-in.
//
// One row is one registered authenticator bound to a directory user. The
// full go-webauthn Credential record (public key, sign count, AAGUID,
// transports, attestation) is kept verbatim as JSON in `credential`; the
// raw credential ID is broken out into its own indexed `credential_id`
// column so a discoverable (usernameless) login can resolve the owning
// user from just the assertion. No secret material lives here — a
// WebAuthn credential is a public key; the private key never leaves the
// authenticator.
//
// Same reconciliation boundary as directory_users / sessions: SubjectID
// is the directory user, with no Principal FK.
package passkeys
