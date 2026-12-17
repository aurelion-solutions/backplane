// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package itsm

import (
	"fmt"
	"maps"
	"slices"
)

// Config is the settings of every backend; the one in use reads its own.
type Config struct {
	Jira       JiraConfig
	ServiceNow ServiceNowConfig
	BMC        BMCConfig
}

// Constructor builds a System from its settings.
type Constructor func(Config) (System, error)

// Factory is a registry of named Constructors, filled at start-up.
type Factory struct{ ctors map[string]Constructor }

// NewFactory returns a Factory of every backend there is.
func NewFactory() *Factory {
	return &Factory{ctors: map[string]Constructor{
		"jira":       func(c Config) (System, error) { return NewJira(c.Jira) },
		"servicenow": func(c Config) (System, error) { return NewServiceNow(c.ServiceNow) },
		"bmc":        func(c Config) (System, error) { return NewBMC(c.BMC) },
	}}
}

// Get builds the named backend.
func (f *Factory) Get(name string, cfg Config) (System, error) {
	ctor, ok := f.ctors[name]
	if !ok {
		return nil, fmt.Errorf("itsm: backend %q is not registered (known: %v)", name, slices.Sorted(maps.Keys(f.ctors)))
	}
	return ctor(cfg)
}

// filled names the first of these settings that is empty.
func filled(backend string, settings ...[2]string) error {
	for _, s := range settings {
		if s[1] == "" {
			return fmt.Errorf("itsm: %s needs %s", backend, s[0])
		}
	}
	return nil
}
