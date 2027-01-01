# Development Tooling (`le`)

Parent: [Architecture Documentation](README.md)

`le` is Ze's development launcher (`internal/le/`, wired under the `ze_le`
build tag in `cmd/ze/ze_le_register.go`). It carries the functional and interop
test harnesses, chaos orchestrator, UPDATE throughput benchmarks, MRT/RIB
analysis, documentation gates, spec workflow, commit script generator, and
Claude/agent hook runtime.

## Where it sits

- **`le` is a personality of `cmd/ze`.** Both use the command registry and
  renderers in `internal/component/command`. There is no second command engine
  ([core-design.md](core-design.md), "Command engine and composition roots").
- **The rule is directional.** A shipped `ze` never links an `internal/le`
  package or `internal/test/fixture/...`. `TestNormalZeLinksNoInternalLe`
  (`cmd/ze/ze_le_personality_test.go`) enforces this across every shipped
  flavor. Only the `ze_le` build tag links `le` into `ze`, and no shipped
  build sets it.
  <!-- source: cmd/ze/ze_le_personality_test.go -- TestNormalZeLinksNoInternalLe -->
- **`le` may link the product root `internal/component/plugin/all`**, because
  command inventory and grammar checks answer what `ze` registers. It serves
  only `le <tool>` paths, so product roots such as `interface` remain unknown
  to `le` (`leroot.Owns`, `internal/le/le/root/leroot.go`).
  <!-- source: internal/le/le/root/leroot.go -- Register, RegisterActions, Owns -->
- **Areas register.** Each tool is one package under `internal/le/` that calls
  `leroot.Register` and `leroot.RegisterActions` from `init()`, plus one blank
  import in `internal/le/register.go`.
- **The hooks are `le`.** Every hook in `.claude/settings.json` runs
  `$CLAUDE_PROJECT_DIR/le ai hooks <name>`. The runtime lives in
  `internal/le/hookruntime` (`.claude/hooks/README.md` names each family's
  owner).

## Boundaries and invariants

- **Package path equals command path.** Every registered `le` command lives at
  the directory its name predicts: `le spec journal` is
  `internal/le/spec/journal` (spaces become directory levels, hyphens join one
  name; see [command-namespacing.md](cli/command-namespacing.md)).
  `TestEveryCommandIsFoundAtThePathItsNamePredicts` (`internal/le/group_test.go`)
  refuses any exception.
  <!-- source: internal/le/group_test.go -- TestEveryCommandIsFoundAtThePathItsNamePredicts -->
- **Actions stay callable as Go and answer through the shared renderer**,
  never a private JSON mode ([core-design.md](core-design.md), "Command engine
  and composition roots").
- **Before-dispatch hooks never print, never wait, and return nothing.**
  `leroot.RegisterBeforeDispatch` (`internal/le/le/root/beforedispatch.go`)
  runs before every dispatch and must stay silent and non-blocking.
  <!-- source: internal/le/le/root/beforedispatch.go -- RegisterBeforeDispatch, RunBeforeDispatch -->
- **Never import `internal/le` from product code**, not even for a helper. A
  helper shared by both sides lives outside `internal/le`.
- **Run one package test through the short action.** A bare `go test` omits
  the feature tags, so plugins do not register and unrelated tests fail. Run
  one package through `./le test unit pkg path <dir>/ [run <regex>] [vet] [fast]`,
  which supplies the toolchain's feature tags, race detector, and job
  admission (`docs/contributing/running-commands.md`, "Testing one package
  while you develop it"). For flags the short action does not express (`-v`,
  `-count`, or a tag outside the default feature set), use
  `./le job run label unit-pkg quiet command go test -race -tags "$tags" ...`
  with the feature tags written out.

### Memory limits for admitted commands

The [job runner](../contributing/running-commands.md#what-happens-when-a-job-runs-out-of-memory)
owns the process group it samples. The same owner stops the group before
reaping its leader, while the kernel still reserves its identity. A process
listing provides measurements only. A waiter never signals a holder.
On macOS the footprint includes compressed memory. The kernel hides the
footprint of a helper that runs as another user, such as `ps`, so the sum
leaves it out. An unreadable process of our own still stops the job.
On Linux the runner sums the resident sizes in `/proc/<pid>/stat`. It reads them
itself and starts no `ps`: on a busy host a helper can miss its time limit, and
the failed reading would stop a job that uses little memory.

The mutation area registers a Docker runner with job admission. This keeps
the dependency on the shared Docker client out of the admission package.
The host checks available memory. Inside the container, the kernel caps
the entire job and a supervisor samples test workers, including orphans.
<!-- source: internal/le/job/watch.go -- RegisterMutationRunner, streamMutation -->
<!-- source: internal/le/job/memory.go -- checkHostReserve, checkGroup -->
<!-- source: internal/le/job/memory_ps.go -- sampleMemory, readGroupMemory, parseStat -->
<!-- source: internal/le/job/nonterminal.go -- streamOwned -->

## Outside dependencies

| Outside party | Contract | What breaks |
|---------------|----------|-------------|
| Every concurrent agent session | Hooks run on each Bash, Write, and Edit call; `./le` runs the newest staged build in `bin/builds/` built from a `git archive` export of HEAD | A panicking hook or an in-place binary overwrite breaks every concurrent session (`plan/learned/HOOK-FRICTION.md`, [running-commands.md](../contributing/running-commands.md)) |
| Every session through the shared index | `./le commit create` stages only the explicitly named files or hunks | A loose `git add` carries another session's work (`ai/rules/git-safety.md`) |
| Sessions sharing one host | `./le job run` admission, `./le scratch`, and the shared Docker daemon | Oversubscription, lost scratch, or deleted containers ([running-commands.md](../contributing/running-commands.md), `ai/META-DECISIONS.md`) |
| macOS and Linux hosts, and QEMU guests mounting the checkout | Platform-keyed builds in `bin/builds/<time>-<sha>-<GOOS>-<GOARCH>/le`; the shipped tree type-checks on `darwin` | Host-dependent gate verdicts (`plan/journal/gate-verdict-depends-on-the-machine.md`) |
| CI (`.github/workflows/`) | `./le test qemu`, `./le test integration`, `./le build host-driver`, `./le setup docker kernel` | A renamed action breaks workflows that do not run locally |
| Go version bumps | `le` activates the patched GOROOT before dispatch, and a refusal leaves hooks and the commit flow working | All sessions lose hooks if dispatch stops ([patching-the-standard-library.md](../contributing/patching-the-standard-library.md)) |

## Known traps

- **Hook verb pattern matching (whole-word vs prefix).** `gitVerbRun`
  (`internal/le/hookruntime/bash.go`) once refused `git merge-base` as
  `git merge` (`plan/journal/hook-existing-patterns-false-positive.md`). A
  pattern ending in a verb matches a whole word; a pattern with an explicit
  argument (`git checkout --`) stays a prefix on purpose.
  <!-- source: internal/le/hookruntime/bash.go -- gitVerbRun -->
- **A guard must not block its own author's repair.** The test-weakening check
  once refused edits to an untracked new test file
  (`plan/journal/guard-blocks-its-own-authors-repair.md`).
- **Shared-tree concurrent edits.** Never run tree-wide reformatters such as
  `gofmt -w .` or overwrite another session's files
  (`plan/journal/concurrent-session-corruption.md`, `ai/META-DECISIONS.md`).
- **Relative scratch paths and stray `.go` files in `tmp/`.** Relative output
  paths resolve against the package directory and pollute the source tree
  (`plan/journal/test-artifacts-land-in-the-repository-root.md`), and stray
  `.go` files under `tmp/` break package walks
  (`plan/journal/stray-go-files-in-tmp.md`).
- **Fixed-port collisions across parallel runs.** The QEMU SSH port probe
  missed IPv4 holders on macOS
  (`plan/journal/parallel-copies-collide-on-a-deterministic-port.md`).
- **Commit script session identity.** A commit script must carry its recorded
  session identity rather than re-reading an altered runtime environment
  (`plan/journal/delegation-hands-the-callee-a-different-argv.md`).
- **Full-disk false red.** A wave of unrelated build failures is a full cache
  disk before it is a code defect (`plan/journal/full-disk-false-red.md`,
  [running-commands.md](../contributing/running-commands.md), "When the disk is
  full").

## Key gates

| Command | Judges |
|---------|--------|
| `./le ai hooks unit` | Every hook golden row and behavioral fixture, in process |
| `./le test unit pkg path ./internal/le/<area>/` | The changed package under feature tags with `-race`, admitted and logged |
| `./le test functional runner` | Functional runner primitives (`test/runner/*.ci`) |
| `./le cli grammar` | `le` namespaces obey the command grammar |
| `./le repo bootstraps`, `./le repo compiles` | `le` builds from git HEAD; the tree compiles in every shipped flavor |
| `./le go vet-platforms darwin` | The shipped tree still compiles on macOS |
| `./le test weakened selftest` | Weakening detector refuses unapproved weakening and accepts approved records |
| `./le test smoke check`, `./le test smoke selftest` | Every shipped plugin carries a valid `testdata/smoke.ci` fixture |
| `./le doc check all` | Documentation links, source anchors, hierarchy, and consistency |
| `./le build memory-library check` | The committed library of a program started from memory comes from its C source, byte for byte, and passes its C tests, which run on Linux ([vpp-direct-start.md](vpp-direct-start.md), "The library"). `update` compiles it. Both need the pinned zig ([developer-setup.md](../guide/developer-setup.md), "zig") |
| `./le yang duplicates check` | No declaration of the shipped YANG modules is written twice (below) |
| `./le arch metric-form check` | Every metric of Ze's own has the one form: no code registers a whole name that `docs/plugin-development/metric-names.tsv` does not hold, and no row of it stays when its metric is gone. `report` counts what each child spec still has to convert |
| `./le config ports check` | Every `ze:listener` service resolves a default address and port it can bind (below) |
| `./le push check` | Before a push: every verify stage of the `structure` class over the change set the push publishes plus the uncommitted work, lint of the reached packages included ([committing.md](../contributing/committing.md), "Checking before a push") |

## The duplicate YANG declaration check

`./le yang duplicates check` compares the parsed statements of every shipped
YANG module and refuses a declaration written twice, in two modules or in one.
It runs in the full and fast verify populations, so in CI, and in
`./le push check`. It never refuses a commit.

| Statement | It is a copy when |
|-----------|-------------------|
| `leaf`, `leaf-list`, `container`, `list` | the whole statement agrees, its name, `description` and `ze:help` included |
| `typedef`, `grouping` | its name and body agree whatever its own description says, or everything but its name agrees |
| an inline `enumeration` | its enums agree in name, order, value and help |

A typedef that adds nothing but prose to another typedef is reported too, as an
alias. One that adds a default, units, a constraint or an extension is not.

Two spellings of one statement are equal: line breaks in prose, quoting, string
concatenation, import prefixes, and the order of statements whose order means
nothing do not count. The order of data nodes, enums, bits and union members
does. Only the outermost copy is reported. When one copy is already the whole
body of a grouping or a typedef, the fix names that definition.

The check reads the packages the daemon builds from (`DaemonSchemaPackages`).
That leaves out the test plugins, every `testdata` directory and the ExaBGP
migration schema, which models another program's syntax.

Copies that must stay go in the `allowlist` table of
`internal/le/yang/duplicates/allowlist.go`. An entry names every declaration of
the finding as the report prints it, and gives the reason. An entry that has no
reason, repeats another or no longer matches a finding exactly is itself a
finding, so a third copy is never excused by an entry written for two.
Exit 1 means a finding, and exit 2 means the modules could not be read.
<!-- source: internal/le/yang/duplicates/duplicates.go -- Check, declaration.keys, survey.duplicates, survey.aliases -->
<!-- source: internal/le/yang/duplicates/statement.go -- readModules, module.render -->
<!-- source: internal/le/yang/duplicates/allowlist.go -- allowlist, excuse -->

## The public pages a change reaches

`./le doc pages list` answers the public pages with a declared tie to one
change: `spec <stem>` for the commits attributed to a spec, `commit <revision>`
for one commit, or `path <directory>` for every file under a directory.
`internal/le/doc/reach` (package `docreach`) derives the pages. It reads no
disk and runs no git, so a commit gate can hand it the tree a commit produces.

| Group | Pages in it |
|-------|-------------|
| Owed | the `Page` and `Docs` of each feature whose `Components` hold a changed file, and each page `IsWebsitePage` accepts whose source link names one. Only pages the website publishes. When the caller names a feature, the declared pages are those of that feature alone |
| To read | every other tied page of `docs/`, `features/` and `website/`, the declaration of each feature found included. Pages whose link names a changed symbol come first |
| Wiki | the wiki pages that say they follow a `docs/` or `features/` page the change edited |

- A page is in one group, with all its ties. The text names three source links
  a page and counts the rest. `| json` holds them all.
- A `#section` in a `Page` row is removed before the published test, which
  compares whole paths.
- A link to a directory ties the files directly in it, and never makes a page
  owed.
- A comparison page counts as changed when the data file its row of
  `docsmanifest.go` names changed.
- The pages, links and declarations are read as they stand now, whatever the
  age of the change. What the website publishes is read from `HEAD`.
- An answer that would be short by accident is refused or says so. A spec with
  no attributed commit is refused with exit 2, and so is a source that cannot
  be read. Where `../wiki` is absent, the list says that the wiki was not read.
- The list holds declared ties only, and says so. A page about the subject that
  nothing ties to the change is still found by hand.

The closure of a spec asks the same function about the tree its script
produces (`newsReach`, `internal/le/commit/newsowed.go`), so the pages an author
reads and the pages the gate asks about agree. The gate differs in three ways:

- It passes the named feature's declaration alone, or none for `feature: none`,
  because an empty `Input.Named` makes the pages of every holder owed.
- It reads what the website publishes only when `Derive` asks about a page. A
  tree with no manifest is then an error, never a website that publishes nothing.
- It refuses on the owed pages alone. The rest is counted on the closure's
  `pages=` lines.

`internal/le/site/wiki` (package `sitewiki`) answers which wiki pages are behind.
A wiki page follows the pages its "Adapted from" lines name (`Following`). It is
behind when one of them changed after both the wiki page's own last commit and
the commit the wiki's `.source-commit` names (`Behind`). A page the closure's
script changes has no commit yet and counts as changed now. `Report` writes the
`wiki=` line. It never fails, and says `unknown:` where the wiki, or the commit
it was synced from, cannot be read.
What each line and refusal says is in
[committing.md](../contributing/committing.md), "What the command refuses".
<!-- source: internal/le/commit/newsowed.go -- newsReach, newsReach.owed -->
<!-- source: internal/le/commit/newsreport.go -- newsClosureReports -->
<!-- source: internal/le/site/wiki/behind.go -- Behind, Report -->
<!-- source: internal/le/site/wiki/follows.go -- Following -->
<!-- source: internal/le/doc/pages/pages.go -- pagesReached, unreadInput -->
<!-- source: internal/le/doc/pages/change.go -- changeOf, changeOfSpec -->
<!-- source: internal/le/doc/reach/reach.go -- Derive, Input, Answer -->
<!-- source: internal/le/doc/reach/comparison.go -- ComparisonData -->

## What a change does to commands and settings

`internal/le/doc/surface` answers which YANG modules and which Go packages
declare something an operator sees differently between two git trees. `Compare`
takes the checkout and two revisions, and each answer names the module or the
package with what differs: where, before and after. It registers no command. The
news gate of `./le commit create` calls it, and asks `Concerns` first whether any
path of the commit can matter (`docs/contributing/committing.md`, "What the
command refuses"). It reads both sides from git and never from the disk, so
another session's uncommitted file is not seen, and a module an earlier commit
removed is.
<!-- source: internal/le/doc/surface/surface.go -- Compare, Concerns, Change, Difference, newTrees, trees.read -->
<!-- source: internal/le/commit/newssurface.go -- newsSurface -->

### Settings: the YANG half

Only the shipped modules that differ between the two trees are parsed.
`yangglue.IsDaemonModule` judges what ships by the path alone, with the rule
`DaemonSchemaPackages` applies to the disk. The parsed statements are compared
in the canonical form of the duplicate declaration check above, so two
spellings of one statement are equal.

| Difference | Reads as |
|------------|----------|
| `description`, `ze:help`, `reference`, `contact`, `organization`, `revision` or `prefix`, at any depth | no change |
| the same module in another shipped directory | no change |
| the order of data nodes, enums, bits or union members | a change |
| a module only one side ships | a change |
| a file that does not parse, or declares no module, on either side | a change |
| a definition moved to another module, or one no operator reaches | a change to each module it touches |

A submodule is reported under the module it belongs to.
<!-- source: internal/le/doc/surface/modules.go -- compareModules, isProseOrSpelling, statementDifferences -->
<!-- source: internal/le/yang/duplicates/canonical.go -- Parse, Statement -->
<!-- source: internal/le/yang/glue/sources.go -- IsDaemonModule, daemonSchemaDirectory -->

### Commands: the Go half

The question is whether a declaration changed and in which package, never which
command it declares. No type is checked and no package is loaded. The files
read are Go files under `cmd/`, `internal/` and `pkg/`, without `_test.go`,
`testdata`, `internal/test/` and `internal/le/`.

| Form | How it is recognized | What is compared |
|------|----------------------|------------------|
| A plugin's command or pipe | a `CommandDecl` or `PipeDecl` literal, or a table of them | the whole top-level function or variable that holds it |
| A command, root, pipe, alias or other declaration compiled into Ze | a call of an exported `Register*` or `MustRegister*` function of `internal/component/command` or its `registry`, under any import alias. The functions are read from the compared tree, and a package of the two that holds none is an error | the same |
| A flag | a call with the name and the argument count of a `flag.FlagSet` method that defines one | that call, with the values of the local names it reads and the table a loop variable ranges over |

- **Help text is left out**: the fields `Description`, `ShortHelp`, `Help` and
  `Summary` in any letter case, and the usage argument of a flag. So are
  comments and layout. A failure's message, reason and fix are compared,
  because the command answers them.
- **Two sides of a package are equal when they hold the same declarations, each
  as often**, wherever in the package each stands. A function moved to another
  file is no change. A second command that gains a flag the first already has
  is one.
- **A changed constant or variable changes what names it.** Each package-level
  name whose declared value differs is followed through other constants and
  variables to the declarations of the later tree, in its package and in those
  that import it. Only then is a file read that the change does not carry, and
  a text search finds it first.
- **No other function is entered**, a function literal held by a variable
  included. What a function returns, a registration made through a helper, and
  what a command does behind an unchanged declaration are not seen.
- **`pluginserver.RegisterRPCs` is not one of the functions read**, because it
  is outside the two command packages. So a changed `RequireExplicitAuthz`,
  `NotReadOnly` or `RequiresSelector` on one of its entries is not seen, though
  it changes who may run the command or whether it needs a selector. The
  reviewer looks for it (`ai/skills/ze-review.md`).
- **A file that does not parse is reported** as a changed declaration.

A literal's key is read as a name, because a field cannot be told from a
constant without types. A field spelled like a changed constant of its package
is therefore reported.
<!-- source: internal/le/doc/surface/packages.go -- comparePackages, isProductGo, withoutCommon, pairDeclarations -->
<!-- source: internal/le/doc/surface/packages_registering.go -- readRegisteringFunctions, registeringFunctions.calledIn -->
<!-- source: internal/le/doc/surface/packages_source.go -- parseGoSource, proseFields, flagMethods, sourceReader.readFlag -->
<!-- source: internal/le/doc/surface/packages_follow.go -- packageComparison.changedValues, packageComparison.follow -->

## The listener default check

`./le config ports check` reads the compiled schema and judges the `ip` and
`port` defaults of every `ze:listener` service, which its module states with
`refine`. It holds no list of services and no table of ports. It runs in the
full and fast verify populations.

| Reason | It means |
|--------|----------|
| `no-refine-default` | the schema gives the leaf no default, and no exemption says why |
| `invalid-endpoint` | the default is not an IP address, or not a port from 1 to 65535 |
| `stale-exemption` | the exemption excuses no missing default |
| `exemption-without-reason` | the exemption gives no reason, so it excuses nothing |

A service that has no default on purpose has one entry per leaf in
`internal/le/config/ports/exemptions.go`, with its reason. An exemption never
excuses a default that is written and cannot be bound. Today the entries cover
the plugin hub, the DNS resolver's address, and WireGuard.
Exit 1 means a finding. Exit 2 means the schema could not be read or declares
no `ze:listener` service.
<!-- source: internal/le/config/ports/portdefaults.go -- Check, judge, answerCheck -->
<!-- source: internal/le/config/ports/exemptions.go -- shippedExemptions, refusedExemptions -->
<!-- source: internal/le/config/ports/report.go -- Drift, Result -->

## Codex CLI probe

On Linux, run `codex --version` and `codex features list`. Use an empty trusted
project and a fresh CODEX_HOME with a loopback Responses provider. In the
project's `.codex/hooks.json`, put a synchronous command under each event in <!-- doc-links: ignore (a file of the throwaway probe project, not of this repository) -->
`hooks`, with an inner `hooks` list. Record its stdin, working directory and
thread variable.

Compare the file effects, next model request and session rollout by call ID.
Grant trust only to the fixture handlers, and repeat without hook trust. These
are observations of the local CLI, independent of whether Ze has installed
handlers.

The first run read x with cat, updated x and added y together. It then denied a
shell call, a patch and a spawn, and then let a child run a command.
The second repeated the read with exit 9, printed 200 lines with a 30-token
budget, returned different hook decisions and continued one Stop. The third
changed the command directory, ran a patch through a shell heredoc and
polled a delayed command. The controls below identify the distinguishing
observations. The [hook reference](https://developers.openai.com/codex/hooks/)
describes other paths, including hosted tools outside local tool hooks.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Codex CLI 0.177.4 reports hooks stable and enabled here. The user hooks.json under CODEX_HOME had only an empty SessionStart list. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared version, feature list and user file before the probe. | 2026-12-14 |
| The CLI loaded project .codex/hooks.json with trusted hooks. Project trust alone left the handlers inactive. | docs/architecture/le-tooling.md Codex CLI probe | verified: The same command ran without a single event in the unreviewed control. | 2026-12-14 |
| Command hooks read a JSON object with hook_event_name, session_id, transcript_path, cwd and model. Tool events also had permission_mode, turn_id, tool_name, tool_input and tool_use_id. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared SessionStart and both tool events for the first read. | 2026-12-14 |
| Child tool calls kept the parent session_id and added agent_id and agent_type. The child transcript_path identified the child thread. | docs/architecture/le-tooling.md Codex CLI probe | verified: Matched the returned child ID to SubagentStart and its shell events. | 2026-12-14 |
| CODEX_THREAD_ID in the hook environment was absent or inherited unchanged across parent and child. The main tool shell instead received its thread ID. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared a clean environment, an inherited sentinel and shell output. | 2026-12-14 |
| exec_command appeared as Bash with tool_input.command. The requested workdir became stdin cwd while the hook process stayed in the project directory. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared pwd in .codex with both recorded directories. | 2026-12-14 |
| The advertised local tools had no separate text Read, Write or Edit. A cat read produced Bash events and raw text in PostToolUse tool_response without exit status. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared the provider tool inventory and the same text after exits 0 and 9. | 2026-12-14 |
| The shell output budget was absent from tool_input. A token limit cut the returned text and inserted a truncation warning. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared seq output under max_output_tokens 30 with the requested 200 lines. | 2026-12-14 |
| The direct CLI rollout stored CommandExecution status and a later function_call_output string with process metadata and the output body. | docs/architecture/le-tooling.md Codex CLI probe | verified: Matched call_1 in the rollout and the next model request. | 2026-12-14 |
| Polling with write_stdin delivered the original Bash post event without another preflight. | docs/architecture/le-tooling.md Codex CLI probe | verified: Matched the delayed command ID across the poll. | 2026-12-14 |
| A two-file apply_patch sent one PreToolUse and one PostToolUse with the full patch in tool_input.command and tool_target_is_remote false. Its text response included exit code and affected paths. | docs/architecture/le-tooling.md Codex CLI probe | verified: Observed M x and A y and checked both files. | 2026-12-14 |
| A shell patch heredoc produced a Bash preflight followed by apply_patch events with a distinct tool_use_id, parent_tool_use_id and workspace_cwd. | docs/architecture/le-tooling.md Codex CLI probe | verified: Matched the nested patch to the shell call adding z. | 2026-12-14 |
| spawn_agent carried tool_input.message. Its post response was a JSON string containing agent_id and nickname. | docs/architecture/le-tooling.md Codex CLI probe | verified: Decoded the successful response and matched the ID to SubagentStart. | 2026-12-14 |
| PreToolUse exit 2 with stderr blocked Bash. Exit 0 with hookSpecificOutput.hookEventName PreToolUse, permissionDecision deny and permissionDecisionReason blocked patch and spawn. | docs/architecture/le-tooling.md Codex CLI probe | verified: The next requests contained the reasons and denied calls had no posts or effects. | 2026-12-14 |
| PreToolUse exit 1 reported a hook failure and allowed execution. | docs/architecture/le-tooling.md Codex CLI probe | verified: The echo command still produced a post event. | 2026-12-14 |
| PostToolUse exit 0 with hookSpecificOutput.additionalContext added developer context. systemMessage alone was not the text delivered to the model. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared the two distinct strings in the next request. | 2026-12-14 |
| PostToolUse exit 2 with stderr or exit 0 with decision block and reason replaced the result. The patch remained applied. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared shell and patch feedback with x and y on disk. | 2026-12-14 |
| SessionStart carried source startup and UserPromptSubmit carried prompt. SessionEnd reported reason other. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared the initial and terminal records of codex exec. | 2026-12-14 |
| Stop carried last_assistant_message and stop_hook_active. Exit 0 with decision block and reason continued the turn and the next Stop set the flag true. | docs/architecture/le-tooling.md Codex CLI probe | verified: Matched the continuation prompt and the two Stop records. | 2026-12-14 |
| SubagentStart carried agent_id and agent_type. SubagentStop also supplied agent_transcript_path, stop_hook_active and last_assistant_message. | docs/architecture/le-tooling.md Codex CLI probe | verified: Matched the child lifecycle records to the successful spawn. | 2026-12-14 |
| The local code-mode rollout used custom_tool_call_output with input_text blocks. The enclosing call ID differed from the nested CommandExecution ID. | docs/architecture/le-tooling.md Codex CLI probe | verified: Compared this session's completed command, enclosing call and response blocks with the direct CLI string control. | 2026-12-14 |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Publish development documentation under `release/master/` and reserve `release/YY.WW.XX/` for each release. Project pages showcase the latest features. | Freezing the project pages or replacing a release's pages during a development documentation build. | plan/records/ruling-website-documentation-versions.md | 2026-12-21 |
| Use the feature catalogue for discovery, a primary operator guide for instructions and the feature inventory for evidence. Derive links from the same cards. | Maintaining parallel setup instructions in the feature explanation and the guide. | plan/records/ruling-website-feature-guides.md | 2026-12-21 |
| Validate rendered examples using the checkout's daemon and the CLI parser for laptop profiles. Use the existing pre-publication site check and compare guide and feature labels with their sources. | Treating an example as valid because it rendered or validating only the author's original Markdown. | plan/records/ruling-website-config-validation.md | 2026-12-21 |
| For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with zero duplicated policy. | A second set of checks, a separate patch preview process, or credit for a read based on the command alone. | plan/records/ruling-codex-live-hooks.md | 2026-12-14 |
| `le` and `ze` are separate programs, and `le` contains no tool that loads Ze. A check asks a `ze` built from the same commit and reads the list it prints. A test that runs Ze's code directly lives in a Ze test build that `le` starts. | Linking the product composition root into any build of `le`, reading Ze's compiled registry in process, or keeping a second `le` build for the tools that need Ze. | plan/records/ruling-le-and-ze-are-separate-programs.md | 2026-12-26 |
| `le` hands the building of an appliance image to `ze-host`. Of Ze's component code, `le` keeps only the shared toolbox: the code that reads commands and prints their answers, and the YANG compiler, which runs before Ze can be built. | Linking the image builder, the certificate store, the plugin server or the config editor into `le`, or keeping a second image builder beside `ze-host`. | plan/records/ruling-le-and-ze-are-separate-programs.md | 2026-12-26 |
| When a child spec closes, a page corrected in a commit of its own umbrella counts as corrected. When a spec departs from a published standard, the correction is owed in Ze's summary of that standard. An independent judge still approves every departure, and a page that nobody corrected still blocks the closure. | Refusing a correction because its commit names the umbrella, taking the commits of a sibling or an unrelated spec as the correction, or asking anyone to edit the text of a published standard. | plan/records/ruling-closure-counts-umbrella-corrections.md | 2026-12-31 |
