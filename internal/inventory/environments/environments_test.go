// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/core/events"
)

// memRepo keeps environments and systems in memory.
type memRepo struct {
	environments map[uuid.UUID]*Environment
	systems      map[uuid.UUID]*System
}

func (m *memRepo) List(context.Context, bun.IDB, uuid.UUID) ([]*Environment, error) { return nil, nil }

func (m *memRepo) Get(_ context.Context, _ bun.IDB, _, id uuid.UUID) (*Environment, error) {
	if e, ok := m.environments[id]; ok {
		read := *e
		return &read, nil
	}
	return nil, ErrNotFound
}

func (m *memRepo) Save(_ context.Context, _ bun.IDB, e *Environment) error {
	for _, other := range m.environments {
		if other.ID != e.ID && strings.EqualFold(other.Name, e.Name) {
			return ErrNameTaken
		}
	}
	m.environments[e.ID] = e
	return nil
}

func (m *memRepo) SystemNamed(_ context.Context, _ bun.IDB, _ uuid.UUID, name string) (*System, error) {
	for _, s := range m.systems {
		if strings.EqualFold(s.Name, name) {
			return s, nil
		}
	}
	s := &System{ID: uuid.New(), Name: name}
	m.systems[s.ID] = s
	return s, nil
}

func (m *memRepo) RenameSystem(_ context.Context, _ bun.IDB, _, id uuid.UUID, name string) (*System, error) {
	for _, other := range m.systems {
		if other.ID != id && strings.EqualFold(other.Name, name) {
			return nil, ErrSystemNameTaken
		}
	}
	s, ok := m.systems[id]
	if !ok {
		return nil, ErrSystemNotFound
	}
	s.Name = name
	return s, nil
}

func (m *memRepo) Stand(_ context.Context, _ bun.IDB, environmentID, systemID uuid.UUID) error {
	e := m.environments[environmentID]
	if slices.ContainsFunc(e.Systems, func(s System) bool { return s.ID == systemID }) {
		return ErrStandsAlready
	}
	e.Systems = append(e.Systems, *m.systems[systemID])
	return nil
}

// heard keeps the types of the events sent.
type heard struct{ types []string }

func (h *heard) Emit(_ context.Context, env events.Envelope) error {
	h.types = append(h.types, env.EventType)
	return nil
}

func newService() (*Service, *heard) {
	repo := &memRepo{environments: map[uuid.UUID]*Environment{}, systems: map[uuid.UUID]*System{}}
	sink := &heard{}
	return NewService(Deps{Repo: repo, Sink: sink, InTx: func(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
		return fn(ctx, nil)
	}}), sink
}

func TestOnlyWhatWasDoneIsTold(t *testing.T) {
	svc, sink := newService()
	ctx, tenant := context.Background(), uuid.New()
	prod, err := svc.Create(ctx, tenant, " Prod ")
	if err != nil {
		t.Fatal(err)
	}
	if prod.Name != "Prod" {
		t.Errorf("the name is %q", prod.Name)
	}
	if _, err := svc.Create(ctx, tenant, "PROD"); err == nil {
		t.Error("two environments have one name")
	}
	billing, err := svc.AddSystem(ctx, tenant, prod.ID, "Billing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddSystem(ctx, tenant, prod.ID, "billing"); err == nil {
		t.Error("a system stands twice in one environment")
	}
	if _, err := svc.RenameSystem(ctx, tenant, billing.ID, "Charging"); err != nil {
		t.Fatal(err)
	}
	want := []string{"inventory.environment.created", "inventory.environment.system_added", "inventory.system.renamed"}
	if !slices.Equal(sink.types, want) {
		t.Errorf("told %v, want %v", sink.types, want)
	}
}

func TestEnvironmentsOverHTTP(t *testing.T) {
	svc, _ := newService()
	ctx, tenant := context.Background(), uuid.New()
	prod, err := svc.Create(ctx, tenant, "Prod")
	if err != nil {
		t.Fatal(err)
	}
	billing, err := svc.AddSystem(ctx, tenant, prod.ID, "Billing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddSystem(ctx, tenant, prod.ID, "CRM"); err != nil {
		t.Fatal(err)
	}
	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), svc, tenant)
	one := "/api/v0/environments/" + prod.ID.String()
	system := "/api/v0/systems/" + billing.ID.String()
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/v0/environments", `{"name":"prod"}`, http.StatusConflict},
		{http.MethodPost, "/api/v0/environments", `{"name":" "}`, http.StatusBadRequest},
		{http.MethodPost, "/api/v0/environments", `{"name":"Test"}`, http.StatusCreated},
		{http.MethodPatch, one, `{"name":"test"}`, http.StatusConflict},
		{http.MethodPatch, one, `{"name":"Live"}`, http.StatusOK},
		{http.MethodPatch, "/api/v0/environments/" + uuid.NewString(), `{"name":"x"}`, http.StatusNotFound},
		{http.MethodPost, one + "/systems", `{"name":"BILLING"}`, http.StatusConflict},
		{http.MethodPatch, system, `{"name":"crm"}`, http.StatusConflict},
		{http.MethodPatch, system, `{"name":"Charging"}`, http.StatusOK},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s %s %s = %d %s, want %d", tc.method, tc.path, tc.body, rec.Code, rec.Body, tc.want)
		}
	}
}
