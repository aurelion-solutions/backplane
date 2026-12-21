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
			// A product sees only the runs shown to it. policy_assessment is
			// the platform's, shown to Lens by its file from now on; the runs
			// it made before are Lens's to follow too.
			_, err := db.ExecContext(ctx, `
				UPDATE workflow_runs SET products = array_append(products, 'lens')
					WHERE workflow = 'policy_assessment' AND NOT 'lens' = ANY(products);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				UPDATE workflow_runs SET products = array_remove(products, 'lens')
					WHERE workflow = 'policy_assessment';
			`)
			return err
		},
	)
}
