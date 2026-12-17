// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

func init() {
	Migrations.MustRegister(
		func(ctx context.Context, db *bun.DB) error {
			// OAuth 2.1 / OIDC client registrations. A client is a
			// registered relying party or machine identity that requests
			// tokens from the authorization server (engines/auth_oauth).
			//
			// Natural key is (tenant_id, client_id): client_id is unique
			// within a tenant, never globally. secret_hash is the SHA-256
			// hex digest of the client secret (high-entropy, so a fast
			// digest, not bcrypt); empty for public clients.
			//
			// Schema only — no seed. Demo clients are declared as
			// config-as-code in the cartridges' client.yaml files and mirrored
			// to this table by core/oauth_clients sync, never seeded here.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS oauth_clients (
					id            uuid PRIMARY KEY,
					tenant_id     uuid NOT NULL,
					client_id     text NOT NULL,
					name          text NOT NULL,
					type          text NOT NULL,
					secret_hash   text NOT NULL DEFAULT '',
					grant_types   jsonb NOT NULL DEFAULT '[]'::jsonb,
					scopes        jsonb NOT NULL DEFAULT '[]'::jsonb,
					redirect_uris jsonb NOT NULL DEFAULT '[]'::jsonb,
					created_at    timestamptz NOT NULL DEFAULT NOW(),
					updated_at    timestamptz NOT NULL DEFAULT NOW(),
					CONSTRAINT oauth_clients_type_check
						CHECK (type IN ('public','confidential')),
					CONSTRAINT oauth_clients_tenant_client_key
						UNIQUE (tenant_id, client_id)
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS oauth_clients;`)
			return err
		},
	)
}
