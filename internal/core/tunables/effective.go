// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import "time"

// Source labels where an effective value came from.
const (
	// SourceDefault marks a value that comes from the code default —
	// no cartridge contributed it.
	SourceDefault = "default"
	// sourcePrefix is prepended to a cartridge ref to form a value's
	// source ("cartridge:platform").
	sourcePrefix = "cartridge:"
)

// cartridgeSource formats a cartridge ref as a provenance source.
func cartridgeSource(ref string) string { return sourcePrefix + ref }

// Value is one resolved tunable: the typed value plus its provenance.
// Value is always the Go type implied by the key's Kind (time.Duration,
// bool, int64, string).
type Value struct {
	Value  any
	Source string
}

// Effective is the fully resolved config: section → key → Value. It is
// immutable once built by Resolve — the Service swaps whole snapshots
// rather than mutating in place, so readers holding a reference are safe.
type Effective map[string]map[string]Value

// lookup returns the raw Value for a section/key.
func (e Effective) lookup(section, key string) (Value, bool) {
	keys, ok := e[section]
	if !ok {
		return Value{}, false
	}
	v, ok := keys[key]
	return v, ok
}

// Duration returns the duration at section/key. The bool is false when
// the key is unknown or not a duration.
func (e Effective) Duration(section, key string) (time.Duration, bool) {
	v, ok := e.lookup(section, key)
	if !ok {
		return 0, false
	}
	d, ok := v.Value.(time.Duration)
	return d, ok
}

// Bool returns the bool at section/key.
func (e Effective) Bool(section, key string) (bool, bool) {
	v, ok := e.lookup(section, key)
	if !ok {
		return false, false
	}
	b, ok := v.Value.(bool)
	return b, ok
}

// Int returns the int64 at section/key.
func (e Effective) Int(section, key string) (int64, bool) {
	v, ok := e.lookup(section, key)
	if !ok {
		return 0, false
	}
	n, ok := v.Value.(int64)
	return n, ok
}

// String returns the string at section/key.
func (e Effective) String(section, key string) (string, bool) {
	v, ok := e.lookup(section, key)
	if !ok {
		return "", false
	}
	s, ok := v.Value.(string)
	return s, ok
}
