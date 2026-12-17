// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package directory_users

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

const maxPage = 500

// RegisterRoutes mounts the people surface on g, scoped to tenant until
// per-tenant resolution lands.
func RegisterRoutes(g *echo.Group, svc *Service, tenant uuid.UUID) {
	h := handlers{svc: svc, tenant: tenant}
	g.GET("/directory-users", h.list)
	g.POST("/directory-users", h.create)
	g.GET("/directory-users/:id", h.get)
	g.PATCH("/directory-users/:id", h.patch)
	g.PUT("/directory-users/:id/roles/:client_id", h.setRole)
	g.DELETE("/directory-users/:id/roles/:client_id", h.removeRole)
}

type handlers struct {
	svc    *Service
	tenant uuid.UUID
}

func (h handlers) list(c echo.Context) error {
	f := Filter{
		Query:    c.QueryParam("q"),
		ClientID: c.QueryParam("client_id"),
		Status:   c.QueryParam("status"),
		Limit:    min(max(parseIntDefault(c.QueryParam("limit"), 100), 1), maxPage),
		Offset:   max(parseIntDefault(c.QueryParam("offset"), 0), 0),
	}
	if raw := c.QueryParam("team_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return c.JSON(http.StatusBadRequest, detail("team_id is not an id"))
		}
		f.TeamID = id
	}
	rows, total, err := h.svc.List(c.Request().Context(), h.tenant, f)
	if err != nil {
		return fail(c, err)
	}
	items := make([]UserView, 0, len(rows))
	for _, row := range rows {
		items = append(items, view(row))
	}
	return c.JSON(http.StatusOK, ListResponse{Items: items, Total: total, Limit: f.Limit, Offset: f.Offset})
}

func (h handlers) create(c echo.Context) error {
	var in CreatePayload
	if err := c.Bind(&in); err != nil {
		return c.JSON(http.StatusBadRequest, detail("the body is not a person"))
	}
	u, err := h.svc.Create(c.Request().Context(), h.tenant, in)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusCreated, view(u))
}

func (h handlers) get(c echo.Context) error {
	return h.one(c, func(id uuid.UUID) (*DirectoryUser, error) {
		return h.svc.Get(c.Request().Context(), h.tenant, id)
	})
}

func (h handlers) patch(c echo.Context) error {
	return h.one(c, func(id uuid.UUID) (*DirectoryUser, error) {
		var in PatchPayload
		if err := c.Bind(&in); err != nil {
			return nil, ErrInvalid
		}
		return h.svc.Update(c.Request().Context(), h.tenant, id, in)
	})
}

func (h handlers) setRole(c echo.Context) error {
	return h.one(c, func(id uuid.UUID) (*DirectoryUser, error) {
		var in RolePayload
		if err := c.Bind(&in); err != nil {
			return nil, ErrInvalid
		}
		return h.svc.SetRole(c.Request().Context(), h.tenant, id, c.Param("client_id"), in.Role)
	})
}

func (h handlers) removeRole(c echo.Context) error {
	return h.one(c, func(id uuid.UUID) (*DirectoryUser, error) {
		return h.svc.RemoveRole(c.Request().Context(), h.tenant, id, c.Param("client_id"))
	})
}

// one answers with the person do returns for the id in the path.
func (h handlers) one(c echo.Context, do func(id uuid.UUID) (*DirectoryUser, error)) error {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, detail("not an id"))
	}
	u, err := do(id)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, view(u))
}

func fail(c echo.Context, err error) error {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrNameTaken):
		status = http.StatusConflict
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrUnknownClient), errors.Is(err, ErrUnknownRole):
		status = http.StatusBadRequest
	}
	return c.JSON(status, detail(err.Error()))
}

func detail(s string) map[string]string { return map[string]string{"detail": s} }

func view(u *DirectoryUser) UserView {
	roles := u.Roles
	if roles == nil {
		roles = map[string]string{}
	}
	return UserView{
		ID:          u.ID,
		Username:    u.Username,
		Email:       u.Email,
		DisplayName: u.DisplayName,
		Status:      u.Status,
		Roles:       roles,
		CreatedAt:   u.CreatedAt,
		SignedInAt:  u.SignedInAt,
	}
}

func parseIntDefault(raw string, def int) int {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}
