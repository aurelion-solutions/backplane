// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package cartridges

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func buildAppsRouter(t *testing.T) (*echo.Echo, string) {
	t.Helper()
	root := t.TempDir()
	writeApp(t, root, "microsoft_ad", validManifest, validAccount, validDescriptor)

	e := echo.New()
	g := e.Group("")
	RegisterRoutes(g, NewFilesystemProvider(root))
	return e, root
}

func TestRoutesTellWhereACartridgeStands(t *testing.T) {
	e, _ := buildAppsRouter(t)
	for path, want := range map[string]string{
		"/cartridges":                   `[{"id":"apps.microsoft_ad","kind":"apps","name":"microsoft_ad","workflow_count":0,"policy_count":0}]`,
		"/cartridges/apps.microsoft_ad": `"kind":"apps"`,
	} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s = %d %s, want %s", path, rec.Code, rec.Body, want)
		}
	}
}

func TestRoutes_AppDetail(t *testing.T) {
	e, _ := buildAppsRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/cartridges/apps.microsoft_ad/app", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var got AppCartridge
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Manifest.ID != "microsoft_ad" {
		t.Fatalf("id = %q", got.Manifest.ID)
	}
	if got.Account.InitialState != "not_exist" {
		t.Fatalf("initial = %q", got.Account.InitialState)
	}
	if _, ok := got.Descriptor.Fields["userPrincipalName"]; !ok {
		t.Fatalf("missing userPrincipalName: %+v", got.Descriptor.Fields)
	}
	// BasePath is a server-local path and must not surface in the
	// JSON response.
	if strings.Contains(rec.Body.String(), "BasePath") {
		t.Fatalf("BasePath leaked into response: %s", rec.Body.String())
	}
}

func TestRoutes_AppDetail_NotFound(t *testing.T) {
	e, _ := buildAppsRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/cartridges/apps.nonsense/app", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
