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
| `username`, `email` | Either signs the person in, whatever its case. Neither may be another person's username **or** email. |
| `password_hash` | bcrypt hash (cost + salt embedded; self-contained). Empty for a passwordless / invited user. Verified constant-time in [`engines/auth_password`](../../engines/auth_password/) — never here. |
| `status` | `active` (may sign in) / `suspended` / `invited` (provisioned, no credential yet). |
| `display_name` | The name shown to people. |
| `signed_in_at` | When they last signed in. |
| `roles` | One role in each product they may use (`directory_user_roles`). |

## Roles

A product is an OAuth client, and its cartridge declares what a person may
be in it: `roles: [admin, viewer]` in `clients/<product>.yaml`. A product
that declares roles lets in only people given one of them; the role comes to
it as the `role` claim of the id_token.

## API

| Request | What it does |
|---|---|
| `GET /directory-users?q=&team_id=&client_id=&status=&limit=&offset=` | People by username; `q` is a part of a username, email or name |
| `POST /directory-users` | Adds a person with their roles. No password: they are `invited` and get in by a sign-in link |
| `GET /directory-users/{id}` | One person |
| `PATCH /directory-users/{id}` | `email`, `display_name`, `password`, `suspended` |
| `PUT` / `DELETE /directory-users/{id}/roles/{client_id}` | Their role in a product |

Another email, another password and being suspended end every platform
session the person has.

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

- Teams — [`teams`](../teams/).

`service.go` is the only writer of people and roles and emits
`inventory.directory_user.*`. `peopletest` is the directory in memory, for
tests of what is built on it.
