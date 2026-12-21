// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func askSettings(t *testing.T, files map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := echo.New()
	RegisterRoutes(e.Group(""), NewFilesystemProvider(root))
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/mint/settings", nil))
	return rec
}

func TestAProductIsToldItsSettingsTheSharedOnesFirst(t *testing.T) {
	rec := askSettings(t, map[string]string{
		"clients/acme/products/mint/settings.yaml": "b: [2]\n",
		"shared/products/mint/settings.yaml":       "a:\n  deep: 1\n",
		"shared/products/atlas/settings.yaml":      "not: mint's\n",
		"shared/products/lens/client.yaml":         "client_id: lens\n",
	})
	want := `[{"cartridge":"products.mint","settings":{"a":{"deep":1}}},{"cartridge":"acme.products.mint","customer":"acme","settings":{"b":[2]}}]`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Fatalf("got %d %s, want %s", rec.Code, got, want)
	}
}

func TestSettingsThatDoNotReadAreSaidToBeSo(t *testing.T) {
	rec := askSettings(t, map[string]string{"shared/products/mint/settings.yaml": "a: [1\n"})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "products.mint") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestTheFilesOfACartridgesDefsAndSetsAreHandedOverByTheirPath(t *testing.T) {
	rec := askSettings(t, map[string]string{
		"shared/products/mint/settings.yaml":                "a: 1\n",
		"clients/acme/products/mint/defs/care/von-1.yaml":   "name: one\n",
		"clients/acme/products/mint/sets/smoke.yaml":        "tests: [care/von-1]\n",
		"clients/acme/products/mint/defs/care/notes.txt":    "not yaml\n",
		"clients/acme/products/mint/elsewhere/ignored.yaml": "x: 1\n",
	})
	want := `[{"cartridge":"products.mint","settings":{"a":1}},{"cartridge":"acme.products.mint","customer":"acme","settings":{},"files":{"defs/care/von-1":{"name":"one"},"sets/smoke":{"tests":["care/von-1"]}}}]`
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Fatalf("got %d %s, want %s", rec.Code, got, want)
	}
}

func TestAFileOfACartridgesDefsThatDoesNotReadIsNamed(t *testing.T) {
	rec := askSettings(t, map[string]string{"shared/products/mint/defs/care/broken.yaml": "a: [1\n"})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "defs/care/broken.yaml") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}
