// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package send

import (
	"context"
	"errors"
	"fmt"

	"github.com/aurelion-solutions/backplane/internal/core/orchestrator/registry"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/tasks"
)

// Applications is what the action needs of the applications slice: the
// codes of those in service that carry every one of tags.
type Applications interface {
	Carrying(ctx context.Context, tags []string) ([]string, error)
}

// Tasks is what the action needs of the tasks slice.
type Tasks interface {
	Send(ctx context.Context, req tasks.SendRequest) (*tasks.Task, error)
}

// Deps are the action's collaborators. Tasks may be nil in a process
// that cannot sign tasks: the action then fails with Unable.
type Deps struct {
	Applications Applications
	Tasks        Tasks
	// Unable says why this process sends no tasks, when Tasks is nil.
	Unable string
}

// Args is the input contract of connectors.send.
type Args struct {
	// Operation is what the connectors are asked to do, "collect" for a walk.
	Operation string `json:"operation"`
	// Applications names the applications to send to, by code.
	Applications []string `json:"applications,omitempty"`
	// Tags, in place of Applications, means every application in
	// service whose connector tags include all of them.
	Tags []string `json:"tags,omitempty"`
}

// Sent is one task that went out.
type Sent struct {
	Application string `json:"application"`
	Connector   string `json:"connector"`
	TaskID      string `json:"task_id"`
}

// Failed is one application no task went out for.
type Failed struct {
	Application string `json:"application"`
	Error       string `json:"error"`
}

// Result is the output contract of connectors.send.
type Result struct {
	Sent   []Sent   `json:"sent"`
	Failed []Failed `json:"failed"`
}

// New builds the handler. Each application's task goes to the connector
// its tags choose, with its whole input. An application that cannot be
// sent to does not stop the others; the step fails only when no task
// went out at all.
func New(deps Deps) registry.Handler[Args, Result] {
	return func(args Args, ctx registry.ActionContext) (Result, error) {
		out := Result{Sent: []Sent{}, Failed: []Failed{}}
		if deps.Tasks == nil {
			return out, fmt.Errorf("connectors.send: %s", deps.Unable)
		}
		if args.Operation == "" {
			return out, errors.New("connectors.send: operation is required")
		}
		codes := args.Applications
		switch {
		case len(codes) > 0 && len(args.Tags) > 0:
			return out, errors.New("connectors.send: name applications or tags, not both")
		case len(codes) == 0 && len(args.Tags) == 0:
			return out, errors.New("connectors.send: name applications or tags")
		case len(codes) == 0:
			found, err := deps.Applications.Carrying(ctx.Ctx, args.Tags)
			if err != nil {
				return out, fmt.Errorf("connectors.send: applications tagged %v: %w", args.Tags, err)
			}
			if len(found) == 0 {
				return out, fmt.Errorf("connectors.send: no application in service is tagged %v", args.Tags)
			}
			codes = found
		}

		for _, code := range codes {
			task, err := deps.Tasks.Send(ctx.Ctx, tasks.SendRequest{
				Application:   code,
				Operation:     args.Operation,
				CorrelationID: ctx.PipelineRunID.String(),
			})
			if err != nil {
				out.Failed = append(out.Failed, Failed{Application: code, Error: err.Error()})
				continue
			}
			out.Sent = append(out.Sent, Sent{Application: code, Connector: task.Connector, TaskID: task.ID.String()})
		}
		if len(out.Sent) == 0 {
			return out, fmt.Errorf("connectors.send: no task went out: %s: %s", out.Failed[0].Application, out.Failed[0].Error)
		}
		return out, nil
	}
}

// Register wires connectors.send into r. It is not idempotent: a step
// run again sends its tasks again.
func Register(r *registry.Registry, deps Deps) {
	registry.MustRegister[Args, Result](r, "connectors", "send", false, New(deps))
}
