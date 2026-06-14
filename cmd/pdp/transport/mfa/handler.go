// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package mfa

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_mfa"
)

// RegisterRoutes mounts the MFA self-service surface on g. Every route is
// authenticated by the caller's own SSO session — a human manages only
// their own factors.
func RegisterRoutes(g *echo.Group, deps Deps) {
	g.GET("/mfa", statusHandler(deps))
	g.POST("/mfa/totp/enroll", enrollHandler(deps))
	g.POST("/mfa/totp/confirm", confirmHandler(deps))
	g.DELETE("/mfa/totp", disableHandler(deps))
}

func statusHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		has, err := deps.MFA.HasActive(c.Request().Context(), deps.DefaultTenant, subject.ID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.JSON(http.StatusOK, statusBody{Enrolled: has})
	}
}

func enrollHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		res, err := deps.MFA.BeginEnroll(c.Request().Context(), deps.DefaultTenant, subject.ID, subject.Username)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.JSON(http.StatusOK, enrollBody{Secret: res.Secret, OtpauthURL: res.OtpauthURL})
	}
}

func confirmHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		var req codeRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		err := deps.MFA.ConfirmEnroll(c.Request().Context(), deps.DefaultTenant, subject.ID, req.Code)
		switch {
		case err == nil:
			return c.NoContent(http.StatusNoContent)
		case errors.Is(err, auth_mfa.ErrInvalidCode):
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_code"})
		case errors.Is(err, auth_mfa.ErrNoFactor):
			return c.JSON(http.StatusBadRequest, errorBody{Error: "no_pending_factor"})
		default:
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
	}
}

func disableHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		if err := deps.MFA.Disable(c.Request().Context(), deps.DefaultTenant, subject.ID); err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.NoContent(http.StatusNoContent)
	}
}

// resolve reads the SSO cookie and turns it into the acting subject.
func resolve(c echo.Context, deps Deps) (*Subject, bool) {
	cookie, err := c.Cookie(deps.cookieName())
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	subject, err := deps.Sessions.Resolve(c.Request().Context(), deps.DefaultTenant, cookie.Value)
	if err != nil || subject == nil {
		return nil, false
	}
	return subject, true
}
