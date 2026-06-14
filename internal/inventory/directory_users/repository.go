// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for DirectoryUser rows. Every
// method runs against the supplied bun.IDB so the caller controls the
// transaction.
type Repository interface {
	// GetByUsername resolves a user by natural key. Returns ErrNotFound
	// when no row matches.
	GetByUsername(ctx context.Context, db bun.IDB, tenantID uuid.UUID, username string) (*DirectoryUser, error)
	// GetByEmail resolves a user by email (case-insensitive) — the
	// passwordless-login lookup. Returns ErrNotFound when no row matches.
	GetByEmail(ctx context.Context, db bun.IDB, tenantID uuid.UUID, email string) (*DirectoryUser, error)
	// GetByID resolves a user by primary key — the passkey-login lookup
	// (a discoverable assertion resolves to a subject id). Returns
	// ErrNotFound when no row matches.
	GetByID(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*DirectoryUser, error)
	// Create inserts a new user.
	Create(ctx context.Context, db bun.IDB, u *DirectoryUser) error
	// List returns a tenant's users, newest first, with a total count.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, limit, offset int) ([]*DirectoryUser, int, error)
	// UpdatePasswordHash re-stores a user's password hash — the write half
	// of lazy credential migration (an imported user's PBKDF2 hash becomes
	// bcrypt on first login). Status is left untouched.
	UpdatePasswordHash(ctx context.Context, db bun.IDB, id uuid.UUID, hash string) error
	// SetCredential stores a user-chosen password hash AND activates the
	// account in one write — a passwordless / invited user who sets a
	// password becomes able to sign in with it.
	SetCredential(ctx context.Context, db bun.IDB, id uuid.UUID, hash string) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) GetByUsername(ctx context.Context, db bun.IDB, tenantID uuid.UUID, username string) (*DirectoryUser, error) {
	u := new(DirectoryUser)
	err := db.NewSelect().
		Model(u).
		Where("tenant_id = ?", tenantID).
		Where("username = ?", username).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (r *repository) GetByEmail(ctx context.Context, db bun.IDB, tenantID uuid.UUID, email string) (*DirectoryUser, error) {
	u := new(DirectoryUser)
	err := db.NewSelect().
		Model(u).
		Where("tenant_id = ?", tenantID).
		Where("LOWER(email) = LOWER(?)", email).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (r *repository) GetByID(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*DirectoryUser, error) {
	u := new(DirectoryUser)
	err := db.NewSelect().
		Model(u).
		Where("tenant_id = ?", tenantID).
		Where("id = ?", id).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return u, nil
}

func (r *repository) Create(ctx context.Context, db bun.IDB, u *DirectoryUser) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(u).Exec(ctx)
	return err
}

func (r *repository) UpdatePasswordHash(ctx context.Context, db bun.IDB, id uuid.UUID, hash string) error {
	_, err := db.NewUpdate().
		Model((*DirectoryUser)(nil)).
		Set("password_hash = ?", hash).
		Set("updated_at = ?", time.Now()).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *repository) SetCredential(ctx context.Context, db bun.IDB, id uuid.UUID, hash string) error {
	_, err := db.NewUpdate().
		Model((*DirectoryUser)(nil)).
		Set("password_hash = ?", hash).
		Set("status = ?", StatusActive).
		Set("updated_at = ?", time.Now()).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, limit, offset int) ([]*DirectoryUser, int, error) {
	var rows []*DirectoryUser
	q := db.NewSelect().Model(&rows).Where("tenant_id = ?", tenantID).Order("created_at DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	if offset > 0 {
		q = q.Offset(offset)
	}
	total, err := q.ScanAndCount(ctx)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}
