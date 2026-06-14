// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import (
	"time"

	"github.com/google/uuid"
)

// Session is the engine's view of a session, decoupled from the bun row.
// TokenHash is internal (never serialised to a client).
type Session struct {
	ID         uuid.UUID
	TenantID   uuid.UUID
	SubjectID  uuid.UUID
	Username   string
	TokenHash  string
	RememberMe bool
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	RevokedAt  *time.Time
}

// CreateInput mints a session for an authenticated subject. The caller
// (the login ceremony) has already verified the first factor.
type CreateInput struct {
	TenantID   uuid.UUID
	SubjectID  uuid.UUID
	Username   string
	RememberMe bool
}

// Issued is the result of Create: the persisted session plus the
// plaintext cookie token. The token is returned exactly once — only its
// hash is stored — so the caller must set the cookie now or lose it.
type Issued struct {
	Session Session
	Token   string
}
