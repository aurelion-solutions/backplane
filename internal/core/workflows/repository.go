// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

// Ended is how a step ended.
type Ended struct {
	Status string
	Result map[string]any
	Error  string
	At     time.Time
}

// RunFilter narrows Runs, the newest first. The zero value is every run.
type RunFilter struct {
	Workflows []string
	Product   string
	Statuses  []string
	// Arg keeps the runs given one of Values in this arg.
	Arg    string
	Values []string
	// Newest keeps the newest run of each value of Arg — or, with no Arg,
	// of each workflow.
	Newest bool
	// Before ends the page before this run.
	Before *uuid.UUID
	Limit  int
}

// StepFilter narrows Steps across runs.
type StepFilter struct {
	Product string
	Owner   string
	TakenBy string
	Waiting bool
	Limit   int
}

// Repository is where workflows' runs are kept. Every change of a status
// says what the status must have been, and says whether it was.
type Repository interface {
	Actions(ctx context.Context, db bun.IDB) ([]*Action, error)
	// SaveActions puts an owner's actions in place of those it had.
	SaveActions(ctx context.Context, db bun.IDB, owner string, actions []*Action) error

	// InsertRun is false when the cause has started a run of the workflow.
	InsertRun(ctx context.Context, db bun.IDB, r *Run) (bool, error)
	Run(ctx context.Context, db bun.IDB, id uuid.UUID) (*Run, error)
	RunOfCause(ctx context.Context, db bun.IDB, workflow, cause string) (*Run, error)
	// LockRun is Run, held until the transaction ends.
	LockRun(ctx context.Context, db bun.IDB, id uuid.UUID) (*Run, error)
	SetRun(ctx context.Context, db bun.IDB, id uuid.UUID, status, why string, finished *time.Time) error
	// Runs come without their definitions.
	Runs(ctx context.Context, db bun.IDB, f RunFilter) ([]*Run, error)
	CountRuns(ctx context.Context, db bun.IDB, f RunFilter) (int, error)
	ForgetRuns(ctx context.Context, db bun.IDB, before time.Time) error

	InsertStep(ctx context.Context, db bun.IDB, s *StepRun) error
	Step(ctx context.Context, db bun.IDB, id uuid.UUID) (*StepRun, error)
	StepsOfRun(ctx context.Context, db bun.IDB, run uuid.UUID) ([]*StepRun, error)
	Steps(ctx context.Context, db bun.IDB, f StepFilter) ([]*StepRun, int, error)
	// EndStep ends an open step; false when it is not, or when attempt is
	// not zero and not the one under way.
	EndStep(ctx context.Context, db bun.IDB, id uuid.UUID, attempt int, e Ended) (bool, error)
	// Claim hands out the oldest step of the owner a worker with these
	// labels may take; nil when there is none.
	Claim(ctx context.Context, db bun.IDB, owner, worker string, labels []string, now time.Time) (*StepRun, error)
	// Heard notes that a step is still being done; false when it is not the
	// owner's attempt under way.
	Heard(ctx context.Context, db bun.IDB, id uuid.UUID, owner string, attempt int, now time.Time) (bool, error)
	// Release puts a step back among those waiting for a worker.
	Release(ctx context.Context, db bun.IDB, id uuid.UUID, attempt int) error
	// Silent are the steps taken and not heard of since.
	Silent(ctx context.Context, db bun.IDB, since time.Time) ([]*StepRun, error)
	// Overdue are the open steps whose deadline has passed.
	Overdue(ctx context.Context, db bun.IDB, now time.Time) ([]*StepRun, error)
	WaitingFor(ctx context.Context, db bun.IDB, event string) ([]*StepRun, error)

	// Fired locks when a workflow's schedule last came round; first when it
	// is seen now, and taken when another process holds it.
	Fired(ctx context.Context, db bun.IDB, workflow string, now time.Time) (last time.Time, first, taken bool, err error)
	SetFired(ctx context.Context, db bun.IDB, workflow string, at time.Time) error

	AddTold(ctx context.Context, db bun.IDB, t *Told) error
	// Untold locks the oldest events still to be told.
	Untold(ctx context.Context, db bun.IDB, limit int) ([]*Told, error)
	DeleteTold(ctx context.Context, db bun.IDB, id uuid.UUID) error

	HeardWorker(ctx context.Context, db bun.IDB, w *Worker) error
	Workers(ctx context.Context, db bun.IDB) ([]*Worker, error)
	ForgetWorkers(ctx context.Context, db bun.IDB, before time.Time) error
}

type repository struct{}

// NewRepository keeps the runs in Postgres.
func NewRepository() Repository { return repository{} }

func (repository) Actions(ctx context.Context, db bun.IDB) (rows []*Action, err error) {
	err = db.NewSelect().Model(&rows).Order("name").Scan(ctx)
	return rows, err
}

func (repository) SaveActions(ctx context.Context, db bun.IDB, owner string, actions []*Action) error {
	// Two workers of an owner may say it at once: one after the other.
	if _, err := db.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext(?))", "workflow_actions:"+owner); err != nil {
		return err
	}
	if _, err := db.NewDelete().Model((*Action)(nil)).Where("owner = ?", owner).Exec(ctx); err != nil {
		return err
	}
	if len(actions) == 0 {
		return nil
	}
	_, err := db.NewInsert().Model(&actions).Exec(ctx)
	return err
}

func changed(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (repository) InsertRun(ctx context.Context, db bun.IDB, r *Run) (bool, error) {
	return changed(db.NewInsert().Model(r).On("CONFLICT (workflow, cause) WHERE cause IS NOT NULL DO NOTHING").Exec(ctx))
}

func one[T any](row *T, err error) (*T, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return row, nil
}

func (repository) Run(ctx context.Context, db bun.IDB, id uuid.UUID) (*Run, error) {
	r := new(Run)
	return one(r, db.NewSelect().Model(r).Where("id = ?", id).Scan(ctx))
}

func (repository) RunOfCause(ctx context.Context, db bun.IDB, workflow, cause string) (*Run, error) {
	r := new(Run)
	return one(r, db.NewSelect().Model(r).Where("workflow = ? AND cause = ?", workflow, cause).Scan(ctx))
}

func (repository) LockRun(ctx context.Context, db bun.IDB, id uuid.UUID) (*Run, error) {
	r := new(Run)
	return one(r, db.NewSelect().Model(r).Where("id = ?", id).For("UPDATE").Scan(ctx))
}

func (repository) SetRun(ctx context.Context, db bun.IDB, id uuid.UUID, status, why string, finished *time.Time) error {
	_, err := db.NewUpdate().Model((*Run)(nil)).
		Set("status = ?", status).Set("error = ?", why).Set("finished_at = ?", finished).
		Where("id = ?", id).Exec(ctx)
	return err
}

func (f RunFilter) on(q *bun.SelectQuery) *bun.SelectQuery {
	if len(f.Workflows) > 0 {
		q = q.Where("wr.workflow IN (?)", bun.List(f.Workflows))
	}
	if f.Product != "" {
		q = q.Where("? = ANY(wr.products)", f.Product)
	}
	if len(f.Statuses) > 0 {
		q = q.Where("wr.status IN (?)", bun.List(f.Statuses))
	}
	if f.Arg != "" {
		q = q.Where("wr.args->>? IN (?)", f.Arg, bun.List(append([]string{""}, f.Values...)))
	}
	return q
}

func (repository) Runs(ctx context.Context, db bun.IDB, f RunFilter) (rows []*Run, err error) {
	q := f.on(db.NewSelect().Model(&rows).ExcludeColumn("definition"))
	if f.Before != nil {
		q = q.Where("(wr.created_at, wr.id) < (SELECT created_at, id FROM workflow_runs WHERE id = ?)", *f.Before)
	}
	switch {
	case f.Newest && f.Arg != "":
		q = q.DistinctOn("wr.args->>?", f.Arg).OrderExpr("wr.args->>?, wr.created_at DESC, wr.id DESC", f.Arg)
	case f.Newest:
		q = q.DistinctOn("wr.workflow").OrderExpr("wr.workflow, wr.created_at DESC, wr.id DESC")
	default:
		q = q.OrderExpr("wr.created_at DESC, wr.id DESC")
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	return rows, q.Scan(ctx)
}

func (repository) CountRuns(ctx context.Context, db bun.IDB, f RunFilter) (int, error) {
	return f.on(db.NewSelect().Model((*Run)(nil))).Count(ctx)
}

// ForgetRuns clears away the runs over before then, but for those whose
// workflow, as it was when they started, says they are kept.
func (repository) ForgetRuns(ctx context.Context, db bun.IDB, before time.Time) error {
	_, err := db.NewDelete().Model((*Run)(nil)).Where("finished_at < ?", before).
		Where("definition->'keep_runs' IS DISTINCT FROM 'true'::jsonb").Exec(ctx)
	return err
}

func (repository) InsertStep(ctx context.Context, db bun.IDB, s *StepRun) error {
	_, err := db.NewInsert().Model(s).Exec(ctx)
	return err
}

func (repository) Step(ctx context.Context, db bun.IDB, id uuid.UUID) (*StepRun, error) {
	s := new(StepRun)
	return one(s, db.NewSelect().Model(s).Where("id = ?", id).Scan(ctx))
}

func (repository) StepsOfRun(ctx context.Context, db bun.IDB, run uuid.UUID) (rows []*StepRun, err error) {
	err = db.NewSelect().Model(&rows).Where("run_id = ?", run).Order("place").Scan(ctx)
	return rows, err
}

func (repository) Steps(ctx context.Context, db bun.IDB, f StepFilter) (rows []*StepRun, total int, err error) {
	q := db.NewSelect().Model(&rows).ColumnExpr("ws.*, wr.workflow").
		Join("JOIN workflow_runs AS wr ON wr.id = ws.run_id")
	if f.Product != "" {
		q = q.Where("? = ANY(wr.products)", f.Product)
	}
	if f.Owner != "" {
		q = q.Where("ws.owner = ?", f.Owner)
	}
	if f.TakenBy != "" {
		// Those under way first, then the newest.
		q = q.Where("ws.taken_by = ?", f.TakenBy).OrderExpr("ws.status = 'running' DESC, ws.taken_at DESC, ws.id")
	}
	if f.Waiting {
		q = q.Where("ws.status = ?", StepWaiting).OrderExpr("ws.deadline, ws.id")
	}
	total, err = q.Limit(f.Limit).ScanAndCount(ctx)
	return rows, total, err
}

func (repository) EndStep(ctx context.Context, db bun.IDB, id uuid.UUID, attempt int, e Ended) (bool, error) {
	// The result is written with the model, so it goes as jsonb.
	row := &StepRun{ID: id, Status: e.Status, Result: e.Result, Error: e.Error, FinishedAt: &e.At}
	q := db.NewUpdate().Model(row).Column("status", "result", "error", "finished_at").
		WherePK().Where("status IN (?)", bun.List([]string{StepRunning, StepWaiting}))
	if attempt != 0 {
		q = q.Where("attempt = ? AND taken_by <> ''", attempt)
	}
	return changed(q.Exec(ctx))
}

func (repository) Claim(ctx context.Context, db bun.IDB, owner, worker string, labels []string, now time.Time) (*StepRun, error) {
	s := new(StepRun)
	err := db.NewRaw(`
		UPDATE workflow_steps SET taken_by = ?, taken_at = ?, heard_at = ?, attempt = attempt + 1
		WHERE id = (
			SELECT id FROM workflow_steps
			WHERE status = 'running' AND taken_by = '' AND owner = ? AND deadline > ?
			  AND (label = '' OR label = ANY(?))
			ORDER BY started_at, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING *`, worker, now, now, owner, now, pgdialect.Array(append([]string{}, labels...))).Scan(ctx, s)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (repository) Heard(ctx context.Context, db bun.IDB, id uuid.UUID, owner string, attempt int, now time.Time) (bool, error) {
	return changed(db.NewUpdate().Model((*StepRun)(nil)).Set("heard_at = ?", now).
		Where("id = ? AND owner = ? AND attempt = ? AND status = 'running' AND taken_by <> ''", id, owner, attempt).Exec(ctx))
}

func (repository) Release(ctx context.Context, db bun.IDB, id uuid.UUID, attempt int) error {
	_, err := db.NewUpdate().Model((*StepRun)(nil)).Set("taken_by = ''").Set("taken_at = NULL").Set("heard_at = NULL").
		Where("id = ? AND attempt = ? AND status = 'running'", id, attempt).Exec(ctx)
	return err
}

func (repository) Silent(ctx context.Context, db bun.IDB, since time.Time) (rows []*StepRun, err error) {
	err = db.NewSelect().Model(&rows).Where("status = 'running' AND taken_by <> '' AND heard_at < ?", since).Limit(sweepAtOnce).Scan(ctx)
	return rows, err
}

func (repository) Overdue(ctx context.Context, db bun.IDB, now time.Time) (rows []*StepRun, err error) {
	err = db.NewSelect().Model(&rows).Where("status IN ('running', 'waiting') AND deadline <= ?", now).Order("deadline").Limit(sweepAtOnce).Scan(ctx)
	return rows, err
}

func (repository) WaitingFor(ctx context.Context, db bun.IDB, event string) (rows []*StepRun, err error) {
	err = db.NewSelect().Model(&rows).Where("status = 'waiting' AND event = ?", event).Order("started_at").Scan(ctx)
	return rows, err
}

func (repository) Fired(ctx context.Context, db bun.IDB, workflow string, now time.Time) (time.Time, bool, bool, error) {
	f := &Fire{Workflow: workflow, At: now}
	first, err := changed(db.NewInsert().Model(f).On("CONFLICT (workflow) DO NOTHING").Exec(ctx))
	if err != nil || first {
		return now, first, false, err
	}
	err = db.NewSelect().Model(f).WherePK().For("UPDATE SKIP LOCKED").Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return now, false, true, nil
	}
	return f.At, false, false, err
}

func (repository) SetFired(ctx context.Context, db bun.IDB, workflow string, at time.Time) error {
	_, err := db.NewUpdate().Model(&Fire{Workflow: workflow, At: at}).WherePK().Exec(ctx)
	return err
}

func (repository) AddTold(ctx context.Context, db bun.IDB, t *Told) error {
	_, err := db.NewInsert().Model(t).Exec(ctx)
	return err
}

func (repository) Untold(ctx context.Context, db bun.IDB, limit int) (rows []*Told, err error) {
	err = db.NewSelect().Model(&rows).Order("at", "id").Limit(limit).For("UPDATE SKIP LOCKED").Scan(ctx)
	return rows, err
}

func (repository) DeleteTold(ctx context.Context, db bun.IDB, id uuid.UUID) error {
	_, err := db.NewDelete().Model((*Told)(nil)).Where("id = ?", id).Exec(ctx)
	return err
}

func (repository) HeardWorker(ctx context.Context, db bun.IDB, w *Worker) error {
	_, err := db.NewInsert().Model(w).On("CONFLICT (owner, name) DO UPDATE").
		Set("labels = EXCLUDED.labels").Set("started_at = EXCLUDED.started_at").Set("seen_at = EXCLUDED.seen_at").Exec(ctx)
	return err
}

func (repository) Workers(ctx context.Context, db bun.IDB) (rows []*Worker, err error) {
	err = db.NewSelect().Model(&rows).Order("owner", "name").Scan(ctx)
	return rows, err
}

func (repository) ForgetWorkers(ctx context.Context, db bun.IDB, before time.Time) error {
	_, err := db.NewDelete().Model((*Worker)(nil)).Where("seen_at < ?", before).Exec(ctx)
	return err
}
