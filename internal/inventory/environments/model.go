// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Environment is a place systems stand in. Its name is unique in the
// tenant, its case aside.
type Environment struct {
	bun.BaseModel `bun:"table:environments,alias:e"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"             json:"id"`
	TenantID  uuid.UUID `bun:"tenant_id,type:uuid,notnull" json:"-"`
	Name      string    `bun:"name,notnull"                json:"name"`
	CreatedAt time.Time `bun:"created_at,notnull"          json:"created_at"`
	UpdatedAt time.Time `bun:"updated_at,notnull"          json:"updated_at"`

	// Systems are those that stand in it, by name; the repository fills
	// them on every read.
	Systems []System `bun:"-" json:"systems"`
}

// System stands in one environment or in several, the same one in each.
// Its name is unique in the tenant, its case aside.
type System struct {
	bun.BaseModel `bun:"table:systems,alias:s"`

	ID       uuid.UUID `bun:"id,pk,type:uuid"             json:"id"`
	TenantID uuid.UUID `bun:"tenant_id,type:uuid,notnull" json:"-"`
	Name     string    `bun:"name,notnull"                json:"name"`

	// Modules are its parts, the same in every environment, by name; the
	// repository fills them on every read of an environment, and leaves
	// them out of what a change of a system answers.
	Modules []Module `bun:"-" json:"modules,omitempty"`
}

// Module is a part of a system, the same one in every environment it
// stands in: Optima of DBSS. What stands in an environment is an
// instance of it — an application — as many as are deployed there. Its
// name is unique in the system, its case aside.
type Module struct {
	bun.BaseModel `bun:"table:modules,alias:mo"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"             json:"id"`
	SystemID  uuid.UUID `bun:"system_id,type:uuid,notnull" json:"system_id"`
	Name      string    `bun:"name,notnull"                json:"name"`
	CreatedAt time.Time `bun:"created_at,notnull"          json:"created_at"`
	UpdatedAt time.Time `bun:"updated_at,notnull"          json:"updated_at"`
}

// standing puts a system in an environment.
type standing struct {
	bun.BaseModel `bun:"table:environment_systems,alias:es"`

	EnvironmentID uuid.UUID `bun:"environment_id,pk,type:uuid"`
	SystemID      uuid.UUID `bun:"system_id,pk,type:uuid"`
}
