// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sign_in_attempts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for SignInAttempt rows. Every
// method runs against the supplied bun.IDB so the caller controls the
// transaction.
type Repository interface {
	// Record inserts an attempt. Fills ID and At when unset.
	Record(ctx context.Context, db bun.IDB, a *SignInAttempt) error
	// List returns a tenant's attempts, most recent first, with a total
	// count.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, limit, offset int) ([]*SignInAttempt, int, error)
}

type repository struct{ now func() time.Time }

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository {
	return &repository{now: func() time.Time { return time.Now().UTC() }}
}

func (r *repository) Record(ctx context.Context, db bun.IDB, a *SignInAttempt) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	if a.At.IsZero() {
		a.At = r.now()
	}
	_, err := db.NewInsert().Model(a).Exec(ctx)
	return err
}

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, limit, offset int) ([]*SignInAttempt, int, error) {
	var rows []*SignInAttempt
	q := db.NewSelect().Model(&rows).Where("tenant_id = ?", tenantID).Order("at DESC")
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
