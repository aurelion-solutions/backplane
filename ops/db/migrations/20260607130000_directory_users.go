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
			// Glyph's local user directory — the human side of the
			// authentication source of truth (the machine side is
			// oauth_clients). password_hash is a bcrypt hash (cost + salt
			// embedded), empty for passwordless / invited users.
			//
			// No principal FK: the tie to a governed identity is produced
			// by reconciliation (directory → Account(app = Glyph) →
			// Principal), never stored here.
			//
			// Schema only — no seed. Fixture / demo users are loaded by a
			// dev-only seed mechanism, never by a schema migration (a
			// migration runs in every environment; a fixture must not).
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS directory_users (
					id            uuid PRIMARY KEY,
					tenant_id     uuid NOT NULL,
					username      text NOT NULL,
					email         text,
					display_name  text,
					password_hash text NOT NULL DEFAULT '',
					status        text NOT NULL DEFAULT 'active',
					created_at    timestamptz NOT NULL DEFAULT NOW(),
					updated_at    timestamptz NOT NULL DEFAULT NOW(),
					CONSTRAINT directory_users_status_check
						CHECK (status IN ('active','suspended','invited')),
					CONSTRAINT directory_users_tenant_username_key
						UNIQUE (tenant_id, username)
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS directory_users;`)
			return err
		},
	)
}
