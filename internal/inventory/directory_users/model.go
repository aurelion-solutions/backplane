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
// Natural key: (TenantID, Username). PasswordHash is a bcrypt hash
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
}
