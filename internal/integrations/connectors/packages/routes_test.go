// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

// upload posts content as the form's part named field.
func upload(t *testing.T, e *echo.Echo, field, name, content string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v0/connector-packages", &body)
	req.Header.Set(echo.HeaderContentType, form.FormDataContentType())
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func call(e *echo.Echo, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestAFileUploadedOverHTTPIsListedAndThenForgotten(t *testing.T) {
	f := newFixture(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), f.svc)

	rec := upload(t, e, "file", "agent_0.2.0_amd64.deb", "the agent")
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var added PackageWire
	if err := json.Unmarshal(rec.Body.Bytes(), &added); err != nil {
		t.Fatal(err)
	}
	if added.Name != "agent_0.2.0_amd64.deb" || added.Size != 9 || len(added.SHA256) != 64 {
		t.Fatalf("added %+v", added)
	}

	rec = call(e, http.MethodGet, "/api/v0/connector-packages")
	var listed []PackageWire
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || len(listed) != 1 || listed[0].SHA256 != added.SHA256 || listed[0].Format == nil || *listed[0].Format != "deb" {
		t.Fatalf("listed %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "the agent") {
		t.Fatal("the list carries the content")
	}

	if rec = call(e, http.MethodDelete, "/api/v0/connector-packages/"+added.SHA256); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec = call(e, http.MethodGet, "/api/v0/connector-packages"); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("after the delete: %s", rec.Body)
	}
}

func TestWhatCannotBeUploadedOrFoundOverHTTPSaysSo(t *testing.T) {
	f := newFixture(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), f.svc)

	if rec := upload(t, e, "package", "agent.deb", "x"); rec.Code != http.StatusBadRequest {
		t.Fatalf("a form with no file part: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(t, e, "file", "agent.deb", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("an empty file: %d %s", rec.Code, rec.Body)
	}
	for _, sha := range []string{strings.Repeat("ab", 32), "nope"} {
		if rec := call(e, http.MethodDelete, "/api/v0/connector-packages/"+sha); rec.Code != http.StatusNotFound {
			t.Fatalf("delete %s: %d %s", sha, rec.Code, rec.Body)
		}
	}
}
