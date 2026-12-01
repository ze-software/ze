# Spec: doctor-coverage-6-bgp-engine

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | protocol |
| Priority | P2 |
| Subsystem | daemon |
| Release reason | `ai/META-DECISIONS.md`, "Goal and scope": `ze doctor` reports every problem an operator can hit, each with its cause and the command that fixes it; O-3 of `spec-doctor-coverage-1-audit-and-gate` makes every area child release work |
| RFC gaps | - |
| Depends | `spec-doctor-coverage-1-audit-and-gate` (the `runtime` phase, `Diagnostic.Fix`, the `recent-events` check and the gate, landed in ce58dddf53 and fc96556110); `spec-doctor-coverage-12-plugin-infra`, closed in e5251fb9bf: the cross-cutting codes `doctor-internal-defect`, `doctor-plugin-stopped`, `doctor-plugin-request-refused` (`internal/core/diagnostic/codes_plugin_infra.go`) and `doctor-plugin-stop-cleanup-late` (`internal/component/plugin/process/doctor_codes.go`), the event-code registration (`diagnostic.RegisterEventCode`) that `recent-events` declares, and the raise's own fix (`report.Issue.Fix`, `RaiseWarningFix`, `RaiseErrorFix`, drawn by `recentEventsDiagnostic`) all exist, so nothing here waits on it. The dependency on `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` moved there with C50, A-2 and AC-52 (its section "Moved from the release specs"), by the ruling in `ai/META-DECISIONS.md`, "Goal and scope" |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent: `plan/release/validation/spec-doctor-coverage-0-umbrella.md`. Source: the BGP engine section of the audit (`plan/audits/doctor-problem-inventory.md`, area A5, scope `internal/component/bgp` minus `internal/component/bgp/plugins/**`).

## Task

Thomas: "Not only the one you have, but all problems. So we will have to audit
the code for all the things we need to be added to it."

The audit placed all 316 problem sites of the BGP engine (315 log or raise
sites, one health row) in 48 problem classes and seven groups of lines that
are not problem classes. 43 classes are gaps, 3 are partly covered (C17, C24,
C47) and 2 are covered (C18, C20a). This spec closes every gap:

| # | Work |
|---|------|
| 1 | `ze doctor` (local) and `show doctor` (every daemon surface) report every BGP engine problem class with its cause in plain words and the exact command that fixes it on its own line |
| 2 | Every Warn and Error line, and every report-bus raise, in the BGP engine names a doctor code that a registered check declares (O-2), so `./le arch doctor-coverage report` counts the area covered |
| 3 | The eleven report-bus codes the reactor raises today become doctor codes, and the `bgp` health row that filters on three of them reads the same declaration |
| 4 | When a successful commit repairs a BGP neighbour or changes the effective settings that require a new session, retry every affected neighbour. Keep established neighbours connected for changes they can apply live. |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - outside parties, plugin process boundary, registration
  → Constraint: a check registers from `init()` in the package that owns the dependency it probes; no edit to a central list
  → Constraint: every operator command runs through the daemon on every surface; `show doctor` is that surface for runtime state
- [ ] `ai/doors/bgp-engine.md` - the engine holds no policy and compiles out with `ze_bgp`
  → Constraint: every new check lives under `internal/component/bgp` (gated by `ze_bgp`)
  → Constraint: the reactor never names a plugin package; a check that needs plugin state reads what the plugin registered
  → Constraint: an untagged package test does not link BGP; every test here runs with `-tags ze_bgp`
- [ ] `ai/doors/config-yang.md`, `docs/architecture/storage-backends.md`, `docs/architecture/api/commands.md` - store ownership, durable publication and lifecycle admission
  → Constraint: the storage owner holds the lifetime lock and the directory descriptor. BGP owns restart semantics and reaches the storage owner without making config or plugin infrastructure import BGP.
- [ ] `ai/doors/core.md` - `internal/core` is the leaf tier
  → Constraint: `internal/core/report` and `internal/core/diagnostic` import no component; since f4a0df7781 `internal/core/diagnostic/codes.go` holds only `config-*` codes, the core TLS codes and cross-cutting codes (its header), so a BGP engine code is spelled in its owning package's `doctor_codes.go` and registered there through `diagnostic.Register`, as the reactor's codes already are
- [ ] `ai/doors/plugin-infra.md`, `ai/doors/bgp-plugins.md`, `ai/doors/commands-cli.md`, `ai/doors/le-tooling.md` - the census readers outside the engine
  → Constraint: no `rpc` field, Stage 1 declaration or SDK callback changes; the bus code is a `show warnings` answer value, not plugin wire
  → Constraint: a `.ci` expected output changed to follow a behavior change is converted in the same commit, never weakened
- [ ] `docs/architecture/doctor-and-health-checks.md` - phases, owners, the `runtime` phase, the fix line
  → Decision ("The runtime phase: checks only the daemon runs"): a `runtime` check is handed `Platform` and the configuration doctor read, the saved tree the `post-config` phase of the same answer judged (nil when that phase did not run); it uses that tree only to agree with a config-phase check over the same file, so the two do not both report one fact, and reads its owner's live state where it lives (`DoctorCheckContext.Tree`). R-6 uses this
  → Constraint: a transient code counts as covered once its owner registers it with `diagnostic.RegisterEventCode`; `recent-events` then declares and reports it ("Event codes")
  → Constraint: `recent-events` drops an active warning whose code another runtime check declares (`ownedCodes`, `warningsNoCheckOwns`), and keeps every error event, so a runtime check declares a bus warning code only when it reports the state that warning mirrors (R-1)
- [ ] `spec-doctor-coverage-1-audit-and-gate` - Task, O-1 to O-3, AC-6, AC-9, Data Flow amendments
  → Decision: O-2, no transient marker; a transient class is a recent-event row from the report bus
  → Constraint: a health row takes no code and is never refused by the gate; the audit maps it to a check by hand (Data Flow 4b)
- [ ] `plan/release/validation/spec-doctor-coverage-2-home-cpe-batch.md` - sibling child
  → Constraint: it owns no BGP engine row (it names BGP only as one IPsec own-traffic flow); nothing here respecs it
- [ ] `spec-dropped-error-1-bgp-engine` - raises 57 Debug-dropped BGP engine errors to Warn
  → Constraint: every line it raises to Warn becomes a problem site the gate judges, and `./le commit create` refuses an added Warn site whose `code` no check declares. That spec names no code of its own: its Depends row cites this spec's Data Flow map, so the code of each such line is the class code this spec assigns, carried by whichever spec lands second (R-3)
- [ ] `ai/rules/user-facing-errors.md`
  → Constraint: problem first, why, then the fixing command on a line of its own; JSON carries no color

**Key insights:**
- The reactor raises its report-bus codes from string constants (`reportSourceBGP` plus `reportCode*` in `internal/component/bgp/reactor/session_prefix.go` and `internal/component/bgp/reactor/session_health.go`), and the `bgp` health row in `internal/component/bgp/plugin/register.go` repeats three of them as literals, because that package imports neither `bgp/config` nor `bgp/reactor`
- `recent-events` already renders every recent error event and every active warning no other runtime check declares, with the fix the raise carried (`Issue.Fix`, set by `RaiseWarningFix`/`RaiseErrorFix`) or else `show errors`/`show warnings`; a bus code becomes a described row once `ze show diagnostic` knows it, and the gate counts it once its owner registers it with `diagnostic.RegisterEventCode`
- The reactor already owns doctor codes: `reactor/doctor_codes.go` spells `doctor-bgp-bfd-unavailable`, `-default-originate-not-sent`, `-route-not-sent`, `-cache-pressure`, `-malformed-from-peer`, `-rfc8212-no-policy` and `-capture-directory` (and three more), `register_diagnostic.go` and its siblings register the bus-raised ones as event codes, and `bgp-source-receipt-issuer` (`source_session_diagnostic.go`) is a reactor `runtime` check registered through `diagnostic.RegisterDoctorCheck`
- Several classes keep no state today (C23, C26, C31, C33, C40, C43): the log line is the only trace, so a counter comes before the check. C49's event write failure has no state either, and is answered by raising the existing `doctor-bgp-plugin-events-undelivered` event, not by a counter

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/session_health.go` - `sessionHealth` raises `session-stuck` after five minutes outside Established, `session-flap` on three drops in five minutes, `eor-timeout` past the GR restart time; `reportCodeOpQueueFull` is declared here
- [ ] `internal/component/bgp/reactor/session_prefix.go` - `reportSourceBGP` ("bgp") and the codes `prefix-threshold`, `prefix-stale`, `prefix-hold`, `notification-sent`, `notification-received`, `session-dropped`, `route-count-anomaly`; `raise*`/`clear*` helpers; `familyKeyString`; `installedPrefixFamilies` and `prefixLimits` Warn on an unrecognized family
- [ ] `internal/component/bgp/reactor/config.go` - `parseFamiliesFromTree` refuses an unknown family with an error before `parsePrefixLimitFromFamily` runs; the peer loop skips a peer on `ErrIncompleteConfig` with a Warn
- [ ] `internal/component/bgp/config/resolve.go` - `requiredFieldGaps`, `CheckRequiredFields` (Warn, never refuses startup), `refuseIncompletePeers` (refuses a reload)
- [ ] `internal/component/bgp/reactor/reactor.go` - `Reactor.peerStartRefusal`, `StartPeers`, `refusePeerStart`, `logPeerHeldByRefusalLocked`, `validatePeerFamilies`, `Reactor.neighborWatch`
- [ ] `internal/component/bgp/plugin/register.go` - `init` registers the `bgp` health row with `report.HealthProbeDegraded` over three literal codes; its package header says it imports neither `bgp/config` nor `bgp/reactor`; the start path logs `bgp: start peers failed` and keeps the daemon running
- [ ] `internal/core/report/health_probe.go` - `HealthProbeDegraded` degrades the row while any active warning carries one of the given codes
- [ ] `internal/core/report/report.go` - `Issue` carries `Fix`, the command that fixes the subject; `RaiseWarningFix`, `RaiseErrorFix` and `RaiseErrorFixOnce` set it; `RaiseWarning`/`RaiseError` leave it empty
- [ ] `internal/component/doctor/checks_recent_events.go` - `checkRecentEvents` (runtime) rows per (kind, source, code, subject); `recentEventsDiagnostic` carries the bus code only when `diagnostic.Lookup` finds it, and the fix the newest raise carried, or `show errors`/`show warnings` when it carried none; `ownedCodes`/`warningsNoCheckOwns` drop an active warning whose code another runtime check declares, error events always stay
- [ ] `internal/core/diagnostic/doctor_registry.go` - `DoctorCheckContext`: a runtime check is handed `Platform` and `Tree`, the saved tree the post-config phase of the same answer judged (nil when it did not run), read only to agree with a config-phase check
- [ ] `internal/core/diagnostic/event_codes.go` - `RegisterEventCode`: a bus-raised code its owner registers is declared by `recent-events` and counted covered by the gate
- [ ] `internal/component/bgp/config/doctor_checks.go` - `bgpDoctorChecks`: `bgp-policy-absence`, `bgp-peer-config`, `bgp-md5`, `bgp-capture-directory` (post-config); `doctorTree`; `bgp-policy-absence` declares `doctor-bgp-learned-export-no-policy` and `reactor.CodeDoctorBGPRFC8212NoPolicy`, `bgp-capture-directory` declares `reactor.CodeDoctorBGPCaptureDirectory`
- [ ] `internal/component/bgp/config/policy_absence_doctor.go` - `doctorCheckBGPPolicyAbsences` clones the saved tree and answers one warning per absence from `policyAbsencesFromTree`, code, message and fix from the absence
- [ ] `internal/component/bgp/config/register.go` - registers `bgp-bfd-strict-engine`, `bgp-filter-references`, `bgp-neighbor-table`, then `bgpDoctorChecks`; `policyAbsencesFromTree` (worded by `reactor.PolicyAbsences`) behind `infra.SetBGPPolicyValidator` for `ze config validate`, and read by `bgp-policy-absence`; a dynamic group with no remote AS is not judged; `prepareGRMarker` returns a write failure to lifecycle admission and reports it through doctor
- [ ] `internal/component/bgp/reactor/rfc8212_warning.go` - `RFC8212Absences`, `warnRFC8212AbsentPolicy` (Warn at Established under `CodeDoctorBGPRFC8212NoPolicy`, with a `fix` attribute), `rfc8212Fix`
- [ ] `internal/component/bgp/reactor/doctor_codes.go` - the reactor's own doctor codes and their `diagnostic.Register` metadata: `doctor-bgp-peer-not-reading`, `-write-path-held`, `-as-zero-outbound`, `-bfd-unavailable`, `-default-originate-not-sent`, `-route-not-sent`, `-cache-pressure`, `-malformed-from-peer`, and the exported `CodeDoctorBGPRFC8212NoPolicy` and `CodeDoctorBGPCaptureDirectory`
- [ ] `internal/component/bgp/reactor/register_diagnostic.go` - registers the bus-raised reactor codes with `diagnostic.RegisterEventCode` (`-bfd-unavailable`, `-default-originate-not-sent`, `-route-not-sent`, `-cache-pressure`, `-malformed-from-peer` among them); their producers log under the code and raise with `RaiseErrorFixOnce`
- [ ] `internal/component/bgp/reactor/session_problem_diagnostic.go` - spells and registers, each as an event code, `doctor-bgp-open-connection-refused` (fix `ze show bgp peer list`) and `doctor-bgp-bfd-wait-hold-expired` (fix `ze show bfd sessions`); `reportOpenConnectionRefusal` raises the first with `RaiseErrorFix` from `internal/component/bgp/reactor/session_open_as.go` (peer AS mismatch, detail `advertised-as`, `configured-as`, `local-as`, `migration-as`, the corrective action in the message) and `internal/component/bgp/reactor/session_open_validation.go` (unacceptable BGP Identifier); `reportBFDWaitHoldExpiry` raises the second from `internal/component/bgp/reactor/session_hold_expiry.go` for both strict-mode waits (waiting for BFD, observing the hold-down interval)
- [ ] `internal/component/bgp/redistribute/consumer_diagnostic.go` and `internal/component/bgp/redistribute/register.go` - `doctor-bgp-redistribution`, registered with `diagnostic.Register` and `diagnostic.RegisterEventCode`; `BGPConsumer.reportFailure` logs at Warn under it and raises an error issue through the plugin's own SDK connection (`RaiseIssue`, fix `ze show bgp peers`) at the seven announce and withdraw failure sites of `internal/component/bgp/redistribute/consumer.go`; the no-peer outcome there logs at Warn with no code and raises nothing
- [ ] `internal/component/bgp/server/register_doctor_codes.go` - `CodeDoctorBGPPluginEventsUndelivered` (`doctor-bgp-plugin-events-undelivered`) and `PluginEventsUndeliveredFix` (`ze show plugin list`), registered with `diagnostic.Register` and `diagnostic.RegisterEventCode`; raised with `RaiseErrorFixOnce` by `reportEOREmitFailure` in `internal/component/bgp/server/events.go` and at five reactor sites (`internal/component/bgp/reactor/reactor.go` twice, `internal/component/bgp/reactor/reactor_iface.go`, `internal/component/bgp/reactor/operation.go`, `internal/component/bgp/reactor/register_locator_origin.go`); the per-process `OnMessageReceived write failed` Error of `internal/component/bgp/server/events.go` carries no code and raises nothing
- [ ] `internal/component/bgp/reactor/source_session_diagnostic.go` - `bgp-source-receipt-issuer`, a `runtime` check the reactor registers from its own `init()` through `diagnostic.RegisterDoctorCheck`, reading the daemon's live identity store (`sourceReceiptDiagnostics`)
- [ ] `internal/component/bgp/reactor/register_transport_scope.go` - `bgp-transport-scopes` (post-config), reading the host interface names and indices under `doctor-bgp-transport-scope-unknown`
- [ ] `internal/component/bgp/reactor/capture_pending.go` - `reportCaptureStartFailure` logs and raises a capture that cannot open its file under `CodeDoctorBGPCaptureDirectory`
- [ ] `internal/component/bgp/reactor/peer_forward_facts.go` - `rsRelaySendProcessName` (the process granted to send `bgp:update` to the peer on the route-server fast path, or empty) and `rsRelayReceiveGranted`; both take a live `*Peer` and walk its reactor's compiled delivery graph (`p.reactor.DeliveryGraph()`, `SendersForPeer`, `ReceiversForPeer`), keeping a process whose plugin declares `registry.RelaysOnRSFastPath` and whose claim scope matches
- [ ] `internal/component/bgp/reactor/reactor_dynamic.go` - the accept path logs a `createDynamicPeer` failure at Debug and drops the connection
- [ ] `internal/component/bgp/reactor/peer.go` - `Peer.raiseOpQueueFull` and the Warn lines of the drop paths
- [ ] `internal/component/bgp/reactor/gtsm.go` - `publishGTSMKernelState` Warns when `setGTSMPeers` fails
- [ ] `internal/component/gtsm/doctor.go` - `gtsm-kernel-state` (post-config) reads the installed kernel state when the daemon published a set, and route resolvability otherwise; code `doctor-gtsm-kernel-state`
- [ ] `internal/component/bgp/reactor/reactor_address_watch.go` - `addressWatchWorker` keeps its status in a local variable; `addressWatchFix`; `addressSync.apply` logs a read failure at Error
- [ ] `internal/component/bgp/server/validate.go` - `askOpenValidators` Warns when a `validate-open` plugin has no connection or its RPC failed, and leaves it pending
- [ ] `internal/component/bgp/server/events.go` - the UPDATE envelope refusal (Warn) and the event write failure (Error) per process
- [ ] `internal/component/bgp/redistribute/consumer.go` - `BGPConsumer.InjectRoute` Warns on `update-route` failure and on a route that reached no peer
- [ ] `internal/component/bgp/policychain/chain.go` - `Chain.judgeMember` logs a recovered filter panic at Error and fails the member under its `on-error`
- [ ] `internal/component/bgp/rib/commit.go` - `CommitService.buildMPReachNLRI` Warns on a next hop with no wire form or an unusable one
- [ ] `internal/component/doctor/checks_listener.go` - `extractBGPListeners` feeds the pre-start bind probe under `doctor-bgp-listen`
- [ ] `internal/core/diagnostic/codes.go` - "Only config-* codes, core TLS helper codes emitted by this package, and cross-cutting doctor-* codes shared across unrelated packages belong here"; `CodeDoctorBGPListen` and `CodeDoctorBGPLearnedExportNoPolicy` remain
- [ ] `internal/le/arch/doctorcoverage/sites.go` - the gate reads a site's doctor code from its `code` log attribute (`codeKey`)
- [ ] `internal/core/opererr/opererr.go` - a log line carries `why`, `fix` and a caller-supplied `code`

**Behavior to preserve:**
- every existing check, its name, phase and code (`doctor-config-bgp-peer`, `doctor-bgp-md5`, `doctor-bgp-capture-directory`, `doctor-bgp-bfd-strict-without-engine`, `doctor-bgp-neighbor-table`, `doctor-config-reference`, `doctor-bgp-listen`, `doctor-gtsm-kernel-state`; `bgp-policy-absence` with `doctor-bgp-learned-export-no-policy` and `doctor-bgp-rfc8212-no-policy`; `bgp-transport-scopes` with `doctor-bgp-transport-scope-unknown`; the runtime `bgp-source-receipt-issuer` with `doctor-bgp-source-receipt-admission`)
- every existing reactor doctor code and event-code registration, and the raises that already carry their fix
- the four existing codes this spec reuses for its classes, with their spelling, owner, event-code registration, raise sites and fix: `doctor-bgp-open-connection-refused` and `doctor-bgp-bfd-wait-hold-expired` (`reactor/session_problem_diagnostic.go`, C5 and C20b's strict hold expiry), `doctor-bgp-redistribution` (`redistribute/consumer_diagnostic.go`, C32, raised through the plugin's SDK connection), `doctor-bgp-plugin-events-undelivered` (`server/register_doctor_codes.go`, C49, its six raise sites); each stays an error event in `recent-events`, never a standing runtime row, because each records one incident and a later success does not erase it
- the startup tolerance for an incomplete peer (`CheckRequiredFields` never refuses a start) and the reload refusal (`refuseIncompletePeers`)
- the RFC 8212 verdict and its wording, from `RFC8212Absences`
- the `bgp` health row: degraded while a session is stuck, flapping or past its EOR time

**Behavior to change:**
- the eleven report-bus codes are renamed to doctor codes, so `show warnings`, `show errors`, the login banner and the health row show the new spelling
- the eleven raises move from `RaiseWarning`/`RaiseError` to `RaiseWarningFix`/`RaiseErrorFix`, so each carries the command that fixes it and the existing `recent-events` rendering draws it
- the `bgp` health row is registered by the reactor, which owns the three codes it reads, and leaves `bgp/plugin`, which cannot import the reactor
- new local (post-config) and runtime checks for the gap classes
- every Warn and Error line of the engine carries a `code` attribute naming its class's doctor code; a `code` attribute that holds a NOTIFICATION or attribute code today is renamed
- the dynamic peer build failure is logged at Error and counted, and the incomplete peer line is logged at Error
- the redistributed route that reached no peer logs and raises through `BGPConsumer.reportFailure` under the existing `doctor-bgp-redistribution` (C32), as the seven failure sites already do
- the per-process event write failure of `internal/component/bgp/server/events.go` logs under the existing `doctor-bgp-plugin-events-undelivered` and raises it with `RaiseErrorFixOnce` and `PluginEventsUndeliveredFix`, as its six existing raise sites do (C49)

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| BGP config-phase checks | `internal/component/bgp/config/doctor_checks.go` `bgpDoctorChecks`; `bfd_strict_doctor.go`, `filter_reference_doctor.go`, `neighbor_table_doctor.go`; `internal/component/bgp/reactor/register_transport_scope.go` | Eight checks over the config tree, the platform, the host and the filesystem, all through `diagnostic.RegisterDoctorCheck`, so each runs on the local route and, through `doctor.Answer`, on the daemon route: `bgp-policy-absence`, `bgp-peer-config`, `bgp-md5`, `bgp-capture-directory`, `bgp-bfd-strict-engine`, `bgp-neighbor-table` and the reactor's `bgp-transport-scopes` at `post-config`, `bgp-filter-references` at `parsed-config` | extends: the new local checks (C8, C13, C14 config half, C21, C25 config half, C27) join `bgpDoctorChecks`; C22's local half is `bgp-policy-absence` as it stands; the covered rows C18 and C20a keep their checks; `bgp-transport-scopes` is unchanged |
| Policy-absence check | `internal/component/bgp/config/policy_absence_doctor.go` `doctorCheckBGPPolicyAbsences`, over `policyAbsencesFromTree` and `reactor.PolicyAbsences` | Post-config `bgp-policy-absence`: one warning per absence of the saved tree, under `doctor-bgp-rfc8212-no-policy` for an EBGP direction and `doctor-bgp-learned-export-no-policy` for an internal recipient, message and fix from the one absence value `ze config validate` and the Established Warn also read | extends: C22's local half (AC-23) is this check; no second check is written. `bgp-runtime` adds only the dynamic member the OPEN decided EBGP, which the saved tree cannot judge |
| Doctor check registry and phases | `internal/core/diagnostic/doctor_registry.go` `RegisterDoctorCheck`, `DoctorCheck`, `DoctorCheckContext` | Registered checks with codes, by phase; `runtime` runs only through `doctor.RunRuntimeChecks` on the daemon route, handed `Platform` and the tree the post-config phase judged | extends: the reactor registers one more `runtime` check, `bgp-runtime`, from its own `init()`, as it already registers `bgp-source-receipt-issuer`. Not as a `registry.DoctorCheckDef` on the `bgp` plugin's registration, which `validateDoctorCheckDef` refuses in the `runtime` phase (commit 149497ce12), and not as a Stage 1 declaration: the reactor is never forked (`runBGPEngine` attaches it to the coordinator in process, `coord.AttachReactor`) |
| Reactor runtime check | `internal/component/bgp/reactor/source_session_diagnostic.go`, `bgp-source-receipt-issuer` | A `runtime` check the reactor registers from `init()` through `diagnostic.RegisterDoctorCheck`, `Component: reportSourceBGP`, whose `Check` reads a package-level store the running daemon fills (`sourceReceipts`) | extends: `bgp-runtime` is registered the same way and reads the snapshot the running reactor publishes the same way; the existing check proves the daemon-process read is live (A-1). The two stay separate checks: the issuer's clock outlives a reactor restart, the snapshot does not |
| Doctor code ownership | `internal/component/bgp/reactor/doctor_codes.go` `doctorDiagnosticCodes`; `register_diagnostic.go` and its siblings; `internal/core/diagnostic/codes.go` header | Since f4a0df7781 a feature's codes are spelled in its owning package and registered there through `diagnostic.Register`; `codes.go` keeps only `config-*`, core TLS and cross-cutting codes. The reactor already spells ten codes, seven of them this spec's classes (C20b, C22, C25, C31, C38, C40, C47), and registers its bus-raised codes with `diagnostic.RegisterEventCode` | extends: every new reactor code and the eleven renamed bus codes are spelled in the reactor's `doctor_codes.go`, the bus-raised ones registered as event codes beside the existing ones; a code only a `bgp/config` check emits is spelled in `bgp/config` beside its check, as `doctor-bgp-md5` is; a code both packages need is the reactor's, exported, as `CodeDoctorBGPRFC8212NoPolicy` is |
| Connection history events | `internal/component/bgp/reactor/session_problem_diagnostic.go` `codeOpenConnectionRefused`, `reportOpenConnectionRefusal`, `codeBFDWaitHoldExpired`, `reportBFDWaitHoldExpiry` | `doctor-bgp-open-connection-refused` (peer AS mismatch or unacceptable BGP Identifier) and `doctor-bgp-bfd-wait-hold-expired` (hold timer expired in a strict-mode BFD wait), each registered as an event code and raised with `RaiseErrorFix` and its fix; each records one connection, never the state of another session selected for the same address | extends: C5 (AC-11) and C20b's strict hold expiry (AC-30) are these codes as they stand, answered by `recent-events`; no `doctor-bgp-open-refused` is written and `doctor-bgp-bfd-unavailable` does not carry the hold expiry |
| Redistribution failure event | `internal/component/bgp/redistribute/consumer_diagnostic.go` `codeBGPRedistributionFailure`, `BGPConsumer.reportFailure`; `redistribute/register.go` | `doctor-bgp-redistribution`, registered as an event code; an announce or withdraw failure logs at Warn and raises an error issue through the plugin's SDK connection with fix `ze show bgp peers` | extends: C32 (AC-37) is this code; the no-peer outcome joins the seven failure sites through `reportFailure`. No `doctor-bgp-redistribute-unsent` and no `bgp-runtime` row: the consumer reaches the engine through its SDK connection, so a reactor check could not read its state when it runs external |
| Plugin event delivery failure | `internal/component/bgp/server/register_doctor_codes.go` `CodeDoctorBGPPluginEventsUndelivered`, `PluginEventsUndeliveredFix`; `reportEOREmitFailure` and five reactor raise sites | `doctor-bgp-plugin-events-undelivered`, registered as an event code, raised with `RaiseErrorFixOnce` and fix `ze show plugin list` when an EventBus notification cannot be emitted | extends: C49 (AC-51) is this code; the per-process event write failure of `server/events.go` raises it beside the six existing sites, so `recent-events` answers it. No new code and no counter |
| Report bus and the raise's fix | `internal/core/report/report.go` `Issue.Fix`, `RaiseWarningFix`, `RaiseErrorFix`, `RaiseErrorFixOnce`, `Warnings`, `Errors` | Active warnings and a bounded ring of error events, keyed (source, code, subject); a raise through a `*Fix` form carries the command that fixes its subject | extends: the eleven reactor raises move to `RaiseWarningFix`/`RaiseErrorFix` under their renamed codes; new transient classes (C36, C40, C46 marker failures) raise here with their fix. No new field or form |
| Recent-events check | `internal/component/doctor/checks_recent_events.go` `checkRecentEvents`, `recentEventsDiagnostic`, `ownedCodes` | One runtime row per bus key, its fix the raise's own when it carried one, else `show errors`/`show warnings`; an active warning whose code another runtime check declares is left to that check, error events always stay | uses, unchanged: the bus-held classes are its rows. `bgp-runtime` therefore declares no bus warning code except one whose state it reports itself (R-1) |
| Health probe over bus codes | `internal/core/report/health_probe.go` `HealthProbeDegraded`; `internal/component/bgp/plugin/register.go` `init` | `bgp` row degraded on three literal codes, registered by `bgp/plugin`, which imports neither `bgp/config` nor `bgp/reactor` | extends: the reactor, which owns the three codes, registers the `bgp` row from its own `init()` over its constants, and the registration leaves `bgp/plugin` (journal row `helper-bypassed-by-an-open-coded-copy`, 2026-11-10) |
| Doctor context tree | `docs/architecture/doctor-and-health-checks.md`, "The runtime phase: checks only the daemon runs"; `DoctorCheckContext.Tree` | A runtime check is handed the saved tree the post-config phase of the same answer judged, to agree with a config-phase check over the same file so one fact is reported once | extends: `bgp-runtime` reads it to omit a subject a config-phase half reported from that tree (R-6) |
| Doctor-coverage gate | `internal/le/arch/doctorcoverage`, `./le arch doctor-coverage report` and `check` | Lists uncovered sites; refuses added ones | does not apply as a change: it is the measure; this spec moves the BGP engine's covered count |
| `opererr` log attributes | `internal/core/opererr` `LogAttrs` | `why`, `fix`, and a caller's `code` | extends: a line with a fix logs it through the same `fix` key; the `code` key holds the doctor code only |
| RFC 8212 absence walk | `reactor.RFC8212Absences`, `reactor.PolicyAbsences`, `bgp/config` `policyAbsencesFromTree` | Read by `ze config validate`, `bgp-policy-absence` and the Established Warn | extends: `bgp-runtime`'s C22 row for a dynamic member calls `RFC8212Absences` on the member's settings, so doctor, validate and the log word the problem once |
| Route-server grant predicates | `internal/component/bgp/reactor/peer_forward_facts.go` `rsRelaySendProcessName`, `rsRelayReceiveGranted`; `reportRSRelayGrants` | Over a live peer's compiled delivery graph, the process granted to send `bgp:update` to the peer and whether the peer's received UPDATEs reach a fast-path relay | extends: the graph walk is split from the `*Peer` so the C27 local check runs the same walk over the graph config validation compiles (AC-25, A-7); no second predicate |
| Capture start failure | `internal/component/bgp/reactor/capture_pending.go` `reportCaptureStartFailure` | A capture that cannot open its file at start logs and raises under `doctor-bgp-capture-directory` with fix `ze doctor` | extends: kept; C47's new code covers a capture that stopped after it ran |
| Required-field walk | `bgp/config` `requiredFieldGaps` | Read by `CheckRequiredFields` (log) and `refuseIncompletePeers` | extends: the C13 check calls it |
| Peer start refusal record | `Reactor.peerStartRefusal`, `StartPeers` | Records an unopened startup barrier and its cause | The runtime check lists the held peers and their current repair. The reactor clears the record when startup opens. |
| Effective peer settings | `peerSettingsSwapPlan`, `preparePeerStartCandidate`, `BindConfigTransaction` | The reactor compares the resolved settings of each peer, including inherited transport settings and negotiated capabilities | Use the same restart decision when a previously refused peer becomes eligible. A fileless transaction borrows its complete candidate until its callbacks settle. |
| Configuration publication | Plugin server native configuration preparation, `TxCoordinator.rollbackOutcome` | Reports the outer transaction's decision after apply or compensation | Release held peers on accepted configuration. Preserve the hold across an unsuccessful restoration until the running configuration has been reconciled. |
| Graceful-restart marker | `bgp/grmarker`, `infra.ReserveGRMarker`, `infra.PrepareGRMarker` and the live owner's marker operations in `internal/component/config/storage/restart_marker.go` | The owner reserves, prepares and consumes local restart permission. At startup it delivers an unexpired grant to BGP after durably publishing cold. | C46 reports reservation, preparation and consumption failures. Absent or expired permission starts cold. |
| Restart and reboot admission | `handleDaemonRestart`, `handleDaemonReboot`, `Server.acceptStop` and `CaptureRestoreRestart` in the plugin server | Direct restart and reboot prepare the marker before returning success. Full-store restore captures the restart action before staging and prepares it for the verified snapshot before acceptance. | Preparation errors reach the operator. An accepted response releases teardown through transport completion. Capturing the restore action leaves the marker untouched. |
| Full-store restore staging | `RecoveryAdmission.StageWriter` in `internal/component/config/storage/daemon_recovery.go`, `acceptFullRestore` in `config/storage/cli` | Under the admission lock, staging builds and verifies an immutable snapshot and prepares its restart marker before assigning the accepted state. | Preparation failure disposes of the unaccepted snapshot and leaves the running store serving. |
| Store ownership and replacement | `storage.openLive`, `openLockNode`, `secureNode`, `applyRecoveryStore`, `importOwnedSource`, `verifyRecoverySource` | The writable daemon owns the stable lock beside its database directory. An import can replace the entire database after the previous owner closes. Ordinary key writes replace a complete checksummed frame; readers can read them without taking the writer lock. | Have the storage owner reserve a private record beside the database. A store-lifetime action can then survive replacement without changing the artifact bytes, its digest, or the registered key interface. |
| Neighbor watch state | `Reactor.neighborWatch` (`neighborWatchState`) | Published state of the neighbor watch | extends: the runtime check reads it (C17); the address watch publishes the same shape (C16) |
| GTSM kernel-state check | `internal/component/gtsm/doctor.go` `kernelStateDoctorCheck` | Daemon route reads the installed GTSM state | extends: C19 is covered by it; the reactor's Warn line names `doctor-gtsm-kernel-state` |
| BGP listen probe | `internal/component/doctor/checks_listener.go` `extractBGPListeners`, `doctor-bgp-listen` | Pre-start bind probe from the config | extends: the runtime check compares the reactor's listener set with the addresses the config requires (C15) |
| Reactor metrics | `internal/component/bgp/reactor/reactor_metrics.go` (`asSetWithdrawn` and the prefix metrics) | Per-peer Prometheus counters | extends: C42 reads the count the reactor keeps beside its metric; the new per-peer refusal record (P5) is incremented at the same sites, never instead of a metric |
| Prefix-limit staleness | `internal/component/bgp/reactor/session_prefix.go` `isPrefixDataStale` | Decides the stale verdict at peer add and reload | extends: the C8 local check calls it |
| Dropped-error spec | `spec-dropped-error-1-bgp-engine` | Raises 57 Debug-dropped errors to Warn | does not apply as a change here: each line it raises names the class code this spec assigns; Risks R-3 |

## Design documents

The table below records each decision against the architecture pages it affects. The runtime check reads the saved tree and live reactor, and a successful configuration publication can release a held peer.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | the `// Design:` page of the BGP plugin, reactor, server, redistribute and policychain files | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | no AC touches the data-plane verdict |
| `docs/architecture/core-design.md` | Design decisions | as above | "by one verdict that is the same at each" | agrees | no AC adds or changes a refusal of a data-plane mismatch |
| `docs/architecture/core-design.md` | Design decisions | as above | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | no AC touches the firewall or its annotations |
| `docs/architecture/core-design.md` | Design decisions | as above | "Every data-plane selector names the plane it programs" | agrees | no AC touches a data-plane selector |
| `docs/architecture/core-design.md` | Design decisions | as above | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | the policy chain and the commit service gain only a code on their lines (C23, C31); no next-hop rewrite changes |
| `docs/architecture/core-design.md` | Design decisions | as above | "Egress export chains configure next-hop rewriting through one underlying" | agrees | no authoring form of next-hop rewriting changes |
| `docs/architecture/core-design.md` | Design decisions | as above | "are BGP engine steps compiled into `policychain.Chain`" | agrees | `Chain.judgeMember`'s recovered-panic line gains a code; no chain member is added or moved |
| `docs/architecture/core-design.md` | Design decisions | as above | "use standard last-write-wins folding" | agrees | the folding of sets is unchanged |
| `docs/architecture/core-design.md` | Design decisions | as above | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | the next-hop forms accepted on each chain are unchanged |
| `docs/architecture/core-design.md` | Design decisions | as above | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | which routes the trailing step acts on is unchanged |
| `docs/architecture/core-design.md` | Design decisions | as above | "is published through one queryable implied-filter seam" | agrees | no automatic chain member is added |
| `docs/architecture/core-design.md` | Design decisions | as above | "the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code" | agrees | additional-service failures keep their existing treatment. C12 to C14 describe individual peer failures while the BGP engine and the editor are running. |
| `docs/architecture/core-design.md` | Design decisions | as above | "is superseded for the start: ze starts, that feature stays off" | agrees | no AC changes what a start does with a data-plane mismatch |
| `docs/architecture/core-design.md` | Design decisions | as above | "ze keeps only the management plane running" | agrees | the plugin boot failure class moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` with C50 and AC-52; no AC here changes boot |
| `docs/architecture/core-design.md` | Design decisions | BGP reactor and plugin | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | A BGP engine failure still holds boot. Thomas confirmed that a bad peer definition is reported while the running engine serves the editor and eligible peers. |
| `docs/architecture/core-design.md` | Design decisions | BGP reactor | "reaches the peers without the reactor lock" | agrees | The filter-change subscriber retains its published peer list. Doctor reads the reactor during its own snapshot. |
| `docs/architecture/core-design.md` | Design decisions | the peer startup refusal and local doctor checks | "Ze remains in service when the BGP engine itself is running" | agrees | AC-16, AC-20 and AC-21 identify the affected peers, with the management surface available for repairs. |
| `docs/architecture/core-design.md` | Design decisions | the reactor, configuration transaction and host | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | AC-62 and AC-63 compare the effective connection and negotiation, and gate a held peer’s retry on the published configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | configuration transaction and plugin server | "store the hash of the yang we pre-compiled" | agrees | Peer reload uses the existing compiled schema and its validation path. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | C11 and the BGP operation queue schema | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | The queue setting is defined in the checked-in BGP YANG source. The existing build path generates the cache from that source. |
| `docs/features/interfaces.md` | Design decisions | the plugin server's interface commands | "claims every discovered device by default" | agrees | This change acts on configured BGP peers. Interface discovery and ownership remain with `ze init`. |
| `docs/features/interfaces.md` | Design decisions | as above | "takes only an explicit answer" | agrees | The commit acts on the operator's BGP candidate. Device confirmation still runs in `ze init --confirm`. |
| `docs/architecture/fleet-interface.md` | Design decisions | hub commands and fixtures | "A missing relay grant stays visible while the device is offline" | agrees | Peer-level grant findings use local BGP state. Fleet alarm visibility continues to use the device rule. |
| `docs/architecture/fleet-interface.md` | Design decisions | hub commands and fixtures | "Show a new alarm only if fresh samples qualify" | agrees | A peer recovery changes its BGP finding. The fleet resource sampler still determines whether a new occurrence qualifies. |
| `docs/architecture/fleet-interface.md` | Design decisions | hub commands and fixtures | "show its toast to an authorized viewer of the affected device" | agrees | Doctor publishes through its existing authorized surfaces. Fleet notifications retain their own authorization and visibility. |
| `docs/architecture/fleet-interface.md` | Design decisions | hub commands and fixtures | "Leave unstarted devices on their prior version" | agrees | Restarting a BGP neighbour acts on a daemon configuration. Staged fleet rollout version selection retains its existing rules. |
| `docs/architecture/fleet-interface.md` | Design decisions | hub commands and fixtures | "Add the device Alarms tab" | agrees | This work reports conditions in doctor. The device Alarms tab still uses its fleet alarm source. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to the BGP plugin, reactor and server files | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | no AC touches `\| implied` |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "Everything on the bus is a participant named by its configuration path." | agrees | no participant or registration changes |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "replaces the destinations its messages have by registration; it never adds to them" | agrees | no `send > to` handling changes |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "A `receive > from` list limits who may address a participant." | agrees | no `receive > from` handling changes |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "The bus enforces them when it receives the message" | agrees | no allow-list handling changes |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "compile into one filter per participant" | agrees | no bus filter compilation changes |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "The bus does not arbitrate between participants" | agrees | no check refuses or arbitrates between participants; the route-server grant check (C27, AC-25) reports a missing grant, never a winner |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "One display shows every registered default beside what the operator wrote" | agrees | no display of defaults changes |
| `docs/architecture/api/architecture.md` | Design decisions | as above | "Keep allowing plaintext gNMI on loopback" | agrees | no AC touches gNMI |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to the BGP plugin, reactor, server, redistribute and policychain files | "Every engine operation names the message it carries or `none` with a reason" | agrees | this spec adds no engine operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | as above | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | the event write failure (C49) gains a record and a code; no delivery or overflow policy changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | as above | "is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`" | agrees | `doctor-plugin-stopped` is child 12's code, and the plugin start failure class is post-release; this spec changes no boot policy |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to the BGP plugin, reactor and server files | "starts each declared external program in query mode, never its run loop" | agrees | Offline parsing uses the existing query transport to resolve an external family's numeric identity. A running engine checks the active decoder after the startup tiers settle. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to the reactor, config and diagnostic files | "The pipe wins: a command path names the subject and stops" | agrees | no command or pipe is added; `show doctor` keeps its pipes |
| `docs/architecture/api/commands.md` | Design decisions | as above | "A pipe operation works on the answer of the command before it." | agrees | no pipe operation changes |
| `docs/architecture/update-building.md` | Design decisions | anchored to `reactor/peer.go` and `rib/commit.go` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | `buildMPReachNLRI`'s Warn lines gain a code; no next-hop emission changes |
| `docs/architecture/update-building.md` | Design decisions | as above | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | A configured default that passes its condition still writes through the owning session. Renewal records a refused condition and clears that family’s fault after its default is sent. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | the `// Design:` page of `reactor/reactor_address_watch.go` | "runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | the address watch publishes its status for doctor (C16); re-advertisement timing is unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | as above | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | what a re-advertisement sends is unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | as above | "each from the address and neighbor tables read through one ordered reader (`readLinkTables`)" | agrees | the watch status is published beside the scope; scope publication and its ordering are unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | anchored to `server/events.go` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | no AC touches the ExaBGP wrapper |
| `docs/architecture/exabgp-bridge.md` | Design decisions | as above | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | the event lines of `server/events.go` gain a code; the delivery format is unchanged |
| `docs/architecture/route-selection.md` | Design decisions | the `// Design:` page of the reactor's AIGP files | "The BGP RIB resolves next hops against directly connected networks" | agrees | no AC touches next-hop resolution or the connected routes source |
| `docs/guide/graceful-restart.md` | Design decisions | the `// Design:` page of `reactor/peer_gr_flags.go`, two `bgp/server` tests and two LLGR fixtures | "use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | C46 uses the existing GR and LLGR configuration. It changes local marker reservation, publication and consumption, lifecycle acceptance and diagnostics. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to reactor session files and fixtures | "checks only the kernel capabilities it actually requires" | agrees | no interop suite or scenario is added or changed (Interop Tests: none) |
| `docs/architecture/testing/interop.md` | Design decisions | as above | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | no ExaBGP compatibility comparison, fixture or frame matcher changes; the renamed bus codes reach no api-flow frame |
| `docs/architecture/testing/interop.md` | Design decisions | as above | "Repair the scoped VPN helper startup race in spec #4" | agrees | no VPN helper, its startup or its historical fixture changes; the repair stays in that spec |
| `docs/architecture/web-interface.md` | Design decisions | the `// Design:` page of looking-glass and web fixtures under `internal/test/fixture/` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | the fixtures that change are the three that read a renamed bus code; no looking-glass fixture or behavior changes |
| `docs/architecture/web-interface.md` | Design decisions | as above | "Login form + session cookie (matching the web UI)" | agrees | no login or session handling changes |
| `docs/architecture/web-interface.md` | Design decisions | as above | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | no API route or its authentication changes |
| `docs/architecture/web-interface.md` | Design decisions | as above | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | no dispatch or authorization changes; `show doctor` stays behind authz (Security Review) |
| `docs/architecture/web-interface.md` | Design decisions | as above | "is sent to the login page and returned to the page it asked for after login" | agrees | no login redirect or unauthenticated answer changes; the fixtures that change read a renamed bus code only |
| `docs/architecture/web-interface.md` | Design decisions | as above | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | no `auth-mode` value, leaf or field is added or renamed |
| `docs/architecture/web-interface.md` | Design decisions | as above | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | no listener, protocol, TLS requirement or auth mode changes; the fixtures that change read a renamed bus code only |
| `docs/architecture/web-interface.md` | Design decisions | as above | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | no RFC 8522 API route, listener or transport rule changes; the fixtures that change read a renamed bus code only |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the `// Design:` page of the looking-glass PKI and transport fixtures | "The looking glass may serve plain HTTP" | agrees | no listener or its protocol changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | as above | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | no certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | as above | "A certificate that cannot be presented never stops ze from starting." | agrees | no start or reload policy changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | as above | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | no RFC 8522 API listener, its protocol or its TLS requirement changes |
| `docs/architecture/fleet-config.md` | Design decisions | the `// Design:` page of the managed fixtures | "installs it on the running listener at that reload" | agrees | no managed listener or reload changes |
| `docs/architecture/fleet-config.md` | Design decisions | as above | "An authorized operator can commit the first or a later version of a declared device" | agrees | no fleet configuration surface changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | the `// Design:` page of the fleet alarm fixtures | "After the configured offline grace period from declaration" | agrees | no fleet alarm timing changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | the `// Design:` page of the PPPoE fixtures | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | no PPPoE or VPP behavior changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | as above | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | as above |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | as above | "Adoption happens only inside the single VPP loss timer" | agrees | as above |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | as above | "resolves on the VPP lifecycle's two recovery forms" | agrees | as above |
| `docs/architecture/appliance/self-update.md` | Design decisions | anchored to `internal/test/fixture/storage_consumer_restart.go` | "The automatic update is for Linux only." | agrees | no update or appliance behavior changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "An install of Ze that is not a package lives under /usr/local" | agrees | The database reservation follows the configured database directory. The installer layout still selects where the executable lives. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "The launcher runs the latest installed version" | agrees | The selected executable opens the reservation through the database owner. Version selection follows the launcher's existing rules. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "The systemd unit that ze install systemd writes runs the launcher" | agrees | The operator's restart command still reaches the appropriate supervisor. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "Old versions are kept" | agrees | Restart preparation writes in the database directory. The installed-version directories remain under the launcher's ownership. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "The version commands take the spelling the CLI grammar requires" | agrees | The lifecycle commands keep their existing spelling. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "There is no install.sh" | agrees | The daemon prepares the reservation itself as database owner. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "Ze does not require root to run" | agrees | The filesystem operations run with the daemon's database ownership permissions. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | daemon launcher scope | "A first-release version directory holds ze alone" | agrees | Marker preparation uses the same database owner in the first-release kernel build. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | daemon launcher scope | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | The runtime reservation stays beside the persistent database. Installers retain responsibility for their partitions and slots. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | daemon launcher scope | "The ext4 format of the persistent partition carries metadata checksums" | agrees | The database owner validates its record contents within the existing filesystem and permission policy. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | daemon launcher scope | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | The reservation lives on the configured persistent database directory, independent of the selected root slot. |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | daemon launcher scope | "An installer never reformats the persistent partition without telling the operator first" | agrees | The reservation repair is local to its own record files. Installer consent still governs partition formatting. |
| `docs/architecture/config/system-update.md` | Design decisions | configuration package scope | "A Ze release is named by calendar version with a two-digit year" | agrees | The peer and restart decisions depend on runtime configuration and database identity. The updater owns release naming. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | BGP diagnostic remedies and command routes | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | If a remedy points to family inspection, it spells `show bgp family <afi> <safi>`. Both BGP inspection paths retain their `\| summary` pipe. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | BGP configuration remedies | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | This work uses the existing peer, group and queue configuration paths. The two feature declarations live under `bgp`. |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | the `// Design:` page of `reactor/session_health.go` | "through the same `diagnostic.RegisterDoctorCheck` every other check uses" | agrees | the reactor registers its one `runtime` check, `bgp-runtime`, through `diagnostic.RegisterDoctorCheck`, because the reactor always runs in the daemon's process (A-1) |
| `docs/architecture/config/apply-ordering.md` | Phases 2 and 5, for BGP | peer operation planning | "stops the BGP sessions bound to it before the address leaves the host and starts them after it arrives" | agrees | An address operation still requires re-establishment for every bound neighbour, even when its peer stanza stays the same. Changes to description alone remain eligible for live application. |
| `docs/architecture/config/transaction-protocol.md` | Completion | configuration transaction and plugin server | "a late older acceptance cannot replace a newer accepted value" | agrees | A held neighbour can start following accepted publication or confirmed restoration of an already accepted definition. A newer candidate still awaiting its decision keeps tentative peers held. |
| `docs/architecture/api/commands.md` | Design decisions | Graceful restart and full-store restore | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | A-3, AC-48 and C-3 require reserved storage, durable publication before success, and continued service when publication fails. |
| `docs/architecture/api/commands.md` | Facts | Restart and reboot admission, A-3 and AC-48 | "Restart and reboot prepare a local BGP marker before returning success when graceful restart is enabled. If durable publication fails, the operator receives the storage error and the current daemon keeps serving. An accepted response releases teardown after the transport writes it." | agrees | The lifecycle dispatcher refuses an unsuccessful marker write and releases an accepted stop only through response completion. |
| `docs/architecture/api/commands.md` | Facts | Current failure and restore order | "Before accepting a full-store restore, the admission lock covers construction of its on-disk snapshot and ownership record. Only then is the snapshot assigned to the accepted recovery state." | agrees | Durably prepare the marker after validating the restore and before accepting it. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | Concurrent route refusals | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | The synchronized update applies only to refusals. |
| `docs/architecture/storage-backends.md` | Facts | A-3 and the reservation | "On Linux, increasing a regular file’s length can leave holes. Preallocating an actual byte range reserves data space on a supporting filesystem. Shared copy-on-write extents can require unsharing before an overwrite needs no new blocks." | agrees | Prove reserved writes on a private ext4 filesystem at zero available blocks. Treat unsupported reservations as a reportable failure. |
| `docs/architecture/storage-backends.md` | Facts | A-3 and lifecycle acceptance | "A file write can become visible before it is durable. A failed sync leaves durability uncertain, and a rename needs a successful sync of the containing directory for the new name to survive a crash." | agrees | Return a failed durability barrier to the requester and keep the current daemon serving. |
| `docs/architecture/storage-backends.md` | Durable publication | A-3 and the marker writer | "The writer syncs the frame, renames it into the destination and syncs the destination directory" | agrees | The marker writer follows `storage.tree.installBytes`'s publication sequence and exchanges the existing private staging and active names so both reservations can be reused. |
| `docs/architecture/storage-backends.md` | Facts | A-3 and the name exchange | "Linux `renameat2` with `RENAME_EXCHANGE` atomically swaps two existing pathnames on the same mounted filesystem. The filesystem can reject an unsupported flag." | agrees | The exchange is one atomic publication step. Its behavior at zero free blocks and after a crash requires separate filesystem evidence. |
| `docs/architecture/bgp/structural-forwarding.md` | Facts | A-5 and prefix enforcement | "When an external plugin restarts, its server removes the family names added for that process. A compiled family already registered at startup is excluded from those additions. Peer decoder validation separately combines native, active plugin and statically registered decoders." | agrees | Use the numeric identity accepted at parse time across plugin restart. |
| `docs/architecture/bgp/structural-forwarding.md` | Facts | Concurrent peer refusal recording | "ForwardUpdate releases the reactor peer-list read lock after selecting permitted destination peers. Independent forwarding calls can then refuse routes for the same peer concurrently." | agrees | C-4 accounts for concurrent refusals against a single peer. |
| `docs/architecture/api/commands.md` | Process Lifecycle Commands | restart command and hub teardown | "the storage error and the peers stay up." | agrees | AC-48 requires the storage error to reach the operator before success is reported. A successful response precedes teardown. |
| `docs/architecture/api/commands.md` | Facts | GR marker write and full-store restore, A-3 | "Full-store restore captures the daemon's restart action before staging the backup. Once the private snapshot is verified, the storage owner passes its identity to restart preparation. A preparation failure rejects the restore and preserves the running store." | agrees | Capture leaves the marker untouched. Only the verified private snapshot reaches marker preparation. |
| `docs/architecture/storage-backends.md` | Opening and ownership | Host-local restart record | "The lock is outside the replaceable tree and its inode is retained." | agrees | Bind the host record to this directory and its owner lock, open it through the storage owner, and invalidate it when a different store replaces this one. |
| `docs/architecture/storage-backends.md` | Keys and reads | Concurrent readers and archived state | "A logical key maps unchanged to `database/<key>`. Each file holds exactly one netcapstring, including its CRC32c." | agrees | Ordinary logical keys retain their existing format. C-5 separates recoverable policy inputs from the local restart record. C-6 places the reservation outside the restorable key space. |
| `docs/architecture/storage-backends.md` | Design decisions | Host-local restart record, C-6 | "outside the tree that full-store recovery replaces, never under a key of the restorable store. A backup never arms another router" | agrees | The marker is the host-local record beside `database.lock`, outside the tree that full-store recovery replaces. No marker value read from the restorable key space can authorize a restart. A backup carries no authorization to another router. |
| `docs/architecture/storage-backends.md` | Design decisions | configuration restore inputs | "Configuration restore uses the active saved filter records in an existing backup." | agrees | This spec changes no configuration restore and reads no saved filter record. Recovery of filtering inputs is `plan/release/fixes/spec-config-restore-filter-inputs.md`. |
| `docs/architecture/storage-backends.md` | Design decisions | Live configuration restore and C-5 | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | This spec handles the restart implied by full-store recovery. `plan/release/fixes/spec-config-restore-filter-inputs.md` owns coordinated live config-only activation, including the BGP evaluation hold and managed delivery refusal. |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | Host-local restart record, C-6 | "Use the live database owner's restart-marker operations." | agrees | The storage owner keeps the record under its lifetime lock beside `database.lock`. Copies of configuration and backups carry no restart permission. |
| `rfc/short/rfc4724.md` | Compliance Checklist | C46 and the restarting speaker's OPEN | "[RFC4724-4.1-4] [MUST] To re-establish the session with its peer, the Restarting Speaker MUST set the "Restart State" bit in the Graceful Restart Capability of the OPEN message. (Section 4.1)" | agrees | BGP sets the bit after the live owner consumes an unexpired local grant for the current database. |
| `docs/architecture/bgp/structural-forwarding.md` | Facts | C44, AC-46 and A-6 | "When either the source receive context ID or the destination send context ID is zero, `fwdUpdateForDestination` returns the original UPDATE. It skips both AS_PATH width conversion and ADD-PATH reframing, even when the two peers negotiated different encodings." | agrees | Report the peer and direction whose unset ID prevents encoding conversion, and name the supervisor-appropriate restart command. |
| `rfc/short/rfc5882.md` | Compliance Checklist | `RFC5882-10.2-1`, AC-22 and EBGP BFD authentication | "[RFC5882-10.2-1] [SHOULD] BFD authentication SHOULD be used and is strongly encouraged. (§10.2)" | agrees | Doctor suggests the profile settings needed for authentication on an EBGP neighbour. |
| `rfc/short/rfc8212.md` | Compliance Checklist | `RFC8212-3-1`, AC-23 and absent EBGP import policy | "[RFC8212-3-1] [SHALL NOT] Routes contained in an Adj-RIB-In associated with an EBGP peer SHALL NOT be considered eligible in the Decision Process if no explicit Import Policy has been applied. (§3)" | agrees | The diagnostic reports the absent import policy on the affected peer. |
| `rfc/short/rfc8212.md` | Compliance Checklist | `RFC8212-3-2`, AC-23 and absent EBGP export policy | "[RFC8212-3-2] [SHALL NOT] Routes SHALL NOT be added to an Adj-RIB-Out associated with an EBGP peer if no explicit Export Policy has been applied. (§3)" | agrees | The diagnostic identifies the missing export policy separately. |
| `rfc/short/rfc9774.md` | Compliance Checklist | `RFC9774-3-2`, AC-44 and the AS_SET withdrawal count | "[RFC9774-3-2] [MUST] MUST use the "treat-as-withdraw" error handling behavior per [RFC7606] upon reception of BGP UPDATE messages containing AS_SETs or AS_CONFED_SETs in the AS_PATH or AS4_PATH [RFC6793] (§3)" | agrees | Doctor reports the default withdrawal count. The suggested local accept setting opts into the documented deviation. |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering the engine files this spec changes | "Never name a plugin package from the reactor." | agrees | `bgp-runtime` reads reactor state only; a check that needs plugin state reads what the plugin registered |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `ze doctor` (local route, post-config checks; the daemon's answer when it answers, O-1)
- `show doctor` on every daemon surface (SSH, MCP, REST, gRPC, web), which runs the `runtime` phase in the daemon process

### Transformation Path

#### Graceful restart at the daemon store boundary

C-5 settles what recovery must preserve. C-6 places the host-local marker beside `database.lock`, outside the database tree that full-store recovery can replace. The storage owner implements that layout using the standing atomic-publication sequence in `ai/META-DECISIONS.md`, "Code and dependencies". Full-filesystem capacity and recovery after power loss still require filesystem evidence.

When BGP enables graceful restart, the storage owner uses the retained parent directory descriptor and provisions two distinct private files under the stable lifetime lock. It opens each existing file without following links and checks for an owner-controlled regular file with mode 0600, one link, fixed size and allocated data blocks. It installs the initial cold files through `storage.tree.installBytes`, with the active name installed last, and checks that it can exchange and sync the pair. If either file is missing or damaged, it durably retires any surviving names before reprovisioning a cold pair. Another writer, a read-only inspection or an opened backup cannot take the reservation. An in-memory test store models the logical states for its own lifetime.

Each record carries a version, sequence, store identity, mode, expiry and checksum. A restore record also carries its verified private snapshot identity. The writer follows `storage.tree.installBytes`'s ordering. It writes the complete record to the preallocated private staging inode and syncs it, atomically exchanges the staging and active names with Linux `renameat2(RENAME_EXCHANGE)` relative to the retained directory descriptor, and then syncs that directory. The previous active inode becomes the next staging extent. Each publication uses the existing names and keeps both files at their reserved size.

The consumer reads the active record and verifies the staging inode is suitable for publishing cold. Staging contents grant no permission. The owner validates the active record and its bound store. Missing or expired state starts cold. Corrupt or unreadable active state starts cold and raises a marker diagnostic. An unexpired arm can authorize one startup after Ze publishes cold and completes the directory sync. A failed consume delivers no grant and raises an actionable marker error.

Failures before exchange leave the previous valid publication active. If the exchange succeeds but the parent-directory sync fails, the running owner suppresses the grant and attempts a durable cold publication. If that compensation fails, the disk state is indeterminate and the reported error says so. The recovery proof uses the requested injected staging-write failure to demonstrate dispatcher refusal and retry. The byte-change test demonstrates corruption detection across reopen. Actual power-loss interruption and operation with zero free blocks are unverified.

The reader, writer and key declaration for `meta/bgp/gr-marker` are retired. A value under that former key, including one still present in an old backup, cannot authorize a restart. A new store and an independent full import invalidate a previous store's authorization under the lifetime lock before publication, including when the lock directory survives replacement. A daemon-accepted restore binds its marker to that restore's verified private snapshot identity and digest. Only application or replay of that same owned snapshot may carry the authorization into the replacement. The marker uses the snapshot the restore already stages.

For restart and reboot, capture the installed stop action without changing storage. Reserve the terminal operation against competing lifecycle requests and recheck cancellation before publication. For full restore, finish verifying the source and writing the private ownership record first. Under the recovery admission lock, prepare the marker as the last fallible step before assigning the accepted state. A failed preparation leaves the daemon and peers serving, reports the actual error and disposes of the unaccepted owned snapshot. Cleanup failure identifies the retained private stage for repair. Acceptance makes a single post-response action responsible for teardown. A daemon without an active BGP marker writer uses its existing stop action. Merely checking whether a backup can be restored cannot arm the marker.

A backup never arms another router (C-6). The record lies outside the tree that `request data backup` copies and that a full-store restore replaces. Taking, copying, inspecting or restoring a backup therefore never causes a router to act on a marker it did not record itself, and never makes it set the Restart State bit for a restart that happened elsewhere.

1. Local: `runChecks` runs the post-config phase; `bgp/config` checks read the config tree and answer diagnostics with code, severity, message and fix.
2. Runtime: `HandleDoctor` runs `RunRuntimeChecks`; the reactor's `bgp-runtime` check reads the live state the running reactor publishes (a value-type snapshot the reactor fills, never a pointer into reactor data) and answers one row per finding, omitting a subject a config-phase half reported from the tree in `DoctorCheckContext.Tree` (R-6).
3. Transient: a reactor raise on the report bus carries its doctor code and fix (`RaiseWarningFix`, `RaiseErrorFix`); the reactor registers the code with `diagnostic.RegisterEventCode`, and `recent-events` answers the row under that code with that fix.
4. Health: the reactor registers the `bgp` health row over `HealthProbeDegraded` and its own constants of the three session codes.
5. Gate: every Warn/Error line carries a `code` attribute naming a code a check or an event-code registration declares. The gate links no registry: it reads the covered set from the parsed source, every composite literal of a check declaration type (`checkDeclarations`, `coveredCodes` in `internal/le/arch/doctorcoverage/codes.go`; `diagnostic.DoctorCheck` and `diagnostic.EventCode` among them), so each `Codes` entry of `bgp-runtime` and each `EventCode` is a literal or a constant the scan resolves, never a value built at run time.

**Class to code map** (the canonical names; `doctor-bgp-session-stuck` is the one the audit's code table already fixed. A code marked existing is already spelled in the owning package its row names (`reactor/doctor_codes.go`, `reactor/session_problem_diagnostic.go`, `redistribute/consumer_diagnostic.go`, `server/register_doctor_codes.go`), or by the check named, and is reused as it stands; every other `doctor-bgp-*` name is new, follows the pattern, and is spelled in the reactor's `doctor_codes.go` unless only a `bgp/config` check emits it or the BGP server owns the failure (C6). "recent-events" in the last column means the reactor registers the code with `diagnostic.RegisterEventCode` and `recent-events` declares it):

| Class | Code | Route | Declared by |
|-------|------|-------|-------------|
| C1 | `doctor-bgp-session-stuck` (was `session-stuck`) | bus warning | `recent-events` |
| C2 | `doctor-bgp-session-flap` (was `session-flap`) | bus warning | `recent-events` |
| C3 | `doctor-bgp-eor-timeout` (was `eor-timeout`) | bus warning | `recent-events` |
| C4 | `doctor-bgp-notification-sent`, `doctor-bgp-notification-received`, `doctor-bgp-session-dropped` | bus error event | `recent-events` |
| C5 | `doctor-bgp-open-connection-refused` (existing, `reactor/session_problem_diagnostic.go`, event code; raised today by `reportOpenConnectionRefusal`) | bus error event | `recent-events` (existing event code) |
| C6 | `doctor-bgp-open-validation-unavailable` (owned and registered by `bgp/server`) | runtime | `bgp-runtime` |
| C7 | `doctor-bgp-prefix-threshold`, `doctor-bgp-prefix-hold` | Active bus warnings. A live hold is also a daemon doctor error with the count and maximum from the overflow decision. | `recent-events` for the threshold; `bgp-runtime` for the hold. The hold's bus warning remains available to `show warnings`. |
| C8 | `doctor-bgp-prefix-stale` | local, and the bus warning's state at runtime | `bgp-prefix-data` (post-config) and `bgp-runtime`, which reports the stale state the warning mirrors and so owns the warning (R-1, R-6) |
| C9 | `doctor-bgp-route-count-anomaly` | bus error event | `recent-events` |
| C10 | `doctor-internal-defect` (existing, cross-cutting, `internal/core/diagnostic/codes_plugin_infra.go`) | bus error event | `recent-events` |
| C11 | `doctor-bgp-op-queue-full` (was `op-queue-full`) | bus warning | `recent-events` |
| C11 standing teardown | `doctor-bgp-session-teardown-not-queued` | runtime error when an administrative shutdown or binding restart still needs to close the session | `bgp-runtime` |
| C12 | `doctor-bgp-peers-not-started` | runtime | `bgp-runtime` |
| C13 | `doctor-bgp-peer-incomplete` | local | `bgp-peer-complete` (post-config) |
| C14 | `doctor-bgp-dynamic-peer-refused` | local and runtime | `bgp-dynamic-group` (post-config) and `bgp-runtime` |
| C15 | `doctor-bgp-listener-down` | runtime | `bgp-runtime` |
| C16 | `doctor-bgp-address-watch-stopped` | runtime | `bgp-runtime` |
| C17 | `doctor-bgp-neighbor-table` (unreadable, kept) and `doctor-bgp-neighbor-watch-stopped` | local and runtime | `bgp-neighbor-table` and `bgp-runtime` |
| C19 | `doctor-gtsm-kernel-state` (kept) | through the gtsm check | `gtsm-kernel-state` |
| C20b | `doctor-bgp-bfd-unavailable` (existing, `reactor/doctor_codes.go`; raised today by `peer_bfd.go`) for the BFD service, `EnsureSession` and engine faults; `doctor-bgp-bfd-wait-hold-expired` (existing, `reactor/session_problem_diagnostic.go`, event code; raised today by `reportBFDWaitHoldExpiry`) for the strict hold expiry | bus error event, and runtime for the standing BFD fault | `recent-events` (both existing event codes) and `bgp-runtime` for the standing state of `doctor-bgp-bfd-unavailable` |
| C21 | `doctor-bgp-bfd-ebgp-no-auth` | local | `bgp-bfd-auth` (post-config) |
| C22 | `doctor-bgp-rfc8212-no-policy` (existing, `reactor.CodeDoctorBGPRFC8212NoPolicy`) | local and runtime | `bgp-policy-absence` (existing post-config check, which declares it today) and `bgp-runtime` for a dynamic member |
| C23 | `doctor-bgp-filter-failing` | runtime | `bgp-runtime` |
| C24 | `doctor-bgp-filter-not-compiled` | runtime | `bgp-runtime` |
| C25 | `doctor-bgp-default-originate-not-sent` (existing, `reactor/doctor_codes.go`, event code) | local, bus error event and runtime | `bgp-default-originate` (post-config), `recent-events` (existing event code) and `bgp-runtime` |
| C26 | `doctor-bgp-send-refused` | runtime | `bgp-runtime` |
| C27 | `doctor-bgp-route-server-not-attached` | local | `bgp-route-server-attach` (post-config) |
| C28 | `doctor-bgp-plugins-not-ready` | runtime | `bgp-runtime` |
| C30 | `doctor-bgp-family-not-negotiated` | runtime | `bgp-runtime` |
| C31 | `doctor-bgp-route-not-sent` (existing, `reactor/doctor_codes.go`; raised today by `peer_static_wire.go`) | bus error event and runtime | `recent-events` (existing event code) and `bgp-runtime` |
| C32 | `doctor-bgp-redistribution` (existing, `redistribute/consumer_diagnostic.go`, event code in `redistribute/register.go`; raised today by `BGPConsumer.reportFailure` through the plugin's SDK connection) | bus error event | `recent-events` (existing event code) |
| C33 | `doctor-bgp-forward-suppressed` | runtime | `bgp-runtime` |
| C35 | `doctor-bgp-peer-congested` | runtime | `bgp-runtime` |
| C36 | `doctor-bgp-send-hold-expired` | bus error event | `recent-events` |
| C37 | `doctor-bgp-read-paused` | runtime | `bgp-runtime` |
| C38 | `doctor-bgp-cache-pressure` (existing, `reactor/doctor_codes.go`; raised today by `reactor_api_forward_batch.go`) | bus error event and runtime | `recent-events` (existing event code) and `bgp-runtime` |
| C40 | `doctor-bgp-malformed-from-peer` (existing, `reactor/doctor_codes.go`; raised today by `session_validation.go`) | counter, bus error event and runtime | `recent-events` (existing event code) and `bgp-runtime` |
| C41 | `doctor-bgp-paths-limit-unenforced` | runtime | `bgp-runtime` |
| C42 | `doctor-bgp-as-set-withdrawn` | runtime | `bgp-runtime` |
| C43 | `doctor-bgp-aspath-edit-skipped` | runtime | `bgp-runtime` |
| C44 | `doctor-bgp-context-exhausted` | runtime | `bgp-runtime` |
| C45 | `doctor-bgp-config-not-in-effect` | runtime | `bgp-runtime` |
| C46 | `doctor-bgp-gr-marker` | bus warning for reservation failure and bus error event for preparation or startup consumption failure | `recent-events` |
| C47 | `doctor-bgp-capture-directory` (existing, `reactor.CodeDoctorBGPCaptureDirectory`; raised today by `reportCaptureStartFailure`) and `doctor-bgp-capture-stopped` | local and runtime | `bgp-capture-directory` (existing) and `bgp-runtime` |
| C48 | `doctor-bgp-recovery-owner-missing` | runtime | `bgp-runtime` |
| C49 | `doctor-bgp-plugin-events-undelivered` (existing, `server/register_doctor_codes.go`, event code; raised today at six sites, `reportEOREmitFailure` and five in the reactor) | bus error event | `recent-events` (existing event code) |
| C50 | moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, section "Moved from the release specs", by the ruling in `ai/META-DECISIONS.md`, "Goal and scope" | - | - |
| C18, C20a | `doctor-bgp-md5`, `doctor-bgp-bfd-strict-without-engine` (kept) | local | existing checks |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Reactor to doctor | the reactor registers its `runtime` check from its own `init()`; the check reads a value-type snapshot the running reactor publishes | Yes: A-1, by `bgp-source-receipt-issuer`, which crosses it the same way today |
| Reactor codes to their readers | the reactor spells its codes in its own `doctor_codes.go` and registers the `bgp` health row itself, because `bgp/plugin` imports neither `bgp/config` nor `bgp/reactor` (its package header); `bgp/config` checks name the reactor's exported constants, as `bgp-policy-absence` names `reactor.CodeDoctorBGPRFC8212NoPolicy` today | Yes: `bgp/config` already imports `reactor` (`doctor_checks.go`) |
| Engine to plugin | no change: no event, RPC or SDK field changes | Yes: no `pkg/` directory is in Subsystems changed |

### Changed-Wire Census

**Search evidence:** scope `internal/`, `cmd/`, `pkg/`, `test/`, `docs/`; terms the eleven bus codes (`session-stuck`, `session-flap`, `eor-timeout`, `op-queue-full`, `prefix-threshold`, `prefix-hold`, `prefix-stale`, `route-count-anomaly`, `session-dropped`, `notification-sent`, `notification-received`) and the log key `"code", ` under `internal/component/bgp` minus `plugins/`. The bus-code search returned 53 files; a hit may be the same word in another sense (a YANG leaf, an event name), so the implementer classifies each hit before P1. The log-key search returned 12 reactor sites at the audit and 11 on 2026-11-11 (`forward_build.go` 4, `peer_initial_sync.go` 2, one Debug, and one each in `session.go`, `session_handlers.go`, `announce_build.go`, `session_write.go`, `session_connection.go`); the implementer re-counts at P6. Positive controls: `raisePrefixThreshold` (`internal/component/bgp/reactor/session_prefix.go`) writes `prefix-threshold`; `test/plugin/errors-received-show.ci` reads `notification-received`; `codeKey` (`internal/le/arch/doctorcoverage/sites.go`) reads `code`. The `PolicyDryRunResult` and `PolicyDryRun(` search in `internal/` and `pkg/` found the reactor producer, the command handler, the result type and its tests. The positive control is the malformed AS4_PATH case in `policy_dryrun_test.go`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| report-bus code in `show warnings` / `show errors` JSON and text, login banner | writer | `internal/component/bgp/reactor/session_health.go`, `session_prefix.go`, `peer.go` raise helpers | the `reportCode*` constants | change: raise under the doctor code constants |
| same | reader | `internal/component/bgp/plugin/register.go` health row | three literals | change: the constants |
| same | reader | `test/plugin/errors-received-show.ci`, `test/plugin/errors-sent-show.ci`, `test/reload/reload-prefix-updated-clears-stale.ci` | expect the old spelling | change: expected output converted in the same commit (`ai/META-DECISIONS.md`, a behavior change converts every user) |
| same | reader | `internal/test/fixture/misc_fixture_observers.go`, `internal/test/fixture/plugin_fixture_16.go` (`prefix-stale`), `internal/test/fixture/plugin_fixture_06_events.go` (`notification-received`, `notification-sent`) | each matches a `show warnings`/`show errors` entry of a running daemon on `source` `bgp` and the old `code` | change: the renamed codes, in the same commit |
| same | reader | `internal/le/site/terminaldemo/validate_runtime.go` | `requireAll` and `waitForCommandText` read `prefix-stale` and `notification-sent` from `show warnings`/`show errors` of a running daemon (found on 2026-11-30, outside the audit's search) | change: the renamed codes, in the same commit |
| same | reader | `internal/component/bgp/config/loader.go` `collectPrefixWarnings` (the login banner) and `loader_test.go` | its switch matched `prefix-stale` and `prefix-threshold` by literal (found at P1, outside the audit's search) | change: the reactor's exported `CodeDoctorBGPPrefixStale` and `CodeDoctorBGPPrefixThreshold`, in the same commit |
| same | reader | `internal/core/report/report_test.go`, `report_fix_test.go`, `report_opid_test.go`, `health_probe_test.go` | each raises its own sample codes on an isolated bus; core imports no BGP producer | preserve: the sample is any code |
| same | reader | `internal/component/cmd/show/show_test.go`, `internal/component/cmd/show/triage_test.go` | each raises its own sample codes on an isolated bus and asserts the show answer carries them back; no BGP producer is involved | preserve: the sample is any code |
| same | reader | `internal/component/bgp/plugins/cmd/peer/peer.go` | line 561 sets `row["prefix-stale"]`, a key of the peer row, not the bus code | preserve: another word |
| same | reader | `internal/component/cmd/show/yang/ze-cli-show-api.yang`, `internal/component/plugin/types_bgp.go`, `internal/le/test/integration/stress.go` | hits of the word search with no quoted bus-code string in Go (2026-11-30) | the implementer confirms each at P1: change where the hit is the bus code, preserve where it is another word |
| same | reader | docs: `docs/guide/health-checks.md`, `docs/guide/operational-reports.md`, `docs/guide/bgp-peering.md`, `docs/architecture/api/commands.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/core-design.md` and the other doc hits | prose naming the codes | change in the same commit |
| same | reader | an API client outside the repository reading `show warnings` | pre-release, no consumer of `main` (`ai/META-DECISIONS.md`, "Ze is pre-release") | change, recorded in the commit body |
| `code` log attribute | writer | the reactor lines whose `code` key holds a NOTIFICATION or attribute code (`forward_build.go`, `session_handlers.go`, `session.go`, `announce_build.go`, `session_write.go`, `peer_initial_sync.go`, `session_connection.go` under `internal/component/bgp/reactor/`) | 11 sites of the log-key search today | change: renamed `notify-code` or `attr-code`, so `code` holds the doctor code only |
| `code` log attribute | writer | `internal/core/opererr/opererr.go` `LogAttrs` callers | "a caller-supplied code passed through" | preserve: already a doctor code |
| `code` log attribute | reader | `internal/le/arch/doctorcoverage/sites.go` `codeKey` | the gate resolves `code` as the site's doctor code | preserve: the renames turn the code-dynamic reads into resolved ones |
| `code` and NOTIFICATION log attributes | reader | `internal/le/interoplab/bgp/check_softver.go` `openRefusedWarnLine`, `check_softver_test.go`, `check_peer_stops_reading_test.go`, `test/plugin/open-refused-notification-warn.ci` | the interop checker recognizes the peer's OPEN refusal and the functional fixture expects the new doctor and NOTIFICATION keys | change: use `notify-code`, `notify-code-number` and the registered diagnostic under `code`. The checker rejects the old key. |
| `code` log attribute | reader | an operator's log tooling outside the repository | pre-release | change, recorded in the commit body |
| `reason` in `show policy test` | writer | `internal/component/bgp/reactor/policy_dryrun.go` `PolicyDryRun` | Adds discarded attributes and display limitations to the reason shown for the simulated UPDATE | change: known sessions can report limitations through the existing field |
| same | reader | `internal/component/bgp/plugins/cmd/policy/handler.go` `handleShowPolicyTest`, `internal/component/plugin/types_bgp.go` `PolicyDryRunResult` | The command returns the result in `Data`, and `Reason` becomes the optional JSON field `reason` | preserve: the command and field keep their shape |
| same | reader | `internal/component/bgp/reactor/policy_dryrun_test.go` | The malformed `AS4_PATH` case asserts what is discarded and which path the display uses | change: the test requires the reason alongside a usable policy verdict |
| same | reader | `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md` | Describe when the operator receives a reason | change: include decoding and rendering limitations for known sessions |
| same | reader | An API client outside the repository | Pre-release. The command retains the optional string key. | change: a known session can now return the reason when rendering has a limitation |

### Integration Points
- `internal/component/bgp/config/register.go` `init` - registers the new post-config checks and their code metadata
- the reactor package `init` - registers `bgp-runtime`, the metadata and event codes of the renamed and new reactor codes beside the existing ones, and the `bgp` health row
- `internal/component/doctor/checks_recent_events.go` - unchanged: already draws a raise's fix (`recentEventsDiagnostic`) and leaves to a runtime check a warning whose code it declares (`ownedCodes`)

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | local checks run in `runChecks`, runtime checks in `RunRuntimeChecks`, transient rows through `recent-events` |
| No unintended coupling (components stay isolated) | Yes | the doctor component names no BGP symbol; BGP registers into it |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: the RFC 8212 walk and `bgp-policy-absence`, the required-field walk, the staleness verdict, the gtsm check, the reactor's existing codes and event codes, the raise's fix and the route-server grant walk are reused |
| Zero-copy preserved where applicable (refs, not copies) | Yes | bounded per-peer state records an exact count and a consistent reason and timestamp on refusal. Successful routes incur no work for this record; doctor builds its snapshot on demand |
| Registration over hardcoding, outbound | Yes | each check registers from its owner's `init()` |
| Registration over hardcoding, inbound | Yes | searched: `internal/component/doctor` (no BGP name added), `internal/core/report` (no code list), the gate (reads the registry) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The reactor runs in the daemon process, so a `runtime` check registered from the reactor package through `diagnostic.RegisterDoctorCheck` reads the live reactor | `ai/doors/system.md`: BGP is a subsystem whose reactor `internal/component/bgp/plugin/register.go` builds in the daemon (`runBGPEngine` calls `coord.AttachReactor` and `registry.GetPluginServer`, both in-process); the parent spec's A-3 for in-process owners. The plugin-registry route is closed to it: `validateDoctorCheckDef` refuses a `runtime` `registry.DoctorCheckDef` (149497ce12) | the check reads an empty copy | the existing reactor `runtime` check `bgp-source-receipt-issuer` (`source_session_diagnostic.go`), registered from the reactor's `init()` through `diagnostic.RegisterDoctorCheck`, reads the live daemon store `sourceReceipts` on `show doctor`; `TestBGPRuntimeCheckReadsPublishedReactor` keeps it proven for `bgp-runtime` | validated by `bgp-source-receipt-issuer` |
| A-2 | moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, section "Moved from the release specs", by the ruling in `ai/META-DECISIONS.md`, "Goal and scope" | - | - | - | - |
| A-3 | The live store can reserve the data blocks needed to publish the BGP restart marker and a lifecycle request can observe a durable write before acceptance. | Ordinary keys use a complete staged write and rename. The implemented exchange reuses two existing names. Some filesystems can allocate blocks during an overwrite or a rename. | The write, exchange or sync can fail under pressure, or a marker can be mistaken for an accepted restart or an applied restore. | Inject a staging-write error through lifecycle admission and prove successful retry and consumption. Exercise sync errors and interruption at publication boundaries. Prove capacity separately on private ext4 at zero free blocks before claiming full-filesystem operation. | Reservation and admission landed. Storage race tests and the dispatched write-failure, retry and single-consume cases passed. The dispatcher run used a pending YANG migration overlay. Power-loss recovery and zero-free-block capacity remain unproven. |
| A-4 | Renaming the eleven bus codes breaks no consumer outside the repository that must keep working | `ai/META-DECISIONS.md`: pre-release, no consumer of `main` | none to migrate | census | validated by the owner rule |
| A-5 | An enabled family must resolve at parse time. Its prefix limit and installed-count mode must survive a later plugin unregister | `parseFamiliesFromTree` validates the name in reactor/config.go. The plugin server removes external names through `releasePluginRegistrations` and `removePluginFamilies`. The reactor separately checks `registry.FamilyMap` in `peerFamilyDecoders`. See the Facts in docs/architecture/bgp/structural-forwarding.md. | a plugin restart between parsing and session creation previously disabled the configured limit | `TestPrefixLimitUnknownFamilyRefusedAtParse` | verified: the new session retains the AFI/SAFI, count mode and maximum after unregister, commit `68c7f83f15` |
| A-6 | An unset receive or send encoding context can bypass UPDATE conversion for the destination. | `fwdUpdateForDestination` returns the source UPDATE when either ID is zero. The context registry deduplicates settings and retains allocated IDs until restart. | Resetting a single peer cannot recover a slot. | P4 checks affected directions and registry occupancy. The restart remedy follows the daemon’s supervisor through `privilege.RestartRemedy()`. | consumer and lifetime confirmed |
| A-7 | The local route-server check can use the live reactor's grant predicates. | `compileBGPBusContext` builds the same `*pluginserver.DeliveryGraph`. | A second grant walk would disagree with forwarding. | `TestDoctorBGPRouteServerAttach` and `TestRSFastPathWarnsOnceForAMissingGrant` use the shared send and receive predicates. Local aliases resolve from the configured endpoint. | confirmed |
| A-8 | A dynamic group without a router ID remains inspectable by local doctor. | The group template is available before an inbound OPEN attempts to construct a peer. | The operator would see the fault only after a connection. | `TestDoctorBGPDynamicGroupNoRouterID` reports the saved group and `TestBGPRuntimeDynamicGroupRefusals` separately checks the recorded refusals. | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A bus warning reported twice, or not at all: `recent-events` leaves to a runtime check every active warning whose code that check declares (`ownedCodes`, `warningsNoCheckOwns`), so a `bgp-runtime` that declared a bus warning code and reported nothing for it would hide the warning | no row, or two rows, for one stuck peer | the bus codes are registered with `diagnostic.RegisterEventCode` and reported by `recent-events`; `bgp-runtime` declares a bus warning code only where it reports the state the warning mirrors (C7 prefix hold and C8). An error event stays a `recent-events` row whatever `bgp-runtime` declares, so a class with both an error event and a standing state (C20b, C25, C31, C38, C40) answers its history there and its standing state in `bgp-runtime` |
| R-2 | A hot-path counter adds cost to the UPDATE path | `./le perf` regression | serialize the count, reason and time only on refusal; no recorder work on accepted routes; measured on a known host before release, never on the Linux development VM |
| R-3 | Collision with `spec-dropped-error-1-bgp-engine` on the same lines | both specs edit one log line | the line's level comes from that spec and its code from the map above; the second to land carries both |
| R-4 | A second convention for a raise's fix | two fix fields or two renderers | resolved: the one convention exists, `report.Issue.Fix` set by `RaiseWarningFix`/`RaiseErrorFix` and drawn by `recentEventsDiagnostic`; this spec only moves the BGP raises onto it and builds none (`ai/rules/no-layering.md`) |
| R-6 | One fact drawn twice on `show doctor`: a config-phase check (C8, C14, C22, C25 local halves) runs in the daemon too (`doctor.Answer` runs `runChecks` on the daemon route), beside the `bgp-runtime` row under the same code | two rows for one stale family or one EBGP absence | the mechanism `doctor-and-health-checks.md`, "The runtime phase: checks only the daemon runs", provides: `bgp-runtime` is handed the saved tree the post-config phase of the same answer judged (`DoctorCheckContext.Tree`), runs the config half's own walk over it (`isPrefixDataStale`, the dynamic-group walk, `policyAbsencesFromTree`, the default-originate shape), and omits each subject that walk reports, so the config-phase row answers it; with no tree (the phase did not run) it reports every subject. It never reads the tree as what the daemon runs. Halves about different subjects (a group's router-id against per-member refusals) stay as they are |
| R-7 | An undecodable family might be unreachable from the editor, leaving the proposed wiring test unable to observe refusal. | The test could exercise only reactor internals. | Resolved. An external plugin registers an encode-only family. Reload enables BGP with that family. The SSH correction replaces it with IPv4 unicast, the neighbour establishes and receives the IPv4 End-of-RIB, and the doctor finding clears. |
| R-8 | A second configuration walk in the reactor could suppress a different live failure under the same code. | The operator loses the cause or sees the same subject twice. | Resolved. The config loader supplies `savedBGPDoctorFindings`. Suppression compares the peer, family, direction and cause from the same saved tree. Different runtime causes and dynamic member refusals remain visible. |
| R-9 | The OPEN validation code was originally assigned to the reactor even though the validation RPC fails in the BGP server. | The two layers could register different codes or introduce an import cycle. | Resolved. `bgp/server` owns the typed error and code. The reactor records the affected connection and the names of the plugins that did not answer. |
| R-5 | A bus flood from a misbehaving peer evicts other events from the ring | many C40 events | C40 raises one event per (peer, RFC 7606 action) per session and counts the rest |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `show warnings`/`show errors` codes change spelling; a doctor row missing or wrong; a hot-path counter cost. No wire change to peers or plugins |
| How is it reverted? | one commit revert per phase |
| Who else touches this path? | `spec-dropped-error-1-bgp-engine` (same log lines), `spec-bgp-one-off-defects` (owns the `op-queue-full` never-cleared row), `plan/release/validation/spec-doctor-coverage-7-bgp-plugins.md` (its AC-16, the A6 grants row beside A5 C27, is covered by AC-25 here: one check and one code, `doctor-bgp-route-server-not-attached`, for the route-server fast-path grant fault; child 7 adds no check and no code for it and moves no predicate) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show doctor` with a peer that never establishes | → | bus warning `doctor-bgp-session-stuck` through `recent-events`, fix drawn from the raise | `test/plugin/doctor-bgp-session-stuck.ci` |
| SSH commit repairing a family no loaded plugin decodes | → | peer establishes, receives IPv4 End-of-RIB and disappears from the held-peer finding | `test/plugin/doctor-bgp-peers-not-started.ci` |
| `ze doctor` on a config with an EBGP peer and no export policy | → | the existing `bgp-policy-absence` post-config check, its `doctor-bgp-rfc8212-no-policy` finding | `test/ui/doctor-bgp-rfc8212.ci` |
| `ze doctor` on a config with an incomplete peer | → | `bgp-peer-complete` post-config check | `test/ui/doctor-bgp-peer-incomplete.ci` |
| `show health` with a stuck peer | → | `bgp` health row, registered by the reactor, on `doctor-bgp-session-stuck` | `TestBGPHealthRowDegradesOnSessionStuck` |
| `./le arch doctor-coverage report` | → | BGP engine sites resolved against the check declarations the gate parses from source | `TestBGPEngineSitesCovered` |

## Acceptance Criteria

Every finding below is a `Diagnostic` with code, severity, a message that names the peer, group, family or process and the cause in plain words, and `Fix` holding the exact command alone. "Runtime" means the `bgp-runtime` check in `show doctor`; "local" means a post-config check in `ze doctor` and in the daemon's answer.

### Shared mechanisms

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The eleven reactor bus codes | each is raised under its doctor code (Data Flow map) through `RaiseWarningFix` or `RaiseErrorFix`, spelled once in the reactor's `doctor_codes.go` beside its existing codes, its metadata registered there through `diagnostic.Register` and the code through `diagnostic.RegisterEventCode`; `ze show diagnostic <code>` describes each; `recent-events` declares each; every census reader converted | none: the old spellings leave the tree (no-layering) |
| AC-2 | A stuck, flapping or EOR-late session | the `bgp` health row degrades; the reactor registers the row from its own `init()` over its constants, the only spelling of the three codes, and `bgp/plugin` registers it no more (fixes journal row `helper-bypassed-by-an-open-coded-copy`, 2026-11-10) | none |
| AC-3 | A BGP engine report-bus raise that names a fix | the `recent-events` row carries that fix; a raise with none keeps `show errors` or `show warnings`. The fix field and its rendering exist (`report.Issue.Fix`, `recentEventsDiagnostic`, proven by `TestRecentEventsRendersRaiseFix`); this AC proves it for the BGP raises | rows from producers outside BGP keep their fix as they raise it |
| AC-4 | Every reactor log line whose `code` attribute holds a NOTIFICATION or attribute code | the protocol value moves to `notify-code` or `attr-code`, and `code` holds the line's doctor code | none |
| AC-5 | The running reactor | publishes a value-type doctor snapshot (per-peer state, refusal record, watch states, listener set, cache occupancy) that `bgp-runtime` reads; with no reactor published the check answers nothing, the guard named in its comment (a configured BGP engine that never started is reported by the startup check of `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, by the A-2 of its section "Moved from the release specs") | none |
| AC-6 | A route refused, suppressed or skipped for a reason C23, C26, C31, C33, C40 or C43 names | a per-peer refusal record counts it by class and keeps the last reason and time; the refusal updates these details together and accepted routes incur no recorder work | none |

### Sessions (C1 to C7, C9, C11, C12, C36)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-7 | C1: a peer outside Established for five minutes | row `doctor-bgp-session-stuck` (warning) naming the peer and its FSM state; fix `ze show bgp peer <address> detail`, the raise's own fix | a peer held in idle-hold (C7) or administratively down is not stuck (existing `sessionHealth` rule) |
| AC-8 | C2: three Established drops in five minutes | row `doctor-bgp-session-flap` (warning) naming the peer and the drop count; fix `ze show bgp peer <address> detail` | none |
| AC-9 | C3: GR families still owing End-of-RIB past the restart time | row `doctor-bgp-eor-timeout` (warning) naming the peer and the pending families; fix `ze show bgp peer <address> detail` | none |
| AC-10 | C4: a NOTIFICATION sent or received, or a session dropped without one | recent-event row under `doctor-bgp-notification-sent`, `doctor-bgp-notification-received` or `doctor-bgp-session-dropped` with peer, code, subcode or reason, count and last time; fix `ze show bgp peer <address> detail` | none |
| AC-11 | C5: an OPEN refused for a bad peer AS or BGP Identifier | `recent-events` error row `doctor-bgp-open-connection-refused` (existing code and raise, `reportOpenConnectionRefusal`) naming the peer, the AS the peer sent and the configured AS (detail `advertised-as`, `configured-as`), the corrective action in its message and the fix `ze show bgp peer list` | the event records that connection only: a later Established session for the same address does not erase it, and the row reads no state of that session |
| AC-12 | C6: an OPEN validator cannot answer | `doctor-bgp-open-validation-unavailable` names the peer, connection, time, unanswered plugin and current peer state. The fix is `ze show plugin list`. A provisional OPEN can fail while the incumbent stays established. | none |
| AC-13 | C7: prefix warning threshold reached, maximum exceeded, peer held in idle-hold | rows `doctor-bgp-prefix-threshold` (warning) and `doctor-bgp-prefix-hold` (error) naming peer, family, count and limit; fix the `set bgp peer <name> session family <family> prefix maximum <n>` command, or for a hold the command that recreates the peer | none |
| AC-14 | C9: received count dropped over 50% in one UPDATE | recent-event row `doctor-bgp-route-count-anomaly` with before and after; fix `ze show bgp peer <address> detail` | tables under 100 prefixes are not judged (existing `minRouteCountAnomalyThreshold`) |
| AC-15 | C11: op queue at `behavior op-queue-size` | row `doctor-bgp-op-queue-full` (warning, the severity `Peer.raiseOpQueueFull` raises through `report.RaiseWarning`) naming peer and cap; fix `set bgp peer <name> behavior op-queue-size <n>` | the never-cleared warning is fixed by `spec-bgp-one-off-defects`; this AC does not respec it |
| AC-16 | C12: a configured family has no decoder when peers first start | `doctor-bgp-peers-not-started` names the refusal, every held peer and the applicable configuration repair. After the successful correction the reactor starts eligible peers and clears resolved findings. | A genuinely undeclared family still refuses the daemon configuration and identifies the unknown family. |
| AC-17 | C36: send hold timer expired (RFC 9687) | recent-event row `doctor-bgp-send-hold-expired` naming the peer; fix `ze show bgp peer <address> detail` | none |

### Config-derived (C8, C10, C13, C14, C21, C22, C25, C27)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-18 | C8: a family's `prefix ... updated` date over 180 days old | local row `doctor-bgp-prefix-stale` (warning) from `isPrefixDataStale`, naming peer, family and date; the daemon's bus warning carries the same code; fix the command that refreshes the limit data | none |
| AC-19 | C10: the two unrecognized-family Warns in `installedPrefixFamilies` and `prefixLimits` | unrecognised enabled families are rejected at parse time. A session created after plugin unregister enforces the accepted limit. Malformed in-memory settings log and raise `doctor-internal-defect` | none: reaching it is a Ze defect |
| AC-20 | C13: a missing remote AS, remote IP or local AS, or `ip dynamic` on a peer | `doctor-bgp-peer-incomplete` reports each gap and the editor command that fixes it. The log records the skipped peer at Error under that code. The daemon remains in service and an accepted correction can add the skipped peer. | none |
| AC-21 | C14: a dynamic group lacks a router ID or cannot construct an accepted member | Local doctor reports `doctor-bgp-dynamic-peer-refused` and `set bgp router-id <address>` for the missing ID. Runtime doctor names the group, count, latest error and repair. The accept path logs the refusal at Error. Ze remains in service. | none |
| AC-22 | C21: BFD on an EBGP peer with no authentication | local row `doctor-bgp-bfd-ebgp-no-auth` (warning) naming peer and profile; fix the BFD profile authentication command | an IBGP peer is not reported: RFC 5882 Section 10.2 names EBGP |
| AC-23 | C22: an EBGP peer or group with no import or export policy | the existing `bgp-policy-absence` check answers the local row `doctor-bgp-rfc8212-no-policy` (warning) per absence from `policyAbsencesFromTree`, message and fix from that one value, and a test pins it; `bgp-runtime` adds a row for a dynamic member whose OPEN decided EBGP, from `RFC8212Absences` on that member's settings; no second check declares the code | a dynamic group with no remote AS is judged at runtime only (`policyAbsencesFromTree` rule) |
| AC-24 | C25: default-originate whose filter is raw, a bad `plugin:filter` reference or does not compile; runtime refusal per peer and family | local row `doctor-bgp-default-originate-not-sent` (error) for the config shape; runtime row naming peer, family and refusal; fix names the filter reference to set | none |
| AC-25 | C27: an rs-fast-path peer lacks a required grant for its route server | Local doctor and the reactor warning name the peer, the relay and the missing `bgp:update` grant. Both judge the compiled delivery graph with the same predicates. The editor commands retain existing grants, account for inheritance and remove an explicit `none` where the new member belongs. | none |

### Listeners, watches and kernel state (C15, C16, C17, C19, C20b)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-26 | C15: a configured local address and port with no running listener | runtime row `doctor-bgp-listener-down` (error) naming address, port and the bind error; fix names the address to configure on an interface or the port to free | `connection local accept false` and `auto` are not listened on (`extractBGPListeners` rule) |
| AC-27 | C16: the address watch stopped | the worker publishes its status as `neighborWatch` does; runtime row `doctor-bgp-address-watch-stopped` (warning) with `addressWatchFix` as fix | none |
| AC-28 | C17: the neighbor watch stopped or its refresh failed | runtime row `doctor-bgp-neighbor-watch-stopped` (warning) from `Reactor.neighborWatch`; the unreadable table stays `doctor-bgp-neighbor-table` | none |
| AC-29 | C19: GTSM kernel state not published | the `publishGTSMKernelState` Warn carries `doctor-gtsm-kernel-state`; the gtsm check reports the missing state | none: covered by `gtsm-kernel-state` |
| AC-30 | C20b: BFD service absent, `EnsureSession` failed, BFD engine stopped; strict hold expiry | for the first three, runtime row `doctor-bgp-bfd-unavailable` naming peer and strictness (error for strict, warning otherwise); fix `ze show bfd sessions` or the applicable BFD configuration command. For the strict hold expiry, `recent-events` error row `doctor-bgp-bfd-wait-hold-expired` (existing code and raise, `reportBFDWaitHoldExpiry`) naming the peer and the wait, fix `ze show bfd sessions` | the hold expiry ends that connection only: `bgp-runtime` reports no standing row for it |

### Policy, origination and forwarding (C23, C24, C26, C28, C30 to C33, C35, C37, C38, C41 to C45, C47 to C50)

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-31 | C23: a filter errors, panics or returns unappliable changes | runtime row `doctor-bgp-filter-failing` (error) naming filter, peer, direction, count and `on-error` outcome; fix `show policy test` for the filter | none |
| AC-32 | C24: a filter with no compiled chain, or a dynamic chain naming an undefined filter | runtime row `doctor-bgp-filter-not-compiled` (error) naming peer, direction and filter; fix the `set policy` or `delete` command | a literal undefined name stays `doctor-config-reference` (local) |
| AC-33 | C26: the compiled bus graph refuses an UPDATE from a process to a peer | Runtime row `doctor-bgp-send-refused` names the process, peer and count. Its editor command repairs the sending endpoint’s or receiving peer’s actual restricting grant for `bgp:update`, preserving other grants. | none |
| AC-34 | C28: plugins not ready, startup or API timeout, peer-up barrier timed out | runtime row `doctor-bgp-plugins-not-ready` (error) naming the plugin and the peers whose EOR was sent without its routes. The fix is `ze show plugin list` | none |
| AC-35 | C30: a configured family not negotiated | runtime row `doctor-bgp-family-not-negotiated` (warning) naming peer and family; fix names the family the peer must enable or the `delete` of it here | a family in `ignore-mismatch` is still reported, as a warning |
| AC-36 | C31: an originated route not sent or not withdrawn | runtime row `doctor-bgp-route-not-sent` naming peer, count by reason (next hop, build, size) and last reason; fix names the next-hop or route command | none |
| AC-37 | C32: a redistributed route reached no peer or `update-route` failed | `recent-events` error row `doctor-bgp-redistribution` (existing code, `BGPConsumer.reportFailure`) naming the operation, family, prefix, peer and cause, fix `ze show bgp peer list`; the no-peer outcome raises it through `reportFailure` as the seven failure sites do | a retained loser raises nothing (`TestBGPConsumerRetainedResultIsNotNoPeerFailure`); a later success does not erase another operation's incident |
| AC-38 | C33: a forwarded route suppressed toward a destination | runtime row `doctor-bgp-forward-suppressed` naming destination, count by reason and last reason | none |
| AC-39 | C35: a congested destination (write failures, overflow, forced teardown) | runtime row `doctor-bgp-peer-congested` naming peer and overflow depth | none |
| AC-40 | C37: session reads paused at the read buffer budget | runtime row `doctor-bgp-read-paused` naming the starved sessions and the budget | none |
| AC-41 | C38: recent-UPDATE cache over its soft limit, entries force-evicted, a consumer not acking | runtime row `doctor-bgp-cache-pressure` naming entries, limit and the plugin with pending acks | none |
| AC-42 | C40: malformed UPDATEs from a peer | counters per peer and RFC 7606 action; one recent-event row `doctor-bgp-malformed-from-peer` per (peer, action) per session; runtime row with the counts | none |
| AC-43 | C41: PATHS-LIMIT negotiated for a family no decoder counts | runtime row `doctor-bgp-paths-limit-unenforced` naming peer and family | none |
| AC-44 | C42: routes withdrawn for AS_SET (RFC 9774 Section 3) | runtime row `doctor-bgp-as-set-withdrawn` naming peer and count; fix `set bgp peer <name> session as-set accept` | none |
| AC-45 | C43: an AS-path edit skipped | runtime row `doctor-bgp-aspath-edit-skipped` naming peer, edit and count | none |
| AC-46 | C44: encoding context registry exhausted | runtime row `doctor-bgp-context-exhausted` (error) naming each peer whose receive or send encoding context holds an unset ID, and the registry occupancy; the supervisor-appropriate daemon restart command recreates the exhausted registry (A-6) | none |
| AC-47 | C45: reload failed, rollback error, filter insertions not placed, import invalidation hold expired | runtime row `doctor-bgp-config-not-in-effect` (error) naming what is not in effect; fix `show config diff` then `commit` | none |
| AC-48 | C46: startup cannot read or consume the GR marker, or a daemon restart, host reboot or full-store restore cannot write it | Startup failures raise `doctor-bgp-gr-marker`. A marker write failure reaches the requesting operator before any success acknowledgement. A valid restore snapshot reaches marker preparation only after staging checks succeed. On success the transport releases teardown after the response. Reserve the marker storage in advance. If the host cannot establish the reservation, doctor reports `doctor-bgp-gr-marker` with the storage error and an operator command. A failed durable write keeps the daemon serving and rejects any pending restore (C-3). | A daemon without an active BGP marker writer uses its existing lifecycle action. |
| AC-49 | C47: capture not running for a configured peer | runtime row `doctor-bgp-capture-stopped` naming peer and error | the directory stays `doctor-bgp-capture-directory`, and so does a capture that cannot open its file at start, which `reportCaptureStartFailure` already raises |
| AC-50 | C48: no provider for `request bgp rib recovery`, or its owner cannot receive the source peer’s UPDATEs | `doctor-bgp-recovery-owner-missing` names the source peer and the cause. Doctor gives the editor command to configure the recovery provider when absent. For an existing provider it gives the command for the missing delivery grant on the actual source-to-owner path. | none |
| AC-51 | C49: a plugin does not receive BGP events | `recent-events` error row `doctor-bgp-plugin-events-undelivered` (existing code, raised at six sites today) for the per-process event write failure of `server/events.go`, raised with `RaiseErrorFixOnce` and naming the process, fix `ze show plugin list`; its log line carries the code | the six existing raises keep their subjects and fix; the raise is rate-bounded like theirs |

AC-52 (C50) moved to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md`, section "Moved from the release specs", by the ruling in `ai/META-DECISIONS.md`, "Goal and scope".

### Not problem classes, and coverage

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-53 | The 28 distinct surviving invariant logs and all six recovered-panic logs from the audit | each carries `doctor-internal-defect` | Seven historical entries were consolidated, retired or reclassified as listed below. |
| AC-54 | The five original ending-session logs and three now classified as session outcomes | `Peer.sendInitialRoutes`, `Peer.runQueuedTeardown`, `reactorAPIAdapter.ForwardUpdate`, `forwardUpdates` and `relayRoutesToPeers`, `Session.logFSMEvent`, `Session.handleNotification` and `Session.finishRawWrite` carry `doctor-bgp-session-dropped` | `finishRawWrite` reports retirement after caller-framed opaque bytes, and AC-57 separately covers the shutdown notification budget. |
| AC-55 | The 3 plugin-misuse refusals | each carries `doctor-plugin-request-refused` | none |
| AC-56 | The 5 policy dry-run lines and the signal status dump | each moves to Info, because the command answer itself shows its content | none: no state stays degraded |
| AC-57 | The shutdown NOTIFICATION budget line, the 2 stop-cleanup lines, the le-only fault injection line | carry `doctor-bgp-session-dropped`, `doctor-plugin-stop-cleanup-late` and `doctor-internal-defect` | none |
| AC-58 | C18 and C20a lines | the md5 Warn carries `doctor-bgp-md5`; the strict-BFD lines carry `doctor-bgp-bfd-strict-without-engine` | none |
| AC-59 | `./le arch doctor-coverage report` after all phases | all engine logs, report raises and doctor findings under `internal/component/bgp` except `plugins/` have coverage. The three reasons for a degraded BGP health row reach `show doctor` through the existing `recent-events` runtime check, each with its fix | the C50 SDK-run failure line of `internal/component/bgp/plugin/register.go` ("bgp plugin failed") stays uncovered through the first release: its code moved with AC-52 to `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` by the ruling in `ai/META-DECISIONS.md`, "Goal and scope" |
| AC-60 | AC-9 of the parent (checks reading daemon state outside runtime) | the audit found none in this area; the eight existing config-phase checks (`bgp-policy-absence`, `bgp-peer-config`, `bgp-md5`, `bgp-capture-directory`, `bgp-bfd-strict-engine`, `bgp-filter-references`, `bgp-neighbor-table`, `bgp-transport-scopes`) read config, platform, filesystem, the host neighbor table or the host interfaces, each named in Current Behavior; the reactor's one existing `runtime` check, `bgp-source-receipt-issuer`, reads daemon state in the `runtime` phase | none |
| AC-61 | Every check above | its unit test asserts a non-empty `Fix` naming a `ze` command or a `set`/`delete` path, and goes red when the detection is removed | none |

Of the 35 original invariant entries, fatal initialization in `message.registerNLRISyntax` now panics. `announceAttrs.emit` reports an unindexable input as `doctor-bgp-route-not-sent`. `reactorAPIAdapter.forwardUpdates` reports cache expiry to its caller and records `doctor-bgp-forward-suppressed` for the destination. The two branches that inspect an invalid frame length share `observedBGPWriter.invalidFrame`, which keeps the internal-defect code for Ze-owned framing. Three producers, `Session.finishRawWrite`, `Session.logFSMEvent` and `Session.handleNotification`, report the session outcomes under AC-54. `TestBGPEngineSitesCovered` still checks every active engine producer in AC-59.
| AC-62 | A successful commit changes effective neighbour settings, directly or by inheritance | Retry every affected neighbour when its TCP settings, negotiated capabilities, encoding or another session-defining property requires re-establishment. An established neighbour that can apply its change live keeps its session. Corrections also work when Ze started from stdin and when another peer remains invalid. | none |
| AC-63 | A candidate is still pending, a commit is rejected, or compensation cannot fully restore the previous configuration | A tentative peer stays held. An older completion cannot start a newer candidate. Following successful restoration and publication the reactor re-evaluates the actual running definitions. | none |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestBGPReportCodesAreDoctorCodes` | `internal/component/bgp/reactor/session_health_test.go` | AC-1 | |
| `TestBGPHealthRowDegradesOnSessionStuck` | `internal/component/bgp/reactor/session_health_test.go` | AC-2 | |
| `TestBGPRaiseCarriesFix` (one BGP raise with its fix, through `recentEventsDiagnostic`) | `internal/component/bgp/reactor/session_health_test.go` | AC-3 | |
| `TestBGPEngineSitesCovered`, `TestHandleNotificationLogsWarn`, `TestSendNotificationLogsCodeName`, `TestReceivedNotificationWaitFailureStillCloses` | `internal/le/arch/doctorcoverage/check_test.go`, `internal/component/bgp/reactor/session_notification_warn_test.go`, `session_write_notify_log_test.go`, `deliveryordering_test.go` | AC-4 | The census resolves the doctor code. The log tests pin the separate NOTIFICATION keys. |
| `TestBGPRuntimeCheckReadsPublishedReactor`, `TestBGPRuntimeCheckNoReactorAnswersNothing` | `internal/component/bgp/reactor/doctor_runtime_test.go` | AC-5, A-1 | |
| `TestPeerRefusalRecordCountsByClass` | `internal/component/bgp/reactor/doctor_refusals_test.go` | AC-6 | |
| `TestOpenConnectionRefusalDiagnostic`, `TestOpenConnectionRefusalDiagnosticSurvivesUnsentNotification`, `TestBFDWaitHoldExpiryDiagnostic`, `TestSessionProblemDiagnosticRegistration` (existing, kept green) | `internal/component/bgp/reactor/session_problem_diagnostic_test.go` | AC-11, AC-30 (strict hold expiry) | |
| `TestBGPConsumerFailureReachesOwningReportBus`, `TestBGPConsumerRetainedResultIsNotNoPeerFailure`, `TestBGPConsumerNoPeerRaisesRedistribution` | `internal/component/bgp/redistribute/` | AC-37 | Passed with the race detector. |
| `TestOnEORReceivedReportsEventBusEmitFailure` (existing), and a new `TestOnMessageReceivedWriteFailureReportsUndelivered` | `internal/component/bgp/server/` | AC-51 | |
| `TestBGPRuntimeOpenValidationUnavailable`, `TestBGPRuntimePeersNotStarted` | `internal/component/bgp/reactor/doctor_runtime_test.go` | AC-12, AC-16 | |
| `TestAcceptedCorrectionStartsOnlyRepairedPeers`, `TestAcceptedCorrectionDistinguishesMaterialSettings`, `TestAcceptedDynamicCorrectionStartsWaitingMembers` | `internal/component/bgp/reactor/doctor_runtime_test.go` | AC-62 | passed |
| `TestRefusedPeerStartFirstAttachment`, `TestRefusedPeerStartFailedCompensation` | `internal/component/bgp/reactor/doctor_runtime_test.go` | AC-63 | passed |
| `TestPrefixLimitUnknownFamilyRefusedAtParse` | `internal/component/bgp/reactor/config_test.go` | AC-19, A-5 | |
| `TestDoctorBGPPrefixStale`, `TestDoctorBGPPeerIncomplete`, `TestDoctorBGPDynamicGroupNoRouterID`, `TestDoctorBGPBFDEBGPNoAuth`, `TestDoctorBGPDefaultOriginateShape`, `TestDoctorBGPRouteServerAttach` | `internal/component/bgp/config/config_findings_doctor_test.go` | AC-18, AC-20 to AC-22, AC-24, AC-25 | passed |
| `TestDoctorBGPRFC8212` (the existing `bgp-policy-absence` check's EBGP finding, beside its existing tests) | `internal/component/bgp/config/policy_absence_doctor_test.go` | AC-23 | |
| `TestBGPRuntimeOmitsSubjectTheConfigHalfReports` (C8 with and without the tree) | `internal/component/bgp/reactor/doctor_runtime_config_test.go` | R-6, R-1 | |
| `TestDynamicPeerRefusalLoggedAtError` | `internal/component/bgp/reactor/doctor_config_findings_test.go` | AC-21 | |
| `TestCheckRequiredFieldsLogsAtError` | `internal/component/bgp/config/config_findings_doctor_test.go` | AC-20 | passed |
| `TestBGPRuntimeListenerDown`, `TestBGPRuntimeAddressWatchStopped`, `TestBGPRuntimeNeighborWatchStopped`, `TestBGPRuntimeBFDUnavailable` | `internal/component/bgp/reactor/doctor_runtime_test.go` | AC-26 to AC-30 | |
| `TestBGPRuntimeFilterFailing` and one test per AC-32 to AC-50 class except AC-37, named `TestBGPRuntime<Class>` | `internal/component/bgp/reactor/doctor_runtime_test.go` | AC-31 to AC-50 except AC-37 | |
| `TestBGPEngineSitesCovered` | `internal/le/arch/doctorcoverage/check_test.go` (over the real BGP engine tree) | AC-53 to AC-59 | passed in the scoped race run |
| `TestGRMarkerReservedPublication`, `TestGRMarkerReservedCrash` | `internal/component/config/storage/` | AC-48: successive publications exchange the same two allocated inodes at fixed size. A deliberate byte change after publication or consumption leaves the active record invalid and grants no restart on reopen. See the storage suite for read-only, store identity, expiry and failed-barrier controls. | Storage race package passed. Actual power-loss durability remains unverified. |
| `TestGRMarkerFailedWriteRecovers` | `internal/component/config/storage/gr_marker_write_test.go` | AC-48: fail the actual staging write with `EIO` after a partial write. Confirm the failure grants no restart, normal storage writes still work, a retry succeeds, and the grant is consumed exactly once across reopen. | Failed before writer wiring and passed afterward. |
| `TestFullRestoreGRMarkerAdmission`, `TestRestartGRMarkerAdmission` | `internal/component/config/storage/cli/`, `internal/component/plugin/server/` | AC-48: lifecycle preparation failures reach the caller, failed response completion leaves the daemon running, and rejected restore discards its stage. Keep the failed-restore-staging, concurrent request, cancellation and BGP-absent controls. | Passed in the scoped race run with the pending YANG migration overlay. |
| `TestRestartMarkerStagingWriteFailureThroughDispatch` | `internal/component/config/storage/restart_dispatch_test.go` | AC-48: inject `EIO` after a partial staging-file write through the normal restart, reboot and full-restore dispatcher. The error reaches the caller, response completion cannot trigger teardown, backup still works and a rejected restore leaves no pending stage. Retry succeeds, teardown follows response completion, and the reopened store consumes the grant exactly once. | All three cases passed in the scoped race run with the pending YANG migration overlay. |
| Evidence needed for a filesystem capacity or power-loss guarantee | Isolated private ext4 filesystem or Ze guest with a disposable ext4 volume | Allocate both names while space is available, fill the volume to zero free blocks, confirm an ordinary allocation fails, then write, sync, exchange, sync the parent, reopen and consume exactly once. To establish crash durability, interrupt publication and consumption and remount in a way that can lose unsynced operations. | Both properties are unverified. Thomas selected the injected write failure for this spec's recovery test. |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| prefix data age | 0..180 days fresh | 180 days | N/A | 181 days reports AC-18 |
| route-count drop | over 50% at 100 or more prefixes | 50% | 99 prefixes not judged | 51% reports AC-14 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `doctor-bgp-session-stuck` | `test/plugin/doctor-bgp-session-stuck.ci` | operator runs `show doctor` on a daemon whose peer never answers and reads the stuck row with its fix | passed under load and in the live suite |
| `doctor-bgp-peers-not-started` | `test/plugin/doctor-bgp-peers-not-started.ci` | Via SSH, the operator removes an encode-only family and commits IPv4 unicast. The mock peer establishes and receives End-of-RIB. `show doctor` clears the finding. | passed, including the publication and detection breaks |
| `doctor-bgp-cold-family` | `test/plugin/doctor-bgp-cold-family.ci` | The initial configuration refers to a family declared by an encoder in a later startup tier. Doctor identifies the missing decoder and both held peers. An SSH correction leads to Established, IPv4 End-of-RIB and a cleared finding. | passed under load and in the live suite |
| `doctor-bgp-cold-family-unknown` | `test/plugin/doctor-bgp-cold-family-unknown.ci` | With the same external encoder present, a peer with a genuinely unknown family causes a boot refusal that names the unknown family. Ze exits without announcing readiness. | passed under load and in the live suite |
| `update-text-announce-without-next-hop-refused` | `test/plugin/update-text-announce-without-next-hop-refused.ci` | A missing next hop produces the shared retry command in the operator-facing error. | passed under load and in the live suite |
| `prefix-teardown-holds-peer-down` | `test/plugin/prefix-teardown-holds-peer-down.ci` | A live peer sends two prefixes against a maximum of one. The fixture verifies the RFC 4486 Cease payload and the hold log. | passed with the fresh daemon |
| `prefix-teardown-reconnect-backoff`, `dynamic-peer-negotiates-configured-families` | `test/plugin/` | Preserve the configured reconnect path and the dynamic peer's configured family negotiation. | passed with the fresh daemon |
| `doctor-bgp-rfc8212` | `test/ui/doctor-bgp-rfc8212.ci` | operator runs `ze doctor` on a config with an EBGP peer and no export policy | |
| `doctor-bgp-peer-incomplete` | `test/ui/doctor-bgp-peer-incomplete.ci` | operator runs `ze doctor` on a peer with no remote AS | |
| `errors-received-show`, `errors-sent-show`, `reload-prefix-updated-clears-stale` | the existing `.ci` files of the census | the renamed codes appear in `show errors` and `show warnings` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| Accepted peer correction | `test/plugin/doctor-bgp-peers-not-started.ci` | scripted BGP speaker | Checks the negotiated session with an IPv4 End-of-RIB. Reload also covers a negotiated capability change and a proven harmless change. | passed |

## Subsystems changed
- `internal/component/bgp/reactor/` - the eleven bus codes renamed and spelled with every new reactor code beside the existing ones, their metadata and event-code registrations; the raises moved to their `*Fix` forms; the `bgp` health row registered here; the `bgp-runtime` check, the snapshot it reads and the per-peer refusal record; the route-server grant walk split from the peer; every Warn/Error line's `code`, and the 11 `code` attribute collisions renamed (Changed-Wire Census); the dynamic peer refusal logged at Error and counted
- `internal/component/bgp/config/` - the new post-config checks and the codes only they emit; the incomplete peer line logged at Error; `bgp-policy-absence` keeps C22's local half
- `internal/component/bgp/plugin/` - the health row registration leaves; the start-refusal line carries its code (the SDK-run line's code moved with AC-52)
- `internal/component/bgp/server/` - C6 lines and records; the C49 event write failure logged and raised under the existing `doctor-bgp-plugin-events-undelivered`
- `internal/component/bgp/redistribute/` - C32: the no-peer outcome raised through `reportFailure` under the existing `doctor-bgp-redistribution`
- `internal/component/bgp/policychain/` - the C23 line code
- `internal/component/bgp/rib/` - the C31 line codes
- `internal/component/bgp/message/` - report which updates in a partially written group could not be sent
- `internal/component/bgp/yang/` - the schema and range test for live peer and group queue sizing
- `cmd/ze/` - install the BGP restart hook in the main daemon launcher
- `cmd/ze/hub/` - graceful restart preparation and post-response teardown in the daemon
- `internal/component/bgp/grmarker/` - marker expiry and BGP restart semantics at the storage reservation boundary
- `internal/component/gtsm/` - share the owning kernel-state diagnostic code with the BGP publication warning
- `internal/component/config/storage/` - own and consume the fixed-size host restart reservation, invalidate it on store creation/replacement, and prepare the authorized marker after restore staging and before acceptance
- `internal/component/config/storage/cli/` - report the result on the full-store restore request
- `internal/component/config/infra/` - carry the marker writer’s result to the caller
- `internal/component/bgp/types/` - the effective remote port shared by operation planning and the reactor
- `internal/component/config/transaction/` - the coordinator records whether rollback restored the running configuration
- `internal/component/config/` - resolve a declared external family during offline configuration validation
- `internal/component/plugin/process/` - hold and publish the configuration-time family identity while a plugin waits for its startup tier
- `internal/component/plugin/registry/` - expose the held family lookup through the existing plugin server contract
- `internal/component/plugin/server/` - native configuration preparation and final publication, restoration outcomes, and the complete candidate for a fileless reactor
- `internal/core/bgp/configop/` - classify why a configuration operation could not send its BGP updates
- `internal/core/ipc/yang/` - document when the restart and reboot transports accept a request
- `internal/core/statestore/` - verify that the retired GR marker key cannot pass the public state permissions check
- `pkg/zefs/` - retire the restorable GR marker key from the registered state keys
- `internal/test/fixture/` - the fixtures that read a renamed bus code from a running daemon (Changed-Wire Census)
- `internal/le/site/terminaldemo/` - the terminal demo validation that reads `prefix-stale` and `notification-sent` from a running daemon (Changed-Wire Census)
- `internal/le/arch/doctorcoverage/` - `TestBGPEngineSitesCovered` over the real BGP engine tree

The pages the change makes wrong are named by the Documentation Update Checklist below, and the functional tests by the Test Plan.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Peer and group `behavior op-queue-size` in `internal/component/bgp/yang/ze-bgp-conf.yang`. The existing lifecycle RPC descriptions document marker preparation and response ordering. |
| YANG validation constraints | Yes | The BGP queue setting has a tested numeric range. |
| YANG custom validators | N-A | The schema enforces the range. |
| CLI commands/flags | No | none added |
| CLI grammar (keyword before value) | N-A | none added |
| Editor autocomplete | Yes | The queue-size leaf enters completion through the BGP schema. |
| Functional test for new RPC/API | Yes | the four `.ci` files above over `show doctor` and `ze doctor` |
| Pipe completeness | No | `show doctor` pipes unchanged |
| Env var registration | N-A | none |
| Doctor check for runtime dependencies | Yes | this spec is the BGP engine's doctor coverage |
| Prometheus counters/metrics | No | the refusal record is doctor state; existing metrics unchanged |
| BGP family surface (new SAFI / capability / attribute) | N-A | none |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/system-readiness.md` describes the local and live BGP findings. |
| 2 | Config syntax changed? | Yes | `internal/component/bgp/yang/ze-bgp-conf.yang` and `docs/guide/configuration.md`: peer and group `behavior op-queue-size`, including its range and default behavior |
| 3 | CLI command added/changed? | Yes | `docs/architecture/api/commands.md`, `docs/guide/command-reference.md` and `internal/core/ipc/yang/ze-system-cmd.yang`: marker preparation comes before accepting the lifecycle request, and response completion precedes teardown |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: `show warnings`/`show errors` codes renamed and shared lifecycle acceptance order updated. `internal/core/ipc/yang/ze-system-api.yang` describes restart and reboot admission and response ordering. |
| 5 | Plugin added/changed? | No | none |
| 6 | Has a user guide page? | Yes | `docs/guide/health-checks.md`, `docs/guide/operational-reports.md`, `docs/guide/bgp-peering.md` |
| 7 | Wire format changed? | No | none |
| 8 | Plugin SDK/protocol changed? | No | none |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | P5 refreshed the RFC 4271 MED-ingress discrimination record. The RFC 4724 lifecycle fixtures exercise the existing Restart State rule through the local marker. The RFC 8212 policy and RFC 5882 authentication advice is reported as before. |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/storage-backends.md`: marker ownership, reservation, publication, recovery, and the filesystem evidence supporting any capacity claim |
| 13 | Route metadata keys added/changed? | No | none |
| 14 | Prometheus counters added/changed? | No | none |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | none |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/features/ai-first.md` shows `doctorCheckBGPPeerComplete`'s BGP remedy. `docs/guide/bgp-policy.md` covers the RFC 8212 warning. `docs/architecture/doctor-and-health-checks.md` covers address watch state, queue warnings and route refusals. The GTSM failure log gains a code with the existing kernel behavior. The BGP RIB build logs gain codes with the existing wire storage. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | the doc hits of the census show the old codes |

## Design presentation

### What changes

`ze doctor` and `show doctor` on every daemon surface report every problem class of the BGP engine with its cause and the command that fixes it. Config-tree classes are new `post-config` checks in `bgp/config` beside the existing ones, and C22's is the existing `bgp-policy-absence`; live classes are one `runtime` check, `bgp-runtime`, registered by the reactor as it registers `bgp-source-receipt-issuer`, over a snapshot of its own state and a per-peer refusal record for the classes that keep no counter today, and it uses the tree doctor read to leave a config-phase half's subject to that half; bus-held classes are `recent-events` rows that draw the fix the raise already can carry. The eleven report-bus codes the reactor raises are renamed to `doctor-bgp-*` codes spelled in the reactor's `doctor_codes.go` beside the seven of this spec's codes it already owns, registered as event codes, raised through `RaiseWarningFix`/`RaiseErrorFix`, and the reactor registers the `bgp` health row over those constants. Every Warn and Error line of the engine names its class's doctor code, and the dynamic peer build failure at accept, like the incomplete peer line, is an Error, the accept failure counted.

### Before and after

1. A peer that never establishes (C1, AC-1). Before: `show warnings` lists `session-stuck` and the `recent-events` row's fix is `show warnings`. After: the warning is `doctor-bgp-session-stuck`, `ze show diagnostic doctor-bgp-session-stuck` explains it, and the row draws the fix the raise carries.
2. An OPEN refused because a `validate-open` plugin cannot be asked (C6, AC-12). Before: a Warn line only. After: `show doctor` shows `doctor-bgp-open-validation-unavailable` naming the unanswered plugin, peer and connection, with the fix `ze show plugin list`.
3. A dynamic group whose members cannot be built (C14, AC-21). Before: the accept path logs the failure at Debug and drops the connection. After: the line is an Error, `ze doctor` reports `doctor-bgp-dynamic-peer-refused` naming the group and the missing router-id with fix `set bgp router-id <address>`, and the runtime row counts the refusals per group.
4. A prefix-limit date over 180 days old (C8, AC-18). Before: only the daemon's bus warning `prefix-stale`. After: `ze doctor config <file>` reports `doctor-bgp-prefix-stale` before a start, and the daemon's warning carries the same code.
5. An operator corrects a peer that BGP held at startup. A successful commit retries each neighbour whose effective settings need a new session. A pending or rejected candidate cannot start the peer. A description edit on another established neighbour leaves that session up.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `bgp-runtime` reports the bus-held classes again from reactor state | one row per problem; the bus already holds the state and its lifetime |
| One check per class | one snapshot read per `show doctor`; classes stay separate rows and codes |
| A bus raise per refused route for the counter-less classes | a route-rate raise would flood the bounded ring and cost the hot path |
| Code spellings in `internal/core/diagnostic/codes.go` | since f4a0df7781 that file holds only `config-*`, core TLS and cross-cutting codes; a feature's codes live in its owning package, and the reactor already spells its own |
| Keep the `bgp` health row in `bgp/plugin` and spell the three codes there too | two spellings of one code, the defect journal row `helper-bypassed-by-an-open-coded-copy` records; `bgp/plugin` cannot import the reactor, so the owner of the codes registers the row |
| `bgp-runtime` declares every bus code | `recent-events` leaves to a runtime check each active warning whose code it declares (`ownedCodes`), so the warnings would vanish from `show doctor`; the codes are event codes instead (R-1) |
| A new `bgp-rfc8212` post-config check | `bgp-policy-absence` already declares `doctor-bgp-rfc8212-no-policy` and answers each absence from the walk `ze config validate` uses; a second check would report each absence twice |
| A route field on `DoctorCheckContext` to keep a local half off the daemon route (R-6) | the runtime phase already hands a runtime check the tree the config phase judged, for exactly this agreement ("The runtime phase: checks only the daemon runs") |
| Register the eleven bus codes under their old names | the renamed codes follow the `doctor-bgp-*` convention every BGP doctor code uses (Design Insights) |
| Overwrite two slots in a single active marker file | Named regular files use atomic rename for publication. Internal slots change the bytes behind the active name in place. |

### Documents departed from

None.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | How does Ze handle an incomplete peer, undecodable family or unbuildable dynamic group? | Report affected peers or hold Ze out of service | Thomas chose to report the peer problem on 2026-12-01. |
| C-2 | What happens when a commit corrects a held peer or changes established neighbours? | Retry affected neighbours on publication or require an operator restart | Thomas chose automatic retry on 2026-12-01 for every neighbour whose capabilities, message encoding, connection settings or other effective definition require re-establishment. |
| C-3 | Prevent a full disk from defeating a graceful restart and handle a failed durable write. | Reserve physical space for publication. If publication fails, return the error, keep Ze and its peers running, and discard any unaccepted restore. | Thomas agreed on 2026-12-01 and later asked for an injected write failure to exercise recovery. See `plan/records/ruling-bgp-graceful-restart-marker.md`. |
| C-4 | Concurrent callers can refuse a route for the same neighbour. | Keep an exact count and update the latest reason and time together in bounded state on refusals. Accepted routes incur no work for the recorder. | Thomas chose “Keep the exact count, reason, and time” on 2026-12-01. See `plan/records/ruling-bgp-route-refusal-accounting.md`. |
| C-5 | What BGP-related data belongs to configuration recovery? | A recoverable configuration needs the external data its filters enforce, including IRR prefix datasets and the last-good DNS addresses used by firewall domain groups. Neighbours establish fresh sessions. A graceful-restart marker belongs to a specific local restart. | Thomas clarified on 2026-12-01 that protocol state cannot be restored and a reloadable configuration needs its filtering inputs. C-6 settles where the local marker lives. |
| C-6 | Where does the BGP graceful-restart marker live? | A host-local record the storage owner keeps beside `database.lock`, outside the tree that full-store recovery replaces, or a key in the state store | Thomas chose “Keep it beside the database (Recommended)” on 2026-12-01. The storage owner implements that choice, and the system and core doors document it. A backup never arms another router. See `plan/records/ruling-bgp-graceful-restart-marker.md`. |

RFC 4724 §3 defines the Restart State bit as a statement by the restarting speaker. [RFC4724-4.1-4](../../../rfc/short/rfc4724.md) requires that speaker to set the bit in the OPEN when re-establishing a session. Ze consumes an unexpired local grant for the current database before it sets the bit. The grant is bound to the database device and inode. A changed identity starts cold. Forwarding preservation is checked separately.

`request data backup` copies stored keys. A full restore brings back saved IRR datasets, the pointers identifying the enforced lists, and stored firewall DNS answers. Older archives can contain `meta/bgp/gr-marker` from when it was a store key. The current live owner ignores that value as restart permission. Its host-local record never travels with a backup. The [configuration restore fix](../fixes/spec-config-restore-filter-inputs.md) covers how a config-only restore of a configuration naming an AS-SET restores the prefix list the source router enforced.

## Implementation Steps

Each phase is one agent of about 60 tool calls. Agents edit only; every test runs in the main thread, `./le job run label <label> command go test -tags ze_bgp <package>`.

| Phase | Owns | Covers | Depends on |
|-------|------|--------|------------|
| P1 codes and bus | the reactor's codes, the eleven renames with a fix on each raise and their event-code registrations, the health row moved to the reactor, the census readers, the `bgp-runtime` skeleton | AC-1 to AC-4, AC-7 to AC-11, AC-13 to AC-15, AC-17, `test/plugin/doctor-bgp-session-stuck.ci` | - (the fix field, its rendering and the event-code registration exist) |
| P2 runtime snapshot | the `bgp-runtime` check and its snapshot, the tree agreement of R-6, C6, C12 and selective recovery after configuration publication | AC-5, AC-12, AC-16, AC-62, AC-63 | P1 |
| P3 local checks | `bgp/config` checks for C8, C13, C14, C21, C25, C27, the C22 test of `bgp-policy-absence`, the route-server grant walk split (A-7); the dynamic accept and incomplete peer lines at Error | AC-18, AC-20 to AC-25, the two `test/ui` files | P1 |
| P4 watches and listeners | C15, C16, C17, C19, C20b, C28, C30, C37, C38, C41, C44, C47, C48 | AC-26 to AC-30, AC-34, AC-35, AC-40, AC-41, AC-43, AC-46, AC-49, AC-50 | P2 |
| P5 refusal record | the per-peer refusal record; C23, C24, C26, C31, C32, C33, C35, C36, C40, C42, C43, C45, C46, C49 | AC-6, AC-31 to AC-33, AC-36 to AC-39, AC-42, AC-44, AC-45, AC-47, AC-48, AC-51 | P2 |
| P6 remaining lines | the not-problem groups, `code` collisions, C10, C18, C20a lines, docs | AC-19, AC-53 to AC-61 | P1 to P5 |

1. **Phase: Wiring** -- P1: codes, bus renames, the `bgp-runtime` registration, the stuck `.ci`
   - Tests: `TestBGPReportCodesAreDoctorCodes`, `TestBGPHealthRowDegradesOnSessionStuck`, `TestBGPRaiseCarriesFix`
   - Verify: the `.ci` red against the old code, green after
2. **Phase: P2 to P6** -- as the table above, each test written first and seen red

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | every class of the Data Flow map has a check that declares its code and a test |
| Correctness | `bgp-runtime` reads `ctx.Tree` only to omit a subject a config-phase half reported from it (R-6), never as what the daemon runs; no local check reads reactor state; a bus code is reported once and never hidden (R-1) |
| Naming | every code starts `doctor-bgp-` or is a cross-cutting canonical code; kebab-case log keys |
| Data flow | the doctor component names no BGP symbol; the health row and the reactor share one declaration |
| Rule: user-facing-errors | every finding names the peer or group and the cause; the fix is a command alone |
| Rule: performance | check concurrent refusals for an exact count and paired reason and timestamp. Successful routes acquire no recorder lock |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| BGP engine fully covered | `./le arch doctor-coverage report` shows every site in the area covered |
| Renamed codes | grep for each old code returns only unrelated words |
| New checks | `ze show diagnostic <code>` for each code |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Information exposure | a finding never carries an MD5 password, a BFD key, or route content beyond prefix counts |
| Authorization | `show doctor` stays behind authz |
| Resource exhaustion | the refusal record is bounded per peer and class; bus raises are per session, not per route (R-5) |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A site's code cannot be resolved statically | name it with a constant from `codes.go` |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Implementation progress, 2026-12-01

Phase 1 landed in `064c99f944`. Suppressing the stuck-peer fix made its daemon test fail. `TestBGPReportCodesAreDoctorCodes` independently proves registration because the warnings bus also renders unregistered active warnings.

The initial phase 2 and 3 files reached main in `33552c0deb`. Commit `cc4e16aa4e` fixed the route-server and RFC 8212 test fixtures, completed the saved-tree and live findings, and implemented selective recovery on an accepted configuration. Route-server fixes preserve restricted permissions. BFD suggestions create a complete authentication profile and attach it to the peer. Dynamic OPEN failures, prefix staleness and default-originate failures use current daemon evidence. An unanswered provisional OPEN records its own connection while the incumbent can stay established.

The two UI tests and the live held-peer test each passed 80 stress runs before promotion. The held-peer test separately failed when detection was disabled and when the publication callback was disabled. All 19 runtime test mutations, the seven configuration mutations and the five publication mutations distinguished their intended failure. The focused race tests passed in the reactor and plugin server. The existing reload tests passed for rollback, router ID, a changed negotiated capability and a harmless unadvertised capability. The doctor coverage check passed for this change, and the documentation source index resolved its anchors.

The dated handover identified `TestRefreshForwardedRouteKeepsRailOrder`, `TestOriginRuntimeEndedProducerKeepsOnlyOriginalWire`, `TestRunChecksExecutesRegisteredPluginCheck`, `TestToolFixturesReachTheirProducer`, `TestRulesFixtureRootAliasesReachOnlyOwnedTree`, `TestPluginObserversWaitForTheScriptedPeer`, terminaldemo PTY READY timeouts and `TestShowcaseBaseTreeAcceptsActualBaseline`. The full reactor also exposed an existing refresh fixture without a clock in `TestOrdinaryRefreshDenialWithdrawsHeldRoute` and `TestRefreshDeniedDesiredSourceLifetime`. The repository documentation check reported CLI catalog and rule-gate discrepancies, and scoped lint reported findings outside the changed lines.

Seven failures in the shared plugin-server suite reproduced with the previous server and transaction sources. They concern dissemination grants, declaration validation, a plugin-start marker and rollback wording. `TestUpdateRouteSocketCancellationJoinsCommandMutation` failed once in the full suite and passed three isolated current-code reruns. The BGP config, BGP plugin, BGP server, types and transaction packages passed in full.

Phase 6 reproduced a prefix-limit failure when an external plugin unregistered a family between configuration parsing and session creation. Commit `68c7f83f15` preserves the validated AFI/SAFI and count mode. Commits `3f4be48c79`, `65f1612517` and `29af99d71e` supply configuration remedies, report refused OPENs and dropped operations, and give working BFD authentication commands.

Phase 4's live listener, watch, negotiation, plugin and peer-resource diagnostics landed in `a7f7964d8c`. Earlier focused runtime controls passed. A later rerun stopped at duplicate `DefaultLoader` and `FormatNamespace` declarations in the shared YANG migration. C11 landed in `457bbd6f7b`. The peer and group `behavior op-queue-size` setting can now be changed while a session stays up and queued operations are retained. Scoped race tests passed for both queue-full paths, live reload, rollback and automatic sizing. The BGP YANG test passed for the declared range.

Phase 5's C49 per-process event write diagnostic landed in `cc53d3bb80`. The earlier focused delivery test passed. Its next rerun hit the same YANG build failure. C32 landed in `f09cb4cf5e`, which reports the no-peer redistribution outcome and gives the registered `ze show bgp peer list` command. The focused race run covered no-peer and retained admissions, SDK delivery and earlier failures surviving later success (`job-unit-pkg-df32a4fa.log`). Commit `569d6472dd` added the per-peer refusal record and its producer wiring, and refreshed the RFC 4271 MED-ingress proof. Focused race tests passed for rejected delivery to a stopped pool, unavailable and replaced destinations, exact concurrent counts and the shared next-hop remedy. Commit `e9c6b5d661` made the peer health remedies use the registered `ze show bgp peer <address> detail` command.

The host-local graceful-restart reservation landed in `4bbe278036`. Only the owner of the current database can use it. A writable sibling database cannot consume it, a backup cannot transfer it, and a damaged reservation is reprovisioned cold. The full storage package passed under the race detector in a direct run (`job-unit-pkg-576271b1.log`). Tests distinguish failures before the atomic exchange, which preserve the previous grant, from a failed directory sync after exchange, which triggers a cold publication.

Commit `95df3b044f` wired restart, reboot and full restore to prepare the marker before accepting the request. In all three cases `TestRestartMarkerStagingWriteFailureThroughDispatch` wrote half the real staging record with `WriteAt` and returned `EIO`. Completing the refused response released no teardown, and the daemon served a backup of the original configuration. The failed restore left no pending snapshot. Retrying each command succeeded, teardown waited for the successful response to complete, and the reopened database granted exactly one restart. Commit `abf919740b` records the operator's recovery command. The dispatcher test passed in 4.37 seconds as part of a nine-package race run using the shared YANG migration's pending file removals and fixture updates as a Go overlay (`job-unit-pkg-4a19dc66.log`). The preparation-boundary restore, restart and reboot controls also passed in that run. The earlier plugin-server compile failure did not recur with the overlay.

All four daemon fixtures passed in 11.3 seconds for CLI restart, cold startup, an expired marker and a planned restart. The planned-restart fixture checks the Restart State bit in the peer's received OPEN. The expired-marker fixture checks that the session establishes, and its unit test checks that the expiry grants no restart. Commit `6ac1b0befb` documents the lifecycle request in the command reference and both YANG sources. The injected-write recovery test satisfies the later request for a mocked failure. Physical capacity and power-loss durability are unverified.

The earlier SSH recovery test introduced BGP after the external plugin was running. Since `916dcaa809`, cold boot parses an external family's held declaration before its provider reaches its startup tier, then checks the active decoder after the tiers settle. Initial load runs exposed shared ext4 journal stalls. Two foreground timeout declarations had shortened the case's intended budget. Restoring the declared budget kept every state and wire assertion. All four drafts passed 80 rounds with four concurrent invocations and eight CPU burners. Independent review found that the negative case checked stderr for a banner Ze prints to stdout. The corrected negative case passed a further 80 rounds, and the six tests selected from the live suite passed.

Commit `b29a32baaa` fixes the review findings. The runtime check lists every held peer in bounded groups with the cause and repair in every row. `recent-events` reports queue-full drops, while the live BGP check reports a session that still needs to close with its own retry command. PATHS-LIMIT remedies keep the saved family name while a plugin's family registration is absent. The three-package scoped race rerun passed using an overlay for two unrelated shared-tree compile errors (`job-unit-pkg-3807807c.log`). Both fixes were subsequently made in the shared source. The native design review approved digest `ddf4e6b25374`.

The original audit recorded 59 historical log sites. Commit `78fc0c5e35` classified the logs and six operator-requested outputs, distinguished caller-framed diagnostic writes from encoder failures, and explained malformed AS4_PATH in the policy dry-run result. AC-53 and AC-54 reconcile the historical sites with the current producers. Commit `798ebaa543` completed the remaining producer coverage. `TestBGPEngineSitesCovered`, `TestBGPEngineCheckPhases` and `TestBGPEngineHealthReasonsReachDoctor` passed in the scoped race run (`job-unit-pkg-7d694174.log`). The dated handover stays until the open series closes.

## Design Insights
- The eleven bus codes are renamed rather than registered under their old names, to keep the naming convention every BGP doctor code follows (`doctor-bgp-*`, Critical Review "Naming"). No registry forces it: `diagnostic.RegisterDoctorCheck` accepts any lower-kebab code (`validateDoctorCheckCodesReg`; `config-plugin-verify` is such a code) and `diagnostic.Register` refuses only a duplicate; the `doctor-` prefix is enforced only on a plugin's `registry.DoctorCheckDef` (`validateDoctorCheckDef`) and a Stage 1 `rpc.DoctorCheckDecl` (`validateDoctorCheckDecls`), neither of which `bgp-runtime` uses.
- C10 covers a malformed in-memory family. The parser rejects an unknown enabled name. It preserves the accepted numeric family identity so a later plugin restart cannot disable prefix enforcement.
- C19 is covered by `gtsm-kernel-state`, which already reads the installed state on the daemon route; only its producer line lacked the code.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `helper-bypassed-by-an-open-coded-copy.md` | 2026-11-10 | `bgp` health row repeats the reactor's report codes as literals |
| `dropped-error-logged-below-warn.md` | 2026-11-10 | dynamic peer build failure at accept logged at Debug |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Bus-held classes report through `recent-events`, with the raise's fix | `bgp-runtime` reports them again from reactor state | one row per problem; the bus already holds the state and its lifetime |
| One `bgp-runtime` check in the reactor package | one check per class | one snapshot read per `show doctor`; classes stay separate rows and codes |
| A per-peer refusal record for counter-less classes | a bus raise per refused route | a route-rate raise would flood the bounded ring and cost the hot path |
| Code spellings in the reactor's `doctor_codes.go`, a code only `bgp/config` emits beside its check | `internal/core/diagnostic/codes.go` | since f4a0df7781 a feature's codes live in their owning package, and the reactor already spells ten; `codes.go` keeps only `config-*`, core TLS and cross-cutting codes |
| The reactor registers the `bgp` health row | the row stays in `bgp/plugin` with its own spelling of the codes | `bgp/plugin` imports neither `bgp/config` nor `bgp/reactor`, so one spelling means the owner of the codes registers the row |
| Bus codes are event codes, reported by `recent-events` | `bgp-runtime` declares them | `recent-events` leaves an active warning to the runtime check that declares its code (`ownedCodes`) |
| R-6 through the tree the runtime phase hands `bgp-runtime` | a route field that keeps the local half off the daemon route | the runtime phase already provides this agreement, and the local half keeps answering on both routes |
| The GR marker is a host-local record beside the database (C-6) | the marker kept under its key in the state store | Thomas's choice of 2026-12-01. A backup copies every stored key, and the Restart State bit states one router's own restart, so a backup never arms another router |

## Known Limitations
- A fixed file length alone reserves no data blocks. Directory entries, file blocks, rename metadata and filesystem copy-on-write requirements are distinct. Claim full-disk operation only on filesystem/backend combinations demonstrated to complete the write, exchange and both syncs using the reservation. An unavailable reservation must be visible to doctor, and a requested graceful transition whose marker cannot be durably prepared is refused.
- A device can report a directory sync failure after a successful exchange makes the new record visible. The running owner keeps serving, suppresses the grant and attempts a durable cold publication. If that compensation fails, the error reports that the on-disk outcome is indeterminate. The checksum establishes integrity. Power-loss evidence is still needed to establish which complete image survives each interruption.
- The cost of the refusal record is measured on a known host only, never on the Linux development VM (`ai/META-DECISIONS.md`, "Test systems and labs").

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names feature directories, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-61 all demonstrated, AC-52 excepted (moved to the post-release umbrella)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped package tests with `-tags ze_bgp`: `./internal/component/bgp/reactor/`, `./internal/component/bgp/config/`, `./internal/component/bgp/plugin/`, `./internal/component/bgp/server/`, `./internal/component/bgp/redistribute/`, `./internal/component/bgp/policychain/`, `./internal/component/bgp/rib/`, `./internal/component/doctor/`, `./internal/le/arch/doctorcoverage/`, `./internal/le/site/terminaldemo/`; the named `.ci` files, each run alone: `./le job run label doctor-bgp command bin/le test bgp plugin <exact-test-name>` for the `test/plugin` and `test/reload` files, `./le job run label doctor-bgp command bin/le test runner <exact-test-name>` for the `test/ui` files. No agent runs any `./le verify` command or a whole functional suite
- [ ] One `.ci` at a time through the suite selector: `./le test bgp plugin --pattern doctor-bgp-session-stuck`, `./le test bgp plugin --pattern doctor-bgp-peers-not-started`, `./le test bgp plugin --pattern errors-received-show`, `./le test bgp plugin --pattern errors-sent-show`, `./le test bgp reload --pattern reload-prefix-updated-clears-stale`
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Re-establishment observed with a scripted BGP neighbour in `doctor-bgp-peers-not-started.ci`

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/validation/spec-doctor-coverage-6-bgp-engine.md` only

## Implementation Summary

### What Was Implemented
- Registered the BGP engine diagnostic codes and health probe, added saved configuration checks and live findings, and converted the report consumers listed in the census.
- Applied accepted peer corrections after configuration publication. Held peers are named before repair, and an accepted live correction preserves sessions that can keep their negotiated state.
- Added live peer and group operation queue limits. Recorded rejected route operations and recent incidents with their operator remedies.
- Bound graceful restart permission to the live database owner. Restart, reboot and full restore prepare the local marker before acceptance and wait for the response before teardown.

### Bugs Found/Fixed
- Phase history identifies the repaired prefix-family lifetime, cold startup family resolution, command remedies and held-peer visibility. The closure review findings below track the work still in review.

### Documentation Updates
- Architecture pages record configuration publication, the held family lookup, the diagnostic routes and the host-local restart reservation. The command reference and graceful-restart guide describe request acceptance and retry.
- `doc check all` returned failure and reported a live/wiki catalog mismatch at `request bgp reset all`. Its YANG command validation passed for 588 commands, and its digest check resolved all 3,178 anchors.

### Deviations from Plan
- The owner selected the injected write error for lifecycle recovery. The test writes part of the real staging record before returning `EIO`. Zero-free-block operation and power-loss durability have no claim in this work.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | The cold unknown-family fixture checked stderr for a readiness banner. | Ze writes the banner on stdout. | Independent fixture review and a direct read of the startup output. | Corrected the stream assertion. The corrected fixture passed a further 80 rounds. |
| approach | The malformed-UPDATE test counted raw events. | The runtime display merges events with the same source, code and subject. | `Session.recordReceivedDisposition` and `groupRecentEvents` use different keys. | Exercise `show doctor` with different actions and connections. |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Report each BGP engine problem with a remedy | Partial | `bgpRuntimeFindings`, `registerBGPDoctorChecks`, `checkRecentEvents` | Closure preflight reopened AC-61 for the remedies and their regression tests. |
| Name doctor codes at the engine's active failure sites | Done | `TestBGPEngineSitesCovered` | C50 remains the named post-release exception. |
| Replace eleven bus codes and share the health declaration | Done | `reactor/register_doctor_runtime.go`, `reactor/register_diagnostic.go` | `TestBGPReportCodesAreDoctorCodes` verifies registration. |
| Retry affected peers after the accepted correction | Done | `TestAcceptedCorrectionDistinguishesMaterialSettings`, `doctor-bgp-cold-family.ci` | TCP establishment and IPv4 End-of-RIB observed after the SSH commit. |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 to AC-3 | Done | `TestBGPReportCodesAreDoctorCodes`, `TestBGPHealthRowDegradesOnSessionStuck`, `TestBGPRaiseCarriesFix`, `TestRecentEventsRendersRaiseFix` | Registration, the shared health probe and the displayed bus fix have separate controls. |
| AC-4 | Done | `TestBGPEngineSitesCovered`, `TestHandleNotificationLogsWarn`, `TestSendNotificationLogsCodeName`, `TestReceivedNotificationWaitFailureStillCloses` | The named census and log tests replace the original proposed test name. |
| AC-5, AC-6 | Done | `TestBGPRuntimeCheckReadsPublishedReactor`, `TestBGPRuntimeCheckNoReactorAnswersNothing`, `TestPeerRefusalRecordCountsByClass` | Live and absent reactor, exact concurrent counts and reason-time pairing. |
| AC-7 to AC-10 | Done | `TestBGPRaiseCarriesFix`, `TestBGPEngineHealthReasonsReachDoctor`, `errors-received-show.ci`, `errors-sent-show.ci` | The bus raises and daemon display are exercised. |
| AC-11, AC-12 | Done | `TestOpenConnectionRefusalDiagnosticSurvivesUnsentNotification`, `TestBGPRuntimeOpenValidationUnavailable` | Refusal persists with its connection identity. A provisional refusal allows an established incumbent. |
| AC-13 | Done | `TestShowDoctorReportsActivePrefixHold`, `Session.prefixTeardownCause`, `Peer.holdDownAfterPrefixTeardown` | A live connection sends two prefixes against a maximum of one. The test checks the active doctor error, the separate report-bus warning and cleanup. |
| AC-14, AC-15 | Done | `TestBGPRaiseCarriesFix`, `TestTeardownQueueFullRaisesWarning`, reactor queue-size tests | Queue refusal and an accepted live resize have separate coverage. |
| AC-16 | Done | `TestBGPRuntimePeersNotStartedBoundsNamedPeers`, `doctor-bgp-cold-family.ci`, `doctor-bgp-cold-family-unknown.ci` | Held peers and refusal of an undeclared family use the real command entry points. |
| AC-17 | Done | `TestBGPRaiseCarriesFix`, the RFC 9687 send-hold tests in `reactor` | The event carries `ze show bgp peer <address> detail`. |
| AC-18 to AC-25 | Done | `TestDoctorBGPPrefixStale`, `TestPrefixLimitUnknownFamilyRefusedAtParse`, `TestDoctorBGPPeerIncomplete`, `TestDoctorBGPDynamicGroupNoRouterID`, `TestDoctorBGPBFDEBGPNoAuth`, `TestDoctorBGPRFC8212`, `TestBGPRuntimeDynamicPolicyAbsence`, `TestDoctorBGPDefaultOriginateShape`, `TestBGPRuntimeDefaultOriginateRefusal`, `TestDoctorBGPRouteServerAttach` | Saved-tree remedies, live acceptance and delivery evidence use the owning paths. |
| AC-26 to AC-30 | Done | `TestBGPRuntimeListenerDown`, `TestBGPRuntimeAddressWatchStopped`, `TestBGPRuntimeNeighborWatchStopped`, `TestBGPRuntimeGTSMPublishFailure`, `TestBGPRuntimeBFDUnavailable`, `TestBFDWaitHoldExpiryDiagnostic` | Live and one-connection errors have separate controls. |
| AC-31 to AC-34 | Done | `TestBGPRuntimeFilterFailing`, `TestBGPRuntimeFilterNotCompiled`, `TestBGPRuntimeSendRefusedEndpointGrant`, `TestBGPRuntimePluginsNotReady`, `TestBGPRuntimePeerUpReadinessRecovery` | Exercises both the error and surviving delivery paths. |
| AC-35 | Done | `ea96836b01`, `TestBGPRuntimeFamilyNotNegotiatedKeepsConfiguredKey`, `TestEditorDisablesInheritedFamilyForOneMember`, `TestEditorDisablesFamilyWithMissingRegistration` | The finding names the family to enable at the remote peer. The editor override disables the affected peer's inherited family and leaves its sibling in place. With the provider absent, the original config fails production validation and the serialized repair passes. |
| AC-36 to AC-41 | Done | `TestBGPRuntimeRouteNotSent`, `TestBGPConsumerNoPeerRaisesRedistribution`, `TestBGPConsumerRetainedResultIsNotNoPeerFailure`, `TestBGPRuntimeStoppedForwardDelivery`, `TestBGPRuntimeForwardWorkerReplacedDestination`, `TestBGPRuntimePeerCongested`, `TestBGPRuntimeReadPaused`, `TestBGPRuntimeCachePressure` | Tests refusal causes, destination accounting and the retained route case. |
| AC-42 | Done | `TestBGPRuntimeMalformedFromPeer`, `TestShowDoctorDistinguishesMalformedDispositionsByConnection` | The reactor counts every affected message. The handler test verifies separate events by action and connection. |
| AC-43 to AC-47 | Done | `TestBGPRuntimePathsLimitUnenforced`, `TestBGPRuntimeASSetWithdrawn`, `TestBGPRuntimePolicyASPathEdits`, `TestBGPRuntimeContextExhausted`, `TestBGPRuntimeConfigNotInEffect`, `TestBGPRuntimeRebuildAndReloadRecovery` | Covers negotiated limits, route transformation and reload outcomes. |
| AC-48 | Done | `TestRestartMarkerStagingWriteFailureThroughDispatch`, `gr-marker-restart.ci` | Includes all three lifecycle commands and positive Restart State OPEN. |
| AC-49 | Done | `TestBGPRuntimeCaptureStopped` | Detects a configured peer's capture stopping and names the size limit. AC-61 tracks the exact editor command assertion. |
| AC-50 | Done | `2ea85376ce`, `TestBGPRuntimeRecoveryOwnerMissing`, `TestBGPRuntimeRecoveryOwnerMissingReadsCompiledDeclarations`, `TestBGPRuntimeRecoveryOwnerGrant`, `TestUniqueSelectableCommandProvider` | The snapshot resolves an absent provider's remedy once. The existing grant repair still follows the live source-to-owner path. |
| AC-51 | Done | `TestOnMessageReceivedWriteFailureReportsUndelivered`, `TestOnEORReceivedReportsEventBusEmitFailure` | The process write failure and prior EOR control use the registered code. |
| AC-52 | Moved | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` | Owner's release scope decision. |
| AC-53 to AC-60 | Done | `TestBGPEngineSitesCovered`, `TestBGPEngineCheckPhases`, `TestBGPEngineHealthReasonsReachDoctor` | Reads the engine tree, tests log classifications and verifies check-phase ownership and exact health repairs. |
| AC-61 | Corrected cases verified | `d284193716`, nine focused race tests and two mutation runs | Six tests fail when a Ze or editor command is replaced with nonempty prose. The MD5 rebind test fails when the reactor omits the bind error from the log. Final independent review is pending. |
| AC-62, AC-63 | Done | `TestAcceptedCorrectionStartsOnlyRepairedPeers`, `TestAcceptedCorrectionDistinguishesMaterialSettings`, `TestAcceptedDynamicCorrectionStartsWaitingMembers`, `TestRefusedPeerStartFirstAttachment`, `TestRefusedPeerStartFailedCompensation`, `doctor-bgp-peers-not-started.ci` | Only accepted publication releases a repaired peer. The command path re-establishes and receives End-of-RIB. |

### AC-61 closure preflight

`Reactor.liveReactorFindings` uses host commands from listener failures and from the transient address-watch failure in `Diagnostic.Fix`. `Peer.livePeerFindings` uses `privilege.RestartRemedy`, whose systemd case is a host command and whose foreground case is prose. The Doctor findings must give a Ze command in `Fix` and preserve the host-specific repair instructions in the message. The shared listener errors and privilege helper serve their existing callers. Loosening AC-61 or embedding an unrelated Ze command would leave operators without the required command in the Fix field.

`TestBGPRuntimeNeighborWatchStopped` and `TestBGPRuntimeCaptureStopped` currently accept any non-empty fix. The listener test expects `ss -ltnp`, the address-watch test checks the same helper that produces its Fix and covers only the missing backend, and the encoding-context test expects the supervisor guidance in Fix. These tests need exact commands from the findings, with controls for the missing listener address and both watch failure causes. The encoding-context finding must still explain how the process resumes under its supervisor or foreground caller.

The earlier listener, neighbor-watch and encoding-context tests failed on missing findings in `job-doctor-phase4-first-red-203fc7ef.log`. The missing-backend address watch and stopped capture failed on missing findings in `job-doctor-p4-watch-bfd-family-red-94e1e27d.log` and `job-doctor-p4-budget-capture-red-0618cad1.log`. Those runs demonstrate detection. The new command assertions and any new failure paths still need a scoped run.

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Storage and BGP engine coverage | Passed | `job-unit-pkg-5e8ca662.log` | Direct scoped run. |
| Reactor, plugin server and plugin process | Passed | `job-unit-pkg-3807807c.log` | Overlay for two unrelated compile defects, since fixed on disk. |
| Prefix hold and seven teardown/reconnect controls | Passed | `fdf43af8b4`, `TestShowDoctorReportsActivePrefixHold` | The eight named tests passed with the race detector, reactor package 1.327 s. The overlay selected this work's changes in shared reactor files and pinned other in-progress BGP edits. |
| Recovery owner diagnosis and compiled provider lookup | Passed | `2ea85376ce`, the three recovery owner tests and `TestUniqueSelectableCommandProvider` | The scoped race run included all six table cases. The reactor package passed in 2.087 s. The overlay pinned other in-progress changes. |
| Saved family key and the real editor remedy | Passed | `ea96836b01`, `TestEditorDisablesInheritedFamilyForOneMember`, `TestEditorDisablesFamilyWithMissingRegistration` and five reactor controls | All seven tests passed with the race detector. Reactor 1.290 s. Config 7.366 s, including the inherited editor test at 2.20 s and the absent-provider precommit test at 3.88 s. The initial inheritance fixture omitted the required local IP. The passing run includes the group-local address. |
| Cold-family recovery, refusal and other live scenarios | Passed | Live BGP and runner suite | Six tests passed. All four drafts and the corrected unknown-family draft separately passed the 80-round stress runs. |
| Prefix hold, reconnect backoff and dynamic configured families | Passed | `prefix-teardown-holds-peer-down`, `prefix-teardown-reconnect-backoff`, `dynamic-peer-negotiates-configured-families` | 3/3 in 5.1 s with the fresh real daemon and current tree, without a Go overlay. |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| BGP engine, diagnostic declarations, plugin/config publication, storage and functional assertions | In review | Review population covers commits carrying `Spec-work: doctor-coverage-6-bgp-engine`, the initial phase 2/3 commit `33552c0deb`, and the final scoped implementation publications. |
| BGP event decoder, capture failure reporting and policy API | In review | `Event.GetPeerRouterID` covers the BGP event invariant. `capturediag.Report` serves C47. `filterapi.Policy.FailedMember` and `WithFailedMember` carry the failed policy member for AC-32. The `PolicyDryRunResult.Reason` comment documents the existing field's output. |
| NOTIFICATION log consumers | In review | `check_softver.go`, `check_softver_test.go`, `check_peer_stops_reading_test.go` and `open-refused-notification-warn.ci` consume the renamed log attributes in AC-4. |

### Audit Summary
- The open findings appear under Review Gate. Closure remains pending.

## Goal Validation

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Report local and daemon BGP problems with remedies | Functional | `doctor-bgp-rfc8212.ci`, `doctor-bgp-peer-incomplete.ci` and `doctor-bgp-session-stuck.ci` verify code and fix through their usual entry points. Run 1 records the remaining diagnostic fixes. |
| Classify the engine failure sites | Source scan | `TestBGPEngineSitesCovered` passed over the actual engine tree in `job-unit-pkg-5e8ca662.log`. |
| Rename bus codes and share the health declaration | Unit and functional | `TestBGPReportCodesAreDoctorCodes`, `TestBGPHealthRowDegradesOnSessionStuck`, `errors-received-show.ci` and `errors-sent-show.ci`. |
| Recover affected peers at accepted publication | Functional and wire | `doctor-bgp-cold-family.ci` and `doctor-bgp-peers-not-started.ci` reach Established and receive an IPv4 End-of-RIB after SSH correction. The unknown-family companion verifies refusal before readiness. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| C50 and AC-52 plugin start-failure diagnostics | Owner placed plugin startup failure recovery after the first release. | `plan/post-release/features/spec-doctor-reports-failed-plugin-startup.md` |

## Blocker

The filter-input restore spec now uses the permanent graceful-restart documentation. Commit `87fc1f8dfc` carries Thomas's approval. Commit `4d8712f1ba` also fixed the historical login-spec reference that made the repository citation check fail.

The BGP plugins spec now cites the permanent route-server attachment documentation. Commit `2378c9d2fd` records Thomas's approval of design digest `2bbac8125eb3`, including the existing rule that plugins register their own diagnostic metadata and event codes.

Run 5 found a retained listener failure that the reactor did not log. The correction and its tests landed in `d284193716`. Thomas authorized Run 6, and the independent review cleared the correction. The terminal-only review record must be written before the native closure commits can be prepared.

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | The sixth verdict is ready for terminal recording against 314 committed paths. |
| `./le spec review check` | Pending the terminal record. |
| Rounds | Run 1 found four issues. Run 2 found two issues. Run 3 found one issue. Independent Run 4 found 0 BLOCKER and 0 ISSUE. Independent Run 5 found one issue after the AC-61 audit reopened. Independent Run 6 found 0 BLOCKER and 0 ISSUE. |
| Reviewer lenses used | Behavior and wiring against the acceptance criteria, storage authority and concurrent publication, operator documentation and source contracts |

### Run 1

Population includes all `Spec-work: doctor-coverage-6-bgp-engine` commits, phase 2/3 starter `33552c0deb` and final scoped publication `b29a32baaa`. Shared paths were reviewed as published. The review remains open.

### Run 2

Review the four Run 1 fixes and their sibling callers. For AC-13, check the observed prefix count and configured maximum from the typed session overflow through the reconnect decision, the active hold and its doctor severity and remedy. Check the `show warnings` row and normal cleanup. For AC-35, check the saved configuration key when an external family is absent from the live registry, including the PATHS-LIMIT caller. For AC-42, check the report subject, the per-connection first-occurrence rule and the actual `show doctor` renderer. For AC-50, check compiled provider discovery when the command is absent and the existing grant path when a live provider is present. Include the affected regression tests and documentation.

Run 2 passed source review for AC-13 and AC-42. It found two product issues in AC-35 and AC-50, which are listed below.

### Run 3

Review only the two fixes from Run 2 and their sibling callers. For the family remedy, use the editor regression to confirm the displayed command removes the effective family when the peer inherits it. Exercise the PATHS-LIMIT caller too. For the missing recovery owner, confirm one narrow command-provider lookup per reactor snapshot and the preservation of effective delivery-grant checks for live providers. Include the affected regressions and documentation.

Run 3 found that the proposed edit still told operators to restore a missing family provider before disabling the family. The parser excludes disabled families before looking up their provider, and the section-wide custom validator walk excludes BGP. The actual editor test must exercise that transition without the provider. The same pass checked whether group names can contain spaces. `ResolveBGPTree` calls `validateGroupName`, which refuses them, and `TestValidateGroupName/space` pins the refusal. This note requires no fix.

The recovery provider lookup passed review and scoped race verification. Commit `2ea85376ce` publishes the narrow registry lookup and computes the missing-owner remedy once for each reactor snapshot.

### Run 4

Review only the absent-provider correction and its sibling caller for PATHS-LIMIT. Verify that the displayed command uses the saved family key and that the actual editor accepts it with the provider absent. Check that the saved candidate passes precommit validation and that its effective peer omits the disabled family. Use the valid hyphenated group in the inheritance control. Verify the PATHS-LIMIT remedy uses the same editor action.

Independent source review returned 0 BLOCKER and 0 ISSUE. Both test approvals were recorded. All seven scoped tests passed with the race detector, and the family fix landed in `ea96836b01`. All three final daemon fixtures passed on the current tree. The scoped lint invocation stopped before analysis because the host fingerprint rejected git-ignored generated Go files from the in-progress YANG migration, including `internal/component/bgp/yang/compiled.go`. It returned exit 2 and gave no changed-line findings. The machine artifact remains pending.

### Run 5 scope

Review the AC-61 remedy corrections and their sibling callers. Trace Doctor's missing-address, in-use-port and other listener findings from the bind refusal and check that direct bind errors keep their host guidance. Trace unregistered and interrupted address watches through the worker to Doctor. Confirm that both Ze inspection commands resolve through the command model and that the log query selects the same component that records the failure. Verify the encoding-context remedy against daemon restart, including a managed service and the foreground caller's responsibility to start Ze again. Verify the exact `Fix` assertions for listener, address watch, neighbor watch, encoding context and configured capture. Review the changed documentation and the original detection failures separately from the precise command proof. Reconcile the reviewed paths with the final committed blobs before recording any verdict.

Independent review confirmed the command wiring and gave 0 BLOCKER and 1 ISSUE. A failed MD5 rebind can leave an existing peer claiming a stopped listener. Doctor retains that bind failure and suggests a reactor log query. `Reactor.addPeerLocked` previously returned the error to the caller without logging it on that path. Commit `d284193716` logs the failure and tests it with a real occupied port. That test failed for the missing log when the new call was removed.

### Run 6

Thomas authorized this pass after the approval of the last citation. Verify that the failed MD5 rebind logs the retained bind error after rolling back the new peer. Trace the remaining listener claim through Doctor and confirm that its command selects the component containing the error. Check the actual occupied-port test, its result with the log call removed, the unchanged direct refusal to the caller, and the corresponding documentation. Confirm that the code selected for closure matches the committed review population.

Independent review found 0 BLOCKER and 0 ISSUE. The committed source and test evidence match all 314 review pins, including 309 paths required by the closure gate. Repository checks still report unrelated source and test changes from other work in the shared checkout.

This live reload uses the controlled Go test allowance in `ai/rules/testing.md`, “Lifecycle Regressions.” Both `reconcilePeersJournaled` and `reactorAPIAdapter.addPeerForOperation` call `Reactor.AddPeer`. Ze closes the old listener and attempts the MD5 replacement bind in one locked call. A daemon test would have to race a competing socket into the interval between those operations. `TestAddPeerMD5RebindRefusalLogsRetainedListenerFailure` runs the original listener on a separate port and holds the intended endpoint, then gets real Linux `EADDRINUSE` in the replacement bind. It checks the retained original peer, the rejected new peer, the Doctor command and the matching reactor log entry. It passed under the race detector and failed at the missing log when the new call was removed. A separate counted-coverage run executed the three-statement failure branch once. `doctor-bgp-session-stuck.ci` exercises the daemon's `show doctor` entry point, and `traffic-usage-added-live.ci` exercises its component-filtered log command.

### Findings fixed

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | AC-42 requires separate recent-event rows by peer, action and session. The rendered rows merge distinct actions because the producer's subject contains only the peer. | `reactor/doctor_refusal_message.go` `Session.recordReceivedDisposition`; `doctor/checks_recent_events.go` `groupRecentEvents` | `78cb0e88e6`, `TestShowDoctorDistinguishesMalformedDispositionsByConnection`. |
| 2 | ISSUE | AC-35's delete command can use a numeric family spelling when an external provider is unregistered. The configuration still has the original key. | `reactor/doctor_live.go` `Peer.livePeerFindings`; `reactor/config.go` `parseFamiliesFromTree` | `423a4acecc`, `TestBGPRuntimeFamilyNotNegotiatedKeepsConfiguredKey`. |
| 3 | ISSUE | The AC-50 provider repair hard-codes a plugin identity in the reactor. Recovery ownership already uses the command registry. | `reactor/doctor_recovery_owner.go` `Reactor.recoveryProviderFix`; `reactor/recovery_owed.go` `recoveryWorker.owner` | `423a4acecc`, `TestBGPRuntimeRecoveryOwnerMissingReadsCompiledDeclarations`. |
| 4 | ISSUE | AC-13 requires the prefix hold to appear as an error with its count and configured limit. The bus emits an active warning and the typed teardown cause retains only family identity. | `reactor/session_prefix.go` `Session.prefixTeardownCause`, `raisePrefixHold`; `reactor/peer_run.go` `Peer.holdDownAfterPrefixTeardown` | `fdf43af8b4`, `TestShowDoctorReportsActivePrefixHold` and seven teardown and reconnect controls passed with the race detector. |
| 5 | ISSUE | An inherited family is still effective after the AC-35 or PATHS-LIMIT command deletes its entry from the peer. | `reactor/doctor_live.go` `Peer.livePeerFindings`; `bgp/config/resolve.go` `ResolveBGPTree` | `ea96836b01` gives the local `mode disable` command. `TestEditorDisablesInheritedFamilyForOneMember` verifies the selected peer and its sibling. |
| 6 | ISSUE | The AC-50 remedy deep-copies compiled registrations, including their YANG models, once for each affected source while the reactor holds a read lock. | `reactor/doctor_live.go` `Reactor.liveReactorFindings`; `reactor/doctor_recovery_owner.go` `Reactor.recoveryProviderFix` | `2ea85376ce`, the three recovery owner tests and `TestUniqueSelectableCommandProvider` passed under the race detector. |
| 7 | ISSUE | The family remedy requires restoring an unregistered provider before disabling the family. A disabled family requires no provider in the BGP configuration parser. | `reactor/doctor_live.go` `familyDisableFix`; `reactor/config.go` `parseFamiliesFromTree`; `config/validate_sections.go` `knownUnwalkedValidatorSections` | `ea96836b01` uses the saved family key. `TestEditorDisablesFamilyWithMissingRegistration` verifies the editor output through production validation, and the reactor tests pin the printed command. |
| 8 | ISSUE | Doctor's log remedy cannot show a retained bind failure when adding an MD5 peer fails to reopen an existing listener. The failed addition returns its error but does not log the loss for existing peers. | `reactor/reactor_peers.go` `Reactor.addPeerLocked`; `reactor/listen_refusal.go` `logListenRefusal` | `d284193716`, `TestAddPeerMD5RebindRefusalLogsRetainedListenerFailure` passed under the race detector and failed specifically for the absent log when the new call was removed. |

## Pre-Commit Verification

### Files Exist
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/doctor-bgp-cold-family.ci`, `test/plugin/doctor-bgp-cold-family-unknown.ci` | Yes | Published in the scoped implementation history. |
| `internal/component/config/storage/restart_dispatch_test.go` | Yes | `TestRestartMarkerStagingWriteFailureThroughDispatch` in `95df3b044f`. |

### AC Verified
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-16 | Cold boot reports held peers and an accepted correction clears the finding. | `doctor-bgp-cold-family.ci` checks both held peers, the SSH commit, Established, IPv4 End-of-RIB and the cleared finding. The companion asserts no readiness banner on stdout. |
| AC-13 | A live prefix hold is an error with the count and maximum. | `TestShowDoctorReportsActivePrefixHold` exercises a real OPEN/KEEPALIVE exchange, two prefixes against maximum one, the doctor finding, the separate warning and cleanup. Passed under the race detector as part of the eight-test package run. |
| AC-48 | A rejected preparation leaves daemon commands live, and a retry grants one restart. | The dispatcher test injects a partial real `WriteAt` followed by `EIO` for restart, reboot and full restore. All subtests passed in `job-unit-pkg-4a19dc66.log`. |
| AC-59 | Active BGP engine diagnostic sites resolve to registered codes. | `TestBGPEngineSitesCovered` and `TestBGPEngineCheckPhases` passed in `job-unit-pkg-5e8ca662.log`. The native `arch doctor-coverage report` lists the one permitted BGP engine exception, `log.Error` for `bgp plugin failed`, and the reactor's `bgp` health row. |
| AC-61 | The corrected listener, watch, context and capture findings give the exact operator command. | The nine focused race tests passed in `ac61-bgp-remedies-final.log`. All six command tests rejected nonempty prose. The MD5 test rejected a missing log for an actual address-in-use error. |
| RFC 4271 MED ingress proof | A configured MED change reaches the RIB before route selection. | Both tagged tests passed with the race detector. Commit `24cf8ca921` records the independent verdict and refreshes the affected fingerprints. `./le rfc discriminate id RFC4271-5.1.4-3` found two current producer-break records. The full RFC check no longer reports the MED requirement or this spec's shifted file fingerprints. Other verdicts and requirements still report repository-wide findings. |
| Final RFC audit refresh | The RFC verdicts affected by this spec refer to current tests and producers. | Commit `ef5aab53e7` re-sealed nine audit records with unchanged test units. Commit `eb07e4d368` records seven independent producer rejudgments. None of those sixteen requirements remained in the final `./le rfc check` findings. Other repository-wide findings remain. |

### Wiring Verified
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Daemon `show doctor` | `test/plugin/doctor-bgp-session-stuck.ci` | The report renders the stuck-peer warning with its fix. |
| SSH commit | `test/plugin/doctor-bgp-peers-not-started.ci` | Repair starts the peer, delivers IPv4 End-of-RIB and clears the finding. |
| Held-peer recovery on the current fixture inputs | `c4c11b6324`, `doctor-bgp-cold-family.ci` and `doctor-bgp-peers-not-started.ci` | Explicit reject policy preserves the closed routes and the original repair assertions. Both fixtures passed 80 iterations under load and passed after promotion. |
| Local `ze doctor` | `test/ui/doctor-bgp-rfc8212.ci`, `test/ui/doctor-bgp-peer-incomplete.ci` | Saved-tree findings name the peer and give the editor repair. |
| Daemon health registry | `TestBGPHealthRowDegradesOnSessionStuck` | A named end-to-end Go control reads the registered BGP health row. |
| Coverage scanner | `TestBGPEngineSitesCovered` | Loads the engine sources and resolves code declarations. |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | Confirmed | `TestBGPRuntimeCheckReadsPublishedReactor` exercises the published live reactor. |
| A-2 | Moved | The post-release plugin startup failure spec owns this assumption. |
| A-3 | Confirmed for the selected failure model | Storage race tests and the dispatched write-failure, retry and single-consume cases passed. The unverified filesystem properties are listed in Known Limitations. |
| A-4 | Confirmed | The owner pre-release rule and the producer/consumer census cover the bus code change. |
| A-5 | Confirmed | `TestPrefixLimitUnknownFamilyRefusedAtParse` preserves the bound and count mode after unregister. |
| A-6 | Confirmed | `fwdUpdateForDestination` uses the source frame when either context ID is unset. `TestBGPRuntimeContextExhausted` checks the runtime finding. |
| A-7 | Confirmed | `TestDoctorBGPRouteServerAttach` and `TestRSFastPathWarnsOnceForAMissingGrant` exercise the shared compiled grant checks. |
| A-8 | Confirmed | `TestDoctorBGPDynamicGroupNoRouterID` reads the saved group and `TestBGPRuntimeDynamicGroupRefusals` checks incoming failures. |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Restart and reboot acceptance and response ordering | `daemon_restart.go` `Server.acceptStop`; `system.go` `handleDaemonReboot`; `data_rpc_full_restore.go` `acceptFullRestore` | Guides and lifecycle YANG declarations record the order. |
| Local restart marker stays out of backups | `restart_marker.go` `RestartMarkerFor`; `restart_recovery.go` `replaceRestartTree`; `backup.go` | `docs/architecture/storage-backends.md` and `docs/guide/graceful-restart.md` describe the storage authority. |
| Live peer and group operation queue | `ze-bgp-conf.yang` `op-queue-size`; `peer.go` `PeerSettings.operationQueueLimit`; `peer_settings_apply.go` `Peer.applyHotSwappableSettingsWithGraphDiff` | `docs/guide/configuration.md` records bounds and the live shrink policy. |
| Held peer recovery and incomplete settings | `register_doctor_runtime.go` `peersNotStartedFinding`; `config_findings_doctor.go` `doctorCheckBGPPeerComplete`; `doctor-bgp-cold-family.ci` | `features/system-readiness.md`, `docs/features/ai-first.md`, `docs/guide/health-checks.md` and `docs/guide/bgp-peering.md` describe the findings and operator steps. |
| Architecture source references | `./le spec citation anchors spec plan/release/validation/spec-doctor-coverage-6-bgp-engine.md` | Command exited 0. It reports mentions elsewhere in the declared subsystem directories as notes. |
| Documentation index | `./le doc index check` | Commit `135d1892b2` repaired both BGP forward-pool anchors. The rerun reports two anchors for the separate peer-summary work and two stale generated indexes. |
| Spec citations | `./le spec citation` | Passed after both approved replacements landed in `87fc1f8dfc` and `2378c9d2fd` and the historical login-spec reference was repaired in `4d8712f1ba`. |
| Doctor listener, address watch and restart remedies | `listenerDoctorFailure`, `addressWatchFix`, `Peer.livePeerFindings` and `Reactor.addPeerLocked` | Commit `d284193716` documents the commands and the MD5 rebind error in the reactor log. The full documentation check still reports shipping wiki command-catalog drift and shared tooling findings. |

### Security Review

| Concern | Source evidence |
|---------|-----------------|
| Credentials and route bytes | `BFDEBGPNoAuthFinding` reads profile presence and authentication state. `Peer.recordRefusal` retains the locally chosen reason, action and remedy, without storing UPDATE bytes. |
| Operator authorization | `answerDaemonDoctor` runs behind the existing dispatcher. `Dispatcher.isAuthorizedCommandArgs` uses the typed command authorizer for the caller. |
| Bounded failure records | `refusalSnapshot` has one fixed array by class and one by reason. `Session.recordReceivedDisposition` raises the first event for each reason on its connection. `checkRecentEvents` reads the bounded report bus. |
| Local marker authority | `store.requireLiveTreeOwner` checks ownership of the live tree. `openRestartRecord` opens relative to the retained parent, refuses symbolic links and requires a private fixed-length regular inode with one link. `publishRestartFile` syncs the complete staged record and publishes it by atomic exchange. |
