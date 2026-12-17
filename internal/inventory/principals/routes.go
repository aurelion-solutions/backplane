// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package principals

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts the principals HTTP surface on g.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.GET("/principals", listHandler(svc))
	g.POST("/principals", createHandler(svc))
	g.GET("/principals/:id", getHandler(svc))
	g.GET("/principals/:id/attributes", listAttributesHandler(svc))
	g.POST("/principals/:id/lock", lockHandler(svc))
	g.POST("/principals/:id/unlock", unlockHandler(svc))
}

func listAttributesHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		attrs, err := svc.ListAttributes(c.Request().Context(), id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		if attrs == nil {
			attrs = []*PrincipalAttribute{}
		}
		return c.JSON(http.StatusOK, attrs)
	}
}

func listHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		if raw := c.QueryParam("employment_id"); raw != "" {
			return ofEmployment(c, svc, raw)
		}
		limit := parseIntDefault(c.QueryParam("limit"), 100)
		offset := parseIntDefault(c.QueryParam("offset"), 0)
		items, total, err := svc.List(c.Request().Context(), limit, offset)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, ListResponse{Items: items, Total: total, Limit: limit, Offset: offset})
	}
}

// ofEmployment answers with the principal of one employment, or none.
func ofEmployment(c echo.Context, svc *Service, raw string) error {
	id, err := uuid.Parse(raw)
	if err != nil {
		return c.JSON(http.StatusBadRequest, errorBody(err))
	}
	out := ListResponse{Items: []*Principal{}, Limit: 1}
	p, err := svc.OfEmployment(c.Request().Context(), id)
	switch {
	case errors.Is(err, ErrNotFound):
		return c.JSON(http.StatusOK, out)
	case err != nil:
		return c.JSON(http.StatusInternalServerError, errorBody(err))
	}
	out.Items, out.Total = []*Principal{p}, 1
	return c.JSON(http.StatusOK, out)
}

func createHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var in CreatePayload
		if err := c.Bind(&in); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		row, err := svc.Create(c.Request().Context(), in)
		if err != nil {
			switch {
			case errors.Is(err, ErrDuplicate), errors.Is(err, ErrBodyAlreadyBound):
				return c.JSON(http.StatusConflict, errorBody(err))
			case errors.Is(err, ErrBodyNotFound):
				return c.JSON(http.StatusBadRequest, errorBody(err))
			}
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		return c.JSON(http.StatusCreated, row)
	}
}

func getHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		row, err := svc.Get(c.Request().Context(), id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, row)
	}
}

func lockHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		var in LockPayload
		_ = c.Bind(&in) // body is optional
		row, err := svc.Lock(c.Request().Context(), id, in)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, row)
	}
}

func unlockHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		row, err := svc.Unlock(c.Request().Context(), id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, row)
	}
}

func parseIntDefault(s string, def int) int {
	if s == "" {
		return def
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return def
	}
	return v
}

func errorBody(err error) map[string]string {
	return map[string]string{"detail": err.Error()}
}
