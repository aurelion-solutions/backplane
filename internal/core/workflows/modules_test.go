// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"errors"
	"testing"
)

// knownModules opens one module, lab, with its password.
type knownModules struct{}

func (knownModules) Open(_ context.Context, ref string) (map[string]any, error) {
	if ref != "lab" {
		return nil, errors.New("not found")
	}
	return map[string]any{"code": "lab", "config": map[string]any{"url": "http://lab", "password": "s3cret"}}, nil
}

const plays = "  args: { type: object, properties: { stand: { type: string } } }\n  steps:\n    - { name: play, engine: mint, action: play, args: { stand: \"${args.stand}\" } }"

func TestAProductsWorkerIsGivenTheModuleAndTheRunKeepsOnlyItsName(t *testing.T) {
	w := newWorld(t, file(plays))
	w.svc.d.Modules = knownModules{}
	w.must(w.svc.Declare(t.Context(), "mint", []*Action{{Name: "mint.play", Opens: []string{"stand"}}}))
	run := w.start("one.step", map[string]any{"stand": "lab"})

	s := w.claim("mint", "play")

	module, _ := s.Args["stand"].(map[string]any)
	if config, _ := module["config"].(map[string]any); config["password"] != "s3cret" {
		t.Fatalf("the worker was given %v, want the module with its password", s.Args)
	}
	_, steps, err := w.svc.Run(t.Context(), run.ID, Everyone)
	w.must(err)
	if steps[0].Args["stand"] != "lab" {
		t.Fatalf("the run keeps %v, want only the module's name", steps[0].Args)
	}
}

func TestAStepWhoseModuleCannotBeOpenedFailsAndIsNotHandedOut(t *testing.T) {
	w := newWorld(t, file(plays))
	w.svc.d.Modules = knownModules{}
	w.must(w.svc.Declare(t.Context(), "mint", []*Action{{Name: "mint.play", Opens: []string{"stand"}}}))
	run := w.start("one.step", map[string]any{"stand": "jira"})

	w.idle("mint")

	r := w.went(run, RunFailed, map[string]string{"play": StepFailed})
	if r.Error != "step play: stand: the module jira: not found" {
		t.Fatalf("the run says %q", r.Error)
	}
}

func TestAnActionOpensOnlyArgsItNamesOnce(t *testing.T) {
	w := newWorld(t)
	for _, opens := range [][]string{{"Stand"}, {"stand", "stand"}} {
		if err := w.svc.Declare(t.Context(), "mint", []*Action{{Name: "mint.play", Opens: opens}}); !errors.Is(err, ErrUnfit) {
			t.Errorf("declared an action that opens %v: %v", opens, err)
		}
	}
}
