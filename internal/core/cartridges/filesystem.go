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
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// workflowsSubdir + policiesSubdir are the conventional layout inside a
// cartridge directory.
const (
	workflowsSubdir = "workflows"
	policiesSubdir  = "policies"
	configFile      = "config.yaml"
)

// The two folders of the root: what goes to every customer, and what is
// made for one.
const (
	sharedDir  = "shared"
	clientsDir = "clients"
)

// shelves are the folders a cartridge may stand in. The platform's is a
// cartridge itself; in the others each folder is one.
var shelves = []Kind{KindPlatform, KindProduct, KindApp, KindChecks, KindFramework}

// FilesystemProvider reads cartridges from a folder laid out as
//
//	shared/platform/
//	shared/{products,apps,checks,frameworks}/<name>/
//	clients/<customer>/…                       the same shelves
//
// Names starting with "." are skipped so .gitkeep / .DS_Store don't
// pollute the list.
type FilesystemProvider struct {
	root string
}

// NewFilesystemProvider returns a provider rooted at root. The
// directory does NOT have to exist at construction; List returns an
// empty slice when it's missing.
func NewFilesystemProvider(root string) *FilesystemProvider {
	return &FilesystemProvider{root: root}
}

// Root returns the absolute or relative root directory the provider
// scans. Exposed for diagnostics + the routes layer.
func (p *FilesystemProvider) Root() string {
	return p.root
}

// List implements Provider.
func (p *FilesystemProvider) List() ([]Ref, error) {
	out, err := scanShelves(filepath.Join(p.root, sharedDir), "")
	if err != nil {
		return nil, err
	}
	customers, err := subdirs(filepath.Join(p.root, clientsDir))
	if err != nil {
		return nil, err
	}
	for _, customer := range customers {
		own, err := scanShelves(filepath.Join(p.root, clientsDir, customer), customer)
		if err != nil {
			return nil, err
		}
		out = append(out, own...)
	}
	paths := map[string]string{}
	for _, ref := range out {
		if first, twice := paths[ref.ID]; twice {
			return nil, fmt.Errorf("%w: %s and %s are both %q", ErrInvalidLayout, first, ref.Path(), ref.ID)
		}
		paths[ref.ID] = ref.Path()
	}
	return out, nil
}

// Materialize implements Provider.
func (p *FilesystemProvider) Materialize(ref Ref) (string, error) {
	refs, err := p.List()
	if err != nil {
		return "", err
	}
	for _, r := range refs {
		if r.ID == ref.ID {
			return filepath.Join(p.root, filepath.FromSlash(r.Path())), nil
		}
	}
	return "", fmt.Errorf("%w: %q", ErrNotFound, ref.ID)
}

// scanShelves finds the cartridges on the shelves of dir, which are a
// customer's, or everybody's when there is none.
func scanShelves(dir, customer string) ([]Ref, error) {
	found, err := subdirs(dir)
	if err != nil {
		return nil, err
	}
	out := []Ref{}
	for _, shelf := range found {
		kind := Kind(shelf)
		if !slices.Contains(shelves, kind) {
			return nil, fmt.Errorf("%w: %s is none of %v", ErrInvalidLayout, filepath.Join(dir, shelf), shelves)
		}
		id := shelf
		if customer != "" {
			id = customer + "." + shelf
		}
		if kind == KindPlatform {
			out = append(out, Ref{ID: id, Customer: customer, Kind: kind, Name: shelf})
			continue
		}
		names, err := subdirs(filepath.Join(dir, shelf))
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			out = append(out, Ref{ID: id + "." + name, Customer: customer, Kind: kind, Name: name})
		}
	}
	return out, nil
}

// subdirs are the names of the folders in dir, sorted; none when there is
// no dir.
func subdirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("cartridges: read %q: %w", dir, err)
	}
	out := []string{}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out, nil
}

// Policies implements Provider.
//
// Each manifest's BasePath is filled in with the absolute path of the
// .meta.json file (so handlers can resolve their own mechanism-specific
// sibling files: .cedar, .prompt, .yaml, …). The platform layer makes
// no assumption about which sibling files should or must exist —
// that's the mechanism handler's job.
func (p *FilesystemProvider) Policies(ref Ref) (map[string]Manifest, error) {
	root, err := p.Materialize(ref)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, policiesSubdir)
	out := map[string]Manifest{}

	walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return filepath.SkipAll
			}
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".meta.json") {
			return nil
		}
		m, err := loadManifest(path)
		if err != nil {
			return err
		}
		m.BasePath = path
		if existing, dup := out[m.RuleID]; dup {
			return fmt.Errorf("%w: duplicate rule_id %q (in %q and %q)",
				ErrInvalidManifest, m.RuleID, existing.Name, path)
		}
		out[m.RuleID] = m
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.ErrNotExist) {
		return nil, walkErr
	}
	return out, nil
}

// App implements Provider.
func (p *FilesystemProvider) App(ref Ref) (*AppCartridge, error) {
	dir, err := p.Materialize(ref)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc([]string{appManifestFile, appAccountFile, appDescriptorFile}, func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}) {
		return nil, nil
	}
	app, err := loadAppCartridge(dir)
	if err != nil {
		return nil, err
	}
	if name := filepath.Base(dir); app.Manifest.ID != name {
		return nil, fmt.Errorf("%w: %s: manifest.id %q does not match directory name %q",
			ErrInvalidApp, app.BasePath, app.Manifest.ID, name)
	}
	return &app, nil
}

// Config implements Provider.
//
// Reads the cartridge's root config.yaml and parses it into a
// section → key → raw-value fragment. A missing file is not an error —
// it yields an empty (non-nil) fragment, which is the common case
// (most cartridges carry no tunable config).
func (p *FilesystemProvider) Config(ref Ref) (ConfigFragment, error) {
	root, err := p.Materialize(ref)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, configFile)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ConfigFragment{}, nil
		}
		return nil, fmt.Errorf("cartridges: read %q: %w", path, err)
	}
	out := ConfigFragment{}
	if err := yaml.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrInvalidConfig, path, err)
	}
	if out == nil {
		out = ConfigFragment{}
	}
	return out, nil
}

// Workflows implements Provider.
func (p *FilesystemProvider) Workflows(ref Ref) ([]string, error) {
	root, err := p.Materialize(ref)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, workflowsSubdir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []string{}, nil
		}
		return nil, fmt.Errorf("cartridges: read %q: %w", dir, err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".yaml") {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	sort.Strings(out)
	return out, nil
}
