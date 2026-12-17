// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"maps"
	"strings"
)

// sweepPrefix begins the source of what a connector's sweep found:
// sweep:<connector>.
const sweepPrefix = "sweep:"

// SweepSource is the source the devices a connector's sweep found are
// seen by.
func SweepSource(connector string) string { return sweepPrefix + connector }

// foundOnly reports whether every source that sees an object now is a
// sweep: it was found, and nothing has walked it.
func foundOnly(seen []*Presence) bool {
	for _, p := range seen {
		if !strings.HasPrefix(p.Source, sweepPrefix) {
			return false
		}
	}
	return len(seen) > 0
}

// underKnownIDs lands a report's objects under the ids they are known
// by: a report that names an object by another of its names — a sweep
// finding again a device a collect has walked since — brings it to
// that object.
func (l *landing) underKnownIDs(ctx context.Context, r *Report) (*Report, error) {
	ids := make([]string, 0, len(r.Objects))
	for _, o := range r.Objects {
		ids = append(ids, o.ID)
	}
	known, err := l.s.repo.Aliases(ctx, l.db, ids)
	if err != nil || len(known) == 0 {
		return r, err
	}
	idOf := func(id string) string {
		if to, ok := known[id]; ok {
			return to
		}
		return id
	}
	out := &Report{Source: r.Source, Complete: r.Complete}
	for _, o := range r.Objects {
		o.ID = idOf(o.ID)
		out.Objects = append(out.Objects, o)
	}
	for _, rel := range r.Relations {
		rel.From, rel.To = idOf(rel.From), idOf(rel.To)
		out.Relations = append(out.Relations, rel)
	}
	return out, nil
}

// glue makes each network device a collect brings for the first time
// the device the same connector's sweep found and nothing has walked
// yet, when it holds an address that one answered at: the found one's
// id becomes a name of it, its sightings, its labels and the site a
// person gave it pass to it, and the found one is gone. A device that holds addresses
// of several found ones is glued to none.
//
// Only the same connector's sweep: a connector stands in one segment of
// the network, so one address behind it is one device.
//
// TODO: within one connector's reach two segments may still use the
// same addresses (a VRF, NAT); then two devices are glued into one.
// Glue by something the device itself says — its SNMP engine id, its
// serial — once a collect reports it.
func (l *landing) glue(ctx context.Context, connector string, r *Report, have map[string]*Object) error {
	if connector == "" || strings.HasPrefix(r.Source, sweepPrefix) {
		return nil
	}
	fresh := []*Object{}
	for _, o := range r.Objects {
		if o.Kind == "netdevice" && l.added[o.ID] {
			fresh = append(fresh, have[o.ID])
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	repo, db := l.s.repo, l.db
	devices, err := repo.Found(ctx, db, []string{"netdevice"})
	if err != nil {
		return err
	}
	ids := []string{}
	for _, d := range devices {
		if !l.brought[d.ID] {
			ids = append(ids, d.ID)
		}
	}
	open, err := repo.Seen(ctx, db, ids)
	if err != nil {
		return err
	}
	seen := map[string][]*Presence{}
	for _, p := range open {
		seen[p.ObjectID] = append(seen[p.ObjectID], p)
	}
	at := map[string][]*Object{}
	for _, d := range devices {
		if l.brought[d.ID] || !foundOnly(seen[d.ID]) ||
			!containsSource(seen[d.ID], SweepSource(connector)) {
			continue
		}
		for _, a := range addressesOf(d, nil) {
			at[a] = append(at[a], d)
		}
	}
	for _, device := range fresh {
		matched := map[string]*Object{}
		for _, a := range heldAddresses(device) {
			for _, d := range at[a] {
				matched[d.ID] = d
			}
		}
		if len(matched) != 1 {
			continue
		}
		for _, found := range matched {
			if err := l.absorb(ctx, device, found, seen[found.ID]); err != nil {
				return err
			}
		}
	}
	return nil
}

// absorb makes found a name of device: its sightings, its first sight
// and the site a person gave it pass to device, its attributes and its
// labels stand under device's own, and found is gone.
func (l *landing) absorb(ctx context.Context, device, found *Object, seen []*Presence) error {
	repo, db := l.s.repo, l.db
	attrs := maps.Clone(found.Attrs)
	maps.Copy(attrs, device.Attrs)
	device.Attrs = attrs
	if found.FirstSeenAt.Before(device.FirstSeenAt) {
		device.FirstSeenAt = found.FirstSeenAt
	}
	if found.GivenSite != nil && device.GivenSite == nil {
		device.GivenSite, device.GivenBy, device.GivenAt = found.GivenSite, found.GivenBy, found.GivenAt
	}
	found.Gone = true
	if err := repo.SaveObjects(ctx, db, []*Object{device, found}); err != nil {
		return err
	}
	if _, err := l.passLabels(ctx, device.ID, found.ID); err != nil {
		return err
	}
	stretches := make([]*Presence, 0, 2*len(seen))
	for _, p := range seen {
		closed := *p
		closed.Until = l.now
		stretches = append(stretches, &closed,
			&Presence{ObjectID: device.ID, Source: p.Source, Since: p.Since, SeenAt: p.SeenAt})
	}
	if err := repo.SavePresence(ctx, db, stretches); err != nil {
		return err
	}
	if err := repo.SaveAliases(ctx, db, map[string]string{found.ID: device.ID}); err != nil {
		return err
	}
	l.touched[device.ID], l.touched[found.ID], l.settle[device.ID] = true, true, true
	return nil
}

func containsSource(seen []*Presence, source string) bool {
	for _, p := range seen {
		if p.Source == source {
			return true
		}
	}
	return false
}

// heldAddresses are the addresses a device says its interfaces hold,
// and those it was found at, each without its prefix length.
func heldAddresses(o *Object) []string {
	out := addressesOf(o, nil)
	ifaces, _ := o.Attrs["interfaces"].([]any)
	for _, i := range ifaces {
		iface, _ := i.(map[string]any)
		out = append(out, addressesOf(&Object{Attrs: map[string]any{"addresses": iface["addresses"]}}, nil)...)
	}
	return out
}
