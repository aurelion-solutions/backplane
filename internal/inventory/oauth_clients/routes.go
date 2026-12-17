// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth_clients

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// ClientView is the admin-safe projection of an OAuthClient. It
// deliberately omits secret_hash — the management surface never returns
// credential material, even hashed.
type ClientView struct {
	ID           string   `json:"id"`
	ClientID     string   `json:"client_id"`
	Name         string   `json:"name"`
	Type         string   `json:"type"`
	GrantTypes   []string `json:"grant_types"`
	Scopes       []string `json:"scopes"`
	RedirectURIs []string `json:"redirect_uris"`
	// Roles are what a person may be in this product.
	Roles []string `json:"roles"`
	// Source is where this registration comes from: "cartridge:<ref>" for a
	// config-as-code client, or "manual" for a seed / hand-created one.
	Source    string `json:"source"`
	CreatedAt string `json:"created_at"`
}

// ListResponse is the GET /oauth-clients envelope.
type ListResponse struct {
	Items  []ClientView `json:"items"`
	Total  int          `json:"total"`
	Limit  int          `json:"limit"`
	Offset int          `json:"offset"`
}

// RegisterRoutes mounts the read-only OAuth-client admin surface on g,
// scoped to defaultTenant until per-tenant resolution lands.
func RegisterRoutes(g *echo.Group, db *bun.DB, repo Repository, defaultTenant uuid.UUID) {
	g.GET("/oauth-clients", listHandler(db, repo, defaultTenant))
}

func listHandler(db *bun.DB, repo Repository, tenant uuid.UUID) echo.HandlerFunc {
	return func(c echo.Context) error {
		limit := parseIntDefault(c.QueryParam("limit"), 100)
		offset := parseIntDefault(c.QueryParam("offset"), 0)
		rows, total, err := repo.List(c.Request().Context(), db, tenant, limit, offset)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		items := make([]ClientView, 0, len(rows))
		for _, row := range rows {
			items = append(items, toView(row))
		}
		return c.JSON(http.StatusOK, ListResponse{Items: items, Total: total, Limit: limit, Offset: offset})
	}
}

func toView(c *OAuthClient) ClientView {
	source := "manual"
	if c.CartridgeRef != "" {
		source = "cartridge:" + c.CartridgeRef
	}
	return ClientView{
		ID:           c.ID.String(),
		ClientID:     c.ClientID,
		Name:         c.Name,
		Type:         c.Type,
		GrantTypes:   c.GrantTypes,
		Scopes:       c.Scopes,
		RedirectURIs: c.RedirectURIs,
		Roles:        c.Roles,
		Source:       source,
		CreatedAt:    c.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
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
