// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/uptrace/bun"
)

// expectedPrefix begins the id of every object that is only expected, so
// it is never one a connector gives.
const expectedPrefix = "expected:"

// Expectation is an object a product expects to be there and no report
// has brought: a VM of a plan. Names are what it may be reported under,
// besides its own; Since is when it came to be expected.
type Expectation struct {
	ID    string
	Kind  string
	Name  string
	Names []string
	Attrs map[string]any
	Since time.Time
}

func (e Expectation) check() error {
	switch {
	case !strings.HasPrefix(e.ID, expectedPrefix) || e.ID == expectedPrefix:
		return fmt.Errorf("%w: the id %q does not begin with %s", ErrBadExpected, e.ID, expectedPrefix)
	case strings.TrimSpace(e.Name) == "":
		return fmt.Errorf("%w: %s has no name", ErrBadExpected, e.ID)
	case !IsKind(e.Kind):
		return fmt.Errorf("%w: %s is of the unknown kind %q", ErrBadExpected, e.ID, e.Kind)
	case e.Since.IsZero():
		return fmt.Errorf("%w: %s does not say since when", ErrBadExpected, e.ID)
	}
	return nil
}

// asCompared is a name as two are held alike: case and spaces aside.
func asCompared(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, name)
}

// reportedNames are what an object goes by: its name, and the one its
// own system has.
func reportedNames(o *Object) []string {
	names := []string{asCompared(o.Name)}
	if host, ok := o.Attrs["hostname"].(string); ok && host != "" {
		names = append(names, asCompared(host))
	}
	return names
}

// goesBy reports whether one of these names is one the expected object
// waits under.
func (o *Object) goesBy(names []string) bool {
	for _, name := range names {
		if asCompared(o.Name) == name {
			return true
		}
		for _, n := range o.ExpectedNames {
			if asCompared(n) == name {
				return true
			}
		}
	}
	return false
}

// Expect makes these all that product expects: one that is there
// already, by a name it goes by, is passed by; one expected before and
// not now is let go. One that waited already waits since it first did,
// with the site and the labels it was given.
func (s *Service) Expect(ctx context.Context, product string, expected []Expectation) error {
	if product == "" {
		return fmt.Errorf("%w: no product says so", ErrBadExpected)
	}
	ids := make([]string, 0, len(expected))
	kinds := map[string]bool{}
	wanted := map[string]bool{}
	for _, e := range expected {
		if err := e.check(); err != nil {
			return err
		}
		if wanted[e.ID] {
			return fmt.Errorf("%w: %s is there twice", ErrBadExpected, e.ID)
		}
		wanted[e.ID] = true
		ids = append(ids, e.ID)
		kinds[e.Kind] = true
	}
	return s.tx(ctx, func(ctx context.Context, tx bun.IDB) error {
		there := map[string]bool{}
		if len(kinds) > 0 {
			found, err := s.repo.Found(ctx, tx, keys(kinds))
			if err != nil {
				return err
			}
			for _, o := range found {
				for _, name := range reportedNames(o) {
					there[o.Kind+" "+name] = true
				}
			}
		}
		known, err := s.repo.Objects(ctx, tx, ids)
		if err != nil {
			return err
		}
		had := map[string]*Object{}
		for _, o := range known {
			had[o.ID] = o
		}
		waiting, err := s.repo.Expected(ctx, tx)
		if err != nil {
			return err
		}
		saved, touched := []*Object{}, []string{}
		waits := map[string]bool{}
		for _, e := range expected {
			was := had[e.ID]
			if was != nil && !was.Gone && was.ExpectedBy != product {
				return fmt.Errorf("%w: %s is expected by %s", ErrExpectedElsewhere, e.ID, was.ExpectedBy)
			}
			o := e.object(product)
			is := false
			for _, name := range append([]string{e.Name}, e.Names...) {
				is = is || there[e.Kind+" "+asCompared(name)]
			}
			if is {
				continue
			}
			waits[e.ID] = true
			if was != nil && !was.Gone {
				o.FirstSeenAt, o.LastSeenAt = was.FirstSeenAt, was.LastSeenAt
				o.Site, o.GivenSite, o.GivenBy, o.GivenAt = was.Site, was.GivenSite, was.GivenBy, was.GivenAt
				if was.Kind == o.Kind && was.Name == o.Name && reflect.DeepEqual(was.Attrs, o.Attrs) &&
					reflect.DeepEqual(was.ExpectedNames, o.ExpectedNames) {
					continue
				}
			}
			saved = append(saved, o)
			touched = append(touched, o.ID)
		}
		if err := s.repo.SaveObjects(ctx, tx, saved); err != nil {
			return err
		}
		gone := []*Object{}
		for _, o := range waiting {
			if o.ExpectedBy == product && !waits[o.ID] {
				gone = append(gone, o)
				touched = append(touched, o.ID)
			}
		}
		if err := s.letGo(ctx, tx, gone); err != nil {
			return err
		}
		return s.repo.Touch(ctx, tx, touched)
	})
}

func (e Expectation) object(product string) *Object {
	attrs, names := e.Attrs, e.Names
	if attrs == nil {
		attrs = map[string]any{}
	}
	if names == nil {
		names = []string{}
	}
	return &Object{
		ID: e.ID, Kind: e.Kind, Name: e.Name, Attrs: attrs,
		ExpectedBy: product, ExpectedNames: names,
		FirstSeenAt: e.Since, LastSeenAt: e.Since,
	}
}

// letGo takes expected objects out, with what they were given: what was
// only expected never was. The row stays, for the feed to tell that.
func (s *Service) letGo(ctx context.Context, db bun.IDB, objects []*Object) error {
	if len(objects) == 0 {
		return nil
	}
	ids := make([]string, 0, len(objects))
	for _, o := range objects {
		o.Gone, o.Site, o.GivenSite, o.GivenBy, o.GivenAt = true, nil, nil, "", time.Time{}
		ids = append(ids, o.ID)
	}
	had, err := s.repo.Labels(ctx, db, ids)
	if err != nil {
		return err
	}
	labels := []*Label{}
	for id, of := range had {
		for key := range of {
			labels = append(labels, &Label{ObjectID: id, Key: key})
		}
	}
	if err := s.repo.DeleteLabels(ctx, db, labels); err != nil {
		return err
	}
	return s.repo.SaveObjects(ctx, db, objects)
}

// meetExpected lets go of what waited for one of these objects, by a
// name it goes by: its labels stand under the object's own, and the site
// a person gave it is the object's when it was given none.
func (l *landing) meetExpected(ctx context.Context, ids []string, have map[string]*Object) error {
	if l.expected == nil {
		waiting, err := l.s.repo.Expected(ctx, l.db)
		if err != nil {
			return err
		}
		l.expected = map[string]*Object{}
		for _, o := range waiting {
			l.expected[o.ID] = o
		}
	}
	if len(l.expected) == 0 {
		return nil
	}
	for _, id := range uniqStrings(ids) {
		o := have[id]
		names := reportedNames(o)
		for _, waited := range l.expected {
			if waited.Kind != o.Kind || !waited.goesBy(names) {
				continue
			}
			passed, err := l.passLabels(ctx, o.ID, waited.ID)
			if err != nil {
				return err
			}
			if waited.GivenSite != nil && o.GivenSite == nil {
				o.GivenSite, o.GivenBy, o.GivenAt = waited.GivenSite, waited.GivenBy, waited.GivenAt
				if err := l.s.repo.SaveObjects(ctx, l.db, []*Object{o}); err != nil {
					return err
				}
				l.settle[o.ID], passed = true, true
			}
			if passed {
				l.touched[o.ID] = true
			}
			if err := l.s.letGo(ctx, l.db, []*Object{waited}); err != nil {
				return err
			}
			l.touched[waited.ID] = true
			delete(l.expected, waited.ID)
		}
	}
	return nil
}
