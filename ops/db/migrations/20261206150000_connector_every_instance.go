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
			// A connector whose every instance takes each task: which of
			// its instances were seen lately, and how each one's run of a
			// task went.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE connector_instances ADD COLUMN every_instance boolean NOT NULL DEFAULT false;

				CREATE TABLE connector_seen_instances (
					connector    VARCHAR(255) NOT NULL REFERENCES connector_instances (instance_id) ON DELETE CASCADE,
					instance     text         NOT NULL,
					last_seen_at timestamptz  NOT NULL,
					PRIMARY KEY (connector, instance)
				);

				ALTER TABLE connector_tasks ADD COLUMN every_instance boolean NOT NULL DEFAULT false;
				ALTER TABLE connector_task_results ADD COLUMN instance text NOT NULL DEFAULT '';

				CREATE TABLE connector_task_runs (
					task_id       uuid        NOT NULL REFERENCES connector_tasks (id) ON DELETE CASCADE,
					instance      text        NOT NULL,
					status        text        NOT NULL,
					error_code    text        NOT NULL DEFAULT '',
					error_message text        NOT NULL DEFAULT '',
					taken_at      timestamptz,
					finished_at   timestamptz,
					PRIMARY KEY (task_id, instance)
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE connector_task_runs;
				ALTER TABLE connector_task_results DROP COLUMN instance;
				ALTER TABLE connector_tasks DROP COLUMN every_instance;
				DROP TABLE connector_seen_instances;
				ALTER TABLE connector_instances DROP COLUMN every_instance;
			`)
			return err
		},
	)
}
