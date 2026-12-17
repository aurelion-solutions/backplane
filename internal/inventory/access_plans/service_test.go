// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plans_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans"
	"github.com/aurelion-solutions/backplane/internal/inventory/access_plans/planstest"
)

func made(t *testing.T, m *planstest.Memory, principal uuid.UUID, cause string, operations ...string) *access_plans.Plan {
	t.Helper()
	p := &access_plans.Plan{PrincipalID: principal, Cause: cause}
	for _, o := range operations {
		p.Items = append(p.Items, &access_plans.Item{Operation: o, Username: "anna"})
	}
	if err := m.Service(nil).Make(t.Context(), nil, p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOnlyAPlanThatTakesSomethingAwayWaitsForAPerson(t *testing.T) {
	for want, operations := range map[string][]string{
		"done":    nil,
		"ready":   {"create", "unblock"},
		"waiting": {"create", "block"},
	} {
		if p := made(t, &planstest.Memory{}, uuid.New(), "case", operations...); p.Status != want {
			t.Errorf("a plan of %v is %s, want %s", operations, p.Status, want)
		}
	}
	if p := made(t, &planstest.Memory{}, uuid.New(), "case", "delete"); !p.NeedsApproval {
		t.Error("a plan that deletes needs nobody")
	}
}

func TestAPlanIsApprovedOverHTTPByANamedPerson(t *testing.T) {
	m, who := &planstest.Memory{}, uuid.New()
	old := made(t, m, who, "first", "delete")
	p := made(t, m, who, "second", "delete")
	e := echo.New()
	access_plans.RegisterRoutes(e.Group(""), m.Service(nil))
	ask := func(id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/access-plans/"+id+"/approval", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		e.ServeHTTP(w, r)
		return w
	}
	for _, c := range []struct {
		id, body string
		want     int
	}{
		{p.ID.String(), `{"by": " "}`, http.StatusBadRequest},
		{uuid.NewString(), `{"by": "olga"}`, http.StatusNotFound},
		{old.ID.String(), `{"by": "olga"}`, http.StatusConflict},
	} {
		if w := ask(c.id, c.body); w.Code != c.want {
			t.Errorf("%s of %s answers %d, want %d", c.body, c.id, w.Code, c.want)
		}
	}
	if len(m.Told) != 0 {
		t.Fatalf("a refused approval was told: %v", m.Told)
	}
	if w := ask(p.ID.String(), `{"by": "olga"}`); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"ready","needs_approval":true,"approved_by":"olga"`) {
		t.Fatalf("approved: %d %s", w.Code, w.Body)
	}
	if len(m.Told) != 1 || m.Told[0].EventType != access_plans.EventApproved || m.Told[0].Payload["plan"] != p.ID.String() {
		t.Fatalf("told %v", m.Told)
	}
}
