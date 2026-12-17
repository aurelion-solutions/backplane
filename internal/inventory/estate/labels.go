// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package estate

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"unicode/utf8"

	"github.com/uptrace/bun"
)

// labelKey is what a label's key may be: a query names it bare.
var labelKey = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)

const maxLabelValue = 256

// Relabeling is a change of labels: these set, in place of what their
// keys had, and the labels of these keys taken off. A key in both is set.
type Relabeling struct {
	Set    map[string]string
	Remove []string
}

func (r Relabeling) check() error {
	if len(r.Set) == 0 && len(r.Remove) == 0 {
		return fmt.Errorf("%w: nothing to set and nothing to take off", ErrBadLabels)
	}
	for _, key := range append(keys(r.Set), r.Remove...) {
		if !labelKey.MatchString(key) {
			return fmt.Errorf("%w: %q is no key: up to 63 letters, digits, _ . -, a letter or a digit first", ErrBadLabels, key)
		}
	}
	for key, value := range r.Set {
		if utf8.RuneCountInString(value) > maxLabelValue {
			return fmt.Errorf("%w: the value of %s is longer than %d characters", ErrBadLabels, key, maxLabelValue)
		}
	}
	return nil
}

// Relabel changes the labels of these objects. The ids of those that
// changed, in order: one that stood so already, or that the estate does
// not hold, is left out.
func (s *Service) Relabel(ctx context.Context, ids []string, change Relabeling) ([]string, error) {
	if err := change.check(); err != nil {
		return nil, err
	}
	changed := []string{}
	err := s.tx(ctx, func(ctx context.Context, tx bun.IDB) error {
		objects, err := s.repo.Objects(ctx, tx, ids)
		if err != nil {
			return err
		}
		here := make([]string, 0, len(objects))
		for _, o := range objects {
			here = append(here, o.ID)
		}
		had, err := s.repo.Labels(ctx, tx, here)
		if err != nil {
			return err
		}
		set, off := []*Label{}, []*Label{}
		for _, id := range here {
			before := len(set) + len(off)
			for key, value := range change.Set {
				if was, ok := had[id][key]; !ok || was != value {
					set = append(set, &Label{ObjectID: id, Key: key, Value: value})
				}
			}
			for _, key := range uniqStrings(change.Remove) {
				_, has := had[id][key]
				if _, kept := change.Set[key]; has && !kept {
					off = append(off, &Label{ObjectID: id, Key: key})
				}
			}
			if len(set)+len(off) > before {
				changed = append(changed, id)
			}
		}
		if err := s.repo.SaveLabels(ctx, tx, set); err != nil {
			return err
		}
		if err := s.repo.DeleteLabels(ctx, tx, off); err != nil {
			return err
		}
		return s.repo.Touch(ctx, tx, changed)
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(changed)
	return changed, nil
}

// passLabels gives to the labels from bears, under its own; whether
// there was one to give.
func (l *landing) passLabels(ctx context.Context, to, from string) (bool, error) {
	had, err := l.s.repo.Labels(ctx, l.db, []string{to, from})
	if err != nil {
		return false, err
	}
	passed := []*Label{}
	for key, value := range had[from] {
		if _, own := had[to][key]; !own {
			passed = append(passed, &Label{ObjectID: to, Key: key, Value: value})
		}
	}
	return len(passed) > 0, l.s.repo.SaveLabels(ctx, l.db, passed)
}
