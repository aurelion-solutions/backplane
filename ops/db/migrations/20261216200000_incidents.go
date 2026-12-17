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
			// The backplane's own incidents and the copies of an outside
			// system's are one table, told apart by system. seq is the
			// order they are listed in: two may be opened at one moment.
			_, err := db.ExecContext(ctx, `
				CREATE SEQUENCE incident_numbers;

				CREATE TABLE incidents (
					id            uuid PRIMARY KEY,
					seq           bigint GENERATED ALWAYS AS IDENTITY,
					tenant_id     uuid NOT NULL,
					system        text NOT NULL,
					number        text NOT NULL,
					ref           text,
					url           text,
					product       text NOT NULL,
					key           text,
					title         text NOT NULL,
					description   text NOT NULL,
					stage         text NOT NULL,
					closed        boolean NOT NULL,
					graph         integer,
					team_id       text,
					team_name     text,
					assignee_id   text,
					assignee_name text,
					created_at    timestamptz NOT NULL,
					updated_at    timestamptz NOT NULL,
					UNIQUE (tenant_id, system, number),
					UNIQUE (tenant_id, system, ref)
				);
				CREATE INDEX ix_incidents_listed ON incidents (tenant_id, system, product, seq DESC);
				CREATE INDEX ix_incidents_key ON incidents (tenant_id, system, product, key, seq DESC)
					WHERE key IS NOT NULL;

				CREATE TABLE incident_objects (
					incident_id uuid NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
					object      text NOT NULL,
					note        text,
					PRIMARY KEY (incident_id, object)
				);

				CREATE TABLE incident_moves (
					id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					incident_id uuid NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
					at          timestamptz NOT NULL,
					moved_by    text NOT NULL,
					from_stage  text,
					to_stage    text NOT NULL
				);
				CREATE INDEX ix_incident_moves ON incident_moves (incident_id, id);

				CREATE TABLE incident_edits (
					id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					incident_id uuid NOT NULL REFERENCES incidents (id) ON DELETE CASCADE,
					at          timestamptz NOT NULL,
					edited_by   text NOT NULL,
					what        text NOT NULL,
					before      text,
					after       text
				);
				CREATE INDEX ix_incident_edits ON incident_edits (incident_id, id);

				CREATE TABLE incident_graphs (
					tenant_id uuid NOT NULL,
					version   integer NOT NULL,
					start     text NOT NULL,
					stages    jsonb NOT NULL,
					saved_by  text NOT NULL,
					saved_at  timestamptz NOT NULL,
					PRIMARY KEY (tenant_id, version)
				);
				INSERT INTO incident_graphs VALUES (
					'00000000-0000-0000-0000-000000000001', 1, 'Open',
					'[{"name": "Open", "next": ["In progress"], "closed": false},
					  {"name": "In progress", "next": ["Resolved"], "closed": false},
					  {"name": "Resolved", "next": ["In progress"], "closed": true}]',
					'Aurelion', now());

				CREATE TABLE incident_syncs (
					tenant_id uuid NOT NULL,
					system    text NOT NULL,
					synced_at timestamptz NOT NULL,
					PRIMARY KEY (tenant_id, system)
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE incident_syncs;
				DROP TABLE incident_graphs;
				DROP TABLE incident_edits;
				DROP TABLE incident_moves;
				DROP TABLE incident_objects;
				DROP TABLE incidents;
				DROP SEQUENCE incident_numbers;
			`)
			return err
		},
	)
}
