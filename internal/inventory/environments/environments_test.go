// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"context"
	"errors"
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
	// moduled holds the systems a module of stands in an environment, by
	// the environment's id and the system's.
	moduled map[[2]uuid.UUID]bool
	modules map[uuid.UUID]*Module
	// instanced holds the modules an instance of stands somewhere.
	instanced map[uuid.UUID]bool
	resources []Resource
}

func (m *memRepo) Resources(context.Context, bun.IDB, uuid.UUID) ([]Resource, error) {
	return slices.Clone(m.resources), nil
}

func (m *memRepo) SetResources(_ context.Context, _ bun.IDB, _ uuid.UUID, rs []Resource) error {
	for _, r := range rs {
		e, ok := m.environments[r.EnvironmentID]
		if !ok || !slices.ContainsFunc(e.Systems, func(s System) bool { return s.ID == r.SystemID }) {
			return ErrNotPlaced
		}
	}
	m.resources = slices.Clone(rs)
	return nil
}

func (m *memRepo) Module(_ context.Context, _ bun.IDB, _, id uuid.UUID) (*Module, error) {
	if mo, ok := m.modules[id]; ok {
		read := *mo
		return &read, nil
	}
	return nil, ErrModuleNotFound
}

func (m *memRepo) SaveModule(_ context.Context, _ bun.IDB, _ uuid.UUID, mo *Module) error {
	if _, ok := m.systems[mo.SystemID]; !ok {
		return ErrSystemNotFound
	}
	for _, other := range m.modules {
		if other.ID != mo.ID && other.SystemID == mo.SystemID && strings.EqualFold(other.Name, mo.Name) {
			return ErrModuleNameTaken
		}
	}
	m.modules[mo.ID] = mo
	return nil
}

func (m *memRepo) DeleteModule(_ context.Context, _ bun.IDB, _, id uuid.UUID) error {
	if _, ok := m.modules[id]; !ok {
		return ErrModuleNotFound
	}
	if m.instanced[id] {
		return ErrModuleHasInstances
	}
	delete(m.modules, id)
	return nil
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

func (m *memRepo) Unstand(_ context.Context, _ bun.IDB, environmentID, systemID uuid.UUID) error {
	e := m.environments[environmentID]
	at := slices.IndexFunc(e.Systems, func(s System) bool { return s.ID == systemID })
	if at < 0 {
		return ErrNotStanding
	}
	if m.moduled[[2]uuid.UUID{environmentID, systemID}] {
		return ErrSystemHasModules
	}
	e.Systems = slices.Delete(e.Systems, at, at+1)
	return nil
}

// heard keeps the types of the events sent.
type heard struct{ types []string }

func (h *heard) Emit(_ context.Context, env events.Envelope) error {
	h.types = append(h.types, env.EventType)
	return nil
}

func newService() (*Service, *heard) {
	svc, sink, _ := newServiceOn()
	return svc, sink
}

func newServiceOn() (*Service, *heard, *memRepo) {
	repo := &memRepo{
		environments: map[uuid.UUID]*Environment{},
		systems:      map[uuid.UUID]*System{},
		moduled:      map[[2]uuid.UUID]bool{},
		modules:      map[uuid.UUID]*Module{},
		instanced:    map[uuid.UUID]bool{},
	}
	sink := &heard{}
	return NewService(Deps{Repo: repo, Sink: sink, InTx: func(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
		return fn(ctx, nil)
	}}), sink, repo
}

func TestASystemLeavesAnEnvironmentOnlyOnceNoModuleOfItIsThere(t *testing.T) {
	svc, sink, repo := newServiceOn()
	ctx, tenant := context.Background(), uuid.New()
	test, err := svc.Create(ctx, tenant, "Test")
	if err != nil {
		t.Fatal(err)
	}
	prod, err := svc.Create(ctx, tenant, "Prod")
	if err != nil {
		t.Fatal(err)
	}
	billing, err := svc.AddSystem(ctx, tenant, test.ID, "Billing")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddSystem(ctx, tenant, prod.ID, "Billing"); err != nil {
		t.Fatal(err)
	}
	repo.moduled[[2]uuid.UUID{test.ID, billing.ID}] = true
	if err := svc.RemoveSystem(ctx, tenant, test.ID, billing.ID); !errors.Is(err, ErrSystemHasModules) {
		t.Fatalf("removed with a module there: %v", err)
	}
	delete(repo.moduled, [2]uuid.UUID{test.ID, billing.ID})
	sink.types = nil
	if err := svc.RemoveSystem(ctx, tenant, test.ID, billing.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Get(ctx, tenant, test.ID); len(got.Systems) != 0 {
		t.Errorf("still stands in Test: %v", got.Systems)
	}
	if got, _ := svc.Get(ctx, tenant, prod.ID); len(got.Systems) != 1 {
		t.Errorf("Prod lost it as well: %v", got.Systems)
	}
	if err := svc.RemoveSystem(ctx, tenant, test.ID, billing.ID); !errors.Is(err, ErrNotStanding) {
		t.Errorf("removed twice: %v", err)
	}
	if want := []string{"inventory.environment.system_removed"}; !slices.Equal(sink.types, want) {
		t.Errorf("told %v, want %v", sink.types, want)
	}
}

func TestAModuleIsOneOfASystemAndGoesOnlyOnceNoInstanceOfItStands(t *testing.T) {
	svc, sink, repo := newServiceOn()
	ctx, tenant := context.Background(), uuid.New()
	lvt3, err := svc.Create(ctx, tenant, "LVT3")
	if err != nil {
		t.Fatal(err)
	}
	dbss, err := svc.AddSystem(ctx, tenant, lvt3.ID, "DBSS")
	if err != nil {
		t.Fatal(err)
	}
	optima, err := svc.AddModule(ctx, tenant, dbss.ID, "Optima")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddModule(ctx, tenant, dbss.ID, "optima"); !errors.Is(err, ErrModuleNameTaken) {
		t.Errorf("two modules of one system have one name: %v", err)
	}
	if _, err := svc.AddModule(ctx, tenant, uuid.New(), "Optima"); !errors.Is(err, ErrSystemNotFound) {
		t.Errorf("a module of no system: %v", err)
	}
	repo.instanced[optima.ID] = true
	if err := svc.RemoveModule(ctx, tenant, optima.ID); !errors.Is(err, ErrModuleHasInstances) {
		t.Fatalf("removed with an instance standing: %v", err)
	}
	delete(repo.instanced, optima.ID)
	sink.types = nil
	if err := svc.RemoveModule(ctx, tenant, optima.ID); err != nil {
		t.Fatal(err)
	}
	if want := []string{"inventory.module.removed"}; !slices.Equal(sink.types, want) {
		t.Errorf("told %v, want %v", sink.types, want)
	}
}

func TestResourcesAreAWholeListEachOnceToldOnlyWhenTheyChange(t *testing.T) {
	svc, sink := newService()
	ctx, tenant := context.Background(), uuid.New()
	lvt3, err := svc.Create(ctx, tenant, "LVT3")
	if err != nil {
		t.Fatal(err)
	}
	dbss, err := svc.AddSystem(ctx, tenant, lvt3.ID, "DBSS")
	if err != nil {
		t.Fatal(err)
	}
	blue := uuid.New()
	vm := Resource{EnvironmentID: lvt3.ID, SystemID: dbss.ID, InstanceID: &blue, ObjectID: "vm-17"}
	whole := Resource{EnvironmentID: lvt3.ID, SystemID: dbss.ID, ObjectID: "vm-17"}
	sink.types = nil
	if err := svc.SetResources(ctx, tenant, []Resource{vm, whole, vm}); err != nil {
		t.Fatal(err)
	}
	// The same list again, in another order, changes nothing and tells nothing.
	if err := svc.SetResources(ctx, tenant, []Resource{whole, vm}); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Resources(ctx, tenant); len(got) != 2 {
		t.Errorf("kept %v, want the instance's and the system's, each once", got)
	}
	if err := svc.SetResources(ctx, tenant, []Resource{{EnvironmentID: lvt3.ID, SystemID: dbss.ID, ObjectID: " "}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a resource of no object: %v", err)
	}
	if err := svc.SetResources(ctx, tenant, []Resource{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Resources(ctx, tenant); len(got) != 0 {
		t.Errorf("an empty list left %v", got)
	}
	if want := []string{"inventory.resources.set", "inventory.resources.set"}; !slices.Equal(sink.types, want) {
		t.Errorf("told %v, want %v", sink.types, want)
	}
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
	svc, _, repo := newServiceOn()
	ctx, tenant := context.Background(), uuid.New()
	prod, err := svc.Create(ctx, tenant, "Prod")
	if err != nil {
		t.Fatal(err)
	}
	billing, err := svc.AddSystem(ctx, tenant, prod.ID, "Billing")
	if err != nil {
		t.Fatal(err)
	}
	crm, err := svc.AddSystem(ctx, tenant, prod.ID, "CRM")
	if err != nil {
		t.Fatal(err)
	}
	repo.moduled[[2]uuid.UUID{prod.ID, crm.ID}] = true
	optima, err := svc.AddModule(ctx, tenant, crm.ID, "Optima")
	if err != nil {
		t.Fatal(err)
	}
	repo.instanced[optima.ID] = true
	module := "/api/v0/modules/" + optima.ID.String()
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
		{http.MethodDelete, one + "/systems/" + crm.ID.String(), "", http.StatusConflict},
		{http.MethodDelete, one + "/systems/" + billing.ID.String(), "", http.StatusNoContent},
		{http.MethodDelete, one + "/systems/" + billing.ID.String(), "", http.StatusNotFound},
		{http.MethodDelete, one + "/systems/x", "", http.StatusBadRequest},
		{http.MethodPost, "/api/v0/systems/" + crm.ID.String() + "/modules", `{"name":"OPTIMA"}`, http.StatusConflict},
		{http.MethodPost, "/api/v0/systems/" + crm.ID.String() + "/modules", `{"name":"TC"}`, http.StatusCreated},
		{http.MethodPost, "/api/v0/systems/" + uuid.NewString() + "/modules", `{"name":"TC"}`, http.StatusNotFound},
		{http.MethodPatch, module, `{"name":"tc"}`, http.StatusConflict},
		{http.MethodPatch, module, `{"name":"Optima 2"}`, http.StatusOK},
		{http.MethodDelete, module, "", http.StatusConflict},
		{http.MethodDelete, "/api/v0/modules/" + uuid.NewString(), "", http.StatusNotFound},
		{http.MethodPut, "/api/v0/resources", `{}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v0/resources", `{"resources":[{"environment_id":"` + prod.ID.String() + `","system_id":"` + uuid.NewString() + `","object_id":"vm-1"}]}`, http.StatusBadRequest},
		{http.MethodPut, "/api/v0/resources", `{"resources":[{"environment_id":"` + prod.ID.String() + `","system_id":"` + crm.ID.String() + `","object_id":"vm-1"}]}`, http.StatusNoContent},
		{http.MethodGet, "/api/v0/resources", "", http.StatusOK},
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
