// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func TestResourceMetadataNamesTheIssuerAndTheAddressAsReached(t *testing.T) {
	e := echo.New()
	RegisterResourceMetadata(e, "https://glyph.example")
	req := httptest.NewRequest(http.MethodGet, ResourceMetadataPath, nil)
	req.Host = "backplane.example"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	var got resourceMetadata
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
	if got.Resource != "https://backplane.example" {
		t.Errorf("resource = %q, want https://backplane.example", got.Resource)
	}
	if len(got.AuthorizationServers) != 1 || got.AuthorizationServers[0] != "https://glyph.example" {
		t.Errorf("authorization_servers = %v, want [https://glyph.example]", got.AuthorizationServers)
	}
}

func TestARefusalPointsAtTheResourceMetadata(t *testing.T) {
	svc := newTestService(t, nil)
	rec := call(NewVerifier(svc.JWKS(), issuer), http.MethodGet, "")
	want := `resource_metadata="http://example.com` + ResourceMetadataPath + `"`
	if got := rec.Header().Get(echo.HeaderWWWAuthenticate); !strings.Contains(got, want) {
		t.Errorf("WWW-Authenticate = %q, want it to carry %s", got, want)
	}
}
