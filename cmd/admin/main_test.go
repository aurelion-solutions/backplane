// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"golang.org/x/crypto/bcrypt"
)

// memRepo keeps users in memory; SetCredential activates, as the real one does.
type memRepo struct {
	directory_users.Repository
	users map[string]*directory_users.DirectoryUser
}

func (m *memRepo) GetByUsername(_ context.Context, _ bun.IDB, tenant uuid.UUID, username string) (*directory_users.DirectoryUser, error) {
	if u, ok := m.users[username]; ok && u.TenantID == tenant {
		return u, nil
	}
	return nil, directory_users.ErrNotFound
}

func (m *memRepo) Create(_ context.Context, _ bun.IDB, u *directory_users.DirectoryUser) error {
	u.ID = uuid.New()
	m.users[u.Username] = u
	return nil
}

func (m *memRepo) SetCredential(_ context.Context, _ bun.IDB, id uuid.UUID, hash string) error {
	for _, u := range m.users {
		if u.ID == id {
			u.PasswordHash, u.Status = hash, directory_users.StatusActive
		}
	}
	return nil
}

func signsIn(u *directory_users.DirectoryUser, password string) bool {
	return u.Status == directory_users.StatusActive &&
		bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
}

func TestSetUserCreatesAnActiveUserInThePlatformTenant(t *testing.T) {
	repo := &memRepo{users: map[string]*directory_users.DirectoryUser{}}
	created, err := setUser(context.Background(), nil, repo, userSpec{Username: "admin", Password: "correct horse battery"})
	if err != nil || !created {
		t.Fatalf("setUser = %v, %v; want created", created, err)
	}
	u := repo.users["admin"]
	if u.TenantID != platformTenant || !signsIn(u, "correct horse battery") {
		t.Fatalf("user %+v cannot sign in to the platform tenant with the given password", u)
	}
}

func TestSetUserGivesALockedOutUserANewPasswordWithoutASecondRow(t *testing.T) {
	old := &directory_users.DirectoryUser{ID: uuid.New(), TenantID: platformTenant, Username: "admin", Status: directory_users.StatusSuspended}
	repo := &memRepo{users: map[string]*directory_users.DirectoryUser{"admin": old}}
	created, err := setUser(context.Background(), nil, repo, userSpec{Username: "admin", Password: "a brand new password"})
	if err != nil || created {
		t.Fatalf("setUser = %v, %v; want the existing user updated", created, err)
	}
	if len(repo.users) != 1 || !signsIn(old, "a brand new password") {
		t.Fatalf("the existing user did not get the new password and stay the only one: %+v", repo.users)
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
