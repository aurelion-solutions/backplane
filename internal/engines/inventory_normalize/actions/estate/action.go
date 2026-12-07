// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"fmt"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/orchestrator/registry"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	inventory "github.com/aurelion-solutions/backplane/internal/inventory/estate"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Tasks is what the action needs of the connector tasks: those that
// ended, and what was answered.
type Tasks interface {
	List(ctx context.Context, filter tasks.ListFilter) ([]*tasks.Task, error)
	Results(ctx context.Context, taskID uuid.UUID) ([]*tasks.Result, error)
}

// Estate is what the action needs of the estate slice.
type Estate interface {
	ReadTo(ctx context.Context, db bun.IDB) (time.Time, error)
	SetReadTo(ctx context.Context, db bun.IDB, to time.Time) error
	Landed(ctx context.Context, db bun.IDB, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	Land(ctx context.Context, db bun.IDB, in inventory.Landing) (inventory.Tally, error)
	Refuse(ctx context.Context, db bun.IDB, task uuid.UUID, why string) error
}

// Deps are the action's collaborators.
type Deps struct {
	Tasks  Tasks
	Estate Estate
}

// Args is the input contract of inventory_normalize.estate.
type Args struct {
	ScheduledAt string `json:"_scheduled_at,omitempty"`
}

// Result is the output contract of inventory_normalize.estate.
type Result struct {
	// Read is how many ended tasks the reading went over.
	Read int `json:"read"`
	// Landed is how many of them were taken in now.
	Landed int `json:"landed"`
	// Refused is how many held a report that could not be read.
	Refused int `json:"refused"`
}

// The operation whose report is objects; a sweep's is turned into some.
const collect = "collect"

// How many ended tasks one page asks for, and how many pages one run reads.
const (
	page  = 200
	pages = 5
)

// How far back of where the reading got to the next begins: a task is
// stamped as ended before the writing of it is over, so one written
// slowly may stand a little before the last one read.
const overlap = time.Minute

// New builds the handler.
func New(deps Deps) registry.Handler[Args, Result] {
	return func(_ Args, ctx registry.ActionContext) (Result, error) {
		var res Result
		since, err := deps.Estate.ReadTo(ctx.Ctx, ctx.Tx)
		if err != nil {
			return res, fmt.Errorf("inventory_normalize.estate: where the reading got to: %w", err)
		}
		if since.IsZero() {
			since = time.Unix(0, 0).UTC()
		}
		next := since
		for range pages {
			ended, err := deps.Tasks.List(ctx.Ctx, tasks.ListFilter{EndedSince: next.Add(-overlap), Limit: page})
			if err != nil {
				return res, fmt.Errorf("inventory_normalize.estate: ended tasks: %w", err)
			}
			ids := make([]uuid.UUID, 0, len(ended))
			for _, t := range ended {
				ids = append(ids, t.ID)
			}
			landed, err := deps.Estate.Landed(ctx.Ctx, ctx.Tx, ids)
			if err != nil {
				return res, fmt.Errorf("inventory_normalize.estate: landed tasks: %w", err)
			}
			from := next
			for _, t := range ended {
				if t.FinishedAt.After(next) {
					next = t.FinishedAt
				}
				if (t.Operation != collect && t.Operation != sweep) || landed[t.ID] {
					continue
				}
				res.Read++
				ok, err := land(ctx, deps, t)
				if err != nil {
					return res, err
				}
				if ok {
					res.Landed++
				} else {
					res.Refused++
				}
			}
			if len(ended) < page {
				break
			}
			// A full page that all ended in one instant would be read again for ever.
			if !next.After(from) {
				next = next.Add(overlap + time.Microsecond)
			}
		}
		if next.After(since) {
			if err := deps.Estate.SetReadTo(ctx.Ctx, ctx.Tx, next); err != nil {
				return res, fmt.Errorf("inventory_normalize.estate: keep where the reading got to: %w", err)
			}
		}
		return res, nil
	}
}

// land takes one task's ok reports in; false when one of them could
// not be read, and the task is recorded as refused.
func land(ctx registry.ActionContext, deps Deps, t *tasks.Task) (bool, error) {
	results, err := deps.Tasks.Results(ctx.Ctx, t.ID)
	if err != nil {
		return false, fmt.Errorf("inventory_normalize.estate: results of %s: %w", t.ID, err)
	}
	in := inventory.Landing{TaskID: t.ID, Connector: t.Connector, SentAt: t.SentAt}
	for _, r := range results {
		if r.Status != wire.StatusOK {
			continue
		}
		var report *inventory.Report
		if t.Operation == sweep {
			report, err = sweepReport(t.Connector, r.Report)
		} else {
			report, err = inventory.ParseReport(r.Report)
		}
		if err != nil {
			ctx.Log.Warn("inventory_normalize.estate: report refused", "task_id", t.ID, "error", err)
			return false, deps.Estate.Refuse(ctx.Ctx, ctx.Tx, t.ID, err.Error())
		}
		in.Reports = append(in.Reports, report)
	}
	if _, err := deps.Estate.Land(ctx.Ctx, ctx.Tx, in); err != nil {
		return false, fmt.Errorf("inventory_normalize.estate: land %s: %w", t.ID, err)
	}
	return true, nil
}

// Register wires inventory_normalize.estate into r. It is idempotent:
// a task landed before is passed by.
func Register(r *registry.Registry, deps Deps) {
	registry.MustRegister[Args, Result](r, "inventory_normalize", "estate", true, New(deps))
}
