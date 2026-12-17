// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// OfPrincipal returns the accounts the principal holds, by application
// and name. A deleted one is not among them.
func (r *BunRepository) OfPrincipal(ctx context.Context, db bun.IDB, principalID uuid.UUID) ([]*Account, error) {
	out := []*Account{}
	err := db.NewSelect().Model(&out).
		Where("principal_id = ?", principalID).
		Where("effective_state <> ?", StateNotExist).
		Order("application_id", "username").Scan(ctx)
	return out, err
}

// Taken says whether the name is, or ever was, somebody else's account or
// mail address in the application. A name is never given to a second person.
func (r *BunRepository) Taken(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, name string) (bool, error) {
	return db.NewSelect().Model((*Account)(nil)).
		Where("application_id = ?", applicationID).
		Where("principal_id IS DISTINCT FROM ?", principalID).
		Where("lower(username) = lower(?) OR lower(email) = lower(?)", name, name).
		Exists(ctx)
}

// Provisioned keeps what the backplane itself did to an account and saw
// done: whose it is, and all three states at once, since what was wanted
// is what there is. Everything else a connector reports stays.
func (r *BunRepository) Provisioned(ctx context.Context, db bun.IDB, a *Account) error {
	a.DesiredState, a.ValidatedState = a.EffectiveState, a.EffectiveState
	a.IsActive = a.EffectiveState == StateActive
	if a.Attrs == nil {
		a.Attrs = map[string]any{}
	}
	_, err := db.NewInsert().Model(a).
		On("CONFLICT (application_id, username) DO UPDATE").
		Set("principal_id    = EXCLUDED.principal_id").
		Set("is_active       = EXCLUDED.is_active").
		Set("desired_state   = EXCLUDED.desired_state").
		Set("validated_state = EXCLUDED.validated_state").
		Set("effective_state = EXCLUDED.effective_state").
		Set("updated_at      = EXCLUDED.updated_at").
		Exec(ctx)
	return err
}
