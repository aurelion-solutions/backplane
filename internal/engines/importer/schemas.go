// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package importer

import (
	"context"

	"github.com/google/uuid"
)

// Status values for imported users, mirrored from inventory/directory_users
// but kept engine-local (no inventory import). An enabled source user with no
// migratable credential lands `invited` — a real identity that must set a
// password before signing in; a disabled one lands `suspended`; an enabled
// one whose password migrated lands `active`.
const (
	statusActive    = "active"
	statusInvited   = "invited"
	statusSuspended = "suspended"
)

// Glyph client types (mirrored to avoid importing inventory).
const (
	typePublic       = "public"
	typeConfidential = "confidential"
)

// Provider decodes one source product's export into the neutral import
// Payload. One provider per real product (keycloak, okta, …). Providers are
// registered at the composition root — the engine never imports them.
type Provider interface {
	// Name is the URL slug the provider is reached at: POST /import/{name}.
	Name() string
	// Parse decodes a raw product export (the bytes of an export file, or a
	// scraper dump) into the neutral Payload.
	Parse(raw []byte) (*Payload, error)
}

// Payload is the neutral intermediate representation a provider produces and
// the engine consumes. It grows as providers surface more (groups, roles,
// access facts); today it carries directory users and OAuth clients.
type Payload struct {
	// Group is the source's grouping unit (e.g. a Keycloak realm). It ends
	// the name of the customer generated clients land under. May be empty.
	Group       string
	Users       []ImportUser
	Clients     []ImportClient
	GroupsFound int // source auth-groups counted, not imported (no model yet)
}

// ImportUser is a directory identity in the neutral IR. PasswordHash carries a
// portable hash ("<algorithm>$<iterations>$<salt_b64>$<value_b64>") when the
// source credential migrated, or "" — then the user lands `invited`.
type ImportUser struct {
	Username     string
	Email        string
	DisplayName  string
	PasswordHash string
	Enabled      bool
}

// ImportClient is an OAuth client in the neutral IR. GrantTypes are already
// Glyph grant names; a client with no grants the engine skips (counted, not
// written). Secret is the plaintext secret of a confidential client — the
// engine stows it in the secret manager, never in the generated YAML.
type ImportClient struct {
	ClientID     string
	Name         string
	Public       bool
	Secret       string
	GrantTypes   []string
	Scopes       []string
	RedirectURIs []string
}

// ImportReport summarises one import.
type ImportReport struct {
	Provider        string `json:"provider"`
	Group           string `json:"group,omitempty"` // e.g. the Keycloak realm
	UsersImported   int    `json:"users_imported"`
	UsersSkipped    int    `json:"users_skipped"`    // already present (idempotent)
	ClientsImported int    `json:"clients_imported"` // cartridge YAML written
	ClientsSkipped  int    `json:"clients_skipped"`  // no usable grant, skipped
	GroupsFound     int    `json:"groups_found"`     // not imported (no model)
	// Customer is whose cartridges the client YAML was written among:
	// clients/<customer>/apps/<client>/. Empty when no client was imported.
	Customer string `json:"customer,omitempty"`
}

// CartridgeWriter writes a generated client manifest as the sign-in of one
// of a customer's applications (config-as-code scaffolding). The composition
// root wires a filesystem writer rooted at the cartridges path.
type CartridgeWriter interface {
	WriteClient(customer, clientID, yaml string) error
}

// SecretWriter stores a confidential client's secret in the secret manager
// (never in git). The YAML references it by ref.
type SecretWriter interface {
	PutSecret(ref, value string) error
}

// ImportedUser is the directory record the engine creates, carried across the
// DirectorySink port. PasswordHash carries a migrated portable hash, verified
// once at login and then lazily re-hashed to bcrypt; empty when no password
// migrated (the user lands `invited`).
type ImportedUser struct {
	TenantID     uuid.UUID
	Username     string
	Email        string
	DisplayName  string
	PasswordHash string
	Status       string
}

// DirectorySink is the narrow port the engine writes users through. The
// composition root wires the inventory/directory_users repository behind it.
type DirectorySink interface {
	Exists(ctx context.Context, tenantID uuid.UUID, username string) (bool, error)
	Create(ctx context.Context, u *ImportedUser) error
}
