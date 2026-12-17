// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plans

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/correlation"
	"github.com/aurelion-solutions/backplane/internal/core/events"
)

// What a plan tells. A workflow may start by one or wait for it.
const (
	EventApproved = "access.plan.approved"
	EventDone     = "access.plan.done"
	EventFailed   = "access.plan.failed"
)

const actorComponent = "inventory.access_plans"

// InTx runs fn in one database transaction.
type InTx func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error

// Deps bundles what the Service needs.
type Deps struct {
	Repo Repository
	InTx InTx
	Sink events.Sink
	Now  func() time.Time
}

// Service is the only writer of plans.
type Service struct{ d Deps }

// NewService wires the Service.
func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Service{d: d}
}

// Get returns a plan with its items.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (p *Plan, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		p, err = s.d.Repo.Get(ctx, db, id)
		return err
	})
	return p, err
}

// List returns plans, newest first, and how many there are.
func (s *Service) List(ctx context.Context, f Filter) (rows []*Plan, total int, err error) {
	if f.Status != "" && !slices.Contains([]string{PlanWaiting, PlanReady, PlanDone, PlanFailed, PlanSuperseded}, f.Status) {
		return nil, 0, fmt.Errorf("%w: there is no status %q", ErrBadFilter, f.Status)
	}
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		rows, total, err = s.d.Repo.List(ctx, db, f)
		return err
	})
	return rows, total, err
}

// Find returns the plan made for cause, in the caller's transaction, or
// ErrNotFound.
func (s *Service) Find(ctx context.Context, db bun.IDB, cause string) (*Plan, error) {
	return s.d.Repo.ByCause(ctx, db, cause)
}

// Make keeps a new plan of the principal, in the caller's transaction,
// in place of those not done yet. It decides whether a person must
// approve the plan.
func (s *Service) Make(ctx context.Context, db bun.IDB, p *Plan) error {
	now := s.d.Now()
	if err := s.d.Repo.Supersede(ctx, db, p.PrincipalID, now); err != nil {
		return err
	}
	p.ID, p.CreatedAt, p.UpdatedAt = uuid.New(), now, now
	p.NeedsApproval = slices.ContainsFunc(p.Items, (*Item).TakesAway)
	switch {
	case len(p.Items) == 0:
		p.Status = PlanDone
	case p.NeedsApproval:
		p.Status = PlanWaiting
	default:
		p.Status = PlanReady
	}
	if p.LeftOut == nil {
		p.LeftOut = []string{}
	}
	for n, i := range p.Items {
		i.ID, i.PlanID, i.Place, i.Status, i.UpdatedAt = uuid.New(), p.ID, n, ItemPlanned, now
		if i.Descriptor == nil {
			i.Descriptor = map[string]any{}
		}
	}
	return s.d.Repo.Insert(ctx, db, p)
}

// Promised says whether an open plan of somebody else makes an account
// of this name there.
func (s *Service) Promised(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, username string) (bool, error) {
	return s.d.Repo.Promised(ctx, db, applicationID, principalID, username)
}

// Begun says whether the principal's plans ever asked to make this account.
func (s *Service) Begun(ctx context.Context, i *Item, principalID uuid.UUID) (yes bool, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		yes, err = s.d.Repo.Begun(ctx, db, i.ApplicationID, principalID, i.Username)
		return err
	})
	return yes, err
}

// Approve lets a plan be carried out, its items of a later day too. It
// tells of the approval each time it is asked, so one that could not be
// told is approved again.
func (s *Service) Approve(ctx context.Context, id uuid.UUID, by string) (*Plan, error) {
	if by = strings.TrimSpace(by); by == "" {
		return nil, ErrNoApprover
	}
	var p *Plan
	err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) (err error) {
		if p, err = s.d.Repo.Get(ctx, db, id); err != nil {
			return err
		}
		if p.Status == PlanSuperseded {
			return ErrSuperseded
		}
		if p.Status != PlanWaiting {
			return nil
		}
		now := s.d.Now()
		p.Status, p.ApprovedBy, p.ApprovedAt, p.UpdatedAt = PlanReady, by, &now, now
		return s.d.Repo.Save(ctx, db, p)
	})
	if err != nil {
		return nil, err
	}
	return p, s.tell(ctx, EventApproved, p)
}

// MayStart returns the plan if it may be carried out: ErrNotApproved
// when it still needs a person, ErrSuperseded when it is out of date.
func (s *Service) MayStart(ctx context.Context, id uuid.UUID) (*Plan, error) {
	p, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if p.Status == PlanSuperseded {
		return nil, ErrSuperseded
	}
	if p.Status == PlanWaiting || (p.NeedsApproval && p.ApprovedAt == nil) {
		return nil, ErrNotApproved
	}
	return p, nil
}

// Due are the plans with an item that waited for its day, whose day has
// come, and that did not fail failures times already.
func (s *Service) Due(ctx context.Context, failures int) (ids []uuid.UUID, err error) {
	err = s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		ids, err = s.d.Repo.Due(ctx, db, s.d.Now(), failures)
		return err
	})
	return ids, err
}

// Begin marks an item as sent to the connector, before it is.
func (s *Service) Begin(ctx context.Context, i *Item) error {
	i.Status, i.Note, i.Asked, i.UpdatedAt = ItemDoing, "", true, s.d.Now()
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.SaveItem(ctx, db, i) })
}

// End closes an item. with is kept in the same transaction: what the
// item changed.
func (s *Service) End(ctx context.Context, i *Item, status, note string, with func(ctx context.Context, db bun.IDB) error) error {
	i.Status, i.Note, i.UpdatedAt = status, note, s.d.Now()
	if status == ItemFailed {
		i.Failures++
	}
	return s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error {
		if with != nil {
			if err := with(ctx, db); err != nil {
				return err
			}
		}
		return s.d.Repo.SaveItem(ctx, db, i)
	})
}

// Settle brings the plan's status to that of its items, and tells when
// the plan is over.
func (s *Service) Settle(ctx context.Context, p *Plan) error {
	was := p.Status
	p.Status = PlanDone
	for _, i := range p.Items {
		if i.Status == ItemFailed {
			p.Status = PlanFailed
			break
		}
		if i.Open() {
			p.Status = PlanReady
		}
	}
	if p.Status == was {
		return nil
	}
	p.UpdatedAt = s.d.Now()
	if err := s.d.InTx(ctx, func(ctx context.Context, db bun.IDB) error { return s.d.Repo.Save(ctx, db, p) }); err != nil {
		return err
	}
	switch p.Status {
	case PlanDone:
		return s.tell(ctx, EventDone, p)
	case PlanFailed:
		return s.tell(ctx, EventFailed, p)
	}
	return nil
}

func (s *Service) tell(ctx context.Context, eventType string, p *Plan) error {
	_, cid := correlation.Ensure(ctx)
	env, err := events.NewEnvelope(events.EnvelopeInput{
		EventType:     eventType,
		CorrelationID: cid,
		Payload: map[string]any{
			"plan":         p.ID.String(),
			"principal_id": p.PrincipalID.String(),
			"approved_by":  p.ApprovedBy,
		},
		ActorKind:  events.ParticipantComponent,
		ActorID:    actorComponent,
		TargetKind: events.ParticipantUser,
		TargetID:   p.PrincipalID.String(),
	})
	if err != nil {
		return err
	}
	if err := s.d.Sink.Emit(ctx, env); err != nil {
		return errors.Join(fmt.Errorf("tell of %s", eventType), err)
	}
	return nil
}
