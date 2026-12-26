# Spec: vpp-telemetry-stat-groups

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | VPP is post-release under Thomas's 2026-11-28 ruling (`ze_vpp` compile-out-able); first release ships the Linux kernel dataplane only, and selectable VPP stat-segment telemetry groups extend post-release VPP observability |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze already exports VPP statistics to its Prometheus endpoint: `statsPoller`
reads the VPP stats segment and publishes interface counters (`interfaces`),
graph-node counters (`nodes`), system vector and input rates (`system`), and
`ze_vpp_stats_up`. Today that poller has four operational limits:

1. **Missing stat-segment groups.** An operator running VPP cannot scrape error
   counters (why packets drop), buffer-pool occupancy (`cached`, `used`,
   `available`), heap memory (`main` and `stat-segment`), or opt-in per-worker
   vector rates.
2. **No operator group selection or `per-node-counters` control.** Operators
   cannot restrict which groups Ze polls or turn on `statseg { per-node-counters on }`
   in `startup.conf`, and changing telemetry poll settings restarts managed VPP
   unnecessarily.
3. **No failure isolation and no operational status view.** `statsPoller.poll`
   returns on the first group read error, sets `ze_vpp_stats_up` to `0`, and
   skips every other group; and there is no unified `show vpp` operational
   status command showing telemetry connectivity and per-group state across CLI,
   SSH, web, REST, gRPC, and MCP.
4. **Three GoVPP v0.13.0 bugs against VPP v26.06.** Reading the vendored GoVPP
   v0.13.0 stats client revealed three defects that break VPP v26.06 statseg
   reads: missing `STAT_DIR_TYPE_GAUGE` (enum `9`) mapping causing all-zero
   buffer pools and zero `VectorRate`/`NumWorkerThreads`; missing symlink
   resolution in `UpdateDir` freezing `/err/<node>/<reason>` at poll 1; and a
   wrong `[n_threads][1]` assumption on `/sys/vector_rate_per_worker` (VPP
   v26.06 lays it out as `[1][n_threads]`), dropping worker threads `1..N-1`.

VyOS reference: T8382 `f712f1de0` (`~/Code/github.com/vyos/vyos-1x`) added a VPP
Prometheus exporter with selectable groups (`interfaces`, `err`, `buffer-pools`,
`system`, `workers`, `nodes`, `memory`, `nat44`, `acl`) and a
`per-node-counters` startup option where selecting `nodes` warns without it.
Unlike VyOS's separate exporter process, Ze publishes through its own
`metrics.Registry` and existing Prometheus HTTP exporter (VRF listener binding
is separate in `plan/post-release/features/spec-vrf-management-listeners.md`).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide registration, `pkg/` API stability, compile-tag (`ze_vpp`), and single command registry contracts
  → Decision: `pkg/` public API stays unchanged; `ze_vpp` stays compile-out-able; commands declare once and reach every surface
  → Constraint: no per-feature switch in core or central verb schemas; `ze-vpp:` handlers and YANG live in `internal/component/vpp`
- [ ] `internal/component/vpp/README.md`, `docs/architecture/vpp-host-tuning.md`, `docs/research/vpp-deployment-reference.md` - VPP component boundaries, `startup.conf` v26.06 grammar, runtime stats ownership, and VPP lifecycle decisions
  → Decision: VPP is post-release (`ze_vpp`); `runtimeStats` owns one stats connection and its telemetry worker per API generation; hot-reload via `startsSameVPP` keeps VPP running when `startup.conf` does not change
  → Constraint: changing `stats.groups` or `stats.poll-interval` must not restart managed VPP; changing `stats.segment-size`, `stats.socket-path`, or `stats.per-node-counters` changes `startup.conf` and restarts managed VPP
- [ ] `internal/component/cmd/README.md`, `docs/architecture/command-ownership.md`, `docs/architecture/api/commands.md` - command ownership, YANG container merge, structured nested operational trees, and pipe views
  → Decision: one rich nested operational subject `show vpp` (no `show vpp status` subcommand), lowercase kebab-case JSON keys, row lists with identity fields (no identity-keyed maps), and `| telemetry` pipe alias (canonical pipe spelling, one-word view shorthand `show vpp telemetry` handled automatically by the dispatcher)
  → Constraint: `ze-vpp-status-cmd.yang` must have a distinct module, namespace, and prefix from `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang`; `telemetry` must not clash with child commands `trace` or `runtime`; central `show` schema bans `"ze-vpp:"`
- [ ] `internal/component/telemetry/README.md`, `docs/architecture/decisions/001-pull-model-metrics.md`, `docs/plugin-development/metrics.md` - push-model `metrics.Registry`, naming policy, and raw cumulative `GaugeVec` `_total` rule
  → Decision: keep push-model `metrics.Registry` and preserve all 13 existing `ze_vpp_*` metric names and labels byte-for-byte
  → Constraint: raw cumulative VPP statseg error counters use `GaugeVec` with `_total` (`ze_vpp_error_count_total{node,reason}`) so VPP restarts/counter resets never panic and exported values equal statseg values
- [ ] `docs/contributing/patching-the-standard-library.md` ("Patching a vendored module"), `ai/META-DECISIONS-SITUATIONAL.md` ("Third-party dependencies and licensing") - vendor patch delivery, stamps, and Apache-2.0 licensing
  → Decision: patch `go.fd.io/govpp v0.13.0` in `internal/le/vendorpatch/patches/` under Apache-2.0 with `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0` and a named guard test
  → Constraint: no fork in `go.mod`; deliver via `./le setup install`; add unit tests under `vendor/go.fd.io/govpp/` run by `./le test unit pkg vendor-patches`
- [ ] `docs/architecture/config/transaction-protocol.md`, `docs/architecture/doctor-and-health-checks.md`, `ai/rules/config.md`, `ai/rules/cli.md`, `ai/rules/user-facing-errors.md` - verify warnings, `opererr` refusals, doctor codes, and YANG help/description contract
  → Decision: wrap `tx.Verify` via `OnConfigVerifyWithContext` to return `rpc.VerifyWarning` (`info` severity) for `nodes` without `per-node-counters`, plus a companion post-config `ze doctor` warning; refuse `vpp stats` settings when `vpp enabled` is false with `*opererr.Error`
  → Constraint: plural `leaf-list groups`, positive boolean `per-node-counters`, distinct `ze:help` (<=96 chars, <=25 words) and `description` on config nodes, `ze:help` only on enum values, every warning/log carries a registered doctor code
- [ ] `internal/test/README.md`, `docs/architecture/testing/runner-architecture.md`, `docs/functional-tests.md`, `test/README.md`, `docs/architecture/testing/ci-format.md`, `internal/le/README.md`, `docs/architecture/le-tooling.md`, `docs/architecture/testing/interop.md` - stub harness, `.ci` format, `le` boundaries, and real-VPP deployment testing
  → Decision: serve a real VPP v2 memfd statseg from `le test vpp stub --stats-socket` in the same OS process so `SO_PEERPIDFD` pinning succeeds, prove AC-1..AC-8 in `test/vpp/vpp-telemetry-groups.ci`, and prove real VPP v26.06 metrics in `internal/le/test/deployment/`
- [ ] `docs/guide/vpp.md`, `docs/guide/monitoring.md` - operator documentation for `vpp stats`, Prometheus metrics, and `show vpp`

**Key insights:**
- `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang` already owns `container show { container vpp { ze:backend "vpp"; container trace ... container runtime ... } }`. Adding `internal/component/vpp/yang/ze-vpp-status-cmd.yang` with `module ze-vpp-status-cmd`, `namespace "urn:ze:vpp:status:cmd"`, `prefix vppstatuscmd` attaches `ze:command "ze-vpp:show-vpp"` onto `container show { container vpp }` via YANG container merge with zero conflict, and registering `command.Alias{Name: "telemetry", Expansion: "get telemetry"}` clashes with neither child (`trace`, `runtime`).
- `sdk.ConfigTx.Verify` (`pkg/plugin/sdk/config_tx.go`) is exported, so `runVPPEngine` can register `tx.Register(p)` and then override verify with `p.OnConfigVerifyWithContext` calling `tx.Verify(sections)` and computing `[]rpc.VerifyWarning` — zero `pkg/` API change.
- `verifyVPPConfig` (`InProcessConfigVerifier`, offline `ze config validate`) and `parseVPPTransaction` (daemon boot/reload) both call `ParseConfigSections` then `VPPSettings.Validate()`. Checking explicit `stats` settings before `if !s.Enabled { return nil }` enforces AC-7 identically on every path.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/vpp/telemetry.go` - `statsProvider` declares only `GetInterfaceStats`, `GetNodeStats`, `GetSystemStats`; `newVPPMetrics` registers 13 metrics (`ze_vpp_interface_{rx_packets,tx_packets,rx_bytes,tx_bytes,drops,rx_errors,tx_errors}`, `ze_vpp_node_{clocks,vectors,calls}`, `ze_vpp_system_{vector_rate,input_rate}`, `ze_vpp_stats_up`); `statsPoller.poll` polls all 3 unconditionally and returns early with `statsUp.Set(0)` on the first error, starving all subsequent groups; no group selection, no error/buffer/memory/worker groups, no per-group up gauge, no live telemetry status snapshot
- [ ] `internal/component/vpp/config.go` - `StatsSettings` has only `SegmentSize`, `SocketPath`, `PollInterval` (1..3600, default 30); `VPPSettings.Validate()` immediately returns `nil` when `!s.Enabled`, so explicit `vpp stats` settings with `vpp enabled false` are silently accepted
- [ ] `internal/component/vpp/startupconf.go` - `GenerateStartupConf` emits `statseg { size ...; page-size ...; socket-name ... }` with no `per-node-counters` directive
- [ ] `internal/component/vpp/yang/ze-vpp-conf.yang` - `container stats` defines only `segment-size`, `socket-path`, `poll-interval`
- [ ] `internal/component/vpp/runtime_stats.go` - `runtimeStats` wraps `statsProvider` (`GetInterfaceStats`, `GetNodeStats`, `GetSystemStats`), reports per-subject `doctor-vpp-stats` warnings on read failure, and starts one `statsPoller` goroutine using `m.settings.Stats.PollInterval`; does not forward `GetErrorStats`, `GetBufferStats`, `GetMemoryStats` or support live poller hot-reload
- [ ] `internal/component/vpp/runtime_stats_doctor.go`, `internal/component/vpp/register_doctor_codes.go` - registers `vpp-runtime-stats` (`doctor-vpp-stats`) and VPP doctor codes; no `per-node-counters` post-config doctor check
- [ ] `internal/component/vpp/register.go`, `internal/component/vpp/startup_lifecycle.go`, `internal/component/vpp/startup_requirements.go` - `runVPPEngine` uses `sdk.ConfigTx` with `OnConfigVerify` (no warnings); `startsSameVPP` compares `runningBlock` and `candidateBlock` with `reflect.DeepEqual`, so changing `Stats.PollInterval` or `Stats.Groups` restarts VPP
- [ ] `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang` - defines `container show { container vpp { ze:backend "vpp"; container trace ... container runtime ... } }` under `module ze-vpp-cmd` with no command attached to `show vpp` itself
- [ ] `internal/component/cmd/show/yang/self_containment_test.go` - `TestShowSchemaHasNoMigratedOwnerCommands` bans `"ze-iface:show-vpp-"` and `TestShowSchemaNamesNoOwnerCommand` rejects any non-`ze-cmd:` prefix; does not yet list `"ze-vpp:"` in the explicit owner map
- [ ] `vendor/go.fd.io/govpp/adapter/statsclient/stat_segment_api.go` - `dirTypeMapping` maps types 1..6 and omits VPP v26.06 `STAT_DIR_TYPE_GAUGE` (9), so `getStatType` returns `adapter.Unknown`
- [ ] `vendor/go.fd.io/govpp/adapter/statsclient/statsclient.go` & `statseg_v2.go` - `StatsClient.updateStatOnIndex` returns `nil` without updating when `dirType == adapter.Symlink` because `entry.Type` holds the resolved target type, and `statSegmentV2.UpdateEntryData` lacks symlink resolution and item-index targeting
- [ ] `vendor/go.fd.io/govpp/core/stats.go` - `StatsConnection.GetSystemStats` reads `SystemStats_VectorRatePerWorker` assuming `[n_threads][1]` (`vals[w] = uint64(ss[w][0])`), dropping workers `1..n_threads-1` on VPP v26.06 where the vector shape is `[1][n_threads]`
- [ ] `internal/test/cli/cmd_vpp_stub.go` - serves binary API on `--socket` with `--inject` fault rules; has no `--stats-socket` VPP v2 statseg server
- [ ] `internal/le/test/deployment/vppevidence.go`, `vppifacescenarios.go` - runs real VPP v26.06 container proofs for FIB, IPsec, traffic, firewall, and interfaces; has no VPP telemetry stat-groups proof scenario

**Behavior to preserve:**
- All 13 existing `ze_vpp_*` metric names, types, and label names unchanged byte-for-byte
- `ze_vpp_stats_up` remains `1` while the stats connection answers at least one enabled group and `0` when disconnected or every enabled group fails
- Default `startup.conf` output stays byte-identical when `per-node-counters` is omitted or `false`
- `show vpp trace start|show|clear` and `show vpp runtime` remain unchanged and owned by `internal/plugins/iface/vpp`
- Existing `vpp` lifecycle, `SO_PEERPIDFD` peer-identity pinning, `startupRequirements.adopt`, and `doctor-vpp-stats` behavior remain intact

**Behavior to change:**
- Add `vpp stats groups` (default `[interfaces, nodes, system, errors, buffer-pools, memory]`, opt-in `workers`) and `vpp stats per-node-counters` (default `false`)
- Refuse explicit `vpp stats` telemetry settings when `vpp enabled` is `false` (AC-7)
- Warn at commit and in `ze doctor` when `nodes` is explicitly selected while `per-node-counters` is `false` (AC-3)
- Emit `per-node-counters on` in `statseg` when `per-node-counters` is `true` (AC-5)
- Hot-reload `stats.groups` and `stats.poll-interval` without restarting managed VPP
- Patch GoVPP v0.13.0 via `internal/le/vendorpatch/` for the 3 VPP v26.06 statseg bugs
- Poll each enabled group independently via a table-driven registry with per-group `ze_vpp_stats_group_up{group}` and error/buffer-pool/memory/worker metrics (AC-1, AC-2, AC-4, AC-6)
- Expose unified `show vpp` operational status with `| telemetry` pipe alias across all daemon command surfaces (AC-8)
- Add `--stats-socket` and per-group fault injection to `le test vpp stub`, a functional `.ci` suite, and a real-VPP v26.06 deployment proof

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| VPP stats poller | `internal/component/vpp/telemetry.go` (`statsPoller`, `newVPPMetrics`, `statsProvider`) | Polls 3 hardcoded groups into `metrics.Registry`, stopping on first error | Extends: widens `statsProvider` to 6 readers, replaces hardcoded sequence with a registered `statGroupDef` table, isolates per-group errors, adds new metrics and live snapshot |
| VPP config & validation | `internal/component/vpp/config.go` (`StatsSettings`, `parseStats`, `VPPSettings.Validate`) | Parses and validates `vpp stats` (`segment-size`, `socket-path`, `poll-interval`) | Extends: adds `Groups`, `GroupsExplicit`, `PerNodeCounters`, and `ExplicitStats` presence tracking; refuses explicit `stats` settings when `!s.Enabled` |
| VPP `startup.conf` emitter | `internal/component/vpp/startupconf.go` (`GenerateStartupConf`) | Writes `statseg` section (`size`, `page-size`, `socket-name`) | Extends: emits `per-node-counters on` when `s.Stats.PerNodeCounters` is `true`; omits line when `false` |
| Runtime stats owner & hot-reload | `internal/component/vpp/runtime_stats.go` (`runtimeStats`), `startup_requirements.go` (`startsSameVPP`), `startup_lifecycle.go` (`vppLifecycle.Install`) | Binds one stats client + poller to an API generation; adopts unchanged VPP configs without restart | Extends: adds `GetErrorStats`, `GetBufferStats`, `GetMemoryStats` under generation/pidfd lock; excludes `Stats.Groups` and `Stats.PollInterval` from `startsSameVPP` and hot-reloads the running poller in place |
| Config verify warnings | `pkg/plugin/sdk/config_tx.go` (`ConfigTx.Verify`), `pkg/plugin/sdk/config_verify_context.go` (`OnConfigVerifyWithContext`), `internal/component/vpp/register.go` (`runVPPEngine`) | `ConfigTx` registers `OnConfigVerify`; other plugins emit `[]rpc.VerifyWarning` via `OnConfigVerifyWithContext` | Extends: wraps `tx.Verify` in `runVPPEngine` via `OnConfigVerifyWithContext` to emit non-blocking `info` `VerifyWarning` when `nodes` is explicitly configured without `per-node-counters` |
| Doctor & report bus | `internal/component/vpp/runtime_stats_doctor.go` (`checkRuntimeStats`, `reportRuntimeStatsFailure`), `register_doctor_codes.go` | Reports runtime `doctor-vpp-stats` warnings per subject and registers VPP doctor codes | Extends: reuses `doctor-vpp-stats` per failing group subject (`errors`, `buffer-pools`, `memory`, `workers`, `interfaces`, `nodes`, `system`) and adds post-config check + code `doctor-vpp-stats-per-node-counters` |
| Metrics registry | `internal/core/metrics` (`Registry`, `GaugeVec`, `CounterVec`) | Push-model Prometheus registration shared with `internal/component/telemetry/exporter` | Extends: registers new VPP gauges/gauge-vecs in the single existing registry (no second exporter or port) |
| Vendored GoVPP stats client | `vendor/go.fd.io/govpp/adapter/statsclient/`, `vendor/go.fd.io/govpp/core/stats.go`, `internal/le/vendorpatch/` | Reads VPP statseg v2 via `StatsConnection`; vendor patches managed as Apache-2.0 diffs with review stamps | Extends: adds one Apache-2.0 patch stamped `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0` fixing the 3 VPP v26.06 statseg bugs plus named guard and vendored unit tests |
| YANG container merge & command registry | `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang`, `internal/component/plugin/server` (`RegisterRPCs`), `internal/component/command` (`RegisterAliases`, `RegisterShape`, `RegisterColumns`) | Container-merges owner `show` subtrees and dispatches one RPC across CLI, SSH, web, REST, gRPC, MCP | Extends: adds `internal/component/vpp/yang/ze-vpp-status-cmd.yang` attaching `ze-vpp:show-vpp` to `show vpp`, registers handler and `| telemetry` alias (`get telemetry`) |
| VPP binary API stub | `internal/test/cli/cmd_vpp_stub.go` | Serves GoVPP binary API on `--socket` for functional `.ci` tests | Extends: adds optional `--stats-socket` serving a real VPP v2 memfd statseg from the same OS process with `--inject` per-group fault control |
| Real VPP deployment harness | `internal/le/test/deployment/vppevidence.go`, `vppifacescenarios.go` | Runs Ze against real VPP v26.06 in Docker and verifies live behavior | Extends: adds a telemetry stat-groups proof scenario verifying real non-zero metrics and `show vpp | json` with `per-node-counters` off and on |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "`pkg/` is the public API." | agrees | No type, callback, or wire payload under `pkg/` changes; `runVPPEngine` wraps existing exported `sdk.ConfigTx.Verify` via existing `OnConfigVerifyWithContext` |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | All new VPP code and schemas stay inside `internal/component/vpp` behind `ze_vpp`; central `show` schema only adds a self-containment ban token |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A command is declared once and reaches every interface." | agrees | `show vpp` registers once via `ze-vpp-status-cmd.yang` and `pluginserver.RegisterRPCs`, reaching CLI, SSH, web, REST, gRPC, and MCP identically |
| `docs/architecture/command-ownership.md` | YANG Container Merge | primary design doc of `internal/component/cmd/show/yang` | "The YANG loader unions same-named top-level containers across all registered modules." | agrees | `ze-vpp-status-cmd.yang` merges `ze:command "ze-vpp:show-vpp"` onto `container show { container vpp }` with unique namespace `urn:ze:vpp:status:cmd` and prefix `vppstatuscmd` |
| `docs/architecture/command-ownership.md` | Self-Containment Invariant | primary design doc of `internal/component/cmd/show/yang` | "Add the banned token to the central guard test" | agrees | `internal/component/cmd/show/yang/self_containment_test.go` bans `"ze-vpp:"` and `internal/component/vpp/yang/` asserts presence of `"ze-vpp:show-vpp"` |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Consequences | primary design doc of `internal/component/telemetry` | "New Ze Prometheus metrics should follow the registry-backed push model unless this decision is explicitly reopened." | agrees | All new VPP metrics register on `metrics.Registry` and are updated by `statsPoller` |
| `docs/plugin-development/metrics.md` | Type-Specific Rules | metrics naming contract | "Ze therefore exports raw kernel and VPP error counters as `GaugeVec` with the `_total` suffix so resets do not panic and exported values match the dataplane counters directly." | agrees | `ze_vpp_error_count_total{node,reason}` uses `GaugeVec` with `_total` because VPP statseg error counters are raw cumulative dataplane counters that reset on VPP restart |
| `docs/contributing/patching-the-standard-library.md` | Patching a vendored module | vendorpatch workflow | "A change Ze needs in a third-party Go module is a diff against the upstream release, never a fork" | agrees | GoVPP v0.13.0 fixes live in `internal/le/vendorpatch/patches/` with `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`, Apache-2.0 header, named guard test, and vendored unit tests |
| `docs/architecture/config/transaction-protocol.md` | Verify origin, structured warnings, verify-only, and risk gate | config verify warning contract | "Plugins opt in via `sdk.Plugin.OnConfigVerifyWithContext` and `sdk.Plugin.OnConfigOperationVerifyWithContext` to inspect `origin` and return optional structured `warnings`" | agrees | `runVPPEngine` uses `OnConfigVerifyWithContext` to return an `"info"` `rpc.VerifyWarning` when `nodes` is explicitly configured without `per-node-counters` |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | doctor contract | "A `runtime` check only reads, and applies nothing." | agrees | `vpp-runtime-stats` stays read-only over report-bus warnings, and the new `vpp-stats-per-node-counters` check runs in `post-config` phase |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | primary design document of `internal/component/vpp` | "When Ze does not believe the host has enough resources for VPP to remain stable, it warns and still starts VPP." | agrees | Telemetry stat groups never refuse VPP startup over resource estimates; host capacity warnings remain untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/vendorpatch` and `internal/le/test/deployment` | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | Documentation edits land in repository `docs/` only; no release-versioned site publishing layout changes |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/vendorpatch` and `internal/le/test/deployment` | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Operator setup and metric instructions go in `docs/guide/vpp.md` and `docs/guide/monitoring.md`, not duplicated in feature cards |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/vendorpatch` and `internal/le/test/deployment` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Every new config example in `docs/guide/vpp.md` matches the updated `ze-vpp-conf.yang` schema |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/vendorpatch` and `internal/le/test/deployment` | "For Codex CLI, use the in-process adapter and verified reads." | agrees | Hook runtime and Codex adapter are not touched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/vendorpatch` and `internal/le/test/deployment` | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | `internal/le/vendorpatch` and `internal/le/test/deployment` link no Ze composition root; the deployment scenario builds and executes `ze` as a separate binary in Docker |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of `internal/le/vendorpatch` and `internal/le/test/deployment` | "`le` hands the building of an appliance image to `ze-host`." | agrees | Appliance image building is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze refuses to run VPP unmanaged." | agrees | Telemetry adds no unmanaged mode; it reads the stats segment of the managed or external VPP connection `VPPManager` already opens |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Telemetry does not change how managed or external VPP processes are started or restarted |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured" | agrees | Stats polling failures never kill or restart VPP, and hot-reloading `stats.groups` or `stats.poll-interval` keeps the live VPP running |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Telemetry reads stats only and does not alter VPP crash detection or route withdrawal |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "One timer: the alive test and the loss declaration use the same time" | agrees | Stats polling interval is independent of VPP alive-test and loss-declaration timers |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | Telemetry never kills or restarts a VPP process |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "(kill through the retained pidfd, exit proof) followed by a correct reconfiguration, exactly as at boot" | agrees | On a VPP restart, `connectRuntimeStatsGeneration` opens a new generation-pinned stats lease and restarts the poller with the active groups |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Blackholing during the restart is accepted." | agrees | Telemetry does not alter forwarding or route withdrawal during VPP restarts |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze reads the unit's effective settings each time it acts on VPP" | agrees | Telemetry does not inspect or alter systemd unit handling |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "A second, separate limit then bounds the reconnect-and-verify attempt" | agrees | Telemetry does not change reconnect-and-verify limits |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "adopts on the presence of data" | agrees | `startsSameVPP` adoption preserves the running VPP process and hot-reloads only the poller's group mask and interval |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Telemetry never triggers restarts or interacts with crash-loop bounds |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Telemetry does not touch recovery backoff |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "The VPP loss itself triggers no withdrawal" | agrees | Stats read errors emit `doctor-vpp-stats` warnings and clear failing group metrics without withdrawing routes or interfaces |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | `runtimeStats` keeps existing `SO_PEERPIDFD` pinning between API and stats sockets without touching systemd unit checks |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Packaging and VPP binary bundling are not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze starts only its own VPP, the one installed with Ze." | agrees | VPP binary discovery and launch are not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | GoVPP vendor patch and deployment proof specifically target VPP v26.06 statseg layout |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Every appliance image carries Ze's VPP, test images included" | agrees | Appliance images are not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "nFPM stays the tool that assembles the package" | agrees | Package assembly is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "VPP is post-release." | agrees | This spec lives under `plan/post-release/features/` and keeps all code behind `ze_vpp` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze starts VPP only in a way that it controls" | agrees | VPP process starting is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Who starts VPP and which VPP runs are two questions." | agrees | Telemetry does not change VPP binary selection or startup delegation |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files" | agrees | Binary embedding and hashing are not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Backend startup checks are not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "A DEB, an RPM and every other package carry the same single `ze` program" | agrees | Packaging is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | VPP provenance checks are not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | Restart backoff is not touched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `internal/component/vpp` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | Crash-recovery hold-down is not touched |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` page of `internal/component/vpp` | "In VPP v26.06, `stat_directory_type_t` defines `STAT_DIR_TYPE_GAUGE` as enum value `9`, sharing the scalar `uint64_t value` union slot with `STAT_DIR_TYPE_SCALAR_INDEX` (`1`). VPP registers `/buffer-pools/%v/{cached,used,available}`, `/sys/vector_rate`, and `/sys/num_worker_threads` (`n_vlib_mains - 1`) via `vlib_stats_add_gauge`." | agrees | Phase 2 GoVPP vendor patch maps `dirTypeMapping[9] = adapter.ScalarIndex` so `/buffer-pools/*`, `/sys/vector_rate`, and `/sys/num_worker_threads` decode as `adapter.ScalarStat`, and Phase 3 stub seeds buffer pools as type `9` |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` page of `internal/component/vpp` | "In VPP v26.06, every per-node error counter `/err/%v/%U` is registered as a statseg symlink (`STAT_DIR_TYPE_SYMLINK = 6`) via `vlib_stats_add_symlink(em->stats_err_entry_index, n->error_heap_index + i, ...)` pointing into the shared error counter vector." | agrees | Phase 2 GoVPP vendor patch resolves symlinks in `updateStatOnIndex` and `statSegmentV2.UpdateEntryData` so `/err/<node>/<reason>` updates across polls 2+, and Phase 3 stub seeds `/err/*` as symlinks |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` page of `internal/component/vpp` | "In VPP v26.06, `/sys/vector_rate_per_worker` is a `STAT_DIR_TYPE_COUNTER_VECTOR_SIMPLE` (`2`) validated at `vlib_stats_validate(d->entry_index, 0, n_threads - 1)` — a `[1][n_threads]` layout where `counters[0][i]` holds thread `i` (`0` = main thread, `1..n_threads-1` = worker threads)." | agrees | Phase 2 GoVPP vendor patch reads both `[1][n_threads]` and legacy `[n_threads][1]` layouts in `StatsConnection.GetSystemStats` so `workers` exports all worker threads `0..n_threads-1` |
| `docs/research/vpp-deployment-reference.md` | Facts | `// Design:` page of `internal/component/vpp` | "In VPP v26.06, `statseg_config` accepts `per-node-counters on` (`sm->node_counters_enabled = 1`) and `per-node-counters off` (`0`), defaulting to `0` (off). `stat_segment_collector_process` creates `/sys/node/names` and `/sys/node/{clocks,vectors,calls,suspends}` only when `sm->node_counters_enabled != 0`; when off, `/sys/node/` holds zero entries so `GetNodeStats` succeeds with an empty `Nodes` slice." | agrees | Phase 1 emits `per-node-counters on` only when `per-node-counters` is `true` (AC-5), warns when `nodes` is explicitly configured without it (AC-3), and reports `nodes` state `empty` with `ze_vpp_stats_up=1` when `GetNodeStats` returns 0 nodes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` startup features | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | PPPoE VPP lifecycle and process lease retirement are not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` startup features | "When Ze adopts the VPP, retained owners are read back by exact identity over the new connection of the same pidfd-proven process" | agrees | `runtimeStats` retains generation and `SO_PEERPIDFD` checks on every stat group read |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` startup features | "Adoption happens only inside the single VPP loss timer: a reconnect to the same pidfd-proven process" | agrees | Superseded by the 2026-11-23 two-forms row; PPPoE session ownership is not touched |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | anchored to `internal/component/vpp` startup features | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms." | agrees | PPPoE recovery and `InterfaceCountersForGeneration` generation pinning are preserved unchanged |
| `docs/features/interfaces.md` | Design decisions | `// Design:` page of `internal/le/vendorpatch/netlink_subscribe_linux_test.go` | "`ze init` claims every discovered device by default" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | `// Design:` page of `internal/le/vendorpatch/netlink_subscribe_linux_test.go` | "`ze init --confirm` takes only an explicit answer" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | `// Design:` page of `internal/le/vendorpatch/netlink_subscribe_linux_test.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | No interface mutation command is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | The command path is `show vpp`; telemetry narrowing is `\| telemetry` (expanding to `get telemetry`), not a `show vpp status` subcommand |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "A pipe operation works on the answer of the command before it." | agrees | `\| telemetry` is a standard `command.Alias` (`get telemetry`) acting on the `show vpp` payload with the generic pipe engine |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | BGP graceful restart is not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below under its key heading" | agrees | `show vpp` returns a structured record with scalar fields and nested `telemetry.groups` list; generic renderers format it automatically |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | Only read-only `show vpp` is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Shell interface commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Each operational subject owns one rich, logically nested data tree." | agrees | `show vpp` owns one nested status tree holding `enabled`, `external`, `connected`, `api-socket`, and `telemetry` (with `groups` rows) |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | No `status`, `summary`, `brief`, or `detail` subcommand is added under `show vpp` |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | `show vpp` returns structured `ResponseData`; generic pipe renderers handle terminal width while `\| json` stays invariant |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | `telemetry.groups` is a list of row objects carrying an explicit `name` field, never a map keyed by group name |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Uniform route payload shape and pipe lookup" | agrees | RIB route commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show vpp` declares no `\| limit` keys (its answer is one record with a small 7-row group table filtered via `\| where`) and therefore declares no default selector |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "When the one word typed after a command names a view that command registers" | agrees | Registering `\| telemetry` via `command.RegisterAliases` makes `show vpp telemetry` rewrite to `show vpp \| telemetry` automatically while keeping `\| telemetry` canonical in docs |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | `show vpp` takes no leftover words; unknown trailing words are refused by the dispatcher |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `show vpp` declares no `\| limit` keys |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | BGP commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No retired command spelling or alias shim is added |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show vpp` child commands are `trace` and `runtime`; `telemetry` clashes with neither |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "A configured object whose name is the word of a child command" | agrees | `show vpp` selects no configured object by default selector |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | BGP RIB commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | `show vpp \| telemetry \| where state == error` uses generic post-processing `\| where` after the view |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | BGP summary is not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos `State\|#Active/Received/Accepted/Damped` form" | agrees | BGP summary is not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | BGP history is not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`) with no abbreviations outside standard protocol acronyms" | agrees | All `show vpp` JSON keys (`enabled`, `external`, `connected`, `api-socket`, `telemetry`, `socket-path`, `poll-interval`, `per-node-counters`, `groups`, `name`, `state`, `last-poll`, `last-error`) are plain-English lowercase kebab-case |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "On `show bgp peer`, the default key is `name`." | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "matching one remote IPv4 or IPv6 address" | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "On `show bgp peer`, `name` selects a configured name only." | agrees | BGP peer commands are not touched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` | "A named commit holds announcements through its own action" | agrees | BGP commit announce is not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "The proposed alarm defaults apply together." | agrees | Fleet UI alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | Fleet UI alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "When a critical alarm becomes visible again after its cause clears, show its toast" | agrees | Fleet UI alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "Leave unstarted devices on their prior version" | agrees | Fleet staged rollouts are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "Add the device Alarms tab" | agrees | Fleet UI tabs are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "Do not build the fleet interface in ze by default" | agrees | Fleet UI build tags are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | VPP telemetry runs only for VPP and is refused at verify when `vpp enabled` is false (AC-7) |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | `VPPSettings.Validate()` runs identically on boot, commit, reload, and `ze config validate` |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Firewall verifier is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No new data-plane selector is added; `show vpp` stays under the existing `vpp` container |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets`" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP policy is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Every automatic filter-chain member Ze inserts" | agrees | Filter chains are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A failing VPP stats socket or stat group never stops Ze or VPP from starting; failures surface in `ze_vpp_stats_group_up`, `show vpp`, and `ze doctor` |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "that feature stays off, and `ze doctor` reports the mismatch with its fix" | agrees | Data-plane start-exclusion behavior is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | Boot-hold declarations are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Superseded by the 2026-12-14 row; plugin mandatory declarations are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Superseded by the 2026-12-14 row; plugin failure handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Keep existing plugin failure handling." | agrees | Existing VPP plugin startup and failure handling stay unchanged |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu`" | agrees | BGP reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported" | agrees | BGP peers are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peers are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | `vpp stats groups` follows the same leaf-list pattern so operators edit individual groups cleanly |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS and RIB paths are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authorization profiles are not touched; `show vpp` is a standard read-only command |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix lists are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | BGP sessions are not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Policy routing is not touched |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/component/vpp` and `internal/test/cli` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Config rescue startup is not touched; invalid `vpp stats` without `vpp enabled true` fails `VPPSettings.Validate()` cleanly |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` page of `internal/le/test/deployment` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The real-VPP telemetry scenario runs in `internal/le/test/deployment/` with `KernelCapabilitiesNone()`, matching existing VPP userspace proofs |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` page of `internal/le/test/deployment` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | ExaBGP 4.2 interop is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `// Design:` page of `internal/le/test/deployment` | "Repair the scoped VPN helper startup race in spec #4." | agrees | VPN interop helper is not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Configuration (`ze-vpp-conf.yang`):** `vpp { stats { groups [ ... ]; per-node-counters true|false; poll-interval <1..3600>; socket-path <path>; segment-size <size>; } }`, parsed in `internal/component/vpp/config.go` (`ParseSettings` -> `parseStats`).
- **Operational command (`ze-vpp-status-cmd.yang`):** `show vpp` (and pipe view `show vpp | telemetry`, one-word shorthand `show vpp telemetry`, structured `show vpp | json`) dispatched via `ze-vpp:show-vpp` across CLI, SSH, web, REST, gRPC, and MCP.
- **VPP stats segment:** Unix `SOCK_SEQPACKET` (`unixpacket`) socket at `vpp.stats.socket-path` delivering a shared-memory memfd via `SCM_RIGHTS` and validated by `SO_PEERPIDFD` against the live API process.
- **Metrics scrape:** Existing Prometheus HTTP endpoint (`telemetry { prometheus { ... } }`) reading `internal/core/metrics.Registry`.

### Transformation Path
1. **Parse & validate (`config.go`):** `parseStats` decodes `groups` via JSON string/array coercion (handling both single-value and array forms from YANG `leaf-list` lowering, validating each member against the registered group table, deduplicating in canonical order, and recording `GroupsExplicit: true` when present), decodes `per-node-counters` (handling string `"true"`/`"false"` and JSON booleans, recording `ExplicitStats: true` whenever `groups`, `per-node-counters`, or another explicit telemetry knob is written). `VPPSettings.Validate()` checks `ExplicitStats` before `if !s.Enabled { return nil }` and refuses `!s.Enabled && s.Stats.ExplicitStats` with an `*opererr.Error` naming `vpp` and fix `set vpp enabled true` (AC-7).
2. **Verify warnings & post-config doctor (`register.go`, `runtime_stats_doctor.go`):** On commit/reload, `runVPPEngine` wraps `tx.Verify` inside `p.OnConfigVerifyWithContext`. When `settings.Enabled && settings.Stats.GroupsExplicit && settings.Stats.HasGroup("nodes") && !settings.Stats.PerNodeCounters`, verify returns a non-blocking `rpc.VerifyWarning` (`Code: "doctor-vpp-stats-per-node-counters"`, `Severity: rpc.VerifyWarningSeverityInfo`, `Subject: "vpp/stats"`, fix `set vpp stats per-node-counters true`). A companion `post-config` doctor check (`vpp-stats-per-node-counters`) evaluates the same predicate on the saved tree so boot-time configs also report the warning in `ze doctor` / `show doctor`.
3. **Startup config & hot-reload (`startupconf.go`, `startup_requirements.go`, `startup_lifecycle.go`, `runtime_stats.go`):**
   - `GenerateStartupConf` emits `per-node-counters on` inside `statseg { ... }` only when `s.Stats.PerNodeCounters` is `true` (AC-5); when `false`, the line is omitted so default `startup.conf` stays byte-identical.
   - `startsSameVPP` zeroes `Stats.Groups`, `Stats.GroupsExplicit`, `Stats.ExplicitStats`, and `Stats.PollInterval` on its comparison copies (leaving `SegmentSize`, `SocketPath`, and `PerNodeCounters` compared!). When `startsSameVPP` returns `true`, `vppLifecycle.Install` adopts the candidate requirements without restarting managed VPP and pushes the new `(groups, poll-interval)` atomically to the active `runtimeStats` poller. Changing `segment-size`, `socket-path`, or `per-node-counters` still causes `startsSameVPP` to return `false` and triggers managed VPP restart.
4. **GoVPP v0.13.0 patched statseg read (`vendor/go.fd.io/govpp/`):**
   - `dirTypeMapping[9] = adapter.ScalarIndex` maps VPP v26.06 `STAT_DIR_TYPE_GAUGE` so `/buffer-pools/*/{cached,used,available}`, `/sys/vector_rate`, and `/sys/num_worker_threads` decode as `adapter.ScalarStat`.
   - `updateStatOnIndex` resolves symlinks on `UpdateDir` by accepting `entry.Symlink && dirType == adapter.Symlink` and forwarding to `statSegmentV2.UpdateEntryData`, which resolves `(i1, i2)` via `getSymlinkIndexes` and reads element `i2` from the target directory entry (recursively prevented from loops), keeping `/err/<node>/<reason>` live on poll 2+.
   - `core.StatsConnection.GetSystemStats` handles both legacy `[n_threads][1]` and VPP v26.06 `[1][n_threads]` shapes for `/sys/vector_rate_per_worker`, preserving all worker threads `0..n_threads-1`.
5. **Isolated registry-driven poll (`telemetry.go`):**
   - Each stat group is declared once in `statGroupRegistry` (`statGroupDef` entries for `interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, `workers`), each carrying its `name`, `defaultEnabled`, `poll(p *statsPoller) error`, and `clear(p *statsPoller)`.
   - On each poll tick (and immediately on hot-reload of `groups` or `poll-interval`), `statsPoller` iterates the registered table:
     - For disabled groups: invokes `clear` once to remove any previously emitted labeled series and deletes `ze_vpp_stats_group_up{group}` so disabled groups emit nothing.
     - For enabled groups: runs `poll` independently through `runtimeStats` (which holds `s.mu`, checks API generation and `SO_PEERPIDFD`, and raises/clears per-group `doctor-vpp-stats` warnings on the report bus).
     - On group success: sets `ze_vpp_stats_group_up{group}=1`, records `state="ok"`, `last-poll`, `last-error=""` in the poller's atomic/mutex-guarded status snapshot, and removes stale label tuples from prior polls (such as deleted interfaces, removed buffer pools, or vanished error counters).
     - On group failure: sets `ze_vpp_stats_group_up{group}=0`, runs `clear` so that group's labeled metrics stop emitting stale values (scalar `ze_vpp_system_*` stop updating), records `state="error"` and `last-error` in the status snapshot, logs a `Warn` tagged with `"code", codeDoctorVPPStats`, and **continues** polling all remaining enabled groups (AC-4).
     - After all enabled groups run: sets `ze_vpp_stats_up=1` if at least one enabled group succeeded (or if `len(enabled) == 0` and the stats connection is open), and `0` if every enabled group failed or the connection is down.
   - For `nodes` when `per-node-counters` is `false` and `GetNodeStats` succeeds with `len(Nodes) == 0`, the group reports `state="empty"` (with `ze_vpp_stats_group_up{group="nodes"}=1` and `ze_vpp_stats_up=1`) so `show vpp` honestly tells the operator why no node series appear without falsely marking the stats segment down.
6. **Operational status (`show vpp`, `show_status.go`):**
   - `handleShowVPP` (`ze-vpp:show-vpp`) reads current `VPPSettings`, connector readiness, active `runtimeStats` connection state, and the poller's per-group snapshot, returning a structured `ResponseData` object rendered by `ApplyPipes` across CLI, SSH, web, REST, gRPC, and MCP.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator / API -> Daemon config | YANG `ze-vpp-conf.yang` -> `ConfigProvider` -> `Verify` / `Apply` stream events | Yes |
| Ze VPP component -> VPP process | `startup.conf` written atomically (`statseg { per-node-counters on }`) | Yes |
| Ze VPP component -> VPP statseg | Unix `SOCK_SEQPACKET` + `SCM_RIGHTS` memfd + `SO_PEERPIDFD` via patched GoVPP `statsclient` | Yes |
| Ze VPP component -> Prometheus scrapers | Push-model `metrics.Registry` served by `internal/component/telemetry/exporter` | Yes |
| Daemon -> CLI / SSH / Web / REST / gRPC / MCP | `ze-vpp:show-vpp` RPC + `\| telemetry` pipe alias through unified command registry | Yes |

### Changed-Wire Census

**Search evidence:** searched `internal/`, `pkg/`, `vendor/go.fd.io/govpp/`, `docs/`, and `test/` for `ze_vpp_`, `GetInterfaceStats`, `GetNodeStats`, `GetSystemStats`, `GetErrorStats`, `GetBufferStats`, `GetMemoryStats`, `per-node-counters`, `ze-vpp-cmd`, `show vpp`, and `CmdVPPStub`. Positive controls: `ze_vpp_stats_up` found in `internal/component/vpp/telemetry.go` (`newVPPMetrics`) and `internal/component/vpp/telemetry_test.go`; `GenerateStartupConf` `statseg` emitter found in `internal/component/vpp/startupconf.go`; `show vpp trace` found in `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang`. No existing wire format, metric name, label name, or `pkg/` RPC schema changes incompatibly; all additions are additive or bug fixes restoring upstream VPP v26.06 wire compatibility.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| VPP `startup.conf` `statseg` block | writer | `internal/component/vpp/startupconf.go` `GenerateStartupConf` | Emits `size`, `page-size`, `socket-name` under `statseg` | Additive: emits `per-node-counters on` only when `PerNodeCounters` is `true`; default output stays byte-identical |
| VPP `startup.conf` `statseg` block | reader | Upstream VPP v26.06 `src/vlib/stats/init.c` `statseg_config` (outside repository) | Cited in `docs/research/vpp-deployment-reference.md` | Preserved: upstream `statseg_config` consumes `per-node-counters on` natively |
| VPP v2 statseg shared memory | writer | Upstream VPP v26.06 statseg (outside repository) and `internal/test/cli/cmd_vpp_stub_stats_linux.go` (new stub server) | VPP v26.06 emits `STAT_DIR_TYPE_GAUGE` (9), `STAT_DIR_TYPE_SYMLINK` (6) for `/err/*`, and `[1][n_threads]` for `/sys/vector_rate_per_worker` | Stub matches real VPP v26.06 layout; verified against real VPP v26.06 in Phase 4 |
| VPP v2 statseg shared memory | reader | `vendor/go.fd.io/govpp/adapter/statsclient/{stat_segment_api.go,statsclient.go,statseg_v2.go}` and `vendor/go.fd.io/govpp/core/stats.go` | Verified 3 defects in GoVPP v0.13.0 (`dirTypeMapping`, `updateStatOnIndex`, `statSegmentV2.UpdateEntryData`, `StatsConnection.GetSystemStats`) | Patched via `internal/le/vendorpatch/patches/` (Apache-2.0) to read VPP v26.06 accurately while preserving legacy `[n_threads][1]` compatibility |
| Prometheus `/metrics` (`ze_vpp_*`) | writer | `internal/component/vpp/telemetry.go` `newVPPMetrics`, `statsPoller` | Registers 13 existing `ze_vpp_*` series | Preserved byte-for-byte for all 13 existing metrics; adds 9 new metric families (`ze_vpp_stats_group_up`, `ze_vpp_error_count_total`, `ze_vpp_buffer_pool_*`, `ze_vpp_memory_heap_*`, `ze_vpp_worker_vector_rate`) |
| Prometheus `/metrics` (`ze_vpp_*`) | reader | External Prometheus scrapers & dashboards (outside repository), `test/vpp/vpp-telemetry-groups.ci`, `internal/le/test/deployment/` | Existing dashboards rely on unchanged 13 names/labels | Preserved: no rename or label change on any existing series |
| Operational RPC `ze-vpp:show-vpp` | writer | `internal/component/vpp/show_status.go` `handleShowVPP`, `internal/component/vpp/yang/ze-vpp-status-cmd.yang` | New command merged onto `container show { container vpp }` | New additive RPC; existing `ze-iface:show-vpp-trace-*` and `ze-iface:show-vpp-runtime` unchanged |
| Operational RPC `ze-vpp:show-vpp` | reader | Daemon CLI, SSH, Web, REST, gRPC, MCP clients (`internal/component/plugin/server`, `internal/component/command`) | Generic command registry + `ApplyPipes` + `\| telemetry` alias | Standard `ResponseData` payload with lowercase kebab-case keys and declared columns/shape |

### Integration Points

#### 1. Configuration Model (`internal/component/vpp/yang/ze-vpp-conf.yang` and `config.go`)

| YANG Path | Type / Constraints | Default | Go Field (`StatsSettings`) | Meaning |
|-----------|-------------------|---------|----------------------------|---------|
| `vpp stats groups` | `leaf-list`, inline `enumeration`: `interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, `workers` | Omitted -> `[interfaces, nodes, system, errors, buffer-pools, memory]` | `Groups []string`, `GroupsExplicit bool` | Stat groups polled into Prometheus; selecting any group replaces the default set; `workers` is opt-in |
| `vpp stats per-node-counters` | `leaf`, `type boolean` | `false` | `PerNodeCounters bool` | When `true`, writes `per-node-counters on` in `startup.conf` `statseg`; omitted when `false` |
| *(internal presence tracker)* | derived during `parseStats` | `false` | `ExplicitStats bool` | `true` when any explicit leaf under `vpp stats` is present in config JSON, enabling AC-7 refusal before `!s.Enabled` early return |

#### 2. Registry-Driven Group Table (`internal/component/vpp/telemetry.go`)

| Group Name | Default On | GoVPP Reader | Metrics Emitted | Metric Type | Labels | Clearing / Reset Rule |
|------------|------------|--------------|-----------------|-------------|--------|-----------------------|
| `interfaces` | Yes | `GetInterfaceStats` | `ze_vpp_interface_{rx_packets,tx_packets,rx_bytes,tx_bytes,drops,rx_errors,tx_errors}` | `CounterVec` (existing) | `interface` | Existing delta tracking; on disable/fail delete tracked `interface` tuples and drop `prevIface` |
| `nodes` | Yes | `GetNodeStats` | `ze_vpp_node_{clocks,vectors,calls}` | `GaugeVec` (existing) | `node` | On disable/fail delete tracked `node` tuples; empty `Nodes` with `per-node-counters=false` reports status `empty` (not error) |
| `system` | Yes | `GetSystemStats` | `ze_vpp_system_vector_rate`, `ze_vpp_system_input_rate` | `Gauge` (existing) | none | On fail stop updating; `ze_vpp_stats_group_up{group="system"}` set to `0` |
| `errors` | Yes | `GetErrorStats` | `ze_vpp_error_count_total` | `GaugeVec` (raw cumulative counter) | `node`, `reason` | Sum `Values` across all worker threads; parse `/err/<node>/<reason>` by stripping `/err/` and splitting on first `/`; delete stale `(node, reason)` tuples on disappearance, disable, or failure |
| `buffer-pools` | Yes | `GetBufferStats` | `ze_vpp_buffer_pool_cached`, `ze_vpp_buffer_pool_used`, `ze_vpp_buffer_pool_available` | `GaugeVec` | `pool` | Delete stale `pool` tuples on disappearance, disable, or failure |
| `memory` | Yes | `GetMemoryStats` | `ze_vpp_memory_heap_total_bytes`, `ze_vpp_memory_heap_used_bytes`, `ze_vpp_memory_heap_free_bytes` | `GaugeVec` | `heap` (`main`, `stat-segment`) | Sum/aggregate heap `Total`, `Used`, `Free` across `Main` and `Stat` maps (falling back to scalar `Total`/`Used` for stat-segment if `Stat` map is empty); delete tracked `heap` tuples on disable or failure |
| `workers` | No (opt-in) | `GetSystemStats` | `ze_vpp_worker_vector_rate` | `GaugeVec` | `worker` (`"0"`, `"1"`, ...) | Worker `"0"` is main thread, `"1"`.. are workers from `SystemStats.VectorRatePerWorker`; shares one `GetSystemStats` fetch per poll cycle when both `system` and `workers` are enabled; delete tracked `worker` tuples on disable or failure |
| *(all enabled groups)* | — | — | `ze_vpp_stats_group_up` | `GaugeVec` | `group` | `1` on last poll success, `0` on failure; series deleted when group is disabled |
| *(connection)* | — | — | `ze_vpp_stats_up` | `Gauge` (existing) | none | `1` when stats connection is up and at least one enabled group succeeded; `0` when disconnected or every enabled group failed |

#### 3. Operational Status Payload (`show vpp` / `ze-vpp:show-vpp`)

| JSON Path | Type | Description |
|-----------|------|-------------|
| `enabled` | bool | Whether `vpp enabled` is true in active configuration |
| `external` | bool | Whether `vpp external` is true |
| `connected` | bool | Whether GoVPP binary API connector is currently connected |
| `api-socket` | string | Configured GoVPP binary API socket path |
| `telemetry.connected` | bool | Whether a live generation-pinned stats segment lease is connected |
| `telemetry.socket-path` | string | Configured stats segment socket path |
| `telemetry.poll-interval` | uint16 | Active polling interval in seconds |
| `telemetry.per-node-counters` | bool | Whether `vpp stats per-node-counters` is enabled |
| `telemetry.groups` | array of objects | One row per registered group in canonical table order (never an identity-keyed map) |
| `telemetry.groups[].name` | string | Group name (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, `workers`) |
| `telemetry.groups[].enabled` | bool | Whether the group is selected in the active configuration |
| `telemetry.groups[].state` | string | `ok`, `error`, `disabled`, `pending`, `disconnected`, or `empty` (for `nodes` when `per-node-counters` is `false` and VPP returns 0 nodes) |
| `telemetry.groups[].last-poll` | string | RFC 3339 UTC timestamp of last poll attempt, empty if never polled |
| `telemetry.groups[].last-error` | string | Last poll error string when `state == "error"`, empty otherwise |

Registrations in `internal/component/vpp/register_show.go`:
- `pluginserver.RegisterRPCs` for `ze-vpp:show-vpp` (read-only)
- `command.RegisterShape([]string{"show vpp"}, command.ShapeRecord)`
- `command.RegisterColumns([]string{"show vpp"}, ...)` and `command.RegisterAliases([]string{"show vpp"}, command.Alias{Name: "telemetry", Description: "Show VPP stats-segment telemetry status and groups", Expansion: "get telemetry"})`
- `command.RegisterExamples([]string{"show vpp"}, ...)`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config flows through YANG -> `ConfigProvider` -> `VPPSettings.Validate()` -> `ConfigTx` / `OnConfigVerifyWithContext`; stats flow through generation-pinned `runtimeStats` -> `statsPoller` -> `metrics.Registry`; status flows through `ze-vpp:show-vpp` -> `ApplyPipes` |
| No unintended coupling (components stay isolated) | Yes | All VPP telemetry, YANG, doctor, and `show vpp` code lives in `internal/component/vpp` behind `ze_vpp`; `internal/component/cmd/show` gains zero VPP imports; `pkg/` stays unchanged |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends existing `statsPoller`, `runtimeStats`, `metrics.Registry`, `doctor-vpp-stats`, `le test vpp stub`, and `internal/le/test/deployment` rather than creating a second exporter, port, or stub binary |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `statsPoller` reuses `api.InterfaceStats`, `api.NodeStats`, `api.SystemStats`, `api.ErrorStats`, `api.BufferStats`, and `api.MemoryStats` structs across polls without re-allocating per tick; GoVPP reads VPP statseg directly via `mmap` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `ze-vpp-status-cmd.yang` container-merges onto `show vpp`, `ze-vpp:show-vpp` registers via `pluginserver.RegisterRPCs`, `\| telemetry` registers via `command.RegisterAliases`, doctor check/code register via `diagnostic.Register*`, and stat groups register in `statGroupRegistry` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/command/`, `internal/component/plugin/server/`, `internal/component/vpp/`, and `internal/component/cmd/show/` for `show-vpp`, `vpp-stats`, and stat-group names: command completion, help, MCP tools, pipe views, and `show vpp telemetry` shorthand all derive automatically from YANG + `command` registries; inside `internal/component/vpp`, valid group names, defaults, poll dispatch, and `show vpp` row ordering all derive from the single `statGroupRegistry` table; only `internal/component/cmd/show/yang/self_containment_test.go` adds the required owner-guard ban entry `"ze-vpp:"` per `docs/architecture/command-ownership.md` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Without `per-node-counters on`, VPP v26.06 leaves `/sys/node/` empty (returns 0 node entries without failing `GetNodeStats`), so `ze_vpp_stats_up` stays `1` while no node counters populate until `per-node-counters on` is set | `docs/research/vpp-deployment-reference.md` `## Facts` (pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` `statseg_config` and `stat_segment_collector_process`) and `vendor/go.fd.io/govpp/core/stats.go` `GetNodeStats` | If VPP v26.06 returns an error instead of empty nodes, per-group isolation (AC-4) still keeps `interfaces`/`system`/`errors`/`buffer-pools`/`memory` updating and `ze_vpp_stats_up == 1` | Live `./le test deployment vpp scenario telemetry-stat-groups` on `ze-vpp-deployment:latest` (`vpp v26.06-release`) at `cd01cfa3b5`: off reported `nodes` state `empty` with `ze_vpp_stats_up=1`; enabling `per-node-counters true` restarted VPP (pid 122 -> 353), emitted `per-node-counters on`, populated non-zero `ze_vpp_node_{calls,vectors,clocks}`, and reported `nodes` state `ok` | confirmed |
| A-2 | Vendored GoVPP v0.13.0 `StatsConnection` exposes `GetErrorStats`, `GetBufferStats`, `GetMemoryStats`, and `GetSystemStats`, and has 3 concrete v26.06 statseg defects (`STAT_DIR_TYPE_GAUGE` enum 9, symlink `UpdateDir`, `[1][n_threads]` `vector_rate_per_worker`) | `docs/research/vpp-deployment-reference.md` `## Facts` (pinned VPP v26.06 commit `c3200b88dc46bd380f00a49ca3392a102cc1980b` `stat_directory_type_t`, `vlib_register_errors`, `vector_rate_collector_fn`) and direct source read of `vendor/go.fd.io/govpp/adapter/statsclient/{stat_segment_api.go,statsclient.go,statseg_v2.go}` and `vendor/go.fd.io/govpp/core/stats.go` | If VPP v26.06 has a fourth statseg encoding difference, Phase 4 real-VPP test exposes it immediately | Verified in vendored GoVPP unit tests (`./le test unit pkg vendor-patches`, 3 packages ok) and live `./le test deployment vpp scenario telemetry-stat-groups` on VPP v26.06 (`cd01cfa3b5`): non-zero gauge buffer pools, Poll 2+ `/err/` `null-node`/`blackholed packets` 0 -> 10, and `ze_vpp_worker_vector_rate` for `worker="0"` and `worker="1"` | confirmed |
| A-3 | Container-merging `internal/component/vpp/yang/ze-vpp-status-cmd.yang` (`ze-vpp-status-cmd`) with `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang` (`ze-vpp-cmd`) attaches `ze-vpp:show-vpp` to `show vpp` without conflicting with `trace` or `runtime` children or `\| telemetry` alias | `docs/architecture/command-ownership.md` ("YANG Container Merge"), `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang`, and `internal/component/command/view_child.go` | If `ze:backend "vpp"` on `ze-vpp-cmd.yang`'s `container vpp` hides `show vpp` completion when `interface backend` is `kernel`, `show vpp` still remains invocable and documents that behavior | Proven by `./le doc yang-contract command-contract` (`ze-vpp:show-vpp \| show > vpp \| ze-vpp-status-cmd`), `./le doc yang-contract help-shape` PASS, `TestVPPStatusSchemaOwnsShowVPP` PASS, `TestShowVPPPayloadContract` PASS, and live SSH + REST `show vpp` / `show vpp \| telemetry` / `show vpp telemetry` in `test/vpp/vpp-telemetry-groups.ci` (80/80 stress-repro PASS, 24/24 `./le test vpp -a` PASS) | confirmed |
| A-4 | Serving `--stats-socket` (`unixpacket` + `SCM_RIGHTS` memfd) from the same `le test vpp stub` OS process satisfies `runtimeStats` `SO_PEERPIDFD` peer-identity pinning | `internal/component/vpp/process_peer_linux.go` compares the API socket's peer pidfd with the stats socket's peer pidfd | Would reject the stub stats connection with `errVppStatsPeerMismatch` | Proven on Linux by `TestVPPStubStatsegRoundTrip` PASS, `test/vpp/vpp-telemetry-groups.ci` 80/80 stress-repro PASS, and `./le test vpp -a` 24/24 PASS | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | High Prometheus cardinality from per-worker error counters or per-worker rates | Large `/metrics` scrape payload | Sum error counters across worker threads into `ze_vpp_error_count_total{node,reason}`; keep `workers` group opt-in (excluded from default set) |
| R-2 | Stale series lingering in Prometheus after a group fails (AC-4) or is disabled on hot-reload (AC-2) | Scraped `/metrics` still shows old group metrics after failure or reload | Track emitted label tuples per group in `statsPoller` and delete them via `Delete(labels...)` on failure, disable, or entity disappearance; delete `ze_vpp_stats_group_up{group}` when disabled |
| R-3 | GoVPP dependency bump silently drops or breaks the 3-bug vendor patch | `./le go patch-stamps check` or `TestPatchedVendorModulesMatchUpstream` fails | Stamp `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`, add named guard `TestGovppStatsV26PatchApplied` in `internal/le/vendorpatch/`, and commit unit tests under `vendor/go.fd.io/govpp/` |
| R-4 | Changing `vpp stats groups` or `poll-interval` triggers an unwanted managed VPP restart | `startsSameVPP` returns `false` on telemetry-only edit | Explicitly exclude `Stats.Groups`, `Stats.GroupsExplicit`, `Stats.ExplicitStats`, and `Stats.PollInterval` from `startsSameVPP` and pin with unit tests verifying restart ONLY on `SegmentSize`, `SocketPath`, or `PerNodeCounters` |
| R-5 | Malformed or unexpected `/err/...` counter names from VPP crash or produce empty labels | Panic or blank `node`/`reason` label in `updateErrorMetrics` | Strip `"/err/"` prefix, split on first `"/"` with `strings.Cut`, skip entries lacking both non-empty `node` and `reason` (or fallback cleanly with unit test coverage) |
| R-6 | Concurrent access to `statsPoller` during hot-reload or `show vpp` reads | Race detector failure under `-race` | Guard hot-reload config swap and status snapshot reads with mutex / atomic snapshot copy; never mutate a published snapshot slice |

## Blast Radius
| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Missing, stale, or mis-labeled VPP Prometheus metrics, or a wrong `show vpp` telemetry view; packet forwarding and BGP control plane are untouched (and `ze_vpp` is post-release) |
| How is it reverted? | Revert the feature commits and run `./le setup install` to drop the GoVPP vendor patch; no config migration or on-disk state format changes |
| Who else touches this path? | `internal/component/vpp` (shared with VPP lifecycle/LCP/DPDK), `internal/le/vendorpatch` (shared with existing `govpp-socket-bounded-close.patch` and `govpp-z-pinned-peer.patch`), `internal/test/cli/cmd_vpp_stub.go` |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `vpp { enabled true; stats { groups [ interfaces errors ]; } }` on stub statseg | → | `parseStats` -> `statsPoller.poll` -> `statGroupRegistry` -> `metrics.Registry` | `test/vpp/vpp-telemetry-groups.ci` (`TestVPPTelemetryGroupsFunctional`) |
| `vpp { enabled false; stats { groups [ errors ]; } }` via config verify / `ze config validate` | → | `VPPSettings.Validate()` AC-7 refusal | `TestValidateRefusesStatsWhenVPPDisabled` and `test/vpp/vpp-telemetry-groups.ci` |
| `show vpp` and `show vpp \| telemetry` / `show vpp telemetry` across daemon RPC | → | `ze-vpp-status-cmd.yang` -> `handleShowVPP` -> `ApplyPipes` | `TestShowVPPPayloadContract` and `test/vpp/vpp-telemetry-groups.ci` |
| Real VPP v26.06 statseg (with `per-node-counters` off and on) | → | Patched `go.fd.io/govpp` -> `runtimeStats` -> `statsPoller` -> `/metrics` & `show vpp` | `internal/le/test/deployment` (`VPPScenarioTelemetryStatGroups`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Default `vpp { enabled true; }` config (no `vpp stats groups` set) | All 6 default groups (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`) are polled and exported; all 13 existing `ze_vpp_*` metric names and labels are preserved unchanged; `workers` is NOT exported by default; `ze_vpp_stats_group_up{group}` is `1` for each healthy default group | None — every default group and existing series is directly asserted |
| AC-2 | Operator configures `vpp stats groups [ interfaces errors ]` (both at boot and via live reload) | Selecting any group replaces the default set: only `interfaces` and `errors` series (plus their `ze_vpp_stats_group_up`) are exported; unselected groups (`nodes`, `system`, `buffer-pools`, `memory`, `workers`) emit no series; live reload updates the running poller without restarting managed VPP | Scalar `ze_vpp_system_vector_rate` and `ze_vpp_system_input_rate` are unlabeled `Gauge` metrics registered at poller construction and cannot be unregistered from a single Prometheus registry without resetting all metrics, so when `system` is later disabled on hot-reload they stop updating while `ze_vpp_stats_group_up{group="system"}` is deleted; on cold start with `system` unselected, those gauges are never set above initial registration and `show vpp` marks `system` as `disabled` |
| AC-3 | `vpp enabled true` with `nodes` explicitly selected in `vpp stats groups` while `per-node-counters` is `false` | Commit succeeds with a non-blocking `info` `VerifyWarning` (`code=doctor-vpp-stats-per-node-counters`, fix `set vpp stats per-node-counters true`); `ze doctor` reports the same warning on the saved config; `interfaces`, `system`, and other enabled groups keep updating and `ze_vpp_stats_up` stays `1` | Bare `vpp { enabled true; }` without explicit `vpp stats groups` does not emit a commit warning on unrelated VPP commits (while `show vpp` still reports `nodes` state `empty` when `len(Nodes) == 0`) |
| AC-4 | One enabled group's stats read fails (e.g., `errors` or `buffer-pools` returns an error while other groups succeed) | `ze_vpp_stats_group_up{group}` for the failing group is `0`, its labeled metrics are cleared so stale values stop emitting, `doctor-vpp-stats` warns for that subject, every other enabled group keeps updating with `ze_vpp_stats_group_up{group}=1`, and `ze_vpp_stats_up` stays `1` (dropping to `0` only if the connection is down or every enabled group fails) | Unlabeled scalar `ze_vpp_system_*` gauges stop updating on `system` failure rather than unregistering, per AC-2 above |
| AC-5 | `vpp stats per-node-counters true` vs omitted/`false` | When `true`, `GenerateStartupConf` emits `per-node-counters on` inside `statseg { ... }` and toggling it triggers a managed VPP restart; when omitted or `false`, `per-node-counters` is omitted and default `startup.conf` output is byte-identical to before | None — exact emitted `statseg` block is verified in unit and real-VPP tests |
| AC-6 | VPP statseg exposes error counter `/err/<node>/<reason>` with value `N` summed across threads (and incrementing on subsequent polls) | `ze_vpp_error_count_total{node="<node>",reason="<reason>"}` equals `N` on poll 1 and updates to `N2` on poll 2+ (proving symlink `UpdateDir` works across polls and resets do not panic) | None — exact counter value equality across polls is asserted |
| AC-7 | `vpp enabled false` (or omitted) while any `vpp stats` telemetry leaf (`groups`, `per-node-counters`, `poll-interval`, `segment-size`, `socket-path`) is explicitly configured | Refused at verify (`ze config validate`, boot, commit, and reload) with an `*opererr.Error` naming the `vpp` block and fix `set vpp enabled true` | Unconfigured default `vpp { enabled false; }` with no explicit `stats` leaves remains accepted |
| AC-8 | Operator queries VPP telemetry status via `show vpp`, `show vpp \| telemetry`, `show vpp telemetry`, or `show vpp \| json` from any daemon surface (CLI, SSH, web, REST, gRPC, MCP) | Every surface dispatches `ze-vpp:show-vpp` through the unified command registry and returns identical structured data listing `connected`, `socket-path`, `poll-interval`, `per-node-counters`, and every group's `name`, `enabled`, `state`, `last-poll`, and `last-error` | None — payload contract and multi-surface equivalence are enforced by `commandtest.AssertCommandPayloadContract` and functional `.ci` checks |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Enables VPP with default config and scrapes Prometheus `/metrics` | `vpp { enabled true; }` -> `runtimeStats` -> patched GoVPP -> `statsPoller` (6 default groups) -> `metrics.Registry` -> HTTP `/metrics` | `test/vpp/vpp-telemetry-groups.ci`, `VPPScenarioTelemetryStatGroups` |
| 2 | Narrows telemetry to `interfaces`, `errors`, and `workers` and changes `poll-interval` on a live router | `set vpp stats groups [ interfaces errors workers ]` + `commit` -> `startsSameVPP` true -> poller hot-reloads without restarting VPP -> `/metrics` exports only selected groups including `ze_vpp_worker_vector_rate` | `TestVPPHotReloadStatsWithoutRestart`, `test/vpp/vpp-telemetry-groups.ci` |
| 3 | Selects `nodes` without `per-node-counters`, sees commit warning and `ze doctor` finding, then sets `per-node-counters true` | `OnConfigVerifyWithContext` -> `VerifyWarning` + `vpp-stats-per-node-counters` doctor check -> `set vpp stats per-node-counters true` -> `GenerateStartupConf` emits `per-node-counters on` -> managed VPP restarts -> `ze_vpp_node_*` populates on real VPP v26.06 | `TestVerifyWarnsNodesWithoutPerNodeCounters`, `TestDoctorPerNodeCountersWarning`, `VPPScenarioTelemetryStatGroups` |
| 4 | Encounters a single failing stat group while VPP keeps forwarding | Fault injected on one group -> `statsPoller` isolates error -> failing `ze_vpp_stats_group_up{group}=0` + series cleared + `doctor-vpp-stats` warning -> other groups continue updating + `ze_vpp_stats_up=1` | `TestPollGroupFailureIsolated`, `test/vpp/vpp-telemetry-groups.ci` |
| 5 | Inspects VPP telemetry health from CLI, JSON, or API | `show vpp`, `show vpp \| telemetry`, `show vpp telemetry`, `show vpp \| json` -> `ze-vpp:show-vpp` -> `ApplyPipes` -> identical structured JSON/table across surfaces | `TestShowVPPPayloadContract`, `test/vpp/vpp-telemetry-groups.ci` |
| 6 | Accidentally sets `vpp stats groups` without enabling VPP | `vpp { enabled false; stats { groups [ errors ]; } }` -> `VPPSettings.Validate()` -> `*opererr.Error` with fix `set vpp enabled true` | `TestValidateRefusesStatsWhenVPPDisabled`, `test/vpp/vpp-telemetry-groups.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestParseStatsGroupsAndPerNodeCounters` (`internal/component/vpp/config_test.go`) | Default 6 groups when omitted, explicit group override replaces defaults, JSON string/array coercion, unknown group refusal, `per-node-counters` boolean parsing | |
| `TestValidateRefusesStatsWhenVPPDisabled` (`internal/component/vpp/config_test.go`) | AC-7: explicit `groups`, `per-node-counters`, `poll-interval`, `segment-size`, or `socket-path` with `vpp enabled false` returns `*opererr.Error` with fix `set vpp enabled true`; bare `vpp enabled false` passes | |
| `TestStartupConfPerNodeCounters` (`internal/component/vpp/startupconf_test.go`) | AC-5: `per-node-counters true` emits `per-node-counters on` in `statseg`; `false`/omitted is byte-identical to existing output | |
| `TestStartsSameVPPHotReloadStats` (`internal/component/vpp/startup_requirements_test.go`) | Changing `Stats.Groups` or `Stats.PollInterval` keeps `startsSameVPP == true`; changing `SegmentSize`, `SocketPath`, or `PerNodeCounters` returns `false` | |
| `TestVPPHotReloadStatsWithoutRestart` (`internal/component/vpp/runtime_stats_test.go`) | Live `Install` adopts new groups and interval without restarting the VPP worker, clearing disabled group series immediately | |
| `TestVerifyWarnsNodesWithoutPerNodeCounters` (`internal/component/vpp/register_test.go`) | AC-3: `OnConfigVerifyWithContext` returns `info` `VerifyWarning` with fix `set vpp stats per-node-counters true` when `nodes` is explicitly configured and `per-node-counters` is `false`; silent when `per-node-counters` is `true` or `groups` is omitted | |
| `TestDoctorPerNodeCountersWarning` (`internal/component/vpp/runtime_stats_doctor_test.go`) | AC-3: post-config doctor check `vpp-stats-per-node-counters` reports `doctor-vpp-stats-per-node-counters` with fix on saved config | |
| `TestPollDefaultGroupsAndExistingNamesPreserved` (`internal/component/vpp/telemetry_test.go`) | AC-1: default 6 groups exported, all 13 legacy `ze_vpp_*` metric names/labels unchanged, `workers` absent by default | |
| `TestPollSelectedGroupsReplaceDefaults` (`internal/component/vpp/telemetry_test.go`) | AC-2: selecting subset exports only those groups; enabling `workers` exports `ze_vpp_worker_vector_rate{worker}` | |
| `TestPollGroupFailureIsolated` (`internal/component/vpp/telemetry_test.go`) | AC-4: failing one group sets its `ze_vpp_stats_group_up{group}=0`, clears its labeled series, leaves all other groups updating and `ze_vpp_stats_up=1`; failing all enabled groups sets `ze_vpp_stats_up=0` | |
| `TestErrorGroupMetricsAndReset` (`internal/component/vpp/telemetry_test.go`) | AC-6: `/err/<node>/<reason>` parsed into `{node,reason}`, summed across threads, equals statseg value, handles counter decrease/reset without panic, removes vanished error series | |
| `TestBufferPoolAndMemoryGroupMetrics` (`internal/component/vpp/telemetry_test.go`) | `ze_vpp_buffer_pool_{cached,used,available}{pool}` and `ze_vpp_memory_heap_{total,used,free}_bytes{heap}` (`main`, `stat-segment`) exact values and stale series cleanup | |
| `TestShowVPPPayloadContract` (`internal/component/vpp/show_status_test.go`) | AC-8: `handleShowVPP` passes `commandtest.AssertCommandPayloadContract`, verifies `telemetry.groups` array shape, `\| telemetry` alias expansion, and disabled/connected/error/empty states | |
| `TestVPPStatusSchemaOwnsShowVPP` (`internal/component/vpp/yang/self_containment_test.go`) | Owner half of command self-containment invariant asserting `ze-vpp:show-vpp` in `internal/component/vpp/yang` | |
| `TestShowSchemaHasNoMigratedOwnerCommands` (`internal/component/cmd/show/yang/self_containment_test.go`) | Central half banning `"ze-vpp:"` from central `show` YANG | |
| `TestGovppStatsV26PatchApplied` (`internal/le/vendorpatch/govpp_stats_v26_patch_test.go`) | Named vendor-patch guard verifying the GoVPP v0.13.0 stats patch is present and applied | |
| `TestStatSegmentGaugeMapping`, `TestStatSegmentV2UpdateDirSymlink`, `TestGetSystemStatsVectorRatePerWorkerShape` (`vendor/go.fd.io/govpp/...`) | Unit tests run by `./le test unit pkg vendor-patches` proving all 3 GoVPP v26.06 statseg fixes | |
| `TestVPPStubStatsegRoundTrip` (`internal/test/cli/cmd_vpp_stub_stats_linux_test.go`) | Proves `le test vpp stub --stats-socket` serves a valid VPP v2 memfd statseg readable by patched GoVPP across all 7 groups and `--inject` failure | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `vpp.stats.poll-interval` (existing) | 1..3600 | `1`, `3600` | `0` | `3601` |
| `vpp.stats.groups` (enum) | 7 registered enum values | all 7 values / single value | empty / unknown token | duplicate entries (deduplicated) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-telemetry-groups` | `test/vpp/vpp-telemetry-groups.ci` (`option=needs-linux`) | Drives real Ze daemon + `le test vpp stub --stats-socket` + Prometheus `/metrics` + `show vpp` / `show vpp \| telemetry` / `show vpp telemetry` / `show vpp \| json` proving AC-1..AC-8 end to end (including hot-reload, commit warning, injected single-group failure, and AC-7 refusal) | |

### Deployment Tests (real VPP v26.06)
| Scenario | Location | What It Proves | Status |
|----------|----------|----------------|--------|
| `VPPScenarioTelemetryStatGroups` | `internal/le/test/deployment/vppevidencetelemetry.go` (wired in `vppevidence.go`) | Against real VPP v26.06 in Docker: (1) default config with `per-node-counters` off populates real non-zero `interfaces`, `errors`, `buffer-pools`, `memory`, `system`, and (when opted in) `workers` metrics via Ze's patched GoVPP and reports accurate `show vpp \| json`; (2) Poll 2+ advances `/err/*` counters after traffic (proving symlink `UpdateDir` fix); (3) enabling `per-node-counters true` populates real non-zero `ze_vpp_node_{clocks,vectors,calls}` on VPP v26.06 | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | VPP is Ze's local dataplane, not a network protocol peer; live third-party proof against real VPP v26.06 runs in `internal/le/test/deployment/` above | N-A |

## Subsystems changed
- `internal/component/vpp` - YANG schema (`ze-vpp-conf.yang` stats groups and `per-node-counters`, `ze-vpp-status-cmd.yang` `show vpp`), config parsing and validation, `startup.conf` emission, hot-reload adoption, isolated registry-driven stats poller and new Prometheus metrics, doctor checks and codes, `show vpp` handler and `| telemetry` pipe alias
- `internal/le/vendorpatch` - GoVPP v0.13.0 vendor patch (Apache-2.0) and named guard test for VPP v26.06 `STAT_DIR_TYPE_GAUGE`, symlink `UpdateDir` resolution, and `[1][n_threads]` `vector_rate_per_worker`
- `internal/component/cmd/show/yang` - self-containment guard banning `"ze-vpp:"` in central `show` YANG
- `internal/test/cli` - `--stats-socket` VPP v2 statseg server and per-group fault injection in `le test vpp stub`
- `internal/le/test/deployment` - real VPP v26.06 telemetry stat-groups proof scenario

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/vpp/yang/ze-vpp-conf.yang` (`groups` leaf-list, `per-node-counters` boolean) and `internal/component/vpp/yang/ze-vpp-status-cmd.yang` (`show vpp` -> `ze-vpp:show-vpp`) |
| YANG validation constraints | Yes | Inline `enumeration` for the 7 stat group names in `ze-vpp-conf.yang`; positive `boolean` for `per-node-counters`; existing `range "1..3600"` for `poll-interval` |
| YANG custom validators | No | Native YANG `enumeration` + `VPPSettings.Validate()` (AC-7) + `OnConfigVerifyWithContext` warning (AC-3) cover all validation without needing a central `ze:validate` entry |
| CLI commands/flags | Yes | Online `show vpp` RPC (`ze-vpp:show-vpp`) with `\| telemetry` alias; test-only `--stats-socket` flag on `le test vpp stub` |
| CLI grammar (keyword before value) | Yes | `show vpp` is a bare read-only display subject with no item selector before the pipe (`R10`); `\| telemetry` is a pipe view alias; verified by `./le cli grammar` |
| Editor autocomplete | Yes | Automatic from YANG `enumeration` for `vpp stats groups` and from `command.RegisterAliases` for `show vpp \| telemetry` |
| Functional test for new RPC/API | Yes | `test/vpp/vpp-telemetry-groups.ci` exercises `show vpp`, `show vpp \| telemetry`, `show vpp telemetry`, and `show vpp \| json` plus `/metrics` |
| Pipe completeness | Yes | `handleShowVPP` returns structured `ResponseData` routed through `ApplyPipes` (`\| json`, `\| yaml`, `\| table`, `\| telemetry`, `\| where`) with declared shape and columns |
| Env var registration | No | Both new settings are YANG config leaves under `vpp stats`, not `environment/` leaves |
| Doctor check for runtime dependencies | Yes | Existing `vpp-runtime-stats` (`doctor-vpp-stats`, runtime phase) reports per-group failures; new `vpp-stats-per-node-counters` (`doctor-vpp-stats-per-node-counters`, post-config phase) reports `nodes` selected without `per-node-counters` |
| Doctor code per problem class | Yes | (1) Group/socket read failure: `doctor-vpp-stats` (runtime phase, existing check `vpp-runtime-stats`, fix `show warnings`); (2) Explicit `nodes` group with `per-node-counters false`: `doctor-vpp-stats-per-node-counters` (post-config phase, new check `vpp-stats-per-node-counters`, fix `set vpp stats per-node-counters true`, registered in `internal/component/vpp/register_doctor_codes.go`) |
| Prometheus counters/metrics | Yes | Existing 13 `ze_vpp_*` preserved; new: `ze_vpp_stats_group_up{group}`, `ze_vpp_error_count_total{node,reason}`, `ze_vpp_buffer_pool_cached{pool}`, `ze_vpp_buffer_pool_used{pool}`, `ze_vpp_buffer_pool_available{pool}`, `ze_vpp_memory_heap_total_bytes{heap}`, `ze_vpp_memory_heap_used_bytes{heap}`, `ze_vpp_memory_heap_free_bytes{heap}`, `ze_vpp_worker_vector_rate{worker}` |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not a BGP address family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | VPP telemetry has no standalone `features/<id>.md` declaration (VPP is post-release and not listed as a first-release supported feature) |
| 2 | Config syntax changed? | Yes | `docs/guide/vpp.md` (`vpp.stats.groups`, `vpp.stats.per-node-counters` leaf table and examples) |
| 3 | CLI command added/changed? | Yes | `docs/guide/vpp.md`, `docs/guide/command-catalogue.md` (regenerated via `./le doc yang-contract update`) |
| 4 | API/RPC added/changed? | No | `show vpp` uses existing generic `ze-vpp:` RPC registration; `docs/architecture/api/commands.md` describes generic rules already met |
| 5 | Plugin added/changed? | No | No new plugin registration name; `vpp` component already exists |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md`, `docs/guide/monitoring.md` |
| 7 | Wire format changed? | No | GoVPP vendor patch restores VPP v26.06 statseg compatibility; no Ze wire protocol format changes |
| 8 | Plugin SDK/protocol changed? | No | `pkg/plugin/sdk` and `pkg/plugin/rpc` are unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Not an RFC protocol feature |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` (document `--stats-socket` on `le test vpp stub` and `vpp-telemetry-groups.ci`), `docs/contributing/patching-the-standard-library.md` (mention named GoVPP stats patch guard if listed beside existing named guards) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | VPP is post-release and not presented as first-release supported in comparisons |
| 12 | Internal architecture changed? | Yes | `docs/research/vpp-deployment-reference.md` (`statseg` `per-node-counters`, hot-reload of stats poller, and per-group runtime stats behavior) |
| 13 | Route metadata keys added/changed? | No | No route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (add `ze_vpp_*` inventory rows with source anchors), `docs/guide/monitoring.md`, `docs/guide/vpp.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/command-catalogue.md` (via `./le doc yang-contract update`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived by `./le spec citation anchors spec plan/post-release/features/spec-vpp-telemetry-stat-groups.md`: declared/anchored pages affected by our edits are `docs/research/vpp-deployment-reference.md`, `docs/guide/vpp.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/command-ownership.md`, `docs/contributing/patching-the-standard-library.md`, `docs/functional-tests.md`, and `docs/architecture/testing/interop.md`. Unrelated anchored pages (`bng-5-pppoe.md`, `fw-6-firewall-vpp.md`, `fw-7-traffic-vpp.md`, `fib-depth-4-srv6.md`, `gokrazy-build-pins.md`, `kernel-profiles.md`, `fleet-interface.md`, `api/ipc_protocol.md`, etc.) are unaffected because their cited symbols (`link_hold.go`, `startup_feature.go`, `runc`/`gokrazy` patches, web/replay stubs) are not changed |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vpp.md` ("Observing what VPP is doing" and `vpp.stats` leaf table) updated in Phase 4 |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: grep -rli "ze_vpp\|vpp.*stats\|vpp.*telemetry" features/` returned 0 matches; VPP is post-release and has no first-release telemetry feature card | - | - |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md`, `docs/guide/monitoring.md`, `docs/guide/command-catalogue.md`, `docs/plugin-development/metrics.md` | `docs/guide/vpp.md` lists only 3 stats groups, omits `groups` and `per-node-counters` leaves, and omits `show vpp` / `show vpp \| telemetry`; `docs/guide/monitoring.md` and `docs/plugin-development/metrics.md` lack the VPP stat-group Prometheus catalog; `docs/guide/command-catalogue.md` needs `show vpp` via `./le doc yang-contract update` | 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/labs/index.html`, `website/labs/vpp-dataplane/index.html` (source-linked to `internal/le/test/deployment/actions.go`, `internal/le/test/deployment/vppevidence.go`, and `internal/component/vpp/runtime_stats.go`) | Both pages read in full at closure and confirmed still accurate; named under `checked:` in `website/changes/fragments/vpp-telemetry-stat-groups.md` | closure |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: VPP is post-release and not listed as supported in first-release comparisons` | - | - |
| Wiki (`grep -il "vpp" ../wiki/*.md`) | Wiki pages following `docs/guide/vpp.md` and `docs/guide/monitoring.md` (note: sandbox blocked direct `../wiki` read; verified by `docs/guide/` follow links during wiki sync) | As above | wiki sync |

## Design presentation

### What changes

An operator running Ze with VPP can choose which VPP stats-segment groups Ze
exports to Prometheus (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`,
`memory`, and opt-in `workers`), turn on `per-node-counters` in VPP's
`startup.conf`, hot-reload group selection and polling interval without
restarting VPP, isolate a failing stat group without losing the rest, and
inspect live VPP telemetry health uniformly across CLI, SSH, web, REST, gRPC,
and MCP through `show vpp` and `show vpp | telemetry`. Three GoVPP v0.13.0 bugs
against VPP v26.06 are fixed via an Apache-2.0 vendor patch so buffer pools,
updating error counters, and multi-worker rates work accurately on real VPP
v26.06.

Operator configuration example:

```
vpp {
    enabled true;
    stats {
        groups [ interfaces errors buffer-pools memory system workers ];
        per-node-counters false;
        poll-interval 15;
    }
}
```

How the pieces integrate:

```
vpp stats config (YANG)
  │
  ├─► VPPSettings.Validate() ──► refuses explicit stats when vpp enabled false (AC-7)
  ├─► OnConfigVerifyWithContext + post-config doctor ──► warns if nodes set without per-node-counters (AC-3)
  ├─► GenerateStartupConf ──► emits statseg { per-node-counters on } when true (AC-5)
  └─► vppLifecycle.Install
        ├─► segment-size / socket-path / per-node-counters changed ──► restarts managed VPP
        └─► only groups / poll-interval changed ──► hot-reloads running statsPoller (no VPP restart)
                                                      │
VPP v26.06 statseg (memfd, SO_PEERPIDFD pinned)       ▼
  └─► patched GoVPP v0.13.0 ──► runtimeStats ──► statGroupRegistry (per-group isolated poll)
                                                      ├──► metrics.Registry (/metrics: ze_vpp_*)
                                                      ├──► report bus (doctor-vpp-stats per group)
                                                      └──► live status snapshot ──► show vpp / show vpp | telemetry
```

### Before and after

1. **Default VPP Prometheus metrics.**
   - Before: `vpp { enabled true; }` exports only 13 `ze_vpp_{interface,node,system,stats_up}` metrics; error counters, buffer pools, and memory heaps are missing.
   - After: `vpp { enabled true; }` preserves all 13 existing metrics unchanged and also exports `ze_vpp_error_count_total{node,reason}`, `ze_vpp_buffer_pool_{cached,used,available}{pool}`, `ze_vpp_memory_heap_{total,used,free}_bytes{heap}`, and `ze_vpp_stats_group_up{group}` for the 6 default groups (`workers` stays opt-in).

2. **Selecting groups and tuning poll interval on a running router.**
   - Before: no `groups` leaf exists, and changing `vpp stats poll-interval` restarts managed VPP, dropping forwarding.
   - After: `set vpp stats groups [ interfaces errors workers ]` and `set vpp stats poll-interval 10` hot-reload the running poller with zero VPP restart, immediately exporting only those 3 groups (including `ze_vpp_worker_vector_rate{worker}`) and clearing disabled group series.

3. **Selecting `nodes` without `per-node-counters`.**
   - Before: no `per-node-counters` leaf exists; operators get empty node counters with no explanation.
   - After: `set vpp stats groups [ interfaces nodes ]` with `per-node-counters` false commits with a non-blocking `info` warning (`doctor-vpp-stats-per-node-counters`) and a matching `ze doctor` finding telling the operator: `set vpp stats per-node-counters true`. Meanwhile `interfaces` keeps updating and `ze_vpp_stats_up` stays `1`. Setting `per-node-counters true` emits `per-node-counters on` in `startup.conf` `statseg`.

4. **One stat group fails while others work.**
   - Before: the first failing group returns early from `statsPoller.poll`, sets `ze_vpp_stats_up` to `0`, and stops updating every other group.
   - After: only the failing group's `ze_vpp_stats_group_up{group}` drops to `0`, its stale labeled series are cleared, `doctor-vpp-stats` warns for that group, all other enabled groups keep updating, and `ze_vpp_stats_up` stays `1`.

5. **Configuring VPP telemetry without enabling VPP.**
   - Before: `vpp { enabled false; stats { poll-interval 10; } }` is silently accepted because `VPPSettings.Validate()` returns early when `!s.Enabled`.
   - After: refused at `ze config validate`, boot, commit, and reload with an operator error naming `vpp` and fix `set vpp enabled true`.

6. **Checking VPP telemetry state across CLI / SSH / Web / REST / gRPC / MCP.**
   - Before: no `show vpp` overview command exists; only `show vpp runtime` and `show vpp trace ...`.
   - After: `show vpp` prints VPP lifecycle and telemetry status; `show vpp | telemetry` (and shorthand `show vpp telemetry`) narrows to the telemetry subtree (`connected`, `socket-path`, `poll-interval`, `per-node-counters`, and per-group `name`, `enabled`, `state`, `last-poll`, `last-error`), and `show vpp | json` emits identical JSON on every daemon surface.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Separate VPP Prometheus exporter binary/port (VyOS approach) | Duplicates HTTP listener, TLS, basic auth, and source-access-list configuration; Ze already has one `metrics.Registry` and exporter (`docs/architecture/decisions/001-pull-model-metrics.md`) |
| Separate `show vpp status` or `show vpp telemetry` subcommands | Forbidden by `docs/architecture/api/commands.md` 2026-12-07 & 2026-12-09 rulings: one rich nested operational subject `show vpp` with pipe alias `\| telemetry` (`get telemetry`) |
| Work around GoVPP v0.13.0 bugs by reading raw VPP statseg directly in `internal/component/vpp` | Rebuilds `mmap` and statseg directory walking already owned by vendored `go.fd.io/govpp` and leaves `GetBufferStats`/`GetErrorStats`/`GetSystemStats` broken for every other caller; an Apache-2.0 vendor patch fixes the producer cleanly |
| Adding `VerifyWarnings` method to `pkg/plugin/sdk.ConfigTx` | Unnecessarily changes public `pkg/` API when `tx.Verify` is already exported and `runVPPEngine` can wrap it directly in `OnConfigVerifyWithContext` |
| Exporting per-worker error counters by default (`{node,reason,worker}`) | Multiplies error-counter cardinality by worker count (~thousands of series); summing across threads into `{node,reason}` and keeping `workers` opt-in prevents scrape bloat |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase 1: Wiring — YANG schema, config validation, hot-reload seam, verify warning, and doctor check** (~50 calls)
   - Update `internal/component/vpp/yang/ze-vpp-conf.yang` with `leaf-list groups` (7-value inline enum) and `leaf per-node-counters` (`default false`), update `container vpp`'s `description` to note that explicit `vpp stats` leaves are refused while `enabled` is `false` (AC-7), add `internal/component/vpp/yang/ze-vpp-status-cmd.yang` (`ze-vpp:show-vpp`), and regenerate YANG glue (`./le repo update`).
   - Implement `StatsSettings` parsing, `ExplicitStats` AC-7 refusal in `VPPSettings.Validate()`, `GenerateStartupConf` `per-node-counters on` emission (AC-5), `startsSameVPP` exclusion of `Groups` and `PollInterval`, `OnConfigVerifyWithContext` `VerifyWarning` (AC-3), and `vpp-stats-per-node-counters` post-config doctor check + code `doctor-vpp-stats-per-node-counters`.
   - Stub `handleShowVPP` and `statGroupRegistry` wiring; add owner presence test in `internal/component/vpp/yang/` and central ban `"ze-vpp:"` in `internal/component/cmd/show/yang/self_containment_test.go`.
   - Tests: `TestParseStatsGroupsAndPerNodeCounters`, `TestValidateRefusesStatsWhenVPPDisabled`, `TestStartupConfPerNodeCounters`, `TestStartsSameVPPHotReloadStats`, `TestVerifyWarnsNodesWithoutPerNodeCounters`, `TestDoctorPerNodeCountersWarning`, `TestVPPStatusSchemaOwnsShowVPP`, `TestShowSchemaHasNoMigratedOwnerCommands`.
   - Verify: tests fail -> implement -> tests pass; `ze_vpp` build and `./le doc yang-contract` / `./le cli grammar` pass.

2. **Phase 2: GoVPP v0.13.0 Vendor Patch & Registry-Driven Stat Groups** (~60 calls)
   - Author Apache-2.0 vendor patch `internal/le/vendorpatch/patches/govpp-z-stats-v26.patch` (stamped `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`) fixing: (1) `dirTypeMapping[9] = adapter.ScalarIndex`, (2) symlink resolution in `updateStatOnIndex` + `statSegmentV2.UpdateEntryData`, (3) `[1][n_threads]` shape in `GetSystemStats` for `/sys/vector_rate_per_worker`, plus unit tests in `vendor/go.fd.io/govpp/` and named guard `TestGovppStatsV26PatchApplied`. Apply via `./le setup install`.
   - Widen `statsProvider` and `runtimeStats` (`GetErrorStats`, `GetBufferStats`, `GetMemoryStats`) with generation and `SO_PEERPIDFD` guards. Update `connectRuntimeStatsGeneration`'s initial liveness check so it does not fail the whole stats lease when `interfaces` is unselected or fails while another enabled group succeeds.
   - Refactor `internal/component/vpp/telemetry.go` to `statGroupRegistry` (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, `workers`), per-group failure isolation, stale series deletion, `ze_vpp_stats_group_up{group}`, all new metrics, live status snapshot, and atomic hot-reload from `vppLifecycle.Install`.
   - Tests: `TestGovppStatsV26PatchApplied`, `TestPatchedVendorModulesMatchUpstream`, `./le test unit pkg vendor-patches`, `TestPollDefaultGroupsAndExistingNamesPreserved`, `TestPollSelectedGroupsReplaceDefaults`, `TestPollGroupFailureIsolated`, `TestErrorGroupMetricsAndReset`, `TestBufferPoolAndMemoryGroupMetrics`, `TestVPPHotReloadStatsWithoutRestart`.
   - Verify: tests fail -> implement -> tests pass under `-race -tags ze_vpp`.

3. **Phase 3: Operational `show vpp` Command, Stub `--stats-socket`, and Functional `.ci`** (~60 calls)
   - Complete `handleShowVPP`, `command.RegisterShape`, `command.RegisterColumns`, `command.RegisterAliases` (`| telemetry` -> `get telemetry`), and `command.RegisterExamples` in `internal/component/vpp/`. Verify `show vpp` stays reachable when `vpp enabled false` or `interface backend kernel` given `ze:backend "vpp"` on `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang`.
   - Extend `internal/test/cli/cmd_vpp_stub.go` + `cmd_vpp_stub_stats_linux.go` (plus `!linux` stub) with `--stats-socket <path>` serving a real VPP v2 `unixpacket` + `SCM_RIGHTS` memfd statseg from the same stub OS process, seeded with `/if/`, `/sys/`, `/sys/node/`, `/err/` (symlinks, incrementing across ticks/triggers), `/buffer-pools/` (`STAT_DIR_TYPE_GAUGE` = 9), `/mem/`, and `--inject stats:<group>:fail:while=<path>` fault injection.
   - Author `test/vpp/vpp-telemetry-groups.ci` (`option=needs-linux`) proving AC-1..AC-8 end to end through Ze's Prometheus `/metrics` endpoint and `show vpp` / `show vpp | telemetry` / `show vpp telemetry` / `show vpp | json`.
   - Tests: `TestShowVPPPayloadContract`, `TestVPPStubStatsegRoundTrip`, `./le test vpp vpp-telemetry-groups`.
   - Verify: all unit tests and `.ci` pass; `./le cli grammar` and `./le doc yang-contract` pass.

4. **Phase 4: Real-VPP v26.06 Deployment Proof & Documentation** (~50 calls)
   - Add `VPPScenarioTelemetryStatGroups` in `internal/le/test/deployment/vppevidencetelemetry.go` (wired in `vppevidence.go`) proving real VPP v26.06 statseg reads through Ze's patched GoVPP: default 6 groups non-zero (`interfaces`, `errors` updating across polls, `buffer-pools`, `memory`, `system`), opt-in `workers` non-zero, `per-node-counters` off vs on populating real non-zero `ze_vpp_node_*`, and `show vpp | json` matching live state.
   - Update `docs/guide/vpp.md`, `docs/guide/monitoring.md`, `docs/plugin-development/metrics.md`, `docs/research/vpp-deployment-reference.md`, `docs/functional-tests.md`, `docs/contributing/patching-the-standard-library.md`, and regenerate `docs/guide/command-catalogue.md` via `./le doc yang-contract update`.
   - Verify: real-VPP deployment scenario passes on Linux, `./le doc check all` passes, and all `A-1..A-4` assumptions are marked confirmed.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-8 has an implementation at its owning file and symbol with concrete test coverage |
| Feature completeness | Every user story 1..6 has a working end-to-end path with no broken links |
| Correctness | Error counter `/err/<node>/<reason>` sums across worker threads and uses `GaugeVec` (`_total`) so resets never panic; `startsSameVPP` restarts on `per-node-counters`/`segment-size`/`socket-path` and hot-reloads on `groups`/`poll-interval`; disabled/failing group series are deleted cleanly |
| Naming | YANG leaves are plural `groups` and positive `per-node-counters`; all `show vpp` JSON keys are plain-English lowercase kebab-case; all 13 legacy `ze_vpp_*` names/labels are unchanged |
| Data flow | `runtimeStats` enforces generation and `SO_PEERPIDFD` on all 6 `statsProvider` readers; `statGroupRegistry` is the single authority for group names, defaults, polling, and `show vpp` ordering; `pkg/` is untouched |
| Operator errors and doctor codes | AC-7 refusal is an `*opererr.Error` with fix `set vpp enabled true` on the last line; AC-3 warning uses `doctor-vpp-stats-per-node-counters` with fix `set vpp stats per-node-counters true` on both commit and `ze doctor`; group poll `Warn` logs carry `"code", codeDoctorVPPStats` |
| Rule: `ai/META-DECISIONS-SITUATIONAL.md` (Third-party dependencies) | GoVPP vendor patch header is Apache-2.0, stamped `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`, delivered via `./le setup install`, pinned by named guard + upstream round-trip test + vendored unit tests |
| Rule: `ai/rules/cli.md` & `docs/architecture/api/commands.md` | `show vpp` has no `status` child, `telemetry.groups` is an array of row objects (never a map), `\| telemetry` alias clashes with no child (`trace`, `runtime`), passes `commandtest.AssertCommandPayloadContract` and `./le cli grammar` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| YANG config + command schemas (`ze-vpp-conf.yang`, `ze-vpp-status-cmd.yang`) + generated glue | `./le doc yang-contract help-shape` and `./le doc yang-contract command-contract` and `./le cli grammar` |
| GoVPP v0.13.0 Apache-2.0 vendor patch + named guard + vendored unit tests | `./le go patch-stamps check` and `./le test unit pkg path ./internal/le/vendorpatch/` and `./le test unit pkg vendor-patches` |
| VPP config, hot-reload, doctor, `show vpp`, and isolated stat-group poller | `./le test unit pkg path ./internal/component/vpp/` (with `ze_vpp`) and `./le test unit pkg path ./internal/component/cmd/show/yang/` |
| Stub `--stats-socket` + functional `.ci` test | `./le test unit pkg path ./internal/test/cli/` and `./le test vpp vpp-telemetry-groups` (on Linux) |
| Real VPP v26.06 telemetry deployment proof | `./le test deployment vpp` (scoped to `telemetry-stat-groups` scenario on Linux with Docker) |
| Updated operator, metrics, and architecture docs | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Untrusted VPP statseg input | Patched GoVPP symlink resolution must reject cyclic symlinks (`index != ^uint32(0)` guard) and bounds-check directory indexes against `dirLen` and `ss.adjust(...) != nil` so a corrupt or malicious statseg cannot panic or read out-of-bounds memory |
| Peer identity pinning | All new stat readers (`GetErrorStats`, `GetBufferStats`, `GetMemoryStats`) run inside `runtimeStats.readLocked`, enforcing live API generation and `SO_PEERPIDFD` match against the API peer |
| Cardinality / resource exhaustion | `workers` group is opt-in; error counters sum across threads instead of adding a `worker` label; stale label series are evicted on disappearance, failure, or disable so Prometheus memory does not grow unboundedly |
| Config input validation | `vpp stats groups` is constrained by YANG `enumeration` and validated again in `parseStats`; `per-node-counters` is boolean; `vpp enabled false` with explicit `stats` is refused fail-closed before startup; `show vpp` is read-only and respects standard daemon command authorization |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| Lint failure | Fix inline. If architectural -> DESIGN |
| Functional test fails | Check the AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Real VPP v26.06 statseg layout differs from vendor patch assumption | Inspect live VPP v26.06 statseg dump in deployment test, update Phase 2 patch + unit test, re-verify |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Reading vendored `go.fd.io/govpp v0.13.0` before designing prevented a late surprise in Phase 4: three concrete incompatibilities against VPP v26.06 (`STAT_DIR_TYPE_GAUGE` = 9, symlink `UpdateDir`, and `[1][n_threads]` `vector_rate_per_worker`) would have left `buffer-pools`, updating `errors`, and multi-worker `workers` silently zero or frozen on real VPP v26.06.
- `sdk.ConfigTx.Verify` is already exported, so VPP can emit `rpc.VerifyWarning` via `OnConfigVerifyWithContext` without changing any public `pkg/` interface.
- `internal/plugins/iface/vpp/yang/ze-vpp-cmd.yang` defines `show vpp trace` and `show vpp runtime` without attaching a command to `show vpp` itself; merging `ze-vpp-status-cmd.yang` onto `show vpp` with pipe alias `| telemetry` satisfies the 2026-12-07/12-09 command-tree rulings with zero child-name clash.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Extend Ze's existing `statsPoller` and `metrics.Registry` | Separate exporter process/port (VyOS) | One Prometheus endpoint, one TLS/auth/ACL config, follows `001-pull-model-metrics.md` |
| Default groups `[interfaces, nodes, system, errors, buffer-pools, memory]` with opt-in `workers` | Include `workers` by default, or only 3 legacy groups | Covers drop diagnosis, buffer exhaustion, and heap pressure out of the box while avoiding per-worker series cardinality unless requested |
| Export `ze_vpp_error_count_total{node,reason}` as `GaugeVec` summed across threads | `CounterVec` with deltas, or per-worker label | Matches `docs/plugin-development/metrics.md` raw cumulative dataplane counter rule (no panic on VPP restart/reset, exact equality with statseg per AC-6) and bounds cardinality |
| Patch `go.fd.io/govpp v0.13.0` via `internal/le/vendorpatch/` (Apache-2.0) | Bypass GoVPP with custom mmap reader in `internal/component/vpp` | Fixes the producer cleanly for all callers, matches `patching-the-standard-library.md` and `ai/META-DECISIONS-SITUATIONAL.md` licensing rules |
| Hot-reload `stats.groups` and `stats.poll-interval` in `startsSameVPP` | Restart managed VPP on any `vpp stats` change | Avoids unnecessary forwarding outages when operators adjust telemetry verbosity or scrape frequency; `segment-size`, `socket-path`, and `per-node-counters` still restart VPP because they change `startup.conf` |
| Unified `show vpp` command + `\| telemetry` alias (`get telemetry`) in `internal/component/vpp/yang/ze-vpp-status-cmd.yang` | `show vpp status` or `show vpp telemetry` subcommands | Follows `docs/architecture/api/commands.md` nested operational tree and pipe-wins rulings, avoids clashing with `trace`/`runtime`, and works identically on all 6 daemon surfaces |
| Emit `VerifyWarning` via `OnConfigVerifyWithContext` wrapping `tx.Verify` + companion `post-config` doctor check | Add warning hooks to `pkg/plugin/sdk.ConfigTx`, or warn only at commit | Zero `pkg/` API churn, surfaces the hint both at live commit and on boot configs via `ze doctor`, and avoids spamming bare default `vpp { enabled true; }` configs |

## Known Limitations
- NAT44 and ACL stat-segment groups (`nat44`, `acl` in VyOS T8382) are not included because Ze does not yet expose dedicated per-plugin NAT44/ACL statseg group contracts; when needed, they register as new entries in `statGroupRegistry` and `ze-vpp-conf.yang` in a dedicated spec.
- VRF-scoped Prometheus listener binding is tracked separately in `plan/post-release/features/spec-vrf-management-listeners.md`.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (N-A: no RFC referenced)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-8 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI report gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior (`test/vpp/vpp-telemetry-groups.ci`)
- [ ] Real-VPP v26.06 deployment test (`VPPScenarioTelemetryStatGroups`)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vpp-telemetry-stat-groups.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### Executive Summary
VPP stats-segment telemetry now supports operator-selectable groups (`interfaces`, `nodes`, `system`, `errors`, `buffer-pools`, `memory`, and opt-in `workers`), `startup.conf` `per-node-counters on` emission, live hot-reload without restarting managed VPP, per-group failure isolation with stale-series eviction, commit/`ze doctor` warnings for `nodes` without `per-node-counters`, disabled-VPP `stats` refusal, unified `show vpp` / `show vpp | telemetry` operational status across all daemon command surfaces, and an Apache-2.0 GoVPP v0.13.0 vendor patch fixing three VPP v26.06 statseg incompatibilities. All 8 acceptance criteria and 6 user stories are verified by unit tests, Linux integration tests, an 80x stress-tested functional `.ci` suite (`test/vpp/vpp-telemetry-groups.ci`), and a live Docker VPP v26.06 proof (`./le test deployment vpp scenario telemetry-stat-groups`).

**Surviving risks & observations (from Risks R-1..R-6):**
- R-1 (cardinality): mitigated by summing `/err/<node>/<reason>` across threads into `ze_vpp_error_count_total{node,reason}` and keeping `workers` opt-in.
- R-2 (stale series): mitigated by tracked-label eviction in `statsPoller` plus `statsPoller.clearAll()` on `runtimeStats.Close` (added in `cd01cfa3b5`).
- R-3 (GoVPP version bumps): mitigated by `Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`, `TestGovppStatsV26PatchApplied`, `TestPatchedVendorModulesMatchUpstream`, and committed unit tests under `vendor/go.fd.io/govpp/`.
- R-4 (unwanted VPP restart on telemetry edits): mitigated by excluding `Stats.Groups`/`Stats.PollInterval` in `startsSameVPP` and proven in unit, `.ci`, and real-VPP PID checks.
- R-5 (malformed `/err/` names): mitigated by `parseVPPErrorCounterName` requiring `/err/` prefix and non-empty `node`/`reason`.
- R-6 (concurrency races): mitigated by mutex-guarded hot-reload/snapshot copying and verified under `go test -race`.

### What Was Implemented
- **GoVPP v0.13.0 vendor patch (`ab77b6093d`):** Added Apache-2.0 `internal/le/vendorpatch/patches/govpp-z-stats-v26.patch` (`Ze-Reviewed-Against: go.fd.io/govpp v0.13.0`), `TestGovppStatsV26PatchApplied` (`internal/le/vendorpatch/govpp_stats_v26_patch_test.go`), and vendored unit tests in `vendor/go.fd.io/govpp/adapter/statsclient/statseg_v26_test.go` and `vendor/go.fd.io/govpp/core/stats_v26_test.go` fixing `STAT_DIR_TYPE_GAUGE` (9), `UpdateDir` symlink resolution with bounds/cycle guards (`resolveSymlink`, `elemInBounds`), and `[1][n_threads]` `/sys/vector_rate_per_worker` decoding.
- **YANG schema, config validation, verify warnings, doctor, and `show vpp` wiring (`7a6ece3950`):** Extended `internal/component/vpp/yang/ze-vpp-conf.yang` with `leaf-list groups` (7-value inline enum) and `leaf per-node-counters` (`default false`), added `internal/component/vpp/yang/ze-vpp-status-cmd.yang` (`ze-vpp:show-vpp`) plus owner/central self-containment tests, implemented `parseStats`/`normalizeStatGroups`/`VPPSettings.Validate` AC-7 `*opererr.Error` refusal in `internal/component/vpp/config.go`, `GenerateStartupConf` `per-node-counters on` emission in `startupconf.go`, `startsSameVPP` hot-reload exclusion in `startup_requirements.go`, `OnConfigVerifyWithContext` `VerifyWarning` in `register_telemetry.go`, `vpp-stats-per-node-counters` post-config doctor check & code in `runtime_stats_doctor.go` / `register_doctor_codes.go`, and `show vpp` + `| telemetry` alias registration in `register_show.go` / `show_status.go`.
- **Registry-driven stat groups, isolation, hot-reload, and lifecycle cleanup (`8f2a191711`, `cd01cfa3b5`):** Widened `statsProvider` and `runtimeStats` (`GetErrorStats`, `GetBufferStats`, `GetMemoryStats`, `probeInitialGroups`, `UpdateStatsSettings`, `telemetrySnapshot`) with generation and `SO_PEERPIDFD` guards; refactored `internal/component/vpp/telemetry.go` to `statGroupRegistry` preserving all 13 legacy `ze_vpp_*` series and exporting `ze_vpp_stats_group_up`, `ze_vpp_error_count_total`, `ze_vpp_buffer_pool_*`, `ze_vpp_memory_heap_*`, and opt-in `ze_vpp_worker_vector_rate`; wired `vppLifecycle.Install` hot-reload in `startup_lifecycle.go` and `statsPoller.clearAll()` on active `runtimeStats.Close` (`cd01cfa3b5`).
- **Stub statseg server & functional `.ci` suite (`deb428cb71`, `86efa77b45`, `2b5c114de3`, `d2ddf2699d`, `b2516d3945`, `2acc3bdcaf`):** Added `--stats-socket` VPP v2 memfd statseg server and per-group fault injection in `internal/test/cli/cmd_vpp_stub*.go`, compiled fixture `internal/test/fixture/vpp_telemetry_groups*.go`, and promoted `test/vpp/vpp-telemetry-groups.ci`.
- **Real VPP v26.06 deployment proof & docs (`fa82df86a3`, `2acc3bdcaf`, Commit A):** Added `VPPScenarioTelemetryStatGroups` (`telemetry-stat-groups`) in `internal/le/test/deployment/vppevidencetelemetry.go`, updated operator/metrics/architecture/test docs, synced `internal/component/plugin/all/testdata/wire-methods.snapshot`, and wrote `website/changes/fragments/vpp-telemetry-stat-groups.md`.

### Bugs Found/Fixed
- **Stale labeled series surviving VPP restart with fewer groups (`cd01cfa3b5`):** Real-VPP Step 4 revealed that `runtimeStats.Close` stopped the old `statsPoller` without deleting its labeled series from the shared `metrics.Registry`, so a restarted VPP generation with `workers` disabled left old `ze_vpp_worker_vector_rate` and `ze_vpp_stats_group_up{group="workers"}` series behind. Fixed by adding `statsPoller.clearAll()` invoked by `runtimeStats.Close` when `wasActive && s.poller != nil`, pinned by `TestRuntimeStatsCloseClearsLabeledSeriesForNextGeneration` in `internal/component/vpp/runtime_stats_test.go`.
- **Missing `main-core` beside `workers 1` in real-VPP deployment test (`2acc3bdcaf`):** VPP v26.06 requires `main-core 0` beside `workers 1` for `corelist-workers` emission; fixed in `internal/le/test/deployment/vppevidencetelemetry.go` (`vppTelemetryConfig`) and pinned in `vppevidencetelemetry_test.go`.
- **Missing `ze-vpp:show-vpp` in `wire-methods.snapshot` (caught at closure review, fixed in Commit A):** Added `ze-vpp:show-vpp` in sorted order to `internal/component/plugin/all/testdata/wire-methods.snapshot` so `TestRegisteredWireMethods` passes with `ze_vpp`.
- **Dangling spec path in patch preamble (caught at closure review, fixed in Commit A):** Replaced `plan/post-release/features/spec-vpp-telemetry-stat-groups.md` with bare stem `spec-vpp-telemetry-stat-groups` in `internal/le/vendorpatch/patches/govpp-z-stats-v26.patch`.

### Documentation Updates
- `docs/guide/vpp.md` (`fa82df86a3`): updated status, `vpp.stats.groups` / `vpp.stats.per-node-counters` config table, Prometheus metrics, and `show vpp` / `show vpp | telemetry` operator reference with source anchors (`internal/component/vpp/telemetry.go -- statGroupRegistry, statsPoller.poll`, `internal/component/vpp/show_status.go -- handleShowVPP`, `internal/component/vpp/config.go -- StatsSettings, parseStats, VPPSettings.Validate`, `internal/component/vpp/startupconf.go -- GenerateStartupConf`, `internal/component/vpp/register_telemetry.go -- needsPerNodeCountersWarning, verifyVPPWarnings`, `internal/component/vpp/runtime_stats_doctor.go -- checkStatsPerNodeCounters`, `internal/component/vpp/yang/ze-vpp-status-cmd.yang -- show vpp`).
- `docs/guide/monitoring.md` (`fa82df86a3`): added VPP stat-segment Prometheus metrics catalog and `show vpp | telemetry` guidance with source anchors.
- `docs/plugin-development/metrics.md` (`fa82df86a3`): documented raw cumulative `ze_vpp_error_count_total{node,reason}` `GaugeVec` rule and added `ze_vpp_*` inventory rows (`internal/component/vpp/telemetry.go -- newVPPMetrics, statGroupRegistry, statsPoller.poll, updateErrorMetrics`).
- `docs/contributing/patching-the-standard-library.md` (`fa82df86a3`): added `TestGovppStatsV26PatchApplied` to named vendor-patch guards table.
- `docs/architecture/command-ownership.md` (`7a6ece3950`): anchored `internal/component/vpp/yang/ze-vpp-status-cmd.yang -- show vpp container merge`.
- `docs/functional-tests.md` (`2acc3bdcaf`): documented `test/vpp/vpp-telemetry-groups.ci` and `le test vpp stub --stats-socket` (`internal/test/fixture/vpp_telemetry_groups.go -- vppTelemetryGroupsDriver`) and real-VPP `telemetry-stat-groups` scenario.
- `docs/research/vpp-deployment-reference.md` (Commit A): updated `statseg` generated grammar table (`optional per-node-counters`), `startsSameVPP` hot-reload prose, `## Runtime statistics` (`probeInitialGroups`, `statGroupRegistry`, `statsPoller.clearAll`), and all 4 VPP v26.06 statseg `## Facts` rows with live `ze-vpp-deployment:latest` (`vpp v26.06-release`) proof by `telemetry-stat-groups` (`cd01cfa3b5`).
- `docs/guide/command-catalogue.md`: owed `./le doc yang-contract update` in main thread (when foreign uncommitted errors in `internal/component/plugin/dispatch/` do not block `./cmd/ze` build).
- `./le doc check all`: YANG/handler contract (`ze-vpp:show-vpp | show > vpp | ze-vpp-status-cmd`), command usage contract, command help shape, and source anchors all clean for every file touched by this spec (pre-existing unrelated failures exist in the shared working tree on `internal/component/plugin/dispatch` compile and unrelated `fw-6-firewall-vpp.md`/`traffic-control.md`/journal capture checks).
- **Public pages:**
  - `feature`: `none` (VPP is post-release and has no first-release feature card under `features/`, verified by `grep -rli "ze_vpp|vpp.*stats|vpp.*telemetry" features/` returning 0 matches).
  - `pages` (published via `docsmanifest.go` and edited by this spec): `docs/guide/vpp.md` (`fa82df86a3`), `docs/guide/monitoring.md` (`fa82df86a3`), `docs/plugin-development/metrics.md` (`fa82df86a3`), `docs/research/vpp-deployment-reference.md` (Commit A), `docs/architecture/command-ownership.md` (`7a6ece3950`).
  - `compare`: `none` (VPP is post-release and not listed as supported in first-release comparisons).
  - `checked` (source-linked website pages read in full and verified still accurate): `website/labs/index.html`, `website/labs/vpp-dataplane/index.html`.
  - **Wiki pages left behind until next wiki sync:** wiki mirrors of `docs/guide/vpp.md` and `docs/guide/monitoring.md` (sandbox prevented direct `../wiki` stat; `./le doc pages list spec vpp-telemetry-stat-groups` listed in Owed Commands for main thread to print the exact `wiki=` lines).

### Deviations from Plan
- **Shape constant name in `register_show.go`:** Used `command.ShapeDoc` (the actual `internal/component/command` constant name for a single structured record) instead of the spec's prose label `ShapeRecord`, and added `command.RegisterChildBoundary("show vpp")` so `show vpp trace *` and `show vpp runtime` do not inherit `show vpp`'s shape, columns, or `| telemetry` alias.
- **Deprecated scalar `MemoryStats.Total`/`Used` fallback omitted:** In `telemetry.go` (`updateMemoryMetrics`), VPP v26.06 populates `MemoryStats.Main` and `MemoryStats.Stat` maps directly (proven live in `telemetry-stat-groups`), so deprecated `MemoryStats.Total`/`Used` fallbacks were unnecessary.
- **Test fixture split into compiled Go fixture:** `test/vpp/vpp-telemetry-groups.ci` invokes `le test fixture vpp/vpp-telemetry-groups` (`internal/test/fixture/vpp_telemetry_groups*.go`), matching Ze's standard complex functional test harness pattern.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `runtimeStats.Close` stopped the retiring `statsPoller` without deleting its labeled series from the shared `metrics.Registry` | When VPP restarts with fewer enabled stat groups (e.g. `workers` disabled), the next generation's fresh `statsPoller` starts with empty tracked-label maps and never deletes the prior generation's series | Real-VPP v26.06 proof `telemetry-stat-groups` Step 4 | Added `statsPoller.clearAll()` called by `runtimeStats.Close` when retiring the active owner (`cd01cfa3b5`) + regression test `TestRuntimeStatsCloseClearsLabeledSeriesForNextGeneration`; documented in `docs/research/vpp-deployment-reference.md` |
| approach | Phase 1 registered `ze-vpp:show-vpp` via `pluginserver.RegisterRPCs` without appending it to `internal/component/plugin/all/testdata/wire-methods.snapshot`, and Phase 4 left `docs/research/vpp-deployment-reference.md` runtime-stats prose/Facts stale | `TestRegisteredWireMethods` snapshots every builtin RPC in `wire-methods.snapshot`, and `docs/research/vpp-deployment-reference.md` must stay in sync with `startupconf.go`/`runtime_stats.go` and live `## Facts` | Closure independent review (`/ze-review` Config-Surface & Documentation checks) | Updated `wire-methods.snapshot` and `docs/research/vpp-deployment-reference.md` in Commit A; owed `TestRegisteredWireMethods` in main thread |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Missing stat-segment groups (`errors`, `buffer-pools`, `memory`, opt-in `workers`) | Done | `internal/component/vpp/telemetry.go` (`statGroupRegistry`, `updateErrorMetrics`, `updateBufferPoolMetrics`, `updateMemoryMetrics`, `updateWorkerMetrics`) | All 4 new groups implemented and proven on stub and live VPP v26.06 |
| Operator group selection (`vpp stats groups`) & `per-node-counters` control + hot-reload without VPP restart | Done | `internal/component/vpp/yang/ze-vpp-conf.yang`, `config.go` (`parseStats`, `normalizeStatGroups`, `VPPSettings.Validate`), `startupconf.go` (`GenerateStartupConf`), `startup_requirements.go` (`startsSameVPP`), `startup_lifecycle.go` (`vppLifecycle.Install`), `runtime_stats.go` (`updateActiveStatsSettings`, `UpdateStatsSettings`) | Selecting groups replaces default 6; `groups`/`poll-interval` hot-reload in place; `per-node-counters` emits `per-node-counters on` and restarts managed VPP |
| Failure isolation & unified `show vpp` / `show vpp \| telemetry` across CLI/SSH/web/REST/gRPC/MCP | Done | `internal/component/vpp/telemetry.go` (`statsPoller.poll`, `clearAll`), `yang/ze-vpp-status-cmd.yang`, `register_show.go` (`init`), `show_status.go` (`handleShowVPP`, `buildVPPStatusPayload`) | Per-group `ze_vpp_stats_group_up{group}` + stale series clearing + `ze-vpp:show-vpp` RPC + `\| telemetry` alias |
| 3 GoVPP v0.13.0 fixes against VPP v26.06 via Apache-2.0 vendor patch | Done | `internal/le/vendorpatch/patches/govpp-z-stats-v26.patch`, `vendor/go.fd.io/govpp/adapter/statsclient/{stat_segment_api.go,statsclient.go,statseg_v2.go}`, `vendor/go.fd.io/govpp/core/stats.go` | `STAT_DIR_TYPE_GAUGE` (9), `UpdateDir` symlink resolution with bounds/cycle checks, `[1][n_threads]` `vector_rate_per_worker` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestPollDefaultGroupsAndExistingNamesPreserved`, `test/vpp/vpp-telemetry-groups.ci`, `VPPScenarioTelemetryStatGroups` | Default 6 groups exported, all 13 legacy names/labels unchanged, `workers` absent, `ze_vpp_stats_group_up{group}=1` |
| AC-2 | Done | `TestPollSelectedGroupsReplaceDefaults`, `TestStartsSameVPPHotReloadStats`, `TestVPPHotReloadStatsWithoutRestart`, `test/vpp/vpp-telemetry-groups.ci`, `VPPScenarioTelemetryStatGroups` | Explicit `groups` replaces defaults; live hot-reload updates poller without changing VPP PID and clears disabled series |
| AC-3 | Done | `TestVerifyWarnsNodesWithoutPerNodeCounters`, `TestDoctorPerNodeCountersWarning`, `test/vpp/vpp-telemetry-groups.ci` | Non-blocking `info` `VerifyWarning` + post-config `ze doctor` warning `doctor-vpp-stats-per-node-counters` with fix `set vpp stats per-node-counters true` |
| AC-4 | Done | `TestPollGroupFailureIsolated`, `TestVPPRuntimeStatsFailureIsVisibleBeforeReadiness`, `test/vpp/vpp-telemetry-groups.ci` | Failing group sets `ze_vpp_stats_group_up=0`, clears labeled series, raises `doctor-vpp-stats`, leaves other groups updating and `ze_vpp_stats_up=1` |
| AC-5 | Done | `TestStartupConfPerNodeCounters`, `TestStartsSameVPPHotReloadStats`, `VPPScenarioTelemetryStatGroups` | `per-node-counters true` emits `per-node-counters on` and restarts managed VPP (pid 122 -> 353), populating non-zero `ze_vpp_node_*`; `false`/omitted leaves output byte-identical |
| AC-6 | Done | `TestStatSegmentV2UpdateDirSymlink`, `TestErrorGroupMetricsAndReset`, `test/vpp/vpp-telemetry-groups.ci`, `VPPScenarioTelemetryStatGroups` | `/err/<node>/<reason>` summed across threads into `ze_vpp_error_count_total{node,reason}` (`GaugeVec`), updates on Poll 2+ (0 -> 10 on live VPP v26.06), resets without panic |
| AC-7 | Done | `TestValidateRefusesStatsWhenVPPDisabled`, `test/vpp/vpp-telemetry-groups.ci` | Explicit `vpp stats` leaves with `vpp enabled false` refused with `*opererr.Error` and fix `set vpp enabled true`; bare `vpp enabled false` accepted |
| AC-8 | Done | `TestShowVPPPayloadContract`, `TestVPPStatusSchemaOwnsShowVPP`, `TestShowSchemaHasNoMigratedOwnerCommands`, `test/vpp/vpp-telemetry-groups.ci`, `VPPScenarioTelemetryStatGroups` | `show vpp`, `show vpp \| telemetry`, `show vpp telemetry`, and `show vpp \| json` return identical structured payloads across SSH and REST |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestParseStatsGroupsAndPerNodeCounters` | Done | `internal/component/vpp/config_test.go` | PASS |
| `TestValidateRefusesStatsWhenVPPDisabled` | Done | `internal/component/vpp/config_test.go` | PASS |
| `TestStartupConfPerNodeCounters` | Done | `internal/component/vpp/startupconf_test.go` | PASS |
| `TestStartsSameVPPHotReloadStats` | Done | `internal/component/vpp/startup_requirements_test.go` | PASS |
| `TestVPPHotReloadStatsWithoutRestart` | Done | `internal/component/vpp/runtime_stats_test.go` | PASS (plus `TestRuntimeStatsCloseClearsLabeledSeriesForNextGeneration`) |
| `TestVerifyWarnsNodesWithoutPerNodeCounters` | Done | `internal/component/vpp/register_test.go` | PASS |
| `TestDoctorPerNodeCountersWarning` | Done | `internal/component/vpp/runtime_stats_doctor_test.go` | PASS |
| `TestPollDefaultGroupsAndExistingNamesPreserved` | Done | `internal/component/vpp/telemetry_test.go` | PASS |
| `TestPollSelectedGroupsReplaceDefaults` | Done | `internal/component/vpp/telemetry_test.go` | PASS |
| `TestPollGroupFailureIsolated` | Done | `internal/component/vpp/telemetry_test.go` | PASS |
| `TestErrorGroupMetricsAndReset` | Done | `internal/component/vpp/telemetry_test.go` | PASS |
| `TestBufferPoolAndMemoryGroupMetrics` | Done | `internal/component/vpp/telemetry_test.go` | PASS |
| `TestShowVPPPayloadContract` | Done | `internal/component/vpp/show_status_test.go` | PASS |
| `TestVPPStatusSchemaOwnsShowVPP` | Done | `internal/component/vpp/yang/self_containment_test.go` | PASS |
| `TestShowSchemaHasNoMigratedOwnerCommands` | Done | `internal/component/cmd/show/yang/self_containment_test.go` | PASS |
| `TestGovppStatsV26PatchApplied` | Done | `internal/le/vendorpatch/govpp_stats_v26_patch_test.go` | PASS |
| `TestStatSegmentGaugeMapping` | Done | `vendor/go.fd.io/govpp/adapter/statsclient/statseg_v26_test.go` | PASS |
| `TestStatSegmentV2UpdateDirSymlink` | Done | `vendor/go.fd.io/govpp/adapter/statsclient/statseg_v26_test.go` | PASS |
| `TestGetSystemStatsVectorRatePerWorkerShape` | Done | `vendor/go.fd.io/govpp/core/stats_v26_test.go` | PASS |
| `TestVPPStubStatsegRoundTrip` | Done | `internal/test/cli/cmd_vpp_stub_stats_linux_test.go` | PASS |
| `vpp-telemetry-groups` (`.ci`) | Done | `test/vpp/vpp-telemetry-groups.ci` | 80/80 stress-repro PASS; 24/24 `./le test vpp -a` PASS |
| `VPPScenarioTelemetryStatGroups` | Done | `internal/le/test/deployment/vppevidencetelemetry.go` | Live VPP v26.06 Docker PASS at `cd01cfa3b5` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/vpp/` (YANG, config, startupconf, hot-reload, doctor, `show vpp`, `runtime_stats`, `telemetry`, tests) | Done | Landed in `7a6ece3950`, `8f2a191711`, `cd01cfa3b5` |
| `internal/le/vendorpatch/` & `vendor/go.fd.io/govpp/` | Done | Landed in `ab77b6093d`; patch preamble citation cleaned in Commit A |
| `internal/component/cmd/show/yang/self_containment_test.go` | Done | Landed in `7a6ece3950` |
| `internal/component/plugin/all/testdata/wire-methods.snapshot` | Done | Synced `ze-vpp:show-vpp` in Commit A |
| `internal/test/cli/cmd_vpp_stub*.go`, `internal/test/fixture/vpp_telemetry_groups*.go`, `test/vpp/vpp-telemetry-groups.ci` | Done | Landed in `deb428cb71`, `86efa77b45`, `2b5c114de3`, `d2ddf2699d`, `b2516d3945`, `2acc3bdcaf` |
| `internal/le/test/deployment/vppevidencetelemetry*.go`, `vppevidence*.go`, `actions.go` | Done | Landed in `fa82df86a3`, `2acc3bdcaf` |
| Docs (`docs/guide/vpp.md`, `docs/guide/monitoring.md`, `docs/plugin-development/metrics.md`, `docs/contributing/patching-the-standard-library.md`, `docs/architecture/command-ownership.md`, `docs/functional-tests.md`, `docs/research/vpp-deployment-reference.md`) & news fragment (`website/changes/fragments/vpp-telemetry-stat-groups.md`) | Done | Landed in `7a6ece3950`, `fa82df86a3`, `2acc3bdcaf`, and Commit A |

### Audit Summary
- **Total items:** 34 (4 task requirements + 8 ACs + 22 TDD/functional/deployment tests)
- **Done:** 34
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 minor implementation details recorded under Deviations from Plan (`ShapeDoc`, no deprecated `MemoryStats` scalar fallback, compiled Go fixture for `.ci`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Export missing VPP stat-segment groups (`errors`, `buffer-pools`, `memory`, opt-in `workers`) while preserving all 13 legacy `ze_vpp_*` series | Functional `.ci` + real VPP v26.06 deployment test | `./le test deployment vpp scenario telemetry-stat-groups` (`cd01cfa3b5`): `OK: real VPP v26.06 (pid=122) exported all 6 default groups (gauge buffer pools, main+stat-segment heaps, system rate, errors), excluded workers, and reported nodes state=empty`; `./le test vpp -a` 24/24 PASS (`vpp-telemetry-groups` 14.5s PASS) |
| Operator group selection (`vpp stats groups`), `per-node-counters` control, and hot-reload without VPP restart | Functional `.ci` + real VPP v26.06 deployment test + unit tests | `./le test deployment vpp scenario telemetry-stat-groups` (`cd01cfa3b5`): `OK: hot-reload kept VPP pid=122 unchanged, cleared nodes, and exported ze_vpp_worker_vector_rate for worker="0" and worker="1"` and `OK: enabling per-node-counters restarted VPP (pid 122 -> 353), emitted "per-node-counters on", populated non-zero ze_vpp_node_{calls,vectors,clocks}, and reported nodes state=ok`; `TestStartsSameVPPHotReloadStats` & `TestVPPHotReloadStatsWithoutRestart` PASS |
| Per-group failure isolation & unified `show vpp` / `show vpp \| telemetry` operational status across surfaces | Functional `.ci` (80x stress-repro) + Linux integration + unit contract tests | `test/vpp/vpp-telemetry-groups.ci`: 80/80 stress-repro PASS (`not reproduced in 80 invocation(s) under load`) verifying injected single-group failure, series clearing, recovery, and SSH/REST `show vpp` / `show vpp \| telemetry` / `show vpp telemetry` / `show vpp \| json` parity; `TestPollGroupFailureIsolated` & `TestShowVPPPayloadContract` PASS; `TestVPPRuntimeStatsFailureIsVisibleBeforeReadiness` (`-race -tags 'ze_vpp ze_telemetry integration'`) PASS |
| Fix 3 GoVPP v0.13.0 bugs against VPP v26.06 (`STAT_DIR_TYPE_GAUGE` = 9, symlink `UpdateDir`, `[1][n_threads]` `vector_rate_per_worker`) | Vendor-patch unit tests + real VPP v26.06 deployment test | `./le go patch-stamps check` clean; `./le test unit pkg vendor-patches` 3 packages PASS (`TestStatSegmentGaugeMapping`, `TestStatSegmentV2UpdateDirSymlink`, `TestGetSystemStatsVectorRatePerWorkerShape`); live VPP v26.06 `telemetry-stat-groups`: `OK: Poll 2+ updated ze_vpp_interface_rx_packets{interface="pg0"} and null-node/blackholed packets from 0 to 10` and `worker="0"` + `worker="1"` exported |
| Refuse explicit `vpp stats` when `vpp enabled false` & warn on explicit `nodes` without `per-node-counters` | Functional `.ci` + unit tests | `TestValidateRefusesStatsWhenVPPDisabled`, `TestVerifyWarnsNodesWithoutPerNodeCounters`, `TestDoctorPerNodeCountersWarning` PASS; `test/vpp/vpp-telemetry-groups.ci` verifies live commit warning + `show doctor` finding + disabled-VPP refusal |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All in-scope items (AC-1..AC-8, User Stories 1..6, vendor patch, stub statseg, `.ci`, real-VPP v26.06 proof, and docs) are complete; VRF Prometheus listener binding was explicitly out of scope | `plan/post-release/features/spec-vrf-management-listeners.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vpp-telemetry-stat-groups-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (47 code files, clean, hashes match tmp/review/vpp-telemetry-stat-groups-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 (CLEAN over all 47 landed code/YANG/`.ci` files; 0 code BLOCKER, 0 code ISSUE) |
| Reviewer lenses used | logic+wiring, security+edge-cases, spec-completeness (`/ze-review-spec`), design-documents lens, 7-question `docs/contributing/ze-go-style.md` style pass |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| close-1 | ISSUE | `ze-vpp:show-vpp` (registered in `internal/component/vpp/register_show.go`) was missing from `internal/component/plugin/all/testdata/wire-methods.snapshot`, which would fail `TestRegisteredWireMethods` | `internal/component/plugin/all/testdata/wire-methods.snapshot` | Added `ze-vpp:show-vpp` in sorted order (Commit A); owed `TestRegisteredWireMethods` verification in main thread |
| close-2 | ISSUE | `docs/research/vpp-deployment-reference.md` `statseg` grammar table, `startsSameVPP` hot-reload prose, `## Runtime statistics`, and 4 VPP v26.06 statseg `## Facts` rows were stale relative to landed code and live proof | `docs/research/vpp-deployment-reference.md` (`Generated grammar and upstream consumers`, `Runtime statistics`, `Facts`) | Updated all four sections and recorded live `telemetry-stat-groups` (`cd01cfa3b5`) proof (Commit A) |
| close-3 | ISSUE | `internal/le/vendorpatch/patches/govpp-z-stats-v26.patch` preamble cited `plan/post-release/features/spec-vpp-telemetry-stat-groups.md`, which Commit B deletes | `internal/le/vendorpatch/patches/govpp-z-stats-v26.patch` | Restated as bare stem `spec-vpp-telemetry-stat-groups` in patch preamble above `diff --git` (Commit A) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/vpp/{register_show,register_telemetry,register_test,runtime_stats_doctor_test,show_status,show_status_test}.go` | Yes | `ls -1` returned all 6 files on disk |
| `internal/component/vpp/yang/{ze-vpp-status-cmd.yang,self_containment_test.go}` | Yes | `ls -1` returned both files on disk |
| `internal/le/vendorpatch/{govpp_stats_v26_patch_test.go,patches/govpp-z-stats-v26.patch}` & `vendor/go.fd.io/govpp/{adapter/statsclient/statseg_v26_test.go,core/stats_v26_test.go}` | Yes | `ls -1` returned all 4 files on disk |
| `internal/test/cli/cmd_vpp_stub_stats_{linux,linux_test,other}.go` & `internal/test/fixture/{register_vpp_telemetry_groups,vpp_telemetry_groups,vpp_telemetry_groups_prom,vpp_telemetry_groups_rig}.go` | Yes | `ls -1` returned all 7 files on disk |
| `test/vpp/vpp-telemetry-groups.ci` & `internal/le/test/deployment/vppevidencetelemetry{,_test}.go` & `website/changes/fragments/vpp-telemetry-stat-groups.md` | Yes | `ls -1` returned all 4 files on disk |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Default 6 groups exported, 13 legacy names preserved, `workers` opt-in | Read `statGroupRegistry` & `newVPPMetrics` (`internal/component/vpp/telemetry.go`); `TestPollDefaultGroupsAndExistingNamesPreserved` (`telemetry_test.go`) PASS; live VPP v26.06 `telemetry-stat-groups` PASS |
| AC-2 | Explicit `groups` replaces defaults and hot-reloads without restarting VPP | Read `startsSameVPP` (`startup_requirements.go`), `vppLifecycle.Install` (`startup_lifecycle.go`), `statsPoller.UpdateSettings` (`telemetry.go`); `TestStartsSameVPPHotReloadStats` & `TestVPPHotReloadStatsWithoutRestart` PASS; live VPP v26.06 kept `pid=122` unchanged |
| AC-3 | Commit `VerifyWarning` + post-config `ze doctor` warning for `nodes` without `per-node-counters` | Read `needsPerNodeCountersWarning` & `verifyVPPWarnings` (`register_telemetry.go`), `checkStatsPerNodeCounters` (`runtime_stats_doctor.go`); `TestVerifyWarnsNodesWithoutPerNodeCounters` & `TestDoctorPerNodeCountersWarning` PASS; `vpp-telemetry-groups.ci` PASS |
| AC-4 | Isolated single-group failure sets `ze_vpp_stats_group_up=0`, clears series, keeps other groups updating and `ze_vpp_stats_up=1` | Read `statsPoller.poll` (`telemetry.go`) & `probeInitialGroups` (`runtime_stats.go`); `TestPollGroupFailureIsolated` & `TestVPPRuntimeStatsFailureIsVisibleBeforeReadiness` PASS; `vpp-telemetry-groups.ci` 80/80 PASS |
| AC-5 | `per-node-counters true` emits `per-node-counters on` and restarts managed VPP; `false`/omitted byte-identical | Read `GenerateStartupConf` (`startupconf.go`); `TestStartupConfPerNodeCounters` PASS; live VPP v26.06 restarted `pid 122 -> 353`, wrote `per-node-counters on`, populated non-zero `ze_vpp_node_{calls,vectors,clocks}` |
| AC-6 | `/err/<node>/<reason>` summed across threads into `ze_vpp_error_count_total{node,reason}` (`GaugeVec`) and updates on Poll 2+ | Read `updateErrorMetrics` (`telemetry.go`), `updateStatOnIndex` (`statsclient.go`), `resolveSymlink` (`statseg_v2.go`); `TestStatSegmentV2UpdateDirSymlink` & `TestErrorGroupMetricsAndReset` PASS; live VPP v26.06 updated `null-node`/`blackholed packets` 0 -> 10 |
| AC-7 | Explicit `vpp stats` refused when `vpp enabled false` with `*opererr.Error` fix `set vpp enabled true` | Read `VPPSettings.Validate` & `parseStats` (`config.go`); `TestValidateRefusesStatsWhenVPPDisabled` PASS; `vpp-telemetry-groups.ci` PASS |
| AC-8 | Unified `show vpp`, `show vpp \| telemetry`, `show vpp telemetry`, `show vpp \| json` across all daemon surfaces | Read `ze-vpp-status-cmd.yang`, `register_show.go`, `show_status.go`; `./le doc yang-contract command-contract` (`ze-vpp:show-vpp \| show > vpp \| ze-vpp-status-cmd`) PASS; `TestShowVPPPayloadContract` PASS; `vpp-telemetry-groups.ci` SSH+REST PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `vpp { enabled true; stats { groups ...; per-node-counters ...; } }` -> `statsPoller` -> `/metrics` | `test/vpp/vpp-telemetry-groups.ci` | Yes (read `.ci`; invokes `le test fixture vpp/vpp-telemetry-groups`; 80/80 stress-repro PASS, 24/24 `./le test vpp -a` PASS) |
| `vpp { enabled false; stats { ... } }` -> `VPPSettings.Validate()` AC-7 refusal | `test/vpp/vpp-telemetry-groups.ci` | Yes (exercised through live daemon config verify in `vpp_telemetry_groups.go` and `TestValidateRefusesStatsWhenVPPDisabled`) |
| `show vpp`, `show vpp \| telemetry`, `show vpp telemetry`, `show vpp \| json` -> `ze-vpp:show-vpp` -> `ApplyPipes` | `test/vpp/vpp-telemetry-groups.ci` | Yes (verified identical structured payloads over live SSH CLI and REST API) |
| Real VPP v26.06 statseg (`per-node-counters` off -> on, hot-reload `workers`, live `/err/` Poll 2+) | `internal/le/test/deployment/vppevidencetelemetry.go` (`telemetry-stat-groups`) | Yes (live Docker VPP v26.06 PASS at `cd01cfa3b5`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Live VPP v26.06 `telemetry-stat-groups` (`cd01cfa3b5`): `per-node-counters` off returned 0 nodes (`nodes` state `empty`, `ze_vpp_stats_up=1`); `per-node-counters true` restarted VPP (`pid 122 -> 353`), wrote `per-node-counters on`, populated non-zero `ze_vpp_node_{calls,vectors,clocks}`, and reported `nodes` state `ok` |
| A-2 | confirmed | `./le test unit pkg vendor-patches` (3 packages PASS) + live VPP v26.06 `telemetry-stat-groups` (`cd01cfa3b5`): non-zero gauge buffer pools, Poll 2+ `/err/` 0 -> 10, and `worker="0"` + `worker="1"` vector rates |
| A-3 | confirmed | `./le doc yang-contract command-contract` (`ze-vpp:show-vpp \| show > vpp \| ze-vpp-status-cmd`) PASS, `TestVPPStatusSchemaOwnsShowVPP` PASS, `TestShowVPPPayloadContract` PASS, live SSH + REST in `test/vpp/vpp-telemetry-groups.ci` 80/80 PASS |
| A-4 | confirmed | `TestVPPStubStatsegRoundTrip` PASS on Linux, `test/vpp/vpp-telemetry-groups.ci` 80/80 stress-repro PASS, `./le test vpp -a` 24/24 PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/guide/vpp.md` (`vpp.stats` leaves, Prometheus groups, `show vpp`) | Checked against `ze-vpp-conf.yang`, `config.go`, `telemetry.go`, `show_status.go`, `register_show.go` (`fa82df86a3`) | Yes |
| `docs/guide/monitoring.md` & `docs/plugin-development/metrics.md` (`ze_vpp_*` catalog & raw cumulative `GaugeVec` rule) | Checked against `newVPPMetrics`, `statGroupRegistry`, `updateErrorMetrics` in `internal/component/vpp/telemetry.go` (`fa82df86a3`) | Yes |
| `docs/research/vpp-deployment-reference.md` (`statseg` grammar, `startsSameVPP` hot-reload, `## Runtime statistics`, 4 live VPP v26.06 `## Facts`) | Checked against `startupconf.go`, `startup_requirements.go`, `runtime_stats.go`, `telemetry.go`, and live `telemetry-stat-groups` output (Commit A) | Yes |
| `docs/architecture/command-ownership.md`, `docs/functional-tests.md`, `docs/contributing/patching-the-standard-library.md` | Checked against `ze-vpp-status-cmd.yang`, `vpp-telemetry-groups.ci`, `govpp_stats_v26_patch_test.go` (`7a6ece3950`, `fa82df86a3`, `2acc3bdcaf`) | Yes |
| Public website pages (`website/labs/index.html`, `website/labs/vpp-dataplane/index.html`) & `features/` / `docs/comparison.md` | Read both website HTML files in full (still accurate, listed under `checked:` in `website/changes/fragments/vpp-telemetry-stat-groups.md`); `grep -rli "ze_vpp\|vpp.*stats\|vpp.*telemetry" features/` returned 0 matches | Yes |
