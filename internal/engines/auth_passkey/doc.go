// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package auth_passkey is the WebAuthn / passkey engine — phishing-
// resistant, passwordless sign-in. It wraps github.com/go-webauthn/webauthn
// (the ceremony, attestation, and assertion verification) behind narrow
// ports so the rest of the system never imports the library.
//
// Two ceremonies, each a begin/finish pair:
//
//   - Registration (the user is already signed in): BeginRegistration mints
//     a challenge + creation options; the browser's authenticator creates a
//     credential; FinishRegistration verifies it and stores the public key.
//   - Login (usernameless / discoverable): BeginLogin mints a challenge;
//     the browser picks a resident credential; FinishLogin verifies the
//     assertion, resolves the owning user from the credential, and returns
//     the authenticated subject for the session ceremony.
//
// The between-steps SessionData (challenge + parameters) is not stored in a
// table: Begin* returns an opaque HMAC-signed `state` string the transport
// round-trips through a short-lived cookie, mirroring the MFA pending token.
//
// Resident keys are required at registration so login can be usernameless.
// Attestation is accepted as-is (no MDS / AAGUID allow-listing — that is a
// separate authenticator-policy capability).
package auth_passkey
