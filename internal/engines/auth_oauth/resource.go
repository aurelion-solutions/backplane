// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import (
	"net/http"

	"github.com/labstack/echo/v4"
)

// ResourceMetadataPath is where the backplane tells a client where its
// tokens come from (RFC 9728): a client given only the backplane's address
// learns the issuer to sign in at.
const ResourceMetadataPath = "/.well-known/oauth-protected-resource"

type resourceMetadata struct {
	Resource               string   `json:"resource"`
	AuthorizationServers   []string `json:"authorization_servers"`
	ScopesSupported        []string `json:"scopes_supported"`
	BearerMethodsSupported []string `json:"bearer_methods_supported"`
}

// RegisterResourceMetadata serves the backplane's protected-resource
// metadata, open to anyone: it names the issuer, nothing secret.
func RegisterResourceMetadata(e *echo.Echo, issuer string) {
	e.GET(ResourceMetadataPath, func(c echo.Context) error {
		return c.JSON(http.StatusOK, resourceMetadata{
			Resource:               origin(c),
			AuthorizationServers:   []string{issuer},
			ScopesSupported:        []string{ScopeRead, ScopeWrite},
			BearerMethodsSupported: []string{"header"},
		})
	})
}

// origin is the backplane's address as the client reached it: behind the
// Gateway the scheme comes from X-Forwarded-Proto, the host from Host.
func origin(c echo.Context) string {
	return c.Scheme() + "://" + c.Request().Host
}
