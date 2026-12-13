# SMART Storage Health Management (internal/component/storage)

Owns Ze's YANG-modeled SMART disk health manager: Linux sysfs block-device discovery, periodic SMART health polling, three-tier temperature alerting, self-test scheduling, `show storage smart` RPC handling, doctor checks, and YANG configuration schema. Does not own low-level ATA/NVMe ioctl probing (`internal/core/smart`), host inventory detection (`internal/component/host`), or configuration tree persistence (`internal/component/config/storage`).

## Primary design document (read first)

- `docs/architecture/storage/smart-health.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and component contracts |
| `ai/doors/hub-engine.md` | Hub-managed service lifecycle, reload wiring, and host support components |
| `docs/architecture/storage/README.md` | Storage health architecture directory index |
| `docs/architecture/host/smart.md` | Host inventory SMART view sharing `internal/core/smart` |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check registration, report-bus deduplication, and diagnostic codes |
| `ai/rules/platform-linux.md` | Linux-only sysfs/ioctl registration and non-Linux stubs |
| `ai/rules/goroutine-lifecycle.md` | Poll-loop goroutine ownership and clean shutdown |

## Packages here

- `.` (`internal/component/storage`) -- SMART health manager, configuration parser, Linux sysfs device discovery and non-Linux stub, `show storage smart` handler, and doctor checks
- `yang` -- Embedded and registered storage SMART configuration YANG module
