# core/cartridges

Source-agnostic provider for the cartridges, which live outside the
backplane git repo. The backplane reads workflow files, and the
engines policy manifests, from cartridges; this package is the single boundary
that abstracts where those files come from.

A cartridge is a directory of static files. Where it stands under the
cartridges root says what it is (`Ref.Kind`) and whose (`Ref.Customer`):

```
shared/platform/                                  ← id platform
shared/{products,apps,checks,frameworks}/<name>/  ← id checks.identity
clients/<customer>/…                              ← id acme.checks.identity
```

A folder that stands anywhere else is `ErrInvalidLayout`: nothing is left
out in silence. Any of these may be in a cartridge:

```
client.yaml, <name>.client.yaml   ← OAuth clients
workflows/*.yaml                  ← processes
policies/<bucket>/*.meta.json     ← policy manifests
policies/<bucket>/*.<ext>         ← mechanism-specific sibling files
                                    (.cedar, .prompt, .yaml, …)
manifest.yaml, account.yaml,      ← how an application's accounts are
descriptor.yaml                     made: identity, states, recipe
config.yaml                       ← tunable settings
projection.json                   ← a standard's controls
settings.yaml                     ← what a product's cartridge tells the product
defs/<kind>/<name>.yaml           ← a product's definitions, one a file
sets/<name>.yaml                  ← a product's sets of them
```

This package knows nothing about the grammar of a workflow or policy semantics —
it only enumerates cartridge ids, materialises files on disk, parses
the app cartridge YAML into typed structs, and reports when something
changes. Higher layers (`core/workflows`,
`engines/policy_assessment`, `core/policies`, the future access_apply)
consume the contents.

## What lives here

| File | Role |
|---|---|
| `interface.go` | `Ref`, `Kind`, `Provider`, `ErrNotFound`, `ErrInvalidLayout`, `ErrInvalidManifest`. |
| `manifest.go` | `Manifest` (mirrors the `.meta.json` sidecar) + sidecar loader. |
| `apps.go` | `AppCartridge` (manifest/account/descriptor projection), YAML loader, cross-file validator, `ErrInvalidApp`. |
| `clients.go` | `ClientManifest`, the OAuth clients of a cartridge. |
| `filesystem.go` | `FilesystemProvider` — finds the cartridges on their shelves, walks `policies/` recursively, scans `workflows/` flat. |
| `factory.go` | Named-provider registry. Only `filesystem` is registered today; a future `git` / `oci` / `zip` provider drops in alongside without touching callers. |
| `watcher.go` | `Watcher` — mtime polling helper. Suffix filter, seed-without-trigger first scan, `Run(ctx, interval, onChange)` loop. |
| `settings.go` | `SettingsOf` — the `settings.yaml` of a product's cartridges and the YAML files under its `defs/` and `sets/`, handed over unread: `GET /products/:product/settings`. |
| `routes.go` | `RegisterRoutes(g, provider)` — `GET /cartridges`, `GET /cartridges/:id`, `GET /cartridges/:id/policies`, `GET /cartridges/:id/workflows`, `GET /cartridges/:id/app`. Read-only. The render endpoint (`POST /cartridges/:id/app/descriptor`) lives in `core/descriptor` to avoid an import cycle. |

## Provider contract

```go
type Provider interface {
    List() ([]Ref, error)                                 // shared ones first
    Materialize(ref Ref) (string, error)                  // local dir on disk
    Policies(ref Ref) (map[string]Manifest, error)        // rule_id → manifest
    Workflows(ref Ref) ([]string, error)                  // absolute YAML paths
    App(ref Ref) (*AppCartridge, error)                   // nil when it has none
    Config(ref Ref) (ConfigFragment, error)
    Clients(ref Ref) (map[string]ClientManifest, error)   // client_id → manifest
}
```

- `Materialize` always returns a local directory path. Providers that
  fetch from elsewhere (git, OCI, zip) extract into a cached
  directory and return its root, so every downstream consumer can
  open files on disk uniformly.
- `Policies` fills `Manifest.BasePath` with the absolute path of the
  `.meta.json` file itself. Mechanism handlers use it as anchor to
  resolve their own sibling files (e.g. `<rule>.cedar`,
  `<rule>.prompt`). The platform does not check sibling file
  existence — that's the handler's job.
- Manifest mechanism is a free-form string. The platform does not know
  domain enums; consumer engines validate it against their own
  allowlist (PDP wants `"generic"`, scan engine adds `"sod"` /
  `"risk_scoring"` / `"llm_classification"` / …).

## Watcher

`NewWatcher(root, opts...)` returns an mtime-poll helper. The first
`Changed()` seeds the state and returns `false` (so consumers do their
boot-time load separately); every subsequent call returns `true` when
any tracked file's mtime, presence, or identity differs from the
previous scan.

`Run(ctx, interval, onChange)` loops at `interval` (default 5 s),
seeds on the first tick, and invokes `onChange` on every diff.
Failures inside `onChange` are logged — the previous in-memory state
stays in effect.

Suffix filter narrows what counts as a "change" for a given consumer:

- `cmd/backplane` watches `.yaml` → reads the workflows again.
- `cmd/pdp` watches
  `.meta.json` + their mechanism-specific siblings → rebuild handler
  state. `cmd/worker` reads the policies once, at start.
- The `core/policies` + `core/oauth_clients` sync loops do NOT use the
  watcher — they tick on their own 5 s schedule under a Postgres
  advisory lock.

## What this package does NOT do

- **No grammar / policy-DSL parsing.** That's the consumer's job
  (`core/workflows` for workflow files, mechanism handlers for
  policy bodies).
- **No catalog management.** No in-memory list of every loaded rule —
  consumers keep that.
- **No write path.** Edits land via filesystem changes; no provider
  method writes anything. REST surface is GET-only.
- **No event emission.** Catalog churn does not produce MQ events —
  per-process mtime polling is the design baseline.
