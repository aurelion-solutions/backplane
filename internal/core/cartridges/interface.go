// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"path"
)

// ErrNotFound is returned when the requested cartridge id is unknown
// to the provider.
var ErrNotFound = errors.New("cartridges: not found")

// ErrInvalidManifest is returned when a .meta.json sidecar fails to
// parse or violates the manifest contract.
var ErrInvalidManifest = errors.New("cartridges: invalid manifest")

// ErrInvalidLayout is returned when a folder under the cartridges root is
// not where a cartridge may be, or two cartridges come out with one id.
var ErrInvalidLayout = errors.New("cartridges: invalid layout")

// ErrInvalidConfig is returned when a cartridge's config.yaml is present
// but cannot be parsed into a ConfigFragment.
var ErrInvalidConfig = errors.New("cartridges: invalid config.yaml")

// ConfigFragment is a cartridge's raw tunable-config contribution: the
// parsed body of its config.yaml, keyed section → key → raw value.
//
// It is deliberately untyped — the cartridges layer parses YAML but does
// not interpret it. The tunables resolver (internal/core/tunables) owns
// schema, defaults, coercion, and provenance. An absent config.yaml
// yields an empty (non-nil) fragment.
type ConfigFragment map[string]map[string]any

// Kind is the shelf a cartridge stands on: what it is about.
type Kind string

// The shelves.
const (
	// KindPlatform is what the backplane itself lives by.
	KindPlatform Kind = "platform"
	// KindProduct is what one product needs: its sign-in, roles, workflows.
	KindProduct Kind = "products"
	// KindApp is one application of a customer's: how its accounts are made,
	// how people sign in to it.
	KindApp Kind = "apps"
	// KindChecks are policies that look for something wrong.
	KindChecks Kind = "checks"
	// KindFramework maps what checks find onto the controls of a standard.
	KindFramework Kind = "frameworks"
)

// Ref names a cartridge.
//
// ID is where it stands, joined by dots: `platform`, `checks.identity`,
// and with the customer in front for one made for a customer alone:
// `acme.checks.identity`. It is all a Provider needs to find a cartridge;
// List fills in the rest.
//
// Version is opaque to backplane. Filesystem provider leaves it empty;
// providers that have versioning (git ref, OCI tag) populate it.
type Ref struct {
	ID       string `json:"id"`
	Customer string `json:"customer,omitempty"`
	Kind     Kind   `json:"kind,omitempty"`
	Name     string `json:"name,omitempty"`
	Version  string `json:"version,omitempty"`
}

// Path is the folder of the cartridge under the cartridges root, with
// slashes: `shared/checks/identity`, `clients/acme/checks/identity`.
func (r Ref) Path() string {
	dir := path.Join(sharedDir, string(r.Kind))
	if r.Customer != "" {
		dir = path.Join(clientsDir, r.Customer, string(r.Kind))
	}
	if r.Kind == KindPlatform {
		return dir
	}
	return path.Join(dir, r.Name)
}

// Provider is the source-agnostic cartridge access contract.
//
// Implementations enumerate cartridges they can serve and materialize
// each one onto a local directory path. Returning a local path is
// intentional — every downstream consumer (workflow loader, OPA
// sidecar) wants files on disk, so providers that fetch from elsewhere
// (git, OCI, zip) extract into a cached directory and return its root.
type Provider interface {
	// List returns refs for every cartridge this provider can serve: the
	// shared ones first, then each customer's, so that where one may stand
	// in for another the customer's comes last.
	//
	// Returns ErrInvalidLayout when a folder is where no cartridge may be.
	List() ([]Ref, error)

	// Materialize returns the local directory root that holds the
	// cartridge's files.
	//
	// Returns ErrNotFound if ref.ID is unknown.
	Materialize(ref Ref) (string, error)

	// Policies returns rule_id → manifest for every policy in the
	// cartridge. Subdirectories under policies/ are recursed.
	//
	// Returns ErrNotFound if ref.ID is unknown.
	Policies(ref Ref) (map[string]Manifest, error)

	// Workflows returns the list of workflow file paths under
	// the cartridge's workflows/ directory.
	//
	// The returned paths are absolute on disk. Returns an empty slice
	// when the cartridge has no workflows/ directory.
	Workflows(ref Ref) ([]string, error)

	// App returns how the accounts of the cartridge's application are made,
	// from its three YAML files (manifest, account, descriptor), or nil when
	// it has none of them.
	//
	// Returns ErrNotFound if ref.ID is unknown, ErrInvalidApp when the
	// files are there but do not hold together.
	App(ref Ref) (*AppCartridge, error)

	// Config returns the cartridge's tunable-config fragment — the
	// parsed body of its root config.yaml. Returns an empty (non-nil)
	// fragment when the cartridge has no config.yaml.
	//
	// Returns ErrNotFound if ref.ID is unknown, ErrInvalidConfig when
	// config.yaml is present but unparseable.
	Config(ref Ref) (ConfigFragment, error)

	// Clients returns client_id → manifest for every client.yaml and
	// *.client.yaml of the cartridge — OAuth clients registered as
	// config-as-code. Returns an empty map when it has none.
	//
	// Returns ErrNotFound if ref.ID is unknown, ErrInvalidClient when such
	// a file is unparseable / missing client_id.
	Clients(ref Ref) (map[string]ClientManifest, error)
}
