# VPP Host-Side Tuning

ze generates VPP's `startup.conf` for cores, buffers and page size. The host
side is tuned here: the hugepage reservation at boot, the CPU isolation the
dataplane workers are pinned inside, and idle-worker behavior, each with a
`ze doctor` readiness check.

<!-- source: internal/component/vpp/register_linux.go -- Linux-only VPP registrations -->
<!-- source: internal/component/vpp/register_doctor_codes.go -- doctorDiagnosticCodes -->
<!-- source: internal/component/vpp/doctor_linux.go -- boot-time hugepage reservation check -->
<!-- source: internal/component/vpp/cpuset.go -- host CPU inventory and worker core placement -->
<!-- source: internal/component/vpp/doctor_cpu_linux.go -- CPU isolation check -->
<!-- source: internal/component/vpp/doctor_numa_linux.go -- NUMA alignment check -->
<!-- source: internal/component/vpp/doctor_smt_linux.go -- SMT sibling isolation check -->
<!-- source: internal/component/vpp/queue_check.go -- verifyVPPDPDKQueues, measuringProcessLabel -->
<!-- source: internal/component/vpp/queue_check_linux.go -- nativeProbeDPDKQueueBounds -->
<!-- source: internal/component/vpp/queue_check_other.go -- non-Linux DPDK queue probe stub -->
<!-- source: internal/component/vpp/queue_check_force_zetest.go -- zetest-only ze.test.vpp.dpdk-queues.force -->
<!-- source: internal/component/vpp/queue_check_force_prod.go -- shipped builds trust no forced queue maxima -->
<!-- source: internal/component/vpp/doctor_queue_linux.go -- vppDPDKQueuesDoctorCheck, checkVPPDPDKQueues -->
<!-- source: internal/component/vpp/startupconf.go -- nlRxBufferSize, NLRxBufferSize -->
<!-- source: internal/component/vpp/sysctl_floor.go -- verifyVPPSysctlFloors -->
<!-- source: internal/component/vpp/register.go -- vppSends, init -->
<!-- source: internal/component/vpp/vpp.go -- VPPManager.ensureNUMABalancingClaim, VPPManager.ensureSysctlFloor, VPPManager.releaseVPPSysctlClaims, VPPManager.releaseVPPSysctlDefaults, clampDPDKQueuesForStartup -->
<!-- source: internal/core/cpulist/cpulist.go -- the CPU list grammar, declared once -->
<!-- source: internal/appliance/kernelargs.go -- derived gokrazy instance config and kernel arguments -->

## YANG groups by operator concern, not by file section

`poll-sleep-usec` is a VPP `unix` section directive, not a `cpu` one. The leaf
still lives under `vpp/cpu`, because ze groups configuration by what the
operator is thinking about, and the emitter writes it into the `unix { }`
block. The `memory` container already works this way: it feeds the buffers,
memory and statseg sections.

An explicit `0` is emitted. An absent leaf produces byte-identical output to
before the leaf existed.

## Hugepages are an image fact, not a runtime leaf

Hugepage reservation is `image.hugepages` in the appliance `config.json`, not
YANG. It is consumed on the build host at image-assembly time, before any
target YANG config exists. Optional `image.memory-bytes` bounds the reservation
at 50% and also sizes the QEMU `-m` value for `ze appliance run`.

Explicit `vpp.memory.hugepage-size default` requests native base pages for
buffers and statistics instead of a hugepage reservation. The doctor recognizes
that exact mode; an unknown page mode is an error, and explicit `2M` and `1G`
retain their reservation checks. Neither a missing reservation nor native
startup failure changes the selected mode.

On multi-node NUMA hosts (`image.hugepages.nodes`, mutually exclusive with
`image.hugepages.size`), `hugepageKernelArgs` emits sorted
`hugepages=<node>:<count>,...` tokens plus `numa_balancing=disable`. When two or
more node directories under `/sys/devices/system/node/node*/hugepages` expose
`nr_hugepages`, `evaluateVPPHugepages` checks each node against VPP's
`buffers-per-numa` demand (`buffers * 2048`), checks per-node cmdline clamping
(`hugepages=<node>:<count>`), and verifies total multi-node demand; single-node
hosts keep the global `/sys/kernel/mm/hugepages` evaluation unchanged.
<!-- source: internal/component/vpp/doctor_linux.go -- evaluateVPPHugepages, readPerNodeHugepages, evaluateMultiNodeHugepages, parseCmdlineHugepagesSpec -->

## CPU isolation is an image fact too

`image.isolated-cpus` sits beside `image.hugepages` in the appliance
`config.json`, for the same reason: it is consumed on the build host at
image-assembly time, before any target YANG config exists. The YANG side
CONSUMES the isolation; the image side REQUESTS it.

## Kernel arguments go through a derived instance config

The checked-in `deploy/appliance/ze/config.json` is never edited. `gok` resolves
`<parent_dir>/<instance>/config.json`, so `materializeDerivedParent` builds a
temporary parent directory, symlinks every sibling entry, and writes a
raw-JSON-patched `config.json`. The patch keeps unknown fields by decoding into
`map[string]json.RawMessage`, and it excludes `builddir` so the rebuild is cold
and isolated. `kernelargs.go` is the shared seam for this feature and for CPU
isolation.

## Worker cores come from the kernel, not from arithmetic

A VPP worker busy-polls. A worker that shares a CPU with the Linux scheduler
therefore competes with every runnable task on that CPU, which is what
`isolcpus` exists to prevent. So `vpp.cpu.workers N` does not mean "the N cores
after `main-core`". It means "N of the cores the kernel isolated", read from
`/sys/devices/system/cpu/isolated`, lowest first, with `main-core` excluded.

An isolated CPU that is not also online is left out. The kernel writes the
isolated set from the boot cmdline and never revises it, while a CPU taken
offline afterwards leaves `/sys/devices/system/cpu/online`, so the two files
disagree on a host that hotplugged one out. Ze holds the cores it derives to
the same online inventory as the cores an operator names, and refuses the
count rather than writing a `corelist-workers` line VPP cannot start on.

On a host that isolated nothing, the list falls back to the contiguous block
after `main-core`, which is the placement ze emitted before it read the isolated
set. That fallback is not silent: the `vpp-cpu-isolation` doctor check reports
it.

`resolveWorkerCores` is the single producer of the list. `GenerateStartupConf`
writes what it returns, and `CPUSettings.validateAgainst` calls the same
function, so a config that validates is a config ze can write a core list for.
Two producers would let a config pass verify and then fail at startup.

## An empty isolated set is not an unreadable one

`CPUInventory` carries `IsolationKnown` beside `Isolated` because "the kernel
isolated no CPU" and "this host could not tell us" are different answers, and
one empty slice cannot hold both. A reader that takes the second for the first
pins workers to CPUs Linux still schedules on and reports a clean state.

The two files split on the same line. An unreadable `online` file is an ERROR
from `hostCPUInventory`: without it ze cannot say whether a requested core
exists, and config validation refuses rather than accepting a placement nothing
checked. An unreadable `isolated` file is not an error, because isolation
governs placement quality rather than validity; it leaves `IsolationKnown`
false, and the doctor check says so in its own words.

## One grammar for isolcpus, sysfs and corelist-workers

`internal/core/cpulist` parses and renders CPU lists such as `0-3,7`. Three
surfaces speak it: the kernel's `isolcpus` argument, the two sysfs files, and
VPP's `corelist-workers`. It sits in `internal/core/` rather than inside the VPP
component because the appliance builder validates `image.isolated-cpus` with it
before writing the kernel argument, and a second copy of the grammar would be a
future disagreement with nothing to arbitrate it.

The appliance emits three arguments, not one. `isolcpus` takes the CPUs out of
the scheduler's domains, `nohz_full` stops the periodic tick on them, and
`rcu_nocbs` moves their RCU callbacks to a housekeeping CPU. `isolcpus` alone
leaves a tick and a callback in the packet path. CPU 0 is refused: Linux places
the boot CPU, most timer work and the default IRQ affinity there.

## NUMA alignment, automatic NUMA balancing, and SMT siblings

On multi-socket hosts (`len(cpu.NUMANodes) > 1`), `vpp-numa-alignment` checks
that every configured DPDK PCI device (`host.PCIDeviceNUMANode`, reading
`/sys/bus/pci/devices/<pci>/numa_node` so bound `vfio-pci` devices stay visible)
shares its NUMA node with all resolved VPP worker cores from
`resolveWorkerCores`, and warns if `/proc/sys/kernel/numa_balancing` is `1`.
Single-node hosts, external VPP (`vpp.external true`), and devices whose
PCI `numa_node` is `-1` or absent remain silent.
<!-- source: internal/component/vpp/doctor_numa_linux.go -- vppNUMAAlignmentDoctorCheck, checkVPPNUMAAlignment -->

When starting managed VPP (`!m.settings.External`), `VPPManager` inspects
`host.Detector{Root: vppHostRoot()}.DetectCPU()` and requests
`kernel.numa_balancing = "0"` through sysctl (`sysctl.SetDefaultNow` / EventBus)
only when `len(cpu.NUMANodes) > 1` and `<root>/proc/sys/kernel/numa_balancing`
exists, releasing VPP's sysctl claims via `ClearSourceDefaultsNow` when VPP
stops or is disabled. Single-node and `CONFIG_NUMA_BALANCING=n` hosts never
touch `kernel.numa_balancing`.
<!-- source: internal/component/vpp/vpp.go -- VPPManager.ensureNUMABalancingClaim, VPPManager.releaseVPPSysctlClaims, VPPManager.releaseVPPSysctlDefaults -->

`vpp-smt-siblings` inspects `CoreInfo.SMTSiblings` for every worker core
returned by `resolveWorkerCores` and warns under `doctor-vpp-smt-siblings` when
any hardware-thread sibling is neither another VPP worker nor isolated in
`/sys/devices/system/cpu/isolated`. Single-thread cores (`len(SMTSiblings) == 0`)
remain silent.
<!-- source: internal/component/vpp/doctor_smt_linux.go -- vppSMTSiblingsDoctorCheck, checkVPPSMTSiblings -->

## Netlink receive buffer (`nl-rx-buffer-size`) and `net.core.rmem_max` floor

VPP's `linux-nl` plugin sets its netlink socket receive buffer to
`nlRxBufferSize` (`67108864` bytes, 64 MiB), declared once in
`internal/component/vpp/startupconf.go` (`NLRxBufferSize()`). That single
constant drives `GenerateStartupConf`, `VPPManager.ensureSysctlFloor`, and
candidate config verification (`verifyVPPSysctlFloors`).
<!-- source: internal/component/vpp/startupconf.go -- nlRxBufferSize, NLRxBufferSize -->
<!-- test: internal/component/vpp/startupconf_test.go TestNLRxBufferSizeSingleDeclaration -->

The `vpp` component declares `Dependencies: ["sysctl"]` and emits
`sysctl:default` and `sysctl:clear-source-defaults` events. Its registered
`CandidateVerifier` (`vpp-sysctl-floors`) refuses candidate configs that set
`sysctl.setting.net.core.rmem_max.value` below `NLRxBufferSize()` while managed
VPP LCP is active (`vpp.enabled` true, `vpp.external` false, `vpp.lcp.enabled`
true or defaulted), naming `net.core.rmem_max`, the configured value, the
64 MiB floor, VPP's `nl-rx-buffer-size` requirement, and the `set` / `delete`
remediation. Configs setting `net.core.rmem_max >= NLRxBufferSize()`, omitting
it, or disabling VPP / LCP / running external mode pass.
<!-- source: internal/component/vpp/register.go -- vppSends, init -->
<!-- source: internal/component/vpp/sysctl_floor.go -- verifyVPPSysctlFloors -->
<!-- test: internal/component/vpp/sysctl_floor_test.go TestVerifyVPPSysctlFloorsRefusesLowRmemMax -->

Before starting managed VPP with `LCP.Enabled` (`!m.settings.External`),
`VPPManager.ensureSysctlFloor` calls `sysctlreg.SetFloorDefaultNow` (or emits
`sysctl:default` with `"floor": true` when `ErrDefaultNowNotRegistered`), reads
back `<vppHostRoot()>/proc/sys/net/core/rmem_max` when present to verify the
kernel did not clamp it below `NLRxBufferSize()`, and registers the
`"vpp-rmem-max"` runtime `WriteGuard` (`sysctlreg.RegisterWriteGuard`) to refuse
runtime `set sysctl` writes lowering `net.core.rmem_max` below the floor. When
VPP stops, is removed from config, or disables VPP or LCP,
`VPPManager.releaseVPPSysctlClaims` removes the write guard and calls
`releaseVPPSysctlDefaults` (`ClearSourceDefaultsNow(componentVPP)` /
`clear-source-defaults`) so sysctl restores the next active layer or pre-Ze
kernel value.
<!-- source: internal/component/vpp/vpp.go -- VPPManager.ensureSysctlFloor, VPPManager.releaseVPPSysctlClaims, VPPManager.releaseVPPSysctlDefaults -->
<!-- test: internal/component/vpp/sysctl_floor_test.go TestVPPManagerSysctlFloorAcquireAndRelease -->

## DPDK queue bounds (rx-queues and tx-queues)

When `vpp dpdk interface <pci>` configures a non-zero `rx-queues` or
`tx-queues` count while the PCI device is still bound to its kernel driver,
`verifyVPPDPDKQueues` (called solely from `verifyVPPConfig`, never from
`VPPSettings.Validate` or live `parseVPPTransaction`) reads
`host.DetectNICChannelBounds` (`ETHTOOL_GCHANNELS`) and refuses counts above
the NIC's receive or transmit maximum under `diagnostic.HostVerdict`
(`config-host-backend`). Each refusal names the requested count, NIC maximum,
PCI address, kernel netdev (or driver), hostname, measuring process (`daemon`
when `registry.GetPluginServer()` or `getEventBus()` is active, otherwise
`local process`), and the exact `set vpp dpdk interface <pci> <leaf> <max>`
fix. Explicit `0`, `vfio-pci`-bound devices, and devices whose channel limits
cannot be read refuse nothing at validate or commit.
<!-- source: internal/component/vpp/queue_check.go -- verifyVPPDPDKQueues, queueLimitExceededError, measuringProcessLabel -->
<!-- test: internal/component/vpp/queue_check_test.go TestQueueCheckRefusesAboveTheNICMaximum, TestQueueCheckRefusesNothingWhenDPDKBound, TestOptimizationLiveVerifyCarriesNoHostRead -->

In `ze doctor`, `vpp-dpdk-queues` stays silent for `vfio-pci`-bound devices and
readable kernel devices (where `config-semantics` already reports over-maximum
counts once under `config-host-backend`), and emits a warning under
`doctor-vpp-dpdk-queues-unreadable` when channel bounds are unreadable for a
configured non-zero direction on a kernel-bound or unbound device. At VPP
startup, before `DPDKBinder.BindAll` moves devices to `vfio-pci`,
`VPPManager.writeStartupConf` calls `clampDPDKQueuesForStartup` to clear any
over-maximum `RxQueues` or `TxQueues` on a copy while logging `Warn` under
`doctor-vpp-dpdk-queues-skipped` and keeping valid queue counts intact.
Functional tests override queue probe results through the `zetest`-only
`ze.test.vpp.dpdk-queues.force` environment key; shipped builds ignore it.
<!-- source: internal/component/vpp/doctor_queue_linux.go -- vppDPDKQueuesDoctorCheck, checkVPPDPDKQueues -->
<!-- source: internal/component/vpp/vpp.go -- VPPManager.writeStartupConf, clampDPDKQueuesForStartup -->
<!-- source: internal/component/vpp/queue_check_force_zetest.go -- forcedDPDKQueueProbe -->
<!-- test: internal/component/vpp/startupconf_test.go TestVPPWriteStartupConfSkipsOverMaxQueues -->
<!-- test: internal/component/vpp/doctor_queue_linux_test.go TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable -->
<!-- test: internal/component/vpp/doctor_codes_test.go TestEveryNewCodeIsDeclared -->

## The doctor check owns its roots

The check is owned by the vpp component and is Linux-tagged. It reads sysfs and
procfs through overridable roots, and it collapses to one error when nothing is
reserved rather than reporting per-node noise.

The CPU isolation check reads through `ze.test.vpp.cpu.root`, and the NUMA, SMT,
and VPP host topology checks read through `ze.test.vpp.host.root` (which
`hostCPUInventory` and `hugepageRootsFromEnv` also honor as a fallback when
their dedicated root keys are unset).
<!-- source: internal/component/vpp/cpuset.go -- vppHostRoot, cpuSysfsDir, hostCPUInventory -->

**An override key must be registered.** `env.Get` aborts on an unregistered
key, so the functional test's `ze.test.doctor.hugepages-root` is registered with
`env.MustRegister` at package level. Without the registration `ze doctor`
crashes the moment the check runs, while the unit tests keep passing. The
symptom is a check that produces no diagnostic end to end.

## Test placement

A Linux-tagged test with no `integration` tag runs in the native unit groups on
a Linux host. Adding it to `./le test qemu all`, which builds with
`-tags integration`, does not change the unit population.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP. The requirement changes with the configuration and with what else runs on the host (on a general Linux install other programs take memory too), so the check runs at every start against the machine as it is then, and a warning tells the operator they are taking a risk. A measurement the operator recorded on their own hardware stops the warning on that hardware, and the operator can silence the warning with an environment value, set in the configuration or in the OS environment | Refusing to start VPP over a resource estimate, a check run once (at init or image build) and trusted afterwards, starting on resources Ze judges insufficient without telling the operator, and a warning the operator cannot silence | plan/post-release/features/spec-hardware-capacity-profile.md | 2026-11-23 |
