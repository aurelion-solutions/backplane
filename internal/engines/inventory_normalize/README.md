# inventory_normalize

Not a standalone engine. This is a **package of workflow actions for
the worker** — no dispatcher of its own, no runtime. The worker carries
out the steps of workflows from its action registry by
`(engine, action)` — we just register normalize actions there.

## Lifecycle

```
inventory.ingest.batch_received (event on au.events)
        │
        ▼
backplane (core/workflows)
        │
        ├─ finds the workflows with an mq trigger whose
        │     routing_key = inventory.ingest.batch_received and whose
        │     match the payload holds
        │     (e.g. match: {dataset_type: account})
        ├─ takes the args from the payload by args_from_payload
        │     (batch_id, source, lake_ref)
        ├─ starts a run of one step
        │
        ▼
worker takes the step, runs the action
        │
        ├─ action reads the right records from the lake
        │     (storage.ReadBatch(lake_ref))
        ├─ applies its logic (resolve / project / upsert)
        ├─ writes its Postgres tables via ctx.Tx
        └─ returns Result, kept in the same Tx
```

Triggers:

- `inventory.ingest.batch_received` event (the main path)
- by hand, after the rules change:
  `POST /api/v0/workflow-runs/{id}/again` starts a run with what that one
  was given

## Action registration

In `cmd/worker` (and in `cmd/backplane`, for `inventory_import`):

```go
normalize_account.Register(reg, normalize_account.Deps{…})
normalize_employee.Register(reg, normalize_employee.Deps{…})
normalize_access_grant.Register(reg, normalize_access_grant.Deps{…})
```

An action is a plain Go handler, `registry.Handler[Args, Result]`. No `inventory_normalize` infrastructure of its own.

## Current actions

| Action | Dataset_type | What it does | Writes to |
|---|---|---|---|
| [`account`](actions/account/) | `account` | flat upsert per `(application_id, username)` | `accounts` |
| [`employee`](actions/employee/) | `employee` | determinator resolution + cross-app upstream attach | `persons`, `person_attributes`, `employments` |
| [`access_grant_record`](actions/access_grant_record/) | `access_grant_record` | projection through `CapabilityMapping` | `capability_grants` |

`access_artifact` deliberately has **no dedicated action**: billions
of resource descriptions are not worth duplicating into Postgres.
Resource attributes are read directly from the lake via DuckDB scan
at projection time.

## Events

| Type | When |
|---|---|
| `inventory.normalize.<action>.completed` | action finished successfully |
| `inventory.normalize.<action>.failed` | action crashed — batch stays in the lake, can be replayed |

Actions may emit their own per-record events — see each action's
README.

## What it does NOT do

- write to the lake (read-only)
- attach account → principal — that is a separate engine run AFTER
  normalize
- start other workflows / actions
- validate the payload — that is each action's concern
- aggregate grants / counts — that is analytics
