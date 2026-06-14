// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package passkeys

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Passkey is one registered WebAuthn authenticator bound to a directory
// user.
//
// CredentialID is the raw credential ID (the authenticator's handle),
// globally unique — it is the lookup key for a discoverable login.
// Credential is the full go-webauthn Credential record as JSON (public
// key + sign count + AAGUID + transports + attestation); the engine owns
// its shape, the row just stores the bytes. Name is a human label for the
// management UI ("iPhone", "YubiKey 5").
type Passkey struct {
	bun.BaseModel `bun:"table:passkeys,alias:pk"`

	ID           uuid.UUID       `bun:"id,pk,type:uuid"`
	TenantID     uuid.UUID       `bun:"tenant_id,type:uuid,notnull"`
	SubjectID    uuid.UUID       `bun:"subject_id,type:uuid,notnull"`
	CredentialID []byte          `bun:"credential_id,notnull"`
	Credential   json.RawMessage `bun:"credential,type:jsonb,notnull"`
	Name         string          `bun:"name,notnull"`
	CreatedAt    time.Time       `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	LastUsedAt   *time.Time      `bun:"last_used_at,nullzero"`
}
