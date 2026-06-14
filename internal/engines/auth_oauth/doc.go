// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package auth_oauth is the OAuth 2.1 / OpenID Connect authorization
// server engine. It issues and validates tokens; it is the only place
// in Aurelion that signs a token.
//
// This is the thin first cut: the client_credentials grant. The engine
//
//   - authenticates a confidential client (client_id + secret),
//   - mints a JWS-signed JWT access token (RS256),
//   - validates incoming tokens against its public key set.
//
// It reads clients through the narrow ClientStore port — the composition
// root wires the concrete inventory/oauth_clients repository in, so the
// engine never imports inventory or bun. Signing keys come from config
// (or an ephemeral dev key); key persistence and rotation, the
// authorization-code grant, sessions, DPoP, PAR, and token exchange are
// later slices.
//
// Hosted in the pdp process (cmd/pdp) — the SLO-isolated home for the
// hot auth path. The HTTP surface (token / introspect / discovery /
// jwks) lives in cmd/pdp/transport/oauth.
package auth_oauth
