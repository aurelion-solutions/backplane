// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sign_in_attempts

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

type fakeRepo struct{ rows []*SignInAttempt }

func (f *fakeRepo) Record(_ context.Context, _ bun.IDB, a *SignInAttempt) error {
	f.rows = append(f.rows, a)
	return nil
}
func (f *fakeRepo) List(_ context.Context, _ bun.IDB, _ uuid.UUID, _, _ int) ([]*SignInAttempt, int, error) {
	return f.rows, len(f.rows), nil
}

func TestList_RendersAttempts(t *testing.T) {
	repo := &fakeRepo{rows: []*SignInAttempt{
		{ID: uuid.New(), Username: "alex.rivera", Method: "password", Outcome: OutcomeSuccess, IP: "10.0.0.1", At: time.Now().UTC()},
		{ID: uuid.New(), Username: "ghost", Method: "password", Outcome: OutcomeFailed, IP: "203.0.113.9", At: time.Now().UTC()},
	}}

	e := echo.New()
	RegisterRoutes(e.Group("/api/v0"), nil, repo, uuid.New())

	req := httptest.NewRequest(http.MethodGet, "/api/v0/sign-in-attempts", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var resp ListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if resp.Total != 2 {
		t.Fatalf("total = %d, want 2", resp.Total)
	}
	if resp.Items[1].Outcome != OutcomeFailed || resp.Items[1].Username != "ghost" {
		t.Fatalf("failed attempt against unknown user not rendered: %+v", resp.Items[1])
	}
}
