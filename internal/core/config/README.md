# config

Immutable bootstrap configuration. One `Settings` aggregate built at
process start, never mutated afterwards. Every section is read from
a `secretmanagers.Manager` so the same code runs against `.env`,
filesystem secrets, or a future remote secret store with no source
edits.

## Layout

One file per section. Each section has a `Default<X>()` and a
`load<X>(sm secretmanagers.Manager)` helper.

| File | Section | Resolution priority |
|---|---|---|
| `settings.go` | `Settings` aggregate + `Loader` | — |
| `loader.go` | `Load()` + `decodeOptional` helper | — |
| `app.go` | `App` (process-level metadata) | secret → default |
| `http.go` | `HTTP` (where the API, pdp and the inference gateway listen) | secret `http` → default `:8000`, `:8100`, `:8090` |
| `postgres.go` | `Postgres` (DSN bits) | secret → default |
| `rabbitmq.go` | `RabbitMQ` (broker URL + exchanges) | secret → default |
| `cartridges.go` | `Cartridges` (provider + root) | secret `cartridges` → default `../cartridges` |
| `itsm.go` | `ITSM` (who keeps the incidents) | secret `itsm` → default: the backplane itself |
| `workflows.go` | `Workflows` (the secrets a workflow's file names) | secret `workflows` → default: none |
| `workers.go` | `Workers` (the kinds of `cmd/worker`: slots, labels) | secret `workers` → default: one, 4 slots, no labels |

## Contracts

- `Settings` is a plain struct — no methods. Pass it down by value.
- Loaders are **fail-closed**: a malformed secret blob aborts boot.
  Missing optional secrets fall back to defaults.
- Nothing here is read from the environment: it says only where the
  secret store is (`platform/secretmanagers`).

## What this package does not own

- The actual secret backend — that's `platform/secretmanagers`.
  `config` only consumes the `Manager` interface.
- Runtime feature toggles — those belong to whichever component
  reads them, not here.
- Tracing / logging level config — `core/logger` consumes
  `Settings.App` and decides for itself.
