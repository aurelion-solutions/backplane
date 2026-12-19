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
			// An application may be a module of a system in an environment:
			// a part of it with an address and a way in of its own. A
			// product's action may say which of its args name one, to be
			// given it whole, secrets and all, when its worker takes the step.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications
					ADD COLUMN environment_id uuid,
					ADD COLUMN system_id      uuid,
					ADD CONSTRAINT ck_applications_module CHECK ((environment_id IS NULL) = (system_id IS NULL));
				CREATE INDEX ix_applications_module ON applications (environment_id, system_id)
					WHERE environment_id IS NOT NULL;

				ALTER TABLE workflow_actions ADD COLUMN opens jsonb NOT NULL DEFAULT '[]';
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				ALTER TABLE workflow_actions DROP COLUMN opens;
				DROP INDEX ix_applications_module;
				ALTER TABLE applications
					DROP CONSTRAINT ck_applications_module,
					DROP COLUMN system_id,
					DROP COLUMN environment_id;
			`)
			return err
		},
	)
}
