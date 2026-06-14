// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Resolution errors. These are operator-facing — a bad cartridge config
// surfaces one of these at sync, loudly, naming the offending cartridge.
var (
	// ErrUnknownSection means a cartridge fragment declares a section no
	// engine has registered.
	ErrUnknownSection = errors.New("tunables: unknown config section")
	// ErrUnknownKey means a fragment sets a key the section's schema does
	// not define.
	ErrUnknownKey = errors.New("tunables: unknown config key")
	// ErrTypeMismatch means a fragment value cannot be coerced to the
	// key's kind ("idle_timeout: banana").
	ErrTypeMismatch = errors.New("tunables: config type mismatch")
	// ErrConflict means two cartridges set the same key to different
	// values. Fail-closed — no last-writer-wins.
	ErrConflict = errors.New("tunables: conflicting config")
)

// Fragment is one cartridge's contribution: its ref (for provenance and
// conflict messages) and its raw section → key → value body.
type Fragment struct {
	Ref  string
	Body map[string]map[string]any
}

// Resolve layers cartridge fragments over the registry's code defaults
// and returns the provenance-bearing effective config.
//
// Precedence (ADR-011): code default is the floor; a cartridge value
// overriding the default is normal; two cartridges agreeing on a value is
// idempotent; two cartridges disagreeing is ErrConflict. Fragments are
// applied in deterministic ref order so the "first" cartridge in a
// conflict is stable and the error message reproducible.
func Resolve(reg *Registry, frags []Fragment) (Effective, error) {
	eff := Effective{}
	for section, schema := range reg.sections {
		keys := map[string]Value{}
		for key, ks := range schema {
			keys[key] = Value{Value: ks.Default, Source: SourceDefault}
		}
		eff[section] = keys
	}

	ordered := append([]Fragment(nil), frags...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Ref < ordered[j].Ref })

	for _, f := range ordered {
		for section, kv := range f.Body {
			schema, ok := reg.sections[section]
			if !ok {
				return nil, fmt.Errorf("%w: cartridge %q declares section %q",
					ErrUnknownSection, f.Ref, section)
			}
			for key, raw := range kv {
				ks, ok := schema[key]
				if !ok {
					return nil, fmt.Errorf("%w: cartridge %q sets %s.%s",
						ErrUnknownKey, f.Ref, section, key)
				}
				val, err := coerce(ks, raw)
				if err != nil {
					return nil, fmt.Errorf("%w: cartridge %q %s.%s: %v",
						ErrTypeMismatch, f.Ref, section, key, err)
				}
				cur := eff[section][key]
				if cur.Source != SourceDefault {
					// Already set by an earlier cartridge.
					if cur.Value != val {
						return nil, fmt.Errorf("%w: %s.%s = %v from %q but %v from cartridge %q",
							ErrConflict, section, key,
							format(cur.Value), strings.TrimPrefix(cur.Source, sourcePrefix),
							format(val), f.Ref)
					}
					continue // idempotent, same value
				}
				eff[section][key] = Value{Value: val, Source: cartridgeSource(f.Ref)}
			}
		}
	}
	return eff, nil
}

// coerce converts a raw YAML value to the Go type the key's kind implies.
func coerce(ks KeySchema, raw any) (any, error) {
	switch ks.Kind {
	case KindDuration:
		switch v := raw.(type) {
		case time.Duration:
			return v, nil
		case string:
			d, err := parseDuration(v)
			if err != nil {
				return nil, fmt.Errorf("not a duration: %q", v)
			}
			return d, nil
		default:
			return nil, fmt.Errorf("want duration string, got %T", raw)
		}
	case KindBool:
		b, ok := raw.(bool)
		if !ok {
			return nil, fmt.Errorf("want bool, got %T", raw)
		}
		return b, nil
	case KindInt:
		switch v := raw.(type) {
		case int64:
			return v, nil
		case int:
			return int64(v), nil
		case float64:
			if v != float64(int64(v)) {
				return nil, fmt.Errorf("want integer, got fractional %v", v)
			}
			return int64(v), nil
		default:
			return nil, fmt.Errorf("want int, got %T", raw)
		}
	case KindString:
		s, ok := raw.(string)
		if !ok {
			return nil, fmt.Errorf("want string, got %T", raw)
		}
		if len(ks.Enum) > 0 && !contains(ks.Enum, s) {
			return nil, fmt.Errorf("%q not in %v", s, ks.Enum)
		}
		return s, nil
	default:
		return nil, fmt.Errorf("unsupported kind %q", ks.Kind)
	}
}

// parseDuration extends time.ParseDuration with a whole-day "d" suffix
// ("30d"), which operators expect for remember-me / absolute timeouts and
// the stdlib (max unit: hour) rejects. Mixed forms ("1d12h") fall through
// to the stdlib, which rejects them — keep cartridge durations simple.
func parseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if n, ok := strings.CutSuffix(s, "d"); ok {
		if days, err := strconv.Atoi(n); err == nil {
			return time.Duration(days) * 24 * time.Hour, nil
		}
	}
	return time.ParseDuration(s)
}

// format renders a resolved value for an error/diagnostic message —
// durations as their string form, everything else via %v.
func format(v any) string {
	if d, ok := v.(time.Duration); ok {
		return d.String()
	}
	return fmt.Sprintf("%v", v)
}
