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
			// Make oauth_clients cartridge-syncable: cartridge_ref names the
			// bundle that declares a client (config-as-code), is_active +
			// removed_at let the sync loop deactivate a client that has left
			// git without deleting the row. Existing (seed) rows are active
			// and unmanaged (NULL cartridge_ref).
			_, err := db.ExecContext(ctx, `
				ALTER TABLE oauth_clients
					ADD COLUMN IF NOT EXISTS cartridge_ref text,
					ADD COLUMN IF NOT EXISTS is_active boolean NOT NULL DEFAULT true,
					ADD COLUMN IF NOT EXISTS removed_at timestamptz;

				CREATE INDEX IF NOT EXISTS oauth_clients_cartridge_idx
					ON oauth_clients (cartridge_ref) WHERE cartridge_ref IS NOT NULL;
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP INDEX IF EXISTS oauth_clients_cartridge_idx;
				ALTER TABLE oauth_clients
					DROP COLUMN IF EXISTS cartridge_ref,
					DROP COLUMN IF EXISTS is_active,
					DROP COLUMN IF EXISTS removed_at;
			`)
			return err
		},
	)
}
