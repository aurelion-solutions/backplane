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
			// Environments and the systems in them are the platform's:
			// every product sees the same ones.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE environments (
					id         uuid PRIMARY KEY,
					tenant_id  uuid NOT NULL,
					name       text NOT NULL,
					created_at timestamptz NOT NULL,
					updated_at timestamptz NOT NULL
				);
				CREATE UNIQUE INDEX uq_environments_name ON environments (tenant_id, lower(name));

				CREATE TABLE systems (
					id        uuid PRIMARY KEY,
					tenant_id uuid NOT NULL,
					name      text NOT NULL
				);
				CREATE UNIQUE INDEX uq_systems_name ON systems (tenant_id, lower(name));

				CREATE TABLE environment_systems (
					environment_id uuid NOT NULL REFERENCES environments (id) ON DELETE CASCADE,
					system_id      uuid NOT NULL REFERENCES systems (id) ON DELETE CASCADE,
					PRIMARY KEY (environment_id, system_id)
				);
				CREATE INDEX ix_environment_systems_system ON environment_systems (system_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE environment_systems;
				DROP TABLE systems;
				DROP TABLE environments;
			`)
			return err
		},
	)
}
