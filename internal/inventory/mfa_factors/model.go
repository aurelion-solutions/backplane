// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mfa_factors

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Factor type values. Only TOTP today; webauthn / sms are later cuts.
const TypeTOTP = "totp"

// Factor status values.
const (
	StatusPending = "pending" // enrolled, not yet proven with a code
	StatusActive  = "active"  // confirmed, usable at login
)

// MFAFactor is one second-factor credential bound to a directory user.
//
// SecretSealed is the AES-256-GCM ciphertext of the TOTP shared secret —
// never the plaintext, never a hash (a hash could not regenerate codes).
// SubjectID is the directory user; there is no Principal FK (same
// reconciliation boundary as directory_users / sessions).
type MFAFactor struct {
	bun.BaseModel `bun:"table:mfa_factors,alias:mf"`

	ID           uuid.UUID  `bun:"id,pk,type:uuid"`
	TenantID     uuid.UUID  `bun:"tenant_id,type:uuid,notnull"`
	SubjectID    uuid.UUID  `bun:"subject_id,type:uuid,notnull"`
	Type         string     `bun:"type,notnull"`
	SecretSealed string     `bun:"secret_sealed,notnull"`
	Status       string     `bun:"status,notnull"`
	CreatedAt    time.Time  `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	ConfirmedAt  *time.Time `bun:"confirmed_at,nullzero"`
	LastUsedAt   *time.Time `bun:"last_used_at,nullzero"`
}
