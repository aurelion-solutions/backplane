// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login_tokens

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// LoginToken is one issued passwordless-login token.
//
// TokenHash is the SHA-256 hex of the opaque token — the raw token is only
// ever in the emailed link, never stored, so a leaked row cannot be
// followed. SubjectID is the directory user the token logs in. Purpose
// distinguishes login from future flows (e.g. recovery). Rows are single-use
// and short-lived; Consume deletes on read.
type LoginToken struct {
	bun.BaseModel `bun:"table:login_tokens,alias:lt"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"`
	TenantID  uuid.UUID `bun:"tenant_id,type:uuid,notnull"`
	SubjectID uuid.UUID `bun:"subject_id,type:uuid,notnull"`
	Username  string    `bun:"username,notnull"`
	Email     string    `bun:"email,notnull"`
	TokenHash string    `bun:"token_hash,notnull"`
	Purpose   string    `bun:"purpose,notnull"`
	CreatedAt time.Time `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	ExpiresAt time.Time `bun:"expires_at,notnull"`
}
