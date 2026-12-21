// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/events"
)

// tables is the database in memory: one transaction at a time, undone
// when it fails. What the SQL does is checked against a real one.
type tables struct {
	actions map[string]Action
	runs    map[uuid.UUID]Run
	steps   map[uuid.UUID]StepRun
	fires   map[string]time.Time
	workers map[string]Worker
	told    map[uuid.UUID]Told
}

type memory struct {
	Repository
	mu sync.Mutex
	t  tables
}

// Runs are none: no test reads them by a list.
// Runs are the runs a filter's workflows and product pick, in no order.
func (m *memory) Runs(_ context.Context, _ bun.IDB, f RunFilter) (out []*Run, _ error) {
	for _, r := range m.t.runs {
		if (len(f.Workflows) == 0 || slices.Contains(f.Workflows, r.Workflow)) && (f.Product == "" || slices.Contains(r.Products, f.Product)) {
			out = append(out, &r)
		}
	}
	return out, nil
}

func newMemory() *memory {
	return &memory{t: tables{map[string]Action{}, map[uuid.UUID]Run{}, map[uuid.UUID]StepRun{}, map[string]time.Time{}, map[string]Worker{}, map[uuid.UUID]Told{}}}
}

func (m *memory) tx(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	was := tables{maps.Clone(m.t.actions), maps.Clone(m.t.runs), maps.Clone(m.t.steps), maps.Clone(m.t.fires), maps.Clone(m.t.workers), maps.Clone(m.t.told)}
	err := fn(ctx, nil)
	if err != nil {
		m.t = was
	}
	return err
}

func (m *memory) Actions(context.Context, bun.IDB) (out []*Action, _ error) {
	for _, a := range m.t.actions {
		out = append(out, &a)
	}
	return out, nil
}

func (m *memory) SaveActions(_ context.Context, _ bun.IDB, owner string, actions []*Action) error {
	maps.DeleteFunc(m.t.actions, func(_ string, a Action) bool { return a.Owner == owner })
	for _, a := range actions {
		m.t.actions[a.Name] = *a
	}
	return nil
}

func (m *memory) InsertRun(_ context.Context, _ bun.IDB, r *Run) (bool, error) {
	for _, have := range m.t.runs {
		if r.Cause != nil && have.Cause != nil && *have.Cause == *r.Cause && have.Workflow == r.Workflow {
			return false, nil
		}
	}
	m.t.runs[r.ID] = *r
	return true, nil
}

func (m *memory) Run(_ context.Context, _ bun.IDB, id uuid.UUID) (*Run, error) {
	r, ok := m.t.runs[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &r, nil
}

func (m *memory) LockRun(ctx context.Context, db bun.IDB, id uuid.UUID) (*Run, error) {
	return m.Run(ctx, db, id)
}

func (m *memory) RunOfCause(_ context.Context, _ bun.IDB, workflow, cause string) (*Run, error) {
	for _, r := range m.t.runs {
		if r.Workflow == workflow && r.Cause != nil && *r.Cause == cause {
			return &r, nil
		}
	}
	return nil, ErrNotFound
}

func (m *memory) SetRun(_ context.Context, _ bun.IDB, id uuid.UUID, status, why string, finished *time.Time) error {
	r := m.t.runs[id]
	r.Status, r.Error, r.FinishedAt = status, why, finished
	m.t.runs[id] = r
	return nil
}

func (m *memory) ForgetRuns(context.Context, bun.IDB, time.Time) error    { return nil }
func (m *memory) ForgetWorkers(context.Context, bun.IDB, time.Time) error { return nil }

func (m *memory) InsertStep(_ context.Context, _ bun.IDB, s *StepRun) error {
	m.t.steps[s.ID] = *s
	return nil
}

func (m *memory) Step(_ context.Context, _ bun.IDB, id uuid.UUID) (*StepRun, error) {
	s, ok := m.t.steps[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &s, nil
}

func (m *memory) some(keep func(StepRun) bool) (out []*StepRun) {
	for _, s := range m.t.steps {
		if keep(s) {
			out = append(out, &s)
		}
	}
	slices.SortFunc(out, func(a, b *StepRun) int { return cmp.Or(a.StartedAt.Compare(b.StartedAt), a.Place-b.Place) })
	return out
}

func (m *memory) StepsOfRun(_ context.Context, _ bun.IDB, run uuid.UUID) ([]*StepRun, error) {
	return m.some(func(s StepRun) bool { return s.RunID == run }), nil
}

func (m *memory) EndStep(_ context.Context, _ bun.IDB, id uuid.UUID, attempt int, e Ended) (bool, error) {
	s := m.t.steps[id]
	if !s.open() || attempt != 0 && (attempt != s.Attempt || s.TakenBy == "") {
		return false, nil
	}
	s.Status, s.Result, s.Error, s.FinishedAt = e.Status, e.Result, e.Error, &e.At
	m.t.steps[id] = s
	return true, nil
}

func (m *memory) Claim(_ context.Context, _ bun.IDB, owner, worker string, labels []string, now time.Time) (*StepRun, error) {
	free := m.some(func(s StepRun) bool {
		return s.Status == StepRunning && s.TakenBy == "" && s.Owner == owner && s.Deadline.After(now) && (s.Label == "" || slices.Contains(labels, s.Label))
	})
	if len(free) == 0 {
		return nil, nil
	}
	s := free[0]
	s.TakenBy, s.TakenAt, s.HeardAt, s.Attempt = worker, &now, &now, s.Attempt+1
	m.t.steps[s.ID] = *s
	return s, nil
}

func (m *memory) Heard(_ context.Context, _ bun.IDB, id uuid.UUID, owner string, attempt int, now time.Time) (bool, error) {
	s := m.t.steps[id]
	if s.Status != StepRunning || s.Owner != owner || s.Attempt != attempt || s.TakenBy == "" {
		return false, nil
	}
	s.HeardAt = &now
	m.t.steps[id] = s
	return true, nil
}

func (m *memory) Release(_ context.Context, _ bun.IDB, id uuid.UUID, _ int) error {
	s := m.t.steps[id]
	s.TakenBy, s.TakenAt, s.HeardAt = "", nil, nil
	m.t.steps[id] = s
	return nil
}

func (m *memory) Silent(_ context.Context, _ bun.IDB, since time.Time) ([]*StepRun, error) {
	return m.some(func(s StepRun) bool { return s.Status == StepRunning && s.TakenBy != "" && s.HeardAt.Before(since) }), nil
}

func (m *memory) Overdue(_ context.Context, _ bun.IDB, now time.Time) ([]*StepRun, error) {
	return m.some(func(s StepRun) bool { return s.open() && !s.Deadline.After(now) }), nil
}

func (m *memory) WaitingFor(_ context.Context, _ bun.IDB, event string) ([]*StepRun, error) {
	return m.some(func(s StepRun) bool { return s.Status == StepWaiting && s.Event == event }), nil
}

func (m *memory) Fired(_ context.Context, _ bun.IDB, workflow string, now time.Time) (time.Time, bool, bool, error) {
	at, seen := m.t.fires[workflow]
	if !seen {
		m.t.fires[workflow] = now
	}
	return at, !seen, false, nil
}

func (m *memory) SetFired(_ context.Context, _ bun.IDB, workflow string, at time.Time) error {
	m.t.fires[workflow] = at
	return nil
}

func (m *memory) AddTold(_ context.Context, _ bun.IDB, t *Told) error {
	m.t.told[t.ID] = *t
	return nil
}

func (m *memory) Untold(context.Context, bun.IDB, int) (out []*Told, _ error) {
	for _, t := range m.t.told {
		out = append(out, &t)
	}
	slices.SortFunc(out, func(a, b *Told) int { return a.At.Compare(b.At) })
	return out, nil
}

func (m *memory) DeleteTold(_ context.Context, _ bun.IDB, id uuid.UUID) error {
	delete(m.t.told, id)
	return nil
}

func (m *memory) HeardWorker(_ context.Context, _ bun.IDB, w *Worker) error {
	m.t.workers[w.Owner+"/"+w.Name] = *w
	return nil
}

func (m *memory) Workers(context.Context, bun.IDB) (out []*Worker, _ error) {
	for _, w := range m.t.workers {
		out = append(out, &w)
	}
	return out, nil
}

// broker is the bus: what was told, or that it is away.
type broker struct {
	away bool
	told []events.Envelope
}

func (b *broker) Emit(_ context.Context, e events.Envelope) error {
	if b.away {
		return errors.New("the broker is away")
	}
	b.told = append(b.told, e)
	return nil
}

// world is workflows with their files, on a clock the test moves.
type world struct {
	t      *testing.T
	svc    *Service
	mem    *memory
	broker *broker
	now    time.Time
	root   string
}

// newWorld has the actions noop.echo of the backplane, atlas.estate.compare
// (repeatable) and mint.account.charge (not).
func newWorld(t *testing.T, files ...string) *world {
	t.Helper()
	w := &world{t: t, mem: newMemory(), broker: &broker{}, now: time.Date(2026, 12, 1, 10, 0, 7, 0, time.UTC), root: t.TempDir()}
	for i, body := range files {
		w.write(string(rune('a'+i))+".yaml", body)
	}
	cf := cartridges.NewFactory()
	cartridges.RegisterFilesystem(cf, w.root)
	provider, err := cf.Get("filesystem")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(w.root, "shared", "products", "atlas"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog, err := NewCatalog(provider)
	if err != nil {
		t.Fatal(err)
	}
	w.svc = NewService(Deps{
		Repo: w.mem, InTx: w.mem.tx, Catalog: catalog, Sink: w.broker,
		Now: func() time.Time { return w.now }, Log: slog.New(slog.DiscardHandler),
	})
	w.mem.t.actions["noop.echo"] = Action{Name: "noop.echo", Owner: Own, Repeatable: true}
	w.mem.t.actions["http.request"] = Action{Name: "http.request", Owner: Own, Secrets: true}
	w.must(w.svc.Declare(t.Context(), "atlas", []*Action{{Name: "atlas.estate.compare", Repeatable: true, ArgsSchema: map[string]any{
		"type": "object", "required": []any{"environment"}, "properties": map[string]any{"environment": map[string]any{"type": "string"}},
	}, ResultSchema: map[string]any{"type": "object", "required": []any{"found"}}}}))
	w.must(w.svc.Declare(t.Context(), "mint", []*Action{{Name: "mint.account.charge"}}))
	return w
}

func (w *world) write(name, body string) {
	w.t.Helper()
	dir := filepath.Join(w.root, "shared", "products", "atlas", "workflows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) must(err error) {
	w.t.Helper()
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) start(name string, args map[string]any) *Run {
	w.t.Helper()
	run, _, err := w.svc.Start(w.t.Context(), Start{Workflow: name, Args: args, Trigger: ByHand, By: "anna"})
	w.must(err)
	return run
}

// answer takes the next step of an owner and answers it.
func (w *world) answer(owner, step string, o Outcome) {
	w.t.Helper()
	s := w.claim(owner, step)
	w.must(w.svc.Done(w.t.Context(), owner, s.ID, s.Attempt, o))
}

func (w *world) claim(owner, step string) *StepRun {
	w.t.Helper()
	s, err := w.svc.Claim(w.t.Context(), owner, owner+"-1", nil)
	w.must(err)
	if s == nil {
		w.t.Fatalf("no step for %s, want %s", owner, step)
	}
	if s.Name != step {
		w.t.Fatalf("%s was handed %s, want %s", owner, s.Name, step)
	}
	return s
}

func (w *world) idle(owner string) {
	w.t.Helper()
	if s, err := w.svc.Claim(w.t.Context(), owner, owner+"-1", nil); err != nil || s != nil {
		w.t.Fatalf("%s was handed %+v (%v), want nothing", owner, s, err)
	}
}

// went is a run's status and how each of its steps stands.
func (w *world) went(run *Run, status string, steps map[string]string) *Run {
	w.t.Helper()
	r, rows, err := w.svc.Run(w.t.Context(), run.ID, Everyone)
	w.must(err)
	have := map[string]string{}
	for _, s := range rows {
		have[s.Name] = s.Status
	}
	if r.Status != status || !maps.Equal(have, steps) {
		w.t.Fatalf("the run is %s (%s) with %v; want %s with %v", r.Status, r.Error, have, status, steps)
	}
	return r
}

func (w *world) runs() (out []Run) {
	for _, r := range w.mem.t.runs {
		out = append(out, r)
	}
	return out
}
