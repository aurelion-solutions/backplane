// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"
)

// Repository is the persistence boundary for environments and systems.
// Every method runs against the supplied bun.IDB so the caller controls
// the transaction.
type Repository interface {
	// List returns every environment of the tenant, by name.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID) ([]*Environment, error)
	// Get returns one environment. Returns ErrNotFound when no row matches.
	Get(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*Environment, error)
	// Save inserts the environment or stores its new name. Returns ErrNameTaken.
	Save(ctx context.Context, db bun.IDB, e *Environment) error

	// SystemNamed returns the system of that name, its case aside, under
	// the spelling it has, or makes one.
	SystemNamed(ctx context.Context, db bun.IDB, tenantID uuid.UUID, name string) (*System, error)
	// RenameSystem stores a new name. Returns ErrSystemNotFound and
	// ErrSystemNameTaken.
	RenameSystem(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID, name string) (*System, error)
	// Stand puts the system in the environment. Returns ErrStandsAlready.
	Stand(ctx context.Context, db bun.IDB, environmentID, systemID uuid.UUID) error
	// Unstand takes the system out of the environment. Returns
	// ErrNotStanding and ErrSystemHasModules.
	Unstand(ctx context.Context, db bun.IDB, environmentID, systemID uuid.UUID) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID) ([]*Environment, error) {
	var rows []*Environment
	err := db.NewSelect().Model(&rows).Where("tenant_id = ?", tenantID).OrderExpr("lower(name)").Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, fillSystems(ctx, db, rows)
}

func (r *repository) Get(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*Environment, error) {
	e := new(Environment)
	err := db.NewSelect().Model(e).Where("tenant_id = ?", tenantID).Where("id = ?", id).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return e, fillSystems(ctx, db, []*Environment{e})
}

func fillSystems(ctx context.Context, db bun.IDB, environments []*Environment) error {
	if len(environments) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]*Environment, len(environments))
	ids := make([]uuid.UUID, 0, len(environments))
	for _, e := range environments {
		e.Systems = []System{}
		byID[e.ID] = e
		ids = append(ids, e.ID)
	}
	var rows []struct {
		EnvironmentID uuid.UUID
		ID            uuid.UUID
		Name          string
	}
	err := db.NewRaw(`
		SELECT es.environment_id, s.id, s.name
		FROM environment_systems es JOIN systems s ON s.id = es.system_id
		WHERE es.environment_id IN (?)
		ORDER BY lower(s.name)`, bun.List(ids)).Scan(ctx, &rows)
	if err != nil {
		return err
	}
	for _, row := range rows {
		e := byID[row.EnvironmentID]
		e.Systems = append(e.Systems, System{ID: row.ID, TenantID: e.TenantID, Name: row.Name})
	}
	return nil
}

func (r *repository) Save(ctx context.Context, db bun.IDB, e *Environment) error {
	_, err := db.NewInsert().
		Model(e).
		On("CONFLICT (id) DO UPDATE").
		Set("name = EXCLUDED.name").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	if breaks(err, "uq_environments_name") {
		return ErrNameTaken
	}
	return err
}

func (r *repository) SystemNamed(ctx context.Context, db bun.IDB, tenantID uuid.UUID, name string) (*System, error) {
	s := new(System)
	// The update changes nothing: it is there for the row to be returned.
	err := db.NewRaw(`
		INSERT INTO systems (id, tenant_id, name) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id, lower(name)) DO UPDATE SET name = systems.name
		RETURNING id, tenant_id, name`, uuid.New(), tenantID, name).Scan(ctx, s)
	return s, err
}

func (r *repository) RenameSystem(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID, name string) (*System, error) {
	s := &System{ID: id, TenantID: tenantID, Name: name}
	res, err := db.NewUpdate().Model(s).Column("name").WherePK().Where("tenant_id = ?", tenantID).Exec(ctx)
	if breaks(err, "uq_systems_name") {
		return nil, ErrSystemNameTaken
	}
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return nil, errors.Join(err, ErrSystemNotFound)
	}
	return s, nil
}

func (r *repository) Stand(ctx context.Context, db bun.IDB, environmentID, systemID uuid.UUID) error {
	_, err := db.NewInsert().Model(&standing{EnvironmentID: environmentID, SystemID: systemID}).Exec(ctx)
	if breaks(err, "environment_systems_pkey") {
		return ErrStandsAlready
	}
	return err
}

func (r *repository) Unstand(ctx context.Context, db bun.IDB, environmentID, systemID uuid.UUID) error {
	res, err := db.NewDelete().Model((*standing)(nil)).
		Where("environment_id = ?", environmentID).Where("system_id = ?", systemID).Exec(ctx)
	if breaks(err, "fk_applications_standing") {
		return ErrSystemHasModules
	}
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotStanding)
	}
	return nil
}

// breaks says whether err is a breach of the unique index or the
// constraint of that name.
func breaks(err error, index string) bool {
	var pg pgdriver.Error
	return errors.As(err, &pg) && pg.Field('n') == index
}
