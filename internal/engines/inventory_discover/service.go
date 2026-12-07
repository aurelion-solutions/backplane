// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package inventory_discover

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/google/uuid"
)

// CommandDispatch is the port to the connector tasks slice. It must
// send a "go discover" task for the application and return the name of
// the connector the task went to — where the task got comes later,
// through Advance.
type CommandDispatch interface {
	Dispatch(ctx context.Context, cmd Command) (string, error)
}

// Command is the payload the engine asks CommandDispatch to send.
type Command struct {
	ApplicationID uuid.UUID
	Operation     string
	DatasetType   string
	CorrelationID string
	Payload       map[string]any
}

// EventSink mirrors core/events.Sink.
type EventSink interface {
	Emit(ctx context.Context, env events.Envelope) error
}

// How long a run waits when Deps does not say.
const (
	// DefaultTakeWithin is a little over the longest a connector task
	// waits in its queue before it expires.
	DefaultTakeWithin = 6 * time.Minute
	DefaultEndWithin  = time.Hour
)

// Service is the use-case layer for orchestrating a pull.
type Service struct {
	repo       Repository
	dispatch   CommandDispatch
	sink       EventSink
	idGen      func() uuid.UUID
	now        func() time.Time
	takeWithin time.Duration
	endWithin  time.Duration
}

// Deps bundles construction-time dependencies.
type Deps struct {
	Repo     Repository
	Dispatch CommandDispatch
	Sink     EventSink
	IDGen    func() uuid.UUID
	Now      func() time.Time
	// TakeWithin is how long after its start a run may wait for the
	// connector to take the task; EndWithin, how long after its start
	// a taken run may wait for the result. Zero means the default.
	TakeWithin time.Duration
	EndWithin  time.Duration
}

// NewService wires the Service.
func NewService(d Deps) *Service {
	if d.IDGen == nil {
		d.IDGen = uuid.New
	}
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.TakeWithin <= 0 {
		d.TakeWithin = DefaultTakeWithin
	}
	if d.EndWithin <= 0 {
		d.EndWithin = DefaultEndWithin
	}
	return &Service{
		repo:       d.Repo,
		dispatch:   d.Dispatch,
		sink:       d.Sink,
		idGen:      d.IDGen,
		now:        d.Now,
		takeWithin: d.TakeWithin,
		endWithin:  d.EndWithin,
	}
}

// Fetch dispatches a discover command and records a DiscoverRun in
// the "dispatched" state. Where the connector got with the task
// arrives later, through Advance.
func (s *Service) Fetch(ctx context.Context, in FetchPayload) (*DiscoverRun, error) {
	if err := in.Validate(); err != nil {
		return nil, err
	}

	runID := s.idGen()
	// Use the run ID's string form as the correlation_id so every
	// connector-published record can be traced back to this run by
	// correlation_id alone.
	correlationID := runID.String()
	ctx = correlation.WithID(ctx, correlationID)

	run := &DiscoverRun{
		ID:            runID,
		ApplicationID: uuid.MustParse(strings.TrimSpace(in.ApplicationID)),
		Operation:     strings.TrimSpace(in.Operation),
		DatasetType:   strings.TrimSpace(in.DatasetType),
		CorrelationID: correlationID,
		Status:        StatusDispatched,
		StartedAt:     s.now(),
	}
	// Kept before the task is sent: the connector may answer before
	// Dispatch returns, and its answer finds the run by correlation_id.
	if err := s.repo.Insert(ctx, run); err != nil {
		return nil, fmt.Errorf("inventory_discover: insert run: %w", err)
	}

	connector, err := s.dispatch.Dispatch(ctx, Command{
		ApplicationID: run.ApplicationID,
		Operation:     run.Operation,
		DatasetType:   run.DatasetType,
		CorrelationID: correlationID,
		Payload:       in.Payload,
	})
	if err != nil {
		return s.markFailed(ctx, run, fmt.Errorf("%w: %v", ErrDispatch, err))
	}
	if err := s.repo.SetConnector(ctx, run.ID, connector); err != nil {
		return nil, fmt.Errorf("inventory_discover: record the connector: %w", err)
	}
	run.ConnectorInstanceID = connector

	if err := s.emit(ctx, EventRunDispatched, run, nil); err != nil {
		return nil, err
	}
	return run, nil
}

// Advance moves the run of correlationID to where its connector task
// got: StatusRunning when the connector took it, StatusCompleted or
// StatusFailed (with why) when it ended. A run that has ended stays as
// it ended, so the same news twice changes nothing; news of a task that
// is no run's is ignored. A timed-out run has not ended: timed out is
// what the engine concluded from silence, and what the connector says
// later stands over it.
func (s *Service) Advance(ctx context.Context, correlationID string, to RunStatus, why string) error {
	run, err := s.repo.GetByCorrelationID(ctx, correlationID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	}
	if run.Status == StatusCompleted || run.Status == StatusFailed {
		return nil
	}
	switch to {
	case StatusRunning:
		if run.Status == StatusRunning {
			return nil
		}
		// Also out of timed_out: the connector did take it after all.
		run.Status = StatusRunning
		run.Error = nil
		run.CompletedAt = nil
		if err := s.repo.Update(ctx, run); err != nil {
			return fmt.Errorf("inventory_discover: mark running: %w", err)
		}
		return nil
	case StatusCompleted:
		completedAt := s.now()
		run.Status = StatusCompleted
		run.Error = nil
		run.CompletedAt = &completedAt
		if err := s.repo.Update(ctx, run); err != nil {
			return fmt.Errorf("inventory_discover: mark completed: %w", err)
		}
		return s.emit(ctx, EventRunCompleted, run, nil)
	case StatusFailed:
		completedAt := s.now()
		run.Status = StatusFailed
		run.Error = &why
		run.CompletedAt = &completedAt
		if err := s.repo.Update(ctx, run); err != nil {
			return fmt.Errorf("inventory_discover: mark failed: %w", err)
		}
		return s.emit(ctx, EventRunFailed, run, map[string]any{"error": why})
	}
	return fmt.Errorf("inventory_discover: a run cannot be moved to %q", to)
}

// Sweep marks the runs nobody will hear of any more as timed out: one
// whose task the connector did not take in time, and one the connector
// took and did not answer. It returns how many it marked.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	now := s.now()
	marked := 0
	for _, late := range []struct {
		status RunStatus
		within time.Duration
		why    string
	}{
		{StatusDispatched, s.takeWithin, "the connector did not take the task in time"},
		{StatusRunning, s.endWithin, "the connector took the task and did not answer in time"},
	} {
		runs, err := s.repo.TimeOut(ctx, late.status, now.Add(-late.within), now, late.why)
		if err != nil {
			return marked, fmt.Errorf("inventory_discover: time out %s runs: %w", late.status, err)
		}
		for _, run := range runs {
			marked++
			if err := s.emit(ctx, EventRunTimedOut, run, map[string]any{"error": late.why}); err != nil {
				return marked, err
			}
		}
	}
	return marked, nil
}

// Get returns one run.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (*DiscoverRun, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns paginated runs + total.
func (s *Service) List(ctx context.Context, limit, offset int) ([]*DiscoverRun, int, error) {
	return s.repo.List(ctx, limit, offset)
}

func (s *Service) markFailed(ctx context.Context, run *DiscoverRun, cause error) (*DiscoverRun, error) {
	completedAt := s.now()
	msg := cause.Error()
	run.Status = StatusFailed
	run.Error = &msg
	run.CompletedAt = &completedAt
	if err := s.repo.Update(ctx, run); err != nil {
		return nil, fmt.Errorf("inventory_discover: mark failed: %w (cause: %v)", err, cause)
	}
	if err := s.emit(ctx, EventRunFailed, run, map[string]any{"error": msg}); err != nil {
		return nil, err
	}
	return run, cause
}

func (s *Service) emit(ctx context.Context, eventType string, run *DiscoverRun, extra map[string]any) error {
	if s.sink == nil {
		return nil
	}
	payload := map[string]any{
		"run_id":                run.ID.String(),
		"application_id":        run.ApplicationID.String(),
		"connector_instance_id": run.ConnectorInstanceID,
		"operation":             run.Operation,
		"dataset_type":          run.DatasetType,
		"status":                string(run.Status),
	}
	for k, v := range extra {
		payload[k] = v
	}
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: run.CorrelationID,
		Payload:       payload,
		ActorKind:     events.ParticipantComponent,
		ActorID:       EventActorComponent,
		TargetKind:    events.ParticipantCapability,
		TargetID:      run.ID.String(),
	})
	if err != nil {
		return fmt.Errorf("inventory_discover: build event: %w", err)
	}
	if err := s.sink.Emit(ctx, env); err != nil {
		return fmt.Errorf("inventory_discover: emit event: %w", err)
	}
	return nil
}
