// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package wiring

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/engines/access_generate"
	"github.com/aurelion-solutions/backplane/internal/engines/policy_assessment"
)

// AccessRules evaluates the rules that give access with the mechanisms
// of policy_assessment.
type AccessRules struct{ Dispatcher *policy_assessment.Dispatcher }

func entryOf(r access_generate.Rule) policy_assessment.Entry {
	return policy_assessment.Entry{CartridgeRef: r.Cartridge, Manifest: r.Manifest}
}

// Prepare implements access_generate.Rules.
func (a AccessRules) Prepare(ctx context.Context, rules []access_generate.Rule) error {
	entries := make([]policy_assessment.Entry, 0, len(rules))
	for _, r := range rules {
		if !a.Dispatcher.Has(r.Manifest.Mechanism) {
			return fmt.Errorf("rule %q: mechanism %q does not give access", r.Manifest.RuleID, r.Manifest.Mechanism)
		}
		entries = append(entries, entryOf(r))
	}
	_, errs := a.Dispatcher.PrepareAll(ctx, entries)
	return errors.Join(errs...)
}

// Evaluate implements access_generate.Rules.
func (a AccessRules) Evaluate(ctx context.Context, rule access_generate.Rule, f access_generate.Facts) ([]access_generate.Given, error) {
	said, err := a.Dispatcher.EvaluateEntry(ctx, entryOf(rule), policy_assessment.Facts{
		Principal: &policy_assessment.PrincipalFacts{
			ID: f.ID, Kind: f.Kind, Status: f.Status, OrgUnit: f.OrgUnit, StartDate: f.StartDate, TermDate: f.TermDate,
		},
		PrincipalContext: &policy_assessment.PrincipalContextFacts{Attributes: f.Attributes},
		Now:              f.Now,
	})
	if err != nil {
		return nil, err
	}
	if said.NotEvaluable {
		return nil, fmt.Errorf("not evaluable without %v", said.MissingEvidence)
	}
	out := make([]access_generate.Given, 0, len(said.Result.ProjectedFacts))
	for _, p := range said.Result.ProjectedFacts {
		out = append(out, access_generate.Given{
			Application:  p.Target.Application,
			ResourceType: p.Target.ResourceType,
			Resource:     p.Target.Resource,
			Kind:         p.Initiative,
			Present:      p.DesiredState.Present,
			Attributes:   p.DesiredState.Attributes,
			ValidFrom:    p.ValidFrom,
			ValidUntil:   p.ValidUntil,
		})
	}
	return out, nil
}

// Generator hands access_generate to access_plan.
type Generator struct{ Engine *access_generate.Engine }

// Generate implements access_plan.Generator.
func (g Generator) Generate(ctx context.Context, tx bun.IDB, principalID uuid.UUID) ([]string, func(context.Context) error, error) {
	out, err := g.Engine.RecomputeIn(ctx, tx, principalID, access_generate.RecomputeFilter{})
	if err != nil {
		return nil, nil, err
	}
	return out.LeftOut, func(ctx context.Context) error { return g.Engine.Tell(ctx, out) }, nil
}

const accessLockKey = "hashtextextended('access:' || ?, 0)"

// LockAccess keeps the principal's access to one at a time until the
// transaction ends.
func LockAccess(ctx context.Context, tx bun.IDB, principalID uuid.UUID) error {
	_, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock("+accessLockKey+")", principalID.String())
	return err
}

// HoldAccess is the same lock for work that outlives a transaction: a
// connection of its own holds it until free is called.
func HoldAccess(db *bun.DB) func(context.Context, uuid.UUID) (func(), error) {
	return func(ctx context.Context, principalID uuid.UUID) (func(), error) {
		conn, err := db.Conn(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock("+accessLockKey+")", principalID.String()); err != nil {
			return nil, errors.Join(err, conn.Close())
		}
		return func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			// A connection that could not let go is dropped, and the lock with it.
			if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_unlock("+accessLockKey+")", principalID.String()); err != nil {
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
			_ = conn.Close()
		}, nil
	}
}
