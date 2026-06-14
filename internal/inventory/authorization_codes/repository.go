// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package authorization_codes

import (
	"context"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for authorization codes. Every
// method runs against the supplied bun.IDB so the caller controls the
// transaction.
type Repository interface {
	// Create inserts a freshly minted code.
	Create(ctx context.Context, db bun.IDB, c *AuthorizationCode) error
	// Consume atomically deletes and returns the code for
	// (tenant_id, code_hash). Deletion IS the single-use guarantee: a
	// concurrent replay of the same code deletes zero rows and gets
	// ErrNotFound. Expiry is the engine's call — Consume returns the row
	// regardless of ExpiresAt.
	Consume(ctx context.Context, db bun.IDB, tenantID uuid.UUID, codeHash string) (*AuthorizationCode, error)
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) Create(ctx context.Context, db bun.IDB, c *AuthorizationCode) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(c).Exec(ctx)
	return err
}

func (r *repository) Consume(ctx context.Context, db bun.IDB, tenantID uuid.UUID, codeHash string) (*AuthorizationCode, error) {
	c := new(AuthorizationCode)
	res, err := db.NewDelete().
		Model(c).
		Where("tenant_id = ?", tenantID).
		Where("code_hash = ?", codeHash).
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
	return c, nil
}
