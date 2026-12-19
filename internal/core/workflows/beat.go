// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/uptrace/bun"
)

const (
	beatEvery  = 5 * time.Second
	sweepEvery = 10 * time.Minute
)

// RunBeat beats until ctx ends. Any number of processes may.
func (s *Service) RunBeat(ctx context.Context) {
	t := time.NewTicker(beatEvery)
	defer t.Stop()
	for {
		if err := s.Beat(ctx); err != nil && ctx.Err() == nil {
			s.d.Log.Warn("workflows' beat missed", slog.Any("err", err))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Beat starts the runs whose schedule has come round, hands out again or
// fails the steps gone silent, gives up on those whose time is up, and
// tells what waits to be told.
func (s *Service) Beat(ctx context.Context) error {
	err := errors.Join(s.fireSchedules(ctx), s.sweepSilent(ctx), s.sweepOverdue(ctx), s.forget(ctx))
	s.tell(ctx)
	return err
}

func (s *Service) fireSchedules(ctx context.Context) error {
	var failed error
	for _, f := range s.d.Catalog.All() {
		if f.Definition == nil {
			continue
		}
		if t := f.Definition.schedule(); t != nil {
			failed = errors.Join(failed, s.fire(ctx, f.Definition, *t))
		}
	}
	return failed
}

// fire starts a run when the schedule's moment has come: one, however many
// moments were missed. A schedule seen for the first time starts nothing.
func (s *Service) fire(ctx context.Context, d *Definition, t Trigger) error {
	now := s.now()
	var due time.Time
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		last, first, taken, err := s.d.Repo.Fired(ctx, db, d.Name, now)
		if err != nil || first || taken {
			return err
		}
		next, err := nextAfter(t.Every, t.Cron, last)
		if err != nil || next.After(now) {
			return err
		}
		if err := s.d.Repo.SetFired(ctx, db, d.Name, now); err != nil {
			return err
		}
		due = next
		_, err = s.start(ctx, db, Start{Workflow: d.Name, Args: d.scheduledArgs(t, next), Trigger: BySchedule})
		return err
	})
	if !refused(err) {
		return err
	}
	s.d.Log.Warn("workflow not started on schedule", slog.String("workflow", d.Name), slog.Any("err", err))
	// The moment is past all the same: it is not tried again till the next.
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if due.IsZero() {
			return nil
		}
		return s.d.Repo.SetFired(ctx, db, d.Name, now)
	})
}

// refused tells what is wrong with the run asked for from what is wrong
// with the world: the first will not mend by itself.
func refused(err error) bool {
	for _, e := range []error{ErrBroken, ErrUnfit, ErrNotFound} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// sweepSilent takes the steps whose worker said nothing for a minute: one
// that may be repeated waits for a worker again; of one that may not,
// nobody knows whether it was done.
func (s *Service) sweepSilent(ctx context.Context) error {
	var silent []*StepRun
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		silent, err = s.d.Repo.Silent(ctx, db, s.now().Add(-silentAfter))
		return err
	})
	for _, step := range silent {
		err = errors.Join(err, s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
			if step.Repeatable {
				return s.d.Repo.Release(ctx, db, step.ID, step.Attempt)
			}
			return s.settle(ctx, db, step, step.Attempt, Outcome{Error: step.TakenBy + " fell silent: it is not known whether the step was done"})
		}))
		s.d.Log.Warn("step's worker fell silent", slog.String("step", step.Name), slog.String("run", step.RunID.String()), slog.String("worker", step.TakenBy), slog.Bool("again", step.Repeatable))
	}
	return unlessStale(err)
}

func (s *Service) sweepOverdue(ctx context.Context) error {
	var overdue []*StepRun
	var workers []*Worker
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		if overdue, err = s.d.Repo.Overdue(ctx, db, s.now()); err != nil || len(overdue) == 0 {
			return err
		}
		workers, err = s.d.Repo.Workers(ctx, db)
		return err
	})
	for _, step := range overdue {
		err = errors.Join(err, unlessStale(s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
			return s.settle(ctx, db, step, 0, Outcome{Error: s.whyOverdue(step, workers)})
		})))
	}
	return err
}

// unlessStale lets go a step that ended meanwhile.
func unlessStale(err error) error {
	if errors.Is(err, ErrStale) {
		return nil
	}
	return err
}

// forget lets go the runs long over, but for those to be kept, and the
// workers long unheard.
func (s *Service) forget(ctx context.Context) error {
	now := s.now()
	if last := s.swept.Load(); now.Sub(time.Unix(last, 0)) < sweepEvery {
		return nil
	}
	s.swept.Store(now.Unix())
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if err := s.d.Repo.ForgetRuns(ctx, db, now.Add(-runsKept)); err != nil {
			return err
		}
		return s.d.Repo.ForgetWorkers(ctx, db, now.Add(-workersKept))
	})
}
