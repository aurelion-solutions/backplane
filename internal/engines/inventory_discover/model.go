// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_discover

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// RunStatus is the lifecycle of one discover run.
type RunStatus string

const (
	StatusDispatched RunStatus = "dispatched" // task sent, not yet taken
	StatusRunning    RunStatus = "running"    // the connector took the task
	StatusCompleted  RunStatus = "completed"  // the task ended ok
	StatusFailed     RunStatus = "failed"     // not sent, or the task did not end ok
	StatusTimedOut   RunStatus = "timed_out"  // no word from the connector in time
)

// DiscoverRun is the audit row for one Fetch call: what is collected
// from which application, and the connector its task went to — empty
// until the task is out. ReceivedCount and WrittenCount are not filled:
// the engine does not read the connector's report.
type DiscoverRun struct {
	bun.BaseModel `bun:"table:inventory_discover_runs,alias:dr"`

	ID                  uuid.UUID  `bun:"id,pk,type:uuid"               json:"id"`
	ApplicationID       uuid.UUID  `bun:"application_id,type:uuid"      json:"application_id"`
	ConnectorInstanceID string     `bun:"connector_instance_id,notnull" json:"connector_instance_id"`
	Operation           string     `bun:"operation,notnull"             json:"operation"`
	DatasetType         string     `bun:"dataset_type,notnull"          json:"dataset_type"`
	CorrelationID       string     `bun:"correlation_id,notnull"        json:"correlation_id"`
	Status              RunStatus  `bun:"status,notnull"                json:"status"`
	Error               *string    `bun:"error"                         json:"error,omitempty"`
	ReceivedCount       int        `bun:"received_count,notnull"        json:"received_count"`
	WrittenCount        int        `bun:"written_count,notnull"         json:"written_count"`
	StartedAt           time.Time  `bun:"started_at,notnull"            json:"started_at"`
	CompletedAt         *time.Time `bun:"completed_at"                  json:"completed_at,omitempty"`
}
