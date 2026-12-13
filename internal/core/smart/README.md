# Core SMART Disk Health Library (`internal/core/smart`)

Reads disk SMART health attributes, temperatures, and self-test state via direct Linux ATA (`HDIO_DRIVE_CMD`) and NVMe admin passthrough ioctls with no external `smartctl` dependency, shared by the storage manager and host inventory detector. Does not own YANG configuration, polling schedules, alerting, or CLI RPCs (`internal/component/storage/` and `internal/component/host/`).

## Primary design document (read first)

`docs/architecture/storage/smart-health.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/host/smart.md` | Host inventory consumer delegating per-device detection to `core/smart.Detect` |
| `docs/architecture/storage/README.md` | Storage architecture document index |
| `ai/rules/platform-linux.md` | Linux-only ioctl implementation rules and non-Linux stub conventions |

## Packages here

- `internal/core/smart` — Root package implementing SMART data types and NVMe buffer parsing (`smart.go`), Linux ATA/NVMe ioctl passthrough (`smart_linux.go`), and non-Linux stubs (`smart_other.go`).
