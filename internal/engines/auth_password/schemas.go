// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_password

import "github.com/google/uuid"

// Status values mirrored from inventory/directory_users — kept
// engine-local so the engine does not import inventory.
const (
	StatusActive    = "active"
	StatusSuspended = "suspended"
)

// User is the engine's view of a directory user, returned by the
// UserStore port. Decoupled from the inventory row.
type User struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	Username     string
	Email        string
	DisplayName  string
	PasswordHash string
	Status       string
}

// Request is a first-factor authentication attempt.
type Request struct {
	TenantID uuid.UUID
	Username string
	Password string
}

// SetPasswordRequest is a user-initiated credential set / change. The
// caller has already authenticated the session; this carries the chosen
// identity plus the passwords.
type SetPasswordRequest struct {
	TenantID uuid.UUID
	Username string
	// CurrentPassword is verified only when the user already has a
	// password (a change). A passwordless / invited user leaves it empty.
	CurrentPassword string
	NewPassword     string
}

// Subject is the authenticated principal-to-be. It is an authentication
// assertion, not a token — the AS / ceremony turns it into one. UserID is
// the directory user's stable id, which the session ceremony binds the
// session to (and a future token uses as its subject).
type Subject struct {
	UserID      uuid.UUID
	TenantID    uuid.UUID
	Username    string
	Email       string
	DisplayName string
}
