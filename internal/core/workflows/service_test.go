// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
)

func found(n float64) Outcome { return Outcome{OK: true, Result: map[string]any{"found": n}} }

var said = Outcome{OK: true, Result: map[string]any{"message": "ok"}}

func prod() map[string]any { return map[string]any{"environment": "PROD"} }

// unlabelled is the drift workflow any worker may take.
var unlabelled = strings.Replace(drift, "worker: site=fra-1", "", 1)

func TestARunGoesTheWayItsIfsSayAndMeetsAgain(t *testing.T) {
	w := newWorld(t, unlabelled)
	run := w.start("drift.watch", prod())
	w.idle(Own)
	w.answer("atlas", "compare", found(3))
	tell := w.claim(Own, "tell")
	if tell.Args["message"] != "3 off" {
		t.Fatalf("tell was given %v", tell.Args)
	}
	w.must(w.svc.Done(t.Context(), Own, tell.ID, tell.Attempt, said))
	w.went(run, RunWaiting, map[string]string{"compare": StepCompleted, "tell": StepCompleted, "all_clear": StepSkipped, "done": StepWaiting})

	other := w.start("drift.watch", prod())
	w.answer("atlas", "compare", found(0))
	w.answer(Own, "all_clear", said)
	w.went(other, RunWaiting, map[string]string{"compare": StepCompleted, "tell": StepSkipped, "all_clear": StepCompleted, "done": StepWaiting})
}

func TestAFailureEndsTheRunUnlessTheStepSaysToGoOn(t *testing.T) {
	w := newWorld(t, unlabelled)
	run := w.start("drift.watch", prod())
	w.answer("atlas", "compare", Outcome{Error: "no baseline"})
	if r := w.went(run, RunFailed, map[string]string{"compare": StepFailed}); r.Error != "step compare: no baseline" {
		t.Fatalf("it failed with %q", r.Error)
	}
	run = w.start("drift.watch", prod())
	w.answer("atlas", "compare", found(1))
	w.answer(Own, "tell", Outcome{Error: "no mail"})
	w.went(run, RunWaiting, map[string]string{"compare": StepCompleted, "tell": StepFailed, "all_clear": StepSkipped, "done": StepWaiting})
}

func TestAnAnswerOrArgsThatDoNotFitTheActionFailTheStep(t *testing.T) {
	w := newWorld(t, unlabelled, file("  steps:\n    - { name: a, engine: atlas.estate, action: compare, args: { environment: 7 } }"))
	run := w.start("drift.watch", prod())
	w.answer("atlas", "compare", Outcome{OK: true, Result: map[string]any{"lost": 1.0}})
	if r := w.went(run, RunFailed, map[string]string{"compare": StepFailed}); !strings.Contains(r.Error, "its answer does not fit") {
		t.Fatal(r.Error)
	}
	run = w.start("one.step", nil)
	if r := w.went(run, RunFailed, map[string]string{"a": StepFailed}); !strings.Contains(r.Error, "its args do not fit: environment") {
		t.Fatal(r.Error)
	}
}

const branches = `
workflow:
  name: two.branches
  version: 1
  schema_version: 1
  steps:
    - { name: first, engine: noop, action: echo, next: [left, right] }
    - { name: left, engine: noop, action: echo, next: [meet] }
    - { name: right, engine: mint.account, action: charge, next: [meet] }
    - { name: meet, engine: noop, action: echo }
`

func TestBranchesGoSideBySideAndMeetOnce(t *testing.T) {
	w := newWorld(t, branches)
	run := w.start("two.branches", nil)
	w.answer(Own, "first", said)
	w.answer(Own, "left", said)
	w.idle(Own)
	w.answer("mint", "right", said)
	w.answer(Own, "meet", said)
	w.went(run, RunCompleted, map[string]string{"first": StepCompleted, "left": StepCompleted, "right": StepCompleted, "meet": StepCompleted})
}

func TestAFailedBranchStopsTheOther(t *testing.T) {
	w := newWorld(t, branches)
	run := w.start("two.branches", nil)
	w.answer(Own, "first", said)
	right := w.claim("mint", "right")
	w.answer(Own, "left", Outcome{Error: "broke"})
	w.went(run, RunFailed, map[string]string{"first": StepCompleted, "left": StepFailed, "right": StepCancelled})
	if err := w.svc.Heard(t.Context(), "mint", right.ID, right.Attempt); !errors.Is(err, ErrStale) {
		t.Fatalf("the worker was not told to stop: %v", err)
	}
	if err := w.svc.Done(t.Context(), "mint", right.ID, right.Attempt, said); !errors.Is(err, ErrStale) {
		t.Fatalf("its answer was taken: %v", err)
	}
}

func TestAWorkerGoneSilentLosesItsStep(t *testing.T) {
	w := newWorld(t, unlabelled, branches)
	compare := w.start("drift.watch", prod())
	lost := w.claim("atlas", "compare")
	charge := w.start("two.branches", nil)
	w.answer(Own, "first", said)
	w.claim("mint", "right")
	w.now = w.now.Add(50 * time.Second)
	w.must(w.svc.Beat(t.Context()))
	w.idle("atlas")
	w.now = w.now.Add(11 * time.Second)
	w.must(w.svc.Beat(t.Context()))

	// One that may be repeated is handed out again, and the first answer
	// is not taken any more.
	again := w.claim("atlas", "compare")
	if again.ID != lost.ID || again.Attempt != 2 {
		t.Fatalf("handed out as %+v", again)
	}
	if err := w.svc.Done(t.Context(), "atlas", lost.ID, lost.Attempt, found(9)); !errors.Is(err, ErrStale) {
		t.Fatalf("the answer of the first attempt: %v", err)
	}
	w.must(w.svc.Done(t.Context(), "atlas", again.ID, again.Attempt, found(0)))
	w.went(compare, RunRunning, map[string]string{"compare": StepCompleted, "tell": StepSkipped, "all_clear": StepRunning})

	// One that may not has failed: it may have charged the account.
	w.idle("mint")
	if r := w.went(charge, RunFailed, map[string]string{"first": StepCompleted, "left": StepCancelled, "right": StepFailed}); !strings.Contains(r.Error, "not known whether the step was done") {
		t.Fatal(r.Error)
	}
}

func TestAStepWhoseTimeIsUpSaysWhy(t *testing.T) {
	for _, tc := range []struct {
		why   string
		setup func(w *world)
	}{
		{"no worker of atlas labelled site=fra-1 is online", func(w *world) {
			w.must(w.svc.Here(t.Context(), Worker{Owner: "atlas", Name: "a", Labels: []string{"mail"}}))
		}},
		{"no worker of atlas labelled site=fra-1 took it", func(w *world) {
			w.now = w.now.Add(4*time.Minute + 50*time.Second)
			w.must(w.svc.Here(t.Context(), Worker{Owner: "atlas", Name: "a", Labels: []string{"site=fra-1"}}))
			w.now = w.now.Add(-4*time.Minute - 50*time.Second)
		}},
		{"no answer came in its time", func(w *world) {
			s, err := w.svc.Claim(t.Context(), "atlas", "a", []string{"site=fra-1"})
			w.must(err)
			w.now = w.now.Add(4*time.Minute + 50*time.Second)
			w.must(w.svc.Heard(t.Context(), "atlas", s.ID, s.Attempt))
			w.now = w.now.Add(-4*time.Minute - 50*time.Second)
		}},
	} {
		w := newWorld(t, drift)
		run := w.start("drift.watch", prod())
		w.idle("atlas")
		tc.setup(w)
		w.now = w.now.Add(5 * time.Minute)
		w.must(w.svc.Beat(t.Context()))
		if r := w.went(run, RunFailed, map[string]string{"compare": StepFailed}); !strings.Contains(r.Error, tc.why) {
			t.Errorf("want %q, got %q", tc.why, r.Error)
		}
	}
}

func TestAProductHasOnlyItsOwn(t *testing.T) {
	w := newWorld(t, unlabelled)
	w.start("drift.watch", prod())
	w.idle("mint")
	s := w.claim("atlas", "compare")
	if err := w.svc.Done(t.Context(), "mint", s.ID, s.Attempt, found(0)); !errors.Is(err, ErrStale) {
		t.Errorf("mint answered atlas's step: %v", err)
	}
	if err := w.svc.Declare(t.Context(), "mint", []*Action{{Name: "atlas.estate.compare"}}); !errors.Is(err, ErrForbidden) {
		t.Errorf("mint declared atlas's action: %v", err)
	}
	if err := w.svc.Declare(t.Context(), Own, nil); !errors.Is(err, ErrForbidden) {
		t.Errorf("a product called backplane declared: %v", err)
	}
	if err := w.svc.Publish(t.Context(), "mint", uuid.New(), "atlas.estate.walked", nil); !errors.Is(err, ErrForbidden) {
		t.Errorf("mint told of atlas: %v", err)
	}
}

func TestAnEventStartsItsWorkflowOnceAndResumesWhatWaitsForIt(t *testing.T) {
	w := newWorld(t, unlabelled)
	walked := events.Envelope{EventID: uuid.New(), EventType: "atlas.estate.walked", Payload: map[string]any{"site": "fra", "where": map[string]any{"environment": "PROD"}}}
	w.must(w.svc.Take(t.Context(), events.Envelope{EventID: uuid.New(), EventType: "atlas.estate.walked", Payload: map[string]any{"site": "lab"}}))
	for range 2 {
		w.must(w.svc.Take(t.Context(), walked))
	}
	runs := w.runs()
	if len(runs) != 1 || !reflect.DeepEqual(runs[0].Args, map[string]any{"environment": "PROD", "team": "VM"}) || runs[0].Trigger != ByEvent {
		t.Fatalf("started %+v", runs)
	}
	w.answer("atlas", "compare", found(0))
	w.answer(Own, "all_clear", said)
	seen := func(env string) events.Envelope {
		return events.Envelope{EventID: uuid.New(), EventType: "atlas.drift.seen", Payload: map[string]any{"environment": env}}
	}
	w.must(w.svc.Take(t.Context(), seen("TEST")))
	w.went(&runs[0], RunWaiting, map[string]string{"compare": StepCompleted, "tell": StepSkipped, "all_clear": StepCompleted, "done": StepWaiting})
	w.must(w.svc.Take(t.Context(), seen("PROD")))
	w.went(&runs[0], RunCompleted, map[string]string{"compare": StepCompleted, "tell": StepSkipped, "all_clear": StepCompleted, "done": StepCompleted})
}

func TestOneWorkflowFollowsAnotherButNotForEver(t *testing.T) {
	after := strings.Replace(file("  args: { type: object, properties: { who: {} } }\n  triggers:\n    - { type: mq, routing_key: workflow.run.completed, match: { workflow: two.branches }, args_from_payload: { who: steps.first.result.message } }\n  steps:\n"+echoes+" }"), "one.step", "after.it", 1)
	w := newWorld(t, branches, after)
	w.start("two.branches", nil)
	w.answer(Own, "first", said)
	w.answer(Own, "left", said)
	w.answer("mint", "right", said)
	w.broker.away = true
	w.answer(Own, "meet", said)
	if len(w.broker.told) != 0 {
		t.Fatal("told with the broker away")
	}
	w.broker.away = false
	w.must(w.svc.Beat(t.Context()))
	if len(w.broker.told) != 1 || w.broker.told[0].EventType != "workflow.run.completed" {
		t.Fatalf("told %+v", w.broker.told)
	}
	told := w.broker.told[0]
	payload, _ := plain(told.Payload)
	told.Payload = payload.(map[string]any)
	w.must(w.svc.Take(t.Context(), told))
	next := w.claim(Own, "a")
	run, _, err := w.svc.Run(t.Context(), next.RunID, Everyone)
	if err != nil || run.Chain != 1 || run.Args["who"] != "ok" {
		t.Fatalf("followed by %+v (%v)", run, err)
	}
	told.EventID, told.Payload["chain"] = uuid.New(), 16.0
	w.must(w.svc.Take(t.Context(), told))
	w.idle(Own)
}

func TestAScheduleStartsOneRunHoweverManyMomentsWereMissed(t *testing.T) {
	w := newWorld(t, strings.Replace(unlabelled, `cron: "0 5 * * *"`, "every: 15m", 1))
	beat := func(d time.Duration, want int) {
		t.Helper()
		w.now = w.now.Add(d)
		w.must(w.svc.Beat(t.Context()))
		if got := len(w.runs()); got != want {
			t.Fatalf("%s later there are %d runs, want %d", d, got, want)
		}
	}
	beat(0, 0)
	beat(5*time.Minute, 0)
	beat(10*time.Minute, 1)
	if at := w.runs()[0].Args["_scheduled_at"]; at != "2026-12-01T10:15:00Z" {
		t.Fatalf("it was due at %v", at)
	}
	beat(0, 1)
	beat(2*time.Hour, 2)
}

func TestAPersonDecidesForAStepThatWaitsOnce(t *testing.T) {
	w := newWorld(t, unlabelled)
	for _, approved := range []bool{true, false} {
		run := w.start("drift.watch", prod())
		w.answer("atlas", "compare", found(0))
		w.answer(Own, "all_clear", said)
		_, steps, err := w.svc.Run(t.Context(), run.ID, Everyone)
		w.must(err)
		waits := steps[3].ID
		w.must(w.svc.Decide(t.Context(), waits, "anna", approved, Everyone))
		if err := w.svc.Decide(t.Context(), waits, "bob", !approved, Everyone); !errors.Is(err, ErrOver) {
			t.Fatalf("decided twice: %v", err)
		}
		run, steps, err = w.svc.Run(t.Context(), run.ID, Everyone)
		w.must(err)
		if approved && (run.Status != RunCompleted || steps[3].Result["by"] != "anna") || !approved && (run.Status != RunFailed || run.Error != "step done: refused by anna") {
			t.Fatalf("approved %v: %s %q %v", approved, run.Status, run.Error, steps[3].Result)
		}
	}
}

func TestOnlyAProductTheRunIsShownToDecidesForItsStep(t *testing.T) {
	w := newWorld(t, unlabelled)
	run := w.start("drift.watch", prod())
	w.answer("atlas", "compare", found(0))
	w.answer(Own, "all_clear", said)
	_, steps, err := w.svc.Run(t.Context(), run.ID, Everyone)
	w.must(err)
	waits := steps[3].ID
	if _, _, err := w.svc.Run(t.Context(), run.ID, Viewer{Product: "mint"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mint read atlas's run: %v", err)
	}
	if err := w.svc.Decide(t.Context(), waits, "bob", true, Viewer{Product: "mint"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mint decided for atlas's step: %v", err)
	}
	w.must(w.svc.Decide(t.Context(), waits, "anna", true, Viewer{Product: "atlas"}))
	if run, _, err := w.svc.Run(t.Context(), run.ID, Viewer{Product: "atlas"}); err != nil || run.Status != RunCompleted {
		t.Fatalf("atlas's own decision: %v %v", run, err)
	}
}

func TestAStoppedRunLetsItsStepsGo(t *testing.T) {
	w := newWorld(t, unlabelled)
	run := w.start("drift.watch", prod())
	s := w.claim("atlas", "compare")
	_, err := w.svc.Cancel(t.Context(), run.ID, "anna", Everyone)
	w.must(err)
	if err := w.svc.Done(t.Context(), "atlas", s.ID, s.Attempt, found(1)); !errors.Is(err, ErrStale) {
		t.Fatalf("its answer was taken: %v", err)
	}
	w.went(run, RunCancelled, map[string]string{"compare": StepCancelled})
	if _, err := w.svc.Cancel(t.Context(), run.ID, "anna", Everyone); !errors.Is(err, ErrOver) {
		t.Fatalf("stopped twice: %v", err)
	}
}

func TestARunIsNotStartedWhereItCannotRun(t *testing.T) {
	w := newWorld(t, unlabelled, file("  steps:\n    - { name: a, engine: nobody, action: home }"), "workflow: 7")
	for name, want := range map[string]error{"no.such": ErrNotFound, "drift.watch": ErrUnfit, "one.step": ErrBroken, "c": ErrBroken} {
		if _, _, err := w.svc.Start(t.Context(), Start{Workflow: name, Trigger: ByHand}); !errors.Is(err, want) {
			t.Errorf("%s: want %v, got %v", name, want, err)
		}
	}
	if len(w.runs()) != 0 {
		t.Fatal("a run was kept")
	}
}

func TestARunGoesOnByTheFileItBeganWith(t *testing.T) {
	w := newWorld(t, branches)
	run := w.start("two.branches", nil)
	w.write("a.yaml", strings.ReplaceAll(strings.Replace(branches, "version: 1\n  schema", "version: 2\n  schema", 1), "left", "west"))
	w.must(w.svc.d.Catalog.Reload())
	w.answer(Own, "first", said)
	w.answer(Own, "left", said)
	if r, _, _ := w.svc.Run(t.Context(), run.ID, Everyone); r.Version != 1 {
		t.Fatalf("it runs by version %d", r.Version)
	}
}

func TestTheSameCauseStartsOneRun(t *testing.T) {
	w := newWorld(t, branches)
	first, started, err := w.svc.Start(t.Context(), Start{Workflow: "two.branches", Trigger: ByHand, Cause: "atlas:report-1"})
	w.must(err)
	second, again, err := w.svc.Start(t.Context(), Start{Workflow: "two.branches", Trigger: ByHand, Cause: "atlas:report-1"})
	w.must(err)
	if !started || again || first.ID != second.ID {
		t.Fatalf("started %v then %v: %s, %s", started, again, first.ID, second.ID)
	}
}

type callArgs struct {
	Token string `json:"token"`
}

type callResult struct {
	Said string `json:"said"`
}

func TestTheWorkerFillsSecretsInAndTheHistoryHasOnlyTheirNames(t *testing.T) {
	w := newWorld(t, file("  steps:\n    - { name: a, engine: shop, action: call, args: { token: \"${secrets.shop}\" }, next: [b] }\n    - { name: b, engine: shop, action: call, args: { token: \"\" } }"))
	reg := registry.New()
	registry.MustRegister(reg, "shop", "call", true, func(a callArgs, _ registry.ActionContext) (callResult, error) {
		if a.Token == "" {
			panic("no token")
		}
		return callResult{Said: "hello " + a.Token}, nil
	}, registry.Outside, registry.WithSecrets)
	w.must(w.svc.DeclareOwn(t.Context(), reg))
	x := &Executor{Service: w.svc, Actions: reg, Secrets: map[string]string{"shop": "s3cret"}, Name: "w", Log: slog.New(slog.DiscardHandler)}
	run := w.start("one.step", nil)
	ahead := time.Now().Add(time.Hour)
	for _, name := range []string{"a", "b"} {
		s := w.claim(Own, name)
		s.Deadline = &ahead
		x.carryOut(context.WithoutCancel(t.Context()), s)
	}
	r, steps, err := w.svc.Run(t.Context(), run.ID, Everyone)
	w.must(err)
	if steps[0].Args["token"] != "${secrets.shop}" || steps[0].Result["said"] != "hello ${secrets.shop}" {
		t.Fatalf("kept as %v → %v", steps[0].Args, steps[0].Result)
	}
	if r.Status != RunFailed || r.Error != "step b: shop.call broke down" {
		t.Fatalf("a worker whose action panicked left the run %s: %s", r.Status, r.Error)
	}
}

// A product's screens show what came in its cartridge, whosever customer it
// is for; what the platform lives by is shown to those who ask for all.
func TestAWorkflowIsShownToTheProductWhoseCartridgeItCameIn(t *testing.T) {
	w := newWorld(t)
	const file = "workflow:\n  name: %s\n  version: 1\n  schema_version: 1\n  steps:\n    - { name: say, engine: noop, action: echo, args: { message: hi } }\n"
	for name, at := range map[string]string{
		"ours":     "shared/products/atlas",
		"theirs":   "clients/acme/products/atlas",
		"platform": "shared/platform",
		"mints":    "shared/products/mint",
	} {
		dir := filepath.Join(w.root, at, "workflows")
		w.must(os.MkdirAll(dir, 0o755))
		w.must(os.WriteFile(filepath.Join(dir, name+".yaml"), fmt.Appendf(nil, file, name), 0o600))
	}
	w.must(w.svc.d.Catalog.Reload())

	for product, want := range map[string][]string{"atlas": {"ours", "theirs"}, "": {"mints", "ours", "platform", "theirs"}} {
		list, err := w.svc.List(t.Context(), product)
		w.must(err)
		got := []string{}
		for _, l := range list {
			got = append(got, l.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("shown to %q = %v, want %v", product, got, want)
		}
	}
	if f, _ := w.svc.d.Catalog.Get("theirs"); f.Cartridge != "acme.products.atlas" || f.File != "clients/acme/products/atlas/workflows/theirs.yaml" {
		t.Errorf("theirs = %s at %s", f.Cartridge, f.File)
	}
}
