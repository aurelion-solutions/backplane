// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/labstack/echo/v4"
	"gopkg.in/yaml.v3"
)

// settingsFile is what a product's cartridge tells the product itself. The
// backplane hands it over and knows nothing of what is in it.
const settingsFile = "settings.yaml"

// heldDirs are the folders of a product's cartridge whose YAML files are
// handed over one by one, beside its settings.yaml: defs/<kind>/<name>.yaml
// and sets/<name>.yaml. What they hold is the product's to say.
var heldDirs = []string{"defs", "sets"}

// ErrInvalidSettings is returned when a settings.yaml, or a file of its
// folders, does not read.
var ErrInvalidSettings = errors.New("cartridges: invalid settings")

// ProductSettings is the settings.yaml of one cartridge of a product, and
// the files of its folders by their path without ".yaml", e.g.
// "defs/care/von-13824".
type ProductSettings struct {
	Cartridge string         `json:"cartridge"`
	Customer  string         `json:"customer,omitempty"`
	Settings  map[string]any `json:"settings"`
	Files     map[string]any `json:"files,omitempty"`
}

// SettingsOf are the settings of every cartridge of the product, the shared
// one first; how they add up is the product's to say. A cartridge with
// neither a settings.yaml nor files in its folders is left out.
func SettingsOf(p Provider, product string) ([]ProductSettings, error) {
	refs, err := p.List()
	if err != nil {
		return nil, err
	}
	out := []ProductSettings{}
	for _, ref := range refs {
		if ref.Kind != KindProduct || ref.Name != product {
			continue
		}
		dir, err := p.Materialize(ref)
		if err != nil {
			return nil, err
		}
		settings := map[string]any{}
		found, err := readYAML(filepath.Join(dir, settingsFile), &settings)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %s: %v", ErrInvalidSettings, ref.ID, settingsFile, err)
		}
		files, err := heldFiles(dir)
		if err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrInvalidSettings, ref.ID, err)
		}
		if !found && len(files) == 0 {
			continue
		}
		out = append(out, ProductSettings{Cartridge: ref.ID, Customer: ref.Customer, Settings: settings, Files: files})
	}
	return out, nil
}

// readYAML reads the file into into; false, and nothing read, when there is
// no such file.
func readYAML(path string, into any) (bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := yaml.Unmarshal(raw, into); err != nil {
		return false, err
	}
	return true, nil
}

// heldFiles are the YAML files under the held folders of a cartridge, by
// their slash path from the cartridge without ".yaml". nil when there are
// none.
func heldFiles(dir string) (map[string]any, error) {
	var files map[string]any
	for _, held := range heldDirs {
		root := filepath.Join(dir, held)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) && path == root {
				return fs.SkipDir
			}
			if err != nil || d.IsDir() || filepath.Ext(path) != ".yaml" {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			var body any
			if _, err := readYAML(path, &body); err != nil {
				return fmt.Errorf("%s: %w", filepath.ToSlash(rel), err)
			}
			if files == nil {
				files = map[string]any{}
			}
			files[strings.TrimSuffix(filepath.ToSlash(rel), ".yaml")] = body
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

func productSettingsHandler(p Provider) echo.HandlerFunc {
	return func(c echo.Context) error {
		settings, err := SettingsOf(p, c.Param("product"))
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, settings)
	}
}
