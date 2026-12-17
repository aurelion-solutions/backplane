<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# engines/auth_session

Owns browser-bound SSO sessions for Glyph's human login. The `Service` is
the **sole writer** of session state and the **sole emitter** of session
events.

## Two roles

1. **Session lifecycle.** `Create` (mint on successful login), `Resolve`
   (validate a cookie token against the store + live timeouts, advancing
   the idle clock), `ResolveByID` (the same for a product that holds the
   session's id from its id_token), `Revoke` (logout / admin), `ListActive`.
2. **Config owner.** First consumer of the tunable-config plane
   (`core/tunables`, ADR-011): registers the `session` section schema
   (idle/absolute timeouts, remember-me + timeout, binding mode) with code
   defaults, and reads the resolved values **live on every call** so a
   cartridge change takes effect without a restart.

## Ports (engine imports no inventory / bun)

- `SessionStore` — persistence; the composition root wires
  `inventory/sessions` behind it. `GetByTokenHash` returns `(nil, nil)`
  on absence (the engine turns it into `ErrInvalidSession`).
- `EventSink` — mirrors `core/events.Sink`; nil no-ops.

## Token & expiry model

The cookie carries a 256-bit opaque token; only its SHA-256 hash is
stored. `Create`'s absolute ceiling is `absolute_timeout`, or
`remember_me_timeout` when remember-me is requested **and** enabled by
config. `Resolve` fails closed: unknown / revoked → `ErrInvalidSession`;
past idle or absolute → `ErrSessionExpired`. A remember-me session has no
idle limit.

## Events

`auth.session.created`, `auth.session.revoked` (actor =
`engines.auth_session`, target = subject).

## Boundaries

Persistence + migration: `internal/inventory/sessions`. HTTP ceremony
(`/login`, `/logout`, `/session`): `cmd/pdp/transport/login`. First-factor
verification: `engines/auth_password`. Turning a session into OAuth tokens
(authorization_code + PKCE) is a later cut on top of this engine.
