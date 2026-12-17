# registry

The actions of one binary, kept in memory under `(engine, action)`.
Engines register their handlers when the process is put together; the
worker runs one with `Dispatch`.

## Registering an action

```go
func Register(r *registry.Registry, deps Deps) {
    registry.MustRegister(r, "policy_assessment", "assess", false, New(deps))
}
```

```go
func MustRegister[A, R any](r *Registry, engine, action string,
    repeatable bool, h Handler[A, R], opts ...Option)

type Handler[A, R any] func(args A, ctx ActionContext) (R, error)
```

- `A` and `R` are structs with JSON tags. The JSON Schemas of the args
  and of the answer are made from them; none is written by hand. A field
  without `omitempty` is required, and an unknown one is refused.
- `repeatable` says the action may be done twice. When a worker falls
  silent, its step is handed out again if the action is repeatable, and
  fails if it is not.
- `Register` returns an error where `MustRegister` panics. A pair
  registered twice is `ErrDuplicate`.

| Option | What it says |
|---|---|
| `Outside` | The action calls an outside service or keeps its own transactions: it is run without one, and its `Tx` is nil. |
| `WithSecrets` | The action's args may name secrets, `${secrets.X}`. The worker fills them in just before the call. |

## What Dispatch does

1. Checks the raw args against the schema (`ErrArgsValidation`).
2. Reads them into `A`.
3. Calls the handler with the `ActionContext`.
4. Turns `R` into a map and checks it against its schema
   (`ErrResultValidation`).

`ActionContext` carries `Ctx`, `Tx`, `Log`, `Events`, `RunID`, `StepID`,
`Attempt` and `WorkerID`. `Tx` is the transaction the step's answer is
kept in: what the action writes through it and the answer are kept
together or not at all. The action does not commit it.

Two things call `Dispatch`: the worker (`workflows.Executor`), and
`inventory_import`, which runs the normalize actions beside the request.

## Layout

| File | Role |
|---|---|
| `registry.go` | `Registry`, `Register`, `Dispatch`, the options |
| `context.go` | `ActionContext` |
| `errors.go` | Typed errors |
| `doc.go` | Package overview |

## What this package does NOT do

- Know the actions of products. They are declared over HTTP and kept in
  `workflow_actions`, beside the list the worker writes there at start.
- Wire actions. That is done in `cmd/worker`, and in `cmd/backplane` for
  imports.
- Keep anything in the database. The answer is the caller's to keep.
- Try again. An error goes back to the caller; a step whose action
  failed has failed.
