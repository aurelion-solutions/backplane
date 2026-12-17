<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# core/oauth_clients

Sync side of the cartridge → PG OAuth-client mirror — the **config-as-code**
(IaC/CaC) registration path for OAuth clients, and the sibling of
[`core/policies`](../policies/)' sync.

A client is declared in a cartridge's `client.yaml` (or
`<name>.client.yaml`); this loop mirrors it into
the [`inventory/oauth_clients`](../../inventory/oauth_clients/) table so the
`auth_oauth` engine (which reads PG) can authenticate it, and deactivates it
when it leaves git. [`inventory/oauth_clients`](../../inventory/oauth_clients/)
owns the table; this package owns the loop.

## What lives here

| File | Role |
|---|---|
| `sync.go` | `Manager` + `Sync(ctx)` (one reconciliation pass), `RunSyncLoop(ctx, interval)` (advisory-locked tick loop), `SecretResolver` port. |
| `sync_test.go` | Upsert / removal / conflict / confidential-secret behaviour against in-memory stubs. |

## Sync semantics

1. Collect every declaration from every cartridge, grouped by `client_id`.
2. Upsert the unambiguous winners; record which `client_id`s each cartridge
   legitimately owns this tick.
3. Deactivate every active managed client no cartridge still declares — covers a
   client removed from a cartridge, one now in conflict, and a whole cartridge
   deleted.

`Upsert` is idempotent, so every tick re-asserts the same winners; the loop
logs only when the shape changes (silence in steady state).

## Conflict discipline — fail-closed

`client_id` is the natural key `(tenant, client_id)`, **globally unique** — not
cartridge-scoped like a policy's `rule_id`. So a `client_id` declared by two
cartridges has an ambiguous owner: it is **not** synced, and any previously
managed row for it is **deactivated**. Mirrors the tunable-config conflict
discipline (ADR-011) — an ambiguous credential is more dangerous live than
absent.

## Secrets stay out of git

A public client has no secret. A confidential client's YAML carries only a
`secret_ref`; the plaintext lives in the secret manager. The `SecretResolver`
port (wired to the secret manager at the composition root — this package never
imports `platform/secretmanagers`) resolves it, and the sync stores its
**SHA-256 hex digest** (`auth_oauth` hashes the presented secret the same way
to compare). A missing ref, no resolver, or an unresolvable ref is fail-closed
— the client is skipped, never registered without a credential.

## Cluster-wide singleton

`RunSyncLoop` wraps each tick in `pg_try_advisory_lock(AURLCLNT)` — its own key,
distinct from the policies loop so they don't serialise against each
other. N backplane replicas all tick; only the lock holder reconciles, the
rest log `Skipped`. Failover is implicit — whoever grabs the lock next tick is
the new singleton.

## Interval

Default 5 s (`DefaultSyncInterval`), matching the policies cadence.

## Tenant scoping

Synced clients land in the dev tenant until per-tenant cartridge scoping lands
(clients carry no tenant in git yet), matching the seeds.
