# Spec: doctor-coverage-10-forwarding-vpp

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P2 |
| Subsystem | vpp |
| Release reason | VPP is a data plane of the first release beside the Linux kernel (Thomas, 2026-12-31), so ze doctor reports its problems as it does for the kernel |
| RFC gaps | - |
| Depends | **Landed prerequisites (on `HEAD` `b42138f9bf`):** `spec-doctor-coverage-1-audit-and-gate` (commits `ce58dddf53`, `fc96556110`, plus `149497ce12` Stage 1 plugin `DoctorChecks` / `OnDoctorCheck`), `spec-doctor-coverage-12-plugin-infra` (closed in `2aad3e85eb`; landed `CodeDoctorPluginStopped` in `internal/core/diagnostic/codes_plugin_infra.go` and `internal/component/plugin/issuequeue`), and `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`, `458c4b9cd1`). **Active first-release coordination:** `plan/release/fixes/spec-vpp-failure-lifecycle.md` (in-progress; D-10 `vpp-recovery` / `doctor-vpp-recovery` is already landed in `internal/component/vpp/doctor_recovery.go`). **Historical provenance only (not a code dependency, subject to Choice C-1):** `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Doctor reports every problem class of the VPP data plane with its cause and
the command or config statement that clears it, on every surface through
`show doctor`, and every Warn and Error line, report-bus raise, doctor finding,
and health row of the VPP packages names or maps to a doctor code a registered
check declares, so `./le arch doctor-coverage report` counts zero uncovered
sites across the five VPP packages (`internal/component/vpp`,
`internal/plugins/iface/vpp`, `internal/plugins/fib/vpp`,
`internal/plugins/firewall/vpp`, and `internal/plugins/traffic/vpp`).

Reconciliation note (2026-12-31): After the owner ruling moving VPP into the
first release (`3c5ba4d6da`), this skeleton was reconciled against `HEAD`
(`b42138f9bf`), replacing the stale 2026-11-11 inventory counts and
2026-11-28 assumptions, checking every row AC-1..AC-17 against landed code,
removing the inherited dependence on post-release
`plan/post-release/features/spec-doctor-coverage-10-forwarding.md`, and
recording Choices C-1..C-7 for Thomas before design.

Provenance: Originally split from
`plan/post-release/features/spec-doctor-coverage-10-forwarding.md` on
2026-11-28 (its `### VPP` section, AC-5, AC-35, AC-108, the VPP lines of
AC-103, AC-105, and AC-107, and its phases P8 and P9). The "Was" column of the
Acceptance Criteria preserves the source IDs for history. Everything below
the Task is reconciled skeleton intent and open design choices; the design
phase finalizes the checks once Choices C-1..C-7 are resolved.

Constraints already established:

- A check that reports left-behind VPP state counts only what Ze tagged
  (`ze/`); an untagged object is never counted.
- A `runtime` check over state that lives in a plugin which can run forked
  (`fib-vpp`) is declared in that plugin's `sdk.Registration` `DoctorChecks`
  and answered by its `OnDoctorCheck`; a `registry.DoctorCheckDef` cannot carry
  `runtime` (commit `149497ce12`). `fib-vpp` already registers eight Stage 1
  runtime checks this way.
- Every finding sets a plain-word cause in `Message` and places only the
  command or config statement in `Fix` (dropping inline fix instructions from
  `Message`), every check's `Codes` declares every code it emits, and every
  unit test goes red when detection is removed.
- How `doctorcoverage` treats health rows (`internal/le/arch/doctorcoverage/doctorcoverage.go`):
  `StatusHealthRow` is neither counted as `uncovered` (`Covered()` returns
  false, `refused()` returns false) nor refused by `check`; instead `report`
  lists each registered health row under `health row(s)` for manual mapping to
  its doctor check (`vpp-stats` and `vpp`), while `uncovered` counts missing-`Fix`
  doctor findings (`StatusNoFix`) and uncoded or dynamic-code log/report calls
  (`StatusNoCode`, `StatusCodeDynamic`, `StatusCodeNotDoctor`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/forwarding.md` - process boundaries, registration ownership, process-local report bus, and `ze/` object tagging
  -> Constraint: `fib-vpp` can run in its own process, so its runtime checks use Stage 1 `sdk.Registration.DoctorChecks` / `OnDoctorCheck` and never rely on reading the daemon's report bus across processes.
- [x] `internal/component/vpp/README.md` (read) and [ ] `docs/architecture/vpp-host-tuning.md` - VPP component ownership, `ze_vpp` build tag, hugepage/CPU/DPDK host checks, and managed VPP lifecycle
  -> Constraint: any new check or code under `internal/component/vpp` compiles cleanly under both default builds and `!ze_vpp` stubs where gated, and keeps host/Linux sysfs code in `_linux.go` files.
- [ ] `docs/architecture/doctor-and-health-checks.md` - `local` vs `runtime` phases, `Diagnostic.Fix`, and health row mapping
  -> Constraint: one fact takes one doctor code; avoid duplicating already-landed D-10 or `vpp-runtime-stats` codes when closing narrow coverage gaps (Choices C-2..C-5).
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/architecture/traffic/fw-7-traffic-vpp.md`, and `docs/guide/vpp.md` - VPP dataplane ownership rules and operator-facing diagnostic commands
  -> Constraint: orphan checks for NAT44 and traffic policers/classify tables must ignore untagged VPP objects and match the cleanup semantics documented in those guides.
- [x] `plan/release/fixes/spec-vpp-failure-lifecycle.md` - D-10 (`doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`, `doctor-vpp-outside-unit`, `doctor-vpp-not-ours`) and managed VPP lifecycle states
  -> Constraint: coordinate any `internal/component/vpp/` changes with this active first-release spec so recovery diagnostics stay single-coded under `doctor-vpp-recovery`.
- [x] `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` - historical source provenance only (confirmed zero shared code dependencies with the five VPP packages)
  -> Decision: treat as historical provenance rather than an active implementation prerequisite (Choice C-1).

## Dependency Inversion Analysis (First-Release Decoupling)

When `spec-doctor-coverage-10-forwarding-vpp.md` moved from post-release to
`plan/release/features/` on 2026-12-31, its header inherited a `Depends` edge
on post-release `plan/post-release/features/spec-doctor-coverage-10-forwarding.md`.
Checking every prerequisite named there against `HEAD` (`b42138f9bf`) shows
**zero real code dependencies on post-release work**:

1. **`10-forwarding` AC-1 (six renamed report-bus codes):** `iface-errors`,
   `firewall-stale-table`, `firewall-drift`, `fib-sync-failure`, `fib-orphan`,
   and `fib-programming-lag` are kernel and non-VPP forwarding codes. None of
   the five VPP packages emit or read any of them; `fib-vpp` already implemented
   its own `doctor-fib-vpp-route-failed` (`routeFailuresCheckName` =
   `fib-vpp-route-failures`) and `doctor-fib-vpp-stale-route` checks.
2. **`10-forwarding` AC-2, AC-3, and AC-6:** `firewall-domain`/`firewall-irr`
   init checks, the kernel `iface` health row, and `iface`/`policyroute`
   rollback records touch no VPP package.
3. **`10-forwarding` AC-4 (`show interface dhcp-client` status producer):**
   originally cited as needed for AC-2 (`doctor-dhcp-client-dad-unreported`).
   Since `spec-dhcpv6-dad-on-vpp` (`b4da1cec22`, `93dc1db48f`, `458c4b9cd1`)
   landed VPP v26.06 core `ip6_dad` support in `internal/plugins/iface/vpp/dad.go`
   and `query.go` (`info.DADReported = dadActive`), a static check firing on
   `backend vpp` is now a false positive. Replacing AC-2 with a runtime check
   that fires only when VPP `ip6_dad` monitoring is inactive or setup failed
   reads `iface/vpp` state directly and requires nothing from `10-forwarding`
   AC-4.
4. **Landed or first-release prerequisites:** `spec-doctor-coverage-1-audit-and-gate`
   (`ce58dddf53`, `fc96556110`, `149497ce12`), `spec-doctor-coverage-12-plugin-infra`
   (`CodeDoctorPluginStopped` in `internal/core/diagnostic/codes_plugin_infra.go`),
   and `spec-dhcpv6-dad-on-vpp` are already on `HEAD`, while
   `plan/release/fixes/spec-vpp-failure-lifecycle.md` is already a first-release
   spec.

This spec can therefore be decoupled cleanly from
`plan/post-release/features/spec-doctor-coverage-10-forwarding.md` and
self-contained in the first release (Choice C-1).

## Choices for Thomas

| ID | Question | Options | Recommendation |
|----|----------|---------|----------------|
| C-1 | **Post-release dependency (`10-forwarding`)**: Should `spec-doctor-coverage-10-forwarding-vpp.md` keep a dependency on post-release `spec-doctor-coverage-10-forwarding.md`? | **(a)** Decouple completely and keep `10-forwarding` as provenance only (zero shared code dependencies on `HEAD`). **(b)** Keep the dependency and promote `10-forwarding` to first release. | **(a)** Decouple completely; nothing in VPP needs kernel `10-forwarding` work. |
| C-2 | **AC-1 / AC-13 (`doctor-fib-vpp-sync-failure` vs landed `doctor-fib-vpp-route-failed`)**: `fib-vpp` already tracks per-route failures (`routeFailure`) and reports `doctor-fib-vpp-route-failed` in `fib-vpp-route-failures` (also shown by `ze show fib vpp`). Keep that code or rename/duplicate `doctor-fib-vpp-sync-failure`? | **(a)** Keep landed `doctor-fib-vpp-route-failed` (`fib-vpp-route-failures`), optionally add `firstFailed` age tracking on `routeFailure`, and mark AC-1/AC-13 met/superseded under one-fact-one-code. **(b)** Rename to or emit a duplicate `doctor-fib-vpp-sync-failure`. | **(a)** Keep `doctor-fib-vpp-route-failed`; `fib-vpp` can run forked so direct Stage 1 `OnDoctorCheck` reporting is stronger than a process-local report-bus raise. |
| C-3 | **AC-3 (`doctor-vpp-restart-required`)**: Since `vppLifecycle.Install` (`startup_lifecycle.go`) now applies `vpp { }` commits live (in-place telemetry hot-reload or managed VPP restart with rollback), how should AC-3 be resolved? | **(a)** Retire AC-3 as superseded by live transactional `vpp { }` apply. **(b)** Narrow AC-3 strictly to reporting failed candidate rollback (`sdk.RunningConfigLost`) if `doctor-vpp-recovery` does not already surface it. | **(a)** Retire AC-3 (after confirming `doctor-vpp-recovery` already covers failed VPP recovery after rollback). |
| C-4 | **AC-4 (`doctor-vpp-process-restarting` vs D-10 `doctor-vpp-recovery`)**: `spec-vpp-failure-lifecycle` D-10 landed `vpp-recovery` (`doctor-vpp-recovery`) plus `doctor-vpp-process` and sibling lifecycle codes, leaving two narrow gaps: the uncoded `vpp: process exited unexpectedly` line in `vpp.go`'s `ops.runOnce` loop and the case where `interface backend vpp` is configured while the `vpp` component never started (`vpp-recovery` returns nil at `st.state == 0`). How to handle AC-4? | **(a)** Retire separate `doctor-vpp-process-restarting`, map those two narrow gaps under `doctor-vpp-recovery` / `doctor-vpp-process`, and extend `vpp-recovery` for `backend vpp` with non-running `vpp` component. **(b)** Add a distinct `doctor-vpp-process-restarting` code. | **(a)** Use D-10's `doctor-vpp-recovery` (one fact takes one code). |
| C-5 | **AC-5 (`doctor-vpp-stats-down` vs existing `doctor-vpp-stats`)**: `internal/component/vpp/runtime_stats_doctor.go` already declares `vpp-runtime-stats` (`doctor-vpp-stats`), while `telemetry.go` only sets the `statsUp` Prometheus gauge and `vpp-stats` health row needs manual mapping. Extend `doctor-vpp-stats` or add `doctor-vpp-stats-down`? | **(a)** Extend existing `vpp-runtime-stats` / `doctor-vpp-stats` to report `telemetry.go` `statsUp == 0` / disabled telemetry state and map the `vpp-stats` health row to it. **(b)** Add a separate `doctor-vpp-stats-down` code. | **(a)** Extend `doctor-vpp-stats` so stats health row, stats socket failures, and Prometheus stats polling share one code. |
| C-6 | **AC-2 (`doctor-dhcp-client-dad-unreported` after `spec-dhcpv6-dad-on-vpp`)**: VPP v26.06 `ip6_dad` is now active (`dadTracker` sets `DADReported = true` in `ifacevpp`). Where should AC-2 live and when should it fire? | **(a)** Narrow AC-2 to a runtime check in `internal/plugins/iface/vpp` (e.g. checking `dadTracker` inactive / setup failure while DHCPv6 client or IPv6 addresses use VPP, firing only when `ip6_dad` monitoring is actually down) plus updating the outdated kernel-only wording in `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` (`dadUnreported` and `checkDAD` comment). **(b)** Keep a local check in `internal/plugins/iface/dhcp/`. | **(a)** Narrow to runtime VPP `ip6_dad` inactive/failed plus message cleanup; zero dependency on `10-forwarding` AC-4. |
| C-7 | **AC-16 (`vpp plugin failed` and `fib-vpp plugin failed` lines)**: Which code should tag `lg.Error("vpp plugin failed", ...)` in `internal/component/vpp/register.go` and `lg.Error("fib-vpp plugin failed", ...)` in `internal/plugins/fib/vpp/register.go`? | **(a)** Already-landed cross-cutting `diagnostic.CodeDoctorPluginStopped` (`internal/core/diagnostic/codes_plugin_infra.go`). **(b)** Package-local codes (`doctor-vpp-process` and `doctor-fib-vpp-no-writer`). | **(a)** `diagnostic.CodeDoctorPluginStopped`, matching the plugin lifecycle contract from `spec-doctor-coverage-12-plugin-infra`. |

## Current Behavior (MANDATORY)

### Live Doctor-Coverage Census (`HEAD` `b42138f9bf`, 2026-12-31)

Running `./le arch doctor-coverage report` on `HEAD` reports across the whole
repository: `4483 problem site(s): 3125 covered, 1343 uncovered, 15 health
row(s) to map; 863 doctor finding(s), 776 with a Fix; 1019 doctor code(s)
declared`.

Across the five VPP packages, **27 uncovered sites** remain (**12 missing-`Fix`
doctor findings** and **15 uncoded log lines**), plus **2 health rows** to map
by hand (`vpp-stats` and `vpp`):

| Package | Uncovered | Missing-`Fix` Findings | Uncoded Log Lines | Health Rows | Landed / Remaining Notes |
|---------|-----------|------------------------|-------------------|-------------|--------------------------|
| `internal/component/vpp` | 15 | 10 (`doctor_cpu_linux.go`: 4 under `doctor-vpp-cpu-isolation`; `doctor_dpdk_linux.go`: 2 under `doctor-vpp-dpdk`; `doctor_linux.go`: 4 under `doctor-vpp-hugepages`) | 5 (`register.go`: `vpp plugin failed`; `trace_linux.go`: `vpp cli: close failed`; `vpp.go`: `vpp: dpdk unbind failed`, `vpp: process exited unexpectedly`, `vpp: emit event failed`) | 1 (`vpp-stats` in `runtime_stats_doctor.go`) | D-10 (`doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`, `doctor-vpp-unit-*`, `doctor-vpp-bundle-*`, `doctor-vpp-not-ours`, `doctor-vpp-outside-unit`) and `vppLifecycle.Install` already landed |
| `internal/plugins/iface/vpp` | 2 | 2 (`doctor_api.go`: 2 under `doctor-vpp-unreachable`, socket unreachable and socket close; `doctor.go` dropped from 8 on 2026-11-11 to 0) | 0 | 1 (`vpp` in `health.go`) | `dad.go` / `query.go` now report `DADReported = dadActive` via VPP `ip6_dad` |
| `internal/plugins/fib/vpp` | 10 | 0 | 10 (`fibvpp.go`: 8 covering unspecified action, empty prefix, MPLS change with no MPLS backend, flush fallback failed, flush del failed, flush MPLS del failed, flush SRv6 del failed, and no event bus configured; `register.go`: 1 `fib-vpp plugin failed`; `srv6.go`: 1 `SRv6 change but no SRv6 backend configured`) | 0 | 8 Stage 1 runtime checks already registered (`fib-vpp-label-entries`, `fib-vpp-stale-routes`, `fib-vpp-route-failures`, `fib-vpp-refused-routes`, `fib-vpp-srv6`, `fib-vpp-table-id`, `fib-vpp-source-priority`, `fib-vpp-linux-routes`) |
| `internal/plugins/firewall/vpp` | 0 | 0 | 0 | 0 | All log/report sites covered (`doctor-firewall-pending`, `doctor-firewall-vpp-nat-pending`, `doctor-firewall-vpp-nat-reapply`, `doctor-vpp-acl-plugin`, `doctor-vpp-nat-plugin`, `doctor-vpp-firewall-policer-plugin`, `doctor-vpp-process-unidentified`); only AC-11 orphan NAT44 runtime check missing |
| `internal/plugins/traffic/vpp` | 0 | 0 | 0 | 0 | All log/report sites covered (`doctor-vpp-traffic-policer-plugin`); only AC-12 orphan policer/classify runtime check missing |
| **Five VPP packages total** | **27** | **12** | **15** | **2** | Stale 2026-11-11 missing-`Fix` count was 22; now 12 (`doctor.go` 8 and `doctor_api.go` 2 cleared) |

Note on `internal/plugins/iface/dhcp`: `./le arch doctor-coverage report` shows
34 uncovered sites in `internal/plugins/iface/dhcp`, owned by post-release
`spec-doctor-coverage-10-forwarding.md`. The `dadUnreported` Warn in
`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` already carries
`iface.CodeDoctorIfaceStateUnread` (covered), though its message text and
`checkDAD` doc comment still claim VPP never reports DAD outcomes.

### Source Files Inspected (`HEAD` `b42138f9bf`)

- [x] `internal/component/vpp/doctor_recovery.go` - `vpp-recovery` (`doctor-vpp-recovery`), `vpp-start-method` (`doctor-vpp-start-method`), `vpp-port-absent` (`doctor-vpp-port-absent`), D-10 lifecycle recovery check (`setRecoveryDoctorStatus`, `currentRecoveryDoctor`)
- [x] `internal/component/vpp/doctor_dpdk_linux.go`, `doctor_cpu_linux.go`, `doctor_linux.go` - host DPDK/CPU-isolation/hugepage checks; 10 findings still omit `Diagnostic.Fix` (with `doctor_cpu_linux.go` and `doctor_linux.go` embedding fix instructions inside `Message`)
- [x] `internal/component/vpp/runtime_stats_doctor.go` and `telemetry.go` - `vpp-runtime-stats` (`doctor-vpp-stats`), `vpp-stats-per-node-counters` (`doctor-vpp-stats-per-node-counters`), `health.Register("vpp-stats", ...)`, and Prometheus `statsUp` polling
- [x] `internal/component/vpp/startup_lifecycle.go`, `process_peer_doctor.go`, `register_doctor_codes.go`, `register.go`, `vpp.go`, `trace_linux.go` - live transactional `vpp { }` apply (`vppLifecycle.Install`, `newVPPConfigTx`, `runs`, `replace`, `adopt`, `updateActiveStatsSettings`), peer ownership checks (`doctor-vpp-process`, `doctor-vpp-not-ours`, `doctor-vpp-outside-unit`, `doctor-vpp-unit-*`, `doctor-vpp-bundle-*`), and the 5 uncoded log lines in `register.go`, `trace_linux.go`, and `vpp.go`
- [x] `internal/plugins/iface/vpp/health.go`, `doctor_api.go`, `dad.go`, `query.go`, `ifacevpp.go` - `health.RegisterWhen("vpp", ...)`, `vpp-api-socket` (`doctor-vpp-unreachable`, 2 missing-`Fix` findings in `doctor_api.go`), `dadTracker` VPP `ip6_dad` integration (`DADReported = dadActive`), and `readNames` (logs under `iface.CodeDoctorIfaceStateUnread` and clears `namesErr = nil` instead of retaining state for a runtime check)
- [x] `internal/plugins/fib/vpp/register_doctor.go`, `doctor_reply_timeout.go`, `route_failure.go`, `doctor_srv6.go`, `doctor_route.go`, `doctor_label.go`, `doctor_refused.go`, `fibvpp.go`, `mplsentry.go`, `srv6.go`, `register.go` - 8 registered Stage 1 runtime checks including `fib-vpp-route-failures` (`doctor-fib-vpp-route-failed`, reading `f.routeFailures`), `fib-vpp-srv6` (`doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, `doctor-fib-vpp-srv6-former-locator`, reading `f.srv6RestoreErr` and `f.srv6Refusals`), `fib-vpp-stale-routes`, and `fib-vpp-label-entries`, plus 10 uncoded log lines (`fibvpp.go` 8, `register.go` 1, `srv6.go` 1) and `unreachable` writer error passed to `answerDoctorCheck` but ignored for non-`errFibSource` causes
- [x] `internal/plugins/firewall/vpp/nat_read_linux.go`, `nat_events_linux.go`, `backend_linux.go`, `link_hold_linux.go`, `register_doctor_codes.go` - `nat44StaticMappingDump`, `doctor-firewall-vpp-nat-pending`, `doctor-firewall-vpp-nat-reapply`, and `ze/` NAT tag helpers; zero uncovered log lines, no runtime check reporting surviving `ze/` NAT44 static mappings after failed orphan deletion
- [x] `internal/plugins/traffic/vpp/backend_linux.go`, `register_startup.go` - `cleanupStartupOrphans`, `dumpPolicers`, `steerTables`, `leftClassifySlots`; zero uncovered log lines, no runtime check reporting surviving Ze-owned policers or classify tables after reconcile
- [x] `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` - `checkDAD` and `dadUnreported` (logged once under `iface.CodeDoctorIfaceStateUnread` when `!read.DADReported`, with outdated kernel-only wording)
- [x] `internal/core/diagnostic/codes_plugin_infra.go` and `internal/le/arch/doctorcoverage/doctorcoverage.go` - `CodeDoctorPluginStopped` and `StatusHealthRow` handling

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Component doctor registration & metadata | `internal/component/vpp/register_doctor_codes.go` (`init`, `doctorDiagnosticCodes`, `diagnostic.RegisterDoctorCheck`) | Registers `local` and `runtime` checks plus `CodeMeta` descriptions in the core diagnostic registry | Extends: add or extend host/component checks (`vpp-dpdk` left-bound, `vpp-runtime-stats`, `vpp-recovery`) and add `Fix` to existing findings |
| Stage 1 plugin `DoctorChecks` / `OnDoctorCheck` | `internal/plugins/fib/vpp/register_doctor.go`, `register.go` (`DoctorChecks`, `answerDoctorCheck`, `rpc.DoctorCheckDecl`) | Runs 8 `runtime` checks inside `fib-vpp`'s own process so `ze show doctor` reaches them whether `fib-vpp` runs embedded or forked | Extends: add `fib-vpp-no-writer` (and keep `fib-vpp-route-failures` / `fib-vpp-srv6`); no report-bus bridging needed |
| D-10 VPP lifecycle recovery diagnostics | `internal/component/vpp/doctor_recovery.go` (`vpp-recovery`, `doctor-vpp-recovery`, `doctor-vpp-start-method`, `doctor-vpp-port-absent`, `doctor-vpp-not-ours`, `doctor-vpp-outside-unit`, `doctor-vpp-unit-*`, `doctor-vpp-bundle-*`) | Reports VPP start failures, crash-loop restarts, recovery loss, start-method capability errors, and absent DPDK/Ethernet ports | Extends (Choice C-4): cover the uncoded `vpp: process exited unexpectedly` line and `backend vpp` when the `vpp` component never started |
| Live VPP config transaction | `internal/component/vpp/startup_lifecycle.go` (`vppLifecycle.Install`, `newVPPConfigTx`, `runs`, `replace`, `adopt`, `updateActiveStatsSettings`) | Applies `vpp { }` commits live on reload (in-place stats/requirements update or managed VPP restart with rollback; sets `sdk.RunningConfigLost` only on failed rollback) | Replaces AC-3 intent (Choice C-3): removes the need for `doctor-vpp-restart-required` in normal operation |
| VPP runtime stats doctor & health row | `internal/component/vpp/runtime_stats_doctor.go`, `telemetry.go` (`vpp-runtime-stats`, `codeDoctorVPPStats`, `vpp-stats` health row, `statsUp`) | Reports `vpp-stats` report-bus warnings and degraded health probe; `telemetry.go` updates `statsUp` Prometheus gauge without feeding `vpp-runtime-stats` | Extends (Choice C-5): surface `statsUp == 0` / disabled telemetry under `doctor-vpp-stats` and map `vpp-stats` health row |
| `fib-vpp` route failure tracking & doctor check | `internal/plugins/fib/vpp/route_failure.go`, `doctor_reply_timeout.go` (`routeFailure`, `fib-vpp-route-failures`, `doctor-fib-vpp-route-failed`) | Tracks per-`(prefix, table)` route/MPLS failures, clears on success, and reports errors in `ze show fib vpp` and `ze doctor` | Replaces AC-1/AC-13 new code (Choice C-2): already landed under `doctor-fib-vpp-route-failed`; optionally add `firstFailed` age |
| `fib-vpp` SRv6 runtime doctor check | `internal/plugins/fib/vpp/doctor_srv6.go` (`fib-vpp-srv6`, `doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, `doctor-fib-vpp-srv6-former-locator`) | Reports `srv6RestoreErr` ownership restore failure and all steering/locator/store refusals and former-table/former-locator warnings | Does not apply for new check (AC-9 and AC-10 already met); only `srv6.go` uncoded log line needs `doctor-fib-vpp-srv6-refused` |
| VPP IPv6 DAD tracking | `internal/plugins/iface/vpp/dad.go`, `query.go` (`dadTracker`, `vppIP6DAD`, `info.DADReported`) | Monitors VPP v26.06 `ip6_dad` notifications and sets `DADReported = dadActive` on `InterfaceInfo` queries | Extends (Choice C-6): source of truth for whether VPP `ip6_dad` monitoring is active or failed |
| VPP NAT44 dump & tags | `internal/plugins/firewall/vpp/nat_read_linux.go`, `nat_events_linux.go` (`nat44StaticMappingDump`, `doctor-firewall-vpp-nat-*`) | Reads live VPP NAT44 static mappings tagged `ze/` and cleans orphans during startup/reapply | Extends: add AC-11 runtime check for surviving `ze/` NAT44 mappings after failed orphan deletion |
| VPP traffic orphan sweep | `internal/plugins/traffic/vpp/backend_linux.go` (`cleanupStartupOrphans`, `dumpPolicers`, `steerTables`, `leftClassifySlots`) | Sweeps Ze-owned VPP policers and classify tables on reconcile and tracks leftover classify slots | Extends: add AC-12 runtime check reporting surviving Ze-owned policers or classify tables after reconcile |
| Cross-cutting plugin-stopped code | `internal/core/diagnostic/codes_plugin_infra.go` (`CodeDoctorPluginStopped`) | Registered metadata for `doctor-plugin-stopped` across all plugins | Reused (Choice C-7): target code for `vpp plugin failed` and `fib-vpp plugin failed` log lines |
| Doctor coverage static scanner | `internal/le/arch/doctorcoverage/doctorcoverage.go` (`Check`, `Report`, `StatusHealthRow`) | Scans Warn/Error logs, report raises, `diagnostic.Diagnostic` literals (`Fix` non-empty), and health registrations | Verification gate (AC-17): measures `27 -> 0` uncovered sites across the 5 VPP packages and lists the 2 health rows |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor [--json]` locally; `show doctor` on every daemon surface (CLI, REST, gRPC, MCP, SSH, Web).

### Transformation Path
1. **Local checks** (`DoctorPhasePostConfig` and `DoctorPhaseLocal`, e.g., `vpp-dpdk`, `vpp-cpu-isolation`, `vpp-hugepages`): read committed config tree plus host sysfs/PCI/procfs state and emit `diagnostic.Diagnostic` with cause in `Message` and remediation command or config leaf in `Fix`.
2. **Component runtime checks** (`DoctorPhaseRuntime` in `internal/component/vpp`, `vpp-recovery`, `vpp-runtime-stats`, and `iface/vpp` `vpp-api-socket`): read live VPP lifecycle state, telemetry `statsUp` / stats socket state, and VPP interface backend state (`readNames`, `dadTracker`) in the daemon process.
3. **Forked-safe plugin runtime checks** (`fib-vpp` via `sdk.Registration.DoctorChecks` + `OnDoctorCheck`, `firewall/vpp`, `traffic/vpp`): answered directly by the plugin that owns VPP writer state, returning `rpc.DoctorCheckDiagnostic` with non-empty `Fix`.
4. **Health row mapping**: `vpp-stats` (`internal/component/vpp/runtime_stats_doctor.go`) maps to `vpp-runtime-stats` (`doctor-vpp-stats`), and `vpp` (`internal/plugins/iface/vpp/health.go`) maps to `vpp-api-socket` (`doctor-vpp-unreachable`) plus `vpp-recovery` (`doctor-vpp-recovery`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `fib-vpp` to doctor | Stage 1 `sdk.Registration.DoctorChecks`, answered by `OnDoctorCheck` | Yes: 8 landed checks (`fib-vpp-stale-routes`, `fib-vpp-label-entries`, `fib-vpp-route-failures`, `fib-vpp-srv6`, etc.) |
| `vpp` / `iface/vpp` / `firewall/vpp` / `traffic/vpp` to doctor | `diagnostic.RegisterDoctorCheck` and `sdk.Registration` checks | Yes for existing checks; AC-6, AC-7, AC-8, AC-11, AC-12, and runtime AC-2/AC-5 add or extend checks |
| Ze vs external VPP objects | `ze/` tag / Ze FIB source `ze-fib-vpp` filter on VPP dumps | Yes for FIB (`fib-vpp`); enforced for NAT44 (AC-11) and traffic (AC-12) |

### Integration Points
- `diagnostic.RegisterDoctorCheck` and `diagnostic.Register` in `internal/component/vpp`, `internal/plugins/iface/vpp`, `internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp`.
- `sdk.Registration.DoctorChecks` and `OnDoctorCheck` in `internal/plugins/fib/vpp`.

## Risks & Assumptions

### Assumptions
- **A-1 (Landed D-10 semantics remain stable):** `doctor-vpp-recovery` in `internal/component/vpp/doctor_recovery.go` stays the canonical code for VPP startup/restart recovery failures, so AC-4 extends or reuses it rather than duplicating codes (Choice C-4).
- **A-2 (`fib-vpp` process isolation):** `fib-vpp` may run either in-process or forked, so any new `fib-vpp` runtime check (such as `fib-vpp-no-writer`, AC-8) uses `sdk.Registration.DoctorChecks` / `OnDoctorCheck` rather than expecting the daemon to read `fib-vpp`'s report bus directly.
- **A-3 (`ze/` ownership invariant):** Untagged VPP NAT44 static mappings, policers, and classify tables belong to the operator or external tools and are never flagged as Ze orphans in AC-11 or AC-12.
- **A-4 (VPP `ip6_dad` is active by default):** Because `spec-dhcpv6-dad-on-vpp` landed active `ip6_dad` tracking in `internal/plugins/iface/vpp/dad.go`, a DHCPv6 client on `backend vpp` performs DAD normally unless VPP `ip6_dad` monitoring itself is inactive or failed (Choice C-6).

### Risks
- **R-1 (File contention with `plan/release/fixes/spec-vpp-failure-lifecycle.md`):** That active spec edits `internal/component/vpp/` (`Status: in-progress`). Implementation in `internal/component/vpp/` must wait until its `vpp` file claims are clear and re-run `./le arch doctor-coverage report` afterwards in case it adds or changes log/finding sites.
- **R-2 (`vpp-recovery` vs legacy `ops.runOnce` loop):** In `internal/component/vpp/vpp.go`, the legacy `ops.runOnce` loop logs `"vpp: process exited unexpectedly"` without updating `setRecoveryDoctorStatus`. Mapping only the log code without updating recovery state would leave `vpp-recovery` silent on `ops.runOnce` restarts.
- **R-3 (`Fix` extraction breaking existing unit tests):** Extracting inline remediation text out of `Message` into `Diagnostic.Fix` in `doctor_cpu_linux.go` and `doctor_linux.go` may require updating existing message substring assertions in `internal/component/vpp/*_test.go` (under D-4 judgment if assertions checked inline fix strings).
- **R-4 (False positives during teardown/degraded VPP):** Checks reading live VPP dumps (`iface/vpp` name map AC-7, `firewall/vpp` AC-11, `traffic/vpp` AC-12) must remain silent when VPP itself is unreachable or cleanly stopped so `doctor-vpp-unreachable` / `doctor-vpp-recovery` is not drowned in secondary errors.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `show doctor` with `fib-vpp` and no writer | -> | `fib-vpp-no-writer` check (`doctor-fib-vpp-no-writer`) | `TestFIBVPPNoWriterDoctor` |
| `ze doctor` with DPDK NIC left bound to `vfio-pci` while VPP stopped | -> | `vpp-dpdk` (`doctor-vpp-dpdk-left-bound`) | `TestDoctorVPPDPDKLeftBound` |
| `show doctor` with `iface/vpp` empty name map or inactive `ip6_dad` | -> | `iface/vpp` runtime checks | `TestDoctorIfaceVPPNameMapEmpty`, `TestDoctorIfaceVPPDADInactive` |
| `show doctor` with surviving `ze/` NAT44 or traffic orphans | -> | `firewall/vpp` / `traffic/vpp` runtime checks | `TestDoctorFirewallVPPOrphanNAT`, `TestDoctorTrafficVPPOrphan` |

## Acceptance Criteria

| AC ID | Was | `HEAD` Status (`b42138f9bf`) | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-----|------------------------------|-------------------|-------------------|-----------------------------|
| AC-1 | AC-5 | **Substantially met / Choice C-2** | `fib-vpp` fails to add, replace, or delete a route or MPLS route | Landed on `HEAD`: `fib-vpp` already records per-`(prefix, table)` route/MPLS failures in `f.routeFailures` (`internal/plugins/fib/vpp/route_failure.go`: `noteOutcomeLocked`, `failRestLocked`, `connectionLostLocked`), clears on later success, codes add/del/MPLS failure logs under `codeRouteFailed` (`doctor-fib-vpp-route-failed`), and exposes them in `ze show fib vpp`. Residual delta: `routeFailure` does not store `firstFailed` age or duplicate a `doctor-fib-vpp-sync-failure` report-bus code (Choice C-2 recommends keeping landed `doctor-fib-vpp-route-failed`) | None: AC-13 reads this state |
| AC-2 | AC-35 | **Narrowed / Choice C-6** | Original: `backend vpp` with a DHCPv6 client. Reconciled (`spec-dhcpv6-dad-on-vpp`): VPP v26.06 core `ip6_dad` monitoring (`dadTracker` in `internal/plugins/iface/vpp/dad.go`) is inactive or failed when IPv6 addresses / DHCPv6 client run on `backend vpp` | Static local warning on `backend vpp` + DHCPv6 client would now be a false positive (`query.go` sets `DADReported = dadActive`). Under Choice C-6 (a), add a runtime check in `internal/plugins/iface/vpp` firing only when `ip6_dad` is inactive or setup failed while VPP interfaces require DAD, and update the stale kernel-only wording and `checkDAD` comment in `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` (`dadUnreported`) | None once `ip6_dad` runtime state is checked directly |
| AC-3 | AC-89 | **Superseded / Choice C-3** | `vpp { }` config changed and not yet in effect | Landed `vppLifecycle.Install` (`internal/component/vpp/startup_lifecycle.go`) applies `vpp { }` commits transactionally on reload (in-place telemetry hot-reload or managed VPP restart with rollback, using `sdk.RunningConfigLost` only on failed restoration). Choice C-3 proposes retiring AC-3 as superseded | Choice C-3 decides full retirement vs failed-rollback edge check |
| AC-4 | AC-90 | **Largely met (D-10) / Choice C-4** | VPP process failed to start, keeps restarting, or `interface backend vpp` is configured while the `vpp` component never started | Landed on `HEAD`: `spec-vpp-failure-lifecycle` D-10 (`internal/component/vpp/doctor_recovery.go`) landed `vpp-recovery` (`doctor-vpp-recovery`), `doctor-vpp-start-method`, `doctor-vpp-unit-missing`, `doctor-vpp-unit-control`, `doctor-vpp-bundle-*`, `doctor-vpp-not-ours`, `doctor-vpp-outside-unit`, and `doctor-vpp-process`. Residual gaps: uncoded `vpp: process exited unexpectedly` in `vpp.go`'s `ops.runOnce` loop and `vpp-recovery` returning nil when `st.state == 0` under `backend vpp` (Choice C-4 folds both into `doctor-vpp-recovery`) | One fact takes one code: do not duplicate `doctor-vpp-recovery` with a second code if Choice C-4 (a) is chosen |
| AC-5 | AC-91 | **Partially met / Choice C-5** | VPP stats unavailable (stats socket unreachable, telemetry polls failing (`statsUp == 0`), or telemetry disabled) | Landed `vpp-runtime-stats` (`doctor-vpp-stats`, `internal/component/vpp/runtime_stats_doctor.go`) and `vpp-stats-per-node-counters` handle stats-segment report warnings and config mismatch. Residual gap: extend `vpp-runtime-stats` (`doctor-vpp-stats`, Choice C-5) to surface `telemetry.go` `statsUp == 0` / telemetry-disabled state and document mapping of the `vpp-stats` health row | Telemetry disabled by config names the leaf that enables it |
| AC-6 | AC-92 | **Open** | Configured `dpdk interface` NICs remain bound to `vfio-pci` while VPP is not running (including unbind failure) | `vpp-dpdk` (`internal/component/vpp/doctor_dpdk_linux.go`) gains `doctor-vpp-dpdk-left-bound` (warning, local) naming PCI address and bound driver, with `Fix` naming the unbind/restart action; `vpp.go` `"vpp: dpdk unbind failed"` is coded consistently | None |
| AC-7 | AC-93 | **Open** | VPP backend interface name map failed to populate or stayed empty while interfaces are configured | `ifacevpp.go` retains the `readNames` failure or empty-map condition instead of discarding `b.namesErr = nil`, and a runtime check in `internal/plugins/iface/vpp` reports `doctor-iface-vpp-name-map-empty` (error) with `Fix` | Silent while VPP itself is unreachable (`doctor-vpp-unreachable`) |
| AC-8 | AC-94 | **Open (partially wired)** | `fib-vpp` has no writer (no connector, channel open failed, lifecycle event lost, or no event bus) while VPP itself is reachable | `internal/plugins/fib/vpp/register.go` already retains `unreachable` and passes it to `answerDoctorCheck`, and `fib-vpp` registers `fib-vpp-no-writer` (`doctor-fib-vpp-no-writer`, error, runtime Stage 1 `DoctorChecks`) reporting non-`errFibSource` writer causes; `fibvpp.go` `"fib-vpp: no event bus configured"` carries `doctor-fib-vpp-no-writer` | VPP socket unreachable itself stays `doctor-vpp-unreachable` |
| AC-9 | AC-95 | **Met on `HEAD`** | SRv6 ownership state cannot be restored | Met by `fib-vpp-srv6` (`internal/plugins/fib/vpp/doctor_srv6.go`), which declares `doctor-fib-vpp-srv6-refused` (error, runtime Stage 1) and reports `f.srv6RestoreErr` from `reconciliationFailedLocked`. This spec builds no second declaration | None |
| AC-10 | AC-96 | **Met on `HEAD`** | SRv6 steering or locator differs from the selection (steer/fallback failure, locator missing/exhausted, former table/locator remaining) | Met by `fib-vpp-srv6` (`internal/plugins/fib/vpp/doctor_srv6.go`), declaring `doctor-fib-vpp-srv6-refused`, `doctor-fib-vpp-srv6-former-table`, and `doctor-fib-vpp-srv6-former-locator`. Only the 1 uncoded `"SRv6 change but no SRv6 backend configured"` warning in `srv6.go` remains under AC-16 (`doctor-fib-vpp-srv6-refused`) | None |
| AC-11 | AC-97 | **Open** | A Ze-tagged (`ze/`) NAT44 static mapping remains in VPP after an orphan delete failed | A runtime check in `internal/plugins/firewall/vpp` reads `nat44StaticMappingDump` / retained orphan delete state and reports `doctor-firewall-vpp-orphan-nat` (warning) with `Fix` | Untagged NAT44 mappings are never counted |
| AC-12 | AC-98 | **Open** | A stale Ze-owned policer or classify table remains in VPP after a reconcile | A runtime check in `internal/plugins/traffic/vpp` reads retained/live policer and classify dump state from `cleanupStartupOrphans` / `leftClassifySlots` and reports `doctor-traffic-vpp-orphan` (warning) with `Fix` | Untagged policers or classify tables are never counted |
| AC-13 | AC-99 | **Met on `HEAD` under Choice C-2** | AC-1's pending record holds a route or MPLS route not in VPP | Met on `HEAD` by `fib-vpp-route-failures` (`internal/plugins/fib/vpp/doctor_reply_timeout.go`) declaring `doctor-fib-vpp-route-failed`, reporting each failed/pending route with reason and `Fix`. Adding `firstFailed` age or aligning wording depends on Choice C-2 | None |
| AC-14 | AC-108 | **Met (2026-11-11)** | The selected data plane is VPP and a label source (LDP, RSVP-TE) has `(mpls-fib, entry)` entries | Met (`01250d9b63`, verified intact on `HEAD`): `fib-vpp` consumes `(mpls-fib, entry)` (`register.go`, `mplsentry.go`), label sources declare `ldp-label-entries` / `rsvp-te-label-entries` (`mplsfib.CodeDoctorNoWriter`), and `fib-vpp-label-entries` (`doctor_label.go`) declares `doctor-fib-vpp-mpls-path-mtu` and `doctor-fib-vpp-mpls-stale-label`. No second declaration | None |
| AC-15 | AC-110 | **Met (2026-11-12)** | Stale `ze-fib-vpp` routes left in VPP, IP tables unreadable, or VPP refusing the FIB source | Met (`b1d5f8aabf`, verified intact on `HEAD`): `fib-vpp-stale-routes` (`internal/plugins/fib/vpp/doctor_route.go`) declares `doctor-fib-vpp-stale-route` via Stage 1 `DoctorChecks` | VPP unreachable is `doctor-vpp-unreachable`, not this code |
| AC-16 | AC-103, AC-105, AC-107 (VPP slice) | **Open (live counts updated)** | Remaining uncovered sites across the 5 VPP packages on `HEAD` (`b42138f9bf`): **12 missing-`Fix` findings** (`vpp/doctor_cpu_linux.go` 4, `vpp/doctor_dpdk_linux.go` 2, `vpp/doctor_linux.go` 4, `iface/vpp/doctor_api.go` 2), **15 uncoded log lines** (`vpp/register.go` 1, `vpp/trace_linux.go` 1, `vpp/vpp.go` 3, `fib/vpp/fibvpp.go` 8, `fib/vpp/register.go` 1, `fib/vpp/srv6.go` 1), and **2 health rows** (`vpp-stats`, `vpp`) | Set `Fix` on all 12 missing-`Fix` findings (moving inline fix instructions from `Message` into `Fix` in `doctor_cpu_linux.go` and `doctor_linux.go`); assign declared doctor codes to all 15 uncoded log lines (`CodeDoctorPluginStopped` for the two `plugin failed` lines per Choice C-7, `doctor-vpp-recovery` / `doctor-vpp-process` / `doctor-vpp-dpdk-left-bound` / `doctor-vpp-stats` in `vpp`, `doctor-fib-vpp-route-failed` / `doctor-fib-vpp-mpls-no-writer` / `doctor-fib-vpp-no-writer` / `doctor-fib-vpp-srv6-refused` in `fib/vpp`); record the manual health-row mappings for `vpp-stats` (`vpp-runtime-stats`) and `vpp` (`vpp-api-socket` + `vpp-recovery`) | None: a finding with no `Fix` or a Warn/Error with no code is refused by `doctorcoverage` |
| AC-17 | AC-106 (VPP slice) | **Open** | `./le arch doctor-coverage report` and `./le arch doctor-coverage check` | Reports `0 uncovered` across all 5 VPP packages (`internal/component/vpp`, `internal/plugins/iface/vpp`, `internal/plugins/fib/vpp`, `internal/plugins/firewall/vpp`, `internal/plugins/traffic/vpp`) and explicitly accounts for the 2 health rows (`vpp-stats`, `vpp`) | Pre-existing non-VPP uncovered sites outside these 5 packages remain owned by post-release specs |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestDoctorVPPDPDKLeftBound` | `internal/component/vpp/doctor_dpdk_linux_test.go` | AC-6 (`doctor-vpp-dpdk-left-bound`) | Pending |
| `TestDoctorVPPStatsDown` / `TestDoctorVPPStats` | `internal/component/vpp/runtime_stats_doctor_test.go` | AC-5 (`statsUp == 0` / disabled telemetry under `doctor-vpp-stats`, Choice C-5) | Pending |
| `TestDoctorVPPRecoveryBackendVPPStopped` | `internal/component/vpp/doctor_recovery_test.go` | AC-4 (`ops.runOnce` exit and `backend vpp` with `vpp` never started, Choice C-4) | Pending |
| `TestDoctorVPPFindingsHaveFix` | `internal/component/vpp/doctor_linux_test.go` | AC-16 (all CPU/DPDK/hugepage findings set non-empty `Fix` cleanly) | Pending |
| `TestDoctorIfaceVPPNameMapEmpty` | `internal/plugins/iface/vpp/doctor_test.go` | AC-7 (`doctor-iface-vpp-name-map-empty`) and AC-16 `doctor_api.go` `Fix` | Pending |
| `TestDoctorIfaceVPPDADInactive` | `internal/plugins/iface/vpp/dad_doctor_test.go` | AC-2 (fires only when VPP `ip6_dad` is inactive or failed, Choice C-6) | Pending |
| `TestFIBVPPNoWriterDoctor` | `internal/plugins/fib/vpp/doctor_test.go` | AC-8 (`doctor-fib-vpp-no-writer`) | Pending |
| `TestFIBVPPRouteFailureAge` (if Choice C-2 adds age) | `internal/plugins/fib/vpp/doctor_test.go` | AC-1 / AC-13 (`doctor-fib-vpp-route-failed`, Choice C-2) | Conditional on C-2 |
| `TestDoctorFirewallVPPOrphanNAT` | `internal/plugins/firewall/vpp/nat_doctor_linux_test.go` | AC-11 (`doctor-firewall-vpp-orphan-nat`, ignores untagged mappings) | Pending |
| `TestDoctorTrafficVPPOrphan` | `internal/plugins/traffic/vpp/doctor_linux_test.go` | AC-12 (`doctor-traffic-vpp-orphan`, ignores untagged objects) | Pending |
| Already landed suite (`fib-vpp` SRv6, label entries, stale routes, route failures) | `internal/plugins/fib/vpp/*_test.go` | AC-9, AC-10, AC-13, AC-14, AC-15 | Passing on `HEAD` |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| NAT44 / traffic orphan threshold (`ze/` tagged items) | 0 vs >= 1 leftover `ze/` item | 0 leftover `ze/` objects (no finding) | N/A (untagged VPP items ignored at any count) | >= 1 leftover `ze/` object triggers warning |
| `vpp-stats` `statsUp` gauge (Choice C-5) | 0 or 1 | 1 (healthy) | 0 triggers warning after startup grace window | N/A |

## Files to Modify (After Design Approval & Choices C-1..C-7)

- `internal/component/vpp/` - AC-4 (Choice C-4), AC-5 (Choice C-5), AC-6 (`doctor-vpp-dpdk-left-bound`), AC-16 (`Fix` on 10 findings + 5 uncoded log lines)
- `internal/plugins/iface/vpp/` - AC-2 (Choice C-6, if runtime check placed in `iface/vpp`), AC-7 (`doctor-iface-vpp-name-map-empty`), AC-16 (`Fix` on 2 `doctor_api.go` findings)
- `internal/plugins/iface/dhcp/` - AC-2 wording cleanup in `dhcp_v6_attach_linux.go` (`dadUnreported`, `checkDAD` comment) per Choice C-6
- `internal/plugins/fib/vpp/` - AC-1/AC-13 age delta if Choice C-2 requires it, AC-8 (`fib-vpp-no-writer`), AC-16 (10 uncoded log lines in `fibvpp.go`, `register.go`, `srv6.go`)
- `internal/plugins/firewall/vpp/` - AC-11 (`doctor-firewall-vpp-orphan-nat`)
- `internal/plugins/traffic/vpp/` - AC-12 (`doctor-traffic-vpp-orphan`)
- `docs/guide/vpp.md` and `docs/architecture/doctor-and-health-checks.md` - document the new/reconciled VPP doctor codes and health-row mappings (`vpp-stats`, `vpp`)

## Implementation Steps (Proposed; Finalized at Design Phase)

| Phase | Owns | Covers | Runs with |
|-------|------|--------|-----------|
| P8 VPP component & `iface/vpp` | DPDK left-bound, stats polling (`C-5`), recovery gaps (`C-4`), name map empty, runtime VPP `ip6_dad` inactive (`C-6`), and `Fix` on the 12 findings | AC-2..AC-7, AC-16 (part) | P9 |
| P9 `fib-vpp` & VPP dataplane backends | `fib-vpp-no-writer`, route-failure age (`C-2`), firewall NAT44 orphans, traffic policer/classify orphans | AC-1/AC-13 (`C-2`), AC-8, AC-11, AC-12 | P8 |
| P10 Uncoded lines, health-row docs & coverage gate | Tag remaining 15 uncoded log lines, update `docs/guide/vpp.md`, verify `0 uncovered` across all 5 VPP packages via `./le arch doctor-coverage report` | AC-16, AC-17 | After P8 and P9 |

The phase names P8, P9, and P10 are preserved from the provenance spec for history.

## Checklist

### TDD
- [ ] Choices C-1..C-7 answered and design finalized
- [ ] Tests written
- [ ] Tests FAIL
- [ ] Tests PASS
- [ ] Scoped runs: `./le test unit pkg path ./internal/component/vpp/...`, `./le test unit pkg path ./internal/plugins/iface/vpp/...`, `./le test unit pkg path ./internal/plugins/fib/vpp/...`, `./le test unit pkg path ./internal/plugins/firewall/vpp/...`, `./le test unit pkg path ./internal/plugins/traffic/vpp/...`, and `./le arch doctor-coverage report` showing `0 uncovered` across all five VPP packages
