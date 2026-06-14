// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sessions

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Session is one browser-bound SSO session.
//
// TokenHash is the SHA-256 hex digest of the opaque cookie token — the
// bearer secret is never stored. LastSeenAt drives idle-timeout; ExpiresAt
// is the absolute (or remember-me) ceiling. RevokedAt is set on logout /
// admin revoke; a non-null RevokedAt means the session is dead regardless
// of the timeouts.
//
// SubjectID is the directory user's id. There is no FK to a governed
// Principal — same reconciliation boundary as directory_users.
type Session struct {
	bun.BaseModel `bun:"table:sessions,alias:s"`

	ID         uuid.UUID  `bun:"id,pk,type:uuid"`
	TenantID   uuid.UUID  `bun:"tenant_id,type:uuid,notnull"`
	SubjectID  uuid.UUID  `bun:"subject_id,type:uuid,notnull"`
	Username   string     `bun:"username,notnull"`
	TokenHash  string     `bun:"token_hash,notnull"`
	RememberMe bool       `bun:"remember_me,notnull"`
	CreatedAt  time.Time  `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	LastSeenAt time.Time  `bun:"last_seen_at,notnull"`
	ExpiresAt  time.Time  `bun:"expires_at,notnull"`
	RevokedAt  *time.Time `bun:"revoked_at,nullzero"`
}
