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
			// A person signs in with a username or an email, whatever its
			// case, so both are unique with the case aside. What a person
			// may do in a product is one role of those the product's
			// client declares. Teams are the platform's: every product
			// sees the same ones.
			_, err := db.ExecContext(ctx, `
				ALTER TABLE directory_users
					DROP CONSTRAINT directory_users_tenant_username_key,
					ADD COLUMN signed_in_at timestamptz;
				CREATE UNIQUE INDEX uq_directory_users_username
					ON directory_users (tenant_id, lower(username));
				CREATE UNIQUE INDEX uq_directory_users_email
					ON directory_users (tenant_id, lower(email));

				ALTER TABLE oauth_clients ADD COLUMN roles jsonb;
				-- Who the person is, is read when the code is exchanged.
				DELETE FROM authorization_codes;
				ALTER TABLE authorization_codes
					DROP COLUMN subject_username,
					ADD COLUMN session_id uuid NOT NULL;

				CREATE TABLE directory_user_roles (
					user_id   uuid NOT NULL REFERENCES directory_users (id) ON DELETE CASCADE,
					client_id text NOT NULL,
					role      text NOT NULL,
					PRIMARY KEY (user_id, client_id)
				);
				CREATE INDEX ix_directory_user_roles_client ON directory_user_roles (client_id);

				CREATE TABLE teams (
					id         uuid PRIMARY KEY,
					tenant_id  uuid NOT NULL,
					name       text NOT NULL,
					created_at timestamptz NOT NULL,
					updated_at timestamptz NOT NULL
				);
				CREATE UNIQUE INDEX uq_teams_name ON teams (tenant_id, lower(name));

				CREATE TABLE team_members (
					team_id uuid NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
					user_id uuid NOT NULL REFERENCES directory_users (id) ON DELETE CASCADE,
					PRIMARY KEY (team_id, user_id)
				);
				CREATE INDEX ix_team_members_user ON team_members (user_id);
			`)
			return err
		},
		func(ctx context.Context, db *bun.DB) error {
			_, err := db.ExecContext(ctx, `
				DROP TABLE team_members;
				DROP TABLE teams;
				DROP TABLE directory_user_roles;
				ALTER TABLE oauth_clients DROP COLUMN roles;
				DELETE FROM authorization_codes;
				ALTER TABLE authorization_codes
					DROP COLUMN session_id,
					ADD COLUMN subject_username text NOT NULL;
				DROP INDEX uq_directory_users_email;
				DROP INDEX uq_directory_users_username;
				ALTER TABLE directory_users
					DROP COLUMN signed_in_at,
					ADD CONSTRAINT directory_users_tenant_username_key UNIQUE (tenant_id, username);
			`)
			return err
		},
	)
}
