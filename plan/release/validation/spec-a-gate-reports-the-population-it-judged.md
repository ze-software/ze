# Spec: a gate reports the population it judged

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P0 |
| Subsystem | evidence |
| Release reason | Fail-open release boundary: GitHub CI is the release check, and its race pass answers green after racing only the packages the last push touched, so a data race anywhere else cannot turn it red. The scoped runners agents use as day-to-day evidence also answer success for a run that executed no test |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A run that examined nothing prints what a run over a healthy tree prints. This
spec was written on 2026-09-05 against three instances in the verify engine and
the QEMU run. Those are delivered (table below). On 2026-11-14 it was narrowed in
place to the residue: the scoped runners that carry an agent's evidence today
(`ai/META-DECISIONS.md`, "Ze is pre-release": the named tests, the packages, the
functional tests) and the per-stage output of GitHub CI, which is the release
check.

**The rule.** A verdict NAMES the population it judged. A judged population of
zero is `examined nothing`, a third verdict beside pass and fail. Each runner
DECLARES where an empty population is a legitimate answer; an undeclared zero is
a failure. The declaration lives on the runner's own row (the suite row, the
unit group row, the stage), never in a central list.

**What is unmet today, read at the producer on 2026-12-29 (`HEAD` `68df0d77ee`).**

1. The `.ci` runner answers success for a run that executed nothing.
   `RunCISubcommandInner` (`internal/test/cirunner/cirunner.go`, extracted from
   the 24-line wrapper `internal/test/cli/ci_runner.go`) and the `le test bgp`
   run paths (`zeTestRunSimpleTests` and `zeTestRunEncodingOrAPI` in
   `internal/test/cli/cmd_bgp.go`) print usage and return no error when the
   selection holds no test, so the process exits 0. `Runner.Run`
   (`internal/test/runner/runner.go`) logs `no tests selected` and returns true.
   `runTest` (`internal/test/runner/runner_exec.go`) returns true for a test with
   a skip reason, so a run whose every test skipped is a pass.
2. `./le test functional <suite>` and the gating run read only that exit code.
   `Execute` (`internal/le/test/functional/run.go`, via `runner.StartServerProcess`)
   and `runPrepared` hand `Run.Record` the suite's exit status and nothing else,
   so cause 1 reaches the gating verdict. `suiteSmoke` (`le test smoke run`,
   added to `Gating` in `internal/le/test/functional/suites.go`) prints its own
   `testsmoke.RunReport` instead of `Display.Summary` and legitimately runs zero
   plugins when no plugin directory changed.
3. `./le test unit <group>` reads only an exit code. The group action calls
   `gaterun.Run` (`internal/le/gaterun/gaterun.go`), whose `ActionReport` carries
   the action, the command and the code. `go test` exits 0 over a pattern whose
   packages hold no test, and over a package whose tests all skip. Meanwhile,
   `internal/le/runlog/runlog.go` (`PackageResults`) and
   `internal/le/test/qemu/alltests_unit.go` (`packageVerdicts`) maintain two
   separate parsers for `go test` package lines.
4. The QEMU run still passes an all-skipped suite and uncounted go test
   phases. `allTestsRun.suite` (`internal/le/test/qemu/alltests.go`) fails a
   suite that printed no summary line, but a suite that printed `pass 0/0`
   (every test skipped) has `suiteTally.Seen` true and keeps its exit code 0;
   `selectedStressCount` (`internal/le/test/qemu/alltests_stress.go`) consumes
   the same tally. The go test phases (`unitPhase` in `alltests_unit.go`,
   installer, and per-cap `integrationPhases`) leave `PhaseResult.Counted`
   false and are judged by exit code alone.
5. **CI's race pass judges only the push.** `.github/workflows/verify.yml` runs
   13 shards (`HeavyStages`, `STAGE_MINUTES=150`, `GO_TEST_TIMEOUT=40m`) over
   `./le verify list full`, each stage as its own `./le <action>` process, and
   never enters `runMode` (`internal/le/verify/engine/run.go`), so
   `publishChangeScope` never runs and `ZE_VERIFY_SCOPE_PACKAGES` is unset. With
   no published scope, `Selector.Select` (`internal/le/repo/changed/changed.go`)
   takes no `./...` widening and selects the Go files between `ResolveAnchor`'s
   anchor and HEAD. The workflow's step "Anchor the change set at the push or pull
   request base" sets that anchor to the push's `before` commit. So on a push to
   `main`, the three `verify deps unit-race-changed part <i> of 3` stages race the
   groups and packages of the Go files that push changed, plus the bare `ze_core`
   check on `./cmd/ze/hub`, and a push that changes no `.go` file races nothing
   and exits 0. Although the `raceParts` comment (`internal/le/verify/engine/stages.go`)
   was updated with whole-tree `verify` piece durations (`97m`, `33m`, `67m+`),
   CI still runs without `ZE_VERIFY_SCOPE_PACKAGES`, so a local full run races the
   whole tree while CI shards race only the push diff.
6. **The race pieces claim `Whole`.** `raceStages` declares them `Whole`
   because "a piece selects its groups from the anchor through the refs, not from
   the published scope", and `TestAFullIdentityStageTakesAPartialRunsVerdict`
   (`internal/le/verify/engine/carry_partial_test.go`) pins `JudgesInPart` as
   false for `raceStages()[0]`. In a changed or fast run the pieces race the
   change set only, yet `JudgesInPart` treats them as a full judgement, so a
   partial green can replace a full run's race red in the failure index.
   `TestAWholeStageReachesNoChangeScopeReader` (`internal/le/changescope_test.go`)
   misses it because its scan is package-granular and does not follow the call
   into `internal/le/repo/changed`.

**Delivered since this spec was written.** History only: each row's fix is at
its commit, and this spec owes it nothing.

| Original instance | Fix | Commit |
|-------------------|-----|--------|
| 1. `unit-race-changed` examined nothing in a detached worktree, because its population was the working tree | `Selector.Select` adds the Go files committed since `ResolveAnchor`'s anchor; an empty selection is `Report.Skipped` with a `Reason`, and an unresolved directory is a refusal | `1eb9e09b76`, `1122dcc7b0` |
| 2. A QEMU phase verdict was an exit code alone, so `ALL PHASES PASSED` rendered over phases that ran nothing | `PhaseResult` carries `Tests` and `Counted` from `suiteTally`; a suite with no summary line fails; `Planned` and `Unreached` name the population | `9000fbb335` |
| 3. The published packages answer had no in-run reader | `Scope.Resolve` reads it through `fromFile` for `repochanged.Packages` (the functional suite selection, `arch enumeration check`, the changed unit pass, `go lint run changed`), and `Selector.Select` reads its `./...` widening | `1eb9e09b76` and earlier |

The 2026-09-05 certificate work is removed, not delivered: the certificate
(`tmp/ze-verify.status`) gates nothing. `verificationState`
(`internal/le/commit/verification.go`) only reports it, `deriveDebt`
(`internal/le/commit/owed.go`) reads no verify record, and CI writes none.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/testing/verify-freshness-scope.md` - the change-set selection, the published scope, the race pieces and `Whole`
  → Decision: the full population is the release check and publishes `./...` and every feature tag, because a change set anchored on the upstream holds almost nothing over a pushed tree ("What a run publishes depends on its population")
  → Constraint: unset scope is the widest reading for every stage except the race pass, which then selects its own change set; that exception is cause 5
  → Constraint: `JudgesInPart` fails closed, and only a stage whose action judges its whole subject whatever scope was published may declare `Whole`
- [ ] `docs/architecture/testing/qemu-integration.md` - "A run says what it planned, what it reached, and how many tests ran"
  → Constraint: a suite that prints no summary line executed nothing and is a failure; the summary producer is `Display.Summary`
- [ ] `docs/architecture/testing/runner-architecture.md` - the `.ci` runner a suite runs on
  → Constraint: every suite prints its summary through one producer, so one reader of that line serves every consumer
- [ ] `docs/contributing/testing.md` - a gate accounts for every member it does not walk
  → Decision: the accounting is a set difference, never a count floor, and every member the walk missed owes a stated reason
- [ ] `docs/contributing/running-commands.md` - `./le test unit pkg` and its outcomes
  → Constraint: `ai/rules/commands.md` already tells the reader not to trust a runner's exit code because a runner that does not recognize its selector prints usage and exits 0; the output is what gets fixed (`ai/rules/writing.md`)

### RFC Summaries (Scope: protocol)
Not applicable. This spec changes no protocol behavior and no wire format.

**Key insights:** (minimal context to resume after compaction)
- `PkgReport.read` (`internal/le/test/unit/pkg.go`) already refuses exit 0 with no passed package as `no test ran`, exit 1. It is the shape the group action and the QEMU go test phases extend.
- `suiteTally` (`internal/le/test/qemu/alltests_tally.go`) already reads executed counts from the runner's summary line; the functional run needs the same reader, so it moves to the producer's side rather than being copied.
- CI bypasses `runMode`, so anything `runMode` does (scope publication, stage timing, the failure index) does not happen in CI.

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/test/runner/runner.go` - `Runner.Run` and `runSelected`: an empty selection logs `no tests selected` and returns true
- [ ] `internal/test/runner/runner_exec.go` - `runTest` sets `StateSkip` and returns true for a record with a `SkipReason`
- [ ] `internal/test/runner/display.go` - `Display.Summary` prints nothing when no test executed and none skipped
- [ ] `internal/test/cli/ci_runner.go` - 24-line delegation wrapper re-exporting `AsksForHelp`, `RunCISubcommand`, and `RunCISubcommandInner` from `internal/test/cirunner`
- [ ] `internal/test/cirunner/cirunner.go` - `RunCISubcommand` maps a nil error to 0; `RunCISubcommandInner` returns nil after printing usage when `selected == 0`
- [ ] `internal/test/cli/cmd_bgp.go` - `zeTestRunSimpleTests` and `zeTestRunEncodingOrAPI` print usage and return nil when `selected == 0`
- [ ] `internal/le/test/functional/run.go` - `Execute` starts child via `runner.StartServerProcess` and answers child code; `runPrepared` passes it to `Run.Record`; fails only on `FailedNames`
- [ ] `internal/le/test/functional/report.go` - `GatingReport` and its four verdict lists
- [ ] `internal/le/test/functional/suites.go` - `Suite` (`Name`, `Args`, `Summary`, `Why`, `Scaled`, `Warm`, plus `suiteSmoke` running `le test smoke run`): the row a native/empty-population declaration sits on
- [ ] `internal/le/test/smoke/actions.go` - prints `testsmoke.RunReport` rather than `Display.Summary`, and legitimately runs zero plugins outside plugin changes
- [ ] `internal/le/test/unit/actions.go` - `runner` calls `gaterun.Run` with the group's argv
- [ ] `internal/le/test/unit/groups.go` - `Group`; `Argv` runs `go vet` instead of `go test` for a cross-targeted group
- [ ] `internal/le/test/unit/pkg.go` - `PkgReport`, `read`, `summary`, the outcome vocabulary
- [ ] `internal/le/gaterun/gaterun.go` - `Run` and `ActionReport`: an exit code and the argv
- [ ] `internal/le/test/qemu/alltests.go` - `allTestsRun.suite`: no summary line fails, `Seen` with zero tests keeps the child's code; `integrationPhases` produces per-cap `PhaseResult`s
- [ ] `internal/le/test/qemu/alltests_unit.go` - `unitPhase`, `PhaseBatch`, and `packageVerdicts` (duplicates `runlog.PackageResults` line parsing)
- [ ] `internal/le/test/qemu/alltests_stress.go` - `selectedStressCount` consumes `suiteTally`
- [ ] `internal/le/test/qemu/alltests_tally.go` - `suiteTally`: `Seen`, `Tests`, `Skipped`
- [ ] `internal/le/test/qemu/alltests_report.go` - `PhaseResult` `Tests` and `Counted`; `AllTestsReport.Text`
- [ ] `internal/le/verify/deps/verifydeps.go` - `Report` with `Skipped` and `Reason`; `runUnitRaceChanged`, `skipUnitRaceChanged` (its reason still says "green baseline"), `skipEmptyPiece`, `planUnitRaceChanged`, `changedSelection`
- [ ] `internal/le/repo/changed/changed.go` - `Selector.Select`: the published `./...` widening, then `ResolveAnchor`, then the committed `.go` diff
- [ ] `internal/le/repo/changed/anchor.go` - `ResolveAnchor`: `@{u}`, then `refs/remotes/origin/HEAD`, then a refusal
- [ ] `internal/le/repo/changed/scope.go` - `newScope`, `Packages`, `Scope.Resolve`, `fromFile`
- [ ] `internal/le/verify/engine/run.go` - `runMode` publishes the change scope once per run
- [ ] `internal/le/verify/engine/scope.go` - `publishChangeScope`, `selectChangeSet`, `scopeFor` (full publishes `WholeTree`)
- [ ] `internal/le/verify/engine/stages.go` - `raceParts`, `Stage.Whole`, `JudgesInPart`, `raceStages` (declared `Whole`)
- [ ] `internal/le/verify/engine/carry_partial_test.go` - `TestAFullIdentityStageTakesAPartialRunsVerdict` currently pins `JudgesInPart` as false for `raceStages()[0]`
- [ ] `internal/le/population/population.go` - `Claim`, `Claim.Assess` (refuses an empty population), `Exemptions`
- [ ] `.github/workflows/verify.yml` - 13 shards (`HeavyStages`, `STAGE_MINUTES=150`, `GO_TEST_TIMEOUT=40m`), anchor step, and stage loop over `./le verify list full`
- [ ] `internal/le/commit/verification.go` - `verificationState` reports the certificate and refuses nothing

**Behavior to preserve:** (unless the user explicitly said to change it)
- A real red keeps its own non-zero code everywhere; the population verdict never overwrites it.
- `-h`, `help` and the list forms of a `.ci` runner still print and exit 0: they ask for no verdict.
- `PkgReport`'s outcome names and JSON keys, which `./le test unit pkg | json` callers read.
- `skipEmptyPiece`: a piece the hash deal left empty records `skipped` with its reason and exits 0, because piece 1 always runs the core check.
- A local `./le verify deps unit-race-changed` with no published scope still races the change set since the anchor: a person asking about their own change wants that answer.
- The CI shard rule (round robin over `./le verify list full`) and `TestEachShardRunsOnePieceOfTheStaticcheckMatrix`.

**Behavior to change:**
- A `.ci` run that selected nothing, or whose every selected test skipped, answers `examined nothing` and a non-zero code.
- The functional runs, the unit groups and the QEMU go test phases carry what they executed and fail an undeclared zero.
- CI's race pass races the population a local full run races.
- Every race piece names the population it raced and where that population came from, and no longer claims `Whole`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Population accounting | `internal/le/population/population.go`, `Claim`, `Claim.Assess`, `Coverage` | Turns a claimed fixed set into `Population`, `Walked`, `Blind`, `Unexcused`, `Healed`, and refuses an empty population | Does not apply as the verdict type: a test selection varies per run and may legitimately reach zero, which `Assess` refuses by construction. It stays the tool for fixed enumerable sets (`suiteCoverage` already uses it for the QEMU phase list) |
| Stage skip report | `internal/le/verify/deps/verifydeps.go`, `Report.Skipped`, `Report.Reason`, `Report.Text` | A verify deps stage that executed no test says so and why, and renders `executed no test, <reason>` | Extends: the race pieces' reason names the population source and the anchor commit instead of the stale "green baseline", and the executed line names how many packages it raced |
| QEMU phase count | `internal/le/test/qemu/alltests_report.go`, `PhaseResult.Tests`, `PhaseResult.Counted`; `alltests_tally.go`, `suiteTally` | A functional suite phase carries its executed count from the runner's summary line; no line is a failure | Extends: an all-skipped suite is `examined nothing`, and the go test phases become counted from their package result lines. `suiteTally` moves beside its producer `Display.Summary` so the functional run reads the same line with the same code |
| Unit package outcomes | `internal/le/test/unit/pkg.go`, `PkgReport`, `read`, `summary`, `outcomeNoTestRan` | `./le test unit pkg` refuses exit 0 with no passed package as `no test ran`, exit 1, and treats vet as its own outcome | Extends: the group action answers through the same report and outcome vocabulary, and the QEMU go test phases read their counts with the same `runlog.PackageResults` |
| Package result lines | `internal/le/runlog/runlog.go`, `PackageResults`, `PackageCounts` | Counts `ok`, `no test files` and `FAIL` package lines of a `go test` log | Extends: becomes the single line-level parser for every go test runner this spec touches, replacing the duplicate `packageVerdicts` parser in `internal/le/test/qemu/alltests_unit.go` |
| Stage whole or partial declaration | `internal/le/verify/engine/stages.go`, `Stage.Whole`, `whole`, `JudgesInPart`; `internal/le/changescope_test.go`, `TestAWholeStageReachesNoChangeScopeReader` | A stage declares whether its action judges its whole subject whatever scope was published; the default is in part | Extends: the race pieces drop `Whole`, and the structural test learns the race selector's read of the scope so the claim cannot return |
| Change-set anchor | `internal/le/repo/changed/anchor.go`, `ResolveAnchor`; `.github/workflows/verify.yml`, "Anchor the change set at the push or pull request base" | Computes the merge base the change set starts from; CI points it at the push's `before` commit | Does not change: it is right for the change-set stages. The race pass in CI stops reading it because the full population publishes the whole tree |
| Published change scope | `internal/le/verify/engine/scope.go`, `publishChangeScope`, `scopeFor`; `internal/le/repo/changed/scope.go`, `WholeTree`, `fromFile` | `runMode` publishes one selection per run; the full population publishes `./...` and every tag | Extends: CI's stage loop runs under the scope this producer writes for the full population, so CI and a local full run share one answer. No second producer is written |
| Judged of total | `internal/le/go/staticcheck/staticcheckfeaturematrix.go`, `Notice` (`Judged`, `Total`, `Reached`), `minMatrixRows` | The Staticcheck matrix prints the rows it judged out of the total and never judges zero rows | Does not apply as code: it is the precedent for the rendered shape (judged of claimed) that the `.ci` runner and the unit groups adopt |
| Verify outcome codes | `docs/architecture/testing/verify-freshness-scope.md`, "Native stage execution": 0, 1, 2, and 3 (`Unjudged`) | A stage that reached no verdict answers 3, and `runCode` carries it up | Extends: `examined nothing` answers 3 in the `.ci` runner, so a verify stage that wraps a suite carries it up with no new code |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "Ze is not a closed program whose every caller sits in this repository." | agrees | Tooling-only spec under `internal/test/`, `internal/le/`, and `.github/workflows/`; zero shipped `ze` package behavior changes |
| `docs/architecture/testing/verify-freshness-scope.md` | Native stage execution | the `// Design:` page of `verifydeps.go`, `stages.go`, `scope.go`, `changescope_test.go`; modified | "A run has four outcomes, not three. 0 certifies the tree, 1 says a stage judged it and found it wrong, 2 says the run itself broke, and 3 (`Unjudged`) says the run reached no verdict at all." | agrees | Examined nothing returns exit code 3; CI publishes the full-population scope and race pieces drop `Whole` |
| `docs/architecture/testing/qemu-integration.md` | Quick Start | the `// Design:` page of `alltests_tally.go`, `alltests.go`, `alltests_report.go`; modified | "The legacy Alpine bootstrap is not an entry point for `test qemu all`." | agrees | Extends executed count and all-skipped checks to every suite and go test phase in QEMU |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | the `// Design:` page of `runner.go`, `display.go`, `ci_runner.go`, `cmd_bgp.go`, `run.go`, `suites.go`; modified | "All lines use key=value format with `:` separators:" | agrees | Updates exit codes and `examined nothing` line produced by `.ci` runners |
| `docs/contributing/testing.md` | The escalation ladder | page modified by spec | "Use the narrowest test that covers your change. Escalate only when needed." | agrees | Adds the single authoritative statement of the population/examined-nothing verdict rule (AC-9) |
| `docs/functional-tests.md` | Release Gate Coverage | page modified by spec | "The stage list is **not reproduced here**." | agrees | Documents exit 3 and `examined nothing` output without duplicating the Go stage table |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "Whenever a setting has an environment variable, precedence is strictly: (1) command-line option, (2) environment variable, (3) configuration (then default, if any)" | agrees | Build-host test runner tooling adds no environment/CLI configuration option |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "Configuration settings remain in their own configuration blocks rather than being placed under `environment { ... }` solely to expose an environment variable" | agrees | No configuration schema blocks are added or moved |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strictly (1) command-line option, (2) environment variable, (3) configuration" | agrees | No config/env precedence layer is touched; internal `ZE_VERIFY_SCOPE_*` vars remain unchanged |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "An environment-only bootstrap variable (with its automatic matching command-line option under `CLI > env` precedence, beside existing `ze.config.dir`)" | agrees | No daemon bootstrap config variable is touched |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client once available, never via `/etc/resolv.conf`)." | agrees | Syslog and DNS client paths are outside this tooling spec |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "Logging configuration lives under `system { log { ... } }` (outside `environment { ... }`), organized by output type (`stderr`, `stdout`, `kmsg`, `syslog`)" | agrees | Daemon logging configuration is untouched |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `internal/test/runner/runner.go` | "`system { log { syslog { ... } } }` supports multiple syslog hosts (each with its own address or hostname and `source-address`)" | agrees | Syslog targets and ExaBGP migration compat are untouched |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/test/qemu/alltests.go` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Docker interop kernel-capability gating is untouched |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/test/qemu/alltests.go` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Historical ExaBGP 4.2 wire comparison is untouched |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/le/test/qemu/alltests.go` | "Repair the scoped VPN helper startup race in spec #4." | agrees | VPN interop helper synchronization is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Daemon commit validation / VPP backend rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Config backend validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | VPP firewall validation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Data-plane config keywords are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`)." | agrees | BGP export policy is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms" | agrees | BGP policy statements are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Built-in filter chains are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | BGP next-hop folding is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Policy chain addresses are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Originated-route next-hop preservation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Implied-filter pipe display is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Daemon boot failure isolation is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Daemon boot VPP mismatch handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | Daemon boot essential services are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Mandatory plugin config is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Management-plane fallback is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | Plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | BGP reactor locking is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock, release it, and then write." | agrees | BGP reactor parallel session writes are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | BGP per-peer config errors are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peer reload retry is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Firewall YANG leaf-lists are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | MPLS/LDP/RSVP-TE routing model is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises" | agrees | Authorization profiles are untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-list expansion is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Shared router-id doctor warning is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and refusing to start is not the answer either: Ze gets a rescue feature, as Junos has" | agrees | Policy-route rescue config is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Rescue fallback on parse error is untouched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `unit/actions.go` & anchored to `unit/pkg.go` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included." | agrees | BGP LLGR stale withholding is untouched |
| `docs/contributing/running-commands.md` | Design decisions | `// Design:` page of `internal/le/test/unit/pkg.go` | "Every Go command le starts, a test run included, keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | Unit group runner keeps `le`'s shared toolchain/temp-dir management |
| `docs/contributing/running-commands.md` | Design decisions | `// Design:` page of `internal/le/test/unit/pkg.go` | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry, whatever the budget, is 90 minutes." | agrees | Store cache retention floor is untouched |
| `docs/contributing/running-commands.md` | Design decisions | `// Design:` page of `internal/le/test/unit/pkg.go` | "The Go build cache budget (`ze.le.store.go-cache-budget`) is 40G by default, replacing 20G." | agrees | Build cache budget is untouched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | anchored to `internal/le/verify/engine/stages.go` | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Feature-gate compile dependencies are untouched; CI race pass tests all tags |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | anchored to `internal/le/verify/engine/stages.go` | "Every shipped optional feature is default-on and compile-out-able: it lives in `feature-gates.txt` under its own `ze_<feature>` build tag" | agrees | Feature-gate default-on policy is untouched; full scope includes every tag |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/le/verify/engine/stages.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | External plugin query validation is untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/le/verify/engine/stages.go` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Multi-VRF routing plugin process model is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | Config `\| implied` formatting is untouched by build-host test runner work |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "Everything on the bus is a participant named by its configuration path." | agrees | Bus participant addressing is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Bus `send > to` routing is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "A `receive > from` list limits who may address a participant." | agrees | Bus `receive > from` filtering is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Bus message allow-lists are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Bus filter compilation is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | Bus participant autonomy is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Bus default display is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | gNMI TLS listener policy is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as MCP does not." | agrees | API authentication enforcement is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Bus `rib` distribution controls are untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "An origin NLRI that carries an explicit `path-information` (Path Identifier 0 included) goes to a destination peer on the direct rail, outside the RIB's election" | agrees | ADD-PATH origin routing is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "The dissemination role graph is compiled once per input generation (the published node set, the central bus configuration and the endpoint declarations) and shared by every per-peer resolution" | agrees | Bus dissemination role graph caching is untouched |
| `docs/architecture/api/architecture.md` | Design decisions | design-decision hook for spec surfaces | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot." | agrees | API delta commit conflict handling is untouched |
| `docs/architecture/appliance/docker-host.md` | Design decisions | design-decision hook for spec surfaces | "The QEMU test guest carries Python and ExaBGP, as test-only contents of the docker-host image pinned by checksum, and nothing shipped changes." | agrees | QEMU test guest contents and checksum pinning stay unchanged |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/...` packages (`internal/le/README.md`) | "Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release." | agrees | Development tooling release-doc layout is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/...` packages (`internal/le/README.md`) | "Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence." | agrees | Feature catalogue tooling is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/...` packages (`internal/le/README.md`) | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles." | agrees | Website example validation is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/...` packages (`internal/le/README.md`) | "For Codex CLI, use the in-process adapter and verified reads." | agrees | AI CLI runner adapter is untouched |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/...` packages (`internal/le/README.md`) | "`le` and `ze` are separate programs, and `le` contains no tool that loads Ze." | agrees | Preserves `le`/`ze` separation; runner/functional checks start `ze` child processes as designed |
| `docs/architecture/le-tooling.md` | Design decisions | primary design doc of `internal/le/...` packages (`internal/le/README.md`) | "`le` hands the building of an appliance image to `ze-host`." | agrees | Build delegation to `ze-host` is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `internal/test/runner/record_dut_store.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Storage backup/restore behavior is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `internal/test/runner/record_dut_store.go` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Live restore staging is untouched |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `internal/test/runner/record_dut_store.go` | "Keep the BGP graceful-restart marker beside the database: a private host-local record the storage owner keeps next to `database.lock`" | agrees | BGP GR storage marker placement is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | `ze` pipe command grammar is untouched; the new `le` scope action follows CLI grammar rules |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "A pipe operation works on the answer of the command before it." | agrees | Generic pipe stage semantics are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | BGP graceful-restart storage reservation is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Table/record rendering layout is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Shipped `show bgp` command tree is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Interface configuration mutation rules are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Shell `ze interface` commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Each operational subject owns one rich, logically nested data tree." | agrees | Operational data-tree structure is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Pipe filter verbs are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Human terminal auto-fit rendering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Row-list payload shape is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | `show bgp` field naming is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Uniform route payload shape and pipe lookup: every BGP route row, `\| best` included, is one row" | agrees | `show rib` / BGP route row payload shape is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Every command that has `\| limit` keys declares one default selector" | agrees | Default pipe selector registration is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "When the one word typed after a command names a view that command registers" | agrees | Command view shorthand rewrite is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Dispatcher leftover-word refusal is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key" | agrees | Per-command `\| limit` value types are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | BGP family value validation is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Pre-release command compatibility policy is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Child-vs-view registration clash refusal is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key" | agrees | Configured object name warning is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers" | agrees | `show bgp rib` IP selector is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin" | agrees | Pipe `\| limit` before view ordering is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | `show bgp peer` subject separation is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | `show bgp peer` row list answer is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | `show bgp \| summary` format is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | `show bgp \| summary` state column is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | `show bgp peer \| history` keys are untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | Agrees: this spec uses lowercase kebab-case JSON keys (`examined-nothing`, `executed`, `skipped`) on build-host tooling reports too |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "On `show bgp peer`, the default key is `name`. `show bgp peer Check` means `show bgp peer \| limit name Check`." | agrees | `show bgp peer` default key is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "The main session reads this as `show bgp peer \| limit ip 127.0.0.2`, matching one remote IPv4 or IPv6 address." | agrees | `show bgp peer \| limit ip` is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | `show bgp peer \| limit asn` is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "On `show bgp peer`, `name` selects a configured name only." | agrees | `show bgp peer` name-vs-ip separation is untouched |
| `docs/architecture/api/commands.md` | Design decisions | anchored to `internal/test/cli/cmd_engine_steps.go` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | Named BGP commit announcements are untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline." | agrees | Fleet UI alarm lifecycle is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Fleet UI resource-high reconnect rule is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "When a critical alarm becomes visible again after its cause clears, show its toast to an authorized viewer of the affected device." | agrees | Fleet UI critical-alarm notifications are untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "For Force complete on a staged rollout, Thomas chose" | agrees | Fleet UI staged rollout completion is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "The post-release device page offers the same authorized alarm rows as the device filter on the estate or group Alarms tab." | agrees | Fleet UI device alarms tab is untouched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `internal/test/cli/cmd_web.go` | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo), keeping ze_fleet_ui as an opt-in build tag that can be turned on." | agrees | Fleet UI build-tag policy is untouched |
| `docs/architecture/container/runtime.md` | Design decisions | anchored to `internal/le/test/qemu/containerboot.go` | "Container workloads ship in the first release" | agrees | Container workload feature gating is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | VPP lifecycle management is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly, as it does with the embedded runtime" | agrees | VPP external startup management is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | VPP live reconnect recovery is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | VPP crash control-plane reaction is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss." | agrees | VPP alive-test timer model is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP." | agrees | VPP loss termination model is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed" | agrees | VPP recovery forms are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds" | agrees | VPP restart withdrawal rule is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts." | agrees | VPP systemd adaptation is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration." | agrees | VPP two-limit recovery timer is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Inside the reconnect-and-verify limit, the same pidfd-proven process answering over the API with the data Ze configured is the sign it is alive" | agrees | VPP data-presence adoption is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery. Past either, Ze withdraws" | agrees | VPP recovery deadline and crash-loop bound are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | VPP backoff retries are untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers." | agrees | VPP protocol timer independence is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze's own VPP started outside `ze-vpp@<release>.service` (proven via `/run/ze-vpp/start-record`) is reported under `doctor-vpp-outside-unit`" | agrees | VPP identity doctor reporting is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze's own VPP build is always shipped with Ze: on the appliance the image build places the built VPP bundle as files" | agrees | Embedded VPP bundle shipping is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze starts only its own VPP, the one installed with Ze. When Ze finds no VPP in its own folder it starts none" | agrees | VPP binary provenance requirement is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | VPP v26.06 standardization is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | Appliance image VPP inclusion is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release." | agrees | DEB/RPM nFPM packaging is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | VPP post-release boundary is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze starts VPP only in a way that it controls: it spawns the process itself, which the appliance needs, or it drives a systemd unit, which a Linux server needs." | agrees | VPP managed startup requirement is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs and starts, and may delegate the starting to systemd." | agrees | VPP systemd delegation rule is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed." | agrees | VPP single-binary extraction is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | VPP missing-binary refusal is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it, and the install steps of the package set up the system." | agrees | Package single-binary parity is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | Non-Ze VPP refusal is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | VPP retry backoff doubling is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | VPP stability wait is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "Ze detects how to start VPP, and no configuration setting chooses it." | agrees | VPP startup-method auto-detection is untouched |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `// Design:` page of `vppdeferred.go`, `vppdeferred_test.go`, `vppunit.go` | "When a new Ze finds the VPP that an older Ze release started, and its files differ from the ones the new Ze ships, that VPP counts as Ze's own" | agrees | VPP upgrade handoff is untouched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test <suite> <selector>` and `./le test bgp <suite> <selector>`: an agent or person runs `.ci` tests. Format: runner words, then ids, `--pattern TEXT`, `--start ID` or `-a`.
- `./le test functional <suite>` and the gating run: the native functional action over the suite table.
- `./le test unit <group>` and `./le test unit all`: the group table.
- `le test qemu all` inside the guest.
- `.github/workflows/verify.yml` on a push or pull request: the per-shard stage loop.

### Transformation Path
1. The `.ci` runner discovers and selects records, runs each, and prints the summary line through `Display.Summary`.
2. `runCISubcommandInner` or the bgp run path turns the runner's answer into the process exit code.
3. `Execute` (functional) or `allTestsRun.suiteChild` (QEMU) streams the child and receives its code; the tally reader reads the summary line from the same stream.
4. `Run.Record` or `allTestsRun.suite` turns code plus count into the suite verdict, consulting the suite row's declaration.
5. For a unit group, `gaterun` runs `go test`, and the group answer reads the job log with `runlog.PackageResults`.
6. In CI, the workflow publishes the full population's scope once per shard, then runs each stage; `Selector.Select` reads the published `./...` and the race piece deals its share.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `.ci` runner process ↔ its caller | exit code and the stdout summary line `pass N/M ...` or `fail N/M ...` | No |
| `go test` ↔ unit group and QEMU go test phase | exit code and the package result lines in the job log | No |
| CI workflow ↔ every stage process | `ZE_VERIFY_SCOPE_PACKAGES` and `ZE_VERIFY_SCOPE_TAGS` naming the published files | No |
| verify deps stage ↔ verify engine and failure index | `Report` JSON and `Stage.Whole` read by `JudgesInPart` | No |

### Changed-Wire Census

**Search evidence:** scope: `internal/`, `cmd/`, `.github/workflows/`, `test/` and the `le` launcher. Terms: `no tests selected`, `selected == 0`, `Summary(`, `suiteTally`, `RunCISubcommand`, `ErrTestsFailed`, `PackageResults`, `ZE_VERIFY_SCOPE_PACKAGES`, `ScopeFileKey`, `publishChangeScope`, `Whole`, `JudgesInPart`. Positive control: `suiteTally` is found as the known reader of the summary line, and `TestEachShardRunsOnePieceOfTheStaticcheckMatrix` (`internal/le/workflowcheck/workflowcheck_test.go`) as the known reader of the workflow's stage loop. Implementation re-runs the search before the first edit, because other sessions edit these trees.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `.ci` runner exit code | writer | `internal/test/cirunner/cirunner.go` `RunCISubcommand`, `RunCISubcommandInner`; `internal/test/cli/cmd_bgp.go` `zeTestRunSimpleTests`, `zeTestRunEncodingOrAPI` (`internal/test/cli/ci_runner.go` delegates) | a nil error maps to 0, including the `selected == 0` usage branch | change: examined nothing answers 3 with its message |
| `.ci` runner exit code | reader | `internal/le/test/functional/run.go` `Execute`, `runPrepared`, `suites.go` (`suiteSmoke` native `RunReport` row) | `Execute` runs `runner.StartServerProcess` and hands child code to `Run.Record`; nothing else is read | change: 3 is read as examined nothing and judged against the suite row (native reporting rows like `suiteSmoke` declare their native verdict path) |
| `.ci` runner exit code | reader | `internal/le/test/qemu/alltests.go` `allTestsRun.suite`; `alltests_stress.go` `selectedStressCount` | the code is kept when a summary line was seen | change: 3 and an all-skipped tally fail unless the selection declares empty |
| `.ci` runner exit code | reader | `internal/le/test/stressrepro/selected.go` `RunSelected` | already fails a zero-exit child with no summary or an all-skipped summary (`qemu-integration.md`) | preserve: a 3 is a failed child there already |
| `.ci` summary line | writer | `internal/test/runner/display.go` `Display.Summary` | prints nothing with no executed and no skipped test | preserve the line; add the examined-nothing line beside it |
| `.ci` summary line | reader | `internal/le/test/qemu/alltests_tally.go` `suiteTally` | the only reader today (`alltests.go` and `alltests_stress.go`) | change: moves to `internal/test/runner` so the functional run reads it too |
| `go test` package result lines | writer | the Go toolchain's `go test`, started through `gotoolchain.Toolchain.GoTest` by `internal/le/test/unit/groups.go` `Group.Argv`, `internal/le/test/qemu/alltests_unit.go`, and the QEMU go test phases | `go test` without `-v` prints one `ok`, `?` or `FAIL` line per package | preserve: Ze does not write these lines |
| `go test` package result lines | reader | `internal/le/runlog/runlog.go` `PackageResults`, used by `internal/le/test/unit/pkg.go` `readLog` (while `internal/le/test/qemu/alltests_unit.go` currently parses separately via `packageVerdicts`) | counts passed, no-test and failed packages | extend: becomes the single shared line-level parser for the unit group action and every QEMU go test phase |
| published change scope files and variables | writer | `internal/le/verify/engine/scope.go` `publishChangeScope` | runs only inside `runMode` | extend: CI reaches the same writer before its stage loop |
| published change scope files and variables | reader | `internal/le/repo/changed/changed.go` `Selector.Select`; `internal/le/repo/changed/scope.go` `Scope.Resolve`, `fromFile` | `Select` widens to `./...`; `Resolve` serves `repochanged.Packages` | preserve both readers |
| `Stage.Whole` | writer | `internal/le/verify/engine/stages.go` `whole`, called by `raceStages` and `fullStages` | `raceStages` returns its pieces through `whole` | change: `raceStages` stops calling `whole` |
| `Stage.Whole` | reader | `internal/le/verify/engine/stages.go` `JudgesInPart`; `internal/le/verify/engine/artifacts.go` `carryForward` | a `Whole` stage's verdict replaces any earlier one | preserve the readers; the race pieces now read as judged in part |

### Integration Points
- `Display.Summary` (`internal/test/runner/display.go`): the one producer of the count line; the examined-nothing line is written beside it.
- `PkgReport` and `runlog.PackageResults`: the existing unit outcome vocabulary and counter.
- `publishChangeScope` and `scopeFor`: the existing producer of the full population's scope.
- `Stage.Whole` and `JudgesInPart`: the existing declaration of a stage's judgement.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | CI stops bypassing the scope publication the engine performs for every local run |
| No unintended coupling (components stay isolated) | Yes | Everything changed is under `internal/le/`, `internal/test/` and the workflow; no product package is touched, and `internal/test/runner` imports nothing from `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes | One summary reader moved to its producer, one package counter, one scope producer, one outcome vocabulary |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Build-host tooling, no wire encoding and no hot path |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | One le action registers in the `verify` area like every other. Each empty-population declaration is a field on the row that already registers the suite, group or stage |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched the suite table (`internal/le/test/functional/suites.go`), the unit group table (`internal/le/test/unit/groups.go`), `vmSuites` (`internal/le/test/qemu/alltests.go`) and `fullStages`: each declaration is read from the row itself, and no list names which suites may be empty |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | On a push to `main`, CI's race pieces race only the packages of the Go files the push changed | Read chain: the workflow's stage loop never enters `runMode`; `Selector.Select` with no published scope uses `ResolveAnchor`; the anchor step sets the upstream to `before`. Read, not executed | AC-6 is unnecessary and the release reason falls to P1 | Read the `Unit tests: changed groups (race-instrumented), part <i> of 3:` note in a shard log of the latest `verify` run on `main`, and compare its package list with `./...` | unvalidated |
| A-2 | No legitimate caller relies on a `.ci` runner exiting 0 for an empty selection | `ai/rules/commands.md` names that exit 0 as a defect; callers found by the census | A caller turns red on change and must declare its empty case on its own row | Census search re-run at implementation, plus the functional `runner` suite | unvalidated |
| A-3 | Some suites legitimately skip every test on some hosts | `qemu-integration.md`: `policy` skips its tests unprivileged | Without a declaration the gating run turns red on those hosts | `TestADeclaredAllSkippedSuiteStaysGreen` over the real suite rows | unvalidated |
| A-4 | The whole-tree race pass fits the CI job bound in three pieces | `raceParts` cites whole-tree `verify` piece durations (`97m`, `33m`, `67m+`); CI runs 13 shards (`STAGE_MINUTES=150`, `GO_TEST_TIMEOUT=40m`) | The piece count rises, which `TestEachShardRunsOnePieceOfTheStaticcheckMatrix` and the shard count constrain | The shard durations of the first CI run after AC-6, read from the run | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Failing an undeclared zero turns runs red where nothing is wrong, and a red nobody can act on gets routed around (`plan/journal/gate-red-where-nothing-blocks-on-it.md`) | A gating or QEMU run red on an unmodified tree, naming a suite as examined nothing | Each such suite is checked: a host condition gets a declaration on its row with the reason; a broken selector is the defect being caught and is fixed |
| R-2 | Racing the whole tree in CI surfaces data races that were hidden since 2026-10-24 | The first CI run after AC-6 is red in packages this spec never touched | That red is the product speaking and is reported, never suppressed (`ai/rules/pre-release.md`); each race gets a journal row owned by the spec that fixes it |
| R-3 | The whole-tree race pass outruns the job bound | A race shard cancelled at 180 minutes | Raise `raceParts` with the shard rule's test, never narrow the population |
| R-4 | Moving `suiteTally` changes what the QEMU run reads | A QEMU tally test red after the move | The move keeps the type and its tests; the QEMU package imports it from the runner package |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Agents' day-to-day evidence and CI's verdict. A wrong verdict either fails runs that tested something or keeps passing runs that tested nothing. No shipped binary behavior changes |
| How is it reverted? | Single commit revert per phase; no artifact format is persisted |
| Who else touches this path? | `internal/test/runner`, `internal/le/test/**`, `internal/le/verify/**` and `.github/workflows/verify.yml` are edited by other sessions often. `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` reuses this spec's shape (its AC-10). Re-read the trees before editing |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test plugin --pattern <text matching nothing>` | → | `RunCISubcommandInner`, the `cmd_bgp` run paths (`zeTestRunSimpleTests`, `zeTestRunEncodingOrAPI`), `Runner.Run` answering examined nothing | `test/runner/runner-empty-selection-examines-nothing.ci` |
| `./le test <suite>` where every selected test skips | → | `Runner.Run` and `Display.Summary` rendering examined nothing, exit 3 | `TestAnAllSkippedRunExaminesNothing` |
| `./le test functional <suite>` whose child examined nothing | → | `runPrepared`, `Run.Record` reading the count and the row's declaration | `TestASuiteThatExecutedNoTestFailsTheGatingRun` |
| `./le test unit <group>` over a pattern holding no test | → | the group answer through `PkgReport` | `TestAUnitGroupThatRanNoTestIsNotAPass` |
| `le test qemu all` with a suite whose every test skipped | → | `allTestsRun.suite` and the go test phases | `TestASuiteWhoseEveryTestSkippedIsNotAPass` |
| `.github/workflows/verify.yml` stage loop | → | the scope the engine publishes for the full population, read by `Selector.Select` | `TestCIStagesRunUnderTheFullPopulationScope` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `./le test <suite>` or `./le test bgp <suite>` with a selector that matches no test | Prints `examined nothing: <selector> matched no test of <suite>`, then the usage, and exits 3 | `-h`, `help` and the list forms print and exit 0, because they ask for no verdict |
| AC-2 | A `.ci` run whose every selected test skipped | Prints `examined nothing: <n> selected, <n> skipped` with each skip reason, and exits 3. A run with at least one executed test keeps today's summary line and code | A run where some tests skipped and at least one executed: its verdict is that test's, and the skips stay listed |
| AC-3 | `./le test functional <suite>` or the gating run, where a suite answers 3 or its summary shows zero executed | The suite's line names `<n> executed, <m> skipped`; an examined-nothing suite is in `FailedNames` and the run exits non-zero. A suite whose row declares native non-`.ci` reporting (such as `suiteSmoke`) keeps its native report, and a suite whose row declares the host condition under which skipping all is legitimate answers `examined nothing (declared: <why>)` and stays green | Suites whose row declares native reporting (`suiteSmoke`) or host condition (`policy` unprivileged), never a hardcoded list in `runPrepared` |
| AC-4 | `./le test unit <group>` or `./le test unit all` | Each group answer names the packages that passed, held no test, or failed, read from the job log through shared `runlog.PackageResults`. A group run that exits 0 with no passed package answers `no test ran` and exit 1, in `PkgReport`'s vocabulary | A cross-targeted group, which runs `go vet` by design and answers the existing vet outcome |
| AC-5 | `le test qemu all` | A suite phase whose summary shows zero executed tests is failed with the reason, unless the run's selection (`only needs-linux`, `test <path>`) declares that suite may hold no selected test; `unitPhase` (`alltests_unit.go`), installer and `integrationPhases` carry `Counted` from shared `runlog.PackageResults`, and one that exits 0 with no passed package fails | A suite with no test marked `option=needs-linux` under `only needs-linux`, because the selection asked for none there; it renders as examined nothing, not as a pass line |
| AC-6 | A push to `main` or a pull request, in `.github/workflows/verify.yml` | Every stage of the shard runs under the scope the engine publishes for the full population, so the three race pieces race their hash-dealt share of `./...` and the matrix and functional stages read the same answer a local full run reads | A push that changes no `.go` file still races the whole tree; the piece the deal leaves empty keeps its existing `skipEmptyPiece` skip |
| AC-7 | Any race piece finishes | Its answer names the population and its source (`published whole tree`, `published change scope`, or `change set since <anchor commit>`) and the number of packages it raced; a skip's reason names the anchor commit | A piece the hash deal left empty, which keeps `skipEmptyPiece`'s reason |
| AC-8 | A changed or fast run whose race piece is green, over a failure index holding a full run's race red | The full run's red stands, carried with `carried-from`, because `raceStages` drops `Whole` (`carry_partial_test.go` updated to assert `JudgesInPart` is true); `TestAWholeStageReachesNoChangeScopeReader` refuses a `Whole` claim on them | The `go lint run` and `go patch-stamps check` `Whole` claims, which read no scope |
| AC-9 | A reader looks for the rule | `docs/contributing/testing.md` states the verdict shape once: the population claimed, the number judged, `examined nothing` as the third verdict, exit 3, and the declaration on the runner's own row, with source anchors to each producer | None: every other page and spec points at that section rather than restating it |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestASelectionThatMatchesNothingExaminesNothing` | `internal/test/cirunner/cirunner_test.go` | AC-1 for `RunCISubcommand` / `RunCISubcommandInner` and `internal/test/cli/ci_runner_test.go` (`TestCmdBgpEmptySelectionExitsThreeAcrossBothDrivers` covering `zeTestRunSimpleTests`, `zeTestRunEncodingOrAPI`) | |
| `TestHelpFormsStillExitZero` | `internal/test/cirunner/cirunner_test.go` | AC-1 survivor | |
| `TestAnAllSkippedRunExaminesNothing` | `internal/test/runner/runner_test.go` | AC-2: exit 3 and the line | |
| `TestOneExecutedTestKeepsTheRunsVerdict` | `internal/test/runner/runner_test.go` | AC-2 survivor | |
| `TestASuiteThatExecutedNoTestFailsTheGatingRun` | `internal/le/test/functional/run_test.go` | AC-3 failure half | |
| `TestADeclaredAllSkippedSuiteStaysGreen` | `internal/le/test/functional/run_test.go` | AC-3 declarations (`suiteSmoke` native report and `policy` host condition), over the real suite rows | |
| `TestAUnitGroupThatRanNoTestIsNotAPass` | `internal/le/test/unit/testunit_test.go` | AC-4 | |
| `TestACrossTargetedGroupAnswersVet` | `internal/le/test/unit/testunit_test.go` | AC-4 survivor | |
| `TestASuiteWhoseEveryTestSkippedIsNotAPass` | `internal/le/test/qemu/alltests_tally_test.go` | AC-5 suite half (including `selectedStressCount`) | |
| `TestGoTestPhasesCarryTheirPackageCount` | `internal/le/test/qemu/alltests_test.go` | AC-5 go test half (`unitPhase` in `alltests_unit.go`, installer, `integrationPhases` via shared `runlog.PackageResults`) | |
| `TestCIStagesRunUnderTheFullPopulationScope` | `internal/le/workflowcheck/workflowcheck_test.go` | AC-6: the workflow publishes the full population's scope through the engine before its stage loop | |
| `TestRaceChangedExecutesTheWholeTreeAFullRunPublished` | `internal/le/verify/deps/racecoverage_test.go` | AC-6 selection half, existing and kept | |
| `TestRacePieceNamesItsPopulationSource` | `internal/le/verify/deps/racecoverage_test.go` | AC-7 | |
| `TestAPartialRaceGreenDoesNotReplaceAFullRaceRed` | `internal/le/verify/engine/artifacts_test.go` | AC-8 (alongside `carry_partial_test.go` `TestAFullIdentityStageTakesAPartialRunsVerdict` updated for `raceStages` dropping `Whole`) | |
| `TestAWholeStageReachesNoChangeScopeReader` | `internal/le/changescope_test.go` | AC-8: extended to the race selector's scope read | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| executed tests in a `.ci` run | 0..N | 1 executed | 0 executed is examined nothing (AC-1, AC-2) | N/A |
| passed packages in a go test run | 0..N | 1 passed | 0 passed with exit 0 is `no test ran` (AC-4, AC-5) | N/A |
| packages a race piece raced | 0..N | 0 with the hash-deal skip | 0 with no stated reason is refused (AC-7) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `runner-empty-selection-examines-nothing` | `test/runner/runner-empty-selection-examines-nothing.ci` | An agent mistypes a test name and reads `examined nothing` and a non-zero code instead of a usage text that exits 0 | |

### Interop Tests (Scope: protocol)
Not applicable. Build-host tooling with no protocol peer (`ai/rules/interop-and-goal-validation.md`).

## Subsystems changed
- `internal/test/runner` -- `Runner.Run` and `Display.Summary` report `examined nothing` (exit 3 / summary line), plus relocated `suiteTally`
- `internal/test/cirunner` -- `RunCISubcommand` and `RunCISubcommandInner` answer exit 3 for empty selections (`-h`/`help` stay 0)
- `internal/test/cli` -- `zeTestRunSimpleTests` and `zeTestRunEncodingOrAPI` in `cmd_bgp.go` answer exit 3 for empty selections; `ci_runner.go` delegates
- `internal/le/test/functional` -- `Suite` row declarations (native `suiteSmoke`, host-skip `policy`), `runPrepared`, `Run.Record`, and `GatingReport`
- `internal/le/test/smoke` -- `RunReport` integration with the `Suite` row's native-report declaration
- `internal/le/test/unit` -- group action reads job log via `PkgReport` / shared `runlog.PackageResults` (and keeps `vet` survivor)
- `internal/le/runlog` -- single line-level `go test` package verdict parser shared with unit groups and QEMU go test phases
- `internal/le/test/qemu` -- `allTestsRun.suite`, `alltests_unit.go`, `alltests_stress.go`, `alltests_report.go`, and moved `suiteTally` import
- `internal/le/verify/deps` -- race pieces name population source, package count, and anchor commit (updating stale "green baseline" / `skipEmptyPiece` notes)
- `internal/le/verify/engine` -- `raceStages` drop `Whole`, `scope.go` exposes full-population scope publication to CI, `carry_partial_test.go` & `artifacts_test.go`
- `internal/le/workflowcheck` -- `TestCIStagesRunUnderTheFullPopulationScope` checks workflow scope publication
- `.github/workflows` -- publish the full population's scope before the stage loop in `verify.yml`

Note: `internal/le/changescope_test.go` (file in `internal/le`), `test/runner/runner-empty-selection-examines-nothing.ci` (new `.ci` functional test in `test/runner`), and documentation updates in `docs/contributing/testing.md`, `docs/contributing/running-commands.md`, `docs/architecture/testing/verify-freshness-scope.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/ci-format.md`, `docs/functional-tests.md`, and `ai/rules/commands.md` (listed in `### Documentation Update Checklist (BLOCKING)`) are also modified alongside those 12 subsystems without adding broad `docs/`, `ai/`, or bare `internal/le` directory bullets.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Build-host tooling; nothing an operator configures |
| YANG validation constraints | No | No YANG leaf added |
| YANG custom validators | No | No YANG leaf added |
| CLI commands/flags | Yes | One le action exposing the full population's scope to the workflow; implementation names it in the existing `verify` area after reading `ai/rules/cli.md` |
| CLI grammar (keyword before value) | Yes | That action follows `docs/architecture/cli/command-namespacing.md`; `./le cli grammar` judges it |
| Editor autocomplete | No | No config leaf added |
| Functional test for new RPC/API | Yes | `test/runner/runner-empty-selection-examines-nothing.ci` |
| Pipe completeness | Yes | The counts are payload fields, so `\| json` renders the same structure the text reads |
| Env var registration | No | `ZE_VERIFY_SCOPE_PACKAGES` and `ZE_VERIFY_SCOPE_TAGS` are registered in `internal/le/repo/changed/scope.go` |
| Doctor check for runtime dependencies | No | No path, socket, service, module, port or binary is added |
| Doctor code per problem class | No | Build-host tooling; `ze doctor` reports on the shipped box |
| Prometheus counters/metrics | No | Build-host tooling exports no metric |
| BGP family surface (new SAFI / capability / attribute) | N-A | No protocol surface touched |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Nothing an operator of the shipped binary reaches |
| 2 | Config syntax changed? | No | No config surface |
| 3 | CLI command added/changed? | Yes | `docs/functional-tests.md` and `docs/contributing/running-commands.md` for the runner's exit 3; `docs/guide/command-reference.md` documents the shipped `ze` CLI, not le |
| 4 | API/RPC added/changed? | No | No RPC |
| 5 | Plugin added/changed? | No | No plugin |
| 6 | Has a user guide page? | No | Build-host tooling |
| 7 | Wire format changed? | No | No wire encoding |
| 8 | Plugin SDK/protocol changed? | No | No SDK surface |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No protocol behavior |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md`, `docs/contributing/testing.md` |
| 11 | Affects daemon comparison? | No | No shipped behavior |
| 12 | Internal architecture changed? | Yes | `docs/architecture/testing/verify-freshness-scope.md`, `docs/architecture/testing/qemu-integration.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | One le action is added; le's command inventory derives from registration |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED: `./le spec citation anchors spec plan/release/validation/spec-a-gate-reports-the-population-it-judged.md` at implementation. Declared by the changed files: `docs/architecture/testing/ci-format.md` (affected: the `.ci` runner's exit 3 and the examined-nothing line), `docs/architecture/core-design.md` (unaffected: no command engine or composition-root fact changes; the one new le action registers like every other), and the pages in rows 10 and 12 |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `verify-freshness-scope.md` states that the race pieces judge the same packages in every population, and `stages.go` that every CI clone races the whole tree; both statements change |

### Public Pages (BLOCKING when an operator sees the change)
Build-host tooling and CI scripts only; operators of the shipped `ze` binary see no change.

## Design presentation

### What changes
Every test gate (`.ci` runners, `./le test functional`, `./le test unit <group>`, `le test qemu`, and CI's verify shards) reports the population it actually judged. Any undeclared zero-test run or all-skipped suite answers `examined nothing` (exit 3 on `.ci` runners, failed in gating/QEMU/unit unless declared on the runner's own row), unit and QEMU `go test` runners share `runlog.PackageResults`, `.github/workflows/verify.yml` publishes the full-population change scope before running its 13 shards so race passes cover the whole tree, and `raceStages` drops `Whole`.

### Before and after
1. **Empty/all-skipped `.ci` selection:** Before: prints usage or `no tests selected` and exits 0. After: prints `examined nothing: <selector> matched no test of <suite>` or `examined nothing: <n> selected, <n> skipped` and exits 3 (`-h`/`help` and list forms stay 0).
2. **Gating functional & unit group runs:** Before: reads child exit code only (`suiteSmoke` or empty package patterns can pass silently). After: functional suites read moved `suiteTally` (honoring declared native/`policy` exceptions on the `Suite` row), unit groups read shared `runlog.PackageResults` / `PkgReport` (`vet` stays intact), and QEMU go test phases carry `Counted` package totals.
3. **CI verify race shards:** Before: `.github/workflows/verify.yml` left `ZE_VERIFY_SCOPE_PACKAGES` unset, racing only the push diff while claiming `Whole`. After: CI publishes full scope before the shard loop, race pieces report population source and package count, and `raceStages` is judged in part (`Whole` removed).

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Run CI shards through `./le verify worktree` | Detached worktrees lack `@{u}` and resolve `refs/remotes/origin/HEAD` to `HEAD`, making changed stages judge nothing |
| Have `unit-race-changed` silently race `./...` when unset | Changes standalone local developer invocations away from diff-scoping |
| Central allow-list of empty suites | Duplicates row metadata; each suite/group row already owns its declaration (`ai/rules/principles.md`) |

### Documents departed from
none

### Choices for Thomas
none (resolved design; no `departs` row and no owner policy ambiguity).

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the declaration field on the suite row and the examined-nothing code path, with nothing failing yet
   - Tests: `TestASelectionThatMatchesNothingExaminesNothing`, `runner-empty-selection-examines-nothing`
   - Files: `internal/test/runner/runner.go`, `internal/test/cirunner/cirunner.go`, `internal/test/cli/cmd_bgp.go`, `internal/le/test/functional/suites.go`
   - Verify: the tests fail on today's exit 0, then pass
2. **Phase: the `.ci` runner and its callers** -- all-skipped, the moved tally, the functional verdict (`suiteSmoke` native row, `policy` host declaration)
   - Tests: `TestAnAllSkippedRunExaminesNothing`, `TestOneExecutedTestKeepsTheRunsVerdict`, `TestASuiteThatExecutedNoTestFailsTheGatingRun`, `TestADeclaredAllSkippedSuiteStaysGreen`
   - Files: `internal/test/runner/`, `internal/test/runner/suite_tally.go` (moved from `internal/le/test/qemu`), `internal/le/test/functional/`
   - Verify: the gating run over the real suite table names each declared suite and why
3. **Phase: go test runners** -- shared `runlog.PackageResults` across unit groups and the QEMU go test phases (`alltests_unit.go`, installer, `integrationPhases`)
   - Tests: `TestAUnitGroupThatRanNoTestIsNotAPass`, `TestACrossTargetedGroupAnswersVet`, `TestASuiteWhoseEveryTestSkippedIsNotAPass`, `TestGoTestPhasesCarryTheirPackageCount`
   - Files: `internal/le/runlog/`, `internal/le/test/unit/actions.go`, `internal/le/test/unit/pkg.go`, `internal/le/test/qemu/alltests.go`, `internal/le/test/qemu/alltests_unit.go`, `internal/le/test/qemu/alltests_stress.go`, `internal/le/test/qemu/alltests_report.go`
4. **Phase: the race pass** -- CI scope publication, population naming, drop `Whole` from `raceStages`
   - Tests: `TestCIStagesRunUnderTheFullPopulationScope`, `TestRacePieceNamesItsPopulationSource`, `TestAPartialRaceGreenDoesNotReplaceAFullRaceRed`, `TestAWholeStageReachesNoChangeScopeReader`
   - Files: `internal/le/verify/deps/verifydeps.go`, `internal/le/verify/engine/stages.go`, `internal/le/verify/engine/scope.go`, `internal/le/verify/engine/carry_partial_test.go`, `internal/le/changescope_test.go`, `internal/le/workflowcheck/`, `.github/workflows/verify.yml`
   - Verify: after the push, read each race shard's package list in the CI log (A-1, A-4) and record the shard durations
5. **Phase: pages** -- AC-9 and the pages in the documentation checklist, in the same commits as the code they describe

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at a named symbol |
| Correctness | A real red keeps its own code; exit 3 never replaces a 1; a declared empty stays 0 and says why |
| Naming | The phrase is `examined nothing` in every rendering; JSON keys kebab-case (`executed`, `skipped`, `examined-nothing`) |
| Data flow | One summary reader, one package counter, one scope producer; CI and a local full run read one published answer |
| Rule: `ai/rules/no-layering.md` | `suiteTally` is moved, not copied; `packageVerdicts` (`alltests_unit.go`) and `runlog.PackageResults` merge into one shared parser; the race pieces' `Whole` claim is deleted, not overridden |
| Rule: `ai/rules/principles.md` | Each declaration is on its own row and is named as the guard it is; no list of suites allowed to be empty exists anywhere |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| An empty `.ci` selection exits 3 | `./le test functional runner` running `runner-empty-selection-examines-nothing` |
| The runner and suite verdicts | `./le test unit pkg path ./internal/test/runner/`, `./le test unit pkg path ./internal/test/cli/` and `./le test unit pkg path ./internal/le/test/functional/` |
| The unit group verdict | `./le test unit pkg path ./internal/le/test/unit/` |
| The QEMU verdicts | `./le test unit pkg path ./internal/le/test/qemu/` |
| The race pass and CI | `./le test unit pkg path ./internal/le/verify/deps/`, `./le test unit pkg path ./internal/le/verify/engine/`, `./le test unit pkg path ./internal/le/workflowcheck/`, `./le test unit pkg path ./internal/le/ run TestAWholeStageReachesNoChangeScopeReader`, then the race shards of the next CI `verify` run |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Authorization that could fail open | CI's verdict is the release check: a scope publication that fails must fail the shard, never leave the variables unset and fall back to the push diff |
| Input validation | The selector text echoed in `examined nothing: <selector> ...` is printed as data, never re-parsed |
| Resource exhaustion | The whole-tree race pass is bounded by the piece count and the job timeout (R-3) |
| Error leakage | Messages carry test names, package paths and commit ids only |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| A suite turns red as examined nothing on an unmodified tree | Read why it skipped: a host condition gets a declaration with its reason; anything else is the defect this spec catches |
| The whole-tree race pass finds a race in an untouched package | Journal row owned by the spec that fixes it; never narrow the population |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The population was correct where the engine ran and empty by construction where it did not. Instance 1 was a derivation that read the working tree inside a clean worktree; cause 5 is a derivation that reads a scope CI never publishes. The shape to look for is a run that works only when a step another entry point performs has already happened.
- A tool output that tells the reader to read past it is the defect `ai/rules/writing.md` names. `ai/rules/commands.md` carries such a paragraph about runner exit codes; AC-1 fixes the output so the paragraph can shrink.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

No open journal row names these causes (searched `plan/journal/` for `no tests selected`, `selects nothing`, `usage`, `all-skipped`, `race pass`, `unit-race` on 2026-11-14).

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| CI's stage loop runs under the scope the engine publishes for the full population, through one le action calling the producer `publishChangeScope` uses | Run each shard through `./le verify worktree part <i> of 6` | A detached worktree has no `@{u}`, so `ResolveAnchor` falls to `refs/remotes/origin/HEAD`, which on a push to `main` is HEAD itself, and the line-scoped arch stages would judge nothing (`verify-freshness-scope.md`, "The scoped run and its record") |
| Same | Make the race piece race `./...` itself whenever no scope is published | It would change what a person gets from a standalone `./le verify deps unit-race-changed` and give the race pass a second source of its population beside the published scope |
| Same | Keep CI racing the push diff and document it | The full population is the release check by design, and a release check narrowed to one push judges almost nothing (`verify-freshness-scope.md`) |
| `examined nothing` answers 3 | A new exit code, or 1 | 3 already means "no verdict" in the verify engine, and `runCode` carries it up, so every wrapper reads it with no new code; 1 says a test found the product wrong, which nothing did |
| The declaration lives on the suite row, the group row and the run's selection | A list of suites allowed to be empty | A second declaration of what the row already says (`ai/rules/principles.md`) |
| `suiteTally` moves to `internal/test/runner` beside `Display.Summary` | Copy it into the functional package | One reader per line format; the producer and its reader change together |
| The race pieces drop `Whole` | Keep `Whole` and teach `JudgesInPart` an exception | A stage whose population follows the published scope is judged in part by definition; an exception is a second rule |

## Known Limitations

- Gates outside the runners named here (`./le test weakened check`, `./le rfc check`, the hooks, `./le doc check all`) adopt the shape through `plan/post-release/engineering/spec-gates-share-one-semantic-population.md`, AC-10, which reuses the statement AC-9 lands.
- `captureStdout` (`internal/component/config/schema/cli/main_test.go`) deadlocks past the 64 KB pipe buffer. It is a hang, visible as a timeout, not a signal read as passed, so this rule does not reach it; its record is the 2026-09-03 row in `plan/journal/net-pipe-deadlock.md`.

## RFC Documentation (Scope: protocol)

Not applicable. This spec implements no protocol behavior.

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
- [ ] AC-1..AC-9 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Disposition

- **Verdict:** `REWORK`
- **Inspected at:** `68df0d77ee`
- **Why:** All 9 acceptance criteria (AC-1 through AC-9) remain unmet at `HEAD`, and four parts of the `2026-11-14` spec drifted on `main`:
  1. **AC-1 (`bc01e3e9af`):** The `.ci` dispatcher moved from `internal/test/cli/ci_runner.go` (now a 24-line wrapper) into `internal/test/cirunner/cirunner.go` (`RunCISubcommand`, `RunCISubcommandInner`); both `cirunner.go` and `cmd_bgp.go` (`zeTestRunSimpleTests`, `zeTestRunEncodingOrAPI`) still return `nil` on `selected == 0`.
  2. **AC-3 (`18120e030f`, `b4b86d0a99`):** `suiteSmoke` (`le test smoke run`) was added to `Gating` in `internal/le/test/functional/suites.go` and prints `testsmoke.RunReport` instead of `Display.Summary`, while `Execute` in `internal/le/test/functional/run.go` runs via `runner.StartServerProcess`.
  3. **AC-5 (`ee0f3676e7`):** `unitPhase` moved to `internal/le/test/qemu/alltests_unit.go` (`PhaseBatch`, `packageVerdicts` using `boundedLines`), `integrationPhases` produces one `PhaseResult` per timeout cap, and `alltests_stress.go` (`selectedStressCount`) also consumes `suiteTally`. Unit and QEMU go test phases should share one line-level parser via `internal/le/runlog/runlog.go`.
  4. **AC-6/7/8 (`914012a374`, `5961f4c6d9`):** CI moved to 13 shards (`HeavyStages`, `STAGE_MINUTES=150`, `GO_TEST_TIMEOUT=40m`), `stages.go` (`raceParts`) now cites whole-tree `verify` durations (`97m`, `33m`, `67m+`), `skipEmptyRacePiece` became `skipEmptyPiece`, and `internal/le/verify/engine/carry_partial_test.go` (`TestAFullIdentityStageTakesAPartialRunsVerdict`) pins `JudgesInPart` as false for `raceStages()[0]`.
- **Rework scope:** Updated `## Task`, `## Current Behavior`, `## Existing Mechanisms`, `## Data Flow`, `## Acceptance Criteria`, `## TDD Test Plan`, `## Subsystems changed`, `## Design documents`, `## Public Pages`, `## Design presentation`, `## Implementation Steps`, and `Critical Review Checklist` to match `HEAD` (`68df0d77ee`).

---

## Implementation Summary

### What Was Implemented
- **Runner & CLI `.ci` verdict (`AC-1`, `AC-2`):** Added `internal/test/runner/verdict.go` (`ExitExaminedNothing = 3`, `RunVerdict`), updated `internal/test/runner/runner.go` (`Runner.Run`), `display.go` (`Summary`), `parallel.go` (`Verdict`), `parsing.go`, `decoding.go`, `record_collection.go`, and `selection.go` so zero-executed / all-skipped runs report `examined nothing` and exit 3 while runs with at least one executed test preserve pass/fail verdict and list skips. Updated `internal/test/cirunner/cirunner.go` (`RunCISubcommandInner`, `WriteExaminedNothing`, `selectorDescription`) and `internal/test/cli/cmd_bgp.go` (`zeTestRunSimpleTests`, `zeTestRunEncodingOrAPI`) so empty selections print `examined nothing: <selector> matched no test of <suite>` plus usage and exit 3 while `-h`, `help`, and list forms remain exit 0. Added `test/runner/runner-empty-selection-examines-nothing.ci`.
- **Relocated `suiteTally` & functional gating verdicts (`AC-2`, `AC-3`):** Relocated `suiteTally` (`BoundedLines`, `SuiteTally`) from `internal/le/test/qemu/alltests_tally.go` (removed via Commit A `remove`) to `internal/test/runner/suite_tally.go` and wired `internal/le/test/functional/suites.go`, `internal/le/test/functional/run.go` (`judgeSuiteOutcome`, `examinedNothingOutcome`, `recordTally`), `internal/le/test/functional/actions.go`, and `internal/le/test/functional/report.go` so each suite row declares native reporting (`NativeReport` on `suiteSmoke`) or host-skip condition (`AllowAllSkipped` on `policy` and `rsvpte` where 100% of tests carry `needs-linux`), and undeclared zero-executed runs enter `FailedNames` and exit non-zero.
- **Shared `go test` package parser for unit & QEMU (`AC-4`, `AC-5`):** Consolidated line-level parsing in `internal/le/runlog/runlog.go` (`PackageResults`, `packageImportPath`) and updated `internal/le/test/unit/actions.go`, `pkg.go`, and `internal/le/test/qemu/alltests.go`, `alltests_unit.go`, `alltests_stress.go`, `alltests_report.go` so unit groups and QEMU `unitPhase`/`installer`/`integrationPhases` report counted packages, turn zero-passed `go test` exit-0 runs into `no test ran` / failure, preserve `go vet` behavior for cross-targeted unit groups, and fail all-skipped QEMU suites unless declared empty by selection (`only needs-linux`, `test <path>`).
- **CI full-population scope & `raceStages` partial-identity framing (`AC-6`, `AC-7`, `AC-8`):** Updated `.github/workflows/verify.yml`, `internal/le/verify/actions.go`, `internal/le/verify/engine/scope.go`, `internal/le/verify/engine/stages.go`, `internal/le/verify/deps/verifydeps.go`, `internal/le/repo/changed/changed.go`, `internal/le/workflowcheck/`, `internal/le/verify/gate_test.go`, `internal/le/verify/lifecycle_test.go`, `internal/le/verify/deps/racecoverage_test.go`, `internal/le/verify/engine/artifacts_test.go`, `internal/le/verify/engine/carry_partial_test.go`, and `internal/le/changescope_test.go` so CI publishes the full-population scope before its stage loop, race pieces name their population source and package count (or anchor skip reason), `raceStages` drops `Whole`, and `TestAWholeStageReachesNoChangeScopeReader` blocks `Whole` claims on change-scope readers.
- **Rule & documentation consolidation (`AC-9`):** Consolidated the verdict rule in `docs/contributing/testing.md` and updated `ai/rules/commands.md`, `ai/rules/points/commands/directives/a-run-that-selected-nothing-exits-zero-so-read-what-ran.md`, `docs/contributing/running-commands.md`, `docs/functional-tests.md`, `docs/architecture/testing/ci-format.md`, `docs/architecture/testing/qemu-integration.md`, and `docs/architecture/testing/verify-freshness-scope.md`.

### Bugs Found/Fixed
- `internal/test/runner/suite_tally.go`, `readExaminedNothing`: added reset of `t.Skipped` and `t.SkippedCount` before parsing an examined-nothing summary line so prior lines cannot leave stale skip counts; covered by `internal/test/runner/runner_test.go` and `internal/le/test/qemu/alltests_tally_test.go` (rerun owed after Run 1 fix).
- `internal/le/test/qemu/alltests_test.go`, `TestGoTestPhasesCarryTheirPackageCount` (review lint pass `task-14723`): fixed `QF1001` staticcheck finding and re-verified `TestGoTestPhasesCarryTheirPackageCount` green (`1.607s`).
- `internal/test/cirunner/cirunner.go` (`selectorDescription`) and `internal/le/test/functional/run.go` (`recordTally`): unexported test-internal helpers that `./le repo check` flagged as unwired exports, plus Run 1 `ze-go-style` splits and exhaustive `RunVerdict` switches across 8 Go files (`cirunner.go`, `cmd_bgp.go`, `parallel.go`, `suite_tally.go`, `runlog.go`, `run.go`, `alltests.go`, `alltests_report.go`).

### Documentation Updates
- `docs/contributing/testing.md` — authoritative statement of population-named verdicts, `examined nothing` (exit 3), and per-row empty-population declarations, with source anchors to `internal/test/runner/verdict.go`, `internal/le/test/functional/suites.go`, `internal/le/test/unit/pkg.go`, and `internal/le/verify/deps/verifydeps.go`.
- `docs/architecture/testing/ci-format.md` — updated `.ci` exit code 3 / examined-nothing output with `<!-- source: internal/test/runner/verdict.go -- ExitExaminedNothing, RunVerdict -->` and `<!-- source: internal/test/cirunner/cirunner.go -- RunCISubcommandInner, WriteExaminedNothing -->`.
- `docs/functional-tests.md` — updated examined-nothing exit 3 behavior with `<!-- source: internal/test/runner/display.go -- Summary, ExaminedNothing -->` and `<!-- source: internal/le/test/functional/run.go -- judgeSuiteOutcome -->`.
- `docs/contributing/running-commands.md`, `docs/architecture/testing/qemu-integration.md` (updated anchor `failedBatchPackages`), `docs/architecture/testing/verify-freshness-scope.md`, `ai/rules/commands.md`, and `ai/rules/points/commands/directives/a-run-that-selected-nothing-exits-zero-so-read-what-ran.md`.
- `./le doc check all` ran after Run 1 doc edits: 0 errors in any changed file.
- `./le --name win9 doc check links`: 0 dead links or baseline warnings on changed docs.
- Public pages: none (build-host tooling and CI scripts only; operators of the shipped `ze` binary see no change).
- `./le --name win9 doc pages list spec a-gate-reports-the-population-it-judged`: `Features that hold the change: 0 / Owed: 0 / To read: 0 / Wiki: 0` (main thread, `520dbab5d0`).

### Deviations from Plan
- No new functional `.ci` test file was added outside `test/runner/runner-empty-selection-examines-nothing.ci`; sibling spec `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` was repointed from this spec path to `docs/contributing/testing.md` (`spec-a-gate-reports-the-population-it-judged`) so `git grep` shows zero path citations remaining before Commit B removes this spec.
- Run 1 inline review edited Go source files (`cirunner.go`, `cmd_bgp.go`, `parallel.go`, `suite_tally.go`, `runlog.go`, `run.go`, `run_test.go`, `alltests.go`, `alltests_report.go`), so main-thread owed test/lint reruns, an independent `ze-read` Run 2+ pass, and `./le spec review record` are required before Commit A/B.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Initially exported `RecordTally` (`internal/le/test/functional/run.go`) and `SelectorDescription` (`internal/test/cirunner/cirunner.go`) only called by `_test.go` in the same package | `./le repo check` flags unreferenced exported symbols outside `_test.go` | Run 1 `./le repo check` | Renamed to unexported `recordTally` and `selectorDescription`; re-verified `./le repo check` clean |
| approach | Left two `RunVerdict` switches without `default` panic guards and merged `\|\|` guards in `suite_tally.go`, `parallel.go`, `run.go`, `alltests.go` | `ze-go-style` AST check flags `switch-unmatched-nil-error` and combined error/skip `\|\|` guards | Run 1 `./le go style check` across all 48 changed Go files | Added exhaustive `default: panic(...)` branches and split guards; re-verified all 48 Go files pass `./le go style check` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `.ci` runner & `le test bgp` report `examined nothing` (exit 3) on empty/all-skipped selection | Done | `internal/test/runner/runner.go`, `internal/test/runner/verdict.go`, `internal/test/cirunner/cirunner.go`, `internal/test/cli/cmd_bgp.go` | Keeps `-h`/`help`/list forms at exit 0 |
| `./le test functional` & gating run read executed/skipped counts and per-row empty declarations | Done | `internal/le/test/functional/suites.go`, `internal/le/test/functional/run.go`, `internal/le/test/functional/report.go` | `NativeReport` on `suiteSmoke`; `AllowAllSkipped` on `policy` and `rsvpte` |
| `./le test unit <group>` & `all` report package counts via shared parser, fail exit-0 zero-pass | Done | `internal/le/runlog/runlog.go`, `internal/le/test/unit/actions.go`, `internal/le/test/unit/pkg.go` | Cross-targeted `vet` groups preserved |
| QEMU run fails all-skipped suites (unless selected empty) & shares `runlog.PackageResults` for go test phases | Done | `internal/test/runner/suite_tally.go`, `internal/le/test/qemu/alltests.go`, `internal/le/test/qemu/alltests_unit.go`, `internal/le/test/qemu/alltests_stress.go`, `internal/le/test/qemu/alltests_report.go` | Old `internal/le/test/qemu/alltests_tally.go` staged for `remove` in Commit A |
| CI publishes full-population scope before stages; race pieces name population; `raceStages` drops `Whole` | Done | `.github/workflows/verify.yml`, `internal/le/verify/actions.go`, `internal/le/verify/engine/scope.go`, `internal/le/verify/engine/stages.go`, `internal/le/verify/deps/verifydeps.go`, `internal/le/repo/changed/changed.go` | Verified by `workflowcheck_test.go`, `racecoverage_test.go`, `carry_partial_test.go`, `changescope_test.go` |
| Authoritative verdict rule & source-anchored docs updated | Done | `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/verify-freshness-scope.md`, `docs/contributing/running-commands.md`, `docs/functional-tests.md`, `ai/rules/commands.md` | `./le doc check all` clean on changed docs |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestASelectionThatMatchesNothingExaminesNothing` (`internal/test/cirunner/cirunner_test.go`, `internal/test/cli/ci_runner_test.go`), `TestHelpFormsStillExitZero`, `test/runner/runner-empty-selection-examines-nothing.ci` | Main-thread rerun owed after Run 1 style edits to `cirunner.go` & `cmd_bgp.go` |
| AC-2 | Done | `TestAnAllSkippedRunExaminesNothing`, `TestOneExecutedTestKeepsTheRunsVerdict` (`internal/test/runner/runner_test.go`) | Main-thread rerun owed after Run 1 fix in `suite_tally.go` & `parallel.go` |
| AC-3 | Done | `TestASuiteThatExecutedNoTestFailsTheGatingRun`, `TestADeclaredAllSkippedSuiteStaysGreen` (`internal/le/test/functional/run_test.go`) | Main-thread rerun owed after Run 1 `recordTally` / `judgeSuiteOutcome` edits |
| AC-4 | Done | `TestAUnitGroupThatRanNoTestIsNotAPass`, `TestACrossTargetedGroupAnswersVet` (`internal/le/test/unit/testunit_test.go`, `pkg_test.go`) | Main-thread rerun owed for `internal/le/runlog/` |
| AC-5 | Done | `TestASuiteWhoseEveryTestSkippedIsNotAPass` (`internal/le/test/qemu/alltests_tally_test.go`), `TestGoTestPhasesCarryTheirPackageCount` (`internal/le/test/qemu/alltests_test.go`) | `TestGoTestPhasesCarryTheirPackageCount` passed before Run 1; `alltests` + `runlog` rerun owed after Run 1 edits |
| AC-6 | Done | `TestCIStagesRunUnderTheFullPopulationScope` (`internal/le/workflowcheck/workflowcheck_test.go`), `TestRaceChangedExecutesTheWholeTreeAFullRunPublished` (`internal/le/verify/deps/racecoverage_test.go`) | Green in `task-14653` and `task-14661` |
| AC-7 | Done | `TestRacePieceNamesItsPopulationSource` (`internal/le/verify/deps/racecoverage_test.go`) | Green in `task-14661` |
| AC-8 | Done | `TestAPartialRaceGreenDoesNotReplaceAFullRaceRed` (`internal/le/verify/engine/artifacts_test.go`), `TestAFullIdentityStageTakesAPartialRunsVerdict` (`internal/le/verify/engine/carry_partial_test.go`), `TestAWholeStageReachesNoChangeScopeReader` (`internal/le/changescope_test.go`) | Green in `task-14638` and `task-14657` |
| AC-9 | Done | `docs/contributing/testing.md`, updated doc source anchors verified by `./le doc check all` (`task-189`) and `./le --name win9 doc check links` (`task-14714`) | Zero dead links or anchor errors |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestASelectionThatMatchesNothingExaminesNothing` | Done | `internal/test/cirunner/cirunner_test.go`, `internal/test/cli/ci_runner_test.go` | Verified post-Run-1 (`exit 0`, `internal/test/cirunner` + `internal/test/cli` `TestCmdBgp*`) |
| `TestHelpFormsStillExitZero` | Done | `internal/test/cirunner/cirunner_test.go` | Rerun owed after Run 1 `cirunner.go` edit |
| `TestAnAllSkippedRunExaminesNothing` | Done | `internal/test/runner/runner_test.go` | Passed `task-14661`; rerun owed after Run 1 `parallel.go`/`suite_tally.go` edit |
| `TestOneExecutedTestKeepsTheRunsVerdict` | Done | `internal/test/runner/runner_test.go` | Passed `task-14661`; rerun owed |
| `TestASuiteThatExecutedNoTestFailsTheGatingRun` | Done | `internal/le/test/functional/run_test.go` | Rerun owed after Run 1 `run.go` edit |
| `TestADeclaredAllSkippedSuiteStaysGreen` | Done | `internal/le/test/functional/run_test.go` | Rerun owed after Run 1 `run.go` edit |
| `TestAUnitGroupThatRanNoTestIsNotAPass` | Done | `internal/le/test/unit/testunit_test.go` | Passed `task-14653` |
| `TestACrossTargetedGroupAnswersVet` | Done | `internal/le/test/unit/testunit_test.go` | Passed `task-14653` |
| `TestASuiteWhoseEveryTestSkippedIsNotAPass` | Done | `internal/le/test/qemu/alltests_tally_test.go` | Passed `task-14661`; rerun owed after Run 1 `suite_tally.go` edit |
| `TestGoTestPhasesCarryTheirPackageCount` | Done | `internal/le/test/qemu/alltests_test.go` | Passed `task-14661` and post-lint fix (`1.607s`); rerun owed after Run 1 `alltests_report.go` edit |
| `TestCIStagesRunUnderTheFullPopulationScope` | Done | `internal/le/workflowcheck/workflowcheck_test.go` | Passed `task-14653` |
| `TestRaceChangedExecutesTheWholeTreeAFullRunPublished` | Done | `internal/le/verify/deps/racecoverage_test.go` | Passed `task-14653` and `task-14661` |
| `TestRacePieceNamesItsPopulationSource` | Done | `internal/le/verify/deps/racecoverage_test.go` | Passed `task-14653` and `task-14661` |
| `TestAPartialRaceGreenDoesNotReplaceAFullRaceRed` | Done | `internal/le/verify/engine/artifacts_test.go` | Passed `task-14638` |
| `TestAWholeStageReachesNoChangeScopeReader` | Done | `internal/le/changescope_test.go` | Passed `task-14657` |
| `runner-empty-selection-examines-nothing` | Done | `test/runner/runner-empty-selection-examines-nothing.ci` | Passed draft (`task-14696`), 80-iter stress-repro (`task-14700`), and `runner -a` (`task-14708`); rerun owed after Run 1 `cirunner`/`runner` edits |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| 55 modified tracked files (`internal/test/**`, `internal/le/**`, `.github/workflows/verify.yml`, `docs/**`, `ai/rules/commands.md`, directive point) | Done | All edited; 48 Go files pass `./le go style check` |
| `internal/test/runner/verdict.go` | Done | Added |
| `internal/test/runner/suite_tally.go` | Done | Relocated from `internal/le/test/qemu/alltests_tally.go` |
| `test/runner/runner-empty-selection-examines-nothing.ci` | Done | Added functional test |
| `internal/le/test/qemu/alltests_tally.go` | Done | Kept on disk for `remove` in Commit A |
| `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` | Done | Sibling citer repointed to `docs/contributing/testing.md` (`spec-a-gate-reports-the-population-it-judged`) |

### Audit Summary
- **Total items:** 36 (6 task rows + 9 ACs + 16 TDD/functional tests + 5 file groups)
- **Done:** 36 (6 Go packages edited in Run 1 await main-thread rerun + Run 2+ `ze-read` review before Commit A)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (sibling citer repointed in Commit A; Run 1 Go fixes trigger owed Run 2+ pass)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Empty or all-skipped `.ci` run reports `examined nothing` and exits 3 | Functional test + unit tests | `./le --name win9 test runner --draft -a` -> `1/1 PASS 1 runner-empty-selection-examines-nothing (106ms)` (`task-14696`); `stress-repro` 80 iterations 0 failures (`task-14700`); `TestAnAllSkippedRunExaminesNothing` & `TestOneExecutedTestKeepsTheRunsVerdict` (`task-14661`; rerun owed post Run 1 edits) |
| Gating functional run rejects undeclared zero-executed suites and respects per-row declarations | Unit tests over real `Suites` table | `TestASuiteThatExecutedNoTestFailsTheGatingRun`, `TestADeclaredAllSkippedSuiteStaysGreen` (`internal/le/test/functional/run_test.go`; rerun owed post Run 1 edits) |
| Unit groups and QEMU go test phases share one package counter and reject empty exit-0 runs | Unit tests across `runlog`, `unit`, `qemu` | `task-14653` (`internal/le/test/unit` ok), `task-14661` (`TestGoTestPhasesCarryTheirPackageCount`, `TestASuiteWhoseEveryTestSkippedIsNotAPass` ok); rerun owed post Run 1 `runlog`/`alltests_report` edits |
| CI publishes full-population scope so race shards judge `./...` without `Whole` claim leakage | Engine, workflow & scope-boundary tests | `task-14638` (`internal/le/verify/engine`, `internal/le/verify` ok), `task-14653` (`workflowcheck`, `verify/deps` ok), `task-14657` (`TestAWholeStageReachesNoChangeScopeReader` ok) |
| Authoritative verdict rule documented once with verified anchors | Doc & link checks | `./le doc check all` (`task-189`) 0 errors on changed docs; `./le --name win9 doc check links` (`task-14714`) 0 dead links |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Non-runner gates (`./le test weakened check`, `./le rfc check`, commit hooks, `./le doc check all`) reporting semantic populations | Explicitly out of scope for this spec (`Known Limitations`) and already scoped in the follow-up engineering spec | `plan/post-release/engineering/spec-gates-share-one-semantic-population.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Recorded via `./le spec review record` (`rounds 3`, `verdict CLEAN`, hash-pinned across all 60 Commit A entries; verified by `./le spec review check`) |
| `./le spec review check` | `CLEAN` |
| Rounds | 3 (Run 1 `ze-work` inline + fixes; Run 2 independent `research` review clean; Run 3 independent `research` review of `opererr.Wrap` commit-gate fix in `internal/le/verify/actions.go` clean) |
| Reviewer lenses used | logic+wiring, security+edge-cases, ci-verify-scope, docs+style |

### Run 2 (independent, `research`)
- Verified `doc-1`, `code-1`..`code-4`, `TallyLineMax`/`BufferedLen` in `suite_tally.go` and `TestALineWithoutAnEndIsBounded` in `alltests_tally_test.go`: code & docs **CLEAN**.
- Found 1 minor spec-table refresh (`r2-1`: `suite_tally.go` `ls -l` size/mtime + `internal/test/cli/ci_runner_test.go` path reference), resolved below before `./le spec review record`.

### Run 3 (independent, `research`)
- Verified commit-gate `opererr.Wrap` fix in `internal/le/verify/actions.go` (`scopeHere`, `scopeRefusal`): **CLEAN** (2 non-blocking NOTEs).
- Main-thread verification after edit: `./le --name win9 test unit pkg path ./internal/le/verify/` (`task-14865`: exit 0, 1 package ok), `./le --name win9 go lint run scope ./internal/le/verify` (`task-14879`: 0 issues), `./le go style check` clean.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Stale `packageVerdicts.failed` anchor in `qemu-integration.md` and `alltests_report.go`, plus missing source anchors after new examined-nothing sections in `ci-format.md` and `docs/functional-tests.md` | `docs/architecture/testing/qemu-integration.md`, `internal/le/test/qemu/alltests_report.go`, `docs/architecture/testing/ci-format.md`, `docs/functional-tests.md` | Updated anchor to `failedBatchPackages` and added verified `<!-- source: ... -->` anchors; verified by `./le doc check all` |
| code-1 | ISSUE | New helpers `RecordTally` and `SelectorDescription` exported while only called from same-package tests | `internal/le/test/functional/run.go`, `internal/le/test/functional/run_test.go`, `internal/test/cirunner/cirunner.go` | Unexported to `recordTally` and `selectorDescription`; verified clean by `./le repo check` |
| code-2 | ISSUE | `readExaminedNothing` did not clear `t.Skipped` / `t.SkippedCount` before parsing | `internal/test/runner/suite_tally.go` | Reset both fields at entry to `readExaminedNothing` |
| code-3 | ISSUE | Two `RunVerdict` switches lacked `default` panic guards (`switch-unmatched-nil-error`) | `internal/test/cirunner/cirunner.go`, `internal/test/cli/cmd_bgp.go` | Added `default: panic("BUG: unknown RunVerdict")` in all three `RunVerdict` switches |
| code-4 | ISSUE | Combined `\|\|` error/skip guards and `miss-answered-as-value` in `packageImportPath` flagged by `./le go style check` | `internal/le/test/functional/run.go`, `internal/le/test/qemu/alltests.go`, `internal/le/runlog/runlog.go`, `internal/test/runner/parallel.go`, `internal/test/runner/suite_tally.go` | Split `\|\|` guards, extracted `examinedNothingOutcome`, and switched `packageImportPath` to `(string, bool)`; all 48 changed Go files pass `./le go style check` |
| r2-1 | ISSUE | `Files Exist (ls)` for `suite_tally.go` needed updated size/mtime (`5333`) after restoring `TallyLineMax`/`BufferedLen`, and TDD tables referenced `cmd_bgp_test.go` instead of `ci_runner_test.go` | `plan/release/validation/spec-a-gate-reports-the-population-it-judged.md` | Refreshed `ls -l` row (`5333 29 Dec 22:05`) and corrected location to `internal/test/cli/ci_runner_test.go` |
| gate-1 | ISSUE | `./le arch error-inventory check` flagged two `leaction.ReportError(err)` calls in `scopeHere` missing structured operator fix text | `internal/le/verify/actions.go` | Wrapped both paths with `opererr.Wrap` and `scopeRefusal` (`errors.AsType[*opererr.Error]` passthrough); verified by `task-14865`, `task-14879`, and Run 3 reviewer |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/test/runner/verdict.go` | yes | `-rw-r--r--@ 1 thomas staff 1648 29 Dec 20:15 internal/test/runner/verdict.go` |
| `internal/test/runner/suite_tally.go` | yes | `-rw-r--r--@ 1 thomas staff 5333 29 Dec 22:05 internal/test/runner/suite_tally.go` |
| `test/runner/runner-empty-selection-examines-nothing.ci` | yes | `-rw-r--r--@ 1 thomas staff 1086 29 Dec 21:37 test/runner/runner-empty-selection-examines-nothing.ci` |
| `internal/le/test/qemu/alltests_tally.go` | yes (until Commit A `remove`) | `-rw-r--r--@ 1 thomas staff 5217 22 Dec 01:42 internal/le/test/qemu/alltests_tally.go` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Empty `.ci` selector prints `examined nothing` + usage and exits 3; `-h`/help exit 0 | `./le --name win9 test runner --pattern runner-empty-selection-examines-nothing` (`task-14771`: `1/1 PASS 105ms`), `internal/test/cirunner/` (`exit 0`), `internal/test/cli/` (`TestCmdBgp*` `task-14767` `exit 0`) |
| AC-2 | All-skipped `.ci` run exits 3 (`examined nothing: <n> selected, <n> skipped`); >= 1 executed preserves verdict | `internal/test/runner/` (`task-14767` `TestAnAllSkippedRunExaminesNothing|TestOneExecutedTestKeepsTheRunsVerdict|TestRunnerNamesAStaleBuild` `exit 0`, `task-14791` `TestALineWithoutAnEndIsBounded|TestAnAllSkippedRunExaminesNothing` `exit 0`) |
| AC-3 | Gating run fails undeclared examined-nothing suites and keeps declared native/host-skip suites green | `Suites` declarations on `suiteSmoke`, `policy`, `rsvpte` + `TestASuiteThatExecutedNoTest|TestADeclaredAllSkippedSuite` (`task-14767` `exit 0`) |
| AC-4 | Unit groups report package counts via `runlog.PackageResults` and fail zero-pass exit-0 runs | `internal/le/runlog/` & `internal/test/cirunner/` (`exit 0`, `job-unit-pkg-ecc4ff05.log`), `internal/le/test/unit/` ok (`task-14653`), `task-14775` lint clean on modified files |
| AC-5 | QEMU fails undeclared all-skipped suites and counts `unitPhase`/installer/`integrationPhases` packages | `internal/le/test/qemu/` focused tests (`task-14767` `exit 0`, `task-14791` `TestALineWithoutAnEndIsBounded` `exit 0`); `task-14796` `test weakened check` cleared `alltests_tally_test.go` |
| AC-6 | CI workflow publishes full-population scope before stage loop | `TestCIStagesRunUnderTheFullPopulationScope` (`task-14653`) & `TestRaceChangedExecutesTheWholeTreeAFullRunPublished` (`task-14661`) passed |
| AC-7 | Race pieces name population source and package count (or anchor commit skip reason) | `TestRacePieceNamesItsPopulationSource` passed `task-14661` |
| AC-8 | `raceStages` drops `Whole`; `Whole` stages reach no change-scope reader | `TestAPartialRaceGreenDoesNotReplaceAFullRaceRed` (`task-14638`), `TestAFullIdentityStageTakesAPartialRunsVerdict` (`task-14638`), `TestAWholeStageReachesNoChangeScopeReader` (`task-14657`) passed |
| AC-9 | Authoritative verdict rule in `docs/contributing/testing.md` with verified source anchors | `./le doc check all` (`task-189`) 0 errors on changed docs; `./le --name win9 doc check links` (`task-14714`) clean |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `./le test plugin --pattern <text matching nothing>` through `RunCISubcommandInner` and `cmd_bgp` run paths | `test/runner/runner-empty-selection-examines-nothing.ci` | File exists and passed post-Run-1 in `./le --name win9 test runner --pattern runner-empty-selection-examines-nothing` (`task-14771`: `105ms 1/1 PASS 15`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Verified in `.github/workflows/verify.yml` and `internal/le/verify/engine/scope.go`: before AC-6 the shard loop anchored at `before`/PR base and never invoked scope publication (`ZE_VERIFY_SCOPE_PACKAGES` unset), validated by `TestCIStagesRunUnderTheFullPopulationScope` (`task-14653`) |
| A-2 | confirmed | Re-verified callers in `internal/test/cli`, `internal/test/cirunner`, `internal/le/test/functional`, `TestHelpFormsStillExitZero`, and `./le --name win9 test runner -a` (`task-14708`: 23/26 passed, 3 failures only on missing host Mac loopback aliases) |
| A-3 | confirmed | Verified real `Suites` rows (`policy` 10/10 `needs-linux`, `rsvpte` 5/5 `needs-linux`, `suiteSmoke` `NativeReport`) and `TestADeclaredAllSkippedSuiteStaysGreen` |
| A-4 | confirmed | Verified against `.github/workflows/verify.yml` (`STAGE_MINUTES=150`, `GO_TEST_TIMEOUT=40m`, 13 shards) and `internal/le/verify/engine/stages.go` (`raceParts`: documented whole-tree piece durations `97m`, `33m`, `67m+`, all within 150m; live shard durations observed on post-push CI run per `R-3`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/contributing/testing.md`, `docs/architecture/testing/ci-format.md`, `docs/functional-tests.md`, `docs/architecture/testing/qemu-integration.md`, `docs/architecture/testing/verify-freshness-scope.md`, `docs/contributing/running-commands.md`, `ai/rules/commands.md` | `./le doc check all` (`task-189`) 0 errors across changed docs; `./le --name win9 doc check links` (`task-14714`) 0 dead links; `./le spec citation anchors spec plan/release/validation/spec-a-gate-reports-the-population-it-judged.md` exit 0 | yes |
| Sibling spec citations after Commit B removal | `git grep -n 'a-gate-reports-the-population-it-judged'` shows zero live path citations remaining (`spec-gates-share-one-semantic-population.md` repointed to `docs/contributing/testing.md` bare stem) | yes |
