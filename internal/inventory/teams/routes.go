// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package teams

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts the teams surface on g, scoped to tenant until
// per-tenant resolution lands.
func RegisterRoutes(g *echo.Group, svc *Service, tenant uuid.UUID) {
	h := handlers{svc: svc, tenant: tenant}
	g.GET("/teams", h.list)
	g.POST("/teams", h.create)
	g.GET("/teams/:id", h.get)
	g.PUT("/teams/:id", h.replace)
	g.DELETE("/teams/:id", h.remove)
}

type handlers struct {
	svc    *Service
	tenant uuid.UUID
}

func (h handlers) list(c echo.Context) error {
	rows, err := h.svc.List(c.Request().Context(), h.tenant)
	if err != nil {
		return fail(c, err)
	}
	if rows == nil {
		rows = []*Team{}
	}
	return c.JSON(http.StatusOK, ListResponse{Items: rows})
}

func (h handlers) create(c echo.Context) error {
	var in Payload
	if err := c.Bind(&in); err != nil {
		return fail(c, ErrInvalid)
	}
	t, err := h.svc.Create(c.Request().Context(), h.tenant, in)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusCreated, t)
}

func (h handlers) get(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	t, err := h.svc.Get(c.Request().Context(), h.tenant, id)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, t)
}

func (h handlers) replace(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	var in Payload
	if err := c.Bind(&in); err != nil {
		return fail(c, ErrInvalid)
	}
	t, err := h.svc.Replace(c.Request().Context(), h.tenant, id, in)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, t)
}

func (h handlers) remove(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	if err := h.svc.Delete(c.Request().Context(), h.tenant, id); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func fail(c echo.Context, err error) error {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrNameTaken):
		status = http.StatusConflict
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrUnknownMember):
		status = http.StatusBadRequest
	}
	return c.JSON(status, map[string]string{"detail": err.Error()})
}
