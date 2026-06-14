// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import (
	"context"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// dummyHash is a valid bcrypt hash of a throwaway value. When the user
// is not found we still run a bcrypt comparison against it so the
// unknown-user path costs the same wall-clock time as the wrong-password
// path — no timing oracle for account existence.
const dummyHash = "$2a$10$mx8lBZIy8cBs4HgyAtU/puCBywRxVjLDT7cnzHNBI6VCJrUrjqXr."

// UserStore is the narrow port the engine reads users through. The
// composition root wires the inventory/directory_users repository behind
// it, keeping the engine free of inventory / bun imports.
type UserStore interface {
	Lookup(ctx context.Context, tenantID uuid.UUID, username string) (*User, error)
}

// Rehasher upgrades a verified legacy password hash to bcrypt — the write
// half of lazy credential migration. Optional: a nil Rehasher disables the
// upgrade (login still succeeds; the legacy hash stays). It must NOT touch
// account status (an already-active user is just changing hash format).
type Rehasher interface {
	UpgradeHash(ctx context.Context, userID uuid.UUID, newHash string) error
}

// CredentialSetter persists a user-chosen password and activates the
// account — an invited / passwordless user who sets a password becomes
// active so they can sign in with it. Optional: a nil setter disables
// SetPassword.
type CredentialSetter interface {
	SetCredential(ctx context.Context, userID uuid.UUID, newHash string) error
}

// Service verifies first-factor passwords and manages the password
// credential. Stateless beyond its dependencies and safe for concurrent use.
type Service struct {
	users    UserStore
	rehasher Rehasher
	setter   CredentialSetter
}

// NewService wires the engine. rehasher may be nil (no lazy-migration);
// setter may be nil (SetPassword disabled).
func NewService(users UserStore, rehasher Rehasher, setter CredentialSetter) *Service {
	return &Service{users: users, rehasher: rehasher, setter: setter}
}

// Authenticate verifies username + password and returns the
// authenticated subject. Every failure collapses to
// ErrInvalidCredentials.
func (s *Service) Authenticate(ctx context.Context, req Request) (*Subject, error) {
	u, err := s.users.Lookup(ctx, req.TenantID, req.Username)
	if err != nil || u == nil {
		// Equalise timing with the wrong-password path.
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(req.Password))
		return nil, ErrInvalidCredentials
	}
	if u.Status != StatusActive || u.PasswordHash == "" {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(req.Password))
		return nil, ErrInvalidCredentials
	}
	ok, needsRehash := verifyPassword(u.PasswordHash, req.Password)
	if !ok {
		return nil, ErrInvalidCredentials
	}
	if needsRehash {
		// Lazy migration: a Keycloak-imported PBKDF2 hash just verified, so
		// re-store it as bcrypt. Best-effort — a failure never fails login.
		s.maybeRehash(ctx, u.ID, req.Password)
	}
	return &Subject{
		UserID:      u.ID,
		TenantID:    u.TenantID,
		Username:    u.Username,
		Email:       u.Email,
		DisplayName: u.DisplayName,
	}, nil
}

func (s *Service) maybeRehash(ctx context.Context, userID uuid.UUID, password string) {
	if s.rehasher == nil {
		return
	}
	h, err := HashPassword(password)
	if err != nil {
		return
	}
	_ = s.rehasher.UpgradeHash(ctx, userID, h)
}

// HashPassword produces a bcrypt hash for storing a new / changed
// password. Used by user-provisioning paths, not by Authenticate.
func HashPassword(plain string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// MinPasswordLength is the floor SetPassword enforces on a new password.
const MinPasswordLength = 8

// HasPassword reports whether the user currently has a password set. The
// UI uses it to choose between "set a password" (passwordless / invited)
// and "change password" (the current one must then be proven). An unknown
// user reports false rather than erroring — no enumeration.
func (s *Service) HasPassword(ctx context.Context, tenantID uuid.UUID, username string) (bool, error) {
	u, err := s.users.Lookup(ctx, tenantID, username)
	if err != nil || u == nil {
		return false, nil
	}
	return u.PasswordHash != "", nil
}

// SetPassword sets or changes the signed-in user's password. When the user
// already has one, CurrentPassword must verify — a hijacked session alone
// must not silently overwrite a known credential. A passwordless / invited
// user sets one with no current password and is activated in the same
// write, so they can then sign in with it.
//
// The caller is responsible for having authenticated the session that
// identifies (TenantID, Username); this method does not check a session.
func (s *Service) SetPassword(ctx context.Context, req SetPasswordRequest) error {
	if s.setter == nil {
		return ErrPasswordUnavailable
	}
	if len(req.NewPassword) < MinPasswordLength {
		return ErrWeakPassword
	}
	u, err := s.users.Lookup(ctx, req.TenantID, req.Username)
	if err != nil || u == nil {
		return ErrInvalidCredentials
	}
	if u.Status == StatusSuspended {
		// A suspended account must not self-serve a new credential.
		return ErrInvalidCredentials
	}
	if u.PasswordHash != "" {
		if ok, _ := verifyPassword(u.PasswordHash, req.CurrentPassword); !ok {
			return ErrInvalidCredentials
		}
	}
	h, err := HashPassword(req.NewPassword)
	if err != nil {
		return err
	}
	return s.setter.SetCredential(ctx, u.ID, h)
}
