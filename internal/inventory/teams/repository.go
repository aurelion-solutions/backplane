// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"
)

// Repository is the persistence boundary for teams. Every method runs
// against the supplied bun.IDB so the caller controls the transaction.
type Repository interface {
	// List returns every team of the tenant, by name.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID) ([]*Team, error)
	// Get returns one team. Returns ErrNotFound when no row matches.
	Get(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*Team, error)
	// Save inserts the team or stores its new name. Returns ErrNameTaken.
	Save(ctx context.Context, db bun.IDB, t *Team) error
	// SetMembers puts these people in the team in place of those it had.
	// Returns ErrUnknownMember when one is not in the directory of the
	// team's tenant.
	SetMembers(ctx context.Context, db bun.IDB, t *Team) error
	// Delete removes the team.
	Delete(ctx context.Context, db bun.IDB, id uuid.UUID) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID) ([]*Team, error) {
	var rows []*Team
	err := db.NewSelect().Model(&rows).Where("tenant_id = ?", tenantID).OrderExpr("lower(name)").Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, fillMembers(ctx, db, rows)
}

func (r *repository) Get(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*Team, error) {
	t := new(Team)
	err := db.NewSelect().Model(t).Where("tenant_id = ?", tenantID).Where("id = ?", id).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return t, fillMembers(ctx, db, []*Team{t})
}

func fillMembers(ctx context.Context, db bun.IDB, teams []*Team) error {
	if len(teams) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]*Team, len(teams))
	ids := make([]uuid.UUID, 0, len(teams))
	for _, t := range teams {
		t.Members = []uuid.UUID{}
		byID[t.ID] = t
		ids = append(ids, t.ID)
	}
	var members []Member
	if err := db.NewSelect().Model(&members).Where("team_id IN (?)", bun.List(ids)).Order("user_id").Scan(ctx); err != nil {
		return err
	}
	for _, m := range members {
		byID[m.TeamID].Members = append(byID[m.TeamID].Members, m.UserID)
	}
	return nil
}

func (r *repository) Save(ctx context.Context, db bun.IDB, t *Team) error {
	_, err := db.NewInsert().
		Model(t).
		On("CONFLICT (id) DO UPDATE").
		Set("name = EXCLUDED.name").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	var pg pgdriver.Error
	if errors.As(err, &pg) && pg.Field('n') == "uq_teams_name" {
		return ErrNameTaken
	}
	return err
}

func (r *repository) SetMembers(ctx context.Context, db bun.IDB, t *Team) error {
	if _, err := db.NewDelete().Model((*Member)(nil)).Where("team_id = ?", t.ID).Exec(ctx); err != nil {
		return err
	}
	if len(t.Members) == 0 {
		return nil
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO team_members (team_id, user_id)
		SELECT ?, id FROM directory_users WHERE tenant_id = ? AND id IN (?)`,
		t.ID, t.TenantID, bun.List(t.Members))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && int(n) != len(t.Members) {
		return ErrUnknownMember
	}
	return err
}

func (r *repository) Delete(ctx context.Context, db bun.IDB, id uuid.UUID) error {
	_, err := db.NewDelete().Model((*Team)(nil)).Where("id = ?", id).Exec(ctx)
	return err
}
