# noop

Small actions with no domain, safe to use in any workflow.

| Action | Args | Result | Repeatable | Behaviour |
|---|---|---|---|---|
| `noop.echo`     | `{message: string}` | `{message: string}` | yes | Returns the input verbatim. |
| `noop.sleep`    | `{sleep_millis: int}` | `{slept_millis: int}` | yes | Holds the step for that long. Bounded `0 < ms <= 60_000`. Stops when the step is cancelled. |
| `noop.fail`     | `{message: string}` | — | yes | Fails on purpose with an error wrapping `ErrDeliberate`. Empty message is rejected. |
| `noop.constant` | `{value?: object}` | `{value: object}` | yes | Copies a JSON object verbatim. Omitting `value` yields `{}`. |
| `noop.emit`     | `{event_type: string, correlation_id?: string, payload?: object}` | `{event_id, event_type, correlation_id}` | **no** | Publishes an event through `ActionContext.Events`. `correlation_id` is the run's id when left out. Fails when `ctx.Events` is nil. |

`noop.emit` is the only one with a side effect. Done twice, it publishes
two events with two `event_id`s. So it is not repeatable: when its worker
falls silent, the step fails and is not handed out again.

## When to use

- **A workflow before its actions**: `echo` and `constant` stand in for
  steps whose real action does not exist yet, and give later steps an
  answer to read.
- **A pause**: `sleep` waits up to a minute.
- **Failing on purpose**: `fail` shows how a run ends, or goes on with
  `on_error: continue`.
- **Trying events**: `emit` publishes the event another workflow starts
  by, or another run waits for.

## Why they are here and not in an engine

They have no domain. They never read or write a business table. Engines
own domain entities and their lifecycles.

## Registration

`cmd/worker` calls `Register(r *registry.Registry)`.

## Bounds

- `noop.sleep` takes at most **60_000 ms**, so a wrong number does not
  hold a place of the worker for longer.
- `noop.fail` rejects an empty message, so no failure is blank.
- `noop.emit` rejects an invalid `event_type` (empty or malformed)
  via `events.NewEnvelope` validation.
- `noop.constant` has no bounds — it is a pure copy.
