// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

type fakeRepo struct{ rows []*DirectoryUser }

func (f fakeRepo) GetByUsername(context.Context, bun.IDB, uuid.UUID, string) (*DirectoryUser, error) {
	return nil, ErrNotFound
}
func (f fakeRepo) GetByEmail(context.Context, bun.IDB, uuid.UUID, string) (*DirectoryUser, error) {
	return nil, ErrNotFound
}
func (f fakeRepo) GetByID(context.Context, bun.IDB, uuid.UUID, uuid.UUID) (*DirectoryUser, error) {
	return nil, ErrNotFound
}
func (f fakeRepo) Create(context.Context, bun.IDB, *DirectoryUser) error { return nil }
func (f fakeRepo) List(_ context.Context, _ bun.IDB, _ uuid.UUID, _, _ int) ([]*DirectoryUser, int, error) {
	return f.rows, len(f.rows), nil
}
func (f fakeRepo) UpdatePasswordHash(context.Context, bun.IDB, uuid.UUID, string) error { return nil }
func (f fakeRepo) SetCredential(context.Context, bun.IDB, uuid.UUID, string) error      { return nil }

func TestList_OmitsPasswordHash(t *testing.T) {
	repo := fakeRepo{rows: []*DirectoryUser{{
		ID:           uuid.New(),
		Username:     "alex.rivera",
		Email:        "alex.rivera@example.com",
		DisplayName:  "Alex Rivera",
		PasswordHash: "$2a$10$mx8lBZIy8cBs4HgyAtU/puCBywRxVjLDT7cnzHNBI6VCJrUrjqXr.",
		Status:       StatusActive,
		CreatedAt:    time.Now().UTC(),
	}}}

	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), nil, repo, uuid.New())

	req := httptest.NewRequest(http.MethodGet, "/api/v0/directory-users", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "password_hash") || strings.Contains(body, "$2a$10$") {
		t.Fatalf("admin response leaked password hash: %s", body)
	}
	if !strings.Contains(body, "alex.rivera") {
		t.Fatalf("missing user in body: %s", body)
	}
}
