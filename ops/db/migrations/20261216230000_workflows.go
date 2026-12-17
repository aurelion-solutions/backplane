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
				DROP TABLE IF EXISTS pipelines, worker_slots, pipeline_event_waiters, step_runs, pipeline_runs CASCADE;
				DROP TYPE IF EXISTS pipeline_trigger_source, pipeline_event_waiter_status, step_run_status, pipeline_run_status;

				-- What a step may call, and whose worker carries it out.
				CREATE TABLE workflow_actions (
					name          TEXT        PRIMARY KEY,
					owner         TEXT        NOT NULL,
					about         TEXT        NOT NULL DEFAULT '',
					args_schema   JSONB,
					result_schema JSONB,
					repeatable    BOOLEAN     NOT NULL,
					secrets       BOOLEAN     NOT NULL,
					declared_at   TIMESTAMPTZ NOT NULL
				);

				CREATE TABLE workflow_runs (
					id          UUID        PRIMARY KEY,
					workflow    TEXT        NOT NULL,
					version     INTEGER     NOT NULL,
					cartridge   TEXT        NOT NULL,
					products    TEXT[]      NOT NULL,
					definition  JSONB       NOT NULL,
					args        JSONB       NOT NULL,
					status      TEXT        NOT NULL CHECK (status IN ('running', 'waiting', 'completed', 'failed', 'cancelled')),
					trigger     TEXT        NOT NULL CHECK (trigger IN ('manual', 'schedule', 'event')),
					started_by  TEXT        NOT NULL,
					chain       INTEGER     NOT NULL,
					cause       TEXT,
					error       TEXT        NOT NULL,
					created_at  TIMESTAMPTZ NOT NULL,
					finished_at TIMESTAMPTZ
				);
				CREATE UNIQUE INDEX uq_workflow_runs_cause ON workflow_runs (workflow, cause) WHERE cause IS NOT NULL;
				CREATE INDEX ix_workflow_runs_workflow ON workflow_runs (workflow, created_at DESC, id DESC);
				CREATE INDEX ix_workflow_runs_created ON workflow_runs (created_at DESC, id DESC);
				CREATE INDEX ix_workflow_runs_finished ON workflow_runs (finished_at);

				CREATE TABLE workflow_steps (
					id          UUID        PRIMARY KEY,
					run_id      UUID        NOT NULL REFERENCES workflow_runs (id) ON DELETE CASCADE,
					name        TEXT        NOT NULL,
					place       INTEGER     NOT NULL,
					status      TEXT        NOT NULL CHECK (status IN ('running', 'waiting', 'completed', 'failed', 'skipped', 'cancelled')),
					action      TEXT        NOT NULL,
					owner       TEXT        NOT NULL,
					args        JSONB       NOT NULL,
					event       TEXT        NOT NULL,
					result      JSONB,
					error       TEXT        NOT NULL,
					label       TEXT        NOT NULL,
					repeatable  BOOLEAN     NOT NULL,
					attempt     INTEGER     NOT NULL,
					taken_by    TEXT        NOT NULL,
					taken_at    TIMESTAMPTZ,
					heard_at    TIMESTAMPTZ,
					deadline    TIMESTAMPTZ,
					started_at  TIMESTAMPTZ NOT NULL,
					finished_at TIMESTAMPTZ,
					UNIQUE (run_id, name)
				);
				CREATE INDEX ix_workflow_steps_open ON workflow_steps (owner, started_at) WHERE status IN ('running', 'waiting');
				CREATE INDEX ix_workflow_steps_taken ON workflow_steps (owner, taken_by, taken_at DESC);

				-- When a workflow's schedule last came round.
				CREATE TABLE workflow_fires (
					workflow TEXT        PRIMARY KEY,
					at       TIMESTAMPTZ NOT NULL
				);

				CREATE TABLE workflow_workers (
					owner      TEXT        NOT NULL,
					name       TEXT        NOT NULL,
					labels     TEXT[]      NOT NULL,
					started_at TIMESTAMPTZ NOT NULL,
					seen_at    TIMESTAMPTZ NOT NULL,
					PRIMARY KEY (owner, name)
				);

				-- Ends of runs still to be told.
				CREATE TABLE workflow_outbox (
					id      UUID        PRIMARY KEY,
					run_id  UUID        NOT NULL,
					event   TEXT        NOT NULL,
					payload JSONB       NOT NULL,
					at      TIMESTAMPTZ NOT NULL
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE IF EXISTS workflow_outbox, workflow_workers, workflow_fires, workflow_steps, workflow_runs, workflow_actions;
			`)
			return err
		},
	)
}
