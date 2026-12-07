// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Where a task is. After StatusSent and StatusTaken comes the status of
// its result, as the connector wrote it (wire.StatusOK and the rest).
// StatusExpired is never stored: it is a task nobody took in time.
// StatusIncomplete ends a task every instance of a connector was to
// answer, when not all of them answered ok.
const (
	StatusSent       = "sent"
	StatusTaken      = "taken"
	StatusExpired    = "expired"
	StatusIncomplete = "incomplete"
)

// Task is one operation sent to one connector. ID is the id of the
// message that carried it; the connector's answers name it.
//
// The input is not kept: it may hold an address and credentials, and it
// travels sealed for the connector alone.
type Task struct {
	bun.BaseModel `bun:"table:connector_tasks,alias:ct"`

	ID        uuid.UUID `bun:"id,pk,type:uuid"`
	Connector string    `bun:"connector,notnull"`
	Operation string    `bun:"operation,notnull"`
	// TargetName is the name of the kept target the task was sent for;
	// empty when its input was given by hand.
	TargetName    string `bun:"target_name,notnull"`
	CorrelationID string `bun:"correlation_id,notnull"`
	Status        string `bun:"status,notnull"`
	// EveryInstance is set for a task every running instance of the
	// connector takes and answers for itself: it has a Run per instance
	// and ends when they all have.
	EveryInstance bool `bun:"every_instance,notnull"`
	// Instance is which of the connector's instances took it, or took it first.
	Instance     string    `bun:"instance,notnull"`
	ErrorCode    string    `bun:"error_code,notnull"`
	ErrorMessage string    `bun:"error_message,notnull"`
	SentAt       time.Time `bun:"sent_at,notnull"`
	ExpiresAt    time.Time `bun:"expires_at,notnull"`
	TakenAt      time.Time `bun:"taken_at,nullzero"`
	FinishedAt   time.Time `bun:"finished_at,nullzero"`
}

// Open reports whether the task still waits for its result.
func (t *Task) Open() bool {
	return t.Status == StatusSent || t.Status == StatusTaken
}

// StatusAt is the task's status as a reader sees it at now: a task
// still not taken when it expired will not be — a connector refuses it.
func (t *Task) StatusAt(now time.Time) string {
	if t.Status == StatusSent && !now.Before(t.ExpiresAt) {
		return StatusExpired
	}
	return t.Status
}

// Result is one result message of a task, kept as it came. ID is the
// message's own id, so the same message delivered twice is kept once.
type Result struct {
	bun.BaseModel `bun:"table:connector_task_results,alias:ctr"`

	ID     uuid.UUID `bun:"id,pk,type:uuid"`
	TaskID uuid.UUID `bun:"task_id,notnull,type:uuid"`
	// Instance is which of the connector's instances answered; empty
	// when the connector does not say.
	Instance string `bun:"instance,notnull"`
	Part     int    `bun:"part,notnull"`
	Parts    int    `bun:"parts,notnull"`
	Status   string `bun:"status,notnull"`
	// StartedAt and FinishedAt are by the connector's clock.
	StartedAt    time.Time       `bun:"started_at,notnull"`
	FinishedAt   time.Time       `bun:"finished_at,notnull"`
	Report       json.RawMessage `bun:"report,type:jsonb,nullzero"`
	ErrorCode    string          `bun:"error_code,notnull"`
	ErrorMessage string          `bun:"error_message,notnull"`
	ReceivedAt   time.Time       `bun:"received_at,notnull"`
}

// Final reports whether the task ends with this result: a task that
// did not end ok has one result, a report cut in parts ends with its last.
func (r *Result) Final() bool {
	return r.Status != wire.StatusOK || r.Part >= r.Parts
}

// Run is one instance's run of a task every instance was to answer:
// StatusSent while the instance is waited for, StatusTaken once it said
// it has the task, then the status of its result.
type Run struct {
	bun.BaseModel `bun:"table:connector_task_runs,alias:ctn"`

	TaskID       uuid.UUID `bun:"task_id,pk,type:uuid"`
	Instance     string    `bun:"instance,pk"`
	Status       string    `bun:"status,notnull"`
	ErrorCode    string    `bun:"error_code,notnull"`
	ErrorMessage string    `bun:"error_message,notnull"`
	TakenAt      time.Time `bun:"taken_at,nullzero"`
	FinishedAt   time.Time `bun:"finished_at,nullzero"`
}

// Settle says how a task every instance was to answer ends, given its
// runs at now; ended is false while it is still to be waited for.
//
// An instance that took the task is waited for until it answers. One
// that has not taken it by the time the task expires will not: a
// connector refuses a task that old. The task is ok when every run is.
// When every instance answered and all ended the same other way — each
// refused an operation it does not know — the task ends that way too.
// Otherwise it is incomplete. The message names who did not answer and
// who did not end ok. With no answer at all it stays as it is, and
// reads expired.
func Settle(task *Task, runs []*Run, now time.Time) (status, message string, ended bool) {
	if !task.EveryInstance || !task.Open() {
		return "", "", false
	}
	var silent, bad []string
	answered, same := 0, ""
	for _, r := range runs {
		switch r.Status {
		case StatusTaken:
			return "", "", false
		case StatusSent:
			silent = append(silent, r.Instance)
		case wire.StatusOK:
			answered++
		default:
			answered++
			if len(bad) == 0 {
				same = r.Status
			} else if r.Status != same {
				same = ""
			}
			bad = append(bad, r.Instance+" ("+r.Status+")")
		}
	}
	if answered == 0 || (len(silent) > 0 && now.Before(task.ExpiresAt)) {
		return "", "", false
	}
	if len(silent) == 0 && len(bad) == 0 {
		return wire.StatusOK, "", true
	}
	var said []string
	if len(silent) > 0 {
		said = append(said, "no answer from "+strings.Join(silent, ", "))
	}
	if len(bad) > 0 {
		said = append(said, "not ok: "+strings.Join(bad, ", "))
	}
	if len(bad) == answered && len(silent) == 0 && same != "" {
		return same, strings.Join(said, "; "), true
	}
	return StatusIncomplete, strings.Join(said, "; "), true
}
