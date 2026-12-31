# Fleet alarm conditions

The first-release alarm design covers the conditions a fleet hub derives from device declarations, managed sessions, health reports, configuration state, inventory versions, metric samples, and history capacity. The hub alarm list, durable episode history, same-device alarm cause hierarchy, and read-only commands (`show fleet alarm`, `show fleet alarm history | limit name <name>`) are implemented (`spec-fleet-ui-5-alarm-list`, closed 2026-11-27; `spec-fleet-ui-8-alarm-causes`, closed 2026-11-27).

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”. | Waiting for the first authenticated connection before starting the timer, or restarting the grace period at every hub restart or unrelated configuration reload | plan/release/features/spec-fleet-ui-5-alarm-list.md | 2026-11-25 |

## Configuration

Alarm delays, resource thresholds, software-behind threshold, and episode retention live under `bus { hub { alarms { ... } } }`. The hub extracts and validates these values into `plugin.HubAlarmsConfig`, applying YANG defaults whenever `bus { hub { ... } }` omits the `alarms` block.

| Leaf | Type | Range | Default | Purpose |
|------|------|-------|---------|---------|
| `offline-delay` | `uint32` (seconds) | `1..86400` | `300` | Grace delay after declaration or disconnect before opening `device-offline` |
| `resource-cpu-percent` | `uint8` (percent) | `1..100` | `90` | CPU usage threshold for `resource-high` |
| `resource-memory-percent` | `uint8` (percent) | `1..100` | `90` | Memory usage threshold for `resource-high` |
| `resource-storage-percent` | `uint8` (percent) | `1..100` | `90` | Storage usage threshold for `resource-high` |
| `resource-duration` | `uint32` (seconds) | `1..86400` | `300` | Sustained duration at or above threshold before opening `resource-high` |
| `software-behind-versions` | `uint16` | `1..1000` | `1` | Ordered versions behind the newest estate release before opening `software-behind` |
| `retention-days` | `uint8` (days) | `1..30` | `7` | Retention horizon for closed alarm episodes |
| `max-episodes-per-device` | `uint16` | `1..512` | `512` | Maximum closed alarm episodes retained per managed device |
| `max-episodes-hub` | `uint32` | `1..65536` | `65536` | Maximum closed alarm episodes retained across the hub |
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container alarms -->
<!-- source: internal/component/plugin/types.go -- HubAlarmsConfig, DefaultHubAlarmsConfig, ValidateHubAlarmsConfig -->
<!-- source: internal/component/config/loader_extract.go -- ExtractHubConfig, extractHubAlarmsConfig -->

## Alarm kinds

An alarm is a derived condition true right now; nothing is acknowledged or silenced. Kinds register into an open hub registry so later features add a condition without editing a central list. Eight built-in kinds register in `internal/component/managed/hub`, and `config-resync-failed` and `relay-not-granted` register from `internal/component/managed`.

| Kind | Scope | Severity | Caused by | Opens when |
|------|-------|----------|-----------|------------|
| `device-offline` | Device | Critical | - | No managed connection for longer than `offline-delay` since declaration or last disconnect |
| `component-down` | Device | Critical | `device-offline` | Latest device health report names a component down |
| `component-degraded` | Device | Warning | `device-offline` | Latest device health report names a component degraded |
| `config-diverged` | Device | Warning | - | Device holds a locally edited configuration |
| `config-rejected` | Device | Warning | - | Device refused the configuration the hub sent at YANG verification (`RejectKind: "verify"` or unset) |
| `config-resync-failed` | Device | Warning | `device-offline` | Non-holding device's diff resync and full replay both failed (`RejectKind: "resync"` or `"commit"`, or applied chain mismatch) and its last reported chain head still disagrees with the hub's expected chain head |
| `resource-high` | Device | Warning | `device-offline` (settles) | Fresh CPU, memory, or storage samples stay at or above threshold for `resource-duration` |
| `software-behind` | Device | Informational | - | Device runs a version at least `software-behind-versions` behind the newest ordered estate version |
| `history-full` | Hub | Warning | - | Metric history reached its size cap and is dropping samples early |
| `relay-not-granted` | Device | Informational | - | Declared device last stated that it can run commands for its hub and grants none |
<!-- source: internal/component/managed/hub/managed_alarms_kinds.go -- AlarmKindRegistry, RegisterAlarmKind, ValidateCauses, registerBuiltinAlarmKinds -->
<!-- source: internal/component/managed/hub/managed_alarms_version.go -- parseSoftwareVersion, buildUniqueOrderedVersions -->
<!-- source: internal/component/managed/hub/register_alarms.go -- init -->
<!-- source: internal/component/managed/alarm_resync.go -- AlarmKindConfigResyncFailed, registerResyncFailedAlarm, evaluateResyncFailedAlarm -->

`config-resync-failed` (shown as **Configuration resync failed**) is distinct from both `config-rejected` and `config-diverged`. A full replay refused during client YANG validation carries `RejectKind: "verify"` and opens `config-rejected` instead of `config-resync-failed`. A device whose active configuration differs from its baseline holds locally and opens `config-diverged`; no resync runs while it holds, so `config-resync-failed` clears. When both the diff resync and the full replay fail for a non-verify delivery, decode, hash, or commit reason on a non-holding device, the hub derives `config-resync-failed` from its per-client chain state (`ManagedResyncFailure`), naming the device, UTC failure time, bounded diff and full-replay causes (hashes and codes only, never configuration text), and fix `ze show doctor`. It declares `device-offline` as its cause so it hides behind `device-offline` while the device is disconnected, and clears automatically once the client and hub hash chains agree again.
<!-- source: internal/component/managed/alarm_resync.go -- AlarmKindConfigResyncFailed, registerResyncFailedAlarm, evaluateResyncFailedAlarm -->
<!-- source: internal/component/managed/hub/managed_serve.go -- handleConfigAck, recordAckResyncFailure, clearChainResyncFailure -->
<!-- source: internal/component/managed/hub/managed_chain.go -- ManagedResyncFailure, recordResyncFailure, clearResyncFailure -->

`relay-not-granted` (shown as **Device lets its hub run no command**) reads the relay state the device last stated, which the hub keeps in the device record. It clears when the device states a grant, or fetches and states no relay. A device that has not stated one, and a device that cannot relay, open no alarm. The detail names the repair on the hub: `ze config edit client-<name>.conf`, then the `relay-profile` leaf. A device that runs this version of Ze states its grant at each fetch and ping, so every declared device without the leaf opens the alarm and relay commands targeting it fail until `relay-profile` is set (see [What a device lets its hub run](fleet-config.md#what-a-device-lets-its-hub-run)).
<!-- source: internal/component/managed/alarm_relay.go -- AlarmKindRelayNotGranted, registerRelayNotGrantedAlarm, evaluateRelayNotGrantedAlarm -->
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore.OnRelayState -->
<!-- test: internal/component/managed/relay_test.go TestRelayAuditAndCapabilities -->

## Alarm causes

An alarm kind declares its same-device causes (`Causes`) and settling flag (`Settles`) as pure values on its own `AlarmKindSpec` registration. No central cause list exists, so later features declare causes in their own registration without editing the hub alarm engine. `component-down`, `component-degraded`, `resource-high`, and `config-resync-failed` declare `device-offline` as their cause; `config-diverged`, `config-rejected`, `software-behind`, `history-full`, and `relay-not-granted` declare no cause because the hub holds those facts independently of connectivity.
<!-- source: internal/component/managed/hub/managed_alarms_kinds.go -- AlarmKindSpec, registerBuiltinAlarmKinds -->
<!-- source: internal/component/managed/alarm_resync.go -- AlarmKindConfigResyncFailed, registerResyncFailedAlarm -->

At hub alarm startup, `ValidateCauses` verifies the complete registered cause graph before serving. It refuses an unknown cause name, any cycle (self-reference or multi-hop), a cause with lower severity than the kind it would hide (so a warning never hides a critical alarm), or a hub-scoped kind declaring or named as a cause, naming both kinds and the defect.
<!-- source: internal/component/managed/hub/managed_alarms_kinds.go -- AlarmKindRegistry.ValidateCauses -->

Hiding is computed per query from the authorized open alarms on the same device rather than stored as operator state or silencing. For each open alarm, `applyAlarmCauses` traverses declared `Causes` edges breadth first over open alarms on that same device; among open causes at the minimum hop distance, it selects the smallest stable alarm identifier in byte order and records it in `hidden-behind`. When the nearest cause clears while a farther cause remains open, `hidden-behind` advances to the remaining nearest cause while preserving the alarm's original identifier and `since`. A hidden alarm remains open, keeps its identity, counts toward `AlarmPageMax` and `counts.hidden` (while shown alarms count toward `counts.visible`), and omits `hidden-behind` once no declared cause is open.
<!-- source: internal/component/managed/hub/managed_alarms.go -- AlarmOccurrence, AlarmCounts, applyAlarmCauses, ManagedAlarmStore.QueryOpen -->

`show fleet alarm` accepts the command-owned pipe filter `| limit hidden true|false`: unfiltered returns every authorized open alarm (with `hidden-behind` populated on hidden rows and omitted on shown rows), `| limit hidden true` selects rows carrying `hidden-behind`, `| limit hidden false` selects rows without `hidden-behind`, and any other value is refused before the command runs, the refusal listing `false` and `true`. The values of `| limit kind` and `| limit severity` are judged the same way against the alarm kinds and severities the hub knows. A `| limit device` naming a device the hub does not hold, or one the caller may not read, is refused when no alarm matches, never answered with an empty page, and the refusal lists up to 16 of the devices the hub holds that the caller may read; `show fleet alarm history` refuses such a name the same way. The pipe is the canonical spelling, and one word after the command is its short form: `show fleet alarm edge-01` runs as `show fleet alarm | limit device edge-01`, and `show fleet alarm history edge-01` as `show fleet alarm history | limit name edge-01`.
<!-- source: internal/component/managed/register_value_kinds.go -- checkAlarmKind, checkAlarmSeverity -->
<!-- source: internal/component/managed/cmd_devices.go -- unheldDeviceRefusal, unknownDeviceRefusal -->
<!-- source: internal/component/managed/cmd_alarms.go -- registerAlarmCommands, handleFleetAlarm, parseAlarmListPipeQuery -->

Alarm history stores no separate hidden flag. On `show fleet alarm history | limit name <name>`, `QueryHistory` projects each row's active interval against open and retained closed episodes of its declared cause kinds on the same device. Rows whose active interval overlapped a cause carry `hidden: true` and `hidden-behind` naming the selected cause identifier; when retention expiry or episode-cap truncation (`retained-since`) prevents proving whether a cause overlapped an older row, the row reports `hidden-unknown: true` instead of defaulting to unhidden.
<!-- source: internal/component/managed/hub/managed_alarms.go -- AlarmHistoryEvent, ManagedAlarmStore.QueryHistory -->

## Device offline

Record the time the hub first accepts a device declaration. If no connection arrives before the configured delay expires, the hub opens Device offline at the end of that interval. Connecting before expiry cancels the pending opening. A device that has connected before uses its last disconnect as the start of the next interval. Removing a declaration ends its tracking. Re-adding the same name begins a new interval. A restart preserves the recorded start of a continuing declaration.

For a declaration already present when this facility is first enabled, begin timing at the first durable observation of that declaration. Its actual historical declaration time may be unknown. Verified end to end by `test/managed/fleet-alarm-history.ci`.
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore.SyncDeclarations, ManagedAlarmStore.ReconcileStartup, ManagedAlarmStore.offlineDeadlineLocked, ManagedAlarmStore.Tick -->

## Occurrence identity and reconnect semantics

Each alarm occurrence is identified by its registered kind, target device (or hub for `history-full`), subject (distinguishing two down components or CPU versus memory pressure on one device), and a monotonic opening identifier. Repeated reports of an already open condition preserve its identifier and opening time; only a false-to-true transition starts a new occurrence, and reading commands never synthesizes transitions.

Disconnect preserves the latest health report and metric sample with their original receipt times. An open `component-down` or `component-degraded` occurrence stays open across disconnect and keeps its opening time if the component is still unhealthy after reconnect. An open `resource-high` occurrence stays open while the device is offline, closes at reconnect, and requires fresh post-reconnect samples spanning `resource-duration` to open a new occurrence. Omitted resource figures or zero capacity totals reset pending qualification timers without closing an already-open `resource-high` occurrence. A known absent relay grant stays visible while offline.

Removing a device declaration closes its session- and telemetry-driven alarms (`device-offline`, `software-behind`, `component-down`, `component-degraded`, `resource-high`, `config-rejected`, and `relay-not-granted`) and clears pending resource qualification timers. `config-diverged` remains governed by whether the hub still stores a held configuration copy for that device.
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore.OnDeviceConnected, ManagedAlarmStore.OnDeviceDisconnected, ManagedAlarmStore.OnHealthReport, ManagedAlarmStore.OnSampleReport, ManagedAlarmStore.OnConfigState, ManagedAlarmStore.OnInventoryReport, ManagedAlarmStore.OnHistoryHealth -->
<!-- source: internal/component/managed/hub/managed_alarms_store.go -- ManagedAlarmStore.LoadFromStore, ManagedAlarmStore.FlushOnce, ManagedAlarmStore.FlushFinal, ManagedAlarmStore.RunLoop -->
<!-- source: internal/component/plugin/doctor/check_managed_runtime.go -- checkManagedAlarmWrite, checkManagedAlarmCorrupt -->

## Storage keys and retention bounds

The hub persists declaration timing, active occurrence identity, sequence state, and bounded episode history in its borrowed daemon store under two private ZeFS key families. The writer checks encoded shard sizes against each key's `ValueMax` before `WriteKey` and bounds reads before decoding.

| Constant | Key pattern | `ValueMax` | Contents |
|----------|-------------|------------|----------|
| `KeyFleetAlarmDevice` (`FleetAlarmDevicePrefix`) | `meta/fleet/alarm/device/{name}` | 256 KiB (`FleetAlarmDeviceValueMax`) | Declaration timing, active occurrences, and bounded per-device closed episode history (JSON) |
| `KeyFleetAlarmHub` | `meta/fleet/alarm/hub` | 64 KiB (`FleetAlarmHubValueMax`) | Hub-scoped active occurrences, occurrence sequence state, and bounded hub closed episode history (JSON) |
<!-- source: pkg/zefs/keys.go -- FleetAlarmDeviceValueMax, FleetAlarmHubValueMax, FleetAlarmDevicePrefix, KeyFleetAlarmDevice, KeyFleetAlarmHub -->

Closed episodes are bounded by `retention-days` (default 7, max 30), `max-episodes-per-device` (default 512), and `max-episodes-hub` (default 65536). Under pressure, the oldest closed episode evicts first while active occurrence identities stay intact, and query answers expose the earliest retained time and truncation state.
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container alarms -->

## Operator commands

Two read-only daemon commands publish the alarm model uniformly on CLI, SSH, REST, gRPC, MCP, and the web command surface. Both authorize caller device scope before filtering, counting, sorting, or issuing a continuation cursor, and both answer structured data compatible with generic pipe operations.

| Command | Wire command | Contract |
|---------|--------------|----------|
| `show fleet alarm` | `ze-managed:show-fleet-alarm` | Returns bounded pages (up to 1,024 rows, sized with `\| first <N>`) of open alarms with stable occurrence IDs, derived `hidden-behind` cause IDs on hidden rows, `\| limit hidden true\|false` filtering, full authorized totals and severity/visibility counts, and a snapshot-bound continuation cursor |
| `show fleet alarm history \| limit name <name>` | `ze-managed:show-fleet-alarm-history` | Returns bounded pages (up to 512 rows, sized with `\| first <N>`) of one authorized device's alarm openings and clearings with derived cause-overlap fields (`hidden`, `hidden-behind`, `hidden-unknown`), earliest retained time, truncation flag, and continuation cursor |
<!-- source: internal/component/managed/yang/ze-managed-cmd.yang -- container alarm -->
<!-- source: internal/component/managed/cmd_alarms.go -- registerAlarmCommands, handleFleetAlarm, handleFleetAlarmHistory -->
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore.QueryOpen, ManagedAlarmStore.QueryHistory -->
