# Diagnostic Explain Plugin (`internal/plugins/explain`)

Owns the offline local-data command `show diagnostic <code>` (with its text renderer, column order, and command YANG schema) that explains registered Ze diagnostic codes with their severity, summary, likely cause, fix, and examples. Does not own the diagnostic code catalog or doctor check runners (`internal/core/diagnostic/`, `internal/component/doctor/`).

## Primary design document (read first)

- `docs/architecture/doctor-and-health-checks.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and local-data command contracts |
| `ai/doors/commands-cli.md` | Offline command registration, answer shapes, and pipe rendering |
| `docs/architecture/api/commands.md` | Local-data commands (`MustRegisterLocalData`), shapes, and text renderers |
| `docs/architecture/cli/output-and-pipes.md` | Structured envelope output and pipe filters (`| json`, `| table`) |
| `docs/features/ai-first.md` | Structured diagnostic code explanations for operators and AI agents |
| `ai/rules/cli.md` | CLI command output, shape, and error contracts |
| `ai/rules/user-facing-errors.md` | Plain-English diagnostic text and exact fix guidance |

## Packages here

- `.` -- `show diagnostic` local-data handler, structured answer envelope, text renderer, and registration (`main.go`, `register.go`).
- `yang` -- Embedded compiled YANG command schema (`ze-explain-cmd.yang`) for `show diagnostic`.
