// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package tasks

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/aurelion-solutions/backplane/internal/integrations/connectors"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts /connector-tasks under g.
func RegisterRoutes(g *echo.Group, svc *Service) {
	g.POST("/connector-tasks", sendHandler(svc))
	g.POST("/connector-tasks/install", installHandler(svc))
	g.GET("/connector-tasks", listHandler(svc))
	g.GET("/connector-tasks/:task_id", getHandler(svc))
}

func sendHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req SendRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody(ErrInvalidTask))
		}
		task, err := svc.Send(c.Request().Context(), req)
		switch {
		case errors.Is(err, ErrInvalidTask):
			return c.JSON(http.StatusBadRequest, errorBody(err))
		case errors.Is(err, connectors.ErrInstanceNotFound), errors.Is(err, ErrApplicationNotFound):
			return c.JSON(http.StatusNotFound, errorBody(err))
		case errors.Is(err, connectors.ErrNoMatchingInstance):
			// Nothing is wrong with the request: no connector fits it now.
			return c.JSON(http.StatusConflict, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		// Accepted, not done: the result is read later by the task's id.
		return c.JSON(http.StatusAccepted, NewTaskWire(task, svc.Now()))
	}
}

// InstallRequest is the body of POST /connector-tasks/install: the
// system, by id or code, whose machine the agent goes on.
type InstallRequest struct {
	Application string `json:"application"`
}

func installHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		var req InstallRequest
		if err := c.Bind(&req); err != nil || req.Application == "" {
			return c.JSON(http.StatusBadRequest, map[string]string{"detail": "application names the system, by id or code"})
		}
		task, err := svc.Install(c.Request().Context(), req.Application)
		switch {
		case errors.Is(err, ErrInvalidTask):
			return c.JSON(http.StatusBadRequest, errorBody(err))
		case errors.Is(err, ErrApplicationNotFound):
			return c.JSON(http.StatusNotFound, errorBody(err))
		case errors.Is(err, ErrNoAgentPackage), errors.Is(err, connectors.ErrNoMatchingInstance):
			return c.JSON(http.StatusConflict, errorBody(err))
		case err != nil:
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusAccepted, NewTaskWire(task, svc.Now()))
	}
}

func listHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		limit, _ := strconv.Atoi(c.QueryParam("limit"))
		filter := ListFilter{Connector: c.QueryParam("connector"), TargetName: c.QueryParam("target_name"), Limit: limit}
		if since := c.QueryParam("ended_since"); since != "" {
			at, err := time.Parse(time.RFC3339Nano, since)
			if err != nil {
				return c.JSON(http.StatusBadRequest, map[string]string{"detail": "ended_since must be a time like 2026-01-02T15:04:05Z"})
			}
			filter.EndedSince = at
		}
		found, err := svc.List(c.Request().Context(), filter)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		now := svc.Now()
		out := make([]TaskWire, 0, len(found))
		for _, task := range found {
			out = append(out, NewTaskWire(task, now))
		}
		return c.JSON(http.StatusOK, out)
	}
}

func getHandler(svc *Service) echo.HandlerFunc {
	return func(c echo.Context) error {
		id, err := uuid.Parse(c.Param("task_id"))
		if err != nil {
			return c.JSON(http.StatusNotFound, errorBody(ErrTaskNotFound))
		}
		detail, err := svc.Get(c.Request().Context(), id)
		if err != nil {
			if errors.Is(err, ErrTaskNotFound) {
				return c.JSON(http.StatusNotFound, errorBody(err))
			}
			return c.JSON(http.StatusInternalServerError, errorBody(err))
		}
		return c.JSON(http.StatusOK, NewTaskDetailWire(detail, svc.Now()))
	}
}

func errorBody(err error) map[string]string {
	return map[string]string{"detail": err.Error()}
}
