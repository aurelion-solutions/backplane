// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package planstest keeps plans of access in memory, for tests.
package planstest

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/events"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
)

// Memory is a Repository and the events told. Plans come out as copies,
// as from a database.
type Memory struct {
	plans []access_plans.Plan
	Told  []events.Envelope
}

// Service is the service of the plans in m, at the time now tells.
func (m *Memory) Service(now func() time.Time) *access_plans.Service {
	return access_plans.NewService(access_plans.Deps{Repo: m, InTx: InTx, Sink: m, Now: now})
}

// InTx runs fn with no database.
func InTx(ctx context.Context, fn func(context.Context, bun.IDB) error) error { return fn(ctx, nil) }

// Emit implements events.Sink.
func (m *Memory) Emit(_ context.Context, e events.Envelope) error {
	m.Told = append(m.Told, e)
	return nil
}

func clone(p access_plans.Plan) *access_plans.Plan {
	p.Items = slices.Clone(p.Items)
	for n, i := range p.Items {
		c := *i
		p.Items[n] = &c
	}
	return &p
}

func (m *Memory) find(keep func(*access_plans.Plan) bool) (*access_plans.Plan, error) {
	for n := range m.plans {
		if keep(&m.plans[n]) {
			return &m.plans[n], nil
		}
	}
	return nil, access_plans.ErrNotFound
}

func (m *Memory) Insert(_ context.Context, _ bun.IDB, p *access_plans.Plan) error {
	m.plans = append(m.plans, *clone(*p))
	return nil
}

func (m *Memory) Get(_ context.Context, _ bun.IDB, id uuid.UUID) (*access_plans.Plan, error) {
	p, err := m.find(func(p *access_plans.Plan) bool { return p.ID == id })
	if err != nil {
		return nil, err
	}
	return clone(*p), nil
}

func (m *Memory) ByCause(_ context.Context, _ bun.IDB, cause string) (*access_plans.Plan, error) {
	p, err := m.find(func(p *access_plans.Plan) bool { return p.Cause == cause })
	if err != nil {
		return nil, err
	}
	return clone(*p), nil
}

func (m *Memory) List(_ context.Context, _ bun.IDB, f access_plans.Filter) ([]*access_plans.Plan, int, error) {
	out := []*access_plans.Plan{}
	for _, p := range m.plans {
		if (f.PrincipalID == nil || p.PrincipalID == *f.PrincipalID) && (f.Status == "" || p.Status == f.Status) {
			out = append(out, clone(p))
		}
	}
	return out, len(out), nil
}

func (m *Memory) Due(_ context.Context, _ bun.IDB, now time.Time, failures int) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	for _, p := range m.plans {
		if (p.Status == access_plans.PlanReady || p.Status == access_plans.PlanFailed) &&
			slices.ContainsFunc(p.Items, func(i *access_plans.Item) bool {
				return i.NotBefore != nil && i.Due(now) && i.Failures < failures
			}) {
			ids = append(ids, p.ID)
		}
	}
	return ids, nil
}

func (m *Memory) Supersede(_ context.Context, _ bun.IDB, principalID uuid.UUID, _ time.Time) error {
	for n := range m.plans {
		if m.plans[n].PrincipalID == principalID && m.plans[n].Status != access_plans.PlanDone {
			m.plans[n].Status = access_plans.PlanSuperseded
		}
	}
	return nil
}

func (m *Memory) Save(_ context.Context, _ bun.IDB, p *access_plans.Plan) error {
	have, err := m.find(func(h *access_plans.Plan) bool { return h.ID == p.ID })
	if err == nil {
		have.Status, have.ApprovedBy, have.ApprovedAt = p.Status, p.ApprovedBy, p.ApprovedAt
	}
	return err
}

func (m *Memory) SaveItem(_ context.Context, _ bun.IDB, i *access_plans.Item) error {
	have, err := m.find(func(h *access_plans.Plan) bool { return h.ID == i.PlanID })
	if err == nil {
		c := *i
		have.Items[i.Place] = &c
	}
	return err
}

func (m *Memory) Promised(context.Context, bun.IDB, uuid.UUID, uuid.UUID, string) (bool, error) {
	return false, nil
}

func (m *Memory) Begun(_ context.Context, _ bun.IDB, applicationID, principalID uuid.UUID, username string) (bool, error) {
	for _, p := range m.plans {
		for _, i := range p.Items {
			if p.PrincipalID == principalID && i.ApplicationID == applicationID && i.Username == username &&
				i.Operation == access_plans.OpCreate && i.Asked {
				return true, nil
			}
		}
	}
	return false, nil
}
