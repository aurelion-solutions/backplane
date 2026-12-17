// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users/peopletest"
)

func call(e *echo.Echo, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestPeopleOverHTTP(t *testing.T) {
	_, svc := peopletest.New(products)
	e := echo.New()
	directory_users.RegisterRoutes(e.Group("/api/v0"), svc, tenant)

	made := call(e, http.MethodPost, "/api/v0/directory-users",
		`{"email":"a@example.com","password":"long enough","roles":{"atlas":"viewer"}}`)
	if made.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", made.Code, made.Body)
	}
	if strings.Contains(made.Body.String(), "hash") || strings.Contains(made.Body.String(), "long enough") {
		t.Fatalf("the answer tells the password or its hash: %s", made.Body)
	}
	u, err := svc.ByLogin(ctx, tenant, "a@example.com")
	if err != nil {
		t.Fatal(err)
	}
	one := "/api/v0/directory-users/" + u.ID.String()
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/v0/directory-users", `{"email":"a@example.com"}`, http.StatusConflict},
		{http.MethodPost, "/api/v0/directory-users", `{"email":"not an email"}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v0/directory-users", `{"email":"b@example.com","password":"short"}`, http.StatusBadRequest},
		{http.MethodGet, one, "", http.StatusOK},
		{http.MethodGet, "/api/v0/directory-users/" + tenant.String(), "", http.StatusNotFound},
		{http.MethodPut, one + "/roles/atlas", `{"role":"king"}`, http.StatusBadRequest},
		{http.MethodPut, one + "/roles/atlas", `{"role":"admin"}`, http.StatusOK},
		{http.MethodDelete, one + "/roles/atlas", "", http.StatusOK},
		{http.MethodPatch, one, `{"suspended":true}`, http.StatusOK},
	} {
		if rec := call(e, tc.method, tc.path, tc.body); rec.Code != tc.want {
			t.Errorf("%s %s %s = %d %s, want %d", tc.method, tc.path, tc.body, rec.Code, rec.Body, tc.want)
		}
	}
}
