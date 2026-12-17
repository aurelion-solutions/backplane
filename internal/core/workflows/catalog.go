// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package workflows

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
)

// File is a workflow's file, read or not.
type File struct {
	// Name is the workflow's; the file's own when it does not read.
	Name      string
	Cartridge string
	// Product is the one the cartridge is for, if it is a product's.
	Product string
	// File is its path within the cartridges' folder.
	File string
	Body string
	// Definition is nil when the file does not read: Problem says why.
	Definition *Definition
	Problem    string
}

// Catalog is the workflows the cartridges carry. A file that does not read
// is listed with why, and the others work.
type Catalog struct {
	provider cartridges.Provider

	mu    sync.RWMutex
	files []File
	named map[string]int
}

// NewCatalog reads the cartridges' workflows.
func NewCatalog(provider cartridges.Provider) (*Catalog, error) {
	c := &Catalog{provider: provider}
	return c, c.Reload()
}

// Reload reads them again.
func (c *Catalog) Reload() error {
	refs, err := c.provider.List()
	if err != nil {
		return fmt.Errorf("workflows: list cartridges: %w", err)
	}
	files := []File{}
	named := map[string]int{}
	for _, ref := range refs {
		root, err := c.provider.Materialize(ref)
		if err != nil {
			return fmt.Errorf("workflows: cartridge %s: %w", ref.ID, err)
		}
		paths, err := c.provider.Workflows(ref)
		if err != nil {
			return fmt.Errorf("workflows: cartridge %s: %w", ref.ID, err)
		}
		for _, path := range paths {
			body, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("workflows: %w", err)
			}
			rel, _ := filepath.Rel(root, path)
			f := File{
				Name:      strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
				Cartridge: ref.ID,
				File:      ref.Path() + "/" + filepath.ToSlash(rel),
				Body:      string(body),
			}
			if ref.Kind == cartridges.KindProduct {
				f.Product = ref.Name
			}
			d, err := Parse(body)
			if err == nil {
				f.Name, f.Definition = d.Name, d
				if n, twice := named[d.Name]; twice {
					f.Definition = nil
					err = fmt.Errorf("%s has a workflow of this name already", files[n].File)
				}
			}
			if err != nil {
				f.Problem = err.Error()
			} else {
				named[f.Name] = len(files)
			}
			files = append(files, f)
		}
	}
	c.mu.Lock()
	c.files, c.named = files, named
	c.mu.Unlock()
	return nil
}

// All are the files, by name.
func (c *Catalog) All() []File {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := append([]File{}, c.files...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Get is the workflow of a name; one whose file does not read, when that
// is all there is.
func (c *Catalog) Get(name string) (File, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if n, ok := c.named[name]; ok {
		return c.files[n], true
	}
	for _, f := range c.files {
		if f.Name == name {
			return f, true
		}
	}
	return File{}, false
}

// Watch reads the files again whenever one changes, until ctx ends.
func (c *Catalog) Watch(ctx context.Context, root string, log *slog.Logger) {
	w := cartridges.NewWatcher(root, cartridges.WatchSuffixes(".yaml"), cartridges.WatchLogger(log))
	_ = w.Run(ctx, cartridges.DefaultPollInterval, func(context.Context) error {
		if err := c.Reload(); err != nil {
			return err
		}
		c.Report(log)
		return nil
	})
}

// Report logs the files that do not read.
func (c *Catalog) Report(log *slog.Logger) {
	files := c.All()
	for _, f := range files {
		if f.Problem != "" {
			log.Warn("workflow file does not read", slog.String("file", f.File), slog.String("why", f.Problem))
		}
	}
	log.Info("workflows read", slog.Int("files", len(files)))
}
