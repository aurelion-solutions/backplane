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
			// A task sent to a connector, and every result the connector
			// answered with, kept as it came. A task does not point at
			// connector_instances: what a connector answered outlives its
			// registration.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE connector_tasks (
					id             uuid        PRIMARY KEY,
					connector      text        NOT NULL,
					operation      text        NOT NULL,
					correlation_id text        NOT NULL,
					status         text        NOT NULL,
					instance       text        NOT NULL DEFAULT '',
					error_code     text        NOT NULL DEFAULT '',
					error_message  text        NOT NULL DEFAULT '',
					sent_at        timestamptz NOT NULL,
					expires_at     timestamptz NOT NULL,
					taken_at       timestamptz,
					finished_at    timestamptz
				);
				CREATE INDEX connector_tasks_sent_at ON connector_tasks (sent_at DESC, id DESC);
				CREATE INDEX connector_tasks_connector ON connector_tasks (connector, sent_at DESC);
				CREATE INDEX connector_tasks_correlation ON connector_tasks (correlation_id);

				CREATE TABLE connector_task_results (
					id            uuid        PRIMARY KEY,
					task_id       uuid        NOT NULL REFERENCES connector_tasks (id) ON DELETE CASCADE,
					part          integer     NOT NULL,
					parts         integer     NOT NULL,
					status        text        NOT NULL,
					started_at    timestamptz NOT NULL,
					finished_at   timestamptz NOT NULL,
					report        jsonb,
					error_code    text        NOT NULL DEFAULT '',
					error_message text        NOT NULL DEFAULT '',
					received_at   timestamptz NOT NULL
				);
				CREATE INDEX connector_task_results_task ON connector_task_results (task_id, received_at);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE connector_task_results;
				DROP TABLE connector_tasks;
			`)
			return err
		},
	)
}
