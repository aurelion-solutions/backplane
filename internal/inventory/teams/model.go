// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Team is people who work together. Its name is unique in the tenant, its
// case aside.
type Team struct {
	bun.BaseModel `bun:"table:teams,alias:t"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"           json:"id"`
	TenantID  uuid.UUID `bun:"tenant_id,type:uuid,notnull" json:"-"`
	Name      string    `bun:"name,notnull"              json:"name"`
	CreatedAt time.Time `bun:"created_at,notnull"        json:"created_at"`
	UpdatedAt time.Time `bun:"updated_at,notnull"        json:"updated_at"`

	// Members are its people by id, in order; the repository fills them on
	// every read.
	Members []uuid.UUID `bun:"-" json:"members"`
}

// Member puts a person in a team.
type Member struct {
	bun.BaseModel `bun:"table:team_members,alias:tm"`

	TeamID uuid.UUID `bun:"team_id,pk,type:uuid"`
	UserID uuid.UUID `bun:"user_id,pk,type:uuid"`
}
