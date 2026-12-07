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
			// A task remembers the name of the target it was sent for, and
			// ended tasks are read in the order they ended.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE connector_tasks ADD COLUMN target_name text NOT NULL DEFAULT '';
				CREATE INDEX connector_tasks_finished ON connector_tasks (finished_at, id) WHERE finished_at IS NOT NULL;
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP INDEX connector_tasks_finished;
				ALTER TABLE connector_tasks DROP COLUMN target_name;
			`)
			return err
		},
	)
}
