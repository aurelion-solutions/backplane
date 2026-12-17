// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package actions

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/inventory/incidents"
)

type keeper struct{ asked []incidents.KeepPayload }

func (k *keeper) Keep(_ context.Context, _ uuid.UUID, product string, in incidents.KeepPayload) (incidents.Kept, error) {
	k.asked = append(k.asked, in)
	if product != "atlas" || in.Team == "Nobody" {
		return incidents.Kept{}, errors.New("there is no team Nobody")
	}
	if len(in.Objects) == 0 {
		return incidents.Kept{Number: "INC-1", Did: incidents.DidClose}, nil
	}
	return incidents.Kept{Number: "INC-2", Did: incidents.DidOpen}, nil
}

func (k *keeper) MoveKeyed(context.Context, uuid.UUID, string, incidents.MoveKeyedPayload) (*incidents.Incident, bool, error) {
	return nil, false, nil
}

func (k *keeper) PatchKeyed(_ context.Context, _ uuid.UUID, _ string, in incidents.PatchKeyedPayload) (*incidents.Incident, error) {
	if in.Description != nil || !in.Team.Set || in.Team.Value != "" || in.Assignee.Set {
		return nil, errors.New("asked for more than it was given")
	}
	return &incidents.Incident{Number: "INC-3"}, nil
}

func TestKeepBringsEachUpToDateAndNamesTheOneThatFailed(t *testing.T) {
	k := &keeper{}
	r := registry.New()
	Register(r, k, uuid.Nil)
	incident := func(key, team string, objects ...any) map[string]any {
		return map[string]any{"key": key, "title": key, "team": team, "objects": append([]any{}, objects...)}
	}
	args := map[string]any{"product": "atlas", "key_prefix": "goal:1", "incidents": []any{
		incident("vm", "", map[string]any{"id": "vm/1", "off": "old"}), incident("rest", ""),
	}}
	ctx := registry.ActionContext{Ctx: t.Context()}
	got, err := r.Dispatch("incidents", "keep", args, ctx)
	if err != nil || got["opened"] != 1.0 || got["closed"] != 1.0 || k.asked[0].Key != "goal:1:vm" || k.asked[0].Objects[0].Off != "old" {
		t.Fatalf("got %v (%v), asked %+v", got, err, k.asked)
	}
	k.asked = nil
	args["incidents"] = []any{incident("bad", "Nobody"), incident("good", "")}
	_, err = r.Dispatch("incidents", "keep", args, ctx)
	if err == nil || !strings.Contains(err.Error(), "goal:1:bad: there is no team Nobody") || len(k.asked) != 2 {
		t.Fatalf("failed with %v after %d", err, len(k.asked))
	}
}

func TestUpdateLeavesWhatItIsNotGivenAndTakesOffWhatIsEmpty(t *testing.T) {
	r := registry.New()
	Register(r, &keeper{}, uuid.Nil)
	got, err := r.Dispatch("incidents", "update", map[string]any{"product": "atlas", "key": "k", "team": ""}, registry.ActionContext{Ctx: t.Context()})
	if err != nil || got["number"] != "INC-3" {
		t.Fatalf("got %v (%v)", got, err)
	}
}
