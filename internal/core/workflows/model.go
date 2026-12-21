// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Own is the owner of the backplane's own actions, which its worker
// carries out; any other owner is a product, by its OAuth client.
const Own = "backplane"

// Statuses of a run. Waiting: a step of it waits for an event, or for a
// person.
const (
	RunRunning   = "running"
	RunWaiting   = "waiting"
	RunCompleted = "completed"
	RunFailed    = "failed"
	RunCancelled = "cancelled"
)

// Statuses of a step. Running: handed out, or waiting for a worker to take
// it. Skipped: no way into it was taken. Cancelled: its run ended while it
// was under way.
const (
	StepRunning   = "running"
	StepWaiting   = "waiting"
	StepCompleted = "completed"
	StepFailed    = "failed"
	StepSkipped   = "skipped"
	StepCancelled = "cancelled"
)

// What started a run.
const (
	ByHand     = "manual"
	BySchedule = "schedule"
	ByEvent    = "event"
)

// Action is something a step may call.
type Action struct {
	bun.BaseModel `bun:"table:workflow_actions,alias:wa"`

	// Name is engine.action; a product's begins with the product.
	Name  string `bun:"name,pk"`
	Owner string `bun:"owner"`
	About string `bun:"about"`
	// ArgsSchema and ResultSchema are JSON Schemas; nil for anything.
	ArgsSchema   map[string]any `bun:"args_schema,type:jsonb"`
	ResultSchema map[string]any `bun:"result_schema,type:jsonb"`
	// Repeatable says it may be done twice.
	Repeatable bool `bun:"repeatable"`
	Secrets    bool `bun:"secrets"`
	// Opens names the args that name a module of a system in an
	// environment, by its id or code: a product's worker is given the
	// module whole, secrets and all, in their place.
	Opens      []string  `bun:"opens,type:jsonb"`
	DeclaredAt time.Time `bun:"declared_at"`
}

// Run is one carrying out of a workflow, with the workflow as it was when
// the run started.
type Run struct {
	bun.BaseModel `bun:"table:workflow_runs,alias:wr"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"`
	Workflow  string    `bun:"workflow"`
	Version   int       `bun:"version"`
	Cartridge string    `bun:"cartridge"`
	// Products are those whose runs show it: the ones whose actions it
	// calls, and the one whose cartridge it came in.
	Products   []string       `bun:"products,array"`
	Definition *Definition    `bun:"definition,type:jsonb"`
	Args       map[string]any `bun:"args,type:jsonb"`
	Status     string         `bun:"status"`
	Trigger    string         `bun:"trigger"`
	StartedBy  string         `bun:"started_by"`
	// Chain is how many runs stand between it and one a person, a schedule
	// or an outside event started, each started by the end of the one
	// before.
	Chain int `bun:"chain"`
	// Cause is what started it, once: an event's id, or what the product
	// that started it calls the occasion; nil for a run nothing names.
	Cause      *string    `bun:"cause"`
	Error      string     `bun:"error"`
	CreatedAt  time.Time  `bun:"created_at"`
	FinishedAt *time.Time `bun:"finished_at"`
}

func (r *Run) over() bool { return r.Status != RunRunning && r.Status != RunWaiting }

// StepRun is a step of a run as it went.
type StepRun struct {
	bun.BaseModel `bun:"table:workflow_steps,alias:ws"`

	ID    uuid.UUID `bun:"id,pk,type:uuid"`
	RunID uuid.UUID `bun:"run_id,type:uuid"`
	Name  string    `bun:"name"`
	// Place is its place among the workflow's steps, from 0, those of a
	// for_each right after it.
	Place int `bun:"place"`
	// Item is, of a step of a for_each, the place in its list of the item
	// it is done for; nil for any other.
	Item   *int   `bun:"item"`
	Status string `bun:"status"`
	// Action is engine.action, Owner whose it is; empty for a wait.
	Action string `bun:"action"`
	Owner  string `bun:"owner"`
	// Args are filled in, but for the secrets; of a wait, what the event's
	// payload must hold.
	Args   map[string]any `bun:"args,type:jsonb"`
	Event  string         `bun:"event"`
	Result map[string]any `bun:"result,type:jsonb"`
	Error  string         `bun:"error"`
	// Label is what its worker must bear.
	Label      string `bun:"label"`
	Repeatable bool   `bun:"repeatable"`
	// Attempt counts the times it was handed out: an answer says which it
	// is of.
	Attempt int        `bun:"attempt"`
	TakenBy string     `bun:"taken_by"`
	TakenAt *time.Time `bun:"taken_at"`
	HeardAt *time.Time `bun:"heard_at"`
	// Deadline is when its answer, or its event, is given up on.
	Deadline   *time.Time `bun:"deadline"`
	StartedAt  time.Time  `bun:"started_at"`
	FinishedAt *time.Time `bun:"finished_at"`

	// Run is filled in only where it is asked for.
	Workflow string `bun:"workflow,scanonly"`
}

func (s *StepRun) open() bool { return s.Status == StepRunning || s.Status == StepWaiting }

// Worker carries steps out: the platform's, or a product's.
type Worker struct {
	bun.BaseModel `bun:"table:workflow_workers,alias:ww"`

	Owner     string    `bun:"owner,pk"`
	Name      string    `bun:"name,pk"`
	Labels    []string  `bun:"labels,array"`
	StartedAt time.Time `bun:"started_at"`
	SeenAt    time.Time `bun:"seen_at"`
}

// Told is an event still to be told: kept with what it tells of, let go
// once the broker has it.
type Told struct {
	bun.BaseModel `bun:"table:workflow_outbox,alias:wo"`

	ID      uuid.UUID      `bun:"id,pk,type:uuid"`
	RunID   uuid.UUID      `bun:"run_id,type:uuid"`
	Event   string         `bun:"event"`
	Payload map[string]any `bun:"payload,type:jsonb"`
	At      time.Time      `bun:"at"`
}

// Fire is when a workflow's schedule last came round.
type Fire struct {
	bun.BaseModel `bun:"table:workflow_fires,alias:wf"`

	Workflow string    `bun:"workflow,pk"`
	At       time.Time `bun:"at"`
}

// Viewer is whose workflows a request may see and run: a product those
// shown to it, the platform's own clients — Engineering Studio, the CLI,
// break-glass — every one. The zero Viewer sees none.
type Viewer struct {
	Product string
	All     bool
}

// Everyone is the platform's own view: every workflow and run.
var Everyone = Viewer{All: true}

// sees says whether a workflow or a run shown to these products is the
// viewer's to see.
func (v Viewer) sees(products []string) bool {
	return v.All || (v.Product != "" && slices.Contains(products, v.Product))
}
