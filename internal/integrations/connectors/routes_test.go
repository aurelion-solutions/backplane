// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors/wire"
	"github.com/labstack/echo/v4"
)

func newTestAPI(t *testing.T) (*echo.Echo, *memRepo) {
	t.Helper()
	svc, repo := newTestService(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), svc)
	return e, repo
}

func call(e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestRegisteringOverHTTPShowsTheRegistrationOnceAndNeverAgain(t *testing.T) {
	e, repo := newTestAPI(t)

	rec := call(e, http.MethodPost, "/api/v0/connector-instances", `{"name":"vcenter.msk-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var created RegisterResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	parsed, err := wire.ParseRegistration(created.Registration)
	if err != nil {
		t.Fatalf("registration %q: %v", created.Registration, err)
	}
	if parsed.Name != "vcenter.msk-1" || !parsed.Center.Equal(centerPublic()) {
		t.Fatalf("registration names %q and another backplane key", parsed.Name)
	}
	if created.IsOnline || created.LastSeenAt != nil {
		t.Fatalf("seen before any heartbeat: %+v", created.InstanceWire)
	}

	secret := base64.RawURLEncoding.EncodeToString(parsed.Secret)
	stored := repo.rows["vcenter.msk-1"]
	for _, path := range []string{"/api/v0/connector-instances", "/api/v0/connector-instances/vcenter.msk-1"} {
		got := call(e, http.MethodGet, path, "")
		if got.Code != http.StatusOK {
			t.Fatalf("%s: status %d", path, got.Code)
		}
		text := got.Body.String()
		if strings.Contains(text, secret) || strings.Contains(text, "registration") ||
			strings.Contains(text, base64.StdEncoding.EncodeToString(stored.SigningKey)) {
			t.Fatalf("%s shows key material: %s", path, text)
		}
	}
}

func TestRegisteringOverHTTPRefusesABadName(t *testing.T) {
	e, repo := newTestAPI(t)
	for _, body := range []string{`{"name":"VCenter MSK"}`, `{}`, `not json`} {
		if rec := call(e, http.MethodPost, "/api/v0/connector-instances", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", body, rec.Code)
		}
	}
	if len(repo.rows) != 0 {
		t.Fatal("stored anyway")
	}
}

func TestRemovingOverHTTP(t *testing.T) {
	e, _ := newTestAPI(t)
	call(e, http.MethodPost, "/api/v0/connector-instances", `{"name":"vcenter.msk-1"}`)

	if rec := call(e, http.MethodDelete, "/api/v0/connector-instances/vcenter.msk-1", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("status %d", rec.Code)
	}
	if rec := call(e, http.MethodGet, "/api/v0/connector-instances/vcenter.msk-1", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("still there: status %d", rec.Code)
	}
	if rec := call(e, http.MethodDelete, "/api/v0/connector-instances/vcenter.msk-1", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("removed twice: status %d", rec.Code)
	}
}

func TestTagsAreGivenAtRegistrationAndChangedOverHTTP(t *testing.T) {
	e, _ := newTestAPI(t)
	rec := call(e, http.MethodPost, "/api/v0/connector-instances", `{"name":"linux.msk-1","tags":["linux","msk"]}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"tags":["linux","msk"]`) {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}

	rec = call(e, http.MethodPatch, "/api/v0/connector-instances/linux.msk-1", `{"tags":["linux","spb"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tags":["linux","spb"]`) {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	for body, want := range map[string]int{
		`{}`:               http.StatusBadRequest,
		`{"tags":"linux"}`: http.StatusBadRequest,
		`{"tags":["` + strings.Repeat("x", 65) + `"]}`: http.StatusBadRequest,
	} {
		if rec := call(e, http.MethodPatch, "/api/v0/connector-instances/linux.msk-1", body); rec.Code != want {
			t.Errorf("%s: status %d, want %d", body, rec.Code, want)
		}
	}
	if rec := call(e, http.MethodPatch, "/api/v0/connector-instances/linux.nobody", `{"tags":[]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("a name nobody registered: status %d", rec.Code)
	}
}
