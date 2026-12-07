// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/aurelion-solutions/backplane/internal/core/rabbitmq"
	amqp "github.com/rabbitmq/amqp091-go"
)

// HeartbeatConsumerConfig wires the consumer to the topic exchange
// connectors publish their heartbeats on.
type HeartbeatConsumerConfig struct {
	// Channel is the AMQP channel the consumer subscribes on. The
	// composition root owns its lifecycle; the consumer never closes it.
	Channel *amqp.Channel

	// Exchange is the durable topic exchange carrying heartbeats; the
	// routing key is the connector's name.
	Exchange string

	// Queue is the durable queue this consumer subscribes to. Multiple
	// backplane instances share the same queue name so the broker hands
	// each heartbeat to exactly one of them.
	Queue string
}

// RunHeartbeatConsumer blocks until ctx is cancelled, handing each
// incoming message to svc.AcceptHeartbeat. A refused heartbeat is
// logged and dropped (no requeue): whoever can write to the broker can
// make noise, never a registration.
func RunHeartbeatConsumer(
	ctx context.Context,
	log *slog.Logger,
	svc *Service,
	cfg HeartbeatConsumerConfig,
) error {
	if cfg.Channel == nil {
		return fmt.Errorf("connectors/heartbeat_consumer: nil channel")
	}
	if cfg.Exchange == "" || cfg.Queue == "" {
		return fmt.Errorf("connectors/heartbeat_consumer: exchange and queue required")
	}

	handler := func(hctx context.Context, body []byte) error {
		inst, err := svc.AcceptHeartbeat(hctx, body)
		switch {
		case errors.Is(err, ErrHeartbeatRefused):
			log.Warn("connector heartbeat refused", slog.String("err", err.Error()))
		case err != nil:
			log.Error("connector heartbeat not recorded", slog.String("err", err.Error()))
		default:
			log.Debug("connector heartbeat",
				slog.String("instance_id", inst.InstanceID),
				slog.String("kind", inst.Kind),
			)
		}
		return nil // a heartbeat is never requeued: the next one is seconds away
	}

	return rabbitmq.Consume(ctx, cfg.Channel, rabbitmq.ConsumeConfig{
		Exchange:    cfg.Exchange,
		Queue:       cfg.Queue,
		BindingKeys: []string{"#"},
		Handler:     handler,
	})
}
