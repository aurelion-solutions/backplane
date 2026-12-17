// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for incidents. Every method runs
// against the supplied bun.IDB so the caller controls the transaction.
// system tells the backplane's own incidents from each outside system's.
type Repository interface {
	// Graph returns a version of the stage graph, the latest for 0.
	// Returns ErrNotFound.
	Graph(ctx context.Context, db bun.IDB, tenantID uuid.UUID, version int) (*Graph, error)
	// SaveGraph keeps the graph as the next version, and sets it.
	SaveGraph(ctx context.Context, db bun.IDB, g *Graph) error

	// NextNumber gives out the number of an incident of the backplane's
	// own.
	NextNumber(ctx context.Context, db bun.IDB) (string, error)
	// Get returns one incident. Returns ErrNotFound.
	Get(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system, number string) (*Incident, error)
	// Lock returns one incident by id and holds off every other change of
	// it until the transaction ends. Returns ErrNotFound.
	Lock(ctx context.Context, db bun.IDB, id uuid.UUID) (*Incident, error)
	// List returns a page of incidents, the newest first, and how many
	// there are in all.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system string, f Filter) ([]*Incident, int, error)
	Tally(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system, product string) (Tally, error)
	// Insert keeps a new incident with its objects.
	Insert(ctx context.Context, db bun.IDB, i *Incident) error
	// Update stores everything of an incident but its objects.
	Update(ctx context.Context, db bun.IDB, i *Incident) error
	// SetObjects puts the incident's Objects in place of those kept.
	SetObjects(ctx context.Context, db bun.IDB, i *Incident) error

	AddMove(ctx context.Context, db bun.IDB, m Move) error
	AddEdits(ctx context.Context, db bun.IDB, edits []Edit) error
	History(ctx context.Context, db bun.IDB, id uuid.UUID) (History, error)

	// SyncedAt is when the last whole sync with the system began; zero
	// before the first.
	SyncedAt(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system string) (time.Time, error)
	SetSyncedAt(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system string, at time.Time) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) Graph(ctx context.Context, db bun.IDB, tenantID uuid.UUID, version int) (*Graph, error) {
	g := new(Graph)
	q := db.NewSelect().Model(g).Where("tenant_id = ?", tenantID).Order("version DESC").Limit(1)
	if version != 0 {
		q = q.Where("version = ?", version)
	}
	if err := q.Scan(ctx); errors.Is(err, sql.ErrNoRows) {
		return nil, fault(ErrNotFound, "there is no such version of the stages")
	} else if err != nil {
		return nil, err
	}
	return g, nil
}

func (r *repository) SaveGraph(ctx context.Context, db bun.IDB, g *Graph) error {
	// Two saves at once would both take the same next version.
	if _, err := db.ExecContext(ctx, "LOCK TABLE incident_graphs IN EXCLUSIVE MODE"); err != nil {
		return err
	}
	err := db.NewSelect().Model((*Graph)(nil)).ColumnExpr("coalesce(max(version), 0) + 1").
		Where("tenant_id = ?", g.TenantID).Scan(ctx, &g.Version)
	if err != nil {
		return err
	}
	_, err = db.NewInsert().Model(g).Exec(ctx)
	return err
}

func (r *repository) NextNumber(ctx context.Context, db bun.IDB) (string, error) {
	var n int64
	err := db.QueryRowContext(ctx, "SELECT nextval('incident_numbers')").Scan(&n)
	return fmt.Sprintf("INC-%d", n), err
}

// query selects incidents with the names of their people and teams: those
// of the backplane's own are the platform's, as they are called now.
func (r *repository) query(db bun.IDB, model any) *bun.SelectQuery {
	return db.NewSelect().Model(model).
		ExcludeColumn("team_name", "assignee_name").
		ColumnExpr("CASE WHEN i.system = ? THEN t.name ELSE i.team_name END AS team_name", own).
		ColumnExpr(`CASE WHEN i.system = ? THEN coalesce(nullif(du.display_name, ''), nullif(du.email, ''), du.username)
			ELSE i.assignee_name END AS assignee_name`, own).
		Join("LEFT JOIN teams AS t ON i.system = ? AND t.id::text = i.team_id", own).
		Join("LEFT JOIN directory_users AS du ON i.system = ? AND du.id::text = i.assignee_id", own)
}

func (r *repository) one(ctx context.Context, db bun.IDB, where func(*bun.SelectQuery) *bun.SelectQuery) (*Incident, error) {
	i := new(Incident)
	err := where(r.query(db, i)).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return i, r.fillObjects(ctx, db, []*Incident{i})
}

func (r *repository) Get(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system, number string) (*Incident, error) {
	i, err := r.one(ctx, db, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("i.tenant_id = ?", tenantID).Where("i.system = ?", system).Where("i.number = ?", number)
	})
	if errors.Is(err, ErrNotFound) {
		return nil, noIncident(number)
	}
	return i, err
}

func (r *repository) Lock(ctx context.Context, db bun.IDB, id uuid.UUID) (*Incident, error) {
	return r.one(ctx, db, func(q *bun.SelectQuery) *bun.SelectQuery {
		return q.Where("i.id = ?", id).For("UPDATE OF i")
	})
}

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system string, f Filter) ([]*Incident, int, error) {
	kept := func(q *bun.SelectQuery) *bun.SelectQuery {
		q = q.Where("i.tenant_id = ?", tenantID).Where("i.system = ?", system)
		if f.Product != "" {
			q = q.Where("i.product = ?", f.Product)
		}
		if f.Key != "" {
			q = q.Where("i.key = ?", f.Key)
		}
		if f.Under != "" {
			// Compared as text, not with LIKE: a key may hold _ and %.
			q = q.Where("starts_with(i.key, ?)", f.Under+":")
		}
		return q
	}
	total, err := kept(db.NewSelect().Model((*Incident)(nil))).Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	var rows []*Incident
	q := kept(r.query(db, &rows)).OrderExpr("i.seq DESC")
	if f.After != "" {
		q = q.Where(`i.seq < (SELECT a.seq FROM incidents a
			WHERE a.tenant_id = ? AND a.system = ? AND a.number = ?)`, tenantID, system, f.After)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, 0, err
	}
	return rows, total, r.fillObjects(ctx, db, rows)
}

func (r *repository) fillObjects(ctx context.Context, db bun.IDB, rows []*Incident) error {
	if len(rows) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]*Incident, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for _, i := range rows {
		byID[i.ID] = i
		ids = append(ids, i.ID)
	}
	var objects []Object
	err := db.NewSelect().Model(&objects).Where("incident_id IN (?)", bun.List(ids)).
		OrderExpr(`object COLLATE "C"`).Scan(ctx)
	for _, o := range objects {
		i := byID[o.IncidentID]
		i.Objects = append(i.Objects, o)
	}
	return err
}

func (r *repository) Tally(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system, product string) (t Tally, err error) {
	q := db.NewSelect().Model((*Incident)(nil)).
		ColumnExpr("count(*), count(*) FILTER (WHERE assignee_id IS NULL)").
		Where("tenant_id = ?", tenantID).Where("system = ?", system).Where("NOT closed")
	if product != "" {
		q = q.Where("product = ?", product)
	}
	err = q.Scan(ctx, &t.Open, &t.Unassigned)
	return t, err
}

func (r *repository) Insert(ctx context.Context, db bun.IDB, i *Incident) error {
	if _, err := db.NewInsert().Model(i).Exec(ctx); err != nil {
		return err
	}
	return r.insertObjects(ctx, db, i)
}

func (r *repository) Update(ctx context.Context, db bun.IDB, i *Incident) error {
	_, err := db.NewUpdate().Model(i).ExcludeColumn("tenant_id", "system", "product", "key", "graph").WherePK().Exec(ctx)
	return err
}

func (r *repository) SetObjects(ctx context.Context, db bun.IDB, i *Incident) error {
	if _, err := db.NewDelete().Model((*Object)(nil)).Where("incident_id = ?", i.ID).Exec(ctx); err != nil {
		return err
	}
	return r.insertObjects(ctx, db, i)
}

func (r *repository) insertObjects(ctx context.Context, db bun.IDB, i *Incident) error {
	if len(i.Objects) == 0 {
		return nil
	}
	for n := range i.Objects {
		i.Objects[n].IncidentID = i.ID
	}
	_, err := db.NewInsert().Model(&i.Objects).Exec(ctx)
	return err
}

func (r *repository) AddMove(ctx context.Context, db bun.IDB, m Move) error {
	_, err := db.NewInsert().Model(&m).Exec(ctx)
	return err
}

func (r *repository) AddEdits(ctx context.Context, db bun.IDB, edits []Edit) error {
	if len(edits) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&edits).Exec(ctx)
	return err
}

func (r *repository) History(ctx context.Context, db bun.IDB, id uuid.UUID) (History, error) {
	h := History{Moves: []Move{}, Edits: []Edit{}}
	if err := db.NewSelect().Model(&h.Moves).Where("incident_id = ?", id).OrderExpr("id").Scan(ctx); err != nil {
		return h, err
	}
	return h, db.NewSelect().Model(&h.Edits).Where("incident_id = ?", id).OrderExpr("id").Scan(ctx)
}

func (r *repository) SyncedAt(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system string) (at time.Time, err error) {
	err = db.QueryRowContext(ctx, "SELECT synced_at FROM incident_syncs WHERE tenant_id = ? AND system = ?", tenantID, system).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return at, err
}

func (r *repository) SetSyncedAt(ctx context.Context, db bun.IDB, tenantID uuid.UUID, system string, at time.Time) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO incident_syncs (tenant_id, system, synced_at) VALUES (?, ?, ?)
		ON CONFLICT (tenant_id, system) DO UPDATE SET synced_at = EXCLUDED.synced_at`, tenantID, system, at)
	return err
}
