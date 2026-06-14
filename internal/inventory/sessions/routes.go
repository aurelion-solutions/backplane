// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sessions

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// SessionView is the admin-safe projection of a Session. It omits
// token_hash — the management surface never returns the session secret's
// digest.
type SessionView struct {
	ID         string `json:"id"`
	SubjectID  string `json:"subject_id"`
	Username   string `json:"username"`
	RememberMe bool   `json:"remember_me"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at"`
	ExpiresAt  string `json:"expires_at"`
}

// ListResponse is the GET /sessions envelope.
type ListResponse struct {
	Items  []SessionView `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

// Clock is the time source, injected so the route is testable.
type Clock func() time.Time

// RegisterRoutes mounts the read-only active-session admin surface on g,
// scoped to defaultTenant until per-tenant resolution lands. Revoke is a
// write path and stays with the engine (it emits an event); it is not
// mounted here.
func RegisterRoutes(g *echo.Group, db *bun.DB, repo Repository, defaultTenant uuid.UUID, now Clock) {
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	g.GET("/sessions", listHandler(db, repo, defaultTenant, now))
}

func listHandler(db *bun.DB, repo Repository, tenant uuid.UUID, now Clock) echo.HandlerFunc {
	return func(c echo.Context) error {
		limit := parseIntDefault(c.QueryParam("limit"), 100)
		offset := parseIntDefault(c.QueryParam("offset"), 0)
		rows, total, err := repo.ListActiveByTenant(c.Request().Context(), db, tenant, now(), limit, offset)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		items := make([]SessionView, 0, len(rows))
		for _, row := range rows {
			items = append(items, SessionView{
				ID:         row.ID.String(),
				SubjectID:  row.SubjectID.String(),
				Username:   row.Username,
				RememberMe: row.RememberMe,
				CreatedAt:  row.CreatedAt.Format(time.RFC3339),
				LastSeenAt: row.LastSeenAt.Format(time.RFC3339),
				ExpiresAt:  row.ExpiresAt.Format(time.RFC3339),
			})
		}
		return c.JSON(http.StatusOK, ListResponse{Items: items, Total: total, Limit: limit, Offset: offset})
	}
}

func parseIntDefault(raw string, def int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}
