// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth_clients

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Client type values. A confidential client authenticates with a secret
// (or, later, a private key); a public client cannot keep a secret and
// must use PKCE. client_credentials is a confidential-only grant.
const (
	TypePublic       = "public"
	TypeConfidential = "confidential"
)

// OAuthClient is a registered client / relying party.
//
// SecretHash is the SHA-256 hex digest of the client secret — client
// secrets are high-entropy, so a fast digest (not bcrypt) is the right
// primitive; constant-time comparison happens at the engine. Empty for
// public clients. GrantTypes / Scopes / RedirectURIs are stored as
// jsonb arrays.
type OAuthClient struct {
	bun.BaseModel `bun:"table:oauth_clients,alias:oc"`

	ID           uuid.UUID `bun:"id,pk,type:uuid"`
	TenantID     uuid.UUID `bun:"tenant_id,type:uuid,notnull"`
	ClientID     string    `bun:"client_id,notnull"`
	Name         string    `bun:"name,notnull"`
	Type         string    `bun:"type,notnull"`
	SecretHash   string    `bun:"secret_hash,notnull"`
	GrantTypes   []string  `bun:"grant_types,type:jsonb,nullzero"`
	Scopes       []string  `bun:"scopes,type:jsonb,nullzero"`
	RedirectURIs []string  `bun:"redirect_uris,type:jsonb,nullzero"`
	// Roles are what a person may be in this product. A client that
	// declares any lets in only people given one of them
	// (inventory/directory_users).
	Roles []string `bun:"roles,type:jsonb,nullzero"`
	// CartridgeRef is the cartridge that declares this client (config-as-code),
	// or empty for a seed / manually-created client. IsActive is FALSE once
	// a cartridge-managed client is removed from git — RemovedAt records
	// when. The sync loop owns these for cartridge clients; seeds stay
	// active with no ref.
	CartridgeRef string     `bun:"cartridge_ref,nullzero"`
	IsActive     bool       `bun:"is_active,notnull"`
	RemovedAt    *time.Time `bun:"removed_at,nullzero"`
	CreatedAt    time.Time  `bun:"created_at,nullzero,notnull,default:current_timestamp"`
	UpdatedAt    time.Time  `bun:"updated_at,nullzero,notnull,default:current_timestamp"`
}
