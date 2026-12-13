# Doctor and Health Checks (internal/component/doctor)

Owns Ze's unified readiness and health-check runner (`ze doctor` and `show doctor`): phase-ordered execution over `internal/core/diagnostic` registered checks, daemon-first local routing with borrowed-store inspection, core host/storage/listener/capability/audit/env/config-claim/recent-event checks, diagnostic code registrations, the `show doctor` RPC handler, and the doctor command YANG schema. Does not own domain-specific health checks for other components or plugins, which register themselves into `internal/core/diagnostic` from their own packages.

## Primary design document (read first)

- `docs/architecture/doctor-and-health-checks.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Registration-based readiness checks (proximity rule) and local vs daemon command routing |
| `ai/doors/hub-engine.md` | Covering coarse door for daemon startup wiring and diagnostic components |
| `docs/architecture/api/commands.md` | Local-data command routing and answer shapes for `ze doctor` and `show doctor` |
| `docs/architecture/config/yang-config-design.md` | Config parsing and writable-claim validation checked by doctor |
| `docs/architecture/config/environment.md` | Environment variable keys validated by `checks_env_values.go` |
| `docs/architecture/diagnostics/production-diagnostics.md` | Recent event rings and operational diagnostics surfaced in doctor |
| `docs/architecture/storage-backends.md` | Live store locking and pending recovery staging inspected by doctor |
| `docs/guide/health-checks.md` | Operator-facing `ze doctor` checks, severity levels, and remediation commands |
| `ai/rules/user-facing-errors.md` | Plain-language problem, reason, and exact fix command required on every doctor finding |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Doctor check runner, phase dispatcher, local-to-daemon route, text/JSON answer rendering, core host/storage/listener/capability/config-claim/audit/event checks, and diagnostic code registrations |
| `cmd` | Daemon-side `show doctor` RPC handler invoking the shared doctor producer |
| `yang` | Compiled YANG command schema (`ze-doctor-cmd.yang`) for `show doctor` |
