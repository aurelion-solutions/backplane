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
				-- Which findings each assessment run saw, new and known alike.
				CREATE TABLE finding_sightings (
					run_id     UUID NOT NULL REFERENCES policy_assessment_runs (id) ON DELETE CASCADE,
					finding_id UUID NOT NULL REFERENCES findings (id) ON DELETE CASCADE,
					PRIMARY KEY (run_id, finding_id)
				);
				CREATE INDEX ix_finding_sightings_finding ON finding_sightings (finding_id);

				INSERT INTO finding_sightings (run_id, finding_id)
				SELECT assessment_run_id, id FROM findings
				UNION
				SELECT last_seen_run_id, id FROM findings;
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS finding_sightings;`)
			return err
		},
	)
}
