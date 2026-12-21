// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/events"
)

const (
	// silentAfter is how long a worker may say nothing of a step it has.
	silentAfter = time.Minute
	// HeardEvery is how often a worker says it is still at it.
	HeardEvery = 15 * time.Second
	// onlineWithin is how long after its last word a worker is online.
	onlineWithin = time.Minute
	// workersKept and runsKept are how long a worker not heard of, and a
	// run that is over, are kept; a workflow with keep_runs has its runs
	// kept for good.
	workersKept = 24 * time.Hour
	runsKept    = 30 * 24 * time.Hour
	// chainMax is how long a chain of runs, each started by the end of the
	// one before, may get.
	chainMax = 16
	// toldAtOnce and sweepAtOnce are how many events, and how many steps,
	// one turn takes: the rest go with the next.
	toldAtOnce  = 50
	sweepAtOnce = 200
)

// InTx runs fn in one database transaction.
type InTx func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error

// Deps is what the Service needs.
type Deps struct {
	Repo Repository
	InTx InTx
	// Catalog is nil in a process that starts no runs: the worker.
	Catalog *Catalog
	Sink    events.Sink
	Now     func() time.Time
	Log     *slog.Logger
	// Modules opens the modules a product's action is given; nil where
	// there are none to open.
	Modules Modules
}

// Modules opens a module of a system in an environment, by its id or its
// code: what a product's worker is given of it, its secrets among them.
type Modules interface {
	Open(ctx context.Context, ref string) (map[string]any, error)
}

// Service is the one place that moves a run.
type Service struct {
	d Deps
	// swept is when the old runs and workers were last let go.
	swept atomic.Int64
}

// NewService wires the Service.
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}
}

func (s *Service) actions(ctx context.Context, db bun.IDB) (map[string]*Action, error) {
	rows, err := s.d.Repo.Actions(ctx, db)
	out := make(map[string]*Action, len(rows))
	for _, a := range rows {
		out[a.Name] = a
	}
	return out, err
}

// Start is a run to be started.
type Start struct {
	Workflow string
	Args     map[string]any
	Trigger  string
	By       string
	Chain    int
	// Cause names the occasion, when there is one: it starts one run of the
	// workflow however often it is said.
	Cause string
	// For is who asks, when someone asks from outside: a workflow not
	// theirs is not found. Nil for the backplane's own starts — a schedule,
	// an event.
	For *Viewer
}

// Start starts a run, its first steps handed out with it. When the cause
// has started a run already, that one is returned, and started is false.
func (s *Service) Start(ctx context.Context, in Start) (run *Run, started bool, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		run, err = s.start(ctx, db, in)
		return err
	})
	if errors.Is(err, errStarted) {
		err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
			run, err = s.d.Repo.RunOfCause(ctx, db, in.Workflow, in.Cause)
			return err
		})
		return run, false, err
	}
	if err != nil {
		return nil, false, err
	}
	s.tell(ctx)
	return run, true, nil
}

func (s *Service) start(ctx context.Context, db bun.IDB, in Start) (*Run, error) {
	file, ok := s.d.Catalog.Get(in.Workflow)
	if !ok {
		return nil, fmt.Errorf("workflow %s: %w", in.Workflow, ErrNotFound)
	}
	actions, err := s.actions(ctx, db)
	if err != nil {
		return nil, err
	}
	if in.For != nil && !in.For.sees(shownTo(file, file.Definition, actions)) {
		return nil, fmt.Errorf("workflow %s: %w", in.Workflow, ErrNotFound)
	}
	if file.Definition == nil {
		return nil, fmt.Errorf("%w: %s", ErrBroken, file.Problem)
	}
	d := file.Definition
	if err := d.Check(actions); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBroken, err)
	}
	args, err := plain(in.Args)
	if err != nil {
		return nil, fmt.Errorf("args: %w: %w", ErrUnfit, err)
	}
	given, _ := args.(map[string]any)
	if given == nil {
		given = map[string]any{}
	}
	if err := d.CheckArgs(given); err != nil {
		return nil, fmt.Errorf("args: %w: %w", ErrUnfit, err)
	}
	run := &Run{
		ID: uuid.New(), Workflow: d.Name, Version: d.Version, Cartridge: file.Cartridge,
		Products: shownTo(file, d, actions), Definition: d, Args: given, Status: RunRunning,
		Trigger: in.Trigger, StartedBy: in.By, Chain: in.Chain, CreatedAt: s.d.Now(),
	}
	if in.Cause != "" {
		run.Cause = &in.Cause
	}
	fresh, err := s.d.Repo.InsertRun(ctx, db, run)
	if err != nil {
		return nil, err
	}
	if !fresh {
		return nil, errStarted
	}
	return run, s.advance(ctx, db, run)
}

// shownTo are the products whose screens show a workflow and its runs: the
// one whose cartridge it came in, those whose actions it calls, and those
// its file names.
func shownTo(f File, d *Definition, actions map[string]*Action) []string {
	out := []string{}
	if d != nil {
		out = append(out, d.Products(actions)...)
		for _, p := range d.ShownTo {
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	if f.Product != "" && !slices.Contains(out, f.Product) {
		out = append(out, f.Product)
	}
	slices.Sort(out)
	return out
}

// advance moves a run as far as it goes without an answer: every step
// whose ways in are all settled is begun — handed out, or set waiting — or
// passed over when none of them came, its branches side by side; a
// for_each has the steps of as many items under way as it does at once,
// the items begun in the order of its list; then the run is left waiting while a
// step of it waits, or ended once none is under way. The caller holds the
// run's row.
func (s *Service) advance(ctx context.Context, db bun.IDB, run *Run) error {
	rows, err := s.d.Repo.StepsOfRun(ctx, db, run.ID)
	if err != nil {
		return err
	}
	actions, err := s.actions(ctx, db)
	if err != nil {
		return err
	}
	went := map[string]*StepRun{}
	// items are the rows of the steps of each for_each, by the item.
	items := map[int]map[string]*StepRun{}
	sc := scope{args: run.Args, steps: map[string]map[string]any{}}
	for _, r := range rows {
		if r.Item != nil {
			if items[*r.Item] == nil {
				items[*r.Item] = map[string]*StepRun{}
			}
			items[*r.Item][r.Name] = r
			continue
		}
		went[r.Name] = r
		if r.Result != nil {
			sc.steps[r.Name] = r.Result
		}
	}
	w := walk{s: s, ctx: ctx, db: db, run: run, actions: actions}
	if stop, err := w.level(run.Definition.Steps, went, sc, nil, items); stop || err != nil {
		return err
	}
	status := RunCompleted
	for _, r := range went {
		if r.Status == StepWaiting || r.Status == StepRunning && status == RunCompleted {
			status = r.Status
		}
	}
	if status == RunCompleted {
		return s.end(ctx, db, run, RunCompleted, "")
	}
	run.Status = status
	return s.d.Repo.SetRun(ctx, db, run.ID, status, "", nil)
}

// walk moves the steps of one run.
type walk struct {
	s       *Service
	ctx     context.Context
	db      bun.IDB
	run     *Run
	actions map[string]*Action
}

// level begins the steps side by side whose ways in are all settled — the
// run's, or, with item set, those of one item of a for_each — and moves
// every for_each under way. It says stop when it ended the run.
func (w walk) level(steps []Step, went map[string]*StepRun, sc scope, item *int, items map[int]map[string]*StepRun) (bool, error) {
	for place, step := range steps {
		if was := went[step.Name]; was != nil {
			if step.Type == StepEach && was.open() {
				if stop, err := w.each(step, was, sc, items); stop || err != nil {
					return stop, err
				}
			}
			continue
		}
		settled, came, into := true, false, false
		for _, from := range steps[:place] {
			if !slices.ContainsFunc(from.Next, func(w Way) bool { return w.To == step.Name }) {
				continue
			}
			into = true
			was := went[from.Name]
			if was == nil || was.open() {
				settled = false
				break
			}
			leads, err := from.leadsTo(was.Status, sc)
			if err != nil {
				return true, w.s.end(w.ctx, w.db, w.run, RunFailed, fmt.Sprintf("step %s: %s", from.Name, err))
			}
			came = came || leads[step.Name]
		}
		if !settled {
			continue
		}
		at := w.run.Definition.place(step.Name)
		row := w.s.begin(w.run, step, at, sc, w.actions)
		row.Item = item
		if into && !came {
			row = &StepRun{ID: row.ID, RunID: w.run.ID, Name: step.Name, Place: at, Item: item, Status: StepSkipped, Args: map[string]any{}, StartedAt: row.StartedAt, FinishedAt: &row.StartedAt}
		}
		if err := w.s.d.Repo.InsertStep(w.ctx, w.db, row); err != nil {
			return true, err
		}
		went[step.Name] = row
		if row.Status == StepFailed && step.OnError == onErrorFail {
			return true, w.s.end(w.ctx, w.db, w.run, RunFailed, fmt.Sprintf("step %s%s: %s", step.Name, ofItem(item), row.Error))
		}
		if row.Status == StepRunning && step.Type == StepEach {
			if stop, err := w.each(step, row, sc, items); stop || err != nil {
				return stop, err
			}
		}
	}
	return false, nil
}

// each moves a for_each under way: the items under way go on, and new ones
// begin while fewer than at_once are; once every item is over, it is over,
// answering how each went.
func (w walk) each(step Step, row *StepRun, sc scope, items map[int]map[string]*StepRun) (bool, error) {
	list, _ := row.Args["items"].([]any)
	under, over := 0, 0
	for i := range list {
		went := items[i]
		if went == nil {
			if under >= step.AtOnce {
				continue
			}
			went = map[string]*StepRun{}
			items[i] = went
		}
		if !itemOver(step.Steps, went) {
			n := i
			if stop, err := w.level(step.Steps, went, sc.of(list[i], resultsOf(went)), &n, nil); stop || err != nil {
				return stop, err
			}
		}
		if itemOver(step.Steps, went) {
			over++
		} else {
			under++
		}
	}
	if over < len(list) {
		return false, nil
	}
	answers := make([]any, len(list))
	for i, item := range list {
		answers[i] = map[string]any{"item": item, "steps": resultsOf(items[i])}
	}
	now := w.s.d.Now()
	result := map[string]any{"items": answers}
	if _, err := w.s.d.Repo.EndStep(w.ctx, w.db, row.ID, 0, Ended{Status: StepCompleted, Result: result, At: now}); err != nil {
		return true, err
	}
	row.Status, row.Result, row.FinishedAt = StepCompleted, result, &now
	sc.steps[step.Name] = result
	return false, nil
}

// itemOver says every step of an item has begun and none is under way.
func itemOver(steps []Step, went map[string]*StepRun) bool {
	for _, s := range steps {
		if r := went[s.Name]; r == nil || r.open() {
			return false
		}
	}
	return true
}

// resultsOf are the answers of the steps of an item, by name.
func resultsOf(went map[string]*StepRun) map[string]map[string]any {
	out := map[string]map[string]any{}
	for name, r := range went {
		if r.Result != nil {
			out[name] = r.Result
		}
	}
	return out
}

// ofItem names the item a step is done for, in what is said of it.
func ofItem(item *int) string {
	if item == nil {
		return ""
	}
	return fmt.Sprintf(" of item %d", *item+1)
}

// begin is the row of a step as it begins; failed when it cannot.
func (s *Service) begin(run *Run, step Step, place int, sc scope, actions map[string]*Action) *StepRun {
	now := s.d.Now()
	deadline := now.Add(step.timeout())
	row := &StepRun{
		ID: uuid.New(), RunID: run.ID, Name: step.Name, Place: place, Args: map[string]any{},
		Status: StepRunning, StartedAt: now, Deadline: &deadline,
	}
	fail := func(err error) *StepRun {
		row.Status, row.Error, row.Deadline, row.FinishedAt = StepFailed, err.Error(), nil, &now
		return row
	}
	var err error
	if step.Type == StepEach {
		row.Deadline = nil
		v, err := sc.resolve(step.Items)
		if err != nil {
			return fail(err)
		}
		list, ok := v.([]any)
		switch {
		case !ok:
			return fail(fmt.Errorf("its items are no list"))
		case len(list) > maxItems:
			return fail(fmt.Errorf("its items are %d, and a for_each goes through %d at most", len(list), maxItems))
		}
		row.Args = map[string]any{"items": list}
		return row
	}
	if step.Type == StepWait {
		row.Status, row.Event = StepWaiting, step.Event
		if row.Args, err = sc.resolveMap(step.Match); err != nil {
			return fail(err)
		}
		return row
	}
	row.Action = step.action()
	action := actions[row.Action]
	if action == nil {
		return fail(fmt.Errorf("there is no action %s any more", row.Action))
	}
	row.Owner, row.Repeatable = action.Owner, action.Repeatable
	if step.Worker != "" {
		label, err := sc.resolve(step.Worker)
		if err != nil {
			return fail(err)
		}
		if row.Label = written(label); !labelRe.MatchString(row.Label) {
			bad := row.Label
			row.Label = ""
			return fail(fmt.Errorf("%q is no worker's label", bad))
		}
	}
	if row.Args, err = sc.resolveMap(step.Args); err != nil {
		row.Args = map[string]any{}
		return fail(err)
	}
	// Args that name secrets are checked once they are filled in.
	if action.ArgsSchema != nil && len(secretsIn(row.Args)) == 0 {
		if err := fits(action.ArgsSchema, row.Args); err != nil {
			return fail(fmt.Errorf("its args do not fit: %w", err))
		}
	}
	return row
}

// end ends a run: the steps still under way in it are cancelled, and its
// end is put down to be told — an event named by how it ended, saying what
// the run was given and how each of its steps ended. The caller holds the
// run's row.
func (s *Service) end(ctx context.Context, db bun.IDB, run *Run, status, why string) error {
	now := s.d.Now()
	rows, err := s.d.Repo.StepsOfRun(ctx, db, run.ID)
	if err != nil {
		return err
	}
	steps := map[string]any{}
	for _, r := range rows {
		if r.open() {
			if _, err := s.d.Repo.EndStep(ctx, db, r.ID, 0, Ended{Status: StepCancelled, At: now}); err != nil {
				return err
			}
			r.Status = StepCancelled
		}
		// What the steps of a for_each answered is in its own answer.
		if r.Item != nil {
			continue
		}
		steps[r.Name] = map[string]any{"status": r.Status, "result": r.Result}
	}
	run.Status, run.Error, run.FinishedAt = status, why, &now
	if err := s.d.Repo.SetRun(ctx, db, run.ID, status, why, &now); err != nil {
		return err
	}
	return s.d.Repo.AddTold(ctx, db, &Told{
		ID: uuid.New(), RunID: run.ID, Event: runEvents + status, At: now,
		Payload: map[string]any{
			"workflow": run.Workflow, "version": run.Version, "run": run.ID.String(), "status": status,
			"error": why, "args": run.Args, "steps": steps, "chain": run.Chain,
		},
	})
}

// tell tells the ends of runs still to be told, the oldest first; what the
// broker did not take waits for the next telling. An event may go out
// twice, under the one id it has.
func (s *Service) tell(ctx context.Context) {
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, err := s.d.Repo.Untold(ctx, db, toldAtOnce)
		if err != nil {
			return err
		}
		for _, t := range rows {
			env, err := events.NewEnvelope(events.EnvelopeInput{
				EventID: t.ID, EventType: t.Event, CorrelationID: t.RunID.String(), OccurredAt: t.At, Payload: t.Payload,
				ActorKind: events.ParticipantComponent, ActorID: "workflows",
			})
			if err == nil {
				err = s.d.Sink.Emit(ctx, env)
			}
			if err != nil {
				// Those told before it are let go.
				s.d.Log.Warn("ends of runs wait to be told", slog.Any("err", err))
				return nil
			}
			if err := s.d.Repo.DeleteTold(ctx, db, t.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		s.d.Log.Warn("ends of runs not told", slog.Any("err", err))
	}
}

// Cancel stops a run: the steps under way stop with it, and their answers
// change nothing.
func (s *Service) Cancel(ctx context.Context, id uuid.UUID, by string, v Viewer) (run *Run, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if run, err = s.d.Repo.LockRun(ctx, db, id); err != nil {
			return err
		}
		if !v.sees(run.Products) {
			return fmt.Errorf("run %s: %w", id, ErrNotFound)
		}
		if run.over() {
			return ErrOver
		}
		why := "stopped"
		if by != "" {
			why += " by " + by
		}
		return s.end(ctx, db, run, RunCancelled, why)
	})
	if err != nil {
		return nil, err
	}
	s.tell(ctx)
	return run, nil
}

// Again starts a run of the same workflow with the same args, by the file
// as it is now.
func (s *Service) Again(ctx context.Context, id uuid.UUID, by string, v Viewer) (*Run, error) {
	was, _, err := s.Run(ctx, id, v)
	if err != nil {
		return nil, err
	}
	run, _, err := s.Start(ctx, Start{Workflow: was.Workflow, Args: was.Args, Trigger: ByHand, By: by, For: &v})
	return run, err
}

// Listed is a workflow as a list shows it.
type Listed struct {
	File
	Products []string
	LastRun  *Run
}

// List are the workflows a product shows — all of them for none — with
// what keeps each from running and its last run.
func (s *Service) List(ctx context.Context, product string) (out []Listed, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		actions, err := s.actions(ctx, db)
		if err != nil {
			return err
		}
		names := []string{}
		for _, f := range s.d.Catalog.All() {
			l := s.listed(f, actions)
			if product == "" || slices.Contains(l.Products, product) {
				out = append(out, l)
				names = append(names, l.Name)
			}
		}
		if len(names) == 0 {
			return nil
		}
		rows, err := s.d.Repo.Runs(ctx, db, RunFilter{Workflows: names, Newest: true})
		if err != nil {
			return err
		}
		last := map[string]*Run{}
		for _, r := range rows {
			last[r.Workflow] = r
		}
		for i := range out {
			out[i].LastRun = last[out[i].Name]
		}
		return nil
	})
	return out, err
}

func (s *Service) listed(f File, actions map[string]*Action) Listed {
	l := Listed{File: f, Products: shownTo(f, f.Definition, actions)}
	if f.Definition != nil {
		if err := f.Definition.Check(actions); err != nil {
			l.Problem = err.Error()
		}
	}
	return l
}

// Get is one workflow, found only by whom it is shown to.
func (s *Service) Get(ctx context.Context, name string, v Viewer) (out *Listed, err error) {
	f, ok := s.d.Catalog.Get(name)
	if !ok {
		return nil, fmt.Errorf("workflow %s: %w", name, ErrNotFound)
	}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		actions, err := s.actions(ctx, db)
		if err != nil {
			return err
		}
		l := s.listed(f, actions)
		if !v.sees(l.Products) {
			return fmt.Errorf("workflow %s: %w", name, ErrNotFound)
		}
		rows, err := s.d.Repo.Runs(ctx, db, RunFilter{Workflows: []string{name}, Limit: 1})
		if len(rows) > 0 {
			l.LastRun = rows[0]
		}
		out = &l
		return err
	})
	return out, err
}

// Run is a run and its steps, in the workflow's order, found only by whom
// it is shown to.
func (s *Service) Run(ctx context.Context, id uuid.UUID, v Viewer) (run *Run, steps []*StepRun, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if run, err = s.d.Repo.Run(ctx, db, id); err != nil {
			return err
		}
		if !v.sees(run.Products) {
			return fmt.Errorf("run %s: %w", id, ErrNotFound)
		}
		steps, err = s.d.Repo.StepsOfRun(ctx, db, id)
		return err
	})
	return run, steps, err
}

// Runs is a page of runs, the newest first, and how many there are in all.
func (s *Service) Runs(ctx context.Context, f RunFilter) (rows []*Run, total int, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if rows, err = s.d.Repo.Runs(ctx, db, f); err != nil || f.Newest {
			total = len(rows)
			return err
		}
		total, err = s.d.Repo.CountRuns(ctx, db, f)
		return err
	})
	return rows, total, err
}

// Steps are steps of any run: those that wait, or those a worker took.
func (s *Service) Steps(ctx context.Context, f StepFilter) (rows []*StepRun, total int, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, total, err = s.d.Repo.Steps(ctx, db, f)
		return err
	})
	return rows, total, err
}

// Workers are the workers heard of within a day.
func (s *Service) Workers(ctx context.Context) (rows []*Worker, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, err = s.d.Repo.Workers(ctx, db)
		return err
	})
	return rows, err
}

func (s *Service) online(w *Worker) bool { return s.d.Now().Sub(w.SeenAt) < onlineWithin }

// Actions are what a step may call, by name.
func (s *Service) Actions(ctx context.Context) ([]*Action, error) {
	var all map[string]*Action
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		all, err = s.actions(ctx, db)
		return err
	})
	return slices.SortedFunc(maps.Values(all), func(a, b *Action) int {
		if a.Name < b.Name {
			return -1
		}
		return 1
	}), err
}
