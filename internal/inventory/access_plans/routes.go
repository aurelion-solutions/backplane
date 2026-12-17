// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package access_plans

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

const (
	defaultLimit = 50
	maxLimit     = 500
)

// RegisterRoutes mounts the plans on g.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.GET("/access-plans", list(svc))
	g.GET("/access-plans/:id", get(svc))
	g.POST("/access-plans/:id/approval", approve(svc))
}

func list(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		f := Filter{Status: c.QueryParam("status"), Limit: defaultLimit}
		if v := c.QueryParam("principal_id"); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return echo.NewHTTPError(http.StatusBadRequest, "principal_id must be a UUID")
			}
			f.PrincipalID = &id
		}
		if v := c.QueryParam("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > maxLimit {
				return echo.NewHTTPError(http.StatusBadRequest, "limit must be between 1 and 500")
			}
			f.Limit = n
		}
		if v := c.QueryParam("offset"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return echo.NewHTTPError(http.StatusBadRequest, "offset must be 0 or more")
			}
			f.Offset = n
		}
		rows, total, err := svc.List(c.Request().Context(), f)
		if err != nil {
			return fail(err)
		}
		return c.JSON(http.StatusOK, map[string]any{"items": rows, "total": total})
	}
}

func get(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return fail(ErrNotFound)
		}
		p, err := svc.Get(c.Request().Context(), id)
		if err != nil {
			return fail(err)
		}
		return c.JSON(http.StatusOK, p)
	}
}

// approval names the person who lets the plan be carried out.
type approval struct {
	By string `json:"by"`
}

func approve(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return fail(ErrNotFound)
		}
		var in approval
		if err := c.Bind(&in); err != nil {
			return echo.NewHTTPError(http.StatusBadRequest, "the body must be {\"by\": \"…\"}")
		}
		p, err := svc.Approve(c.Request().Context(), id, in.By)
		if err != nil {
			return fail(err)
		}
		return c.JSON(http.StatusOK, p)
	}
}

func fail(err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return echo.NewHTTPError(http.StatusNotFound, err.Error())
	case errors.Is(err, ErrNoApprover), errors.Is(err, ErrBadFilter):
		return echo.NewHTTPError(http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrSuperseded):
		return echo.NewHTTPError(http.StatusConflict, err.Error())
	}
	return err
}
