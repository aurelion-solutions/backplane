# backplane

The composition root for the main backplane service. Wires every
infrastructure factory (secrets → config → logger → Postgres →
RabbitMQ → events sink → storage → cartridges → inventory services)
together, registers HTTP routes, starts the beat of the workflows and
their event listener, and serves on the configured address.

## What this binary IS

- The single HTTP surface for **inventory + workflows**: every
  `/api/v0/*` route is mounted here.
- Where workflows are read, started and moved on
  ([`core/workflows`](../../internal/core/workflows/README.md)): the
  catalog of the cartridges' files, read again whenever one changes; the
  beat (schedules, steps whose time is up, steps gone silent); the
  listener for events on the queue `au.workflows`; the API that products'
  workers ask for work.
- The PG mirror sync loops for `policies` and OAuth clients —
  cartridges → DB.

## What this binary IS NOT

- What carries out the steps of workflows. `cmd/worker` does that for
  the backplane's own actions, and each product for its own.
- A lake writer. Ingest goes through `cmd/ingester`.
- An AuthN/AuthZ PDP. That's `cmd/pdp`.

## Wiring order

Fail-fast: an unreachable dependency at start aborts the boot with a
non-zero exit. No process ever boots in a half-ready state.

```
envvars
  → secretmanagers.Factory → secretmanagers.Manager
  → config.Settings
  → logger
  → postgres.DB
  → rabbitmq.Conn (+ exchange declarations)
  → events.Sink
  → storage.Factory
  → cartridges.Provider
  → inventory + engine services
  → workflows: catalog (+ Watcher), beat, event listener
  → sync loops
  → webserver (echo) + route registration
  → Serve
```

## Required env

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `AURELION_SECRET_PROVIDER` | yes | — | secret backend selector |
| `AURELION_SECRETS_FILE` | for `file` | — | file-backend path |

Everything else (DSN, MQ URL, HTTP bind, cartridge root, …) comes
out of the configured secret manager — see `core/config`.

## Multi-replica

Safe to run N replicas behind a load balancer.

- Workflows have no leader. Every replica beats and listens: a schedule
  is fired under its row in `workflow_fires`, so one replica starts the
  run; the replicas share the events of one queue; every change of a run
  holds the run's row.
- The `policies` and OAuth clients sync loops are gated by
  `pg_try_advisory_lock`, so one replica per loop ticks at any moment.
  Failover is implicit — whichever replica wins the lock on the next
  tick continues.
