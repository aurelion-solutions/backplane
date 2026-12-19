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

	"github.com/labstack/echo/v4"
	"gopkg.in/yaml.v3"
)

// settingsFile is what a product's cartridge tells the product itself. The
// backplane hands it over and knows nothing of what is in it.
const settingsFile = "settings.yaml"

// ErrInvalidSettings is returned when a settings.yaml does not read.
var ErrInvalidSettings = errors.New("cartridges: invalid settings.yaml")

// ProductSettings is the settings.yaml of one cartridge of a product.
type ProductSettings struct {
	Cartridge string         `json:"cartridge"`
	Customer  string         `json:"customer,omitempty"`
	Settings  map[string]any `json:"settings"`
}

// SettingsOf are the settings of every cartridge of the product, the shared
// one first; how they add up is the product's to say. Empty when none has
// any.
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
		raw, err := os.ReadFile(filepath.Join(dir, settingsFile))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("cartridges: settings of %s: %w", ref.ID, err)
		}
		settings := map[string]any{}
		if err := yaml.Unmarshal(raw, &settings); err != nil {
			return nil, fmt.Errorf("%w: %s: %v", ErrInvalidSettings, ref.ID, err)
		}
		out = append(out, ProductSettings{Cartridge: ref.ID, Customer: ref.Customer, Settings: settings})
	}
	return out, nil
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
