# Spec: doctor-coverage-7-bgp-plugins

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Post-release by owner ruling of 2026-12-04: no implemented feature fails to work as advertised without it |
| RFC gaps | - |
| Depends | `spec-doctor-coverage-1-audit-and-gate`: the `runtime` doctor phase, `Diagnostic.Fix` and the doctor-coverage gate (landed in commits ce58dddf53 and fc96556110), and its `doctor-recent-events` check (`internal/component/doctor/checks_recent_events.go`). What this spec once took from the plugin-infra child 12 has landed, and that spec is closed (removed in `2aad3e85eb`), so no AC here waits on it: the raise route a forked plugin uses, `sdk.Plugin.RaiseIssue` and `ClearIssue` (`pkg/plugin/sdk/report.go`) over `rpc.MethodReportIssue` (`rpc report-issue` in `internal/core/ipc/yang/ze-plugin-engine.yang`, the `engineOps` entry `opReportIssue`; commit `d19b10fa01`); the event-code registration `diagnostic.RegisterEventCode`, which `report-issue` and `doctor-recent-events` read; the codes `doctor-internal-defect`, `doctor-plugin-setup-failed`, `doctor-plugin-stopped` and `doctor-plugin-external-unsupported`; the `RunsInProcessOnly` registration field with its `plugin-external-in-process` check; and `registry.RecordSetup` with its `plugin-setup` check. `plan/post-release/features/spec-doctor-coverage-11-hub-engine.md`: the `config-plugin-verify` declaration of its `hub-runtime` check (its AC-34, for AC-76 here). The route field it plans for `DoctorCheckContext` (its AC-1 and A-2) is not waited on: the local halves of AC-4 and AC-25 read `DaemonConfig`, on `diagnostic.DoctorCheckContext` since `bf11f78c9c` and added to `registry.DoctorCheckContext` by the closing change of this spec. `plan/post-release/features/spec-doctor-coverage-15-system.md` AC-19 adds `doctor-bgp-irr-stale-data` to the existing `filter_irr` runtime check `bgp-filter-irr-stored-copies`, the check AC-42 and AC-43 here extend too. The former BMP warning prerequisite is fulfilled by `fa74dc4c00` (A-5). |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `spec-doctor-coverage-1-audit-and-gate` (AC-6, AC-9). Umbrella: `plan/post-release/features/spec-doctor-coverage-0-umbrella.md`.

## Task

`ze doctor` reports every problem class of the BGP plugins (`internal/component/bgp/plugins/*`, door `ai/doors/bgp-plugins.md`) with its cause in plain words and the command that fixes it, on every surface through the daemon. Every Warn and Error line in these packages names its doctor code (O-2 of the parent: no exempt marker), so `./le arch doctor-coverage` counts it covered.

The rows come from `plan/audits/doctor-problem-inventory.md`, section "bgp-plugins" (slices A6 and A7): 66 class rows, 65 gap and 1 covered. This spec takes them as follows:

| Rows | Count | Disposition |
|------|------:|-------------|
| A6 classes for `rib`, `adj_rib_in`, `rs`, `rr`, `bmp` | 32 | 30 get an AC; the `statistics-timeout` row was false, and the defect it hid, the leaf's YANG description, was fixed by `0359f97915` (AC-69 dropped, "Defects owned here"); the `route-action redistribute` warning was removed by `fa74dc4c00`, which makes the schema refuse the value (A-5) |
| A7 classes B2 to B35 | 34 | 33 get an AC; B25 is covered by `bgp-peer-no-role` and gets no AC (its log line still carries the code, AC-72) |
| Plugin stopped (A6 first row, A7 B1) | merged | "A configured plugin is not running" (inventory, "Merged rows"), landed with plugin-infra child 12 as the `plugin-stopped` check under `doctor-plugin-stopped`; the A7 lines' code is AC-79, moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` |
| OPEN unreadable (A6) | merged | bgp-engine area child, A5 C5 (inventory, "Merged rows") |
| "Not problem classes" groups | 12 | one AC per group (AC-73 to AC-84): each line carries the named code |
| AC-9 rows | 0 | none: `bgp-bmp-collectors`, `bgp-peer-no-role` and `bgp-rpki-cache-servers` read only the config tree and a host probe, so `post-config` is right for all three (both slices, "AC-9") |

Every runtime check here reads the plugin's own state inside the plugin's own process, reached through the plugin protocol (`ze-plugin-callback:doctor-check`), never through a Go call from the daemon: each of these plugins can run as a forked process (`ai/doors/system.md`, "A plugin can run in another process").

## Required Reading

### Architecture Docs

Every door this spec names except `ai/doors/system.md` was deleted by `324e5fce4a` on 2026-12-13. The constraints quoted from them below are as the design read them before that.

- [ ] `ai/doors/system.md` - the process boundary, registration, user-facing errors
  → Constraint: a plain Go call into a plugin's package works internal and silently reads an empty copy when the plugin runs forked; a check reaches plugin state through the protocol
  → Constraint: "A backend that cannot apply a config exactly refuses it at verify. It never approximates" (AC-57 refuses at verify as well as reports; the values of AC-34 and AC-66 are refused earlier, by the schema)
- [ ] `ai/doors/bgp-plugins.md` - the BGP plugins
  → Constraint: "Every one can run in another process", so a runtime doctor check is declared in the `sdk.Registration` the running plugin sends at Stage 1 and answered by `OnDoctorCheck`
  → Constraint: the door's "A plugin declares twice, and both must agree" holds for commands and pipe aliases (`./le plugin declarations check` compares only those), and NOT for doctor checks: each doctor check has exactly one declaration route since commit 149497ce12. A config-phase check is a `registry.DoctorCheckDef` (or a `diagnostic.RegisterDoctorCheck`, as `bgp-bmp-collectors` and `bgp-rpki-cache-servers` are); a live-state check is a Stage 1 `rpc.DoctorCheckDecl`. `validateDoctorCheckDef` refuses a `registry.DoctorCheckDef` in the `runtime` phase, and `refuseDoctorCheckDeclaredTwice` refuses a Stage 1 check whose name the plugin's registry row also holds
  → Constraint: "A barrier or a report is about timing, never about permission": the session-ready rows report a fence held, never a refusal
- [ ] `ai/doors/plugin-infra.md` - SDK and process protocol
  → Constraint: "One engine-op entry per RPC" (`plugin/server/dispatch_registry.go` `engineOps`); the event raise is the existing entry `rpc.MethodReportIssue` (`opReportIssue`, commit `d19b10fa01`), with its YANG `rpc report-issue` in `internal/core/ipc/yang/ze-plugin-engine.yang`, and this spec adds none
  → Constraint: "A field or method name in `rpc` is wire"; the plugin protocol owes no backward compatibility before the first release (`ai/META-DECISIONS.md`), so every in-tree plugin is rebuilt with it
  → Constraint: "The SDK stays generic": the raise is one SDK method, carrying no BGP knowledge
- [ ] `ai/doors/core.md` - core registries
  → Constraint: Each new plugin-owned code is registered once by its owner through `diagnostic.Register`. The declaring check names its codes in `Codes`.
- [ ] `ai/doors/bgp-engine.md` - the engine the plugins extend
  → Constraint: "Never name a plugin package from the reactor": the engine route-server grant check lives in `bgp/config`, which already imports `reactor`. The plugins leave that check in place (AC-16).
- [ ] `ai/doors/system-plugins.md` - the model plugin `ddos-detect`
  → Constraint: "A plugin owns its whole surface": its doctor checks live in its folder
- [ ] `ai/doors/le-tooling.md` - the doctor-coverage gate and the test runner
  → Constraint: a package test runs through `./le job run` with its feature tags (`ze_bgp`, plus `ze_bmp` for `bmp`)
- [ ] `ai/doors/forwarding.md`, "The report bus is process-local too"
  → Constraint: "a warning a forked plugin raises never reaches `show warnings`" when it raises through `internal/core/report` in its own process; a transient class reaches the daemon's bus only through `sdk.Plugin.RaiseIssue` (`report-issue`), called directly or through the plugin's `issuequeue`
- [ ] `docs/architecture/doctor-and-health-checks.md` - phases, owners, the two tests per check
  → Constraint: a unit test in the owning package proves the check fires only on its condition and emits its registered code; a functional test exposes it through `show doctor` or `ze doctor --json`
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: problem, why, then the fixing command on its own line (`Diagnostic.Fix`, the command alone)
- [ ] `spec-doctor-coverage-1-audit-and-gate`, Data Flow amendments
  → Decision: 2a (amended): The owning plugin registers each event code with `diagnostic.RegisterEventCode`. The `doctor-recent-events` check declares those registered codes and renders each event under its own code.
  → Decision: 1b: a `runtime` registry check gets only `Platform`; a runtime check reads its owner's live state, never a config tree

**Key insights:**
- `collectDoctorChecksFrom` (`internal/component/doctor/cmd/show.go`, called by `answerDaemonDoctor` under `HandleDoctor`) "calls every check a running plugin declared, whatever its phase", through `CallDoctorCheck`, internal or forked, and runs on the daemon route only; that is the route every runtime check here takes. `runPluginRegistryChecks` runs the `registry.DoctorCheckDef` checks of the config phases (a runtime one is refused at registration) in whichever process answers: the operator's own on the local route, and the daemon on the daemon route, where `doctor.Answer` runs `runChecks` too. So the config checks here register there, and each of them also runs inside the daemon on `show doctor`
- `internal/plugins/ddos/detect/register.go` is the in-tree model of a plugin carrying both kinds, under two different check names: a `registry.DoctorCheckDef` (`ddos-detect-flow-source`, post-config, config tree) and an `sdk.Registration` `DoctorChecks` entry (`rateFeedCheckDecl`) answered by `p.OnDoctorCheck` (runtime state). One name declared on both routes is refused at Stage 1 (`refuseDoctorCheckDeclaredTwice`, commit 149497ce12), so a plugin here that has a local and a runtime half of one class carries two checks with two names
- Stage 1 bounds a plugin's declared checks (`validateDoctorCheckDecls`, `internal/component/plugin/server/startup.go`): at most 32 checks (16 until `8ad92bc682`), each with 1 to 16 codes, every code `doctor-` prefixed, the name kebab-case, the order 0 to 9999
- A config check and a runtime check that report one fact under one code both run on `show doctor` (the config phase runs in the daemon too), so such a pair would draw two rows there; the config half answers on route `local` only: it reports nothing when `DaemonConfig` on its check context is true, which says that the running daemon checks its own configuration. A bind probe run inside the daemon fails on every port the daemon itself serves (`docs/architecture/doctor-and-health-checks.md`, "The phase decides what a check may read"), which makes this mandatory for AC-25
- `report.RaiseError` and `report.RaiseWarning` (`internal/core/report/report.go`) write the bus of the calling process, so a forked plugin that calls them raises into a copy nothing reads. The route that reaches the daemon exists (commit `d19b10fa01`): `sdk.Plugin.RaiseIssue` and `ClearIssue` (`pkg/plugin/sdk/report.go`) send `rpc.MethodReportIssue` (`ze-plugin-engine:report-issue`, `pkg/plugin/rpc/report.go`), one `engineOps` entry (`opReportIssue`) answered the same internal and forked; the daemon names the source from the plugin's authenticated name, refuses a code `diagnostic.RegisterEventCode` did not register, and bounds raises to `rpc.ReportRaisesPerWindow` per `rpc.ReportRaiseWindow`. A plugin that meets a problem on a goroutine that must not wait raises through `internal/component/plugin/issuequeue` (`rs` `warnLifecycle`, `gr` `reportOpenDecodeFailure`, `adj_rib_in` `reportComplexNLRIKeyErrorLocked`). This spec adds no RPC: every transient AC calls that route
- `doctor-recent-events` draws every row as a warning whatever the event's severity ("the event already happened and its owner may have recovered"), so a transient AC below never makes the box read not ready

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/registry/doctor.go` - `DoctorCheckDef{Name, Phase, Order, Dependencies, Platforms, Codes, Check}`, `PluginDoctorChecks`; `DoctorCheckContext{Tree, ConfigDir, Platform, DaemonConfig}` (`DaemonConfig`, true when the running daemon checks its own configuration, is added by the closing change of this spec); `validateDoctorCheckDef` requires the `doctor-` prefix on every code and refuses phase `runtime` ("declare it in the sdk.Registration DoctorChecks and answer it with OnDoctorCheck", commit 149497ce12)
- [ ] `internal/component/doctor/cmd/show.go` - `HandleDoctor` calls `answerDaemonDoctor`, which runs `doctor.Answer` (the config phases, compiled-in plugin `registry.DoctorCheckDef` checks included) with a runtime step of `doctor.RunRuntimeChecks` then `collectDoctorChecksFrom`; `collectDoctorChecksFrom` calls each Stage 1 declared check through `doctorCheckSource.CallDoctorCheck`, skipping the calling plugin, under `perCheckTimeout` (5 s) and `maxDiagnosticsPerCheck` (64)
- [ ] `internal/component/plugin/server/startup.go` - Stage 1: `validateDoctorCheckDecls` (bounds above) and `refuseDoctorCheckDeclaredTwice` (a Stage 1 check whose name the plugin's registry row holds is refused)
- [ ] `internal/component/bgp/plugins/bmp/bmp_locrib.go` - a Loc-RIB Route Monitoring write that fails toward a collector logs Warn and calls `report.RaiseError` in its own process, both under the generic `doctor-recent-events` code (commit eb3efdecee), so a forked bmp's event never reaches the daemon (A-2)
- [ ] `internal/component/bgp/plugins/rs/worker.go` - `workerPool.backpressure` is clear-on-read (`BackpressureDetected`, dispatch polling); `workerPool.inBackpressure` holds the keys in backpressure now, cleared at the 10% low-water mark
- [ ] `pkg/plugin/sdk/sdk_callbacks.go` - `OnDoctorCheck(DoctorCheckHandler)` answers `ze-plugin-callback:doctor-check`
- [ ] `pkg/plugin/rpc/types.go` - `DoctorCheckDecl{Name, Phase, Order, Dependencies, Platforms, Codes}`; `DoctorPhaseRuntime` "run only on the daemon route"
- [ ] `internal/plugins/ddos/detect/register.go` - the model above (`OnDoctorCheck`, `sdk.Registration.DoctorChecks`)
- [ ] `internal/core/report/report.go` - `RaiseWarning`, `RaiseError`, `Warnings`: a package store of the calling process
- [ ] `internal/component/doctor/checks_recent_events.go` - `recentEventsCheck` (runtime, `doctor-recent-events`), `checkRecentEvents`, `groupRecentEvents`, `recentEventsDiagnostic`: one warning row per (severity, source, code, subject) with count and last time; the row keeps the bus code only when `diagnostic.Lookup` knows it
- [ ] `internal/component/plugin/server/dispatch_registry.go` - `engineOps`, "the single source of truth for plugin->engine runtime RPCs", holding `metrics-publish`, `report-issue` (`opReportIssue`), `update-route`, `dispatch-command`
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang` - `rpc report-issue` (raise or clear one problem under the plugin's authenticated name; a code that is not a registered event code is refused, and so are more than 60 raises from one plugin in one minute), `rpc metrics-publish` and the other plugin-to-engine RPCs
- [ ] `pkg/plugin/sdk/report.go`, `pkg/plugin/rpc/report.go` - `Issue`, `RaiseIssue`, `ClearIssue`; `MethodReportIssue`, the field bounds and `ReportRaisesPerWindow` (commit `d19b10fa01`)
- [ ] `internal/component/bgp/plugins/rib/rib_advertise_diagnostic.go`, `rib/rib_next_hop_doctor.go`, `rib/rib_received_drop.go`, `rib/rib_remote.go` - the four `bgp-rib` runtime checks (`advertiseDoctorCheck`; `doctorCheck` dispatching `unresolvedNextHopDoctorCheck`, `unresolvedSRv6SIDDoctorCheck`, `nextHopMetricsDoctorCheck`; `receivedDropDoctorCheck`), and the forked RIB's metric failure: `igpDistance` notes a failed lookup (`noteMetricFailure`) and answers distance 0, `reportRemoteMetricIssue` raises or clears a warning through `RaiseIssue`, and `runRemoteMetrics` raises an error event (`reportRemoteMetricFailure`) before it closes the plugin when the mandatory feed fails, all under `doctor-bgp-next-hop-metrics`
- [ ] `internal/component/bgp/plugins/rr/replay_diagnostic.go` - `bgp-rr-replay` (`doctor-bgp-rr-replay`): per peer `optionalReplayErr` (warning), `sourceOutputDebt`, `targetOutputDebt` and `replayDebt` (error), `workErr`, and the validation queue's `failed`; `reportOptionalReplay` raises through `RaiseIssue`
- [ ] `internal/component/bgp/plugins/rs/lifecycle_diagnostic.go` - `bgp-rs-lifecycle` (`doctor-bgp-rs-lifecycle`): per peer `replayFailure` and `sourceReleaseOwed`, `unknownOutputs`, `settlementOwed`, all errors, fix `ze show bgp rs status`; `warnLifecycle` raises one error event per report window through the plugin's `issuequeue`
- [ ] `internal/component/bgp/plugins/filter_irr/doctor.go` - `bgp-filter-irr-stored-copies` (runtime; `doctor-bgp-irr-stored-copy-unreadable`, `-stored-copy-behind`, `-interest-unsaved`) answered by `answerDoctorCheck` from `byASN` and the reader generation; the event codes `doctor-bgp-irr-invalid-peer` and `doctor-bgp-irr-readmit-confirm-failed`
- [ ] `internal/component/bgp/plugins/epe/epe_doctor_label.go` - `bgp-epe-label-entries` (runtime, `mplsfib.CodeDoctorNoWriter`) from the label refusals `Source` keeps
- [ ] `internal/component/bgp/plugins/gr/doctor.go`, `gr/register.go`, `gr/gr.go` - `bgp-gr-capability` (post-config, Order 2135, `doctor-bgp-gr-capability`, `checkGRCapabilityConfig`): clamped timers, a family list past the RFC 4724 or RFC 5492 length, an unknown family, or one `nlrisplit.Supported` refuses, judged from the config tree; `reportOpenDecodeFailure` logs Warn and raises an error event under `doctor-bgp-gr-capability-decode` through the plugin's `issuequeue`, rate-limited per peer and capability kind
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_complex.go` - `reportComplexNLRIKeyErrorLocked` logs Warn and raises an error event under `doctor-bgp-adj-rib-in-nlri-key-failed` for a complex NLRI whose storage key cannot be derived
- [ ] `internal/component/bgp/plugins/bmp/register_doctor_codes.go` - the bmp event codes `doctor-bmp-rib-sync-failed`, `doctor-bmp-receiver-session-error`, `doctor-bmp-sender-delivery-failed`
- [ ] `internal/core/diagnostic/codes.go` - code metadata entries (`doctor-rpki-unreachable`, `doctor-bmp-unreachable`, `CodeDoctorRecentEvents`)
- [ ] `internal/component/bgp/plugins/bmp/doctor.go` - `bmpDoctorCheck` (`bgp-bmp-collectors`, post-config, `doctor-bmp-unreachable`), registered with `diagnostic.RegisterDoctorCheck`: warns only when no configured collector accepts a TCP connection from the host
- [ ] `internal/component/bgp/plugins/bmp/receiver.go` - `applyReceiverConfig` holds no `route-action redistribute` warning any more (the schema refuses the value, `fa74dc4c00`, A-5); `bindReceiverListeners` refuses the apply on a failed bind with an `opererr` naming the address and leaves the running listeners, and keeps no record of the failure; `acceptLoop` logs Warn at `max-sessions` and on an accept failure, with no code, and keeps the active count in a local variable
- [ ] `internal/component/bgp/plugins/bmp/statistics.go` - `setStatisticsTimeout` starts one ticker per interval; `sendStatisticsReports` writes one Statistics Report per established peer to every collector (commit 10d66f9dbd)
- [ ] `internal/component/bgp/plugins/bmp/sender_config.go` - the sender apply calls `setStatisticsTimeout` with the `statistics-timeout` leaf
- [ ] `internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang` - the `statistics-timeout` description states what the ticker sends: 0 sends none, a value above 0 sends one report per established peer to every collector each round, and a change bounces the monitored peers. Commit `0359f97915` rewrote it, added `TestBMPStatisticsTimeoutDescription` and marked its journal row fixed; `docs/guide/bmp.md` agrees with it
- [ ] `internal/component/bgp/plugins/rs/server.go` - `RunRouteServer` logs `rr plugin failed` when its SDK run fails (journal row below)
- [ ] `internal/component/bgp/reactor/peer_forward_facts.go` - `rsRelaySendProcessName`, `rsRelayReceiveGranted`, `reportRSRelayGrants`: over the compiled delivery graph (`DeliveryGraph()`, `SendersForPeer`, `ReceiversForPeer`) and a process whose plugin declares `registry.RelaysOnRSFastPath` with a matching claim scope, the reactor warns once per snapshot when a fast-path peer's bus block lacks `send bgp:update (direction received)` toward that endpoint or `receive bgp:update` from it, and names the bus block line that grants it; no commit refuses it, so the A6 grants row stays (the slice's open question, answered)
- [ ] `internal/component/plugin/types_bgp.go` - holds no peer-to-process binding type any more (`PeerInfo` and the peer state types): a grant is a bus permission the delivery graph compiles, so a grant check resolves it the way the delivery graph does
- [ ] `internal/component/bgp/plugins/role/register.go` - `bgp-peer-no-role` as a `registry.DoctorCheckDef` (post-config, Order 2130); `InProcessConfigVerifier: verifyRoleConfig`
- [ ] `internal/component/bgp/plugins/filter_irr/config.go` - `peersMissingRouteRefresh`, `peersMissingRefreshGrant` already compute B9's answer from the parsed config
- [ ] `internal/component/bgp/plugins/rpki/rtr_session.go` - the non-fatal RTR Error Report line carries the attribute `code` holding the RTR error code, which the gate reads as a doctor code (inventory, "Shared mechanisms", item 4)

The A6 and A7 slice rows (`tmp/session/2026-11-09-223019/scratch/audit/A6-bgp-plugins-rib.md`, `A7-bgp-plugins-rest.md`) and the inventory name each class's source sites and the state it reads; this spec cites their files and symbols, and the implementer re-reads each producer before its phase.

**Behavior to preserve:**
- every existing check of this area keeps its name, phase, order and the codes it declares, and an AC that extends one only adds a code or a finding to it (Existing Mechanisms says which): config phase `bgp-bmp-collectors`, `bgp-peer-no-role`, `bgp-rpki-cache-servers`, `bgp-gr-capability`; runtime `bgp-rib-selected-output`, `bgp-rib-unresolved-next-hop`, `bgp-rib-unresolved-srv6-sid`, `bgp-rib-next-hop-metrics`, `bgp-rib-received-update-dropped`, `bgp-rr-replay`, `bgp-rs-lifecycle`, `bgp-filter-irr-stored-copies`, `bgp-epe-label-entries`
- every event code this area already raises, at the sites that raise it: `doctor-bgp-next-hop-metrics`, `doctor-bgp-selected-output`, `doctor-bgp-rr-replay`, `doctor-bgp-rs-lifecycle`, `doctor-bgp-gr-capability-decode`, `doctor-bgp-adj-rib-in-nlri-key-failed`, `doctor-bgp-irr-invalid-peer`, `doctor-bgp-irr-readmit-confirm-failed`, `doctor-bmp-rib-sync-failed`, `doctor-bmp-receiver-session-error`, `doctor-bmp-sender-delivery-failed`
- the `doctor-check` callback output shape and every `show doctor` JSON key
- route handling: no check changes what a plugin stores, selects, forwards or sends

**Behavior to change:**
- one finding per class row, under the code each AC names, from the plugin that owns the state
- every Warn and Error line in `internal/component/bgp/plugins/` carries a doctor code
- every transient class raises through the existing `sdk.Plugin.RaiseIssue` route, directly or through the plugin's `issuequeue`, so a forked plugin's coded event reaches the daemon's report bus; the process-local `report.RaiseError` calls of this area (`bmp/bmp_locrib.go`, `gr/gr_consecutive.go` `reportEarlierConnectionsUnknown`, `gr/validation_cleanup.go` `reportValidationCleanupFailure`, `rib/rib_mrt.go` `mrtSkippedRoutes.report`, A-2) move to that route, under the code the AC covering the site names (AC-72 to AC-84), registered with `diagnostic.RegisterEventCode` because `report-issue` refuses any other
- the defect in "Owned journal rows" fixed (the BMP `statistics-timeout` description row was fixed by `0359f97915`)

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| BMP and RPKI config checks | `bmp/doctor.go` `bmpDoctorCheck` (`bgp-bmp-collectors`); `rpki/doctor.go` `bgp-rpki-cache-servers` | Config-tree checks with a host probe | extends: kept as they are; AC-28 adds the per-collector runtime half beside `doctor-bmp-unreachable`, AC-64 the RTR session half beside `doctor-rpki-unreachable` |
| Role config check | `role/register.go` `bgp-peer-no-role` (post-config, Order 2130, `doctor-bgp-peer-no-role`, `checkRolelessPeers`) | Reports the peers no role check covers (B25) | extends: kept as it is and B25 gets no AC; AC-60 and AC-66 add `doctor-bgp-role-config-unapplied` as a second post-config `registry.DoctorCheckDef` of the role registry row under its own name, because a peer with an unusable role config is a different fault from a peer with none. From a config file only AC-60 reaches that check: the schema refuses the values of AC-66 while the file is read |
| GR capability config check | `gr/register.go` `bgp-gr-capability` (post-config, Order 2135, `doctor-bgp-gr-capability`); `gr/doctor.go` `checkGRCapabilityConfig` | From the config tree: clamped timers, a family list past the RFC 4724 or RFC 5492 length, an unknown family, a family `nlrisplit.Supported` refuses | extends: AC-48 is this check's class, so it reports under `doctor-bgp-gr-capability` and registers no code of its own; the check keeps every case it judges from the tree, and AC-48's runtime half reports only a family the running gr plugin left out of the capability it built that the config walk accepted, so one omission never draws two rows |
| GR OPEN decode event | `gr/gr.go` `reportOpenDecodeFailure` (`doctor-bgp-gr-capability-decode`, through the plugin's `issuequeue`) | Warn and an error event when a received or sent OPEN carries an undecodable capability 64 or 71, rate-limited per peer and kind | extends: AC-50 is this code's class, so it reports under `doctor-bgp-gr-capability-decode` and registers no code of its own; it adds the per-peer record and the runtime finding the event does not give |
| RIB selected output | `rib/rib_advertise_diagnostic.go` `bgp-rib-selected-output` (runtime, `doctor-bgp-selected-output`), with `sourceLeases.doctorFailures` and `selectedDispatch.doctorFailures` | A failed selected-route capture, source authorization or destination output, as errors | extends: a `rib` site of AC-10 or AC-19 whose failure this check already reads keeps `doctor-bgp-selected-output` and gets no second code; AC-10 and AC-19 cover only the faults it does not read (an event that was not emitted, an engine refusal of `update-route` or `dispatch peer-action` outside the selected output) |
| RIB unresolved next hop | `rib/rib_next_hop_doctor.go` `bgp-rib-unresolved-next-hop` (`doctor-bgp-next-hop-unresolvable`) and `bgp-rib-unresolved-srv6-sid` (`doctor-bgp-srv6-sid-unresolvable`), over the bounded `unresolvedNextHopTracker` | Routes excluded from Phase 2 by an unresolvable next hop or SRv6 Service SID, count and sample | does not cover AC-11 and is kept as it is: a next hop that is this speaker's own address fails `candidateAdmitted` and is never an `unresolvedCandidate`, so AC-11 is a separate fault; AC-11 keeps its own code and copies the tracker's bounded shape (cap, sample, purge on withdrawal and peer teardown) |
| RIB next-hop metrics | `rib/rib_next_hop_doctor.go` `bgp-rib-next-hop-metrics` (`doctor-bgp-next-hop-metrics`, `nextHopMetricsDoctorCheck`); `rib/rib_remote.go` `reportRemoteMetricIssue`, `reportRemoteMetricFailure` | In a forked RIB: an active lookup failure as a runtime warning and a raised warning, and a failed mandatory feed as an error event raised before the plugin closes | extends: AC-13 is this check's class; it reports under `doctor-bgp-next-hop-metrics` from this check and these raises, and adds no code |
| RIB received drops | `rib/rib_received_drop.go` `bgp-rib-received-update-dropped` (`doctor-bgp-received-update-dropped`) | One warning per `receivedDropReason` that dropped a received UPDATE | extends: where AC-5's `rib` site drops a received UPDATE before storing it, that site is one more `receivedDropReason` of this check, under its code; AC-5's own code covers the other stores |
| Adj-RIB-In NLRI key event | `adj_rib_in/rib_complex.go` `reportComplexNLRIKeyErrorLocked` (`doctor-bgp-adj-rib-in-nlri-key-failed`) | Warn and an error event for a complex NLRI whose storage key cannot be derived | extends: the `adj_rib_in/rib_complex.go` site of AC-5 keeps this code and its event; AC-5's runtime record counts it too |
| Reflector replay check | `rr/replay_diagnostic.go` `bgp-rr-replay` (runtime, `doctor-bgp-rr-replay`), `reportOptionalReplay` | Per peer optional-replay warning, replay and output debts, the work error and the validation queue failure | extends: AC-17's `rr` sites report here, under `doctor-bgp-rr-replay`, and record into the state this check reads where they do not yet; any other `rr` site whose failure this check reads keeps this code too |
| Route-server lifecycle check | `rs/lifecycle_diagnostic.go` `bgp-rs-lifecycle` (runtime, `doctor-bgp-rs-lifecycle`), `warnLifecycle` | Per peer `replayFailure` and `sourceReleaseOwed`, unknown outputs and owed settlement, as errors; one error event per report window | extends: AC-17's `rs` sites report through the `replayFailure` row under `doctor-bgp-rs-lifecycle`, and record into it where they do not yet; any other `rs` site whose failure this check reads keeps this code too |
| IRR filter stored-copy check | `filter_irr/doctor.go` `bgp-filter-irr-stored-copies` (runtime, three codes), `answerDoctorCheck`; events `doctor-bgp-irr-invalid-peer`, `doctor-bgp-irr-readmit-confirm-failed` | Stored lists the filter cannot use, a generation it has not applied, an interest key it could not save | extends: AC-42 and AC-43 add their codes to this check's `Codes` and their findings to `answerDoctorCheck`, as `spec-doctor-coverage-15-system` AC-19 does with `doctor-bgp-irr-stale-data` (six codes, inside the Stage 1 bound of 16); AC-34 and AC-36 read the config tree, so they are a post-config `registry.DoctorCheckDef` in the `filter_irr` registry row under another name |
| EPE label check | `epe/epe_doctor_label.go` `bgp-epe-label-entries` (runtime, `doctor-fib-mpls-no-writer`) | PeerNode SID labels no writer installed or removed | does not apply: AC-38 (EPE run forked) and AC-39 (EPE snapshot replay failed) are other faults; the check is kept as it is and AC-39's event code registers beside it |
| BMP event codes | `bmp/register_doctor_codes.go` `doctor-bmp-rib-sync-failed`, `doctor-bmp-receiver-session-error`, `doctor-bmp-sender-delivery-failed` | Events for a receiver RIB sync failure, a receiver session read failure, a sender write or queue failure | extends: a site an AC of AC-25 to AC-33 names that already carries one of these codes keeps it, and that AC adds no second code for the site; the implementer re-reads each site before its phase |
| In-process-only field | `registry.Registration.RunsInProcessOnly`; `plugin-external-in-process` check (`internal/component/plugin/doctor/check_external.go`, `doctor-plugin-external-unsupported`) | Reports a separate-process block that runs a plugin declaring the field | extends: AC-38 sets the field on `bgp-epe` and the BGP-LS exporter, and the existing check reports them |
| Plugin setup record | `registry.RecordSetup`; `plugin-setup` check (`internal/component/plugin/doctor/check_setup.go`) | Reports a plugin whose registration recorded a failed setup | does not apply: a refused registration at AC-75's sites is a defect of the build, so each site panics and records nothing |
| Plugin doctor declaration, local | `internal/component/plugin/registry/doctor.go` `DoctorCheckDef`; bridged by `internal/component/doctor/checks_plugin_registry.go` `runPluginRegistryChecks`; or `diagnostic.RegisterDoctorCheck` from the plugin's `register.go`, as `bgp-bmp-collectors` and `bgp-rpki-cache-servers` are | Config-phase checks a compiled-in plugin declares, run in whichever process answers (local route, and the daemon route through `doctor.Answer`); a `runtime` `DoctorCheckDef` is refused | extends: each local AC of a plugin is a `registry.DoctorCheckDef` in the `DoctorChecks` of its registration. A local half that must be silent when the daemon checks its own configuration reads `DaemonConfig`, which both check contexts carry |
| Plugin doctor declaration, runtime | `pkg/plugin/rpc/types.go` `DoctorCheckDecl` with `DoctorPhaseRuntime`; `pkg/plugin/sdk/sdk_callbacks.go` `OnDoctorCheck`; called by `collectDoctorChecksFrom` | A running plugin answers its own checks over the protocol, internal or forked; used by `ddos-detect`; the only route a plugin runtime check may take (149497ce12) | extends: every runtime AC is a check of this kind in its owning plugin, under a name its registry row does not hold. This is the "command" route the brief requires, so no daemon-side Go call reads plugin state |
| Doctor runtime phase and fix field | parent spec P1a; `Diagnostic.Fix`, `DoctorCheckDiagnostic` `fix` | Daemon-only phase; fix command on its own line | extends: every finding sets `fix` |
| Report bus and recent events | `internal/core/report/report.go` `RaiseError`, `RaiseWarning`; `internal/component/doctor/checks_recent_events.go` `checkRecentEvents` | Coded events of the calling process; one `runtime` row per recent event, and an active warning a runtime check declares is left to that check | extends: every transient AC raises its event under its code through `sdk.Plugin.RaiseIssue`, which carries a forked plugin's raise to the daemon's bus, and registers that code with `diagnostic.RegisterEventCode`, which `doctor-recent-events` reads (parent amendment 2a) |
| Plugin raise route | `pkg/plugin/sdk/report.go` `RaiseIssue`, `ClearIssue`; `rpc.MethodReportIssue`; `engineOps` entry `opReportIssue`; `rpc report-issue` in `ze-plugin-engine.yang`; `internal/component/plugin/issuequeue` (commit `d19b10fa01`) | Raises or clears one problem on the daemon's bus under the plugin's authenticated name, internal and forked alike, refusing an unregistered code and more than 60 raises a minute | uses: every transient AC calls it, directly or through the plugin's `issuequeue`; this spec adds no RPC (R-1) |
| Plugin-to-engine RPC table | `internal/component/plugin/server/dispatch_registry.go` `engineOps`; `internal/core/ipc/yang/ze-plugin-engine.yang` | One entry per plugin-to-engine RPC; JSON, direct and typed paths derived from it | does not apply: the raise entry `report-issue` exists, and this spec adds none |
| Diagnostic code registry | `internal/core/diagnostic/registry.go` `Register`; `ze show diagnostic <code>` | Explains each registered code | extends: each plugin registers its own new code metadata once. `ze show diagnostic` explains it, and transient codes also use `diagnostic.RegisterEventCode` so `doctor-recent-events` keeps the event code. |
| Health registry | `internal/core/health` | Degraded rows | does not apply: no package in this area registers a health row (both slices) |
| Reactor relay grant report | `internal/component/bgp/reactor/peer_forward_facts.go` `reportRSRelayGrants`, `rsRelaySendProcessName`, `rsRelayReceiveGranted` | Warns once per snapshot when the fast-path grants are missing | does not apply here: the engine owns the route-server half of AC-16 through `RSRelayGrantFindings`. The reactor also logs the missing grants through `reportRSRelayGrants`. |
| IRR refresh facts | `filter_irr/config.go` `peersMissingRouteRefresh`, `peersMissingRefreshGrant` | Computed at config time, logged | extends: AC-36's check calls them; no second walk |
| Role config verify | `role/register.go` `InProcessConfigVerifier: verifyRoleConfig` | Parses role config at commit | extends: AC-66 makes it refuse the invalid values it logged before. The schema refuses those values first in a config text, so this half is a second check behind the schema. It also refuses a config whose values are each valid and that is wrong as a whole: a `transit-asns`, a plain string in the schema, that names an AS set the policy section does not define (`role/upstream.go`). Whether another check of the commit refuses that one first was not traced |
| Plugin live state | `role/metrics.go` `metricRouteRejects`, `metricRouteSuppressions`; `bmp` `BMPPlugin` listeners, sessions and `peerUps`; `rpki` `ROACache`, `aSPACache`; `filter_irr` per-ASN state | Metrics and live state inside each plugin | extends: the runtime checks read them in the plugin's process |
| Plugin crash and stop codes | `internal/component/plugin/process/manager.go` `ReportCrash` (`plugin-crash`, `plugin-down`) | Report-bus raise on a plugin stop | does not apply: landed with plugin-infra child 12 as the `plugin-stopped` check under `doctor-plugin-stopped` (inventory "Merged rows"); the bgp-plugins run-failure lines' code is AC-79, moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` |
| Doctor-coverage gate | `internal/le/arch/doctorcoverage`, `./le arch doctor-coverage report` and `check` | Lists uncovered sites | extends: the closing evidence is its report over `internal/component/bgp/plugins/` (AC-85) |

## Design documents

`./le spec design documents spec plan/post-release/features/spec-doctor-coverage-7-bgp-plugins.md` derives five pages and 36 decision rows. `internal/component/bgp/config/statement_checks.go`, named since AC-44 moved there, brings the decision rows of `docs/architecture/core-design.md` (28 rows) and `docs/architecture/config/syntax.md` (8 rows, including the 2026-12-25 watchdog start decision). All 36 decision rows agree with this design; none departs.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | no feature of the data plane changes |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | no data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | no firewall or YANG change |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Every data-plane selector names the plane it programs" | agrees | no selector is added or renamed |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | AC-44 reads the export chain and rewrites nothing |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | AC-44 reads the MED deletion of a `policy statement` and adds no authoring form |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "are BGP engine steps compiled into" | agrees | no engine step or filter insertion is added |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "use standard last-write-wins folding" | agrees | folding is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | next-hop handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | next-hop handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "is published through one queryable implied-filter seam" | agrees | no chain member is inserted |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Ze always starts. The configuration of one service never makes" | agrees | the checks report and never stop a start; the later rows on essential services govern what a plugin's refusal does at boot |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "is superseded for the start: ze starts, that feature stays off" | agrees | no data-plane mismatch is judged here |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | no service is left out or cut down by a check |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Each plugin registers its own implied entry in" | agrees | no mandatory entry changes |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "ze keeps only the management plane running" | agrees | boot failure handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Keep existing plugin failure handling." | agrees | AC-57 refuses through the plugin's existing config verify, the schema refuses the values of AC-66, and what a failed plugin does is not changed |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "reaches the peers without the reactor lock" | agrees | the subscriber is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | neither command is touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | the findings name the affected peer and end nothing |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | the retry is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | no firewall change |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Table-0 MPLS ingress pushes flow through" | agrees | no label or FIB programming changes |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | no authorization change |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "A BGP prefix-list entry may name an address group" | agrees | no prefix-list change |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | that warning belongs to the engine and is not touched |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "Ze never starts with a policy route" | agrees | no policy route change |
| `docs/architecture/core-design.md` | Design decisions | `statement_checks.go` | "stand with the earlier-configuration start path" | agrees | the rescue path is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "The short form at the edge of the tree is a screen display only." | agrees | no printed form changes |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "A list the printer groups into one multi-entry block" | agrees | no printed form changes |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "A validation hint whose line is the line that opens a context" | agrees | no editor view changes |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "A deactivated list entry never shares its key with another entry" | agrees | the checks use the keys the operator wrote |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "refuses a config name the folder's store holds as a stored config" | agrees | the editor is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | no MD5 setting changes |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "is inside the `range` of a dynamic group is refused" | agrees | that refusal is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | `statement_checks.go` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | `fa88365999` keeps down only the peers the bad watchdog route reaches at `ze start` via `configjson.RegisterPeerHolds` / `watchdogPeerHolds`, logs and reports each held peer under `doctor-bgp-watchdog-route-dropped`, runs every other peer, and still refuses the route at commit verify (AC-57, `test/plugin/watchdog-duplicate-route-starts.ci`) |
| `docs/architecture/doctor-and-health-checks.md` | BGP problems the supplied configuration alone shows | Existing route-server attachment check | "an `rs-fast-path` peer whose bus block withholds a grant the fast path needs" | agrees | AC-16 keeps the existing engine check for the route server and gives the reflector its separate grant check |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | a page this spec modifies | "A plugin's runtime check reads state that lives in the plugin's own process, so its one route is the doctor callback, which reaches a forked plugin as well as an internal one." | agrees | every runtime AC but AC-37 is a Stage 1 check of its owning plugin answered by `OnDoctorCheck`. AC-37 is a `diagnostic.RegisterDoctorCheck` in the `runtime` phase, because `cmd/commit` is a set of RPC handlers inside the daemon and no plugin process: the commit manager it reads lives on the daemon's plugin server (`cmd/commit/doctor.go`). No daemon-side check reads plugin state |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | a page this spec modifies | "answered by its `OnDoctorCheck` handler" | agrees | the runtime ACs of the plugins are declared in their `sdk.Registration` |
| `docs/architecture/doctor-and-health-checks.md` | Where each owner registers its check | a page this spec modifies | "The `Registration.DoctorChecks` field, at a config phase only." | agrees | every config check this spec adds to a plugin is in the field, the local halves of AC-4 and AC-25 and AC-31 included. `bgp-bmp-collectors` and `bgp-rpki-cache-servers` are older, call `diagnostic.RegisterDoctorCheck`, and are not changed here |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | a page this spec modifies (it replaces the deleted BGP plugins door as the source of this rule) | "so no check runs on both routes" | agrees | a class with a local and a runtime half carries two checks under two names, so `refuseDoctorCheckDeclaredTwice` accepts every plugin (Wiring Test, last row) |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | runtime state is read in the plugin's process, and a forked plugin's transient event reaches the daemon's bus through the existing `sdk.Plugin.RaiseIssue` route (`report-issue`), never through `internal/core/report` in the plugin's own process |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `show doctor` on SSH, MCP, REST, gRPC and web; `ze doctor` locally (asks the daemon, parent O-1); `ze doctor config <file>` for the local checks

### Transformation Path
1. Local checks (config tree): `runPluginRegistryChecks` runs each plugin's `registry.DoctorCheckDef` at `post-config`, in the operator's process on the local route and in the daemon on the daemon route (`doctor.Answer`), after the checks of the in-tree registry for that phase; the check walks the tree and returns findings with code, severity, message and fix
2. Runtime checks (plugin state): `HandleDoctor` runs `collectDoctorChecksFrom` (through `answerDaemonDoctor`); the plugin server sends `ze-plugin-callback:doctor-check` to the running plugin; the plugin's `OnDoctorCheck` handler reads its own state in its own process and answers `DoctorCheckDiagnostic` rows
3. Transient classes: at the failure site the plugin logs the line with its `code` attribute and raises the event through `sdk.Plugin.RaiseIssue`, directly or through its `issuequeue`; internal, the raise reaches the daemon's bus through the direct path of the `report-issue` engine op; forked, it is one `ze-plugin-engine:report-issue` RPC answered by the same op (`opReportIssue`), which raises on the daemon's bus with the plugin's name as source; `doctor-recent-events` renders it under its code
4. `doctor.Answer` merges and draws every row with its fix line

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Daemon to plugin (runtime checks) | `ze-plugin-callback:doctor-check`, existing | Yes: `collectDoctorChecksFrom` read; used by `ddos-detect` |
| Plugin to daemon (event raise) | `ze-plugin-engine:report-issue`, existing, one `engineOps` entry (`opReportIssue`) | Yes: `pkg/plugin/sdk/report.go` `RaiseIssue` and `dispatch_registry.go` `engineOps` read; `rib`, `rr`, `rs`, `gr`, `adj_rib_in` and `filter_irr` already raise through it; its both-transport test is `TestReportRaiseRouteBothTransports` (`internal/component/plugin/server/dispatch_report_test.go`) |

### Changed-Wire Census

**Search evidence:** scope `pkg/plugin/`, `internal/component/plugin/server/`, `internal/component/doctor/`, `internal/core/ipc/yang/`, `test/`; terms `ze-plugin-engine:`, `engineOps`, `RaiseError`, `doctor-check`, `non-fatal error from cache`, `rr plugin failed`. Positive control: `engineOps` in `dispatch_registry.go` holds the existing plugin-to-engine RPCs (`metrics-publish`, `update-route`, `dispatch-command`). No `.ci` file or Go test matches either log line whose text or attribute changes. The event-raise RPC `report-issue` exists (commit `d19b10fa01`) and this spec only calls `sdk.Plugin.RaiseIssue`, so it changes no field of that wire and carries no row for it.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `doctor-check` callback output | writer | each plugin's `OnDoctorCheck` handler | `DoctorCheckOutput{Diagnostics}` | preserve shape |
| `doctor-check` callback output | reader | `internal/component/doctor/cmd/show.go` `collectDoctorChecksFrom` | maps code, severity, message, fix | preserve |
| `show doctor` / `ze doctor --json` | writer | `diagnostic.Diagnostic` through `doctor.Answer` | new rows under new codes, no new key | preserve keys |
| `show doctor` / `ze doctor --json` | reader | `internal/component/doctor/doctor.go` `outputText`, `outputJSON`; API clients outside the repository (MCP, REST, gRPC, SSH); `test/plugin/*doctor*.ci` | rows are a list; no key added | preserve: an existing `.ci` that asserts a whole doctor answer is re-checked in the phase that adds a row its config triggers |
| RTR non-fatal error log line | writer | `rpki/rtr_session.go` | attribute `code` holds the RTR error code | rename the attribute `error-code`; add `code` = `doctor-rpki-cache-error-report` |
| RTR non-fatal error log line | reader | an operator's log tooling outside the repository; the doctor-coverage gate (`internal/le/arch/doctorcoverage`) | no `.ci` or Go test matches the line | the gate reads the new `code`; an outside log reader sees a renamed key, recorded in the commit body |
| Route-server failure log line | writer | `rs/server.go` `RunRouteServer` | message `rr plugin failed` | message names bgp-rs, carries `doctor-plugin-stopped` |
| Route-server failure log line | reader | an operator's log tooling outside the repository; the doctor-coverage gate | no `.ci` or Go test matches the line | preserve the error attribute; the corrected message is the fix |

### Integration Points
- each plugin's `register.go` (`DoctorChecks` for the local checks) and its runner (`sdk.Registration.DoctorChecks` plus `p.OnDoctorCheck` for the runtime checks)
- `diagnostic.Register` in the owning plugin package for each new code

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | runtime state is read by the owning plugin over the doctor callback; events reach the bus through one engine op |
| No unintended coupling (components stay isolated) | Yes | no doctor or engine package names a BGP plugin; no plugin reads the reactor's grant predicate |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms table; B9 reuses the IRR functions; AC-16's route-server half is child 6's one check, not a second |
| Zero-copy preserved where applicable (refs, not copies) | Yes | no hot-path change; failure records are written only on the failure branch |
| Registration over hardcoding, outbound | Yes | each check registers from its plugin; each code in the code registry |
| Registration over hardcoding, inbound | Yes | the doctor runner, the gate and `doctor-recent-events` read the registries; searched `internal/component/doctor/` and `internal/le/arch/doctorcoverage/` for plugin or code names of this area: none, and none is added |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A runtime check declared in `sdk.Registration.DoctorChecks` with phase `runtime` and answered by `OnDoctorCheck` runs on `show doctor` for an internal and a forked plugin alike | `collectDoctorChecksFrom` comment: "It calls every check a running plugin declared, whatever its phase"; `ddos-detect` declares one; since 149497ce12 it is the only route for a plugin runtime check | the runtime ACs need another route | `TestBGPPluginRuntimeChecksAnswerBothTransports` and `test/plugin/doctor-bgp-all-runtime-external.ci` | confirmed 2026-12-25: `TestBGPPluginRuntimeChecksAnswerBothTransports` passes on both `native` and `framed-json` for all 13 BGP runtime-doctor plugins, and `test/plugin/doctor-bgp-all-runtime-external.ci` passes live (13/13 steps) and 5/5 consecutive repeats with all 12 forkable BGP runtime-doctor plugins under `process separate;` (`bgp-ls-export` is `RunsInProcessOnly: true`) |
| A-2 | Plugins of this area raise on the daemon's bus through `RaiseIssue` today (`rib`, `rr`, `rs`, `gr`, `adj_rib_in`, `filter_irr`, directly or through their `issuequeue`), and four sites still call `report.RaiseError` in their own process under the generic `doctor-recent-events` code: `bmp/bmp_locrib.go` (commit eb3efdecee), `gr/gr_consecutive.go`, `gr/validation_cleanup.go`, `rib/rib_mrt.go`; the A6 slice ("none of these packages raises on the report bus") predates both | grep of `RaiseIssue(`, `issues.Raise` and `report.Raise` under `internal/component/bgp/plugins/` on 2026-11-30 (`nlri/mup/rfc7606.go` raises too, from the MUP codec) | another process-local raise exists that its phase must move | the same grep in P1 | confirmed at P1 and resolved: the four sites raise through the plugin's `issuequeue` now (read 2026-12-24). The same grep finds two callers of `report.Raise*` left. `cmd/announce/registry.go` runs only in the daemon, as an RPC handler. `nlri/mup/rfc7606.go` raises codes of another spec, and which process runs that codec was not traced |
| A-3 | The verify paths do not already refuse the invalid forms of AC-34 (IRR `as-set`), AC-57 (watchdog), AC-66 (role) | the slices found the forms logged at apply | the refusal half of that AC is already met; its test asserts the existing refusal | a commit test per form in P6, P8, P9 | AC-34: wrong since `5916dd6dc3`, which gave the leaf the YANG type `irr-as-set`, so the schema refuses the form before any verify runs (read in the code 2026-12-22). AC-66: wrong for a config text in the same way: `ze-role.yang` types `import` as an enumeration and `export` as a union of enumerations, so the schema refuses the value (seen by running `ze doctor config` on both forms, 2026-12-24). The verify refusal added here is a second check, and `TestRoleVerifyAndDoctorRefuseInvalidRoleAndExportTokens` hands it the config directly. AC-57: held; the verify refusal was added here (`TestWatchdogRouteRefusedAtVerify`, body read 2026-12-24) |
| A-4 | Each fix command named in an AC exists in the YANG schema or the command registry with the words used | the slices name config paths; this spec does not invent commands | a fix line names a command that fails | each check's unit test asserts the fix text, and the implementer resolves each path against the YANG before writing it | broken: four fix forms named commands Ze does not have (`ze clear bgp peer`, `ze request bgp peer` with `teardown`, `ze show config bgp ls-export`, `ze show config policy family-filter`). They were found by the review and corrected 2026-12-24. The other fix lines were not each resolved against the command tree (Mistake Log) |
| A-5 | BMP is monitor-only. The schema refuses `route-action redistribute`, and the obsolete warning and `RouteAction` field are removed | `fa74dc4c00`, `internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang` (`route-action`), `receiver.go` (`applyReceiverConfig`), and `docs/guide/bmp.md` (Receiver Configuration). Owner Q-1 chose monitoring only in `spec-bmp-route-action-redistribute-acts-as-monitor` | An obsolete warning would remain in the inventory without a runtime behavior to report | AC-79 needs no code for that removed warning. AC-85 still owes the coverage report for surviving sites | confirmed 2026-11-13 |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Two raise routes for forked plugins | two `engineOps` entries for one job | resolved: the one route is the existing `report-issue` (`sdk.Plugin.RaiseIssue`, `opReportIssue`, commit `d19b10fa01`); this spec builds none, every transient AC raises through it, and the process-local raises A-2 names move to it (`ai/rules/no-layering.md`) |
| R-2 | A flapping condition fills the report-bus ring and evicts other events | many rows of one code | the ring is bounded (`ze.report.errors.max`) and grouped by (source, code, subject); a transient class raises once per failure, never per route |
| R-3 | A runtime check blocks on a lock the hot path holds | `show doctor` slow under load | each check reads a snapshot or an atomic; the per-check timeout in `show.go` bounds it |
| R-4 | A failure record grows without bound (one entry per peer or prefix) | memory per peer | each record is keyed by peer, collector, probe or cache, holds last failure, count and time, and is removed when its key leaves the config |
| R-5 | Seventy checks slow review | review rounds | phases are cut by plugin, each with its own tests |
| R-6 | AC-16's reflector half has no owning check or code: the route-server half is child 6 AC-25 (2026-11-11 main-session decision, one fault one row), and child 7's `doctor-bgp-relay-grant-missing` is dropped, but `bgp-rr` does not declare `registry.RelaysOnRSFastPath`, so child 6's predicate never judges a reflector attach block | a reflector peer missing `send [ update ]` reported by nothing | resolved (2026-11-11, main session): the reflector grant is a separate fault from the route-server fast-path grant, so `bgp-rr` owns its own check and code, declared by `bgp-rr` itself in its `registry.Registration` (`rr/register.go`), and neither the engine nor child 6's check names the plugin. The code is `doctor-bgp-rr-grant-missing`: the `doctor-` prefix `validateDoctorCheckDef` (`plugin/registry/doctor.go`) requires of a `registry.DoctorCheckDef` code, then area and plugin as `doctor-bgp-gr-retention-not-sent` (AC-46) spells them, then the fault; it replaces the dropped `doctor-bgp-relay-grant-missing`, whose name read as the route-server relay. The check is a `post-config` `registry.DoctorCheckDef`, because the grants are config facts: a grant is a bus permission the config's bus blocks declare and the delivery graph compiles (`rsRelaySendProcessName`, `rsRelayReceiveGranted` read it), so the operator's bus blocks alone decide the fault (AC-16) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | a doctor row missing or false; a refusal of a config that used to be accepted (AC-57 at verify; the values of AC-34 and AC-66 are refused by the schema). No route handling changes |
| How is it reverted? | single commit revert per phase |
| Who else touches this path? | nothing of the closed plugin-infra child 12 is pending (its raise route, codes, event-code registration, in-process field and setup record landed), the bgp-engine child `spec-doctor-coverage-6-bgp-engine` (OPEN refusals; its AC-25 owns the one check and code `doctor-bgp-route-server-not-attached` for the route-server fast-path grant fault, inventory A5 C27, which covers the route-server half of the A6 grants row, AC-16 here), `spec-doctor-coverage-11-hub-engine` (route field), `spec-doctor-coverage-15-system` (filter_irr stale row, added to the same `bgp-filter-irr-stored-copies` check) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| a forked plugin raising a coded event, then `show doctor` | → | the `report-issue` engine op (`opReportIssue`), then `doctor-recent-events` | the route's own wiring tests exist (`TestReportRaiseRouteBothTransports`, `test/plugin/doctor-plugin-report-raise-external.ci`, commit `d19b10fa01`); here each transient AC's own test raises through it from a bgp plugin |
| `show doctor` with bgp-rib internal | → | bgp-rib `OnDoctorCheck` runtime check | `test/plugin/doctor-bgp-rib-runtime.ci` |
| `show doctor` with bgp-rs forked | → | bgp-rs `OnDoctorCheck` over the callback | `test/plugin/doctor-bgp-rs-runtime-external.ci` |
| `show doctor` with a BMP receiver on a busy port | → | bmp runtime check, AC-25 | `test/plugin/doctor-bmp-receiver-not-listening.ci` |
| `ze doctor config <file>` on four files: one with a malformed IRR `as-set`; one with an IRR-filtered peer without Route Refresh and a role on a peer with no remote address; one with an invalid role `import`; one with an unrecognized role `export` | → | the schema refusal (`doctor-config-parse`) for the first, and for the last two (AC-66); the filter_irr and role local checks (`doctor-bgp-irr-no-refresh`, AC-36, and `doctor-bgp-role-config-unapplied`, AC-60) for the second | `test/ui/doctor-bgp-plugins-config.ci` |
| `show doctor` with an RPKI cache refusing RTR | → | rpki runtime check, AC-64 | `test/plugin/doctor-rpki-cache-down.ci` |
| `show doctor` with a failing healthcheck probe | → | healthcheck runtime check, AC-51 | `test/plugin/doctor-bgp-healthcheck-down.ci` |
| each plugin's declarations | → | every doctor check declared on one route only: a config check in `registry.Registration.DoctorChecks` (or `diagnostic.RegisterDoctorCheck`), a live-state check in the Stage 1 `sdk.Registration.DoctorChecks`, so Stage 1 (`validateDoctorCheckDecls`, `refuseDoctorCheckDeclaredTwice`) accepts the plugin | `TestBGPPluginRuntimeChecksAnswerBothTransports` (the plugin starts on both transports and answers its checks) |

## Acceptance Criteria

Each row names what doctor reports (finding, severity, code, fix), the state it reads, and the route: `local` is a `post-config` check over the config tree (it runs on both routes), a `registry.DoctorCheckDef` except for AC-44, whose check belongs to `internal/component/bgp/config`; `runtime` is a `runtime` check the plugin declares at Stage 1 and answers through `OnDoctorCheck`, under a check name its registry row does not hold; where a row has a local and a runtime half under one code, the local half answers on route `local` only (Key insights); `recent event` is a raise under the code through `sdk.Plugin.RaiseIssue` (directly or through the plugin's `issuequeue`), rendered by `doctor-recent-events` as a warning row, the code registered with `diagnostic.RegisterEventCode`, which `report-issue` and `doctor-recent-events` read. Where Existing Mechanisms names an existing check or code for a class, the AC reports under it and adds no code. Each plugin registers its new code metadata through `diagnostic.Register`. Every fix is the command alone on its own line.

### Shared mechanisms (phase P0)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A bgp plugin of this area, internal and forked, raises a transient code of this spec | it raises through the existing `sdk.Plugin.RaiseIssue` (`report-issue`, commit `d19b10fa01`), directly or through its `issuequeue`, and no site of this area raises through `internal/core/report` in its own process; the event is on the daemon's bus with source = the plugin's name, and `show doctor` shows a `doctor-recent-events` row under that code | none |
| AC-2 | Every code this spec names | `ze show diagnostic <code>` explains it; a runtime or local code is declared in `Codes` by its owning plugin's check, and a transient code is registered with `diagnostic.RegisterEventCode` by its owning plugin | none |
| AC-3 | The RTR non-fatal Error Report line in `rpki/rtr_session.go` | carries the RTR error code as `error-code` and the doctor code of AC-65 as `code` | none |

### RIB and Adj-RIB-In (`rib`, `adj_rib_in`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-4 | A peer's configured or negotiated family has no registered NLRI splitter (`nlrisplit.Get`, `Supported`) | `doctor-bgp-family-unstorable`, warning, names peer and family and what is lost (not stored, selected, shown, re-sent); local from the config `family` list (route `local` only), runtime from `RIBManager.unstorableFamilies` (`rib/rib_unstorable.go`); fix names the plugin that provides the family's codec, or removing the family from the peer | a family a running plugin registers at Stage 1 is storable and not reported |
| AC-5 | The store cannot split a received NLRI section (`adj_rib_in/rib_complex.go`, `rib/rib.go`, `rib/rib_validation.go`, `rs/server_inventory.go`) | recent event naming peer and family, and the runtime check answers the per-peer last split failure and count until the peer resets: the `adj_rib_in/rib_complex.go` site keeps `doctor-bgp-adj-rib-in-nlri-key-failed` and its event, a `rib` site that drops a received UPDATE is a `receivedDropReason` of `bgp-rib-received-update-dropped`, and the remaining sites carry `doctor-bgp-nlri-unsplittable` | none |
| AC-6 | `AdjRIBInManager.terminal` set by `failValidationOwner` | `doctor-bgp-adj-rib-in-stopped`, error: the receive store refuses every route until restart; runtime; fix names the daemon restart command | none |
| AC-7 | `sweepExpiredPending` promotes routes to NotValidated after the validation timeout | `doctor-bgp-validation-timeout`, warning, with per-peer promotion count and last time, kept in adj_rib_in; runtime; fix names the RPKI show command and the cache config | a promotion older than the record's window (one hour) is not reported |
| AC-8 | A FlowSpec gate or validation gate not announced, or the gate query not sent (`rib/rib.go`, `rib/rib_validation.go`, `adj_rib_in/rib_gate_events.go`, `rr/rr.go`, `rs/server.go`) | `doctor-bgp-rib-gate-unannounced`, warning, naming the gate and the reader that lacks it; runtime from the `ribevents` gate state each process holds | none |
| AC-9 | `bestPrevInterner` overflow latch set (peers, next hops or metrics; `rib/rib_bestchange.go`) | `doctor-bgp-best-change-untracked`, error, naming which table is full; runtime | none |
| AC-10 | A best-change, FlowSpec, validation or replay-request event not emitted, or a best change without its attributes (`rib/rib_bestchange.go`, `rib/rib_flowspec_validation.go`, `bmp/bmp_locrib.go`) | recent event `doctor-bgp-rib-event-not-emitted` naming the event type and the consumers that diverge | none |
| AC-11 | An Adj-RIB-In candidate whose next hop is this speaker's own address (`rib/rib_commands.go`) | `doctor-bgp-next-hop-self-excluded`, warning, naming peer, prefix count and the next hop; runtime | none: the RFC 4271 Section 6.3 exclusion is correct behavior, and the row says why the route is not used |
| AC-12 | A route injected for a peer with no session or no encoding context (`rib/rib_commands.go`) | recent event `doctor-bgp-inject-no-session` naming peer and that the extended-next-hop check was skipped | none |
| AC-13 | A forked RIB's IGP metric lookup failed or its mandatory feed failed (`rib/rib_remote.go` `igpDistance`, `runRemoteMetrics`) | reported by the existing `bgp-rib-next-hop-metrics` check and raises under `doctor-bgp-next-hop-metrics`, with no new code: a warning row and a raised warning while a lookup failure that answered distance 0 is active (`nextHopMetricsDoctorCheck`, `reportRemoteMetricIssue`), cleared on recovery, and an error event raised before the RIB closes when the feed failed (`reportRemoteMetricFailure`); its `rib` test asserts both halves and the clear, and an existing `rib` test that already asserts one of them counts for it | an internal RIB, which reads the metrics in process, is not reported |

### Route server and route reflector (`rs`, `rr`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-14 | `request bgp adj-rib-in claim-replay` refused or not answered (`rr/rr.go`, `rs/server_handlers.go`) | `doctor-bgp-replay-unclaimed`, warning: peer-up routes may be announced twice; runtime from the kept claim result | none |
| AC-15 | `bgp-rs` configured and the plugin registry has no `bgp-adj-rib-in` | `doctor-bgp-rs-replay-store-absent`, warning: a new client gets no existing routes, only FlowSpec; local | none |
| AC-16 | A peer's bus block names the route-server or reflector endpoint without the grant that feeds it the peer's received UPDATEs (`send bgp:update`, direction received, toward the endpoint) or the one that lets it send to the peer (`receive bgp:update` from the endpoint), as the delivery graph compiles them | route server: covered by the existing [route-server attachment check](../../../docs/architecture/doctor-and-health-checks.md#bgp-problems-the-supplied-configuration-alone-shows), the one check for this fault (`bgp-route-server-attach`, code `doctor-bgp-route-server-not-attached`, through `RSRelayGrantFindings` and the reactor's `RSRelaySendProcess` and `RSRelayReceiveGranted` walks); this spec adds no check and no code for it, and its `rs` grant lines carry `doctor-bgp-route-server-not-attached`. Reflector: the reactor predicates answer only for a plugin declaring `registry.RelaysOnRSFastPath`, which only `bgp-rs` sets (`rs/register.go`), so `bgp-rr`'s own grant need (`rr/rr.go` `replayForPeer`: the destination grants `send [ update ]` to the replay owner; and its Stage 1 Receives, `rrBusReceives` (`rr/register.go`), which takes UPDATEs `direction received` as `bgp-rs` does) is a separate fault with its own check and code (R-6): `bgp-rr` declares in `rr/register.go` a `post-config` `registry.DoctorCheckDef` `bgp-rr-attach-grants`, code `doctor-bgp-rr-grant-missing` (new, registered by this spec), which walks the config tree for every peer, group-inherited blocks included, whose bus block names an endpoint the config resolves to `bgp-rr` (the registration name under any alias), and reports Warning per peer naming the peer, the endpoint and each missing grant with its effect ("the routes this peer sends are reflected to no other client" for the received-UPDATE grant, "this peer is sent no reflected or replayed route" for the send grant), its fix the bus block line that grants only the missing permissions, in the form `reportRSRelayGrants` prints for the route server (`permit /bus/endpoint/<endpoint> in this peer's bus block: ...`). It runs on both routes from the tree, so a forked `bgp-rr` is judged too, and it is tested by `TestDoctorReflectorAttachGrants` (`rr/doctor_test.go`). `replayForPeer`'s "replay failed" Warn line keeps its AC-17 code: the gate reads one static code per line. The engine keeps its existing route-server attachment check and `registry.RelaysOnRSFastPath` | none |
| AC-17 | A peer-up replay failed or ended incomplete (relay error, catch-up gave up at the cut, delta or FlowSpec replay failed; `adj_rib_in/rib.go`, `rr/rr.go`, `rr/validation.go`, `rs/server_handlers.go`, `rs/server_validation.go`) | a finding naming peer and reason, kept per peer until that peer resets, and raised as a recent event. `rr`: the existing `bgp-rr-replay` check under `doctor-bgp-rr-replay` (its replay debt, optional-replay and validation rows), each listed `rr` site recording into the state it reads where it does not yet. `rs`: the existing `bgp-rs-lifecycle` check under `doctor-bgp-rs-lifecycle` (the per-peer `replayFailure` row), each listed `rs` site recording into `replayFailure` where it does not yet. Neither gets a second code, and their fixes stay. `adj_rib_in`, which has no replay check: `doctor-bgp-peer-up-replay-incomplete`, warning, from its runtime check; fix names the peer reset command | none |
| AC-18 | A session-ready report not delivered, or no peer-up receipt (`rr/rr.go`, `rs/server_handlers.go`, `adj_rib_in/rib.go`, `rib/rib_replay.go`, `watchdog/watchdog.go`) | `doctor-bgp-session-ready-failed` (canonical), warning: the peer's live forwards stay fenced behind the replay; recent event, and the runtime check answers peers whose report is still owed | none: per the door the report is timing only and never holds End-of-RIB, so the row says delayed, not refused |
| AC-19 | The engine refused `update-route` or `dispatch peer-action` (`rr/rr.go`, `rib/rib.go`) | recent event `doctor-bgp-forward-refused` naming destination peer and the engine's reason | none |
| AC-20 | A validation change not relayed to a target (`rr/validation.go`, `rs/server_validation.go`) | recent event `doctor-bgp-validation-relay-failed` naming target and prefix count | none |
| AC-21 | A FlowSpec rule relayed before its UPDATE, or dropped because its source went down first (`rs/server_validation.go`) | recent event `doctor-bgp-rs-flowspec-out-of-order` naming source peer | none |
| AC-22 | An UPDATE forward discarded: no destination matched, or the source is down (`rs/server_forward.go`, `rs/server_withdrawal.go`) | recent event `doctor-bgp-rs-forward-discarded`; a discarded withdrawal is raised as an error event, a discarded announcement as a warning | none |
| AC-23 | `routeServer.pausedPeers` holds a source, or `workerPool.inBackpressure` holds its key (`rs/worker.go`; the check never reads `workerPool.backpressure`, which `BackpressureDetected` clears on read for dispatch) | `doctor-bgp-rs-source-paused`, warning, naming the source and how long it has been paused; runtime | a pause shorter than one second is not reported, because backpressure that drains is normal |
| AC-24 | A withdrawal inventory not updated (records not extracted, unknown encoding context, VPN path id or identity rejected; `rs/server_withdrawal.go`, `rs/server_inventory.go`, `rr/withdrawal.go`) | recent event `doctor-bgp-withdrawal-untracked`, error event: clients may keep stale routes; fix names the source peer reset command | none |

### BMP (`bmp`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-25 | A configured receiver address not bound, or its accept loop ended (`receiver.go` `bindReceiverListeners`, `acceptLoop`) | `doctor-bmp-receiver-not-listening`, naming address and the bind error. Runtime: error, from a listener record kept beside `BMPPlugin.listeners`. On route `local` only, a port probe on the configured addresses with the same code: a warning when the address is already in use, an error for every other bind error. The local route is taken when no daemon answers `ze doctor`, or when `ze doctor config <file>` checks an explicit file. In both cases a running Ze can hold the address, and an error would then report a healthy router as not ready, so the probe warns. The probe is silent when the daemon checks its own configuration | a listener closed by a reload (`listenerIsCurrent` false) is not reported |
| AC-26 | Active sessions at `max-sessions` and a router refused | `doctor-bmp-receiver-full`, warning, naming address, cap and refused count; runtime; fix names `max-sessions` | none |
| AC-27 | A monitored router sends malformed BMP, or a monitored UPDATE is too short (`bmp/bmp.go`, `rib/rib_inject.go`) | recent event `doctor-bmp-malformed-message` naming router and what was malformed | none |
| AC-28 | A configured collector whose session is not up (connect or Initiation failed, retried with backoff; `bmp/sender.go`) | `doctor-bmp-collector-down`, warning per collector, from the sender session state in the plugin's process; runtime | `doctor-bmp-unreachable` stays the local probe; a collector in its first connect attempt is not reported |
| AC-29 | A collector not reading its stream: session reset and full re-dump (`bmp/sender_drain.go`) | recent event `doctor-bmp-collector-slow` naming collector and queued bytes against the limit | none |
| AC-30 | Initial Adj-RIB snapshot aborted for a collector (`bmp/bmp_replay.go` `abortAdjReplay`) | `doctor-bmp-snapshot-aborted`, warning, naming collector and the BGP peers whose routes it lacks until they restart; runtime | none |
| AC-31 | `loc-rib true` while `bgp router-id` or `bgp session asn local` is missing | `doctor-bmp-loc-rib-no-identity`, warning: no Loc-RIB Peer Up, route monitoring or Peer Down is sent; local; fix names the missing leaf | none |
| AC-32 | Loc-RIB monitoring inert or lossy: no event bus, Loc-RIB OPEN not built, one best change not encoded (`bmp/bmp_locrib.go` `startLocRIB`) | `doctor-bmp-loc-rib-inert`, error when inert (runtime), recent event when one change failed | none |
| AC-33 | Peer Up or Route Monitoring for an Established peer not sent (OPEN cache miss, peer header not built; `bmp/bmp_events.go`) | `doctor-bmp-peer-not-reported` naming the peer; runtime from `BMPPlugin.peerUps` against established peers, plus a recent event per failure | none |

### Announce, commit, EPE, BGP-LS export, filter-family, IRR config (`cmd/announce`, `cmd/commit`, `epe`, `ls_export`, `filter_family`, `filter_irr`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-34 | B8: a peer's `session irr as-set` is not a valid AS-SET name (YANG type `irr-as-set`, `ze-types.yang`, the characters `irr.ValidateASSetName` accepts) | the schema refuses the value while the config is read, naming the value and the valid form (exact-or-reject); `ze doctor config <file>` reports it as `doctor-config-parse`, error, with the fix. The plugin's own verify refusal (`validateIRRASSetConfig`) and its `doctor-bgp-irr-as-set-invalid` finding stay behind the schema as a second check: no config file reaches them with a malformed name, so their unit tests hand them the config directly | none |
| AC-35 | B2: a timed announcement expired and its withdraw was refused (`cmd/announce/registry.go`) | recent event `doctor-bgp-timed-withdraw-refused` (canonical), error event: the route stays on the peer untracked; fix names the withdraw command for that route | none |
| AC-36 | B9: an IRR-enrolled peer missing the refresh grant or Route Refresh (`peersMissingRefreshGrant`, `peersMissingRouteRefresh`) | `doctor-bgp-irr-no-refresh`, warning, naming each peer and which is missing; fix the peer's or group's `bus { receive ... }` block so it lets `bgp:refresh` from `/bus/endpoint/bgp-filter-irr` through (`grantsRefresh`), or the route-refresh capability leaf; local | none |
| AC-37 | B3: a named commit transaction open with queued routes (`transaction.CommitManager`; `cmd/commit/commit.go`) | `doctor-bgp-commit-open`, warning, naming the commit, its age and queued count; runtime through the command plugin; fix names the end-commit command | a commit open for less than one minute is not reported |
| AC-38 | B4: `bgp-epe` or the BGP-LS exporter configured as `plugin external` | `doctor-plugin-external-unsupported` (canonical, plugin-infra), error, from the existing `plugin-external-in-process` check, once both plugins set `registry.Registration.RunsInProcessOnly` (neither does today); local | none |
| AC-39 | B5: EPE snapshot replay failed (`epe/epe_plugin.go`) | recent event `doctor-bgp-epe-replay-failed` | none |
| AC-40 | B6: a BGP-LS topology snapshot refused (over the route limit, encode failure), the snapshot request failed, or an advertisement to a BGP-LS peer failed (`ls_export/export_plugin.go`, `ls_export/export_state.go`) | `doctor-bgp-ls-export-stale`, warning, naming source or peer and reason, from `topologyExporter` per-source last error; runtime | none |
| AC-41 | B7: `filter-family` asked about a filter it holds no instance for (`filter_family/handler.go`) | recent event `doctor-bgp-filter-family-no-instance`, error event: every route through that filter is rejected; the runtime check names filters the peers' chains reference that `instancesByName` lacks | none |

### IRR lists, modify and community filters (`filter_irr`, `filter_modify`, `filter_community`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-42 | B10: an ASN with no IRR list or a failed lookup (`st.lastErr`, `st.list` nil, `st.lastOK`; `filter_irr/filter_irr.go`) | `doctor-bgp-irr-list-missing`, error: the ASN's prefixes are rejected (fail closed); names ASN, last error and last success; runtime, from the existing `bgp-filter-irr-stored-copies` check: the code joins `storedCopyCheckDecl.Codes` and the finding joins `answerDoctorCheck`, the check `plan/post-release/features/spec-doctor-coverage-15-system.md` AC-19 extends with `doctor-bgp-irr-stale-data` too; fix names `show bgp irr` | an ASN within its first lookup attempt is not reported |
| AC-43 | B11: `readmitter.full` set (`filter_irr/readmit.go`) | `doctor-bgp-irr-readmit-full`, warning, with held count against `heldPrefixMax`; runtime, from the existing `bgp-filter-irr-stored-copies` check, extended as AC-42 extends it | none |
| AC-44 | B12: a policy statement rule with `del { med; }` referenced from an export chain (`internal/component/bgp/config/statement_checks.go`, `doctorCheckBGPStatementMEDExport`; the deletion is a statement action now, not a `filter_modify` one) | `doctor-bgp-modify-med-ignored`, warning, from the `bgp-statement-med-export` check, naming the statement, the rule and the export chain: the deletion is not applied on export (RFC 4271 Section 5.1.4); fix deletes the `del med` action of that rule; local. A commit refuses the same form (`checkExportStatementMEDDelete`) | none |
| AC-45 | B13: blackhole-tagged routes reach a destination that did not agree to the BLACKHOLE community (`filter_community/community_filter.go`) | `doctor-bgp-blackhole-withheld`, warning, naming the destination and the agreement leaf as the fix; local | none: withholding is RFC 7999 behavior, and the row explains it |

### Graceful Restart (`gr`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-46 | B14: a GR retention verdict not encoded or not emitted (`gr/gr.go`) | recent event `doctor-bgp-gr-retention-not-sent`, error event: bgp-rr and bgp-rs withdraw a restarting peer's routes | none |
| AC-47 | B15: a mark-stale, attach-community or purge command to the RIB failed (`gr/gr.go`) | recent event `doctor-bgp-gr-rib-command-failed`, error event, naming peer and command | none |
| AC-48 | B16: a configured GR family left out of the advertised capability (over the RFC 4724 maximum, unknown family, not storable) (`gr/gr_capability.go`) | under the existing `doctor-bgp-gr-capability`, with no new code: the existing `bgp-gr-capability` config check keeps every case it judges from the tree, and a runtime check of the gr plugin reports, warning, naming peer, family and reason, a family the running plugin left out of the capability it built that the config walk accepted, because runtime families come from plugins; so one omission draws one row | none |
| AC-49 | B17: LLGR egress state not loaded in the process running the egress filter (`gr/gr_egress.go`) | `doctor-bgp-llgr-egress-unloaded`, error: stale routes are withdrawn or depreferenced as if no destination were LLGR-capable; runtime | none |
| AC-50 | B18: a peer's OPEN carried capability 64 or 71 that the gr plugin could not read (`gr/gr.go`) | under the existing `doctor-bgp-gr-capability-decode`, with no new code: `reportOpenDecodeFailure` already logs Warn and raises the error event; this AC adds a per-peer record of the last unreadable capability and a runtime finding under that code, warning, naming the peer: helper mode is not applied when it restarts; every site the A7 row names that still logs at Debug calls `reportOpenDecodeFailure` | none |

### Healthcheck and watchdog (`healthcheck`, `watchdog`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-51 | B19: a probe in DOWN, or timing out (`healthcheck/probe.go`) | `doctor-bgp-healthcheck-down`, warning, naming probe, state, last failure and the route effect; runtime; a probe exiting non-zero with no output still records its exit status | a probe DISABLED by config is not reported |
| AC-52 | B20: a state hook command failed or timed out (`healthcheck/hooks.go`) | recent event `doctor-bgp-healthcheck-hook-failed` naming probe and hook | none |
| AC-53 | B21: healthcheck could not drive bgp-watchdog (dispatch failed or non-done status; `healthcheck/healthcheck.go`) | recent event `doctor-bgp-healthcheck-watchdog-failed`, error event: the state change did not reach the route | none |
| AC-54 | B22: a probe `group` names no watchdog pool any peer configures (`watchdog/server.go`, `healthcheck/healthcheck.go`) | `doctor-bgp-healthcheck-group-unused`, warning: announce and withdraw affect zero peers; local | none |
| AC-55 | B23: a service IP not added to, or not removed from, its interface (`healthcheck/ip.go`) | `doctor-bgp-healthcheck-ip-unapplied`, warning, comparing `ipTracker.added` with the configured IPs; runtime | none |
| AC-56 | B35: the engine refused a watchdog announce or withdraw for a peer (`watchdog/server.go`) | recent event `doctor-bgp-watchdog-refused` naming peer, pool and reason; when a bus grant is the reason, the fix names the line of the peer's or group's `bus { receive ... }` block that lets `bgp:update` from the watchdog's endpoint through | none |
| AC-57 | B34: a watchdog route with a duplicate key or a family the index does not know (`watchdog/config.go`) | the commit is refused naming the route and the reason (exact-or-reject); `doctor-bgp-watchdog-route-dropped`, error, from `ze doctor config <file>`; local | none |

### Role (`role`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-58 | B26: role or OTC checks drop routes (`role/metrics.go` `metricRouteRejects`, `metricRouteSuppressions` by reason and peer) | `doctor-bgp-role-routes-dropped`, warning, naming peer, reason and count in the last hour; runtime | none: a leak drop is the procedure working; the row lets the operator see it |
| AC-59 | B27: a session refused with Role Mismatch (`role/role.go` `applyValidateOpen`) | `doctor-bgp-role-mismatch`, error, naming peer, local and received role; runtime from a per-peer last verdict kept in the role plugin; fix names the peer's `role` leaf | none |
| AC-60 | B24, the address half: a role-configured peer with no usable remote ip (a name that is not an address; `role/config.go`) | `doctor-bgp-role-config-unapplied`, error: no Role capability and no OTC gate on that peer; local | a group placeholder peer whose remote ip is filled per member is not reported |

### RPKI (`rpki`, `rpki_decorator`)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-61 | B30: VRPs or ASPA records dropped at the 1,000,000 caps, or routes not tracked for revalidation (`rpki/roa_cache.go`, `rpki/aspa_cache.go`, `rpki/aspa_tracker.go`, `rpki/origin_tracker.go`) | `doctor-rpki-table-full`, error, naming the table and its size; runtime | none |
| AC-62 | B31: an action override on a peer with no static remote ip, or `blackhole-exempt` with no blackhole community (`rpki/rpki_config.go`) | `doctor-rpki-peer-config-unapplied`, warning, naming peer and leaf; local | none |
| AC-63 | B32: a peer with `remote as 23456`, asn4 disabled and ASPA enabled (`rpki/aspa_verify.go`) | `doctor-rpki-aspa-as-trans`, warning: every route from it is ASPA Invalid; local; fix names enabling asn4 | none |
| AC-64 | B28: an RTR session group with no cache in sync (no VRPs loaded, or serial stale; `rpki/rtr_session.go`), once a cache has synced before, has failed an attempt, or has run its first attempt for more than one minute without completing a sync. Before that there is no row | `doctor-rpki-cache-down`, error, naming each cache, its retry time and last sync; runtime from the session group | `doctor-rpki-unreachable` stays the local host probe |
| AC-65 | B29: a cache sent a non-fatal Error Report (`rpki/rtr_session.go`) | recent event `doctor-rpki-cache-error-report` naming cache and RTR error code | none |
| AC-66 | B24, the value half: an invalid role, or an unrecognized or non-string export token (`role/config.go`) | the schema refuses the value while the config is read, naming the value and the valid forms (exact-or-reject): `import` is an enumeration and `export` a union of enumerations (`ze-role.yang`). `ze doctor config <file>` reports it as `doctor-config-parse`, error. The plugin's own verify refusal (`verifyRoleConfig`) and its `doctor-bgp-role-config-unapplied` finding for these values stay behind the schema as a second check: no config text reaches them with such a value, so their unit test hands them the config directly | none |
| AC-67 | B33: a batch validation command or an RPKI or decorated event emit failed (`rpki/rpki.go`, `rpki_decorator/decorator.go`) | recent event `doctor-rpki-verdict-undelivered`, error event: the engine or subscribers miss validation state | none |

### Defects owned here

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-68 | bgp-rs's SDK run returns an error (`rs/server.go` `RunRouteServer`) | the log line names bgp-rs and carries `doctor-plugin-stopped` | none |

AC-69 (the `statistics-timeout` YANG description) is dropped because it is done: commit `0359f97915` rewrote the description to state what `setStatisticsTimeout` sends, added `TestBMPStatisticsTimeoutDescription` (`bmp/yang_test.go`), and marked its row in `plan/journal/help-text-describes-superseded-behaviour.md` fixed; `docs/guide/bmp.md` agrees with it.

### Every check

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-70 | Every check above | message states the cause in plain words and why it matters; `fix` holds the exact command; reachable by `show doctor` on every surface; its unit test goes red when the detection is removed (recorded at implementation) | none |
| AC-71 | Every runtime check with its plugin run forked (`./le mock plugin-external <name>`) | answers the same rows as internal | none: the reason this spec routes through the callback |
| AC-72 | Every Warn or Error site the inventory places in a class row of this area (B25's `role/roleless.go` included) | carries that class's code as its `code` attribute | none |

### Not problem classes: each line carries the named code

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-73 | A6 engine-to-plugin event refused, 50 sites (`adj_rib_in/rib.go`, `adj_rib_in/rib_gate_events.go`, `rib/rib.go`, `rib/rib_structured.go`, `rib/rib_validation.go`, `rib/rib_event_sdk.go`, `rr/rr.go`, `rs/server.go`, `rs/server_handlers.go`) | each line carries `doctor-internal-defect` and raises it as a recent event | none |
| AC-74 | A6 self-reported defects, 11 sites (`adj_rib_in/rib_eligibility.go`, `rib/rib_bestchange.go`, `rib/rib_event_sdk.go`, `rib/rib_inject.go`, `rib/rib_pipeline_best.go`, `rib/rib_sent_lifecycle.go`, `rr/withdrawal.go`, `rs/worker.go`) | `doctor-internal-defect`, raised as a recent event | none |
| AC-75 | A6 registration failures at init, 5 sites (`adj_rib_in/register.go`, `bmp/register.go`, `rib/rib_commands_community.go`, `rib/rib_inject.go`) | the program panics with a message that starts `BUG:` and names what was refused: the plugin, the doctor check or the command. Nothing is recorded through `registry.RecordSetup`, and no site carries `doctor-plugin-setup-failed`: only a defect of the build can have a registration refused, and no operator can repair it (`docs/contributing/ze-go-style.md`) | none |
| AC-76 | Config refusals answered to the committer: 4 A6 sites (`bmp/bmp.go`) and 1 A7 site (`watchdog/config_tx.go`) | each line carries `config-plugin-verify` as its `code`, the code of a plugin's config verify refusal, which the `config-semantics` check already declares (`semanticsDoctorCheck`, `internal/component/config/doctor.go`) | none |
| AC-77 | A6 shutdown race, 2 sites (`rs/server.go`) | `doctor-internal-defect` | none |
| AC-78 | A6 benign notes, 2 sites (`rib/rib_replay.go` duplicate replay suppressed, `adj_rib_in/rib_validation.go` early verdict expired) | logged at Info: nothing is wrong and no operator action changes them | none: `doctor-bgp-rib-note` (CODES.md) is not registered, because a code for a non-problem would put a healthy box in doctor |
| AC-80 | A7 engine-contract invariants, 23 sites (`filter_community/handler.go`, `filter_irr/filter_irr.go`, `gr/gr.go`, `gr/gr_egress.go`, `gr/gr_capability.go`, `hostname/hostname.go`, `llnh/llnh.go`, `softver/softver.go`, `role/config.go`, `role/otc.go`, `role/removal.go`, `role/role.go`, `rpki/rpki.go`, `rpki/validate.go`) | `doctor-internal-defect`, raised as a recent event | none |
| AC-81 | A7 clamps behind YANG bounds, 4 sites (`gr/gr_capability.go`, `gr/gr_llgr.go`, `hostname/hostname.go`) | `doctor-internal-defect` | none |
| AC-82 | A7 RTR panic-guard follow-ups, 4 sites (`rpki/panic_guard.go`) | `doctor-internal-defect`, raised as a recent event | none |
| AC-83 | A7 RPKI log-only policy output, 3 sites (`rpki/rpki.go`) | logged at Info: it is the audit trail the operator chose with `log-only` | none: `doctor-rpki-log-only-retained` is not registered, for the reason of AC-78 |
| AC-84 | A7 outcomes reported to the caller: withdraw withheld (`cmd/announce/registry.go`), EPE teardown at stop (`epe/epe_plugin.go`) | the withdraw-withheld line at Info (the command succeeded); the EPE stop line `doctor-internal-defect` | none: `doctor-bgp-withdraw-withheld` is not registered, for the reason of AC-78 |
| AC-85 | `./le arch doctor-coverage report` after phase P10 (the BMP `route-action redistribute` warning it once waited on was removed by `fa74dc4c00`, A-5) | lists every Warn and Error site under `internal/component/bgp/plugins/` as covered, each with the code an AC above names | the sites of AC-79 (the A7 registration failures and the SDK-run failure lines) stay uncovered through the first release: their codes moved with AC-79 to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` by the ruling in `ai/META-DECISIONS.md`, "Goal and scope" |

AC-79 moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, section "Moved from the release specs", by the ruling in `ai/META-DECISIONS.md`, "Goal and scope".

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | runs `show doctor` while a BMP receiver port is taken | `HandleDoctor` → callback → bmp `OnDoctorCheck` → listener record | `test/plugin/doctor-bmp-receiver-not-listening.ci` |
| 2 | runs `ze doctor config <file>` before loading a config with a bad IRR `as-set` | local route → `config.ParseTreeForValidation` → the schema refuses the value → `doctor-config-parse`; no plugin check runs | `test/ui/doctor-bgp-plugins-config.ci` |
| 3 | runs `show doctor` after a forked bgp-rs failed a peer-up replay | bgp-rs raise → engine op → bus → `doctor-recent-events`; bgp-rs runtime check | `test/plugin/doctor-bgp-rs-runtime-external.ci` |
| 4 | runs `show doctor` with the RPKI cache down | rpki `OnDoctorCheck` → session group | `test/plugin/doctor-rpki-cache-down.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| the first transient AC's raise test (the route itself is tested by the existing `TestReportRaiseRouteBothTransports`) | the raising plugin's package | AC-1, both transports | |
| none here: the authenticated-source assertion is the existing `TestReportRaiseRouteBothTransports` (`internal/component/plugin/server/dispatch_report_test.go`, commit `d19b10fa01`) | plugin server | AC-1 relies on it | |
| `TestBGPPluginCodesRegistered` | `internal/core/diagnostic/codes_test.go` | AC-2 | |
| `TestRTRErrorReportLogAttributes` | `internal/component/bgp/plugins/rpki/rtr_session_test.go` | AC-3 | |
| `TestBGPPluginRuntimeChecksAnswerBothTransports` | the `doctor_test.go` of each plugin with a runtime check | A-1, AC-71 | |
| `TestDoctorRIB*`, `TestDoctorAdjRIBIn*` (one per AC) | `rib/doctor_test.go`, `adj_rib_in/doctor_test.go` | AC-4 to AC-13 | |
| `TestDoctorRouteServer*`, `TestDoctorReflector*` | `rs/doctor_test.go`, `rr/doctor_test.go` | AC-14 to AC-24 | |
| `TestDoctorBMP*` | `bmp/doctor_test.go` | AC-25 to AC-33 | |
| `TestDoctorAnnounce*`, `TestDoctorCommitOpen`, `TestDoctorEPE*`, `TestDoctorLSExport*`, `TestDoctorFilterFamily*` | the owning packages' `doctor_test.go` | AC-35, AC-37 to AC-41 | |
| `TestIRRASSetRefusedAtVerify`, `TestDoctorIRR*` | `filter_irr/doctor_test.go` | AC-34, AC-36, AC-42, AC-43 | |
| `TestDoctorCheckBGPStatementMEDExport`, `TestDoctorBlackholeWithheld` | `internal/component/bgp/config`, `filter_community/doctor_test.go` | AC-44, AC-45 | |
| `TestDoctorGR*` | `gr/doctor_test.go` | AC-46 to AC-50 | |
| `TestDoctorHealthcheck*`, `TestWatchdogRouteRefusedAtVerify`, `TestDoctorWatchdog*` | `healthcheck/doctor_test.go`, `watchdog/doctor_test.go` | AC-51 to AC-57 | |
| `TestDoctorRole*`, `TestRoleInvalidFormsRefusedAtVerify` | `role/doctor_test.go` | AC-58 to AC-60, AC-66 | |
| `TestDoctorRPKI*` | `rpki/doctor_test.go` | AC-61 to AC-65, AC-67 | |
| `TestRouteServerRunFailureNamesBgpRs` | `rs/server_test.go` | AC-68 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| AC-23 paused duration before a row | 1 s and up | 1 s reported | 999 ms not reported | N/A |
| AC-37 open commit age before a row | 60 s and up | 60 s reported | 59 s not reported | N/A |
| AC-61 VRP table at cap | 0 to 1,000,000 | 999,999 not reported | N/A | 1,000,000 reported |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-plugin-report-raise-external` (existing, commit `d19b10fa01`) | `test/plugin/doctor-plugin-report-raise-external.ci` | a forked plugin's event shows in `show doctor`; this spec adds no route test | |
| `doctor-bgp-rib-runtime` | `test/plugin/doctor-bgp-rib-runtime.ci` | an unstorable family is reported | |
| `doctor-bgp-rs-runtime-external` | `test/plugin/doctor-bgp-rs-runtime-external.ci` | forked bgp-rs answers its runtime check | |
| `doctor-bmp-receiver-not-listening` | `test/plugin/doctor-bmp-receiver-not-listening.ci` | taken receiver port reported with fix | |
| `doctor-bgp-plugins-config` | `test/ui/doctor-bgp-plugins-config.ci` | the schema refusal of a malformed `as-set` and of an invalid role `import` or `export` value, and local checks over a config file that parses | PASS (29/29 steps, 2026-12-25, including `role-import-bad.conf` and `role-export-bad.conf`) |
| `doctor-rpki-cache-down` | `test/plugin/doctor-rpki-cache-down.ci` | RTR cache refusing reported | PASS (2026-12-25) |
| `doctor-bgp-healthcheck-down` | `test/plugin/doctor-bgp-healthcheck-down.ci` | failing probe reported | PASS (2026-12-25) |
| `watchdog-duplicate-route-starts` | `test/plugin/watchdog-duplicate-route-starts.ci` | bad watchdog route keeps down only its own peers at `ze start` while other peers run (AC-57) | PASS (2026-12-25) |
| `doctor-bgp-all-runtime-external` | `test/plugin/doctor-bgp-all-runtime-external.ci` | all 12 forkable BGP runtime-doctor plugins run under `process separate;` and answer `show doctor \| json` over TLS (AC-71) | PASS live (13/13) + 5/5 repeats (2026-12-25) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | no wire-visible BGP, BMP or RTR change: this spec reads state and reports it | - |

## Files to Modify
- `internal/component/bgp/plugins/rib/`, `adj_rib_in/` - failure records, checks, codes (P2)
- `internal/component/bgp/plugins/rs/`, `rr/` - failure records, checks, codes; `rs/server.go` `RunRouteServer` message (P3)
- `internal/component/bgp/plugins/bmp/` - listener and collector records, checks (P4)
- `internal/component/bgp/plugins/cmd/announce/`, `cmd/commit/`, `internal/component/bgp/transaction/`, `epe/`, `ls_export/`, `filter_family/` (P5)
- `internal/component/bgp/plugins/filter_irr/`, `filter_community/`, and `internal/component/bgp/config/statement_checks.go` for AC-44 (P6)
- `internal/component/bgp/plugins/gr/` (P7)
- `internal/component/bgp/plugins/healthcheck/`, `watchdog/` (P8)
- `internal/component/bgp/plugins/role/`, `rpki/`, `rpki_decorator/` (P9)
- every remaining file the AC-73 to AC-84 groups name (P10)
- `docs/architecture/doctor-and-health-checks.md` (the raise route's pages, `docs/architecture/api/process-protocol.md` "Plugin problems" and `docs/plugin-development/`, landed with commit `d19b10fa01` and change only where a check here makes them wrong)

## Files to Create
- `internal/component/bgp/plugins/<plugin>/doctor.go` (+ `doctor_test.go`) for each plugin that has none
- the six `.ci` files this spec owns in the Functional Tests table (the raise route's `.ci`, `test/plugin/doctor-plugin-report-raise-external.ci`, exists)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | no YANG change: the `statistics-timeout` description was fixed by `0359f97915`, and the `ze-plugin-engine.yang` raise RPC `report-issue` exists |
| YANG validation constraints | N-A | no new leaf |
| YANG custom validators | N-A | the verify refusal of AC-57 lives in the plugin's config verify; the values of AC-34 and AC-66 are refused by YANG types that exist (`irr-as-set`, `5916dd6dc3`, and the enumerations of `ze-role.yang`) |
| CLI commands/flags | N-A | no new command; fixes name existing ones |
| CLI grammar (keyword before value) | N-A | no new command |
| Editor autocomplete | N-A | no new leaf |
| Functional test for new RPC/API | No | this spec adds no RPC; the raise RPC `report-issue` and its `.ci` exist (commit `d19b10fa01`) |
| Pipe completeness | N-A | `show doctor` output unchanged in shape |
| Env var registration | N-A | none |
| Doctor check for runtime dependencies | Yes | this spec |
| Prometheus counters/metrics | No | the failure records are doctor state; existing role metrics are read, none added |
| BGP family surface (new SAFI / capability / attribute) | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | doctor coverage grows; no feature file states doctor coverage per plugin |
| 2 | Config syntax changed? | No | refusals of already-invalid forms; syntax unchanged |
| 3 | CLI command added/changed? | No | - |
| 4 | API/RPC added/changed? | No | this spec adds no RPC; the raise RPC `report-issue` and its `process-protocol.md` section exist |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` if it lists doctor checks per plugin; checked in P10 |
| 6 | Has a user guide page? | Yes | `docs/guide/bmp.md`, where a BMP check of P4 changes what it says; its `statistics-timeout` text already agrees with the YANG (`0359f97915`) |
| 7 | Wire format changed? | No | - |
| 8 | Plugin SDK/protocol changed? | No | the SDK raise method `RaiseIssue` exists; this spec only calls it and declares Stage 1 doctor checks in an existing field |
| 9 | RFC behavior implemented, changed, or newly proven? | No | - |
| 10 | Test infrastructure changed? | No | - |
| 11 | Affects daemon comparison? | No | - |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md`: plugin runtime checks through the callback, each new check and each code added to an existing check in its table (the raise route for forked plugins is documented there already) |
| 13 | Route metadata keys added/changed? | No | - |
| 14 | Prometheus counters added/changed? | No | - |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | - |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/core-design.md` section 15 (the report bus: the forked raise route `report-issue` landed with commit `d19b10fa01`, and this spec's sites change nothing it says); `docs/features/ai-first.md` (declared by `bmp/doctor.go` and `registry/doctor.go`: the plugin-owned doctor checks it describes gain the runtime kind); the rest derived per phase with `./le spec citation anchors spec plan/post-release/features/spec-doctor-coverage-7-bgp-plugins.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/bmp.md` receiver and collector examples checked against the YANG in P4 |

### Public Pages

Search of 2026-12-24 and 2026-12-25: the codes and check names of this spec, and source anchors to all `Spec-work` changed files, over `docs/`, `features/` and `website/`.

| Page | Answer |
|------|--------|
| `docs/guide/health-checks.md` | updated (`aeced25dc7`): rows for the BMP receiver, unstorable family, RPKI cache, healthcheck and role codes |
| `docs/guide/bmp.md` | updated (`aeced25dc7`): the receiver, collector and local probe text |
| `docs/architecture/doctor-and-health-checks.md` | updated (`aeced25dc7`, `fa88365999`, architecture page): the local checks and each plugin runtime check |
| `features/system-readiness.md` | updated in commit A: renewed `Doc review` to 2026-12-25 for the `docs/guide/health-checks.md` updates |
| `docs/guide/production-diagnostics.md` | read, no change (`checked`): names no check of this spec, and its general steps still hold |
| `website/use-cases/flowspec-injection/index.md` | read, no change (`checked`): tied by source anchor to `rib_flowspec_validation.go`; its FlowSpec injection, commit and authorization text still holds |
| `website/use-cases/transit-edge-rpki/index.md`, `website/use-cases/route-server/index.md` | read, no change (`checked`): tied by source anchor to changed files, and what they say of validation timeout, forwarding and replay still holds |
| `website/compare/bgp.md`, `website/compare/nos.md`, `docs/comparison.md` | none: a search for `doctor` finds no text on the BGP plugin checks |
| Wiki pages behind until the next wiki sync | `bgp-filter-irr.md`, `health-checks.md`, `rpki.md` |

## Design presentation

### What changes

`show doctor` on every daemon surface, and `ze doctor config <file>` for the config-tree checks, report each problem class of the BGP plugins (RIB, Adj-RIB-In, route server and reflector, BMP, the command plugins, the IRR, modify and community filters, GR, healthcheck, watchdog, role, RPKI) with its cause and the command that fixes it, under a registered doctor code. A check over the config tree registers in the plugin's `registry.Registration` at `post-config`; a check over live plugin state is declared at Stage 1 and answered by the plugin's `OnDoctorCheck`, so it reads the right state whether the plugin runs internal or forked; a transient failure raises a coded event that `doctor-recent-events` shows. Three invalid config forms (IRR `as-set`, watchdog, role values) are refused at commit as well as reported. The schema refuses the `as-set` and the role values, so `ze doctor config <file>` reports those two as `doctor-config-parse`; the watchdog plugin's verify refuses the third. Every Warn and Error line in `internal/component/bgp/plugins/` names its doctor code.

### Before and after

1. A BMP receiver address that cannot be served (AC-25). Before: a failed bind is answered as an error of the apply, an accept loop that ends logs a Warn line, and no `show doctor` row names either. After: `show doctor` shows an error row under `doctor-bmp-receiver-not-listening` naming the address and the bind error, with the fixing command on its own line.
2. An RTR cache with no session in sync (AC-64). Before: only the local host probe `doctor-rpki-unreachable` reports a cache, and only when no TCP connection opens. After: the `rpki` plugin's runtime check reports `doctor-rpki-cache-down`, naming each cache, its retry time and last sync.
3. An invalid role value (AC-66). Before and after, the operator sees the same: the schema refuses the value while the config is read, and `ze doctor config <file>` reports `doctor-config-parse`. What changes is behind the schema: the plugin logged such a value and went on, and now its verify refuses it too.
4. The RTR non-fatal Error Report line (AC-3). Before: its `code` attribute holds the RTR error code. After: the RTR code is `error-code` and `code` is the doctor code.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A daemon-side `diagnostic.RegisterDoctorCheck` runtime check reading the plugin's package | it reads an empty copy when the plugin runs forked (`ai/doors/system.md`) |
| Each plugin keeps its own recent-failure list and answers it from its runtime check | an internal plugin's raise already lands on the daemon bus, so a per-plugin list would show it twice; one bus keeps `doctor-recent-events` the only reader (parent O-2) |
| A doctor warning only for the invalid config forms | exact-or-reject (`ai/doors/system.md`); the doctor half lets `ze doctor config <file>` name them before a boot load |
| One session-ready code per plugin | one class: the report is timing only |
| A central naming pass for the new codes | the inventory gives a gap row with no name its code from its area child |

### Documents departed from

None. C-1 moved `bgp-rib-family-storage` (AC-4 local half), `bgp-bmp-receiver-listen` (AC-25 local half), and `bgp-bmp-loc-rib-identity` (AC-31) into each plugin's `Registration.DoctorChecks` field (`aeced25dc7`), matching `docs/architecture/doctor-and-health-checks.md` ("Where each owner registers its check").

### Choices for Thomas

None is open. C-1 asked how `bgp-rib-family-storage` (AC-4, local half), `bgp-bmp-receiver-listen` (AC-25, local half) and `bgp-bmp-loc-rib-identity` (AC-31) register. It is resolved: the three checks are in the `Registration.DoctorChecks` field, as the design page asks, so no document is departed from.

The scope and the code per class are not open: they come from the parent's owner decisions O-2 and O-3 and the inventory.

## Implementation Steps

Phases are cut for one agent of about 60 tool calls each. The raise route and event-code registration they use exist (Depends); P1 comes before every runtime check.

1. **Phase P0: codes** -- code registration (AC-2, transient codes through `diagnostic.RegisterEventCode`), the RTR attribute rename (AC-3); AC-1 is proved by the first transient AC that raises through `RaiseIssue`
   - Tests: `TestBGPPluginCodesRegistered`, `TestRTRErrorReportLogAttributes`
   - Files: each owning plugin’s diagnostic registration and `rpki/rtr_session.go`
   - Verify: `ze show diagnostic` explains every code
2. **Phase P1: wiring** -- each plugin with a runtime AC declares its runtime check in its `sdk.Registration` and answers it with `OnDoctorCheck`, empty at first
   - Tests: `TestBGPPluginRuntimeChecksAnswerBothTransports`, `test/plugin/doctor-bgp-rib-runtime.ci` (red until P2)
   - Files: the runners of rib, adj_rib_in, rs, rr, bmp, cmd/commit, ls_export, filter_family, filter_irr, gr, healthcheck, role, rpki; where a plugin already declares a runtime check (rib, rr, rs, filter_irr) a new check joins its declarations and its existing `OnDoctorCheck` dispatch, and an AC that extends an existing check (Existing Mechanisms) adds to it instead
   - Verify: each plugin's Stage 1 registration accepted (no `validateDoctorCheckDecls` or `refuseDoctorCheckDeclaredTwice` refusal: every runtime check name differs from the names in the plugin's registry row); each check reachable internal and forked. `./le plugin declarations check` judges commands and pipe aliases only, so it proves nothing about doctor checks
3. **Phase P2: RIB and Adj-RIB-In** -- AC-4 to AC-13, the per-peer split and promotion records
4. **Phase P3: route server and reflector** -- AC-14 to AC-24 (AC-16's route-server half is child 6 AC-25; its reflector half is `bgp-rr`'s own `bgp-rr-attach-grants` check, R-6), the per-peer replay record, AC-68
5. **Phase P4: BMP** -- AC-25 to AC-33, listener and collector records
6. **Phase P5: announce, commit, EPE, BGP-LS export, filter-family** -- AC-35, AC-37 to AC-41 (AC-38 reads the landed `RunsInProcessOnly` field and its `plugin-external-in-process` check)
7. **Phase P6: IRR, modify, community filters** -- AC-34, AC-36, AC-42 to AC-45. `filter_irr` carries two checks: a config check (AC-34, AC-36) and a runtime check (AC-42, AC-43) that `spec-doctor-coverage-15-system` AC-19 joins with `doctor-bgp-irr-stale-data`; whichever spec lands first creates the runtime check
8. **Phase P7: GR** -- AC-46 to AC-50
9. **Phase P8: healthcheck and watchdog** -- AC-51 to AC-57
10. **Phase P9: role and RPKI** -- AC-58 to AC-67
11. **Phase P10: codes on every remaining line** -- AC-72 to AC-85; closes with `./le arch doctor-coverage report` over the area

Each of P2 to P9 follows the same order: write the check's unit test against a fixture state (red), keep the state the check reads, write the check and its code, raise the transient events, put the code on the class's log lines, then the phase's `.ci`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | every AC-N has an implementation at file and symbol |
| Correctness | a runtime check reads only its own process's state; no check reads `ctx.Tree` at the runtime phase |
| Correctness | a transient raise happens once per failure, never per route |
| Naming | every code starts `doctor-`, kebab-case, registered once |
| Data flow | no daemon package names a BGP plugin; no plugin reads the reactor's grant predicate |
| Rule: user-facing-errors | every message gives problem, why, fix on its own line |
| Rule: no-layering | one raise route; one check and one code for the route-server grant fault (child 6 AC-25) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| every code registered | `ze show diagnostic <code>` for each, in `TestBGPPluginCodesRegistered` |
| every site in the area covered | `./le arch doctor-coverage report` over `internal/component/bgp/plugins/` |
| runtime checks on both transports | `./le mock plugin-external <name>` per plugin with a runtime check |
| journal row closed | the `RunRouteServer` row's Fix cell reads `fixed:` in commit A |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | the raise engine op takes the source from the authenticated connection, never from the payload; fields bounded by the bus's limits |
| Resource exhaustion | failure records keyed by configured entities and removed with them; the bus ring bounded |
| Error leakage | messages name peers, collectors and caches the operator configured; no secret (TCP-MD5 key, RTR credentials) in a message |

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

- The A6 `statistics-timeout` row read the YANG description, not the producer: `setStatisticsTimeout` has sent the report since 10d66f9dbd. The row's real defect is the description (journal row below)

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/error-answered-with-another-errors-code.md` | 2026-11-10 | `RunRouteServer` logs `rr plugin failed` |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Runtime checks are answered by the owning plugin through `ze-plugin-callback:doctor-check` | a daemon-side `diagnostic.RegisterDoctorCheck` runtime check reading the plugin's package | the daemon-side check reads an empty copy when the plugin runs forked (`ai/doors/system.md`) |
| A forked plugin's transient event reaches the daemon bus through the existing SDK raise RPC `report-issue` (`sdk.Plugin.RaiseIssue`) | each plugin keeps its own recent-failure list and answers it from its runtime check | an internal plugin's raise already lands on the daemon bus, so a per-plugin list would show it twice; one bus keeps `doctor-recent-events` the only reader (parent O-2) |
| Invalid config forms are refused and also reported from a config file: AC-57 at verify, the values of AC-34 and AC-66 by the schema, reported as `doctor-config-parse` | a doctor warning only | exact-or-reject (`ai/doors/system.md`); the doctor half lets `ze doctor config <file>` name them before a boot load |
| Benign notes, log-only RPKI output and withdraw-withheld drop to Info | register `doctor-bgp-rib-note`, `doctor-rpki-log-only-retained`, `doctor-bgp-withdraw-withheld` | a Warn that reports no problem puts a healthy box in doctor; Info is the level of output the operator asked for |
| The A6 session-ready rows and the A7 `watchdog` session-ready line share `doctor-bgp-session-ready-failed` | one code per plugin | one class: the report is timing only |
| New codes are named here | a central naming pass | the inventory: "A gap row with no name gets its code from its area child"; the names CODES.md already holds are used as written |

## Known Limitations

- BMP `route-action redistribute` is refused by the monitor-only schema. `spec-bmp-route-action-redistribute-acts-as-monitor` removed its obsolete warning (`fa74dc4c00`). See `docs/guide/bmp.md`, Receiver Configuration.
- The plugin-stopped class landed with the plugin-infra child 12 (the `plugin-stopped` check), and the OPEN refusal class is the bgp-engine child's (inventory, "Merged rows")

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout: the scoped package tests (`-tags ze_bgp`, plus `ze_bmp` for `bmp`), the component groups and functional suites `./le repo changed scope print both` reaches: `./le test unit bgp` for the plugin packages, `./le test functional plugin` for the `test/plugin/*doctor*.ci` files and `./le test functional ui` for `test/ui/doctor-bgp-plugins-config.ci`. No agent runs any `./le verify` command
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
- [ ] Interop tests: N-A, no wire change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + the `RunRouteServer` journal row marked `fixed:`
- [ ] **Commit B:** `remove plan/post-release/features/spec-doctor-coverage-7-bgp-plugins.md` only, in the same `./le commit create` script

## Amendments to the criteria (2026-12-24)

An independent `ze-design-judge` read three proposed amendments and refused the design as a whole. It approved the wording of AC-25 and AC-64. The open point of AC-75, whether two of its files may panic while two record, was settled by changing the code: all four panic now. The AC rows above hold the amended text. That text, and the AC-66 row corrected after the refusal, have not been judged again.

### AC-25

- **Before (Expected):** an error on both routes: "`doctor-bmp-receiver-not-listening`, error, naming address and the bind error"
- **Now:** the local probe warns when the address is already in use. Every other bind error, and the runtime finding, stay errors.
- **Reason:** on a live router Ze itself holds the port. The probe cannot tell that Ze from another program, so an error would report a healthy router as not ready. The false error appears in two cases: no daemon answers `ze doctor`, or `ze doctor config <file>` checks an explicit file (`bmp/doctor_receiver.go`, `receiverNotListening`; `TestDoctorBMPReceiverProbeSeverity`).

### AC-75

- **Before (Expected):** "`doctor-plugin-setup-failed`, and each site records its outcome through `registry.RecordSetup`", for all four files
- **Now:** all four files panic with a message that starts `BUG:`, and nothing is recorded.
- **Reason:** `docs/contributing/ze-go-style.md` and the registration-sites gate require it, and the failure is a defect of the build, which no operator can repair. `e549273cb5` made the two RIB sites panic. The closing change does the same in `bmp/register.go` (`mustRegisterPlugin`, `mustRegisterDoctorCheck`) and `adj_rib_in/register.go` (`mustRegister`).
- **Unchanged:** `registry.RecordSetup` and the `plugin-setup` check stay for the plugins that record what their setup achieved (`docs/architecture/plugin/plugin-system.md`, "The setup record: a plugin's second declaration").

### AC-64

- **Before (Input):** "B28: an RTR session group with no cache in sync (no VRPs loaded, or serial stale; `rpki/rtr_session.go`)"
- **Now:** a row appears once a cache has synced before, has failed an attempt, or has run its first attempt for more than one minute without completing a sync.
- **Reason:** a cache that accepts the connection and stays silent never fails an attempt, so it would never be reported. A row in the first seconds after a start would be false (`rpki/doctor_runtime.go`, `firstAttemptSettled`, `firstAttemptMax`; `TestDoctorRuntimeRPKISilentCache`, `TestDoctorRuntimeRPKIFirstAttemptPending`).

## Implementation Summary

Closed on 2026-12-25. All implementation commits (`ba71220f92` through `1f60e3cb8e`, plus watchdog start peer-holds `fa88365999`) are landed on `main`, and every unit test, functional `.ci` test, AC-70 mutation red proof, AC-71 all-12-forked check, AC-72/AC-85 coverage report, and independent review gate is green.

### What Was Implemented
- Runtime doctor checks in 13 BGP plugins, declared at Stage 1 and answered by `OnDoctorCheck` (`ca124c6c0d` through `2fe8cfacd6`, `aeced25dc7`)
- Local config-phase checks in `Registration.DoctorChecks` (`bgp-rib-family-storage`, `bgp-bmp-receiver-listen`, `bgp-bmp-loc-rib-identity`, `bgp-gr-capability`, `bgp-role-config`, `bgp-watchdog-routes`, `bgp-rr-attach-grants`, `bgp-filter-irr-*`), `bgp-statement-med-export` in `internal/component/bgp/config/statement_checks.go`, commit refusal for bad watchdog routes, and per-peer start holds (`fa88365999`)
- `DaemonConfig` on `registry.DoctorCheckContext` and `config.RegisterListenerOwnDoctorCheck` (`082dd525a2`) so config probes stay silent when the daemon's own runtime check answers
- Doctor codes on every Warn and Error line under `internal/component/bgp/plugins/` (except AC-79 moved to `spec-doctor-reports-failed-plugin-startup.md`) and `sdk.Plugin.RaiseIssue` events for transient failures
- External forked-process proof for all 12 forkable BGP runtime-doctor plugins (`test/plugin/doctor-bgp-all-runtime-external.ci`, `1f60e3cb8e`) and start-time watchdog peer-hold proof (`test/plugin/watchdog-duplicate-route-starts.ci`, `fa88365999`)

### Bugs Found/Fixed
- hostname, llnh and softver never raised their invalid JSON fault, because the shared extractor refused first: the new `doctor_test.go` of each
- fix lines named commands Ze does not have: `doctor_fix_test.go` in watchdog, ls_export and filter_family, `doctor_reports_test.go` in adj_rib_in (`aeced25dc7`)
- findings that never cleared (unstorable family, full BMP receiver): `TestDoctorFamilyUnstorableClearsWhenTheSessionEnds`, `TestDoctorBMPReceiverFullEndsWithAFreeSession` (`aeced25dc7`)
- discard reports without a bound: `TestForwardDiscardReportsAreBoundedPerSource` (`aeced25dc7`)
- a session-ready record written after the session went down: `TestDoctorRouteServerSessionReadyAfterDown`, `TestDoctorReflectorSessionReadyAfterDown` (`aeced25dc7`)
- a silent RPKI cache never reported: one-minute first-attempt bound in `rpki/doctor_runtime.go` (`firstAttemptSettled`, `firstAttemptMax`) and `rpki/rtr_session.go` (`firstAttempt`, `markAttemptStarted`), proven by `TestDoctorRuntimeRPKISilentCache` and `TestDoctorRuntimeRPKIFirstAttemptPending` (`aeced25dc7`)
- a bad watchdog route stopped `ze start` instead of keeping down only affected peers: resolved via `configjson.RegisterPeerHolds` / `watchdogPeerHolds` (`fa88365999`, `test/plugin/watchdog-duplicate-route-starts.ci`)

### Documentation Updates
- `docs/architecture/doctor-and-health-checks.md`, `docs/guide/bmp.md`, `docs/guide/health-checks.md` (`aeced25dc7`), `docs/architecture/config/syntax.md` and `docs/architecture/rib-transition.md` (`fa88365999`), each new claim with its source anchor
- `features/system-readiness.md`: renewed `Doc review` to 2026-12-25 for `docs/guide/health-checks.md` and `docs/guide/production-diagnostics.md`
- `website/changes/fragments/doctor-coverage-7-bgp-plugins.md`: updated `checked` to include `website/use-cases/flowspec-injection/index.md` beside `docs/guide/production-diagnostics.md`, `website/use-cases/transit-edge-rpki/index.md`, and `website/use-cases/route-server/index.md`
- Doc checks: `./le doc check all` ran on 2026-12-25 — YANG/handler contract (588 commands) passed; the remaining failures are unrelated concurrent work (`internal/component/config/config_path_override.go` compile error from another session, 2 unrelated journal captures, and 3 digest links to `ai/PACKAGE-MAP.md`). No doc check failure touches any file of this spec.
- Public pages: the Public Pages table above
- Wiki pages behind until the next wiki sync: `bgp-filter-irr.md`, `health-checks.md`, `rpki.md`

### Deviations from Plan
- AC-44's check lives in `internal/component/bgp/config/statement_checks.go`, because the deletion is a policy statement action now
- The rows of AC-25, AC-64 and AC-75 were amended: "Amendments to the criteria"
- AC-66: the schema already refused the values, so its row was corrected as that of AC-34 was
- The local halves of AC-4 and AC-25, and AC-31, first registered through `diagnostic.RegisterDoctorCheck`. They moved to `Registration.DoctorChecks` on 2026-12-24 (C-1). Their rows print after those of the in-tree checks of the phase now; nothing else an operator sees changes
- Several tests have other names or files than the TDD plan gives; the audit names the ones that exist

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-4: each fix command exists as written | four fix forms named commands Ze does not have | review | corrected, with tests on the corrected ones; the other fix lines were not each resolved |
| assumption | A-3: no verify path refused the invalid `as-set` | the YANG type `irr-as-set` refuses it | read of the code | AC-34 is met by the schema |
| assumption | A-3: no verify path refused an invalid role value | the YANG enumerations of `ze-role.yang` refuse it while the config is read | the design judge's refusal, then a run of `ze doctor config` on both forms | AC-66 is met by the schema; its row was corrected |
| approach | AC-44 planned in `filter_modify` | the deletion moved to policy statements | criteria audit | row corrected |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| every problem class of the area reported with cause and fix | Done | the checks of each BGP plugin (`rib`, `adj_rib_in`, `rs`, `rr`, `bmp`, `cmd/announce`, `cmd/commit`, `epe`, `ls_export`, `filter_family`, `filter_irr`, `filter_community`, `gr`, `healthcheck`, `watchdog`, `role`, `rpki`, `rpki_decorator`) and `bgp/config/statement_checks.go` | all unit, functional, and AC-70 mutation red proofs verified on 2026-12-25 |
| checks read the plugin's own process | Done | Stage 1 `sdk.Registration.DoctorChecks` + `OnDoctorCheck` | proven on both transports (`TestBGPPluginRuntimeChecksAnswerBothTransports`) and externally over TLS for all 12 forkable plugins (`test/plugin/doctor-bgp-all-runtime-external.ci`, AC-71) |
| every Warn and Error line names its code | Done | `./le arch doctor-coverage report` | verified 2026-12-25: every Warn/Error site under `internal/component/bgp/plugins/` is covered except exclusively AC-79 moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 to AC-3 | Done | `TestDoctorTransientIssueWireDelivery`, `TestBGPPluginCodesRegistered` (`internal/component/plugin/all/bgp_doctor_codes_test.go`), `TestRTRErrorReportLogAttributes`, `TestDoctorRPKICacheErrorReportRaisesEvent` | |
| AC-4 to AC-13 | Done | `TestDoctor*` in `rib` and `adj_rib_in`, `TestDoctorConfiguredFamilyUnstorable`, `TestDoctorFamilyUnstorableClearsWhenTheSessionEnds` | `rib` whole-package PASS (47.007s) |
| AC-14 to AC-24 | Done | `TestDoctorRouteServer*`, `TestDoctorReflector*`, `TestDoctorReflectorAttachGrants` | |
| AC-25 | Changed | `TestDoctorBMPReceiverNotListening`, `TestDoctorBMPReceiverListenProbe`, `TestDoctorBMPReceiverProbeSeverity` | row amended and confirmed by design judge (`b4f4f82b`); `bmp` whole-package PASS (17.499s) |
| AC-26 to AC-33 | Done | `TestDoctorBMP*`, `TestCheckBMPLocRIBIdentity`, `TestBMPDoctorCheckRegistered` | |
| AC-34 to AC-43 | Done | `TestIRRASSetRefusedAtVerify`, `TestDoctorIRR*`, and the announce, commit, epe, ls_export and filter_family tests | AC-38 mutation red confirmed (`TestDoctorEPERunsInProcessOnly`, `TestDoctorLSExportRunsInProcessOnly`) |
| AC-44, AC-45 | Done | `TestDoctorCheckBGPStatementMEDExport`, `TestDoctorBlackholeWithheld` | |
| AC-46 to AC-57 | Done | `TestDoctorGR*`, `TestDoctorHealthcheck*`, `TestDoctorWatchdog*`, `TestWatchdogRouteRefusedAtVerify`, `test/plugin/watchdog-duplicate-route-starts.ci` | `watchdog` whole-package PASS (0.399s) |
| AC-58 to AC-63, AC-65, AC-67 | Done | the role, rpki and rpki_decorator tests | |
| AC-66 | Done | `TestRoleVerifyAndDoctorRefuseInvalidRoleAndExportTokens` + `test/ui/doctor-bgp-plugins-config.ci` (`role-import-bad.conf` & `role-export-bad.conf`) | promoted and PASS (29/29 steps, 2.5s, 2026-12-25) |
| AC-64 | Changed | `TestDoctorRuntimeRPKICacheDown`, `TestDoctorRuntimeRPKISilentCache`, `TestDoctorRuntimeRPKIFirstAttemptPending` | row amended and confirmed by design judge; `rpki` whole-package PASS (39.277s) |
| AC-68 | Done | `TestRouteServerRunFailureNamesBgpRs` | mutation red confirmed in `rs/server_test.go` (`TestRouteServerRunFailureNamesBgpRs`) |
| AC-70 | Done | every check's unit test confirmed red under `-overlay` mutation, including all 5 previously outstanding proofs (`TestRouteServerRunFailureNamesBgpRs`, `TestDoctorAdjRIBInRefusedRegistrationPanics`, `TestDoctorBMPRefusedRegistrationPanics`, `TestDoctorEPERunsInProcessOnly`, `TestDoctorLSExportRunsInProcessOnly`) | 5/5 confirmed RED on 2026-12-25 |
| AC-71 | Done | `TestBGPPluginRuntimeChecksAnswerBothTransports` (all 13 plugins on `native` and `framed-json`, PASS 2.994s) + `test/plugin/doctor-bgp-all-runtime-external.ci` (all 12 forkable plugins under `process separate;`, PASS 13/13 live + 5/5 repeats, avg 1.8s) | `bgp-ls-export` is `RunsInProcessOnly: true` |
| AC-72, AC-85 | Done | `./le arch doctor-coverage report` on 2026-12-25 | every Warn/Error site under `internal/component/bgp/plugins/` covered except exclusively AC-79 moved to `spec-doctor-reports-failed-plugin-startup.md` |
| AC-73, AC-74, AC-77, AC-82 | Done | transient event tests of `rib`, `rr`, `rs`, `adj_rib_in`, `rpki` | |
| AC-75 | Changed | `TestDoctorAdjRIBInRefusedRegistrationPanics`, `TestDoctorBMPRefusedRegistrationPanics` | row amended and confirmed by design judge; both mutation reds confirmed 2026-12-25 |
| AC-76, AC-78, AC-80, AC-81, AC-83, AC-84 | Done | config-verify, internal defect and Info line tests of each package | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| the `TestDoctor*` families | Done | the packages named in the plan | all green 2026-12-25 |
| `TestBGPPluginCodesRegistered` | Done | `internal/component/plugin/all/bgp_doctor_codes_test.go` | PASS with `TestBGPPluginRuntimeChecksAnswerBothTransports` (2.994s) |
| `TestRTRErrorReportLogAttributes` | Done | `internal/component/bgp/plugins/rpki/rtr_session_test.go` | PASS (`rpki` 39.277s) |
| `TestRoleInvalidFormsRefusedAtVerify` | Changed | `TestRoleVerifyAndDoctorRefuseInvalidRoleAndExportTokens` (`role/doctor_test.go`) + `test/ui/doctor-bgp-plugins-config.ci` | both plugin verify and schema refusal proven |
| the nine `.ci` files | Done | `test/plugin/` (8 files) and `test/ui/doctor-bgp-plugins-config.ci` | 9/9 PASS 2026-12-25 |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| the plugin directories of P2 to P9 | Done | all landed in `ba71220f92`..`1f60e3cb8e` |
| `filter_modify/` | Changed | replaced by `internal/component/bgp/config/statement_checks.go` |
| `docs/architecture/doctor-and-health-checks.md` | Done | updated in `aeced25dc7`, `fa88365999` |

### Audit Summary
- **Total items:** 83 criteria (AC-1 to AC-85 without AC-69 and AC-79)
- **Done:** 83 (including 3 amended criteria AC-25, AC-64, AC-75)
- **Partial:** none
- **Skipped:** none
- **Changed:** AC-25, AC-64, AC-66, AC-75 (all confirmed by independent design judge; final re-judge runs on the updated spec before closure commits)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| a live fault is named by `show doctor` through the daemon | functional | PASS 2026-12-25: `test/plugin/doctor-bgp-rib-runtime.ci` (2.8s), `test/plugin/doctor-bgp-healthcheck-down.ci`, `test/plugin/doctor-rpki-cache-down.ci`, `test/plugin/doctor-bmp-receiver-not-listening.ci` |
| the answer comes from the plugin's own process | functional | PASS 2026-12-25: `test/plugin/doctor-bgp-all-runtime-external.ci` (all 12 forkable BGP runtime-doctor plugins under `process separate;`, 13/13 steps live in 3.7s + 5/5 repeats avg 1.8s), `test/plugin/doctor-bgp-rs-runtime-external.ci` (2.8s), `test/plugin/doctor-plugin-report-raise-external.ci` (2.3s), plus `TestBGPPluginRuntimeChecksAnswerBothTransports` (all 13 plugins on `native` and `framed-json`, 2.994s) |
| a config fault is named before a start, with its fix | functional | PASS 2026-12-25: `test/ui/doctor-bgp-plugins-config.ci` (29/29 steps, 2.5s, including `role-import-bad.conf` & `role-export-bad.conf`) and `test/plugin/watchdog-duplicate-route-starts.ci` (2.3s) |
| each problem class is reported and every Warn/Error site covered | unit + gate | PASS 2026-12-25: package runs (`rib` 47.007s, `bmp` 17.499s, `doctor` 1.738s, `watchdog` 0.399s, `rpki` 39.277s, `plugin/all` 2.994s), 5/5 remaining AC-70 mutation reds confirmed via `-overlay`, and `./le arch doctor-coverage report` shows 100% coverage of `internal/component/bgp/plugins/` aside from AC-79 moved to `spec-doctor-reports-failed-plugin-startup.md` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| the plugin run and registration failure lines (AC-79) | moved by the ruling in `ai/META-DECISIONS.md` | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/doctor-coverage-7-bgp-plugins-866cf3d0-3c39-4a08-998f-9ce07908a2ab.md` |
| `./le spec review check` | PASS (`review_gate: OK`, 235 code files pinned to HEAD blobs / 5 removed `filter_modify/*.go`, 233 checked directly against clean working tree; 2 dirty from unrelated sessions pinned to HEAD blobs) |
| Rounds | 3 (Round 1 in two halves, Round 2 independent fix check, Round 3 inline `/ze-review` + `/ze-review-spec` over `aeced25dc7`, `fa88365999`, `1f60e3cb8e`, and design-documents + 7-question Go style pass — 0 BLOCKER, 0 ISSUE) |
| Reviewer lenses used | Logic/security/wiring/docs, Design documents (all 36 decision rows verified `agrees`), 7-question Go style pass (`docs/contributing/ze-go-style.md`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| a-1, b-1 | ISSUE | fix lines name a command Ze does not have | adj_rib_in, watchdog, ls_export and others | existing commands, with tests (`aeced25dc7`) |
| a-2 | ISSUE | unstorable family never cleared | rib | cleared when the session ends (`aeced25dc7`) |
| a-3 | ISSUE | one omitted GR family gave two rows | gr | the config check leaves it to the runtime check in the daemon (`aeced25dc7`) |
| a-4 | ISSUE | discard reports without a bound | rs | bounded per source (`aeced25dc7`) |
| a-5 | ISSUE | session-ready record after the session went down | rs, rr | written for a live session only (`aeced25dc7`) |
| b-2 | ISSUE | BGP-LS refusal keyed by source alone | ls_export | keyed by domain (`aeced25dc7`) |
| b-3 | ISSUE | a collector that closes after accept was not down | bmp | the loss is recorded (`aeced25dc7`) |
| b-4 | ISSUE | receiver-full never cleared | bmp | clears when a session is free (`aeced25dc7`) |
| b-5 | ISSUE | a refused commit leaves a not-listening row | bmp | not changed: the `.ci` expects the row |
| b-6 | ISSUE | the local probe reported a running Ze as an error | bmp | warning for an address in use (AC-25 amendment, `aeced25dc7`) |
| b-7 | ISSUE | a lock on the forward path in role | role | lock removed (`aeced25dc7`) |
| b-8 | ISSUE | fixes that point back to the report | several | replaced (`aeced25dc7`) |
| c-1 | ISSUE | a silent RPKI cache is never reported | rpki | one-minute limit on the first attempt (`rpki/doctor_runtime.go` `firstAttemptSettled`/`firstAttemptMax`, `rpki/rtr_session.go` `firstAttempt`/`markAttemptStarted`, `aeced25dc7`); independently reviewed and resolved in Round 3 |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| all nine `.ci` files of the Functional Tests table | yes | verified tracked at HEAD (`1f60e3cb8e`): `doctor-plugin-report-raise-external.ci`, `doctor-bgp-rib-runtime.ci`, `doctor-bgp-rs-runtime-external.ci`, `doctor-bmp-receiver-not-listening.ci`, `doctor-rpki-cache-down.ci`, `doctor-bgp-healthcheck-down.ci`, `watchdog-duplicate-route-starts.ci`, `doctor-bgp-all-runtime-external.ci`, `test/ui/doctor-bgp-plugins-config.ci` |
| all implementation and test Go files (`Spec-work: doctor-coverage-7-bgp-plugins` + `fa88365999`) | yes | 230 code files present at HEAD (plus 5 removed `filter_modify/*.go` replaced by `bgp/config/statement_checks.go`) |
| `website/changes/fragments/doctor-coverage-7-bgp-plugins.md` | yes | present and updated with `website/use-cases/flowspec-injection/index.md` under `checked` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-4 to AC-13 | `rib` and `adj_rib_in` checks | `internal/component/bgp/plugins/rib` PASS (47.007s, 2026-12-25); `adj_rib_in` PASS (`job-unit-pkg-07f4c1e9.log`) |
| AC-14 to AC-24, AC-46 to AC-50, AC-68 | `rs`, `rr`, `gr` checks | whole-package runs PASS (`job-unit-pkg-07f4c1e9.log`); `TestRouteServerRunFailureNamesBgpRs` mutation red confirmed 2026-12-25 |
| AC-25 to AC-33 | `bmp` checks (including `TestBMPSourceAutoBeforeConversion`) | `internal/component/bgp/plugins/bmp` whole-package PASS (17.499s, 2026-12-25) |
| AC-34 to AC-45, AC-51 to AC-57 | IRR, announce, commit, EPE, BGP-LS, statement, community, healthcheck, watchdog checks | `watchdog` whole-package PASS (0.399s, 2026-12-25); `doctor` whole-package PASS (1.738s, 2026-12-25); remaining packages PASS (`job-unit-pkg-0070826f.log`, `job-unit-pkg-16be42e7.log`) |
| AC-58 to AC-67 | `role`, `rpki`, `rpki_decorator` checks | `internal/component/bgp/plugins/rpki` whole-package PASS (39.277s, 2026-12-25, including silent-cache & first-attempt tests); `role` PASS (`job-unit-pkg-16be42e7.log`); AC-66 schema refusal PASS in `test/ui/doctor-bgp-plugins-config.ci` (29/29 steps) |
| AC-1 to AC-3, AC-73 to AC-84 | raises, codes, AC-75 panics, Info lines | `internal/component/plugin/all` (`TestBGPPluginRuntimeChecksAnswerBothTransports\|TestBGPPluginCodesRegistered`) PASS (2.994s, 2026-12-25) |
| AC-70 | every test goes red without its detection | all prior mutation reds plus all 5 remaining proofs confirmed RED via `-overlay` on 2026-12-25 (`TestRouteServerRunFailureNamesBgpRs`, `TestDoctorAdjRIBInRefusedRegistrationPanics`, `TestDoctorBMPRefusedRegistrationPanics`, `TestDoctorEPERunsInProcessOnly`, `TestDoctorLSExportRunsInProcessOnly`) |
| AC-71 | forked plugins answer the same rows | `test/plugin/doctor-bgp-all-runtime-external.ci` PASS live (3.7s, 13/13) + 5/5 consecutive repeats (avg 1.8s, 100.0%) proving all 12 forkable BGP runtime-doctor plugins over TLS; `bgp-ls-export` is `RunsInProcessOnly: true` and proven on framed-JSON in `TestBGPPluginRuntimeChecksAnswerBothTransports` |
| AC-72, AC-85 | doctor coverage | `./le arch doctor-coverage report` (2026-12-25): every Warn/Error site under `internal/component/bgp/plugins/` is covered except exclusively AC-79 moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show doctor`, bgp-rib internal | `test/plugin/doctor-bgp-rib-runtime.ci` | PASS (2.8s, 2026-12-25) |
| `show doctor`, bgp-rs forked | `test/plugin/doctor-bgp-rs-runtime-external.ci` | PASS (2.8s, 2026-12-25) |
| `show doctor`, all 12 forkable BGP runtime-doctor plugins | `test/plugin/doctor-bgp-all-runtime-external.ci` | PASS live (3.7s, 13/13) + 5/5 repeats (avg 1.8s, 2026-12-25) |
| `show doctor`, BMP receiver on a busy port | `test/plugin/doctor-bmp-receiver-not-listening.ci` | PASS (2026-12-25) |
| `ze doctor config <file>`, four bad files (IRR + role) | `test/ui/doctor-bgp-plugins-config.ci` | PASS (29/29 steps, 2.5s, 2026-12-25) |
| `show doctor`, RPKI cache refusing RTR | `test/plugin/doctor-rpki-cache-down.ci` | PASS (2026-12-25) |
| `show doctor`, failing probe | `test/plugin/doctor-bgp-healthcheck-down.ci` | PASS (2026-12-25) |
| a forked plugin's raise | `test/plugin/doctor-plugin-report-raise-external.ci` | PASS (2.3s, 2026-12-25) |
| `ze start` with bad watchdog route | `test/plugin/watchdog-duplicate-route-starts.ci` | PASS (2.3s, 2026-12-25) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestBGPPluginRuntimeChecksAnswerBothTransports` (13 plugins, both transports) and `test/plugin/doctor-bgp-all-runtime-external.ci` (all 12 forkable plugins live + 5/5 repeats) |
| A-2 | confirmed and resolved | the four process-local `report.RaiseError` sites moved to `issuequeue` / `RaiseIssue` |
| A-3 | broken for AC-34 and AC-66, confirmed for AC-57 | AC-34 and AC-66 refused by YANG schema (Mistake Log); AC-57 refused at verify (`TestWatchdogRouteRefusedAtVerify`) |
| A-4 | broken and resolved | four invalid fix commands corrected with unit tests (`aeced25dc7`, Mistake Log) |
| A-5 | confirmed | `fa74dc4c00` removed `route-action redistribute` warning |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/doctor-and-health-checks.md` (`bgp-gr-runtime`, BMP receiver severities, RPKI one-minute limit, watchdog start peer-holds) | `gr/doctor_runtime.go`, `bmp/doctor_receiver.go` (`receiverNotListening`), `rpki/doctor_runtime.go` (`firstAttemptMax`), `watchdog/config.go` (`watchdogPeerHolds`) | read against producers 2026-12-24 and 2026-12-25 |
| `docs/architecture/config/syntax.md` (2026-12-25 Design decisions row) | `internal/component/bgp/configjson/peer_hold.go` (`RegisterPeerHolds`), `watchdog/config.go` (`parseStartConfig`, `watchdogPeerHolds`) | read against producers 2026-12-25 |
| `features/system-readiness.md` (`Doc review`) | renewed to 2026-12-25 for `docs/guide/health-checks.md` and `docs/guide/production-diagnostics.md` | verified 2026-12-25 |
| `website/changes/fragments/doctor-coverage-7-bgp-plugins.md` (`checked` pages) | read `docs/guide/production-diagnostics.md`, `website/use-cases/flowspec-injection/index.md`, `website/use-cases/transit-edge-rpki/index.md`, `website/use-cases/route-server/index.md` against changed files | verified 2026-12-25 |
| security: source of a raise, bounded records, no secrets in messages | `ze-plugin-engine.yang` (`report-issue` authenticates plugin name, bounds fields, 60/min limit); bounded maps/queues verified in review; no secrets (TCP-MD5/RTR credentials) in doctor messages | verified 2026-12-25 |
| comparison pages (`website/compare/bgp.md`, `website/compare/nos.md`, `docs/comparison.md`) | grep for `doctor` across comparison pages | verified 2026-12-25: no text on BGP plugin doctor checks |
