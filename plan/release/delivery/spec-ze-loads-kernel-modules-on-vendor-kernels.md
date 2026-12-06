# Spec: ze-loads-kernel-modules-on-vendor-kernels

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P2 |
| Subsystem | appliance |
| Release reason | Delivery: `ze install systemd` and the planned DEB and RPM packages install ze on Debian, Ubuntu, Rocky and Fedora, whose kernels ship the features ze needs as modules. Today a feature whose module is not loaded either refuses to start with no load path, or (conntrack helpers, the flowtable, the ingress policer) is accepted and does nothing. Installation is not usable until ze loads what its configuration needs and says what it could not load |
| RFC gaps | - |
| Depends | - |
| Phase | 1/7 |
| Handoff | - |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner Questions

Each row is a choice no RFC, agreed design or `ai/META-DECISIONS.md` rule answers. The design below is written to the recommended answer and names what changes under the other.

→ Decision: Thomas approved every recommendation on 2026-10-29: Q-1 (a), Q-2 (a), Q-3 (a), Q-4 (a). On 2026-12-06, Thomas approved Q-5 (a) to resolve the post-2026-11-28 security conflict between Q-3 (a) and `ze`-writable version directories on `/usr/local` standalone installs (`docs/architecture/cli/plugin-modes.md`, `## Design decisions`, 2026-12-06). The design below stands as written.

| # | Question | Options | Recommendation and why | What the other answer changes |
|---|----------|---------|------------------------|-------------------------------|
| Q-1 | A vendor kernel whose `/etc/os-release` names none of Debian, Ubuntu, Fedora, Red Hat (and rebuilds), Arch Linux or Alpine | (a) attempt the load anyway, log a WARN naming the ID, report it in `ze doctor`; (b) refuse to load, with what, why and the fix | (a). Loading is `modprobe -- <name>`, which behaves the same on every kmod system, and the start gate still refuses if the module did not arrive. A refusal turns a host that would work (openSUSE, Gentoo, Void) into one that refuses to start, and its only fix is `sudo modprobe` by hand, the same command ze would have run | AC-11 expects a refusal naming the unrecognised ID and the manual `sudo modprobe -- <module>` lines; the loader step 3 stops there |
| Q-2 | Does the feature need an operator switch, now that it acts only on vendor kernels? | (a) YANG leaf `environment daemon load-kernel-modules`, boolean, default `true`; (b) no switch at all; (c) the earlier proposal: leaf default `false` | (a). `ai/rules/config.md` makes a tunable a YANG leaf. Default on, because ze loads only modules the vendor ships and signs, only for features the operator's own configuration uses, and only off Ze's kernel; with it off, the start refusal's fix is the operator typing the same `modprobe`. The leaf keeps the feature optional (the META rule says "optional feature") for hosts that manage modules themselves. Default off would make every distro install refuse to start until the operator finds the leaf | (b): AC-12 and the env plumbing row go. (c): AC-3 and AC-14 need the leaf set first, and the refusal text names the leaf before `modprobe` |
| Q-3 | The shipped unit runs ze as user `ze` with only `privilege.DaemonCapabilities()` (`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, `CAP_BPF`; `internal/plugins/systemd/unit.go`), so the daemon itself can never load a module. How does a systemd-run ze load? | (a) the unit gains `ExecStartPre=+<ze> kernel module load` and the same line before the `kill -HUP` in `ExecReload`: a short-lived root step, the daemon's privileges unchanged (scoped by Q-5 to root-owned `/usr` package installs); (b) add `CAP_SYS_MODULE` to the unit's ambient and bounding sets; (c) neither: the daemon refuses with the `sudo modprobe` lines and the operator loads by hand | (a). `CAP_SYS_MODULE` lets a compromised daemon load any module the host carries, which is root in all but name; (a) holds root only for the one bounded step that reads the configuration and runs modprobe. `spec-release-distribution.md` makes the packaged unit keep "the existing capability and hardening contract from `BuildUnitFile`", so the choice reaches the packages through that one function | (b): no new command; AC-15 checks the capability sets instead, and the reload path loads in-daemon (AC-13 becomes a load). (c): AC-14 and AC-15 go, and the distro install path always ends in a manual step |
| Q-4 | Proof on a vendor kernel. `ai/META-DECISIONS.md` says VMs and test guests run Ze's kernel, never a stock distribution kernel, and that a test needing a kernel feature runs on Ze's kernel. This feature exists only off Ze's kernel, so no allowed guest can prove it | (a) run the vendor proof in the booted Debian 12, Ubuntu 24.04, Rocky 9 and Fedora VMs that `spec-release-distribution.md` AC-21 already needs for package evidence, as an exception for this feature; (b) a GitHub Actions `ubuntu-latest` runner (Ubuntu kernel, passwordless sudo); (c) no vendor-kernel proof: fixture tests only | (a). Those VMs must exist for the package matrix anyway, they cover three of the six families, and the proof runs the packaged unit end to end. (b) proves Ubuntu only and on a cloud kernel flavour. (c) leaves the real `modprobe`, signing and packaging behaviour (A-6, A-7, A-9) unproven, which `ai/rules/principles.md` does not allow for a claim of support | (b): AC-24 runs in a workflow job on the runner. (c): AC-24 is dropped, and the support claim for every distro stays "implemented, unverified" in `docs/guide/ze-install.md` |
| Q-5 | On 2026-11-28, `ze.service` moved to running the launcher script `<prefix>/bin/ze` with `/usr/local/lib/ze` owned by user `ze` on standalone `/usr/local` installs so self-updates need no root (`docs/architecture/cli/plugin-modes.md`). Running `ExecStartPre=+/usr/local/bin/ze ...` as root would let user `ze` replace the binary root executes. How should `/usr/local` standalone installs handle the root pre-step? | (a) emit `ExecStartPre=+` and the `ExecReload` root pre-step only via an explicit fail-closed opt-in (`UnitSpec.LoadKernelModulesPreStep`, set only by `/usr` package unit generation where `/usr/lib/ze` is root-owned, never inferred from zero-value `WritableZeHome == ""`); on `/usr/local` standalone installs omit the root pre-step and refuse missing modules with the `sudo modprobe` commands; (b) emit `ExecStartPre=+` on `/usr/local` too; (c) grant `CAP_SYS_MODULE` everywhere | (a). Keeps the least-privilege boundary on both install types: `/usr` DEB/RPM packages keep automatic loading because `/usr/lib/ze` is root-owned, while `/usr/local` standalone installs never execute a `ze`-writable binary as root | (b): `ze` user gains root on restart/reload of standalone installs. (c): daemon holds `CAP_SYS_MODULE` continuously |

## Task

Ze running on a standard distribution kernel loads the kernel modules its configuration needs with `modprobe`, as a feature of `ze` itself (`ai/META-DECISIONS.md`, "Test systems and labs"). `le` never carries it.

Owner decision built in (Thomas, relayed 2026-10-29): the loader detects the running kernel and loads only when it is NOT Ze's kernel. Ze's kernel builds the features in, so on it ze loads nothing. Supported vendor kernels: Debian, Ubuntu, Fedora, Red Hat (RHEL and its rebuilds), Arch Linux and Alpine.

What the work settles:

1. How ze tells its own kernel from a vendor kernel, from a marker the kernel build already guarantees.
2. How it identifies the vendor, and what it does on an unrecognised one (Q-1).
3. Which modules each feature needs, declared by the owning subsystem on its own `kernelcap.Capability` (registration, no central list).
4. When loading runs: daemon start before the capability gate and before the privilege drop; the systemd pre-step on root-owned `/usr` package installs (Q-3, Q-5); what a reload or standalone `/usr/local` install without `CAP_SYS_MODULE` does.
5. Whether an operator switch exists (Q-2).
6. `ze doctor` reporting.
7. The enrolment gap: the firewall flowtable, `nf_tables`, the traffic ingress policer, qdiscs and classifiers, flow sampling (`internal/plugins/flowexport/sampling`), interface mirroring (`internal/plugins/iface/netlink`), flow-export conntrack, and conntrack helpers register no kernel capability today.
8. Replacing, not layering: the three kernel-dataplane product `modprobe` call sites (conntrack helpers, l2tp, flow-export) move onto the one loader (`ai/rules/no-layering.md`). VPP is post-release (`ai/META-DECISIONS.md`, 2026-11-28), so VPP's VFIO `modprobe` (`internal/component/vpp/dpdk_linux.go`) is deferred to `plan/post-release/features/spec-vpp-embedded-runtime.md`.
9. Tests: unit tests over fixture inputs, functional tests through the real entry point, and a vendor-kernel proof (Q-4).

The starting proposal was `tmp/session/2026-10-29-105ec564-b63f-4d37-8f4c-87229450eb11/scratch/kmod/ze-modprobe-design.md`. Its citations were re-read; the corrections are in Design Insights.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/doctor-and-health-checks.md` - the kernel capability tier, "Four callers, one verdict", the test-only force variable
  → Decision: one enrolment yields four readers (doctor, daemon start, reload, `ze config validate`); the loader is a fifth action on the same enrolment, not a second registry
  → Constraint: "There is no operator override, by owner decision (2026-08-14)". The `load-kernel-modules` leaf is not an override: with it off the refusal stands
  → Constraint: a probe MUST NOT exec a binary (`Capability.Probe` comment, `internal/component/kernelcap/kernelcap.go`); the loader is the only exec, and it is not a probe
- [ ] `docs/architecture/appliance/kernel-profiles.md` - how the runtime profile is assembled from `kernel.config` plus `runtime.config`, and what `.require` enforces
  → Constraint: a `.require` entry must resolve to `=y` (`internal/appliance/kernelreq.go`, the "did not resolve to =y" refusal), so the manifest can hold only boolean symbols. `CONFIG_LOCALVERSION` is a string and cannot be required there
- [ ] `ai/doors/hub-engine.md` - start order and the one reload path
  → Constraint: "`ze` never links `internal/le`" (`TestNormalZeLinksNoInternalLe`), so the `-ze` suffix constant in `internal/le/interoplab/kernelcheck.go` cannot be reused by ze; the fact moves to a core package both import
  → Constraint: "One reload path": SIGHUP and a managed push both reach `doReload`
- [ ] `ai/doors/appliance.md` - the appliance boots Ze's kernel only
  → Constraint: gokrazy ships no `modprobe` (`internal/appliance/kernelreq.go` comment: "gokrazy ships no modprobe, so a transform built as a module is never loaded")
- [ ] `ai/rules/config.md` - leaf before env var; names derivable across YANG, env, Go and CLI
  → Decision: the switch is a leaf (Q-2), overridden by `ze.daemon.load-kernel-modules`
- [ ] `ai/rules/cli.md` - R9 root-namespace split (`kernel` is a YANG container, so root `kernel-module` fails grammar), structured `ResponseData` via `command.MustRegisterLocalData`
  → Decision: the local command is spelled `ze kernel module load` and returns structured `ResponseData` so pipes work
- [ ] `ai/rules/user-facing-errors.md` - what, why, the exact command; refuse before the work starts
  → Constraint: every refusal below uses `opererr` and ends in a command on its own line; systemd restart/reload remedies use `privilege.ServiceRemedy` / `privilege.RestartRemedy`
- [ ] `ai/rules/platform-linux.md` - QEMU proofs boot Ze's kernel; `needs-linux` and `caps=` markers
  → Constraint: the functional tests here do not need a real kernel feature (the kernel identity, the modprobe path and the module lists come from fixtures), so they run natively; only AC-24 needs a vendor kernel (Q-4)

### RFC Summaries (Scope: protocol)
- N-A: no protocol behaviour changes. The capabilities named here serve protocols, but this work changes only whether their kernel support is present.

**Key insights:**
- The marker is the release suffix `-ze`, set by `CONFIG_LOCALVERSION="-ze"` in `gokrazy/kernel/runtime.config` line 4, observed in cached runtime builds (now Linux 7.3). Consumers already rely on it (`internal/le/interoplab/kernelcheck.go`, `zeKernelReleaseSuffix`; `internal/le/setup/docker/kernel/dockerkernel.go`, `kernelLocalVersion`; plus four FIB integration tests). Nothing makes the runtime kernel build guarantee it yet.
- The shipped systemd unit runs ze as user `ze` from the first instruction, so "load before the privilege drop" alone never fires on a distro install (Q-3). Under Q-5, only root-owned `/usr` package installs opt in explicitly (`UnitSpec.LoadKernelModulesPreStep: true` in `internal/le/build/release/packages.go`) to emit the root pre-step; standalone `/usr/local` installs keep `ze`-writable version directories and never run a `ze`-writable binary as root.
- Three kernel-dataplane product modprobe call sites exist (conntrack helpers, l2tp, flow-export); VPP's fourth site is post-release and deferred.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/kernelcap/kernelcap.go` (`Capability`, `MustRegister`, `Evaluate`, `ProbeAll`, `ProbeSubsystems`, `Refuse`) - the enrolment: `Subsystem`, `Component`, `Kernel` (the `CONFIG_` symbol), `ConfigLeaf`, `Degrades`, `CodeAbsent`, `CodeUnknown`, `Order`, `InUse`, `Probe`; `StateDenied` for AppArmor/SELinux. No module-source field.
- [ ] `internal/component/kernelcap/modules_linux.go` (`LoadedModules`) - reads `/proc/modules`, nil for unreadable, empty for none; overridable by `ze.test.doctor.modules-file`.
- [ ] `internal/component/kernelcap/probe.go` (`ProcPath`, `forceEnv`, `ForceAnswersForTest`) - every procfs read goes through `ProcPath`, overridable by the private proc-root variable; `ze.test.kernelcap.force` exists only in a `zetest` build (`probe_force_zetest.go`).
- [ ] `internal/component/kernelcap/register_doctor_codes.go` - owns `diagnostic.Register` calls for kernelcap's own `doctor-*` codes (single-owner `doctor-*` codes are no longer added to `internal/core/diagnostic/codes.go`).
- [ ] `cmd/ze/hub/main.go` (`runYANGConfig`) - `kernelcap.Refuse(loadResult.Tree)` at line 768 on the loaded tree; `dropPrivileges()` at line 1472, after the PID file.
- [ ] `cmd/ze/hub/main_reload.go` (`runReloadContext`) - the same gate at line 794, before `ReloadConfig`, with the running configuration still serving; `cmd/ze/hub/filter_restore.go` line 111 also calls `kernelcap.Refuse`.
- [ ] `cmd/ze/hub/main_system.go` (`dropPrivileges`, `applyConntrackConfig`) - drop is a no-op when `ze.user` is unset; `applyConntrackConfig` calls `system.LoadConntrackModules` at start and reload.
- [ ] `internal/core/privilege/capabilities.go` (`DaemonCapabilities`) and `membership.go` (`ServiceRemedy`, `RestartRemedy`) - declares `CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, `CAP_BPF`; gates systemd restart/reload remedies on `MembershipZeService`.
- [ ] `internal/plugins/systemd/unit.go` (`BuildUnitFile`, `UnitSpec`), `doctor.go` (`parseServiceUnit`), `native_unit.go` (`validateNativePolicy`), `native_trust.go` (`trustedExecutable`) - `BuildUnitFile` writes `User=ze`, `Group=ze`, `ExecStart` via launcher `<prefix>/bin/ze`, `AmbientCapabilities=` and `CapabilityBoundingSet=` from `privilege.DaemonCapabilities()`, `NoNewPrivileges=true`, and `ReadWritePaths=<WritableZeHome>` on standalone `/usr/local` installs; `parseServiceUnit` currently marks `ExecStartPre` as `unit.unsupported`, which `validateNativePolicy` refuses.
- [ ] `internal/component/config/system/conntrack_linux.go` (`LoadConntrackModules`) and `conntrack_helpers.go` (`conntrackHelpers`) - modprobe of `nf_conntrack_<helper>`; returns `nil, nil` when no modprobe is on PATH; `nfs` and `sqlnet` were already removed from `ze-system-conf.yang` (lines 415-427) and all 10 real helpers are already `=y` in `gokrazy/kernel/kernel.config` and pinned in `gokrazy/kernel/kernel.require`.
- [ ] `internal/component/l2tp/kernel_linux.go` (`probeKernelModules`) and `internal/component/l2tp/subsystem.go` - modprobe `l2tp_ppp` then `pppol2tp`, 10 s each, failing the subsystem start; bypassed by `ze.l2tp.skip-kernel-probe` (68 files under `test/`, `internal/`, `cmd/`; `ze.l2tp.disable-kernel-dataplane` already separates dataplane disabling).
- [ ] `internal/plugins/flowexport/conntrack_setup_appliance_linux.go` (`loadConntrackModules`) - `ze_appliance` build only; modprobe of `nf_conntrack`, `nf_conntrack_netlink`, 10 s bound, failures at debug.
- [ ] `internal/plugins/flowexport/sampling/tc_linux.go` (`SetupSampling`), `psample_linux.go` (`NewPsampleReader`) - installs `clsact`, `matchall`, `act_sample`, `psample`; no kernelcap enrolment.
- [ ] `internal/plugins/iface/netlink/mirror_linux.go` (`MirredAction`) and `kernelcap_linux.go` - installs `act_mirred` mirroring; enrolls only `wireguard` and `xfrm-interface` today.
- [ ] `internal/plugins/firewall/nft/doctor_linux.go` - standalone doctor check that `nf_tables` is in `/proc/modules`; no kernelcap enrolment. `internal/component/firewall/yang/ze-firewall-conf.yang` line 1002 - `list flowtable`, `ze:backend "kernel"`.
- [ ] `internal/plugins/traffic/netlink/policer_linux.go` (`ingressPolicerFilter`) and `translate_linux.go` (`translateQdisc`, `translateFilter`) - installs `act_police`, qdiscs (`htb`, `hfsc`, `fq`, `fq_codel`, `sfq`, `tbf`, `netem`, `prio`), classifiers (`fw`, `u32`); no kernelcap enrolment.
- [ ] `internal/plugins/fib/kernel/kernelcap_linux.go` (`mpls`, `mpls-transit-mtu`, `srv6-encap`, `srv6-forward-ttl`, `srv6-forward-frag`) and `nexthop_linux.go` (`buildMPLSEncap` installs `LWTUNNEL_ENCAP_MPLS` / `mpls_iptunnel`).
- [ ] `internal/plugins/container/kernelcap_linux.go` (`container-cpu-limit`, `CONFIG_CFS_BANDWIDTH`, built-in bool) - added since 2026-10-29; needs a module-source declaration.
- [ ] `internal/le/interoplab/kernelcheck.go` (`zeKernelReleaseSuffix`), `internal/le/setup/docker/kernel/dockerkernel.go` (`kernelLocalVersion`), `internal/appliance/kernelreq.go`, `internal/appliance/cmd_kernel.go` (`validateRuntimeKernelTree`), `gokrazy/kernel/runtime.config`, `gokrazy/kernel/kernel.config`, `gokrazy/kernel/kernel.require`.

**Behavior to preserve:**
- The four-caller verdict and its texts for a capability that is absent on Ze's kernel.
- `ze doctor` and `ze config validate` never change the host.
- A reload refused by the capability gate leaves the running configuration serving.
- The force variable stays `zetest`-only; no shipped build reads a test override.
- `system conntrack module` keeps loading helpers on a distro kernel.
- Standalone `/usr/local` installs keep `ze`-writable version directories and never execute a `ze`-writable binary as `root`.

**Behavior to change:**
- A capability enrolment declares where its kernel support comes from: named modules, built in only, or Ze's kernel only.
- Off Ze's kernel, an in-use capability's modules that are neither loaded nor built in are loaded before the start gate judges.
- The l2tp, conntrack-helper and flow-export modprobe calls are deleted; their modules become declarations on enrolments. (VPP's VFIO modprobe is deferred post-release.)
- The firewall flowtable, `nf_tables`, the traffic ingress policer, qdiscs and classifiers, flow sampling (`flowexport/sampling`), interface mirroring (`iface/netlink`), flow-export conntrack, and conntrack helpers get enrolments; all existing enrolments (including SRv6 and `container-cpu-limit`) declare their module source.
- The unit `BuildUnitFile` writes gains an explicit fail-closed opt-in (`UnitSpec.LoadKernelModulesPreStep`, set only by `internal/le/build/release/packages.go` `PackageUnitContent` for root-owned `/usr` package installs, and refused if `WritableZeHome != ""`) that emits the root pre-step (`ExecStartPre=+` and `ExecReload` pre-step running `ze kernel module load`), and `parseServiceUnit` / `validateNativePolicy` admit that exact pre-step only for verified root-owned `/usr` package installs while continuing to refuse arbitrary `ExecStartPre` directives and any root pre-step on `/usr/local`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|------------------------------------------------------------------|
| Kernel capability enrolment and four-caller verdict | `internal/component/kernelcap/kernelcap.go` (`Capability`, `MustRegister`, `Evaluate`, `ProbeAll`, `Refuse`), `modules_linux.go` (`LoadedModules`), `probe.go` (`ProcPath`), `register_doctor_codes.go`; `docs/architecture/doctor-and-health-checks.md` ("Four callers, one verdict", "Four states, and the third one is why this is safe") | Enrolls per-subsystem kernel capabilities, reads `/proc/modules` and procfs probes with zero external binary execs (`TestCapabilityProbeExecsNoBinary`), and drives doctor, daemon start (`cmd/ze/hub/main.go` `runYANGConfig`), reload (`cmd/ze/hub/main_reload.go` `runReloadContext`), filter restore (`cmd/ze/hub/filter_restore.go`), and `ze config validate` without loading modules | Extends `Capability` with a module-source declaration and adds the vendor-kernel loader in a sibling child package `internal/component/kernelcap/loader` (preserving `TestCapabilityProbeExecsNoBinary` over `internal/component/kernelcap/`), called before `kernelcap.Refuse` in `runYANGConfig`, reusing `LoadedModules`, `ProcPath`, `register_doctor_codes.go`, and refusal/warning rendering rather than building a second registry |
| Per-subsystem ad-hoc `modprobe` callers | `internal/component/config/system/conntrack_linux.go` (`LoadConntrackModules`), `internal/component/l2tp/kernel_linux.go` (`probeKernelModules`), `internal/plugins/flowexport/conntrack_setup_appliance_linux.go` (`loadConntrackModules`) | Three kernel-dataplane subsystems invoke `modprobe` directly with separate timeouts, error handling, and hardcoded module lists | Replaces all three kernel-dataplane ad-hoc `modprobe` paths (`ai/rules/no-layering.md`), moving their module lists onto each owner's `kernelcap.Capability` enrolment so one loader handles all of them (VPP's fourth site in `internal/component/vpp/dpdk_linux.go` is post-release and deferred) |
| Standalone firewall nftables doctor check | `internal/plugins/firewall/nft/doctor_linux.go` (`nftDoctorCheck`, `checkFirewallNftables`) | Checks `/proc/modules` for `nf_tables` as a standalone doctor check outside `kernelcap` | Replaces it (`ai/rules/no-layering.md`) with the `firewall-nftables` `kernelcap.Capability` enrolment so all four callers and the vendor loader share one verdict |
| Environment-block to env-var plumbing | `internal/component/config/apply_env.go` (`envPlumbingTable`, `ApplyEnvConfig`) | Maps YANG leaves under `environment` onto registered `ze.*` env keys | Extends `envPlumbingTable` with one row mapping `environment daemon load-kernel-modules` to `ze.daemon.load-kernel-modules` via the owning `EnvKey*` constant |
| Local structured CLI command registration | `internal/component/command/local_data.go` (`command.MustRegisterLocalData`) | Registers local CLI commands returning structured `ResponseData` so pipes (`\| json`, `\| table`, `\| yaml`) work consistently | Extends it by registering `ze kernel module load` through `command.MustRegisterLocalData` rather than printing raw formatted text |
| Systemd unit generation, native unit validation, and package unit derivation | `internal/plugins/systemd/unit.go` (`BuildUnitFile`, `UnitSpec`), `doctor.go` (`parseServiceUnit`), `native_unit.go` (`validateNativePolicy`), `internal/le/build/release/packages.go` (`PackageUnitContent`), `internal/core/privilege/membership.go` (`ServiceRemedy`, `RestartRemedy`) | `BuildUnitFile` generates a hardened unprivileged unit (`User=ze`, `privilege.DaemonCapabilities()`, no `CAP_SYS_MODULE`); `PackageUnitContent` builds the `.deb`/`.rpm` unit from it; `validateNativePolicy` refuses `ExecStartPre` | Extends `UnitSpec` with explicit fail-closed `LoadKernelModulesPreStep bool` (set only by `PackageUnitContent` for root-owned `/usr` package installs, ignored/refused when `WritableZeHome != ""`), extends `parseServiceUnit` and `validateNativePolicy` to admit Ze's pre-step only on verified root-owned `/usr` package installs, and reuses `privilege.ServiceRemedy`/`RestartRemedy` for refusal fix lines |
| Runtime kernel validation and `-ze` release marker | `internal/appliance/cmd_kernel.go` (`validateRuntimeKernelTree`), `gokrazy/kernel/runtime.config` (`CONFIG_LOCALVERSION="-ze"`), `internal/le/interoplab/kernelcheck.go` (`zeKernelReleaseSuffix`), `internal/le/setup/docker/kernel/dockerkernel.go` (`kernelLocalVersion`) | `validateRuntimeKernelTree` checks built kernel artifacts and `=y` requirements; `zeKernelReleaseSuffix` lives in `internal/le/` | Extends `validateRuntimeKernelTree` to refuse any runtime kernel build whose release does not end in the `-ze` suffix, and moves the suffix constant to `internal/core/kernelrelease` shared by `ze` and `le` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/doctor-and-health-checks.md` | Four callers, one verdict | `// Design:` of `internal/component/kernelcap/kernelcap.go`; modified | "There is no operator override, by owner decision (2026-08-14)" | agrees | `load-kernel-modules` controls only whether ze runs `modprobe` on a vendor kernel; with it off, an absent non-degrading capability still refuses start |
| `docs/architecture/doctor-and-health-checks.md` | Four states, and the third one is why this is safe | `// Design:` of `internal/component/kernelcap/kernelcap.go`; modified | "A capability whose absence only weakens its subsystem says so in `Degrades`, the text the warning carries." | agrees | Ze-kernel-only `Degrades` capabilities (`mpls-transit-mtu`, `srv6-forward-ttl`, `srv6-forward-frag`) keep their `SeverityWarning` / start-continues contract on vendor kernels while skipping `modprobe` |
| `docs/architecture/doctor-and-health-checks.md` | Four states, and the third one is why this is safe | `// Design:` of `internal/component/kernelcap/kernelcap.go`; modified | "`TestCapabilityProbeExecsNoBinary` holds the rule over the package's source." | agrees | The `modprobe` loader lives in sibling child package `internal/component/kernelcap/loader`, keeping `internal/component/kernelcap/` completely free of `os/exec` so `TestCapabilityProbeExecsNoBinary` holds unmodified |
| `docs/architecture/appliance/kernel-profiles.md` | Built in or loadable | Required Reading; `gokrazy/kernel/runtime.config` | "A networking feature never depends on module loading." | agrees | Ze's own `-ze` kernel builds every networking feature in, and the loader stops immediately without executing `modprobe` when the release ends in `-ze` |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "places an inline `# implied: ...` comment on the same line" | agrees | This spec changes no implied-filter display or config printer behavior |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Everything on the bus is a participant named by its configuration path." | agrees | This spec adds no bus participant and does not change bus naming or registration |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "replaces the destinations its messages have by registration; it never adds to them" | agrees | Bus `send > to` routing semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Bus `receive > from` filtering semantics are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | Bus allow-list enforcement is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "compile into one filter per participant. A disagreement between the two places" | agrees | Bus filter compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The bus does not arbitrate between participants: no exclusive-role rule" | agrees | Bus arbitration policy is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "One display shows every registered default beside what the operator wrote" | agrees | Bus default display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | gNMI listener TLS policy is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | BGP and bus RIB routing controls are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The pipe wins: a command path names the subject and stops" | agrees | `ze kernel module load` names the action with no rendering flags and exposes structured output through the pipe layer |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "A pipe operation works on the answer of the command before it." | agrees | `ze kernel module load` registers through `command.MustRegisterLocalData` returning structured `ResponseData` so generic pipe operations work unchanged |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | BGP graceful-restart marker reservation is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `internal/plugins/systemd/unit.go` | "Every engine operation names the message it carries or `none` with a reason" | agrees | No engine RPC operation or plugin authorization profile is changed |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `internal/plugins/systemd/unit.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Plugin event delivery is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `internal/plugins/systemd/unit.go` | "a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Plugin optional-dependency startup failure policy is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `internal/plugins/systemd/unit.go` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | ExaBGP `AS_SET` origination grant is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `cmd/ze/hub/main.go`; `// Design:` of `conntrack*.go`, `apply_env.go`; modified | "The short form at the edge of the tree is a screen display only." | agrees | The new `load-kernel-modules` boolean leaf follows the existing YANG config printer and parser rules unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `cmd/ze/hub/main.go`; `// Design:` of `conntrack*.go`, `apply_env.go`; modified | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Grouped list printing is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `cmd/ze/hub/main.go`; `// Design:` of `conntrack*.go`, `apply_env.go`; modified | "A validation hint whose line is the line that opens a context" | agrees | Config editor validation hint rendering is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `cmd/ze/hub/main.go`; `// Design:` of `conntrack*.go`, `apply_env.go`; modified | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Deactivated list-entry key uniqueness is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Kernel-only feature enrolments (`firewall-flowtable`, `traffic-ingress-policer`, etc.) check their backend predicate and do not relax VPP mismatch refusals |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts stay untouched; this spec extends the existing kernel-capability gate |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | `firewall-flowtable` enrolment's `InUse` predicate matches only when the firewall backend is `kernel` and a flowtable is configured |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | All new `InUse` predicates match the `kernel` backend selector, never retired `netlink`/`nft`/`tc` names |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP export next-hop policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | BGP policy statement authoring is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | BGP built-in next-hop chain steps are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | BGP export next-hop folding is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP explicit next-hop validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP forwarded vs originated next-hop rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | BGP implied-filter publication is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Additional service-block isolation is untouched; this spec runs the loader before the existing `kernelcap.Refuse` gate and preserves its `Degrades`-vs-hard-refusal contract |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix." | agrees | Start-time VPP/kernel mismatch exclusion runs before `kernelcap.Refuse`, so excluded kernel features are not in use and trigger no module load |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | Essential-service boot holding (`firewall`, `interface`, `fib`, routing) stays intact; firewall `nf_tables` and flowtable capabilities refuse start when absent |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Mandatory-plugin boot failure policy is untouched (post-release per `ai/META-DECISIONS.md`) |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | BGP reactor peer-list publication is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members" | agrees | BGP peer validation and error reporting are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP neighbor retry on commit is untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall term address leaf-lists are untouched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `cmd/ze/hub/main.go`, `main_system.go`; `// Design:` of `firewall/nft/doctor_linux.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS ingress/transit route distribution is untouched; `mpls` enrolment declares `mpls_router` and `mpls_iptunnel` for both paths |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener" | agrees | Managed hub TLS certificate reload is untouched |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | Fleet web configuration provisioning is untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Looking glass HTTP/HTTPS listener rules are untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Listener TLS precedence is untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "A certificate that cannot be presented never stops ze from starting." | agrees | Start-time TLS certificate handling is untouched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | RFC 8522 API transport policy is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Backup filter-record restoration is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Live filter-restore staging is untouched (`filter_restore.go` keeps its `kernelcap.Refuse` call) |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Keep the BGP graceful-restart marker beside the database" | agrees | BGP graceful-restart marker storage is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Looking glass auth-mode requirement is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Web/LG login mechanisms are untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Web/LG JSON API auth is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Looking glass RBAC enforcement is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | Web/LG unauthenticated redirect is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | `secret` authentication naming is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Looking glass public-service mode is untouched |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cmd/ze/hub/main.go` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | RFC 8522 API auth/TLS rule is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/hub/yang/ze-hub-conf.yang` | "we should use/store the hash of the yang we pre-compiled and check against it" | agrees | Adding `load-kernel-modules` to `ze-hub-conf.yang` updates the compiled YANG cache through `./le yang glue update` as normal |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/hub/yang/ze-hub-conf.yang` | "A fresh download generates the built-in YANG cache on its first build." | agrees | Only the canonical `.yang` source is committed; cache generation stays unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/hub/yang/ze-hub-conf.yang` | "The interactive CLI and config editor follow shell key conventions" | agrees | Interactive CLI keybindings are untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "An install of Ze that is not a package lives under /usr/local, as the Filesystem Hierarchy Standard says" | agrees | `BuildUnitFile` keeps the single FHS layout under `/usr/local` and `/usr` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another" | agrees | The unit pre-step invokes `<prefix>/bin/ze` (the launcher) on `/usr` package installs with no version marker file |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Both `ExecStart` and (on `/usr` package installs) the pre-step invoke the launcher `spec.BinaryPath` |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "Old versions are kept: installing a version removes no other." | agrees | Version retention and uninstall flows are untouched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "The version commands take the spelling the CLI grammar requires (ai/rules/cli.md), with no exception" | agrees | The new module loader command is spelled `ze kernel module load` (splitting `kernel` and `module` to satisfy R9 `CheckRootNamespace` with no exception) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | No `install.sh` or external installer script is introduced |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "Ze does not require root to run. It runs as the ze user, provided the capabilities its programs need are available" | agrees | Daemon stays unprivileged as user `ze`; on standalone `/usr/local` installs where `ze` owns `/usr/local/lib/ze`, no root pre-step runs (Q-5) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | VPP VFIO module loading is deferred to post-release (`plan/post-release/features/spec-vpp-embedded-runtime.md`) |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `// Design:` of `internal/plugins/systemd/unit.go`, `native_unit.go`; anchored to `doctor.go` | "emits the root-privileged kernel-module loading pre-step (`ExecStartPre=+` and the matching `ExecReload` pre-step) only for package installs where the version tree under `/usr/lib/ze` is root-owned" | agrees | Directly implements Thomas's 2026-12-06 Q-5 (a) ruling in `BuildUnitFile`, `parseServiceUnit`, and `validateNativePolicy` |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` & anchored to `internal/le/interoplab/kernelcheck.go`, `dockerkernel.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Moving `-ze` suffix to `internal/core/kernelrelease` preserves per-suite capability gating unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` & anchored to `internal/le/interoplab/kernelcheck.go`, `dockerkernel.go` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | ExaBGP 4.2 interop comparison is untouched |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` & anchored to `internal/le/interoplab/kernelcheck.go`, `dockerkernel.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | VPN helper startup test harness is untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Daemon start: `ze start`, in `runYANGConfig` (`cmd/ze/hub/main.go`), on the loaded config tree, calling `internal/component/kernelcap/loader` before `kernelcap.Refuse`.
- The systemd pre-step on root-owned `/usr` package installs (`UnitSpec.LoadKernelModulesPreStep: true` in `internal/le/build/release/packages.go`, never when `WritableZeHome != ""`): `ze kernel module load` (new local command, Q-3/Q-5), run as root by `ExecStartPre=+` and in `ExecReload` before the SIGHUP. Operators may also run `sudo ze kernel module load` manually on any install.
- Read-only readers that report and never load: `ze doctor`, `ze config validate`, the reload gate (`runReloadContext`), and live filter restore (`filter_restore.go`).

### Transformation Path
1. Kernel identity: read `/proc/sys/kernel/osrelease` through `ProcPath`. A release ending in the core suffix constant (`-ze`) is Ze's kernel: stop, load nothing. An empty or unreadable release is "cannot tell", never treated as vendor.
2. Vendor identity: read `/etc/os-release`, else `/usr/lib/os-release` (the os-release(5) search order), fields `ID` and `ID_LIKE`. Classify into one family: `debian` (ID `debian`, or `debian` in ID_LIKE: Ubuntu), `rhel` (ID `rhel`, `fedora`, or `rhel`/`fedora` in ID_LIKE: Rocky, AlmaLinux, CentOS Stream, Oracle), `arch`, `alpine`, or unrecognised (Q-1). The family chooses only the package names in a fix line; it never changes which modules load.
3. Loader preconditions, each a refusal reason when it fails: the leaf is on (Q-2); the process holds `CAP_SYS_MODULE` in its effective set (`/proc/self/status`, `CapEff`); `/proc/sys/kernel/modules_disabled` reads `0`; `/lib/modules/<release>/` exists (absent in a container image); the modprobe path read from `/proc/sys/kernel/modprobe` exists and is executable.
4. Needed set: every enrolled capability whose `InUse(tree)` answers true and whose source is "modules"; collect its declared module names in declaration order (deduplicated while preserving first-seen order).
5. Skip what is present: a name found in `/proc/modules` (`LoadedModules`) or in `/lib/modules/<release>/modules.builtin` is skipped. Names compare with `-` and `_` treated as equal, as modprobe and `/proc/modules` do.
6. Load: for each remaining name, exec `<modprobe path> -- <name>` with a 10 s bound per call (the bound l2tp and flow-export use today), capture stderr, log INFO on success with subsystem, module and config leaf, WARN on failure with the same and the stderr.
7. Judge: `kernelcap.Refuse` runs as today. Its absent and unknown texts gain a module line built from the loader's record: loaded, failed with stderr, or not attempted and why (step 3's reason), with the family's fix (using `privilege.ServiceRemedy`/`RestartRemedy` whenever a systemd command is suggested).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| ze ↔ kernel | procfs and sysfs reads; `finit_module` happens inside the vendor's `modprobe`, never in ze | No |
| ze ↔ host userland | exec of the kernel's configured modprobe path, the one exec in the feature | No |
| systemd ↔ ze | `ExecStartPre=+` and `ExecReload` lines in the generated unit (on root-owned `/usr` package installs only) | No |
| Subsystem ↔ kernelcap | each owner's `register_kernelcap_linux.go` declares its modules on its own enrolment | No |

### Changed-Wire Census

No network protocol, plugin RPC, or persistent store wire format changes. This feature reads Linux host files (`/proc/sys/kernel/osrelease`, `/proc/sys/kernel/modprobe`, `/proc/sys/kernel/modules_disabled`, `/proc/self/status`, `/proc/modules`, `/lib/modules/<release>/modules.builtin`, `/lib/modules/<release>/modules.dep`, `/etc/os-release`), executes the host's configured `modprobe` binary with `-- <module>`, adds one YANG configuration leaf (`environment daemon load-kernel-modules`), adds one local CLI command (`ze kernel module load`), and adds `ExecStartPre=+` / `ExecReload` pre-step lines to the generated `ze.service` unit for root-owned `/usr` package installs (consumed by `systemd` and read back by `internal/plugins/systemd/doctor.go` `parseServiceUnit` and `native_unit.go` `validateNativePolicy`).

### Integration Points
- `kernelcap.Capability` gains a module-source declaration; `MustRegister` refuses an enrolment that leaves it unspecified; `internal/component/kernelcap/` imports no `os/exec` (`TestCapabilityProbeExecsNoBinary`), and exports read-only enrolment/record types consumed by `internal/component/kernelcap/loader`.
- `kernelcap.Refuse` and the doctor check render the loader's record; new `doctor-kernel-module-*` codes register in `internal/component/kernelcap/register_doctor_codes.go` via `diagnostic.Register`.
- `runYANGConfig` calls `internal/component/kernelcap/loader` once before `Refuse`.
- `BuildUnitFile` writes the pre-step lines only when `spec.LoadKernelModulesPreStep && spec.WritableZeHome == ""` (`internal/le/build/release/packages.go` `PackageUnitContent` is the sole caller opting in); `parseServiceUnit`, `validateNativePolicy`, `checkServiceExecutable`, and the unit doctor checks read them back and admit the pre-step only for verified root-owned `/usr` package installs.
- `env.MustRegister` for `ze.daemon.load-kernel-modules`; `apply_env.go` imports the owning key constant in `envPlumbingTable`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | the loader acts only through the enrolment the four readers already share; no kernel-dataplane subsystem execs modprobe after this |
| No unintended coupling (components stay isolated) | Yes | kernelcap knows no subsystem; each subsystem declares its own modules from its own `init()` |
| No duplicated functionality (extends existing, does not recreate) | Yes | reuses `LoadedModules`, `ProcPath`, `Refuse`, `privilege.ServiceRemedy`; deletes three kernel-dataplane ad-hoc modprobe paths and the standalone `nf_tables` doctor check |
| Zero-copy preserved where applicable (refs, not copies) | N-A | no wire path |
| Registration over hardcoding, outbound | Yes | the module list lives on each `Capability`, registered by its owner |
| Registration over hardcoding, inbound | Yes | searched all `modprobe` callers in `internal/` and `cmd/`: `l2tp_ppp`/`pppol2tp` (l2tp), flow-export literal pair, `toKernelModName` (conntrack) each become declarations on their owner's enrolment, and the loader iterates `capabilities.entries` only |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every kernel Ze builds that runs the daemon ends its release in `-ze` | `gokrazy/kernel/runtime.config` line 4; cached runtime builds (now Linux 7.3); installer profiles under `tools/installer-kernel/` set no suffix but run `ze-installer`, never the daemon | ze on its own kernel would load modules, against the owner decision | AC-23's build-time check plus `TestZeKernelReleaseSuffixIsTheRuntimeConfigs` moved to the core package | unvalidated |
| A-2 | No supported vendor kernel's release ends in `-ze` | vendor release forms (Debian `-amd64`, Ubuntu `-generic`, Fedora `.fcNN.`, RHEL `.elN`, Arch `-archN-N`, Alpine `-lts`/`-virt`): from memory, unverified | a vendor kernel would be treated as Ze's and load nothing; the start gate still refuses, so the failure is visible | read `uname -r` in each AC-24 VM and in each family's kernel package name | unvalidated |
| A-3 | `CONFIG_LOCALVERSION_AUTO=y` in the runtime build adds nothing to the release, because the source is a release tarball and not a git tree | cached build config sets `LOCALVERSION_AUTO=y`; `kernel.version` names release `7.3` tarball; observed release ends in `-ze` | a git-tree build would yield `7.3-ze-gHASH` or `7.3-ze+` and fail the suffix match | AC-23's build-time check reads the built release | unvalidated |
| A-4 | os-release IDs | containers read 2026-10-29: Debian 13 `ID=debian`; Ubuntu 24.04 `ID=ubuntu ID_LIKE=debian`; Fedora 44 `ID=fedora`; UBI 9.8 `ID="rhel" ID_LIKE="fedora"`; Rocky 9.3 `ID="rocky" ID_LIKE="rhel centos fedora"`; Alpine 3.24.3 `ID=alpine`; Arch `ID=arch`, no ID_LIKE (archlinux `filesystem` package, `os-release` at `main`). AlmaLinux, CentOS Stream and Oracle Linux not read | a rebuild would fall into Q-1's branch | unit fixtures copied from these files; read AlmaLinux and Oracle images | validated (read), except AlmaLinux, CentOS Stream, Oracle |
| A-5 | modprobe lives at `/sbin/modprobe`, reached through `/proc/sys/kernel/modprobe` | Debian 13, Ubuntu 24.04, Fedora 44, UBI 9.8, Rocky 9.3: `/sbin` is a symlink to `usr/sbin`; Alpine 3.24.3: `/sbin/modprobe -> /bin/busybox`. None of the non-Alpine images installs kmod at all. The `/proc/sys/kernel/modprobe` default and its meaning are from memory of `Documentation/admin-guide/sysctl/kernel.rst`, unverified; Arch's layout unverified (no arm64 image) | ze would exec a wrong path; AC-9's refusal covers absence but not a wrong binary | read the kernel doc at 7.3; read `/proc/sys/kernel/modprobe` in each AC-24 VM | unvalidated |
| A-6 | Vendor kernels ship the modules ze needs as `=m` | primary configs fetched 2026-10-29, table in Design Insights: Debian `debian/latest`, Ubuntu noble annotations, Fedora rawhide, CentOS Stream c9s and c10s RHEL configs, Arch `main`, Alpine `linux-lts` lts and virt | a feature refuses on that distro with "not shipped" | AC-24 per distro | validated (config level) |
| A-7 | A module built `=m` may still be absent from the default install: RHEL 9 packages `l2tp`, `mpls` (netprots) and `ppp` (netdrvs) into `kernel-modules-extra` | `filter-modules.sh.rhel` on CentOS Stream `c9s`, lines 24 and 38. Fedora, RHEL 10 and Ubuntu's `linux-modules-extra` split: unverified (files not found at the paths tried) | the fix line names the wrong package | read the c10s and Fedora filter scripts; `dpkg -S act_police` on Ubuntu 24.04 | unvalidated (RHEL 9 read) |
| A-8 | Alpine's busybox modprobe loads the modules Alpine's kernel ships, including any compression it uses | unverified: the Alpine config files set no `MODULE_COMPRESS_*`, and the APKBUILD may compress at package time | ze on Alpine without `kmod` fails to load | `apk add linux-lts` in an Alpine VM, list `/lib/modules/*/kernel/net/sched/act_police.ko*`, run busybox `modprobe act_police` | unvalidated |
| A-9 | Secure Boot does not block vendor modules: every non-Alpine family sets `MODULE_SIG=y`, `MODULE_SIG_FORCE=n`, `SECURITY_LOCKDOWN_LSM=y`, `LOCK_DOWN_KERNEL_FORCE_INTEGRITY=n` (configs above); vendor modules are signed with the vendor key, so lockdown's integrity mode accepts them | config values read; that these distros raise lockdown when booted under Secure Boot, and that their in-tree modules carry signatures, is from memory, unverified | loading fails under Secure Boot with an `EKEYREJECTED`-style stderr | AC-24 on one VM booted with Secure Boot (OVMF with enrolled keys) | unvalidated |
| A-10 | A process with `CAP_NET_ADMIN` alone can trigger kernel module autoload for some modules (tc action kinds, generic netlink families), so some modules arrive without the loader | confirmed for `mpls_iptunnel` by `spec-kernel-capability-gate.md` A-4; `net/sched/act_api.c` and `net/netlink/genetlink.c` unverified at 7.3 | none for correctness: the loader acts on what is absent at its run and the gate re-judges; it matters only for which AC-24 assertions are discriminating | AC-24 records `/proc/modules` before and after; read both files at 7.3 | unvalidated |
| A-11 | A container image has no `/lib/modules/<release>` for the host kernel, and Docker's default capability set excludes `CAP_SYS_MODULE` | the slim images above carry no kmod; Docker's default set is from memory, unverified | ze in a container would attempt and fail; the refusal text still holds | read moby `oci/caps/defaults.go`; run AC-10 in a container | unvalidated |
| A-12 | `/proc/sys/kernel/modules_disabled` set to 1 cannot be cleared until reboot | from memory of `Documentation/admin-guide/sysctl/kernel.rst`, unverified | the fix line would offer a wrong step | read the kernel doc at 7.3 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The pre-step judges a different tree from the daemon's (different config dir or different load path) | AC-14 loads nothing yet the start passes, or loads and the start refuses | the pre-step calls the same config tree loader `runYANGConfig` uses; AC-14 asserts the loaded list equals the start gate's in-use list |
| R-2 | A hung modprobe stalls the start | start exceeds the systemd `TimeoutStartSec` | 10 s bound per call; the record says "timed out after 10 s" |
| R-3 | A module name differs across vendors (`pppol2tp` vs `l2tp_ppp`, `-` vs `_`) | AC-24 "not shipped" on one distro with the feature built | names come from Ze kernel's `modules.builtin`; `-`/`_` normalisation; l2tp's old two-name fallback is checked against each AC-24 distro before deletion |
| R-4 | Deleting `ze.l2tp.skip-kernel-probe` touches 68 files | a wide diff with test edits | `ze.l2tp.disable-kernel-dataplane` already owns disabling kernel dataplane wiring; `ze.l2tp.skip-kernel-probe` bypasses only the modprobe (`subsystem.go:340`). Keep or remove cleanly; any `.ci` edit that changes what a test proves goes to `ze-test-judge` |
| R-5 | The unit change collides with `spec-release-distribution.md`'s packaged unit or `validateNativePolicy` | `packages_test.go` or `native_review_test.go` fails | `PackageUnitContent` in `internal/le/build/release/packages.go` sets `LoadKernelModulesPreStep: true` explicitly; `BuildUnitFile` fails closed when `LoadKernelModulesPreStep` is false or `WritableZeHome != ""`; `parseServiceUnit` and `validateNativePolicy` admit Ze's exact `ExecStartPre=+` line only on verified root-owned `/usr` package installs while rejecting arbitrary overrides and any `/usr/local` root pre-step |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | On a distro: ze loads a module it did not need (harmless, vendor-shipped) or fails to load one (start refused with the fix, as today). On Ze's kernel: nothing, if A-1 holds; if it fails, ze attempts a modprobe gokrazy does not ship and the refusal names it |
| How is it reverted? | Single commit per phase. The YANG leaf removal is config-visible; Ze is pre-release, so no migration is owed |
| Who else touches this path? | `spec-release-distribution.md` (packaged unit from `PackageUnitContent` / `BuildUnitFile` with `LoadKernelModulesPreStep: true`); `spec-kernel-capability-gate.md` (kernelcap gate); `plan/post-release/features/spec-vpp-embedded-runtime.md` (deferred VPP VFIO migration); `plan/post-release/engineering/spec-lab-kernel-features-in-setup.md` (le setup for labs, dev tooling, unaffected) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` on a vendor kernel, policer configured | → | loader before `kernelcap.Refuse` in `runYANGConfig` | `test/plugin/kernel-module-load-vendor-kernel.ci` |
| `ze start` on Ze's kernel | → | identity check stops the loader | `test/plugin/kernel-module-ze-kernel-loads-nothing.ci` |
| `ze start` without `CAP_SYS_MODULE` | → | precondition record rendered by `Refuse` | `test/plugin/kernel-module-unprivileged-refuses.ci` |
| reload into a config newly using the policer | → | `runReloadContext` gate with the loader's record | `test/plugin/kernel-module-reload-refuses.ci` |
| `ze kernel module load` | → | the same loader, run as the pre-step | `test/plugin/kernel-module-load-command.ci` |
| `ze install systemd` / `BuildUnitFile` | → | `BuildUnitFile` pre-step lines (package `/usr` vs standalone `/usr/local`) | `TestUnitFileLoadsKernelModulesAsRootBeforeStart` (`internal/plugins/systemd/unit_test.go`) |
| `ze doctor` | → | doctor check rendering identity, loader and module states | `test/ui/doctor-kernel-modules.ci` |
| `ze start` on Debian 12's own kernel, as packaged | → | real `modprobe -- act_police` | `TestLoaderLoadsActPoliceOnVendorKernel` (`internal/component/kernelcap/loader/loader_vendor_integration_linux_test.go`), run per Q-4 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Release ends in `-ze`; a configured feature's capability is absent | Start refusal renders today's text plus a line stating Ze's kernel builds `<CONFIG_X>` in and this build lacks it, ending in the kernel-rebuild command, while executing no external binary | None: on a `-ze` kernel, every external binary execution is forbidden by owner decision |
| AC-2 | Release ends in `-ze`; `/etc/os-release` says `ID=debian` (Ze's kernel on a Debian userland, as after `le setup docker kernel install`) | Loader identifies Ze's kernel from the release suffix and returns an empty Ze-kernel record without executing `modprobe` | None: kernel identity overrides `/etc/os-release` unconditionally |
| AC-3 | Vendor kernel (Debian fixture), root, leaf on, an interface carries an ingress policer, `act_police` neither loaded nor built in | Loader executes `<modprobe path> -- act_police` once before the gate, logs INFO `kernel module loaded` with subsystem, module and config leaf, and start proceeds once the probe answers present | Modules already in `/proc/modules` or `modules.builtin` are skipped because they are already present |
| AC-4 | Same as AC-3, with `act_police` already listed in `/proc/modules` or in `modules.builtin` | Loader records `act_police` as already present and proceeds to the gate without executing `modprobe` | None: skipping present modules avoids unnecessary execs |
| AC-5 | Vendor kernel, no configured feature declares modules | Loader returns an empty record and proceeds directly to the gate without executing `modprobe` or logging module lines | Built-in-only and Ze-kernel-only enrolments stay handled by `kernelcap.Refuse` alone |
| AC-6 | Vendor kernel, `modprobe` exits non-zero (module not shipped) | Start refuses with an `opererr` message naming the subsystem, config leaf, module, release, modprobe's stderr, and the family's package install command on its own line (RHEL family: `sudo dnf install kernel-modules-extra-<release>`; Debian family: kernel-package line; Arch and Alpine: kernel package name) | Other already-loaded modules remain untouched; no rollback of unrelated host kernel modules |
| AC-7 | Vendor kernel, process lacks `CAP_SYS_MODULE` at start | Start refuses without executing `modprobe`, listing `sudo modprobe -- <module>` for each missing module (one per line) and the restart remedy from `privilege.RestartRemedy()` (`sudo systemctl restart ze` under `ze.service`, stop/start instructions otherwise) | None: an unprivileged daemon must not attempt `modprobe` |
| AC-8 | `/proc/sys/kernel/modules_disabled` is `1` | Start refuses without executing `modprobe`, stating module loading is disabled until reboot and naming the modules to add to the host's boot-time module list | None: `modules_disabled=1` is kernel-enforced until reboot |
| AC-9 | Path in `/proc/sys/kernel/modprobe` does not exist | Start refuses without executing `modprobe`, naming the family's kmod install command (`apt install kmod`, `dnf install kmod`, `pacman -S kmod`, `apk add kmod`) | None: missing modprobe binary cannot load modules |
| AC-10 | `/lib/modules/<release>/` absent | Start refuses without executing `modprobe`, stating ze runs where host modules are not visible (a container) and listing `sudo modprobe -- <module>` to run on the host | None: missing module tree cannot load modules inside the container |
| AC-11 | `/etc/os-release` names an unrecognised ID with no recognised `ID_LIKE` | Per Q-1 (a): loader logs WARN `unrecognised distribution` naming the ID, attempts `modprobe -- <module>`, and renders family-neutral `sudo modprobe` fix lines on failure | Unrecognised distributions that ship working kmod succeed rather than being artificially refused |
| AC-12 | Leaf `environment daemon load-kernel-modules false`, or `ze.daemon.load-kernel-modules=false` | Start refuses absent capabilities without executing `modprobe`, naming the leaf and the `sudo modprobe` fix lines | Features whose modules are already loaded or built in continue to start normally |
| AC-13 | Running daemon without `CAP_SYS_MODULE`; reload into a config newly using the policer; `act_police` not loaded | Reload refuses while the running configuration continues serving; refusal names `sudo modprobe -- act_police` and the reload remedy via `privilege.ServiceRemedy` (`sudo systemctl reload ze` under `ze.service`) | Existing running sessions and configuration remain active untouched |
| AC-14 | `ze kernel module load` as root against the stored config | Loads the exact module set declared by the start gate's in-use capabilities, returns structured `ResponseData` printing one row per module (loaded, present, failed with stderr), exits 0 whether or not a module failed (the daemon's gate is the refusal), and exits non-zero on usage or config-read error | `ze kernel module load` supports pipe rendering (`| json`, `| table`) through `command.MustRegisterLocalData` |
| AC-15 | `BuildUnitFile`, `PackageUnitContent`, and `ze install systemd` (Q-3 (a), Q-5 (a)) | `BuildUnitFile` emits `ExecStartPre=+<binary> kernel module load` and the same command before SIGHUP in `ExecReload` only when explicit `UnitSpec.LoadKernelModulesPreStep` is true and `WritableZeHome == ""` (set only by `PackageUnitContent` for root-owned `/usr` package installs); default zero-value `UnitSpec` and standalone `/usr/local` installs omit both root pre-steps so user `ze`'s writable directory is never executed as root; `User`, `Group`, `privilege.DaemonCapabilities()`, and `NoNewPrivileges` are unchanged; `parseServiceUnit`, `validateNativePolicy`, and `ze doctor` admit Ze's pre-step only for verified root-owned `/usr` package installs while refusing arbitrary `ExecStartPre` directives and any `/usr/local` root pre-step | Default `UnitSpec` and standalone `/usr/local` units omit the root pre-step by Q-5 (a) (fail-closed) to preserve the non-root self-update security boundary |
| AC-16 | `ze doctor` on a vendor kernel | Reports kernel identity, vendor family, modprobe path, and one row per in-use capability declaring modules (built in, loaded, loadable via `modules.dep`, or not shipped), with codes registered in `internal/component/kernelcap/register_doctor_codes.go`, while executing no external binary | Capabilities not in use by the configuration emit no rows |
| AC-17 | `ze config validate` | Judges the host and renders capability refusals as today while executing no external binary | Same read-only behavior as before |
| AC-18 | A firewall table declares a flowtable on the `kernel` backend; kernel lacks `NF_FLOW_TABLE_INET` or `NFT_FLOW_OFFLOAD` (forced absent) | Start refuses, `ze doctor` reports an error, reload refuses, and `ze config validate` fails, naming `firewall-flowtable` and the flowtable's config path | Tables without a flowtable (or non-kernel backends) do not trigger `firewall-flowtable` |
| AC-19 | An interface carries an ingress policer on the `kernel` backend; `NET_ACT_POLICE` forced absent | Start refuses, `ze doctor` reports an error, reload refuses, and `ze config validate` fails, naming `traffic-ingress-policer` | Interfaces without an ingress policer do not trigger `traffic-ingress-policer` |
| AC-20 | Vendor kernel, a Ze-kernel-only capability is in use: degrading (`mpls-transit-mtu` needing `CONFIG_MPLS_IP_MTU`, or `srv6-forward-ttl` / `srv6-forward-frag` needing Ze patches `0014`/`0015`) or a non-degrading Ze-kernel-only capability | Loader executes no `modprobe` for Ze-kernel-only symbols; existing `Degrades` capabilities (`mpls-transit-mtu`, `srv6-forward-ttl`, `srv6-forward-frag`) keep their `SeverityWarning` / start-continues contract with the diagnostic stating only Ze's kernel provides `<CONFIG_X>` and naming running on Ze's kernel as the fix; any non-degrading Ze-kernel-only capability refuses start with the same explanation and fix | Existing `Degrades` capabilities continue starting with a warning per `docs/architecture/doctor-and-health-checks.md`, `mpls-kernel.md`, and `fib-depth-4-srv6.md`; other module-backed capabilities on the same config still load normally |
| AC-21 | Tree after the change | `TestNoModprobeOutsideTheLoader` passes and `TestCapabilityProbeExecsNoBinary` remains unmodified and green: zero `exec` calls of `modprobe` exist in `internal/` or `cmd/` outside `internal/le/`, `internal/component/kernelcap/loader/`, and the deferred post-release VPP package (`internal/component/vpp/`); l2tp `probeKernelModules`, conntrack `LoadConntrackModules`, and flow-export `loadConntrackModules` are deleted and replaced by enrolment declarations | `internal/le/` (dev tooling), `internal/component/vpp/` (deferred post-release to `spec-vpp-embedded-runtime.md`), and integration test helpers remain outside product runtime loading; `internal/component/kernelcap/` itself carries zero `os/exec` imports |
| AC-22 | `system conntrack module ftp` on Ze's kernel and vendor kernels | On Ze's kernel, the 10 helpers are already built in (`gokrazy/kernel/kernel.config` and `kernel.require`) and `nfs`/`sqlnet` are already refused (`fb65e64acf`); the conntrack helper enrolment declares `nf_conntrack_<helper>` modules so vendor kernels load them via the unified loader while Ze's kernel executes no `modprobe` | The 10 real Linux conntrack helpers remain supported; `nfs` and `sqlnet` remain refused |
| AC-23 | The `-ze` suffix | Declared once in `internal/core/kernelrelease`, consumed by `kernelcap`, `internal/le/interoplab`, `internal/le/setup/docker/kernel`, and FIB integration tests; `TestZeKernelReleaseSuffixIsTheRuntimeConfigs` pins it to `gokrazy/kernel/runtime.config`; the runtime kernel build (`validateRuntimeKernelTree`) refuses an output whose release does not end in it | Installer profiles under `tools/installer-kernel/` do not run the daemon and need no `-ze` suffix |
| AC-24 | Debian 12, Ubuntu 24.04 and Rocky 9 VMs on their own kernels (Q-4), ze installed by DEB/RPM package (`/usr`, root-owned `/usr/lib/ze`), config with an ingress policer and a flowtable | The unit starts; the journal shows the root pre-step loading `act_police`, `nf_flow_table`, `nf_flow_table_inet`, `nft_flow_offload` (those absent before, per A-10's record); `tc filter show dev <if> ingress` lists the police action; the nft ruleset lists the flowtable. With the pre-step line removed, the same start is refused with AC-7's text | Modules already autoloaded or built into a distro's kernel flavour are recorded as present in the before/after `/proc/modules` diff |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Installs ze on Debian/Ubuntu/Rocky by DEB/RPM package, configures an upload policer and flowtable, starts | systemd root pre-step → `ze kernel module load` → loader → modprobe → daemon start → gate present → policer & flowtable installed | AC-24, `TestLoaderLoadsActPoliceOnVendorKernel` |
| 2 | Runs ze on the appliance with the same config | identity `-ze` → loader stops → gate present (built in) | `test/plugin/kernel-module-ze-kernel-loads-nothing.ci` |
| 3 | Adds a flowtable and commits over SSH while ze runs unprivileged (or starts a standalone `/usr/local` service) | reload/start gate → absent → refusal with `sudo modprobe` lines → operator runs them → commit/start succeeds | `test/plugin/kernel-module-reload-refuses.ci`, `test/plugin/kernel-module-unprivileged-refuses.ci` |
| 4 | Asks why ze will not start | `ze doctor` row: vendor kernel, family, modprobe path, module not shipped, package to install | `test/ui/doctor-kernel-modules.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestKernelIdentityFromRelease` | `internal/core/kernelrelease/kernelrelease_test.go` | `7.3-ze` is Ze's; `6.12.48+deb13-amd64`, `6.8.0-45-generic`, `6.11.4-301.fc41.x86_64`, `5.14.0-427.el9.x86_64`, `6.11.5-arch1-1`, `6.6.58-0-lts` are not; empty and unreadable are "cannot tell", never "vendor" | |
| `TestZeKernelReleaseSuffixIsTheRuntimeConfigs` (moved) | `internal/core/kernelrelease/kernelrelease_test.go` | the constant equals `CONFIG_LOCALVERSION` in `gokrazy/kernel/runtime.config` | |
| `TestVendorFamilyFromOSRelease` | `internal/component/kernelcap/loader/vendor_test.go` | fixtures copied from the A-4 reads classify to debian, debian (Ubuntu), rhel (Fedora, UBI, Rocky), arch, alpine; quoted and unquoted values; `/usr/lib/os-release` fallback; an unknown ID with an unknown ID_LIKE is unrecognised | |
| `TestLoaderLoadsOnlyWhatIsMissing` | `internal/component/kernelcap/loader/loader_test.go` | injected runner: absent and declared → one call per module in declaration order; loaded or built-in → none; not in use → none | |
| `TestLoaderNeverRunsOnZeKernel` | same | release `-ze` → zero runner calls, whatever is absent | |
| `TestLoaderPreconditionsRefuseWithTheirFix` | same | each of: leaf off, no `CAP_SYS_MODULE`, `modules_disabled=1`, no modprobe path, no `/lib/modules/<release>` → zero calls and a record naming that reason and its fix line | |
| `TestLoaderRecordsFailureStderr` | same | non-zero exit and timeout produce a record carrying module, stderr and the family's package line | |
| `TestModuleNamesCompareDashAndUnderscore` | same | `nf-conntrack-ftp` matches `nf_conntrack_ftp` in `/proc/modules` | |
| `TestEnrolmentMustDeclareModuleSource` | `internal/component/kernelcap/kernelcap_test.go` | `MustRegister` panics on an unspecified source, on "modules" with an empty list, and on a list with an empty name | |
| `TestDeclaredModulesAreZeKernelModuleNames` | `internal/component/kernelcap/modules_names_linux_test.go` | every declared name appears in the cached runtime kernel's `modules.builtin`; skips with the build command when no cache exists | |
| `TestRefusalCarriesTheLoaderRecord` | `internal/component/kernelcap/kernelcap_test.go` | absent + record renders module lines and the fix command on its own line; `Degrades` Ze-kernel-only capabilities stay warnings naming Ze's kernel | |
| `TestFlowtableInUse`, `TestIngressPolicerInUse` | owners' `kernelcap_linux_test.go` | predicates over config trees: true only when a flowtable is declared on the kernel backend, or a policer is configured on an interface | |
| `TestUnitFileLoadsKernelModulesAsRootBeforeStart` | `internal/plugins/systemd/unit_test.go` | `/usr` package unit (`LoadKernelModulesPreStep: true`, `WritableZeHome: ""`) emits `ExecStartPre=+` and `ExecReload` pre-step with `kernel module load`; default zero-value `UnitSpec` and standalone `/usr/local` (`WritableZeHome != ""`) omit them even if `LoadKernelModulesPreStep` is set; capability sets are unchanged; `validateNativePolicy` admits Ze's pre-step only for verified root-owned `/usr` package installs and rejects arbitrary `ExecStartPre` or `/usr/local` pre-steps | |
| `TestNoModprobeOutsideTheLoader` | `internal/component/kernelcap/loader/no_modprobe_test.go` | AST/tree scan verifies no `modprobe` exec outside `internal/le/`, `internal/component/kernelcap/loader/`, `internal/component/vpp/` (post-release), and integration tests | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| modprobe bound | 10 s per call, fixed | 10 s | N/A | a call still running at 10 s is killed and recorded as timed out |
| `modules_disabled` | 0 or 1 | 0 loads, 1 refuses | N/A | any other content is "cannot tell", recorded, no exec |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `kernel-module-load-vendor-kernel` | `test/plugin/kernel-module-load-vendor-kernel.ci` | zetest daemon over a fixture proc root: `sys/kernel/osrelease` a Debian release, `sys/kernel/modprobe` naming a stub script that appends its argv to a file and the module to the fixture `modules` file; os-release and modules-root fixtures through zetest-only variables; policer configured. Expects the stub's recorded `-- act_police` and the INFO line | |
| `kernel-module-ze-kernel-loads-nothing` | `test/plugin/kernel-module-ze-kernel-loads-nothing.ci` | same fixtures with release `7.3-ze`; the stub's record stays empty | |
| `kernel-module-unprivileged-refuses` | `test/plugin/kernel-module-unprivileged-refuses.ci` | fixture `self/status` without `CAP_SYS_MODULE`; the start is refused with the `sudo modprobe` lines; the stub is never run | |
| `kernel-module-reload-refuses` | `test/plugin/kernel-module-reload-refuses.ci` | commit adding a policer; refused; the old configuration still answers `show` | |
| `kernel-module-load-command` | `test/plugin/kernel-module-load-command.ci` | `ze kernel module load` prints one row per module (and answers `| json`) and exits 0 | |
| `doctor-kernel-modules` | `test/ui/doctor-kernel-modules.ci` | the doctor rows for loaded, built in, loadable and not shipped | |
| `kernel-capability-refuses-start-flowtable`, `kernel-capability-refuses-start-policer` | `test/plugin/` | AC-18 and AC-19 through the force variable | |

The fixture overrides (os-release path, modules root, `self/status`) are registered and read only in a `zetest` build, as `ze.test.kernelcap.force` is (`probe_force_zetest.go`). The proc root already covers `sys/kernel/osrelease`, `sys/kernel/modprobe`, `sys/kernel/modules_disabled` and `modules`.

### Vendor-kernel proof (Q-4)
| Test | Where | What it proves | Status |
|------|-------|----------------|--------|
| `TestLoaderLoadsActPoliceOnVendorKernel` | `internal/component/kernelcap/loader/loader_vendor_integration_linux_test.go`, tags `integration && linux`, run as root in each AC-24 VM | the real modprobe, signing and packaging on Debian 12, Ubuntu 24.04, Rocky 9; records `/proc/modules` before and after (A-10); skips on a `-ze` release | |
| AC-24 package run | the `spec-release-distribution.md` AC-21 VM matrix | the packaged `/usr` unit's pre-step and the policer and flowtable installed | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible behaviour changes.

## Files to Modify
- `internal/component/kernelcap/kernelcap.go` - module-source declaration on `Capability`; `MustRegister` validation; read-only enrolment/record accessors; record rendering in `Refuse`, `Evaluate`, `ProbeAll` (zero `os/exec` imports, keeping `TestCapabilityProbeExecsNoBinary` intact)
- `internal/component/kernelcap/modules_linux.go` - read `modules.builtin` and `modules.dep` beside `/proc/modules`
- `internal/component/kernelcap/probe_force_zetest.go` - the fixture overrides
- `internal/component/kernelcap/register_doctor_codes.go` - register the new `doctor-kernel-module-*` diagnostic codes via `diagnostic.Register`
- `cmd/ze/hub/main.go` - one call into `internal/component/kernelcap/loader` before `kernelcap.Refuse` in `runYANGConfig`
- `cmd/ze/hub/main_system.go` - delete the modprobe half of `applyConntrackConfig`
- `internal/component/config/system/conntrack_linux.go`, `conntrack_other.go`, `conntrack.go` - delete `LoadConntrackModules`; the helper owner declares the helper modules on a `kernelcap` enrolment
- `internal/component/hub/yang/ze-hub-conf.yang` - leaf `load-kernel-modules` in `daemon`, `ze:help` and `description` naming `ze.daemon.load-kernel-modules`
- `internal/component/config/apply_env.go` - the env plumbing row importing the owning `EnvKey*` constant
- `internal/component/l2tp/kernel_linux.go`, `kernel_other.go`, `subsystem.go`, `kernelcap_linux.go` - delete `probeKernelModules`; declare `l2tp_core`, `l2tp_netlink`, `l2tp_ppp`
- `internal/component/l2tp/pppoe/kernelcap_linux.go` - declare `pppoe`
- `internal/plugins/flowexport/conntrack_setup_appliance_linux.go` - delete `loadConntrackModules`; an enrolment declares `nf_conntrack`, `nf_conntrack_netlink`
- `internal/plugins/fib/kernel/kernelcap_linux.go` - `mpls` declares `mpls_router`, `mpls_iptunnel`; `mpls-transit-mtu`, `srv6-forward-ttl`, `srv6-forward-frag` declare Ze kernel only (keeping `Degrades` warning); `srv6-encap` declares built in only
- `internal/plugins/container/kernelcap_linux.go` - `container-cpu-limit` declares built in only
- `internal/component/ike/engine/kernelcap_linux.go`, `internal/component/ike/dataplane/kernelcap_linux.go` - `xfrm_user`, `esp4`, `esp6`; `XFRM_MIGRATE` built in only; the CRYPTO transforms declare per A-10's result
- `internal/plugins/iface/netlink/kernelcap_linux.go` - `wireguard`, `xfrm_interface`, plus new enrolment for mirroring (`act_mirred`)
- `internal/plugins/firewall/nft/doctor_linux.go` - replaced by the `firewall-nftables` enrolment's doctor row (no-layering)
- `internal/plugins/systemd/unit.go`, `doctor.go`, `native_unit.go` - explicit fail-closed `UnitSpec.LoadKernelModulesPreStep` (refused/ignored when `WritableZeHome != ""`), and policy/doctor read-back admitting Ze's pre-step only for verified root-owned `/usr` package installs
- `internal/le/build/release/packages.go` - `PackageUnitContent` passes `LoadKernelModulesPreStep: true` for root-owned `/usr` DEB/RPM units
- `internal/le/interoplab/kernelcheck.go`, `internal/le/setup/docker/kernel/dockerkernel.go` - import the core `-ze` suffix constant
- `internal/appliance/cmd_kernel.go` - `validateRuntimeKernelTree` refuses a runtime kernel output whose release does not end in the `-ze` suffix
- `docs/architecture/doctor-and-health-checks.md` - the loader package as the enrolment's fifth action, preserving `TestCapabilityProbeExecsNoBinary` over `internal/component/kernelcap/`
- `docs/guide/ze-install.md` - what the packaged unit's pre-step does, standalone `/usr/local` behavior, per-distro notes
- `docs/architecture/config/syntax.md` - conntrack helper loading (the `// Design:` target of `conntrack_linux.go`)

## Files to Create
- `internal/core/kernelrelease/kernelrelease.go` - the `-ze` suffix and the identity predicate
- `internal/component/kernelcap/loader/loader_linux.go`, `loader_other.go` - the vendor-kernel loader (isolated in child package `loader` so `internal/component/kernelcap/` stays free of `os/exec`)
- `internal/component/kernelcap/loader/vendor.go` - os-release reading and family classification
- `internal/component/kernelcap/loader/cmd_kernel_module.go` - `ze kernel module load` local command registered via `command.MustRegisterLocalData` (CLI grammar per `ai/rules/cli.md`)
- `internal/plugins/firewall/nft/kernelcap_linux.go`, `register_kernelcap_linux.go` - `firewall-nftables`, `firewall-flowtable`
- `internal/plugins/traffic/netlink/kernelcap_linux.go`, `register_kernelcap_linux.go` - `traffic-ingress-policer`, one enrolment per qdisc kind (`htb`, `hfsc`, `fq`, `fq_codel`, `sfq`, `tbf`, `netem`, `prio`) and classifier (`fw`, `u32`)
- `internal/plugins/flowexport/sampling/kernelcap_linux.go`, `register_kernelcap_linux.go` - flow sampling (`act_sample`, `psample`)
- the test files named in the TDD plan

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/hub/yang/ze-hub-conf.yang` leaf `load-kernel-modules` |
| YANG validation constraints | Yes | native boolean leaf, default `true` |
| YANG custom validators | No | native boolean type suffices |
| CLI commands/flags | Yes | `ze kernel module load` (`internal/component/kernelcap/loader/cmd_kernel_module.go`) |
| CLI grammar (keyword before value) | Yes | `ai/rules/cli.md` and R9 (`CheckRootNamespace`): two tokens `kernel module load`, taking optional `--config` on the offline root |
| Editor autocomplete | Yes | automatic for the boolean leaf |
| Functional test for new RPC/API | Yes | `test/plugin/kernel-module-load-command.ci` |
| Pipe completeness | Yes | `ze kernel module load` registers via `command.MustRegisterLocalData` returning structured `ResponseData` (`| json`, `| table`, `| yaml`) |
| Env var registration | Yes | `ze.daemon.load-kernel-modules`; the zetest-only fixture variables |
| Doctor check for runtime dependencies | Yes | kernel modules check in `internal/component/kernelcap/` and codes registered in `internal/component/kernelcap/register_doctor_codes.go`: `doctor-kernel-module-not-shipped`, `doctor-kernel-module-loader-missing`, `doctor-kernel-modules-disabled`, `doctor-kernel-unrecognised-distribution` |
| Prometheus counters/metrics | No | a start-time action, logged |
| BGP family surface | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | Yes | the install feature's `features/<id>.md` entry |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | No | local command only |
| 5 | Plugin added/changed? | No | enrolments only |
| 6 | Has a user guide page? | Yes | `docs/guide/ze-install.md` |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior changed? | No | |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` for the fixture variables |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/cli/plugin-modes.md`, `docs/architecture/hub-architecture.md` |
| 13 | Route metadata keys? | No | |
| 14 | Prometheus counters? | No | |
| 15 | Registered capability or inventory changed? | Yes | `docs/guide/status.md` if it lists kernel capabilities |
| 16 | Changed source files referenced by doc anchors? | Yes | the `// Design:` targets of the files this spec changes, each judged below; re-derive with `./le spec citation anchors spec plan/release/delivery/spec-ze-loads-kernel-modules-on-vendor-kernels.md` at implementation |
| 17 | Existing examples for this area? | No | `nfs` and `sqlnet` were already retired in `fb65e64acf` |

### Design documents declared by the changed files

| Document | Declared by | Affected? |
|----------|-------------|-----------|
| `ai/digests/flow-ddos.md` | `internal/plugins/flowexport/conntrack_setup_appliance_linux.go` | Yes: the appliance conntrack init no longer runs modprobe; the conntrack modules become an enrolment |
| `docs/architecture/cli/plugin-modes.md` | `internal/plugins/systemd/unit.go`, `native_unit.go` | Yes: the generated unit gains an explicit fail-closed opt-in (`LoadKernelModulesPreStep`) for root-owned `/usr` package installs, and `validateNativePolicy` admits Ze's pre-step only for verified root-owned `/usr` package installs |
| `docs/architecture/appliance/release-build.md` | `internal/le/build/release/packages.go` | Yes: `PackageUnitContent` passes `LoadKernelModulesPreStep: true` when rendering the `.deb`/`.rpm` `ze.service` unit |
| `docs/architecture/core-design.md` | `internal/plugins/traffic/netlink/policer_linux.go`, `internal/plugins/firewall/nft/doctor_linux.go` | Yes: the tc ingress policer and nftables sections name their kernel capability enrolments |
| `docs/architecture/hub-architecture.md` | `cmd/ze/hub/main.go`, `main_system.go` | Yes: start order gains the loader before the kernel capability gate; conntrack apply loses its modprobe |
| `docs/architecture/testing/interop.md` | `internal/le/interoplab/kernelcheck.go` | No behaviour change: the suffix constant moves to `internal/core/kernelrelease`; the page is checked for any statement naming where it lives |
| `docs/research/l2tpv2-ze-integration.md` | `internal/component/l2tp/kernel_linux.go`, `subsystem.go` | Yes: the module probe at subsystem start is replaced by the enrolment's declaration and the loader |

## Design presentation

### What changes

When Ze runs on a standard Linux distribution kernel (any kernel whose release string does not end in `-ze`), it automatically loads the kernel modules required by the operator's active configuration via the host's configured `modprobe` binary before the kernel-capability start gate checks them. Each subsystem declares the kernel modules it needs on its own `kernelcap.Capability` enrolment, replacing the three separate ad-hoc `modprobe` call sites (conntrack helpers, L2TP, flow-export) and filling enrolment gaps for `nf_tables`, firewall flowtables, traffic-control policers/qdiscs/classifiers, flow sampling, and interface mirroring. On Ze's own `-ze` kernel, every networking feature is built in and the loader does nothing. On DEB and RPM package installs under `/usr` (where `/usr/lib/ze` is root-owned), `ze.service` runs a bounded root pre-step (`ExecStartPre=+/usr/bin/ze kernel module load` and the matching `ExecReload` pre-step) so the long-lived daemon stays unprivileged; on standalone `/usr/local` installs where user `ze` owns `/usr/local/lib/ze` for automatic self-updates, the unit omits the root pre-step to prevent privilege escalation, and start refuses missing modules with exact `sudo modprobe -- <module>` commands. Operators can disable automatic loading with `environment daemon load-kernel-modules false`, and `ze doctor` reports kernel identity, distribution family, modprobe path, and per-module readiness without executing `modprobe`.

### Before and after

1. **Packaged Ze on Debian 12 with an ingress policer and flowtable configured:**
   - Before: `ze start` either accepts the config while the policer/flowtable silently fail at apply time (no enrolment existed), or refuses start with no automatic load path even though Debian ships `act_police`, `nf_flow_table`, `nf_flow_table_inet`, and `nft_flow_offload` as modules.
   - After: `systemd` runs `ExecStartPre=+/usr/bin/ze kernel module load`, which executes `/sbin/modprobe -- act_police` and the flowtable modules, logs `kernel module loaded` for each, and `ze` starts unprivileged as user `ze` with the policer and flowtable installed.
2. **Standalone `/usr/local` Ze service (or unprivileged reload) adding a feature whose module is not loaded:**
   - Before: Either silently misbehaved (for unenrolled features) or refused without naming the exact `modprobe` commands and service remedy.
   - After: `ze` executes no binary as root over `ze`-writable `/usr/local/lib/ze`, refuses the start or reload while keeping any running config serving, and prints each `sudo modprobe -- <module>` line followed by `privilege.RestartRemedy()` / `privilege.ServiceRemedy()`.
3. **Ze on its own `-ze` kernel (appliance or `le setup docker kernel`):**
   - Before: `l2tp` and `conntrack` still attempted `modprobe` calls at startup (silently returning `nil` on gokrazy where `modprobe` does not exist).
   - After: Kernel identity detects the `-ze` suffix immediately, executes zero external binaries, and relies solely on the built-in kernel features and existing capability probes.
4. **Diagnosing missing modules with `ze doctor`:**
   - Before: Only a standalone `nf_tables` check read `/proc/modules`; missing vendor packages (`kernel-modules-extra` on RHEL/Rocky) had no structured diagnostic.
   - After: `ze doctor` reports kernel identity, distribution family, modprobe path, and whether each required module is built in, loaded, loadable (`modules.dep`), or not shipped, with the distribution-specific package install command as the fix.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Grant `CAP_SYS_MODULE` to the `ze` service unit | `CAP_SYS_MODULE` lets a compromised daemon load arbitrary kernel code (equivalent to root for the lifetime of the daemon) |
| Run `ExecStartPre=+` on standalone `/usr/local` installs too | `/usr/local/lib/ze` is owned by user `ze` for rootless automatic updates (2026-11-28 decision); running the launcher as root there gives user `ze` trivial root escalation |
| Call `finit_module(2)` from Go with custom `modules.dep` resolution | Duplicates kmod's dependency, alias, blacklist, and decompression logic and departs from the owner rule naming `modprobe` |
| Gate loading on an `/etc/os-release` allowlist | Refuses working kmod distributions (openSUSE, Gentoo, Void) whose only fix would be typing the same `modprobe` command by hand |
| Spell the local command `ze kernel-module load` | Violates R9 (`CheckRootNamespace`) because `kernel` is already a YANG namespace, and the 2026-11-28 decision permits no grammar exceptions |
| Keep VPP VFIO `modprobe` in this release spec | VPP is post-release (`ai/META-DECISIONS.md`, 2026-11-28); keeping it pulls 21 unrelated VPP decision rows into a first-release delivery spec |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| Q-1 | Unrecognised distribution in `/etc/os-release` | (a) attempt load anyway with WARN; (b) refuse | Approved (a) on 2026-10-29 |
| Q-2 | Operator switch | (a) YANG leaf `environment daemon load-kernel-modules` default `true`; (b) none; (c) default `false` | Approved (a) on 2026-10-29 |
| Q-3 | How systemd loads modules without giving the daemon `CAP_SYS_MODULE` | (a) root `ExecStartPre=+` and `ExecReload` pre-step; (b) `CAP_SYS_MODULE`; (c) manual only | Approved (a) on 2026-10-29 |
| Q-4 | Vendor-kernel proof | (a) booted Debian 12, Ubuntu 24.04, Rocky 9 and Fedora VMs from `spec-release-distribution.md`; (b) GHA `ubuntu-latest`; (c) fixture tests only | Approved (a) on 2026-10-29 |
| Q-5 | Standalone `/usr/local` installs where user `ze` owns `/usr/local/lib/ze` | (a) emit root pre-step only via explicit fail-closed `UnitSpec.LoadKernelModulesPreStep` on root-owned `/usr` package installs and omit on `/usr/local`; (b) emit on `/usr/local` too; (c) `CAP_SYS_MODULE` everywhere | Approved (a) on 2026-12-06 |

## Implementation Steps

1. **Phase: Wiring** - core suffix package (`internal/core/kernelrelease`) and identity; module-source field on `kernelcap.Capability` with `MustRegister` validation and read-only enrolment/record accessors; empty loader in child package `internal/component/kernelcap/loader` called from `runYANGConfig`; the zetest fixture variables; runtime kernel build `-ze` check (`validateRuntimeKernelTree`). Tests: `TestKernelIdentityFromRelease`, `TestZeKernelReleaseSuffixIsTheRuntimeConfigs`, `TestEnrolmentMustDeclareModuleSource`, `TestCapabilityProbeExecsNoBinary` (remains unmodified and green), the two `.ci` load tests failing on the stub record.
2. **Phase: Loader** - vendor family, preconditions, needed set, skip (`/proc/modules` and `modules.builtin`), bounded 10 s exec in `internal/component/kernelcap/loader`, record, refusal/warning text (`opererr` + `privilege.ServiceRemedy`/`RestartRemedy`, preserving `Degrades` on Ze-kernel-only capabilities), `environment daemon load-kernel-modules` YANG leaf + env plumbing. Tests: the loader unit tests; `kernel-module-unprivileged-refuses.ci`.
3. **Phase: Declarations** - every existing enrolment declares its source (including SRv6 and `container-cpu-limit`); the new enrolments (`firewall-nftables`, `firewall-flowtable`, `traffic-ingress-policer`, qdiscs including `hfsc`/`fq_codel`, classifiers, flow sampling in `flowexport/sampling`, mirroring in `iface/netlink`, flow-export conntrack, conntrack helpers). Tests: predicates, `TestDeclaredModulesAreZeKernelModuleNames`, AC-18 and AC-19 `.ci`.
4. **Phase: Replace** - delete the three kernel-dataplane modprobe call sites (conntrack, l2tp, flow-export) and the standalone `nf_tables` module doctor check. Test: `TestNoModprobeOutsideTheLoader` (AC-21); AC-22 verification.
5. **Phase: Unit and command** - `ze kernel module load` (`internal/component/kernelcap/loader/cmd_kernel_module.go`, `command.MustRegisterLocalData`, `ResponseData`); `BuildUnitFile` explicit fail-closed `LoadKernelModulesPreStep` gate (and `PackageUnitContent` opt-in in `internal/le/build/release/packages.go`); `parseServiceUnit` and `validateNativePolicy` read-back admitting Ze's pre-step only for verified root-owned `/usr` package installs. Tests: AC-14, AC-15.
6. **Phase: Doctor and reload** - doctor rows and codes in `internal/component/kernelcap/register_doctor_codes.go`; reload refusal text. Tests: `doctor-kernel-modules.ci`, `kernel-module-reload-refuses.ci`.
7. **Phase: Vendor proof** - per Q-4 (booted Debian 12, Ubuntu 24.04, Rocky 9 package VM proof).

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Correctness | the identity check runs before os-release; "cannot tell" never reads as vendor; no exec on `-ze` |
| Correctness | the loader reads the same loaded tree that `Refuse` reads; Ze-kernel-only `Degrades` capabilities keep warning without refusing start |
| Correctness | `BuildUnitFile` emits `ExecStartPre=+` only when `spec.LoadKernelModulesPreStep && spec.WritableZeHome == ""`; `validateNativePolicy` rejects arbitrary `ExecStartPre` and any `/usr/local` root pre-step |
| Naming | leaf `load-kernel-modules`, env `ze.daemon.load-kernel-modules`, CLI `ze kernel module load` passes `./le cli grammar` |
| Rule: no-layering | no kernel-dataplane modprobe call remains outside `internal/component/kernelcap/loader/`; `internal/component/kernelcap/` has zero `os/exec` imports (`TestCapabilityProbeExecsNoBinary`) |
| Rule: user-facing-errors | every refusal is `opererr` ending in a command on its own line; systemd remedies go through `privilege.ServiceRemedy`/`RestartRemedy` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| One loader, no other kernel-dataplane modprobe | `TestNoModprobeOutsideTheLoader` |
| Suffix declared once | `rg '"-ze"' internal cmd` finds only `internal/core/kernelrelease` and tests |
| Unit pre-step (package vs standalone) | `TestUnitFileLoadsKernelModulesAsRootBeforeStart` |
| CLI grammar | `./le cli grammar` passes with `ze kernel module load` |
| Vendor proof | AC-24 log and `TestLoaderLoadsActPoliceOnVendorKernel` output |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | module names come only from compiled enrolments, never from config text; the conntrack enumeration maps to fixed names |
| Exec | absolute path from `/proc/sys/kernel/modprobe`, `--` before the name, bounded to 10 s, no shell |
| Privilege | the daemon gains no capability; the root step runs only when explicit fail-closed `UnitSpec.LoadKernelModulesPreStep` is set (and `WritableZeHome == ""`) on root-owned `/usr` package installs, and never executes a `ze`-writable `/usr/local/lib/ze` binary as root |
| os-release | treated as untrusted text: a value only selects a fix line, never a path or a command word |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

**Kernel identity marker.** The candidates the brief named, checked against what the build guarantees:

| Candidate | Finding | Verdict |
|-----------|---------|---------|
| Release suffix `-ze` | Set by `CONFIG_LOCALVERSION="-ze"` (`runtime.config` line 4); observed in cached runtime builds (Linux 7.3); relied on by `zeKernelReleaseSuffix`, `kernelLocalVersion`, and FIB integration tests; pinned by `TestZeKernelReleaseSuffixIsTheRuntimeConfigs`. Not in `runtime.require`, which can only require `=y` | chosen; AC-23 adds the build guarantee |
| `/proc/config.gz` | `CONFIG_IKCONFIG_PROC=y` in `gokrazy/kernel/kernel.config` line 115, but Arch and Alpine set it too (configs above) | not unique |
| `/proc/version` build string | builder-dependent, nothing pins it | rejected |
| kernel cmdline or an appliance file | absent when Ze's kernel runs a non-appliance userland (the Docker lab host after `le setup docker kernel install`) | rejected: misses AC-2 |

**Per-distro facts** (primary configs fetched 2026-10-29 into the session scratch `kmod/cfg/`; `-` means the symbol is absent from that file):

| Symbol | Debian | Ubuntu | Fedora | RHEL 9 | RHEL 10 | Arch | Alpine lts | Alpine virt | Ze runtime |
|--------|--------|--------|--------|--------|---------|------|-----------|-------------|-----------|
| NET_ACT_POLICE | m | m | m | m | m | m | m | m | y |
| NET_ACT_GACT | m | m | m | m | m | m | m | m | y (test prerequisite only, `runtime.config` comment) |
| NF_FLOW_TABLE, NF_FLOW_TABLE_INET, NFT_FLOW_OFFLOAD | m | m | m | m | m | m | m | m | y (`kernel.config` / `kernel.require`) |
| NF_TABLES, NF_CONNTRACK, NF_CT_NETLINK | m | m | m | m | m | m | m | m | y |
| MPLS_ROUTING, MPLS_IPTUNNEL | m | m | m | m | m | m | m | m | y |
| MPLS_IP_MTU | - | - | - | - | - | - | - | - | y (Ze patch `0002-mpls-ip-mtu.patch`) |
| IPV6_SEG6_FORWARD_TTL, IPV6_SEG6_FORWARD_FRAG | - | - | - | - | - | - | - | - | y (Ze patches `0014`, `0015`) |
| L2TP, PPPOL2TP | m | m | m | m | m | m | m | m | y |
| PPPOE | m | m | m | m | m | m | m | - | y |
| WIREGUARD, XFRM_INTERFACE, INET_ESP, INET6_ESP, INET_AH, INET6_AH | m | m | m | m | m | m | m | m | y |
| XFRM_USER | m | m | y | y | y | m | m | m | y |
| XFRM_MIGRATE (bool) | y | n | y | y | y | y | - | - | y |
| NET_SCH_HTB/HFSC/TBF/FQ/FQ_CODEL/SFQ/PRIO/NETEM/INGRESS, NET_CLS_U32/FW/MATCHALL, NET_ACT_MIRRED | m | m | m | m | m | m | m | m | y |
| NET_ACT_SAMPLE, PSAMPLE | m | m | m | m | m | m | - | - | y |
| MODULE_SIG / MODULE_SIG_FORCE | y / n | y / n | y / n | y / n | y / n | y / n | - | - | not set |
| Module compression | xz | zstd | xz | none set | xz | zstd | - | - | n/a |

Consequences the design carries: `CONFIG_MPLS_IP_MTU`, `CONFIG_IPV6_SEG6_FORWARD_TTL`, and `CONFIG_IPV6_SEG6_FORWARD_FRAG` are Ze-kernel-only (AC-20); Ubuntu cannot do MOBIKE (`XFRM_MIGRATE=n`, a bool, no module helps; refuse); Alpine virt cannot do PPPoE and neither Alpine kernel can do flow sampling (refuse, "not shipped"); RHEL 9 needs `kernel-modules-extra` for L2TP, MPLS and PPPoE (A-7). Module names are the basenames in the Ze runtime build's `modules.builtin` (`act_police`, `nf_flow_table`, `nf_flow_table_inet`, `nft_flow_offload`, `mpls_router`, `mpls_iptunnel`, `l2tp_core`, `l2tp_netlink`, `l2tp_ppp`, `pppoe`, `wireguard`, `xfrm_interface`, `xfrm_user`, `esp4`, `esp6`, `sch_*`, `cls_*`, `act_mirred`, `act_sample`, `psample`, `nf_tables`, `nf_conntrack`, `nf_conntrack_netlink`, `nf_conntrack_<helper>`).

**Corrections and 2026-12-06 reconciliation:**
- Original proposal found one product modprobe; there were four, of which three are kernel-dataplane (l2tp, conntrack helpers, flow-export) and VPP's fourth is deferred post-release (`plan/post-release/features/spec-vpp-embedded-runtime.md`).
- "Load at start, before the privilege drop" never fires under the shipped unit, which runs as `ze` from the first instruction (Q-3); on 2026-12-06, Q-5 (a) scoped the root pre-step to root-owned `/usr` package installs via an explicit fail-closed `UnitSpec.LoadKernelModulesPreStep` opt-in (never inferred from zero-value `WritableZeHome == ""`) to preserve the non-root self-update boundary on `/usr/local`.
- `ze.user` drop and the unit are two routes: the in-daemon load serves a root start; the pre-step serves packaged systemd installs.
- `act_gact` is not a feature need; only the policer coexistence test installs it.
- Conntrack `nfs`/`sqlnet` removal and building all 10 helpers into `gokrazy/kernel/kernel.config` + `kernel.require` already landed in commit `fb65e64acf`; deleting `LoadConntrackModules` and adding the enrolment remain here.

**Defects walked into** (journal row in `plan/journal/silent-fall-through.md`, owned below): `LoadConntrackModules` is a silent no-op when `modprobe` is absent and fails under the unprivileged systemd unit.

**Out of scope here, already homed.**
- VPP VFIO `loadModuleLinux` (`internal/component/vpp/dpdk_linux.go`): deferred post-release to `plan/post-release/features/spec-vpp-embedded-runtime.md` (VPP is post-release per `ai/META-DECISIONS.md`).
- le's own module loading for development hosts and labs: `plan/post-release/engineering/spec-lab-kernel-features-in-setup.md` and `spec-privileged-tests-run-in-a-user-namespace` (closed; its `ppp-access` setup check in `internal/le/setup/ppp.go` runs `modprobe ppp_generic`). `le` never carries this product feature.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/silent-fall-through.md` | 2026-10-29 | `system conntrack module`, `LoadConntrackModules` |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The release suffix is the Ze-kernel marker | `/proc/config.gz`, `/proc/version`, cmdline, an appliance file | the only marker already relied on and tied to the build config; it also covers Ze's kernel under a distro userland |
| Kernel identity before os-release | os-release first | os-release describes the userland, which in a container or on the Docker lab host is not the kernel's vendor |
| os-release selects fix text only | os-release gates loading | modprobe is the same interface everywhere; gating on a name list refuses working hosts (Q-1) |
| Exec the vendor's modprobe | `finit_module` from Go with ze's own `modules.dep` resolution | the owner rule names `modprobe`; re-implementing dependency, alias, blacklist and decompression handling duplicates kmod |
| Modprobe path from `/proc/sys/kernel/modprobe` | `exec.LookPath` | the kernel's own configured helper, independent of the unit's PATH, and fixture-able through the proc root |
| Module source is an explicit three-way declaration | an optional list where empty means none | an empty list read as "no module" is the zero-as-answer shape `ai/rules/principles.md` bans |
| Load modules absent from `/proc/modules` and `modules.builtin`, then let the gate judge | load only after a probe answers absent (the proposal) | the flowtable and policer have no probe yet, and a probe that autoloads (A-10) would hide the need; the gate still judges presence |
| Root pre-step in the unit on `/usr` package installs only (explicit fail-closed `LoadKernelModulesPreStep`) | `CAP_SYS_MODULE` on the daemon; inferring from zero-value `WritableZeHome == ""`; root pre-step on `/usr/local` too; manual only | least privilege for the long-lived process (Q-3) without creating a root escalation over `ze`-writable `/usr/local/lib/ze` (Q-5) or failing open on a zero-value `UnitSpec` |
| Loader isolated in child package `internal/component/kernelcap/loader` | putting `loader_linux.go` in `internal/component/kernelcap/` | keeps `internal/component/kernelcap/` free of `os/exec` so `TestCapabilityProbeExecsNoBinary` holds unmodified over every probe |
| Command spelled `ze kernel module load` via `MustRegisterLocalData` | `ze kernel-module load` | avoids R9 `CheckRootNamespace` collision with the `kernel` YANG namespace and gives structured pipeable output |
| The loader never runs at reload inside the daemon | keep `CAP_SYS_MODULE` across the drop | the daemon holds no module privilege; `systemctl reload` on `/usr` package installs runs the pre-step, other reload routes get the fix text |

## Known Limitations

- A distro not in the supported list is attempted (Q-1) but carries no tested evidence; `docs/guide/ze-install.md` says so.
- Features whose kernel symbol a vendor builds `n` or omits (MOBIKE on Ubuntu, flow sampling on Alpine, PPPoE on Alpine virt) are refused there (unless their enrolment declares `Degrades`); Ze-kernel-only `Degrades` capabilities (MPLS transit MTU, SRv6 forward TTL, SRv6 forward frag) continue to warn and degrade on vendor kernels without refusing start or running `modprobe`, since no module can supply them.
- Standalone `/usr/local` installs where user `ze` owns `/usr/local/lib/ze` omit the systemd root pre-step (Q-5 (a)); operators on vendor kernels there run the printed `sudo modprobe` lines or `sudo ze kernel module load`.
- VPP VFIO module loading (`internal/component/vpp/dpdk_linux.go`) is post-release and deferred to `plan/post-release/features/spec-vpp-embedded-runtime.md`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions with Permitted Survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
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
- [ ] Interop tests for protocol features (N-A: no wire change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/delivery/spec-ze-loads-kernel-modules-on-vendor-kernels.md` only, in the same `./le commit create` script
