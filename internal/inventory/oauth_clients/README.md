# oauth_clients

Persistent store for OAuth 2.1 / OIDC **client registrations** — the
relying parties and machine identities that may request tokens from the
authorization server ([`engines/auth_oauth`](../../engines/auth_oauth/)).

State only: `model.go` + `repository.go`, no business logic. The engine
decides what a client may *do*; this slice just persists the rows and
hands them back through the repository.

## Entity

| Field | Holds |
|---|---|
| `(tenant_id, client_id)` | Natural key. `client_id` is unique **within a tenant**, never globally. |
| `type` | `confidential` (authenticates with a secret) or `public` (cannot keep a secret — PKCE, a later cut). `CHECK`-constrained. |
| `secret_hash` | SHA-256 hex digest of the client secret. Client secrets are high-entropy, so a fast digest (not bcrypt) is the right primitive; constant-time comparison happens at the engine. Empty for public clients. |
| `grant_types` / `scopes` / `redirect_uris` | `jsonb` arrays — what the client is allowed to do / ask for / be redirected to. |

## Tenant scoping

Every client is scoped to a tenant (auth_oauth ADR-011: client / token /
key / policy are all tenant-scoped). Cross-tenant `client_id` collisions
are allowed here; cross-tenant *token validity* is not — that is the
engine's job, not this slice's.

## Read / write path

The repository runs every method against the caller-supplied `bun.IDB`,
so a caller controls the transaction.

- `GetByClientID(tenant, clientID)` — resolves the natural key; returns
  `ErrNotFound` when no row matches. The engine reads through this behind
  its narrow `ClientStore` port (wired by the composition root, so the
  engine never imports this slice).
- `Create` — inserts a new client.

The admin-facing registration UX (the Glyph console creating clients) is
a later cut; today the seed row in migration `20260607120000_oauth_clients`
provides one confidential `client_credentials` demo client (`glyph-demo`).
