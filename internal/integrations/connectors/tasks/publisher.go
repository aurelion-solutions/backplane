// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// AMQPPublisher puts tasks on the tasks exchange, routing key = the
// connector's name.
type AMQPPublisher struct {
	mu       sync.Mutex
	channel  *amqp.Channel
	exchange string
}

// NewAMQPPublisher publishes on channel, which it must have to itself:
// the composition root owns its lifecycle. exchange is the durable
// direct exchange connectors bind their task queues to.
func NewAMQPPublisher(channel *amqp.Channel, exchange string) *AMQPPublisher {
	return &AMQPPublisher{channel: channel, exchange: exchange}
}

// Publish declares the connector's queue as the connector itself does —
// so a task sent before the connector's first start waits for it
// instead of vanishing — and publishes the task there. The broker drops
// it once lifetime has passed.
//
// With every, no queue is declared: each running instance keeps one of
// its own under the connector's name, and the task goes to those. An
// instance that is not running does not get it later.
func (p *AMQPPublisher) Publish(ctx context.Context, connector string, raw []byte, lifetime time.Duration, every bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !every {
		queue := p.exchange + "." + connector
		if _, err := p.channel.QueueDeclare(queue, true, false, false, false, nil); err != nil {
			return fmt.Errorf("tasks/publisher: declare %s: %w", queue, err)
		}
		if err := p.channel.QueueBind(queue, connector, p.exchange, false, nil); err != nil {
			return fmt.Errorf("tasks/publisher: bind %s: %w", queue, err)
		}
	}
	err := p.channel.PublishWithContext(ctx, p.exchange, connector, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Expiration:   strconv.FormatInt(lifetime.Milliseconds(), 10),
		Body:         raw,
	})
	if err != nil {
		return fmt.Errorf("tasks/publisher: publish to %s: %w", p.exchange, err)
	}
	return nil
}
