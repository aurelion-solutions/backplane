// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package login

import (
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// passkeyStateCookie holds the signed, short-lived WebAuthn ceremony state
// between the login begin and finish calls. It is not a session — just the
// challenge, integrity-protected by the engine's HMAC.
const passkeyStateCookie = "aurelion_passkey_login"

// passkeyBeginHandler starts a usernameless passkey login: it returns the
// assertion options for navigator.credentials.get and stashes the ceremony
// state in a short-lived cookie.
func passkeyBeginHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		if deps.Passkey == nil {
			return c.JSON(http.StatusNotImplemented, errorBody{Error: "passkey_unsupported"})
		}
		options, state, err := deps.Passkey.BeginLogin(c.Request().Context())
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		setStateCookie(c, deps, passkeyStateCookie, state)
		return c.Blob(http.StatusOK, echo.MIMEApplicationJSON, options)
	}
}

// passkeyFinishHandler verifies the assertion against the ceremony state and,
// on success, mints the SSO session — the passkey is the first factor.
func passkeyFinishHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		if deps.Passkey == nil {
			return c.JSON(http.StatusNotImplemented, errorBody{Error: "passkey_unsupported"})
		}
		cookie, err := c.Cookie(passkeyStateCookie)
		if err != nil || cookie.Value == "" {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "no_ceremony"})
		}
		clearStateCookie(c, deps, passkeyStateCookie)

		body, err := io.ReadAll(c.Request().Body)
		if err != nil {
			return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request"})
		}
		sub, err := deps.Passkey.FinishLogin(c.Request().Context(), cookie.Value, body)
		if err != nil {
			recordAttempt(c, deps, uuid.Nil, "", OutcomeFailed, methodPasskey)
			return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_passkey"})
		}
		return issueSession(c, deps, sessionSubject{
			TenantID:  sub.TenantID,
			SubjectID: sub.ID,
			Username:  sub.Username,
		}, false, methodPasskey)
	}
}

// setStateCookie writes a short-lived httpOnly ceremony-state cookie.
func setStateCookie(c echo.Context, deps Deps, name, value string) {
	c.SetCookie(&http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300, // 5 minutes — the ceremony window
	})
}

func clearStateCookie(c echo.Context, deps Deps, name string) {
	c.SetCookie(&http.Cookie{
		Name:     name,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   deps.Secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
