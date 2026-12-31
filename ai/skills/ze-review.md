---
name: ze-review
description: Quick single-pass review of uncommitted changes for bugs, edge cases, security and missing tests, and the spec Review Gate. Use after implementing or fixing; /ze-review-deep is the exhaustive version.
---

# Review For Issues

Quick single-pass review (~2 min) for bugs, edge cases, security gaps, and missing tests in uncommitted changes.

This review answers: **"What can go wrong that nobody planned for?"**

See also: `/ze-review-deep` (exhaustive multi-agent review), `/ze-review-spec` (spec completeness check), `/ze-review-docs` (documentation accuracy)

## Delegation

The main thread gives the scope and phase to `ze-read`, sends independent
briefs together and verifies the returned evidence. It does not run the steps
inline (`ai/rules/planning.md`). The reader follows `ai/rules/context-economy.md`
for symbol lookup and returns any blocking question to the main thread.
Report conclusions and what would disprove them in under 40 lines. Cite the
producing file and symbol for each claim (`ai/rules/evidence.md`).

The main thread saves one diff under `$(./le session scratch ensure)` and
passes its path to every reviewer. It identifies the changes. Verify each
finding in the source (`ai/rationale/ze-review.md`, "One diff file for every reviewer").

- **Read the per-spec state file first.** When a spec is claimed, run
  `./le spec state latest spec <spec-stem>` and read the reported file.
  It carries each implementation phase's handoff: files changed with a digest,
  covered AC-N rows, and green checks. Read it before the diff. Do not re-read a
  source file only to learn what the digest already tells you.
- **Reading it NEVER reduces this review's independence or its lens count.** The
  digest says what was TOUCHED. It is not evidence. It never stands in for
  reading a file you must judge. Every finding still names the PRODUCING
  function, read from source (`ai/rules/evidence.md`). Every step and lens below
  runs in full.
- **Review is not a cost target** (why: `ai/rationale/ze-review.md`, "Review is
  not a cost target"). Never skip a lens, a step, or a source read
  to make it shorter.
- **Scale the LENS COUNT to what the change can break.** Run all three lenses
  when the diff touches any of these:
  - a guard or a ratchet
  - a wire format or a protocol path
  - a generated artifact together with its generator
  - a security or authorization surface
  - a test that pins any of the above

  Use at least two lenses otherwise (`ai/rules/planning.md`).
  The count is not padding where it applies
  (`ai/rationale/ze-review.md`, "Three lenses where they apply"). The artifact is required for every
  closure commit carrying code, whichever count you run
  (`commit.reviewGateProblems`, `internal/le/commit/review.go`). This scales the
  WORK and never the requirement, and `rounds` stays bounded by what the
  passes FIND.

## Steps

0. **Automated pre-checks (run both, fix or report findings before proceeding).** Both are light actions that read the tree, so a reviewing agent runs them itself. Every other run this review wants is heavy: a test rerun that would confirm a finding, a lint, a compile check, `./le rfc check`. A reviewing agent lists each as an owed command in its report (the exact line, what it proves, the result it expects), and the main thread runs them one at a time:
    - `./le repo check` catches the mechanical subset of steps 2-4 (stale source anchors, line-number anchors, unwired exports, spec AC completeness, CLI handler coverage) without manual review.
    - `./le test weakened check` for uncommitted changes, or `./le test weakened check base origin/main` to also cover committed-but-unpushed work (why not `main`: `ai/rationale/ze-review.md`, "Auditing against origin/main"). The audit reads accepted rows from each commit in the audited range and suppresses each matching structural finding. Treat every remaining `[DELETED]` and `[WEAKENED]` finding as a **BLOCKER**. A test edited to match broken code IS the defect, not the fix.

1. **Size the change (BEFORE any other analysis):** Count the changed lines and files. Ask "is this change bigger than the problem it solves?" A diff bigger than its problem gets ONE finding: a BLOCKER naming the smaller change. The review stops there (`ai/rules/simplicity.md`, `ai/rules/context-economy.md`; why: `ai/rationale/ze-review.md`, "A diff bigger than its problem"). Size decides the spec and the phase sequence, and nothing else (`ai/rules/context-economy.md`). It never caps the review rounds, which `ai/rules/planning.md` "Work Phases and the Review Loop" owns. The rounds are bounded by what they FIND. `./le spec review record` refuses more than five without `rounds-reason <reason>` naming a PRODUCT defect a later round found; a sixth round also needs `owner-authorised <reason>` from Thomas.

1b. **Test shape:** For each test the diff adds or grows, apply `ai/rules/testing.md`, "one question per test". A test that breaks it is an ISSUE naming the split or the cheaper route. A test the diff does not touch is never a finding.

2. **Wiring verification (before any analysis of correctness):** For every new function, type, handler, route, config option, CLI command, or plugin introduced in the diff, prove it is reachable from a user entry point (why it leads: `ai/rationale/ze-review.md`, "Wiring first").

    For each new symbol, answer: **"What user action reaches this code?"** If you cannot name one, it is a BLOCKER.

    | New code type | Wiring check |
    |---------------|-------------|
    | Exported function/method | `grep` or LSP `findReferences` for at least one caller outside its own file and test files |
    | Struct / type | Same: at least one non-test consumer |
    | HTTP handler / web route | Registered on a mux (`srv.Handle`, `mux.HandleFunc`, etc.) and reachable from `hub/main.go` or `web/server.go` |
    | CLI command | Registered via `command.MustRegisterLocal` or `registry.RegisterRoot` in a `register.go` with a blank import chain to `main.go` |
    | CLI command (completion) | Command appears in tab-completion (YANG command tree with no `ze:hidden true` on the command or its ancestors). A command without completion is undiscoverable. See `ai/rules/cli.md` "Command Completion". |
    | Plugin | Has `register.go` with `registry.Register()`, appears in generated `all.go` (or will after `./le repo update`) |
    | Config option / YANG leaf | YANG module registered, leaf read by runtime code (not just parsed) |
    | Env var | `env.MustRegister()` call exists, `env.Get*()` call exists |
    | Metrics | Metric created AND updated somewhere reachable |
    | Event / send type | Listed in plugin `Registration.EventTypes`/`SendTypes`, at least one subscriber/caller |
    | Runtime dependency (file path, socket, listen port, kernel module, external binary, cert, procfs/sysctl, netlink socket) | A registered `ze doctor` check exists (plugin `Registration.DoctorChecks` or owning-package registration) AND its diagnostic code is registered via `diagnostic.Register` in the owning package (`register_doctor_codes.go` or `register.go`). A new dependency with no doctor check is a BLOCKER: agents cannot verify host readiness before starting the daemon. See `ai/rules/repo-maintenance.md`. This surface is verified nowhere else in the pipeline. |

    **Do not skip this step.** "The code compiles" and "tests pass" do not prove wiring. A function with zero callers outside tests is dead code in production. Report every unwired symbol as a BLOCKER finding.

    **If any wiring BLOCKER is found:** report it immediately. Do not proceed to the remaining review steps until the user acknowledges (why: `ai/rationale/ze-review.md`, "Wiring first").

    **Top-down feature walkthrough (MANDATORY for new features):** The bottom-up check above proves existing code is reachable. It cannot find code that should exist but was never written. For every new feature (new NLRI family, new plugin, new protocol, new command category), also trace TOP-DOWN:

    1. Enumerate every user-facing operation the feature enables (decode, encode, announce, withdraw, display, configure, filter, `ze bgp decode`).
    2. For each operation, trace the full path from user entry point through every component that must participate. Name every link in the chain.
    3. If any link has no implementation, that is a BLOCKER: "feature chain broken at [component]."

    | Feature type | Reference to compare against | Key registration/handler checklist |
    |-------------|-----------------------------|------------------------------------|
    | NLRI family | MUP plugin (`bgp/plugins/nlri/mup/`) | family registered, splitter registered, `registry.Registration{}` with RunEngine + InProcessNLRIDecoder + InProcessNLRIEncoder + InProcessRouteEncoder, command handler, functional test |
    | System plugin | An existing plugin of the same shape | `registry.Register()` in `register.go`, blank import in `all/all.go`, event types, send types, YANG schema |
    | BGP plugin | An existing BGP plugin of the same shape | `Registration{}` fields, hook functions, config handling |
    | Bridge command | An existing bridge command family | `parseFamilyToAFISAFI` case, `convertAnnounceFamily` regex, command parser, event translation |
    | CLI command | An existing CLI command | `command.MustRegisterLocal`, handler, completion, YANG entry |

    Find the most similar existing feature. Diff its registrations, handlers, and tests against the new feature. Report anything the reference has that the new feature lacks as a BLOCKER: "missing [component] -- reference [feature] has it in [file] [symbol]."

3. **Functional test coverage (BLOCKING — immediately after wiring):** For every new or changed user-facing behavior in the diff, verify a functional test (`.ci` or `.et`) exists that exercises the full path. Apply the mapping from `ai/rules/testing.md`: match the change type to the required test directory and check for a test covering the behavior.

    | Change type | Required test |
    |-------------|--------------|
    | BGP wire behavior | `.ci` in `test/encode/` or `test/decode/` with hex match |
    | Plugin behavior | `.ci` in `test/plugin/` with API commands |
    | Config option | `.ci` in `test/parse/` |
    | CLI subcommand | `.ci` in `test/ui/` |
    | Web endpoint | `.ci` in `test/web/` |
    | Editor behavior | `.et` in `test/editor/` |
    | Config reload | `.ci` in `test/reload/` |

    For each user-facing behavior: **"Which functional test proves this works through the daemon?"** If none exists, report it as a BLOCKER. Unit tests alone do not satisfy this check.

    **Exception:** pure internal refactors with no user-visible effect, or changes where an existing functional test already covers the path.

4. **Documentation drift check (BLOCKING for user-visible or architecture changes):** For every changed source file and every changed behavior, verify documentation stayed current. The page edit belongs in THIS diff (`ai/rules/documentation.md`). A diff that changes documented behavior and carries no page edit is an ISSUE here. A closure step planning to write it later does not answer this check.

    | Change type | Required doc check |
    |-------------|--------------------|
    | Config/YANG/parser | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md`, and any guide examples use accepted syntax |
    | CLI command/output | `docs/guide/command-reference.md` and command docs match handler grammar/output |
    | API/RPC/event/send type | `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, and plugin docs match types/handlers |
    | Plugin registration/inventory | Runtime inventory docs match registry or the live daemon `show plugin list` output |
    | Architecture/data flow | Relevant `docs/architecture/*` claims match current source and have source anchors |
    | Metrics | Telemetry docs list metric names and labels |
    | New feature, native action, or verification gate | `ai/INDEX.md` keyword + task rows updated; `docs/architecture/` if the decision is structural; `ai/rules/repo-maintenance.md` if a new hook/gate. Per `ai/rules/repo-maintenance.md`. A feature that cannot be found from `ai/INDEX.md` or a discovery surface is an ISSUE. |

    **Public pages (BLOCKING when operators see the change).** Run `./le doc pages list` yourself, `path <directory>` for an uncommitted diff and `spec <stem>` or `commit <revision>` for landed work, then the search `ai/rules/documentation.md` names, before you read the spec's `### Public Pages` table or the news fragment. A page in this repository that the diff makes wrong and does not correct is an ISSUE. So is a `none: <reason>` the search contradicts, and a `no-news` reason on a change that adds or alters configuration, a command or its output, unless it names the fragment that covers it. A wiki page left behind is a NOTE naming it, because the wiki sync owns that edit.

    Read each page the fragment names under `checked` against the diff: the gate proves that the page was named, never that it is right. One the diff made wrong is an ISSUE. So is a `feature` the change does not belong to, because the gate then asks about the wrong feature's pages.

    **What the commit gate cannot see (look for each in the diff).** `./le commit create` asks for news only when it finds a changed setting or command declaration (`docs/architecture/le-tooling.md`, "What a change does to commands and settings"), and about the pages with a declared tie only. When operators see one of these and neither a page nor the news says so, it is an ISSUE:

    | Not seen | Example |
    |----------|---------|
    | What a command does behind an unchanged declaration | a handler that prints another value, a default applied in Go |
    | What another function returns to a declaration | a view that a protocol provider builds |
    | A registration made through a helper outside `internal/component/command` and its `registry` | a wrapper that registers for its caller |
    | A field of an entry given to `pluginserver.RegisterRPCs`, which decides who may run the command and how | a changed `RequireExplicitAuthz`, `NotReadOnly` or `RequiresSelector` |
    | An environment variable | `env.MustRegister` |
    | Go outside `cmd/`, `internal/` and `pkg/` | a program under `deploy/` |
    | A page with no declared tie, and the homepage | `internal/le/site/homebody.go`, `website/data/features.json` |
    | Work landed under another spec name | commits made before a rename or a split: `./le doc pages list commit <revision>` reads each one |

    Also grep `docs/` for `source: <changed-file>` for every changed source file. If any anchored claim is stale or missing after the code change, report an ISSUE. If a user-visible behavior changed and no documentation was updated or explicitly proven unnecessary, report an ISSUE.

    **The design-documents lens (when a spec is claimed and carries `## Design documents`).** For each row, read the page at what the row cites, then the diff. A diff that breaks what a decision row forbids, under an `agrees` verdict, is a BLOCKER. A `departs` row whose page and decision row the diff does not correct is a BLOCKER (for a published standard, the page is Ze's summary of it). A design page that `./le spec design documents spec <path>` now derives for files the implementation added, and the table lacks, is an ISSUE that sends the spec back to Thomas. With no claimed spec, read the `## Design decisions` section of each changed file's `// Design:` pages instead: a diff that does what a row forbids is a BLOCKER, since no approval admits it.

5. **Identify changed files:** Run `git diff --name-only HEAD` to find all modified files.
6. **Read the actual code:** For every changed file, read the diff. Understand what changed.
7. **Understand intent via history:** For each changed region, run `git log --oneline -5` and `git blame` on the modified lines. Understand WHY the old code existed. Flag if the change removes a guard, workaround, or constraint that was added deliberately.
8. **Removed-behavior audit:** For every line the diff DELETES or replaces, name the invariant or behavior it enforced. Then search the new code for where that invariant is re-established. If you cannot find it, that is a finding: a removed guard, a dropped error path, a narrowed validation, a deleted test that covered a real case. This step is distinct from step 7: step 7 asks "why did the old code exist?" This step asks "is the protection still there?"

    **Test rewrite check (BLOCKING):** For every test file where the diff changes assertions (not just adds new ones), verify the OLD behavior is still tested. A test rewritten to cover a new issue while dropping the old assertion is a coverage regression, even when the assertion count stays the same (why this step: `ai/rationale/ze-review.md`, "The test rewrite check"). Ask: "what did the old assertion prove, and where is that proof now?" If it is nowhere, report as BLOCKER: "test rewrite dropped coverage of [old behavior]." Rule: `ai/rules/testing.md` "Test Rewrite as Replacement."
9. **Check code comments:** Read WARNING, INVARIANT, NOTE, and TODO comments in modified files. Verify the changes do not violate stated invariants or ignore documented constraints.
10. **Trace data flow:** For each changed component, trace data from entry through transformations to exit. Verify boundaries are respected.

    **File publication:** Apply the named-file publication rule in `ai/META-DECISIONS.md`, “Code and dependencies,” to each changed file-producing path.

11. **Apply edge case techniques:** Apply EVERY technique in the table below to every changed component.
12. **Security review:** Apply the security checklist to every user-controlled input.
13. **Allocation review:** Check every `make()` in changed code for unbounded sizes.
14. **Logic correctness review:** Read every changed function and check for:

    | Check | What to look for |
    |-------|-----------------|
    | Inverted condition | `if err != nil` guarding the success path, `&&` vs `\|\|` swapped |
    | Wrong variable | Copy-paste where the second use still references the first variable |
    | Off-by-one | `<` vs `<=`, `len-1` vs `len`, loop starts at 1 when it should start at 0 |
    | Unreachable branch | `switch` case that can never match, `if` after an unconditional return |
    | Missing return/break | Fall-through in switch, early-return path that forgets cleanup |
    | Shadowed variable | `:=` in inner scope hiding an outer variable the function relies on |
    | Integer truncation | `uint16(bigValue)` silently wrapping, `int(uint32Val)` on 32-bit |
    | Nil dereference path | Method call on a receiver that could be nil (check callers) |
    | Guard that fails open | A check whose miss/error/empty path returns the permissive value (allow, admin, nil error, "no violation") instead of denying. See `ai/rules/evidence.md` |
    | Valid-looking zero value | A bare map read (`m[k]`) or lookup whose zero result reads downstream as a legitimate answer: allow, match-nothing, success, count-of-1. `v, ok := m[k]` and handle `!ok`. Note a present-but-empty value passes `ok`: check `!ok \|\| len(v) == 0` when empty is also wrong |

    For each function: does the code do what the function name says?

    **Guard audit (BLOCKING when the diff adds or changes a guard).** For every check in the diff whose purpose is to reject, ask:

    1. **Does it fail closed?** Name the miss/error/empty path and the value it returns. If that value is permissive, it is a BLOCKER. A guard that neither denies nor logs does not exist.
    2. **Is the guard driven from its entry point in a test?** A unit test on the helper proves the helper, not that any caller reaches it with the input that matters. A green unit test on an uncalled guard is worse than no test: report as BLOCKER, "guard tested only via helper, no test drives it from [entry point]." Check the guard is reachable with the rejecting input at all: a constraint that cannot receive the value it rejects is inert.
    3. **Does the diff assert a safety property it does not prove?** Any doc, comment, or spec line in the diff claiming a check denies something ("RBAC denies privileged actions", "validated by YANG") must be traced to the producing function. If the diff does not prove it, report as BLOCKER: a false safety claim is the shield that stops the next reviewer asking. Per `ai/rules/evidence.md`.

    Never discard a finding here for being "unlikely": these degrade silently and each looks correct locally.

15. **Performance review:** Check changed code for unnecessary allocations and algorithmic issues, especially on hot paths (see `performance.md` "Hot Path Rule" for the list).

    | Check | What to look for |
    |-------|-----------------|
    | `fmt.Sprintf` / `fmt.Errorf` on hot path | Use `textbuf.Buffer`, `errors.New`, or append-based alternatives (see `performance.md`) |
    | `.String()` concatenation on hot path | Use `AppendTo` or `textbuf.Buffer` chain |
    | Allocation inside a loop | `make()`, `append()`, or string building per iteration when a single buffer outside the loop suffices |
    | Heap escape via interface boxing | Passing a concrete value through `any` or `interface{}` on a hot path |
    | Heap escape via closure capture | Closure capturing a local variable forces it to heap |
    | Redundant computation | Same derivation computed multiple times when it could be computed once and reused |
    | Missing precomputation | Value derived from configuration or negotiated state that does not change per-request but is recomputed on every call. Precompute at setup time, store on the struct, reuse on the hot path |
    | O(n^2) or worse | Nested loops over the same collection, linear scan inside a loop when a map lookup suffices |
    | Map with string key from known set | `map[string]V` where `map[uint16]V` or typed enum key would avoid hashing overhead |
    | `string([]byte)` for comparison | Compare bytes directly instead of converting to string |
    | Callee allocates what caller could provide | Function does `make([]byte, n)` when caller has a buffer in scope (see `performance.md`) |

    Cold paths (startup, config load, CLI one-shot) are exempt. Focus on hot paths as defined in `performance.md`.

16. **Plugin traversal + config-surface check:** If config structure changed, grep for all code reading the old structure. When the diff nests a config container, adds a plugin `show`/RPC command, registers a wire method, or adds a plugin-loading `.ci`, also apply the **Config-Surface & Command-Tree Checks** section (golden-snapshot sync, merged-node description parity, nested-ConfigRoot unwrap, needs-linux for dependency-pulling `.ci`).
17. **Altitude and simplicity check:** For each change, ask two questions. Both are about the amount of machinery, and they fail in opposite directions.

    **Too shallow (altitude):** is this fix at the right depth? A special case layered on shared infrastructure is a sign the underlying mechanism should be generalized instead. Prefer deepening the shared abstraction over adding per-caller workarounds. Report bandaid fixes as ISSUE with the deeper alternative named.

    **Too much (simplicity, `ai/rules/simplicity.md`):** is this the simplest FULLY CORRECT answer? For every construct in the table below that the diff adds, name the requirement or the second use case behind it. When neither exists, report as ISSUE, naming the construct and the simpler shape.

    | Construct in the diff | Report unless |
    |-----------------------|---------------|
    | New interface, or a new generic mechanism | A second implementation or a second call site exists in this diff or in the tree |
    | New config option, flag, or function parameter | A caller needs a different value, or an operator asked for the choice |
    | New wrapper, adapter, or layer | It transforms something (type conversion, error wrapping, defaults) |
    | New branch, guard, or error path | An input can actually produce that state |
    | New retry, cache, pool, or worker | A measurement, not an expectation, showed the problem |
    | A rewrite where a small change restores correctness | The small change was tried and does not restore it |

    **A simplicity finding never asks for less correctness.** Cutting an acceptance criterion, an RFC MUST, a test, or a guard is the opposite failure. It is already a BLOCKER under steps 3, 14, and 21. Quality is 0% compromise, and this step cuts machinery only.
18. **Project rules cross-check:** For each changed file, verify compliance with applicable rules (steps 14-15 above cover logic and performance specifically; this step covers structural and convention rules):

| Changed code touches | Check against |
|---------------------|---------------|
| Wire encoding/decoding | `performance.md` -- WriteTo(buf, off), no append/make in encoding |
| New goroutine | `goroutine-lifecycle.md` -- long-lived worker, not per-event |
| Naming (types, JSON keys, YANG) | `go-standards.md`, `cli.md` -- kebab-case JSON, ze- prefix |
| Plugin code | `plugins.md` -- proximity, YANG required, import rules |
| CLI handler | `cli.md` -- flag.NewFlagSet, exit codes, stderr for errors, tab-completion |
| Config parsing | `config.md` -- fail on unknown keys, no `version 3;` line for the edition of the syntax |
| New data wrapper/struct | `architecture.md` -- lazy over eager, no identity wrappers |
| Any new abstraction, option, layer, or parameter | `simplicity.md` -- the simplest fully correct answer, and nothing beyond it |
| A refusal, error answer, `Warn`/`Error` log line, report-bus raise, or doctor check | `user-facing-errors.md` -- every operator refusal is an `opererr` error whose fix is the exact command on its last line, a daemon error answer goes through `plugin.OperatorErrorResponse`, and context lands on line 1 with no repeated prefix; every `Warn`/`Error` line and raise names a declared doctor code under `code` (no other value under that key, a transient problem also raised), and a line reporting nothing wrong is `Info`/`Debug`. A doctor finding carries `Fix`, and the check sits at the phase whose process holds what it reads: live daemon state at `runtime` only, a plugin's runtime check answered by its own `OnDoctorCheck`, no bind probe judging a port its own daemon holds (`docs/architecture/doctor-and-health-checks.md`). Read the diff for each; the gates catch only part of it |
| Any changed Go file | `docs/contributing/ze-go-style.md` -- the style pass below |

    **Style pass (every changed Go file).** These seven are judgement calls that no linter and no other step in this review makes. Each maps to a section of `docs/contributing/ze-go-style.md`.

    | Ask | Report unless |
    |-----|---------------|
    | Can a peer reach this `panic()`? Trace the input back to the socket | The state is only reachable from a Ze defect. A malformed message is an operating error and returns an error. This is a BLOCKER when the trace reaches a socket |
    | What bounds this loop, queue, retry, or cache? | A bound is stated in the code. An endless loop by design says so in a comment above it |
    | Does this name say what the value IS? | The name carries the concept, not the Go type. `famStr` is the failure, `family` is the fix. A qualifier goes last, by descending significance |
    | Does this new lifecycle, resource, or paired call state its obligation? | The doc comment says MUST on BOTH sides. `Stop` names `Wait`, and `Wait` names `Stop` |
    | Does the diff duplicate a value that already exists, or alias one? | The copy matches a trigger in `docs/architecture/buffer-architecture.md`, "When a copy is deliberate". Two names for one fact will disagree |
    | Can this operation be called with data that is not yet initialized or validated? | The operation is a method of, or takes as its parameter, the type that only a successful constructor or transition returns ("One type per lifecycle state"). A new state field checked by an `if`, a new exported field that holds an invariant, and a `BUG` panic that guards a state the type allows are each this finding, in code written from 2026-10-04 |
    | Is this return type wider than it needs to be? | The extra dimension is used. Prefer nothing over `bool`, `bool` over a value, a value over `(value, ok)`, and `(value, ok)` over `(value, error)` |

    Report each as an ISSUE naming the section, except the `panic()` trace, which is a BLOCKER.

19. **Filter false positives:** Before reporting, discard findings that match any of these:

| False positive | Why discard |
|----------------|-------------|
| Pre-existing issue the goal does NOT depend on | Not introduced by these changes. If the goal depends on that path, "pre-existing" never excuses it: the test is dependency, never causation (`ai/rules/planning.md`, "Work Phases and the Review Loop") |
| Linter/compiler-catchable (imports, types, formatting) | `./le go lint run` catches these separately |
| Issue on unmodified lines, when the goal does not depend on it | This review does not cover it. Never discard an always-in-scope class this way (`ai/rules/planning.md`, "Work Phases and the Review Loop", which owns the list). An absence sits on no changed line, so this row would otherwise swallow every one of them |
| Intentional behavioral change clearly related to the broader diff | Not a bug, it is the point |
| General quality concern not tied to a specific bug | Too vague to act on. A simplicity finding from step 17 is NOT this: it names the construct, the file, and the simpler shape |
| Contradicts a project rule but has an explicit override comment in code | Intentional exception |

    **Never discard wiring, functional-test, removed-behavior, logic, altitude, or hot-path performance findings.** These always survive this filter (why: `ai/rationale/ze-review.md`, "Findings the filter never discards").

    **PLAUSIBLE by default.** Do not discard a finding for being "speculative" or "depends on runtime state" when the state is realistic: concurrency races, nil on a rare-but-reachable path (error handler, cold cache, missing optional field), falsy-zero treated as missing, off-by-one on a boundary the code does not exclude, retry storms, regex that lost an anchor. These are real findings. Only discard when you can prove the scenario is impossible from the code (quote the guard, cite the type constraint, show the invariant).

20. **Interop and goal validation check:** If the diff implements or modifies protocol behavior (BGP capability, NLRI family, session behavior, wire format, authentication), verify per `ai/rules/interop-and-goal-validation.md`:
    - Does an interop test scenario exist that proves this works with another daemon?
    - If the spec has a Goal Validation table, is every goal backed by concrete evidence?
    Missing interop test for protocol work is a BLOCKER. Empty goal validation for a completed feature is an ISSUE.

21. **RFC compliance check:** If the diff implements or modifies protocol behavior covered by an RFC, verify the code against the RFC summaries in `standards/rfc/short/`.

    **When to run:** The diff touches wire encoding/decoding, message handling, capability negotiation, state machine transitions, timer behavior, NLRI parsing, attribute handling, or any code with existing `// RFC NNNN` comments.

    **How to check:**
    1. Identify relevant RFCs: check the spec's Required Reading section, scan the diff for `// RFC` comments, and list the `standards/rfc/short/` summaries of each protocol the diff touches.
    2. Read every matching `standards/rfc/short/rfcNNNN.md` summary.
    3. For each MUST/MUST NOT in the summary that applies to the changed code, verify the implementation enforces it. Check: is there a code path that violates the requirement?
    4. For each SHOULD in the summary, verify the implementation follows it or has an explicit reason not to.
    5. Verify that every MUST enforced in the changed code has a `// RFC NNNN Section X.Y: "quoted requirement"` comment directly above the enforcing code (per `ai/rules/rfc-compliance.md`).

    | Finding | Severity |
    |---------|----------|
    | Code violates a MUST/MUST NOT | BLOCKER |
    | Missing `// RFC` comment on a MUST enforcement | ISSUE |
    | Code ignores a SHOULD without justification | ISSUE |
    | MAY clause implemented without user decision | NOTE |

    **Skip this step** if the diff has no protocol code (pure config, CLI, web, docs).

22. **Report findings** by ID and severity ("Follow findings across rounds" below):
    - **BLOCKER:** Bug that will cause incorrect behavior, crash, or security vulnerability
    - **ISSUE:** Logic error, performance problem on hot path, missing test, or an unhandled case that an operator, a peer or an attacker would plausibly meet
    - **NOTE:** Suggestion, minor observation, or a case nobody would plausibly meet in production. It gets no fix, no spec, no journal row and no further round (`ai/META-DECISIONS.md`, "How agents work")

    A defect in TEST-ONLY code (a helper, a fixture builder, a `.ci` or `.et` script, a runner under `test/`) that cannot reach the product is a NOTE, whatever it would score in shipped code. It keeps its severity when it leads to NO TESTING (the test never runs, the harness never reaches the code, the assertion is swallowed, the fixture builds the wrong scenario), when it changes what the test PROVES, or when it stops a gate refusing what that gate exists to refuse (`ai/rules/planning.md`, "A defect in test-only code is not a finding in the product", and `ai/rules/testing.md`, "Test Code Is Held to One Standard").

## Edge Case Techniques (MANDATORY)

Apply each technique to every changed component. These find bugs that happy-path review misses.

| Technique | What to do | Example |
|-----------|-----------|---------|
| **Read actual validation** | For every input validation, read what the function ACTUALLY accepts, not what the spec says it should. Does the code match the stated intent? | `unicode.IsLetter()` accepts CJK, but spec says "alphanumeric" |
| **"What if 1MB?"** | For every user-controlled string, ask: what happens if it is 1MB? Check for length bounds at the validation point. | Peer name with no length limit flows into every JSON response |
| **Degenerate valid input** | After verifying individual character checks pass, ask: what input passes ALL checks but is still wrong? | `"---"` passes `[a-zA-Z0-9_-]` char check but is a useless selector |
| **Symmetry check** | When validation exists for X, grep for all parallel paths that accept the same kind of input. Are they all validated? | Peer names validated but group names not |
| **Grep the old pattern** | When a structural change adds a new path, grep for ALL code that reads the old structure. Every hit is a potential miss. | `grep '["peer"]' plugins/` finds code that does not handle groups |
| **Both-levels-set** | For any inheritance/override mechanism, test with config at BOTH levels simultaneously. Verify override order is correct. | Group sets `role customer`, peer sets `role provider` -- which wins? |
| **Boundary enumeration** | For each validation rule: test last valid, first invalid, empty, max-length, and "looks valid but semantically wrong." | Name at exactly 255 chars (valid) vs 256 (invalid) |
| **Nil/missing path** | For every optional field or nullable reference, trace what happens when it is absent. Does the code handle nil gracefully? | `ctx.Reactor()` returns nil before daemon starts -- does `isKnownPeerName` crash? |

## Security Review (MANDATORY)

For every user-controlled input that enters the system:

| Check | Question |
|-------|----------|
| Character set | What characters does the validation ACTUALLY accept? (Read the code, not the comment) |
| Length | Is there a maximum length? What happens at the boundary? |
| Injection | Does this string flow into shell commands, SQL, JSON, or log formatting? |
| Resource | Can a malicious input cause unbounded allocation, CPU, or output size? |
| Confusion | Can two different inputs produce the same internal representation? (homoglyph, case folding) |
| Allocation | Does any `make(map, N)` or `make([]T, N)` use a user-controlled size? Can N be large enough to OOM? |

## Allocation Safety (MANDATORY)

For every `make()`, `append()`, or buffer allocation in changed code:

| Pattern | Risk | Mitigation |
|---------|------|------------|
| `make(map[K]V, len(userInput))` | OOM if input is huge | Cap size or validate input count before allocating |
| `make([]T, 0, userCount)` | OOM if capacity is attacker-controlled | Use a bounded initial capacity, grow via append |
| `append()` in unbounded loop over external data | Memory grows without limit | Check loop iteration count against a maximum |
| `json.Unmarshal` into `map[string]any` | Arbitrary nesting depth, arbitrary key count | Accept the risk (Go stdlib handles it) or limit input size |
| Slice/map built from config then held forever | Permanent memory if config is reloaded | Ensure old allocations are released on config reload |

**What to check:** trace every `make()` call in changed code. Is the size argument derived from trusted data (constants, YANG schema limits) or untrusted data (config file, JSON input, network)? If untrusted, is it bounded?

## Plugin Traversal Check

When the config structure changes (new container, new nesting level):

1. `grep -rn '"peer"]' internal/component/bgp/plugins/` -- find all peer config traversal
2. For each hit: does it also handle the new path?
3. For each plugin with multi-level handling: does per-item config correctly override parent defaults?
4. Check for the "both-set" test for each plugin

## Config-Surface & Command-Tree Checks

Apply whenever the diff adds or
nests a config container, adds a plugin `show`/RPC command, registers a new wire
method, or adds a `.ci` that loads a plugin (where these came from:
`ai/rationale/ze-review.md`, "Where the config-surface checks came from").

| Check | What to verify | Failure it prevents |
|-------|----------------|---------------------|
| **New wire method in the golden** | Every new `RegisterRPCs` WireMethod / `ze:command` is present (sorted) in `internal/component/plugin/all/testdata/wire-methods.snapshot`; a new plugin in `plugins.snapshot`; a new YANG provider in `yang-providers.snapshot`. | `TestRegisteredWireMethods` fails `unexpected wire-methods: ...`. The golden is hand-maintained -- `./le repo update` does NOT update it (learned 1046). |
| **Merged-node description parity** | When more than one module contributes the same container node (container-merge on a shared `show` parent, or `augment` into a shared config parent), the node's `ze:help` summary and its `description` explanation are each byte-identical across every contributing module. | `YANG command help text mismatch node=X field=help` warns on every startup for the summary, and `field=description` warns for the same disagreement over the explanation. Fix: make the shared parent a pure namespace with one agreed summary; put per-command text on the leaf command node. |
| **Nested ConfigRoot fully unwrapped** | A `ConfigRoot`/`WantsConfig` containing `/` (e.g. `traffic/usage`) is delivered as `{"traffic":{"usage":{...}}}`. The section reader unwraps EVERY segment -- never `root[configRoot]`, which looks up a literal `"traffic/usage"` key and silently yields an empty config. Doctors/completers use a path-aware lookup (`Tree.GetContainerPath`), never `GetContainer("<a/b>")`. | Config parses to empty with no error (plugin inert); a doctor/completer silently sees no container. |
| **needs-linux for dependency-pulling `.ci`** | A `test/plugin/*.ci` (or `reload`/`parse`) that configures a plugin whose `Registration.Dependencies` include `interface`/`firewall`/`vpp` (directly or transitively) sets `option=needs-linux`, or supplies a working backend. | The daemon starts the dependency plugin, which has no OS-default backend on darwin (`no backend configured and no OS default available`), so the test fails on macOS before the behavior under test runs. |

## Review Integrity

**Verify claims against source code, not docs.** Before stating what the code
does or comparing systems, read the implementation. Treat any existing
documentation as potentially stale. When multiple subsystems need verification,
spawn parallel agents to read each one.

**Fresh eyes on the FIRST pass.** Round 1 examines the full diff. A fresh lens
each round beats re-running one lens: logic and security on one pass,
performance and completeness on the next.

Follow `ai/rules/planning.md`, "Work Phases and the Review Loop", for scope,
exceptions and round limits (why: `ai/rationale/ze-review.md`,
"Why later rounds shrink" and `ai/rationale/ze-review.md`,
"Why the always-in-scope list is not restated").

## Follow findings across rounds

1. Give each finding a stable ID in the existing `#` column or numbered report.
   Use a distinct prefix per review, such as `code-2`, `spec-1`, `deep-3` or
   `phase-2-1`. Keep the same ID if a finding moves, changes severity or recurs.
   Append new numbers. When merging duplicates, retain the other IDs as aliases.
2. Before the next pass, the main thread gives the independent reviewer the
   prior report, each proposed fix or rebuttal, and the changes since that pass.
   Use the existing phase handoff or Review Gate for a spec, and the prior
   conversation for a standalone review. If the prior report is missing, say
   what is unverified. Do not infer a clean result from its absence.
3. Recheck every outstanding ID against the current producer, its affected
   callers and the relevant test or output. Report `resolved` with the proof
   that the failure is fixed or impossible, or `open` with the remaining failure
   or missing evidence. Reopen a recurrence under its old ID. A fix author's
   assertion or a finding omitted from the next report cannot resolve it.
4. List new findings separately. A clean verdict needs every earlier BLOCKER
   and ISSUE accounted for and none open, as well as a clean current pass.
   Record NOTEs without starting a round for them. Reviewers report only;
   the agent responsible for the spec records the results.

## Rules

- Do NOT fix anything. Report findings only.
- Do NOT check spec completeness -- that is `/ze-review-spec`.
- **Regression test required per fix:** When fixing an issue found by this review, add a test that would have caught the problem during development (why: `ai/rationale/ze-review.md`, "A regression test per fix"). If a regression test is genuinely impossible (e.g., the finding is a naming convention violation), note why in the fix. Otherwise, no test = not fixed.

## Done when

Report the status and evidence for prior IDs and the severity of each new
finding. Leave all files unchanged.
