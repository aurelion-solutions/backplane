<!--
SPDX-FileCopyrightText: 2026 Michael Abramovich

SPDX-License-Identifier: BUSL-1.1
-->

# engines/importer

The migration-tooling engine — ingests another product's identity export into
Glyph. The replacement wedge for a team leaving a competing IdP.

Provider-based: one provider per real source product. A provider decodes that
product's export into the neutral `Payload`; the engine lands the `Payload`
across Glyph's inventory, knowing nothing about any source product. Adding a
product is a new provider, not a new engine.

```
POST /api/v0/import/{provider}   # raw body = that product's export
```

Returns an `ImportReport` (`provider`, `group`, `users_imported`,
`users_skipped`, `clients_imported`, `clients_skipped`, `groups_found`,
`customer`).

## Providers

| Slug | Source | Acquisition |
|------|--------|-------------|
| `keycloak` | Keycloak `realm-export.json` | native export file |

Acquisition is decoupled from ingestion: a provider parses raw bytes. Where
those bytes come from — an export file the operator uploads, or (for a product
with no export) a separate browser-automation scraper that produces the same
dump — is never the engine's concern.

## What it lands (this cut)

- **User identities** → the directory via the `DirectorySink` port. Idempotent
  by username. A migrated password credential lands the user `active`; an
  enabled user without one lands `invited` (must set a password); a disabled
  one lands `suspended`.
- **OAuth clients** → config-as-code cartridge YAML (`CartridgeWriter`) with a
  confidential client's secret in the secret manager (`SecretWriter`), never in
  git, as `clients/<customer>/apps/<client>/client.yaml`. A client with no usable
  grant is skipped. The operator reviews the generated files; the [`core/oauth_clients`](../../core/oauth_clients/)
  sync mirrors them to PG.
- **Groups** — counted only. Glyph has no auth-group model yet.

## Layering

Writes through the narrow `DirectorySink` / `CartridgeWriter` / `SecretWriter`
ports (the composition root wires the real backends), so the engine imports
neither inventory nor bun. Providers live under `providers/` and depend on the
engine's IR; the engine never imports a provider — they are wired at the
composition root.
