// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// clientsSubdir is the conventional layout for OAuth client declarations: a
// bundle's clients/ directory holds one YAML file per client.
const clientsSubdir = "clients"

// ErrInvalidClient is returned when a clients/*.yaml file is present but
// cannot be parsed or is missing its client_id.
var ErrInvalidClient = errors.New("cartridges: invalid client")

// ClientManifest mirrors one clients/<id>.yaml — an OAuth client registered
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
}

// Clients implements Provider. Returns client_id → manifest for every
// clients/*.yaml in the bundle, or an empty map when there is no clients/
// directory.
func (p *FilesystemProvider) Clients(ref Ref) (map[string]ClientManifest, error) {
	root, err := p.Materialize(ref)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, clientsSubdir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]ClientManifest{}, nil
		}
		return nil, fmt.Errorf("cartridges: read %q: %w", dir, err)
	}
	out := map[string]ClientManifest{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if ext := strings.ToLower(filepath.Ext(name)); ext != ".yaml" && ext != ".yml" {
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
