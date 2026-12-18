# Plugin Smoke Run Architecture

`./le test smoke` starts each registered shipped plugin from its own `.ci`
fixture and verifies it reaches `Running` through the daemon dispatcher. It
holds the plugin while background workers run and stops it with `SIGTERM`. Any
crash, data race, startup refusal, mid-hold exit, or unclean stop fails the
case.

## Command Verbs

`le test smoke` accepts four fixed action verbs in token position 3. Bare
`./le test smoke` prints action help.

| Command | Purpose |
|---------|---------|
| `./le test smoke run` | Run plugins whose dependency closure intersects the change set |
| `./le test smoke run plugin <name>...` | Run one or more named registered plugins (`plugin` repeats) |
| `./le test smoke all` | Run every registered shipped plugin plus the combined case (release and CI only) |
| `./le test smoke check` | Check that every registered shipped plugin has `<package>/testdata/smoke.ci` with valid directives |
| `./le test smoke selftest` | Run the `zetest`-only `fakecrash` plugin through every failure class and clean mode |

`pluginCandidates` derives shell completion values for `plugin <name>` from
`registry.All()` sorted by plugin name. `register.go` registers the area in
`leroot.GroupSuite`.

`run`, `all` and `selftest` each compile a race-enabled `ze` and start plugins,
so each declares itself heavy (`leaction.Action.Heavy`) and the dispatcher takes
one job slot before it runs. A smoke run started by `./le test functional
gating` runs inside the slot that run holds. `check` reads fixture files only
and takes no slot.
<!-- source: internal/le/test/smoke/actions.go -- actions, Actions, Answer, pluginCandidates -->
<!-- source: internal/le/test/smoke/register.go -- init -->

## Population and Fixture Discovery

The smoke harness never carries a hand-written list of plugin names. `le` links
`internal/component/plugin/all`, so `DiscoverPlugins` reads `registry.All()` to
enumerate the live shipped population. Because `le` compiles without the
`zetest` build tag, test-only plugins under `internal/test/plugins/` stay
outside the shipped population by construction.

For each registration, `resolvePluginPackage` inspects `reg.RunEngine` with
`runtime.FuncForPC` and maps its compile-time source path back to the checkout
root. `FixturePath` resolves the plugin's fixture to
`<PackageDir>/testdata/smoke.ci`. This works for uncommitted plugins in the
working tree as well as committed ones.
<!-- source: internal/le/test/smoke/discover.go -- DiscoverPlugins, resolvePluginPackage, FixturePath, CheckFixtures -->

## Plugin Selection and Combined Case

`SelectPlugins` chooses the plugin set in strict priority order:

1. **Explicit names (`plugin <name>`):** Looks up every name in
   `registry.All()`. Unknown names fail closed with an error and are never
   interpreted as filesystem paths.
2. **Full population (`all`, published `./...`, or widened scope):** Selects
   every registered plugin and enables the combined case (`IncludeCombined`).
3. **Plugin-host or daemon-entry changes:** Any changed package under
   `internal/component/plugin` or `cmd/ze` selects every registered plugin
   individually and does not enable the combined case.
4. **Dependency-closure intersection:** Queries changed packages through
   `repochanged.Packages` (honoring `ZE_VERIFY_SCOPE_PACKAGES` or the
   working-tree diff). A batched `go list` under the DUT build tags resolves
   each plugin's transitive `.Deps`. Any plugin whose package or `.Deps`
   intersects the changed set is selected.
5. **Empty intersection:** When no plugin's closure intersects the changed set
   (for example a docs-only change), `RunSmoke` skips the DUT build and exits 0
   with zero cases run.

In `internal/le/test/functional/suites.go`, `smoke` is registered in both
`Suites` and `Gating` with arguments `smoke run`, so gating runs feed it the
published `ZE_VERIFY_SCOPE_PACKAGES` scope.
<!-- source: internal/le/test/smoke/select.go -- SelectPlugins, selectNamedPlugins, resolveChangedScope, selectByDependencyClosure, listPackageDeps -->
<!-- source: internal/le/test/functional/suites.go -- Suites, Gating -->

When `IncludeCombined` is true, `AssembleCombined` reads every selected fixture
that is not opted out, marked `# smoke-no-combine:`, or skipped by
`option=needs-linux`. `mergeCombinedConfigs` merges their `running.conf` files
under one shared `system { authentication ... }` and `environment { ssh ... }`
header. Fixtures that reference `$PORT` each receive a dedicated port lease.
`RunCombinedCase` then verifies every merged subsystem reaches `Running`
together in one daemon instance.
<!-- source: internal/le/test/smoke/combine.go -- AssembleCombined, mergeCombinedConfigs, RunCombinedCase, JudgeCombinedRunningSet -->

## DUT Build and Process Modes

Once per run with at least one runnable case, `BuildRaceDUT` updates the YANG
build cache and compiles one `-race` `ze` binary into session scratch
(`CGO_ENABLED=1`). `smokeDUTTags` sets `ze_core`, `ze_distro`, `ze_setup`,
`zetest`, every feature gate in `feature-gates.txt`, and `ZE_TAGS`.
The race detector needs a C compiler, which the QEMU guest does not carry, so
`./le test qemu all` lists `smoke` among its exclusions and the suite runs on
the host (`docs/architecture/testing/qemu-integration.md`, "Suites the guest
does not run").
<!-- source: internal/le/test/smoke/build.go -- BuildRaceDUT, smokeDUTTags -->
<!-- source: internal/le/test/qemu/alltests.go -- excludedSuites -->

`RunSmoke` executes each runnable plugin in two process modes:

- **In-daemon (`internal`):** Runs the fixture's `running.conf` as written.
- **Separate-process (`external`):** Unless `RunsInProcessOnly` is true on the
  registration, `InjectSeparateProcessConfig` structurally rewrites
  `running.conf` to add or update
  `bus { endpoint <name> { internal <name>; process separate; } }`. This keeps
  compiled plugin identity and grants intact and suppresses duplicate
  config-root autoload.

When a registration declares `RunsInProcessOnly: true`, `RunCase` runs the
in-daemon case and reports separate-process as `SKIP` (`RunsInProcessOnly`):
config validation refuses `process separate;` for that plugin, so there is no
forked run to judge. A plugin that does not declare it and exits without a word
fails as `absent-plugin` or `startup-refusal`. Each case leases ports through `runner.LeaseTestPorts` and starts background
helpers and the daemon through `runner.StartServerProcess`. The daemon's
`ZE_CRASH_DIR` stays isolated from the CLI probe's `cli-crashes` directory.

Up to `runner.DefaultParallelConcurrent` (6) plugins run at once, and one
worker runs both modes of its plugin in turn, because the two share that
plugin's fixed ports and host state. The combined case runs alone, after them.
When more than one worker runs, the case budget and the stop bound are
multiplied by `runner.ParallelTimeoutHeadroom`, and every process of the case
receives that factor and a plugin startup stall window derived from the case
budget. The hold window is never widened or shortened. It is the time a
background worker is observed, and no state marks its end: a crash in a timer or
a goroutine can come at any moment after `Running`.

When the run is stopped (`SIGTERM` from the suite budget, or `SIGINT`), each
case it had not started reports `NOT RUN` with the cause and is counted apart
from the failures. A case that was running keeps its failure, with the stop
named before the detail, because a crash it already recorded is real. A run with
a case not run never passes.
<!-- source: internal/le/test/smoke/cases.go -- notRunResult, blameStoppedRun -->
<!-- source: internal/le/test/smoke/cases.go -- runPluginCases, caseWorkers, caseHeadroom, concurrencyEnv -->
<!-- source: internal/le/test/smoke/actions.go -- RunSmoke -->
<!-- source: internal/le/test/smoke/runner.go -- RunCase, executeLiveCase, materializeCaseTmpfs, runDaemonLifecycle -->
<!-- source: internal/le/test/smoke/config_inject.go -- InjectSeparateProcessConfig, ExtractEndpointName -->

## Running-Set Verification and Hold Window

The harness never scrapes debug logs to decide whether a plugin started or
forked. After the daemon signals readiness (`Ze running.` or `ZE_READY_FILE`),
`pollRunningSet` polls `ze cli -c "show system subsystem list | json"` through
the shared daemon dispatcher. `show system subsystem list` is answered by
`SystemSubsystemListResponse`, which emits
`process-mode` (`internal` or `external` from `pluginProcessMode`) and, when
forked, the live child `pid`.

`JudgeRunningSet` requires the plugin's row (matched by endpoint name) to report
`stage == "Running"`, `running == true`, and the expected `process-mode`:

- For `internal`, `pid` MUST be 0 (omitted in JSON).
- For `external`, `pid` MUST be positive and alive (`IsLivePID`).

After startup verification passes, the harness holds the daemon for the hold
window (default `3s`, bounded by `[1s, caseBudget - stopBound]`, checked by
`ValidateHoldTime`). It then queries `show system subsystem list | json` again
to catch mid-hold exits. Finally, it sends `SIGTERM` and waits up to `stopBound`
(default `10s`) for clean exit code 0.
<!-- source: internal/le/test/smoke/runner.go -- pollRunningSet, runDaemonLifecycle, resolveCaseTimings -->
<!-- source: internal/le/test/smoke/verdict.go -- JudgeRunningSet, IsLivePID -->
<!-- source: internal/le/test/smoke/discover.go -- MinHoldTime, DefaultHoldTime, DefaultCaseBudget, DefaultStopBound, ValidateHoldTime -->
<!-- source: internal/component/plugin/server/system.go -- SystemSubsystemListResponse -->
<!-- source: internal/component/plugin/server/runtime_inspect.go -- pluginProcessMode -->

## Crash Evidence and Verdict Rules

Each case gives the daemon (and any forked `ze plugin <name>` child) its own
`ZE_CRASH_DIR`. `InspectCrashDir` scans that directory for:

1. `crash-*-recovered.log` files written by `taskguard` and recovered-panic
   boundaries (`crashlog.RecordRecoveredPanic`).
2. `crash-*.log` files from unrecovered crashes.
3. Files under `.pending/` that received runtime crash output after the
   `=== Runtime Output ===` header written by `crashlog.Init`.

`JudgeCase` also checks daemon stderr against the eight runtime crash signatures
in `internal/le/test/crashsig/crashsig.go` (shared with
`internal/le/test/stressrepro`). The list covers `slice bounds out of range`,
`panic:`, `fatal error:`, `DATA RACE`, `runtime error:`, `index out of range`,
`invalid memory address`, and `nil pointer dereference`.

`JudgeCase` classifies failures in strict priority order:

| Priority | `FailureClass` | Trigger |
|----------|----------------|---------|
| 1 | `crash-record` | Recovered panic file (`crash-*-recovered.log`) or unreadable `ze.crash.dir` |
| 2 | `crash-signature` | Any `crashsig` marker matched on daemon stderr |
| 3 | `crash-record` | Non-recovered `crash-*.log` or populated `.pending/` crash file |
| 4 | `startup-refusal` | Daemon exited before ready (or failed startup) with a configure/validation refusal marker on stderr |
| 5 | `absent-plugin`, `wrong-process-mode`, `missing-pid` | Daemon exited early or plugin failed `JudgeRunningSet` |
| 6 | `mid-hold-exit` | Daemon exited during hold or plugin disappeared from post-hold `show system subsystem list` |
| 7 | `stop-timeout` | Daemon did not exit within `stopBound` after `SIGTERM` |
| 8 | `unclean-stop` | Daemon exited non-zero after `SIGTERM` or stderr reported a non-zero plugin exit |

At precheck time, a missing fixture fails with `missing-fixture`, and an invalid
directive or unparseable `.ci` fails with `startup-refusal`. Failing cases
retain their scratch directory and write `daemon.stderr.log` so every failure
reports an evidence path.
<!-- source: internal/le/test/smoke/verdict.go -- InspectCrashDir, JudgeCase -->
<!-- source: internal/le/test/smoke/types.go -- FailureClass, CaseVerdict -->
<!-- source: internal/le/test/crashsig/crashsig.go -- All, Match, MatchLine -->

## Fixture Directives

`ParseFixtureDirectives` parses three comment directives outside `tmpfs=` and
`stdin=` blocks in `<package>/testdata/smoke.ci`:

| Directive | Meaning | Validation |
|-----------|---------|------------|
| `# smoke-opt-out: <reason>` | Skip the plugin in smoke runs (for review judgment only, never for a crashing plugin) | Non-empty reason required |
| `# smoke-hold: <duration>` | Override the default `3s` hold window for this fixture | Valid Go duration in `[1s, caseBudget - stopBound]` |
| `# smoke-no-combine: <reason>` | Exclude the fixture from the combined case and keep its individual runs | Non-empty reason required |

Standard `.ci` skip options apply as well. A fixture carrying
`option=needs-linux` reports a visible `SKIP` with reason `needs-linux` on
non-Linux hosts and executes on Linux.
<!-- source: internal/le/test/smoke/discover.go -- ParseFixtureDirectives, ValidateHoldTime -->
<!-- source: internal/le/test/smoke/actions.go -- precheckPluginFixture -->

## Selftest (`fakecrash`)

`internal/test/plugins/fakecrash` is a test-only plugin linked solely under the
`zetest` build tag (`internal/test/plugins/all/all.go`). It reads
`ZE_TEST_FAKECRASH_MODE` (`ze.test.fakecrash.mode`) and drives eight modes
through `internal/test/plugins/fakecrash/testdata/smoke.ci` in both `internal`
and `external` process modes (16 cases total):

| Mode | Injected fault | Expected verdict |
|------|----------------|------------------|
| `mode-a` | Unrecovered goroutine panic after 1 s | `crash-signature` quoting `panic:` |
| `mode-b` | Recovered callback panic through `taskguard` | `crash-record` quoting the panic value |
| `mode-c` | `RunEngine` returns 0 and does not start the handshake | `absent-plugin` or `startup-refusal` |
| `mode-d` | Unsynchronized write race between two goroutines | `crash-signature` quoting `DATA RACE` |
| `refuse` | `OnConfigure` returns an error | `startup-refusal` |
| `mid-hold-exit` | Reaches `Running` then exits during hold | `mid-hold-exit` |
| `unclean-stop` | `OnBye` fails and `RunEngine` returns 1 | `unclean-stop` |
| `clean` | Runs cleanly and exits 0 on `SIGTERM` | `PASS` |

`./le test smoke selftest` passes only when every fault mode fails with its
expected class and clean mode passes in both process modes.
<!-- source: internal/le/test/smoke/selftest.go -- RunSelftest, selftestMatrix, evaluateSelftestCase -->
<!-- source: internal/test/plugins/fakecrash/fakecrash.go -- runPlugin, startFault, runModeA, runModeB, runModeD, runMidHoldExit -->
<!-- source: internal/test/plugins/fakecrash/register.go -- EnvModeKey, init -->
