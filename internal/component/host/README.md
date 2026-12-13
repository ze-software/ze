# Host Hardware and Platform (`internal/component/host`)

Owns read-only host hardware and runtime platform detection from sysfs, procfs, DMI, netlink, and ethtool (CPU, memory, PCI/NIC inventory, sensors, SMART status, platform classification, FD limits), cached inventory diffing, fleet inventory export, host tuning primitives, and the host trend monitor (`trend`). Does not own the host plugin lifecycle or CLI/RPC command providers (`internal/plugins/host/`, `internal/plugins/host-cmd/`) or low-level SMART device probing (`internal/core/smart/`).

## Primary design document (read first)

- `docs/architecture/host/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and component-boundary contracts |
| `ai/doors/hub-engine.md` | Covering coarse door for host support components and daemon wiring |
| `docs/architecture/host/inventory.md` | Detection library, units, sysfs/procfs readers, and non-Linux stub conventions |
| `docs/architecture/host/observability.md` | Cached inventory, hardware-change diffs, Prometheus gauges, and the trend monitor |
| `docs/architecture/host/smart.md` | Disk health integration and `smartctl` boundaries |
| `docs/architecture/host/tuning.md` | CPU governor, IRQ affinity, and ethtool ring tuning rules |
| `docs/architecture/fleet-config.md` | Fleet hardware inventory payload contract (`fleet_inventory.go`) |
| `ai/rules/platform-linux.md` | Linux-only probes and `!linux` build-tag stub rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Stateless hardware and runtime platform `Detector`, Linux/non-Linux probes (CPU, memory, DMI, PCI, NIC/ethtool, sensors, platform, FD limits), cached diffing, fleet inventory export, and tuning helpers |
| `trend` | Background host trend monitor tracking kernel memory and resource trends and emitting warnings |
