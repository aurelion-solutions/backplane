// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package mfa_factors is the persistence for a human's second-factor
// credentials — today a single TOTP authenticator per user.
//
// The TOTP shared secret is stored AES-256-GCM sealed (it is recoverable by
// design — the system needs it back to verify a code, so a hash will not
// do); the sealing key lives in the secret manager, never beside the row.
// A factor is born `pending` at enrol and flips to `active` once the user
// proves possession with a first valid code. The auth_mfa engine owns the
// TOTP / status rules through a narrow port; this slice is queries only.
package mfa_factors
