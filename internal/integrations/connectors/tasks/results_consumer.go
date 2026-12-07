// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	amqp "github.com/rabbitmq/amqp091-go"
)

// retryEvery is how long the consumer waits before it takes again a
// message it could not keep.
const retryEvery = time.Second

// ResultsConsumerConfig wires the consumer to the topic exchange
// connectors publish their answers on.
type ResultsConsumerConfig struct {
	// Channel is the AMQP channel the consumer subscribes on. The
	// composition root owns its lifecycle; the consumer never closes it.
	Channel *amqp.Channel

	// Exchange is the durable topic exchange carrying taken and result
	// messages; the routing key is the connector's name.
	Exchange string

	// Queue is the durable queue this consumer subscribes to. Multiple
	// backplane instances share it, so each answer is handled once.
	Queue string

	// Fetch is handed each fetch: a connector asking for a package comes
	// on the same exchange and answers no task. It is answered now or
	// not at all — the connector does not wait long — so the message is
	// never taken again. Nil drops fetches.
	Fetch func(ctx context.Context, raw []byte)
}

// RunResultsConsumer blocks until ctx is cancelled, handing each fetch
// to cfg.Fetch and every other
// message to svc.Accept. A refused message is logged and dropped. One
// that could not be kept — the database is away — goes back to the
// queue: a result is not lost for that.
func RunResultsConsumer(ctx context.Context, log *slog.Logger, svc *Service, cfg ResultsConsumerConfig) error {
	if cfg.Channel == nil {
		return fmt.Errorf("tasks/results_consumer: nil channel")
	}
	if cfg.Exchange == "" || cfg.Queue == "" {
		return fmt.Errorf("tasks/results_consumer: exchange and queue required")
	}
	if _, err := cfg.Channel.QueueDeclare(cfg.Queue, true, false, false, false, nil); err != nil {
		return fmt.Errorf("tasks/results_consumer: declare queue %q: %w", cfg.Queue, err)
	}
	if err := cfg.Channel.QueueBind(cfg.Queue, "#", cfg.Exchange, false, nil); err != nil {
		return fmt.Errorf("tasks/results_consumer: bind %q: %w", cfg.Queue, err)
	}
	deliveries, err := cfg.Channel.Consume(cfg.Queue, "", false, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("tasks/results_consumer: consume: %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case d, ok := <-deliveries:
			if !ok {
				return fmt.Errorf("tasks/results_consumer: delivery channel closed")
			}
			if wire.TypeOf(d.Body) == wire.TypeFetch {
				if cfg.Fetch != nil {
					cfg.Fetch(ctx, d.Body)
				}
				_ = d.Ack(false)
				continue
			}
			task, err := svc.Accept(ctx, d.Body)
			switch {
			case errors.Is(err, ErrAnswerRefused):
				log.Warn("connector answer refused", slog.String("err", err.Error()))
				_ = d.Ack(false)
			case err != nil:
				log.Error("connector answer not kept", slog.String("err", err.Error()))
				_ = d.Nack(false, true)
				// Not in a spin: the same message is back at once.
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(retryEvery):
				}
			default:
				log.Debug("connector answer",
					slog.String("task_id", task.ID.String()),
					slog.String("connector", task.Connector),
					slog.String("status", task.Status),
				)
				_ = d.Ack(false)
			}
		}
	}
}
