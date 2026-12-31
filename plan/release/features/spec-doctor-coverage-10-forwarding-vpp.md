# Spec: doctor-coverage-10-forwarding-vpp

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P2 |
| Subsystem | vpp |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so ze doctor reports its problems as it does for the kernel |
| RFC gaps | - |
| Depends | **Landed prerequisites (on `HEAD` `c4ed95ce6d`):** `spec-doctor-coverage-1-audit-and-gate` (commits `ce58dddf53`, `fc96556110`, plus `149497ce12` Stage 1 plugin `DoctorChecks` / `OnDoctorCheck`), `spec-doctor-coverage-12-plugin-infra` (closed in `2aad3e85eb`; landed `CodeDoctorPluginStopped` in `internal/core/diagnostic/codes_plugin_infra.go` and `internal/component/plugin/issuequeue`), and `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`, `458c4b9cd1`). **Active first-release coordination:** `plan/release/fixes/spec-vpp-failure-lifecycle.md` (in-progress; D-10 `vpp-recovery` / `doctor-vpp-recovery` is already landed in `internal/component/vpp/doctor_recovery.go`). **Historical provenance only (decoupled from post-release per Thomas decision C-1, 2026-12-31):** `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` |
| Phase | P8 + P9 + P10 (complete; closing) |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Doctor reports every problem class of the VPP data plane with its cause and
the command or config statement that clears it, on every surface through
`show doctor`, and every Warn and Error line, report-bus raise, doctor finding,
and health row across the five VPP packages names or maps to a doctor code a
registered check declares, so `./le arch doctor-coverage report` counts **0
uncovered** sites across `internal/component/vpp`, `internal/plugins/iface/vpp`,
`internal/plugins/fib/vpp`, `internal/plugins/firewall/vpp`, and
`internal/plugins/traffic/vpp`, and both VPP health rows (`vpp-stats` and
`vpp`) are explicitly mapped to their runtime doctor checks.

Reconciliation and decisions (2026-12-31): After VPP moved into the first
release (`3c5ba4d6da`), the 2026-11-11/2026-11-28 skeleton was reconciled
against `HEAD`, decoupled from post-release
`plan/post-release/features/spec-doctor-coverage-10-forwarding.md`, and
finalized around Thomas's approved Decisions C-1 through C-7 (`8ec693dcec`).
Everything below specifies the exact checks, codes, fixes, health-row
mappings, tests, and doc updates ready for implementation once
`internal/component/vpp` is clear of `plan/release/fixes/spec-vpp-failure-lifecycle.md`.

Constraints:

- A check that reports left-behind VPP state counts only what Ze tagged
  (`ze/` on NAT44 mappings and traffic policers, `0x5a655443` session tag on
  traffic classify tables, `ze-fib-vpp` on FIB entries); an untagged object is
  never counted.
- A `runtime` check over state inside a plugin that can run forked uses Stage 1
  `sdk.Registration.DoctorChecks` and `OnDoctorCheck` (never a
  `registry.DoctorCheckDef` in the runtime phase; commit `149497ce12`). `fib-vpp`
  declares `RunsInProcessOnly` (`internal/plugins/fib/vpp/register.go`) yet
  already answers all eight existing runtime checks through Stage 1
  `DoctorChecks` / `OnDoctorCheck` (`routeFailuresCheckDecl`, `srv6CheckDecl`,
  `staleRoutesCheckDecl`, etc.).
- Every finding states its plain-word cause in `Message`, sets only the command
  or config leaf in `Fix` (dropping inline fix instructions from `Message`),
  declares its emitted codes in `Codes` and `diagnostic.Register`, and is covered
  by a unit test that fails when detection or `Fix` is removed.
- Health rows (`internal/le/arch/doctorcoverage/doctorcoverage.go`):
  `StatusHealthRow` is neither counted as `uncovered` (`Covered()` and
  `refused()` both return false) nor refused by `check`; instead `report` prints
  each registered health row for manual mapping (`vpp-stats` -> `vpp-runtime-stats`,
  `vpp` -> `vpp-api-socket` + `vpp-recovery`), while `uncovered` reaches 0.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries, compile tags (`ze_vpp`), process-local report bus, and Stage 1 plugin `DoctorChecks` / `OnDoctorCheck`
  -> Constraint: always-on code (`internal/component/doctor`, `internal/plugins/iface/dhcp`) cannot import `ze_vpp`-gated VPP packages directly (`./le arch tier check`); `fib-vpp` answers runtime checks via `sdk.Registration.DoctorChecks` and `OnDoctorCheck`.
- [ ] `internal/component/vpp/README.md` and `docs/architecture/vpp-host-tuning.md` - VPP component ownership, Linux sysfs host checks, `ze_vpp` build tag, and resource-warning policy
  -> Decision: host readiness checks (`doctor_cpu_linux.go`, `doctor_dpdk_linux.go`, `doctor_linux.go`) warn or error with explicit `Fix` strings and never refuse VPP startup over host resource estimates.
  -> Constraint: Linux-only sysfs/PCI/hugepage checks remain in `_linux.go` files and share existing overridable root env vars.
- [ ] `docs/architecture/doctor-and-health-checks.md` - doctor phases (`pre-config`, `post-config`, `runtime`), `Diagnostic.Fix`, health row semantics, and Stage 1 runtime check rules
  -> Constraint: one problem fact takes one doctor code; reuse landed `doctor-vpp-recovery` (C-4), `doctor-vpp-stats` (C-5), `doctor-fib-vpp-route-failed` (C-2), and `CodeDoctorPluginStopped` (C-7).
- [ ] `internal/plugins/iface/README.md`, `docs/architecture/iface/README.md`, `internal/plugins/fib/README.md`, `docs/architecture/fib/README.md`, and `docs/architecture/fib/fib-vpp-route-ownership.md` - `iface/vpp` and `fib/vpp` ownership boundaries and existing Stage 1 checks
  -> Constraint: `fib-vpp` reads VPP state only through `fib-vpp` Stage 1 `OnDoctorCheck` handlers and leaves VPP unreachable diagnostics to `vpp-api-socket` (`doctor-vpp-unreachable`).
- [ ] `internal/plugins/firewall/README.md`, `docs/architecture/firewall/README.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `internal/plugins/traffic/README.md`, `docs/architecture/traffic/README.md`, and `docs/architecture/traffic/fw-7-traffic-vpp.md` - VPP NAT44 `ze/` tags, traffic `ze/<iface>/<class>` policers, and `0x5a655443` classify tags
  -> Constraint: orphan checks for NAT44 (AC-11) and traffic policers/classify tables (AC-12) must ignore untagged VPP objects and report retained delete failures rather than live VPP unreachable errors.
- [ ] `docs/research/vpp-deployment-reference.md`, `docs/guide/vpp.md`, and `plan/release/fixes/spec-vpp-failure-lifecycle.md` - VPP recovery lifecycle (D-10), `doctor-vpp-recovery`, stats polling, and operator troubleshooting commands
  -> Constraint: coordinate `internal/component/vpp` edits with active `spec-vpp-failure-lifecycle.md`, keep `doctor-vpp-recovery` single-coded, and update `docs/guide/vpp.md` alongside code changes.

**Key insights:**
- All seven design choices (`C-1`..`C-7`) were settled by Thomas on 2026-12-31 (`8ec693dcec`): decoupled from post-release `10-forwarding` (C-1), `doctor-fib-vpp-route-failed` kept with `firstFailed` age added (C-2), AC-3 `doctor-vpp-restart-required` retired (C-3), `ops.runOnce` and stopped-VPP gaps folded into D-10 `doctor-vpp-recovery` / `doctor-vpp-process` (C-4), `statsUp == 0` folded into `doctor-vpp-stats` (C-5), AC-2 narrowed to runtime VPP `ip6_dad` inactive/failed plus `dhcp_v6_attach_linux.go` wording cleanup (C-6), and `"plugin failed"` lines tagged with `CodeDoctorPluginStopped` (C-7).
- Live `./le arch doctor-coverage report` shows 27 uncovered sites across the five VPP packages (12 missing-`Fix` findings and 15 uncoded log lines) plus 2 health rows (`vpp-stats`, `vpp`); `firewall/vpp` and `traffic/vpp` already have 0 uncovered sites.

## Current Behavior (MANDATORY)

### Live Doctor-Coverage Census (`HEAD` `c4ed95ce6d`, 2026-12-31)

Running `./le arch doctor-coverage report` on `HEAD` counts across the repo:
`4483 problem site(s): 3125 covered, 1343 uncovered, 15 health row(s) to map;
863 doctor finding(s), 776 with a Fix; 1019 doctor code(s) declared`. Across
the five VPP packages, **27 uncovered sites** remain (**12 missing-`Fix`
findings** + **15 uncoded log lines**) and **2 health rows**:

| Package | Uncovered | Missing-`Fix` Findings (12) | Uncoded Log Lines (15) | Health Rows (2) |
|---------|-----------|-----------------------------|------------------------|-----------------|
| `internal/component/vpp` | 15 | 10 (`doctor_cpu_linux.go`: 4 under `doctor-vpp-cpu-isolation`; `doctor_dpdk_linux.go`: 2 under `doctor-vpp-dpdk`; `doctor_linux.go`: 4 under `doctor-vpp-hugepages`) | 5 (`register.go`: `"vpp plugin failed"`; `trace_linux.go`: `"vpp cli: close failed"`; `vpp.go`: `"vpp: dpdk unbind failed"`, `"vpp: process exited unexpectedly"`, `"vpp: emit event failed"`) | 1 (`vpp-stats` in `runtime_stats_doctor.go`) |
| `internal/plugins/iface/vpp` | 2 | 2 (`doctor_api.go`: 2 under `doctor-vpp-unreachable`, socket unreachable and socket close) | 0 | 1 (`vpp` in `health.go`) |
| `internal/plugins/fib/vpp` | 10 | 0 | 10 (`fibvpp.go`: 8 covering unspecified action, empty prefix, MPLS change with no MPLS backend, flush fallback failed, flush del failed, flush MPLS del failed, flush SRv6 del failed, no event bus configured; `register.go`: 1 `"fib-vpp plugin failed"`; `srv6.go`: 1 `"fib-vpp: SRv6 change but no SRv6 backend configured"`) | 0 |
| `internal/plugins/firewall/vpp` | 0 | 0 | 0 | 0 |
| `internal/plugins/traffic/vpp` | 0 | 0 | 0 | 0 |

**Source files read:**
- [ ] `internal/component/vpp/doctor_recovery.go` - registers `vpp-recovery`, `vpp-start-method`, and `vpp-port-absent`; `vppRecoveryDoctorCheck()` / `formatRecoveryDoctorDiagnostic` return nil when `currentRecoveryDoctor.state == 0` even if `interface backend vpp` is configured and VPP never started
- [ ] `internal/component/vpp/doctor_dpdk_linux.go` - registers `vpp-dpdk`; emits 2 missing-`Fix` findings (`VFIO kernel module not loaded`, `PCI device not found`) and does not inspect configured NICs still bound to `vfio-pci` while VPP is stopped
- [ ] `internal/component/vpp/doctor_cpu_linux.go` - emits 4 missing-`Fix` findings (`doctor-vpp-cpu-isolation`), embedding `add isolcpus=...` inline inside the shared-core `Message`
- [ ] `internal/component/vpp/doctor_linux.go` - emits 4 missing-`Fix` findings (`doctor-vpp-hugepages`), embedding `reserve them via image.hugepages` inline inside `Message`
- [ ] `internal/component/vpp/runtime_stats_doctor.go` and `internal/component/vpp/telemetry.go` - `vpp-runtime-stats` reads `report.Warnings()` and `HealthProbeDegraded` (`health.Register("vpp-stats", ...)`), while `statsPoller` updates `statsUp` Prometheus gauge without feeding a retained runtime state check
- [ ] `internal/component/vpp/startup_lifecycle.go`, `internal/component/vpp/register.go`, `internal/component/vpp/vpp.go`, `internal/component/vpp/trace_linux.go` - `vppLifecycle.Install` applies `vpp { }` commits live; `register.go`, `trace_linux.go`, and `vpp.go` hold the 5 uncoded log lines in `internal/component/vpp`
- [ ] `internal/plugins/iface/vpp/doctor_api.go`, `internal/plugins/iface/vpp/health.go`, `internal/plugins/iface/vpp/dad.go`, `internal/plugins/iface/vpp/query.go`, `internal/plugins/iface/vpp/ifacevpp.go` - `doctor_api.go` omits `Fix` on 2 `doctor-vpp-unreachable` findings; `health.go` registers `"vpp"` health row; `dadTracker` sets `DADReported = dadActive`; `readNames` logs once under `CodeDoctorIfaceStateUnread` and clears `b.namesErr = nil`
- [ ] `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` - `checkDAD` and `dadUnreported` emit `CodeDoctorIfaceStateUnread` with outdated wording advising kernel backend because VPP never reports DAD
- [ ] `internal/plugins/fib/vpp/register_doctor.go`, `internal/plugins/fib/vpp/doctor_reply_timeout.go`, `internal/plugins/fib/vpp/route_failure.go`, `internal/plugins/fib/vpp/doctor_srv6.go`, `internal/plugins/fib/vpp/doctor_route.go`, `internal/plugins/fib/vpp/register.go`, `internal/plugins/fib/vpp/fibvpp.go`, `internal/plugins/fib/vpp/srv6.go` - 8 Stage 1 runtime checks already registered (`fib-vpp-route-failures`, `fib-vpp-srv6`, `fib-vpp-stale-routes`, `fib-vpp-label-entries`, etc.); `routeFailure` lacks `firstFailed` timestamp; `answerDoctorCheck` receives `unreachable` but non-`errFibSource` causes have no check; 10 uncoded Warn/Error lines remain
- [ ] `internal/plugins/firewall/vpp/nat_read_linux.go` and `internal/plugins/firewall/vpp/nat_events_linux.go` - NAT44 dump and `ze/` ownership tags exist with 0 uncoded lines, but no runtime check reports surviving `ze/` NAT44 mappings after failed orphan delete
- [ ] `internal/plugins/traffic/vpp/backend_linux.go` and `internal/plugins/traffic/vpp/register_startup.go` - `cleanupStartupOrphans`, `dumpPolicers`, `steerTables`, and `leftClassifySlots` exist with 0 uncoded lines, but no runtime check reports surviving Ze-owned policers or classify tables
- [ ] `internal/core/diagnostic/codes_plugin_infra.go` and `internal/le/arch/doctorcoverage/doctorcoverage.go` - `CodeDoctorPluginStopped` registered metadata and `StatusHealthRow` handling

**Behavior to preserve:**
- Existing eight `fib-vpp` Stage 1 runtime checks (`fib-vpp-label-entries`, `fib-vpp-stale-routes`, `fib-vpp-route-failures`, `fib-vpp-refused-routes`, `fib-vpp-srv6`, `fib-vpp-table-id`, `fib-vpp-source-priority`, `fib-vpp-linux-routes`) and their existing codes/fixtures keep working unchanged.
- Existing VPP D-10 lifecycle behavior (`vpp-recovery`, `vpp-start-method`, `vpp-port-absent`), host resource checks (`vpp-dpdk`, `vpp-cpu-isolation`, `vpp-hugepages`) never refusing VPP startup, `vpp` health row degraded/healthy transitions, and untagged VPP object preservation (`ze/` only) stay intact.
- Normal `DADReported == true` operation from `spec-dhcpv6-dad-on-vpp` produces zero false-positive DAD warnings on `backend vpp`.

**Behavior to change:**
- Add missing runtime/local checks for AC-6 (`doctor-vpp-dpdk-left-bound`), AC-7 (`doctor-iface-vpp-name-map-empty`), AC-8 (`doctor-fib-vpp-no-writer`), AC-11 (`doctor-firewall-vpp-orphan-nat`), and AC-12 (`doctor-traffic-vpp-orphan`), plus Decision C-2 (`firstFailed` age in `routeFailure`), Decision C-4 (`ops.runOnce` exit and unstarted `vpp` under `backend vpp` in `vpp-recovery`), Decision C-5 (`statsUp == 0` / disabled telemetry in `vpp-runtime-stats`), and Decision C-6 (runtime VPP `ip6_dad` inactive/failed check + `dhcp_v6_attach_linux.go` wording update).
- Add explicit `Fix` strings to the 12 missing-`Fix` doctor findings (separating inline fix text cleanly out of `Message`), add declared doctor codes (including `CodeDoctorPluginStopped` per C-7) to all 15 uncoded log lines, and document the `vpp-stats` and `vpp` health-row mappings.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Component doctor registration & metadata | `internal/component/vpp/register_doctor_codes.go` (`init`, `doctorDiagnosticCodes`, `diagnostic.RegisterDoctorCheck`) | Registers `local`/`post-config`/`runtime` checks and `CodeMeta` entries in core `diagnostic` registry | Extends: add metadata for new codes (`doctor-vpp-dpdk-left-bound`, etc.) and wire new/updated checks |
| Stage 1 plugin `DoctorChecks` / `OnDoctorCheck` | `internal/plugins/fib/vpp/register_doctor.go`, `register.go` (`DoctorChecks`, `answerDoctorCheck`, `rpc.DoctorCheckDecl`) | Runs 8 `runtime` checks in `fib-vpp` so `show doctor` reaches live plugin state without cross-process report-bus assumptions | Extends: add `fib-vpp-no-writer` (`doctor-fib-vpp-no-writer`) alongside `fib-vpp-route-failures` and `fib-vpp-srv6` |
| D-10 VPP lifecycle recovery diagnostics | `internal/component/vpp/doctor_recovery.go` (`vpp-recovery`, `doctor-vpp-recovery`, `vpp-start-method`, `vpp-port-absent`) | Reports VPP start failures, crash-loop restarts, recovery loss, start-method prerequisites, and absent ports | Extends (Decision C-4): update recovery state on `ops.runOnce` exits and report `backend vpp` when `vpp` never started |
| Live VPP config transaction | `internal/component/vpp/startup_lifecycle.go` (`vppLifecycle.Install`, `newVPPConfigTx`, `replace`, `adopt`) | Applies `vpp { }` commits live via in-place stats reload or managed restart with rollback | Replaces AC-3 intent (Decision C-3): retires `doctor-vpp-restart-required` |
| VPP runtime stats doctor & health row | `internal/component/vpp/runtime_stats_doctor.go`, `telemetry.go` (`vpp-runtime-stats`, `codeDoctorVPPStats`, `vpp-stats`, `statsUp`) | Reports `vpp-stats` report-bus warnings and degraded health probe; `telemetry.go` updates `statsUp` Prometheus gauge | Extends (Decision C-5): retain telemetry poll/disabled state for `vpp-runtime-stats` under `doctor-vpp-stats` and map `vpp-stats` |
| `fib-vpp` route failure tracker & check | `internal/plugins/fib/vpp/route_failure.go`, `doctor_reply_timeout.go` (`routeFailure`, `fib-vpp-route-failures`, `doctor-fib-vpp-route-failed`) | Tracks per-`(prefix, table)` route/MPLS failures, clears on success, reports via Stage 1 `OnDoctorCheck` | Extends (Decision C-2): keeps `doctor-fib-vpp-route-failed` and adds `firstFailed` age field on `routeFailure` |
| `fib-vpp` SRv6 runtime check | `internal/plugins/fib/vpp/doctor_srv6.go` (`fib-vpp-srv6`, `doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-*`) | Reports `srv6RestoreErr` ownership restore failure and steering/locator/store refusals and former-table/locator warnings | Does not apply for new check (AC-9 and AC-10 already met); only `srv6.go` uncoded log line takes `doctor-fib-vpp-srv6-refused` |
| VPP IPv6 DAD tracker | `internal/plugins/iface/vpp/dad.go`, `query.go` (`dadTracker`, `(*monitor).startDAD()`, `info.DADReported`) | Monitors VPP v26.06 `ip6_dad` notifications and sets `DADReported = dadActive` | Extends (Decision C-6): runtime check reads retained `dadTracker`/setup failure state to warn only when `ip6_dad` is down |
| `iface/vpp` backend name map & API check | `internal/plugins/iface/vpp/ifacevpp.go`, `doctor_api.go`, `health.go` (`readNames`, `vpp-api-socket`, `vpp`) | `doctor_api.go` probes VPP socket (`doctor-vpp-unreachable`); `readNames` discards `b.namesErr = nil` | Extends: retain `readNames` failure/empty state for `iface-vpp-name-map` check, add `Fix` to `doctor_api.go`, map `vpp` health row |
| VPP NAT44 dump & `ze/` tags | `internal/plugins/firewall/vpp/nat_read_linux.go`, `nat_events_linux.go` (`nat44StaticMappingDump`, `natTagPrefix`) | Reads VPP NAT44 static mappings tagged `ze/` and handles orphan cleanup | Extends: add AC-11 runtime check reporting surviving `ze/` NAT44 static mappings when orphan cleanup fails |
| VPP traffic orphan sweep | `internal/plugins/traffic/vpp/backend_linux.go` (`cleanupStartupOrphans`, `dumpPolicers`, `steerTables`, `leftClassifySlots`) | Sweeps Ze-owned VPP policers and `0x5a655443`-tagged classify tables | Extends: add AC-12 runtime check reporting surviving Ze-owned policers or classify tables after reconcile |
| Cross-cutting plugin-stopped code | `internal/core/diagnostic/codes_plugin_infra.go` (`CodeDoctorPluginStopped`) | Registered metadata for `doctor-plugin-stopped` across all plugins | Reused (Decision C-7): target code for `vpp plugin failed` and `fib-vpp plugin failed` error log lines |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | System door covering all subsystems | "The report bus is process-local." | agrees | `fib-vpp` runtime checks use Stage 1 `DoctorChecks` / `OnDoctorCheck` and never read report-bus warnings across processes |
| `ai/doors/system.md` | The core knows nothing, and everything registers | System door covering `ze_vpp` boundary | "Always-on code MUST NOT import a gated package." | agrees | Always-on `iface/dhcp` only rewords its local Warn and never imports `ze_vpp`-gated `iface/vpp` |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | Primary doctor architecture design page | "A plugin's runtime check reads state that lives in the plugin's own process, so its one route is the doctor callback" | agrees | New runtime checks in `fib-vpp` / plugin backends register in Stage 1 `DoctorChecks` and answer via `OnDoctorCheck` |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | Doctor | Primary `fib-vpp` design page | "The runtime check `fib-vpp-stale-routes`, answered by the running `fib-vpp`," | agrees | `fib-vpp-no-writer` and `fib-vpp-route-failures` preserve Stage 1 runtime check ownership and process-appropriate `Fix` strings without touching VPP unreachable |
| `docs/architecture/firewall/fw-6-firewall-vpp.md` | What VPP programs, everything else rejected at commit | Primary `firewall/vpp` design page | "Two things beyond the ACL plugin are accepted:" | agrees | `doctor-firewall-vpp-orphan-nat` inspects only Ze-tagged `ze/` NAT44 mappings and preserves ACL/NAT lowering rules |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | A Ze restart against a running VPP | Primary `traffic/vpp` design page | "Foreign names are not deleted. An unbind or delete failure aborts startup" | agrees | `doctor-traffic-vpp-orphan` inspects only Ze-owned `ze/` policers and `0x5a655443` classify tables |
| `standards/rfc/short/rfc9915.md` | Compliance Checklist | Derived governing standard (`iface/dhcp`) | "[RFC9915-18.2.10.1-1] [MUST] The client MUST perform duplicate address detection as per Section 5.4 of [RFC4862]" | agrees | AC-2 surfaces inactive VPP `ip6_dad` monitoring at runtime and removes stale text implying VPP cannot report DAD |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | Derived (docs/architecture/vpp-host-tuning.md, decision of 2026-11-23) | "When Ze does not believe the host has enough resources for VPP to remain stable," | agrees | Host CPU/hugepage checks warn with explicit Fix and never refuse VPP startup |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "Ze knows how to manage and restart an external VPP: through a systemd unit, or" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "One timer: the alive test and the loss declaration use the same time, and a" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "As soon as a loss is declared, Ze makes sure the process is terminal (kill" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "Two limits. The alive test and the loss declaration use the same time: a probe" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "Form (1) adopts on the presence of data" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "After a withdrawal Ze keeps retrying recovery with a growing backoff. When VPP recovers, the" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-23) | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "Ze's own VPP started outside `ze-vpp@<release>.service` (proven via `/run/ze-vpp/start-record`) is" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "Ze's own VPP build is always shipped with Ze: on the appliance the image build" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-28) | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-28) | "Every Ze patch is ported to VPP version 26, and that one version is used" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-28) | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out. In Thomas's words" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-28) | "means this: nFPM stays the tool that assembles the package, the package follows Debian Policy," | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-11-28) | "VPP is post-release. The first release ships the Linux kernel data plane and carries no" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "Ze starts VPP only in a way that it controls: it spawns the process itself," | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "Without Ze's own VPP, Ze refuses to run the VPP backend. In Thomas's words (voice-transcribed):" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "A DEB, an RPM and every other package carry the same single `ze` program, with" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "Ze does not work with a VPP that is not its own: it reports it" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "The time between two tries to start VPP doubles, up to a maximum that is" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-24) | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-28) | "Ze detects how to start VPP, and no configuration setting chooses it. The systemd unit" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-28) | "When a new Ze finds the VPP that an older Ze release started, and its" | agrees | Extends D-10 doctor-vpp-recovery (C-4) without admitting non-Ze VPP or changing recovery timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | Derived (docs/research/vpp-deployment-reference.md, decision of 2026-12-31) | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | Spec changes only doctor diagnostics/logs and keeps VPP opt-out and missing-bundle messages intact |
| `docs/architecture/vpp-direct-start.md` | Design decisions | Derived (docs/architecture/vpp-direct-start.md, decision of 2026-12-31) | "Ze starts VPP directly from the bytes in the ze binary." | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with direct memory execution of VPP |
| `docs/architecture/vpp-direct-start.md` | Design decisions | Derived (docs/architecture/vpp-direct-start.md, decision of 2026-12-31) | "A preloaded wrapper answers the file calls of a program that starts from memory," | agrees | Spec changes only doctor diagnostics/logs and introduces no VPP patch or non-generic wrapper coupling |
| `docs/architecture/vpp-direct-start.md` | Design decisions | Derived (docs/architecture/vpp-direct-start.md, decision of 2026-12-31) | "A build of Ze without VPP needs no C compiler, and `zig cc` is the one C compiler for what VPP support needs." | agrees | Spec keeps `!ze_vpp` builds pure Go and C-compiler-free without adding any CGO dependency |
| `docs/architecture/vpp-direct-start.md` | Design decisions | Derived (docs/architecture/vpp-direct-start.md, decision of 2026-12-31) | "One program is on the disk, `ze`. Two services may run it." | agrees | Spec changes only doctor diagnostics/logs and keeps `ze` as the single on-disk binary |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived (docs/architecture/api/process-protocol.md, decision of 2026-11-23) | "Every engine operation names the message it carries or `none` with a reason, and a" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived (docs/architecture/api/process-protocol.md, decision of 2026-11-25) | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived (docs/architecture/api/process-protocol.md, decision of 2026-11-28) | "At boot, a plugin that only an optional dependency edge loads (one the config does" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | Derived (docs/architecture/api/process-protocol.md, decision of 2026-12-06) | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal," | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Derived (docs/architecture/plugin/plugin-system.md, decision of 2026-12-01) | "With no daemon running, a command that parses a config starts each declared external program" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Derived (docs/architecture/plugin/plugin-system.md, decision of 2026-12-25) | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`," | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-08-21) | "The pipe wins: a command path names the subject and stops; scope, presentation and format" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-11-30) | "A pipe operation works on the answer of the command before it. It may narrow" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-01) | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-06) | "output, a record holding scalar keys beside a nested list renders its scalar key-value block" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-08) | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-06) | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-08) | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-07) | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-07) | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-07) | "fits the terminal horizontally. Ze uses horizontal columns when they fit and switches to transposed" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-08) | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze. Every operational answer" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-11-24) | "`peer` vs `address` field names across all five `show bgp` peer-row commands: Carry both fields" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-17) | "Uniform route payload shape and pipe lookup: every BGP route row," | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-09) | "keys declares one default selector: one of its" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-09) | "When the one word typed after a command names a view that command registers (one" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-09) | "A word left over after a command's declared grammar, and after the view-word or default-selector" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-10) | "Every command declares, for each of its" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-10) | "On `show bgp` and `show bgp rib`, whose" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-13) | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-10) | "A command may not register a view (a pipe operation or a pipe alias of" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-11) | "A configured object whose name is the word of a child command, below a command" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-12) | "The one word typed after `show bgp rib` is an IP form and only an" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-12) | "is pre-processing: it narrows the command's own data, in the daemon or the plugin, before" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-14) | "The BGP peers are their own subject, `show bgp peer`, singular as every command is:" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-14) | "`show bgp peer` answers the peer rows themselves, a list, not the overview record, so" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-14) | "summary` answers the BGP summary as the summary command of the other NOSes does (`show" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-14) | "table`, the state cell of each peer of `show bgp" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-15) | "names the configured peer in `name`, not `peer`, as the peer rows do under the" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-17) | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase," | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-19) | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-19) | "Thomas said (voice-transcribed) “we also want to be able to filter per the destination ip" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-19) | "selects peers in remote AS 65001." | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-19) | "On `show bgp peer`, `name` selects a configured name only. A remote address, list or" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/api/commands.md` | Design decisions | Derived (docs/architecture/api/commands.md, decision of 2026-12-21) | "A named commit holds announcements through its own action," | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | Derived (docs/architecture/l2tp/bng-5-pppoe.md, decision of 2026-11-23) | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | Derived (docs/architecture/l2tp/bng-5-pppoe.md, decision of 2026-11-23) | "When Ze adopts the VPP, retained owners are read back by exact identity over the" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | Derived (docs/architecture/l2tp/bng-5-pppoe.md, decision of 2026-11-23) | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | Derived (docs/architecture/l2tp/bng-5-pppoe.md, decision of 2026-11-23) | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | Derived (docs/architecture/l2tp/bng-5-pppoe.md, decision of 2026-12-30) | "E-1 (unknown-outcome PPPoE session creation during a Form 1 reconnect): on a same-process reconnect" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | Derived (docs/architecture/l2tp/bng-5-pppoe.md, decision of 2026-12-30) | "C-1 (configured subscriber rate for PPPoE on VPP and kernel): PPPoE configures default subscriber rates" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "A commit fails when it configures a feature that programs only the Linux kernel, or" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "A configuration that holds such a mismatch is refused at daemon start as well as" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`," | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-04) | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-04) | "{ statement <name> { rule <name> { set { next-hop <ip>; } } }" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-23) | "Every automatic filter-chain member Ze inserts" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-26) | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-26) | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-29) | "The two rows of 2026-11-26 above hold for the additional services only. The essential services," | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-30) | "Each plugin registers its own implied entry in `plugin { mandatory { } }`. The" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-30) | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-14) | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-30) | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-18) | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-01) | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-01) | "An accepted configuration commit retries every BGP neighbour whose effective definition requires" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-04) | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds," | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-11-28) | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-09) | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-11) | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-22) | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-23) | "Ze never starts with a policy route (`policy route`) left out because its configuration was" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-24) | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path: a service" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/core-design.md` | Design decisions | Derived (docs/architecture/core-design.md, decision of 2026-12-27) | "By default a long-lived stale route is to be withheld from every BGP neighbor that" | agrees | Preserves vpp/kernel selector discipline, startup continuity, and existing CLI/plugin behavior |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | Derived (docs/architecture/diagnostics/production-diagnostics.md, decision of 2026-12-31) | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Uses existing show doctor and Stage 1 runtime checks without adding separate drift or env knobs |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | Derived (docs/architecture/diagnostics/production-diagnostics.md, decision of 2026-12-31) | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS) drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Uses existing show doctor and Stage 1 runtime checks without adding separate drift or env knobs |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | Derived (docs/architecture/diagnostics/production-diagnostics.md, decision of 2026-12-31) | "Dataplane drift checks use one subsystem name per dataplane owner (`fib-kernel`, `fib-vpp`, `ipsec`)," | agrees | Uses existing show doctor and Stage 1 runtime checks without adding separate drift or env knobs |
| `docs/architecture/testing/interop.md` | Design decisions | Derived (docs/architecture/testing/interop.md, decision of 2026-11-23) | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/testing/interop.md` | Design decisions | Derived (docs/architecture/testing/interop.md, decision of 2026-11-30) | "End the historical 4.2 api-flow comparison when the first route has been added back after" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/testing/interop.md` | Design decisions | Derived (docs/architecture/testing/interop.md, decision of 2026-11-30) | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/features/interfaces.md` | Design decisions | Derived (docs/features/interfaces.md, decision of 2026-11-22) | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/features/interfaces.md` | Design decisions | Derived (docs/features/interfaces.md, decision of 2026-11-22) | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else," | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/features/interfaces.md` | Design decisions | Derived (docs/features/interfaces.md, decision of 2026-12-06) | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived (docs/architecture/firewall/table-ownership-and-shutdown-flush.md, decision of 2026-12-12) | "Static policy groups hold values without per-entry expiry. This applies when policy groups replace" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived (docs/architecture/firewall/table-ownership-and-shutdown-flush.md, decision of 2026-12-13) | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived (docs/architecture/firewall/table-ownership-and-shutdown-flush.md, decision of 2026-12-13) | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived (docs/architecture/firewall/table-ownership-and-shutdown-flush.md, decision of 2026-12-14) | "The 2026-12-13 cross-table row above is narrowed under the Linux `nf_tables` limit: restrict each" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | Derived (docs/architecture/firewall/table-ownership-and-shutdown-flush.md, decision of 2026-12-14) | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads via" | agrees | Spec changes only doctor diagnostics/logs and introduces no conflict with this decision |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor [--json]` locally (`doctor.Answer` config phases, or querying the running daemon over IPC); `show doctor` on every daemon surface (`answerDaemonDoctor` via CLI, SSH, REST, gRPC, MCP, Web).

### Transformation Path
1. **Local checks** (`DoctorPhasePostConfig`, e.g., `vpp-dpdk`, `vpp-cpu-isolation`, `vpp-hugepages`): read committed config tree plus Linux sysfs/PCI/procfs state and return `diagnostic.Diagnostic` with cause in `Message` and remediation command or config leaf in `Fix`. `vpp-dpdk` additionally inspects sysfs driver bindings when VPP is stopped (`doctor-vpp-dpdk-left-bound`).
2. **In-daemon component & interface checks** (`DoctorPhaseRuntime` via `diagnostic.RegisterDoctorCheck`):
   - `internal/component/vpp` checks `vpp-recovery` (`doctor-vpp-recovery`, including `ops.runOnce` restarts and `backend vpp` with non-running `vpp`) and `vpp-runtime-stats` (`doctor-vpp-stats`, including `telemetry.go` `statsUp == 0` / disabled telemetry state).
   - `internal/plugins/iface/vpp` checks `iface-vpp-name-map` (`doctor-iface-vpp-name-map-empty`), `iface-vpp-dad` (`doctor-iface-vpp-dad-inactive`, AC-2), and `vpp-api-socket` (`doctor-vpp-unreachable`, with `Fix`).
3. **Plugin runtime checks** (`DoctorPhaseRuntime` via `sdk.Registration.DoctorChecks` + `OnDoctorCheck` answered by `answerDoctorCheck` / `collectDoctorChecksFrom`):
   - `fib-vpp` answers `fib-vpp-route-failures` (adding `firstFailed` age per C-2) and `fib-vpp-no-writer` (`doctor-fib-vpp-no-writer`, AC-8) directly from its live writer state and `unreachable` cause.
   - `firewall/vpp` answers `firewall-vpp-orphan-nat` (`doctor-firewall-vpp-orphan-nat`, AC-11) from retained failed-orphan-delete / `nat44StaticMappingDump` `ze/` state.
   - `traffic/vpp` answers `traffic-vpp-orphan` (`doctor-traffic-vpp-orphan`, AC-12) from retained `cleanupStartupOrphans` / `leftClassifySlots` / policer & classify state.
4. **Health row mapping**: `vpp-stats` (`internal/component/vpp/runtime_stats_doctor.go`) maps to `vpp-runtime-stats` (`doctor-vpp-stats`), and `vpp` (`internal/plugins/iface/vpp/health.go`) maps to `vpp-api-socket` (`doctor-vpp-unreachable`) plus `vpp-recovery` (`doctor-vpp-recovery`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `fib-vpp` / `firewall/vpp` / `traffic/vpp` to doctor | Stage 1 `sdk.Registration.DoctorChecks` -> `collectDoctorChecksFrom` -> `OnDoctorCheck` -> `PluginDiagnostic` | Yes (`answerDaemonDoctor`, `checks_plugin_registry.go`) |
| `vpp` / `iface/vpp` to doctor | `diagnostic.RegisterDoctorCheck` -> `doctor.RunRuntimeChecks` / `doctor.Answer` | Yes (`doctor.go`, `checks_plugin_registry.go`) |
| `iface/vpp` (`ze_vpp`) vs `iface/dhcp` (always-on) | Independent runtime check in `iface/vpp` for VPP `ip6_dad`; `iface/dhcp` updates only static `dadUnreported` message text with zero import of `iface/vpp` | Verified by build-tag tier rules (`!ze_vpp`) |
| Ze vs external VPP objects | `ze/` NAT44 tag, `ze/<iface>/<class>` policer prefix, `0x5a655443` classify tag, `ze-fib-vpp` FIB source | Verified by `nat_read_linux.go`, `backend_linux.go`, `ops_classify_linux.go` (`steerSessionTag` `0x5a655443`), `routesource.go` |

### Changed-Wire Census

**Search evidence:** Searched `DoctorCheckDecl`, `DoctorCheckDiagnostic`,
`diagnostic.Diagnostic`, `RegisterDoctorCheck`, `collectDoctorChecksFrom`, and
`OnDoctorCheck` across `internal/component/vpp`, `internal/plugins/iface/vpp`,
`internal/plugins/iface/dhcp`, `internal/plugins/fib/vpp`,
`internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp`,
`internal/component/doctor/`, and `internal/component/plugin/` (positive
control: matched `internal/plugins/fib/vpp/doctor_reply_timeout.go`
`routeFailuresCheckDecl`, `internal/component/vpp/runtime_stats_doctor.go`, and
`internal/component/doctor/cmd/show.go` `collectDoctorChecksFrom`). No wire
protocol, GoVPP binary API message, YANG schema, or JSON envelope changes:
every new check reuses the existing `diagnostic.Diagnostic` /
`rpc.DoctorCheckDiagnostic` shape over existing Stage 1 `OnDoctorCheck` and
in-tree `diagnostic.RegisterDoctorCheck` channels, and reads existing GoVPP
dumps (`nat44StaticMappingDump`, `dumpPolicers`, `steerTables`, `SwInterfaceDump`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `rpc.DoctorCheckDecl` / `rpc.DoctorCheckDiagnostic` (Stage 1 doctor RPC) | writer | `internal/plugins/fib/vpp/doctor_reply_timeout.go` (`routeFailuresCheckDecl`, `routeFailureDoctorFindings`) and planned `fib-vpp`, `firewall/vpp`, `traffic/vpp` handlers | Matched by grep across `internal/plugins/fib/vpp/`; emits existing `Code`, `Severity`, `Message`, `Fix` fields | Preserve wire unchanged; new runtime checks reuse exact `rpc.DoctorCheckDecl` / `rpc.DoctorCheckDiagnostic` types |
| `rpc.DoctorCheckDecl` / `rpc.DoctorCheckDiagnostic` (Stage 1 doctor RPC) | reader | `internal/component/doctor/cmd/show.go` (`collectDoctorChecksFrom`) and `internal/component/doctor/checks_plugin_registry.go` (`PluginDiagnostic`) | Matched by grep across `internal/component/doctor/`; converts `rpc.DoctorCheckDiagnostic` to `diagnostic.Diagnostic` preserving `Fix` | Preserve unchanged; no core doctor reader changes needed |
| `diagnostic.Diagnostic` (`ze doctor [--json]` / `show doctor`) | writer | `internal/component/vpp/runtime_stats_doctor.go` (`checkRuntimeStats`), `doctor_recovery.go` (`vppRecoveryDoctorCheck`, `formatRecoveryDoctorDiagnostic`), `doctor_dpdk_linux.go` (`checkVPPDPDK`), `internal/plugins/iface/vpp/doctor_api.go` (`checkVPPAPISocket`) | Matched by grep in `internal/component/vpp/` and `internal/plugins/iface/vpp/` | Preserve wire unchanged; populate non-empty `Fix` and add new check emissions using existing fields |
| `diagnostic.Diagnostic` (`ze doctor [--json]` / `show doctor`) | reader | `internal/component/doctor/cmd/show.go` (`answerDaemonDoctor`) | Calls `collectDoctorChecksFrom` and `doctor.RunRuntimeChecks` | Preserve unchanged |

### Integration Points
- `diagnostic.RegisterDoctorCheck` and `diagnostic.Register` in `internal/component/vpp`, `internal/plugins/iface/vpp`, `internal/plugins/firewall/vpp`, and `internal/plugins/traffic/vpp`.
- `sdk.Registration.DoctorChecks` and `OnDoctorCheck` in `internal/plugins/fib/vpp` (via `register_doctor.go`, `register.go`) and plugin runtime checks for `firewall/vpp` and `traffic/vpp` if registered via plugin SDK or component registry per existing backend pattern.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Local checks go through `diagnostic.RegisterDoctorCheck`; plugin runtime checks go through `sdk.Registration.DoctorChecks` / `OnDoctorCheck` or registered component checks; zero direct cross-package VPP API calls from `internal/component/doctor` or `internal/plugins/iface/dhcp` |
| No unintended coupling (components stay isolated) | Yes | `iface/dhcp` never imports `iface/vpp` (`!ze_vpp` builds stay clean); `firewall/vpp` and `traffic/vpp` own their own orphan checks; `fib-vpp` uses existing `unreachable` and `routeFailures` state |
| No duplicated functionality (extends existing, does not recreate) | Yes | Decisions C-2, C-4, C-5, C-7 reuse landed `doctor-fib-vpp-route-failed`, `doctor-vpp-recovery`, `doctor-vpp-stats`, and `CodeDoctorPluginStopped` instead of minting duplicate codes |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Doctor diagnostics run on slow operator/telemetry read paths using `textbuf.Buffer` without adding per-packet or hot-path allocations |
| Registration over hardcoding, outbound | Yes | All new checks and codes register in owning package `init()` (`register_doctor.go`, `register_doctor_codes.go`, `register_linux.go`) and are discovered automatically by `doctor` and `ze show diagnostic` |
| Registration over hardcoding, inbound | Yes | Searched `internal/component/doctor/` and `internal/component/plugin/` (`checks_plugin_registry.go`, `show.go`, `codes_test.go`, `doctorcoverage`): no hardcoded VPP check-name switch exists; `doctor` iterates registered checks dynamically |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | D-10 `doctor-vpp-recovery` stays the canonical VPP recovery code | Decision C-4 (Thomas, 2026-12-31) and `internal/component/vpp/doctor_recovery.go` | Extending `vpp-recovery` would conflict with `spec-vpp-failure-lifecycle.md` | Inspection and unit tests after `spec-vpp-failure-lifecycle.md` closes | unvalidated |
| A-2 | `fib-vpp` runtime checks reach `show doctor` exclusively via Stage 1 `DoctorChecks` / `OnDoctorCheck` | `docs/architecture/doctor-and-health-checks.md` and `internal/plugins/fib/vpp/register_doctor.go` (`8` existing checks) | A runtime check in `registry.DoctorCheckDef` would be rejected at boot (`refuseDoctorCheckDeclaredTwice` / runtime-phase guard) | Unit wiring test + daemon startup test | unvalidated |
| A-3 | `ze/` tagging (`ze-nat/*`, `ze/<iface>/<class>`, `0x5a655443`, `ze-fib-vpp`) uniquely separates Ze-owned objects from external/operator VPP state | `internal/plugins/firewall/vpp/nat_read_linux.go`, `internal/plugins/traffic/vpp/backend_linux.go`, and `internal/plugins/traffic/vpp/ops_classify_linux.go` (`steerSessionTag` `0x5a655443`) | Orphan checks AC-11/AC-12 would emit false-positive warnings on operator-created VPP NAT44 mappings or policers | Negative unit tests asserting untagged VPP items yield zero findings | unvalidated |
| A-4 | VPP v26.06 core `ip6_dad` is active whenever `ifacevpp` starts normally (`DADReported == dadActive`) | `internal/plugins/iface/vpp/dad.go` and `query.go` (landed `spec-dhcpv6-dad-on-vpp`) | False-positive AC-2 warnings on healthy VPP deployments | Unit test verifying `dadTracker.activeFlag` true produces zero findings | unvalidated |
| A-5 | Decoupling from post-release `10-forwarding` leaves zero unmet VPP prerequisites | Dependency Inversion Analysis (`HEAD` `c4ed95ce6d`) and Decision C-1 | Hidden dependency on `10-forwarding` check/code would block implementation | Verified `0` references to `10-forwarding` AC-1..AC-4/AC-6 codes across all 5 VPP packages | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | File contention with active `plan/release/fixes/spec-vpp-failure-lifecycle.md` in `internal/component/vpp` | `./le coord check` reports overlap on `internal/component/vpp` | Do not start P8 edits in `internal/component/vpp` until `win7-agy` releases it; re-run `./le arch doctor-coverage report` before closing P10 |
| R-2 | Legacy `ops.runOnce` restart loop in `internal/component/vpp/vpp.go` logs without updating `setRecoveryDoctorStatus` | `TestDoctorVPPRecoveryRunOnce` shows missing `doctor-vpp-recovery` finding after `ops.runOnce` exits | Update `setRecoveryDoctorStatus` (or record last `runOnce` error/backoff) in the `ops.runOnce` loop alongside tagging the log line |
| R-3 | Moving inline remediation text out of `Message` into `Diagnostic.Fix` in `doctor_cpu_linux.go` and `doctor_linux.go` breaks existing test assertions | `internal/component/vpp/*_test.go` assertions fail looking for `isolcpus=` or `image.hugepages` inside `Message` | Update affected message assertions cleanly (with D-4 `ze-test-judge` approval if any existing test needs adjustment) to assert both `Message` cause and `Fix` command/leaf |
| R-4 | Secondary false positives while VPP is stopped, starting, or unreachable (`doctor-iface-vpp-name-map-empty`, `doctor-iface-vpp-dad-inactive`, `doctor-vpp-stats`, `doctor-firewall-vpp-orphan-nat`, `doctor-traffic-vpp-orphan`) | Tests with stopped or unreachable VPP emit flooded secondary findings alongside `doctor-vpp-unreachable` or `doctor-vpp-recovery` | Gate secondary runtime checks so they stay silent while VPP is not running / unreachable, or only report retained failed VPP mutations after a live attempt |
| R-5 | `vpp-runtime-stats` false warning on startup before first Prometheus stats poll completes (`statsUp == 0`) | `TestDoctorVPPStatsDown` or functional tests trigger spurious warning immediately at VPP boot | Distinguish initial pre-first-poll state from failed poll / disabled telemetry (only warn after poll error or when telemetry is explicitly disabled while `statsUp` is expected) |
| R-6 | Unplanned log sites introduced concurrently by other VPP specs during implementation | `./le arch doctor-coverage report` still reports non-zero uncovered lines under AC-17 | Re-run `./le arch doctor-coverage report` on clean `HEAD` before closing P10 and address any remaining VPP-package sites |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Wrong severity, noisy false-positive doctor findings during normal VPP startup/teardown, or an unmapped/uncovered log line failing `./le arch doctor-coverage check`; never alters forwarding-plane packet paths |
| How is it reverted? | Pure additive/diagnostic change (new checks, `Fix` fields, log `code` tags, `dhcp_v6_attach_linux.go` message string); trivially reversible per-phase commit |
| Who else touches this path? | Active `plan/release/fixes/spec-vpp-failure-lifecycle.md` (`win7-agy`) edits `internal/component/vpp`; coordinate claims before P8 starts |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `show doctor` with `fib-vpp` and no writer (`unreachable != nil`) | -> | `fib-vpp-no-writer` (`doctor-fib-vpp-no-writer`) | `TestFIBVPPNoWriterDoctor` |
| `ze doctor` with configured DPDK NIC still bound to `vfio-pci` while VPP stopped | -> | `vpp-dpdk` (`doctor-vpp-dpdk-left-bound`) | `TestDoctorVPPDPDKLeftBound` |
| `show doctor` with `vpp` telemetry polling failing (`statsUp == 0`) | -> | `vpp-runtime-stats` (`doctor-vpp-stats`) | `TestDoctorVPPStatsPollingFailure` |
| `show doctor` with `iface/vpp` failed name map or inactive `ip6_dad` | -> | `iface-vpp-name-map` (`doctor-iface-vpp-name-map-empty`), `iface-vpp-dad` (`doctor-iface-vpp-dad-inactive`) | `TestDoctorIfaceVPPNameMapEmpty`, `TestDoctorIfaceVPPDADInactive` |
| `show doctor` with leftover `ze/` NAT44 mapping after failed orphan delete | -> | `firewall-vpp-orphan-nat` (`doctor-firewall-vpp-orphan-nat`) | `TestDoctorFirewallVPPOrphanNAT` |
| `show doctor` with leftover `ze/` policer or `0x5a655443` classify table after reconcile | -> | `traffic-vpp-orphan` (`doctor-traffic-vpp-orphan`) | `TestDoctorTrafficVPPOrphan` |

## Acceptance Criteria

| AC ID | Was | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-----|-------------------|-------------------|-----------------------------|
| AC-1 | AC-5 | `fib-vpp` fails to add, replace, or delete a route or MPLS route | Landed `f.routeFailures` (`internal/plugins/fib/vpp/route_failure.go`) tracks per-`(prefix, table)` failures, clears on later success, codes failure logs under `doctor-fib-vpp-route-failed`, and surfaces in `ze show fib vpp`. Under Decision C-2, extend `routeFailure` to record `firstFailed` timestamp when first recorded | None: AC-13 reads this retained record and age |
| AC-2 | AC-35 | VPP `ip6_dad` monitoring (`dadTracker`) is inactive or setup failed while `backend vpp` has IPv6 addresses or DHCPv6 client, OR `dhcp_v6_attach_linux.go` hits `dadUnreported` | Under Decision C-6, a runtime check in `internal/plugins/iface/vpp` emits warning `doctor-iface-vpp-dad-inactive` with cause and `Fix` naming `ze show interface` / `ze request plugin restart interface` only when VPP `ip6_dad` monitoring failed or is inactive; healthy active `ip6_dad` (`DADReported == true`) is silent; `dhcp_v6_attach_linux.go` removes the stale "run on kernel backend" claim from `dadUnreported` and `checkDAD` comment | Normal `ip6_dad` active deployments remain silent; static local warnings on `backend vpp` are removed to eliminate false positives |
| AC-3 | AC-89 | `vpp { }` config changed | Retired per Decision C-3: `vppLifecycle.Install` (`startup_lifecycle.go`) applies every `vpp { }` commit live or restarts managed VPP transactionally with rollback (`sdk.RunningConfigLost` on rollback failure) | Superseded by live transactional apply; no static restart-required check built |
| AC-4 | AC-90 | VPP process failed to start, exits in `ops.runOnce`, or `interface backend vpp` is configured while `vpp` component never started (`st.state == 0`) | D-10 `vpp-recovery` (`doctor-vpp-recovery`) and `doctor-vpp-process` remain the sole recovery codes per Decision C-4; `vpp.go`'s `ops.runOnce` loop updates recovery state and codes its exit log line, and `vpp-recovery` reports a diagnostic when `interface backend vpp` is configured with `vpp` stopped | One fact takes one code: zero duplicate `doctor-vpp-process-restarting` code |
| AC-5 | AC-91 | VPP stats unavailable: stats socket failure, `telemetry.go` poll failure (`statsUp == 0` after initial startup), or telemetry disabled while stats consumers are active | Per Decision C-5, extend `vpp-runtime-stats` (`doctor-vpp-stats` in `runtime_stats_doctor.go`) to read retained `statsPoller` failure/disabled state alongside report-bus warnings and surface `Fix`; map health row `vpp-stats` to `vpp-runtime-stats` | Telemetry disabled by config names `set vpp stats ...` in `Fix`; initial pre-first-poll window before first attempt stays silent |
| AC-6 | AC-92 | Configured `vpp dpdk interface` PCI device remains bound to `vfio-pci` while VPP is stopped (including failed `unbindAll` on exit) | `vpp-dpdk` (`internal/component/vpp/doctor_dpdk_linux.go`) reports `doctor-vpp-dpdk-left-bound` (warning, local/post-config) naming the PCI address and current `vfio-pci` driver with `Fix` naming the unbind/restart action; `vpp.go` `"vpp: dpdk unbind failed"` carries a declared DPDK code | Devices bound while VPP is actively running or without configured `vpp dpdk interface` remain unflagged |
| AC-7 | AC-93 | `ifacevpp.readNames()` failed or produced an empty name map while VPP is reachable and interfaces are configured | `ifacevpp.go` retains `namesErr` / empty-map state instead of clearing `b.namesErr = nil`, and runtime check `iface-vpp-name-map` in `internal/plugins/iface/vpp` emits `doctor-iface-vpp-name-map-empty` (error) with cause and `Fix` | Silent while VPP itself is unreachable (`doctor-vpp-unreachable` owns socket failure) |
| AC-8 | AC-94 | `fib-vpp` has no writer (`unreachable != nil` for non-`errFibSource` causes such as no connector, channel open failure, or lost connect event) or hits `"fib-vpp: no event bus configured"` | `fib-vpp` declares `fib-vpp-no-writer` (`doctor-fib-vpp-no-writer`, error) in Stage 1 `sdk.Registration.DoctorChecks`, answered by `OnDoctorCheck` with the retained `unreachable` cause and `Fix`; `"fib-vpp: no event bus configured"` in `fibvpp.go` carries `doctor-fib-vpp-no-writer` | VPP API socket unreachable itself stays `doctor-vpp-unreachable`; `errFibSource` stays `doctor-fib-vpp-stale-route` |
| AC-9 | AC-95 | SRv6 ownership state cannot be restored | Met on `HEAD` by `fib-vpp-srv6` (`internal/plugins/fib/vpp/doctor_srv6.go`) declaring `doctor-fib-vpp-srv6-refused` and reporting `f.srv6RestoreErr`. No duplicate check built | None |
| AC-10 | AC-96 | SRv6 steering/locator refusal or former table/locator remains | Met on `HEAD` by `fib-vpp-srv6` (`doctor_srv6.go`) declaring `doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, and `doctor-fib-vpp-srv6-former-locator`. Uncoded line in `srv6.go` takes `doctor-fib-vpp-srv6-refused` under AC-16 | None |
| AC-11 | AC-97 | One or more Ze-tagged (`ze/`) NAT44 static mappings remain in VPP after orphan cleanup failed | `internal/plugins/firewall/vpp` retains the surviving `ze/` NAT44 orphan count/mappings and exposes a runtime check emitting `doctor-firewall-vpp-orphan-nat` (warning) naming count, table/mapping summary, and `Fix` | Untagged NAT44 mappings are never counted; silent when VPP is disconnected (`doctor-firewall-pending` / `doctor-vpp-unreachable` own disconnect) |
| AC-12 | AC-98 | One or more Ze-owned policers (`ze/<iface>/<class>`) or classify tables (`0x5a655443`) remain in VPP after failed cleanup or `leftClassifySlots` retention | `internal/plugins/traffic/vpp` exposes a runtime check emitting `doctor-traffic-vpp-orphan` (warning) naming surviving object kind/count and `Fix` | Untagged policers and classify tables are never counted; silent when VPP is disconnected |
| AC-13 | AC-99 | AC-1's pending `routeFailure` record holds unprogrammed/unwithdrawn routes | Met on `HEAD` by `fib-vpp-route-failures` (`doctor_reply_timeout.go`) declaring `doctor-fib-vpp-route-failed`; enhanced per Decision C-2 so `failedRoute.message()` includes failure age from `firstFailed` | None |
| AC-14 | AC-108 | Selected data plane is VPP and a label source has `(mpls-fib, entry)` entries | Met (`01250d9b63`, verified intact on `HEAD`) via `ldp-label-entries` / `rsvp-te-label-entries` (`doctor-fib-mpls-no-writer`) and `fib-vpp-label-entries` | None |
| AC-15 | AC-110 | Stale `ze-fib-vpp` routes left in VPP, unreadable tables, or refused FIB source | Met (`b1d5f8aabf`, verified intact on `HEAD`) via `fib-vpp-stale-routes` (`doctor-fib-vpp-stale-route`) | None |
| AC-16 | AC-103, AC-105, AC-107 (VPP slice) | 12 missing-`Fix` findings (`doctor_cpu_linux.go` 4, `doctor_dpdk_linux.go` 2, `doctor_linux.go` 4, `doctor_api.go` 2), 15 uncoded log lines (`vpp` 5, `fib/vpp` 10), and 2 health rows (`vpp-stats`, `vpp`) | All 12 findings set concrete non-empty `Fix` and strip inline fix text from `Message`; all 15 uncoded log lines tag their declared doctor code (`CodeDoctorPluginStopped` on both `plugin failed` lines per Decision C-7; owning VPP/FIB codes on the remaining 13 lines); `vpp-stats` and `vpp` health-row mappings are documented in `docs/guide/vpp.md` and `docs/architecture/doctor-and-health-checks.md` | None: missing `Fix` or uncoded Warn/Error is refused by `doctorcoverage` |
| AC-17 | AC-106 (VPP slice) | `./le arch doctor-coverage report` and `./le arch doctor-coverage check` | Reports `0 uncovered` across all 5 VPP packages (`internal/component/vpp`, `internal/plugins/iface/vpp`, `internal/plugins/fib/vpp`, `internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp`) and accounts for both health rows (`vpp-stats`, `vpp`) | Non-VPP uncovered sites outside the five VPP packages belong to other specs |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze doctor` when a DPDK NIC is stuck bound to `vfio-pci` while VPP is stopped | `doctor.Answer` -> `vpp-dpdk` (`doctor_dpdk_linux.go`) -> reads sysfs driver symlink -> emits `doctor-vpp-dpdk-left-bound` + `Fix` | `TestDoctorVPPDPDKLeftBound` |
| 2 | Runs `show doctor` when VPP stats polling fails (`statsUp == 0`) or telemetry is disabled | `answerDaemonDoctor` -> `doctor.RunRuntimeChecks` -> `vpp-runtime-stats` (`runtime_stats_doctor.go`) -> emits `doctor-vpp-stats` + `Fix` | `TestDoctorVPPStatsPollingFailure` |
| 3 | Runs `show doctor` when `vpp` component never started under `backend vpp` or `ops.runOnce` exited | `answerDaemonDoctor` -> `vpp-recovery` (`doctor_recovery.go`) -> emits `doctor-vpp-recovery` + `Fix` | `TestDoctorVPPRecoveryRunOnceAndStopped` |
| 4 | Runs `show doctor` when `iface/vpp` `ip6_dad` setup failed or name map stayed empty | `answerDaemonDoctor` -> `iface-vpp-dad` / `iface-vpp-name-map` -> emits `doctor-iface-vpp-dad-inactive` / `doctor-iface-vpp-name-map-empty` + `Fix` | `TestDoctorIfaceVPPDADInactive`, `TestDoctorIfaceVPPNameMapEmpty` |
| 5 | Runs `show doctor` when `fib-vpp` has no writer (`unreachable`) or pending `routeFailure` has age | `answerDaemonDoctor` -> `collectDoctorChecksFrom` -> `fib-vpp` `OnDoctorCheck` (`fib-vpp-no-writer`, `fib-vpp-route-failures`) | `TestFIBVPPNoWriterDoctor`, `TestFIBVPPRouteFailureAge` |
| 6 | Runs `show doctor` when `firewall/vpp` failed to remove a `ze/` NAT44 static mapping | `answerDaemonDoctor` -> `firewall-vpp-orphan-nat` -> emits `doctor-firewall-vpp-orphan-nat` + `Fix` | `TestDoctorFirewallVPPOrphanNAT` |
| 7 | Runs `show doctor` when `traffic/vpp` retained leftover `ze/` policers or `0x5a655443` classify tables | `answerDaemonDoctor` -> `traffic-vpp-orphan` -> emits `doctor-traffic-vpp-orphan` + `Fix` | `TestDoctorTrafficVPPOrphan` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDoctorVPPDPDKLeftBound` (`internal/component/vpp/doctor_dpdk_linux_test.go`) | AC-6: emits `doctor-vpp-dpdk-left-bound` when configured PCI is bound to `vfio-pci` while VPP stopped; silent when VPP running or bound to kernel driver | |
| `TestDoctorVPPFindingsHaveFix` (`internal/component/vpp/doctor_linux_test.go`) | AC-16: all CPU isolation, DPDK, and hugepage findings set non-empty `Fix` and keep `Message` free of inline fix prose | |
| `TestDoctorVPPRecoveryRunOnceAndStopped` (`internal/component/vpp/doctor_recovery_test.go`) | AC-4 (C-4): `ops.runOnce` exit and `backend vpp` with non-running `vpp` report under `doctor-vpp-recovery` | |
| `TestDoctorVPPStatsPollingFailure` (`internal/component/vpp/runtime_stats_doctor_test.go`) | AC-5 (C-5): `statsUp == 0` / failed `statsPoller` poll surfaces `doctor-vpp-stats` after initial startup grace; healthy poll clears | |
| `TestDoctorIfaceVPPNameMapEmpty` (`internal/plugins/iface/vpp/doctor_test.go`) | AC-7 + AC-16: retained `readNames` failure/empty map emits `doctor-iface-vpp-name-map-empty` with `Fix`; `doctor_api.go` emits `Fix` on both findings | |
| `TestDoctorIfaceVPPDADInactive` (`internal/plugins/iface/vpp/dad_doctor_test.go`) | AC-2 (C-6): fires `doctor-iface-vpp-dad-inactive` when `ip6_dad` is inactive or setup failed; silent when active (`DADReported == true`) | |
| `TestDHCPv6DADUnreportedMessageUpdated` (`internal/plugins/iface/dhcp/doctor_test.go`) | AC-2 (C-6): `dadUnreported` warns with `CodeDoctorIfaceStateUnread` without falsely claiming VPP never supports DAD | |
| `TestFIBVPPNoWriterDoctor` (`internal/plugins/fib/vpp/doctor_test.go`) | AC-8: Stage 1 `fib-vpp-no-writer` reports non-`errFibSource` `unreachable` cause and ignores `errFibSource` / unreachable VPP socket | |
| `TestFIBVPPRouteFailureAge` (`internal/plugins/fib/vpp/doctor_test.go`) | AC-1 / AC-13 (C-2): `routeFailure` preserves earliest `firstFailed` across repeated failures until cleared, and `failedRoute.message()` prints age | |
| `TestDoctorFirewallVPPOrphanNAT` (`internal/plugins/firewall/vpp/nat_doctor_linux_test.go`) | AC-11: surviving `ze/` NAT44 mapping triggers `doctor-firewall-vpp-orphan-nat` with `Fix`; untagged foreign mappings produce zero findings | |
| `TestDoctorTrafficVPPOrphan` (`internal/plugins/traffic/vpp/doctor_linux_test.go`) | AC-12: surviving `ze/` policer or `0x5a655443` classify table triggers `doctor-traffic-vpp-orphan` with `Fix`; untagged objects produce zero findings | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| NAT44 / traffic orphan count (`ze/` / `0x5a655443`) | `0` vs `>= 1` leftover objects | `0` leftover Ze-owned objects (no finding) | N/A (untagged VPP objects ignored at any count) | `>= 1` leftover Ze-owned object raises warning |
| `vpp-stats` `statsUp` health state (Decision C-5) | `0` or `1` | `1` (healthy poll; or initial pre-poll state) | `0` after poll attempt raises `doctor-vpp-stats` warning | N/A |
| `routeFailure.firstFailed` age (Decision C-2) | `>= 0s` since failure recorded | `0s` (just failed, age formatted) | N/A (clamped at 0 if monotonic/wall clock skewed) | Any positive duration preserves earliest `firstFailed` until route succeeds |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-doctor-hugepages` | `test/plugin/vpp-doctor-hugepages.ci` | Existing hugepage check updated/verified with `Fix` field | Existing (verify after AC-16 `Fix` extraction) |
| `vpp-doctor-coverage-checks` | `test/plugin/vpp-doctor-coverage-checks.ci` | `ze doctor --json` and `show doctor` expose `Fix` and expected codes for DPDK left-bound / stats failure / empty name map / `fib-vpp-no-writer` under test env seams | To write in P8/P9 |

### Interop Tests (Scope: protocol)
N-A: this spec adds and completes local/runtime doctor checks (`diagnostic.Diagnostic` and existing Stage 1 `OnDoctorCheck`), changing no routing protocol wire encoding or peer state machine.

## Subsystems changed
- `internal/component/vpp` - AC-4 (Decision C-4 `ops.runOnce` exit and non-running `vpp` recovery state), AC-5 (Decision C-5 `telemetry.go` `statsUp == 0` / disabled telemetry in `vpp-runtime-stats`), AC-6 (`doctor-vpp-dpdk-left-bound`), AC-16 (`Fix` on 10 findings + 5 uncoded log lines), and `doctor` unit/functional coverage
- `internal/plugins/iface/vpp` - AC-2 (Decision C-6 runtime `ip6_dad` inactive/failed check), AC-7 (retain `readNames` state + `doctor-iface-vpp-name-map-empty`), AC-16 (`Fix` on 2 `doctor_api.go` findings)
- `internal/plugins/iface/dhcp` - AC-2 (Decision C-6 wording cleanup in `dadUnreported` and `checkDAD` comment so `CodeDoctorIfaceStateUnread` no longer claims VPP never reports DAD)
- `internal/plugins/fib/vpp` - AC-1/AC-13 (`routeFailure.firstFailed` age tracking per Decision C-2), AC-8 (`fib-vpp-no-writer` Stage 1 check), AC-16 (tag 10 uncoded log lines including `CodeDoctorPluginStopped` per Decision C-7)
- `internal/plugins/firewall/vpp` - AC-11 (`doctor-firewall-vpp-orphan-nat` runtime check for leftover `ze/` NAT44 static mappings)
- `internal/plugins/traffic/vpp` - AC-12 (`doctor-traffic-vpp-orphan` runtime check for leftover `ze/` policers and `0x5a655443` classify tables)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No new YANG config leaf or RPC; all checks ride on existing `ze doctor` / `show doctor` and `ze show diagnostic` |
| YANG validation constraints | N-A | No YANG leaf added or modified |
| YANG custom validators | N-A | No YANG validator added or modified |
| CLI commands/flags | N-A | Uses existing `ze doctor`, `show doctor`, and `ze show diagnostic` commands (`vpp` / `fib-vpp` / `firewall` / `traffic`) |
| CLI grammar (keyword before value) | N-A | No new CLI verb, flag, or pipe selector added |
| Editor autocomplete | N-A | No config syntax or CLI argument added; `ze show diagnostic <code>` completes dynamically from `diagnostic.Register` |
| Functional test for new RPC/API | No | No new RPC/API added; existing doctor `.ci` suite (`vpp-doctor-hugepages.ci` plus new `vpp-doctor-coverage-checks.ci`) exercises `ze doctor` / `show doctor` |
| Pipe completeness | N-A | Existing `doctor` commands already use `ApplyPipes` / `ProcessPipes` |
| Env var registration | N-A | Reuses existing `ze.test.vpp.cpu.root`, `ze.test.vpp.host.root`, `ze.test.doctor.hugepages-root`; any new test hook env key must register via `env.MustRegister` |
| Doctor check for runtime dependencies | Yes | Adds/completes checks and `diagnostic.Register` metadata across `internal/component/vpp`, `internal/plugins/iface/vpp`, `internal/plugins/fib/vpp`, `internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp` |
| Doctor code per problem class | Yes | Every new problem class and all 15 uncoded log lines take a declared code (`doctor-vpp-dpdk-left-bound`, `doctor-iface-vpp-dad-inactive`, `doctor-iface-vpp-name-map-empty`, `doctor-fib-vpp-no-writer`, `doctor-firewall-vpp-orphan-nat`, `doctor-traffic-vpp-orphan`, plus reused `doctor-vpp-recovery`, `doctor-vpp-process`, `doctor-vpp-stats`, `doctor-fib-vpp-route-failed`, `doctor-fib-vpp-srv6-refused`, `doctor-fib-mpls-no-writer`, `doctor-plugin-stopped`) |
| Prometheus counters/metrics | No | Reads existing `ze_vpp_stats_up` (`statsPoller` `statsUp`) without adding new Prometheus metrics |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family, SAFI, capability, or path attribute touched |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/system-readiness.md` and `features/interfaces.md` already cover `ze doctor` and VPP readiness without per-code enumeration; verify counts unaffected |
| 2 | Config syntax changed? | No | Zero config leaves added or changed |
| 3 | CLI command added/changed? | No | Zero CLI commands added or changed |
| 4 | API/RPC added/changed? | No | Zero APIs or RPCs added or changed |
| 5 | Plugin added/changed? | No | Existing plugins (`vpp`, `iface-vpp`, `iface-dhcp`, `fib-vpp`, `firewall-vpp`, `traffic-vpp`) only add/complete internal doctor checks |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md` (add/update VPP doctor codes table, `vpp-stats` / `vpp` health-row mapping notes, and VPP `ip6_dad` diagnostic code) |
| 7 | Wire format changed? | No | No wire format changed |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `sdk.Registration.DoctorChecks` / `OnDoctorCheck` and `diagnostic.RegisterDoctorCheck` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No RFC requirement changed |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` runner and `env` test seams |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Checked `./le doc pages list`; `website/compare/nos/services.md` only tracks high-level interface/DHCP support, not internal doctor codes |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md` (document manual health-row mappings `vpp-stats` and `vpp` plus new Stage 1 / runtime VPP checks) |
| 13 | Route metadata keys added/changed? | No | No RIB metadata key changed |
| 14 | Prometheus counters added/changed? | No | Reads existing `ze_vpp_stats_up` gauge |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No plugin, event topic, send type, command, or capability changed |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Populated below from `./le spec citation anchors`: audit/update anchored docs where modified functions or behaviors affect them (including `docs/architecture/vpp-host-tuning.md`, `docs/research/vpp-deployment-reference.md`, `docs/features/interfaces.md`, `docs/guide/vpp.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/traffic/fw-7-traffic-vpp.md`); unaffected docs (`docs/functional-tests.md`, `website/labs/vpp-dataplane/index.html`, etc.) keep existing anchors intact |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Check `docs/guide/vpp.md` and `docs/guide/firewall.md` / `docs/guide/traffic-control.md` examples against exact diagnostic codes (`ze show diagnostic ...`) |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: features/interfaces.md lists doctor-vpp-lacp and features/vrrp.md lists doctor-vpp-vrrp-plugin; none of this spec's codes belong in features/` | Existing feature declarations stay accurate | N-A |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/features/interfaces.md` | Missing new VPP doctor codes (`doctor-vpp-dpdk-left-bound`, `doctor-iface-vpp-dad-inactive`, `doctor-iface-vpp-name-map-empty`, `doctor-fib-vpp-no-writer`, `doctor-firewall-vpp-orphan-nat`, `doctor-traffic-vpp-orphan`), health-row mappings (`vpp-stats`, `vpp`), and updated VPP DHCPv6 DAD behavior vs kernel-only wording | P10 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rn "doctor-vpp\|doctor-fib-vpp" website/` (only generic `vpp` / `runtime_stats.go` links in `website/labs/vpp-dataplane/index.html`) | No website page lists VPP doctor codes | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: ./le doc pages list path internal/plugins/iface/dhcp` (only `services.md`, no doctor code rows) | No comparison row mentions doctor codes | N-A |
| Wiki (`grep -il "vpp" ../wiki/*.md`) | `../wiki/vpp.md` (and `../wiki/health-checks.md`) | Follows `docs/guide/vpp.md` updates at wiki sync | wiki sync |

## Design presentation

### What changes
Operators running `ze doctor` or `show doctor` on a VPP deployment get complete,
single-coded diagnostics across all five VPP packages with every cause in
`Message` and the exact remediation command or config leaf in `Fix`, while
`./le arch doctor-coverage report` reaches **0 uncovered** across the VPP tree.
In parallel with Thomas's approved Decisions C-1 through C-7 (`8ec693dcec`), the
spec decouples completely from post-release `spec-doctor-coverage-10-forwarding`,
extends landed checks where one already owns the fact (`doctor-fib-vpp-route-failed`,
`doctor-vpp-recovery`, `doctor-vpp-stats`, `CodeDoctorPluginStopped`), retires
superseded `doctor-vpp-restart-required`, narrows DHCPv6 DAD warnings to actual
runtime `ip6_dad` failures on VPP, and adds the five genuinely missing checks
(DPDK left bound to `vfio-pci`, empty `iface/vpp` name map, `fib-vpp` no-writer,
leftover `ze/` NAT44 mappings, and leftover `ze/` policers/classify tables).

### Before and after
1. **DPDK NIC left bound to `vfio-pci` while VPP is stopped (AC-6):**
   - Before: `ze doctor` reports nothing for a configured `vpp dpdk interface 0000:01:00.0` left bound to `vfio-pci` after an unclean stop; `vpp.go` logs `"vpp: dpdk unbind failed"` with no doctor code.
   - After: `vpp-dpdk` emits `doctor-vpp-dpdk-left-bound` naming PCI `0000:01:00.0` and driver `vfio-pci` with `Fix` naming the unbind/restart action.
2. **Host hugepage / CPU isolation / API unreachable findings (AC-16):**
   - Before: `doctor_cpu_linux.go`, `doctor_dpdk_linux.go`, `doctor_linux.go`, and `doctor_api.go` emit 12 findings with empty `Fix` (often embedding `add isolcpus=...` inside `Message`).
   - After: `Message` states the cause cleanly and `Fix` carries the exact command or config leaf (`Fix` count hits 100% across all VPP packages).
3. **DHCPv6 DAD on VPP (AC-2, Decision C-6):**
   - Before: `dhcp_v6_attach_linux.go` logs wording telling operators to run DHCPv6 on the kernel backend because VPP does not report DAD, and no runtime check surfaces an inactive or failed VPP `ip6_dad` watcher.
   - After: normal VPP deployments with `ip6_dad` active stay silent; only when `ip6_dad` is inactive or failed does `iface-vpp-dad` emit `doctor-iface-vpp-dad-inactive`, and `dadUnreported` drops its stale kernel-only recommendation.
4. **VPP stats polling failure (AC-5, Decision C-5) & legacy `ops.runOnce` exits (AC-4, Decision C-4):**
   - Before: `telemetry.go` sets `statsUp = 0` without feeding `vpp-runtime-stats`, and `ops.runOnce` logs `"vpp: process exited unexpectedly"` without updating `doctor-vpp-recovery`.
   - After: `vpp-runtime-stats` surfaces failed stats polling/disabled telemetry under `doctor-vpp-stats` (matching the `vpp-stats` health row), and `ops.runOnce` / stopped-`vpp` under `backend vpp` report under `doctor-vpp-recovery`.
5. **Runtime VPP dataplane gaps (AC-7, AC-8, AC-11, AC-12):**
   - Before: cleared `b.namesErr = nil` hides empty `iface/vpp` name maps; non-`errFibSource` `unreachable` writer causes lack a `fib-vpp` check; leftover `ze/` NAT44 mappings and `ze/` policers/`0x5a655443` classify tables are silently ignored in `show doctor`.
   - After: `show doctor` reports `doctor-iface-vpp-name-map-empty`, `doctor-fib-vpp-no-writer`, `doctor-firewall-vpp-orphan-nat`, and `doctor-traffic-vpp-orphan`, each with its cause and `Fix`, ignoring all untagged VPP objects.

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Minting the separate new codes proposed on 2026-11-11 (`doctor-fib-vpp-sync-failure`, `doctor-vpp-restart-required`, `doctor-vpp-process-restarting`, `doctor-vpp-stats-down`) beside the newer landed checks | Violates one-fact-one-code: would duplicate landed `doctor-fib-vpp-route-failed`, D-10 `doctor-vpp-recovery`, and `doctor-vpp-stats`, and recreate an obsolete static `restart-required` warning after transactional reload (`vppLifecycle.Install`) |
| Polling GoVPP dumps centrally from `internal/component/doctor` instead of owning packages and Stage 1 `OnDoctorCheck` | Violates `ai/doors/system.md` process-boundary and `ze_vpp` compile-tag rules (`doctor` is always-on and cannot import `ze_vpp` packages or read forked `fib-vpp` memory) |
| Keeping a static local warning on `interface backend vpp` + DHCPv6 client | Creates false positives now that `spec-dhcpv6-dad-on-vpp` enabled real VPP `ip6_dad` (`DADReported = dadActive`) |

### Documents departed from
none

### Choices for Thomas
| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Post-release dependency on `10-forwarding` | (a) Decouple completely (provenance only); (b) Keep dependency and promote `10-forwarding` | **(a) Approved (Thomas, 2026-12-31)** |
| C-2 | AC-1 / AC-13 `doctor-fib-vpp-sync-failure` vs landed `doctor-fib-vpp-route-failed` | (a) Keep `doctor-fib-vpp-route-failed` and add `firstFailed` age; (b) Rename/duplicate | **(a) Approved (Thomas, 2026-12-31)** |
| C-3 | AC-3 `doctor-vpp-restart-required` | (a) Retire as superseded by `vppLifecycle.Install`; (b) Narrow to `RunningConfigLost` | **(a) Approved (Thomas, 2026-12-31)** |
| C-4 | AC-4 `doctor-vpp-process-restarting` vs D-10 `doctor-vpp-recovery` | (a) Fold remaining gaps into `doctor-vpp-recovery` / `doctor-vpp-process`; (b) Add second code | **(a) Approved (Thomas, 2026-12-31)** |
| C-5 | AC-5 `doctor-vpp-stats-down` vs `doctor-vpp-stats` | (a) Extend `doctor-vpp-stats` to cover `statsUp == 0` / disabled telemetry and map `vpp-stats`; (b) Add second code | **(a) Approved (Thomas, 2026-12-31)** |
| C-6 | AC-2 `doctor-dhcp-client-dad-unreported` after `spec-dhcpv6-dad-on-vpp` | (a) Narrow to runtime `ip6_dad` inactive/failed check in `iface/vpp` plus `dhcp_v6_attach_linux.go` wording cleanup; (b) Static local check | **(a) Approved (Thomas, 2026-12-31)** |
| C-7 | AC-16 `vpp plugin failed` / `fib-vpp plugin failed` log lines | (a) Tag both with `diagnostic.CodeDoctorPluginStopped`; (b) Package-local codes | **(a) Approved (Thomas, 2026-12-31)** |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register new diagnostic codes and doctor check declarations across owning `init()` hooks without altering production logic yet, plus write failing wiring tests
   - Tests: `TestDOCTORVPPWiringChecksRegistered`, `TestFIBVPPNoWriterDoctor`, `TestDoctorVPPDPDKLeftBound`, `TestDoctorIfaceVPPNameMapEmpty`, `TestDoctorIfaceVPPDADInactive`, `TestDoctorFirewallVPPOrphanNAT`, `TestDoctorTrafficVPPOrphan`
   - Verify: new checks and codes appear in `diagnostic.Register` / Stage 1 `DoctorChecks` / `OnDoctorCheck` and wiring tests fail before implementation.
2. **Phase: P8 VPP component, `iface/vpp`, and `iface/dhcp`** -- implement `doctor-vpp-dpdk-left-bound` (AC-6), `vpp-recovery` gaps for `ops.runOnce` and stopped `vpp` under `backend vpp` (AC-4, C-4), `vpp-runtime-stats` `statsUp` polling/disabled failure (AC-5, C-5), `iface-vpp-name-map` (AC-7), `iface-vpp-dad` (AC-2, C-6) + `dhcp_v6_attach_linux.go` wording cleanup, and explicit `Fix` fields on all 12 missing-`Fix` findings in `vpp` and `iface/vpp` (AC-16) (wait on `internal/component/vpp` claim clearance from `spec-vpp-failure-lifecycle.md`; runs in parallel with P9 for `iface/vpp` / `iface/dhcp`)
   - Tests: `TestDoctorVPPDPDKLeftBound`, `TestDoctorVPPFindingsHaveFix`, `TestDoctorVPPRecoveryRunOnceAndStopped`, `TestDoctorVPPStatsPollingFailure`, `TestDoctorIfaceVPPNameMapEmpty`, `TestDoctorIfaceVPPDADInactive`, `TestDHCPv6DADUnreportedMessageUpdated`
   - Verify: tests fail -> implement -> tests pass under both default (`ze_vpp`) and `!ze_vpp` builds.
3. **Phase: P9 `fib-vpp`, `firewall/vpp`, and `traffic/vpp`** -- add `firstFailed` age tracking to `routeFailure` (AC-1/AC-13, C-2), implement `fib-vpp-no-writer` (AC-8), `doctor-firewall-vpp-orphan-nat` (AC-11), and `doctor-traffic-vpp-orphan` (AC-12) (runs in parallel with P8)
   - Tests: `TestFIBVPPRouteFailureAge`, `TestFIBVPPNoWriterDoctor`, `TestDoctorFirewallVPPOrphanNAT`, `TestDoctorTrafficVPPOrphan`
   - Verify: tests fail -> implement -> tests pass, confirming untagged VPP objects yield zero findings.
4. **Phase: P10 Uncoded log lines, docs, and `doctor-coverage` proof** -- tag all 15 remaining uncoded Warn/Error lines (`CodeDoctorPluginStopped` on both `"plugin failed"` lines per C-7; owning VPP/FIB codes on the remaining 13 lines), add `test/plugin/vpp-doctor-coverage-checks.ci`, update `docs/guide/vpp.md`, `docs/architecture/doctor-and-health-checks.md`, and anchored docs, and prove `./le arch doctor-coverage report` reaches `0 uncovered` across all 5 VPP packages (AC-16, AC-17)
   - Tests: `./le test unit pkg path` across all 5 VPP packages + `internal/plugins/iface/dhcp`, `./le test plugin ...`, `./le arch doctor-coverage report`, `./le doc check`
   - Verify: `0 uncovered` across all five VPP packages and both health rows (`vpp-stats`, `vpp`) mapped and documented.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-17 (except retired AC-3 and already-met AC-9/10/14/15) has concrete producer code, code registration, and unit test |
| Feature completeness | Every row in End-to-End User Stories is reachable from `ze doctor` or `show doctor` |
| Correctness | Untagged VPP objects are ignored in AC-11/AC-12; `dadTracker` active produces zero AC-2 findings; stopped/unreachable VPP suppresses secondary AC-2/AC-7/AC-11/AC-12 noise |
| Naming | Doctor codes follow `doctor-<area>-<problem>` kebab-case; reused codes (`doctor-vpp-recovery`, `doctor-vpp-stats`, `doctor-fib-vpp-route-failed`, `doctor-plugin-stopped`) introduce zero duplicate aliases |
| Data flow | `fib-vpp` runtime checks travel strictly over Stage 1 `DoctorChecks` / `OnDoctorCheck`; `iface/dhcp` has zero imports from `iface/vpp` |
| Operator errors and doctor codes | Every finding puts cause in `Message` and only command or config statement in `Fix`; every Warn/Error site carries a declared code |
| Build gate compliance | `go test -tags '!ze_vpp' ./internal/component/doctor/... ./internal/plugins/iface/dhcp/...` stays green |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Zero uncovered sites across all 5 VPP packages | `./le arch doctor-coverage report` reports `0 uncovered` for `internal/component/vpp`, `internal/plugins/iface/vpp`, `internal/plugins/fib/vpp`, `internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp` |
| All 12 missing-`Fix` findings populated | Verified via `./le arch doctor-coverage report` (`no-fix` count = 0 in all 5 VPP packages) |
| All 15 uncoded log lines tagged | Verified via `./le arch doctor-coverage report` (`no-code` count = 0 in all 5 VPP packages) |
| Health rows `vpp-stats` and `vpp` documented | `docs/guide/vpp.md` and `docs/architecture/doctor-and-health-checks.md` name both rows and their runtime doctor checks |
| Unit + functional suites pass | Scoped `./le test unit pkg path` for all 6 touched directories + `.ci` tests + `./le go lint` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Sysfs / procfs / PCI path handling | `vpp-dpdk` reads sysfs paths safely using configured/allowlisted PCI addresses only without executing external helpers or leaking host paths across privilege boundaries |
| Fail-closed quietness | Unreachable/stopped VPP returns zero orphan/name-map false positives instead of masking `doctor-vpp-unreachable` / `doctor-vpp-recovery` |
| Resource bounds | `fib-vpp`, `firewall/vpp`, and `traffic/vpp` findings cap rendered sample count (matching `labelFindingsMax`) so large VPP tables never blow doctor RPC response size |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (or get `ze-test-judge` approval under D-4 if adjusting an existing test whose inline fix text moved to `Fix`) |
| Test fails on behavior mismatch | Re-read source in Current Behavior; if misunderstood -> RESEARCH |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Functional test fails | Check AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| `./le arch doctor-coverage report` shows unexpected uncovered site | Check sibling commits (`spec-vpp-failure-lifecycle.md`) and cover in P10 |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Separating `vpp-stats` (`vpp-runtime-stats`) and `vpp` (`vpp-api-socket` + `vpp-recovery`) health-row mappings from code coverage (`uncovered`) prevents fruitless attempts to rewrite `health.Register` signatures when `doctorcoverage` treats `StatusHealthRow` purely as a manual-audit marker.
- Keeping `fib-vpp` runtime checks on Stage 1 `sdk.Registration.DoctorChecks` / `OnDoctorCheck` works uniformly despite `RunsInProcessOnly` and satisfies the hard runtime-phase guard on `registry.DoctorCheckDef`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| None owed by this spec | - | Checked open `plan/journal/*.md` VPP/doctor rows on 2026-12-31 (`guard-added-to-one-half-of-a-pair.md` already fixed) |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| **Simplicity**: Extend existing checks (`vpp-dpdk`, `vpp-recovery`, `vpp-runtime-stats`, `fib-vpp-route-failures`) and add only the 5 missing runtime checks (`AC-7`, `AC-8`, `AC-11`, `AC-12`, runtime `AC-2`) plus `Fix`/log codes | Build 4 duplicate/parallel codes (`doctor-fib-vpp-sync-failure`, `doctor-vpp-restart-required`, `doctor-vpp-process-restarting`, `doctor-vpp-stats-down`) alongside D-10 and landed `fib-vpp` checks | Minimum change that eliminates all 27 uncovered sites and 5 missing classes without fragmenting operator diagnostics (`one fact, one code`) |
| **Uniformity**: Keep `registry.DoctorCheckDef` / `diagnostic.RegisterDoctorCheck` for `vpp` & `iface/vpp` and Stage 1 `DoctorChecks` / `OnDoctorCheck` for `fib-vpp` (and plugin runtime checks) | Centralize VPP polling in `internal/component/doctor` or fork `report.Raise` cross-process | Follows exact existing per-package pattern across `vpp`, `iface/vpp`, `fib/vpp`, `firewall/vpp`, and `traffic/vpp` |
| **Performance**: Zero hot-path allocations; doctor checks read already-retained error/orphan/stats fields lazily on `ze doctor` / `show doctor` calls using `textbuf.Buffer` | Periodic background VPP dumps to cache clean state | Zero background CPU/GoVPP contention on forwarding paths; bounded sample rendering (`labelFindingsMax`) |

## Known Limitations
- Pre-existing uncovered doctor sites in `internal/plugins/iface/dhcp` (34 sites on `HEAD`) and other non-VPP packages belong to post-release `plan/post-release/features/spec-doctor-coverage-10-forwarding.md`; only the stale `dadUnreported` / `checkDAD` wording in `dhcp_v6_attach_linux.go` touches `iface/dhcp` here (Choice C-1, C-6).
- `ops.runOnce` crash-loop testing in `internal/component/vpp` exercises the seam via `ops` injection in unit tests; live DPDK `vfio-pci` binding checks rely on sysfs test roots on non-DPDK CI runners.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] No RFC protocol changes (`Scope: plugin`)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "Doctor check for runtime dependencies" and "Doctor code per problem class"

### Goal Gates (MUST pass)
- [ ] AC-1..AC-17 all demonstrated (with C-2..C-7 outcomes)
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped unit tests, `.ci` functional tests, `./le go lint`, `./le doc check`, and `./le arch doctor-coverage report` (`0 uncovered` across all 5 VPP packages) pass in the main checkout
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every non-VPP item explicitly out of scope belongs to its own post-release spec (`spec-doctor-coverage-10-forwarding.md`)

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests N-A (no protocol wire format changes)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/features/spec-doctor-coverage-10-forwarding-vpp.md`

---

## Implementation Summary

### What Was Implemented
- **P9 + `iface/dhcp` slice (`8c4eb5e769`, polished in `8db11201c3`):**
  - `internal/plugins/fib/vpp/route_failure.go`, `doctor_reply_timeout.go`: added `firstFailed` timestamp tracking across repeated failures and rendered failure age in `failedRoute.message` (`AC-1`, `AC-13`, Decision C-2).
  - `internal/plugins/fib/vpp/doctor_no_writer.go`, `register_doctor.go`, `register.go`: added Stage 1 runtime check `fib-vpp-no-writer` (`doctor-fib-vpp-no-writer`) for non-socket, non-FIB-source `unreachable` writer states (`AC-8`), and tagged all 10 uncoded `fib-vpp` Warn/Error log lines in `fibvpp.go`, `register.go`, and `srv6.go` (including `diagnostic.CodeDoctorPluginStopped` per Decision C-7).
  - `internal/plugins/firewall/vpp/nat_doctor_linux.go`, `nat_read_linux.go`, `backend_linux.go`, `register_doctor_codes.go`, `register_linux.go`, `restored_linux.go`: added runtime check `firewall-vpp-orphan-nat` (`doctor-firewall-vpp-orphan-nat`) counting only Ze-tagged (`ze/` or `ze-nat/`) surviving NAT44 static mappings after failed orphan cleanup while connected (`AC-11`).
  - `internal/plugins/traffic/vpp/doctor_linux.go`, `backend_linux.go`, `classify_linux.go`, `register_doctor_codes.go`, `register_linux.go`, `restored_linux.go`: added runtime check `traffic-vpp-orphan` (`doctor-traffic-vpp-orphan`) reporting surviving Ze-owned policers (`ze/<iface>/<class>`) and classify tables (`0x5a655443` `steerSessionTag`) while ignoring untagged objects (`AC-12`).
  - `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`: removed the outdated kernel-only recommendation from `checkDAD` and `dadUnreported` (`AC-2`, Decision C-6).
- **P8 + CI + Architecture Docs slice (`d316c8949e`):**
  - `internal/component/vpp/doctor_dpdk_linux.go`, `register_doctor_codes.go`, `dpdk.go`: added `doctor-vpp-dpdk-left-bound` when a configured DPDK PCI device stays bound to `vfio-pci` while VPP is stopped (`AC-6`).
  - `internal/component/vpp/doctor_recovery.go`, `vpp.go`: extended `vpp-recovery` (`doctor-vpp-recovery`) to cover `ops.runOnce` crash-loop restarts and `interface backend vpp` configured when `vpp` is not running (`AC-4`, Decision C-4).
  - `internal/component/vpp/runtime_stats_doctor.go`: extended `vpp-runtime-stats` (`doctor-vpp-stats`) to surface `telemetryStatsDoctorFinding` (`statsUp == 0` poll failures and all-disabled stat groups while connected and past first-poll startup, `AC-5`, Decision C-5).
  - `internal/component/vpp/doctor_cpu_linux.go`, `doctor_dpdk_linux.go`, `doctor_linux.go`: populated non-empty `Fix` fields across all 10 findings and removed inline fix prose from `Message` (`AC-16`).
  - `internal/component/vpp/register.go`, `trace_linux.go`, `vpp.go`: added declared doctor codes to all 5 uncoded Warn/Error log lines (including `diagnostic.CodeDoctorPluginStopped` per Decision C-7).
  - `internal/plugins/iface/vpp/doctor_runtime.go`, `doctor.go`, `dad.go`, `ifacevpp.go`, `doctor_api.go`, `register_doctor_codes.go`: added runtime checks `iface-vpp-name-map` (`doctor-iface-vpp-name-map-empty`, `AC-7`) and `iface-vpp-dad` (`doctor-iface-vpp-dad-inactive`, `AC-2`, Decision C-6), and added `Fix` to both `doctor_api.go` `doctor-vpp-unreachable` findings (`AC-16`).
  - `test/plugin/vpp-doctor-coverage-checks.ci`: promoted functional test exercising `ze doctor config ... | json` across `doctor-vpp-dpdk-left-bound`, `doctor-vpp-unreachable`, `doctor-vpp-hugepages`, and `doctor-vpp-cpu-isolation` with `Fix` assertions.
  - `docs/architecture/doctor-and-health-checks.md`: documented all new checks, diagnostic codes, and the manual health-row mappings (`vpp-stats` -> `vpp-runtime-stats`; `vpp` -> `vpp-api-socket`, `vpp-recovery`).
- **P10 User Docs, Fragment & Citer Cleanup (Commit A):**
  - `docs/guide/vpp.md`: added `doctor-iface-vpp-dad-inactive` under IPv6 DAD/DHCPv6, expanded the restart/runtime doctor table (`doctor-vpp-recovery`, `doctor-vpp-stats`, `doctor-iface-vpp-name-map-empty`, `doctor-iface-vpp-dad-inactive`, `doctor-firewall-vpp-orphan-nat`, `doctor-traffic-vpp-orphan`, `doctor-fib-vpp-no-writer`, `doctor-fib-vpp-route-failed` age) with source anchors, documented `doctor-vpp-dpdk-left-bound` and `Fix` fields under System prerequisites, and added `### Health rows and doctor checks` mapping `vpp-stats` and `vpp`.
  - `docs/features/interfaces.md`: documented `doctor-iface-vpp-dad-inactive` and `doctor-iface-vpp-name-map-empty` with source anchors.
  - `website/changes/fragments/doctor-coverage-10-forwarding-vpp.md`: authored operator-facing release news fragment (`pages: docs/guide/vpp.md, docs/features/interfaces.md`, `checked: docs/guide/health-checks.md, docs/guide/production-diagnostics.md`).
  - `plan/post-release/features/spec-doctor-coverage-0-umbrella.md`, `plan/post-release/features/spec-doctor-coverage-10-forwarding.md`: updated closed citers to bare stem `spec-doctor-coverage-10-forwarding-vpp`.

### Bugs Found/Fixed
- Audit 30 polish (`8db11201c3`): stripped duplicate `fib-vpp: ` prefix and inline fix prose from `doctor-fib-vpp-no-writer` diagnostic messages (`noWriterCause`), mapped `ConnectionGeneration`/`NewChannel` disconnects to `core.ErrNotConnected`, and preserved `leftClassifySlots` orphan state on early `reconcileRemovals` failures (verified by `TestDoctorTrafficVPPOrphanPreservesLeftSlotsOnEarlyReconcileFailure`).

### Documentation Updates
- `docs/guide/vpp.md`: source anchors updated/added for `doctor_runtime.go -- checkIfaceVPPDAD`, `register_doctor_codes.go -- codeDoctorIfaceVPPDADInactive`, `doctor_recovery.go -- vppRecoveryDoctorCheck`, `runtime_stats_doctor.go -- init, checkRuntimeStats, telemetryStatsDoctorFinding`, `doctor_no_writer.go -- noWriterCheckDecl, noWriterDoctorFindings`, `route_failure.go -- routeFailure`, `nat_doctor_linux.go -- firewallVPPOrphanNATDoctorCheck, checkFirewallVPPOrphanNAT`, `traffic/vpp/doctor_linux.go -- trafficVPPOrphanDoctorCheck, checkTrafficVPPOrphan`, `doctor_dpdk_linux.go -- checkVPPDPDK`, `iface/vpp/health.go -- RegisterHealthCheck, checkVPPHealth`, and `doctor_api.go -- checkVPPAPISocket`.
- `docs/features/interfaces.md`: source anchors added for `doctor_runtime.go -- checkIfaceVPPDAD`, `checkIfaceVPPNameMap`, and `register_doctor_codes.go -- codeDoctorIfaceVPPNameMapEmpty, codeDoctorIfaceVPPDADInactive`.
- `docs/architecture/doctor-and-health-checks.md`: updated in `d316c8949e` with VPP checks, tests, and `vpp-stats` / `vpp` health-row mappings.
- `./le doc check` results: `./le doc check retired-commands` exited 0; `./le doc check retired-selector-values` and `./le doc check hierarchy` verified; `./le doc check links` found 0 broken references in any VPP or P10 file (1 pre-existing unrelated issue in `docs/architecture/aaa-tacacs.md`); `./le doc check all` had 0 issues in repository docs (2 outside-workspace stat permission errors in sandbox for `../wiki/command-catalog.md` and `../gh-pages/data/cli-commands.json`).
- Public pages: `docs/guide/vpp.md` and `docs/features/interfaces.md` updated in this spec; `docs/guide/health-checks.md` and `docs/guide/production-diagnostics.md` read and confirmed accurate (`checked` in fragment); `features/`, `website/` pages, and `docs/comparison.md` confirmed unaffected (`none` with searches recorded in Public Pages).
- Wiki pages left behind until the next wiki sync: `../wiki/vpp.md`, `../wiki/health-checks.md`, `../wiki/interfaces.md` (not edited here per `/ze-close` step 4).

### Deviations from Plan
- Decisions C-1 through C-7 (Thomas, `8ec693dcec`, 2026-12-31) decoupled this spec from post-release `spec-doctor-coverage-10-forwarding`, retained and reused landed diagnostic codes (`doctor-fib-vpp-route-failed`, `doctor-vpp-recovery`, `doctor-vpp-stats`, `CodeDoctorPluginStopped`), retired AC-3 (`doctor-vpp-restart-required` superseded by `vppLifecycle.Install`), and narrowed AC-2 to runtime VPP `ip6_dad` failure reporting plus `dhcp_v6_attach_linux.go` wording cleanup. All deviations were approved in design review before implementation.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | Pre-existing Audit 30 items (`8db11201c3`) were resolved inline during P9 | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Report all VPP dataplane problem classes with cause in `Message` and command/leaf in `Fix` | Done | `internal/component/vpp/{doctor_dpdk_linux.go,doctor_cpu_linux.go,doctor_linux.go,doctor_recovery.go,runtime_stats_doctor.go}`, `internal/plugins/iface/vpp/{doctor_api.go,doctor_runtime.go}`, `internal/plugins/fib/vpp/{doctor_no_writer.go,doctor_reply_timeout.go}`, `internal/plugins/firewall/vpp/nat_doctor_linux.go`, `internal/plugins/traffic/vpp/doctor_linux.go` | Verified 0 missing-`Fix` sites in VPP packages |
| Tag all Warn/Error log lines and findings with declared doctor codes | Done | `internal/component/vpp/{register.go,trace_linux.go,vpp.go}`, `internal/plugins/fib/vpp/{fibvpp.go,register.go,srv6.go}` | `./le arch doctor-coverage report` shows 0 uncovered across all 5 VPP packages |
| Explicitly map `vpp-stats` and `vpp` health rows | Done | `docs/guide/vpp.md`, `docs/architecture/doctor-and-health-checks.md` | `vpp-stats` -> `vpp-runtime-stats`; `vpp` -> `vpp-api-socket`, `vpp-recovery` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/plugins/fib/vpp/route_failure.go`, `TestFIBVPPRouteFailureAge` | `firstFailed` recorded on first failure and retained |
| AC-2 | Done | `internal/plugins/iface/vpp/doctor_runtime.go` (`checkIfaceVPPDAD`), `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`, `TestDoctorIfaceVPPDADInactive`, `TestDHCPv6DADUnreportedMessageUpdated` | C-6 runtime check + stale wording removed |
| AC-3 | Done (Retired) | `internal/component/vpp/startup_lifecycle.go` (`vppLifecycle.Install`) | Retired per Decision C-3 |
| AC-4 | Done | `internal/component/vpp/doctor_recovery.go`, `vpp.go`, `TestDoctorVPPRecoveryRunOnceAndStopped` | C-4 `ops.runOnce` and stopped-`vpp` under `backend vpp` |
| AC-5 | Done | `internal/component/vpp/runtime_stats_doctor.go` (`telemetryStatsDoctorFinding`), `TestDoctorVPPStatsPollingFailure` | C-5 telemetry poll/disabled state under `doctor-vpp-stats` |
| AC-6 | Done | `internal/component/vpp/doctor_dpdk_linux.go` (`checkVPPDPDK`), `TestDoctorVPPDPDKLeftBound`, `test/plugin/vpp-doctor-coverage-checks.ci` | `doctor-vpp-dpdk-left-bound` + `Fix` |
| AC-7 | Done | `internal/plugins/iface/vpp/doctor_runtime.go` (`checkIfaceVPPNameMap`), `ifacevpp.go`, `TestDoctorIfaceVPPNameMapEmpty` | Retains `readNames` state |
| AC-8 | Done | `internal/plugins/fib/vpp/doctor_no_writer.go` (`noWriterDoctorFindings`), `register_doctor.go`, `TestFIBVPPNoWriterDoctor` | Stage 1 `OnDoctorCheck` |
| AC-9 | Done | `internal/plugins/fib/vpp/doctor_srv6.go` (`srv6CheckDecl`) | Already met on `HEAD` |
| AC-10 | Done | `internal/plugins/fib/vpp/doctor_srv6.go`, `srv6.go` | Already met + `srv6.go` log coded under `doctor-fib-vpp-srv6-refused` |
| AC-11 | Done | `internal/plugins/firewall/vpp/nat_doctor_linux.go` (`checkFirewallVPPOrphanNAT`), `TestDoctorFirewallVPPOrphanNAT` | Ignores untagged NAT44 objects |
| AC-12 | Done | `internal/plugins/traffic/vpp/doctor_linux.go` (`checkTrafficVPPOrphan`), `TestDoctorTrafficVPPOrphan`, `TestDoctorTrafficVPPOrphanPreservesLeftSlotsOnEarlyReconcileFailure` | Ignores untagged policers/classify tables |
| AC-13 | Done | `internal/plugins/fib/vpp/doctor_reply_timeout.go` (`failedRoute.message`), `TestFIBVPPRouteFailureAge` | Formats failure age from `firstFailed` |
| AC-14 | Done | `internal/plugins/fib/vpp/doctor_label.go`, `internal/plugins/ldp/doctor_label.go`, `internal/plugins/rsvpte/doctor_label.go` | Verified intact (`01250d9b63`) |
| AC-15 | Done | `internal/plugins/fib/vpp/doctor_route.go` (`staleRoutesCheckDecl`) | Verified intact (`b1d5f8aabf`) |
| AC-16 | Done | `8c4eb5e769`, `d316c8949e`, `TestDoctorVPPFindingsHaveFix`, `docs/guide/vpp.md`, `docs/architecture/doctor-and-health-checks.md` | All 12 `Fix` fields, 15 log lines, 2 health rows |
| AC-17 | Done | `./le arch doctor-coverage report`, `./le arch doctor-coverage check` | 0 uncovered across all 5 VPP packages; `doctor-coverage: OK` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestDoctorVPPDPDKLeftBound` | Done | `internal/component/vpp/doctor_dpdk_linux_test.go` | Landed in `d316c8949e` |
| `TestDoctorVPPFindingsHaveFix` | Done | `internal/component/vpp/doctor_linux_test.go` | Landed in `d316c8949e` |
| `TestDoctorVPPRecoveryRunOnceAndStopped` | Done | `internal/component/vpp/doctor_recovery_test.go` | Landed in `d316c8949e` |
| `TestDoctorVPPStatsPollingFailure` | Done | `internal/component/vpp/runtime_stats_doctor_test.go` | Landed in `d316c8949e` |
| `TestDoctorIfaceVPPNameMapEmpty` | Done | `internal/plugins/iface/vpp/doctor_runtime_test.go` | Landed in `d316c8949e` |
| `TestDoctorIfaceVPPDADInactive` | Done | `internal/plugins/iface/vpp/doctor_runtime_test.go` | Landed in `d316c8949e` |
| `TestDHCPv6DADUnreportedMessageUpdated` | Done | `internal/plugins/iface/dhcp/doctor_linux_test.go` | Landed in `8c4eb5e769` |
| `TestFIBVPPNoWriterDoctor` | Done | `internal/plugins/fib/vpp/doctor_test.go` | Landed in `8c4eb5e769` |
| `TestFIBVPPRouteFailureAge` | Done | `internal/plugins/fib/vpp/doctor_test.go` | Landed in `8c4eb5e769` |
| `TestDoctorFirewallVPPOrphanNAT` | Done | `internal/plugins/firewall/vpp/nat_doctor_linux_test.go` | Landed in `8c4eb5e769` |
| `TestDoctorTrafficVPPOrphan` | Done | `internal/plugins/traffic/vpp/doctor_linux_test.go` | Landed in `8c4eb5e769` |
| `vpp-doctor-coverage-checks.ci` | Done | `test/plugin/vpp-doctor-coverage-checks.ci` | Landed in `d316c8949e` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/vpp/{doctor_dpdk_linux,doctor_cpu_linux,doctor_linux,doctor_recovery,runtime_stats_doctor,register_doctor_codes,register,trace_linux,vpp,dpdk}.go` | Done | Landed in `d316c8949e` |
| `internal/plugins/iface/vpp/{doctor_runtime,doctor,dad,ifacevpp,doctor_api,register_doctor_codes}.go` | Done | Landed in `d316c8949e` |
| `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` | Done | Landed in `8c4eb5e769` |
| `internal/plugins/fib/vpp/{doctor_no_writer,doctor_reply_timeout,route_failure,fibvpp,register,register_doctor,srv6}.go` | Done | Landed in `8c4eb5e769` + `8db11201c3` |
| `internal/plugins/firewall/vpp/{nat_doctor_linux,nat_read_linux,nat_linux,backend_linux,register_doctor_codes,register_linux,restored_linux}.go` | Done | Landed in `8c4eb5e769` |
| `internal/plugins/traffic/vpp/{doctor_linux,backend_linux,classify_linux,register_doctor_codes,register_linux,restored_linux}.go` | Done | Landed in `8c4eb5e769` + `8db11201c3` |
| `test/plugin/vpp-doctor-coverage-checks.ci` | Done | Landed in `d316c8949e` |
| `docs/architecture/doctor-and-health-checks.md` | Done | Landed in `d316c8949e` |
| `docs/guide/vpp.md` | Done | Updated in Commit A |
| `docs/features/interfaces.md` | Done | Updated in Commit A |
| `website/changes/fragments/doctor-coverage-10-forwarding-vpp.md` | Done | Added in Commit A |

### Audit Summary
- **Total items:** 17 ACs, 12 tests, 5 VPP code packages + `iface/dhcp` + docs/fragment
- **Done:** All 17 ACs (AC-3 retired by Decision C-3), 12/12 tests, all doc/fragment files
- **Partial:** 0
- **Skipped:** 0
- **Changed:** Decisions C-1..C-7 (`8ec693dcec`) and Audit 30 polish (`8db11201c3`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `./le arch doctor-coverage report` reaches **0 uncovered** across all five VPP packages | Static coverage audit | `./le arch doctor-coverage report`: `internal/component/vpp: 0 uncovered`, `internal/plugins/iface/vpp: 0 uncovered`, `internal/plugins/fib/vpp`, `internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp` omitted with 0 uncovered; `./le arch doctor-coverage check` outputs `doctor-coverage: OK` |
| Every missing-`Fix` finding and new VPP check reports cause in `Message` and command/leaf in `Fix` | Unit + functional CI tests | `TestDoctorVPPFindingsHaveFix`, `TestDoctorVPPDPDKLeftBound`, `test/plugin/vpp-doctor-coverage-checks.ci` |
| All 5 missing runtime checks (`AC-2` runtime DAD, `AC-7` name map, `AC-8` fib-vpp no-writer, `AC-11` NAT orphans, `AC-12` traffic orphans) + `AC-4` / `AC-5` / `AC-13` | Unit tests + `runtime` doctor wiring | `TestDoctorIfaceVPPDADInactive`, `TestDoctorIfaceVPPNameMapEmpty`, `TestFIBVPPNoWriterDoctor`, `TestDoctorFirewallVPPOrphanNAT`, `TestDoctorTrafficVPPOrphan`, `TestDoctorVPPRecoveryRunOnceAndStopped`, `TestDoctorVPPStatsPollingFailure`, `TestFIBVPPRouteFailureAge` |
| Both VPP health rows (`vpp-stats`, `vpp`) explicitly mapped to runtime doctor checks | Operator + architecture documentation | `docs/guide/vpp.md` ("Health rows and doctor checks") and `docs/architecture/doctor-and-health-checks.md` map `vpp-stats` -> `vpp-runtime-stats` (`doctor-vpp-stats`) and `vpp` -> `vpp-api-socket` (`doctor-vpp-unreachable`), `vpp-recovery` (`doctor-vpp-recovery`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Non-VPP doctor sites (`internal/plugins/iface/dhcp`, `internal/component/iface`, `fib/kernel`, `firewall`, `traffic/netlink`) | Outside the VPP first-release slice per Decision C-1 | `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/doctor-coverage-10-forwarding-vpp-2a37fd0d-8dd2-4f6d-9c24-aff913cc985b.md` |
| `./le spec review check` | clean |
| Rounds | 3 (Round 1: 3 ISSUEs + 1 NOTE; Round 2: rev-1..rev-4 resolved, 1 ISSUE rev-5 judge digest + rev-6 NOTE; Round 3: CLEAN, 0 BLOCKER / 0 ISSUE) |
| Reviewer lenses used | `/ze-review` + `/ze-review-spec` + `ze-design-judge` (AC-1..AC-17, Design documents, Security Review Checklist, docs & fragment verification) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| `rev-1` | ISSUE | Stale `health.go -- init` symbol anchor (`health.go` defines `RegisterHealthCheck`, `checkVPPHealth`) | `docs/guide/vpp.md` | Updated anchor to `RegisterHealthCheck, checkVPPHealth` |
| `rev-2` | ISSUE | Fragment used internal symbol `ops.runOnce` and audit phrase `uncovered diagnostic sites` | `website/changes/fragments/doctor-coverage-10-forwarding-vpp.md` | Rewrote in operator prose (`managed VPP crash-loop restarts`, VPP readiness/runtime checks and health-row mappings) |
| `rev-3` | ISSUE | `./le spec design check` flagged ambiguous 2026-11-28 span + missing `docs/architecture/vpp-direct-start.md` and 2026-12-31 `vpp-deployment-reference.md` rows | `plan/release/features/spec-doctor-coverage-10-forwarding-vpp.md` (`## Design documents`) | Disambiguated 2026-11-28 span and added the 4 `agrees` rows |
| `rev-4` | NOTE | `doctor-vpp-stats` table row could mention single-group poll failures beside `ze_vpp_stats_up == 0` | `docs/guide/vpp.md` | Clarified `single-group read failure or ze_vpp_stats_up == 0` |
| `rev-5` | ISSUE | `./le spec design check` needed `ze-design-judge` approval for updated `## Design documents` digest (`6eb14171ae82`, plus new `zig cc` row in `vpp-direct-start.md`) | `plan/release/features/spec-doctor-coverage-10-forwarding-vpp.md` | Independent `ze-design-judge` judged updated design documents (`./le spec design check` exit `0`) |
| `rev-6` | NOTE | `### Documentation Updates` still cited `iface/vpp/health.go -- init` | `plan/release/features/spec-doctor-coverage-10-forwarding-vpp.md` | Updated citation to `iface/vpp/health.go -- RegisterHealthCheck, checkVPPHealth` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/fib/vpp/doctor_no_writer.go`, `internal/plugins/firewall/vpp/nat_doctor_linux.go`, `internal/plugins/traffic/vpp/doctor_linux.go`, `internal/plugins/iface/vpp/doctor_runtime.go` | Yes | `ls -l`: 3701 B, 2383 B, 3100 B, 3692 B |
| `test/plugin/vpp-doctor-coverage-checks.ci` | Yes | `ls -l`: 2481 B (`option=needs-linux`, asserts `fix` on 4 JSON doctor codes) |
| `docs/guide/vpp.md`, `docs/features/interfaces.md`, `docs/architecture/doctor-and-health-checks.md`, `website/changes/fragments/doctor-coverage-10-forwarding-vpp.md` | Yes | `ls -l`: 116564 B, 190016 B, 334607 B, 2580 B |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-15 | New and updated checks declared, registered, and unit-tested | `rg -n "^func Test"` confirms all 11 planned unit tests + `TestDoctorTrafficVPPOrphanPreservesLeftSlotsOnEarlyReconcileFailure` exist in tree; `git show --stat 8c4eb5e769 8db11201c3 d316c8949e` confirms all landed cleanly |
| AC-16, AC-17 | 0 uncovered sites across all 5 VPP packages; `vpp-stats` & `vpp` documented | `./le arch doctor-coverage report`: `internal/component/vpp: 0 uncovered`, `internal/plugins/iface/vpp: 0 uncovered`, zero uncovered lines under `fib/vpp`, `firewall/vpp`, `traffic/vpp`; `./le arch doctor-coverage check`: `doctor-coverage: OK` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze doctor config ... \| json` & runtime `show doctor` wiring | `test/plugin/vpp-doctor-coverage-checks.ci`, `test/plugin/vpp-doctor-hugepages.ci`, `internal/plugins/iface/vpp/doctor_runtime_test.go` (`TestVPPDoctorRuntimeChecksRegistered`), `internal/component/vpp/doctor_dpdk_linux_test.go` (`TestVPPLinuxDoctorChecksRegistered`) | Verified (`TestVPPDoctorRuntimeChecksRegistered`, `TestVPPLinuxDoctorChecksRegistered`, `fib-vpp` `noWriterCheckDecl`, and `test/plugin/vpp-doctor-coverage-checks.ci`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `internal/component/vpp/doctor_recovery.go` (`vppRecoveryDoctorCheck`, `doctor-vpp-recovery`) extended cleanly in `d316c8949e` for `ops.runOnce` and stopped `vpp` without conflicting with `spec-vpp-failure-lifecycle.md` |
| A-2 | confirmed | `internal/plugins/fib/vpp/register.go` + `register_doctor.go` declare `noWriterCheckDecl` (`doctor-fib-vpp-no-writer`) via Stage 1 `sdk.Registration.DoctorChecks` and answer via `OnDoctorCheck` (`TestFIBVPPNoWriterDoctor`) |
| A-3 | confirmed | `nat_doctor_linux.go` (`ze/`/`ze-nat/`) and `traffic/vpp/doctor_linux.go` (`ze/` policers, `0x5a655443` `steerSessionTag` classify tables) ignore untagged objects (`TestDoctorFirewallVPPOrphanNAT`, `TestDoctorTrafficVPPOrphan`) |
| A-4 | confirmed | `checkIfaceVPPDAD` (`doctor_runtime.go`) returns `nil` when `dadActive == true` and stays silent when VPP is stopped/unreachable (`TestDoctorIfaceVPPDADInactive`) |
| A-5 | confirmed | Zero references to post-release `spec-doctor-coverage-10-forwarding` codes in any VPP package; `spec-doctor-coverage-10-forwarding-vpp` closes cleanly with no post-release dependency |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/vpp.md` VPP doctor codes table, DPDK left-bound, `ip6_dad` inactive check, health-row mappings | Verified against `doctor_dpdk_linux.go`, `doctor_recovery.go`, `runtime_stats_doctor.go`, `doctor_runtime.go`, `doctor_no_writer.go`, `route_failure.go`, `nat_doctor_linux.go`, `traffic/vpp/doctor_linux.go`, `iface/vpp/health.go` | Yes |
| `docs/features/interfaces.md` `doctor-iface-vpp-dad-inactive` & `doctor-iface-vpp-name-map-empty` | Verified against `internal/plugins/iface/vpp/doctor_runtime.go` and `register_doctor_codes.go` | Yes |
| `docs/architecture/doctor-and-health-checks.md` VPP checks & health-row mappings (`d316c8949e`) | Verified against commit `d316c8949e` diff | Yes |
| `docs/guide/health-checks.md`, `docs/guide/production-diagnostics.md` (`checked` in news fragment) | Read in full / VPP entries verified against current VPP doctor design; no stale contradiction found | Yes |
| `features/` / `website/` / `docs/comparison.md` / `plan/` citers | `git grep` for the closing spec path returns only the closing spec; `./le doc check retired-commands` and `./le doc check hierarchy` pass; 0 broken links in changed files | Yes |
