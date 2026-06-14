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
			// Human authentication attempts — the sign-in log. One row per
			// attempt (success or failure), written by the login ceremony.
			// username is recorded as submitted (may name no real user — a
			// failed guess); no credential material is stored.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS sign_in_attempts (
					id         uuid PRIMARY KEY,
					tenant_id  uuid NOT NULL,
					username   text NOT NULL,
					method     text NOT NULL DEFAULT 'password',
					outcome    text NOT NULL,
					ip         text,
					user_agent text,
					at         timestamptz NOT NULL,
					CONSTRAINT sign_in_attempts_outcome_check
						CHECK (outcome IN ('success','failed'))
				);

				CREATE INDEX IF NOT EXISTS sign_in_attempts_tenant_at_idx
					ON sign_in_attempts (tenant_id, at DESC);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS sign_in_attempts;`)
			return err
		},
	)
}
