// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// UserView is the admin-safe projection of a DirectoryUser. It omits
// password_hash — the management surface never returns credential
// material, even hashed.
type UserView struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
}

// ListResponse is the GET /directory-users envelope.
type ListResponse struct {
	Items  []UserView `json:"items"`
	Total  int        `json:"total"`
	Limit  int        `json:"limit"`
	Offset int        `json:"offset"`
}

// RegisterRoutes mounts the read-only directory-user admin surface on g,
// scoped to defaultTenant until per-tenant resolution lands.
func RegisterRoutes(g *echo.Group, db *bun.DB, repo Repository, defaultTenant uuid.UUID) {
	g.GET("/directory-users", listHandler(db, repo, defaultTenant))
}

func listHandler(db *bun.DB, repo Repository, tenant uuid.UUID) echo.HandlerFunc {
	return func(c echo.Context) error {
		limit := parseIntDefault(c.QueryParam("limit"), 100)
		offset := parseIntDefault(c.QueryParam("offset"), 0)
		rows, total, err := repo.List(c.Request().Context(), db, tenant, limit, offset)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		items := make([]UserView, 0, len(rows))
		for _, row := range rows {
			items = append(items, UserView{
				ID:          row.ID.String(),
				Username:    row.Username,
				Email:       row.Email,
				DisplayName: row.DisplayName,
				Status:      row.Status,
				CreatedAt:   row.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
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
