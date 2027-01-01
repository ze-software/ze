# Documentation Testing

Ze ships native Go tools that compare documentation with the live registries
and source tree. Pre-commit verification selects the checks affected by a
change.

<!-- source: internal/le/doc/check/actions.go -- Actions -->
<!-- source: internal/le/doc/wiring/docwiring.go -- Run -->
<!-- source: internal/le/verify/engine/run.go -- RunMode, RunPart -->

## Quick start

```sh
./le doc check all              # Run all documentation tests
./le doc wiring    # Run changed-file-aware wiring/doc/inventory gate
```

`./le doc check all` runs every documentation checker and returns non-zero if any of
them report drift. Run it after editing documentation files, after adding or
removing plugins, or as part of review. `./le doc wiring` selects the
checks needed for the current diff and is a stage of Thomas's release check, `./le verify current`.

## What gets checked

| Native action | What it validates |
|---------------|-------------------|
| `./le doc yang-contract doc-drift` | Published counts and lists agree with live registries and the tree |
| `./le doc yang-contract command-contract` | Every YANG `ze:command` and every published `-api` rpc has a registered handler, every handler has a node, and every handler's method carries the prefix its registering package owns, as does every node no builtin handler serves, judged by the package that registered its module |
| `./le doc yang-contract usage-contract` | The model states every command's argument grammar, and no description spells one in prose |
| `./le doc yang-contract help-shape` | Every command node, every RPC, every offline local command and every config node declares a one-line summary a row renders whole, with a long text beside it, and the report states how much of each corpus is written |
| `./le doc index check` | Documentation source paths and claimed symbols resolve across `docs/`, `ai/patterns/`, `features/`, `ai/doors/`, and the website's own pages in Markdown and HTML |
| `./le doc check links` | Tracked path citations resolve |
| `./le doc check hierarchy` | `door-targets`, `readme-coverage`, `readme-links`, `root-reachability`, `index-paths`, and `subsystem-readme` across `ai/doors/` (`system.md`), `docs/`, `ai/INDEX.md`, the non-`docs/` index READMEs (`ai/patterns/`, `ai/doors/`, `ai/digests/`, `standards/`), and all required code-tree directories (`internal/`, `cmd/*`, `pkg/*`, `deploy`, `test`, `examples/plugin`) |
| `./le doc coverage check` | Enforces the shrink-only baseline `ai/doc-coverage-baseline.txt`, refusing new uncovered subsystems, missing `README.md`, catch-all `core-design.md` primary docs, uncovered CLI-root/plugin registries, stale baseline entries, and baseline growth |
| `./le ai digest` | Every `file:line` anchor in `ai/digests/*.md` resolves |
| `./le doc consistency` | Design references, cross-references, JSON tags, and package citations agree; every `.md` page a `// Design:` header names exists, and its `## Design decisions` section keeps the page format (`docs/architecture/README.md`, "Page format") |
| `./le doc wiring` | Changed files trigger their documentation and inventory checks |
| `./le doc ste check` | No ASD-STE100 habit grew against `HEAD` |

`./le doc check all` runs 15 stages in order: documentation drift, the
YANG/handler command contract, the command usage contract, command help shape,
source-anchor validation, the five rule checks (render, round-trip, gate map,
format, and digest), both discovery indexes (`ai/DOCS-TO-CODE.md` and
`ai/CODE-TO-DOCS.md`), the documentation hierarchy check (`./le doc check
hierarchy`), the documentation coverage baseline check (`./le doc coverage
check`), the problem journal report, and digest anchor validation.
`./le doc wiring` is the changed-file-aware pre-commit gate.
<!-- source: internal/le/doc/wiring/docverify.go -- docVerifyStages -->
<!-- source: internal/le/doc/coverage/baseline.go -- CheckBaseline -->

Among its checks, the added-symbol wiring check judges exported symbols the
change adds under `internal/` or `cmd/`. It refuses a symbol when no non-test Go
file under `internal/`, `cmd/` or `pkg/` names it on a line other than its
declaration, after stripping `//` comments. A public SDK alias is a consumer;
exports added under `pkg/` remain outside the candidate population. Three kinds
of symbol are exempt: an entry in the reviewed allowlist, a name ending in
`ForTest`, and an export of a test-only helper package. The test-only packages
are the list the `test-only-imports` tier check reads
(`docs/architecture/module-tiers.md`, "Test-only helpers"). The tier check
restricts these helpers to tests and tooling under `internal/le`, so the wiring
check exempts their exports without requiring a non-test reference.
<!-- source: internal/le/doc/wiring/wiring.go -- checkWiring -->
<!-- source: internal/le/doc/wiring/allowlist.go -- wiringAllowlist -->
<!-- source: internal/le/arch/testonly/testonly.go -- Packages -->

Beside it, whenever the change selects the added-symbol check, the
emit-without-subscribe check judges the whole production tree: every non-test
Go file under `internal/`, `cmd/` and `pkg/`, except `internal/le` and
`internal/test`. It refuses a typed EventBus topic that production code emits
and nothing subscribes, and names the file, line and variable of the handle
that declares it. The topics judged are the ones a package-level variable
binds through `events.Register` or `events.RegisterSignal`, so a topic
declared before its producer lands is no finding. A subscription is a
`Subscribe` call on any handle of the same topic, a three-argument
`Subscribe`, `SubscribeEvent` or `SubscribeEngineEvent` call that names the
topic, or a `MessageReceiveDecl` whose `Message` names it. A namespace or event
type a subscriber computes at run time matches any value, and a subscription
that computes both names no topic. A package-level handle whose topic does not
resolve from constants is a finding too, because the check cannot answer for
it. The check is static because `EventBus.Emit` counts only plugin-process
subscribers. A topic only external plugin processes receive is exempted in the
same reviewed allowlist, keyed by the handle's file and variable, with the
reason beside it.
<!-- source: internal/le/doc/wiring/wiring_emit.go -- checkEmitWiring, topicCensus -->
<!-- source: internal/le/doc/wiring/docwiring.go -- checkEmitWiring -->

<!-- source: internal/le/doc/yangcontract/actions.go -- Answer -->
<!-- source: internal/le/doc/index/actions.go -- Answer -->
<!-- source: internal/le/doc/check/actions.go -- Answer -->
<!-- source: internal/le/doc/consistency/consistency.go -- Answer -->
<!-- source: internal/le/doc/wiring/docwiring.go -- Answer -->
<!-- source: internal/le/doc/ste/actions.go -- Answer -->

### Native catalog lifetime

The `doc-drift` action builds a native daemon before reading its command catalog.
SIGINT or SIGTERM cancels that invocation's build or catalog command. The caller's
context bounds both phases: the fifteen-minute build bound and two-minute catalog
bound never detach them from a caller that stopped. Each process group is stopped
and joined before its temporary daemon directory is removed. A canceled build
starts no catalog command, and a canceled invocation returns a failure verdict.
The Go callers of `Drift`, `BuildDaemon` and `CommandCatalog` pass their context
explicitly.

The drift stage of `doc check all` has the same invocation-level cancellation.
The aggregate documentation checker still runs its independent later stages after
a failed stage; this is not a claim that one interrupt cancels that whole sequence.
<!-- source: internal/le/doc/yangcontract/actions.go -- runDrift -->
<!-- source: internal/le/doc/yangcontract/drift.go -- Drift -->
<!-- source: internal/le/doc/yangcontract/command_surfaces.go -- BuildDaemon, runCommandCatalog, runCatalogProcess -->
<!-- source: internal/le/doc/wiring/docverify.go -- docDriftStage, answerDocVerify -->

## When to run

| Situation | Recommended target |
|-----------|--------------------|
| After you write any prose, in any file | `./le doc ste review-changed` |
| After editing any file under `docs/`, `ai/patterns/`, `features/`, `ai/doors/`, `standards/README.md`, or `ai/INDEX.md` | `./le doc check all` (includes `./le doc check hierarchy`) |
| After adding, moving, or removing a Markdown page under `docs/`, `ai/patterns/`, `ai/doors/`, `ai/digests/`, or `standards/` | `./le doc check hierarchy` |
| After adding or removing a plugin | `./le doc check all` |
| After writing a path reference in ANY tracked file | `./le doc check links` (`./le doc check all` does not cover it) |
| After adding or renaming a YANG `ze:command` | `./le doc yang-contract command-contract` |
| After writing the `description` or the `ze:help` of a command node, an RPC or a config node | `./le doc yang-contract help-shape` |
| After writing the `ShortHelp` or the `Description` of a `registry.Meta` | `./le doc yang-contract help-shape` |
| While an agent writes a `ze:help` in any `.yang` file | `./le ai hooks pretool-writeedit` answers on the proposed text, before the file lands |
| After adding a doc validator, inventory source, command source, or exported Go API | `./le doc wiring` |
| Before opening a documentation PR | `./le doc check all` |

The full `./le doc check all` remains the explicit documentation review target.
Thomas's release check, `./le verify current`, runs `./le doc wiring`, which invokes the relevant doc,
command, inventory, and wiring checks for changed files.

<!-- source: internal/le/doc/wiring/docwiring.go -- Answer -->

The change is the unpushed range. The base is the merge base of HEAD and the
branch upstream, or of HEAD and `refs/remotes/origin/HEAD` when the branch
tracks none (`ResolveAnchor`, `internal/le/repo/changed/anchor.go`), and
the range runs from that base to the working tree. The gate is owed before a
push, so a change committed without a run is still judged by the next run.
The file set, the changed lines and every read of a file's earlier content
come from that one base, so a change in the range is never missing from the
file set. A file the change deleted is in the file set. A pure rename and a
mode-only change are in the file set with no changed line, because the file
set lists a rename as two paths and the line diff detects it. Neither hides a
claim: a mode-only change touches no symbol, and a claim on a renamed file
names the old path, which the change deleted, so that claim is unanswerable
and counted. A failed read of a file's earlier content fails the run: it is
never read as an empty file. A file named with
`changed-file <path>` that holds no hunk in the range answers every line. The
base reads refs only, so the detached worktree that Thomas's release check, `./le verify worktree`,
makes judges the same range. When no base resolves, the gate exits 2 and names
why, and no check runs.

<!-- source: internal/le/doc/wiring/docwiring.go -- Run -->
<!-- source: internal/le/repo/changed/lines.go -- LinesSinceUpstream, PathsSince -->
<!-- source: internal/le/verify/engine/run.go -- RunMode, RunPart -->

## How to interpret output

### `./le doc yang-contract doc-drift`

```
  Documentation drift detected (N issues)

  x docs/DESIGN.md:708: claims 19 interop scenarios, actual is 32
  x docs/DESIGN.md:0: plugin "bgp-nlri-vpn" registered but missing from Shipped Plugins table
  ...
```

Each issue points at a file, a line number (0 = file-level), and a
description. Most fixes are mechanical: update a count, add a missing
table row, remove a stale entry.

The fuzz count reads first-party `_test.go` files from the working tree,
including files not yet committed. It uses the documentation index's source
population by asking the index's own `SkipsDir` for every directory, so the two
walks cannot drift apart. That walk does not enter dot-prefixed directories,
`vendor`, `tmp`, `testdata` or `node_modules` at any depth, nor the top-level
`third_party/gokrazy/modcache` and `cache` (the build cache, whose stdpatch trees link into
whichever machine's GOROOT built them). Runtime evidence, module cache copies
and build cache links therefore contribute neither targets nor read failures,
while a package merely named `cache` is still counted. The Go
unit-test count applies the same exclusions within `internal`, `pkg`, and `cmd`.
A source file or directory that cannot be read still produces a finding,
including a failed scan root. Absent optional roots contribute no files and
no finding. A partial count is not evidence that a published claim is correct.

<!-- source: internal/le/doc/yangcontract/scan.go -- countFuzzTargets, countGoTestFunctions, countGoFunctions -->
<!-- source: internal/le/doc/index/docstocode.go -- SkipsDir, ModCache, Cache, walkGo -->

### `./le doc yang-contract command-contract`

```
# Command Validation

YANG commands: 97
Registered handlers: 69

## YANG commands with no handler (30)

  ze-bgp:show-decode  (show > bgp > decode in ze-bgp-tools-cmd)
  ...

## Handlers with no YANG command (0)
...
FAILED: 30 problem(s)
```

Each section it prints is a contract bug, and each one fails the run:
- YANG declares a command but no Go code registered an RPC or local handler -> dead command
- RPC handler registered but YANG doesn't declare it -> command unreachable from CLI
- A local handler (`command.MustRegisterLocal*`) whose path no YANG command node declares -> command missing from the tree
- An rpc whose published wire method no handler serves -> `ze schema methods` and `ze help ai '|' json` publish a method the daemon answers with "unknown method". The method is the one `yang.PublishedRPCs` gives it: the `ze:command` method of the node whose `ze:rpc` points at it. An rpc no node points at, and that declares no `ze:method`, is published under no name and is named as "(no ze:command node points at it)". The row names the wire method, the rpc and the module
- A wire method under a prefix its package does not own -> two subsystems can then spell one method, and the clash is found only when the daemon refuses to start (`ErrWireMethodHeld`). The prefix a package owns is `pluginserver.OwnerPrefix` of the package that called `RegisterRPCs`: `ze-` and the directory directly under `internal/component/` or `internal/plugins/`, `-cmd` dropped (`docs/architecture/api/wire-format.md`, "Method Naming"). The row names the method, the registering package and the prefix it owns; rename the method in the `ze:command` node and the `WireMethod` literal together. A node no builtin handler serves is judged by the package that called `RegisterModule` for its module, and its row names that module
<!-- source: internal/le/doc/yangcontract/contract.go -- foreignPrefixes, foreignCommandPrefixes -->

A run that loads no `-api` module is an error rather than a pass, because it
judged no declaration.
<!-- source: internal/le/doc/yangcontract/contract.go -- contractSatisfied, publishedRPCs, unservedRPCs -->

Local-handler discovery reads `cmd/ze/main.go`, the `register.go` and non-test
`register_*.go` files in `cmd/ze/*/`, and those same registration filenames
recursively under `internal/`. Test files, source backups and other Go
filenames do not declare handlers for this census. A registration source that
cannot be read or parsed fails the check.
<!-- source: internal/le/doc/yangcontract/contract.go -- localCommandRegistryFiles, LocalCommandRegistrySource, scanLocalHandlers -->

### `./le doc yang-contract help-shape`

```
# Command Help Shape

Command tree nodes: 611
Nodes that run a command: 395
Nodes with a summary: 611
Nodes with a long help: 396
RPCs: 211
RPCs with a summary: 211
RPCs with a long help: 87
Offline local commands: 19
Offline local commands with a summary: 19
Offline local commands with a long help: 12
Config nodes: 3174
Config nodes with a summary: 3109
Config nodes with a long help: 1459
Long help judged over: declarations this working tree added or changed against HEAD

Nodes with a broken summary: 1
RPCs with a broken summary: 0
Offline local commands with a broken summary: 0
Config nodes with a broken summary: 11

## Broken rules (23)

  missing-description 12
  char-cap          6
  word-cap          5

  command show bgp reject-asn known
    rule:    missing-description
    problem: the declaration carries a summary and no long text beside it
    summary: ...
  schema ze-filter-path-asn:policy/reject-asn/name
    rule:    char-cap
    problem: the summary is 110 characters (a one-line row renders 96)
    summary: ...
```

The gate walks FOUR corpora. A `-cmd.yang` node declares the CLI path an
operator types and, with `ze:command`, the wire method that path reaches. An
`-api.yang` rpc documents that method, and the node points at it with `ze:rpc`;
the plugin IPC modules in `internal/core/ipc/yang/` declare 28 more, each
with its own `ze:method`. Every
loaded module is walked, so a module whose name carries no `-api` suffix is
judged with the rest. An offline local command declares its help in a
`registry.Meta` beside its handler and reaches no YANG module at all, and
`ze help command '|' json` merges it with the tree (`internal/plugins/help/help_command.go`,
`collectCommands`). A CONFIG node declares its help in a `-conf` module, and
`entryShortHelp` (`internal/component/cli/completer.go`) puts it on the row
under the completion menu.

The first three corpora are held to the eight summary rules. The config corpus
is held to the two caps and to the pair rules, and to nothing else: the
summary of a config node is written over as many lines as its author needed,
and `entryShortHelp` collapses the whitespace before it renders, so a newline
in one is the normal spelling rather than a defect.

<!-- source: internal/le/doc/yangcontract/helpshape_schema.go -- collectSchema -->

#### What the config corpus IS

The population is the RESOLVED entry tree of the `-conf` modules, which is the
tree the completer itself walks. Deriving it settles three questions no rule
over statement keywords answers correctly.

| Statement | Judged | Why |
|-----------|--------|-----|
| A `container`, `list`, `leaf` or `leaf-list` in the config tree | Yes | `entryShortHelp` puts its `ze:help` summary on the one-line row |
| A `choice` or a `case` | No, but the walk descends through it | `effectiveChildren` (`internal/component/cli/completer.go`) walks THROUGH both and emits neither as a completion row, so neither text ever renders |
| A `module`, `submodule`, `revision`, `import`, `include`, `grouping`, `typedef`, `identity`, `feature` or `extension` description | No | It never becomes an entry, so no row renders it |
| A `leaf` in a `-cmd.yang` module | The two caps, off the command tree (`arguments`, `helpshape.go`), once for each declaration | `argDefFor` passes the leaf's `ze:help` to the constructor as `ArgOptions.ShortHelp` (`ArgDef.ShortHelp()`), which `ze help command '\|' json`, the web form and the site catalog print. A leaf a container above the command declares is judged under that container, not once for each command that inherits it. The report prints `Argument texts judged` and `Argument texts with a summary` |
| A `leaf` under an `rpc` input or output, or under a `notification`, in any module | The two caps, off `ExtractRPCs` and `ExtractNotifications` (`leaves`, `helpshape.go`) | The leaf's `ze:help` reaches `ze help ai '\|' json`, the MCP tool `title` and the gRPC schema. The report prints `RPC leaf texts judged` and `Notification leaf texts judged`, each with its `with a summary` line |
| An `rpc` | By `collectRPCs`, wherever it is declared | Judging it here would refuse one declaration twice |
| An `enum` value on any leaf, a list key included, and a union's enumeration members | The two caps, never the long-text rule | `valueCompletions` and `listKeyCompletions` put each value's `ze:help` summary on the completion row, both through `yang.EnumValueSummaries`, and the site reference lists the same values. An enum declares its summary as `ze:help` alone, and nothing reads a `description` on an enum. The report names the rendered count and how many declare a summary |
| An `enum` reached through a `typedef`, in a union member included | The two caps, as an enum the leaf declares itself | `yang.EnumValueSummaries` follows the typedef reference goyang resolved to the typedef's own `enum` statements, so the value renders with the summary the typedef declares and the caps judge it |
| A node another module AUGMENTS in | Yes, under the module it augments | It is in the tree, so `ze-role` and the other BGP plugin modules are judged without the gate knowing they exist |

A false refusal here is expensive rather than noisy. Given a brief with no
population rule, three agents shortened exactly the module and revision
descriptions and moved the prose into `//` comments. A YANG description is
schema that standard tooling reads and the schema output publishes, and a
comment is neither, so all three passes were reverted.

#### The pair rules

| Rule | What it refuses |
|------|-----------------|
| `missing-short-help` | A config node declaring no `ze:help` at all. An empty row under the completion menu tells an operator the name exists and nothing else |
| `missing-description` | A declaration carrying a summary and no long text beside it |
| `description-restates-short-help` | A long text byte-equal to the summary beside it, once each is trimmed |
| `description-cap` | A long text past `command.MaxDescriptionBytes`, the same limit that `refuseNodeHelp` checks on an external plugin's command node |

Every one of the three is absolute, and so is `missing-short-help`. A declaration
an operator can reach owes both texts wherever it was written.

`missing-description` was scoped to what the working tree added or changed against
`HEAD` while 193 declarations in the corpus carried a summary alone. Those are
written, so the rule holds over the whole tree and the `HEAD` baseline that
scoped it is gone. There is no file to append a path to, and no scope line in
the report: a summary with no long text beside it is refused wherever it sits.

<!-- source: internal/le/doc/yangcontract/helpshape.go -- judgePair -->
<!-- source: internal/component/plugin/stage1/stage1_help.go -- RefuseNodeHelp -->

The third corpus is read two ways, because Go forbids importing a main package.
The registrations this binary links are read from the registry. The four
`cmd/ze` declares in `package main` are read from its source, and a registration
there whose path is not a literal STOPS the gate rather than being skipped. A
path the command tree also holds is left to the command half: the catalog
publishes the node's description for such a path and never the registration's.
Development commands under `le ` are left out, for the reason the published
catalog leaves them out.

The coverage counts say how much of each corpus is written. A node with no
summary and a node with no long help are both counted, so an unwritten command
is visible rather than silent. Each refusal opens with its surface, `command`,
`rpc`, `local` or `schema`, then the name that finds it. That name is the CLI
path for a command node and for a local command, `<module>:<rpc-name>` for an
rpc, and `<module>:<node>/<node>` for a config node. A
summary that breaks two rules is reported twice. The report therefore states the
number of nodes, of RPCs and of local commands as well as the number of
refusals.

Fix the summary in the YANG `ze:help` of that node or that rpc, or in the
`Description` of that registration. Prose that does not fit one short sentence
belongs in the `description` beside it, or in the `Description` beside it, which no
one-line surface reads.

### The write hook, an edit before the gate

`./le ai hooks pretool-writeedit` reads the PROPOSED text of any `.yang` file
an agent writes or edits, and warns with exit 1. It loads no YANG model. It
reads the file it was handed, which is not on disk yet. It never speaks for the
tree: `./le doc yang-contract help-shape` is the gate.

<!-- source: internal/le/hookruntime/writeedit.go -- writeYangDescription, scanYangText -->

| Rule | What it refuses |
|------|-----------------|
| `char-cap` | A `ze:help` longer than 96 characters. `overlayInnerWidth` clamps every CLI overlay to [48, 96] characters. A longer summary cannot render whole in any of them |
| `word-cap` | A `ze:help` of more than 25 words. The bound is `ste.MaxDescriptiveWords`, which the help-shape gate holds a summary to |
| `shape` | A `ze:help` carrying a semicolon, or one that does not end in a full stop |
| `description-restates-short-help` | A `description` that repeats the `ze:help` beside it word for word |

The three summary rules hold one population: the statements whose text reaches a
one-line operator surface. Those are `container`, `list`, `leaf`, `leaf-list`,
`choice`, `case`, `action`, `rpc` and `notification`. The owner is the nearest
enclosing statement, so a leaf inside a grouping is judged and the grouping is
not.

A `module`, `submodule`, `revision`, `import`, `include`, `grouping`, `typedef`,
`identity`, `feature` or `extension` description is schema documentation that no
row renders. The hook passes it whatever its length. Capping one invites the
repair that moves the prose into a `//` comment. Standard YANG tooling cannot
read a comment, and the schema output does not publish one.

A `leaf` and a `leaf-list` are judged under the pair rules in a config module
and under the two caps alone in a `-cmd.yang` or an `-api.yang` one, because
different producers read them. `extractArgDefs` walks every child of a command
container and calls `argDefFor`, which passes the leaf's `ze:help` and its
`description` to the constructor as `ArgOptions.ShortHelp` and
`ArgOptions.Description` (read back by `ArgDef.ShortHelp()` and
`ArgDef.Description()`), and every
command surface prints the one it has. `entryShortHelp` puts a config leaf's
`ze:help` summary on the completion row. The file name is what separates the
two at the level the hook reads.

<!-- source: internal/component/config/yang/command.go -- extractArgDefs, argDefFor -->
<!-- source: internal/component/cli/completer.go -- entryShortHelp -->

Each finding names the file, the statement that encloses the text, the rule, and
the measured value beside its bound. The text is joined across its concatenated
parts and its lines, and its whitespace is collapsed. The author is therefore
told what an operator will read, and not how the module was wrapped.

The hook reads one Edit region as readily as one whole file. That is where its
two silences are reported rather than hidden. A `ze:help` the region carries
with no statement around it is counted as NOT judged, because nothing says which
surface renders it. A string or a comment the scan cannot close is reported as
text that does not read as YANG. No text in that file is judged. A scan
that stopped early must not read as a file that broke no rule.

## How to fix common issues

| Issue | Fix |
|-------|-----|
| Plugin count claim wrong in DESIGN.md | Update the number; the script reports the actual count |
| Family list missing entries in DESIGN.md | Add the missing entries; the script lists which |
| `.ci` test count claim wrong | Update the count or phrase it as an approximate dated claim |
| Feature inventory row has no status | Add one of: Supported, Partial, Experimental, Stub-backed, Rejected, Future |
| Functional test release-gate list wrong | Update `docs/functional-tests.md` to match `internal/le/test/functional/catalog.go` |
| Stale text parser allocation claim | Update `docs/architecture/api/text-parser.md` to describe `textparse.NewScanner` and source-linked result allocations |
| Stale source anchor path | Fix or remove the `<!-- source: ... -->` path, then rerun `./le doc check all` |
| `CLAIM: ... names 'Sym', which is not declared there` | Read the anchored file. When the symbol moved, point the anchor at the file that DECLARES it; when the name changed, write the new one; when the symbol is gone, the sentence above the anchor is wrong too, so fix the sentence. Never reword a real symbol into prose to silence the finding: the check already ignores a token the anchored file names anywhere, so a finding means the token is absent from that file, which no call, field, parameter or env key of that file can be |
| `cannot read the anchored file, so its symbols are unverifiable` | The anchor points at a file the checker could not read or decode. Fix the path. The check fails closed here on purpose: an unreadable file proves nothing about the claims above it |
| `doc-links: ignore marker states no reason` | Write the reason inline, `<!-- doc-links: ignore (why this path cannot resolve) -->`, or delete the marker and repair the reference it was hiding. A marker with no reason is a silent allowlist |
| Plugin in registry but not in Shipped Plugins table | Add a row to `docs/DESIGN.md`'s Shipped Plugins table |
| YANG `ze:command` with no handler | Remove the YANG declaration OR write the handler in `internal/component/<area>/cmd/` or `cmd/ze/<area>/register.go` |
| Handler with no YANG `ze:command` | Add a YANG declaration in the appropriate `*-cmd.yang` schema |
## How the tools find drift

`internal/le/doc/yangcontract.Answer` imports `internal/component/plugin/all` so all
plugins register themselves, then queries `registry.All()` and
`registry.FamilyMap()`. It walks the `.ci` files and reads the native functional
suite catalog from `internal/le/test/functional`. It compares those facts with
claims in `docs/DESIGN.md`, `docs/comparison.md`, `README.md`, and
`docs/functional-tests.md`. `docs/features.md` is not among them: that page is
rendered from `features/*.md`, so its status cells hold only the vocabulary's
labels (`docs/contributing/feature-maturity.md`).

`internal/le/doc/yangcontract.Answer` imports the same set plus the BGP cmd plugin
schema/handler packages, loads the YANG modules, and walks the schema tree
looking for `ze:command` extensions. For each extension it checks
`registry.CollectRPCHandlers()` for a matching method name.

`./le doc index check` scans every Markdown source anchor across `anchorDirs`
(`docs/`, `ai/patterns/`, `features/`, and `ai/doors/`) and refuses a missing
source path or undeclared symbol. `./le doc index update` regenerates the two
unified bidirectional indexes (`ai/CODE-TO-DOCS.md` and `ai/DOCS-TO-CODE.md`)
from the union of `// Design:` headers and `<!-- source: -->` anchors.

The check also judges the anchors of the website's own pages: every `.md` and
`.html` file under `website/`, the comparison pages included, except
`website/AI.md`, `website/changes/`, `website/blog/`, `website/talks/` and
`website/assets/`. Index, contributor, license, reference, and style pages that
state no Ze behavior carry no `<!-- source: -->` link, and `drawnPage`
templates under `website/pages/` (`internal/le/site/drawn.go`) follow their
own template shell rather than Markdown/authored source stripping. A stale path
or an undeclared symbol in an anchored page is a finding like any other. The
report counts these pages and their links on a line of their own.

They are a second population, and the first never holds them. A link on a
website page does not put that page in the two indexes, does not count as
documentation coverage, and does not make the page required reading before an
edit of the Go file.
<!-- source: internal/le/doc/index/website.go -- IsWebsitePage, WebsitePages, WebsiteClaimsByPath, judgeWebsite -->

One walk of `anchorDirs` feeds the path and symbol checks. An anchor is
`<!-- source: <path> -- Sym1, Sym2 -->`. `internal/le/doc/index.CheckCodeIndex`
keeps an identifier or dotted method chain from the claim and compares it with
the declarations in the anchored Go file. The scan is independent of build
tags, so a Linux declaration remains visible on a macOS host.

The same walk answers the opposite question. `internal/le/doc/index.ClaimsByPath`
maps a code path to the claims written about it, each with the symbols its
anchor names, and the `doc-drift` check in `internal/le/doc/wiring` refuses a
commit that changed one of those symbols and left its page alone.
<!-- source: internal/le/doc/wiring/checks.go -- checkDocDrift, touchedSymbols -->
<!-- source: internal/le/doc/index/touched.go -- TouchedSymbolsIn -->
The check reads the diff hunks, maps each to the declaration it lands in, and
compares those names with the anchor's claim. So an edit elsewhere in the same
file reports nothing, and a page counts for itself alone. A test file is out of
scope. A claim naming no resolvable symbol blocks nothing and is counted in the
verdict line, because silence and "nothing to say" must not read alike.
`ai/rules/documentation.md` states the obligation this enforces: the page edit
belongs in the same work as the code edit.

Four mechanisms read these claims, and each answers its own question:

| Mechanism | Pages it reads | What it answers |
|-----------|----------------|-----------------|
| `./le doc index check` | `anchorDirs` and the website pages | Does each link still name a file and a symbol that exist? |
| The `doc-drift` check of `./le doc wiring` | `anchorDirs` | Did a change to a claimed symbol leave the page that claims it alone? |
| The reviewed-claim ledger, below | the claims the `doc-drift` check flags | Did a reader compare the claim with the change and find it still true? |
| `./le doc pages list` | the pages of `docs/` and `features/`, and the website pages | Which public pages does a change reach? It refuses no page. The closure of a spec asks about the owed ones ([committing.md](https://github.com/ze-software/ze/blob/main/docs/contributing/committing.md), "What the command refuses") |

The `doc-drift` check reads no website page, so an edit to a symbol that only a
website page claims reports nothing there. The page list names that page, and
reads the feature declarations and the wiki beside these claims
([le-tooling.md](https://github.com/ze-software/ze/blob/main/docs/architecture/le-tooling.md), "The public pages a change
reaches"). Both compare a claim with a change through one function. A page the
list puts first because its symbol changed is still refused by `doc-drift`
until it is edited or reviewed.
<!-- source: internal/le/doc/index/touched.go -- ClaimedSymbolsTouched -->
<!-- source: internal/le/doc/pages/pages.go -- pagesReached -->

A change that preserves behavior leaves every claim about its symbol as true as
it was. A branch swap, an early return and a split guard are examples. A page
edit made only to satisfy the check is banned, so the reader who compared the
claim with the change records a reviewed claim instead. The ledger is
`plan/doc-reviewed/<session>.md`, one shard for each commit session, named after
the eight-hex id `./le commit session` prints. Each shard holds one table:

| Doc | Source | Symbol | Commit | Reason |
|-----|--------|--------|--------|--------|
| `docs/contributing/go-style/control-flow.md` | `internal/le/arch/compoundguard/compoundguard.go` | `Check` | `447c5c24da` | branch swap, same statements; the claim about which lines are judged is unaffected |

The key is Doc, Source and Symbol, never a line number. Commit is the object id,
7 to 40 lowercase hex digits: a ref such as `HEAD` moves, so the check refuses
it. The check reads every shard, so a claim another session reviewed stays
accepted. A flagged claim is covered only when both of these hold:

- Every unpushed commit (between the upstream base and HEAD) that changed a
  line of Symbol has a row for the claim's key.
- The working tree does not change Symbol after HEAD.

A claim that fails either stays a finding, and the finding names each commit
with no row (`447c5c24da changed Documented and has no reviewed row`) or the
working-tree edit. Each of these is a finding of its own, with the shard and
the line: a shard with no table, a row with the wrong cell count or an empty
cell, a Commit that is not an object id or that the repository does not hold, a
key that matches no claim anchor, and an unpushed commit that did not change
the row's Symbol. A row naming a pushed commit covers nothing. A merge commit
that changed Symbol against its first parent needs a row of its own. When an
unpushed commit renamed or copied a file into Source, no row covers any claim
on that Source, because an edit made before the rename is not at Source and no
row can name it. That claim needs a page edit. The ledger is judged on every
run, including one with no changed Go. When rows cover claims, the verdict line
counts them.

A reviewed claim is only for a change that preserves behavior. A change to the
behavior a claim states MUST edit the page, in the same work as the code
(`ai/rules/documentation.md`). A row that accepts a false claim hides exactly
the defect this check exists to find.
<!-- source: internal/le/doc/wiring/reviewed.go -- ReviewedDir, readReviewLedger -->

`internal/le/doc/check.Answer` walks the instruction corpus for paths,
`// Design:` targets and hook names. Its last two checks do not use that
corpus. `sweepTracked` in `internal/le/doc/check/links.go` reads every file
`git ls-files` names, one time, and checks both `doc-links: ignore` marker
reasons (`ignoreMarkers` and `markerReason`) and dead path citations
(`citation.Paths` and `pathResolves`) in that single walk.
Check 4 reports a `doc-links: ignore` marker that states no reason, because a
marker outside the walked corpus suppresses nothing and nobody audits it.
Check 5 reports a path reference that does not resolve, in any tracked file.
Two moves remove a finding: repair the reference, or mark its line with a
marker that states why the path cannot resolve.
A token is a repository path only when its first segment is one `knownRoots` in
`internal/le/doc/citation/citation.go` names. `etc/` is not one: the repository
tracks nothing there, and a page that writes `etc/ze` means the config directory
below an install prefix. The tracked sample is cited as `deploy/etc/ze/ze.conf`.
<!-- source: internal/le/doc/check/links.go -- checkLinks, sweepTracked -->
<!-- source: internal/le/doc/citation/citation.go -- knownRoots, Paths -->

The references that predate check 5 are grandfathered in
`internal/le/doc/check/testdata/doc_citation_baseline.txt`, one
`citing file<TAB>dead target` pair per line. It records pairs rather than bare
targets, so a new file that cites an already-dead target is reported. The check
compares the file with its version at `HEAD` and refuses every pair that `HEAD`
does not hold, so the baseline only shrinks.

Repair a citation and delete its pair from the baseline in the same change.
`./le doc check links` validates the result against the working tree and warns
when a baseline pair is no longer needed. The command does not rewrite the
shared baseline, so one session cannot absorb another session's unfinished
edits.

`citation.Excluded` in `internal/le/doc/citation/policed.go` keeps external,
record, and frozen trees out of the tracked citation scan: `vendor/`,
`third_party/`, the `plan/` record trees (`plan/handover/`, `plan/journal/`,
`plan/known-failures/`, `plan/learned/`, `plan/audits/`, `plan/records/`, and
`spec-*` files across every spec bucket), frozen site fixtures
(`internal/le/site/testdata/`), and the pinned benchmark input
(`test/perf/filter-a6/textera_bench_test.go.txt`). `citation.Policed` keeps live
instruction files matching `citation.CorpusGlobs` (`plan/README.md`, the two
spec templates, and the learned indexes) policed even where they sit inside an
excluded tree.
<!-- source: internal/le/doc/citation/policed.go -- Excluded, Policed, CorpusGlobs -->

`./le doc check hierarchy` enforces six invariants across the documentation
hierarchy: `door-targets` verifies every `<!-- door-base: -->` path in
`ai/doors/*.md` resolves on disk; `readme-coverage` verifies every directory
under `docs/` with non-gitignored Markdown carries a `README.md` linking its
direct pages and child directories, and checks the same direct coverage for the
non-`docs/` index READMEs (`ai/patterns/`, `ai/doors/`, `ai/digests/`, and
`standards/`); `readme-links` verifies every local link in those index READMEs
resolves on disk; `root-reachability` walks links from `docs/README.md` to every
non-gitignored page under `docs/`; `index-paths` verifies every backticked
Markdown path in `ai/INDEX.md` resolves from the repository root; and
`subsystem-readme` verifies every required subsystem and code-tree directory
(`internal/`, `cmd/*`, `pkg/*`, `deploy`, `test`, `examples/plugin`) carries a
valid `README.md` naming a dedicated primary design document under
`docs/architecture/` (never catch-all `core-design.md`).
<!-- source: internal/le/doc/wiring/hierarchy.go -- CheckHierarchy -->
<!-- source: internal/le/doc/wiring/hierarchy_subsystem.go -- checkSubsystemReadmes -->

`internal/le/doc/consistency` parses `// Design:`, `// Detail:`, `// Overview:`, and
`// Related:` comments, checks their symmetry, and reports references to
packages that no longer exist.

The same package reads every `.md` page a header line before the `package`
clause names (each word before the ` -- ` separator that ends in `.md`, in a
Go file outside a `testdata` directory). A page that does not exist is a
`design-refs` error on the file and its header line. On a page that exists,
the `## Design decisions` section is judged by the page format: each row's
four cells, its Date, every Source entry, the columns and a repeated heading
are `design-decisions` errors naming the page and the row. A page with no
section is reported as nothing. The judgment is also registered as a
change-set check, so `./le commit create` refuses a malformed row the commit
adds and a row present at its parent that it changes or removes without
Thomas (`docs/contributing/committing.md`, "What the command refuses").
<!-- source: internal/le/doc/consistency/consistency.go -- checkDesignRefs, designHeader -->
<!-- source: internal/le/doc/consistency/decisions.go -- designTargets, ParseDecisions, JudgeDecisionRow, checkDesignDecisions -->
<!-- source: internal/le/doc/consistency/decisionschange.go -- judgeDecisionRows -->


## Adding a new documentation check

1. Add callable Go behavior to the owning package under `internal/le/`.
2. Add one action to that package's table and register its area through
   `leroot.Register`. A related check joins an existing area rather than opening
   another root name.
3. Register the action with `internal/le/le/root` and expose it as
   `./le <area> <action>`.
4. Add the callable action to `internal/le/doc/wiring` when changed files should
   trigger it during pre-commit verification.
5. Add its producer and exact command to this page and `ai/INDEX.md`.
6. If agent rules need the command, edit the canonical rule point and render the
   rule corpus through `./le ai rules update render`.

Repository tooling is compiled Go under `internal/le`; package-owned fixtures
belong in that package's `testdata/` directory.

## See also

- `ai/rules/writing.md` -- canonical documentation rules,
  including the BLOCKING Documentation Update Checklist for specs
- `ai/rules/repo-maintenance.md` -- required discovery updates and native gates when new
  checks, tools, or verification gates are added
- `internal/le/doc/check` and `internal/le/doc/wiring` -- documentation checks,
  command validation, and changed-file wiring
