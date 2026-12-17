// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sessions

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

type fakeRepo struct{ rows []*Session }

func (f fakeRepo) Create(context.Context, bun.IDB, *Session) error { return nil }
func (f fakeRepo) GetByTokenHash(context.Context, bun.IDB, uuid.UUID, string) (*Session, error) {
	return nil, ErrNotFound
}
func (f fakeRepo) GetByID(context.Context, bun.IDB, uuid.UUID, uuid.UUID) (*Session, error) {
	return nil, ErrNotFound
}
func (f fakeRepo) Touch(context.Context, bun.IDB, uuid.UUID, time.Time) error  { return nil }
func (f fakeRepo) Revoke(context.Context, bun.IDB, uuid.UUID, time.Time) error { return nil }
func (f fakeRepo) RevokeBySubject(context.Context, bun.IDB, uuid.UUID, uuid.UUID, time.Time) error {
	return nil
}
func (f fakeRepo) ListActiveBySubject(context.Context, bun.IDB, uuid.UUID, uuid.UUID, time.Time) ([]*Session, error) {
	return nil, nil
}
func (f fakeRepo) ListActiveByTenant(_ context.Context, _ bun.IDB, _ uuid.UUID, _ time.Time, _, _ int) ([]*Session, int, error) {
	return f.rows, len(f.rows), nil
}

func TestList_OmitsTokenHash(t *testing.T) {
	now := time.Now().UTC()
	repo := fakeRepo{rows: []*Session{{
		ID:         uuid.New(),
		SubjectID:  uuid.New(),
		Username:   "alex.rivera",
		TokenHash:  "deadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeefdeadbeef0",
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(8 * time.Hour),
	}}}

	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), nil, repo, uuid.New(), func() time.Time { return now })

	req := httptest.NewRequest(http.MethodGet, "/api/v0/sessions", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "token_hash") || strings.Contains(body, "deadbeef") {
		t.Fatalf("admin response leaked token hash: %s", body)
	}
	if !strings.Contains(body, "alex.rivera") {
		t.Fatalf("missing session in body: %s", body)
	}
}
