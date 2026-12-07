// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

func targetAPI(t *testing.T, connectors ...ConnectorTarget) (*echo.Echo, uuid.UUID) {
	t.Helper()
	targets, svc, id := newTargets(t, connectors...)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), svc, nil, targets)
	return e, id
}

func call(e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestTheTargetOverHTTP(t *testing.T) {
	e, id := targetAPI(t, linuxTarget)
	path := "/api/v0/applications/" + id.String() + "/target"

	rec := call(e, http.MethodPut, path, `{"hosts":["10.0.0.5"],"username":"reader","key":"PRIVATE"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "PRIVATE") {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	rec = call(e, http.MethodGet, path, "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"key","type":"string","secret":true,"required":false,"set":true}`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}
}

func TestTargetFailuresOverHTTP(t *testing.T) {
	e, id := targetAPI(t, linuxTarget)
	lonely, lonelyID := targetAPI(t)
	cases := []struct {
		name   string
		e      *echo.Echo
		method string
		path   string
		body   string
		want   int
	}{
		{"not a uuid", e, http.MethodGet, "/api/v0/applications/web01/target", "", http.StatusBadRequest},
		{"no such application", e, http.MethodGet, "/api/v0/applications/" + uuid.NewString() + "/target", "", http.StatusNotFound},
		{"not an object", e, http.MethodPut, "/api/v0/applications/" + id.String() + "/target", `["x"]`, http.StatusBadRequest},
		{"refused field", e, http.MethodPut, "/api/v0/applications/" + id.String() + "/target", `{"url":"x"}`, http.StatusBadRequest},
		{"no connector", lonely, http.MethodGet, "/api/v0/applications/" + lonelyID.String() + "/target", "", http.StatusConflict},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if rec := call(c.e, c.method, c.path, c.body); rec.Code != c.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, c.want, rec.Body)
			}
		})
	}
}
