// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Service holds the estate's use cases: land what a connector brought,
// give a site, label, read what changed.
type Service struct {
	repo Repository
	// db is what reads go to; nil for a service that only lands.
	db bun.IDB
	// tx runs a write of several steps as one.
	tx  func(ctx context.Context, fn func(ctx context.Context, db bun.IDB) error) error
	now func() time.Time
}

// NewService wires the use cases. db may be nil for a service that only
// lands, inside a transaction handed to Land. now may be nil — the
// default is time.Now (UTC).
func NewService(repo Repository, db *bun.DB, now func() time.Time) *Service {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	s := &Service{repo: repo, now: now}
	if db == nil {
		s.tx = func(ctx context.Context, fn func(context.Context, bun.IDB) error) error { return fn(ctx, nil) }
		return s
	}
	s.db = db
	s.tx = func(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
		return db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error { return fn(ctx, tx) })
	}
	return s
}

// Landing is the reports of one connector task that ended: one from
// each instance that answered ok. SentAt is when the task went out.
type Landing struct {
	TaskID uuid.UUID
	// Connector is the instance the task went to; a device its collect
	// brings is glued to the one its sweep found (glue.go).
	Connector string
	SentAt    time.Time
	Reports   []*Report
}

// Tally is what a landing brought: its objects and relations, the
// relations left waiting for an object, the objects nobody had before
// it, those of the rest that stand otherwise since, and the objects
// its sources brought before and bring no more.
type Tally struct {
	Objects   int
	Relations int
	Waiting   int
	Added     int
	Changed   int
	Missing   int
}

// The attribute a machine keeps what it stands on in.
const identifiedBy = "identifiedBy"

// How far a column or a filing goes: a guard against a loop in what
// was reported.
const depth = 16

// landing is the state of one Land.
type landing struct {
	s         *Service
	db        bun.IDB
	now       time.Time
	connector string
	// touched are the objects that stand otherwise after this landing.
	touched map[string]bool
	// settle are the objects whose site is to be settled again.
	settle map[string]bool
	// brought are the objects the reports carried; added those of them
	// nobody had.
	brought map[string]bool
	added   map[string]bool
	// expected are the objects that still wait to be brought; nil until
	// asked for.
	expected map[string]*Object
}

// Land takes the reports of one task in, inside db, and records the
// task as landed. A task landed before is passed by.
//
// Each report's objects take the new facts on top of what they had; a
// relation to an object no report has brought yet waits for it, and
// the relations that waited for these objects are made now. A complete
// report is all its source has: a relation it brought before the task
// went out and not now is forgotten, an object is no longer seen by it.
// Nothing is given a site here: a person gives one, and what stands on
// it follows.
func (s *Service) Land(ctx context.Context, db bun.IDB, in Landing) (Tally, error) {
	done, err := s.repo.Landed(ctx, db, []uuid.UUID{in.TaskID})
	if err != nil || done[in.TaskID] {
		return Tally{}, err
	}
	l := &landing{
		s: s, db: db, now: s.now(), connector: in.Connector,
		touched: map[string]bool{}, settle: map[string]bool{},
		brought: map[string]bool{}, added: map[string]bool{},
	}
	var tally Tally
	complete := []string{}
	for _, r := range in.Reports {
		source, err := l.part(ctx, r, &tally)
		if err != nil {
			return Tally{}, err
		}
		if r.Complete {
			complete = append(complete, source)
		}
	}
	for _, source := range complete {
		missing, err := l.forget(ctx, source, in.SentAt)
		if err != nil {
			return Tally{}, err
		}
		tally.Missing += missing
	}
	if err := l.settleSites(ctx, keys(l.settle)); err != nil {
		return Tally{}, err
	}
	if err := s.repo.Touch(ctx, db, keys(l.touched)); err != nil {
		return Tally{}, err
	}
	tally.Added = len(l.added)
	for id := range l.brought {
		if l.touched[id] && !l.added[id] {
			tally.Changed++
		}
	}
	return tally, s.repo.MarkLanded(ctx, db, &Landed{
		TaskID: in.TaskID, LandedAt: l.now,
		Objects: tally.Objects, Relations: tally.Relations, Waiting: tally.Waiting,
		Added: tally.Added, Changed: tally.Changed, Missing: tally.Missing,
	})
}

// Refuse records a task whose reports could not be read, so it is not
// read again and says why.
func (s *Service) Refuse(ctx context.Context, db bun.IDB, task uuid.UUID, why string) error {
	return s.repo.MarkLanded(ctx, db, &Landed{TaskID: task, LandedAt: s.now(), Error: why})
}

// ReadTo is the moment the reading of ended tasks got to.
func (s *Service) ReadTo(ctx context.Context, db bun.IDB) (time.Time, error) {
	return s.repo.ReadTo(ctx, db)
}

// SetReadTo keeps the moment the reading of ended tasks got to.
func (s *Service) SetReadTo(ctx context.Context, db bun.IDB, to time.Time) error {
	return s.repo.SetReadTo(ctx, db, to)
}

// Landings returns what became of these tasks' reports; a task not
// taken in yet is left out.
func (s *Service) Landings(ctx context.Context, tasks []uuid.UUID) ([]*Landed, error) {
	return s.repo.Landings(ctx, s.db, tasks)
}

// Landed reports which of these tasks were taken in already.
func (s *Service) Landed(ctx context.Context, db bun.IDB, tasks []uuid.UUID) (map[uuid.UUID]bool, error) {
	return s.repo.Landed(ctx, db, tasks)
}

// apart tells a clone from the machine whose id it reports under.
//
// Machines cloned from one image whose machine-id was not made anew
// report under one id. A machine says what it stands on — its VM's
// BIOS UUID (smbios:…) or the MAC of its first card (mac:…) — and that
// is kept on it. A report whose machine stands on another VM than the
// one its id holds is of a clone: it is taken in under ids of its own,
// so each clone is a machine apart and the first keeps its id.
func (l *landing) apart(ctx context.Context, r *Report) (*Report, error) {
	machineID := r.Source + ":machine"
	stamp := ""
	for _, rel := range r.Relations {
		if rel.From == machineID && rel.Kind == StandsOn &&
			(strings.HasPrefix(rel.To, "smbios:") || strings.HasPrefix(rel.To, "mac:")) {
			stamp = rel.To
			break
		}
	}
	if stamp == "" || !slices.ContainsFunc(r.Objects, func(o ObjectReport) bool { return o.ID == machineID }) {
		return r, nil
	}
	way := func(s string) string {
		before, _, _ := strings.Cut(s, ":")
		return before
	}
	source := r.Source
	known, err := l.s.repo.Objects(ctx, l.db, []string{machineID})
	if err != nil {
		return nil, err
	}
	if len(known) == 1 {
		if held, ok := known[0].Attrs[identifiedBy].(string); ok && held != stamp && way(held) == way(stamp) {
			sum := sha256.Sum256([]byte(stamp))
			source = r.Source + "-" + hex.EncodeToString(sum[:])[:12]
		}
	}
	move := func(id string) string {
		if strings.HasPrefix(id, r.Source+":") {
			return source + id[len(r.Source):]
		}
		return id
	}
	out := &Report{Source: source, Complete: r.Complete}
	for _, o := range r.Objects {
		attrs := o.Attrs
		if o.ID == machineID {
			attrs = maps.Clone(o.Attrs)
			attrs[identifiedBy] = stamp
		}
		out.Objects = append(out.Objects, ObjectReport{ID: move(o.ID), Kind: o.Kind, Name: o.Name, Attrs: attrs, Aliases: o.Aliases})
	}
	for _, rel := range r.Relations {
		out.Relations = append(out.Relations, RelationReport{From: move(rel.From), To: move(rel.To), Kind: rel.Kind, Attrs: rel.Attrs})
	}
	return out, nil
}

// part lands one report and says under which source it was taken in.
func (l *landing) part(ctx context.Context, given *Report, tally *Tally) (string, error) {
	r, err := l.apart(ctx, given)
	if err != nil {
		return "", err
	}
	if r, err = l.underKnownIDs(ctx, r); err != nil {
		return "", err
	}
	repo, db := l.s.repo, l.db

	ids := make([]string, 0, len(r.Objects))
	images := []string{}
	for _, o := range r.Objects {
		ids = append(ids, o.ID)
		if image, ok := o.Attrs["imageId"].(string); ok && o.Kind == "container" && o.Attrs["packages"] == nil {
			images = append(images, image)
		}
	}
	known, err := repo.Objects(ctx, db, ids)
	if err != nil {
		return "", err
	}
	have := map[string]*Object{}
	for _, o := range known {
		have[o.ID] = o
	}
	scanned, err := repo.ImagePackages(ctx, db, images)
	if err != nil {
		return "", err
	}

	installed := map[string][]*Package{}
	for _, o := range r.Objects {
		attrs := maps.Clone(o.Attrs)
		listed, ok := packagesOf(o.ID, attrs["packages"])
		if !ok && attrs["packages"] == nil && o.Kind == "container" {
			// Its collector skipped an image known: what a scanner found in it before stands for its own.
			if image, isText := attrs["imageId"].(string); isText {
				if found, read := scanned[image]; read {
					ok = true
					for _, p := range found {
						listed = append(listed, &Package{Name: p.Name, Version: p.Version, Arch: p.Arch})
					}
				}
			}
		}
		if ok {
			installed[o.ID] = listed
			attrs["packages"] = float64(len(listed))
		}
		l.brought[o.ID] = true
		was := have[o.ID]
		if was == nil {
			l.added[o.ID] = true
			have[o.ID] = &Object{ID: o.ID, Kind: o.Kind, Name: o.Name, Attrs: attrs, FirstSeenAt: l.now, LastSeenAt: l.now}
			l.touched[o.ID] = true
			continue
		}
		// Two sources may report one object: attributes add up, the new value winning.
		merged := maps.Clone(was.Attrs)
		maps.Copy(merged, attrs)
		if was.Kind != o.Kind || was.Name != o.Name || !reflect.DeepEqual(was.Attrs, merged) {
			l.touched[o.ID] = true
		}
		was.Kind, was.Name, was.Attrs, was.LastSeenAt = o.Kind, o.Name, merged, l.now
	}

	// The source sees each from now on, unless it already does.
	open, err := repo.Seen(ctx, db, ids)
	if err != nil {
		return "", err
	}
	seeing := map[string]*Presence{}
	for _, p := range open {
		if p.Source == r.Source {
			seeing[p.ObjectID] = p
		}
	}
	stretches := make([]*Presence, 0, len(ids))
	for _, id := range ids {
		p := seeing[id]
		if p == nil {
			p = &Presence{ObjectID: id, Source: r.Source, Since: l.now}
			seeing[id] = p
			l.touched[id] = true
			have[id].Gone = false
		}
		p.SeenAt = l.now
		stretches = append(stretches, p)
		l.settle[id] = true
	}
	if err := repo.SaveObjects(ctx, db, values(have)); err != nil {
		return "", err
	}
	if err := repo.SavePresence(ctx, db, uniq(stretches)); err != nil {
		return "", err
	}
	if err := l.setPackages(ctx, installed); err != nil {
		return "", err
	}
	if err := l.glue(ctx, l.connector, r, have); err != nil {
		return "", err
	}
	if err := l.meetExpected(ctx, ids, have); err != nil {
		return "", err
	}

	named := map[string]string{}
	for _, o := range r.Objects {
		for _, a := range o.Aliases {
			named[a] = o.ID
		}
	}
	if err := repo.SaveAliases(ctx, db, named); err != nil {
		return "", err
	}
	waiting, err := l.relate(ctx, r, named, have)
	if err != nil {
		return "", err
	}
	if err := l.meet(ctx, ids, named); err != nil {
		return "", err
	}
	tally.Objects += len(r.Objects)
	tally.Relations += len(r.Relations)
	tally.Waiting += waiting
	return r.Source, nil
}

// packagesOf reads a list of packages; false when the attribute is no
// such list. A package named twice is kept once, the one that says its
// source first.
func packagesOf(object string, given any) ([]*Package, bool) {
	list, ok := given.([]any)
	if !ok {
		return nil, false
	}
	byKey := map[[3]string]*Package{}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, false
		}
		name, _ := m["name"].(string)
		version, _ := m["version"].(string)
		arch, isText := m["arch"].(string)
		if name == "" || version == "" || !isText {
			return nil, false
		}
		p := &Package{ObjectID: object, Name: name, Version: version, Arch: arch}
		if src, ok := m["source"].(map[string]any); ok {
			p.SourceName, _ = src["name"].(string)
			p.SourceVersion, _ = src["version"].(string)
		}
		key := [3]string{name, version, arch}
		if was := byKey[key]; was == nil || (was.SourceName == "" && p.SourceName != "") {
			byKey[key] = p
		}
	}
	return values(byKey), true
}

// setPackages replaces what each object has, where it differs. A
// source told before is kept: what a scanner found, with none, does
// not take it away.
func (l *landing) setPackages(ctx context.Context, installed map[string][]*Package) error {
	held, err := l.s.repo.Packages(ctx, l.db, keys(installed))
	if err != nil {
		return err
	}
	type key [4]string
	was := map[key]*Package{}
	count := map[string]int{}
	for _, p := range held {
		was[key{p.ObjectID, p.Name, p.Version, p.Arch}] = p
		count[p.ObjectID]++
	}
	for id, listed := range installed {
		same := len(listed) == count[id]
		for _, p := range listed {
			p.ObjectID = id
			old := was[key{id, p.Name, p.Version, p.Arch}]
			if old != nil && p.SourceName == "" {
				p.SourceName, p.SourceVersion = old.SourceName, old.SourceVersion
			}
			same = same && old != nil && old.SourceName == p.SourceName && old.SourceVersion == p.SourceVersion
		}
		if same {
			continue
		}
		if err := l.s.repo.SetPackages(ctx, l.db, id, listed); err != nil {
			return err
		}
		l.touched[id] = true
	}
	return nil
}

// relate makes the report's relations whose ends are both in the
// estate and leaves the others waiting, under the names they were
// given. How many wait.
func (l *landing) relate(ctx context.Context, r *Report, named map[string]string, here map[string]*Object) (int, error) {
	repo, db := l.s.repo, l.db
	// An end may be another name of an object: this report's own, or one the estate knows.
	unknown := []string{}
	for _, rel := range r.Relations {
		for _, end := range []string{rel.From, rel.To} {
			if _, ok := named[end]; !ok {
				unknown = append(unknown, end)
			}
		}
	}
	resolved, err := repo.Aliases(ctx, db, unknown)
	if err != nil {
		return 0, err
	}
	idOf := func(end string) string {
		if id, ok := named[end]; ok {
			return id
		}
		if id, ok := resolved[end]; ok {
			return id
		}
		return end
	}
	ends := []string{}
	for _, rel := range r.Relations {
		ends = append(ends, idOf(rel.From), idOf(rel.To))
	}
	exists, err := l.existing(ctx, ends, here)
	if err != nil {
		return 0, err
	}
	ready := map[[3]string]*Relation{}
	waiting := map[[3]string]*Waiting{}
	for _, rel := range r.Relations {
		from, to := idOf(rel.From), idOf(rel.To)
		if exists[from] && exists[to] {
			ready[[3]string{from, to, rel.Kind}] = &Relation{FromID: from, ToID: to, Kind: rel.Kind, Attrs: rel.Attrs, Source: r.Source, SeenAt: l.now}
		} else {
			waiting[[3]string{rel.From, rel.To, rel.Kind}] = &Waiting{FromID: rel.From, ToID: rel.To, Kind: rel.Kind, Attrs: rel.Attrs, Source: r.Source, At: l.now}
		}
	}
	if err := l.saveRelations(ctx, values(ready)); err != nil {
		return 0, err
	}
	return len(waiting), repo.Wait(ctx, db, values(waiting))
}

// existing reports which of these ids are objects of the estate.
func (l *landing) existing(ctx context.Context, ids []string, here map[string]*Object) (map[string]bool, error) {
	out := map[string]bool{}
	ask := []string{}
	for _, id := range ids {
		if here[id] != nil {
			out[id] = true
		} else {
			ask = append(ask, id)
		}
	}
	found, err := l.s.repo.Objects(ctx, l.db, uniqStrings(ask))
	if err != nil {
		return nil, err
	}
	for _, o := range found {
		out[o.ID] = true
	}
	return out, nil
}

// saveRelations writes relations; the object one is from stands
// otherwise when the relation is new or says something else.
func (l *landing) saveRelations(ctx context.Context, relations []*Relation) error {
	froms := []string{}
	for _, r := range relations {
		froms = append(froms, r.FromID)
	}
	held, err := l.s.repo.RelationsFrom(ctx, l.db, uniqStrings(froms))
	if err != nil {
		return err
	}
	was := map[[3]string]*Relation{}
	for _, r := range held {
		was[[3]string{r.FromID, r.ToID, r.Kind}] = r
	}
	for _, r := range relations {
		old := was[[3]string{r.FromID, r.ToID, r.Kind}]
		if old == nil || !reflect.DeepEqual(old.Attrs, r.Attrs) {
			l.touched[r.FromID] = true
		}
		if old == nil {
			l.settle[r.FromID], l.settle[r.ToID] = true, true
		}
	}
	return l.s.repo.SaveRelations(ctx, l.db, relations)
}

// meet makes the relations that waited for one of these objects, by
// its id or another of its names, now that it is here.
func (l *landing) meet(ctx context.Context, ids []string, named map[string]string) error {
	repo, db := l.s.repo, l.db
	waited, err := repo.WaitingOn(ctx, db, append(keys(named), ids...))
	if err != nil || len(waited) == 0 {
		return err
	}
	ends := []string{}
	for _, w := range waited {
		ends = append(ends, w.FromID, w.ToID)
	}
	resolved, err := repo.Aliases(ctx, db, uniqStrings(ends))
	if err != nil {
		return err
	}
	idOf := func(end string) string {
		if id, ok := named[end]; ok {
			return id
		}
		if id, ok := resolved[end]; ok {
			return id
		}
		return end
	}
	tied := []string{}
	for _, w := range waited {
		tied = append(tied, idOf(w.FromID), idOf(w.ToID))
	}
	exists, err := l.existing(ctx, tied, nil)
	if err != nil {
		return err
	}
	made := map[[3]string]*Relation{}
	done := []*Waiting{}
	for _, w := range waited {
		from, to := idOf(w.FromID), idOf(w.ToID)
		if exists[from] && exists[to] {
			// Made now, it is still of the report that brought it.
			made[[3]string{from, to, w.Kind}] = &Relation{FromID: from, ToID: to, Kind: w.Kind, Attrs: w.Attrs, Source: w.Source, SeenAt: w.At}
			done = append(done, w)
		}
	}
	if err := l.saveRelations(ctx, values(made)); err != nil {
		return err
	}
	return repo.Unwait(ctx, db, done)
}

// forget lets go of what a complete report of source no longer
// carries: the relations it brought before the task went out, and its
// sight of the objects it saw before then. How many objects it sees no
// more.
func (l *landing) forget(ctx context.Context, source string, before time.Time) (int, error) {
	repo, db := l.s.repo, l.db
	stale, err := repo.StaleRelations(ctx, db, source, before)
	if err != nil {
		return 0, err
	}
	for _, r := range stale {
		l.touched[r.FromID] = true
		l.settle[r.FromID] = true
	}
	if err := repo.DeleteRelations(ctx, db, stale); err != nil {
		return 0, err
	}
	unseen, err := repo.StalePresence(ctx, db, source, before)
	if err != nil || len(unseen) == 0 {
		return 0, err
	}
	ids := make([]string, 0, len(unseen))
	for _, p := range unseen {
		p.Until = before
		ids = append(ids, p.ObjectID)
		l.touched[p.ObjectID] = true
	}
	if err := repo.SavePresence(ctx, db, unseen); err != nil {
		return 0, err
	}
	// Seen by no source any more, it is gone: kept, with all it had.
	still, err := repo.Seen(ctx, db, ids)
	if err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	for _, p := range still {
		seen[p.ObjectID] = true
	}
	objects, err := repo.Objects(ctx, db, ids)
	if err != nil {
		return 0, err
	}
	gone := []*Object{}
	for _, o := range objects {
		if !seen[o.ID] {
			o.Gone = true
			gone = append(gone, o)
		}
	}
	return len(unseen), repo.SaveObjects(ctx, db, gone)
}

// settleSites settles where these objects are, and with them all that
// stands on them and every group they are filed under.
//
//	what runs   the site of what it stands on; when that is at none,
//	            the site it was given itself
//	a segment   the site it was given
//	a group     the one site everything filed under it is at; none
//	            when its members are at several, or at none
//
// So what an object stands on has the last word: a VM given one site
// and seen later on a host at another is at the host's.
func (l *landing) settleSites(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	repo, db := l.s.repo, l.db
	on := map[string]map[string]bool{}
	stand := func(from, to string) {
		if on[from] == nil {
			on[from] = map[string]bool{}
		}
		on[from][to] = true
	}
	// Up the columns: everything standing on these.
	moved := map[string]bool{}
	for _, id := range ids {
		moved[id] = true
	}
	frontier := ids
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		rels, err := repo.RelationsOf(ctx, db, frontier, StandsOn)
		if err != nil {
			return err
		}
		next := []string{}
		for _, r := range rels {
			stand(r.FromID, r.ToID)
			if moved[r.ToID] && !moved[r.FromID] {
				moved[r.FromID] = true
				next = append(next, r.FromID)
			}
		}
		frontier = next
	}
	// Down them: what each of those stands on, to the ground.
	column := maps.Clone(moved)
	under := map[string]bool{}
	for _, tos := range on {
		for to := range tos {
			if !column[to] {
				under[to] = true
			}
		}
	}
	frontier = keys(under)
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		for _, id := range frontier {
			column[id] = true
		}
		rels, err := repo.RelationsOf(ctx, db, frontier, StandsOn)
		if err != nil {
			return err
		}
		next := map[string]bool{}
		for _, r := range rels {
			stand(r.FromID, r.ToID)
			if !column[r.ToID] {
				next[r.ToID] = true
			}
		}
		frontier = keys(next)
	}
	// Up the filings: every group one of them is under.
	filedUnder := map[string]bool{}
	frontier = keys(moved)
	for hop := 0; hop < depth && len(frontier) > 0; hop++ {
		rels, err := repo.RelationsOf(ctx, db, frontier, MemberOf)
		if err != nil {
			return err
		}
		filed := map[string]bool{}
		for _, id := range frontier {
			filed[id] = true
		}
		next := []string{}
		for _, r := range rels {
			if filed[r.FromID] && !filedUnder[r.ToID] {
				filedUnder[r.ToID] = true
				next = append(next, r.ToID)
			}
		}
		frontier = next
	}
	found, err := repo.Objects(ctx, db, append(keys(column), keys(filedUnder)...))
	if err != nil {
		return err
	}
	known := map[string]*Object{}
	for _, o := range found {
		known[o.ID] = o
	}
	for id := range moved {
		if o := known[id]; o != nil && IsGroup(o.Kind) {
			filedUnder[id] = true
		}
	}
	members := map[string]map[string]bool{}
	rels, err := repo.RelationsOf(ctx, db, keys(filedUnder), MemberOf)
	if err != nil {
		return err
	}
	outside := map[string]bool{}
	for _, r := range rels {
		if filedUnder[r.ToID] {
			if members[r.ToID] == nil {
				members[r.ToID] = map[string]bool{}
			}
			members[r.ToID][r.FromID] = true
			if known[r.FromID] == nil {
				outside[r.FromID] = true
			}
		}
	}
	more, err := repo.Objects(ctx, db, keys(outside))
	if err != nil {
		return err
	}
	for _, o := range more {
		known[o.ID] = o
	}

	asked := map[string]*Object{}
	for id, o := range known {
		if column[id] || filedUnder[id] {
			asked[id] = o
		}
	}
	placed := []*Object{}
	for id, site := range sitesOf(asked, known, on, members) {
		o := known[id]
		if (o.Site == nil) != (site == nil) || (site != nil && *o.Site != *site) {
			o.Site = site
			placed = append(placed, o)
			l.touched[id] = true
		}
	}
	return repo.SaveObjects(ctx, db, placed)
}

// sitesOf is the site of each asked object by the rule of settleSites:
// on what each stands on, members what is filed under each group. An
// object the rule is not asked of is where known has it.
func sitesOf(asked, known map[string]*Object, on, members map[string]map[string]bool) map[string]*string {
	out := map[string]*string{}
	walking := map[string]bool{}
	var siteOf func(id string) *string
	siteOf = func(id string) *string {
		o := asked[id]
		if o == nil {
			if k := known[id]; k != nil {
				return k.Site
			}
			return nil
		}
		if site, done := out[id]; done {
			return site
		}
		if walking[id] {
			return nil
		}
		walking[id] = true
		var site *string
		if IsGroup(o.Kind) {
			at := map[string]bool{}
			for _, m := range sorted(members[id]) {
				if s := siteOf(m); s != nil {
					at[*s] = true
				}
			}
			if len(at) == 1 {
				name := keys(at)[0]
				site = &name
			}
		} else {
			for _, below := range sorted(on[id]) {
				if s := siteOf(below); s != nil {
					site = s
					break
				}
			}
			if site == nil {
				site = o.GivenSite
			}
		}
		delete(walking, id)
		out[id] = site
		return site
	}
	for id := range asked {
		siteOf(id)
	}
	return out
}

// Give gives a site to those of these objects one can be given to, a
// nil site taking back what they were given, and settles where they
// and all on them are. How many took it.
func (s *Service) Give(ctx context.Context, ids []string, site *string, by string) (int, error) {
	if site != nil && strings.TrimSpace(*site) == "" {
		return 0, ErrBadSite
	}
	taken := 0
	err := s.tx(ctx, func(ctx context.Context, tx bun.IDB) error {
		l := &landing{s: s, db: tx, now: s.now(), touched: map[string]bool{}, settle: map[string]bool{}}
		objects, err := s.repo.Objects(ctx, tx, ids)
		if err != nil {
			return err
		}
		taking := []*Object{}
		for _, o := range objects {
			if !IsPlaceable(o.Kind) {
				continue
			}
			o.GivenSite, o.GivenBy, o.GivenAt = site, by, l.now
			if site == nil {
				o.GivenBy, o.GivenAt = "", time.Time{}
			}
			taking = append(taking, o)
			l.settle[o.ID] = true
		}
		taken = len(taking)
		if err := s.repo.SaveObjects(ctx, tx, taking); err != nil {
			return err
		}
		if err := l.settleSites(ctx, keys(l.settle)); err != nil {
			return err
		}
		return s.repo.Touch(ctx, tx, keys(l.touched))
	})
	return taken, err
}

// RenameSite writes a site's new name wherever the old one stands.
func (s *Service) RenameSite(ctx context.Context, from, to string) error {
	if strings.TrimSpace(from) == "" || strings.TrimSpace(to) == "" {
		return ErrBadSite
	}
	return s.repo.RenameSite(ctx, s.db, from, to)
}

// How far back of the moment asked for a read begins: a change is
// stamped as it is written and comes to be read only once its writing
// is over, so one written slowly may stand a little before what a
// reader read last. Twice told is better than never: a reader keeps
// what it was told by the id.
const feedOverlap = 60 * time.Second

// The objects a page holds when the reader does not say, and the most
// it may ask: a machine brings a thousand packages with it.
const (
	FeedPage     = 50
	FeedPageMost = 200
)

// Changes reads a page of the feed: the objects in the order they last
// changed, each as it is now. since begins a read at that moment, in
// seconds since 1970-01-01 UTC — everything, when nil; after goes on
// with the page a read gave. next is empty when the page took all there
// was. ErrBadCursor when after is no page this gave.
func (s *Service) Changes(ctx context.Context, since *int64, after string, limit int) (changes []ChangeWire, next string, err error) {
	var from *Cursor
	switch {
	case after != "":
		raw, err := base64.RawURLEncoding.DecodeString(after)
		if err != nil {
			return nil, "", ErrBadCursor
		}
		from = &Cursor{}
		if err := json.Unmarshal(raw, from); err != nil || from.At.IsZero() {
			return nil, "", ErrBadCursor
		}
	case since != nil:
		at := time.Unix(*since, 0).Add(-feedOverlap)
		if at.Before(time.Unix(0, 0)) {
			at = time.Unix(0, 0)
		}
		from = &Cursor{At: at.UTC()}
	}
	objects, err := s.repo.Changed(ctx, s.db, from, limit+1)
	if err != nil {
		return nil, "", err
	}
	if len(objects) > limit {
		objects = objects[:limit]
		last := objects[limit-1]
		raw, err := json.Marshal(Cursor{At: last.ChangedAt.UTC(), ID: last.ID})
		if err != nil {
			return nil, "", fmt.Errorf("estate: cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	ids := make([]string, 0, len(objects))
	for _, o := range objects {
		ids = append(ids, o.ID)
	}
	relations, err := s.repo.RelationsFrom(ctx, s.db, ids)
	if err != nil {
		return nil, "", err
	}
	packages, err := s.repo.Packages(ctx, s.db, ids)
	if err != nil {
		return nil, "", err
	}
	stretches, err := s.repo.SeenEver(ctx, s.db, ids)
	if err != nil {
		return nil, "", err
	}
	labels, err := s.repo.Labels(ctx, s.db, ids)
	if err != nil {
		return nil, "", err
	}
	seenBy := map[string][]*Presence{}
	for _, p := range stretches {
		seenBy[p.ObjectID] = append(seenBy[p.ObjectID], p)
	}
	outgoing := map[string][]*Relation{}
	for _, r := range relations {
		outgoing[r.FromID] = append(outgoing[r.FromID], r)
	}
	has := map[string][]*Package{}
	for _, p := range packages {
		has[p.ObjectID] = append(has[p.ObjectID], p)
	}
	changes = make([]ChangeWire, 0, len(objects))
	for _, o := range objects {
		changes = append(changes, newChangeWire(o, labels[o.ID], outgoing[o.ID], has[o.ID], seenBy[o.ID]))
	}
	return changes, next, nil
}

// The sightings a page holds when the reader does not say, and the
// most it may ask.
const (
	SightingsPage     = 1000
	SightingsPageMost = 5000
)

// Sightings reads a page of who sees what: each object a source still
// sees with when it last brought it, in the order of those moments. A
// scan that finds an object as it was is no change to it, and is told
// here alone. since begins a read at that moment, in seconds since
// 1970-01-01 UTC — everything, when nil; after goes on with the page a
// read gave. next is empty when the page took all there was.
// ErrBadCursor when after is no page this gave.
func (s *Service) Sightings(ctx context.Context, since *int64, after string, limit int) (seen []SightingWire, next string, err error) {
	var from *SeenCursor
	switch {
	case after != "":
		raw, err := base64.RawURLEncoding.DecodeString(after)
		if err != nil {
			return nil, "", ErrBadCursor
		}
		from = &SeenCursor{}
		if err := json.Unmarshal(raw, from); err != nil || from.At.IsZero() {
			return nil, "", ErrBadCursor
		}
	case since != nil:
		at := time.Unix(*since, 0).Add(-feedOverlap)
		if at.Before(time.Unix(0, 0)) {
			at = time.Unix(0, 0)
		}
		from = &SeenCursor{At: at.UTC()}
	}
	stretches, err := s.repo.SeenLately(ctx, s.db, from, limit+1)
	if err != nil {
		return nil, "", err
	}
	if len(stretches) > limit {
		stretches = stretches[:limit]
		last := stretches[limit-1]
		raw, err := json.Marshal(SeenCursor{At: last.SeenAt.UTC(), ID: last.ObjectID, Source: last.Source})
		if err != nil {
			return nil, "", fmt.Errorf("estate: cursor: %w", err)
		}
		next = base64.RawURLEncoding.EncodeToString(raw)
	}
	seen = make([]SightingWire, 0, len(stretches))
	for _, p := range stretches {
		seen = append(seen, SightingWire{ID: p.ObjectID, Source: p.Source, SeenAt: p.SeenAt.UTC().Format(wireTime)})
	}
	return seen, next, nil
}

func keys[K comparable, V any](m map[K]V) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func values[K comparable, V any](m map[K]V) []V {
	out := make([]V, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func sorted(set map[string]bool) []string {
	out := keys(set)
	sort.Strings(out)
	return out
}

func uniqStrings(in []string) []string {
	seen := map[string]bool{}
	for _, s := range in {
		seen[s] = true
	}
	return keys(seen)
}

// uniq keeps each stretch once: a report may name an object twice.
func uniq(in []*Presence) []*Presence {
	seen := map[*Presence]bool{}
	out := make([]*Presence, 0, len(in))
	for _, p := range in {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}
