// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package files

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts /connector-files under g.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.GET("/connector-files", listHandler(svc))
}

func listHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		limit, _ := strconv.Atoi(c.QueryParam("limit"))
		var after int64
		if raw := c.QueryParam("after"); raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				return c.JSON(http.StatusBadRequest, map[string]string{"detail": "after must be the seq of a message"})
			}
			after = n
		}
		found, err := svc.List(c.Request().Context(), after, limit)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
		}
		out := make([]MessageWire, 0, len(found))
		for _, m := range found {
			out = append(out, NewMessageWire(m))
		}
		return c.JSON(http.StatusOK, out)
	}
}
