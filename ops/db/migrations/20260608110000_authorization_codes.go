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
			// OAuth 2.1 authorization codes — the single-use credential
			// minted at /authorize and exchanged at /token. code_hash is
			// the SHA-256 hex of the opaque code (the raw code is only ever
			// in the redirect, never stored). The code_challenge columns
			// carry the PKCE binding verified at exchange. Rows are
			// short-lived (~60s) and deleted on consume — there is no used
			// flag, deletion is the single-use mechanism.
			//
			// No seed: codes exist only for the duration of a live flow.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS authorization_codes (
					id                    uuid PRIMARY KEY,
					tenant_id             uuid NOT NULL,
					code_hash             text NOT NULL,
					client_id             text NOT NULL,
					redirect_uri          text NOT NULL,
					subject_id            uuid NOT NULL,
					subject_username      text NOT NULL,
					scope                 text NOT NULL,
					code_challenge        text NOT NULL,
					code_challenge_method text NOT NULL,
					nonce                 text NOT NULL,
					created_at            timestamptz NOT NULL DEFAULT NOW(),
					expires_at            timestamptz NOT NULL,
					CONSTRAINT authorization_codes_tenant_hash_key UNIQUE (tenant_id, code_hash)
				);

				CREATE INDEX IF NOT EXISTS authorization_codes_expires_idx
					ON authorization_codes (expires_at);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS authorization_codes;`)
			return err
		},
	)
}
