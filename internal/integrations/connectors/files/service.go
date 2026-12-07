// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

const (
	defaultListLimit = 200
	maxListLimit     = 1000
)

// recordEnvelope is the field of a lake record that holds the message
// as the agent sent it, signature and all.
const recordEnvelope = "envelope"

// Instances is what the slice needs of the connector registry: the
// registered connector of a name, or connectors.ErrInstanceNotFound.
type Instances interface {
	GetByInstanceID(ctx context.Context, instanceID string) (*connectors.ConnectorInstance, error)
}

// Service checks files messages and keeps them.
type Service struct {
	repo      Repository
	instances Instances
	now       func() time.Time
}

// NewService wires a Service. A nil now means the wall clock.
func NewService(repo Repository, instances Instances, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{repo: repo, instances: instances, now: now}
}

// read checks that raw is a files message signed with the key its
// sender is registered with. Its age is not checked: a message that
// waited in a queue or in the lake is still worth keeping, and one sent
// twice is told by its id.
func (s *Service) read(ctx context.Context, raw []byte) (wire.Envelope, error) {
	from, err := wire.Sender(raw)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("%w: not an envelope", ErrRefused)
	}
	inst, err := s.instances.GetByInstanceID(ctx, from)
	if err != nil {
		if errors.Is(err, connectors.ErrInstanceNotFound) {
			return wire.Envelope{}, fmt.Errorf("%w: %q is not registered", ErrRefused, from)
		}
		return wire.Envelope{}, err
	}
	env, err := wire.ReadLate(raw, inst.InstanceID, wire.Center, inst.SigningKey)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("%w: %v", ErrRefused, err)
	}
	if env.Type != wire.TypeFiles {
		return wire.Envelope{}, fmt.Errorf("%w: a %q, not files", ErrRefused, env.Type)
	}
	if _, err := uuid.Parse(env.ID); err != nil {
		return wire.Envelope{}, fmt.Errorf("%w: its id is not a UUID", ErrRefused)
	}
	return env, nil
}

// Open is the ingest side: it checks a message off the ingest exchange
// and answers who sent it and the record the lake keeps — the message
// whole, under its own id. A message that does not check is ErrRefused.
func (s *Service) Open(ctx context.Context, raw []byte) (string, map[string]any, error) {
	env, err := s.read(ctx, raw)
	if err != nil {
		return "", nil, err
	}
	return env.From, map[string]any{"external_id": env.ID, recordEnvelope: string(raw)}, nil
}

// Keep stores the messages of lake records inside db, in the order the
// agents sent them. Each is checked again, so a record that reached the
// lake by another road than Open is not kept; refused says how many.
func (s *Service) Keep(ctx context.Context, db bun.IDB, records []map[string]any) (kept, refused int, err error) {
	now := s.now()
	messages := make([]*Message, 0, len(records))
	for _, rec := range records {
		raw, _ := rec[recordEnvelope].(string)
		env, err := s.read(ctx, []byte(raw))
		if err != nil {
			if errors.Is(err, ErrRefused) {
				refused++
				continue
			}
			return 0, refused, err
		}
		messages = append(messages, &Message{
			ID:            uuid.MustParse(env.ID),
			Connector:     env.From,
			CorrelationID: env.CorrelationID,
			SentAt:        env.At.UTC(),
			Body:          env.Body,
			ReceivedAt:    now,
		})
	}
	// A message's id is a UUIDv7: sorted, they are in the order sent.
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].ID.String() < messages[j].ID.String() })
	kept, err = s.repo.Keep(ctx, db, messages)
	return kept, refused, err
}

// List returns the messages kept after seq, oldest first.
func (s *Service) List(ctx context.Context, after int64, limit int) ([]*Message, error) {
	if limit < 1 || limit > maxListLimit {
		limit = defaultListLimit
	}
	return s.repo.List(ctx, max(after, 0), limit)
}
