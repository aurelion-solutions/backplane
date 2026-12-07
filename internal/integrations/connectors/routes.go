// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package connectors

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts /connector-instances under g.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.GET("/connector-instances", listHandler(svc))
	g.GET("/connector-instances/:instance_id", getHandler(svc))
	g.POST("/connector-instances", registerHandler(svc))
	g.PATCH("/connector-instances/:instance_id", setTagsHandler(svc))
	g.DELETE("/connector-instances/:instance_id", removeHandler(svc))
}

func registerHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req RegisterRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(ErrInvalidName))
		}
		inst, registration, err := svc.Register(c.Request().Context(), req.Name, req.Tags)
		if err != nil {
			if errors.Is(err, ErrInvalidName) || errors.Is(err, ErrInvalidTags) {
				return c.JSON(http.StatusBadRequest, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusCreated, RegisterResponse{
			InstanceWire: NewInstanceWire(inst),
			Registration: registration,
		})
	}
}

func setTagsHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req TagsRequest
		if err := c.Bind(&req); err != nil || req.Tags == nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"detail": ErrInvalidTags.Error() + ": the body is {\"tags\": [...]}"})
		}
		inst, err := svc.SetTags(c.Request().Context(), c.Param("instance_id"), req.Tags)
		switch {
		case errors.Is(err, ErrInvalidTags):
			return c.JSON(http.StatusBadRequest, errorBody(err))
		case errors.Is(err, ErrInstanceNotFound):
			return c.JSON(http.StatusNotFound, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, NewInstanceWire(inst))
	}
}

func removeHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		err := svc.Remove(c.Request().Context(), c.Param("instance_id"))
		if err != nil {
			if errors.Is(err, ErrInstanceNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.NoContent(http.StatusNoContent)
	}
}

func listHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		instances, err := svc.List(c.Request().Context())
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		out := make([]InstanceWire, 0, len(instances))
		for _, inst := range instances {
			out = append(out, NewInstanceWire(inst))
		}
		return c.JSON(http.StatusOK, out)
	}
}

func getHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		inst, err := svc.Get(c.Request().Context(), c.Param("instance_id"))
		if err != nil {
			if errors.Is(err, ErrInstanceNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, NewInstanceWire(inst))
	}
}

func errorBody(err error) map[string]string {
	return map[string]string{"detail": err.Error()}
}
