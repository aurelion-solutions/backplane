# applications/

Part of Layer-2 `integrations/`. This slice owns the **Application**
domain entity — the catalog of external systems Aurelion governs (an
HRIS, an IdP, a SaaS app, a database). It is the place where "what do we
govern" is recorded.

An Application is also what a connector is sent to. A task for it goes
to a connector that carries every one of its `required_connector_tags`
— tags an admin gave the connector when registering it — announces the
operation and is online; the choosing lives in
[connectors](../connectors/), the sending in
[connectors/tasks](../connectors/tasks/). The task carries the
application's whole input: its `config`, with its secrets laid over it.

An Application may be an **instance of a module**: one deployment of a
part of a system in an environment, with its own address and its own
sign-in. The system (DBSS) and its modules (Optima, TC) are kept by
[environments](../../inventory/environments/); an instance names the
environment and the module, and is given the module's system. One
environment may hold several instances of one module, blue and green, each
by a name no other instance there has, case aside. A
product reaches a module through its instance: Mint's stand of a CRM is
the CRM's instance in an environment.

## The entity

| Field | Meaning |
|---|---|
| `name` | Human label (1..255 chars); not unique. |
| `code` | Stable machine identifier, unique, pattern-validated. The unique key clients pin to. |
| `config` | The open half of a task's input, a JSON object: an address, a port, a user name. Shown by every read. |
| `secrets` | The secret half: a password, a key, a token. Written on create and update, kept by the secret manager under `applications/<id>`, never answered back. |
| `has_secrets` | Whether there are secrets kept. |
| `required_connector_tags` | The tags a connector must carry, every one of them, to be sent this application's tasks. With none, no connector is. Trimmed, kept once, at most 32 of 64 characters each. |
| `is_active` | Whether the application is in service. Decommission flips it false. |
| `environment_id`, `module_id` | The environment and the module it is an instance of; both or neither. The module's system must stand in that environment. |
| `system_id` | The system of its module; set by the platform. |
| `owner` | Accountable party (email / team handle), nullable. Carried as **inventory data**, not UI-managed config — findings on this application's accounts inherit it for routing. |

The snake_case JSON wire shape is locked: `aurelion-engineering-studio`
and other clients pin to these field names, so renaming a field is a
breaking change for every consumer.

## Service rules

- **Create / Update** validate the payload (`ErrInvalid`), normalise
  tags + config, and translate the Postgres `23505 /
  uq_applications_code` unique violation into the typed
  `ErrCodeAlreadyExists`. Secrets are kept before the row: an
  application is never kept as having secrets that are not there.
- **Update** is a partial patch — an empty patch returns `ErrNoFields`.
  `secrets` left out stay as they are; `{}` forgets them.
- **Open** finds an application by its id or its code and puts its
  config and its secrets together into a task's input; where both name
  a field, the secret one stands. **OpenModule** does the same for a
  module alone: what a workflow step is given when its action opens an
  arg (see [workflows](../../core/workflows/README.md)). **Carrying** lists the applications in
  service whose tags include every one given — what `connectors.send`
  sends to when a schedule names tags.
- **Decommission** flips `is_active` false and emits
  `inventory.application.decommissioned`. It is idempotent: calling it on
  an already-inactive application is allowed and still emits the event.
  Per the engine rules, the **service is the only event emitter** — the
  emit happens after the state change lands, and a failed emit fails the
  call.
- **Delete** hard-removes the row and its secrets (distinct from
  decommission, which keeps the audit trail).

## HTTP surface

Mounted under `/api/v0`:

| Method | Path | Description |
|---|---|---|
| GET | `/applications` | List all, ordered by name. `?modules=true` lists only instances of modules; `&environment=`, `&system=` and `&module=` narrow them. |
| POST | `/applications` | Create. 400 on an invalid payload, 409 on duplicate code. |
| PATCH | `/applications/:id` | Partial update. |
| DELETE | `/applications/:id` | Hard delete, with its secrets. |
| GET | `/applications/:id/matching-connector-instances` | Connectors that carry every tag of this application (`?online_only=false` to include offline). None when it has no tags. |

A task for an application is sent with `POST /connector-tasks`
`{"application": "<id or code>", "operation": …}`.

## Cross-slice boundary

The matching endpoint needs the connector registry, but this package
must **not** import `connectors` directly. It declares a narrow
`MatchingProvider` interface (`MatchingForTags(ctx, tags, onlineOnly)`)
and the composition root wires a thin adapter over
`connectors.Service.MatchingForTags`. The return type is intentionally
`any` — the wire shape is owned by `connectors` and serialised
unchanged. Pass `nil` for the matcher only when the connectors slice is
deliberately disabled; the route is then simply not mounted.
