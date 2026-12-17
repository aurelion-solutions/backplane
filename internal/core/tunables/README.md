<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# core/tunables — runtime-tunable platform config

The platform's third config plane. See **ADR-011** for the decision.

| Plane | What | Change cadence |
|---|---|---|
| `core/config.Settings` | bootstrap/infra (DSN, MQ, signing key) | restart |
| `core/policies`, `core/workflows` | declarative **rules** and processes from cartridges | hot-reload |
| **`core/tunables`** | declarative **settings** (timeouts, modes, TTLs) | hot-reload |

Config changes through **git only** (IaC/CaC). The HTTP surface is
**read-only with provenance** — there is no mutation endpoint, by design.

## How it fits together

```
cartridge config.yaml          engine                       Service
─────────────────────          ──────                       ───────
session:                       auth_session           Resolve(registry, fragments)
  idle_timeout: 45m      ──►    .Register(registry)    ──►     defaults ⊕ fragments
  binding: cookie               (schema + defaults)            → Effective{key:{value,source}}
                                                               │
                          GET /api/v0/config  ◄────────────────┘  (read-only, provenance)
```

1. **Each engine owns a section.** `auth_session.Register(reg)`
   adds the `session` schema (known keys, kinds, defaults). Central
   mechanism, decentralised schemas — no god-schema.
2. **Cartridges contribute fragments.** A `config.yaml` at a cartridge
   root, namespaced by section (`session:`, `oauth:`), never by product.
3. **The Service resolves and hot-reloads.** `Resolve` layers fragments
   over code defaults; `RunRefreshLoop` re-resolves every 5s.

## Precedence (fail-closed)

- A code default is the floor — the system runs with zero fragments.
- A cartridge value overriding a default is normal.
- Two cartridges, same key, **same value** → idempotent, allowed.
- Two cartridges, same key, **different values** → `ErrConflict` naming
  both cartridges, the key, and the two values. No last-writer-wins.
- Unknown section / key, or a value that won't coerce to the key's kind
  (`idle_timeout: banana`) → fails at resolve, loudly.

On a resolution error the Service **keeps the last good snapshot** and
returns the error — a bad cartridge change never silently takes effect.

## Provenance

The effective config is `section → key → {value, source}`, where source
is `default` or `cartridge:<ref>`. An operator can always answer "why is
my timeout 45m, and which cartridge set it".

## Kinds

`duration` (string like `30m`/`8h`/`30d` → `time.Duration`), `bool`,
`int` (→ `int64`), `string` (optional closed `Enum`). Durations accept a
whole-day `d` suffix the stdlib rejects.

## Adding a section (for engine authors)

```go
func Register(reg *tunables.Registry) error {
    return reg.Register("mysection", tunables.SectionSchema{
        "max_attempts": {Kind: tunables.KindInt, Default: int64(5)},
        "mode": {Kind: tunables.KindString, Default: "strict",
                 Enum: []string{"strict", "lax"}},
    })
}
```

Then wire `Register` into the composition root before `NewService`, and
read values with `svc.Int("mysection", "max_attempts")` etc. The first
consumer is `internal/engines/auth_session`.

## Not here

Per-tenant cartridge scoping and a PG mirror are deferred (ADR-011
"Not decided"): multi-tenancy is still nascent and the resolution is
pure, so every process resolves locally from the same cartridges on disk.
Secret-bearing values stay in the secret manager, never in a fragment.
