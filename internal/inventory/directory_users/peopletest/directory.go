// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package peopletest keeps a directory of people in memory, for tests of
// what is built on inventory/directory_users.
package peopletest

import (
	"context"
	"maps"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
)

type user = directory_users.DirectoryUser

// Directory is a directory_users.Repository, Products and Sessions in
// memory. The repository methods it does not have panic.
type Directory struct {
	directory_users.Repository
	Users map[uuid.UUID]*user
	// Declared are the roles of each product.
	Declared map[string][]string
	// Ended are the people whose sign-ins were ended, in order.
	Ended []uuid.UUID
}

// New returns an empty directory and a Service over it. The hash of a
// password is the password after «hash:».
func New(declared map[string][]string) (*Directory, *directory_users.Service) {
	d := &Directory{Users: map[uuid.UUID]*user{}, Declared: declared}
	return d, directory_users.NewService(directory_users.Deps{
		Repo: d,
		InTx: func(ctx context.Context, fn func(context.Context, bun.IDB) error) error {
			return fn(ctx, nil)
		},
		Products:     d,
		Sessions:     d,
		HashPassword: func(p string) (string, error) { return "hash:" + p, nil },
	})
}

func (d *Directory) Roles(_ context.Context, _ bun.IDB, _ uuid.UUID, clientID string) ([]string, error) {
	roles, ok := d.Declared[clientID]
	if !ok {
		return nil, directory_users.ErrUnknownClient
	}
	return roles, nil
}

func (d *Directory) RevokeBySubject(_ context.Context, _ bun.IDB, _, id uuid.UUID, _ time.Time) error {
	d.Ended = append(d.Ended, id)
	return nil
}

func (d *Directory) GetByLogin(_ context.Context, _ bun.IDB, tenant uuid.UUID, login string) (*user, error) {
	for _, u := range d.Users {
		if u.TenantID == tenant && (strings.EqualFold(u.Username, login) || strings.EqualFold(u.Email, login)) {
			return copied(u), nil
		}
	}
	return nil, directory_users.ErrNotFound
}

func (d *Directory) GetByID(_ context.Context, _ bun.IDB, tenant, id uuid.UUID) (*user, error) {
	if u, ok := d.Users[id]; ok && u.TenantID == tenant {
		return copied(u), nil
	}
	return nil, directory_users.ErrNotFound
}

func (d *Directory) LockNames(context.Context, bun.IDB) error { return nil }

func (d *Directory) Create(_ context.Context, _ bun.IDB, u *user) error {
	d.Users[u.ID] = copied(u)
	return nil
}

func (d *Directory) Update(_ context.Context, _ bun.IDB, u *user) error {
	d.Users[u.ID] = copied(u)
	return nil
}

func (d *Directory) SetRole(_ context.Context, _ bun.IDB, id uuid.UUID, clientID, role string) error {
	d.Users[id].Roles[clientID] = role
	return nil
}

func (d *Directory) RemoveRole(_ context.Context, _ bun.IDB, id uuid.UUID, clientID string) (bool, error) {
	_, had := d.Users[id].Roles[clientID]
	delete(d.Users[id].Roles, clientID)
	return had, nil
}

func copied(u *user) *user {
	cp := *u
	cp.Roles = maps.Clone(u.Roles)
	return &cp
}
