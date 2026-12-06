# Spec: privilege-drop-keeps-capabilities

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Correctness defect in the shipped binary: a daemon started as root with `ze.user` set drops every capability at the user switch, so every feature that needs CAP_NET_ADMIN, CAP_NET_RAW or CAP_BPF fails after start. |
| RFC gaps | - |
| Depends | - |
| Phase | 3/3 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The defect.** `dropPrivileges` (`cmd/ze/hub/main_system.go`) calls
`privilege.Drop` when `ze.user` is set. `Drop`
(`internal/core/privilege/drop_unix.go`) runs setgroups, setgid, then setuid,
and verifies the uid and gid. It never sets `PR_SET_KEEPCAPS` and never raises
a capability afterwards. When a process whose uid was 0 switches every uid to
a non-zero value, the kernel clears its permitted and effective capability sets
(capabilities(7), "Effect of user ID changes on capabilities"), unless
`SECBIT_KEEP_CAPS` is set. So a daemon started as root with `ze.user` set holds
no capability after the drop, and every later use fails:

- XFRM state and policy installs (CAP_NET_ADMIN), so IPsec stops working;
- FIB and interface writes (CAP_NET_ADMIN);
- the ESP form TUN `ze-espform` (TUNSETIFF needs CAP_NET_ADMIN);
- eBPF loads (CAP_BPF): the ESP form fast path, the override guard and
  traffic-usage;
- ping and traceroute (CAP_NET_RAW).

**Who is affected.** Only the `ze.user` route. The systemd unit Ze installs
switches the user itself and grants the set as ambient capabilities
(`internal/plugins/systemd/unit.go`, from `privilege.DaemonCapabilities`). The
gokrazy appliance sets no `ze.user` (`gokrazy/ze/config.json`) and runs as root.

**Found by** the historical `spec-ipsec-dual-form-receive-spd-bypass`
(appliance and unit check, 2026-11-12). Not implemented there.

**Fix direction.** Before the setuid, compute the retainable subset of
`privilege.DaemonCapabilities` that the launching root process holds and may
place in its permitted and inheritable sets (`DaemonCapabilities & CapPrm &
(CapBnd | CapInh)`), so a full root process keeps all four capabilities while a
restricted root environment holding a subset (such as `CAP_NET_ADMIN` alone for
an interfaces-and-SSH config) keeps that subset and starts cleanly per
`docs/architecture/system-architecture.md` ("Capabilities without root"). Check
`PR_GET_SECUREBITS` before `setuid` so locked securebits that prevent keeping
permitted or raising ambient capabilities refuse before any irreversible user
switch. Set `PR_SET_KEEPCAPS` across all OS threads before `setuid`, clear it
afterward, set `CapEff = CapPrm = CapInh` to that retained set via two-word v3
all-threads `capset` (dropping all capabilities outside it), and raise the same
set as ambient across all OS threads so forked plugins inherit it.
`privilege.DaemonCapabilities` stays the one declaration of the set. Verify the
result from `/proc/self/status` (`CapEff`, `CapPrm`, `CapInh`, `CapAmb`) as the
drop already verifies the uid. A drop that cannot keep or raise the held set
fails the start with an operator error naming the affected capabilities and the
fix from `privilege.CapabilityRemedy`.

## Required Reading

- [ ] `ai/doors/system.md`, `ai/doors/core.md`, `ai/doors/hub-engine.md`
  → Constraint: `internal/core/privilege` is core-leaf and must not import upward into `internal/component/` or `internal/plugins/`.
  → Constraint: `plugin.StartChild` (`internal/component/plugin/sysproc_linux.go`, `runSpawner`) holds a permanently locked OS thread created during `joinDeclaredPlugins` / `eng.Start`, before `dropPrivileges()` runs; credential and capability syscalls must reach all OS threads (`syscall.AllThreadsSyscall` / `AllThreadsSyscall6`), not single-thread `unix.Prctl` or `unix.Capset`.
- [ ] `docs/architecture/system-architecture.md`, the privilege drop and capability sections
  → Decision: `privilege.DaemonCapabilities` is the single declaration of the four non-root capabilities (`CAP_NET_ADMIN` bit 12, `CAP_NET_RAW` bit 13, `CAP_NET_BIND_SERVICE` bit 10, `CAP_BPF` bit 39), and `privilege.CapabilityRemedy` is the single operator-remedy builder gated on `/proc/self/cgroup` (`ze.service` vs non-systemd).
  → Constraint: `docs/architecture/system-architecture.md` currently claims plugins spawn after `dropPrivileges()` and that `Drop` only runs `setgid` then `setuid`; both disagree with live `cmd/ze/hub/main.go` (`runYANGConfig`) and `drop_unix.go` (`Drop`) and must be corrected in the same change.
- [ ] `docs/architecture/core-design.md`, `## Design decisions`
  → Constraint: 20 design decision rows are derived via `cmd/ze/hub/main_system.go`; all must be given `agrees` or `departs` verdicts in `## Design documents` before design approval.
- [ ] capabilities(7), prctl(2) `PR_SET_KEEPCAPS`, `PR_CAP_AMBIENT`, Linux v3 `capset(2)`
  → Constraint: `CAP_BPF` is bit 39 (>= 32), so `capset` must populate the two-word `LINUX_CAPABILITY_VERSION_3` `[2]unix.CapUserData` array (`data[0]` bits 0–31, `data[1]` bits 32–63).
  → Constraint: Linux `v7.3` `cap_capset` (`security/commoncap.c`) requires `new->cap_inheritable` to be a subset of `old->cap_inheritable | old->cap_bset` unconditionally (even with `CAP_SETPCAP`) and of `old->cap_inheritable | old->cap_permitted` without `CAP_SETPCAP`; `PR_CAP_AMBIENT_RAISE` requires the bit in both `cap_permitted` and `cap_inheritable` with `SECURE_NO_CAP_AMBIENT_RAISE` unset.

## Current Behavior (MANDATORY)

- [ ] `internal/core/privilege/drop.go` - registers `ze.user` and `ze.group` (`env.MustRegister`), parses `DropConfigFromEnv()`, and resolves username/group or numeric IDs + supplementary groups in `resolveIDs`. Returns plain `fmt.Errorf` errors. Package comment inaccurately claims drop runs before spawning plugins.
- [ ] `internal/core/privilege/drop_unix.go` - `Drop` (`//go:build linux || darwin || freebsd || openbsd || netbsd`): returns `nil` when `os.Getuid() != 0` (tested by `TestDropNotRoot`), then runs `syscall.Setgroups`, `syscall.Setgid`, `syscall.Setuid`, and verifies real/effective uid and gid. No `PR_SET_KEEPCAPS`, no `capset`, no `PR_CAP_AMBIENT`, no capability verification.
- [ ] `internal/core/privilege/capabilities.go` - `DaemonCapabilities`, the one declaration of the four non-root daemon capabilities (`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, `CAP_BPF`) and `DaemonCapabilitiesFix`.
- [ ] `internal/core/privilege/check_linux.go` - `CheckPrivileges` reads `CapEff:` from `/proc/self/status` and inventories missing capabilities from `daemonCapabilities` (for root and non-root alike).
- [ ] `internal/core/privilege/membership.go` - `DaemonServiceMembership` and `CapabilityRemedy` produce the operator fix wording gated on `/proc/self/cgroup`.
- [ ] `cmd/ze/hub/main_system.go` & `cmd/ze/hub/main.go` - `dropPrivileges` is the sole caller of `privilege.Drop`. It runs inside `runYANGConfig` **after** store open (`cmdStart`), `logDaemonCapabilities`, `joinDeclaredPlugins`, `eng.Start` (which forks plugins and starts BGP/subsystems), and `writePIDFile`, and **before** post-drop services (`resolv.conf`, boot effects, SSH/API/gNMI/web/LG/MCP, `bootRecord.Start`, runtime XFRM/eBPF/FIB/iface/ping operations, and plugin respawns). On error, `runYANGConfig` prints stderr, calls `logStartupFailure("drop privileges", err)`, stops API and engine, and returns 1.
- [ ] `internal/component/config/storage/tree.go` - `secureNode` refuses any disk-store file or directory whose owner UID differs from `os.Geteuid()`. Because `cmdStart` opens/creates `database/` as root before `dropPrivileges()`, post-drop disk-store writes (`bootRecord.Start`, commits, `statestore`) fail with `ErrPermissions` when `ze.user` is set on a disk store (stdin `-` and `-tags zetest` memory store do not hit `secureNode`).

**Behavior to preserve:**
- Non-root callers (`os.Getuid() != 0`) remain a `nil` no-op in `Drop` (`TestDropNotRoot`), so configs with `environment { daemon { user ... } }` continue to boot under systemd `User=ze`.
- Unset `ze.user` keeps warning on stderr when root and does not drop privileges.
- Non-Linux Unix builds (darwin, FreeBSD, OpenBSD, NetBSD) and non-Unix builds (`drop_other.go`) keep compiling and working without Linux syscalls.
- `privilege.DaemonCapabilities` stays the single declaration of the capability set and `privilege.CapabilityRemedy` stays the single remedy formatter.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Privilege drop | `internal/core/privilege/drop_unix.go` `Drop` | Switches supplementary groups, gid, and uid; verifies uid/gid | Extends: split Linux into `drop_linux.go` to keep, narrow, raise (including ambient), and verify `DaemonCapabilities` across all OS threads |
| The daemon's capability set | `internal/core/privilege/capabilities.go` `DaemonCapabilities` | Single declaration read by systemd unit, `CheckPrivileges`, netns runner, and eBPF unit capability tests | Extends: `Drop` on Linux retains and raises exactly this set |
| Capability inventory & `/proc/self/status` read | `internal/core/privilege/check_linux.go` `CheckPrivileges`, `effectiveCapabilities` | Parses `CapEff:` from `/proc/self/status` | Extends: generalize status parsing in `internal/core/privilege` to read `CapPrm`, `CapBnd`, `CapEff`, `CapInh`, `CapAmb` for pre-check and post-drop verification |
| Missing-capability operator remedy | `internal/core/privilege/membership.go` `CapabilityRemedy` | Builds the operator fix string gated on `ze.service` cgroup membership | Extends: `Drop` uses `CapabilityRemedy` in `*opererr.Error` when capabilities cannot be kept (AC-2) |
| Systemd unit capability grant | `internal/plugins/systemd/unit.go` `writeCapabilities` | Grants `DaemonCapabilities` as `AmbientCapabilities=` and `CapabilityBoundingSet=` with `NoNewPrivileges=true` | Does not apply: systemd switches user itself before exec and never calls `privilege.Drop` |
| eBPF unit capability subprocess pattern | `internal/component/ike/dataplane/unit_capabilities_integration_linux_test.go`, `internal/plugins/trafficusage/unit_capabilities_integration_linux_test.go` | Root test re-execs `os.Args[0]` as a helper subprocess to assert non-root uid and exact `CapEff` without tainting the test binary | Extends: reuse the same re-exec subprocess pattern for guest-root `privilege.Drop` tests |
| Locked plugin spawner OS thread | `internal/component/plugin/sysproc_linux.go` `StartChild`, `runSpawner` | Permanently locks one OS thread for forking child plugins | Does not apply (constraint): proves why `Drop` must use `syscall.AllThreadsSyscall` / `AllThreadsSyscall6` rather than per-thread `unix.Prctl`/`unix.Capset` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/system-architecture.md` | Capabilities without root | `// Design:` of `internal/core/privilege/capabilities.go` | "`privilege.DaemonCapabilities` is the one declaration of the capabilities a non-root daemon runs with" | agrees | Linux `Drop` derives its two-word capability mask, retained subset, ambient raise list, and post-drop verification directly from `privilege.DaemonCapabilities` with no second capability list. |
| `docs/architecture/system-architecture.md` | Capabilities without root | `// Design:` of `internal/core/privilege/check_linux.go` | "A missing capability is not a problem by itself, because the inventory is taken before the config is read and a config that uses nothing the capability serves runs without it: an interfaces-and-SSH config starts with `CAP_NET_ADMIN` alone." | agrees | Linux `Drop` retains the held subset `DaemonCapabilities & CapPrm & (CapBnd | CapInh)` and sheds everything outside it, so a restricted root process holding `CAP_NET_ADMIN` alone still starts and leaves per-feature checks and `daemon-capabilities` doctor reporting to surface missing capabilities; `Drop` fails startup only when keeping or raising the held capabilities fails. |
| `docs/architecture/system-architecture.md` | Capabilities without root | `// Design:` of `internal/core/privilege/membership.go` | "Every site that reports a missing capability takes its remedy from `privilege.CapabilityRemedy`, so the operator reads one wording everywhere." | agrees | Linux `Drop` builds every capability-retention refusal through `opererr` using `privilege.CapabilityRemedy`, preserving cgroup-gated systemd vs non-systemd remediation. |
| `docs/architecture/system-architecture.md` | Privilege Dropping (ExaBGP Pattern) | `// Design:` of `internal/core/privilege/drop_unix.go` | "When `ze.user` is not set, no privilege dropping occurs." | agrees | Unset `ze.user` and non-root starts remain no-ops; when root drops to `ze.user` on Linux, `Drop` retains and narrows capabilities to the held subset of `DaemonCapabilities` and updates this section's outdated description in the same change. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/drop_unix.go` | "`golang.org/x/sys/unix.Capset` and `unix.Prctl` invoke single-thread `RawSyscall`/`Syscall6` on Linux, whereas Go's `syscall.Setgroups`, `syscall.Setgid`, and `syscall.Setuid` apply across all OS threads through `syscall.AllThreadsSyscall`." | agrees | Linux `Drop` uses `syscall.AllThreadsSyscall` and `syscall.AllThreadsSyscall6` for `PR_SET_KEEPCAPS`, `SYS_CAPSET`, and `PR_CAP_AMBIENT` so every OS thread receives the same capability sets. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/drop_unix.go` | "`plugin.StartChild` starts a permanently locked OS thread (`runSpawner`) on the first plugin fork during `joinDeclaredPlugins` / `eng.Start`, before `dropPrivileges` runs in `runYANGConfig`, so per-thread capability syscalls miss `runSpawner` and other worker threads." | agrees | All-threads syscalls ensure `runSpawner` and all live worker threads receive the retained capabilities in their effective, permitted, inheritable, and ambient sets; guest-root tests verify every thread in `/proc/self/task/*/status`. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/capabilities.go` | "`CAP_BPF` is Linux capability bit 39 (`>= 32`), which sits in word 1 (`data[1]`, bit `1 << 7`) of Linux's two-word `LINUX_CAPABILITY_VERSION_3` `[2]unix.CapUserData` array." | agrees | Linux `Drop` encodes the target capability mask into a two-word `LINUX_CAPABILITY_VERSION_3` `[2]unix.CapUserData` array and unit tests verify bit 39 encoding directly. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/drop_unix.go` | "When a thread switches real, effective, and saved UID from 0 to all non-zero values, Linux's `cap_emulate_setxuid` clears `cap_ambient` unconditionally, clears `cap_effective` when `euid` leaves 0, and clears `cap_permitted` unless `SECURE_KEEP_CAPS` is set (`PR_SET_KEEPCAPS` sets or clears `SECURE_KEEP_CAPS` and returns `-EPERM` if `SECURE_KEEP_CAPS_LOCKED` is set)." | agrees | Linux `Drop` pre-checks `PR_GET_SECUREBITS`, sets `PR_SET_KEEPCAPS` before `Setuid`, clears it after `Setuid`, restores `CapEff` via `capset`, and re-raises `CapAmb` via `PR_CAP_AMBIENT_RAISE`. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/drop_unix.go` | "Linux's `cap_capset` requires `new->cap_inheritable` to be a subset of `old->cap_inheritable \| old->cap_bset` unconditionally (even with `CAP_SETPCAP`), requires `new->cap_inheritable` to be a subset of `old->cap_inheritable \| old->cap_permitted` without `CAP_SETPCAP`, requires `new->cap_permitted` to be a subset of `old->cap_permitted`, and requires `new->cap_effective` to be a subset of `new->cap_permitted`." | agrees | Computing `wantMask = daemonMask & pre.CapPrm & (pre.CapBnd | pre.CapInh)` ensures `CapEff = CapPrm = CapInh = wantMask` always satisfies `cap_capset` without requiring `CAP_SETPCAP`. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/drop_unix.go` | "Linux's `PR_CAP_AMBIENT` with `PR_CAP_AMBIENT_RAISE` returns `-EPERM` unless the capability is raised in both `cap_permitted` and `cap_inheritable` and `SECURE_NO_CAP_AMBIENT_RAISE` is not set." | agrees | Linux `Drop` pre-checks `SECURE_NO_CAP_AMBIENT_RAISE`, sets both `CapPrm` and `CapInh` to `wantMask` via `capset`, and then raises each bit of `wantMask` in `CapAmb`. |
| `docs/architecture/system-architecture.md` | Facts | `// Design:` of `internal/core/privilege/drop_unix.go` | "Linux's `PR_CAPBSET_DROP` checks `ns_capable(current_user_ns(), CAP_SETPCAP)` and returns `-EPERM` when the thread does not hold `CAP_SETPCAP` in its effective set." | agrees | Explains why Option A leaves `CapBnd` untouched instead of calling `PR_CAPBSET_DROP`, so restricted root environments without `CAP_SETPCAP` still drop cleanly. |
| `ai/doors/core.md` | Where it sits | door covering `internal/core/privilege` | "It imports neither `internal/component/` nor `internal/plugins/`." | agrees | `internal/core/privilege` imports only stdlib, `golang.org/x/sys/unix`, `internal/core/env`, `internal/core/opererr`, and `internal/core/textbuf`, adding no upward imports. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | anchored to `internal/core/privilege/membership.go` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | BGP route refusal accounting is untouched; this fix only changes Linux privilege-drop capability retention. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | VPP/kernel commit mismatch validation is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Data-plane mismatch verdicts are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall verification is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No data-plane selector or YANG annotation is added or changed. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | BGP egress next-hop rewriting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | BGP export policy chain authoring is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Built-in BGP engine steps are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Export-chain next-hop folding and raw-override provenance are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Policy statement next-hop address handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Forwarded vs locally originated next-hop rules are untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Implied filter-chain display is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | `privilege.Drop` never refuses boot because the launching environment omits an optional capability such as `CAP_BPF` (it retains the held subset `DaemonCapabilities & CapPrm & (CapBnd | CapInh)`); it exits 1 only when the OS credential/capability drop itself fails to keep what root already held. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | VPP/kernel start-time exclusion is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Retaining the held subset of `DaemonCapabilities` across `ze.user` preserves `CAP_NET_ADMIN` and the other capabilities essential services depend on instead of wiping them to zero at `setuid`. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Mandatory-plugin failure handling is untouched; keeping held capabilities across `ze.user` ensures the management plane and firewall retain `CAP_NET_ADMIN`, and a broken OS drop fails startup before serving. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP peer configuration failure reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP neighbor commit retry behavior is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall YANG schema is untouched. |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` of `internal/le/test/qemu/actions.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS/sysrib route arbitration is untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/test/qemu/alltests.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Docker interop kernel-capability scoping is untouched; registering `./internal/core/privilege` in `integrationPackages` only adds our Go integration test package to the QEMU integration phase. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/test/qemu/alltests.go` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Historical ExaBGP 4.2 comparison rules are untouched. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/test/qemu/alltests.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Historical VPN helper startup race work is untouched. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze start` as root with `ze.user` (env `ze_user` or config `environment { daemon { user ...; } }`) set.

### Transformation Path
1. `hub.runYANGConfig` starts the engine (`eng.Start`) and writes/chowns the PID file, then `dropPrivileges` (`cmd/ze/hub/main_system.go`) calls `privilege.Drop`.
2. On Linux, `Drop` resolves target uid/gid/groups, reads `/proc/self/status` (`CapPrm`, `CapBnd`, `CapInh`), and computes `wantMask = DaemonCapabilities & CapPrm & (CapBnd | CapInh)` — all four daemon capabilities on a full root host, or the held subset in a restricted root environment.
3. When `wantMask != 0`, `Drop` pre-checks `PR_GET_SECUREBITS` before any irreversible credential change: if `SECURE_KEEP_CAPS_LOCKED` prevents setting `SECURE_KEEP_CAPS`, or if `SECURE_NO_CAP_AMBIENT_RAISE` prevents raising ambient capabilities, `Drop` refuses before `setuid` with an `*opererr.Error` naming the affected capabilities and `privilege.CapabilityRemedy`.
4. `Drop` enables `PR_SET_KEEPCAPS` across all OS threads (when `wantMask != 0`), runs `Setgroups` -> `Setgid` -> `Setuid`, clears `PR_SET_KEEPCAPS`, sets `CapEff = CapPrm = CapInh = wantMask` via all-threads `SYS_CAPSET` (v3, two words), clears and raises `wantMask` in `CapAmb` across all OS threads, and verifies uid, gid, and all four capability sets (`CapEff`, `CapPrm`, `CapInh`, `CapAmb`) against `wantMask`.
5. Every later privileged call (XFRM, FIB, TUN, eBPF, ping/traceroute) and every subsequently forked/respawned child runs as the target user with `wantMask` (exact `DaemonCapabilities` on a full root host) and zero capabilities outside it.
6. If keeping or raising `wantMask`, switching uid/gid, or post-drop verification fails, `Drop` returns an `*opererr.Error` naming the affected capabilities/cause and remedy; `hub.runYANGConfig` logs the startup failure, shuts down the engine, and exits 1.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Ze to Linux kernel (all OS threads) | `syscall.AllThreadsSyscall` / `AllThreadsSyscall6` (`PR_SET_KEEPCAPS`, `SYS_CAPSET`, `PR_CAP_AMBIENT`), `syscall.Setgroups`/`Setgid`/`Setuid`, `/proc/self/status` | Yes (QEMU `7.3.0-ze`) |
| `privilege.Drop` to `cmd/ze/hub` | Go function return (`*opererr.Error` / `error`) | Yes (QEMU `7.3.0-ze` + `.ci`) |

### Integration Points
- `dropPrivileges` (`cmd/ze/hub/main_system.go`), the sole caller of `privilege.Drop`.

### Changed-Wire Census

**Search evidence:** Ran `git grep -n -E 'privilege\.(Drop|DaemonCapabilities|CheckPrivileges|CapabilityRemedy)|ze[._](user|group)' -- cmd/ internal/ pkg/ test/` and `git grep -n -E 'AllThreadsSyscall|PR_SET_KEEPCAPS|PR_CAP_AMBIENT|Capset|SECBIT_KEEP_CAPS|CAP_SETUID|CAP_SETGID|CAP_SETPCAP' -- cmd/ internal/ pkg/` (known producer/consumer control: `cmd/ze/hub/main_system.go` `dropPrivileges` calling `privilege.Drop`, and `internal/core/privilege/capabilities.go` `DaemonCapabilities`).

No network, IPC, config-file, or plugin-RPC wire format changes: this fix only changes local Linux kernel credential/capability syscalls inside `privilege.Drop` and the error surfaced by `dropPrivileges`.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Go's `syscall.AllThreadsSyscall` / `AllThreadsSyscall6` on Linux applies `PR_SET_KEEPCAPS`, `SYS_CAPSET` (`Pid: 0`), and `PR_CAP_AMBIENT` atomically to every OS thread, including permanently locked threads like `runSpawner`. | Verified Go 1.27.4 / `vendor/golang.org/x/sys/unix/zsyscall_linux.go` (`unix.Prctl`/`unix.Capset` are per-thread; stdlib `Setuid` uses `AllThreadsSyscall`). | Guest-root test spawns a locked OS thread before `Drop` and verifies `/proc/self/task/*/status` on every thread plus XFRM install from a non-main thread. | confirmed |
| A-2 | `cmdStart` opens/creates disk `database/` as root (`uid 0`), causing post-drop `secureNode` (`internal/component/config/storage/tree.go`) to reject writes after `dropPrivileges()` switches `euid`. | Verified in `cmd/ze/ze_core_start.go` (`cmdStart`), `cmd/ze/hub/main.go` (`runYANGConfig`), and `storage/tree.go` (`secureNode`). | Confirmed out of scope at Research Gate (tracked in `plan/journal/container-build-leaves-root-owned-scratch.md` and `plan/release/fixes/spec-ze-user-store-ownership-and-drop-order.md`); AC-1 functional test boots with `ze start running.conf` and proves capability retention cleanly without being blocked by store ownership. | confirmed |
| A-3 | `CAP_BPF` (bit 39) requires `LINUX_CAPABILITY_VERSION_3` with a 2-element `[2]unix.CapUserData` array (`data[1]` bit 7) and is rejected if masked into a single 32-bit word. | Verified in `internal/core/privilege/capabilities.go` (`daemonCapabilities`). | Unit test verifies 2-word mask encoding for all bits in `DaemonCapabilities` including bit 39; guest-root test proves `CapEff` includes bit 39. | confirmed |
| R-1 | Running in a container or restricted bounding set where root holds only a subset of `DaemonCapabilities` (e.g., `CAP_NET_ADMIN` alone for interfaces-and-SSH, without `CAP_BPF`). | `docs/architecture/system-architecture.md` ("Capabilities without root") guarantees an interfaces-and-SSH config starts with `CAP_NET_ADMIN` alone, and Linux `cap_capset` refuses adding a bit to `CapInh` outside `old->cap_inheritable \| old->cap_bset`. | Compute `wantMask = daemonMask & pre.CapPrm & (pre.CapBnd \| pre.CapInh)` so `Drop` retains every held daemon capability, sheds all others, and lets per-feature checks and `daemon-capabilities` doctor reporting surface any capability the host omitted. | mitigated |
| R-2 | `PR_SET_KEEPCAPS` left enabled after `setuid`, or left enabled if `Setgroups`/`Setgid`/`Setuid` fails before switching user, or extra root capabilities left in `CapPrm`/`CapInh`. | Linux `v7.3` `cap_emulate_setxuid` and `PR_SET_KEEPCAPS` semantics (`security/commoncap.c`). | Explicitly clear `PR_SET_KEEPCAPS` to 0 after `setuid` and on pre-`setuid` error paths; set `CapEff = CapPrm = CapInh = wantMask` via all-threads `SYS_CAPSET`, clear/raise `CapAmb = wantMask`, and verify all four sets from `/proc/self/status`. | mitigated |
| R-3 | Leaving `CapBnd` and `PR_SET_NO_NEW_PRIVS` untouched (Option A, approved at Design Gate) means `Drop` does not narrow the kernel bounding set when running as root with `ze.user`, unlike `systemd/unit.go`. | Linux `v7.3` `cap_prctl_drop` requires `CAP_SETPCAP` (absent in some root containers) and `NoNewPrivileges` can block external plugins using file capabilities. | Documented explicitly in `docs/architecture/system-architecture.md`; `CapEff`, `CapPrm`, `CapInh`, and `CapAmb` are strictly narrowed to `wantMask` (at most `DaemonCapabilities`) on every thread, including when `ze.user` resolves to `uid == 0`. | accepted |
| R-4 | Restricted root lacking `CAP_SETUID`/`CAP_SETGID`, or running with `SECURE_KEEP_CAPS_LOCKED` (with `SECURE_KEEP_CAPS` unset) or `SECURE_NO_CAP_AMBIENT_RAISE`, causes the kernel to refuse keeping or raising capabilities. | Linux `v7.3` `cap_task_prctl` returns `-EPERM` for `PR_SET_KEEPCAPS` under `SECURE_KEEP_CAPS_LOCKED` and for `PR_CAP_AMBIENT_RAISE` under `SECURE_NO_CAP_AMBIENT_RAISE`. | Pre-check `PR_GET_SECUREBITS` before `setuid` when `wantMask != 0`, and wrap every syscall or post-drop verification failure in `*opererr.Error` naming the affected capabilities/condition and `privilege.CapabilityRemedy`. | mitigated |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze start` as root with `ze.user` set | → | `cmd/ze/hub` `dropPrivileges` → `internal/core/privilege` `Drop` | `test/plugin/privilege-drop-keeps-capabilities.ci` (guest-root QEMU `.ci` test) and `TestDropKeepsDaemonCapabilitiesAllThreads` (`internal/core/privilege/drop_integration_linux_test.go`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A daemon started as root with `ze.user` set to an unprivileged user (in a guest-root test on Ze's runtime kernel) | After the drop it runs as that uid/gid, its `/proc/<pid>/status` and every OS thread in `/proc/<pid>/task/*/status` have `CapEff == CapPrm == CapInh == CapAmb == privilege.DaemonCapabilities` (and in a restricted root environment holding only a subset of `DaemonCapabilities`, retains exactly `DaemonCapabilities & CapPrm & (CapBnd \| CapInh)`), a child forked after the drop inherits the ambient set, and installing an XFRM state succeeds (red before the fix, green after) | No capability outside the retained subset of `privilege.DaemonCapabilities` may survive in `CapEff`, `CapPrm`, `CapInh`, or `CapAmb`, because the drop exists to shed all other root privileges; `CapBnd` stays as inherited from the host/container because trimming `CapBnd` requires `CAP_SETPCAP` (Option A) |
| AC-2 | A root process calling `privilege.Drop` (or `ze start` with `ze.user` set) when the held capabilities in `wantMask` cannot be kept or raised (for example, `SECURE_KEEP_CAPS_LOCKED` with `SECURE_KEEP_CAPS == 0`, `SECURE_NO_CAP_AMBIENT_RAISE`, a capability syscall error, or post-drop `/proc/self/status` verification mismatch) | `Drop` refuses before `setuid` when caught by the `PR_GET_SECUREBITS` pre-check, returns an `*opererr.Error` naming the affected capabilities (or syscall/verification failure), why it matters, and the operator fix from `privilege.CapabilityRemedy`, and `ze start` logs the startup failure, stops the engine, and exits 1 | None: a drop that loses capabilities root already held for the daemon, or fails to shed extra ones, cannot leave the daemon running silently broken |
| AC-3 | Non-root start (`os.Getuid() != 0`) with `ze.user` set, root start without `ze.user`, non-Linux Unix (`darwin`/BSD) and non-Unix builds, and privilege-drop documentation | Non-root `Drop` remains a `nil` no-op (`TestDropNotRoot`); unset `ze.user` keeps printing its warning; non-Linux builds compile and pass unit tests unchanged; `docs/architecture/system-architecture.md` ("Privilege Dropping", "Capabilities without root", and `## Facts`) and `internal/core/privilege/drop.go` accurately describe the Linux capability-retaining drop and live startup order | Non-Linux Unix keeps uid/gid-only drop because Linux capabilities exist only on Linux (`ai/META-DECISIONS.md`) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDaemonCapabilityMaskWords` (`internal/core/privilege/`) | Two-word `[2]unix.CapUserData` mask covers all `DaemonCapabilities` including `CAP_BPF` bit 39 in word 1 and sets no extra bits (AC-1) | PASS |
| `TestParseStatusCapabilities` (`internal/core/privilege/`) | Parses `CapPrm`, `CapBnd`, `CapEff`, `CapInh`, `CapAmb` from `/proc/self/status` text and rejects missing or malformed lines (AC-1, AC-2) | PASS |
| `TestRetainedDaemonCapabilityMask` (`internal/core/privilege/`) | Computes `wantMask = daemonMask & CapPrm & (CapBnd \| CapInh)` for full root, restricted subset (e.g., `CAP_NET_ADMIN` alone), and zero held capabilities, shedding all bits outside `DaemonCapabilities` (AC-1) | PASS |
| `TestCheckDropSecurebitsRefusal` (`internal/core/privilege/`) | Pre-check refuses `SECURE_KEEP_CAPS_LOCKED` (with `SECURE_KEEP_CAPS` unset) and `SECURE_NO_CAP_AMBIENT_RAISE` when `wantMask != 0`, returning `*opererr.Error` naming the affected capabilities and `CapabilityRemedy` (AC-2) | PASS |
| `TestVerifyDroppedCapabilities` (`internal/core/privilege/`) | Post-drop verification rejects both lost capabilities from `wantMask` and extra capabilities outside `wantMask` in any of `CapEff`, `CapPrm`, `CapInh`, `CapAmb` (AC-1, AC-2) | PASS |
| `TestDropNotRoot` (`internal/core/privilege/drop_test.go`, existing) | Preserves `nil` no-op when `os.Getuid() != 0` (AC-3) | PASS |

### Integration Tests (Linux guest-root)
| Test | Validates | Status |
|------|-----------|--------|
| `TestDropKeepsDaemonCapabilitiesAllThreads` (`internal/core/privilege/drop_integration_linux_test.go`, `//go:build integration && linux`, `//ze:guest-root`) | Re-execs helper subprocess as root with a permanently locked secondary OS thread, calls `privilege.Drop`, asserts every `/proc/self/task/*/status` thread holds target uid/gid and exact `DaemonCapabilities` in `CapEff`/`CapPrm`/`CapInh`/`CapAmb`, verifies a forked child inherits `CapEff`, and installs an XFRM state in an isolated `CLONE_NEWNET` namespace from a non-main thread (AC-1) | RED (`7dae3adebf`) -> PASS (`0b5af21683`, QEMU `7.3.0-ze`) |
| `TestDropKeepsRestrictedDaemonCapabilitySubset` (`internal/core/privilege/drop_integration_linux_test.go`, `//go:build integration && linux`, `//ze:guest-root`) | Re-execs helper subprocess as root, drops `CAP_BPF` from `CapBnd` and `CapPrm`, calls `privilege.Drop`, asserts the drop succeeds keeping `CAP_NET_ADMIN \| CAP_NET_RAW \| CAP_NET_BIND_SERVICE` across `CapEff`/`CapPrm`/`CapInh`/`CapAmb` and shedding all non-daemon capabilities (AC-1, `Capabilities without root`) | RED (`7dae3adebf`) -> PASS (`0b5af21683`, QEMU `7.3.0-ze`) |
| `TestDropRefusesUnkeepableCapabilities` (`internal/core/privilege/drop_integration_linux_test.go`, `//go:build integration && linux`, `//ze:guest-root`) | Re-execs helper subprocess as root, sets `SECBIT_NO_CAP_AMBIENT_RAISE` (and a second subtest with `SECBIT_KEEP_CAPS_LOCKED`), calls `privilege.Drop`, asserts it refuses BEFORE switching UID (stays uid 0) and returns `*opererr.Error` naming the affected `DaemonCapabilities` and `CapabilityRemedy` (AC-2) | RED (`7dae3adebf`) -> PASS (`0b5af21683`, QEMU `7.3.0-ze`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `privilege-drop-keeps-capabilities` | `test/plugin/privilege-drop-keeps-capabilities.ci` (`option=needs-linux:caps=net-admin,net-raw,net-bind,bpf`, guest-root `plugin` suite) | Starts real `ze start -` as root with `ze_user=65534`, verifies the running daemon's uid and `/proc/<pid>/status` `CapEff`/`CapPrm`/`CapInh`/`CapAmb` equal `DaemonCapabilities`, verifies `show doctor` reports zero missing daemon capabilities, and proves a dropped daemon starts and operates with those capabilities (AC-1, AC-2) | PASS (`0b3a0dad85`, QEMU `7.3.0-ze`) |

## Subsystems changed

- `internal/core/privilege` - split Linux `Drop` into `drop_linux.go` to compute `wantMask = daemonMask & CapPrm & (CapBnd | CapInh)`, pre-check `PR_GET_SECUREBITS`, keep and narrow `CapEff`/`CapPrm`/`CapInh`/`CapAmb` to `wantMask` across all OS threads via `syscall.AllThreadsSyscall`/`AllThreadsSyscall6`, verify uid/gid and all four sets, return `*opererr.Error` via `CapabilityRemedy` on refusal, update `drop.go` comment, and add unit and guest-root integration tests.
- `internal/le/test/qemu` - register `./internal/core/privilege` in `integrationPackages` (`alltests.go`) so the new `integration && linux` tests execute in QEMU runs.
- `test/plugin` - add `test/plugin/privilege-drop-keeps-capabilities.ci` (`option=needs-linux:caps=net-admin,net-raw,net-bind,bpf`) exercising `ze start` with `ze.user` through the real daemon binary.

### Integration Checklist
- [x] YANG schema / validation: N-A (no config leaf added or changed; `ze.user` and `ze.group` already exist).
- [x] CLI grammar / completion: N-A (no CLI verb or flag changed).
- [x] Doctor check / diagnostic code: N-A (existing `daemon-capabilities` check in `internal/component/doctor/checks_daemon_capabilities.go` reads `privilege.CheckPrivileges` and already covers missing capabilities; `Drop` fails startup via existing `logStartupFailure("drop privileges", err)` with `*opererr.Error` using `CapabilityRemedy`).
- [x] Functional test: Yes (`test/plugin/privilege-drop-keeps-capabilities.ci`) and QEMU integration package registration (`internal/le/test/qemu`).
- [x] Env var: N-A (`ze.user` and `ze.group` already registered in `internal/core/privilege/drop.go`).

### Documentation Update Checklist
- [x] `docs/architecture/system-architecture.md` - update "Privilege Dropping (ExaBGP Pattern)" and "Capabilities without root" (verified via `./le doc check all` and `./le spec citation anchors spec plan/release/fixes/spec-privilege-drop-keeps-capabilities.md`); `## Facts` updated during design.
- [x] `internal/core/privilege/drop.go` - fix stale package comment claiming drop runs before spawning plugins.

## Design presentation

### What changes
When Ze starts as root on Linux with `ze.user` configured, `privilege.Drop` now retains the held subset of `privilege.DaemonCapabilities` (`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`, `CAP_BPF`, intersected with the launching process's `CapPrm` and `CapBnd | CapInh`) across every OS thread in the daemon, raising that exact set in `CapEff`, `CapPrm`, `CapInh`, and `CapAmb` and shedding all other root capabilities. On a full root host all four capabilities survive; in a restricted container holding only a subset (such as `CAP_NET_ADMIN` alone for interfaces-and-SSH), that subset survives and Ze starts cleanly while per-feature checks and `show doctor` report any omitted capability. If the kernel blocks keeping or raising the held set (for example, `SECURE_KEEP_CAPS_LOCKED` or `SECURE_NO_CAP_AMBIENT_RAISE`, a capability syscall error, or a post-drop verification mismatch), `Drop` refuses (before `setuid` when caught by the securebits pre-check) and returns an operator error naming the affected capabilities and the remedy from `privilege.CapabilityRemedy`, causing `ze start` to exit 1. Non-root starts, unset `ze.user`, and non-Linux Unix builds keep their current behavior unchanged.

### Before and after
1. **Starting Ze as root with `ze.user=65534` on Linux:**
   - **Before:** `privilege.Drop` runs `setgroups`, `setgid`, `setuid` with no `PR_SET_KEEPCAPS`; the kernel clears `CapEff`, `CapPrm`, `CapInh`, and `CapAmb` to `0000000000000000`, and later XFRM, FIB, interface, TUN, eBPF, and ping operations fail with `operation not permitted`.
   - **After:** `privilege.Drop` enables `PR_SET_KEEPCAPS` across all OS threads, switches groups and uid, clears `PR_SET_KEEPCAPS`, sets `CapEff = CapPrm = CapInh = DaemonCapabilities` via two-word v3 all-threads `capset`, raises `DaemonCapabilities` as ambient across all OS threads, and verifies uid/gid and all four capability sets; XFRM, FIB, TUN, eBPF, ping, and forked plugins run as uid `65534` with exactly `DaemonCapabilities`.
2. **Starting Ze as root with `ze.user=65534` in a restricted container holding `CAP_NET_ADMIN` alone (no `CAP_BPF`):**
   - **Before:** `privilege.Drop` clears `CAP_NET_ADMIN` to `0000000000000000`, breaking interfaces and FIB even though the container granted `CAP_NET_ADMIN`.
   - **After:** `privilege.Drop` retains `CAP_NET_ADMIN` in `CapEff`, `CapPrm`, `CapInh`, and `CapAmb`, sheds non-daemon capabilities, and starts cleanly per `Capabilities without root` while `show doctor` and any configured eBPF feature report missing `CAP_BPF`.
3. **Starting Ze as root with `ze.user=65534` under `SECURE_KEEP_CAPS_LOCKED` or `SECURE_NO_CAP_AMBIENT_RAISE`:**
   - **Before:** `privilege.Drop` switches uid silently with zero capabilities, and Ze starts broken until privileged calls fail later with no startup explanation.
   - **After:** `privilege.Drop` detects the blocking securebit via `PR_GET_SECUREBITS` before calling `setuid`, returns an `*opererr.Error` naming the affected daemon capabilities and the remedy from `privilege.CapabilityRemedy`, and `ze start` logs the startup failure, stops the engine, and exits 1.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Fail `ze start` with exit 1 whenever any capability in `DaemonCapabilities` (such as `CAP_BPF`) is absent from the launching container's `CapPrm`/`CapBnd` | Contradicts `docs/architecture/system-architecture.md` ("Capabilities without root": *"an interfaces-and-SSH config starts with `CAP_NET_ADMIN` alone"*) and `docs/architecture/core-design.md` ("Ze always starts"). Retaining `DaemonCapabilities & CapPrm & (CapBnd \| CapInh)` keeps every held daemon capability while letting per-feature checks report omitted capabilities. |
| Also drop `CapBnd` via all-threads `PR_CAPBSET_DROP` and set `PR_SET_NO_NEW_PRIVS=1` to mirror `systemd/unit.go` identically (Option B) | `PR_CAPBSET_DROP` requires `CAP_SETPCAP` (`cap_prctl_drop` in Linux `v7.3` `security/commoncap.c`), breaking restricted root containers that hold `DaemonCapabilities` without `CAP_SETPCAP` unless silently skipped, and `NoNewPrivileges` can block external plugins invoking file-capability helpers. Option A satisfies AC-1 across `CapEff`, `CapPrm`, `CapInh`, and `CapAmb` with no extra capability prerequisite. |
| Widen this spec to also fix root-owned `database/` permission failures (`secureNode`) when `ze.user` drops from root | Separate startup-ordering and storage-ownership defect; Thomas confirmed at the Research Gate to keep this spec focused on retaining capabilities across the drop and record the `database/` ownership block in its own journal row and separate spec. |

### Documents departed from
none

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Scope of root-owned `database/` permission block (`secureNode`) found on the `ze.user` boot path | (a) Keep this spec focused on retaining capabilities across the drop and record the `database/` ownership block separately; (b) Widen this spec to also fix `database/` ownership under `ze.user` | (a) Selected by Thomas at Research Gate (2026-12-06) |
| C-2 | Whether `privilege.Drop` should also drop `CapBnd` and set `PR_SET_NO_NEW_PRIVS=1` | (a) Keep and narrow `CapEff`/`CapPrm`/`CapInh`/`CapAmb` across all OS threads, leave `CapBnd`/`NoNewPrivileges` untouched; (b) Also drop `CapBnd` (needs `CAP_SETPCAP`) and set `NoNewPrivileges=1` | (a) Selected by Thomas at Design Gate (2026-12-06) |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `lifetime-ends-before-its-last-reader.md` | 2026-11-12 | `privilege.Drop` clears every capability at the `ze.user` setuid |

## Implementation Steps

1. **Phase 1: Wiring and failing tests (red first)** -- add unit tests in `internal/core/privilege/` (two-word mask, `/proc/self/status` capability parser, retained-subset computation, securebits pre-check refusal, post-drop verification), add guest-root integration tests (`TestDropKeepsDaemonCapabilitiesAllThreads`, `TestDropKeepsRestrictedDaemonCapabilitySubset`, `TestDropRefusesUnkeepableCapabilities`) in `internal/core/privilege/drop_integration_linux_test.go`, register `./internal/core/privilege` in `internal/le/test/qemu/alltests.go`, and add `test/plugin/privilege-drop-keeps-capabilities.ci`; run in QEMU on Ze's runtime kernel and confirm red (`CapEff == 0`, XFRM `EPERM`).
2. **Phase 2: Linux capability-retaining drop and refusal** -- restrict `drop_unix.go` to `//go:build darwin || freebsd || openbsd || netbsd`, implement `drop_linux.go` (`//go:build linux`) with `wantMask = daemonMask & CapPrm & (CapBnd | CapInh)`, `PR_GET_SECUREBITS` pre-check, all-threads `PR_SET_KEEPCAPS` (clearing `PR_SET_KEEPCAPS(0)` after `setuid` only when `Drop` itself enabled it, so a host with both `SECURE_KEEP_CAPS` and `SECURE_KEEP_CAPS_LOCKED` already set does not hit `EPERM`), `Setgroups`/`Setgid`/`Setuid`, v3 `SYS_CAPSET`, `PR_CAP_AMBIENT`, post-drop verification of uid/gid and all four capability sets, and `*opererr.Error` via `CapabilityRemedy`; confirm all unit tests, guest-root integration tests, `.ci` functional test, lint, and `./le go vet-platforms darwin` pass.
3. **Phase 3: Documentation and comment alignment** -- update `docs/architecture/system-architecture.md` ("Privilege Dropping (ExaBGP Pattern)" and "Capabilities without root") and `internal/core/privilege/drop.go` comment in the same change; run `./le doc check all` and `./le arch tier check`.

## Checklist

- [x] Tests written
- [x] Tests FAIL
- [x] Tests PASS
- [x] Scoped verification run by main thread: `./le test unit pkg path ./internal/core/privilege/`, `./le go lint run scope "./internal/core/privilege"`, `./le test unit pkg path ./internal/core/privilege/ vet`, `./le arch tier check`, `./le doc check all`, and guest-root QEMU proof on Ze's runtime kernel (`TestDropKeepsDaemonCapabilitiesAllThreads`, `TestDropKeepsRestrictedDaemonCapabilitySubset`, `TestDropRefusesUnkeepableCapabilities`, `test/plugin/privilege-drop-keeps-capabilities.ci`)

---

## Implementation Summary

### What Was Implemented
- Split Linux privilege dropping into `internal/core/privilege/drop_linux.go` (`//go:build linux`) and restricted `internal/core/privilege/drop_unix.go` to `//go:build darwin || freebsd || openbsd || netbsd` (`0b5af21683`).
- Added platform-independent capability helpers in `internal/core/privilege/drop_caps.go` (`parseStatusCapabilities`, `daemonCapabilityMask`, `capabilityMaskWords`, `retainedDaemonCapabilityMask`, `capabilityNamesForMask`, `checkDropSecurebits`, `verifyDroppedCapabilities`) and unified `/proc/self/status` parsing with `internal/core/privilege/check_linux.go` (`readStatusCapabilities`, `effectiveCapabilities`).
- Implemented Linux `Drop` to compute `wantMask = DaemonCapabilities & CapPrm & (CapBnd | CapInh)`, pre-check `PR_GET_SECUREBITS` before `setuid`, enable `PR_SET_KEEPCAPS` across all OS threads when needed (and clear it afterward or on pre-`setuid` error), switch `Setgroups -> Setgid -> Setuid`, narrow `CapEff`/`CapPrm`/`CapInh` via two-word `LINUX_CAPABILITY_VERSION_3` all-threads `SYS_CAPSET`, clear and raise `CapAmb` across all OS threads via `PR_CAP_AMBIENT`, verify UID/GID and all four capability sets from `/proc/self/status`, and return `*opererr.Error` carrying `CapabilityRemedy` on refusal.
- Added unit tests in `internal/core/privilege/drop_caps_test.go`, guest-root QEMU integration tests in `internal/core/privilege/drop_integration_linux_test.go` (`7dae3adebf`), registered `./internal/core/privilege` in `internal/le/test/qemu/alltests.go` (`integrationPackages`), and added real-daemon functional test `test/plugin/privilege-drop-keeps-capabilities.ci` (`0b5af21683`, doctor JSON assertion updated with independent `ze-test-judge` approval in `0b3a0dad85`).

### Bugs Found/Fixed
- `privilege.Drop` cleared all Linux capabilities (`CapEff`/`CapPrm`/`CapInh`/`CapAmb == 0`) on `ze.user` switch (`0b5af21683`); covered by `TestDropKeepsDaemonCapabilitiesAllThreads`, `TestDropKeepsRestrictedDaemonCapabilitySubset`, `TestDropRefusesUnkeepableCapabilities`, and `test/plugin/privilege-drop-keeps-capabilities.ci` (RED at `7dae3adebf` -> GREEN at `0b5af21683`/`0b3a0dad85` on `7.3.0-ze`).
- Discovered separate root-owned `database/` permission block (`secureNode`) and startup drop-order defect during research; recorded in `plan/journal/container-build-leaves-root-owned-scratch.md` and `plan/release/fixes/spec-ze-user-store-ownership-and-drop-order.md` per Choice C-1(a).

### Documentation Updates
- `docs/architecture/system-architecture.md` (`0b5af21683`, `fe91c49fd8`): updated "Privilege Dropping (ExaBGP Pattern)", "Capabilities without root", and `## Facts` with verified anchors:
  - `<!-- source: internal/core/privilege/drop_linux.go -- Drop, applyRetainedCapabilities -->`
  - `<!-- source: internal/core/privilege/drop_caps.go -- parseStatusCapabilities, retainedDaemonCapabilityMask, checkDropSecurebits, verifyDroppedCapabilities -->`
  - `<!-- source: internal/core/privilege/drop_unix.go -- Drop -->`
  - `<!-- source: internal/core/privilege/check_linux.go -- CheckPrivileges, effectiveCapabilities -->`
- `internal/core/privilege/drop.go` (`0b5af21683`): updated package doc and `// Detail:` headers to match live startup order and Linux capability retention.
- `./le doc check all`: 0 issues in `docs/architecture/system-architecture.md` or any file touched by this spec (only unrelated foreign working-tree findings in `cmd/ze/help_command.go`, `docs/guide/dataplane-features.md`, and `internal/component/bgp/plugins/cmd/peer/peer.go`).

### Deviations from Plan
- The spec's Functional Tests table initially drafted `ze start -` with `ze_user=65534`; Ze's docker-host QEMU guest (`/etc/passwd`, `internal/appliance/dockerhost/accounts.go`) carries `sshd` (uid 22) and `ze` rather than `nobody` (65534), so `test/plugin/privilege-drop-keeps-capabilities.ci` starts `ze start running.conf` with `environment { daemon { user "sshd"; pid "daemon.pid"; } }` and resolves `sshd`'s UID/GID dynamically.
- In `test/plugin/privilege-drop-keeps-capabilities.ci`, `show doctor | json` assertion was changed from `"ready": true` to `"diagnostics":` (keeping `"schema-version":` and `reject=stdout:contains=doctor-daemon-capability-missing`) with independent `ze-test-judge` approval (`0b3a0dad85`, `Weakening-approved:`) because unrelated guest checks can report non-ready while `daemon-capabilities` is clean.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | Functional `.ci` originally asserted `"ready": true` on `show doctor | json` and assumed `nobody`/`65534` existed in `/etc/passwd`. | Ze's QEMU guest `/etc/passwd` provides `sshd` (22) and `ze` (not `nobody`), and `show doctor` overall `ready` reflects unrelated guest environment checks rather than `daemon-capabilities` alone. | Phase 1/2 QEMU run on `7.3.0-ze`. | Switched to `sshd` (resolved from `/etc/passwd`) and updated the doctor assertion to `"diagnostics":` + `reject=stdout:contains=doctor-daemon-capability-missing` via independent `ze-test-judge` (`0b3a0dad85`). |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Retain `DaemonCapabilities & CapPrm & (CapBnd \| CapInh)` across Linux `ze.user` drop | Done | `internal/core/privilege/drop_caps.go:174` (`retainedDaemonCapabilityMask`), `internal/core/privilege/drop_linux.go:41` (`Drop`) | Keeps full 4 capabilities on full root and held subset on restricted root |
| Pre-check `PR_GET_SECUREBITS` before irreversible `setuid` | Done | `internal/core/privilege/drop_linux.go:66`, `internal/core/privilege/drop_caps.go:193` (`checkDropSecurebits`) | Refuses `SECURE_KEEP_CAPS_LOCKED` (without `SECURE_KEEP_CAPS`) and `SECURE_NO_CAP_AMBIENT_RAISE` before `Setuid` |
| All-threads `PR_SET_KEEPCAPS`, two-word v3 `SYS_CAPSET`, and `PR_CAP_AMBIENT` | Done | `internal/core/privilege/drop_linux.go:80,96,158,226,236` (`allThreadsPrctl`, `allThreadsCapset`, `applyRetainedCapabilities`) | Reaches permanently OS-locked threads like `runSpawner`; clears `PR_SET_KEEPCAPS` after `setuid` when `Drop` set it |
| Verify UID, GID, and `CapEff`/`CapPrm`/`CapInh`/`CapAmb` from `/proc/self/status` | Done | `internal/core/privilege/drop_linux.go:110,114,203` (`verifyDroppedIDs`), `internal/core/privilege/drop_caps.go:58,222` (`parseStatusCapabilities`, `verifyDroppedCapabilities`) | Rejects both lost retained bits and unexpected extra bits |
| Fail startup with `*opererr.Error` naming affected capabilities and `CapabilityRemedy` | Done | `internal/core/privilege/drop_linux.go:53-124,254-290`, `internal/core/privilege/drop_caps.go:193-264`, `cmd/ze/hub/main.go:1479` | Sole caller `dropPrivileges` -> `hub.runYANGConfig` logs startup failure, stops engine, exits 1 |
| Keep `DaemonCapabilities` as the single declaration and preserve non-root/non-Linux behavior | Done | `internal/core/privilege/drop_caps.go:154`, `internal/core/privilege/drop_unix.go:5`, `internal/core/privilege/drop_linux.go:42` | No second capability list; non-root `Drop` returns `nil`; non-Linux Unix untouched |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestDropKeepsDaemonCapabilitiesAllThreads`, `TestDropKeepsRestrictedDaemonCapabilitySubset` (`drop_integration_linux_test.go`), `test/plugin/privilege-drop-keeps-capabilities.ci`, `TestDaemonCapabilityMaskWords`, `TestRetainedDaemonCapabilityMask` (`drop_caps_test.go`) | RED (`7dae3adebf`) -> PASS (`0b5af21683`, `0b3a0dad85`) on QEMU `7.3.0-ze`; XFRM install on locked non-main thread + ambient inheritance + all-threads `/proc/<pid>/task/*/status` verified |
| AC-2 | Done | `TestDropRefusesUnkeepableCapabilities` (`drop_integration_linux_test.go`), `TestCheckDropSecurebitsRefusal`, `TestVerifyDroppedCapabilities` (`drop_caps_test.go`) | RED (`7dae3adebf`) -> PASS (`0b5af21683`) on QEMU `7.3.0-ze`; stays uid 0 on refusal and returns `*opererr.Error` with `CapabilityRemedy` |
| AC-3 | Done | `TestDropNotRoot` (`drop_test.go`), `internal/core/privilege/drop_unix.go`, `internal/core/privilege/drop.go`, `docs/architecture/system-architecture.md` | Host macOS unit/vet/lint pass; `./le doc check all` clean on touched docs |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestDaemonCapabilityMaskWords` | Done | `internal/core/privilege/drop_caps_test.go:24` | PASS (`-race`) |
| `TestParseStatusCapabilities` | Done | `internal/core/privilege/drop_caps_test.go:70` | PASS (`-race`) |
| `TestRetainedDaemonCapabilityMask` | Done | `internal/core/privilege/drop_caps_test.go:171` | PASS (`-race`) |
| `TestCheckDropSecurebitsRefusal` | Done | `internal/core/privilege/drop_caps_test.go:253` | PASS (`-race`) |
| `TestVerifyDroppedCapabilities` | Done | `internal/core/privilege/drop_caps_test.go:335` | PASS (`-race`) |
| `TestDropNotRoot` | Done | `internal/core/privilege/drop_test.go:183` | PASS (`-race`) |
| `TestDropKeepsDaemonCapabilitiesAllThreads` | Done | `internal/core/privilege/drop_integration_linux_test.go:129` | RED -> PASS on QEMU `7.3.0-ze` |
| `TestDropKeepsRestrictedDaemonCapabilitySubset` | Done | `internal/core/privilege/drop_integration_linux_test.go:141` | RED -> PASS on QEMU `7.3.0-ze` |
| `TestDropRefusesUnkeepableCapabilities` | Done | `internal/core/privilege/drop_integration_linux_test.go:152` | RED -> PASS on QEMU `7.3.0-ze` (`no-ambient-raise`, `keep-caps-locked`) |
| `privilege-drop-keeps-capabilities` | Done | `test/plugin/privilege-drop-keeps-capabilities.ci` | PASS (`1/1`) on QEMU `7.3.0-ze` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/privilege/drop_linux.go` | Done | Created (`0b5af21683`, Linux `Drop`) |
| `internal/core/privilege/drop_caps.go` | Done | Created (`0b5af21683`, capability mask/status/securebits/verify helpers) |
| `internal/core/privilege/drop_caps_test.go` | Done | Created (`0b5af21683`, unit tests) |
| `internal/core/privilege/drop_integration_linux_test.go` | Done | Created (`7dae3adebf`, guest-root QEMU integration tests) |
| `internal/core/privilege/drop_unix.go` | Done | Updated build tag to non-Linux Unix (`0b5af21683`) |
| `internal/core/privilege/drop.go` | Done | Updated package comment and file headers (`0b5af21683`) |
| `internal/core/privilege/check_linux.go` | Done | Unified `/proc/self/status` parsing via `parseStatusCapabilities` (`0b5af21683`) |
| `internal/le/test/qemu/alltests.go` | Done | Registered `./internal/core/privilege` in `integrationPackages` (`7dae3adebf`) |
| `test/plugin/privilege-drop-keeps-capabilities.ci` | Done | Created (`0b5af21683`), doctor JSON check approved (`0b3a0dad85`) |
| `docs/architecture/system-architecture.md` | Done | Updated privilege dropping, capabilities without root, and Facts (`fe91c49fd8`, `0b5af21683`) |

### Audit Summary
- **Total items:** 29 (6 task requirements + 3 ACs + 10 tests + 10 files)
- **Done:** 29
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (minor `.ci` user/doctor-JSON adjustments recorded in Deviations from Plan and approved by `ze-test-judge`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Retain `privilege.DaemonCapabilities` across `ze.user` privilege drop on all OS threads so XFRM/FIB/TUN/eBPF/ping and forked plugins work post-drop | Functional `.ci` + Guest-root integration test (RED -> GREEN on `7.3.0-ze`) | `test/plugin/privilege-drop-keeps-capabilities.ci` (`1/1 PASS`: `OK: daemon pid=254 uid=22 gid=22 threads=13 caps=0000008000003400`, zero `doctor-daemon-capability-missing`); `TestDropKeepsDaemonCapabilitiesAllThreads` RED (`7dae3adebf`, `0x0`) -> PASS (`0b5af21683`, all threads `0x0000008000003400`, forked child inherits ambient set, XFRM `XfrmStateAdd`/`XfrmStateDel` succeeds from locked non-main thread) |
| Retain held subset cleanly in restricted root environments (e.g., without `CAP_BPF`) while shedding all non-daemon root capabilities | Guest-root integration test + unit test (RED -> GREEN on `7.3.0-ze`) | `TestDropKeepsRestrictedDaemonCapabilitySubset` RED (`7dae3adebf`, `0x0`) -> PASS (`0b5af21683`, retains `0x0000000000003400` across all threads and sheds non-daemon bits); `TestRetainedDaemonCapabilityMask` PASS (`-race`) |
| Refuse startup cleanly before `setuid` with an `*opererr.Error` carrying `CapabilityRemedy` when held capabilities cannot be kept or raised | Negative guest-root integration test + unit tests (RED -> GREEN on `7.3.0-ze`) | `TestDropRefusesUnkeepableCapabilities/no-ambient-raise` & `keep-caps-locked` RED (`7dae3adebf`, switched to `uid=22`) -> PASS (`0b5af21683`, stayed `uid=0`, returned `*opererr.Error` with `CapabilityRemedy`); `TestCheckDropSecurebitsRefusal` and `TestVerifyDroppedCapabilities` PASS (`-race`) |
| Keep `DaemonCapabilities` as the single declaration and preserve non-root, unset `ze.user`, and non-Linux builds | Unit tests + cross-platform vet + doc check | `TestDaemonCapabilityMaskWords` and `TestDropNotRoot` PASS (`-race`); `./le test unit pkg path ./internal/core/privilege/ vet` PASS; `./le go lint run scope "./internal/core/privilege"` PASS (darwin + `GOOS=linux -tags=integration`); `./le doc check all` 0 issues in `docs/architecture/system-architecture.md` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Fix root-owned `database/` ownership (`secureNode`) and pre-drop plugin fork ordering when `ze start <file>` runs as root with `ze.user` | Explicitly out of scope for this spec per owner decision C-1(a) at Research Gate (2026-12-06); all in-scope items of this spec are complete | `plan/release/fixes/spec-ze-user-store-ownership-and-drop-order.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/privilege-drop-keeps-capabilities-4abe51c3-b4e4-48b5-beb5-8254bce6dfba.md` |
| `./le spec review check` | `OK (9 code files, clean, hashes match tmp/review/privilege-drop-keeps-capabilities-4abe51c3-b4e4-48b5-beb5-8254bce6dfba.md)` |
| Rounds | 1 |
| Reviewer lenses used | `logic+wiring`, `security+edge-cases`, `spec+design-docs+style` (all 3 lenses + `/ze-review-spec` + Ze Go Style pass run inline in independent closure agent) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | CLEAN | Run 1 found 0 BLOCKER, 0 ISSUE across all 9 reviewable files (`fe91c49fd8..b69516906c`). Two non-blocking NOTEs noted: (1) `drop_integration_linux_test.go:2` still has `// Related: drop_unix.go -- Drop` (test-only comment); (2) spec Functional Tests row said `ze_user=65534` while `.ci` uses `sshd` (documented in Deviations from Plan). | `fe91c49fd8..b69516906c` | None required (0 BLOCKER, 0 ISSUE) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/privilege/drop_linux.go` | Yes | `-rw-r--r--@ 1 thomas staff 10692 6 Dec 21:36 drop_linux.go` |
| `internal/core/privilege/drop_caps.go` | Yes | `-rw-r--r--@ 1 thomas staff 10916 6 Dec 21:26 drop_caps.go` |
| `internal/core/privilege/drop_caps_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 15599 6 Dec 21:31 drop_caps_test.go` |
| `internal/core/privilege/drop_integration_linux_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 23969 6 Dec 21:35 drop_integration_linux_test.go` |
| `test/plugin/privilege-drop-keeps-capabilities.ci` | Yes | `-rw-r--r--@ 1 thomas staff 5152 6 Dec 22:23 test/plugin/privilege-drop-keeps-capabilities.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Linux `Drop` keeps `DaemonCapabilities & CapPrm & (CapBnd \| CapInh)` across all OS threads and ambient sets, and real `ze start` passes | `internal/core/privilege/drop_linux.go` (`Drop`, `applyRetainedCapabilities`, `allThreadsPrctl`, `allThreadsCapset`) + `drop_caps.go` (`retainedDaemonCapabilityMask`, `capabilityMaskWords`); QEMU `7.3.0-ze` `TestDropKeepsDaemonCapabilitiesAllThreads` PASS, `TestDropKeepsRestrictedDaemonCapabilitySubset` PASS, `privilege-drop-keeps-capabilities.ci` `1/1 PASS` (`caps=0000008000003400`, `threads=13`) |
| AC-2 | Pre-`setuid` refusal under locking securebits and post-drop mismatch return `*opererr.Error` with `CapabilityRemedy` and fail `ze start` | `internal/core/privilege/drop_caps.go` (`checkDropSecurebits`, `verifyDroppedCapabilities`), `drop_linux.go` (`Drop`, `switchCredentials`, `verifyDroppedIDs`), `cmd/ze/hub/main.go:1479` (`dropPrivileges`); QEMU `7.3.0-ze` `TestDropRefusesUnkeepableCapabilities` (`no-ambient-raise`, `keep-caps-locked`) PASS (stays `uid=0`); host unit tests `TestCheckDropSecurebitsRefusal` and `TestVerifyDroppedCapabilities` PASS (`-race`) |
| AC-3 | Non-root no-op, non-Linux Unix build, and updated docs preserved | `internal/core/privilege/drop_linux.go:42` (`os.Getuid() != 0`), `drop_unix.go:5` (`//go:build darwin \|\| freebsd \|\| openbsd \|\| netbsd`), `drop.go` doc comment, `docs/architecture/system-architecture.md:755-867`; host `TestDropNotRoot` PASS (`-race`), `vet` PASS, `lint` PASS, `./le doc check all` 0 issues in touched docs |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze start` as root with `ze.user` -> `cmd/ze/hub/main.go:1479` (`dropPrivileges`) -> `internal/core/privilege/drop_linux.go:41` (`Drop`) | `test/plugin/privilege-drop-keeps-capabilities.ci` | Yes: read lines 1-149; boots `ze start running.conf` with `environment { daemon { user "sshd"; pid "daemon.pid"; } }`, verifies `/proc/<pid>/status` and every `/proc/<pid>/task/*/status` thread matches `sshd` UID/GID and `0000008000003400` in `CapInh`/`CapPrm`/`CapEff`/`CapAmb`, and queries `ze cli -c "show doctor | json"` rejecting `doctor-daemon-capability-missing`; `1/1 PASS` on QEMU `7.3.0-ze` (`0b3a0dad85`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestDropKeepsDaemonCapabilitiesAllThreads` on QEMU `7.3.0-ze` (`0b5af21683`) spawned a permanently `runtime.LockOSThread()` worker before `Drop`, verified every `/proc/self/task/*/status` thread held `0x0000008000003400`, and installed/deleted an XFRM state from that non-main thread |
| A-2 | confirmed | Verified in `cmd/ze/ze_core_start.go`, `cmd/ze/hub/main.go`, and `internal/component/config/storage/tree.go` (`secureNode`); tracked separately in `plan/journal/container-build-leaves-root-owned-scratch.md` and `plan/release/fixes/spec-ze-user-store-ownership-and-drop-order.md` per Choice C-1(a) |
| A-3 | confirmed | `TestDaemonCapabilityMaskWords` (`drop_caps_test.go:24`) verifies bit 39 (`CAP_BPF`) maps to `data[1]` bit 7 (`0x00000080`), and QEMU `7.3.0-ze` `TestDropKeepsDaemonCapabilitiesAllThreads` + `privilege-drop-keeps-capabilities.ci` verified `CapEff = 0000008000003400` live |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture design (`docs/architecture/system-architecture.md`: "Privilege Dropping (ExaBGP Pattern)", "Capabilities without root", `## Facts`) | Anchors `drop_linux.go -- Drop, applyRetainedCapabilities`, `drop_caps.go -- parseStatusCapabilities, retainedDaemonCapabilityMask, checkDropSecurebits, verifyDroppedCapabilities`, `drop_unix.go -- Drop`, `check_linux.go -- CheckPrivileges, effectiveCapabilities` read against source (`0b5af21683`); `./le doc check all` reported 0 issues for `docs/architecture/system-architecture.md` | Yes |
| Package documentation (`internal/core/privilege/drop.go`) | Package doc and `// Detail:` lines 1-12 verified against `cmd/ze/hub/main.go:1479` and `drop_linux.go:41` | Yes |
| Config syntax / CLI / API / SDK / Wire / RFC / Feature list / Comparison / Doctor | No YANG leaf, CLI command, API/RPC, plugin SDK, wire format, RFC requirement, feature level, or doctor code changed; `git grep -n -E 'source:.*(internal/core/privilege/\|internal/le/test/qemu/alltests\.go)' -- docs/ ai/` confirmed all other anchors (`environment.md`, `structural-forwarding.md`, `qemu-integration.md`, `functional-tests.md`, `plugins.md`, `traffic-usage.md`) remain valid | Yes |
