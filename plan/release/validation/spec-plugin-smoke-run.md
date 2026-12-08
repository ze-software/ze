# Spec: plugin-smoke-run

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P2 |
| Subsystem | daemon |
| Release reason | Release validation: no run today starts every registered plugin on a config that wakes its workers, so a plugin that panics, races or exits once its timers fire can ship with every suite green |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas approved "a smoke run of every plugin: each plugin starts on a realistic
config and runs for a few seconds, and any crash fails the run". It comes from
the smoke step of the BAMA skill set: start every background timer and observer
for a few seconds, and fail on a crash. He also agreed that each plugin carries
its own small config file, and that a check rejects a registered plugin without
one, rather than picking configs out of the existing functional tests. On
2026-11-01 he approved the original design and set the owner rule that every
operator command runs through the daemon on every command surface (MCP, REST,
gRPC, SSH, web) with the same output as the local `ze` command
(`ai/META-DECISIONS.md` and `ai/META-DECISIONS-SITUATIONAL.md`). On
2026-12-07 he instructed rewriting this spec in place to match the current
bus-endpoint syntax and runtime architecture so the `test smoke` feature can be
approved and implemented.

The problem: coverage of plugins by the functional suites is incidental and
recorded nowhere. Many `.ci` files opt in to a `reject=stderr` panic pattern,
no run checks for a crash by default, and several recover sites keep the daemon
running after a panic, so an exit code alone says nothing. Nothing starts each
registered plugin and holds it long enough for its workers to run.

The goal: `./le test smoke run` (and `./le test smoke all`) starts each registered plugin from its own fixture,
holds it a few seconds, stops it, and fails the case on any crash, recovered
panic, race report, startup refusal, unclean exit, or a plugin that never
started. Each forkable plugin runs both in-daemon and as a separate process
through the current bus endpoint syntax (`bus { endpoint <name> { internal
<name>; process separate; } }`), while compiled-in plugins that explicitly
declare `RunsInProcessOnly` run in-daemon and report separate-process as skipped
with that reason. Day to day `./le test smoke run` runs only the cases a change
reaches (or named plugins via repeatable `plugin <name>` keyword-value pairs);
the run of every case (`./le test smoke all`) is release-only and no agent
starts a whole-tree `./le verify` command.

The spec also fixes one open defect it owns: `bridgeCallbackPanicError`
(`pkg/plugin/sdk/sdk_dispatch.go`, owned journal row in
`plan/journal/recovered-panic-loses-its-value.md`) drops the panic value and
stack, and four ad-hoc recover sites outside `taskguard` write no crash record,
so a crash the smoke run catches there could not be debugged from its report.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/plugin-infra.md`, `ai/doors/system-plugins.md`, `ai/doors/bgp-plugins.md`, `ai/doors/le-tooling.md`, `ai/doors/core.md`, `ai/doors/hub-engine.md`, `ai/doors/commands-cli.md` - the doors this work crosses
  → Constraint: a compiled plugin runs in-daemon or in a separate process via `bus { endpoint <name> { internal <name>; process separate; } }` unless its registration declares `RunsInProcessOnly: true`; using `external { run "ze plugin <name>"; }` strips compiled identity and grants
  → Constraint: the engine never enumerates plugins, so the harness enumerates `registry.All()`, never a hand list
  → Constraint: `le` may link `internal/component/plugin/all`; shipped `ze` never imports `internal/le`
  → Constraint: core imports nothing upward; a shared crash-signature declaration read only by `le` stays under `internal/le/test/crashsig`
- [ ] `docs/architecture/testing/runner-architecture.md` - the `.ci` Runner, `StartServerProcess` sole-reaper ownership, port leases, binaries a fixture reaches
  → Decision: every fork takes its process group and cancellation from `plugin.KillGroupOnCancel` and `runner.StartServerProcess`; a case owes a defer, context cancellation and `Pdeathsig`
  → Constraint: a harness command is `le test <name>` with its package at `internal/le/test/<name>`
- [ ] `docs/architecture/testing/verify-freshness-scope.md` - change-set selection and the suite map
  → Decision: the suite map is a recorded artifact (`tmp/ze-suite-map.json`) that only a `ZE_COVER` gating run writes; a suite joins it by being listed in `Gating`, never by an edit to the map
  → Constraint: a verify run publishes its package scope as `ZE_VERIFY_SCOPE_PACKAGES`; `repochanged.Packages` reads it and the full population publishes `./...`
- [ ] `docs/architecture/diagnostics/crash-capture.md` - "Recovered panics"
  → Decision: `taskguard.Task.Contain` logs one ERROR line, increments `ze_task_panics_total` and writes `crash-<time>-recovered.log`; the crash directory comes from `ze.crash.dir`
- [ ] `docs/architecture/diagnostics/production-diagnostics.md` - plugin runtime inspection fields
  → Decision: runtime diagnostic answers use `process-mode` (`internal` or `external`) and `pid`, produced by `pluginProcessMode` and `Process.PID()`; subsystem list rows adopt the same key spelling and values
- [ ] `docs/architecture/plugin/plugin-system.md` - registration fields, `RunsInProcessOnly`, startup phases, the process boundary
  → Constraint: `process separate` executes the running `ze` binary directly with compiled identity intact and refuses `RunsInProcessOnly` registrations
- [ ] `docs/architecture/api/commands.md` - where a command is served (daemon dispatcher, offline fallback, local data) and `system subsystem list`
  → Decision: the started check reads `show system subsystem list | json` through the daemon dispatcher, so it is the same answer MCP, REST, gRPC, SSH and web give; a local-data command (`show plugin list`) cannot answer what is running
  → Constraint: row keys are kebab-case and additive; the existing `name`, `stage`, `running`, `command-count` keys keep their spelling
- [ ] `plan/learned/DESIGN-HISTORY.md` - Plugin system, load-bearing invariants
  → Constraint: any plugin failure aborts the whole startup tier (except optional-dependency boot exclusions); one case per plugin is what lets a failure name the plugin
- [ ] `ai/rules/testing.md`, `ai/rules/goroutine-lifecycle.md`, `ai/rules/commands.md`
  → Constraint: the selftest must go red before the harness that satisfies it exists; no per-event goroutine in the harness; no agent runs `./le verify`

**Key insights:**
- The verdict rests on evidence the product already writes (crash records in `ze.crash.dir`, the exit status, runtime crash signatures), not on a second hand-maintained list of recovered-panic log strings.
- Four recover sites sit outside `taskguard` and write no crash record; moving them onto the crash-record boundary gives one uniform evidence source and fixes the owned journal row.
- `system subsystem list` and `show system subsystem list` already share one builder (`pluginserver.SystemSubsystemListResponse`), and `process.Process` already exposes `PID()` and `IsExternal()`, while `pluginProcessMode` in `internal/component/plugin/server/runtime_inspect.go` already maps `IsExternal()` to `"internal"` / `"external"`. Adding `process-mode` and `pid` to `SystemSubsystemListResponse` aligns subsystem rows with `production-diagnostics.md` without duplicating any helper.
- Replacing the removed `plugin { external { run ... } }` config with `bus { endpoint <name> { internal <name>; process separate; } }` preserves compiled plugin identity and grants, replaces config-root autoload cleanly through `hasConfiguredPlugin`, and honors `Registration.RunsInProcessOnly`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/plugin/registry/registry.go` - `All` and `Names` enumerate registrations; `Register` refuses a nil `RunEngine`; `PluginsForConfigPaths` selects plugins whose `ConfigRoots` the config holds; `Registration.RunsInProcessOnly` and `RunsInProcessOnly(name)` declare compiled-in plugins that work only in-daemon (`bgp-epe`, `bgp-ls-export`, `l2tp` pool, `fakeinprocess`, `flowspecdisconnect`)
- [ ] `internal/component/plugin/types.go` - `PluginConfig` carries `CompiledPlugin`, `SeparateProcess`, `Run`, and predicates `CompiledIdentity`, `RunsInDaemon`, `RunsSeparateProcess`, `RunsExternalProgram`, `RunsForked`
- [ ] `internal/component/plugin/yang/ze-plugin-conf.yang` (rev `2026-11-24`) - `container bus` with `list endpoint` replaces the removed `container plugin`; a compiled plugin runs via `internal <reg>` with `process in-daemon` (default) or `process separate`; `external { run ...; }` is for foreign programs with no compiled identity or grants
- [ ] `internal/component/plugin/server/startup_autoload.go`, `server.go`, `startup.go` - `getConfigPathAutoLoaded` and `resolveAutoLoadWithReasons` skip any plugin matched by `Server.hasConfiguredPlugin` (which checks both `CompiledIdentity()` and `Name`), so an explicit `bus { endpoint ... { internal <name>; process separate; } }` replaces autoload without starting two copies
- [ ] `internal/component/plugin/process/process.go`, `host_inspect.go` - `StartWithContext` branches to `startInternal`, `startSeparateProcess` (`buildSeparateProcessCmd` refuses `RunsInProcessOnly` and execs `os.Executable()` with `plugin <registryName>`), or `startExternal`; `startChildCmd` passes `inheritedEnvironment` (`env.ShellSafe` over daemon env, forwarding `ZE_CRASH_DIR`) and stores `pid` and `isExternal`; `PID()` and `IsExternal()` already exist on `Process`; `startInternal` wraps the runner goroutine in `taskguard` (`panic_guard.go`)
- [ ] `internal/core/taskguard/guard.go`, `internal/core/crashlog/crashlog.go`, `persist.go` - `Task.Contain` writes `crash-<time>-recovered.log` via `crashlog.RecordRecoveredPanic`, logs one ERROR line, and increments `ze_task_panics_total`; `crashlog.Init` (called first by `dispatchMain` in `cmd/ze/dispatch.go`) reads `ze.crash.dir` and arms `.pending/` for every `ze` process, separate-process `ze plugin <name>` included
- [ ] `internal/component/plugin/process/delivery.go` - `safeBridgeCall` and `safeDeliverBatch` recover and log with stack and `diagnostic.CodeDoctorPluginPanic`, but write no crash record
- [ ] `internal/component/plugin/server/engine_event.go` - `engineEventSubscribers.invokeHandler` recovers, logs without stack, calls `recordHandlerPanic`, and writes no crash record
- [ ] `pkg/plugin/sdk/sdk_dispatch.go` - `handleBridgeCallback` and `handleBridgeExecuteCommand` recover and call `bridgeCallbackPanicError(r)`, which ignores `r`, logs nothing, captures no stack, and writes no crash record
- [ ] `pkg/plugin/sdk/sdk_source_policy.go` - `sourcePolicyWorker.call` keeps the panic value in the returned error, captures no stack, logs nothing, and writes no crash record
- [ ] `internal/component/plugin/server/system.go`, `runtime_inspect.go`, `internal/component/cmd/show/system.go` - `handleSystemSubsystemList` and `handleShowSystemSubsystemList` both delegate to `SystemSubsystemListResponse`, which emits `name`, `stage`, `running`, `command-count` without `process-mode` or `pid`; `pluginProcessMode` in `runtime_inspect.go` already returns `"internal"` or `"external"` from `proc.IsExternal()`
- [ ] `internal/core/ipc/yang/ze-system-cmd.yang`, `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` - declare `system subsystem list` (`ze-plugin:system-subsystem-list`) and `show system subsystem list` (`ze-cmd:show-system-subsystem-list`)
- [ ] `internal/component/plugin/startup_coordinator.go`, `internal/component/plugin/sysproc.go`, `internal/test/runner/runner_exec_util.go` - `StartupCoordinator.PluginFailed` aborts the tier on first failure; `KillGroupOnCancel` sets process-group cleanup; `childEnv` sets `GOTRACEBACK=all`
- [ ] `internal/le/test/functional/suites.go`, `suitemap.go`, `binaries.go` - `Suites` and `Gating` register functional suites; `selectSuites` calls `repochanged.Packages` and `recorded.suitesFor`; `daemonBuildCommands` builds `ze` with `ze_core ze_distro ze_setup zetest` and feature tags, `-cover` under `ZE_COVER`, no `-race`
- [ ] `internal/le/test/stressrepro/run.go` - declares unexported `crashSignatures` (8 stderr crash substrings)
- [ ] `internal/le/repo/changed/scope.go` - `repochanged.Packages` reads `ZE_VERIFY_SCOPE_PACKAGES` when set, else computes changed packages from working tree + anchor
- [ ] `internal/le/repo/inventory/plugins.go` - `pluginPackageDir` was removed and replaced by `DeclaredPlugins(root)` over committed `HEAD` (which does not include uncommitted working-tree plugins or `RunsInProcessOnly`)
- [ ] `cmd/ze/plugins_zetest.go`, `internal/test/plugins/all/all.go` - test-only plugins linked under `zetest` (24 entries today, no `fakecrash`)
- [ ] `internal/component/plugin/yang/ze-plugin-show-cmd.yang`, `internal/component/plugin/register.go` - `show plugin list` is a `MustRegisterLocalData` command reporting compiled registrations, not running daemon processes

**Behavior to preserve:**
- Fail-closed startup: one plugin failure still aborts the startup tier (outside optional-dependency boot exclusions)
- Every existing functional suite, `Gating` order, and suite-map recording semantics
- The `crash-*` file names, rotation, and `show crashes` output
- `rpc.ErrBridgeFailed` stays the sentinel wrapped by `bridgeCallbackPanicError`, so `errors.Is` callers keep working
- Existing `system subsystem list` and `show system subsystem list` response envelope (`subsystems`, `count`) and existing row keys (`name`, `stage`, `running`, `command-count`) remain unchanged
- `Registration.RunsInProcessOnly` continues to refuse `process separate` at config validation and process start

**Behavior to change:**
- `bridgeCallbackPanicError` keeps the panic value in the returned error (still wrapping `rpc.ErrBridgeFailed`), logs the stack, and writes a recovered-panic crash record
- `sourcePolicyWorker.call`, `safeBridgeCall`, `safeDeliverBatch`, and `engineEventSubscribers.invokeHandler` record recovered panics through the `crashlog` / `taskguard` boundary with value and stack (D-3)
- `crashSignatures` moves to one shared package (`internal/le/test/crashsig`) read by both `stressrepro` and `smoke`
- `SystemSubsystemListResponse` adds `process-mode` (`internal` or `external`, via `pluginProcessMode`) and, when forked (`pid > 0`), `pid`, updating both `system subsystem list` and `show system subsystem list` from the one shared builder (D-4)
- New `./le test smoke` command, `smoke` entry in `Suites` and `Gating`, `fakecrash` selftest plugin under `zetest`, and one `testdata/smoke.ci` fixture per registered shipped plugin

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Plugin registry enumeration & in-process declaration | `internal/component/plugin/registry/registry.go` `All`, `Names`, `RunsInProcessOnly` | Lists every compiled registration `le` linked via `plugin/all` and reports whether a plugin declares `RunsInProcessOnly` | Extends: drives the smoke population, fixture check, and in-daemon-only mode selection from `le`'s link of `plugin/all`, never a hand list |
| Plugin package directory resolution | `runtime.FuncForPC` on `Registration.RunEngine` (and `internal/le/repo/inventory` `DeclaredPlugins` for committed inventory) | `RunEngine` is required non-nil by `registry.Register`; its PC maps directly to the plugin's Go source directory in the live working tree | Extends: locates `<package>/testdata/smoke.ci` from `reg.RunEngine` without adding a `SourceDir` field to `Registration` and without missing uncommitted plugins in the working tree |
| Bus endpoints & config-root autoload | `internal/component/plugin/yang/ze-plugin-conf.yang` `bus > endpoint` (`internal`, `process in-daemon\|separate`); `startup_autoload.go` `getConfigPathAutoLoaded`; `server.go` `hasConfiguredPlugin` | Starts plugins via config-root autoload or explicit `bus` endpoints; an explicit endpoint for a compiled identity suppresses duplicate autoload | Extends: fixtures start their plugin as an operator does; separate-process mode injects `bus { endpoint <name> { internal <name>; process separate; } }`, preserving compiled identity and grants with no smoke-only start path |
| `.ci` Runner & process ownership | `internal/test/runner` `Runner.runTest`, `StartServerProcess`, `childEnv`, `await=stderr`, `reject=stderr`, port leases, `option=needs-linux`, background `le mock` steps | Runs one daemon per `.ci` with sole-reaper ownership, process groups (`plugin.KillGroupOnCancel`), port leases, and stderr/exit checks | Extends: each fixture is a `.ci` executed by the Runner (D-1); the smoke harness adds registry discovery, mode injection, running-set verification, hold window, and crash-record verdict rather than a second runner |
| Recovered-panic boundary | `internal/core/taskguard` `Task.Contain`; `internal/core/crashlog` `RecordRecoveredPanic`, `ze.crash.dir` | Logs, counts, and writes `crash-*-recovered.log`; runtime crash output is armed in `.pending/` on `crashlog.Init` | Extends: each smoke case gets its own `ze.crash.dir`, and any crash record there fails the case; this is the unified verdict source |
| Ad-hoc recover sites | `process/delivery.go` `safeBridgeCall`, `safeDeliverBatch`; `server/engine_event.go` `invokeHandler`; `sdk_dispatch.go` `handleBridgeCallback`, `handleBridgeExecuteCommand`; `sdk_source_policy.go` `sourcePolicyWorker.call` | Recover without writing a crash record; `bridgeCallbackPanicError` drops both value and stack | Extends: routes each site onto the `crashlog` / `taskguard` boundary (D-3) so every recovered panic produces one uniform crash record and preserves value and stack |
| Crash signatures | `internal/le/test/stressrepro/run.go` `crashSignatures` | Declares the 8 stderr crash substrings stress-repro treats as a crash | Extends: extracts to `internal/le/test/crashsig` so `stressrepro` and `smoke` share one declaration |
| Running-set command & process inspection | `internal/component/plugin/server/system.go` `SystemSubsystemListResponse`; `cmd/show/system.go` `handleShowSystemSubsystemList`; `server/runtime_inspect.go` `pluginProcessMode`; `process/host_inspect.go` `PID`, `IsExternal` | Both subsystem-list commands already share `SystemSubsystemListResponse`; `Process.PID()`, `Process.IsExternal()`, and `pluginProcessMode` already exist for `\| plugin <name>` inspection (`process-mode`, `pid`) | Extends (D-4): adds `process-mode` (from `pluginProcessMode`) and `pid` (from `Process.PID()` when forked) to `SystemSubsystemListResponse`; the smoke harness reads this daemon command alone to judge started and forked |
| Functional suites & suite map | `internal/le/test/functional/suites.go` `Suites`, `Gating`; `suitemap.go` `selectSuites`, `suitesFor` | Selects suites from change-set reach via recorded `tmp/ze-suite-map.json` | Extends: adds `smoke` to `Suites` and `Gating`; the map learns its reach on the next `ZE_COVER` run |
| Change-set package selector | `internal/le/repo/changed/scope.go` `Packages` (`ZE_VERIFY_SCOPE_PACKAGES` or working-tree diff) | Returns the changed package set from published verify scope or local diff | Extends: `./le test smoke run` with no `plugin` argument selects plugins whose dependency closure intersects `repochanged.Packages` |
| Test-only plugins | `cmd/ze/plugins_zetest.go`, `internal/test/plugins/all` | Links fake plugins into the DUT under `zetest`, keeping them out of shipped `plugin/all` | Extends: `internal/test/plugins/fakecrash` lives here for `./le test smoke selftest` |
| Gate selftest pattern | `./le test weakened selftest` | Proves a gate refuses every failure class it claims to detect | Extends: `./le test smoke selftest` proves every smoke failure mode goes red and clean mode passes |
| Stand-in servers | `internal/le/mock/*` (`rtr`, `radius`, `tacacs`, `syslog`, `irr`, ...) | Mock peers started as background steps in `.ci` tests | Extends: fixtures for plugins that require a peer start the needed mock on loopback |
| External engine harness | `./le mock plugin-external <name>` | Runs one engine through raw TLS connect-back with no daemon config | Does not apply: separate-process mode runs through `bus { endpoint ... { internal <name>; process separate; } }` so real config parsing, fork, token auth, and lifecycle run |
| Compiled-plugin catalog | `show plugin list` (`command.MustRegisterLocalData`) | Lists compiled registrations from `init()` | Does not apply: answers compiled registrations, not running daemon processes |
| Doctor checks | `ze doctor`, `internal/component/plugin/doctor` | Readiness probes on config and running state | Does not apply: starts no plugins; doctor checks can read the new subsystem-list fields later |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC)." | agrees | Every forkable plugin runs both in-daemon and in a separate process; `RunsInProcessOnly` plugins are skipped in separate-process mode with that explicit reason. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Smoke fixtures and harness do not alter VPP/kernel commit refusal rules. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Smoke harness does not alter data-plane mismatch verdicts. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | No YANG backend annotations or VPP firewall rules are changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Fixtures use `kernel` / `vpp` selectors; no legacy selector names are introduced. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | No BGP session or export-chain next-hop surface is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No policy-chain next-hop authoring syntax is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | No BGP built-in engine filter step is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | No BGP export-chain folding behavior is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | No policy statement next-hop handling is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | No route-origination next-hop handling is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | No implied-filter seam or display is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Smoke harness does not alter daemon startup policy; fixtures provide valid configs and a refusal fails the smoke case. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | No start-time data-plane mismatch handling is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Essential-service boot-holding behavior is preserved untouched. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Mandatory-plugin boot behavior is untouched; smoke fixtures check each plugin reaches `Running`. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | No BGP reactor locking or peer-list publication is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | No BGP peer failure reporting is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No BGP neighbour reload retry behavior is changed. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Any firewall smoke fixture uses leaf-list address syntax. |
| `docs/architecture/core-design.md` | Design decisions | derived from declared subsystems | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No MPLS or sysrib data path is changed. |
| `docs/contributing/running-commands.md` | Design decisions | derived from declared subsystems | "Every Go command le starts, a test run included, keeps its temp dirs in one directory on the drive that holds the per-user cache: `<cache home>/zt`" | agrees | `le test smoke` launches Go builds through the shared `le` toolchain helpers so `GOTMPDIR` stays in `<cache home>/zt`. |
| `docs/contributing/running-commands.md` | Design decisions | derived from declared subsystems | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry, whatever the budget, is 90 minutes." | agrees | Smoke harness does not alter cache trim or scratch clean age floors. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from declared subsystems | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | No engine op is added; separate-process smoke cases use `bus { endpoint <name> { internal <name>; process separate; } }` so compiled identity and filter profiles apply normally. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from declared subsystems | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Adding crash-record capture to `safeDeliverBatch` preserves lossless queue delivery semantics. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from declared subsystems | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`" | agrees | Optional-dependency boot handling is untouched; smoke fixtures explicitly select or configure the plugin under test so a startup failure fails the case. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived from declared subsystems | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No `AllowsASSetOrigination` grant or launch-command privilege table is changed or exposed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "An install of Ze that is not a package lives under /usr/local" | agrees | No installation layout or launcher path is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another" | agrees | No version selection mechanism is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No systemd unit generation is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "Old versions are kept: installing a version removes no other." | agrees | No version install/uninstall behavior is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "The version commands take the spelling the CLI grammar requires" | agrees | No version command spelling is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | No tarball or installer artifact is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "Ze does not require root to run. It runs as the ze user" | agrees | Smoke runs execute unprivileged (Linux-only fixtures requiring privileges/kernel features use `option=needs-linux`). |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "A first-release version directory holds ze alone" | agrees | No release version directory packaging is changed. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived from declared subsystems | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No systemd pre-step or capability grant is changed. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived from declared subsystems | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Smoke harness validates and starts fixtures through `ze` and never starts an external program's run loop during offline parsing. |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | `show system subsystem list` and `system subsystem list` keep their paths and rely on `\| json` / `\| table` pipes. |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "A pipe operation works on the answer of the command before it." | agrees | `SystemSubsystemListResponse` returns structured `plugin.Map` data so every generic pipe operation works on the extended rows. |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | No BGP graceful-restart marker storage is changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "a list holding a single object renders vertically as key-value rows instead of horizontal columns" | agrees | Adding `process-mode` and `pid` preserves the structured JSON shape while letting the shared table/text renderer format rows normally. |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | No BGP peer command or pipe filter is changed. |
| `docs/architecture/api/commands.md` | Design decisions | derived from declared subsystems | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing" | agrees | No interface mutation command is added. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No ExaBGP route-refresh handling is changed. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP neighbor inspection format is changed. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | Smoke fixtures follow the bus endpoint model and never reference a removed bridge config section. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | No ExaBGP migration or RIB bus-switch behavior is changed. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived from declared subsystems | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5" | agrees | No ExaBGP wrapper wire encoding is changed. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived from declared subsystems | "The RIB owes no order between different prefixes it sends together" | agrees | Smoke fixtures do not assert cross-prefix wire order. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | No implied-config formatting is changed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "Everything on the bus is a participant named by its configuration path." | agrees | Separate-process smoke cases declare `bus { endpoint <name> { internal <name>; process separate; } }`, keeping participant paths and registered defaults intact. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | No bus `send > to` semantics are changed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "A `receive > from` list limits who may address a participant." | agrees | No bus `receive > from` semantics are changed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | No bus allow-list enforcement is changed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | No bus filter compilation is changed. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | No bus arbitration is introduced. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "One display shows every registered default beside what the operator wrote" | agrees | No implied-display mechanism is duplicated or altered. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | Any gNMI smoke fixture binds loopback or uses TLS, respecting this rule. |
| `docs/architecture/api/architecture.md` | Design decisions | derived from declared subsystems | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | No BGP route-distribution switch is changed. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Any Looking Glass smoke fixture configures `auth-mode` explicitly. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No Looking Glass auth mechanism is changed. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No Looking Glass API auth gating is changed. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | `show system subsystem list` stays behind existing command RBAC authorization. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | No web UI redirect behavior is changed. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret` on every surface" | agrees | Smoke fixtures use `secret` rather than retired `token`/`bearer` leaves. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Looking Glass smoke fixture may use `open` mode on loopback. |
| `docs/architecture/web-interface.md` | Design decisions | derived from declared subsystems | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API transport rule is changed. |
| `docs/architecture/fleet-config.md` | Design decisions | derived from declared subsystems | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | No fleet managed-listener certificate reload is changed. |
| `docs/architecture/fleet-config.md` | Design decisions | derived from declared subsystems | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | No fleet web config rollout behavior is changed. |
| `docs/architecture/route-selection.md` | Design decisions | derived from declared subsystems | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | BGP RIB smoke fixture preserves automatic `connected` dependency loading. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "The short form at the edge of the tree is a screen display only." | agrees | Smoke fixtures use full YANG block syntax and do not alter config printing. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer behavior is changed. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A validation hint whose line is the line that opens a context" | agrees | No editor validation-hint rendering is changed. |
| `docs/architecture/config/syntax.md` | Design decisions | derived from declared subsystems | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No config list-key deactivation rule is changed. |
| `docs/features/interfaces.md` | Design decisions | derived from declared subsystems | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | No `ze init` device-claiming behavior is changed. |
| `docs/features/interfaces.md` | Design decisions | derived from declared subsystems | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`." | agrees | No `ze init --confirm` prompt handling is changed. |
| `docs/features/interfaces.md` | Design decisions | derived from declared subsystems | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` mutation command" | agrees | No interface mutation command is added. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Editing `ze-system-cmd.yang` and `ze-cli-show-cmd.yang` updates the YANG inputs checked by the precompiled schema hash. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | No generated YANG cache file is committed. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived from declared subsystems | "The interactive CLI and config editor follow shell key conventions" | agrees | No interactive CLI keybinding is changed. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived from declared subsystems | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | `le test smoke` accepts only fixed action verbs (`run`, `all`, `check`, `selftest`) after the shared prefix; plugin names are introduced by the repeatable keyword parameter `plugin <name>` under `run` (`./le test smoke run plugin <name>`), satisfying `leaction.New` and `./le cli grammar`. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived from declared subsystems | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | Smoke fixtures for `bgp-epe` and `bgp-ls-export` use `bgp epe` and `bgp ls-export`. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived from declared subsystems | "After the configured offline grace period from declaration" | agrees | No fleet alarm timer behavior is changed. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No Looking Glass TLS policy is changed. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No listener TLS material precedence is changed. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "A certificate that cannot be presented never stops ze from starting." | agrees | No TLS startup behavior is changed. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived from declared subsystems | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | No RFC 8522 API listener behavior is changed. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived from declared subsystems | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No BGP route-refusal accounting is changed. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test smoke` accepts only fixed action verbs in token position 3 (bare `./le test smoke` prints action help):
  - `./le test smoke run` — runs change-set selected plugins, or explicit named plugins via repeatable keyword parameter `plugin <name>` (`./le test smoke run plugin <name>`), with `ValueSource` completing registered names from `registry.All()`
  - `./le test smoke all` — runs every registered shipped plugin plus the combined case (release/CI full run)
  - `./le test smoke check` — checks every registered shipped plugin has `<package>/testdata/smoke.ci` or a valid non-empty opt-out
  - `./le test smoke selftest` — runs `fakecrash` through every failure class and clean mode
- From a gating run: `Suites` / `Gating` starts `smoke` (`le test smoke run`), which reads `ZE_VERIFY_SCOPE_PACKAGES` through `repochanged.Packages`
- Operator and remote API callers: `show system subsystem list` and `system subsystem list` through the shared daemon dispatcher (CLI, SSH, web, REST, gRPC, MCP)

### Transformation Path
1. Population: `le` enumerates `registry.All()` from its link of `internal/component/plugin/all`, resolves each registration's package directory from `reg.RunEngine`, reads `registry.RunsInProcessOnly(reg.Name)`, and locates `<package>/testdata/smoke.ci`.
2. Selection: `run` with one or more `plugin <name>` arguments looks up each name strictly in `registry.All()` (never treated as paths); `all` selects every shipped plugin; `run` with no `plugin` argument calls `repochanged.Packages` (which honors `ZE_VERIFY_SCOPE_PACKAGES` when set, else local working-tree diff). A plugin is selected when any changed package appears in its package's `go list -deps` closure under the DUT build tags, or when any changed package lies under `internal/component/plugin/` or `cmd/ze` (which selects every plugin), or when the published scope is `./...`.
3. Build: once per run, builds one `ze` binary into the session scratch directory with the DUT build tags (`ze_core ze_distro ze_setup zetest` plus feature tags) and `-race` (`CGO_ENABLED=1` for the race-enabled test binary only).
4. Per case, per mode (in-daemon first, then separate-process unless `RunsInProcessOnly` is true): creates an isolated per-case scratch directory and a private `ze.crash.dir` under it; for separate-process mode injects `bus { endpoint <name> { internal <name>; process separate; } }` into the fixture config; runs the fixture through `internal/test/runner`; polls `show system subsystem list | json` via `ze cli -c` through the daemon dispatcher until the plugin's row shows `stage == "Running"`, `running == true`, and matching `process-mode` (`"internal"` with no `pid` in-daemon; `"external"` with live `pid > 0` in separate-process mode), or the startup deadline expires; holds for the configured hold duration (default a few seconds, overridable within bounds); queries `show system subsystem list | json` again (disappearance fails AC-9); sends SIGTERM and waits for clean exit 0 within the stop deadline.
5. Verdict per case: inspects the per-case `ze.crash.dir` for any crash record, stderr for any signature in `internal/le/test/crashsig` (`panic:`, `DATA RACE`, `fatal error:`, etc.), startup refusal (`PluginFailed`), running-set check failure, mid-hold exit, or unclean/timed-out stop; reports the plugin, mode, failure class, and evidence path.
6. Combined case: in an `all` or `./...` run only, merges every combinable selected fixture config into one daemon case (D-5).
7. Output: renders through the shared `Display` and failure index so CI and operators read one consistent report.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `le` to `ze` | Fork of the race-built `ze` via `internal/test/runner` (`StartServerProcess`, `KillGroupOnCancel`, `childEnv` with `GOTRACEBACK=all` and per-case `ZE_CRASH_DIR`) | No |
| Engine to plugin (in-daemon) | In-memory `net.Pipe` and `rpc.DirectBridge` via `startInternal` | No |
| Engine to plugin (separate-process) | `bus { endpoint <name> { internal <name>; process separate; } }` execing `os.Executable()` (`ze plugin <name>`) with TLS connect-back and inherited `ZE_CRASH_DIR` | No |
| Daemon to harness evidence | Exit code, stderr (checked against `crashsig`), and per-case `ze.crash.dir` crash files | No |
| Harness and remote operators to daemon | `show system subsystem list \| json` and `system subsystem list \| json` through the daemon dispatcher (shared by CLI, SSH, web, REST, gRPC, MCP) | No |

### Changed-Wire Census

**Search evidence:** Searched the full repository (Go, YANG, `.ci`, embedded Python/shell scripts, docs) using `git grep -n -E 'system[ -]subsystem[ -]list|SystemSubsystemListResponse|fieldSubsystems|keySubsystems'` and `git grep -n -E 'bridgeCallbackPanicError|ErrBridgeFailed'` and `git grep -n 'process-mode'`. Positive controls: `internal/component/plugin/server/system.go` (`SystemSubsystemListResponse`) and `test/plugin/plugin-runtime-inspect.ci` (embedded Python `cli_json("show system subsystem list")`) for subsystem list rows; `pkg/plugin/sdk/sdk_dispatch.go` (`bridgeCallbackPanicError`) and `internal/component/plugin/server/startup_removal.go` (`errors.Is(err, rpc.ErrBridgeFailed)`) for bridge panic errors.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `system subsystem list` / `show system subsystem list` JSON rows | writer | `internal/component/plugin/server/system.go` `SystemSubsystemListResponse` (shared by `handleSystemSubsystemList` and `internal/component/cmd/show/system.go` `handleShowSystemSubsystemList`) | `git grep SystemSubsystemListResponse` — single producer emitting `subsystems` slice of `{name, stage, running, command-count}` | Change (additive): add `process-mode` (`internal` or `external` via `pluginProcessMode`) on every row and `pid` (positive int via `Process.PID()`) when forked; preserve all existing keys and top-level envelope (`subsystems`, `count`) |
| `system subsystem list` / `show system subsystem list` JSON rows | reader | `internal/le/interoplab/bgp/check_import_policy_placement.go` (`query("system subsystem list")`) and `check_import_policy_placement_test.go` | `git grep` — unmarshals `subsystems` rows reading `name`, `running`, `stage`, `command-count` | Preserve: additive JSON keys (`process-mode`, `pid`) are ignored by struct/map readers that read existing keys |
| `system subsystem list` / `show system subsystem list` JSON rows | reader | `internal/test/fixture/` (`misc_fixture_vpp.go`, `plugin_fixture_15_system.go`, `register_stop_fence.go`, `sysrib_execution_fixture.go`, `sysrib_producer_daemon_fixture.go`, `ui_fixture_cli_verb_daemon_dispatch.go`) | `git grep` — dispatches command and checks status or presence of named subsystem | Preserve: additive keys keep every existing check valid |
| `system subsystem list` / `show system subsystem list` JSON rows | reader | Embedded Python in `test/plugin/plugin-runtime-inspect.ci` (`cli_json("show system subsystem list")`) and `.ci` suites (`test/plugin/subsystem-list.ci`, `bmp-locrib-external-refuses.ci`, `perf-route-path-dut.ci`, `test/reload/*.ci`, `test/ui/cli-transcript-redacts-credential.ci`) | `git grep` — parses JSON output or checks `name` / `running` substring | Preserve: additive keys (`process-mode`, `pid`) do not alter existing keys or match behavior |
| `system subsystem list` / `show system subsystem list` JSON rows | reader | External API clients (CLI, SSH, web, REST, gRPC, MCP) and new smoke harness (`internal/le/test/smoke`) + `test/plugin/subsystem-list-mode.ci` | Command dispatcher serves `SystemSubsystemListResponse` on every surface; `production-diagnostics.md` already standardizes `process-mode` and `pid` | Change/extend: smoke harness and `subsystem-list-mode.ci` assert `process-mode` and `pid`; existing external clients continue reading unchanged keys |
| Bridge callback panic error (`rpc.ErrBridgeFailed`) | writer | `pkg/plugin/sdk/sdk_dispatch.go` `bridgeCallbackPanicError` (called from `handleBridgeCallback` and `handleBridgeExecuteCommand`) | `git grep bridgeCallbackPanicError` — returns `fmt.Errorf("%w: bridge callback panic", rpc.ErrBridgeFailed)` dropping the recovered value | Change: include formatted panic value in error string while preserving `%w` wrapping of `rpc.ErrBridgeFailed`, log stack, and record recovered panic via crash boundary |
| Bridge callback panic error (`rpc.ErrBridgeFailed`) | reader | `internal/component/plugin/server/startup_removal.go` (`errors.Is(err, rpc.ErrBridgeFailed)`), `pkg/plugin/sdk/sdk_test.go`, `internal/component/plugin/server/dispatch_native_closed_output_test.go`, `internal/component/sysrib/route_view_runtime_stop_race_test.go`, and third-party Go plugins using `pkg/plugin/sdk` | `git grep ErrBridgeFailed` — callers match sentinel via `errors.Is`, never exact string equality | Preserve: `errors.Is(err, rpc.ErrBridgeFailed)` remains true; panic value is appended for diagnosis without adding secret data |

### Integration Points
- `internal/le/test/functional` `Suites` and `Gating` - one new `smoke` entry
- `internal/le/register.go` - one blank import for `internal/le/test/smoke`
- `internal/test/runner` - executes each `.ci` fixture with sole-reaper process ownership; the smoke harness adds discovery, separate-process endpoint injection, running-set verification, hold window, and crash-record verdict
- `internal/le/test/crashsig` - shared crash-signature list consumed by `internal/le/test/stressrepro` and `internal/le/test/smoke`
- `internal/core/crashlog` and `internal/core/taskguard` - per-case `ze.crash.dir` and unified recovered-panic recording for the four ad-hoc recover sites and SDK bridge panics
- `internal/component/plugin/server` `SystemSubsystemListResponse` and `pluginProcessMode` - adds `process-mode` and `pid` once for both `system subsystem list` and `show system subsystem list`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes, by design | Plugins start through config-root autoload or `bus { endpoint ... { internal <name>; process separate; } }`, as operators configure them; started checks read `show system subsystem list` through the daemon dispatcher |
| No unintended coupling (components stay isolated) | Yes, by design | New tooling stays in `internal/le/test/smoke`, `internal/le/test/crashsig`, and `zetest`-only `internal/test/plugins/fakecrash`; product changes are confined to recover sites and two additive fields on `SystemSubsystemListResponse`; shipped `ze` imports nothing from `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes, by design | Reuses `.ci` Runner, `taskguard`/`crashlog`, shared `crashsig`, `repochanged.Packages`, `SystemSubsystemListResponse`, `Process.PID()`, `Process.IsExternal()`, and `pluginProcessMode` |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Tooling and control-plane diagnostics only; no packet or wire hot path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes, by design | `le test smoke` registers via `leroot.Register`; a new shipped plugin adds only its own `testdata/smoke.ci` fixture and registers via `registry.Register` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes, by design | Case population derives from `registry.All()` and `registry.RunsInProcessOnly`; `suites.go`, `suitemap.go`, and `inventory/plugins.go` were searched and no plugin name is added to any harness list (only the suite name `smoke` joins `Suites` and `Gating`, which is the existing suite registry) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A separate-process `ze plugin <name>` inherits `ze.crash.dir` (`ZE_CRASH_DIR`) from the daemon's environment | Verified at source: `startChildCmd` (`internal/component/plugin/process/process.go`) passes `inheritedEnvironment` (`env.ShellSafe` over `os.Environ()`) and `dispatchMain` runs `crashlog.Init` first | Forked crashes would land elsewhere and the smoke harness would miss them | `./le test smoke selftest` mode-b (external) wrote `BUG: fakecrash mode-b recovered callback panic` into the case's `ze.crash.dir` | confirmed |
| A-2 | Compiled-in plugins with `RunsInProcessOnly == false` can start via `bus { endpoint <name> { internal <name>; process separate; } }`, while plugins declaring `RunsInProcessOnly == true` are intentionally refused by `ValidateBusConfig` and `buildSeparateProcessCmd` | `internal/component/plugin/process/process.go` (`buildSeparateProcessCmd`), `internal/component/config/bus_validate.go`, `plan/post-release/engineering/spec-system-plugins-in-process-only.md` | Plugins that fail forked without declaring `RunsInProcessOnly` will fail their separate-process smoke case as real defects (until fixed or declared under `spec-system-plugins-in-process-only.md`) | `selftest` clean (external) and named runs (`bgp-hostname`, `bgp-rib`, `sysctl`, `rib`, `static`, `ddos-flowspec`) passed in both modes; `anomaly-detect` and `geodns` surfaced honestly per C-1(a) | confirmed |
| A-3 | Injecting `bus { endpoint <name> { internal <name>; process separate; } }` for a plugin whose config root would autoload it replaces the autoload rather than starting two copies | Verified at source: `getConfigPathAutoLoaded` (`startup_autoload.go`) skips names matched by `Server.hasConfiguredPlugin` (`server.go`), which matches `CompiledIdentity()` and `Name` | Two copies start and conflict on the same roots | `TestAutoloadSkippedWhenSeparateEndpointConfigured` (`internal/component/plugin/server/autoload_separate_test.go`) and separate-process smoke runs passed | confirmed |
| A-4 | `le`'s link of `internal/component/plugin/all` registers the shipped population and no `zetest` plugin | `ai/doors/le-tooling.md`; `cmd/ze/plugins_zetest.go` is gated by `//go:build zetest` and `le` builds without `zetest` | Test-only plugins would demand smoke fixtures or shipped plugins would be missing | `./le test smoke check` checked all 97 registered shipped plugins (`exit 0`) and excluded `zetest` plugins | confirmed |
| A-5 | A few seconds wake most plugin workers when each fixture configures the shortest timers the YANG allows | Owner's words: "runs for a few seconds" | A worker whose period exceeds the hold never runs | All 97 fixtures configure shortest YANG timers and name woken workers; `TestRepositoryConfigsValidate` and representative live runs passed | confirmed |
| A-6 | Every daemon-started plugin (both in-daemon and separate-process) appears in `ProcessManager().AllProcesses()` and therefore in `show system subsystem list` | `StartWithContext` (`process.go`) runs in-daemon and separate-process inside the same `Process` type tracked by `ProcessManager` | In-daemon plugins would be missing from `show system subsystem list` and every in-daemon case would fail AC-5 | `test/plugin/subsystem-list-mode.ci` (`1/1 PASS`), `selftest` clean (internal and external), and representative smoke runs verified every row | confirmed |
| A-7 | `pkg/plugin/sdk` importing `internal/core/crashlog` or `internal/core/taskguard` satisfies `./le arch tier check` and introduces no import cycle | `pkg/plugin/sdk` already imports `internal/core/{env,flightrec,metrics,opererr,privilege,selector,slogutil,textbuf}`, and `internal/core/taskguard` imports only `internal/core/*` leaf packages | Tier gate or cycle check refuses it; SDK would call a leaf helper or logger seam instead | `pkg/plugin/sdk` imports `internal/core/crashlog` with zero import cycle, passes `go test -race ./pkg/plugin/sdk/` and scoped lint (`355f5af232`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Running all ~110 plugins in both modes under `-race` is slow and heavy | Case time multiplied by plugin count | Full run (`all` or `./...`) is release/CI-only; day-to-day runs select only plugins whose dependency closure intersects `repochanged.Packages`; cases run with Runner concurrency and port leases |
| R-2 | Some system plugins currently lack `RunsInProcessOnly` yet fail or exit 1 when run in `process separate` (`spec-system-plugins-in-process-only.md` lists 18 such plugins) | Their separate-process smoke cases go red during Phase 6 batch verification | Report each failing plugin honestly per `ai/rules/completion.md`; never silently opt out a crashing plugin. Fixtures for those plugins stay honest; fixing or declaring them in-process-only is tracked by `spec-system-plugins-in-process-only.md` (see Choices for Thomas C-1) |
| R-3 | Fixtures conflict when merged for the combined case (`all` / `./...`) | Combined case fails config validation or port bind | Port leases prevent port collisions; a fixture marks itself non-combinable only with a non-empty written reason (D-5) |
| R-4 | Linux-only plugins cannot execute on macOS | Visible `SKIP` naming `needs-linux` | `option=needs-linux` in `.ci` produces a visible skip on non-Linux hosts and executes on Linux / QEMU |
| R-5 | A fixture that never wakes the plugin's workers passes vacuously | Plugin only runs `init` / idle wait | Each fixture carries a comment naming the workers/timers its config wakes, verified during review against the plugin source |
| R-6 | Adding `process-mode` and `pid` to `SystemSubsystemListResponse` breaks an existing test or script that asserts exact JSON equality on subsystem rows | A test in `test/plugin/`, `test/reload/`, or `internal/le/interoplab/` fails | Changed-Wire Census verified every in-tree consumer reads named keys rather than exact-key-set equality; `process-mode` and `pid` match `production-diagnostics.md` (`plugin_inspect.go`) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Mostly tooling (`internal/le/test/smoke`), except: (1) recover-site changes in `pkg/plugin/sdk`, `plugin/process`, and `plugin/server` (a bug there could drop an error or change panic containment), and (2) `SystemSubsystemListResponse` (a wrong `process-mode` or `pid` misleads operators and remote diagnostic tools) |
| How is it reverted? | Single commit revert per implementation phase |
| Who else touches this path? | `internal/test/runner` (every `.ci` suite), `internal/le/test/functional` (suite registry), `pkg/plugin/sdk` (every plugin, third-party included), `internal/component/plugin/server/system.go` (all command surfaces) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test smoke selftest` | → | `internal/le/test/smoke` case runner and verdict over `fakecrash` | `TestSmokeSelftestEveryModeRed` |
| `./le test smoke check` | → | fixture discovery and completeness check over `registry.All()` | `TestSmokeCheckRefusesPluginWithoutFixture` |
| Gating suite selection with `ZE_VERIFY_SCOPE_PACKAGES` | → | `smoke` in `Suites` / `Gating` and dependency-closure case selector | `TestSmokeSelectsCasesFromPublishedScope` |
| Panic in `handleBridgeCallback` / `handleBridgeExecuteCommand` | → | `bridgeCallbackPanicError` preserving value, stack log, and crash record | `TestBridgeCallbackPanicKeepsValueAndStack` |
| `show system subsystem list \| json` and `system subsystem list \| json` on a running daemon | → | `SystemSubsystemListResponse` emitting `process-mode` and `pid` | `test/plugin/subsystem-list-mode.ci`, `TestSubsystemListRowCarriesProcessMode` |
| Harness started-check over daemon running set | → | `internal/le/test/smoke` polling `show system subsystem list \| json` | `TestSmokeVerdictFailsOnAbsentPlugin`, `TestSmokeSelftestEveryModeRed` (mode C) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A registered shipped plugin in `le`'s `plugin/all` population has neither `<package>/testdata/smoke.ci` nor a valid opt-out | `./le test smoke check` exits non-zero and prints the missing plugin name, its Go package path, and the expected fixture path; `./le test smoke run` / `all` reports that plugin as a failed case | Test-only `zetest` plugins (such as `fakecrash`) are permitted to remain outside the shipped check population because `le` does not link `zetest` |
| AC-2 | A fixture carries an opt-out directive (`# smoke-opt-out:`) with an empty or whitespace-only reason | `./le test smoke check` exits non-zero naming the fixture file and explaining that an opt-out requires a non-empty reason | Fixtures with a non-empty opt-out reason remain permitted for review judgment so genuinely unrunnable plugins do not force a central exemption list |
| AC-3 | `fakecrash` mode A: a goroutine started by the plugin panics after 1 s | `./le test smoke selftest` fails the case, names `fakecrash` and the process mode, and prints the captured `panic:` signature line from stderr | None for mode A: an unrecovered goroutine panic must always fail the case |
| AC-4 | `fakecrash` mode B: a plugin callback or event handler panics and is recovered | `./le test smoke selftest` fails the case on the recovered-panic crash record in the case's `ze.crash.dir` and prints the panic value from that record | None for mode B: every recovered panic must surface through the crash directory |
| AC-5 | `fakecrash` mode C: the plugin's `RunEngine` returns immediately without starting | `./le test smoke selftest` fails the case reporting that `fakecrash` is absent from the daemon's running subsystem set | None for mode C: a plugin that never reaches `Running` must never pass |
| AC-6 | `fakecrash` mode D: two goroutines write one variable without synchronization | `./le test smoke selftest` runs the `-race`-built `ze` and fails the case reporting the `DATA RACE` signature from stderr | None for mode D: any data race detected under `-race` must fail the case |
| AC-7 | A fixture whose config the plugin refuses during configure | The smoke harness fails the case naming the `PluginFailed` refusal message and stderr evidence path | None: a plugin that refuses its own smoke fixture cannot pass |
| AC-8 | The daemon exits non-zero after SIGTERM, or fails to exit within the stop deadline | The smoke harness fails the case naming the exit code or stop timeout | None: unclean shutdown or hang on SIGTERM must always fail the case |
| AC-9 | A plugin exits on its own during the hold window after having reached `Running` | The post-hold `show system subsystem list \| json` query detects that the plugin is gone or not running and fails the case naming the unexpected mid-hold exit | None: a plugin that dies during the hold window must fail the case |
| AC-10 | `fakecrash` clean mode | `./le test smoke selftest` passes `fakecrash` clean mode in both in-daemon and separate-process modes and prints pass lines for both | Clean mode is the sole permitted passing case in `selftest`, proving the harness does not fail unconditionally |
| AC-11 | Any registered plugin case | When `registry.RunsInProcessOnly(name)` is false, the harness executes both in-daemon mode and separate-process mode (`bus { endpoint <name> { internal <name>; process separate; } }`) and reports both; when `RunsInProcessOnly` is true, it executes in-daemon mode and reports separate-process as `SKIP` naming `RunsInProcessOnly` | Skipping separate-process mode is permitted only for registrations declaring `RunsInProcessOnly: true`, because `ValidateBusConfig` and `buildSeparateProcessCmd` intentionally refuse separate-process execution for them |
| AC-12 | A change set (`repochanged.Packages`) whose packages appear in only one plugin's `go list -deps` closure | `./le test smoke run` selects and runs only that plugin's cases and prints the selected plugin list | Unselected plugins whose dependency closures do not intersect the change set remain unrun day to day to keep local runs scoped |
| AC-13 | A change set touching `internal/component/plugin/` or `cmd/ze` | `./le test smoke run` selects every registered plugin's cases | None: core plugin-host and daemon-entry changes affect every plugin |
| AC-14 | A run invoked with `./le test smoke all` or `./le test smoke run` with published scope `./...` | Runs every registered plugin's cases plus one combined case merging all combinable selected fixtures | Fixtures carrying an explicit non-combinable annotation with a non-empty reason are permitted to sit out the combined case only (while still running individually) to avoid unresolvable config conflicts |
| AC-15 | `./le test smoke run` with no `plugin` argument, no published scope, and a change set that reaches no plugin's dependency closure (such as a docs-only change) | Exits 0 and prints a clear message stating that the change set reaches no plugin and zero cases ran | Zero plugin cases running is permitted only when the dependency-closure intersection is empty |
| AC-16 | A panic recovered by `handleBridgeCallback` or `handleBridgeExecuteCommand` (`pkg/plugin/sdk/sdk_dispatch.go`) | The returned error contains the formatted panic value, still satisfies `errors.Is(err, rpc.ErrBridgeFailed)`, logs the stack trace, and writes a recovered-panic crash record in `ze.crash.dir` | Existing `errors.Is(err, rpc.ErrBridgeFailed)` matching remains permitted and preserved so bridge callers keep working unchanged |
| AC-17 | A panic recovered by `safeBridgeCall`, `safeDeliverBatch`, `engineEventSubscribers.invokeHandler`, or `sourcePolicyWorker.call` | Each site records a recovered-panic crash file in `ze.crash.dir` carrying the panic value and stack trace while preserving its existing error return and log behavior | Existing error returns and diagnostic codes (`CodeDoctorPluginPanic`) remain preserved so callers and doctor checks keep working |
| AC-18 | A fixture carrying `option=needs-linux` run on a non-Linux host | The harness prints a visible `SKIP` line naming `needs-linux` and counts the case as skipped | Skipping on non-Linux hosts is permitted only for fixtures marked `option=needs-linux` (which execute on Linux / QEMU) |
| AC-19 | `show system subsystem list \| json` on a daemon running one in-daemon plugin and one separate-process plugin | Each row preserves `name`, `stage`, `running`, `command-count` and adds `process-mode` (`"internal"` for in-daemon, `"external"` for forked); the forked row includes `pid` as a positive integer matching the live child PID, while the in-daemon row omits `pid` | Existing keys and top-level envelope (`subsystems`, `count`) remain preserved; omitting `pid` on in-daemon rows is permitted because an in-daemon goroutine has no distinct child PID |
| AC-20 | The same daemon queried with `system subsystem list \| json` and `show system subsystem list \| json` | Both commands return identical subsystem rows produced by the single shared builder `pluginserver.SystemSubsystemListResponse` | None: the two commands must never diverge |
| AC-21 | `show system subsystem list \| json` dispatched through `ze cli -c` (the shared daemon dispatcher used by SSH, web, REST, gRPC, and MCP) | Returns the same `subsystems` rows as AC-19 directly from the running daemon's `ProcessManager`; local-data fallback is unused | None: remote surfaces must observe the daemon's live running processes |
| AC-22 | Every smoke case's started and post-hold check | Reads `show system subsystem list \| json` through the daemon dispatcher to confirm `stage == "Running"`, `running == true`, and expected `process-mode` (plus live `pid > 0` in separate-process mode), failing with the specific mismatch when absent, wrong stage, wrong `process-mode`, or missing/dead `pid` | None: log scraping is never permitted as a substitute for the daemon's running-set command |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestSmokeCheckRefusesPluginWithoutFixture` (`internal/le/test/smoke`) | AC-1 | |
| `TestSmokeCheckRefusesEmptyOptOutReason` (`internal/le/test/smoke`) | AC-2 | |
| `TestSmokeSelectsCasesFromPublishedScope` (`internal/le/test/smoke`) | AC-12, AC-14 | |
| `TestSmokeSelectsEveryCaseForPluginHost` (`internal/le/test/smoke`) | AC-13 | |
| `TestSmokeSelectsNothingForDocsOnlyChange` (`internal/le/test/smoke`) | AC-15 | |
| `TestSmokeSkipsSeparateProcessForInProcessOnly` (`internal/le/test/smoke`) | AC-11 | |
| `TestSmokeVerdictFailsOnCrashRecord` (`internal/le/test/smoke`) | AC-4 | |
| `TestSmokeVerdictFailsOnCrashSignature` (`internal/le/test/smoke`) | AC-3, AC-6 | |
| `TestSmokeVerdictFailsOnUncleanStop` (`internal/le/test/smoke`) | AC-8, AC-9 | |
| `TestSmokeVerdictFailsOnAbsentPlugin` (`internal/le/test/smoke`) | AC-5 | |
| `TestSmokeStartedCheckReadsRunningSet` (`internal/le/test/smoke`) | AC-22 (missing row, wrong stage, wrong `process-mode`, missing/zero `pid`) | |
| `TestSmokeHoldTimeValidation` (`internal/le/test/smoke`) | Boundary validation of fixture hold-time override | |
| `TestBridgeCallbackPanicKeepsValueAndStack` (`pkg/plugin/sdk`) | AC-16 | |
| `TestSourcePolicyPanicWritesCrashRecord` (`pkg/plugin/sdk`) | AC-17 | |
| `TestDeliveryRecoverWritesCrashRecord` (`internal/component/plugin/process`) | AC-17 (`safeBridgeCall`, `safeDeliverBatch`) | |
| `TestEngineEventHandlerPanicWritesCrashRecord` (`internal/component/plugin/server`) | AC-17 (`invokeHandler`) | |
| `TestStressReproReadsSharedCrashSignatures` (`internal/le/test/stressrepro`) | Shared `crashsig` single declaration | |
| `TestSubsystemListRowCarriesProcessMode` (`internal/component/plugin/server`) | AC-19 (`process-mode` for in-daemon and forked, `pid` only on forked, existing keys preserved) | |
| `TestShowSystemSubsystemListMatchesSystemSubsystemList` (`internal/component/cmd/show`) | AC-20 | |
| `TestAutoloadSkippedWhenSeparateEndpointConfigured` (`internal/component/plugin/server`) | A-3 (`bus endpoint` with `process separate` suppresses duplicate config-root autoload) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| hold time (fixture override) | 1 s to (case budget minus stop bound) | case budget minus stop bound | 0 s (or negative) | above (case budget minus stop bound) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `./le test smoke selftest` | `internal/test/plugins/fakecrash/testdata/` | Each failure mode (A, B, C, D, refusal, unclean stop, mid-hold exit) goes red with its named reason and clean mode passes in both in-daemon and separate-process modes (AC-3 to AC-11) | |
| `TestSmokeSelftestEveryModeRed` | `internal/le/test/smoke/` | Automated guard ensuring `selftest` still discriminates every failure mode | |
| `./le test smoke run plugin <name>` over named real fixtures | `<plugin package>/testdata/smoke.ci` | Developer runs smoke cases for plugins reached by a change | |
| `subsystem-list-mode` | `test/plugin/subsystem-list-mode.ci` | Operator queries a daemon running one in-daemon and one separate-process plugin via `show system subsystem list \| json`, `system subsystem list \| json`, and `\| table`, asserting `process-mode` and live `pid` (AC-19 to AC-21) | |

### Interop Tests (Scope: protocol)
N-A: tooling and local daemon diagnostics, no wire protocol peer.

## Subsystems changed

- `internal/le/test/smoke` -- new `le test smoke` command package (registered via `leroot.Register` and blank-imported in `internal/le/register.go`): registry-driven fixture discovery, `RunsInProcessOnly` handling, change-set closure selection, separate-process `bus endpoint` injection, running-set verification, verdict engine, `check`, and `selftest`
- `internal/le/test/crashsig` -- new shared crash-signature declaration read by both `stressrepro` and `smoke`
- `internal/le/test/functional` -- add `smoke` to `Suites` and `Gating`
- `internal/le/test/stressrepro` -- switch to the shared crash signatures in `internal/le/test/crashsig`
- `internal/test/plugins/fakecrash` -- new `zetest`-tagged selftest plugin and its fixtures exercising failure modes A through D, startup refusal, mid-hold exit, and clean run
- `internal/test/plugins/all` -- blank-import `fakecrash` under the `zetest` composition root
- `pkg/plugin/sdk` -- fix `bridgeCallbackPanicError` to preserve panic value, log stack, and record a crash file; record stack and crash file in `sourcePolicyWorker.call`
- `internal/component/plugin/process` -- record recovered-panic crash files in `safeBridgeCall` and `safeDeliverBatch`
- `internal/component/plugin/server` -- record recovered-panic crash file and stack in `engineEventSubscribers.invokeHandler`; add `process-mode` and `pid` to `SystemSubsystemListResponse`
- `internal/core/ipc/yang` -- document `process-mode` and `pid` on `system subsystem list` in `ze-system-cmd.yang` with a new revision
- `internal/component/cmd/show/yang` -- document `process-mode` and `pid` on `show system subsystem list` in `ze-cli-show-cmd.yang` with a new revision
- `test/plugin` -- add `subsystem-list-mode.ci` functional test proving AC-19 through AC-21 (per-plugin `testdata/smoke.ci` fixtures land beside each registered plugin during Phase 6 and add no Go code to those plugins)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | No new RPC (D-4 extends an existing command); `internal/core/ipc/yang/ze-system-cmd.yang` and `internal/component/cmd/show/yang/ze-cli-show-cmd.yang` document `process-mode` and `pid`, with a revision bump |
| YANG validation constraints | N-A | No new config or input leaf |
| YANG custom validators | N-A | No new config or input leaf |
| CLI commands/flags | Yes | `le test smoke` fixed action verbs (`run`, `all`, `check`, `selftest`) and repeatable `plugin <name>` keyword parameter on `run`, registered via `leroot.Register`, `leroot.RegisterActions`, and `leroot.RegisterAdmitted`, visible in `le help`, `le help ai`, and completion |
| CLI grammar (keyword before value) | Yes | Verified by `./le cli grammar` and `leaction.New` (`checkPositional`); token position 3 accepts only fixed verbs (`run`, `all`, `check`, `selftest`) and plugin names take the `plugin <name>` keyword parameter |
| Editor autocomplete | N-A | `le` tooling only; `show system subsystem list` keeps its existing command path |
| Functional test for new RPC/API | Yes | `test/plugin/subsystem-list-mode.ci` exercises both `show system subsystem list` and `system subsystem list` |
| Pipe completeness | Yes | `subsystem-list-mode.ci` checks `\| json` and `\| table`; `le test smoke` renders through the shared `Display` |
| Env var registration | N-A | Reuses existing registered `ze.crash.dir` and `ZE_VERIFY_SCOPE_PACKAGES` |
| Doctor check for runtime dependencies | N-A | No new runtime dependency in shipped `ze` |
| Doctor code per problem class | N-A | Reuses existing `diagnostic.CodeDoctorPluginPanic` at the recover sites; adds no new runtime problem class |
| Prometheus counters/metrics | N-A | Reuses existing `ze_task_panics_total` via `taskguard` / `crashlog` |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP family, capability, or attribute change |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Development tooling and diagnostic fields on an existing command |
| 2 | Config syntax changed? | No | Reuses existing `bus { endpoint ... { internal <name>; process separate; } }` syntax |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` and `docs/architecture/api/commands.md` for `process-mode` and `pid` on `show system subsystem list` / `system subsystem list`; `docs/functional-tests.md` for `le test smoke` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/ipc_protocol.md` and `docs/architecture/api/commands.md` for the additive `process-mode` and `pid` row fields |
| 5 | Plugin added/changed? | Yes | `docs/plugin-development/testing.md` and `ai/patterns/plugin.md` (every new in-tree plugin owes `testdata/smoke.ci`); `fakecrash` is `zetest`-only |
| 6 | Has a user guide page? | No | Tooling; `docs/guide/command-reference.md` covered in row 3 |
| 7 | Wire format changed? | No | No network wire protocol change |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` (bridge panic error preserves value and writes crash record) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Tooling and diagnostics |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md` (`fakecrash` and `testdata/smoke.ci`), and new `docs/architecture/testing/smoke-run.md` |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/diagnostics/crash-capture.md` (four recover sites and SDK bridge panics now record crash files) and `ai/doors/le-tooling.md`, `ai/doors/plugin-infra.md`, `ai/doors/system-plugins.md`, `ai/doors/bgp-plugins.md` (smoke gate rows) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | Reuses `ze_task_panics_total` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `fakecrash` is `zetest`-only and excluded from shipped inventory |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le spec citation anchors spec plan/release/validation/spec-plugin-smoke-run.md` and kept aligned during each implementation phase |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/functional-tests.md` suite table and `docs/architecture/api/commands.md` `system subsystem list` example |

## Design presentation

### What changes

This spec adds `./le test smoke`, a plugin smoke-test harness with fixed action
verbs (`run`, `all`, `check`, `selftest`) and a repeatable `plugin <name>`
keyword parameter on `run`. It starts each registered shipped plugin from its
own small `.ci` fixture (`testdata/smoke.ci`),
verifies through the daemon's own `show system subsystem list | json` command
that the plugin reached `Running` in the requested mode, holds it for a few
seconds so its background timers and workers run, stops it cleanly, and fails
on any crash record, panic/race stderr signature, startup refusal, mid-hold
exit, or unclean stop. Each forkable plugin runs both in-daemon and as a
separate process via `bus { endpoint <name> { internal <name>; process
separate; } }`, while compiled-in plugins that declare `RunsInProcessOnly` run
in-daemon and visibly skip separate-process mode. Day to day, `./le test smoke
run` runs only plugins whose dependency closure intersects the changed packages
(or named plugins via `./le test smoke run plugin <name>`); `./le test smoke
all` (or CI's full scope) runs every plugin plus a combined case. To make the
verdict trustworthy and debuggable across every surface, the spec also adds
`process-mode` (`internal` or `external`) and `pid` (when forked) to
`SystemSubsystemListResponse` (shared by `system subsystem list` and `show
system subsystem list`), fixes `bridgeCallbackPanicError` so recovered SDK
bridge panics keep their panic value and stack, and routes the four ad-hoc
recover sites onto the `crashlog` / `taskguard` crash-record boundary.

### Before and after

1. **Running a smoke check after changing a plugin:**
   - Before: no command starts every plugin on a realistic config and holds its workers under `-race`; a timer panic or data race in a plugin only covered by unit tests can ship unnoticed.
   - After: running `./le test smoke run` (or `./le test smoke run plugin <name>`) after editing a plugin selects that plugin by dependency closure, builds `ze` with `-race`, runs its `testdata/smoke.ci` in-daemon and in `process separate`, verifies it stays in `show system subsystem list` for the hold window, and fails immediately on any crash record in `ze.crash.dir` or `DATA RACE` / `panic:` on stderr.
2. **Forking a compiled plugin in smoke mode (current bus syntax):**
   - Before (old spec): proposed `plugin { external my-plugin { run "ze plugin my-plugin"; } }`, which was removed in the bus migration and would strip compiled identity and fail on `RunsInProcessOnly` plugins.
   - After: separate-process mode injects `bus { endpoint my-plugin { internal my-plugin; process separate; } }`, preserving compiled identity and grants, and visibly skips separate-process mode for plugins declaring `RunsInProcessOnly: true`.
3. **Observing running plugins and process modes on any surface:**
   - Before: `ze show system subsystem list | json` returns `{"name": "static", "stage": "Running", "running": true, "command-count": 4}` with no indication of whether the plugin runs inside the daemon or in a separate process, or what its OS PID is.
   - After: an in-daemon row adds `"process-mode": "internal"` (no `pid`); a separate-process or external row adds `"process-mode": "external"` and `"pid": 12345`, matching `show runtime memory | plugin <name>` across CLI, SSH, web, REST, gRPC, and MCP.
4. **Debugging a panic inside an SDK bridge callback:**
   - Before: `handleBridgeCallback` returns `bridge failed: bridge callback panic` with no panic value, no stack trace, and no crash record.
   - After: the error returns `bridge failed: bridge callback panic: <value>` (still matching `errors.Is(err, rpc.ErrBridgeFailed)`), logs the stack trace, and writes a recovered-panic crash file in `ze.crash.dir`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Bare `smoke.conf` files with a bespoke header format for mocks, needs, and hold times | Duplicates `.ci` runner features (`option=needs-linux`, background `le mock` steps, port leases, `await`/`reject`, timeouts); extending the existing `.ci` Runner avoids a second runner (D-1) |
| Scraping debug log lines to decide whether a plugin started and forked | Violates the owner rule that remote operators and AI must be able to observe daemon state via daemon commands on every surface; `show system subsystem list` already answers the running set (D-4) |
| Adding a brand-new `show plugin running` command beside `system subsystem list` | Creates a second declaration of `ProcessManager().AllProcesses()` (`ai/rules/principles.md`); extending `SystemSubsystemListResponse` with `process-mode` and `pid` keeps one source of truth (D-4) |
| Scanning stderr for four hard-coded recovered-panic log strings instead of unifying recover sites on `crashlog` / `taskguard` | Leaves the owned journal defect (`bridgeCallbackPanicError` dropping value and stack) unfixed and creates a brittle string list that drifts from log messages (D-3) |
| Using `bus { endpoint <name> { external { run "ze plugin <name>"; } } }` for forked smoke cases | Strips compiled identity and grants in the current bus model; `internal <name>; process separate;` is the supported way to fork a compiled plugin |
| Using `repoinventory.DeclaredPlugins` alone for fixture discovery | Reads committed `HEAD` only and misses uncommitted new plugins in a developer's working tree; deriving package paths from `registry.All()` (`reg.RunEngine`) works on both committed and working-tree builds |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | During Phase 6 (writing `testdata/smoke.ci` fixtures for all ~110 shipped plugins), the 18 system plugins listed in `plan/post-release/engineering/spec-system-plugins-in-process-only.md` do not yet declare `RunsInProcessOnly` and some exit 1 when run with `process separate`. How should Phase 6 handle them when their separate-process smoke case fails? | (a) Recommended: land the smoke harness, selftest, recover-site fixes, `process-mode`/`pid` rows, and fixtures for all plugins that pass in both modes first, and track those 18 system plugins' separate-process failures under `spec-system-plugins-in-process-only.md` (keeping their fixtures honest without opt-outs); (b) Wait to land fixtures for those 18 plugins until `spec-system-plugins-in-process-only.md` is decided and implemented | approved (2026-12-07): option (a) as recommended |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- register `le test smoke` (`internal/le/test/smoke`, blank-imported in `internal/le/register.go`), wire fixed action verbs `run` (with repeatable `plugin <name>` keyword parameter), `all`, `check`, and `selftest`, extract `internal/le/test/crashsig`, and link `internal/test/plugins/fakecrash` under `zetest`
   - Tests: `TestSmokeSelftestEveryModeRed`, `TestSmokeCheckRefusesPluginWithoutFixture`, `TestStressReproReadsSharedCrashSignatures` (red on stubs)
   - Verify: `./le --name session help test smoke` answers, `./le cli grammar` passes, wiring tests fail on stubs
2. **Phase: Running-set rows (D-4)** -- extend `SystemSubsystemListResponse` with `process-mode` (via `pluginProcessMode`) and `pid` (via `Process.PID()` when forked), update `ze-system-cmd.yang` and `ze-cli-show-cmd.yang` descriptions/revisions, and update the command/API docs
   - Tests: `TestSubsystemListRowCarriesProcessMode`, `TestShowSystemSubsystemListMatchesSystemSubsystemList`, `test/plugin/subsystem-list-mode.ci` (proved red before fields exist, then green)
   - Verify: AC-19 to AC-21 pass through scoped unit tests and `./le test functional plugin` naming `subsystem-list-mode`; lands as its own commit before the harness reads it
3. **Phase: Verdict and case runner** -- build `-race` DUT once per run into session scratch, per-case `ze.crash.dir`, Runner execution, separate-process `bus { endpoint <name> { internal <name>; process separate; } }` injection, `RunsInProcessOnly` skip handling, started and post-hold checks over `show system subsystem list | json` (AC-22), hold-time boundary validation, clean SIGTERM shutdown, and all failure classes
   - Tests: `TestSmokeVerdictFailsOnCrashRecord`, `TestSmokeVerdictFailsOnCrashSignature`, `TestSmokeVerdictFailsOnUncleanStop`, `TestSmokeVerdictFailsOnAbsentPlugin`, `TestSmokeStartedCheckReadsRunningSet`, `TestSmokeHoldTimeValidation`, `TestSmokeSkipsSeparateProcessForInProcessOnly`, `TestSmokeSelftestEveryModeRed`, `./le test smoke selftest`
   - Verify: every `fakecrash` failure mode goes red with its named reason in both in-daemon and separate-process modes, and clean mode passes in both
4. **Phase: Recover sites (D-3) and owned journal row** -- fix `bridgeCallbackPanicError` to preserve panic value, log stack, and write a crash record; route `sourcePolicyWorker.call`, `safeBridgeCall`, `safeDeliverBatch`, and `engineEventSubscribers.invokeHandler` onto the `crashlog` / `taskguard` boundary; update `docs/architecture/diagnostics/crash-capture.md` and `docs/architecture/api/process-protocol.md`
   - Tests: `TestBridgeCallbackPanicKeepsValueAndStack`, `TestSourcePolicyPanicWritesCrashRecord`, `TestDeliveryRecoverWritesCrashRecord`, `TestEngineEventHandlerPanicWritesCrashRecord`, `./le test smoke selftest` (mode B), `./le arch tier check`
   - Verify: AC-4, AC-16, and AC-17 pass; mark the row in `plan/journal/recovered-panic-loses-its-value.md` `fixed:`
5. **Phase: Selection and functional suite entry** -- implement named-plugin lookup, `all`, `repochanged.Packages` (`ZE_VERIFY_SCOPE_PACKAGES` and local diff) dependency-closure selection, `internal/component/plugin/` and `cmd/ze` full-set trigger, combined case for `all` / `./...`, and add `smoke` to `Suites` and `Gating`
   - Tests: `TestSmokeSelectsCasesFromPublishedScope`, `TestSmokeSelectsEveryCaseForPluginHost`, `TestSmokeSelectsNothingForDocsOnlyChange`, `TestAutoloadSkippedWhenSeparateEndpointConfigured`
   - Verify: AC-12 to AC-15 pass
6. **Phase: Fixtures and docs** -- add `<plugin package>/testdata/smoke.ci` across registered shipped plugins in batches by door (system plugins, BGP plugins, routing protocols, components), running each batch as named `./le test smoke run plugin <name>...` cases only; update `docs/functional-tests.md`, `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md`, `docs/architecture/testing/smoke-run.md`, `docs/plugin-development/testing.md`, `ai/patterns/plugin.md`, and the four doors
   - Verify: `./le test smoke check` exits 0; each batch runs by name; any real crash found is fixed rather than opted out

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-22 has an implementation at file:line |
| Correctness | A case cannot pass when the plugin never started (AC-5); `ze.crash.dir` is per case, never shared, so one case's crash record never fails another |
| Correctness | Separate-process mode genuinely forks via `bus { endpoint <name> { internal <name>; process separate; } }` and verifies `process-mode: "external"` plus a live OS `pid > 0` |
| Correctness | `RunsInProcessOnly: true` plugins run in-daemon and visibly skip separate-process mode naming `RunsInProcessOnly` |
| Naming | Subsystem list rows use kebab-case `process-mode` (`internal` / `external`) and `pid`, matching `production-diagnostics.md` (`plugin_inspect.go`) |
| Data flow | Case population derives from `registry.All()`; no plugin name appears in harness code; `le` never leaks into shipped `ze` (`TestNormalZeLinksNoInternalLe`) |
| Operator errors and doctor codes | Recover sites keep `diagnostic.CodeDoctorPluginPanic`; refusal messages from `le test smoke` state what failed, why, and the command to fix or reproduce |
| Rule: testing | Selftest proves every failure mode goes red before marking green; no fixture opt-out for a crashing plugin |
| Rule: owner rules | No path runs every case unless `all`, `cmd/ze` or `internal/component/plugin/` changed, or `./...` published scope asked for it; no agent runs `./le verify` |
| Rule: owner rules, daemon parity | Started and post-hold checks read `show system subsystem list \| json` through the daemon dispatcher only; no local-data command and no log scraping |
| Rule: principles, one declaration | `SystemSubsystemListResponse` remains the sole subsystem row builder; `pluginProcessMode` remains the sole mode mapper; `internal/le/test/crashsig` is the sole crash-signature list |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `le test smoke` with fixed verbs `run` (`plugin <name>`), `all`, `check`, and `selftest` | `./le --name session help test smoke` and `./le cli grammar` |
| Fixture for every registered shipped plugin | `./le --name session test smoke check` exits 0 |
| Every failure class discriminates in both process modes | `./le --name session test smoke selftest` output pasted and `TestSmokeSelftestEveryModeRed` passes |
| SDK bridge panic preserves value, logs stack, and records crash file | `TestBridgeCallbackPanicKeepsValueAndStack` passes |
| Running-set rows carry `process-mode` and `pid` on every surface | `test/plugin/subsystem-list-mode.ci` passes (verified red before change, green after) |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Plugin names given on the command line are matched against `registry.All()`, never joined directly into filesystem paths or shell strings |
| Resource exhaustion | Every case's daemon, mocks, and separate-process plugins terminate with the case (`StartServerProcess`, `KillGroupOnCancel`, defer, context cancel, `Pdeathsig`) |
| Error leakage | The panic value carried by `bridgeCallbackPanicError` reflects only the recovered value; no tokens, secrets, or environment values are appended |
| Information exposure | `SystemSubsystemListResponse` adds only `process-mode` and `pid` behind existing command authorization; no argv, environment, or TLS token of a forked plugin is exposed |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| A real plugin's case goes red | A product defect: fix the plugin (or track under `spec-system-plugins-in-process-only.md` if covered by C-1), never silence via opt-out |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The original 2026-11-01 spec pre-dated the `bus { endpoint ... }` migration (`ze-plugin-conf.yang` rev `2026-11-24`), `Registration.RunsInProcessOnly`, the unification of `SystemSubsystemListResponse`, `Process.PID()` / `Process.IsExternal()`, and `pluginProcessMode` (`process-mode`). Rewriting onto those landed mechanisms cuts duplicate work and keeps one field name (`process-mode`) across every diagnostic command.
- `pkg/plugin/sdk` already imports leaf packages under `internal/core/` (`env`, `flightrec`, `metrics`, `opererr`, `privilege`, `selector`, `slogutil`, `textbuf`), so routing recovered panics through `internal/core/crashlog` / `internal/core/taskguard` adds no new dependency tier.
- `repoinventory.DeclaredPlugins` reads committed `HEAD`, whereas `registry.All()` in `le --name session` reflects the live working tree; deriving each plugin's package directory from `reg.RunEngine` keeps `./le test smoke check` accurate for uncommitted plugins too.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `recovered-panic-loses-its-value.md` | 2026-11-01 | `bridgeCallbackPanicError` drops the panic value and stack |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| D-1 (decided 2026-11-01): the fixture is `<plugin package>/testdata/smoke.ci`, run by the existing `.ci` Runner | A bare `smoke.conf` with a new header format | Thomas agreed each plugin carries its own small config file; `.ci` already provides `option=needs-linux`, background `le mock` steps, port leases, `await`/`reject`, and timeouts |
| D-2: the population is `le`'s link of `internal/component/plugin/all`, with fixture directories resolved from `reg.RunEngine` | Walk `register.go` files; `DeclaredPlugins` (`HEAD`-only); hand list | `registry.All()` is the single live declaration, excludes `zetest` plugins by construction, exposes `RunsInProcessOnly`, and works for uncommitted plugins in the working tree |
| D-3 (decided 2026-11-01): internal recover sites outside `taskguard` move onto the `crashlog` / `taskguard` boundary, and `bridgeCallbackPanicError` keeps the panic value, logs the stack, and writes a crash record | Scan stderr for ad-hoc recover log strings | Fixes the owned journal defect (`recovered-panic-loses-its-value.md`) and gives one uniform crash-record evidence source without brittle string lists |
| D-4 (updated 2026-12-07): the harness judges started and forked exclusively from `show system subsystem list \| json`, extended via existing `SystemSubsystemListResponse`, `pluginProcessMode`, and `Process.PID()` to add `process-mode` (`internal` / `external`) and `pid` (when forked) | Debug log line; a new command; a new `mode` key differing from `process-mode` | Preserves daemon parity across all surfaces, avoids a second declaration, reuses already-landed `SystemSubsystemListResponse` and `Process.PID()`/`IsExternal()`, and aligns key spelling with `production-diagnostics.md` |
| D-5: one case per plugin per applicable mode, plus one combined case in `all` / `./...` runs only | Combined case only; per-plugin cases only | Fail-closed startup means a combined failure does not name a single plugin; per-plugin cases isolate attribution while the combined case catches cross-plugin interaction |
| D-6: an opt-out is a `# smoke-opt-out: <reason>` line in the plugin's own fixture with a non-empty reason, judged at review | Central exemption list in the harness | Keeps opt-outs decentralized beside the plugin and prevents a central enumeration; crashing plugins are never opted out |
| D-7: day-to-day selection intersects `repochanged.Packages` with each plugin's `go list -deps` closure; changes under `internal/component/plugin/` or `cmd/ze` select all | Suite map alone | Suite map selects at suite granularity; closure selection runs only the plugins a change reaches day to day |
| D-8 (updated 2026-12-07): separate-process smoke cases inject `bus { endpoint <name> { internal <name>; process separate; } }` and visibly skip separate-process mode for `RunsInProcessOnly: true` registrations | Old `plugin { external { run "ze plugin <name>"; } }` syntax; failing on `RunsInProcessOnly` | Matches the current `ze-plugin-conf.yang` bus schema, keeps compiled identity and grants intact, suppresses duplicate autoload via `hasConfiguredPlugin`, and respects `ValidateBusConfig` / `buildSeparateProcessCmd` |

## Known Limitations

- A worker whose period exceeds the hold time does not run unless its fixture shortens the period (A-5). Each fixture names what it wakes, and review checks it against the plugin source.
- The smoke run proves a plugin survives startup, idle/timer work, and clean shutdown under `-race`. Functional correctness remains the responsibility of the functional and interop suites.
- Separate-process support for the 18 system plugins listed in `plan/post-release/engineering/spec-system-plugins-in-process-only.md` is tracked by that spec rather than fixed inside this tooling spec.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced (N-A: tooling)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed, including Changed-Wire Census
- [ ] AC-N rows carry positive observable assertions and Permitted Survivors and Why
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-22 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, component groups, and functional suites `./le repo changed scope print both` reaches, plus `./le test smoke selftest` and `./le test smoke check`. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full smoke run belongs to the release check
- [ ] Feature code integrated (`internal/*`, `pkg/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for the hold time
- [ ] Functional proof: `./le test smoke selftest` and `test/plugin/subsystem-list-mode.ci`
- [ ] Interop tests: N-A, tooling

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/validation/spec-plugin-smoke-run.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`18120e030f`):** Registered `./le test smoke` (`internal/le/test/smoke`, blank-imported in `internal/le/register.go`) with fixed action verbs `run` (repeatable `plugin <name>`), `all`, `check`, and `selftest`. Extracted shared runtime crash signatures to `internal/le/test/crashsig/` for both `stressrepro` and `smoke`. Added `zetest`-only `internal/test/plugins/fakecrash` and blank-imported it in `internal/test/plugins/all/all.go`.
- **Phase 2 (`039d46532f`):** Extended `pluginserver.SystemSubsystemListResponse` (`internal/component/plugin/server/system.go`) with `process-mode` (via `pluginProcessMode`) and conditional `pid` (for forked processes with `pid > 0`), shared by `system subsystem list` and `show system subsystem list`. Updated `ze-system-cmd.yang` and `ze-cli-show-cmd.yang`, added unit/parity tests and `test/plugin/subsystem-list-mode.ci`, and updated API and command docs.
- **Phase 3 (`18120e030f`, `bd9ed84e4c`):** Implemented `-race` DUT build (`BuildRaceDUT`), per-case `ze.crash.dir`, structural `bus { endpoint <name> { internal <name>; process separate; } }` injection (`InjectSeparateProcessConfig`), `RunsInProcessOnly` skips, `show system subsystem list | json` polling before and after hold (`JudgeRunningSet`), hold-time boundary validation (`ValidateHoldTime`), clean `SIGTERM` stop, verdict classification (`JudgeCase`), and `selftest` (16/16 cases across 8 modes and both process modes). Added a symmetric non-zero fork exit warning in `Process.monitorCmd` and split `pluginExitGrace`/`pluginStopGrace` into `exit_grace_norace.go` (1s/3s) and `exit_grace_race.go` (5s/8s).
- **Phase 4 (`355f5af232`, `18120e030f`):** Fixed `(*Plugin).bridgeCallbackPanicError` (`pkg/plugin/sdk/sdk_dispatch.go`) so it keeps the panic value (still wrapping `rpc.ErrBridgeFailed`), logs the stack trace, and writes a recovered-panic crash record. Routed `sourcePolicyWorker.call`, `safeBridgeCallFor`, `safeDeliverBatch`, and `engineEventSubscribers.invokeHandler` onto `crashlog.RecordRecoveredPanic`. Marked `plan/journal/recovered-panic-loses-its-value.md` row fixed.
- **Phase 5 (`18120e030f`):** Implemented `SelectPlugins` (strict named lookup, `all`/`./...`/widened full scope with combined case, plugin-host/`cmd/ze` full-set trigger, `repochanged.Packages` plus batched `go list -deps` closure, and empty docs-only fast path), `AssembleCombined`/`RunCombinedCase`, and added `suiteSmoke = "smoke"` to `Suites` and `Gating` in `internal/le/test/functional/suites.go`.
- **Phase 6 (`c79a2cd820`, `02d43ed7f3`):** Added `<package>/testdata/smoke.ci` fixtures for all 97 registered shipped plugins (93 runnable fixtures plus 4 justified non-empty `# smoke-opt-out:` registrations: `bgp-capa`, `bgp-filter-loop`, `crashes`, `vpp`). Added `docs/architecture/testing/smoke-run.md` and updated `docs/functional-tests.md`, `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md`, `docs/plugin-development/testing.md`, `ai/patterns/plugin.md`, `ai/INDEX.md`, and the four subsystem doors.

### Bugs Found/Fixed
- `bridgeCallbackPanicError` (`pkg/plugin/sdk/sdk_dispatch.go`) dropped the recovered panic value and stack trace and wrote no crash record (`plan/journal/recovered-panic-loses-its-value.md`): fixed in `355f5af232`, covered by `TestBridgeCallbackPanicKeepsValueAndStack`.
- `Process.monitorCmd` (`internal/component/plugin/process/process.go`) did not log a `doctor-plugin-crashed` warning when a forked plugin exited non-zero: fixed in `bd9ed84e4c`, covered by `TestMonitorCmdLogsNonZeroExitWarning`.
- Under `-race`, TSAN `racefini()` on forked `os.Exit(0)` could exceed the 1s `pluginExitGrace` and trigger `SIGKILL`: widened `-race` bounds in `exit_grace_race.go` (keeping `!race` 1s/3s unchanged in `exit_grace_norace.go`) in `bd9ed84e4c`, covered by `TestPluginStopGraceExceedsExitGrace`.
- `docs/functional-tests.md` split the 28-suite release-gate sentence into three sentences during a concurrent STE edit (`b3554f4db4`), breaking `checkFunctionalTestsMD` (`./le doc yang-contract doc-drift`): restored the single-sentence `functional test target runs 28 suites: ... .` form in closure Commit A; `./bin/le-smoke/le doc yang-contract doc-drift` now reports `No documentation drift detected.`.

### Documentation Updates
- `docs/architecture/testing/smoke-run.md` (`02d43ed7f3`) -- smoke architecture, verbs, selection, combined case, verdict priority, directives, and `fakecrash` selftest (`actions.go`, `register.go`, `discover.go`, `select.go`, `combine.go`, `build.go`, `runner.go`, `config_inject.go`, `verdict.go`, `types.go`, `selftest.go`, `crashsig.go`, `suites.go`, `fakecrash.go`, `system.go`, `runtime_inspect.go`).
- `docs/architecture/diagnostics/crash-capture.md` (`355f5af232`) -- recovered-panic table for the four plugin-boundary recovery sites (`sdk_dispatch.go`, `sdk_source_policy.go`, `delivery.go`, `engine_event.go`).
- `docs/architecture/api/process-protocol.md` (`355f5af232`, `bd9ed84e4c`) -- callback/source-policy panic recovery and `-race` `pluginExitGrace` bounds (`exit_grace_norace.go`, `exit_grace_race.go`, `process.go`).
- `docs/architecture/api/ipc_protocol.md`, `docs/guide/command-reference.md`, `docs/architecture/api/commands.md` (`039d46532f`, `9f4fb67c91`) -- `process-mode` and `pid` fields on `system subsystem list` and `show system subsystem list` (`system.go`, `cmd/show/system.go`).
- `docs/functional-tests.md`, `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md`, `docs/plugin-development/testing.md`, `ai/patterns/plugin.md`, `ai/INDEX.md`, `ai/doors/{le-tooling,plugin-infra,system-plugins,bgp-plugins}.md` (`02d43ed7f3`, `b3554f4db4`, closure Commit A) -- smoke suite documentation, fixture contract, and door gates.
- `website/changes/fragments/plugin-smoke-run.md` (closure Commit A) -- operator news fragment.
- `./bin/le-smoke/le doc check all`: YANG/handler contract (582 commands), command usage contract, command help shape, source anchors (6589 code paths), rules checks (35 rules), digest anchors (3184 anchors), and `./bin/le-smoke/le doc yang-contract doc-drift` (`No documentation drift detected.`) all pass.

### Deviations from Plan
- Split `pluginExitGrace` / `pluginStopGrace` into `exit_grace_norace.go` (`!race`: 1s/3s) and `exit_grace_race.go` (`race`: 5s/8s) and added a symmetric non-zero exit warning in `Process.monitorCmd` (`bd9ed84e4c`) so `-race` separate-process plugins exit cleanly and `unclean-stop (external)` surfaces identically to in-daemon mode.
- Per approved Choice C-1(a) (2026-12-07), separate-process defects for the 18 system plugins without `RunsInProcessOnly` stay tracked in `plan/post-release/engineering/spec-system-plugins-in-process-only.md` rather than adding opt-outs to those fixtures.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `docs/functional-tests.md` split the 28-suite release-gate list across three sentences during STE rewriting (`b3554f4db4`) | `checkFunctionalTestsMD` (`internal/le/doc/yangcontract/drift.go`) requires the exact pattern `functional test target runs N suites: a, b, c.` | `./bin/le-smoke/le doc check all` during closure Step 4 | Restored the single-sentence suite list in `docs/functional-tests.md` and verified `./bin/le-smoke/le doc yang-contract doc-drift` reports zero drift |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `./le test smoke` with fixed verbs `run` (`plugin <name>`), `all`, `check`, `selftest` | Done | `internal/le/test/smoke/actions.go`, `register.go`, `internal/le/register.go` | Verified by `./le cli grammar` and unit tests |
| Registry-driven fixture discovery and completeness check across shipped plugins | Done | `internal/le/test/smoke/discover.go` (`DiscoverPlugins`, `CheckFixtures`) | 97 shipped plugins checked (`exit 0`) |
| Both in-daemon and separate-process (`bus endpoint ... process separate`) modes; `RunsInProcessOnly` skip | Done | `internal/le/test/smoke/runner.go`, `config_inject.go` | Preserves compiled identity and skips `RunsInProcessOnly` |
| Shared `crashsig` single declaration for `stressrepro` and `smoke` | Done | `internal/le/test/crashsig/crashsig.go`, `internal/le/test/stressrepro/run.go` | Covered by `TestStressReproReadsSharedCrashSignatures` |
| Fix `bridgeCallbackPanicError` and 4 ad-hoc recover sites onto `crashlog.RecordRecoveredPanic` | Done | `pkg/plugin/sdk/sdk_dispatch.go`, `sdk_source_policy.go`, `internal/component/plugin/process/delivery.go`, `internal/component/plugin/server/engine_event.go` | Journal row `recovered-panic-loses-its-value.md` marked fixed |
| Add `process-mode` and `pid` to `SystemSubsystemListResponse` and verify via daemon dispatcher | Done | `internal/component/plugin/server/system.go`, `ze-system-cmd.yang`, `ze-cli-show-cmd.yang`, `internal/le/test/smoke/verdict.go` | Covered by unit, parity, and `test/plugin/subsystem-list-mode.ci` |
| Day-to-day dependency-closure selection, `all` / `./...` combined case, `Suites` + `Gating` entry | Done | `internal/le/test/smoke/select.go`, `combine.go`, `internal/le/test/functional/suites.go` | 28 gating suites (`TestEveryGatingNameIsASuite` approved) |
| `fakecrash` selftest plugin and 97 per-plugin `testdata/smoke.ci` fixtures | Done | `internal/test/plugins/fakecrash/`, 97 `<pkg>/testdata/smoke.ci` | 16/16 live selftest pass; 97/97 `smoke check` pass |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/le/test/smoke/discover.go` (`CheckFixtures`), `TestSmokeCheckRefusesPluginWithoutFixture` | Missing fixture fails non-zero naming plugin, package, expected path |
| AC-2 | Done | `internal/le/test/smoke/discover.go` (`ParseFixtureDirectives`), `TestSmokeCheckRefusesEmptyOptOutReason` | Empty/whitespace `# smoke-opt-out:` refused |
| AC-3 | Done | `internal/test/plugins/fakecrash/fakecrash.go` (`runModeA`), `TestSmokeVerdictFailsOnCrashSignature`, `TestSmokeSelftestEveryModeRed` | Unrecovered goroutine panic caught with `panic:` signature |
| AC-4 | Done | `internal/test/plugins/fakecrash/fakecrash.go` (`runModeB`), `TestSmokeVerdictFailsOnCrashRecord`, `TestSmokeSelftestEveryModeRed` | Recovered panic caught via `ze.crash.dir` quoting panic value |
| AC-5 | Done | `internal/test/plugins/fakecrash/fakecrash.go` (`modeImmediateExit`), `TestSmokeVerdictFailsOnAbsentPlugin`, `TestSmokeSelftestEveryModeRed` | Never-started plugin caught as absent from running set |
| AC-6 | Done | `internal/test/plugins/fakecrash/fakecrash.go` (`runModeD`), `internal/le/test/smoke/build.go` (`BuildRaceDUT`), `TestSmokeSelftestEveryModeRed` | `-race` catches `DATA RACE` signature on stderr |
| AC-7 | Done | `internal/le/test/smoke/verdict.go` (`JudgeCase`), `TestSmokeVerdictFailsOnAbsentPlugin`, `TestSmokeSelftestEveryModeRed` (`refuse`) | Configure refusal caught as `startup-refusal` with evidence path |
| AC-8 | Done | `internal/le/test/smoke/verdict.go` (`JudgeCase`), `internal/component/plugin/process/process.go` (`monitorCmd`), `TestSmokeVerdictFailsOnUncleanStop`, `TestSmokeSelftestEveryModeRed` (`unclean-stop`) | Non-zero exit or stop timeout fails case |
| AC-9 | Done | `internal/le/test/smoke/runner.go` (`runDaemonLifecycle`), `TestSmokeVerdictFailsOnUncleanStop`, `TestSmokeSelftestEveryModeRed` (`mid-hold-exit`) | Post-hold `show system subsystem list` catches mid-hold exit |
| AC-10 | Done | `internal/le/test/smoke/selftest.go` (`RunSelftest`), `TestSmokeSelftestEveryModeRed` | `clean` passes in both internal and external modes |
| AC-11 | Done | `internal/le/test/smoke/runner.go` (`RunCase`), `config_inject.go` (`InjectSeparateProcessConfig`), `TestSmokeSkipsSeparateProcessForInProcessOnly` | Forkable plugins run both modes; `RunsInProcessOnly` skips external visibly |
| AC-12 | Done | `internal/le/test/smoke/select.go` (`selectByDependencyClosure`), `TestSmokeSelectsCasesFromPublishedScope` | Single-plugin closure selects only that plugin |
| AC-13 | Done | `internal/le/test/smoke/select.go` (`isPluginHostOrDaemonPackage`), `TestSmokeSelectsEveryCaseForPluginHost` | `internal/component/plugin/` or `cmd/ze` selects all plugins |
| AC-14 | Done | `internal/le/test/smoke/select.go` (`SelectPlugins`), `combine.go` (`AssembleCombined`, `RunCombinedCase`), `TestSmokeSelectsCasesFromPublishedScope`, `TestSmokeCombineSkipsNonCombinableFixture` | `all` and `./...` select full set plus combined case honoring `# smoke-no-combine:` |
| AC-15 | Done | `internal/le/test/smoke/actions.go` (`RunSmoke`), `select.go` (`SelectionEmpty`), `TestSmokeSelectsNothingForDocsOnlyChange` | Docs-only change skips build and exits 0 with clear message |
| AC-16 | Done | `pkg/plugin/sdk/sdk_dispatch.go` (`bridgeCallbackPanicError`), `TestBridgeCallbackPanicKeepsValueAndStack` | Preserves panic value, `rpc.ErrBridgeFailed` wrap, stack log, crash record |
| AC-17 | Done | `pkg/plugin/sdk/sdk_source_policy.go`, `internal/component/plugin/process/delivery.go`, `internal/component/plugin/server/engine_event.go`, `TestSourcePolicyPanicWritesCrashRecord`, `TestDeliveryRecoverWritesCrashRecord`, `TestEngineEventHandlerPanicWritesCrashRecord` | All 4 sites record crash file with value and stack and keep existing returns and codes |
| AC-18 | Done | `internal/le/test/smoke/runner.go` (`RunCase`), `TestSmokeSkipsSeparateProcessForInProcessOnly` (`needs-linux-skipped-on-non-linux`) | Non-Linux host skips `option=needs-linux` visibly |
| AC-19 | Done | `internal/component/plugin/server/system.go` (`SystemSubsystemListResponse`), `TestSubsystemListRowCarriesProcessMode`, `test/plugin/subsystem-list-mode.ci` | Adds `process-mode` (`internal`/`external`) and live forked `pid`; omits `pid` in-daemon |
| AC-20 | Done | `internal/component/cmd/show/system.go`, `internal/component/plugin/server/system.go`, `TestShowSystemSubsystemListMatchesSystemSubsystemList`, `test/plugin/subsystem-list-mode.ci` | Both commands return identical rows from one builder |
| AC-21 | Done | `test/plugin/subsystem-list-mode.ci` | Live `ze cli -c` dispatch through daemon returns live rows on both commands and `\| table` |
| AC-22 | Done | `internal/le/test/smoke/verdict.go` (`JudgeRunningSet`), `runner.go` (`pollRunningSet`), `TestSmokeStartedCheckReadsRunningSet` | Started and post-hold checks strictly verify `stage`, `running`, `process-mode`, and live `pid` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestSmokeCheckRefusesPluginWithoutFixture` | Done | `internal/le/test/smoke/check_test.go` | Exact name |
| `TestSmokeCheckRefusesEmptyOptOutReason` | Done | `internal/le/test/smoke/check_test.go` | Exact name |
| `TestSmokeSelectsCasesFromPublishedScope` | Done | `internal/le/test/smoke/select_test.go` | Exact name |
| `TestSmokeSelectsEveryCaseForPluginHost` | Done | `internal/le/test/smoke/select_test.go` | Exact name |
| `TestSmokeSelectsNothingForDocsOnlyChange` | Done | `internal/le/test/smoke/select_test.go` | Exact name |
| `TestSmokeSkipsSeparateProcessForInProcessOnly` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name |
| `TestSmokeVerdictFailsOnCrashRecord` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name |
| `TestSmokeVerdictFailsOnCrashSignature` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name |
| `TestSmokeVerdictFailsOnUncleanStop` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name |
| `TestSmokeVerdictFailsOnAbsentPlugin` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name |
| `TestSmokeStartedCheckReadsRunningSet` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name |
| `TestSmokeHoldTimeValidation` | Done | `internal/le/test/smoke/verdict_test.go` | Exact name (boundary coverage) |
| `TestBridgeCallbackPanicKeepsValueAndStack` | Done | `pkg/plugin/sdk/sdk_panic_recovery_test.go` | Exact name |
| `TestSourcePolicyPanicWritesCrashRecord` | Done | `pkg/plugin/sdk/sdk_panic_recovery_test.go` | Exact name |
| `TestDeliveryRecoverWritesCrashRecord` | Done | `internal/component/plugin/process/delivery_panic_test.go` | Exact name |
| `TestEngineEventHandlerPanicWritesCrashRecord` | Done | `internal/component/plugin/server/engine_event_panic_test.go` | Exact name |
| `TestStressReproReadsSharedCrashSignatures` | Done | `internal/le/test/stressrepro/crashsig_test.go` | Exact name |
| `TestSubsystemListRowCarriesProcessMode` | Done | `internal/component/plugin/server/system_test.go` | Exact name |
| `TestShowSystemSubsystemListMatchesSystemSubsystemList` | Done | `internal/component/cmd/show/system_test.go` | Exact name |
| `TestAutoloadSkippedWhenSeparateEndpointConfigured` | Done | `internal/component/plugin/server/autoload_separate_test.go` | Exact name |
| `TestSmokeSelftestEveryModeRed` | Done | `internal/le/test/smoke/selftest_test.go` | Exact name |
| `subsystem-list-mode` | Done | `test/plugin/subsystem-list-mode.ci` | Functional test |
| `fakecrash` selftest fixture | Done | `internal/test/plugins/fakecrash/testdata/smoke.ci` | 16/16 live selftest cases |
| 97 shipped plugin fixtures | Done | `<plugin package>/testdata/smoke.ci` | All 97 registered plugins covered |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/le/test/smoke/*` (15 Go files), `internal/le/register.go` | Done | Matches `## Subsystems changed` (`18120e030f`) |
| `internal/le/test/crashsig/*` (2 Go files), `internal/le/test/stressrepro/*` (2 Go files) | Done | Matches `## Subsystems changed` (`18120e030f`) |
| `internal/le/test/functional/suites.go`, `functional_test.go` | Done | Matches `## Subsystems changed` (`18120e030f`) |
| `internal/test/plugins/fakecrash/*` (4 files), `internal/test/plugins/all/all.go` | Done | Matches `## Subsystems changed` (`18120e030f`) |
| `pkg/plugin/sdk/sdk_dispatch.go`, `sdk_source_policy.go`, `sdk_panic_recovery_test.go` | Done | Matches `## Subsystems changed` (`355f5af232`) |
| `internal/component/plugin/process/delivery.go`, `delivery_panic_test.go`, `process.go`, `manager.go`, `exit_grace_norace.go`, `exit_grace_race.go`, `fork_exit_status_test.go` | Done | Matches `## Subsystems changed` (`355f5af232`, `bd9ed84e4c`) |
| `internal/component/plugin/server/engine_event.go`, `engine_event_panic_test.go`, `system.go`, `system_test.go`, `autoload_separate_test.go`, `doctor_producer_lines_test.go` | Done | Matches `## Subsystems changed` (`355f5af232`, `039d46532f`, `bd9ed84e4c`) |
| `internal/component/cmd/show/system_test.go`, `yang/ze-cli-show-cmd.yang`, `internal/core/ipc/yang/ze-system-cmd.yang` | Done | Matches `## Subsystems changed` and TDD Plan (`039d46532f`) |
| `test/plugin/subsystem-list-mode.ci` + 97 `<plugin>/testdata/smoke.ci` fixtures | Done | Matches `## Subsystems changed` (`039d46532f`, `c79a2cd820`) |
| `plan/journal/recovered-panic-loses-its-value.md`, docs, doors, `website/changes/fragments/plugin-smoke-run.md` | Done | Journal, docs, and news fragment complete |

### Audit Summary
- **Total items:** 54 (8 Task requirements, 22 ACs, 24 TDD/functional test entries)
- **Done:** 54
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: `-race` exit grace split + symmetric `monitorCmd` warning; C-1(a) 18 system plugins tracked in `spec-system-plugins-in-process-only.md`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Every registered shipped plugin carries its own `testdata/smoke.ci` fixture and a check refuses any plugin without one or with an empty opt-out | Automated gate + unit tests | `./le test smoke check` exited 0 (`97 plugins checked`) in `c79a2cd820`; `TestSmokeCheckRefusesPluginWithoutFixture` and `TestSmokeCheckRefusesEmptyOptOutReason` (`internal/le/test/smoke/check_test.go`) |
| Smoke harness detects every crash, recovered panic, data race, unstarted plugin, config refusal, mid-hold exit, and unclean stop in both process modes, while passing clean plugins | End-to-end fault-injection selftest (`-race`) | `./le test smoke selftest` passed 16/16 cases (`mode-a`, `mode-b`, `mode-c`, `mode-d`, `refuse`, `mid-hold-exit`, `unclean-stop`, `clean` x `internal`/`external`, `18120e030f`); guarded by `TestSmokeSelftestEveryModeRed` (`internal/le/test/smoke/selftest_test.go`) |
| Day-to-day `./le test smoke run` runs only change-reached or named plugins, while `all` / `./...` runs the full set plus combined case | Unit tests + functional suite registration | `TestSmokeSelectsCasesFromPublishedScope`, `TestSmokeSelectsEveryCaseForPluginHost`, `TestSmokeSelectsNothingForDocsOnlyChange`, `TestSmokeCombineSkipsNonCombinableFixture` (`internal/le/test/smoke/select_test.go`); `suiteSmoke` in `Gating` and `Suites` (`internal/le/test/functional/suites.go`) |
| Running-set inspection reports `process-mode` (`internal`/`external`) and live forked `pid` identically across `show system subsystem list` and `system subsystem list` on every daemon command surface | Functional `.ci` test + unit parity tests | `test/plugin/subsystem-list-mode.ci` (`1/1 PASS`, `039d46532f`) asserting `ze cli -c` JSON and `\| table` output plus `/proc/<pid>` liveness; `TestSubsystemListRowCarriesProcessMode` and `TestShowSystemSubsystemListMatchesSystemSubsystemList` |
| Fix `bridgeCallbackPanicError` and 4 ad-hoc recover sites to keep panic value, log stack, and write recovered-panic crash records | Unit tests + live `mode-b` selftest | `TestBridgeCallbackPanicKeepsValueAndStack`, `TestSourcePolicyPanicWritesCrashRecord`, `TestDeliveryRecoverWritesCrashRecord`, `TestEngineEventHandlerPanicWritesCrashRecord` (`355f5af232`); `selftest` `mode-b` (internal + external) caught `BUG: fakecrash mode-b recovered callback panic` from `ze.crash.dir` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Separate-process support or `Registration.RunsInProcessOnly` declarations for the 18 system plugins that access same-process daemon state | Approved Choice C-1(a) (2026-12-07): keep those fixtures honest without opt-outs and track their separate-process resolution in the dedicated post-release spec | `plan/post-release/engineering/spec-system-plugins-in-process-only.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/plugin-smoke-run-031e7859-87b1-49b0-8a2b-c268c097e1c4.md` |
| `./le spec review check` | `review_gate: OK (144 code files, clean, hashes match tmp/review/plugin-smoke-run-031e7859-87b1-49b0-8a2b-c268c097e1c4.md)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 2 NOTEs in test-only smoke tooling) |
| Reviewer lenses used | logic+wiring, security+edge-cases, style-7q (`ze-go-style.md`), design-docs (21 derived pages), spec-completeness (`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE (doc-drift) | `docs/functional-tests.md` split the 28-suite release-gate sentence into three sentences, failing `checkFunctionalTestsMD` (`./le doc yang-contract doc-drift`) | `docs/functional-tests.md` | Restored single-sentence `functional test target runs 28 suites: ... .` form in closure Commit A; `./bin/le-smoke/le doc yang-contract doc-drift` now reports `No documentation drift detected.` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/test/smoke/` (15 files), `internal/le/test/crashsig/` (2 files), `internal/test/plugins/fakecrash/` (4 files) | Yes | Committed in `18120e030f`, verified present and type-checked by `gopls check` (43/43 Go files, 0 diagnostics) and `le go style check` (43/43 OK) |
| `test/plugin/subsystem-list-mode.ci` | Yes | Committed in `039d46532f` (168 lines), pinned in `tmp/review/plugin-smoke-run-031e7859-87b1-49b0-8a2b-c268c097e1c4.md` |
| 97 `<plugin package>/testdata/smoke.ci` fixtures | Yes | Committed in `c79a2cd820` (40 BGP, 15 non-BGP component, 42 system plugins), all 97 pinned in review artifact (144 total code files) |
| `docs/architecture/testing/smoke-run.md` and `website/changes/fragments/plugin-smoke-run.md` | Yes | `smoke-run.md` committed in `02d43ed7f3`; `plugin-smoke-run.md` created in closure Commit A and verified by `le doc ste check` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-2 | Missing fixture and empty `# smoke-opt-out:` refused | `internal/le/test/smoke/check_test.go` (`TestSmokeCheckRefusesPluginWithoutFixture`, `TestSmokeCheckRefusesEmptyOptOutReason`); `discover.go` (`CheckFixtures`, `ParseFixtureDirectives`); 97/97 `smoke check` pass |
| AC-3..AC-10 | All 7 fault modes fail with named evidence and clean mode passes in both process modes | `internal/le/test/smoke/selftest.go` (`selftestMatrix`, `RunSelftest`), `selftest_test.go` (`TestSmokeSelftestEveryModeRed`), `verdict_test.go` (4 verdict tests), `internal/test/plugins/fakecrash/fakecrash.go` |
| AC-11, AC-18 | Dual-mode execution, `RunsInProcessOnly` skip, `option=needs-linux` skip | `internal/le/test/smoke/runner.go` (`RunCase`), `config_inject.go` (`InjectSeparateProcessConfig`), `verdict_test.go` (`TestSmokeSkipsSeparateProcessForInProcessOnly`, `TestSmokeInjectSeparateProcessConfig`) |
| AC-12..AC-15 | Change-set closure selection, plugin-host/`cmd/ze` full-set trigger, combined case, empty docs-only fast path | `internal/le/test/smoke/select.go` (`SelectPlugins`), `combine.go` (`AssembleCombined`, `RunCombinedCase`), `select_test.go` (6 test functions) |
| AC-16..AC-17 | SDK bridge panic value/stack/crash record plus 4 recover sites record crash files | `pkg/plugin/sdk/sdk_dispatch.go`, `sdk_source_policy.go`, `internal/component/plugin/process/delivery.go`, `internal/component/plugin/server/engine_event.go`, verified by 4 unit tests in `355f5af232` |
| AC-19..AC-22 | `process-mode` plus forked `pid` on both subsystem-list commands and smoke running-set check | `internal/component/plugin/server/system.go` (`SystemSubsystemListResponse`), `system_test.go`, `cmd/show/system_test.go`, `test/plugin/subsystem-list-mode.ci`, `verdict.go` (`JudgeRunningSet`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le test smoke selftest` (16 cases, 8 modes x 2 process modes) | `internal/test/plugins/fakecrash/testdata/smoke.ci` | Yes: read file; exercises `ze start running.conf`, `bus { endpoint fakecrash { internal fakecrash; } }`, and `show system subsystem list \| json` |
| `show system subsystem list` & `system subsystem list` (`\| json` & `\| table`) | `test/plugin/subsystem-list-mode.ci` | Yes: read file; boots in-daemon `in-hostname` (`bgp-hostname`) and separate-process `my-ddos` (`ddos-flowspec`), checks JSON parity, `/proc/<pid>`, and `\| table` |
| Shipped plugin smoke fixtures (97 registered plugins) | 93 runnable `<pkg>/testdata/smoke.ci` + 4 justified opt-outs (`bgp-capa`, `bgp-filter-loop`, `crashes`, `vpp`) | Yes: read all 4 opt-out registrations (`RunEngine` no-op / post-release VPP); `le repo check` reports 0 unwired symbols in spec packages |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `selftest` `mode-b` (external) wrote `BUG: fakecrash mode-b recovered callback panic` into the case's isolated `ze.crash.dir` (`18120e030f`) |
| A-2 | confirmed | `selftest` `clean` (external) and representative named runs (`bgp-hostname`, `bgp-rib`, `sysctl`, `rib`, `static`, `ddos-flowspec`) passed both modes; non-forkable system plugins surface honestly per C-1(a) |
| A-3 | confirmed | `TestAutoloadSkippedWhenSeparateEndpointConfigured` (`internal/component/plugin/server/autoload_separate_test.go`) and separate-process runs pass without duplicate copies |
| A-4 | confirmed | `./le test smoke check` verified 97 shipped registrations and excluded `zetest`-only `fakecrash` |
| A-5 | confirmed | All 97 fixtures configure shortest YANG timers and name woken workers; `TestRepositoryConfigsValidate` passed (`c79a2cd820`) |
| A-6 | confirmed | `test/plugin/subsystem-list-mode.ci`, `selftest` clean (internal + external), and named runs observed every started plugin in `show system subsystem list` |
| A-7 | confirmed | `pkg/plugin/sdk` imports `internal/core/crashlog` with zero import cycle; `gopls check`, `go test -race ./pkg/plugin/sdk/`, and scoped lint passed (`355f5af232`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| CLI / API / IPC (`process-mode`, `pid` on subsystem list) | `docs/guide/command-reference.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/commands.md` verified against `SystemSubsystemListResponse` (`internal/component/plugin/server/system.go`) and `pluginProcessMode` (`runtime_inspect.go`) | Yes |
| Plugin SDK / crash capture (recover sites + `-race` exit grace) | `docs/architecture/api/process-protocol.md`, `docs/architecture/diagnostics/crash-capture.md` verified against `sdk_dispatch.go`, `sdk_source_policy.go`, `delivery.go`, `engine_event.go`, `exit_grace_*.go` | Yes |
| Test infrastructure, doors, and plugin pattern | `docs/architecture/testing/smoke-run.md`, `docs/functional-tests.md` (drift fixed in closure), `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md`, `docs/plugin-development/testing.md`, `ai/patterns/plugin.md`, `ai/INDEX.md`, `ai/doors/{le-tooling,plugin-infra,system-plugins,bgp-plugins}.md` | Yes |
| All `No` categories (feature scope, config syntax, wire format, RFCs, comparison, route metadata, metrics, shipped inventory) | Verified against `plugin-smoke-run-stat.txt`: no `features/*.md`, no config YANG syntax change, no BGP wire/RFC/metadata/metrics change, `fakecrash` is `zetest`-only | Yes |
| Automated doc gates | `./bin/le-smoke/le doc check all` (6589 source anchors, 582 YANG commands, 3184 digest anchors) and `./bin/le-smoke/le doc yang-contract doc-drift` (`No documentation drift detected.`) | Yes |
