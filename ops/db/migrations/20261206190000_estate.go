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
			// The estate: what connectors found, as objects and the
			// relations between them. changed_at is stamped by the
			// database's clock as a change is written, so a reader that
			// keeps a copy asks only for what is new to it.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE estate_objects (
					id            text        PRIMARY KEY,
					kind          text        NOT NULL,
					name          text        NOT NULL,
					site          text,
					attrs         jsonb       NOT NULL,
					given_site    text,
					given_by      text        NOT NULL DEFAULT '',
					given_at      timestamptz,
					gone          boolean     NOT NULL DEFAULT false,
					first_seen_at timestamptz NOT NULL,
					last_seen_at  timestamptz NOT NULL,
					changed_at    timestamptz NOT NULL DEFAULT clock_timestamp()
				);
				CREATE INDEX estate_objects_changed ON estate_objects (changed_at, id COLLATE "C");

				CREATE TABLE estate_relations (
					from_id text        NOT NULL,
					to_id   text        NOT NULL,
					kind    text        NOT NULL,
					attrs   jsonb       NOT NULL,
					source  text        NOT NULL,
					seen_at timestamptz NOT NULL,
					PRIMARY KEY (from_id, to_id, kind)
				);
				CREATE INDEX estate_relations_to ON estate_relations (to_id, kind);
				CREATE INDEX estate_relations_source ON estate_relations (source, seen_at);

				CREATE TABLE estate_aliases (
					alias     text PRIMARY KEY,
					object_id text NOT NULL
				);

				CREATE TABLE estate_presence (
					object_id text        NOT NULL,
					source    text        NOT NULL,
					since     timestamptz NOT NULL,
					until     timestamptz,
					seen_at   timestamptz NOT NULL,
					PRIMARY KEY (object_id, source, since)
				);
				CREATE INDEX estate_presence_source ON estate_presence (source, seen_at) WHERE until IS NULL;
				CREATE INDEX estate_presence_seen ON estate_presence (seen_at, object_id COLLATE "C", source COLLATE "C") WHERE until IS NULL;

				CREATE TABLE estate_packages (
					object_id      text NOT NULL,
					name           text NOT NULL,
					version        text NOT NULL,
					arch           text NOT NULL,
					source_name    text NOT NULL DEFAULT '',
					source_version text NOT NULL DEFAULT '',
					PRIMARY KEY (object_id, name, version, arch)
				);

				CREATE TABLE estate_waiting (
					from_id text        NOT NULL,
					to_id   text        NOT NULL,
					kind    text        NOT NULL,
					attrs   jsonb       NOT NULL,
					source  text        NOT NULL,
					at      timestamptz NOT NULL,
					PRIMARY KEY (from_id, to_id, kind)
				);

				CREATE TABLE estate_landed (
					task_id   uuid        PRIMARY KEY,
					landed_at timestamptz NOT NULL,
					objects   integer     NOT NULL,
					relations integer     NOT NULL,
					waiting   integer     NOT NULL,
					added     integer     NOT NULL,
					changed   integer     NOT NULL,
					missing   integer     NOT NULL,
					error     text        NOT NULL
				);

				CREATE TABLE estate_reading (
					one      boolean     PRIMARY KEY DEFAULT true CHECK (one),
					ended_to timestamptz NOT NULL
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE estate_reading, estate_landed, estate_waiting, estate_packages,
					estate_presence, estate_aliases, estate_relations, estate_objects;
			`)
			return err
		},
	)
}
