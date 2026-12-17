// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plan

import (
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/accounts"
	"github.com/aurelion-solutions/backplane/internal/inventory/initiatives"
)

// held is an account as the plan counts it: there, and shut or not.
type held struct {
	username string
	blocked  bool
}

func heldOf(all []*accounts.Account, applicationID uuid.UUID) []held {
	var out []held
	for _, a := range all {
		if a.ApplicationID == applicationID {
			out = append(out, held{username: a.Username, blocked: a.EffectiveState == accounts.StateBlocked})
		}
	}
	return out
}

// changes is what is to be done to the principal's accounts in one
// application, now and at every later turn of its initiatives. An item to
// create has no username yet.
//
// A grace only keeps: it makes no account and opens none that is shut.
//
// With mayRemove false an account that nothing gives is left as it is:
// nobody ever said why it is there.
func changes(rows []*initiatives.Initiative, applicationID uuid.UUID, have []held, now time.Time, locked, mayRemove bool) []*access_plans.Item {
	var out []*access_plans.Item
	have = slices.Clone(have)
	for n, t := range append([]time.Time{now}, initiatives.Turns(rows, applicationID, now)...) {
		var when *time.Time
		if n > 0 {
			when, mayRemove = &t, true
		}
		state, because := initiatives.Wanted(rows, applicationID, t, locked)
		do := func(operation, username string) {
			out = append(out, &access_plans.Item{
				ApplicationID: applicationID,
				Operation:     operation,
				Username:      username,
				Reasons:       reasons(because),
				NotBefore:     when,
			})
		}
		switch state {
		case initiatives.StateActive:
			open := slices.ContainsFunc(have, func(a held) bool { return !a.blocked })
			if open || !slices.ContainsFunc(because, func(i *initiatives.Initiative) bool { return i.Kind != initiatives.KindGrace }) {
				continue
			}
			if len(have) == 0 {
				do(access_plans.OpCreate, "")
				have = append(have, held{})
				continue
			}
			do(access_plans.OpUnblock, have[0].username)
			have[0].blocked = false
		case initiatives.StateBlocked:
			for i, a := range have {
				if !a.blocked {
					do(access_plans.OpBlock, a.username)
					have[i].blocked = true
				}
			}
		default:
			if !mayRemove {
				continue
			}
			for _, a := range have {
				do(access_plans.OpDelete, a.username)
			}
			have = nil
		}
	}
	return out
}

func reasons(because []*initiatives.Initiative) []access_plans.Reason {
	if len(because) == 0 {
		return []access_plans.Reason{{Kind: access_plans.KindNone}}
	}
	out := make([]access_plans.Reason, 0, len(because))
	for _, i := range because {
		rule, _ := i.Justification["source_rule_id"].(string)
		out = append(out, access_plans.Reason{Kind: i.Kind, Rule: rule, Until: i.ValidUntil})
	}
	return out
}
