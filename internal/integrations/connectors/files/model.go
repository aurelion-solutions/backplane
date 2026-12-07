// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// DatasetType is the ingest dataset type files messages travel under:
// the routing key an agent publishes them with.
const DatasetType = "connector_files"

// Message is one files message of an agent, kept as it came. ID is the
// message's own id, so the same message delivered twice is kept once.
// Seq grows with every message kept: a reader asks for what is after
// the last one it has.
type Message struct {
	bun.BaseModel `bun:"table:connector_files,alias:cf"`

	Seq int64     `bun:"seq,pk,autoincrement"`
	ID  uuid.UUID `bun:"id,notnull,type:uuid"`
	// Connector is the name the agent is registered under.
	Connector     string `bun:"connector,notnull"`
	CorrelationID string `bun:"correlation_id,notnull"`
	// SentAt is by the agent's clock.
	SentAt     time.Time       `bun:"sent_at,notnull"`
	Body       json.RawMessage `bun:"body,type:jsonb,notnull"`
	ReceivedAt time.Time       `bun:"received_at,notnull"`
}
