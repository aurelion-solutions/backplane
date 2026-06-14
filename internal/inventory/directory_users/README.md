# directory_users

The **human side of Glyph's authentication directory** — the local user
records a person authenticates *as*.

This is the auth **source of truth** ("who may sign in, with what
credentials"), distinct from the governance warehouse
([`principals`](../principals/) + [`accounts`](../accounts/)). Per
brainstorm **L3** it lives in the platform, not the Glyph product —
authentication must survive even if the product is deleted.

## Entity

| Field | Holds |
|---|---|
| `(tenant_id, username)` | Natural key. Username is unique within a tenant. |
| `password_hash` | bcrypt hash (cost + salt embedded; self-contained). Empty for a passwordless / invited user. Verified constant-time in [`engines/auth_password`](../../engines/auth_password/) — never here. |
| `status` | `active` (may sign in) / `suspended` / `invited` (provisioned, no credential yet). |
| `email` / `display_name` | Profile attributes for claims / the console. |

## No principal FK — the link is reconciled, not stored

A directory user carries **no** `principal_id`. The tie to a governed
identity is produced by **reconciliation**: the directory is observed
into an `Account(application = Glyph) → Principal`, exactly like every
other connected system's accounts. The directory feeds the inventory,
never the reverse.

```
directory_users (auth source of truth)
      │  reconcile (Glyph as a source)
      ▼
Account(app = Glyph, username) → Principal (Employment / Customer)
```

This keeps the inventory uniform (no special "natively-created"
account) and lets the rest of the suite govern Glyph's own users —
Lens audits their posture, Journey runs lifecycle on them.

## Not here

- Password **verification** and hashing policy — [`engines/auth_password`](../../engines/auth_password/).
- MFA enrolments, passkeys, lockout — later capabilities; they extend
  the directory but are their own concerns.
- Sessions and the login ceremony — `session-management` + the
  authorization-code cut, surfaced through Glyph.

State only: `model.go` + `repository.go`, no business logic. The seed
row (`alex.rivera`, migration `20260607130000_directory_users`) is a
demo user proving password authentication end-to-end.
