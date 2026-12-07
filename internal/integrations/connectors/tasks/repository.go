// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// ListFilter narrows List. Connector is empty for every connector,
// TargetName for whatever the tasks were for.
//
// With EndedSince set, only tasks that ended at that moment or later
// are listed, in the order they ended.
type ListFilter struct {
	Connector  string
	TargetName string
	EndedSince time.Time
	Limit      int
}

// Repository is the persistence boundary for tasks and their results.
type Repository interface {
	// Insert keeps a new task. awaited are the instances a task for
	// every instance waits for: each gets a run.
	Insert(ctx context.Context, task *Task, awaited []string) error
	// Delete removes a task that never left, or ErrTaskNotFound.
	Delete(ctx context.Context, id uuid.UUID) error
	Get(ctx context.Context, id uuid.UUID) (*Task, error)
	// List returns tasks newest first.
	List(ctx context.Context, filter ListFilter) ([]*Task, error)
	// Results returns a task's results in the order they were received.
	Results(ctx context.Context, taskID uuid.UUID) ([]*Result, error)
	// Runs returns the runs of a task every instance was to answer, by instance.
	Runs(ctx context.Context, taskID uuid.UUID) ([]*Run, error)
	// MarkTaken records who took a task that is still only sent; for a
	// task every instance answers, that the instance has its run too.
	MarkTaken(ctx context.Context, task *Task, instance string, at time.Time) error
	// AddResult keeps a result; one already kept is left as it is. A
	// final result closes its task if the task is still open: the first
	// ending stands, whatever a second run of the same task says later.
	// For a task every instance answers it ends the instance's run, and
	// the task once Settle says so.
	AddResult(ctx context.Context, task *Task, result *Result) error
	// SettleOverdue ends the tasks every instance was to answer that
	// expired with somebody's answer still missing.
	SettleOverdue(ctx context.Context, now time.Time) error
}

// BunRepository is the production implementation backed by bun + Postgres.
type BunRepository struct {
	db *bun.DB
}

// NewBunRepository constructs a BunRepository bound to db.
func NewBunRepository(db *bun.DB) *BunRepository {
	return &BunRepository{db: db}
}

// Insert stores a new task and a run for each instance it waits for —
// all or nothing.
func (r *BunRepository) Insert(ctx context.Context, task *Task, awaited []string) error {
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(task).Exec(ctx); err != nil {
			return err
		}
		if len(awaited) == 0 {
			return nil
		}
		runs := make([]*Run, 0, len(awaited))
		for _, instance := range awaited {
			runs = append(runs, &Run{TaskID: task.ID, Instance: instance, Status: StatusSent})
		}
		_, err := tx.NewInsert().Model(&runs).Exec(ctx)
		return err
	})
}

// Delete removes the task with id.
func (r *BunRepository) Delete(ctx context.Context, id uuid.UUID) error {
	res, err := r.db.NewDelete().Model((*Task)(nil)).Where("id = ?", id).Exec(ctx)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrTaskNotFound
	}
	return nil
}

// Get returns the task with id or ErrTaskNotFound.
func (r *BunRepository) Get(ctx context.Context, id uuid.UUID) (*Task, error) {
	task := new(Task)
	if err := r.db.NewSelect().Model(task).Where("id = ?", id).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrTaskNotFound
		}
		return nil, err
	}
	return task, nil
}

// List returns tasks newest first, or by when they ended when the
// filter asks for the ended ones. Always a non-nil slice.
func (r *BunRepository) List(ctx context.Context, filter ListFilter) ([]*Task, error) {
	out := []*Task{}
	q := r.db.NewSelect().Model(&out).Limit(filter.Limit)
	if filter.EndedSince.IsZero() {
		q = q.Order("sent_at DESC", "id DESC")
	} else {
		q = q.Where("finished_at >= ?", filter.EndedSince).Order("finished_at ASC", "id ASC")
	}
	if filter.Connector != "" {
		q = q.Where("connector = ?", filter.Connector)
	}
	if filter.TargetName != "" {
		q = q.Where("target_name = ?", filter.TargetName)
	}
	if err := q.Scan(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// Results returns the task's results, oldest first. Always a non-nil slice.
func (r *BunRepository) Results(ctx context.Context, taskID uuid.UUID) ([]*Result, error) {
	out := []*Result{}
	err := r.db.NewSelect().Model(&out).
		Where("task_id = ?", taskID).
		Order("received_at ASC", "part ASC", "id ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Runs returns the task's runs by instance. Always a non-nil slice.
func (r *BunRepository) Runs(ctx context.Context, taskID uuid.UUID) ([]*Run, error) {
	return runsOf(ctx, r.db, taskID)
}

func runsOf(ctx context.Context, db bun.IDB, taskID uuid.UUID) ([]*Run, error) {
	out := []*Run{}
	if err := db.NewSelect().Model(&out).Where("task_id = ?", taskID).Order("instance ASC").Scan(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// MarkTaken stamps who took the task. A task already taken or ended is
// left as it is. An instance nobody waited for — it came up after the
// task was sent — gets a run all the same: it has the task.
func (r *BunRepository) MarkTaken(ctx context.Context, task *Task, instance string, at time.Time) error {
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.NewUpdate().Model((*Task)(nil)).
			Set("status = ?", StatusTaken).
			Set("instance = ?", instance).
			Set("taken_at = ?", at).
			Where("id = ?", task.ID).
			Where("status = ?", StatusSent).
			Exec(ctx)
		if err != nil || !task.EveryInstance {
			return err
		}
		_, err = tx.NewRaw(`
			INSERT INTO connector_task_runs (task_id, instance, status, taken_at) VALUES (?, ?, ?, ?)
			ON CONFLICT (task_id, instance) DO UPDATE
			SET status = EXCLUDED.status, taken_at = EXCLUDED.taken_at
			WHERE connector_task_runs.status = ?`,
			task.ID, instance, StatusTaken, at, StatusSent).Exec(ctx)
		return err
	})
}

// AddResult keeps the result and, if it is final, closes its open task
// — both or neither.
func (r *BunRepository) AddResult(ctx context.Context, task *Task, result *Result) error {
	return r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(result).On("CONFLICT (id) DO NOTHING").Exec(ctx); err != nil {
			return err
		}
		if !result.Final() {
			return nil
		}
		if task.EveryInstance {
			// The instance's first ending stands, as a task's does.
			_, err := tx.NewRaw(`
				INSERT INTO connector_task_runs (task_id, instance, status, error_code, error_message, finished_at)
				VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (task_id, instance) DO UPDATE
				SET status = EXCLUDED.status, error_code = EXCLUDED.error_code,
				    error_message = EXCLUDED.error_message, finished_at = EXCLUDED.finished_at
				WHERE connector_task_runs.status IN (?, ?)`,
				result.TaskID, result.Instance, result.Status, result.ErrorCode, result.ErrorMessage, result.ReceivedAt,
				StatusSent, StatusTaken).Exec(ctx)
			if err != nil {
				return err
			}
			return settle(ctx, tx, result.TaskID, result.ReceivedAt)
		}
		_, err := tx.NewUpdate().Model((*Task)(nil)).
			Set("status = ?", result.Status).
			Set("error_code = ?", result.ErrorCode).
			Set("error_message = ?", result.ErrorMessage).
			Set("finished_at = ?", result.ReceivedAt).
			Where("id = ?", result.TaskID).
			Where("status IN (?)", bun.List([]string{StatusSent, StatusTaken})).
			Exec(ctx)
		return err
	})
}

// SettleOverdue ends what expired half-answered: only a task somebody
// answered can end this way, so only those are looked at.
func (r *BunRepository) SettleOverdue(ctx context.Context, now time.Time) error {
	var ids []uuid.UUID
	err := r.db.NewSelect().Model((*Task)(nil)).
		Column("id").
		Where("every_instance").
		Where("status IN (?)", bun.List([]string{StatusSent, StatusTaken})).
		Where("expires_at <= ?", now).
		Where("EXISTS (SELECT 1 FROM connector_task_runs n WHERE n.task_id = ct.id AND n.status NOT IN (?))",
			bun.List([]string{StatusSent, StatusTaken})).
		Scan(ctx, &ids)
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			return settle(ctx, tx, id, now)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// settle ends the task if Settle says it has ended. The task's row is
// held meanwhile, so two answers at once do not both find it open.
func settle(ctx context.Context, tx bun.Tx, id uuid.UUID, now time.Time) error {
	task := new(Task)
	if err := tx.NewSelect().Model(task).Where("id = ?", id).For("UPDATE").Scan(ctx); err != nil {
		return err
	}
	runs, err := runsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	status, message, ended := Settle(task, runs, now)
	if !ended {
		return nil
	}
	code := ""
	if status != wire.StatusOK {
		code = status
	}
	_, err = tx.NewUpdate().Model((*Task)(nil)).
		Set("status = ?", status).
		Set("error_code = ?", code).
		Set("error_message = ?", message).
		Set("finished_at = ?", now).
		Where("id = ?", id).
		Exec(ctx)
	return err
}
