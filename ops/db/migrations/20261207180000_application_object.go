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
			// The estate object a system was made of; one system an object.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications ADD COLUMN object_id text;
				CREATE UNIQUE INDEX uq_applications_object_id ON applications (object_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `ALTER TABLE applications DROP COLUMN object_id;`)
			return err
		},
	)
}
