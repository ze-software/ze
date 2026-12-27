# Host hardware inventory

`internal/component/host` reads the hardware a Ze box runs on and returns one
structured inventory: CPU topology, NICs and their drivers, DMI board identity,
memory, storage, thermal sensors, and kernel posture. It reads sysfs and procfs
and never writes to them.

<!-- source: internal/component/host/inventory.go -- Inventory, Detector, Detect -->
<!-- source: internal/component/host/doc.go -- package scope and consumers -->
<!-- source: internal/plugins/host/host.go -- offline `ze host show` -->
<!-- source: internal/plugins/host/kernel_audit.go -- offline `show system kernel` fallback -->
<!-- source: internal/plugins/host-cmd/cmd/show_host.go -- online show handlers -->
<!-- source: internal/plugins/host-cmd/cmd/show_system_kernel.go -- online `show system kernel` handler and metadata -->
<!-- source: internal/plugins/host-cmd/yang -- host-cmd YANG command schemas -->

## Decisions

- **A component, not a plugin.** Hardware detection is infrastructure that
  plugins and handlers consume, not domain policy.
- **Linux only, with a stub elsewhere.** Every source is sysfs or procfs. A
  cross-platform data shim would be maintenance with no reader. The stubs return
  `ErrUnsupported`, and `Detect` treats that as "section not available" rather
  than an error, so the rest of Ze builds and runs on macOS.
- **Standard library only.** `prometheus/procfs` is vendored indirectly and is
  tempting. A dozen small file reads are about 50 lines each and clearer than a
  third-party parser.
- **A test-injectable filesystem root** on the `Detector` struct, not a
  package-level global. Tests point a detector at a fixture tree and drive every
  section reader against it. Production uses the zero value, which is safe for
  concurrent use.
- **Typed enums, not strings**, for CPU vendor, core role, scaling driver, and
  NIC transport. JSON emits the string form; Go compares constants.
- **A virtual NIC is detected structurally**, by the absence of
  `/sys/class/net/<name>/device/`, not by a driver-name allowlist. New virtual
  drivers are filtered without the list rotting.
- **JSON by default on the offline command, `--text` opt in.** The first reader
  is a pipe into `jq` or a metrics shim.
- **`show system cpu` and `show system memory` are enriched, not replaced.** The
  Go-runtime fields stay and a nested `hardware` object is added.

## Units, and the mistakes they cause

- `/proc/meminfo` values are in kB. The library converts to bytes at parse time,
  so every public field name can end in `-bytes`. Skipping that conversion
  reports 8 GB of memory as "8053028 bytes".
- One reader, `scanMeminfo`, parses `/proc/meminfo` for every caller. The
  memory section maps its keys into `MemoryInfo`; `DetectKernelMemory` maps
  `MemTotal`, `MemAvailable` and `SUnreclaim` into `KernelMemory` for the
  kernel-memory trend rule, so `show host | memory` keeps its answer. A missing
  line is an error naming the file, never a zero counter.
- Temperatures stay in millicelsius, the kernel hwmon convention. The field
  names carry an explicit `-mc` suffix. A reading of 0 is a reading: a channel
  is present because its file parsed, never because its value is non-zero, and
  one that cannot be read is named in the thermal section's `errors` instead.
- `cpu_capacity` values are not standard across kernel versions. The classifier
  compares against the maximum seen (maximum is a performance core, anything
  lower is efficiency) rather than hardcoding the values one generation
  publishes.

<!-- source: internal/component/host/memory_linux.go -- meminfo parsing and unit conversion -->
<!-- source: internal/component/host/thermal_linux.go -- hwmon sensor reads -->
<!-- source: internal/component/host/cpu_linux.go -- topology, NUMA/SMT detection, and core-role classification -->
<!-- source: internal/component/host/nic_linux.go -- NIC enumeration, PCI NUMA lookup, and the virtual-interface filter -->
<!-- source: internal/component/host/nic_other.go -- non-Linux NIC and PCI NUMA stubs -->
<!-- source: internal/component/host/ethtool_linux.go -- SIOCETHTOOL wrapper and ETHTOOL_GCHANNELS bounds -->
<!-- source: internal/component/host/ethtool_other.go -- non-Linux ETHTOOL_GCHANNELS stub -->
<!-- source: internal/component/host/storage_linux.go -- block device enumeration -->
<!-- source: internal/component/host/dmi_linux.go -- board identity -->
<!-- source: internal/component/host/kernel_linux.go -- kernel posture -->
<!-- source: internal/component/host/fsroot_linux.go -- the injectable filesystem root -->

## NUMA and SMT topology

`DetectCPU` and `DetectNICs` record NUMA topology only on multi-node hosts
(`len(/sys/devices/system/node/online) > 1`). On single-node hosts or when
node sysfs is absent, `CPUInfo.NUMANodes`, `CoreInfo.NUMANode`, and
`NICInfo.NUMANode` stay `nil` (`omitempty`) so single-socket deployments see no
spurious NUMA fields.

- **NUMA nodes:** `fillNUMATopology` reads `sys/devices/system/node/online` and
  each `node<N>/cpulist` under `Detector.Root` (supporting range/list syntax
  such as `0-3,8-11`), sorting `CPUInfo.NUMANodes` by node ID and setting
  `CoreInfo.NUMANode` per CPU. `detectNICs` reads
  `sys/class/net/<if>/device/numa_node` into `NICInfo.NUMANode` on multi-node
  hosts (`nil` when `-1`, absent, or single-node).
- **PCI NUMA helper:** `PCIDeviceNUMANode(root, pciAddr)` validates `pciAddr`
  against `0000:bb:dd.f` or `bb:dd.f` before joining
  `<root>/sys/bus/pci/devices/<pciAddr>/numa_node`, returning `(node, true)`
  for `node >= 0` and `(-1, false)` otherwise (and `(-1, false)` on `!linux`).
- **SMT siblings:** `CoreInfo.SMTSiblings` records sorted sibling CPU IDs
  excluding self (`nil` when 1 thread per core). It reads
  `topology/core_cpus_list`, falls back to `topology/thread_siblings_list`, and
  falls back to matching `(physical id, core id)` in `/proc/cpuinfo` only when
  both sysfs files are absent and `/proc/cpuinfo` explicitly declares both IDs.

<!-- source: internal/component/host/cpu_linux.go -- fillNUMATopology, readSMTSiblingsSysfs, fillSMTSiblingsFromCPUInfo -->
<!-- source: internal/component/host/nic_linux.go -- detectNICs, PCIDeviceNUMANode -->
<!-- source: internal/component/host/nic_other.go -- PCIDeviceNUMANode -->

## NIC channel bounds (`ETHTOOL_GCHANNELS`)

`DetectNICChannelBounds(ifname)` queries the kernel `ETHTOOL_GCHANNELS` ioctl
(`0x3c`) for a kernel-bound network interface and returns `NICChannelBounds`
(`MaxRx`, `MaxTx`):

- **Name bounds and errno propagation:** `ethtoolIoctlErrno` rejects empty names
  (`EINVAL`) and names at or above `unix.IFNAMSIZ` (`ENAMETOOLONG`) before
  issuing `SIOCETHTOOL`, and returns the raw `syscall.Errno` on failure so
  callers keep `EOPNOTSUPP`, `ENODEV`, and `EPERM`.
- **Per-direction maxima:** `channelBoundsFromRaw` computes
  `MaxRx = max(maxRx, maxCombined)` and `MaxTx = max(maxTx, maxCombined)`.
  It never sums `maxRx + maxCombined`, because multi-queue drivers populate
  either `max_combined` alone (`virtio_net`, `ixgbe`, `i40e`, `mlx5_core`) or
  both fields (`ice`). When both computed maxima are zero, `DetectNICChannelBounds`
  treats the interface as unreadable and returns an error.
- **Non-Linux stub:** On `!linux`, `DetectNICChannelBounds` returns `ErrUnsupported`.

<!-- source: internal/component/host/ethtool_linux.go -- DetectNICChannelBounds, channelBoundsFromRaw, ethtoolIoctlErrno -->
<!-- source: internal/component/host/ethtool_other.go -- DetectNICChannelBounds -->
<!-- test: internal/component/host/ethtool_linux_test.go TestDetectNICChannelBounds -->

## Persistent storage

An appliance mounts its persistent partition on `/perm`. `DetectPersistentStorage`
answers its state for the `storage-grown` doctor check
(`docs/architecture/doctor-and-health-checks.md`, "Persistent storage smaller
than its disk"). It has three answers, and a caller keeps them apart:

- `ErrNoPersistentStorage` when nothing is mounted on the mount point. That is
  an answer about the system. Off Linux it is the only answer, because an
  appliance runs Linux.
- Any other error when the state could not be read. It is never read as
  storage that is absent or grown.
- The device and its disk, partition and filesystem sizes, with
  `PersistentGrowth` (`grown`, `not-grown`, or `unknown` with `GrowthError`) and
  `ProjectQuota` (`project-quota` from `projquota.Probe`). `DetectStorage`
  attaches this object as `persistent`, omits it on `ErrNoPersistentStorage`,
  and reports any other error with `growth` `unknown` and `growth-error`.

`ResolvePersistentMount` resolves `/perm` from `/proc/self/mountinfo` to its
canonical partition node, parent whole disk, partition number, and sysfs sizes.
`request system storage grow`, the host command that grows the storage, checks
the appliance platform, calls `ResolvePersistentMount`, extends the GPT table
(`gptdisk.Grow`), tells the kernel the new size (`gptdisk.ResizeInKernel`,
seeded with the kernel's current `PartBytes`), and grows the mounted ext4
filesystem (`ext4fs.Resize`).

<!-- source: internal/component/host/storage_linux.go -- DetectStorage, DetectPersistentStorage, ResolvePersistentMount -->
<!-- source: internal/component/host/storage_other.go -- DetectPersistentStorage -->
<!-- source: internal/component/host/inventory.go -- PersistentStorage, PersistentGrowth, PersistentMount, ErrNoPersistentStorage -->
<!-- source: internal/core/projquota/quota.go -- State.String -->
<!-- source: internal/plugins/host-cmd/cmd/storage_grow_linux.go -- handleStorageGrow -->

## Kernel audit and build provenance

`show system kernel` separates live running-kernel facts (`runtime`) from
root-slot build provenance (`provenance`) and running-versus-installed checks
(`verification`), with every missing or unreadable source recorded explicitly in
`unavailable`.

- **Bounded read-only procfs and sysfs inspection.** `Detector.DetectKernelAudit` (via
  `detectKernelAuditFromRoot`) reads `/proc/sys/kernel/osrelease`,
  `/proc/version`, `/proc/cmdline` (through `redact.KernelCmdline`),
  `/proc/sys/kernel/tainted`, and `/proc/cpuinfo`. It parses `/sys/kernel/notes`
  (64 KiB cap) in pure Go for `NT_GNU_BUILD_ID` and hashes decompressed
  `/proc/config.gz` (4 MiB cap) with SHA-256. It discovers every file under
  `/sys/devices/system/cpu/vulnerabilities/*` dynamically without a hardcoded
  allowlist.
- **Root-slot build manifest.** `readKernelManifest` reads
  `/etc/ze/kernel-manifest.json` with a 1 MiB cap. Missing files report
  `status: absent`, which is normal on `host-managed` Linux systems. Empty,
  oversized, corrupt, unsupported-schema, or incomplete manifests report
  `status: malformed` and `verification.status: mismatch`. Live runtime facts
  stay populated in every case. Explicit security backports come only from the
  manifest and are never inferred from kernel version strings.
- **Discrepancy verification without raw block-device reads.**
  `verifyKernelAudit` compares `release`, `architecture`, `build-id`, and
  `config-sha256` against the manifest, checks `/lib/modules/<release>`, and
  checks mounted `/boot` images when readable. When `/boot` is absent or
  unmounted (as on gokrazy during normal operation), `installed-boot-image`
  reports `unavailable` rather than `match`, and raw block devices are never
  opened.
- **Shared evaluator and non-Linux stub.** `EvaluateShowSystemKernel` serves
  the full `KernelAudit` document, `| status`, `| summary`, and `| get` branch
  projections for the daemon RPC and offline CLI fallback. Non-Linux builds
  compile against `kernel_audit_other.go` and return `ErrUnsupported`.

<!-- source: internal/component/host/kernel_audit.go -- KernelAudit, detectKernelAuditFromRoot, parseELFBuildID, parseProcVersion, normalizeMitigationStatus -->
<!-- source: internal/component/host/kernel_audit_verify.go -- readKernelManifest, verifyKernelAudit, bootImageProbe -->
<!-- source: internal/component/host/kernel_audit_linux.go -- Detector.DetectKernelAudit -->
<!-- source: internal/component/host/kernel_audit_other.go -- Detector.DetectKernelAudit -->
<!-- source: internal/component/host/show_system_kernel.go -- KernelAuditDetector, ShowSystemKernelRequest, EvaluateShowSystemKernel -->

## Traps

**An ethtool ioctl against a fixture path is meaningless.** The ioctl targets
the running kernel's netdev namespace, not the testdata tree. NIC detection
takes a parameter that skips ethtool when a fixture drives it. `x/sys/unix` has
the drvinfo struct but no helper that fires `SIOCETHTOOL` with the right ifreq
layout, so the raw wrapper is about 40 lines here.

<!-- source: internal/component/host/ethtool_linux.go -- the raw SIOCETHTOOL wrapper -->

**The structural virtual-NIC filter has a known blind spot.** A physical
interface with no device link, some PCI-passthrough and container-runtime cases,
is filtered as virtual. None were observed on the target hardware.

**A permission denial does not abort a section.** It lands in the inventory's
error list, so a reader with read-only `/sys` and `/proc` still gets everything
else.

## Related

- `smart.md` for disk health on top of the storage section
- `observability.md` for caching, metrics, and hardware-change events
- `tuning.md` for the write side
