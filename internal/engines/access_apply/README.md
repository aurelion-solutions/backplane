# access_apply

Carries out plans of access ([access_plans](../../inventory/access_plans/)):
has the connector of each system make, block, unblock or delete the account,
and sees for itself that it is done.

| Action | What it does |
|---|---|
| `access_apply.run` `{plan}` | carries out what is due of one plan |
| `access_apply.due` | the same of every plan with an item whose day has come |

Both answer `{plans, done, dropped, later}` and are repeatable.

- A plan that takes access away and that nobody approved is refused.
- Before an item the rules' answer is looked at again. One no longer wanted,
  such as a deletion of someone who came back, is `dropped`.
- `list_accounts` is asked before and after each change. What is so already
  is not done again, and the connector's word alone is not enough.
- One item that fails does not stop the others. The step then fails and
  says which did; carrying the plan out again does what is left.
- What a connector has to be able to do is in the cartridges,
  `shared/apps/README.md` of the cartridges.
