// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package passkeys

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for passkey rows. Every method
// runs against the supplied bun.IDB so the caller controls the transaction.
type Repository interface {
	// Create inserts a freshly registered credential. A duplicate
	// credential_id (re-registering the same authenticator) is a unique
	// violation surfaced as an error.
	Create(ctx context.Context, db bun.IDB, p *Passkey) error
	// ListBySubject returns a user's credentials, newest first.
	ListBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID) ([]*Passkey, error)
	// GetByCredentialID resolves a credential (and its owner) from the raw
	// credential ID — the discoverable-login lookup. ErrNotFound when none.
	GetByCredentialID(ctx context.Context, db bun.IDB, credentialID []byte) (*Passkey, error)
	// UpdateAfterLogin persists the post-assertion credential record (new
	// sign count) and stamps last_used_at.
	UpdateAfterLogin(ctx context.Context, db bun.IDB, id uuid.UUID, credential json.RawMessage, at time.Time) error
	// Delete removes a user's credential by id. ErrNotFound when no row
	// matched (so a caller cannot delete another user's passkey).
	Delete(ctx context.Context, db bun.IDB, tenantID, subjectID, id uuid.UUID) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) Create(ctx context.Context, db bun.IDB, p *Passkey) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(p).Exec(ctx)
	return err
}

func (r *repository) ListBySubject(ctx context.Context, db bun.IDB, tenantID, subjectID uuid.UUID) ([]*Passkey, error) {
	var rows []*Passkey
	err := db.NewSelect().
		Model(&rows).
		Where("tenant_id = ?", tenantID).
		Where("subject_id = ?", subjectID).
		Order("created_at DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *repository) GetByCredentialID(ctx context.Context, db bun.IDB, credentialID []byte) (*Passkey, error) {
	p := new(Passkey)
	err := db.NewSelect().
		Model(p).
		Where("credential_id = ?", credentialID).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return p, nil
}

func (r *repository) UpdateAfterLogin(ctx context.Context, db bun.IDB, id uuid.UUID, credential json.RawMessage, at time.Time) error {
	_, err := db.NewUpdate().
		Model((*Passkey)(nil)).
		Set("credential = ?", credential).
		Set("last_used_at = ?", at).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

func (r *repository) Delete(ctx context.Context, db bun.IDB, tenantID, subjectID, id uuid.UUID) error {
	res, err := db.NewDelete().
		Model((*Passkey)(nil)).
		Where("id = ?", id).
		Where("tenant_id = ?", tenantID).
		Where("subject_id = ?", subjectID).
		Exec(ctx)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
