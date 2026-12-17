// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package action is the workflow action access_plan.plan.
package action

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/engines/access_plan"
)

// Args of access_plan.plan.
type Args struct {
	PrincipalID string `json:"principal_id" jsonschema:"description=Whose accounts are planned"`
}

// Result of access_plan.plan. Items counts all there is to do, Later
// those of them that wait for their day.
type Result struct {
	Plan          string   `json:"plan"`
	NeedsApproval bool     `json:"needs_approval"`
	Items         int      `json:"items"`
	Later         int      `json:"later"`
	LeftOut       []string `json:"left_out"`
}

// Register adds the action. It is repeatable: a step handed out again
// finds the plan it made.
func Register(r *registry.Registry, engine *access_plan.Engine) {
	registry.MustRegister(r, "access_plan", "plan", true, func(args Args, ctx registry.ActionContext) (Result, error) {
		id, err := uuid.Parse(args.PrincipalID)
		if err != nil {
			return Result{}, fmt.Errorf("principal_id %q is not a UUID", args.PrincipalID)
		}
		p, err := engine.Plan(ctx.Ctx, id, ctx.StepID.String())
		if err != nil {
			return Result{}, err
		}
		out := Result{Plan: p.ID.String(), NeedsApproval: p.NeedsApproval, Items: len(p.Items), LeftOut: p.LeftOut}
		for _, i := range p.Items {
			if i.NotBefore != nil && i.NotBefore.After(time.Now()) {
				out.Later++
			}
		}
		return out, nil
	}, registry.Outside)
}
