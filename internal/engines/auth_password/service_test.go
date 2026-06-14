// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
)

type fakeStore struct{ u *User }

func (f fakeStore) Lookup(_ context.Context, _ uuid.UUID, username string) (*User, error) {
	if f.u != nil && f.u.Username == username {
		return f.u, nil
	}
	return nil, errors.New("not found")
}

func demoUser(t *testing.T, tenant uuid.UUID, status string) *User {
	t.Helper()
	hash, err := HashPassword("s3cret")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	return &User{
		TenantID:     tenant,
		Username:     "alex",
		Email:        "alex@example.com",
		DisplayName:  "Alex",
		PasswordHash: hash,
		Status:       status,
	}
}

func TestAuthenticateSuccess(t *testing.T) {
	tenant := uuid.New()
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusActive)}, nil, nil)
	sub, err := svc.Authenticate(context.Background(), Request{
		TenantID: tenant, Username: "alex", Password: "s3cret",
	})
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if sub.Username != "alex" || sub.TenantID != tenant || sub.Email != "alex@example.com" {
		t.Fatalf("subject = %+v", sub)
	}
}

func TestWrongPassword(t *testing.T) {
	tenant := uuid.New()
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusActive)}, nil, nil)
	if _, err := svc.Authenticate(context.Background(), Request{
		TenantID: tenant, Username: "alex", Password: "nope",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}

func TestUnknownUser(t *testing.T) {
	tenant := uuid.New()
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusActive)}, nil, nil)
	if _, err := svc.Authenticate(context.Background(), Request{
		TenantID: tenant, Username: "ghost", Password: "s3cret",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
}

func TestSuspendedUserCannotSignIn(t *testing.T) {
	tenant := uuid.New()
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusSuspendedForTest)}, nil, nil)
	if _, err := svc.Authenticate(context.Background(), Request{
		TenantID: tenant, Username: "alex", Password: "s3cret",
	}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials (suspended)", err)
	}
}

// StatusSuspendedForTest is a non-active status; the engine only treats
// StatusActive as signable.
const StatusSuspendedForTest = "suspended"
