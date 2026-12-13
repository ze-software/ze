# Tech-Support Archive Generator (internal/component/support)

Owns Ze's tech-support diagnostic archive generator: static and live-runtime collector module registry (`internal/core/supportreg`), Linux host/sysctl/disk collectors with non-Linux stubs, configuration secret sanitization, and bounded `.tar.gz` bundle assembly. Does not own daemon-specific live collectors registered by the plugin server (`internal/component/plugin/server/support_modules.go`) or the `request support archive` CLI plugin (`internal/plugins/support`).

## Primary design document (read first)

- `docs/architecture/diagnostics/production-diagnostics.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and component contracts |
| `ai/doors/hub-engine.md` | Daemon diagnostics and host support component boundaries |
| `docs/architecture/doctor-and-health-checks.md` | Doctor and health-check integration in support bundles |
| `docs/architecture/diagnostics/event-history-rings.md` | Bounded event-history ring snapshots collected for live bundles |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Secret redaction and credential masking guarantees |
| `ai/rules/platform-linux.md` | Linux-only host/sysctl collectors and non-Linux stub conventions |

## Packages here

- `.` (`internal/component/support`) -- Archive builder, module registry and registrations, core live runtime collectors, Linux/Unix host/disk/sysctl collectors and stubs, and config secret sanitizer
