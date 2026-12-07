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
			// A connector is registered by a person and proves itself with
			// keys derived from its registration secret; only the public
			// halves are stored. Rows that registered themselves without
			// keys cannot be trusted and are removed. last_seen_at becomes
			// nullable: a registered connector has not been seen until its
			// first signed heartbeat.
			_, err := db.ExecContext(ctx, `
				DELETE FROM connector_instances;
				ALTER TABLE connector_instances
					ADD COLUMN signing_key bytea NOT NULL,
					ADD COLUMN sealing_key bytea NOT NULL,
					ADD COLUMN kind        text  NOT NULL DEFAULT '',
					ADD COLUMN software    text  NOT NULL DEFAULT '',
					ADD COLUMN operations  jsonb NOT NULL DEFAULT '[]'::jsonb,
					ALTER COLUMN last_seen_at DROP NOT NULL,
					ALTER COLUMN last_seen_at DROP DEFAULT;
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				UPDATE connector_instances SET last_seen_at = NOW() WHERE last_seen_at IS NULL;
				ALTER TABLE connector_instances
					ALTER COLUMN last_seen_at SET DEFAULT NOW(),
					ALTER COLUMN last_seen_at SET NOT NULL,
					DROP COLUMN operations,
					DROP COLUMN software,
					DROP COLUMN kind,
					DROP COLUMN sealing_key,
					DROP COLUMN signing_key;
			`)
			return err
		},
	)
}
