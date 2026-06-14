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
			// Passwordless email-login tokens (magic link / one-time code).
			// token_hash is the SHA-256 hex of the opaque token (the raw
			// token is only in the emailed link, never stored). Rows are
			// short-lived (~15m) and deleted on consume — there is no used
			// flag, deletion is the single-use mechanism.
			//
			// No seed: tokens exist only for the duration of a login attempt.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS login_tokens (
					id          uuid PRIMARY KEY,
					tenant_id   uuid NOT NULL,
					subject_id  uuid NOT NULL,
					username    text NOT NULL,
					email       text NOT NULL,
					token_hash  text NOT NULL,
					purpose     text NOT NULL,
					created_at  timestamptz NOT NULL DEFAULT NOW(),
					expires_at  timestamptz NOT NULL,
					CONSTRAINT login_tokens_tenant_hash_key UNIQUE (tenant_id, token_hash)
				);

				CREATE INDEX IF NOT EXISTS login_tokens_expires_idx
					ON login_tokens (expires_at);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS login_tokens;`)
			return err
		},
	)
}
