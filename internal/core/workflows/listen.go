// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/core/rabbitmq"
	amqp "github.com/rabbitmq/amqp091-go"
)

const retryAfter = time.Second

// Listen takes every event off the broker until ctx ends. Processes that
// listen to one queue share its events.
func (s *Service) Listen(ctx context.Context, ch *amqp.Channel, exchange, queue string) error {
	return rabbitmq.Consume(ctx, ch, rabbitmq.ConsumeConfig{
		Exchange: exchange, Queue: queue, BindingKeys: []string{"#"},
		Handler: func(ctx context.Context, body []byte) error {
			var env events.Envelope
			if err := json.Unmarshal(body, &env); err != nil || env.EventType == "" {
				s.d.Log.Warn("workflows: not an event", slog.Any("err", err), slog.Int("bytes", len(body)))
				return nil
			}
			// The database being away loses no event: it is taken once it is
			// back, and what was done of it already is not done twice.
			for {
				err := s.Take(ctx, env)
				if err == nil {
					return nil
				}
				s.d.Log.Warn("workflows: event not taken, trying again", slog.String("event", env.EventType), slog.Any("err", err))
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(retryAfter):
				}
			}
		},
	})
}

// Take takes an event: every workflow with a trigger of its name whose
// match the payload holds starts a run, and every step that waits for it
// goes on with the payload as its answer. An event heard twice starts one
// run.
func (s *Service) Take(ctx context.Context, env events.Envelope) error {
	payload := env.Payload
	if payload == nil {
		payload = map[string]any{}
	}
	// A run's end says how long its chain is; anything else starts one.
	chain := 0
	if n, ok := payload["chain"].(float64); ok && len(env.EventType) > len(runEvents) && env.EventType[:len(runEvents)] == runEvents {
		chain = int(n) + 1
	}
	var failed error
	for _, f := range s.d.Catalog.All() {
		if f.Definition == nil {
			continue
		}
		for _, t := range f.Definition.Triggers {
			if t.Type != TriggerMQ || t.RoutingKey != env.EventType || !holds(payload, matchOf(t.Match)) {
				continue
			}
			err := s.startBy(ctx, f.Definition, t, env.EventID, payload, chain)
			if refused(err) {
				s.d.Log.Warn("workflow not started by an event", slog.String("workflow", f.Name), slog.String("event", env.EventType), slog.Any("err", err))
				continue
			}
			failed = errors.Join(failed, err)
		}
	}
	return errors.Join(failed, s.resume(ctx, env.EventType, payload))
}

func matchOf(m map[string]any) any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func (s *Service) startBy(ctx context.Context, d *Definition, t Trigger, event uuid.UUID, payload map[string]any, chain int) error {
	if chain > chainMax {
		return fmt.Errorf("%w: a chain of %d runs is the longest there is", ErrBroken, chainMax)
	}
	args := map[string]any{}
	for k, v := range t.Args {
		args[k] = v
	}
	for arg, path := range t.ArgsFromPayload {
		if v, ok := at(payload, path); ok {
			args[arg] = v
		}
	}
	_, _, err := s.Start(ctx, Start{Workflow: d.Name, Args: args, Trigger: ByEvent, Chain: chain, Cause: event.String()})
	return err
}

func (s *Service) resume(ctx context.Context, event string, payload map[string]any) error {
	var waiting []*StepRun
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		waiting, err = s.d.Repo.WaitingFor(ctx, db, event)
		return err
	})
	for _, step := range waiting {
		if !holds(payload, matchOf(step.Args)) {
			continue
		}
		err = errors.Join(err, unlessStale(s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
			return s.settle(ctx, db, step, 0, Outcome{OK: true, Result: payload})
		})))
	}
	s.tell(ctx)
	return err
}
