# secretmanagers

Secret-store contracts plus every shipped backend, in the same shape as
`platform/siem`, `platform/storage`, `platform/llm` — interface +
factory + one file per backend.

## Interfaces

Three composable interfaces:

```go
type Manager interface {
    Get(name string) (string, error)
}

type Mutator interface {
    Set(name, value string) error
    Delete(name string) error
}

type FullManager interface {
    Manager
    Mutator
}
```

Most callers only need `Manager` — bootstrap configuration reads
secrets at start (`core/config.Load`). Components that actually rotate
or write secrets ask for `FullManager`; trying to write through a
`Manager` is a compile error.

## Providers

| Name | File | Status |
|---|---|---|
| `file` | `file.go` | wired — JSON file, dev-only |
| `vault` | `vault.go` | stub |
| `openbao` | `openbao.go` | wired — KV version 2 engine; Kubernetes or token auth (see below) |
| `akeyless` | `akeyless.go` | stub |
| `conjur` | `conjur.go` | stub |

Stubs embed `Stub{}` — every method returns `ErrNotImplemented`.

### OpenBao

Each key is a secret of its own in a KV version 2 engine, at
`<mount>/<path>/<key>` — `applications/<id>` is
`secret/backplane/applications/<id>` with the mount `secret` and the path
`backplane`. `Set` writes `{"value": "<string>"}` and `Get` gives that string
back; a secret put by hand with fields of its own (a settings section such as
`postgres`, put with `bao kv put secret/backplane/postgres @postgres.json`) is
given back as its fields in one JSON object, the way `file` gives back a nested
object. `Delete` forgets every version.

It is configured from the environment; every variable but the last is required:

| variable | value |
|---|---|
| `AURELION_OPENBAO_ADDR` | OpenBao's address, such as `https://openbao.aurelion:8200` |
| `AURELION_OPENBAO_MOUNT` | the KV version 2 engine's mount, such as `secret` |
| `AURELION_OPENBAO_PATH` | the folder every key is under, such as `backplane` |
| `AURELION_OPENBAO_AUTH` | `kubernetes` (the pod's service-account token) or `token` (a token from a file) |
| `AURELION_OPENBAO_ROLE`, `AURELION_OPENBAO_AUTH_MOUNT` | with `kubernetes`: the auth method's role and mount |
| `AURELION_OPENBAO_TOKEN_FILE` | with `token`: the file the token is in |
| `AURELION_OPENBAO_SA_TOKEN_FILE` | with `kubernetes`, optional: the service-account token, when not at the pod's default path |

TLS comes from the client's own variables (`BAO_CACERT`, `BAO_CAPATH`,
`BAO_SKIP_VERIFY`). The token is had at start, so a store that cannot be
reached or turns the token down stops the binary at once; when a request is
turned down later because the token expired, it is had again once and the
request repeated. The token's policy needs `create`, `read`, `update` on
`<mount>/data/<path>/*` and `delete` on `<mount>/metadata/<path>/*`.

## Factory

`Factory` is a name → `Constructor` registry. Providers register
themselves at composition time:

```go
sf := secretmanagers.NewFactory()
secretmanagers.RegisterFile(sf, ".secrets.json")
secretmanagers.RegisterVault(sf)
// …
mgr, err := sf.Get(settings.SecretManager.Provider)
```

Safe for concurrent use.

## Naming

Secret names are flat strings. Convention: `<scope>/<key>` —
`journey/database_url`, `cartridges`, `app/jwt_signing_key`. The
backend may translate that into a file path, a Vault mount, or a
column. Callers never assume.

## Errors

- Missing secret → typed `ErrNotFound`. Callers check this and fall
  back to defaults (in `core/config`) or fail closed (in bootstrap).
- Stub providers → typed `ErrNotImplemented`.
- Backend errors propagate as-is.

## What this package does NOT do

- Validate secret content. A secret is an opaque string. Parsing is
  the caller's job.
- Cache. Callers cache at the layer that knows the lifetime — most
  often `core/config` after `Load()`.
- Rotate. Rotation is a runtime capability on top of `Mutator`, not
  something the provider handles automatically.
