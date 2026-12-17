// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
)

// opList is how the engine looks at the accounts of a system. Told an
// account's username, a connector answers with it alone, or with none.
const opList = "list_accounts"

// operations are what a connector that keeps accounts can do, by what an
// item does.
var operations = map[string]string{
	access_plans.OpCreate:  "create_account",
	access_plans.OpBlock:   "block_account",
	access_plans.OpUnblock: "unblock_account",
	access_plans.OpDelete:  "delete_account",
}

const (
	// taskSeconds is how long a connector has to take a task.
	taskSeconds = 120
	// patience is how long it then has to finish.
	patience = 5 * time.Minute
	askEvery = 500 * time.Millisecond
)

// Tasks sends a task to the connector of an application and reads what
// came of it. connectors/tasks does.
type Tasks interface {
	Send(ctx context.Context, req tasks.SendRequest) (*tasks.Task, error)
	Get(ctx context.Context, id uuid.UUID) (*tasks.Detail, error)
}

// seen is an account as its system reports it.
type seen struct {
	ID       string `json:"identifier"`
	Username string `json:"username"`
	IsActive bool   `json:"is_active"`
}

// system is one application reached through its connector.
type system struct {
	tasks Tasks
	every time.Duration
	app   string // its code
	plan  string // what the tasks are told to be a part of
}

// look finds the account in the system; nil when there is none.
func (s system) look(ctx context.Context, username string) (*seen, error) {
	results, err := s.do(ctx, opList, map[string]any{"username": username})
	if err != nil {
		return nil, err
	}
	answered := false
	for _, r := range results {
		var report struct {
			Payload []seen `json:"payload"`
		}
		if len(r.Report) == 0 {
			continue
		}
		if err := json.Unmarshal(r.Report, &report); err != nil || report.Payload == nil {
			return nil, fmt.Errorf("%s answered without a list of accounts in payload", opList)
		}
		answered = true
		for _, a := range report.Payload {
			if strings.EqualFold(a.Username, username) {
				return &a, nil
			}
		}
	}
	if !answered {
		return nil, fmt.Errorf("%s answered nothing", opList)
	}
	return nil, nil
}

// do sends a task about an account and waits for its end.
//
// The account goes in a field of its own: beside it in the target are the
// application's settings, and they too may name a username, the one the
// connector signs in by.
func (s system) do(ctx context.Context, operation string, account map[string]any) ([]*tasks.Result, error) {
	raw, err := json.Marshal(map[string]any{"account": account})
	if err != nil {
		return nil, err
	}
	sent, err := s.tasks.Send(ctx, tasks.SendRequest{
		Application:      s.app,
		Operation:        operation,
		Target:           raw,
		ExpiresInSeconds: taskSeconds,
		CorrelationID:    s.plan,
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", operation, err)
	}
	ctx, cancel := context.WithTimeout(ctx, taskSeconds*time.Second+patience)
	defer cancel()
	tick := time.NewTicker(s.every)
	defer tick.Stop()
	for {
		d, err := s.tasks.Get(ctx, sent.ID)
		if err != nil && ctx.Err() == nil {
			return nil, fmt.Errorf("%s: %w", operation, err)
		}
		if err == nil {
			switch status := d.Task.StatusAt(time.Now().UTC()); status {
			case tasks.StatusSent, tasks.StatusTaken:
			case wire.StatusOK:
				return d.Results, nil
			default:
				return nil, errors.New(strings.TrimSuffix(fmt.Sprintf("%s: %s: %s", operation, status, d.Task.ErrorMessage), ": "))
			}
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("%s: the connector has not answered: %w", operation, context.Cause(ctx))
		case <-tick.C:
		}
	}
}
