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
			// Two instances in one environment are told apart by their
			// names: «Optima blue» and «Optima green» of one module, side
			// by side. In another environment a name is free again.
			_, err := db.ExecContext(ctx, `
				CREATE UNIQUE INDEX uq_applications_instance_name
					ON applications (environment_id, lower(name))
					WHERE environment_id IS NOT NULL;
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP INDEX uq_applications_instance_name;`)
			return err
		},
	)
}
