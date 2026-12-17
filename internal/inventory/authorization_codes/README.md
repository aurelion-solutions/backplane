<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# inventory/authorization_codes

Short-lived state behind the OAuth 2.1 **authorization-code grant**. A row
is minted at `/authorize` (after the human has an SSO session) and consumed
exactly once at `/token`. Persistence only — model + repository, no routes:
codes are never listed or exposed.

## Table `authorization_codes`

| Column | Notes |
|---|---|
| `id` | uuid pk |
| `tenant_id` | tenant scope |
| `code_hash` | SHA-256 hex of the opaque code — **raw code is never stored** (it lives only in the redirect), so a leaked row can't be exchanged |
| `client_id`, `redirect_uri` | pinned at mint; the exchange must present the same pair |
| `subject_id` | the directory user the human authenticated as — becomes the `sub` of the id_token; who they are is read when the code is exchanged |
| `scope` | granted scope (space-delimited) |
| `code_challenge`, `code_challenge_method` | PKCE binding, verified at `/token` (`S256` only) |
| `nonce` | OIDC nonce, echoed into the id_token |
| `expires_at` | ~60s ceiling |

## Single-use

`Consume` is a `DELETE ... RETURNING`: the row is read and removed in one
statement, so a replay of the same code deletes zero rows and gets
`ErrNotFound`. There is no `used` flag — deletion *is* the mechanism.
Expiry is checked by the [`auth_oauth`](../../engines/auth_oauth/) engine
after consuming.

## Layering

The engine reads/writes through its narrow `CodeStore` port; the
composition root (`cmd/pdp`) wires this repository behind it, so
`auth_oauth` imports neither inventory nor bun. Migration
`20260608110000_authorization_codes` (no seed).
