// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import (
	"context"

	"github.com/uptrace/bun"
)

// Repository is the persistence contract of the slice.
type Repository interface {
	// Keep stores messages inside db — a step's transaction — in the
	// order given; one already kept is left as it is. It returns how
	// many were new.
	Keep(ctx context.Context, db bun.IDB, messages []*Message) (int, error)
	// List returns the messages kept after seq, oldest first.
	List(ctx context.Context, after int64, limit int) ([]*Message, error)
}

// BunRepository is the Postgres-backed Repository.
type BunRepository struct {
	db *bun.DB
}

// NewBunRepository builds a Repository on top of db. A repository that
// only keeps, inside a transaction handed to Keep, may be given nil.
func NewBunRepository(db *bun.DB) *BunRepository {
	return &BunRepository{db: db}
}

// Keep implements Repository.
func (r *BunRepository) Keep(ctx context.Context, db bun.IDB, messages []*Message) (int, error) {
	kept := 0
	for _, m := range messages {
		res, err := db.NewInsert().Model(m).ExcludeColumn("seq").On("CONFLICT (id) DO NOTHING").Exec(ctx)
		if err != nil {
			return kept, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			kept++
		}
	}
	return kept, nil
}

// List implements Repository. Always a non-nil slice.
func (r *BunRepository) List(ctx context.Context, after int64, limit int) ([]*Message, error) {
	out := []*Message{}
	err := r.db.NewSelect().Model(&out).Where("seq > ?", after).Order("seq ASC").Limit(limit).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return out, nil
}
