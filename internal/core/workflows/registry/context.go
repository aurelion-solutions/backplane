// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package registry

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/events"
)

// ActionContext is what an action is run with.
//
// Tx is the transaction the step's answer is kept in: what the action
// writes through it and the answer are kept together or not at all. The
// action neither commits it nor opens its own. An action registered
// Outside has none.
//
// Events is where an action publishes events; nil in tests that drive a
// handler directly.
type ActionContext struct {
	Ctx      context.Context
	Tx       bun.IDB
	Log      *slog.Logger
	Events   events.Sink
	RunID    uuid.UUID
	StepID   uuid.UUID
	Attempt  int
	WorkerID string
}
