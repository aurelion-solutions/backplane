// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tunables

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aurelion-solutions/backplane/internal/core/cartridges"
	"github.com/labstack/echo/v4"
)

func TestRoutes_GetConfig(t *testing.T) {
	src := &fakeSource{frags: map[string]cartridges.ConfigFragment{
		"platform": {"session": {"idle_timeout": "45m"}},
	}}
	svc, err := NewService(testRegistry(t), src, nil)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := svc.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}

	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), svc)

	req := httptest.NewRequest(http.MethodGet, "/api/v0/config", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body ConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	got := body.Sections["session"]["idle_timeout"]
	// duration renders in Go canonical string form ("45m0s"), which
	// round-trips back through ParseDuration into a cartridge.
	if got.Value != "45m0s" {
		t.Fatalf("idle_timeout value = %v, want \"45m0s\" (duration as string)", got.Value)
	}
	if got.Source != "cartridge:platform" {
		t.Fatalf("idle_timeout source = %q, want cartridge:platform", got.Source)
	}
	// a defaulted key still carries default provenance
	if src := body.Sections["session"]["binding"].Source; src != SourceDefault {
		t.Fatalf("binding source = %q, want default", src)
	}
}
