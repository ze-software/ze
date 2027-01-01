# Spec: dataplane-drift-coverage-and-monitoring

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Silent dataplane divergence between Ze's intended state and live Linux/VPP forwarding or IPsec state goes undetected without VPP/MPLS/IPsec drift checkers and proactive background monitoring |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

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
   audits only IPv4/IPv6 routes (`f.installed` / `f.forwarding`). Although
   `fib-kernel` tracks intended MPLS swaps in `f.mplsSwaps` and
   `mplsListBackend.listZeMPLSSwaps()` reads kernel protocol-250 MPLS swaps,
   `checkDrift` ignores `AF_MPLS` completely, and `fib-vpp` also omits MPLS swap
   drift checking.
4. **IPsec dataplane drift is not registered in `internal/core/drift`.**
   `internal/component/ike/engine/health_drift.go` implements `ObserveDataplane`
   and `driftingPeersFrom` for SAD state (honoring `errDataplaneChanging` during
   writes), yet `internal/component/ike/engine` never registers `"ipsec"` with
   `internal/core/drift`.

Goal: configure proactive background drift sweep cadence via YANG leaf
`system { diagnostics { drift-interval } }` (default 300s, 0 disables) with
automatic `ze.system.diagnostics.drift-interval` env and
`--system-diagnostics-drift-interval` CLI overrides (`CLI > env > config > default`),
cover Linux kernel `AF_MPLS`, `fib-vpp` (IP + MPLS), and `"ipsec"` with full
`missing`, `extra`, and `mismatch` checking under one subsystem name per owner
(`fib-kernel`, `fib-vpp`, `ipsec`), and run a proactive background sweep from
`cmd/ze/hub` that raises/clears `CodeDoctorDataplaneDrift` warnings on the report
bus and exports push-model Prometheus gauges without emitting `0` findings when a
dataplane is `unavailable` or `error`.

The runs of the `fib-vpp` check on a live VPP v26.06 found two older defects in
what `fib-vpp` sends. An operator would meet both, so this spec fixes them too:

5. **Flows left without their labels (AC-7).** VPP keeps one label stack for each
   next hop of a route. When a labeled route had two stacks through one gateway,
   VPP sent the flows of the second path out as plain IP. Ze now sends one path
   for each next hop of a labeled route.
6. **A leftover that another VPP source hides was never removed (AC-8).** VPP
   lists a prefix only under the source that forwards it. A route of a previous
   run under a connected network was therefore not marked as stale, and VPP
   forwarded by it again once the network went. Ze now asks VPP to remove its own
   route there when the network instance is due (RFC4724-4.1-6).

The review of this design found one gap in the `fib-kernel` check itself:

7. **A push with wrong labels was clean (AC-9).** A labeled push is an IP route in
   the kernel, and the check compared its next hop and metric alone. It now
   compares the next hop and the labels of each path. This also ends a false
   `mismatch` on three healthy kinds of route: several paths, a next hop of the
   other address family, and a discard route that names a next hop.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide registration, plugin boundary, and core leaf rules
  -> Constraint: `internal/core/drift` is a leaf core package using callbacks registered at startup; plugins declare `DriftSubsystems` in Stage 1 and answer via `OnDriftCheck` across DirectBridge and MuxConn identically
- [ ] `docs/architecture/diagnostics/production-diagnostics.md` - owns `show system drift`, `doctor-dataplane-drift`, background watchdog lifecycle, and Thomas's 2026-12-31 drift design rulings
  -> Decision: `system { diagnostics { drift-interval <0..86400>; } }` (default 300s, 0 disables) with `ze.system.diagnostics.drift-interval` / `--system-diagnostics-drift-interval`; full `missing` + `extra` + `mismatch` for MPLS/VPP; one subsystem name per owner (`fib-kernel`, `fib-vpp`, `ipsec`)
  -> Constraint: treat unreachable/changing dataplanes as `unavailable`, never `clean`
- [ ] `docs/architecture/ike/ipsec-dataplane-inspection.md` - documents one-directional SAD drift inspection (`ObserveDataplane`) and Prometheus gauge rules
  -> Decision: never publish a `0` drift gauge when inspection returns `unavailable` or `error`; delete series instead via `GaugeVec.Delete`
  -> Constraint: reuse `ObserveDataplane` and `driftingPeersFrom` under `"ipsec"` rather than duplicating SAD inspection; old SAs coexisting during RFC 7296 Section 2.8 rekey remain permitted
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - documents `ze-fib-vpp` route source tagging (`fibSourceName`), `dumpSourceRoutes`, and long-read VPP watchdog probes
  -> Constraint: wrap VPP FIB dumps in `routeSource.beginLongRead` so a full-table dump never triggers false VPP liveness loss
- [ ] `docs/architecture/mpls/mpls-kernel.md` - documents kernel `AF_MPLS` protocol-250 route ownership and VPP MPLS table 0 dual-EOS (`eos=0` / `eos=1`) entries
  -> Constraint: exclude tracked startup leftovers (`f.staleMPLS` in `fib-kernel`, `f.labelStale` in `fib-vpp`) from stale `extra` drift findings to avoid double-reporting with startup sweep checks
- [ ] `docs/architecture/config/environment.md` - documents `CLI > env > config > default` precedence and automatic `ze.<path>` overrides
  -> Constraint: place `drift-interval` under `system { diagnostics }` rather than `environment { ... }` so YANG schema, config validation, reload, env override, and CLI flag generation derive from one definition
- [ ] `docs/architecture/config/yang-config-design.md` - documents YANG schema extraction, validation, and config claim checks
  -> Constraint: add native `range "0..86400"` and `default 300`, distinct `ze:help` and `description` strings, and `system.ExtractSystemConfig` / `cmd/ze/hub` claim extraction
- [ ] `docs/architecture/hub-architecture.md` - documents daemon startup, SIGHUP reload apply order, and shutdown order
  -> Constraint: start the drift monitor alongside `watchdog.Start()`, apply updated `drift-interval` on reload without restart, and stop cleanly before plugin server shutdown
- [ ] `ai/patterns/config-option.md` - pattern for YANG config options under `internal/component/config/system/yang/ze-system-conf.yang`
  -> Constraint: update `ExtractSystemConfig` in `internal/component/config/system/system.go` alongside the YANG leaf

**Key insights:**
- `internal/plugins/fib/kernel/drift.go` was updated in commit `7e38b176c1` to retain all Ze routes per `(prefix, table)`, compare metrics via `kernelRoutePriority`, and report stale extra Ze routes.
- `docs/research/vpp-deployment-reference.md` establishes that VPP ships in the first release alongside the Linux kernel, making `fib-vpp` drift checking a release requirement.
- Both `fib-vpp` and `ike` implement `sdk.Plugin` via `p.Run`, so adding `DriftSubsystems` and `p.OnDriftCheck` uses the existing `ze-plugin-callback:drift-check` RPC with zero wire changes.
- `internal/core/drift` already holds `Register`, `CheckAll`, and `CodeDoctorDataplaneDrift`; extending it with `Start`/`Stop`/`SetInterval`/`SetMetricsRegistry` mirrors `internal/core/watchdog` and `internal/core/rib/locrib`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/core/drift/drift.go` - registry (`Register`, `RegisterRemoteCollector`, `RegisterRemoteLister`, `CheckAll`, `Check`, `Subsystems`, `MaxFindingsPerSubsystem` = 64); no background timer or metrics registry
- [ ] `internal/core/drift/register.go` - `CodeDoctorDataplaneDrift` (`doctor-dataplane-drift`) and `checkDataplaneDrift`; lacks `diagnostic.RegisterEventCode` for report-bus warnings
- [ ] `internal/core/watchdog/watchdog.go` and `doctor_codes.go` - reference `lifecycleMu`-guarded `Start`/`Stop` worker goroutine and `EventCode` registration
- [ ] `internal/core/report/report.go` - `RaiseWarningFix` (deduplicated on `(Source, NetworkInstance, Code, Subject)`) and `ClearWarning`
- [ ] `internal/component/config/system/yang/ze-system-conf.yang` and `system.go` - `container system` and `SystemConfig` / `ExtractSystemConfig`; no `diagnostics` container yet
- [ ] `internal/plugins/fib/kernel/drift.go`, `fibkernel.go`, `mplsentry.go`, `mplsentry_linux.go`, `mplsstale.go`, `register.go` - audits only `f.installed` / `f.forwarding` IPv4/IPv6 routes; `f.mplsSwaps` holds only `map[uint32]uint16` and `listZeMPLSSwaps` returns only `[]uint32` (collapsing `EAFNOSUPPORT`/`EOPNOTSUPP` to `nil, nil`)
- [ ] `internal/plugins/fib/vpp/fibvpp.go`, `routesource.go`, `mpls.go`, `mplsstale.go`, `batcher.go`, `register.go` - `RunsInProcessOnly: true`, `DataPlane: "vpp"`, `fibSourceName` (`ze-fib-vpp`), `dumpSourceRoutes`, `dumpLabelRoutes`; `engineRegistration()` omits `DriftSubsystems` and registers no `OnDriftCheck`
- [ ] `internal/component/ike/engine/health_drift.go`, `metrics.go`, `register.go` - `ObserveDataplane`, `driftingPeersFrom`, `errDataplaneChanging`, `GaugeVec.Delete` pattern; `p.Run` registration omits `DriftSubsystems` and registers no `OnDriftCheck`
- [ ] `cmd/ze/hub/main.go`, `main_system.go`, `main_reload.go` - starts/stops `watchdog`, wires `SetMetricsRegistry` on telemetry start, applies `system` settings on boot and reload

**Behavior to preserve:**
- On-demand `CheckAll` and `Check` semantics, `MaxFindingsPerSubsystem` cap of 64 findings per subsystem, and existing IPv4/IPv6 per-metric comparison in `fib-kernel`. AC-9 changes what is compared at a metric, not the handling of metrics.
- Existing IKE health-check handling of `errDataplaneChanging` and no-false-zero `GaugeVec.Delete` metric semantics.
- Existing `ze.<path>` config-path override precedence (`CLI > env > config > default`).

**Behavior to change:**
- Add `system { diagnostics { drift-interval <0..86400>; } }` (default `300`, `0` disables background sweeps) and extract it into `SystemConfig`.
- Add proactive periodic drift monitor (`Start`, `Stop`, `SetInterval`, `SetMetricsRegistry`) in `internal/core/drift`, wired from `cmd/ze/hub`, raising/clearing `CodeDoctorDataplaneDrift` warnings on the report bus and updating `ze_dataplane_drift_findings` / `ze_dataplane_drift_checks_total` (deleting findings gauge series on `unavailable`/`error`).
- Extend `fib-kernel` `checkDrift` to audit `AF_MPLS` swaps/pops alongside IPv4/IPv6 under subsystem `"fib-kernel"`.
- Register `OnDriftCheck` / `DriftSubsystems: ["fib-vpp"]` in `fib-vpp` for VPP IP and MPLS table 0 entries.
- Register `OnDriftCheck` / `DriftSubsystems: ["ipsec"]` in `ike/engine` reusing `ObserveDataplane` and `driftingPeersFrom`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared drift registry & RPC fan-out | `internal/core/drift/drift.go` (`Register`, `RegisterRemoteCollector`, `RegisterRemoteLister`, `CheckAll`, `Check`) and `internal/component/plugin/server/drift.go` (`collectPluginDrift`) | Collects local and plugin `OnDriftCheck` reports on demand across DirectBridge and MuxConn | Extends: adds proactive monitor worker, transition warnings, and metrics in `internal/core/drift`; `fib-vpp` and `ipsec` plug into existing RPC fan-out |
| Dataplane drift doctor code | `internal/core/drift/register.go` (`CodeDoctorDataplaneDrift`, `checkDataplaneDrift`) | Registers `doctor-dataplane-drift` metadata and runtime doctor check | Extends: registers `diagnostic.RegisterEventCode` so proactive report-bus warnings satisfy doctor-coverage |
| Daemon background monitor lifecycle | `internal/core/watchdog/watchdog.go` (`Start`, `Stop`, `lifecycleMu`) and `cmd/ze/hub/main.go` | Runs a single bounded background goroutine started at hub boot and joined on shutdown | Extends: `cmd/ze/hub/main.go` starts/stops `drift` monitor alongside `watchdog` and applies `drift-interval` on boot/reload |
| Core metrics registry wiring | `internal/core/rib/locrib/metrics.go` (`SetMetricsRegistry`) and `cmd/ze/hub/main_system.go` (`prepareStandaloneTelemetry`) | Binds `metrics.Registry` to core packages atomically on telemetry init | Extends: adds `drift.SetMetricsRegistry(reg)` wired in `cmd/ze/hub/main_system.go` |
| No-false-zero Prometheus `GaugeVec` | `internal/component/ike/engine/metrics.go` (`setGaugeSeries`, `GaugeVec.Delete`) | Deletes gauge series whenever inspection is unreadable rather than emitting `0` | Extends: applies `GaugeVec.Delete(subsystem)` to `ze_dataplane_drift_findings` on `unavailable`/`error` |
| State-based report-bus warnings | `internal/core/report/report.go` (`RaiseWarningFix`, `ClearWarning`) | Deduplicates active warnings by `(Source, NetworkInstance, Code, Subject)` and clears on resolution | Extends: raises `"drift"` warnings on entry/change in `drifted` and clears only on `clean` or removal |
| System YANG subtree & `ze.<path>` overrides | `internal/component/config/system/yang/ze-system-conf.yang`, `system.go` (`ExtractSystemConfig`), and `docs/architecture/config/environment.md` | Models `system/*` leaves with automatic `ze.system.*` env and `--system-*` CLI overrides | Extends: adds `system { diagnostics { drift-interval } }` and extracts it in `ExtractSystemConfig` |
| Kernel FIB drift & MPLS swap listing | `internal/plugins/fib/kernel/drift.go` (`checkDrift`), `mplsstale.go` (`mplsListBackend.listZeMPLSSwaps`), `mplsentry_linux.go` | Audits IPv4/IPv6 routes by `(prefix, table)` and metric; lists protocol-250 MPLS labels for startup cleanup | Extends: stores compact intended MPLS swap spec and extends `listZeMPLSSwaps` details to audit `AF_MPLS` in `checkDrift` |
| VPP route source & MPLS table 0 dumps | `internal/plugins/fib/vpp/routesource.go` (`fibSourceName`, `dumpSourceRoutes`, `beginLongRead`) and `mpls.go` (`dumpLabelRoutes`) | Tags VPP IP routes with `ze-fib-vpp` and dumps owned IP/MPLS routes during startup/adoption | Extends: reuses `dumpSourceRoutes` (under `beginLongRead`) and `dumpLabelRoutes` inside `fib-vpp` `OnDriftCheck` |
| Stale mark and sweep of a VPP that outlived Ze | `internal/plugins/fib/vpp/routesource.go` (`markStale`, `sweepTables`, `sweepInstanceRoutes`), `internal/component/sysrib/stalesweep/schedule.go` (`Schedule`) and `internal/plugins/fib/vpp/doctor_route.go` (`fib-vpp-stale-routes`) | Marks the routes of a previous run as the writer opens, and removes the unclaimed ones of each network instance when the schedule says that it is due. The doctor check reports what VPP did not remove | Extends (AC-8): `markStale` also marks the prefixes that another source can hide, `sweepHiddenRoutes` runs after `sweepInstanceRoutes` at the same moment of the schedule, and the doctor check counts the removals that VPP did not carry out. The schedule is unchanged |
| The one send path of VPP IP routes | `internal/plugins/fib/vpp/routesource.go` (`routeSource.sendRoute`) | Sends every add and removal of an IP route and of a labeled push under `ze-fib-vpp`, and takes the route out of the leftovers | Extends: AC-7 leaves out a second path to one next hop there, and AC-3 records there what VPP acknowledged, so no caller can go around either |
| IPsec SAD dataplane inspection | `internal/component/ike/engine/health_drift.go` (`ObserveDataplane`, `driftingPeersFrom`, `errDataplaneChanging`) | Snapshots engine Child SA state vs kernel SAD with commit-window consistency check | Extends: calls `ObserveDataplane` and `driftingPeersFrom` inside `ike/engine` `OnDriftCheck` for `"ipsec"` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `internal/core/drift`, `cmd/ze/hub` | "Proactive dataplane drift sweep interval is configured by YANG leaf `system { diagnostics { drift-interval <0..86400>; } }`" | agrees | Adds exact YANG leaf, default 300, range 0..86400, and automatic env/CLI overrides |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp` | "`fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS) drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Both checkers audit missing, extra, and mismatch using compact intended specs and normalized comparisons |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp`, `internal/component/ike/engine` | "Dataplane drift checks use one subsystem name per dataplane owner (`fib-kernel`, `fib-vpp`, `ipsec`)" | agrees | Registers one subsystem name per owner (`fib-kernel`, `fib-vpp`, `ipsec`) with no `-mpls` split |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `internal/core/drift`, `internal/plugins/fib/vpp` | "Drift is checked periodically, and by hand once at any time." | agrees | The sweep checks every declared subsystem, `fib-vpp` included, interval `0` stops it, and `show system drift` checks on demand at any interval |
| `docs/architecture/diagnostics/production-diagnostics.md` | Dataplane drift (`show system drift`) | `internal/core/drift` | "A drift checker only reads: it changes neither the dataplane nor the report bus." | agrees | `OnDriftCheck` handlers remain strictly read-only; proactive report-bus warnings live in `drift`'s monitor loop |
| `docs/architecture/ike/ipsec-dataplane-inspection.md` | Decision: a gauge with no readable kernel publishes no series | `internal/component/ike/engine` | "A dataplane nobody could read publishes NO series, and every series an earlier pass published is deleted." | agrees | `ze_dataplane_drift_findings` deletes the subsystem series on `unavailable`/`error` via `GaugeVec.Delete` |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The mark: a VPP FIB source of fib-vpp's own | `internal/plugins/fib/vpp` | "A prefix that another source forwards is not listed, even when the source has a route for it too" | agrees | The drift check dumps the routes of `ze-fib-vpp`, then asks VPP for each route that is not listed, and does not judge one that another source hides. The sweep walks every source, so it also finds the prefixes under which a leftover can be hidden |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | `internal/plugins/fib/vpp` | "The writer removes each still-unclaimed route of a network instance when the schedule it shares with `fib-kernel` says so" | agrees | AC-8 removes the hidden leftovers of an instance at that moment, after the known ones |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The VPP table of each route table | `internal/plugins/fib/vpp` | "Ze uses one label stack for each next hop of a route." | agrees | This is AC-7, and the section gives the same rule for what counts as one next hop |
| `docs/architecture/fib/README.md` | One stale sweep for each network instance | `internal/plugins/fib/vpp` | "They do this separately for each network instance, because BGP finishes its route selection in one instance before another" | agrees | AC-8 adds no timing of its own. `sweepHiddenRoutes` takes the prefixes of the due instance alone |
| `docs/architecture/mpls/mpls-kernel.md` | Label routes a previous run left in the kernel | `internal/plugins/fib/kernel` | "`startupSweep` lists protocol-250 `AF_MPLS`" | agrees | `fib-kernel` excludes tracked startup `staleMPLS` while auditing active `mplsSwaps` against protocol-250 state |
| `docs/architecture/doctor-and-health-checks.md` | Every problem site names a doctor code | `internal/core/drift`, `cmd/ze/hub` | "Three kinds of call are a problem site" | agrees | Proactive monitor raises warnings under `CodeDoctorDataplaneDrift` registered via `diagnostic.RegisterEventCode` |
| `standards/rfc/short/rfc7296.md` | Compliance Checklist | `internal/component/ike/engine` | "[RFC7296-2.8-2] [MUST NOT] A difference between IKEv1 and IKEv2 is that in IKEv1 SA lifetimes were negotiated. In IKEv2, each end of the SA is responsible for enforcing its own lifetime policy on the SA and rekeying the SA when necessary. (§2.8)" | agrees | `"ipsec"` drift check reads SAD state one-directionally via `ObserveDataplane` so coexisting rekeyed SAs remain permitted |
| `standards/rfc/short/rfc3032.md` | Compliance Checklist | `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp` | "[RFC3032-2.2-1] [MUST] This means that the identity of the network layer protocol must be inferable from the value of the label which is popped from the bottom of the stack, possibly along with the contents of the network layer header itself. (S2.2)" | agrees | `fib-kernel` and `fib-vpp` MPLS drift checks audit label/pop state read-only and preserve Section 2.2 pop behavior |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `internal/plugins/fib/vpp` | "[RFC4724-4.1-6] [MUST] After the BGP speaker performs route selection, the forwarding state of the speaker MUST be updated and any previously marked stale information MUST be removed. (Section 4.1)" | agrees | `fib-vpp` now also marks the prefixes under which another VPP source can hide a leftover, and removes its own route there when the network instance is due (AC-8). The same change gives RFC4724-4.1-2, which requires the mark, a test on `fib-vpp` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/system` | "store the hash of the yang we pre-compiled" | agrees | Touches no YANG cache hash logic |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/system` | "fresh download generates the built-in YANG cache" | agrees | Standard YANG rebuild flow applies to edited `ze-system-conf.yang` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Ctrl+C cancels active overlays or confirmation prompts" | agrees | Changes no CLI editor keybindings |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/system` | "defined by X's module, attached to the client's tree" | agrees | `system diagnostics` is core system config owned by `ze-system-conf.yang` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Move them together with BGP BFD into BFD's" | agrees | Touches no BGP/BFD configuration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Standardize all BFD clients on the BGP form" | agrees | Touches no BFD client grammar |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "offers adoption when it opens" | agrees | Touches no session-editor adoption |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "adoption offer is by identity" | agrees | Touches no session-editor identity checks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Adopting requires the `config set` permission" | agrees | Touches no editor permission gates |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "same user and the same origin are offered for adoption" | agrees | Touches no session-editor adoption filtering |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "editor's session verbs are verb first" | agrees | Adds no session-editor verbs |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "allow and deny source lists of a service" | agrees | Adds no listener service or ACL |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "WireGuard, whose socket the kernel holds" | agrees | Touches no WireGuard config |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "one named list of addresses and prefixes" | agrees | Touches no address-group matching |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "deny, drop or reject rule that names an empty address group" | agrees | Touches no address-group validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "may stand alone in any address list and means nobody" | agrees | Touches no `none` address lists |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "whose own address list is the literal `[ none ]` is accepted" | agrees | Touches no `none` literal handling |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "group holding `none` is accepted and blocks nobody" | agrees | Touches no `none` blocking rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "firewall keeps none of its own" | agrees | Touches no policy-group sets |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "prefixes and bare host addresses" | agrees | Touches no `cidr`/`dns` group syntax |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "name a defined empty group alongside other members" | agrees | Touches no empty-group validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Touches no policy group containers |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "nonempty group with no address of the table’s family" | agrees | Touches no firewall family validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "longest matching prefix wins across service" | agrees | Touches no service source ACL evaluation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Equal-length matches on both service lists deny access" | agrees | Touches no service source ACL tie-breaking |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "would lock out the committing session requires a confirmed commit" | agrees | `drift-interval` has no lockout risk |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Protect the entire `policy` root against data-plane pruning" | agrees | Touches no `policy` root startup pruning |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/ike/engine` | "Investigate chained set lookups and XFRM marks" | agrees | `"ipsec"` drift check only reads SAD state via `ObserveDataplane` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "at most one membership source among `cidr`" | agrees | Touches no address-group sources |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "accepts HTTP and HTTPS without a scheme warning" | agrees | Touches no `url` address-group sources |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Use the group-level `invert yes` modifier" | agrees | Touches no `invert yes` modifier |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Refuse inversion on an empty placeholder or explicit" | agrees | Touches no `invert yes` validation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | Touches no dynamic address-group inversion |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "beside `address-group`, `port-group`, `interface-group`" | agrees | Touches no address-pair groups |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "6th mutually exclusive firewall-augmented membership source" | agrees | Touches no `external` address groups |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "remove `address-pair-group`, `source-destination-address`" | agrees | Touches no removed pair-group syntax |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/system` | "factor it into a reusable grouping or typedef" | agrees | `diagnostics/drift-interval` uses standard YANG `uint32` with `range` and `default` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Use `tcp-mss` for the fixed MSS" | agrees | Touches no firewall/policy-route/IGP leaves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Every service that contacts a configured server states the source address" | agrees | `drift` sweeps make no external network connections |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "source address of the row above is set on each server" | agrees | Touches no external client/server configs |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Ze has no built-in server. It contacts no outside service" | agrees | Contacts no outside service |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/ike/engine` | "An IPsec peer that Ze connects to follows the source address" | agrees | `"ipsec"` drift only audits active SAD state |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/system` | "Completion lists the well-known public DNS servers" | agrees | Touches no DNS/whois completion |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "outbound `source-address` also accepts `listener`" | agrees | Touches no listener-bound outbound clients |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "startup never cuts or prunes `policy`" | agrees | Touches no `policy` startup rescue |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "shared draft of the session editor keeps the full text" | agrees | Touches no editor shared draft format |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Pending changes carry no numbers" | agrees | Touches no pending-change numbering |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "commit would override something a colleague did" | agrees | Touches no concurrent-edit confirmation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "entry renamed, saved, and renamed again" | agrees | Touches no editor change history |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "When you delete an entry in which a colleague had saved an edit" | agrees | Touches no editor deletion prompts |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "clears a shared draft that Ze cannot read" | agrees | Touches no `discard saved all` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "confirms a discard that Ze stopped" | agrees | Touches no `discard force` commands |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "Resuming a session that clashes with the current one" | agrees | Touches no `resume session` merge logic |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `cmd/ze/hub` | "exchanges heartbeats over the SSH connection of the session" | agrees | Touches no monitored commit |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start interfaces first, then configured SSH" | agrees | Hub boot order stays unchanged; `drift.Start` runs with `watchdog.Start` |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Start eligible routing protocols in ascending order" | agrees | Changes no routing protocol startup order |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "without waiting for VPP firewall programming" | agrees | Changes no SSH startup ordering |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Stagger eligible routing protocol starts by one second" | agrees | Changes no protocol stagger timing |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "govern configuration apply order on boot, recovery and live commits" | agrees | Changes no live commit apply sequencing |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "Order BGP in the routing configuration apply sequence" | agrees | Changes no BGP RIB-distance apply order |
| `docs/architecture/hub-architecture.md` | Design decisions | `cmd/ze/hub` | "refuses a change that sets `environment daemon user`" | agrees | Touches no daemon user |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp` | "programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | `fib-vpp` registers its own VPP-native drift check and keeps mixed-plane semantics unchanged |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "refused at daemon start as well as at commit, reload" | agrees | Changes no data-plane validation verdicts |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "decides whether `connection-state` and `mark-set` are accepted on VPP" | agrees | Touches no VPP firewall annotations |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp` | "Every data-plane selector names the plane it programs" | agrees | `fib-vpp` keeps `DataPlane: "vpp"` and subsystem name `"fib-vpp"` |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "BGP egress next-hop rewriting belongs exclusively" | agrees | Touches no BGP next-hop rewriting |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Egress export chains configure next-hop rewriting through one" | agrees | Touches no BGP export filter chains |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "compiled into `policychain.Chain`" | agrees | Touches no BGP `policychain` steps |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "use standard last-write-wins folding while the auto-appended" | agrees | Touches no BGP next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no BGP import/export policy |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "applies only to forwarded routes and preserves the originator-chosen" | agrees | Touches no BGP next-hop origin behavior |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Every automatic filter-chain member Ze inserts" | agrees | Touches no implied filter publication |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Ze always starts. The configuration of one service" | agrees | `drift` never aborts startup; unreadable subsystems report `unavailable`/`error` |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "that feature stays off, and `ze doctor` reports the mismatch" | agrees | Preserves non-blocking startup diagnostics |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "essential services, which are the interfaces, the firewall, the FIB" | agrees | Changes no essential-service boot behavior |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "All current plugins default to `yes`" | agrees | Changes no plugin mandatory defaults |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "ze keeps only the management plane running" | agrees | Changes no mandatory-plugin failure handling |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Keep existing plugin failure handling. This supersedes" | agrees | Preserves existing plugin failure handling |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "publishes a read-only peer list, an atomic pointer" | agrees | Touches no BGP reactor lock paths |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "choose their peers under the lock, release it, and then write" | agrees | Touches no BGP reactor write paths |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Ze remains in service when the BGP engine itself is running" | agrees | Touches no BGP peer admission |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "retries every BGP neighbour whose effective definition requires" | agrees | Touches no BGP neighbor reload retries |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall address leaf-lists |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/kernel`, `internal/plugins/fib/vpp` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | The checks only read, and no route goes around `sysrib`. Both audit the `(mpls-fib, entry)` swaps and pops, out-labels included. Both also compare the next hop and the label stack of each path of a table-0 push (AC-3, AC-9). A bypass push in a private table is not compared in `fib-kernel` (Known Limitations) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/fib/vpp`, `internal/component/ike/engine` | "Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it" | agrees | A check changes no route and no IPsec rule. While VPP lists its routes it forwards nothing, so traffic is dropped and not sent in the clear. AC-8 removes only routes that were not announced again, and VPP forwards by the route of another source there, so the removal moves no traffic |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "every authorization store the configuration builds holds them" | agrees | Touches no RBAC built-in profiles |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Each prefix of the group then becomes a route-matching entry" | agrees | Touches no BGP prefix-list groups |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "raises the warning `doctor-bgp-router-id-shared`" | agrees | Touches no BGP router-id warnings |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "Ze gets a rescue feature, as Junos has" | agrees | Touches no rescue configuration feature |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | Preserves rescue-fallback behavior on `system/diagnostics` config |
| `docs/architecture/core-design.md` | Design decisions | `cmd/ze/hub` | "By default a long-lived stale route is to be withheld" | agrees | Touches no BGP LLGR route advertisement |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "A Ze release is named YY.WW.DR" | agrees | Changes no release naming |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "R in YY.WW.DR is the build's number within its UTC day" | agrees | Changes no nightly/release version counter |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "The short form at the edge of the tree is a screen display only" | agrees | `system { diagnostics { drift-interval ...; } }` uses standard YANG block printing |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "groups into one multi-entry block prints its entry" | agrees | Touches no grouped multi-entry lists |
| `docs/architecture/config/syntax.md` | Design decisions | `cmd/ze/hub` | "validation hint whose line is the line that opens a context" | agrees | Touches no context validation hints |
| `docs/architecture/config/syntax.md` | Design decisions | `cmd/ze/hub` | "deactivated list entry never shares its key" | agrees | Touches no list-key deactivation |
| `docs/architecture/config/syntax.md` | Design decisions | `cmd/ze/hub` | "refuses a config name the folder's store holds as a stored config" | agrees | Touches no `ze config edit -f` |
| `docs/architecture/config/syntax.md` | Design decisions | `cmd/ze/hub` | "always bound to the peer's own address" | agrees | Touches no BGP MD5 configuration |
| `docs/architecture/config/syntax.md` | Design decisions | `cmd/ze/hub` | "inside the `range` of a dynamic group is refused" | agrees | Touches no dynamic peer-group validation |
| `docs/architecture/config/syntax.md` | Design decisions | `cmd/ze/hub` | "leaves down only the peers that route reaches" | agrees | Touches no BGP watchdog route validation |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/config/system` | "Ze itself never reads or uses `resolv.conf` at runtime" | agrees | Touches no DNS resolver config behavior |
| `docs/architecture/resolve.md` | Design decisions | `cmd/ze/hub` | "Ze CLI commands obtain their DNS servers from the local Ze" | agrees | Touches no offline CLI DNS lookup |
| `docs/architecture/resolve.md` | Design decisions | `cmd/ze/hub` | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | `drift-interval` likewise lives in standard `ze.conf` under `system diagnostics` |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config/system` | "The automatic update is for Linux only. The appliance is immutable infrastructure" | agrees | Changes no self-update behavior |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `cmd/ze/hub` | "The token-position rule for operational commands stays unchanged" | agrees | `show system drift` keeps existing token position and pipe grammar |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `cmd/ze/hub` | "BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Changes no BGP configuration paths |
| `docs/architecture/api/process-protocol.md` | Design decisions | `cmd/ze/hub`, `internal/component/ike/engine` | "Every engine operation names the message it carries or" | agrees | Adds `DriftSubsystems` declarations only; adds no new bus message type |
| `docs/architecture/api/process-protocol.md` | Design decisions | `cmd/ze/hub` | "Engine-to-plugin event delivery never drops events" | agrees | Touches no event delivery queues |
| `docs/architecture/api/process-protocol.md` | Design decisions | `cmd/ze/hub` | "only an optional dependency edge loads" | agrees | Touches no optional-plugin boot policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | `cmd/ze/hub` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Touches no `AllowsASSetOrigination` grant |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "handled as Nokia SR OS handles it, with nothing to configure" | agrees | Touches no RADIUS/TACACS+ handling |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "Nothing goes to a TACACS+ server for a command that no operator gave" | agrees | The background sweep calls `drift.CheckAll` and the plugin callback directly. It runs no command, so it asks no TACACS+ server |
| `docs/architecture/appliance/ota-push.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "An appliance that has accepted an update refuses another one until it reboots" | agrees | Touches no appliance update |
| `docs/architecture/appliance/device-config.md` | Design decisions | `cmd/ze/hub` | "A valid pushed file runs once and is removed" | agrees | Touches no pushed configuration file |
| `docs/architecture/appliance/device-config.md` | Design decisions | `cmd/ze/hub` | "Ze runs with a fault only when it has nothing better to run" | agrees | A `drift-interval` outside its range is refused by the YANG range, like any other value, so it adds no rule for a pushed file |
| `docs/architecture/vpp-direct-start.md` | Design decisions | `cmd/ze/hub` | "Ze starts VPP directly from the bytes in the ze binary" | agrees | Touches no VPP start |
| `docs/architecture/vpp-direct-start.md` | Design decisions | `cmd/ze/hub` | "A preloaded wrapper answers the file calls of a program that starts from memory" | agrees | Touches no wrapper |
| `docs/architecture/vpp-direct-start.md` | Design decisions | `cmd/ze/hub` | "A build of Ze without VPP needs no C compiler" | agrees | Adds Go code alone, and `fib-vpp` stays behind `ze_vpp` |
| `docs/architecture/vpp-direct-start.md` | Design decisions | `cmd/ze/hub` | "VPP stops when Ze stops, with systemd too" | agrees | Keeps no VPP running. After a stop of Ze there is no leftover to remove. AC-8 is for a VPP that outlived Ze: Ze was killed, or Ze restarted as planned beside a VPP in its systemd unit |
| `docs/architecture/vpp-direct-start.md` | Design decisions | `cmd/ze/hub` | "One program is on the disk, `ze`" | agrees | Adds no program |
| `docs/architecture/config/transaction-protocol.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "A commit or a reload that fails leaves everything as it was" | agrees | The monitor takes a new `drift-interval` only once the reload is accepted (`acceptPublished`), so a refused commit keeps the one in force |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `cmd/ze/hub` | "RIB owes no order between different prefixes it sends together" | agrees | Touches no RIB output ordering; drift sorts findings deterministically |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/fib/kernel` | "based on the same commit compile and therefore the families implemented" | agrees | Changes no Loc-RIB address families |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "The pipe wins: a command path names the subject" | agrees | `show system drift` uses existing pipe-based narrowing |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "A command may replace the generic implementation of any operation" | agrees | Keeps `show system drift` pipe semantics unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "reserve storage for its restart marker before it is needed" | agrees | Touches no BGP GR marker storage |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "renders its scalar key-value block above and each nested list" | agrees | Preserves `show system drift` output structure across text/table/JSON |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "`RegisterChildBoundary` continues to confine `show bgp`'s declared pipes" | agrees | Touches no `show bgp` pipe scopes |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "declarative through configuration editing and `commit`; no `request interface`" | agrees | Adds no operational state-mutating command |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Touches no shell interface commands |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "Each operational subject owns one rich, logically nested data tree" | agrees | `show system drift` retains its existing subject schema |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "Server-side indexed narrowing uses" | agrees | `show system drift` keeps `limit subsystem` server-side narrowing |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "fits the terminal horizontally" | agrees | Uses standard structured/table output renderers |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "Identity-keyed maps no longer exist" | agrees | Keeps `show system drift` row lists, never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "distinct meanings on all five commands" | agrees | Touches no `show bgp` peer rows |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "fourteen core keys at the top level and BGP's path attributes" | agrees | Touches no `show rib` / `show bgp` route payloads |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "declares one default selector: one of its" | agrees | `show system drift` retains its declared `subsystem` key behavior |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "names a view that command registers" | agrees | Adds no new view names |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "word left over after a command's declared grammar" | agrees | Changes no dispatcher grammar rules |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "key's value, and has its default key" | agrees | Changes no `limit` key value types |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "BGP address family as its type" | agrees | Changes no `family` value check |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | Introduces no deprecated aliases or spellings |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "not register a view" | agrees | Adds no conflicting command/view names |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "configured object whose name is the word of a child command" | agrees | Touches no child-command object-name warnings |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "IP form and only an IP form" | agrees | Touches no `show bgp rib` / `show rib` selectors |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "is pre-processing: it narrows the command's own data" | agrees | Touches no pipe pre/post ordering rules |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "The BGP peers are their own subject" | agrees | Touches no `show bgp peer` routing |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "answers the peer rows themselves" | agrees | Touches no `show bgp peer` row fields |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "answers the BGP summary as the summary command" | agrees | Touches no BGP summary view |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "takes the Junos" | agrees | Touches no BGP summary state formatting |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "names the configured peer in `name`" | agrees | Touches no BGP history output keys |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "lowercase, hyphen-connected (`kebab-case`) with no abbreviations" | agrees | `drift-interval` YANG leaf and all diagnostic/CLI fields use lowercase `kebab-case` |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "default key is `name`" | agrees | Touches no `show bgp peer` default selector |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "filter per the destination ip" | agrees | Touches no `show bgp peer` `ip` filter |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "selects peers in remote AS 65001" | agrees | Touches no `show bgp peer` `asn` filter |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "`name` selects a configured name only" | agrees | Touches no `show bgp peer` address selection |
| `docs/architecture/api/commands.md` | Design decisions | `cmd/ze/hub` | "holds announcements through its own action" | agrees | Touches no `request commit announce` |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "fib-kernel itself rewrites each protected kernel route" | agrees | `fib-kernel` drift compares intended forwarding next-hop state without changing TI-LFA takeover mechanics |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel` | "Fast-reroute metrics are split by layer" | agrees | Adds `ze_dataplane_drift_*` at the `drift` core layer only |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `cmd/ze/hub`, `internal/component/ike/engine` | "starts each declared external program in query mode, never its run loop" | agrees | Offline config validation needs no running drift monitor or plugin dataplane |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `cmd/ze/hub` | "runs as one VRF-aware process serving all network instances" | agrees | `fib-kernel`, `fib-vpp`, and `ike` each report drift across all tables/instances from one process |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "refuses to run VPP unmanaged" | agrees | `fib-vpp` only audits the Ze-managed VPP instance |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "manage and restart an external VPP" | agrees | Drift checks read-only; recovery stays with `vpp` manager |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "when the VPP process is alive, forwarding continued, and Ze reconnects" | agrees | During reconnect/adoption replay, `fib-vpp` drift returns `unavailable` until replay finishes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Drift check reports `unavailable` while VPP is down |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "alive test and the loss declaration use the same time, and a probe missed inside it is not a loss" | agrees | Wraps `OnDriftCheck` VPP dumps with `beginLongRead` so dumps do not trip liveness |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Drift checker never kills or restarts VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback" | agrees | Preserves VPP recovery forms and suppresses drift noise until adoption settles |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | Reports `unavailable`, never mutating VPP during restart recovery |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "reads the unit's effective settings each time it acts on VPP" | agrees | Drift checker does not touch systemd units |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Two limits. The alive test and the loss declaration" | agrees | Respects VPP reconnect window via `beginLongRead` and `unavailable` gate |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "adopts on the presence of data" | agrees | Excludes `routes.stale` / `labelStale` adopted marks from `extra` drift findings |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "crash-loop limit (N restarts inside a window) bound recovery" | agrees | Reports `unavailable` while VPP is in crash-loop withdrawal |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "keeps retrying recovery with a growing backoff" | agrees | Does not interfere with backoff recovery |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP loss itself triggers no withdrawal" | agrees | Drift monitor never triggers interface/route withdrawal |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "any VPP that is not Ze's own on `/run/ze-vpp/api.sock`" | agrees | `fib-vpp` only audits when connected to Ze's admitted VPP |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Ze's own VPP build is always shipped with Ze" | agrees | Touches no VPP bundle packaging |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "starts only its own VPP, the one installed with Ze" | agrees | Touches no VPP process startup path |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Every Ze patch is ported to VPP version 26" | agrees | Uses existing VPP v26 GoVPP `IPRouteV2Dump` / `MplsRouteDump` messages |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "asked whether every image carries VPP, test images included" | agrees | Touches no appliance image assembly |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Every appliance image carries Ze's VPP unless its appliance.json says" | agrees | Touches no appliance image assembly. Without VPP, `fib-vpp` has no writer and its check answers `unavailable` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "nFPM stays the tool that assembles the package" | agrees | Touches no DEB/RPM packaging |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP is post-release. The first release ships" | agrees | Superseded for VPP inclusion by `docs/architecture/cli/plugin-modes.md` 2026-12-30; shipping `fib-vpp` drift checking matches first-release VPP support |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "starts VPP only in a way that it controls" | agrees | Touches no VPP process control |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Who starts VPP and which VPP runs are two questions" | agrees | Touches no VPP identity verification |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "carries Ze's VPP and the hashes of its files" | agrees | Touches no VPP unpack/hash verification |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "Without Ze's own VPP, Ze refuses to run the VPP backend" | agrees | When `fib-vpp` has no writer, `OnDriftCheck` returns `unavailable` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "every other package carry the same single `ze` program" | agrees | Touches no package binary layout |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "does not work with a VPP that is not its own" | agrees | Touches no non-Ze VPP admission |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "time between two tries to start VPP doubles" | agrees | Touches no VPP restart backoff |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "VPP-backed interfaces come up in Ze's model only when VPP has stayed up" | agrees | Touches no VPP stability hold-down |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "detects how to start VPP, and no configuration setting chooses it" | agrees | `system diagnostics drift-interval` does not touch VPP startup mode |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp` | "finds the VPP that an older Ze release started" | agrees | Touches no upgrade VPP handoff |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "runs inside the daemon only, for now, and a process of its own" | agrees | `ike` registers `OnDriftCheck` in-process; DirectBridge/drift fan-out works inside the daemon |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "The traffic of a configured tunnel goes through the tunnel or is dropped" | agrees | The `"ipsec"` check reads the SAs and takes no rule out. It reports a missing Child SA and repairs nothing |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike/engine` | "checks only the kernel capabilities it actually requires" | agrees | Tests for `AF_MPLS` and `ipsec` drift mock backends in unit tests without requiring extra host kernel caps |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike/engine` | "when the first route has been added back" | agrees | Touches no ExaBGP interop comparison |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/ike/engine` | "scoped VPN helper startup race" | agrees | Touches no historical VPN helper fixture |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/ike/engine` | "Static policy groups hold values without per-entry expiry" | agrees | Touches no firewall group expiry |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/ike/engine` | "All firewall tables referencing a dynamic policy group" | agrees | Touches no dynamic firewall tables |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/ike/engine` | "Refresh the shared expiry of a learned address" | agrees | Touches no firewall dynamic expiry |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/ike/engine` | "restrict each `dynamic` address group to at most one firewall table" | agrees | Touches no firewall dynamic-group scoping |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/ike/engine` | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | Touches no firewall in-place updates |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "modifies an existing config line" | agrees | Touches no inline `implied` comments |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "Everything on the bus is a participant named by its configuration path" | agrees | Uses existing plugin callbacks, adds no new bus participant model |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "list written on a participant replaces the destinations" | agrees | Touches no `send > to` filters |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "list limits who may address a participant" | agrees | Touches no `receive > from` filters |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "send and a receive allow-list of message names" | agrees | Touches no bus allow-lists |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "compile into one filter per participant" | agrees | Touches no bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "bus does not arbitrate between participants" | agrees | Each plugin inspects only its own dataplane state |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "shows every registered default beside what the operator wrote" | agrees | Standard config display handles `system diagnostics drift-interval` default |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no gNMI listener TLS policy |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "give no access to a caller that did not log in" | agrees | Touches no API authentication rules |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "controlled on the bus only, never on a BGP peer" | agrees | Touches no RIB `to`/`from` controls |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "goes to a destination peer on the direct rail" | agrees | Touches no BGP ADD-PATH direct rail |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "dissemination role graph is compiled once per input generation" | agrees | Touches no BGP dissemination graph |
| `docs/architecture/api/architecture.md` | Design decisions | `cmd/ze/hub` | "API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | `system diagnostics` commits normally as part of YANG config delta |
| `docs/architecture/fleet-config.md` | Design decisions | `cmd/ze/hub` | "installs it on the running listener at that reload" | agrees | Touches no listener PKI certificate hot-reload |
| `docs/architecture/fleet-config.md` | Design decisions | `cmd/ze/hub` | "first provisioning and later edits from the device’s web Config tab" | agrees | `system diagnostics` is standard YANG config compatible with templates |
| `docs/architecture/mcp/overview.md` | Design decisions | `cmd/ze/hub` | "MCP gives no access to a caller that did not log in" | agrees | Touches no MCP auth policy; `show system drift` inherits MCP command auth |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "refuse to start Looking Glass unless auth-mode" | agrees | Touches no Looking Glass startup |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Login form + session cookie" | agrees | Touches no web/LG login flows |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Gate the JSON API under the same per-user authentication" | agrees | Touches no web JSON API auth |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "Enforce each authenticated user's RBAC profile" | agrees | Touches no LG RBAC enforcement |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "sent to the login page and returned to the page" | agrees | Touches no browser login redirects |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "shared-secret authentication mode, and the leaf" | agrees | Touches no `secret` auth leaves |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "looking glass is a public service that needs neither TLS nor authentication" | agrees | Touches no LG open mode |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "RFC 8522 API follows the same rule" | agrees | Touches no LG RFC 8522 endpoint |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "passes on the audit text of a discard" | agrees | Touches no web discard audit text |
| `docs/architecture/web-interface.md` | Design decisions | `cmd/ze/hub` | "writes an audit row, forced or not" | agrees | Touches no session discard auditing |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | `cmd/ze/hub` | "imports a component or a plugin only to use its service, never to read that component's config" | agrees | `drift` takes an interval duration via `SetInterval`; it imports no config component |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `cmd/ze/hub` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Adds no build tags or feature gates |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `cmd/ze/hub` | "Every shipped optional feature is default-on and compile-out-able" | agrees | Keeps `ze_vpp` / `ze_ike` compile-out gates intact (`drift` works when plugins are absent) |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "looking glass may serve plain HTTP" | agrees | Touches no LG listener transport |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "use the shared `listenerTLSMaterial` precedence" | agrees | Touches no TLS material precedence |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "certificate that cannot be presented never stops ze from starting" | agrees | Touches no TLS cert startup guards |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `cmd/ze/hub` | "RFC 8522 API under `/.well-known/looking-glass/`" | agrees | Touches no RFC 8522 TLS rules |
| `docs/architecture/storage-backends.md` | Design decisions | `cmd/ze/hub` | "uses the active saved filter records in an existing backup" | agrees | Touches no config backup/restore filter state |
| `docs/architecture/storage-backends.md` | Design decisions | `cmd/ze/hub` | "stage the selected configuration with its filter inputs" | agrees | Touches no managed config restore staging |
| `docs/architecture/storage-backends.md` | Design decisions | `cmd/ze/hub` | "Keep the BGP graceful-restart marker beside the database" | agrees | Touches no BGP GR marker persistence |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "proposed alarm defaults apply together" | agrees | Touches no fleet UI alarms |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "End the old occurrence. Show a new alarm only if fresh samples qualify" | agrees | Touches no fleet resource alarms |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "show its toast to an authorized viewer" | agrees | Touches no fleet alarm toasts |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Leave unstarted devices on their prior version" | agrees | Touches no staged fleet rollouts |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Add the device Alarms tab" | agrees | Touches no fleet device Alarms tab |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Do not build the fleet interface in ze by default" | agrees | Touches no `ze_fleet_ui` build tags |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "precedence is strictly: (1) command-line option, (2) environment variable, (3) configuration" | agrees | `system diagnostics drift-interval` inherits `CLI > env > config > default` via `--system-diagnostics-drift-interval` and `ze.system.diagnostics.drift-interval` |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "remain in their own configuration blocks rather than being placed under" | agrees | Places `drift-interval` under `system { diagnostics }` instead of `environment { ... }` |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "overlapping environment keys are set for the same setting" | agrees | Generic `ze.*` override scanner warns on dot/underscore overlaps automatically |
| `docs/architecture/config/environment.md` | Design decisions | `cmd/ze/hub` | "environment-only bootstrap variable" | agrees | `drift-interval` is a runtime setting, not a bootstrap file path |
| `docs/architecture/config/environment.md` | Design decisions | `cmd/ze/hub` | "writes logs to a bounded in-memory buffer accessible from the CLI" | agrees | Proactive warnings use report bus and slog buffer seamlessly |
| `docs/architecture/config/environment.md` | Design decisions | `cmd/ze/hub` | "Logging configuration lives under" | agrees | Touches no `system log` logging structure |
| `docs/architecture/config/environment.md` | Design decisions | `cmd/ze/hub` | "supports multiple syslog hosts" | agrees | Touches no `system log syslog` hosts |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config/system`, `cmd/ze/hub` | "`environment { ... }` is legacy and is to be removed" | agrees | `drift-interval` is under `system { diagnostics }`, and takes its environment variable and its command-line option from that path. Nothing is added to `environment { ... }` |
| `docs/architecture/cli/command-completion.md` | Design decisions | `cmd/ze/hub` | "declares a value check completes its value from that declaration" | agrees | `show system drift` keeps existing subsystem limit completion |
| `docs/architecture/address-group-owner.md` | Design decisions | `cmd/ze/hub` | "becomes a member source of `policy address-group`" | agrees | Touches no `addressgroup` plugin |
| `docs/architecture/address-group-owner.md` | Design decisions | `cmd/ze/hub` | "Move the bounded change log for sourced address groups" | agrees | Touches no `addressgroup` history |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `cmd/ze/hub` | "declare an explicit disposition" | agrees | Touches no `policy route` rules |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `cmd/ze/hub` | "rules of a `policy route` run in the order they are written" | agrees | Touches no `policy route` ordering |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `cmd/ze/hub` | "names the interfaces it listens on, one or several" | agrees | Touches no image server listeners |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | `cmd/ze/hub` | "shown with what follows a secret keyword hidden" | agrees | Touches no unreadable-config secret masking |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Configuration load / reload (`cmd/ze/hub`, `internal/component/config/system`):** `system { diagnostics { drift-interval <0..86400>; } }` in `ze.conf`, overridden by `ze.system.diagnostics.drift-interval` env or `--system-diagnostics-drift-interval` CLI flag, extracted by `system.ExtractSystemConfig` (`uint32`), applied in `cmd/ze/hub` via `drift.SetInterval(time.Duration(sc.DiagnosticsDriftInterval) * time.Second)`.
- **Periodic trigger (`internal/core/drift`):** Single long-lived background worker goroutine started at hub boot (`drift.Start()`), waking when the interval elapses (default 5m), and on an interval change only to start a full new wait.
- **On-demand CLI/MCP/doctor triggers (unchanged):** `show system drift` (`drift.CheckAll` / `drift.Check`), `show doctor` (`doctor-dataplane-drift`), and `ze://diagnostics`.

### Transformation Path
1. **Monitor sweep (`internal/core/drift`):** Worker acquires a non-overlapping sweep token, creates a bounded context (`30s` sweep timeout), and calls `CheckAll(ctx)`.
2. **Fan-out (`internal/component/plugin/server/drift.go`):** `collectPluginDrift` invokes `ze-plugin-callback:drift-check` sequentially per plugin claiming matching `DriftSubsystems` (`fib-kernel`, `fib-vpp`, `ipsec`, `interface`, `firewall`) over DirectBridge or MuxConn with per-target `driftCheckTimeout`.
3. **Dataplane inspection (`fib-kernel`, `fib-vpp`, `ike/engine`):**
   - `fib-kernel`: snapshots `installed`, `forwarding`, `mplsSwaps`, `mplsForwarding`, `staleMPLS` under `f.mu.RLock()`, lists kernel routes (`listZeRoutes()`) and kernel protocol-250 `AF_MPLS` routes (`listZeMPLSSwaps()`), compares both IPv4/IPv6 (at each metric, the gateway and labels of every path as one text, `wantedForwarding` against `listedForwarding` or `nexthopForwarding`) and MPLS (`missing`, `extra`, `mismatch` on out-labels/next-hop/pop device, excluding `staleMPLS`; handles `EAFNOSUPPORT`/`EOPNOTSUPP` via `errMPLSNotSupported`).
   - `fib-vpp`: checks `f.retired`, `f.replayCompleted.Load()`, and `f.batcher.busy()` under `f.mu` / atomic state (returning `unavailable` if disconnected/replaying/batching); dumps `ze-fib-vpp` IP routes via `dumpSourceRoutes` (under `beginLongRead`) and MPLS table 0 via `dumpLabelTable`; compares each route with the paths VPP acknowledged (`sentRecord`), every path in full and both `eos=0`/`eos=1` label positions, for `missing`, `extra`, `mismatch` capped at `MaxFindingsPerSubsystem`; asks VPP for each IP route that is not listed (`judgeUnlisted`, at most 1,024), and does not judge one that another source hides. What it leaves out is in AC-3.
   - `ike/engine`: calls `ObserveDataplane()` (mapping `errDataplaneChanging` to `StatusUnavailable`), evaluates `driftingPeersFrom(observation)` (one-directional missing expected Child SA check), and emits `KindMissing` findings (`Subject: peerName`, `Expected: in/out SPIs`, `Actual: "absent"`).
4. **Warning bus & Prometheus update (`internal/core/drift`):** For each returned `Report`:
   - Increments `ze_dataplane_drift_checks_total{subsystem,status}`.
   - On `StatusDrifted`: updates `ze_dataplane_drift_findings{subsystem}` to `float64(rep.Drifted)` (or `len(rep.Findings)` when `Drifted == 0`) and calls `report.RaiseWarningFix("drift", CodeDoctorDataplaneDrift, rep.Subsystem, summaryMsg, "ze show system drift")` when newly drifted or when finding count/summary changed.
   - On `StatusClean`: sets `ze_dataplane_drift_findings{subsystem}` to `0` and calls `report.ClearWarning("drift", CodeDoctorDataplaneDrift, rep.Subsystem)` if previously warned.
   - On `StatusUnavailable` or `StatusError`: calls `findings.Delete(rep.Subsystem)` (never publishing `0`) and preserves any existing active warning on the report bus so intermittent read failures do not clear known drift.
   - On a subsystem that is no longer declared: deletes its findings series, and clears its warning once it has stayed undeclared for ten minutes.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hub Engine ↔ Internal/Forked Plugins (`fib-kernel`, `fib-vpp`, `ike`) | Existing `ze-plugin-callback:drift-check` (`rpc.DriftCheckOutput`) and Stage 1 `DriftSubsystems` over DirectBridge / MuxConn | No |
| Plugin ↔ Kernel Netlink / GoVPP Binary API | Read-only dumps (`RouteList`, `XfrmStateList`, `IPRouteV2Dump`, `MplsRouteDump`) under `beginLongRead` / generation locks | No |
| `internal/core/drift` ↔ Report Bus & Prometheus | In-process `report.RaiseWarningFix`/`ClearWarning` (`CodeDoctorDataplaneDrift`) and `metrics.Registry` (`GaugeVec` / `CounterVec`) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `pkg/`, `cmd/`, and `test/` across `.go`, `.yang`, `.sh`, and `.py` for `"drift-subsystems"`, `"drift-check"`, and `"DriftCheckOutput"` (positive controls: `pkg/plugin/rpc/types.go` `DeclareRegistrationInput.DriftSubsystems`, `internal/core/ipc/yang/ze-plugin-callback.yang` `rpc drift-check`, `internal/component/plugin/server/drift.go` `collectPluginDrift`, `internal/component/plugin/stage1/stage1_validators.go` `ValidateDriftSubsystemDecls`). Result: **no wire protocol or RPC payload fields change**. Existing `DeclareRegistrationInput.DriftSubsystems`, `ze-plugin-callback:drift-check`, `rpc.DriftCheckOutput`, and `rpc.DriftFinding` already carry subsystem names, status (`clean`, `drifted`, `unavailable`, `error`), `checked`, `drifted`, `truncated`, `findings` (`subject`, `kind`, `expected`, `actual`, `detail`), and `error`. No external non-Go/Python/shell readers exist for `drift-check` outside the plugin server.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `ze-plugin-callback:drift-check` (`rpc.DriftCheckOutput`) | writer (plugin SDK) | `pkg/plugin/sdk/sdk_callbacks.go` (`(*Plugin).OnDriftCheck`) | Marshals `rpc.DriftCheckOutput` over callback transport | Preserve unchanged; `fib-vpp` and `ike` implement existing `OnDriftCheck` signature |
| `ze-plugin-callback:drift-check` (`rpc.DriftCheckOutput`) | reader (plugin server) | `internal/component/plugin/server/drift.go` (`collectPluginDrift`, `driftReportFromRPC`) | Decodes callback response into `drift.Report` | Preserve unchanged |
| Stage 1 `drift-subsystems` (`DeclareRegistrationInput.DriftSubsystems`) | writer / reader | `pkg/plugin/rpc/types.go` (`DeclareRegistrationInput`), `internal/component/plugin/stage1/stage1_validators.go` (`ValidateDriftSubsystemDecls`), `internal/component/plugin/server/drift.go` (`registerPluginDriftSubsystems`) | Validates `MaxDriftSubsystemsPerPlugin` = 16 and registers subsystem targets | Preserve unchanged; `fib-vpp` adds `"fib-vpp"` and `ike` adds `"ipsec"` |

### Integration Points
- `cmd/ze/hub/main.go` and `cmd/ze/hub/main_reload.go` - `drift.Start()`, `defer drift.Stop()`, and `drift.SetInterval(time.Duration(sc.DiagnosticsDriftInterval) * time.Second)` on startup and reload (`runEngine`).
- `cmd/ze/hub/main_system.go` (`prepareStandaloneTelemetry`) - calls `drift.SetMetricsRegistry(reg)` on both of its paths; `cmd/ze/hub/register_telemetry.go` (`metrics.StartExporter`) does the same for a reload that adds `bgp` and `telemetry` together.
- `internal/component/config/system/yang/ze-system-conf.yang` & `internal/component/config/system/system.go` - `container diagnostics` / `leaf drift-interval`, extracted into `SystemConfig.DiagnosticsDriftInterval`.
- `internal/plugins/fib/kernel/` (`fibkernel.go`, `mplsentry.go`, `mplsentry_linux.go`, `mplsstale.go`, `drift.go`) - compact `mplsForwarding` intended state map and `mplsListDetailsBackend` netlink listing audited in `checkDrift`.
- `internal/plugins/fib/vpp/` (`register.go`, `fibvpp.go`, `routesource.go`, `mpls.go`) - `DriftSubsystems: []string{"fib-vpp"}`, `p.OnDriftCheck`, compact intended-route/label spec retention, `beginLongRead` VPP dump audit.
- `internal/component/ike/engine/register.go` & `health_drift.go` - `DriftSubsystems: []string{"ipsec"}`, `p.OnDriftCheck` delegating to `ObserveDataplane` and `driftingPeersFrom`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Hub drives `drift` monitor -> `drift.CheckAll` -> `plugin/server.collectPluginDrift` -> `OnDriftCheck` -> owner netlink/VPP/XFRM readbacks; no cross-package kernel/VPP shortcuts |
| No unintended coupling (components stay isolated) | Yes | `internal/core/drift` stays leaf (receives `time.Duration` and `metrics.Registry` via setters; imports no `config`, `fib`, `ike`, or `vpp`) |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `drift.CheckAll`, `CodeDoctorDataplaneDrift`, `report.RaiseWarningFix`/`ClearWarning`, `fib-vpp` `dumpSourceRoutes`/`dumpLabelRoutes`, and `ike` `ObserveDataplane`/`driftingPeersFrom` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | BGP UPDATE hot path untouched; FIB/IKE readbacks allocate only on slow diagnostic/5m sweep path with findings capped at `MaxFindingsPerSubsystem` (64) |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | `fib-vpp` and `ike` declare `DriftSubsystems` and `OnDriftCheck` in plugin registration; `drift` discovers them via `RemoteLister`/`RemoteCollector` |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | Searched all `OnDriftCheck`, `DriftSubsystems`, `SetMetricsRegistry`, and `diagnostic.RegisterEventCode` sites; `drift` keeps zero hardcoded subsystem lists and `ze.system.diagnostics.drift-interval` derives automatically from YANG |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Generic `ze.<path>` config-path override automatically supplies `ze.system.diagnostics.drift-interval` and `--system-diagnostics-drift-interval` for a new `system/diagnostics/drift-interval` YANG leaf | `docs/architecture/config/environment.md` and `internal/component/config/config_path_override_test.go` (`ze.system.dns.timeout`) | `drift-interval` overrides would need explicit override table registration or claim entry | Unit test `TestSystemDiagnosticsDriftIntervalSchemaAndOverride` exercising YANG default, config parse, env override, and CLI flag override | confirmed: the test passes, and the leaf needed no override table and no registration (`0f3050b07a`) |
| A-2 | `dumpSourceRoutes` with `fibSourceName` (`ze-fib-vpp`) plus `dumpLabelRoutes` returns all and only routes `fib-vpp` owns, and VPP returns normalized path fields matching `toFibPath` | `docs/architecture/fib/fib-vpp-route-ownership.md` and `internal/plugins/fib/vpp/routesource.go` | Spurious `mismatch` findings on normal VPP path resolution (e.g. `SwIfIndex` or weight normalization) | Unit tests against `fib-vpp` normalized comparator and fake GoVPP channel; adjust comparison normalization before landing if live VPP differs | broken, then handled (`5fd5f8a639`). `TestVPPDriftDeployment` on VPP v26.06: the compared path fields come back as Ze sent them, apart from two forms that `appendPath` reads as one (the interface of a discard, and Implicit NULL on an egress pop). But the dump of `ze-fib-vpp` leaves out a prefix that another source forwards, so `hiddenRoute` asks VPP for each route that is not listed |
| A-3 | Linux netlink `AF_MPLS` route dumps return `MPLSDst`, `Protocol`, `NewDst`, `Via`, and `LinkIndex` reliably on supported kernels and return `EAFNOSUPPORT` or `EOPNOTSUPP` when MPLS is disabled | `internal/plugins/fib/kernel/mplsentry_linux.go` (`listZeMPLSSwaps`, `addMPLSSwap`) | Kernel MPLS mismatch could miss an attribute or report false `mismatch` on pop output interface | `listZeMPLSSwaps` unit tests with a fake netlink handle + Linux kernel MPLS integration verification | confirmed for the fields: `TestMPLSIntegration_DriftCheck` on a live kernel and `TestListZeMPLSSwapsReadsEachField`, both on Linux on 2027-01-01 (`35cfd8bf20`, `178dbb0824`). The two error codes are not the only sign of no MPLS: such a kernel can also answer an empty list with no error, so an empty list also asks `kernelcap.MPLS` (`TestListZeMPLSSwapsTellsNoMPLSFromNoLabel`) |
| A-4 | A default 5-minute (`300s`) periodic sweep with `beginLongRead` VPP annotation does not overload CPU or trigger VPP stall detection even on large route tables | `internal/plugins/fib/vpp/routesource.go` (`beginLongRead`) and Thomas's approval of YANG-configurable `drift-interval` | Slow kernel/VPP dumps on >1M routes could raise latency during a sweep | `docs/research/vpp-deployment-reference.md`, Facts: `ip_route_v2_dump` holds VPP's worker barrier, 4.494 s for 1,000,000 routes and 600 tables. The sweep does not trip stall detection, but VPP stops forwarding while it runs. Put to Thomas, who kept the periodic checks for every subsystem, with interval `0` to turn them off (C-4) | broken |
| A-5 | `system` config subtrees extracted by `system.ExtractSystemConfig` in `cmd/ze/hub` satisfy `internal/component/config/claims` audit or need one `hub-handler` / `system` claim | `internal/component/config/claims/claims.go` and `cmd/ze/hub/main.go` (`runEngine`) | `config/claims` test fails on unclaimed `system/diagnostics` subtree | Run `TestConfigSchemaRootsClaimed` (`internal/component/plugin/all/config_claims_test.go`), which reads the live schema, right after adding the YANG leaf and register the claim if needed. The tests of `internal/component/config/claims` read fixtures and cannot answer this | confirmed: `TestConfigSchemaRootsClaimed` passes with the leaf in the schema, and no claim was added (`0f3050b07a`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A full-table FIB dump stops VPP forwarding while it runs (about 4.5 s for 1,000,000 routes), consumes high CPU, or trips the VPP liveness monitor | Traffic loss on VPP every `drift-interval`, rising sweep duration, or VPP slow-read logs during a tick | The stop itself is accepted (C-4) and the guides name it. Default `drift-interval` is 300s, and `0` turns the periodic check off; one check at a time, sweep deadline `30s`; `beginLongRead` keeps the dump from being taken for a loss of VPP, and does not shorten it |
| R-2 | Transient startup convergence, replay, or in-flight batcher queues in `fib-vpp` / `fib-kernel` trigger false `drifted` warnings | `drifted` findings right after daemon start or VPP reconnect | The first sweep waits one full interval. `fib-vpp` returns `StatusUnavailable` before `replayCompleted` or while `batcher` is non-empty, and leaves out the routes and labels that AC-3 names. `fib-kernel` leaves out what a previous run left, IP routes (`staleRoutes`) and labels (`staleMPLS`), while the startup sweep still owns it. Both leave a route or label that changes during the read to the next check |
| R-3 | `ze_dataplane_drift_findings` emits `0` when a dataplane is `unavailable` or returns `error`, masking broken monitoring | Grafana/Prometheus shows `0` drifted routes while the VPP or kernel data plane is down | Strictly call `findingsVec.DeleteLabelValues(subsystem)` (or equivalent `Delete`) on `unavailable` and `error`, and increment `ze_dataplane_drift_checks_total{subsystem,status}` |
| R-4 | Transient `unavailable`/`error` tick clears a previously active `CodeDoctorDataplaneDrift` warning from the report bus | Warning disappears during a VPP restart even though drift was never verified fixed | Clear `CodeDoctorDataplaneDrift` warning only when `StatusClean` is observed, when background sweeps are turned off, or when the subsystem has stayed undeclared for ten minutes: a plugin that restarts is undeclared for a moment too |
| R-5 | Monitor goroutine leak or data race with `SetInterval`, `SetMetricsRegistry`, or shutdown | `go test -race ./internal/core/drift/...` hangs or flags races | Mirror `watchdog.go` `lifecycleMu` + leaf `mu` locking, select on `ctx.Done()` and wake channel, wait on `<-done` in `Stop()`, verify under `-race` |
| R-6 | Kernel without `AF_MPLS` support masks healthy IPv4/IPv6 drift results or causes continuous errors | Host/CI container without `mpls_router` reports `StatusError` on every `fib-kernel` check | Distinguish `EAFNOSUPPORT`/`EOPNOTSUPP` as `errMPLSNotSupported`: ignore when `f.mplsSwaps` is empty so IPv4/IPv6 still reports accurately; report `StatusUnavailable` if `f.mplsSwaps` is non-empty |
| R-7 | Concurrent IPsec Child SA install/rekey races cause false SAD drift warnings | Flapping `"ipsec"` drift findings during periodic IKE rekeys | Reuse `ObserveDataplane()` generation lock (`errDataplaneChanging` -> `StatusUnavailable`) and one-directional `driftingPeersFrom` (old SAs permitted during RFC 7296 rekey) |
| R-8 | Report-bus raise for `CodeDoctorDataplaneDrift` fails `./le arch doctor-coverage check` | Doctor-coverage gate fails on unregistered event code | Call `diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorDataplaneDrift})` in `internal/core/drift/register.go` `init()` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Also when it is right, each `fib-vpp` check stops VPP forwarding while VPP lists its routes: about 4.5 seconds for 1,000,000 routes, every 300 seconds by default. `drift-interval 0` turns the periodic check off, and a manual check has the same cost. Thomas accepted this (C-4). If the checks are wrong: false or noisy `CodeDoctorDataplaneDrift` warnings on the report bus, inaccurate `ze_dataplane_drift_*` metrics, and extra CPU. The checks never change kernel/VPP/XFRM forwarding state. AC-7 and AC-8 do change what `fib-vpp` sends to VPP: if they are wrong, a labeled route loses a next hop, or a route of Ze is removed that should stay. AC-9 only reads and changes nothing that is sent: if it is wrong, a healthy route gives a false `mismatch`. |
| How is it reverted? | A revert of the feature commits (zero persisted on-disk format changes). AC-7 landed in `5fd5f8a639`, AC-8 in `e06085d9f2` and AC-9 in `a476a6695d`. |
| Who else touches this path? | `internal/component/cmd/show/drift.go`, `internal/core/drift/register.go`, `internal/component/plugin/server/drift.go`, and ongoing VPP/MPLS specs touching `fib/vpp` and `fib/kernel` (the `OnDriftCheck` additions are read-only; AC-7 changes `sendRoute` and AC-8 changes the stale sweep of `fib-vpp`). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `cmd/ze/hub` startup, telemetry bind, and reload (`system diagnostics drift-interval`) | -> | `drift.Start` / `drift.SetInterval` / `drift.SetMetricsRegistry` / `drift.Stop` | `TestHubDriftMonitorWiring` |
| `ze-system-conf.yang` (`system/diagnostics/drift-interval`) + env/CLI override | -> | `system.ExtractSystemConfig` (`DiagnosticsDriftInterval`) | `TestSystemDiagnosticsDriftIntervalSchemaAndOverride` |
| `internal/plugins/fib/vpp` `engineRegistration()` (`DriftSubsystems`) | -> | `p.OnDriftCheck` -> `(f *fibVPP).checkDrift()` | `TestFibVPPDriftCheckWiring` |
| `internal/plugins/fib/kernel` `OnDriftCheck` (`DriftSubsystems: ["fib-kernel"]`) | -> | `checkDrift()` auditing both `f.installed` and `f.mplsSwaps` | `TestFIBKernelDriftMPLSAndIPWiring` |
| `internal/component/ike/engine` `p.Run` registration (`DriftSubsystems: ["ipsec"]`) | -> | `p.OnDriftCheck` -> `ObserveDataplane` + `driftingPeersFrom` | `TestIKEDriftCheckWiring` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Background drift sweep runs (`drift.Start`) and a registered subsystem transitions `clean` -> `drifted` -> `clean` | Report bus receives a deduplicated warning under `CodeDoctorDataplaneDrift` (source `"drift"`, subject = subsystem, fix `"ze show system drift"`) on entry into `drifted`, updates `ze_dataplane_drift_findings{subsystem}` to drifted count, clears the warning on `clean` (findings gauge = `0`), and increments `ze_dataplane_drift_checks_total{subsystem,status}` per tick | Steady `clean` ticks emit no warning event to avoid flooding the report bus |
| AC-2 | Any subsystem check returns `StatusUnavailable` or `StatusError` during a periodic sweep | `ze_dataplane_drift_findings{subsystem}` is deleted (absent from Prometheus scrape), `ze_dataplane_drift_checks_total{subsystem,status}` increments under `"unavailable"` or `"error"`, and any previously active `CodeDoctorDataplaneDrift` warning remains active | None; emitting `0` on an unreadable dataplane hides blind spots from operators and alerting |
| AC-3 | `fib-vpp` is active, and an IP route, a labeled push or an MPLS table 0 entry in VPP is missing, extra, or has other paths than VPP acknowledged | `drift.Check(ctx, "fib-vpp")` and `drift.CheckAll(ctx)` return `StatusDrifted` with accurate `missing`, `extra`, and `mismatch` findings capped at `MaxFindingsPerSubsystem` (`64`), wrapping VPP dumps in `beginLongRead`. Every path shape is compared in full: gateways with and without an interface, interfaces alone, lookups in another table, label pops, discards, backups and label stacks | Returns `StatusUnavailable` when Ze cannot tell: no writer or no connection to VPP, before `replayCompleted`, while `batcher` holds queued writes, without MPLS table 0, or while an earlier check still runs; and when during the check the connection is lost, the writer is replaced, more than 65,536 routes or labels change, or a VPP table is removed. A prefix that another VPP source hides is not judged and not counted in `checked`, because VPP does not say whether it holds Ze's route there. The exception is a check where VPP lists more than 1,024 of Ze's IP routes as absent: it asks for none of them and counts all as `missing`, hidden ones included. Left out, because another report covers them: leftovers of a previous run (`routes.stale`, `labelStale`), removals that VPP refused, and `routeFailures`. The IP route under a steered prefix is left out because steering hides it. Path weight, path order and the uniform flag of a label never count |
| AC-4 | `fib-kernel` holds intended `f.mplsSwaps` / `mplsForwarding` differing from kernel `AF_MPLS` protocol-250 state | `checkDrift` reports `missing`, `extra`, and `mismatch` (`outLabels`, `nextHop`, or pop interface/table) findings alongside IPv4/IPv6 under `"fib-kernel"` | Excludes tracked `f.staleMPLS`; when kernel returns `EAFNOSUPPORT`/`EOPNOTSUPP` with empty `f.mplsSwaps`, IPv4/IPv6 drift remains accurate (and returns `StatusUnavailable` only when intended swaps exist) |
| AC-5 | `ike/engine` has an active peer whose Child SA is missing from kernel SAD (`ObserveDataplane`) | `"ipsec"` appears in `drift.Subsystems()`, `CheckAll` and `show system drift \| limit subsystem ipsec` report `StatusDrifted` with `KindMissing` findings naming each drifted peer, and `errDataplaneChanging` yields `StatusUnavailable` | Extra/old Child SAs coexisting during RFC 7296 Section 2.8 rekey remain permitted (one-directional check matching `health_drift.go`) |
| AC-6 | Operator configures `system { diagnostics { drift-interval <N>; } }` or sets `ze.system.diagnostics.drift-interval` / `--system-diagnostics-drift-interval` | Values `0..86400` validate (default `300`); `<0`, `>86400`, or non-integers are refused at validate/commit/reload; `0` disables background sweeps while keeping on-demand `show system drift`; updates apply live on boot and reload | None |
| AC-7 | A labeled route reaches `fib-vpp` with two or more paths to one next hop, for example two label stacks through one gateway | VPP gets one path for each next hop: the first primary path to it, or the first path when all are backups. Every flow leaves with the labels of the path that it uses, and every other next hop of the route is sent as given | The traffic through that next hop uses the first stack alone, because VPP keeps one stack for each next hop; the log says so once. A route with no label keeps all its paths. When the first path to the next hop has no label, that path is the one sent |
| AC-8 | After a restart VPP still holds a route of the previous run, under a prefix that another VPP source forwards, for example a connected network | The writer marks the prefix as it opens and asks VPP to remove Ze's own route there when the network instance is due, so VPP does not forward by the leftover once the other route goes (RFC4724-4.1-6). The route of the other source stays. A writer that takes an adopted VPP over takes the marks too | A prefix announced again before the sweep keeps its route. The leftovers of an instance that still waits for its route selection stay until it completes. A removal that VPP refuses or does not answer leaves the route, and `doctor-fib-vpp-stale-route` counts it |
| AC-9 | `fib-kernel` installed a route, labeled or not, with one path or several, and the kernel holds another next hop or other labels at the wanted metric | `checkDrift` reports one `mismatch` with the next hop and labels of each path on both sides, for example `192.0.2.1 push 16001` expected and `192.0.2.1 push 16009` actual. A label where Ze wants none counts, and so does a label that is gone. Every form of route that Ze writes stays clean while the kernel holds it as sent, the three kinds of Task item 7 included, with `net.ipv4.nexthop_compat_mode` 0 or 1 | Not compared: the weight and the device of a path, the path MTU, the Service SID, the table a route redirects to, and a bypass push in a private table. Not expected back, because Ze does not send it: the labels of a discard route or of a route with a Service SID, the next hop of a discard route, and a fast-reroute backup. A nexthop object that cannot be read is named as unreadable, never taken for a path without labels |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs router with default `system diagnostics drift-interval 300` while a kernel MPLS swap or VPP route disappears silently | `cmd/ze/hub` `drift.Start` -> periodic `CheckAll` -> `OnDriftCheck` (`fib-kernel`/`fib-vpp`) -> `report.RaiseWarningFix(CodeDoctorDataplaneDrift)` + `ze_dataplane_drift_findings` | `TestDriftMonitorTransitionsAndNoFalseZero`, `TestHubDriftMonitorWiring` |
| 2 | Runs `show system drift` or `ze doctor` on a VPP or IPsec router | `show system drift` / `checkDataplaneDrift` -> `drift.CheckAll` -> `plugin/server.collectPluginDrift` -> `fib-vpp` / `ipsec` `OnDriftCheck` -> formatted findings or `unavailable` | `TestFibVPPDriftCheckWiring`, `TestIKEDriftCheckWiring`, functional `.ci` test |
| 3 | Sets `system { diagnostics { drift-interval 60; } }` or `0` (or env/CLI override) and reloads | `ze-system-conf.yang` -> `ExtractSystemConfig` -> `cmd/ze/hub` reload -> `drift.SetInterval` updates worker cadence without restart | `TestSystemDiagnosticsDriftIntervalSchemaAndOverride`, `TestHubDriftMonitorWiring` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDriftMonitorTransitionsAndNoFalseZero` | `clean -> drifted -> unavailable -> clean` transitions: report-bus raise/retain/clear, `ze_dataplane_drift_findings` delete on `unavailable`/`error`, `ze_dataplane_drift_checks_total` increments | |
| `TestDriftMonitorLifecycleRace` | `Start`, `SetInterval`, `SetMetricsRegistry`, `Stop` idempotency, zero goroutine leak, clean `-race` execution | |
| `TestDriftEventCodeRegistered` | `CodeDoctorDataplaneDrift` registered with both `diagnostic.Register` and `diagnostic.RegisterEventCode` (`doctor-coverage`) | |
| `TestSystemDiagnosticsDriftIntervalSchemaAndOverride` | `system/diagnostics/drift-interval` default (`300`), valid `0`/`86400`, refusal out of range, `CLI > env > config > default` override | |
| `TestHubDriftMonitorWiring` | Hub boots with extracted `DiagnosticsDriftInterval`, binds `metrics.Registry`, applies updated interval on reload, stops on shutdown | |
| `TestFibVPPIPAndMPLSDrift` | `fib-vpp` fake backend: clean, missing/extra/mismatch IP routes & push labels, missing/extra/mismatch MPLS table 0 (`eos=0`/`eos=1`), stale exclusion, replay/batcher `unavailable`, cap 64 | |
| `TestFibVPPDriftCheckWiring` | `engineRegistration().DriftSubsystems` includes `"fib-vpp"` and SDK callback dispatches `OnDriftCheck` | |
| `TestFIBKernelDriftMPLS` | `fib-kernel` `checkDrift`: clean, missing, stale extra, mismatched out-labels/next-hop/pop device, `staleMPLS` exclusion, `EAFNOSUPPORT` handling alongside IPv4/IPv6 | |
| `TestIKEDriftCheckCleanMissingAndChanging` | `ike` `OnDriftCheck`: clean, missing Child SA `KindMissing` findings sorted by peer, `errDataplaneChanging` -> `StatusUnavailable` | |
| `TestIKEDriftCheckWiring` | `ike` Stage 1 registration includes `DriftSubsystems: ["ipsec"]` and `OnDriftCheck` answers | |
| `TestFibVPPDriftUnlistedRoute`, `TestFibVPPDriftLookupBound` | AC-3: an unlisted route is missing unless another source hides it, and one check asks VPP for at most 1,024 routes | green |
| `TestFibVPPOneLabelStackPerNextHop`, `TestFibVPPLeftOutStackLoggedOnce` | AC-7: the paths VPP is sent for each mix of next hops, labels and backups, and one log line | green |
| `TestVPPHiddenLeftoverGoesWithItsInstance` | AC-8, RFC4724-4.1-6: the hidden leftover goes with its instance and not before, and the route of the other source stays | green |
| `TestVPPMarksTheLeftoversAnotherSourceHides`, `TestVPPHiddenMarksNeedAWholeDump` | AC-8, RFC4724-4.1-2: what the writer marks as it opens, and no mark after a partial read | green |
| `TestVPPHiddenRemovalAnswers`, `TestVPPAdoptedWriterSweepsHiddenLeftovers`, `TestVPPHiddenSweepLetsRoutesThrough` | AC-8: each answer of VPP to a removal, the marks an adopting writer takes over, and routes that arrive during the sweep | green |
| `TestFIBKernelDriftPushLabels` | AC-9: a wrong, missing, unexpected, reordered or exchanged label, and a path that is gone, each give one `mismatch` with both sides | green |
| `TestFIBKernelDriftPushFormsClean` | AC-9: each healthy form is clean, several paths and a discard route with a next hop included | green |
| `TestListedForwarding` (Linux) | AC-9: the gateway and labels read from each form of a listed route, a next hop of the other address family included | green |
| `TestDriftReadsBackWhatTheBackendWrites` (Linux) | AC-9: every form the backend builds reads back clean, nexthop objects included, and a label changed in an object is one `mismatch` | green |

### Live Tests
Each one needs a Linux host. The VPP tests also need the image `ze-vpp-deployment:latest`.

| Test | Validates | Status |
|------|-----------|--------|
| `TestMPLSIntegration_DriftCheck` | AC-4 and AC-9 on a live kernel: swap, pop to a next hop, pop into the main table and into a VRF, and pushes read back clean, then one finding for each change | green on 2027-01-01 |
| `TestMPLSIntegration_PushDriftOverIPv6` | AC-9 on a live kernel: IPv6 pushes, IPv4 pushes over an IPv6 next hop, and groups of both families are clean in both nexthop modes | green on 2027-01-01 |
| `TestVPPDriftDeployment` | AC-3 and AC-7 on VPP v26.06: every path shape reads back clean, one finding for each change, and labels in every bucket of a route with two stacks through one gateway | green on 2027-01-01 |
| `TestVPPHiddenLeftoverDeployment` | AC-8 on VPP v26.06: a leftover under a connected network is removed, and VPP does not forward by it once the network goes | green on 2027-01-01 |

No live test of `fib-kernel` reads the labels of both members of a multipath route on the wire today: `TestFIBECMPMemberLabelsOnWire` fails before it reads a packet, when it deletes its own route, at the same line with and without AC-9.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `system/diagnostics/drift-interval` (`uint32` seconds) | `0..86400` | `0`, `86400` | `-1` (non-uint32) | `86401` |
| `MaxFindingsPerSubsystem` truncation in `fib-vpp` and `fib-kernel` | `0..64` reported findings | `64` (exact cap, `Truncated=false` vs `65` -> `Truncated=true`) | N/A | `65` (capped at `64`, `Truncated=true`, total `Drifted=65`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `drift-coverage` | `test/plugin/drift-coverage.ci` | Start a router with `system diagnostics drift-interval 1`. `show system drift` lists `fib-kernel` and `ipsec`, `show doctor` gives the reason of an unread `ipsec`, the background check repeats, and the bounds of `drift-interval` hold. It does not cover `fib-vpp`, which needs root and Ze's own VPP: the live tests above do | green, 80 of 80 under load (`63f9d779c7`) |

## Subsystems changed

- `internal/core/drift` - proactive monitor worker, transition report-bus warnings, `RegisterEventCode` for `CodeDoctorDataplaneDrift`, push-model Prometheus metrics (`ze_dataplane_drift_findings`, `ze_dataplane_drift_checks_total`)
- `internal/component/config/system` - add `system { diagnostics { drift-interval <0..86400>; } }` YANG leaf and extract `DiagnosticsDriftInterval` in `SystemConfig` / `ExtractSystemConfig`
- `internal/plugins/fib/kernel` - store compact `mplsForwarding` intended spec and extend `checkDrift` + `mplsListBackend` to audit `AF_MPLS` protocol-250 swaps/pops; compare the next hop and labels of each path of an IP route (AC-9)
- `internal/plugins/fib/vpp` - register `DriftSubsystems: ["fib-vpp"]` and `OnDriftCheck` auditing normalized VPP IP/push routes and MPLS table 0 swaps/pops via `ze-fib-vpp`; send one path for each next hop of a labeled route (AC-7); mark and remove the leftovers that another VPP source hides (AC-8)
- `internal/component/ike/engine` - register `DriftSubsystems: ["ipsec"]` and `OnDriftCheck` reusing `ObserveDataplane` and `driftingPeersFrom`
- `cmd/ze/hub` - wire `drift.Start`, `drift.Stop`, `drift.SetInterval` (startup and reload), `drift.SetMetricsRegistry`, and claim `system/diagnostics` if required by `config/claims`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/config/system/yang/ze-system-conf.yang` (`container diagnostics`, `leaf drift-interval`) |
| YANG validation constraints | Yes | `internal/component/config/system/yang/ze-system-conf.yang` (`type uint32 { range "0..86400"; }`, `default 300`, distinct `ze:help` & `description`) |
| YANG custom validators | No | Native `uint32` range `0..86400` suffices |
| CLI commands/flags | Yes | `--system-diagnostics-drift-interval` automatically derived from YANG path override (`docs/architecture/cli/command-namespacing.md`); `show system drift` command tree unchanged |
| CLI grammar (keyword before value) | N-A | No new CLI verbs or positional tokens added |
| Editor autocomplete | Yes | Automatic for `system diagnostics drift-interval` via YANG schema |
| Functional test for new RPC/API | Yes | Functional verification of `show system drift`, `ze doctor`, and `system diagnostics drift-interval` (`test/plugin/drift-coverage.ci`, drafted outside `test/` per `/ze-test`) |
| Pipe completeness | N-A | `show system drift` already uses standard command pipe filtering (`limit subsystem`) |
| Env var registration | Yes | `ze.system.diagnostics.drift-interval` derives automatically from YANG config path override (`docs/architecture/config/environment.md`); no `environment/` leaf added |
| Doctor check for runtime dependencies | No | Reuses existing netlink, GoVPP, and XFRM dependencies; no new socket/binary/module |
| Doctor code per problem class | Yes | `CodeDoctorDataplaneDrift` (`doctor-dataplane-drift`) in `internal/core/drift/register.go`, adding `diagnostic.RegisterEventCode` for proactive `"drift"` report-bus raises at `DoctorPhaseRuntime` |
| Prometheus counters/metrics | Yes | `ze_dataplane_drift_findings{subsystem}` (`GaugeVec`, deleted on `unavailable`/`error`) and `ze_dataplane_drift_checks_total{subsystem,status}` (`CounterVec`) in `internal/core/drift` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP family/attribute spec |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/system-readiness.md` / diagnostics remain at existing level; proactive drift closes a release fix gap |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md` and `docs/config-reference.md` (add `system { diagnostics { drift-interval } }`, Phase 2) |
| 3 | CLI command added/changed? | No | `show system drift` command syntax is unchanged; `docs/guide/production-diagnostics.md` lists new covered subsystems |
| 4 | API/RPC added/changed? | No | Existing `ze-plugin-callback:drift-check` and `ze-cmd:show-system-drift` RPC schemas are unchanged |
| 5 | Plugin added/changed? | Yes | `docs/guide/vpp.md` and `docs/guide/mpls.md` note `fib-vpp` and `fib-kernel` MPLS drift coverage (Phase 3) |
| 6 | Has a user guide page? | Yes | `docs/guide/production-diagnostics.md`, `docs/guide/health-checks.md`, `docs/guide/monitoring.md`, `docs/guide/ipsec.md` (Phase 2-4) |
| 7 | Wire format changed? | No | Census above confirms zero wire format changes |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `sdk.Registration.DriftSubsystems` and `p.OnDriftCheck` unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | AC-8 changes how `fib-vpp` meets RFC4724-4.1-2 and RFC4724-4.1-6. Both have new discrimination records and verdicts (`e06085d9f2`); the text and the status of the rows in `standards/rfc/short/rfc4724.md` are unchanged. RFC 7296 rekey safety preserved |
| 10 | Test infrastructure changed? | No | Reuses existing `.ci` runner and Go test doubles |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `grep` across `website/compare/` shows no drift-coverage comparison claim altered |
| 12 | Internal architecture changed? | Yes | `docs/architecture/diagnostics/production-diagnostics.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`, `docs/architecture/mpls/mpls-kernel.md` (Phase 2-4) |
| 13 | Route metadata keys added/changed? | No | Touches no route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/guide/monitoring.md` and `docs/architecture/diagnostics/production-diagnostics.md` document `ze_dataplane_drift_findings` and `ze_dataplane_drift_checks_total` (Phase 2) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Existing `fib-kernel`, `fib-vpp`, and `ike` plugins gain `DriftSubsystems` declarations only |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors` found anchors in `docs/architecture/diagnostics/production-diagnostics.md`, `docs/guide/production-diagnostics.md`, `docs/guide/health-checks.md`, `docs/guide/configuration.md`, `docs/config-reference.md`, `docs/guide/monitoring.md`, `docs/guide/mpls.md`, `docs/guide/vpp.md`, `docs/guide/ipsec.md`, `docs/architecture/core-design.md`, `docs/architecture/doctor-and-health-checks.md` (`checkDrift`, `listZeMPLSSwaps`, `ze-system-conf.yang`, `CodeDoctorDataplaneDrift`); unaffected docs (`docs/comparison.md`, `docs/architecture/decisions/001-pull-model-metrics.md`, `features/*`) keep accurate descriptions |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/production-diagnostics.md` lists only `(firewall, fib-kernel, and interface)` and `show system drift \| limit subsystem ...` examples; update in Phase 4 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: grep -rn "show system drift\|doctor-dataplane-drift" docs/ features/ website/` and `./le doc pages list path internal/core/drift` | No feature declaration lists `fib-kernel`/`fib-vpp` drift internals | N/A |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/production-diagnostics.md`, `docs/guide/health-checks.md`, `docs/guide/monitoring.md`, `docs/guide/configuration.md`, `docs/config-reference.md` | Lists only `firewall`, `fib-kernel`, `interface` for `show system drift` / `doctor-dataplane-drift`; lacks `system diagnostics drift-interval` and `ze_dataplane_drift_*` metrics | Phase 2, Phase 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: grep -rn "show system drift\|doctor-dataplane-drift" website/` (only historical fragment & blog narrative) | No evergreen website guide or FAQ page enumerates drift subsystems | N/A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: grep -rn "drift" docs/comparison.md website/compare/` | No comparison matrix row claims specific drift subsystems | N/A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `none: grep -rn "drift" ../wiki/` | No wiki page mentions dataplane drift | wiki sync |

## Design presentation

### What changes

Operators gain end-to-end silent drift protection across every active
dataplane. First, `system { diagnostics { drift-interval <0..86400>; } }`
(default 300 seconds, `0` disables background sweeps, overridable via
`ze.system.diagnostics.drift-interval` and `--system-diagnostics-drift-interval`)
configures a single bounded background monitor started and stopped by
`cmd/ze/hub`. Each tick runs `drift.CheckAll`, emits or clears
`doctor-dataplane-drift` warnings on the report bus when subsystems enter or
leave `drifted`, and exports push-model Prometheus metrics
(`ze_dataplane_drift_findings{subsystem}` and
`ze_dataplane_drift_checks_total{subsystem,status}`) while deleting the findings
gauge whenever a dataplane is `unavailable` or `error` so monitoring never sees a
false `0`. Second, `fib-kernel` audits `AF_MPLS` protocol-250 swaps/pops
(missing, extra, and out-label/next-hop/pop-device mismatches) beside IPv4/IPv6;
`fib-vpp` registers `"fib-vpp"` auditing VPP IP/push routes and MPLS table 0
entries via `ze-fib-vpp`; and `ike` registers `"ipsec"` auditing active Child
SAs via `ObserveDataplane`.

On VPP each check has a cost: VPP forwards nothing while it lists its routes,
about 4.5 seconds for 1,000,000 routes. By default this happens every 300
seconds. `drift-interval 0` stops the periodic checks, and a manual check still
works (C-4).

### Before and after

1. **Background drift monitoring & configuration (`system diagnostics drift-interval`):**
   - *Before:* Drift is only checked when an operator or AI runs `show system drift` or `ze doctor`; no Prometheus drift gauges or proactive report-bus warnings exist.
   - *After:* Daemon runs `drift.CheckAll` every 300s by default (tunable via `system { diagnostics { drift-interval 60; } }`, `ze.system.diagnostics.drift-interval=60`, or `--system-diagnostics-drift-interval 60`, or `0` to disable), raises/clears `doctor-dataplane-drift` warnings on transitions, and exposes `ze_dataplane_drift_findings` / `ze_dataplane_drift_checks_total`. On VPP each run stops forwarding while VPP lists its routes, about 4.5 seconds for 1,000,000 routes.
2. **`fib-kernel` `AF_MPLS` coverage:**
   - *Before:* `show system drift | limit subsystem fib-kernel` checks only `f.routes` (IPv4/IPv6); a missing, stale, or mismatched MPLS swap is ignored.
   - *After:* `fib-kernel` checks both IPv4/IPv6 routes and `AF_MPLS` protocol-250 swaps/pops, reporting missing labels, stale extra labels, and out-label/next-hop/pop mismatches under `"fib-kernel"`.
3. **`fib-vpp` & `"ipsec"` coverage in `show system drift`:**
   - *Before:* `show system drift` lists only `firewall`, `fib-kernel`, and `interface`; VPP routes/labels and IPsec SAD state do not appear.
   - *After:* `show system drift` also includes `fib-vpp` (IP + MPLS table 0) and `ipsec` (missing expected Child SAs, or `unavailable` while `errDataplaneChanging`).
4. **Labeled routes with two label stacks through one gateway, on VPP (AC-7):**
   - *Before:* part of the flows left the router as plain IP, without labels.
   - *After:* every flow leaves with the labels of the first path, and the log says once that a stack was left out.
5. **Leftovers under a prefix that another VPP source forwards (AC-8):**
   - *Before:* a route of the previous run stayed in VPP with no report, and forwarded once the other route went.
   - *After:* Ze removes it with the other leftovers of its network instance. When VPP refuses, `ze doctor` counts it.
6. **A push with wrong labels in the kernel (AC-9):**
   - *Before:* with `192.0.2.1 push 16001` wanted and `192.0.2.1 push 16009` in the kernel, `show system drift | limit subsystem fib-kernel` was `clean`. A healthy route with several paths was a `mismatch`.
   - *After:* the wrong label is one `mismatch` that shows both texts, and the healthy route is clean.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Env-only `ze.drift.interval` with no YANG leaf (Design Option B rejected at gate) | Thomas selected adding a `system { diagnostics { drift-interval } }` YANG leaf plus env/CLI override so config persistence and CLI help work uniformly |
| Presence-only (`missing`/`extra` only) checks for `AF_MPLS` and `fib-vpp` | Selected full `missing` + `extra` + `mismatch` because silent out-label or next-hop mismatches are the exact fault class missed by existence checks |
| Separate `"fib-kernel-mpls"` and `"fib-vpp-mpls"` subsystems | Selected one subsystem per dataplane owner (`fib-kernel`, `fib-vpp`, `ipsec`) to halve per-tick plugin RPCs and match operator expectations on `limit subsystem fib-kernel` |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Configuration surface for background drift sweep interval | (a) Env-only `ze.drift.interval` (default 5m, 0 disables); (b) YANG leaf `system diagnostics drift-interval` + env override | Selected (b): YANG leaf under `system diagnostics` plus env override (`2026-12-31`) |
| C-2 | Comparison depth for `fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS) | (a) Full `missing` + `extra` + `mismatch` with compact intended specs & normalized VPP path comparison; (b) Presence-only (`missing` + `extra`) | Selected (a): full `missing` + `extra` + `mismatch` (`2026-12-31`) |
| C-3 | Drift subsystem naming granularity | (a) One subsystem per owner (`fib-kernel`, `fib-vpp`, `ipsec`); (b) Split MPLS into separate `-mpls` subsystems | Selected (a): one subsystem per owner (`2026-12-31`) |
| C-4 | Whether the periodic sweep checks VPP, which stops forwarding while it lists its routes | (a) Only when an operator names `fib-vpp`; (b) Off by default on VPP; (c) In the periodic sweep like every other subsystem | Selected (c): "we should have periodic checks (which an operator should be able to turn off by changing the frequency to 0) and manual one-off checks" (`2027-01-01`) |

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** — add `system/diagnostics/drift-interval` YANG leaf and `SystemConfig.DiagnosticsDriftInterval` extraction; add `drift.Start`/`Stop`/`SetInterval`/`SetMetricsRegistry` scaffolding and `diagnostic.RegisterEventCode(CodeDoctorDataplaneDrift)`; register `DriftSubsystems` and `OnDriftCheck` hooks in `fib-vpp` and `ike/engine`; wire hub boot/reload/shutdown lifecycle in `cmd/ze/hub` and write failing wiring tests (`TestSystemDiagnosticsDriftIntervalSchemaAndOverride`, `TestHubDriftMonitorWiring`, `TestFibVPPDriftCheckWiring`, `TestIKEDriftCheckWiring`, `TestFIBKernelDriftMPLSAndIPWiring`).
   - Verify: wiring tests fail before implementation bodies are completed; `./le arch doctor-coverage check` and `internal/component/config/claims` remain clean.
2. **Phase 2: Proactive monitor, metrics & `system/diagnostics/drift-interval`** — implement periodic sweep loop in `internal/core/drift`, report-bus warning transitions (`RaiseWarningFix` on `drifted`, clear only on `clean`), push-model Prometheus metrics (`ze_dataplane_drift_findings` deleted on `unavailable`/`error`, `ze_dataplane_drift_checks_total`), YANG validation/extraction + live hub reload `drift.SetInterval`.
   - Tests: `TestDriftMonitorTransitionsAndNoFalseZero`, `TestDriftMonitorLifecycleRace`, `TestDriftEventCodeRegistered`, `TestSystemDiagnosticsDriftIntervalSchemaAndOverride`, `TestHubDriftMonitorWiring`.
   - Verify: `go test -race ./internal/core/drift/... ./internal/component/config/system/... ./cmd/ze/hub/...` pass.
3. **Phase 3: `fib-kernel` `AF_MPLS` & `fib-vpp` IP/MPLS drift checkers** — store compact `mplsForwarding` intended state and extend `mplsListBackend` / `checkDrift` in `fib-kernel` (excluding `staleMPLS`, handling `EAFNOSUPPORT`/`EOPNOTSUPP`); store compact intended IP/push/MPLS specs in `fib-vpp` and implement normalized `dumpSourceRoutes` + `dumpLabelRoutes` comparison in `OnDriftCheck` under `beginLongRead` with replay/batcher `unavailable` guards and `MaxFindingsPerSubsystem` truncation.
   - Tests: `TestFIBKernelDriftMPLS`, `TestFibVPPIPAndMPLSDrift`, boundary tests at 64/65 findings.
   - Verify: unit tests pass in `internal/plugins/fib/kernel` and `internal/plugins/fib/vpp`.
4. **Phase 4: IPsec `"ipsec"` drift checker, docs & functional verification** — connect `ObserveDataplane` / `driftingPeersFrom` to `"ipsec"` `OnDriftCheck` (mapping `errDataplaneChanging` to `StatusUnavailable`), update all affected architecture and guide docs listed in the Public Pages / Documentation Update Checklists, draft and promote functional test for `show system drift`, `ze doctor`, and `system diagnostics drift-interval`.
   - Tests: `TestIKEDriftCheckCleanMissingAndChanging`, `TestIKEDriftCheckWiring`, functional `.ci` test.
   - Verify: scoped tests across all 6 directories pass and docs/anchors check clean.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has an implementation and test verified via symbol lookup |
| Feature completeness | `cmd/ze/hub`, `system/diagnostics/drift-interval`, `fib-kernel`, `fib-vpp`, and `ike/engine` all connected end to end |
| Correctness | No `0` findings gauge emitted on `unavailable`/`error`; active warnings preserved across transient `unavailable`; `staleMPLS`/`routes.stale`/`labelStale` excluded |
| Naming | Lowercase `kebab-case` everywhere (`drift-interval`, `fib-kernel`, `fib-vpp`, `ipsec`, `doctor-dataplane-drift`) |
| Data flow | `internal/core/drift` imports neither `config` nor any FIB/IKE package; plugins declare `DriftSubsystems` and answer `OnDriftCheck` |
| Operator errors and doctor codes | `CodeDoctorDataplaneDrift` registered via `diagnostic.Register` and `diagnostic.RegisterEventCode`; `system diagnostics drift-interval` validation uses native YANG range with clear help/description (`ai/rules/user-facing-errors.md`) |
| Rule: Goroutine lifecycle | Single bounded worker goroutine in `internal/core/drift` selecting on `ctx.Done()` and wake channel, joined cleanly in `Stop()` (`ai/rules/goroutine-lifecycle.md`) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `internal/core/drift`: monitor loop, report-bus transitions, `RegisterEventCode`, Prometheus gauges | `go test -race ./internal/core/drift/...` and `./le arch doctor-coverage check` |
| `internal/component/config/system`: `system diagnostics drift-interval` YANG + `SystemConfig` extraction | `go test ./internal/component/config/system/... ./internal/component/config/claims/...` |
| `cmd/ze/hub`: startup, telemetry bind, reload interval apply, shutdown stop | `go test ./cmd/ze/hub/...` (`TestHubDriftMonitorWiring`) |
| `internal/plugins/fib/kernel`: `AF_MPLS` protocol-250 audit inside `checkDrift` | `go test ./internal/plugins/fib/kernel/...` (`TestFIBKernelDriftMPLS`) |
| `internal/plugins/fib/kernel`: next hop and labels of each path compared | `go test ./internal/plugins/fib/kernel/...` (`TestFIBKernelDriftPushLabels`, `TestFIBKernelDriftPushFormsClean`), and on Linux `TestListedForwarding`, `TestDriftReadsBackWhatTheBackendWrites` and the two `TestMPLSIntegration` tests of Live Tests |
| `internal/plugins/fib/vpp`: `fib-vpp` IP + MPLS drift checker | `go test ./internal/plugins/fib/vpp/...` (`TestFibVPPIPAndMPLSDrift`) |
| `internal/plugins/fib/vpp`: one path for each next hop of a labeled route, and no hidden leftover | `go test ./internal/plugins/fib/vpp/...` (`TestFibVPPOneLabelStackPerNextHop`, `TestVPPHiddenLeftoverGoesWithItsInstance`), and on a live VPP `TestVPPDriftDeployment` and `TestVPPHiddenLeftoverDeployment` |
| `internal/component/ike/engine`: `"ipsec"` drift checker via `ObserveDataplane` | `go test ./internal/component/ike/engine/...` (`TestIKEDriftCheckCleanMissingAndChanging`) |
| Documentation & source anchors updated | `./le doc consistency` and grep on `docs/guide/production-diagnostics.md` / `docs/architecture/diagnostics/production-diagnostics.md` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Bounded memory and cardinality | Findings capped at `MaxFindingsPerSubsystem` (`64`); subsystem metric labels come strictly from registered subsystem names (never attacker/wire strings) |
| Read-only inspection safety | `OnDriftCheck` performs zero dataplane mutations; VPP dumps use `beginLongRead`; periodic sweeps are single-flight and `30s`-bounded |
| Input validation | `system diagnostics drift-interval` bounded `0..86400` in YANG native `uint32` range |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Functional test fails | Check AC -> IMPLEMENT or DESIGN |
| 3 fix attempts failed | Stop, report approaches, ask Thomas |

## Design Insights
- Separating `errMPLSNotSupported` (`EAFNOSUPPORT`/`EOPNOTSUPP`) from hard netlink errors in `fib-kernel` keeps Linux hosts without `mpls_router` accurate for IPv4/IPv6 while avoiding blind `unavailable` noise unless intended MPLS swaps exist.
- Excluding tracked startup leftovers (`staleMPLS`, `routes.stale`, `labelStale`, `routeFailures`) prevents duplicate error/drift alerts during normal convergence.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| YANG leaf `system diagnostics drift-interval` + automatic `ze.*` override | Env-only `ze.drift.interval` | Thomas selected YANG leaf for persistence and standard config/CLI parity |
| Full `missing` + `extra` + `mismatch` for MPLS and `fib-vpp` | Presence-only `missing`/`extra` | Prevents silent traffic blackholing/misdirection via wrong out-labels or mismatched next-hops |
| One subsystem per owner (`fib-kernel`, `fib-vpp`, `ipsec`) | Separate `-mpls` subsystems | Matches operator commands and halves per-tick plugin RPC traffic |

## Known Limitations
- Linux firewall (`nftables`) readback drift checking (`AuditTables` reading kernel tables back to verify installed sets/chains) is tracked separately in `plan/journal/check-cannot-see-the-change-it-looks-for.md` and `plan/post-release/features/spec-doctor-coverage-10-forwarding.md` (AC-60).
- Dedicated IPsec doctor diagnostic codes (`doctor-ipsec-dataplane-drift` and `doctor-ipsec-dataplane-unknown`) are tracked in `plan/post-release/features/spec-doctor-coverage-3-access-security.md` (AC-35).
- A `fib-vpp` check stops VPP forwarding while VPP lists its routes, and near 1,000,000 routes it can pass the 5-second limit of one check and answer `error`. Thomas accepted the periodic check with this cost (C-4). The guides say so and name `drift-interval 0`.
- The `fib-kernel` check does not compare the weight and the device of a path. A group that loses one of two paths with the same gateway and labels on different devices looks whole. It also leaves out a bypass push in a private table, because the route listing leaves those tables out.
- A label next hop that sits behind a router is still sent to VPP as directly attached: `attachedPathInterface` (`internal/plugins/fib/vpp/mpls.go`) ignores the gateway of the path it finds. This is older than this work and not fixed. The label sources use connected next hops, so nobody is known to meet it.
- The `fib-vpp` check cannot see a route of Ze that is missing under a prefix that another VPP source forwards. VPP forwards by the other source there, so the missing route changes no traffic until that source goes.
- When VPP lists more than 1,024 of Ze's IP routes as absent, the `fib-vpp` check asks for none of them and counts all as `missing`, hidden ones included.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-2: the dump of `ze-fib-vpp` was taken to list every route of Ze | VPP lists a prefix only under the source that forwards it. The check of `44ba19f82b` reported such a route as `missing` on a healthy router | `TestVPPDriftDeployment` on VPP v26.06 | `hiddenRoute` asks VPP for each route that is not listed (`5fd5f8a639`). The sweep had the same gap, fixed as AC-8 (`e06085d9f2`) |
| assumption | A-4: a periodic dump was taken to cost VPP nothing that matters | `ip_route_v2_dump` holds the worker barrier, so VPP stops forwarding while it lists its routes | The Facts of `docs/research/vpp-deployment-reference.md`, read while `fib-vpp` was written | Put to Thomas, who kept the periodic check (C-4). The guides name the cost and `drift-interval 0` |
| approach | The main session told an agent to hide the mismatch on two label stacks through one gateway, as a form that VPP gives back changed | The finding was true: VPP sent the second path out with no label | `show ip fib` of that route on the live VPP | The comparison of labels came back, and Ze sends one path for each next hop (AC-7, `5fd5f8a639`) |
| approach | `config_backend_test.go` registered a kernel interface backend on every system except a Linux integration build, and was tested on the Mac alone (`35cfd8bf20`) | On Linux other tests of the package import the real backend under the same name, so the second registration panicked and no unit test ran there | The package run on the Linux server | The file is built on other systems only (`178dbb0824`) |
| approach | The `fib-kernel` check did not compare the labels of a push. This was first recorded as a limitation | The decision of 2026-12-31 forbids an MPLS check that ignores wrong out-labels, so the comparison was owed | The design judge, which refused the text that said both checks audit the pushes | AC-9 compares the labels of each path |
| approach | The `fib-kernel` check compared the next hop that Ze asked for with the one gateway of the listed route | The kernel lists no such gateway for several paths, for a next hop of the other address family, or for a discard route, so these healthy routes gave a `mismatch`, and the background check would have warned on them | Reading the code for AC-9 | AC-9 reads every path from where the kernel names it, and `TestDriftReadsBackWhatTheBackendWrites` holds the two sides together |

## Review Gate

### Run 1
| Check | Outcome | Findings |
|-------|---------|----------|
| | | |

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path <dir>/` over each directory of Subsystems changed, and the `drift-coverage` test of `./le test functional plugin`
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

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only
