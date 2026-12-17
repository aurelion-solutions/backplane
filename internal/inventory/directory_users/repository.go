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
	// GetByLogin resolves the person a username or an email signs in,
	// whatever its case. Returns ErrNotFound when it is nobody's.
	GetByLogin(ctx context.Context, db bun.IDB, tenantID uuid.UUID, login string) (*DirectoryUser, error)
	// GetByEmail resolves a user by email, whatever its case — where a
	// sign-in link is sent. Returns ErrNotFound when no row matches.
	GetByEmail(ctx context.Context, db bun.IDB, tenantID uuid.UUID, email string) (*DirectoryUser, error)
	// GetByID resolves a user by primary key. Returns ErrNotFound when no
	// row matches.
	GetByID(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*DirectoryUser, error)
	// List returns a page of the people the filter keeps, by username, and
	// how many there are in all.
	List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, f Filter) ([]*DirectoryUser, int, error)
	// LockNames holds off every other change of who signs in with what
	// until the transaction ends.
	LockNames(ctx context.Context, db bun.IDB) error
	// Create inserts a new user. It does not write Roles.
	Create(ctx context.Context, db bun.IDB, u *DirectoryUser) error
	// Update stores the username, email, display name, password hash and
	// status of an existing user.
	Update(ctx context.Context, db bun.IDB, u *DirectoryUser) error
	// SetRole gives the user a role in a product, in place of the one they
	// had there.
	SetRole(ctx context.Context, db bun.IDB, userID uuid.UUID, clientID, role string) error
	// RemoveRole takes the user's role in a product away; it reports
	// whether there was one.
	RemoveRole(ctx context.Context, db bun.IDB, userID uuid.UUID, clientID string) (bool, error)
	// SignedIn records a sign-in; an invited user is active from the first.
	SignedIn(ctx context.Context, db bun.IDB, id uuid.UUID, at time.Time) error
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

func (r *repository) GetByLogin(ctx context.Context, db bun.IDB, tenantID uuid.UUID, login string) (*DirectoryUser, error) {
	return r.one(ctx, db, tenantID, "lower(username) = lower(?0) OR lower(email) = lower(?0)", login)
}

func (r *repository) GetByEmail(ctx context.Context, db bun.IDB, tenantID uuid.UUID, email string) (*DirectoryUser, error) {
	return r.one(ctx, db, tenantID, "lower(email) = lower(?)", email)
}

func (r *repository) GetByID(ctx context.Context, db bun.IDB, tenantID, id uuid.UUID) (*DirectoryUser, error) {
	return r.one(ctx, db, tenantID, "id = ?", id)
}

func (r *repository) one(ctx context.Context, db bun.IDB, tenantID uuid.UUID, where string, arg any) (*DirectoryUser, error) {
	u := new(DirectoryUser)
	err := db.NewSelect().Model(u).Where("tenant_id = ?", tenantID).Where(where, arg).Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, r.fillRoles(ctx, db, []*DirectoryUser{u})
}

func (r *repository) List(ctx context.Context, db bun.IDB, tenantID uuid.UUID, f Filter) ([]*DirectoryUser, int, error) {
	var rows []*DirectoryUser
	q := db.NewSelect().Model(&rows).Where("tenant_id = ?", tenantID).OrderExpr("lower(username), id")
	if f.Query != "" {
		q = q.Where(`strpos(lower(username), lower(?0)) > 0
			OR strpos(lower(coalesce(email, '')), lower(?0)) > 0
			OR strpos(lower(coalesce(display_name, '')), lower(?0)) > 0`, f.Query)
	}
	if f.TeamID != uuid.Nil {
		q = q.Where("EXISTS (SELECT 1 FROM team_members tm WHERE tm.user_id = du.id AND tm.team_id = ?)", f.TeamID)
	}
	if f.ClientID != "" {
		q = q.Where("EXISTS (SELECT 1 FROM directory_user_roles r WHERE r.user_id = du.id AND r.client_id = ?)", f.ClientID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.NotSuspended {
		q = q.Where("status <> ?", StatusSuspended)
	}
	if f.Limit > 0 {
		q = q.Limit(f.Limit)
	}
	if f.Offset > 0 {
		q = q.Offset(f.Offset)
	}
	total, err := q.ScanAndCount(ctx)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, r.fillRoles(ctx, db, rows)
}

func (r *repository) fillRoles(ctx context.Context, db bun.IDB, users []*DirectoryUser) error {
	if len(users) == 0 {
		return nil
	}
	byID := make(map[uuid.UUID]*DirectoryUser, len(users))
	ids := make([]uuid.UUID, 0, len(users))
	for _, u := range users {
		u.Roles = map[string]string{}
		byID[u.ID] = u
		ids = append(ids, u.ID)
	}
	var roles []UserRole
	if err := db.NewSelect().Model(&roles).Where("user_id IN (?)", bun.List(ids)).Scan(ctx); err != nil {
		return err
	}
	for _, role := range roles {
		byID[role.UserID].Roles[role.ClientID] = role.Role
	}
	return nil
}

func (r *repository) LockNames(ctx context.Context, db bun.IDB) error {
	_, err := db.ExecContext(ctx, "LOCK TABLE directory_users IN SHARE ROW EXCLUSIVE MODE")
	return err
}

func (r *repository) Create(ctx context.Context, db bun.IDB, u *DirectoryUser) error {
	if u.ID == uuid.Nil {
		u.ID = uuid.New()
	}
	_, err := db.NewInsert().Model(u).Exec(ctx)
	return err
}

func (r *repository) Update(ctx context.Context, db bun.IDB, u *DirectoryUser) error {
	_, err := db.NewUpdate().
		Model(u).
		Column("username", "email", "display_name", "password_hash", "status", "updated_at").
		WherePK().
		Exec(ctx)
	return err
}

func (r *repository) SetRole(ctx context.Context, db bun.IDB, userID uuid.UUID, clientID, role string) error {
	_, err := db.NewInsert().
		Model(&UserRole{UserID: userID, ClientID: clientID, Role: role}).
		On("CONFLICT (user_id, client_id) DO UPDATE").
		Set("role = EXCLUDED.role").
		Exec(ctx)
	return err
}

func (r *repository) RemoveRole(ctx context.Context, db bun.IDB, userID uuid.UUID, clientID string) (bool, error) {
	res, err := db.NewDelete().
		Model((*UserRole)(nil)).
		Where("user_id = ?", userID).
		Where("client_id = ?", clientID).
		Exec(ctx)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (r *repository) SignedIn(ctx context.Context, db bun.IDB, id uuid.UUID, at time.Time) error {
	_, err := db.NewUpdate().
		Model((*DirectoryUser)(nil)).
		Set("signed_in_at = ?", at).
		Set("status = CASE WHEN status = ? THEN ? ELSE status END", StatusInvited, StatusActive).
		Where("id = ?", id).
		Exec(ctx)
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
