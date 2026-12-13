# Crash Report Inspection (internal/plugins/crashes)

Owns Ze's crash report inspection plugin: offline fallback viewer, report selection (`| latest`, `| limit name`), crash capture readiness and doctor checks (`.`), daemon-side `show crashes` RPC handler (`cmd`), and the `ze-crashes-cmd` YANG command schema (`yang`). Does not own runtime stderr relay, `debug.SetCrashOutput` arming, or crash file persistence (`internal/core/crashlog`).

## Primary design document (read first)

- `docs/architecture/diagnostics/crash-capture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, command-surface, and process-boundary contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement and command-ownership boundaries |
| `docs/architecture/diagnostics/README.md` | Index of diagnostics and crash-capture architecture docs |
| `docs/architecture/api/commands.md` | Pipe operations (`| latest`, `| limit`), default selectors, and answer shapes |
| `docs/architecture/command-ownership.md` | Plugin self-containment rules for `show crashes` command and YANG ownership |
| `docs/architecture/doctor-and-health-checks.md` | Crash capture doctor check and diagnostic code registration |
| `docs/guide/command-reference.md` | Operator-facing `show crashes` command usage |
| `ai/rules/plugins.md` | Plugin self-containment obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Offline crash file viewer, stored report selection (`| latest`, `| limit name`), readiness checks, and doctor checks |
| `cmd` | Daemon-side `show crashes` RPC handler, display columns, pipe filters, and default selector registration |
| `yang` | Embeds and registers the `ze-crashes-cmd` YANG command schema module |
