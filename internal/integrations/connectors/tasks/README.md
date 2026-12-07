# connectors/tasks

Sends tasks to registered connectors and keeps what they answer.

A **task** is one operation for one connector. The backplane signs it,
seals its input for that connector alone and puts it on the connector's
queue. The connector says it took the task and then sends its result.
Every result is kept exactly as it came — this is the archive the
products read. Nothing here interprets a report.

## Where a task goes

A task names where it goes in one of three ways:

- **`application`** — a governed system, by its id or its code. The
  connector is chosen by the application's tags, and the task carries
  the application's whole input: its `config` with its secrets laid
  over it. The application's code is the task's `target_name`. A
  `target` given with it only adds fields: where both name one, the
  application's stands, so a caller cannot send the application's
  credentials to another address. An application out of service is
  sent nothing.
- **`tags`** — the connector is chosen the same way, for a task whose
  input is all in `target`: a sweep of a range, the subnets a
  connector sees.
- **`connector`** — the one connector registered under that name. This
  is how an agent is reached: it stands on its machine, and no other
  connector stands in for it.

Choosing (`connectors.Choose`) takes the first connector, by name, that
carries every tag, announces the operation and is online. The tags are
the ones whoever registered the connector gave it; a connector has no
say in them. With no tags named, or nobody fitting, nothing is sent and
the error says which of these failed. Copies of one connector that run
under the same registration share its queue: any of them takes the task.

## A task's life

```
sent ─► taken ─► ok | refused | failed | timeout | auth | unreachable
  │
  └─► expired   (nobody took it in time)
```

- **sent** — signed, kept and on the queue.
- **taken** — a connector instance has it; `instance` says which.
- The ending is the `status` of the connector's result, as it wrote it.
  Anything but `ok` comes with an `error` (`code`, `message`).
- **expired** is not stored: it is how a task still only `sent` reads
  once its `expires_at` has passed. A connector refuses a task that old.

Three things worth knowing before building on this:

- **`timeout` is not "nothing happened".** The connector stopped
  waiting for the operation; the operation may still have done its
  work. The same goes for a task that stays `taken` with no result.
- **A task may run twice.** If a connector loses the broker before its
  result is out, the broker hands the task over again. The first ending
  stands; what a second run answers is kept among the results and does
  not change the task. An operation should be safe to repeat.
- **A task is good for five minutes at most** (`MaxLifetime`). A
  connector drops any message sent longer ago than that.

## A connector on every machine

Some connectors run a copy on every machine of a cluster, and each copy
sees only its own machine. Such a connector says so in its heartbeat
(`everyInstance`), and every heartbeat names the copy that sent it
(`instance`). A task for it goes to every running copy, and each
answers for itself.

- The copies alive when the task is sent are the ones it **waits for**;
  each gets a **run** (`connector_task_runs`): `sent`, `taken`, then
  the status of its result.
- The task ends **`ok`** when every run is ok.
- A copy that has not taken the task by `expires_at` will not: the task
  then ends **`incomplete`**, and its error names who did not answer
  and who did not end ok. If every copy answered and all ended the same
  other way — each refused an unknown operation — the task ends that way.
- A copy that took the task is waited for until it answers.
- A copy nobody waited for — it came up after the task was sent — is
  counted from the moment it takes the task.
- No clock runs for the silent ones: a task left half-answered is ended
  when somebody reads it (`Get`, `List`). The watcher is not told then.

How it ends is decided in one place, `Settle` in `model.go`.

## What is kept

| Table | Row |
|---|---|
| `connector_tasks` | One per task: connector, operation, status, who took it, when it was sent, taken and ended, why it did not end ok. |
| `connector_task_results` | One per result message: which instance sent it, its part of how many, status, the connector's start and finish times, and `report` — the connector's JSON, untouched. |
| `connector_task_runs` | For a task every instance answers, one per instance: where its run is, when it took the task and ended, why it did not end ok. |

The task's **input is not kept**. It may hold an address and
credentials, and it leaves the backplane sealed.

A report cut in parts comes as several results; the task ends with the
last part. The same message delivered twice is kept once (the result's
id is the message's id).

## Trust

`Service.Accept` acts on a message from the results exchange only when:

- its sender is a registered connector and it is signed with that
  connector's registered key;
- it answers a task (`causationId`) that was sent, and sent to that
  very connector.

Anything else is logged and dropped. The message's age is not checked:
a result that waited in the queue while the backplane was down is
still the result.

## Files

| File | Role |
|---|---|
| `service.go` | `Send`, `Accept`, `Get`, `List` |
| `publisher.go` | `AMQPPublisher` — declares the connector's queue and publishes the task with its lifetime; for a connector on every machine it declares nothing, the copies keep their own queues |
| `results_consumer.go` | `RunResultsConsumer` — feeds `Accept`; a message that could not be kept goes back to the queue |
| `repository.go` | bun queries; "the first ending stands" lives in `AddResult`, ending a task every instance answers in `settle` |
| `model.go`, `schemas.go`, `routes.go`, `errors.go` | the usual slice files |

The protocol itself — envelope, signatures, sealed input, message
bodies — is [`../wire`](../wire).

## HTTP surface

Mounted under `/api/v0`:

| Method | Path | Description |
|---|---|---|
| POST | `/connector-tasks` | Send a task: `{"application" \| "tags" \| "connector", "operation", "target", "target_name", "result_storage", "expires_in_seconds", "correlation_id"}`; one of the first three and `operation` are required. Answers `202` with the task — accepted, not done. `404` for an application or a connector name that is not there, `409` with why when no connector fits. |
| GET | `/connector-tasks` | Tasks, newest first. `?connector=<name>` for one connector's, `?target_name=<code>` for one application's, `?limit=` up to 500 (default 100). |
| GET | `/connector-tasks/:task_id` | One task with every result kept for it, oldest first, and `runs` — one per instance when every instance was to answer. |

## Boundaries

- No scheduling and no retries: a task whose connector dies on it
  expires or stays `taken`, and the caller decides what to do with the
  ending. A walk on a schedule is the pipeline action `connectors.send`
  ([`../actions/send`](../actions/send)).
- No events are emitted. One watcher (`Service.Watch`) is told of every
  answered task; `inventory_discover` ends its runs that way.
- Reads the registered connectors from `connectors`; `connectors` does
  not import this package. Applications are opened through the
  `Applications` port, wired in the composition root.
