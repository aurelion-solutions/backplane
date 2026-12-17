// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package actions ships the actions incidents.keep, incidents.move and
// incidents.update: what a workflow does to the incidents it keeps under
// keys of its own.
package actions

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/inventory/incidents"
)

// by is who a workflow's changes are kept as.
const by = "workflow"

// Incidents is *incidents.Service.
type Incidents interface {
	Keep(ctx context.Context, tenantID uuid.UUID, product string, in incidents.KeepPayload) (incidents.Kept, error)
	MoveKeyed(ctx context.Context, tenantID uuid.UUID, product string, in incidents.MoveKeyedPayload) (*incidents.Incident, bool, error)
	PatchKeyed(ctx context.Context, tenantID uuid.UUID, product string, in incidents.PatchKeyedPayload) (*incidents.Incident, error)
}

// Object is one an incident is about, and what is off about it.
type Object struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
	Off  string `json:"off,omitempty"`
}

// Incident is one kept under a key: opened when something is wrong and
// none is open, its objects made those given, closed when none is.
type Incident struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Team        string   `json:"team,omitempty"`
	Assignee    string   `json:"assignee,omitempty"`
	Objects     []Object `json:"objects"`
}

// Close is how one is closed: the stage, when not the first closed one,
// and what the way there asks.
type Close struct {
	To      string            `json:"to,omitempty"`
	Answers map[string]string `json:"answers,omitempty"`
}

// KeepArgs are a product's incidents brought up to date. With a prefix,
// every key stands after it and a colon.
type KeepArgs struct {
	Product   string     `json:"product" jsonschema:"minLength=1"`
	KeyPrefix string     `json:"key_prefix,omitempty"`
	Incidents []Incident `json:"incidents" jsonschema:"maxItems=50"`
	Close     *Close     `json:"close,omitempty"`
}

// Kept is what became of one.
type Kept struct {
	Key     string `json:"key"`
	Number  string `json:"number"`
	Did     string `json:"did"`
	Objects int    `json:"objects"`
	LeftOut int    `json:"left_out"`
	Why     string `json:"why"`
}

// KeepResult is what became of them.
type KeepResult struct {
	Opened    int    `json:"opened"`
	Changed   int    `json:"changed"`
	Closed    int    `json:"closed"`
	NotClosed int    `json:"not_closed"`
	Incidents []Kept `json:"incidents"`
}

// MoveArgs take the newest incident of a key to a stage, told what the way
// there asks.
type MoveArgs struct {
	Product string            `json:"product" jsonschema:"minLength=1"`
	Key     string            `json:"key"`
	To      string            `json:"to"`
	Answers map[string]string `json:"answers,omitempty"`
}

// MoveResult says where it is; moved is false when it was there.
type MoveResult struct {
	Number string `json:"number"`
	Stage  string `json:"stage"`
	Moved  bool   `json:"moved"`
}

// UpdateArgs change the newest incident of a key: what is left out stays,
// an empty team or assignee takes it off.
type UpdateArgs struct {
	Product     string  `json:"product" jsonschema:"minLength=1"`
	Key         string  `json:"key"`
	Description *string `json:"description,omitempty"`
	Team        *string `json:"team,omitempty"`
	Assignee    *string `json:"assignee,omitempty"`
}

// UpdateResult is the incident's number.
type UpdateResult struct {
	Number string `json:"number"`
}

// Register hooks the actions up. Done twice, each finds nothing more to
// change.
func Register(r *registry.Registry, svc Incidents, tenant uuid.UUID) {
	a := actions{svc, tenant}
	registry.MustRegister(r, "incidents", "keep", true, a.keep, registry.Outside)
	registry.MustRegister(r, "incidents", "move", true, a.move, registry.Outside)
	registry.MustRegister(r, "incidents", "update", true, a.update, registry.Outside)
}

type actions struct {
	svc    Incidents
	tenant uuid.UUID
}

// keep brings each up to date; one that fails leaves the others to be
// done, and is named at the end.
func (a actions) keep(in KeepArgs, ctx registry.ActionContext) (KeepResult, error) {
	out := KeepResult{Incidents: []Kept{}}
	var failed error
	seen := map[string]bool{}
	for _, i := range in.Incidents {
		if seen[i.Key] {
			return out, fmt.Errorf("it names the key %s twice", i.Key)
		}
		seen[i.Key] = true
	}
	for _, i := range in.Incidents {
		p := incidents.KeepPayload{Key: i.Key, Title: i.Title, Description: i.Description, Team: i.Team, Assignee: i.Assignee, By: by}
		if in.KeyPrefix != "" {
			p.Key = in.KeyPrefix + ":" + i.Key
		}
		if in.Close != nil {
			p.Close = incidents.ClosePayload{To: in.Close.To, Answers: in.Close.Answers}
		}
		for _, o := range i.Objects {
			p.Objects = append(p.Objects, incidents.KeptObject{ID: o.ID, Name: o.Name, Off: o.Off})
		}
		kept, err := a.svc.Keep(ctx.Ctx, a.tenant, in.Product, p)
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("%s: %w", p.Key, err))
			continue
		}
		switch kept.Did {
		case incidents.DidOpen:
			out.Opened++
		case incidents.DidChange:
			out.Changed++
		case incidents.DidClose:
			out.Closed++
		case incidents.DidNotClose:
			out.NotClosed++
		}
		out.Incidents = append(out.Incidents, Kept{Key: p.Key, Number: kept.Number, Did: kept.Did, Objects: len(i.Objects), LeftOut: kept.LeftOut, Why: kept.Why})
	}
	return out, failed
}

func (a actions) move(in MoveArgs, ctx registry.ActionContext) (MoveResult, error) {
	i, moved, err := a.svc.MoveKeyed(ctx.Ctx, a.tenant, in.Product, incidents.MoveKeyedPayload{Key: in.Key, To: in.To, Answers: in.Answers, By: by})
	if err != nil {
		return MoveResult{}, err
	}
	return MoveResult{Number: i.Number, Stage: i.Stage, Moved: moved}, nil
}

func (a actions) update(in UpdateArgs, ctx registry.ActionContext) (UpdateResult, error) {
	given := func(s *string) incidents.Given {
		if s == nil {
			return incidents.Given{}
		}
		return incidents.Given{Set: true, Value: *s}
	}
	if in.Description == nil && in.Team == nil && in.Assignee == nil {
		return UpdateResult{}, errors.New("it changes nothing: give a description, a team or an assignee")
	}
	i, err := a.svc.PatchKeyed(ctx.Ctx, a.tenant, in.Product, incidents.PatchKeyedPayload{
		Key: in.Key, Description: in.Description, Team: given(in.Team), Assignee: given(in.Assignee), By: by,
	})
	if err != nil {
		return UpdateResult{}, err
	}
	return UpdateResult{Number: i.Number}, nil
}
