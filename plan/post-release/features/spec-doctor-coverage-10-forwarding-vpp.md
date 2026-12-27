# Spec: doctor-coverage-10-forwarding-vpp

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | `ai/META-DECISIONS.md` (Goal and scope): VPP is post-release, because there is not the time to finish it before the first release, and no VPP work holds that release (Thomas, 2026-11-28, voice-transcribed: "VPP is for post-release", then "yes we do not have the time to complete VPP before the release"). These are the VPP doctor classes of `plan/post-release/features/spec-doctor-coverage-10-forwarding.md`, which keeps its kernel classes in the release |
| RFC gaps | - |
| Depends | `plan/post-release/features/spec-doctor-coverage-10-forwarding.md`: its renamed report codes (AC-1) and its shared mechanisms land first, and its Required Reading, Existing Mechanisms, Data Flow and Risks hold for these rows too |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Doctor reports every problem class of the VPP data plane with its cause and
the command that fixes it, on every surface through `show doctor`, and every
Warn and Error line, report-bus raise and health row of the VPP packages names
a doctor code a registered check declares, so `./le arch doctor-coverage
report` counts them covered. The packages are `internal/component/vpp`,
`internal/plugins/iface/vpp`, `internal/plugins/fib/vpp`,
`internal/plugins/firewall/vpp` and `internal/plugins/traffic/vpp`, 11 gap rows
of the A9 slice of the doctor problem inventory.

Source: `plan/post-release/features/spec-doctor-coverage-10-forwarding.md`, which
held these rows until the owner's ruling of 2026-11-28 that VPP is
post-release. Its `### VPP` section, its AC-5, AC-35 and AC-108, the VPP lines
of its AC-103, AC-105 and AC-107, its phases P8 and P9, and their tests, wiring
row and files moved here. The "Was" column of the Acceptance Criteria keeps
the source's id, so the history stays traceable. Everything below the Task is
carried from the source as captured intent; the design phase rewrites it.

Constraints carried from the source, already known:

- A check that reports left-behind VPP state counts only what Ze tagged
  (`ze/`); an untagged object is never counted (source R-2).
- A `runtime` check over state that lives in a plugin which can run forked
  (fib-vpp) is declared in that plugin's `sdk.Registration` `DoctorChecks` and
  answered by its `OnDoctorCheck`; a `registry.DoctorCheckDef` cannot carry
  `runtime` (commit 149497ce12). fib-vpp's `fib-vpp-stale-routes` and
  `fib-vpp-label-entries` already take that route.
- Every row: the message states the cause in plain words, `fix` holds the
  command alone, the unit test goes red when the detection is removed, and
  the check's `Codes` declares every code it emits.
- The `vpp` health row keeps its healthy and degraded meaning.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/forwarding.md` - the process boundary, ownership by the `ze/` tag, the report bus is process-local
- [ ] `docs/architecture/doctor-and-health-checks.md` - phases, owners, the `runtime` phase
- [ ] `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` - the source: its Required Reading, Existing Mechanisms, Data Flow and Risks

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/fib/vpp/doctor_route.go` - `fib-vpp-stale-routes`, a runtime check fib-vpp answers through its own doctor callback (AC-15)
- [ ] `internal/plugins/fib/vpp/doctor_label.go` - `fib-vpp-label-entries`, the same route, path MTU and stale labels (AC-14)
- [ ] `internal/plugins/fib/vpp/register.go` - `subscribeFibVPPLabels` consumes `(mpls-fib, entry)` beside `subscribeFibVPP` for best changes
- [ ] `internal/plugins/fib/vpp/mplsentry.go` - `handleMPLSEntry` programs and acknowledges each label batch

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor [--json]` locally; `show doctor` on every daemon surface

### Transformation Path
1. As in the source: local checks read config plus host state, runtime checks read the owner's live state in the daemon or in fib-vpp's own process

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| fib-vpp to doctor | Stage 1 `DoctorChecks`, answered by `OnDoctorCheck` | Yes: `fib-vpp-stale-routes`, `fib-vpp-label-entries` |

### Integration Points
- `diagnostic.RegisterDoctorCheck` in `internal/component/vpp`; the `sdk.Registration` `DoctorChecks` of fib-vpp

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show doctor` with fib-vpp and no VPP | → | fib-vpp writer check | `TestFIBVPPNoWriterDoctor` |

## Acceptance Criteria

| AC ID | Was | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-----|-------------------|-------------------|-----------------------------|
| AC-1 | AC-5 | fib-vpp fails to add, replace or delete a route or MPLS route | fib-vpp keeps a pending record per prefix (first failure time, last error) as fib-kernel does, and raises `doctor-fib-vpp-sync-failure` on the report bus; a later success clears it | none: AC-13 has no state to read without it |
| AC-2 | AC-35 | `backend vpp` with a DHCPv6 client (VPP reports no DAD outcome) | `doctor-dhcp-client-dad-unreported` (warning, local) saying a duplicate lease address cannot be detected on this backend | none. Reconciled with `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`, `458c4b9cd1`), which enables VPP v26.06 core `ip6_dad` and reports `DADReported: true` while monitoring is active (keeping `DADReported: false` only when VPP DAD monitoring is inactive or setup failed) |
| AC-3 | AC-89 | `vpp { }` config changed and is not in effect until restart | `doctor-vpp-restart-required` (warning, runtime) comparing running `settings` with the committed vpp config; fix names the restart command | none |
| AC-4 | AC-90 | The VPP process failed to start or keeps exiting (manager failed, DPDK bind, startup conf, connect; restart backoff), including the "vpp component not running" half of the `vpp` health row | `doctor-vpp-process-restarting` (error, runtime) with the last `runOnce` error, restart count and backoff | none. To reconcile at design with `plan/post-release/features/spec-vpp-failure-lifecycle.md` D-10, whose `vpp-recovery` check and `doctor-vpp-recovery` code report a loss in recovery: one fact takes one code |
| AC-5 | AC-91 | VPP stats unavailable (telemetry disabled or polls failing) | `doctor-vpp-stats-down` (warning, runtime) from `statsUp` and the stats connection | telemetry disabled by config names the leaf that enables it |
| AC-6 | AC-92 | Configured `dpdk interface` NICs still bound to vfio while VPP is not running | `vpp-dpdk` gains `doctor-vpp-dpdk-left-bound` (warning, local) naming PCI address and driver | none |
| AC-7 | AC-93 | The VPP backend name map was never populated, so DPDK interfaces are unknown to Ze | `doctor-iface-vpp-name-map-empty` (error, runtime) | none |
| AC-8 | AC-94 | fib-vpp has no writer (no connector, channel will not open, lifecycle event lost) | `doctor-fib-vpp-no-writer` (error, runtime) with the held `unreachable` cause | the socket itself down is `doctor-vpp-unreachable` |
| AC-9 | AC-95 | SRv6 ownership state cannot be restored | `doctor-fib-vpp-srv6-ownership` (error, runtime) with the restore error | none |
| AC-10 | AC-96 | SRv6 steering differs from the selection (steer add or delete, fallback replace or cleanup, checkpoint failed) | `doctor-fib-vpp-srv6-steer` (error, runtime) naming SID and error | none |
| AC-11 | AC-97 | A Ze-tagged (`ze/`) NAT44 static mapping remains in VPP after an orphan delete failed | `doctor-firewall-vpp-orphan-nat` (warning, runtime) from `nat44StaticMappingDump` | untagged mappings are never counted |
| AC-12 | AC-98 | A stale Ze policer or classify table remains in VPP after a reconcile | `doctor-traffic-vpp-orphan` (warning, runtime) from the policer and classify dumps | untagged objects are never counted |
| AC-13 | AC-99 | AC-1's pending record holds a route or MPLS route not in VPP | a `runtime` fib-vpp check declares `doctor-fib-vpp-sync-failure`, naming prefix, error and age | none |
| AC-14 | AC-108 | The selected data plane is VPP and a label source (LDP, RSVP-TE) has `(mpls-fib, entry)` entries | `doctor-fib-mpls-no-writer` (error, runtime) names an entry no writer acknowledged. -> Met (2026-11-11) by `spec-fib-depth` Phase 13 (commit 01250d9b63): fib-vpp consumes the entries (`subscribeFibVPPLabels`, `internal/plugins/fib/vpp/register.go`; `internal/plugins/fib/vpp/mplsentry.go`), the label sources declare `NeedsDataPlane` and no longer load fib-kernel, and the code (`mplsfib.CodeDoctorNoWriter`) is declared by the label sources' runtime checks `ldp-label-entries` and `rsvp-te-label-entries`; fib-vpp logs its refusal lines under it, and its own `fib-vpp-label-entries` check (`internal/plugins/fib/vpp/doctor_label.go`) declares `doctor-fib-vpp-mpls-path-mtu` and `doctor-fib-vpp-mpls-stale-label`. The source row's condition, that only fib-kernel consumes the entries and fib-vpp subscribes to system-RIB best changes alone, was stale; journal row `guard-added-to-one-half-of-a-pair.md` (2026-11-11) is marked fixed. This spec builds no second declaration | none |
| AC-15 | AC-110 | An IP route or labeled push a previous fib-vpp writer left in VPP under fib-vpp's FIB source `ze-fib-vpp` that the writer-open sweep could not remove, VPP's IP tables unreadable at writer open, or VPP refusing the FIB source | fib-vpp `runtime` check `fib-vpp-stale-routes` (Stage 1 `DoctorChecks`, answered by fib-vpp's doctor callback) reports `doctor-fib-vpp-stale-route` (error) naming prefix, IP table and VPP's error, fix `ze signal restart`. -> Met (2026-11-12) by commit b1d5f8aabf (`internal/plugins/fib/vpp/doctor_route.go`, `routesource.go`), declared by `spec-fib-depth` (backend parity); this spec builds no second declaration | VPP unreachable is `doctor-vpp-unreachable`, not this code |
| AC-16 | the VPP lines of AC-103, AC-105, AC-107 | The fib-vpp producer BUG paths and no-event-bus lines (source AC-103); the fib-vpp flush-on-stop lines (5) and the teardown close lines of the VPP packages (source AC-105); the doctor findings of the VPP packages that set no `Fix`, 22 on 2026-11-11: `vpp/doctor_linux.go` 4, `vpp/doctor_cpu_linux.go` 4, `vpp/doctor_dpdk_linux.go` 2, `plugins/iface/vpp/doctor.go` 8, `plugins/iface/vpp/doctor_api.go` 4 (source AC-107) | the BUG and no-bus lines carry `doctor-fib-vpp-sync-failure`, `doctor-fib-vpp-srv6-steer` or `doctor-fib-vpp-no-writer`; the flush-on-stop lines carry `doctor-fib-vpp-sync-failure` and the teardown lines `doctor-vpp-stats-down` or `doctor-fib-vpp-no-writer`; each finding sets `Fix` to the command or config statement that clears it, and a message that spells its fix inline drops that text | none: a finding with no `Fix` is an uncovered site |
| AC-17 | AC-106, for these packages | `./le arch doctor-coverage report` after every phase | every site under the five VPP packages is covered, each by a code a registered check declares | none |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestFIBVPPPendingRecord` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-1 | |
| `TestDoctorDHCPClientDADUnreported` | `internal/plugins/iface/dhcp/doctor_test.go` | AC-2 (the source's `TestDoctorDHCPClient<Class>` covered it beside the kernel classes) | |
| `TestDoctorVPP<Class>` | `internal/component/vpp/doctor_test.go` | AC-3..AC-6 | |
| `TestFIBVPPNoWriterDoctor` and siblings | `internal/plugins/fib/vpp/doctor_test.go` | AC-8..AC-10, AC-13 | |

The source named no test for AC-7, AC-11 and AC-12; the design names one for each.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| fib-vpp pending age | 0 to `fibLagTimeout` | `fibLagTimeout` minus 1 s (sync-failure only) | N/A | `fibLagTimeout` (lag reported) |

## Files to Modify
- `internal/component/vpp/` - AC-3..AC-6, AC-16
- `internal/plugins/iface/vpp/` - AC-7, AC-16
- `internal/plugins/fib/vpp/` - AC-1, AC-8..AC-10, AC-13, AC-16
- `internal/plugins/firewall/vpp/` - AC-11
- `internal/plugins/traffic/vpp/` - AC-12
- `internal/plugins/iface/dhcp/` - AC-2
- `docs/guide/vpp.md` - the new VPP doctor rows

## Implementation Steps

| Phase | Owns | Covers | Runs with |
|-------|------|--------|-----------|
| P8 VPP component | restart required, process restarting, stats, dpdk left bound, name map | AC-3..AC-7 | ∥ P9 |
| P9 fib-vpp and VPP backends | pending record, no writer, SRv6 ownership and steer, sync check, NAT and traffic orphans | AC-1, AC-8..AC-13 | ∥ P8 |
| P10 lines, findings, proof | the VPP lines and findings, the coverage report | AC-2, AC-16, AC-17 | after P8 and P9 |

The phase names P8 and P9 are the source's, kept so its history stays traceable.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| [mechanism] | [file + symbol, or page + section] | [what it does today] | [extends / replaces / does not apply: why] |

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped runs: `./le test unit pkg path ./internal/plugins/fib/vpp/...`, `./le test unit pkg path ./internal/component/vpp/...`, `./le test vpp`
