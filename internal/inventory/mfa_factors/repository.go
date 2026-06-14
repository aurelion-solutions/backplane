// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mfa_factors

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for MFA factors. Every method runs
// against the supplied bun.IDB so the caller controls the transaction.
type Repository interface {
	// Upsert stores a freshly enrolled (pending) factor, replacing any
	// existing factor of the same type for the subject — re-enrolling resets
	// to pending until a code confirms it.
	Upsert(ctx context.Context, db bun.IDB, f *MFAFactor) error
	// GetBySubject returns the subject's factor of a type, any status.
	GetBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ string) (*MFAFactor, error)
	// GetActive returns the subject's active factor of a type (the one used
	// at login). ErrNotFound when there is none / it is still pending.
	GetActive(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ string) (*MFAFactor, error)
	// Activate flips a pending factor to active.
	Activate(ctx context.Context, db bun.IDB, id uuid.UUID, confirmedAt time.Time) error
	// TouchLastUsed records a successful verification (replay/audit signal).
	TouchLastUsed(ctx context.Context, db bun.IDB, id uuid.UUID, at time.Time) error
	// Delete removes a subject's factor of a type (disable MFA).
	Delete(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ string) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) Upsert(ctx context.Context, db bun.IDB, f *MFAFactor) error {
	if f.ID == uuid.Nil {
		f.ID = uuid.New()
	}
	_, err := db.NewInsert().
		Model(f).
		On("CONFLICT (tenant_id, subject_id, type) DO UPDATE").
		Set("secret_sealed = EXCLUDED.secret_sealed").
		Set("status = EXCLUDED.status").
		Set("created_at = EXCLUDED.created_at").
		Set("confirmed_at = NULL").
		Set("last_used_at = NULL").
		Exec(ctx)
	return err
}

func (r *repository) GetBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ string) (*MFAFactor, error) {
	return scanOne(ctx, db, tenantID, subjectID, typ, "")
}

func (r *repository) GetActive(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ string) (*MFAFactor, error) {
	return scanOne(ctx, db, tenantID, subjectID, typ, StatusActive)
}

func scanOne(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ, status string) (*MFAFactor, error) {
	f := new(MFAFactor)
	q := db.NewSelect().
		Model(f).
		Where("tenant_id = ?", tenantID).
		Where("subject_id = ?", subjectID).
		Where("type = ?", typ)
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if err := q.Limit(1).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return f, nil
}

func (r *repository) Activate(ctx context.Context, db bun.IDB, id uuid.UUID, confirmedAt time.Time) error {
	_, err := db.NewUpdate().
		Model((*MFAFactor)(nil)).
		Set("status = ?", StatusActive).
		Set("confirmed_at = ?", confirmedAt).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *repository) TouchLastUsed(ctx context.Context, db bun.IDB, id uuid.UUID, at time.Time) error {
	_, err := db.NewUpdate().
		Model((*MFAFactor)(nil)).
		Set("last_used_at = ?", at).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *repository) Delete(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID, typ string) error {
	_, err := db.NewDelete().
		Model((*MFAFactor)(nil)).
		Where("tenant_id = ?", tenantID).
		Where("subject_id = ?", subjectID).
		Where("type = ?", typ).
		Exec(ctx)
	return err
}
