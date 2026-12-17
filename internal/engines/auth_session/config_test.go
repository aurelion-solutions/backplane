// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import (
	"context"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/aurelion-solutions/backplane/internal/core/tunables"
)

// memSource is a minimal in-memory tunables.SourceProvider.
type memSource struct {
	frags map[string]cartridges.ConfigFragment
}

func (m *memSource) List() ([]cartridges.Ref, error) {
	out := make([]cartridges.Ref, 0, len(m.frags))
	for id := range m.frags {
		out = append(out, cartridges.Ref{ID: id})
	}
	return out, nil
}

func (m *memSource) Config(ref cartridges.Ref) (cartridges.ConfigFragment, error) {
	if f, ok := m.frags[ref.ID]; ok {
		return f, nil
	}
	return cartridges.ConfigFragment{}, nil
}

func newService(t *testing.T, src tunables.SourceProvider) *tunables.Service {
	t.Helper()
	reg := tunables.NewRegistry()
	if err := Register(reg); err != nil {
		t.Fatalf("register session schema: %v", err)
	}
	svc, err := tunables.NewService(reg, src, nil)
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return svc
}

func TestLoad_Defaults(t *testing.T) {
	svc := newService(t, &memSource{})
	cfg := Load(svc)
	if cfg.IdleTimeout != 30*time.Minute {
		t.Fatalf("idle = %v, want 30m", cfg.IdleTimeout)
	}
	if cfg.AbsoluteTimeout != 8*time.Hour {
		t.Fatalf("absolute = %v, want 8h", cfg.AbsoluteTimeout)
	}
	if !cfg.RememberMe {
		t.Fatalf("remember_me default should be true")
	}
	if cfg.RememberMeTimeout != 30*24*time.Hour {
		t.Fatalf("remember_me_timeout = %v, want 720h", cfg.RememberMeTimeout)
	}
	if cfg.Binding != BindingCookie {
		t.Fatalf("binding = %q, want cookie", cfg.Binding)
	}
}

func TestLoad_CartridgeOverride(t *testing.T) {
	src := &memSource{frags: map[string]cartridges.ConfigFragment{
		"platform": {"session": {
			"idle_timeout": "15m",
			"binding":      "device",
			"remember_me":  false,
		}},
	}}
	svc := newService(t, src)
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	cfg := Load(svc)
	if cfg.IdleTimeout != 15*time.Minute {
		t.Fatalf("idle = %v, want 15m", cfg.IdleTimeout)
	}
	if cfg.Binding != BindingDevice {
		t.Fatalf("binding = %q, want device", cfg.Binding)
	}
	if cfg.RememberMe {
		t.Fatalf("remember_me should be overridden to false")
	}
	// untouched key keeps its default
	if cfg.AbsoluteTimeout != 8*time.Hour {
		t.Fatalf("absolute = %v, want 8h default", cfg.AbsoluteTimeout)
	}
}
