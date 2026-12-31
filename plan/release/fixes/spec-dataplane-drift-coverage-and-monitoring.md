# Spec: dataplane-drift-coverage-and-monitoring

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Silent dataplane divergence between Ze's intended state and live Linux/VPP forwarding or IPsec state goes undetected without VPP/MPLS/IPsec drift checkers and proactive background monitoring |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

## Task

Ze's shared dataplane drift framework (`internal/core/drift`) exposes on-demand
checks (`show system drift`, `ze doctor` via `doctor-dataplane-drift`, and
`ze://diagnostics`), but four coverage and monitoring gaps leave silent
dataplane divergence invisible in production:

1. **No proactive background monitoring or warning surfacing.** `drift.CheckAll`
   and `drift.Check` only run when an operator or AI explicitly invokes them.
   Persistent drift between manual checks emits no warning on the diagnostics
   or report bus and exports no Prometheus gauges.
2. **`fib-vpp` has no drift checker.** `internal/plugins/fib/kernel` registers
   `fib-kernel`, whereas `internal/plugins/fib/vpp` registers `DataPlane: "vpp"`
   and tags installed routes with `fibSourceName` (`ze-fib-vpp`), yet declares no
   `DriftSubsystems` or `OnDriftCheck` handler. When VPP is active, `show system
   drift` and `doctor-dataplane-drift` have no visibility into VPP IP or MPLS
   routes.
3. **`AF_MPLS` in-label drift is unchecked.** `internal/plugins/fib/kernel/drift.go`
   audits only IPv4/IPv6 routes (`f.routes`). Although `fib-kernel` tracks
   intended MPLS swaps in `f.mplsSwaps` and `mplsListBackend.listZeMPLSSwaps()`
   reads kernel protocol-250 MPLS swaps, `checkDrift` ignores `AF_MPLS`
   completely, and `fib-vpp` also omits MPLS swap drift checking.
4. **IPsec dataplane drift is not registered in `internal/core/drift`.**
   `internal/component/ike/engine/health_drift.go` implements `ObserveDataplane`
   and `driftingPeersFrom` for SAD state (honoring `errDataplaneChanging` during
   writes), yet `internal/component/ike/engine` never registers `"ipsec"` with
   `internal/core/drift`.

Goal: cover Linux kernel `AF_MPLS`, `fib-vpp` (IP + MPLS), and `"ipsec"` in the
shared drift registry, and run a proactive background drift sweep from
`cmd/ze/hub` that raises warning transitions and exports push-model Prometheus
metrics without emitting false zeroes when inspection is unavailable or fails.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/diagnostics/production-diagnostics.md` - documents `show system drift`, `doctor-dataplane-drift`, `ze://diagnostics`, and `fib-kernel` drift semantics
  -> Decision: per-table metric-aware matching in `fib-kernel` (`checkDrift`) and subsystem status reporting (`clean`, `drifted`, `unavailable`, `error`)
  -> Constraint: treat unreachable/changing dataplanes as `unavailable`, never `clean`
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` - documents one-directional SAD drift inspection (`ObserveDataplane`) and Prometheus gauge rules
  -> Decision: never set a `0` drift gauge when inspection returns `unavailable` or `error`
  -> Constraint: extend `internal/component/ike/engine/health_drift.go` via registration in `internal/core/drift` rather than duplicating inspection
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - documents `ze-fib-vpp` route source tagging (`fibSourceName`)
- [ ] `docs/architecture/mpls/mpls-kernel.md` - documents kernel `AF_MPLS` protocol-250 route ownership
- [ ] `docs/architecture/hub-architecture.md` - documents background monitor startup and shutdown lifecycle in `cmd/ze/hub`

**Key insights:**
- `internal/plugins/fib/kernel/drift.go` was updated in commit `7e38b176c1` to
  retain all Ze routes per `(prefix, table)`, compare metrics via
  `kernelRoutePriority`, and report stale extra Ze routes.
- `docs/research/vpp-deployment-reference.md` records that the first release
  ships VPP beside the Linux kernel, making `fib-vpp` drift checking a release
  gap rather than post-release work.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/drift/drift.go` - registry (`Register`, `RegisterRemoteCollector`, `RegisterRemoteLister`, `CheckAll`, `Check`, `Subsystems`, `MaxFindingsPerSubsystem` = 64)
- [ ] `internal/core/drift/register.go` - `CodeDoctorDataplaneDrift` (`doctor-dataplane-drift`) and `checkDataplaneDrift`
- [ ] `internal/plugins/fib/kernel/drift.go` - `checkDrift` covering only IPv4/IPv6 routes in `f.routes`
- [ ] `internal/plugins/fib/kernel/mplsstale.go` - `mplsListBackend.listZeMPLSSwaps` reading kernel protocol-250 MPLS routes
- [ ] `internal/plugins/fib/vpp/register.go` and `internal/plugins/fib/vpp/routesource.go` - `RunsInProcessOnly: true`, `DataPlane: "vpp"`, `fibSourceName` (`ze-fib-vpp`), `openRouteSource`, `dumpSourceRoutes`
- [ ] `internal/component/ike/engine/health_drift.go` - `ObserveDataplane`, `driftingPeersFrom`, `errDataplaneChanging`
- [ ] `cmd/ze/hub/main.go` - starts and stops `flightrec` and `watchdog`, with no periodic drift sweep

**Behavior to preserve:**
- On-demand `CheckAll` and `Check` semantics, `MaxFindingsPerSubsystem` cap of
  64 findings per subsystem, and existing IPv4/IPv6 per-metric comparison in
  `fib-kernel`.
- Existing IKE health-check handling of `errDataplaneChanging` and push-model
  Prometheus metric rules (never emitting `0` on `unavailable`/`error`).

**Behavior to change:**
- Add proactive periodic drift checking in `cmd/ze/hub` with warning-bus
  transition events and Prometheus drift metrics.
- Add `fib-vpp` (IP + MPLS), `fib-kernel` `AF_MPLS`, and `"ipsec"` checkers to
  `internal/core/drift`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared drift registry | `internal/core/drift/drift.go` (`Register`, `RegisterRemoteCollector`, `RegisterRemoteLister`, `CheckAll`, `Check`) | Collects local and remote plugin drift reports on demand | Extends: adds `"ipsec"`, `fib-vpp`, kernel MPLS findings, and drives periodic sweeps from `cmd/ze/hub` |
| Dataplane drift doctor check | `internal/core/drift/register.go` (`checkDataplaneDrift`, `CodeDoctorDataplaneDrift`) | Reports drifted/error/unavailable subsystems when `ze doctor` runs | Preserves and benefits automatically from newly registered subsystems |
| Kernel FIB drift check | `internal/plugins/fib/kernel/drift.go` (`checkDrift`) and `mplsstale.go` (`mplsListBackend.listZeMPLSSwaps`) | Compares `f.routes` per `(prefix, table)` and metric; lists MPLS swaps separately for stale cleanup | Extends: adds `f.mplsSwaps` audit against protocol-250 MPLS kernel state |
| VPP FIB route-source ownership | `internal/plugins/fib/vpp/routesource.go` (`fibSourceName`, `dumpSourceRoutes`) | Tags installed VPP routes with `ze-fib-vpp` and dumps owned routes during replay | Extends: reuses `dumpSourceRoutes` in a `fib-vpp` drift checker |
| IPsec dataplane SAD observation | `internal/component/ike/engine/health_drift.go` (`ObserveDataplane`, `driftingPeersFrom`) | Inspects kernel SAD state against expected child SA SPIs with commit-window lock | Extends: registers `"ipsec"` in `internal/core/drift` using `ObserveDataplane` |
| Daemon background monitor lifecycle | `cmd/ze/hub/main.go` (`watchdog.Start` / `watchdog.Stop`) | Starts and stops daemon background monitors on hub boot and shutdown | Extends: starts and stops the periodic drift monitor alongside `watchdog` |

## Subsystems changed

- `internal/core/drift` - add proactive sweep helper, transition warning emission on report/diagnostics bus, and push-model Prometheus drift metrics
- `internal/plugins/fib/kernel` - extend `checkDrift` and `mplsListBackend` to audit `f.mplsSwaps` against kernel `AF_MPLS` protocol-250 routes
- `internal/plugins/fib/vpp` - register VPP drift checker auditing IP and MPLS routes via `fibSourceName` (`ze-fib-vpp`)
- `internal/component/ike/engine` - register `"ipsec"` with `internal/core/drift` using `ObserveDataplane` and `driftingPeersFrom`
- `cmd/ze/hub` - wire periodic drift monitor startup and clean shutdown

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Background drift sweep runs in `cmd/ze/hub` and a subsystem transitions to `drifted`, then recovers to `clean` | Report/diagnostics bus receives a structured drift warning on entry into `drifted` and a clear/recovery notice on return to `clean`; Prometheus gauges reflect drifted count and status | Steady `clean` ticks emit no warning event to avoid log flooding; steady `unavailable` subsystems are tracked without emitting `0` findings |
| AC-2 | Background drift sweep receives `unavailable` or `error` from a subsystem | Subsystem state is reported as `unavailable` or `error`; no `0` drifted-findings gauge is emitted for that subsystem | None; emitting `0` when dataplane inspection failed misleads alerting into treating blind periods as clean |
| AC-3 | `fib-vpp` is active with missing, extra stale `ze-fib-vpp`, or mismatched IP or MPLS entries | `Check` / `CheckAll` returns `drifted` for `fib-vpp` with bounded findings (`missing`, `extra`, `mismatch`) up to `MaxFindingsPerSubsystem` | When VPP is disconnected or a replay/commit write is in progress, returns `unavailable` instead of false `drifted` |
| AC-4 | `fib-kernel` holds `f.mplsSwaps` entries differing from kernel `AF_MPLS` protocol-250 state | `checkDrift` reports `missing`, `extra`, or `mismatch` findings for MPLS in-labels alongside IPv4/IPv6 findings | If kernel MPLS listing is unsupported on the host/test platform, returns `unavailable` note without discarding IPv4/IPv6 drift results |
| AC-5 | `internal/component/ike/engine` has SAD drift detected by `ObserveDataplane` | `"ipsec"` appears in `drift.Subsystems()` and `CheckAll`/`show system drift` report drifted peers; `errDataplaneChanging` yields `unavailable` | Dedicated per-condition IPsec doctor codes (`spec-doctor-coverage-3-access-security.md` AC-35) remain separate until aligned in design |

## TDD Test Plan (outline for design phase)

### Unit Tests
- [ ] `internal/core/drift`: periodic sweep warning transitions, recovery notifications, push-model Prometheus gauge updates, and no-false-zero guarantees on `unavailable`/`error`.
- [ ] `internal/plugins/fib/vpp`: fake VPP FIB dump covering `clean`, `missing`, stale `extra`, `mismatch` (IP and MPLS), `unavailable`, and `MaxFindingsPerSubsystem` truncation.
- [ ] `internal/plugins/fib/kernel`: MPLS in-label missing, stale protocol-250 extra, mismatch, and clean cases in `internal/plugins/fib/kernel/drift_test.go`.
- [ ] `internal/component/ike/engine`: `"ipsec"` drift registry integration for clean, drifted, and `errDataplaneChanging` (`unavailable`) states.

### Functional Tests
- [ ] Verify `show system drift` and `ze doctor` surface `"ipsec"`, `"fib-vpp"` (when VPP enabled), and kernel MPLS drift findings cleanly.

## Open Questions

1. Should the periodic drift sweep interval use a sensible fixed default with an
   environment/process-option override (`env.MustRegister`), or expose a YANG
   leaf under `system`?
2. Should kernel MPLS and VPP MPLS findings share the `"fib-kernel"` and
   `"fib-vpp"` subsystem names (with resource kind in `Finding.Detail`), or
   register separate `"fib-kernel-mpls"` / `"fib-vpp-mpls"` entries?
3. How should `"ipsec"` registration in `internal/core/drift` (`doctor-dataplane-drift`)
   align with `doctor-ipsec-dataplane-drift` / `doctor-ipsec-dataplane-unknown` in
   `plan/post-release/features/spec-doctor-coverage-3-access-security.md` (AC-35)?

## Known Limitations

- Linux firewall (`nftables`) readback drift checking (`AuditTables` reading kernel
  tables back to verify installed sets/chains) is tracked separately in
  `plan/journal/check-cannot-see-the-change-it-looks-for.md` and
  `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` (AC-60).
- Dedicated IPsec doctor diagnostic codes are tracked in
  `plan/post-release/features/spec-doctor-coverage-3-access-security.md` (AC-35).

## Implementation Steps (to refine at design phase)

1. **Phase: Wiring** — register `"ipsec"` and `"fib-vpp"` in `internal/core/drift`, wire background drift sweep start/stop in `cmd/ze/hub`, add initial wiring tests.
2. **Phase: Proactive monitor & metrics** — implement periodic sweep loop, transition warnings, and push-model Prometheus gauges with no false zeroes.
3. **Phase: Kernel MPLS & VPP FIB drift checkers** — implement `AF_MPLS` protocol-250 audit in `fib-kernel` and VPP IP + MPLS audit in `fib-vpp` via `ze-fib-vpp`.
4. **Phase: IPsec drift integration & docs** — connect `ObserveDataplane` / `driftingPeersFrom` to `"ipsec"` in `internal/core/drift` and update `docs/architecture/diagnostics/production-diagnostics.md`.

### Deliverables Checklist
- [ ] `internal/core/drift`: proactive monitor, warning transitions, Prometheus drift gauges
- [ ] `cmd/ze/hub`: startup and shutdown wiring for drift monitor
- [ ] `internal/plugins/fib/vpp`: VPP IP and MPLS drift checker
- [ ] `internal/plugins/fib/kernel`: `AF_MPLS` protocol-250 swap drift audit
- [ ] `internal/component/ike/engine`: `"ipsec"` drift checker registration
- [ ] `docs/architecture/diagnostics/production-diagnostics.md`: updated coverage and monitoring docs
