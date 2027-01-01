# Ze Core Design

**Status:** Canonical Architecture Reference
**Date:** 2026-01-11

This document captures the fundamental design principles for Ze.
All new code MUST follow these patterns.

---

## Executive Summary

| Concept | Description |
|---------|-------------|
| **Transport Unit** | `WireUpdate` - BGP UPDATE message as bytes |
| **Storage Unit** | NLRI → Attribute references (not WireUpdate) |
| **Deduplication** | Per-attribute-type pools + per-family NLRI pools |
| **API Model** | Pipe communication with text OR raw wire bytes |
| **Route Building** | Unified parser with family-specific NLRI builders |


### Command engine and composition roots

`ze` and `le` are personalities of the single `cmd/ze` codebase. Both use the
local-data registry and pipe renderers in `internal/component/command`; there is
no second command engine for repository tooling. The root `./ze` launcher
selects the cached `bin/ze` personality. The root `./le` dispatcher, and its
installed copy `bin/le`, run the newest le build in `bin/builds/`, each built
from HEAD and smoke-tested before it is published
(`docs/contributing/running-commands.md`, "Launcher builds do not overwrite
running binaries").

Composition, not dispatch, separates the programs. Product registrations enter
through the normal `cmd/ze` build. Development tools register below one `le`
root through `internal/le/register.go`. A normal `ze` build imports no
`internal/le` package. The non-default `ze_le` companion file
`cmd/ze/ze_le_register.go` blank-imports that composition root and exposes the
same command inventory as `ze le`; no shipped build enables the tag.

**The rule is directional.** `ze` never links an `internal/le` package, and
`TestNormalZeLinksNoInternalLe` (`cmd/ze/ze_le_personality_test.go`) measures
that with `go list -deps` over every shipped build flavor, `ze_setup` included;
the flavors are derived from the `//go:build` lines of
`cmd/ze/build_tag_*_test.go`, so a new flavor is measured the day it exists.
The same test refuses the functional-test fixtures,
`internal/test/fixture` and every package below it, in a shipped flavor: they
disable TLS verification and accept any SSH host key, and their only non-test
importers sit under `internal/le`, so they are named on their own rather than
kept out only by that.
`le` MAY link the product
composition root `internal/component/plugin/all` when a command inventory,
CLI-grammar check or YANG-leaf check reads the compiled registry. Loading it runs
the product's `init()` functions, which register roots such as `env`, `interface`
and `schema`
in the same process. What `le` MUST NOT do is serve one of those as its own, and
the path is what keeps them apart rather than a second ownership table: every
`le` tool registers at the canonical `le <tool>` local-data path,
`internal/le/le/root/dispatch.go` resolves only that path, and `leroot.Owns` asks
the registry for it. So `le interface` is an unknown command, not `ze`'s
interface editor.
Every personality enters through `main` in `cmd/ze/main.go`, which seals the
plugin registry (`registry.Seal`) before it dispatches, so a registration made
after the `init()` functions ran is refused. Before command dispatch,
`dispatchMain` checks the always-on early-role leaf (`internal/core/earlyrole`,
see [system-architecture.md](system-architecture.md), "A role taken before command dispatch").

Commands that outlive a single request-response register beside the normal
dispatcher in `internal/component/plugin/dispatch`: streaming commands
(`RegisterStreamingHandler`, `RegisterPluginStreamingHandler`) deliver live
events with an explicit one-shot declaration (`OneShotSample` or
`OneShotStreamingOnly`), and interactive commands (`RegisterInteractiveHandler`,
`RegisterPluginInteractiveHandler`, `RegisterPluginInteractiveProxy`, and
dynamic Stage 1 `RegisterDynamicPluginInteractive`) hold a bidirectional
session with input, resize, signals, and ordered output while deriving a
bounded one-shot run (`InteractiveOneShotBounded`) on non-terminal surfaces
([commands.md](api/commands.md), "A command that holds a session").
<!-- source: cmd/ze/ze_le_personality_test.go -- TestNormalZeLinksNoInternalLe -->
<!-- source: cmd/ze/main.go -- main -->
<!-- source: internal/le/le/root/leroot.go -- Owns, CommandPath -->
<!-- source: internal/component/plugin/dispatch/handler.go -- RegisterStreamingHandler, RegisterPluginStreamingHandler -->
<!-- source: internal/component/plugin/dispatch/interactive.go -- RegisterInteractiveHandler, RegisterPluginInteractiveHandler, InteractiveOneShotBounded -->
<!-- source: internal/component/plugin/dispatch/interactive_plugin.go -- RegisterPluginInteractiveProxy, SessionManager.RegisterDynamicPluginInteractive -->

Committed plugin metadata uses a different population from the running registry.
`repoinventory.ReadCommitted` resolves HEAD once, retains its Git source blobs,
and selects the transitive imports of the all-feature Linux le entry before
resolving reachable registration declarations. It neither compiles an inventory
binary nor substitutes the host registry when source resolution fails.
<!-- source: internal/le/repo/inventory/source.go -- ReadCommitted -->
<!-- source: internal/le/repo/inventory/registrations.go -- Snapshot.DeclaredPlugins, Snapshot.declaredRegistrations -->

**le compiles Ze against a patched standard library, and its own process
environment carries it.** Ze's EAP-TLS authenticator compiles only against a
patched `crypto/tls`, so the le root handler supplies startup to the registered
dispatcher. An action may declare read-only `PrepareArgs`: the area's own
keyword parser builds its typed request once, admits it, and retains an executable
`Prepared` answer. Only successful preparation runs startup; a refusal returns
its existing diagnostic and exit code without cache, toolchain or hook writes.
The direct area answer uses the same preparation, and lower callable writers
keep their independent admission guards. Help completes before executable
preparation, including direct area calls; an empty `Prepared` is never a
successful help result. Ordinary actions keep initialization
before their handler, and the dispatcher carries deferred startup through the
menu and default-action resolution without naming any feature.
Startup calls `ensureCacheLink`, then `gen.Activate`
(`internal/le/go/stdpatch/gen`), then the existing before-dispatch hooks before
executing the retained answer. The first step makes the checkout's `cache/` the
link to the per-user cache (`scratch.EnsureCache`), because `gen.CacheDir` creates
`cache/stdpatch` and would otherwise turn a missing `cache/` into a real
directory holding a second Go build cache. Neither step is a before-dispatch
hook: that contract forbids printing and slow work, and the link step prints
one stderr line when it renames a real `cache/` aside, while the first
`Activate` per toolchain builds the tree. What the link step does in each case
is in `docs/contributing/running-commands.md`, "When the disk is full".
`gen.Activate` builds the patched GOROOT from the toolchain `go.mod` pins, then
sets `GOROOT` to it, `GOTOOLCHAIN` to `local` and its `bin` first on `PATH`, in
le's own process, once. Every child le starts from `os.Environ()` inherits the
tree, including the many actions that never reach `internal/le/go/toolchain`.
`gotoolchain.New` calls the same `Activate`, returns its refusal as its own
error, and declares none of the three values again. A refusal never stops the
dispatch, so the hooks, `./le spec` and the commit flow keep working on the day
a Go bump refuses; an action that compiles through `gotoolchain.New` reports
it. A shipped `ze` links none of this, which is why `ze appliance build`
refuses an environment that does not already select the tree. The technique,
the review stamps and every build route are in
`docs/contributing/patching-the-standard-library.md`.
<!-- source: internal/le/register.go -- run, ensureCacheLink, activatePatchedGOROOT -->
<!-- source: internal/le/go/stdpatch/gen/stdpatch.go -- Activate -->
<!-- source: internal/le/go/toolchain/gotoolchain.go -- New -->
<!-- source: internal/le/le/action/leaction.go -- Action, PreparedAnswer, Area.prepareAction, List.Preparer -->
<!-- source: internal/le/le/root/leroot.go -- runWithStartup -->
<!-- source: internal/le/le/root/dispatch.go -- DispatchWithStartup, dispatchLine -->

To add a repository tool, add one package under `internal/le/`, register its
area through `leroot.Register`, and add one blank import to
`internal/le/register.go`. Register the area's action table beside it, through
`leroot.RegisterActions`. Keep each action callable as Go. Go callers invoke
that function directly, and repository workflows invoke
`./le <area> <action>`. A package must return structured answers through the
shared renderer rather than add a private JSON mode.

A tool that reports on records other tools own takes registrations from them
rather than importing them. `le weekly` publishes the weekly update to Discord,
and its `report from <rev> to <rev>` verb answers the release range's tooling
events as one section per source each owner registers through
`weekly.RegisterEventSource`, ordered by section name, with a failed source
answered as a failed section rather than an empty one. Both endpoints are
exported, one after the other, into one run directory under the session's
scratch, which the report names and removes on every exit. A section may
also answer a block of lines a reader pastes as they stand, which the text
rendering prints after its facts with no indent. The commit package
registers the `approvals`, `fix-fragments` and `fragment-measure` sections;
the two fragment sections read the fragments the range adds through one
reader, so they never disagree about what it holds, and `fragment-measure`
answers the table `plan/records/weekly-fragment-measure.md` takes for the
range, one row per fragment. The rfc
package registers `rfc-extraction`, `rfc-interop` and `rfc-proven`, which
run each endpoint's own le, compiled from its export into the run directory
(`EventRange.WorkDir`) once for the three, so a past endpoint is judged by
the RFC producers it shipped and never by today's.
<!-- source: internal/le/weekly/events.go -- RegisterEventSource, reportRun.answer, exportEndpoints, EventReport.Text -->
<!-- source: internal/le/commit/register.go -- weekly.RegisterEventSource -->
<!-- source: internal/le/rfc/register.go -- weekly.RegisterEventSource -->
<!-- source: internal/le/commit/weekly_source.go -- answerWeeklyApprovals, answerWeeklyFragments, weeklyReadFragments -->
<!-- source: internal/le/commit/weekly_measure.go -- answerWeeklyFragmentMeasure -->

Pipe declarations resolve at the area plus its declared action verb, so an
action returning rows can override a document-shaped area's declaration.
Argument values stay as the original argv, outside that metadata path; a
value containing spaces or a pipe character is not reinterpreted as a command
or pipe. Each verb of an area's action table is a command path of the shared
engine (`command.RegisterCommandPath`, recorded from the table when
`leroot.ActionsOf` first reads it), so the engine, which refuses any word
typed after a command that the command does not declare, reads
`le <area> <verb>` as the command and finds no word after it. The action's
keyword words never join that line: the action table's parser judges them.
The line is read once by the partition every route runs
(`command.ReadLocalLine`): an operation the tool's path declares reaches its
handler in the declared list (`ValidatedArgs.PipeOperations`), never as argv
words, and the residual chain renders its answer.
<!-- source: internal/le/le/root/leroot.go -- Run, ActionsOf, recordActionPaths -->
<!-- source: internal/component/command/local_data.go -- ReadLocalLine -->
<!-- test: internal/le/le/root/dispatch_test.go TestDispatchUsesTheDeclaredActionShapeWithoutReparsingArguments -->
<!-- test: internal/le/le/root/verb_path_test.go TestActionVerbLinesReadWithTheirOwnWords -->
<!-- test: internal/le/verb_path_census_test.go TestEveryActionVerbLineReadsWithoutRefusal -->
<!-- test: internal/le/le/root/run_declared_test.go TestRunHandsDeclaredOperationsNotArgv -->

An area that needs a turn before every le command, native hooks included,
registers it through `leroot.RegisterBeforeDispatch` from the same `init()`,
and the le root handler runs every such hook ahead of the dispatch. The scratch
area's hourly store trim is one. The root handler therefore names no tool
package, and every area stays one blank import. A hook never prints, never
waits for slow work, and returns nothing, so the command's output and exit code
are the dispatch's alone.
<!-- source: internal/le/le/root/beforedispatch.go -- RegisterBeforeDispatch, RunBeforeDispatch -->
<!-- source: internal/le/register.go -- run -->

**A heavy line takes one job slot, and the dispatcher takes it.** Many
sessions share one machine, so every le line declared heavy holds one slot of
the job registry while its body runs. The dispatcher reads the line's slot
declaration from memory (`SlotOfLine`) and, for a central line, asks the
registered admitter for the slot before the body and releases it with the
body's exit code. The admitter is a seam (`leroot.RegisterAdmitter`) that the
job package fills from its own `init()`, because that package imports the
dispatcher and the dispatcher cannot name it. A line declares one of three
things where its action registers. Central is the default, so an action whose
author declared nothing is admitted. An action that admits itself
(`leaction.Action.AdmitsItself`, `leroot.RegisterAdmitted`) takes its own slot
to keep its own label, shared verdict or progress log. An action that takes no
slot (`leaction.Action.NoSlot`, `leroot.RegisterNoSlot`) must give a reason,
which its help page and the manifest print, and le refuses to start on an
empty reason or on a slot declaration made on light work. A carrier such as
`le exec` is judged by the program it carries, through a judge it registers
(`leroot.RegisterCarrierJudge`), and the Bash hook reads the same judge. Work
started inside a slot runs in it: the holder names its entry as the parent of
every process it starts (`ZE_RUN_JOB`), and a nested line claims nothing. The
dispatcher names no feature and holds no list of heavy actions; each action's
declaration is read from the registry, so a new heavy action is admitted with
no edit outside its own package.
<!-- source: internal/le/le/root/heavy.go -- SlotOfLine, RegisterNoSlot, RegisterCarrierJudge, requireSlotDeclarationsAreHeavy -->
<!-- source: internal/le/le/root/admitter.go -- RegisterAdmitter, centralSlot -->
<!-- source: internal/le/job/central.go -- admitCentral, Admission.Hold, NameParent -->

**The package sits at the path its command name predicts.** A space in the name
is a directory level, and a hyphen inside a level joins words naming one thing:
`le spec journal` lives at `internal/le/spec/journal`, and
`le repo compiles` at `internal/le/repo/compiles`. The rule
holds in both directions, and
`TestEveryCommandIsFoundAtThePathItsNamePredicts` refuses an exception. A
reader who knows the command knows the directory. A package that registers
nothing is a library, and it names nothing. The spec lifecycle is one library,
`internal/le/spec`, and each of its verbs is a member with a directory of its
own that holds only `register.go`: `le spec current` lives at
`internal/le/spec/current`, and a bare `le spec` is the namespace token.

**A hyphen joins one name; a space separates a namespace.** This is the rule
`docs/architecture/cli/command-namespacing.md` states for the product CLI, and
le follows it: `le go lint`, not `le go-lint`, because `go` is an
object with members, and `le cli stdio`, not `le cli-stdio`, because the
check belongs to the `cli` subject. The tests are one subject too: `le test
unit`, `le test health` and `le test weakened` are members of `test`, and the
chaos simulator's own tests are `le chaos selftest`. Feeder 6 of the grammar
gate (`./le cli grammar`) derives le's namespaces from the live registry and
refuses a root that hyphenates an object to its member. Its exemption list,
`leNamespaceExempt`, is empty.
<!-- source: internal/le/cli/grammar/cligrammar.go -- leNamespaceExempt -->

**A bare namespace token is a question, answered with exit 0.** `le spec` names
no command, and `spec` holds `spec citation`, `spec status` and the rest, so the
dispatcher prints that namespace's page: every member with the summary it
registered. The exit code is 0, as for a bare `le`. A word after the token that
names no member, as in `le spec nosuch`, is a mistake: it is refused with the
members it could have been, and exit 2, le's usage code. A first word that
holds no members is an unknown command: exit 2, nothing runs, nothing reaches
stdout, and two lines reach stderr, `error: unknown command: <word>. Nearest:
le <name>` and `List every command: le help`. `le help <word>` answers the
same two lines. The nearest names are read from the registry, every command
that is not hidden and every namespace token, so a command that registers is a
candidate with no edit here. Three ranks are tried in turn and the first that
finds a name decides: the same words in another order or joined by hyphens
(`le unit test` names `le test unit`), the trailing words of a command (`le
lint` names `le go lint`), and a spelling of the first word within two edits,
a swap of two neighbors counting as one, and under half its length (`le
comit` names the commit commands). At most three are listed, in name order,
and the rest are counted; a word near nothing gets the first line with no
nearest clause. The answer names the command and never runs it.
<!-- source: internal/le/le/root/dispatch.go -- Dispatch -->
<!-- source: internal/le/le/root/nearest.go -- refuseUnknown, nearestNames, nearestCandidates -->

**A namespace can nest under an area, and a command is at most three words.**
`setup` is an area, and `setup docker` is a namespace inside it holding
`setup docker host` and `setup docker kernel`. The resolver offers the matcher
at most three words after `le` (`commandWordsMax`), so a value further along the
line is never read as a command word. It matches the longest registered command,
which for `le setup docker` is the area `setup`; the dispatcher then reads the
area's name and the next word as a nested namespace when that namespace
registered a summary, and answers it as a bare namespace token is answered:
its page and exit 0, or the refusal naming its members and exit 2.
`le help setup docker` prints the same page.
<!-- source: internal/le/le/root/dispatch.go -- CommandWordsMax, nestedNamespace, answerNamespace -->

**A namespace says what it is for, and its own package says it.** A namespace
holds commands without being one, so no area registration describes it. The
package at the path its name predicts calls `leroot.RegisterNamespace` with one
sentence from its `register.go`: `internal/le/spec/register.go` for `spec`,
`internal/le/test/register.go` for `test`, each blank-imported by
`internal/le/register.go`. The menu, the namespace's page, its block heading on
the root page and `le help ai commands` all show that sentence, so the menu has
no blank sub-menu. A first word that is also an area (`repo`, `verify`, `site`)
is described by the area's own summary, which its page and completion already
show; a namespace registration for that word is a second description of one
entry, and le refuses it. le refuses to start while a namespace holds no
summary, and the refusal names the namespace and the call that fixes it.
<!-- source: internal/le/le/root/namespacesummary.go -- RegisterNamespace, requireEveryNamespaceHasASummary -->
<!-- source: internal/le/le/root/tree.go -- nodeFor -->

**Every word le offers says what it does.** Each enterable word declares two
texts: a short one, one line of at most 60 characters, which listings,
completion and the menu's right column show whole, and a long one, one to three
sentences, which its own page and the header of an entered menu level show. A
namespace declares both in `RegisterNamespace`, an area in `registry.Meta`
(ShortHelp and Description), an action in `Summary` and `Why`. A pass-through
area carries the program its words pass to in place of the long text, a
keyword its one-line `Help`, and each value an enum or a
closed list declares a line in the parameter's `ValueHelp`, keyed by the
value. Completion and the menu print that line beside the value, the
keyword's page lists each value with it, and `le help ai commands` prints and
publishes it as `value-help`. A registry that holds the values, such as the
stress scenarios, fills `ValueHelp` from where each value is declared. le
refuses to start while any of these is blank, or while `ValueHelp` describes a
value the keyword does not declare, or while a short text is over 60
characters or spans two lines, and the refusal names every such item, what to
fill in and the package it goes in. Because `./le` is rebuilt from the tree
every session shares, the same rule (`leroot.TextFaults`) also runs as a unit
test over every registered area, `TestEveryWordLeOffersSaysWhatItDoes` in
`internal/le`, so a 61-character `Help` is a red test in that package before
it is a le that will not start. A text that would break the check narrows that
package's run to this one test, which fails with one line per fault.
<!-- source: internal/le/le/root/describe.go -- requireEveryItemHasText, TextFaults -->
<!-- source: internal/le/describe_test.go -- TestEveryWordLeOffersSaysWhatItDoes -->
<!-- source: internal/le/main_test.go -- TestMain -->
<!-- source: internal/le/le/action/valuehelp.go -- ValueCandidates -->

**le keeps no compatibility layer for a former spelling.** A former command or
keyword is a word le does not hold: typed, it is refused as any unknown word
is, and nothing names what replaced it. The leaf package
`internal/le/le/retired` declares once the tooling names le retired that are
not commands: build tags, harness file names and harness variables, each with
what a caller writes instead. `le doc check retired-commands` reads it and
names the file and line of every tracked line that still names one, outside
the declared historical records and exceptions. The owned
journal rows section of a `spec-*.md` under `plan/` is skipped too, from its
heading to the next one, because its rows copy journal text verbatim. So is a
reseal note in a Go file, from its `// Re-sealed ` line to a bare `//` or the
end of the comment, because it records the spelling a sealed source carried
at a past re-seal; the rest of that file is swept. The same walk, with the
same records, owned rows, reseal notes and exceptions skipped, also judges
every le command a line cites against what le holds (AC-25 of
spec-le-cli-usability). A citation is a code span or a string opening with
`le` (alone, after a path such as `./le`, or as `ze le`) and closed on the
line with nothing but command words, placeholders and a pipe inside, an
undelimited `./le` or `$ le` line outside Go, or a Go argv of literals whose
program is the literal `"le"`, a variable named `le`, or a helper named for le
(`runLE(nil, "<command>")`). `leroot.JudgeCitation` resolves its words
with dispatch's own resolver and judges the area or the namespace, then the
first word after the area as dispatch reads it (`leaction.List.AtVerb`): a
verb the table holds, or, where the table supplies the verb (a verbless
action, or the action an area declares `Default`), that action's first
keyword or value, judged by the action's own parser (`List.OpensWith`). A
later keyword or value is never judged. A former spelling of a command is
judged like any other citation: le does not hold it, so the line is refused
with the resolver's own reason, which names nothing that replaced it. A line
that hands le an unknown word on purpose is declared, line
by line, in `citationExceptions`. The citation judgement skips two kinds of
file, declared in `citationUnjudgedRules`: test code (`*_test.go`,
`internal/test/`, `test/**/*.ci`), because a test that runs a command le does
not hold fails itself when it runs, and a refusal or completion test hands le
an unknown word on purpose; and the specs under `plan/`, which design commands
le does not hold yet. The retired-name half still reads both. This scope is a
reading of AC-25 the owner may overturn. It exits 1 on any such line and runs
as a stage of the full verify. `le doc check retired-selector-values` shares
the same tracked-file walk and historical records, declares the retired
data-plane selector values once, and refuses a retired value in a tracked file in
each shape that `namesDataPlane` lists as naming a data plane ([le doc](le/doc.md)),
running beside `retired-commands` as a stage of the full verify.
<!-- source: internal/le/le/retired/retired.go -- Retirements -->
<!-- source: internal/le/le/root/citation.go -- JudgeCitation -->
<!-- source: internal/le/le/action/leaction.go -- AtVerb -->
<!-- source: internal/le/le/action/parameter.go -- OpensWith -->
<!-- source: internal/le/doc/check/commandcitation.go -- citationsOf, citationExceptions, citationUnjudgedRules, unheldCitations -->
<!-- source: internal/le/doc/check/retired.go -- sweepRetired, newRetiredRecordMatcher -->
<!-- source: internal/le/doc/check/retired.go -- retiredOwnedRowsAfter -->
<!-- source: internal/le/doc/check/retired_selector.go -- sweepRetiredSelectors -->

Registration also states which of six groups the area belongs to, and help
prints it as the line's purpose tag (`[workflow]`, `[gate]`, `[generate]`,
`[suite]`, `[tool]`, `[report]`). The group is a parameter of `leroot.Register`, so a new
area cannot compile without one. `[tool]` is a command a test runs rather than
one that runs tests: every `le mock` stand-in server, and `le test fixture`,
`peer`, `mcp` and `replay`.

An area Ze starts itself and a person never types (the plugins a test daemon
spawns from its config: `le mock engine-steps`, `record-plugin`, `text-plugin`
and `plugin-external`) also calls `leroot.RegisterHidden`. It dispatches like
any other area, but the root page, its namespace's page and refusal,
completion and the menu leave it out; `le help ai commands` lists it marked
hidden (`"hidden": true` under `| json`).
<!-- source: internal/le/le/root/hidden.go -- RegisterHidden, Hidden -->

**`help`, `-h` and `--help` are accepted at every depth, and they answer from
the registry rather than from the command.** Every page is one `helpfmt.Page`,
written to stdout with exit 0, and wrapped to the terminal's width, or to 100
columns when stdout is not a terminal. `le`, `le help` and `le --help` print the
root page, laid out by tree: one block for the single-word commands, then one
per namespace, headed by the namespace's short summary, each line the name, the
purpose tag and the area's short summary whole. `le <command> --help` and `le help <command>` print that node's
page: its long description, the actions its table declares (each with `[writes]` or
`[checks]` and its one-line `Summary`), and the commands registered
under it. An area with no table yet shows each alternative of its `Meta.Subs`
grammar as a usage line. `le <command> <action> --help` and
`le help <command> <action>` print that action's page: its whole purpose, its
usage line, and one line per keyword with its kind, whether it is required or
repeats, and its help. `le help <command> <action> <keyword>` prints one
keyword's page. A positional argument has no keyword to type, so one of its
declared values (`le help repo check tree`) prints that argument's page under
the value's own help line. A word that is neither is refused naming what the
action takes, with exit 2. A line the table refuses prints that one action's usage
and keyword lines on stderr, under the program name the reader ran (`le` or
`ze le`), and nothing about the area's other actions.
<!-- source: internal/le/le/action/page.go -- ActionPage, UsagePage, KeywordPage -->
<!-- source: internal/le/le/root/manifest.go -- sections -->
An action can instead forward every word after its verb to
another program verbatim (`leaction.Action.AnswerWords`): its row publishes
`forwards`, its usage reads `[<words>...]`, and the program refuses what it
cannot read. `le perf track --check <history>` is one. An area whose first word
is already the program's forwards every word after its name
(`leroot.RegisterForwarding`, which names the program): the table it registers
is the pass-through declaration (`leaction.PassesWords`), so it holds no
action, the manifest publishes `passes-words: true` and `passes-to` for it, its
help page adds a `Words` line saying where the words go, and the derived
command tree offers nothing below it. `chaos run`, `mrt`, `exec`,
`build gokrazy` and every `test` suite and helper are such areas. The program's
exit code is the area's. A help word after a
forwarding verb, or after a forwarding area's name, belongs to the program, so
`le perf send --help` and `le mrt statistics --help` print the program's own
help. `le perf --help` still prints le's page, and a bare forwarding area
still lists what its program holds. Everywhere else, a help word that asks a
question never reaches the handler,
because a single-action area answers a bare invocation by RUNNING its gate, so
rendering help through the handler would scan the tree or start a build.
<!-- source: internal/le/le/root/dispatch.go -- asksForUsage -->
<!-- source: internal/le/le/action/leaction.go -- TrailingWordAsksForHelp -->
<!-- source: internal/le/le/action/leaction.go -- PassesWords, PassesLine -->
<!-- source: internal/le/le/root/leroot.go -- RegisterForwarding, Forwards -->

**The area's own table decides which help word is a question, which is data,
and which is refused.** The bare word `help` that a declared keyword introduced
is the value the operator typed, wherever it stands on the line. So `le repo
rewrite replace file <path> old beta new help` runs the replacement. A
dash-leading help spelling in that same value slot is an option where a value
is expected, so the table refuses it by name and answers 2: `le test
stress-repro run suite -help` starts nothing. A help word standing where the
next keyword would asks the question, and the registry answers it.
An argv keyword ends the action's grammar: every later word belongs to the
child, so `le job run label unit-pkg command go test --help` invokes Go with
`--help`. A lone positional argv retains the action's own help option:
`le commit push --help` asks for commit help.
<!-- source: internal/le/le/action/parameter.go -- trailingAsksForHelp -->


An area that registered no table publishes no grammar. The dispatcher cannot
read one, so it guards. A value spelled `help`, `-h` or `--help` is unreachable
in that area until the area declares its table.

**The root page is a rendering of a payload, so le publishes what it
declares.** `Manifest` carries every registered area, its group, its short help
and its description. An area that registered an action table also carries each action,
with its verb, its summary, its purpose, its write flag and its keyword grammar. `./le '|'
json` renders the manifest as data. A bare `./le` renders the same payload as
the page a person reads, on stdout, with exit 0. The page is derived from the
manifest rather than written beside it, so the text and the document name one
command set.

Every area registers a table, a pass-through area included, whose table
publishes `passes-words` and `passes-to` and no action. le refuses to start
while an area declares neither, and the refusal names the area and the
`leroot.RegisterActions` call that fixes it (`requireEveryAreaHasATable`).

**A keyword is typed, and its declaration is the only one.** Each
`leaction.Parameter` declares a kind from the closed set in
`internal/le/le/action/kind.go` (switch, string, enum, list, uint, duration,
path, revision, spec, label, area, words, argv), a one-line help, and for an
enum or a list its values. An `argv` keyword ends the line: every word after
it, an option included, is the program it runs, as `le job run ... command
<argv...>` takes it. It can also declare a value source for completion, a pair
(`rename <old> <new>`). A word the action does not declare, a former keyword
included, is refused naming every spelling the action takes, and nothing names
a replacement. An action may take one positional value, in the first
slot after its verb and of a kind other than string. A positional `argv` is the
whole line after the verb and the action's only parameter: `le commit push
"<owner authorisation>"` reads the owner's words as typed, a leading dash
included. The manifest publishes
the kind, help, requiredness, repetition and values of every keyword.
`leroot.Tree` derives a read-only `command.Node` tree from the same registry
for completion, help, the menu and `le help ai`: a switch maps to `ArgFlag`, an
enum to `ArgEnum`, a uint to `ArgUint` and every other kind to `ArgString`.
Dispatch still parses only through the action table, and a kind's syntax check
is not yet applied there.
<!-- source: internal/le/le/action/kind.go -- Kind, Kinds -->
<!-- source: internal/le/le/action/parameter.go -- Parameter, checkParameters, parseArguments -->
<!-- source: internal/le/le/root/tree.go -- Tree, argDefOf -->

Several commands answer to more than one group, so the choice is a ladder.
Read from the top and stop at the first row that matches.

| # | The area ... | Group |
|---|--------------|-------|
| 1 | exists to write a generated file, tracked or derived on demand | `leroot.GroupGenerate` |
| 2 | runs tests, proofs, or benchmarks | `leroot.GroupSuite` |
| 3 | acts on your working state: git, the session, job admission, scratch, a build | `leroot.GroupWorkflow` |
| 4 | judges the tree and answers a verdict | `leroot.GroupGate` |
| 5 | none of the above: it answers a question | `leroot.GroupReport` |

Row 1 is about purpose, not about whether a verb writes. A gate's repair verb
and its ratchet baseline write too, and `tier` and `rfc` are gates for that
reason.

Four invariants in `internal/le/group_test.go` hold the taxonomy to its
promises. Every area declares a rendered group, and every group is populated. A
generator can rewrite what it checks. A report writes nothing. An area a
pre-commit stage invokes is a gate, a generator, or a suite, never workflow or
report.

**A generated file git does not track declares itself in a second registry, and
the hooks act on that registry.** `internal/le/derived` holds one `Artifact` per
such file. It names the output path and the `Rebuild` that writes it. A
`Feeds(root, path)` predicate answers which files the output is built from. A
generator registers from the same `init()` as its `leroot.Register`. A new
derived artifact is therefore one call in the generator's own package, and no
edit anywhere else.

The registry gives the artifact its lifecycle. A `Write` or an `Edit` to a file
the predicate accepts REMOVES the artifact. A Bash command that names its path
REBUILDS it before that command runs. Session startup renders no derived
artifact: required context has a five-second harness budget, and generation
belongs to the consumer that needs the artifact. The registry retains its
historical `SessionStartBuild`/`SessionStartDefer` discovery classification;
neither value authorizes eager work in the startup hook. Searches that name
neither an artifact nor its owning directory cannot trigger on-demand
generation, so name the artifact when its presence matters.

The `runner/le-derived-artifact-lifecycle` fixture accepts startup only when the
real hook exits successfully within that budget, emits both required context
notices, and leaves the artifact absent. It then proves that named reads own
rendering before and after an input edit.

The Bash hook builds only what the tree does not hold WHOLE, so a write that
reaches an input with no hook in its path leaves the artifact present and stale
until the next hooked write removes it. A native
action writing from Go is such a write: `./le rfc reseal`,
`./le rfc audit-stamp` and `./le rfc move` edit an input of the five RFC
outputs and no hook sees it, so `./le rfc update` follows each one.

A READER inside Go is the same gap on the other side. The write hook watches an
editing tool and the Bash hook reads a command line, so neither one sees a Go
caller that opens the artifact from its own process. That caller meets whatever
the last write left, which is usually nothing. `derived.EnsureAll` is the
rebuild for it: one pass over the registry that renders each artifact the tree
does not hold whole. `site.Build` calls it, because the site publishes
`docs/features/rfc-status.md` and `docs/features.md` as pages of the
documentation and the RFC prose links the shards beside it. `digest.Check` calls it for the other reason a Go
reader has: an anchor in `ai/digests/*.md` cites `ai/PACKAGE-MAP.md`, and a tree
that does not hold the map reads that citation as a dead link and tells the
author to delete a line that is correct. The gate met it in the worktree
`./le verify worktree` materializes from a commit, which holds no derived
artifact at all.
Nothing compares a re-render against a committed copy, because there is no
committed copy. Which files are registered is the registry's
own answer rather than a list here: `derived.All` enumerates them, and
`internal/le/repo/packagemap`, `internal/le/doc/index`, `internal/le/rfc` and
`internal/le/feature` are the packages that register today.
`docs/contributing/navigating-the-code.md` is the consumer contract for the
index artifacts, `docs/contributing/rfc-conformance-gates.md` for the five
RFC outputs, and `docs/contributing/feature-maturity.md` for the feature page.

An artifact's path can be a DIRECTORY, and `standards/rfc/requirements` is one: the set of
files inside it is derived too, because a summary that stops declaring
requirements leaves a shard the generator no longer owns. `Artifact.Remove`
(`internal/le/derived/lock.go`) takes such a member whole, so an
invalidation cannot leave one orphaned file behind and read as current.

**One lock per checkout serializes every rebuild and every removal.** Sessions
share the checkout, so one session's edit can remove `standards/rfc/requirements` while
another session's rebuild is between its first temporary and its last rename,
and that whole batch then fails. `Artifact.Ensure` holds the lock at
`derived.LockPath` (`tmp/derived-artifacts.lock`) around a second `Whole` check
and the `Rebuild`, so a session that waited for a peer reuses the peer's build.
`Artifact.Remove` holds the same lock around the removal, so an invalidation
waits for a rebuild in flight. Four callers take it. The materialize hook
(`preMaterializeDerived`) and `EnsureAll` take it through `Artifact.Ensure`.
The invalidation hook (`postInvalidateDerived`) takes it through
`Artifact.Remove`, inside `derived.Invalidate`, the one removal pass the hook
and `./le spec move` both ask: each caller passes the written paths and the
step its own writer takes to remove an artifact left in place, and words the
outcome for its own surface. The commands that write a registered artifact directly
(`./le rfc update`, `./le doc index update`, `./le repo package-map update` and
`./le spec roadmap update`) wrap their generator in `derived.WithLock`. The
command takes it, never the generator, because `Ensure` already holds the lock
around a `Rebuild` and the lock is not reentrant.

`EnsureAll` and the generator commands wait as long as the peer takes. A hook
does not: the harness kills a hook at the timeout `.claude/settings.json` gives
it, and a killed hook says nothing. So each hook waits for half its own timeout
(`materializeLockWait`, `invalidateLockWait`), and at that bound it reports
rather than waits. The reader's command is refused with "another session is
rebuilding it now ... Run the command again". The invalidation reports the
artifact stale and not removed, and names the file to save again once that
session is done. It reports with code 2, as it does every artifact it left in
place (a tracked one, a failed removal): only a blocking post-tool verdict
reaches the agent that made the edit, and the stale file reads as whole to the
next reader. A lock that cannot be taken for another reason (`tmp/` is a file,
a dangling link, a directory that refuses the create, a lock file whose owner
or mode refuses the open) refuses the reader and is reported by the
invalidation. `LockError.Operator` builds the refusal as an operator error with
the fix for that cause on its last line, and `LockError.Error` is its text, so
a command that prints the error, through `derived.WithLock` or `EnsureAll`,
shows the fix too. The
waiting itself is `internal/le/filelock`, which re-opens the path when the file
it locked was removed while it waited, so two holders never lock two different
files.

<!-- source: internal/le/derived/lock.go -- LockPath, lock, WithLock, Artifact.Ensure, Artifact.Remove, LockError, LockError.Operator -->
<!-- source: internal/le/filelock/filelock.go -- Open, Hold -->
<!-- source: internal/le/hookruntime/bash.go -- preMaterializeDerived, materializeNamed, materializeRefusal -->
<!-- source: internal/le/derived/invalidate.go -- Invalidate, Tracked -->
<!-- source: internal/le/hookruntime/postwrite.go -- postInvalidateDerived, invalidateFed -->

A directory is also the case where PRESENT and WHOLE are different questions. A
file is published with one rename, so its name on disk means the render behind
it finished. A directory exists from the first of its files, so a run that
stopped half way leaves a present, short directory. A directory artifact
therefore answers `Complete` for itself and names what tells it the last run
finished: `standards/rfc/requirements` reads `ai/RFC-REQUIREMENTS.md`, which `IndexUpdate`
writes LAST for this reason. A member deleted by hand under a finished run is
outside that answer, because an exact member set costs the render it would be
deciding whether to run.

`IndexUpdate` publishes its files as one batch through `WriteAtomicAll`. Each
file still moves with one rename, so a reader never sees a partial file. The
batch syncs none of them, because one fsync for each of about 200 files was most
of a run. So after a power loss a file can be empty or short, and nothing
notices it: run `./le rfc update` again. `WriteAtomic` still syncs before
its rename.

<!-- source: internal/le/ai/digest/digest.go -- Check -->
<!-- source: internal/le/derived/derived.go -- WriteAtomicAll -->
<!-- source: internal/le/derived/derived.go -- Artifact.Complete -->
<!-- source: internal/le/derived/derived.go -- Artifact.Whole -->

**A gate reads recorded evidence. A separate verb produces it.** `./le rfc
check` re-reads a stored proof and compares its fingerprints against the tree;
`./le rfc record` is the verb that applies a break, runs the tagged
test, and records the red it observed. The split bounds what a verification
stage costs. `rfc check` is the third stage of `./le verify current`,
so a ratchet that started a mutation run or an interop scenario would put that
cost on every session in the checkout. A gate area MAY therefore carry a verb
that executes, and the ratchet it feeds MUST NOT.

**`le test unit` runs Go tests three ways, and only one of them is a verdict about
the checkout.** The six named verbs are targeted subsets a developer runs while
working inside one of them: `bgp`, `core`, `plugins`, `config`, `cli` and
`installer`. `pkg` selects packages by repeated `path`, by the changes that
reach them (`changed`), or by the tracked tests Ze adds to vendored modules
(`vendor-patches`). It uses the same feature tags and race detector as a host
group. With `vet` it type-checks the selection instead. It is
the one action of the area that takes arguments, so the area answers a line
that opens with it rather than sweeping it, and it runs through job
admission's quiet run under the `unit-pkg` or `vet-pkg` label, where the groups
stream unadmitted. It refuses, before admission, every value the group table
says is not a scoped run (`place`): the whole tree, a group's whole pattern, a
sub-tree spanning two or more groups, a package behind a group's own tags, and
a widened selector answer. Its answer is the lines under each failed test, then
one summary line that counts only the packages that ran a test, so a run in
which no test ran answers 1. `all` runs `./...`, so a package outside every named group is
compiled and its tests run. It then runs each group whose own build tags compile
its test files out of that pass, which `allGroups` derives from the group's
`Tags` field rather than from a second list. Today that is `installer`: every
`_test.go` under `internal/install/` carries `ze_installer`, so the whole-checkout
pass compiles those packages with the files excluded and says nothing about them.

A named group is a SUBSET of `./...`, never a share of it. `all` swept the six
named verbs until 2026-09-03, which left every component but five, and all of
`internal/le`, `internal/appliance`, `internal/test`, `pkg` and `cmd`, outside
every pattern it ran. A session that typed it and read green had tested none of
them. `TestAllCoversEveryGoDirectoryOfTheCheckout` walks the checkout and refuses
a population that leaves a Go directory out, so the day a component is created is
the day `all` covers it.

The whole-checkout command is race-instrumented. `Group.EnvOptions` explicitly
enables cgo for each race command, so an inherited `CGO_ENABLED=0` on the launcher
does not disable its child. Test children also request the toolchain's test
environment boundary, which removes inherited checkout-root and launcher
build-name aliases before a fixture supplies its own. When the launching
executable is native `le`, that boundary also prepends its directory to the
child's PATH. Compiled tool fixtures then call that same binary by bare name,
including in the CI race pass, without requiring a separately installed `le`.
A test binary using the environment builder retains its own fixture PATH.
`all` continues through
its compile-out groups after a failure and returns the first non-zero code.

<!-- source: internal/le/test/unit/groups.go -- Group.EnvOptions, allGroups -->
<!-- source: internal/le/go/toolchain/gotoolchain.go -- EnvironmentContext, nativeTestEnvironment -->
<!-- source: internal/le/test/unit/actions.go -- runner, allRunner -->
<!-- source: internal/le/test/unit/pkg.go -- pkgAction, answerPkg, packageGroup, changedPackages, PkgReport -->
<!-- source: internal/le/test/unit/vendorpatches.go -- vendorPatchPackages -->
<!-- source: internal/le/test/unit/groups.go -- place -->
<!-- source: internal/le/runlog/runlog.go -- Failures, PackageResults -->

**The closed vocabularies the gate reads are EXPORTED, and every publisher of a
verdict reads them rather than spelling one.** The polarities, the annotation
kinds, the audit verdicts with the sentence each one means, the four
freshness states, the three discrimination routes and the two site dispositions
are named by `internal/le/rfc` and by nothing else. `RequirementRows` answers
the six cells of one requirement, and `standards/rfc/requirements/<stem>.md` plus the
published page at `/quality/rfc-compliance/<stem>/` are two formattings of that
one answer. A second spelling of any of them is a second declaration of a closed
set, which is where the verdict vocabulary drifted before the schema existed.

Clause-scoped RFC evidence uses the same annotation and audit registers:
`partial` retains the complete requirement and scopes every standing tag to
one tested span beside an explicit gap. The requirement-aware audit digest
binds that scope, while native discrimination observations keep their original
identities. Gates read and verify those records; they never execute proof.
Partial is a subset of annotated requirements and contributes zero whole-proof
credit in every publication, including site builds that do not call Check.

The retired auxiliary tooling tree has no current role. Data fixtures live
under the `testdata/` directory of the Go package that owns them.

<!-- source: internal/le/test/unit/groups.go -- allGroups -->
<!-- source: internal/le/rfc/check.go -- Check -->
<!-- source: internal/le/rfc/discriminate_action.go -- recordDiscrimination -->
<!-- source: internal/le/le/root/dispatch.go -- Commands, Dispatch, helpTrailing, helpPage, areaPage -->
<!-- source: internal/le/le/root/manifest.go -- Manifest, Text -->
<!-- source: internal/le/le/action/leaction.go -- IsHelpArg, actionUsage -->
<!-- source: internal/le/le/root/leroot.go -- Register, RegisterActions -->
<!-- source: internal/le/le/root/group.go -- Group, KnownGroup -->
<!-- source: internal/le/derived/derived.go -- Artifact, Register, All, EnsureAll -->
<!-- source: cmd/ze/ze_le_register.go -->

---

## 1. System Architecture

```mermaid
flowchart TB
    subgraph Engine["Engine (supervisor — no BGP knowledge)"]
        BUS["Bus\n(notification pub/sub)"]
        CP["ConfigProvider\n(config tree authority)"]
        PM["PluginManager\n(process lifecycle:\nspawn/stop via ProcessSpawner)"]
    end

    subgraph BGPSub["BGP Subsystem (ze.Subsystem)"]
        subgraph Peers["Peer FSMs"]
            P1[Peer 1 FSM]
            PN[Peer N FSM]
        end
        CAP["Capability Negotiation\n(ASN4 · AddPath · ExtNH · ContextID)"]
        WIRE["Wire Layer\n(Session Buffer · Message Parse · WireUpdate)"]
        REACTOR["Reactor\n(event loop, BGP cache)"]
        ED["EventDispatcher\n(data delivery, format negotiation)"]

        P1 & PN --> WIRE
        CAP -.-> WIRE
        WIRE --> REACTOR
        REACTOR -->|"direct call\n(data + counts)"| ED
        REACTOR -.->|"notification\n(signals only)"| BUS
    end

    subgraph ConfigPipeline["Config Pipeline"]
        LOAD["File → Tree → LoadConfig()\n→ ConfigProvider.SetRoot()"]
    end

    subgraph PluginServer["Plugin Server"]
        HANDSHAKE["5-stage handshake · Subscriptions\nDispatcher · DirectBridge"]
    end

    subgraph PluginProcs["Process Boundary (TLS / net.Pipe)"]
        PLUGIN["Plugin (Go/Python/Rust)\n(RIB · RR · GR)"]
    end

    Engine --> BGPSub
    PM -->|"SpawnMore()"| PluginServer
    CP -->|"Get('bgp')"| REACTOR
    LOAD --> CP
    ED -->|"formatted events"| PluginServer
    HANDSHAKE <-->|"YANG RPC + events"| PLUGIN
```

**Key principles:**
- **Engine** supervises startup/shutdown order. No BGP knowledge. Starts PluginManager, then Subsystems. On daemon stop, the hub fences config reloads (`commitReloads.close()`), fans out one parallel `ze-plugin-callback:drain` RPC across every plugin that declared a Stage-1 `drain-budget` (up to the 60 s daemon ceiling counted from stop start), and only then stops gNMI, API listeners, plugin connections (`apiServer.Stop()`), and `Engine.Stop` under its own context. <!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopSignals --> <!-- source: internal/component/plugin/server/drain.go -- BeginDrain, DrainRound.Run -->
- **Bus** is a content-agnostic pub/sub backbone for cross-component signaling. Carries opaque `[]byte` payloads (JSON for FIB pipeline, nil for simple notifications). Topics are hierarchical with `/` separators; subscriptions match on prefixes.
- **ConfigProvider** is the config authority. Populated from the YANG-parsed tree via `SetRoot()`, with the PLUGIN-FACING lowering (`Tree.ToPluginMap`), at boot and at every reload. A failed reload replays the provider snapshot into the plugin server, so a root lowered with `Tree.ToMap` would reach a plugin without the entry order of a list evaluated in order. Subsystems and plugins read from it.
<!-- source: cmd/ze/hub/main_reload.go -- lowerForPlugins, applyLoadedTreeToProvider, rollbackReload -->
<!-- source: internal/component/config/tree.go -- (*Tree).ToPluginMap -->

- **PluginManager** owns process lifecycle (spawn/stop via `ProcessSpawner`). Server calls `SpawnMore()` for auto-loaded plugins.
- **Protocol-agnostic plugin loading** -- Protocols register with `ConfigRoots` (e.g., BGP uses `["bgp"]`). If the config block is present, the protocol auto-loads; if not, ze runs without it. Protocols can be added or removed at runtime via config reload (SIGHUP). The Coordinator provides reactor-optional operation via named reactor slots (`RegisterReactor`/`Reactor`), returning `ErrNoReactor` for protocol-specific queries when no reactor is present. BGP integrates via `SetReactor` for `ReactorLifecycle` delegation; other protocols use `RegisterReactor` with their own interfaces.
- **OSPF edge plugin** registers `ConfigRoots ["ospf"]`, embeds
  `ze-ospf-conf.yang`, and runs the SDK lifecycle through
  `runOSPFEngine`. The component owns OSPFv2 config parsing, area/interface
  validation, event namespace registration, packet dispatch, the Interface State
  Machine, Neighbor State Machine, LSDB flooding/aging, intra-area SPF, ABR
  Summary-LSA origination, and inter-area route computation. SPF reads the LSDB,
  resolves next-hops, inserts `locrib.Path` values into the shared Loc-RIB, and
  lets sysrib/fibkernel own kernel FIB programming. SPF deltas use
  `redistevents` only for redistribution. Imported routes take the reverse
  redistribution path and originate Type 5 or Type 7 LSAs. The LS Type comes
  from the address family rather than from the redistribution rule, because
  OSPFv3 numbers the same two LSAs differently: `0x4005` and `0x2007` against
  OSPFv2's `0x0005` and `0x0007` (RFC 5340 Section 4.4.3.6, Appendix A.4.2.1).
  A value written for the wrong family is not refused anywhere, because
  Appendix A.4.2.1 reads `0x0005` as a legal link-local-scope LSA of an
  unrecognized type, so the flood reaches the first hop and stops.
<!-- source: internal/plugins/ospf/register.go -- registerOSPF and runOSPFEngine -->
<!-- source: internal/plugins/ospf/config.go -- parseOSPFConfig and validateConfig -->
<!-- source: internal/plugins/ospf/iface/iface.go -- Interface, ReceiveHello, runElectionLocked -->
<!-- source: internal/plugins/ospf/neighbor/table.go -- Table, Hello -->
<!-- source: internal/plugins/ospf/neighbor/dd.go -- HandleDBDesc -->
<!-- source: internal/plugins/ospf/lsdb/lsdb.go -- LSDB, Install, Snapshot, SetOnChange -->
<!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate, ReceiveAck -->
<!-- source: internal/plugins/ospf/spf_wiring.go -- initSPF and triggerSPF -->
<!-- source: internal/plugins/ospf/spf/computer.go -- Computer Run -->
<!-- source: internal/plugins/ospf/spf/install.go -- Installer Apply -->
<!-- source: internal/plugins/ospf/spf/interarea.go -- ComputeInterArea -->
<!-- source: internal/plugins/ospf/spf/summary.go -- OriginateSummaries -->
<!-- source: internal/plugins/ospf/redistribute/source.go -- Source.OnSPFChange and emitDelta -->
<!-- source: internal/plugins/ospf/redist_wiring.go -- engine.InjectExternal -->
- **OSPF raw IPv4 transport** uses per-interface Linux `AF_INET/SOCK_RAW` sockets for protocol 89, opened through the shared iface resolver so logical names, `os-name`, and MAC selectors bind to the intended kernel device. The receive socket joins `224.0.0.5` (`AllSPFRouters`) at startup; the ISM asks the transport to join or leave `224.0.0.6` (`AllDRouters`) when this router becomes or stops being DR or BDR. The transmit socket owns TTL 1, per-interface source selection, and multicast loop suppression, so the engine sees only raw OSPF payload bytes plus source and interface identity.
<!-- source: internal/plugins/ospf/transport/backend_linux.go -- OpenInterface, readLoop, Send -->
<!-- source: internal/plugins/ospf/transport/transport.go -- Transport, RawPacket, StripIPv4Header -->
- **OSPFv3 raw IPv6 transport** is the IPv6 transport leaf (`internal/plugins/ospf/v3/transport`) consumed by the unified OSPF engine, running IPv6 protocol 89 over one `golang.org/x/net/ipv6.PacketConn` per interface. Unlike the OSPFv2 IPv4 transport there is no IP header to strip: the destination group, receiving ifindex, and hop limit come from the IPv6 control message, and the source is the interface link-local. It joins `ff02::5` always and `ff02::6` as DR/BDR, sends with hop limit 1, and finalizes the address-bound IPv6 checksum on transmit (binding the link-local source so the on-wire source matches the pseudo-header). It is the first raw IPv6 proto-number multicast transport in Ze.
<!-- source: internal/plugins/ospf/v3/transport/backend_linux.go -- OpenInterface, setupSocket, Send -->
<!-- source: internal/plugins/ospf/v3/transport/transport.go -- Transport, RawPacket, SendPacket, rxLoop -->
- **EventDispatcher** handles plugin data delivery (format negotiation, DirectBridge with `StructuredEvent`, cache counts). Internal plugins receive `*rpc.StructuredEvent` via DirectBridge (no JSON round-trip); external plugins receive formatted JSON text. Called directly by reactor -- not via Bus.
- **Plugin Server** handles 5-stage handshake, subscriptions, command dispatch. Uses PluginManager for process creation.
- **Three-phase plugin startup** -- Phase 1: config-path plugins (BGP, iface, fib via ConfigRoots). Phase 2: explicit bus endpoints (from config `bus { endpoint ... }` block). Phase 3: unclaimed families. Custom event-type and send-type auto-load phases are deleted (an absent sender leaves a registered reception dormant and named by `| implied` and `show doctor`). Each phase uses tier-ordered handshake based on Dependencies.
- **Plugin IPC** uses newline-framed YANG RPC over one bidirectional connection. Compiled-in plugins use `net.Pipe()` for startup and DirectBridge after ready (or TLS connect-back when configured with `process separate;`); external programs use TLS connect-back. External event payloads are formatted text or JSON according to the endpoint's `encoding` leaf.
- **BGP cache** enables zero-copy forwarding (`send bgp <sel> cached 123`).
- **Participant message declarations** -- plugins declare the bus messages they send and receive via `Registration.Sends` and `Registration.Receives` (and Stage 1 `declare-registration` for external programs), replacing the deleted `EventTypes`/`SendTypes` fields.
<!-- source: internal/component/plugin/registry/ -- plugin registry, Register -->
<!-- source: internal/component/plugin/types.go -- Registration struct -->
<!-- source: internal/component/engine/engine.go -- Engine supervisor -->
<!-- source: internal/component/bgp/plugin/register.go -- BGP plugin with ConfigRoots -->
<!-- source: internal/component/plugin/coordinator.go -- Coordinator, reactor-optional -->
<!-- source: internal/component/plugin/manager/manager.go -- PluginManager with ProcessSpawner -->

---

## 2. Peer Context & Negotiated Capabilities

Decoding/encoding BGP messages requires **negotiated capabilities** from OPEN exchange:

```go
// Simplified view - see internal/core/bgp/capability/ for full struct
type Negotiated struct {
    ASN4            bool                   // AS_PATH: 2-byte or 4-byte ASNs
    AddPath         map[Family]AddPathMode // NLRI: Receive/Send/Both path-id
    ExtendedMessageRecv bool              // Local advertisement: receive up to 65535
    ExtendedMessageSend bool              // Peer advertisement: send up to 65535
    ExtendedNextHop map[Family]AFI         // Per-family next-hop AFI mapping
    Families()      []Family               // Method returning negotiated families
    GracefulRestart *GracefulRestart       // RFC 4724 graceful restart state
    LongLivedGR     *LongLivedGR           // RFC 9494 LLGR per-family LLST
    RouteRefresh    bool                   // RFC 2918 route refresh support
}
```
<!-- source: internal/core/bgp/capability/ -- Negotiated capabilities -->

**Why it matters:**
- Same wire bytes parse differently based on negotiated caps
- `AS_PATH [00 01 FD E8]` = ASN 65000 (ASN4) or two ASNs 1, 64488 (ASN2)
- NLRI `[00 00 00 01 18 0a 00 00]` = path-id + prefix (ADD-PATH) or two prefixes (no ADD-PATH)

**ContextID:** Identifies encoding context for zero-copy forwarding decisions.
- Same ContextID = same negotiated caps = can forward wire bytes unchanged
- Different ContextID = must re-encode for target peer's capabilities

```go
// internal/core/bgp/context/registry.go
type ContextID uint16  // Unique ID per distinct capability set (65535 max)

// Zero-copy decision
if sourceCtxID == destCtxID {
    // Forward wire bytes directly
} else {
    // Parse and re-encode for destination caps
}
```
<!-- source: internal/core/bgp/context/registry.go -- ContextID -->

---

## 3. BGP UPDATE as Container

BGP UPDATE is an **encapsulation format**. It contains:

```
UPDATE Message (wire bytes)
├── Header (19 bytes: marker + length + type)
├── Withdrawn Routes Length (2 bytes)
├── Withdrawn Routes (IPv4 unicast only)
├── Path Attributes Length (2 bytes)
├── Path Attributes
│   ├── ORIGIN, AS_PATH, NEXT_HOP, MED, LOCAL_PREF, ...
│   ├── MP_REACH_NLRI (NLRI for non-IPv4-unicast families)
│   └── MP_UNREACH_NLRI (withdrawals for non-IPv4-unicast)
└── NLRI (IPv4 unicast announce only)
```

**Key insight:** Attributes are WITHIN the UPDATE. NLRI location depends on family:
- IPv4 unicast: NLRI in trailing section, NEXT_HOP as attribute
- All other families: NLRI inside MP_REACH_NLRI attribute

### WireUpdate Type

```go
type WireUpdate struct {
    payload     []byte           // UPDATE body (after BGP header)
    sourceCtxID bgpctx.ContextID // For zero-copy forwarding decisions
    messageID   uint64           // Unique ID for forward-by-id
    sourceID    source.SourceID  // Source that sent/created this message
}

// Lazy-parsed views into payload (zero-copy)
func (u *WireUpdate) Withdrawn() ([]byte, error)
func (u *WireUpdate) Attrs() (*AttributesWire, error)
func (u *WireUpdate) NLRI() ([]byte, error)
func (u *WireUpdate) MPReach() (MPReachWire, error)
func (u *WireUpdate) MPUnreach() (MPUnreachWire, error)

// Iterators (parse on demand)
func (u *WireUpdate) AttrIterator() (AttrIterator, error)
func (u *WireUpdate) NLRIIterator(addPath bool) (*NLRIIterator, error)
```
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate struct -->

### Receive UPDATE coalescing

The session combines consecutive legacy IPv4 announcements only after validating
each original NLRI field, including negotiated ADD-PATH framing. Matching
attributes reuse the pending batch's validation result. The merged NLRI and
attributes are not validated a second time when the batch is dispatched.
Malformed messages, MP attributes, duplicate attributes and carrier-dependent
tunnel validation pass through individually, after the preceding valid batch.
This preserves notification semantics, message order and original-message error
diagnostics without disabling valid announcement coalescing.

With an established receive encoding context, the configured first-AS check also
runs before a message enters a batch. Without that prerequisite, semantic checks
remain on the ordinary post-enforcement path rather than guessing the AS width.
A clean NEW-speaker path uses the completed validator's AS_PATH offset. When AS4
reconciliation is needed, its existing result is prepared once, then reused for
encoding the eventual batch. Owned canonical values and rebindable offsets keep
the result independent of recycled read buffers. Partial-bit normalization runs
after semantic error diagnostics, so the error record describes the peer's input.

Both readers resolve unexpected-UPDATE admission before handing a body to
validated dispatch. A later timer transition to Idle cannot reinterpret a
rejected UPDATE as an admitted, unclassified one. Late attribute errors from
AS4 reconciliation or the first-AS check pass through the original-reachability
rule before withdrawal synthesis; an originally empty MP_REACH cannot produce
a false End-of-RIB in place of the required session reset.

<!-- source: internal/component/bgp/reactor/session_coalesce.go -- readAndProcessCoalesced, flushCoalesce -->
<!-- source: internal/component/bgp/reactor/session_validation_receive.go -- classifyRFC7606, validateRFC7606Attrs, prepareRFC7606FirstAS -->
<!-- source: internal/component/bgp/reactor/session_read.go -- processMessage, processValidatedMessage -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- rfc7606LateAttributeError -->
<!-- source: internal/component/bgp/wireu/aspath_collapse.go -- AS4FamilyPlan, PrepareAS4Family -->


---

## 4. RIB Storage Model

**RIB does NOT store WireUpdate.** It stores individual routes with deduplicated attributes.
RIB storage lives in plugins (`bgp-rib`, `bgp-adj-rib-in`), not in the engine reactor.

### Why Not Store WireUpdate?

A single WireUpdate contains multiple NLRIs sharing the same attributes:
```
WireUpdate:
  Attributes: {ORIGIN=IGP, AS_PATH=[65001], LOCAL_PREF=100}
  NLRIs: [10.0.0.0/24, 10.0.1.0/24, 10.0.2.0/24]
```

In the RIB, we need:
- Individual NLRI lookup (route key)
- Attribute deduplication (many routes share same attrs)
- Per-attribute-type deduplication (many routes share same LOCAL_PREF)

### RIB Structure

```go
type RIB struct {
    // Routes: NLRI key → attribute references
    routes map[NLRIKey]*RouteEntry

    // NLRI pools - one per family (different wire formats)
    nlriPools map[family.Family]*Pool[nlri.NLRI]

    // Attribute pools - per-type deduplication
    originPool         *Pool[Origin]
    asPathPool         *Pool[ASPath]
    localPrefPool      *Pool[uint32]
    medPool            *Pool[uint32]
    communityPool      *Pool[Communities]
    largeCommunityPool *Pool[LargeCommunities]
    extCommunityPool   *Pool[ExtendedCommunities]
    clusterListPool    *Pool[ClusterList]
    originatorPool     *Pool[OriginatorID]

    // Next-hop: pooled but special encoding rules
    nextHopPool *Pool[NextHop]
}
```

### Route Entry (Pool Handles, Not Copies)

```go
// Route entry with pool handles (design reference)
type RouteEntry struct {
    // All fields are opaque handles into attribute pools (not copies)
    // Use pool.Handle for indirection - enables refcounting and deduplication
    Origin           pool.Handle // ORIGIN (type 1)
    ASPath           pool.Handle // AS_PATH (type 2)
    NextHop          pool.Handle // NEXT_HOP (type 3)
    LocalPref        pool.Handle // LOCAL_PREF (type 5)
    MED              pool.Handle // MULTI_EXIT_DISC (type 4)
    Communities      pool.Handle // COMMUNITIES (type 8)
    LargeCommunities pool.Handle // LARGE_COMMUNITIES (type 32)
    ExtCommunities   pool.Handle // EXTENDED_COMMUNITIES (type 16)
    ClusterList      pool.Handle // CLUSTER_LIST (type 10)
    OriginatorID     pool.Handle // ORIGINATOR_ID (type 9)
    // ... other attributes
}
```
<!-- source: internal/component/bgp/attrpool/handle.go -- Handle type -->

### Per-Attribute-Type Deduplication

Each attribute type has its own pool because:
- ORIGIN has only 3 possible values (IGP, EGP, INCOMPLETE)
- LOCAL_PREF typically has few unique values (100, 200, etc.)
- AS_PATH has many unique values but still shares across routes
- Communities have moderate sharing

```
Route 1: 10.0.0.0/24          Route 2: 10.0.1.0/24
  │                              │
  ├─ ORIGIN ──────────────────────┼──→ Pool: IGP (shared)
  ├─ AS_PATH ─→ [65001,65002]    │
  │                              ├─ AS_PATH ─→ [65001,65003] (different)
  ├─ LOCAL_PREF ──────────────────┼──→ Pool: 100 (shared)
  └─ COMMUNITY ───────────────────┴──→ Pool: [65000:100] (shared)
```

### NLRI Pools by Family

Different families have different NLRI wire formats:

```go
nlriPools map[family.Family]*Pool[nlri.NLRI]

// Contents:
//   ipv4/unicast  → Pool[*INETPrefix]
//   ipv6/unicast  → Pool[*INETPrefix]
//   ipv4/mpls     → Pool[*LabeledPrefix]
//   ipv4/mpls-vpn → Pool[*VPNPrefix]
//   ipv4/flowspec → Pool[*FlowSpecRule]
//   l2vpn/evpn    → Pool[*EVPNRoute]
//   ...
```

All NLRI types implement the NLRI interface:

```go
// Base interface - caller guarantees buffer capacity
type BufWriter interface {
    WriteTo(buf []byte, off int) int
}

// Checked interface - validates capacity before writing
type CheckedBufWriter interface {
    BufWriter
    CheckedWriteTo(buf []byte, off int) (int, error)
    Len() int
}

// NLRI interface
type NLRI interface {
    Family() Family
    Bytes() []byte                    // Wire-format encoding (payload only)
    Len() int                         // Payload length (no path ID)
    String() string                   // Human-readable representation
    PathID() uint32                   // ADD-PATH path identifier (0 if not present)
    WriteTo(buf []byte, off int) int  // Write payload (no path ID)
    SupportsAddPath() bool            // Whether this NLRI type supports ADD-PATH
}

// LenWithContext is a standalone function for ADD-PATH aware length:
func LenWithContext(n NLRI, addPath bool) int
// Returns Len() if addPath=false, Len()+4 if addPath=true
```
<!-- source: internal/core/bgp/nlri/nlri.go -- NLRI interface, LenWithContext, WriteNLRI -->

**ADD-PATH encoding:** Use `WriteNLRI()` helper function for ADD-PATH aware encoding,
which prepends the 4-byte path ID when needed.

---

## 5. Next-Hop Special Handling

Next-hop encoding varies by family:

| Family | Next-Hop Location |
|--------|-------------------|
| IPv4 unicast | NEXT_HOP attribute (type 3) |
| IPv6 unicast | Inside MP_REACH_NLRI |
| VPNv4/VPNv6 | Inside MP_REACH_NLRI |
| FlowSpec | Inside MP_REACH_NLRI |
| EVPN | Inside MP_REACH_NLRI |

The NextHop type must handle this context-dependent encoding.

---

## 6. Plugin API Communication

Ze engine communicates with plugins via newline-framed YANG RPC over a single bidirectional connection. Internal plugins start on `net.Pipe()` and switch supported hot paths to DirectBridge after Stage 5. External plugins connect back to the plugin hub over TLS.

### Plugin failure decisions

Follow the [configuration apply order](hub-architecture.md#management-before-routing).
The [current ruling](../../plan/records/ruling-essential-services-hold-boot.md#current-scope-2026-12-14)
withdraws the two plugin proposals of 2026-11-30. Keep the existing failure paths.

- **Plugin startup.** A failed configuration-path or explicit startup phase
  fails daemon startup. The existing optional dependency handling stays in
  place. A build without a firewall can serve SSH when none is configured.
  SSH performs its own admission checks.
- **One invalid additional service (C-5).** If the plugin starts, isolate
  the invalid service or entry, report the fix and serve the valid entries.
  A refused reload leaves the previous configuration in use. The
  [service ruling](../../plan/records/ruling-ze-always-starts.md) does not
  authorize pruning essential configuration to make a plugin start.
- **Running plugin exits (C-3).** The [failure policy](./api/process-protocol.md#5-stage-startup-protocol)
  still decides whether to restart, ignore the exit or stop ze. A `fatal`
  exit stops ze. See [requirement 3](../../plan/records/ruling-optional-plugin-boot-failure.md).
- **Rollback reports `broken` (C-10).** Keep the existing
  [recovery contract](config/transaction-protocol.md#broken-plugin-recovery).
  Try one restart. If ordinary startup of that replacement fails, ze stays
  up and reports the stopped plugin. The operator can correct the cause
  and run `ze request plugin restart <name>`. There is no automatic loop.

Service-block startup exclusion (`excludeInvalidServiceBlocks`) also supports
nested keyed wildcards (`entryBlockPrefix`, `matchWildcardServiceBlock`) so
BGP registers `bgp/peer[*]`, `bgp/group[*]`, and `bgp/group[*]/peer[*]`. A
failure confined to one grouped peer drops only that peer while keeping its
siblings and the enclosing group, and `excludedAncestor` subsumes a failing
grouped peer under a failing enclosing `bgp/group[*]` in the same pass. MRT
(`mrt`) and CoPP (`control-plane-protection`) each register their own root as
an isolated service block, while `environment/looking-glass/next-hop-range`
keeps its narrower range-label block. Essential `policy/statement` and
`policy/prefix-list` definitions stay protected by `policy`'s `HoldsBoot: true`,
and global `bgp/blackhole/prefixes` is protected by BGP's narrow
`BootHoldRoots: ["bgp/blackhole"]` rather than setting `HoldsBoot: true` on the
whole `bgp` root, so VPP startup pruning of kernel-only
`bgp/.../connection/ttl` continues to work while invalid global blackhole
authorization still refuses startup.

<!-- source: internal/component/plugin/server/startup.go -- runPluginStartup -->
<!-- source: internal/component/plugin/server/startup_optional.go -- optionalOnlyStartups -->
<!-- source: internal/component/config/service_blocks.go -- RegisterServiceBlock, entryBlockPrefix, matchWildcardServiceBlock, excludedAncestor, groupScopedFailures, excludeInvalidServiceBlocks -->
<!-- source: internal/component/config/dataplane_start_exclude.go -- bootHolders -->
<!-- source: internal/component/plugin/registry/registry.go -- Registration.BootHoldRoots -->
<!-- source: internal/component/bgp/plugin/register.go -- init -->
<!-- source: internal/plugins/copp/register.go -- init -->
<!-- source: internal/plugins/mrt/register.go -- init -->
<!-- source: cmd/ze/hub/service_not_started.go -- excludedBlockReport, serviceBlockRefusal -->
<!-- source: cmd/ze/hub/service_not_started_test.go -- TestExcludedServiceOperatorRefusal -->
<!-- source: internal/component/plugin/server/failure_policy.go -- applyFailurePolicy, stopDaemonOnStartupFailure -->
<!-- source: internal/component/plugin/server/failure_policy_test.go -- TestPluginThatExitsStopsTheDaemonWhenItDeclaredFatal -->
<!-- source: internal/component/config/transaction/orchestrator.go -- handleRollbackAck -->

### Two Input Modes

**Mode A: Text (human readable, attributes parsed)**
```
"update text origin set igp as-path set [65001] community set [65000:100]
        nhop set 1.1.1.1 nlri add 10.0.0.0/24"
                    │
                    ▼
             Parser → family NLRI builder → builds wire
                    │
                    ▼
             WireUpdate{payload: [wire bytes]}
```

**Mode B: Binary (raw wire bytes, hex/base64)**
```
"update hex attr set 400101... nlri ipv4/unicast add 180a00"
                    │
                    ▼
             Direct decode (no parsing)
                    │
                    ▼
             WireUpdate{payload: [wire bytes]}
```

Both modes produce the same result: `WireUpdate` with wire bytes.

See `docs/architecture/api/update-syntax.md` for full syntax specification.

### JSON Events (Engine → Plugin)

When a process binding requests JSON output, the engine sends formatted BGP event payloads via `deliver-event` or `deliver-batch`:

```json
{
  "type": "bgp",
  "bgp": {
    "message": {"type": "update", "id": 12345, "direction": "received"},
    "peer": {"address": "10.0.0.1", "local": {"address": "10.0.0.2", "as": 65000}, "remote": {"address": "10.0.0.1", "as": 65001}},
    "update": {"attr": {"origin": "igp"}, "nlri": {}}
  }
}
```

**Message ID**: Plugins use the `message.id` for cache-control operations such as forwarding or releasing cached UPDATEs.

Plugin can:
- Use formatted `attr` and `nlri` fields for decisions
- Use raw fields when the binding format includes them
- Opt in to `format=base64` to receive BGP UPDATEs inside `deliver-batch` as quote-free positional counted `upd` lines (`upd <flags> <local-as> <remote-as> <conn-id> <n>:<peer> <n>:<local> <n>:<router-id> <n>:<extra-addpath> <n>:<b64-body>`) while keeping low-frequency control and session events as JSON objects
- Forward by ID: `"send bgp !10.0.0.1 cached 12345"` (or batch: `"send bgp !10.0.0.1 cached 1,2,3"`)

### What Engine Stores vs Plugin Stores

| Component | Engine Stores | Plugin Stores |
|-----------|---------------|---------------|
| **BGP cache** | WireUpdate by ID (for `send bgp <sel> cached <id>[,<id>...]`) | - |
| **Peer state** | Negotiated caps, FSM state | - |
| **RIB** | - | NLRI → attribute refs (with pools) |
| **Policy** | - | Route filters, preferences |

Engine is stateless for routes. It forwards wire bytes to plugins and caches for zero-copy forwarding.

---

## 7. Route Building

### Unified Parser with Family Dispatch

One parser handles all families. Family is determined by the section keyword: `nlri` is IPv4 unicast, `mp <family>` names any other family:

```go
// Single entry point
func ParseUpdate(cmd string, ctx *PackContext) (*WireUpdate, error) {
    // 1. Tokenize command
    // 2. Parse attributes (origin, as-path, community, nhop, etc.)
    // 3. On "nlri" or "mp <family>", dispatch to family-specific NLRI builder
    // 4. Build wire bytes
    // 5. Return WireUpdate
}
```

### Family-Specific NLRI Builders

Each family has different NLRI wire format:

```go
// NLRI builders - called by parser when it sees "nlri" or "mp <family>"
func buildIPv4UnicastNLRI(prefixes []string, ctx *PackContext) ([]byte, error)
func buildFlowSpecNLRI(rules []FlowSpecRule, ctx *PackContext) ([]byte, error)
func buildL3VPNNLRI(rd string, labels []uint32, prefix string, ctx *PackContext) ([]byte, error)
// etc.
```

### Intermediate Structs (Parsing Only)

Family-specific structs exist for complex NLRI types during parsing:

```go
// Used during parsing only - NOT stored
type FlowSpecRule struct {
    DestPrefix   *netip.Prefix
    SourcePrefix *netip.Prefix
    Protocols    []uint8
    Ports        []uint16
    Actions      FlowSpecActions
}

// Parsed → built to wire → struct discarded
```

**Key point:** These structs are temporary. Only wire bytes are stored/transmitted.

---

## 8. Attribute Handling

`Builder` and `AttributesWire` are intentionally separate types with distinct roles:
- **`AttributesWire`** — reads/iterates received wire bytes (zero-copy, lazy parsing)
- **`Builder`** — constructs new attribute wire bytes for outgoing UPDATEs

A merged type was considered but rejected: the read path (iterator-based, context-dependent
parsing) and write path (field-at-a-time construction) have fundamentally different lifecycles
and usage patterns. Keeping them separate avoids state confusion and keeps each type focused.

### Builder/Wire Interface (reference)

```go
type Attributes struct {
    // Wire bytes (source of truth)
    wire      []byte
    sourceCtx bgpctx.ContextID

    // Build state (for constructing new attributes)
    building  bool
    origin    *uint8
    asPath    []uint32
    // ... other fields
}

// Reading (from received wire)
func (a *Attributes) Get(code AttributeCode) (Attribute, error)
func (a *Attributes) Iterator() AttrIterator
func (a *Attributes) Packed() []byte

// Building (to wire)
func (a *Attributes) SetOrigin(o uint8) *Attributes
func (a *Attributes) SetASPath(asns []uint32) *Attributes
func (a *Attributes) AddCommunity(c uint32) *Attributes
func (a *Attributes) Build() []byte
func (a *Attributes) WriteTo(buf []byte, off int) int           // pre-allocated buffer
func (a *Attributes) CheckedWriteTo(buf []byte, off int) (int, error)
```
<!-- source: internal/core/bgp/attribute/ -- AttributesWire, Builder -->

---

## 9. Data Flow Summary

### Receive Path

```
Network recv() → WireUpdate → Reactor → EventDispatcher
    ├─ Internal plugin (DirectBridge): StructuredEvent with RawMessage pointer
    │   └─ Plugin reads AttrsWire.Get() + WireUpdate sections (lazy, zero-copy)
    └─ External plugin (socket): JSON text (formatted from filter.ApplyToUpdate)
        └─ Plugin calls ParseEvent → extract NLRIs/attributes → pools/RIB
```

### API Announce Path

```
Text command → ParseUpdate() → WireUpdate → Send to peer
                    │
                    ├─ Parse text → intermediate struct
                    ├─ Build wire bytes
                    └─ Create WireUpdate (struct discarded)
```

An announce to several peers (`AnnounceNLRIBatch`) groups the peers and builds
one UPDATE per group. The group key IS the builder's argument set: one struct,
`announceFacts`, is both the map key and the parameter of
`buildBatchAnnounceUpdate`, so a per-peer fact the builder reads through that
struct cannot be left out of the key, and two peers that would be sent different
bytes cannot share a build. The compiler would still accept a per-peer value
passed as a separate builder argument, so
`TestAnnounceBuildersTakePerPeerInputOnlyAsAnnounceFacts` pins the parameter
lists of the two builders whose UPDATE one group shares,
`buildBatchAnnounceUpdate` and `buildBatchWithdrawUpdate`: a new argument fails that test's build, and the
value has to become a field. A group is one build AND one send, so a fact that
changes only the send, the RFC 8654 extended message size that
`sendUpdateWithSplit` splits at, is a field too. Each field names the RFC
section that makes it a per-peer distinction; the local-as prepend (RFC 7705
Section 3.3) is the whole prepend, so two peers sharing a Local AS but
differing on `replace-as` build apart.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceFacts, announceFactsFor, AnnounceNLRIBatch -->
<!-- test: internal/component/bgp/reactor/announce_facts_partition_test.go TestAnnounceFactsPartitionUpdateGroups -->
<!-- test: internal/component/bgp/reactor/announce_facts_builder_signature_test.go TestAnnounceBuildersTakePerPeerInputOnlyAsAnnounceFacts -->

### Forwarding Path

```
Receive UPDATE → Assign msg-id → Ingress filter pipeline → Cache WireUpdate+Meta → StructuredEvent dispatched ONCE
                                  (set meta AND/OR             (post-filter bytes              │
                                   modify wire bytes,           are canonical)         ┌───────┴────────┐
                                   see "Ingress Filter                                 ▼                 ▼
                                   Pipeline" below)                              forwarders        state trackers
                                                                                 (RS, RR, ...)     (rib plugin)
                                                                                 │                 │
                                                                                 │                 ├─ update bestPrev
                                                                                 │                 ├─ mirror best to locrib
                                                                                 │                 └─ Change subscribers
                                                                                 │                    (sysrib, FIB,
                                                                                 │                     observability;
                                                                                 │                     may take wire via
                                                                                 │                     ForwardHandle.Bytes())
                                                                                 ▼
                     ┌──────────────────── slow path (text RPC) ───────┬──── fast path (typed SDK) ────┐
                     ▼                                                  ▼                              ▼
          "send bgp <sel> cached 123" → tokenise → command registry → ForwardUpdate       Plugin.ForwardCached(ctx, input) → DirectBridge → ForwardUpdatesDirect
                     │                                                                                  │
                     └──────────────────────────── ForwardUpdate (shared core) ─────────────────────────┘
                                                                │
                                                                ▼
                                Lookup cache → Egress filters (read meta, write mods) → Apply mods → Send wire
```

Three forwarding paths exist. The **reactor RS fast path** (rs-gap-1) runs
inline in `notifyMessageReceiver` on the session read goroutine, after cache
Add but before `deliverChan` enqueue. It calls the egress pipeline directly
(`reactorForwardRS` in `forward_rs.go`), bypassing plugin dispatch, bgp-rs
workers, and ForwardCached entirely. It runs each destination's ACTIVE export
chain itself, through the implementation the general rail runs; a destination
whose chain could not run, whose chain's refusal must be withdrawn one
NLRI-bearing field at a time, or whose export final rejects, falls back to the
plugin path via `FastPathSkipped` on `RawMessage`. A chain of only
deactivated refs needs no filter RPC, but its final still applies. A rejecting
final cannot use the no-policy acceptance shortcut. Enabled per peer group
via `PeerSettings.RSFastPath`.

The fast path's decision is a per-message delivery receipt, not route metadata
and not a writer deduplication rule. Structured route-server dispatch snapshots
`ReactorForwarded` and an owned `FastPathSkipped` list into its worker item.
Forked dispatch receives the same facts in the generic event envelope's opaque
`metadata`, bound to the actual payload's peer, message ID, source-policy epoch
and source-session receipt. The BGP producer owns that metadata's shape; generic plugin transport
does not interpret it. Text is a quoted JSON-string payload inside the envelope,
and JSON payloads retain their original object.

The original source-session receipt is captured from the exact negotiated
Session before UP, after resolving a dynamic peer's AS. The factory preserves
its callback identity and stamps received UPDATEs before their buffer transfers.
The notifier's exact Peer binding distinguishes peers sharing an IP on different
ports. Ordered DOWN releases the Session's delivery reference after handlers
finish; only a deciding process's authorized retained lease can outlive it.
The daemon-wide identity clock survives Reactor replacement, and failure to
capture source facts closes the connection before UP rather than supplying zero.
<!-- source: internal/component/bgp/reactor/source_session.go -- captureSourceReceipt, sourceMessageCallback, messageReceiverForPeer -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- sessionDown -->

Both route-server rails therefore ask the cached forwarder only for the skipped
targets and sessions established after the UPDATE was numbered, subject to the
peer-up replay cut. Already-served targets get no duplicate request, while the
source's withdrawal inventory is maintained even when every target was served
by the reactor. A bare subscriber's existing text/JSON protocol is unchanged.
<!-- source: pkg/plugin/rpc/types.go -- EventEnvelope -->
<!-- source: internal/component/bgp/server/events.go -- onMessageReceived, onMessageBatchReceived -->
<!-- source: internal/component/bgp/plugins/rs/server_withdrawal.go -- processForward -->

Two consumer categories. **Forwarders** (route server, route reflector, future
mirror) need every received UPDATE to make a per-peer forwarding decision.
**State trackers** (BGP RIB plugin, then locrib subscribers like sysrib / FIB)
need only best-path-change events. Both subscribe to the same StructuredEvent
dispatch from the reactor; the reactor fires it once per received UPDATE
(post-ingress-filter). Forwarders go through the slow / fast paths shown above;
state trackers consume the cached `WireUpdate` and emit `locrib.Change` events
for downstream best-change consumers. The two trigger shapes coexist by design:
forwarder needs differ from state-tracker needs (per-event vs. per-best-change).

**Slow path** (`send bgp <sel> cached <id>`) still exists for ad-hoc and external
callers. Tokenises the text command, walks the plugin command registry, dispatches
to `ForwardUpdate`.

**Fast path** (rs-fastpath-3) is used by high-throughput plugin forwarders (route
server today; route reflector / redistribute next). `Plugin.ForwardCached(ctx,
rpc.ForwardCachedInput)` goes through `DirectBridge` in-process and the same
`ze-plugin-engine:forward-cached` operation over the framed connection externally.
An intentional unbound input uses `Destinations`; a bound input supplies the
complete original `Targets` set. Both use the ordinary egress pipeline. The bound
operation dispatches all target carriers through the existing bounded peer
workers, then joins them before its one cache acknowledgment. `ReleaseCached`
handles an UPDATE the consumer will not forward.
<!-- source: internal/component/bgp/reactor/relay_bound.go -- ForwardUpdatesBound, boundForwardStage.admit, boundForwardStage.join -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- ForwardCached, ReleaseCached -->

All output rails converge at the final session writer's ownership admission.
The existing per-peer `adjOut` is bound to one destination Session and records
native route identity, outgoing ADD-PATH presence/ID and the current local or
forwarded owner. Forwarded owners include stable source-peer identity and
received path identity, not merely the source address. A withdrawal from another
source cannot remove a replacement, even before a buffered batch flushes.
A withdrawal, received or synthesized by policy, is written only where the
destination's adj-out holds a record for that route: a destination never
advertised a route is sent no withdrawal of it (RFC 4271 Section 3.1). This is a steady-state wire safeguard, not
a second selecting RIB.

Ownership filtering runs after policy/transcoding and before PATHS-LIMIT.
Final normalization precedes recording, so local duplicate evidence describes
the actual advertisement, including labels excluded from the semantic route key.
Forwarded replacements clear local duplicate evidence. The ordered pending
frontier becomes committed at flush; a write/flush failure invalidates it and
seals only the failing Session. The asynchronous sent RIB remains a projection;
cold source-DOWN recovery retains its existing drain and session/sequence fences.

Export-final reconciliation derives separate local and learned dispositions from
the authenticated dissemination role and the same `AcceptsExportAtEnd` decision
as final output. An internal absent-to-accept change affects ordinary learned
routes alone: it does not reset, withdraw or replay local origins. The ordinary
owner receives a targeted `state` observation with reason `export-policy` and
the unchanged destination Session, then reoffers current learned selections on
its existing bounded output worker. The delivery settlement joins final receipts,
not optional Adj-RIB-In candidates. Removing accepting internal policy first
joins the selected stream and final writer, then retires only entries recorded
as ordinary learned output. The same owner's local entries survive even if a
current local replacement shares the former learned route's native key. The
owner reoffer settles its pending/acknowledged output under the new disposition.

A local export-final rejection publishes the new forwarding facts before joining the
session writer and snapshotting its advertisements. This includes direct API
writes, not only the forwarding pool: an old accepting decision must reach
ownership admission before the rejection takes its withdrawal snapshot.
Legacy retained-source restoration for explicit RS/RR forwarding or authorized
Adj-RIB-In self-replay raises the replay-order gate before publishing accepting
facts and holds work admitted before the hold was raised. That work returns to
overflow in its original order. A replay-only completion marker reaches the writer before the
hold is released, so a same-session withdrawal follows, rather than precedes,
a retained page that still contains its route.
The withdrawal snapshot reconstructs native framing from semantic route keys;
FlowSpec keys regain their length field, including the RD for VPN FlowSpec.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody, flushWrites -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- applyHotSwappableSettings -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinal, beginPolicyReplay, flushPolicyReplay -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- requeueForwardHold -->

**Batched cache retains (rs-gap-0):** `ForwardUpdate` accumulates per-peer
dispatch items during the egress loop and calls `retainN(id, peerCount)` once
per id instead of per-peer `Retain` calls, reducing cache-lock acquisitions.

**Outbound attribute buckets (rs-gap-0):** The forward-pool batch handler
(`fwdBatchHandler`) groups queued items with byte-identical path attributes
and merges their NLRIs into fewer outbound UPDATEs before writing to TCP.
This reduces per-message header overhead and write-syscall count for the
grouped-input route-server benchmark. Items with per-peer modifications
(copy-on-modify) or the parsed-update path bypass bucketing.

**bgp-rs dispatch (rs-gap-0):** Work items carry source peer, raw message,
and text payload directly instead of round-tripping through a `sync.Map`.
Peer-down route inventory (withdrawal map) uses extract-then-forward: NLRI
records are extracted as compact `netip.Prefix` values before forwarding,
then string keys are produced off the forward critical path.

<!-- source: internal/component/bgp/filterapi/filterapi.go -- ModAccumulator -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- buildOrderedEgressSteps, engineIngressFunc -->
<!-- source: pkg/plugin/sdk/sdk_engine.go -- Plugin.ForwardCached, Plugin.ReleaseCached -->
<!-- source: pkg/plugin/rpc/bridge.go -- DirectBridge.ForwardCached, SetForwardCached -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward_batch.go -- ForwardUpdatesDirect, ReleaseUpdates, maxForwardDestinations -->

### Ingress Filter Pipeline

Per-peer inbound filtering runs in the reactor on every received UPDATE,
**before** the bytes are cached and **before** the StructuredEvent is dispatched.
An End-of-RIB marker (RFC 4724 Section 2) skips the pass
(`notifyMessageReceiver`, `reactor_notify.go`): it carries no route, so no
filter judges it, and an import member that rejects or fails closed cannot keep
it from the plugins attached to the peer.

The payload it runs over is already reconciled. `Session.collapseASPathFamily`
(`session_read.go`) rewrites the AS-path family of every received UPDATE into
four-octet truth (RFC 6793 Sections 4.1 and 4.2.3) upstream of this pass, of the
recent-updates cache, of the RIB and of both forward rails, and relabels the
payload with a four-octet context. So every ingress filter reads real AS numbers
where an OLD speaker sent AS_TRANS, and `PeerFilterInfo.ASN4` is read from the
WireUpdate's own context rather than from the negotiated capability: the field
describes the BYTES the filter parses, and after the reconciliation the bytes and
the session disagree on width. `LoopIngress` (`filter/loop.go`) is that field's
one reader, and it is why the disagreement matters: it iterates AS_PATH at that
width to find ze's own AS.

All ingress filtering runs in **one stage-ordered pass** over
`r.orderedIngressSteps` (built once at `startAPIServer`). The pass merges two
kinds of executor, ordered by declared Stage, then Priority, then name -- never by
code position:

1. **The engine ingress step**: the engine's own loop detection
   (`reactor/loopdetect` `LoopIngress`, an RFC 4271 Section 9.1.2 and RFC 4456
   Section 8 protocol check the reactor names as its Protocol-stage step in
   `buildOrderedIngressSteps`). No plugin adds a step here: there is no
   compiled-in filter registry, and every plugin filter, `bgp-filter-community`
   and `bgp-role` (RFC 9234 Section 5, `bgp-role:otc-ingress` and
   `bgp-role:otc-egress`) included, runs as a member of the peer's filter
   list, the step below. Signature (`engineIngressFunc`)
   `func(source PeerFilterInfo, payload []byte, meta map[string]any) (accept bool, modifiedPayload []byte)`.
   `accept=false` denies the UPDATE: it is not cached, forwarded or dispatched.
   Every denial that is not a teardown, from any step (loop detection, an import
   policy reject, a filter that failed closed), takes one path in
   `notifyOneMessage` (`enqueueFilteredIngress`), for every source peer: the
   UPDATE becomes the withdrawal of every route it names, explicit withdrawals
   included, built by `buildWithdrawalPayloads` and published on the ordinary
   `update` rail as already-judged continuations. RFC 4271 Section 9 makes a
   new route with identical NLRI replace the older one in Adj-RIB-In, "thus
   implicitly withdrawing the older route from service", and a denied route
   is excluded from Phase 2 (Section 9.1.2), so a denied replacement removes
   the version the peer sent earlier from `bgp-adj-rib-in`, `bgp-rib` and
   recipients. For an NLRI the peer never announced the withdrawal removes
   nothing. When the source peer has `rs-client true`, the original pre-policy
   UPDATE bytes are queued next on the distinct `update-filtered` rail carrying
   the denying step name, so `bgp-adj-rib-in` retains the pre-policy population
   (RFC 7947 Section 2.1, `retainDeniedIngress`). A mixed UPDATE whose
   announcements the import policy denies is such a denial
   (`ingressPolicyDenial`). So is a partial accept, a member dropping some
   NLRI or stripping a family: after the accepted subset, the refused routes
   are withdrawn for every source peer, built from the pre-policy subset
   (`deniedPayload`, extracted on every import), and retained on
   `update-filtered` for an `rs-client true` source. A subset that cannot be
   extracted fails the run closed, withdrawing every route of the UPDATE,
   under `doctor-bgp-ingress-denied-subset`. When the conversion refuses a
   denied body (an unreadable layout, or a labeled family whose ADD-PATH
   framing the source context cannot answer, as for a context id never
   registered), the explicit withdrawals it carries are still published as
   they arrived (`enqueueExplicitWithdrawals`), and the announced routes it
   could not withdraw are reported under
   `doctor-bgp-ingress-denial-not-withdrawn`. A non-nil
   `modifiedPayload` REPLACES the original bytes; the reactor builds a fresh
   `WireUpdate` and updates `RawMessage.RawBytes / WireUpdate / AttrsWire`. The
   modified buffer is heap-allocated (not pool-backed). When the replacement
   does not parse, the message carries the error in `RawMessage.ParseError`
   with no attributes, and `adoptIngressBody` logs the step that made it at
   WARN under `doctor-bgp-filter-failing`.
   A filter that keeps per-peer state frees it on the state `down` with
   reason `removed`: the implicit state grant delivers that peer's state to
   the plugin whose member the peer's lists carry, on either transport
   (`bgp-role` frees a learned role this way).

2. **The external-plugin per-peer policy** (`peer.settings.ImportPolicy`,
   resolved via `filter { import { filters [ name ]; final accept; } }`), which
   the reactor binds as ONE ordered step at `filterapi.FilterStagePeerChain`
   (300), after the engine step. The step runs the peer's library chain
   (`Policy.Library`, "The in-process BGP chain" below) through
   `runLibraryChain`: its plugin members are sent their declared `fields` and
   reach the plugin through the API server (`libraryCaller`); an empty,
   inactive-only or in-process-only policy needs no API server. A policy that
   names a plugin filter and carries no compiled library chain fails closed.
   A named `loop-detection` instance (`loop:<name>`) is bound to the engine's
   loop step by `reactor/loopdetect` `BindLoopDetection` during configuration. It
   remains in `Policy.Filters` but executes only at the loop step, never again
   as an RPC; no other type is bound in process. `Reject` denies the UPDATE,
   which withdraws every route it names as described above; `Teardown`
   closes the session (import only). A library chain member's `withdraw`
   (`policychain.OutcomeWithdraw`) is the chain's accepted output: on import the
   UPDATE's routes become withdrawals (`ingressChainWithdrawal`, through
   `buildWithdrawalPayloads`), so an earlier version leaves the RIB, and an
   `rs-client true` source retains nothing on `update-filtered`; on export
   the forward rail sets `SetWithdraw` toward that destination and the
   originated rail sends the withdrawal (`egressInjectedWithdrawal`). An
   UPDATE whose MP_REACH_NLRI and MP_UNREACH_NLRI name two families becomes
   two withdrawals, one per family (RFC 7606 Section 3(g) allows one
   MP_UNREACH_NLRI per UPDATE): on import the second is delivered as a
   received UPDATE of its own after the first (`notifyMessageReceiver`), with
   the original policy decision already applied. It reuses the cache and
   publication path without running ingress filters on the attribute-free
   generated body again. This authority stays private to that accepted
   continuation; ordinary received withdrawals still run ingress policy. On
   the originated rail the session writes it after the first (the
   `egressRouteFilter` follow body), and the forward rail splits by section
   (`withdrawalBySection`). A raw override stops later filters but
   still receives the final decision. An accepted raw override or set
   rebuilds the cached `WireUpdate` through the same progressive
   build used on egress.
   With `final deny`, a policy denial of a mixed UPDATE withdraws its
   announced routes together with its explicit withdrawals; an execution
   failure is a denial too, and a teardown closes the session.
   A pure withdrawal stays on the unchanged-payload path: it is delivered without
   allocating another `WireUpdate` or rebuilding its attributes.
   Named internal binding requires an ingress hook and does not grant named
   export execution, even if that registration also owns an egress hook:
   originated routes do not run every ordered egress stage. Config refuses
   active internal export refs. Runtime policy gates also refuse manually
   constructed unsupported policies **before any external filter executes**,
   even when an earlier raw rewrite would stop traversal. `Policy` caches
   whether any active reference requires ingress when constructed or replaced
   with `WithFilters`; borrowed references MUST remain immutable. Live gates
   read that flag without scanning or allocating per UPDATE. A refused dry-run
   locates the offending reference only to report `not-evaluated`, never an
   executed filter. Inactive internal refs do not set the flag, and replacement
   recomputes it without changing the policy final.

Because the external chain is a declared terminal stage (not a second back-to-back
code block), the cross-system order is inspectable and a future filter registered
at any stage below 300 interleaves correctly. The observable order is
`Protocol < Policy (in-process) < Annotation < per-peer filter list`, and the
OTC procedures run at the head of that list.

One check runs on what the pass accepted: a route whose only next hop is
Link-Local and not found on a link Ze shares with the sender is refused as a partial
accept refuses a route (`refuseOffLinkRoutes`; `docs/architecture/route-selection.md`,
"Received Link-Local next hop"). It follows the pass because an import filter can
set a next hop Ze resolves.
<!-- source: internal/component/bgp/reactor/session_next_hop.go -- refuseOffLinkRoutes -->

After the pass, the cached `WireUpdate` is the **canonical post-filter
representation** that every downstream consumer sees: forwarders read it from
the recent-updates cache when they call `ForwardUpdate` / `ForwardUpdatesDirect`;
state trackers read it via the StructuredEvent's `RawMessage` pointer.

Copy semantics: every modify produces a new buffer (heap or pool-backed
depending on path); the original wire buffer is released when the
`ReceivedUpdate` cache entry is evicted or all consumers have ack'd. The
"copy on modify" principle (`rules/design-principles.md`) applies to ingress
filtering as well as egress.

<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver unified ordered ingress pass -->
<!-- source: internal/component/bgp/reactor/session_read.go -- collapseASPathFamily -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- orderedIngressStep, buildOrderedIngressSteps, runIngressPolicyChainMeta -->
<!-- source: internal/component/bgp/filterapi/filterapi.go -- FilterStagePeerChain -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- engineIngressFunc contract -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- enqueueFilteredIngress, enqueueExplicitWithdrawals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- rewriteLibrary, buildDeniedAnnouncementPayload -->
<!-- source: internal/component/bgp/reactor/filter_denial_diagnostic.go -- reportIngressDenialNotWithdrawn, reportIngressDeniedSubset -->

### Route Metadata and Modification Accumulator

`ReceivedUpdate.Meta` (`map[string]any`) carries route-level metadata set at ingress by filters.
Read-only after caching. `UpdateRouteInput.Meta` is plumbed to `CommandContext.Meta` for
plugin-originated routes (not yet wired to ReceivedUpdate -- consuming specs connect this).

Source provenance stays outside that mutable map. `ReceivedUpdate`, `RawMessage`
and structured events carry the original `SourcePolicyEpoch` and `SourceReceipt`
as typed scalars. JSON and parsed text carry the same exact uint64 values.
An absent or zero receipt records an unrecorded source, never permission to
derive the current session. Formatting and envelope construction copy these
fields directly; filter metadata cannot replace them.

Egress filters receive `meta` (read) and `*ModAccumulator` (write) per destination peer.
`ModAccumulator` lazily allocates on first `Op()` call -- zero cost when no filter writes mods.

Both forward rails declare ONE accumulator above the destination loop and call
`Reset()` at the top of each iteration. The storage is therefore shared across
destinations, which makes `Reset` an isolation boundary rather than a
micro-optimization: nothing may retain a slice returned by `Ops()` past the
`Reset` that follows it, or one peer receives the previous peer's attributes.
`buildModifiedPayload` honors that contract by copying every operation value
into the destination's own output buffer before it returns.

A modification that CANNOT be applied suppresses the route for that destination.
`buildModifiedPayload` returns a typed `modifyFailure` (buffer overflow, an
attribute-length result outside the two-octet range, or an oversize
withdrawn-rewrite) that every caller reads as a failure, distinct from the nil
that means "no modification was needed". The route is never forwarded
unmodified, because forwarding it would leak whatever the policy exists to
strip. Each suppression increments `ze_bgp_update_modify_failed_total{reason}`
and logs at most one line per reason per second, carrying the count it replaced.

Egress filters write `AttrOp` entries via `mods.Op(code, action, buf)`:

| Field | Type | Purpose |
|-------|------|---------|
| Code | uint8 | Attribute type code (e.g., 35 for OTC) |
| Action | uint8 | `AttrModSet`, `AttrModAdd`, `AttrModRemove`, `AttrModPrepend`, `AttrModSuppress`, `AttrModReplaceNLRI`, `AttrModAttach` |
| Buf | []byte | Pre-built wire bytes of the VALUE |

`AttrModAttach` is for a value a protocol obliges Ze to send in a list
attribute: a Set or a Suppress on the same code does not drop it, and a value
the result already holds is not written twice. An `AttrModAdd` is dropped by
both. The COMMUNITIES handler of `bgp-filter-community` writes attached values
last, and refuses the route when the buffer is not a whole number of values.
One producer records the action: `applyTreatmentCommunities`, which each of the
live, route-server and stale-readvertise rails calls after it applies the
destination's `community { send }`. It attaches the community of each forwarding
treatment the export chain set ("The BGP route view" below), today NO_EXPORT for
`attach-no-export`.

`filterapi` also holds the set of standard communities that a protocol forbids
removing from a route. The plugin that owns the protocol registers each one from
its `init()` with `RegisterPreservedCommunity`, and `bgp-gr` registers
LLGR_STALE (RFC 9494 Section 4.3). No reader names a community of its own, so a
set nobody filled preserves nothing. Three places read it, on import and on
export:

- The COMMUNITIES handler of `bgp-filter-community` keeps a registered value the
  route carries over a Suppress, a Set and a Remove.
- `bgp-filter-community` leaves registered values out of the strip set of each
  named definition an ingress strip uses. A tag still appends every value.
- A member that answers the whole UPDATE (a raw answer) goes past both, so
  `evaluateLibraryChain` puts back each registered value the chain's input
  carries and the answer dropped. An answer that announces no route, a
  withdrawal or an End-of-RIB, stays byte for byte. A value that cannot be
  written back refuses the route.

<!-- source: internal/component/bgp/filterapi/filterapi.go -- AttrModAttach, RegisterPreservedCommunity, IsPreservedCommunity, HasPreservedCommunities -->
<!-- source: internal/component/bgp/plugins/filter_community/attach.go -- emitAttached, refuseMalformedAttach -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyTreatmentCommunities -->
<!-- source: internal/component/bgp/plugins/gr/register.go -- init -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- isPreservedValue, keepPreservedValues, genericCommunityHandler -->
<!-- source: internal/component/bgp/plugins/filter_community/config.go -- newCommunityDef -->
<!-- source: internal/component/bgp/reactor/filter_raw_preserve.go -- restorePreservedCommunities -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- evaluateLibraryChain -->
<!-- source: internal/component/bgp/filterapi/filterapi.go -- ModAccumulator.Reset, ModAccumulator.Op -->
<!-- source: internal/component/bgp/reactor/forward_modify_failure.go -- modifyFailure, recordModifyFailure, modifyFailureLogInterval -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateCore hoisted accumulator and per-destination Reset -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS hoisted accumulator and per-destination Reset -->

Multiple entries with the same code accumulate -- the handler receives all ops at once.
When policy actions produce both an AS_PATH Set and Prepend, Set establishes the
base path and Prepend is inserted in front of that base. This keeps export
actions such as `remove-private-as` ordered before the normal EBGP local-AS
prepend.

**Buffer arity, list-valued attributes (caller obligation).** For an attribute
whose value is a list of fixed-width wire values -- COMMUNITY (4 octets),
EXTENDED_COMMUNITY (8), LARGE_COMMUNITY (12) -- `Buf` MUST hold a whole number of
those values, concatenated. Several values in ONE operation is explicitly
allowed and means "every one of them". `Op` does not check this: it has no
attribute-width table and runs per forwarded UPDATE, so the check belongs to the
handler that already knows its own width. `filter_community.wholeValues` makes
it, and `filter_community.genericCommunityHandler` refuses the operation, logs
the producing code and width, and counts
`ze_bgp_attr_mod_remove_buffer_refused_total`.

The rule is written here because leaving it implicit cost a live leak.
`wireu.StripControlCommunities` emits every route-server control community as one
concatenated buffer, both forward rails pass that buffer as a single
`AttrModRemove`, and the consumer accepted exactly one value and returned the
list untouched otherwise -- in silence. Every route carrying two or more control
communities kept all of them.

`wireu.StripLargeControlCommunities` is its LARGE_COMMUNITY twin under the same
obligation: every value whose Global Administrator is the route server's ASN, in
one buffer of twelve-octet values, recorded by both rails as one `AttrModRemove`
for code 32.

<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- wholeValues, genericCommunityHandler -->
<!-- source: internal/component/bgp/wireu/community.go -- StripControlCommunities, StripLargeControlCommunities -->
<!-- source: internal/component/bgp/filterapi/metrics.go -- RecordRemoveBufferRefused -->

### Progressive Build (applyMods)

When `mods.Len() > 0`, the forward path runs a single-pass progressive build into a pooled buffer.
This replaces the source payload's attributes with handler-modified versions:

1. Copy withdrawn section verbatim
2. Skip attr_len field (backfill later)
3. Walk source attributes: for each, check if ops exist for that attr code
4. No ops: copy verbatim. Has ops: call registered `AttrModHandler` with source bytes + ops
5. After walk: call handlers for unconsumed codes (new attributes)
6. Backfill attr_len
7. Copy NLRI section verbatim

`AttrModHandler` is registered per attribute code at init time (e.g., OTC handler for code 35).
Each handler knows its attribute's semantics (scalar set, list add/remove, sequence prepend).
The build engine is generic -- attribute knowledge lives in handlers.

When a generic Set or community handler rebuilds an existing optional transitive
attribute, its output keeps the received Partial bit (RFC 4271 Section 5).
The handlers read that bit from the current source plan;
they do not retain flags between attributes or destinations. Whole-attribute
suppression still removes the attribute, and a new attribute inherits no bit
from a previous plan. `AttrPlan.Emit` and `EmitExtended` continue to write the
flags the handler supplies.
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- genericAttrSetHandler -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- emitCommunity -->

When `mods.Len() == 0` (common case: no role config or no stamping needed), the progressive
build is skipped entirely -- zero allocation, zero copy.

No attribute is CREATED on a body that advertises nothing: see
`docs/architecture/wire/mp-nlri-ordering.md`, "A relayed UPDATE that advertises
nothing gains no attribute".

<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- ForwardUpdate egress filter chain -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- buildModifiedPayload progressive build -->

### Policy Filter Chain

After the engine's own step, a configurable policy filter chain runs every
plugin filter, compiled in or forked. Filters are referenced by `<plugin>:<filter>` in
`filter { import { filters [ name ]; final accept; } export { final deny; } }`
config at bgp/group/peer levels. Every present direction requires a final.

```
Ingress:  Wire → Loop detection (engine) → Default filters → Policy chain (user) → Cache
Egress:   Cache → Default filters → Policy chain (user) → Built-in next-hop:* (engine) → Wire (per-peer)
```

The ingress pass runs as a single stage-ordered pipeline: the engine's loop
step and the per-peer policy chain are sorted by declared Stage, with the
policy chain bound at the terminal `filterapi.FilterStagePeerChain`, so
"Policy chain (user)" above is an ordering property rather than a separate
hardcoded code block. The egress pass in `forwardUpdateCore` runs the export
policy chain, which also carries the BGP engine's built-in next-hop steps
(`next-hop:self`, `next-hop:unchanged`, and `next-hop:auto`) compiled directly
into `policychain.Chain` (parallel to `loop-detection`, zero RPC, no
`pkg/plugin/rpc.FilterInsertion` tail extension).

Config loading (`appendDefaultExportFilters`) appends built-in `next-hop:auto`
at the tail of every export chain unless an unconditional `next-hop:self`,
`next-hop:unchanged`, or `next-hop:auto` is already present, using
`Policy.Append` so `Policy.Configured()` stays false when no operator export
policy was written (preserving RFC 8212 default-deny on eBGP). Operators
override the default explicitly with `next-hop:unchanged`; `inactive:next-hop:auto`
is refused at config load. Within an export chain, `Sets.NextHop` /
`Sets.NextHopMode` (`policychain.NextHopIntent`) accept `self`, `unchanged`,
`auto`, IPv4, and global IPv6 addresses (validated via
`attribute.ValidateGlobalNextHop`), with last-write-wins folding for explicit
sets and fill-if-unset folding (`foldNextHopIntent`) for the auto-appended
trailing `next-hop:auto`. Egress-only modes (`self`, `unchanged`, `auto`) —
both built-in `next-hop:*` refs and inside `policy { statement }` — are refused
on import chains at config load. Trailing `next-hop:auto` applies only to
forwarded routes (preserving locally originated next hops), whereas explicit
export-chain next-hop actions apply uniformly to forwarded and originated
routes.
<!-- source: internal/component/bgp/policychain/nexthop.go -- BuiltinNextHopMode, NextHopIntent, foldNextHopIntent -->
<!-- source: internal/component/bgp/config/peers.go -- appendDefaultExportFilters, validateBuiltinNextHopRef -->
<!-- source: internal/component/bgp/config/statement_checks.go -- checkImportStatementNextHop -->
<!-- source: internal/component/bgp/filterapi/policy.go -- ImpliedFilter, Policy.Append, Policy.Implied -->

The shared `runLibraryChain` result boundary also restricts modifications of
an original input carrying valid ATOMIC_AGGREGATE. Accepting raw and typed
answers can retain a native-key subset, reorder it or change attributes.
Announcements must retain the marker and cannot introduce new keys. Pure
withdrawal/EOR output remains valid. This deliberately disables even
less-specific/disjoint raw rewriting of marked input, a product restriction
stronger than RFC 4271 Section 5.1.6. A refusal is a source withdrawal, on
import before publication as well as on export.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->

Final judges and stale passes retain the original chain input through
`intent.chainInput`. An originally unmarked input keeps its existing rewrite
behavior. The admitted bytes retain
the marker through cache/store/replay without a new provenance envelope.
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->
<!-- source: internal/component/bgp/reactor/filter_atomic_aggregate.go -- atomicAggregatePolicyAllowed -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- runStaleChain -->

Accepted marked subsets also carry owned withdrawals for original source keys
absent from the final effective output, including omitted original withdrawn
siblings. Final announcements and withdrawals cover their native identities.
Each later rewrite recomputes the difference against the original input. An
unchanged final pass retains the preceding output and removals. The two possible
source MP families remain separate withdrawal bodies.
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->

Forwarding groups removals and retained output under one queue item, source
hold and write fence. Source-removal admission comes first, and children add
no separate destination count. Where an active RIB owner receives the source,
a non-ADD-PATH withdrawal can instead owe an asynchronous route decision.
Kept output or EOR can pass before that decision withdraws the key or installs
an export-permitted replacement. Paths that write withdrawals immediately
retain their wire order.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

Import continuations retain the original epoch and metadata and allocate
monotonic message IDs. These continuations do not count as more physical receives.
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver, notifyOneMessage -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

<!-- source: internal/component/bgp/reactor/filter_ordered.go -- buildOrderedIngressSteps, buildOrderedEgressSteps -->

#### Policy address-group resolution and `ConfigReads: ["policy"]`

In-process policy compilers (`policy.CompilePrefixEntries`,
`policy.CompileNextHopPrefixes`, `policychain.compileBGPPrefixCondition`,
`policychain.compileBGPNextHopCondition`, and `filter_prefix.parsePrefixLists`)
resolve `@<address-group>` references through `policy.InstanceResolver` over
`policy.Registry.LookupData` (or the delivered `policy` section), so forked and
in-process readers see the same candidate definitions with no new RPC seam.
`bgp`, `bgp-filter-community`, `bgp-rpki`, `copp`, and `mrt` join `bgp-rib`,
`bgp-filter-prefix`, `ospf`, and `isis` in declaring `policy` under
`ConfigReads`, ensuring a `policy`-only transaction delivers the updated groups
without auto-loading opt-in plugins. On a `policy`-only edit, `bgp-rib`
re-resolves its retained raw `blackholecfg.Raw` against the updated `policy`
section, BGP export chains reconcile affected established peers asynchronously
through the existing export-reconciliation worker, and BGP import chains apply
the updated membership on the next UPDATE.
<!-- source: internal/component/policy/match_prefix.go -- LookupFromResolver, CompilePrefixEntries, ExpandPrefixBounds -->
<!-- source: internal/component/policy/match_route.go -- CompileNextHopPrefixes -->
<!-- source: internal/component/bgp/policychain/match_prefix.go -- compileBGPPrefixCondition, compileBGPNextHopCondition -->
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists, parseOneEntry -->
<!-- source: internal/component/bgp/blackholecfg/blackholecfg.go -- Extract, Raw.Resolve -->
<!-- source: internal/component/bgp/plugin/register.go -- init -->
<!-- source: internal/component/bgp/plugins/filter_community/register.go -- init -->
<!-- source: internal/component/bgp/plugins/rpki/register.go -- init -->
<!-- source: internal/component/bgp/plugins/rib/register.go -- init -->
<!-- source: internal/plugins/copp/register.go -- init -->
<!-- source: internal/plugins/mrt/register.go -- init -->

Three categories of filters:

| Category | When it runs | Overridable | Example |
|----------|-------------|-------------|---------|
| Mandatory | When the peer meets the insertion's condition, before the operator's members | No | `bgp-role:otc-ingress` |
| Default | The same, unless the chain names it `inactive:` | Yes, per-peer | `bgp-rs:transparency` |
| User | When configured | N/A | `bgp-filter-community:ingress` |
<!-- source: pkg/plugin/rpc/types.go -- FilterInsertion -->

Filter references are cumulative (bgp > group > peer); the most-specific
configured direction supplies the final decision. The chain itself is
protocol-neutral and lives in the policy library: `policy.Ref` (name and
deactivation), `policy.Final`, `policy.Chain`, `policy.ExtractChain` for a
`filter { import|export { ... } }` block, `policy.ConcatChains` for the
inheritance rule, and `policy.CanonicalName` for the plugin, filter-type and
plain reference forms. BGP compiles the chain into `filterapi.Policy`, which
adds what only BGP has: the binding of each `loop-detection` ref to the
engine's loop step (`reactor/loopdetect` `BindLoopDetection`, kept as a slice parallel
to the refs and set once at config time, so the UPDATE path reads an index and
allocates nothing), whether the policy therefore requires ingress, and the RFC
8212 default. `filterapi.Policy` carries both together through
`PeerSettings`, dynamic resolution, forwarding snapshots and reload. An absent
operator policy rejects at exhaustion on EBGP (RFC 8212 Section 3), but
preserves acceptance on IBGP, including migration-AS sessions. Automatic and
inactive references do not establish operator policy presence.

The route-aware export API carries the authority separately from source-peer
facts. `filterapi.ExportKind` distinguishes an ordinary learned winner from
an admitted local origin or an explicitly owned RS/RR route. Its zero value,
`ExportUnknown`, grants no authority. `Policy.AcceptsExportAtEnd` rejects
unknown provenance even under an accepting final; for either known kind a
configured final governs. `UnconfiguredExportAccepts` keeps the external
rejection above, and on an internal session accepts only explicit output.
It reads the session-only default rather than duplicating the external rule.
The existing `AcceptsAtEnd` entry point retains the session-only behavior;
import needs no route kind.
<!-- source: internal/component/policy/chain.go -- Ref, Final, Chain, ExtractChain, ConcatChains, CanonicalName -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd, Policy.AcceptsExportAtEnd, UnconfiguredAccepts, Policy.InProcess, Policy.WithBoundFilters -->
<!-- source: internal/component/bgp/filterapi/export_kind.go -- ExportKind, ExportKind.Known, UnconfiguredExportAccepts -->

**Auto-inserted members and the implied-filter seam.** Every automatic
filter-chain member Ze inserts — built-in `loop-detection` at the import head,
built-in `next-hop:auto` at the export tail (`appendDefaultExportFilters`), and
plugin-declared `FilterInsertions` (`insertDeclaredFilters`) — is recorded on
`filterapi.Policy` as a `filterapi.ImpliedFilter` (carrying direction, position
`head` or `tail`, reference, and `implied-by` reason) so `| implied`
(`spec-bus-2`) displays every extra chain member alongside the operator's
written filter list without hardcoding BGP names, while `show bgp peer` displays
the effective `export-policy` filter list including `next-hop:auto`. A plugin can ask the config
loader to insert a member into the list of each peer whose config needs it, in a daemon that
runs the plugin (`registry.LoadedPlugins`): its Stage 1
registration carries `filter-insertions` (`rpc.FilterInsertion`: the
reference it serves, `import` or `export`, a priority 0-9999, one condition,
a config path of the peer, optionally with values, or session facts of the
peer that some owner registered, a scope (`any-peer` judges the condition
on any peer and inserts on every export list), and `required` with its reason;
`docs/architecture/api/process-protocol.md`, "Filter Insertion"). After the
chains are canonical, the loader judges each insertion against the peer's
resolved config (bgp, group and peer, a dynamic group's template) or its
session facts (`policyview.SessionConditionHolds`; for a dynamic group, per
peer once its OPEN gives its AS, `templatedChain.CompileResolved`) and
prepends the members whose condition holds, in ascending priority then
reference, ahead of the operator's members and behind loop detection. The
loader names no plugin, feature or path: it reads only the declarations. A
non-required member the operator names (plainly, to place it, or
`inactive:`, to switch it off) is not inserted again, the rule loop
detection already follows. A required one named in any form is refused with
the plugin's reason, naming the peer and the list. An inserted member never
configures the operator's policy: a peer whose list holds only inserted
members (including trailing `next-hop:auto`) keeps the RFC 8212 Section 3
default, because its library chain is compiled with no final and the current
run's session and export kind decide the end (`policychain.CompileUnconfigured`,
`Session.UnconfiguredAccepts`).
This inactive intent stays in the internal running-map projection through
boot, reload and compensation. Every later Stage 1 declaration rebuild uses
that current map; it neither treats a missing active reference as permission
to insert nor replays the boot text after a reload. Public plugin config
remains active-only.
<!-- source: internal/component/config/tree.go -- ToRunningMap -->
<!-- source: internal/component/bgp/reactor/reload_tree.go -- RebuildRunningPeers -->
<!-- source: internal/component/bgp/config/filter_insertion.go -- insertDeclaredFiltersInInstance, insertForPeer, requiredInsertionRefusal -->
<!-- source: internal/component/bgp/config/library_chains.go -- compileMembers -->
<!-- source: internal/component/bgp/policychain/chain.go -- CompileUnconfigured, Chain.endFinal -->
<!-- source: internal/component/bgp/reactor/loopdetect/binding.go -- BindLoopDetection, OwnsChainMembers -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- buildOrderedIngressSteps -->

Filters respond accept/reject/modify, a modify carrying sets or a raw rewrite. Accept continues;
reject, fail-closed error and teardown short-circuit. Exhaustion, including
empty or inactive-only chains, applies the effective final. A raw rewrite stops
later filters and also receives that final. Dirty tracking ensures only
modified attributes are re-encoded. Dry-run follows the external chain's
decisions and marks named in-process checks `not-evaluated`; it does not
simulate the protocol stages or claim that their guards accepted.

The default-originate condition is a separate one-member export evaluation
under the destination policy's final. It reads the encoded synthetic default,
and the same body is available to realize ordinary attribute sets. These sets
are gate-only: they do not mutate the default, which still runs the full export
chain when sent. Raw condition filters remain unsupported and fail closed.
This is the condition's operator contract, not an additional protocol rule.
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- defaultOriginateFilterAccepts, defaultRouteWire -->

A replay of a held route (a ROUTE-REFRESH answer, `clear bgp rib out`, the
configured phase of a selected refresh, a peer-up replay) passes the originate
gate like any write of the announce rail, so the gate must be handed what it
was handed the first time. RFC 2918 Section 4: "the BGP speaker shall
re-advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the
message, based on its outbound route filtering policy." The replay request
carries the export input the first send recorded beside the sent view
(`pre-policy-*` metadata, `docs/architecture/api/process-protocol.md`), and
when that input names the `announce` rail and the batch has no stale level the
rail builds the UPDATE over the input, read in its recorded AS_PATH width, with
the input's own NEXT_HOP for a legacy IPv4 unicast section or its exact
recorded raw `MP_REACH_NLRI` next-hop octets (16-octet IPv6, 32-octet global
plus link-local IPv6, VPN next hop with RD, valid zero-length FlowSpec, or
RFC 8950 IPv4 unicast over IPv6), refusing a malformed or mismatched MP
next-hop field rather than falling back to the command's single displayed IP.
The chain then judges the original once: a prepend member yields the path of
the first send rather than one more copy per refresh, and a changed policy is
applied to the original, not to the previous policy's output.

A replay whose input names the `forward` rail restates a received route. The
originate gate never judged that route: its outbound policy is the forwarding
transformation of its source, which is the AS_PATH intent, the reflection and
route-server rules, the MED and LOCAL_PREF handling, `next-hop:auto` and the
export chain. Such a replay therefore never reaches the announce rail. The
reactor rebuilds the route in its received shape from the recorded input (the
attribute block, the raw MP next-hop field or the legacy NEXT_HOP, the
registered route metadata) and relays it through the stored-relay rail under
the facts of the source session, so the destination is sent what the first
send sent it. The engine finds that session from the stored owner and
connection and applies the relay's own source checks; the request grants no
write. Each write is fenced on the held sent receipt, so it replaces or removes
only the advertisement the destination still holds, and a replay with missing
or conflicting provenance writes nothing
(`docs/architecture/api/process-protocol.md`, "Update-route command and
admission results").

Two replays are still built from the sent view on the announce rail: a route
whose sent event recorded no input, and a `forward` input replayed to a new
session at peer-up. A batch at a stale level uses the sent view only on an
opted-only pass for a held positive receipt S whose judgment is current; a
whole-chain stale pass (superseded S or pending W) and a stale batch toward a
destination with no opted-in rail run full current policy over the recorded
pre-policy input.
<!-- source: internal/component/bgp/reactor/replay_forward.go -- replaysForwardInput, replayForwardInput -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- relayRoutesToPeers -->
<!-- test: internal/component/bgp/reactor/replay_forward_test.go TestRefreshForwardedRouteKeepsRailOrder, TestRefreshReceivedAttributeProvenance, TestRefreshForwardWithoutProvenanceWritesNothing -->
<!-- source: internal/component/bgp/reactor/replay_input.go -- replaysExportInput, replayInputWire, replayInputNextHop, replayInputMPNextHop, rawMPReachNLRI -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceNLRIBatch, buildBatchAnnounceUpdate -->
<!-- test: internal/component/bgp/reactor/refresh_prepend_double_test.go TestOrdinaryRefreshDoesNotDoublePrepend -->
<!-- test: internal/component/bgp/reactor/replay_input_test.go TestAnnounceReplayBuildsFromExportInput, TestAnnounceReplayReadsInputAtItsRecordedWidth, TestAnnounceReplayRestatesInputNextHop, TestAnnounceReplayRestatesRawMPNextHop -->

For a held positive receipt S whose judgment is current, stale readvertisement
runs only the destination's `readvertise` members over the sent body (preserving
`llgr-egress` suppress and withdraw verdicts), then uses the existing
prefiltered writer for the resulting announce or withdrawal without rerunning
the full export chain. Direct and queued writes retain their existing ownership
authority; skipping an already-run policy does not skip final origination
admission or message sizing.

A route sent before the destination's export policy last changed runs the whole
chain and its final over the producer's original pre-policy input instead,
because the policy that passed it is gone. Locally originated routes rebuild
from their recorded pre-policy attributes, width, and legacy or raw MP next hop
(`buildStaleOriginatedPrePolicy`); received routes run the shared source-aware
general/route-server forwarding transformation (`evaluateStaleForwardWholeChain`)
with the authenticated original source session, original MED/LOCAL_PREF and
legacy or MP next hop, raw-override baseline comparison, trailing
`next-hop:auto`, AS_PATH intent, and registered `pre-policy-meta` merged with
`stale`. RFC 2918 Section 4 says this of a received refresh and a stale pass is
not one, so the rule is applied by analogy. The ordinary members and effective
final run once first and the opted `readvertise` members last, so a later member
cannot undo the NO_EXPORT and LOCAL_PREF zero of RFC 9494 Section 4.6, followed
by final judges and post-egress RPKI. A pending denial proof W names an absent
route that carries no prior passing judgment, so `staleChainForBatch` and
`replay_transition.go` always force whole-chain evaluation over the original
input even when `exportPolicyFrom` is zero or `exportGeneration` has not
advanced: when an opted rail applies, ordinary members and effective final run
before opted members with existing stale final safeguards and one prefiltered
write; when no opted rail applies, the ordinary full export path handles the
reoffer, and a continued denial over W emits no withdrawal. A chain that rejects
a held route withdraws it (RFC 4271 Section 9.1.3): holding back the
readvertisement would leave the peer an unmarked copy until the purge. A chain
that treats the routes of one batch differently (it edits some in another way, or
rejects some and accepts others) has no one body to send. Nothing is written, and
Ze judges that batch again one NLRI at a time, the framing a peer with
`group-updates false` always gets, so each route is sent or withdrawn on its own
verdict (`staleLossOf`, `errStaleBatchDivided`). A batch whose routes are all
treated alike stays one unit, and so does one whose missing routes the result
already withdraws (`libraryResult.removals`, on the originated rail). An owned
stale batch (`SentOwnerMessage != 0`) withdraws only the exact matching revision
through `adjOutExpected` (`entry.revision == SentOwnerMessage`). A stale-rail
withdrawal or partial stale policy removal naming no sent receipt
(`SentOwnerMessage == 0`), whichever answer produced it, has no expected owner
and cannot distinguish two locally originated routes under one prefix key; it
therefore fails closed (`sendStaleWithdrawal`, `applyStaleOutcome`,
`sendStalePolicyRemovals`, `sendBatchUpdatePreFiltered`) and emits no wire
withdrawal, sparing received, selected local, and originated routes alike.
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- staleChainForBatch, staleLossOf, runStaleChainWithMeta, buildStaleOriginatedPrePolicy, evaluateStaleForwardWholeChain -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendStaleReadvertise, sendStaleForwardWithoutOptedRail, sendStaleWithdrawal, applyStaleOutcome, sendStalePolicyRemovals, sendBatchUpdatePreFiltered -->
<!-- test: internal/component/bgp/reactor/stale_split_batch_test.go TestStaleBatchSplitByPolicySendsEveryRoute, TestStaleBatchPartlyRejectedWithdrawsTheRest, TestStaleBatchSplitTowardInternalNeighborDepreferencesEveryRoute, TestStaleBatchTreatedAlikeStaysOneUpdate, TestUnownedStaleBatchPartlyRejectedWithdrawsNothing, TestSplitStaleBatchRetriesOneRouteAlone, TestStaleLossOf -->
<!-- test: internal/component/bgp/reactor/stale_export_change_test.go TestStaleRailReadsPrePolicyOnWholeRun, TestStaleDenialWithdrawsHeldRoute, TestStaleDenialOnNewSessionSendsNothing -->
<!-- test: internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go TestUnownedStaleWithdrawalSparesFresherOriginatedRoute, TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute, TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes -->

Each `Peer` holds a message id watermark and a policy generation. A change of the
export policy raises both in the `p.mu` hold that publishes the policy, and
`SameDecisions` decides what a change is: a reload compiles new evaluators every
time, so it compares refs, final, bases and the instance configs a chain was
compiled from, and a commit that leaves the policy alone raises nothing. A batch
whose sent owner is below the watermark, or names none, is re-judged. A `Peer` the
reactor builds starts with a watermark, since the RIB's sent routes outlive a
restarted peer, so a batch naming no owner always re-judges.

A decision reads its chain and generation together (the forwarding facts,
`staleChainForBatch`, or the facts one run of the egress gate reads, `Peer.egressGate`) and
reaches the writer later with no lock across, so a reload can land between them and
no barrier can see it. On the stale readvertise rail, final admission under
`writeMu` checks `owner.exportGeneration == peer.exportGeneration.Load()` before
emitting bytes (`sendBatchUpdatePreFiltered`): a
mismatch returns `errExportGenerationChanged` with no wire output, and
`sendStaleReadvertiseUnit` re-reads `staleChainForBatch` and re-decides outside
`writeMu`, bounded by 8 attempts (`staleExportRetryMax`) and failing closed with
a `code=doctor-bgp-route-not-sent` warning on a sustained reload storm.
`Session.noteExportWrite` remains as the defense-in-depth receipt watermark guard
across all rails: an already admitted write may flush after a later publication,
and any write whose stamp is older than the current generation when it takes its
receipt raises the watermark past its own receipt. The cost is precision: a
current decision written just before an older decision's receipt is re-judged
too. A current decision's own write raises nothing. A managed write no export
chain judged carries no stamp, which reads as generation zero: it raises the
watermark once the peer's generation is above zero, and at generation zero,
before any change, it matches and raises nothing. An explicit raw UPDATE
(`Session.SendRawMessage`) holds no decision for a reload to supersede, because
no export chain judged it, so the writer never compares it: an accountable one
keeps its receipt, its Adj-RIB-Out ownership and its sent event, and leaves the
watermark where the last change put it. Opaque raw bytes take no receipt and no
ownership, so they reach no watermark either, and they keep their diagnostic
admission and retire the session after their flush.
Message ids remain one global counter for actual writes. Accountable SENT events
carry `pre-policy-*` input fields plus writer-owned `replay-transition` and
`replay-prior-receipt` across both transports; bound replay controls carry W
proof and cut or a fresh owner offer, phase, and transaction id T, returning a
typed `replay-result` (candidate at `prepared`, actual receipt at joined
`committed`) while `status`, `cancel`, and `ack` reconcile that transaction and
optional `current-export-offer` queries a separate exporting role process.

The same stamp-and-check pattern protects RFC 2545 / RFC 4659 link-scope
next-hop changes: `Peer.scopeGeneration` is initialized above zero at
establishment and incremented in `refreshForwardFactsIfLiveSeq` after both
`llScope` and `fwdFacts` are stored whenever the effective Link-Local answer
changes. Builders load `Peer.scopeGeneration` before reading `llScope` or
next-hop forwarding facts and stamp the write (`fwdItem.scopeGeneration`,
`Session.sentScopeGeneration`, `Session.gateScopeGeneration`, with zero meaning
unstamped). Right beside `Session.noteExportWrite` under `writeMu`,
`Session.noteLinkScopeWrite` checks whether a reachable body carries a nonzero
stamp older than `Peer.scopeGeneration` and, if so, signals the peer's
readvertise worker (`scheduleReadvertise`) for one more pass; withdrawals,
unstamped writes, and current stamps signal nothing.
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- Session.noteExportWrite, Session.noteLinkScopeWrite -->
<!-- test: internal/component/bgp/reactor/stale_export_change_test.go TestStaleWriteRecheckedUnderWriteMu -->
<!-- test: internal/component/bgp/reactor/reactor_readvertise_test.go TestRFC2545StaleScopeWriteStartsPass -->

A change inside an external plugin's own data leaves the chain text, and so
`SameDecisions`, unchanged, so only the plugin can say it happened. A filter
plugin whose export definitions can change declares
`{Message: "bgp:filter-definition-changed"}` in `Sends`, in its compiled
`registry.Registration` and its Stage 1 `sdk.Registration` alike, and emits
`bgp:filter-definition-changed` with `{"refs":["<plugin>:<filter>", ...], "phase": ...}` after
it installed, restored, or committed a changed definition (optionally narrowed
by `"peers"` or `"groups"`). The five in-tree senders with
mutable export definitions are `bgp-filter-community`, `bgp-filter-family`,
`bgp-filter-remove-private-as`, `bgp-role` (for
`otc-egress` and `upstream-asn`) and `bgp-gr` (for `llgr-egress`, when
`advertise-llgr-stale` changes for a peer or a listen range); a third-party
filter plugin uses the same declaration and emit. The event is tagless and its payload type is registered
(`bgpevents.FilterDefinitionChanged`), so a payload that does not decode refuses
the emit to its emitter. The reactor's engine subscriber
(`onFilterDefinitionChanged`), installed before the listeners and peers start,
runs synchronously inside the emit, before it returns:
- On `phase: "apply"` and `phase: "rollback"`, it raises `exportGeneration` and
  `exportPolicyFrom` once on each peer whose installed `ExportPolicy` runs any
  named member as an active external one (`Policy.NamesExternalFilter`: the
  active external text ref, or a library chain's own external member) and
  matches any optional `peers`/`groups` scope, scheduling no reconciliation so a
  rolled-back commit emits zero UPDATEs.
- On `phase: "commit"`, it enqueues each matching established peer onto the
  reactor's single long-lived coalescing `exportReconcileWorker`
  (`enqueueExportReconcile`) and returns at once.
- On empty `phase` (legacy third-party filter plugins), it advances matching
  watermarks and enqueues matching established peers.
- Any unknown `phase` value, inactive ref, unrelated ref, or malformed ref
  without non-empty `<plugin>:<filter>` is ignored cleanly.

Ordinary process observers have only queue admission during `apply` and
`rollback`. After commit, `exportReconcileWorker` reconciles each queued peer
across four route classes. It re-evaluates peer-configured local routes
(static, default-originate, and registered plugin routes), ordinary selected
destinations (`reconcileSelectedExport`) or non-selected RS/RR routes
(`replayNonSelectedRoutes`), and non-selected local `bgp-rib` `ribOut` entries
(`reconcileLocalRIBOutExport`). The RS/RR class includes the retained routes of
a source whose session has ended ("Routes of an ended source" below, in "BGP
Peer Reload: Swap or Restart"). Every route is judged again, and only what the
edit changed is sent: unchanged local advertisements are suppressed
(`bgptypes.ReconcileMeta`), and so are received routes whose final attributes
equal what the session was last sent ([update building](update-building.md),
"Shared ownership admission"). Fail-closed filter errors preserve held routes.
BGP's own hot-swapped `ExportPolicy` edits stage affected peers per transaction
(`recordPendingExportReconcile`). They enqueue those peers only on commit
(`CompleteExportReconcileTx`), and rollback discards them. Two edits stage no
peer, because `reconcileExportFinalKinds` settled them at apply
(`needsPostCommitExportReconcile`): a final-reject transition with no active
export filter, and a change of the learned final alone between policies that
run the same members (`Policy.SameMembers`), which is an IBGP peer gaining or
losing its export policy. A second pass over the latter would judge the whole
table again and send nothing. One peer is enqueued after a rollback too: a peer
whose policy accepted again inside the transaction while the store left out a
source whose import policy the same transaction changed (`oweExportReconcile`).
Only the end of a transaction with an ID enqueues that peer. A section reload ends
inside the transaction, before the import policy is decided.

The RS/RR pass rebuilds the peer's forwarding facts first when a definition notice
raised `exportGeneration` above them, because the notice does not. It then settles
what earlier policies judged
([what waits in the queue](forward-congestion-pool.md#a-change-of-the-export-policy-and-what-waits)).
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- needsPostCommitExportReconcile, oweExportReconcile, completeTx -->
<!-- test: internal/component/bgp/reactor/policy_reload_reconcile_test.go TestSectionReloadLeavesThePeersOfATransaction -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- forwardedExportGeneration -->
<!-- source: internal/component/bgp/filterapi/policy.go -- SameMembers -->
<!-- test: internal/component/bgp/reactor/policy_reload_reconcile_learned_final_test.go -- TestLearnedOnlyFinalChangeOwesNoPostCommitPass -->

The subscriber never takes the reactor lock `r.mu`. The emit can arrive from
the plugin's `config-apply` while a reload waits on `r.mu` as writer, behind a
reader of `r.mu` that waits on the same plugin's `filter-update`. A subscriber
queued on `r.mu` closes that cycle, and after `rpc.FilterUpdateTimeout` the
member's `on-error` rejects an unrelated route. The route refresh commands were
such readers until they released `r.mu` before they write ("The refresh commands
release the reactor lock before they write" below). The list does not depend on
that: it keeps the subscriber out of the cycle whatever reader is in it. The
reactor therefore keeps a published peer list,
`Reactor.peerList`, an atomic pointer to an immutable slice of every peer,
configured and dynamic, of every network instance. The default instance keeps
its peers in `r.peers` and a named one in `instanceBGPConfig.peers`. Every
production insert into such a map goes through `putPeerInInstanceLocked` and
every delete through `dropPeerInInstanceLocked`, each called
with `r.mu` held for writing, storing a fresh slice rather than changing the
old one (`New` stores the empty list). The subscriber loads `publishedPeers`,
locks each peer's own `p.mu` (`matchFilterDefinitionsChanged`), releases
`p.mu`, and then enqueues matching established peers under the leaf
`exportReconcile.mu`.

A peer added after the load starts with its watermark raised to the next
message id and has sent nothing, so it owes no raise. A peer removed after the
load is raised to no effect (Design decisions, 2026-11-30).
`TestPublishedPeerListEqualsPeerMap` compares the list with `r.peers` after
every mutation path, `TestPeerMapWritesGoThroughThePublishers` refuses a write
to the peer map of any instance elsewhere, and `TestFilterDefinitionEventTakesNoReactorLock`
recreates the cycle and requires the notice to return while a writer waits on
`r.mu`.

**The refresh commands release the reactor lock before they write.**
`sendRouteRefreshContext` (a ROUTE-REFRESH, a BoRR or an EoRR) and
`SoftClearPeer` hold `r.mu` while `chooseRefreshTargets` picks the peers, and
write to no session under it. A peer that does not read holds a write for up to
the write deadline. Under the lock, that one peer held up the first writer of
`r.mu`, which is a config reload or any session that comes up or goes down, and
behind that writer every reader. The sent callback of a bound refresh reads
`r.mu` on the sender's own goroutine (`notifyOneMessage`), so a writer queued
between the two reads left the sender waiting for itself with nothing to end the
wait.

The choice records each peer's session, state and negotiation, and every write
goes to that session. With the lock released the peer can be removed, or move to
its next session, before the write. The command then answers an error that the
captured session ended, refreshes the others, and sends the next session
nothing: that session negotiated for itself, and a ROUTE-REFRESH received while
it exchanges OPENs ends it (RFC 6608 Section 4).

The session alone does not name the connection. When the neighbor closes its
connection, nothing seals the session. The peer still holds it while the down is
announced, so the session takes the neighbor's next connection.
`Session.sendRouteRefresh` therefore reads the FSM state under the session's
write lock and writes only while the session is Established. A session enters
that state once, and is offered the next connection only after it left it, so
the state tells the two connections apart. The refresh commands, the drain of a
queued BoRR or EoRR, and the requests Ze makes of its own accord
(`requestRouteRefresh`) all write through it. A bound refresh makes the same
check in `sendUpdateCounted`, and a bound BoRR or EoRR makes it in
`sendBoundMarker`. `Session.SendRawMessage` makes none, because the raw
diagnostic command writes in any state.

**The reactor's stop releases the reactor lock before it waits.**
`Reactor.cleanup` stops the forward pool, then the plugin server when the
reactor owns it, with `r.mu` free. `signalStop` takes the lock to stop the
listeners, the signal handler and every peer, and copies what there is to wait
for. The wait itself, two seconds for everything together, holds no lock, and
`finishStop` takes it again for what is left. A session that ends reads the
reactor under `r.mu` (its delivery worker reads `messageReceiver`), so a stop
that waited under the lock kept that peer running until the two seconds were
spent, and reported the reactor stopped with the peer still there. The reactor
is sealed (`Reactor.stopping`) through the whole stop, so no listener opens and
no added peer starts while the lock is free. Its peers are sealed too
(`Peer.stopping`), also when the caller's canceled context ended the run and no
stop came first, so no peer keeps a connection accepted just before. A stop
that meets a stop under way notifies nobody: the first one decided whether the
peers get a Cease. A peer can still outlive the two seconds, because a session
behind a held write path waits its control budget, ten seconds at least. The
stop then logs one warning that names the peer, under
`doctor-bgp-session-dropped`.
<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor.stop, Reactor.cleanup, signalStop, finishStop -->
<!-- test: internal/component/bgp/reactor/reactor_shutdown_ownership_test.go TestReactorCleanupWaitsForPeersWithoutItsLock, TestReactorCleanupNamesThePeerItGaveUpOn, TestReactorCleanupSealsThePeersOfACanceledRun -->
<!-- test: internal/component/bgp/reactor/rfc4271_shutdown_notify_test.go TestReactorSecondStopDuringCleanupTellsNoPeer -->

**The state of a peer is written for the session it speaks of.** A teardown
closes its session's connection, so the peer can reach its next session before
the teardown returns. `teardownOf` and `teardownPeerAfterForwardPanic` therefore
move the peer to Connecting through `setConnectingOf`, which compares the
session and changes the state, its gauge and its health record under one hold of
`p.mu`, the lock a next session is published under. When the peer has left the
session, nothing is written.
<!-- source: internal/component/bgp/reactor/refresh_targets.go -- refreshTarget, chooseRefreshTargetsInInstance -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- sendRouteRefreshContextInInstance -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- SoftClearPeer -->
<!-- source: internal/component/bgp/reactor/peer_send.go -- sendRefreshMarker, sendQueuedRefreshMarker -->
<!-- source: internal/component/bgp/reactor/session_write.go -- sendRouteRefresh, sendUpdateCounted, SendRawMessage -->
<!-- source: internal/component/bgp/reactor/destination_marker.go -- sendBoundMarker, checkDestinationMarker -->
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- requestRouteRefresh -->
<!-- source: internal/component/bgp/reactor/peer.go -- setConnectingOf, teardownOf -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- teardownPeerAfterForwardPanic -->
<!-- test: internal/component/bgp/reactor/refresh_targets_test.go -- TestRefreshSendersLeaveTheReactorLockBeforeTheSocket, TestBoundRefreshSurvivesQueuedReactorWriter, TestRefreshCommandsNeverWriteToTheNextSession, TestRefreshCommandsReportAPeerThatLeft, TestRefreshCommandsNeverWriteToTheNextConnection, TestRefreshOfASessionNeverWritesToItsNextConnection, TestBoundRefreshRefusesASessionThatEndedAfterTheChoice, TestBoundMarkerNeverFollowsTheNextConnection -->
<!-- test: internal/component/bgp/reactor/peer_state_owner_test.go -- TestTeardownLeavesTheStateOfTheNextSession, TestForwardPanicTeardownWritesStateUnderTheSessionLock -->

The in-tree senders publish through `filterapi.DefinitionPublisher`, wired into
the config transaction by `filterapi.DefinitionTx`. Its first install, the
Stage 2 boot delivery, tells nothing, since no peer was judged by a definition
the plugin published. During `OnConfigApply`, `Publish` emits `phase: "apply"`
synchronously and records changed filters (with optional peer or group scope)
for `OnConfigCommitted`, where `Committed` emits `phase: "commit"`. During
`OnConfigRollback`, `RollbackWith` emits `phase: "rollback"` and clears the
pending commit notice. A refused notice puts the previous definitions back,
tells the same refs again with `phase: "rollback"`, and refuses the apply. When
that second notice fails too, the plugin answers `sdk.RunningConfigLost`, and
the refs stay owed to the repair install the transaction makes next.
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged, matchFilterDefinitionsChanged -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy, CompleteExportReconcileTx -->
<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor.peers, Reactor.peerList -->
<!-- source: internal/component/bgp/reactor/reactor_peer_list.go -- putPeerInInstanceLocked, dropPeerInInstanceLocked, publishPeersLocked, publishedPeers -->
<!-- source: internal/component/bgp/filterapi/definition_notice.go -- DefinitionPublisher.Publish, DefinitionPublisher.Committed, DefinitionTx -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.NamesExternalFilter -->

The engine holds nothing of its own for what a filter owes a route. When an export
chain rewrites a body, the members that declare `judges-final` run once more over it
(`runFinalJudges`), reading as raw the route as the chain received it and every field
from the rewritten body, so a member outside that set cannot undo them whichever way
it changed the route. Their answer holds only against such members: the pass runs the
judges in chain order, so a judge behind another can still undo it. A raw answer in
the pass is refused when the body differs from the chain's input, because it would
discard the rewrite. The field is separate from
`readvertise`, so a filter that asks for the stale rail is not run twice on every
rewritten forward. On that rail a lone member that judges and has nothing behind it
runs once. `llgr-egress` uses the pass
to put LLGR_STALE on a route RFC 9494 Section 4.3 binds, whether a member took it
off or the body never held it, and its LOCAL_PREF
zero and NO_EXPORT on one it sends to an internal neighbor without LLGR, which it
does only where `advertise-llgr-stale` is on: without the setting it withdraws the
route. LLGR_STALE on a route that arrives with it
does not depend on the pass: no import or export member can remove it, because
`bgp-gr` registers it as a preserved community. Without `bgp-gr` in the binary nothing
is registered and an operator's removal stands.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendStaleReadvertiseUnit, decideStaleReadvertise -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- staleChainFor, runStaleChain -->
<!-- source: internal/component/bgp/reactor/stale_readvertise_chain.go -- noteExportPolicyChangeLocked, noteExportWrite -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- egressGate -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runFinalJudges -->
<!-- source: internal/component/bgp/plugins/gr/gr_filter.go -- evaluateLLGREgress, lacksLLGRStale -->
<!-- source: internal/component/bgp/plugins/filter_community/handler.go -- isPreservedValue, keepPreservedValues, genericCommunityHandler -->
<!-- source: internal/component/bgp/reactor/filter_raw_preserve.go -- restorePreservedCommunities -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.SameDecisions -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdatePreFiltered, writeUpdateGated, writeUpdateBody -->
<!-- test: internal/component/bgp/reactor/session_write_prepolicy_test.go TestRawWriteDoesNotRaiseExportWatermark -->


Reload compares and replaces whole policies. An export-final change publishes
the new forwarding snapshot before reconciling the affected route kinds on the
existing session. The captured ordinary owner reoffers its current learned
selections and settles their final output receipts. When the local decision
changes, it also reoffers current local selections. It does not replay
optional receive-store candidates or losing received routes.
A learned-only rejection joins the selected stream and final writer, then
withdraws only recorded ordinary learned output. Local/API/static/default/plugin
origins are neither withdrawn nor resent by a learned-only transition.
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds -->
<!-- source: internal/component/bgp/reactor/policy_selected_retire.go -- retireOrdinaryLearned -->
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- reconcileSelectedExport -->

When the local disposition changes, rejection joins the writer: it waits for the
write in hand and for the forwards that the worker can write now, then withdraws
recorded advertisements at once. It does not wait for the forwards that a hold
keeps in the client's queue
([what becomes of them](forward-congestion-pool.md#a-change-of-the-export-policy-and-what-waits)).
Acceptance regenerates
configured static, default and plugin routes. Explicit RS/RR forwarding and
authorized Adj-RIB-In self-replay retain their legacy restoration path:
non-FlowSpec families replay retained received routes under the actual owner's
send permission, while FlowSpec reads currently authorized selecting-RIB paths.
Removing the last explicit export policy rejects on EBGP. On IBGP, ordinary
learned announcements require export policy while explicit local and role output
keep their default. Dynamic variable resolution retains the final.
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds, policyReplayOwner -->
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->

An API original retained by an opted-in selecting provider keeps its receipt.
A successful accountable sent entry retains its original export input for its
own held receipt. A rejected route of a direct API producer stays in the
direct-origin table, marked as withheld, and a change of the export policy offers
it again (`offerWithheldOrigins`), so its producer does not reannounce. A
policy-withdrawn route whose source remains live keeps a separate bounded
pending-desire record until restoration, source withdrawal, replacement, or
session retirement.
Import-final rejection preserves received withdrawal sections, and export-final
rejection preserves API withdrawals. Arbitrary filter-definition changes do not
generally re-evaluate existing routes.
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds, policyReplayOwner -->
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- reconcileSelectedExport -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- policyWithdrawals -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody -->

A plugin filter reads the route fields it declared, and the raw body when it
declares the `raw` read; the field shapes are "The Route Fields of
filter-update" in `docs/plugin-development/protocol.md`.

FlowSpec UPDATEs expose each destination prefix component to the same
prefix-list and inline prefix conditions a `statement` rule applies to unicast
(`prefix`, `ge`, and `le`). Other flow components are not judged. A FlowSpec
UPDATE with no destination is denied. Every destination in a multi-NLRI UPDATE
must pass: a rejected one rejects the whole UPDATE, because a drop cannot
rewrite a FlowSpec section. This operator policy is separate from the RIB's
mandatory FlowSpec-origin validation.

<!-- source: internal/component/bgp/policychain/statement.go -- runStatementMember, runStatementPerPrefix -->
<!-- source: internal/component/bgp/plugins/filter_prefix/condition.go -- compileBGPCondition -->

In-process `policy { statement }` rules compile `set`, `del`, `increment`, and
`decrement` operations once at config time, and the chain resolves numeric
arithmetic against the value the route carries, or, when the route carries
none, against the chain's base, which the chain compile reads from
`bgp { defaults { attribute { } } }`. A reload compiles chain and base
together, so a route never computes one config's modifier from another
config's base. The two leaves and their RFC reasoning are declared there, in
`ze-bgp-conf.yang`.

<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement -->
<!-- source: internal/component/bgp/policychain/apply.go -- Bases, Apply -->

Stage 1 stores a filter's declared `overrides` list, but no chain code reads it,
so a declared override removes nothing. To run a peer without a default member,
name that member `inactive:` in the peer's chain.
<!-- source: internal/component/plugin/registration.go -- FilterRegistration -->

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter containers -->
<!-- source: internal/component/bgp/config/redistribution.go -- canonicalizeFilterRefs -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy, NewPolicy, WithFilters, AcceptsAtEnd -->

#### The BGP route view

`internal/component/bgp/policyview` is the lazy view a BGP chain member reads
to answer its fields. `policychain` runs over it (`runLibraryChain`, below),
and a plugin filter is sent the `fields` its declared reads name, written from
the view (`policyview.AppendFields`). `statement` is the shipped filter type
with an in-process BGP evaluator (`policychain/register.go`).

- **One reader per field, registered from the BGP side.** The field names stay
  declared in the policy library (`internal/component/policy/register.go`);
  `policyview` registers how BGP reads each one, so the library learns no BGP
  type. The BGP import and export attachments carry exactly the fields the view
  reads: `bgpconfig`'s `init` registers them with
  `policy.MustRegisterDerivedAttachment`, which takes the carried set from the
  view's reader registry (`policyview.Fields`), so no second list exists to
  disagree. A filter there may set exactly the fields the chain's sets write:
  the settable set is `policychain.SettableFields`, every field a set kind
  writes except `prefix` and `family`, which a member narrows by reading
  them and never sets. Both sets are derived each time a chain is checked,
  never copied at registration, so a field an owner registers from its own
  `init` (the role or gr plugin, which `bgpconfig` does not import) is
  carried whatever order the packages initialize in.
- **Route metadata keys are fields of the same view.** Each key's owner
  registers it with `policyview.MustRegisterMetadata` and its type (a string,
  a uint8 or a bool); the reader reads the route's metadata map the session
  carries, and an absent key answers absent. A plugin filter's set of one
  lands in the map through `View.SetMetadata` once the member's sets fold, so
  a later member reads it and the received event carries it. Only the import
  session's map is writable (`Session.WithImportMetadata`): `bgp import`
  lets a filter set the metadata fields and `bgp export`, whose map every
  destination shares, does not.
- **An attribute a plugin owns is a field its owner registers.** A path
  attribute whose value is one four-octet number registers with
  `policyview.MustRegisterAttributeNumber`, naming its code and its owner
  plugin: `bgp-role` registers `otc` (code 35, RFC 9234 Section 5). The
  reader judges the length (a value that is not four octets is malformed),
  the writer writes a JSON number, and both BGP attachments let a filter
  set it, but the chain accepts the set only from a filter of the owner
  (`attributeNumbersSettable`). The set becomes one `AttrModSet` on the
  code, applied by the handler the owner registered with
  `filterapi.RegisterAttrModHandler`, and a later member reads the set
  value.
- **A forwarding treatment is a flag with an owner.** A filter at `bgp export`
  sets one for one destination, and the forward path applies it when it builds
  that destination's UPDATE. Nothing reads it back. Each registers with
  `policyview.MustRegisterTreatment` and names the one plugin whose filters may
  set it, or `TreatmentOwnerAnyFilter`. Any filter may set
  `preserve-opaque-attributes`. Only a filter of `bgp-gr` may set
  `attach-no-export`, registered with `MustRegisterCommunityTreatment` and
  NO_EXPORT (RFC 9494 Section 4.6), because it passes the neighbor's
  `community { send }`. The chain refuses the set of any other plugin
  (`applyExternalTreatment`), names the owner in the refusal, and the filter's
  `on-error` decides the route. The owner is matched by plugin name, which the
  operator assigns.
- **Session facts are fields of the same view.** `policyview` registers
  `peer-name`, `peer-group`, `peer-address`, `peer-owner`, `connection-id`, `local-as`, `peer-as`,
  `route-server-as`, `ibgp`, `rs-client` and `llgr-advertised` for the
  session's peer, and the `source-peer-*`, `source-ibgp`,
  `source-rs-client` and `source-llgr-advertised` facts of an exported
  route's source; `source-llgr-advertised` answers only for a route rebuilt
  from storage, the one export rail (the relay) that fills it. The reactor fills
  them from the `filterapi.PeerFilterInfo` it already builds:
  `policyview.ImportSession` on the received path, `policyview.ExportSession`
  on each export rail. A fact the session does not hold answers absent, never
  a zero, and a forked filter receives the facts it declared in `fields`, so
  both transports read one value. `peer-owner` is the original runtime Peer
  identity, serialized as an exact unsigned 64-bit integer. `connection-id` is
  the captured physical Session, with the same exact numeric Fields
  representation; unlike the stable owner it changes on reconnect. Configuration-only
  facts omit it. It is read-only and is not an insertion condition or authority
  to receive or send. `source-peer-owner` and `source-connection-id` are the same
  two identities of the session an exported route was received on, read-only in
  the same way. They still name that session after it ended. A route with no
  source, or on a rail that names none, omits both. Consumers of `ibgp` use the reactor's classification,
  including configured RFC 7705 migration sessions, rather than comparing ASNs.
- **Export authority belongs to one run.** The mandatory final argument of
  `ExportSession` supplies engine-derived authority independently of `SourceKnown`; missing source
  facts cannot stand for a local origin. `Session.UnconfiguredAccepts` reads
  this context for export and keeps import's session-only default. The kind
  is operational context rather than a filter field or writable metadata.
  `View.Reset` replaces it for the next route, and `View.Clear` releases the
  session context with the UPDATE.
- **Decoded on first read, borrowed, cached for the run.** A field's value
  points into the received bytes and is valid only during the synchronous
  chain run, because a received UPDATE lives in a reusable read buffer. A run
  reading only `prefix` decodes the NLRI and no attribute, and allocates
  nothing. The AS path is built once per run, however many members read
  `as-path` and `origin-as`.
- **Malformed fails the route.** Each reader checks its attribute against the
  RFC 7606 Section 7 shape, the second half of the ingress check. A malformed
  attribute answers an error wrapping `policyview.ErrMalformed`, never a zero
  value; an absent one answers a value whose `Present` is false. An UPDATE
  still in the two-octet AS form fails `as-path`, `origin-as` and `aggregator`,
  because the ingest collapse is what rewrites every received UPDATE to four
  octets.
- **One name per fact.** BGP carries `med`, not `metric`, so a `statement`
  instance with a `metric` condition is refused at `bgp import` and
  `bgp export`, and the refusal names `med` as the BGP field for that fact
  (`policy.MustRegisterFieldSynonym`). The same instance still loads at a
  Loc-RIB, redistribute or IGP attachment. `atomic-aggregate`, `aggregator`,
  `originator-id` and `cluster-list` are carried as well.

<!-- source: internal/component/bgp/policyview/view.go -- View, Reset, Clear, Read, Value -->
<!-- source: internal/component/bgp/policyview/session.go -- ImportSession, ExportSession, Session.IsExport, Session.ExportKind, Session.UnconfiguredAccepts -->
<!-- source: internal/component/bgp/policyview/readers.go -- readPrefix, readOriginAS, requireFourOctet, reconstructedPath -->
<!-- source: internal/component/bgp/policyview/register.go -- init -->
<!-- source: internal/component/bgp/policyview/treatment.go -- MustRegisterTreatment, MustRegisterCommunityTreatment, Treatment.SettableBy -->
<!-- source: internal/component/bgp/policychain/sets_treatment.go -- treatmentsSettable, applyExternalTreatment -->
<!-- source: internal/component/bgp/config/register.go -- init, the attachment carries and the reader check -->
<!-- source: internal/component/policy/fields.go -- MustRegisterFieldSynonym, synonymHint, MustRegisterDerivedAttachment, attachmentUse -->
<!-- source: internal/component/bgp/policyview/fields_json.go -- AppendFields -->

#### The in-process BGP chain

`internal/component/bgp/policychain` compiles and runs a BGP chain whose
members are filter types with an in-process BGP evaluator, over the view
above. The shipped one is `statement` (`compileBGPStatement`, `statement.go`): each
rule compiles its `when` conditions over `policychain.MatchConditions`, the BGP
set a condition's package adds its check to (`filter_prefix` adds
`prefix-list`), and a condition with no BGP check is refused naming it. A rule
also compiles its `set`, `del`, `increment`, and `decrement` blocks in process
and chooses one of four actions (`accept`, `deny`, `next`, `continue`), with
the statement `default` defaulting to `continue`. A statement whose rules read
`prefix` judges each prefix the UPDATE announces, in the body NLRI and
MP_REACH_NLRI, as a `policychain.MatchRoute`: when every prefix shares one
outcome, the single fast path allocates nothing and drops any denied entries
(`DropNLRI`); when prefixes diverge onto different attribute deltas,
`runLibraryChain` partitions and emits one rewritten UPDATE per distinct
outcome. When one prefix gets no verdict, because a filter behind the statement
failed and has `on-error reject`, the whole UPDATE fails and names that filter,
whatever the other prefixes got. The same holds for a pass over the rewritten
groups that a filter behind them cannot judge. A failure denies no route, so on
export nothing is withdrawn for it. A statement never judges a prefix the UPDATE withdraws (the body
Withdrawn Routes, MP_UNREACH_NLRI), on the whole-UPDATE run and on the
per-prefix run alike. The path attributes its rules read "apply to all
destinations carried in the NLRI field" (RFC 4271 Section 4.3), not to the
withdrawn ones, and the withdrawn routes "SHALL be removed from the
Adj-RIB-In" (RFC 4271 Section 9). So no rule counts, lists or drops a
withdrawal, an UPDATE that only withdraws passes the statement unjudged, and a
statement that refuses every announcement rejects the UPDATE, which the
reactor turns into the withdrawal of every route it names. A FlowSpec rule is judged
by its destination prefix (`nlrisplit.FlowSpecDestination`, shared with the text
projection): an absent destination, or a rejected one, rejects the whole UPDATE,
since a rule is never rewritten. A labeled-unicast entry is judged by the prefix
past its label stack, read in place to the bottom-of-stack bit by
`nlrisplit.LabeledPrefix`, the label walk the engine's prefix keys share
(RFC 8277 Section 2.3). Each compiler gets the chain's
`policy.InstanceResolver` (`registryResolver`), so a rule compiles the pure-data
list (`prefix-list`, `as-path-list`, `community-match`, `reject-asn`) it names
from instance config. Each condition's package also registers its decision line
(`policychain.MustAddMatchReporter`, `match_report.go`): the line its own filter
writes, on its logger and at its level, written once per member decision after
the walk, never in a display-only `Chain.Trace` run. A live run asks each
report's `Enabled` first and collects the judged prefixes only when some line is
on, so with every line off the walk allocates nothing. `compileLibraryChain`
compiles every BGP import and export chain that holds a member to the library
chain, plugin filters alone included. Each plugin filter is an external member
of that chain (below). A plugin filter that declares no reads is never sent the
route: Ze has no field to send it, so such a member fails every route under
`reject`, whatever on-error it declared (`judgeExternal`, `errExternalNoReads`).
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementPerPrefix, singlePrefixEntry, runStatementMultiPrefix -->
<!-- source: internal/component/bgp/policychain/statement_group.go -- RunGrouped, collectAnnouncedCIDREntries, buildWithdrawalOnlyGroup -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runPostPassAcrossGroups -->
<!-- test: internal/component/bgp/policychain/statement_group_failure_test.go TestRunGroupedFailureOutranksEveryOtherAnswer -->
<!-- test: internal/component/bgp/reactor/group_unanswered_test.go TestUnansweredPrefixWithdrawsNothing, TestUnansweredGroupFailsTheUpdate -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- enqueueFilteredIngress -->
<!-- test: internal/component/bgp/policychain/statement_withdrawn_test.go TestStatementJudgesNoWithdrawnPrefix, TestRunGroupedAndRunAgreeBesideWithdrawals -->

- **Wired at peer load and on both policy steps.** `bgpServesFilterType`
  admits a type with an evaluator (`policychain.HasEvaluator`) at `bgp import`
  and `bgp export`. After the refs are canonical, `compileLibraryChains`
  compiles each peer's and dynamic template's library members and records the
  chain on the policy (`filterapi.Policy.WithLibrary`). A dynamic template
  whose member names its filter through a variable (`ALLOW-$remote_as`)
  compiles no library at load: it is marked templated
  (`filterapi.Policy.WithTemplated`), and each member's chain is judged and
  compiled from its resolved names when it establishes or a reload swaps its
  template (`reactor` `resolveDynamicPolicy`, `filterapi.Policy.CompileResolved`).
  A resolved name the config does not define fails closed: the member's library
  rejects every route in that direction.
  `runIngressPolicyChainMeta` and `runEgressPolicyChainASN4ForPeer` then run it in
  process, with no API server, through `runLibraryChain`. Its view, sets and
  modification accumulator belong to one pooled run. Before that run returns
  to the pool, the view is cleared and the accumulator reset, so neither
  retains the previous route's buffers or changes. A reject keeps the
  RFC 8212 withdrawals rule, and a failed member drops the route.
- **Plugin filters join the chain.** A chain that names a library member
  and a plugin filter compiles both into one chain, in chain order
  (`policychain.Member`, `Plugin` set). The plugin member is sent, over
  `filter-update`, the fields it declared read through the same view, so it
  reads what earlier members set; its answer's `sets` fold through the same
  `Sets` methods an in-process member calls, so both produce the same bytes.
  A set it did not declare, a field the attachment does not let a filter set,
  a wrong action or value shape, and no plugin server each
  fail the route under its on-error (`policychain/external.go`). A plugin
  member that declared `raw` may answer a whole-body rewrite (D-4).
  Before it can end the run, `libraryCaller.CallFilter` validates and
  normalizes it through `decodeFilterRawOverride`, including the receive
  path's mandatory tunnel checks; `rawAnswer` pairs the UPDATE framing check
  through the shared wire parser. A failure belongs to that member, so its
  on-error decides, with the same failure identity, count and log as other
  member failures. A valid rewrite is terminal: `rawOutcome` ends the run,
  the chain's final still decides, and `runLibraryChain` sends `RunSets.Raw`
  in place of the body. A rewrite after an earlier member's set fails under
  on-error, because it was made from the received body and would discard that
  set (`rawAnswer`).
  The reactor reaches the plugin through `libraryCaller` over the same
  transport every plugin filter uses: the route joins the `filter-update` batch the
  plugin connection forms (`filterBatcher`), bounded by one
  `rpc.FilterUpdateTimeout`.

- **Checked by the library, compiled by BGP.** `policychain.Compile` refuses
  the chain with `policy.CheckChain`, exactly as `validateChainNames` does, then
  compiles each member with the evaluator its type registered
  (`policychain.MustRegisterEvaluator`). A type with no evaluator is refused by
  name, so the library never learns a BGP type.
- **Set fields, never a rewritten UPDATE.** A member answers pass or reject
  and the fields it changes as `policychain.Sets`: `local-preference` and `med`
  set, increment or decrement, `community` add and remove. The run folds them
  in chain order (a later set overrides an earlier increment; an increment adds
  to an earlier set). A member's `local-preference` or `med` resolves against
  what the view answers when it ran, and `Chain.Run` overlays the view with the
  result (`View.SetNumber`), so a later member reads the value an earlier one
  set. A member's community adds and removes overlay the view's COMMUNITY
  (`View.SetWire`, `Chain.overlayCommunity`) with the value the COMMUNITY
  handler writes for them: the current values no remove names, in order, then
  the adds. The value is built in one of two buffers `RunSets` alternates,
  kept across runs, so a chain that sets no community reads the wire bytes and
  allocates nothing. A later remove cancels an earlier member's add of the same
  value, because the handler removes from the route's own values only.
  `Sets.ApplyTo` writes the folded sets as `ModAccumulator`
  operations, so `buildModifiedPayload` stays the one apply engine.
  `Chain.Apply` reads the route's current LOCAL_PREF or MED from the view only
  for a field the sets change. Arithmetic on an absent attribute starts from
  the base in `bgp { defaults { attribute { } } }` (`parseAttributeBases`, each
  absent leaf at its YANG default). A decrement clamps at zero, and an
  increment clamps at 4294967295.
  ORIGIN and AIGP overlays keep their typed number beside their wire bytes
  (`View.SetWireNumber`), so later numeric reads and AIGP arithmetic use the
  preceding member's value without decoding the overlay again.
- **Named intents, resolved by the reactor.** A change that needs state no
  member holds is a named intent on `Sets` (`intents.go`):
  `PrependASPath` (the local AS, 1 to 32 copies over the whole chain),
  `RemovePrivateAS` (strip, or replace with the peer AS, at the AS_PATH width
  the payload carries), `DropNLRI` (an entry of the body NLRI, the Withdrawn
  Routes, MP_REACH_NLRI or MP_UNREACH_NLRI, named by its offset in the section
  bytes the view answers) and `StripFamily` (every section of one family, at
  most three). The AS-path pair writes `as-path`, a field set like any
  other: a member that did not declare it is refused, and the attachment must
  let a filter set it. `DropNLRI` and `StripFamily` change no field: each
  drops only what the member was shown, so a member may answer them when it
  reads `prefix` (the NLRI subset) or `family` (the strip), with no set
  declaration and at an attachment that lets no filter set either field
  (`intentsOfReads`, `externalIntentsOfReads`). A member that reads neither is
  refused like an undeclared set. A plugin
  filter in the chain answers the same intents as `filter-update` sets
  (`external_intents.go`): `applyPrefixIntent` maps the prefix it names, in
  the event's NLRI shape, to the offset of each entry carrying it in the body
  NLRI and MP_REACH_NLRI the view answered, walked with `wireu.CIDRCursor`,
  and calls `DropNLRI`, so both kinds of member produce the same bytes.
  `runLibraryChain` resolves them through one core each, never a copy:
  `prependASPathOps` and `removePrivateASOps`
  (`aspath_edit.go`), not applied toward an internal peer on export (RFC 4271
  Section 5.1.2); `nlriSectionOf`, `dropNLRI` and `recordNLRIRewrite`
  (`filter_nlri_delta.go`) over all four NLRI sections, walked with
  `wireu.CIDRCursor`. An offset that starts no
  entry, a drop from a section the UPDATE lacks, and a drop from a family
  whose NLRI is not a CIDR prefix drop the route, as do a drop from a
  section that does not parse and a strip over an MP_REACH_NLRI or
  MP_UNREACH_NLRI that does not parse: such an attribute names no family, so
  any strip may name it, and `nlriSectionOf` answers its parse error rather
  than an absent section. A stripped section is
  rewritten empty, which drops an MP attribute whole and leaves every other
  family's attribute in place. `bgp-filter-family` answers its remove action
  with this intent (`judgeFamily`), and rejects the UPDATE itself when the
  family is all it carries (`carriesOnlyFamily`), because the strip would
  leave an UPDATE with no NLRI. The prepend joins the path's
  leading AS_SEQUENCE while it has room for 255 AS numbers, and opens a new
  AS_SEQUENCE in front of an AS_SET, an empty path or a full sequence
  (`aspathHandler`, RFC 4271 Section 5.1.2), on both paths. A later member
  that reads `as-path` reads the received path, not the prepended one: the
  prepend is an intent the wire rebuild applies. A later member that reads
  `prefix` after a `DropNLRI` reads the subset the drop left:
  `overlayPrefix` rebuilds the body NLRI and the MP_REACH_NLRI value less the
  drops into two alternating `RunSets` buffers per section, with the same
  `wireu.DropCIDREntries` walk the reactor applies, and an MP_REACH_NLRI left
  with no NLRI reads as absent, as the reactor drops it. A later member's
  offsets name the subset, and the chain folds each at its entry's offset in
  the received section, where the reactor counts. A drop at an offset that
  starts no entry of either section, from an MP_REACH_NLRI the UPDATE lacks or
  of a family whose NLRI is not a CIDR prefix fails the member under its
  on-error. A later member that reads `prefix` after a `StripFamily` reads
  none of that family: the overlay empties the body NLRI for IPv4 unicast and
  reads the MP_REACH_NLRI of the stripped family as absent, as the reactor
  removes the family's sections whatever the drops name. A later drop from a
  stripped section names no entry, so it fails the member. The overlay sets
  the view's NLRI sections (`View.SetNLRI`), from which `family` and
  `next-hop` are answered too, so a later member that reads `family` after a
  drop or a strip reads no family whose NLRI are gone, and reads `next-hop`
  without the next hop of an MP_REACH_NLRI that left. `next-hop` keeps the
  NEXT_HOP attribute, which no NLRI change removes. A field a member read earlier in the run is answered again
  from the overlay without decoding NEXT_HOP a second time. A chain that drops
  and strips nothing reads the wire and allocates nothing.
  AS_PATH private-AS removal validates and sizes the wire result before
  writing retained ASNs or replacements into the existing value scratch.
  It preserves segment boundaries and the negotiated ASN width without
  constructing a parsed AS_PATH object; an unchanged path records no edit.
  <!-- source: internal/component/bgp/reactor/aspath_edit.go -- rewriteASPathRemovePrivate -->
- **A failed member applies its on-error.** A read that answers an error (a
  malformed attribute, `policyview.ErrMalformed`) and a write to a field the
  member did not declare (`policy.InstanceSets`) each fail the route under the
  member's on-error, counted (`Chain.Refused`) and handed to the caller
  (`RunSets.Failures`), which logs it once at Warn naming the peer whose route
  failed: the chain does not know the session. Fail-closed rejects
  the route as a failure rather than a policy decision; fail-open passes it on
  with none of that member's sets. This includes a failure after an earlier
  overlay succeeded or while the sets fold: the view journals only replaced
  cache slots and shared NLRI state, and the run restores its scalar attribute
  bytes, alternating-buffer positions and received-prefix state on refusal.
  Failed candidates use the inactive buffers again, never the bytes an accepted
  member still exposes. Folding checks every bounded community list and named
  intent before changing the accumulated sets; metadata is written only after
  the whole member succeeds. A member whose evaluation panics fails the
  same way: `judgeMember` recovers the panic on the judging goroutine, logs it
  with its stack, and answers it as the member's failure, so a defect in one
  evaluator never takes a session or forward worker down. An external member
  that panics (in the code that reads its reply) fails closed.
- **A display-only run for show policy test.** `Chain.Trace` judges a route
  as `Chain.Run` does and hands a recorder each member's step (pass with the
  member's resolved sets, reject, fail-closed or fail-open with the error),
  while a failure is neither counted in `Chain.Refused` nor logged.
  `PolicyDryRun` runs a library chain through `runLibraryChain` in that mode
  (`traceLibraryChain`), so the dry-run's decision, final and rewritten
  UPDATE are the live path's, and `Sets.AppendText` renders a member's sets
  for its trace entry: a display, never a transport (D-11). AIGP's resolved
  text uses its full eight-octet metric, while an unresolved increment or
  decrement keeps its action text. The UPDATE
  before and after the chain, and each entry's rewrite, are shown by
  `routeDisplay` (`policy_dryrun_display.go`), read from the wire UPDATE and
  never sent to a filter. A policy with plugin filters and no library chain
  fails closed in the dry-run as on the session (`traceUncompiledChain`). Each entry's
  text-after is the UPDATE as rewritten up to that member:
  `MemberTrace.Apply` writes the sets folded so far, and
  `libraryTraceText` rebuilds them through `rewriteLibrary`, the builder
  `runLibraryChain` takes for the route. A single-filter override runs the
  one member through `Chain.Only` under the policy's final, with all of the
  compiled attribute readers and a fresh refusal counter. The run's session
  is the one the live step builds (`dryRunSession`): on import the peer's
  session facts with a fresh writable metadata map, on export the
  destination's facts with no source peer, since a pasted UPDATE came from
  none. Export also has a read-only simulated route kind: `learned` by
  default or an explicit `local`. A resolved explicit dissemination role
  keeps its existing default for either simulation. The empty-chain final,
  compiled chain and withdrawal preservation all read that same session.
  This context never reaches a live route writer. A member reading `peer-name`
  or setting a metadata field answers in the dry-run what it answers on the
  session.
- **Allocation-free per route.** The compiled chain is immutable and shared;
  each goroutine brings one view and one `policychain.RunSets`, reused across
  runs, and neither escapes the synchronous run.

<!-- source: internal/component/bgp/policychain/chain.go -- Compile, Chain.Run, MustRegisterEvaluator, refuseUndeclared, overlayNumeric, overlayCommunity -->
<!-- source: internal/component/bgp/reactor/policy_dryrun.go -- dryRunSession -->
<!-- source: internal/component/bgp/policychain/match.go -- MatchConditions, MatchRoute -->
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember, runStatementDirect -->
<!-- source: internal/component/bgp/policyview/view.go -- View.SetNumber, View.SetWire, View.SetNLRI, View.AddPath -->
<!-- source: internal/component/bgp/policychain/prefix_overlay.go -- overlayPrefix, receivedDrops -->
<!-- source: internal/component/bgp/policychain/trace.go -- Chain.Trace, Chain.Only, MemberTrace.Apply, Sets.AppendText -->
<!-- source: internal/component/bgp/reactor/policy_dryrun_library.go -- traceLibraryChain, libraryTraceText -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- rewriteLibrary -->
<!-- source: internal/component/bgp/wireu/nlri_cidr.go -- CIDRCursor, DropCIDREntries -->
<!-- source: internal/component/bgp/policychain/intents.go -- PrependASPath, RemovePrivateAS, DropNLRI, StripFamily -->
<!-- source: internal/component/bgp/reactor/aspath_edit.go -- prependASPathOps, removePrivateASOps -->
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- aspathHandler -->
<!-- source: internal/component/bgp/reactor/filter_nlri_delta.go -- nlriSectionOf, recordNLRIRewrite, dropNLRI -->
<!-- source: internal/component/bgp/policychain/sets.go -- Sets, numericSet.resolve, Sets.ApplyTo -->
<!-- source: internal/component/bgp/policychain/apply.go -- Bases, Chain.Apply -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, libraryASPathOps, libraryNLRIOps -->
<!-- source: internal/component/bgp/config/library_chains.go -- compileLibraryChains, compileLibraryChain, parseAttributeBases -->
<!-- source: internal/component/bgp/policychain/external.go -- judgeExternal, errExternalNoReads -->
<!-- source: internal/component/bgp/policychain/external.go -- judgeExternal, applyExternalSets -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- libraryCaller -->
<!-- source: internal/component/policy/fields.go -- InstanceSets -->

---

## 10. What Gets Eliminated

> **Note:** These are planned refactorings.

| Current Type | Status | Action |
|--------------|--------|--------|
| `message.Update` | Keep | Share parsing with WireUpdate via `wire.UpdateSections` (see `plan/spec-update-shared-parsing.md`) |
| `rib.Route` with parsed attrs | Refactor | `RouteEntry` with pool refs |
| `plugin/rib.Route` (strings) | Remove | Use core RIB |
| `plugin/rr.Route` | Remove | Use core RIB |
| `RouteSpec`, `FlowSpecRoute`, etc. | Keep | Parsing intermediates (not stored) |
| `attribute.AttributesWire` | Keep | Read/iterate received wire bytes (zero-copy, lazy parsing) |
| `attribute.Builder` | Keep | Construct new attribute wire bytes for outgoing UPDATEs |

---

## 11. TCP Socket Tuning

Ze applies three optimizations to all production BGP TCP connections in `connectionEstablished()`:
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectionEstablished -->

| Setting | Value | Rationale |
|---------|-------|-----------|
| `TCP_NODELAY` | enabled | BGP messages are application-framed and flushed explicitly via `bufio.Writer`. Nagle's algorithm only adds latency (up to 40ms) with no benefit since messages are never partial writes. |
| `IP_TOS` (IPv4) | `0xC0` (DSCP CS6) | RFC 4271 Appendix E says the connection SHOULD be opened with bits 0-2 of the DSCP field set to 110. CS6 (Internet Control) causes network devices with QoS policies to prioritize BGP keepalives and updates over regular data traffic, reducing hold timer expiry risk under congestion. |
| `IPV6_TCLASS` (IPv6) | `0xC0` (DSCP CS6) | Same as above, for IPv6 peers. |

### Receive admission and backpressure

The public `Session.Pause`/`Resume` pair owns one idempotent read-backpressure
claim. Transactional changes use `PauseAdmission` on the captured session:
its receipt excludes semantic processing before policy evaluation and
publication, composes with public backpressure and other receipts, and does not
interrupt partial reads or discard the bounded coalesced batch. It is not a
receipt for asynchronous downstream application. The caller reserves abort time
from the live HoldTimer budget and MUST explicitly release after compensation or
finalization; no timer is suspended and no replacement session is resumed.
See [peer lifecycle](behavior/peer-lifecycle.md#captured-session-admission-stops)
for the ownership and deadline contract.
<!-- source: internal/component/bgp/reactor/session_flow.go -- Pause, Resume, PauseAdmission, AdmissionReceipt.Release -->

### Graceful TCP Close (Half-Close)

When closing a BGP connection, ze uses TCP half-close (`CloseWrite`) before `Close`. This sends a FIN instead of RST, ensuring the remote peer can read any pending NOTIFICATION message before the connection is fully torn down. A plain `Close()` sends RST when unread data is in the receive buffer, which can cause the remote kernel to discard outbound data before the application reads it.
<!-- source: internal/component/bgp/reactor/session_connection.go -- closeConn -->

The lock order of a session is the write path (`writeMu`), then `s.mu`. A writer holds the path for as long as its socket or a plugin takes, and its sent callback takes the reactor lock and the peer lock. So no function waits for the path while it holds `s.mu`: one that needs both, such as the installation of a connection or the publication of the negotiated capabilities, waits for the path first. `s.mu` is held for a read or a publication and never across a wait, so a holder of the reactor lock may take it.
<!-- source: internal/component/bgp/reactor/session.go -- Session (lock hierarchy), setSendCtxID -->
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectionEstablished -->
<!-- source: internal/component/bgp/reactor/session_negotiate.go -- publishNegotiation -->
<!-- test: internal/component/bgp/reactor/session_lock_order_test.go TestWaitForTheWritePathHoldsNoSessionLock, TestWriterCallbackWantingTheReactorLockFinishes -->

Every close of a session connection runs one routine, `closeConnWithin`, and no close waits on a writer that the close itself would unblock. A writer blocked in a socket write holds the session's write path, and closing the socket is what ends that write, so the routine never waits for the path longer than a stated bound.

| Step | What the routine does |
|------|-----------------------|
| 1 | Stops the Send Hold Timer |
| 2 | Reads the connection under `s.mu` and releases `s.mu`. No connection is nothing to do. One another close already claimed is nothing to close or report: this close waits for the claimant to finish, at most 2.2 seconds (the claimant's one-second flush, its 100ms drain and its one-second wait to clear the fields, plus 100ms of slack), and clears the fields if the claimant could not. A close that leaves here, or at the lost claim of step 4, holding the mark of a NOTIFICATION that found the path held, logs that no NOTIFICATION was sent when no close of the session reported a held path: the claimant did not hold the mark. It waits on the claim, never on the write path: two closes that both probed the path could each find it taken by the other's probe and both leave the fields set. The close is idempotent per connection, and a close that returned means the connection is no longer installed, except behind a writer that waits on a plugin (step 5). It never seals the session, because an unsealed `Session` takes a second connection |
| 3 | Waits for the write path with no session lock held: one second when a hold timer or a Send Hold Timer expiry ended the session and for the read task's panic guard, the control budget for every other close. It does not wait at all when the NOTIFICATION sent just before already found the path held, so a caller that holds `openMu` waits once behind a writer that was already stuck when the NOTIFICATION asked for the path |
| 4, path free | Claims the socket under the path, so that the other closes are let go on every way out, a panic in the flush included, then flushes what `bufio.Writer` holds with a one-second budget -> `CloseWrite` (FIN) -> drains unread data (100ms deadline) -> `Close`. The peer reads a NOTIFICATION that was written |
| 4, path held | Claims the socket, logs at ERROR and raises the event `doctor-bgp-write-path-held`, expires the socket's write deadline, which fails a write blocked in the kernel, and closes the socket (`dropConn`). Nothing is flushed. When a NOTIFICATION was due, none was sent, and the line says so |
| 4, claim taken | Another close of the same connection claimed the socket while this one waited: it dropped it, or it holds the path for its own flush and drain. This close closes nothing and reports no held path, and leaves as in step 2, so one connection gives one ERROR line and one event however many closes meet the held path, and a close in its final flush is never reported as a stuck writer |
| 5 | Clears the connection fields under `s.mu` and the write path, taking the path under `s.mu` only when it is free. When it is held, the routine waits one second for it with no lock held and tries once more: a writer blocked on the closed socket has failed by then. A writer that waits on a plugin outlasts it, and the fields then stay set, naming a closed socket |
<!-- source: internal/component/bgp/reactor/session_connection.go -- closeConnWithin, closeWait, closeFlushed, dropConn, clearClosedConn, clearClosedConnWithin, awaitClaimedClose, closeClaimWait, claimSocket, claimSocketWithPath, claimSocketForDrop, reportWritePathHeld, reportUnsentNotification -->
<!-- source: internal/component/bgp/reactor/session_write.go -- sendNotificationWithin, tryNotificationWithin -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestSecondCloseWaitsForTheClaimant -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestBusyNotificationBehindAnotherCloseIsLoggedOnce -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestTwoClosesBehindHeldPathReportOnce -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestCloseBehindAGracefulCloseReportsNothing -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestCloseFlushIsBounded -->

A NOTIFICATION that found the write path held is logged once, by the close that follows it: the sender logs nothing for a busy path, and the close's ERROR line is the record that the peer was not told. That close writes the line whether it closes the socket itself or finds that another close of the connection has it.
<!-- source: internal/component/bgp/reactor/session.go -- logNotifyOutcome -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestBusyNotificationIsLoggedOnceByTheClose -->

A teardown that lands during a held run of messages (the initial sync's config routes and End-of-RIB) does not wait the run out. The teardown seals the session before it asks for the write path, a sealed session refuses every later UPDATE of the run with nothing written, and the run gives the path back after the message in flight. The teardown's NOTIFICATION then reaches a peer that reads.
<!-- source: internal/component/bgp/reactor/session_write.go -- sendUpdateHeld, writeUpdateGated -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestTeardownDuringHeldRunDeliversCease -->

A writer that holds the write path while it waits on a plugin, not on the socket, is not woken by the close. The socket closes and `Session.Run` returns, but the peer's session-end path joins work that waits on that writer, so the peer connects again only when the plugin takes its events or stops. The fix on the `doctor-bgp-write-path-held` event names that case: when the peer reads normally, it sends the operator to `ze show doctor` for a plugin that stopped, crashed or is slow to take events, the plugin states the doctor has a row for. A plugin that still holds one event batch has no row until that batch ends.
<!-- source: internal/component/bgp/reactor/session_connection.go -- writePathHeldFix -->
<!-- test: internal/component/bgp/reactor/session_close_test.go TestTwoClosesBehindHeldPathReportOnce -->

Session teardown records its initiating close reason before attempting a
NOTIFICATION. This applies to Hold and Send Hold expiry, collision resolution,
administrative or automatic teardown, and import-policy teardown. If that
notification's write or flush fails, writer retirement still seals the writer
and closes the transport, but `Session.Run` must not mistake the failed delivery
for the cause of the teardown. The close reason is first-wins: an earlier
recorded failure remains authoritative.

An administrative or automatic teardown also records its FSM stop event before
the NOTIFICATION, and delivers it after the close. The close holds no session
lock, and the event runs the peer's leave arm, which can wait for the session's
buffered UPDATEs to publish, so the socket never waits behind it. The read loop
(on the peer's own close) or the peer's session end (once `Session.Run`
returned) can therefore reach the FSM first: each delivers the recorded stop
event in place of Event 18 (`Session.endEvent`), and the teardown's own
delivery then finds Idle. The session leaves Established by the stop that ended
it, whichever goroutine tells the FSM.
<!-- source: internal/component/bgp/reactor/session_connection.go -- setCloseReason, CloseWithNotification, teardown, teardownSession, beginTeardown, endTeardown, endEvent -->
<!-- source: internal/component/bgp/reactor/session_read.go -- handleConnectionCloseLocked -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- sessionDown -->
<!-- source: internal/component/bgp/reactor/session.go -- OnHoldTimerExpires callback, Run -->
<!-- source: internal/component/bgp/reactor/session_write.go -- sendHoldTimerExpired, retireWrite -->
<!-- source: internal/component/bgp/reactor/session_read.go -- processMessage -->

### Send Hold Timer (RFC 9687)

Ze implements the Send Hold Timer to detect when the local side cannot send data to a peer (e.g., the peer's TCP window is full). The timer starts when the session reaches Established and is reset on every successful write. On expiry, ze tries to send NOTIFICATION code 8 (Send Hold Timer Expired) for no longer than one second, and closes the connection whether or not it was sent: RFC 9687 Section 5 makes the NOTIFICATION a MAY and the close a MUST. A writer is stuck by definition when this timer fires, and it usually holds the session's write path. The NOTIFICATION then finds the path held and is not sent, and the close fails that writer's socket write and closes the socket without waiting for the path again (see "Graceful TCP Close" above).
<!-- source: internal/component/bgp/reactor/session_write.go -- sendHoldTimerExpired, resetSendHoldTimer -->
<!-- source: internal/component/bgp/reactor/session.go -- logNotifyErrWithin -->

Duration: the greater of 8 minutes and twice the negotiated hold time (RFC 9687 Section 6), or the per-peer `send-hold-time` when it is set. Ze computes the duration once, when it arms the timer, and every later write reuses it without taking a lock. A reload that changes `send-hold-time` restarts the session, so a running session never changes its duration. RFC 9687 Section 4.4 requires a configured value to be greater than the hold time, and `parsePeerFromTree` refuses a pairing that is not. It also refuses a non-zero value below 480 seconds, which is Ze's own limit and not the RFC's.

The timer is stopped, not armed, when the negotiated hold time is zero. RFC 4271 Section 4.2 permits that hold time and it stops KEEPALIVEs in both directions, so an idle session writes nothing at all and an armed Send Hold Timer would drop a session that is behaving as configured (RFC 9687 Section 4.3).
<!-- source: internal/component/bgp/reactor/session_write.go -- startSendHoldTimer, sendHoldDuration -->

### Write Deadline

Every writer of a session socket takes the session's write path through one acquisition, and the acquisition arms a write budget: the socket's write deadline is set once the path is held, so the whole budget is spent on the write and none on the wait. Releasing the path clears the deadline, so one writer's budget never reaches the next. A writer cannot forget the bound, because it belongs to the path.
<!-- source: internal/component/bgp/reactor/session_write_mutex.go -- acquireWrite, acquireWriteContext, acquireWriteWithin, tryAcquireWrite, armWriteDeadline -->
<!-- source: internal/component/bgp/reactor/session_write.go -- releaseWrites -->

| Writer | Wait for the write path | Budget of the write |
|--------|-------------------------|---------------------|
| UPDATE, raw message and ROUTE-REFRESH writers, forward pool batches included | until it is free | the session budget: 30 seconds, set by `ze.fwd.write.deadline` |
| A ROUTE-REFRESH for a process that was started again | one second at most, and all of them together no longer than half of what the restart has left; a busy path leaves the request unsent and reported | the session budget |
| A request-scoped write (an API route batch) | until it is free or the request ends | the earlier of the request's deadline and the session budget; a canceled request expires the deadline at once |
| KEEPALIVE, OPEN, NOTIFICATION | no longer than the control budget | the control budget: a third of the hold time, held between 10 and 30 seconds; one second for the NOTIFICATION of a hold timer or Send Hold Timer expiry and of the read task's panic guard |
| A route-server fast-path write | none: a busy path sends the UPDATE to the destination's forward worker | the session budget, armed once per destination per batch and left standing |
| The deferred flush of route-server fast-path writes | none: a busy path hands the flush to the destination's forward worker | the session budget |
| A held run of messages (the initial sync's config routes and End-of-RIB) | until it is free, once for the run | the session budget, armed again for each message |
<!-- source: internal/component/bgp/reactor/session_write.go -- sendUpdateCounted, requestWriteDeadline, writeMessageWithin, controlWriteDeadline, flushFwdDirty, holdWrites, sendUpdateHeld -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, fwdWriteDeadlineDefault, fwdWriteDeadline -->
<!-- source: internal/component/bgp/reactor/register_process_replacement.go -- refreshWaitMax, refreshWaitEnd -->

When a write passes its budget it fails, and the writer retires the session: the connection is sealed and closed, the error reaches `Session.Run`, and the peer reconnects. The budget bounds one write and its flush, never a run of them, so a long initial sync to a peer that keeps reading is not cut.
<!-- source: internal/component/bgp/reactor/session_write.go -- flushWrites, retireWrite -->

Every failed write ends in `retireWrite`, and that is the one place a budget expiry is told apart from any other failure: the error is a deadline error, the holder armed a budget, and that budget's deadline has passed. A canceled request expires the socket's deadline early to end its own write, so a deadline error alone is no expiry. Nor is a write that met its request's own deadline: the acquisition records, where it arms the deadline, whether the bound is the session budget or a request deadline earlier than it, and only the session budget's expiry is reported. The request answers `context.DeadlineExceeded` and gives up the connection, which may hold a partial frame. The deferred flush of the fast path adds no line of its own for an expiry. An expiry records `ErrWriteBudgetExpired` as the session's close reason, with the budget and the write's own error. When that reason wins (the first close reason does), the session reports it once, under `writeMu`: one WARN line with the peer, the budget, a fix and the code `doctor-bgp-peer-not-reading`, the same problem as an error event on the report bus, and the peer's last-error record (`plugin.CloseCauseWriteBudget`, shown by `show bgp peer` until a later NOTIFICATION replaces it). The session end then raises no `doctor-bgp-session-dropped` event for that close. When another close recorded its reason first, that close reports itself and the expiry is not reported.
<!-- source: internal/component/bgp/reactor/session_write_budget.go -- recordWriteFailure, writeBudgetPassed, reportWriteBudgetExpiry, ErrWriteBudgetExpired -->
<!-- source: internal/component/bgp/reactor/session_write_mutex.go -- armWriteDeadline, acquireWriteContext -->
<!-- test: internal/component/bgp/reactor/session_write_budget_report_test.go TestRequestDeadlineIsNotABudgetExpiry -->
<!-- test: internal/component/bgp/reactor/session_write_budget_report_test.go TestWriteBoundRecordsWhoseItIs -->
<!-- test: internal/component/bgp/reactor/session_write_budget_report_test.go TestBudgetExpiryInForwardFlushLogsOnce -->
<!-- test: internal/component/bgp/reactor/session_write_budget_report_test.go TestWriteBudgetExpiryReachesPeerInfo -->
<!-- source: internal/component/bgp/reactor/peer_close.go -- sessionDroppedOwed -->
<!-- source: internal/component/bgp/reactor/peer_stats.go -- recordWriteBudgetClose -->
<!-- source: internal/component/bgp/reactor/register_diagnostic.go -- init -->

A control message that finds the write path held for its whole budget is not sent and the session is not retired for it: a KEEPALIVE timer that fires behind a stuck writer gives up, and a NOTIFICATION sender is told nothing was sent. The close that follows that NOTIFICATION does not wait for the path again: it interrupts the writer and closes the socket.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeMessageWithin, errWritePathBusy -->

The route-server fast path is the one writer that does not pay for a budget on every acquisition. It writes to a destination under a non-waiting take of the write path, on the source peer's read goroutine, and a batch that overflows the destination's write buffer reaches the socket there, so the write is bounded like any other. The budget is armed when a destination first receives a write in a batch, and the fast path's release leaves it standing where every other release clears it: the later writes of the batch to that destination find it armed and set no deadline. Two things make the fast path arm again. Another writer held the destination's write path in between, and its release cleared the deadline and the mark that says one is armed. Or a sixteenth of the standing budget has passed: a batch has no bound in time, because its source can stop in the middle of a message or send for minutes, and a deadline armed once for all of it would fail the write of a destination that reads every octet. So a fast-path write that reaches the socket has between fifteen sixteenths of the session budget and all of it.

A standing budget is cleared by the next release of that destination's write path: the batch's deferred flush, the forward worker that took the flush over, or any other writer. It binds none of them, because each arms its own budget before it writes. A batch that ends with no flush of a destination (the flush met a held path and no worker could take it, or the source's session ended) leaves the deadline on a socket nobody is writing to, and the next fast-path write reads its age before it trusts it. A fast-path write that outlasts its budget retires the destination and is reported as `doctor-bgp-peer-not-reading`, like any other write, and the source's read loop goes on to its other destinations.
<!-- source: internal/component/bgp/reactor/forward_rs_direct.go -- tryDirectWriteNoFlush -->
<!-- source: internal/component/bgp/reactor/session_write_mutex.go -- armFastPathBudget, releaseFastPathWrites, fastPathBudgetShare -->
<!-- source: internal/component/bgp/reactor/session_write.go -- flushFwdDirty, releaseWrites -->
<!-- test: internal/component/bgp/reactor/forward_rs_direct_wedge_test.go TestFastPathStalledDestinationDoesNotStallSource -->
<!-- test: internal/component/bgp/reactor/forward_rs_direct_wedge_test.go TestFastPathArmsOncePerBatch -->
<!-- test: internal/component/bgp/reactor/forward_rs_direct_wedge_test.go TestFastPathRenewsAnAgedBudget -->
<!-- test: internal/component/bgp/reactor/forward_rs_direct_wedge_test.go TestFastPathBudgetDoesNotLeak -->

Refusals written to a raw connection with no Session writer carry a 30-second
write deadline of their own. Capacity admission refusal sends Cease / Connection
Rejected (6/5); a collision loser sends Cease / Connection Collision (6/7).
A connection to a peer held down, by the operator or after a prefix-limit
teardown, is refused with Cease / Connection Rejected too. When a Session already
owns that connection, as the winner of a collision does, the refusal goes through
that Session, so the socket keeps one writer (`refuseHeldInbound`).
A connection that no peer answers, or that its peer refuses before a Session
takes it, gets the same message, except the ones that
`docs/architecture/behavior/peer-lifecycle.md`, "What a refused connection tells
the neighbor", lists (`refuseInbound`).
<!-- source: internal/component/bgp/reactor/inbound_refusal_diagnostic.go -- refuseInbound, inboundOutcome.tellsNeighbor -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- rejectConnectionAdmissionWithSettings, rejectPendingConnection, rejectConnectionCollision -->
<!-- source: internal/component/bgp/reactor/peer_admin.go -- refuseHeldInbound, rejectInboundConnection -->

---

## 12. Connection Modes

Each peer has a `connection` setting controlling TCP establishment:
<!-- source: internal/component/bgp/reactor/peer_settings.go -- ConnectionMode -->

| Mode | Behavior |
|------|----------|
| `active` | Dial out only. Does not accept inbound connections. |
| `passive` | Accept inbound only. Does not dial out. RFC 4271 S8.1.1 PassiveTcpEstablishment. |
| `both` (default) | Dial out and accept inbound on the peer's local listener. Each admitted connection exchanges OPEN through its own Session. Collision detection (RFC 4271 S6.8) selects the connection. |

Connection collision detection follows RFC 4271 S6.8: when both sides connect
simultaneously, the peer with the higher BGP ID keeps its outgoing connection.
An admitted incoming Session validates OPEN before it can displace an incumbent.
If that incumbent is in OpenConfirm, its known BGP Identifier decides the
comparison. A winning candidate retains its original Session through adoption.
An Established incumbent keeps its connection. Admission remains bounded to one
pending candidate.
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- acceptOrReject -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision, resolveIncoming -->

---

## 13. DNS Resolution

Ze includes a built-in DNS resolver component (`internal/component/resolve/dns/`) that provides cached
DNS queries to all Ze components. It is cross-cutting infrastructure, not a plugin.

| Concept | Description |
|---------|-------------|
| **Library** | `github.com/miekg/dns` (the library CoreDNS is built on) |
| **Cache** | O(1) LRU using `container/list`, struct keys, mutex-protected |
| **TTL** | Respects response TTL, caps at configured max, honors TTL=0 (RFC 1035: do not cache) |
| **Config** | YANG under `system/name-server` (servers) and `system/dns` (timeout, cache-size, cache-ttl, resolv-conf-path) |
| **Servers** | An ordered list, asked in turn: a server that gives no answer passes the query to the next. An empty list fails closed with `no DNS server configured` |
| **Server source** | The router's selection in `system.Resolvers`: configured `name-server` first, else the learned records (DHCPv4, DHCPv6, PPPoE IPCP, RA RDNSS). The hub's `newResolvers` watches it and calls `SetServers` on each change. Ze itself never reads or uses `resolv.conf` on any platform; `resolv-conf-path` is an opt-in output writer for other programs off the appliance |
| **Selection rule** | `internal/core/dnssource`: the record shape, the source classes and `Select`, shared by every consumer of resolver addresses. The registry publishes each change as the `system-dns` `snapshot` event |
| **Concurrency** | Thread-safe. Server list swapped atomically (a query in flight keeps the list it started with), mutex on cache |

The resolver exposes `Resolve(name, qtype)` and convenience methods (`ResolveA`, `ResolveTXT`,
`ResolvePTR`, etc.). Consumers receive a `*dns.Resolver` instance; they never import miekg/dns
directly. NXDOMAIN returns empty results (not an error) and is not cached.

<!-- source: internal/component/resolve/dns/resolver.go -- Resolver type, NewResolver, Resolve -->
<!-- source: internal/component/config/system/resolv.go -- Resolvers, routerDefault, Watch, PublishOn -->
<!-- source: internal/core/dnssource/select.go -- Select -->
<!-- source: cmd/ze/hub/main_system.go -- newResolvers -->
<!-- source: internal/component/resolve/dns/cache.go -- O(1) LRU cache with TTL and eviction -->
<!-- source: internal/component/config/system/yang/ze-system-conf.yang -- system DNS config -->

---

## 14. Interface Management

The `iface` component (`internal/component/iface/`) manages OS network interfaces through
a pluggable backend architecture. It is cross-cutting infrastructure, not BGP-specific.

| Concept | Description |
|---------|-------------|
| **Backend interface** | `Backend` (33 methods) in `backend.go`: lifecycle, address, sysctl, mirror, monitor |
| **Backend selection** | YANG `backend` leaf (default: `kernel`). `RegisterBackend`/`LoadBackend` in `backend.go` |
| **Kernel backend** | `internal/plugins/iface/netlink/`: all Linux operations via `github.com/vishvananda/netlink` |
| **DHCP plugin** | `internal/plugins/iface/dhcp/`: DHCPv4/v6 client lifecycle, separate from backend |
| **Dispatch layer** | `dispatch.go`: package-level functions delegating to active backend |
| **Events** | `interface/created`, `interface/deleted`, `interface/up`, `interface/down`, `interface/addr/*`, `interface/dhcp/*` |
| **Unit model** | JunOS-style two-layer: physical interface + logical units (VLANs) |
| **VLAN mapping** | VLAN units create Linux VLAN subinterfaces (unit 100 of `uplink` is `uplink.100`); non-VLAN units share parent |
| **Plugin-owned address registry** | `RegisterOwnedAddresses`/`UnregisterOwnedAddresses` in `address_owner.go`: an in-process plugin (e.g. as112) declares addresses it owns on an interface; `desiredState()` merges them with YANG-declared addresses so reconciliation adds/removes them without duplicated operator config. Mutations fire a reconcile-trigger so the change lands in the same operation, not a later commit |
| **Plugin-owned bridges and links** | `MustGrantOwnedDeviceNames` in `device_owner.go` grants an in-tree plugin device-name prefixes from `init()`, and `ReplaceOwnedBridges`, `CreateOwnedLink`, `RemoveOwnedLink`, and `WithdrawOwnedDevices` in `owned_bridge_link.go` serve both internal and forked plugins through engine operations using the `ze:owned:<owner>` link alias (`docs/architecture/api/process-protocol.md`, "Owned interface devices and firewall table contribution") |

BGP reads no `interface/` event. It watches the kernel address table itself
(`docs/architecture/bgp/interface-event-reactions.md`): it opens a listener when a peer's local
address appears, closes it when the address goes away, and starts no session for a peer whose
address is absent. An Established session is not stopped by the loss of its address. The
component never imports BGP code and BGP never imports the component.

<!-- source: internal/component/iface/backend.go -- Backend interface, RegisterBackend, LoadBackend -->
<!-- source: internal/component/iface/iface.go -- topic constants and payload types -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- netlink monitor -->
<!-- source: internal/component/iface/register.go -- plugin registration -->
<!-- source: internal/component/iface/address_owner.go -- plugin-owned address registry -->
<!-- source: internal/component/iface/device_owner.go -- MustGrantOwnedDeviceNames, RefuseUngrantedDeviceEndpoint -->
<!-- source: internal/component/iface/owned_bridge_link.go -- ReplaceOwnedBridges, CreateOwnedLink, RemoveOwnedLink, WithdrawOwnedDevices -->
<!-- source: internal/component/iface/config_apply.go -- desiredState() registry merge, reconcileOnRegistryChange -->

---

## 14a. Commit-Time Backend Capability Gate

The `iface`, `firewall`, and `traffic` components expose a `backend` leaf that
selects a pluggable backend. Before those components reach their imperative or
declarative Apply path, a generic walker rejects configs that use features the
active backend does not implement, and names the exact YANG path and backend
in the diagnostic.

| Concept | Description |
|---------|-------------|
| **YANG extension** | `ze:backend "<names>"` on a YANG node declares which backends implement it. Absent annotation = unrestricted. Declared in `ze-extensions.yang` alongside `ze:os`, `ze:listener`, etc. |
| **Schema reader** | `getBackendExtension` in `yang_schema.go` mirrors `getOSExtension`; stores the de-duplicated name list on the schema `Node` (`LeafNode.Backend`, `ContainerNode.Backend`, `ListNode.Backend`). |
| **Walker** | `config.walkBackendFeaturesTree` (wrapping `walkBackendNode` in `backend_gate.go`) walks the whole candidate tree as written alongside the schema and emits one error per YANG path where the node's annotation excludes the active backend of the selector governing that subtree (or the primary data-plane selector for nodes outside every declared selector root). |
| **Narrowest wins** | A descendant annotation that accepts the active backend suppresses an outer annotation that rejects it, so per-case overrides work. |
| **No backend on this host** | An empty active backend means the config names none and this OS has no default (`kernel` is the Linux default of all three selectors). The walker's refusal, and each component's "no backend configured and no OS default available", is marked `diagnostic.HostVerdict`, so `ze config validate` reports it under the host-verdict code `config-host-backend` rather than as a config defect. |
| **Wiring** | The config component runs one walk over the whole config tree as written (before any schema default is materialized) at its two config doors (`LoadConfig` and `verifyTree`) and in `ze doctor` (`doctor-dataplane-mismatch`), driven by every declared `DataPlaneSelector`. Nodes outside every declared selector root (such as `container network`) are judged against the primary data-plane selector (`interface backend`). No component or plugin calls the gate itself. Runtime `errNotSupported` returns in `ifacevpp` stay as defence-in-depth. |
| **Initial coverage** | iface: `bridge`, `tunnel`, and `veth` containers annotated `ze:backend "kernel"` (`wireguard`, `mirror`, and selected tunnel encapsulations carry `ze:backend "kernel vpp"`, while `vrrp` containers inherit their enclosing parent interface list's backend gate). firewall: `ze:backend "kernel"` annotations on `connection-mark`, `notrack`, `connection-mark-set`, `tcp-mss-clamp-to-pmtu`, and the `flowtable` list. traffic: carries a `leaf backend` default (`kernel`); per-feature annotations declare kernel-only leaves. container: `container network` carries `ze:backend "kernel"`. |

<!-- source: internal/component/config/yang/coreyang/ze-extensions.yang -- extension backend -->
<!-- source: internal/component/config/yang_schema.go -- getBackendExtension, Backend population on LeafNode/ContainerNode/ListNode -->
<!-- source: internal/component/config/backend_gate.go -- walkBackendFeaturesTree, validateBackendFeatures, walkBackendNode, walkBackendListEntry -->
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateDataPlaneVerdict, evaluateBackendFeatureWalk -->
<!-- source: internal/component/config/loader.go -- loadConfig, refuseDataPlaneMismatches -->
<!-- source: internal/component/config/plugin_verify.go -- VerifyPluginConfig, VerifyPluginConfigMapTransition, verifyTree -->
<!-- source: internal/plugins/container/network/backend.go -- checkBackends, resolveFirewallBackend -->
<!-- source: internal/core/diagnostic/host_verdict.go -- HostVerdict, IsHostVerdict -->

---

## 14b. Firewall and Traffic Control

Ze manages nftables firewall tables and Linux traffic control through the same pluggable
backend pattern as interfaces. Two independent components, each with its own backend
interface and data model.

| Component | Package | Backend interface | Linux plugin | VPP plugin |
|-----------|---------|-------------------|-------------|------------|
| Firewall | `internal/component/firewall/` | `Apply([]Table)`, `ListTables()`, `GetCounters()` | `firewallnft` (google/nftables) | `firewallvpp` (GoVPP) |
| Traffic | `internal/component/traffic/` | `Apply(ctx, map[string]InterfaceQoS)`, `ListQdiscs()` | `trafficnetlink` (vishvananda/netlink) | `trafficvpp` (GoVPP) |

The firewall data model uses 45 abstract expression types (24 match, 13 action, 8 modifier)
that model firewall concepts (MatchSourceAddress, Accept, SetMark), not nftables register
operations. The kernel firewall backend lowers abstract types to nftables expressions internally. The
VPP backend maps them directly to ACL rules and policers.

Because `firewall.LastApplied()` retains the complete abstract `Table`/`Chain`/`Term`/`Set`
model, `firewall.EvaluatePacket` (`internal/component/firewall/explain.go`) can trace a
synthetic packet read-only without calling nftables or VPP, powering `show firewall trace`
(`ze-firewall:show-trace`) uniformly across both backends. Kernel-runtime-only predicates
that cannot be decided offline mark their step `unevaluated: true` and set `incomplete: true`.
<!-- source: internal/component/firewall/explain.go -- EvaluatePacket, TraceQuery, TraceStep, TraceResult -->
<!-- source: internal/component/firewall/cmd_trace.go -- handleShowFirewallTrace -->

The firewall configuration parser refuses a literal `source-address` or
`destination-address` member with host bits set. It reports the effective
network and the fix that deletes the member and sets its network, instead of
changing the operator's input. A bare host address with no prefix length
(`10.44.0.15` or `2001:db8::1`) is accepted on every config write path and
stored and presented as its host prefix (`/32` or `/128`) by
`NormalizeLeafListMember`. Offline validation, startup and reload verify reach
the same parser before apply. Operator-declared `firewall table <t> set <name>`
blocks are removed; `@<name>` references resolve against `policy` typed groups
(`address-group`, `port-group`, `interface-group`) delivered through
`ConfigReads: ["policy"]`.
<!-- source: internal/component/firewall/config.go -- parseAddressMatch -->
<!-- source: internal/component/firewall/policy_group.go -- GroupSetName -->
<!-- source: internal/component/config/setparser.go -- NormalizeLeafListMember -->
<!-- source: internal/component/firewall/engine.go -- VerifyConfig, parseConfigSections, runEngine -->

Both address leaves use `policy:address-member` as `ordered-by user` leaf-lists
of up to 128 written members, so the editor adds, removes and places one member
at a time, and a single member is still written bare. `parseWhenBlock` reads the
members with `configvalue.LeafList`, which takes the bare string one member
arrives as and the slice several arrive as, and `MatchSourceAddress` and
`MatchDestinationAddress` carry literal prefixes in the operator's order or
resolved named/anonymous sets when `@group` references appear. The file parser,
the set parser and the editor's member verbs (`set`, `delete`, `insert`,
`deactivate`, `activate`) pass each member through `NormalizeLeafListMember`, so
a bare host member is stored as its `/32` or `/128` and a verb that names the
bare host finds it. A set leaf-list keeps one copy of each member, so an exact
repeat collapses before the firewall reads it. A sole `@group` lowers to
table-local generated sets (`pg4_`, `pg6_`, `pgp_`, `pgi_`, or `pgh_` SHA-256
fallback above 255 bytes) shared across terms in the table; a mixed list of
groups and literals expands to an anonymous constant interval set per family (or
a masked compare for a single prefix), capped at 65,536 expanded members per
family; explicit `none` or an empty complement lowers to a named empty set
(`pg4__empty`/`pg6__empty`) rather than dropping the predicate. For literal
subsets, `ParseAddressList` still refuses a leaf with no member, members mixing
IPv4 and IPv6, a member with host bits set, and a member repeated or inside
another member, each with the editor commands that repair it as its fix. For a
match a producer builds directly, `ValidateTables` refuses an empty or
mixed-family list, and a literal of the wrong family for its table: an IPv6
prefix in an `ip` table or an IPv4 prefix in an `ip6` table, since no nfproto
guard is emitted there and the compare would read a header the table never sees.
The kernel backend lowers one prefix to a masked compare and several to one
anonymous interval set, through the same interval emitter as a named interval
set; the VPP verifier refuses a list or a named group set, because a VPP ACL
rule holds one prefix per side. Display surfaces (`show firewall`, the web page,
the trace text) and error messages join a list with `DisplayListSeparator`, a
comma and a space. `ParseAddressList` delegates per-member classification,
host-bits refusal building, and covered-member detection to
`internal/core/policygroup` so firewall terms and `policy address-group`
definitions enforce one rule and render identical diagnostics.
<!-- source: internal/component/firewall/address_list.go -- ParseAddressList, splitTermFix -->
<!-- source: internal/core/policygroup/member.go -- Classify, HostBitsError, Covered, Redundant -->
<!-- source: internal/component/config/setparser.go -- NormalizeLeafListMember, normalizeLeafListMembers -->
<!-- source: internal/component/cli/editor_commands.go -- normalizeLeafListMember -->
<!-- source: internal/component/firewall/validate.go -- validateAddressList -->
<!-- source: internal/component/firewall/model.go -- PrefixListSetType, DisplayListSeparator, DisplayPrefixList -->
<!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerAddrListMatch, emitAddressIntervals -->
<!-- source: internal/plugins/firewall/vpp/verify.go -- verifyOnePrefix -->

A table may also carry conntrack helper objects (`Table.CtHelpers`), which a
`SetCtHelper` action assigns. The kernel firewall backend adds them as `ct helper` objects
before any rule, because the kernel resolves an objref by name when it adds the
rule; the VPP verifier refuses both, since VPP has no conntrack helper. Their
one producer is `system conntrack module`. The firewall engine owns it as a
second config root, `system/conntrack`, so a config that lists a helper starts
the engine with no `firewall {}` block. Verify lowers the helpers
(`ConntrackHelperTables`) and judges them with the firewall tables through
`ValidateTables` and the backend's verifier, apply registers them under their
own owner beside the firewall tables, and the undo of the commit restores both on
rollback. A reload delivers only the roots that changed, so the root a
delivery does not carry keeps its running value, and a deleted block arrives
as an empty section that withdraws the tables. A daemon stop flushes every
owner's tables, and a reload that removes the engine's last root withdraws only
its own two owners. Kernel support
for nftables (`firewall-nftables`), firewall flowtables (`firewall-flowtable`),
and configured conntrack helpers (`conntrack-helper-*`) is enrolled through
`kernelcap`, replacing the former standalone `nf_tables` doctor check so doctor,
start, reload, validate, and the vendor module loader share one verdict.
<!-- source: internal/component/firewall/conntrack_helpers.go -- ConntrackHelperTables, conntrackSectionModules -->
<!-- source: internal/component/firewall/engine.go -- parseConfigSections, parseAndVerifyFirewallSections, flushOnStop -->
<!-- source: internal/component/firewall/register.go -- ConfigRoots -->
<!-- source: internal/plugins/firewall/nft/kernelcap_linux.go -- firewallKernelCapabilities -->
<!-- source: internal/component/config/system/kernelcap_linux.go -- conntrackHelperKernelCapabilities -->

Table ownership: ze tables are prefixed `ze_*`. Backends only touch `ze_*` tables and never
modify tables owned by other software (e.g., Lachesis). Apply receives the full desired state
and reconciles against the kernel atomically.

In-tree plugins that run internal or forked contribute tables through the
`ze-firewall:tables-replace` engine operation (`replaceContributedTables` and
`withdrawContributedTables` in `contribution.go`), which enforces reservations
declared from `init()` with `firewall.MustReserveTableNames` (`reservation.go`),
validates and applies the merged set in one pass (`ReplaceTables`), keeps the
previous set registered on failure, and withdraws tables when the contributing process ends. For
destination translation on router-owned addresses, `MatchDestinationLocal`
(`destination-local`) is valid in `ip`, `ip6`, and `inet` tables on the `kernel`
backend and is refused in `arp`, `bridge`, `netdev`, and on the VPP backend.
<!-- source: internal/component/firewall/contribution.go -- replaceContributedTables, withdrawContributedTables -->
<!-- source: internal/component/firewall/register_contribution.go -- init, tablesReplaceHandler -->
<!-- source: internal/component/firewall/reservation.go -- MustReserveTableNames, TableControlOf -->
<!-- source: internal/component/firewall/model.go -- MatchDestinationLocal -->
<!-- source: internal/component/firewall/config.go -- destination-local parsing -->
<!-- source: internal/component/firewall/validate.go -- MatchDestinationLocal family validation -->

The prefix is the only thing that tells a backend which kernel tables are ze's, so
`RegisterTables` refuses a table whose name does not carry it. A table registered without the
prefix reached the kernel and then sat outside every sweep: a withdraw left it installed, and
the next reconcile added a second copy of each rule instead of replacing the table. Four owners
did that before the rename: `copp`, `ddos/local`, `flowspec-firewall` and `anomaly/shape`. The
backend also deletes the names those builds wrote
(`internal/component/firewall/legacy_tables.go`), and logs when it does. An upgrade otherwise
leaves the old table enforcing for the life of the box, because renaming a producer does not
reach a table already in the kernel. That deletion runs on the FIRST reconcile of the process
and on no later one: every current producer carries the prefix, so a bare table appearing
afterwards belongs to somebody else.

### Firewall reconcile concurrency

Several owners register tables into one shared registry: the firewall engine, copp,
policy-routes and ddos-local. `ApplyAll` merges every owner's tables and calls the backend
once, so it serializes the whole snapshot-plus-apply behind a single process-wide
`reconcileMu`. At most one `Apply` is ever in flight, which is why a backend may keep
un-synchronized per-backend state; it also means no owner can land a stale snapshot over a
newer one. A backend switch and a backend close wait for the same lock, so neither closes the
backend under another owner's `Apply`.

The cost of that single-writer design is that `reconcileMu` is held for the entire kernel
round-trip, so an `Apply` that never returns stalls *every* firewall owner, not merely
concurrent reconciles of the same one. `Backend.Apply` therefore carries a hard obligation:
bound every dataplane call with a deadline and surface a timeout as an error. Both backends
carry it, and each had to be given it: the library default in each case is "wait forever".

| Backend | Bound | Knob |
|---------|-------|------|
| kernel (nftables) | per-dial netlink deadline, re-applied on every dial because ze's `nftables.Conn` is not lasting, so each operation gets a full deadline rather than sharing one absolute instant | `ze.firewall.nft.netlink-timeout` |
| vpp | per-request binary-API reply deadline, bound to the channel when the ops facade is constructed. govpp's `DefaultReplyTimeout` is 0, which it documents as disabling the timeout | `ze.firewall.vpp.reply-timeout` |

Both default to 10s and clamp to 1..60s. Zero is refused rather than honored: it is each
library's spelling of "no deadline", which is the defect the bound exists to remove.

A timeout is reported as `firewall.ErrKernelTimeout`, which lives on the `Backend` contract
rather than in a backend package so an owner can react without importing a backend. It means
the dataplane accepted the request and went quiet, and it deliberately excludes a dataplane
that is ABSENT: when VPP is not connected, `Apply` returns `ErrBackendNotReady` immediately,
the registry queues the tables under `doctor-firewall-pending`, and the metric records
`result="queued"` rather than a timeout or error.

A change that was sent and got no answer also wraps `ErrApplyUnconfirmed`, and the
kernel can then hold either set. The distinction matters to callers. After a timeout,
`ApplyTables` keeps the new tables registered for the next reconcile, and `ReplaceTables` keeps
the previous ones. ddos-local relies on this: after a timeout its drop stays registered, and its worker
tries again 10 seconds later. The event handler does not apply a second time, because one more
deadline would hold back every later event of the attack.
<!-- source: internal/plugins/ddos/local/drop.go -- installDrop -->
<!-- source: internal/component/firewall/registry.go -- ApplyTables, ReplaceTables -->

`ApplyAll` also measures what it serializes. Every reconcile observes
`ze_firewall_apply_duration_seconds`, labeled by `result` (`ok`, `queued`, `timeout`, `error`,
`panic`), and a reconcile that ends in `ErrKernelTimeout` also increments
`ze_firewall_apply_timeout_total` and logs at the registry. The label is load-bearing:
latency alone cannot separate a 10s timeout from a 10s slow success, and a backend that
panics must not read as a healthy reconcile, so the observation is deferred and the result
starts at `panic` until `Apply` returns.

Both series live at that layer because it is the only caller of `Backend.Apply`: an owner
sees its own failed apply, and only this layer can report that the dataplane is behind the
registry for every owner. The timeout count means the same thing under either backend, which
is why both are bound above. The log does not wait for a metrics registry, so a wedged
dataplane speaks even with telemetry disabled.
<!-- source: internal/component/firewall/registry.go -- ApplyAll, reconcileMu -->
<!-- source: internal/component/firewall/backend.go -- Backend.Apply contract, ErrKernelTimeout -->
<!-- source: internal/component/firewall/metrics.go -- observeApply, the apply latency and timeout count -->
<!-- source: internal/plugins/firewall/vpp/timeout_linux.go -- per-request VPP reply deadline -->
<!-- source: internal/plugins/firewall/nft/deadline_linux.go -- per-dial netlink deadline -->
<!-- source: internal/plugins/ddos/local/responder.go -- rollback skips reconcile on a timeout -->

`reconcileMu` also covers the commit observers. A package registers one with
`firewall.RegisterCommitObserver`, and `ApplyAll` runs each observer inside `reconcileMu`
just before `Backend.Apply`, then runs the `after(err)` it returned once Apply returns: on
success, on error, and on a panic. An observer, and its `after`, must not call back into the
firewall package: `ApplyAll` would wait on `reconcileMu`, which it already holds, and every
owner would hang. The IKE engine's observer uses this to hold the ESP form fast path shut
across every reconcile its process commits. The full contract is in
[the commit observers](firewall/table-ownership-and-shutdown-flush.md#the-commit-observers).
<!-- source: internal/component/firewall/commit_observer.go -- CommitObserver, RegisterCommitObserver, applyObserved -->
<!-- source: internal/component/ike/engine/register_firewall_observer.go -- holdESPFormFastPathForCommit -->

The traffic component also has its own reactor (`internal/component/traffic/register.go`, spec-fw-9):
`init()` calls `registry.Register(Name="traffic", ConfigRoots=["traffic/control"])`, declaring its
`DataPlaneSelector` for `traffic control backend`, and `runEngine` uses the SDK 5-stage protocol
(`OnConfigure`, `OnConfigVerify`, `OnConfigApply`, `OnConfigRollback`) to drive the active
backend's `Apply` on boot and on every SIGHUP reload, with `sdk.Journal` recording a rollback Apply
for a reload that succeeds. A reload that fails gets the previous config back in the transaction rollback
([undoing a failed commit](traffic/fw-7-traffic-vpp.md#undoing-a-failed-commit)). A dataplane that restarts while Ze runs loses its state, so its backend calls
`traffic.ReapplyBackend` or `firewall.ReapplyBackend` to get the running config again. Neither traffic nor firewall calls a backend feature gate of its own: the
config component runs one whole-tree `ze:backend` walk at `LoadConfig` and `verifyTree` against
each declared selector, so a kernel-only annotation (`ze:backend "kernel"`) remains a one-line YANG
declaration.

`InterfaceQoS` carries both directions. `Qdisc` programs egress, which is the direction a
queueing discipline can shape by delaying a packet. `Ingress` is a `Policer`, a token bucket
that drops what arrives above its rate, because the ingress hook holds no queue to delay into.
The `trafficnetlink` backend installs it as a `matchall` filter with a `police` action on the
shared `clsact` qdisc at traffic-control priority 200, behind interface mirroring (priority 1) and
flow-export sampling (priority 100), and removes only that priority on teardown so neither
other owner loses its filters. The `trafficvpp` backend rejects a set `Ingress` at verify and
at apply: it binds policers to the egress output arc and to the ingress classify pipeline for
filtered classes, so an interface-wide upload rate has no faithful translation there. The one
consumer today is the L2TP shaper, which enforces a subscriber's upload rate on the `pppN`
interface for both L2TP and PPPoE sessions.

`Qdisc.RateBps` holds a classless TBF root rate in bits per second. Linux TBF
refuses classes and a default-class; HTB still uses `TrafficClass.Rate` and
`Ceil`. The kernel traffic backend translates both to bytes per second and encodes TBF's
burst as scheduler ticks, while its queue limit remains bytes. A semantic
verifier refuses missing, fractional-byte and overflowing rates before kernel
mutation. TBF readback converts the kernel byte rate back to `RateBps`.
VPP retains its documented class-policer model and explicitly refuses the root
rate field at verify and apply rather than ignoring it.

`Backend.Apply` accepts a `context.Context` as its first parameter, plumbed from the traffic
component's plugin lifetime. The `trafficvpp` backend honors the caller's ctx for its
`conn.WaitConnected` call so a SIGTERM mid-reload does not block for the full VPP-reach timeout
when VPP is unreachable, and holds each request to the ctx's deadline when it has one. The `trafficnetlink` backend accepts but does not use the ctx because
vishvananda/netlink's traffic-control syscalls have no ctx-aware variant. For unit-testing, `trafficvpp` uses a
narrow unexported `vppOps` interface (dump/policerAddDel/policerDelete/policerOutput) that the
`govppOps` adapter implements on top of `api.Channel`; tests substitute a scripted `fakeOps` to
exercise the create/update/undo/reconcile/orphan branches without a running VPP daemon.

<!-- source: internal/component/traffic/backend.go -- Backend.Apply(ctx, desired) interface -->
<!-- source: internal/plugins/traffic/netlink/policer_linux.go -- ingress policer translation, priority allocation, teardown -->
<!-- source: internal/plugins/traffic/netlink/kernelcap_linux.go -- trafficKernelCapabilities -->
<!-- source: internal/plugins/traffic/vpp/verify.go -- errIngressPolicerNotSupportedByBackend -->
<!-- source: internal/plugins/traffic/vpp/ops.go -- vppOps interface (dumpInterfaces, policerAddDel, policerDelete, policerOutput) -->
<!-- source: internal/plugins/traffic/vpp/ops_linux.go -- govppOps adapter -->
<!-- source: internal/plugins/traffic/vpp/backend_linux.go -- applyWithOps, and WaitConnected honoring caller ctx -->
<!-- source: internal/plugins/traffic/vpp/apply_test.go -- fakeOps + Apply-path unit tests -->
<!-- source: internal/component/traffic/register.go -- runCtx synthesized from plugin lifetime, threaded to Backend.Apply call sites -->

<!-- source: internal/component/firewall/model.go -- Table, Chain, Term, Match, Action types -->
<!-- source: internal/component/firewall/backend.go -- Backend interface, RegisterBackend -->
<!-- source: internal/component/traffic/model.go -- InterfaceQoS, Qdisc, TrafficClass, Policer types -->
<!-- source: internal/component/traffic/backend.go -- Backend interface, RegisterBackend -->
<!-- source: internal/component/traffic/register.go -- runEngine, OnConfigure, OnConfigApply -->

---

## 15. Operational Report Bus

Ze's `internal/core/report/` package is the single cross-subsystem place where
operator-visible warnings and errors live. It is a leaf package: it imports
only `env` and `slogutil`, and no subsystem imports reverse-depend on it
except via its public push API. Operators query the aggregate through
`ze show warnings` and `ze show errors`; the login banner reads the same
source filtered by subsystem.

| Concept | Description |
|---------|-------------|
| **Severity contract** | Warnings are state-based (condition is currently problematic, may resolve). Errors are event-based (something already happened; no clear API). Producers pick deliberately; the bus does not auto-promote. |
| **Warning storage** | `map[warningKey]*Issue` keyed by `(Source, Code, Subject)`. Bounded by `warningCap` (default 1024, max 10000). Oldest-by-Updated evicted at cap. |
| **Error storage** | Fixed-size ring buffer of `*Issue`, `errorCap` default 256, max 10000. Oldest event evicted on overflow. |
| **Concurrency** | Package store held in `atomic.Pointer[store]` so `reset()` is race-safe with concurrent readers. Inside the store, `sync.RWMutex` protects the warning map and error ring. Snapshots return copies with shallow-cloned detail maps. |
| **Capacity env vars** | `ze.report.warnings.max`, `ze.report.errors.max`. Registered via `env.MustRegister`. Operator values above the max are clamped with a warn log. |
| **Field bounds** | Source/Code up to 64 bytes, Subject up to 256, Message up to 1024, Detail up to 16 keys. Over-limit raises rejected at the boundary with a debug log. |
| **Login banner** | The BGP config loader reads `report.Warnings()` filtered by source `bgp` to build the banner. One source of truth across `show warnings` and the login path. |

The bus sits alongside the other cross-cutting core registries:

| Package | Purpose |
|---------|---------|
| `internal/core/family/` | Address family registry |
| `internal/core/metrics/` | Prometheus metrics registration |
| `internal/core/env/` | Environment variable registry and typed getters |
| `internal/core/clock/` | Injectable clock for test determinism |
| `internal/core/report/` | Operator-visible warnings and errors |
| `internal/core/slogutil/` | Structured logging helpers |
| `internal/core/pcap/` | The pcap file format, synthetic IP and TCP framing, and TCP stream reassembly |
| `internal/core/pacer/` | Paces a receiver goroutine's retries after a failing read: zero on the first failure after a success, doubling on each further consecutive failure, capped at a fixed ceiling |

Subsystem authors add new producers by calling the push API:

| Function | When to use |
|----------|-------------|
| `report.RaiseWarning(source, code, subject, message, detail)` | A condition is currently problematic. Dedupes on `(Source, Code, Subject)`. Safe to call repeatedly. |
| `report.ClearWarning(source, code, subject)` | The condition has resolved. |
| `report.ClearSource(source)` | Subsystem shutdown: drop all warnings from this subsystem. |
| `report.RaiseError(source, code, subject, message, detail)` | An event already happened. No dedup. Oldest ring entry is evicted if full. |

BGP is the first producer and ships five codes (`bgp/doctor-bgp-prefix-threshold`,
`bgp/doctor-bgp-prefix-stale`, `bgp/doctor-bgp-notification-sent`, `bgp/doctor-bgp-notification-received`,
`bgp/doctor-bgp-session-dropped`). Future subsystems will add their own codes without
any changes to the bus.

<!-- source: internal/core/report/report.go -- package godoc, Severity, Issue, Raise/Clear/Warnings/Errors, newStore, validFields -->
<!-- source: internal/component/cmd/show/show.go -- handleShowWarnings, handleShowErrors -->
<!-- source: internal/component/bgp/reactor/session_prefix.go -- BGP report code constants and raise helpers -->
<!-- source: internal/component/bgp/config/loader.go -- collectPrefixWarnings reads from report bus for login banner -->

See [`docs/guide/operational-reports.md`](../guide/operational-reports.md) for
the operator workflow and [`docs/architecture/api/commands.md`](api/commands.md#operational-report-bus-ze-showwarnings-ze-showerrors)
for the RPC contract and push API.

---

## 16. FIB Pipeline

The FIB pipeline carries the daemon Loc-RIB's authoritative selection through to
kernel route installation. The system RIB consumes a local reader or selected
SDK feed and publishes acknowledged FIB output through the daemon. Protocol
observation events retain their separate subscribers.

```
BGP, static, connected, OSPF, IS-IS producers
  |  offer paths through daemon admission
  v
Daemon Loc-RIB          ──>  System RIB (rib plugin)
  |  selects by distance     |  consumes selected values only
  |  then metric            |  resolves gateway and member dependencies
  |  then first seen        |  preserves selected path metadata
                             |  withholds a protocol named in rib { fib-withhold }
                             |  publishes batch to Bus
                             v
                           system-rib/best-change  ──>  FIB Kernel (fib-kernel plugin)
                                                      |  programs OS routes via netlink
                                                      |  RTPROT_ZE=250 identifies ze routes
                                                      |  crash recovery: stale-mark-then-sweep
                                                      |  monitors kernel for external changes
                                                      v
                                                    Linux kernel routing table
```
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- bestChangeEntry, bestChangeBatch, packBestPath -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/component/sysrib/route_view_forwarding.go -- applySelectedBatch -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publish -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- fibKernel, kernel backend, stale sweep -->
<!-- source: internal/plugins/fib/kernel/monitor_linux.go -- kernel route change monitor -->

### BGP RIB Best-Path Tracking

The `bgp-rib` plugin detects best-path changes in real time. After each INSERT or
REMOVE, the affected prefix is checked for best-path changes. Changes are collected
into a batch under the RIB lock, then published to `bgp-rib/best-change/bgp` after lock
release. Each entry contains the prefix, action (add/update/withdraw), next-hop,
priority (admin distance), metric (MED), and optional MPLS label stack (for labeled
unicast, SAFI 4). Labels are stored as side-data on FamilyRIB (not on RouteEntry):
one handle per prefix without ADD-PATH, and one per path under ADD-PATH, held in
the path's `pathEntry`, so binding or withdrawing one path's label leaves every
other path's in place (RFC 8277 Section 2.5). The best change is populated from
the winning path's label pool handle at emission time.
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- bestChangeEntry, publishBestChanges -->
<!-- source: internal/component/bgp/plugins/rib/storage/pathset.go -- pathEntry, setLabels -->

### System RIB

The `rib` plugin consumes the daemon Loc-RIB's authoritative selection. The
Loc-RIB applies import policy and selects across protocols once; the consumer
resolves next hops and builds forwarding changes from those selected values.
It publishes `system-rib/best-change` through its generation-bound daemon sink,
minus the protocols `rib { fib-withhold }` names. The production runner has no
BGP event fallback or consumer-local distance publisher.

The Loc-RIB is one store per route table, and each store selects its own routes,
so one prefix in two tables is two routes. The system RIB keys its state by
table, family and prefix. It resolves a next hop in the route's own table, or in
the table the next hop names, and withdraws a route from the table that held it.
Every entry it publishes names its table, 254 for the main table.
<!-- source: internal/core/rib/locrib/table_set.go -- TableSet -->
<!-- source: internal/component/sysrib/route_tables.go -- nhResolvers, gatewayTable -->
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume, readSelected -->
<!-- source: internal/component/sysrib/route_view_forwarding.go -- applySelectedBatch -->

Every protocol's administrative distance is declared once, in `rib { distance
{ } }` (`internal/component/sysrib/yang/ze-rib-conf.yang`). The table is complete
whether or not an operator writes the block: `parseAdminDistanceConfig`
(`internal/component/sysrib/sysrib.go`) fills it from the schema defaults.

The routing-view configuration parser combines that complete distance table
with the FIB permission table as one immutable value. An absent `rib` root is
a declaration of defaults, so removing the root restores the defaults rather
than leaving a prior override active. `sdk.ConfigTx` supplies verified apply,
unchanged-config handling and rollback of this parsed value; a failed rollback
keeps its original target for a retry.
<!-- source: internal/component/sysrib/route_view_config.go -- parseRouteViewConfiguration -->
<!-- source: pkg/plugin/sdk/config_tx.go -- Verify, Apply, Rollback -->

The declaration has to reach the Loc-RIB, not just sysrib, and that is why a
seam exists. `locrib.selectBest` (`internal/core/rib/locrib/entry.go`) ranks
paths across protocols, and the system RIB consumes one selected best per
prefix, so a value resolved in a forked consumer alone would change no
cross-protocol selection. The acknowledged `route-view-distances` operation
publishes the resolved table through `internal/core/rib/distance` in the daemon,
where the Loc-RIB reads it. The startup constructor sends a complete declaration
even when Stage 2 delivers no `rib` section.
<!-- source: internal/component/sysrib/register.go -- publishDistances -->
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances -->
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewClient -->
<!-- source: internal/core/rib/distance/distance.go -- Set, Of, Resolve -->

Producers do not carry a distance. BGP, OSPF, IS-IS, RSVP-TE, static, connected and a
forked plugin over route-install hand their paths to the Loc-RIB without one,
and the Loc-RIB looks the distance up by protocol each time it ranks a path:
`(*PathGroup).upsert` sets `Path.AdminDistance` from `resolvedDistance`, which
reads the declaration for the path's protocol (`DistanceProtocol` maps a BGP
path to `ebgp` or `ibgp` by its class). Because the lookup happens in the
engine's Loc-RIB, a producer in a forked plugin process, which never sees the
process-global seam, is ranked by the declaration all the same.
<!-- source: internal/core/rib/locrib/entry.go -- upsert -->
<!-- source: internal/core/rib/locrib/distance.go -- resolvedDistance, DistanceProtocol -->
<!-- source: internal/component/plugin/server/dispatch_route.go -- applyRouteInstall -->

The one exception is a static route's own `distance` leaf. It travels as
`Path.DistanceOverride` (over route-install, the optional `distance` field) and
wins over the distance declared for `static`. No other producer sets an
override. An import chain's `set distance` writes the same pair on the copy the
Loc-RIB stores, never on the producer's own values
(`docs/architecture/rib/unified-locrib.md`).
<!-- source: internal/plugins/static/config.go -- parseRouteDistance -->
<!-- source: internal/plugins/static/locrib.go -- DistanceOverride -->

A reload that changes `rib { distance { } }` re-ranks the routes already
installed, not only the ones inserted after it. `sdk.ConfigTx` is registered
before the SDK handshake. Its first installer opens the consumer lease and
waits for authoritative distance acknowledgment, then binds the runtime
callbacks to that initialized client. Later configure delivery, apply and
rollback use the same client's configuration operation. The daemon publishes
the declaration and calls `(*RIB).Reselect`, which re-resolves every stored
path's distance and dispatches each changed selected path or equal-cost set.
The consumer declares a five-minute apply budget for acknowledged installation
and bounded compensation; it does not retain the former two-second estimate.
<!-- source: internal/component/sysrib/register.go -- runRouteViewPlugin -->
<!-- source: internal/component/sysrib/route_view_client.go -- routeViewConfigurationApplyBudget -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- applyConfiguration -->
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances -->
<!-- source: internal/core/rib/locrib/distance.go -- Reselect, reselectShard -->

A reload can produce more changes than the local worker's 4096-prefix queue
holds. Its callback records overflow and retries a wakeup without waiting.
The worker then scans the authority, including withdrawals for cached prefixes
no longer present. Resolution and publication run outside the shard lock.
The external selected feed instead returns an explicit reset when its bounded
journal cannot retain the changes.
<!-- source: internal/component/sysrib/route_view_worker_local.go -- offer, recordOverflow, scan, consumeLocal -->
<!-- source: internal/component/sysrib/route_view_feed.go -- synchronize, invalidate -->

Before sysrib's first publish, `Resolve` falls back to a bootstrap table holding
the classical values. A protocol neither the declaration nor the bootstrap names,
with no override, ranks at `UndeclaredDistance` (255), the worst distance, so it
wins only a prefix no declared protocol holds. No path is ever ranked at a zero
nobody chose, because 0 is the BEST distance and the one `connected` holds.
<!-- source: internal/core/rib/locrib/distance.go -- UndeclaredDistance -->

The bootstrap table and the YANG defaults it stands in for must hold the same
numbers, and `TestBootstrapDistancesMatchTheDeclaration`
(`internal/component/sysrib`) holds them equal. The two agree today, so nothing
observable changes when they come apart: sysrib publishes the schema defaults
at start and the bootstrap is read only in the window before. A second check,
`TestOnlyTheLocRIBReadsTheDistanceSeam`, refuses a call to the seam's `Of` or
`Resolve` outside `internal/core/rib/locrib`, so no producer can start stamping
again.
<!-- source: internal/component/sysrib/distance_bootstrap_test.go -- TestBootstrapDistancesMatchTheDeclaration, TestOnlyTheLocRIBReadsTheDistanceSeam -->

**Which protocols insert, and what winning means.** Every protocol that competes
for a MAIN-table prefix inserts a `locrib.Path`: BGP, OSPF, IS-IS, RSVP-TE, static and
connected. A static route of a named routing table is outside this: the static
plugin writes it to the kernel itself, though the Loc-RIB can hold a store for
another table (`docs/architecture/static-routes.md`).

A protocol whose forwarding entry the OPERATING SYSTEM creates DECLARES that at
registration, with `redistevents.RegisterOSInstalled`, and sysrib reads the
answer back by ID. Connected is the one that declares it: the kernel creates a
route the moment an address is assigned. Such a protocol competes for a prefix on
its administrative distance like any other, and what changes is what winning
MEANS. `recordOSInstalledWinner` (`internal/component/sysrib/sysrib.go`) installs
nothing and WITHDRAWS the entry Ze had programmed for a previous winner, because
leaving it would put a second route beside the one the kernel already holds. The
prefix stays in the system RIB, so `show rib | best` reports who holds it.

The connected producer keeps one path per prefix at instance 0. Its invalid
next-hop terminates recursive resolution, while its `Interface` names the
covering device, reconstructed from the interface monitor's parent/unit pair:
unit 0 names the parent and a positive unit names `parent.unit`. These events
already identify the provider's device, so connected does not resolve their
names through a second configuration lookup. Multiple covering devices are
sorted by name: the first becomes `Interface`, and the rest become device-only
`Path.ECMP` members. Adding another address on an existing device publishes no
new path; adding or removing a device updates the same path with the surviving
set. Only the last address withdraws the prefix. Redistribution continues to
announce the prefix on its first address and withdraw it on its last,
independently of these device updates. Both the local Loc-RIB and forked
route-install sink receive the same
metadata; the OS-installed declaration still leaves the kernel's connected
route under operating-system ownership.
<!-- source: internal/plugins/connected/connected.go -- handleAddrAdded, handleAddrRemoved, coversDevice -->
<!-- source: internal/plugins/connected/locrib.go -- insertPath, device, removePath -->

The property is DECLARED rather than derived. An invalid next-hop, a route type
and a protocol name each look like they could answer it, and the last would put a
plugin's name inside a component (`ai/rules/plugins.md`). An unregistered protocol
answers "not known", and sysrib programs it normally: reading "nobody declared
this" as "do not program" would blackhole every route from a protocol that forgot
to register. LDP decoration eligibility follows the same declared-property
pattern: protocols whose unlabeled ordinary unicast winners may be decorated
with a matching peer's LDP label binding declare it in their own `init()` via
`redistevents.RegisterLDPDecoratable`, and `sysrib` queries
`redistevents.LDPDecoratable` by ID (failing closed for unknown protocols) without
hardcoding plugin names.
<!-- source: internal/core/redistevents/registry.go -- RegisterOSInstalled, OSInstalled, RegisterLDPDecoratable, LDPDecoratable -->
<!-- source: internal/component/sysrib/ldp_binding.go -- protocolLDPDecoratable, decorateLDPPath -->
<!-- source: internal/plugins/connected/locrib.go -- the connected path and its distance -->

**Where the FIB gate sits.** `rib { fib-withhold }` names the protocols sysrib
declines to program. The gate sits at the RIB-to-FIB boundary: AFTER selection,
and before the one `BestChange` emission that every FIB writer subscribes to.
The suppression therefore exists once, and each writer reads the same filtered
stream with no code of its own.

The routing-view worker's `publish` does not hold the gate: it orders and
emits what it is handed. The producers do. `recomputeForwarding` sends a
withheld winner to `recordWithheldWinner`, which programs nothing and withdraws
what the previous winner had. `cascadeRecompute` declines to re-resolve a
withheld prefix. `replayChanges` replays only the prefixes ze has an install
outstanding for. The permission sweep is the fourth producer of a batch:
`applyFIBImport` withdraws each prefix the new set withholds, `fibStateChange`
answers for the rest, and the worker's `configure` publishes what they decide.
All four take WHAT to program from
`fibEntry` and choose only the ACTION, so what the FIB is told about one prefix
cannot depend on which of them spoke. A FIB
plugin that reconnects and asks for the table is handed no withheld prefix, and
a prefix a promotion moved onto an equal-cost member arrives over that member's
WHOLE path in the live change and in the replay alike: its address, its device,
its share, its MPLS label stack and its SRv6 SID. Reading the winner's own
next-hop there answered a THIRD way, and re-programmed the prefix over the
gateway the resolver had declared unreachable.

What the prefix owns and what the PATH owns is the split `fibChange` is built
from, and it is a type rather than a list of field names. A `forwardingPath`
(`internal/component/sysrib/ecmp.go`) carries everything the packet's treatment
depends on, and the winner's route supplies the rest: the protocol credited
with the prefix, the forwarding action, the metric and the fast-reroute
alternate its protocol computed. A promotion swaps the path and nothing else,
so a field added to `BestChangeEntry` lands on the right side by construction.
Overriding two fields by name at the promotion left a cross-protocol member
forwarding out its own interface while imposing the WINNER's label stack, which
is an MPLS misforward rather than a mismatched report.

`fibEntry` returns a VERDICT beside the entry, and ONE of its three values
refuses the write. `fibForbidden` is RFC 9252 Section 5, an SRv6 SID that does
not resolve, and it programs nothing anywhere; every caller tests for it and
for nothing else, so no two of them can disagree about whether a prefix may be
programmed. The other two both PROGRAM. `fibProved` says the resolver proved
the path, and `fibUnproved` says it proves none and the entry carries the
target its producer named, because the Loc-RIB is not the router's whole
picture of reachability and an OSPF or IS-IS next-hop sits on a link whose
connected route no plugin inserted.

The difference between the two decides what the install RECORDS, not what any
caller does next. `installedPath` keeps it beside the address, and the cascade
is its one reader: a prefix whose PROVED path the resolver no longer proves has
LOST it and is withdrawn, while one the resolver never covered is in the state
it was installed in and owes nothing. The address cannot answer that on its
own, because a gateway inside a connected covering route resolves to itself.
Reading the verdict as a second answer to "may I program this" made a cascade
withdraw a prefix the live path had deliberately programmed, permanently.
`ecmpCollect` and `ecmpCollectResolved` drop a withheld protocol from the
multipath group, because a group member is programmed exactly as the winner is.
A Withdraw carries one test, and every producer makes it: ze owes a Withdraw
only where it has an INSTALL OUTSTANDING for the prefix. `programmedByZe` is
that test, and it reads the presence of the prefix in the resolved-next-hop
table rather than any property of the route. A best route is not an install.
A withheld protocol's winner, an entry the OS owns, a next-hop that stopped
resolving and a route the kernel retained from the previous run
(`docs/architecture/rib/unified-locrib.md`, "A route of the previous run is a
stale path") each leave a best route with nothing programmed, so a Withdraw
published for one asks a FIB writer to delete an entry it never made. The kernel
writer answers that with an error and a `fib-sync-failure` report for each
prefix, which on a route collector with `fib-withhold [ bgp ]` is every route
its peers withdraw.

On reconfigure `applyFIBImport` sweeps the best table and acts on the prefixes
whose PERMISSION changed: a Withdraw for each newly withheld prefix ze programs,
an Add for each newly permitted prefix that has a path to program, and an Update
where a MEMBER of an unchanged winner's group gained or lost its own permission.
Whether a member's permission moved is answered by collecting the group twice,
once under each permission set, so the answer holds no other difference.

What the prefix then owes is `fibEntry`'s answer, the SAME answer a route
arriving live takes, and only the verb is chosen: an Update where ze holds an
install, an Add where it does not. `fibInstall` is that tail, and the sweep and
the cascade both take it, so no state can be programmed through one door and
withdrawn through the other. Permitting a protocol is a fresh install decision
and no news about any path, which is why it follows the live rule. Reading it
as news meant a prefix whose gateway the Loc-RIB does not cover could be
withheld and never restored, and a prefix programmed under that verdict could
be WITHDRAWN because an unrelated protocol's member left its group. Both are
outages the setting caused, and the Loc-RIB not covering a gateway is an
ordinary state: an OSPF or IS-IS next-hop on a link whose connected route no
plugin inserted is on-link all the same, and the kernel resolves it against its
own connected routes.

An explicit `OnLink` path names a protocol-established adjacency and bypasses
recursive gateway lookup. Its interface and marker remain attached to the
primary next hop and each equal-cost member. The kernel writer sets
`RTNH_F_ONLINK` on the corresponding single-path route or multipath member.
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute, buildNexthopInfo -->

The cascade adds ONE rule above that tail and it is about a TRANSITION rather
than about the verdict: the proved path recorded with the install is gone. That
is what a cascade exists to report, and it is the only thing it reads that the
other doors do not.

One verdict still declines the write: `fibForbidden`, which RFC 9252
Section 5 is the only rule to produce today. A prefix ze programs is withdrawn
there, and one it does not is left alone.

Selection and programming stay independent. A withheld protocol still wins the
prefix when its distance is the lower one. The path stays in the Loc-RIB, in
`show rib` and its `| ecmp` view with the equal-cost paths that competed for
the prefix, and available to the redistribution producers.

A protocol the PERMISSION set does not name is PERMITTED. `fibPermitted` takes
an explicit branch that logs the miss, which is the fail-open shape
`OSInstalled` already uses. The set is the one `parseFIBImportConfig` builds
over every registered protocol, and it is a different table from the
resolved-next-hop one above.
<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- fib-withhold leaf-list -->
<!-- source: internal/component/sysrib/fibimport.go -- recordWithheldWinner, applyFIBImport, fibPermitted -->
<!-- source: internal/component/sysrib/sysrib.go -- recomputeForwarding, cascadeRecompute, fibEntry, fibInstall, installedPath, replayChanges -->
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- configure, flush -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publish -->
<!-- source: internal/component/sysrib/ecmp.go -- forwardingPath, ecmpCollect, ecmpRIBGroup -->
<!-- source: test/plugin/fib-withhold-controller-programs-no-route.ci -- 200 withheld BGP prefixes stay in show rib | best, won by bgp, with no kernel route -->

After distance selection, the system RIB performs two additional phases:

1. **Recursive NH resolution** (`nhresolver.go`): resolves next-hops that are not
   directly connected by walking a selected-path reader via LPM, up to 8 levels
   deep. Tracks dependencies so that when a covering route changes (reachability or metric),
   all dependent prefixes are re-evaluated via cascade. Exposes `IGPMetric()` for
   best-path step 6 (RFC 4271 Section 9.1.2.2).

2. **ECMP grouping** (`ecmp.go`): reads the daemon's selected forwarding members
   at the winner's distance and metric, retaining each member's protocol for FIB
   permission filtering, and renders one `BestChangeEntry`
   with `ECMPPaths[]`. FIB backends receive one event per prefix, not N separate
   single-path events.

CLI: `show rib nexthop` (resolver tracking table), `show rib | ecmp` (the
equal-cost groups the RIB holds). `show rib` and its `| ecmp` view report the
RIB, so they compute the group from the selected routes rather than reading
the last group emitted to the FIB: a prefix `rib { fib-withhold }` keeps out of
the forwarding table still has its equal-cost paths, and an operator reading
either sees them.
<!-- source: internal/component/sysrib/sysrib.go -- protocolRoute, admin distance, outgoingBatch -->
<!-- source: internal/component/sysrib/nhresolver.go -- recursive NH resolution, IGP metric, cascade -->
<!-- source: internal/component/sysrib/ecmp.go -- ECMP path collection -->
<!-- source: internal/component/sysrib/register.go -- rib plugin registration -->

The reader contract is `igpcost.Reader`. The daemon Loc-RIB and a completed
selected projection implement the same LPM operation, so forwarding recursion
and IGP cost calculation use the same algorithms with either backing store.
Daemon route-metric RPCs continue to read the authoritative Loc-RIB directly;
`igpcost.Lookup` also uses that authority when no resolver is registered.
<!-- source: internal/core/rib/igpcost/igpcost.go -- Reader, Resolve, Lookup -->
<!-- source: internal/component/sysrib/nhresolver.go -- nhResolver, Resolve, IGPMetric -->
<!-- source: internal/component/sysrib/projection.go -- LPM -->

The selected-value consumer replaces a prefix's cached source with the one
chosen by the authority. It calls `recomputeForwarding` directly, preserving
FIB permissions, OS ownership, recursive resolution and ECMP without another
distance selection. It installs a whole reader batch before evaluating its
dependent routes. Each consumer instance owns its initialized resolver and
dependency tracking, so a replacement cannot retarget an older instance's
lookups through a process-global resolver pointer.
<!-- source: internal/component/sysrib/route_view_forwarding.go -- prepareRouteViewSelected, applySelectedBatch -->
<!-- source: internal/component/sysrib/sysrib.go -- recomputeForwarding, nextHopResolver -->

### Shared Route Watcher

The `routewatch` package (`internal/core/routewatch/`) turns a netlink route
subscription into events for the handlers of a `Watcher`. It discards updates without a destination
and messages other than NEWROUTE or DELROUTE. Registered consumers receive
`RouteEvent` values through synchronous callbacks, including Ze-owned route changes.
Each event carries the kernel table and priority so consumers can identify the
affected route, and the output device's interface index (`OutIfindex`, from
RTA_OIF) so a consumer can ask whether a route leaves through a given device.
`fib-kernel` (route recovery) uses the process-wide watcher (`Global`), whose
subscription lists the existing routes when it opens. Two consumers use no watcher.
Each follows one table on a socket of its own, a `MainTable`:

- The `kernel` plugin (BGP redistribution) follows the main table, as described in
  [Kernel Route Redistribution](#kernel-route-redistribution).
- The `iface-ra` sender of a unit that numbers from a delegated prefix. It follows the
  IPv6 default routes for the RFC 7084 G-4 Router Lifetime, in the table of the network
  instance of that unit or in the main table when it is in none, and takes them from reads
  alone: an event only calls for another read
  ([Send loop](../features/interfaces.md#send-loop)).

Late registration is supported: each event uses a
snapshot of the handlers. A late consumer misses the routes the subscription
listed when it opened, so `Watcher.ListRoutes` reads the routes for one prefix
once from the kernel, in the watched namespace. On non-Linux, `subscribe()` blocks without delivering events.

`Start` pins the network namespace of the goroutine that calls it, and the
subscription and `ListRoutes` open their sockets there. A thread that already runs
in the pinned namespace opens its socket in place: the watcher enters the namespace
only from a thread that is elsewhere. The netlink library enters a namespace with
setns(2) even when the thread is already in it, and the kernel allows that only with
`CAP_SYS_ADMIN`, so a daemon granted `CAP_NET_ADMIN` alone (a container, as the
interop lab runs Ze) had both refused, and no route reached any consumer.

The watcher retries in two ways, because it has two failures. A subscription that was
created and then died is re-created once a second, for as long as the process runs.
The netlink library ends its receive loop on ordinary route churn, so that retry has
no bound.

A first subscription the kernel refuses to create gets three attempts and then stops. The
usual cause is a daemon without `CAP_NET_ADMIN`, and waiting never fixes that. The
watcher then reports through the error callback that route monitoring has stopped. The
report names the lost behavior and it names `CAP_NET_ADMIN`. `fib-kernel` logs it at
Warn. Once a subscription has been open, a refusal to open the next one is transient,
so the watcher keeps trying, and reports the first three refusals of each outage.

After `Stop` then `Wait`, no error callback and no event runs, and the
netlink library's receive goroutine has exited. On stop the watcher closes the subscription
and drains its update channel until the library closes it. The library's closer
goroutine can still be returning when `Wait` returns. The receive error that closing
the socket causes is the watcher's own shutdown, and it is not reported. The error
callback MUST NOT call `Wait`: the receive goroutine waits on the callback, the drain
waits on the receive goroutine, and `Wait` waits on the drain.
<!-- source: internal/core/routewatch/routewatch.go -- Watcher, Register, deliver -->
<!-- source: internal/core/routewatch/routewatch_linux.go -- subscribe, keepSubscribed, subscribeOnce, stopping, subscribeSetupTries, reportSetupGaveUp, openSubscription, namespaceToEnter, ListRoutes -->
<!-- source: internal/plugins/iface/ra/wan_defaults.go -- defaultsFollower, defaultsReader -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- openDefaultsTable -->
<!-- source: internal/plugins/fib/kernel/monitor_linux.go -- the error callback that logs it -->

### FIB Kernel

The `fib-kernel` plugin subscribes to `system-rib/best-change` and programs OS routes
via netlink on Linux. It uses a custom rtm_protocol ID (RTPROT_ZE=250) so ze-installed
routes are distinguishable from other routing daemons. On startup, existing ze routes
are marked stale; after reconvergence, stale routes are swept. A routewatch consumer
detects external changes and restores deleted ze routes from their last accepted
forwarding metadata. Update and monitor reassertion both preserve a conflicting
foreign-owned route instead of replacing it; the monitor reports the failed
reassertion through `fib/external-change`.

The monitor ignores Ze add notifications to prevent a recovery loop. A deletion
must match the currently owned prefix, table and priority before recovery starts.
Route writes and ownership changes hold the same lock as recovery, so a queued
notification sees completed withdrawals and priority migrations. The monitor
therefore leaves withdrawn routes and superseded priorities retired.

Linux can flush IPv4 routes on link-down without announcing each deletion, and
can drop one next hop of a multi-interface ECMP group while keeping the others.
`fib-kernel` wakes route recovery after a short debounce whenever an interface
comes back up (`interface:up`) or the kernel restores a connected route
(`RTPROT_KERNEL`), and runs a 30-second periodic pass as a fallback. Each pass
dumps Ze's kernel routes once, skips prefixes mutated after the dump began,
restores missing slots with exclusive adds, repairs degraded ECMP groups with
ownership-checked replaces, retries pending changes whose backoff budget ran out
while the link was down, and records recovery logs, metrics, and warnings.
<!-- source: internal/plugins/fib/kernel/route_recovery.go -- recoverMissingRoutes -->

A withdraw the kernel answers with ESRCH is complete, not a `fib-sync-failure`:
the route is already gone, typically flushed by the kernel with the device it
went through, as when a pppoe-client session drops. Static's named-table
removal treats ESRCH the same way. ESRCH means absent only because every
delete key names Ze's protocol and the route's table and matches any scope
(`ownedRouteKey`).
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- delOwnedRoute, ownedRouteKey -->
<!-- source: internal/plugins/static/backend_linux.go -- removeRoute -->

The startup sweep and the stop flush's residue check list Ze's routes in every
routing table, not only main, leaving out the private MPLS push-context tables
that the context lifecycle removes itself. Each listed route keeps its table:
the sweep removes a stale route from the table it was listed in, and keeps
only the route sysrib refreshed in the table its change names, so a previous
run's route for the same prefix in another table is still removed. A stale
route the kernel refuses to delete is not counted as removed: the sweep raises
one `doctor-fib-sweep-incomplete` error that counts the routes left and names
the lowest of them (and its table, outside main) with the kernel's error. The route stays one of Ze's own:
the stop flush tries its delete again and counts it if it is still there, and
an install of the prefix into that table replaces it instead of being refused
by it. The sweep deletes only what startup listed and nothing has removed
since: an install that took a listed table, or a withdraw that deleted a route
there, leaves the sweep nothing to do for that route, so it reports no orphan
for a route that is no longer there. A startup listing that fails marks
nothing stale, so nothing is swept: startup raises the same error with the
listing's error, and the same WARN line, rather than leaving the stale routes
unreported.

`fib-kernel` owns a route by its prefix and table together (`routeKey`), so one
prefix in two tables is two routes, and nothing done to one touches the other. A
change that names another table adds a second route. It does not move the first,
so a producer that takes a route out of a table MUST withdraw it there. Every
table is the kernel's own number: main is 254, as the kernel lists it.
`processEvent` refuses a change that names no table, an announcement or a
withdrawal: it writes nothing, reports `fib-sync-failure` with the subject
`<prefix> table 0`, and parks no retry. A report names the table of a route outside
main (`10.0.0.0/8 table 1001`), and the prefix alone in main.
<!-- source: internal/plugins/fib/kernel/routekey.go -- routeKey, mainTableID -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- processEvent, refuseTablelessLocked, ownsSlotLocked -->

`fib-kernel` applies the same startup-list, reclaim, sweep, and stop-flush
lifecycle to protocol-250 `AF_MPLS` swap/pop in-labels using bucketed daemon
state keys (`meta/fib-kernel/label-owner/in-label/{bucket}`, saved before
kernel add and forgotten after kernel delete, with dirty-bucket retry under
`fib-label-owner-unsaved`). At open, `startupSweep` lists protocol-250
`AF_MPLS` in-labels, attaches saved sources, reconciles unlisted saved entries
out of the store (skipping reconcile when listing fails), and reports any
unattributed leftover under `doctor-fib-sweep-incomplete` with the
`ip -f mpls route del <label>` fix. Only the saved source reclaims or removes
its leftover; `sweepShared`, which runs once after the IP routes of the last
network instance were swept, removes unreclaimed attributed leftovers (leaving
unattributed and foreign-taken-over entries untouched) and `waitAndSweepStale`
emits one post-sweep `emitLabelReplayRequest` outside `f.mu` if a leftover
refused another source's add. On stop, `flush-on-stop true` removes live
`mplsSwaps` and attributed stale in-labels (counting unattributed leftovers and
failed deletes in `doctor-fib-flush-incomplete`), while `flush-on-stop false`
removes nothing and flushes any dirty store buckets once.
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- listZeRoutes -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- startupSweep, sweepInstance, sweepShared, sweepRouteLocked, delListedLocked -->
<!-- source: internal/plugins/fib/kernel/mplsowner.go -- writeLabelBucketsLocked, flushLabelBucketsLocked, flushDirtyLabelOwnerBuckets -->
<!-- source: internal/plugins/fib/kernel/mplsstale.go -- mplsListBackend, startupMPLSSweep, sweepStaleMPLSLocked, emitPostSweepLabelReplay, flushMPLSLocked -->
<!-- source: internal/plugins/fib/kernel/mplsentry_linux.go -- listZeMPLSSwaps -->
<!-- test: internal/plugins/fib/kernel/named_table_integration_linux_test.go -- TestKernelStartupSweepRemovesNamedTableRoute, TestKernelFlushReportsNamedTableResidue -->
<!-- test: internal/plugins/fib/kernel/fibkernel_flush_list_test.go -- TestFIBKernelSweepReportsRefusedDelete -->
<!-- test: internal/plugins/fib/kernel/fibkernel_flush_tables_test.go -- TestFIBKernelFlushRetriesARouteTheSweepCouldNotDelete, TestFIBKernelFlushRetriesTheSweepsRefusedTable, TestFIBKernelFlushRetriesARefusedTableAfterAWithdraw, TestFIBKernelInstallsOverItsOwnRefusedStaleRoute, TestFIBKernelSweepLeavesARefreshedNamedTablePrefixAlone, TestFIBKernelSweepLeavesAWithdrawnNamedTablePrefixAlone, TestFIBKernelSweepLeavesAStaleRouteAWithdrawRemovedAlone, TestFIBKernelWithdrawForgetsOneStaleRouteOfTwo -->
<!-- test: internal/plugins/fib/kernel/fibkernel_flush_tables_test.go -- TestFIBKernelStartupReportsUnlistedKernel, TestFIBKernelSweepNamesTheLowestFailure, TestFIBKernelFlushDeletesEachListedTableOnce, TestFIBKernelFlushReportsPlainBackendNamedTable -->

When `BestChangeEntry` carries rich fields (route type, distance, metric, table ID, ECMP paths,
MPLS labels, or SRv6 SID), the backend dispatches to `richRouteBackend` which sets
`RTA_PRIORITY = routePriority(Distance, Metric)` (administrative distance taking
precedence over raw metric) and programs `RTN_BLACKHOLE`/`RTN_UNREACHABLE`/`RTN_PROHIBIT`
discards, `MPLSEncap` for MPLS lwtunnel, and `SEG6Encap` for SRv6.

Single-path routes, discard routes, and kernel LFA backup rewrites stay direct
`netlink.Route` installs (`buildRichRoute`), with an IPv4 route using `RTA_VIA`
for an IPv6 gateway and `RTA_GATEWAY` for a same-family gateway. When an ECMP
change yields two or more distinct forwarding targets, `netlinkBackend` allocates
reference-counted `rtprotZE` Linux member nexthop objects (carrying `NHA_OIF`,
`RTNH_F_ONLINK`, and per-member `NHA_ENCAP`) and a `NEXTHOP_GRP_TYPE_MPATH`
group (`RTM_NEWNEXTHOP`), installs the route with `RTA_NH_ID` (and no
`RTA_MULTIPATH`), and releases obsolete groups before unreferenced members on
replace, withdraw, startup sweep, and flush.

Each member names an address family in `Nhmsg.Family`: the family of its gateway,
or the family of the route when the member has no gateway (an interface alone, or
another table). Linux takes `AF_UNSPEC` for a group only, and refuses a member that
has it with `EINVAL`, "Invalid address family".
<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- buildOneMemberSpec -->
<!-- test: internal/plugins/fib/kernel/nexthop_device_member_linux_test.go -- TestECMPMemberWithoutGatewayNamesItsFamily -->
<!-- test: internal/plugins/fib/kernel/nexthop_device_member_integration_linux_test.go -- TestKernelECMPWithoutGatewaySurvivesARestart -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- routeBackend, startupSweep, sweepInstance -->
<!-- source: internal/plugins/fib/kernel/richroute.go -- RichRoute, richRouteBackend interface, routePriority -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute, routeTypeToLinux, buildMultiPath -->
<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- nexthopManager, buildMultiPathTargets, addECMPNexthopRoute, replaceECMPNexthopRoute, rawNexthopNetlinkOps -->
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- kernel backend, rtprotZE -->
<!-- source: internal/plugins/fib/kernel/monitor_linux.go -- routewatch consumer for external change detection -->
<!-- source: internal/plugins/fib/kernel/register.go -- fib-kernel plugin registration -->

### Kernel Route Redistribution

The `kernel` plugin follows the main table through `routewatch.MainTable` and emits `redistevents.RouteChangeBatch`
events for externally-installed kernel routes. Only routes of the main table (254)
are imported. An IPv6 route limited to a source prefix (`ip -6 route add P from S`)
is not, because redistribution cannot say which source a route serves.
Consumer-side filtering excludes
Ze protocols (248 to 252) to prevent FIB output from becoming external candidates.
It also excludes RTPROT_KERNEL (2), which the `connected` plugin handles, and
RTPROT_REDIRECT (1), which represents transient ICMP redirects. Routes from DHCP
(16), PPP/manual (BOOT=3), and admin static (STATIC=4) are redistributed. The
plugin keeps the next hop and metric it last announced for each prefix, states
them again when the orchestrator requests a replay, and withdraws every prefix
when it stops, on shutdown or when a reload removes it. Its run function returns
only after that, so a second start never runs beside the first. Configured via
`redistribute { destination bgp { import kernel; } }`.

The plugin holds every such route of a prefix, and announces the one the kernel
prefers: the lowest metric, and the first in kernel order on a tie. A route
limited to a TOS is announced only when the prefix has no other. The prefix is
withdrawn when its last route goes. A multipath route is announced with no next
hop, because it has several.

Linux can hold several IPv4 routes of one prefix, TOS, metric, protocol and next
hop, and the plugin tells them apart as Linux does (`fib_find_info`): by type,
scope, preferred source and metrics attribute (mtu, advmss and the like). So the
removal of one leaves the prefix announced by the other.

One netlink socket brings the plugin everything it learns: route events, link
changes, and the answers to its own reads of the table. The kernel queues them in
one order, and the plugin handles them in that order. An event adds a route, or
removes the one it names. Only a read decides that a route vanished without an
event, and it takes two reads in a row that miss the route, because Linux can pass
over a route while another is removed. After the first miss, any other route of the
prefix is preferred to it, and it is not announced anew. A read during which an IPv6
route was removed, or events were lost, is more likely to have passed over a route:
it counts as a miss, but never as the one that drops the route. Three things call for
a read:

- **The start, and lost events.** The plugin reads both address families in full,
  twice. When its queue overflows, the socket stays open and the reads tell what
  changed. Linux reports the overflow once, and then drops every event until the queue
  is empty (`netlink_overrun`, `netlink_rcv_wake`), which can last until the next read
  ends. So that read counts as one during which events were lost, and is not one of
  the two.
- **A replaced route.** The event of a replacement does not name the route that is
  gone, which can also be one of a protocol the plugin does not import. The plugin
  keeps what it holds, prefers the new route, and reads.
- **A link change.** Linux sends no route event for most of the IPv4 routes it
  drops itself (`fib_table_flush`): when their link goes down or is deleted, when
  the link loses its last address or joins a VRF, and when their nexthop object is
  deleted. The plugin receives the link, address and nexthop messages for these.
  Only losses are silent, so the plugin reads only when it holds an IPv4 route, and
  only the protocols it holds. Linux reports the IPv6 routes it drops, except those of
  a link that went down with `net.ipv6.route.skip_notify_on_dev_down=1`, and those of a
  nexthop object with `net.ipv4.nexthop_compat_mode=0`. With either setting, a link or
  nexthop change calls for an IPv6 read too, when the plugin holds an IPv6 route. With
  the first setting, so does the removal of an IPv6 address: it is all Linux sends when
  `disable_ipv6` of a link becomes 1 (`addrconf_ifdown`).

A read after a link change finds the routes as the change left them. The kernel
announces most of these changes before it drops the routes, but does both under one
hold of its RTNL lock. Before each round of reads the plugin sends a request that
needs that lock (`RTM_GETSTATS` for the loopback device). The kernel handles a
request before the send returns, so the routes are gone by then. An add of a dropped
route was queued before the message of the change, so it has been handled too.

A round is the reads of one address family, and serves every change that came before
it. The next round of that family starts a second later at the earliest, and after
nine times the duration of the last one if that is longer, so the reads of a family
take a tenth of the time at most. Each family has its own pause, and IPv4 goes first
when both are due. The kernel answers one read at a time on a socket, so a family can
still wait for one round of the other. With `R4` and `R6` the durations of a round,
and `P4 = max(1 s, 9 * R4)`:

| Silent IPv4 loss | Happens within |
|------------------|----------------|
| The next route of the prefix is announced, after one read | `P4 + R6 + R4` |
| A prefix with no other route is withdrawn, after two | `2 * (P4 + R6 + R4)` |

With a small table that is about one second and two. A hidden IPv6 loss has the same
bounds with the families exchanged. For the withdrawal, only the reads during which no
IPv6 route was removed count.

The kernel filters a read by table and protocol (`NETLINK_GET_STRICT_CHK`), so a read
after a link change does not carry Ze's own routes. It still walks the whole table.
With a million Ze routes in the main table and links that change every second, the
cost is one such walk a second for each IPv4 protocol held, estimated at 50 to 100 ms
and not measured, and nothing when no IPv4 route is held. Linux before 4.20 has no
such filter. It sends every route of every table, the plugin drops the rest, and the
same tenth bounds the time. A full read of a family carries every route of its main
table. IPv6 has no other kind, and repeats one for as long as an IPv6 route is removed
during the read.

When a nexthop object is replaced, the kernel states each of its routes again, and the
new gateway is announced.

A read has one minute to end, whatever events arrive meanwhile. One that takes longer
counts as a failure of the socket.

When the socket cannot be opened or fails, the plugin opens it again for as long as
it runs, after a wait that doubles from one second to 32. What it announced stays
announced until the reads that follow decide.

While that lasts, the runtime doctor check `kernel-route-import` tells the operator that
the imported routes can be out of date, with the cause and its fix:

| What happened | Reported as | Until |
|---------------|-------------|-------|
| The socket cannot be opened, or failed | `doctor-kernel-routewatch-down`, error, both families | a round of reads of the family succeeds |
| The system has no such table | `doctor-kernel-routewatch-down`, error | the plugin stops: it does not try again |
| A read of a family failed | `doctor-kernel-routes-unreadable`, warning, that family | a whole round of reads of the family succeeds, or no route is left to read for |
| Events were lost | `doctor-kernel-route-events-lost`, an error event, at most once in ten minutes; this check has no finding for it, and `recent-events` lists it as history | the reads that follow repair it |

When the importer does not run, the check answers an error, because it cannot know
whether the routes are up to date.

Known limits:

- **Constant IPv6 removals.** While IPv6 routes are removed during every IPv6 read, as
  on a router whose full table changes all the time, no read decides. A route that Linux
  dropped in silence, and that was the only one of its prefix, stays announced, and the
  IPv6 reads go on at a tenth of the time.
- **IPv6 disabled on a link with no IPv6 address.** With
  `net.ipv6.route.skip_notify_on_dev_down=1`, Linux then drops the routes of the link and
  sends no message at all. They stay announced until another change calls for an IPv6
  read.
- **IPv6 changes out of order.** Linux handles IPv6 route requests without the RTNL
  lock. Linux v7.4 announces the add a program asks for, and the removal of one next hop,
  while it holds the lock of the table. It announces the removal of a whole multipath
  route after it released that lock. When another program adds the route again at that
  moment, the add can be announced before the removal. The plugin then drops a route or a
  next hop that is there, until the next IPv6 read. Linux v7.3 also announces a multipath
  add after it released the lock, so on such a host a removal can be announced before the
  add, and the plugin then holds a route or a next hop that is gone. No read is owed for
  this, because every IPv6 change would have to owe one.
- **IPv4 routes held as one.** Two IPv4 routes that differ only in next-hop weight,
  encapsulation, realm, the `onlink` flag or an IPv6 gateway are held as one. The removal
  of one withdraws the prefix until the next full read, which follows a start or lost
  events.
- **IPv4 routes with an IPv6 gateway** (`RTA_VIA`) are announced with no next hop.
- **Nexthop objects with `net.ipv4.nexthop_compat_mode=0`.** The kernel names no gateway
  in the messages of a route that uses one, so the route is announced with no next hop,
  and a replaced object changes nothing.
<!-- source: internal/plugins/kernel/kernel.go -- routeObserver, handleRouteEvent, publishPreferred, reemitAll, withdrawAll -->
<!-- source: internal/plugins/kernel/held.go -- heldRoutes, sameRoute, settle -->
<!-- source: internal/plugins/kernel/follow.go -- followTable, reader, startRound, takeRoundFor, settleReadFor -->
<!-- source: internal/plugins/kernel/doctor.go -- importFault, noteFollowFaultFor, noteReadFaultFor, findings, reportLostEventsFor -->
<!-- source: internal/core/routewatch/maintable_linux.go -- MainTable, AwaitLinkChanges, ReadRoutes, deliver, hidesIPv6Losses, ipv6AddressRemoved, limitedToSource -->
<!-- source: internal/plugins/kernel/register.go -- runKernelPlugin -->
<!-- test: internal/plugins/kernel/stop_test.go -- TestKernelPluginStopWithdrawsBeforeItReturns -->
<!-- source: internal/core/routewatch/routewatch.go -- IPv4Identity -->
<!-- test: internal/plugins/kernel/loss_test.go -- TestKernelImporterPacesEachFamilyAlone -->
<!-- test: internal/plugins/kernel/kernel_integration_linux_test.go -- TestIntegration_KernelImporterFollowsALinkGoingDown -->
<!-- source: internal/plugins/kernel/events/events.go -- redistevents producer registration -->

### Redistribution Bus Requirements (Replacing Derived Bindings)

`redistribute { destination <proto> { import bgp } }` names the daemon's own
Loc-RIB (`bgp-rib`) as the route source, and `destination bgp` puts
redistributed routes onto peers through `redistribute-orchestrator`.

Derived `ProcessBinding` entries are deleted. With nothing written by the
operator, `bgp-rib` and `redistribute-orchestrator` receive and send by their
registered participant defaults ([API architecture](api/architecture.md)), and
`show config running | implied` renders those defaults beside what the operator
wrote.

Each redistribution rule declares the bus relationship it requires, checked
against the compiled bus filters at validate, commit, reload, and start:

- `import bgp` (or any BGP-protocol route source) requires `bgp-rib` (under its
  compiled registration identity, regardless of any endpoint alias such as
  `bus { endpoint <alias> { internal bgp-rib; } }`) to receive `bgp:update`,
  `bgp:state`, and `bgp:refresh` from every peer.
- `destination bgp` requires `redistribute-orchestrator` to receive `bgp:state`
  and be allowed to send `bgp:update` to every peer.

Each redistribution rule is checked against the peers of its own routing table:
top-level rules (table 254) check default-instance peers, and rules under
`network { instance <name> { redistribute } }` check the BGP peers of `<name>`
and require nothing of default-instance peers.
<!-- source: internal/component/bgp/config/bus_requirements.go -- checkRedistributionRequirements, peerRouteTable -->
<!-- test: internal/component/bgp/config/redistribute_binding_test.go TestInstanceRedistributeRequiresNothingOfDefaultPeers -->

If an operator writes a `bus` override that removes one of those required
relationships, commit validation refuses it naming the feature, the
participant, and the completing bus line.

<!-- source: internal/component/bgp/config/bus_requirements.go -- validateBGPBusRequirements, checkRedistributionRequirements -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- Peer.maySend, filterPermittedPeers -->
<!-- source: internal/component/bgp/redistribute/producer.go -- SourceIsBGP, LocRIBPlugin -->

### A Redistribution Rule Never Gates What BGP Learns

A `redistribute` rule states which routes move BETWEEN protocols. It states
nothing about which routes BGP accepts from a peer. RFC 4271 Section 3.2 puts
every policy-accepted route in the Adj-RIB-In. So no ingress filter asks the
redistribution evaluator whether to keep a received UPDATE.

The `bgp-redistribute` ingress filter did ask, at `FilterStagePolicy`, where
`accept=false` drops the route before it is cached and before any process is
fed. It held no importing protocol and passed the empty string. Destination
scoping then made every rule the config loader builds reject that empty string.
So one `redistribute` block anywhere in the file discarded every route every
peer announced, and the Loc-RIB the rule reads stayed empty. The filter is
retired.

The per-consumer decision has one home, and it is the orchestrator: `handleBatch`
calls `Accept(route, consumerName)` with the protocol that is actually importing.
`TestNoIngressFilterGatesAPeerRouteOnRedistributionConfig` keeps the original
received UPDATE and peer facts under a destination-scoped evaluator. In an
isolated child process it runs every remaining legacy ingress callback, then
the four migrated ingress members through real registered plugin startup and
`filter-update`: community ingress, community relation, role OTC ingress and
LLGR ingress. Every case must accept, and the actually executed population must
be nonempty. This is a regression check of those callbacks, not a sweep of
configurable filter instances or proof of peer-chain placement or Adj-RIB-In
storage. The child keeps plugin startup's global state out of other tests.
The community adapter preserves the original callback's acceptance decision
before deriving any rewrite; a rejection cannot become an accepting verdict.

<!-- source: internal/plugins/redistribute/redistribute.go -- handleBatch, the per-consumer Accept -->
<!-- source: internal/component/config/redistribute/route.go -- ImportRule.Accept, destination scoping -->
<!-- source: internal/component/plugin/all/ingress_redistribution_test.go -- the guard over the whole pipeline -->
<!-- source: internal/component/bgp/plugins/filter_community/community_filter.go -- evaluateCommunityFilter, rewriteVerdict -->

### Redistribute Late-Join Replay

Redistribute injection is a point-in-time fan-out: `AnnounceNLRIBatch` only reaches
peers present in the reactor's peer map at emit time (established peers are sent
immediately, configured-but-unestablished peers are queued). A peer that FIRST
enters the map after the injection (a dynamic/passive peer accepted on inbound
connect, or a peer added by a later config apply) would otherwise never receive the
route -- unlike OSPF/IS-IS redistribute consumers, whose routes live in the
flooded/synchronized link-state DB and reach a new adjacency via database exchange.

The BGP path closes this gap with a **re-emit-on-request** mechanism. All three
late-join replay hops (`bgp-rib`, `system-rib`, `redistribute`) share one request
vocabulary in `internal/core/replay`: a `replay.Request{ReplayID}` opaque token
payload, a reserved `replay.Broadcast` sentinel, and the `replay.IsReplay(token)`
marker predicate.
<!-- source: internal/core/replay/replay.go -- Request, Broadcast, IsReplay -->

The `system-rib` hop is the BROADCAST case, where `replay.Broadcast` walks the
whole table for every subscriber. The `bgp-rib` hop supports both broadcast
late-join requests (`replay.Broadcast`) and targeted per-request correlation
tokens (such as BMP Loc-RIB dumps). `bgp-rib` echoes a request's token as
`replay-id` on every `bgp-rib/best-change` batch and closes the replay with
`bgp-rib/replay-complete`. `bestChangeEmitMu` serializes those replay emits
against incremental emits, mirroring `redistEmitMu`. The `redistribute` hop
below is the TARGETED case for redistribution, where the token addresses one
new peer. Broadcast is the case where the token addresses everyone, which a
payload-carrying request supports and a payload-less signal cannot.
<!-- source: internal/core/bgp/ribevents/ribevents.go -- BestChangeBatch.MarshalJSON, ReplayRequest, ReplayComplete -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- RIBManager.replayBestPaths, bestChangeEmitMu, redistEmitMu -->

The redistribute orchestrator subscribes to peer `state`
events (like the watchdog), carrying each peer's `network-instance` and resolving
it to that instance's routing table ID (default `254`, or the named instance's
table `1000..1999`, failing closed on an unknown named instance). On a peer's
down->up edge it allocates a monotonic `ReplayID`, records
`ReplayID -> (table, peer)` in a bounded, TTL-evicted map, and emits
`redistevents.ReplayRequest{ReplayID}` (only when an import feeds BGP in that table). Each producer
(static, connected, kernel, l2tp, as112, the BGP RIB, IS-IS, OSPF) re-emits its current
route set as a `RouteChangeBatch` with `ReplayID` echoed -- the producer never learns
the peer, so the batch stays peer-agnostic. Static, kernel, as112, connected, l2tp, the
BGP RIB, IS-IS and OSPF emit their replay under the lock that orders their incremental emits (static's route lock, the kernel importer's `routeObserver.mu`, as112's producer lock,
an `emitMu` read-write lock in connected, l2tp and the BGP RIB's redistribution
hop, the redistribution `Source.mu` in IS-IS and OSPF), so a Remove of a snapshotted route is published after the replay's Add.
A producer holds that ordering lock across a synchronous engine-bus emit, so a
consumer MUST never call back into a producer on the same goroutine: the call
would wait on the lock its own caller holds.
<!-- source: internal/plugins/ospf/redistribute/source.go -- Source.mu, Replay, recordAndSend, send -->
<!-- source: internal/plugins/isis/redistribute/source.go -- Source.mu, Replay, replayFamily, send -->
<!-- source: internal/plugins/static/inject.go -- reemitAll -->
The
orchestrator also drops a replay Add for a route whose most recent incremental
action, handled after the request was minted, was a Remove
(`replayCoordinator.removedSince`), so no producer can revive a removed route. The orchestrator maps the returning
`ReplayID` back to the one peer, applies the destination-scoped `Accept` filter, and
injects to that single peer via `UpdateRoute(<peer>)`. Distinct `ReplayID`s per
peer-up mean concurrent replays never cross-deliver; an unknown/expired `ReplayID` is
dropped. The map is held for a TTL (not dropped right after `Emit`) because
out-of-process producers deliver their re-emit asynchronously. The replay reflects
the CURRENT live set, so a route withdrawn before the peer joined is not replayed.
Replays increment `ze_bgp_redistribute_replay_total{source,network_instance}`.

A consumer registering is the second late arrival, and it takes the same
mechanism. The orchestrator dispatches over the consumer registry read live at
event time. A producer that emitted before a consumer registered reached every
consumer except that one, and the route was lost with no line in any log.

Startup order decided which deployments hit it. The static plugin and the IS-IS
plugin start in the same tier, and nothing orders them.

So a consumer becoming visible in the registry fires a replay request of its
own. The request is recorded against that CONSUMER rather than against a peer.
The returning batch is injected through that consumer, with the ordinary
all-peers fan-out. One `replayKind` field says which of the two a pending token
is for, so one coordinator, one TTL and one hard cap serve both.

The orchestrator also sweeps the consumers already registered when it
subscribes. Their registration happened where no observer can see it, and the
batch they missed reached no dispatcher either. The evaluator gates both
triggers, so a consumer no rule imports into fires nothing.

Destination scoping: an `ImportRule` records the `destination` protocol it was parsed
under, and `Accept(route, importingProtocol)` requires the importing protocol to match
that destination -- so an import under `destination bgp` no longer satisfies
`Accept(_, "ospf")`. An empty `Destination` stays destination-agnostic (back-compat).

#### Redistribution stays in one routing table

A route is redistributed in its own routing table only. Each entry of a
`RouteChangeBatch` states its table in `Table`, on an add, a replay and a remove. The
main table is `254` (`networkinstance.DefaultTableID`), and every producer states it for
its routes of that table. These parts belong to a table too:

| Part | How it belongs to a table |
|------|---------------------------|
| Consumer | `ConsumerKey` is the table and the protocol name, so one protocol can have a consumer in each table. Registration, lookup and the observer all take the table |
| Import rule | `ImportRule.Table`. `Accept` and `Imports` refuse a route of another table, and `HasDestination` answers for one table |
| Replay | The target of a `ReplayID` records its table. A peer is its address and its table, so one address can be a peer in two tables. A producer answers with all its routes, and the target gets those of its own table |
| Held route | `heldKey` has the table, so the same prefix in two tables is two held routes. A consumer that registers again retires the held routes of its own table only |
| Origin AS | `PublishLocalOriginAS` and `LocalOriginAS` take the table. A route of a table in which no BGP speaker has run gets no origin AS, so it is not validated. The AS stays when BGP is removed |

A rule of the top-level `redistribute` block has table `254`, and a rule in
`network { instance <name> { redistribute } }` has the table of that instance. The
`connected`, `static`, `isis`, and `ospf` producers state the tables of named instances,
and `redistribute-orchestrator` builds one BGP consumer `(tableID, "bgp")` for table
`254` and one for each configured named instance, stamping `network-instance` on each
`update-route` request and diagnostic it emits. Every per-table BGP consumer shares ONE
`OnOriginAdmissionLookup` callback on the orchestrator's single SDK connection, drawing
opaque admission IDs from ONE shared monotonic counter so the engine resolves any
instance's redistributed route through the same lookup callback without overwriting it.
<!-- source: internal/plugins/redistribute/consumers.go -- tableConsumerHub, scopedRouteUpdater -->
<!-- source: internal/component/bgp/redistribute/admission.go -- admissionIDAllocator -->
<!-- source: internal/component/config/loader_redistribute.go -- redistributeBlocks, refuseDestination -->
<!-- source: internal/component/config/redistribute/registry.go -- RouteSource.InstanceRoutes -->

An entry with table `0` names no table. The orchestrator offers it to no consumer, an add
and a remove alike, and reports `doctor-redistribute-no-table` once for its batch. It never
reads `0` as the main table, because the route could be one of a network instance.
<!-- source: internal/plugins/redistribute/redistribute.go -- handleBatch, applyBatchOriginAS -->
<!-- source: internal/plugins/redistribute/table_diagnostic.go -- reportNoTable -->
<!-- source: internal/plugins/redistribute/held.go -- heldKey, retireEpisode -->
<!-- source: internal/component/config/redistribute/consumer.go -- ConsumerKey, RegisterConsumer, LookupConsumer -->
<!-- source: internal/component/config/redistribute/evaluator.go -- HasDestination -->
<!-- source: internal/core/rib/policy/rpki.go -- PublishLocalOriginAS, LocalOriginAS -->
<!-- test: internal/plugins/redistribute/table_scope_test.go TestRedistributionMainTableIsOneTable, TestRedistributionStaysInTable, TestReplayPeerPerTable -->
<!-- test: internal/component/config/redistribute/table_scope_test.go TestRedistributionConsumerPerTable, TestRedistributionRulesPerTable -->
<!-- test: internal/component/plugin/all/redistribute_parity_test.go TestEveryRedistributeProducerHasMainTableTest -->

<!-- source: internal/plugins/redistribute/replay.go -- replayCoordinator, onPeerUp, onConsumerRegistered, handleReplayBatch, ReplayID->target TTL map -->
<!-- source: internal/plugins/redistribute/redistribute.go -- watchConsumers, the observer and the startup sweep -->
<!-- source: internal/component/config/redistribute/consumer.go -- SetConsumerObserver, the registration announcement -->
<!-- source: internal/core/replay/replay.go -- shared Request token, Broadcast sentinel, IsReplay marker (all three replay hops) -->
<!-- source: internal/core/redistevents/events.go -- ReplayRequest (alias of replay.Request) + RouteChangeBatch.ReplayID + IsReplay -->
<!-- source: internal/component/config/redistribute/route.go -- ImportRule.Destination, destination-scoped Accept -->

### BGP accepted redistribution boundary

The orchestrator captures original protocol/instance/table and preference
metric before applying wire transforms. One `tableConsumerHub` registers a
single `OnOriginAdmissionLookup` callback on the orchestrator's connection
before SDK startup and allocates admission IDs from one shared monotonic
counter across the default (`254`) and every named-instance BGP consumer; each
consumer publishes its accepted snapshot under that shared hub and sends its
opaque ID (along with `network-instance` for named instances) through the full
update-route request. The engine resolves the ID
on the original accepting Process connection, validates the native build and
scope, then classifies the contribution as redistributed. Distance overrides,
including explicit zero, and the evaluator generation survive this boundary.

Consumer factories are constructed before SDK startup so callbacks are
declared at stage one; registry publication and replay wait for Started.
Exact removal includes protocol, source instance and table. BGP removes only
that accepted contribution; native OSPF/IS-IS consumers retain prefix removal.
The accepting adapter's exit retires its redistributed contributions while
the existing local/API keep-and-reoffer contract remains unchanged. Upstream
producer lifetime and replay stay within redistribution. The process protocol
documents the independent lookup and final-use checks.
<!-- source: internal/component/bgp/redistribute/admission.go -- accepted records -->
<!-- source: internal/component/bgp/reactor/origin_admission.go -- original connection and build checks -->
<!-- source: internal/plugins/redistribute/register.go -- construction and publication -->
A withdrawal with no registered source protocol leaves the destination
consumer unchanged and reports `doctor-redistribute-source-unregistered`.
Its bounded report queue belongs to the original SDK runtime, including
configuration apply and rollback; a replacement runtime supplies no reporter.
The queue worker sends accepted offers through the SDK in either placement;
reports the daemon accepts are listed by its recent-events doctor check. A
refused publication is logged under the same code. After the run
goroutine joins, queue stop closes reporting admission and drains accepted
reports before the original connection closes. This does not join every
copied event callback. An already copied late callback retains the stopped
original queue: its refused offer is logged with `report-error`, rather than
sent through a replacement runtime.
<!-- source: internal/plugins/redistribute/withdrawal_diagnostic.go -- reportUnknownWithdrawal -->
<!-- source: internal/plugins/redistribute/register.go -- runPlugin -->

`RedistConsumer.WithdrawRoute` answers an error when it cannot confirm the
removal. Every held record names the consumer instance (episode) that accepted
it. A re-registration moves the earlier instance's records aside rather than
forgetting them, so a Remove withdraws at that instance first and then at the
current one. A record leaves only on a confirmed withdrawal; an unconfirmed
one stays with its episode and is withdrawn there again by the next Remove of
the route or the next reload, and the same report queue carries
`doctor-redistribute-withdrawal-unconfirmed`. Every consumer call and report
runs with the held set's lock released.
<!-- source: internal/plugins/redistribute/held.go -- heldRoutes, retireEpisode, claimRemove, settleWithdrawal, withdrawClaim -->
<!-- source: internal/plugins/redistribute/withdrawal_diagnostic.go -- reportUnconfirmedWithdrawal -->
<!-- test: internal/plugins/redistribute/withdrawal_diagnostic_test.go TestUnknownWithdrawalReportsOriginalRuntime -->
<!-- test: internal/plugins/redistribute/withdrawal_diagnostic_test.go TestUnknownWithdrawalAfterReporterStopRefusesOriginalQueue -->


### Redistribute Origin ASN and Community

The redistribute payload carries two generic, protocol-agnostic attribute fields so a source can originate routes as a virtual router with its own identity: `RouteChangeBatch.OriginASN` (when nonzero the consumer emits the `origin igp origin-as <asn>` directive) and `RouteChangeBatch.Community` (a standard-community list rendered as `community [ ... ]`). `origin-as` is distinct from a verbatim `as-path`: the reactor applies the normal export rule to it, synthesizing AS_PATH `[asn]` for iBGP peers and `[localAS, asn]` for eBGP peers (`buildBatchASPath`/`writeASPath`), so an eBGP peer sees ze's own AS first (enforce-first-as safe). A verbatim `as-path` stays untouched (route-server transparency). Both fields default to zero/nil, so every existing producer stays byte-for-byte unchanged. The `as112` plugin is the first user: it announces its covering prefixes under a configurable origin AS (default 112) and community list, while the pipeline itself stays protocol-agnostic.

Origin AS also exists at per-entry granularity as `RouteChangeEntry.OriginAS`, because a source such as BGP carries a distinct origin AS on every best-path prefix that one batch-level `OriginASN` cannot express. The consumer prefers the per-entry `OriginAS` when nonzero and falls back to the batch `OriginASN` otherwise, so the as112 single-ASN case is unchanged. The BGP RIB-to-redistribute bridge (`EmitBestChange`/`convertBestChange`) populates it (plus the per-entry `Metric`) losslessly from the winning `BestChangeEntry`, and skips-with-a-warn (never silently drops) any best-change action it cannot map to add/remove.

Each route-change entry also carries its producer's `SourceInstance` and
optional `DistanceOverride`. `HasDistanceOverride` distinguishes an absent
override from the valid distance zero. The serialized keys are
`source-instance`, `distance-override` and `has-distance-override`, with zero
and false retained. These are original producer facts: import-policy tag and
metric transforms preserve them in `RouteEntry`. A producer metric remains
separate from BGP MED, which is emitted only for an explicit metric set.

Static and connected declare aggregate instance zero for a prefix. OSPF and
IS-IS project one selected route per prefix with its first next hop.
Their per-next-hop Loc-RIB slots do not identify that redistribution
projection. Kernel, AS112 and selected BGP retain aggregate instance zero.

IPsec assigns a nonzero instance to each original logical Child SA source.
It transfers that instance to the rekey successor, then publishes changed
selectors. Independent children retain different instances even with the same
interface and remote prefix. An SPI, interface ID or peer label is not that identity.

L2TP draws a separate instance for each route lifetime from a process-wide
sequence when the session's first family is installed: the IPv4 address, or
the IPv6CP interface identifier of a session with no IPv4. The instance is never
recycled within the process and is never derived from the tunnel or session
ID, so a reused session ID cannot alias an earlier contribution. Address and
framed-prefix add, replay and removal carry that same instance, even when two
sessions contribute the same prefix. The live record map is keyed by the
session's full subscriber identity, so equal session IDs on different tunnels
stay independent through assignment, replay and removal.

Static alone currently carries a configured per-route distance override on
this feed. Its named-table routes remain excluded. A route it sends states table
254, or the table of the network instance it is configured in.

The held comparison includes distance value and presence. Replay detects a
changed source preference even when tag, metric and next hop are unchanged.
This metadata does not certify a publisher or authorize BGP
intake. Exact source removal, accepted-record lookup and process-bound
admission remain part of the advertiser work in progress.
<!-- source: internal/core/redistevents/events.go -- RouteChangeEntry source-instance and distance fields -->
<!-- source: internal/core/redistevents/pool.go -- ReleaseBatch, poisonReleasedEntries -->
<!-- source: internal/plugins/static/inject.go -- emitRouteChangeID -->
<!-- source: internal/plugins/connected/connected.go -- announceID -->
<!-- source: internal/plugins/ospf/redistribute/source.go -- addEntry, emitDelta -->
<!-- source: internal/plugins/isis/redistribute/source.go -- addEntry -->
<!-- source: internal/plugins/isis/redistribute/ipv6.go -- emitDeltaFamily -->
<!-- source: internal/plugins/kernel/kernel.go -- emit -->
<!-- source: internal/plugins/as112/redistribute.go -- emit -->
<!-- source: internal/component/ike/engine/redistribute.go -- emitRouteChange -->
<!-- source: internal/component/l2tp/route_observer.go -- assign, emitAdd, emitRemove, reemitAll, emitFramedRoutes -->
<!-- source: internal/component/l2tp/route_source.go -- routeSourceSequence -->
<!-- source: internal/component/config/redistribute/consumer.go -- RouteEntry -->
<!-- source: internal/plugins/redistribute/redistribute.go -- dispatchEntryToConsumer -->
<!-- source: internal/plugins/redistribute/held.go -- sentRoute, newSentRoute, matches -->
<!-- source: internal/core/redistevents/events.go -- RouteChangeBatch.OriginASN/Community + RouteChangeEntry.OriginAS -->
<!-- source: internal/component/bgp/redistribute/producer.go -- EmitBestChange/convertBestChange lossless bridge (Metric + OriginAS, log-and-count unknown action) -->
<!-- source: internal/component/bgp/redistribute/consumer.go -- formatAnnounce -->

### FIB VPP

The `fib-vpp` plugin subscribes to `system-rib/best-change` and `(mpls-fib, entry)`
and programs VPP's FIB via the GoVPP binary API. Every IP route and labeled push
is installed through `ip_route_add_del_v2` under `fib-vpp`'s own VPP FIB source
`ze-fib-vpp`, so a restarted writer can mark and sweep unclaimed IP routes from a
previous run (`docs/architecture/fib/fib-vpp-route-ownership.md`). Single-path
MPLS pushes, and the withdrawal of one the writer holds, dispatch through
`processMPLSChange`. A route that loses its label takes the ordinary IP path, which
replaces the labeled one, while labeled or unlabeled ECMP
entries (`len(ECMPPaths) > 0`) dispatch through `addRichRoute` with per-path
uniform-mode MPLS labels (`applyPathLabels`). Label swap and pop entries from
LDP, RSVP-TE, OSPF-SR, and BGP EPE program VPP MPLS table 0 via `MplsRouteAddDel`
(both `eos` and `neos` entries) after creating table 0 explicitly with
`MplsTableAddDel`. Interface MPLS enable uses `SwInterfaceSetMplsEnable` through
the VPP interface backend. Plain IP and MPLS routes program and flush without a
persistent daemon state store; SRv6 service routes require durable state and are
refused and reported via the `fib-vpp-srv6` runtime doctor check when none is
configured.

`processEvent` maps the route table of each change to a VPP table once, with
`vppChangeOf`. The main table, `254`, is the VPP table `fib vpp table-id` names. The
table of a network instance is the VPP table of the same number. A route in any other
table, or one that names no table, is refused and logged, a withdrawal included. Every number past that point is a VPP table. Labeled
routes, like IP routes, are owned by prefix and VPP table.
<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf, vppTableOf -->

When `BestChangeEntry` carries rich fields (route type, metric, outgoing device,
weight or ECMP paths), or its route or gateway is in a VPP table other than the main
table's, the writer dispatches to `addRichRoute`. It maps route types to VPP path
types (`FIB_API_PATH_TYPE_DROP`/`ICMP_UNREACH`/`ICMP_PROHIBIT`), propagates declared
path weights to `FibPath.Weight`, attaches per-path uniform-mode label stacks,
programs the VPP table of the change, and builds multi-path routes with `NPaths > 1`.
The metric does not set the path weight.

Two other writers read the same events. `fib-dummy` holds routes by table and prefix,
and counts a change that names no table in `invalid-changes` without holding it.
`fib-p4` has one forwarding table, so it takes the changes of the main table and
refuses the rest, a change that names no table included.
<!-- source: internal/plugins/fib/dummy/fibdummy.go -- routeKey, applyBatch -->
<!-- source: internal/plugins/fib/p4/fibp4.go -- processEvent -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- processEvent, isSinglePathMPLS, processMPLSChange, hasRichFields -->
<!-- source: internal/plugins/fib/vpp/backend.go -- vppRichRoute, addRichRoute, applyPathLabels, routeTypeToVPP, toFibPath -->
<!-- source: internal/plugins/fib/vpp/routesource.go -- openRouteSource, sendRoute, markStale, sweepInstanceRoutes -->
<!-- source: internal/plugins/fib/vpp/mpls.go -- govppMPLSBackend, mplsBackend interface, createMPLSTable -->
<!-- source: internal/plugins/fib/vpp/doctor_srv6.go -- srv6CheckDecl, srv6DoctorFindings -->
<!-- source: internal/plugins/fib/vpp/register.go -- fib-vpp plugin registration -->

### Flow Export

The `flowexport` component is a registered component that loads only when a
`flow-export { }` config section is present. It exports interface counters and
per-flow records to external collectors over UDP (sFlow v5, NetFlow v9, IPFIX).
Counter export is driven by the `iface` rate tracker's snapshot callback rather
than its own poll loop, so it reuses the same 1s interface sampler. For BGP
next-hop enrichment (`enrichment { bgp true }`) the component consumes the RIB
best-change event so flow records can carry the destination prefix's next-hop.
<!-- source: internal/plugins/flowexport/exporter.go -- exporter, newExporter, rate-snapshot callback consumer -->
<!-- source: internal/plugins/flowexport/yang/ze-flowexport-conf.yang -- flow-export config surface -->

### Sysctl

The `sysctl` plugin centralizes kernel tunable management. Plugins declare required
defaults via `(sysctl, default)` EventBus events (e.g., fib-kernel declares forwarding=1).
Users override via YANG config or transient CLI commands. Three-layer precedence:
config > transient > default.

A known-keys registry (`internal/core/sysctl/`) provides metadata for validation,
tab completion, and description. Per-interface keys use `<iface>` templates to match
concrete interface names. Platform backends: Linux writes to `/proc/sys/`, Darwin uses
`sysctlbyname(3)`. Original kernel values are saved before first write and restored on
clean daemon stop.

`configApplier` brings the settings and the user profiles to a whole `sysctl`
section: at startup, at a reload, and when the reload runs the config operation of
`apply-ordering.md`. A reload applies the section that its verify delivered, never
the diff, whose keys are paths and which leaves out the settings that stay. One
apply takes that section, so an apply with no verify before it is refused. A
setting that the new section no longer holds falls back to its transient value,
then its default, then the original kernel value. A key whose config value the
kernel already has is not written again; values are compared number by number,
because the kernel prints tabs between them, and prints as decimal what a config can write as `0x1`. A failed apply, and a rollback, give back
the settings and the profiles of the old section. When a write of that undo fails,
the apply reports `sdk.ErrRunningConfigLost` and the rollback tries the key again. An
operation whose undo failed, or whose rollback was never asked for because its answer came
too late, is undone when its refused transaction completes.

An original is forgotten once it is back in the kernel, so a clean stop leaves a value
set by hand after that, and the next layer that takes the key saves the value of that
moment. An apply settles the removed settings, then saves the original of every key it
is about to write, and only then writes, the propagating keys first: a write of
`net.ipv6.conf.all.forwarding` changes every device, so an original read after it would
be Ze's own value. An original can still be such a copy, when the switch was held before the
device key was. The entry then names the switch (`copiedFrom`), and the value that the switch
has at that moment is given back, or its opposite for a key of `KeyDef.Inverts`. A write that the
kernel refuses leaves the layer as it was. It also leaves the kernel as it was: Linux stores the
numbers of a value one by one, so the store reads the key again and puts the old value back
(`takeBack`).

A key can be missing from the kernel because its device is not there: a card that is taken
out, or a device that Ze makes later, because this plugin starts before the interface
component. The value then waits in its layer (`startWaiting`), and nothing else is held up. The
kernel has under `default` each key that a device can have, so a typing error in the last part
of a key is refused at a commit (`comesWithDevice`, `absentSettings`). At a start nothing that
the kernel lacks, or that the kernel or the registry refuses, is an error, because a commit
accepted that config (`applyConfigAtStart`). A value that `Validate` refuses is never written.
A setting that waits is in the snapshot of a commit with its reason, so a rollback lets it wait
again and does not write it. The start also notes each value that it let wait (`store.started`):
when a commit is rejected after its end, the transaction that brings the old config back is
accepted with that value.

Three moments end the wait. When every plugin has started, `allStarted` writes the values of
the devices that Ze made: the interface component listens for new devices only after it made
its own, so no event tells of those. The end of each commit does the same (`complete`). Only
then is a setting that still waits reported, once,
under `doctor-sysctl-not-applied`. Later, one worker (`watchDevices`) hears the interface events
`created`, `up` and `down`. A created device gets every value that a layer holds for it, and
the value it came with becomes the original. The third moment is the next apply.
<!-- source: internal/component/sysctl/config_apply.go -- configApplier, applyCandidate, replaceProfiles, complete -->
<!-- source: internal/component/sysctl/sysctl.go -- applyConfig, applyConfigAtStart, settle, copySource, sameValue, rollbackConfig -->
<!-- source: internal/component/sysctl/absent_settings.go -- absentSettings -->
<!-- source: internal/component/sysctl/waiting.go -- comesWithDevice, startWaiting, writeHeld, allStarted -->
<!-- source: internal/component/sysctl/devices.go -- watchDevices -->
<!-- test: internal/component/sysctl/waiting_test.go -- TestSettingFollowsItsCard -->
<!-- test: internal/component/sysctl/config_apply_test.go -- TestReloadAppliesTheWholeSection -->

`sysctl.Read` (`backend.go`) is the one exported read, for a component that reports a
tunable it does not manage: the path MTU diagnostic reads `tcp_mtu_probing` and
`route.mtu_expires` through it. It answers the kernel's current value through the
platform backend, so the key-to-path mapping (`keyToPath`, `backend_linux.go`) keeps
one declaration, and a platform with no backend or a key the kernel does not hold
answers an error rather than an empty string.
<!-- source: internal/component/sysctl/backend.go -- Read -->
<!-- source: internal/component/sysctl/backend_linux.go -- keyToPath -->

Two sources can ask for the same default. The entry keeps every other source's
claim when a later one takes effect (`entry.shadowed`), and clearing a source
hands the key to a claim that remains, the lowest-sorting source first, before
it falls back to the original kernel value. fib-kernel and the interface
component both declare `net.ipv6.conf.all.forwarding=1`, so the interface
component withdrawing its claim leaves IPv6 forwarding on while fib-kernel runs.
Two sources that ask for different values are reported under
`doctor-sysctl-default-conflict`, unless the config sets the key: a config value
that replaces a default is normal, so it is logged at Info. A value that Ze cannot
put back is reported under `doctor-sysctl-write-failed`.
<!-- source: internal/component/sysctl/sysctl.go -- dropDefaults, setDefault -->
<!-- source: internal/component/sysctl/problems.go -- warnDefaultConflict, warnWriteFailed -->

Linux has some values under two names: `net.ipv4.ip_forward` is
`net.ipv4.conf.all.forwarding`, and a neighbor table has `retrans_time`,
`base_reachable_time` and `unres_qlen` beside the same value in a finer unit (`_ms`,
`_bytes`), as has `net.ipv6.route.gc_min_interval`. The second name declares the first (`KeyDef.SameAs`), and the store keeps one entry
for both, under `sysctlreg.Canonical`. So a layer wins over a lower one that uses the other name,
and a name that goes writes nothing while the other one is held. Each layer keeps the name it
used, and its value is written under that name, because two names can count in two units
(`KeyDef.OtherUnit`). The original is read and given back under the canonical one. A commit with
two values for one kernel value is refused (`refuseTwoNames`). A start takes one of them
(`goesBefore`) and reports the other, as it does a setting with no value (`tellUnused`).
<!-- source: internal/core/sysctl/known.go -- KeyDef.SameAs, Canonical -->
<!-- source: internal/component/sysctl/names.go -- oneNameEach, goesBefore, refuseTwoNames, tellUnused -->
<!-- test: internal/component/sysctl/two_names_linux_test.go -- TestForwardingStaysWhileOneOfItsNamesIsHeld -->

A known key can declare the per-interface templates into which the kernel copies a
write of it (`KeyDef.Propagates`), the keys that such a write sets to another
value (`KeyDef.AlsoWrites`), and those that it sets to the opposite (`KeyDef.Inverts`). Linux copies a write of `net.ipv6.conf.all.forwarding`
or `net.ipv4.conf.all.forwarding`, which `net.ipv4.ip_forward` is another name of,
into every device's `forwarding` and into `default.forwarding`. The IPv6 write of 0
also zeroes every `force_forwarding`, and the IPv4 write sets
`conf.all.accept_redirects` to the opposite value (`net/ipv6/addrconf.c`
`addrconf_forward_change`, `net/ipv4/devinet.c` `inet_forward_change`). Under
`net.ipv6.conf.all`, `disable_ipv6`, `ignore_routes_with_linkdown`, `addr_gen_mode`
and `force_forwarding` are copied too.

Linux copies a key of `net.ipv4.conf.default`, `net.ipv4.neigh.default` or
`net.ipv6.neigh.default` into each device whose own key was never written, except
`forwarding`, `disable_xfrm`, `disable_policy`, `promote_secondaries` and
`drop_unicast_in_l2_multicast` (`devinet_copy_dflt_conf`, `neigh_copy_dflt_parms`). No key
declares that: `copyTemplates` derives it from the name. Linux stops those copies once Ze
wrote the device key, so a device that Ze let go of while it held `default` still gets
the next value of `default` from Ze (`follow`), unless somebody set another one by hand.

A write of 0 to `net.ipv6.conf.all.forwarding` clears the `force_forwarding` of every device,
also when the value was 0 before, and leaves `all.force_forwarding` as it is
(`KeyDef.ZeroClears`). So the store writes nothing when the kernel has the value already, and a
restart of Ze stops nothing. When the value does change to 0, the store reads the devices first
and writes theirs back at once (`clearedDevices`): while Ze manages `all.force_forwarding` and it
is on, and always when it gives a value from before Ze back. Linux clears them within its own
write, so the moment between the two writes cannot be avoided. When a device refuses its value,
the switch gets its old one back and the operation fails. A kernel can also have
`all.force_forwarding` at 1 and devices at 0. An apply repairs each such device that no layer
holds, through the key of the device (`fillDevices`): a 0 in the `all` key would stop the others.
The switch is settled before `all.force_forwarding`, so it comes on before the force goes.

Every store write goes through
`store.put`, which after such a write re-applies each matching key the store
manages (a unit's `forwarding false`, a config value) whose kernel value
changed. The kernel's copy stands on every other device and on `default`, as
FRR and VyOS let it: with `all.forwarding` 1 Linux forwards IPv6 arriving on
any device (`ip6_forward` reads `all.forwarding` or the ingress device's
`force_forwarding`), so a device that takes the router role with it is
consistent. A managed key whose value did not change is not rewritten, because
the kernel flushes Router Advertisement default routes on every write of 1 to a
`forwarding` key. On clean stop the propagating keys are restored first, so
per-device originals are the last write. The interface component holds the
IPv6 switch on while any unit sets `ipv6 forwarding true`
(`applyIPv6ForwardingSwitch`).
<!-- source: internal/core/sysctl/known_linux.go -- Propagates, Inverts, ZeroClears, SameAs -->
<!-- source: internal/component/sysctl/write.go -- put, takeBack, clearedDevices, fillDevices -->
<!-- source: internal/component/sysctl/sysctl.go -- reapplyManaged, sortForSettle, follow, restoreAll -->
<!-- test: internal/component/sysctl/two_names_linux_test.go -- TestNothingIsWrittenWhenTheKernelHasTheValue -->
<!-- source: internal/component/sysctl/device_key.go -- copyTemplates -->
<!-- test: internal/component/sysctl/default_copies_test.go -- TestDeviceLosesTheDefaultOfZe -->

A known key can also declare a value its type admits but Ze cannot run with
(`KeyDef.Constraint`). `Validate` runs it after the type and range check, so the
refusal reaches config verify, config apply, a transient `set sysctl` and a
plugin default without any caller naming the key. `net.mpls.ip_ttl_propagate`
refuses 0: fib-kernel pushes labels with no tunnel TTL, and with 0 Linux writes
`net.mpls.default_ttl` into every pushed label instead of the IP TTL, against
RFC 3032 Section 2.4.3 (`docs/architecture/mpls/mpls-kernel.md`).
<!-- source: internal/core/sysctl/known.go -- KeyDef.Constraint, Validate -->
<!-- source: internal/core/sysctl/known_linux.go -- refuseMPLSTTLNoPropagate -->
<!-- source: internal/component/iface/config_sysctl.go -- applyIPv6ForwardingSwitch -->

A profile registry (`internal/core/sysctl/profiles.go`) holds named collections of
kernel tunables. Five built-in profiles (dsr, router, hardened, multihomed, proxy) are
registered at init time. User-defined profiles are registered from sysctl config at
load/reload time. Profiles are applied per interface unit via `sysctl-profile` leaf-list
in the iface YANG schema. The iface plugin resolves profiles, substitutes `<iface>`
templates, and emits settings as `(sysctl, default)` events, one for each kernel value. The
`clear-profile-defaults` event before them names those keys (`next`), and the store does not
give them their original in between: an interface would stop to forward at each commit. The
leaves of the units are sent in the same way, under the source `interface:<device>`, and the
firewall sends its global options so (`clear-source-defaults`, which has `next` too). The values
are gathered for each device, because units with no `vlan-id` share one (`unitsByDevice`). A leaf
wins over a profile, and only the winner is sent. A clear event with no `next` gives back what the
config no longer names, also for a device that only the previous config has. A conflict table
(`internal/core/sysctl/conflicts.go`) warns when incompatible keys are active on the
same interface (e.g., arp_ignore + proxy_arp).
<!-- source: internal/component/sysctl/sysctl.go -- store, three-layer precedence -->
<!-- source: internal/core/sysctl/known.go -- known-keys registry -->
<!-- source: internal/core/sysctl/profiles.go -- profile registry, builtinProfiles -->
<!-- source: internal/core/sysctl/conflicts.go -- conflict table, CheckConflicts -->
<!-- source: internal/component/sysctl/register.go -- plugin registration, EventBus wiring -->
<!-- source: internal/component/iface/config_sysctl.go -- applySysctlProfiles, applyDeviceSysctls, unitsByDevice, clearLeafDefaults -->
<!-- source: internal/component/firewall/engine.go -- emitGlobalOptionsSysctlDefaults -->
<!-- source: internal/component/sysctl/sysctl.go -- clearProfileDefaults, clearSourceDefaults -->

A write-guard registry (`internal/core/sysctl/guard.go`) lets a component refuse a
transient write that would break it, without the sysctl component naming that
component. A guard registers under its component's name with `RegisterWriteGuard`,
and the store runs every guard through `CheckWrite` before a transient value reaches
the kernel; the first refusal is returned to the `set sysctl` caller. Config writes
are not guarded here: the same component refuses them at config verify. The vrrp
plugin registers one that refuses turning proxy ARP on for a device a running IPv4
VRRP group uses (`docs/guide/vrrp.md`).
<!-- source: internal/core/sysctl/guard.go -- RegisterWriteGuard, CheckWrite -->
<!-- source: internal/component/sysctl/sysctl.go -- setTransient -->

The `(sysctl, default)` event tells its sender nothing: a write that fails is only logged, and
a setting of an absent device waits. A component that must know the result calls `SetDefaultNow`
(`internal/core/sysctl/default_now.go`) instead. The running sysctl plugin registers the function
behind it and removes it when it stops. The call sets the same default as the event does, so a
transient or a configured value still wins, and a device that is made again gets its values again.
Then it reads the kernel, writes the value in effect when the kernel does not have it, and reads it
back. It returns nil only when the kernel has that value. A missing device is an error, and the
default then waits as it does after the event, until its source is cleared. With no sysctl plugin
in the process the answer is `ErrDefaultNowNotRegistered`, and nothing was written.
<!-- source: internal/core/sysctl/default_now.go -- RegisterDefaultNow, SetDefaultNow, ErrDefaultNowNotRegistered -->
<!-- source: internal/component/sysctl/default_now.go -- setDefaultNow, serveDefaultNow -->
<!-- test: internal/component/sysctl/sysctl_test.go -- TestDefaultNowReturnsTheWriteError, TestDefaultNowKeepsOperatorValue -->

---

## 17. Implementation Priority

1. **Implement RIB with pools** - Per-attribute-type deduplication
2. **Unified parser** - Family-specific NLRI builders
3. **Remove duplicates** - Share UPDATE parsing between message.Update and WireUpdate

---

## 18. Config Transaction Protocol

<!-- source: internal/component/config/transaction/orchestrator.go -- TxCoordinator -->

Config changes (SIGHUP, CLI commit, API) use a bus-based transaction protocol
with verify, apply, and rollback phases. The engine orchestrates; plugins participate
via bus events.

| Phase | Engine publishes | Plugin responds | On failure |
|-------|-----------------|-----------------|------------|
| Verify | `config/verify/<plugin>` (filtered diffs) | `config/ack/verify/ok` or `failed` | Abort (no apply) |
| Apply | `config/apply/<plugin>` (diffs + deadline) | `config/ack/apply/ok` or `failed` | Rollback all |
| Commit | `config/committed` | Close section rollback gates; keep operation undo | A later operation-commit failure reverses applied operations |
| Rollback | `config/rollback` | `config/ack/rollback/ok` | Restart if broken |
| Whole-reload acceptance | `config-complete` callback to declared owners, then `config/accepted` notification | Acknowledge cleanup of the captured transaction | Candidate remains active; return the finalization error |

Transaction exclusion: one transaction at a time. CLI/API rejected during active
transaction. SIGHUP queued and replayed after completion.

Plugin SDK provides a `Journal` for rollback: `Record(apply, undo)` during apply
and `Rollback()` to replay undos in reverse. BGP and interface operation owners
retain journals through operation commit and outer publication. On outer
rejection, one schedule under one rollback deadline restarts the owners removed
with acknowledgement and undoes the retained owners' original operation tokens
in reverse applied order. Each removed owner starts after the undo of the
retained owners it depends on and before the undo of those that depend on it;
a cycle through a removed owner, or an order the fixed undo sequence cannot
satisfy, is refused before anything runs. A sent inverse consumes its journal
and is never sent again; one never sent stays owed.
Dependent coarse section-owned services are reconstructed after every inverse.
Reconstruction retains the full diff but excludes retained owners' declared
operation roots; acknowledged removed owners still use normal reconstruction.
A session-bound source lifecycle MUST hold admission, epochs and pins through
all restoration stages and republish eligibility only after old filters are acknowledged.
Generic infrastructure rollback does not supply that source barrier.
`OnConfigComplete` acknowledges undo release after the irreversible accepted
decision. Captured process and connection identities are checked before dispatch
and after a successful callback, so in-flight replacement invalidates the
receipt and no successor receives an old completion. Completed duplicate calls
return the recorded outcome, and concurrent receipt waits are bounded. The
existing accepted event is a notification, not that receipt.
<!-- source: internal/component/plugin/server/reload_tx.go -- DeferReloadAcceptance, completeBatches -->
<!-- source: internal/component/plugin/server/reload_recovery_schedule.go -- restoreOriginalJournals, planRecoverySchedule -->
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnConfigComplete -->

Full protocol: `config/transaction-protocol.md`. Per-plugin wiring: `spec-config-tx-consumers`.

## 18a. BGP Peer Reload: Swap or Restart

<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- peerSettingsSwapPlan, hotSwappableSettings, applyHotSwappableSettings -->

A reload diffs each configured peer against the running one and takes one of three
branches. `peerSettingsEqual` (`reactor_api.go`) compares every field of
`PeerSettings`, so a field nobody classified still counts as a change. The two
policy fields, `ImportPolicy` and `ExportPolicy`, compare by what they decide
(`Policy.SameDecisions`) and by their implied entries (`Policy.Implied()`), never
structurally: a reload rebuilds every chain, and a rebuilt chain holds new
evaluator funcs, which `reflect.DeepEqual` never finds equal, and a refused
counter live traffic moves. `peerSettingsSwapPlan` names a policy field as a
restart reason by the same comparison (`policiesEqual`). The existing
classification below holds for every field.
<!-- source: internal/component/bgp/reactor/reactor_api.go -- peerSettingsEqual, policiesEqual -->

| Branch | Condition | Effect on the session |
|--------|-----------|----------------------|
| No change | the two structs compare equal | nothing happens, and nothing is logged |
| Swap | every difference is in a field a running session re-reads or republishes | the FSM, the TCP connection and the negotiated capabilities all survive |
| Restart | any other difference | the peer is removed and re-added, and one log line names every field that forced it. The session first reads a Cease with RFC 4486 Section 4 subcode 6 "Other Configuration Change"; a peer the configuration no longer holds reads subcode 3 "Peer De-configured" instead |

`hotSwappableSettings` is the swap set, and it is a SUBTRACTION from the whole
struct rather than a list of what matters. The swap includes `ImportPolicy`,
`ExportPolicy`, `PrefixUpdated`, `StaticRoutes`, `Description` and `AdminShutdown`.
`Bus` also qualifies for a receive-only feed change, and `BFD` for a non-strict
opt-in (both below). `Description` is the operator's label for the peer: no
session and no datapath reads it, and its one reader, the peer snapshot
`show bgp peer` answers from, takes it through the guarded `Peer.Description` on
each call, so the swap republishes nothing. An
`ImportPolicy` swap that removes an Established session's last accepting
import policy is a coordinated transaction step of its own: input pauses, the
route owners invalidate and either restore or finalize, and the section path
refuses it (`docs/architecture/behavior/peer-lifecycle.md`, "In-place import
invalidation"). Every other field forces a
restart, so a field added to `PeerSettings` tomorrow is restart-scoped until
somebody classifies it on purpose. A wrongly restarted session is visible and
self-healing; a session left running on settings nobody checked is silent.

The static route set needs delivery to the wire, not only a field swap.
`deliverStaticRouteDelta` (`peer_static_wire.go`) makes it swappable: it announces the routes the
running session does not hold, withdraws the ones the configuration no longer
names, and leaves an unchanged route alone. The difference is computed against
what the connection was SENT (`Peer.staticWire`), not against the previous
configuration, because RFC 4271 Section 4.3 identifies a withdrawn route in the
context of the connection it was advertised on: a route the configuration named
and next-hop resolution refused never reached the wire, and is never withdrawn. A
route whose prefix stays and whose attributes change is announced and not
withdrawn, because RFC 4271 Section 3.1 has the second advertisement replace the
first.

<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- deliverStaticRouteDelta, staticRouteDelta -->

A peer's compiled bus filter is swappable for one kind of change only: a
RECEIVE-ONLY change that neither adds/removes a route-pushing send permission
nor adds `bgp:open` delivery. The rule reads the compiled filter, never who
wrote it (whether on the peer's `bus` block or centrally in `bus { endpoint |
participant }`), with one exception: a peer's own `bus` block that takes
`bgp:open` away restarts the session, where a central block that does the same
swaps. A change that alters route-pushing send permissions restarts,
because the endpoint can put routes into the session's initial routing update
and `Peer.initialUpdateReporters` counts it (`MayPushRoutes`). A change that
adds `bgp:open` delivery restarts, because only a new session produces an OPEN
the endpoint can be shown. A dynamic peer takes the same swap. The reload's
dynamic step (`reconcileDynamicGroupsJournaled`) builds the settings the old
and the next template give the peer's address and hands that pair to
`peerSettingsSwapPlan`, so a receive-only bus filter change on a dynamic group
swaps on the running dynamic peers, and a change the session cannot take
restarts them.

`BFD` is swappable when neither the running nor the next opt-in runs strict mode
(`bfdOptInStrict`). A non-strict peer's BFD client runs beside the session and
changes nothing the session negotiated, so the apply delivers the opt-in by
moving the client (`Peer.applyBFDOptInChange`): it is opened on an Established
peer, released when the opt-in is removed or set `enabled false`, and released
and opened again when the request it sends changed (the profile, the mode, the
local address). A peer that is not Established only takes the opt-in, which the
FSM's start on entry to Established then reads. Strict mode lives in the OPEN
(capability 74) and in the OpenConfirm gate, which only a new session can apply,
so any change with strict mode on either side restarts and the log names `BFD`.
Every reader of a running peer's opt-in, the session's included
(`Session.bfdOptIn`), goes through the `p.mu`-guarded `Peer.bfdSettings`. A
dynamic group's template takes the same rule through the same plan.

<!-- source: internal/component/bgp/reactor/peer_bfd.go -- bfdOptInStrict, Peer.bfdSettings, Peer.applyBFDOptInChange -->

The apply delivers a binding change in an order (`Peer.applyHotSwappableSettings`).
It judges the session up only once the FSM's own `state up` returned
(`Peer.announceEstablished` marks the session's up phase, under the reactor lock
the republish holds): that up reads the delivery graph when it is delivered, so
a process attached before it starts receives it and needs no second one.

1. A process whose kept binding changed grant is detached first: the running
   list is written without it, the delivery graph republished, and the process
   told the peer is down (`EventDispatcher.OnPeerUnbound`). From here on it is an
   attached process like a new one.
2. Each attached process granted the state event is told the session is up, by a
   state event with reason `attached` (`EventDispatcher.OnPeerBound`), then the
   negotiated event if granted. The up carries no initial-replay token and arms no
   peer-up barrier, and the claimed roles on it are judged over every process the
   peer feeds. The delivery waits for every acknowledgement, and the graph still
   lacks the new edges, so no message of the session reaches a process before
   its up. From before the up until step 3 has republished the graph, the peer
   accepts no further UPDATE (`Peer.holdReceive`), so the last UPDATE the up names
   is the last one the process is not fed.
3. The bindings are written and the graph republished, and the session's
   phase is read under the same reactor lock. The session's close marks it
   closing (`Peer.announceClosed`) under that lock BEFORE its FSM down reads
   the graph, so a down that read the graph without the new edges always
   leaves the mark for this read to see. If the session is marked closing, or
   is gone and nothing has started announcing its successor (the peer's run
   cleared it, or published a next session whose FSM up has not begun or which
   is itself closing), the attached processes are told down again and nothing
   else is done: the session is going away on its own, so it is not caught
   up, and nothing is restarted, because the successor reads its edges from
   the graph just published. If the session is gone and its successor's FSM up
   has already started, that up read the graph without the new edges, so the
   attached processes are told down again and the successor restarts. The
   restart names the successor: its teardown ends that session only, and a
   teardown still queued when a later session holds the peer is dropped by
   the drain, so a restart never ends the session after the one it was
   decided for. Otherwise, if the session's up phase moved inside the window, its
   Established state changed without a close, or the FSM up was being
   delivered when the apply began, the attached processes are told down again
   and the session restarts. A session published when the apply found none
   restarts too, because its up read the graph on an unknown side of the
   publish. Either way no process holds an up for a session that is gone, or
   two ups.
4. Processes that lost their binding are told the peer is down for them alone,
   whenever any up for the session may have reached them, including when the
   session closed after the republish, so they drop its routes while the others
   keep them. Each attached process of a session that is still Established and
   not closing is caught up in the directions its grant covers
   (`Session.feedDirectionsCatchUp`).

| The grant | The session | Catch-up |
|-----------|-------------|----------|
| carries no route (`state`, `negotiated`, `keepalive`, `notification`, `refresh` only) | any | none |
| covers routes this speaker sent (`update-sent`, or bare `update`) | advertised a route (`Session.advertised`, read by `Peer.hasAdvertised`) | restart: nothing re-sends them |
| covers routes the peer sent | announced no route (`Session.receivedRoute`) | none |
| covers routes the peer sent | announced routes, the peer advertised Route Refresh | one ROUTE-REFRESH per negotiated family (RFC 2918 Section 3), after the up and the republish |
| covers routes the peer sent | announced routes, the peer cannot re-send them | restart |

The plan asks this question first, and the apply asks it again after the
republish, because the peer can announce its first route, or this speaker
advertise one, in between. A plugin-registered receive type counts as carrying
routes. A changed grant on a route-consuming process makes it drop that peer's
routes on the down and re-learn them as the ROUTE-REFRESH re-sends them. Where
that process forwards between peers (`bgp-rs`, `bgp-rr`), the other peers see
the routes withdrawn and announced again; `bgp-rib` forwards nothing between
peers, so its own purge reaches no other session. On source DOWN the route
server schedules reconciliation for the departing source owner and connection.
The RIB can return a surviving path or a withdrawal. For an unlimited
ADD-PATH destination it reads the sent inventory for that destination owner
and family to identify the path IDs to withdraw. An empty sent inventory
cannot supply those IDs: when `bgp-rib` recorded nothing sent to that
destination (neither an active entry nor prior ADD-PATH tracking in
`ribOutMultipleIDs`), `recoveryRoutes` answers WITHDRAW with no identifier,
logs a coded `Warn`, and raises a transient
`doctor-bgp-recovery-destination-untracked` issue via `issuequeue`
(`reportRecoveryDestinationUntracked`), naming the destination and family
so operators see that stale routes may remain until the peer resets or
attaches to `bgp-rib`. A destination without ADD-PATH, or
with a PATHS-LIMIT, is decided from the reactor's own record of what it
advertised and needs no sent entry.
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleStateDown, handleUpWithoutReplay, sendBatchedWithdrawals -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryRoutes, recoverySentAddPathLocked -->
<!-- source: internal/component/bgp/plugins/rib/doctor_runtime.go -- reportRecoveryDestinationUntracked -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- queueRecoveryOutcome -->

<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- onlyReceiveOnlyBusDiffers, busFeedDeliverable, Session.feedDirectionsCatchUp, Peer.bindProcesses, Peer.catchUpBoundProcesses, Peer.announceClosed -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- applyHotSwappableSettings -->

A withdrawal is built from the ANNOUNCEMENT the peer received and then rewritten
by `message.SynthesizeWithdraw`, which moves the NLRI into the Withdrawn Routes
field for IPv4 unicast and turns `MP_REACH_NLRI` into `MP_UNREACH_NLRI` for every
other family. One code path therefore serves a VPN route, a labeled-unicast route
and a plain prefix. `Peer.staticMu` serializes the initial send against the reload
delta, so the two writers of one peer's route set never interleave and a
withdrawal cannot precede the announcement it takes back.

Capability edits require `negotiationOutcomeUnchanged` (`peer_settings_negotiation.go`).
The probe builds a candidate OPEN from the new settings and one plugin snapshot
using `buildOpenFromSnapshot`. It negotiates both offers against the peer's
advertised capabilities and compares their results. It also checks the OPEN
header, since changing an AS or Identifier can affect the peer without changing
Ze's negotiated capabilities.

Both calculations use the identity retained with the original OPEN in
`preparedOpen`. `preparedOpen.judgedPeerAS` resolves the peer AS, and
`PeerSettings.isIBGPWith` supplies the iBGP verdict. Neither calculation infers a
different identity from the proposed capabilities.

An identical outcome and header let the session continue under the new
configuration. Missing or unparsable OPEN inputs force a restart. RFC 5492
Section 2 gets the peer's capabilities from its OPEN, so a changed capability
takes effect through another OPEN.

<!-- source: internal/component/bgp/reactor/peer_settings_negotiation.go -- negotiationOutcomeUnchanged, openHeaderEqual -->
<!-- source: internal/component/bgp/reactor/session_open_proposal.go -- judgedPeerAS -->

The swap writes onto the struct the peer points at, under `p.mu`, rather than
replacing the pointer: `Session` holds its own copy of the same pointer, so
replacing it would leave every `s.settings` reader on the old struct. Cross-goroutine
readers of the swappable fields go through the `p.mu`-guarded accessors
`Peer.ImportPolicy`, `Peer.OldestPrefixUpdated` (`peer.go`) and
`Peer.bfdSettings` (`peer_bfd.go`), and the egress
snapshot and the prefix-stale alarm are rebuilt after the lock is released.

OPEN identity has a separate lifetime. `prepareOpen` captures a locked settings
snapshot with its exact message and plugin declarations, and admission and
negotiation use that immutable proposal. A dynamic incumbent's later AS publication
cannot change a pending candidate's already-prepared identity. The AS a dynamic
member learned is in that snapshot only while the session it came from is
Established (`openingSettings`, `docs/architecture/behavior/peer-lifecycle.md`,
"The AS a dynamic member learned"). This snapshot does
not replace the Session's shared settings pointer or freeze live policies.
<!-- source: internal/component/bgp/reactor/session_negotiate.go -- prepareOpen, openSettingsSnapshot -->
<!-- source: internal/component/bgp/reactor/session_open_proposal.go -- preparedOpen -->

Reload checks every retained connection's frozen plugin offer, including a
pending incoming Session and a typed handoff waiting for the next cycle. Those
identities are captured together under the peer lock and checked after it is
released. The Session's admitted remote OPEN is visible to this check before
negotiation advances; a changed capability the remote did not advertise can
remain. A hidden constructor checks after construction and before takeover,
and incoming selection checks after any blocking policy callback. A stale
candidate cannot silently become the selected offer after the reload.
<!-- source: internal/component/bgp/reactor/incoming_plugin_capabilities.go -- snapshotOpenSessions, reconcilePluginOffers -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- validateOpenLocked -->
<!-- source: internal/component/bgp/reactor/session_open_admission.go -- selectNegotiationEpoch -->

An import-policy change applies to routes received AFTER the swap and does not
re-run policy over already-imported routes. An export-final transition also
reconciles affected route kinds through `reconcileExportFinalKinds`. The
ordinary selecting owner reoffers current learned selections and settles final
receipts. A learned-only rejection retires recorded learned output while local
origins remain untouched. A local disposition change also rechecks admitted
local selections and reconciles configured routes. Explicit RS/RR and
authorized Adj-RIB-In self-replay keep their retained-source restoration path.

Committed export-policy edits (filter chains, built-in `next-hop:*` steps,
compiled conditions, or `defaults attribute`) and external egress
filter-definition edits reconcile previously advertised routes on affected
established peers and keep sessions up. During apply and rollback, BGP advances
export watermarks synchronously and stages affected peers per transaction
(`recordPendingExportReconcile`). Egress filter plugins emit
`bgp:filter-definition-changed` with `phase: "apply"` or `"rollback"` to
advance watermarks and send no UPDATEs. Once the reload commits
(`CompleteExportReconcileTx` or commit-phase `bgp:filter-definition-changed`),
the reactor enqueues each affected established peer onto its single long-lived
coalescing worker (`runExportReconcileWorker` in `policy_reload_reconcile.go`).

The worker reconciles four route classes for each queued peer:
- Peer-configured local routes (`reconcileConfiguredRoutes`).
- Ordinary selected destinations (`reconcileSelectedExport` in `bgp-rib`).
- Non-selected RS/RR destinations (`replayNonSelectedRoutes` over
  `bgp-adj-rib-in` and FlowSpec), the retained routes of a source whose session
  has ended included.
- Non-selected local `bgp-rib` `ribOut` entries (`reconcileLocalRIBOutExport`
  through hidden `request bgp rib reconcile-export-local`).

The RS/RR pass and the request for the local entries run in the destination's
network instance. The replaying process is chosen from the bus grants of that
instance, and the pages, the FlowSpec rules, the relay and the receive gate are
all read there.

**Routes of an ended source.** The store still holds routes of a source whose
session has ended while a process retains them (graceful restart). The pass
relays each page in its order, cut into runs (`policyReloadWalk`):

| Source of the run | What the pass does |
|-------------------|--------------------|
| Session up | Relays the run as before, without a bound request |
| Session ended, retained by the replaying process | Relays the run as one bound request, under that process's lease and the deadline of the pass |
| Session ended, no retained lease of that process | Leaves the routes out and goes on. Nothing is sent and no failure is reported |

A session or a lease can end while its run is relayed: before the source is
looked up, before the request is staged, or before the write. So after a refusal
the pass asks for the state of each source again. If one changed, the run is cut
again and relayed in its new state, and a route the peer already holds is not
sent twice. Any other refusal ends the pass as a failure, and so do the end of
the destination's session and the deadline.

At a peer without ADD-PATH, a retained route that such a pass offers is decided
as follows:

| The route | Who decides |
|-----------|-------------|
| The process that answers elections (`bgp-rib`) receives its source, and the end of its session was delivered to every plugin | The election, under the same conditions as for a live route: another source holds the prefix, an earlier election or withdrawal is recorded for it, or an election is due. With none of them the route is written at once |
| The end of its session is still being delivered | The writer: an election passes over the route until then |
| No process that answers elections receives its source | The writer |

Where the writer decides, it sends the route when no other route holds its
prefix at the peer, its own earlier withdrawal included. It leaves the route out
when another source holds the prefix or when an election for it is already due.
In every case it leaves the route out when a newer session of the same source
holds the prefix. A live route offered later in the same pass meets the retained
one, and the election decides between them.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- offersRetained, electsRetained, leavesRetained, newerSessionHolds -->
<!-- test: internal/component/bgp/reactor/policy_reload_election_test.go TestPolicyReloadSendsRetainedRouteThroughElection -->
<!-- test: internal/component/bgp/reactor/policy_reload_retained_election_test.go TestPolicyReloadRestoresRetainedRouteWithoutElection, TestPolicyReloadRetainedRouteYieldsToLiveSource -->

When several processes replay to one peer, a route counts as replayed only after
one of them relayed it. A route the first process leaves out is therefore
offered to the next, which may retain its source.

The re-advertisement after an interface or neighbor change uses the same walk,
but always sends the whole family
([interface event reactions](bgp/interface-event-reactions.md)).
<!-- source: internal/component/bgp/reactor/policy_reload_relay.go -- policyReloadWalk, relayRetainedRun -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- validationInstance -->
<!-- test: internal/component/bgp/reactor/policy_reload_ended_source_test.go TestPolicyReplayRelaysEndedSourceUnderLease -->

Rolled-back reloads discard staged peers and send no UPDATEs, except to a peer that is
owed the routes of a source left out during the transaction (`oweExportReconcile`). Unaffected peers
stay silent, and fail-closed filter errors preserve held routes.
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- applyHotSwappableSettings, applyHotSwappableSettingsTracked -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds, replayNonSelectedRoutes -->
<!-- source: internal/component/bgp/reactor/policy_final_kinds.go -- reconcileSelectedExport -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- runExportReconcileWorker, reconcilePeerExportPolicy, reconcileLocalRIBOutExport, CompleteExportReconcileTx -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- reconcileConfiguredRoutes -->
<!-- source: internal/component/bgp/reactor/reactor_filter_events.go -- onFilterDefinitionChanged -->

## 19. Component Boundaries

Each component under `internal/component/` is independently removable.
Cross-component coupling follows a strict hierarchy:

| Component | Allowed imports (other components) |
|-----------|-----------------------------------|
| aaa | config, config/loginservice, plugin/registry |
| ai | command, plugin, plugin/dispatch (always-on zero-Fantasy seam; default-on `ze_ai` gate `internal/component/ai/runner` imports `ai` and `charm.land/fantasy`) |
| api | aaa, audit, cli/contract, command, config, config/confirm, config/loginservice, config/yang, plugin |
| authz | aaa, config/yang (schema registration) |
| bgp | config, plugin, plugin/busgraph, plugin/dispatch (no cli, ssh, web, iface) |
| cli | audit, command, config, plugin/dispatch |
| cmd (protocol-agnostic) | audit, config/yang, plugin, plugin/dispatch, plugin/server |
| config | config/loginservice, plugin, plugin/registry, command |
| config/loginservice | none (stdlib-only leaf: login-service name registry imported by `aaa`, `internal/component/api/rest`, `internal/component/api/grpc`, `config`, `gnmi`, `lg`, `mcp`, `ssh`, `web`) |
| gnmi | aaa, api, audit, command, config, config/loginservice, config/yang, plugin, plugin/dispatch |
| hub | everything (orchestrator) |
| iface | config/yang, plugin, plugin/registry |
| ike | command, config (and config/yang, config/secret, config/redistribute), firewall (the tunnel-source guard's nft table), iface, kernelcap, pki (callbacks), plugin, plugin/dispatch (CLI RPCs), plugin/registry, vpp; publishes its live tunnels through the `internal/core/ipsecinventory` leaf and its padded path probe through the `internal/core/ikeprobe` leaf rather than being imported for either; writes the tunnel-source guard's fib rules and table routes through the `internal/core/iprule` leaf |
| l2tp | config/yang, plugin/dispatch (CLI RPCs), events (observer, route-change), web (handler_l2tp) |
| lg | aaa, aaa/httpsession, audit, config, config/loginservice, config/yang, pki, plugin, plugin/registry |
| managed/hub | aaa, config, config/storage, plugin, plugin/ipc (hub-side fleet listener, device registry, alarms, history, and audit store; zero import of `plugin/server`) |
| mcp | audit, config/loginservice |
| mtu | command, config/yang (the two YANG modules register), iface (dispatch calls only), plugin, plugin/dispatch (CLI RPC), sysctl (`Read`), ike/crypto and ike/ipsec (untagged leaves, for the transform ids); reads live tunnels through the `internal/core/ipsecinventory` leaf, probes through `internal/core/probe`, asks a live SA to confirm a figure through the `internal/core/ikeprobe` leaf, and never imports `ike/engine` |
| plugin/busgraph | plugin, plugin/process, plugin/registry |
| plugin/dispatch | aaa, audit, command, config, config/yang, plugin, plugin/busgraph, plugin/ipc, plugin/process, plugin/registry, plugin/stage1 |
| plugin/server | aaa, audit, command, config, config/storage, config/transaction, config/yang, plugin, plugin/busgraph, plugin/dispatch, plugin/ipc, plugin/process, plugin/registry, plugin/stage1 |
| plugin/stage1 | command, config, config/yang, plugin, plugin/process, plugin/registry |
| ppp | none (leaf: PPP/LCP/NCP state machines; only `internal/core/textbuf` outside stdlib) |
| pppoe | config/yang, plugin/dispatch (CLI RPCs), ppp (Driver, DevPPPSetup), iface |
| radius | aaa (backend registration), config, config/yang, plugin/registry (the metrics hook in `radius/metrics.go`) |
| ssh | audit, cli, authz, config, config/loginservice, plugin/dispatch |
| web | aaa, audit, cli, authz, config, config/loginservice |
| web/fleetui | web (the route registry, the request's username); the web package never imports it. `web/fleetui/sample` imports `web/fleetui` only, and no shipped build links it (`docs/architecture/fleet-interface.md`) |

**The IPsec inventory is a core leaf, so a feature reads live tunnels without
importing the IKE engine.** `internal/core/ipsecinventory` imports the standard
library only. The IKE engine registers one snapshot function at `init()`, and a
reader calls `Tunnels()` for a list of value-type `Tunnel` records: the peer, the
configured and installed endpoints, the interface id, the inbound and outbound ESP encapsulation, the
mode and the negotiated ESP transform as its name and its RFC 7296 transform
ids. `Tunnels()` answers `ErrNotRegistered` when no engine registered, which is
distinct from a registered engine holding no tunnel, so a build without the IKE
component cannot be read as a box with no tunnels (`ai/rules/principles.md`).
The doctor check registry is the shape it copies.

<!-- source: internal/core/ipsecinventory/registry.go -- Register, Tunnels, Tunnel -->
<!-- source: internal/component/ike/engine/inventory.go -- inventorySnapshot -->

**The IKE path probe is a second core leaf of the same shape, so the MTU
diagnostic measures over a live IKE SA without importing the engine.**
`internal/core/ikeprobe` imports the standard library and `internal/core/probe`
(for `DFMode`) only. The IKE engine registers one `Prober` at `init()`, beside
the inventory snapshot, and a caller passes `Probe()` a value-type `Request`
(the peer name, measured target address, wire size in octets and DF mode) and reads a value-type
`Result`: an `Outcome` (`fits`, `too-big`, `sa-failed`, `refused`). A fit names
the size sent and compares the probe's send path with outbound ESP. A refusal
names its reason. `Probe()` answers `ErrNotRegistered`
when no engine registered, distinct from an engine refusing. The engine's
prober (`probePeer`) finds the peer's session and hands the request to the
SA's owner loop over a channel, so no caller touches SA state.

<!-- source: internal/core/ikeprobe/registry.go -- Register, Probe, Request, Result -->
<!-- source: internal/component/ike/engine/probe.go -- probePeer -->

**Support bundle and dataplane drift registries are core leaves, keeping
`plugin/server` decoupled from `support` and dataplane components.**
`internal/core/supportreg` imports the standard library only and exposes
`Register(name, fn) func()`, `Names`, and `Snapshot`. `internal/component/support`
registers its 20 static modules and 7 core live runtime modules in `init()`,
while `internal/component/plugin/server` registers and unregisters 3
daemon-backed live modules (`event-ring`, `plugins`, `reload-history`) during
`StartWithContext` / `Stop` without importing `support`. Similarly,
`internal/core/drift` exposes local registration (`Register`) and a daemon
remote fan-out hook (`RegisterRemoteCollector`, `RegisterRemoteLister`) wired by
`plugin/server` so `show system drift` and `show doctor` reach internal and
forked plugins over `ze-plugin-callback:drift-check` without upward imports.
`Register`, its undo and `plugin/server` call `DeclarationsChanged` when the set of
declared dataplanes can have changed. It carries no names: the background monitor of
the leaf then reads the set itself.

<!-- source: internal/core/supportreg/registry.go -- Register, Names, Snapshot, Collector, CollectOptions -->
<!-- source: internal/component/plugin/server/support_modules.go -- registerSupportModules, unregisterSupportModules -->
<!-- source: internal/core/drift/drift.go -- Register, RegisterRemoteCollector, RegisterRemoteLister, DeclarationsChanged, CheckAll -->
<!-- source: internal/component/plugin/server/drift.go -- collectPluginDrift, listPluginDriftSubsystems -->

**Local authentication data** and the base `system.authentication.user` schema
live in `authz`, not `ssh`. `ze-ssh-conf` owns the SSH listener settings and
augments those users with SSH public keys. The `authz` package also provides
password checks and profile-based command authorization.

The hub resolves configured users over the zefs bootstrap users, pairs that
credential set with its authorization store, and publishes one accepted
generation. SSH, web, REST, gRPC, gNMI, and the looking glass read the accepted
live users, while command and config authorization read the policy from the same
generation. Reload retains the previous generation until the candidate succeeds.

**Login-service sets and name registry.** `acceptedLocalIdentityState` also
carries `loginSets` extracted from `system.authorization.login-service` and
publishes them atomically with users and policy through
`aaa.SetAcceptedLoginSets`. `internal/component/config/loginservice` is a
stdlib-only leaf registry (`Register`, `MustRegister`, `Names`, `Registered`,
`Lookup`). Each login surface (`ssh`, `web`, `internal/component/api/rest`,
`internal/component/api/grpc`, `gnmi`, `lg`, `mcp`) registers its own name in
`register_login_service.go` at `init()`. Compiling out a surface removes its
name from config validation and editor completion with no upward imports.
<!-- source: internal/component/config/loginservice/registry.go -- Register, MustRegister, Names, Registered, Lookup -->
<!-- source: internal/component/aaa/login_profiles.go -- SetAcceptedLoginSets, CheckLoginService, CheckLoginSet -->

**Pluggable AAA backends.** `internal/component/aaa` defines the
`Authenticator`, `Authorizer`, and `Accountant` interfaces and a
backend registry (`aaa.Default`). Each backend (local bcrypt, TACACS+,
RADIUS) self-registers via `init()` and implements `Build()`
to translate the YANG config tree into a `Contribution` (one bridge per
function it provides). The hub's `infra_setup.buildAAABundle` calls
`aaa.Default.Build()` to compose a `ChainAuthenticator` ordered by
backend priority (TACACS+ = 100, local bcrypt = 200), which SSH, web, REST,
gRPC, gNMI (`auth-mode user`), and the looking glass (`auth-mode user`) all
authenticate against. The chain distinguishes explicit rejection
(`ErrAuthRejected` -> stop) from connection error (-> next backend), so a wrong
TACACS+ password cannot silently fall through to a stale local hash. On reload,
`aaaAuthenticationChanged` compares the running and candidate `system
authentication` subtrees: when AAA inputs change, an installed chain is rebuilt
and swapped atomically alongside the new local identity generation at final
acceptance (`acceptReloadedAAA`), and the retired bundle is `Close()`d once
outstanding accounting commands finish; an unrelated accepted edit retains the
installed chain without bouncing live RADIUS sockets or TACACS+ accounting
workers. The TACACS+ accountant hooks into `Dispatcher.Dispatch()` so
START/STOP records cover SSH exec, interactive TUI, and local CLI
commands through a single point.

**Audit trail.** `internal/core/audit` owns the local structured audit
log and exposes a small `Recorder` interface. Transport components accept
that interface for user-facing failures or direct config mutations: SSH, web,
REST, gRPC, gNMI, looking glass, MCP, and the dispatcher record through it,
while the hub owns log creation and provider registration for `show audit`.
Components do not open audit files themselves.

Refused logins (`auth-fail`) are the only records a client can add without
logging in, so the log keeps them apart, in their own file. Three bounds hold
them, and none is shared with the record of who changed what:

- 20 kept a minute for each surface. A refusal past that budget is counted on
  the newest one of its surface and writes nothing.
- 1,000 kept in all. Past it, the log drops the oldest of the surface that holds
  the most, so a flood on one surface never pushes out the refusals of another.
- 128 octets of the offered username.

They can therefore neither displace a change nor choose how often the disk is
written. `Log.Query` sorts the records of both files by the time each carries,
because a clock set back leaves neither file in time order.

Every write rewrites the whole file: stage, then rename. The file of changes
syncs the staged file before the rename and the directory after it, so a power
cut leaves the old file or the new one. The refused logins sync only while
entries move between the files or a damaged file is replaced.

The rewrite has a cost for refused logins. Each one kept writes up to 1,000
records again, at most 20 times a minute for each surface. Appending would be
cheaper, and is not done, because Ze's writers publish a file by rename and a
reader therefore never sees half a record. When the file of changes stands
failed, refused logins retry it at once, then at most once a minute, because that
file holds up to 10,000 records.

A directory sync that fails after the rename is not a failed write, because the
file is in place. It raises an error event and the move ends.

An older Ze kept both kinds in the file of changes. `Open` moves the refused
logins out in two durable writes: the file they join, then the file they leave. A
crash between them leaves entries in both files, and the next `Open` adds none it
already holds. A failed write never stops `Open`. It stands as the log's
`WriteFailure`, the file of changes keeps the entries through every rewrite, and
each later record that is kept tries the move again.

A refused logins file that does not parse is read line by line. `keepDamaged`
gives it a second name by hard link, or by a synced copy where the filesystem has
no hard links, and one rename then replaces it. The real name exists throughout,
so a stop in between leaves the damage for the next `Open` to find. The second
name comes from the time the file was last written, so every try uses the same
one. The damage ends, and its event is raised, only after the rename. A file of
changes that does not parse still stops the start.
<!-- source: internal/core/audit/refused.go -- refusedLogins.admit, refusedLogins.cut, refusedLoginsPath, boundActor -->
<!-- source: internal/core/audit/store.go -- Open, recordFile.persist, recordFile.publish, recordFile.retrySpaced, syncDirectory -->
<!-- source: internal/core/audit/query.go -- mergeByTime -->
<!-- source: internal/core/audit/move.go -- splitUnmoved, releaseUnmoved, addMissing -->
<!-- source: internal/core/audit/damaged.go -- keepDamaged, reportDamage -->
<!-- test: internal/core/audit/durable_test.go TestChangeIsOnTheDiskBeforeItIsPublished, TestStopBeforeTheReplacementKeepsTheDamage, TestRefusedLoginsSpaceTheRetriesOfChanges -->
<!-- test: internal/core/audit/refused_test.go TestRefusedLoginsNeverDisplaceChanges, TestRefusedLoginWritesAreBounded -->
<!-- test: internal/core/audit/refused_surface_test.go TestTwoFloodedSurfacesKeepTheirEntries, TestLongFloodKeepsTheOtherSurface -->
<!-- test: internal/core/audit/upgrade_test.go TestMoveWritesTheRefusedLoginsFirst, TestLaterRecordFinishesTheMove -->
<!-- test: internal/core/audit/damaged_test.go TestTornRefusedFileIsSetAside -->

**Infrastructure wiring** (SSH server creation, command executor, monitor
factory, login warnings) is handled by the hub via `bgpconfig.InfraHook`.
The BGP config package extracts plain data; the hub creates servers.
This avoids bgp importing ssh, cli, or web.

<!-- source: internal/component/authz/auth.go -- LocalAuthenticator.Authenticate, CheckPassword, authenticateUser -->
<!-- source: internal/component/authz/yang/ze-authz-conf.yang -- system.authentication.user base fields and system.authorization.profile -->
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- environment.ssh and public-keys augmentation -->
<!-- source: cmd/ze/hub/main_servers.go -- liveLocalUsers candidate assembly -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- acceptedLocalIdentityState, publishAcceptedLocalIdentity, liveAcceptedLocalUsers, liveLocalAuthorizer -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig boot publication -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext reload publication -->
<!-- source: internal/component/aaa/aaa.go -- Authenticator/Authorizer/Accountant interfaces -->
<!-- source: internal/component/aaa/types.go -- ChainAuthenticator -->
<!-- source: internal/component/aaa/all/all.go -- backend blank-imports (authz, tacacs) -->
<!-- source: internal/core/audit/audit.go -- Recorder and Entry -->
<!-- source: internal/component/cmd/show/audit.go -- RegisterAuditProvider -->
<!-- source: internal/component/tacacs/register.go -- tacacsBackend.Build, AAA registration -->
<!-- source: cmd/ze/hub/aaa_lifecycle.go -- acceptReloadedAAA, closeRetiredAAABundle -->
<!-- source: cmd/ze/hub/main_reload.go -- aaaAuthenticationChanged -->
<!-- source: cmd/ze/hub/infra_setup.go -- buildAAABundle, SSH wiring, accountant hook installation -->
<!-- source: internal/component/bgp/config/infra_hook.go -- LoginWarning, the BGP-side alias -->
<!-- source: internal/component/config/infra/hook.go -- SSHExtractedConfig, HookParams, Hook, SetHook -->

### Configuration storage

The daemon owns one directory-backed `Storage` for config history, credentials
and runtime state. Its `database/` tree lives in the config folder; a stable
sibling `database.lock` excludes other writers for the handle's lifetime.
Read-only inspection remains available. Each key is one CRC-checked netcapstring
installed by rename, with 0700 key directories and 0600 regular files owned by the
caller. Blob files are explicit seed, import and backup artifacts; opening the
live store never converts one. Config mapping, per-name pointers, metadata and
write observers share one core across both encodings. See
[Configuration storage](storage-backends.md) for publication and recovery rules.
<!-- source: internal/component/config/storage/open.go -- Open, OpenReadOnly, lockOwner -->
<!-- source: internal/component/config/storage/store.go -- store, guard -->
<!-- source: internal/component/config/storage/tree.go -- treeEncoding -->

---

## 20. System Update Backend

The system update surface is a single registered backend interface in `internal/component/config/system`. The hub selects `gokrazy-ab` for gokrazy appliances, `package-managed` on Linux and Darwin whenever `<prefix>/share/ze/install-method` is present or unreadable (fail-closed), and `ze-self-update` otherwise. CLI and API handlers read the active backend through `ActiveBackend()` rather than holding separate checker/updater globals.
<!-- source: internal/component/config/system/backend.go -- UpdateBackend, ActiveBackend, SetActiveBackend, NewBackend -->
<!-- source: cmd/ze/hub/main_system.go -- startBackend platform selection -->

The `ze-self-update` backend delegates to the existing passive `UpdateChecker` when only version checking is configured, and to `selfUpdater` when auto-apply or restart policy is configured. For direct versioned installs, `selfUpdater` verifies signed release archive statements, unpacks the archive into a dot-prefixed staging directory under `<prefix>/lib/ze/`, atomically renames the new version directory `<prefix>/lib/ze/<release>/` into place without overwriting the running version or `<prefix>/bin/ze` launcher, and restarts through the launcher; `update system firmware rollback` refuses with the three explicit stop / `ze uninstall version <bad>` / start commands instead of renaming a `.prev` file.
<!-- source: internal/component/config/system/backend_ze_distro.go -- newZeBackend -->
<!-- source: internal/component/config/system/update.go -- UpdateChecker -->
<!-- source: internal/component/config/system/selfupdate.go -- selfUpdater -->
<!-- source: internal/component/config/system/selfupdate_archive.go -- extractReleaseArchive -->

The `package-managed` backend refuses all update check, download, apply, restart, and rollback operations with an operator error (`*opererr.Error`) naming the install method (`deb`, `rpm`, or `homebrew`) and the upgrade path (the GitHub release page and `apt`/`dnf` command for `deb`/`rpm`, or `brew upgrade ze` for `homebrew`), or the marker file path and value/read error when the marker is unrecognized or unreadable. Its `Status()` carries populated `StatusText` and `Message` so the hub keeps it active even when `system update-check url` is unset.
<!-- source: internal/component/config/system/backend_package.go -- packageManagedBackend, newPackageManagedBackend -->

The `gokrazy-ab` backend does not perform Ze binary replacement. It returns `managed by gokrazy` status, probes the gokrazy management Unix socket for reachability and update features, and makes manual firmware commands return a structured unsupported response.
<!-- source: internal/component/config/system/backend_gokrazy.go -- gokrazyBackend status and firmware operations -->

---

## 21. Appliance Configuration Sources

`cmdStart` binds either an explicit configuration file or a stored configuration
name before calling `hub.Run`. Stored configuration reads follow the canonical
active-version pointer. The legacy `file/active/{basename}` entry is a fallback
only when no active pointer exists. An unresolved pointer is an error.
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->
<!-- source: internal/component/config/storage/source.go -- BindConfigSource, ReadConfigSource -->
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfig -->

For unmanaged stored startup, a missing legacy active entry first uses the seed
template plus interface discovery, then discovery alone if no template is usable.
Image assembly records the seed's SHA-256 in `meta/config/last-known-good`.
<!-- source: cmd/ze/ze_core_start.go -- cmdStart, bootstrapConfigFromTemplate, bootstrapFromDiscovery -->
<!-- source: internal/appliance/cmd_assemble.go -- assembleZeFS -->

Live `config-push` uses authenticated SSH and the daemon's source-aware commit
transaction. Success applies the replacement and promotes its persistent source.
An open confirmed-commit window excludes this operation. Live upload starts no
automatic BGP health-window rollback.
<!-- source: cmd/ze/hub/config_upload.go -- configMutationOwner.Upload, configMutationRuntime.commit -->
<!-- source: cmd/ze/hub/config_source.go -- commitRuntimeConfig, writeRuntimeConfig -->

The separate boot inbox `/perm/ze/config-pushed.conf` gives a file one try at the
next unmanaged stored start. Ze runs its text from memory, and makes it the active
version and removes the file once it serves. When the start ends earlier, the next
one keeps the file as `config-pushed.conf.refused` and runs the stored
configuration. Nothing undoes a pushed configuration that Ze served with: the
operator uses `ze config rollback`. See
[Device-side configuration](appliance/device-config.md).
<!-- source: cmd/ze/pushed_inbox.go -- pushedInbox.take -->
<!-- source: cmd/ze/hub/pushed_try.go -- PushedTry.Record -->

---

## 22. Sources and Read Views

Data has two shapes, one for each kind of user.

| Shape | Who uses it | Optimized for | Duplication |
|-------|-------------|---------------|-------------|
| Source | People and tools that edit the data: NetBox, an IRR registry, PeeringDB, the Ze config editor | Writing: normalized, each fact stored once | Not permitted |
| Read view | A system that acts on the data: a router, a filter, a forwarding table | Reading and processing speed | Permitted when it makes processing simpler |

Data moves from a source to a read view in two pull steps:

1. A builder pulls from the source and writes the read view. The builder is the only component that knows the data model of the source.
2. The consumer pulls the read view when it is ready to use it.

Nothing pushes data. A source can send a notification that new data exists, but the notification only means "pull now". The consumer keeps control of the timing, so a router that is converging is not forced to change state. A pull that fails keeps the last good read view.

Nobody edits a read view directly. A change goes to the source, and the builder makes the next read view. An edit to a read view is lost at the next build, or it becomes drift that nobody owns.

### Inside Ze

Ze applies the same pattern to the data that it pulls from the network. The configuration is the source that the operator edits. Data that Ze fetches, for example an IRR prefix list resolved through WHOIS, is a local read view of an external source. A background service keeps that read view current.

IRR data follows this pattern literally. The `irr` plugin is the builder: it is the only component that knows the source's model, pulls from the IRR server and PeeringDB, and writes the read view into Ze's state store, one stored dataset per AS-SET, named by a pointer it flips only after the dataset is written (`docs/architecture/irr-owner.md`). A refresh runs when `system irr refresh-interval` says the dataset is due, counted from the last time the server answered, or when the operator runs `update irr`. A refresh that fails, or that returns no prefixes, keeps the last known good list. The consumers, the BGP IRR filter and the firewall IRR sets, pull the read view when the `irr` plugin's notice says "pull now", and at their start. The read view survives a restart, so a restarted router enforces exactly the lists it enforced before and sends no query for them. A set not stored yet is fetched at once, and until it arrives the filter rejects the peer's announcements. A route that the filter rejected before a list arrived, or that the old list did not hold, is evaluated again when a new list authorizes it: the filter asks the peer for the route with a ROUTE-REFRESH (which `bgp-filter-irr` registers to send by default unless narrowed by a `bus` block). The page [IRR filtering](../guide/irr-filtering.md) describes how.
<!-- source: internal/plugins/irr/owner.go -- refreshSet, the builder's pull -->
<!-- source: internal/component/bgp/plugins/filter_irr/stored.go -- storeReader, the consumer's pull -->
<!-- source: internal/component/resolve/irr/store/store.go -- atomic refresh and last-known-good -->

Fetching new data and applying it are two different decisions. A background service can fetch at any time. The change that it brings can then be applied immediately, at a scheduled time, or when an operator or an agent commits it. Today a successful IRR refresh is applied immediately. Holding a fetched change for a later commit or a schedule is not implemented.

The fleet hub is the builder for a managed router. The hub keeps the configuration of each router, sends `config-changed` as a notification, and the router fetches the new configuration when it is ready. An external source of truth such as NetBox fits the same shape: the hub pulls from NetBox and builds the configuration of each router, and the router pulls from the hub. Ze has no NetBox builder today.
<!-- source: internal/component/managed/hub/managed_serve.go -- ManagedServer config-fetch and config-changed -->
<!-- source: internal/component/managed/handler.go -- client config-changed handling -->

---

## Facts

The `git` rows are what is known about how a `git` read that le runs under a
deadline touches the shared index, the behaviour `internal/le/gitenv` and its
callers rest on
(`plan/post-release/engineering/spec-snapshot-builds-and-built-commits.md`,
AC-11). The first Linux row is how the kernel checks the gateway of a route that
`fib-kernel` writes outside the main table
(A-6 of `spec-vrf-2-route-tables`, closed). The second is why
the `kernel` plugin reads the table again after a link change
([Kernel Route Redistribution](#kernel-route-redistribution); AC-35 of the same
spec). The third is why that plugin and the router advertisement sender also read
the IPv6 routes again after one, when the kernel is set to hide these losses
(AC-39 of the same spec). The two after it are what the kernel does with the source
address a socket is bound to
(`spec-outbound-source-address-explicit`, sections 1 and 2).
The Junos row is what another vendor does when a boot refuses its configuration
(`spec-start-from-an-accepted-configuration`).

| Fact | Source | Status | Date |
|------|--------|--------|------|
| `GIT_OPTIONAL_LOCKS=0` does not reach `git diff`: a `git diff HEAD` over a stat-dirty file still rewrites `.git/index`, taking `.git/index.lock`, with it set | internal/le/gitenv/gitenv.go ReadOnlyPatch | verified: measured on git 2.56, the measurement recorded in the `ReadOnlyPatch` comment; measured again on git 2.43.0 under strace (`.git/index` rewritten, `.git/index.lock` opened twice, with and without the variable) | 2026-11-30 |
| `GIT_OPTIONAL_LOCKS=0` does reach `git status`: over a stat-dirty file, `git status --porcelain` with it set (or with `--no-optional-locks`) leaves `.git/index` unchanged and opens no `.git/index.lock`, while without it the same call rewrites the index | internal/le/gitenv/gitenv.go ReadOnly | verified: measured on git 2.43.0 under strace in a scratch repo: without the variable the index was rewritten and `.git/index.lock` opened twice; with it, and with `--no-optional-locks`, neither | 2026-11-30 |
| A `git diff` that compares two commits, or the index with a commit (`--cached`), reads no working-tree file and never refreshes the index: it leaves `.git/index` unchanged and opens no `.git/index.lock`, and `diff.autoRefreshIndex=false` leaves its output byte for byte the same, in the patch, `--numstat` and `--name-only` forms | internal/le/gitenv/gitenv.go ReadOnlyPatch | verified: measured on git 2.43.0 under strace over a stat-dirty file with a staged change: `git diff HEAD~1 HEAD`, `--numstat HEAD~1 HEAD`, `--cached` and `--cached --name-only`, each with and without the setting, all left the index unchanged with no lock, and each pair printed identical output | 2026-11-30 |
| With `diff.autoRefreshIndex=false`, `git diff` takes no index lock, and a file whose content is unchanged carries no hunk in the patch text; `git diff --name-only` and `--name-status` then list a stat-only change as changed | internal/le/gitenv/gitenv.go ReadOnlyPatch | verified: measured on git 2.43.0 under strace over a file whose mtime alone changed: with the setting, `git diff HEAD`, `--name-only` and `--name-status -M` left `.git/index` unchanged and opened no `.git/index.lock`, with or without `GIT_OPTIONAL_LOCKS=0`; the patch carried no hunk, while `--name-only` listed `f` and `--name-status` listed `M f`; without the setting `--name-only` listed nothing and rewrote the index | 2026-11-30 |
| `git diff --numstat` under `diff.autoRefreshIndex=false` does not list a stat-only change: it compares content, prints nothing for a file whose mtime alone changed, and takes no index lock, so the setting alone keeps a `--numstat` read off the shared index | internal/le/gitenv/gitenv.go ReadOnlyPatch | verified: measured on git 2.43.0: with the setting it printed nothing, left `.git/index` unchanged and opened no `.git/index.lock`, with or without `GIT_OPTIONAL_LOCKS=0`; without it, it printed nothing and rewrote the index. The earlier inference that it lists the path with zero counts was wrong | 2026-11-30 |
| `GIT_INDEX_FILE` names the index git reads and writes in place of `.git/index`, so a `git diff` run with it naming a private copy refreshes and locks that copy and never `.git/index` | internal/le/commit/snapshot.go snapshotIndexEntries, internal/le/commit/snapshot.go prospectiveTree | verified: measured on git 2.43.0 under strace over a stat-dirty file: `git diff --name-only`, `--numstat` and `git diff HEAD` with `GIT_INDEX_FILE` naming a private copy left `.git/index` unchanged and opened no `.git/index.lock`, and rewrote and locked the private copy instead; `--name-only` and `--numstat` printed nothing, as the refreshed default does | 2026-11-30 |
| Linux looks the gateway of a new route up in the route's own table when that table is not main, and falls back to a full lookup when that fails. A route in table 1001 whose gateway only a device route of table 1001 covers is therefore accepted. | https://github.com/torvalds/linux v7.0 net/ipv4/fib_semantics.c fib_check_nh_v4_gw, https://github.com/torvalds/linux v7.0 net/ipv6/route.c ip6_route_check_nh | verified: read in the Linux v7.0 source for IPv4 and IPv6 (through `ip6_nh_lookup_table`), not run | 2026-12-21 |
| Linux v7.3 removes the IPv4 routes that lost their last next hop when a link goes down or is deleted, when a link loses its last IPv4 address, when it joins or leaves a VRF, and when a nexthop object is deleted. It sends a route event for such a route only when the preferred source address of the route was removed. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_trie.c fib_table_flush, https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_netdev_event, https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_inetaddr_event, https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_sync_down_addr, https://github.com/torvalds/linux v7.3 net/ipv4/nexthop.c __remove_nexthop_fib | verified: read in the Linux v7.3 source. `TestIntegration_KernelImporterFollowsALinkGoingDown` passed as root on Linux 7.3 and shows that the importer announces the next route of the prefix after the link goes down. It does not show that no event was sent | 2026-12-22 |
| Linux v7.3 sends no route event for the IPv6 routes it removes because their link went down or was deleted, when `net.ipv6.route.skip_notify_on_dev_down` is 1. The setting is 0 by default, and each of these removals then has its event. | https://github.com/torvalds/linux v7.3 net/ipv6/route.c rt6_sync_down_dev, https://github.com/torvalds/linux v7.3 net/ipv6/route.c fib6_ifdown, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_fib.c fib6_clean_all_skip_notify | verified: read in the Linux v7.3 source. `TestIntegration_KernelImporterFollowsIPv6DisabledOnALink` passed as root on Linux 7.3 and shows that, with the setting at 1, the importer withdraws an IPv6 route after IPv6 is disabled on its link. It takes no link down, and it does not show that no event was sent | 2026-12-22 |
| Linux v7.3 refuses with `EADDRNOTAVAIL` to bind a TCP or UDP socket to a unicast address, IPv4 or IPv6, that the host does not hold. Three settings lift the refusal: the sysctl `ip_nonlocal_bind` of the address family, and the socket options for a free bind and for a transparent socket. | https://github.com/torvalds/linux v7.3 net/ipv4/af_inet.c __inet_bind, https://github.com/torvalds/linux v7.3 include/net/inet_sock.h inet_addr_valid_or_nonlocal, https://github.com/torvalds/linux v7.3 net/ipv6/af_inet6.c __inet6_bind, https://github.com/torvalds/linux v7.3 include/net/ipv6.h ipv6_can_nonlocal_bind | verified: read these functions whole in the Linux v7.3 source, not run | 2026-12-23 |
| A TCP or UDP socket that is bound to `0.0.0.0` or `::` and then connected sends from the address the route lookup of Linux v7.3 gives. A socket bound to the IPv4-mapped `::ffff:0:0` does so toward an IPv4 destination, and toward an IPv6 one the connect fails with `EAFNOSUPPORT`. Go 1.27.5 never binds that form: it turns it into `0.0.0.0` on an IPv4 socket and into `::` on an IPv6 one. | https://github.com/torvalds/linux v7.3 net/ipv4/tcp_ipv4.c tcp_v4_connect, https://github.com/torvalds/linux v7.3 net/ipv4/datagram.c __ip4_datagram_connect, https://github.com/torvalds/linux v7.3 net/ipv6/tcp_ipv6.c tcp_v6_connect, https://github.com/torvalds/linux v7.3 net/ipv6/datagram.c __ip6_datagram_connect, https://github.com/torvalds/linux v7.3 net/ipv6/datagram.c ip6_datagram_dst_update, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_output.c ip6_dst_lookup_tail, https://github.com/golang/go go1.27.5 src/net/ipsock_posix.go ipToSockaddrInet4, https://github.com/golang/go go1.27.5 src/net/ipsock_posix.go ipToSockaddrInet6 | verified: read these functions whole in the Linux v7.3 source and in an installed go1.27.5, not run. Not read: how the route lookup chooses among the addresses of the host | 2026-12-23 |
| A Junos device with upgraded FreeBSD on which a rescue configuration was saved activates it by itself when it cannot activate its current configuration at boot. It logs `UI_DEVICE_IN_RECOVERY_MODE`, and the CLI shows the banner `Device is running in Recovery Mode`. The page does not say what runs when no rescue configuration was saved. | https://networkingdocs.hpe.com/documentation/us/en/software/junos/junos-install-upgrade/topics/topic-map/rescue-and-recovery-config-file.html 2026-12-23 Saving a Rescue Configuration File | verified: read on the page, through a tool that extracts quotes, not run. The juniper.net address of the page redirects there | 2026-12-23 |

---

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now. | Accepting such a configuration at commit, accepting a `fib kernel` block with no `fib vpp` block beside it, or letting any feature other than `fib kernel` and `sysctl` declare a host-side (LCP-punted) meaning in order to stay accepted. | 1f82b2727d | 2026-11-23 |
| A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each. | A start-only mode that keeps, reports or partly applies such a configuration, a feature exempt from the refusal at start, or a verdict that differs between start, commit, reload and validate. | 1f82b2727d | 2026-11-23 |
| The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation. | A `ze:backend` annotation that refuses `connection-state` or `mark-set` on VPP, or announcing any of `connection-state`, `flow-offload` and `mark-set` as supported on VPP before a test on real VPP proves it. | 1f82b2727d | 2026-11-23 |
| Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it". | An implementation name (`nft`, `tc`, `netlink`) as a selector value, a `ze:backend` value, a backend registration name or a plane name, and an alias or a conversion that accepts the old values. | 1f82b2727d | 2026-11-23 |
| BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it." | Keeping two egress next-hop rewrite surfaces (`session { next-hop }` beside export policy), running a session-level `auto` rewrite after and overriding an explicit export filter's next-hop choice, or adding a separate non-chain configuration knob for egress next-hop rewriting. | a7f7eb14d2 | 2026-11-23 |
| Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { statement <name> { rule <name> { when { ... } set { next-hop self \| unchanged \| auto \| <ip>; } action ... } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `statement` block. Selected by Thomas on 2026-11-23 and unified into `policy { statement }` on 2026-12-04 (Choice C-3(a): "Retire `match` and standalone `modify`, unified into `policy { statement }`"). | Creating a separate `policy { next-hop <name> }` list alongside `statement`, keeping retired `policy { modify }` beside `statement`, or requiring a `policy { statement }` wrapper block for peer-wide `self` or `unchanged`. | 390086adb8, ce33b20113 | 2026-12-04 |
| Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)"). | Moving `next-hop:auto` behind a plugin RPC boundary, widening `pkg/plugin/rpc.FilterInsertion` for a tail position, or accepting `inactive:next-hop:auto` instead of explicit `next-hop:unchanged`. | 390086adb8 | 2026-11-23 |
| Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self"). | Letting trailing `auto` overwrite an explicit earlier filter's next-hop or a raw override that changed the next-hop, or skipping trailing `auto` when a raw override left the received next-hop bytes unchanged. | 390086adb8 | 2026-11-23 |
| Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { statement }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 and moved from retired `policy { modify }` into `policy { statement }` on 2026-12-04 (Choice C-3(a)). | Keeping `statement` `set { next-hop }` / `Sets.NextHop` IPv4-only on either direction, or accepting `self`, `unchanged`, or `auto` on an import chain. | 390086adb8, ce33b20113 | 2026-12-04 |
| Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes"). | Letting auto-appended `next-hop:auto` overwrite an explicit `next-hop` on static, ExaBGP, or API-originated routes, or exempting locally originated routes from an explicit export-chain `next-hop:self` or `modify { set { next-hop ... } }`. | 390086adb8 | 2026-11-23 |
| Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?". | Hiding built-in auto-inserted filter members (`next-hop:auto`, `loop-detection`) from `\| implied`, or hardcoding their names inside `\| implied` instead of reading them from the shared implied-filter seam. | ee8d115eb6, plan/release/fixes/spec-bus-2-implied-display-and-grant-refusals.md | 2026-11-23 |
| Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it. One exception, for the text of a pushed file: a fault in one service refuses that text whole, and Ze runs the stored configuration, which is there to run (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's. | Exiting or refusing to start over the configuration of one service. Starting such a service on an approximation of its configuration, such as a self-signed certificate in place of a named one or plain HTTP in place of TLS. Taking down the endpoints of a service that can be served because one endpoint cannot. A service left unstarted with no log line under a doctor code and no `ze doctor` finding. Accepting a reload whose config cannot be served. | plan/records/ruling-ze-always-starts.md | 2026-11-26 |
| Traffic that the configuration sends through a tunnel goes through the tunnel, or Ze drops it. Ze never sends it in the clear instead: not while it starts, restarts, stops or is configured, not while the tunnel is down, and not when a step fails. The addresses of the hosts behind the tunnel are part of what must not leak. In Thomas's words (voice-transcribed; "configure" is "configuring"): "It's better to drop packet than to leak information, which could be used otherwise. If you must go through the tunnel, you must go through the tunnel. We don't want the IP address of the device on the other side to be identified whilst we are configure." Asked where it belongs: "It is more than a spec instruction, it is a design instruction for the software and should be stored in design document too." Where Ze follows it and where it does not yet: [the IPsec engine](ike/ipsec-7-ikev2-engine.md#tunnel-traffic-goes-through-the-tunnel-or-is-dropped) | A path on which Ze could drop the traffic of a configured tunnel and sends it in the clear, and a design that accepts such a moment without naming it as a defect | plan/records/ruling-ipsec-drops-rather-than-leaks.md | 2027-01-01 |
| The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch. One exception, for the text of a pushed file: such a mismatch refuses that text whole, by the verdict of a commit, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). The wording of this exception is the main session's, not Thomas's. | Refusing or ending the daemon start over such a mismatch. Programming the mismatched feature at start, on either data plane. A start that leaves the feature off with no `ze doctor` finding that names the mismatch and its fix. Accepting such a configuration at commit, at reload or in `ze config validate`. | plan/records/ruling-ze-always-starts.md | 2026-11-26 |
| The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot: when one fails at boot, ze does not start in service. The firewall therefore registers no service block, its refusal of its configuration at Stage 2 fails the start, and a data-plane mismatch whose start-time exclusion would leave it out, or prune a node under its roots, refuses the start with the commit verdict (`registry.Registration.HoldsBoot`). In Thomas's words (voice-transcribed): "What would happen to a router where the firewall plugin do not start - hacked! ... interface and firewall must always run. The routing also. Every other service could be missing and it would not prevent the engineer to fix it"; asked which services "the routing" covers, "FIB, RIB, IGP and BGP"; asked about static routes and the BGP filters, "static routes: yes - RPKI: no, BGP filtering: yes". Which plugin holds the boot by default, and how the operator changes it, is the `mandatory` section of the row below. | Starting ze in service with an essential service left out, or with part of its configuration pruned, because that configuration failed at boot. A service block, or a start-time exclusion, that drops the firewall's configuration. | plan/records/ruling-essential-services-hold-boot.md | 2026-11-29 |
| Each plugin registers its own implied entry in `plugin { mandatory { } }`. The operator's explicit value wins. All current plugins default to `yes`. A plugin may declare `no`. At boot a failed `yes` plugin prevents entry into service. A failed `no` plugin stays down and the log and `ze doctor` report the fix. Even `firewall no` is accepted, with a doctor warning about the risk. Each essential plugin declares that warning itself. See [Plugin failure decisions](#plugin-failure-decisions). | A central list of defaults or warnings. Refusing an operator's override for an essential plugin. Treating a boot override as permission to ignore a runtime failure. | plan/records/ruling-essential-services-hold-boot.md | 2026-11-30 |
| When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running: `sysctl`, `interface`, `iface-dhcp` when the config takes an address by DHCP, and `firewall`, each known by a management-plane declaration in its own registration, while the CLI and the SSH server are the hub's own. The plugins the boot had already started that are not management-plane plugins are stopped, no further plugin is started, ze does not enter service, and the failure is logged and reported by `ze show doctor` with its fixes; a commit of the corrected config brings ze into service without a restart, wherever a commit can apply the correction (an external plugin's schema is joined only at start, so its failure needs a restart). ze exits 1 only when one of the management-plane plugins itself fails, since the management plane cannot then be served as written. Thomas was asked what "does not start in service" means when a mandatory plugin fails at boot, exit 1 or run with the management plane only, and answered (voice-transcribed): "if we can bring the management and its firewall: do". The reason is the one of the 2026-11-26 row: with the management plane and its firewall up, the engineer reaches the box over SSH, filtered as the config writes, and corrects it. | Exiting at boot because a `yes` plugin outside the management plane failed. Leaving a started non-management plugin running, or starting one, while a `yes` plugin's boot failure stands. Running on after a `yes` management-plane plugin failed at boot. A central list naming the management-plane plugins. Entering service while a `yes` plugin's boot failure stands. | 081d7ffaab | 2026-11-30 |
| Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup. | Requiring new declarations or a management-only recovery mode for policy groups, source lists or configuration ordering. | plan/records/ruling-essential-services-hold-boot.md | 2026-12-14 |
| The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`. The reactor publishes a read-only peer list, an atomic pointer to an immutable slice of its peers, which every site that adds a peer to `r.peers` or removes one replaces while it holds `r.mu` for writing. The subscriber loads that list and takes only each peer's own `p.mu`. A peer added after the load is safe: it starts with its watermark raised to the next message id and has sent nothing. A test checks that the published list always equals `r.peers`. Thomas was asked "How should the reactor reach its peers without its lock?", with (A) this published list, (B) the three writers that hold `r.mu` across a session write (`sendRouteRefreshContext`, `SoftClearPeer`, `announceEOR` without the forward pool) releasing it before they write, and (C) a change to the SDK's emit, and answered "A" (voice-transcribed). The reason is a deadlock: a refresh holds `r.mu` as reader while its write waits on a forked filter plugin's `filter-update`, a reload queues on `r.mu` as writer, the same commit's `config-apply` in that plugin emits the notice, and a subscriber that waits on `r.mu` stays behind the writer until `rpc.FilterUpdateTimeout` expires and the member's `on-error` rejects an unrelated route. | Taking `r.mu`, for reading or writing, anywhere on the subscriber's path, `Reactor.Peers` included. A site that adds a peer to `r.peers` or removes one without replacing the published list under the same `r.mu` hold. Changing a published slice in place. Breaking the cycle instead by releasing `r.mu` in the writers that hold it across a session write, or by changing the SDK's emit. | plan/records/ruling-filter-definition-subscriber-peer-list.md | 2026-11-30 |
| The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`) choose their peers under the lock, release it, and then write. This is done beside the published peer list of the row of 2026-11-30 above, which stays as it is. The reason is that one peer that does not read otherwise stalls a config reload, and everything that needs the lock after it, for every peer. Asked whether BGP may also release the lock before it writes to a peer, Thomas answered: "yes we should allow the best parallelism". | Holding `r.mu` across a session write in either command. Replacing the published peer list by this release. | plan/records/ruling-reactor-lock-released-before-peer-write.md | 2026-12-18 |
| An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers. Ze remains in service when the BGP engine itself is running. One exception, for the text of a pushed file: a peer that the load of that text refuses makes Ze refuse the text whole, and Ze runs the stored configuration (the second row of 2026-12-31 in `docs/architecture/appliance/device-config.md`, `## Design decisions`). | Treating a peer configuration failure as an essential BGP engine boot failure, or silently omitting the affected peers from doctor. | plan/records/ruling-bgp-peer-failures-and-retry.md | 2026-12-01 |
| An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment, including a neighbour held at startup whose configuration was corrected. This covers changes to the IP connection, negotiated capabilities and message encoding. A neighbour that can apply its change live keeps its session. | Leaving a corrected neighbour stopped until a daemon restart, starting peers from a tentative correction, or restarting an unrelated established neighbour. | plan/records/ruling-bgp-peer-failures-and-retry.md | 2026-12-01 |
| A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time (`set`, `delete`, `insert`), and a single member is still written bare. This was chosen over comma text such as the port leaves use, because comma text is one value the editor cannot edit one entry of. In Thomas's words (voice-transcribed): "I agree list of value is the right way". | Writing several addresses of one match as comma text, or any other single-value list form the editor cannot add a member to or remove one from. | plan/records/ruling-firewall-address-leaf-list.md | 2026-12-04 |
| Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`: OSPF Segment Routing attaches outgoing Prefix-SID labels onto OSPF's own `locrib.Path`; RSVP-TE registers protocol `rsvp-te` with administrative distance under `rib { distance { rsvp-te } }` (default `100`) and inserts table-0 ingress LSPs (carrying `Labels` and `PathMTU`) into `locrib` / `routeinstall.Sink`; LDP publishes remote FEC-to-label bindings via `(mpls-fib, label-binding)` (with `(mpls-fib, binding-replay-request)` replay) so `sysrib` decorates unlabeled ordinary unicast paths from protocols declaring `redistevents.RegisterLDPDecoratable` (`ospf`, `isis`, `static`) when the resolved next hop matches the advertising peer (RFC 5036 Section 3.5.7). `(mpls-fib, entry)` carries only `AF_MPLS` transit `OpSwap`/`OpPop` entries and RSVP-TE private-table facility bypasses (`TableID != 0`), keeping synchronous `mplsfib.Apply` acceptance for those entries while table-0 ingress pushes follow the asynchronous `locrib`/`sysrib` model. | Programming table-0 IP routes from `(mpls-fib, entry)` outside `sysrib`, replacing a table-0 route without checking administrative distance, hardcoding LDP-decoratable protocol names in `sysrib`, or decorating `connected`, `bgp`, `rsvp-te`, already-labeled, SRv6, or non-unicast routes with LDP bindings. | 3785954002 | 2026-11-28 |
| Ze provides the built-in `admin` and `read-only` authorization profiles that `docs/guide/authorization.md` promises: every authorization store the configuration builds holds them, and a user's `profile`, a `tacacs-profile`'s `profile` and the RADIUS `default-profile` may name them with no definition. An operator profile with the same name replaces the built-in one. In Thomas's words (voice-transcribed), approving the main session's recommendation: "ok". | Built-in profiles that exist only in tests. A built-in profile overriding an operator definition of the same name. The config engine naming the built-in profile names, rather than reaching them through the authz component's `authz-profile` reference source. | plan/records/ruling-authz-builtin-profiles.md | 2026-12-09 |
| A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix. Each prefix of the group then becomes a route-matching entry that carries the written entry's `ge` and `le` bounds, or matches its exact length when neither is set, and a group that holds both families yields entries of both. A prefix-list stays the route-filter concept: it matches a route by its prefix and length, while an address group stays a list of addresses and prefixes. Relayed by the main session as Thomas's ruling of 2026-12-11; no words of his were transcribed for it. | A group named by an entry matching with any bounds other than that entry's own `ge` and `le`; copying a group's prefixes into prefix-list entries by hand or by a converter; replacing a prefix-list by an address group, or an address group by a prefix-list | plan/records/ruling-policy-address-group-everywhere.md | 2026-12-11 |
| Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses, and raises the warning `doctor-bgp-router-id-shared`, which names both neighbors and the fix. Approved by Thomas in answer to the question whether Ze should accept that session by default and log a warning. The agent's reading for the leaf `bgp session allow-shared-router-id`: absent accepts and warns, `true` accepts with no warning, `false` refuses with Bad BGP Identifier. | A default that refuses one router's IPv6 session because its IPv4 session is up, or one that accepts two neighbors with one router-id and says nothing. | plan/records/ruling-shared-router-id-default.md | 2026-12-22 |
| Ze never starts with a policy route (`policy route`) left out because its configuration was refused, and refusing to start is not the answer either: Ze gets a rescue feature, as Junos has, and runs an earlier configuration that it accepts. Asked whether Ze should start without the refused route, Thomas answered (voice-transcribed): "start it and traffic goes where it should not, none one notice and your security is fucked up. break and the problem is noticed and fixed." Then: "not starting is not right. but changing the traffic is not right neither. what are other vendor doing ?" After he was shown that Junos activates a rescue configuration, and a proposal that Ze run the last configuration it accepted: "Should create a spec for the rescue feature because that's a real good thing we need from this discussion". Which earlier configuration runs, and what happens when none is accepted, is the design of that spec and awaits his approval. | Starting Ze with a policy route left out because its configuration was refused. | plan/release/fixes/spec-start-from-an-accepted-configuration.md | 2026-12-23 |
| The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path: a service that fails a post-parse check (other than a policy route) is still left out alone, and essential services are still never left out or cut down. When startup refuses the configuration text itself (including a refused value inside an additional or essential service, or a missing group in a policy route), Ze executes itself once and runs the last configuration that ran on this router whole (or with whatever that earlier version itself left out), reports it under `doctor-config-rescue`, leaves the refused text untouched, and exits 1 only when no earlier version is recorded or that version is refused too. A plugin that fails while it starts still stops startup as before. | Exiting 1 on a refused startup configuration text when an earlier accepted configuration is recorded and valid; leaving out a policy route whose check failed; running an essential service cut down; reporting internal terminology instead of "earlier configuration" outside `doctor-config-rescue`. | plan/release/fixes/spec-start-from-an-accepted-configuration.md | 2026-12-24 |
| By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR, internal neighbors included. The operator can opt in per peer or per group with `session { advertise-llgr-stale enable; }`: an internal neighbor without LLGR then gets the route with NO_EXPORT and LOCAL_PREF 0 (RFC 9494 Section 4.6). The setting stays outside `graceful-restart`, because writing that container makes Ze advertise capability 64. In Thomas's words: "ok so let's allow what people expect". | Sending a long-lived stale route to an internal neighbor without LLGR when the operator did not ask for it; accepting the setting for a neighbor the configuration shows to be external; placing the setting under `graceful-restart`; sending the route under this setting without NO_EXPORT or LOCAL_PREF 0. | plan/records/ruling-llgr-stale-withheld-from-internal-neighbor-without-llgr.md | 2026-12-27 |

<!-- source: internal/component/config/storage/recovery.go -- ReadRecoveryConfig, RecordActiveAsRecovery -->
<!-- source: internal/component/config/storage/boot_record.go -- BootRecord.covers -->
<!-- source: cmd/ze/hub/rescue.go -- BuildRescueMark, newRescueGate, endRescue, recordRecoveryIfSettled -->
<!-- source: cmd/ze/hub/register_config_rescue.go -- init -->
<!-- source: cmd/ze/hub/rescue_report.go -- buildRescueReport, activateAndReportRescue -->
<!-- source: cmd/ze/hub/doctor_codes.go -- codeDoctorConfigRescue -->
<!-- source: cmd/ze/hub/confirm_window.go -- startConfirmWindow, announcingRecorder -->
<!-- source: cmd/ze/hub/managed.go -- wireManagedCommit -->
<!-- source: cmd/ze/hub/service_ssh.go -- wireSSHServer -->
<!-- source: cmd/ze/ze_core_start_recovery.go -- execRescueOrReport -->
<!-- source: internal/core/env/env.go -- StartupEnviron -->
<!-- source: pkg/zefs/keys.go -- KeyConfigRecovery -->
<!-- source: internal/plugins/policyroute/register.go -- init -->
<!-- source: internal/component/managed/baseline.go -- activeConfigStamped -->
<!-- source: internal/component/config/confirm/confirm.go -- WriteKind, ErrWriteKindUnspecified -->
<!-- source: internal/component/config/storage/cli/data_rpc.go -- restoreSelectedConfigFromSource -->
<!-- source: internal/component/config/storage/cli/data_rpc_config.go -- importDaemonConfig -->
<!-- source: internal/component/config/storage/cli/data_rpc_rollback.go -- rollbackDaemonConfig -->
<!-- source: internal/component/cli/testing/fixture.go -- headlessDaemon.commitOutOfBand -->
<!-- source: internal/component/api/config_session.go -- ConfigSessionManager.Commit -->

---

## Related Documents

- `buffer-architecture.md` - Iterators and lazy parsing
- `pool-architecture.md` - Deduplication pool design
- `update-building.md` - Wire format construction
- `api/architecture.md` - Pipe communication protocol
- `config/transaction-protocol.md` - Config transaction protocol design
- `bgp/structural-forwarding.md` - What left the forwarding critical path (Section 9)
- `bgp/fanout-dedup.md` - One materialization per policy group (Section 9)
- `rib/unified-locrib.md` - Cross-source best path, and the two triggers (Section 4)
- `rib/forward-handle.md` - Zero-copy wire access for state trackers (Section 4)
- `plugin/component-boundaries.md` - The four interfaces behind Section 19
- `config/system-update.md` - Why the update backend has its shape (Section 20)
- `diagnostics/crash-capture.md` - Capturing a panic when stderr goes nowhere
- `diagnostics/procfs-diagnostics.md` - The built-in ss, dmesg, lsof, and dig
- `storage/smart-health.md` - SMART polling, alerting, and self-test scheduling

---

**Last Updated:** 2026-10-08 (Added sources and read views section)
