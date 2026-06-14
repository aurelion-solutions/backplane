// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package oauth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/aurelion-solutions/backplane/internal/engines/auth_oauth"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

// Deps bundles what the transport needs from the host process.
type Deps struct {
	Service *auth_oauth.Service
	// DefaultTenant scopes token requests until per-tenant issuer
	// resolution lands (realm = tenant).
	DefaultTenant uuid.UUID
	// Sessions resolves the SSO-session cookie at /authorize. Nil disables
	// the authorization-code front channel (client_credentials only).
	Sessions SessionResolver
	// LoginURL is where /authorize redirects a browser without a session;
	// the original authorize URL is passed as ?return_to=.
	LoginURL string
	// CookieName overrides DefaultCookieName.
	CookieName string
}

func (d Deps) cookieName() string {
	if d.CookieName != "" {
		return d.CookieName
	}
	return DefaultCookieName
}

// RegisterRoutes mounts the OAuth surface on g.
func RegisterRoutes(g *echo.Group, deps Deps) {
	g.GET("/authorize", authorizeHandler(deps))
	g.POST("/token", tokenHandler(deps))
	g.POST("/introspect", introspectHandler(deps))
	g.GET("/jwks.json", jwksHandler(deps))
	g.GET("/.well-known/openid-configuration", metadataHandler(deps))
	g.GET("/.well-known/oauth-authorization-server", metadataHandler(deps))
}

func tokenHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		switch c.FormValue("grant_type") {
		case auth_oauth.GrantClientCredentials:
			return clientCredentialsGrant(c, deps)
		case auth_oauth.GrantAuthorizationCode:
			return authorizationCodeGrant(c, deps)
		default:
			return c.JSON(http.StatusBadRequest, errorBody{
				Error:       "unsupported_grant_type",
				Description: "supported: client_credentials, authorization_code",
			})
		}
	}
}

func clientCredentialsGrant(c echo.Context, deps Deps) error {
	clientID, secret, ok := clientCredentials(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, errorBody{Error: "invalid_client"})
	}
	resp, err := deps.Service.IssueClientCredentials(c.Request().Context(), auth_oauth.ClientCredentialsRequest{
		TenantID:     deps.DefaultTenant,
		ClientID:     clientID,
		ClientSecret: secret,
		Scope:        c.FormValue("scope"),
	})
	if err != nil {
		code, body := tokenError(err)
		return c.JSON(code, body)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, resp)
}

func authorizationCodeGrant(c echo.Context, deps Deps) error {
	// client_id comes from the form for public clients, or from Basic /
	// client_secret_post for confidential ones.
	clientID, secret, _ := clientCredentials(c)
	if clientID == "" {
		clientID = c.FormValue("client_id")
	}
	resp, err := deps.Service.ExchangeCode(c.Request().Context(), auth_oauth.CodeExchangeRequest{
		TenantID:     deps.DefaultTenant,
		Code:         c.FormValue("code"),
		RedirectURI:  c.FormValue("redirect_uri"),
		ClientID:     clientID,
		ClientSecret: secret,
		CodeVerifier: c.FormValue("code_verifier"),
	})
	if err != nil {
		code, body := tokenError(err)
		return c.JSON(code, body)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.JSON(http.StatusOK, resp)
}

// authorizeHandler is the front-channel /authorize endpoint. A browser
// arrives here (redirected by a client app); if it carries no live SSO
// session it is bounced to the login UI with ?return_to= the original
// request, and comes back once authenticated. With a session, a code is
// minted and the browser is redirected to the client's redirect_uri.
func authorizeHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		if deps.Sessions == nil {
			return c.JSON(http.StatusNotImplemented, errorBody{Error: "unsupported_response_type"})
		}

		subject, ok := resolveSession(c, deps)
		if !ok {
			return redirectToLogin(c, deps)
		}

		q := c.Request().URL.Query()
		res, err := deps.Service.Authorize(c.Request().Context(), auth_oauth.AuthorizeRequest{
			TenantID:            deps.DefaultTenant,
			ClientID:            q.Get("client_id"),
			RedirectURI:         q.Get("redirect_uri"),
			ResponseType:        q.Get("response_type"),
			Scope:               q.Get("scope"),
			State:               q.Get("state"),
			CodeChallenge:       q.Get("code_challenge"),
			CodeChallengeMethod: q.Get("code_challenge_method"),
			Nonce:               q.Get("nonce"),
			SubjectID:           subject.ID,
			SubjectUsername:     subject.Username,
		})
		if err != nil {
			return authorizeError(c, err, q.Get("redirect_uri"), q.Get("state"))
		}

		dest := appendQuery(res.RedirectURI, url.Values{
			"code":  {res.Code},
			"state": {res.State},
		})
		return c.Redirect(http.StatusFound, dest)
	}
}

// resolveSession reads the session cookie and resolves it to a subject.
func resolveSession(c echo.Context, deps Deps) (*Subject, bool) {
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

// redirectToLogin bounces an unauthenticated browser to the login UI,
// preserving the original authorize request so the flow resumes after sign
// in. Falls back to a 401 when no LoginURL is configured.
func redirectToLogin(c echo.Context, deps Deps) error {
	if deps.LoginURL == "" {
		return c.JSON(http.StatusUnauthorized, errorBody{Error: "login_required"})
	}
	returnTo := c.Scheme() + "://" + c.Request().Host + c.Request().RequestURI
	dest := appendQuery(deps.LoginURL, url.Values{"return_to": {returnTo}})
	return c.Redirect(http.StatusFound, dest)
}

// authorizeError maps an Authorize failure either to a fatal 400 (when the
// client or redirect_uri is untrustworthy — never redirect to it) or to an
// RFC 6749 §4.1.2.1 error redirect back to the client.
func authorizeError(c echo.Context, err error, redirectURI, state string) error {
	switch {
	case errors.Is(err, auth_oauth.ErrInvalidClient), errors.Is(err, auth_oauth.ErrInvalidRedirectURI):
		return c.JSON(http.StatusBadRequest, errorBody{Error: "invalid_request",
			Description: "unknown client or unregistered redirect_uri"})
	}
	dest := appendQuery(redirectURI, url.Values{
		"error": {authorizeErrorCode(err)},
		"state": {state},
	})
	return c.Redirect(http.StatusFound, dest)
}

func authorizeErrorCode(err error) string {
	switch {
	case errors.Is(err, auth_oauth.ErrUnsupportedResponseType):
		return "unsupported_response_type"
	case errors.Is(err, auth_oauth.ErrUnauthorizedClient):
		return "unauthorized_client"
	case errors.Is(err, auth_oauth.ErrInvalidScope):
		return "invalid_scope"
	case errors.Is(err, auth_oauth.ErrInvalidRequest):
		return "invalid_request"
	default:
		return "server_error"
	}
}

// appendQuery adds params to a URL, preserving any the URL already carries.
func appendQuery(raw string, params url.Values) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	for k, vs := range params {
		for _, v := range vs {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func introspectHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		raw := c.FormValue("token")
		claims, err := deps.Service.Validate(c.Request().Context(), raw)
		if err != nil {
			// RFC 7662: an invalid/expired token is not an error — it is
			// simply {"active": false}.
			return c.JSON(http.StatusOK, introspectBody{Active: false})
		}
		return c.JSON(http.StatusOK, introspectBody{
			Active:   true,
			Scope:    claims.Scope,
			ClientID: claims.ClientID,
			Sub:      claims.Subject,
			Aud:      claims.Audience,
			Iss:      claims.Issuer,
			Exp:      claims.ExpiresAt.Unix(),
			Iat:      claims.IssuedAt.Unix(),
			Jti:      claims.JwtID,
			Tenant:   claims.TenantID,
		})
	}
}

func jwksHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		b, err := json.Marshal(deps.Service.JWKS())
		if err != nil {
			return c.JSON(http.StatusInternalServerError, errorBody{Error: "server_error"})
		}
		return c.JSONBlob(http.StatusOK, b)
	}
}

func metadataHandler(deps Deps) echo.HandlerFunc {
	return func(c echo.Context) error {
		iss := strings.TrimRight(deps.Service.Issuer(), "/")
		return c.JSON(http.StatusOK, metadataBody{
			Issuer:                            deps.Service.Issuer(),
			AuthorizationEndpoint:             iss + "/authorize",
			TokenEndpoint:                     iss + "/token",
			IntrospectionEndpoint:             iss + "/introspect",
			JwksURI:                           iss + "/jwks.json",
			GrantTypesSupported:               []string{auth_oauth.GrantClientCredentials, auth_oauth.GrantAuthorizationCode},
			TokenEndpointAuthMethodsSupported: []string{"client_secret_post", "client_secret_basic", "none"},
			ResponseTypesSupported:            []string{auth_oauth.ResponseTypeCode},
			CodeChallengeMethodsSupported:     []string{"S256"},
			SigningAlgValuesSupported:         []string{"RS256"},
		})
	}
}

// clientCredentials extracts client_id + secret from either HTTP Basic
// (client_secret_basic) or the form body (client_secret_post).
func clientCredentials(c echo.Context) (id, secret string, ok bool) {
	if u, p, has := c.Request().BasicAuth(); has {
		return u, p, u != ""
	}
	id = c.FormValue("client_id")
	secret = c.FormValue("client_secret")
	return id, secret, id != ""
}

func tokenError(err error) (int, errorBody) {
	switch {
	case errors.Is(err, auth_oauth.ErrInvalidClient):
		return http.StatusUnauthorized, errorBody{Error: "invalid_client"}
	case errors.Is(err, auth_oauth.ErrUnauthorizedClient):
		return http.StatusBadRequest, errorBody{Error: "unauthorized_client"}
	case errors.Is(err, auth_oauth.ErrInvalidScope):
		return http.StatusBadRequest, errorBody{Error: "invalid_scope"}
	case errors.Is(err, auth_oauth.ErrInvalidGrant):
		return http.StatusBadRequest, errorBody{Error: "invalid_grant"}
	case errors.Is(err, auth_oauth.ErrUnsupportedGrant):
		return http.StatusBadRequest, errorBody{Error: "unsupported_grant_type"}
	default:
		return http.StatusInternalServerError, errorBody{Error: "server_error"}
	}
}
