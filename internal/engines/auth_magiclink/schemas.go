// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_magiclink

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Subject is the directory user a magic link logs in.
type Subject struct {
	ID       uuid.UUID
	TenantID uuid.UUID
	Username string
	Email    string
}

// UserLookup resolves a directory user by email for the passwordless flow.
// A not-found user returns (nil, nil) — Start must not reveal whether the
// address exists.
type UserLookup interface {
	ByEmail(ctx context.Context, tenantID uuid.UUID, email string) (*Subject, error)
}

// StoredToken is the engine's view of a persisted login token, carried
// across the TokenStore port. TokenHash is the SHA-256 hex; the raw token is
// only ever in the link.
type StoredToken struct {
	TenantID  uuid.UUID
	SubjectID uuid.UUID
	Username  string
	Email     string
	TokenHash string
	ExpiresAt time.Time
}

// TokenStore persists / consumes login tokens (single-use).
type TokenStore interface {
	Save(ctx context.Context, t *StoredToken) error
	Consume(ctx context.Context, tenantID uuid.UUID, tokenHash string) (*StoredToken, error)
}

// Delivery sends the sign-in link to the user. Pluggable: a real SMTP
// backend, or the dev log delivery (link logged, not mailed).
type Delivery interface {
	Send(ctx context.Context, email, link string) error
}
