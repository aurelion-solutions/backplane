// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"encoding/json"
	"time"
)

// SendRequest is the body of POST /connector-tasks. It names where the
// task goes in one of three ways: Application, Tags or Connector.
type SendRequest struct {
	// Application is the governed system the task is for, by its id or
	// its code. The task goes to a connector chosen by the application's
	// tags, with the application's whole input, secrets included; its
	// code is the task's TargetName.
	Application string `json:"application"`
	// Tags choose the connector the same way for a task whose input is
	// all in Target: a sweep of a range, the subnets a connector sees.
	Tags []string `json:"tags"`
	// Connector is the name of the one connector the task goes to: an
	// agent, which no other connector stands in for.
	Connector string `json:"connector"`
	Operation string `json:"operation"`
	// Target is the operation's input, a JSON object. It is sealed for
	// the connector and not kept. With Application it only adds fields:
	// where both name one, the application's stands.
	Target json.RawMessage `json:"target"`
	// TargetName says what the task is for. It is kept with the task and
	// not sent to the connector. With Application it is the
	// application's code, whatever is given here.
	TargetName string `json:"target_name"`
	// ResultStorage asks the connector to put a large result in its
	// storage and answer with a reference to it.
	ResultStorage bool `json:"result_storage"`
	// ExpiresInSeconds is how long the task is good for. Zero means the
	// longest the protocol allows, five minutes.
	ExpiresInSeconds int `json:"expires_in_seconds"`
	// CorrelationID ties the task into a longer story. Empty means the
	// task starts one of its own.
	CorrelationID string `json:"correlation_id"`
}

// ErrorWire is why a task or a result did not end ok.
type ErrorWire struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// TaskWire is a task as the endpoints answer it.
type TaskWire struct {
	ID            string `json:"id"`
	Connector     string `json:"connector"`
	Operation     string `json:"operation"`
	TargetName    string `json:"target_name"`
	CorrelationID string `json:"correlation_id"`
	Status        string `json:"status"`
	// EveryInstance is set when every running instance of the connector
	// was to answer; the task's detail then lists each one's run.
	EveryInstance bool       `json:"every_instance"`
	Instance      string     `json:"instance"`
	Error         *ErrorWire `json:"error"`
	SentAt        string     `json:"sent_at"`
	ExpiresAt     string     `json:"expires_at"`
	TakenAt       *string    `json:"taken_at"`
	FinishedAt    *string    `json:"finished_at"`
}

// ResultWire is one kept result. Report is what the connector sent,
// untouched.
type ResultWire struct {
	ID         string          `json:"id"`
	Instance   string          `json:"instance"`
	Part       int             `json:"part"`
	Parts      int             `json:"parts"`
	Status     string          `json:"status"`
	StartedAt  string          `json:"started_at"`
	FinishedAt string          `json:"finished_at"`
	ReceivedAt string          `json:"received_at"`
	Report     json.RawMessage `json:"report"`
	Error      *ErrorWire      `json:"error"`
}

// RunWire is one instance's run of a task every instance was to answer:
// sent while it is waited for, taken, then how its result ended.
type RunWire struct {
	Instance   string     `json:"instance"`
	Status     string     `json:"status"`
	Error      *ErrorWire `json:"error"`
	TakenAt    *string    `json:"taken_at"`
	FinishedAt *string    `json:"finished_at"`
}

// TaskDetailWire is a task with every result it got, oldest first, and
// the runs of a task every instance was to answer, by instance.
type TaskDetailWire struct {
	TaskWire
	Runs    []RunWire    `json:"runs"`
	Results []ResultWire `json:"results"`
}

// NewTaskDetailWire converts a task's detail into its JSON shape as seen at now.
func NewTaskDetailWire(d *Detail, now time.Time) TaskDetailWire {
	out := TaskDetailWire{
		TaskWire: NewTaskWire(d.Task, now),
		Runs:     make([]RunWire, 0, len(d.Runs)),
		Results:  make([]ResultWire, 0, len(d.Results)),
	}
	for _, r := range d.Runs {
		out.Runs = append(out.Runs, RunWire{
			Instance:   r.Instance,
			Status:     r.Status,
			Error:      errorWire(r.ErrorCode, r.ErrorMessage),
			TakenAt:    timeOrNull(r.TakenAt),
			FinishedAt: timeOrNull(r.FinishedAt),
		})
	}
	for _, r := range d.Results {
		out.Results = append(out.Results, NewResultWire(r))
	}
	return out
}

const wireTime = "2006-01-02T15:04:05.999Z07:00"

// NewTaskWire converts a task into its JSON shape as seen at now.
func NewTaskWire(t *Task, now time.Time) TaskWire {
	return TaskWire{
		ID:            t.ID.String(),
		Connector:     t.Connector,
		Operation:     t.Operation,
		TargetName:    t.TargetName,
		CorrelationID: t.CorrelationID,
		Status:        t.StatusAt(now),
		EveryInstance: t.EveryInstance,
		Instance:      t.Instance,
		Error:         errorWire(t.ErrorCode, t.ErrorMessage),
		SentAt:        t.SentAt.UTC().Format(wireTime),
		ExpiresAt:     t.ExpiresAt.UTC().Format(wireTime),
		TakenAt:       timeOrNull(t.TakenAt),
		FinishedAt:    timeOrNull(t.FinishedAt),
	}
}

// NewResultWire converts a kept result into its JSON shape.
func NewResultWire(r *Result) ResultWire {
	report := r.Report
	if len(report) == 0 {
		report = json.RawMessage("null")
	}
	return ResultWire{
		ID:         r.ID.String(),
		Instance:   r.Instance,
		Part:       r.Part,
		Parts:      r.Parts,
		Status:     r.Status,
		StartedAt:  r.StartedAt.UTC().Format(wireTime),
		FinishedAt: r.FinishedAt.UTC().Format(wireTime),
		ReceivedAt: r.ReceivedAt.UTC().Format(wireTime),
		Report:     report,
		Error:      errorWire(r.ErrorCode, r.ErrorMessage),
	}
}

func errorWire(code, message string) *ErrorWire {
	if code == "" && message == "" {
		return nil
	}
	return &ErrorWire{Code: code, Message: message}
}

func timeOrNull(at time.Time) *string {
	if at.IsZero() {
		return nil
	}
	out := at.UTC().Format(wireTime)
	return &out
}
