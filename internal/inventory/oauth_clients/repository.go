// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth_clients

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

// Repository is the persistence boundary for OAuthClient rows. Every
// method runs against the supplied bun.IDB so the caller controls the
// transaction.
type Repository interface {
	// GetByClientID resolves an ACTIVE client by its natural key. A removed
	// (deactivated) client is treated as absent so it cannot authenticate.
	// Returns ErrNotFound when no active row matches.
	GetByClientID(ctx context.Context, db bun.IDB, tenantID uuid.UUID, clientID string) (*OAuthClient, error)
	// Create inserts a new client.
	Create(ctx context.Context, db bun.IDB, c *OAuthClient) error
	// List returns a tenant's active clients, newest first, with a count.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, limit, offset int) ([]*OAuthClient, int, error)
	// Upsert inserts or updates a cartridge-managed client by natural key
	// (tenant_id, client_id), reactivating it and clearing removed_at — the
	// insert / update / resurrect path for the sync loop.
	Upsert(ctx context.Context, db bun.IDB, c *OAuthClient) error
	// ListActiveManaged returns every active cartridge-managed client (any
	// cartridge). The sync loop deactivates those no cartridge still declares —
	// covering a client removed from a cartridge AND a whole cartridge deleted.
	ListActiveManaged(ctx context.Context, db bun.IDB) ([]*OAuthClient, error)
	// MarkRemoved deactivates a client that has left its cartridge.
	MarkRemoved(ctx context.Context, db bun.IDB, id uuid.UUID, removedAt time.Time) error
}

type repository struct{}

// NewRepository returns the default bun-backed Repository.
func NewRepository() Repository { return &repository{} }

func (r *repository) GetByClientID(ctx context.Context, db bun.IDB, tenantID uuid.UUID, clientID string) (*OAuthClient, error) {
	c := new(OAuthClient)
	err := db.NewSelect().
		Model(c).
		Where("tenant_id = ?", tenantID).
		Where("client_id = ?", clientID).
		Where("is_active").
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return c, nil
}

func (r *repository) Create(ctx context.Context, db bun.IDB, c *OAuthClient) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(c).Exec(ctx)
	return err
}

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, limit, offset int) ([]*OAuthClient, int, error) {
	var rows []*OAuthClient
	q := db.NewSelect().Model(&rows).
		Where("tenant_id = ?", tenantID).
		Where("is_active").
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

func (r *repository) Upsert(ctx context.Context, db bun.IDB, c *OAuthClient) error {
	if c.ID == uuid.Nil {
		c.ID = uuid.New()
	}
	_, err := db.NewInsert().
		Model(c).
		On("CONFLICT (tenant_id, client_id) DO UPDATE").
		Set("name = EXCLUDED.name").
		Set("type = EXCLUDED.type").
		Set("secret_hash = EXCLUDED.secret_hash").
		Set("grant_types = EXCLUDED.grant_types").
		Set("scopes = EXCLUDED.scopes").
		Set("redirect_uris = EXCLUDED.redirect_uris").
		Set("roles = EXCLUDED.roles").
		Set("cartridge_ref = EXCLUDED.cartridge_ref").
		Set("is_active = TRUE").
		Set("removed_at = NULL").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx)
	return err
}

func (r *repository) ListActiveManaged(ctx context.Context, db bun.IDB) ([]*OAuthClient, error) {
	var rows []*OAuthClient
	err := db.NewSelect().
		Model(&rows).
		Where("cartridge_ref IS NOT NULL AND cartridge_ref <> ''").
		Where("is_active").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *repository) MarkRemoved(ctx context.Context, db bun.IDB, id uuid.UUID, removedAt time.Time) error {
	_, err := db.NewUpdate().
		Model((*OAuthClient)(nil)).
		Set("is_active = FALSE").
		Set("removed_at = ?", removedAt).
		Where("id = ?", id).
		Exec(ctx)
	return err
}

// Roles tells the roles a client declares.
type Roles struct {
	repo     Repository
	notFound error
}

// NewRoles returns a Roles that answers notFound for a client that is not
// registered.
func NewRoles(notFound error) Roles { return Roles{repo: NewRepository(), notFound: notFound} }

// Roles returns what a person may be in the client.
func (r Roles) Roles(ctx context.Context, db bun.IDB, tenantID uuid.UUID, clientID string) ([]string, error) {
	c, err := r.repo.GetByClientID(ctx, db, tenantID, clientID)
	if errors.Is(err, ErrNotFound) {
		return nil, r.notFound
	}
	if err != nil {
		return nil, err
	}
	return c.Roles, nil
}
