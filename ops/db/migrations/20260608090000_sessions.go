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
			// Browser-bound SSO sessions — the auth-runtime state behind
			// Glyph's human login. token_hash is the SHA-256 hex of the
			// opaque cookie token (the bearer secret is never stored), so
			// a leaked row cannot be replayed as a cookie. last_seen_at
			// drives idle-timeout; expires_at is the absolute / remember-me
			// ceiling; a non-null revoked_at means dead regardless.
			//
			// No principal FK — same reconciliation boundary as
			// directory_users. No seed: sessions are minted by logging in.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS sessions (
					id            uuid PRIMARY KEY,
					tenant_id     uuid NOT NULL,
					subject_id    uuid NOT NULL,
					username      text NOT NULL,
					token_hash    text NOT NULL,
					remember_me   boolean NOT NULL DEFAULT false,
					created_at    timestamptz NOT NULL DEFAULT NOW(),
					last_seen_at  timestamptz NOT NULL,
					expires_at    timestamptz NOT NULL,
					revoked_at    timestamptz,
					CONSTRAINT sessions_tenant_token_key UNIQUE (tenant_id, token_hash)
				);

				CREATE INDEX IF NOT EXISTS sessions_subject_idx
					ON sessions (tenant_id, subject_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS sessions;`)
			return err
		},
	)
}
