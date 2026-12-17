// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_generate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/integrations/applications"
	"github.com/aurelion-solutions/backplane/internal/inventory/employments"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/principals"
)

// stage is one employee, the application jira, and what the rules say.
type stage struct {
	cartridges.Provider
	rules  []string // ids; none of them for no rules
	asked  Facts
	says   []Given
	broken error
	jira   uuid.UUID
}

func (s *stage) List() ([]cartridges.Ref, error) { return []cartridges.Ref{{ID: "journey"}}, nil }
func (s *stage) Policies(cartridges.Ref) (map[string]cartridges.Manifest, error) {
	out := map[string]cartridges.Manifest{"judges": {RuleID: "judges", Mechanism: "opa"}}
	for _, id := range s.rules {
		out[id] = cartridges.Manifest{RuleID: id, Mechanism: "opa", Gives: cartridges.GivesAccess}
	}
	return out, nil
}
func (s *stage) Prepare(context.Context, []Rule) error { return s.broken }
func (s *stage) Evaluate(_ context.Context, _ Rule, f Facts) ([]Given, error) {
	s.asked = f
	return s.says, nil
}

type apps struct {
	applications.Repository
	jira uuid.UUID
}

func (a apps) GetByCode(_ context.Context, code string) (*applications.Application, error) {
	if code != "jira" {
		return nil, applications.ErrNotFound
	}
	return &applications.Application{ID: a.jira}, nil
}

type people struct{ principals.Repository }

func (people) GetByID(_ context.Context, id uuid.UUID) (*principals.Principal, error) {
	em := uuid.New()
	return &principals.Principal{ID: id, Kind: "employment", Status: "active", PrincipalEmploymentID: &em}, nil
}
func (people) ListAttributes(context.Context, uuid.UUID) ([]*principals.PrincipalAttribute, error) {
	return nil, nil
}

type jobs struct {
	employments.Repository
	end *time.Time
}

func (j jobs) GetByID(_ context.Context, id uuid.UUID) (*employments.Employment, error) {
	return &employments.Employment{ID: id, EndDate: j.end}, nil
}
func (jobs) ListAttributes(context.Context, uuid.UUID) ([]*employments.EmploymentAttribute, error) {
	return []*employments.EmploymentAttribute{{Key: "department", Value: "R&D"}}, nil
}

var today = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

func planOf(s *stage, end *time.Time) ([]plannedInitiative, []string, error) {
	e := &Engine{deps: Deps{
		Cartridges: s, Rules: s, Applications: apps{jira: s.jira}, Principals: people{}, Employments: jobs{end: end},
		Now: func() time.Time { return today },
	}}
	return e.collectPlanned(context.Background(), uuid.New(), RecomputeFilter{})
}

func account(app string, attributes map[string]any) Given {
	return Given{Application: app, ResourceType: "account", Present: true, Attributes: attributes}
}

func TestARuleGivesAnAccountForATime(t *testing.T) {
	until := today.AddDate(0, 0, 3)
	g := account("jira", map[string]any{"state": "blocked"})
	g.Kind, g.ValidUntil = "grace", &until
	s := &stage{rules: []string{"r"}, jira: uuid.New(), says: []Given{g}}
	got, leftOut, err := planOf(s, nil)
	if err != nil || len(leftOut) != 0 || len(got) != 1 {
		t.Fatalf("got %v, %v, %v", got, leftOut, err)
	}
	if p := got[0]; p.ApplicationID != s.jira || p.State != initiatives.StateBlocked || p.Kind != "grace" || !p.ValidUntil.Equal(until) || p.SourceRuleID != "r" {
		t.Fatalf("got %+v", p)
	}
	if s.asked.Status != "active" || s.asked.Attributes["department"] != "R&D" {
		t.Fatalf("the rule was told %+v", s.asked)
	}
}

func TestAfterTheLastDayARuleIsToldTheyLeft(t *testing.T) {
	s := &stage{rules: []string{"r"}}
	if _, _, err := planOf(s, &today); err != nil || s.asked.Status != "terminated" {
		t.Fatalf("told %q, %v", s.asked.Status, err)
	}
	tomorrow := today.AddDate(0, 0, 1)
	if _, _, err := planOf(s, &tomorrow); err != nil || s.asked.Status != "active" || s.asked.TermDate == nil {
		t.Fatalf("the day before: told %q, %v", s.asked.Status, err)
	}
}

func TestWhatNobodyHereCanGiveIsSaidAndNotLost(t *testing.T) {
	channel := account("jira", nil)
	channel.ResourceType, channel.Resource = "channel_membership", "news"
	s := &stage{rules: []string{"r"}, says: []Given{account("slack", nil), channel, account("jira", nil)}}
	got, leftOut, err := planOf(s, nil)
	if err != nil || len(got) != 1 || len(leftOut) != 2 || !strings.Contains(leftOut[0], "slack") || !strings.Contains(leftOut[1], "news") {
		t.Fatalf("got %v, left out %q, %v", got, leftOut, err)
	}
}

// Nothing given is everything withdrawn: whatever is wrong with the rules
// must stop the recompute, never pass for "gives nothing".
func TestABrokenRuleIsAnErrorAndNotNoAccess(t *testing.T) {
	if _, _, err := planOf(&stage{}, nil); !errors.Is(err, ErrNoRules) {
		t.Errorf("with no rules: %v", err)
	}
	broken := errors.New("does not compile")
	if _, _, err := planOf(&stage{rules: []string{"r"}, broken: broken}, nil); !errors.Is(err, broken) {
		t.Errorf("with one that does not compile: %v", err)
	}
	for name, g := range map[string]Given{
		"a state there is not": account("jira", map[string]any{"state": "frozen"}),
		"what is not to be":    {Application: "jira", ResourceType: "account"},
	} {
		if _, _, err := planOf(&stage{rules: []string{"r"}, says: []Given{g}}, nil); err == nil {
			t.Errorf("%s was let through", name)
		}
	}
}

func TestAChangedStateOrGraceReplacesTheInitiative(t *testing.T) {
	app, until := uuid.New(), today.AddDate(0, 0, 3)
	g := account("jira", nil)
	g.ValidUntil = &until
	p, err := plannedOf("r", app, g)
	if err != nil {
		t.Fatal(err)
	}
	current := []*initiatives.Initiative{{ApplicationID: app, Kind: p.Kind, State: p.State, Justification: p.Justification}}
	if create, drop := diff([]plannedInitiative{p}, current); len(create)+len(drop) != 0 {
		t.Fatalf("the same again: %d made, %d withdrawn", len(create), len(drop))
	}
	longer := until.AddDate(0, 0, 4)
	g.ValidUntil = &longer
	p, _ = plannedOf("r", app, g)
	if create, drop := diff([]plannedInitiative{p}, current); len(create) != 1 || len(drop) != 1 {
		t.Fatalf("a longer grace: %d made, %d withdrawn", len(create), len(drop))
	}
}
