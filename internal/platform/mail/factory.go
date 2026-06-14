// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mail

import (
	"fmt"
	"sort"
	"sync"
)

// Constructor builds a Sender from a profile's Config. Provider
// registrations supply one of these.
type Constructor func(Config) (Sender, error)

// Factory is a registry of named Sender constructors. Backends register
// their implementation once at composition time; the runtime resolves one
// by name and constructs it with the active profile's Config (mirrors
// platform/llm's Factory.Get(name, Config)).
//
// Safe for concurrent use.
type Factory struct {
	mu    sync.RWMutex
	ctors map[string]Constructor
}

// NewFactory returns an empty Factory.
func NewFactory() *Factory {
	return &Factory{ctors: make(map[string]Constructor)}
}

// Register stores ctor under name. Overwrites any prior registration.
func (f *Factory) Register(name string, ctor Constructor) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ctors[name] = ctor
}

// Get constructs a fresh Sender for the named backend from cfg.
func (f *Factory) Get(name string, cfg Config) (Sender, error) {
	f.mu.RLock()
	ctor, ok := f.ctors[name]
	f.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("mail: provider %q is not registered (known: %v)", name, f.Names())
	}
	return ctor(cfg)
}

// Names returns the registered provider names in sorted order.
func (f *Factory) Names() []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]string, 0, len(f.ctors))
	for k := range f.ctors {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
