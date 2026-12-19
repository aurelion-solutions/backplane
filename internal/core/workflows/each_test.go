// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// eachTest plays and checks each test, two at once, and then judges them all.
const eachTest = `  args: { type: object, properties: { tests: { type: array } } }
  steps:
    - name: each
      type: for_each
      items: "${args.tests}"
      at_once: 2
      steps:
        - { name: play, engine: mint, action: play, args: { test: "${item}" }, next: [check] }
        - { name: check, engine: mint, action: check, args: { trial: "${steps.play.result.trial}" } }
      next: [judge]
    - { name: judge, engine: mint, action: judge, args: { items: "${steps.each.result.items}" } }
`

func eachWorld(t *testing.T) *world {
	w := newWorld(t, file(eachTest))
	w.must(w.svc.Declare(t.Context(), "mint", []*Action{{Name: "mint.play"}, {Name: "mint.check"}, {Name: "mint.judge"}}))
	return w
}

// done answers a step that was handed out, a second later.
func (w *world) done(s *StepRun, o Outcome) {
	w.t.Helper()
	w.now = w.now.Add(time.Second)
	w.must(w.svc.Done(w.t.Context(), s.Owner, s.ID, s.Attempt, o))
}

func TestAnItemGoesOnToItsNextStepWithoutWaitingForTheOthersAndNoMoreThanAtOnceAreUnderWay(t *testing.T) {
	w := eachWorld(t)
	run := w.start("one.step", map[string]any{"tests": []any{"t1", "t2", "t3"}})

	first, second := w.claim("mint", "play"), w.claim("mint", "play")
	w.idle("mint")
	w.done(first, Outcome{OK: true, Result: map[string]any{"trial": "of " + first.Args["test"].(string)}})

	check := w.claim("mint", "check")
	if check.Args["trial"] != "of "+first.Args["test"].(string) {
		t.Fatalf("the check was given %v, want the trial its own item played", check.Args)
	}
	w.idle("mint")
	w.done(check, Outcome{OK: true, Result: map[string]any{"verdict": "pass"}})

	third := w.claim("mint", "play")
	for _, s := range []*StepRun{second, third} {
		w.done(s, Outcome{OK: true, Result: map[string]any{"trial": "of " + s.Args["test"].(string)}})
		w.done(w.claim("mint", "check"), Outcome{OK: true, Result: map[string]any{"verdict": "fail"}})
	}

	judge := w.claim("mint", "judge")
	items, _ := judge.Args["items"].([]any)
	got := []any{}
	for _, it := range items {
		got = append(got, it.(map[string]any)["item"])
	}
	if !reflect.DeepEqual(got, []any{"t1", "t2", "t3"}) {
		t.Fatalf("the judge was given the items %v, want them in the order of the list", got)
	}
	w.done(judge, Outcome{OK: true, Result: map[string]any{}})
	w.went(run, RunCompleted, map[string]string{"each": StepCompleted, "play": StepCompleted, "check": StepCompleted, "judge": StepCompleted})
}

func TestAFailedStepOfAnItemEndsTheRunAndSaysWhichItem(t *testing.T) {
	w := eachWorld(t)
	run := w.start("one.step", map[string]any{"tests": []any{"t1"}})

	w.done(w.claim("mint", "play"), Outcome{Error: "the billing is silent"})

	r := w.went(run, RunFailed, map[string]string{"each": StepCancelled, "play": StepFailed})
	if r.Error != "step play of item 1: the billing is silent" {
		t.Fatalf("the run says %q", r.Error)
	}
	w.idle("mint")
}

func TestAnEmptyListGoesStraightOn(t *testing.T) {
	w := eachWorld(t)
	w.start("one.step", map[string]any{"tests": []any{}})

	if items, _ := w.claim("mint", "judge").Args["items"].([]any); len(items) != 0 {
		t.Fatalf("the judge was given %v, want no items", items)
	}
}

func TestAForEachIsCheckedAsTheStepsAroundIt(t *testing.T) {
	inner := "    - name: each\n      type: for_each\n      items: \"${args.tests}\"\n      steps:\n"
	args := "  args: { type: object, properties: { tests: { type: array } } }\n  steps:\n"
	for body, want := range map[string]string{
		args + "    - { name: a, engine: noop, action: echo, args: { x: \"${item}\" } }\n":                                                                        "read only in the steps of a for_each",
		args + inner + "        - { name: b, engine: noop, action: echo }\n        - { name: c, type: for_each, items: \"${args.tests}\", steps: [] }\n":          "not in another",
		args + inner + "        - { name: b, engine: noop, action: echo }\n    - { name: c, engine: noop, action: echo, args: { x: \"${steps.b.result.x}\" } }\n": "may not have run",
		args + inner + "        - { name: b, engine: noop, action: echo }\n    - { name: b, engine: noop, action: echo }\n":                                       "two steps are named b",
	} {
		if _, err := Parse([]byte(file(body))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s\nwas read with %v, want %q", body, err, want)
		}
	}
}
