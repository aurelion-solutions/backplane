// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package config

import "github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"

// Connectors is the bootstrap section for the signed connector protocol
// (internal/integrations/connectors).
//
// SigningKeyB64 is the base64-encoded 32-byte seed of the backplane's
// Ed25519 signing key. Its public half goes into every registration
// string, and connectors run only tasks signed with it. When empty the
// backplane generates an ephemeral key at boot — fine for local dev, but
// every registration string then stops working after a restart. Real
// deployments supply a stable key via the secret manager.
//
// Resolution priority:
//  1. secret "connectors" → JSON {"signing_key_b64"}
//  2. DefaultConnectors()
type Connectors struct {
	SigningKeyB64 string `json:"signing_key_b64"`
}

// DefaultConnectors leaves the key empty (ephemeral dev key at boot).
func DefaultConnectors() Connectors {
	return Connectors{}
}

func loadConnectors(sm secretmanagers.Manager) (Connectors, error) {
	c := DefaultConnectors()
	if err := decodeOptional(sm, "connectors", &c); err != nil {
		return Connectors{}, err
	}
	return c, nil
}
