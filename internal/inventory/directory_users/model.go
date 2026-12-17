// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Account status values. A user can authenticate only when active;
// suspended and invited block sign-in (invited = provisioned but has not
// completed first sign-in / credential set-up).
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
	StatusInvited   = "invited"
)

// DirectoryUser is a local human user in Glyph's authentication
// directory.
//
// A person signs in with the Username or the Email, whatever its case;
// neither may be the Username or the Email of another. PasswordHash is a bcrypt hash
// (self-contained: cost + salt embedded); it is empty for a user with no
// password (passwordless / invited). Verification is constant-time and
// happens in engines/auth_password — never here.
//
// No principal FK: the tie to a governed identity is the job of
// reconciliation (directory → Account(app = Glyph) → Principal), not a
// column on this row.
type DirectoryUser struct {
	bun.BaseModel `bun:"table:directory_users,alias:du"`

	ID           uuid.UUID `bun:"id,pk,type:uuid"`
	TenantID     uuid.UUID `bun:"tenant_id,type:uuid,notnull"`
	Username     string    `bun:"username,notnull"`
	Email        string    `bun:"email,nullzero"`
	DisplayName  string    `bun:"display_name,nullzero"`
	PasswordHash string    `bun:"password_hash,notnull"`
	Status       string    `bun:"status,notnull"`
	CreatedAt    time.Time `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	UpdatedAt    time.Time `bun:"updated_at,nullzero,notnull,default:current_timestamp"`
	// SignedInAt is when the person last signed in; nil until they do.
	SignedInAt *time.Time `bun:"signed_in_at"`

	// Roles is the person's role in each product, client id → role; the
	// repository fills it on every read.
	Roles map[string]string `bun:"-"`
}

// UserRole is the one role a person has in a product. The product is an
// OAuth client, and the role is one of those the client declares.
type UserRole struct {
	bun.BaseModel `bun:"table:directory_user_roles,alias:dur"`

	UserID   uuid.UUID `bun:"user_id,pk,type:uuid"`
	ClientID string    `bun:"client_id,pk"`
	Role     string    `bun:"role,notnull"`
}
