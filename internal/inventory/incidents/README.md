# incidents

The incidents of every product: something wrong that a person or a workflow
opened, with the objects it touches, put to a team and a person and moved
from stage to stage.

Who keeps them is one setting, the secret `itsm`
([`platform/itsm`](../../platform/itsm/)):

- **The backplane** (`local`). An incident moves by a stage graph kept in
  versions, and goes by the version it was opened on to its end. It is put to
  a platform [team](../teams/) and to a [person](../directory_users/) with a
  role in the product, not suspended.
- **An outside system.** Opened there, kept here as a copy. Reads are of the
  copies. A change reads the incident afresh first, so nothing is written over
  what someone changed there, and the copy is kept as the system answers.
  `RunSyncLoop` brings the copies up to date every 10 minutes. The objects an
  incident touches stay here and are never sent.

Both are in one table, told apart by `system`; changing the setting hides the
other's incidents and deletes none.

`product` is the OAuth client the request's token is of. `by` in a body is who
did it, as the history shows it; without it, the token's subject.

| Request | What it does |
|---|---|
| `GET /incidents?product=&key=&under=&after=&limit=` | A page, the newest first; `next` starts the one after. `under` is those whose key begins with it and a colon |
| `POST /incidents` | Opens one: `title`, `description`, `team`, `assignee`, `objects`, `key` |
| `GET /incidents/keeper` | Who keeps them: `system` (absent for the backplane), `takes_teams` |
| `GET /incidents/tally?product=` | How many are open, and how many of those nobody has |
| `GET /incidents/{number}` | One |
| `PATCH /incidents/{number}` | `title`, `description` (with `description_was`), `team`, `assignee`; null takes off |
| `GET /incidents/{number}/history` | Its moves and edits |
| `GET /incidents/{number}/ways` | Where it may move, and what each way asks |
| `POST /incidents/{number}/moves` | Moves it: `way`, `told` |
| `POST /incidents/{number}/objects` | `add`, `remove` |
| `GET /incident-people?q=&team=&limit=`, `GET /incident-teams?q=&limit=` | Whom it may be put to |
| `GET /incident-stages`, `GET /incident-stages/{version}`, `POST /incident-stages` | The stage graph |

## By key

A workflow keeps an incident under a key of its own, `drift:prod`, one open
at a time in a product:

| Request | What it does |
|---|---|
| `PUT /incidents/keyed` | Says what is wrong now (`objects`): opens the incident, updates it, or closes it when nothing is. `did` says which; `not_closed` comes with `why`. Safe to repeat |
| `POST /incidents/keyed/moves` | Moves it to a stage by name: `to`, `answers` |
| `PATCH /incidents/keyed` | `description`, `team` by name, `assignee` by email |

## Refusals

`{"detail"}` is words for the person who asked.

| Status | Why |
|---|---|
| 400 | What was sent does not hold |
| 404 | No such incident, or stages |
| 409 | The stage does not lead there, or the way asks for more |
| 412 | The description was changed in the outside system meanwhile |
| 422 | It cannot be put to this person or team |
| 502 | The outside system refused, or did not answer |

Emits `inventory.incident.opened`, `.moved`, `.updated`.
