# auth_password

Verifies a human's **first factor** — a password — against Glyph's user
directory ([`inventory/directory_users`](../../inventory/directory_users/))
and returns an authenticated **subject** (an assertion, not a token).

Separate from the authorization server by design: per the AS, "password
storage, MFA, passkey verification are separate capabilities; the AS
consumes their assertions and turns them into tokens." This engine
*produces* the assertion; the login ceremony + [`auth_oauth`](../auth_oauth/)
*consume* it.

## What it does

```go
sub, err := svc.Authenticate(ctx, Request{TenantID, Username, Password})
hash, err := auth_password.HashPassword(plain) // for provisioning
```

- **Authenticate** — look the user up, confirm `active`, bcrypt-compare
  the password, return the `Subject` (tenant, username, email,
  display_name).
- **HashPassword** — bcrypt hash for creating / changing a password.

## Security shape

- **bcrypt** (cost + salt embedded in the hash). Passwords are
  **hashed, never encrypted** — verification needs no plaintext recovery,
  and a reversible scheme would expose every password if the key leaked.
- **Constant-time** comparison via `bcrypt.CompareHashAndPassword`.
- **No enumeration.** Unknown user, wrong password, and disabled account
  all collapse to `ErrInvalidCredentials`; the unknown-user path still
  runs a bcrypt compare against a dummy hash so response time does not
  leak whether the account exists.

## Layering

Users are read through the narrow `UserStore` port; the composition root
(the future login ceremony host) wires the `directory_users` repository
behind it, so this engine imports **neither inventory nor bun**. `User`
is the engine's own minimal view.

## Not here

- The login **ceremony** (the authorization-code flow, redirects,
  the form) and **sessions** — `session-management` + the `auth_oauth`
  authorization-code cut.
- **MFA**, lockout, password policy (length / rotation / breach checks) —
  later capabilities that extend this engine or sit beside it.
- Token issuance — `auth_oauth`. This engine only proves *who* authenticated.
