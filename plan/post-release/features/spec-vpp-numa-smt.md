# Spec: vpp-numa-smt

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| Depends | spec-vpp-isolated-cpus (closed 2026-09-07), spec-vpp-host-tuning (closed; no learned record exists, its decisions live in `docs/architecture/vpp-host-tuning.md` and its last text is `git show e98595ac4a^:plan/spec-vpp-host-tuning.md`). Depended on by `plan/post-release/features/spec-hardware-capacity-profile.md`, which needs the NUMA and SMT facts for its sizing |
| Phase | - |
| Updated | 2026-12-27 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file
2. `.claude/rules/planning.md`
3. `docs/architecture/vpp-host-tuning.md` - worker-core selection from the kernel-isolated set, built by spec-vpp-isolated-cpus (closed 2026-09-07)
4. `docs/architecture/vpp-host-tuning.md` - global hugepage reservation + the kernel-args assembly seam (`internal/appliance/kernelargs.go`); the closed spec's text is `git show e98595ac4a^:plan/spec-vpp-host-tuning.md`
5. `internal/component/host/inventory.go` - `CoreInfo`/`NICInfo` (facts this spec must extend)

## Task

**Skeleton split out of `plan/spec-vpp-host-tuning.md` during its 2026-07-10
design session. Full design not started.**

NUMA/SMT awareness for VPP appliances: make worker placement and memory
reservation topology-aware, and surface topology mismatches through `ze doctor`.
Split from vpp-host-tuning because every candidate item binds to surfaces that
do not exist yet (verified 2026-07-10):

1. **Host facts.** The inventory has no NUMA or SMT data: `CoreInfo` carries
   only CPU/CoreID/PhysicalPackage (internal/component/host/inventory.go,
   SMT siblings derivable but not exposed), `readNICSysfs` does not read
   `device/numa_node` (internal/component/host/nic_linux.go), and nothing
   under `internal/` reads `/sys/devices/system/node` (grep `numa`, 2026-07-10).
   New facts needed: per-CPU NUMA node, NIC NUMA node, SMT sibling map.
2. **NIC/worker NUMA alignment.** Doctor check (moved AC-5 of vpp-host-tuning):
   warn when a DPDK NIC's NUMA node has no VPP worker on it, or when workers sit
   on a remote node. The worker-core selection helper it depends on now exists:
   `resolveWorkerCores` (`internal/component/vpp/cpuset.go`), built by
   `spec-vpp-isolated-cpus`, is the single producer of the worker core list.
3. **SMT sibling awareness.** Avoid splitting a physical core between VPP and
   the host: warn (or refuse, per design) when a chosen worker core's SMT
   sibling is not also dedicated (isolated or another VPP core).
4. **Per-NUMA-node hugepage reservation.** vpp-host-tuning reserves globally
   (kernel splits `hugepages=N` evenly across nodes); multi-socket hosts may
   need per-node counts (`hugepages=<node>:<count>` cmdline syntax on recent
   kernels, or per-node sysfs at early boot). Extends the kernel-args assembly
   seam (`internal/appliance/kernelargs.go`) that vpp-host-tuning creates.
5. **Automatic NUMA balancing.** `kernel.numa_balancing` fights explicit
   pinning. The sysctl profile surface is interface-scoped
   (internal/core/sysctl/profiles.go, :91-100), so disabling a global key
   needs its own surface decision (global profile, boot cmdline `numa_balancing=disable`,
   or doctor-only warning).

Ze-shape note: all of it lands in host inventory, config validation, the
appliance image build, and `ze doctor` -- not in a deploy script. Reference
hardware today is single-socket (docs/research/vpp-deployment-reference.md),
so this spec is about correctness on bigger iron, not the common path.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/vpp-host-tuning.md` - the worker-core selection this spec validates against; the helper is `resolveWorkerCores` (`internal/component/vpp/cpuset.go`).
- [ ] `docs/architecture/vpp-host-tuning.md` (the closed spec has no learned record) - kernel-args seam, hugepage doctor check to extend.
- [ ] `ai/rules/repo-maintenance.md` - ownership + diagnostic codes for the new checks.
- [ ] `ai/rules/platform-linux.md` - QEMU can emulate NUMA topologies (`-numa` options) for evidence.
- [ ] `docs/research/vpp-deployment-reference.md` - production placement guidance.

## Current Behavior (MANDATORY)

**Source files read:** (survey 2026-07-10; re-read fully at design time)
- [ ] `internal/component/host/inventory.go` - `CoreInfo` (:203-212), `NICInfo` (:215+): no NUMA fields.
- [ ] `internal/component/host/nic_linux.go` - `readNICSysfs` (:75-95): no `numa_node` read.
- [ ] `internal/component/host/cpu_linux.go` - cpuinfo/cpufreq/hybrid detection; extension point for topology facts.
- [ ] `internal/core/sysctl/profiles.go` - interface-scoped profiles only.
- [ ] `internal/component/vpp/startupconf.go` - `buffers-per-numa` already emitted (:55-59); placement inputs arrive via spec-vpp-isolated-cpus.

**Behavior to preserve:**
- Single-socket appliances see no new warnings and no behaviour change.
- vpp-host-tuning's global reservation remains the default; per-node is additive.

**Behavior to change:**
- New host facts, new doctor diagnostics, optional per-node reservation (all additive; exact scope at design).

## Data Flow (MANDATORY)

### Entry Point
- Host facts: `/sys/devices/system/node/`, per-CPU `topology/`, NIC `device/numa_node` (read paths decided at design).
- Config: worker-core selection (from spec-vpp-isolated-cpus) and per-node hugepage counts (appliance config, extends spec-vpp-host-tuning's `image.hugepages`).

### Transformation Path
1. Host inventory gains topology facts (CPU node, NIC node, SMT sibling map).
2. Validation/doctor compares VPP worker placement + DPDK NICs against those facts.
3. Image build emits per-node hugepage arguments through the kernel-args seam (`internal/appliance/kernelargs.go`).
4. Doctor surfaces misalignment as warnings.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Host sysfs ↔ inventory | new topology readers (testable roots) | [ ] |
| Inventory ↔ doctor | alignment checks read facts, never sysfs directly | [ ] |
| Appliance config ↔ kernel cmdline | per-node hugepage args via the shared seam | [ ] |

### Integration Points
- `internal/component/host/` detectors - new facts.
- `internal/appliance/kernelargs.go` - per-node arguments (seam from spec-vpp-host-tuning).
- `ze doctor` - new checks per `ai/rules/repo-maintenance.md`.

### Architectural Verification
- [ ] No bypassed layers (doctor reads inventory facts, not raw sysfs)
- [ ] No unintended coupling (topology readers behind testable helpers)
- [ ] No duplicated functionality (placement selection stays in spec-vpp-isolated-cpus scope)
- [ ] Registration over hardcoding - doctor checks register in the owning package

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | QEMU can present multi-node NUMA + SMT topologies good enough for evidence | QEMU `-numa node` / `-smp threads=` options | evidence needs real hardware; scope shrinks to unit tests over fixture sysfs | prototype a `-numa` boot in the evidence harness | unvalidated |
| A-2 | `hugepages=<node>:<count>` boot syntax is supported by the runtime kernel version | kernel 7.1.1 pinned (internal/appliance/kernel.version) is far above the syntax's introduction | fall back to early-boot per-node sysfs writes | kernel docs for the pinned version + QEMU evidence | unvalidated |
| A-3 | SMT sibling map is derivable from existing cpuinfo fields (core id + package id) without new sysfs reads | `CoreInfo` already carries both (inventory.go) | read `topology/thread_siblings_list` from sysfs instead | unit test against a hyperthreaded fixture | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Scope creep back into a deploy tool | design adds host mutation beyond image build | keep host prep = image build + doctor, same boundary as vpp-host-tuning |
| R-2 | Warnings too noisy on single-socket/no-SMT hosts | doctor output on the reference hardware | checks no-op unless >1 node / SMT present |

## Wiring Test (MANDATORY)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| host inventory on a NUMA/SMT host | → | new topology facts | (name at design) |
| vpp.enabled with misaligned NIC/worker nodes | → | doctor warning | (name at design) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | DPDK NIC on node 1, all workers on node 0 | doctor warning naming NIC, node, and worker cores (provisional; refine at design) |
| AC-2 | worker core whose SMT sibling is not dedicated | doctor warning (provisional) |
| AC-3 | per-node hugepage reservation configured | per-node counts visible in /sys/devices/system/node/*/hugepages (provisional) |
| AC-4 | single-node host | no new diagnostics, unchanged behaviour (provisional) |
| AC-5 | From `plan/release/fixes/spec-netlink-receive-buffer-ceiling.md` AC-1, moved 2026-11-28 because VPP is post-release (`ai/META-DECISIONS.md`, Goal and scope). VPP enabled on a host whose `rmem_max` is 4194304 | Before VPP is exec'd, `net.core.rmem_max` reads the size Ze writes into `nl-rx-buffer-size`, and VPP's linux-cp socket reports that receive buffer. Test: a VPP functional test reads the sysctl at the exec point and the socket size from VPP. Builds on the sysctl floor rule the release spec adds |
| AC-6 | From the same spec, AC-2. The size in `startup.conf` and the floor | Both come from one declaration (`internal/component/vpp/startupconf.go`), so changing one changes the other. Test: a unit test reads both from the startup.conf builder and the floor request |
| AC-7 | From the same spec, the VPP case of AC-3. Operator config sets `net.core.rmem_max` below the floor while VPP is enabled | The commit is refused at verify, naming the key, the floor, and the fix. Test: a `.ci` refusal case in the VPP suite |
| AC-8 | From the same spec, AC-6. VPP removed from config | The sysctl component releases the VPP default, and the key returns to the next layer's value. Test: a functional test removes the `vpp` block and reads the sysctl |
| AC-9 | From `plan/release/fixes/spec-config-bound-authority.md` AC-7, moved 2026-11-28 because VPP is post-release; owner decisions D-1 and D-3 of 2026-11-24 there bind AC-9 to AC-12. `vpp dpdk interface <pci> rx-queues N`, N above the NIC's maximum receive queue count, read while the device is on its kernel driver | Validate and commit fail under `config-host-backend`, naming N, the maximum, the PCI address, the netdev, the host, the measuring process and the `set` fix; a count at or below the maximum validates, an explicit 0 keeps today's meaning. Tests: `TestQueueCheckRefusesAboveTheNICMaximum` (`internal/component/vpp/queue_check_test.go`), `test/vpp/vpp-validate-queues-above-nic-max.ci` |
| AC-10 | From the same spec, AC-8. The same for `tx-queues` | The same refusal with the transmit maximum |
| AC-11 | From the same spec, AC-9. A configured DPDK PCI device is bound to `vfio-pci` (held by VPP), or is on a kernel driver / unbound with no readable netdev or `ETHTOOL_GCHANNELS` answer | Validate refuses nothing in both cases. In `ze doctor`, the `vpp-dpdk-queues` check stays silent for a device already bound to `vfio-pci` (D-3: no false alarm on healthy VPP routers), and warns under `doctor-vpp-dpdk-queues-unreadable` naming the PCI address, the reason and the fix otherwise. Tests: `TestQueueCheckRefusesNothingWhenDPDKBound`, `TestVPPQueueDoctorSilentOnVFIOAndWarnsWhenUnreadable` (`internal/component/vpp/doctor_queue_linux_test.go`) |
| AC-12 | From the same spec, the VPP halves of AC-14 and AC-17. Daemon start or reload with a DPDK queue count above a lowered NIC maximum (D-1: optimization bound) | Live `OnConfigure`/`OnConfigVerify` carry no host queue read; `VPPManager.writeStartupConf` (before `bindAll`) skips the over-maximum `num-rx-queues`/`num-tx-queues` line and logs `Warn` under `doctor-vpp-dpdk-queues-skipped`; both `doctor-vpp-dpdk-queues-*` codes register through `diagnostic.Register` in `internal/component/vpp/register_doctor_codes.go`. Tests: `TestVPPWriteStartupConfSkipsOverMaxQueues` (`internal/component/vpp/startupconf_test.go`), the VPP half of `TestOptimizationLiveVerifyCarriesNoHostRead` and `TestEveryNewCodeIsDeclared` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| (design) | `internal/component/host/...` | topology facts from fixture sysfs | |
| (design) | `internal/component/vpp/...` | alignment checks | |

### Boundary Tests (MANDATORY for numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| per-node hugepage count | design | design | design | design |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-numa-doctor` | `test/plugin/vpp-numa-doctor.ci` (provisional name; confirm at design) | doctor surfaces NUMA misalignment | |

### Interop Tests (MANDATORY for protocol features)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A - host topology, no wire protocol | - | - | QEMU `-numa` evidence covers boot behaviour | - |

## Files to Modify
- `internal/component/host/` - topology facts (CPU node, NIC numa_node, SMT siblings)
- `internal/appliance/kernelargs.go` - per-node hugepage arguments (seam created by spec-vpp-host-tuning)
- `internal/core/diagnostic/codes.go` - new doctor codes
- `internal/component/vpp/startupconf.go`, `internal/component/vpp/vpp.go` - AC-5, AC-6, AC-8: one size declaration, request and wait for the `rmem_max` floor before exec; AC-12: skip an over-maximum queue line
- `internal/component/vpp/register.go`, `internal/component/vpp/register_linux.go`, `internal/component/vpp/register_doctor_codes.go`, `internal/component/vpp/yang/ze-vpp-conf.yang` - AC-9 to AC-12: queue check in `verifyVPPConfig`, the doctor check and its two codes, the leaf descriptions
- `docs/guide/vpp.md` - the sysctl Ze sets for VPP and its refusal (AC-5, AC-7); the DPDK queue refusal, `vfio-pci` silence and warn-and-skip (AC-9 to AC-12); `docs/architecture/doctor-and-health-checks.md` and `docs/guide/status.md` - the `vpp-dpdk-queues` check

## Files to Create
- doctor check files in the owning packages (names at design)
- QEMU `-numa` evidence script (name at design)
- `internal/component/vpp/queue_check.go`, `internal/component/vpp/doctor_queue_linux.go`, `test/vpp/vpp-validate-queues-above-nic-max.ci` - AC-9 to AC-11

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `bound-too-small-for-its-own-burst.md` | 2026-11-08 | VPP `nl-rx-buffer-size` 64 MiB clamped by `net.core.rmem_max` (AC-5, from `spec-netlink-receive-buffer-ceiling`) |

## Implementation Steps

### /implement Stage Mapping
| /implement Stage | Spec Section |
|------------------|--------------|
| 1. Read spec | This file (skeleton - run `/ze-spec` RESEARCH/DESIGN first; implement AFTER spec-vpp-isolated-cpus and spec-vpp-host-tuning) |

### Implementation Phases
1. **RESEARCH/DESIGN (not started)** - run the `/ze-spec` workflow: extend host inventory first (facts), then validation/doctor, then per-node reservation; confirm A-1..A-3.

## Mistake Log
### Wrong Assumptions
| What was assumed | What was true | How discovered | Impact |
|------------------|---------------|----------------|--------|

## Known Limitations
- Skeleton only: acceptance criteria and tests above are provisional placeholders to be refined during DESIGN.
- Worker-core selection is owned by `docs/architecture/vpp-host-tuning.md`, which spec-vpp-isolated-cpus built and left behind; global hugepage reservation and the kernel-args seam by the same page (`docs/architecture/vpp-host-tuning.md`), left by the closed spec-vpp-host-tuning.

## Implementation Summary
### What Was Implemented
- Nothing yet (skeleton).

## Review Gate

<!-- BLOCKING (ai/rules/planning.md Review Gate). Filled by /ze-implement's /ze-review gate. -->

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|
|   | BLOCKER / ISSUE / NOTE | [what /ze-review reported] | file:line | fixed in <commit/line> / deferred (id) / acknowledged |

### Fixes applied
- [short bullet per BLOCKER/ISSUE, naming the file and change]

### Run 2+ (re-runs until clean)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Checklist

### Goal Gates (MUST pass)
- [ ] Full `/ze-spec` DESIGN completed and approved before implementation
- [ ] `./le verify worktree` passes (after implementation)
- [ ] Feature code integrated (`internal/*`)
- [ ] QEMU evidence for topology-dependent behaviour

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional tests for end-to-end behavior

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
