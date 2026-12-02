# Testing

**When:** writing, changing, or deleting any test, before writing implementation code for new behavior, or changing plugin supervision, config reload or daemon stop
**Severity:** blocking
**Related:** completion, platform-linux, rfc-compliance

## Directives

- **A test MUST exist and MUST go red before the code that satisfies it is written.** A test that passes the moment it is written proves nothing about the code, so it MUST be strengthened until it fails.
- **Before implementation, acceptance criteria MUST name positive observable behavior and the permitted survivors with the reason they remain permitted.** If there are none, the criterion MUST state why. An absence-only assertion that passes when every input is dropped does not establish useful output. The harness-model design judgment in `ai/skills/ze-spec.md`, "Design admission judgment", checks this meaning; a native source-read marker or review artifact does not.
- **A red test means the code is wrong. MUST NOT weaken, skip, retarget, or delete a test to reach green, and MUST get an approval from an independent `ze-test-judge` agent before deleting or weakening any `*_test.go`, `.ci`, or `.et` content.**
- **A change MUST NOT be claimed done on unit tests alone.** A unit test proves the logic; only a `.ci` or `.et` proves the daemon exposes the behavior through the entry point an operator uses. Which suite runs which format, and what each one asserts, is `docs/functional-tests.md`.
- **A test that cannot run everywhere MUST carry `//go:build linux` on its file or `t.Skip` with a reason, and its assertion MUST NOT be widened to accept both outcomes.**

- **A `.ci` MUST be written and iterated in `test/draft/<suite>/`, and a live one MUST NOT be edited in place.** `test/<suite>/` runs on every verify in this checkout, including runs by other sessions, who then have to work out whether your half-written test is their regression.
- **The draft workflow MUST end in a promotion or a deletion.** The incubator is gitignored and skipped by every repo-wide gate, so nothing in it proves anything, and a session that finds one cannot tell abandoned scaffolding from work in progress. The commands are `docs/functional-tests.md`, "Writing a Test: Draft First".

- **A test, a sweep, an `le` tool or a lab MUST call the one function, or read the one file, that declares a runner, harness or lab rule, and MUST NOT carry a second copy of it.** A copy of the runner's placeholder expansion, a per-scenario copy of a lab-wide daemon setting, or a fixture classification kept inside one test file drifts from its source while every gate stays green. When a second reader needs a rule that lives in a test file, move the rule to a package both import. When every scenario needs a setting, put it in the lab-wide file and give it a test that refuses a scenario copy.

- **A test MUST answer one question, through the cheapest route that decides it: a unit test, then a `.ci`, then a lab.** A test that bundles several behaviours under one name costs every run the time of all of them, and its red does not say which behaviour broke, so the next session reads a setup or neighbour failure as the change's own red.
- **A test breaks this rule when its red would not say which behaviour broke, or when a unit test could decide its assertion.** Length is not the defect: a test whose question is a sequence (a reload, a lifecycle, a whole path from the user's command to the wire) MUST stay one test, because its pieces would no longer prove the sequence.
- **A new behaviour MUST get a new test, never assertions appended to an existing one.** `./le test cost report` ranks the tests that take the largest share of their suite or package, as candidates to read against this rule; its times are host-dependent triage and never a verdict.
- **Splitting a test MUST move every assertion into a new test, and a split that `./le test weakened check` flags MUST go to an independent `ze-test-judge` agent** like any other weakening: it passes only when each old assertion is present in a new test.

- **A change to an interop checker whose scenario has a committed recording MUST carry a replay test over that recording (`interoplab.ReplayScenario`), and the change MUST NOT be judged by a lab rerun alone.** The replay judges the checker's logic on the answers a real lab run gave it in seconds and with no Docker, so a wrong checker is found in one run, not one lab pass per guess. A reviewer refuses a checker change whose scenario holds a recording under its lab's `testdata/` and whose diff carries no such test. The layers each test proves, and how a recording is made and reviewed, are in `docs/architecture/testing/interop.md`, "Which layer proves what".
- **A recording MUST be reviewed before it is committed, like any fixture:** it carries environment variable names only, and an answer that holds a secret MUST NOT be committed.

## Fix Code, Not Tests

- **When a test fails, MUST show the observed failure, trace its cause to the producing code, fix that code, and rerun the existing failing test.** The test's expectations MUST NOT be weakened, simplified, or retargeted to match the code. When the mechanism underneath changes, the expectation stays and the replacement mechanism satisfies it.
- **Test data is covered too: a golden file, an expected output, a fixture, a `.ci` expectation MUST NOT be updated to turn a red run green without a `ze-test-judge` approval**, however plausible the new output looks.
- **If the test itself is wrong, MUST explain its exact defect and why its expectation is incorrect before changing or replacing it.** That explanation is what the `ze-test-judge` agent judges, and it MUST NOT replace the judgement.
- **Test and verification maintenance MUST be reported separately from product fixes.** Moving or replacing tests and refreshing snapshots MUST NOT be presented as fixing the product.

- **Two weakenings pass the gate and MUST be judged by hand.** `writeWeakening` reads structure, so it sees neither an expected value changed in place (`Equal(t, 1, x)` to `Equal(t, 2, x)`) nor a rewrite that repoints an existing test at new behavior: the function count and the assertion count are unchanged, and the coverage loss is semantic.
- **A new behavior MUST get a new case, and an existing test MUST NOT be repurposed to carry it.** The behavior that test verified still needs proving.

- **A test weakening MUST be approved before the edit by an independent agent running the `ze-test-judge` skill, MUST NOT be put to the owner, and the judge's verdict MUST be recorded with `./le test weakened approve unit <package>.<TestName> reason "<the judge's verdict>"`.** The agent that made the change MUST NOT judge it or record its own approval, and one approval names one test, never a tree or a file. The edit hook and `./le commit create` read the row from `tmp/commit-weakening-approved-<session>.md`, keyed on the main thread's namespace, so a subagent's edit sees its parent's record; the commit carries each used row as a `Weakening-approved:` line, and a row a landed commit used approves nothing further. An `RFC-approved:` row for the unit also accepts its weakening. The route is in `docs/contributing/testing.md`, and the design in `docs/architecture/testing/test-health.md`.

## The Affected Population Is Not the Edited Population

- **The tests you write for a change are written against its new contract, so they are green by construction and say nothing about whether the change is safe. The population that can go red is the one written against the old contract, which is exactly the population you did not edit, and it MUST be run before the change is claimed done.** Every gate here scopes itself to `git diff --name-status`, so that population is outside all of them and is yours to derive.
- **When a payload shape changes, you MUST search for the new key name as well as the old one.** Searching what you remove finds code that stops working; it cannot find a branch that already reads the key you added, for a different producer, and now handles your payload wrongly and quietly.
- **A design that changes a wire MUST derive its census from actual producer/consumer source searches and MUST account for every writer and reader site, including unchanged and non-Go carriers.** The search evidence MUST name its scope, terms and a known producer/consumer control; the subsystems the spec declares and the first files opened are not that population. The harness-model design judgment in `ai/skills/ze-spec.md`, "Design admission judgment", refuses each missing known site independently. A source-read digest proves freshness, not complete coverage.

- **A change to what Ze does (a default, an enforcement, a refusal, an output format) MUST convert or re-validate, in the same work, every user of that behavior the repository carries: configs, `.ci` bodies, fixtures, benchmarks, interop scenarios, pinned digests and docs.** A user left on the old contract fails in one of two ways: it goes red where nobody looks, or it stays green because the new behavior removed what it checked, such as a test that passes only because its routes are now dropped, or a benchmark that times a selection of zero.
- **For configs, `TestRepositoryConfigsValidate` (`internal/component/config/cli/validate_corpus_test.go`) is the mechanism: it validates every Ze config the repository carries, and it MUST be run when validation tightens.** It does not read what a test expects, so the `.ci` expectations, benchmarks, `needs-linux` suites, interop checkers and pinned digests that use the behavior MUST be found by search and run.

## Lifecycle Regressions

- **A change to plugin start-up, plugin supervision, a plugin's failure handling, config reload or daemon stop MUST select every scenario in the table below that the change can reach, and MUST prove each selected scenario with a test that asserts the outcome its page declares.** The outcome is the plugin's resulting state, the warning or refusal the operator sees, and whether the daemon keeps running. A test that checks only that the daemon is still up proves nothing about the scenario.
- **The proof MUST be a `.ci` test through the daemon, and a scenario whose interleaving a `.ci` cannot reproduce reliably MAY use a controlled seam in a Go test instead.** The spec names each scenario that took the seam, and why.
- **Where the plugin runs both internal and external, each selected scenario MUST run in both modes.** The external mode crosses a process boundary that the internal mode never does, so a pass in one mode says nothing about the other.
- **The spec MUST name each scenario in the table that the change cannot reach, with the reason.** An unnamed scenario reads the same as a forgotten one.

Each row names where the expected outcome is declared, never the outcome itself, so the page stays its only statement.

| Scenario | Where the expected outcome is declared |
|----------|----------------------------------------|
| A plugin's process ends after it declared, once for each `failure-policy` value (`restart`, `ignore`, `fatal`) | `docs/architecture/api/process-protocol.md`, "Failure-Policy Declaration" |
| A plugin fails a startup stage after it declared | `docs/architecture/api/process-protocol.md`, "Failure-Policy Declaration" |
| A restarting plugin passes its restart bound, within the window and over the daemon's life | `docs/architecture/api/process-protocol.md`, "A restart is bounded" |
| The operator's `respawn` leaf disagrees with the declaration (`false` on a `restart` plugin, `true` on one that declared it must not restart) | `docs/architecture/api/process-protocol.md`, "The `respawn` leaf" |
| A plugin exits during the stop drain or during teardown | `docs/architecture/api/process-protocol.md`, "A stop ends every restart" |
| A signal arrives during the stop: in the config fence, in the drain, and after teardown began | `docs/architecture/hub-architecture.md`, "A signal during the stop follows one table" |
| A reload or commit arrives after shutdown began | `docs/architecture/hub-architecture.md`, "A commit that reaches the gate after shutdown began" |
| A plugin crashes during verify, crashes during apply, misses its deadline, or reports `broken` | `docs/architecture/config/transaction-protocol.md`, "Failure Modes" |
| A reload's context ends during a plugin's startup handshake, or a sibling fails while the plugin waits at the tier barrier | `docs/architecture/api/process-protocol.md`, "A failure during a reload means the plugin failed" |
| A plugin dispatches another plugin's command at startup | `docs/architecture/plugin/plugin-system.md`, "Startup phases and callbacks" |

## Proving a Test Discriminates

- **A discrimination proof MUST state whether its re-run actually ran.** `go test` keys a cached verdict on the files the test binary opened, which is narrower than a source hash: a producer the test reaches through `exec`, a compiler it invokes, or an interpreter it shells out to is not one of those files, so mutating it changes no cache key and the tool answers `ok (cached)` for a run that never happened. The tell in the output is a bare `ok` with no duration.
- **A mutation to package source owes nothing further; a mutation to an exec-reached producer MUST defeat the cache with `-count=1`, or drive the producer through a runner that keeps no Go cache, and say which was done.** A `.ci`, `.et`, `.wb` or Docker run has no Go result cache at all, so the caveat MUST NOT be applied where it cannot apply.
- **Applying `-count=1` everywhere MUST NOT be treated as the answer.** It spends the cache of a gate that already costs tens of minutes; the obligation is to know which category the proof is in.

- **New branches owe a measured coverage figure, not an inferred one.** Run the package under `-covermode=count` and read the count for each new outcome. A test list read by name says which behaviors somebody meant to cover.
- **Between the patch and the run, you MUST verify the mutation applied, with a diff that comes back non-empty or a grep for the mutated text.** A patch that fails to apply leaves the test running against unmodified source, so it passes, and the artifact of that attempt is byte-identical to a successful proof. It is the worse half of the trap: a stale cached verdict at least ran once against real code.
- **Restore by copying back a pristine copy saved first; `git checkout --`, `git restore` and `git stash` are banned** and would discard another session's uncommitted work in the same file.

**An applied discrimination cut MUST carry `// MUTATION-APPLIED` and MUST NOT reach a commit; a discrimination note recording which break would redden a test MUST carry `// MUTATION:` and belongs at HEAD.** The two are opposite states wearing one word today. A note is prose above a test naming the break that proves it, which is what a tagged test owes (`ai/rules/interop-and-goal-validation.md`). An applied cut is an edit to product code that makes the product wrong on purpose, for the seconds between breaking it and observing the red. Notes at HEAD in `_test.go` files are right to be there; an applied cut that reaches HEAD ships the defect the test was written to catch, with the test green over it.
**A session that stops an agent mid-proof MUST search the tree for an applied cut before it commits anything.** The window between applying a break and observing the red is where an interruption does its damage, and the agent that held the intent is gone. No gate finds an applied cut. A search for the marker MUST cover `_test.go` files too.

## RFC-Tagged Tests

- **A test carrying an `RFC requirement: <id> <polarity>` tag MUST NOT be edited to match the code.** It is the proof behind a public claim in `docs/features/rfc-status.md`, and `./le rfc check` counts it as that proof, so the edit retires the evidence while the claim stays up. Fix your code instead.
- **A change to an RFC-tagged test MUST be approved by an independent agent running the `ze-test-judge` skill, which approves only when the old expectation is wrong against the RFC text it cites, and it MUST NOT be put to the owner.** The agent that made the change MUST NOT judge it. The judge's verdict MUST be recorded before the edit with `./le rfc approve unit <package>.<TestName> reason "<the judge's verdict>"`, which writes one row into the main thread's `tmp/commit-rfc-approved-<session>.md`; `writeWeakening` and the commit gate both read that file from disk, the commit carries each row it used as an `RFC-approved:` trailer line, and the generated script drops the used rows once the commit lands. That row also accepts a weakening of the same unit.

- **Every gated requirement MUST have both a positive and a negative test, and the assertion MUST name the exact outcome rather than a floor.** A negative-only test passes when the code rejects everything and a positive-only test passes when it accepts everything, so only the pair pins behavior to the requirement. `GreaterOrEqual(TreatAsWithdraw)` is also satisfied by `SessionReset`, so it cannot fail when the implementation over-reacts.

- **A tagged test that is added, moved, deleted or re-tagged MUST NOT be followed by a regeneration, and `ai/RFC-REQUIREMENTS.md`, `standards/rfc/requirements/`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt` and `docs/features/rfc-status.md` MUST NOT be committed**: the five are derived and untracked (`internal/le/rfc/register.go`). Writing a tag carrier removes them, a command that names one rebuilds it, and `./le rfc check` reads the summaries and the tags rather than any generated file.
- **Which carrier a tag MAY live in, and what evidence kind and tier it earns, is `docs/contributing/rfc-implementation-guide.md`.** A tier is derived from the carrier and MUST NOT be declared by the test.

- **The `functional/verify` tier MUST be read as "this suite runs when the change set reaches it", and MUST NOT be read as "this `.ci` runs on every gating run".** A gating run selects its suites from the recorded suite map, in full mode as well as fast mode (`docs/architecture/testing/verify-freshness-scope.md`), so a green functional stage is not evidence that one tagged `.ci` executed, and the suite that carries the tag is what you run when you need that evidence. The tier itself stays derived from the `Gating` list in `internal/le/test/functional/suites.go` and never from the map, so no requirement loses a tier when a run rules its suite out.

- **A unit test file whose `RFC requirement:` tags, proof and gap alike, all cite one RFC MUST be named for it, `rfcNNNN_<topic>_test.go`, and a file named for an RFC MUST carry a tag for that RFC or the marker `// RFC naming: untagged -- <reason>`.** The reason MUST be on the marker's line and MUST state what the file tests and why no tag fits, such as a red defect probe or an RFC that states no requirement the test proves. A file whose tags cite two or more RFCs MAY carry any name that claims no RFC it does not tag. `./le rfc check` reports a file that breaks either direction.
- **A misnamed test file MUST be moved with `./le rfc move from <old> to <new>` and MUST NOT be moved by hand,** because the move rewrites the discrimination records and audit verdicts keyed by the old path, and a byte-pure move then owes no new record. The prefixes and the repair are "Test file names" in `docs/contributing/rfc-conformance-gates.md`.

## Iteration Workflow

- **A numeric test id is a position, not an identity, so the stable scenario or Go test name MUST be used in any verification command, handover, gate subset, or evidence claim.** The runner's one-based ordinal is a display position over a sorted fixture population, so adding or renaming an earlier fixture silently renumbers every later row. Why a positional name is stable and a positional number is not is `docs/architecture/testing/runner-architecture.md`.

- **A `ze.log.<subsystem>` key in a `.ci` test MUST name a real slog subsystem.** An internal plugin's logger name is `CanonicalSubsystemName` of its registry name (`internal/component/plugin/inprocess.go`), which turns every hyphen into a dot, and `getLogEnv` (`internal/core/slogutil/slogutil.go`) reads the key through `env.Get`, which treats a dot, an underscore and a hyphen as one separator (`normalize`, `internal/core/env/env.go`). So a plugin registered `bgp-adj-rib-in` reads `ze.log.bgp.adj.rib.in`, `ze.log.bgp.adj-rib-in` and `ZE_LOG_BGP_ADJ_RIB_IN` alike. A key that names no subsystem in any spelling sets nothing and leaves the level at the WARN default with no error. `checkLogSubsystemKeys` (`internal/le/doc/wiring/checks.go`) refuses a hyphenated key whose reading matches no subsystem the Go source declares.

- **A crash is not the only reproduction, so `./le test stress-repro run` MUST carry its `any-failure` keyword for a load-dependent failure that is not a crash.** By default only a crash signature (panic, `DATA RACE`, runtime error) counts and everything else is discarded down to the last 500 bytes, so an assertion flake exits non-zero, matches nothing, and the run reports "not reproduced" while throwing the evidence away.

- **A no-build stress reproduction tests the isolated binary set it was given, so after changing daemon source you MUST rebuild before trusting its verdict**, otherwise a fixed bug still "reproduces" against the stale binary. Run the owning `./le test functional <suite>` action once; `internal/le/test/functional.Prepare` rebuilds the isolated daemon and runner pair.
- **A flake MUST NOT be hunted by looping `./le test functional gating` or `./le verify worktree`** (which an agent never runs): use `./le test stress-repro` against the suspected suite.

## CI Sleep Justification

- **A sleep MUST be converted to a deterministic wait whenever a condition exists to wait on** -- `fixture.Poll` around `fixture.Dispatch`, an SDK readiness callback, a context, or a `wait_until` / `dispatch_until` engine step. A duration is what a test writes when it cannot name the condition, so naming that condition is the work. For a compiled observer, the observer peer-wait guards in `internal/test/fixture` (`TestPluginObservers08WaitForTheScriptedPeer`, `TestPluginObservers12WaitForTheScriptedPeer`, `TestTacacsObserversWaitForWhatTheirCIExpects`) refuse an observer that does not wait for what its `.ci` expects.
- **A sleep that stays MUST carry its justification marker, in the form `// sleep(<kind>): <reason>`, and the reason MUST name a mechanism a later reader can check and overturn.** Two producers enforce it: `./le doc wiring` at gate time and the Write/Edit hook at edit time. The closed set of kinds, what each reason owes, where the comment goes, and the ratchet that caps how many sleeps exist are `docs/architecture/testing/ci-format.md`.

## Temporary Files

- **A scratch file MUST go under this session's own directory, and the system `/tmp` MUST NOT be used.** `dir=$(./le session scratch ensure)` prints the `scratch/` subdirectory of `tmp/session/<YYYY-MM-DD>-<session-id>/`. A fixed name at the `tmp/` root names the same file for every session in the checkout. `bashScratch` and the Write/Edit scratch check in `internal/le/hookruntime` refuse that path.

## Native Test Actions

- **A compiled observer MUST report an assertion failure by returning an error, and MUST NOT print a line and return `nil`.** `fixture.Observe` can still request a clean daemon shutdown, so `expect=exit:code=0` does not prove the observer's assertion and MUST NOT be relied on alone. `fixture.Run` passes the returned error to `fixture.ReportFailure`, which emits the `ZE-OBSERVER-FAIL` sentinel the runner detects.
- **An assertion on a production log line SHOULD be preferred over either**, because it verifies the production code path rather than the observer: `expect=stderr:pattern=<decision log>` plus `reject=stderr:pattern=<wrong outcome>`.

- **A commit and a push owe the focused test for what they changed, run once; the full gate is a release check and is owed by neither.** That focused test MUST run through a native action: `./le test unit pkg path <dir>/ [run <regex>] [vet]`, which carries the feature tags on every run and the race detector on a test run (a `vet` runs without it), or a component group (`./le test unit bgp`).
- **A package run the short action does not express (`-v`, `-count`, a benchmark, a tag the feature set lacks) MUST go through `./le job run label unit-pkg quiet command go test -race -tags "$tags" <package>`, with the tags written out.** The `$tags` recipe is in `docs/contributing/running-commands.md`, "A bare `go test` is not `./le test unit`". Everything after `command` is the child's argv unchanged, so the `PKG=` spelling belongs to `./le test fuzz` and `go test` refuses it as an import path.
- **A bare `go test` MUST NOT be used in its place.** `internal/le/go/toolchain.Toolchain` gives native actions the repository build cache and the feature tags, and a shell run has neither.

**The action or page in the row MUST be used; the obligation is derivable but the
name is not, and a hand-written second copy of it drifts.**

| Situation | Action or page |
|-----------|----------------|
| Which suite runs which format, and what each `test/<subdir>/` asserts | `docs/functional-tests.md` |
| `.ci` directives, sleep kinds, the sleep ratchet, the accept-only baseline | `docs/architecture/testing/ci-format.md` |
| Any change to `//go:build linux` code | `./le test qemu all` |
| Changes to nftables, FIB, or OSPF kernel programming | `./le test qemu netns suites firewall,policy,ospf,ospfv3` |
| Build tags, virtual substitutes, and native action wiring for Linux-only code | `ai/rules/platform-linux.md`, read in full first |
| A change to reactor lock or shared state (`session*.go`, `forward_pool*.go`, `peer.go`, a new goroutine there) | `./le job run label unit-pkg quiet command go test -race -count=20 -tags "$tags" ./internal/component/bgp/reactor/...` (with `$tags` from `docs/contributing/running-commands.md`), and paste the output as the evidence |
| A VPP backend's Apply pipeline | the `vppOps` seam and scripted `fakeOps` tests, never a running VPP daemon (`internal/plugins/traffic/vpp/apply_test.go`) |
| A suite or gate went red | the failing job's log from `./le test` or GitHub CI, then that group's focused rerun command and nothing wider |
| Whether the suite is healthy enough to claim it | `docs/features/test-health.md`, generated by `./le test health update` |
| Reproducing a load-dependent failure | `./le test stress-repro` against the suspected suite |
