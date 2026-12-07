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
			// What agents say of the files they watch, each message kept
			// as it came. It does not point at connector_instances: what
			// an agent said outlives its registration.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE connector_files (
					seq            bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					id             uuid        NOT NULL UNIQUE,
					connector      text        NOT NULL,
					correlation_id text        NOT NULL,
					sent_at        timestamptz NOT NULL,
					body           jsonb       NOT NULL,
					received_at    timestamptz NOT NULL
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE connector_files;`)
			return err
		},
	)
}
