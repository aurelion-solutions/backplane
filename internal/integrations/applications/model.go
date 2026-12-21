// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package applications owns the Application domain entity — the catalog
// of external systems Aurelion governs, and what a connector needs to
// reach one: its settings in config, its secrets in the secret manager.
// A task for an application goes to a connector that carries every tag
// in required_connector_tags. Persistence is bun on Postgres; the HTTP
// surface lives in routes.go.
package applications

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Application is the persistent catalog entry for an external system.
//
// The wire shape (snake_case JSON tags) is locked: aurelion-engineering-
// studio and other clients pin to these field names. Changing them is a
// breaking change for every API consumer.
type Application struct {
	bun.BaseModel `bun:"table:applications,alias:a"`

	ID   uuid.UUID `bun:"id,pk,type:uuid"            json:"id"`
	Name string    `bun:"name,notnull"               json:"name"`
	Code string    `bun:"code,notnull"               json:"code"`
	// Config is the open half of what a task for the application is
	// sent with: an address, a port, a user name. Shown by every read.
	Config map[string]any `bun:"config,type:jsonb,notnull"  json:"config"`
	// HasSecrets says the secret half — a password, a key, a token — is
	// kept in the secret manager. The secrets themselves are never shown.
	HasSecrets bool `bun:"has_secrets,notnull" json:"has_secrets"`
	// RequiredConnectorTags are what a connector must carry, every one
	// of them, to be sent the application's tasks. With none, no
	// connector is.
	RequiredConnectorTags []string `bun:"required_connector_tags,type:jsonb,notnull" json:"required_connector_tags"`
	IsActive              bool     `bun:"is_active,notnull"          json:"is_active"`
	// Owner is the accountable party for this governed system (an email
	// or team handle), carried as inventory data. Findings on this
	// application's accounts inherit it for routing. Nullable — not
	// every application has a declared owner yet.
	Owner *string `bun:"owner"                      json:"owner,omitempty"`
	// ObjectID is the estate object the system was made of: the VM, the
	// host or the device it is. null for one made from nothing found.
	ObjectID *string `bun:"object_id"                  json:"object_id"`
	// EnvironmentID and ModuleID make it an instance of that module in
	// that environment: one deployment of it, with an address and a way
	// in of its own; there may be several, blue and green. SystemID is
	// the module's system. All three or none.
	EnvironmentID *uuid.UUID `bun:"environment_id,type:uuid" json:"environment_id"`
	ModuleID      *uuid.UUID `bun:"module_id,type:uuid"      json:"module_id"`
	SystemID      *uuid.UUID `bun:"system_id,type:uuid"      json:"system_id"`
	CreatedAt     time.Time  `bun:"created_at,notnull"         json:"created_at"`
	UpdatedAt     time.Time  `bun:"updated_at,notnull"         json:"updated_at"`
}

// SecretKey is where the secrets of the application with id are kept
// in the secret manager.
func SecretKey(id uuid.UUID) string { return "applications/" + id.String() }
