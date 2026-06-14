// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import (
	"time"

	"github.com/aurelion-solutions/backplane/internal/core/tunables"
)

// Section is the tunable-config section this engine owns.
const Section = "session"

// Config keys. Exported so the login flow and the read-only console refer
// to the same identifiers as the schema.
const (
	KeyIdleTimeout       = "idle_timeout"
	KeyAbsoluteTimeout   = "absolute_timeout"
	KeyRememberMe        = "remember_me"
	KeyRememberMeTimeout = "remember_me_timeout"
	KeyBinding           = "binding"
)

// Binding modes. The engine vendors all of them; the active one is a
// config choice (ADR-011), not a code change.
const (
	BindingCookie       = "cookie"        // session keyed to a browser cookie only
	BindingDevice       = "device"        // bound to a device fingerprint
	BindingTokenBinding = "token_binding" // bound to a TLS token-binding id
	BindingOff          = "off"           // no binding (test / legacy)
)

// Schema returns the "session" section schema with its code defaults —
// the floor the platform runs with when no cartridge contributes.
func Schema() tunables.SectionSchema {
	return tunables.SectionSchema{
		KeyIdleTimeout:       {Kind: tunables.KindDuration, Default: 30 * time.Minute},
		KeyAbsoluteTimeout:   {Kind: tunables.KindDuration, Default: 8 * time.Hour},
		KeyRememberMe:        {Kind: tunables.KindBool, Default: true},
		KeyRememberMeTimeout: {Kind: tunables.KindDuration, Default: 30 * 24 * time.Hour},
		KeyBinding: {
			Kind:    tunables.KindString,
			Default: BindingCookie,
			Enum:    []string{BindingCookie, BindingDevice, BindingTokenBinding, BindingOff},
		},
	}
}

// Register adds the session schema to a tunables registry. Call once at
// boot, before constructing the tunables.Service.
func Register(reg *tunables.Registry) error {
	return reg.Register(Section, Schema())
}

// Config is the typed, resolved session configuration.
type Config struct {
	IdleTimeout       time.Duration
	AbsoluteTimeout   time.Duration
	RememberMe        bool
	RememberMeTimeout time.Duration
	Binding           string
}

// Load reads the current session config from the tunables service. It
// always returns a fully-populated Config — defaults guarantee every key
// is present, so there is no partial state to handle.
func Load(svc *tunables.Service) Config {
	return Config{
		IdleTimeout:       svc.Duration(Section, KeyIdleTimeout),
		AbsoluteTimeout:   svc.Duration(Section, KeyAbsoluteTimeout),
		RememberMe:        svc.Bool(Section, KeyRememberMe),
		RememberMeTimeout: svc.Duration(Section, KeyRememberMeTimeout),
		Binding:           svc.String(Section, KeyBinding),
	}
}
