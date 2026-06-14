// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package keycloak

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aurelion-solutions/backplane/internal/engines/importer"
)

// Provider decodes a Keycloak realm export.
type Provider struct{}

// New returns the Keycloak importer provider.
func New() Provider { return Provider{} }

// Name is the URL slug: POST /import/keycloak.
func (Provider) Name() string { return "keycloak" }

// Parse decodes a `realm-export.json` body into the neutral Payload. Unknown
// fields are ignored. Empty-username users are emitted as-is — the engine
// trims and skips them.
func (Provider) Parse(raw []byte) (*importer.Payload, error) {
	var export realmExport
	if err := json.Unmarshal(raw, &export); err != nil {
		return nil, fmt.Errorf("decode realm export: %w", err)
	}
	p := &importer.Payload{
		Group:       export.Realm,
		GroupsFound: len(export.Groups),
	}
	for _, u := range export.Users {
		p.Users = append(p.Users, importer.ImportUser{
			Username:     u.Username,
			Email:        u.Email,
			DisplayName:  displayName(u),
			PasswordHash: passwordHashFor(u),
			Enabled:      u.Enabled,
		})
	}
	for _, c := range export.Clients {
		p.Clients = append(p.Clients, importer.ImportClient{
			ClientID:     c.ClientID,
			Name:         clientName(c),
			Public:       c.PublicClient,
			Secret:       c.Secret,
			GrantTypes:   grantsFor(c),
			Scopes:       scopesFor(c),
			RedirectURIs: c.RedirectURIs,
		})
	}
	return p, nil
}

// realmExport is the subset of a Keycloak `realm-export.json` this provider
// reads.
type realmExport struct {
	Realm   string     `json:"realm"`
	Users   []kcUser   `json:"users"`
	Clients []kcClient `json:"clients"`
	Groups  []kcGroup  `json:"groups"`
}

// kcUser is a Keycloak user record.
type kcUser struct {
	Username    string         `json:"username"`
	Email       string         `json:"email"`
	FirstName   string         `json:"firstName"`
	LastName    string         `json:"lastName"`
	Enabled     bool           `json:"enabled"`
	Credentials []kcCredential `json:"credentials"`
}

// kcCredential is one of a user's credentials. For a password,
// SecretData / CredentialData are themselves JSON strings (Keycloak nests
// them): SecretData = {"value","salt"} (base64), CredentialData =
// {"hashIterations","algorithm"}.
type kcCredential struct {
	Type           string `json:"type"`
	SecretData     string `json:"secretData"`
	CredentialData string `json:"credentialData"`
}

// kcClient is a Keycloak client. Glyph supports the authorization_code and
// client_credentials grants, mapped from Keycloak's flow flags.
type kcClient struct {
	ClientID               string   `json:"clientId"`
	Name                   string   `json:"name"`
	PublicClient           bool     `json:"publicClient"`
	Secret                 string   `json:"secret"`
	RedirectURIs           []string `json:"redirectUris"`
	StandardFlowEnabled    bool     `json:"standardFlowEnabled"`
	ServiceAccountsEnabled bool     `json:"serviceAccountsEnabled"`
	DefaultClientScopes    []string `json:"defaultClientScopes"`
}

// kcGroup is counted but not imported (no auth-group model yet).
type kcGroup struct {
	Name string `json:"name"`
}

// displayName joins first + last; falls back to the username when both are
// empty.
func displayName(u kcUser) string {
	name := strings.TrimSpace(strings.TrimSpace(u.FirstName) + " " + strings.TrimSpace(u.LastName))
	if name == "" {
		return u.Username
	}
	return name
}

// passwordHashFor extracts a migratable PBKDF2 password from a Keycloak user's
// credentials and encodes it as Glyph's portable hash string, reusing
// Keycloak's own base64 salt + value. Returns "" when there is no usable
// password credential. The secret never leaves the hash — only the derived
// value is kept, exactly as Keycloak stored it.
func passwordHashFor(u kcUser) string {
	for _, c := range u.Credentials {
		if c.Type != "password" {
			continue
		}
		var sd struct {
			Value string `json:"value"`
			Salt  string `json:"salt"`
		}
		var cd struct {
			HashIterations int    `json:"hashIterations"`
			Algorithm      string `json:"algorithm"`
		}
		if json.Unmarshal([]byte(c.SecretData), &sd) != nil ||
			json.Unmarshal([]byte(c.CredentialData), &cd) != nil {
			continue
		}
		if sd.Value == "" || sd.Salt == "" || cd.HashIterations <= 0 {
			continue
		}
		algo := cd.Algorithm
		if algo == "" {
			algo = "pbkdf2"
		}
		return fmt.Sprintf("%s$%d$%s$%s", algo, cd.HashIterations, sd.Salt, sd.Value)
	}
	return ""
}
