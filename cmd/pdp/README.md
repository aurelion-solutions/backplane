# pdp

**Policy Decision Point** — the request/response process that hosts
AuthZ and AuthN mechanisms. SLO-isolated from backplane / worker:
backplane handles administrative + batch traffic at ~200 ms p99, PDP
needs <10 ms p99 for AuthZ and <5 s for AuthN. Mixing those duty
cycles in one process means a slow batch operation parks the hot path
behind a GC pause.

## What this binary IS

A request/response host for **`engines/policy_assessment` mechanisms
whose budget fits the runtime** — currently `cedar` for AuthZ
decisions, plus future LLM / scoring mechanisms for AuthN flows
(login risk, adaptive MFA, federation trust). The host:

- Boots config + Postgres + RabbitMQ + cartridges provider.
- Composes the engine: `policy_assessment.Store` (in-memory snapshot
  of cartridge-loaded policies, tag-filtered per request) +
  `Dispatcher` registered with the mechanism handlers it supports.
- Boot-loads the store via `Reload(provider)` and prepares every
  registered policy via `dispatcher.PrepareAll`. A watcher polls the
  cartridges provider for changes and re-runs Prepare on the new set.
- Loads snapshot data the handlers need (principals / accounts /
  grants for cedar entity enrichment; signal sources for risk_scoring;
  baselines for behavioral) — TBD; current Cedar handler reads
  `Facts.Entities` supplied by the caller.
- Serves AuthZen 1.0 (`POST /access/v1/evaluation`): translates the
  request envelope into `policy_assessment.Request` (with typed
  `Facts`), dispatches through the engine, and aggregates per-policy
  `Output`s into the AuthZen response.
- Hosts sign-in and the OAuth server (below).

### Transport vs internal terminology

AuthZen wire-format calls the actor **`subject`**. The internal
rule contract calls it **`principal`**. The translation happens in
`transport/authzen/handler.go:buildFacts` — `req.Subject` becomes
`Facts.Principal`. Same applies to facets: AuthZen `subject.type`
becomes facet `principal:<type>`. Other transports (SAML / OIDC) do
the same translation in their own `buildFacts`.

## What this binary IS NOT

- **Not the engine.** The engine lives in
  `internal/engines/policy_assessment/`. PDP is just one caller.
- **Not the only caller.** `cmd/worker` calls the same engine for
  scan-budget mechanisms (`sod`, batch `risk_scoring`, etc.).
- **Not a worker.** The steps of workflows are carried out by
  `cmd/worker`. PDP is request/response only.
- **Not a persistence layer.** The AuthZ path never opens a database
  connection; sign-in and the OAuth server read and write their own
  rows (clients, sessions, factors, authorization codes) through the
  inventory repositories.

## Current state

- **AuthZ.** Cedar handler wired; AuthZen 1.0 (`POST
  /access/v1/evaluation`) with the tag-based pre-filter, deny-wins
  aggregation and obligation union. `GET /healthz` reports
  `policies_total`, `policies_per_mech` and `handlers`.
- **Sign-in.** `/login` with password, magic link, passkey and a TOTP
  second factor; `/logout`, `/session`, `/mfa/*`, `/account/*`. The
  browser session is a cookie (`auth_session`).
- **OAuth 2.1 / OIDC** (`auth_oauth`). `/authorize`, `/token`
  (`client_credentials`, `authorization_code` with PKCE),
  `/introspect`, `/jwks.json`, discovery. Clients come from config as
  code (cartridge `clients/*.yaml`, synced by `core/oauth_clients`).
- **Keys.** `oauth.signing_key_pem` signs tokens, its thumbprint the `kid`;
  `mfa.encryption_key_b64` seals second factors. Without them pdp
  makes ephemeral keys and logs a warning: tokens and enrolled
  factors then do not survive a restart.
- SAML and federation are not implemented.

## Required env

| Variable | Required | Default | Purpose |
|---|---|---|---|
| secret manager | yes | — | as for `cmd/backplane`: see `internal/platform/secretmanagers` |

In its logs and on `/healthz` it goes by its host — in Kubernetes, the
pod — and process id. It listens on `http.pdp_addr` of the settings, `:8100` when they say nothing.

## Why a separate process

- **SLO isolation.** Backplane GC pauses don't pollute the AuthZ p99.
- **Independent scaling.** Hot-path traffic scales with application
  request volume; backplane scales with admin and integration load.
  Different cost curves, different replica counts.
- **Failure isolation.** A misbehaving mechanism handler that pegs
  CPU on PDP does not take down inventory ingestion or the
  workflows.

## Why not also splitting beat into its own cmd

The beat of the workflows is already multi-replica-safe inside
`backplane`: a schedule is fired under its row, and every change of a
run holds the run's row. N backplane replicas already work behind a load
balancer. Splitting beat would solve a non-problem
and add a failure mode (a separate process whose absence silently
stalls scheduled work).
