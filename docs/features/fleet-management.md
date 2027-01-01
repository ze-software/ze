# Fleet Management

> **Level: experimental** (post-release). Fleet Management ships as
> an Experimental capability.

Ze supports centralized configuration for multi-node deployments. A central hub
serves configuration to remote ze instances over TLS.

- Named hub blocks: `server <name> { ip; port; secret; }` for listeners, `client <name> { address; port; secret; ca; }` for outbound
- Per-client secrets: each managed client authenticates with its own token
- Hub authentication by issuer: `ca <name>` names a `pki ca` entry holding the
  hub's certificate authority root, which the operator exports from the hub with
  `show pki local-ca pem`. The client validates the hub's chain against that root
  and against nothing else, so a hub that reissues its certificate stays
  reachable with no client change. A name that resolves to nothing is an error,
  never a fall-through to another anchor
- Grant for hub commands: the optional `relay-profile <profile>` of a device's `client <name>` block names the authorization profile the hub's commands run under on that device. Without it the hub may run none. The device states the grant to its hub, shows it in `show fleet | status`, and judges and runs a command the hub sends, four at a time. A cancel of the hub ends one command. A command that does not stop keeps its place, and `relay-held` counts it. Hub operators run commands via `request fleet command device <name> run|operate|help`, `request fleet command label <k=v> run`, and `monitor fleet command device <name> run` (verified end to end by `test/managed/fleet-command-relay.ci`)
- Hub device registry: `show fleet devices` lists live sessions, current configuration states and retained history, and `| limit label site=lon` filters the table by a declared label. `show fleet device | limit name edge-01` includes fetch and acknowledgement details. Both carry `relay-grant` and `relay-profile`, what the device last stated that its hub may run, which read `not-known` for a device that stated nothing.
- Inventory and health reporting: managed clients push bounded hardware inventory (`inventory-report`, on connect and every 24 hours; excluding raw SMART readings and block-device serials) and component health (`health-report`, on connect and every 5 minutes; matching `/health`) to the hub. The hub persists the latest accepted snapshots across disconnect and restart and serves `show fleet device inventory` and `show fleet device health` (all readable devices, or narrowed with `| limit name <name>`), plus `show fleet health` on every command surface.
- Fleet web interface (`ze_fleet_ui`): in `ze_fleet_ui` builds on a hub declaring at least one managed client, the web UI offers a **Fleet** mode switch to `/fleet/estate/devices/` with RBAC-scoped estate label trees, paginated devices table, saved filters, bulk config push, device side panel, and cookie sign-out (`docs/guide/fleet-interface.md`).
- Device metric sampling and hub-side history: managed clients push a fixed set of 15 operational figures (`sample-report`) at the hub-configured `bus hub history interval` (default 60s). The hub retains a bounded dual-resolution store (1-minute buckets for 1 day, 15-minute buckets for up to 7 days with aligned per-minute peaks; default 1 MiB/device and 2 GiB/hub) persisted across restarts and serves caller-scoped `show fleet sample latest`, `show fleet sample series` (including `declared`, `label-absent`, and `version` filters, `whole-period`/`part-period` counts, documented inexactness bounds, limits L-1 to L-6, and single-device R-3 gaps), and `show fleet sample storage` on every command surface. Under 4,096-device 1-week history load (`stress-fleet`), two concurrent set-query streams sustain 185 to 193 set queries/minute (about `1.8 MiB`/query, max `14.8 ms` sample store wait), supporting about 60 open 3-chart estate/group dashboards at the 60s refresh floor.
- Hub-derived fleet alarms, same-device cause hiding, and episode history: the hub derives open alarm occurrences across eight built-in kinds (`device-offline`, `component-down`, `component-degraded`, `config-diverged`, `config-rejected`, `resource-high`, `software-behind`, `history-full`) plus `config-resync-failed` (`Configuration resync failed`, Warning, caused by `device-offline`, registered from `internal/component/managed/alarm_resync.go`), `relay-not-granted` (`Device lets its hub run no command`, Informational, registered from `internal/component/managed/alarm_relay.go`) and an open kind registration seam, tuned under `bus { hub { alarms { ... } } }` and persisted in bounded ZeFS shards (`meta/fleet/alarm/device/{name}`, `meta/fleet/alarm/hub`). Kinds declare same-device causes and settling on their own registration (`component-down`, `component-degraded`, `config-resync-failed`, and `resource-high` declare `device-offline`), validated at hub startup. Caller-scoped `show fleet alarm` (with `hidden-behind` and `| limit hidden true|false`) and `show fleet alarm history | limit name <name>` (with derived `hidden`, `hidden-behind`, and `hidden-unknown` overlap markers) answer identically on every command surface with snapshot-bound continuation pagination (`| first <N>`) and full authorized counts.
- SHA-1 hash-chain drift detection and deterministic diff-based resync: clients and their hub fold each applied configuration change into a persistent 40-hex SHA-1 hash chain (`meta/managed/chain-state`, `meta/managed/client/{name}/chain`) and compare chain heads on every managed reply, including 30-second heartbeats (`ping`). Updates and mismatch resyncs transmit deterministic line diffs (`mode: "diff"`) computed from hub version history, reconstructing byte-exact target configs for full YANG validation and guarded reload while preserving local-edit holds and automatically falling back once to full configuration replay (`mode: "full"`) on first boot, revert, missing history, oversized diffs, or diff failure. Operators inspect chain status in `show fleet | status` (`chain-hash`, `chain-state`, `last-resync`), failures in `ze doctor` (`doctor-managed-chain-drift`, `doctor-managed-chain-unreadable`) and `show fleet alarm` (`config-resync-failed`), and counts in Prometheus metrics.
- Centralized fleet audit log: the hub persists an append-only, bounded fleet audit log under `meta/fleet/audit`, tuned with `bus { hub { audit { max-entries } } }` (100..100000, default 10000). It records fifteen built-in event types (`device.connect`, `device.disconnect`, `config.fetch`, `config.push`, `config.ack`, `config.reject`, `config.held`, `divergence.adopt`, `divergence.revert`, `fleet.disable`, `fleet.enable`, `fleet.receipt.gap`, `command.relay`, `task.cancel`, `task.retry`). Managed clients record offline `request fleet disable` and `request fleet enable` transitions in a bounded local receipt outbox (`meta/managed/audit-receipts`, 1,024-entry cap) and drain batches to the hub on reconnect. Caller-scoped `show fleet audit` queries the log on every command surface with `| limit device`, `| limit type`, `| limit actor`, `| limit outcome`, `| limit since`, `| limit until`, and `| limit task` filters. One answer holds at most 1,000 entries and says with `has-more` when older ones match; `| limit cursor` reads them, and `| count` counts every match. Health checks surface write failures, queue drops, corrupt audit keys, and device receipt gaps under `doctor-managed-audit-write-failed`, `doctor-managed-audit-dropped`, `doctor-managed-audit-corrupt`, and `doctor-managed-audit-receipt-gap`.
- Fleet tasks: the hub keeps a task, with one result for each device, for each configuration push, divergence decision, diagnostic tool run (`request fleet tool id <tool> run`), and command run on a label. `show fleet task` lists them or opens one, `request fleet task id <id> retry` repeats a failed push, divergence decision, diagnostic tool run, or whole unmasked label command (up to 200 devices), `request fleet task id <id> cancel` stops an active diagnostic or label task, and `bus { hub { tasks { max-finished } } }` (1..384, default 200) sets how many finished tasks stay.
- Config fetch with version hashing: clients only download when config changes
- Two-phase config change: hub notifies, client fetches when ready
- Partition resilience: clients cache config locally and start from cache when hub is unreachable
- Exponential backoff reconnect with jitter (1s to 60s cap)
- Heartbeat liveness detection (30s interval, 90s timeout)
- CLI overrides: `--server`, `--name`, `--token` flags for troubleshooting
- Managed mode toggle: `meta/instance/managed` blob flag controls hub connection

<!-- source: internal/component/managed/client.go -- RunManagedClient lifecycle, sendPing, handleDriftMismatchWithSampler, applyFullFetched -->
<!-- source: internal/component/managed/chain.go -- ChainAccess, ChainStatus, reconstructAndVerifyDiff, checkReplyChain, newClientChainMetrics -->
<!-- source: internal/component/managed/alarm_resync.go -- AlarmKindConfigResyncFailed, registerResyncFailedAlarm, evaluateResyncFailedAlarm -->
<!-- source: internal/component/managed/alarm_relay.go -- AlarmKindRelayNotGranted, registerRelayNotGrantedAlarm -->
<!-- source: internal/component/managed/cmd_devices.go -- relayColumns -->
<!-- source: internal/component/managed/relay.go -- startRelaySession, relaySession -->
<!-- source: pkg/fleet/relay.go -- RelayAdvertisement, RelayCommandRequest -->
<!-- source: internal/component/managed/tls.go -- clientTLSConfig, the three trust anchors in order -->
<!-- source: internal/component/managed/report.go -- startSessionReporter, ProjectFleetHealth -->
<!-- source: internal/component/host/fleet_inventory.go -- ProjectFleetInventory, collectFleetInventory -->
<!-- source: internal/component/managed/hub/managed.go -- hub-side config handlers, HandleConfigFetch, ExpectedChainHash -->
<!-- source: internal/component/managed/hub/managed_chain.go -- ManagedClientChainKey, NewStoreBaseVersionReader, managedChainStore -->
<!-- source: internal/component/managed/hub/managed_serve.go -- managedCertificate, handleRequest, handleConfigAck -->
<!-- source: internal/component/managed/hub/fleet_report.go -- handleReport -->
<!-- source: internal/component/managed/cmd_devices.go -- handleFleetDevices, handleFleetDevice -->
<!-- source: internal/component/managed/cmd_fleet.go -- fleetStatus, readFleetStatus, reportOf -->
<!-- source: internal/component/managed/cmd_reports.go -- handleFleetDeviceInventory, handleFleetDeviceHealth, handleFleetHealth -->
<!-- source: internal/component/managed/cmd_history.go -- handleFleetSampleLatest, handleFleetSampleSeries, handleFleetSampleStorage -->
<!-- source: internal/component/managed/cmd_alarms.go -- handleFleetAlarm, handleFleetAlarmHistory -->
<!-- source: internal/component/managed/cmd_audit.go -- handleFleetAudit, parseAuditPipeQuery -->
<!-- source: internal/component/managed/cmd_tasks.go -- handleFleetTask -->
<!-- source: internal/component/managed/cmd_tasks_actions.go -- handleFleetTaskRetry, executeRetrySideEffect -->
<!-- source: internal/component/managed/cmd_tool.go -- handleFleetToolRun, DeviceWideTools -->
<!-- source: internal/component/managed/audit_receipts.go -- executeManagedModeChange, drainAuditReceipts, auditReceiptOutboxHealth -->
<!-- source: internal/component/managed/register_doctor_codes.go -- CodeDoctorManagedAuditReceiptGap -->
<!-- source: internal/component/managed/hub/audit.go -- ManagedAuditStore, FleetAuditEntry -->
<!-- source: internal/component/managed/hub/doctor_codes.go -- CodeDoctorManagedAuditWriteFailed, CodeDoctorManagedAuditDropped, CodeDoctorManagedAuditCorrupt -->
<!-- source: internal/component/plugin/yang/ze-plugin-conf.yang -- container history, container alarms, container audit -->
<!-- source: internal/component/managed/sample.go -- sessionSampler, FleetSampleMetrics -->
<!-- source: internal/component/managed/hub/managed_history.go -- ManagedHistoryStore, Ingest, QueryLatest, QuerySeries, QueryStorage -->
<!-- source: internal/component/managed/hub/managed_alarms.go -- ManagedAlarmStore, QueryOpen, QueryHistory -->
<!-- source: internal/component/managed/hub/managed_alarms_kinds.go -- AlarmKindRegistry, RegisterAlarmKind, ValidateCauses -->
<!-- source: internal/component/managed/hub/managed_alarms_store.go -- LoadFromStore, FlushOnce, FlushFinal -->
<!-- source: pkg/fleet/ -- version hash, SHA-1 hash chain, deterministic line diff/patch, RPC envelope, inventory/health report types, and sample vocabulary -->
