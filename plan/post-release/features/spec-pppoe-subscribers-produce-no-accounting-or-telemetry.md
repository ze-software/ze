# Spec: pppoe-subscribers-produce-no-accounting-or-telemetry

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P3 |
| Subsystem | subscriber |
| Release reason | PPPoE subscriber access ships Experimental in the first release under the owner's scope rule, so this is post-release work. |
| Scope | protocol |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-lifecycle-invariants.md` (`ready`): its D-2 gives PPPoE RADIUS accounting (Start, Interim-Update, Stop) on `subevents`, the per-access-type accounting counter source in `subscriber/handler_registry.go`, the cause, baseline and Calling-Station-Id on the `subevents` payloads, and the cause PPPoE records on its admission before it stops PPP. The omitted-counter counter, the poller's counter reads and the two teardown causes here build on them (see "Moved to `spec-lifecycle-invariants`") |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| Per-session Prometheus metric naming | Rename `ze_l2tp_session_*` to `ze_subscriber_session_*` with an `access_type` (`l2tp` / `pppoe`) label (pre-release; no compatibility alias). |
| Per-subscriber Prometheus label cardinality | Keep per-subscriber Prometheus metrics enabled by default (matching existing L2TP behavior). |

## Task

**A PPPoE subscriber produces no per-session Prometheus metric, an accounting
record sent without counters steps no Prometheus counter, and two PPPoE
teardown paths would report the wrong Acct-Terminate-Cause. An L2TP subscriber
has the metrics.**

The file name keeps the original stem because other specs cite it. PPPoE RADIUS
accounting itself (Start, Interim-Update, Stop) is no longer planned here: it
moved to `plan/release/fixes/spec-lifecycle-invariants.md` (D-2), see the next
section. This spec keeps only what that spec does not deliver.

1. **Per-session Prometheus telemetry polls only L2TP reactors and publishes `ze_l2tp_session_*`.**
   `(*Subsystem).startStatsPollerLocked` (`internal/component/l2tp/subsystem.go`)
   constructs `l2tpStatsPoller` over `s.reactors` and emits the six
   `ze_l2tp_session_*` series (`state`, `uptime_seconds`, `rx_bytes_total`,
   `tx_bytes_total`, `rx_packets_total`, `tx_packets_total`). That path never
   sees PPPoE sessions. On a PPPoE-only BNG where `l2tp` is unconfigured,
   `l2tp.Subsystem` is not registered (`cmd/ze/hub/register_l2tp.go`), so no
   per-session poller runs at all. A failed poller read is skipped with no
   counter.
2. **An accounting record sent without counters is not countable on Prometheus.**
   `recordCountersOmitted` (`internal/component/l2tp/plugins/authradius/acct_health.go`)
   logs and raises `doctor-radius-accounting-counters`, and
   `authradius/metrics.go` registers no counter for it, so an operator who
   watches Prometheus cannot alert on it for either access type.
3. **Two PPPoE ends have no honest cause.** `spec-lifecycle-invariants` AC-27
   names the PPPoE causes for a PADT, an LCP Terminate-Request, echo loss, a
   Disconnect-Request, the two RADIUS timers, a PPP driver stop and a failure.
   It does not name an access interface removed or disabled by a reload
   (`pppoe.Subsystem.Reload`, `subsystem_reload.go` `closeInterface`) or the
   PPPoE subsystem stopping (`pppoe.Subsystem.Stop`, `stopLocked`). Both stop
   PPP from the subsystem, so without a recorded cause the Stop reports NAS
   Request (the PPP driver stopping a running session on purpose), where RFC
   2866 Section 5.10 has Admin Reset and Admin Reboot.

**The unifying abstraction already exists.** `subscriber.Session` and
`subscriber.DefaultRegistry` (`internal/component/l2tp/subscriber/session.go`,
`registry.go`) already hold both L2TP and PPPoE sessions with `AccessType`,
`PppInterface`, `Username`, `IPv4Addr`, and identity fields. Per Thomas's
2026-11-24 owner decisions, the six per-session Prometheus series are renamed
from `ze_l2tp_session_*` to `ze_subscriber_session_*` with an `access_type`
(`l2tp` / `pppoe`) label (no compatibility alias), and per-subscriber Prometheus
metrics remain enabled by default.

**The goal:** a PPPoE subscriber gets the same per-session Prometheus metrics
(`ze_subscriber_session_*` with `access_type="pppoe"`) as an L2TP subscriber
(`access_type="l2tp"`), from one shared poller on L2TP-only, PPPoE-only, and
concurrent BNG deployments, with unreadable counters counted rather than
published as zero; an accounting record sent without counters steps
`ze_radius_acct_counters_omitted_total{access_type}`; and a PPPoE session ended
by a reload's interface removal or by the subsystem stopping reports Admin Reset
or Admin Reboot.

## Moved to `spec-lifecycle-invariants` (2026-11-29)

`plan/release/fixes/spec-lifecycle-invariants.md` (design approved by an
independent judge, Status `ready`, awaiting Thomas) owns PPPoE RADIUS accounting
for the first release as D-2. Its Task and Blast Radius name the same split.
This spec no longer plans the following, and builds on them (Depends):

| Item this spec planned | Now in `spec-lifecycle-invariants` | Where it is specified there |
|------------------------|------------------------------------|-----------------------------|
| AC-1: PPPoE Accounting-Start with the L2TP identity attribute set | Exactly one Start per PPPoE session at its first IP assignment, then Interim-Updates and one Stop | AC-2, D-2 |
| `subevents` payloads gain `BaselineCounters`, `CallingStationID` and `Cause`, filled by `subscriberBridge` and `pppoe.Subsystem` | The same three fields, both producers, in the commit that moves `acct.go` | AC-27, R-14, Files to Modify (`subscriber/events/events.go`, `subscriber_bridge.go`, `pppoe/subsystem.go`) |
| `authradius` subscribes to `subevents` alone, keyed by `{accessType, birth, subscriberID}` | `acct.go` on `subevents` alone, keyed by canonical `SubscriberID` | D-2, Consumer migration map |
| New `subscriber/counters.go` seam (`RegisterCounterCapturer`, `CaptureSessionCounters`) and `pppoe/capture.go` | A counter source each transport registers in `subscriber/handler_registry.go` by access type: L2TP over `CaptureSession`, PPPoE over the `ppp.NetworkCounterReceipt` its subsystem captures in `onSessionIPAssigned`. A capture error refuses the assignment under `doctor-internal-defect` | AC-24, AC-30, Files to Modify (`handler_registry.go`, `session_capture.go`, `pppoe/subsystem.go`) |
| AC-2 and AC-3: PPPoE Interim-Update counters from the original unit, Gigawords above 2^32 | All six counter attributes, Gigawords included, from the registered PPPoE source, measured from the network's baseline | AC-24, AC-32 |
| A PPPoE Gigaword-boundary unit test (`bytes >> 32` into `Acct-Input-Gigawords` / `Acct-Output-Gigawords`, remainder octets, Gigawords omitted below 2^32, Interim-Update and Stop only) | Counts of 2^32 - 1, 2^32 and 3 x 2^32 + 7 above the baseline give octets modulo 2^32 and Gigawords none, 1 and 3 on Interim-Update and Stop; a Start carries none; a baseline above 2^32 counts wraps from the baseline | AC-32, TDD Test Plan (`TestAcctPPPoEGigawordBoundary`, `TestAcctPPPoEStartCarriesNoGigawords`) |
| The PPPoE proof of RFC 2869 Sections 5.1 and 5.2 (Gigawords) in `standards/rfc/short/rfc2869.md`, with its discrimination record | RFC2869-x-2 and RFC2869-5.2-1 gain the PPPoE tags of the two Gigaword tests, each with its `./le rfc record` discrimination record | AC-32, Phase 8, Files to Modify (`standards/rfc/short/rfc2869.md`), RFC Documentation (RFC 2869 Sections 5.1 & 5.2) |
| AC-4 (most of it): the Stop's pre-close terminal counters, and the causes User Request (PADT, LCP Terminate), Lost Carrier (echo), Idle Timeout (no-NCP bound), NAS Request (`Driver.StopSession`), NAS Error | The Stop reads the receipt's terminal sample after the session is gone; AC-27 names those causes, and the no-NCP bound's Idle Timeout comes from PPP's `EventSessionDown.Cause`. `handlePADT` records User Request on the admission | AC-24, AC-27, R-15, AC-17 |
| AC-6 (accounting half): L2TP records unchanged | The L2TP Calling Number, baseline and cause are unchanged; L2TP labels and findings are unchanged | AC-27, AC-28 |
| AC-7 (most of it): omit all six attributes on a failed or missing reading, log and raise `doctor-radius-accounting-counters` under a `pppoe:` subject | Omitted as for L2TP today; the PPPoE finding is named `pppoe:<interface>-<pppoe-session-id> <acct-session-id>`; the doctor description names `ze show pppoe session id` | AC-24, AC-28, Files to Modify (`acct_health.go`, `register_acct_doctor.go`) |
| AC-9 (accounting half): no cross-attribution between equal numeric L2TP and PPPoE ids | Accounting records keyed by canonical `SubscriberID`. An L2TP `(tid=5, sid=1)` and a PPPoE `(ifindex=5, sid=1)` session accounting at once each keep their own Start, Interim-Updates, Stop, counters, Calling-Station-Id, Class and cause, and ending one leaves the other's records running | D-2, AC-33, TDD Test Plan (`TestAcctEqualNumericLabelsNeverCrossAttribute`) |
| `test/pppoe/pppoe-accounting.ci` (accounting part) and interop scenario `radius-accounting-pppoe` | `test/pppoe/accounting-lifecycle.ci` and the `pppoe-accounting-freeradius` scenario (accel-ppp + FreeRADIUS) | Functional Tests, Interop Tests |
| RFC 2866 PPPoE accounting proof in `standards/rfc/short/rfc2866.md` | The tagged PPPoE accounting tests and the RFC 2866 rows they prove | RFC Documentation |
| Page edits: the gap note "PPPoE accounting is not connected to subscriber events." in `subscriber-session-model.md`; the PPPoE accounting paragraphs of `docs/guide/l2tp.md`; the PPPoE accounting examples of `docs/guide/pppoe.md`; `docs/guide/plugins.md`, `docs/plugin-overview.md`, `docs/comparison.md` and the `features/` entry for PPPoE accounting | Updated for PPPoE accounting on `subevents` and the PPPoE counter source | Files to Modify (`subscriber-session-model.md`, `docs/guide/l2tp.md`), Documentation Update Checklist rows 1, 5, 11, 15, 17 |
| The accounting-subscription text of `docs/research/l2tpv2-ze-integration.md` (`l2tp-auth-radius` on `subevents` for both access types) | `6.4 l2tp-stats (telemetry)` (the RADIUS accounting bullet), the `session-up` and `session-down` consumer cells of `7.2 Event types`, and the accounting steps of `8.3` and `8.4` name `l2tp-auth-radius` on the `subscriber` session events for L2TP and PPPoE | Files to Modify (`docs/research/l2tpv2-ze-integration.md`), Design documents, Documents departed from item 5 |
| Journal row `lifetime-ends-before-its-last-reader.md` 2026-10-28 (`Driver.StopSession` closes pppN before session-down reaches the counter reader) | The PPPoE Stop reads the `ppp.NetworkCounterReceipt` terminal sample; the row closes when AC-24's tests land | AC-24, Owned journal rows |

Not moved to `spec-lifecycle-invariants`, and not here either: the accounting
counters of a PPPoE session on the VPP data plane, read from the VPP session
handle, belong to `plan/post-release/features/spec-pppoe-vpp-dataplane.md`
(AC-17, "accounting octets move").

**State this spec starts from (after `spec-lifecycle-invariants`, Depends):**
`acct.go` subscribes to `subevents` alone and keys its records by canonical
`SubscriberID`. Each transport registers an accounting counter source in
`subscriber/handler_registry.go` under its access type. `recordCountersOmitted`
names a PPPoE session `pppoe:<interface>-<pppoe-session-id> <acct-session-id>`.
`pppoe.Subsystem` records on the admission the cause of each end it starts
(Admin Reset for a Disconnect-Request, the two timer causes), `handlePADT`
records User Request, and `withdrawSubscriber` publishes that cause, or PPP's,
in `SessionDownPayload.Cause`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/l2tp/l2tp-10-metrics.md` - the design document `internal/component/l2tp/metrics.go` and `authradius/metrics.go` declare
  → Decision: per Thomas's 2026-11-24 owner decisions, this spec departs from the page's `ze_l2tp_session_*` naming and 5-label set by renaming the six per-session series to `ze_subscriber_session_*` with an `access_type` (`l2tp` / `pppoe`) label (no compatibility alias) while keeping per-subscriber metrics enabled by default.
  → Constraint: late metrics registry binding through `registry.InjectPluginMetrics` and clean `Stop`/`unwindLocked` detachment must continue to hold for L2TP-only, PPPoE-only, and concurrent daemons.
- [ ] `docs/architecture/l2tp/subscriber-session-model.md` - the subscriber record, registry and event namespace both transports share
  → Constraint: the poller reads `subscriber.DefaultRegistry`, never a transport's private table, and counters come from the session's original unit, never by interface name, wherever a counter source answers.
- [ ] `docs/research/l2tpv2-ze-integration.md` - the design document `internal/component/l2tp/subsystem.go` declares
  → Constraint: RADIUS accounting stays inside the `l2tp-auth-radius` plugin over the EventBus with no reactor coupling.
- [ ] `docs/architecture/l2tp/bng-1-radius-attributes.md` - what an Accounting-Request carries and what each teardown path reports
  → Constraint: its "What every Accounting-Request carries" table omits the six traffic-counter rows (octets, packets, Gigawords) that `buildAcctPacket` sends, and its teardown-cause table has no row for a PPPoE access interface removed or disabled by a reload or for the PPPoE subsystem stopping; this spec adds them.
- [ ] `docs/architecture/l2tp/bng-5-pppoe.md` - the design document the PPPoE subsystem declares
  → Constraint: kernel PPPoE counters come from the created unit's original generation-bound reader and VPP PPPoE counters from the session handle's VPP stats segment; neither reads by interface name.
- [ ] `docs/architecture/doctor-and-health-checks.md` - runtime doctor checks and problem-site doctor codes
  → Constraint: every `Warn`/`Error` log line and `report.RaiseWarningFix` names a code declared on a doctor check.
- [ ] `docs/architecture/testing/qemu-integration.md` - guest `netnsSelections` discovery for PPPoE functional tests
  → Constraint: `netnsSelections` in `internal/le/test/qemu/netns_linux.go` is an explicit list, so each new PPPoE `.ci` must be added to `netnsSelections["pppoe"]`.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2866.md` - RADIUS Accounting
  → Constraint: RFC 2866 Section 5.10 defines `Acct-Terminate-Cause` (Stop only) with Admin Reset (6) and Admin Reboot (7); the two PPPoE ends here report the value that is true of their path.

**Key insights:**
- On a PPPoE-only daemon, `l2tp.Subsystem` is not registered (`cmd/ze/hub/register_l2tp.go`), so the shared `ze_subscriber_session_*` stats poller must be acquired by both `l2tp.Subsystem` and `pppoe.Subsystem` rather than living inside L2TP startup alone.
- The two causes reuse the cause record `spec-lifecycle-invariants` puts on the PPPoE admission (R-15): the reload and stop paths record their cause before they stop PPP, as the Disconnect-Request handler does.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/l2tp/metrics.go` and `subsystem.go` - `bindL2TPMetrics` registers `ze_l2tp_session_{state,uptime_seconds,rx_bytes_total,tx_bytes_total,rx_packets_total,tx_packets_total}` with 5 labels (`sid`, `ifname`, `username`, `ip`, `caller_id`); `l2tpStatsPoller` walks only `s.reactors`, updates the four `ze_l2tp_{tunnels,sessions}_*` aggregate gauges and the six per-session series using `readStats(s.PppInterface)`, and keys `prev`/`prevKeys` by `PppInterface`; `startStatsPollerLocked` starts the poller only when L2TP reactors exist.
- [ ] `internal/component/l2tp/plugins/authradius/acct_health.go` - `recordCountersOmitted` logs a warning with `codeRADIUSAccountingCounters` and raises a runtime doctor warning on `l2tp-radius-accounting`, with no Prometheus counter incremented.
- [ ] `internal/component/l2tp/plugins/authradius/metrics.go` - `bindRADIUSMetrics` registers `ze_radius_up`, `ze_radius_auth_sent_total`, `ze_radius_acct_sent_total`, and `ze_radius_interim_sent_total`; no counter for omitted accounting counters.
- [ ] `internal/component/l2tp/pppoe/subsystem.go` - `stopLocked` stops the PPP driver (`pppDriver.Stop`) and closes the remaining admissions (`closeAdmissions`); `subscriberSession` sets `PppInterface = snap.Identity.InterfaceName` and `onSessionIPAssigned` adds the session to `DefaultRegistry` before it emits `subevents.SessionIPAssigned`; no per-session Prometheus stats poller is acquired.
- [ ] `internal/component/l2tp/pppoe/subsystem_reload.go` - `Reload` takes the server of each removed access interface out of service (`quiesceRemovedServers`, every server when `enabled false` or no interface is left), `closeInterface` ends each of its sessions with a PADT and a PPP stop that carries no cause of its own, and with nothing left to run `Reload` calls `stopLocked`.
- [ ] `cmd/ze/hub/register_l2tp.go` - `registerL2TPSubsystem` skips registering `l2tp.Subsystem` when `l2tp` is disabled and has no listeners, while `registerPPPoESubsystem` always registers `pppoe.Subsystem`.
- [ ] `internal/le/test/qemu/netns_linux.go` - `netnsSelections` lists the PPPoE functional tests explicitly under `netnsPPPoE`.

**Behavior to preserve:**
- L2TP-only metrics (`ze_l2tp_tunnels_active`, `ze_l2tp_sessions_{active,starting,finishing}`, `ze_l2tp_session_lcp_opened_total`, `ze_l2tp_relay_total`, CQM series) and `show l2tp session traffic` stay unchanged.
- Late metrics registry arrival via `registry.InjectPluginMetrics` and race-free `Stop`/`unwindLocked` teardown stay intact.
- Everything `spec-lifecycle-invariants` delivers on the accounting path: the record set, its counters, the causes AC-27 names, the omission rule and the finding subjects.
- `l2tp-auth-radius` stays a plugin over the EventBus with no import of `pppoe` and no reactor coupling.

**Behavior to change:**
- The six per-session Prometheus series are renamed from `ze_l2tp_session_*` to `ze_subscriber_session_*` with label set `access_type`, `sid`, `ifname`, `username`, `ip`, `caller_id` (no compatibility alias; enabled by default), polled from `subscriber.DefaultRegistry` by a shared refcounted subscriber stats poller acquired by both `l2tp.Subsystem` and `pppoe.Subsystem`, skipping sessions with empty `PppInterface`, keying per-session state by canonical `Session.ID`, reading counters through the counter source registered for the session's access type where it answers (falling back to `readStats`), and counting failed reads on `ze_subscriber_session_stats_read_errors_total{access_type}`.
- `recordCountersOmitted` increments `ze_radius_acct_counters_omitted_total{access_type}`.
- `closeInterface` records Admin Reset on the admission of each session it ends, and `stopLocked` records Admin Reboot on each live admission before `pppDriver.Stop`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Shared subscriber record and registry | `internal/component/l2tp/subscriber/session.go` (`Session`), `registry.go` (`Registry`), `service.go` (`DefaultRegistry`) | Tracks both L2TP and PPPoE subscriber sessions with `AccessType`, `ID`, `PppInterface`, `Username`, `IPv4Addr`, `MAC`, and `PPPKey()` | Extends: the shared `ze_subscriber_session_*` poller walks `DefaultRegistry.All()` |
| Per-access-type accounting counter source (after `spec-lifecycle-invariants`) | `internal/component/l2tp/subscriber/handler_registry.go` (the counter source D-2 and AC-24 add), `session_capture.go` (L2TP's), `pppoe/subsystem.go` (PPPoE's over `ppp.NetworkCounterReceipt`) | Answers a session's live and terminal original-unit counters by access type, for kernel and VPP sessions alike | Extends: the poller reads a session's counters through it where it answers, so no transport-specific branch enters the poller; `readStats` stays the fallback |
| L2TP stats poller and late metrics binding | `internal/component/l2tp/metrics.go` (`bindL2TPMetrics`, `registerLateL2TPMetrics`, `l2tpStatsPoller`), `subsystem.go` (`startStatsPollerLocked`, `onLateMetricsRegistry`) | Polls `s.reactors` for L2TP aggregate gauges and `ze_l2tp_session_*` series; defers binding via `registry.InjectPluginMetrics` when telemetry starts late | Extends and replaces the per-session half: keeps L2TP aggregate gauges on `l2tpStatsPoller`, replaces `ze_l2tp_session_*` with `ze_subscriber_session_*` (`access_type` label) polled from `subscriber.DefaultRegistry` through a refcounted poller acquired by both `l2tp.Subsystem` and `pppoe.Subsystem` |
| Omitted-counter reporting | `internal/component/l2tp/plugins/authradius/acct_health.go` (`recordCountersOmitted`, `codeRADIUSAccountingCounters`), `authradius/metrics.go` (`bindRADIUSMetrics`) | Logs and raises `doctor-radius-accounting-counters`; no Prometheus counter | Extends: registers and steps `ze_radius_acct_counters_omitted_total{access_type}` |
| PPPoE end cause recorded on the admission (after `spec-lifecycle-invariants`) | `pppoe/subsystem.go` (the cause the subsystem records before it stops PPP, published by `withdrawSubscriber`), `pppoe/server.go` (`handlePADT`) | Carries the cause of an end the subsystem starts into `SessionDownPayload.Cause` in place of PPP's NAS Request | Extends: `closeInterface` and `stopLocked` record their causes the same way |
| Interface statistics with baseline | `internal/component/iface/dispatch.go` (`GetStats`), `internal/component/iface/counters.go` (`baselineStore.applyBaseline`) | Reads Linux netdev statistics by interface name with baseline subtraction | Does not apply to accounting; remains the poller's fallback when no counter source answers (standalone unit tests) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a help string or a completion table elsewhere" | agrees | The poller reads counters through the source each transport registers by `AccessType` in `l2tp/subscriber`, with no per-transport switch; both subsystems acquire the shared poller themselves. |
| `ai/doors/access-security.md` | Boundaries | the door covering `internal/component/l2tp/metrics.go`, `subsystem.go`, `pppoe/subsystem.go`, `pppoe/subsystem_reload.go`, `authradius/acct_health.go`, `authradius/metrics.go` | "Subscriber auth, pool and shaper reach a session through `l2tp/subscriber` handler registries" | agrees | Per-session telemetry reaches a session through `subscriber.DefaultRegistry` and the counter source registered in `l2tp/subscriber`, so L2TP and PPPoE share one path. |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/test/qemu/netns_linux.go`, `test/pppoe/pppoe-session-metrics.ci`, `test/pppoe/accounting-admin-causes.ci` | "A `.ci` that needs a Linux kernel feature carries `option=needs-linux`" | agrees | Both new `.ci` files carry `option=needs-linux` and are added to `netnsSelections["pppoe"]`. |
| `docs/research/l2tpv2-ze-integration.md` | 6. Plugin Ecosystem | the `// Design:` page of `internal/component/l2tp/subsystem.go`; a page this spec modifies | "Policy decisions are plugins. The L2TP subsystem provides the protocol engine; plugins control what happens at decision points." | agrees | The omitted-counter counter lives in `l2tp-auth-radius`; this spec updates the page's stats poller section for the shared subscriber poller. |
| `docs/architecture/l2tp/subscriber-session-model.md` | Decisions | the `// Design:` page of `authradius/acct_health.go` | "A lifecycle consumer subscribes to the subscriber topic alone, never to both topics." | agrees | The poller reads the shared registry; `acct_health.go` changes only to step a Prometheus counter. |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | What each teardown path reports | a page this spec modifies | "Each teardown site names the cause that is TRUE of its own path." | agrees | A reload's interface removal is an administrative end (Admin Reset) and the PPPoE subsystem stopping ends service on the NAS (Admin Reboot); the table gains both PPPoE rows, and "What every Accounting-Request carries" gains the six traffic-counter rows `buildAcctPacket` already sends. |
| `docs/architecture/l2tp/l2tp-10-metrics.md` | Decisions | the `// Design:` page of `internal/component/l2tp/metrics.go` and `authradius/metrics.go`; a page this spec modifies | "The metric families are `ze_l2tp_*` and `ze_radius_*`." | departs | Per Thomas's 2026-11-24 owner decision, the six per-session series are renamed from `ze_l2tp_session_*` to `ze_subscriber_session_*` (pre-release; no compatibility alias) and paired with `ze_subscriber_session_stats_read_errors_total`; L2TP-only tunnel/session aggregate gauges and CQM metrics remain `ze_l2tp_*`. |
| `docs/architecture/l2tp/l2tp-10-metrics.md` | Decisions | the `// Design:` page of `internal/component/l2tp/metrics.go`; a page this spec modifies | "Per-session labels are `sid`, `ifname`, `username`, `ip` and `caller_id`." | departs | Per Thomas's 2026-11-24 owner decision, per-session series gain an `access_type` (`l2tp` / `pppoe`) label (`access_type`, `sid`, `ifname`, `username`, `ip`, `caller_id`) and remain enabled by default; `l2tp-10-metrics.md` is updated in the same change. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Decisions | the `// Design:` page of `pppoe/subsystem.go` and `pppoe/subsystem_reload.go`; a page this spec modifies | "Counters come from the created unit's original generation-bound reader; no interface-name callback or active-backend lookup replaces it." | agrees | The poller reads a PPPoE session's counters through the PPPoE counter source over its original unit or VPP handle, never by interface name. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | a page this spec modifies | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules: a live VPP that Ze cannot adopt is killed and restarted, so its exit proof always arrives and retires the retained owners" | agrees | This spec does not modify VPP API loss detection, adoption, or process kill/restart. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | a page this spec modifies | "When Ze adopts the VPP, retained owners are read back by exact identity over the new connection of the same pidfd-proven process, and cleaned there (option C)" | agrees | This spec does not alter retained-owner readback or cleanup authority. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | a page this spec modifies | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions. A declared loss is never adopted: Ze kills the process through the retained pidfd, waits for its exit proof, restarts and reconfigures VPP as at boot, and PPPoE tears its sessions down per OD-2 and lets subscribers redial. The provider holds the process lease, which gives the identity proof, the kill and the exit proof. This narrows the row "When Ze adopts the VPP" to the single timer, and the D-1 row's "cannot adopt" to every declared loss" | agrees | Superseded by the two-form recovery row below; this spec leaves VPP adoption, process-lease identity, and OD-2 session teardown untouched. |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | a page this spec modifies | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms. Form (1), inside the reconnect-and-verify limit that follows the failed alive test: the same pidfd-proven process answering with the data Ze configured is enough to adopt it, and the PPPoE sessions are kept. The retained owners are read back by exact identity over the new connection of that process and cleaned there (option C), as part of the background reconciliation; a mismatch it finds is repaired, never treated as a loss. Form (2), a forced restart: Ze kills the process through the retained pidfd, waits for its exit proof, restarts and reconfigures VPP as at boot, and PPPoE tears its sessions down per OD-2 and lets subscribers redial. The provider holds the process lease, which gives the identity proof, the kill and the exit proof. This supersedes the row "Adoption happens only inside the single VPP loss timer" (the single timer, adoption on a full readback match, and "a declared loss is never adopted"), and narrows the D-1 row and the row "When Ze adopts the VPP" to these two forms" | agrees | This spec leaves both VPP recovery forms, pidfd verification, background reconciliation, and OD-2 teardown unchanged; kept sessions keep their poller series. |
| `docs/architecture/doctor-and-health-checks.md` | Every problem site names a doctor code | anchored to `internal/component/l2tp/subsystem.go` | "A site is covered when its code is one that a doctor check declares." | agrees | No warning site is added: poller read failures log at `Debug` and step `ze_subscriber_session_stats_read_errors_total`. |
| `docs/architecture/l2tp/l2tp-9-observer.md` | Decisions | anchored to `internal/component/l2tp/subsystem.go` | "" | silent | This spec does not touch the L2TP CQM observer, event rings, or echo RTT buckets; `l2tp/subsystem.go` changes only the stats-poller lifecycle. |
| `docs/architecture/testing/qemu-integration.md` | The two entry points | the `// Design:` page of `internal/le/test/qemu/netns_linux.go` | "`netns` uses the explicit named populations in `netnsSelections`; selecting a suite does not run every test in its directory." | agrees | `pppoe-session-metrics` and `accounting-admin-causes` are added explicitly to `netnsSelections["pppoe"]`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The poll tick of the shared subscriber stats poller (`ze.l2tp.metrics.poll-interval`, default 30s), acquired by `l2tp.Subsystem.Start` or `pppoe.Subsystem.startLocked`.
- An accounting record sent without counters (`recordCountersOmitted`).
- A reload that removes or disables a PPPoE access interface (`pppoe.Subsystem.Reload`, `closeInterface`), and `pppoe.Subsystem.Stop` (`stopLocked`).

### Transformation Path
1. **Poller lifecycle:** `l2tp.Subsystem.Start` and `pppoe.Subsystem.startLocked` each acquire the shared subscriber stats poller and release it on stop; the poller runs while at least one holds it. `l2tp.Subsystem` keeps its own `l2tpStatsPoller` for the four `ze_l2tp_{tunnels,sessions}_*` aggregate gauges. Both use `registry.InjectPluginMetrics` when the metrics registry arrives after subsystem start.
2. **Per-session polling:** on each tick the poller snapshots `subscriber.DefaultRegistry.All()`. For each session with non-empty `PppInterface` it computes labels `(access_type, sid, ifname, username, ip, caller_id)`, sets `ze_subscriber_session_state` (`authenticating=1`, `configuring=2`, `active=3`, `terminating=4`, `unknown=0`) and `ze_subscriber_session_uptime_seconds`, and reads counters through the counter source registered for the session's access type (falling back to `readStats(sess.PppInterface)` when none answers). On a read error it increments `ze_subscriber_session_stats_read_errors_total{access_type}` and skips the counter delta rather than emitting zeros. A canonical `Session.ID` gone from `DefaultRegistry` has its six series deleted on the next tick.
3. **Omitted counters:** `recordCountersOmitted` increments `ze_radius_acct_counters_omitted_total{access_type}` beside its log line and doctor finding.
4. **Administrative ends:** `closeInterface` records Admin Reset on each session's admission before it ends the session; `stopLocked` records Admin Reboot on each live admission before `pppDriver.Stop`. `withdrawSubscriber` publishes the recorded cause in `SessionDownPayload.Cause`, and `acct.go` encodes it in the Stop.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| L2TP / PPPoE subsystem → shared stats poller | Refcounted acquire/release in `internal/component/l2tp/metrics.go` | No |
| Stats poller → `l2tp/subscriber` | `subscriber.DefaultRegistry.All()` and the counter source registered by access type | No |
| PPPoE subsystem → `l2tp-auth-radius` | `subevents.SessionDown` over the EventBus carrying `Cause` | No |
| Ze → Prometheus scraper | `/metrics` exposition of `ze_subscriber_session_*`, `ze_subscriber_session_stats_read_errors_total`, `ze_radius_acct_counters_omitted_total` | No |
| Ze → RADIUS accounting server | Accounting-Stop `Acct-Terminate-Cause` (RFC 2866 Section 5.10) | No |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `cmd/`, `test/`, and `docs/` for `ze_l2tp_session_`, `newL2TPStatsPoller`, `l2tpStatsPoller` and `ze.l2tp.metrics.poll-interval` (positive control: `internal/component/l2tp/metrics.go` `bindL2TPMetrics` for `ze_l2tp_session_*`). Two wires change: the six per-session Prometheus metric names and labels (per the 2026-11-24 owner decision), and the `Acct-Terminate-Cause` value of two PPPoE ends.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Prometheus `/metrics` exposition (`ze_subscriber_session_*`) | writer | `internal/component/l2tp/metrics.go` (`bindL2TPMetrics`, the shared subscriber poller); `internal/component/l2tp/plugins/authradius/metrics.go` (`bindRADIUSMetrics`) | `bindL2TPMetrics` registers the six `ze_l2tp_session_*` series; `ze_l2tp_session_lcp_opened_total` is separate and L2TP-only | Rename the six series to `ze_subscriber_session_*` with an `access_type` label (no compatibility alias); add `ze_radius_acct_counters_omitted_total` and `ze_subscriber_session_stats_read_errors_total`; preserve `ze_l2tp_session_lcp_opened_total` and `ze_l2tp_{tunnels,sessions}_*` |
| Prometheus `/metrics` exposition (`ze_subscriber_session_*`) | reader | External Prometheus scrapers and dashboards (outside repo); `internal/component/l2tp/metrics_test.go`; `docs/guide/l2tp.md`; `docs/guide/pppoe.md`; `docs/architecture/l2tp/l2tp-10-metrics.md`; `test/pppoe/pppoe-session-metrics.ci` | Grep found no `.ci` or Go consumer of `ze_l2tp_session_{state,uptime_seconds,rx_*,tx_*}` outside `metrics.go`, `metrics_test.go`, an `observability_initiator_test.go` comment, and `docs/guide/l2tp.md` | Update `metrics_test.go` and the docs to the new names and `access_type` label; external scrapers adopt the pre-release rename per owner decision |
| RADIUS Accounting-Stop `Acct-Terminate-Cause` of a PPPoE session | writer | `internal/component/l2tp/pppoe/subsystem.go` (`stopLocked`), `subsystem_reload.go` (`closeInterface`), through `withdrawSubscriber` and `acct.go` `buildAcctPacket` | After `spec-lifecycle-invariants` these ends report NAS Request | Change: Admin Reset (6) for a reload's interface removal or disable, Admin Reboot (7) for the subsystem stopping |
| RADIUS Accounting-Stop `Acct-Terminate-Cause` of a PPPoE session | reader | External RADIUS accounting server (FreeRADIUS); `pppoe-accounting-freeradius` | Standard RFC 2866 decoder | Preserve encoding; values asserted by `test/pppoe/accounting-admin-causes.ci` and the extended interop scenario |

### Integration Points
- `internal/component/l2tp/metrics.go` and `subsystem.go` - own `ze_subscriber_session_*` registration, the shared refcounted subscriber stats poller lifecycle, and `ze_subscriber_session_stats_read_errors_total`.
- `internal/component/l2tp/pppoe/subsystem.go`, `subsystem_reload.go` - acquire/release the shared poller, and record Admin Reboot and Admin Reset on the admission.
- `internal/component/l2tp/plugins/authradius/acct_health.go`, `metrics.go` - count omitted counters on `ze_radius_acct_counters_omitted_total`.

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
| A-1 | A PPPoE session's `pppN` interface name is in `DefaultRegistry` before `SessionIPAssigned` is emitted | `pppoe/subsystem.go`: `subscriberSession` sets `PppInterface = snap.Identity.InterfaceName`, and `onSessionIPAssigned` calls `DefaultRegistry.Add` before it emits `subevents.SessionIPAssigned` | The poller sees an empty interface for a live session | Read at HEAD 2026-11-29 | confirmed |
| A-3 | Nothing outside `l2tp/subsystem.go` and `l2tp/metrics_test.go` depends on `newL2TPStatsPoller` taking a reactor list | Grep across `internal/`, `cmd/`, `test/`, and `docs/` for `newL2TPStatsPoller` and `l2tpStatsPoller` | Changing poller ownership could break another consumer | Grep found only `l2tp/metrics.go`, `l2tp/subsystem.go` and `l2tp/metrics_test.go` | confirmed |
| A-5 | The counter source `spec-lifecycle-invariants` registers can answer a live reading for a registry session outside an accounting task | `spec-lifecycle-invariants` AC-24 defines the source for the accounting task, selected by `SubscriberID` and `NetworkLifetime` | The poller keeps `readStats` for every session, and a renamed or reused `pppN` can show another session's counters | Re-read the source's selector once `spec-lifecycle-invariants` lands | unvalidated |
| A-6 | After `spec-lifecycle-invariants`, `closeInterface` and `stopLocked` end a session through a PPP stop that publishes NAS Request unless a cause is recorded | `spec-lifecycle-invariants` R-15 and AC-27; `closeInterface` calls `handleSessionDown` then stops the PPP attempt, and `stopLocked` calls `pppDriver.Stop` | The cause record has no effect on these paths | Re-read `pppoe/subsystem.go` and `subsystem_reload.go` once it lands | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-2 | A PPPoE-only daemon never starts the stats poller because `l2tp.Subsystem` is not registered when `l2tp` is unconfigured (`cmd/ze/hub/register_l2tp.go`) | `ze_subscriber_session_*` absent from `/metrics` on a PPPoE-only BNG | Acquire/release the shared poller from BOTH `l2tp.Subsystem` and `pppoe.Subsystem` with reference counting and `registry.InjectPluginMetrics` late binding, and test PPPoE-only startup and teardown explicitly |
| R-3 | Per-session Prometheus labels scale cardinality linearly with subscriber count when PPPoE joins | Scrape size grows with concurrent subscribers | Recorded owner decision (2026-11-24): keep per-subscriber metrics enabled by default; delete stale series on the next poll tick, and key poller state by canonical `Session.ID` so reused `pppN` names never leak orphan series |
| R-7 | Lock-order deadlock if stats polling holds a subsystem mutex while a transport callback or `Subsystem.Stop` runs | `-race` test hangs during concurrent Stop and polling | The poller copies `DefaultRegistry.All()` before any counter read and holds no registry, table or subsystem lock while reading |
| R-8 | `stopLocked` records Admin Reboot after the accounting plugin already retired the session (its own Admin Reboot Stop), so a second Stop is sent | Two Stops for one `Acct-Session-Id` | `acct.go` sends no Stop for a session it retired; the unit test asserts one Stop per session on daemon stop |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Prometheus dashboards scraping per-session metrics could miss sessions or see stale series, and a PPPoE Stop could carry the wrong cause. The pre-release metric rename (`ze_l2tp_session_*` -> `ze_subscriber_session_*` with `access_type` label, no compatibility alias) is intentional and approved by Thomas on 2026-11-24. |
| How is it reverted? | Single commit revert. No config migration and no RADIUS wire-format change. |
| Who else touches this path? | `plan/release/fixes/spec-lifecycle-invariants.md` (Depends) owns PPPoE RADIUS accounting (D-2) and its Task and Blast Radius name this split; `plan/post-release/features/spec-pppoe-vpp-dataplane.md` (AC-17) owns the accounting counters of a VPP PPPoE session; `plan/post-release/features/spec-subscriber-utilisation-has-no-operator-view.md` and `spec-subscriber-traffic-additional-views.md` depend on this spec. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A PPPoE session live on a PPPoE-only daemon when the poller runs | → | `pppoe.Subsystem` acquires shared subscriber poller → `subscriber.DefaultRegistry` → `ze_subscriber_session_*` (`metrics.go`) | `TestPollerPublishesPPPoESessionSeriesOnPPPoEOnlyDaemon`, `test/pppoe/pppoe-session-metrics.ci` |
| An accounting record sent without counters | → | `recordCountersOmitted` (`acct_health.go`) → `ze_radius_acct_counters_omitted_total` (`authradius/metrics.go`) | `TestAccountingOmittedCountersStepPrometheusCounter` |
| A reload that disables a PPPoE access interface | → | `closeInterface` records Admin Reset → `subevents.SessionDown` → Accounting-Stop | `test/pppoe/accounting-admin-causes.ci` |

## Acceptance Criteria

The ids are this spec's original ones; AC-1, AC-2 and AC-3 moved whole to `spec-lifecycle-invariants`, and AC-4, AC-6, AC-7 and AC-9 keep only the part it does not deliver.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-4 | A PPPoE session with RADIUS accounting ends because a reload removed or disabled its access interface, or because the PPPoE subsystem stopped | Its Stop carries `Acct-Terminate-Cause` Admin Reset (6) for the reload's removal or disable and Admin Reboot (7) for the subsystem stopping, and exactly one Stop is sent per session | When the accounting plugin itself stops first, its retirement Stop (Admin Reboot) is the session's one Stop, as for L2TP today |
| AC-5 | A PPPoE session is live when the subscriber stats poller runs (on a PPPoE-only daemon or a concurrent L2TP+PPPoE daemon, with per-subscriber metrics enabled by default) | Prometheus exposes `ze_subscriber_session_state`, `ze_subscriber_session_uptime_seconds`, `ze_subscriber_session_rx_bytes_total`, `ze_subscriber_session_tx_bytes_total`, `ze_subscriber_session_rx_packets_total`, and `ze_subscriber_session_tx_packets_total` with label `access_type="pppoe"` alongside `sid`, `ifname`, `username`, `ip`, and `caller_id`, and deletes those series on the next poll tick after teardown; no `ze_l2tp_session_{state,uptime_seconds,rx_*,tx_*}` series are registered | `ze_l2tp_session_lcp_opened_total`, `ze_l2tp_tunnels_active`, `ze_l2tp_sessions_{active,starting,finishing}`, and CQM metrics remain `ze_l2tp_*` because they are L2TP-specific |
| AC-6 | An L2TP subscriber runs before and after this change | Its per-session Prometheus metrics report the same values under `ze_subscriber_session_*` with `access_type="l2tp"` | The rename from `ze_l2tp_session_*` with no compatibility alias is approved by Thomas's 2026-11-24 owner decision |
| AC-7 | An accounting record of either access type is sent without counters, or a poller counter read fails | `ze_radius_acct_counters_omitted_total{access_type}` increments once per such record; a failed poller read skips the counter delta and increments `ze_subscriber_session_stats_read_errors_total{access_type}`, never publishing zero | The record itself, its log line and its `doctor-radius-accounting-counters` finding are `spec-lifecycle-invariants`' (AC-24, AC-28) |
| AC-8 | A subscriber session in `subscriber.DefaultRegistry` still has an empty `PppInterface` when the stats poller runs | The poller publishes no `ze_subscriber_session_*` series for that session until `PppInterface` is populated, then publishes real series | None: sessions with empty `PppInterface` never emit placeholder zero series |
| AC-9 | A PPPoE session and an L2TP session are live concurrently with identical numeric `(ifindex, sid)` and `(tunnelID, sessionID)` pairs | They publish distinct `ze_subscriber_session_*` series, distinguished by `access_type` and keyed by canonical `Session.ID`, with no cross-attribution of counters or deletion | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Graphs L2TP and PPPoE subscriber throughput from Prometheus using one metric family | `subscriber.DefaultRegistry` -> shared subscriber stats poller -> `ze_subscriber_session_*` with `access_type="pppoe"\|"l2tp"` | `TestPollerPublishesPPPoESessionSeriesOnPPPoEOnlyDaemon`, `TestPollerSeparatesTwoAccessTypes`, `test/pppoe/pppoe-session-metrics.ci` |
| 2 | Alerts on accounting records sent without counters | `recordCountersOmitted` -> `ze_radius_acct_counters_omitted_total{access_type}` | `TestAccountingOmittedCountersStepPrometheusCounter` |
| 3 | Reads why a PPPoE session's billing stopped after a maintenance reload | Reload disables the access interface -> Admin Reset on the Stop | `test/pppoe/accounting-admin-causes.ci`, `pppoe-accounting-freeradius` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPPPoEReloadRemovalAndStopCauses` | `internal/component/l2tp/pppoe/subsystem_test.go` | AC-4: a reload that removes or disables an access interface publishes `SessionDownPayload.Cause` Admin Reset for each of its sessions, and `Stop` publishes Admin Reboot | |
| `TestAccountingOneStopOnDaemonStop` | `internal/component/l2tp/plugins/authradius/acct_test.go` | AC-4, R-8: a session ended by `Stop` while accounting is attached sends one Stop | |
| `TestAccountingOmittedCountersStepPrometheusCounter` | `internal/component/l2tp/plugins/authradius/acct_health_test.go` | AC-7: each record sent without counters increments `ze_radius_acct_counters_omitted_total` under its `access_type` | |
| `TestPollerPublishesPPPoESessionSeriesOnPPPoEOnlyDaemon` | `internal/component/l2tp/metrics_test.go` | AC-5, R-2: acquiring the shared subscriber poller without `l2tp.Subsystem` publishes `ze_subscriber_session_*` with `access_type="pppoe"` and deletes series after teardown (including late metrics registry arrival and Stop safety) | |
| `TestPollerSkipsSessionWithoutInterface` | `internal/component/l2tp/metrics_test.go` | AC-8: a registry session with empty `PppInterface` emits no `ze_subscriber_session_*` series | |
| `TestPollerSeparatesTwoAccessTypes` | `internal/component/l2tp/metrics_test.go` | AC-5, AC-6, AC-9: concurrent L2TP and PPPoE sessions publish separate series with `access_type="l2tp"` and `access_type="pppoe"`, zero cross-attribution, and no legacy `ze_l2tp_session_{state,uptime_seconds,rx_*,tx_*}` series | |
| `TestPollerCountsStatsReadErrorsWithoutZeroing` | `internal/component/l2tp/metrics_test.go` | AC-7: a failed stats read increments `ze_subscriber_session_stats_read_errors_total{access_type}` and does not emit zero counters or corrupt prior snapshots | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `ze.l2tp.metrics.poll-interval` | positive Go duration (`parsePollInterval`) | positive duration (default 30s) | `<= 0` or unparseable falls back to 30s default | N/A |
| Poller counter delta | 0 upward (`curr >= prev`) | 0 on an idle session | `curr < prev` skips the delta and steps the read-error counter (no unsigned underflow) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `pppoe-session-metrics` | `test/pppoe/pppoe-session-metrics.ci` | An operator runs a PPPoE-only daemon (`option=needs-linux`, listed in `netnsSelections["pppoe"]`), connects a subscriber, passes traffic, and scrapes `/metrics` for `ze_subscriber_session_*` with `access_type="pppoe"` and non-zero byte counters, then sees the series gone after teardown | |
| `accounting-admin-causes` | `test/pppoe/accounting-admin-causes.ci` | An operator disables a PPPoE access interface by a reload (`option=needs-linux`, listed in `netnsSelections["pppoe"]`) and the RADIUS server receives one Stop with `Acct-Terminate-Cause` Admin Reset | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `pppoe-accounting-freeradius` (created by `spec-lifecycle-invariants`) | `test/interop-pppoe/` | accel-ppp + FreeRADIUS | Extended with a reload that disables the access interface: FreeRADIUS records the Stop with Admin-Reset, and goes red when the recorded cause is reverted | |

## Files to Modify
- `internal/component/l2tp/metrics.go` - rename per-session series to `ze_subscriber_session_*` with `access_type` label (no compatibility alias), register `ze_subscriber_session_stats_read_errors_total`, poll `subscriber.DefaultRegistry` keyed by canonical `Session.ID` (reading through the registered counter source, `readStats` as fallback), and expose refcounted shared poller acquire/release
- `internal/component/l2tp/subsystem.go` - keep the L2TP aggregate gauge poller and acquire/release the shared subscriber stats poller (including late metrics registry binding and clean Stop/unwind)
- `internal/component/l2tp/pppoe/subsystem.go` - acquire/release the shared subscriber stats poller; `stopLocked` records Admin Reboot on each live admission before `pppDriver.Stop`
- `internal/component/l2tp/pppoe/subsystem_reload.go` - `closeInterface` records Admin Reset on the admission of each session it ends, before `handleSessionDown`
- `internal/component/l2tp/plugins/authradius/acct_health.go` - `recordCountersOmitted` increments `ze_radius_acct_counters_omitted_total`
- `internal/component/l2tp/plugins/authradius/metrics.go` - register `ze_radius_acct_counters_omitted_total` labelled by `access_type`
- `internal/le/test/qemu/netns_linux.go` - add `"pppoe-session-metrics"` and `"accounting-admin-causes"` to `netnsSelections` under `netnsPPPoE`
- `test/interop-pppoe/` (`pppoe-accounting-freeradius`) - add the interface-disable teardown and its Admin-Reset check
- `docs/research/l2tpv2-ze-integration.md` - update the stats poller sections for the shared subscriber poller
- `docs/architecture/l2tp/l2tp-10-metrics.md` - document the `ze_subscriber_session_*` rename, `access_type` label, default-enabled cardinality decision, shared registry poller, `ze_radius_acct_counters_omitted_total`, and `ze_subscriber_session_stats_read_errors_total`
- `docs/architecture/l2tp/bng-1-radius-attributes.md` - add the six traffic-counter rows to "What every Accounting-Request carries", and the two PPPoE rows (interface removed or disabled by a reload: Admin Reset 6; PPPoE subsystem stopping: Admin Reboot 7) to "What each teardown path reports"
- `docs/architecture/l2tp/bng-5-pppoe.md` - document the shared subscriber stats poller lifecycle and the two administrative causes
- `docs/guide/l2tp.md` and `docs/guide/pppoe.md` - update per-session metric names to `ze_subscriber_session_*` with `access_type`, and document `ze_radius_acct_counters_omitted_total` and `ze_subscriber_session_stats_read_errors_total`
- `standards/rfc/short/rfc2866.md` - record the two PPPoE causes and their source anchors on the Section 5.10 row

## Files to Create
- `test/pppoe/pppoe-session-metrics.ci` - functional test of `ze_subscriber_session_*` for PPPoE on a PPPoE-only daemon
- `test/pppoe/accounting-admin-causes.ci` - functional test of the Admin Reset cause on a reload's interface disable

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No operator leaf or RPC is added; per-subscriber metrics stay enabled by default per Thomas's 2026-11-24 decision |
| YANG validation constraints | N-A | No new leaf |
| YANG custom validators | N-A | No new leaf |
| CLI commands/flags | N-A | Operator-facing counter views are owned by `plan/post-release/features/spec-subscriber-utilisation-has-no-operator-view.md` |
| CLI grammar (keyword before value) | N-A | No new command |
| Editor autocomplete | N-A | No new leaf |
| Functional test for new RPC/API | Yes | `test/pppoe/pppoe-session-metrics.ci`, `test/pppoe/accounting-admin-causes.ci` (and `netnsSelections`) |
| Pipe completeness | N-A | No new command output |
| Env var registration | N-A | Reuses existing `ze.l2tp.metrics.poll-interval` (`internal/component/l2tp/config.go`) |
| Doctor check for runtime dependencies | N-A | No new file path, socket, port, kernel module, binary, or sysctl |
| Doctor code per problem class | N-A | No new warning site; poller read errors log at `Debug` and step `ze_subscriber_session_stats_read_errors_total` |
| Prometheus counters/metrics | Yes | Renames six per-session series to `ze_subscriber_session_{state,uptime_seconds,rx_bytes_total,tx_bytes_total,rx_packets_total,tx_packets_total}` with labels `access_type`, `sid`, `ifname`, `username`, `ip`, `caller_id` (`internal/component/l2tp/metrics.go`); adds `ze_subscriber_session_stats_read_errors_total{access_type}` (`metrics.go`) and `ze_radius_acct_counters_omitted_total{access_type}` (`authradius/metrics.go`) |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/` entry rendering `docs/features.md` (PPPoE subscriber telemetry) |
| 2 | Config syntax changed? | No | No YANG config leaf added or changed |
| 3 | CLI command added/changed? | No | Operator CLI views belong to `plan/post-release/features/spec-subscriber-utilisation-has-no-operator-view.md` |
| 4 | API/RPC added/changed? | No | No RPC change |
| 5 | Plugin added/changed? | No | `l2tp-auth-radius` gains one Prometheus counter; its event subscriptions are `spec-lifecycle-invariants`' |
| 6 | Has a user guide page? | Yes | `docs/guide/pppoe.md` and `docs/guide/l2tp.md` |
| 7 | Wire format changed? | No | Encodings unchanged; two PPPoE Stop cause values change |
| 8 | Plugin SDK/protocol changed? | No | EventBus protocol unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc2866.md` Section 5.10 row: the two PPPoE causes, with source anchors and discrimination records |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` and `docs/labs/pppoe-interop.md` for the two `.ci` files and the extended scenario |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` (accel-ppp per-session PPPoE telemetry parity) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/l2tp/l2tp-10-metrics.md`, `docs/architecture/l2tp/bng-1-radius-attributes.md`, `docs/architecture/l2tp/bng-5-pppoe.md`, `docs/research/l2tpv2-ze-integration.md` |
| 13 | Route metadata keys added/changed? | No | No route metadata |
| 14 | Prometheus counters added/changed? | Yes | `docs/architecture/l2tp/l2tp-10-metrics.md`, `docs/guide/l2tp.md`, `docs/guide/pppoe.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registration changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED via `./le spec citation anchors` at implementation; the modified pages above are updated |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/l2tp.md` per-session metrics table, `bng-1-radius-attributes.md` teardown table |

## Design presentation

### What changes

PPPoE subscribers get the same per-session Prometheus metrics as L2TP subscribers, through one shared poller over the subscriber registry rather than L2TP-only wiring. Per Thomas's 2026-11-24 decisions, the six per-session series are renamed from `ze_l2tp_session_*` to `ze_subscriber_session_*` with an `access_type` (`l2tp` / `pppoe`) label (no compatibility alias), remain enabled by default, and run on L2TP-only, PPPoE-only, and concurrent BNG daemons alike. An accounting record sent without counters steps `ze_radius_acct_counters_omitted_total{access_type}`, a failed poller read steps `ze_subscriber_session_stats_read_errors_total{access_type}`, and two PPPoE ends report Admin Reset and Admin Reboot. PPPoE RADIUS accounting itself is `spec-lifecycle-invariants`'.

### Before and after

1. **Per-session Prometheus metrics (PPPoE-only, L2TP-only, and concurrent BNG)**
   - **Before:** `/metrics` exposes `ze_l2tp_session_{state,uptime_seconds,rx_bytes_total,tx_bytes_total,rx_packets_total,tx_packets_total}{sid,ifname,username,ip,caller_id}` for L2TP sessions only; PPPoE sessions never appear, and a PPPoE-only daemon never starts a stats poller.
   - **After:** `/metrics` exposes `ze_subscriber_session_{state,uptime_seconds,rx_bytes_total,tx_bytes_total,rx_packets_total,tx_packets_total}{access_type="l2tp"|"pppoe",sid,ifname,username,ip,caller_id}` for both access types on L2TP-only, PPPoE-only, and concurrent daemons, enabled by default, with no aliases. L2TP-only aggregate gauges, `ze_l2tp_session_lcp_opened_total`, and CQM metrics remain unchanged.
2. **Unreadable counters on Prometheus**
   - **Before:** a record sent without counters is logged and raised as `doctor-radius-accounting-counters` with no Prometheus counter; a failed poller read is skipped with no counter.
   - **After:** `ze_radius_acct_counters_omitted_total{access_type}` and `ze_subscriber_session_stats_read_errors_total{access_type}` count them.
3. **Administrative PPPoE ends**
   - **Before (after `spec-lifecycle-invariants`):** a PPPoE session ended by a reload that disables its access interface, or by the subsystem stopping, sends a Stop with NAS Request.
   - **After:** the Stop carries Admin Reset for the reload and Admin Reboot for the subsystem stopping.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `ze_l2tp_session_*` series names or publish compatibility aliases alongside `ze_subscriber_session_*` | Explicitly rejected by Thomas's 2026-11-24 owner decision (Ze is pre-release; an `l2tp` prefix over PPPoE sessions is misleading, and duplicate aliases double cardinality). |
| Gate per-subscriber Prometheus metrics behind an opt-in config flag | Explicitly rejected by Thomas's 2026-11-24 owner decision. |
| Start the subscriber stats poller only from `l2tp.Subsystem.Start` | Fails on PPPoE-only BNG deployments where `cmd/ze/hub/register_l2tp.go` does not register `l2tp.Subsystem`. |
| A poller-private counter seam beside the accounting counter source | Two declarations of one fact per transport; the poller reads the source `spec-lifecycle-invariants` registers. |
| Read poller counters from `iface.GetStats` by `pppN` name for every session | Interface names do not survive renames or unit-number reuse and cannot read VPP PPPoE session handles; kept only as the fallback. |

### Documents departed from

- `docs/architecture/l2tp/l2tp-10-metrics.md`, section `Decisions`:
  - Departs from `"The metric families are `ze_l2tp_*` and `ze_radius_*`."` — after this work, the page documents the `ze_subscriber_session_*` family (`state`, `uptime_seconds`, `rx_bytes_total`, `tx_bytes_total`, `rx_packets_total`, `tx_packets_total`, plus `ze_subscriber_session_stats_read_errors_total`) alongside the L2TP-only `ze_l2tp_*` family and `ze_radius_*` (including `ze_radius_acct_counters_omitted_total`), with no `ze_l2tp_session_*` compatibility aliases (per Thomas's 2026-11-24 owner decision).
  - Departs from `"Per-session labels are `sid`, `ifname`, `username`, `ip` and `caller_id`."` — after this work, the page documents the six-label set `access_type`, `sid`, `ifname`, `username`, `ip`, and `caller_id`, with `access_type` carrying `l2tp` or `pppoe`, enabled by default (per Thomas's 2026-11-24 owner decisions).

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- after `spec-lifecycle-invariants` lands, add the refcounted shared poller and have `pppoe.Subsystem` acquire it, with the failing wiring test first
   - Tests: `TestPollerPublishesPPPoESessionSeriesOnPPPoEOnlyDaemon`
   - Files: `internal/component/l2tp/metrics.go`, `internal/component/l2tp/subsystem.go`, `internal/component/l2tp/pppoe/subsystem.go`
   - Verify: `./le test unit pkg path ./internal/component/l2tp/` (main thread)
2. **Phase: Metric rename and poller behavior** -- rename to `ze_subscriber_session_*` with `access_type` (no alias), key by `Session.ID`, read through the counter source, skip empty `PppInterface`, add `ze_subscriber_session_stats_read_errors_total`
   - Tests: `TestPollerSkipsSessionWithoutInterface`, `TestPollerSeparatesTwoAccessTypes`, `TestPollerCountsStatsReadErrorsWithoutZeroing` (plus the existing late-metrics and concurrency tests in `metrics_test.go`)
   - Files: `internal/component/l2tp/metrics.go`
   - Verify: `./le test unit pkg path ./internal/component/l2tp/` and `./le test unit pkg path ./internal/component/l2tp/pppoe/` (main thread)
3. **Phase: Omitted-counter counter** -- register and step `ze_radius_acct_counters_omitted_total{access_type}`
   - Tests: `TestAccountingOmittedCountersStepPrometheusCounter`
   - Files: `internal/component/l2tp/plugins/authradius/acct_health.go`, `internal/component/l2tp/plugins/authradius/metrics.go`
   - Verify: `./le test unit pkg path ./internal/component/l2tp/plugins/authradius/` (main thread)
4. **Phase: Administrative causes** -- record Admin Reset in `closeInterface` and Admin Reboot in `stopLocked`
   - Tests: `TestPPPoEReloadRemovalAndStopCauses`, `TestAccountingOneStopOnDaemonStop`
   - Files: `internal/component/l2tp/pppoe/subsystem.go`, `internal/component/l2tp/pppoe/subsystem_reload.go`
   - Verify: `./le test unit pkg path ./internal/component/l2tp/pppoe/` (main thread)
5. **Phase: End-to-end proof, RFC records, and docs** -- add the two `.ci` files and their `netnsSelections` entries, extend `pppoe-accounting-freeradius`, prove red-then-green, record the RFC 2866 Section 5.10 discrimination entries, and update all listed docs
   - Tests: `test/pppoe/pppoe-session-metrics.ci`, `test/pppoe/accounting-admin-causes.ci`, `pppoe-accounting-freeradius`
   - Verify: `./le test qemu ci test test/pppoe/pppoe-session-metrics.ci`, `./le test qemu ci test test/pppoe/accounting-admin-causes.ci`, the interop scenario, `./le rfc record` / `./le rfc check`, and `./le doc check all` (main thread)

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC (AC-4..AC-9) has an implementation at file and symbol and a passing test |
| Feature completeness | A PPPoE subscriber reaches `ze_subscriber_session_*` on both PPPoE-only and concurrent L2TP+PPPoE daemons |
| Correctness | No series is published as zero for an unreadable counter; the two PPPoE ends carry Admin Reset and Admin Reboot, one Stop each |
| Naming | The six per-session series are named `ze_subscriber_session_*` with `access_type` and no compatibility alias; L2TP-only gauges remain `ze_l2tp_*` |
| Data flow | One shared poller over `subscriber.DefaultRegistry`; counters through the registered counter source; no `pppoe` import in `authradius` |
| Rule: `ai/rules/principles.md` | An unreadable counter is never reported as zero on Prometheus |
| Rule: `ai/rules/rfc-compliance.md` | `standards/rfc/short/rfc2866.md` Section 5.10 proves the two PPPoE causes with recorded red/green discrimination |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Shared poller covers L2TP and PPPoE (including PPPoE-only) | `TestPollerPublishesPPPoESessionSeriesOnPPPoEOnlyDaemon` and `TestPollerSeparatesTwoAccessTypes` pass; grep confirms zero `ze_l2tp_session_{state,uptime_seconds,rx_*,tx_*}` registrations remain |
| PPPoE functional path (`/metrics`) | `./le test qemu ci test test/pppoe/pppoe-session-metrics.ci` passes |
| No zero-on-failure on Prometheus | `TestPollerCountsStatsReadErrorsWithoutZeroing` and `TestAccountingOmittedCountersStepPrometheusCounter` pass |
| Administrative causes reach FreeRADIUS | `accounting-admin-causes.ci` and the extended `pppoe-accounting-freeradius` recorded red (cause reverted) and green |
| RFC summaries and docs current | `./le rfc check` and `./le doc check all` pass |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Counters come from kernel/VPP handles, never from peer frames; label values (`Username`, MAC) were validated at admission |
| Fail-closed guard | Poller read errors never advance counters with zero |
| Error leakage | Log lines name the access type, session identity, and error, never subscriber traffic content or shared secrets |
| Resource exhaustion | The poller copies `subscriber.DefaultRegistry.All()` under a short RLock and reads counters without holding any registry, table, or subsystem mutex; series for gone sessions are deleted on the next tick |
| Authorization | No new RADIUS attribute is emitted |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| Lint failure | Fix inline. If architectural -> DESIGN |
| Functional test fails | Check the AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Checking `cmd/ze/hub/register_l2tp.go` revealed that a PPPoE-only BNG never registers `l2tp.Subsystem`, so moving the per-session poller onto `subscriber.DefaultRegistry` inside `l2tp.Subsystem.Start` alone would still leave PPPoE-only deployments with zero per-session metrics; refcounted acquisition by both subsystems closes that gap.
- The counter source `spec-lifecycle-invariants` registers per access type is the one declaration of how a transport reads a session's original unit, so the poller reuses it rather than growing a second seam.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Rename `ze_l2tp_session_*` to `ze_subscriber_session_*` with `access_type` (`l2tp` / `pppoe`) label and no compatibility alias, enabled by default | Keep `ze_l2tp_session_*`, add a parallel `ze_pppoe_session_*` family, keep compatibility aliases, or gate behind an opt-in flag | Settled by Thomas's 2026-11-24 owner decisions: Ze is pre-release, one unified family avoids duplicate dashboards, no alias avoids doubled cardinality, and default-on matches existing L2TP behavior. |
| Share one refcounted subscriber stats poller acquired by both `l2tp.Subsystem` and `pppoe.Subsystem` | Start the poller only from `l2tp.Subsystem.Start` | On a PPPoE-only BNG, `l2tp.Subsystem` is not registered (`cmd/ze/hub/register_l2tp.go`), so both subsystems must be able to start and cleanly release the shared poller (including late metrics registry arrival). |
| Step `ze_radius_acct_counters_omitted_total{access_type}` on every record sent without counters | Rely on the log line and doctor finding alone | The finding names one session at a time; a counter gives an operator an alert across both access types. |
| Record Admin Reset and Admin Reboot on the admission before PPP is stopped | Let PPP name the cause | PPP sees only a stop it did not start and names NAS Request; RFC 2866 Section 5.10 has a value for each administrative end. |

## Known Limitations
- PPPoE RADIUS accounting (Start, Interim-Update, Stop, counters, the other causes) is owned by `plan/release/fixes/spec-lifecycle-invariants.md` (D-2).
- The accounting counters of a VPP PPPoE session are owned by `plan/post-release/features/spec-pppoe-vpp-dataplane.md` (AC-17).
- Operator-facing counter views (`show subscriber`, per-session detail counters, web UI, gNMI) are owned by `plan/post-release/features/spec-subscriber-utilisation-has-no-operator-view.md` and `spec-subscriber-traffic-additional-views.md`.
- The shaper keeps no dropped-byte counts (`internal/component/traffic/model.go` holds rates and burst only), so shaper drop counters are not part of this spec.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.
MUST document: validation rules, error conditions, state transitions, timer
constraints, message ordering, and every MUST/MUST NOT.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 2866 §5.10 | A PPPoE session ended by a reload's interface removal or disable reports Admin Reset (6), and one ended by the PPPoE subsystem stopping reports Admin Reboot (7), in its Stop only | `l2tp auth radius attributes exclude` keeps refusing mandatory attributes | `TestPPPoEReloadRemovalAndStopCauses`, `accounting-admin-causes.ci`, `pppoe-accounting-freeradius` | Existing `exclude_test.go` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions and Permitted Survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-4..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/l2tp/`, `./le test unit pkg path ./internal/component/l2tp/pppoe/`, `./le test unit pkg path ./internal/component/l2tp/plugins/authradius/`, the two `.ci` files through `./le test qemu ci test`, the extended interop scenario, `./le rfc check`, `./le doc check all`, and the scoped checks `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including outbound and inbound registration over hardcoding
- [ ] Critical Review passes (all checks in `ai/rules/quality.md`)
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
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/post-release/features/spec-pppoe-subscribers-produce-no-accounting-or-telemetry.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
