// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth_clients

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

type fakeRepo struct{ rows []*OAuthClient }

func (f fakeRepo) GetByClientID(context.Context, bun.IDB, uuid.UUID, string) (*OAuthClient, error) {
	return nil, ErrNotFound
}
func (f fakeRepo) Create(context.Context, bun.IDB, *OAuthClient) error { return nil }
func (f fakeRepo) List(_ context.Context, _ bun.IDB, _ uuid.UUID, _, _ int) ([]*OAuthClient, int, error) {
	return f.rows, len(f.rows), nil
}
func (f fakeRepo) Upsert(context.Context, bun.IDB, *OAuthClient) error { return nil }
func (f fakeRepo) ListActiveByCartridge(context.Context, bun.IDB, string) ([]*OAuthClient, error) {
	return nil, nil
}
func (f fakeRepo) ListActiveManaged(context.Context, bun.IDB) ([]*OAuthClient, error) {
	return nil, nil
}
func (f fakeRepo) MarkRemoved(context.Context, bun.IDB, uuid.UUID, time.Time) error { return nil }

func TestList_OmitsSecretHash(t *testing.T) {
	repo := fakeRepo{rows: []*OAuthClient{{
		ID:         uuid.New(),
		ClientID:   "glyph-demo",
		Name:       "Internal Dashboard",
		Type:       "confidential",
		SecretHash: "c6955627c7dcea29b9fa9ee594173e3b448296495f69b24ebdd5414048143b82",
		GrantTypes: []string{"client_credentials"},
		CreatedAt:  time.Now().UTC(),
	}}}

	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), nil, repo, uuid.New())

	req := httptest.NewRequest(http.MethodGet, "/api/v0/oauth-clients", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "secret_hash") || strings.Contains(body, "c6955627") {
		t.Fatalf("admin response leaked secret material: %s", body)
	}
	var resp ListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Total != 1 || len(resp.Items) != 1 || resp.Items[0].ClientID != "glyph-demo" {
		t.Fatalf("unexpected body: %+v", resp)
	}
}
