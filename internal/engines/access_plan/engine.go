// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plan

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/accounts"
	"github.com/aurelion-solutions/backplane/internal/inventory/employments"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/org_units"
	"github.com/aurelion-solutions/backplane/internal/inventory/persons"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
)

// Generator brings the initiatives of a principal to what the rules say
// now, inside the transaction. leftOut is what the rules give and nobody
// here can; tell is called once the transaction has committed.
// access_generate does it; the composition root brings it here.
type Generator interface {
	Generate(ctx context.Context, tx bun.IDB, principalID uuid.UUID) (leftOut []string, tell func(context.Context) error, err error)
}

// Accounts is what the engine asks of the kept accounts.
type Accounts interface {
	OfPrincipal(ctx context.Context, db bun.IDB, principalID uuid.UUID) ([]*accounts.Account, error)
	Taken(ctx context.Context, db bun.IDB, applicationID, principalID uuid.UUID, name string) (bool, error)
}

// Lock keeps two plans of a principal, or a plan and its carrying out,
// from going on at once, until the transaction ends.
type Lock func(ctx context.Context, tx bun.IDB, principalID uuid.UUID) error

// Deps wires the engine.
type Deps struct {
	InTx         access_plans.InTx
	Lock         Lock
	Generator    Generator
	Plans        *access_plans.Service
	Initiatives  initiatives.Repository
	Accounts     Accounts
	Principals   principals.Repository
	Employments  employments.Repository
	Persons      persons.Repository
	OrgUnits     org_units.Repository
	Applications applications.Repository
	Cartridges   cartridges.Provider
	Now          func() time.Time
}

// Engine makes plans.
type Engine struct{ d Deps }

// New constructs the engine.
func New(d Deps) *Engine {
	if d.Now == nil {
		d.Now = func() time.Time { return time.Now().UTC() }
	}
	return &Engine{d: d}
}

// Plan writes down what is to be done for the principal to have the
// accounts the rules give it now. Asked again for the same cause it
// answers with the plan it made then. A new plan takes the place of the
// principal's earlier one that was not done.
func (e *Engine) Plan(ctx context.Context, principalID uuid.UUID, cause string) (*access_plans.Plan, error) {
	if cause == "" {
		return nil, errors.New("access_plan: cause is required")
	}
	var plan *access_plans.Plan
	tell := func(context.Context) error { return nil }
	err := e.d.InTx(ctx, func(ctx context.Context, tx bun.IDB) error {
		if err := e.d.Lock(ctx, tx, principalID); err != nil {
			return err
		}
		made, err := e.d.Plans.Find(ctx, tx, cause)
		if err == nil {
			plan = made
			return nil
		}
		if !errors.Is(err, access_plans.ErrNotFound) {
			return err
		}
		var leftOut []string
		if leftOut, tell, err = e.d.Generator.Generate(ctx, tx, principalID); err != nil {
			return err
		}
		plan = &access_plans.Plan{PrincipalID: principalID, Cause: cause, LeftOut: leftOut}
		if err := e.fill(ctx, tx, plan); err != nil {
			return err
		}
		return e.d.Plans.Make(ctx, tx, plan)
	})
	if err != nil {
		return nil, err
	}
	return plan, tell(ctx)
}

// fill finds the items of the plan and what it leaves out.
func (e *Engine) fill(ctx context.Context, tx bun.IDB, plan *access_plans.Plan) error {
	now := e.d.Now()
	who, err := e.who(ctx, plan.PrincipalID, now)
	if err != nil {
		return err
	}
	rows, _, err := e.d.Initiatives.List(ctx, tx, initiatives.ListFilter{PrincipalID: &plan.PrincipalID})
	if err != nil {
		return fmt.Errorf("initiatives: %w", err)
	}
	have, err := e.d.Accounts.OfPrincipal(ctx, tx, plan.PrincipalID)
	if err != nil {
		return fmt.Errorf("accounts: %w", err)
	}
	apps, governed := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, i := range rows {
		if i.CapabilityID == nil {
			apps[i.ApplicationID], governed[i.ApplicationID] = true, true
		}
	}
	for _, a := range have {
		apps[a.ApplicationID] = true
	}
	all, err := recipes(e.d.Cartridges)
	if err != nil {
		return err
	}
	for _, id := range sortedIDs(apps) {
		app, err := e.d.Applications.GetByID(ctx, id)
		if err != nil {
			return fmt.Errorf("application %s: %w", id, err)
		}
		mine := heldOf(have, id)
		mayRemove := governed[id] || who.left
		if state, _ := initiatives.Wanted(rows, id, now, who.locked); state == initiatives.StateNone && !mayRemove {
			for _, a := range mine {
				plan.LeftOut = append(plan.LeftOut, fmt.Sprintf("the account %s in %s: no rule ever gave it, so none takes it away", a.username, app.Name))
			}
		}
		items := changes(rows, id, mine, now, who.locked, mayRemove)
		why, err := e.name(ctx, tx, items, all, app, plan.PrincipalID, who.binding)
		if err != nil {
			return fmt.Errorf("an account in %s: %w", app.Name, err)
		}
		if why != "" {
			plan.LeftOut = append(plan.LeftOut, why)
			continue
		}
		plan.Items = append(plan.Items, items...)
	}
	for _, i := range rows {
		if i.CapabilityID != nil && i.IsActiveAt(now) {
			plan.LeftOut = append(plan.LeftOut, "a right inside an application: only accounts are given")
			break
		}
	}
	return nil
}

// name fills in the name and the descriptor of an account to make, and
// the name in the items after it. why is told when no cartridge says how
// to make one.
func (e *Engine) name(ctx context.Context, tx bun.IDB, items []*access_plans.Item, all map[string]cartridges.AppCartridge, app *applications.Application, principalID uuid.UUID, principal map[string]any) (why string, err error) {
	username := ""
	for _, i := range items {
		if i.Operation == access_plans.OpCreate && username == "" {
			recipe, ok := recipeOf(all, app)
			if !ok {
				return fmt.Sprintf("an account in %s: no cartridge says how to make one", app.Name), nil
			}
			username, i.Descriptor, err = account(ctx, recipe, app, principal, func(ctx context.Context, name string) (bool, error) {
				used, err := e.d.Accounts.Taken(ctx, tx, app.ID, principalID, name)
				if used || err != nil {
					return used, err
				}
				return e.d.Plans.Promised(ctx, tx, app.ID, principalID, name)
			})
			if err != nil {
				return "", err
			}
			i.Username = username
			continue
		}
		if i.Username == "" {
			i.Username = username
		}
	}
	return "", nil
}

// known is the principal as a plan needs it.
type known struct {
	locked  bool
	left    bool           // the employment is over
	binding map[string]any // .Principal of the recipes
}

func (e *Engine) who(ctx context.Context, id uuid.UUID, now time.Time) (*known, error) {
	p, err := e.d.Principals.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("principal %s: %w", id, err)
	}
	attrs := map[string]any{}
	b := map[string]any{
		"ID": p.ID.String(), "ExternalID": p.ExternalID, "Kind": string(p.Kind),
		"FullName": p.ExternalID, "Firstname": "", "Lastname": p.ExternalID, "Email": "",
		"OrgUnit": map[string]any{"Code": "", "Name": ""}, "Attributes": attrs,
	}
	own, err := e.d.Principals.ListAttributes(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("attributes of principal %s: %w", id, err)
	}
	for _, a := range own {
		attrs[a.Key] = a.Value
	}
	out := &known{locked: p.IsLocked, binding: b}
	if p.PrincipalEmploymentID == nil {
		return out, nil
	}
	em, err := e.d.Employments.GetByID(ctx, *p.PrincipalEmploymentID)
	if err != nil {
		return nil, fmt.Errorf("employment %s: %w", *p.PrincipalEmploymentID, err)
	}
	out.left = em.EndDate != nil && !now.Before(*em.EndDate)
	person, err := e.d.Persons.GetByID(ctx, em.PersonID)
	if err != nil {
		return nil, fmt.Errorf("person %s: %w", em.PersonID, err)
	}
	b["FullName"] = person.FullName
	b["Firstname"], b["Lastname"] = splitName(person.FullName)
	of, err := e.d.Persons.ListAttributes(ctx, person.ID)
	if err != nil {
		return nil, fmt.Errorf("attributes of person %s: %w", person.ID, err)
	}
	for _, a := range of {
		attrs[a.Key] = a.Value
	}
	at, err := e.d.Employments.ListAttributes(ctx, em.ID)
	if err != nil {
		return nil, fmt.Errorf("attributes of employment %s: %w", em.ID, err)
	}
	for _, a := range at {
		attrs[a.Key] = a.Value
	}
	for key, attr := range map[string]string{"Firstname": "first_name", "Lastname": "last_name", "Email": "email"} {
		if v, ok := attrs[attr]; ok {
			b[key] = v
		}
	}
	if em.OrgUnitID != nil {
		u, err := e.d.OrgUnits.GetByID(ctx, *em.OrgUnitID)
		if err != nil {
			return nil, fmt.Errorf("org unit %s: %w", *em.OrgUnitID, err)
		}
		b["OrgUnit"] = map[string]any{"Code": u.ExternalID, "Name": u.Name}
	}
	return out, nil
}
