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
			// Second-factor credentials — one TOTP authenticator per user
			// today. secret_sealed is the AES-256-GCM ciphertext of the TOTP
			// shared secret (recoverable by design — a hash can't regenerate
			// codes — so encrypted, not hashed; key lives in the secret
			// manager). A factor is `pending` at enrol and `active` once a
			// code proves possession. No seed: factors are created by
			// enrolling.
			_, err := db.ExecContext(ctx, `
				CREATE TABLE IF NOT EXISTS mfa_factors (
					id            uuid PRIMARY KEY,
					tenant_id     uuid NOT NULL,
					subject_id    uuid NOT NULL,
					type          text NOT NULL,
					secret_sealed text NOT NULL,
					status        text NOT NULL,
					created_at    timestamptz NOT NULL DEFAULT NOW(),
					confirmed_at  timestamptz,
					last_used_at  timestamptz,
					CONSTRAINT mfa_factors_subject_type_key UNIQUE (tenant_id, subject_id, type)
				);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `DROP TABLE IF EXISTS mfa_factors;`)
			return err
		},
	)
}
