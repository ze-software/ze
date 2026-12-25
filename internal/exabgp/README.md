# ExaBGP Bridge & Migration (`internal/exabgp`)

Runtime ExaBGP process-API protocol translation (`ze exabgp plugin`) and ExaBGP configuration and environment migration into Ze YANG configuration (`ze exabgp migrate`). The system plugin entry point that registers `ze exabgp` commands lives in `internal/plugins/exabgp/`, and ExaBGP compatibility test fixtures live under `test/exabgp-compat/`. ExaBGP logging compatibility (`[exabgp.log]` env migration and log-topic mapping) is intentionally dropped while `exabgp.api.ack` and `exabgp.api.version` remain preserved.

## Primary design document (read first)

`docs/architecture/exabgp-bridge.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | External ExaBGP script contract, process boundary, and registration rules |
| `docs/architecture/exabgp-bridge.md` | Wrapper startup, text/JSON command translation, and ExaBGP 4.2/5.0/6.0 compatibility |
| `docs/architecture/api/commands.md` | Text command grammar and shared command dispatch |
| `docs/architecture/api/process-protocol.md` | External plugin RPC framing, five-stage startup, and JSON event envelopes |
| `docs/architecture/plugin/plugin-system.md` | External plugin lifecycle and cross-boundary value rules |
| `docs/architecture/config/yang-config-design.md` | YANG config tree emitted by ExaBGP migration |
| `ai/rules/config.md` | Configuration syntax, YANG schema, and environment-variable rules |
| `ai/rules/go-standards.md` | Ze Go conventions and external-process handling |

## Packages here

No root Go package; all packages live in subdirectories:

- `bridge` — Runtime ExaBGP process-API translation, command acknowledgements, event encoding, and startup protocol.
- `migration` — Converts ExaBGP configuration files, environment files, and process stanzas into Ze configuration.
- `migration/yang` — Generated YANG model glue (`exabgp` schema) used by ExaBGP config parsing and migration.

`bridge` and `migration` are gated `ze_exabgp` in `feature-gates.txt`, and
`ze_exabgp requires ze_bgp`: both import BGP packages (`bgp/textparse`,
`bgp/nlriconfig`) untagged, which `./le arch tier check` accepts because they
belong to a feature that is only ever linked beside `ze_bgp`
(`docs/architecture/plugin/feature-gates.md`, "Dependent gates and dependent
files").
