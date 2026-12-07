# inventory_discover

Asks a connector to run a discover operation on an application and
tracks the run until the connector's task ends.

## How it works

1. Caller posts `(application_id, operation, dataset_type)`, and may
   add `payload` — fields for the task's input.
2. The engine creates a `DiscoverRun` row with status `dispatched`
   and generates a `correlation_id` (the run's UUID).
3. It sends one signed task for the application (`connectors/tasks`)
   with the run's `correlation_id` and does not wait for the result.
   The task goes to the connector the application's tags choose, with
   the application's whole input; `payload` and `dataset_type` only add
   fields to it. The run records that connector in
   `connector_instance_id`. When no connector fits, the run is `failed`
   at once, with why.
4. The tasks slice tells the engine each time the connector answers
   that task (`Service.Advance`, found by `correlation_id`):
   - `taken` → the run is `running`,
   - a result `ok` → `completed`,
   - any other result (`refused`, `auth`, `unreachable`, `timeout`,
     `failed`) → `failed`, with the connector's status and message
     in `error`.
5. A run that has ended stays as it ended: the same answer delivered
   twice, or a second run of the task, changes nothing and emits
   nothing.

What the connector answered — the raw report — is kept by the tasks
slice (`GET /api/v0/connector-tasks?connector=…`, same
`correlation_id`). This engine does not read it and puts nothing into
the lake.

## Lifecycle

```
dispatched ─► running ─► completed
     │           │
     ├───────────┴─────► failed
     └───────────┴─────► timed_out
```

A sweep runs every minute and marks as `timed_out`, with why in
`error`:

- a `dispatched` run started more than 6 minutes ago — a connector
  task waits at most 5 minutes in its queue, after that it will not
  be taken;
- a `running` run started more than an hour ago — the connector took
  the task and did not answer.

`timed_out` is what the engine concluded from silence, not an ending:
if the connector's answer arrives later (it waited in the queue while
the backplane was down), the run moves to what the answer says.

`received_count` and `written_count` are not filled.

## Boundaries

This engine does **not**:

- read or parse the connector's report, or write to the lake,
- wait for the connector — dispatch returns as soon as the task is out,
- enforce scheduling — that belongs to an orchestrator pipeline
  cartridge that calls `Fetch` on a schedule.

## REST surface

| Method | Path | Purpose |
|---|---|---|
| POST | `/api/v0/discover/runs` | Dispatch a discover command. 202 with the new run row, 400 on envelope errors, 502 if dispatch failed. |
| GET | `/api/v0/discover/runs` | List runs paginated by `started_at DESC`. |
| GET | `/api/v0/discover/runs/:id` | Fetch one run. |

## Events emitted (by this engine)

| Type | When | Payload |
|---|---|---|
| `inventory.discover.run_dispatched` | After Insert + successful dispatch. | `run_id`, `application_id`, `connector_instance_id`, `operation`, `dataset_type`, `status` |
| `inventory.discover.run_completed` | The task ended `ok`. | same + `status=completed` |
| `inventory.discover.run_timed_out` | The sweep marked the run. | same + `status=timed_out`, `error` |
| `inventory.discover.run_failed` | Dispatch failed or the task did not end `ok`. | same + `status=failed`, `error` |

## Dependencies

All via `Deps`:

- `CommandDispatch` — narrow port that sends the task for the
  application and names the connector it went to. The composition
  root wires an adapter over the connector tasks slice, and registers
  the engine there as the watcher of answered tasks.
- `core/events` — `EventSink`.
- `Repository` — Postgres-backed run-row store.
