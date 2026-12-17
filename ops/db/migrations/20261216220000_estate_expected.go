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
			_, err := db.ExecContext(ctx, `
				ALTER TABLE estate_objects
					ADD COLUMN expected_by    text  NOT NULL DEFAULT '',
					ADD COLUMN expected_names jsonb NOT NULL DEFAULT '[]';
				CREATE INDEX estate_objects_expected ON estate_objects (expected_by) WHERE expected_by <> '';
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DELETE FROM estate_labels USING estate_objects o WHERE o.id = object_id AND o.expected_by <> '';
				DELETE FROM estate_objects WHERE expected_by <> '';
				ALTER TABLE estate_objects DROP COLUMN expected_by, DROP COLUMN expected_names;
			`)
			return err
		},
	)
}
