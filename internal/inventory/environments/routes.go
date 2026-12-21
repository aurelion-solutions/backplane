// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package environments

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts the environments surface on g, scoped to tenant
// until per-tenant resolution lands.
func RegisterRoutes(g *echo.Group, svc *Service, tenant uuid.UUID) {
	h := handlers{svc: svc, tenant: tenant}
	g.GET("/environments", h.list)
	g.POST("/environments", h.create)
	g.GET("/environments/:id", h.get)
	g.PATCH("/environments/:id", h.rename)
	g.POST("/environments/:id/systems", h.addSystem)
	g.DELETE("/environments/:id/systems/:systemID", h.removeSystem)
	g.PATCH("/systems/:id", h.renameSystem)
	g.POST("/systems/:id/modules", h.addModule)
	g.PATCH("/modules/:id", h.renameModule)
	g.DELETE("/modules/:id", h.removeModule)
	g.GET("/resources", h.resources)
	g.PUT("/resources", h.setResources)
}

func (h handlers) resources(c echo.Context) error {
	rows, err := h.svc.Resources(c.Request().Context(), h.tenant)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, ResourcesResponse{Items: rows})
}

func (h handlers) setResources(c echo.Context) error {
	var in ResourcesPayload
	if err := c.Bind(&in); err != nil || in.Resources == nil {
		return fail(c, fmt.Errorf("%w: resources are every resource there is, an empty list for none", ErrInvalid))
	}
	if err := h.svc.SetResources(c.Request().Context(), h.tenant, in.Resources); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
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
		rows = []*Environment{}
	}
	return c.JSON(http.StatusOK, ListResponse{Items: rows})
}

func (h handlers) create(c echo.Context) error {
	var in NamePayload
	if err := c.Bind(&in); err != nil {
		return fail(c, ErrInvalid)
	}
	e, err := h.svc.Create(c.Request().Context(), h.tenant, in.Name)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusCreated, e)
}

func (h handlers) get(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	e, err := h.svc.Get(c.Request().Context(), h.tenant, id)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, e)
}

func (h handlers) rename(c echo.Context) error {
	id, name, err := named(c)
	if err != nil {
		return fail(c, err)
	}
	e, err := h.svc.Rename(c.Request().Context(), h.tenant, id, name)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, e)
}

func (h handlers) addSystem(c echo.Context) error {
	id, name, err := named(c)
	if err != nil {
		return fail(c, err)
	}
	s, err := h.svc.AddSystem(c.Request().Context(), h.tenant, id, name)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusCreated, s)
}

func (h handlers) removeSystem(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	systemID, err := uuid.Parse(c.Param("systemID"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	if err := h.svc.RemoveSystem(c.Request().Context(), h.tenant, id, systemID); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

func (h handlers) renameSystem(c echo.Context) error {
	id, name, err := named(c)
	if err != nil {
		return fail(c, err)
	}
	s, err := h.svc.RenameSystem(c.Request().Context(), h.tenant, id, name)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, s)
}

func (h handlers) addModule(c echo.Context) error {
	id, name, err := named(c)
	if err != nil {
		return fail(c, err)
	}
	m, err := h.svc.AddModule(c.Request().Context(), h.tenant, id, name)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusCreated, m)
}

func (h handlers) renameModule(c echo.Context) error {
	id, name, err := named(c)
	if err != nil {
		return fail(c, err)
	}
	m, err := h.svc.RenameModule(c.Request().Context(), h.tenant, id, name)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, m)
}

func (h handlers) removeModule(c echo.Context) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return fail(c, ErrInvalid)
	}
	if err := h.svc.RemoveModule(c.Request().Context(), h.tenant, id); err != nil {
		return fail(c, err)
	}
	return c.NoContent(http.StatusNoContent)
}

// named reads a request that gives what the path names by id a name.
func named(c echo.Context) (uuid.UUID, string, error) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return uuid.Nil, "", ErrInvalid
	}
	var in NamePayload
	if err := c.Bind(&in); err != nil {
		return uuid.Nil, "", ErrInvalid
	}
	return id, in.Name, nil
}

func fail(c echo.Context, err error) error {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrSystemNotFound), errors.Is(err, ErrNotStanding),
		errors.Is(err, ErrModuleNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrNameTaken), errors.Is(err, ErrSystemNameTaken), errors.Is(err, ErrStandsAlready),
		errors.Is(err, ErrSystemHasModules), errors.Is(err, ErrModuleNameTaken), errors.Is(err, ErrModuleHasInstances):
		status = http.StatusConflict
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrNotPlaced):
		status = http.StatusBadRequest
	}
	return c.JSON(status, map[string]string{"detail": err.Error()})
}
