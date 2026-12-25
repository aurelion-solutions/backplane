# worker

Carries out the steps of [workflows](../../internal/core/workflows/README.md)
that call the backplane's own actions. It takes a step that waits, does
it, and keeps the answer. It starts no run and reads no workflow files.

## What this binary IS

- The composition root of every backplane action a workflow may call.
  Each is registered in `main.go`; at start the worker writes the list
  to `workflow_actions`, so the backplane knows what a step may call.
- Horizontally scalable. Run N processes; each carries out up to
  `slots` steps at once. They share one line of steps,
  and `SELECT … FOR UPDATE SKIP LOCKED` gives a step to one of them.
- A producer of events. Actions publish to `au.events` through
  `ActionContext.Events`. The answer to a run's last step ends the run,
  so the worker also tells its end (`workflow.run.*`).

## What this binary IS NOT

- An HTTP server. Operators use `cmd/backplane`.
- A scheduler, or a listener for events. Both are in `cmd/backplane`.
- The worker of a product's actions. A product carries out its own and
  asks the backplane for work over HTTP.
- A queue consumer for ingest or AuthZ traffic. Those are
  `cmd/ingester` and `cmd/pdp`.

## When a worker dies

A worker says every 15 seconds that it is there, and the same of each
step it has. A step not heard of for a minute is taken from it: a
repeatable action is handed out again, any other has failed.

Told to stop, it takes no more steps and gives those under way a minute
to finish.

## Environment

| Variable | Required | Default | Purpose |
|---|---|---|---|
| `AURELION_SECRET_PROVIDER` | yes | — | Secret backend selector. |
| `AURELION_SECRETS_FILE` | for `file` | — | File-backend path. |

The rest comes from the secret manager, the same settings the backplane
reads. Besides the PG DSN, the MQ URL and the cartridge root, the worker
needs:

| Section | For |
|---|---|
| `workers` | what kinds of worker there are, below |
| `mail` | `mail.send` |
| `itsm` | `incidents.*`, when another system keeps the incidents |
| `workflows.secrets` | `${secrets.X}` in the args of `http.request` |
| `connectors.signing_key_b64` | `connectors.send`; without it the step fails and says so |

## Kinds of worker

`worker <name>` is the worker `workers.<name>` of the settings; without a
name it is `default`, which needs no entry.

```json
"workers": {
  "default": { "slots": 4 },
  "mail": { "slots": 2, "tags": ["mail", "site=fra-1"] }
}
```

- `slots`: steps at once, 4 when not said. Keep it under the PG pool size.
- `tags`: the worker's labels. A step with `worker: site=fra-1` goes only
  to a worker with that label; a step without one goes to any.
