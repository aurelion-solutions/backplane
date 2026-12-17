// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

package auth_oauth

import "errors"

// Engine-scoped errors. The transport maps these to RFC 6749 error
// codes (invalid_client, unauthorized_client, invalid_scope, …).
var (
	// ErrInvalidClient — unknown client, wrong secret, or a client that
	// cannot use this grant. Deliberately indistinct: never reveal
	// whether the client_id existed.
	ErrInvalidClient = errors.New("auth_oauth: invalid client")
	// ErrUnauthorizedClient — the client is authenticated but not
	// allowed to use the requested grant.
	ErrUnauthorizedClient = errors.New("auth_oauth: client not authorized for grant")
	// ErrUnsupportedGrant — grant_type not implemented.
	ErrUnsupportedGrant = errors.New("auth_oauth: unsupported grant type")
	// ErrInvalidScope — a requested scope is not allowed for the client.
	ErrInvalidScope = errors.New("auth_oauth: invalid scope")
	// ErrInvalidToken — signature, expiry, or issuer check failed.
	ErrInvalidToken = errors.New("auth_oauth: invalid token")

	// ErrInvalidRedirectURI — the redirect_uri matches none registered for
	// the client. Fatal at /authorize: the server must NOT
	// redirect to an unregistered URI, so this is shown, never forwarded.
	ErrInvalidRedirectURI = errors.New("auth_oauth: invalid redirect_uri")
	// ErrAccessDenied — the person is suspended, gone, or has no role in a
	// client that asks for one.
	ErrAccessDenied = errors.New("auth_oauth: access denied")
	// ErrUnsupportedResponseType — response_type other than "code".
	ErrUnsupportedResponseType = errors.New("auth_oauth: unsupported response_type")
	// ErrInvalidRequest — a required authorize parameter is missing or
	// malformed (e.g. no PKCE challenge, which OAuth 2.1 mandates).
	ErrInvalidRequest = errors.New("auth_oauth: invalid request")
	// ErrInvalidGrant — the authorization code is unknown, expired,
	// already used, or its PKCE / redirect_uri / client binding does not
	// match. Deliberately indistinct.
	ErrInvalidGrant = errors.New("auth_oauth: invalid grant")
)
