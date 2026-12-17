// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	reg := NewRegistry()
	if err := reg.Register("session", SectionSchema{
		"idle_timeout": {Kind: KindDuration, Default: 30 * time.Minute},
		"remember_me":  {Kind: KindBool, Default: false},
		"max_sessions": {Kind: KindInt, Default: int64(5)},
		"binding":      {Kind: KindString, Default: "cookie", Enum: []string{"cookie", "device", "off"}},
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	return reg
}

func frag(ref string, body map[string]map[string]any) Fragment {
	return Fragment{Ref: ref, Body: body}
}

func TestResolve_DefaultsOnly(t *testing.T) {
	eff, err := Resolve(testRegistry(t), nil)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	d, ok := eff.Duration("session", "idle_timeout")
	if !ok || d != 30*time.Minute {
		t.Fatalf("idle_timeout = %v ok=%v, want 30m", d, ok)
	}
	v, _ := eff.lookup("session", "idle_timeout")
	if v.Source != SourceDefault {
		t.Fatalf("source = %q, want %q", v.Source, SourceDefault)
	}
}

func TestResolve_OverrideDefault(t *testing.T) {
	eff, err := Resolve(testRegistry(t), []Fragment{
		frag("platform", map[string]map[string]any{
			"session": {"idle_timeout": "45m", "remember_me": true},
		}),
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	d, _ := eff.Duration("session", "idle_timeout")
	if d != 45*time.Minute {
		t.Fatalf("idle_timeout = %v, want 45m", d)
	}
	v, _ := eff.lookup("session", "idle_timeout")
	if v.Source != "cartridge:platform" {
		t.Fatalf("source = %q, want cartridge:platform", v.Source)
	}
	// untouched key keeps its default + default provenance
	if rm, _ := eff.Bool("session", "remember_me"); !rm {
		t.Fatalf("remember_me should be true")
	}
	if ms, _ := eff.Int("session", "max_sessions"); ms != 5 {
		t.Fatalf("max_sessions = %d, want 5 (default)", ms)
	}
}

func TestResolve_TwoCartridgesSameValueIdempotent(t *testing.T) {
	_, err := Resolve(testRegistry(t), []Fragment{
		frag("alpha", map[string]map[string]any{"session": {"idle_timeout": "1h"}}),
		frag("beta", map[string]map[string]any{"session": {"idle_timeout": "1h"}}),
	})
	if err != nil {
		t.Fatalf("same value should be idempotent, got: %v", err)
	}
}

func TestResolve_ConflictFailsClosed(t *testing.T) {
	_, err := Resolve(testRegistry(t), []Fragment{
		frag("beta", map[string]map[string]any{"session": {"idle_timeout": "1h"}}),
		frag("alpha", map[string]map[string]any{"session": {"idle_timeout": "30m"}}),
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
	msg := err.Error()
	// names both cartridges, the key, and both values
	for _, want := range []string{"alpha", "beta", "idle_timeout", "30m", "1h"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("conflict message %q missing %q", msg, want)
		}
	}
}

func TestResolve_UnknownSection(t *testing.T) {
	_, err := Resolve(testRegistry(t), []Fragment{
		frag("x", map[string]map[string]any{"ghost": {"k": "v"}}),
	})
	if !errors.Is(err, ErrUnknownSection) {
		t.Fatalf("want ErrUnknownSection, got %v", err)
	}
}

func TestResolve_UnknownKey(t *testing.T) {
	_, err := Resolve(testRegistry(t), []Fragment{
		frag("x", map[string]map[string]any{"session": {"nope": "1h"}}),
	})
	if !errors.Is(err, ErrUnknownKey) {
		t.Fatalf("want ErrUnknownKey, got %v", err)
	}
}

func TestResolve_TypeMismatch(t *testing.T) {
	_, err := Resolve(testRegistry(t), []Fragment{
		frag("x", map[string]map[string]any{"session": {"idle_timeout": "banana"}}),
	})
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("want ErrTypeMismatch, got %v", err)
	}
}

func TestResolve_EnumViolation(t *testing.T) {
	_, err := Resolve(testRegistry(t), []Fragment{
		frag("x", map[string]map[string]any{"session": {"binding": "telepathy"}}),
	})
	if !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("want ErrTypeMismatch for bad enum, got %v", err)
	}
}

func TestParseDuration_Days(t *testing.T) {
	d, err := parseDuration("30d")
	if err != nil || d != 30*24*time.Hour {
		t.Fatalf("30d = %v err=%v, want 720h", d, err)
	}
	if _, err := parseDuration("8h"); err != nil {
		t.Fatalf("8h should parse: %v", err)
	}
}

func TestResolve_IntCoercionFromYAML(t *testing.T) {
	// YAML integers arrive as int; float whole numbers must also coerce.
	eff, err := Resolve(testRegistry(t), []Fragment{
		frag("x", map[string]map[string]any{"session": {"max_sessions": 10}}),
	})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if n, _ := eff.Int("session", "max_sessions"); n != 10 {
		t.Fatalf("max_sessions = %d, want 10", n)
	}
}

func TestRegistry_RejectsBadDefault(t *testing.T) {
	reg := NewRegistry()
	err := reg.Register("bad", SectionSchema{
		"x": {Kind: KindDuration, Default: "not-a-duration"},
	})
	if !errors.Is(err, ErrSchema) {
		t.Fatalf("want ErrSchema, got %v", err)
	}
}

func TestRegistry_RejectsDuplicateSection(t *testing.T) {
	reg := testRegistry(t)
	err := reg.Register("session", SectionSchema{"k": {Kind: KindBool, Default: false}})
	if !errors.Is(err, ErrSchema) {
		t.Fatalf("want ErrSchema on duplicate section, got %v", err)
	}
}
