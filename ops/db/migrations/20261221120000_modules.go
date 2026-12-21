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
			// A module is a part of a system, the same one in every
			// environment; what stands in an environment is an instance
			// of it, as many as are deployed there. An application's name
			// is a label, not what tells it apart.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE modules (
					id         uuid PRIMARY KEY,
					system_id  uuid NOT NULL REFERENCES systems (id) ON DELETE RESTRICT,
					name       text NOT NULL,
					created_at timestamptz NOT NULL,
					updated_at timestamptz NOT NULL,
					UNIQUE (id, system_id)
				);
				CREATE UNIQUE INDEX uq_modules_name ON modules (system_id, lower(name));

				-- Every instance there is is of a module named as it is,
				-- without the «in LVT3» its environment was named into it.
				INSERT INTO modules (id, system_id, name, created_at, updated_at)
				SELECT gen_random_uuid(), m.system_id, m.name, now(), now()
				FROM (
					SELECT DISTINCT ON (a.system_id, lower(n.name)) a.system_id, n.name
					FROM applications a
					JOIN environments e ON e.id = a.environment_id
					CROSS JOIN LATERAL (SELECT regexp_replace(a.name, '\s+in\s+' || e.name || '$', '', 'i') AS name) n
					WHERE a.system_id IS NOT NULL
					ORDER BY a.system_id, lower(n.name), a.created_at
				) m;

				ALTER TABLE applications ADD COLUMN module_id uuid;
				UPDATE applications a SET module_id = mo.id
				FROM environments e, modules mo
				WHERE e.id = a.environment_id AND mo.system_id = a.system_id
					AND lower(mo.name) = lower(regexp_replace(a.name, '\s+in\s+' || e.name || '$', '', 'i'));

				ALTER TABLE applications
					ADD CONSTRAINT fk_applications_module FOREIGN KEY (module_id, system_id)
						REFERENCES modules (id, system_id) ON DELETE RESTRICT,
					ADD CONSTRAINT ck_applications_instance
						CHECK ((environment_id IS NULL) = (module_id IS NULL)),
					DROP CONSTRAINT uq_applications_name;
				CREATE INDEX ix_applications_module_id ON applications (module_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications
					DROP CONSTRAINT ck_applications_instance,
					DROP CONSTRAINT fk_applications_module,
					DROP COLUMN module_id,
					ADD CONSTRAINT uq_applications_name UNIQUE (name);
				DROP TABLE modules;
			`)
			return err
		},
	)
}
