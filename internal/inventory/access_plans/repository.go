// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plans

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Filter narrows List. Zero values narrow nothing.
type Filter struct {
	PrincipalID *uuid.UUID
	Status      string
	Limit       int
	Offset      int
}

// Repository is the persistence boundary of plans. A plan is always read
// with its items, in order.
type Repository interface {
	Insert(ctx context.Context, db bun.IDB, p *Plan) error
	Get(ctx context.Context, db bun.IDB, id uuid.UUID) (*Plan, error)
	ByCause(ctx context.Context, db bun.IDB, cause string) (*Plan, error)
	List(ctx context.Context, db bun.IDB, f Filter) ([]*Plan, int, error)
	// Due are the ready or failed plans with an item that waited for its
	// day, whose day has come, and that failed fewer than failures times.
	Due(ctx context.Context, db bun.IDB, now time.Time, failures int) ([]uuid.UUID, error)
	// Supersede closes the principal's plans that are not done.
	Supersede(ctx context.Context, db bun.IDB, principalID uuid.UUID, now time.Time) error
	Save(ctx context.Context, db bun.IDB, p *Plan) error
	SaveItem(ctx context.Context, db bun.IDB, i *Item) error
	// Promised says whether an open plan makes an account of this name
	// there for somebody else.
	Promised(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, username string) (bool, error)
	// Begun says whether a plan of the principal, this one or an earlier
	// one, has asked the connector to make an account of this name there.
	Begun(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, username string) (bool, error)
}

// BunRepository is the Postgres implementation.
type BunRepository struct{}

// NewRepository constructs a BunRepository.
func NewRepository() BunRepository { return BunRepository{} }

func withItems(q *bun.SelectQuery) *bun.SelectQuery {
	return q.Relation("Items", func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.ColumnExpr("api.*").
			ColumnExpr("app.code AS application, app.name AS application_name").
			Join("JOIN applications AS app ON app.id = api.application_id").
			Order("api.place")
	})
}

func (BunRepository) Insert(ctx context.Context, db bun.IDB, p *Plan) error {
	if _, err := db.NewInsert().Model(p).Exec(ctx); err != nil {
		return err
	}
	if len(p.Items) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&p.Items).Exec(ctx)
	return err
}

func one(ctx context.Context, q *bun.SelectQuery, p *Plan) (*Plan, error) {
	err := withItems(q).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (BunRepository) Get(ctx context.Context, db bun.IDB, id uuid.UUID) (*Plan, error) {
	p := new(Plan)
	return one(ctx, db.NewSelect().Model(p).Where("ap.id = ?", id), p)
}

func (BunRepository) ByCause(ctx context.Context, db bun.IDB, cause string) (*Plan, error) {
	p := new(Plan)
	return one(ctx, db.NewSelect().Model(p).Where("ap.cause = ?", cause), p)
}

func (BunRepository) List(ctx context.Context, db bun.IDB, f Filter) ([]*Plan, int, error) {
	out := []*Plan{}
	q := withItems(db.NewSelect().Model(&out)).Order("ap.created_at DESC", "ap.id DESC").Limit(f.Limit).Offset(f.Offset)
	if f.PrincipalID != nil {
		q = q.Where("ap.principal_id = ?", *f.PrincipalID)
	}
	if f.Status != "" {
		q = q.Where("ap.status = ?", f.Status)
	}
	total, err := q.ScanAndCount(ctx)
	return out, total, err
}

func (BunRepository) Due(ctx context.Context, db bun.IDB, now time.Time, failures int) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := db.NewSelect().Model((*Plan)(nil)).Column("ap.id").
		Where("ap.status IN (?)", bun.List([]string{PlanReady, PlanFailed})).
		Where(`EXISTS (SELECT 1 FROM access_plan_items i WHERE i.plan_id = ap.id
			AND i.status IN (?) AND i.not_before <= ? AND i.failures < ?)`,
			bun.List([]string{ItemPlanned, ItemDoing, ItemFailed}), now, failures).
		Order("ap.created_at").Scan(ctx, &ids)
	return ids, err
}

func (BunRepository) Supersede(ctx context.Context, db bun.IDB, principalID uuid.UUID, now time.Time) error {
	_, err := db.NewUpdate().Model((*Plan)(nil)).
		Set("status = ?", PlanSuperseded).Set("updated_at = ?", now).
		Where("principal_id = ?", principalID).
		Where("status IN (?)", bun.List([]string{PlanWaiting, PlanReady, PlanFailed})).Exec(ctx)
	return err
}

func (BunRepository) Save(ctx context.Context, db bun.IDB, p *Plan) error {
	_, err := db.NewUpdate().Model(p).Column("status", "approved_by", "approved_at", "updated_at").WherePK().Exec(ctx)
	return err
}

func (BunRepository) SaveItem(ctx context.Context, db bun.IDB, i *Item) error {
	_, err := db.NewUpdate().Model(i).Column("status", "note", "asked", "failures", "updated_at").WherePK().Exec(ctx)
	return err
}

func (BunRepository) Promised(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, username string) (bool, error) {
	return db.NewSelect().TableExpr("access_plan_items AS i").
		Join("JOIN access_plans AS p ON p.id = i.plan_id").
		Where("i.application_id = ?", applicationID).
		Where("i.operation = ?", OpCreate).
		Where("lower(i.username) = lower(?)", username).
		Where("i.status IN (?)", bun.List([]string{ItemPlanned, ItemDoing, ItemFailed})).
		Where("p.principal_id <> ?", principalID).
		Where("p.status <> ?", PlanSuperseded).Exists(ctx)
}

func (BunRepository) Begun(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, username string) (bool, error) {
	return db.NewSelect().TableExpr("access_plan_items AS i").
		Join("JOIN access_plans AS p ON p.id = i.plan_id").
		Where("i.application_id = ?", applicationID).
		Where("i.operation = ?", OpCreate).
		Where("i.username = ?", username).
		Where("i.asked").
		Where("p.principal_id = ?", principalID).Exists(ctx)
}
