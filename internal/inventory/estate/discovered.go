// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// systemKinds are the objects a system can be made of: something the
// estate knows of but nothing is reached through yet — a VM or a host
// with no machine read on it, a device a sweep found.
var systemKinds = []string{"vm", "host", "netdevice"}

// Linked says which objects a system is made of already.
type Linked interface {
	LinkedObjects(ctx context.Context) (map[string]bool, error)
}

// DiscoveredWire is an object found that no system is made of, with the
// addresses it can be reached at, the likeliest first.
type DiscoveredWire struct {
	ID          string   `json:"id"`
	Kind        string   `json:"kind"`
	Name        string   `json:"name"`
	Site        *string  `json:"site"`
	Addresses   []string `json:"addresses"`
	FirstSeenAt string   `json:"first_seen_at"`
	LastSeenAt  string   `json:"last_seen_at"`
}

// DiscoveredListWire is GET /estate/discovered.
type DiscoveredListWire struct {
	Discovered []DiscoveredWire `json:"discovered"`
}

// Discovered lists the objects found that a system could be made of and
// none is: not gone, of a kind a system is made of, with no machine
// read on it, and not linked. By kind, then name.
func (s *Service) Discovered(ctx context.Context, linked Linked) ([]DiscoveredWire, error) {
	taken, err := linked.LinkedObjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("estate: which objects are linked: %w", err)
	}
	// A system made of an object found keeps its id; walked since, the
	// object goes by another, and that one is taken.
	named, err := s.repo.Aliases(ctx, s.db, keys(taken))
	if err != nil {
		return nil, err
	}
	for _, id := range named {
		taken[id] = true
	}
	found, err := s.repo.Found(ctx, s.db, systemKinds)
	if err != nil {
		return nil, err
	}
	objects := make([]*Object, 0, len(found))
	for _, o := range found {
		if !taken[o.ID] {
			objects = append(objects, o)
		}
	}
	return s.discovered(ctx, objects)
}

// Found is one object a system could be made of, linked or not;
// ErrNotFound when there is no such object, it is gone or only expected, or it is of a
// kind no system is made of.
func (s *Service) Found(ctx context.Context, id string) (*DiscoveredWire, error) {
	named, err := s.repo.Aliases(ctx, s.db, []string{id})
	if err != nil {
		return nil, err
	}
	if to, ok := named[id]; ok {
		id = to
	}
	got, err := s.repo.Objects(ctx, s.db, []string{id})
	if err != nil {
		return nil, err
	}
	if len(got) == 0 || got[0].Gone || got[0].ExpectedBy != "" || !isSystemKind(got[0].Kind) {
		return nil, ErrNotFound
	}
	out, err := s.discovered(ctx, got)
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return &out[0], nil
}

func isSystemKind(kind string) bool {
	for _, k := range systemKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// discovered drops the objects a machine was read on, and the network
// devices a collect walks, and says where the rest can be reached.
func (s *Service) discovered(ctx context.Context, objects []*Object) ([]DiscoveredWire, error) {
	out := []DiscoveredWire{}
	if len(objects) == 0 {
		return out, nil
	}
	ids := make([]string, len(objects))
	for i, o := range objects {
		ids[i] = o.ID
	}
	standing, err := s.repo.RelationsOf(ctx, s.db, ids, StandsOn)
	if err != nil {
		return nil, err
	}
	on := map[string][]string{}
	var from []string
	for _, r := range standing {
		on[r.ToID] = append(on[r.ToID], r.FromID)
		from = append(from, r.FromID)
	}
	upper, err := s.repo.Objects(ctx, s.db, from)
	if err != nil {
		return nil, err
	}
	open, err := s.repo.Seen(ctx, s.db, ids)
	if err != nil {
		return nil, err
	}
	seen := map[string][]*Presence{}
	for _, p := range open {
		seen[p.ObjectID] = append(seen[p.ObjectID], p)
	}
	machine := map[string]bool{}
	for _, o := range upper {
		if o.Kind == "machine" && !o.Gone {
			machine[o.ID] = true
		}
	}
	attached, err := s.repo.RelationsOf(ctx, s.db, ids, AttachedTo)
	if err != nil {
		return nil, err
	}
	cards := map[string][]map[string]any{}
	for _, r := range attached {
		cards[r.FromID] = append(cards[r.FromID], r.Attrs)
	}

	for _, o := range objects {
		reached := false
		for _, up := range on[o.ID] {
			reached = reached || machine[up]
		}
		if reached || (o.Kind == "netdevice" && !foundOnly(seen[o.ID])) {
			continue
		}
		out = append(out, DiscoveredWire{
			ID: o.ID, Kind: o.Kind, Name: o.Name, Site: o.Site,
			Addresses:   addressesOf(o, cards[o.ID]),
			FirstSeenAt: o.FirstSeenAt.UTC().Format(wireTime),
			LastSeenAt:  o.LastSeenAt.UTC().Format(wireTime),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// addressesOf gathers what sources said an object answers at: the
// addresses a sweep found it on, those of its cards, then its name in
// its own system — for a host, its name, which is how it is reached.
// Each once, a prefix length dropped.
func addressesOf(o *Object, cards []map[string]any) []string {
	out := []string{}
	seen := map[string]bool{}
	var add func(v any)
	add = func(v any) {
		switch v := v.(type) {
		case string:
			a := strings.TrimSpace(v)
			if i := strings.IndexByte(a, '/'); i > 0 {
				a = a[:i]
			}
			if a != "" && !seen[a] {
				seen[a] = true
				out = append(out, a)
			}
		case []any:
			for _, x := range v {
				add(x)
			}
		case []string:
			for _, x := range v {
				add(x)
			}
		}
	}
	add(o.Attrs["addresses"])
	add(o.Attrs["ips"])
	add(o.Attrs["ip"])
	for _, c := range cards {
		add(c["ip"])
		add(c["ips"])
	}
	add(o.Attrs["hostname"])
	if o.Kind == "host" {
		add(o.Name)
	}
	return out
}
