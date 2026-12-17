// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package incidents

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/platform/itsm"
)

const (
	defaultLimit = 50
	maxLimit     = 500
	defaultFound = 10
	maxFound     = 50
)

// Caller is who calls: the product, by its OAuth client, and the subject of
// its token.
type Caller struct{ Product, Subject string }

// RegisterRoutes mounts the incidents surface on g, scoped to tenant until
// per-tenant resolution lands. caller reads who calls off the request.
func RegisterRoutes(g *echo.Group, svc *Service, tenant uuid.UUID, caller func(echo.Context) Caller) {
	h := handlers{svc: svc, tenant: tenant, caller: caller}
	g.GET("/incidents", h.list)
	g.POST("/incidents", h.open)
	g.GET("/incidents/keeper", h.keeper)
	g.GET("/incidents/tally", h.tally)
	g.PUT("/incidents/keyed", h.keep)
	g.PATCH("/incidents/keyed", h.patchKeyed)
	g.POST("/incidents/keyed/moves", h.moveKeyed)
	g.GET("/incidents/:number", h.get)
	g.PATCH("/incidents/:number", h.patch)
	g.GET("/incidents/:number/history", h.history)
	g.GET("/incidents/:number/ways", h.ways)
	g.POST("/incidents/:number/moves", h.move)
	g.POST("/incidents/:number/objects", h.objects)
	g.GET("/incident-people", h.people)
	g.GET("/incident-teams", h.teams)
	g.GET("/incident-stages", h.graph)
	g.POST("/incident-stages", h.saveGraph)
	g.GET("/incident-stages/:version", h.graph)
}

type handlers struct {
	svc    *Service
	tenant uuid.UUID
	caller func(echo.Context) Caller
}

// items is the envelope of a list that is told whole.
type items[T any] struct {
	Items []T `json:"items"`
}

func whole[T any](c echo.Context, rows []T, err error) error {
	if rows == nil {
		rows = []T{}
	}
	return answer(c, http.StatusOK, items[T]{rows}, err)
}

func answer(c echo.Context, status int, body any, err error) error {
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(status, body)
}

func one(c echo.Context, status int, i *Incident, err error) error {
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(status, view(i))
}

// bind reads the body into in. by is who did it: the person the product
// names, or whoever the token is of.
func (h handlers) bind(c echo.Context, in any, by *string) error {
	if err := (&echo.DefaultBinder{}).BindBody(c, in); err != nil {
		return fault(ErrInvalid, "the body does not read")
	}
	if *by == "" {
		*by = h.caller(c).Subject
	}
	return nil
}

func number(c echo.Context) string {
	n, err := url.PathUnescape(c.Param("number"))
	if err != nil {
		return c.Param("number")
	}
	return n
}

func limit(c echo.Context, byDefault, most int) (int, error) {
	raw := c.QueryParam("limit")
	if raw == "" {
		return byDefault, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > most {
		return 0, fault(ErrInvalid, "limit is 1 to %d", most)
	}
	return n, nil
}

func (h handlers) list(c echo.Context) error {
	n, err := limit(c, defaultLimit, maxLimit)
	if err != nil {
		return fail(c, err)
	}
	rows, total, err := h.svc.List(c.Request().Context(), h.tenant, Filter{
		Product: c.QueryParam("product"), Key: c.QueryParam("key"), Under: c.QueryParam("under"),
		After: c.QueryParam("after"), Limit: n + 1,
	})
	if err != nil {
		return fail(c, err)
	}
	page := ListResponse{Items: []View{}, Total: total}
	if len(rows) > n {
		rows = rows[:n]
		page.Next = rows[n-1].Number
	}
	for _, i := range rows {
		page.Items = append(page.Items, view(i))
	}
	return c.JSON(http.StatusOK, page)
}

func (h handlers) open(c echo.Context) error {
	var in OpenPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	i, err := h.svc.Open(c.Request().Context(), h.tenant, h.caller(c).Product, in)
	return one(c, http.StatusCreated, i, err)
}

func (h handlers) keeper(c echo.Context) error { return c.JSON(http.StatusOK, h.svc.Keeper()) }

func (h handlers) tally(c echo.Context) error {
	t, err := h.svc.Tally(c.Request().Context(), h.tenant, c.QueryParam("product"))
	return answer(c, http.StatusOK, t, err)
}

func (h handlers) keep(c echo.Context) error {
	var in KeepPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	kept, err := h.svc.Keep(c.Request().Context(), h.tenant, h.caller(c).Product, in)
	return answer(c, http.StatusOK, kept, err)
}

func (h handlers) patchKeyed(c echo.Context) error {
	var in PatchKeyedPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	i, err := h.svc.PatchKeyed(c.Request().Context(), h.tenant, h.caller(c).Product, in)
	return one(c, http.StatusOK, i, err)
}

func (h handlers) moveKeyed(c echo.Context) error {
	var in MoveKeyedPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	i, moved, err := h.svc.MoveKeyed(c.Request().Context(), h.tenant, h.caller(c).Product, in)
	if err != nil {
		return fail(c, err)
	}
	return c.JSON(http.StatusOK, map[string]any{"number": i.Number, "stage": i.Stage, "moved": moved})
}

func (h handlers) get(c echo.Context) error {
	i, err := h.svc.Get(c.Request().Context(), h.tenant, number(c))
	return one(c, http.StatusOK, i, err)
}

func (h handlers) patch(c echo.Context) error {
	var in PatchPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	i, err := h.svc.Patch(c.Request().Context(), h.tenant, number(c), in)
	return one(c, http.StatusOK, i, err)
}

func (h handlers) history(c echo.Context) error {
	told, err := h.svc.History(c.Request().Context(), h.tenant, number(c))
	return answer(c, http.StatusOK, told, err)
}

func (h handlers) ways(c echo.Context) error {
	rows, err := h.svc.Ways(c.Request().Context(), h.tenant, number(c))
	return whole(c, rows, err)
}

func (h handlers) move(c echo.Context) error {
	var in MovePayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	i, err := h.svc.Move(c.Request().Context(), h.tenant, number(c), in)
	return one(c, http.StatusOK, i, err)
}

func (h handlers) objects(c echo.Context) error {
	var in ObjectsPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	i, err := h.svc.ChangeObjects(c.Request().Context(), h.tenant, number(c), in)
	return one(c, http.StatusOK, i, err)
}

func (h handlers) people(c echo.Context) error {
	n, err := limit(c, defaultFound, maxFound)
	if err != nil {
		return fail(c, err)
	}
	rows, err := h.svc.FindPeople(c.Request().Context(), h.tenant, h.caller(c).Product, c.QueryParam("q"), c.QueryParam("team"), n)
	return whole(c, rows, err)
}

func (h handlers) teams(c echo.Context) error {
	n, err := limit(c, defaultFound, maxFound)
	if err != nil {
		return fail(c, err)
	}
	rows, err := h.svc.FindTeams(c.Request().Context(), h.tenant, c.QueryParam("q"), n)
	return whole(c, rows, err)
}

func (h handlers) graph(c echo.Context) error {
	version := 0
	if raw := c.Param("version"); raw != "" {
		var err error
		if version, err = strconv.Atoi(raw); err != nil || version < 1 {
			return fail(c, fault(ErrInvalid, "a version is a number from 1"))
		}
	}
	g, err := h.svc.Graph(c.Request().Context(), h.tenant, version)
	return answer(c, http.StatusOK, g, err)
}

func (h handlers) saveGraph(c echo.Context) error {
	var in GraphPayload
	if err := h.bind(c, &in, &in.By); err != nil {
		return fail(c, err)
	}
	g, err := h.svc.SaveGraph(c.Request().Context(), h.tenant, in)
	return answer(c, http.StatusCreated, g, err)
}

func fail(c echo.Context, err error) error {
	status := http.StatusInternalServerError
	var refused *itsm.RefusedError
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrInvalid):
		status = http.StatusBadRequest
	case errors.Is(err, ErrNotTaken):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrNoWay):
		status = http.StatusConflict
	case errors.Is(err, ErrChangedThere):
		status = http.StatusPreconditionFailed
	case errors.As(err, &refused):
		status = http.StatusBadGateway
	}
	return c.JSON(status, map[string]string{"detail": err.Error()})
}
