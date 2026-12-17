// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package oauth is the PDP transport for the OAuth 2.1 / OIDC
// authorization server (internal/engines/auth_oauth).
//
// Thin HTTP adapter — parse the request, call the engine, map the
// result (or an engine error) to the RFC-shaped response. It hosts the
// first cut of the standard endpoints:
//
//	POST /token                              client_credentials grant
//	POST /introspect                         RFC 7662 token introspection
//	GET  /sign-ins/{sid}                     who a person signed in to a product is now
//	DELETE /sign-ins/{sid}                   signs them out of the platform
//	GET  /jwks.json                          public signing keys
//	GET  /.well-known/openid-configuration   OIDC discovery
//	GET  /.well-known/oauth-authorization-server  RFC 8414 metadata
//
// Client authentication accepts client_secret_post (form body) and
// client_secret_basic (Authorization header). Tenant resolution is a
// later slice (realm = tenant); for now the host wires a default tenant.
package oauth
