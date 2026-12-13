# Granular Debug CLI and Profiles (internal/plugins/debug)

Owns Ze's granular runtime debug CLI and profile plugin: persistent named debug profile management stored in `debug.zefs` (`set`/`delete`/`show`/`clear debug`, `.`), daemon-side `show debug` live-state RPC handler (`cmd`), and the `ze-debug-cmd` YANG command schema (`yang`). Does not own the shared debug YANG flag/scope registry (`internal/component/debug/yang`) or the structured log filter handler (`internal/core/slogutil`).

## Primary design document (read first)

- `docs/architecture/diagnostics/debug-filtering.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and single-command-registry contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement and command-ownership boundaries |
| `ai/doors/commands-cli.md` | Local-data command routing, verb-first grammar, and CLI conventions |
| `docs/architecture/api/commands.md` | Local-data command contract, pipe filters, and answer shapes |
| `docs/architecture/zefs-format.md` | `zefs` container format used to persist `debug.zefs` profiles |
| `docs/guide/debugging-tools.md` | Operator-facing granular debug profiles and live inspection commands |
| `ai/patterns/debug-registration.md` | How subsystems register debug YANG modules, flags, and scopes |
| `ai/rules/cli.md` | CLI grammar, error formatting, and output conventions |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Verb-first `debug` CLI handlers, named profile persistence in `debug.zefs`, and structured profile display |
| `cmd` | Daemon-side `show debug` RPC handlers reporting live runtime debug logging state |
| `yang` | Embeds and registers the `ze-debug-cmd` YANG command schema module |
