// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sessions

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for Session rows. Every method
// runs against the supplied bun.IDB so the caller controls the
// transaction.
type Repository interface {
	// Create inserts a new session.
	Create(ctx context.Context, db bun.IDB, s *Session) error
	// GetByTokenHash resolves a session by (tenant_id, token_hash).
	// Returns ErrNotFound when no row matches. It does NOT filter on
	// revoked/expired — the engine applies those rules so it can
	// distinguish "unknown" from "expired".
	GetByTokenHash(ctx context.Context, db bun.IDB, tenantID uuid.UUID, tokenHash string) (*Session, error)
	// GetByID resolves a session by (tenant_id, id) — the admin revoke
	// path, which has the id, not the token. Returns ErrNotFound when no
	// row matches.
	GetByID(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*Session, error)
	// Touch advances last_seen_at (idle-timeout clock).
	Touch(ctx context.Context, db bun.IDB, id uuid.UUID, lastSeen time.Time) error
	// Revoke marks a session dead.
	Revoke(ctx context.Context, db bun.IDB, id uuid.UUID, revokedAt time.Time) error
	// RevokeBySubject marks every live session of a subject dead.
	RevokeBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, at time.Time) error
	// ListActiveBySubject returns a subject's live sessions (not revoked,
	// not past expires_at), newest first.
	ListActiveBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, now time.Time) ([]*Session, error)
	// ListActiveByTenant returns all of a tenant's live sessions, newest
	// first, with a total count — the admin "active sessions" view.
	ListActiveByTenant(ctx context.Context, db bun.IDB, tenantID uuid.UUID, now time.Time, limit, offset int) ([]*Session, int, error)
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) Create(ctx context.Context, db bun.IDB, s *Session) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(s).Exec(ctx)
	return err
}

func (r *repository) GetByTokenHash(ctx context.Context, db bun.IDB, tenantID uuid.UUID, tokenHash string) (*Session, error) {
	s := new(Session)
	err := db.NewSelect().
		Model(s).
		Where("tenant_id = ?", tenantID).
		Where("token_hash = ?", tokenHash).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s, nil
}

func (r *repository) GetByID(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*Session, error) {
	s := new(Session)
	err := db.NewSelect().
		Model(s).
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
	return s, nil
}

func (r *repository) Touch(ctx context.Context, db bun.IDB, id uuid.UUID, lastSeen time.Time) error {
	_, err := db.NewUpdate().
		Model((*Session)(nil)).
		Set("last_seen_at = ?", lastSeen).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *repository) Revoke(ctx context.Context, db bun.IDB, id uuid.UUID, revokedAt time.Time) error {
	_, err := db.NewUpdate().
		Model((*Session)(nil)).
		Set("revoked_at = ?", revokedAt).
		Where("id = ?", id).
		Where("revoked_at IS NULL").
		Exec(ctx)
	return err
}

func (r *repository) RevokeBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, at time.Time) error {
	_, err := db.NewUpdate().
		Model((*Session)(nil)).
		Set("revoked_at = ?", at).
		Where("tenant_id = ?", tenantID).
		Where("subject_id = ?", subjectID).
		Where("revoked_at IS NULL").
		Exec(ctx)
	return err
}

func (r *repository) ListActiveBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, now time.Time) ([]*Session, error) {
	var rows []*Session
	err := db.NewSelect().
		Model(&rows).
		Where("tenant_id = ?", tenantID).
		Where("subject_id = ?", subjectID).
		Where("revoked_at IS NULL").
		Where("expires_at > ?", now).
		Order("created_at DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *repository) ListActiveByTenant(ctx context.Context, db bun.IDB, tenantID uuid.UUID, now time.Time, limit, offset int) ([]*Session, int, error) {
	var rows []*Session
	q := db.NewSelect().
		Model(&rows).
		Where("tenant_id = ?", tenantID).
		Where("revoked_at IS NULL").
		Where("expires_at > ?", now).
		Order("created_at DESC")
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
