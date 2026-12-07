// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package keepfiles

import (
	"context"
	"errors"
	"fmt"

	"github.com/aurelion-solutions/backplane/internal/core/orchestrator/registry"
	"github.com/uptrace/bun"
)

// Lake is what the action needs of the storage: the records of a batch.
type Lake interface {
	ReadBatch(ctx context.Context, storageKey string) ([]map[string]any, error)
}

// Files is what the action needs of the files slice.
type Files interface {
	Keep(ctx context.Context, db bun.IDB, records []map[string]any) (kept, refused int, err error)
}

// Deps are the action's collaborators.
type Deps struct {
	Lake  Lake
	Files Files
}

// Args is the input contract of connectors.keep_files.
type Args struct {
	BatchID string `json:"batch_id"`
	Source  string `json:"source"`
	LakeRef string `json:"lake_ref"`
}

// Result is the output contract of connectors.keep_files.
type Result struct {
	Read int `json:"read"`
	// Kept is how many messages were new.
	Kept int `json:"kept"`
	// Refused is how many records held no message an agent signed.
	Refused int `json:"refused"`
}

// New builds the handler.
func New(deps Deps) registry.Handler[Args, Result] {
	return func(args Args, ctx registry.ActionContext) (Result, error) {
		if args.LakeRef == "" {
			return Result{}, errors.New("connectors.keep_files: empty lake_ref")
		}
		rows, err := deps.Lake.ReadBatch(ctx.Ctx, args.LakeRef)
		if err != nil {
			return Result{}, fmt.Errorf("connectors.keep_files: read lake %q: %w", args.LakeRef, err)
		}
		records := make([]map[string]any, 0, len(rows))
		for _, row := range rows {
			if payload, ok := row["payload"].(map[string]any); ok {
				records = append(records, payload)
			}
		}
		kept, refused, err := deps.Files.Keep(ctx.Ctx, ctx.Tx, records)
		if err != nil {
			return Result{}, fmt.Errorf("connectors.keep_files: %w", err)
		}
		if refused > 0 {
			ctx.Log.Warn("connectors.keep_files: records refused", "batch_id", args.BatchID, "refused", refused)
		}
		return Result{Read: len(rows), Kept: kept, Refused: refused + len(rows) - len(records)}, nil
	}
}

// Register wires connectors.keep_files into r. It is idempotent: a
// message already kept is left as it is.
func Register(r *registry.Registry, deps Deps) {
	registry.MustRegister[Args, Result](r, "connectors", "keep_files", true, New(deps))
}
