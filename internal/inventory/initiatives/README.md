# initiatives

Audit trail behind every desired-state decision. An Initiative answers
the question "why does this principal need this account / capability
in this application?".

## Target shape

| `capability_id` | Initiative covers |
|---|---|
| `NULL`     | the existence of an account |
| `NOT NULL` | one capability on that account |

Multiple **active** initiatives may coexist for the same target —
access ⇐ any single active justification. No partial unique index
enforces "one active row per target".

`state` is what the account is to be while the initiative stands: `active`,
or `blocked`, kept and shut. `Wanted` folds all of a principal's initiatives
for one application into one answer: one that wants it active is enough.

## Validity window

`valid_from` and `valid_until` carry the **planned** window during
which the initiative is in force.

- Common case — both unset on insert: `valid_from` defaults to NOW()
  (column default + Go fallback in `Repository.Create`), `valid_until`
  stays NULL meaning open-ended.
- Scheduled case — "Monday onwards for two weeks": caller sets both
  explicitly. The initiative is inactive until `valid_from` arrives
  and deactivates again once `valid_until` passes.

`Initiative.IsActiveAt(t)` and `Initiative.IsActive()` combine the
window check with the tombstone check. `ListFilter.ActiveOnly` does
the same in SQL.

## Tombstone, never delete

Initiatives are audit records and **must not be removed**. Closure is
expressed by stamping `tombstoned_at`. No `closed_by`, no
`closure_reason` — the source of the justification (an org-unit
assignment, an approved request) is what gets revoked in its own
system; the platform reacts by tombstoning the initiative.

The `Repository` interface intentionally has no `Delete` method. Use
`Tombstone` to mark inactive, never DROP / DELETE.

## Repository

```go
Create(ctx,    tx, *Initiative) error
Tombstone(ctx, tx, id)          error   // idempotent
GetByID(ctx,   tx, id)          (*Initiative, error)
List(ctx,      tx, ListFilter)  ([]*Initiative, int, error)
```

`Tombstone` is idempotent — repeat calls on an already-tombstoned
row return nil. `ErrNotFound` only surfaces when the id does not
exist.

`ListFilter` supports filters on principal / application / capability
plus mutually-exclusive flags `AccountInits / GrantInits` and
`ActiveOnly / TombstonedOnly`, plus `Kind`.

## Kinds

The `kind` column carries one of:

| Value | Meaning |
|---|---|
| `inheritance`  | Derived from a structural attachment of the principal — org-unit membership today, project membership later. The specific source goes into `justification`. |
| `birthright`   | A rule gives it to everyone like the principal. |
| `grace`        | A rule lets the principal keep what it has for a while. It makes no account and opens none that is blocked. |
| `requested`    | Created through an approval workflow at the principal's request. |
| `delegated`    | Issued by another principal acting on the subject's behalf. The delegator goes into `justification`. |

A rule of a cartridge names the kind of what it gives.
