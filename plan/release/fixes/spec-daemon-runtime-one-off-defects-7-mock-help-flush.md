# Spec: Daemon runtime one-off defects (7) - Preserve mock and test command help at process exit

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | le |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Seven mock server flag sets and eight test harness flag sets can exit with their usage or error text still in the stderr relay. |
| Depends | - |
| Phase | implementation |
| Handoff | - |
| Updated | 2026-11-30 |

Parent umbrella: `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`. This child owns the 2026-09-06 mock-help row.

## Task

Make each of the fifteen remaining Go flag parsers under `internal/test/mock/` and `internal/test/cli/` that calls `flag.ExitOnError` return control to its caller on help or parse failure. A caller asking for help gets the command's complete usage and exit 0. A caller supplying an unknown flag or a malformed flag value gets the flag package's diagnostic and complete usage, once, with exit 2. Each handler returns before starting its server or suite. Keep successful invocation, existing command-specific help forms, post-parse validation and runtime error behavior.

Ordinary mock and test commands run with Ze's stderr relay installed. On normal return `cmd/ze/main.go::main` explicitly calls `flushCrashlog` before `os.Exit(code)`. Its defer serves a panic unwind. A process exit inside the flag package bypasses both paths. Let the existing process owner drain stderr.

## Required Reading

- [ ] `ai/doors/system.md` and `ai/doors/le-tooling.md` → Constraint: reach both the registered development command and its underlying handler. Keep the le personality and its command registrations.
- [ ] `docs/architecture/testing/ci-format.md`, `docs/architecture/testing/runner-architecture.md`, `docs/functional-tests.md` → Constraint: fixtures depend on the helper's success path and startup output. Exit from flag handling before any fixture runs.
- [ ] `internal/le/register.go`, `internal/le/test/harnesstool/`, `cmd/ze/main.go`, `cmd/ze/dispatch.go`, `internal/core/crashlog/crashlog.go` → Decision: return the chosen status through the existing handler and dispatcher. Leave stderr ownership in main.
- [ ] `internal/test/mock/dns/dns.go`, `internal/test/mock/dns/dns_test.go` → Constraint: DNS already returns after printing. Its bad-flag status is 1. Preserve it as an existing caller contract.

## Current Behavior

| Production entry | Producer of the current result | What the fix preserves |
|---|---|---|
| `le mock peeringdb`, `radius`, `irr`, `rpki`, `cymru`, `rtr`, `tacacs` | The matching package's `Run` builds a process-exiting flag set. Its existing parse-error return becomes reachable when the mode changes. | Each mock's usage text, flags, normal startup and runtime statuses. |
| `le mock syslog`, `le test scale l2tp` | `cli.CmdSyslog`, `cli.CmdL2tpScale` return integer codes. Syslog is under the CLI source tree. The scale area strips the member word before invoking L2TP. | Existing valid port, timing and scale arguments. |
| `le test editor`, `web`, `exabgp`, `bgp <suite>` | `CmdEditor`, `CmdWeb`, `CmdExabgp`, `CmdBgp` translate their inner errors to status 1 and may print them. The flag package has already printed a parse error and usage. BGP selects the suite before building its flag set. ExaBGP can strip a suite word. | Keep runtime errors at 1 and their existing print policy. Keep BGP's top-level help distinct from, for example, the flag-set help of `bgp encode`. |
| `le test peer`, `le test vpp` | `zeTestParsePeerFlags` and `zeTestParseVPPCLI` return a pointer and a boolean. At their callers a missing pointer can currently mean displayed help or a semantic refusal. | Keep peer post-parse refusals (for example TTL 256) at 1. Preserve VPP's positional help and the distinct `vpp stub` dispatch. |
| Already returning parsers | `dns.Run` returns 0 on help and 1 on parse failure. Some other CLI commands already use returning flag sets. Several of the eight affected CLI handlers also recognize leading help before calling Parse. | Preserve each existing early-help path and previously returning command. Exercise help after a valid flag where leading help bypasses Parse. |

**Measured on the native binary before the change.** All 12 `./le mock peeringdb --help` invocations returned 0. Seven emitted zero stderr bytes, and five emitted all 745. All 12 unknown-flag invocations returned 2. Eight emitted all 796 bytes, two emitted 695, one emitted 51 and one emitted zero. The byte counts describe the observed build. The tests assert content so an intentional usage edit does not turn a measurement into a magic length.

**Product boundary.** A census of `internal/component/` at `fcde3c013f` found sixteen further process-exiting flag sets: twelve in `config/cli`, two in `plugin/cli`, one in `bgp/cli/cmd_plugin.go` and one in `cli/client/main.go`. These are product command entrypoints with their own callers. Child 7 of the daemon runtime umbrella owns the two development harness trees. Neither its implementation nor its source guard walks the shipped component packages.

## Existing Mechanisms

| Mechanism | Producer | What it supplies | Use here |
|---|---|---|---|
| Crashlog initialization and drain | `cmd/ze/dispatch.go::dispatchMain`, `internal/le/register.go::init`, `internal/core/crashlog/crashlog.go::ShouldSkipInit`, `cmd/ze/main.go::main` | le's skip predicate selects registered shell callbacks. The ordinary mock and test argv reach crashlog.Init and normal main explicitly drains the relay. | Return to that existing boundary. |
| Returning flag set | `internal/test/mock/dns/dns.go::Run` | `flag.ContinueOnError` returns `flag.ErrHelp` or a parse error after emitting usage. | Adopt its return mechanism and retain the fifteen affected parsers' existing externally visible 0/2 codes. |
| Forwarding and admission | `internal/le/test/harnesstool::Answer`, `RunnerAnswer`, `Area`; each handler's `RegisterForwarding` | Helpers run directly. Admitted suites can execute in a child, whose status is propagated; admission may present its own combined output/log. | Preserve admission and test the handler's own stderr separately. A directly forwarded mock exercises the real process streams without the job wrapper. |
| Explicit handler exit checks | `internal/le/go/style/style.go::CheckAdded` / `osExitFinding`; `.golangci/ruleguard/modern.go::noHandlerOsExit` | The Go style checker flags a newly added direct os.Exit call in a handler. The lint rule matches the direct call outside its named exceptions. A handler declaring ExitOnError calls flag.Parse; Go's flag library makes the exit call. | Keep the direct guards. Add the two-tree guard at the flag policy reference in the harness, resolving the standard library import. |
| Process-image replacement and forced daemon termination | `internal/core/crashlog/exec_unix.go::Exec`, `.golangci/ruleguard/modern.go::crashlogExec`, `cmd/ze/hub/main.go::exitForced`, `docs/architecture/diagnostics/crash-capture.md` (“The decisions”) | Exec drains before replacing the image. The execve lint matches raw syscall.Exec and unix.Exec outside crashlog. The forced-exit handler drains before writing its final message and exiting. | A command help request or invalid flag must return a result. Neither deliberate process-leave mechanism handles it. |
| Existing test infrastructure | `internal/test/mock/dns/dns_test.go::TestHelpPrintsTheZone`, `internal/test/cli/dut_resolution_test.go::TestSuiteRunnersResolveDUTThroughBuildZe`, `cmd/ze/ze_le_personality_test.go::buildPersonality` and `invokePersonality` | Examples of checking meaningful usage, AST inspection, and executing a binary built from the working source with separate output streams. | Use these patterns for return, guard and native-process checks. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `ai/doors/le-tooling.md` | Where it sits | development harness | `le` is a personality of `cmd/ze` | agrees | The real-process test builds that personality and checks its original stderr. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | Each Docker interop suite and scenario checks only the kernel capabilities it actually requires | agrees | The changed parser runs before the mock server starts. It introduces no interop capability requirement. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | End the historical 4.2 api-flow comparison when the first route has been added back | agrees | ExaBGP flag handling ends before a fixture starts. Historical and acknowledged observation boundaries remain with their existing comparators. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | Repair the scoped VPN helper startup race in spec #4 | agrees | The command keeps its parse-success flow. The plugin startup repair and its wire test stay in effect. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | A missing relay grant stays visible while the device is offline | agrees | Web tests proceed to their existing browser actions after parsing; the parser accepts or declines an invocation before any alarm is read. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | End the old occurrence. Show a new alarm only if fresh samples qualify. | agrees | The returning web usage path has no sampling or reconnect input. Web test execution retains the existing checks. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | When a critical alarm becomes visible again after its cause clears | agrees | Returning web help completes before the browser starts and changes no notification delivery. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | Leave unstarted devices on their prior version | agrees | The web command starts no rollout on help or a parse error. No rollout code changes. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | Add the device Alarms tab | agrees | The web harness retains its browser actions and device-page assertions. Its parse failure now returns to the caller. |
| `docs/architecture/testing/runner-architecture.md` | Facts | harness execution and stderr | "Ordinary le mock and test commands initialize the stderr relay. After dispatch returns, main explicitly flushes the relay before exiting. Its deferred flush covers a panic unwind." | agrees | The fix returns control to main so its existing drain runs. |
| `docs/architecture/testing/runner-architecture.md` | Facts | harness execution and stderr | "Before the help-output repair, seven mock flag sets and eight CLI flag sets used Go's ExitOnError policy. The DNS mock already returned 0 for help and 1 for an invalid flag." | agrees | Keep the fifteen commands’ external status and the DNS mock’s distinct status. |
| `docs/architecture/testing/runner-architecture.md` | Facts | harness execution and stderr | "In twelve pre-repair runs of le mock peeringdb --help, all returned 0. Seven wrote zero bytes to stderr and five wrote 745. In twelve runs with --definitely-unknown, all returned 2. Eight wrote 796 bytes, two wrote 695, one wrote 51 and one wrote zero." | agrees | Test complete output and a post-return witness, since an uncorrected process can still print the entire page on one run. |
| `docs/architecture/testing/runner-architecture.md` | Facts | harness execution and stderr | "The harness forwards a mock server’s arguments and integer result directly. An admitted suite may re-execute as a child and report the child’s output through its job." | agrees | Check the canonical process streams on a directly forwarded mock and separately check the integer handlers of admitted suites. |
| `docs/architecture/testing/runner-architecture.md` | Facts | scope and regression guard | "The explicit-exit style checks recognize calls to os.Exit, and the execve lint recognizes calls to syscall.Exec or unix.Exec. An ExitOnError flag set in a handler leaves the terminating os.Exit inside Go’s flag package." | agrees | Check the two harness source trees for the flag policy at the caller; direct-exit and execve checks retain their existing jobs. |
| `docs/architecture/testing/runner-architecture.md` | Facts | scope and regression guard | "The product component sources at fcde3c013f also contain sixteen ExitOnError flag-set constructors: twelve in config/cli, two in plugin/cli, one in bgp/cli and one in cli/client." | agrees | The regression guard walks only the two harness trees whose commands this child repairs. |
| `docs/architecture/diagnostics/crash-capture.md` | The decisions | existing process-leave mechanisms | An execve goes through `crashlog.Exec`, which drains the relay before it replaces the image. | agrees | Preserve the intentional exec and forced-exit paths. Returning from a flag parser lets main perform the normal-exit drain. |

## Data Flow

1. The registered `le` personality selects a forwarding helper or suite. A helper receives its arguments through `Answer`; `test scale` selects the L2TP member; suites such as `test bgp` use `RunnerAnswer` and may re-execute in an admitted child.
2. A help shortcut that already returned still returns. When Go's flag parser handles help, it prints the usage and returns `flag.ErrHelp`. On malformed input it writes the reason and usage and returns the parse error.
3. Carry help and parse failure distinctly through any intermediate error or boolean result. At the integer entry boundary produce 0 or 2 exactly once. Keep ordinary post-parse errors separate so they retain their established exit status and diagnostics.
4. The result returns to the owning process. Its explicit flush drains stderr before main exits. With valid arguments the existing server or suite continues on its original path.

**Changed-wire census.** These branches precede listener creation, fixture execution and protocol output. The observable interface here is command status and diagnostic text on stderr. No configuration, RPC or network wire format changes.

## Risks & Assumptions

| Risk | Early signal | Mitigation |
|---|---|---|
| R-1: A wrapper treats parse refusal as runtime error or help. | Bad flag exits 0/1, adds an extra error line, or starts work. | Test the integer entrypoint and returned result on unknown flags and malformed typed values, and retain post-parse failure controls. |
| R-2: A leading help shortcut passes a test while Parse can still exit. | A direct child exits with no post-call marker. | Exercise a flag before help for parsers with shortcuts and use a bounded subprocess with a marker written only after the handler returns. |
| R-3: A scheduling race lets a broken process test emit the whole page. | A single native invocation passes on the old code. | Require deterministic return markers as well as real-process output. |
| R-4: A test sees root help or job chatter. | The expected helper's usage header or tail is missing. | Compare distinct stdout/stderr for a directly forwarded mock and exercise explicit suite words in direct handler tests. |

| Assumption | Basis | Validation |
|---|---|---|
| A-1: Current parsing paths are exactly seven mock and eight CLI flag sets. | Source census of both trees and their registrations on 2026-11-30. | Run the syntax-tree guard on both trees and show it detects a deliberately restored offending call. |
| A-2: Returning from the handler reaches the drain. | `main` calls the explicit flush after dispatch, and the callback predicate excludes ordinary mock commands. | Run the native process with the real command registration and capture both streams. |

## Wiring Test

| Entry point | Feature code | Test |
|---|---|---|
| Registered `le mock peeringdb --help` and unknown flag | `peeringdb.Run` → `harnesstool.Answer` result → main drain | `TestMockHelpAtProcessExit` uses a working-source le binary. |
| All fifteen integer handler entrypoints | Command-specific argument normalizer, flag parser, wrapper status and stderr | `TestHarnessFlagHandlersReturn` uses an isolated child and verifies the post-return marker. |

## Acceptance Criteria

| AC ID | Input or condition | Expected behavior | Permitted survivors and why |
|---|---|---|---|
| AC-1 | Help, an unknown flag, and a malformed value for a typed flag on each of the fifteen existing exiting parsers. Give BGP a valid suite and exercise shortcuts and parser-handled help. | The handler returns to its caller, with complete command-specific usage on stderr, 0 for help and 2 for a flag parse error. On error it emits the flag diagnostic once before that usage. Valid arguments keep their interpretation, routine runtime/semantic failures keep their codes, and neither help nor parse failure starts work. | Already-returning commands retain their own established status and help forms, including DNS's 1 for invalid flags. A help spelling recognized before Parse may still print that handler's own help, because existing callers use it. |
| AC-2 | Scan production Go sources in both named trees, including mock subdirectories. | A guard passes over the repaired source and fails with file and line for a reintroduced reference to the standard flag package's ExitOnError policy. Test the positive detector on a deliberately offending input; a comment or literal naming the policy is harmless. | A parser using ContinueOnError is allowed. The sixteen component constructors use a different command surface and lie outside both scanned trees. Test fixtures may illustrate the prohibited source without making the guard match fixture text. |
| AC-3 | Invoke the freshly built standalone le personality through its registered `mock peeringdb` command, with help and then an unknown flag. | Both invocations finish. Stdout is empty. Help has its usage header, body and final declared option text on stderr with status 0. The refusal is the diagnostic plus that same complete usage with status 2, including its final newline. | Job admission may decorate output for a suite; this process-level oracle uses a direct helper. Root help has its own contract. |

## TDD Test Plan

| Test | Behavior and discriminating control |
|---|---|
| `TestHarnessFlagHandlersReturn` | For each repaired entry, redirect/capture streams in an isolated test child. A parent checks an out-of-band result written after return, the actual integer status, and command-specific beginning and tail of stderr. The bad flag text is followed by the same complete usage as the corresponding parser-level help. Include leading help and later parser-handled help where the entry has a shortcut; choose only flags that precede any positional argument. Validate a safe success or semantic error through existing tests as appropriate, including the peer TTL refusal. A child that exits directly with the nominal 0 or 2 lacks its return marker and fails deterministically. |
| `TestMocksAvoidFlagExitOnError`, `TestCLISubcommandsAvoidFlagExitOnError` | Run the same standard-library-aware AST guard for both source trees, recursively. Resolve a named import alias or dot import of `flag`, report file and line, skip quoted text and comments, and refuse an empty source walk. Include a small positive/negative syntax fixture. |
| `TestMockHelpAtProcessExit` | Reuse the cmd/ze personality test's `buildPersonality` and `invokePersonality` helpers. Capture the fresh `le` binary's full help and parse refusal. Compare full streams including the final option line. A run against the old binary may intermittently pass, so AC-1 independently checks normal return. |

## Files to Modify

- `docs/architecture/testing/runner-architecture.md` — verified observations on command return, the stderr relay and the pre-repair native baseline.

- `internal/test/mock/peeringdb/peeringdb.go`
- `internal/test/mock/radius/radius.go`
- `internal/test/mock/irr/irr.go`
- `internal/test/mock/rpki/rpki.go`
- `internal/test/mock/cymru/cymru.go`
- `internal/test/mock/rtr/rtr.go`
- `internal/test/mock/tacacs/tacacs.go`
- `internal/test/mock/dns/dns.go` — correct the comment describing sibling flags once the fix lands.
- `internal/test/cli/cmd_peer.go`
- `internal/test/cli/cmd_editor.go`
- `internal/test/cli/cmd_l2tp_scale.go`
- `internal/test/cli/cmd_bgp.go`
- `internal/test/cli/cmd_vpp.go`
- `internal/test/cli/cmd_web.go`
- `internal/test/cli/cmd_exabgp.go`
- `internal/test/cli/cmd_syslog.go`

## Files to Create

- `internal/test/cli/help_flush_test.go` — direct handler cases for both source trees and their AST guard.
- `cmd/ze/mock_help_output_test.go` — native process regression using existing personality helpers.

## Integration Checklist

| Surface | Disposition |
|---|---|
| Command registration, help/completion inventory | Existing names, arguments, usages and registered handlers; the fix is in their parse results. |
| Functional entry | AC-3 checks the native binary. Unit tests cover the other handlers without starting servers and test suites. |
| Configuration, schema, telemetry, dependencies and doctor codes | No new public surface, resource or runtime dependency. |

## Documentation Update Checklist

| Surface | Disposition |
|---|---|
| DNS mock source comment | Correct the description of the sibling parser policy once all siblings return. |
| Test harness docs and examples | Commands keep their syntax and expected status. Verify `docs/functional-tests.md` examples when implementing. |
| Owned journal | Record the measured native reproduction, source change and deterministic return check in the existing 2026-09-06 row at closure. |

## Design presentation

### What changes

The seven mock server parsers and eight CLI parsers return after writing help or a flag error. Their callers can finish cleanup and return the same process code that Go's flag package previously chose itself.

### Before and after

`./le mock peeringdb --help` can exit successfully with an empty page today. After the repair the usage reaches stderr through its last option and exits 0. An unknown flag prints its reason followed by the full usage and exits 2. The caller receives a normal return in both cases.

### Alternatives set aside

Flushing from each usage printer would duplicate process cleanup and still exit from inside the flag library. Changing the shared crash logger or making every write synchronous would change other personalities and their normal output costs. The existing DNS mock demonstrates the smaller return path.

### Documents departed from

None.

### Choices for Thomas

Approve preserving complete usage and diagnostics for these fifteen parsers, their 0/2 exit statuses, and the existing DNS behavior.

## Implementation Steps

1. Add the direct handler/AST checks and native process regression. Record a pre-fix absent return marker and offending source location.
2. Convert the fifteen flag sets. Keep help, parse errors and post-parse failures distinguishable through each public integer handler.
3. Run the scoped handler, syntax and native personality tests, plus existing regressions in the changed mock and CLI packages.
4. Verify the journal row and close through the independent review.

### Critical Review Checklist

| Check | What the reviewer verifies |
|---|---|
| Return through the public handler | Help and both classes of invalid flags reach the post-return witness for all fifteen parsers. An inner helper returning normally is insufficient if a wrapper changes the status or emits a second diagnosis. |
| Preserve different kinds of help | The BGP suite word reaches the suite parser. The peer, web and other leading-help shortcuts still work, including parser-handled help after a valid flag. A genuine run or semantic error retains its established result. |
| Source guard | The two source trees have a nonempty census, bad syntax fails the walk, and qualified references resolve the standard flag package. An intentionally offending input identifies its source position. |
| Whole page from the actual binary | The PeeringDB invocation writes the declared usage through its final option line; the refusal contains one diagnostic and that same page. Both leave stdout empty. |

### Deliverables Checklist

| Deliverable | Verification method |
|---|---|
| Seven mock parsers and eight CLI parsers return their result | `TestHarnessFlagHandlersReturn` checks the out-of-band post-return witness and the status. The DNS control keeps its established status on invalid flags. |
| Regression protection for both harness trees | `TestMocksAvoidFlagExitOnError` and `TestCLISubcommandsAvoidFlagExitOnError`, together with the positive and negative detector controls. |
| Exit-time output and ordinary return | `TestMockHelpAtProcessExit` runs the binary through the registered command, checks both streams and compares the actual help and refusal. |
| Harness documentation and journal | The Facts in `docs/architecture/testing/runner-architecture.md` identify the baseline as historical. The 2026-09-06 journal row names the repaired handler boundary and its regression evidence. |

### Security Review Checklist

| Check | What the reviewer verifies |
|---|---|
| Side effects on malformed arguments | Parsing ends before opening a listener, loading credentials or starting a suite. A parse failure cannot become a success or fall through to execution. |
| Argument handling and diagnostic streams | The caller passes the original arguments directly to the parser. The refused flag is reported once and no diagnostic is added to stdout, which the harness may use as data. |
| Test isolation | Each subprocess uses its own marker and captured streams with bounded execution. A process terminated before the public handler returned cannot satisfy the return check. |

## Owned journal rows

| Class file | Date | Surface |
|---|---|---|
| `output-lost-to-an-exit-past-the-flush` | 2026-09-06 | Test mock and harness command help |

## Work Not Done

Sibling daemon defects remain with their existing children of `plan/release/fixes/spec-daemon-runtime-one-off-defects.md`.

## Review Gate

- [ ] Independent code and spec review.
- [ ] Owned journal row marked fixed with evidence.

## Checklist

- [ ] Deterministic baseline fails and the repaired handlers pass.
- [ ] Complete output observed through the native command.
- [ ] Named source guards and scoped package tests pass.
