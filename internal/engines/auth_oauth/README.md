# auth_oauth

The OAuth 2.1 / OpenID Connect **authorization server** engine — **the
only place in Aurelion that signs a token.** Every other service either
calls it (to get a token) or verifies a token it issued.

Two grants are implemented: **`client_credentials`** (machine clients) and
**`authorization_code`** (a human authorizing a third-party app — the OIDC
keystone). Later cuts add refresh rotation, a `/userinfo` endpoint + profile
claims, a real consent screen, DPoP, PAR, token exchange, and key
persistence / rotation.

## What it does

```go
resp, err := svc.IssueClientCredentials(ctx, ClientCredentialsRequest{...})
res,  err := svc.Authorize(ctx, AuthorizeRequest{...})     // mint a code
tok,  err := svc.ExchangeCode(ctx, CodeExchangeRequest{...}) // code → tokens
claims, err := svc.Validate(ctx, accessToken)
set := svc.JWKS() // public keys for verifiers / the jwks endpoint
```

- **IssueClientCredentials** — authenticate a confidential client
  (`client_id` + secret), then mint an RS256 JWS access token (`iss`,
  `sub` = client_id, `aud`, `exp`, `iat`, `jti`, `scope`, `client_id`,
  `tenant`).
- **Authorize** — for a human who already holds an SSO session (the
  transport resolves the session and passes the subject in): validate the
  client, exact-match the `redirect_uri`, require PKCE (`S256`), and mint a
  single-use authorization code bound to the subject, client, redirect_uri,
  PKCE challenge, scope, and OIDC nonce. The code's hash is stored through
  the `CodeStore` port; the raw code is only ever in the redirect.
- **ExchangeCode** — consume the code (single-use), verify PKCE +
  redirect_uri/client binding + the client secret for confidential clients,
  then mint an access token (`sub` = the human's directory-user id) and,
  when the granted scope includes `openid`, a signed OIDC **`id_token`**
  (`iss`, `sub`, `aud` = client, `exp`, `iat`, `auth_time`, `nonce`,
  `preferred_username`, `email` and `name` with their scopes, and `role`
  for a client that declares roles, and `sid`, the SSO session).
- **AuthenticateClient**, **SignedIn** — a product holding a `sid` asks,
  by its own secret, who the person is now; `ErrAccessDenied` once they
  may no longer be let in.

A client that declares roles lets in only people given one of them:
`Authorize` fails with `ErrAccessDenied`, and so does one for a suspended
person. `ExchangeCode` asks again, since either may have changed. Who a
person is comes through the `PeopleStore` port, wired to
[`inventory/directory_users`](../../inventory/directory_users/).
- **Validate** — verify signature against the public key set, check
  expiry, check issuer. Returns the claims.

## Layering — narrow ports, no inventory import

The engine reads clients and persists codes through narrow ports:

```go
type ClientStore interface {
    Lookup(ctx, tenantID, clientID) (*Client, error)
}
type CodeStore interface {
    Save(ctx, *StoredCode) error
    Consume(ctx, tenantID, codeHash) (*StoredCode, error) // single-use
}
```

The composition root (`cmd/pdp`) wires the
[`inventory/oauth_clients`](../../inventory/oauth_clients/) and
[`inventory/authorization_codes`](../../inventory/authorization_codes/)
repositories behind them, so this engine imports **neither inventory nor
bun**. `Client` / `StoredCode` are the engine's own minimal views.

## Security shape

- **Secrets** are compared constant-time against the stored SHA-256 hex
  digest.
- **PKCE is mandatory** on the authorization-code flow (OAuth 2.1): only
  `S256`, verified as constant-time `BASE64URL(SHA256(verifier)) ==
  challenge`. Public clients rely on it alone; confidential clients add a
  secret.
- **Single-use codes.** A code's hash is stored and `Consume` deletes it
  atomically, so a replay finds nothing. The `redirect_uri` is exact-match
  only (no prefix/wildcard) and pinned across authorize → exchange.
- **Indistinct failures.** Unknown client / wrong secret / wrong type
  collapse to `ErrInvalidClient`; every code binding failure (bad PKCE,
  redirect mismatch, expired, replayed) collapses to `ErrInvalidGrant`;
  every token validation failure to `ErrInvalidToken` — a caller never
  learns *which*.
- **Scope** — an empty request grants all the client's allowed scopes;
  any requested scope outside the allowed set is `ErrInvalidScope`.
- The transport maps these errors to RFC 6749 codes (`invalid_client`,
  `unauthorized_client`, `invalid_scope`, `invalid_grant`, …).

## Signing key

`NewSigner(pemKey)` takes an RSA private key in PEM (PKCS#1 or
PKCS#8). An **empty** `pemKey` generates an ephemeral 2048-bit key at
boot — fine for local dev, but tokens stop validating after a restart.
Real deployments supply a stable key via the secret manager
(`config.OAuth.SigningKeyPEM`). The `kid` is the key's thumbprint
(RFC 7638), so a changed key is fetched anew by whoever checks tokens. Key rotation and a persistent key store
are later cuts.

## Where it runs

Hosted in the SLO-isolated `pdp` process. The HTTP surface (authorize /
token / introspect / jwks / discovery) lives in
[`cmd/pdp/transport/oauth`](../../../cmd/pdp/transport/oauth/); this
package is transport-agnostic. `/authorize` resolves the human's SSO
session (minted by the [login ceremony](../../../cmd/pdp/transport/login/))
before calling `Authorize` — the engine never touches cookies.

## Not in this package

- Token *validation middleware* on `/api/v0` (every service verifying
  inbound tokens) — a later platform cut.
- A `/userinfo` endpoint,
  and a real consent screen (the keystone auto-consents first-party
  clients) — later cuts.
- Policy decisions ("can this subject do this action") — that is the
  PDP (`policy_assessment` / AuthZen). This engine issues tokens; the PDP
  decides what they grant.
