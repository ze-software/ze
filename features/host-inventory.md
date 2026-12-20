# Host Inventory

## Meta

| Field | Value |
|-------|-------|
| Name | Host Inventory |
| Kind | daemon |
| Subsystem | daemon |
| Scope | complete |
| Level | experimental |
| Components | internal/component/host, internal/plugins/host-cmd, internal/plugins/host |
| Real-path tests | test/parse/cli-host-all-show.ci, test/parse/cli-host-cpu-show.ci, test/parse/cli-host-nic-show.ci, test/parse/cli-host-dmi-show.ci, test/parse/cli-host-memory-show.ci, test/parse/cli-host-thermal-show.ci, test/parse/cli-host-storage-show.ci, test/parse/cli-host-kernel-show.ci, test/parse/cli-host-platform-show.ci, test/parse/cli-host-bogus-show.ci |
| Docs | docs/guide/command-reference.md |
| Doc review | 2026-12-20: Added `persistent` object on `show host \| storage`, `request system storage grow`, and the `storage-grown` doctor check (`doctor-storage-not-grown`). Previously reviewed 2026-11-29. |
| Defect review | 2026-10-07: no open spec or journal row found naming host inventory |

## Description

Structured hardware inventory for ISP fleet monitoring: CPU (vendor, topology, hybrid P/E layout, scaling driver, frequencies, throttle counts), physical NICs (driver, PCI IDs, link speed, queue counts, firmware, rings), DMI board identity, memory with ECC counters, hwmon thermal sensors + per-CPU throttle, block devices with NVMe firmware (plus the `persistent` object on appliances when `/perm` is mounted or unreadable: `device`, `disk-bytes`, `partition-bytes`, `filesystem-bytes`, `growth`, `growth-error`, and `project-quota`), kernel release/cmdline/microcode/arch flags. Read-only sysfs/procfs, no daemon required. Single `show host \| cpu`/`nics`/... command served by the daemon when reachable, falling back to the same in-process detection when no daemon is running; JSON by default for pipeline consumption. The host command plugin also registers `request system storage grow` (online GPT and ext4 resize on an appliance) and the `storage-grown` pre-config doctor check (`doctor-storage-not-grown`). The daemon's host trend monitor reads kernel memory through the same detection library and is a feature of its own, `show host trend` (features/host-resource-trends.md); it is not an inventory section, so `show host \| recursive` does not include it. <!-- source: internal/component/host/inventory.go -- Inventory struct, PersistentStorage, PersistentGrowth, Detector, DetectCPU/NICs/DMI/Memory/Thermal/Storage/Kernel/Host --> <!-- source: internal/component/host/storage_linux.go -- DetectStorage, DetectPersistentStorage, ResolvePersistentMount --> <!-- source: internal/plugins/host-cmd/cmd/show_host.go -- online `show host` RPC and its section aliases --> <!-- source: internal/plugins/host-cmd/cmd/storage_grow_linux.go -- handleStorageGrow --> <!-- source: internal/plugins/host-cmd/cmd/storage_grown_doctor.go -- checkStorageGrown, storageGrownDoctorCheck --> <!-- source: internal/plugins/host/register.go -- offline fallback via command.MustRegisterOfflineFallback -->
