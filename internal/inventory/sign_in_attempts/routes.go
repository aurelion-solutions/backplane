// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package sign_in_attempts

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// AttemptView is the admin projection of a SignInAttempt.
type AttemptView struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Method   string `json:"method"`
	Outcome  string `json:"outcome"`
	IP       string `json:"ip,omitempty"`
	At       string `json:"at"`
}

// ListResponse is the GET /sign-in-attempts envelope.
type ListResponse struct {
	Items  []AttemptView `json:"items"`
	Total  int           `json:"total"`
	Limit  int           `json:"limit"`
	Offset int           `json:"offset"`
}

// RegisterRoutes mounts the read-only sign-in-log surface on g, scoped to
// defaultTenant until per-tenant resolution lands.
func RegisterRoutes(g *echo.Group, db *bun.DB, repo Repository, defaultTenant uuid.UUID) {
	g.GET("/sign-in-attempts", listHandler(db, repo, defaultTenant))
}

func listHandler(db *bun.DB, repo Repository, tenant uuid.UUID) echo.HandlerFunc {
	return func(c echo.Context) error {
		limit := parseIntDefault(c.QueryParam("limit"), 100)
		offset := parseIntDefault(c.QueryParam("offset"), 0)
		rows, total, err := repo.List(c.Request().Context(), db, tenant, limit, offset)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		items := make([]AttemptView, 0, len(rows))
		for _, row := range rows {
			items = append(items, AttemptView{
				ID:       row.ID.String(),
				Username: row.Username,
				Method:   row.Method,
				Outcome:  row.Outcome,
				IP:       row.IP,
				At:       row.At.Format(time.RFC3339),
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
