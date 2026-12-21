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

// Resource is an object of the estate — a VM, a piece of hardware, a
// container, a workload — that serves a system in an environment, or one
// instance of a module of it there. One object may serve several, and a
// system or an instance has many; what holds which is said by a product
// that knows it, a whole list at a time.
type Resource struct {
	bun.BaseModel `bun:"table:resources,alias:r"`

	EnvironmentID uuid.UUID `bun:"environment_id,type:uuid,notnull" json:"environment_id"`
	SystemID      uuid.UUID `bun:"system_id,type:uuid,notnull"      json:"system_id"`
	// InstanceID is the instance it serves; nil for the system whole.
	InstanceID *uuid.UUID `bun:"instance_id,type:uuid" json:"instance_id"`
	ObjectID   string     `bun:"object_id,notnull"     json:"object_id"`
}
