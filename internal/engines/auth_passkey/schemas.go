// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_passkey

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Subject identifies the signed-in user registering a passkey. The caller
// (transport) supplies it from the resolved session.
type Subject struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Username    string
	DisplayName string
}

// AuthSubject is the principal a successful passkey login authenticates —
// handed to the session ceremony, the same shape the other first factors
// return.
type AuthSubject struct {
	ID       uuid.UUID
	TenantID uuid.UUID
	Username string
}

// PasskeyInfo is one registered credential as the management UI sees it —
// never the public key, just identity + provenance.
type PasskeyInfo struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// StoredCredential is the engine's view of a persisted passkey row.
// Credential is the opaque go-webauthn Credential record (JSON); the store
// never interprets it.
type StoredCredential struct {
	ID           uuid.UUID
	TenantID     uuid.UUID
	SubjectID    uuid.UUID
	CredentialID []byte
	Credential   []byte
	Name         string
	CreatedAt    time.Time
	LastUsedAt   *time.Time
}

// CredentialStore is the narrow persistence port (inventory/passkeys wired
// behind it).
type CredentialStore interface {
	Create(ctx context.Context, c *StoredCredential) error
	ListBySubject(ctx context.Context, tenantID, subjectID uuid.UUID) ([]*StoredCredential, error)
	GetByCredentialID(ctx context.Context, credentialID []byte) (*StoredCredential, error)
	UpdateAfterLogin(ctx context.Context, id uuid.UUID, credential []byte, at time.Time) error
	Delete(ctx context.Context, tenantID, subjectID, id uuid.UUID) error
}

// DirectoryUser is the minimum identity the login ceremony needs to turn a
// resolved credential into a session subject.
type DirectoryUser struct {
	ID          uuid.UUID
	TenantID    uuid.UUID
	Username    string
	DisplayName string
}

// Users resolves a directory user by id — used at login to name the owner
// of the asserted credential (directory_users wired behind it).
type Users interface {
	ByID(ctx context.Context, tenantID, subjectID uuid.UUID) (*DirectoryUser, error)
}
