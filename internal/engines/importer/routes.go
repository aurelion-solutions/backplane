// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package importer

import (
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts the migration surface on g, scoped to defaultTenant
// until per-tenant resolution lands. The {provider} slug selects a registered
// provider; the raw request body is that product's export.
func RegisterRoutes(g *echo.Group, svc *Service, reg *Registry, defaultTenant uuid.UUID) {
	g.POST("/import/:provider", importHandler(svc, reg, defaultTenant))
}

func importHandler(svc *Service, reg *Registry, tenant uuid.UUID) echo.HandlerFunc {
	return func(c echo.Context) error {
		provider, ok := reg.Get(c.Param("provider"))
		if !ok {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "unknown_provider"})
		}
		raw, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "read_body"})
		}
		payload, err := provider.Parse(raw)
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_export", "detail": err.Error()})
		}
		report, err := svc.Import(c.Request().Context(), tenant, provider.Name(), payload)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		return c.JSON(http.StatusOK, report)
	}
}
