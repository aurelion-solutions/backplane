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
			// What a target of the connector holds, as its heartbeat says:
			// the fields a person gives a system it is sent to.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE connector_instances ADD COLUMN target jsonb NOT NULL DEFAULT '[]';
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `ALTER TABLE connector_instances DROP COLUMN target;`)
			return err
		},
	)
}
