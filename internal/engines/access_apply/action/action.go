// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package action is the workflow actions access_apply.run, which carries
// out a plan, and access_apply.due, which does what waited for its day.
package action

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/engines/access_apply"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
)

// RunArgs of access_apply.run.
type RunArgs struct {
	Plan string `json:"plan" jsonschema:"description=The plan to carry out; one that takes access away must have been approved"`
}

// Result counts the items. Later wait for their day.
type Result struct {
	Plans   int `json:"plans"`
	Done    int `json:"done"`
	Dropped int `json:"dropped"`
	Later   int `json:"later"`
}

// DueArgs of access_apply.due: there are none.
type DueArgs struct{}

// Register adds both. They are repeatable: what is done is seen to be
// done and not done again.
func Register(r *registry.Registry, engine *access_apply.Engine) {
	registry.MustRegister(r, "access_apply", "run", true, func(args RunArgs, ctx registry.ActionContext) (Result, error) {
		id, err := uuid.Parse(args.Plan)
		if err != nil {
			return Result{}, fmt.Errorf("plan %q is not a UUID", args.Plan)
		}
		p, err := engine.Run(ctx.Ctx, id)
		if err != nil {
			return Result{}, err
		}
		return count([]*access_plans.Plan{p})
	}, registry.Outside)
	registry.MustRegister(r, "access_apply", "due", true, func(_ DueArgs, ctx registry.ActionContext) (Result, error) {
		plans, err := engine.RunDue(ctx.Ctx)
		if err != nil {
			return Result{}, err
		}
		return count(plans)
	}, registry.Outside)
}

// count sums the plans up. An item that failed fails the step, with why.
func count(plans []*access_plans.Plan) (Result, error) {
	out := Result{Plans: len(plans)}
	var failed []string
	for _, p := range plans {
		for _, i := range p.Items {
			switch {
			case i.Status == access_plans.ItemDone:
				out.Done++
			case i.Status == access_plans.ItemDropped:
				out.Dropped++
			case i.Status == access_plans.ItemFailed:
				failed = append(failed, fmt.Sprintf("%s %s in %s: %s", i.Operation, i.Username, i.ApplicationName, i.Note))
			case !i.Due(time.Now()):
				out.Later++
			}
		}
	}
	if len(failed) > 0 {
		return out, errors.New(strings.Join(failed, "; "))
	}
	return out, nil
}
