# gNMI Command Schema Plugin (`internal/plugins/gnmi-cmd`)

Owns the embedded YANG command schema (`ze-gnmi-cmd.yang`) augmenting `show` with `show gnmi` (`ze-gnmi:show-gnmi`) so removing the gNMI feature removes its command node cleanly. Does not own the gNMI gRPC server or its `show gnmi` runtime handler (`internal/component/gnmi/`).

## Primary design document (read first)

- `docs/architecture/api/architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, compile-tag, and command-schema contracts |
| `ai/doors/api-surfaces.md` | External API contracts and `ze_gnmi` feature-gate boundaries |
| `ai/doors/system-plugins.md` | Command-only `*-cmd` plugin rules and self-containment gates |
| `docs/architecture/command-ownership.md` | Keeping command YANG owned beside its feature rather than central `show` |
| `docs/architecture/api/commands.md` | YANG `ze:command` wire dispatch keys and command registration |
| `docs/architecture/plugin/feature-gates.md` | `ze_gnmi` compile-out boundaries |
| `docs/guide/gnmi.md` | Operator-facing `show gnmi` and gNMI server configuration |

## Packages here

- `yang` -- Embeds and registers the compiled `ze-gnmi-cmd` YANG command schema (`show gnmi`).
