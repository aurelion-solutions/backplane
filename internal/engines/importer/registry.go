// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package importer

// Registry resolves a provider by its URL slug. Built at the composition root
// from the concrete providers it wires — the engine itself imports none.
type Registry struct {
	providers map[string]Provider
}

// NewRegistry indexes the given providers by Name(). A later provider with a
// duplicate name overwrites an earlier one.
func NewRegistry(providers ...Provider) *Registry {
	m := make(map[string]Provider, len(providers))
	for _, p := range providers {
		m[p.Name()] = p
	}
	return &Registry{providers: m}
}

// Get returns the provider registered under name, or ok=false.
func (r *Registry) Get(name string) (Provider, bool) {
	p, ok := r.providers[name]
	return p, ok
}
