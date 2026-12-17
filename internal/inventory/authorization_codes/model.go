// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package authorization_codes

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// AuthorizationCode is one issued authorization code.
//
// CodeHash is the SHA-256 hex digest of the opaque code — the raw code is
// only ever in the redirect to the client, never stored, so a leaked row
// cannot be exchanged. The PKCE challenge (CodeChallenge +
// CodeChallengeMethod) is bound at /authorize and verified at /token;
// RedirectURI and ClientID are pinned so the exchange must present the
// same pair. SubjectID is the directory user the human authenticated as, SessionID the SSO session they came with.
//
// Rows are single-use and short-lived (~60s); ExpiresAt is the ceiling and
// Consume deletes on read. No revoked/used column — deletion is the
// single-use mechanism.
type AuthorizationCode struct {
	bun.BaseModel `bun:"table:authorization_codes,alias:ac"`

	ID                  uuid.UUID `bun:"id,pk,type:uuid"`
	TenantID            uuid.UUID `bun:"tenant_id,type:uuid,notnull"`
	CodeHash            string    `bun:"code_hash,notnull"`
	ClientID            string    `bun:"client_id,notnull"`
	RedirectURI         string    `bun:"redirect_uri,notnull"`
	SubjectID           uuid.UUID `bun:"subject_id,type:uuid,notnull"`
	SessionID           uuid.UUID `bun:"session_id,type:uuid,notnull"`
	Scope               string    `bun:"scope,notnull"`
	CodeChallenge       string    `bun:"code_challenge,notnull"`
	CodeChallengeMethod string    `bun:"code_challenge_method,notnull"`
	Nonce               string    `bun:"nonce,notnull"`
	CreatedAt           time.Time `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	ExpiresAt           time.Time `bun:"expires_at,notnull"`
}
