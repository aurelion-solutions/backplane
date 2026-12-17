// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"time"
)

// Report is what a connector's collect brought: the objects of one
// source as they are now and the relations it saw. Complete says the
// report is all its source has.
type Report struct {
	Source    string           `json:"source"`
	Complete  bool             `json:"complete"`
	Objects   []ObjectReport   `json:"objects"`
	Relations []RelationReport `json:"relations"`
}

// ObjectReport is one object as a connector hands it in. Aliases are
// other names it is known by, for reports that cannot know its id.
type ObjectReport struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"`
	Name    string         `json:"name"`
	Attrs   map[string]any `json:"attrs"`
	Aliases []string       `json:"aliases"`
}

// RelationReport is one relation as a connector hands it in; an end
// may be an alias.
type RelationReport struct {
	From  string         `json:"from"`
	To    string         `json:"to"`
	Kind  string         `json:"kind"`
	Attrs map[string]any `json:"attrs"`
}

const maxAliases = 16

// ParseReport reads a report of objects. ErrBadReport for anything
// else: a sweep's list of devices, an object of an unknown kind.
func ParseReport(raw []byte) (*Report, error) {
	var r Report
	if err := json.Unmarshal(raw, &r); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadReport, err)
	}
	if r.Source == "" {
		return nil, fmt.Errorf("%w: it names no source", ErrBadReport)
	}
	for i := range r.Objects {
		o := &r.Objects[i]
		o.Name = strings.TrimSpace(o.Name)
		switch {
		case o.ID == "" || o.Name == "":
			return nil, fmt.Errorf("%w: an object with no id or no name", ErrBadReport)
		case !IsKind(o.Kind):
			return nil, fmt.Errorf("%w: %s is of the unknown kind %q", ErrBadReport, o.ID, o.Kind)
		case len(o.Aliases) > maxAliases:
			return nil, fmt.Errorf("%w: %s has more than %d aliases", ErrBadReport, o.ID, maxAliases)
		}
		if o.Attrs == nil {
			o.Attrs = map[string]any{}
		}
	}
	for i := range r.Relations {
		rel := &r.Relations[i]
		if rel.From == "" || rel.To == "" || !relationKinds[rel.Kind] {
			return nil, fmt.Errorf("%w: a relation %q from %q to %q", ErrBadReport, rel.Kind, rel.From, rel.To)
		}
		if rel.Attrs == nil {
			rel.Attrs = map[string]any{}
		}
	}
	return &r, nil
}

// PackageSourceWire is the package the system built another from.
type PackageSourceWire struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// PackageWire is a package an object has.
type PackageWire struct {
	Name    string             `json:"name"`
	Version string             `json:"version"`
	Arch    string             `json:"arch"`
	Source  *PackageSourceWire `json:"source,omitempty"`
}

// RelationWire is a relation from the object it is listed under.
type RelationWire struct {
	To    string         `json:"to"`
	Kind  string         `json:"kind"`
	Attrs map[string]any `json:"attrs"`
	// Source is who brought it last.
	Source string `json:"source"`
}

// SeenWire is a stretch of time a source saw an object; Until is null
// while it still does.
type SeenWire struct {
	Source string  `json:"source"`
	Since  string  `json:"since"`
	Until  *string `json:"until"`
	SeenAt string  `json:"seen_at"`
}

// GivenSiteWire is the site a person gave an object.
type GivenSiteWire struct {
	Site string `json:"site"`
	By   string `json:"by"`
	At   string `json:"at"`
}

// ExpectedWire is the product that expects an object, and since when.
type ExpectedWire struct {
	By    string `json:"by"`
	Since string `json:"since"`
}

// SightingWire is an object a source still sees, and when it last
// brought it.
type SightingWire struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	SeenAt string `json:"seen_at"`
}

// SightingsWire is a page of GET /estate/sightings. Next is the page
// after this one; null when this one was the last.
type SightingsWire struct {
	Sightings []SightingWire `json:"sightings"`
	Next      *string        `json:"next"`
}

// LandingWire is what became of one task's reports. Error says why
// they could not be read; empty when they were.
type LandingWire struct {
	TaskID    string `json:"task_id"`
	LandedAt  string `json:"landed_at"`
	Objects   int    `json:"objects"`
	Relations int    `json:"relations"`
	Waiting   int    `json:"waiting"`
	Added     int    `json:"added"`
	Changed   int    `json:"changed"`
	Missing   int    `json:"missing"`
	Error     string `json:"error"`
}

// LandingsWire answers GET /estate/landings.
type LandingsWire struct {
	Landings []LandingWire `json:"landings"`
}

func newLandingWire(l *Landed) LandingWire {
	return LandingWire{
		TaskID: l.TaskID.String(), LandedAt: l.LandedAt.UTC().Format(wireTime),
		Objects: l.Objects, Relations: l.Relations, Waiting: l.Waiting,
		Added: l.Added, Changed: l.Changed, Missing: l.Missing, Error: l.Error,
	}
}

// ObjectWire is an object as it is now.
type ObjectWire struct {
	Kind string `json:"kind"`
	// Layer is null for a network, which is on none.
	Layer *string        `json:"layer"`
	Name  string         `json:"name"`
	Site  *string        `json:"site"`
	Attrs map[string]any `json:"attrs"`
	// Labels are what people and products put on it.
	Labels map[string]string `json:"labels"`
	// Gone is set once sources saw it and none does any more.
	Gone   bool   `json:"gone"`
	SeenAt string `json:"seen_at"`
	// Expected says who expects it and since when, for an object no
	// report has brought yet; null for one of the estate.
	Expected *ExpectedWire `json:"expected"`
	// Given is the site a person gave it; null when nobody did.
	Given *GivenSiteWire `json:"given"`
	// SeenBy is when each source saw it, the earliest first.
	SeenBy    []SeenWire     `json:"seen_by"`
	Relations []RelationWire `json:"relations"`
	Packages  []PackageWire  `json:"packages"`
}

// ChangeWire is one object of a page of GET /estate/changes.
// ChangedAt is in seconds since 1970-01-01 UTC. Object is null once the
// object was taken out: one that was only expected, and is there now or
// expected no more.
type ChangeWire struct {
	ID        string      `json:"id"`
	ChangedAt int64       `json:"changed_at"`
	Object    *ObjectWire `json:"object"`
}

// ChangesWire is a page of the feed. Next is the page after this one;
// null when this one was the last.
type ChangesWire struct {
	Changes []ChangeWire `json:"changes"`
	Next    *string      `json:"next"`
}

// GiveRequest gives a site to objects, in place of the one each was
// given; a null site takes that back.
type GiveRequest struct {
	IDs  []string `json:"ids"`
	Site *string  `json:"site"`
	By   string   `json:"by"`
}

// GivenWire says how many objects took a site: those of a kind one can
// be given to.
type GivenWire struct {
	Given int `json:"given"`
}

// RenameSiteRequest is a site under a new name.
type RenameSiteRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ExpectRequest is all a product expects, in place of what it expected
// before.
type ExpectRequest struct {
	Objects []ExpectationWire `json:"objects"`
}

// ExpectationWire is one object expected.
type ExpectationWire struct {
	ID    string         `json:"id"`
	Kind  string         `json:"kind"`
	Name  string         `json:"name"`
	Names []string       `json:"names"`
	Attrs map[string]any `json:"attrs"`
	Since time.Time      `json:"since"`
}

// RelabelRequest sets labels on objects and takes the labels of some
// keys off them.
type RelabelRequest struct {
	IDs    []string          `json:"ids"`
	Set    map[string]string `json:"set"`
	Remove []string          `json:"remove"`
}

// RelabeledWire names the objects whose labels changed.
type RelabeledWire struct {
	Changed []string `json:"changed"`
}

const wireTime = "2006-01-02T15:04:05.999999Z07:00"

func newChangeWire(o *Object, labels map[string]string, relations []*Relation, packages []*Package, seen []*Presence) ChangeWire {
	if o.ExpectedBy != "" && o.Gone {
		return ChangeWire{ID: o.ID, ChangedAt: o.ChangedAt.Unix()}
	}
	w := &ObjectWire{
		Kind:      o.Kind,
		Name:      o.Name,
		Site:      o.Site,
		Attrs:     o.Attrs,
		Labels:    map[string]string{},
		Gone:      o.Gone,
		SeenAt:    o.LastSeenAt.UTC().Format(wireTime),
		SeenBy:    make([]SeenWire, 0, len(seen)),
		Relations: make([]RelationWire, 0, len(relations)),
		Packages:  make([]PackageWire, 0, len(packages)),
	}
	maps.Copy(w.Labels, labels)
	if o.ExpectedBy != "" {
		w.Expected = &ExpectedWire{By: o.ExpectedBy, Since: o.LastSeenAt.UTC().Format(wireTime)}
	}
	if o.GivenSite != nil {
		w.Given = &GivenSiteWire{Site: *o.GivenSite, By: o.GivenBy, At: o.GivenAt.UTC().Format(wireTime)}
	}
	for _, p := range seen {
		s := SeenWire{Source: p.Source, Since: p.Since.UTC().Format(wireTime), SeenAt: p.SeenAt.UTC().Format(wireTime)}
		if !p.Until.IsZero() {
			until := p.Until.UTC().Format(wireTime)
			s.Until = &until
		}
		w.SeenBy = append(w.SeenBy, s)
	}
	if layer := LayerOf(o.Kind); layer != "" {
		w.Layer = &layer
	}
	for _, r := range relations {
		w.Relations = append(w.Relations, RelationWire{To: r.ToID, Kind: r.Kind, Attrs: r.Attrs, Source: r.Source})
	}
	for _, p := range packages {
		pw := PackageWire{Name: p.Name, Version: p.Version, Arch: p.Arch}
		if p.SourceName != "" && p.SourceVersion != "" {
			pw.Source = &PackageSourceWire{Name: p.SourceName, Version: p.SourceVersion}
		}
		w.Packages = append(w.Packages, pw)
	}
	return ChangeWire{ID: o.ID, ChangedAt: o.ChangedAt.Unix(), Object: w}
}
