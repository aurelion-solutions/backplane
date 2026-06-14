<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# inventory/login_tokens

Short-lived state behind **passwordless email login** (magic link / one-time
code). A row is minted when a link is requested and consumed exactly once
when the link is followed. Persistence only — model + repository, no routes.

## Table `login_tokens`

| Column | Notes |
|---|---|
| `id` | uuid pk |
| `tenant_id`, `subject_id` | tenant + the directory user the token logs in |
| `email` | the address the link was sent to (display / audit) |
| `token_hash` | SHA-256 hex of the opaque token — **raw token only in the emailed link**, never stored |
| `purpose` | `login` today (recovery / invite are future) |
| `expires_at` | ~15m ceiling |

## Single-use

`Consume` is a `DELETE ... RETURNING`: the row is read and removed in one
statement, so a replay of the same token deletes zero rows and gets
`ErrNotFound`. There is no `used` flag — deletion *is* the mechanism. Expiry
is checked by the [`auth_magiclink`](../../engines/auth_magiclink/) engine
after consuming.

## Layering

The engine reads/writes through its narrow `TokenStore` port; the
composition root wires this repository behind it. Migration
`20260609100000_login_tokens` (no seed). The same single-use + hashed-bearer
discipline as [`authorization_codes`](../authorization_codes/) and
[`sessions`](../sessions/).
