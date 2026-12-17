// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
)

// fakeSource is an in-memory SourceProvider: ref → fragment body.
type fakeSource struct {
	frags map[string]cartridges.ConfigFragment
}

func (f *fakeSource) List() ([]cartridges.Ref, error) {
	out := make([]cartridges.Ref, 0, len(f.frags))
	for id := range f.frags {
		out = append(out, cartridges.Ref{ID: id})
	}
	return out, nil
}

func (f *fakeSource) Config(ref cartridges.Ref) (cartridges.ConfigFragment, error) {
	if frag, ok := f.frags[ref.ID]; ok {
		return frag, nil
	}
	return cartridges.ConfigFragment{}, nil
}

func TestService_SeedsDefaults(t *testing.T) {
	svc, err := NewService(testRegistry(t), &fakeSource{}, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if d := svc.Duration("session", "idle_timeout"); d != 30*time.Minute {
		t.Fatalf("seeded default = %v, want 30m", d)
	}
}

func TestService_RefreshAppliesFragment(t *testing.T) {
	src := &fakeSource{frags: map[string]cartridges.ConfigFragment{
		"platform": {"session": {"idle_timeout": "45m"}},
	}}
	svc, err := NewService(testRegistry(t), src, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if d := svc.Duration("session", "idle_timeout"); d != 45*time.Minute {
		t.Fatalf("after refresh = %v, want 45m", d)
	}
}

func TestService_RefreshFailClosedKeepsPrevious(t *testing.T) {
	src := &fakeSource{frags: map[string]cartridges.ConfigFragment{
		"platform": {"session": {"idle_timeout": "45m"}},
	}}
	svc, err := NewService(testRegistry(t), src, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	// Introduce a conflicting second cartridge.
	src.frags["other"] = cartridges.ConfigFragment{"session": {"idle_timeout": "1h"}}
	err = svc.Refresh(context.Background())
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("want ErrConflict, got %v", err)
	}
	// Snapshot must still hold the last good value, not roll back to
	// default and not apply the bad config.
	if d := svc.Duration("session", "idle_timeout"); d != 45*time.Minute {
		t.Fatalf("fail-closed snapshot = %v, want last-good 45m", d)
	}
}
