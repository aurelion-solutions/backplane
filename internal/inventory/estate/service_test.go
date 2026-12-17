// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// memRepo keeps the estate in memory, with the rules the tables hold.
// Rows go through JSON on the way in, as they do through Postgres.
type memRepo struct {
	objects   map[string]*Object
	relations map[[3]string]*Relation
	aliases   map[string]string
	presence  []*Presence
	packages  map[string][]*Package
	labels    map[string]map[string]string
	waiting   map[[3]string]*Waiting
	landed    map[uuid.UUID]*Landed
	readTo    time.Time
	// stamp is the clock changed_at is written by: one tick a write.
	stamp time.Time
}

func newMemRepo() *memRepo {
	return &memRepo{
		objects:   map[string]*Object{},
		relations: map[[3]string]*Relation{},
		aliases:   map[string]string{},
		packages:  map[string][]*Package{},
		labels:    map[string]map[string]string{},
		waiting:   map[[3]string]*Waiting{},
		landed:    map[uuid.UUID]*Landed{},
		stamp:     time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC),
	}
}

func viaJSON(attrs map[string]any) map[string]any {
	raw, _ := json.Marshal(attrs)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out
}

func (r *memRepo) tick() time.Time {
	r.stamp = r.stamp.Add(time.Second)
	return r.stamp
}

func (r *memRepo) Objects(_ context.Context, _ bun.IDB, ids []string) ([]*Object, error) {
	out := []*Object{}
	for _, id := range ids {
		if o := r.objects[id]; o != nil {
			c := *o
			c.Attrs = viaJSON(o.Attrs)
			out = append(out, &c)
		}
	}
	return out, nil
}

func (r *memRepo) Found(_ context.Context, _ bun.IDB, kinds []string) ([]*Object, error) {
	ids := []string{}
	for id, o := range r.objects {
		for _, k := range kinds {
			if o.Kind == k && !o.Gone && o.ExpectedBy == "" {
				ids = append(ids, id)
			}
		}
	}
	return r.Objects(context.Background(), nil, ids)
}

func (r *memRepo) Expected(_ context.Context, _ bun.IDB) ([]*Object, error) {
	ids := []string{}
	for id, o := range r.objects {
		if o.ExpectedBy != "" && !o.Gone {
			ids = append(ids, id)
		}
	}
	return r.Objects(context.Background(), nil, ids)
}

func (r *memRepo) SaveObjects(_ context.Context, _ bun.IDB, objects []*Object) error {
	for _, o := range objects {
		c := *o
		c.Attrs = viaJSON(o.Attrs)
		if was := r.objects[o.ID]; was != nil {
			c.ChangedAt, c.FirstSeenAt = was.ChangedAt, was.FirstSeenAt
		} else {
			c.ChangedAt = r.tick()
		}
		r.objects[o.ID] = &c
	}
	return nil
}

func (r *memRepo) Touch(_ context.Context, _ bun.IDB, ids []string) error {
	sort.Strings(ids)
	for _, id := range ids {
		if o := r.objects[id]; o != nil {
			o.ChangedAt = r.tick()
		}
	}
	return nil
}

func (r *memRepo) Changed(_ context.Context, _ bun.IDB, after *Cursor, limit int) ([]*Object, error) {
	out := []*Object{}
	for _, o := range r.objects {
		if after == nil || o.ChangedAt.After(after.At) || (o.ChangedAt.Equal(after.At) && o.ID > after.ID) {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ChangedAt.Equal(out[j].ChangedAt) {
			return out[i].ChangedAt.Before(out[j].ChangedAt)
		}
		return out[i].ID < out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *memRepo) RenameSite(_ context.Context, _ bun.IDB, from, to string) error {
	for _, o := range r.objects {
		if o.GivenSite != nil && *o.GivenSite == from {
			o.GivenSite = &to
		}
		if o.Site != nil && *o.Site == from {
			o.Site = &to
			o.ChangedAt = r.tick()
		}
	}
	return nil
}

func (r *memRepo) RelationsOf(_ context.Context, _ bun.IDB, ids []string, kind string) ([]*Relation, error) {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	out := []*Relation{}
	for _, rel := range r.relations {
		if rel.Kind == kind && (in[rel.FromID] || in[rel.ToID]) {
			out = append(out, rel)
		}
	}
	return out, nil
}

func (r *memRepo) RelationsFrom(_ context.Context, _ bun.IDB, ids []string) ([]*Relation, error) {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	out := []*Relation{}
	for _, rel := range r.relations {
		if in[rel.FromID] {
			out = append(out, rel)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Kind+out[i].ToID < out[j].Kind+out[j].ToID })
	return out, nil
}

func (r *memRepo) SaveRelations(_ context.Context, _ bun.IDB, relations []*Relation) error {
	for _, rel := range relations {
		c := *rel
		c.Attrs = viaJSON(rel.Attrs)
		r.relations[[3]string{rel.FromID, rel.ToID, rel.Kind}] = &c
	}
	return nil
}

func (r *memRepo) StaleRelations(_ context.Context, _ bun.IDB, source string, before time.Time) ([]*Relation, error) {
	out := []*Relation{}
	for _, rel := range r.relations {
		if rel.Source == source && rel.SeenAt.Before(before) {
			out = append(out, rel)
		}
	}
	return out, nil
}

func (r *memRepo) DeleteRelations(_ context.Context, _ bun.IDB, relations []*Relation) error {
	for _, rel := range relations {
		delete(r.relations, [3]string{rel.FromID, rel.ToID, rel.Kind})
	}
	return nil
}

func (r *memRepo) Aliases(_ context.Context, _ bun.IDB, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range names {
		if id, ok := r.aliases[n]; ok {
			out[n] = id
		}
	}
	return out, nil
}

func (r *memRepo) SaveAliases(_ context.Context, _ bun.IDB, aliases map[string]string) error {
	for n, id := range aliases {
		r.aliases[n] = id
	}
	return nil
}

func (r *memRepo) Seen(_ context.Context, _ bun.IDB, ids []string) ([]*Presence, error) {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	out := []*Presence{}
	for _, p := range r.presence {
		if in[p.ObjectID] && p.Until.IsZero() {
			c := *p
			out = append(out, &c)
		}
	}
	return out, nil
}

func (r *memRepo) StalePresence(_ context.Context, _ bun.IDB, source string, before time.Time) ([]*Presence, error) {
	out := []*Presence{}
	for _, p := range r.presence {
		if p.Source == source && p.Until.IsZero() && p.SeenAt.Before(before) {
			c := *p
			out = append(out, &c)
		}
	}
	return out, nil
}

func (r *memRepo) SavePresence(_ context.Context, _ bun.IDB, stretches []*Presence) error {
	for _, s := range stretches {
		c := *s
		kept := false
		for i, p := range r.presence {
			if p.ObjectID == s.ObjectID && p.Source == s.Source && p.Since.Equal(s.Since) {
				r.presence[i], kept = &c, true
			}
		}
		if !kept {
			r.presence = append(r.presence, &c)
		}
	}
	return nil
}

func (r *memRepo) Packages(_ context.Context, _ bun.IDB, ids []string) ([]*Package, error) {
	out := []*Package{}
	for _, id := range ids {
		held := append([]*Package{}, r.packages[id]...)
		sort.Slice(held, func(i, j int) bool { return held[i].Name+held[i].Version < held[j].Name+held[j].Version })
		out = append(out, held...)
	}
	return out, nil
}

func (r *memRepo) SetPackages(_ context.Context, _ bun.IDB, id string, packages []*Package) error {
	r.packages[id] = packages
	return nil
}

func (r *memRepo) ImagePackages(_ context.Context, _ bun.IDB, images []string) (map[string][]*Package, error) {
	out := map[string][]*Package{}
	for _, image := range images {
		for _, o := range r.objects {
			if _, read := o.Attrs["packages"]; read && o.Kind == "container" && o.Attrs["imageId"] == image {
				out[image] = r.packages[o.ID]
			}
		}
	}
	return out, nil
}

func (r *memRepo) Labels(_ context.Context, _ bun.IDB, ids []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, id := range ids {
		if len(r.labels[id]) > 0 {
			out[id] = maps.Clone(r.labels[id])
		}
	}
	return out, nil
}

func (r *memRepo) SaveLabels(_ context.Context, _ bun.IDB, labels []*Label) error {
	for _, l := range labels {
		if r.labels[l.ObjectID] == nil {
			r.labels[l.ObjectID] = map[string]string{}
		}
		r.labels[l.ObjectID][l.Key] = l.Value
	}
	return nil
}

func (r *memRepo) DeleteLabels(_ context.Context, _ bun.IDB, labels []*Label) error {
	for _, l := range labels {
		delete(r.labels[l.ObjectID], l.Key)
	}
	return nil
}

func (r *memRepo) Wait(_ context.Context, _ bun.IDB, relations []*Waiting) error {
	for _, w := range relations {
		r.waiting[[3]string{w.FromID, w.ToID, w.Kind}] = w
	}
	return nil
}

func (r *memRepo) WaitingOn(_ context.Context, _ bun.IDB, names []string) ([]*Waiting, error) {
	in := map[string]bool{}
	for _, n := range names {
		in[n] = true
	}
	out := []*Waiting{}
	for _, w := range r.waiting {
		if in[w.FromID] || in[w.ToID] {
			out = append(out, w)
		}
	}
	return out, nil
}

func (r *memRepo) Unwait(_ context.Context, _ bun.IDB, relations []*Waiting) error {
	for _, w := range relations {
		delete(r.waiting, [3]string{w.FromID, w.ToID, w.Kind})
	}
	return nil
}

func (r *memRepo) Landed(_ context.Context, _ bun.IDB, tasks []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	for _, id := range tasks {
		if r.landed[id] != nil {
			out[id] = true
		}
	}
	return out, nil
}

func (r *memRepo) SeenEver(_ context.Context, _ bun.IDB, ids []string) ([]*Presence, error) {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	out := []*Presence{}
	for _, p := range r.presence {
		if in[p.ObjectID] {
			c := *p
			out = append(out, &c)
		}
	}
	return out, nil
}

func (r *memRepo) SeenLately(_ context.Context, _ bun.IDB, after *SeenCursor, limit int) ([]*Presence, error) {
	out := []*Presence{}
	for _, p := range r.presence {
		if p.Until.IsZero() && (after == nil || p.SeenAt.After(after.At) ||
			(p.SeenAt.Equal(after.At) && (p.ObjectID > after.ID || (p.ObjectID == after.ID && p.Source > after.Source)))) {
			c := *p
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].SeenAt.Equal(out[j].SeenAt) {
			return out[i].SeenAt.Before(out[j].SeenAt)
		}
		if out[i].ObjectID != out[j].ObjectID {
			return out[i].ObjectID < out[j].ObjectID
		}
		return out[i].Source < out[j].Source
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (r *memRepo) Landings(_ context.Context, _ bun.IDB, tasks []uuid.UUID) ([]*Landed, error) {
	out := []*Landed{}
	for _, id := range tasks {
		if l := r.landed[id]; l != nil {
			out = append(out, l)
		}
	}
	return out, nil
}

func (r *memRepo) MarkLanded(_ context.Context, _ bun.IDB, landed *Landed) error {
	if r.landed[landed.TaskID] == nil {
		r.landed[landed.TaskID] = landed
	}
	return nil
}

func (r *memRepo) ReadTo(_ context.Context, _ bun.IDB) (time.Time, error) { return r.readTo, nil }

func (r *memRepo) SetReadTo(_ context.Context, _ bun.IDB, to time.Time) error {
	r.readTo = to
	return nil
}

// world is a service over a memory estate, with a clock that moves a
// minute each landing: a task goes out, and its report lands after.
type world struct {
	t    *testing.T
	repo *memRepo
	svc  *Service
	now  time.Time
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, repo: newMemRepo(), now: time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)}
	w.svc = NewService(w.repo, nil, func() time.Time { return w.now })
	return w
}

// land takes reports in as one task sent half a minute before now.
func (w *world) land(reports ...string) Tally {
	w.t.Helper()
	return w.landBy("", reports...)
}

// landBy takes reports in as one task of connector.
func (w *world) landBy(connector string, reports ...string) Tally {
	w.t.Helper()
	w.now = w.now.Add(time.Minute)
	in := Landing{TaskID: uuid.New(), Connector: connector, SentAt: w.now.Add(-30 * time.Second)}
	for _, raw := range reports {
		r, err := ParseReport([]byte(raw))
		if err != nil {
			w.t.Fatalf("report: %v", err)
		}
		in.Reports = append(in.Reports, r)
	}
	tally, err := w.svc.Land(context.Background(), nil, in)
	if err != nil {
		w.t.Fatalf("land: %v", err)
	}
	return tally
}

func (w *world) changes() map[string]*ObjectWire {
	w.t.Helper()
	changes, _, err := w.svc.Changes(context.Background(), nil, "", FeedPageMost)
	if err != nil {
		w.t.Fatalf("changes: %v", err)
	}
	out := map[string]*ObjectWire{}
	for _, c := range changes {
		out[c.ID] = c.Object
	}
	return out
}

func (w *world) stamps() map[string]time.Time {
	out := map[string]time.Time{}
	for id, o := range w.repo.objects {
		out[id] = o.ChangedAt
	}
	return out
}

const linuxReport = `{"source":"linux:web1","complete":true,
  "objects":[{"id":"linux:web1:machine","kind":"machine","name":" web1 ","attrs":{"os":"Debian 12","cpu":4,
    "packages":[{"name":"openssl","version":"3.0.11","arch":"amd64","source":{"name":"openssl","version":"3.0.11-1"}},
                {"name":"bash","version":"5.2","arch":"amd64"}]}}],
  "relations":[{"from":"linux:web1:machine","to":"smbios:aaaa","kind":"stands_on","attrs":{"isolation":"hypervisor"}}]}`

const vsphereReport = `{"source":"vsphere:dc1","complete":true,
  "objects":[{"id":"vsphere:dc1:host-1","kind":"host","name":"esx1","attrs":{}},
             {"id":"vsphere:dc1:vm-7","kind":"vm","name":"web1","attrs":{},"aliases":["smbios:aaaa"]}],
  "relations":[{"from":"vsphere:dc1:vm-7","to":"vsphere:dc1:host-1","kind":"stands_on"}]}`

func TestLandKeepsAMachineWithItsPackagesApart(t *testing.T) {
	w := newWorld(t)
	w.land(linuxReport)

	m := w.changes()["linux:web1:machine"]
	if m == nil || m.Name != "web1" || m.Kind != "machine" || *m.Layer != LayerOS {
		t.Fatalf("machine = %+v", m)
	}
	if m.Attrs["packages"] != float64(2) {
		t.Errorf("packages attribute = %v, want how many there are", m.Attrs["packages"])
	}
	if len(m.Packages) != 2 || m.Packages[1].Name != "openssl" || m.Packages[1].Source == nil || m.Packages[0].Source != nil {
		t.Errorf("packages = %+v", m.Packages)
	}
}

func TestAScanThatFindsEverythingAsItWasChangesNothing(t *testing.T) {
	w := newWorld(t)
	w.land(linuxReport, vsphereReport)
	before := w.stamps()

	w.land(linuxReport, vsphereReport)

	for id, at := range w.stamps() {
		if !at.Equal(before[id]) {
			t.Errorf("%s was stamped as changed by a scan that changed nothing", id)
		}
	}
}

func TestARelationWaitsForTheObjectItPointsAt(t *testing.T) {
	w := newWorld(t)
	tally := w.land(linuxReport)
	if tally.Waiting != 1 || len(w.changes()["linux:web1:machine"].Relations) != 0 {
		t.Fatalf("the machine's VM is not here yet: waiting = %d", tally.Waiting)
	}

	w.land(vsphereReport)

	rels := w.changes()["linux:web1:machine"].Relations
	if len(rels) != 1 || rels[0].To != "vsphere:dc1:vm-7" || rels[0].Attrs["isolation"] != "hypervisor" {
		t.Errorf("relations = %+v, want the machine on the VM its alias names", rels)
	}
	if len(w.repo.waiting) != 0 {
		t.Errorf("%d relations still wait", len(w.repo.waiting))
	}
}

func TestACompleteReportForgetsWhatItNoLongerCarries(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)

	tally := w.land(`{"source":"vsphere:dc1","complete":true,
	  "objects":[{"id":"vsphere:dc1:host-1","kind":"host","name":"esx1","attrs":{}}],"relations":[]}`)

	got := w.changes()
	if tally.Missing != 1 || !got["vsphere:dc1:vm-7"].Gone || got["vsphere:dc1:host-1"].Gone {
		t.Errorf("missing = %d, vm gone = %v, host gone = %v", tally.Missing, got["vsphere:dc1:vm-7"].Gone, got["vsphere:dc1:host-1"].Gone)
	}
	if len(got["vsphere:dc1:vm-7"].Relations) != 0 {
		t.Errorf("the VM still stands on its host: %+v", got["vsphere:dc1:vm-7"].Relations)
	}
}

func TestALandingCountsWhatIsNewAndWhatStandsOtherwise(t *testing.T) {
	w := newWorld(t)
	first := w.land(vsphereReport)
	if first.Added != first.Objects || first.Changed != 0 {
		t.Fatalf("first landing: added = %d of %d, changed = %d", first.Added, first.Objects, first.Changed)
	}

	same := w.land(vsphereReport)
	renamed := w.land(`{"source":"vsphere:dc1","complete":false,
	  "objects":[{"id":"vsphere:dc1:host-1","kind":"host","name":"esx1-new","attrs":{}}],"relations":[]}`)

	if same.Added != 0 || same.Changed != 0 {
		t.Errorf("a scan that found everything as it was: added = %d, changed = %d", same.Added, same.Changed)
	}
	if renamed.Added != 0 || renamed.Changed != 1 {
		t.Errorf("a host under a new name: added = %d, changed = %d", renamed.Added, renamed.Changed)
	}
}

func TestTheFeedSaysWhoSeesAnObjectAndUntilWhen(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	w.land(`{"source":"vsphere:dc1","complete":true,
	  "objects":[{"id":"vsphere:dc1:host-1","kind":"host","name":"esx1","attrs":{}}],"relations":[]}`)

	got := w.changes()
	host, vm := got["vsphere:dc1:host-1"].SeenBy, got["vsphere:dc1:vm-7"].SeenBy
	if len(host) != 1 || host[0].Source != "vsphere:dc1" || host[0].Until != nil {
		t.Errorf("host seen by %+v, want its source, still", host)
	}
	if len(vm) != 1 || vm[0].Until == nil {
		t.Errorf("vm seen by %+v, want a stretch that ended", vm)
	}
}

func TestAScanThatChangesNothingIsStillToldAsASighting(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	first := w.now
	w.land(`{"source":"vsphere:dc1","complete":true,
	  "objects":[{"id":"vsphere:dc1:host-1","kind":"host","name":"esx1","attrs":{}}],"relations":[]}`)

	since := first.Add(2 * time.Minute).Unix()
	seen, next, err := w.svc.Sightings(context.Background(), &since, "", SightingsPage)

	if err != nil || next != "" {
		t.Fatalf("sightings: next = %q, err = %v", next, err)
	}
	// The host was brought again; the VM, seen by its source no more, is not told.
	if len(seen) != 1 || seen[0].ID != "vsphere:dc1:host-1" || seen[0].SeenAt != w.now.Format(wireTime) {
		t.Errorf("sightings = %+v, want the host as seen just now", seen)
	}
}

func TestAPartialReportForgetsNothing(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)

	w.land(`{"source":"vsphere:dc1","complete":false,
	  "objects":[{"id":"vsphere:dc1:host-1","kind":"host","name":"esx1","attrs":{}}],"relations":[]}`)

	if vm := w.changes()["vsphere:dc1:vm-7"]; vm.Gone || len(vm.Relations) != 1 {
		t.Errorf("vm = %+v, want it as it was", vm)
	}
}

func TestAnObjectSeenAgainIsGoneNoMore(t *testing.T) {
	w := newWorld(t)
	w.land(vsphereReport)
	w.land(`{"source":"vsphere:dc1","complete":true,"objects":[],"relations":[]}`)

	w.land(vsphereReport)

	if w.changes()["vsphere:dc1:vm-7"].Gone {
		t.Error("the VM is seen again and still gone")
	}
}

func TestACloneIsAMachineOfItsOwn(t *testing.T) {
	w := newWorld(t)
	w.land(linuxReport)

	w.land(`{"source":"linux:web1","complete":true,
	  "objects":[{"id":"linux:web1:machine","kind":"machine","name":"web2","attrs":{}}],
	  "relations":[{"from":"linux:web1:machine","to":"smbios:bbbb","kind":"stands_on"}]}`)

	got := w.changes()
	if len(got) != 2 || got["linux:web1:machine"].Name != "web1" || got["linux:web1:machine"].Gone {
		t.Fatalf("objects = %v, want the first machine as it was and the clone beside it", got)
	}
	// The same machine, reporting again, is still the first.
	w.land(linuxReport)
	if len(w.changes()) != 2 {
		t.Errorf("%d objects after the first reported again, want 2", len(w.changes()))
	}
}

func TestWhatStandsOnAHostIsAtItsSite(t *testing.T) {
	w := newWorld(t)
	w.land(linuxReport, vsphereReport)
	site := "Frankfurt"

	given, err := w.svc.Give(context.Background(), []string{"vsphere:dc1:host-1", "no-such"}, &site, "anna")
	if err != nil || given != 1 {
		t.Fatalf("give: %d, %v", given, err)
	}
	for id, o := range w.changes() {
		if o.Site == nil || *o.Site != site {
			t.Errorf("%s is at %v, want %s", id, o.Site, site)
		}
	}

	// The host has the last word over a site the VM was given itself.
	other := "Berlin"
	if _, err := w.svc.Give(context.Background(), []string{"vsphere:dc1:vm-7"}, &other, "anna"); err != nil {
		t.Fatal(err)
	}
	if s := w.changes()["linux:web1:machine"].Site; s == nil || *s != site {
		t.Errorf("machine is at %v, want the host's %s", s, site)
	}
	if _, err := w.svc.Give(context.Background(), []string{"vsphere:dc1:host-1"}, nil, ""); err != nil {
		t.Fatal(err)
	}
	if s := w.changes()["linux:web1:machine"].Site; s == nil || *s != other {
		t.Errorf("machine is at %v, want the VM's own %s once the host has none", s, other)
	}
}

func TestATaskIsLandedOnce(t *testing.T) {
	w := newWorld(t)
	r, _ := ParseReport([]byte(vsphereReport))
	in := Landing{TaskID: uuid.New(), SentAt: w.now, Reports: []*Report{r}}
	if _, err := w.svc.Land(context.Background(), nil, in); err != nil {
		t.Fatal(err)
	}
	before := w.stamps()
	w.now = w.now.Add(time.Hour)
	again, err := w.svc.Land(context.Background(), nil, in)
	if err != nil || again.Objects != 0 {
		t.Fatalf("landed again: %+v, %v", again, err)
	}
	for id, o := range w.repo.objects {
		if !o.LastSeenAt.Before(w.now) || !o.ChangedAt.Equal(before[id]) {
			t.Errorf("%s was written by a task landed before", id)
		}
	}
}

func TestParseReportRefusesWhatIsNoReportOfObjects(t *testing.T) {
	for name, raw := range map[string]string{
		"a sweep's devices": `{"found":[{"protocol":"snmp","id":"0a"}]}`,
		"an unknown kind":   `{"source":"s","objects":[{"id":"a","kind":"spaceship","name":"a"}]}`,
		"an unknown tie":    `{"source":"s","relations":[{"from":"a","to":"b","kind":"loves"}]}`,
	} {
		if _, err := ParseReport([]byte(raw)); err == nil {
			t.Errorf("%s was read as a report", name)
		}
	}
}

func TestChangesRouteReadsThePagesOfTheFeed(t *testing.T) {
	w := newWorld(t)
	w.land(linuxReport, vsphereReport)
	e := echo.New()
	RegisterRoutes(e.Group(""), w.svc, linkedTo{}, fromAtlas)
	get := func(query string) (int, ChangesWire) {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/estate/changes"+query, nil))
		var page ChangesWire
		_ = json.Unmarshal(rec.Body.Bytes(), &page)
		return rec.Code, page
	}

	seen := map[string]bool{}
	code, page := get("?limit=2")
	for {
		if code != http.StatusOK {
			t.Fatalf("status %d", code)
		}
		for _, c := range page.Changes {
			if seen[c.ID] {
				t.Errorf("%s was told twice in one read", c.ID)
			}
			seen[c.ID] = true
		}
		if page.Next == nil {
			break
		}
		code, page = get("?limit=2&after=" + *page.Next)
	}
	if len(seen) != 3 {
		t.Errorf("read %d objects, want 3", len(seen))
	}

	for _, q := range []string{"?after=nonsense", "?since=yesterday", "?since=1&after=x", "?limit=0"} {
		if code, _ := get(q); code != http.StatusBadRequest {
			t.Errorf("%s answered %d, want 400", q, code)
		}
	}
	// Nothing changed since tomorrow.
	if _, page := get("?since=1900000000"); len(page.Changes) != 0 {
		t.Errorf("%d changes since a moment after them all", len(page.Changes))
	}
}

// linkedTo is which objects systems are made of.
type linkedTo map[string]bool

func (l linkedTo) LinkedObjects(context.Context) (map[string]bool, error) { return l, nil }

const sweepReport = `{"source":"sweep:router","complete":false,
  "objects":[{"id":"snmpv3:80001f88","kind":"netdevice","name":"Huawei 10.0.0.1","attrs":{"addresses":["10.0.0.1"]}},
             {"id":"snmpv3:80002222","kind":"netdevice","name":"10.0.0.2","attrs":{"addresses":["10.0.0.2"]}}],
  "relations":[]}`

const vcdReport = `{"source":"vcd:org1","complete":true,
  "objects":[{"id":"vcd:vm-9","kind":"vm","name":"db1","attrs":{"ips":["10.1.0.9"],"hostname":"db1.local"}}],
  "relations":[]}`

func TestDiscoveredIsWhatNothingIsReachedThroughYet(t *testing.T) {
	w := newWorld(t)
	w.land(linuxReport, vsphereReport, sweepReport, vcdReport)

	found, err := w.svc.Discovered(context.Background(), linkedTo{"snmpv3:80002222": true})
	if err != nil {
		t.Fatalf("discovered: %v", err)
	}
	got := map[string][]string{}
	for _, d := range found {
		got[d.ID] = d.Addresses
	}
	if _, listed := got["vsphere:dc1:vm-7"]; listed {
		t.Error("a VM a machine was read on is listed as found")
	}
	if _, listed := got["snmpv3:80002222"]; listed {
		t.Error("a device a system is made of is listed as found")
	}
	want := map[string][]string{
		"vsphere:dc1:host-1": {"esx1"},
		"snmpv3:80001f88":    {"10.0.0.1"},
		"vcd:vm-9":           {"10.1.0.9", "db1.local"},
	}
	for id, addrs := range want {
		if fmt.Sprint(got[id]) != fmt.Sprint(addrs) {
			t.Errorf("%s: addresses %v, want %v", id, got[id], addrs)
		}
	}
	if len(got) != len(want) {
		t.Errorf("found %v, want %d objects", got, len(want))
	}

	if _, err := w.svc.Found(context.Background(), "linux:web1:machine"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a machine as something a system is made of: err = %v, want ErrNotFound", err)
	}
	if d, err := w.svc.Found(context.Background(), "snmpv3:80001f88"); err != nil || d.Addresses[0] != "10.0.0.1" {
		t.Errorf("found = %+v, %v", d, err)
	}
}

const edgeSwept = `{"source":"sweep:edge","complete":false,
  "objects":[{"id":"snmpv3:80001f88","kind":"netdevice","name":"Huawei 10.0.0.1","attrs":{"addresses":["10.0.0.1"],"maker":"Huawei"}}],
  "relations":[]}`

const routerWalked = `{"source":"junos:JN1","complete":true,
  "objects":[{"id":"junos:JN1:device","kind":"netdevice","name":"edge-1","attrs":{"serial":"JN1",
    "interfaces":[{"name":"ge-0/0/0","mac":null,"addresses":["10.0.0.1/24"]}]}}],
  "relations":[]}`

func discoveredIDs(t *testing.T, w *world, linked linkedTo) map[string]bool {
	t.Helper()
	found, err := w.svc.Discovered(context.Background(), linked)
	if err != nil {
		t.Fatalf("discovered: %v", err)
	}
	out := map[string]bool{}
	for _, d := range found {
		out[d.ID] = true
	}
	return out
}

func TestADeviceTheSameConnectorWalksIsTheOneItsSweepFound(t *testing.T) {
	w := newWorld(t)
	w.landBy("edge", edgeSwept)
	site := "DC1"
	if _, err := w.svc.Give(context.Background(), []string{"snmpv3:80001f88"}, &site, "anna"); err != nil {
		t.Fatalf("give: %v", err)
	}
	if _, err := w.svc.Relabel(context.Background(), []string{"snmpv3:80001f88"}, Relabeling{Set: map[string]string{"team": "net"}}); err != nil {
		t.Fatalf("relabel: %v", err)
	}

	w.landBy("edge", routerWalked)

	if found := w.repo.objects["snmpv3:80001f88"]; found == nil || !found.Gone {
		t.Errorf("the device found = %+v, want it gone into the one walked", found)
	}
	device := w.repo.objects["junos:JN1:device"]
	if device.Site == nil || *device.Site != "DC1" || device.Attrs["maker"] != "Huawei" {
		t.Errorf("walked device = %+v, want it with the site and what the sweep said", device)
	}
	if got := w.changes()["junos:JN1:device"].Labels["team"]; got != "net" {
		t.Errorf("walked device's team = %q, want the label the found one bore", got)
	}
	if got := discoveredIDs(t, w, linkedTo{}); len(got) != 0 {
		t.Errorf("discovered = %v, want nothing: the device is walked", got)
	}

	// Found again, it is the device walked, not a new one.
	w.landBy("edge", edgeSwept)
	if w.repo.objects["snmpv3:80001f88"].Gone != true || w.repo.objects["junos:JN1:device"].Gone {
		t.Error("a sweep finding the device again brought the found one back")
	}
}

func TestAWalkedDeviceGoesByTheIdItWasFoundUnderToo(t *testing.T) {
	w := newWorld(t)
	w.landBy("edge", edgeSwept)
	w.landBy("edge", routerWalked)

	if d, err := w.svc.Found(context.Background(), "snmpv3:80001f88"); err == nil {
		t.Errorf("found = %+v: a walked device is no longer one found", d)
	}
	named, _ := w.repo.Aliases(context.Background(), nil, []string{"snmpv3:80001f88"})
	if named["snmpv3:80001f88"] != "junos:JN1:device" {
		t.Errorf("aliases = %v, want the found id a name of the walked device", named)
	}
}

func TestADeviceAnotherConnectorWalksIsNotGlued(t *testing.T) {
	w := newWorld(t)
	w.landBy("edge", edgeSwept)

	w.landBy("core", routerWalked)

	if w.repo.objects["snmpv3:80001f88"].Gone {
		t.Error("a device behind another connector at the same address was glued")
	}
	if got := discoveredIDs(t, w, linkedTo{}); !got["snmpv3:80001f88"] || got["junos:JN1:device"] {
		t.Errorf("discovered = %v, want the found device alone", got)
	}
}
