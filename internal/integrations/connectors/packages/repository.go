// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package packages

import (
	"context"
	"database/sql"
	"errors"

	"github.com/uptrace/bun"
)

// Repository keeps packages.
type Repository interface {
	// Add keeps a package with its content; one already kept under the
	// same hash is left as it is.
	Add(ctx context.Context, p *Package, content []byte) error
	// Get returns the package with that hash or ErrPackageNotFound.
	Get(ctx context.Context, sha256 string) (*Package, error)
	// List returns every package, newest first. Always a non-nil slice.
	List(ctx context.Context) ([]*Package, error)
	// Content returns the content of the package with that hash or
	// ErrPackageNotFound.
	Content(ctx context.Context, sha256 string) ([]byte, error)
	// Delete removes the package with that hash or returns ErrPackageNotFound.
	Delete(ctx context.Context, sha256 string) error
}

// BunRepository is the production implementation backed by bun + Postgres.
type BunRepository struct {
	db *bun.DB
}

// NewBunRepository constructs a BunRepository bound to db.
func NewBunRepository(db *bun.DB) *BunRepository {
	return &BunRepository{db: db}
}

// Add keeps p and its content, unless the hash is kept already.
func (r *BunRepository) Add(ctx context.Context, p *Package, content []byte) error {
	_, err := r.db.NewRaw(
		"INSERT INTO connector_packages (sha256, name, size, content, added_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (sha256) DO NOTHING",
		p.SHA256, p.Name, p.Size, content, p.AddedAt,
	).Exec(ctx)
	return err
}

// Get returns the package with that hash or ErrPackageNotFound.
func (r *BunRepository) Get(ctx context.Context, sha256 string) (*Package, error) {
	p := new(Package)
	if err := r.db.NewSelect().Model(p).Where("sha256 = ?", sha256).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrPackageNotFound
		}
		return nil, err
	}
	return p, nil
}

// List returns every package, newest first.
func (r *BunRepository) List(ctx context.Context) ([]*Package, error) {
	out := []*Package{}
	if err := r.db.NewSelect().Model(&out).Order("added_at DESC", "sha256").Scan(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// Content returns the content kept under that hash or ErrPackageNotFound.
func (r *BunRepository) Content(ctx context.Context, sha256 string) ([]byte, error) {
	var content []byte
	err := r.db.NewRaw("SELECT content FROM connector_packages WHERE sha256 = ?", sha256).Scan(ctx, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrPackageNotFound
	}
	return content, err
}

// Delete removes the package with that hash.
func (r *BunRepository) Delete(ctx context.Context, sha256 string) error {
	res, err := r.db.NewDelete().Model((*Package)(nil)).Where("sha256 = ?", sha256).Exec(ctx)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrPackageNotFound
	}
	return nil
}
