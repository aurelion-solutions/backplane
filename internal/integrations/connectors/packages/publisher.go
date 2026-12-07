// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"context"
	"fmt"
	"sync"

	amqp "github.com/rabbitmq/amqp091-go"
)

// AMQPPublisher puts the parts of a package on the packages exchange,
// routing key = the connector's name, a dot, the instance that asked.
type AMQPPublisher struct {
	mu       sync.Mutex
	channel  *amqp.Channel
	exchange string
}

// NewAMQPPublisher publishes on channel, which it must have to itself:
// the composition root owns its lifecycle. exchange is the durable
// direct exchange an instance binds its own queue to before it asks.
func NewAMQPPublisher(channel *amqp.Channel, exchange string) (*AMQPPublisher, error) {
	if err := channel.ExchangeDeclare(exchange, amqp.ExchangeDirect, true, false, false, false, nil); err != nil {
		return nil, fmt.Errorf("packages/publisher: declare %s: %w", exchange, err)
	}
	return &AMQPPublisher{channel: channel, exchange: exchange}, nil
}

// Publish sends one part. It is not kept by the broker: the instance
// that asked reads it now, or has stopped waiting.
func (p *AMQPPublisher) Publish(ctx context.Context, connector, instance string, raw []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	err := p.channel.PublishWithContext(ctx, p.exchange, connector+"."+instance, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Transient,
		Body:         raw,
	})
	if err != nil {
		return fmt.Errorf("packages/publisher: publish to %s: %w", p.exchange, err)
	}
	return nil
}
