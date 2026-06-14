// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package keycloak

import "strings"

// grantsFor maps Keycloak flow flags to Glyph's supported grants. A client
// with neither flag yields no grants — the engine skips it.
func grantsFor(c kcClient) []string {
	var g []string
	if c.StandardFlowEnabled {
		g = append(g, "authorization_code")
	}
	if c.ServiceAccountsEnabled {
		g = append(g, "client_credentials")
	}
	return g
}

// scopesFor takes Keycloak's default client scopes, or a sensible default for
// an interactive client when none are declared.
func scopesFor(c kcClient) []string {
	if len(c.DefaultClientScopes) > 0 {
		return c.DefaultClientScopes
	}
	if c.StandardFlowEnabled {
		return []string{"openid", "profile", "email"}
	}
	return nil
}

// clientName falls back to the client ID when Keycloak carries no name.
func clientName(c kcClient) string {
	if n := strings.TrimSpace(c.Name); n != "" {
		return n
	}
	return c.ClientID
}
