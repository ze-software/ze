# Spec: vpp-numa-smt

| Field | Value |
|-------|-------|
| Status | verification |
| Scope | config |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Adds post-release VPP NUMA/SMT topology awareness, per-node hugepages, VPP netlink receive-buffer sysctl floor, and VPP DPDK queue-bound validation (`ai/META-DECISIONS.md`, Goal and scope); existing supported behavior and its obligations remain intact. |
| RFC gaps | - |
| Depends | `spec-vpp-isolated-cpus` (closed 2026-09-07), `spec-vpp-host-tuning` (closed; decisions in `docs/architecture/vpp-host-tuning.md`). Depended on by `plan/post-release/features/spec-hardware-capacity-profile.md` for NUMA/SMT inventory facts. Prerequisites moved/shared with unlanded `plan/release/fixes/spec-netlink-receive-buffer-ceiling.md` (sysctl floor rule + `net.core.rmem_max`) and `plan/release/fixes/spec-config-bound-authority.md` (`ValidateSemantics` `CodeConfigHostBackend` mapping + `ethtool` errno propagation) are implemented cleanly in shared packages here so this spec lands standalone without duplicating mechanisms. |
| Phase | 5/5 |
| Handoff | - |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This spec delivers three post-release VPP host-integration and hardware-bound tracks in one coordinated pass:

1. **Track A — Host NUMA/SMT inventory, VPP placement diagnostics, per-node hugepages, and automatic NUMA balancing (AC-1 to AC-4):**
   - Extend `internal/component/host` (`CPUInfo`, `CoreInfo`, `NICInfo`, and PCI device helpers) with per-CPU NUMA node, CPU-list NUMA nodes, SMT sibling lists (`topology/core_cpus_list` / `thread_siblings_list`), and NIC `device/numa_node` (omitting `-1`/absent on single-node hosts).
   - Register Linux `ze doctor` checks in `internal/component/vpp`: warn when DPDK NICs sit on a different NUMA node than VPP workers resolved by `resolveWorkerCores`, when VPP worker cores share an SMT physical core with non-isolated/host CPUs, or when multi-node `kernel.numa_balancing` is active alongside VPP. Single-node, non-SMT hosts produce zero new warnings and unchanged behavior.
   - Extend `internal/appliance/kernelargs.go` and `internal/appliance/config.go` (`image.hugepages.nodes`) so multi-socket appliance builds can reserve per-NUMA-node hugepages (`hugepages=<node>:<count>`) and `numa_balancing=disable`, and extend `vpp-hugepages` doctor checks (`internal/component/vpp/doctor_linux.go`) to validate per-node sysfs hugepages and per-node cmdline counts. When VPP starts on a multi-node host whose kernel exposes `/proc/sys/kernel/numa_balancing`, request `"0"` through sysctl and release on VPP stop (never touching sysctl on single-node or `CONFIG_NUMA_BALANCING=n` hosts).
2. **Track B — VPP `nl-rx-buffer-size` / `net.core.rmem_max` sysctl floor (AC-5 to AC-8, moved 2026-11-28 from `spec-netlink-receive-buffer-ceiling`, owning `bound-too-small-for-its-own-burst.md` 2026-11-08 row):**
   - Declare the `nl-rx-buffer-size` byte constant (`67108864`) once in `internal/component/vpp/startupconf.go` for `GenerateStartupConf`, `VPPManager`, and candidate config verification.
   - Extend `internal/core/sysctl` and `internal/component/sysctl` with `net.core.rmem_max` registration and floor-default precedence (highest floor wins without conflict warnings, pre-existing higher kernel values are kept rather than lowered, withdrawing a source promotes the next floor or restores the next layer/original).
   - Before `VPPManager` execs VPP, request and verify `net.core.rmem_max >= nl-rx-buffer-size` via sysctl (and guard runtime `set sysctl` writes below it); refuse commits that configure `net.core.rmem_max` below VPP's floor while VPP LCP is active; release VPP's sysctl floor claim when `vpp` is removed or disabled.
3. **Track C — VPP DPDK `rx-queues`/`tx-queues` bounds and `vpp-dpdk-queues` doctor check (AC-9 to AC-12, moved 2026-11-28 from `spec-config-bound-authority` under owner decisions D-1 and D-3):**
   - Extend `internal/component/host/ethtool_linux.go` (with `ethtool_other.go` stub) with `ETHTOOL_GCHANNELS` + errno-propagating channel-maximum reader (`max(maxRx, maxCombined)` / `max(maxTx, maxCombined)`, never summing them).
   - In `verifyVPPConfig` (`InProcessConfigVerifier` only, never in `VPPSettings.Validate` or live `OnConfigure`/`OnConfigVerify` per D-1), refuse `vpp dpdk interface <pci> rx-queues`/`tx-queues` above the kernel-bound NIC's channel maximum under `diagnostic.HostVerdict` (`config-host-backend`), naming N, max, PCI address, netdev, hostname, measuring process, and exact `set` fix. Explicit `0` keeps its existing meaning; NICs bound to `vfio-pci` or with unreadable channels refuse nothing.
   - Align `internal/component/config` (`ValidateSemantics` + `semanticsDoctorCheck().Codes`) so `HostVerdict` errors report under `config-host-backend` in `ze doctor` just as in `ze config validate`, register `vpp-dpdk-queues` doctor check (`doctor-vpp-dpdk-queues-unreadable` silent on `vfio-pci` per D-3) and `doctor-vpp-dpdk-queues-skipped` via `diagnostic.Register` in `internal/component/vpp/register_doctor_codes.go`, and make `VPPManager.writeStartupConf` (before `BindAll`) skip over-maximum `num-rx-queues`/`num-tx-queues` directives while logging `Warn`.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide boundaries, process separation, compile tags (`ze_vpp`), registration over hardcoding
  → Constraint: All feature-owned `doctor-*` codes register via `diagnostic.Register` in the owning package; `ze_vpp` packages must stay isolated behind `ze_vpp` build/composition gates and sysctl (`ze_core`) must never import `vpp`.
- [ ] `docs/architecture/vpp-host-tuning.md` - `resolveWorkerCores`, hugepage reservation, kernel-args seam, doctor roots
  → Decision: Worker placement comes solely from `resolveWorkerCores` (`internal/component/vpp/cpuset.go`) and config validation calls the same producer so commit and `startup.conf` never disagree.
  → Constraint: Hugepages and CPU isolation are image facts (`internal/appliance/kernelargs.go`); missing or unreadable topology sysfs files never masquerade as healthy or zero (`IsolationKnown` precedent).
- [ ] `docs/architecture/host/inventory.md` - Unit/struct conventions, sysfs root injection, non-Linux stubs
  → Constraint: Sysfs/procfs readers use `Detector.Root` for unit testability and return `ErrUnsupported` on `!linux`; ethtool ioctls only execute when `Detector.Root == ""`.
- [ ] `docs/architecture/appliance/builder.md` - Derived gokrazy instance config & pure kernel-arg helpers
  → Constraint: Kernel command-line tokens in `internal/appliance/kernelargs.go` stay pure functions of `ImageConfig`, returning `nil` when unset so existing images keep byte-identical `/cmdline.txt`.
- [ ] `docs/architecture/doctor-and-health-checks.md` - Readiness phases, owning-package registration, `Diagnostic.Fix`, runtime dependency rules
  → Constraint: Host-side doctor checks run under `DoctorPhasePostConfig`, avoid duplicate reporting of verifier errors (`config-semantics`), and feature-owned `doctor-*` codes register in the owning package's `init()`.
- [ ] `docs/research/vpp-deployment-reference.md` - `startup.conf` generation, `linux-nl`, DPDK sections
  → Constraint: `startup.conf` directives (`nl-rx-buffer-size`, `num-rx-queues`, `num-tx-queues`) must match VPP v26.06 upstream consumers (`lcp_itf_pair_config`, `dpdk_device_config`).
- [ ] `docs/architecture/plugin/plugin-system.md` - Plugin registration, `ConfigRoots`, `InProcessConfigVerifier`, `Dependencies`, `Sends`
  → Constraint: Optimization host checks run in `InProcessConfigVerifier` alone while live `OnConfigure`/`OnConfigVerify` omit host queue reads (D-1); `vpp` declares `Dependencies: ["sysctl"]` and matches `Sends` across `registry.Registration` and `sdk.Registration`.
- [ ] `docs/architecture/core-design.md` - Sysctl three-layer precedence, `HostVerdict` commit gate, essential services
  → Constraint: Sysctl defaults yield to explicit operator config when valid, and `HostVerdict` errors report under `CodeConfigHostBackend`.
- [ ] `docs/architecture/module-tiers.md` - `internal/core/` leaf registries and `ze_vpp` compile-out direction
  → Constraint: Cross-component sysctl/diagnostic coordination flows through core leaf packages (`internal/core/sysctl`, `internal/core/diagnostic`) without `internal/component/sysctl` or `internal/component/config` importing `vpp`.

**Key insights:**
- Once `DPDKBinder` binds a PCI device to `vfio-pci`, `/sys/class/net/<name>` vanishes while `/sys/bus/pci/devices/<pci>/numa_node` remains readable; NUMA alignment checks must read PCI sysfs directly.
- Many Linux multi-queue drivers (including `virtio_net`, `ixgbe`, `i40e`, `mlx5_core`) expose queue capacity via `ETHTOOL_GCHANNELS.max_combined` with `max_rx=0, max_tx=0`, while `ice`-style drivers populate both; effective channel caps are `max(maxRx, maxCombined)` and `max(maxTx, maxCombined)`.
- Single-node / ARM64 / `CONFIG_NUMA_BALANCING=n` kernels omit `/proc/sys/kernel/numa_balancing`, so VPP must only claim `kernel.numa_balancing=0` when multi-node NUMA is present (`len(NUMANodes) > 1`) and the procfs file exists.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/host/inventory.go` - `CPUInfo`, `CoreInfo`, and `NICInfo` have no `NUMANodes`, `NUMANode`, or `SMTSiblings` fields.
- [ ] `internal/component/host/cpu_linux.go` - `DetectCPU` parses `/proc/cpuinfo` (`core id`, `physical id`) and cpufreq/thermal sysfs; reads neither `/sys/devices/system/node/` nor `topology/{core_cpus_list,thread_siblings_list}`.
- [ ] `internal/component/host/nic_linux.go` - `readNICSysfs` reads address/carrier/speed/driver/PCI IDs and `/sys/class/net/<name>/queues`; does not read `device/numa_node`.
- [ ] `internal/component/host/ethtool_linux.go` - `ethtoolIoctl` wraps `SIOCETHTOOL` returning `bool` (discarding `errno`); implements `ETHTOOL_GDRVINFO` and `ETHTOOL_GRINGPARAM` only, with no `ETHTOOL_GCHANNELS` and no `ethtool_other.go` stub.
- [ ] `internal/appliance/config.go`, `internal/appliance/kernelargs.go` - `Hugepages` holds only `Size` and `PageSize`; `hugepageKernelArgs` emits global `default_hugepagesz`, `hugepagesz`, and `hugepages=<N>` tokens; pinned kernel is `7.4` (`internal/appliance/kernel.version`).
- [ ] `internal/component/vpp/cpuset.go`, `doctor_cpu_linux.go`, `doctor_linux.go`, `doctor_dpdk_linux.go`, `register_linux.go`, `register_doctor_codes.go` - `resolveWorkerCores` selects isolated/contiguous CPUs; `vppCPUIsolationDoctorCheck` checks `isolcpus` only (no SMT sibling check); `vppHugepagesDoctorCheck` reads only global `/sys/kernel/mm/hugepages/` and scalar `hugepages=N`; no NUMA alignment or DPDK queue doctor check exists.
- [ ] `internal/component/vpp/startupconf.go`, `vpp.go`, `register.go`, `yang/ze-vpp-conf.yang` - `GenerateStartupConf` hardcodes `nl-rx-buffer-size 67108864` and emits `num-rx-queues`/`num-tx-queues` verbatim; `verifyVPPConfig` delegates solely to `parsed.Validate()` (shared with live `parseVPPTransaction`); `VPPManager.runWithOps` calls `writeStartupConf` before `ops.bindAll` with no sysctl floor claim/release or over-max queue skip; `ze-vpp-conf.yang` states Ze does not compare queue counts with NIC hardware.
- [ ] `internal/core/sysctl/known_linux.go`, `internal/core/sysctl/default_now.go`, `internal/core/sysctl/profiles.go`, `internal/component/sysctl/sysctl.go`, `internal/component/sysctl/default_now.go` - neither `net.core.rmem_max` nor `kernel.numa_balancing` is registered; `store.setDefaultLocked` is last-writer-wins with conflict warnings, has no floor semantics, and lowers pre-existing higher kernel values on apply; `DefaultNow` has no floor variant or synchronous clear helper; `profiles.go` holds interface-scoped `<iface>` profiles only.
- [ ] `internal/component/config/validate_semantic.go`, `internal/component/config/doctor.go`, `internal/core/diagnostic/codes.go` - `cmd_validate.go` maps `HostVerdict` to `CodeConfigHostBackend`, whereas `ValidateSemantics` maps every verifier error to `CodeConfigPluginVerify` and `semanticsDoctorCheck().Codes` omits `CodeConfigHostBackend`.

**Behavior to preserve:**
- Single-socket, non-SMT hosts see zero new doctor warnings and unchanged default hugepage/CPU placement behavior.
- Existing `image.hugepages` (`{size, page-size}`) produces byte-identical `/cmdline.txt` tokens.
- Host `net.core.rmem_max` already at or above VPP's floor is kept unchanged; operator `sysctl` settings meeting the floor keep priority; explicit `rx-queues 0` / `tx-queues 0` stays valid and continues emitting `num-*-queues 0`.
- Unreadable NIC channel counts or NICs bound to `vfio-pci` never fail validate or commit, and `vpp-dpdk-queues` stays silent on `vfio-pci`-bound NICs (D-3).
- Live `OnConfigure` and `OnConfigVerify` perform zero host queue reads so a lowered NIC queue cap never blocks boot or reload (D-1).

**Behavior to change:**
- Host inventory records per-CPU NUMA node, CPU NUMA node list, SMT siblings, NIC NUMA node, PCI NUMA node, and NIC `ETHTOOL_GCHANNELS` receive/transmit bounds.
- Doctor checks surface NIC/worker NUMA mismatches, unisolated worker SMT siblings, per-node hugepage shortfalls, active multi-node `kernel.numa_balancing`, and unreadable kernel-driver DPDK queue bounds, while `config-semantics` aligns with `ze config validate` by reporting `HostVerdict` refusals under `config-host-backend`.
- Appliance `image.hugepages.nodes` emits per-node `hugepages=<node>:<count>` and `numa_balancing=disable`.
- VPP enforces the single declared `nl-rx-buffer-size` (`67108864`) as a sysctl `net.core.rmem_max` floor before VPP exec (and refuses lower operator values at verify, releasing on disable/removal) and enforces kernel-driver DPDK queue maxima at validate/commit with non-fatal warn-and-skip at startup.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Host hardware detector | `internal/component/host` `Detector.DetectCPU`, `Detector.DetectNICs`, `ethtoolIoctl` | Reads CPU topology, physical NICs, and ethtool drvinfo/ringparams behind injectable `Detector.Root` | Extends: adds NUMA/SMT topology fields, PCI NUMA helper, `ETHTOOL_GCHANNELS` reader, and `ethtool_other.go` stub on the same `Detector` pattern |
| VPP worker core resolver | `internal/component/vpp/cpuset.go` `resolveWorkerCores`, `hostCPUInventory` | Selects VPP worker cores from `/sys/devices/system/cpu/isolated` and online CPUs | Extends: NUMA and SMT doctor checks consume `resolveWorkerCores` rather than re-deriving worker placement |
| VPP doctor checks & codes | `internal/component/vpp/{register_linux.go,register_doctor_codes.go,doctor_linux.go,doctor_cpu_linux.go,doctor_dpdk_linux.go}` | Registers hugepage, CPU isolation, and DPDK bind checks + `diagnostic.Register` codes | Extends: adds `vpp-numa-alignment`, `vpp-smt-siblings`, `vpp-dpdk-queues` checks, extends per-node `evaluateVPPHugepages`, and registers all new `doctor-*` codes via `diagnostic.Register` |
| Appliance kernel cmdline seam | `internal/appliance/kernelargs.go` `hugepageKernelArgs`, `internal/appliance/config.go` `Hugepages` | Turns `ImageConfig` fields into pure cmdline token slices for derived `config.json` | Extends: adds optional `Hugepages.Nodes` emitting `hugepages=<node>:<count>` and `numa_balancing=disable` via the same seam |
| Interface-scoped sysctl profiles | `internal/core/sysctl/profiles.go` `ProfileDef` | Groups `<iface>`-templated sysctl settings per interface unit | Does not apply: `net.core.rmem_max` and `kernel.numa_balancing` are global kernel keys with no `<iface>` placeholder; global known keys + plugin default floor claims govern them instead |
| Sysctl default & runtime guard registries | `internal/core/sysctl/{known_linux.go,default_now.go,guard.go}`, `internal/component/sysctl/{sysctl.go,default_now.go}` | Manages three-layer `config > transient > default`, `SetDefaultNow`, `ClearSourceDefaults`, and `RegisterWriteGuard` | Extends: registers `net.core.rmem_max` and `kernel.numa_balancing`, adds `floor` semantics + `SetFloorDefaultNow`/`ClearSourceDefaultsNow` preserving higher originals |
| Candidate config verifier & semantic doctor | `internal/component/config/plugin_verify.go` `RegisterCandidateVerifier`, `internal/component/config/validate_semantic.go` `ValidateSemantics`, `internal/component/config/doctor.go` `semanticsDoctorCheck` | Runs registered cross-section candidate verifiers at validate/commit/reload (`vpp-interface-refs`) and maps verifier errors in `ze doctor` | Extends: VPP registers `vpp-sysctl-floors` alongside `vpp-interface-refs`; `ValidateSemantics` and `semanticsDoctorCheck` map `diagnostic.IsHostVerdict` to `CodeConfigHostBackend` matching `cmd_validate.go` |
| VPP in-process config verifier vs live lifecycle | `internal/component/vpp/register.go` `verifyVPPConfig`, `startup_lifecycle.go` `parseVPPTransaction`, `vpp.go` `VPPManager.runWithOps` | `verifyVPPConfig` validates config commits offline/CLI/UI; `writeStartupConf` writes `startup.conf` before `DPDKBinder.BindAll` | Extends: kernel-driver DPDK queue bounds run solely inside `verifyVPPConfig` (never live `parseVPPTransaction` per D-1); `writeStartupConf` filters over-max queue lines with `Warn` before `bindAll`; `runWithOps`/`runOnce` enforce/release sysctl floor |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads; covers all 8 `## Subsystems changed` directories | "A command is declared once and reaches every interface." | agrees | No new CLI/RPC command is added outside existing `show host` and `ze doctor`/`ze config validate`, and all new diagnostics register through `diagnostic.Register` |
| `docs/architecture/vpp-host-tuning.md` | Worker cores come from the kernel, not from arithmetic | `// Design:` of `cpuset.go`, `doctor_cpu_linux.go`, `doctor_linux.go`, `register_linux.go`, `kernelargs.go` | "`resolveWorkerCores` is the single producer of the list." | agrees | `vpp-numa-alignment` and `vpp-smt-siblings` consume `resolveWorkerCores` instead of adding a second worker-selection path |
| `docs/architecture/vpp-host-tuning.md` | Kernel arguments go through a derived instance config | `// Design:` of `internal/appliance/kernelargs.go` | "`kernelargs.go` is the shared seam for this feature and for CPU isolation." | agrees | Per-node hugepages and `numa_balancing=disable` extend `hugepageKernelArgs` in `kernelargs.go` without touching checked-in `deploy/appliance/ze/config.json` |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | decision of 2026-11-23 | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | `vpp-hugepages` (extended for per-node counts), `vpp-numa-alignment`, and `vpp-smt-siblings` warn in `ze doctor` rather than refusing to start VPP |
| `docs/architecture/host/inventory.md` | Decisions | `// Design:` of `host/{inventory.go,cpu_linux.go,nic_linux.go,ethtool_linux.go}` | "**Linux only, with a stub elsewhere.** Every source is sysfs or procfs." | agrees | New NUMA/SMT readers and `ETHTOOL_GCHANNELS` live in `_linux.go` files with `ethtool_other.go` returning `ErrUnsupported` on `!linux` |
| `docs/architecture/host/inventory.md` | Traps | `// Design:` of `internal/component/host/ethtool_linux.go` | "The ioctl targets the running kernel's netdev namespace, not the testdata tree." | agrees | Queue bound checks inject channel-max readers / `zetest`-gated force hooks in tests rather than running ethtool ioctls against `Detector.Root` fixtures |
| `docs/architecture/appliance/builder.md` | Kernel command line | `// Design:` of `internal/appliance/config.go`, `kernelargs.go` | "Each is a pure function of the config in `kernelargs.go`, and each answers nil when its field is unset, which leaves the cmdline unchanged." | agrees | Extending `Hugepages` with optional `Nodes` returns `nil` when unset and emits sorted `hugepages=<node>:<count>` + `numa_balancing=disable` purely from `ImageConfig` |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | `// Design:` of `internal/component/vpp/register_doctor_codes.go`, `internal/core/diagnostic/codes.go` | "Kernel module, procfs, sysctl, netlink sockets, VPP, or platform-specific backend" | agrees | `vpp-numa-alignment`, `vpp-smt-siblings`, and `vpp-dpdk-queues` register from `internal/component/vpp/register_linux.go`, and all new `doctor-*` codes register via `diagnostic.Register` in `internal/component/vpp/register_doctor_codes.go` |
| `docs/features/ai-first.md` | Structured Diagnostics | `// Design:` of `internal/core/diagnostic/codes.go`, `internal/component/config/doctor.go` | "The readiness checks `ze doctor` runs report codes from the same table, which the package owning each dependency declares" | agrees | All new `doctor-*` codes register in `vpp/register_doctor_codes.go`; `config-host-backend` remains in `codes.go` with broadened host-bound description and is declared by `semanticsDoctorCheck().Codes` |
| `docs/research/vpp-deployment-reference.md` | Generated grammar and upstream consumers | `// Design:` of `internal/component/vpp/{startupconf.go,vpp.go,register.go}` | "nl-rx-buffer-size 67108864" | agrees | Emits the same `nl-rx-buffer-size 67108864` from one shared constant and raises `net.core.rmem_max` to that size so Linux grants the full buffer instead of clamping it; skips only over-max `num-rx-queues`/`num-tx-queues` lines in `dpdk` pre-exec |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | Preserves VPP management/recovery model unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | Unchanged; sysctl floor applies before managed VPP exec (`!External`) |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | Unchanged; restart continuation unaffected |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Unchanged; crash/withdrawal signaling unaffected |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration" | agrees | Unchanged; health probe timer behavior untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Unchanged; `VPPManager.runOnce` keeps pidfd-bound termination |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "has exactly two forms. (1) Inside the single timer Ze reconnects" | agrees | Unchanged; each restart re-verifies sysctl floor and rewrites `startup.conf` cleanly |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that an OS update" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "We should report but not refuse if the customers have changed the software" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "On the appliance the image build places the built VPP bundle as files" | agrees | Unchanged; does not alter binary discovery or packaging |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | Unchanged; targets VPP v26.06 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release" | agrees | Spec sits in `plan/post-release/features/` and is gated behind `ze_vpp` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze starts VPP only in a way that it controls" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Who starts VPP and which VPP runs are two questions" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "On a Linux server the `ze` program carries Ze's VPP" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "Ze does not work with a VPP that is not its own" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "The time between two tries to start VPP doubles" | agrees | Unchanged |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-12-24 | "After a withdrawal for repeated crashes" | agrees | Unchanged |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/sysctl/README.md`, `internal/component/vpp/register.go` | "Side-effect-free equivalent of `OnConfigVerify`, used by static, API and CLI validation" | departs | Queue checks run in `verifyVPPConfig` (`InProcessConfigVerifier`) and are omitted from live `parseVPPTransaction` so lowered NIC queue limits warn-and-skip at startup (D-1) |
| `docs/architecture/core-design.md` | 14a. Commit-Time Backend Capability Gate | `// Design:` of `internal/component/sysctl/`, `internal/component/config/doctor.go` | "is marked `diagnostic.HostVerdict`, so `ze config validate` reports it under the host-verdict code `config-host-backend` rather than as a config defect." | agrees | DPDK queue refusals wrap `diagnostic.HostVerdict` and both `ze config validate` and `ValidateSemantics` (`config-semantics`) report them under `CodeConfigHostBackend` |
| `docs/architecture/config/yang-config-design.md` | Layer 3: Plugin config verifiers | `internal/component/config/README.md`, `internal/component/vpp/register.go` | "A plugin declares `InProcessConfigVerifier` on its registration and receives its own config subtree, before and after" | agrees | `verifyVPPConfig` checks DPDK queue bounds and `RegisterCandidateVerifier("vpp-sysctl-floors")` enforces cross-subtree `sysctl`/`vpp` floor consistency |
| `docs/features/interfaces.md` | Design decisions | anchored to `internal/component/vpp/startupconf.go` (`// source:`) | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | No imperative interface mutation command is added |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | YANG modules under `internal/component/config/` and `internal/component/vpp/yang/` (`RFC7950-9.1-1`) | "[RFC7950-9.1-1] [MUST] Implementations MUST support all lexical representations specified in this document. (§9.1)" | agrees | `ze-vpp-conf.yang` keeps standard RFC 7950 `uint8` / string representations and updates only `description` text |
| `docs/architecture/fleet-config.md` | Design decisions | the // Design: page of internal/component/host/fleet_inventory.go (`2026-11-23`) | "A reload that changes the" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/fleet-config.md` | Design decisions | the // Design: page of internal/component/host/fleet_inventory.go (`2026-11-25`) | "Thomas chose “Allow first" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-08-21`) | "The pipe wins: a command path" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-11-30`) | "A pipe operation works on the answer of the command before it." | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-01`) | "When BGP graceful restart" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-06`) | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-08`) | "`show bgp peer` and `show bgp family`" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-06`) | "Interface admin state (`up`/`down`)," | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-08`) | "The shell commands `ze interface up`," | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-07`) | "Each operational subject owns" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-07`) | "are standard pipe commands across subjects. Server-side indexed narrowing" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-07`) | "fits the terminal horizontally. Ze uses horizontal columns when they fit" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-08`) | "Identity-keyed maps no longer" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-11-24`) | "`peer` vs `address` field" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-17`) | "Uniform route payload shape" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-09`) | "Every command that has" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-09`) | "When the one word typed after" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-09`) | "A word left over after a command's" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-10`) | "Every command declares, for" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-10`) | "On `show bgp` and `show bgp rib`," | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-13`) | "Before the first release Ze" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-10`) | "A command may not register" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-11`) | "A configured object whose" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-12`) | "The one word typed after `show bgp rib`" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-12`) | "is pre-processing: it narrows the command's own data, in the daemon or the plugin" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-14`) | "The BGP peers are their own" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-14`) | "`show bgp peer` answers the" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-14`) | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-14`) | "the state cell of each peer of" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-15`) | "names the configured peer in `name`, not `peer`, as the peer rows do under the second 2026-12-14 row above." | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-17`) | "Every operational JSON key" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-19`) | "On `show bgp peer`, the default" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-19`) | "filter per the destination ip (ip)" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-19`) | "selects peers in remote AS 65001." | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-19`) | "On `show bgp peer`, `name`" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/api/commands.md` | Design decisions | anchored to internal/component/host/show_system_kernel.go (`2026-12-21`) | "A named commit holds announcements" | agrees | No command, pipe, limit selector, or shell syntax changes; show host adds optional omitempty fields only |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to internal/appliance/cmd_init.go (`2026-11-28`) | "The appliance builder takes" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to internal/appliance/cmd_init.go (`2026-11-29`) | "The n100 model is the one" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to internal/appliance/cmd_init.go (`2026-11-29`) | "The n100 model names `IGC`" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/hardware-models.md` | Design decisions | anchored to internal/appliance/cmd_init.go (`2026-12-21`) | "Ze appliance images and installer" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | the // Design: page of internal/appliance/diskverify.go (`2026-11-29`) | "Every Ze installer (the ISO, PXE and ONIE installers)," | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | the // Design: page of internal/appliance/diskverify.go (`2026-11-28`) | "The ext4 format of the persistent" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | the // Design: page of internal/appliance/diskverify.go (`2026-11-29`) | "Every Ze installer (the ISO, PXE and ONIE installers) installs" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | the // Design: page of internal/appliance/diskverify.go (`2026-11-29`) | "An installer never reformats" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | the // Design: page of internal/appliance/diskverify.go (`2026-12-18`) | "The partition table of an" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | the // Design: page of internal/appliance/diskverify.go (`2026-12-20`) | "The appliance persistent partition" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/docker-host.md` | Design decisions | the // Design: page of internal/appliance/dockerhost/accounts.go (`2026-12-08`) | "The QEMU test guest carries" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/sysctl/events/events.go (`2026-11-23`) | "Every engine operation names" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/sysctl/events/events.go (`2026-11-25`) | "Engine-to-plugin event delivery" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/sysctl/events/events.go (`2026-11-28`) | "At boot, a plugin that only" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/process-protocol.md` | Design decisions | the // Design: page of internal/component/sysctl/events/events.go (`2026-12-06`) | "Narrow exception to the 2026-11-23" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "modifies an existing config line (such as inserting automatic members" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "Everything on the bus is a" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "A `send > to` list written" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "A `receive > from` list limits" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "A send and a receive allow-list" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "What is written on the participant" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "The bus does not arbitrate" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-23`) | "One display shows every registered" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-11-24`) | "Keep allowing plaintext gNMI" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-12-22`) | "REST, gRPC and gNMI give no" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-12-04`) | "Route distribution that is" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-12-08`) | "An origin NLRI that carries" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-12-08`) | "The dissemination role graph" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to internal/component/config/api_credential.go (`2026-12-14`) | "An API config session (REST," | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-04`) | "The short form at the edge" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-04`) | "A list the printer groups" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-05`) | "A validation hint whose line" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-05`) | "A deactivated list entry never" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-08`) | "`ze config edit -f` refuses" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-18`) | "`connection md5` of a BGP" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-23`) | "A BGP configuration where" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/syntax.md` | Design decisions | the // Design: page of internal/component/config/apply_env.go (`2026-12-25`) | "A duplicate watchdog route," | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "Whenever a setting has an" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "Configuration settings remain" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "The precedence order in the" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "An environment-only bootstrap" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "Syslog accepts hostnames as" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "Logging configuration lives" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/environment.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-24`) | "`system { log { syslog { ... } } }`" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-13`) | "Start interfaces first, then" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-13`) | "Start eligible routing protocols" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-13`) | "Start configured SSH without" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-13`) | "Stagger eligible routing protocol" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-14`) | "The three ordering decisions" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to internal/component/config/apply_env.go (`2026-12-14`) | "Order BGP in the routing configuration" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-24`) | "No default: refuse to start" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-24`) | "Login form + session cookie" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-24`) | "Gate the JSON API under the" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-24`) | "Enforce each authenticated" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-30`) | "A browser that presents no" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-30`) | "The shared-secret authentication" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-30`) | "The looking glass is a public" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/config/artifact/diagnostic.go (`2026-11-30`) | "The RFC 8522 API follows the" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to internal/component/config/artifact/directory.go (`2026-12-01`) | "Configuration restore uses" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to internal/component/config/artifact/directory.go (`2026-12-01`) | "During a live configuration" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to internal/component/config/artifact/directory.go (`2026-12-01`) | "Keep the BGP graceful-restart" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | anchored to internal/component/config/bus_validate.go (`2026-12-18`) | "The IPsec engine (the `ike`" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/cli/command-completion.md` | Design decisions | anchored to internal/component/config/cli/cmd_edit.go (`2026-12-10`) | "declares a value check completes its value from that declaration" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the // Design: page of internal/component/config/cli/cmd_validate_vrf_kernel_linux_test.go (`2026-12-08`) | "The token-position rule for" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the // Design: page of internal/component/config/cli/cmd_validate_vrf_kernel_linux_test.go (`2026-12-01`) | "The BGP Egress Peer Engineering" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/resolve.md` | Design decisions | the // Design: page of internal/component/config/cli/import_host_dns.go (`2026-12-14`) | "Ze itself never reads or uses" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/resolve.md` | Design decisions | the // Design: page of internal/component/config/cli/import_host_dns.go (`2026-12-24`) | "Ze CLI commands obtain their" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/resolve.md` | Design decisions | the // Design: page of internal/component/config/cli/import_host_dns.go (`2026-12-24`) | "Local CLI DNS configuration" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/config/cli/validate_corpus_test.go (`2026-11-23`) | "Each Docker interop suite" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/config/cli/validate_corpus_test.go (`2026-11-30`) | "End the historical 4.2 api-flow" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/config/cli/validate_corpus_test.go (`2026-11-30`) | "Repair the scoped VPN helper" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/appliance/self-update.md` | Design decisions | anchored to internal/component/config/cli/validate_route.go (`2026-11-28`) | "The automatic update is for" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | the // Design: page of internal/component/config/compiled_out_root.go (`2026-12-19`) | "`ze_exabgp` is a dependent" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | the // Design: page of internal/component/config/compiled_out_root.go (`2026-12-21`) | "Every shipped optional feature" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/address-group-owner.md` | Design decisions | the // Design: page of internal/component/config/infra/rir_no_builtin_test.go (`2026-12-11`) | "Replace `firewall domain-group`" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/address-group-owner.md` | Design decisions | the // Design: page of internal/component/config/infra/rir_no_builtin_test.go (`2026-12-14`) | "Move the bounded change log" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the // Design: page of internal/component/config/lg_transport.go (`2026-11-23`) | "The looking glass may serve" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the // Design: page of internal/component/config/lg_transport.go (`2026-11-23`) | "The web and looking glass" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the // Design: page of internal/component/config/lg_transport.go (`2026-11-26`) | "A certificate that cannot" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the // Design: page of internal/component/config/lg_transport.go (`2026-11-30`) | "In `open` mode the RFC 8522" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/route-selection.md` | Design decisions | anchored to internal/component/config/loader.go (`2026-11-28`) | "The BGP RIB resolves next" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/fleet-alarms.md` | Design decisions | anchored to internal/component/config/loader_extract.go (`2026-11-25`) | "For a declared device that" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/mcp/overview.md` | Design decisions | the // Design: page of internal/component/config/mcp_target.go (`2026-12-22`) | "MCP gives no access to a caller" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to internal/component/config/plugin_verify.go (`2026-12-02`) | "Ze excludes BGP route-flap" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to internal/component/config/plugin_verify.go (`2026-11-22`) | "Interface and neighbor change" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to internal/component/config/plugin_verify.go (`2026-11-30`) | "The unit of an interface or" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to internal/component/config/plugin_verify.go (`2026-11-30`) | "A peer's link scope is published" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to internal/component/config/plugin_verify.go (`2026-12-24`) | "A commit that removes an address" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to internal/component/config/plugin_verify.go (`2026-12-24`) | "The loss of its local address" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | the // Design: page of internal/component/config/rib_distance.go (`2026-12-16`) | "The RIB code the reactor code are based on the same commit compile" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/aaa-tacacs.md` | Design decisions | anchored to internal/component/config/schema.go (`2026-12-22`) | "A RADIUS or TACACS+ server" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/provisioning/image-server.md` | Design decisions | anchored to internal/component/config/service_blocks.go (`2026-12-22`) | "An enabled image server names" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/system-update.md` | Design decisions | the // Design: page of internal/component/config/system/backend.go (`2026-12-09`) | "A Ze release is named YY.WW.DR:" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/config/system-update.md` | Design decisions | the // Design: page of internal/component/config/system/backend.go (`2026-12-17`) | "R in YY.WW.DR is the build's" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to internal/component/vpp/register_startup_feature.go (`2026-11-23`) | "D-1, a VPP API loss with the" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to internal/component/vpp/register_startup_feature.go (`2026-11-23`) | "When Ze adopts the VPP, retained" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to internal/component/vpp/register_startup_feature.go (`2026-11-23`) | "Adoption happens only inside the single VPP loss timer:" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to internal/component/vpp/register_startup_feature.go (`2026-11-23`) | "D-1 (a VPP API loss with the" | agrees | Unchanged: this spec touches only host NUMA/SMT topology, per-node hugepages, VPP net.core.rmem_max floor, and VPP DPDK queue bounds |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Design decisions of docs/architecture/plugin/plugin-system.md (`2026-12-01`) | "With no daemon running, a" | agrees | Leaves built-in plugin process/YANG architecture unchanged; VPP runs single-process and declares Dependencies/Sends consistently |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Design decisions of docs/architecture/plugin/plugin-system.md (`2026-12-25`) | "Every Ze routing plugin (`bgp`," | agrees | Leaves built-in plugin process/YANG architecture unchanged; VPP runs single-process and declares Dependencies/Sends consistently |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-01`) | "we should use/store the hash" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-01`) | "A fresh download generates" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-02`) | "The interactive CLI and config" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-10-12`) | "The settings a client gives" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-11-24`) | "BGP BFD leaves (`strict`," | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-11-24`) | "BFD client grammar across" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-08`) | "A session editor (SSH, attached" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-08`) | "The adoption offer is by identity" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-08`) | "Adopting requires the `config set`" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-08`) | "Only the sessions of the same" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-09`) | "The config editor's session" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "The allow and deny source" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "WireGuard, whose socket the" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "`policy { address-group <name> }`" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "Refuse the commit: a deny," | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "One keyword, `none`, may stand" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "A deny, drop or reject rule" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-11`) | "The row above that begins" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "Every named definition a config" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "An address group names each" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "A list may name a defined" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "Keep `address-group` with" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "A nonempty group with no address" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "The longest matching prefix" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "Equal-length matches on both" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "A management access change" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "Protect the entire `policy`" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "Investigate chained set lookups" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "An address group has at most" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "An address group `url` accepts" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "Use the group-level `invert yes`" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-12`) | "`invert yes` applies to `cidr`," | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-14`) | "The 2026-12-12 row above is" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-18`) | "{ address-pair-group <name>" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-18`) | "Add `external` as a 6th mutually" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-20`) | "The two 2026-12-18 rows above" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-21`) | "When the same YANG structure" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-21`) | "Use `tcp-mss` for the fixed" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-22`) | "Every service that contacts" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-22`) | "The source address of the" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-22`) | "Ze has no built-in server." | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-22`) | "An IPsec peer that Ze connects" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-22`) | "Completion lists the well-known" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-24`) | "On a service that binds its" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Design decisions of docs/architecture/config/yang-config-design.md (`2026-12-24`) | "The 2026-12-12 `policy` root" | agrees | Keeps existing YANG schema, feature gates, and CLI/session/policy rules untouched; updates rx-queues/tx-queues descriptions only |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "A commit fails when it configures" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "A configuration that holds" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "The VPP firewall verifier," | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "Every data-plane selector" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "BGP egress next-hop rewriting" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-04`) | "Egress export chains configure" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "Built-in `next-hop:auto`," | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "Within an export chain, explicit" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-04`) | "Explicit next-hop addresses" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "Auto-appended trailing `next-hop:auto`" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-23`) | "Every automatic filter-chain" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-26`) | "Ze always starts. The configuration" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-26`) | "The rule of 2026-11-23 above," | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-29`) | "The two rows of 2026-11-26" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-30`) | "Each plugin registers its" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-30`) | "When a plugin whose `mandatory`" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-14`) | "Keep existing plugin failure" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-30`) | "The reactor's subscriber of" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-18`) | "The two reactor commands that" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-01`) | "An incomplete BGP peer definition," | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-01`) | "An accepted configuration" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-04`) | "A firewall term's `source-address`" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-11-28`) | "Table-0 MPLS ingress pushes" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-09`) | "Ze provides the built-in `admin`" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-11`) | "A BGP prefix-list entry may" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-22`) | "Ze accepts by default a second" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-23`) | "Ze never starts with a policy" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |
| `docs/architecture/core-design.md` | Design decisions | Design decisions of docs/architecture/core-design.md (`2026-12-24`) | "The two 2026-11-26 and 2026-11-29" | agrees | Leaves routing protocols, BGP policy, firewall, and plugin failure-recovery rules untouched; VPP startup warns and skips over-max DPDK queues cleanly |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Host sysfs / procfs / ethtool:** `/sys/devices/system/node/{online,node<N>/cpulist}`, `/sys/devices/system/cpu/cpu<N>/topology/{core_cpus_list,thread_siblings_list}`, `/sys/class/net/<if>/device/numa_node`, `/sys/bus/pci/devices/<pci>/{numa_node,driver,net}`, `/proc/sys/kernel/numa_balancing`, `SIOCETHTOOL` (`ETHTOOL_GCHANNELS`).
- **Config & Appliance:** `vpp { ... }`, `sysctl { setting ... }`, and appliance `image.hugepages` (`{nodes, page-size}` or `{size, page-size}`).

### Transformation Path
1. `host.Detector` populates `CPUInfo.NUMANodes`, `CoreInfo.{NUMANode,SMTSiblings}`, `NICInfo.NUMANode`, `PCIDeviceNUMANode`, and `DetectNICChannelBounds`.
2. `ze config validate` and commit surfaces invoke `verifyVPPConfig` (DPDK queue maxima on kernel-bound NICs, `HostVerdict`) and `verifyVPPSysctlFloors` (`net.core.rmem_max >= nlRxBufferSize`), while `config.ValidateSemantics` maps `HostVerdict` errors to `config-host-backend` for `ze doctor`.
3. `ze doctor` runs `vpp-hugepages` (per-node aware), `vpp-numa-alignment`, `vpp-smt-siblings`, and `vpp-dpdk-queues` (silent on `vfio-pci`) in `DoctorPhasePostConfig`.
4. `VPPManager.runWithOps` / `runOnce` skips over-max DPDK queue directives in `writeStartupConf` (logging `Warn` under `doctor-vpp-dpdk-queues-skipped`) before `BindAll`, claims `net.core.rmem_max` floor (`67108864`) and multi-node `kernel.numa_balancing=0` through sysctl before VPP exec, installs a runtime write guard, and releases VPP's sysctl claims on stop/removal.
5. `internal/appliance/kernelargs.go` emits per-node `hugepages=<node>:<count>` and `numa_balancing=disable` into the derived gokrazy `config.json`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Sysfs / Procfs ↔ Host Detector | Test-injectable `Detector.Root` / sysfs root env vars | [ ] |
| Ethtool ioctl ↔ VPP Queue Check & Startup | Exported `host.DetectNICChannelBounds` + `zetest`-gated force override + injected test ops | [ ] |
| VPP Component ↔ Sysctl Plugin (In-Process & Forked) | `internal/core/sysctl` `SetFloorDefaultNow`/`ClearSourceDefaultsNow`/`RegisterWriteGuard` + EventBus `(sysctl, default)` / `(sysctl, clear-source-defaults)` + readback check | [ ] |
| Core Config ↔ VPP (`ze_vpp` gated) | `config.RegisterCandidateVerifier` (`vpp-sysctl-floors`) registered from `vpp` `init()` (`core` never imports `vpp`) | [ ] |
| Appliance Config ↔ Kernel Boot Cmdline | Pure functions in `internal/appliance/kernelargs.go` -> `instance.Prepare` | [ ] |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/sysctl/`, `internal/component/vpp/`, `internal/component/host/`, `pkg/plugin/rpc/`, and `internal/core/sysctl/` for EventBus payloads, JSON structs, and `startup.conf` emission; positive control: `EventDefault` (`internal/component/sysctl/register.go`), `GenerateStartupConf` (`internal/component/vpp/startupconf.go`), `CPUInfo`/`CoreInfo`/`NICInfo` (`internal/component/host/inventory.go`). No BGP/wire protocol format changes; only two internal JSON event/inventory extensions and local `startup.conf` / kernel cmdline generation apply.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `sysctl:default` JSON event payload | writer (`vpp` fallback, other callers) / reader (`internal/component/sysctl/register.go`) | `EventDefault` JSON `{key, value, source, floor}` (`sysctl/register.go`, `vpp/vpp.go`) | Found via `rg -n "EventDefault" internal/` (`sysctl/register.go` struct tag) | Additive optional `floor` boolean (`omitempty`): omitted means false, preserving every existing publisher unchanged |
| `host.Inventory` JSON (`show host`) | writer (`internal/component/host`) / reader (`internal/plugins/host`, `internal/plugins/host-cmd`, CLI/REST/MCP) | `CPUInfo`, `CoreInfo`, `NICInfo` JSON tags (`host/inventory.go`) | Found via `rg -n "DetectCPU\|DetectNICs" internal/` | Additive `omitempty` fields (`numa-nodes`, `numa-node`, `smt-siblings`); single-node/unknown omits them, preserving existing JSON consumers |
| VPP `startup.conf` (`linux-nl`, `dpdk`) | writer (`vpp/startupconf.go`) / reader (upstream VPP v26.06 `lcp_itf_pair_config`, `dpdk_device_config`) | `GenerateStartupConf` (`startupconf.go`) -> `/etc/vpp/startup.conf` | Verified against `docs/research/vpp-deployment-reference.md` | `nl-rx-buffer-size` stays `67108864` (from one shared constant); `num-rx-queues`/`num-tx-queues` remain optional and omit only out-of-range values pre-exec |
| Appliance `/cmdline.txt` | writer (`internal/appliance/kernelargs.go`) / reader (Linux 7.4 kernel) | `hugepageKernelArgs` (`kernelargs.go`) | Found via `rg -n "hugepageKernelArgs" internal/` | Scalar `image.hugepages` unchanged; `image.hugepages.nodes` emits standard Linux `hugepages=<node>:<count>` + `numa_balancing=disable` |

### Integration Points
- `internal/component/host/inventory.go`, `cpu_linux.go`, `nic_linux.go`, `ethtool_linux.go`, `ethtool_other.go`
- `internal/appliance/config.go`, `kernelargs.go`
- `internal/core/sysctl/known_linux.go`, `default_now.go`
- `internal/component/sysctl/sysctl.go`, `default_now.go`, `names.go`, `register.go`
- `internal/component/config/validate_semantic.go`, `doctor.go`
- `internal/core/diagnostic/codes.go`
- `internal/component/vpp/{startupconf.go,vpp.go,register.go,register_linux.go,register_doctor_codes.go,doctor_linux.go,cpuset.go,queue_check*.go,doctor_queue_linux.go,doctor_numa_linux.go,doctor_smt_linux.go,yang/ze-vpp-conf.yang}`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | VPP reaches sysctl through `internal/core/sysctl` + EventBus, never writing `/proc/sys`; queue check reads `host.DetectNICChannelBounds` + `pci` sysfs, never shelling out |
| No unintended coupling (components stay isolated) | Yes | `internal/component/config` and `internal/component/sysctl` never import `ze_vpp`-gated `vpp`; VPP registers `CandidateVerifier` and sysctl floor/guard through core leaf registries |
| No duplicated functionality (extends existing, does not recreate) | Yes | One `nlRxBufferSize` constant drives `startupconf.go`, `VPPManager`, and `verifyVPPSysctlFloors`; doctor checks consume `resolveWorkerCores`; `hugepageKernelArgs` stays the sole cmdline seam |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No packet/RIB hot-path allocation introduced; config/inventory cold paths only |
| Registration over hardcoding, outbound | Yes | Doctor checks (`vpp-numa-alignment`, `vpp-smt-siblings`, `vpp-dpdk-queues`) and all new `doctor-*` codes register via `diagnostic.RegisterDoctorCheck` and `diagnostic.Register` from `vpp` `init()` |
| Registration over hardcoding, inbound | Yes | Searched `internal/core/diagnostic/codes.go`, `internal/core/sysctl/known_linux.go`, `internal/component/config/doctor.go`; VPP codes stay in `vpp/register_doctor_codes.go`, sysctl floor policy uses key-agnostic `floor` claim metadata plus registered `CandidateVerifier` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | QEMU `-numa node` / `-smp threads=2` on Linux presents multi-node NUMA + SMT sysfs sufficient for end-to-end topology proof | QEMU CLI (`-numa`, `-smp threads=`) and `ai/rules/platform-linux.md` | Multi-node NUMA/SMT evidence shrinks to fixture sysfs unit/functional tests | QEMU `-numa` + `-smp` boot check on `Rex Claude` | broken (detached worktree on `Rex Claude` lacked untracked `third_party/gokrazy/modcache` for `ze appliance build` (`GOPROXY=off`); per fallback, multi-node NUMA/SMT proof rests on Linux fixture sysfs unit tests and `test/plugin/vpp-numa-doctor.ci` 80/80 under stress) |
| A-2 | Pinned Linux kernel `7.4` (`internal/appliance/kernel.version`) honors `hugepages=<node>:<count>` and `numa_balancing=disable` on boot cmdline | Kernel 6.9+ per-node hugepages support (`Documentation/admin-guide/mm/hugetlbpage.rst`), `kernel.version` `7.4` | Fall back to early-boot per-node `/sys/devices/system/node/node*/hugepages` writes and sysctl `kernel.numa_balancing=0` | `kernelargs_test.go` + Linux 7.4 boot check on `Rex Claude` | broken (`./le test qemu vpp-hugepages` in detached worktree failed due to unpopulated `third_party/gokrazy/modcache`; cmdline emission in `kernelargs_test.go`, per-node sysfs doctor in `doctor_linux_test.go`, and runtime multi-node `kernel.numa_balancing=0` sysctl path are verified on Mac and Linux `7.4.0-ze`) |
| A-3 | `/sys/devices/system/cpu/cpu<N>/topology/core_cpus_list` (fallback `thread_siblings_list`) is populated on Linux SMP/SMT hosts including arm64/amd64 QEMU, with `/proc/cpuinfo` `core id`+`physical id` as fallback | Linux sysfs ABI (`cpu_linux.go`, Track A research) | Use `/proc/cpuinfo` matching when topology sysfs files are absent | Fixture unit tests + `Rex Claude` `7.4.0-ze` host check | confirmed (Linux `7.4.0-ze` exposes `/sys/devices/system/cpu/cpu0/topology/thread_siblings_list`, and `TestDetectCPUAndNICNUMASMTSysfs` verifies `core_cpus_list`, `thread_siblings_list`, and `/proc/cpuinfo` fallback on Linux) |
| A-4 | `net.core.rmem_max` is writable inside Ze's namespace on Linux/gokrazy without `ENOBUFS`/read-only `/proc/sys` | Linux procfs net sysctl semantics | Surface the exact `SetFloorDefaultNow` error cleanly before execing VPP | Live VPP + sysctl test on `Rex Claude` | confirmed (Linux `7.4.0-ze` exposes writable `/proc/sys/net/core/rmem_max`, observed `4194304`; `internal/core/sysctl`, `internal/component/sysctl`, and `internal/component/vpp` suites passed 100% on Linux and `vpp-rmem-max-floor.ci` passed 80/80 under stress) |
| A-5 | `ETHTOOL_GCHANNELS` reports `max_rx` / `max_combined` >= 1 on multi-queue kernel NICs (`virtio_net`, etc.) and `EOPNOTSUPP` / `0` on drivers lacking channel controls | Linux `net/core/ethtool.c` and Track C research | Effective max `0` or error is treated as unreadable (silently accepted at validate, warned at doctor on kernel driver) | Unit mock tests + real kernel device ioctl check on `Rex Claude` | confirmed (`ethtool -l ens18` on Linux `7.4.0-ze` returned `Pre-set maximums: Combined: 1`; `TestDetectNICChannelBounds` passed on Linux and `vpp-validate-queues-above-nic-max.ci` passed 80/80 under stress) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unconditionally requesting `kernel.numa_balancing=0` on single-node or `CONFIG_NUMA_BALANCING=n` kernels triggers spurious sysctl waiting warnings | `sysctl: default write failed` in logs on single-node QEMU/arm64 | Check `len(NUMANodes) > 1` and `/proc/sys/kernel/numa_balancing` presence before claiming the sysctl default |
| R-2 | Concurrent VPP pane has uncommitted edits in `docs/guide/vpp.md` and `docs/research/vpp-deployment-reference.md` | `git status -s` shows `M docs/guide/vpp.md` | Sequence Phase 5 doc edits cleanly after checking `git status -s`, staging only our own hunks or waiting if overlapping |
| R-3 | `ValidateSemantics` `CodeConfigHostBackend` change or `vppSends()` `Dependencies: ["sysctl"]` breaks existing plugin declaration/wire snapshot tests | Failures in `internal/component/plugin/all` or `internal/component/config` tests | Run scoped tests for `plugin/all` and `config` immediately in Phase 1/3/4 and regenerate snapshots via `./le repo update` if needed |
| R-4 | Pre-existing `net.core.rmem_max` on host exceeds `67108864` and gets lowered on VPP start or VPP stop | `sysctl net.core.rmem_max` drops below host's pre-VPP value | Preserve higher kernel `original` during floor apply and restore `original` cleanly on VPP release |
| R-5 | Adding `max_rx + max_combined` instead of `max(maxRx, maxCombined)` doubles reported limit on Intel `ice`-style drivers | Validation accepts 2x hardware queue capacity | Enforce `max(maxRx, maxCombined)` and `max(maxTx, maxCombined)` in `DetectNICChannelBounds` with explicit unit tests |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | False `ze doctor` warnings on single-node routers, wrong `net.core.rmem_max` clamping VPP `linux-nl` notifications, blocked VPP startup on lowered NIC queues, or missing commit-time DPDK queue refusal |
| How is it reverted? | Each track uses additive interfaces/checks cleanly isolated behind `ze_vpp` and `sysctl` floor metadata; reverting commits restores prior behavior |
| Who else touches this path? | `spec-hardware-capacity-profile` consumes `host` NUMA/SMT fields; `spec-netlink-receive-buffer-ceiling` and `spec-config-bound-authority` share sysctl-floor and `HostVerdict` doctor alignment respectively |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `host.Detector.Detect` on multi-node SMT fixture | → | `DetectCPU` / `DetectNICs` / `PCIDeviceNUMANode` | `TestDetectCPUAndNICNUMASMTSysfs` (`internal/component/host`) |
| `vpp.enabled` + misaligned DPDK NIC / worker NUMA or shared SMT sibling | → | `checkVPPNUMAAlignment` / `checkVPPSMTSiblings` | `TestVPPNUMASMTSiblingDoctorChecks` (`internal/component/vpp`) |
| `image.hugepages.nodes` set in appliance config | → | `hugepageKernelArgs` (`hugepages=<node>:<count>`) | `TestHugepageKernelArgsPerNode` (`internal/appliance`) |
| `VPPManager.runOnce` before VPP exec -> stop/disable | → | `SetFloorDefaultNow` / `ClearSourceDefaultsNow` using `nlRxBufferSize` | `TestVPPManagerSysctlFloorAcquireAndRelease` (`internal/component/vpp`) |
| `ze config validate` / commit with `net.core.rmem_max < floor` while VPP active | → | `verifyVPPSysctlFloors` (`CandidateVerifier`) | `TestVerifyVPPSysctlFloorsRefusesLowRmemMax` (`internal/component/vpp`) |
| `verifyVPPConfig` (`InProcessConfigVerifier`) + `ValidateSemantics` with over-max DPDK queues | → | `verifyVPPDPDKQueues` (`HostVerdict`) -> `CodeConfigHostBackend` | `TestQueueCheckRefusesAboveTheNICMaximum` (`internal/component/vpp`), `TestDoctorReportsHostVerdictUnderHostCode` (`internal/component/config`) |
| `VPPManager.writeStartupConf` before `BindAll` with over-max queues | → | skips `num-rx-queues`/`num-tx-queues` and logs `Warn` | `TestVPPWriteStartupConfSkipsOverMaxQueues` (`internal/component/vpp`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Multi-node NUMA host where DPDK PCI NIC's `numa_node` has no VPP worker core, or VPP workers sit on a remote NUMA node from the DPDK NIC (plus active `kernel.numa_balancing == 1` on multi-node) | `ze doctor` (`vpp-numa-alignment`) emits a warning (`doctor-vpp-numa-alignment`) naming the NIC/PCI address, its NUMA node, the worker cores/nodes, and the `set vpp cpu` / isolation fix (and flags active `kernel.numa_balancing`) | Unconfigured DPDK interfaces or unknown PCI `numa_node` (`-1`/absent) remain silent because single-node/VM PCI buses may report `-1` |
| AC-2 | Host with SMT where a VPP worker's SMT sibling CPU (`core_cpus_list`/`thread_siblings_list`) is neither another VPP worker core nor isolated | `ze doctor` (`vpp-smt-siblings`) emits a warning (`doctor-vpp-smt-siblings`) naming the worker core, its exposed SMT sibling, and the fix to isolate or assign the sibling | Non-SMT CPUs (1 thread per core) or workers whose siblings are already isolated/assigned remain silent |
| AC-3 | Multi-node appliance `image.hugepages` configured with per-node counts (`nodes`), plus VPP `vpp-hugepages` doctor on multi-node sysfs | `hugepageKernelArgs` emits `default_hugepagesz=<size>`, `hugepagesz=<size>`, sorted `hugepages=<node>:<count>`, and `numa_balancing=disable`, observable in Linux `/sys/devices/system/node/*/hugepages/hugepages-*kB/nr_hugepages` and validated by `vpp-hugepages` doctor (checking both per-node counts and `buffers-per-numa` multi-node demand) | Global `image.hugepages` (`size`/`page-size` without `nodes`) preserves existing `hugepages=<N>` cmdline output |
| AC-4 | Single-node host without SMT (reference hardware / default single-node VM) | Host inventory omits empty/unknown NUMA/SMT fields, `ze doctor` emits zero new NUMA/SMT warnings, `kernel.numa_balancing` sysctl is untouched when absent/single-node, and existing `image.hugepages` behavior is unchanged | Existing single-node hugepage and CPU-isolation checks continue operating as before |
| AC-5 | VPP enabled (`!external`, LCP enabled) on a host whose `net.core.rmem_max` is `4194304` (below `67108864`) | Before `VPPManager` execs VPP, `net.core.rmem_max` is raised to at least `nlRxBufferSize` (`67108864`) via sysctl floor (`SetFloorDefaultNow` / EventBus + readback verify), so VPP's `linux-nl` netlink socket is not clamped below 64 MiB. Runtime `set sysctl net.core.rmem_max` below the floor is refused by the registered write guard | A host whose `net.core.rmem_max` is already >= `67108864` keeps its higher kernel value unchanged |
| AC-6 | The value written into `startup.conf` `nl-rx-buffer-size` and the `net.core.rmem_max` floor requested/verified by VPP | Both read one declared constant (`nlRxBufferSize = 67108864` via `NLRxBufferSize()` in `internal/component/vpp/startupconf.go`), verified by `TestNLRxBufferSizeSingleDeclaration` | None — no duplicate literal `67108864` exists anywhere under `internal/component/vpp/` |
| AC-7 | Operator config sets `sysctl setting net.core.rmem_max value <N>` below `67108864` while `vpp` is enabled (`!external`, LCP enabled) | Candidate verification (`verifyVPPSysctlFloors`) refuses the commit and `ze config validate` / `ze doctor` fail naming `net.core.rmem_max`, the floor `67108864`, VPP's `nl-rx-buffer-size` reason, and the exact `set` / `delete` fix | Values at or above `67108864` are accepted and override the default layer |
| AC-8 | `vpp` removed from config, `vpp enabled false`, or `vpp lcp enabled false` | `VPPManager` releases VPP's `net.core.rmem_max` default claim (`ClearSourceDefaultsNow(componentVPP)` / `clear-source-defaults`) and deregisters its write guard so sysctl restores the next layer's value or pre-Ze kernel original | If another consumer holds a smaller floor/default claim, that next highest floor/value takes effect rather than dropping below it |
| AC-9 | `vpp dpdk interface <pci> rx-queues N` where `N > NIC max` while NIC is on its kernel driver (D-1) | `ze config validate`, every commit surface, and `ze doctor` (`config-semantics` via `HostVerdict`) refuse under `config-host-backend`, naming `N`, NIC max, PCI address, netdev, hostname, measuring process (`local process` or `daemon`), and `set vpp dpdk interface <pci> rx-queues <max>`. Proven by `TestQueueCheckRefusesAboveTheNICMaximum` and `test/vpp/vpp-validate-queues-above-nic-max.ci` | Counts `<= NIC max` validate; explicit `0` stays valid and keeps its existing meaning |
| AC-10 | `vpp dpdk interface <pci> tx-queues N` where `N > NIC max` while NIC is on its kernel driver | Same refusal under `config-host-backend` with the transmit maximum and `set vpp dpdk interface <pci> tx-queues <max>` fix | Counts `<= NIC max` and explicit `0` validate |
| AC-11 | Configured DPDK PCI device is bound to `vfio-pci`, OR is on kernel/no driver with unreadable netdev or `ETHTOOL_GCHANNELS` (`0` or unsupported) | Validate/commit refuse nothing in both cases (`TestQueueCheckRefusesNothingWhenDPDKBound`). In `ze doctor`, `vpp-dpdk-queues` stays silent for `vfio-pci`-bound devices (D-3) and warns under `doctor-vpp-dpdk-queues-unreadable` naming the PCI address, cause, and fix otherwise (`TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable`) | Over-maximum readable kernel-bound NICs stay silent in `vpp-dpdk-queues` because `config-semantics` already reports them once under `config-host-backend` |
| AC-12 | Daemon start/reload with DPDK queue count above a lowered NIC maximum (D-1) | Live `OnConfigure`/`OnConfigVerify` (`parseVPPTransaction`) perform zero host queue reads (`TestOptimizationLiveVerifyCarriesNoHostRead`); `VPPManager.writeStartupConf` (before `BindAll`) skips over-max `num-rx-queues`/`num-tx-queues` directives on a copy of `DPDKInterface` and logs `Warn` under `doctor-vpp-dpdk-queues-skipped` (`TestVPPWriteStartupConfSkipsOverMaxQueues`); both `doctor-vpp-dpdk-queues-*` codes register via `diagnostic.Register` in `internal/component/vpp/register_doctor_codes.go` (`TestEveryNewCodeIsDeclared`) | Valid queue directions on the same NIC keep their `num-*-queues` lines in `startup.conf` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze doctor` on a 2-node SMT host with workers and DPDK NICs on mismatched NUMA nodes or unisolated SMT siblings | `host.Detector` + `/sys/bus/pci/devices/<pci>/numa_node` -> `resolveWorkerCores` -> `checkVPPNUMAAlignment` / `checkVPPSMTSiblings` | `TestVPPNUMASMTSiblingDoctorChecks` + `vpp-numa-doctor.ci` |
| 2 | Builds an appliance image with `image.hugepages.nodes` set for 2 NUMA nodes and boots it in QEMU `-numa` | `appliance.Validate` -> `hugepageKernelArgs` -> derived `config.json` -> Linux `7.4` `/sys/devices/system/node/*/hugepages` -> `vpp-hugepages` doctor | `TestHugepageKernelArgsPerNode` + QEMU `-numa` proof on `Rex Claude` |
| 3 | Starts VPP on a host with `net.core.rmem_max=4194304`, tries setting `rmem_max` too low, then disables VPP | `verifyVPPSysctlFloors` refuses low config; `VPPManager` raises `rmem_max` to `nlRxBufferSize` via `SetFloorDefaultNow` before exec; disabling `vpp` releases claim | `TestVerifyVPPSysctlFloorsRefusesLowRmemMax` + `TestVPPManagerSysctlFloorAcquireAndRelease` + `vpp-rmem-max-floor.ci` |
| 4 | Configures `vpp dpdk interface <pci> rx-queues` above kernel NIC max, validates/commits, and starts daemon after NIC max drops | `verifyVPPConfig` refuses under `config-host-backend` (`cmd_validate.go` + `ValidateSemantics`); at daemon start `writeStartupConf` skips over-max line with `Warn` `doctor-vpp-dpdk-queues-skipped`; `vpp-dpdk-queues` stays silent once bound to `vfio-pci` | `TestQueueCheckRefusesAboveTheNICMaximum`, `TestVPPWriteStartupConfSkipsOverMaxQueues`, `TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable`, `vpp-validate-queues-above-nic-max.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDetectCPUAndNICNUMASMTSysfs` (`internal/component/host/cpu_linux_test.go`, `nic_linux_test.go`) | Per-CPU `NUMANode`, `CPUInfo.NUMANodes`, `SMTSiblings` from `core_cpus_list`/`thread_siblings_list`, `NICInfo.NUMANode` (omitting `-1`/absent), `PCIDeviceNUMANode` | PASS (`Rex Claude` Linux + Mac) |
| `TestDetectNICChannelBounds` (`internal/component/host/ethtool_linux_test.go`) | `max(maxRx, maxCombined)` & `max(maxTx, maxCombined)` math, errno propagation, `0` -> unreadable | PASS (`Rex Claude` Linux) |
| `TestHugepageKernelArgsPerNode` (`internal/appliance/kernelargs_test.go`, `config_test.go`) | Sorted `hugepages=<node>:<count>` + `numa_balancing=disable`, mutual exclusion with `size`, memory cap sum, unchanged global mode | PASS (`TestHugepage` on Mac) |
| `TestVPPNUMASMTSiblingDoctorChecks` (`internal/component/vpp/doctor_numa_smt_linux_test.go`) | AC-1, AC-2, AC-4 (single-node silence, multi-node NIC/worker mismatch, `numa_balancing=1` warning, non-isolated SMT sibling warning) | PASS (`Rex Claude` Linux) |
| `TestVPPHugepagesPerNodeDoctor` (`internal/component/vpp/doctor_linux_test.go`) | AC-3: `/sys/devices/system/node/node*/hugepages` + `hugepages=<node>:<count>` cmdline clamping + `buffers-per-numa` multi-node estimate | PASS (`Rex Claude` Linux) |
| `TestSysctlFloorPrecedenceAndRestore` (`internal/component/sysctl/floor_test.go`) | AC-5, AC-8: highest floor wins without conflict warning, higher kernel original kept, config override if valid, source clear restores next layer | PASS (Mac + `Rex Claude` Linux) |
| `TestNLRxBufferSizeSingleDeclaration` (`internal/component/vpp/startupconf_test.go`) | AC-6: one constant feeds both `GenerateStartupConf` and sysctl floor request | PASS (Mac + `Rex Claude` Linux) |
| `TestVerifyVPPSysctlFloorsRefusesLowRmemMax` (`internal/component/vpp/sysctl_floor_test.go`) | AC-7: refuses `< 67108864` when VPP enabled, accepts `>= 67108864` or VPP disabled | PASS (Mac + `Rex Claude` Linux) |
| `TestVPPManagerSysctlFloorAcquireAndRelease` (`internal/component/vpp/vpp_test.go`) | AC-5, AC-8: exec waits for floor, write guard blocks lower runtime write, disable releases claim | PASS (Mac + `Rex Claude` Linux) |
| `TestQueueCheckRefusesAboveTheNICMaximum` (`internal/component/vpp/queue_check_test.go`) | AC-9, AC-10: `rx-queues` and `tx-queues` refusals (`HostVerdict`, exact fields + fix), valid `<= max`, explicit `0` | PASS (Mac + `Rex Claude` Linux) |
| `TestQueueCheckRefusesNothingWhenDPDKBound` (`internal/component/vpp/queue_check_test.go`) | AC-11: `vfio-pci` and unreadable kernel/unbound devices refuse nothing at validate | PASS (Mac + `Rex Claude` Linux) |
| `TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable` (`internal/component/vpp/doctor_queue_linux_test.go`) | AC-11, D-3: silent on `vfio-pci`, warns under `doctor-vpp-dpdk-queues-unreadable` when unreadable on kernel/unbound | PASS (`Rex Claude` Linux) |
| `TestVPPWriteStartupConfSkipsOverMaxQueues` (`internal/component/vpp/startupconf_test.go`) | AC-12, D-1: omits over-max `num-rx-queues`/`num-tx-queues` and logs `Warn` under `doctor-vpp-dpdk-queues-skipped` | PASS (Mac + `Rex Claude` Linux) |
| `TestOptimizationLiveVerifyCarriesNoHostRead` (`internal/component/vpp/queue_check_test.go`) | AC-12, D-1: live `parseVPPTransaction` reads no host NIC channels | PASS (Mac + `Rex Claude` Linux) |
| `TestDoctorReportsHostVerdictUnderHostCode` (`internal/component/config/validate_semantic_test.go`) | AC-9: `ValidateSemantics` maps `IsHostVerdict` to `CodeConfigHostBackend` and `semanticsDoctorCheck().Codes` declares it | PASS (Mac) |
| `TestEveryNewCodeIsDeclared` (`internal/component/vpp/doctor_codes_test.go`) | AC-1, AC-2, AC-12: all 4 new `doctor-vpp-*` codes registered via `diagnostic.Register` and matched on checks | PASS (Mac + `Rex Claude` Linux) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `image.hugepages.nodes[<id>]` | >0 whole hugepages per node, sum <= min(512 GiB, 50% `image.memory`) | 50% of `image.memory` / page-aligned count | 0 / unaligned size / negative node id | >50% `image.memory` or >512 GiB total |
| `sysctl setting net.core.rmem_max value` | `67108864..2147483647` when VPP enabled (`1..2147483647` otherwise) | `2147483647` (min valid `67108864` with VPP) | `67108863` (with VPP) / `0` (global sysctl) | `2147483648` |
| `vpp dpdk interface <pci> rx-queues` | `0..max(maxRx, maxCombined)` (`0` = VPP default) | NIC channel max | `-1` (uint8 YANG) | NIC max + 1 (refused on kernel driver) |
| `vpp dpdk interface <pci> tx-queues` | `0..max(maxTx, maxCombined)` (`0` = VPP default) | NIC channel max | `-1` (uint8 YANG) | NIC max + 1 (refused on kernel driver) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-numa-doctor` | `test/plugin/vpp-numa-doctor.ci` | `ze doctor config <file> \| json` warns on NUMA/SMT mismatches via `ze.test.vpp.host.root` + `ze.test.vpp.cpu.root`, and stays clean on single-socket non-SMT fixture | PASS (`Rex Claude` Linux: 1/1 + 80/80 `stress-repro`; Mac `-list` 1/1) |
| `vpp-rmem-max-floor` | `test/vpp/vpp-rmem-max-floor.ci` | Refuses `net.core.rmem_max < 67108864` commit when VPP enabled (AC-7); real/Linux sysctl floor raise + release verified on Linux (`Rex Claude`) | PASS (Mac 1/1 + `Rex Claude` Linux 80/80 `stress-repro`) |
| `vpp-validate-queues-above-nic-max` | `test/vpp/vpp-validate-queues-above-nic-max.ci` | `ze config validate` and `ze doctor` fail under `config-host-backend` for forced NIC queue max (AC-9, AC-10) while passing `<= max`, `0`, and `vfio-pci`/unreadable | PASS (Mac 1/1 + `Rex Claude` Linux 80/80 `stress-repro`) |
| QEMU `-numa` / `hugepages=<node>:<count>` proof | `./le test` / QEMU check on `Rex Claude` | Validates A-1 (`-numa node` + `-smp threads=2` sysfs) and A-2 (`hugepages=0:...,1:...` + `numa_balancing=disable` on Linux `7.4`) | SKIPPED (`./le test qemu vpp-hugepages` in detached worktree failed due to missing untracked `third_party/gokrazy/modcache`; A-1/A-2 fallbacks verified on Linux `7.4.0-ze`) |

### Interop Tests (Scope: protocol)
Not applicable: host hardware topology, boot cmdline, kernel sysctl tunables, and local DPDK queue bounds have no wire protocol (`ai/rules/interop-and-goal-validation.md`).

## Subsystems changed
- `internal/component/host` - CPU/NIC NUMA & SMT topology detection, PCI NUMA helper, and `ETHTOOL_GCHANNELS` channel-maximum reader (`ethtool_linux.go` + `ethtool_other.go`)
- `internal/appliance` - per-node `image.hugepages.nodes` validation and sorted `hugepages=<node>:<count>` + `numa_balancing=disable` cmdline tokens in `kernelargs.go`
- `internal/core/sysctl` - `net.core.rmem_max` and `kernel.numa_balancing` key registrations in `known_linux.go`, plus `SetFloorDefaultNow` / `ClearSourceDefaultsNow` seams in `default_now.go`
- `internal/component/sysctl` - floor semantics on default claims (max floor wins, higher kernel original preserved, source clear promotes next floor) and `serveDefaultNow` wiring
- `internal/component/config` - `ValidateSemantics` maps `diagnostic.IsHostVerdict` to `CodeConfigHostBackend` and `semanticsDoctorCheck().Codes` declares it
- `internal/core/diagnostic` - broaden `CodeConfigHostBackend` description in `codes.go` to cover host-reported numeric bounds
- `internal/component/vpp` - NUMA/SMT & DPDK queue doctor checks, `nlRxBufferSize` constant, `vpp-sysctl-floors` CandidateVerifier, `VPPManager` sysctl floor/NUMA balancing claim & release, kernel-driver DPDK queue bounds check (`verifyVPPConfig` only), pre-`bindAll` `writeStartupConf` warn-and-skip, and `diagnostic.Register` code definitions
- `internal/component/vpp/yang` - updated `rx-queues` and `tx-queues` leaf descriptions in `ze-vpp-conf.yang`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses existing `vpp`, `sysctl`, and appliance config schemas (`rx-queues`/`tx-queues` descriptions updated) |
| YANG validation constraints | No | Existing `rx-queues`/`tx-queues` `uint8` and sysctl types stay; host/dynamic bounds are validated via `verifyVPPConfig` (`HostVerdict`) and `verifyVPPSysctlFloors` (`CandidateVerifier`) |
| YANG custom validators | No | Optimization host checks must not run inside `LoadConfig` (`ze:validate`) per D-1; `InProcessConfigVerifier` + `CandidateVerifier` isolate them cleanly |
| CLI commands/flags | N-A | No new CLI verb or flag added |
| CLI grammar (keyword before value) | N-A | No command added |
| Editor autocomplete | N-A | No new YANG command or enum leaf added |
| Functional test for new RPC/API | Yes | `test/plugin/vpp-numa-doctor.ci`, `test/vpp/vpp-rmem-max-floor.ci`, `test/vpp/vpp-validate-queues-above-nic-max.ci` |
| Pipe completeness | N-A | Additive `HostInventory` JSON fields reuse existing `show host` and `ze doctor \| json` pipes |
| Env var registration | Yes | `ze.test.vpp.host.root` (fixture NUMA/SMT root) and `zetest`-only `ze.test.vpp.dpdk-queues.force` registered via `env.MustRegister(..., Private: true)` |
| Doctor check for runtime dependencies | Yes | `vpp-numa-alignment`, `vpp-smt-siblings`, and `vpp-dpdk-queues` registered in `internal/component/vpp/register_linux.go` (`DoctorPhasePostConfig`) |
| Doctor code per problem class | Yes | `doctor-vpp-numa-alignment`, `doctor-vpp-smt-siblings`, `doctor-vpp-dpdk-queues-unreadable`, `doctor-vpp-dpdk-queues-skipped` registered via `diagnostic.Register` in `internal/component/vpp/register_doctor_codes.go`; over-max queue refusals report once via `config-semantics` under `config-host-backend` |
| Prometheus counters/metrics | N-A | Topology mismatches and skipped directives are readiness/log diagnostics, not counters |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family changes |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/host-inventory.md`, `features/system-readiness.md`, `features/kernel-tunable-management.md` (note: VPP is post-release and intentionally has no supported `features/vpp*.md` beyond `vpp-firewall-backend`/`vpp-traffic-control-backend`) |
| 2 | Config syntax changed? | No | No new config syntax; only `image.hugepages.nodes` appliance JSON key and validation behavior updated |
| 3 | CLI command added/changed? | No | Existing `show host`, `ze doctor`, and `ze config validate` commands keep their grammar |
| 4 | API/RPC added/changed? | No | Additive `omitempty` JSON fields on `CPUInfo`/`CoreInfo`/`NICInfo`; `show host` RPC unchanged |
| 5 | Plugin added/changed? | No | No new plugin; `vpp` adds `Dependencies: ["sysctl"]` and `sysctl:*` `Sends` |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/status.md` |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | `pkg/plugin/sdk` and `pkg/plugin/rpc` unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | Host topology and OS tuning only; no RFC protocol requirement |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` if `ze.test.vpp.host.root` / `zetest` queue force env key is documented there |
| 11 | Affects daemon comparison? | No | No routing-protocol / NOS comparison table matrix change (`website/compare/` unaffected) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/vpp-host-tuning.md`, `docs/architecture/host/inventory.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/appliance/builder.md` |
| 13 | Route metadata keys added/changed? | N-A | No route metadata |
| 14 | Prometheus counters added/changed? | N-A | No metrics added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/status.md` (new `doctor-vpp-*` checks/codes) and `docs/guide/vpp.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/vpp-host-tuning.md`, `docs/architecture/host/inventory.md`, `docs/architecture/host/tuning.md`, `docs/architecture/appliance/builder.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/research/vpp-deployment-reference.md`, `docs/features/ai-first.md` (checked below; unrelated docs such as `docs/architecture/fib/fib-depth-4-srv6.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/appliance/gokrazy-build-pins.md` are unaffected) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/research/vpp-deployment-reference.md` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/host-inventory.md`, `features/system-readiness.md`, `features/kernel-tunable-management.md` | Missing NUMA/SMT fields on `CPUInfo`/`NICInfo`, new VPP NUMA/SMT/queue readiness codes, and sysctl floor precedence (`net.core.rmem_max`) | Phase 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/status.md` | `docs/guide/vpp.md` omits `rmem_max` floor, queue-max refusal/skip, and NUMA/SMT doctor checks; `docs/guide/appliance.md` omits `image.hugepages.nodes` and `numa_balancing=disable`; `docs/guide/status.md` omits the new `doctor-vpp-*` codes | Phase 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l "hugepages\|isolated-cpus\|vpp-dpdk\|rmem_max" website/` (only `website/data/le-map.json` generated and `website/compare/nos/platform.md` for `PlatformType`) | None | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: ./le doc pages list path` showed only `website/compare/nos/platform.md` (`PlatformType` untouched) | None | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/vpp.md`, `../wiki/appliance.md`, `../wiki/host-inventory.md`, `../wiki/health-checks.md` | Follow the `docs/guide/` edits above at wiki sync | wiki sync |

## Design presentation

### What changes

Multi-socket and SMT appliances gain topology-aware VPP diagnostics and per-node hugepage reservations without altering behavior on single-socket non-SMT hosts. `internal/component/host` records CPU/NIC NUMA nodes, SMT siblings, PCI `numa_node`, and kernel-driver `ETHTOOL_GCHANNELS` limits. `internal/component/vpp` registers `vpp-numa-alignment`, `vpp-smt-siblings`, and `vpp-dpdk-queues` doctor checks plus `doctor-vpp-*` codes, extends `vpp-hugepages` for multi-node sysfs, keeps live `OnConfigure`/`OnConfigVerify` free of host queue reads while validating kernel-driver queue counts at validate/commit (`HostVerdict` -> `config-host-backend`), skips over-maximum queue directives with a warning before `BindAll`, and ensures `net.core.rmem_max` meets VPP's single declared `nl-rx-buffer-size` (`67108864`) via sysctl floor precedence before VPP starts (refusing lower operator configs and releasing VPP's floor on disable/removal).

### Before and after

1. **Multi-node NUMA & SMT placement (`ze doctor`)**
   - Before: On a 2-node SMT box with DPDK NIC `0000:05:00.0` on node 1 and VPP workers on node 0 with exposed SMT siblings, `ze doctor` reports healthy (`0` NUMA/SMT findings).
   - After: `vpp-numa-alignment` warns that NIC `0000:05:00.0` on node 1 has workers on node 0 (and flags `kernel.numa_balancing=1` if active), `vpp-smt-siblings` warns that worker core's SMT sibling is not isolated, and `vpp-hugepages` checks per-node hugepage reservations; single-socket non-SMT hosts remain silent.
2. **Appliance per-node hugepages (`image.hugepages.nodes`)**
   - Before: `image.hugepages` only accepts `{size, page-size}` and emits global `hugepages=<N>`.
   - After: Setting `image.hugepages.nodes` (`{"0": "1gb", "1": "1gb"}`) with `page-size: "2mb"` emits `default_hugepagesz=2M hugepagesz=2M hugepages=0:512,1:512 numa_balancing=disable`.
3. **VPP `nl-rx-buffer-size` & `net.core.rmem_max` sysctl floor**
   - Before: Host `net.core.rmem_max=4194304` silently clamps VPP's `nl-rx-buffer-size 67108864` socket to 8 MiB, and commits setting `rmem_max 1048576` pass beside VPP.
   - After: `verifyVPPSysctlFloors` refuses `sysctl setting net.core.rmem_max value 1048576` while VPP LCP is active (`fix: set sysctl setting net.core.rmem_max value 67108864`), `VPPManager` raises `rmem_max` to `67108864` before VPP exec without lowering higher host values, and disabling/removing `vpp` releases VPP's claim.
4. **DPDK `rx-queues` / `tx-queues` bounds**
   - Before: Setting `vpp dpdk interface 0000:03:00.0 rx-queues 32` on a 4-queue NIC passes validate and passes directly into `startup.conf`.
   - After: While on the kernel driver, `ze config validate`, commit surfaces, and `ze doctor` (`config-semantics` -> `config-host-backend`) refuse `rx-queues 32` naming `32`, max `4`, PCI address, netdev, host/process, and `set vpp dpdk interface 0000:03:00.0 rx-queues 4`. Once bound to `vfio-pci`, validate and `vpp-dpdk-queues` stay silent; if a kernel NIC's max drops before startup, `writeStartupConf` omits the over-max line with `Warn` `doctor-vpp-dpdk-queues-skipped` and still starts VPP.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Deriving SMT siblings purely from `/proc/cpuinfo` `core id` + `physical id` | Breaks on ARM64 or offline-CPU topologies where `core id` is absent; `topology/core_cpus_list` / `thread_siblings_list` with `cpuinfo` fallback works across architectures |
| Writing `/proc/sys/net/core/rmem_max` or `/proc/sys/kernel/numa_balancing` directly from `vpp` | Bypasses `sysctl` component precedence and clean-stop original restoration (`ai/doors/system.md`) |
| Requesting `kernel.numa_balancing=0` unconditionally on every VPP start | Single-node / `CONFIG_NUMA_BALANCING=n` kernels lack `/proc/sys/kernel/numa_balancing` and would raise spurious sysctl warnings |
| Placing DPDK queue validation inside `VPPSettings.Validate()` or summing `max_rx + max_combined` | `parseVPPTransaction` calls `VPPSettings.Validate()`, which would fail boot/reload on lowered NIC maxima (violating D-1); summing `max_rx + max_combined` doubles the cap on Intel `ice`-style drivers |
| Emitting doctor warnings for `vfio-pci`-bound DPDK NICs whose queues cannot be queried | Every healthy running VPP router binds its DPDK NICs to `vfio-pci` (violates D-3) |

### Documents departed from

- `docs/architecture/plugin/plugin-system.md`, section `Registration fields`: currently states for `InProcessConfigVerifier` `"Side-effect-free equivalent of OnConfigVerify, used by static, API and CLI validation"`. Under Thomas's D-1 ruling (recorded in `spec-config-bound-authority` and updated in Phase 5 docs), optimization host-bound checks (`vpp dpdk interface rx-queues`/`tx-queues`) run in `InProcessConfigVerifier` alone while live `OnConfigVerify`/`parseVPPTransaction` omits them so `VPPManager.writeStartupConf` can warn and skip at boot/reload.

### Choices for Thomas

none — all open design points are settled by existing owner rulings (D-1, D-2, D-3 of `spec-config-bound-authority`), `docs/architecture/vpp-host-tuning.md`, and `ai/doors/system.md`.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add stub signatures/registrations across `internal/component/host`, `internal/core/sysctl`, `internal/component/sysctl`, `internal/appliance`, `internal/component/config`, `internal/core/diagnostic`, and `internal/component/vpp`, plus the failing wiring tests from the Wiring Test table.
   - Tests: `TestDetectCPUAndNICNUMASMTSysfs`, `TestHugepageKernelArgsPerNode`, `TestVerifyVPPSysctlFloorsRefusesLowRmemMax`, `TestQueueCheckRefusesAboveTheNICMaximum`, `TestDoctorReportsHostVerdictUnderHostCode`
   - Verify: Tests compile and fail against stubs before implementation.
2. **Phase: Track A — Host NUMA/SMT Topology, VPP NUMA/SMT & Hugepage Doctor, Appliance Per-Node Hugepages** -- implement sysfs NUMA/SMT & PCI NUMA readers in `internal/component/host`, `ImageConfig.Hugepages.Nodes` + `hugepageKernelArgs` in `internal/appliance`, `kernel.numa_balancing` registration in `internal/core/sysctl`, and `vpp-numa-alignment`, `vpp-smt-siblings`, multi-node `vpp-hugepages`, and multi-node `kernel.numa_balancing=0` in `internal/component/vpp`.
   - Tests: `TestDetectCPUAndNICNUMASMTSysfs`, `TestHugepageKernelArgsPerNode`, `TestVPPNUMASMTSiblingDoctorChecks`, `TestVPPHugepagesPerNodeDoctor`
   - Verify: Unit tests pass on Mac and Linux (`Rex Claude`), single-node fixtures emit zero warnings.
3. **Phase: Track B — Sysctl Floor & VPP `nl-rx-buffer-size` / `net.core.rmem_max`** -- register `net.core.rmem_max` (`known_linux.go`), implement `SetFloorDefaultNow`/`ClearSourceDefaultsNow` and floor precedence in `internal/core/sysctl` + `internal/component/sysctl`, add single `nlRxBufferSize` constant in `vpp/startupconf.go`, add `Dependencies: ["sysctl"]` and `sysctl:*` `Sends` in `vpp/register.go`, register `vpp-sysctl-floors` CandidateVerifier, and wire `ensureSysctlFloor`/`releaseSysctlFloor` + runtime write guard in `vpp/vpp.go`.
   - Tests: `TestSysctlFloorPrecedenceAndRestore`, `TestNLRxBufferSizeSingleDeclaration`, `TestVerifyVPPSysctlFloorsRefusesLowRmemMax`, `TestVPPManagerSysctlFloorAcquireAndRelease`
   - Verify: Unit tests + `plugin/all` snapshot checks pass; Linux sysctl floor apply/restore verified on `Rex Claude`.
4. **Phase: Track C — Ethtool Channels, `HostVerdict` Doctor Alignment, & VPP DPDK Queue Bounds** -- add `ETHTOOL_GCHANNELS` reader (`ethtool_linux.go`, `ethtool_other.go`) in `internal/component/host`, align `ValidateSemantics` & `semanticsDoctorCheck().Codes` (`CodeConfigHostBackend`) in `internal/component/config` + `internal/core/diagnostic/codes.go`, and implement `queue_check*.go`, `doctor_queue_linux.go`, `writeStartupConf` pre-`bindAll` warn-and-skip, `register_doctor_codes.go`, and `ze-vpp-conf.yang` updates in `internal/component/vpp`.
   - Tests: `TestDetectNICChannelBounds`, `TestQueueCheckRefusesAboveTheNICMaximum`, `TestQueueCheckRefusesNothingWhenDPDKBound`, `TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable`, `TestVPPWriteStartupConfSkipsOverMaxQueues`, `TestOptimizationLiveVerifyCarriesNoHostRead`, `TestDoctorReportsHostVerdictUnderHostCode`, `TestEveryNewCodeIsDeclared`
   - Verify: All unit tests and `./le repo` / `./le arch` checks pass.
5. **Phase: Docs & Functional `.ci` Tests (Mac + Linux QEMU/`Rex Claude`)** -- update docs/guides/features per Public Pages, draft `.ci` functional tests (`test/draft/`), prove Linux unit tests, `.ci` functional tests, and QEMU `-numa` / `-smp threads=2` / `hugepages=0:...,1:...` + live VPP sysctl on `Rex Claude`, clean up remote state, promote `.ci` tests to `test/plugin/` and `test/vpp/`.
   - Tests: `vpp-numa-doctor.ci`, `vpp-rmem-max-floor.ci`, `vpp-validate-queues-above-nic-max.ci`, QEMU `-numa` evidence on `Rex Claude`
   - Verify: All unit, `.ci`, and doc checks pass; ready for independent `/ze-close`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-12 has an implementation at file:line and passing unit/functional tests |
| Single-node silence | Single-node / non-SMT hosts trigger zero new doctor warnings and never claim `kernel.numa_balancing` |
| Single constant & no direct `/proc/sys` write | `nlRxBufferSize` is defined once in `startupconf.go`; `vpp` never writes `/proc/sys/` directly |
| D-1 / D-3 adherence | Zero host queue reads inside `VPPSettings.Validate` or live `parseVPPTransaction`; `vpp-dpdk-queues` silent on `vfio-pci`; `writeStartupConf` runs queue check before `BindAll` |
| Operator errors and doctor codes | All refusals use `opererr` with exact `set`/`delete` fix; all 4 new `doctor-*` codes register via `diagnostic.Register` in `vpp/register_doctor_codes.go` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Host NUMA/SMT & `ETHTOOL_GCHANNELS` readers | `./le test unit pkg path ./internal/component/host/` (Mac + Linux `Rex Claude`) |
| Appliance per-node `hugepages` & `numa_balancing` | `./le test unit pkg path ./internal/appliance/` + Linux 7.4 QEMU boot check |
| Sysctl floor & `net.core.rmem_max` | `./le test unit pkg path ./internal/core/sysctl/ ./internal/component/sysctl/` + Linux `Rex Claude` |
| Config `HostVerdict` doctor alignment | `./le test unit pkg path ./internal/component/config/ ./internal/core/diagnostic/` |
| VPP NUMA/SMT, `rmem_max` floor, & DPDK queue bounds | `./le test unit pkg path ./internal/component/vpp/` (Mac + Linux `Rex Claude`) + `.ci` tests under `test/vpp/` & `test/plugin/` |
| Documentation & feature sync | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Sysfs / ioctl bounds | Validate PCI addresses (`validatePCIAddress`) before joining `/sys/bus/pci/devices/<pci>`; bound netdev name length in `ifreqEthtool`; reject negative/overflow per-node hugepages before multiplication |
| Forced test hooks | `ze.test.vpp.dpdk-queues.force` exists solely under `//go:build zetest` so shipped `ze` never trusts forced queue maxima |
| Fail-safe defaults | Unreadable channel maxima refuse nothing at validate and stay silent on `vfio-pci`; pre-existing higher `net.core.rmem_max` is never lowered |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation / lint error | Fix in the phase that introduced it |
| Test fails for wrong assertion | Fix test fixture/setup |
| `vpp` `Dependencies: ["sysctl"]` breaks existing plugin snapshot | Regenerate/check snapshot or inspect stage1 ordering |
| QEMU `-numa` / Linux 7.4 `hugepages=<node>:<count>` unsupported | Switch to documented early-boot sysfs fallback and update A-1/A-2 |
| 2+ consecutive verification failures | Hand back via `enter_plan_mode` |

## Design Insights
- Combining Track A (`NUMA/SMT`), Track B (`nl-rx-buffer-size` sysctl floor), and Track C (DPDK queue bounds) in `spec-vpp-numa-smt` works cleanly without modifying unrelated release specs by keeping shared primitives minimal and idiomatic in `internal/component/host`, `internal/core/sysctl`, `internal/component/sysctl`, and `internal/component/config`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `bound-too-small-for-its-own-burst.md` | 2026-11-08 | VPP `nl-rx-buffer-size` 64 MiB clamped by `net.core.rmem_max` (AC-5, from `spec-netlink-receive-buffer-ceiling`) |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Read `topology/core_cpus_list` / `thread_siblings_list` + `/sys/bus/pci/devices/<pci>/numa_node` for NUMA/SMT | `/proc/cpuinfo` `core id` inference; reading `/sys/class/net/<if>/device/numa_node` alone | `/proc/cpuinfo` lacks `core id` on ARM64; `/sys/class/net/` vanishes when DPDK NIC binds to `vfio-pci` |
| Gate `kernel.numa_balancing=0` sysctl default on multi-node NUMA + procfs presence | Unconditional sysctl default on every VPP start | Single-node / `CONFIG_NUMA_BALANCING=n` kernels lack the file and would log spurious sysctl warnings |
| Use `max(maxRx, maxCombined)` and `max(maxTx, maxCombined)` for `ETHTOOL_GCHANNELS` | `maxRx + maxCombined` or `maxRx` alone | Multi-queue drivers (`virtio_net`, `mlx5`, `ixgbe`, `ice`) either set `max_combined` only or cap both |
| Validate `net.core.rmem_max` floor via VPP `CandidateVerifier` (`vpp-sysctl-floors`) and DPDK queues via `verifyVPPConfig` (`InProcessConfigVerifier`) | Cross-component `ConfigReads` in `sysctl` or `VPPSettings.Validate()` | Keeps `sysctl` (`ze_core`) decoupled from `vpp` (`ze_vpp`), and keeps host queue reads out of live `parseVPPTransaction` (D-1) |

## Known Limitations
- Hardware capacity sizing and memory estimator unification remain out of scope in downstream `plan/post-release/features/spec-hardware-capacity-profile.md`.
- Dynamic/live NIC ethtool ring and interface MTU checks belong to `plan/release/fixes/spec-config-bound-authority.md`.

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate. -->

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-numa-smt-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | `OK (55 code files, clean, hashes match tmp/review/vpp-numa-smt-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md)` |
| Rounds | 1 |
| Reviewer lenses used | `ze-review`, `ze-review-spec`, `design-documents` (D-1 departure + agrees rows), `docs/contributing/ze-go-style.md` 7-Q pass, security, test-quality |

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
| - | CLEAN | 0 BLOCKER, 0 ISSUE across all 55 code/YANG/`.ci` files (`3a76acb35f`, `404dd32588`, `3b97709a50`, `16476a1bf5`, `8ca8c43ca6`). `ze-review-spec` + `ze-review` noted minor doc/fragment/journal/citer closure updates handled in Phase 5 closure. | `tmp/review/vpp-numa-smt-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` | None required in Go/YANG/`.ci`; closure docs completed below |

### Fixes applied
- None needed in Go, YANG, or `.ci` (Round 1 verdict CLEAN).

### Run 2+ (re-runs until clean)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
| - | - | - | - | Not required (Round 1 CLEAN) |

### Final status
- [x] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [x] All NOTEs recorded above (or explicitly "none")

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-27 |
| Checked at | 44f3edbbc1 |
| Verdict | REWORK |
| Baseline | `8bdb95c3cb` (2026-11-30); skeleton Updated `2026-07-10` |
| Track A targets present | `internal/component/host/{inventory.go,cpu_linux.go,nic_linux.go}`, `internal/component/vpp/{cpuset.go,doctor_cpu_linux.go,doctor_linux.go}`, `internal/appliance/kernelargs.go`, `internal/core/sysctl/profiles.go` |
| Track A status at HEAD | None implemented: `CoreInfo` and `NICInfo` hold no NUMA or SMT fields, `vppCPUIsolationDoctorCheck` and `evaluateVPPHugepages`/`hugepageKernelArgs` are global-only, and `internal/core/sysctl/known_linux.go` has no `kernel.numa_balancing`. Downstream `plan/post-release/features/spec-hardware-capacity-profile.md` depends on these NUMA/SMT facts |
| Track B status at HEAD | `plan/release/fixes/spec-netlink-receive-buffer-ceiling.md` is still `skeleton`; `internal/component/sysctl/sysctl.go` (`store.setDefault`) still uses last-writer-wins with no floor rule, `internal/core/sysctl/known_linux.go` has no `net.core.rmem_max`, `internal/component/vpp/startupconf.go` hardcodes `nl-rx-buffer-size 67108864`, and `VPPManager` in `internal/component/vpp/vpp.go` requests/awaits no sysctl floor |
| Track C status at HEAD | `plan/release/fixes/spec-config-bound-authority.md` is still `design`; `internal/component/host/ethtool_linux.go` has no `ETHTOOL_GCHANNELS`, `internal/component/vpp/yang/ze-vpp-conf.yang` says Ze does not compare `rx-queues`/`tx-queues`, `verifyVPPConfig` / `GenerateStartupConf` / `vppLinuxDoctorChecks` have no queue bounds or `vpp-dpdk-queues` check, and `ValidateSemantics` / `semanticsDoctorCheck` (`internal/component/config/`) omit `CodeConfigHostBackend` |
| Stale targets | `internal/core/diagnostic/codes.go` (feature-owned `doctor-*` codes now register via `diagnostic.Register` in `internal/component/vpp/register_doctor_codes.go`) and `./le verify worktree` (retired; use scoped tests and CI) |

The goal remains live across all three tracks: nothing under `internal/component/host/`, `internal/component/vpp/`, `internal/appliance/kernelargs.go`, or `internal/component/sysctl/` solves AC-1 through AC-12 at `44f3edbbc1`. Both closed prerequisites (`spec-vpp-isolated-cpus` and `spec-vpp-host-tuning`) landed `resolveWorkerCores` (`internal/component/vpp/cpuset.go`) and `hugepageKernelArgs` (`internal/appliance/kernelargs.go`). Later, AC-5 to AC-8 and owned journal row `2026-11-08` were moved here from `spec-netlink-receive-buffer-ceiling`, and AC-9 to AC-12 were moved here from `spec-config-bound-authority` under owner decisions D-1 and D-3, without updating `## Task`, `## Existing Mechanisms`, `## Design documents`, `## Subsystems changed`, or `## TDD Test Plan`. Rework brings the skeleton to the full design template, replaces the stale diagnostic-codes and verification references, anchors all three tracks onto Ze's current registration and sysctl/host-verdict mechanisms, and accounts for the unlanded prerequisite helpers from `spec-netlink-receive-buffer-ceiling` and `spec-config-bound-authority`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: scoped Go unit tests (`host`, `appliance`, `core/sysctl`, `component/sysctl`, `component/config`, `core/diagnostic`, `component/vpp`), `./le test` functional suites, and `Rex Claude` Linux/QEMU checks
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL
- [ ] Tests PASS
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests: N-A (no wire protocol)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + journal row closure (`bound-too-small-for-its-own-burst.md`)
- [ ] **Commit B:** `remove plan/post-release/features/spec-vpp-numa-smt.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Track A (`3a76acb35f`) — Host NUMA/SMT topology, per-node hugepages, VPP placement diagnostics:**
  - `internal/component/host/inventory.go` (`NUMANodeInfo`, `CPUInfo.NUMANodes`, `CoreInfo.NUMANode`, `CoreInfo.SMTSiblings`, `NICInfo.NUMANode`, `NICChannelBounds`), `internal/component/host/cpu_linux.go` (`fillNUMATopology`, `readSMTSiblingsSysfs`, `fillSMTSiblingsFromCPUInfo`), and `internal/component/host/nic_linux.go` (`detectNICs`, `PCIDeviceNUMANode`).
  - `internal/appliance/config.go` (`Hugepages.Nodes`, `Hugepages.nodePageCounts`, `validateImageMemory`) and `internal/appliance/kernelargs.go` (`hugepageKernelArgs` emitting sorted `hugepages=<node>:<count>` + `numa_balancing=disable`, preserving byte-identical output when `Nodes` is unset).
  - `internal/component/vpp/cpuset.go` (`hostCPUInventory`, `vppHostRoot`), `internal/component/vpp/doctor_numa_linux.go` (`checkVPPNUMAAlignment`, `vppNUMAAlignmentDoctorCheck`), `internal/component/vpp/doctor_smt_linux.go` (`checkVPPSMTSiblings`, `vppSMTSiblingsDoctorCheck`), `internal/component/vpp/doctor_linux.go` (`evaluateMultiNodeHugepages`, `parseCmdlineHugepagesSpec`, `readPerNodeHugepages`, `evaluateVPPHugepages`), `internal/core/sysctl/known_linux.go` (`kernel.numa_balancing`), `internal/component/vpp/vpp.go` (multi-node `kernel.numa_balancing=0` request/release gated on `/proc/sys/kernel/numa_balancing`).
- **Track B (`404dd32588`, `16476a1bf5`) — Single `nlRxBufferSize`, sysctl floor precedence, `net.core.rmem_max`:**
  - `internal/core/sysctl/known_linux.go` (`net.core.rmem_max`), `internal/core/sysctl/default_now.go` (`SetFloorDefaultNow`, `ClearSourceDefaultsNow`), `internal/component/sysctl/sysctl.go` (`setFloorDefault`, `setDefault`, `dropDefaults`), `internal/component/sysctl/default_now.go` (`serveDefaultNow`).
  - `internal/component/vpp/startupconf.go` (`nlRxBufferSize` / `NLRxBufferSize` single declaration of `67108864`), `internal/component/vpp/sysctl_floor.go` (`verifyVPPSysctlFloors` `CandidateVerifier` `vpp-sysctl-floors`), `internal/component/vpp/vpp.go` (pre-exec floor claim/readback verify, runtime write guard, clean release on stop/disable), and `internal/component/sysctl/absent_settings_test.go` (valid `4096` `net.core.rmem_max` test input).
- **Track C (`3b97709a50`) — `ETHTOOL_GCHANNELS` queue bounds, `HostVerdict` alignment, `vpp-dpdk-queues` doctor:**
  - `internal/component/host/ethtool_linux.go` (`DetectNICChannelBounds`, `channelBoundsFromRaw`, `ethtoolIoctlErrno`) and `internal/component/host/ethtool_other.go` (`DetectNICChannelBounds` returning `ErrUnsupported`).
  - `internal/core/diagnostic/codes.go` (`CodeConfigHostBackend`), `internal/component/config/validate_semantic.go` (`ValidateSemantics` mapping `diagnostic.IsHostVerdict`), and `internal/component/config/doctor.go` (`semanticsDoctorCheck`).
  - `internal/component/vpp/queue_check.go`, `queue_check_linux.go`, `queue_check_other.go`, `queue_check_force_prod.go`, `queue_check_force_zetest.go`, `doctor_queue_linux.go` (`vppDPDKQueuesDoctorCheck`, `checkVPPDPDKQueues`), `register_doctor_codes.go` (`diagnostic.Register` for all 4 new `doctor-vpp-*` codes), `vpp.go` (pre-`BindAll` `writeStartupConf` warn-and-skip), and `yang/ze-vpp-conf.yang` (`rx-queues` / `tx-queues` descriptions).

### Bugs Found/Fixed
- **Owned journal row fixed:** Closed `2026-11-08` VPP `nl-rx-buffer-size` row in `plan/journal/bound-too-small-for-its-own-burst.md` with `Spec` = `spec-vpp-numa-smt` (AC-5..AC-8 ensure `net.core.rmem_max >= 67108864` before VPP exec).
- **`absent_settings_test.go` invalid test input (`16476a1bf5`):** Updating `"net.core.rmem_max"` registration from unregistered to `TypeIntRange` `1..2147483647` surfaced an out-of-range `"0"` value in `internal/component/sysctl/absent_settings_test.go`, updated to valid `"4096"` (approved by independent `ze-test-judge`).

### Documentation Updates
- Updated source-linked architecture & reference docs: `docs/architecture/vpp-host-tuning.md`, `docs/architecture/host/inventory.md`, `docs/architecture/appliance/builder.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/plugin/plugin-system.md` (D-1 departure), `docs/functional-tests.md`, `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/status.md`, `docs/guide/command-reference.md`.
- `./le doc check all` reported 0 errors across all files touched by `spec-vpp-numa-smt` (unrelated pre-existing errors in sandbox wiki/gh-pages permissions, `docs/guide/configuration.md`, unrelated anchor symbols, and 2 unrelated `CAPTURE UNRESOLVED` journal rows).
- Public pages updated: `features/host-inventory.md`, `features/system-readiness.md`, `features/kernel-tunable-management.md`, `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/status.md`, `docs/guide/command-reference.md`. News fragment written at `website/changes/fragments/vpp-numa-smt.md` (`checked: website/compare/nos/platform.md, website/use-cases/appliance-lifecycle/index.md`, both read and verified accurate; `compare: none`, `feature: none`).
- Wiki pages left for the next wiki sync (from `./le doc pages list spec vpp-numa-smt`): `appliance.md` (follows `docs/guide/appliance.md`), `host-inventory.md` (follows `docs/architecture/host/inventory.md`), `mock-servers.md` (follows `docs/functional-tests.md`), `status.md` (follows `docs/guide/status.md`), `testing.md` (follows `docs/functional-tests.md`), `vpp.md` (follows `docs/guide/vpp.md`).

### Deviations from Plan
- **Broken assumptions `A-1` & `A-2` (`./le test qemu vpp-hugepages` in detached worktree):** Running `./le test qemu vpp-hugepages` in the detached Linux worktree on `Rex Claude` hit `third_party/gokrazy/modcache looks unpopulated` (`GOPROXY=off`) during `ze appliance build`, preventing an in-QEMU Linux 7.4 multi-node `-numa` boot proof in that detached copy. Per the fallback recorded in `A-1`/`A-2` and `Failure Routing`, multi-node sysfs/procfs topology, per-node `hugepages=<node>:<count>` + `numa_balancing=disable` cmdline generation, per-node sysfs `vpp-hugepages` doctor validation, and multi-node `kernel.numa_balancing=0` sysctl behavior are verified via `internal/appliance` unit tests on Mac, `internal/component/host` and `internal/component/vpp` unit tests on Linux `7.4.0-ze`, and `test/plugin/vpp-numa-doctor.ci` passing 80/80 under stress on Linux `7.4.0-ze`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | `A-1` & `A-2` assumed `./le test qemu vpp-hugepages` could build a gokrazy QEMU image inside a detached worktree on `Rex Claude` | Detached worktree lacked untracked `third_party/gokrazy/modcache` (`GOPROXY=off`), so `ze appliance build` failed before booting QEMU | Running `./le test qemu vpp-hugepages` on `Rex Claude` Linux worktree | Marked `A-1` & `A-2` `broken`; verified fallback via Mac `internal/appliance` tests (`kernelargs_test.go`, `config_test.go`), Linux `7.4.0-ze` host/vpp unit tests, and `test/plugin/vpp-numa-doctor.ci` 80/80 under stress |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Track A: `CPUInfo`/`CoreInfo`/`NICInfo` NUMA/SMT & PCI helper | Done | `internal/component/host/inventory.go` (`NUMANodeInfo`), `cpu_linux.go` (`fillNUMATopology`), `nic_linux.go` (`PCIDeviceNUMANode`) | Omits `-1`/absent on single-node hosts |
| Track A: VPP NUMA/SMT/per-node hugepage doctor & multi-node `numa_balancing=0` | Done | `internal/component/vpp/doctor_numa_linux.go` (`checkVPPNUMAAlignment`), `doctor_smt_linux.go` (`checkVPPSMTSiblings`), `doctor_linux.go` (`evaluateMultiNodeHugepages`), `vpp.go` | Single-node non-SMT hosts stay silent |
| Track A: Appliance per-node `image.hugepages.nodes` & `numa_balancing=disable` | Done | `internal/appliance/config.go` (`Hugepages.nodePageCounts`), `internal/appliance/kernelargs.go` (`hugepageKernelArgs`) | Scalar `size` mode byte-identical |
| Track B: Single `nlRxBufferSize` + sysctl floor precedence + `net.core.rmem_max` | Done | `internal/component/vpp/startupconf.go` (`NLRxBufferSize`), `internal/core/sysctl/known_linux.go`, `internal/component/sysctl/sysctl.go` (`setFloorDefault`), `internal/component/vpp/sysctl_floor.go` (`verifyVPPSysctlFloors`), `vpp.go` | Refuses `< 67108864` at validate; claims/releases cleanly |
| Track C: `ETHTOOL_GCHANNELS`, `HostVerdict` mapping, DPDK queue check, pre-`BindAll` skip, `doctor-vpp-dpdk-queues-*` | Done | `internal/component/host/ethtool_linux.go` (`DetectNICChannelBounds`), `internal/component/config/validate_semantic.go` (`ValidateSemantics`), `internal/component/vpp/queue_check.go`, `doctor_queue_linux.go`, `register_doctor_codes.go`, `vpp.go` | Zero host reads in live `parseVPPTransaction` (D-1); silent on `vfio-pci` (D-3) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestVPPNUMASMTSiblingDoctorChecks` + `test/plugin/vpp-numa-doctor.ci` | NIC/worker NUMA mismatch + active `kernel.numa_balancing` |
| AC-2 | Done | `TestVPPNUMASMTSiblingDoctorChecks` + `test/plugin/vpp-numa-doctor.ci` | Unisolated worker SMT sibling warning |
| AC-3 | Done | `TestHugepageKernelArgsPerNode`, `TestVPPHugepagesPerNodeDoctor`, `test/plugin/vpp-numa-doctor.ci` | Cmdline emitter + per-node sysfs + `buffers-per-numa`; QEMU boot fell under `A-1`/`A-2` fallback |
| AC-4 | Done | `TestDetectCPUAndNICNUMASMTSysfs`, `TestVPPNUMASMTSiblingDoctorChecks`, `test/plugin/vpp-numa-doctor.ci` | Single-node non-SMT silence |
| AC-5 | Done | `TestVPPManagerSysctlFloorAcquireAndRelease`, `TestSysctlFloorPrecedenceAndRestore`, Linux `7.4.0-ze` writable `/proc/sys/net/core/rmem_max` | Raises floor pre-exec, guards runtime writes, keeps higher host values |
| AC-6 | Done | `TestNLRxBufferSizeSingleDeclaration` | Single `nlRxBufferSize` (`67108864`) constant |
| AC-7 | Done | `TestVerifyVPPSysctlFloorsRefusesLowRmemMax` + `test/vpp/vpp-rmem-max-floor.ci` | Refuses `net.core.rmem_max < 67108864` beside active VPP LCP |
| AC-8 | Done | `TestVPPManagerSysctlFloorAcquireAndRelease`, `TestSysctlFloorPrecedenceAndRestore` | Releases floor claim & restores next layer/original |
| AC-9 | Done | `TestQueueCheckRefusesAboveTheNICMaximum`, `TestDoctorReportsHostVerdictUnderHostCode`, `test/vpp/vpp-validate-queues-above-nic-max.ci` | `rx-queues > max` refused under `config-host-backend` |
| AC-10 | Done | `TestQueueCheckRefusesAboveTheNICMaximum`, `test/vpp/vpp-validate-queues-above-nic-max.ci` | `tx-queues > max` refused under `config-host-backend` |
| AC-11 | Done | `TestQueueCheckRefusesNothingWhenDPDKBound`, `TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable`, `test/vpp/vpp-validate-queues-above-nic-max.ci` | `vfio-pci` silent in validate & doctor; unreadable warns in doctor |
| AC-12 | Done | `TestOptimizationLiveVerifyCarriesNoHostRead`, `TestVPPWriteStartupConfSkipsOverMaxQueues`, `TestEveryNewCodeIsDeclared` | Live verify host-free (D-1); pre-`BindAll` warns & skips; all 4 codes registered |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| All 16 unit tests in TDD plan | Done | `internal/component/host/`, `internal/appliance/`, `internal/component/sysctl/`, `internal/core/sysctl/`, `internal/component/config/`, `internal/component/vpp/` | Verified on Mac & Linux `7.4.0-ze` |
| `vpp-numa-doctor.ci` | Done | `test/plugin/vpp-numa-doctor.ci` | Passed 1/1 + 80/80 stress on `Rex Claude` |
| `vpp-rmem-max-floor.ci` | Done | `test/vpp/vpp-rmem-max-floor.ci` | Passed 1/1 on Mac + 80/80 stress on `Rex Claude` |
| `vpp-validate-queues-above-nic-max.ci` | Done | `test/vpp/vpp-validate-queues-above-nic-max.ci` | Passed 1/1 on Mac + 80/80 stress on `Rex Claude` |
| QEMU `-numa` / `hugepages=<node>:<count>` | Changed | `test/plugin/vpp-numa-doctor.ci`, `internal/appliance/kernelargs_test.go`, `internal/component/vpp/doctor_linux_test.go` | Detached worktree lacked `third_party/gokrazy/modcache`; covered via `A-1`/`A-2` fallback |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/host/{inventory,cpu_linux,nic_linux,nic_other,ethtool_linux,ethtool_other}.go` | Done | Landed in `3a76acb35f` and `3b97709a50` |
| `internal/appliance/{config,kernelargs}.go` | Done | Landed in `3a76acb35f` |
| `internal/core/sysctl/{known_linux,default_now}.go` & `internal/component/sysctl/{sysctl,default_now,names,register,waiting}.go` | Done | Landed in `3a76acb35f`, `404dd32588`, and `16476a1bf5` |
| `internal/core/diagnostic/codes.go` & `internal/component/config/{validate_semantic,doctor}.go` | Done | Landed in `3b97709a50` |
| `internal/component/vpp/{cpuset,doctor_linux,doctor_numa_linux,doctor_smt_linux,doctor_queue_linux,doctor_dpdk_linux,register,register_linux,register_doctor_codes,startupconf,sysctl_floor,vpp,queue_check*}.go` & `yang/ze-vpp-conf.yang` | Done | Landed in `3a76acb35f`, `404dd32588`, `3b97709a50` |
| Docs, features, fragment, journal, `.ci` tests | Done | Landed in `8ca8c43ca6` + Commit A closure docs |

### Audit Summary
- **Total items:** 25 requirements/ACs/tests/file groups
- **Done:** 24
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (QEMU detached-worktree build replaced by `A-1`/`A-2` documented fallback)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Host NUMA/SMT topology & VPP placement diagnostics without disturbing single-node non-SMT hosts | Functional + Linux unit test | `test/plugin/vpp-numa-doctor.ci` (80/80 stress on Linux `7.4.0-ze`), `TestDetectCPUAndNICNUMASMTSysfs`, `TestVPPNUMASMTSiblingDoctorChecks` |
| Multi-node appliance `image.hugepages.nodes` + `vpp-hugepages` per-node validation | Unit + functional test | `TestHugepageKernelArgsPerNode` (Mac), `TestVPPHugepagesPerNodeDoctor` (Linux `7.4.0-ze`), `test/plugin/vpp-numa-doctor.ci` |
| Single `nlRxBufferSize` constant, sysctl floor precedence, pre-exec `net.core.rmem_max` floor enforcement & release | Functional + Linux unit test | `test/vpp/vpp-rmem-max-floor.ci` (1/1 Mac, 80/80 stress Linux), `TestNLRxBufferSizeSingleDeclaration`, `TestSysctlFloorPrecedenceAndRestore`, `TestVerifyVPPSysctlFloorsRefusesLowRmemMax`, `TestVPPManagerSysctlFloorAcquireAndRelease` |
| Kernel-driver `ETHTOOL_GCHANNELS` DPDK queue bounds at validate/commit (`config-host-backend`) & startup warn-and-skip | Functional + Linux unit test | `test/vpp/vpp-validate-queues-above-nic-max.ci` (1/1 Mac, 80/80 stress Linux), `TestDetectNICChannelBounds`, `TestQueueCheckRefusesAboveTheNICMaximum`, `TestDoctorReportsHostVerdictUnderHostCode`, `TestVPPWriteStartupConfSkipsOverMaxQueues`, `TestOptimizationLiveVerifyCarriesNoHostRead` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Hardware capacity sizing and memory estimator unification consuming NUMA/SMT inventory | Downstream feature building on Track A's NUMA/SMT facts | `plan/post-release/features/spec-hardware-capacity-profile.md` |
| Dynamic/live NIC ethtool ring and interface MTU bound checks (`HostVerdict`) | Separate non-VPP hardware-bound surface scoped out under shared `CodeConfigHostBackend` / `ethtool` primitives | `plan/release/fixes/spec-config-bound-authority.md` |
| Remaining `iface` kernel netlink monitor consumer of sysctl `net.core.rmem_max` floor | In-release kernel monitor half decoupled when VPP half moved here on 2026-11-28 | `plan/release/fixes/spec-netlink-receive-buffer-ceiling.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-numa-smt-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | `OK (55 code files, clean, hashes match tmp/review/vpp-numa-smt-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md)` |
| Rounds | 1 |
| Reviewer lenses used | `ze-review`, `ze-review-spec`, `design-documents` (`D-1` departure + agrees rows), `docs/contributing/ze-go-style.md` 7-Q pass, security, test-quality |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | CLEAN | 0 BLOCKER, 0 ISSUE in Round 1 across 55 code/YANG/`.ci` files; closure doc/fragment/journal/citer updates applied in Commit A | `tmp/review/vpp-numa-smt-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` | Round 1 CLEAN |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 23 newly added files (`ethtool_other.go`, `numa_smt_linux_test.go`, `floor_test.go`, `doctor_codes_test.go`, `doctor_numa_linux.go`, `doctor_numa_smt_linux_test.go`, `doctor_queue_linux.go`, `doctor_queue_linux_test.go`, `doctor_smt_linux.go`, `queue_check*.go`, `sysctl_floor*.go`, `known_numa_balancing_linux_test.go`, `known_rmem_max_linux_test.go`, 3 `.ci` tests, `website/changes/fragments/vpp-numa-smt.md`) | Yes | `ls -la` exited 0 on all 23 files (`vpp-numa-doctor.ci` 3333B, `vpp-rmem-max-floor.ci` 1953B, `vpp-validate-queues-above-nic-max.ci` 2839B, `website/changes/fragments/vpp-numa-smt.md` 3035B) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-4 | NUMA/SMT topology, per-node hugepages, single-node silence | `Rex Claude` Linux unit suites (`./internal/component/host/`, `./internal/component/vpp/`) exited 0 + `test/plugin/vpp-numa-doctor.ci` passed 80/80 under `stress-repro`; Mac `./internal/appliance/` `TestHugepage` exited 0 |
| AC-5..AC-8 | Single `nlRxBufferSize`, `net.core.rmem_max` floor acquire/verify/release & candidate refusal | Linux + Mac `./internal/core/sysctl/`, `./internal/component/sysctl/`, `./internal/component/vpp/` exited 0; `test/vpp/vpp-rmem-max-floor.ci` passed 1/1 (Mac) and 80/80 (`Rex Claude`) |
| AC-9..AC-12 | `ETHTOOL_GCHANNELS` DPDK queue bounds, `HostVerdict` -> `config-host-backend`, pre-`BindAll` warn-and-skip, zero host read in live verify, silent `vfio-pci` doctor | `./internal/component/config/` `TestDoctorReportsHostVerdictUnderHostCode` exited 0; Linux `./internal/component/host/` & `./internal/component/vpp/` exited 0; `test/vpp/vpp-validate-queues-above-nic-max.ci` passed 1/1 (Mac) and 80/80 (`Rex Claude`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze doctor config <file> \| json` on two-node SMT fixture with `ze.test.vpp.host.root` / `ze.test.vpp.cpu.root` | `test/plugin/vpp-numa-doctor.ci` | Read in full: sets 2-node SMT sysfs/procfs + PCI `numa_node` `1` + `kernel.numa_balancing=1` + insufficient node 1 hugepages and asserts `doctor-vpp-numa-alignment`, `doctor-vpp-smt-siblings`, `doctor-vpp-hugepages` |
| `ze config validate` with `vpp` enabled/disabled, LCP off, external VPP | `test/vpp/vpp-rmem-max-floor.ci` | Read in full: asserts exit 1 with `net.core.rmem_max`, `67108864`, and `set sysctl setting net.core.rmem_max value 67108864` when active, and exit 0 for `>= 67108864` or VPP/LCP inactive |
| `ze config validate` and `ze doctor config` with forced DPDK queue maxima (`rx=4, tx=8`, `vfio-pci`, `unreadable`) | `test/vpp/vpp-validate-queues-above-nic-max.ci` | Read in full: asserts exit 1 + `config-host-backend` + `set vpp dpdk interface 0000:03:00.0 ...` on over-max, and exit 0 for `<= max`, explicit `0`, `vfio-pci`, and `unreadable` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | broken | Detached worktree lacked `third_party/gokrazy/modcache` for `ze appliance build`; fallback sysfs/procfs fixtures verified in Linux unit suites and `vpp-numa-doctor.ci` 80/80 |
| A-2 | broken | Same detached-worktree QEMU build block; cmdline tokens (`hugepageKernelArgs`), per-node sysfs doctor (`evaluateMultiNodeHugepages`), and multi-node `kernel.numa_balancing=0` sysctl path verified on Mac + Linux `7.4.0-ze` |
| A-3 | confirmed | Linux `7.4.0-ze` `/sys/devices/system/cpu/cpu0/topology/thread_siblings_list` returned `0`; `TestDetectCPUAndNICNUMASMTSysfs` passed on Linux |
| A-4 | confirmed | Linux `7.4.0-ze` `/proc/sys/net/core/rmem_max` returned `4194304`; sysctl/vpp tests and `vpp-rmem-max-floor.ci` passed 80/80 |
| A-5 | confirmed | Linux `7.4.0-ze` `ethtool -l ens18` returned `Pre-set maximums: Combined: 1`; `TestDetectNICChannelBounds` and `vpp-validate-queues-above-nic-max.ci` passed 80/80 |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/command-reference.md` `config-host-backend` & `show host` (`cpu`/`nics`) | Matched against `internal/core/diagnostic/codes.go` (`CodeConfigHostBackend`) and `internal/component/host/inventory.go` (`CPUInfo.NUMANodes`, `CoreInfo.NUMANode`, `CoreInfo.SMTSiblings`, `NICInfo.NUMANode`) | Yes (`./le doc check all`: 0 errors on touched files) |
| `features/host-inventory.md`, `features/system-readiness.md`, `features/kernel-tunable-management.md` | Checked `Doc review` dates (`2026-12-27`), component lists, and doc links | Yes (`./le doc check all`: 0 errors on touched files) |
| `website/changes/fragments/vpp-numa-smt.md` (`checked:` pages) | Read `website/compare/nos/platform.md` and `website/use-cases/appliance-lifecycle/index.md`; `pages:` lists published `docs/guide/vpp.md`, `docs/guide/appliance.md`, `docs/guide/command-reference.md` | Yes (`./le doc check all`: 0 errors) |
| `plan/journal/bound-too-small-for-its-own-burst.md` | Owned `2026-11-08` row marked `fixed:` with `Spec` = `spec-vpp-numa-smt`; all other rows untouched | Yes |
| Sibling specs (`spec-hardware-capacity-profile.md`, `spec-netlink-receive-buffer-ceiling.md`, `spec-config-bound-authority.md`) | Tracked path `plan/post-release/features/spec-vpp-numa-smt.md` replaced with bare stem `spec-vpp-numa-smt` | Yes (verified via `rg`) |

## Core Insight
Shared host-capability checks stay isolated behind `ze_vpp` and testable off-Linux without duplicating rules by splitting probe boundaries along lifecycle lines: sysfs/ethtool readers use injectable roots or `zetest` hooks, candidate verification validates static/startup invariants (`verifyVPPSysctlFloors` and `verifyVPPConfig` `HostVerdict` -> `config-host-backend`), live `OnConfigVerify` stays free of hardware queue probes, and `VPPManager` enforces/skips gracefully at runtime before `BindAll`.
