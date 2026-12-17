// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// clientFile is the file of a cartridge's OAuth client. One with several
// has <name>.client.yaml for each of the others.
const clientFile = "client.yaml"

// ErrInvalidClient is returned when a client's file is present but
// cannot be parsed or is missing its client_id.
var ErrInvalidClient = errors.New("cartridges: invalid client")

// ClientManifest mirrors one client.yaml — an OAuth client registered
// as config-as-code. SecretRef names a secret-manager key for a
// confidential client's secret; the secret itself never lives in git. Public
// clients (PKCE) carry no secret and need no ref.
type ClientManifest struct {
	ClientID     string   `yaml:"client_id"     json:"client_id"`
	Name         string   `yaml:"name"          json:"name"`
	Type         string   `yaml:"type"          json:"type"`
	GrantTypes   []string `yaml:"grant_types"   json:"grant_types"`
	Scopes       []string `yaml:"scopes"        json:"scopes"`
	RedirectURIs []string `yaml:"redirect_uris" json:"redirect_uris,omitempty"`
	SecretRef    string   `yaml:"secret_ref"    json:"secret_ref,omitempty"`
	// Roles are what a person may be in this product. A client that
	// declares any lets in only people given one of them.
	Roles []string `yaml:"roles" json:"roles,omitempty"`
}

// Clients implements Provider.
func (p *FilesystemProvider) Clients(ref Ref) (map[string]ClientManifest, error) {
	dir, err := p.Materialize(ref)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cartridges: read %q: %w", dir, err)
	}
	out := map[string]ClientManifest{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || (name != clientFile && !strings.HasSuffix(name, "."+clientFile)) {
			continue
		}
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("cartridges: read %q: %w", path, err)
		}
		var m ClientManifest
		if err := yaml.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrInvalidClient, path, err)
		}
		if m.ClientID == "" {
			return nil, fmt.Errorf("%w: %s: missing client_id", ErrInvalidClient, path)
		}
		if existing, dup := out[m.ClientID]; dup {
			return nil, fmt.Errorf("%w: duplicate client_id %q (in %s and %s)",
				ErrInvalidClient, m.ClientID, existing.Name, m.Name)
		}
		out[m.ClientID] = m
	}
	return out, nil
}
