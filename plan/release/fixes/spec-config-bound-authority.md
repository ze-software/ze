# Spec: config-bound-authority

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Accepted but ineffective configuration: a ring size the driver refuses passes `ze config validate` and fails at apply with no number, and an MTU outside the device bounds is accepted. That is a defect in an implemented capability, so it needs a release owner (`plan/README.md`, "Split fixes from features"). Its VPP part (the DPDK queue count bound: AC-7, AC-8, AC-9, the VPP halves of AC-14 and AC-17, Story 3, its tests, files and Phase 3, under D-1 and D-3) moved on 2026-11-28 under the deferral of that day (superseded on 2026-12-30 by `3c5ba4d6da`, making VPP first-release) and lives in `spec-vpp-numa-smt` (AC-9 to AC-12) |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| ID | Decision |
|----|----------|
| D-1 (boot / reload behavior — split by severity) | Treat buffer/tuning bounds (`system tuning ethtool ring rx/tx` and `vpp dpdk interface rx-queues/tx-queues`) as optimization: refused at validate/commit, warning / non-fatal skip at boot/reload. Treat `interface <name> mtu` as protocol-correctness failure (a wrong MTU breaks OSPF and similar protocols): MUST fail hard rather than warn-and-skip. |
| D-2 (ring-check seam) | Follow R-a: register a `system/tuning` transaction participant owning the ring check and tuning apply (removing the hub's direct `applyHostTuning` bypass, per `ai/doors/system.md` and `ai/rules/no-layering.md`). |
| D-3 (`ze doctor` for DPDK NICs held by VPP on `vfio-pci`) | Stay silent for DPDK NICs already bound to `vfio-pci` and held by VPP (do not emit a permanent false-alarm warning on healthy VPP routers). |

### Rework of 2026-12-07 (owner rulings written in, not asked again)

| Ruling | What it changes here |
|--------|----------------------|
| `request interface` mutations removed (`plan/records/ruling-no-request-interface-mutations.md`; `docs/architecture/api/commands.md` and `docs/features/interfaces.md`, `## Design decisions`, rows of 2026-12-06; `ze-iface-cmd.yang` revision 2026-12-06) | `request interface <name> mtu <bytes>`, its `leaf bytes` and its handler `handleInterfaceMTU` no longer exist at HEAD. Every part of this spec that changed them is deleted: the MTU is set by editing `interface <name> mtu` and committing, which AC-10 and AC-14 already judge. The record removes exactly five `request interface` commands, and the offline `ze interface mtu` (`internal/component/iface/cli/link.go` `cmdMTU`), which talks to the kernel without a daemon, is not among them, so AC-12 keeps it and only it. This spec adds no `request interface` command and restores none |
| Essential services hold the boot (`docs/architecture/core-design.md`, `## Design decisions`, rows of 2026-11-29 and 2026-11-30) | D-1's "MUST fail hard at boot" for `interface <name> mtu` means this, and nothing new is built for it: the interfaces are an essential service and `interface` is a management-plane plugin, so when `iface` refuses an out-of-bounds MTU in its Stage 2 `OnConfigure`, the boot fails and ze exits 1 (the row of 2026-11-30: "ze exits 1 only when one of the management-plane plugins itself fails"). At HEAD the required-plugin path already does this: a Stage 2 refusal by a plugin the config names fails the tier and the start (`internal/component/plugin/server/startup_optional.go`, `optionalOnlyStartups`). The error line names the device, both bounds and the `set` fix, so the operator at the console corrects the file and starts again. At reload the refusal refuses the reload whole and the running interfaces keep their MTU (row of 2026-11-26, "A reload whose config cannot be served stays refused as a whole"). The optimization bounds (`ring`) never make `host-tuning` refuse at Stage 2, so they can never trigger the management-plane fallback |

This spec is the release-fix half of the 2026-09-08 design. The other half, a
declaration of who owns every numeric YANG bound and a `./le` gate over it, moved
post-release on 2026-11-14 by Thomas's decision ("Keep half (a) as a release fix,
rebuilt on the host-verdict mechanism. Move half (b) post-release, as opt-in for
host-owned leaves."):
`plan/post-release/engineering/spec-numeric-bound-authority-declaration.md`.
Every acceptance criterion, risk, assumption and decision of the old spec lives
in one of the two files; the map is in "Work Not Done".

## Task

Three config leaves carry a bound that the host owns, not a standard and not Ze:

| Leaf | Static bound today | Who knows the real bound |
|------|--------------------|--------------------------|
| `system tuning ethtool <if> ring rx` / `ring tx` | `uint16`, `range "1..65535"` | the driver, through `ETHTOOL_GRINGPARAM` |
| `vpp dpdk interface <pci> rx-queues` / `tx-queues` | `uint8`, no range | the NIC, through `ETHTOOL_GCHANNELS` while it is on its kernel driver |
| `interface <name> mtu` | `uint16`, `range "68..16000"` | the kernel device, through `IFLA_MIN_MTU` and `IFLA_MAX_MTU` |

The DPDK queue row moved on 2026-11-28 under the earlier VPP deferral
(superseded on 2026-12-30 by `3c5ba4d6da`, making VPP first-release): its
check, its doctor check, and its warn-and-skip in `startup.conf` landed in
`spec-vpp-numa-smt` (AC-9 to AC-12; `8ca8c43ca6`, closed `57c838ef06`). This spec
builds the ring and the MTU rows, and changes no VPP code. Where the text below
still describes the queue half, it records the design that spec carries.

Today `ze config validate` accepts a ring above the driver's maximum, and the
operator meets `ETHTOOL_SRINGPARAM failed for eth0` at apply: no number, no
errno, no way to learn what the driver takes. A queue count is never compared
with the NIC. The MTU config leaf stops at 16000, and so does the bound `iface`
applies to a link another plugin asks it to own (`ownedMTUMax`), while the
offline `ze interface mtu` accepts up to 65535, so the surfaces disagree about
one fact. None of the three asks the device.

VyOS shipped `vyos/vyos-1x#5448` on the other polarity of the same defect: its
CLI refused a VPP ring of 32768 that the ConnectX card reported it could take.
Both polarities are a bound written in a place that does not own it.

The goal: each of the three is judged against the number the host reports at
`ze config validate` and at every commit surface, with the configured value,
the host's number, the subject, the host and measuring process, and the exact
`set` fix in the message. A host Ze cannot read refuses nothing; doctor warns
for unreadable kernel-driver NICs and existing kernel devices, while staying
silent for DPDK NICs already bound to `vfio-pci` and held by VPP (D-3). At boot
and reload (D-1), optimization bounds (`ring rx/tx` and `rx-queues/tx-queues`)
warn and skip the out-of-range direction non-fatally without blocking startup
or reload, whereas `interface <name> mtu` is a protocol-correctness failure
(a wrong MTU breaks OSPF and similar protocols) and MUST fail hard at boot and
reload: at boot ze does not start (exit 1, since `interface` is a
management-plane plugin under the essential-service rows of `core-design.md`),
and at reload the reload is refused whole. Host tuning joins the config transaction protocol through a `host-tuning`
participant owning `system/tuning`, deleting the hub's direct `applyHostTuning`
bypass (D-2).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/doctor-and-health-checks.md` - kernelcap's verdict states and callers; which process a config-phase check measures; where each owner registers its check and codes
  → Constraint: "`ze config validate` answers about the host running the command. A config written for another machine and validated on a workstation is judged against the workstation. That is why the gate is not inside `LoadConfig`, which also runs under `ze doctor` and under offline validation." A host read inside the `ze:validate` walk would run in `LoadConfig` at start and reload.
  → Constraint: "`ReadConfig` still runs all load validation; a refusal remains an error and prevents every `post-config` check from running." A host refusal in the loader would hide every post-config doctor row, this spec's own included.
  → Constraint: "A capability that could not be determined never refuses." The same rule binds an unreadable driver, NIC or device here.
  → Decision: a config phase runs in whichever process answers doctor (the daemon on the daemon route), and its message says which process it measured. Feature-owned `doctor-*` codes register via `diagnostic.Register` from the owning package's `init()`, not in `internal/core/diagnostic/codes.go`.
- [ ] `docs/architecture/config/yang-config-design.md`, "Where a validator actually runs" and "Layer 3: Plugin config verifiers"
  → Constraint: the `ze:validate` walk has three callers, `LoadConfig` at daemon start and reload, `ze config validate`, and the SSH editor's `commit`, "so they reach one verdict on the same bytes".
  → Constraint: the in-process verifier "does not run at daemon startup". It runs in `ze config validate`, the SSH editor commit (`cli/validator.go` `ConfigValidator.Validate` / `ValidateTransition`), the web editor and upload paths (`ValidateContent`), the REST and gRPC commit (`cmd/ze/hub/api.go` `configValidationHook`), MCP/artifact commits (`artifact_session.go`), and doctor's `config-semantics` check (`config.ValidateSemantics`).
- [ ] `docs/architecture/config/transaction-protocol.md`, "Plugin SDK" and "Phase 1: Verify"
  → Constraint: at reload the live `OnConfigVerify` of every participant runs over its full candidate config (Phase 1). Keeping optimization host reads (`ring`, `queues`) out of live `OnConfigVerify` and `OnConfigure` ensures a lowered driver or NIC limit never blocks boot or reload (D-1), while putting the MTU check in live `OnConfigVerify` and `OnConfigure` makes out-of-bounds MTU fail hard before kernel mutation (D-1).
- [ ] `docs/architecture/host/tuning.md`
  → Constraint: currently states "Tuning errors are non-fatal. They are reported, and they do not block a config commit." and "A ring-size write can fail on a virtual NIC or on a driver with no ring parameter support. Those failures are expected, reported, and not retried." Apply-time non-fatal behavior stays true; commit-time refusal of an over-maximum ring departs from the first sentence, so this page is updated in the same work.
- [ ] `docs/architecture/plugin/plugin-system.md`, "Registration fields"
  → Constraint: currently describes `InProcessConfigVerifier` as "Side-effect-free equivalent of `OnConfigVerify`, used by static, API and CLI validation" and `BootEffect` as running "after host tuning". This spec departs from both under D-1 (optimization host verdicts run only in `InProcessConfigVerifier`) and D-2 (`host-tuning` participant replaces the hub's direct call), so the page is updated in the same work.
- [ ] `docs/architecture/hub-architecture.md`, "Boot effects"
  → Constraint: currently says `RunBootEffects` runs "After host tuning and before the trend monitor starts". Deleting `applyHostTuning` from the hub under D-2 departs from that sentence, so the page is updated in the same work.
- [ ] `plan/records/ruling-no-request-interface-mutations.md` and `docs/architecture/api/commands.md` / `docs/features/interfaces.md`, `## Design decisions`, rows of 2026-12-06
  → Constraint: `request interface` (`migrate`, `up`, `down`, `mtu`, `mac`) is removed and MUST NOT be restored; the MTU is declarative (`interface <name> mtu`, then `commit`). The record removes those five commands only, so the offline `ze interface mtu` stays in scope for AC-12.
- [ ] `docs/architecture/core-design.md`, `## Design decisions`, rows of 2026-11-26, 2026-11-29 and 2026-11-30
  → Constraint: the interfaces are an essential service that holds the boot, and `interface` is a management-plane plugin whose boot failure makes ze exit 1. D-1's MTU "fail hard at boot" therefore means an `iface` Stage 2 refusal that stops the start; nothing may skip or prune the interface to start anyway. Optimization tuning is an additional service and warns and skips.
- [ ] `docs/guide/vpp.md` - the DPDK queue leaves an operator writes
  → Constraint: its edit (the commit-time queue refusal, the `vfio-pci` silence rule of D-3, the boot and reload warn-and-skip of D-1) moved with the queue half to `spec-vpp-numa-smt`; this spec does not edit it.

**Key insights:**
- The 2026-09-08 design used `ze:validate`, which runs inside `LoadConfig`. Read against the doors, that seam refuses daemon start and reload for all leaves indiscriminately and hides the post-config doctor rows.
- `diagnostic.HostVerdict` (commit 5f65d1f35c) marks a verifier refusal as a fact about this host, and `ze config validate` reports it under `config-host-backend`.
- The live callbacks and the in-process verifier are separate registration fields, which directly expresses D-1's split by severity: optimization checks (`ring`, `queues`) live in `InProcessConfigVerifier` only (with non-fatal skip + warning at apply), while protocol-correctness checks (`interface mtu`) run in both `InProcessConfigVerifier` and live `OnConfigVerify`/`OnConfigure`.
- `internal/core/diagnostic/doctor_registry.go` imports `internal/component/host` (grandfathered) for platform types, `internal/component/config/system` imports `internal/component/host`, `internal/le/plugin/imports/pluginimports.go` (`pluginDirs`) does not list `internal/component/host/tuning`, and `./le arch tier check` classifies `internal/component/host` as `host-service` (so an `sdk.NewWithConn` engine under `internal/component/host/*` fails `engine-placement` and `non-engine-categories`). Placing the new `host-tuning` participant in edge plugin `internal/plugins/host-tuning` keeps the low-level ethtool/tuning readers and `ApplyTuning` in `internal/component/host` while putting the config-driven engine under `internal/plugins` (already in `pluginDirs`), letting `internal/plugins/host-tuning` import both `internal/component/host` and `internal/core/diagnostic` with zero import cycles and passing `./le repo update` and `./le arch tier check`.
- `internal/component/config/doctor.go` (`semanticsDoctorCheck().Codes`) declares every diagnostic code `config-semantics` can emit, so adding `diagnostic.CodeConfigHostBackend` to `ValidateSemantics` also adds it to `semanticsDoctorCheck().Codes`.
- `VPPManager.runWithOps` (`internal/component/vpp/vpp.go`) writes `startup.conf` BEFORE calling `DPDKBinder.BindAll`, so at boot/reload apply time each NIC that has not yet been bound is still on its kernel driver and readable by `ETHTOOL_GCHANNELS`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/host/tuning_linux.go` - `applyEthtoolRing` calls `setEthtoolRing`, which reads the whole `ringparam` through `getEthtoolRingParam`, overwrites `rxPending` and `txPending` with the configured values and fires the set. `rxMaxPending` and `txMaxPending` are never read. The four casts carry `nolint:gosec // bounded by YANG range`, which names the static range as the authority. `applyEthtoolRing` turns the error into a non-fatal `TuningError`.
- [ ] `internal/component/host/ethtool_linux.go` - `ringparam` declares the four maxima. `ethtoolRingparam` (the inventory read) returns only `rxPending` and `txPending`. `ethtoolIoctl` "Returns false on any errno", so `getEthtoolRingParam` and `setEthtoolRingParam` build errors that carry neither a number nor the errno.
- [ ] `internal/component/host/tuning.go` - `EthtoolConfig` carries the interface and the two configured sizes; `TuningError` carries operation, subject and error.
- [ ] `cmd/ze/hub/main_system.go` - `applyHostTuning` (start, called from `cmd/ze/hub/main.go` `runYANGConfig`, just before `registry.RunBootEffects` and `startTrendMonitor`) and `applyHostTuningFromMap` (reload, called from `cmd/ze/hub/main_reload.go` inside the `acceptPublished` closure) call `host.ApplyTuning` and log each error as a Warn with no doctor code. No registration owns `system/tuning`, so no verifier sees tuning and `internal/component/config/claims/allowlist.json` lists `ExtractTuningFromMap` under `system`.
- [ ] `internal/component/config/system/yang/ze-system-conf.yang` - the `ethtool` list keyed by `interface`, "the kernel interface name" (not a logical name), holding `ring rx` and `ring tx`, each `uint16` with `range "1..65535"`, whose descriptions say "a driver refuses a size it cannot serve".
- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - `rx-queues` and `tx-queues` are `uint8` with no range. Their `description` (not their `ze:help`) ends "Ze does not compare the count against the queues the NIC holds."
- [ ] `internal/component/vpp/register.go` - `InProcessConfigVerifier: verifyVPPConfig`, while `runVPPEngine` uses `newVPPConfigTx(runtime)` (`internal/component/vpp/startup_lifecycle.go`), whose `parseVPPTransaction` calls `ParseConfigSections` and `settings.Validate()`. Placing the queue check in `verifyVPPConfig` alone (not `VPPSettings.Validate`) keeps it out of live `OnConfigure` and `OnConfigVerify`.
- [ ] `internal/component/vpp/vpp.go` and `internal/component/vpp/startupconf.go` - `runWithOps` calls `m.writeStartupConf(confPath)` BEFORE `ops.bindAll(m.settings.DPDK.Interfaces)`. `GenerateStartupConf` emits `num-rx-queues` and `num-tx-queues` verbatim.
- [ ] `internal/component/vpp/cpuset.go` - `CPUSettings.validate` reads `hostCPUInventory` and calls `validateAgainst`. An unreadable online-CPU file is REFUSED, wrapped in `diagnostic.HostVerdict`. It is reached from `VPPSettings.Validate`, so it runs in both the in-process verifier and live `parseVPPTransaction`. Its test seam is an env-named sysfs root (`cpuRootEnv`).
- [ ] `internal/component/vpp/register_linux.go` and `internal/component/vpp/register_doctor_codes.go` - registers the hugepage, CPU isolation and DPDK bind doctor checks through `diagnostic.RegisterDoctorCheck` and registers all VPP `doctor-*` codes via `diagnostic.Register` from `init()`.
- [ ] `internal/component/vpp/doctor_dpdk_linux.go` - `vppDPDKDoctorCheck` runs in `DoctorPhasePostConfig` (Order 2220) and checks VFIO modules, PCI sysfs presence, and original driver state.
- [ ] `internal/component/iface/register.go` and `internal/component/iface/config_apply.go` - `InProcessConfigVerifier: verifyIfaceConfig` calls `parseAndVerifyIfaceSections`. Live `OnConfigVerify` calls `parseAndVerifyIfaceSections`. Live `OnConfigure` calls `parseResolvedIfaceSections` and then `applyAndPublish`, which calls `b.SetMTU` and fails hard via `joinApplyErrors` if the kernel refuses the MTU.
- [ ] `internal/component/iface/doctor_codes.go` - registers all `iface` `doctor-*` codes via `diagnostic.Register` in `registerDoctorCodes()`.
- [ ] `internal/component/iface/yang/ze-iface-conf.yang` - `leaf mtu`, `uint16`, `range "68..16000"`.
- [ ] `internal/component/iface/yang/ze-iface-cmd.yang` - revision 2026-12-06 removed `request interface` (`migrate`, `up`, `down`, `mtu`, `mac`): no `request interface mtu` node and no `leaf bytes` remain (re-read 2026-12-07; the 2026-11-26 reading of `leaf bytes` `range "68..65535"` is obsolete).
- [ ] `internal/component/iface/cmd/manage.go` - `handleInterfaceMTU` is gone; the constants `MTUMin` 68 and `MTUMax` 65535 remain, with the comment "Maximum is IP_MAX_MTU (65535)", and their only reader is `cmdMTU`.
- [ ] `internal/component/iface/cli/link.go` - the offline `ze interface mtu <name> <mtu>` (`cmdMTU`) checks `ifacecmd.MTUMin` and `ifacecmd.MTUMax`, then calls `iface.SetMTU(name, mtu)` on the kernel with no daemon; a value inside 68..65535 that the device refuses comes back as the kernel's bare error.
- [ ] `internal/component/iface/owned_bridge_link.go` - `ownedMTU` refuses an owned link's MTU outside `ownedMTUMin` 68 and `ownedMTUMax` 16000, a third copy of the static bound (called for each owned bridge and owned link request).
- [ ] `internal/component/plugin/server/startup_optional.go` and `startup.go` - at boot a Stage 2 refusal by a plugin the config names "still fails the tier and the start" (`optionalOnlyStartups`); `deliverConfigRPC` reports it through `PluginFailed` and stops the process. So an `iface` `OnConfigure` refusal at boot stops ze today, which is the outcome the `core-design.md` row of 2026-11-30 rules for a management-plane plugin.
- [ ] `internal/core/diagnostic/host_verdict.go` - `HostVerdict` wraps an error; `IsHostVerdict` answers through `errors.As`.
- [ ] `internal/core/diagnostic/codes.go` - declares only `config-*` codes, core TLS helper codes, and cross-cutting `doctor-*` codes; feature-owned `doctor-*` codes register via `diagnostic.Register` in their owning package's `init()`. `CodeConfigHostBackend` (`config-host-backend`) currently describes only a missing OS default backend or absent CPU inventory.
- [ ] `internal/component/config/cli/cmd_validate.go` - `runValidation` reports each `config.VerifyPluginConfig` error under `config-plugin-verify`, or `config-host-backend` when `IsHostVerdict`. `ValidateContent` calls `runValidation`, so every caller of `ValidateContent` (web editor, HTTP upload, SSH upload, REST/gRPC `configValidationHook`, artifact session pre-commit) runs `VerifyPluginConfigMapTransition`.
- [ ] `internal/component/cli/validator.go`, `cmd/ze/hub/api.go`, `cmd/ze/hub/config_upload.go`, `internal/component/config/cli/artifact_session.go`, `internal/component/config/cli/config_detached.go` - every commit surface (SSH editor, web editor, REST, gRPC, SSH/HTTP upload, MCP/artifact session commit) reaches `VerifyPluginConfigMapTransition`.
- [ ] `internal/component/config/validate_semantic.go` and `internal/component/config/doctor.go` - `ValidateSemantics`, which doctor's `config-semantics` check runs, reports every `VerifyPluginConfig` error under `CodeConfigPluginVerify`, a host verdict included, and `semanticsDoctorCheck().Codes` lists `CodeConfigMCPInvalid`, `CodeConfigGNMIInvalid`, `CodeConfigPluginVerify`, and `CodeConfigHubInvalid` (omitting `CodeConfigHostBackend`). So doctor and validate give one refusal two codes today.
- [ ] `internal/component/config/plugin_verify.go` - `VerifyPluginConfigMapTransition` calls every registration's `InProcessConfigVerifier` whose `ConfigSectionRoots` are present; `ExtractConfigSubtree` handles nested roots such as `system/tuning` (as `firewall` already uses `system/conntrack`).
- [ ] `internal/component/plugin/registry/registry.go` - the `InProcessConfigVerifier` comment calls it the "side-effect-free equivalent of the plugin's OnConfigVerify callback"; `Register` refuses a nil `RunEngine`.
- [ ] `internal/component/config/cli/register.go` - `show config validation` is a `MustRegisterLocalData` command, so SSH, MCP, REST and web reach it through the daemon and it reads the daemon's host; the local offline `ze config validate` reads the caller's machine.
- [ ] `internal/component/kernelcap/kernelcap.go` - `Refuse` names every failing subsystem; the verdict is about whether a feature exists, never a number.

**Behavior to preserve:**
- Ring apply stays non-fatal at apply time (`docs/architecture/host/tuning.md`); an unreadable driver, missing interface, or unsupported ioctl never blocks boot or reload.
- A host fact Ze cannot read never refuses validate or commit.
- `test/plugin/config-validate-agrees-with-boot.ci` keeps passing: validate refuses only a config defect or a marked host verdict.
- The VPP CPU check keeps its behavior; it is the precedent, and its differences are recorded under Design Insights.
- For DPDK NICs already bound to `vfio-pci` and held by VPP, `ze doctor` stays silent (D-3).

**Behavior to change:**
- A ring above the driver's reported maximum is refused at validate and at every commit surface via the new `host-tuning` (`system/tuning`) participant, naming the configured value, the maximum, the interface, the host, the measuring process, and the `set` fix.
- `applyHostTuning` and `applyHostTuningFromMap` and their start and reload call sites are deleted from the hub and replaced by the `host-tuning` transaction participant (D-2).
- At apply (boot/reload), `setEthtoolRing` skips any direction above the maximum it has just read, logs a non-fatal warning under `doctor-host-tuning-not-applied` with both numbers and the interface, writes the other direction if it fits, and includes the errno in every ioctl error.
- Moved to `spec-vpp-numa-smt` (AC-9 to AC-12; moved under the 2026-11-28 deferral, superseded on 2026-12-30 by `3c5ba4d6da` which makes VPP first-release): a DPDK queue count above the NIC's maximum is refused at validate and commit while the device is on its kernel driver; at boot/reload apply (`VPPManager.writeStartupConf`, before `bindAll`), an over-maximum direction is skipped (omitted from `startup.conf` so VPP uses its default for that direction) with a non-fatal `Warn` under `doctor-vpp-dpdk-queues-skipped` (D-1).
- An `interface mtu` outside the device's `IFLA_MIN_MTU` to `IFLA_MAX_MTU` is refused at validate, commit, AND fails hard at boot (`OnConfigure`: ze does not start, exit 1) and reload (`OnConfigVerify` / `OnConfigApply`: the reload is refused whole) (D-1); the static ceiling widens from 16000 to 65535 in the config leaf and in `ownedMTU`, one declaration shared with `ze interface mtu`, and the offline `ze interface mtu` refuses outside the device bounds via the same reader. The removed `request interface mtu` is not restored (2026-12-06 ruling).
- Doctor reports every host verdict under `config-host-backend`, matching validate, and registers feature-owned unreadable/skip codes via `diagnostic.Register` in their owning packages.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `ze:validate` and `ValidatorRegistry` | `internal/component/config/yang/validator_registry.go` `CustomValidator`; `validators_register.go` `RegisterValidators` (29 registrations); `ze-extensions.yang` (35 extensions) | A leaf names a Go validator; the walk runs it in `LoadConfig` (start and reload), `ze config validate` and the editor commit | Does not apply: the walk runs inside `LoadConfig`, so a host read there would refuse start and reload indiscriminately (contradicting D-1 for rings and DPDK queues) and hide every post-config doctor row. This was the superseded 2026-09-08 seam |
| In-process config verifier | `registry.Registration.InProcessConfigVerifier`; `config.VerifyPluginConfigMapTransition`; nested root `ConfigRoots` (as `firewall` owns `system/conntrack`) | Side-effect-free verify of a registration's roots, run by validate, every commit surface (SSH, web, REST, gRPC, upload, MCP/artifact) and doctor's `config-semantics`, never at start | Extends: `host-tuning` (`system/tuning`) owns the ring check, VPP owns the queue check (both verifier-only per D-1), and `iface` owns the MTU check (verifier plus live `OnConfigVerify`/`OnConfigure` per D-1); the field comment, `plugin-system.md` and Layer 3 of `yang-config-design.md` document the host-verdict split |
| Hub direct tuning apply | `cmd/ze/hub/main_system.go` `applyHostTuning`, `applyHostTuningFromMap`; call sites `cmd/ze/hub/main.go`, `cmd/ze/hub/main_reload.go` | Applies `system/tuning` directly from the hub at boot and after reload promotion, bypassing the config transaction protocol and leaving no owner for an in-process verifier | Replaces (D-2): deleted outright (`ai/rules/no-layering.md`) and replaced by the `host-tuning` transaction participant (edge plugin `internal/plugins/host-tuning/`, under `internal/plugins/`, which `pluginDirs` already lists) owning `ConfigRoots: []string{"system/tuning"}` and `sdk.Registration{WantsConfig: []string{"system/tuning"}}` |
| Host verdict | `internal/core/diagnostic/host_verdict.go` `HostVerdict`, `IsHostVerdict`; `cmd_validate.go` `runValidation`; `codes.go` `CodeConfigHostBackend`; `config/doctor.go` `semanticsDoctorCheck` | Marks a refusal as a fact about this host; validate reports it under `config-host-backend` | Extends: every bound refusal here is marked `HostVerdict`; `ValidateSemantics` learns the same code mapping and `semanticsDoctorCheck().Codes` declares `CodeConfigHostBackend` so doctor and validate agree; `CodeConfigHostBackend`'s description covers host-reported numeric bounds |
| `kernelcap` | `internal/component/kernelcap/kernelcap.go` `Capability`, `Evaluate`, `Refuse`; `Refuse`'s three callers `cmd_validate.go` `runValidation`, `cmd/ze/hub/main.go` `runYANGConfig`, `cmd/ze/hub/main_reload.go` `runReloadContext` | Present, absent, unknown or denied for a kernel feature, refusing at validate, start and reload | Does not apply: it answers whether a kernel feature exists and carries no subject or numeric bound, and refuses start unconditionally. Adding numeric fields to `Capability` would overload one struct with two disjoint meanings (`plan/journal/field-carries-two-meanings.md`) |
| Doctor check and code registries | `internal/core/diagnostic` `RegisterDoctorCheck`, `diagnostic.Register`; `doctor-and-health-checks.md`, "Where each owner registers its check" | Each owner registers its post-config checks and feature-owned `doctor-*` codes from `init()` (`internal/component/vpp/register_doctor_codes.go`, `iface/doctor_codes.go`, `host/trend/register.go`) | Extends: `iface` registers `iface-mtu-bounds` (`doctor-iface-mtu-bounds-unreadable`); `internal/plugins/host-tuning` registers `doctor-host-tuning-not-applied`; over-maximum facts report once through `config-semantics`. The VPP `vpp-dpdk-queues` check and its two codes moved to `spec-vpp-numa-smt` (VPP is first-release under `3c5ba4d6da`) |
| VPP CPU placement check | `internal/component/vpp/cpuset.go` `CPUSettings.validate`, `validateAgainst`, reached from `VPPSettings.Validate` in `config.go`, which `verifyVPPConfig` and `parseVPPTransaction` call; `doctor_cpu_linux.go` `vppCPUIsolationDoctorCheck` | Refuses a configured core the host does not run, and refuses an unreadable inventory as a host verdict, at validate, commit, reload and start | Extends its testable shape (passing the host read as an argument so tests state the host); differs on two points recorded in Design Insights: an unreadable queue/ring/MTU read refuses nothing, and optimization checks (`ring`, `queues`) stay out of live `OnConfigure`/`OnConfigVerify` |
| Planned host-tuning doctor check | `plan/post-release/features/spec-doctor-coverage-15-system.md` AC-14, `host-tuning`, code `doctor-host-tuning-not-applied` | Not built. Will compare configured tuning with held values, the ethtool read included, warn per mismatch, and warn for a setting the host has no file for | Does not apply as a second check: that spec owns the `host-tuning` doctor check and its unreadable-ring warning. This spec registers `doctor-host-tuning-not-applied` from `internal/plugins/host-tuning/` for the apply-time warning and owns the over-maximum ring fact reported once through `config-semantics`; the `host-tuning` check stays silent for a ring above the reported maximum (reciprocal line in AC-14 there) |
| Ethtool ioctl path | `internal/component/host/ethtool_linux.go` `ethtoolIoctl`, `getEthtoolRingParam` | The one `SIOCETHTOOL` wrapper; bounds the interface name | Extends: the ring read keeps `rxMaxPending` and `txMaxPending`, and the wrapper returns the errno. The `ETHTOOL_GCHANNELS` channel read belonged to the DPDK queue half and landed in `spec-vpp-numa-smt` (`8ca8c43ca6`, closed `57c838ef06`; VPP is first-release under `3c5ba4d6da`) |
| Required-plugin boot failure | `internal/component/plugin/server/startup_optional.go` `optionalOnlyStartups`, `requiredRoots`; `startup.go` `deliverConfigRPC`; `docs/architecture/core-design.md`, `## Design decisions`, rows of 2026-11-29 and 2026-11-30 | A Stage 2 refusal by a plugin the boot config names fails the tier and the start; a reload refusal refuses the reload whole | Does not apply as new work, relied on: the `iface` MTU refusal at `OnConfigure` reaches this path, which gives D-1's "fail hard at boot" (ze exits 1, `interface` being a management-plane plugin). How ze behaves when a plugin fails is post-release work (`ai/META-DECISIONS.md`, Goal and scope), so nothing here changes it |
| Static MTU bound copies | `ze-iface-conf.yang` `leaf mtu` (68..16000); `internal/component/iface/owned_bridge_link.go` `ownedMTUMin`/`ownedMTUMax` (68..16000); `internal/component/iface/cmd/manage.go` `MTUMin`/`MTUMax` (68..65535), read by `cli/link.go` `cmdMTU` | Three spellings of one static bound, two of them copying a host fact | Replaces: one Go declaration of 68..65535 that `ownedMTU` and `cmdMTU` read, and the YANG leaf range widened to the same numbers; the device bound is read from the kernel, never copied |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads; covers `internal/component/host/*` | "A config change is a transaction of stream events (verify, apply, rollback) that each plugin answers for its own roots" | agrees | D-2 moves `system/tuning` from hub-direct calls into the `host-tuning` transaction participant; all new doctor checks and codes register from their owners' `init()`; all refusals state problem, why, and exact `set` fix |
| `docs/architecture/host/inventory.md` | Traps | `// Design:` and anchor of `ethtool_linux.go`; modified | "The ioctl targets the running kernel's netdev namespace, not the testdata tree." | agrees | Extends the ethtool read to keep the ring maxima and propagate the errno; unit tests pass stated host readers, and the real ioctl is tested in QEMU rather than against fixture paths |
| `docs/architecture/host/tuning.md` | Consequences and traps | `// Design:` of `tuning.go`, `tuning_linux.go`; anchored to `ethtool_linux.go`; modified | "Tuning errors are non-fatal. They are reported, and they do not block a config commit." | departs | Under D-1 and D-2, an ethtool ring size above the driver's reported maximum now blocks `ze config validate` and every config commit under `config-host-backend`, while apply-time tuning errors at boot/reload remain non-fatal and warn-and-skip under `doctor-host-tuning-not-applied`. Page updated in this work |
| `docs/architecture/hub-architecture.md` | Boot effects | `// Design:` and anchor of `cmd/ze/hub/main.go`, `main_reload.go`, `main_system.go`; modified | "After host tuning and before the trend monitor starts, the hub runs the boot effect every registered plugin declared (`Registration.BootEffect`), once, in plugin name order" | departs | Under D-2, hub-direct `applyHostTuning` and `applyHostTuningFromMap` are deleted and host tuning moves into the `host-tuning` (`system/tuning`) transaction participant (`OnConfigure`/`OnConfigApply`), so `RunBootEffects` no longer follows a hub-level tuning call. Page updated in this work |
| `docs/architecture/core-design.md` | 14a. Commit-Time Backend Capability Gate | anchored to `cmd/ze/hub/*`, `iface/register.go`, `ze-system-conf.yang` | "is marked `diagnostic.HostVerdict`, so `ze config validate` reports it under the host-verdict code `config-host-backend` rather than as a config defect." | agrees | All three numeric host-bound refusals wrap `diagnostic.HostVerdict` and report under `config-host-backend` in both `ze config validate` and `ze doctor` (`ValidateSemantics`) |
| `docs/architecture/host/observability.md` | The trend monitor | anchored to `cmd/ze/hub/main_system.go` | "The monitor is the package `internal/component/host/trend`, under the host component rather than in it, because `internal/core/diagnostic` imports the host component for the platform type, and the monitor registers doctor checks." | agrees | Follows the same separation for the same `diagnostic -> host` cycle reason: low-level ethtool/tuning readers and `ApplyTuning` stay in `internal/component/host`, while the config-driven `host-tuning` participant and its doctor code registration live outside `internal/component/host` in edge plugin `internal/plugins/host-tuning` (unlike `trend`, which has no config engine, `host-tuning` uses `sdk.NewWithConn` and belongs under `internal/plugins/` to satisfy `pluginDirs` and `./le arch tier check`) |
| `docs/architecture/config/yang-config-design.md` | Layer 3: Plugin config verifiers | anchored to `main.go`, `ze-iface-conf.yang`; modified | "A plugin declares `InProcessConfigVerifier` on its registration and receives its own config subtree, before and after, at `VerifyPluginConfig` and `VerifyPluginConfigContentTransition`." | agrees | All three host-bound checks run in their owners' `InProcessConfigVerifier` rather than `ze:validate` inside `LoadConfig`; `InProcessConfigVerifier` still does not run at daemon startup (the `iface` MTU boot/reload check runs in live `OnConfigure`/`OnConfigVerify`). Layer 3 updated to document the host-verdict split |
| `docs/architecture/diagnostics/crash-capture.md` | The kernel half | anchored to `cmd/ze/hub/main.go`; modified | "the daemon start path runs every registered boot effect once through `registry.RunBootEffects`, after host tuning and before the smart manager starts." | departs | Under D-2, direct hub `applyHostTuning` is deleted and replaced by the `host-tuning` (`system/tuning`) transaction participant, so `RunBootEffects` no longer follows a hub-level tuning call. Page updated in this work |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | `// Design:` of `internal/component/vpp/register_doctor_codes.go`, `iface/doctor_codes.go`; anchored to `main.go`, `main_reload.go`; modified | "`diagnostic.RegisterDoctorCheck()` from the owning backend or component, with build-tagged files where needed" | agrees | `iface` registers `iface-mtu-bounds` (VPP's `vpp-dpdk-queues` moved to `spec-vpp-numa-smt`; VPP is first-release under `3c5ba4d6da`), all feature-owned `doctor-*` codes register via `diagnostic.Register` from their owning packages (`internal/plugins/host-tuning`, `iface`), `config-semantics` (`internal/component/config/doctor.go`) declares `CodeConfigHostBackend` in `semanticsDoctorCheck().Codes`, unreadable hosts never refuse, and over-max bounds report once via `config-semantics` under `config-host-backend` |
| `docs/architecture/config/transaction-protocol.md` | Phase 1: Verify | anchored to `main_reload.go`, `iface/register.go`, `registry.go` | "Every plugin that owns affected config roots validates the candidate config against its constraints. Verification is non-destructive: no state changes, no side effects." | agrees | `host-tuning` joins the transaction protocol on `system/tuning` with a side-effect-free `OnConfigVerify`; keeping optimization host reads out of live `OnConfigVerify` lets boot/reload warn-and-skip while `iface` `OnConfigVerify` refuses out-of-bounds MTU before apply |
| `docs/architecture/vpp-host-tuning.md` | An empty isolated set is not an unreadable one | an added row: the precedent the unreadable rule follows | "An unreadable `isolated` file is not an error, because isolation governs placement quality rather than validity; it leaves `IsolationKnown` false, and the doctor check says so in its own words." | agrees | Mirrors this unreadable-versus-zero distinction for the ring and MTU reads: an unreadable read never collapses to zero and never refuses a commit, and the owner's Linux-tagged post-config doctor check reports the unreadable state |
| `docs/features/interfaces.md` | Interface Discovery | `// Design:` of `iface/register.go`, `iface/cmd/manage.go`, `iface/cli/link.go`; modified | "Operator-facing interface operations resolve the logical name to its kernel device through the shared resolver before touching the kernel" | agrees | Both the MTU config/live checks and the offline `ze interface mtu` resolve logical names through the shared resolver before reading `IFLA_MIN_MTU`/`IFLA_MAX_MTU`; the static range widens to `68..65535` in the leaf and in `ownedMTU`, one declaration with `cmdMTU`. Page updated in this work |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists" | agrees | The spec adds no `request interface` command, no `ze-iface:interface-*` mutation RPC and no `ze interface migrate`; the MTU is judged where the operator sets it in the config and commits. The offline `ze interface mtu` AC-12 extends dispatches no RPC (it calls the kernel directly) and is none of the forbidden commands |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | Derived through `registry.go` only; the spec touches no BGP RIB, connected source or dependency declaration |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | anchored to `internal/component/iface/register.go` | "The resolver lives in the iface component, not in a standalone service and not as per-consumer translation." | agrees | The MTU bounds reader and the `iface-mtu-bounds` doctor check live in `internal/component/iface` and resolve logical names (`os-name`, `mac/match`) through the shared resolver, and the offline `cmdMTU` reaches the same reader |
| `docs/architecture/iface/management.md` | Two layers, not one flat list | anchored to `iface/register.go`, `ze-iface-conf.yang` | "Validation happens at the YANG layer, so an invalid MTU, an out-of-range VLAN ID or an unknown interface kind is rejected before any netlink call." | agrees | Static `68..65535` MTU range continues to validate at the YANG layer, and device-specific `IFLA_MIN_MTU`/`IFLA_MAX_MTU` bounds additionally reject invalid MTUs before any `LinkSetMTU` write |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | anchored to `iface/register.go`, `validate_semantic.go`, `registry.go`; modified | "Side-effect-free equivalent of `OnConfigVerify`, used by static, API and CLI validation" | departs | Under D-1, optimization host-bound checks (`ring rx/tx`, `rx-queues/tx-queues`) run only in `InProcessConfigVerifier` while live `OnConfigVerify` omits them so boot/reload warn-and-skip rather than fail hard (protocol-correctness bounds like `interface mtu` still run in both); also `BootEffect` no longer runs "after host tuning" once `host-tuning` owns `system/tuning` (D-2). Page updated in this work |
| `docs/features/ai-first.md` | Structured Diagnostics | `// Design:` of `internal/core/diagnostic/codes.go`, `internal/component/config/doctor.go` | "The readiness checks `ze doctor` runs report codes from the same table, which the package owning each dependency declares" | agrees | `config-host-backend` stays in `codes.go` with expanded host-bound description, `config-semantics` (`config/doctor.go`) declares `CodeConfigHostBackend` in `semanticsDoctorCheck().Codes`, and every new `doctor-*` code (`doctor-host-tuning-not-applied`, `doctor-vpp-dpdk-queues-unreadable`, `doctor-vpp-dpdk-queues-skipped`, `doctor-iface-mtu-bounds-unreadable`) registers from its owning package (`internal/plugins/host-tuning`, `vpp`, `iface`) via `diagnostic.Register` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | Does not alter kernel-vs-VPP data-plane mismatch refusal or `fib kernel`/`sysctl` exemptions |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Leaves data-plane mismatch evaluation untouched (superseded for start by the 2026-11-26 row below) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | Leaves VPP firewall verifier and `ze:backend` annotations untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | Uses `kernel` and `vpp` data-plane names consistently; introduces no legacy aliases |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Touches no BGP export filter or next-hop configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | Touches no BGP policy chain authoring forms |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Touches no BGP engine filter chain compilation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Touches no BGP next-hop folding or `wireOverride` provenance |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no BGP `policy { statement }` IPv4/IPv6 next-hop validation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Touches no BGP route origination or forwarding next-hop handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | Touches no BGP filter chain or `\| implied` display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Optimization tuning (`ring rx/tx`, `rx-queues/tx-queues`) warns and skips at start so `ze start` never exits over tuning; `interface <name> mtu` belongs to the interfaces, an essential service the row of 2026-11-29 takes out of this row ("hold for the additional services only"), so its boot refusal stops the start as D-1 rules (see the 2026-11-29 and 2026-11-30 rows below); reload refuses an invalid MTU whole, as this row's reload sentence says |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | An out-of-bounds `interface <name> mtu` is refused by `iface` at Stage 2, so ze does not start in service, and no part of the interface configuration is pruned or skipped to start anyway. `host-tuning` is not an essential service, and its optimization bound warns and skips without refusing, so it never holds the boot |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze exits 1 only when one of the management-plane plugins itself fails, since the management plane cannot then be served as written" | agrees | `interface` is a management-plane plugin, so an MTU refusal at boot is this case: ze exits 1, with the error naming the device, both bounds and the `set` fix (the Rework table above). The spec adds no central list of management-plane plugins and changes no failure handling, which is post-release work |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock" | agrees | Touches no BGP reactor, peer list or lock |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | Touches no BGP peer definition handling |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Touches no BGP neighbour retry |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall leaf |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no MPLS, RIB or FIB path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | Does not change kernel-feature-on-VPP start, commit, reload, or validate mismatch handling |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | Touches no `\| implied` rendering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | `host-tuning` registers through `registry.Register` with its `system/tuning` root and declares no custom bus bypass |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | Touches no bus `send > to` routing rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Touches no bus `receive > from` routing rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | Touches no bus message allow-lists |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | Touches no bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | Introduces no bus arbitration rules |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Touches no bus default display |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Adds no command paths or non-pipe presentation flags |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Touches no pipe operation, generic implementation or command override |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | Touches no restart marker, restart, reboot or restore path |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No command answer or renderer changes; refusals travel as validation and doctor rows already rendered |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | Touches no BGP command or pipe declaration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Reworked 2026-12-07 to follow it: the spec no longer changes `request interface mtu` (removed at HEAD), adds and restores no `request interface` command, and judges the MTU only where the operator sets it declaratively, by editing `interface <name> mtu` and committing (AC-10, AC-14). The offline `ze interface mtu` it keeps (AC-12) is not a `request interface` command and is not `ze interface migrate` |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Adds no engine operations; `host-tuning` uses existing config transaction callbacks |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Touches no event delivery queues |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload: the next handshake presents the certificate the configuration names, the listener keeps its socket and no session is closed, as the web and looking glass listeners do. The certificate stays in the configuration's `pki` block. In Thomas's words (voice-transcribed): "Keep the certificate in the configuration." and "In that case on commit we can perform the certificate change on the listener."" | agrees | Touches no fleet managed listener certificate reload |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”. An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline, through the post-release fleet web surface." | agrees | Touches no fleet web provisioning surface |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public, and one looking glass serves HTTP and HTTPS at the same time. Thomas's words, as voice-transcribed: "We should allow the looking glass to be HTTP. The information is public." and "We should be able to serve on both HTTP and HTTPS, not either." Asked where the choice lives and what happens to `ze.looking-glass.tls`, he answered "1a 2a": the choice is the `tls` leaf of each `server` entry, default true, and the environment variable is removed. The no-store rule applies to each entry: an entry that left `tls` unset serves HTTP with a warning on a daemon with no `database/` store and no named certificate, an entry that says `tls true` there is refused at start and at reload, and a reload does what a restart with the same config does" | agrees | Touches no looking-glass HTTP/HTTPS listener rules |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence. The approved Fleet reload design shares `managedCertificate` with startup because the daemon authority issues its unnamed leaf." | agrees | Touches no TLS material precedence |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting. A web server whose certificate name does not resolve is not started. The looking glass is judged one `server` entry at a time: an entry that says `tls true` with no certificate to present stays down, every entry that asks for TLS stays down when the named certificate does not resolve, and the other entries serve. Each is reported with its fix by an error line in the log under a doctor code and by `ze doctor`. A reload whose config cannot be served stays refused. This supersedes the start half of the row of 2026-11-23 above, which says a `tls true` entry "is refused at start": at start that entry stays down and the others serve, and at reload the config is still refused. Thomas's words, as voice-transcribed: "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; "reload stay refused"; "Should only that endpoint stay down while the others serve: yes"" | agrees | Touches no web or looking-glass TLS startup/reload behavior |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | Touches no VPP supervision ownership rules |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | Touches no VPP restart mechanism |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | Touches no VPP reconnect recovery |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Touches no VPP crash reflection |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss. This narrows the row "After a failure, when the VPP process is alive": Ze continues from where it is only through form (1) below, inside the timer, and a declared loss is never adopted" | agrees | Touches no VPP liveness timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. Ze is the only restarter: a systemd unit it drives does not restart VPP itself (Restart=no)" | agrees | Touches no VPP loss-handling or pidfd kill |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | ""Recovered" has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed (interfaces, LCP pairs, owned routes, PPPoE sessions) matches: Ze continues, with no kill and no withdrawal. Any mismatch means form (1) failed. (2) A forced restart (kill through the retained pidfd, exit proof) followed by a correct reconfiguration, exactly as at boot. Routes are withdrawn only when neither form succeeds within the recovery deadline and the crash-loop limit" | agrees | Touches no VPP recovery forms |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds within the recovery deadline and the crash-loop limit. This narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only then" | agrees | Touches no VPP restart route withdrawal |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts. No unit policy is required: Ze reads the unit's effective settings each time it acts on VPP, and adapts its restart to them. This supersedes the second sentence of the row "As soon as a loss is declared" (Ze the only restarter, Restart=no) and its forbids clause "or leaving the restart to systemd or another supervisor"; correcting that row needs Thomas's decision-change" | agrees | Touches no VPP systemd unit adaptation |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration. A second, separate limit then bounds the reconnect-and-verify attempt of form (1). When that limit expires without form (1), Ze makes the process terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP. This supersedes the row "One timer" (its single timer, "a declared loss is never adopted" and its forbids clause "a second window after the declaration"), and narrows the row "As soon as a loss is declared": the kill follows the second limit, not the declaration" | agrees | Touches no VPP reconnect-and-verify timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data ("We should take the presence of data as a sign that the software is still running and reconciliation may be then happening in the background."). Inside the reconnect-and-verify limit, the same pidfd-proven process answering over the API with the data Ze configured is the sign it is alive: Ze adopts it, with no kill and no withdrawal, and reconciles in the background, as the fib-vpp replay and sweep and the iface reconcile do. A mismatch the background reconciliation finds is repaired, not treated as a loss. Form (2) stays a forced restart followed by a correct reconfiguration, exactly as at boot. This narrows the row "Recovered has exactly two forms": a full readback match is no longer required, and a mismatch no longer fails form (1)" | agrees | Touches no VPP data-presence adoption |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past either, Ze withdraws: VPP-backed interfaces go down in Ze's model, so IGP and BGP react, and ze doctor reports it. Blackholing while Ze restarts inside both limits is accepted. The default values are proposed at design review for Thomas's approval. This adopts the recovery deadline and the crash-loop limit that the rows "Recovered has exactly two forms" and "Blackholing during the restart is accepted" carried as proposals, and narrows the row "When VPP could have crashed or stopped forwarding": Ze updates IGP and BGP peers only past a limit" | agrees | Touches no VPP crash-loop or recovery deadline |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the VPP-backed interfaces come up in Ze's model and the routes return by themselves, and ze doctor reports the state throughout. This narrows the crash-loop limit: past it Ze withdraws and keeps restarting" | agrees | Touches no VPP post-withdrawal retry backoff |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers. Ze's own protocol timers (BFD detection, OSPF and IS-IS dead intervals, BGP hold) keep running during recovery, as their RFCs say" | agrees | Touches no VPP protocol timer behavior during recovery |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed ("We should report but not refuse if the customers have changed the software, for example. It may mean that we have an out of date configuration. We should make sure the customer updates it but not cause a routing outage."). ze doctor names the process, the configured unit, that the configuration may be out of date, and the exact fix, and Ze keeps working with that process" | agrees | Touches no VPP API-socket pidfd unit check |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default, including the ones another program owns. `ze init --confirm` asks about each discovered device and writes only the ones the operator confirms" | agrees | Touches no `ze init` interface discovery or claim behavior |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else, an empty line included, is not accepted, and the same device is asked again" | agrees | Touches no `ze init --confirm` prompt handling |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | `host-tuning` is a compiled-in plugin (`internal/plugins/host-tuning`); external plugin query-mode schema discovery is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | Touches no gNMI listener or TLS rule |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer" | agrees | Touches no bus `rib` block or route distribution; `host-tuning` sends and receives no route |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | `host-tuning` is loaded by the `system/tuning` root the config names, never by an optional dependency edge, so it stays fail-closed as the row requires; it does not fail at boot over a ring bound because that bound warns and skips (D-1). `iface` is likewise a plugin the config names, so its MTU refusal stops the start rather than being dropped |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "`process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Touches no process grant or AS_SET origination |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Touches no config printer; the `set` fix lines in refusals use the full path form the parser accepts |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no grouped-list printing |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Adds no editor hint placement; host-bound refusals are commit and validate errors, not context-header hints |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Touches no list key handling; refusals name the `ethtool` and `interface` entries by the key the operator wrote |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | Touches no looking-glass listener |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Touches no restore path |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Touches no live restore staging |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | Touches no restart marker storage |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Touches no looking-glass authentication |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Touches no web login |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Touches no looking-glass JSON API |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Touches no RBAC enforcement |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | Touches no web redirect; the web editor commit keeps reaching `ValidateContent` |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Touches no `auth-mode` leaf |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Touches no looking-glass transport |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no RFC 8522 API |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled and check against it" | agrees | The widened `mtu` range and the reworded ring descriptions change YANG sources, which the cache hash detects and the build regenerates; nothing bypasses it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Only `.yang` sources are edited; no generated YANG Go file is committed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | Touches no editor key handling |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Touches no BGP route refusal accounting |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "On the appliance the image build places the built VPP bundle as files in the image's root file system" | agrees | Touches no VPP packaging, image content or install path |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | Touches no VPP start path |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | Touches no VPP version or patch set |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included" | agrees | Touches no appliance image build |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Touches no package build |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | Historical 2026-11-28 deferral superseded on 2026-12-30 by `3c5ba4d6da` (VPP is supported in the first release alongside the Linux kernel dataplane). The VPP half of this spec (the DPDK queue bound, its doctor check and its warn-and-skip in `startup.conf`) moved on 2026-11-28 to `spec-vpp-numa-smt`; this spec touches no VPP code directly |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together" | agrees | Derived through `cmd/ze/hub/`; the change there deletes only the host-tuning calls and touches no fleet alarm |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for Resource high at reconnect" | agrees | Touches no fleet resource alarm |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | Touches no fleet toast |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | Touches no fleet rollout |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The post-release device page offers the same authorized alarm rows" | agrees | Touches no fleet Alarms tab |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | Touches no `ze_fleet_ui` file, build tag or `feature-gates.txt` entry; `host-tuning` is an ordinary always-on plugin and links nothing of the fleet interface |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Adds no interop suite or scenario: nothing here reaches the wire (Interop Tests) |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | Touches no ExaBGP api-flow comparison |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | Touches no VPN helper |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that has never connected" | agrees | Derived through `internal/component/config/`; touches no fleet offline grace period |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-11-28 | "A Ze release is named by calendar version with a two-digit year" | agrees | Derived through `internal/component/config/` (the `system` package lies under it); touches no release name or update backend |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for Linux only" | agrees | Touches no self-update path |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Derived through `internal/component/iface/`; touches no FlowSpec next-hop emission |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | Touches no BGP adj-out rebuild or replay |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator runs `ze config validate <file>` locally, or `show config validation` through the daemon on SSH, MCP, REST or web.
- An operator commits in the SSH or web editor, through the REST or gRPC config API, via HTTP/SSH config upload, or through MCP / artifact session commit.
- An operator runs `ze doctor` or `show doctor`.
- An operator runs the offline `ze interface mtu <name> <bytes>` (the daemon's `request interface mtu` was removed on 2026-12-06; the MTU is set by editing `interface <name> mtu` and committing).
- The daemon boots (`OnConfigure`) or reloads (`OnConfigVerify` / `OnConfigApply`) `host-tuning` and `iface`.

### Transformation Path
1. The candidate becomes a `config.Tree`; `ToPluginMap` lowers it.
2. On validate and commit, `VerifyPluginConfigMapTransition` hands each owner its roots: `system/tuning` (`host-tuning`) and `interface` (`iface`).
3. Each owner's in-process verifier reads the host once per subject: the ring maxima through the ethtool wrapper, the MTU bounds through raw `RTM_GETLINK` (`IFLA_MIN_MTU`, `IFLA_MAX_MTU`) after resolving logical interface names through the shared resolver.
4. A value outside the host's bound becomes an `opererr` error marked `HostVerdict`, carrying the configured value, the host's number, the subject, the host name, the measuring process (`local process` or `daemon`), and the exact `set` fix. An unreadable subject produces no error.
5. `runValidation` and `ValidateSemantics` report every `HostVerdict` under `config-host-backend`; every commit surface refuses the commit with that message before anything is written.
6. The owner's post-config doctor check reads the same host and warns for a subject it could not read: `iface-mtu-bounds` (`doctor-iface-mtu-bounds-unreadable`) for existing kernel devices. The unreadable ring is the `host-tuning` doctor check of `spec-doctor-coverage-15-system` (AC-14).
7. At boot and reload (D-1):
   - `host-tuning` (`system/tuning`): live `OnConfigVerify` carries no host read; at `OnConfigure` / `OnConfigApply`, `setEthtoolRing` compares each direction with the maximum it just read, skips any direction above its maximum with a non-fatal `TuningError` logged at `Warn` under `doctor-host-tuning-not-applied`, and writes the other direction if it fits.
   - `iface`: both live `OnConfigVerify` (reload) and `OnConfigure` (boot) run the MTU device-bounds check and fail hard on an out-of-bounds MTU before kernel mutation (and for newly created devices, `applyAndPublish` -> `b.SetMTU` fails hard via `joinApplyErrors`). At boot the Stage 2 refusal reaches the required-plugin path (`optionalOnlyStartups`), so ze does not start and exits 1; at reload the transaction is refused whole and the running MTU stays.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Verifier and apply ↔ driver | `SIOCETHTOOL` through `ethtoolIoctl` (`ETHTOOL_GRINGPARAM`) | No |
| Verifier, live callbacks, and CLI ↔ kernel | `RTM_GETLINK`, attributes `IFLA_MIN_MTU`, `IFLA_MAX_MTU` | No |
| Config ↔ owner component | `InProcessConfigVerifier` and transaction callbacks (`OnConfigure`, `OnConfigVerify`, `OnConfigApply`), by registration | No |
| Doctor registry ↔ owner | `diagnostic.RegisterDoctorCheck` and `diagnostic.Register` from each owner's `init()` | No |

### Changed-Wire Census

**Search evidence:** scope `internal/`, `cmd/`, `pkg/`, `test/`; terms `config-host-backend`, `CodeConfigPluginVerify`, `HostVerdict`, `num-rx-queues`, `ETHTOOL_SRINGPARAM`. Positive control (re-read 2026-12-07): `runValidation` (`internal/component/config/cli/cmd_validate.go`, its `diagnostic.IsHostVerdict` branch) writes `config-host-backend` while `ValidateSemantics` (`internal/component/config/validate_semantic.go`, its `VerifyPluginConfig` loop) writes `config-plugin-verify` and `semanticsDoctorCheck().Codes` (`internal/component/config/doctor.go`) omits `CodeConfigHostBackend` for the same verifier error. Finding: no wire format or schema changes. Refusals travel in the existing validation result and `diagnostic.Diagnostic` shapes, doctor JSON keys (`code`, `severity`, `message`, `fix`, ...) are unchanged, `host-tuning` (`internal/plugins/host-tuning`) uses the existing `rpc.ConfigSection` transaction protocol with `ConfigRoots: []string{"system/tuning"}` and `WantsConfig: []string{"system/tuning"}` and adds no RPC fields, and `startup.conf`'s `num-rx-queues`/`num-tx-queues` lines keep their existing syntax (omitted per direction only on a D-1 boot/reload skip). The one emitted-value change is paired across producer and consumers: producer `ValidateSemantics` (`validate_semantic.go`) plus its declared code list `semanticsDoctorCheck().Codes` (`config/doctor.go`) emit `config-host-backend` (instead of `config-plugin-verify`) for `HostVerdict` errors; consumers are the doctor text/JSON renderers (`internal/component/doctor/doctor.go` `outputText`, `outputJSON`, which render the `Code` field generically) and any `.ci` test asserting doctor's code for a host verdict, which the implementation greps and updates in the same work.

### Integration Points
- The `host-tuning` registration (`registry.Register` from `init()` in `internal/plugins/host-tuning/`) - `ConfigRoots` and `sdk.Registration.WantsConfig` both `system/tuning`; its `InProcessConfigVerifier` runs the ring check and its `OnConfigure`/`OnConfigApply` call `host.ApplyTuning`, replacing the hub's `applyHostTuning` and `applyHostTuningFromMap`, while `internal/component/host` stays free of `internal/core/diagnostic` and the placement satisfies `pluginDirs` and `./le arch tier check`.
- The `iface` registration - `verifyIfaceConfig`, live `OnConfigVerify` and `OnConfigure` run the MTU device-bounds check, so validate, commit, reload and boot all refuse an out-of-bounds MTU (D-1).
- `cmdMTU` (the offline `ze interface mtu`) - calls the same device-bounds reader before `iface.SetMTU`; `ownedMTU` reads the one static `68..65535` declaration in `iface`.
- `ValidateSemantics` and `semanticsDoctorCheck` - map `diagnostic.IsHostVerdict` errors to `diagnostic.CodeConfigHostBackend` and declare that code.
- `CodeConfigHostBackend` - its description covers a host-reported bound; feature-owned `doctor-*` codes register through `diagnostic.Register` from `internal/plugins/host-tuning/` and `internal/component/iface/`.
- The DPDK queue check and its `startup.conf` warn-and-skip moved to `spec-vpp-numa-smt` (VPP is first-release under `3c5ba4d6da`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `ETHTOOL_GRINGPARAM` fills `rxMaxPending` and `txMaxPending` on the drivers Ze runs on, and a zero there means the driver reports no ring support rather than a limit of zero | `internal/component/host/ethtool_linux.go` declares the fields; the kernel ethtool ABI defines them | A zero read as a limit refuses every ring on that driver | Unit test over a fake `ringparam`, then a QEMU run on virtio-net, the driver the appliance boots with | unvalidated |
| A-2 | (Kept for the queue half, which validates it in `spec-vpp-numa-smt`; nothing here depends on it.) `ETHTOOL_GCHANNELS` reports the maximum receive and transmit queue counts for a NIC still on its kernel driver, and the netdev is found from the PCI address under `/sys/bus/pci/devices/<pci>/net/`; once `DPDKBinder.bindPCI` moves it to `vfio-pci` the read fails cleanly | `internal/component/vpp/dpdk.go` saves the previous driver, and `VPPManager.runWithOps` runs `writeStartupConf` before `bindAll`, so before the bind is the normal validate and boot-apply state | The queue check is unreadable in the common case and only warns | QEMU integration test binding and unbinding a device, asserting refusal before the bind, silence in doctor after the bind (D-3), and no refusal after | unvalidated |
| A-3 | `IFLA_MAX_MTU` and `IFLA_MIN_MTU` are present in `RTM_GETLINK` replies on Ze's kernel, and a `max_mtu` of zero means the device sets no ceiling of its own rather than a ceiling of zero | `vendor/golang.org/x/sys/unix/ztypes_linux.go` declares both; the vendored `vishvananda/netlink` link attributes do not expose them, so the read is a raw attribute read | The MTU check reads nothing, or refuses every MTU on a device with no ceiling | Unit test over a captured reply plus a QEMU assertion on a real link and on a dummy device; read the kernel's `dev_validate_mtu` in Ze's kernel source for the zero case | unvalidated |
| A-4 | Every commit surface reaches `VerifyPluginConfigMapTransition`: `ze config validate`, the SSH editor (`ConfigValidator.Validate` / `ValidateTransition`), the web editor (`newEditorFactory(zeconfigcmd.ValidateContent)`), HTTP/SSH config upload (`ValidateContent`), REST and gRPC (`configValidationHook` calling `ValidateContent` + `VerifyPluginConfigContentTransition`), and MCP / artifact commits (`artifact_session.go` calling `ValidateContent` + `ValidateTransition`, `config_detached.go` calling `ValidateTransition`) | Source verified 2026-11-26: `cmd_validate.go:38,650`, `validator.go:130,179`, `service_web.go:446,554`, `config_upload.go:119`, `api.go:37-40`, `artifact_session.go:60,113`, `config_detached.go:344`; MCP has no separate handcrafted commit handler and dispatches through the shared command registry | A surface would bypass `InProcessConfigVerifier` and commit an over-large ring or queue count | Verified by code trace across all seven surfaces; functional `.ci` tests cover validate, editor commit, and doctor | validated |
| A-5 | `os.Hostname` plus the measuring process label (`local process` vs `daemon`) names the measured host clearly enough for an operator to spot a wrong-host verdict | The daemon route (`show config validation` over SSH/API/MCP/web) runs in the daemon's process; offline `ze config validate` runs in the caller's process | Two hosts sharing a hostname could be confused without process provenance | Unit test `TestRingCheckMessageNamesEveryFact` and sibling queue/MTU message tests assert hostname and process role appear in every refusal | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | `ze config validate` becomes machine-dependent: the same file validates on one host and not another | A `.ci` that passes locally and fails in CI | That dependence is the point, bounded by the unreadable state. Functional tests force the host answer in a `zetest` build; only QEMU tests touch a real device |
| R-2 | Wrong host: an operator validates a router's file on a workstation with an interface of the same name on another driver, and gets a refusal or a pass about the workstation | A refusal naming the workstation's host name | Ze cannot know which host a file is for. The message names the host and the process that measured, so the operator sees it; validating on the router (`show config validation` over SSH) reads the router. "Unreadable refuses nothing" covers an absent or unreadable device only, never a present device on the wrong machine |
| R-3 | Widening the MTU ceiling to 65535 loses the completion hint the old ceiling gave | Completion offers 65535 on a NIC that takes 9216 | The refusal names the device's real maximum. Offering the host's maximum as completion is half (b)'s question, which is why R-3 is copied there |
| R-4 | A host probe per validate on a config with 200 interfaces issues 200 ioctls | Commit latency on a large config | One read per subject per verify, the result passed to the comparison, as `hostCPUInventory` is read once and passed to `validateAgainst` |
| R-5 | A driver or firmware change lowers a maximum, so an unchanged value is refused at the next commit of anything, or met at boot/reload | A commit of an unrelated change refused, or a boot/reload encountering a lowered limit | At commit: validate and commit agree, and the message names the new maximum; doctor reports it first through `config-semantics`. At boot/reload (D-1): ring and DPDK queue bounds warn and skip non-fatally so the router keeps booting; `interface mtu` fails hard because a wrong MTU breaks OSPF and similar protocols |
| R-6 | Keeping optimization host reads (`ring`, `queues`) out of live `OnConfigVerify` departs from `InProcessConfigVerifier` being the exact equivalent of `OnConfigVerify` | A reviewer reads the split as drift | Recorded as an intentional departure in `## Design documents` and documented in `registry.go`, `plugin-system.md`, and Layer 3 of `yang-config-design.md`: optimization host verdicts run in `InProcessConfigVerifier` only, while protocol-correctness bounds (`interface mtu`) run in both. `TestOptimizationLiveVerifyCarriesNoHostRead` and `TestIfaceMTUFailsHardAtBootAndReload` pin both halves |
| R-8 | An MTU that a NIC swap or a driver update made out of bounds stops ze from starting (exit 1), SSH included, so the operator needs the console to recover | A router that does not come back after a hardware change | This is D-1 read under the essential-service rows of `core-design.md` (2026-11-29, 2026-11-30), not a choice of this spec. The boot error and `ze config validate` on the box name the device, both bounds and the `set` fix, and `ze doctor` reports the same refusal under `config-host-backend` before the next restart when run after the change. `config-boot-mtu-above-device-max` pins the exit and its message |
| R-7 | Adding the `host-tuning` participant (`internal/plugins/host-tuning/`) changes startup ordering relative to `RunBootEffects` and adds `internal/plugins/host-tuning` to `plugin/all` | `TestRegisteredPluginNames` / `TestConfigSchemaRootsClaimed` or `arch tier check` fails | Placing `host-tuning` in edge plugin `internal/plugins/host-tuning` (under `internal/plugins/`, already in `pluginDirs`) avoids both the `diagnostic -> host` and `config/system -> host` import cycles and satisfies `./le arch tier check` (`engine-placement` and `non-engine-categories`); `host-tuning` parses `system/tuning` directly, updates `allowlist.json` and `plugin/all` snapshots via `./le repo update`, and updates `hub-architecture.md`, `crash-capture.md` and `plugin-system.md` in the same work |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A config that used to commit is refused on the three subjects only. A wrong probe refuses a legal ring, queue count or MTU and blocks a commit; for `interface mtu`, a wrong probe also fails boot or reload (D-1). Ring and DPDK queue bounds warn-and-skip at boot/reload and cannot stop a router from starting. Nothing on the wire changes and no session drops |
| How is it reverted? | Single commit revert per phase |
| Who else touches this path? | `spec-doctor-coverage-15-system` (the `host-tuning` doctor check, sharing `doctor-host-tuning-not-applied`), `spec-iface-ethernet-speed-duplex` (a NIC read in iface verify), `spec-yang-single-source-of-truth` (the same YANG leaves) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate` over a config setting `system tuning ethtool <if> ring rx` | → | ring check in `host-tuning` `InProcessConfigVerifier` | `TestRingCheckRefusesAboveTheDriverMaximum` |
| `ze config validate` over `interface <name> mtu` | → | MTU device-bounds check in `verifyIfaceConfig` | `TestMTUCheckRefusesOutsideTheDeviceBounds` |
| The offline `ze interface mtu <name> <bytes>` | → | the same device-bounds reader in `cmdMTU` | `TestMTUCommandAndLeafShareOneReader` |
| Live `OnConfigVerify` and `OnConfigure` of `host-tuning` | → | no host ring refusal; warn-and-skip at apply (D-1) | `TestOptimizationLiveVerifyCarriesNoHostRead` |
| Live `OnConfigVerify` and `OnConfigure` of `iface` with out-of-bounds MTU | → | MTU device-bounds check fails hard at boot and reload (D-1) | `TestIfaceMTUFailsHardAtBootAndReload` |
| `ze doctor` over an over-large ring | → | `config-semantics` under `config-host-backend` | `TestDoctorReportsAHostVerdictUnderTheHostCode` |
| An operator commits an over-large ring in the editor | → | the whole chain | `test/ui/config-validate-ring-above-driver-max.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `system tuning ethtool eth0 ring rx N`, N above the driver's reported receive maximum | `ze config validate` fails under `config-host-backend`; the message names N, the maximum, `eth0`, the host name and the measuring process, and its last line is the `set` command at the maximum | A ring at or below the maximum validates (AC-3) |
| AC-2 | The same for `ring tx` against the transmit maximum | The same refusal with the transmit maximum | As AC-1 |
| AC-3 | A ring at or below the driver's maximum | Validate passes and the `host-tuning` participant applies the value | Every value the driver reports it takes, because the check never narrows what the driver accepts |
| AC-4 | The ring parameters cannot be read: no such interface, a driver with no ring support, or a reported maximum of zero (A-1) | Validate refuses nothing; the `host-tuning` doctor check of `spec-doctor-coverage-15-system` AC-14 warns naming the interface and the reason under `doctor-host-tuning-not-applied` | Every value, because Ze has no number to judge against |
| AC-5 | The same over-large ring committed in the SSH editor, the web editor, REST, gRPC, HTTP/SSH upload, or MCP/artifact commit | The commit is refused with the AC-1 message before anything is written | Commits that leave the ring at or below the maximum |
| AC-6 | Boot or reload apply of `system tuning ethtool <if> ring rx/tx` with a direction above the maximum just read | `setEthtoolRing` skips writing any direction above its maximum, writes the other direction if it fits, and returns a `TuningError` naming the configured value, the maximum, the interface and the fix; `host-tuning` logs it as a non-fatal `Warn` under `doctor-host-tuning-not-applied`; any failed ioctl names the errno | A direction inside its maximum is still written, because the two directions are independent |
| AC-7 | Moved 2026-11-28 to `spec-vpp-numa-smt` (under the 2026-11-28 deferral, superseded on 2026-12-30 by `3c5ba4d6da`) | Now AC-9 of `spec-vpp-numa-smt` (DPDK `rx-queues` above the NIC maximum refused), with its tests and files | Nothing of it remains here |
| AC-8 | Moved 2026-11-28 to `spec-vpp-numa-smt` (under the 2026-11-28 deferral, superseded on 2026-12-30 by `3c5ba4d6da`) | Now AC-10 of `spec-vpp-numa-smt` (the same for `tx-queues`) | Nothing of it remains here |
| AC-9 | Moved 2026-11-28 to `spec-vpp-numa-smt` (under the 2026-11-28 deferral, superseded on 2026-12-30 by `3c5ba4d6da`) | Now AC-11 of `spec-vpp-numa-smt` (unreadable or `vfio-pci`-bound NIC, D-3 silence) | Nothing of it remains here |
| AC-10 | `interface <name> mtu N` on a device that exists, N above its `IFLA_MAX_MTU` or below its `IFLA_MIN_MTU` | Validate and commit fail under `config-host-backend`, naming N, the bound crossed, the logical name and the OS device name, the host, the measuring process and the `set` fix | An MTU inside the device bounds validates |
| AC-11 | `interface mtu` above 16000 that the device's bounds allow, up to 65535; an owned link requested with such an MTU | Validate passes and the value is applied; `ze-iface-conf.yang` `leaf mtu`, `ownedMTU` and `cmdMTU` agree on one static bound `68..65535`, the two Go readers reading one declaration (`ownedMTUMax` 16000 is gone) | Every value the device accepts, because the static range no longer copies a host fact; an owned link Ze creates is judged by the kernel at apply (AC-13) |
| AC-12 | The offline `ze interface mtu <name> <bytes>` outside the device bounds (reworked 2026-12-07: its `request interface mtu` half was removed with the command by the 2026-12-06 ruling and is not restored) | The command is refused before the kernel call, with the same bounds and wording as AC-10, from the same reader, and exits 1 | An MTU inside the bounds is applied as today; a device whose bounds cannot be read is left to the kernel, as AC-13 |
| AC-13 | The device does not exist yet (one Ze creates: dummy, veth, bridge, tunnel), is held by VPP, or its reply carries no bound attribute (or `max_mtu == 0`) | Validate refuses nothing; for an existing kernel device whose bounds could not be read, `iface-mtu-bounds` doctor check warns under `doctor-iface-mtu-bounds-unreadable` naming the device, the reason and the fix | Every value passes validate when there is no kernel device to ask; devices Ze creates are judged by the kernel at apply |
| AC-14 | Daemon start (`OnConfigure`), and `ze signal reload` / `request reload` (`OnConfigVerify` / `OnConfigApply`) of a hand-edited file, with a value outside a host bound that changed since the last commit (D-1) | The optimization bound `system tuning ethtool ring rx/tx` is NOT refused by live `OnConfigure` or `OnConfigVerify`: `host-tuning` warns and skips the over-maximum ring direction under `doctor-host-tuning-not-applied` (AC-6). (The DPDK queue half, `VPPManager.writeStartupConf` skipping an over-maximum queue line, moved 2026-11-28 to AC-12 of `spec-vpp-numa-smt`.) Protocol-correctness bound `interface <name> mtu` MUST fail hard at both boot (`OnConfigure`) and reload (`OnConfigVerify` before kernel mutation, and `applyAndPublish` -> `b.SetMTU` for newly created devices), refusing the bad MTU with the AC-10 wording rather than warning and skipping. At boot that refusal fails the start: `ze start` exits 1 and the log names the device, both bounds and the `set` fix (essential services hold the boot, `core-design.md` rows of 2026-11-29 and 2026-11-30); no interface is started with its MTU skipped or its entry pruned | Optimization values that still fit apply unchanged; on reload, a hard MTU refusal preserves the running interface configuration; an MTU inside the device bounds boots as today |
| AC-15 | Any refusal above, seen through `ze doctor` | `config-semantics` (`ValidateSemantics` and `semanticsDoctorCheck().Codes` in `internal/component/config/doctor.go`) reports it once, under `config-host-backend`, with the same message; the `host-tuning` check of `spec-doctor-coverage-15-system` is silent for a ring above the reported maximum | Other `config-plugin-verify` refusals keep their code |
| AC-16 | Local offline `ze config validate` on a workstation whose `eth0` sits on another driver vs `show config validation` through the daemon over SSH | The offline verdict is the workstation's and names its hostname and `local process`; through the daemon the verdict is the router's and names its hostname and `daemon` | Nothing is hidden: Ze cannot know which host a file was written for |
| AC-17 | `ze show diagnostic` for `config-host-backend` and each new doctor code (`doctor-host-tuning-not-applied`, `doctor-iface-mtu-bounds-unreadable`; the two `doctor-vpp-dpdk-queues-*` codes moved with AC-9 to `spec-vpp-numa-smt`) | `config-host-backend` is updated in `internal/core/diagnostic/codes.go` to cover host bounds and declared in `semanticsDoctorCheck().Codes` (`internal/component/config/doctor.go`); each feature-owned `doctor-*` code is registered via `diagnostic.Register` in its owning package's `init()` (`internal/plugins/host-tuning`, `internal/component/iface`) rather than in `codes.go`; each new doctor check declares the exact code it emits | None: every emitted code must resolve in `ze show diagnostic <code>` and disappear if its owning component is compiled out |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sets a ring larger than the NIC supports and commits | editor → tree → `host-tuning` in-process verifier → ethtool read → refusal naming the maximum | `test/ui/config-validate-ring-above-driver-max.ci` |
| 2 | Sets a ring the NIC supports | same path, no refusal, `host-tuning` `OnConfigApply` writes it via `applyEthtoolRing` | `test/ui/config-validate-ring-at-driver-max.ci` |
| 3 | Moved 2026-11-28 with the queue half: Story 3 is `spec-vpp-numa-smt`'s | - | - |
| 4 | Runs `ze doctor` with an over-large ring in the file | doctor → `config-semantics` → `config-host-backend` row | `test/ui/doctor-ring-above-driver-max.ci` |
| 5 | Sets an MTU of 9216 on a NIC whose maximum is 9000, then 9000 | validate → iface verifier → `RTM_GETLINK` → refusal, then pass | `test/ui/config-validate-mtu-device-bounds.ci` |
| 6 | Boots or reloads a router whose ring now exceeds a lowered driver maximum | `host-tuning` `OnConfigure`/`OnConfigApply` → AC-6 warning under `doctor-host-tuning-not-applied`; no start or reload refusal | `TestApplyRingRefusesAboveTheReadMaximum`, `TestOptimizationLiveVerifyCarriesNoHostRead`, plus the QEMU run |
| 7 | Boots or reloads a router whose `interface <name> mtu` exceeds the device's `IFLA_MAX_MTU` | `iface` `OnConfigure` / `OnConfigVerify` → `RTM_GETLINK` bounds check → hard failure naming device bounds before kernel mutation; at boot ze exits 1, at reload the reload is refused | `TestIfaceMTUFailsHardAtBootAndReload`, `test/plugin/config-boot-mtu-above-device-max.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRingCheckRefusesAboveTheDriverMaximum` | `internal/plugins/host-tuning/ring_check_test.go` | AC-1, AC-2 against a stated host | |
| `TestRingCheckAcceptsAtTheDriverMaximum` | same | AC-3 | |
| `TestRingCheckRefusesNothingWhenUnreadable` | same | AC-4, including a zero maximum | |
| `TestRingCheckMessageNamesEveryFact` | same | AC-1, AC-16: value, maximum, interface, host, process, `set` fix line | |
| `TestHostTuningParticipantAppliesAndReloads` | `internal/plugins/host-tuning/register_test.go` | D-2: `host-tuning` participant owns `system/tuning` (`ConfigRoots` + `WantsConfig`), runs verifier, logs `doctor-host-tuning-not-applied` on apply error | |
| `TestRingParamReadKeepsTheMaxima` | `internal/component/host/ethtool_test.go` | the read stops discarding the maxima and propagates errno | |
| `TestApplyRingRefusesAboveTheReadMaximum` | `internal/component/host/tuning_test.go` | AC-6, both directions independent, errno in the error | |
| `TestMTUCheckRefusesOutsideTheDeviceBounds` | `internal/component/iface/mtu_check_test.go` | AC-10, both `IFLA_MIN_MTU` and `IFLA_MAX_MTU` | |
| `TestMTUCheckAcceptsAboveTheOldCeiling` | same | AC-11 | |
| `TestMTUCheckRefusesNothingWithoutTheDevice` | same | AC-13, including a zero `max_mtu` | |
| `TestMTUCommandAndLeafShareOneReader` | same | AC-12 (the offline `ze interface mtu`) and AC-11 (`ownedMTU`, `cmdMTU` and the leaf range state one bound `68..65535`) | |
| `TestIfaceMTUDoctorWarnsWhenBoundsUnreadable` | `internal/component/iface/doctor_mtu_linux_test.go` | AC-13: emits `doctor-iface-mtu-bounds-unreadable` for unreadable existing kernel device | |
| `TestOptimizationLiveVerifyCarriesNoHostRead` | `internal/plugins/host-tuning/register_test.go` | AC-14, D-1: `host-tuning` live `OnConfigure`/`OnConfigVerify` carry no host ring read | |
| `TestIfaceMTUFailsHardAtBootAndReload` | `internal/component/iface/register_test.go` | AC-14, D-1: `iface` `OnConfigure` and `OnConfigVerify` fail hard on out-of-bounds MTU | |
| `TestDoctorReportsAHostVerdictUnderTheHostCode` | `internal/component/config/validate_semantic_test.go` | AC-15, AC-17: `ValidateSemantics` emits `CodeConfigHostBackend` and `semanticsDoctorCheck().Codes` declares it | |
| `TestEveryNewCodeIsDeclared` | `internal/plugins/host-tuning/doctor_codes_test.go`, `internal/component/iface/doctor_codes_test.go` | AC-17: each feature-owned code resolves via `diagnostic.Lookup` and matches its check declaration | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `system tuning ethtool <if> ring rx` | 1 to the driver's receive maximum | the maximum | 0 | the maximum plus 1 |
| `system tuning ethtool <if> ring tx` | 1 to the driver's transmit maximum | the maximum | 0 | the maximum plus 1 |
| `interface <name> mtu` | the device's minimum to its maximum, inside 68..65535 | the device maximum | the device minimum minus 1 | the device maximum plus 1 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `config-validate-ring-above-driver-max` | `test/ui/config-validate-ring-above-driver-max.ci` | Story 1, with the host answer forced in the `zetest` build | |
| `config-validate-ring-at-driver-max` | `test/ui/config-validate-ring-at-driver-max.ci` | Story 2 | |
| `config-validate-ring-unreadable` | `test/ui/config-validate-ring-unreadable.ci` | AC-4 | |
| `doctor-ring-above-driver-max` | `test/ui/doctor-ring-above-driver-max.ci` | Story 4 | |
| `config-validate-mtu-device-bounds` | `test/ui/config-validate-mtu-device-bounds.ci` | Story 5 | |
| `config-boot-mtu-above-device-max` | `test/plugin/config-boot-mtu-above-device-max.ci` | Story 7, AC-14: `ze start` with an MTU above the forced device maximum exits 1 and its log names the device, both bounds and the `set` fix; the same config with the MTU at the maximum starts | |
| QEMU ring and MTU reads | `./le test qemu`, integration tests in `internal/component/host` and `internal/component/iface` | A-1, A-3 on a real virtio-net device and a dummy device | |

The forced host answer follows `ze.test.kernelcap.force`: a private variable
registered and read only in a `zetest` build, so a shipped `ze` cannot be told
a false maximum.

### Interop Tests (Scope: protocol)
Not applicable: nothing reaches the wire. This is config validation and host
apply over local kernel/driver reads, the case `ai/rules/interop-and-goal-validation.md`
exempts.

## Subsystems changed

- `internal/component/host/` - the ethtool ring read keeps `rxMaxPending` and `txMaxPending` and every ethtool ioctl error carries the errno; a ring-bounds read is exported for the `host-tuning` verifier; `setEthtoolRing` compares each direction with the maximum it just read, skips an over-maximum direction with a non-fatal `TuningError`, and drops the `nolint` reasons that name the YANG range as the authority. The package stays free of `internal/core/diagnostic`. No `ETHTOOL_GCHANNELS` read is added here: its only consumer is the DPDK queue check, which lands with it in `spec-vpp-numa-smt` (AC-9 to AC-12)
- `internal/plugins/host-tuning/` (new) - the `host-tuning` edge plugin owning `system/tuning` (`ConfigRoots` and `WantsConfig`): its `InProcessConfigVerifier` runs the ring check and returns an `opererr` refusal marked `HostVerdict`; its live `OnConfigVerify` carries no host read; its `OnConfigure` and `OnConfigApply` call `host.ApplyTuning` and log each skip or failure at `Warn` under `doctor-host-tuning-not-applied`, which it registers through `diagnostic.Register` from `init()`
- `cmd/ze/hub/` - `applyHostTuning`, `applyHostTuningFromMap` and their start and reload call sites are deleted (D-2)
- `internal/component/plugin/all/` - the composition root regenerated by `./le repo update` with the `host-tuning` blank import, and its `testdata/` snapshots
- `internal/component/plugin/registry/` - the `InProcessConfigVerifier` field comment states the host-verdict split (optimization bounds verifier-only, protocol-correctness bounds in both)
- `internal/component/config/` - `ValidateSemantics` reports a `diagnostic.IsHostVerdict` error under `diagnostic.CodeConfigHostBackend`, and `semanticsDoctorCheck().Codes` declares that code
- `internal/component/config/claims/` - the `system` allowlist entry drops `ExtractTuningFromMap`, since `host-tuning` claims `system/tuning`
- `internal/component/config/system/yang/` - the `ring rx` and `ring tx` descriptions state the driver-maximum check at validate and commit and the warn-and-skip at apply
- `internal/core/diagnostic/` - the title and description of `config-host-backend` cover a host-reported numeric bound
- `internal/component/iface/` - the device-bounds reader (raw `RTM_GETLINK`, `IFLA_MIN_MTU` and `IFLA_MAX_MTU`, after the shared resolver) and its comparison, run by `verifyIfaceConfig`, live `OnConfigVerify` and `OnConfigure` (D-1); the `iface-mtu-bounds` post-config doctor check and its `doctor-iface-mtu-bounds-unreadable` code; the one Go declaration of the static bound `68..65535`, which `ownedMTU` reads (`ownedMTUMax` 16000 is deleted). The declaration lives here, not in `iface/cmd`, because `iface/cmd` imports `iface`, so `ownedMTU` cannot read a constant declared there
- `internal/component/iface/cmd/` - `MTUMin` and `MTUMax` are deleted: their one reader, `cmdMTU`, reads the `iface` declaration instead
- `internal/component/iface/cli/` - `cmdMTU` (the offline `ze interface mtu`) refuses a value outside the device bounds through the shared reader, before the kernel call; its comment "mirrors the daemon-side handler's validation", stale since `handleInterfaceMTU` was removed on 2026-12-06, is corrected
- `internal/component/iface/yang/` - `leaf mtu` widens to `range "68..65535"`, and its description names the device bounds and the boot and reload refusal
- `test/ui/` - the five `test/ui` functional tests named in the TDD Test Plan
- `test/plugin/` - the boot test `config-boot-mtu-above-device-max.ci` named in the TDD Test Plan

The pages this change edits are the ones the Documentation Update Checklist names.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No node is added |
| YANG validation constraints | Yes | `interface mtu` widens to `68..65535` matching `ze-iface-cmd.yang`; ring leaves already equal `uint16` (`1..65535`); queue leaves keep `uint8` |
| YANG custom validators | No | Host-bound checks live in `InProcessConfigVerifier` (plus live `iface` callbacks for MTU), not in `ze:validate` |
| CLI commands/flags | No | The offline `ze interface mtu` keeps its grammar and gains device-bounds refusal; `request interface mtu` was removed on 2026-12-06 and is not restored |
| CLI grammar (keyword before value) | N-A | No command added |
| Editor autocomplete | No | Completion of a host maximum is half (b)'s question (`spec-numeric-bound-authority-declaration.md`) |
| Functional test for new RPC/API | Yes | The six `.ci` files above: five under `test/ui/` and the boot test under `test/plugin/` |
| Pipe completeness | N-A | No command answer changes shape |
| Env var registration | Yes | The `zetest`-only forced-answer variable, registered via `env.MustRegister` only in `zetest` builds |
| Doctor check for runtime dependencies | Yes | `iface-mtu-bounds`, a Linux-tagged post-config check registered by `internal/component/iface`; the unreadable ring is `spec-doctor-coverage-15-system` AC-14; the VPP `vpp-dpdk-queues` check is `spec-vpp-numa-smt`'s |
| Doctor code per problem class | Yes | Over-maximum refusal: `config-host-backend` (declared in `internal/core/diagnostic`, reported by `config-semantics`, whose `semanticsDoctorCheck().Codes` declares it). Feature-owned through `diagnostic.Register`: `doctor-host-tuning-not-applied` (from `internal/plugins/host-tuning`, the apply-time ring skip or error `Warn`) and `doctor-iface-mtu-bounds-unreadable` (from `internal/component/iface`, post-config `iface-mtu-bounds`) |
| Prometheus counters/metrics | N-A | A refusal is a diagnostic |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP surface |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/<id>.md` for host tuning and interfaces |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`: accepted MTU values (`68..65535` static, device-bounded), no syntax change |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`: `config-host-backend` row and the offline `ze interface mtu` refusal outside device bounds |
| 4 | API/RPC added/changed? | No | No RPC changes |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`: lists the `host-tuning` participant (`system/tuning`) |
| 6 | Has a user guide page? | Yes | `docs/guide/configuration.md` (row 2); `docs/guide/vpp.md` moved with the queue half |
| 7 | Wire format changed? | No | See Changed-Wire Census |
| 8 | Plugin SDK/protocol changed? | No | The SDK is untouched |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC requirement |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`: the `zetest`-only forced host answer |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md`: the VyOS case |
| 12 | Internal architecture changed? | Yes | `docs/architecture/host/tuning.md`, `docs/architecture/host/inventory.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/diagnostics/crash-capture.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/doctor-and-health-checks.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/status.md` for the new doctor checks and codes; `docs/guide/plugins.md` for `host-tuning` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED at implementation time by `./le spec citation anchors spec plan/release/fixes/spec-config-bound-authority.md`; known anchored pages updated above (`host/tuning.md`, `host/inventory.md`, `hub-architecture.md`, `plugin-system.md`, `yang-config-design.md`, `doctor-and-health-checks.md`, `features/interfaces.md`) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/host/tuning.md` "expected, reported, and not retried" gains the numbers and commit-time refusal |

## Design presentation

### What changes

Two host-owned numeric bounds, `system tuning ethtool <if> ring rx/tx` and `interface <name> mtu`, are judged against the limits the driver or kernel reports (`ETHTOOL_GRINGPARAM`, and `RTM_GETLINK` `IFLA_MIN_MTU`/`IFLA_MAX_MTU`) at `ze config validate`, on every commit surface (SSH editor, web editor, REST, gRPC, HTTP/SSH upload, MCP/artifact commit), and in `ze doctor` under `config-host-backend`. Every refusal names the configured value, the host's reported bound, the interface, the hostname and measuring process (`local process` or `daemon`), and ends with the exact `set` fix. Host tuning moves from direct hub calls (`applyHostTuning`/`applyHostTuningFromMap`) into a registered `host-tuning` transaction participant owning `system/tuning`. At boot and reload, the ring, an optimization bound, warns and skips an over-maximum direction non-fatally under `doctor-host-tuning-not-applied`, while `interface <name> mtu` fails hard because a wrong MTU breaks OSPF and similar protocols: at boot ze does not start (the interfaces are an essential service and a management-plane plugin), at reload the reload is refused. The MTU is set by editing the config and committing, or offline with `ze interface mtu` (see `### Choices for Thomas`); the removed `request interface mtu` stays removed. An unreadable host refuses nothing; doctor warns under `doctor-iface-mtu-bounds-unreadable` for an existing kernel device whose bounds it cannot read. The third bound of the 2026-09-08 design, the DPDK queue count, moved on 2026-11-28 to `spec-vpp-numa-smt` (and VPP is first-release under `3c5ba4d6da`).

### Before and after

1. **Ethtool ring size above driver maximum**
   - Before: `ze config validate` passes `system tuning ethtool eth0 ring rx 8192`; at boot or reload, `applyHostTuning` logs a bare `ETHTOOL_SRINGPARAM failed for eth0` warning with no maximum and no errno.
   - After: `ze config validate` and every commit surface refuse under `config-host-backend`, reporting configured `8192`, driver max `4096`, interface `eth0`, hostname and process (`local process` or `daemon`), and `set system tuning ethtool eth0 ring rx 4096`. At boot/reload on a lowered driver max, `host-tuning` skips the over-max direction with a non-fatal `Warn` under `doctor-host-tuning-not-applied` naming both numbers, and still applies the other direction if it fits.
2. **VPP DPDK queue count above NIC maximum**: unchanged by this spec. Its before and after are `spec-vpp-numa-smt`'s (moved on 2026-11-28; VPP is first-release under `3c5ba4d6da`).
3. **Interface MTU bounds and surface agreement**
   - Before: `ze-iface-conf.yang` and `ownedMTU` cap `mtu` at `16000` while the offline `ze interface mtu` allows `65535`; setting `interface eth1 mtu 9216` on a `9000`-max NIC passes validate and fails mid-apply with a raw netlink error. (`request interface eth1 mtu 9216` no longer exists: the 2026-12-06 ruling made the MTU a config edit and `commit`.)
   - After: the leaf, `ownedMTU` and `ze interface mtu` share the static ceiling `68..65535`, and validate, every commit surface, the offline `ze interface mtu`, boot (`OnConfigure`) and reload (`OnConfigVerify`) all check `IFLA_MIN_MTU`/`IFLA_MAX_MTU` through the shared resolver and fail hard with both numbers, logical and OS names, hostname, process, and `set interface eth1 mtu 9000`. At boot that refusal stops the start, `ze start` exiting 1 with that line in its log, because the interfaces hold the boot; at reload the reload is refused and `eth1` keeps its running MTU.
4. **Doctor code alignment**
   - Before: `ze config validate` reported host verdicts under `config-host-backend` while `ze doctor` (`ValidateSemantics`) reported the same verifier error under `config-plugin-verify`.
   - After: both surfaces report every host verdict once under `config-host-backend`, and all new `doctor-*` codes register via `diagnostic.Register` from their owning packages.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `ze:validate` custom validators (the 2026-09-08 design) | Runs inside `LoadConfig` at boot and reload, refusing daemon startup on optimization bounds (contradicting D-1) and preventing post-config doctor checks from running |
| Numeric fields on `kernelcap.Capability` | `kernelcap` models feature presence (`present`/`absent`/`unknown`/`denied`) with no subject or numeric bound and refuses start unconditionally; merging two disjoint shapes into one struct creates a dual-meaning type (`plan/journal/field-carries-two-meanings.md`) |
| Keeping `applyHostTuning` in `cmd/ze/hub/main_system.go` beside a custom verifier hook (R-c) or `ze:validate` (R-b) | R-b breaks `yang-config-design.md`'s single-verdict walk and hides doctor rows; R-c adds a one-off verifier seam beside `InProcessConfigVerifier`. Thomas selected R-a (`host-tuning` participant on `system/tuning`, D-2) |
| Warning in `ze doctor` for DPDK NICs already bound to `vfio-pci` | Every healthy VPP router binds its DPDK NICs to `vfio-pci`, so warning would create permanent false-alarm noise. Thomas ruled silence for `vfio-pci`-bound NICs (D-3) |
| Querying VPP over binary API for queue maximum | Vendored `go.fd.io/govpp v0.13.0` binapi has no `dpdk` package and no `cli_inband` message |

### Documents departed from

- `docs/architecture/host/tuning.md`, section `Consequences and traps`: currently states `"Tuning errors are non-fatal. They are reported, and they do not block a config commit."` After this work, an ethtool ring size above the driver's reported maximum IS refused at validate and commit under `config-host-backend` (blocking the commit before anything is written), while apply-time tuning errors at boot and reload remain non-fatal and warn-and-skip under `doctor-host-tuning-not-applied`; tuning is applied by the `host-tuning` participant rather than direct hub calls.
- `docs/architecture/plugin/plugin-system.md`, section `Registration fields`: currently states for `InProcessConfigVerifier` `"Side-effect-free equivalent of OnConfigVerify, used by static, API and CLI validation"` and for `BootEffect` `"runs every registered effect in plugin name order, once, after host tuning"`. After this work, optimization host-bound checks (`HostVerdict`: rings and DPDK queues) run in `InProcessConfigVerifier` only while live `OnConfigVerify` omits them so boot/reload warn-and-skip (D-1), whereas protocol-correctness bounds (`interface mtu`) run in both; and `BootEffect` no longer references a hub-side host-tuning step because `host-tuning` owns `system/tuning` as a transaction participant (D-2).
- `docs/architecture/hub-architecture.md`, section `Boot effects`: currently states `"After host tuning and before the trend monitor starts, the hub runs the boot effect every registered plugin declared (Registration.BootEffect), once, in plugin name order"`. After this work, the hub's `applyHostTuning` and `applyHostTuningFromMap` are deleted and host tuning runs in the `host-tuning` transaction participant (`OnConfigure`/`OnConfigApply`), so `Boot effects` describes `RunBootEffects` running before the trend monitor without a preceding direct hub tuning call.
- `docs/architecture/diagnostics/crash-capture.md`, section `The kernel half`: currently states `"the daemon start path runs every registered boot effect once through registry.RunBootEffects, after host tuning and before the smart manager starts."` After this work, direct hub host tuning is removed in favor of the `host-tuning` participant, so `The kernel half` describes `RunBootEffects` running before the smart manager without referencing a preceding direct hub tuning call.

### Choices for Thomas

**C-1. Does the ruling of 2026-12-06 also remove the offline `ze interface up`, `down`, `mtu` and `mac`?**

The ruling (`plan/records/ruling-no-request-interface-mutations.md`) quotes
Thomas, voice-transcribed: "the other command for interface down/up, mtu and
changing the mac MUST also be done editing the configuration and not using
request commands". It removed the five `request interface` commands (`migrate`,
`up`, `down`, `mtu`, `mac`), and the decision rows of
`docs/architecture/api/commands.md` and `docs/features/interfaces.md` forbid
those five and `ze interface migrate` by name. They do not name the offline
`ze interface up`, `down`, `mtu` and `mac` (`internal/component/iface/cli/link.go`,
`cmdUp`, `cmdDown`, `cmdMTU`, `cmdMAC`). Those four run with no daemon, call
the kernel directly, and write no config: after `ze interface mtu eth1 9000`
the kernel holds 9000 while the config still says what it said, and the
running daemon, if there is one, is not told.

| | (a) Literal reading: the ruling removes the `request` commands only | (b) Wide reading: the ruling removes every imperative interface mutation, offline included |
|-|--------------------------------------------------------------------|--------------------------------------------------------------------------------------------|
| What stays | `ze interface up`, `down`, `mtu`, `mac` stay; `create`, `delete`, `unit`, `addr` stay under both answers (the ruling names none of them) | `ze interface up`, `down`, `mtu`, `mac` are deleted; `create`, `delete`, `unit`, `addr` stay |
| Operator types, on a NIC whose maximum is 9000 | `ze interface mtu eth1 9216` | `ze interface mtu eth1 9216` |
| Operator sees | The refusal of AC-12, before any kernel call, naming 9216, the device maximum 9000, `eth1`, the host and the fix, exit 1; `ze interface mtu eth1 9000` then prints `interface eth1 mtu 9000` | A refusal that the subcommand no longer exists, naming the fix `set interface eth1 mtu 9000` then `commit` (today an unknown subcommand prints only `error: unknown interface subcommand: mtu`, so the removal owes the fix line), exit 1 |
| AC-12 | As written: `cmdMTU` refuses outside the device bounds through the shared reader | Replaced: AC-12 becomes "`ze interface up`, `down`, `mtu` and `mac` are gone, and each names its config edit and `commit`"; the device-bounds half of AC-12 and of `TestMTUCommandAndLeafShareOneReader` is dropped, the `internal/component/iface/cli/` bullet changes from the refusal to the deletion (with `mtuUsage`, `macUsage`, `upDownUsage` and their entries in `ifaceCommands`), and `docs/guide/command-reference.md` drops the four commands. `MTUMin`/`MTUMax` go either way, and the one static declaration keeps `ownedMTU` and the leaf as its readers |

The spec follows (a) today, so AC-12 keeps `ze interface mtu`.

Recommendation: (a). The record and both decision rows spell out what goes
(the five `request` commands, the RPCs and `ze interface migrate`) and stop
there, and `ai/META-DECISIONS.md` asks that a reading which removes a feature
be confirmed rather than taken. The offline commands also serve the case the
ruling's reason does not reach: with no daemon there is no config transaction
to go through, and `ze interface up` beside `ze interface addr`, which stays
under both answers, is the tool `ze` itself offers to bring a link up by hand,
for instance to reach a box whose daemon does not start. If Thomas means (b), the deletion is a change of its own
(it is not a bound fix), and this spec then only drops its `cmdMTU` work.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - create the `host-tuning` participant in edge plugin `internal/plugins/host-tuning` with its registration and its doctor code, wire stub checks into `host-tuning` and the `iface` registration, delete `applyHostTuning`/`applyHostTuningFromMap` from the hub, update the claims allowlist and regenerate `plugin/all`
   - Tests: the Wiring Test rows (`TestRingCheckRefusesAboveTheDriverMaximum`, `TestMTUCheckRefusesOutsideTheDeviceBounds`, `TestMTUCommandAndLeafShareOneReader`, `TestOptimizationLiveVerifyCarriesNoHostRead`, `TestIfaceMTUFailsHardAtBootAndReload`, `TestDoctorReportsAHostVerdictUnderTheHostCode`)
   - Subsystems: `internal/plugins/host-tuning/`, `cmd/ze/hub/`, `internal/component/config/claims/`, `internal/component/plugin/all/`, `internal/component/iface/`
   - Verify: each wiring test compiles and fails on the stub
2. **Phase: The ring** - read keeps the maxima and errno, `host-tuning` verifier refuses above driver max, `setEthtoolRing` skips over-max directions non-fatally under `doctor-host-tuning-not-applied`, `ValidateSemantics` maps `HostVerdict` to `config-host-backend` and `semanticsDoctorCheck().Codes` declares it, expand `config-host-backend` description
   - Tests: ring, ethtool, tuning, `host-tuning` participant, `ValidateSemantics`/`semanticsDoctorCheck` and code-registration unit tests; `config-validate-ring-*`, `doctor-ring-above-driver-max`
   - Subsystems: `internal/component/host/`, `internal/plugins/host-tuning/`, `internal/component/config/system/yang/`, `internal/component/config/`, `internal/component/plugin/registry/`, `internal/core/diagnostic/`, `test/ui/`
   - Pages: `docs/architecture/host/tuning.md`, `docs/architecture/host/inventory.md`, `docs/architecture/hub-architecture.md`, `docs/architecture/diagnostics/crash-capture.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/config/yang-config-design.md`, `docs/guide/plugins.md`, `docs/guide/command-reference.md`
   - Verify: refusal prints the driver's number; doctor shows one `config-host-backend` row; boot/reload skips over-max direction with `doctor-host-tuning-not-applied`
3. **Phase: The DPDK queues** - moved on 2026-11-28 under the deferral of that day (superseded on 2026-12-30 by `3c5ba4d6da`, making VPP first-release): its work, tests and files are in `spec-vpp-numa-smt` (AC-9 to AC-12)
4. **Phase: The MTU** - raw `RTM_GETLINK` bounds read through the shared resolver, `verifyIfaceConfig` + live `OnConfigVerify`/`OnConfigure` fail-hard check (D-1), `iface-mtu-bounds` doctor check (`doctor-iface-mtu-bounds-unreadable`), offline `cmdMTU` refusal, one widened static `68..65535` declaration read by `cmdMTU` and `ownedMTU`
   - Tests: MTU check, boot/reload fail-hard, doctor check, and offline command unit tests; `config-validate-mtu-device-bounds`, `config-boot-mtu-above-device-max`
   - Subsystems: `internal/component/iface/`, `internal/component/iface/cmd/`, `internal/component/iface/cli/`, `internal/component/iface/yang/`, `test/ui/`, `test/plugin/`
   - Pages: `docs/features/interfaces.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/guide/status.md`
5. **Phase: QEMU proof** - prove A-1 and A-3 on real virtio-net and dummy devices (A-2 and the DPDK bind/unbind of D-3 moved with the queue half)
6. Each documentation and `features/` page edit lands in the phase whose code made it wrong.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-17 has an implementation at file:line |
| Correctness | Every refusal carries the configured value, the host's number, the subject, the hostname and measuring process (`local process` or `daemon`), and ends on its `set` fix |
| Correctness | Unreadable and zero are distinct answers: no probe returns zero, or the type maximum, as a limit (`ai/rules/principles.md`) |
| Data flow | The host is read once per subject per verify; no host ring read in `host-tuning` live `OnConfigure`/`OnConfigVerify`; `iface` MTU bounds check runs in both `verifyIfaceConfig` and live `OnConfigVerify`/`OnConfigure` (D-1) |
| Data flow | The MTU check resolves logical names through the shared resolver (`./le arch iface-resolution`) |
| Operator errors and doctor codes | Every refusal is an `opererr` error marked `HostVerdict`; every `Warn` line names its registered code (`doctor-host-tuning-not-applied`); feature-owned `doctor-*` codes register via `diagnostic.Register` in their owning package's `init()`, not in `codes.go` |
| Rule: `ai/rules/no-layering.md` | Hub's `applyHostTuning` and `applyHostTuningFromMap` are deleted, not kept beside the `host-tuning` participant |
| Rule: `ai/rules/stale-comments.md` | The `nolint` reasons, the ring descriptions, the MTU description, the `cmdMTU` comment that cites the removed daemon handler, and the claims allowlist are updated so none stays false |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The ring maxima are read | `git grep rxMaxPending internal/component/host/` shows a reader outside the struct |
| Hub direct tuning bypass deleted | `git grep applyHostTuning cmd/ze/` returns no hits |
| Both checks reach validate and commit | the wiring tests (`TestRingCheckRefusesAboveTheDriverMaximum`, `TestMTUCheckRefusesOutsideTheDeviceBounds`) |
| D-1 severity split holds | `TestOptimizationLiveVerifyCarriesNoHostRead` and `TestIfaceMTUFailsHardAtBootAndReload` |
| Doctor and validate agree on `config-host-backend` | `TestDoctorReportsAHostVerdictUnderTheHostCode` |
| Feature-owned codes registered via `diagnostic.Register` | `TestEveryNewCodeIsDeclared` across `internal/plugins/host-tuning` and `internal/component/iface`; `git grep CodeConfigHostBackend internal/core/diagnostic/ internal/component/config/` |
| Evidence | scoped runs only (by main thread): `./le test unit pkg path` over `./internal/component/host/...`, `./internal/plugins/host-tuning/`, `./internal/component/iface/...`, `./internal/component/config/`, `./internal/component/plugin/all/`, `./cmd/ze/hub/`; `./le config claims`, `./le plugin imports check`, `./le arch iface-resolution`, `./le arch tier check`; the named `.ci` files through `./le test ui` and `./le test functional plugin`; and `./le test qemu` for the real-device reads |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The subject name from a config path reaches a fixed-length ioctl name field, bounded as `ethtoolIoctl` bounds it; a PCI address is matched against its strict pattern before it builds a sysfs path |
| Fail closed or say something | An unreadable probe returns an explicit unknown, never a zero or a type maximum |
| Resource exhaustion | One probe per subject per verify |
| Error leakage | A refusal names an interface, a PCI address, a hostname, a process role, and two numbers; none is secret |
| Forced answers | The forced-answer variable exists only in a `zetest` build |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A-1, A-2 or A-3 breaks on a real device | STOP; the design of that check changes, report the reading |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The two polarities are one bug: VyOS refused a value the hardware accepted, Ze accepts a value the driver refuses. Both are a bound written where its owner is not.
- The 2026-09-08 design chose `ze:validate` because the extension's text says "runtime-determined valid sets". Read against the doctor page and the config door, that seam runs inside `LoadConfig`, refuses start and reload indiscriminately, and hides the post-config doctor rows. The host-verdict mechanism plus `InProcessConfigVerifier` (paired with live `iface` callbacks for MTU under D-1) gives the exact severity split Thomas ruled.
- The VPP CPU check is the precedent and departs from this spec twice: it refuses an unreadable inventory (as a host verdict), and it runs at start and reload because `VPPSettings.Validate` is called from `parseVPPTransaction`. This spec does not change it; whether those two points are defects is outside this spec's scope.
- Doctor already runs every in-process verifier (`config-semantics`), so a second doctor check for the over-maximum fact would report one fault twice. The owner checks report only what the verifier cannot say: that a readable-expected host device could not be read (staying silent for `vfio-pci`-bound DPDK NICs per D-3).
- The 2026-09-08 read of `internal/component/bgp/reactor/session_connection.go` (`socketRecvBufSize`) found the BGP buffer leaves are not host-bounded; that classification moves with half (b).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Judge ring, DPDK queue, and MTU bounds in their owners' `InProcessConfigVerifier`, marked `HostVerdict` | `ze:validate` (2026-09-08 choice); numeric sibling of `kernelcap` | `ze:validate` runs inside `LoadConfig`; `kernelcap` refuses start unconditionally and carries no subject. `InProcessConfigVerifier` + `HostVerdict` reaches validate, every commit surface, and doctor's `config-semantics` |
| Split boot/reload severity by failure class (D-1): warn-and-skip for rings and DPDK queues; fail hard for `interface mtu` | Uniform no-fail at boot/reload; uniform fail-hard at boot/reload | Buffer/queue sizing is optimization (a router must still boot on a lowered driver/NIC max); wrong MTU breaks OSPF and similar protocols and must fail hard |
| Register `host-tuning` transaction participant in `internal/plugins/host-tuning` owning `system/tuning` (`ConfigRoots` + `WantsConfig`) and delete hub `applyHostTuning`/`applyHostTuningFromMap` (D-2 R-a) | `ze:validate` on ring leaves (R-b); ad-hoc verifier hook in `config` (R-c); placing the participant in `internal/component/host` or `internal/component/host/tuning` | Brings `system/tuning` into the standard config transaction protocol and `InProcessConfigVerifier` seam without layering (`ai/rules/no-layering.md`), avoids the `diagnostic -> host` import cycle, lives under `internal/plugins` (already in `pluginDirs` for `./le repo update`), and passes `./le arch tier check` (`engine-placement` and `non-engine-categories`) |
| Stay silent in `ze doctor` for DPDK NICs bound to `vfio-pci` (D-3) | Permanent warning on every healthy VPP router | Bound to `vfio-pci` is the normal steady state of a running VPP router; warning teaches operators to ignore doctor |
| Register all new `doctor-*` codes via `diagnostic.Register` in their owning packages (`internal/plugins/host-tuning`, `vpp`, `iface`) | Adding feature `doctor-*` codes to `internal/core/diagnostic/codes.go` | `codes.go` holds only `config-*` and cross-cutting codes; feature-owned registration preserves compile-out and plugin ownership (`ai/rules/plugins.md`) |
| Do not extend `kernelcap` | Numeric fields on `Capability` | Its verdict is present, absent, unknown or denied with no subject; a merged struct carries two disjoint field sets (`plan/journal/field-carries-two-meanings.md`) |
| Widen `interface mtu` to `68..65535` here, with one static declaration across the leaf range, `ownedMTU` and the offline `cmdMTU` | Leave 16000 and defer | The bounds are readable (`IFLA_MAX_MTU`, `IFLA_MIN_MTU` vendored), and three copies disagreeing is part of the defect |
| Follow the 2026-12-06 ruling: drop every change to `request interface mtu` (removed at HEAD), keep AC-12 for the offline `ze interface mtu` only | Restoring `request interface mtu` to carry the check; dropping AC-12 whole | The rows of `commands.md` and `features/interfaces.md` forbid restoring it; the record removes exactly five `request interface` commands, so the offline command stays and keeps the agreed criterion |
| Read D-1's "fail hard at boot" through the essential-service rows: an `iface` Stage 2 refusal stops the start, ze exiting 1 | Starting with the interface left at its old MTU; skipping the bad interface | `core-design.md` rows of 2026-11-29 (essential services hold the boot, nothing pruned) and 2026-11-30 (a failing management-plane plugin exits 1) answer it; the required-plugin path already does it, so nothing new is built |
| Report the over-maximum fact once, through `config-semantics` | One doctor check per subsystem for it (2026-09-08) | `ValidateSemantics` already runs every in-process verifier in doctor, so a second check repeats the row; each owner registers only its unreadable-state check |
| The ring's over-maximum row belongs here, the `host-tuning` doctor check to `spec-doctor-coverage-15-system` | A second ring check in this spec | One check, one owner; that spec's AC-14 builds the check and stays silent for a ring above the reported maximum, sharing `doctor-host-tuning-not-applied` |
| Ask the NIC, never VPP, for the queue maximum | A VPP binary API call | The vendored `go.fd.io/govpp v0.13.0` binapi set holds no `dpdk` package and no `cli_inband` message |

## Known Limitations

- The DPDK queue count is not judged in this spec: that check lives in `spec-vpp-numa-smt` (moved on 2026-11-28; VPP is first-release under `3c5ba4d6da`). There, VPP is never asked: the check reads the NIC through `ETHTOOL_GCHANNELS` while it is on its kernel driver, and once VPP holds the device on `vfio-pci` the count cannot be judged and `ze doctor` stays silent (D-3).
- A device Ze creates (dummy, veth, bridge, tunnel) does not exist at validate time, so its MTU is judged by the kernel at apply (failing hard on refusal per D-1).
- The DPDK descriptor counts VyOS hit (`num-rx-desc`, `num-tx-desc`) are not leaves in Ze; nothing here adds them.

## Work Not Done

| Item | Home |
|------|------|
| The `ze:authority` declaration, the `./le config authority check` gate, the population count, the classification of every numeric leaf, `arp-ignore` (old A-4), old AC-1 to AC-6, old phases 1, 2 and 5, old A-5, A-6, R-2, R-4, R-7, and the declaration decisions | `plan/post-release/engineering/spec-numeric-bound-authority-declaration.md` |
| The `host-tuning` doctor check and its unreadable-ring row | `plan/post-release/features/spec-doctor-coverage-15-system.md` AC-14 |

Where the old criteria went: old AC-7, AC-8 are AC-1, AC-2; AC-9 is AC-3;
AC-10 is AC-4; AC-11 and AC-12 are AC-15 (one row through validation, under
`config-host-backend`, instead of a separate doctor check); AC-13, AC-14 are
AC-7, AC-8; AC-15 is AC-9; AC-16 is AC-10; AC-17 is AC-11 (the loopback 65536
story is dropped, because a `uint16` cannot hold 65536); AC-18 is AC-13; AC-19
is AC-11 and AC-12 without `ze:authority`; AC-20 is AC-17. Old R-1, R-3, R-5,
R-6 are R-1, R-3, R-4, R-5 here; R-3 is copied to the post-release spec. Old
A-1, A-2, A-3 are kept.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature code directories, not only test trees
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-17 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. GitHub CI verifies the pushed commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-config-bound-authority.md` only, in the same `./le commit create` script
