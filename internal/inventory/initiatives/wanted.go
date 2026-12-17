// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package initiatives

import (
	"slices"
	"time"

	"github.com/google/uuid"
)

// StateNone is an account nothing gives: there is to be none.
const StateNone = ""

// Wanted is what the principal's account in the application is to be at
// t, by these initiatives of the principal, and which of them say so. One
// that wants it active is enough; blocked is the answer when the others
// only keep it. Of a locked principal every account is to be blocked.
func Wanted(rows []*Initiative, applicationID uuid.UUID, t time.Time, locked bool) (string, []*Initiative) {
	var active, blocked []*Initiative
	for _, i := range rows {
		if i.ApplicationID != applicationID || i.CapabilityID != nil || !i.IsActiveAt(t) {
			continue
		}
		if i.State == StateBlocked {
			blocked = append(blocked, i)
		} else {
			active = append(active, i)
		}
	}
	switch {
	case len(active) > 0 && !locked:
		return StateActive, active
	case len(active)+len(blocked) > 0:
		return StateBlocked, append(active, blocked...)
	}
	return StateNone, nil
}

// Turns are the moments after t at which one of the initiatives for the
// application begins or ends, in order.
func Turns(rows []*Initiative, applicationID uuid.UUID, t time.Time) []time.Time {
	var out []time.Time
	for _, i := range rows {
		if i.ApplicationID != applicationID || i.CapabilityID != nil || i.TombstonedAt != nil {
			continue
		}
		if i.ValidFrom.After(t) {
			out = append(out, i.ValidFrom)
		}
		if i.ValidUntil != nil && i.ValidUntil.After(t) {
			out = append(out, *i.ValidUntil)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal)
}
