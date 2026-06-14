// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_mfa

import (
	"time"

	"github.com/google/uuid"
)

// Factor status values, mirrored from inventory/mfa_factors but kept
// engine-local so the engine does not import inventory.
const (
	StatusPending = "pending"
	StatusActive  = "active"
)

// StoredFactor is the engine's view of a persisted factor, carried across
// the FactorStore port. SecretSealed is the AES-256-GCM ciphertext — the
// engine seals before Upsert and opens after a Get, so the store never sees
// the plaintext TOTP secret.
type StoredFactor struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	SubjectID    uuid.UUID
	SecretSealed string
	Status       string
	ConfirmedAt  *time.Time
}

// EnrollResult is returned by BeginEnroll for the client to render.
// OtpauthURL is the `otpauth://totp/...` URI an authenticator app scans as
// a QR code; Secret is the same shared secret in base32 for manual entry.
type EnrollResult struct {
	Secret     string
	OtpauthURL string
}
