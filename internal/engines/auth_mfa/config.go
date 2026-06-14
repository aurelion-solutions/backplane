// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_mfa

import "github.com/aurelion-solutions/backplane/internal/core/tunables"

// Section is the tunable-config section this engine owns (ADR-011).
const Section = "mfa"

// Config keys.
const (
	// KeyRequired — when true, the org expects every human to use a second
	// factor. The engine vendors the knob; org-wide enforcement of
	// *un-enrolled* users (force-enrol at login) is a later cut. A user who
	// HAS an active factor is always challenged regardless of this flag.
	KeyRequired = "required"
)

// Schema returns the "mfa" section schema with its code defaults.
func Schema() tunables.SectionSchema {
	return tunables.SectionSchema{
		KeyRequired: {Kind: tunables.KindBool, Default: false},
	}
}

// Register adds the mfa schema to a tunables registry. Call once at boot,
// before constructing the tunables.Service.
func Register(reg *tunables.Registry) error {
	return reg.Register(Section, Schema())
}

// Config is the typed, resolved mfa configuration.
type Config struct {
	Required bool
}

// Load reads the current mfa config from the tunables service.
func Load(svc *tunables.Service) Config {
	return Config{Required: svc.Bool(Section, KeyRequired)}
}
