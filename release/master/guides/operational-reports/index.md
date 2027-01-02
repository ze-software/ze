# Operational Reports (`show warnings`, `show errors`)

Ze surfaces operator-visible issues from every subsystem through a single
**report bus** backed by two CLI commands. This page describes the operator
workflow. For the internal API and push contract used by subsystem authors,
see the [operational report bus](../../architecture/api/commands/index.md#operational-report-bus-ze-cmdshow-warnings-ze-cmdshow-errors).

## When to use which

Two severities, different meanings:

| You want to know... | Command | Severity |
|---------------------|---------|----------|
| "Is anything approaching a problem state right now?" | `ze show warnings` | `warning` (state) |
| "What just broke?" or "What went wrong recently?" | `ze show errors` | `error` (event) |

**Warnings** are state-based. They reflect a current condition. When the
condition resolves (prefix count drops back, peer is updated, etc.), the
warning disappears from the list automatically.

**Errors** are event-based. Each occurrence is a distinct entry. Errors
do not "resolve"; they age out of a bounded ring buffer. Operators
typically read errors chronologically from the top.

<!-- source: internal/core/report/report.go -- Severity contract in package godoc -->

## Quick start

```sh
ze show warnings                      # JSON of active warnings (newest-updated first)
ze show errors                        # JSON of recent error events (newest first)
ze show errors '|' limit operation <id>     # Filter recent errors to one operation ID
```

`show errors` accepts `| limit source <name>`, `| first <N>`, and the `| limit operation <id>` pipe filter to correlate error events with one reload or command operation.
<!-- source: internal/component/cmd/show/show.go -- handleShowErrors, filterIssuesByOpID -->

Both commands work against a running daemon and return JSON. Example:

```json
{
  "warnings": [
    {
      "source": "bgp",
      "code": "doctor-bgp-prefix-threshold",
      "severity": "warning",
      "subject": "10.0.0.1/ipv4/unicast",
      "message": "ipv4/unicast prefix count 8500 at or above warning threshold 8000 (max 10000)",
      "detail": {
        "family": "ipv4/unicast",
        "count": 8500,
        "warning": 8000,
        "maximum": 10000
      },
      "raised": "2026-04-07T14:22:11Z",
      "updated": "2026-04-07T14:58:03Z"
    }
  ],
  "count": 1
}
```

<!-- source: internal/core/report/report.go -- Issue struct JSON shape -->

## Entry fields

Every entry, regardless of severity or source, has the same shape:

| Field | What it tells you |
|-------|-------------------|
| `source` | Which subsystem raised it (`bgp`, `config`, `iface`, ...). Use this to filter or join with other diagnostics. |
| `network-instance` | Optional: the named [network instance](../network-instances/index.md) when the issue belongs to a VRF. Omitted for the default instance. |
| `code` | Stable identifier of the condition or event. Scripts should match on `code`, not `message`. |
| `severity` | `"warning"` or `"error"`. Same as the verb used to query. |
| `subject` | What the issue is about: usually a peer address, file path, or transaction id. Used as the primary "which thing is affected" key. |
| `message` | A one-line human-readable description. Safe for banners and dashboards. |
| `detail` | Optional structured context. Depends on the producer. See the code-specific tables below. |
| `fix` | Optional: the command that fixes the subject, when the producer knows one. `show doctor` shows it as the fix line of the event's row. |
| `raised` | RFC 3339 UTC timestamp of the first observation. |
| `updated` | For warnings, the most recent re-raise. For errors, equals `raised`. |

`network-instance`, `detail`, and `fix` are omitted entirely when empty, so consumers
should treat an absent key and an empty one as equivalent. An entry with no `fix` is
still listed by `show doctor`, with `show errors` or `show warnings` as its fix line.

<!-- source: internal/core/report/report.go -- Issue struct with json tags, normalizeNetworkInstance, copyDetail empty normalization, RaiseWarningFix, RaiseErrorFix -->

## BGP vocabulary

The tables below hold the BGP codes. Other subsystems push their own
(FIB, firewall, plugin, interface): [Health Checks](../system-readiness/index.md) lists
every code. Any subsystem can add its own by calling the push API documented
in the architecture reference.

When BGP raises a warning or error for a peer in a named
[network instance](../network-instances/index.md#bgp-in-a-network-instance), the entry
carries `network-instance` set to that instance's name, and warnings deduplicate
by `(source, network-instance, code, subject)`. Identical peer addresses in
`default` and a named instance keep separate entries, so resolving an issue in
one instance clears only that instance's entry. Printed `fix` commands use the
`network instance <name>` form.
<!-- source: internal/core/report/report.go -- warningKey, normalizeNetworkInstance -->

### Warnings (BGP)

| Code | Subject | Detail keys | Raised when | Cleared when |
|------|---------|-------------|-------------|--------------|
| `doctor-bgp-prefix-threshold` | `<peer-addr>/<afi>/<safi>` | `family`, `count`, `warning`, `maximum` | Per-family received prefix count crosses the configured warning threshold (set via `peer { session { family { ipv4/unicast { prefix { warning N ; } } } } }`) | Per-family count drops back below the threshold |
| `doctor-bgp-prefix-stale` | peer address | `updated` (ISO date of last refresh) | `peer { prefix { updated YYYY-MM-DD ; } }` is older than 180 days, checked at peer add time | Peer is removed, or peer is re-added with a fresher `updated` date (e.g., after a PeeringDB refresh) |
| `doctor-bgp-prefix-hold` | peer address | `family`, `reconnect` | A prefix limit stopped the session and the family asks for no reconnect, so the peer is held down until an operator acts | The peer stops or is recreated |
| `doctor-bgp-session-stuck` | peer address | `state` (the FSM state the session waits in) | The peer has not reached Established for 5 minutes | The peer reaches Established, stops, or is held down |
| `doctor-bgp-session-flap` | peer address | `transitions` | The session left Established 3 times within 5 minutes | A later transition finds the last 3 older than 5 minutes, or the peer stops |
| `doctor-bgp-eor-timeout` | peer address | `restart_time`, `pending`, `expected` | Not every negotiated family sent End-of-RIB within the Graceful Restart restart-time after Established | The last End-of-RIB arrives, the session leaves Established, or the peer stops |
| `doctor-bgp-router-id-shared` | peer address | `router-id`, `other-peer`, `peer-as` | The peer opened with a router-id that another peer of the same AS already used, and `bgp { session { allow-shared-router-id } }` is absent | The peer's session ends, or a reload sets the leaf to `true` |
| `doctor-bgp-op-queue-full` | peer address | `operation`, `queue-size`, `queue-max` | The peer's queue filled and Ze dropped the named announcement, withdrawal, teardown, or route-refresh marker. The fix names live-reloadable `behavior { op-queue-size }`. | No clear path exists in the reactor today |

<!-- source: internal/component/bgp/reactor/session_prefix.go -- raisePrefixThreshold, clearPrefixThresholdInInstance, raisePrefixStale, clearPrefixStale -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- raisePrefixStale call at AddPeer, clearPrefixStale call at RemovePeer -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- raisePrefixHold, clearPrefixHoldInInstance -->
<!-- source: internal/component/bgp/reactor/session_health.go -- onStateChange, startStuckTimerLocked, startEORTimer, recordFlapLocked, stop -->
<!-- source: internal/component/bgp/reactor/peer.go -- raiseOpQueueFull -->

### Errors (BGP)

| Code | Subject | Detail keys | Raised when |
|------|---------|-------------|-------------|
| `doctor-bgp-prefix-threshold` | `<peer-addr>/<afi>/<safi>` | — | A received UPDATE took the prefix count above the maximum. The incident gives the count, the maximum and the action Ze took. Repeated refusals for that peer and family produce one incident per minute. |
| `doctor-bgp-notification-sent` | peer address | `code`, `subcode`, `direction=sent` | Ze sends any BGP NOTIFICATION (RFC 4271 §4.5) to the peer. Includes all causes: operator teardown, hold-timer expiry, protocol error, prefix-max exceeded. |
| `doctor-bgp-notification-received` | peer address | `code`, `subcode`, `direction=received` | The peer sends a NOTIFICATION to ze. |
| `doctor-bgp-session-dropped` | peer address | `reason` (string: "tcp-failure" when the transport ended, "local-close" when ze closed the session and no NOTIFICATION reached the peer, "adj-rib-in-invalid" when ze could not publish some UPDATE the peer sent and no NOTIFICATION reached the peer) | An Established session ends WITHOUT a NOTIFICATION exchange (TCP loss, peer FIN, internal teardown without wire notification). Suppressed when a notification-sent or notification-received was already raised in the same session, when the session closed on a write budget expiry, which is raised as `doctor-bgp-peer-not-reading`, when its close met a held write path, which is raised as `doctor-bgp-write-path-held`, and when ze refused the session on its entry to Established, which is raised under the code of that refusal. |
| `doctor-bgp-send-hold-expired` | peer address | `duration` | The RFC 9687 Send Hold Timer expired: ze could send nothing to the peer for the whole duration, so it ended the session |
| `doctor-bgp-peer-not-reading` | peer address | `budget` (the write budget that passed, such as "30s") | Ze closes a session because the peer accepted no data for a whole write budget with its connection open. The event carries its fix. Raised in place of `doctor-bgp-session-dropped`, so one close gives one event. |
| `doctor-bgp-write-path-held` | peer address | `notification` ("not-sent") when a NOTIFICATION was due and the write path was held for its whole wait; otherwise `waited` (how long the close waited for the write path, such as "10s") | Ze closes a session while another writer still holds its write path: a route write blocked on a peer that stopped reading, or a writer that waits on a plugin. Ze fails that writer's socket write and closes the connection; what the writer had not sent is dropped. The event carries its fix. |
| `doctor-bgp-route-count-anomaly` | peer address | `before`, `after` | The peer's received prefix count drops by more than half in a single UPDATE |

<!-- source: internal/component/bgp/reactor/session_prefix.go -- raiseRouteCountAnomaly -->

<!-- source: internal/component/bgp/reactor/doctor_codes.go -- codeDoctorBGPNotificationSent, codeDoctorBGPNotificationReceived, codeDoctorBGPSessionDropped constants -->
<!-- source: internal/component/bgp/reactor/peer_stats.go -- IncrNotificationSent/Received -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- sessionDown raises session-dropped when nothing else reported the close -->
<!-- source: internal/component/bgp/reactor/peer_close.go -- sessionCloseFor, sessionDroppedOwed -->
<!-- source: internal/component/bgp/reactor/session_write_budget.go -- reportWriteBudgetExpiry -->

If a plugin submits a malformed forwarding request, `doctor-plugin-request-refused`
identifies the caller. Use `ze show system subsystem list` to inspect it. An internal
buffer or encoder error appears under `doctor-internal-defect` in `ze show errors`.
Repeated incidents from the same failure site or the same plugin are limited
to one per minute. Output requested with a policy dry run or a status signal
is logged at Info.
<!-- source: internal/component/bgp/reactor/engine_problem.go -- reportEngineDefect, reportPluginRequestRefusal -->
<!-- test: internal/component/bgp/reactor/doctor_engine_events_test.go TestBGPBufferDefectRaisesOnce, TestBGPPluginRequestRefusalRaisesOnce -->

## Cross-subsystem runtime faults

In addition to protocol-specific events, core runtime guards raise structured issues on the report bus:

| Code | Source | Severity | Trigger |
|------|--------|----------|---------|
| `doctor-internal-defect` | `<component>` | error | A task boundary (`taskguard`), around network input or a command handler, recovered a panic. The affected unit ends while Ze keeps running. The fix names `ze show crashes \| limit name <record>` (or `ze show log recent \| limit level err` if Ze failed to write a crash file). |
| `doctor-daemon-stall-detected` | watchdog | error | The liveness watchdog detected scheduler wake-up drift past 5 seconds or a stalled subsystem probe (`config-tx-lock` held past 45 seconds or active hung handlers). Fix: `ze show system watchdog`. |
| `doctor-command-handler-hung` | command | error | A built-in operator command handler exceeded its 60-second execution deadline and did not return. Fix: `ze show system goroutines \| limit mode blocked`. |
<!-- source: internal/core/taskguard/guard.go -- Guard.record -->
<!-- source: internal/core/watchdog/watchdog.go -- recordStall -->
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- invokeHandlerBounded -->

Two warning behaviors are shared across `show warnings` and `show doctor`:

- **Stopped plugins owing cleanup.** When a stopped plugin owes runtime cleanup from its predecessor, `show warnings` and `show doctor` print the same `doctor-plugin-stopped` cleanup-owed text. The text includes the daemon-restart last resort, and the `fix` field stays `ze request plugin restart <name>`.
- **PPPoE and L2TP counter-read failures.** When a PPPoE or L2TP accounting record omits traffic counters after a counter read fails, `show warnings` raises a session warning (`pppoe:<iface>-<sid> <acct-id>` or `l2tp:<tunnel>-<session> <acct-id>`). The warning clears when a later accounting record carries counters again.
<!-- source: internal/component/plugin/process/stopped.go -- StoppedFix, DaemonRestartLastResort, RecordStop -->
<!-- source: internal/component/l2tp/plugins/authradius/acct_health.go -- recordCountersOmitted, clearCountersOmitted -->

## Common operator workflows

### "Is anything wrong right now?"

```sh
ze show warnings
```

If `count` is 0, no active operational concerns. If non-zero, look at each
entry's `source`, `code`, and `subject`. The `message` field gives you
enough context to act without needing to look up the producer.

### "What happened to peer 10.0.0.1 in the last few minutes?"

```sh
ze show errors '|' json | jq '.errors[] | select(.subject == "10.0.0.1")'
```

The ring buffer retains the most recent `errorCap` events (default 256).
For a specific peer's event history use the filter above.

### "What triggered my alert?"

If an alert fires on `ze_peer_notifications_received_total` or the
login banner count, both read from the same bus. Correlate with:

```sh
ze show errors '|' json | jq '.errors[] | select(.code == "doctor-bgp-notification-received")'
```

### "Clear a warning I already fixed"

Warnings are cleared automatically when their condition resolves.
For `doctor-bgp-prefix-threshold`: withdraw routes until the count drops below
threshold. For `doctor-bgp-prefix-stale`: update the peer config with a fresh
`updated` date and reload. There is no manual "acknowledge" command;
the bus is state-driven, not operator-driven.

## Login banner

The Ze CLI login banner reads the same report bus, filtered by source `bgp`.

- 0 warnings -> banner is silent.
- 1 warning -> banner shows the detail line.
- 2+ warnings -> banner shows `"N warnings"` and points to `show warnings`.

This is the same code path as `ze show warnings` (the banner just applies
a source filter and a formatting rule). One source of truth, one answer.

<!-- source: internal/component/bgp/config/loader.go -- collectPrefixWarnings -->

## Capacity limits

The bus is bounded to prevent any producer bug (infinite raise loop,
runaway string) from exhausting memory.

| Env var | Default | Maximum |
|---------|---------|---------|
| `ze.report.warnings.max` | 1024 active warnings | 10000 |
| `ze.report.errors.max` | 256 retained events | 10000 |

Operator values above the maximum are clamped with a warn log at daemon
startup. Zero or negative values fall back to the default.

At cap, new warnings evict the oldest-by-`Updated` entry, and each eviction is
logged at warn level under the code `doctor-report-bus-full`. New errors
overwrite the oldest event in the ring buffer. Both losses are counted:
`show doctor` reports `doctor-report-bus-full` with the cap, how many entries
were lost and the export that raises the cap, and a health row whose warning
may have been evicted reads degraded "report bus full" instead of healthy.

<!-- source: internal/core/report/report.go -- newStore, maxWarningCap, maxErrorCap, evictOldestWarning, Losses -->
<!-- source: internal/component/plugin/doctor/check_report_bus.go -- checkReportBusFull -->

## Field length limits

Per-field length caps prevent multi-megabyte entries from reaching the
bus. Over-limit raise calls are rejected at the boundary and logged at
debug level.

| Field | Max bytes |
|-------|-----------|
| `source` | 64 |
| `network-instance` | 15 (Linux VRF device name limit) |
| `code` | 64 |
| `subject` | 256 |
| `message` | 1024 |
| `detail` keys | 16 entries (no per-value length check; pass only primitive types) |
| `fix` | 256 |

<!-- source: internal/core/report/report.go -- validFields, SourceMax, NetworkInstanceMax, CodeMax, SubjectMax, MessageMax, maxDetailKeys, FixMax -->

## See also

- [Operational report bus](../../architecture/api/commands/index.md#operational-report-bus-ze-cmdshow-warnings-ze-cmdshow-errors) covers the RPC contract, push API, lock ordering and concurrency model.
- [`docs/features.md`](https://ze-software.net/release/master/reference/feature-status/) -- where the report bus sits in the feature list.
- `internal/core/report/` -- the source of truth. Read the package godoc in `report.go` before adding a new producer.


A `doctor-bgp-path-id-release` event means Ze could not decode the withdrawn
paths from the named ADD-PATH peer. Some path identifiers may remain allocated.
Inspect the peer's address families and codecs. Removing that source peer from
the configuration releases its mappings.

A `doctor-bgp-forward-write-refused` event identifies a forwarding worker
that could not arm its socket deadline or admit a pending write. Its subject names
the destination peer. Inspect the named destination and its worker log. A
subsequent batch can succeed on the same connection. A failed socket write that
retires the stream leaves a `doctor-bgp-peer-congested` finding for that
connection.

A `doctor-bgp-forward-suppressed` event identifies an item-scoped non-transport
write refusal that did not drop the destination session. Its subject is
`source -> destination`, and Ze emits it at most once per second per pair with
the accumulated `not delivered` route count and affected address family while
withdrawing only the failed source's routes so sibling peers stay unaffected.

Selected-route dissemination refusals from `bgp-rib` emit a rate-limited (1/s)
Warn log naming the destination `peer`, `source`, `family`, `refusal` code, and
offending `route-hex`, settle the key so End-of-RIB finishes without stalling,
and retire any previously sent version.
<!-- source: internal/component/bgp/reactor/doctor_refusals.go -- recordForwardWorkerRefusal, reportSelectedRefusal -->
<!-- source: internal/component/bgp/reactor/forward_path_origin_diagnostic.go -- reportForwardSuppressedPair, reportForwardWriteRefusal -->
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- warnSelectedRefusalLocked -->


## Related tasks

- [Check runtime health](https://ze-software.net/release/master/guides/system-readiness/#runtime-show-health) — Find a component reporting a failure.
- [Review logs](https://ze-software.net/release/master/guides/logging/) — Choose a logging destination and level.
- [Diagnose a symptom](https://ze-software.net/release/master/guides/production-diagnostics/#quick-reference) — Find the first check for a specific failure.


## Feature overview

- [Operational Reports](https://ze-software.net/release/master/features/#feature-reports) — Find warnings and errors across router components in one place.


## Implementation evidence

- [Operational Report Bus](https://ze-software.net/release/master/reference/feature-status/#feature-operational-report-bus) — Check support, known limits and tests.


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
