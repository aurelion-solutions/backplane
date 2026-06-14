<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# inventory/sign_in_attempts

Audit slice for human authentication attempts — the data behind Glyph's
sign-in log. Model + repository + a read route.

## Table `sign_in_attempts`

| Column | Notes |
|---|---|
| `id` | uuid pk |
| `tenant_id` | tenant scope |
| `username` | **as submitted** — may name no real user (a failed guess); recorded as-is, because spotting those is the point |
| `method` | factor used (`password` today) |
| `outcome` | `success` \| `failed` |
| `ip`, `user_agent` | captured from the request |
| `at` | when |

No credential material is ever stored. Migration
`20260608100000_sign_in_attempts` (no seed). `GET /sign-in-attempts`
returns `AttemptView`s, newest first.

## Who writes it

The login ceremony (`cmd/pdp/transport/login`) records every attempt —
success and failure — through the narrow `SignInRecorder` port. Recording
is best-effort: a failure to record never affects the login response.

## Why a direct write, not an event projection

There is no general event store to project from yet — that is the
[[../../strategy/capabilities/audit-stream]] capability. Until it lands,
the ceremony writes the audit row directly at the source. When audit-stream
ships, this slice becomes one of its projections.
