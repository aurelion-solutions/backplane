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

// onePlace has one system standing in one environment.
type onePlace struct{ env, system uuid.UUID }

func (p onePlace) Stands(_ context.Context, env, system uuid.UUID) (bool, error) {
	return env == p.env && system == p.system, nil
}

func TestAModuleIsMadeOnlyOfASystemWhereItStands(t *testing.T) {
	place := onePlace{env: uuid.New(), system: uuid.New()}
	svc := NewService(newMemRepo(), nil, nil, nil).WithPlaces(place)
	other := uuid.New()

	for _, in := range []CreatePayload{
		{Name: "Rating", Code: "rating-a", EnvironmentID: &place.env, SystemID: &other},
		{Name: "Rating", Code: "rating-b", EnvironmentID: &place.env},
	} {
		if _, err := svc.Create(t.Context(), in); !errors.Is(err, ErrInvalid) {
			t.Errorf("made %s of a system not standing there: %v", in.Code, err)
		}
	}
	made, err := svc.Create(t.Context(), CreatePayload{Name: "Rating", Code: "rating", EnvironmentID: &place.env, SystemID: &place.system})
	if err != nil || *made.SystemID != place.system {
		t.Fatalf("a module of a system standing there: %v, %v", made, err)
	}
}

func TestOnlyModulesAreListedAsModulesAndOpenedAsOne(t *testing.T) {
	place := onePlace{env: uuid.New(), system: uuid.New()}
	svc := NewService(newMemRepo(), nil, nil, nil).WithPlaces(place)
	ctx := t.Context()
	if _, err := svc.Create(ctx, CreatePayload{Name: "Jira", Code: "jira"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, CreatePayload{Name: "Rating", Code: "rating", EnvironmentID: &place.env, SystemID: &place.system}); err != nil {
		t.Fatal(err)
	}

	mods, err := svc.Modules(ctx, &place.env, nil)
	if err != nil || len(mods) != 1 || mods[0].Code != "rating" {
		t.Fatalf("the modules of the environment are %v (%v)", mods, err)
	}
	if none, _ := svc.Modules(ctx, nil, new(uuid.New())); len(none) != 0 {
		t.Fatalf("another system has modules %v", none)
	}
	if _, _, err := svc.OpenModule(ctx, "jira"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("jira, no module, was opened as one: %v", err)
	}
	if _, _, err := svc.OpenModule(ctx, "rating"); err != nil {
		t.Fatalf("the module was not opened: %v", err)
	}
}
