// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// onePlace has one system standing in one environment, with one module.
type onePlace struct{ env, system, module uuid.UUID }

func (p onePlace) SystemOf(_ context.Context, module uuid.UUID) (uuid.UUID, error) {
	if module == p.module {
		return p.system, nil
	}
	return uuid.Nil, ErrInvalid
}

func (p onePlace) Stands(_ context.Context, env, system uuid.UUID) (bool, error) {
	return env == p.env && system == p.system, nil
}

func newPlace() onePlace { return onePlace{env: uuid.New(), system: uuid.New(), module: uuid.New()} }

func TestAnInstanceStandsOnlyWhereTheSystemOfItsModuleStands(t *testing.T) {
	place := newPlace()
	svc := NewService(newMemRepo(), nil, nil, nil).WithPlaces(place)
	elsewhere, other := uuid.New(), uuid.New()

	for _, in := range []CreatePayload{
		{Name: "Rating", Code: "rating-a", EnvironmentID: &place.env, ModuleID: &other},
		{Name: "Rating", Code: "rating-b", EnvironmentID: &elsewhere, ModuleID: &place.module},
		{Name: "Rating", Code: "rating-c", EnvironmentID: &place.env},
	} {
		if _, err := svc.Create(t.Context(), in); !errors.Is(err, ErrInvalid) {
			t.Errorf("made %s where it cannot stand: %v", in.Code, err)
		}
	}
	made, err := svc.Create(t.Context(), CreatePayload{Name: "Rating", Code: "rating", EnvironmentID: &place.env, ModuleID: &place.module})
	if err != nil || *made.SystemID != place.system || *made.ModuleID != place.module {
		t.Fatalf("an instance of a module whose system stands there: %v, %v", made, err)
	}
}

func TestTwoInstancesOfOneModuleStandInOneEnvironment(t *testing.T) {
	place := newPlace()
	svc := NewService(newMemRepo(), nil, nil, nil).WithPlaces(place)
	for _, code := range []string{"optima-blue", "optima-green"} {
		if _, err := svc.Create(t.Context(), CreatePayload{Name: "Optima", Code: code, EnvironmentID: &place.env, ModuleID: &place.module}); err != nil {
			t.Fatalf("%s: %v", code, err)
		}
	}
	both, err := svc.Modules(t.Context(), nil, nil, &place.module)
	if err != nil || len(both) != 2 {
		t.Fatalf("the instances of the module are %v (%v)", both, err)
	}
}

func TestOnlyInstancesAreListedAsModulesAndOpenedAsOne(t *testing.T) {
	place := newPlace()
	svc := NewService(newMemRepo(), nil, nil, nil).WithPlaces(place)
	ctx := t.Context()
	if _, err := svc.Create(ctx, CreatePayload{Name: "Jira", Code: "jira"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, CreatePayload{Name: "Rating", Code: "rating", EnvironmentID: &place.env, ModuleID: &place.module}); err != nil {
		t.Fatal(err)
	}

	mods, err := svc.Modules(ctx, &place.env, nil, nil)
	if err != nil || len(mods) != 1 || mods[0].Code != "rating" {
		t.Fatalf("the instances in the environment are %v (%v)", mods, err)
	}
	if none, _ := svc.Modules(ctx, nil, new(uuid.New()), nil); len(none) != 0 {
		t.Fatalf("another system has instances %v", none)
	}
	if _, _, err := svc.OpenModule(ctx, "jira"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("jira, no instance, was opened as one: %v", err)
	}
	if _, _, err := svc.OpenModule(ctx, "rating"); err != nil {
		t.Fatalf("the instance was not opened: %v", err)
	}
}
