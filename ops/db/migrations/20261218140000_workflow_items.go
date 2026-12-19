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
			// A step of a for_each is done once for each item of its list:
			// the item's place in the list tells the rows apart.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE workflow_steps ADD COLUMN item integer;
				ALTER TABLE workflow_steps DROP CONSTRAINT workflow_steps_run_id_name_key;
				ALTER TABLE workflow_steps ADD CONSTRAINT uq_workflow_steps_item
					UNIQUE NULLS NOT DISTINCT (run_id, name, item);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DELETE FROM workflow_steps WHERE item IS NOT NULL;
				ALTER TABLE workflow_steps DROP CONSTRAINT uq_workflow_steps_item;
				ALTER TABLE workflow_steps ADD CONSTRAINT workflow_steps_run_id_name_key UNIQUE (run_id, name);
				ALTER TABLE workflow_steps DROP COLUMN item;
			`)
			return err
		},
	)
}
