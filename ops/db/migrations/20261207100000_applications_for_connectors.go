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
			// An application is what a connector is sent to: its secrets are
			// the secret manager's, the row says only that there are some.
			// A discover run says which application it collects from.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications ADD COLUMN has_secrets boolean NOT NULL DEFAULT false;
				ALTER TABLE inventory_discover_runs ADD COLUMN application_id uuid;
				CREATE INDEX ix_inventory_discover_runs_application ON inventory_discover_runs (application_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP INDEX ix_inventory_discover_runs_application;
				ALTER TABLE inventory_discover_runs DROP COLUMN application_id;
				ALTER TABLE applications DROP COLUMN has_secrets;
			`)
			return err
		},
	)
}
