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
			// Apart from the object's row, which a landing writes whole: a
			// label set meanwhile is not lost to it.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE estate_labels (
					object_id text NOT NULL,
					key       text NOT NULL,
					value     text NOT NULL,
					PRIMARY KEY (object_id, key)
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE estate_labels;`)
			return err
		},
	)
}
