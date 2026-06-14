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
			// WebAuthn credentials — the stored half of passkey sign-in. One
			// row per registered authenticator. `credential` is the full
			// go-webauthn Credential record as JSON (public key + sign count +
			// AAGUID + transports + attestation); `credential_id` is the raw
			// authenticator handle, broken out and uniquely indexed so a
			// discoverable (usernameless) login resolves the owner from just
			// the assertion. No secret material — a passkey is a public key.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS passkeys (
					id            uuid PRIMARY KEY,
					tenant_id     uuid NOT NULL,
					subject_id    uuid NOT NULL,
					credential_id bytea NOT NULL,
					credential    jsonb NOT NULL,
					name          text NOT NULL,
					created_at    timestamptz NOT NULL DEFAULT NOW(),
					last_used_at  timestamptz,
					CONSTRAINT passkeys_credential_id_key UNIQUE (credential_id)
				);
				CREATE INDEX IF NOT EXISTS passkeys_subject_idx ON passkeys (tenant_id, subject_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS passkeys;`)
			return err
		},
	)
}
