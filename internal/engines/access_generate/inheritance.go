// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_generate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/inventory/capabilities"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
	"github.com/aurelion-solutions/backplane/internal/inventory/org_units"
)

// orgUnitDNSep is the joiner used to render a leaf-to-root OrgUnit
// chain into a single distinguished name. Slash matches typical
// cartridge YAML convention ("corp/europe/engineering").
const orgUnitDNSep = "/"

// orgUnitDNMaxDepth bounds how far up the parent chain
// buildOrgUnitDN walks before it gives up. A safety cap against a
// pathological cycle in the org_units table — a real production tree
// is typically under 10 levels deep.
const orgUnitDNMaxDepth = 64

// plannedInitiative is what a source says the principal is to have.
//
// Justification is kept with the initiative as it is. It carries
// `source_rule_id` and, when the rule names them, `valid_from` and
// `valid_until`: by these the diff knows a rule's initiative again.
type plannedInitiative struct {
	ApplicationID uuid.UUID
	CapabilityID  *uuid.UUID
	Kind          string
	State         string
	ValidFrom     *time.Time
	ValidUntil    *time.Time
	Justification map[string]any
	SourceRuleID  string
}

// inherited is what the rules of the principal's org unit give. Only an
// employee whose employment is in force has any.
func (e *Engine) inherited(ctx context.Context, who *subject, rules []InheritanceRule) ([]plannedInitiative, error) {
	if who.employment == nil || !who.employment.IsActiveAt(e.deps.Now()) || who.orgUnit == "" {
		return nil, nil
	}
	planned := []plannedInitiative{}
	for _, rule := range rules {
		if rule.SourceOrgUnitDN != who.orgUnit {
			continue
		}
		for _, g := range rule.Grants {
			p, err := e.expandGrant(ctx, rule, g)
			if err != nil {
				return nil, err
			}
			// Handed down until the last day of the employment, known or not.
			if end := who.employment.EndDate; end != nil {
				p.ValidUntil = end
				p.Justification["valid_until"] = end.UTC().Format(time.RFC3339)
			}
			planned = append(planned, p)
		}
	}
	return planned, nil
}

// expandGrant turns one RuleGrant + its owning rule into a single
// plannedInitiative with the slugs resolved to ids. Returned errors
// always identify the offending rule + slug — they end up in the
// engine's failure log, so operators can fix the cartridge.
func (e *Engine) expandGrant(ctx context.Context, rule InheritanceRule, g RuleGrant) (plannedInitiative, error) {
	app, err := e.deps.Applications.GetByCode(ctx, g.ApplicationSlug)
	if err != nil {
		return plannedInitiative{}, fmt.Errorf("rule %q: application_slug %q: %w", rule.RuleID, g.ApplicationSlug, err)
	}

	just := map[string]any{
		"source_rule_id":     rule.RuleID,
		"source_org_unit_dn": rule.SourceOrgUnitDN,
	}
	p := plannedInitiative{
		ApplicationID: app.ID,
		Kind:          initiatives.KindInheritance,
		State:         initiatives.StateActive,
		Justification: just,
		SourceRuleID:  rule.RuleID,
	}

	if g.CapabilitySlug != "" {
		cap, err := e.deps.Capabilities.GetBySlug(ctx, g.CapabilitySlug)
		if err != nil {
			if errors.Is(err, capabilities.ErrNotFound) {
				return plannedInitiative{}, fmt.Errorf("rule %q: capability_slug %q: %w", rule.RuleID, g.CapabilitySlug, err)
			}
			return plannedInitiative{}, err
		}
		capID := cap.ID
		p.CapabilityID = &capID
		just["capability_slug"] = g.CapabilitySlug
	}
	return p, nil
}

// buildOrgUnitDN walks from the given leaf OrgUnit up the
// parent_id chain and joins the names with "/". Result is the
// distinguished name rules match against.
//
// The walk is bounded by orgUnitDNMaxDepth to keep a pathological
// cycle in the data from spinning forever; in practice a real tree
// is far shallower than the cap.
func (e *Engine) buildOrgUnitDN(ctx context.Context, leafID uuid.UUID) (string, error) {
	parts := make([]string, 0, 8)
	current := leafID
	for depth := 0; depth < orgUnitDNMaxDepth; depth++ {
		ou, err := e.deps.OrgUnits.GetByID(ctx, current)
		if err != nil {
			if errors.Is(err, org_units.ErrNotFound) {
				return "", fmt.Errorf("org_unit %s: %w", current, err)
			}
			return "", err
		}
		parts = append(parts, ou.Name)
		if ou.ParentID == nil {
			// Reached root — reverse and join.
			reverseInPlace(parts)
			return strings.Join(parts, orgUnitDNSep), nil
		}
		current = *ou.ParentID
	}
	return "", fmt.Errorf("org_unit DN walk exceeded depth %d starting at %s", orgUnitDNMaxDepth, leafID)
}

// reverseInPlace flips a string slice end-to-end. Used after the
// leaf-to-root walk so the final slice reads root-to-leaf.
func reverseInPlace(s []string) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}
