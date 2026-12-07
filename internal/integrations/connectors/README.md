# connectors/

Part of Layer-2 `integrations/` — the systems Aurelion governs and the
machinery that reaches them. This slice owns the **connector instance
registry** and the **selection** primitives engines use to pick an
instance. Sending a task to a connector and keeping what it answers is
the [`tasks/`](tasks/README.md) subpackage.

A connector is an external backend that a person registers with
Aurelion by name and that executes operations on a governed system
(discover accounts, disable an account, verify a fact). This package
does not implement connectors — it tracks the registered ones.

## Two concerns

| Concern | Files | What it does |
|---|---|---|
| **Registry** | `model.go`, `repository.go`, `service.go`, `heartbeat_consumer.go`, `wire/` | `ConnectorInstance` rows in Postgres: registered over HTTP, kept current by signed heartbeats read from MQ. |
| **Selection** | `selector.go` | Which connector a task goes to: the first by name that carries every required tag, announces the operation and is online. |

## Registry & registration

An admin registers a connector by name and gives it its **tags**
(`POST /connector-instances`), and gets one **registration string**,
shown once:

```text
au_v1:<name>:<secret>:<backplane's public signing key>
```

It goes into the connector's settings. The connector derives two key
pairs from the secret — one to sign what it sends, one to open what is
sealed for it. The backplane derives the same public keys when it makes
the string, stores only those, and forgets the secret.

A connector publishes a signed heartbeat on the heartbeat exchange
(routing key = its name). `RunHeartbeatConsumer` (started in the
composition root) hands each one to `Service.AcceptHeartbeat`, which
acts on it only when all of this holds:

- the sender's name is registered;
- the message is a heartbeat for the backplane, signed with that name's
  registered key, sent within five minutes of the backplane's clock;
- the keys it announces are exactly the registered ones.

Then the row takes the heartbeat's `kind`, `software` and `operations`,
and `last_seen_at` is stamped. Anything else is logged and dropped,
never requeued: write access to the broker makes noise, not a
connector.

## Tags

A connector's tags say what it may be sent: a task for an application
goes only to a connector that carries every one of the application's
tags. So they are the admin's, never the connector's — given at
registration, changed with `PATCH /connector-instances/:instance_id`,
which keeps the registration and its keys. Tags a heartbeat carries are
not read: whoever holds a registration cannot widen what it is sent.

Tags are trimmed, kept once, at most 32 of them and 64 characters each.
Registering a name again without `tags` keeps the ones it has.

- **Online** = an accepted heartbeat within the last 2 minutes
  (`onlineThreshold`). A connector never heard from is not online.
- **Registering a name again** gives a new string and clears
  `last_seen_at`; the old string stops working.
- **Removing** a registration (`DELETE /connector-instances/:instance_id`)
  is the only way a row goes away. A silent connector stays registered.

The backplane's own signing key is the `connectors` settings section
(`signing_key_b64`, a 32-byte Ed25519 seed). Without one the backplane
makes an ephemeral key at start, and every registration string stops
working at the next restart.

`wire/` is the protocol itself — envelope, registration string, sealed
targets — with no broker and no database.

## Selection

`Choose` (and `Service.SelectFor` over the registry) names the connector
a task goes to: the first, by name, that carries every required tag,
announces the operation and is online. No tags named matches nothing —
what names no tag is sent to no connector. When none fits, the error
wraps `ErrNoMatchingInstance` and says why: no tags, nobody carries
them, nobody that carries them announces the operation, or those that
fit are silent. `tasks` chooses this way for every task that does not
name its connector.

`MatchingForTags` returns every connector carrying the tags, in the wire
shape — the `applications.MatchingProvider` contract, satisfied without
forcing `applications` to import this package directly (the composition
root wires a thin adapter).

## HTTP surface

Mounted under `/api/v0`:

| Method | Path | Description |
|---|---|---|
| POST | `/connector-instances` | Register `{"name": …, "tags": […]}`; answers the instance and its `registration` string, this once. A name already registered gets a new string, and keeps its tags when none are given. |
| PATCH | `/connector-instances/:instance_id` | Give the connector `{"tags": […]}` in place of the ones it has, or 404. |
| GET | `/connector-instances` | List every registered instance. |
| GET | `/connector-instances/:instance_id` | One instance by name, or 404. |
| DELETE | `/connector-instances/:instance_id` | Remove the registration, or 404. |

No answer carries key material except the registration string of the
`POST` that made it. `InstanceWire` is exported because the
`applications` matching endpoint serialises the same shape.

## Boundaries

- The slice does **not** implement connector logic, write to the lake,
  or normalise payloads — it registers and tracks.
- It does not send anything to a connector: that is `tasks/`, which
  reads the registered keys from here and is not imported back.
