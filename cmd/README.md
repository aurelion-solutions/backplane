# cmd/

One `main.go` per binary. Every process boots the same way: read
`AURELION_SECRET_PROVIDER` / `AURELION_SECRETS_FILE`, load config
via the secret manager, wire infra, then start its loop.

| Binary | Role |
|---|---|
| [`backplane`](backplane/) | HTTP API + composition root for inventory, workflows (what starts a run and moves it on), and the cartridge sync loops. |
| [`worker`](worker/) | Carries out the steps of workflows that call the backplane's own actions. |
| [`ingester`](ingester/) | Lake-stream worker — consumes `au.ingest`, anti-joins, writes the lake. |
| [`pdp`](pdp/) | Policy Decision Point — AuthZ / AuthN request/response host. |
| [`inference-gateway`](inference-gateway/) | The single network entry point for LLM inference — callers stream through it; a GPU worker pool slots in behind the same contract later. |
| [`migrate`](migrate/) | One-shot Bun migration runner (`init` / `up` / `down` / `status`). |
| [`admin`](admin/) | Operator tool: `user set <username>` gives a platform user the password from standard input and, with `--role <product>=<role>`, a role in a product, creating the user when absent — the first administrator, or a locked-out one. |
| [`log-siem-transmitter`](log-siem-transmitter/) | Bridges `au.logs` to a SIEM sink. |
| [`log-dev-projector`](log-dev-projector/) | Dev-only in-memory log buffer with an HTTP view. |

Per-binary env vars, SLO targets, and scaling notes live in the
binary's own README.

## Build

```bash
make build      # produces bin/<name> per row above
make run-all    # foreground multiplex — Ctrl+C kills the whole group
```
