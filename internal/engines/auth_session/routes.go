// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_session

import (
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterAdminRoutes mounts the session management write surface on g,
// scoped to defaultTenant until per-tenant resolution lands. Revoke lives
// with the engine (not the inventory read routes) because it is a state
// mutation that emits an event — only the engine may.
func RegisterAdminRoutes(g *echo.Group, svc *Service, defaultTenant uuid.UUID) {
	g.POST("/sessions/:id/revoke", revokeHandler(svc, defaultTenant))
}

func revokeHandler(svc *Service, tenant uuid.UUID) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"detail": "invalid session id"})
		}
		if err := svc.RevokeByID(c.Request().Context(), tenant, id); err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		// Idempotent: revoking an unknown / already-dead session is a
		// successful no-op.
		return c.NoContent(http.StatusNoContent)
	}
}
