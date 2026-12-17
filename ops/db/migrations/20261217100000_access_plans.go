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
			_, err := db.ExecContext(ctx, `
				-- What the account is to be while the initiative stands.
				ALTER TABLE initiatives ADD COLUMN state TEXT NOT NULL DEFAULT 'active'
					CHECK (state IN ('active', 'blocked'));

				CREATE TABLE access_plans (
					id             UUID        PRIMARY KEY,
					principal_id   UUID        NOT NULL REFERENCES principals (id) ON DELETE CASCADE,
					cause          TEXT        NOT NULL UNIQUE,
					status         TEXT        NOT NULL CHECK (status IN ('waiting', 'ready', 'done', 'failed', 'superseded')),
					needs_approval BOOLEAN     NOT NULL,
					approved_by    TEXT        NOT NULL,
					approved_at    TIMESTAMPTZ,
					left_out       JSONB       NOT NULL,
					created_at     TIMESTAMPTZ NOT NULL,
					updated_at     TIMESTAMPTZ NOT NULL
				);
				CREATE INDEX ix_access_plans_principal ON access_plans (principal_id, created_at DESC);

				CREATE TABLE access_plan_items (
					id             UUID        PRIMARY KEY,
					plan_id        UUID        NOT NULL REFERENCES access_plans (id) ON DELETE CASCADE,
					place          INTEGER     NOT NULL,
					application_id UUID        NOT NULL REFERENCES applications (id) ON DELETE CASCADE,
					operation      TEXT        NOT NULL CHECK (operation IN ('create', 'block', 'unblock', 'delete')),
					username       TEXT        NOT NULL,
					descriptor     JSONB       NOT NULL,
					reasons        JSONB       NOT NULL,
					not_before     TIMESTAMPTZ,
					status         TEXT        NOT NULL CHECK (status IN ('planned', 'doing', 'done', 'failed', 'dropped')),
					note           TEXT        NOT NULL,
					asked          BOOLEAN     NOT NULL,
					failures       INTEGER     NOT NULL,
					updated_at     TIMESTAMPTZ NOT NULL,
					UNIQUE (plan_id, place)
				);
				-- What is still to be done, by when.
				CREATE INDEX ix_access_plan_items_open ON access_plan_items (not_before)
					WHERE status IN ('planned', 'doing', 'failed');
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE IF EXISTS access_plan_items, access_plans;
				ALTER TABLE initiatives DROP COLUMN IF EXISTS state;
			`)
			return err
		},
	)
}
