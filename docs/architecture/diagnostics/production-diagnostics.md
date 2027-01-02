# Production Diagnostics

Ze answers operational questions from inside the daemon: runtime state, event
history, metrics, packet capture, active probes, component health and log
query. A gokrazy appliance carries none of the usual tools, so every diagnostic
is part of the binary.

<!-- source: internal/plugins/diag/cmd/register.go -- diag RPC registration -->
<!-- source: internal/core/health/registry.go -- component health aggregation -->
<!-- source: internal/core/slogutil/ring.go -- structured log ring -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Proactive dataplane drift sweep interval is configured by YANG leaf `system { diagnostics { drift-interval <0..86400>; } }` (default `300` seconds, `0` disables background sweeps) with automatic `ze.system.diagnostics.drift-interval` env and `--system-diagnostics-drift-interval` CLI overrides (`CLI > env > config > default`). | An env-only drift sweep interval with no YANG leaf, or placing `drift-interval` under `environment { ... }`. | plan/release/fixes/spec-dataplane-drift-coverage-and-monitoring.md | 2026-12-31 |
| `fib-kernel` `AF_MPLS` and `fib-vpp` (IP + MPLS) drift checks compare `missing`, `extra`, and `mismatch` (storing compact intended MPLS/VPP forwarding specs and comparing normalized VPP paths) rather than presence-only. | Presence-only MPLS or `fib-vpp` drift checks that ignore wrong out-labels or mismatched next-hops. | plan/release/fixes/spec-dataplane-drift-coverage-and-monitoring.md | 2026-12-31 |
| Dataplane drift checks use one subsystem name per dataplane owner (`fib-kernel`, `fib-vpp`, `ipsec`), reporting IP and MPLS findings under the owning FIB subsystem rather than splitting separate `-mpls` subsystems. | Registering separate `fib-kernel-mpls` or `fib-vpp-mpls` drift subsystems. | plan/release/fixes/spec-dataplane-drift-coverage-and-monitoring.md | 2026-12-31 |
| Automatic and general drift sweeps run periodically (`system { diagnostics { drift-interval <0..86400>; } }`, default `300` seconds, `0` disables background sweeps) and on demand for all non-disruptive dataplanes (including `fib-vpp` on Ze's patched VPP `0114-fib-mp-safe-route-dumps`, where read-only FIB dumps are MP-safe and leave worker forwarding uninterrupted); any plugin whose check would freeze packet forwarding MUST declare `manual-drift-subsystems` so `CheckAll` (background monitor, `show doctor`, support archive, bare `show system drift`) skips it while explicit `show system drift \| limit subsystem <name>` remains available; single-threaded VPP (`workers 0`) deployments can turn off periodic sweeps with `drift-interval 0`. | Running a forwarding-pausing drift check automatically or in general sweeps; periodic checks that an operator cannot turn off with `drift-interval 0`. | ai/META-DECISIONS.md "Goal and scope", f46de27eea | 2027-01-02 |

## CLI first, MCP for free

Every diagnostic is a YANG RPC registered as a CLI command. The MCP tool list
is generated from the registered RPCs, so a new diagnostic appears to an AI
agent with no MCP code change. This held across every diagnostic area and
is the reason none of them needed a bespoke transport.

| Area | What it exposes |
|------|-----------------|
| Runtime state | L2TP observer and CQM, interface counters, component and plugin status, traffic |
| Event history | global event ring, BGP peer FSM history, L2TP tunnel and session FSM history |
| Metrics query | Prometheus text filtered by name and labels, L2TP and BGP health summaries |
| Packet capture | decoded rings and raw byte capture (`packet-capture.md`) |
| Active probes | ping, traceroute, route lookup (`active-probes.md`) |
| Health | component health registry, HTTP `/health` returning 200 or 503 |
| Log query | slog ring handler split into `general` (`debug`/`info`) and `faults` (`warn`/`error`) sub-rings bounded by `system log buffer` (`max-entries`, default 4096; `max-memory`, default 8 MiB), with per-target pending-syslog cursors, `pending-count`/`dropped-count`, and `\| limit` filters (`level`, `component`, `plugin`, `operation`, `state pending`, `host`) |
| Live diagnostics | single-call bounded daemon snapshot (`show system diagnostics`) across version, health, doctor, reports, crashes, plugins, reload, recent logs and runtime (including watchdog, hung-handler, and bad-packet counts) |
| Execution trace | Go flight recorder (on by default; disable via `environment { flight-recorder false; }`), on-demand snapshot capture, and snapshot retrieval (`show system trace`, `request system trace snapshot`) |
| Plugin runtime | cross-process `\| limit plugin <name>` inspection on goroutines, profiles (`\| summary`), Go memory, OS `/proc/<pid>` memory, and plugin log rings with non-destructive host fallback |
| Operation correlation | process-scoped `op-<N>` IDs (`internal/core/opid`) propagated across commands, reloads, logs, events, report-bus issues, and audit records, queried with `\| limit operation <id>` |
| Reload history | 32-entry leaf-locked reload transaction journal (`show system reload \| history`) with per-plugin verify/apply/rollback timings and errors |
| Liveness & wedge survival | bounded 60s operator handler timeouts (`doctor-command-handler-hung`) and always-on daemon liveness watchdog (`internal/core/watchdog`, `show system watchdog`, `doctor-daemon-stall-detected`) |
| Dataplane drift | read-only intent-vs-actual checks (`internal/core/drift`, `ze-plugin-callback:drift-check`) across internal and forked plugins (`firewall`, `fib-kernel` and `fib-vpp` for IP and MPLS, `interface`, `ipsec`), exposed via `show system drift [\| limit subsystem <name>]` and `show doctor` (`doctor-dataplane-drift`), with a background monitor (`internal/core/drift/monitor.go`) |
| Decision trace | read-only offline firewall packet evaluation over `firewall.LastApplied()` (`show firewall trace`), alongside existing BGP best-path (`show rib bgp \| best \| reason`) and policy dry-run (`show policy test`) |
| Bad-packet ring | always-on 16-slot x 4 KiB circular ring (`internal/core/badpacket`) of malformed wire and panic-unwind frames queried via `show system bad-packets [\| limit protocol <name>] [\| first <N>]` |
| Support bundle modules | registrable `internal/core/supportreg` leaf combining 20 static modules with 7 core and 3 daemon-registered bounded live runtime modules in `request support archive` |
| MCP state resources | read-only `ze://diagnostics` live snapshot over MCP `resources/list` and `resources/read` with command-scope authorization and a 5s live-state cache TTL |

### Live diagnostics (`show system diagnostics`)

`show system diagnostics` aggregates ten bounded sections in one read-only YANG RPC
(`ze-cmd:show-system-diagnostics`): `version`, `health`, `doctor`, `errors`,
`warnings`, `crashes`, `plugins`, `reload`, `recent-logs`, and `runtime`.
Because it registers under the shared `show system` YANG tree, CLI, SSH, web,
REST, gRPC, and MCP all expose it automatically with no MCP-specific code.
MCP also publishes the same read-only snapshot as `ze://diagnostics` (see below).

List sections cap their payloads newest-first (`32` errors, `64` warnings, `16`
crashes, `32` warn/error log entries) and report `total-count` and `truncated`
so operators and agents know when to drill into full listings. `plugins`
reports summary counts and expands only unhealthy or fault-bearing plugins.
`runtime` also reports `watchdog-running`, `stall-count`,
`hung-handler-count`, and `bad-packet-count` (`badpacket.Count()`) under leaf
locks or atomics without acquiring `Server.txLock`.
When an optional runtime source (`doctor`, `plugins`, or `reload`) cannot
answer, that section returns `"available": false` with its `reason` or `error`
while every other section still succeeds. `version` reads structured build and
appliance provenance from `version.BuildIdentity`.

<!-- source: internal/component/cmd/show/diagnostics.go -- handleShowSystemDiagnostics, diagnosticsRuntime -->
<!-- source: internal/core/version/version.go -- BuildIdentity -->
<!-- source: internal/core/badpacket/badpacket.go -- Count -->

### Execution flight recorder (`show system trace`)

Daemon startup starts the process-global Go execution flight recorder in
`internal/core/flightrec` (`10s` / `4 MiB` rolling window) by default, and
stops it on shutdown. Operators can disable it via
`environment { flight-recorder false; }` (or `ze.flight-recorder=false`,
default `true`) to avoid Go runtime execution-trace overhead on idle and
steady-state daemons while keeping mutex/block sampling and the liveness
watchdog active. If `flightrec.Start` returns an error at startup, the daemon
logs a warning and continues to start. Recovered `taskguard` panics, slow plugin
deliveries, hung operator command handlers (`"hung-command"`), and daemon
liveness watchdog stalls (`"watchdog-stall"`) call `flightrec.CaptureAuto` with
a 30-second cooldown to freeze the preceding execution window into a 4-slot
in-memory snapshot ring (4 MiB cap per snapshot) whenever the recorder is
enabled (silent no-op when disabled).

Operators and AI agents capture a snapshot on demand with
`request system trace snapshot` (`ze-cmd:request-system-trace-snapshot`), list
recorder status and retained snapshot metadata without raw trace bytes with
`show system trace` (`ze-cmd:show-system-trace`), and fetch one snapshot's
`go-trace-base64` payload with `show system trace | limit id <id>`. Refusals for a
stopped recorder or an unknown identifier return an operator error naming
`ze show system trace`.

<!-- source: internal/component/cmd/show/trace.go -- handleShowSystemTrace, handleRequestSystemTraceSnapshot -->
<!-- source: internal/core/flightrec/flightrec.go -- Start, Stop, CaptureAuto, CaptureNow -->

### Operation correlation (`internal/core/opid` and `| limit operation <id>`)

`internal/core/opid` is a stdlib-only leaf package that mints monotonic,
process-scoped correlation IDs (`op-<N>`) and attaches them to
`context.Context` (`New`, `With`, `Ensure`, `From`). `Dispatcher.Dispatch`
ensures an `operation-id` on `CommandContext.RequestContext` at dispatch entry,
and `doReloadContext` ensures an `operation-id` for every config reload trigger
(SIGHUP, queued SIGHUP, CLI commit, `request reload`, and confirmed-commit
revert).

The four diagnostic stores carry `operation-id` automatically without breaking
uncorrelated callers:

- `slogutil.LogRing` captures `opid.From(ctx)` (or an explicit `"operation-id"`
  attribute) on `LogEntry.OpID` and in encoded attributes while preserving
  redaction and `general`/`faults` sub-ring separation, and filters newest-first
  via `SnapshotWithOp`.
- `pluginserver.EventRing` captures `operation-id` via `appendWithOp` and
  filters via `SnapshotWithOp` (`docs/architecture/diagnostics/event-history-rings.md`).
- `report.Issue` carries optional `operation-id` (`omitempty`), populated by
  `RaiseErrorContext` / `RaiseWarningContext` or promoted from
  `detail["operation-id"]`, and optional `network-instance` (`omitempty`,
  absent for `default`). Active warnings deduplicate on
  `warningKey{source, networkInstance, code, subject}` so identical warnings in
  `default` and named VRFs never overwrite each other. To prevent a noisy VRF
  from starving `default` or other VRFs, the report bus enforces a per-`(source,
  instance)` active-warning cap of `max(1, warningCap/32)`
  (`ReportActiveWarningsPerInstanceShare = 32`, i.e., 32 at the default cap of
  1024) and a named-VRF aggregate cap of `max(1, warningCap/4)` (256 at 1024),
  evicting only within the offending named VRF with `default`-protecting
  eviction and logging throttled overflow warnings under
  `report.CodeReportQuotaExceeded` (`doctor-report-quota-exceeded`).
- `audit.Entry` persists optional `operation-id` (`omitempty`) in JSON-lines
  audit logs and filters via `audit.Filter.OpID`.

`show log recent` (registered alongside `| limit plugin <name>` in one
`command.RegisterPipeFilters` call so both compose), `show event recent`,
`show errors`, `show audit`, and `show system reload | history` register the
command-owned `| limit operation <id>` pipe filter. Because pipe filters propagate
from the command registry, MCP exposes it automatically as
`pipe: [{"name": "limit", "args": ["operation", "<id>"]}]` with zero MCP-specific code.

<!-- source: internal/core/opid/opid.go -- New, With, Ensure, From -->
<!-- source: internal/core/slogutil/ring.go -- LogEntry, ringHandler.Handle, SnapshotWithOp -->
<!-- source: internal/core/report/report.go -- Issue, warningKey, CodeReportQuotaExceeded, RaiseWarningInInstance, RaiseErrorContext, RaiseWarningContext -->
<!-- source: internal/component/plugin/server/doctor_codes.go -- diagnostic registration for doctor-report-quota-exceeded -->
<!-- source: internal/core/audit/audit.go -- Entry -->
<!-- source: internal/core/audit/query.go -- Filter, Log.Query -->
<!-- source: internal/component/cmd/show/op_pipe.go -- operation pipe filter registration and parsing -->
<!-- source: internal/plugins/log/cmd/register.go -- RegisterPipeFilters for show log recent -->

### Reload transaction history (`show system reload | history`)

`reloadGeneration` retains a 32-entry circular history ring protected by its
existing leaf mutex `reloadGen.mu` (never `Server.txLock`). During
`doReloadContext`, a context-attached `ReloadTrace` collects sorted
`changed-roots` (capped at 32), `tx-state` (`committed`, `aborted`,
`rolled-back`, or `no-op`), and per-plugin `verify-ms`, `apply-ms`,
`rollback-ms`, `status`, and bounded `error` steps from
`transaction.TxResult.PluginSteps`. When
`runReloadContext` finishes (for every
processed reload, excluding `ErrReloadInProgress`),
`Server.MarkReloadProcessedWithRecord` advances `generation`, updates the fence,
and appends the `ReloadRecord` (`generation`, `operation-id`, `trigger`,
`outcome`, `started-at`, `finished-at`, `duration-ms`, `changed-roots`,
`tx-state`, `plugins`, `error`).

Read-only `show system reload | history [| first <N>]` (supporting
`| limit operation <id>`) reads the ring newest-first under `reloadGen.mu`, while
`show system reload | status` keeps the reload fence semantics unchanged and adds
optional `last-operation-id`.

<!-- source: internal/component/plugin/server/reload_generation.go -- MarkReloadProcessedWithRecord, ReloadStatusWithOp, ReloadHistory -->
<!-- source: internal/component/plugin/server/reload_history.go -- ReloadRecord, ReloadPluginStep, ReloadTrace, WithReloadTrace -->
<!-- source: internal/component/config/transaction/orchestrator.go -- PluginStepResult, TxResult.PluginSteps -->
<!-- source: internal/component/cmd/show/reload_history.go -- reloadHistoryData -->
<!-- source: internal/component/cmd/show/reload_status.go -- handleShowSystemReload, reloadStatusData -->

### Bounded handler timeouts and daemon liveness watchdog (`show system watchdog`)

Core diagnostic commands (`show system diagnostics`, `show system goroutines`,
`show system profile`, `show system trace`, `show runtime memory`,
`show system memory`, `show log recent`, `show event recent`, `show errors`,
`show warnings`, `show system reload | status`, `show system reload | history`, and
`show system watchdog`) read only leaf mutexes or atomics and never acquire
`Server.txLock` or config-write locks, keeping diagnostics responsive even if a
config transaction wedges.

`Dispatcher` enforces a bounded execution deadline (`60s` default, configurable
via `setHandlerTimeout` for tests) on operator/external builtin dispatches
(`ctx == nil || ctx.Process == nil`). Command owners whose work legitimately
takes longer declare a generic `HandlerTimeout func(command.ValidatedArgs) time.Duration`
hook on `RPCRegistration` / `RegisterOptions` — `show system profile` declares
`duration + 15s` — keeping command-specific logic out of generic dispatch.
Plugin-originated internal RPC dispatches (`ctx.Process != nil`, such as RS/RR
source-DOWN departures) stay governed solely by their plugin lifecycle context
without an unrelated `60s` expiry. When a timed handler ignores cancellation
past its deadline and a `100ms` grace window, `Dispatcher` returns a structured
operator error naming `operation-id` and `ze show system goroutines | limit mode blocked`,
records a `HungHandlerRecord` in `Server`'s 16-slot leaf-locked ring, raises
`doctor-command-handler-hung` on the report bus, and invokes
`flightrec.CaptureAuto("hung-command", cmdName)`. Cooperative caller
cancellation returns cleanly without raising `doctor-command-handler-hung`.

A handler that panics, on time or after it was recorded as hung, ends only its
own command: `taskguard` contains the panic under
`ze_task_panics_total{component="command",task="handler"}`, and the handler
leaves the hung count once. A caller that must know when a cancelled or hung
handler really ended attaches an `InvocationWatch`
([commands](../api/commands.md#bounded-operator-handler-timeouts-and--limit-operation-id)).
<!-- source: internal/component/plugin/dispatch/panic_guard.go -- commandPanics -->
<!-- source: internal/component/plugin/dispatch/invocation_watch.go -- InvocationWatch -->

`internal/core/watchdog` runs an always-on liveness goroutine started beside
`flightrec.Start()` in `cmd/ze/hub/main.go` and joined on `Stop()`. Every `2s`,
it checks scheduler wake-up drift (`5s` stall threshold) and probes registered
via `watchdog.RegisterProbe` (preserving the core-tier boundary so
`plugin/server` registers `"config-tx-lock"` flagging `txLock` held past `45s`
and `"command-handlers"` flagging active hung handlers). On stall detection
(rate-limited by a `30s` cooldown), the watchdog captures bounded goroutine
stacks (`256 KiB` cap) and calls `flightrec.CaptureAuto("watchdog-stall", probe)`
into an 8-slot stall ring, and raises `doctor-daemon-stall-detected`.
`show system watchdog` (`ze-cmd:show-system-watchdog`) exposes live watchdog
status, probe results, `hung-handlers`, and `recent-stalls`.

<!-- source: internal/component/plugin/dispatch/command.go -- Dispatcher.dispatchLine, HandlerTimeout -->
<!-- source: internal/component/plugin/dispatch/command_timeout.go -- HungHandlerRecord, HungHandlers -->
<!-- source: internal/component/plugin/server/command_timeout.go -- txLockWatchdogProbe, hungHandlerWatchdogProbe, registerWatchdogProbes -->
<!-- source: internal/component/cmd/show/profile.go -- profileHandlerTimeout -->
<!-- source: internal/core/watchdog/watchdog.go -- Start, Stop, RegisterProbe, Status, StallRecord -->
<!-- source: internal/core/watchdog/doctor_codes.go -- CodeDoctorDaemonStallDetected -->
<!-- source: internal/component/cmd/show/watchdog.go -- handleShowSystemWatchdog -->
<!-- source: cmd/ze/hub/main.go -- watchdog.Start, watchdog.Stop -->

### External plugin runtime introspection (`| limit plugin <name>`)

`show system goroutines`, `show system profile` (composable with `| summary`),
`show runtime memory`, `show system memory`, and `show log recent` register a
command-owned `| limit plugin <name>` pipe filter via `command.RegisterPipeFilters`.
Because pipe filters propagate automatically from the command registry, CLI,
SSH, web, REST, gRPC, and MCP all expose plugin targeting
(`pipe: [{"name": "limit", "args": ["plugin", "<name>"]}]`, or combined with
`{"name": "summary"}` on `show system profile`) with zero MCP-specific code.
Queries without `| limit plugin` keep their existing daemon-local behavior unchanged.

Go-runtime queries route identically over `DirectBridge` (in-daemon plugins)
and TLS `MuxConn` (forked external plugins) through `Server.InspectPlugin` and
the SDK's auto-started independent `ze-plugin-callback:runtime-inspect` worker,
so inspection still answers when a plugin's ordinary `eventLoop` is deadlocked.
Every response tags `plugin`, `process-mode` (`internal` or `external`), and
`pid`. When a forked external plugin cannot answer (wedged runtime, timeout,
disconnected transport, or non-Go binary), `Server.InspectPlugin` never sends
`SIGQUIT` or any signal; it returns a structured `fallback: true` snapshot with
`fallback-reason`, `rpc-error`, host Linux `/proc/<pid>` metrics (`state`,
`wchan`, `threads`, `vm-rss-kb`, `fd-count`), and the plugin's last 32
`stderr-tail` lines.

<!-- source: internal/component/plugin/server/runtime_inspect.go -- Server.InspectPlugin, Server.InspectPluginHost -->
<!-- source: internal/component/cmd/show/plugin_inspect.go -- plugin pipe filters and fallback builders -->
<!-- source: internal/plugins/log/cmd/handlers.go -- handleLogRecent -->

### Dataplane drift (`show system drift`)

`internal/core/drift` provides a core leaf registry (`drift.Register`,
`drift.RegisterRemoteCollector`, `drift.RegisterRemoteLister`,
`drift.RegisterConfiguredLister`) for read-only
intent-vs-actual dataplane drift checks bounded in time ("The limits of a check")
and to `64` findings per subsystem (`MaxFindingsPerSubsystem`). On `Server.StartWithContext`,
`plugin/server` wires `collectPluginDrift` and `listPluginDriftSubsystems` into
`internal/core/drift` and fans out `ze-plugin-callback:drift-check` (`sdk.OnDriftCheck`,
or `sdk.OnConcurrentDriftCheck` for the two FIB plugins, whose check runs beside a commit)
across both internal (`DirectBridge`) and forked (`MuxConn`) plugins declaring
Stage 1 `drift-subsystems` (`firewall`, `fib-kernel`, `fib-vpp`, `interface`,
`ipsec`). Plugins whose check disrupts packet forwarding declare those names in
`manual-drift-subsystems` with a forwarding-impact reason so `drift.CheckAll`
skips them without contacting the plugin, leaving them `unavailable` with the
explicit `show system drift | limit subsystem <name>` command. On Ze's patched
VPP (`0114-fib-mp-safe-route-dumps`), `fib-vpp` queries run MP-safe without a
worker barrier so `fib-vpp` participates normally in automatic and general
sweeps. The two FIB subsystems cover IP routes and MPLS entries.

`show system drift` (`ze-cmd:show-system-drift`) exposes every non-disruptive
registered subsystem under one uniform JSON shape (`status`, `subsystems`,
`count`, `drifted-count`) and lists manual-only subsystems as `unavailable`
until targeted via the command-owned `| limit subsystem <name>` pipe filter. `internal/core/drift/register.go` also registers the `dataplane-drift`
`DoctorPhaseRuntime` check under `doctor-dataplane-drift` (fix
`ze show system drift`). A drift checker only reads: it changes neither the
dataplane nor the report bus. The background monitor below raises the warnings.
`firewall` serializes its drift check with `reconcileMu` (answering `unavailable`
during a `TableRestore`) and `interface` serializes with `operationMu` (answering
`unavailable` while a config reload is open between operations) so neither races
in-flight applies.

#### The limits of a check

`internal/core/drift` declares the first two limits, and every other limit is longer
than what it waits for:

| Limit | Value | Why |
|-------|-------|-----|
| One check (`drift.CheckTimeout`) | 15 s | VPP takes 4.5 s to list 1,000,000 IPv4 routes, so about 6 s for a full table of both families. The rest is for a slower router |
| All the checks of one run (`drift.SweepTimeout`), which `CheckAll` applies for each caller | 30 s | The checks run one after another. A plugin that hangs uses up one limit, and a full table still has the other |
| `show system drift`, `show doctor` and `show system diagnostics` in the daemon (`dispatch.DefaultHandlerTimeout`) | 60 s | `show doctor` waits up to 15 s for the doctor checks of the plugins (`plugin.DoctorPluginsTimeout`): 5 s in the queue, then 10 s for all the checks of one plugin, and the plugins run at the same time. The sweep takes 30 s more. That is 45 s, and 15 s are left for the other checks |
| `ze doctor` asking the daemon (`daemonDoctorTimeout`) | 67 s | 20 s for the connection and the login (`sshclient.ConnectTimeout`), those 45 s, and 2 s of margin |

The support archive and the background monitor have no limit of their own. A plugin
that lets one check run out of time is not asked again in the same run: it answers one
request at a time, so its other subsystems would each take a limit too. When the time
of the whole run ends first, each subsystem that is left says so, and no plugin is
said to hang.

A check that is queued in a plugin inside the daemon does not run when its caller
stopped waiting, so a caller that tries again does not add one more stop of
forwarding ([process-protocol.md](../api/process-protocol.md), "A late callback").
<!-- source: internal/core/drift/drift.go -- CheckTimeout, SweepTimeout, CheckAll -->
<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput.ManualDriftSubsystems -->
<!-- source: internal/component/plugin/stage1/stage1_validators.go -- ValidateManualDriftSubsystemDecls -->
<!-- source: internal/component/plugin/stage1/stage1_checks.go -- stage1Checks drift-subsystems -->
<!-- source: internal/component/plugin/server/server_locks.go -- driftRegistry -->
<!-- source: internal/component/plugin/server/drift.go -- collectPluginDriftWithin, queryPluginDrift, manualDriftReport -->
<!-- source: internal/plugins/fib/vpp/drift.go -- driftSubsystem, checkDriftWhile, answerDriftCheckWhile -->
<!-- source: internal/plugins/fib/vpp/register.go -- engineRegistration -->
<!-- source: internal/component/vpp/bundle_pin.go -- PinnedVPPPatchDigest -->
<!-- source: internal/component/plugin/server/operator_session.go -- refuseOperatorDeclaration -->
<!-- test: internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftDoesNotStopForwarding -->
<!-- source: internal/component/cmd/show/yang/ze-cli-show-cmd.yang -- container drift -->
<!-- source: internal/component/doctor/local_route.go -- daemonDoctorTimeout -->
<!-- source: internal/component/support/runtime_collectors.go -- collectDrift -->
<!-- test: internal/core/drift/limits_test.go TestDriftLimitsFitAFullTable, TestDriftCheckAllBoundsItself -->
<!-- source: internal/component/plugin/doctor_limits.go -- DoctorPluginsTimeout -->
<!-- test: internal/component/doctor/cmd/drift_limit_test.go TestDoctorHasTimeForTheDriftSweep -->
<!-- test: internal/component/doctor/cmd/show_unchecked_test.go TestDoctorLimitsCountEveryCheckOfAPlugin -->
<!-- test: internal/component/plugin/server/doctor_batch_limit_test.go TestDriftSweepOutOfTimeBlamesNoPlugin -->
<!-- test: internal/plugins/fib/vpp/drift_deployment_integration_linux_test.go TestVPPDriftFullTableDeployment -->

#### Background drift monitor

`internal/core/drift/monitor.go` runs the same checks on an interval. One worker
goroutine makes one sweep at a time. The package
reads no configuration: its owner gives the interval to `drift.SetInterval`, and
`drift.Start` and `drift.Stop` bound its life. Both `Stop` and `SetInterval(0)`
cancel a sweep in flight, which then publishes nothing. Each sweep reads the
declared and configured sets again once `CheckAll` finishes so a newly started
subsystem is accepted and a removed one leaves without flashing `unreadable`,
while a new unqueried subsystem stays `not-checked`.
<!-- source: internal/core/drift/monitor.go -- Start, Stop, SetInterval, sweep -->

The hub is that owner. At boot it gives the monitor the value of `system
diagnostics drift-interval`, then starts it. A reload changes the interval only
once its configuration is accepted, so a refused commit keeps the one in force. A
stop ends the monitor before the drain withdraws routes, and every exit ends it
before the plugin server stops, because a check asks the plugins. The hub also
gives the monitor each metrics registry it installs. One is installed when
telemetry starts at boot, and one when BGP starts on a reload that adds
`telemetry` too.
<!-- source: cmd/ze/hub/main_system.go -- applyDriftInterval, startDriftMonitor, installMetricsRegistry -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig, stopAPI -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext, acceptPublished -->
<!-- source: cmd/ze/hub/register_telemetry.go -- metrics.StartExporter -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- leaf drift-interval -->
<!-- source: internal/component/config/system/system.go -- SystemConfig, ExtractSystemConfig -->
<!-- source: internal/component/config/system/diagnostics.go -- extractDriftInterval -->
<!-- test: cmd/ze/hub/drift_monitor_test.go TestHubDriftMonitorWiring, TestHubDriftMonitorStopsBeforePluginsOnRefusedStart, TestHubDriftMonitorStopsBeforeDrain -->

| Event | What the monitor does |
|-------|-----------------------|
| `Start`, or a new interval | Waits one full interval before the next sweep, so a dataplane that is still converging is not reported |
| The same interval again | Nothing. The running wait continues, so an unrelated reload does not delay a sweep |
| Interval `0` | Stops the sweeps, and withdraws its warnings and its numbers, because nothing would correct them any more. The state of each dataplane is then `not-configured` |
| A subsystem is newly declared | Gives it all its metrics at once, before any sweep |
| A subsystem is `drifted` | Raises the warning `doctor-dataplane-drift` (source `drift`, subject the subsystem), and refreshes it only when the number of findings changes |
| A subsystem is `clean` | Clears the warning |
| A subsystem is `unavailable` or `error` | Keeps the warning, because nothing shows that the drift ended |
| No process answers for a subsystem any more | Keeps the metrics, and says `unreadable` at once. Keeps the warning for ten minutes, then clears it. A plugin that restarts is away for a moment too, and one sweep cannot tell it from a removed plugin |
| A process answers again | Says `not-checked` until the next sweep. `unreadable` would fire an alert for a plugin that only restarted, when the interval is long |
| The plugin that declared it leaves the configuration, or declares it no more | Removes the metrics at once |

The monitor publishes three metrics for each subsystem that exists, in the form of
[metrics.md](../../plugin-development/metrics.md#naming-policy). `about` is `drift` in all
of them:

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `ze_dataplane_state` | gauge | `dataplane`, `about`, `state` | 1 for the state that holds, 0 for the others |
| `ze_dataplane_differences` | gauge | `dataplane`, `about` | Findings of the last sweep that could read the dataplane. A sweep that could not leaves it, and the state says so |
| `ze_dataplane_checks_total` | counter | `dataplane`, `about`, `result` | Checks by result, each present at 0 from the start |

| State | From | Why it has a word of its own |
|-------|------|------------------------------|
| `not-configured` | Interval `0` | The word of the naming policy for an optional subject that is off |
| `not-checked` | No sweep has ended since the start, or since the plugin came back | It is not clean, and nothing is wrong |
| `clean`, `drifted` | The status of the same name | The words of `show system drift` |
| `unavailable` | The status of the same name | It can last for ever, as for the firewall on VPP. An alert on a failed read would then never end |
| `unreadable` | The status `error`, or a plugin that is away | The word of the naming policy for a failed read |

`not-configured` and `not-checked` are no results, so `ze_dataplane_checks_total` has the
other four. A sweep that got no answer from a plugin that is away counts no check.

The monitor asks the plugin server two questions, and keeps them apart:

| Question | Answer of the plugin server | Used for |
|----------|-----------------------------|----------|
| Whom can a check ask? | `listPluginDriftSubsystems`: what the running plugins declared, through `drift.Subsystems` | The sweep, the warning, `show system drift` and `show doctor` |
| What exists? | `listConfiguredDriftSubsystems`: what each configured plugin declared in its last Stage 1, whether it runs, restarts or has failed for good | The metrics |

The second answer is held by the name of the plugin, so it outlives the process. The
metrics go when the plugin leaves the configured set of the process manager. A refused
reload can take a plugin that was down out of that set and put it back, so a plugin in the
record of `restoreHeldDown` counts as configured, and its numbers survive the reload. A
plugin that fails before Stage 1 declared nothing, so it has no metrics.

A change of either answer wakes the worker through `drift.DeclarationsChanged`, and the
worker then reads both itself. So no lock is held across the core and the plugin server.
`Register` calls it for a local checker. The plugin server calls it when

- a plugin reaches the running stage, because `listPluginDriftSubsystems` lists none before it
- the process of a plugin ends, before its failure policy acts and again after
- the registrations of a process are released, which a restart does too
- a plugin leaves the configured set, and when `restoreHeldDown` ends its record

A local checker that is unregistered gives no reason, so its metrics stay for ten minutes.
Where no sweep comes by then, the worker looks again by itself. During a sweep the worker
does nothing else, so a plugin that starts or ends then is shown when the sweep ends.

`monitorSeries` holds what is published apart from the metrics registry, so a registry
that is set later, or replaced, has the whole set when `SetMetricsRegistry` returns. The
counts of a new registry start at 0.

A plugin writes the subsystem and the status of its answer itself. The plugin server does
not read that subsystem: the report carries the name it asked for, so a faulty plugin
cannot answer for the dataplane of another one. The monitor
publishes only the names that `drift.Subsystems` declares, and takes an unknown
status as `error`, so a plugin cannot add metric series. A `drifted` answer that
counts no finding is published as `1`, never as `0`.
<!-- source: internal/core/drift/monitor.go -- Start, Stop, SetInterval, Interval, sweep, expireAbsent, withdraw -->
<!-- source: internal/core/drift/monitor_metrics.go -- SetMetricsRegistry, dataplaneState, monitorSeries, newMonitorVectors -->
<!-- source: internal/core/drift/drift.go -- DeclarationsChanged, watchDeclarations -->
<!-- source: internal/component/plugin/server/startup.go -- engineStartupSink.onRunning -->
<!-- source: internal/component/plugin/server/drift.go -- listConfiguredDriftSubsystems, driftConfiguredPlugins, registerDriftSeams, driftReportFromRPC -->
<!-- source: internal/component/plugin/server/failure_policy.go -- superviseProcess -->
<!-- source: internal/component/plugin/server/instance_record.go -- unconfigurePlugin -->
<!-- source: internal/component/plugin/server/startup_optional.go -- restoreHeldDown -->
<!-- test: internal/core/drift/monitor_configured_test.go TestDriftSeriesOutliveAPluginThatFailedForGood, TestDriftSeriesOfARestartingPluginHaveNoGap, TestDriftSeriesOfAPluginThatNeverAnswered -->
<!-- test: internal/component/plugin/server/drift_configured_test.go TestDriftSeriesOutliveTheRespawnLimit, TestDriftSeriesGoWithAReload, TestDriftHeldDownPluginKeepsItsDataplane, TestDriftAnswerUnderAnotherName -->
<!-- test: internal/core/drift/monitor_series_test.go TestDriftSeriesArePresentBeforeTheFirstSweep, TestDriftSeriesFollowEachOutcome, TestDriftSeriesFollowTheInterval, TestDriftSeriesSurviveAPluginRestart, TestDriftSeriesWithoutSweeps, TestDriftSeriesComeWithALateRegistry -->
<!-- test: internal/component/plugin/server/drift_declared_test.go TestDriftMonitorLearnsOfAPlugin -->

With `firewall backend vpp`, the `firewall` check answers `unavailable` once tables are
applied, because Ze does not read the firewall back from VPP. The answer names the
`vppctl` commands that show what VPP holds.
<!-- source: internal/component/firewall/drift.go -- checkFirewallDrift -->
<!-- source: internal/plugins/firewall/vpp/backend_linux.go -- backend.ReadbackUnavailable -->

The `fib-kernel` check compares routes by route table, prefix, and metric, in
every route table. It retains every Ze route listed for each prefix and table,
and reports missing routes, mismatches, and any extra Ze routes
(including stale routes left at other metrics) with the metric in `detail`.
A mismatch is another next hop, or another label pushed on a path, on any path of
the route ([the labels of a push](../mpls/mpls-kernel.md#the-labels-of-a-push)).
The same check then compares the MPLS label entries, as
[mpls-kernel.md](../mpls/mpls-kernel.md#the-drift-check-of-the-kernels-label-entries)
describes. `checked` counts the IP routes of all tables and the MPLS labels
together, and one limit of 64 findings covers both, IP routes first. The subject of
a finding is the prefix alone for a route of the main table, the prefix with its
table for any other, such as `10.0.0.0/8 table 1001`, and `mpls label 1001` for a
label. Routes and labels that a previous run left are not reported while the
startup sweep still owns them.
<!-- source: internal/plugins/fib/kernel/drift.go -- checkDriftWhile, checkRouteDrift, compareRoute -->
<!-- source: internal/plugins/fib/kernel/routepaths.go -- wantedForwarding -->
<!-- source: internal/plugins/fib/kernel/mplsdrift.go -- checkLabelDrift, mplsLabelSubject -->
<!-- source: internal/plugins/fib/kernel/routekey.go -- routeKey.String -->

<!-- source: internal/core/drift/drift.go -- Register, RegisterRemoteCollector, CheckAll, Check, Subsystems, MaxFindingsPerSubsystem -->
<!-- source: internal/core/drift/register.go -- CodeDoctorDataplaneDrift, checkDataplaneDrift -->
<!-- source: internal/component/plugin/server/drift.go -- collectPluginDrift, queryPluginDrift, listPluginDriftSubsystems -->
<!-- source: internal/component/cmd/show/drift.go -- handleShowSystemDrift, subsystemLimitPipeFilter -->

### Firewall decision trace (`show firewall trace`)

Alongside BGP's existing `show rib bgp | best | reason` (`SelectBestExplain`) and
`show policy test` dry-run evaluators, `firewall.EvaluatePacket` provides a pure
read-only decision-trace evaluator over `firewall.LastApplied()`. Exposed as
`show firewall trace` (`ze-firewall:show-trace`, backend-independent across
kernel and VPP), it accepts `table` (mandatory), `chain`, `protocol`,
`source-address`, `destination-address`, `source-port`, `destination-port`,
`input-interface`, `output-interface`, and `connection-state`, walking terms
with a bounded call-stack depth (`maxTraceDepth = 16`) across jumps, gotos,
named sets, modifiers, and default policies. Predicates that require live kernel
runtime state (such as `MatchDestinationLocal`, `MatchIPsecTransform`, or
`MatchTCPFlags`) mark the step `unevaluated: true` and set `incomplete: true`
rather than fabricating a match or verdict.

<!-- source: internal/component/firewall/explain.go -- EvaluatePacket, TraceQuery, TraceStep, TraceResult, maxTraceDepth -->
<!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace, parseTraceQuery -->

### Bad-packet ring (`show system bad-packets`)

`internal/core/badpacket` is an always-on 16-slot (`MaxRecords`) circular ring
storing offending wire frames capped at `4096` bytes (`MaxPayloadBytes`, 64 KiB
max total memory) with monotonic `pkt-<N>` IDs, protocol, optional
`network-instance` (`PacketRecord.NetworkInstance`, `omitempty`, populated via
`RecordInInstance`), peer, message type,
action, reason, original length, truncation flag, and lowercase hex payload. It
runs only on cold error and panic paths — BGP RFC 7606 actions
(`session_validation.go`), BGP header/length parse errors on both standard
(`session_read.go`) and coalesced (`session_coalesce.go`) read paths, and
`taskguard` panic recovery (`taskguard.Context.RawFrame`, captured inside
`finishReadBuffer` via `capturePanicFrame` only when `!*kept` before
`returnReadBuffer` recycles the buffer) — adding zero allocations on happy
paths.

`show system bad-packets [| first <N>]` (`ze-cmd:show-system-bad-packets`,
`<N>` `1..16`) returns captured records newest-first with command-owned pipe
filter `| limit protocol <name>`, and `show system diagnostics` reports `bad-packet-count`
in `runtime`.

<!-- source: internal/core/badpacket/badpacket.go -- PacketRecord, Record, RecordInInstance, Snapshot, Count, CopyBounded, MaxRecords, MaxPayloadBytes -->
<!-- source: internal/component/cmd/show/bad_packets.go -- handleShowSystemBadPackets, protocolLimitPipeFilter -->
<!-- source: internal/component/bgp/reactor/session_read.go -- finishReadBuffer, capturePanicFrame -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- recordBadUpdate -->

### Registrable support bundle modules (`internal/core/supportreg`)

`internal/core/supportreg` replaces the hardcoded central module map in
`internal/component/support/modules.go` with a stdlib-only core leaf registry
(`supportreg.Register(name, fn) func()`, `Names`, `Snapshot`).
`internal/component/support/register.go` registers all 20 existing static
modules plus 7 bounded core live runtime modules (`log-ring`, `report`,
`health`, `watchdog`, `bad-packets`, `drift`, `goroutines`). During
`Server.StartWithContext` / `Server.Stop`, `internal/component/plugin/server`
registers and unregisters 3 daemon-backed live modules (`event-ring`,
`plugins`, `reload-history`) through `internal/core/supportreg` without
importing `internal/component/support`.

The `routes` module has the routes of the default network instance at its top level:
`routes` and `count`. On a router with named instances, `instances` has one block for
each, with `instance`, `table`, and its own `routes` and `count`. A block that
cannot be read has `error` in place of its routes, and the others are still collected.
With no named instance a failed read fails the module, and the manifest records it.
The daemon knows its instances from the running config. The command typed on the router
finds them from the VRF devices that Ze made. If it cannot read them,
`instances-error` says why, beside the default routes. One budget of 50000 routes covers all
blocks, the default one first, and each block that was cut has `truncated`.
<!-- source: internal/component/support/support.go -- collectRoutes, routeBlock -->

The `config` module hides secrets in two steps. First, each leaf that the schema marks
as a secret shows `/* SECRET-DATA */`, and so does each secret inside the text of a
configuration template. Then each leaf whose name is in a fixed list shows `REDACTED`,
because a leaf that the schema does not mark can hold a secret too. If the schema cannot
be loaded, the module holds no configuration and says why. `--sensitive` turns off both
steps, and the module holds every secret in clear, the ones stored as `$9$` included.
A `$9$` value inside a template keeps the form it was written in.
<!-- source: internal/component/support/support.go -- collectConfig -->
<!-- source: internal/component/support/sanitize.go -- maskedConfig, sanitizeConfig -->

The `dns` module (`collectDNS` / `collectDNSFromResolvers` in
`internal/component/support/support.go`) records Ze's own selected DNS servers
and origins from `system.ProcessResolvers()` (matching `show system dns`) and
never reads or copies the host's `/etc/resolv.conf`.
<!-- source: internal/component/support/support.go -- collectDNS, collectDNSFromResolvers -->

<!-- source: internal/core/supportreg/registry.go -- Register, Names, Snapshot, Collector, CollectOptions -->
<!-- source: internal/component/support/modules.go -- ModuleNames, ModuleList, filterModules -->
<!-- source: internal/component/support/runtime_collectors.go -- collectLogRing, collectReport, collectHealth, collectWatchdog, collectBadPackets, collectDrift, collectGoroutines -->
<!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules, unregisterSupportModules -->

### MCP live diagnostics resource (`ze://diagnostics`)

When constructed with a non-nil command dispatcher (`cfg.Dispatch != nil`), the
MCP Streamable HTTP server appends read-only `ze://diagnostics` to `cachedResources`
for `resources/list`. `resources/read` on `ze://diagnostics` enforces caller command
authorization via `checkCommandScope("show system diagnostics")` and dispatches
`"show system diagnostics"` through `cfg.Dispatch`. Single-site `stampCacheHints`
stamps `ttlLiveStateMs` (`5000` ms) and `cacheScope: "private"` on `ze://`
reads while keeping `3600000` ms (1 h) on embedded `ui://` assets and
`resources/list` (`docs/architecture/mcp/overview.md`).

<!-- source: internal/component/mcp/resources.go -- diagnosticsResourceURI, resourcesList, resourcesRead, readDiagnosticsResource -->
<!-- source: internal/component/mcp/caching.go -- ttlLiveStateMs, stampCacheHints, resourceReadURI -->

### Structured log fields

`show log recent` keeps each record's `timestamp`, `level`, `component` and
`message`, with its structured fields in `attributes` (an object, or null when
absent). JSON and the normal CLI rendering expose the same fields in the same
entry: an error or protocol rejection reason is not inferred from another log message.

The ring captures logger-bound attributes, nested groups and resolved `LogValuer`
values. JSON scalar fields stay typed. Opaque `Any` values retain the standard slog
text handler's presentation as strings, including `TextMarshaler` and `Stringer`
redaction; querying JSON must not reveal fields the configured text log hid.
Resolution and text formatting run before shared capture locks. A standard slog
JSON handler then captures an immutable snapshot, without retaining caller-owned
maps, slices or attribute arrays. Attribute decoding happens only when queried.
`slogutil.LogRing` splits storage into two circular buffers (`general` for
`debug` and `info`, `faults` for `warn` and `error`) with a shared monotonic
sequence counter and approximate byte accounting bounded by
`system { log { buffer { max-entries 4096; max-memory 8388608; } } }`. When
either bound is exceeded, oldest non-fault entries rotate out of `general`
before any `warn` or `error` entry rotates out of `faults`. Each configured
syslog collector (`local`, `socket`, `host[*]`) tracks a pending delivery cursor
and `dropped-count` against the same shared entries so offline collectors buffer
without duplicating immutable attribute JSON and flush in chronological order
once online. Unfiltered queries merge both sub-rings newest-first by sequence
number, level-filtered queries read only the matching sub-ring, and
`show log recent | limit state pending [| limit host <addr>]` inspects buffered
entries alongside `pending-count` and `dropped-count`.
<!-- source: internal/core/slogutil/ring.go -- LogRing, GlobalLogRing, Configure, PendingSnapshot -->
<!-- source: internal/core/slogutil/syslog.go -- syslogDispatcher -->

The ring is inside the existing level and debug-filter handler chain. It does not
bypass filtering, expand a value that its `LogValuer` redacts, or change command
authorization. Log producers remain responsible for excluding secrets, just as
they are for the configured text/syslog backend. Crash reports keep their existing
message-only recent-log header rather than adding structured fields implicitly.

<!-- source: internal/plugins/log/cmd/handlers.go -- log query attributes -->

Browser command recall reports failed submission recording and failed JSON
delivery under separate doctor codes. Web network cleanup reports its own
failure before history cleanup starts. These bounded report-bus events also
appear in the daemon's `show doctor` recent-events check. The recall events
exclude commands, usernames and raw errors. The network event directs the
operator to `ze show log recent | limit level err | limit component web.server`.
<!-- source: internal/component/web/register_cli_history_diagnostic.go -- reportBrowserHistoryUnavailable, reportBrowserHistoryResponseFailure -->
<!-- source: cmd/ze/hub/register_web_history_diagnostic.go -- reportWebNetworkCleanupFailure -->
<!-- source: internal/component/doctor/checks_recent_events.go -- checkRecentEvents -->

## Ring buffers with atomic opt-in

A ring that is off costs nothing and takes no lock when on:

```
atomic.Pointer[Ring] field
CompareAndSwap to enable, Store(nil) to disable, Load() at every read site
```

The activation happens on an RPC handler goroutine while a reactor goroutine
reads the pointer on the hot path, so the pointer, not a mutex, is what makes
it race-free.

<!-- source: internal/component/bgp/reactor/raw_capture.go -- atomic ring activation -->

Decoded rings store numeric value types only, so appending allocates nothing.
String formatting is deferred to snapshot time. The L2TP observer's
pre-allocated fixed-size ring, whose snapshot returns copies, was reused for
every new ring with no change.

## VPP trace goes through the CLI socket

VPP exposes no typed govpp API for the data-plane trace. The trace command
dials the VPP CLI socket with `net.DialTimeout("unix", path, timeout)`, writes
the command, reads with a `bufio.Scanner` at a 4 MB buffer, and closes per
invocation. An environment variable overrides the socket path for tests.

<!-- source: internal/component/vpp/trace_linux.go -- CLI socket trace -->
<!-- source: internal/component/vpp/trace_other.go -- non-Linux stub -->

The response is unstructured text, which is the cost of this route. The command
input is validated with a regular expression, because the text goes to a shell
grammar the daemon does not own.

## Health registry

Components register a health check and the registry aggregates them. The HTTP
handler answers 200 when every check passes and 503 otherwise, so an external
supervisor needs no ze-specific client. `doctor-and-health-checks.md` covers
the check set and the offline `ze doctor` side.
