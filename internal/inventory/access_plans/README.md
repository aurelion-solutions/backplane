# access_plans

What is to be done so that a principal has the accounts it is to have: a
plan, and an item for each change of one account.
[access_plan](../../engines/access_plan/) makes plans,
[access_apply](../../engines/access_apply/) carries them out, and a product
shows them and passes on a person's approval.

| A plan is | |
|---|---|
| `waiting` | for a person's approval: it blocks or deletes something |
| `ready` | being carried out, or an item waits for its day |
| `done` | every item is over |
| `failed` | an item failed; carrying it out again tries it again |
| `superseded` | a later plan of the principal took its place |

An item is `planned`, `doing`, `done`, `failed` or `dropped` (no longer
wanted when its turn came). `reasons` name the rules it comes from, or
`none` when nothing gives the account any more; `not_before` is its day.

The approval is kept in the status, so no caller can go around it.

## HTTP

| Request | |
|---|---|
| `GET /access-plans?principal_id=&status=&limit=&offset=` | newest first, with `total` |
| `GET /access-plans/{id}` | one, with its `items` |
| `POST /access-plans/{id}/approval` | `{by}`, the person. `400` without one, `409` when the plan is superseded |

## Events

`access.plan.approved`, `access.plan.done`, `access.plan.failed`. A workflow
waits for the first by `plan`.
