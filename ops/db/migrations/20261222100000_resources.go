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
			// A resource of a system in an environment — a VM, a piece of
			// hardware, a container, a workload of the estate — or of one
			// instance of a module of it there. One object may be the
			// resource of several, and a system or an instance has many.
			// It goes with its system out of the environment, and with its
			// instance.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE applications
					ADD CONSTRAINT uq_applications_instance UNIQUE (id, environment_id, system_id);

				CREATE TABLE resources (
					environment_id uuid NOT NULL,
					system_id      uuid NOT NULL,
					instance_id    uuid,
					object_id      text NOT NULL,
					FOREIGN KEY (environment_id, system_id)
						REFERENCES environment_systems (environment_id, system_id) ON DELETE CASCADE,
					FOREIGN KEY (instance_id, environment_id, system_id)
						REFERENCES applications (id, environment_id, system_id) ON DELETE CASCADE,
					CONSTRAINT uq_resources UNIQUE NULLS NOT DISTINCT
						(environment_id, system_id, instance_id, object_id)
				);
				CREATE INDEX ix_resources_object_id ON resources (object_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE resources;
				ALTER TABLE applications DROP CONSTRAINT uq_applications_instance;
			`)
			return err
		},
	)
}
