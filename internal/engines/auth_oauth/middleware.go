// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"net/http"
	"slices"
	"strings"

	"github.com/labstack/echo/v4"
)

// Scopes of the backplane's API. ScopeWrite includes ScopeRead.
const (
	ScopeRead  = "backplane:read"
	ScopeWrite = "backplane:write"
)

// ClaimsKey is where RequireToken puts the caller's *Claims in the echo
// context.
const ClaimsKey = "auth_oauth.claims"

// RequireToken lets a request through only with a bearer token v accepts
// and the scope the method needs: ScopeRead for GET and HEAD, ScopeWrite
// for the rest. No token or a bad one is 401, a token without the scope
// is 403.
func RequireToken(v *Verifier) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			raw, ok := bearer(c.Request().Header.Get(echo.HeaderAuthorization))
			if !ok {
				return refuse(c, http.StatusUnauthorized, "a bearer token is required", "")
			}
			claims, err := v.Verify(raw)
			if err != nil {
				return refuse(c, http.StatusUnauthorized, "the token is not valid", "invalid_token")
			}
			need := ScopeWrite
			if m := c.Request().Method; m == http.MethodGet || m == http.MethodHead {
				need = ScopeRead
			}
			if !grants(claims.Scope, need) {
				return refuse(c, http.StatusForbidden, "the token does not grant "+need, "insufficient_scope")
			}
			c.Set(ClaimsKey, claims)
			return next(c)
		}
	}
}

func bearer(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	return token, ok && strings.EqualFold(scheme, "Bearer") && token != ""
}

func grants(scope, need string) bool {
	have := strings.Fields(scope)
	return slices.Contains(have, need) || (need == ScopeRead && slices.Contains(have, ScopeWrite))
}

// refuse answers in the backplane's error shape, with the RFC 6750
// challenge a client reads to know it must (re)authenticate and, after
// RFC 9728, where to learn the issuer to do it at.
func refuse(c echo.Context, status int, detail, code string) error {
	challenge := `Bearer realm="backplane", resource_metadata="` + origin(c) + ResourceMetadataPath + `"`
	if code != "" {
		challenge += `, error="` + code + `"`
	}
	c.Response().Header().Set(echo.HeaderWWWAuthenticate, challenge)
	return c.JSON(status, map[string]string{"detail": detail})
}
