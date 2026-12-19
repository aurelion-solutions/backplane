// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"time"

	"github.com/google/uuid"
)

// RunBrief is a run in a list.
type RunBrief struct {
	ID         uuid.UUID      `json:"id"`
	Workflow   string         `json:"workflow"`
	Version    int            `json:"version"`
	Args       map[string]any `json:"args"`
	Status     string         `json:"status"`
	Trigger    string         `json:"trigger"`
	StartedBy  string         `json:"started_by"`
	Error      string         `json:"error"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at"`
}

// RunView is a run whole: with the workflow it runs by and its steps.
type RunView struct {
	RunBrief
	Cartridge  string      `json:"cartridge"`
	Products   []string    `json:"products"`
	Chain      int         `json:"chain"`
	Definition *Definition `json:"definition"`
	Steps      []StepView  `json:"steps"`
}

// StepView is a step of a run.
type StepView struct {
	ID         uuid.UUID      `json:"id"`
	Run        uuid.UUID      `json:"run"`
	Workflow   string         `json:"workflow,omitempty"`
	Name       string         `json:"name"`
	Place      int            `json:"place"`
	Item       *int           `json:"item,omitempty"`
	Status     string         `json:"status"`
	Action     string         `json:"action"`
	Owner      string         `json:"owner"`
	Args       map[string]any `json:"args"`
	Event      string         `json:"event"`
	Result     map[string]any `json:"result"`
	Error      string         `json:"error"`
	Label      string         `json:"label"`
	Attempt    int            `json:"attempt"`
	TakenBy    string         `json:"taken_by"`
	TakenAt    *time.Time     `json:"taken_at"`
	Deadline   *time.Time     `json:"deadline"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at"`
}

// TriggerView is what starts a workflow by itself; of a schedule, with the
// next moment it is due.
type TriggerView struct {
	Trigger
	NextAt *time.Time `json:"next_at,omitempty"`
}

// WorkflowView is a workflow in a list.
type WorkflowView struct {
	Name      string        `json:"name"`
	Version   int           `json:"version"`
	Cartridge string        `json:"cartridge"`
	File      string        `json:"file"`
	Products  []string      `json:"products"`
	Triggers  []TriggerView `json:"triggers"`
	Steps     int           `json:"steps"`
	// Problem is what keeps it from running; empty when nothing does.
	Problem string    `json:"problem"`
	LastRun *RunBrief `json:"last_run"`
}

// WorkflowDetail is a workflow whole: what its file says, and the file.
type WorkflowDetail struct {
	WorkflowView
	Definition *Definition `json:"definition"`
	Body       string      `json:"body"`
}

// ActionView is an action as the API tells it, and as a product declares
// it: the owner is whose key declares it.
type ActionView struct {
	Name         string         `json:"name"`
	Owner        string         `json:"owner,omitempty"`
	About        string         `json:"about"`
	ArgsSchema   map[string]any `json:"args_schema"`
	ResultSchema map[string]any `json:"result_schema"`
	Repeatable   bool           `json:"repeatable"`
	Secrets      bool           `json:"secrets"`
	// Opens names the args that name a module: the worker is given the
	// module in their place.
	Opens []string `json:"opens,omitempty"`
}

// WorkerView is a worker.
type WorkerView struct {
	Owner     string    `json:"owner"`
	Name      string    `json:"name"`
	Labels    []string  `json:"labels"`
	StartedAt time.Time `json:"started_at"`
	SeenAt    time.Time `json:"seen_at"`
	Online    bool      `json:"online"`
}

type startPayload struct {
	Args map[string]any `json:"args"`
	By   string         `json:"by"`
	// Cause names the occasion: it starts one run however often it is said.
	Cause string `json:"cause"`
}

type byPayload struct {
	By string `json:"by"`
}

type decisionPayload struct {
	Approved bool   `json:"approved"`
	By       string `json:"by"`
}

type declarePayload struct {
	Actions []ActionView `json:"actions"`
}

type claimPayload struct {
	Worker    string    `json:"worker"`
	Labels    []string  `json:"labels"`
	StartedAt time.Time `json:"started_at"`
	// WaitSeconds is how long to wait for a step when there is none; the
	// longest when it is left out.
	WaitSeconds *int `json:"wait_seconds"`
}

// Work is a step handed to a product's worker.
type Work struct {
	Step     uuid.UUID      `json:"step"`
	Attempt  int            `json:"attempt"`
	Run      uuid.UUID      `json:"run"`
	Name     string         `json:"name"`
	Action   string         `json:"action"`
	Args     map[string]any `json:"args"`
	Deadline *time.Time     `json:"deadline"`
	// HeartbeatSeconds is how often to say it is still being done.
	HeartbeatSeconds int `json:"heartbeat_seconds"`
}

type heartbeatPayload struct {
	Attempt int `json:"attempt"`
	// Worker, said with its labels, keeps it online while it works.
	Worker    string    `json:"worker"`
	Labels    []string  `json:"labels"`
	StartedAt time.Time `json:"started_at"`
}

type resultPayload struct {
	Attempt int            `json:"attempt"`
	OK      bool           `json:"ok"`
	Result  map[string]any `json:"result"`
	Error   string         `json:"error"`
}

type eventPayload struct {
	ID      uuid.UUID      `json:"id"`
	Event   string         `json:"event"`
	Payload map[string]any `json:"payload"`
}

func brief(r *Run) *RunBrief {
	if r == nil {
		return nil
	}
	return &RunBrief{
		ID: r.ID, Workflow: r.Workflow, Version: r.Version, Args: r.Args, Status: r.Status, Trigger: r.Trigger,
		StartedBy: r.StartedBy, Error: r.Error, CreatedAt: r.CreatedAt, FinishedAt: r.FinishedAt,
	}
}

func stepView(s *StepRun) StepView {
	return StepView{
		ID: s.ID, Run: s.RunID, Workflow: s.Workflow, Name: s.Name, Place: s.Place, Item: s.Item, Status: s.Status,
		Action: s.Action, Owner: s.Owner, Args: s.Args, Event: s.Event, Result: s.Result, Error: s.Error, Label: s.Label,
		Attempt: s.Attempt, TakenBy: s.TakenBy, TakenAt: s.TakenAt, Deadline: s.Deadline,
		StartedAt: s.StartedAt, FinishedAt: s.FinishedAt,
	}
}

func workflowView(l Listed, now time.Time) WorkflowView {
	v := WorkflowView{
		Name: l.Name, Cartridge: l.Cartridge, File: l.File.File, Products: l.Products,
		Triggers: []TriggerView{}, Problem: l.Problem, LastRun: brief(l.LastRun),
	}
	if d := l.Definition; d != nil {
		v.Version, v.Steps = d.Version, len(d.Steps)
		for _, t := range d.Triggers {
			tv := TriggerView{Trigger: t}
			if t.Type == TriggerSchedule {
				if next, err := nextAfter(t.Every, t.Cron, now); err == nil {
					tv.NextAt = &next
				}
			}
			v.Triggers = append(v.Triggers, tv)
		}
	}
	return v
}
