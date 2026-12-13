# Tech-Support Archive Command Plugin (`internal/plugins/support`)

Owns the `request support archive` command registration (local-data command plus daemon-served artifact handler, CLI flag declarations, and `ze-support-cmd` YANG command schema). Does not own the archive builder, secret sanitizer, or collector modules (`internal/component/support/`, `internal/core/supportreg/`).

## Primary design document (read first)

- `docs/architecture/diagnostics/production-diagnostics.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single command registry, local-data daemon serving, and registration contracts |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership boundaries, and command-contract gates |
| `docs/architecture/api/commands.md` | Local-data commands, `registry.Artifact` metadata, and flag declarations |
| `docs/architecture/command-ownership.md` | Command self-containment and removal-test requirements |
| `internal/component/support/README.md` | Companion component implementing `Answer`, `Render`, collectors, and sanitization |
| `ai/patterns/cli-command.md` | Registration pattern for local-data commands and YANG command schemas |
| `ai/rules/cli.md` | Flag declarations (`RegisterCommandFlags`) and operator-facing output rules |

## Packages here

- `.` -- Registers `request support archive` and its CLI flags, delegating collection and rendering to `internal/component/support`.
- `yang` -- Embeds and registers the compiled `ze-support-cmd` YANG command schema module.
