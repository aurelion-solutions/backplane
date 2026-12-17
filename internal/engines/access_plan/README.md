# access_plan

Compares the accounts a principal is to have with those it has, and writes
the difference down as a plan ([access_plans](../../inventory/access_plans/)).
It changes no account.

It does not know why it is asked: someone hired, gone or moved are the same
question to it. That is the business of whoever calls it.

## The action

`access_plan.plan` `{principal_id}` answers
`{plan, needs_approval, items, later, left_out}`. Repeatable: the step is the
plan's cause, and a step handed out again gets the plan it made.

1. The rules are asked anew ([access_generate](../access_generate/), through
   a port).
2. For each application, what is wanted now is compared with the accounts
   there are, and again at each later moment one of the initiatives begins
   or ends. So a plan made today may hold "delete in three days".
3. A new account gets its name and fields by the recipe of the
   application's cartridge (`core/descriptor`).

| Wanted | The account is | Item |
|---|---|---|
| active | not there | `create` |
| active | blocked | `unblock` |
| blocked | active | `block` |
| none | there | `delete` |

- Of a locked principal every account is to be blocked.
- An account no rule ever gave is left as it is and told in `left_out`:
  nobody ever said why it is there. One whose employment is over loses it
  with the rest.
- A plan that blocks or deletes anything waits for a person's approval.
- `left_out` says what the plan does not do and a person may expect.
