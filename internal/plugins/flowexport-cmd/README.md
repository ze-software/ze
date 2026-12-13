# Flow Export Command Schema Plugin (`internal/plugins/flowexport-cmd`)

Owns the embedded YANG command schema (`ze-flowexport-cmd.yang`) declaring the `show flow export` and `show flow recent` CLI/RPC command tree so removing the flow-export plugin removes its command nodes together with its handlers. Does not own the runtime RPC handlers or flow exporter implementation (`internal/plugins/flowexport/`).

## Primary design document (read first)

- `docs/architecture/flowexport/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and command-schema contracts |
| `ai/doors/system-plugins.md` | Command-only `*-cmd` plugin structure and self-containment gates |
| `docs/architecture/command-ownership.md` | Self-containment rule separating command YANG from central `show` schemas |
| `docs/architecture/api/commands.md` | YANG `ze:command` wire dispatch keys and pipe filters |
| `docs/architecture/flowexport/flow-export-0-umbrella.md` | Flow export architecture and `show flow` operational data |
| `docs/guide/flow-export.md` | Operator `show flow export` and `show flow recent` command behavior |
| `ai/rules/cli.md` | Command tree naming, help descriptions, and pipe filter rules |

## Packages here

- `yang` -- Embeds and registers the compiled `ze-flowexport-cmd` YANG command schema (`show flow export`, `show flow recent`).
