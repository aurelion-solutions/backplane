// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package passkey

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_passkey"
)

// RegisterRoutes mounts the passkey self-service surface on g. Every route
// is authenticated by the caller's own SSO session — a human manages only
// their own credentials. (The passkey *login* ceremony, which has no
// session yet, lives in the login transport.)
func RegisterRoutes(g *echo.Group, deps Deps) {
	g.GET("/passkeys", listHandler(deps))
	g.POST("/passkeys/register/begin", registerBeginHandler(deps))
	g.POST("/passkeys/register/finish", registerFinishHandler(deps))
	g.DELETE("/passkeys/:id", deleteHandler(deps))
}

func listHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		list, err := deps.Passkey.List(c.Request().Context(), deps.DefaultTenant, subject.ID)
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.JSON(http.StatusOK, list)
	}
}

func registerBeginHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		options, state, err := deps.Passkey.BeginRegistration(c.Request().Context(), auth_passkey.Subject{
			ID:       subject.ID,
			TenantID: deps.DefaultTenant,
			Username: subject.Username,
		})
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		setStateCookie(c, deps, state)
		return c.Blob(http.StatusOK, echo.MIMEApplicationJSON, options)
	}
}

func registerFinishHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		cookie, err := c.Cookie(stateCookie)
		if err != nil || cookie.Value == "" {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "no_ceremony"})
		}
		clearStateCookie(c, deps)

		var req registerFinishRequest
		if err := c.Bind(&req); err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		err = deps.Passkey.FinishRegistration(c.Request().Context(), auth_passkey.Subject{
			ID:       subject.ID,
			TenantID: deps.DefaultTenant,
			Username: subject.Username,
		}, cookie.Value, req.Response, req.Name)
		switch {
		case err == nil:
			return c.NoContent(http.StatusNoContent)
		case errors.Is(err, auth_passkey.ErrInvalidState):
			return c.JSON(http.StatusBadRequest, errorBody{Error: "no_ceremony"})
		case errors.Is(err, auth_passkey.ErrCeremonyFailed):
			return c.JSON(http.StatusBadRequest, errorBody{Error: "registration_failed"})
		default:
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
	}
}

func deleteHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		subject, ok := resolve(c, deps)
		if !ok {
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "no_session"})
		}
		id, err := uuid.Parse(c.Param("id"))
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_id"})
		}
		err = deps.Passkey.Delete(c.Request().Context(), deps.DefaultTenant, subject.ID, id)
		switch {
		case err == nil:
			return c.NoContent(http.StatusNoContent)
		case errors.Is(err, auth_passkey.ErrNotFound):
			return c.JSON(http.StatusNotFound, errorBody{Error: "not_found"})
		default:
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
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

func setStateCookie(c echo.Context, deps Deps, value string) {
	c.SetCookie(&http.Cookie{
		Name:     stateCookie,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300,
	})
}

func clearStateCookie(c echo.Context, deps Deps) {
	c.SetCookie(&http.Cookie{
		Name:     stateCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
