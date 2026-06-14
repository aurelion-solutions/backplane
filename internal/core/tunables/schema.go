// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Kind is the type of a tunable value. The resolver coerces raw YAML
// scalars to the Go type implied by the kind, and the read-only API
// serialises them back deterministically.
type Kind string

const (
	// KindDuration is a Go duration. Cartridge values are strings
	// ("30m", "8h", "30d"); the resolved value is a time.Duration.
	KindDuration Kind = "duration"
	// KindBool is a boolean.
	KindBool Kind = "bool"
	// KindInt is a 64-bit integer; the resolved value is int64.
	KindInt Kind = "int"
	// KindString is a string, optionally constrained to an Enum.
	KindString Kind = "string"
)

// KeySchema describes one tunable key: its kind, its code default (the
// floor the system runs with when zero cartridges contribute), and, for
// KindString, an optional closed set of allowed values.
//
// Default must already be the Go type implied by Kind: time.Duration for
// KindDuration, bool for KindBool, int64 for KindInt, string for
// KindString. NewRegistry validates this at registration so a typo is a
// boot error, not a runtime surprise.
type KeySchema struct {
	Kind    Kind
	Default any
	Enum    []string // KindString only; empty means unconstrained
}

// SectionSchema is one engine's section — the set of keys it owns,
// keyed by key name.
type SectionSchema map[string]KeySchema

// Registry holds every engine-registered section. It is built once at
// boot (each engine calls Register) and then read-only.
type Registry struct {
	sections map[string]SectionSchema
}

// ErrSchema is returned when a section/key schema is itself malformed —
// a registration-time programmer error, distinct from the operator-facing
// resolution errors.
var ErrSchema = errors.New("tunables: invalid schema")

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{sections: map[string]SectionSchema{}}
}

// Register adds one engine's section. The section name must be unique —
// two engines claiming the same section is a boot error (sections are
// owned, not shared). Every key's Default must match its Kind, and any
// KeySchema.Enum is only valid for KindString.
func (r *Registry) Register(section string, schema SectionSchema) error {
	if section == "" {
		return fmt.Errorf("%w: empty section name", ErrSchema)
	}
	if _, dup := r.sections[section]; dup {
		return fmt.Errorf("%w: section %q already registered", ErrSchema, section)
	}
	if len(schema) == 0 {
		return fmt.Errorf("%w: section %q has no keys", ErrSchema, section)
	}
	for key, ks := range schema {
		if err := validateKeySchema(section, key, ks); err != nil {
			return err
		}
	}
	r.sections[section] = schema
	return nil
}

// Sections returns the registered section names, sorted. Used by the
// read-only API and diagnostics.
func (r *Registry) Sections() []string {
	out := make([]string, 0, len(r.sections))
	for name := range r.sections {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func validateKeySchema(section, key string, ks KeySchema) error {
	defaultOK := false
	switch ks.Kind {
	case KindDuration:
		_, defaultOK = ks.Default.(time.Duration)
	case KindBool:
		_, defaultOK = ks.Default.(bool)
	case KindInt:
		_, defaultOK = ks.Default.(int64)
	case KindString:
		s, ok := ks.Default.(string)
		defaultOK = ok
		if ok && len(ks.Enum) > 0 && !contains(ks.Enum, s) {
			return fmt.Errorf("%w: %s.%s default %q is not in enum %v",
				ErrSchema, section, key, s, ks.Enum)
		}
	default:
		return fmt.Errorf("%w: %s.%s unknown kind %q", ErrSchema, section, key, ks.Kind)
	}
	if ks.Kind != KindString && len(ks.Enum) > 0 {
		return fmt.Errorf("%w: %s.%s enum only valid for string kind", ErrSchema, section, key)
	}
	if !defaultOK {
		return fmt.Errorf("%w: %s.%s default %v (%T) does not match kind %q",
			ErrSchema, section, key, ks.Default, ks.Default, ks.Kind)
	}
	return nil
}

func contains(set []string, v string) bool {
	for _, s := range set {
		if s == v {
			return true
		}
	}
	return false
}
