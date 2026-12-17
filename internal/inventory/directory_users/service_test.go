// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users/peopletest"
)

var (
	ctx    = context.Background()
	tenant = uuid.New()
	// products: Atlas and Mint, with their roles.
	products = map[string][]string{"atlas": {"admin", "viewer"}, "mint": {"admin", "viewer"}}
)

func add(t *testing.T, svc *directory_users.Service, in directory_users.CreatePayload) *directory_users.DirectoryUser {
	t.Helper()
	u, err := svc.Create(ctx, tenant, in)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func ptr[T any](v T) *T { return &v }

func TestAPersonWithNoPasswordIsInvitedAndSignsInWithTheirEmail(t *testing.T) {
	_, svc := peopletest.New(products)
	u := add(t, svc, directory_users.CreatePayload{
		Email: " Aigul@Example.com ", Roles: map[string]string{"atlas": "admin", "mint": "viewer"},
	})
	if u.Status != directory_users.StatusInvited || u.Username != "aigul@example.com" || u.Email != "aigul@example.com" {
		t.Fatalf("got %+v", u)
	}
	if u.Roles["atlas"] != "admin" || u.Roles["mint"] != "viewer" {
		t.Fatalf("roles = %v", u.Roles)
	}
	withPassword := add(t, svc, directory_users.CreatePayload{Email: "b@example.com", Password: "long enough"})
	if withPassword.Status != directory_users.StatusActive {
		t.Fatalf("status with a password = %s, want active", withPassword.Status)
	}
}

func TestNobodyTakesANameThatSignsAnotherIn(t *testing.T) {
	_, svc := peopletest.New(products)
	add(t, svc, directory_users.CreatePayload{Username: "aigul", Email: "aigul@example.com"})
	other := add(t, svc, directory_users.CreatePayload{Username: "dan", Email: "dan@example.com"})

	for name, in := range map[string]directory_users.CreatePayload{
		"the same email in another case":    {Username: "x", Email: "AIGUL@example.com"},
		"the same username in another case": {Username: "Aigul", Email: "x@example.com"},
		"another's email as one's username": {Username: "aigul@example.com", Email: "x@example.com"},
	} {
		if _, err := svc.Create(ctx, tenant, in); !errors.Is(err, directory_users.ErrNameTaken) {
			t.Errorf("%s: err = %v, want ErrNameTaken", name, err)
		}
	}
	if _, err := svc.Update(ctx, tenant, other.ID, directory_users.PatchPayload{Email: ptr("aigul@example.com")}); !errors.Is(err, directory_users.ErrNameTaken) {
		t.Errorf("a change to another's email: err = %v, want ErrNameTaken", err)
	}
}

func TestOnlyARoleTheProductDeclaresIsGiven(t *testing.T) {
	_, svc := peopletest.New(products)
	u := add(t, svc, directory_users.CreatePayload{Email: "a@example.com"})
	if _, err := svc.SetRole(ctx, tenant, u.ID, "atlas", "king"); !errors.Is(err, directory_users.ErrUnknownRole) {
		t.Errorf("an undeclared role: err = %v", err)
	}
	if _, err := svc.SetRole(ctx, tenant, u.ID, "nowhere", "admin"); !errors.Is(err, directory_users.ErrUnknownClient) {
		t.Errorf("an unknown product: err = %v", err)
	}
	if _, err := svc.SetRole(ctx, tenant, u.ID, "atlas", "viewer"); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.SetRole(ctx, tenant, u.ID, "atlas", "admin"); err != nil || got.Roles["atlas"] != "admin" {
		t.Fatalf("a second role = %v, %v; want it in place of the first", got, err)
	}
	if got, err := svc.RemoveRole(ctx, tenant, u.ID, "atlas"); err != nil || len(got.Roles) != 0 {
		t.Fatalf("after removal = %v, %v", got, err)
	}
}

func TestWhatChangesHowAPersonSignsInEndsTheirSignIns(t *testing.T) {
	for name, tc := range map[string]struct {
		patch directory_users.PatchPayload
		ends  bool
	}{
		"suspended":        {directory_users.PatchPayload{Suspended: ptr(true)}, true},
		"another password": {directory_users.PatchPayload{Password: ptr("another password")}, true},
		"another email":    {directory_users.PatchPayload{Email: ptr("new@example.com")}, true},
		"another name":     {directory_users.PatchPayload{DisplayName: ptr("Aigul S.")}, false},
		"the same email":   {directory_users.PatchPayload{Email: ptr("a@example.com")}, false},
	} {
		dir, svc := peopletest.New(products)
		u := add(t, svc, directory_users.CreatePayload{Email: "a@example.com", Password: "long enough"})
		if _, err := svc.Update(ctx, tenant, u.ID, tc.patch); err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(dir.Ended, u.ID); got != tc.ends {
			t.Errorf("%s: sign-ins ended = %v, want %v", name, got, tc.ends)
		}
	}
}

func TestOneLetBackInIsWhatTheyWereBefore(t *testing.T) {
	_, svc := peopletest.New(products)
	for want, in := range map[string]directory_users.CreatePayload{
		directory_users.StatusInvited: {Email: "never@example.com"},
		directory_users.StatusActive:  {Email: "was@example.com", Password: "long enough"},
	} {
		u := add(t, svc, in)
		for _, suspended := range []bool{true, false} {
			var err error
			if u, err = svc.Update(ctx, tenant, u.ID, directory_users.PatchPayload{Suspended: &suspended}); err != nil {
				t.Fatal(err)
			}
		}
		if u.Status != want {
			t.Errorf("%s is %s after being let back in, want %s", in.Email, u.Status, want)
		}
	}
}

func TestANewEmailIsWhatOneSignsInWith(t *testing.T) {
	_, svc := peopletest.New(products)
	byEmail := add(t, svc, directory_users.CreatePayload{Email: "old@example.com"})
	byName := add(t, svc, directory_users.CreatePayload{Username: "dan", Email: "dan@example.com"})
	a, err := svc.Update(ctx, tenant, byEmail.ID, directory_users.PatchPayload{Email: ptr("new@example.com")})
	if err != nil || a.Username != "new@example.com" {
		t.Errorf("username = %v, %v; want the new email", a, err)
	}
	b, err := svc.Update(ctx, tenant, byName.ID, directory_users.PatchPayload{Email: ptr("d@example.com")})
	if err != nil || b.Username != "dan" {
		t.Errorf("username = %v, %v; want it left alone", b, err)
	}
}
