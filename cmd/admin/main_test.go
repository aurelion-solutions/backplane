// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users/peopletest"
)

func TestSetUserMakesTheFirstAdministratorOfAProduct(t *testing.T) {
	_, people := peopletest.New(map[string][]string{"atlas": {"admin", "viewer"}})
	created, err := setUser(context.Background(), people, directory_users.CreatePayload{
		Username: "admin", Email: "admin@example.com", Password: "correct horse battery", Roles: map[string]string{"atlas": "admin"},
	})
	if err != nil || !created {
		t.Fatalf("setUser = %v, %v; want created", created, err)
	}
	u, err := people.ByLogin(context.Background(), platformTenant, "admin")
	if err != nil || u.Status != directory_users.StatusActive || u.Roles["atlas"] != "admin" {
		t.Fatalf("got %+v, %v; want an active admin of Atlas in the platform tenant", u, err)
	}
}

func TestSetUserLetsALockedOutUserBackInWithoutASecondRow(t *testing.T) {
	dir, people := peopletest.New(nil)
	ctx := context.Background()
	old, err := people.Create(ctx, platformTenant, directory_users.CreatePayload{Username: "admin", Email: "admin@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	dir.Users[old.ID].Status = directory_users.StatusSuspended

	created, err := setUser(ctx, people, directory_users.CreatePayload{Username: "admin", Password: "a brand new password"})
	if err != nil || created {
		t.Fatalf("setUser = %v, %v; want the existing user updated", created, err)
	}
	u := dir.Users[old.ID]
	if len(dir.Users) != 1 || u.Status != directory_users.StatusActive || u.PasswordHash != "hash:a brand new password" || u.Email != "admin@example.com" {
		t.Fatalf("got %+v of %d", u, len(dir.Users))
	}
}

func TestReadPasswordRefusesAShortOne(t *testing.T) {
	if _, err := readPassword(strings.NewReader("short\n")); err == nil {
		t.Fatal("a 5-character password was accepted")
	}
	if p, err := readPassword(strings.NewReader("twelve chars!\n")); err != nil || p != "twelve chars!" {
		t.Fatalf("readPassword = %q, %v", p, err)
	}
}
