# workflows

Runs processes written as files. The backplane decides which step is next
and keeps all there is to know of a run; whoever carries a step out only
does it and answers. The backplane's own worker (`cmd/worker`) carries out
the backplane's actions; a product carries out its own, asking for work
over HTTP. The backplane never calls a product.

## The file

`workflows/*.yaml` of a cartridge, read at start and again whenever one
changes. A file that does not read is left out, listed with why
(`problem`), and the others work. The JSON Schema of a file, with the args
of every action there is, is `GET /.well-known/workflow-schema.json`.

```yaml
workflow:
  name: baseline.check          # lowercase words joined by dots
  version: 1
  schema_version: 1
  keep_runs: true               # runs are never cleared away; 30 days when left out
  shown_to: [lens]              # products that see and start it besides those whose actions it calls
  args:                         # JSON Schema of what a run is given
    type: object
    required: [environment]
    properties:
      environment: { type: string }
  triggers:
    - { type: schedule, cron: "0 5 * * *", args: { environment: PROD } }   # or every: 15m; UTC
    - type: mq                  # an event
      routing_key: inventory.ingest.batch_received
      match: { dataset_type: account }
      args: { environment: PROD }
      args_from_payload: { environment: env }
  steps:
    - name: compare
      engine: atlas.baselines
      action: compare
      args: { environment: "${args.environment}" }
      timeout: 10m              # an hour when left out
      on_error: continue        # fail when left out
      worker: site=fra-1        # only a worker with this label
      next:
        - tell: { if: "${steps.compare.result.found}" }
        - all_clear: else
    - name: tell
      type: wait_for_event      # waits instead of calling
      event: atlas.drift.accepted
      match: { environment: "${args.environment}" }
      timeout: 1h
    - { name: all_clear, engine: noop, action: echo, args: { message: fine } }
```

A step may be done once for each item of a list, each item a chain of its
own:

```yaml
    - name: each_test
      type: for_each
      items: "${args.tests}"      # one template that comes to a list, 1000 at most
      at_once: 4                  # items under way together; 4 when left out, 32 at most
      steps:                      # calls only, the ways between them as anywhere
        - { name: play, engine: mint.tests, action: play, args: { test: "${item}" }, next: [check] }
        - { name: check, engine: mint.tests, action: check, args: { trial: "${steps.play.result.trial}" } }
      next: [judge]
```

- `${item}` is the item, `${item.X}` a field of it; a step of the for_each
  reads `${steps.S.result.X}` of its own item's steps, and of the steps
  before the for_each.
- An item goes on to its next step as soon as its step before is over,
  whatever the others are at. Items begin in the order of the list.
- Once every item is over, the for_each answers `items`: for each, the
  `item` and what its `steps` answered. A step after it reads that; the
  steps inside are not read from outside.
- A step of an item that fails ends the run, as any step does, unless it
  says `on_error: continue`. Its row says which item it was done for
  (`item`, from 0).
- A for_each holds no for_each.

: a `default` in it is not
  filled in.
- `${args.X}` is what the run was given, `${steps.S.result.X}` what a step
  before it answered: only of a step every way here goes through.
- `${secrets.X}` is a secret of the settings (`workflows.secrets`). Only an
  action that says so takes one (`http.request`), and only the backplane's
  own worker fills it in, just before the call; runs and answers hold its
  name.
- A way in `next` named alone is always taken; `if`, when it comes to
  something; `else`, when no `if` did. A step ways lead into waits until
  each is settled, and is skipped when none came. From a step that failed
  and said `on_error: continue` only the ways always taken go on.
- A run begins at the steps no way leads to, and fails with the first step
  that fails; what is under way in its other branches is stopped.
- A step that waits says a `timeout`: there is none for it to fall back on.
- An event's name is three words joined by dots, `atlas.drift.accepted`.
- A schedule seen for the first time starts nothing until its next moment;
  of moments missed while nobody ran it, one run comes.
- A schedule gives the moment it was due as `_scheduled_at`, when the
  workflow takes it.
- Every run's end is the event `workflow.run.completed`, `.failed` or
  `.cancelled`, with `workflow`, `args` and `steps`; another workflow may
  start by it. A chain ends at sixteen.
- A run keeps the workflow as it was when it started.

## Actions

| Action | What it does |
|---|---|
| `noop.*` | `echo`, `constant`, `sleep`, `fail`, `emit` ([actions/noop](actions/noop/README.md)) |
| `http.request` | calls an outside service ([actions/http](actions/http)) |
| `mail.send` | writes a letter (`platform/mail/actions`) |
| `incidents.keep`, `.move`, `.update` | the incidents a workflow keeps by a key (`inventory/incidents/actions`) |
| `labels.set`, `.remove` | labels of objects of the estate (`inventory/estate/actions`) |
| `connectors.send`, `.keep_files` | tasks to connectors, and what agents say of their files |
| `inventory_normalize.*`, `policy_assessment.assess`, `access_generate.run` | the engines' |
| `access_plan.plan` | what is to be done about a principal's accounts ([access_plan](../../engines/access_plan/)) |
| `access_apply.run`, `.due` | does it ([access_apply](../../engines/access_apply/)) |
| `<product>.*` | what each product declares |

## HTTP

Under `/api/v0`; `backplane:read` to read, `backplane:write` for the rest.
A list answers `{"items": [...]}`. A product sees and runs only the
workflows shown to it and their runs — any other is `404` — and a list is
always of its own; the platform's own clients (`studio`, `cli`,
`break-glass`) see every one.

| Request | What it is |
|---|---|
| `GET /workflows?product=` | all there are, or a product's: of its cartridge, and those that call an action of its own: `name`, `version`, `cartridge`, `file`, `products`, `triggers` (a schedule with `next_at`), `steps` (how many), `problem`, `last_run` |
| `GET /workflows/{name}` | one, with `definition` and the file as `body` |
| `POST /workflows/{name}/runs` | `{args, by, cause}` → `201` the run. `by` is the person who started it; left out, the run is told as started by an `event`. `cause` names the occasion: said again, it starts nothing and answers `200` with the run it started. `400` when the args do not fit, `404`, `422` when the workflow has a `problem` |
| `GET /workflow-runs?workflow=&status=&product=&arg=&value=&newest=true&before=&limit=` | the runs, newest first, with `total` and `next` (the `before` of the next page). `workflow`, `status` and `value` may be said more than once; `newest` is one a value of `arg` |
| `GET /workflow-runs/{id}` | a run with its `definition` and `steps` |
| `POST /workflow-runs/{id}/cancel` | `{by}`: stops it |
| `POST /workflow-runs/{id}/again` | `{by}`: a new run of what that one was given |
| `GET /workflow-steps?product=&owner=&taken_by=` | the steps that wait for an event or a person; with `taken_by`, what a worker took |
| `POST /workflow-steps/{id}/decision` | `{approved, by}`: a person ends a step that waits. `409` when it is over |
| `GET /workflow-workers?owner=` | who carries steps out, and is it `online` |
| `GET /workflow-actions` | every action, with the schemas of its args and answer |

A run is `running`, `waiting`, `completed`, `failed` or `cancelled`
(`error` says why); a step is one of these or `skipped`.

### What a product's worker asks

With the product's own token; a product declares, takes and ends only what
begins with its name.

| Request | What it is |
|---|---|
| `PUT /workflow-actions/{product}` | `{actions: [{name, about, args_schema, result_schema, repeatable, opens}]}`: all it carries out, in place of what it said before |
| `POST /workflow-steps/claim` | `{worker, labels, started_at, wait_seconds}` → `200 {step, attempt, run, name, action, args, deadline, heartbeat_seconds}`, or `204` when none came in up to 20 seconds |
| `POST /workflow-steps/{id}/heartbeat` | `{attempt, worker, labels, started_at}` → `{stop}`: `true` when the step is over or another's |
| `POST /workflow-steps/{id}/result` | `{attempt, ok, result, error}`. `409` when the step was given to another since |
| `POST /workflow-events` | `{id, event, payload}`: something happened there. `id` is a UUID; an event said twice is acted on once |

`opens` names args, at most 8, that are each a module (an application of a
system in an environment) by its id or code. The step keeps only that
name; the worker that claims it is given the module in its place: `{id,
code, name, environment_id, system_id, config}`, its secrets laid over
`config`. So a password reaches the worker for that step alone, and is in
no run, step or event. A module that cannot be opened fails the step.
Any product may open any module: what it is given is whatever the
workflow names.

A worker silent for a minute loses its step: an action that is
`repeatable` is handed out again, as a new `attempt`; any other has failed,
"not known whether the step was done". A step nobody took by its `timeout`
fails, and says whether a worker that could was there.

## How it is put together

| File | What is in it |
|---|---|
| `definition.go`, `templates.go`, `schedule.go` | the file and what it means |
| `catalog.go` | the files of the cartridges |
| `service.go` | starting a run, moving it on, ending it |
| `steps.go` | handing steps out, taking their answers |
| `beat.go` | every 5 seconds: schedules, steps whose time is up, steps gone silent, old runs |
| `listen.go` | events off the broker (queue `au.workflows`) |
| `worker.go` | the backplane's own worker |
| `editor.go`, `schema.json` | the schema an editor checks a file by |
| [`registry/`](registry/README.md) | the actions of this binary, by name |

- Every change of a run is one transaction that holds the run's row
  (`SELECT … FOR UPDATE`). Two answers at once are taken one after the
  other, in whichever process; any number of backplanes and workers run
  side by side.
- A run's end and its event are written in that transaction
  (`workflow_outbox`), so an end is told even when the broker was away.
- Runs are cleared away 30 days after they end. Those of a workflow with
  `keep_runs: true` are not, however old.

## A new action of the backplane

A package `actions/<name>` beside what it belongs to, with `Args` and
`Result` structs and `Register(r, …)` that calls `registry.MustRegister`;
`cmd/worker` registers it. Say `repeatable` only when doing it twice
leaves what doing it once would.
