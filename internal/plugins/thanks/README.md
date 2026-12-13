# Third-Party Credits Command Plugin (`internal/plugins/thanks`)

Owns the `ze thanks` and `ze thanks licence` offline local-data commands, their daemon-served equivalents (`show thanks list` and `show thanks licence`), and the `ze-thanks-cmd` YANG command schema. Does not own the generated third-party dependency inventory or licence texts (`internal/core/credits/`, `website/data/dependencies.json`).

## Primary design document (read first)

- `docs/architecture/third-party-credits.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single command registry, local-data commands with `DaemonPath`, and registration contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries and command ownership rules |
| `docs/architecture/api/commands.md` | Local-data command registration, `DaemonPath` dual serving, and text/bytes answers |
| `docs/architecture/command-ownership.md` | Command self-containment and removal-test requirements |
| `ai/patterns/cli-command.md` | Registration pattern for offline root and daemon-served local-data commands |
| `ai/rules/cli.md` | Column order, `\| limit name` narrowing, and operator-facing output contracts |

## Packages here

- `.` -- Registers `thanks` / `thanks licence` (and daemon paths `show thanks list` / `show thanks licence`) and renders third-party works and licence texts from `internal/core/credits`.
- `yang` -- Embeds and registers the compiled `ze-thanks-cmd` YANG command schema module.
