// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package migrations

import (
	"context"

	"github.com/uptrace/bun"
)

// renameClient moves everything kept under one OAuth client id to another:
// the client itself, the roles people hold in it, and what it owns as a
// product — its workflow actions, steps and workers, its applications and
// its incidents. Codes it was given are dropped: they live a minute.
func renameClient(ctx context.Context, db *bun.DB, from, to string) error {
	return db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, q := range []string{
			// The sync from the cartridges may have made the new one already;
			// the old row, with its history, is the one kept.
			`DELETE FROM oauth_clients n WHERE n.client_id = ?1
				AND EXISTS (SELECT 1 FROM oauth_clients o
					WHERE o.tenant_id = n.tenant_id AND o.client_id = ?0)`,
			`UPDATE oauth_clients SET client_id = ?1, updated_at = now() WHERE client_id = ?0`,
			// A role someone already holds under the new id wins.
			`DELETE FROM directory_user_roles o WHERE o.client_id = ?0
				AND EXISTS (SELECT 1 FROM directory_user_roles n
					WHERE n.user_id = o.user_id AND n.client_id = ?1)`,
			`UPDATE directory_user_roles SET client_id = ?1 WHERE client_id = ?0`,
			`DELETE FROM authorization_codes WHERE client_id = ?0`,
			// A worker says who it is again within seconds of starting.
			`DELETE FROM workflow_workers WHERE owner = ?0`,
			`UPDATE workflow_actions SET owner = ?1 WHERE owner = ?0`,
			`UPDATE workflow_steps SET owner = ?1 WHERE owner = ?0`,
			`UPDATE applications SET owner = ?1 WHERE owner = ?0`,
			`UPDATE incidents SET product = ?1 WHERE product = ?0`,
		} {
			if _, err := tx.ExecContext(ctx, q, from, to); err != nil {
				return err
			}
		}
		return nil
	})
}

func init() {
	Migrations.MustRegister(
		func(ctx context.Context, db *bun.DB) error {
			// Every product's client is called by the product's name alone;
			// Glyph's was glyph-admin.
			return renameClient(ctx, db, "glyph-admin", "glyph")
		},
		func(ctx context.Context, db *bun.DB) error {
			return renameClient(ctx, db, "glyph", "glyph-admin")
		},
	)
}
