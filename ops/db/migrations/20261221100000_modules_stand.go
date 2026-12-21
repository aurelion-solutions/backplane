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
			// A module is a part of a system where the system stands: the
			// system is not taken out of an environment while a module of
			// it is there.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications
					ADD CONSTRAINT fk_applications_standing
					FOREIGN KEY (environment_id, system_id)
					REFERENCES environment_systems (environment_id, system_id)
					ON DELETE RESTRICT;
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications DROP CONSTRAINT fk_applications_standing;
			`)
			return err
		},
	)
}
