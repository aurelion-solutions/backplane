// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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

// Service is the only writer of environments and systems.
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

// List returns every environment with its systems, by name.
func (s *Service) List(ctx context.Context, tenantID uuid.UUID) (rows []*Environment, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, err = s.d.Repo.List(ctx, db, tenantID)
		return err
	})
	return rows, err
}

// Get returns one environment with its systems.
func (s *Service) Get(ctx context.Context, tenantID, id uuid.UUID) (e *Environment, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		e, err = s.d.Repo.Get(ctx, db, tenantID, id)
		return err
	})
	return e, err
}

// Stands says whether the system stands in the environment; false when
// either is not there.
func (s *Service) Stands(ctx context.Context, tenantID, id, systemID uuid.UUID) (bool, error) {
	e, err := s.Get(ctx, tenantID, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for _, sys := range e.Systems {
		if sys.ID == systemID {
			return true, nil
		}
	}
	return false, nil
}

// Create makes an environment nothing stands in.
func (s *Service) Create(ctx context.Context, tenantID uuid.UUID, rawName string) (*Environment, error) {
	name, err := cleanName(rawName)
	if err != nil {
		return nil, err
	}
	now := s.d.Now()
	e := &Environment{ID: uuid.New(), TenantID: tenantID, Name: name, CreatedAt: now, UpdatedAt: now, Systems: []System{}}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.Save(ctx, db, e) })
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventEnvironmentCreated, environmentFacts(e))
	return e, nil
}

// Rename gives an environment another name.
func (s *Service) Rename(ctx context.Context, tenantID, id uuid.UUID, rawName string) (*Environment, error) {
	name, err := cleanName(rawName)
	if err != nil {
		return nil, err
	}
	e, err := s.change(ctx, tenantID, id, func(ctx context.Context, db bun.IDB, e *Environment) error {
		e.Name, e.UpdatedAt = name, s.d.Now()
		return s.d.Repo.Save(ctx, db, e)
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventEnvironmentRenamed, environmentFacts(e))
	return e, nil
}

// AddSystem stands a system in an environment: the one that has the name,
// its case aside, or a new one.
func (s *Service) AddSystem(ctx context.Context, tenantID, id uuid.UUID, rawName string) (*System, error) {
	name, err := cleanName(rawName)
	if err != nil {
		return nil, err
	}
	var system *System
	_, err = s.change(ctx, tenantID, id, func(ctx context.Context, db bun.IDB, _ *Environment) (err error) {
		if system, err = s.d.Repo.SystemNamed(ctx, db, tenantID, name); err != nil {
			return err
		}
		return s.d.Repo.Stand(ctx, db, id, system.ID)
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventEnvironmentSystemAdded, standingFacts(id, system.ID))
	return system, nil
}

// RemoveSystem takes a system out of an environment once no module of it
// is there. The system stays, in the other environments it stands in.
func (s *Service) RemoveSystem(ctx context.Context, tenantID, id, systemID uuid.UUID) error {
	_, err := s.change(ctx, tenantID, id, func(ctx context.Context, db bun.IDB, _ *Environment) error {
		return s.d.Repo.Unstand(ctx, db, id, systemID)
	})
	if err != nil {
		return err
	}
	s.emit(ctx, shared.EventEnvironmentSystemRemoved, standingFacts(id, systemID))
	return nil
}

// RenameSystem gives a system another name, in every environment it stands in.
func (s *Service) RenameSystem(ctx context.Context, tenantID, id uuid.UUID, rawName string) (system *System, err error) {
	name, err := cleanName(rawName)
	if err != nil {
		return nil, err
	}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		system, err = s.d.Repo.RenameSystem(ctx, db, tenantID, id, name)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventSystemRenamed, map[string]any{"system_id": id.String(), "name": name})
	return system, nil
}

// AddModule makes a part of a system, the same one in every environment
// the system stands in.
func (s *Service) AddModule(ctx context.Context, tenantID, systemID uuid.UUID, rawName string) (*Module, error) {
	name, err := cleanName(rawName)
	if err != nil {
		return nil, err
	}
	now := s.d.Now()
	m := &Module{ID: uuid.New(), SystemID: systemID, Name: name, CreatedAt: now, UpdatedAt: now}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.SaveModule(ctx, db, tenantID, m) })
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventModuleAdded, moduleFacts(m))
	return m, nil
}

// RenameModule gives a module another name, in every environment.
func (s *Service) RenameModule(ctx context.Context, tenantID, id uuid.UUID, rawName string) (m *Module, err error) {
	name, err := cleanName(rawName)
	if err != nil {
		return nil, err
	}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if m, err = s.d.Repo.Module(ctx, db, tenantID, id); err != nil {
			return err
		}
		m.Name, m.UpdatedAt = name, s.d.Now()
		return s.d.Repo.SaveModule(ctx, db, tenantID, m)
	})
	if err != nil {
		return nil, err
	}
	s.emit(ctx, shared.EventModuleRenamed, moduleFacts(m))
	return m, nil
}

// RemoveModule removes a module once no instance of it stands anywhere.
func (s *Service) RemoveModule(ctx context.Context, tenantID, id uuid.UUID) error {
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		return s.d.Repo.DeleteModule(ctx, db, tenantID, id)
	})
	if err != nil {
		return err
	}
	s.emit(ctx, shared.EventModuleRemoved, map[string]any{"module_id": id.String()})
	return nil
}

// ModuleOf returns a module, and so the system it is a part of.
func (s *Service) ModuleOf(ctx context.Context, tenantID, id uuid.UUID) (m *Module, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		m, err = s.d.Repo.Module(ctx, db, tenantID, id)
		return err
	})
	return m, err
}

// Resources returns every resource of every system and instance there is.
func (s *Service) Resources(ctx context.Context, tenantID uuid.UUID) (rows []Resource, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, err = s.d.Repo.Resources(ctx, db, tenantID)
		return err
	})
	return rows, err
}

// SetResources puts these in place of every resource there was, each
// once; told only when that changes what there is. ErrInvalid for one
// without an object, ErrNotPlaced for one that does not stand as it says.
func (s *Service) SetResources(ctx context.Context, tenantID uuid.UUID, rs []Resource) error {
	seen := map[string]bool{}
	given := make([]Resource, 0, len(rs))
	for _, r := range rs {
		r.ObjectID = strings.TrimSpace(r.ObjectID)
		if r.ObjectID == "" || len(r.ObjectID) > maxObjectID {
			return fmt.Errorf("%w: object_id is 1 to %d characters", ErrInvalid, maxObjectID)
		}
		if k := resourceKey(r); !seen[k] {
			seen[k] = true
			given = append(given, r)
		}
	}
	changed := false
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		before, err := s.d.Repo.Resources(ctx, db, tenantID)
		if err != nil {
			return err
		}
		changed = len(before) != len(given) || slices.ContainsFunc(before, func(r Resource) bool { return !seen[resourceKey(r)] })
		if !changed {
			return nil
		}
		return s.d.Repo.SetResources(ctx, db, tenantID, given)
	})
	if err == nil && changed {
		s.emit(ctx, shared.EventResourcesSet, map[string]any{"count": len(given)})
	}
	return err
}

func resourceKey(r Resource) string {
	instance := ""
	if r.InstanceID != nil {
		instance = r.InstanceID.String()
	}
	return r.EnvironmentID.String() + " " + r.SystemID.String() + " " + instance + " " + r.ObjectID
}

// change does something to an environment that is there, in one transaction.
func (s *Service) change(
	ctx context.Context, tenantID, id uuid.UUID,
	do func(ctx context.Context, db bun.IDB, e *Environment) error,
) (e *Environment, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if e, err = s.d.Repo.Get(ctx, db, tenantID, id); err != nil {
			return err
		}
		return do(ctx, db, e)
	})
	return e, err
}

func environmentFacts(e *Environment) map[string]any {
	return map[string]any{"environment_id": e.ID.String(), "name": e.Name}
}

func moduleFacts(m *Module) map[string]any {
	return map[string]any{"module_id": m.ID.String(), "system_id": m.SystemID.String(), "name": m.Name}
}

func standingFacts(environmentID, systemID uuid.UUID) map[string]any {
	return map[string]any{"environment_id": environmentID.String(), "system_id": systemID.String()}
}

// emit tells what was done. The change is committed by now, so a broker
// that does not answer is logged, not returned as a failed change.
func (s *Service) emit(ctx context.Context, eventType string, facts map[string]any) {
	if s.d.Sink == nil {
		return
	}
	_, cid := correlation.Ensure(ctx)
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: cid,
		Payload:       facts,
		ActorKind:     events.ParticipantComponent,
		ActorID:       shared.EventActorComponentEnvironments,
	})
	if err == nil {
		err = s.d.Sink.Emit(ctx, env)
	}
	if err != nil {
		s.d.Log.Error("environments: event not sent", slog.String("event", eventType), slog.Any("err", err))
	}
}
