// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/inventory/shared"
)

// EventSink mirrors core/events.Sink.
type EventSink interface {
	Emit(ctx context.Context, env events.Envelope) error
}

// InTx runs fn in one database transaction.
type InTx func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error

// Deps bundles what the Service needs.
type Deps struct {
	Repo Repository
	InTx InTx
	Sink EventSink
	Now  func() time.Time
	Log  *slog.Logger
}

// Service is the only writer of teams.
type Service struct{ d Deps }

// NewService wires the Service.
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	return &Service{d: d}
}

// List returns every team, by name.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID) (rows []*Team, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, err = s.d.Repo.List(ctx, db, tenantID)
		return err
	})
	return rows, err
}

// Get returns one team.
func (s *Service) Get(ctx context.Context, tenantID, id uuid.UUID) (t *Team, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		t, err = s.d.Repo.Get(ctx, db, tenantID, id)
		return err
	})
	return t, err
}

// Create makes a team of these people.
func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, in Payload) (*Team, error) {
	now := s.d.Now()
	t := &Team{ID: uuid.New(), TenantID: tenantID, CreatedAt: now}
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.save(ctx, db, t, in) })
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventTeamCreated, t)
	return t, nil
}

// Replace gives a team this name and these people.
func (s *Service) Replace(ctx context.Context, tenantID, id uuid.UUID, in Payload) (*Team, error) {
	var t *Team
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		if t, err = s.d.Repo.Get(ctx, db, tenantID, id); err != nil {
			return err
		}
		return s.save(ctx, db, t, in)
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventTeamUpdated, t)
	return t, nil
}

// Delete removes a team; its people stay.
func (s *Service) Delete(ctx context.Context, tenantID, id uuid.UUID) error {
	var t *Team
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		if t, err = s.d.Repo.Get(ctx, db, tenantID, id); err != nil {
			return err
		}
		return s.d.Repo.Delete(ctx, db, id)
	})
	if err != nil {
		return err
	}
	s.emit(ctx, shared.EventTeamDeleted, t)
	return nil
}

func (s *Service) save(ctx context.Context, db bun.IDB, t *Team, in Payload) error {
	name, err := cleanName(in.Name)
	if err != nil {
		return err
	}
	// Each once, in the order a read gives them.
	members := append([]uuid.UUID{}, in.Members...)
	slices.SortFunc(members, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	t.Name, t.Members, t.UpdatedAt = name, slices.Compact(members), s.d.Now()
	if err := s.d.Repo.Save(ctx, db, t); err != nil {
		return err
	}
	return s.d.Repo.SetMembers(ctx, db, t)
}

// emit tells what was done. The change is committed by now, so a broker
// that does not answer is logged, not returned as a failed change.
func (s *Service) emit(ctx context.Context, eventType string, t *Team) {
	if s.d.Sink == nil {
		return
	}
	_, cid := correlation.Ensure(ctx)
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: cid,
		Payload:       map[string]any{"team_id": t.ID.String(), "name": t.Name, "members": t.Members},
		ActorKind:     events.ParticipantComponent,
		ActorID:       shared.EventActorComponentTeams,
	})
	if err == nil {
		err = s.d.Sink.Emit(ctx, env)
	}
	if err != nil {
		s.d.Log.Error("teams: event not sent", slog.String("event", eventType), slog.Any("err", err))
	}
}
