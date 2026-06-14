<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# inventory/sessions

Persistence slice for browser-bound SSO sessions — the auth-runtime state
behind Glyph's human login. Model + repository only; lifecycle and events
live in `engines/auth_session`, which reads this slice through a
narrow port (so the engine imports neither inventory nor bun, mirroring
`auth_oauth` → `oauth_clients`).

## Table `sessions`

| Column | Notes |
|---|---|
| `id` | uuid pk (internal handle) |
| `tenant_id`, `subject_id` | tenant + directory-user id; **no Principal FK** (reconciliation boundary, same as `directory_users`) |
| `username` | denormalised for listing / display |
| `token_hash` | **SHA-256 hex of the opaque cookie token** — the bearer secret is never stored, so a leaked row can't be replayed as a cookie. Unique per `(tenant_id, token_hash)` |
| `remember_me` | persistent vs session cookie |
| `created_at`, `last_seen_at`, `expires_at`, `revoked_at` | `last_seen_at` drives idle-timeout; `expires_at` is the absolute / remember-me ceiling; non-null `revoked_at` ⇒ dead regardless |

No seed — sessions are minted by logging in. Migration
`20260608090000_sessions`.

## Repository

`Create`, `GetByTokenHash` (does **not** filter revoked/expired — the
engine applies those so it can tell "unknown" from "expired"), `Touch`
(advance idle clock), `Revoke`, `ListActiveBySubject`. Every method takes
a `bun.IDB` so the caller owns the transaction.
