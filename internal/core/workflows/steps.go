// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
)

const maxWorkerName = 200

var actionRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// argRe is the name of an arg an action opens; maxOpens how many it may.
var argRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

const maxOpens = 8

// Outcome is what a worker answers: what the action answered, or why it
// could not.
type Outcome struct {
	OK     bool
	Result map[string]any
	Error  string
}

// DeclareOwn keeps the platform worker's actions as those there are.
func (s *Service) DeclareOwn(ctx context.Context, reg *registry.Registry) error {
	now := s.d.Now()
	rows := []*Action{}
	for _, e := range reg.All() {
		rows = append(rows, &Action{
			Name: e.Engine + "." + e.Action, Owner: Own, ArgsSchema: e.ArgsSchema, ResultSchema: e.ResultSchema,
			Repeatable: e.Repeatable, Secrets: e.Secrets, DeclaredAt: now,
		})
	}
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.SaveActions(ctx, db, Own, rows) })
}

// Declare keeps a product's actions in place of those it had. Their names
// begin with the product's.
func (s *Service) Declare(ctx context.Context, product string, actions []*Action) error {
	if product == "" || product == Own {
		return fmt.Errorf("%w: only a product declares actions", ErrForbidden)
	}
	seen := map[string]bool{}
	for _, a := range actions {
		switch {
		case !actionRe.MatchString(a.Name):
			return fmt.Errorf("%w: %q is no action's name", ErrUnfit, a.Name)
		case !strings.HasPrefix(a.Name, product+"."):
			return fmt.Errorf("%w: %s does not begin with %q", ErrForbidden, a.Name, product+".")
		case seen[a.Name]:
			return fmt.Errorf("%w: %s is named twice", ErrUnfit, a.Name)
		}
		seen[a.Name] = true
		for _, schema := range []map[string]any{a.ArgsSchema, a.ResultSchema} {
			if schema == nil {
				continue
			}
			if _, err := compile(schema); err != nil {
				return fmt.Errorf("%w: %s: no JSON Schema: %w", ErrUnfit, a.Name, err)
			}
		}
		if len(a.Opens) > maxOpens {
			return fmt.Errorf("%w: %s opens at most %d args", ErrUnfit, a.Name, maxOpens)
		}
		named := map[string]bool{}
		for _, arg := range a.Opens {
			if !argRe.MatchString(arg) || named[arg] {
				return fmt.Errorf("%w: %s: %q is no arg to open, or is named twice", ErrUnfit, a.Name, arg)
			}
			named[arg] = true
		}
		if a.Opens == nil {
			a.Opens = []string{}
		}
		// Secrets of the settings never leave the backplane.
		a.Owner, a.Secrets, a.DeclaredAt = product, false, s.d.Now()
	}
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		return s.d.Repo.SaveActions(ctx, db, product, actions)
	})
}

// Here notes that a worker is there.
func (s *Service) Here(ctx context.Context, w Worker) error {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" || len(w.Name) > maxWorkerName {
		return fmt.Errorf("%w: a worker's name is 1 to %d characters", ErrUnfit, maxWorkerName)
	}
	for _, l := range w.Labels {
		if !labelRe.MatchString(l) {
			return fmt.Errorf("%w: %q is no worker's label", ErrUnfit, l)
		}
	}
	if w.Labels == nil {
		w.Labels = []string{}
	}
	w.SeenAt = s.d.Now()
	if w.StartedAt.IsZero() {
		w.StartedAt = w.SeenAt
	}
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.HeardWorker(ctx, db, &w) })
}

// Claim hands a worker of the owner the oldest step it may take; nil when
// there is none. The args its action opens are the modules they name, in
// this answer only: the step keeps the names. A step whose module cannot
// be opened has failed, and is not handed out.
func (s *Service) Claim(ctx context.Context, owner, worker string, labels []string) (step *StepRun, err error) {
	failed := false
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		step, err = s.d.Repo.Claim(ctx, db, owner, worker, labels, s.d.Now())
		if err != nil || step == nil {
			return err
		}
		actions, err := s.actions(ctx, db)
		if err != nil {
			return err
		}
		a := actions[step.Action]
		if a == nil || len(a.Opens) == 0 {
			return nil
		}
		args, why := s.open(ctx, a.Opens, step.Args)
		if why == "" {
			step.Args = args
			return nil
		}
		failed = true
		if err := s.settle(ctx, db, step, step.Attempt, Outcome{Error: why}); err != nil && !errors.Is(err, ErrStale) {
			return err
		}
		step = nil
		return nil
	})
	if failed {
		s.tell(ctx)
	}
	return step, err
}

// open puts in place of each arg named the module it names; why it could
// not, when it could not.
func (s *Service) open(ctx context.Context, names []string, args map[string]any) (map[string]any, string) {
	out := maps.Clone(args)
	if out == nil {
		out = map[string]any{}
	}
	for _, name := range names {
		ref, ok := out[name].(string)
		if !ok || ref == "" {
			return nil, fmt.Sprintf("%s names no module", name)
		}
		if s.d.Modules == nil {
			return nil, fmt.Sprintf("%s: there are no modules to open here", name)
		}
		module, err := s.d.Modules.Open(ctx, ref)
		if err != nil {
			return nil, fmt.Sprintf("%s: the module %s: %v", name, ref, err)
		}
		out[name] = module
	}
	return out, ""
}

// Heard notes that a step is still being done. ErrStale says to stop: the
// step is over, or another has it.
func (s *Service) Heard(ctx context.Context, owner string, id uuid.UUID, attempt int) error {
	var ok bool
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		ok, err = s.d.Repo.Heard(ctx, db, id, owner, attempt, s.d.Now())
		return err
	})
	if err == nil && !ok {
		err = ErrStale
	}
	return err
}

// Done takes a worker's answer to a step, and moves the run on. An answer
// of an attempt that is not the one under way is ErrStale and changes
// nothing.
func (s *Service) Done(ctx context.Context, owner string, id uuid.UUID, attempt int, o Outcome) error {
	if attempt < 1 {
		return ErrStale
	}
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		return s.done(ctx, db, owner, id, attempt, o)
	})
	if err == nil {
		s.tell(ctx)
	}
	return err
}

func (s *Service) done(ctx context.Context, db bun.IDB, owner string, id uuid.UUID, attempt int, o Outcome) error {
	step, err := s.d.Repo.Step(ctx, db, id)
	if errors.Is(err, ErrNotFound) || err == nil && step.Owner != owner {
		return ErrStale
	}
	if err != nil {
		return err
	}
	if o.OK {
		if o.Result == nil {
			o.Result = map[string]any{}
		}
		actions, err := s.actions(ctx, db)
		if err != nil {
			return err
		}
		if a := actions[step.Action]; a != nil && a.ResultSchema != nil {
			if err := fits(a.ResultSchema, o.Result); err != nil {
				o = Outcome{Error: "its answer does not fit: " + err.Error()}
			}
		}
	}
	return s.settle(ctx, db, step, attempt, o)
}

// settle ends a step as the outcome says and moves its run on: a failure
// that ends the run ends it. ErrStale when the step is not open, or not in
// that attempt; 0 is any.
func (s *Service) settle(ctx context.Context, db bun.IDB, step *StepRun, attempt int, o Outcome) error {
	run, err := s.d.Repo.LockRun(ctx, db, step.RunID)
	if err != nil {
		return err
	}
	e := Ended{Status: StepCompleted, Result: o.Result, At: s.d.Now()}
	if !o.OK {
		if o.Error == "" {
			o.Error = "failed"
		}
		e.Status, e.Result, e.Error = StepFailed, nil, o.Error
	}
	ended, err := s.d.Repo.EndStep(ctx, db, step.ID, attempt, e)
	if err != nil {
		return err
	}
	if !ended || run.over() {
		return ErrStale
	}
	said := run.Definition.step(step.Name)
	if !o.OK && (said == nil || said.OnError == onErrorFail) {
		return s.end(ctx, db, run, RunFailed, fmt.Sprintf("step %s%s: %s", step.Name, ofItem(step.Item), o.Error))
	}
	return s.advance(ctx, db, run)
}

// Decide is a person's word on a step that waits: go on — who said so is
// its answer — or do not, and it has failed with who refused.
func (s *Service) Decide(ctx context.Context, id uuid.UUID, by string, approved bool, v Viewer) error {
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		step, err := s.d.Repo.Step(ctx, db, id)
		if err != nil {
			return err
		}
		run, err := s.d.Repo.Run(ctx, db, step.RunID)
		if err != nil {
			return err
		}
		if !v.sees(run.Products) {
			return fmt.Errorf("step %s: %w", id, ErrNotFound)
		}
		if step.Status != StepWaiting {
			return ErrOver
		}
		o := Outcome{OK: true, Result: map[string]any{"decision": "approved", "by": by}}
		if !approved {
			o = Outcome{Error: "refused by " + by}
		}
		return s.settle(ctx, db, step, 0, o)
	})
	if errors.Is(err, ErrStale) {
		err = ErrOver
	}
	if err == nil {
		s.tell(ctx)
	}
	return err
}

// Publish puts out an event of a product: its name begins with the
// product's. The id is the product's own for what happened: said twice, it
// is acted on once.
func (s *Service) Publish(ctx context.Context, product string, id uuid.UUID, name string, payload map[string]any) error {
	if product == "" || !strings.HasPrefix(name, product+".") {
		return fmt.Errorf("%w: the event %s does not begin with %q", ErrForbidden, name, product+".")
	}
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventID: id, EventType: name, CorrelationID: id.String(), Payload: payload,
		ActorKind: events.ParticipantApplication, ActorID: product,
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnfit, err)
	}
	return s.d.Sink.Emit(ctx, env)
}

// whyOverdue says why a step whose time is up has failed.
func (s *Service) whyOverdue(step *StepRun, workers []*Worker) string {
	if step.Status == StepWaiting {
		return "what it waits for did not come in its time"
	}
	if step.TakenBy != "" {
		return "no answer came in its time"
	}
	who := "worker of " + step.Owner
	if step.Label != "" {
		who += " labelled " + step.Label
	}
	for _, w := range workers {
		if w.Owner != step.Owner || !s.online(w) {
			continue
		}
		for _, l := range append([]string{""}, w.Labels...) {
			if l == step.Label {
				return "no " + who + " took it in its time"
			}
		}
	}
	return "no " + who + " is online, and none took it in its time"
}

func (s *Service) now() time.Time { return s.d.Now() }
