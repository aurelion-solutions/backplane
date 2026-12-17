// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_generate

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/inventory/employments"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
)

// statusTerminated is what a rule is told of a principal whose
// employment is over, whatever its code still says.
const statusTerminated = "terminated"

// resourceAccount is the only thing a rule may give so far: an account.
const resourceAccount = "account"

// Facts are what a rule that gives access is asked with.
type Facts struct {
	ID         string
	Kind       string
	Status     string
	OrgUnit    string // "corp/europe/engineering"
	StartDate  *time.Time
	TermDate   *time.Time
	Attributes map[string]any
	Now        time.Time
}

// Given is one thing a rule gives a principal. Attributes is what the
// account is to be: `state` is "active", when left out, or "blocked".
type Given struct {
	Application  string
	ResourceType string
	Resource     string
	Kind         string
	Present      bool
	Attributes   map[string]any
	ValidFrom    *time.Time
	ValidUntil   *time.Time
}

// Rule is a policy that gives access and the cartridge it is of.
type Rule struct {
	Cartridge string
	Manifest  cartridges.Manifest
}

// Rules evaluates the rules that give access. policy_assessment does; the
// composition root brings it here.
type Rules interface {
	// Prepare makes the rules ready as their files are now. A rule that
	// does not compile, or of a mechanism it does not know, is an error.
	Prepare(ctx context.Context, rules []Rule) error
	Evaluate(ctx context.Context, rule Rule, facts Facts) ([]Given, error)
}

// subject is the principal as the rules see them.
type subject struct {
	principal  *principals.Principal
	employment *employments.Employment // nil unless an employee
	orgUnit    string                  // "corp/europe/engineering"; "" for none
	attributes map[string]any
}

// subject reads all the rules may ask about a principal.
func (e *Engine) subject(ctx context.Context, id uuid.UUID) (*subject, error) {
	p, err := e.deps.Principals.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("principal %s: %w", id, err)
	}
	who := &subject{principal: p, attributes: map[string]any{}}
	own, err := e.deps.Principals.ListAttributes(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("attributes of principal %s: %w", id, err)
	}
	for _, a := range own {
		who.attributes[a.Key] = a.Value
	}
	if p.PrincipalEmploymentID == nil {
		return who, nil
	}
	if who.employment, err = e.deps.Employments.GetByID(ctx, *p.PrincipalEmploymentID); err != nil {
		return nil, fmt.Errorf("employment %s: %w", *p.PrincipalEmploymentID, err)
	}
	attrs, err := e.deps.Employments.ListAttributes(ctx, who.employment.ID)
	if err != nil {
		return nil, fmt.Errorf("attributes of employment %s: %w", who.employment.ID, err)
	}
	for _, a := range attrs {
		who.attributes[a.Key] = a.Value
	}
	if who.employment.OrgUnitID != nil {
		if who.orgUnit, err = e.buildOrgUnitDN(ctx, *who.employment.OrgUnitID); err != nil {
			return nil, fmt.Errorf("org_unit DN: %w", err)
		}
	}
	return who, nil
}

// facts is the subject as a rule is asked about it.
func (who *subject) facts(now time.Time) Facts {
	f := Facts{
		ID:         who.principal.ID.String(),
		Kind:       string(who.principal.Kind),
		Status:     who.principal.Status,
		OrgUnit:    who.orgUnit,
		Attributes: who.attributes,
		Now:        now.UTC(),
	}
	if em := who.employment; em != nil {
		f.StartDate, f.TermDate = &em.StartDate, em.EndDate
		if em.EndDate != nil && !now.Before(*em.EndDate) {
			f.Status = statusTerminated
		}
	}
	return f
}

// given evaluates every rule that gives access. The second value says
// what a rule gives and nobody here can.
func (e *Engine) given(ctx context.Context, who *subject, rules []Rule) ([]plannedInitiative, []string, error) {
	var out []plannedInitiative
	var leftOut []string
	facts := who.facts(e.deps.Now())
	for _, rule := range rules {
		id := rule.Manifest.RuleID
		said, err := e.deps.Rules.Evaluate(ctx, rule, facts)
		if err != nil {
			return nil, nil, fmt.Errorf("rule %q: %w", id, err)
		}
		for _, g := range said {
			if !g.Present {
				return nil, nil, fmt.Errorf("rule %q: a rule gives access by naming it and takes it away by not naming it; present must be true", id)
			}
			if g.ResourceType != resourceAccount {
				leftOut = append(leftOut, fmt.Sprintf("%s: %s %q in %s, only accounts are given", id, g.ResourceType, g.Resource, g.Application))
				continue
			}
			app, err := e.deps.Applications.GetByCode(ctx, g.Application)
			if errors.Is(err, applications.ErrNotFound) {
				leftOut = append(leftOut, fmt.Sprintf("%s: there is no application %q", id, g.Application))
				continue
			}
			if err != nil {
				return nil, nil, fmt.Errorf("rule %q: application %q: %w", id, g.Application, err)
			}
			p, err := plannedOf(id, app.ID, g)
			if err != nil {
				return nil, nil, err
			}
			out = append(out, p)
		}
	}
	return out, leftOut, nil
}

// plannedOf is one thing a rule gives, as an initiative.
func plannedOf(rule string, app uuid.UUID, g Given) (plannedInitiative, error) {
	p := plannedInitiative{
		ApplicationID: app,
		Kind:          g.Kind,
		State:         initiatives.StateActive,
		ValidFrom:     g.ValidFrom,
		ValidUntil:    g.ValidUntil,
		SourceRuleID:  rule,
		Justification: map[string]any{"source_rule_id": rule},
	}
	if p.Kind == "" {
		p.Kind = initiatives.KindBirthright
	}
	if s, named := g.Attributes["state"]; named {
		p.State, _ = s.(string)
		if p.State != initiatives.StateActive && p.State != initiatives.StateBlocked {
			return p, fmt.Errorf("rule %q: the state of an account is %q or %q, not %v", rule, initiatives.StateActive, initiatives.StateBlocked, s)
		}
	}
	if g.ValidFrom != nil {
		p.Justification["valid_from"] = g.ValidFrom.UTC().Format(time.RFC3339)
	}
	if g.ValidUntil != nil {
		p.Justification["valid_until"] = g.ValidUntil.UTC().Format(time.RFC3339)
	}
	return p, nil
}

// loadRules reads the rules of every cartridge: those an org unit hands
// down, and those that give access, made ready to evaluate. One that
// does not read or compile fails them all.
func (e *Engine) loadRules(ctx context.Context) ([]InheritanceRule, []Rule, error) {
	refs, err := e.deps.Cartridges.List()
	if err != nil {
		return nil, nil, err
	}
	var inheritance []InheritanceRule
	var giving []Rule
	for _, ref := range refs {
		manifests, err := e.deps.Cartridges.Policies(ref)
		if err != nil {
			return nil, nil, fmt.Errorf("cartridge %q: %w", ref.ID, err)
		}
		for _, id := range slices.Sorted(maps.Keys(manifests)) {
			m := manifests[id]
			switch {
			case m.Mechanism == MechanismInheritance:
				r, err := ParseInheritanceRule(id, m.Body)
				if err != nil {
					return nil, nil, err
				}
				inheritance = append(inheritance, *r)
			case m.Gives == cartridges.GivesAccess:
				giving = append(giving, Rule{Cartridge: ref.ID, Manifest: m})
			}
		}
	}
	if err := e.deps.Rules.Prepare(ctx, giving); err != nil {
		return nil, nil, err
	}
	sortRulesByID(inheritance)
	return inheritance, giving, nil
}
