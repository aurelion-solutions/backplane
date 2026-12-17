// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package actions ships the actions labels.set and labels.remove: labels
// put on the estate's objects, and taken off.
package actions

import (
	"context"

	"github.com/aurelion-solutions/backplane/internal/core/workflows/registry"
	"github.com/aurelion-solutions/backplane/internal/inventory/estate"
)

// Estate is *estate.Service.
type Estate interface {
	Relabel(ctx context.Context, ids []string, change estate.Relabeling) ([]string, error)
}

// SetArgs are the objects, by id, and the labels put on each.
type SetArgs struct {
	Objects []string          `json:"objects"`
	Labels  map[string]string `json:"labels" jsonschema:"minProperties=1"`
}

// RemoveArgs are the objects, by id, and the keys taken off each.
type RemoveArgs struct {
	Objects []string `json:"objects"`
	Keys    []string `json:"keys" jsonschema:"minItems=1"`
}

// Result counts the objects that changed: one that stood so already did
// not.
type Result struct {
	Objects int `json:"objects"`
	Changed int `json:"changed"`
}

// Register hooks the actions up.
func Register(r *registry.Registry, e Estate) {
	relabel := func(ctx registry.ActionContext, ids []string, change estate.Relabeling) (Result, error) {
		changed, err := e.Relabel(ctx.Ctx, ids, change)
		return Result{Objects: len(ids), Changed: len(changed)}, err
	}
	registry.MustRegister(r, "labels", "set", true, func(a SetArgs, ctx registry.ActionContext) (Result, error) {
		return relabel(ctx, a.Objects, estate.Relabeling{Set: a.Labels})
	}, registry.Outside)
	registry.MustRegister(r, "labels", "remove", true, func(a RemoveArgs, ctx registry.ActionContext) (Result, error) {
		return relabel(ctx, a.Objects, estate.Relabeling{Remove: a.Keys})
	}, registry.Outside)
}
