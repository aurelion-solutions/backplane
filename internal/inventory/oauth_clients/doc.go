// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Package oauth_clients is the persistent store for OAuth 2.1 / OIDC
// client registrations.
//
// A client is a registered relying party or machine identity that may
// request tokens from the authorization server (internal/engines/
// auth_oauth). This slice is state only — model + repository, no business
// logic. The engine reads clients through a narrow port and decides what
// a client may do; this package just persists the rows.
//
// Natural key: (tenant_id, client_id). Every client is scoped to a
// tenant — cross-tenant client_id collisions are allowed, cross-tenant
// token validity is not (enforced by the engine, not here).
package oauth_clients
