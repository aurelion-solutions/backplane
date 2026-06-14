// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login_tokens

import (
	"context"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for login tokens. Every method runs
// against the supplied bun.IDB so the caller controls the transaction.
type Repository interface {
	// Create inserts a freshly minted token.
	Create(ctx context.Context, db bun.IDB, t *LoginToken) error
	// Consume atomically deletes and returns the token for
	// (tenant_id, token_hash). Deletion IS the single-use guarantee: a
	// concurrent replay deletes zero rows and gets ErrNotFound. Expiry is
	// the engine's call.
	Consume(ctx context.Context, db bun.IDB, tenantID uuid.UUID, tokenHash string) (*LoginToken, error)
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) Create(ctx context.Context, db bun.IDB, t *LoginToken) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(t).Exec(ctx)
	return err
}

func (r *repository) Consume(ctx context.Context, db bun.IDB, tenantID uuid.UUID, tokenHash string) (*LoginToken, error) {
	t := new(LoginToken)
	res, err := db.NewDelete().
		Model(t).
		Where("tenant_id = ?", tenantID).
		Where("token_hash = ?", tokenHash).
		Returning("*").
		Exec(ctx)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrNotFound
	}
	return t, nil
}
