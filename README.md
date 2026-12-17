# aurelion-backplane

Go backend for the Aurelion platform: API, persistence, messaging, and
capability engines. The HTTP API is one process (`cmd/backplane`);
several sibling processes (worker, ingester, pdp, inference gateway, log
bridges) share the same `internal/` packages and bootstrap.

## Stack

- Go 1.26
- echo/v4 — HTTP
- uptrace/bun + pgdriver — Postgres and typed query builder
- rabbitmq/amqp091-go — RabbitMQ
- log/slog — structured process logging (stdlib)
- joho/godotenv — bootstrap envvar loading

## Layout

```
cmd/
├── backplane/                    composition root + HTTP API
├── worker/                       carries out the steps of workflows
├── ingester/                     ingest MQ consumer → data lake
├── pdp/                          policy decision point (AuthN / AuthZ)
├── inference-gateway/            single network entry point for LLM inference
├── migrate/                      bun migration runner
├── admin/                        operator tool (first administrator)
├── log-siem-transmitter/         logs topic → SIEM bridge
└── log-dev-projector/            in-memory log viewer (dev only)
internal/
├── core/                         single-implementation infra
│   ├── config/                   Settings struct + Load (no I/O)
│   ├── cartridges/               cartridge provider (filesystem)
│   ├── correlation/              X-Correlation-ID context helpers
│   ├── descriptor/               cartridge descriptor surface
│   ├── events/                   domain Envelope + Sink + MQ publisher
│   ├── logger/                   slog Logger factory
│   ├── policies/                 cartridge-sourced catalog
│   ├── postgres/ rabbitmq/       bun.DB and amqp factories
│   ├── webserver/                echo.Echo factory + middleware
│   └── workflows/                processes written as files: catalog, runs, schedules
├── inventory/                    domain entities + posture state (L1)
│                                   persons, employments, org-units,
│                                   workloads, principals, accounts,
│                                   capability-grants, secrets, consent,
│                                   findings, evidence-chain,
│                                   policy-assessment-runs, …
├── engines/                      capability engines (L2)
│   ├── inventory_import/discover/ingest/normalize
│   ├── policy_assessment/        mechanism dispatch (cedar / opa / sod / …)
│   ├── risk/                     factor-decomposed priority scorer
│   ├── owner_assignment/         finding → accountable owner
│   ├── access_generate/plan/apply  what accounts a principal is to have, the difference, and doing it
│   ├── compliance_projection/    findings → external control languages
│   └── finding_explanation/      proven finding → cited narrative
├── integrations/                 governed systems + connectors
│   ├── applications/             Application entity + CRUD + matching
│   └── connectors/               ConnectorInstance registry, signed tasks, kept results, packages
├── platform/                     switchable backends
│   ├── llm/                      Stream provider, protocol-keyed
│   │                               (openai-compatible / anthropic / gemini)
│   ├── secretmanagers/           Manager implementations (file, openbao + 3 stubs)
│   ├── siem/                     audit-log Sinks (file, mq, stdout + stubs)
│   └── storage/                  data-lake batch providers (file + 2 stubs)
├── transports/                   non-HTTP entry points
│   └── ingest_mq/                ingest-queue consumer wiring
└── migrations/                   bun migration registry (.go files)
```

## Dependency direction

```
cmd            → everything (composition root)
core/config    → platform/secretmanagers (Manager interface)
core/*         → nothing inside backplane (except config → secretmanagers)
inventory/*    → core/* (bun models, repositories, thin routes)
integrations/* → core/*, platform/* (via DI from main)
platform/*     → core/* (adapters reference the port they implement)
engines/*      → core/*, platform/*, inventory/*, integrations/* (when wired)
```

`platform/*` never imports `core/config` — adapters get raw inputs
(`postgres.Config{DSN, Debug}`, etc.) from the composition root. The
same rule applies to `core/*` packages: they receive every value they
need from `main.go`, never read env or call into config themselves.
`integrations/applications` does not import `integrations/connectors`
directly — `main.go` wires a small adapter that satisfies the
`MatchingProvider` interface.

`core/` vs `inventory/` vs `engines/` vs `platform/` vs `integrations/`:
- **core/** holds single in-process implementations we committed to:
  one Postgres driver, one HTTP server, one slog setup, one RabbitMQ
  client, the cartridge provider and the workflow engine.
- **inventory/** holds the domain entities and posture state (L1) —
  identities, accounts, grants, secrets, consent, findings, evidence.
- **engines/** holds the capability engines (L2) that act over that
  state — assessment, projection, explanation, ingest, scoring.
- **platform/** holds anything where multiple backends are legitimate
  and one is picked by config (file vs mq vs Splunk for `siem`; file
  vs vault for `secretmanagers`; a protocol-keyed client for `llm`).
- **integrations/** holds the catalog of external systems Aurelion
  governs (Applications) and the runtime registry / transport for the
  backends those applications are served by (ConnectorInstances).
  Connector implementations themselves live OUTSIDE backplane. A person
  registers each one by name; its signed heartbeats over MQ keep it
  online.

## Bootstrap flow

1. `cmd/backplane/main.go` calls `godotenv.Load()` (best-effort).
2. Reads `AURELION_SECRET_PROVIDER` from env.
3. Constructs a `secretmanagers.Manager` via `secretmanagers.Factory.Get(provider)`.
4. `config.Load(manager)` returns an immutable `*config.Settings`.
5. `logger.New`, `postgres.New`, `rabbitmq.New`, the cartridge provider,
   log sinks, capability engines, and `webserver.New` are wired in
   order. Each fails fast on unreachable dependencies.
6. HTTP server starts; the process blocks on SIGINT / SIGTERM and
   performs an orderly shutdown.

Every sibling binary (`worker`, `ingester`, `pdp`, `inference-gateway`)
boots the same way — same secret-store plumbing and config — then runs
its own loop instead of (or alongside) the HTTP API.

## Local run

```bash
cp .env.example .env
cp .secrets.example.json ../infra/local/secrets.json   # then fill it in
(cd ../infra/local && docker compose up -d)
make tidy
make migrate-up   # apply every unapplied migration
make run          # HTTP API only
# or: make run-all  # API + worker + ingester + pdp + inference-gateway + log bridges
```

Local configuration lives in the monorepo's `infra/local`, not in this
subrepo: the docker-compose that runs Postgres and RabbitMQ and the
`secrets.json` that unlocks them sit side by side there. `.env` only
records how to find it; `make` loads it so the binaries see it.

Postgres and RabbitMQ are expected on `localhost:5432` and
`localhost:5672`. LLM inference additionally expects the inference
gateway (`cmd/inference-gateway`, default `:8090`); see
`internal/platform/llm/README.md` and the docs for runtime setup.

## Commands

```bash
make tidy             # go mod tidy
make fmt              # gofmt -s -w .
make vet              # go vet ./...
make build            # bin/{backplane,worker,ingester,pdp,inference-gateway,log-*,migrate}
make run              # go run ./cmd/backplane
make run-all          # every long-running binary in one terminal
make test             # go test ./...
make check            # fmt + vet + test
make migrate-init     # create the bun_migrations table
make migrate-up       # apply every unapplied migration
make migrate-down     # revert the last applied migration
make migrate-status   # print applied / pending sets
```

## HTTP surface (v0)

Mounted at `/api/v0` from the composition root. The table groups the
surface by area; per-entity fields and filters live in the docs
reference, not here.

Every `/api/v0` call carries a bearer token issued by pdp
(`Authorization: Bearer …`). The backplane checks it against pdp's
public keys (`oauth.jwks_url`) and the issuer (`oauth.issuer`): GET and
HEAD need the scope `backplane:read`, everything else
`backplane:write`, which includes read. No token or a bad one is 401, a
missing scope 403. `/healthz`, `/.well-known/workflow-schema.json` and
`/.well-known/oauth-protected-resource` are open. The last one names the
issuer to sign in at (RFC 9728), and every 401 points at it in
`WWW-Authenticate` (`resource_metadata`), so a client given only the
backplane's address finds where to get a token.

| Area | Representative paths |
|---|---|
| Liveness | `GET /healthz` |
| Integrations | `…/applications` (CRUD + `…/{id}/matching-connector-instances`), `…/connector-instances` (register, list, remove) |
| Identity inventory | `…/persons`, `…/employments`, `…/employee-records`, `…/org-units`, `…/customers`, `…/principals`, `…/workloads`, `…/accounts`, `…/workloads/{id}/lineage` |
| Access & posture | `…/capability-grants`, `…/persons/{id}/access-profile`, `…/access-plans`, `…/findings`, `…/evidence-chains`, `…/policy-assessment-runs`, `…/policy-evaluation-outcomes` |
| Credentials & consent | `…/secrets/plain`, `…/secrets/certificates`, `…/consented-applications`, `…/consent-grants` |
| Compliance projection | `…/policy-assessment-runs/{id}/projections[/{projection}[/controls/{control}\|/packet]]` |
| Finding explanation | `POST …/findings/{id}/explanations`, `…/explanations/latest`, `…/explanation-jobs/{id}` |
| Ingest & catalogs | `…/inventory/import` · `…/inventory/discover` · `…/inventory/ingest`, `…/cartridges`, `…/descriptor`, `…/policies` |
| Workflows | `…/workflows`, `…/workflow-runs`, `…/workflow-steps`, `…/workflow-workers`, `…/workflow-actions`, `…/workflow-events` (see [`core/workflows`](internal/core/workflows/README.md)) |

Inventory and posture surfaces are read-mostly over HTTP; writes flow
through connector/ingest actions and the assessment engines, not direct
REST mutation.

`X-Correlation-ID` is echoed (or generated) on every response and
propagated to events, log entries, and connector tasks so a single
trace id spans the whole call chain.
