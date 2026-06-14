// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

type fakeSetter struct {
	called bool
	userID uuid.UUID
	hash   string
}

func (s *fakeSetter) SetCredential(_ context.Context, userID uuid.UUID, hash string) error {
	s.called = true
	s.userID = userID
	s.hash = hash
	return nil
}

func passwordlessUser(tenant uuid.UUID) *User {
	return &User{
		ID:           uuid.New(),
		TenantID:     tenant,
		Username:     "invitee",
		Email:        "invitee@example.com",
		PasswordHash: "", // invited / passwordless — the case we fix
		Status:       "invited",
	}
}

func TestSetPassword_PasswordlessUserSetsOne(t *testing.T) {
	tenant := uuid.New()
	u := passwordlessUser(tenant)
	setter := &fakeSetter{}
	svc := NewService(fakeStore{u: u}, nil, setter)

	err := svc.SetPassword(context.Background(), SetPasswordRequest{
		TenantID: tenant, Username: "invitee", NewPassword: "fresh-pass-1",
	})
	if err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	if !setter.called {
		t.Fatal("setter not invoked")
	}
	if setter.userID != u.ID {
		t.Errorf("setter got userID %v, want %v", setter.userID, u.ID)
	}
	if bcrypt.CompareHashAndPassword([]byte(setter.hash), []byte("fresh-pass-1")) != nil {
		t.Error("stored hash does not verify the new password")
	}
}

func TestSetPassword_ChangeRequiresCurrent(t *testing.T) {
	tenant := uuid.New()
	setter := &fakeSetter{}
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusActive)}, nil, setter)

	// Wrong current password → rejected, nothing written.
	err := svc.SetPassword(context.Background(), SetPasswordRequest{
		TenantID: tenant, Username: "alex",
		CurrentPassword: "wrong", NewPassword: "new-pass-9",
	})
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
	if setter.called {
		t.Error("setter must not run when the current password is wrong")
	}

	// Correct current password → succeeds.
	if err := svc.SetPassword(context.Background(), SetPasswordRequest{
		TenantID: tenant, Username: "alex",
		CurrentPassword: "s3cret", NewPassword: "new-pass-9",
	}); err != nil {
		t.Fatalf("SetPassword with correct current: %v", err)
	}
	if !setter.called {
		t.Fatal("setter not invoked on a valid change")
	}
}

func TestSetPassword_WeakRejected(t *testing.T) {
	tenant := uuid.New()
	setter := &fakeSetter{}
	svc := NewService(fakeStore{u: passwordlessUser(tenant)}, nil, setter)
	err := svc.SetPassword(context.Background(), SetPasswordRequest{
		TenantID: tenant, Username: "invitee", NewPassword: "short",
	})
	if !errors.Is(err, ErrWeakPassword) {
		t.Fatalf("err = %v, want ErrWeakPassword", err)
	}
	if setter.called {
		t.Error("setter must not run for a weak password")
	}
}

func TestSetPassword_SuspendedRejected(t *testing.T) {
	tenant := uuid.New()
	setter := &fakeSetter{}
	svc := NewService(fakeStore{u: demoUser(t, tenant, StatusSuspended)}, nil, setter)
	err := svc.SetPassword(context.Background(), SetPasswordRequest{
		TenantID: tenant, Username: "alex",
		CurrentPassword: "s3cret", NewPassword: "new-pass-9",
	})
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v, want ErrInvalidCredentials", err)
	}
	if setter.called {
		t.Error("setter must not run for a suspended account")
	}
}

func TestSetPassword_NilSetterUnavailable(t *testing.T) {
	tenant := uuid.New()
	svc := NewService(fakeStore{u: passwordlessUser(tenant)}, nil, nil)
	err := svc.SetPassword(context.Background(), SetPasswordRequest{
		TenantID: tenant, Username: "invitee", NewPassword: "fresh-pass-1",
	})
	if !errors.Is(err, ErrPasswordUnavailable) {
		t.Fatalf("err = %v, want ErrPasswordUnavailable", err)
	}
}

func TestHasPassword(t *testing.T) {
	tenant := uuid.New()
	withPw := NewService(fakeStore{u: demoUser(t, tenant, StatusActive)}, nil, nil)
	if has, _ := withPw.HasPassword(context.Background(), tenant, "alex"); !has {
		t.Error("HasPassword = false for a user with a password")
	}
	without := NewService(fakeStore{u: passwordlessUser(tenant)}, nil, nil)
	if has, _ := without.HasPassword(context.Background(), tenant, "invitee"); has {
		t.Error("HasPassword = true for a passwordless user")
	}
	// Unknown user → false, no error (no enumeration).
	if has, err := without.HasPassword(context.Background(), tenant, "ghost"); has || err != nil {
		t.Errorf("unknown user: has=%v err=%v, want false/nil", has, err)
	}
}
