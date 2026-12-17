# access_generate

Works out what accounts a principal is to have, by the rules of the
cartridges, and keeps the answer as [initiatives](../../inventory/initiatives/).
It touches no account: [access_plan](../access_plan/) compares the answer
with what there is, and [access_apply](../access_apply/) does the rest.

It is asked about one principal at a time, by the workflow action
`access_generate.run` or by `access_plan`:

```go
result, err := engine.Recompute(ctx, principalID, RecomputeFilter{...})
```

`RecomputeFilter` narrows it to one application or capability; empty, all
of the principal's initiatives are worked out anew.

## Rules

The policies of every cartridge, read anew each time, so a changed rule
counts from the next time on. With no rule at all `Recompute` fails
(`ErrNoRules`): taken for "nobody is to have anything", it would take
everything from everyone. So does a rule that does not read or compile.

**A rule that gives access** says `"gives": "access"` in its
`.meta.json` and is evaluated by `policy_assessment`, which the
composition root brings here as the port `Rules`. It is asked with the
principal (`id`, `kind`, `status`, `org_unit`, `start_date`, `term_date`,
`attributes`) and `now`, and answers `projected_facts`:

```json
[{
  "target": {"application": "microsoft_ad", "resource_type": "account"},
  "initiative": "birthright",
  "valid_from": "2026-01-12T00:00:00Z",
  "valid_until": null,
  "desired_state": {"present": true, "attributes": {"state": "active"}}
}]
```

- `state` is `active`, when left out, or `blocked`: the account is kept
  and shut.
- `initiative` is the kind. A `grace` only keeps what there is: it makes
  no account and opens none that is blocked.

**A rule of the mechanism `inheritance`** gives what an org unit has:

```json
{
  "source_org_unit_dn": "corp/europe/engineering",
  "grants": [
    {"application_slug": "microsoft_ad"},
    {"application_slug": "github", "capability_slug": "developer"}
  ]
}
```

The unit is the path of names from the root and matches exactly. A grant
with `capability_slug` is of a right inside the system.

What a rule gives and nobody here can, such as a system that is not among
the applications, is answered in `LeftOut`.

## Initiatives

The new answer is compared with the initiatives that stand; what is gone is
tombstoned and what is new is made, in one transaction. Two are the same
when their kind, state, application, capability, rule and the window the
rule named are the same. So two rules that give one account make two
initiatives, and the account stays while either stands.

`justification` holds the rule (`source_rule_id`) and the window it named.

After the commit go the events `inventory.initiative.created` and
`inventory.initiative.tombstoned`.
