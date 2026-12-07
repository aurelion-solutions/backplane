// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// A connector carries a handful of short tags.
const (
	maxTags      = 32
	maxTagLength = 64
)

// NormalizeTags trims tags, drops the empty and the repeated ones and
// keeps the rest in the order given. Always a non-nil slice.
//
// Errors: ErrInvalidTags for more than 32 tags or one longer than 64
// characters.
func NormalizeTags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, tag := range in {
		tag = strings.TrimSpace(tag)
		if tag == "" || slices.Contains(out, tag) {
			continue
		}
		if utf8.RuneCountInString(tag) > maxTagLength {
			return nil, fmt.Errorf("%w: a tag is at most %d characters", ErrInvalidTags, maxTagLength)
		}
		out = append(out, tag)
	}
	if len(out) > maxTags {
		return nil, fmt.Errorf("%w: at most %d tags", ErrInvalidTags, maxTags)
	}
	return out, nil
}

// Matching returns every instance that carries all of requiredTags.
// With no required tags nothing matches: what names no tag is sent to
// no connector. Pure function — no I/O, no clock.
func Matching(instances []*ConnectorInstance, requiredTags []string) []*ConnectorInstance {
	out := make([]*ConnectorInstance, 0, len(instances))
	if len(requiredTags) == 0 {
		return out
	}
	required := toSet(requiredTags)
	for _, inst := range instances {
		if isSuperset(toSet(inst.Tags), required) {
			out = append(out, inst)
		}
	}
	return out
}

// Choose names the connector a task goes to: the first, in the order
// given, of those that carry all of requiredTags, announce operation
// and are online at now.
//
// When there is none the error wraps ErrNoMatchingInstance and says
// why: no tags were named, nobody carries them, nobody that carries
// them announces the operation, or those that fit are silent.
func Choose(instances []*ConnectorInstance, requiredTags []string, operation string, now time.Time) (*ConnectorInstance, error) {
	if len(requiredTags) == 0 {
		return nil, fmt.Errorf("%w: no connector tags are named", ErrNoMatchingInstance)
	}
	tagged := Matching(instances, requiredTags)
	if len(tagged) == 0 {
		return nil, fmt.Errorf("%w: no connector carries the tags %s",
			ErrNoMatchingInstance, strings.Join(requiredTags, ", "))
	}
	able := make([]*ConnectorInstance, 0, len(tagged))
	for _, inst := range tagged {
		if slices.Contains(inst.Operations, operation) {
			able = append(able, inst)
		}
	}
	if len(able) == 0 {
		return nil, fmt.Errorf("%w: none of the connectors tagged %s announces %q: %s",
			ErrNoMatchingInstance, strings.Join(requiredTags, ", "), operation, names(tagged))
	}
	for _, inst := range able {
		if inst.IsOnlineAt(now) {
			return inst, nil
		}
	}
	return nil, fmt.Errorf("%w: the connectors that fit are silent: %s", ErrNoMatchingInstance, names(able))
}

func names(instances []*ConnectorInstance) string {
	out := make([]string, 0, len(instances))
	for _, inst := range instances {
		out = append(out, inst.InstanceID)
	}
	return strings.Join(out, ", ")
}

func toSet(values []string) map[string]struct{} {
	s := make(map[string]struct{}, len(values))
	for _, v := range values {
		s[v] = struct{}{}
	}
	return s
}

func isSuperset(actual, required map[string]struct{}) bool {
	for k := range required {
		if _, ok := actual[k]; !ok {
			return false
		}
	}
	return true
}
