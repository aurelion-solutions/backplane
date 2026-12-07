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
			// A file a connector may ask for, by the SHA-256 of its content.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE connector_packages (
					sha256   text        PRIMARY KEY,
					name     text        NOT NULL,
					size     bigint      NOT NULL,
					content  bytea       NOT NULL,
					added_at timestamptz NOT NULL
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE connector_packages;`)
			return err
		},
	)
}
