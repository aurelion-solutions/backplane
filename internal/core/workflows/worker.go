// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
)

const (
	// askEvery is how often a worker with nothing to do asks for work.
	askEvery = time.Second
	// drainFor is how long the steps under way may take once the worker is
	// told to stop.
	drainFor = time.Minute
)

// Executor is the platform's own worker: it carries out the backplane's
// actions.
type Executor struct {
	Service *Service
	Actions *registry.Registry
	// Secrets are the settings' own, by name.
	Secrets map[string]string
	Name    string
	Labels  []string
	// Slots is how many steps it carries out at once.
	Slots int
	Log   *slog.Logger
}

// Run takes steps and carries them out until ctx ends; the steps under way
// are then given a minute to finish.
func (x *Executor) Run(ctx context.Context) error {
	if err := x.Service.DeclareOwn(ctx, x.Actions); err != nil {
		return fmt.Errorf("workflows: declare actions: %w", err)
	}
	here := Worker{Owner: Own, Name: x.Name, Labels: x.Labels, StartedAt: x.Service.now()}
	if err := x.Service.Here(ctx, here); err != nil {
		return err
	}
	work, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	var slots sync.WaitGroup
	for range max(x.Slots, 1) {
		slots.Go(func() { x.slot(ctx, work) })
	}
	go every(ctx, HeardEvery, func() {
		if err := x.Service.Here(ctx, here); err != nil {
			x.Log.Warn("could not say it is here", slog.Any("err", err))
		}
	})
	<-ctx.Done()
	done := make(chan struct{})
	go func() { slots.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(drainFor):
		x.Log.Warn("steps under way were left: each is handed out again, or fails, in a minute")
	}
	return nil
}

func every(ctx context.Context, d time.Duration, fn func()) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fn()
		}
	}
}

func (x *Executor) slot(ctx, work context.Context) {
	for ctx.Err() == nil {
		step, err := x.Service.Claim(ctx, Own, x.Name, x.Labels)
		if err != nil && ctx.Err() == nil {
			x.Log.Warn("no step claimed", slog.Any("err", err))
		}
		if step != nil {
			x.carryOut(work, step)
			continue
		}
		select {
		case <-ctx.Done():
		case <-time.After(askEvery):
		}
	}
}

func (x *Executor) carryOut(work context.Context, step *StepRun) {
	log := x.Log.With(slog.String("run", step.RunID.String()), slog.String("step", step.Name), slog.String("action", step.Action))
	ctx, cancel := context.WithDeadline(work, *step.Deadline)
	defer cancel()
	go every(ctx, HeardEvery, func() {
		if errors.Is(x.Service.Heard(ctx, Own, step.ID, step.Attempt), ErrStale) {
			cancel()
		}
	})
	err := x.do(ctx, step)
	if err == nil {
		log.Info("step done")
		x.Service.tell(work)
		return
	}
	if errors.Is(err, ErrStale) {
		log.Info("step is over without it")
		return
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = errors.New("it was not done in its time")
	}
	log.Warn("step failed", slog.Any("err", err))
	if err := x.Service.Done(work, Own, step.ID, step.Attempt, Outcome{Error: err.Error()}); unlessStale(err) != nil {
		log.Error("its failure is not kept", slog.Any("err", err))
	}
}

// do carries a step out: what the action writes and its answer are kept in
// one transaction, unless the action runs outside one.
func (x *Executor) do(ctx context.Context, step *StepRun) error {
	engine, action := split(step.Action)
	entry, err := x.Actions.Get(engine, action)
	if err != nil {
		return fmt.Errorf("this worker has no action %s", step.Action)
	}
	args, hide := step.Args, func(v any) any { return v }
	if entry.Secrets {
		if args, hide, err = fillSecrets(step.Args, x.Secrets); err != nil {
			return err
		}
	}
	run := func(ctx context.Context, tx bun.IDB) (out map[string]any, err error) {
		defer func() {
			if p := recover(); p != nil {
				x.Log.Error("action panicked", slog.String("action", step.Action), slog.Any("panic", p))
				err = fmt.Errorf("%s broke down", step.Action)
			}
		}()
		out, err = x.Actions.Dispatch(engine, action, args, registry.ActionContext{
			Ctx: ctx, Tx: tx, Log: x.Log, Events: x.Service.d.Sink,
			RunID: step.RunID, StepID: step.ID, Attempt: step.Attempt, WorkerID: x.Name,
		})
		if err != nil {
			return nil, errors.New(hide(err.Error()).(string))
		}
		out, _ = hide(out).(map[string]any)
		return out, nil
	}
	if entry.NoTx {
		out, err := run(ctx, nil)
		if err != nil {
			return err
		}
		return x.Service.d.InTx(context.WithoutCancel(ctx), func(ctx context.Context, db bun.IDB) error {
			return x.Service.settle(ctx, db, step, step.Attempt, Outcome{OK: true, Result: out})
		})
	}
	return x.Service.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		out, err := run(ctx, db)
		if err != nil {
			return err
		}
		return x.Service.settle(ctx, db, step, step.Attempt, Outcome{OK: true, Result: out})
	})
}

// split cuts an action's full name into its engine and its own name.
func split(full string) (engine, action string) {
	for i := len(full) - 1; i >= 0; i-- {
		if full[i] == '.' {
			return full[:i], full[i+1:]
		}
	}
	return "", full
}
