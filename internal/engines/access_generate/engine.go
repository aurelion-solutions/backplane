// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_generate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/inventory/capabilities"
	"github.com/aurelion-solutions/backplane/internal/inventory/employments"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/org_units"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
)

// ErrNoRules says no cartridge has a rule that gives access. Taken for
// "nobody is to have anything" it would take everything from everyone.
var ErrNoRules = errors.New("access_generate: no cartridge has a rule that gives access")

// Engine is the access_generate orchestration object. It is
// stateless beyond its dependencies and safe for concurrent use.
type Engine struct {
	deps Deps
}

// Deps wires the engine to its collaborators.
//
// Cartridges is where the rules live: every cartridge's policies of the
// inheritance mechanism, and every one that gives access. They are read
// anew for each Recompute, so a changed rule counts from the next one on.
//
// Rules evaluates the rules that give access.
//
// Events is told of the initiatives made and withdrawn once the
// transaction has committed.
type Deps struct {
	Cartridges  cartridges.Provider
	Rules       Rules
	Initiatives initiatives.Repository

	// What a principal is known by. Read only.
	Principals   principals.Repository
	Employments  employments.Repository
	OrgUnits     org_units.Repository
	Applications applications.Repository
	Capabilities capabilities.Repository

	DB     *bun.DB
	Events EventSink
	Actor  string // value to stamp into `Initiative.Actor` on Create
	Now    func() time.Time
}

// RecomputeFilter narrows what Recompute touches. When empty, the
// entire (principal, ∀ applications, ∀ capabilities) scope is
// rebuilt.
//
// Filters are advisory at the diff stage: planned initiatives
// outside the filter are dropped before the diff is computed, so
// they stay untouched in the DB. This lets a "review account X"
// trigger update only the slice it cares about without recomputing
// the whole principal.
type RecomputeFilter struct {
	ApplicationID *uuid.UUID
	CapabilityID  *uuid.UUID
}

// RecomputeResult is what Recompute hands back to the caller.
//
// Events is what is to be told once the surrounding transaction has
// committed. LeftOut is what a rule gives and nobody here can: a system
// that is not among the applications, or a right inside one.
type RecomputeResult struct {
	Created    []uuid.UUID
	Tombstoned []uuid.UUID
	Events     []PendingEvent
	LeftOut    []string
}

// New constructs the engine.
func New(d Deps) (*Engine, error) {
	if d.Cartridges == nil {
		return nil, errors.New("access_generate: Cartridges required")
	}
	if d.Rules == nil {
		return nil, errors.New("access_generate: Rules required")
	}
	if d.Initiatives == nil {
		return nil, errors.New("access_generate: Initiatives required")
	}
	if d.Principals == nil {
		return nil, errors.New("access_generate: Principals required")
	}
	if d.Employments == nil {
		return nil, errors.New("access_generate: Employments required")
	}
	if d.OrgUnits == nil {
		return nil, errors.New("access_generate: OrgUnits required")
	}
	if d.Applications == nil {
		return nil, errors.New("access_generate: Applications required")
	}
	if d.Capabilities == nil {
		return nil, errors.New("access_generate: Capabilities required")
	}
	if d.DB == nil {
		return nil, errors.New("access_generate: DB required")
	}
	if d.Events == nil {
		return nil, errors.New("access_generate: Events required")
	}
	if d.Actor == "" {
		return nil, errors.New("access_generate: Actor required")
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Engine{deps: d}, nil
}

// Recompute brings the principal's initiatives to what the rules say
// now, in a transaction of its own, and tells what changed.
func (e *Engine) Recompute(ctx context.Context, principalID uuid.UUID, f RecomputeFilter) (*RecomputeResult, error) {
	var result *RecomputeResult
	err := e.deps.DB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) (err error) {
		result, err = e.RecomputeIn(ctx, tx, principalID, f)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, e.Tell(ctx, result)
}

// RecomputeIn is Recompute inside the caller's transaction. The caller
// hands the result to Tell once it has committed.
//
// A rule that cannot be read or evaluated fails the whole of it: access
// is never withdrawn because a rule is broken.
func (e *Engine) RecomputeIn(ctx context.Context, tx bun.IDB, principalID uuid.UUID, f RecomputeFilter) (*RecomputeResult, error) {
	result := &RecomputeResult{}
	correlationID := newCorrelationID()
	planned, leftOut, err := e.collectPlanned(ctx, principalID, f)
	if err != nil {
		return nil, fmt.Errorf("collect planned: %w", err)
	}
	result.LeftOut = leftOut
	current, err := e.loadCurrent(ctx, tx, principalID, f)
	if err != nil {
		return nil, fmt.Errorf("load current: %w", err)
	}
	toCreate, toTombstone := diff(planned, current)
	for _, p := range toCreate {
		ini, err := e.createInitiative(ctx, tx, principalID, p)
		if err != nil {
			return nil, fmt.Errorf("create initiative: %w", err)
		}
		result.Created = append(result.Created, ini.ID)
		result.Events = append(result.Events, eventCreated(ini, correlationID))
	}
	for _, c := range toTombstone {
		if err := e.deps.Initiatives.Tombstone(ctx, tx, c.ID); err != nil {
			return nil, fmt.Errorf("tombstone initiative %s: %w", c.ID, err)
		}
		result.Tombstoned = append(result.Tombstoned, c.ID)
		result.Events = append(result.Events, eventTombstoned(c, correlationID))
	}
	return result, nil
}

// Tell publishes what a RecomputeIn changed.
func (e *Engine) Tell(ctx context.Context, result *RecomputeResult) error {
	for _, ev := range result.Events {
		env, err := events.NewEnvelope(ev.Envelope)
		if err != nil {
			return fmt.Errorf("build envelope %s: %w", ev.Topic, err)
		}
		if err := e.deps.Events.Emit(ctx, env); err != nil {
			return fmt.Errorf("emit %s: %w", ev.Topic, err)
		}
	}
	return nil
}

// collectPlanned merges what each source says the principal is to have.
func (e *Engine) collectPlanned(ctx context.Context, principalID uuid.UUID, f RecomputeFilter) ([]plannedInitiative, []string, error) {
	inheritance, giving, err := e.loadRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	if len(inheritance)+len(giving) == 0 {
		return nil, nil, ErrNoRules
	}
	who, err := e.subject(ctx, principalID)
	if err != nil {
		return nil, nil, err
	}
	out, err := e.inherited(ctx, who, inheritance)
	if err != nil {
		return nil, nil, fmt.Errorf("inheritance: %w", err)
	}
	given, leftOut, err := e.given(ctx, who, giving)
	if err != nil {
		return nil, nil, err
	}
	return applyFilter(append(out, given...), f), leftOut, nil
}

// loadCurrent returns what this engine gave the principal and what still
// stands, or will from a day to come. What people asked for is not the
// engine's to withdraw.
func (e *Engine) loadCurrent(ctx context.Context, tx bun.IDB, principalID uuid.UUID, f RecomputeFilter) ([]*initiatives.Initiative, error) {
	list, _, err := e.deps.Initiatives.List(ctx, tx, initiatives.ListFilter{
		PrincipalID:   &principalID,
		ApplicationID: f.ApplicationID,
		CapabilityID:  f.CapabilityID,
		Standing:      true,
	})
	return slices.DeleteFunc(list, func(i *initiatives.Initiative) bool {
		return !strings.HasPrefix(i.Actor, e.deps.Actor+":")
	}), err
}

// createInitiative persists one plannedInitiative as a new active
// row. Actor / Justification carry the engine's signature so the
// audit trail says where the row came from.
func (e *Engine) createInitiative(ctx context.Context, tx bun.IDB, principalID uuid.UUID, p plannedInitiative) (*initiatives.Initiative, error) {
	ini := &initiatives.Initiative{
		ID:            uuid.New(),
		PrincipalID:   principalID,
		ApplicationID: p.ApplicationID,
		CapabilityID:  p.CapabilityID,
		State:         p.State,
		Kind:          p.Kind,
		Justification: p.Justification,
		Actor:         e.deps.Actor + ":" + p.SourceRuleID,
		ValidUntil:    p.ValidUntil,
	}
	if p.ValidFrom != nil {
		ini.ValidFrom = *p.ValidFrom
	}
	if err := e.deps.Initiatives.Create(ctx, tx, ini); err != nil {
		return nil, err
	}
	return ini, nil
}

// applyFilter drops planned entries that fall outside the scope of
// the filter. Comparing on the same shape the repository's ListFilter
// uses keeps the diff symmetric on both sides.
func applyFilter(in []plannedInitiative, f RecomputeFilter) []plannedInitiative {
	if f.ApplicationID == nil && f.CapabilityID == nil {
		return in
	}
	out := in[:0]
	for _, p := range in {
		if f.ApplicationID != nil && p.ApplicationID != *f.ApplicationID {
			continue
		}
		if f.CapabilityID != nil {
			if p.CapabilityID == nil || *p.CapabilityID != *f.CapabilityID {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}
