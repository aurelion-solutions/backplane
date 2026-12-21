// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package applications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// MatchingProvider returns connector instances whose tag set satisfies
// an Application's required_connector_tags. Implemented by
// integrations/connectors via a thin adapter in the composition root so
// the applications package does not import connectors directly. The
// return type is intentionally any — the wire shape is owned by the
// connectors package and serialised by echo.Context.JSON unchanged.
type MatchingProvider interface {
	MatchingForTags(ctx context.Context, requiredTags []string, onlineOnly bool) (any, error)
}

// RegisterRoutes mounts the Application HTTP surface on g. The matcher
// parameter wires the cross-slice connectors lookup; pass nil only when
// the connectors slice is intentionally disabled.
// targets serves an application's target; nil leaves those routes out.
func RegisterRoutes(g *echo.Group, svc *Service, matcher MatchingProvider, targets *Targets) {
	g.GET("/applications", listHandler(svc))
	g.POST("/applications", createHandler(svc))
	g.PATCH("/applications/:id", patchHandler(svc))
	g.DELETE("/applications/:id", deleteHandler(svc))
	if matcher != nil {
		g.GET("/applications/:id/matching-connector-instances", matchingHandler(svc, matcher))
	}
	if targets != nil {
		g.GET("/applications/:id/target", getTargetHandler(targets))
		g.PUT("/applications/:id/target", putTargetHandler(targets))
	}
}

func getTargetHandler(targets *Targets) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		view, err := targets.Get(c.Request().Context(), id)
		if err != nil {
			return targetError(c, err)
		}
		return c.JSON(http.StatusOK, view)
	}
}

func putTargetHandler(targets *Targets) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		// Decoded by hand: Bind would mix the path's id into the block.
		var block map[string]any
		if err := json.NewDecoder(c.Request().Body).Decode(&block); err != nil || block == nil {
			return c.JSON(http.StatusBadRequest, errorBody(fmt.Errorf("%w: the target must be a JSON object", ErrInvalid)))
		}
		view, err := targets.Set(c.Request().Context(), id, block)
		if err != nil {
			return targetError(c, err)
		}
		return c.JSON(http.StatusOK, view)
	}
}

func targetError(c echo.Context, err error) error {
	switch {
	case errors.Is(err, ErrNotFound):
		return c.JSON(http.StatusNotFound, errorBody(err))
	case errors.Is(err, ErrInvalid):
		return c.JSON(http.StatusBadRequest, errorBody(err))
	case errors.Is(err, ErrNoConnector), errors.Is(err, ErrConnectorsDisagree):
		return c.JSON(http.StatusConflict, errorBody(err))
	}
	return c.JSON(http.StatusInternalServerError, errorBody(err))
}

// listHandler lists every application; with ?modules=true, or an
// ?environment=, a ?system= or a ?module=, only the instances of
// modules of those.
func listHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		env, envErr := optionalID(c.QueryParam("environment"))
		system, sysErr := optionalID(c.QueryParam("system"))
		module, modErr := optionalID(c.QueryParam("module"))
		if err := errors.Join(envErr, sysErr, modErr); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		if env != nil || system != nil || module != nil || c.QueryParam("modules") == "true" {
			apps, err := svc.Modules(c.Request().Context(), env, system, module)
			if err != nil {
				return c.JSON(http.StatusInternalServerError, errorBody(err))
			}
			return c.JSON(http.StatusOK, apps)
		}
		apps, err := svc.List(c.Request().Context())
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, apps)
	}
}

func createHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var in CreatePayload
		if err := c.Bind(&in); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		app, err := svc.Create(c.Request().Context(), in)
		switch {
		case errors.Is(err, ErrCodeAlreadyExists), errors.Is(err, ErrObjectLinked), errors.Is(err, ErrNameTaken):
			return c.JSON(http.StatusConflict, errorBody(err))
		case errors.Is(err, ErrInvalid):
			return c.JSON(http.StatusBadRequest, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusCreated, app)
	}
}

func patchHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		var in PatchPayload
		if err := c.Bind(&in); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		app, err := svc.Update(c.Request().Context(), id, in)
		switch {
		case errors.Is(err, ErrNotFound):
			return c.JSON(http.StatusNotFound, errorBody(err))
		case errors.Is(err, ErrCodeAlreadyExists), errors.Is(err, ErrNameTaken):
			return c.JSON(http.StatusConflict, errorBody(err))
		case errors.Is(err, ErrInvalid), errors.Is(err, ErrNoFields):
			return c.JSON(http.StatusBadRequest, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, app)
	}
}

func deleteHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		if err := svc.Delete(c.Request().Context(), id); err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.NoContent(http.StatusNoContent)
	}
}

func matchingHandler(svc *Service, matcher MatchingProvider) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(err))
		}
		app, err := svc.Get(c.Request().Context(), id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		onlineOnly := c.QueryParam("online_only") != "false"
		instances, err := matcher.MatchingForTags(c.Request().Context(), app.RequiredConnectorTags, onlineOnly)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, instances)
	}
}

func optionalID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %q is no id", ErrInvalid, raw)
	}
	return &id, nil
}

func errorBody(err error) map[string]string {
	return map[string]string{"detail": err.Error()}
}
