# Running Development Commands

### Session init descriptors

Session seeding inherits the held executable at fd 3 and its accepted private
config directory at fd 4. `ze.session.seed.directory` carries only the durable
directory label. Before ordinary crash initialization, `seedinit.Dispatch`
requires the directory descriptor and checks its type, owner and private mode.
It accepts only `init --seed` or `init --from` naming that directory's canonical
seed. The durable label must match the launched binary's lexical config label.
That comparison does not reopen either path.
<!-- source: internal/core/seedinit/register.go -- Dispatch -->

An environment label alone cannot
authorize a pathname open. Conflicting
config, blob and crash overrides are refused rather than stripped.
<!-- source: internal/core/seedinit/register.go -- Dispatch -->

The init owner registers this bounded startup entry. Its storage operations
borrow the admitted handles, and its crash capture writes under their retained
root. The parent closes each borrowed launch descriptor after the child returns.
the child closes its inherited descriptor and roots after init. Durable import
Source/Archive names never contain descriptor paths. Ordinary invocations without
the internal marker keep ordinary startup.
<!-- source: internal/core/seedinit/register.go -- Dispatch, Register -->
<!-- source: internal/le/job/process.go -- RunProcess -->

Linux converts fd 4 through `/proc/self/fd/4`.
Darwin, FreeBSD, OpenBSD and NetBSD use `/dev/fd/4`.
Both routes validate the actual descriptor's type, owner and private mode.
The acquired root must also match the inherited descriptor's identity.
The descriptor filesystem must be available. Native Darwin/BSD execution is
not verified on the Linux development host. Source checks and cross-platform
typechecking are separate evidence, not runtime proof.
<!-- source: internal/core/seedinit/register.go -- Dispatch, Register, Environment -->
<!-- source: internal/core/seedinit/directory_unix.go -- inheritedDirectory -->
<!-- source: internal/le/job/process.go -- RunProcess -->

<!-- source: internal/le/go/toolchain, internal/le/repo/changed, internal/le/test/functional, internal/le/session, internal/le/job, internal/le/hookruntime, internal/le/verify, internal/le/scratch -->

How the `./le` action surface, the session scratch tree, and the Bash guard
behave. The obligations that follow from this page are `ai/rules/commands.md`.

## Finding a command and what it takes

`./le '|' json` answers le's whole surface as one document. It names every
registered area, the group it renders under, its `short-help` and its
`description`. An area that registered an action table also carries each action,
with its verb, its one-line `summary`, its whole purpose, its write flag and its keyword grammar. Each keyword carries its `kind` (such
as `switch`, `path`, `uint` or `enum`), its `help` line, whether it is
`required` or may `repeat`, and an enum's `values`. The bar is quoted because a shell
consumes an unquoted one. `| yaml` and `| table` render the same payload.

`./le` with no argument prints that manifest as the root help page, and
`./le help` and `./le --help` print the same bytes. All three write to stdout
and exit 0. The one exception is a person at a terminal: when stdin and stdout
are both terminals, a bare `./le` opens the menu instead (below), so an agent,
a pipe, CI or a redirection always gets the page. The page has one block for the single-word commands and one per
namespace, its heading followed by the namespace's short summary; each line is
the name, the area's group as a tag in brackets, and the area's short summary
whole. Every short text le prints (an area's or a namespace's summary, an
action's `Summary`, a keyword's `Help`, a value's line) is declared as one line
of at most 60 characters, and every namespace, area and action also declares a
long description, one to three sentences, that its own page and the menu print. Every page wraps to the terminal's width, or
to 100 columns when stdout is a pipe, so a page read through a pipe is the same
on every host.

`./le <area> <verb> --help` (or `./le help <area> <verb>`) prints one action's
page on stdout: its whole purpose, its usage line, and one line per keyword
giving its kind, whether it is required or repeats, and its help. The dispatcher
renders it from the registered action table and calls no handler. The help word
therefore starts no work, whatever the area does with its first argument. In the
usage line a required keyword prints bare, an optional one prints inside
brackets, and a keyword that repeats carries a trailing ellipsis.
`./le help <area> <verb> <keyword>` prints one keyword's page, with the meaning
of its kind and its values. When a line is refused, stderr carries the error,
then that one action's usage and keyword lines, never the area's other actions.

The bare word `help` that a declared keyword introduced is that keyword's VALUE,
and the action runs. `./le repo rewrite replace file <path> old beta new help`
replaces `beta` with the word `help`. The registered table tells a value from a
question, so the two never collide in an area that declares one.

A value never begins with a dash. le follows GNU option syntax, and
`ai/rules/cli.md` declares le's whole option set: `--help`, `-h`, `--version`
and `-V`. A dash opens a long option, or a cluster of one-letter short options.
`-help` is therefore not the word `help` with one dash. It is `-h` followed by
`-e`, `-l` and `-p`: a help request, then three options le does not declare.

An action that dispatches through its action table refuses a dash-leading word
in every value slot, the last one included, and answers 2. `./le verify status
check path --help path internal` refuses and reads no path. `./le repo rewrite
replace file <path> old beta new --help apply` refuses and writes nothing.
`./le test stress-repro run suite -help` refuses the cluster by name and starts
no burn. Only the bare word, which carries no dash, can be data.

Four spellings ask for help, and the set is closed: `help`, `--help`, `-h` and
`-help`. A trailing one asks the question where it stands in place of the next
keyword, so `./le test stress-repro run --help` and `./le test stress-repro run
suite bgp --help` print the action's page and run nothing. Every area declares
a table, or a pass-through one for an area whose words are another program's:
le refuses to start while one declares neither, naming the area. It refuses
as well while an area, an action, a keyword or a value an enum declares has no
text, naming the item and the package the text goes in (`docs/architecture/core-design.md`,
"Every word le offers says what it does").

Every other option travels on. An area with a table refuses it, except after
a keyword of kind `argv`, which ends the grammar: every word after it is
another program's line, handed over as typed. `command <argv...>` is that
keyword, so `./le job run label x command echo -html=cover.out` prints
`-html=cover.out`, and `./le job run label encode-list command ./le test bgp
encode --list` hands `--list` to the child. A pass-through area
(`leroot.RegisterForwarding`) hands every word after its name to its program,
a trailing help spelling included: `./le mrt statistics --help` is the MRT
analyzer's own `statistics --help`.

A line whose last word is a help word is a help question to that program,
read the same way by the pretool hook and by a test runner
(`leroot.PassThroughAsksForHelp`). The hook lets a subagent type it, since it
starts no work, so a test runner (`./le test bgp`, `./le test editor`, every
suite) answers it in the calling process, with no job slot, and prints its
usage and runs nothing: `./le test bgp help`, `./le test bgp plugin help` and
`./le test ospf -a --help` print help, and never queue behind another
session's suite. Every other `./le test <runner>` line is a run, which the
hook hands back from a subagent; a whole suite still needs `-a`.

<!-- source: internal/le/le/root/heavy.go -- PassThroughAsksForHelp -->
<!-- source: internal/le/test/harnesstool/harnesstool.go -- admitRun -->
<!-- source: internal/test/cli/helpers.go -- asksForHelp -->

A shape rule cannot replace the four words. Only the grammar an area publishes
tells le its own option from one you forward to a child.

<!-- source: internal/le/le/root/manifest.go -- Manifest -->
<!-- source: internal/le/le/root/dispatch.go -- Dispatch, helpTrailing -->
<!-- source: internal/le/le/action/parameter.go -- parameterForm, parseArguments -->
<!-- source: internal/le/le/root/leroot.go -- requireEveryAreaHasATable -->
<!-- source: internal/le/le/root/namespacesummary.go -- requireEveryNamespaceHasASummary -->

### At a terminal: the menu, and prompting for a missing value

With stdin and stdout both terminals, a bare `./le` opens the drill-down menu
ze opens for a bare `ze` (`docs/architecture/cli/tui-launcher.md`), over le's
derived command tree: the first screen lists every first word with what it is
for, in the declared short summary shown whole in the right column. Enter on a
namespace or an area opens its members under a header holding that node's long
description, wrapped to the screen, and Enter on an action runs it. `ze`'s own
menu prints no such header and is unchanged. Typing
filters the level, Left and Backspace go back, Escape goes back or quits, and
`q` quits while no filter is typed. Quitting runs nothing and exits 0.

At a terminal, a line that names an action but leaves out a value the action
declares required is not refused: le asks for each missing value in turn, the
positional one first, with Tab offering what `le completion words` offers at
that place, and the paths on disk for a path or a spec file. A directory Tab
cannot list (it is a file, or cannot be read) is named on stderr once the
prompt closes, with the command that shows why, so an empty offer is never
read as an empty directory. Optional values are never asked. Enter on an
empty answer keeps asking. Once every value is given, le prints the whole line
to stderr after `running: `, so it is never read as the command's output, and
runs it:

```
$ ./le spec claim
spec (the spec file this session takes): plan/<bucket>/spec-<name>.md
running: le spec claim plan/<bucket>/spec-<name>.md
```

A line chosen at the menu is echoed the same way, whether or not anything was
asked. Ctrl-C or Ctrl-D at a prompt runs nothing and exits 2. Off a terminal
nothing is asked, because a prompt on a pipe would wait forever: the line runs
and is refused with that one action's usage, as above. A pass-through area and
a forwarding action are never prompted, since their words are another
program's. A prompt never answers the whole-tree gate: a full verification
still asks its own terminal question once the line is complete
(`internal/le/le/human`). `ze le` behaves identically under its own name.

<!-- source: internal/le/le/root/prompt.go -- fillLine, missingIn, candidatesFor, pathsFrom, noteUnlisted, openMenu -->
<!-- source: internal/le/le/action/leaction.go -- Missing -->
<!-- source: internal/component/cli/menu/prompt.go -- Ask -->

### The whole surface for an agent: `le help ai`

`./le help ai` prints the sections it answers. Each section is a word:
`commands` lists every namespace with what it is for, then every area, each action
with the vocabulary verb it performs when its word is a name (`does`), and each parameter with its kind, its
values, whether it is required and whether it repeats, and the program a
pass-through area hands its words to, and every hidden area (one Ze spawns,
absent from help pages and completion) marked hidden; `groups` the purpose tags; `verbs` the
closed verb vocabulary (below); `exit-codes` what each code means and who answers another
program's; `launcher` the words the `./le` script reads before le starts
(below); `all` every section. Render it with the pipe layer, never a flag:
`./le help ai commands '|' json`, `./le help ai all '|' yaml`. A dash-leading word
(`--json`, `--ai`) is refused with exit 2 and the refusal names
`le help ai '|' json`. `ai` is the one reserved word after `help`, so the
`ai` namespace's own page is `./le ai help`. A word after `help ai` that is
no section and begins a command of the `ai` namespace pages that command, as
`le help` pages any other: `./le help ai sync update` prints the `ai sync
update` action's page. A section word always answers the section, and le
refuses to start while an `ai` command's first word after `ai` is spelled
like a section, so no command is left without a help spelling. A word that is
neither is refused with exit 2, naming the sections and the `ai` commands.
`ze le help ai` answers the same, its program reading `ze le`.

A verbless action, an area's sole action that the area word alone runs
(`./le rollback`, `./le spec claim <spec>`), keeps the `verb` key with an
empty value in the JSON and always carries `does`. The text puts `(no verb)`
where the verb goes, so the summary after it never reads as one, and ends each
action line that declares a verb with `(does <verb>)`.

<!-- source: internal/le/le/root/helpai.go -- helpAI, answerHelpAI, actionOf, asksAIReference, requireNoAICommandShadowsASection -->
<!-- source: internal/component/aihelp/reference/reference.go -- Reference, Action, VerblessColumn, writeCommands -->

### What le's exit codes mean

Every le command answers one of four codes, so a script or an agent reads the
kind of failure from the code alone. `./le help ai exit-codes` prints the same
table from its one declaration.

| Code | Meaning |
|------|---------|
| 0 | the action did what it names, or a help question was answered |
| 1 | the action ran and found a problem (a gate's violations, a review that is not clean), or the operation it ran failed |
| 2 | usage error: an unknown command or action, a word a namespace does not hold, a stray or dash-leading word, a missing or malformed value, a refused rendering flag |
| 3 | could not run (or a `.ci` test selection examined nothing): the checkout, a file or a program the action needs is absent or unreadable, a `\| save` could not write its file, or a `.ci` runner executed zero tests |

The table's parser makes every usage refusal before the action runs: a value
its kind does not accept (`max-areas many`) and a required value left out on
a pipe are refused there, with the one action's usage. Two kinds of command
are exempt. `le ai hooks <hook>` answers the hook protocol, 0 to allow and 2 to
block, because Claude Code reads 2 from a hook as "block". A forwarding
command (`le test fixture`, `le test peer`, every `mock` area, every
pass-through area) answers its program's own code.

<!-- source: internal/le/le/root/exitcode.go -- exitCodes -->
<!-- source: internal/le/le/action/parameter.go -- parseLine, checkValue -->

### The words the launcher reads first

The `./le` script reads some words before le starts, so they come first on
the line: `--name <name>` and `--name=<name>` build the working tree as
`bin/le-<name>/le` and run it, the value `session` naming this session's
build; `rollback` sets the newest build aside. They are declared once in
`leroot` (`rollback` by its own area), the root page lists them in its
`Launcher` block, `./le help ai launcher` lists them, and completion offers
them at the first word and `session` after `--name`. A test reads the words
from the script itself and fails when the script and the declaration differ.

<!-- source: internal/le/le/root/launcher.go -- launcherWords, launcherSection, afterLauncher -->
<!-- source: internal/le/le/root/launcher_test.go -- scriptWords -->

### Verb vocabulary

le's action words form one closed vocabulary, declared once in
`internal/le/le/action/vocabulary.go`. An action word is either a verb of the
vocabulary, performing that verb's one meaning, or a name (a suite, scenario,
platform, shell, artifact or selection, such as `test functional bgp`) that
declares the verb it performs in `Does`. `all` is the one name every area may
use, meaning every member in table order, and it declares nothing. Six rules
hold the vocabulary closed, one finding name each:

| Finding | The rule |
|---------|----------|
| `undeclared-name` | a word outside the vocabulary declares the verb it performs in `Does` |
| `not-a-verb` | `Does` names a vocabulary verb |
| `verb-declares` | a vocabulary verb never declares a different verb |
| `embeds-verb` | no hyphen part of a name is a vocabulary verb, `write`, `generate` or `test`, so `condensed-update` and `ipsec-mobike-test` are refused |
| `unused-verb` | every vocabulary verb is performed by some action |
| `frozen-outside` | only `ai hooks` freezes a word |

An area whose one action has no word of its own is verbless: the area's name
is the whole command, as in `./le rollback`, and a word typed after it is a
value to that action, refused when it takes none. A verbless action has no
action word to be a verb, so it is judged as a name: it declares in `Does` the
verb it performs (`rollback` declares `rollback`), or `undeclared-name` fails.
`le help <area>` shows it as the bare area line.

An area with verbs may declare one action `Default` instead: a line that does
not open with one of the area's verbs, the bare line included, is that
action's, so `./le weekly source <file>` runs
`./le weekly publish source <file>`. The table supplies the verb, so
dispatch, help, the missing-value prompt and the citation judge read the line
the same way. The area's listing (`le help <area>`, `le <area> help`) says so
on its heading line, `Actions: a line that names no action runs publish`, and
its JSON row carries `default`.
<!-- source: internal/le/le/action/leaction.go -- AtVerb, Answer -->
<!-- source: internal/le/le/action/page.go -- Section -->

The `le ai hooks <name>` words that `.claude/settings.json` calls are frozen:
the rules do not judge them, and a test holds the frozen set equal to the
settings file's calls. Each verb has a kind: `report` reads and prints, exit 0
whenever it answered; `gate` reads and exits 1 on a defect; `regenerate`
rewrites a committed artifact from its source; `record` appends to a ledger;
`render` produces a published artifact this repository does not commit; `run`
has side effects outside the tree's committed files. `update` regenerates a
committed artifact; `write` and `generate` are not verbs.

`./le help ai verbs` renders the vocabulary from that table: each verb in
its declared order with its kind and meaning, then every name that declares it
(`declared by: test functional bgp, ...`, or `names` in `| json`).

The tests in `internal/le/vocabulary_test.go` judge every registered action,
and every finding fails its rule's test: no finding is owed or skipped.

<!-- source: internal/le/le/action/vocabulary.go -- vocabulary, ForbiddenNamePart -->
<!-- source: internal/le/vocabulary_test.go -- vocabularyFindings, judgeAction -->
<!-- source: internal/le/le/root/helpai.go -- fillVerbs -->

### Install completion

One script completes both `./le` and `le` (when the checkout is on your
`PATH`). Load it in the current shell, from the checkout root:

```
eval "$(./le completion bash)"     # bash
source <(./le completion zsh)      # zsh
./le completion fish | source      # fish
```

To keep it, write it where your shell looks: `./le completion bash >
~/.local/share/bash-completion/completions/le`, `./le completion zsh >
"${fpath[1]}/_le"`, or `./le completion fish > ~/.config/fish/completions/le.fish`.
Each script's first lines say the same.

On Tab the script runs `<the typed word's directory>/bin/le completion words
<line>`, with stderr discarded. `bin/le` is the dispatcher's installed copy, and
it recognises that form: it execs the newest build in `bin/builds/` with no
input-key check, no build and no rollback, so a keystroke costs one directory
listing, and with no build it completes nothing.
The `completion` area is a shell callback, so le runs no cache-link repair and
no before-dispatch hook for it. It offers areas, then actions, then the
keywords still open: a keyword already given is not offered again unless it
repeats, and an enum's values come only after their keyword. A pass-through area completes nothing after its name,
because its program owns those words. A typed word le does not know is refused:
`./le completion words nosuch ''` names it on stderr and exits 2, so the shell
offers nothing while a person running it by hand learns which word was wrong.
After a `git pull` the next `./le` call builds the new HEAD in the background,
and completion knows the new commands once that build lands.

<!-- source: internal/le/completion/completion.go -- table, answerWords -->
<!-- source: internal/le/le/root/complete.go -- Complete, afterVerb -->
<!-- source: internal/plugins/completion/script/script.go -- Generate, WriteRecord -->
<!-- source: internal/le/register.go -- run -->

## Launcher builds do not overwrite running binaries

`./le` is a dispatcher aligned with the repository's extensible zone model:
**`shared`** core plus named zones (currently **`le`** and **`ze`**, open to
additional zones such as `zem`, `lab`, or `site`) so commits in one zone never
trigger rebuilds of everyday developer tools:

- **Default `le` zone (`bin/builds/`, `zone_scoped`, shared + `le`):** the
  default build for everyday commands (`ai`, `commit`, `go`, `job`, `rfc`,
  `scratch`, `session`, `spec`, `test unit`, `test functional`, and the rest).
  With `zone_scoped` set and no `zone_<name>` tag, every optional zone file
  (`!zone_scoped || zone_<name>`) is omitted automatically: today that omits
  the 51 `ze`-zone bridge packages in `internal/le/register_ze.go` and
  `cmd/ze/infra_bgp.go` (zero `plugin/all`, `internal/test/fixture`,
  `bgp/reactor`, `l2tp`, `vpp`, or `firewall`). Its input key hashes only the
  `le_inputs` paths (`TestZoneScopedLeLinksNoOtherZoneAndInputsCoverEveryDep`).
- **Named zone builds (`bin/builds-<zone>/`, `zone_scoped,zone_<zone>`):**
  selected lazily by `le_command_zone` for commands that need another zone.
  Today the only additional zone is `ze` (`bin/builds-ze/`), covering the 51
  bridge commands that inspect or run compiled `ze` code (`arch enumeration`,
  `chaos fuzz|run`, `cli catalog|dispatch|grammar|list`, `config claims|ports`,
  `doc check|coverage|wiring|yang-contract`, `feature`, `push`, `rfc record`,
  `setup docker`, `site`, `verify`, the in-process `mock/*` and `test/*`
  harnesses, `test deployment`, `test qemu`, and `test smoke`), and each command
  that runs one `.ci` suite (`test managed`, `test ui` and the rest), because
  its tests start `le test fixture` with the build that runs them. Each zone's
  input key hashes `zone_inputs_<zone>` (falling back to `all_zone_inputs`:
  `internal cmd pkg api vendor go.mod go.sum feature-gates.txt feature-tags`).
  Adding a new zone adds `register_<zone>.go` gated on
  `!zone_scoped || zone_<zone>`, its `zone_inputs_<zone>`, and a case in
  `le_command_zone`; unscoped builds (without `zone_scoped`) continue to link
  all zones together.

One directory per build is named `<UTC commit time>-<short sha>`, so a
byte-order listing sorts the newest last. `bin/le` is a copy of the same script,
which `./le` installs by rename whenever the two differ, and it chooses exactly
as `./le` does. Go code reads the same names through `gotoolchain.ParseBuildName`,
`gotoolchain.ZoneBuildsDir`, `gotoolchain.IsBuildsDirName`, and
`gotoolchain.RunnableBuild`, and the store trim (`trimBuilds`) discovers and
trims `bin/builds/` and every `bin/builds-<zone>/` directory automatically.

Builds follow HEAD, never the working tree. Each build records the git object
ids of its zone's active input paths at the commit it was built from. When
HEAD's key differs from the newest build's, and that build landed 15 minutes ago
or more (`build_young`), the call starts one detached build and still
runs the newest; later calls across every build zone (`bin/builds/` and
`bin/builds-<zone>/`) share the single checkout lock (`bin/builds/.building`),
so a `le`-zone build and a `ze`-zone build never compile in parallel on the
same checkout. The builder exports HEAD with `git archive` into the lock directory
(symlinking `vendor/` to the checkout's clean `HEAD` directory when its tree
matches), builds the patched GOROOT first so `yang/glue/gen ensure` runs under
it and reuses the build cache, compiles with `GOMAXPROCS` capped to `ncpu/4` and
`-p` capped to `procs/2` into `bin/builds/.staging-<pid>/le`, smoke-tests it (`le
help`, `le spec wip`, `le spec current`, with `ZE_REPO_ROOT` naming the
checkout), and renames the directory into place. A commit that changes no input
reuses the newest build, so it starts nothing. Commits that land inside the 15
minutes are built together by the first call after them, so a commit to le can
take that long to reach `./le`; `./le --name session <command>` runs it at once. With no build at all, the first
call builds HEAD in the foreground and the others wait for it. When
`bin/builds` or its lock cannot be created at all (a read-only `bin/`, a full
disk), that call refuses at once with the path, the cause and the fix, because
no wait would end it.

The lock is held by a heartbeat. While its build runs, the builder sets the
lock directory's modification time every five seconds, and a lock nobody
refreshed for two minutes at most (one to two, by how the system's `find`
rounds a minute) is dead for every caller, whatever it holds. Nothing else is
judged, because nothing else is visible to every caller: a QEMU guest sharing
the checkout over 9p cannot see the host's pids, and neither can a tool that
runs each command in its own PID namespace, where the detached build is
killed, with no cleanup, when the command ends. Both read the same modification
time, so a guest holds the host's live build and takes over a dead one as the
host does. The judge compares that time with its own clock, so a machine whose
clock runs more than a minute ahead of the file server's would take over a live
build.

A dead lock is taken over in place, never removed and made again. The caller
that makes the next `claim-<n>` directory inside it owns it, so `mkdir` decides
between two callers that judge the same lock dead, and the lock's `owner` file
names the claim that holds it. The new owner's build removes the dead builder's
export first, and the take-over removes `bin/builds/.staging-<pid>` for the pid
the dead lock named when that directory is empty, which is how a build killed
before its link leaves it; any other staging directory is left to the store
trim. A builder that stopped refreshing for two minutes and still runs (a
suspended machine) finds another owner in the lock: it then leaves the lock,
the export in it and the failure log alone. The heartbeat ends with its
builder, within five seconds when the builder alone is killed.
<!-- source: le -- lock_held, lock_heartbeat, take_lock, lock_claimed, lock_mine -->

The smoke test runs `help`, `spec wip`, `spec current` and one hook action,
`ai hooks pretool-bash` with no payload, against the checkout: every agent
tool call runs through the hook dispatcher, so a build that refuses a hook
verb would block every session until an owner rolled it back by hand.
<!-- source: le -- smoke_test -->

A build that fails to compile or fails its smoke test is never published. Its
log becomes `bin/builds/.failed-<commit>.log`, the next caller reads one line
naming the commit and the log, and that commit is not built again. A build
that does not start (not executable, the wrong platform, or failing the smoke
test a hand-placed build gets before its first run) is moved aside to
`bin/builds/.failed-<name>` and the call runs the next newest, saying so in one
line. `./le rollback` moves the newest build aside the same way on demand, and
the inputs of a build moved aside are not rebuilt, except when it was the only
build: the next call then finds no build and builds HEAD in the foreground,
because some le must run. Nothing in this path
deletes: a process running a build keeps its file.
`rollback` is registered in le's command tree, so `./le help` lists it and
completion offers it, but the move is the launcher's: a build run by its path,
or as a `--name` build, refuses `rollback` with exit 2 and names `./le rollback`.
<!-- source: internal/le/rollback/rollback.go -- Answer, refusal -->

The launcher reads the words after `rollback` before it chooses or makes any
build:

| Words after `rollback` | What the launcher does |
|------------------------|------------------------|
| none, or only a pipe chain of `\| json`, `\| yaml`, `\| table` | moves the newest build aside; the format changes nothing, because the answer is one line on stderr |
| one help word (`help`, `-h`, `--help`), with an optional pipe chain | runs the build, which prints the help page and answers 0 |
| any other word | refuses with exit 2, naming `./le rollback`, and moves nothing |

A child of a `./le --name` call inherits `ZE_LE_BUILD_NAME`, and with it set
`./le rollback` would run that named build, which cannot roll back. The
launcher refuses that call with exit 2 and names the variable and the command
that runs without it, `env -u ZE_LE_BUILD_NAME ./le rollback`.
<!-- source: le -- rollback_words -->

A machine that shares the checkout with another platform, a QEMU guest
mounting it, finds the newest build's header is not its own, and its builds are
named `<time>-<sha>-<GOOS>-<GOARCH>` in Go's words. `--update` is gone, and
says so with exit 2.

`--name <name>` rebuilds `bin/le-<name>/le` from the working tree on every
invocation and exports `ZE_LE_BUILD_NAME` so nested calls select the same
private build; `--name session` names it `s-<first 8 of
CLAUDE_CODE_SESSION_ID>`, and refuses with exit 2 when the variable is unset.
It is how an uncommitted edit is tried through le itself: a website page under
review is rendered with `./le --name session site build producer <name>`
(`docs/contributing/gh-pages.md`). Every publish, a build of HEAD and a named rebuild alike, writes a complete
sibling and renames it onto the target, so a process already running keeps its
old inode and no caller opens a partially written file. The final filename stays
`le`, preserving personality dispatch. Preparation failures, including a missing
or empty feature manifest, stop before the compiler runs.

A missing `go` stops it too. The script refuses before git and before `go
build`, and once a build exists `gotoolchain.New` refuses before any le action
starts a Go command. Both name the PATH searched, the version go.mod pins, and
how to put Go on PATH. The usual cause is a non-interactive shell, such as `ssh
host command`, that never read the profile adding Go to PATH.

<!-- source: le -- build_le, build_head, export_commit, choose_build, start_candidate, set_aside, take_lock -->
<!-- source: internal/le/go/toolchain/builds.go -- BuildsDir, ParseBuildName, RunnableBuild -->
<!-- source: internal/le/go/toolchain/gotoolchain.go -- New, goMissing -->

Every Go command le starts compiles against Ze's patched standard library
(`docs/contributing/patching-the-standard-library.md`). le's root handler calls
`gen.Activate` (`internal/le/go/stdpatch/gen`) during startup, before the
selected action executes. Actions declaring read-only preparation first parse
and admit their request; only success permits cache-link repair, patched-GOROOT
activation and before-dispatch hooks, in that order. Owner-ruling RFC approvals,
commit attestations, push authorization and owner-authorised review records
therefore refuse a nonterminal invocation before any of those startup writers.
Ordinary judge approvals and reviews without owner words remain noninteractive,
and ordinary handlers still receive initialization before execution. Action
help prints its declared page and exits zero without preparing or executing
an action, whether called through the root or directly through the area's Go
API. Shell completion continues to skip startup entirely.
Activation builds the patched GOROOT from the toolchain go.mod pins on first
use, and sets `GOROOT` to it, `GOTOOLCHAIN=local` and the tree's `bin` first on
`PATH` in le's own environment, so every child inherits them.
`./le go stdpatch goroot` prints that tree; a plain `go` command
outside le uses it with
`export GOROOT="$(./le go stdpatch goroot)" GOTOOLCHAIN=local PATH="$GOROOT/bin:$PATH"`.
A refusal of the generator (a stale review stamp, a patch that no longer
applies) leaves the dispatch working and is the error of every action that
compiles through `gotoolchain.New`. `./le go patch-stamps check` compares every
patch's review stamp, standard-library and vendor, with the version it names,
and `./le verify` runs it in both modes.
<!-- source: internal/le/register.go -- activatePatchedGOROOT -->
<!-- source: internal/le/go/patchstamps/patchstamps.go -- runPatchStampsCheck -->
<!-- source: internal/le/go/stdpatch/gen/stdpatch.go -- Activate -->
<!-- source: internal/le/le/root/leroot.go -- runWithStartup -->
<!-- source: internal/le/le/action/leaction.go -- Action, PreparedAnswer, List.Preparer -->

A named build does not stay forever. The hourly store trim (see "When the disk
is full") removes `bin/le-<name>/` once nothing in it was written for a day
and no running process carries the path in its argv; the next
`--name <name>` call rebuilds it, at the cost of one warm build. A process
already running from it keeps its inode. `bin/le`, `bin/ze` and every other
`bin/ze*` never reach the removal, and neither does a name the script's own
name check would refuse. A `bin/le-<OS>-<architecture>/` left by the launcher
before `bin/builds` (`bin/le-Linux-aarch64/`) is judged the same way as a named
build and goes once idle: the launcher writes no such directory any more.
Named builds with identical content share their disk space until one is rebuilt
(the `le-sharing` row, same section).

<!-- source: internal/le/go/toolchain/gotoolchain.go -- NamedLauncherDir, NamedLauncherName -->
<!-- source: internal/le/scratch/livetrim.go -- trimLaunchers, pathNamedInArgv -->
<!-- source: internal/le/scratch/launchershare.go -- shareLaunchers -->
<!-- source: internal/le/session/idle.go -- TreeIdle -->

## A bare `go test` is not `./le test unit`

Ze compiles features out behind build tags (`//go:build ze_isis`, `ze_ospf`,
`ze_ldp`, `ze_rsvpte`, `ze_web`, `ze_ssh`, and the rest). `internal/le/go/toolchain`
derives the feature set from `feature-gates.txt` and passes it to every native
unit and verification action. Omit those tags and the plugins never register, so
their validators, listeners and schema vanish, and unrelated tests fail.

The failure is a phantom red with a plausible but false cause. Its symptom is a
test asserting on something another feature registers (a listener, a validator, a
plugin name, a wire method, a schema entry) failing with a message that a thing is
*missing* or *not produced*. Check the tags before believing it.

No agent runs tests in a `git archive HEAD` scratch tree, a worktree or any
other copy: code is tested in the main checkout (`ai/rules/precommit-verify.md`).
A bare run in such a copy carries the same trap besides, and confirms a red
that does not exist.

To scope a run to one package and keep the tags, run
`./le test unit pkg path <dir>/`, which takes the tags from the toolchain
("Testing one package while you develop it"). A run the short action does not
express (a `-v`, a `-count`, a benchmark, a tag no group declares) stays on
`./le job run`, and there you read the tag list out of `feature-gates.txt` and
pass it with `-tags`, prefixed by `ze_core`:

```
tags="ze_core $(awk '$1 ~ /^ze_/ {print $1}' feature-gates.txt | sort -u | tr '\n' ' ')"
```

Go builds use generated schema files from the checkout. For a direct Go command,
prepare them from the checkout root with
`CGO_ENABLED=0 go run ./internal/le/yang/glue/gen ensure`. The command reuses the
generated Go when its hashes match and regenerates it when the inputs change.
For a cross-build, run the generator on the host before setting the target
`GOOS` and `GOARCH` for `go build`.

## What `./le test unit all` covers

`all` runs `./...` under the feature tag set and the race detector, then each
group whose own build tags compile its test files out of that run. Today that
second part is the `installer` group, because `internal/install`'s tests carry
`ze_installer` and no feature-tag run selects them.

The six named verbs (`bgp`, `core`, `plugins`, `config`, `cli`, `installer`) are
targeted SUBSETS, for iterating inside the one you changed. A green group says
nothing about the rest of the tree. Neither did `all` until 2026-09-03, when it
swept those six verbs and nothing else: a session that ran it read green over
every other component and over all of `internal/le`, `internal/appliance`,
`internal/test`, `pkg` and `cmd`.

`./le test unit` typed alone lists the verbs and starts no run. Each group report parses package results through shared `runlog.PackageResults` (`PkgReport`) and fails exit `0` with zero passed packages as `no test ran` (`testing.md`, "A gate reports the population it judged").

## A functional suite is not the runner binary

`./le test functional <suite>` builds an isolated bare-named binary pair into the
session scratch directory (`internal/le/test/functional/binaries.go`). The daemon
carries the test-only tag set, and the suite runs with `LE_TEST_NO_BUILD=1`,
and `ZE_BIN` pointing at that set, as `<set>/le test <suite>`
(`BinarySet.Environment`).

Running `le test` directly uses the current runner and rebuilds only the daemon.
That daemon includes the test-only plugins through `Runner.Build` and
`TestBuildTags`. The runner is the launcher's build of HEAD, so it lacks any
uncommitted fixture code, even when the daemon is current. For a scoped plugin
case, use `./le --name session test bgp plugin --pattern <test-name>` to rebuild
the runner from the working tree too. The pattern keeps each test whose id or
name contains it as typed, never a regex, a glob or the file path
(`docs/functional-tests.md`, "Choosing functional tests"). Add `--list` to the
same line to see which tests it keeps without running them: `--list` lists
what the selectors on its line select, and every test only when there is none.
<!-- source: internal/test/runner/runner.go -- TestBuildTags, Runner.Build, NewRunner, setupBinShims -->
<!-- source: internal/test/runner/selection.go -- patternMatches, Tests.Listed -->

The direct route tells you when this happens. When a non-test Go file under
`internal/test/`, in a package le links, differs between the build's commit and
the working tree, the runner prints a `stale le:` notice before the first test.
A failing summary repeats it. The notice names the commit, up to ten such files
and their count, and the two fixes: `./le test functional <suite>`, or
`./le --name session` followed by the words you ran. It changes no verdict and no
exit code. `./le test functional` and a `--name` build never print it, because
their le is built from the working tree. How the check works:
`docs/architecture/testing/runner-architecture.md`, "Which binaries a fixture
reaches".
<!-- source: internal/test/runner/stale.go -- findStaleBuild, staleNotice -->

| Want | Use |
|------|-----|
| A whole suite | `./le test functional plugin` (`./le test functional list` names every suite, and `./le test functional preview` says which ones a gating run would start) |
| One test, iterating | The owning compiled fixture's Go test, then rerun the whole `./le test functional <suite>` |
| A kernel-dependent suite in the VM | `./le test qemu netns suites <comma-separated-suites>` |

## A functional run checks the host before it starts

A functional fixture binds loopback addresses that `./le setup` adds and a
reboot removes. A host without them used to fail at the first fixture that binds
one, which in a verification is two hours in. So every command that can start a
functional suite checks the host first, before it builds or runs anything:

| Command | When it checks |
|---------|----------------|
| `./le test functional gating`, `./le test functional <suite>`, `./le test functional exabgp` | Always |
| `./le verify worktree`, `./le verify current` (Thomas's release check) | When the population holds a functional stage |
| `./le verify worktree all of <m>` (Thomas's release check) | When a piece the sweep will run holds a functional stage, for every such piece before the first starts |
| `./le feature run feature <id>`, `./le feature run due <days>`, `./le site build refresh` | When a feature's real-path tests hold a `.ci` that runs on this host, before its first test runs. A Go test, an editor test and a `.ci` whose home is the QEMU guest bind none of the addresses. Each due or stale feature is judged on its own, so every one is refused and none runs |
| `./le rfc record` | When the tagged unit's carrier is a functional `.ci`, before the break is built. An escape (`route no-break`) runs nothing and is not checked, and neither is `./le rfc discriminate`, which only reads records |

A missing address refuses the run with a non-zero exit. The refusal names each
missing address and the fix: `./le setup install`, or the `sudo` line for each
address.
It never warns and continues. The address set and the readiness test are the ones
`./le setup check` reports as `loopback-addresses` (`docs/guide/developer-setup.md`),
so `./le setup check` says the same thing before you start.

<!-- source: internal/le/setup/system.go -- FunctionalHostPreflight -->
<!-- source: internal/le/verify/preflight.go -- HostPreflight -->
<!-- source: internal/le/test/functional/actions.go -- hostReady -->
<!-- source: internal/le/feature/recordrun.go -- repoRunner.preflight -->
<!-- source: internal/le/rfc/discriminate_action.go -- observeFor -->

## The lint gate

The native per-edit hook (`internal/le/hookruntime/postwrite.go`) judges changed
lines only. Package-wide analysis is what finds the rest:

- functions and variables left unused by a refactor in another file
- import cycles introduced by a cross-package change
- type mismatches from an interface change
- constants and vars that became unreferenced

`./le go lint run` lints the full tree through each selected build. An explicit
`scope "<packages>"` limits the same matrix to those package patterns, and
`changed` limits it to the packages the changed-set selector answers (below).
That answer never holds a package whose directory git ignores, such as a copy
of the sources under `backups/`, so such a copy never reaches the input check
that refuses a tree excluded from the lint fingerprint.
golangci-lint analyzes one GOOS, one GOARCH and one tag set per invocation, so a
file outside that build is unchecked. The flavor matrix that closes that hole
is `testing.md`, "The builds the linter reads"; its rows are `flavorMatrix` in
`internal/le/go/lint/matrix.go`.
<!-- source: internal/le/go/lint/verifylint.go -- Plan, planScope, plan -->
<!-- source: internal/le/go/lint/actions.go -- runRunner, changedScope -->
<!-- source: internal/le/repo/changed/ignored.go -- dropIgnoredPackages -->

Before querying the matrix, the runner checks or prepares the local compiled
YANG cache. The planner snapshots the commit, the content of changed paths
outside the excluded trees, and the generated YANG Go files and manifest.
After each flavor query, after full-tree coverage
enumeration, and after job admission it asks which of those paths changed
since, and judges only the ones its own run reads. That population is every
compiler input inside the checkout a flavor query listed so far (the linted
packages and their whole dependency closure, embedded files included), every
file under a tree an embed pattern can select, every Go build source file
(`.go`, `.s`, `.c`, `.h`, `.syso` and the other extensions go/build reads) or
`go.mod` in a listed package's directory or under the tree of a
`./<dir>/...` pattern (a dependency's `_test.go` excepted, because only the
linted packages' tests compile), and the module, lint and toolchain inputs no query names
(`go.mod`, `go.sum`, `go.work`, `vendor/modules.txt`, `.golangci.yml`,
`.golangci/`, `feature-gates.txt`, the standard-library patches). A `./...`
pattern, or a wildcard this planner cannot bound to one tree, reaches every
path the label reads, so a full run still refuses for any non-excluded edit.
The question is about content, not the commit: another session's commit moves
HEAD, and a path it absorbed unchanged has not changed. A page, an editor's
temporary copy or an unreadable file beside a package source is outside the
population. A changed path in the population, a failed Git query, or an
unreadable path the population reaches refuses the plan before any lint child
starts, and the refusal names the path; rerun once edits to the linted packages
and their dependencies stop. An edit or a commit outside the population never
refuses a scoped run. The planner does not retry or remove packages to obtain a
plan. These are observation checks, not an atomic filesystem snapshot.
<!-- source: internal/le/go/lint/verifylint.go -- plan, checkPlanningInputs -->
<!-- source: internal/le/go/lint/planinputs.go -- toolInputs, sourceExtensions, newLintPopulation, addPackage, reaches -->
<!-- source: internal/le/job/inputsnapshot.go -- SnapshotInputs, ChangedInputs -->
<!-- source: internal/le/job/treehash.go -- lintIgnores -->
<!-- source: internal/le/job/lint_yang.go -- PrepareLintYANGInputs, inputPathsForLabel -->

The native action prepares that same selected plan **before** job admission
can attach to another lint's verdict. Its single Go-list query per build uses
`-deps -test` with selected JSON fields: package metadata separates authored
direct lint scope from ordinary and test dependency compiler sources. File names are resolved against
the package directory only when they are relative. The generated `main` test
binary is matched to its actual selected tested package by import path and
directory; it is not an authored direct input, and no cache-prefix exemption
applies to real dependency sources. That compiler population is checked against
the admission fingerprint's own excluded-tree declaration. Git-ignored Go is
accepted only when it is in the verified YANG cache. Its exact bytes participate
in the attachment fingerprint and planning checks. Selected source
symlinks are resolved too: an
excluded canonical target, a target outside the measured checkout, or a
resolution failure refuses by path and cause. Invalid Go files remain in the
compiler population, so a broken source symlink cannot silently disappear.
An unrelated backup behind a nested module boundary is not selected or compiled.
No backup is removed, and direct lint scope does not expand to dependencies or
all preserved scratch trees. After admission the planner checks its fingerprint
again before using a shared verdict or executing its prepared plan. Admission's
queue and shared-output follow use the same interrupt context as planning and
execution, so Ctrl-C does not leave a signal-intercepting waiter behind.
These checks still are not an atomic snapshot of concurrent edits.
<!-- source: internal/le/go/lint/actions.go -- runHere, planRunner -->
<!-- source: internal/le/job/treehash.go -- CheckLintInputs -->

## The changed-set selector

`./le repo changed scope` is the one selector, and `./le verify changed` and
`./le verify current fast`, Thomas's release check, reuse its answer. It reports the changed packages plus two levels of their
importers (`defaultDepth`, `internal/le/repo/changed/selector.go`), and the feature
tags the change can reach.

```
./le repo changed scope print both
./le repo changed scope print packages paths-from FILE
```

A non-Go path seeds the Go packages whose tests read it, so a `.ci` file or a
rule point selects the native tooling packages rather than nothing.

Every route that fails to narrow WIDENS to `./...` and names its reason on stderr
(`widen`, `internal/le/repo/changed/scope.go`). The committed half of the change
set starts at the anchor, the merge base of HEAD and its upstream, or of HEAD
and `refs/remotes/origin/HEAD` when the branch tracks none (`ResolveAnchor`,
`internal/le/repo/changed/anchor.go`). No verify run can move it, so a red or
interrupted run never widens the next scoped answer. A checkout with neither
ref is refused with exit 2 and the command that fixes it, never widened:
`git branch --set-upstream-to=origin/<branch>` on a branch, and
`git remote set-head origin --auto` with HEAD detached, as in a verify worktree
(`noUpstreamError`). The contract is
`../architecture/testing/verify-freshness-scope.md`.

One directory answers with the whole tree by design. Every file in
`cmd/ze-installer` carries `//go:build linux && ze_installer`, so `go list` under
the unit tag set reports no package there, and `seedPackages`
(`internal/le/repo/changed/selector.go`) has nothing narrower to name. The wide answer
is what makes the `ze_installer` lint flavor run at all.

A scoped run also judges fewer Staticcheck feature-matrix rows. `scopeMatrix`
(`internal/le/go/staticcheck/staticcheckfeaturematrix.go`) keeps the two
rows that omit no feature tag, plus one row per tag the change reached: 3 of 38
for a `ze_ssh`-local change, with 36 feature tags declared in `feature-gates.txt`.
Those two rows are `all_features` and `core_only`, and `validateScoped` refuses
any scope that subtracts one of them. `./le go staticcheck check`
typed on its own judges every row, because only a verify run publishes the
feature-tag answer that `ZE_VERIFY_SCOPE_TAGS` (`ScopeTagsKey`) names.

Whatever rows the scope leaves are then CUT across six stages,
`check part 1 of 6` through `check part 6 of 6` (`staticcheckParts`,
`internal/le/verify/engine/stages.go`). `Matrix.Part` deals the rows round robin,
so each row is judged by exactly one piece and the pieces together judge them
all. A CI red names the piece it came from, and that command reproduces it:

```
./le go staticcheck check part 3 of 6
```

A piece dealt no row says so and passes: its rows are judged by a sibling piece
of the same run. One run is bounded at 90 seconds for each row it judges, so the
bound follows the size of the piece. A run that starts from an empty
Staticcheck cache is bounded at no less than 85 minutes, because it analyses
the whole dependency closure once, whatever its row count.

Suite selection narrows only where the recorded suite map answers.
`selectSuites` (`internal/le/test/functional/suitemap.go`) runs every suite
while the map is being recorded, when the map cannot be read, and when the
change-set selector refused or widened; otherwise it keeps the suites the map
records as reaching a changed package. `go list -deps ./cmd/ze` links most of
the module, so the map is measured, not derived from imports. The contract is
`../architecture/testing/verify-freshness-scope.md`, "What a suite REACHED".
<!-- source: internal/le/test/functional/suitemap.go -- selectSuites -->

## Scratch files

`tmp/` is keyed per CHECKOUT, not per session (`internal/le/scratch/scratch.go`),
so every concurrent session in the tree shares it. A fixed name at the `tmp/` root
(`tmp/out.log`, `tmp/stdout`, `tmp/gotest.log`) collides with a sibling session
writing the same name, and nothing removes it when either session ends.

A file written directly at the `tmp/` root is refused on both surfaces that create
one: `bashScratch` in `internal/le/hookruntime/bash.go` and the Write/Edit path
check in `internal/le/hookruntime/writeedit.go` both call `isAdHocScratch`
(`internal/le/hookruntime/runtime.go`). A path carrying a directory component
passes, and so do the root names that are shared by design: `ze-verify*`,
`commit-*`, `delete-*`, `mutation*`, `test-timings*`.

```
dir=$(./le session scratch ensure)          # <session-dir>/scratch/, created for you
./le test unit all > "$dir/unit.log" 2>&1
```

A session directory outlives its session, so a log written today is there
tomorrow. Nothing removes it at session end or from a hook. `./le session clean`
removes only session directories whose owners are provably gone, and the hourly
store trim (see "When the disk is full") removes the same ones: both read one
judgement, which calls a directory dead only when no proof of life names its
owner AND nothing anywhere in its tree was written in the last day
(`session.IdleAge`, `session.TreeIdle`). The directory's own mtime is no measure: a session writes its state under
`state/` and its proofs under `scratch/`, which leaves the parent's mtime where
its first file put it, and a harness session that took its identity from the
environment shows the rules no process, pin or transcript, so its recent
writes are what keeps it. Inside a directory it
keeps, the trim removes a `testbin-pid-<pid>-<label>/` that is more than six hours
old and whose run is over: the pid is not running, or the process now running
under that pid started after the directory was made. A process that has exited
and is not yet reaped (a zombie) is not running, here and in every rule that
reads the process table (`internal/le/procscan`). A `testbin-<suffix>/`
(an explicit `ze.suffix`) leaves only with its session; a suffix starting with
`pid-` is refused, because it would name a throwaway set. Inside a QEMU guest
or a container, where host processes are not visible (`procscan.CheckoutProcessScope`),
the trim skips all liveness rows and removes none of these. On the host, trimming
runs whether Claude, Codex, Antigravity (Agy), or a plain shell is open. Artifacts
that are already session-keyed, and the shared-by-design ones (`tmp/ze-verify.*`,
and the durable Go build cache `internal/le/go/toolchain` assigns), stay where
they are.
<!-- source: internal/le/test/functional/binaries.go -- binaryRoot, throwawaySetPrefix -->
<!-- source: internal/le/procscan/isolation.go -- CheckoutProcessScope -->

## Session identity, and what each agent owns

Every `./le` command resolves one harness session id: `CLAUDE_CODE_SESSION_ID`
first, then Antigravity (`ANTIGRAVITY_SOURCE_METADATA`'s `rootConversationId` or
`ANTIGRAVITY_ROOT_CONVERSATION_ID` when present, else `ANTIGRAVITY_CONVERSATION_ID`),
then `CODEX_THREAD_ID`, then
the `--session-id` of an ancestor process, then the access token, and last a
minted id pinned to the nearest Claude, Codex, or Antigravity ancestor process
(`resolveSessionID`, `internal/le/le/path/session.go`; `antigravityIdentity`,
`internal/le/le/path/known_session.go`). An Antigravity subagent whose
`ANTIGRAVITY_CONVERSATION_ID` differs from `rootConversationId` therefore
shares its parent's harness session (session directory, review artifact, and
parent claim fallback) and reports its own `ANTIGRAVITY_CONVERSATION_ID` as its
subagent id when `ZE_AGENT_ID` is unset (`Agent`,
`internal/le/le/path/commitsession.go`). The id owns one session
directory, `tmp/session/<YYYY-MM-DD>-<HHMMSS>/`, and its `scratch/`.
<!-- source: internal/le/le/path/known_session.go -- antigravityIdentity, sessionIDFromContext -->
<!-- source: internal/le/le/path/commitsession.go -- ExplicitAgent, Agent -->

The directory is named by the local time at which it was first created, so
`2026-10-30-142305`. A second session created in the same second gets
`2026-10-30-142305-2`, then `-3`: the suffix is chosen by an exclusive
`mkdir`, never by checking first. The name carries no session id. The owner
is the file `<dir>/.session-id`, which holds the full session id and a
newline, and it is the only record of which session owns a directory. The
first resolution for an id creates the directory and writes that file, and
every later one finds it by reading `.session-id`, after midnight included, so
a session never moves. Resolution creates the directory but never `scratch/`,
which only `./le session scratch ensure` makes. A directory in the earlier
`<YYYY-MM-DD>-<session-id>` shape gets its `.session-id` the first time its
own session looks for it. `./le spec state current` prints where this
session's state file lives. `./le session clean` and the store trim read each
directory's owner from `.session-id`, and keep a dated directory whose file is
missing or unreadable, because its owner is unknown. The one copy of this rule
is `internal/core/sessiondir`, which the native session tools and the test
artifact router (`internal/test/sessionpath`) both call.

A subagent runs under its parent's session, and it types its identity on the
commands that need it. Its identity line is `export ZE_AGENT_ID=<agent_id>;
export CLAUDE_CODE_SESSION_ID=<parent>; `, built from the ids in the hook
payload (`identityLine`, `internal/le/hookruntime/session.go`). The start text
of the subagent prints the line (`hookSubagentContext`) when the start payload
carries the agent id. A start payload with no agent id gets no line, and a
note that the Bash hook asks for one only on a call whose own payload names
an agent, where its refusal prints the line.

A caller is a subagent exactly when its hook payload carries an `agent_id`
(`fromSubagent`). A fork is one: the harness sends a fork's calls with an
agent id, like any other subagent's. The hook does not read
`CLAUDE_CODE_FORK_SUBAGENT`, which is a setting of the harness that the main
thread's hook process holds too.

The pretool Bash hook checks the line and never adds it (`bashAgentIdentity`).
A hook that changes a command leaves auto mode with no verdict for the changed
text, so the harness voids that call and every call sent in the same message.
The check has three outcomes:

| The subagent's command | Outcome |
|------------------------|---------|
| The line is a reader line (below): it parses as bash, every node of its tree is one the table below admits, every simple command is in the reader set (`readerCommands`: `grep`, `sed`, `cat`, `head`, `gopls`, `read -r`, `git` followed directly by a read verb, and the rest of that table) with the arguments its judge admits, and no redirection writes a file (`/dev/null`, `2>&1` and an input `<` are fine) | Passes as typed. A reader reads neither variable and starts no `le` |
| It starts with the agent's exact identity line, and nothing after it changes the environment or names either variable outside an admitted reader | Passes as typed |
| Anything else: a construct outside the table, a command outside the reader set, a reader carrying an option or a word its judge does not admit, a line bash's grammar does not accept (`cat a |`, an unclosed quote; a parser that fails or panics counts as a line that does not parse), a carriage return or a NUL byte, a line that ends in a backslash, or an identity line naming another agent or session | Refused (hook exit 2). The message names the construct or command and prints the line to type |

The hook reads each command line once with the `mvdan.cc/sh` bash parser, and
a line is a reader line when every node of the tree is one of these:

| Node | Admitted when |
|------|---------------|
| Simple command | Its command word is text the shell does not expand, a member of `readerCommands`, and its judge admits its arguments; no assignment stands in front of it |
| Bare assignment `name=value` | The name is lower-case letters, digits and `_`, is none of the lower-case parameters zsh gives a meaning of its own (`zshLowerParameters`: `path`, `cdpath`, `fpath`, `module_path`, `manpath`, `psvar` and the rest of zshparam(1)'s specials and the module parameters, since the Bash tool runs zsh, where `path=/x` is `PATH=/x`), and the hook's environment holds no variable of that name, so `PATH`, `IFS` and every exported name stay outside. `read` names and a `for` name follow the same rule |
| `\|`, `\|&`, `&&`, `\|\|`, `;`, newline | Both sides are admitted |
| `!`, `time`, `{ }`, `( )`, `if`, `while`, `until`, `case` | Everything they hold is admitted |
| `for name in words` | The name passes the bare-assignment rule, and the body is admitted |
| `[[ ]]` | File and string tests, `=`, `==`, `!=`, `=~`, `<`, `>`, `!`, `&&`, `\|\|` and parentheses; the arithmetic comparisons, `-v`, `-R` and `-o` are outside |
| `$( )`, backticks, `<( )` | Every statement inside is admitted; a word that is one whole `<( )` is a path operand |
| Parameter expansion | `$name`, `${name}`, the special parameters, and a default, an alternative, a prefix or suffix removal, a case change, a replacement or a length; an index, a slice, an assigning or error default, an indirection and an `@` operator are outside |
| Redirection | Input from a file, a here-string or a here-document; output onto `/dev/null` or another descriptor, wherever it is written |

Everything else is outside, and the refusal names it: a function definition,
`export`, `declare`, `local`, `readonly`, `typeset`, `let` and arithmetic, a
C-style `for`, `select`, a coprocess, a background `&`, an assignment in front
of a command, `+=`, an extended glob (the Bash tool runs with extglob off), an
output process substitution, a `{name}>` redirection, which assigns the
descriptor to a variable, and an ANSI-C or locale quoted string, whose value
is not read. A here-document stays on a reader line only when its delimiter
is plain text (one literal, one `'...'` or one `"..."` of literals), a body
the shell expands holds no backslash-newline, and no body line ends with the
delimiter after other text (`${x}EOF`): bash and the parser then end the body
on the same line. Two shapes put the whole line outside, because the parser's
tree names fewer commands than bash runs (`treeMisreadsLine`): a comment
that ends in a backslash, where the parser joins the next line into the
comment's statement and bash runs it, and a `$` followed by a
backslash-newline, which bash joins into `$(`, `${` or `$name` and the parser
reads as text. The guards and the identity check judge such a line by its
text. A judge receives each argument as bash passes it, quotes
removed (`readWord`), and never a redirection's target. The agent's own exact
identity line in front of a reader line leaves it a reader line for every
guard.

After the agent's own identity line, what follows is judged command by
command from the tree, at every depth, and an admitted reader is skipped. A
declaration (`export`, `declare`, `typeset`, `readonly`, `local`), a function
definition, arithmetic and `let` are refused whatever they name, and so are
an index or a slice in an expansion (`${a[$n=7]}`), a `[[` operator outside
the reader set (`-eq`, `-v`), and `test` or `[` with `-v`, `-R` or an
expanded word that may stand for one: each evaluates an operand as
arithmetic, which can assign a variable whose name a value builds. Past the
wrappers (`command`, `builtin`, `nice -n`, `nohup`, `timeout -s -k` and its
one duration, spelled any way, `xargs` and its value options, `stdbuf -i -o
-e`, `time -f -o` as a program, `setsid`, `flock` with its lock file and `-w
-E -c`, `strace` and `ltrace` with their short and long value options), each
value option taking one value, a short cluster read letter by letter as
getopt does (`-0n 1`, `-fo out`), and a `nice` count holding a digit, the
command word is matched by its base name, so
`/usr/bin/env` is `env`: `unset`, `env`, `exec`, `sudo`, `eval`, `source`,
`.`, `read`, `mapfile`, `readarray`, `getopts`, `trap`, `enable`, `let` and
`printf -v` are refused, and so is `strace -E` or `-u` and `ltrace -u`. A
command word the shell expands (`c=env; $c -i`) is refused, and so is a
substitution that runs one of these, and an assignment in front of a command
to `BASH_ENV`, `ENV`, `SHELLOPTS`, `BASHOPTS`, `PROMPT_COMMAND`, a
`BASH_FUNC_` name or either identity variable. `set` passes only with `-e`, `-u`, `-x` and `-o`
`pipefail`, `errexit`, `nounset` or `xtrace`, in their `-` and `+` forms
(`set -euo pipefail`); `-a`, `-k` and operands are refused. Any command
naming `ZE_AGENT_ID` or `CLAUDE_CODE_SESSION_ID` outside an admitted reader
is refused, because bash sets a variable in more forms than a list holds:
`grep ZE_AGENT_ID f` and `echo $ZE_AGENT_ID` pass. A reader's mentions are
counted from its own words, here-strings and here-document bodies, never from
the text after its here-document operator on the same line. A remainder that does not
parse is judged by its text with the same wrappers and base names, every
`set` is refused there, and any mention of either variable refuses.
`FOO=bar ./le x` and `cd x && ./le x` pass.

The check catches an agent that forgets or mistypes its identity. It is not
a sandbox: it judges the command, not the files the command runs, so a
script the agent writes can set either variable and run `./le` (`bash
./s.sh`), and the hook does not see it.

The reader set is one declared table, and a command absent from it needs the
line, so an unknown command is refused with its fix and never passed unjudged.
A reader's judge is an allow-list of the options and argument shapes it names:
an abbreviated long option (`sort --co=...`), an option that runs a program,
writes a file or evaluates an array subscript (`printf -v`, `test -v`, sed's
`e` command, `find -exec`, `gopls rename -w`), and any word the shell expands
(`$_`, an unquoted glob, a leading `~`) given to a reader that has a judge
need the line. A reader with no judge (`cat`, `grep`, `head`) takes expanded
arguments, so `cat "$dir/x.log"` passes. A redirection into a file
(`cat a > f`) needs the line too, because a reader could write the git or
shell configuration that a later reader runs. `printf -v 'a[$(./le spec current)]' v`
runs `le` although its substitution is single-quoted, because bash evaluates
the subscript.
The main thread is never asked for the line: it is the identity `le` resolves
by default.

An agent id that cannot name a file blocks every Bash call (hook exit 2)
rather than let it run under the parent's id alone. A payload that names an
agent but carries an
absent or unsafe `session_id` blocks the same way, and the pretool Write/Edit
weakening check refuses its edits (`writeWeakening`,
`internal/le/hookruntime/writeedit.go`), because either one would otherwise
act as the main thread. The budget counts every agent id this identity accepts
(`lepath.ValidAgentID`). A payload with no `agent_id` is the main thread's:
it types no line and owns the main thread's files below. Every agent of a session shares the
session directory and its scratch, and owns what follows:

| Artifact | Keyed on | Main thread's file | An agent's file | Producer |
|----------|----------|--------------------|-----------------|----------|
| Commit namespace (8 hex): the commit script and the message | session and agent | `tmp/commit-session-id-<session>` | `tmp/commit-session-id-<session>+<agent>` | `lepath.CommitSession` |
| Spec claim | session and agent | `tmp/session/.session-<session>` | `tmp/session/.session-<session>+<agent>` | `lepath.SpecClaimMarker` |
| Document and standards read ledger | session and agent | `tmp/session/.doc-read-<session>` | `tmp/session/.doc-read-<session>+<agent>` | `readrecord.DocLedgerPath` |
| RFC approval | the session alone, because the `ze-test-judge` verdict serves the main thread, whichever agent records it | `tmp/commit-rfc-approved-<ns>.md`, `<ns>` the main thread's namespace | the main thread's file | `lepath.SessionCommitSession` |
| Test weakening approval | the session alone, for the same reason | `tmp/commit-weakening-approved-<ns>.md`, `<ns>` the main thread's namespace | the main thread's file | `lepath.SessionCommitSession` |

<!-- source: internal/le/doc/readrecord/ledger.go -- DocLedgerPath, AppendDocRead, ReadDocLedger -->

A session id and an agent id hold only letters, digits, `.`, `_` and `-`, so the
`+` splits a name one way only, and no session can pose as another's agent.
The session cleaner removes a dead session's agent markers with its own
(`lepath.MarkerOwnedBy`).

Every spec claim marker is listed, with its holder and a verdict on it, by
`session.ListClaims` (`internal/le/session/claims.go`), which reads the marker
name back with `lepath.ParseSpecClaimMarker`. The verdict is the cleaner's own
judgement (`judge`), and takes one of three values:

| Verdict | When |
|---------|------|
| live | A proof of life names the session: this process's own id, a live pid pin, a running process's arguments, a Claude transcript written since the oldest Claude CLI started, or an Antigravity transcript written since the oldest Antigravity process started |
| dead | No proof names the session, host processes are visible (not in an isolated QEMU guest or container), when a Claude CLI runs its projects directory was read, none of the session's claim markers is unreadable, and nothing of it was written for `session.IdleAge` (a day): nothing in its directory tree, when it owns one, and none of its own flat markers, whether or not it owns a directory. An agent's claim whose parent session is dead is dead too |
| cannot tell | The cleaner refuses to judge (running inside a QEMU guest or container, host mount state cannot be read, a Claude CLI runs and its start time or projects directory is unavailable, or an Antigravity process runs and its start time or brain directory is unavailable), the session wrote within `session.IdleAge`, its directory cannot be walked, one of its claim markers cannot be read (another account on the host most likely wrote it, and that account's transcripts were not read), or the claim is an agent's under a live parent: an agent's marker carries no signal of whether the agent still runs |

The recent-write rule is there because the proof cannot see every session: a
harness session that took its identity from the environment, a session under
another `CLAUDE_CONFIG_DIR`, and a session on another machine sharing the
checkout show it no process, pin or transcript while they run. Dead is still
not certain: such a session that has written nothing here for a day while it
runs is called dead, and so is a session that runs under another harness and
has been quiet for a day.

Inside a QEMU guest or a container (or when Linux mount state cannot be read),
the cleaner refuses: it removes no directory, no marker and no stale pid pin,
and says why with the command to run instead (`./le session clean` on the host).
On the host, cleanup works whether Claude, Codex, Antigravity, or a plain shell
is running; `~/.claude/projects` is required only while a Claude CLI process is
actually running.

A claim marker whose session owns no directory is judged by the same proof,
and the cleaner removes it, with that session's other flat markers, once its
holder is dead. The cleaner removes a marker only when its session is dead:
every claim marker whose verdict is live or cannot tell stays, and the summary
line counts the claim markers it kept for want of a verdict. The same line
counts as running only the directories whose owner a proof of life names. The
directories it keeps for want of a verdict are counted apart, by cause (written
within the idle age, cannot be walked, a claim marker cannot be read, a flat
marker written within the idle age, a flat marker cannot be read), because
nothing shows that they run, and `Judge` lists each with its reason in
`Undecided`. The store trim names every directory it cannot walk in its
sessions row's error, the first three with the reason and a count of the
rest. A marker that a
session not proven dead owns is never removed, even when a dead session's id
is the tail of that session's (`bar` and `foo-bar`); a marker of a session the
cleaner knows nothing of (no directory, no claim marker, no proof) has no such
protection. `ListClaims` costs one process table scan (a `/proc` walk on
Linux, one `ps` elsewhere), one listing of `tmp/session`, one read per session
directory owner file and per claim marker, one stat per transcript, and a walk
of each unproven session's directory tree that stops at its first recent
write, which for an old dead directory reads every file in it; a caller that
already holds the process table reads `Judge`'s `Claims` instead and skips the
scan.

An agent that claimed no spec reads its parent's claim, and its `release`
removes only its own claim. Nothing an agent writes for a commit has to be
carried by its parent: the owner's approvals are keyed on the main thread's
namespace, and the commit carries them as trailers, so a main thread commits
its subagents' work with no file of theirs in it.

The shared scratch still means one file name is one file for every agent. A tool
that writes into it picks a per-run name (`cover-<pid>.out`, the discrimination
`run-*/` directory in `overlay.Write`). A file you write there yourself carries
a name of your own.
<!-- source: internal/le/le/path/commitsession.go -- CommitSession, SessionCommitSession -->
<!-- source: internal/le/le/path/session.go -- SpecClaimMarker, MarkerOwnedBy, ParseSpecClaimMarker -->
<!-- source: internal/core/sessiondir/sessiondir.go -- Resolve, Find, Owner -->
<!-- source: internal/le/session/reap.go -- candidateSID, judge, flatMarkers -->
<!-- source: internal/le/session/claims.go -- ListClaims, holderLiveness -->
<!-- source: internal/le/session/idle.go -- IdleAge, TreeIdle -->
<!-- source: internal/le/hookruntime/session.go -- bashAgentIdentity, identityLine, commandOutsideReaders, changesEnvironment -->
<!-- source: internal/le/hookruntime/readers.go -- readerCommands, readerCommand, readReads -->
<!-- source: internal/le/hookruntime/readerline.go -- judgeReaderLine, readerWalk, afterIdentityLine -->
<!-- source: internal/le/hookruntime/afterline.go -- takesAnotherIdentity, identityWrapper, commandWordAt, toolChangesEnvironment, setChangesNothing -->
<!-- source: internal/le/hookruntime/shellparse.go -- parseCommandLine, commandParse -->
<!-- source: internal/le/hookruntime/lifecycle.go -- hookSubagentContext -->
<!-- source: internal/le/test/weakened/approve.go -- ApprovalPath, approveAnswer -->
<!-- source: internal/le/test/overlay/overlay.go -- Write -->

## When the storage stalls

The Linux development VM keeps the checkout on a network drive that can freeze
for several seconds at a time (owner, 2026-08-31). A stall is not a code defect
and it is not the full-disk case below. It arrives as a test that talks to a
local socket failing on a timeout, several at once, each at exactly its
deadline: a RADIUS CoA run showed eight together at `no response: read udp4
...: i/o timeout`, all at 2.00s. A stage that takes minutes longer than its
neighbours for no visible reason is the same cause.

The tell that separates a stall from a defect is REPRODUCIBILITY, and it costs
one re-run to read. A stall does not survive one: the same command, unchanged,
comes back green. The full-disk case does survive, and `df -h cache/go-cache`
answers it. A real defect survives every run.

Two things follow. A timeout red measured while another session held a lint run
or a job is evidence about the machine, not about the code, so re-run it once
before you write anything down. And a failure you tried to reproduce and could
not is the one kind `ai/rules/completion.md` lets you RECORD instead of fix, so
its journal row carries the reproduction attempt and says the storage stalled.

## Where a Go test keeps its temp dirs

Every Go command le starts runs with `GOTMPDIR=<cache home>/zt`, where the
cache home is `$XDG_CACHE_HOME` when it is set and `~/.cache` otherwise: a test
run, a build, a `go vet`, a `go list` and a lint alike, through a native action,
a verify stage or a direct `go` child of `./le job run`. The go command writes
its `go-build*` work directory there, test binaries included, and Go 1.27's
`t.TempDir()` creates beneath it. A work directory holds 0.5-0.7G while a
package builds, and a `go vet` leaves a `vet.out` for every package in it.

It is never the system `TMPDIR`, which other programs share. The go command
removes its work directory only when it ends normally, so a killed one leaves
it: on 2026-12-07 a Mac held 1,037 of them under `TMPDIR`, 51.7G, most left by
`go vet` runs le had started with no `GOTMPDIR` and that were killed mid-run.
`TMPDIR` itself is left alone, because the socket helpers that call
`os.MkdirTemp("")` chose it for path length.

The directory sits on the device that holds the per-user cache
(`~/.cache/ze`), beside it rather than inside it. On the Linux server that is a
295G drive of its own, while `/`, which holds the home, is 98G and cannot hold
the work directories (see "Design decisions"). The cost is known: that drive's
`fsync` under concurrent writers was measured ten times slower than the home
device's, the storage tests took 271s there against 75s, and whole packages hit
the 20m timeout (`plan/journal/full-disk-false-red.md`, 2026-10-16), which is
why the temp dirs had been moved to `~/.zt` on the home device in October. That
move is reversed.

The base must stay short. A socket under `t.TempDir()` adds up to 79 bytes to
it, and `sun_path` holds 107, so a base longer than 23 bytes is refused:
`~/.cache/zt` fits a home of 13 bytes or fewer, as both development machines
have, and `~/.cache/ze/zt` would not fit.

The base is spelled with every link of the cache home resolved, and the
length is measured on that spelling. A test that opens a zefs store under
`t.TempDir()` is refused when any directory on the store's path is a link
(`pkg/zefs`, `OpenDirectory`: "unsafe component ... not a directory"), so a
`~/.cache` that is a link, as on a Mac whose cache lives on another volume,
would fail every such test. A `zt` that is itself a link is refused, with the
`rm` that removes it. A cache home that resolves past 20 bytes is refused even
when its own spelling fits: `~/.cache -> ~/Unix/cache` resolves to a 27-byte
base. The fix is an `XDG_CACHE_HOME` with no link in it, of at most 20 bytes.

A home that does not resolve, a base that long,
or a directory a go command cannot write leaves le without a base; le then
writes one line to stderr naming the reason and its fix, and the command keeps
Go's default: the `GOTMPDIR` you exported, unchanged, else `TMPDIR`, where the
store trim removes only the `go-build` directories a killed command leaves. An exported `GOTMPDIR` that goes through a link
fails the zefs tests the same way. An agent
session confined to its workspace is such a case: it sees the directory and is
denied it, and the line then says to give the session write access to it. The
directory is created `0700` on first use. `df -h ~/.cache/zt` answers how much
room it has. Like `GOCACHE`, a `GOTMPDIR` you exported yourself is overridden
while le has its base.

The `le` and `launcher-lib` shell scripts, which build before any le exists,
set the same `GOTMPDIR` for their own go commands (`export_go_settings`), by
the same rule: `$XDG_CACHE_HOME/zt`, else `~/.cache/zt`, spelled with the cache
home's links resolved (`pwd -P`, after creating the cache home), only when the
cache home is absolute, that base at most 23 bytes, and a directory, not a link,
created `0700` when missing, in which a build can create one. Otherwise they
leave `GOTMPDIR` as you had it,
and say nothing: the le they build says why on its first Go command.
`TestLauncherGoSettingsMatchTheToolchain` (`internal/le/scratch`) runs the
shell function against the Go rule.
<!-- source: le -- export_go_settings -->

Every le-driven Go command (`go test`, `go vet`, `go list`, the functional
binary builds, golangci-lint and Staticcheck) runs with `-trimpath` in
`GOFLAGS`, and so does a direct `go build`, `go test`, `go vet`, `go run` or
`go list` child of `./le job run`, and the builds of the `le` and
`launcher-lib` shell scripts. Go hashes the package directory into every
compile action ID unless the flag is set, so without it each fresh verify
worktree compiled the module cold, and the export of HEAD that each new le is
built from (`bin/builds/.building/src`) and the checkout each filled the cache
with a tree of their own. `TestASecondCheckoutPathReusesTheFirstOnesTestResult`
(`internal/le/go/toolchain`) proves the reuse: one module tested from two
paths that share a cache answers `(cached)` the second time, and does not
without the flag. The entry is composed from the value Go would use anyway (your
exported `GOFLAGS`, else `go env GOFLAGS`, which reads a `go env -w` setting),
so your own flags are kept and `-trimpath` is never doubled. A direct `go`
child of `./le job run` asks the go its argv names, `-C` included, since
another go reads another `go.env`. If Go cannot say what that value is, le
writes one line to stderr and runs the command without the flag, except a
direct `go test` whose argv does not settle `-race`, which is refused because
its CGO setting cannot be chosen without the value; the shell scripts leave
`GOFLAGS` as it was. The `go env GOFLAGS` query runs under the caller's signal
root where it holds one (`EnvironmentContext`, and `job` for a direct go
child): after a
Ctrl-C or a SIGTERM has ended the verb it starts no go process and prints no
line, because the command it would have served does not start either. The tracked-build gate keeps the flag in its own argv, because it
does not use the toolchain environment. Two consequences: `runtime.Caller`
answers a module-path-prefixed name, so a test finds the repository from its
working directory (`os.Getwd`, the package directory) and never from its own
source file; and the first le run after the flag landed rebuilt every cache
once. For test children, `EnvironmentContext` also prepends the launching native
le's directory to `PATH` when its executable path is absolute and its basename
is `le`. Compiled fixtures that invoke bare `le` then reach that same binary,
before another installation or a checkout launcher. A test binary calling the
toolchain keeps its own fixture `PATH`.
<!-- source: internal/le/go/toolchain/gotoolchain.go -- Environment, EnvironmentContext, nativeTestEnvironment, TrimpathGoFlags, TrimpathGoFlagsFor, ReportTrimpathLoss, EffectiveGoFlags -->
<!-- source: internal/le/job/process.go -- commandEnvironment, withTrimpath -->

A reused test result is only as good as the environment it was recorded
under, and Go's test cache sees little of it. It hashes only the variables a
test read through `os.Getenv` or `os.LookupEnv`; a read through `os.Environ`
logs nothing (`computeTestInputsID`, `cmd/go/internal/test/test.go`), and <!-- doc-links: ignore (Go toolchain source, outside this repository) -->
`internal/core/env` builds its cache from `os.Environ`. Every Ze setting a test
reads through `env.Get` is therefore invisible to it: change one in your shell
and the next run may still answer `(cached)`. Run with `-count=1` after you
change one. `TestTheTestCacheSeesGetenvButNotEnviron` shows this.

le normalizes the checkout-specific cache and scope settings. Two
`./le verify worktree` runs Thomas starts over one commit from the same shell
share those settings, while a native test run also carries its launching binary
on `PATH`:

- `GOCACHE`, `GOLANGCI_LINT_CACHE` and the patched `GOROOT` are named where
  the worktree's links land, never through the worktree (`gen.Landing`, used
  by `Overrides` and `gen.CacheDir`). A checkout with no links keeps its own
  spelling.
- Startup puts the patched `GOROOT`'s `bin` on `PATH`. A native le then
  prepends its executable directory for test children. Different native build
  directories therefore give different test `PATH` values.
- A test child does not inherit `ze.repo.root`, `ze.le.build.name` or the
  gate's change scope (`ze.verify.scope.packages`, `ze.verify.scope.tags`),
  which name files under one run's worktree.
- `PWD` is the package directory, set by `go test` itself. It differs between
  worktrees, but `os.Getwd` and `os.Getenv` log their read of it, so a test
  that uses it misses the cache instead of reusing a stale answer.

`TestTwoWorktreesGiveATestChildOneEnvironment` (`internal/le/go/toolchain`)
proves the cache and scope normalization with the same inherited `PATH`: two
worktrees laid out as the gate lays them out give one test environment, and a
package that scans `os.Environ` is answered `(cached)` in the second with the
verdict a `-count=1` rerun gives. It does not compare different native le builds.
The job registry entry `ze.run.job` also differs between runs. It names the run
that holds the slot: a nested admission reads it to run inside its parent. A test
child keeps it on purpose. Its bytes differ, but the only answer a test can
draw from it is "inside a live parent", which holds in every gate run, so a
cached verdict cannot differ from a rerun's because of it. Stripping it would
make a test that admits through the real registry queue behind the gate's own
slot, and that can deadlock.
<!-- source: internal/le/job/job.go -- Admission.insideParent -->
<!-- source: internal/le/go/stdpatch/gen/stdpatch.go -- Landing, CacheDir -->
<!-- source: internal/le/go/toolchain/gotoolchain.go -- Overrides, EnvironmentContext -->

Under `sudo -E`, the test runs as root with your `HOME`, so root creates
root-owned entries in `~/.cache/zt` that your next run cannot use or remove.
Give them back with `sudo chown -R $USER ~/.cache/zt`.

A test binary removes its own temp dirs when it ends, and the go command its
`go-build*` work directory, so what stays under `~/.cache/zt` is what a killed
command left. The hourly store trim removes those on its `test-temp` row (see
"When the disk is full"), and `./le scratch trim` does the same on demand: a
`go-build*` entry that no running build can own, and any other entry more than 6
hours old. The command that made a work directory started before the directory
last changed, so the trim removes one that last changed 30 minutes or more before
the oldest running build started, and any more than 2 hours old. A work directory's mtime moves each time a package build starts or ends,
so 2 hours is safe while packages build. Once a test binary or a `go run`
program runs, its work directory gets no new child and the program still
executes from it (a fuzz coordinator, and every test that re-executes its own
binary), so age alone would remove it under a run longer than 2 hours. The
trim therefore also keeps an old work directory that a running process names
in its argv: a test binary is started by its path inside the directory, and a
compiler, a linker or a vet tool is handed files in it. That needs the host's
process table, so a trim that cannot read it (inside a QEMU guest or a
container, or after a failed scan) removes nothing from the row and says why.
A `t.TempDir()` parent's mtime moves only when the test makes another temp
dir, and age alone judges it: a run given a `-timeout` or `-fuzztime` longer
than 6 hours, or `-timeout 0`, can lose its parent.

A killed permission test can leave a directory chmodded to `0o000`. The trim
gives each directory of an old entry back to its owner (`0700`) before it
removes it, so such a leftover goes with no error. An old entry it cannot
open is one this user does not own, which a `sudo -E` run leaves; the row
error then names `sudo chown -R $USER ~/.cache/zt`. A young entry it cannot
read is a run still holding it: the row names it as contention and keeps it,
and the row stays green.
<!-- source: internal/le/go/toolchain/gotoolchain.go -- TestTempDir, TestTempBase, UserCacheHome, testTempPathMax, makeTestTempDir, Overrides -->
<!-- source: internal/le/job/process.go -- commandEnvironment -->
<!-- source: internal/le/scratch/livetrim.go -- testTempRow, trimTestTemp, openTestTempEntry, testTempOpenFailure, goBuildIdleAge, testTempIdleAge -->

## When another session cleans the cache under you

`cache/go-cache/...: no such file or directory`, or `cache entry not found`, on
files that are there, is a cache entry removed under a running build (owner,
2026-08-31). Sessions share this checkout and they share the build caches. Both
cleaners, the store trim and `./le scratch clean` by default, keep the entries a
running build may still open, and remove an entry only when it is older than an
age floor worked out from the builds that run:

| What runs | The floor |
|-----------|-----------|
| no build | 65 minutes |
| a build started 10 minutes ago, and nothing older | 75 minutes |
| a build started 25 minutes ago or more | 90 minutes, the most it can be |
| the process table, the job registry or a start time cannot be read | 90 minutes |

The 65 minutes come from Go: it refreshes an entry's mtime when it uses one,
unless the mtime is under an hour old. So an entry a build uses has an mtime at
most an hour before that build started, and five minutes cover the measurement.
A build is any process `scratch clean all` refuses on (below), or a guest or a
container. The cleaner reads each mtime again just before it removes the entry,
so a build that starts meanwhile keeps what it uses. The budget line and the
`scratch clean` rows print the floor, and an unmet budget names the build that
set it.

The floor stops at 90 minutes, or one long build would keep everything the
others wrote. So a cleaner can still cause this error for a single go command
that opens an entry more than 30 minutes after it looked it up; run that command
again, which repopulates what it needs.
<!-- source: internal/le/scratch/cachefloor.go -- cacheFloorNow, cacheEntryUnseen, workDirSpare -->
<!-- source: internal/le/scratch/cachetrim.go -- cacheEntryAgeFloor, refreshed -->
<!-- source: internal/le/scratch/cacheclean.go -- cleanOldCacheEntries -->

The longest floor and the hourly refresh are both fixed: `cacheEntryAgeFloor` in le,
`mtimeInterval` in Go's `cmd/go/internal/cache`. <!-- doc-links: ignore (Go toolchain source, outside this repository) -->

The full empty, `./le scratch clean all`, is the cause that does not
clear so easily: emptied mid-run, the staticcheck matrix lost its parts 2 and 3
on 2026-10-21. It refuses while another session's build may be using the
caches. It names each process: pid, command line, and the job label when the
process holds a `./le job run` or verify slot. Wait, or run the default. The
check is a snapshot taken before the empty starts, so a build that starts while
the empty runs is not seen and can still lose its entries.

Do not read it as a full disk: that case says `no space left on device` and
survives a retry. Do not read it as a code defect either. Retry the command
once.

Store trim charges allocated blocks for directory entries as well as files.
An `ENOTEMPTY` directory remains charged; `ENOENT` releases its recorded bytes
without counting a removal by this run. Contention fixtures budget the measured
retained directory plus the newest file, rather than assuming an empty
directory uses no blocks.
<!-- source: internal/le/scratch/cachetrim.go -- treeBytes, allocatedBytes, walkCacheSubdirectory, removeOldest -->

## When the disk is full

A full cache disk is read as a code defect often enough to have its own class
file. `plan/journal/full-disk-false-red.md` carries one row for each occurrence,
and that file is the count: no page repeats it, because a copy goes stale on the
next row. It arrives as a wave of unrelated failures:

- Packages that do not import each other fail to build.
- The linker says `mapping output file failed: no space left on device`.
- A verification stage reports `cache entry not found`.
- A whole functional suite goes red at once.

Read the device that holds the CACHE, by naming the cache path itself:

```
df -h cache/go-cache          # follows cache/ to the device that fills, linked or not
df -h ~/.cache/ze/go-cache    # the shared per-user cache verify worktrees write
df -h cache/golangci-lint-cache # the lint cache, under cache/ with the others
findmnt -T cache/go-cache     # Linux: which device that path is on
```

`df` on the checkout ROOT can answer about the wrong device. The per-user cache
target is `$XDG_CACHE_HOME/ze`, or `~/.cache/ze` (`internal/le/scratch/scratch.go`,
`cacheTarget`), and that target is frequently its own filesystem. Every le run
in a Ze checkout makes the checkout's `cache/` the symlink to it before anything
can create `cache/` as a real directory. A checkout is a tree holding `go.mod`
beside `feature-gates.txt` (`lepath.IsCheckout`): a tree `ZE_REPO_ROOT` names
without them, such as the published site, the wiki or a test's copy of a few
subtrees, builds no Ze and gets no link. So `cache/go-cache`, which every le action writes,
and `~/.cache/ze/go-cache`, which every verify worktree writes through its own
link (see "A verify worktree shares that cache" below), are ONE cache. The
step runs in three places, because the root scripts build their binary before
any le binary exists: the `le` script's `ensure_cache_link` ahead of
`build_le`'s `mkdir`, the same function in `launcher-lib`, the root file the
`ze`, `zem` and `zem-demo` scripts source, ahead of the `GOCACHE` its
`launcher_build` builds `bin/ze`, `bin/zem` or `bin/zem-demo` through, and
`ensureCacheLink` in le's `run` (`internal/le/register.go`), ahead of the
patched GOROOT that creates `cache/stdpatch`. The last covers a `bin/le`
started directly, such as in a git-archive export.
`TestLauncherLinkMatchesCacheTarget` (`internal/le/scratch`) runs the copies in
`le` and `launcher-lib`, compares the link each makes with `cacheTarget`, and
fails when the two function bodies differ.

What each run finds, and does:

| `cache/` is | The run |
|-------------|---------|
| Absent | Creates the link, silently |
| The link to the target, with or without a trailing slash | Nothing: one `Lstat`, one `Readlink`, no process |
| A real directory | Renames it to `cache.stale-<UTC timestamp>-<pid>` beside it, creates the link, and prints one stderr line naming both paths and the copy's size. Nothing is deleted, and stdout stays the action's own |
| A link to another place | Nothing, silently: a QEMU guest sees the host's link dangling, and the `le` script's fallback to `tmp/go-cache` handles that |

Two le runs that find the same real directory both succeed: the one whose
rename finds nothing to move, or finds the link already made, takes that as
done. Go's cache is content addressed and written by rename, so a build running
through the old directory during the move can fail once, and never gets a wrong
entry: an entry it wrote before the move is gone from the path it reads back,
and it stops with `open .../cache/go-cache/<xx>/<id>-d: no such file or
directory`. Run it again: it builds into the per-user cache. The stderr line
the repair printed names the move, so that failure is attributable. `./le scratch ensure` and `./le scratch migrate` still link
`tmp/`; for `cache/`, `scratch ensure` makes the same repair, and `migrate` moves
the entries into the target instead. Naming each cache path rather than the
checkout is still what makes `df` answer correctly.
<!-- source: internal/le/scratch/scratch.go -- EnsureCache, moveRealCacheAside, repairedResult, Announce -->
<!-- source: internal/le/register.go -- run, ensureCacheLink -->
<!-- source: internal/le/le/path/lepath.go -- IsCheckout -->
<!-- source: le -- ensure_cache_link, build_le -->
<!-- source: launcher-lib -- ensure_cache_link, launcher_build -->

The built kernels under the same per-user target, `~/.cache/ze/runtime-kernel/`
and `~/.cache/ze/installer-kernel/`, are NOT a reclamation target, and no
cleanup removes them: not `./le scratch clean`, not the store trim, and
not a hand `rm` while recovering a full disk. A cold kernel build takes about
thirty minutes, the arm64 kernel is built on the Mac and the amd64 kernel on the
Linux host, and neither host can rebuild the other's. Builds preserve older
entries. The separate `ze appliance kernel --target <target> --evict-cache`
action explicitly requests eviction. Its age and recency policy does not check
ownership, active readers or retained comparisons. Confirm those entries are
disposable before requesting it.
<!-- source: internal/appliance/cmd_kernel.go -- runKernel, resolveInstallerKernel, resolveRuntimeKernel -->

The clean and the trim both take their targets from one list, and that list
skips any target that lies within a kernel cache or holds one, whatever path it
resolved to, so a `scratch clean` row for such a target reads as a skip that names
the kernel cache. `TestCleanTargetsNeverReachTheKernelCache` and
`TestCleanTargetsSkipATargetHoldingTheKernelCache` (`internal/le/scratch`) fail
when a clean or trim target reaches into either directory.
<!-- source: internal/appliance/cache.go -- KernelCacheNamespaces, evictKeepN -->
<!-- source: internal/le/scratch/cacheclean.go -- cleanTargets, pathWithin -->

`stat -f` is NOT the command to reach for, and the 2026-09-12 and 2026-09-13
rows in the class file are both that mistake. On macOS `stat -f` takes a FORMAT
string, so `stat -f cache/go-cache` prints `cache/go-cache` back and diagnoses
nothing. The GNU filesystem mode exists only on Linux, and even there APFS-style
purgeable accounting is what made one reading report terabytes free on a volume
at 98 percent.

Five caches fill, and emptying one leaves the others full. The checkout's
`cache/` links to the per-user target, so its Go cache `cache/go-cache`, its
golangci-lint cache `cache/golangci-lint-cache` and its Staticcheck matrix cache
`cache/staticcheck-matrix` (`gostaticcheck.CacheDir`) are the host's one copy of
each, shared by every checkout and verify worktree. The lint cache is not a Go
cache, so no `go clean` reaches it; it held 9.5G on 2026-09-13, when it still
sat under `tmp/` on the checkout's own device. Staticcheck trims its own cache
only once a day and keeps five days of entries, so it held 9.3G on 2026-10-23.
A CI runner starts with none of them, so `.github/workflows/verify.yml` restores
`~/.cache/ze/staticcheck-matrix` before the shard's actions and saves it after
them whatever their verdict, keyed on the Go version, the vendored Staticcheck
version, `go.sum`, the shard and the commit, falling back to the newest entry of
the same shard. Without it every piece ran cold and past
its deadline (verify run 41071626530).
The ambient cache is the one a bare `go` command writes, and the bootstrap
cache `tmp/go-cache` is the `le` launcher's fallback where `cache/` cannot be
created. The launcher can still write it on any host, so its row stays on a
linked host too, where it is normally a skip because the directory does not
exist: a cache no row declares is one the cleaner walks past. Each
`cache.stale-*` copy the link repair left is a row of its own too, named
`stale-1`, `stale-2` and so on in repair order, oldest first, so two copies are
two rows the report and the trim tell apart; the row's path carries the stamp.

Reach for the safe tools first, in this order, because other sessions are
building against these caches while you read this:

1. `./le scratch trim` trims the caches to their budgets now (see below).
2. `./le scratch clean` cleans every cache, and the job registry's dead
   files (the `jobs` row below). By default it removes every
   cache entry older than the age floor, 65 to 90 minutes, and keeps the
   younger ones. It is safe while other sessions build ("When another session
   cleans the cache under you").
3. `./le scratch clean all` empties every cache outright. Use it only when no
   build runs: it refuses, and exits 1, while it sees any `go`, `compile`,
   `link`, `vet`, `asm`, `cgo`, `cover`, `staticcheck`, `golangci-lint` or
   compiled test binary (`*.test`) process, or any process holding a slot in
   this checkout's job registry (`./le job run`, a verify run). The refusal
   names each one with its pid, command line and job label. A process table
   or registry it cannot read refuses too, because it then cannot tell whether
   a build runs. The check is a snapshot before the empty starts: a build that
   starts during the empty is not seen, and can fail with `cache entry not
   found`. It reads program names, not each process's environment, so a
   build in an unrelated checkout also refuses it. That is the right answer,
   because the ambient cache it empties is the default every `go` command
   without its own GOCACHE writes.

The default prints one row for each cache, in this shape:

```
$ ./le scratch clean
checkout    /path/to/checkout/cache/go-cache                 removed 81.3G (402118 entries), kept 7.7G younger than 1h30m0s, freed 81.2G, free 115.4G
ambient     SKIP     /Users/thomas/.cache/ze/go-cache: the machine default is the checkout cache, which this run already cleaned
bootstrap   SKIP     /path/to/checkout/tmp/go-cache: does not exist, so it holds nothing to trim
lint        /path/to/checkout/cache/golangci-lint-cache      removed 8.8G (90214 entries), kept 0.7G younger than 1h30m0s, freed 8.8G, free 124.0G
staticcheck /path/to/checkout/cache/staticcheck-matrix       removed 8.1G (51022 entries), kept 1.2G younger than 1h30m0s, freed 8.1G, free 132.1G
stale-1     /path/to/checkout/cache.stale-20261024T101500Z-4242 removed 20.0G (1 entries), kept 0.0G younger than 1h30m0s, freed 20.0G, free 152.1G
```

`removed` is the size of the entries past the floor that are gone after the run:
the ones it deleted, and any a concurrent trim deleted first, because both
returned that space. The entry count in brackets is only what this run deleted.
`kept` is what the floor kept, and `freed` and `free` are the device's own
reading before and after, taken on the cache path. `all` prints the same rows
without the `removed` and `kept` parts. A cache that does not exist yet is a
skip, not a refusal. `| json` renders each row with the keys `removed`,
`entries-removed` and `kept-young` beside `freed`.

The ambient row is a SKIP when `go env GOCACHE` lands in the same directory as
the checkout cache, compared through the link rather than as spelled, which is
the case on a host where `go env -w GOCACHE` names the shared cache. When
either path exists but cannot be resolved (a directory this user cannot
search), the row is an error naming that path and nothing cleans it, because
le cannot tell whether it is the checkout cache.
<!-- source: internal/le/scratch/target.go -- SameDirectory -->
A stale
copy is removed whole once the repair stamp in its name is older than the age
floor, and kept whole before that, because a build already running when the
repair moved `cache/` aside may still read it. A name with no stamp is refused
rather than given a guessed age.

The patched GOROOT trees under `cache/stdpatch/` (or `tmp/stdpatch/` where
`cache/` is not usable) are not emptied, because a build in another session may
be compiling with `GOROOT` inside one. Each key gets a `KEEP` row with its size.
Both modes drop the two kinds no build can be using, each with a `DROP` row: a
key whose `VERSION` or `src/go.mod` link names nothing on this machine (the
package manager replaced the toolchain in place; such a tree also made
`go list ./...` walk into its `goroot/src`), and a `tmp-*` staging directory
more than three hours old, which a killed tree build left
(`patching-the-standard-library.md`):

```
stdpatch           KEEP     /path/to/checkout/cache/stdpatch/94a7…             27.0M, a patched GOROOT a running build may use
stdpatch           DROP     /path/to/checkout/cache/stdpatch/398f…             26.8M, its toolchain links name nothing on this machine, so no build can use it
```

The last row is the job registry, `tmp/.ze-jobs/`. It is not a cache, and
scratch clean is still what cleans it, because no job and no waiter removes a
file another process wrote: every finished job leaves its result receipt, and
a killed one leaves its entry, its log and its waiter record. Both modes
remove the dead files older than the age floor, and nothing else:

- a result receipt, or a log, whose entry is gone, so its job has ended
- an entry whose process is not running, with the log beside it, when neither
  file was written inside the floor
- a waiter record whose process is not running

```
jobs        /path/to/checkout/tmp/.ze-jobs                   removed 9.6M (4770 dead files older than 1h30m0s), kept 14 files: 11 younger than the age bound, 3 of a running process
```

Everything else stays and is counted under its reason: a file younger than the
floor, a file of a running process, a file whose fields cannot be read, a name
the registry does not write, and, when the process table cannot be read, every
file that names a process. The lock stays and is not counted. The size is the
length of the files. A checkout with no registry gets a `SKIP` row. A registry
that cannot be listed or locked, or a dead file that cannot be removed, is a
`REFUSE` row and exit 1.

The floor is what makes the removal safe for a job that shares a run. A
follower reads its holder's receipt within seconds of the holder writing it:
one poll, one process query and the result wait, 17s with the defaults
(`PruneAgeMin`). One stopped for longer than the floor finds no receipt,
reports that nothing was observed and runs the job itself. The full empty uses
the same floor: it proves that no job holds a slot, not that every receipt has
been read. The removal holds the registry lock, so an admission scan never
meets an entry that vanishes while it counts. `./le scratch trim` leaves the
registry alone: it bounds stores by their bytes.
<!-- source: internal/le/job/prune.go -- Prune, PruneAgeMin, PruneReason -->
<!-- source: internal/le/scratch/registryclean.go -- cleanJobRegistry, RegistryClean -->

The CHECKOUT cache is `cache/go-cache`. Every le action writes it, because
`Overrides` (`internal/le/go/toolchain/gotoolchain.go`) points GOCACHE there, and
`gotoolchain.GoCache` names it; the `cache/` link carries it to the per-user
target, which every verify worktree reaches through its own `cache/` link, so
no second row names it. The AMBIENT cache is the one a bare `go` command writes
outside le. The action asks `go env GOCACHE` for that path with the inherited
override removed. The BOOTSTRAP cache is `tmp/go-cache`
(`gotoolchain.BootstrapCache`), which only the `le` launcher writes, and only
when `cache/` cannot be created. The LINT cache is `cache/golangci-lint-cache`,
which `Overrides` names through `gotoolchain.LintCache`. It keeps Go's entry
layout, so the default mode walks it with the same age rule; `all` empties it by
deleting the directory, because no `go clean` owns it. The STATICCHECK cache
keeps the same layout, written by Staticcheck's copy of Go's cache code
(`honnef.co/go/tools/lintcmd/cache`, `DiskCache.fileName`), so the default mode
walks it the same way and `all` deletes it. `all` is the equivalent of this by
hand, which carries the same hazard and none of the refusal, so do not type it
while a build runs. The Bash hook refuses the `go clean -cache` lines to an agent
(`bashCacheEmpty`, `internal/le/hookruntime/buildcache.go`), so they are for a
person at a terminal:

```
go clean -cache                                    # the ambient cache
env GOCACHE="$PWD/cache/go-cache" go clean -cache   # the checkout cache
env GOCACHE="$PWD/tmp/go-cache" go clean -cache     # the bootstrap cache
rm -rf cache/golangci-lint-cache                   # the lint cache
rm -rf cache/staticcheck-matrix                    # the staticcheck cache
rm -rf cache.stale-*                               # the stale copies
```
<!-- source: internal/le/scratch/cacheclean.go -- CleanCaches, cleanTargets, cleanOldCacheEntries, cleanStaleCopy, patchedTrees -->
<!-- source: internal/le/scratch/cachetrim.go -- trimStaleCopy -->
<!-- source: internal/le/scratch/cacheuse.go -- refuseFullEmpty, cacheUsers, cacheReaders -->
<!-- source: internal/le/job/holders.go -- Holders -->

The clean costs recompilation, which makes the next run slow once, so le also
bounds every cache but the ambient one by itself, a little at a time. Every le
invocation reads `tmp/store-trim/stamp`. When the stamp is an hour old, one
invocation takes `tmp/store-trim/stamp.lock`, rewrites the stamp and starts
`le scratch trim background` as a detached child, so no command, hook
calls included, waits for the walk. The child trims:

| Caches | Budget | Default |
|--------|--------|---------|
| checkout and bootstrap, as ONE union | `ze.le.store.go-cache-budget` | `40G`, one total across the two |
| lint | `ze.le.store.lint-cache-budget` | `10G` |
| staticcheck | `ze.le.store.staticcheck-cache-budget` | `5G` |
| each `cache.stale-*` copy | none: removed whole once its repair stamp is past the age floor | - |

Each pass removes `-a` and `-d` entries from the 256 two-hex-digit
subdirectories, oldest mtime first, until the total is at or under the budget.
In the Go pass that order runs across all three caches at once, so a cache that
is under 40G on its own can still lose its coldest entries to the others' use.
The Staticcheck pass does the same across its two caches, and its own daily
trim, which keeps five days, still runs when a matrix run closes the cache.
Nothing else in a cache directory is touched, and no `go clean` runs. No entry
younger than the age floor is removed, whatever the budget: when that is what
stands between the cache and its budget, the report says the budget is unmet,
how many bytes the floor kept and which build set it. An entry a peer removed first counts as gone
but not as removed by this run. The ambient cache is not le's, and Go's own
five-day trim keeps it: its row names the path and is a skip. On a host where
`go env -w GOCACHE` names the shared cache, the machine default IS the checkout
cache: the checkout row trims that directory to the budget, and the ambient row
is a skip that says so, compared through the link as `scratch clean` compares
it.

An `-a` entry and the `-d` entry it names are judged apart, each by its own
mtime, as Go's own trim judges them (`cmd/go/internal/cache`, `trimSubdir`). <!-- doc-links: ignore (Go toolchain source, outside this repository) -->
Their mtimes differ by design: Go's `Put` leaves an output that already exists
untouched (`copyFile`), so a new `-a` can name a `-d` written days ago, and a
trim can remove that `-d` and keep the `-a`. Such an `-a` is a miss, never an
error: `GetFile` stats the `-d`, answers `cache entry not found`, and the go
command recompiles. A count of `-a` entries whose `-d` is gone therefore
diagnoses nothing, and removing them by hand repairs nothing.

The trim never removes one of the 256 subdirectories, and that is the removal
a running go command cannot survive. It creates them once, when it opens the
cache (`cache.Open`), so its next write into a missing one fails, and the
failure reads:

```
open /home/<user>/.cache/ze/go-cache/62/62e6...-a: no such file or directory
cannot find module providing package <vendored path>: import lookup disabled by -mod=vendor
```

The first line is `putIndexEntry` creating an entry in a directory that is
gone. The second is the same error from the package index of `vendor/`
(`modindex`, read by `modload.dirInModule`), which makes a vendored package
look absent while `vendor/` is intact. Both mean that a full empty ran while
the build did: `go clean -cache`, typed bare on a host whose machine default
is the shared cache, or `./le scratch clean all` past its snapshot. The trim's
log is not the place to look. The subdirectories' birth times are:

```
stat -c '%w %n' cache/go-cache/00 cache/go-cache/ff   # Linux: when each was last recreated
```

A birth time minutes old on a cache that is months old is the empty, and
`README` and `fuzz/`, which `go clean -cache` keeps, still carry the old one.
Run the build again: the go command that starts next recreates all 256.

A budget is a whole number followed by `M` or `G`, from `1M` to `1048576G`. Any
other spelling, a bare number included, refuses that budget's caches by name and
leaves them untouched, while the rest are trimmed. `ze.le.store.trim=off` stops
le from starting a trim by itself, and the functional test runner gives every
test child that setting (`docs/architecture/testing/runner-architecture.md`).
`./le scratch trim` runs one in the
foreground whenever asked, ignoring the stamp, and prints one line for each
budget and one row for each cache (`| json` renders the same report). The
background child writes that report to `tmp/store-trim/last.log`, which holds
the latest run. The action exits 1 when a budget, a cache path or the
`ze.le.store.trim` value was refused; a contended entry or an unmet budget is
reported and exits 0.

Every trim, the background child and `./le scratch trim` alike, first checks
that its root is the Ze checkout, by the same `go.mod` and `feature-gates.txt`
markers `./le commit create` reads (`lepath.IsCheckout`). Only `ZE_REPO_ROOT`
can point le at another tree, such as `../wiki`, and the trigger then starts
the child against that tree. There the trim judges nothing: it reports one
`SKIP` line naming the root and why, with no budget and no row, and exits 0.
Every row judges what it finds by Ze's layout, and another repository's `bin/`
holds its own tracked files, which the `agent-files` row would remove once idle
for a day.
<!-- source: internal/le/scratch/storetrim.go -- storeTrimBeforeDispatch, startTrimWhenDue, trimStores, trimStoresScanning, notCheckoutSkip, trimReport -->
<!-- source: internal/le/le/path/lepath.go -- IsCheckout -->
<!-- source: internal/le/scratch/cachetrim.go -- trimCaches, removeOldest, walkGoFormatCache -->

After the caches, the same child trims the stores a live session or host process
may be using, by age and liveness and never by size: named launchers
(`launchers`, see "Launcher builds do not overwrite running binaries"), session
directories (`sessions`) and orphaned testbins (`testbins`, both in "Scratch
files"), the launcher's builds (`builds`) and what agents leave directly in
`bin/` (`agent-files`). It also makes identical named builds share their disk
space (`le-sharing`). First it checks whether host processes are visible
(`procscan.CheckoutProcessScope`): inside a QEMU guest (`ZE_QEMU=1`, the
`qemu-held-by-host` job stand-in, or a checkout mounted over `9p` or
`virtiofs`) or a container (`/.dockerenv`, `/run/.containerenv`, or `container`
in the environment), every liveness row skips with the reason and nothing is
removed from them; Ze's QEMU guest setup also exports `ZE_LE_STORE_TRIM=off` so
the automatic hourly trigger does not start there. When Linux mount state cannot
be read, every liveness row fails closed with that error. On the host, it scans
the process table once for all of them and trims regardless of whether Claude,
Codex, Antigravity (Agy), or a plain shell is open; the caches are trimmed
either way. When a Claude CLI runs without a readable `~/.claude/projects`, the
`sessions` row skips while `launchers`, `builds`, `agent-files` and `testbins`
still trim. A row counts what it removed and what it kept, and an error in one
of these rows also makes the action exit 1. With no `tmp/session/`, or when the
session directories cannot be judged, the `testbins` row is a skip that says
which.

Every rule below also needs that no running process names the entry's path in
its argv, as whole names (`bin/gomu` does not protect `bin/gomu-rfc`), so a
command still running from a superseded build keeps its file.

| Row | Entry | Removed once |
|-----|-------|--------------|
| `builds` | `bin/builds/<name>/` | it is older than the newest two runnable builds of its platform; the newest, which le runs, and the one `./le rollback` falls back to always stay |
| `builds` | `.failed-<name>[.<pid>]/`, a rolled-back build | a newer build of its platform landed |
| `builds` | `.failed-<commit>.log`, `.reported` | a build of another commit landed after it, so HEAD moved on |
| `builds` | `.staging-<pid>/` | nothing in it was written for an hour |
| `builds` | `.previous-legacy/` | a build of this checkout's own platform exists |
| `builds` | `.building/`, anything else | never: the launcher reclaims a lock whose owner died |
| `agent-files` | any `bin/` entry but `le`, `le-*`, `le.*`, `ze*` and `builds`, in the Ze checkout only, whose `.gitignore` ignores `/bin/` | nothing in it (its newest mtime, the whole tree for a directory) was written for a day; a symbolic link is never removed |
| `commit-artifacts` | regular files directly under `tmp/` matching `commit-*.sh`, `commit-*.index`, or `commit-msg-*.txt` (excluding approval files, directories, and symlinks) | the file is at least 7 days old and no running process names it in its argv |

The `le-sharing` row removes nothing. Each named build is 110 to 300 MB and many
are identical, so it replaces every `bin/le-<name>/le` whose content another one
holds by a copy-on-write clone (`clonefile` on macOS, `FICLONE` on Linux).

- **The builds stay separate files.** Rewriting one never changes another, which
  a hard link would not give. Each keeps its mode and modification time, and its
  directory's time, so the `launchers` row still sees an unused build as unused.
- **A build in use by its builder is left alone.** The step skips a directory
  that holds the launcher's `le.new.<pid>`. It renames the clone into place only
  when the clone hashes equal and the build is still the same inode, size and
  time.
- **Where the filesystem cannot clone**, nothing changes and the row is a skip
  that says so.
- **An unchanged build is read once.** Only builds of equal size are hashed.
  `tmp/store-trim/shared-builds.json` records the inode, size, time and SHA-256
  of each build that was judged, and one that still matches is not read again.
  No build is replaced on the record alone, so a stale line can only delay
  sharing. Deleting the file costs one full read.
- **It stops after five minutes**, says `unfinished`, and the next trim goes on.

The row reports how many builds it shared and their length. Its sizes, like
those of `du`, count a clone in full: `df` shows the space gained.
<!-- source: internal/le/scratch/launchershare.go -- shareLaunchers, sharePass.shareBuild, sharePass.replace, readShareRecord -->
<!-- source: internal/le/scratch/clone_darwin.go -- cloneFile -->
<!-- source: internal/le/scratch/clone_linux.go -- cloneFile -->

The `test-temp` row is the per-user Go temp base `~/.cache/zt` (see
"Where a Go test keeps its temp dirs"). No session owns an entry, because every
checkout and session shares the base, so age judges it, and a run still writing
an entry is younger than the floor: a `go-build*` work directory more than 2
hours old and any other entry more than 6 hours old is removed. A work
directory is also kept while a running process names it in its argv, so a
program still executing from it never loses it. Like the rows above, this one
removes nothing when the host's process table cannot be read: it is a skip
inside a guest or a container, and an error after a failed scan. A cache home
with no usable base makes the row a skip that says why.

The last two rows cover the directories a go command uses instead of that base,
because le found the base unusable or because le did not start the command:

| Row | Directory |
|-----|-----------|
| `go-temp` | what `go env GOTMPDIR` answers |
| `system-temp` | the system temp directory: `$TMPDIR`, else `/tmp` |

Other programs keep files in both, so these rows judge only a directory you own
whose name is `go-build` followed by digits, and never open, count or remove
anything else. The rule is the one above: no running build can own it, no running
process names it, and nothing is removed when the process table cannot be read. A
work directory you asked Go to keep falls under it too, so copy one elsewhere
to keep it longer than 30 minutes. A directory an earlier row trims is a skip that names that
row. On 2026-12-23 the Mac held 35G of these leftovers, 30G of them in an
exported `GOTMPDIR`: its `~/.cache` is a link that makes the base too long, and
no row looked where Go had fallen back to.
<!-- source: internal/le/scratch/gotemptrim.go -- fallbackTempRows, trimFallbackTemp, goWorkDirOwned -->

### Relieving the disk on a schedule

The automatic trim runs when somebody runs `./le`, at most once an hour, and it
never empties a cache. A machine whose disk fills faster than that runs one more
command from its scheduler (launchd, cron or a systemd timer), every few minutes:

```
./le scratch relieve below 28G
```

While the disk that holds the caches has that much free, the command reads the
free space and stops. Below it, the command runs these steps, reads the free
space again after each, and stops at the first one that is enough:

| Step | What it runs | While builds run |
|------|--------------|------------------|
| 1 | the store trim, as `./le scratch trim` | safe |
| 2 | `./le scratch clean`: cache entries no running build may still open | safe |
| 3 | `./le scratch clean all`: every cache, when that reaches the size or at least doubles the free space | refused, and left to the next run |
| 4 | only when a build stopped step 3 and less than 20 GiB is free: Go cache entries over 30 minutes old, oldest first, until the disk has the size asked for | a build can lose an entry and must be run again |

It exits 1 when a step fails, or when the disk is still short and le has nothing
left worth removing. A step 3 refused for a running build exits 0 and says what
it waits for.

Step 3 makes the next build of every session a cold one, so a disk that other
files fill does not lose its caches for a room they cannot give. The refusal is
one look at the process table: a build that starts while the caches are being
emptied can still fail with `cache entry not found`, and is run again.

Step 4 exists because several sessions leave no moment without a build. On
2026-12-23 step 3 was refused at 10G and at 2.7G free, and the disk reached 1G,
where every build fails. A step 4 that costs one build a rerun is the better
loss. The limit cannot be "not read for 30 minutes": macOS does not record a
read, and Go refreshes the time of an entry it uses at most once an hour, so
above 20 GiB the age floor holds. Run the job at normal priority: the Mac's first
one ran as a launchd `Background` process, and one relief took half an hour.
<!-- source: internal/le/scratch/urgenttrim.go -- urgentTrim, urgentFree, urgentEntryAge -->

The schedule holds the time and the size, and le holds every rule about what may
be removed. A job that deletes from these caches by its own rules is a second
cleaner that drifts from this one: until 2026-12-23 the Mac ran two such jobs,
and one of them emptied the whole Go cache on a test of process names alone. A
scheduler starts with a bare environment, so its job states `PATH` (with `go`
and `git`), `XDG_CACHE_HOME`, and the `GOTMPDIR` your shells export, which is
how the `go-temp` row finds that directory. On a Mac, cron also needs `TMPDIR`,
which launchd sets by itself, for the `system-temp` row.
<!-- source: internal/le/scratch/relieve.go -- relieve, runRelieve, ReliefReport -->
<!-- source: internal/le/scratch/livetrim.go -- trimLiveness, trimSessions, trimTestbins, trimBuilds, trimAgentFiles, pathNamedInArgv, trimTestTemp -->
<!-- source: internal/le/session/reap.go -- Judge, JudgeWithScope -->
<!-- source: internal/le/procscan/procscan.go -- Scan, HarnessOf -->
<!-- source: internal/le/procscan/isolation.go -- CheckoutProcessScope -->

### A verify worktree shares that cache

Thomas's release check, `./le verify worktree`, extracts a detached worktree under `tmp/verify-worktree`
and links its `cache/` to the per-user target, before any stage runs
(`internal/le/verify`, `sharedCacheLink`, calling `EnsureCache` in
`internal/le/scratch`). That target is the checkout's own cache only when the
checkout's `cache/` is linked to it too; otherwise it is the second, shared
cache that `scratch clean` reports on its `shared` row. `tmp/` is NOT linked with it: that one is per-checkout,
and the worktree's own `tmp/verify` is where the run writes the stage logs it
copies out afterwards.

Without that link `Overrides` resolves GOCACHE to `<worktree>/cache/go-cache`
(`internal/le/go/toolchain/gotoolchain.go`), so each run compiled from cold into a
private cache and deleted it unread. Two worktrees measured on 2026-09-03 held
7.4 GiB and 6.7 GiB of private cache against a 0.6 GiB source tree, which is
about 90 percent of each worktree, rebuilt once per run.

The run prints what it did with the link, and the line names the shared path:

```
verify-worktree: shared build cache: created  cache -> /Users/thomas/Unix/cache/ze
```

A cache that cannot be linked is reported on that line and the run continues
against a cold one. The link is speed and disk, never correctness.

The run also fills the worktree's `third_party/gokrazy/modcache` from the checkout's
(`sharedModcacheLink`, `internal/le/verify/modcache.go`). Git tracks only the
gokrazy init source there, and `ze appliance build` resolves its modules with
`GOPROXY=off`, so a worktree carrying only tracked files failed every appliance
build with "looks unpopulated" whatever the checkout held. Each entry the
worktree lacks becomes a symlink to the checkout's; a tracked file is never
replaced, and every link lands on a path the cache's `.gitignore` ignores. The
line reads:

```
verify-worktree: gokrazy module cache: linked 23 entries from <checkout>/third_party/gokrazy/modcache
```

A checkout with no cache is reported on that line with `./le setup install` in
that checkout as the fix, and the run continues: the appliance stage then fails
with its own cause.

### What the gate is holding

A registered verify worktree that carries uncommitted changes is preserved.
An interrupted removal that already lost its Git registration is reclaimed from
the tool's worktree directory, without reading the enclosing checkout's status.
One that is still registered is finished too, when its `.owner` marker names a
process that is gone, every status line is a plain deletion (` D` or `D `, never
`MD` or `AD`, whose index holds content), nothing is untracked and HEAD resolves
to a commit: `git worktree remove` deletes the files before it drops the
registration, so a kill in between leaves exactly that tree, and git holds every
deleted path. The run says `finished interrupted removal of <name>`.
A dead owner's `.owner` marker is reclaimed even when its directory is already
gone, but only after its Git registration is explicitly removed, including a
locked entry from an interrupted add. Cleanup lists raw NUL-delimited
registrations and targets only missing direct children of `tmp/verify-worktree`;
it never runs repository-wide pruning. Legacy markerless stale registrations
inside that owned area remain reclaimable. Outside registrations, live owners,
malformed identities and unreadable owner markers are preserved; unknown
ownership is a cleanup error, not permission to remove anything. The lifecycle
publishes its live owner before Git starts creating the checkout, so standalone
reclamation preserves an in-flight add even before its directory exists.
The run names each preserved worktree with its path, age, disk use and dirt:

```
verify-worktree: 20260903T091500-p123-r1-abcdef012345 was abandoned but holds
uncommitted changes, so it is left alone: /path/to/it, 8h12m0s old, 8.3G,
0 modified, 2 untracked, 264 deleted
```

`./le reclaim worktrees` runs this cleanup alone: it creates no worktree, builds
no binary and starts no suite. It shares the release lifecycle's cleanup producer,
including refusal of unknown ownership. Cleanup errors produce a nonzero status
and remain visible in the structured report.
<!-- source: internal/le/reclaim/register.go -- worktrees, Actions -->
<!-- source: internal/le/verify/cleanup.go -- Reclaim, sweepAbandoned -->

The shape decides what to do. Modified or untracked content exists only there,
so removing the worktree destroys it. Deletions alone are a tree somebody
emptied, and git restores every one of them from the commit the worktree is
detached at; the sweep finishes such a tree itself when its owner is gone, so a
preserved one of deletions alone has no owner marker or a HEAD that does not
resolve. Remove one by hand with `git worktree remove --force <path>` after
reading that line, never on a schedule.
<!-- source: internal/le/verify/cleanup.go -- onlyDeletions, headResolves -->

### A run that judged nothing

Thomas's release check, `./le verify worktree`, answers five statuses, and they are not interchangeable:

| Status | Meaning |
|--------|---------|
| 0 | Every stage ran and the tree passed |
| 1 | A stage judged the tree and found it wrong |
| 2 | The run itself broke before it could judge |
| 3 | The run reached no verdict: a stage could not judge its subject, or a full device defeated the run |
| 130 | An interrupt stopped the run, between stages or during one |

A full device is recognized by its typed error at the write site, never by
matching text (`Defeated`, `internal/le/verify/engine/run.go`). Status 3 says
the tree was never cleared, so it is neither a pass to build on nor a red to
debug: free the device and run it again.

The verdict line is the LAST line the run prints, and it states the status the
process exits with:

```
verify-worktree: full exit=3
```

The run publishes its certificate to this checkout's `tmp/ze-verify.status`
before it removes the worktree, so `./le verify status check` answers about the
run that just ended (`../architecture/testing/verify-freshness-scope.md`).

## Session binaries

Native test actions build their binaries inside the current session's private
directory, under bare names, so a sibling session cannot overwrite the binary
under test. Ask the owning action for the path rather than writing `bin/ze`.

The directory carries the session id, so the file name does not. That is what
keeps argv[0] personality dispatch working (`defaultDispatch`,
`cmd/ze/dispatch.go`, looks the base name up as a root, so a file named `le` runs
le) and lets a `.ci` test exec `ze` by bare name off one PATH entry. A binary's location also decides where
`ze` resolves its config and database (`ConfigDirFromBinary`,
`internal/core/paths/paths.go`), so a session's `ze` reads `<session-dir>/etc/ze`
and the repository's `etc/ze` belongs to the human alone.
`internal/test/sessionpath` is what a `.ci` test uses to find it.

That directory is LOOKED UP, never recomputed: every consumer takes the single
directory matching `tmp/session/????-??-??-<id>`, and names a new one with today's
date only on a miss. Recomputing from today's date would move a session's
directory at midnight and orphan the binaries it is running.

The session-local `etc/ze` is seeded once by
`./le session seed-store binary <session-bin>/ze`. `seedStore`
(`internal/le/session/seed.go`) checks the owner marker against the current
session identity before it reuses or creates a store. The entry refuses config-root
overrides under every case/dot/underscore spelling, including empty values.
It also refuses symlinks in the session directory, owner marker, binary path,
config path, seed artifact, password and seed lock. The shared `tmp/session`
prefix can still use the managed scratch location. The binary must be a regular
executable even when the store already exists.
<!-- source: internal/le/session/seed.go -- validateSeedEntry, seedStore -->

The seeder retains the owned session's config directory for password operations,
store observations, seed-lock operations and artifact checks. Password reads and
permission changes use one no-follow file handle. Before either operation, the
seeder checks that descriptor's owner and requires exactly one hard link. This
rejects a pre-existing outside alias. It does not prevent a same-user writer
from adding a link after the check.
<!-- source: internal/le/session/seed.go -- ensurePassword -->

On Linux, child launch inherits
the acquired executable descriptor and executes that descriptor, retaining the
original argv. Non-Linux launches instead copy the held descriptor from offset
zero into an exclusively created managed-scratch executable, mode 0700.
The copy preserves the original argv and borrowed offset. The job removes only that file
after child reap or launch refusal and returns any cleanup error. No Mach-O
execution through `/dev/fd` is assumed.
<!-- source: internal/le/job/process.go -- RunProcess -->
<!-- source: internal/le/job/process_executable_stage.go -- stageProcessExecutable -->

Ordinary launches without a held
descriptor create no stage.
<!-- source: internal/le/job/process_executable_linux.go -- processExecutable -->
<!-- source: internal/le/job/process_executable_other.go -- processExecutable -->

Both init/import children inherit the accepted config directory at fd 4 beside
the executable at fd 3. Startup admits that directory before crash capture, and
the bound init entry uses retained-root storage APIs. Directory pathname
replacement therefore does not redirect those children into the replacement.
The proof of this is recorded under P-33 of the closed
spec-tooling-one-off-defects, in
`plan/post-release/engineering/tooling-one-off-evidence.md`.
<!-- source: internal/le/session/seed.go -- validateSeedEntry, seedStore -->
<!-- source: internal/le/session/seed_root.go -- openSeedResources, openSeedDirectory -->
<!-- source: internal/le/job/process.go -- ProcessIO, RunProcess -->
<!-- source: internal/le/job/process_executable_linux.go -- processExecutable -->
<!-- source: internal/le/job/process_executable_other.go -- processExecutable -->

Credentials are generated per session: user `admin`, and a
random password at `<session-dir>/etc/ze/.dev-password`, mode 0600. A later seed
preserves the existing store and does not rotate the credentials.
The seeder runs `ze init --seed`, which writes a `database.zefs` artifact and
skips interface discovery on the development host. It then runs
`ze init --from` to import that artifact into the live `etc/ze/database` tree.
A `database.zefs` that is still in `etc/ze` stops the seed with the
`ze init --from` repair, because ze refuses to open a store beside a blob.

## Verify logs

Each verify run writes its own directory under `tmp/verify/<mode>-<random>/`
(`internal/le/verify/engine/run.go`), so concurrent runs never collide. It holds
one log per stage plus the combined `ze-verify.log`. The latest run is also
published at four stable paths (`internal/le/verify/engine/artifacts.go`):

| Path | Holds |
|------|-------|
| `tmp/ze-verify.log` | the combined log of the latest run |
| `tmp/ze-verify-failures.log` | the human failure index |
| `tmp/ze-verify-failures.json` | the machine failure index |
| `tmp/ze-verify-full.json` | the latest FULL-mode machine index, kept when a fast run publishes a cheaper result |

Piping such a run through `head` or `grep` loses the failure line and costs a
re-run. Run it clean, then read the log with paging.

## Asking a run in flight whether it reddened your file

A full pass takes tens of minutes, and most of it is two whole-tree Go
analyses. Waiting for the published index above to answer "did this run redden a
file of mine" costs that whole hour, and the answer is already on disk: each
stage writes its own log, carrying its `VERIFY FAILURE GROUP:` declaration, the
moment that stage ends.

```
./le verify reds file internal/component/bgp/reactor/peer.go
```

It reads the newest run directory under `tmp/verify/`, whether or not the run
has finished, and answers one of four verdicts
(`internal/le/verify/reds.go`, `verdictOf`):

| Verdict | Means | Exit |
|---------|-------|------|
| `named` | a stage that has reported declared a red naming this path | 1 |
| `undetermined` | nothing that reported names it, and something is unknown: stages still to report, or a red that named no file | 1 |
| `not-named` | every stage reported, every red among them named its files, and none is this path | 0 |
| `no-run` | no run directory exists, so nothing has judged anything | 1 |

**It is a query, never a certificate.** Only `not-named` exits 0, and it demands
a whole run. Every answer carries `stages`, `reported` and `pending`, so a
reader can see how much of the run has judged nothing yet. No red refuses a
commit: `./le commit create` (`checkVerificationGates` in
`internal/le/commit/prepare.go`) reports the verification certificate and reads
no failure index, because a red prevents a release, never a commit
(`ai/META-DECISIONS.md`, "Ze is pre-release"). `./le commit push` reads no
verify record at all: it derives the push debt from git and the commit
trailers (`../contributing/committing.md`, "Pushing"). This action tells you whether to keep working
or to go and fix something, and which reds to name in your commit body, and it
starts no run.

The answer is structured data, so `| json`, `| yaml` and `| table` each render
it.

The pretool-bash guard refuses a pipe through a filter that drops lines for
the le lines that RUN something (`expensiveWords` in
`internal/le/hookruntime/bash.go`), under `le`, `./le` or `ze le` alike. The
hook holds no list of them: `leroot.HeavyLine` resolves the line as dispatch
does and answers from what each area declared where its verb registers, which
is an action row that declares `Heavy` (`verify current`, `go lint run`,
`rfc check`), an area registered heavy as a whole (`test unit`,
`test integration`, `test qemu`), an area whose run is admitted to the job
queue (`test bgp`, `test ospf`), or an action registered as expensive (the
hook selftest `ai hooks unit`). A carrier, which runs a command the line names
as an argument (`job run`, `exec`), is not the expensive command of its
pipeline.
<!-- source: internal/le/hookruntime/bash.go -- expensiveWords -->
<!-- source: internal/le/le/root/heavy.go -- HeavyLine, CarrierLine -->
An action that only reads declares nothing, so `./le verify reds`,
`./le verify list`, `./le verify status check` and `./le verify summary` stay
pipeable: they read the run directory or the verification certificate and
start no run. The bare name of an area that lists its actions
(`./le test unit`, `./le test functional`) prints a listing and is pipeable
too.

## Why one owner runs the suites

The reason is attribution, not speed and not memory. Suites share the build
cache, the TCP ports, and the `ze` processes they start. A run taken while
another suite is running therefore produces a red that belongs to nobody: a
killed process and a real defect read the same in a log. The repository-wide
verify lock says this for one target; the one-owner rule says it for every suite
and names who holds the right to run one.

Inside a session that owner is the main thread. A subagent runs no suite, no
package test, no build and no lint: it lists each command under `Owed
commands` in its report, and the main thread runs them one CPU-intensive job
at a time (`ai/rules/commands.md`).

## How long a verify takes, and what silence means

Never take a timeout from a duration written in a rule. How long a full pass takes
depends on the machine and on what else that machine is doing, so the figures in
two different rules are different hardware rather than a contradiction. `ticket.Release`
(`internal/le/job/job.go`) appends the real elapsed seconds to
`tmp/.ze-verify-duration.txt` for the machine you are on, and `tmp/` is gitignored,
so that file is the only per-machine record there is. Read it as an expectation,
never as a threshold.

Each row is one released claim, tab-separated, in this order:

| Column | Holds |
|--------|-------|
| 1 | The job's label |
| 2 | The seconds it ran, counted from the claim |
| 3 | The UTC time the row was written |
| 4 | The seconds admission made it wait before the claim |

Both counts are whole seconds, rounded down, so a run that never queued
writes `0` in column 4. Rows written before the wait was recorded have three
columns: a missing fourth column means the wait is not known, never that it
was zero, so a median of waits leaves those rows out. A job that attached to
another session's identical run, or ran inside a parent's slot, held no slot
and writes no row; its quiet summary still shows its wait. The previous-run
banner reads column 2 of the label's last row, whatever its width.
<!-- source: internal/le/job/registry.go -- appendDuration, reportPrevious -->

Compilation and lint work that intentionally runs outside job admission appends
to a sibling file, `tmp/.ze-unadmitted-duration.txt`
(`job.UnadmittedDurationFile`, `job.RecordUnadmitted`), with four tab-separated
columns: `<kind>`, elapsed whole seconds, UTC timestamp, and detail (`ok`,
`exit=N`, state, or package). The five recorded kinds are `le-build-<zone>`,
`le-build-named`, `commit-compile`, `commit-lint` / `push-lint`, and
`post-edit-lint`, keeping unadmitted compilation load measurable alongside
`tmp/.ze-verify-duration.txt`.
<!-- source: internal/le/job/unadmitted.go -- UnadmittedDurationFile, RecordUnadmitted -->

A slow or silent run is not proof of a broken run. Admission waiters only
observe other jobs: a live quiet holder keeps its slot, and an unreadable
entry counts as occupied regardless of age. A demonstrably absent or zombie
process consumes no capacity, but its entry and log remain untouched.
An unsuccessful process query does not prove that a holder is gone.
Waiters never signal holders, delete their files, or prune their result receipts.
Only the holder releases its own ticket and removes its own entry and log.
<!-- source: internal/le/job/registry.go -- scanAndClaim, alive -->
<!-- source: internal/le/job/job.go -- Ticket.Release -->

The waiting banner names the holder and entry, the log, and its actual silence.
`ZE_JOB_STALL_SECONDS` (`StallKey`) sets the informational quiet window,
defaulting to 1800 seconds and bounded to 60..3600 (`StallMin`, `StallMax`).
An out-of-range value is refused before admission. Exceeding that window adds
a diagnostic, not permission to stop a process or free its slot. Ask the
holder's owner to investigate. A caller's cancellation ends its own queue or
attachment without changing the holder.
<!-- source: internal/le/job/registry.go -- reportBusy -->
<!-- source: internal/le/job/job.go -- Validate, RunContext, queue -->

A nested job reads the entry named by `ZE_RUN_JOB` (including its dotted aliases)
before computing an input fingerprint. A readable valid `LABEL` uses that
parent's slot, including a guest-local host-admission stand-in. A demonstrably
absent entry admits anew; an unreadable entry or invalid label refuses work and
names the identity that must be repaired. Cancellation-aware callers use
`AdmitContext`, so cancellation can stop slot admission as well as child execution.
<!-- source: internal/le/job/job.go -- AdmitContext, admit, insideParent -->

The `lint` job label includes the contents of the generated YANG Go files and
their manifest in its input fingerprint. The inventory comes from the verified
cache described in [The lint gate](#the-lint-gate).
<!-- source: internal/le/job/treehash.go -- InputHash -->
<!-- source: internal/le/job/lint_yang.go -- inputPathsForLabel -->

## Stage times, and stopping at the first red

Every verification run appends one line per stage it reached to
`tmp/ze-verify-stage-times.tsv` at the checkout, green run or red, worktree or
in place: the stage, its seconds, its exit, the mode, the commit and its start,
tab-separated. A worktree run writes to the checkout's file, not the
worktree's, because the worktree is removed when the run ends. Each run's lines
go out in one write on a file opened for append, so two sessions appending at
once never interleave inside a line. The reader keeps the latest line for each
stage, skips any line that is not six columns with finite, non-negative
seconds, an integer exit and an RFC 3339 start, and the run's combined log says
how many it skipped. Nothing trims the file.
<!-- source: internal/le/verify/engine/stagetimes.go -- StageTimesPath, ReadStageCosts, AppendStageTimes -->

An uncut run reads that history before its first stage and runs the stages it
has no time for first, in declared order, so a new stage is measured the first
time it exists, then the rest from cheapest to dearest, a tie keeping declared
order. The combined log's `Order:` line says which order the run used. A cut
run (`part <i> of <n>`) keeps the dealt declared order, and `./le verify list`
always prints the declared order, because CI deals its shards from that
list.
<!-- source: internal/le/verify/engine/run.go -- planOrder -->
<!-- source: internal/le/verify/engine/stagetimes.go -- costOrder -->

`first-red` stops the run after the first stage that exits non-zero. It is an
opt-in: without it a red stage never hides a later red.

Thomas runs `./le verify current fast first-red` in place over the
changed-files stages, `./le verify current first-red` over the full population
in a fresh worktree at HEAD, and `./le verify worktree first-red` for the same
run naming a commit with `commit <rev>`.

All three are release checks that start only at a terminal ("A full
verification is Thomas's to start", below).

A stopped run is never a pass. Its exit is the stopping stage's (1, or 3 when
that stage could not judge), its certificate is STALE for every path list, the
failure index names the stage under `stopped-at` and lists every stage of its
population it did not start with `reached: false`. The run
prints `stopped at <stage>, <n> stages not run` and the command that reruns
them: `le verify current fast` for the fast population, whose stop leaves the
full-only stages to `le verify worktree`; a stopped worktree run names
`le verify worktree commit <sha>` as a release check Thomas starts, so an agent
gives him that command.

Every run's index names the whole full population, and a stage the run did not
hold (a piece of a cut run, a fast run, a run that broke) carries the verdict
the checkout's earlier index recorded for it, marked `outside-run` with
`carried-from` naming the commit and run that judged it. A red therefore stays
red in the index until a run reaches that stage. A stage's own rerun shows
the red but publishes no index. A stage no run has judged is `outside-run`
with no verdict: a stage no run reached is unjudged, not a red. A stage an interrupt cut short is the same: its exit is
what its process died with, not a verdict, so the index writes it
`interrupted` with no exit and no group (or carries the earlier verdict for
it), with its own rerun as the command that judges it. So a green
`verify current fast` leaves no red for the stages it drops, and a green
`le verify worktree all of <m>` sweep Thomas starts over every piece leaves
none either. No commit is refused for anything the index holds. A
missing or malformed earlier index is treated as empty, and the index's
`carry-note` (the `Earlier index:` line of the text index) says so. The merge
runs under a lock on `tmp/ze-verify-failures.lock`, because sessions publish
into the same `tmp/`.
`./le verify reds` over a stopped run answers `undetermined` and says the
pending stages will never report. A first-red run is separate work in the job
registry, so it never attaches to a whole run of the same commit, nor a whole
run to it.
<!-- source: internal/le/verify/lifecycle.go -- worktreeArgv, firstRedWithPart -->
<!-- source: internal/le/verify/engine/artifacts.go -- carryForward -->

Thomas runs `./le verify worktree part <i> of <m>` for one dealt piece, every stage of it,
and `./le verify worktree all of <m>` for every piece not yet proven over one
commit, each in its own worktree. The piece that completes 1..m over one commit
writes the green record (`docs/architecture/testing/verify-freshness-scope.md`,
"The green record and the cut"). A sweep whose every piece passed but that
wrote no green record (a concurrent run rewrote the certificate, the tree
moved) exits 1, because nothing covers a push: its verdict line ends
`every piece passed but no green record was written, so no push is covered`,
then names what the sweep itself reads: the skipped suites under
`ZE_SKIP_SUITES`, or the pieces the parts record holds, and the sweep to run
again. A parts record that already holds every piece with no green record
naming the commit (the green write failed after the last piece was recorded)
runs no piece: the sweep writes the green record from the parts record, and
when that write fails too it prints the reason on the line before its verdict.
`first-red` with `part` or `all` is refused
with exit 2, because a piece counts towards the green record only when every
stage of it runs.
<!-- source: internal/le/verify/sweep.go -- Sweep -->

## A full verification is Thomas's to start

`./le verify worktree` (with any of `commit`, `keep`, `first-red`,
`part <i> of <m>`, `all of <m>`), `./le verify current`, `current fast`, and the
host side of `./le verify evidence release-candidate` are release checks Thomas starts. Each
declares `WholeTree` where it registers (`leaction.Action.WholeTree`), and the
dispatcher refuses the line with exit 2 unless stdin and stdout are both
terminals (`Area.admit`, `internal/le/le/action/leaction.go`, calling
`human.RequireTerminal`, `internal/le/le/human/human.go`). The refusal comes
after the keyword grammar, so a mistyped keyword still gets its usage text, and
before the body, so no admission, job slot, worktree or container exists yet. A
tool call reaches le through pipes; Thomas's shell reaches it with his terminal.

The refusal names which stream is not a terminal, says why (a full run loads
the whole shared machine, and only Thomas knows when that is safe), then gives
two lines: the exact command this invocation was given, for Thomas, and the
evidence for the change, the scoped tests of what it reaches, which the main
thread runs in the main checkout. No agent runs any `./le verify` command, `./le verify changed`
included: GitHub CI verifies a pushed commit. A
terminal question that errors is refused the same way, naming the error.

No keyword, flag or environment variable skips the gate.
`TestEveryWholeTreeVerbIsGated` (`internal/le/verify/gate_test.go`) walks the
registered verbs and fails on one that starts a run without the declaration, or
on a gated verb that gains a keyword nobody reviewed. A Go test that drives a
gated verb installs `leaction.SetWholeTreeAdmission`; a functional fixture that
drives one runs it under a pseudo-terminal (`terminalCommand`, or
`terminalCommandStreams` when its assertions read stderr apart from stdout,
`internal/test/fixture/misc_fixture_runner.go`), standing where Thomas stands.
The release-candidate container gets `docker run -t` for the inner
`./le verify current` of the release check Thomas starts
(`docs/architecture/testing/interop.md`). The gate stops a
tool call, not a program that fakes a terminal; the rule that an agent never
runs a full verification covers that case.

### Issuing owner authorization also requires a terminal

The same stdin/stdout detector gates ten issuance routes:
`./le rfc approve` when its reason cites an owner ruling, `./le rfc scope`,
`./le commit create ... attest`, `./le commit create ... decision-change`,
`./le spec review record` whenever `owner-authorised` is supplied,
`./le commit push` preparation, `./le deps approve`, and the three actions
on Thomas's design approval: `./le spec design approve`, `./le spec design
away until <YYYY-MM-DD>` and `./le spec design return`. The records of those
three live under `tmp/spec-design/`, and so does the receipt `./le rfc scope`
writes, `tmp/spec-design/scope/<stem>.md`, beside the tracked record
`standards/rfc/scope/<stem>.md`. The pre-write and pre-Bash hooks refuse that
directory any other writer (`writeOwnerRecord`, `bashOwnerRecord`).
Both streams must be terminals; a detector error refuses rather than guessing.
The refusal explains owner authorization, not full verification, and names the
command Thomas must run himself. It happens before session-directory or artifact
writes. No environment variable, keyword or flag skips it.

The retry preserves the actual operands, including the ruling reason, the scope
decision, attestation target and message options, push instruction, or complete
review scope and above-cap reason. It uses the invocation echo's shell quoting, so apostrophes,
dollar signs and backticks stay data. Existing `ZE_REPO_ROOT`,
`CLAUDE_CODE_SESSION_ID` and `ZE_AGENT_ID` assignments preserve the originating
checkout and known harness/agent identity when Thomas's terminal has different
values. The raw harness identity is not the eight-hex commit namespace; an
explicit commit `session` operand remains that operand. Context lookup reads
existing identity sources and cache state without minting an identity, creating
a directory or refreshing a cache timestamp.
Rejected operands are retained too: a retry cannot silently drop an incompatible
file or admission keyword and turn a refused request into an owner attestation.
<!-- source: internal/le/le/human/command.go -- AppendArguments, authorizationCommand -->
<!-- source: internal/le/le/path/known_session.go -- KnownSessionID, knownSessionID -->
<!-- source: internal/le/commit/authorization.go -- requireOwnerTerminal, ownerRetryArguments -->
<!-- source: internal/le/spec/review_authorization.go -- requireOwnerReviewTerminal -->
<!-- source: internal/le/deps/approve.go -- admit -->
<!-- source: internal/le/rfc/scope.go -- admitScope, writeScope -->
<!-- source: internal/le/spec/design/approve.go -- answerApprove -->
<!-- source: internal/le/spec/design/away.go -- answerAway, answerReturn -->
<!-- source: internal/le/hookruntime/ownerrecord.go -- writeOwnerRecord, bashOwnerRecord -->

Ordinary RFC judge verdicts, the shared weakening-approval writer, review
recording without owner authorization, and consumers of recorded authorization
remain noninteractive. An agent can execute an already-prepared push script:
preparation records the owner's instruction, and execution retains its existing
debt and target checks. A pseudo-terminal satisfies the check, so this is an
operational restriction, not authenticated authorship or protection against
direct file editing.
<!-- source: internal/le/le/human/human.go -- RequireAuthorization, check -->
<!-- source: internal/le/rfc/approve.go -- Approve, approveAnswer -->
<!-- source: internal/le/commit/prepare.go -- Create -->
<!-- source: internal/le/commit/push.go -- preparePush, renderPushScript -->
<!-- source: internal/le/spec/review.go -- recordReview -->


## One verify at a time

Parallel verify runs share the build cache, the ports, and the test binaries. An
admitted job runs now, queues behind the jobs already in flight, or attaches to an
equivalent run. Every heavy `./le` line is admitted, typed bare: it waits while
no slot is free and shows in `./le job report` while it waits and runs. The
dispatcher takes its one slot before the body runs, unless the action's own
declaration says otherwise (`SlotOfLine`). A few actions admit themselves, to
keep a label, a shared verdict or a progress log of their own: the census pins
them (`censusSelfAdmitting`), and every harness RUNNER under `le test` is one
by its registration. A few take no slot at all, and the action's help page and
`./le help ai commands | json` (its `no-slot` field) print why. A runner takes the slot, then runs
itself again as a child inside it, so the slot's log grows with the run's output
(`RunnerAnswer`, `internal/le/test/harnesstool/harnesstool.go`). A runner line
whose last word is a help word takes no slot: it prints the runner's usage in
the calling process (`leroot.PassThroughAsksForHelp`). A harness HELPER
tool (`peer`, `rpki`, a mock, `fixture`) never admits, because the suite that
started it already holds the slot. `./le test stress-repro` holds ONE slot for
its whole run and names it as the parent of its parallel `le test <suite>`
children, so each repetition runs inside that slot rather than attaching to the
first child's verdict (`admitRun`, `internal/le/test/stressrepro/run.go`). With
no checkout, in a container, a runner runs unadmitted. A QEMU guest names a stand-in for the host's slot as its
parent (`guestJobParent`, `internal/le/test/qemu/guestle.go`), because the guest
sees the host's registry through `/workspace` but not the host's processes.
`./le test qemu run` holds that slot on the host under the label `qemu-run`,
never attaching to another run's verdict, and its guest setup exports the
stand-in as `ZE_RUN_JOB` before the command runs, so a `./le test <suite>`
typed in the command runs inside it (`admitQEMURun`,
`internal/le/test/qemu/run_admit.go`; `guestRunParentSetup`). A guest le
that admitted itself instead would also fingerprint the whole checkout over
9p, where git's index stat data matches no file and `git diff HEAD` reads every
tracked file, past the 60-second git limit (`gitTimeout`,
`internal/le/job/treehash.go`). The
pretool hook reads a runner as heavy for the lossy-pipe refusal, and a helper as
light, from the same registration (`leroot.Admits`). A raw command (`go test`,
a linter) is admitted by typing it after `./le job run label <label> command`.
A second `./le verify current fast` that Thomas starts attaches to an
equivalent run's verdict or waits for a slot, as every admitted job does.
<!-- source: internal/le/le/root/heavy.go -- SlotOfLine, RegisterNoSlot -->
<!-- source: internal/le/heavy_census_test.go -- censusSelfAdmitting, censusNoSlot -->
<!-- source: internal/le/verify/current.go -- runFast -->
<!-- source: internal/le/le/action/page.go -- NoSlotSection -->
<!-- source: internal/le/le/root/helpai.go -- actionOf, fillCommands -->

`ZE_RUN_SLOTS` (`SlotsKey`) sets the slot count. It defaults to one slot per core
share this machine holds (`defaultSlots` / `slotsFor`, `internal/le/job/job.go`),
which is four on the 32-core Linux development box, because
`internal/le/go/toolchain` already caps each job at a quarter of the cores
(`CoresPerJob`, which is the same number it uses for `GOMAXPROCS` and for the
linter's `-j`). A test run's `GOFLAGS` also carries `-p` at half that number
(`PackagesPerJob`), because Go would otherwise start as many packages at once as
the cap allows threads, each with the whole cap for itself. A Go command typed
after `./le job run` gets the same two limits (`shareEnvironment`,
`internal/le/job/process.go`), unless the caller set `GOMAXPROCS` or the
command starts with `env`. A benchmark or a `go run` program inherits the cap, so
set `GOMAXPROCS` to measure on every core. On macOS (`darwin`), the default is capped at two
(`darwinSlotsMax`) so an interactive workstation running editors, browsers,
multiple sessions, and out-of-slot post-edit hooks stays responsive; setting
`ZE_RUN_SLOTS` still overrides the cap on any OS.

Admission state is one file per running job,
`tmp/.ze-jobs/<label>.<pid>.<claim>.job`. The unique claim suffix prevents a
reused PID or a repeated invocation from overwriting earlier evidence.
There is no `tmp/.ze-verify.lock`: nothing takes that flock. The registry lock
is held for one scan and claim, not for the job's lifetime. A job started
inside another job's slot uses its parent's entry rather than queueing behind it.
<!-- source: internal/le/job/registry.go -- take, registryLock -->
<!-- source: internal/le/job/job.go -- Admission.insideParent -->

## Testing one package while you develop it

In this section "you" is the main thread. A subagent runs none of these
commands: it writes the exact line under `Owed commands` in its report, and the
main thread runs it (`ai/rules/commands.md`).

`./le test unit pkg` is the route for a package you are developing:

```
./le test unit pkg path ./internal/core/eap/
./le test unit pkg path ./internal/component/ike/... run TestEAPTLS
./le test unit pkg path ./internal/le/job/ path ./internal/le/runlog/
./le test unit pkg path ./internal/le/commit/ vet
./le test unit pkg path ./internal/le/job/ fast
./le test unit pkg changed
./le test unit pkg vendor-patches
```

It runs `go test` with the toolchain's timeout, the checkout's feature tags and
`-race`, built by the same toolchain call a unit group uses, so no tag list is
copied by hand. `run <regex>` becomes `-run <regex>`. `fast` omits `-race`
(`CGO_ENABLED=0`) for fast inner-loop iteration and marks the summary
`race=off (fast)` so it is never mistaken for a `-race` run. `vet` runs `go vet`
under the same tags instead, which type-checks the packages and their test
files (`fast` and `vet` cannot be combined). `changed` takes the packages `./le repo changed scope print packages` answers
for this checkout, in place of `path`. Each value follows its own keyword, and
a value that begins with a dash is refused, so no word can become a `go` flag.

`vendor-patches` selects the packages with tracked `_test.go` files under
`vendor/` that match this host and the command's build tags. Use it in place
of `path` or `changed`. It refuses an empty selection. The Linux CI runner
uses this command to test the changes Ze carries in vendored modules.
<!-- source: internal/le/test/unit/vendorpatches.go -- vendorPatchPackages -->
<!-- source: internal/le/verify/engine/stages.go -- fullStages -->

The run is admitted under the label `unit-pkg`, or `vet-pkg` for a vet, as a
quiet job ("`quiet`, and the pattern it replaces"), and the action answers from
the quiet log:

```
test unit pkg: exit 0, 2 packages ok, ran 118.4s, test time 1.912s summed over 2 packages, log tmp/session/<YYYY-MM-DD>-<HHMMSS>/scratch/job-unit-pkg-<key>.log
```

A package counts as ok only when it ran a test. A package whose `ok` line says
`[no tests to run]`, or whose `?` line says `[no test files]`, is counted apart
as `<m> ran no test`. When `go test` exits 0 and no package ran a test, a
`run` that matched nothing included, the action answers exit 1, because a
question that got no answer is not a pass. A red prints each failed test's
`--- FAIL:` line with the lines indented beneath it, up to twenty lines, then
the summary with the packages ok and failed. A green vet answers
`test unit pkg: exit 0, vet, ran <s>s, log <path>`. The `waited <s>s` and
`ran <s>s` clauses appear as on a quiet job.

The summary says where the run's time went. `ran` is the time from admission
to the end of `go test`. `test time` is the sum of the times the packages
printed on their result lines, and `summed over <n> packages` says how many
lines carried one. Packages build and test in parallel, so the sum is not wall
time and can exceed `ran`. What it does bound is the testing: `ran` less the sum is at
least the time in which no test ran, which under the race detector is mostly
compiling and linking. A run of `ran 118.4s` and `test time 1.912s` spent
nearly all of its time building. The sum is printed rather than the longest
package's time, because the longest bounds the testing only from below: a run
far longer than it can still be many short packages testing in turn.

A package that `go test` served from its test cache prints `(cached)` in place
of a time. It ran nothing in this run, so it is counted as
`<m> from the test cache` and is not part of the sum. When every package came
from the cache, the `test time` clause is left out, never printed as zero.

These seconds are triage on the host in hand, never a performance figure: do
not quote, record or compare them, as "Which tests cost the most of their run"
says of `./le test cost report`. They are in the payload too: `ran-seconds`
under `job`, and `timed`, `test-seconds` and `cached` under `packages`.

It refuses with exit 2, before it takes a slot:

| Line | Why, and what to run |
|------|----------------------|
| neither `path` nor `changed`, or both | nothing, or two things, say which packages |
| `run` beside `vet` | vet runs no test for `run` to select |
| `path ./...` | the whole tree is the owner's run, `./le test unit all` |
| `path` equal to a group's pattern (`./internal/core/...`) | run that group, `./le test unit core` |
| `path` holding two or more groups (`./internal/...`) | a near-whole-tree run: name the packages meant |
| `path` under, or holding, the `installer` group | its `ze_installer` tag is not in the feature set, so its tagged tests would compile out: run `./le test unit installer` |
| `changed` whose answer the selector widened to every package | the selector's reason, and the `path` form |

A package `changed` reached under the `installer` group is left out of the run
instead, and the answer names it with `./le test unit installer`. The race
detector is always on.
<!-- source: internal/le/test/unit/pkg.go -- pkgParameters, answerPkg, pkgLineOf, namedPackagesRun, changedPackages, PkgReport.read, PkgReport.Text, PkgReport.counts, PkgReport.testTime -->
<!-- source: internal/le/test/unit/groups.go -- groups, place -->
<!-- source: internal/le/runlog/runlog.go -- PackageCounts, PackageResults, timePackage, Failures -->
<!-- source: internal/le/job/report.go -- Report.RanSeconds, Report.WriteTiming -->

### The long form, for any other command

`./le job run label <label> command <argv...>` admits any other command, and it
is the route for a package run the short action does not express: `-v`,
`-count`, `-bench`, `-cover`, `-json`, `-args`, a run without `-race`, or a
test behind a tag the feature set lacks (`integration`). It takes the admission
slot, so one heavy job runs while the peers queue, and it tees the child's
merged output to the job log. A heavy `./le` line needs no `job run` around
it: typed bare, it takes its own slot ("One verify at a time"). It is typed
after `command` only to take `quiet`, and then runs inside that job's slot.

For an ordinary command, everything after the `command` keyword is the
child's argv, and `job` passes it
through unchanged (its kind is `argv`, `KindArgv` in
`internal/le/le/action/kind.go`; `Admission.Run`,
`internal/le/job/job.go`). This includes a trailing `help`, `--help`, `-h` or
`-help`: after `command` those words reach the child, which owns their meaning.
The job action's own `./le job run --help` still prints its usage without
admitting work (`asksForUsage`, `internal/le/le/root/dispatch.go`). Other child
options retain the same boundary, so `command echo -html=cover.out` reaches
the child unchanged.

An ordinary job adds no build tags, no `-race`, no
package pattern and no timeout of its own, so write each of them yourself. The
`PKG=` and `RUN=` spellings belong to `./le test fuzz`, which declares them as
argument aliases; `go test` reads `PKG=./x` as an import path and refuses it.

For a direct `go test` child, the job boundary selects `CGO_ENABLED=1` when the
Go build flags enable `-race`, and `CGO_ENABLED=0` otherwise. This overrides the
launcher's build-only `CGO_ENABLED=0`; no `env` wrapper is needed. Effective
`GOFLAGS` is applied first using Go's whole-field quoting, then explicit argv
wins. If argv does not determine race mode and the OS `GOFLAGS` is absent or
empty, the job asks the selected Go executable for `go env GOFLAGS` in the same
directory/environment, preserving any leading `-C`. This includes persistent
`GOENV` configuration and its platform-specific default location without a
second configuration-file parser. A failed lookup stops the command rather
than inventing a CGO mode. Explicit race flags and nonempty OS `GOFLAGS` need
no configuration subprocess.

An explicit `-race=false` disables the detector and repeated race flags
use the last value. Flags after `-args`, or in a positional test-argument tail
after the completed package list, belong to the test binary rather than the
Go build. Values of other Go flags, such as the pattern in `-run -race`, do not
enable instrumentation. The child's argv and `GOFLAGS` are unchanged and Go
still validates them.

The same direct-child boundary removes every spelling of the outer checkout
root and named-build identity, while preserving the parent job setting. Keep
`go test` as the direct command (an optional leading Go `-C` is supported);
`job` does not parse shell commands or `env` wrappers.
<!-- source: internal/le/job/process.go -- commandEnvironment, goTestRace, goFlagsRace -->
<!-- source: internal/le/go/toolchain/gotoolchain.go -- EffectiveGoFlags -->

A direct `go build`, `go run`, `go test` or `go vet` through `./le job run` checks
the built-in YANG cache before Go compiles a package in a Ze checkout. A leading
`go -C` selects the checkout to check. The job runs the generator from that
checkout, even when the running `le` was built from another revision.
<!-- source: internal/le/job/go_yang.go -- PrepareGoYANG -->

Carry the feature tags from the recipe in "A bare `go test` is not `./le test
unit`", or the run judges a tree in which no gated plugin registers. These two
keep the long form for what the short action does not take: the first for its
flags (`-v`, `-count`), the second for a tag the feature set lacks
(`integration`):

```
tags="ze_core $(awk '$1 ~ /^ze_/ {print $1}' feature-gates.txt | sort -u | tr '\n' ' ')"
./le job run label unit-pkg quiet command go test -v -count=1 -race -tags "$tags" -run TestEAPTLS ./internal/component/ike/...
./le job run label unit-pkg quiet command go test -race -tags "$tags integration" ./internal/exabgp/bridge/
```

On the long form, drop `-race` while iterating if you must. A package tested without `-race` has
not been tested the way the gate tests it, so put it back before the end.

### What happens when a job runs out of memory

`./le job run` checks memory before starting a command and every 250 ms
while it runs. The same checks protect a package test that uses this runner.
A native command gets its own process group. The sum of the group's memory
footprints on macOS, or resident sizes on Linux, may reach 16 GiB. Sampling
allows a brief overshoot. A process that creates a separate group leaves
that accounting boundary.

The runner reserves 8 GiB for the rest of the machine on a 64 GiB host or
larger. On a smaller host it reserves one eighth of physical memory.
If available memory falls below that reserve, each running job that sees
the shortage stops its own group. A job that cannot measure memory also
stops. The runner never selects other applications from the process table
to kill. A refused start returns 127. A memory stop returns 137 and names
the command and the reason. Run `./le job report` to check available memory
before retrying with a smaller workload.

Mutation tests can allocate faster than a sample catches. Use
`./le job run label gomu command gomu run --help` to see the vendored
tool's options. Direct gomu runs use a [memory-limited Docker
container](testing.md#mutation-tests-gomu). The agent hook directs a raw
run to job admission. Commands outside the runner and programs hidden in
shell scripts do not gain Docker isolation.
<!-- source: internal/le/job/job.go -- stream, streamCommand -->
<!-- source: internal/le/job/nonterminal.go -- streamOwned -->
<!-- source: internal/le/job/memory.go -- MemoryPoll, checkReserve, checkGroup -->
<!-- source: internal/le/hookruntime/rawheavy.go -- rawHeavyWords -->

### `quiet`, and the pattern it replaces

`quiet` sits between the label and the `command` keyword. It sends the child's
merged output to `tmp/session/<YYYY-MM-DD>-<HHMMSS>/scratch/job-<label>-<key>.log`
instead of the terminal, where `<key>` is the first eight hex digits of the
command's job key, and answers the exit code, how long admission waited when it
waited a whole second or more, how long the run took after admission, that
log's path, and up to twenty failure lines from it, each with its line number.
At zero wait the `waited` clause is left out. The `ran` clause is left out
only when this job ran nothing: it took another session's verdict, or its
admission was refused. The two clauses split the job's time, so a slow run
reads apart from a run that queued. Their seconds are triage, never a
performance figure ("Which tests cost the most of their run").

```
job unit-pkg: exit 1, waited 42s, ran 86.2s, log tmp/session/2026-09-01-abc/scratch/job-unit-pkg-3f9a01c2.log
412:--- FAIL: TestEAPIdentity (0.00s)
418:FAIL	github.com/ze-software/ze/internal/core/eap	0.310s
```
<!-- source: internal/le/job/report.go -- Report.Text, Report.WriteTiming, Report.RanSeconds -->
<!-- source: internal/le/job/job.go -- Admission.RunContext -->

Which lines those are is one declaration, `internal/le/runlog`, shared with the
verification failure index, so a stage log and a quiet job name the same lines.

Write no redirect of your own, and no `grep` over the result. A session that
composes a scratch path, a redirect, an exit-code echo and a `grep` is writing
this command by hand, and each hand-written copy picks a different set of lines
to keep.

The job log under `tmp/.ze-jobs/` is not that file. It supplies the waiting
banner's progress observation and a follower's replay.
`Ticket.Release` removes its own registry log when the job ends.
The quiet log is the session's own and stays until the session's scratch
directory goes. Two runs of the same command under one label in one session
overwrite it; two different commands under one label each keep their own.
<!-- source: internal/le/job/quiet.go -- quietLog -->
<!-- source: internal/le/job/job.go -- Ticket.Release -->
<!-- source: internal/le/job/registry.go -- reportBusy -->

An ordinary run still streams to the terminal, which is what every wrapped
recipe needs.

## Did my files cause this red

Several sessions edit one checkout, so a package run judges every session's
edits at once, and a red in it may be another session's. `./le test
attribution report` answers, for each test a quiet log reports failed, whether
the files you name cause it:

```
./le test unit pkg path ./internal/le/commit/
./le test attribution report log tmp/session/<YYYY-MM-DD>-<HHMMSS>/scratch/job-unit-pkg-<key>.log \
  package internal/le/commit tags "$tags" file internal/le/commit/create.go file internal/le/commit/create_test.go
```

The `log` value is the path the first line's summary names. `tags` is the
feature set the run used, from the recipe in "A bare `go test` is not `./le
test unit`".

Name every file of your change with its own `file` keyword, as `./le commit
create` takes them. The changed-set selector cannot do it for you: it cannot
tell your edits from another session's. The failing tests come from the log's
`--- FAIL:` lines (`runlog.FailedTests`). A test the log reports passed is not
re-run. Each failing test runs twice, through job admission, with the tags you
give: once as the tree is on disk, and once with the named files put back to
HEAD through a Go overlay. A file HEAD does not hold is deleted from that
build. The tree on disk is never touched.

| Class | On disk | Named files at HEAD | Meaning |
|-------|---------|---------------------|---------|
| `caused` | red | green | your files cause the red |
| `added` | red | no such test | your files add the test that is red |
| `not-caused` | red | red | the red is there without your files |
| `undetermined` | | does not compile (or on disk does not) | no verdict; the row gives the compiler's first line, and usually a file of the change is not named |
| `red-at-head-only` | green | red | the log's red did not come back, and your files fix a red |
| `not-reproduced` | green | green | the log's red did not come back: flaky, or the tree changed since the log |
| `not-run` | no such test | | the package does not hold the test; name the package the log ran |

The report exits 1 when a row is `caused` or `added`, 2 when no row is but a
row reached no verdict (`undetermined`, `not-run`) or the comparison could not
start (a log with no `--- FAIL:` line, a package pattern, an unreadable file),
and 0 otherwise. Every report states what it compared: the named files at HEAD
against the same files on disk, with every other file as on disk. The overlay
changes only what the compiler reads, so a test that opens a named file at run
time reads the copy on disk. A red your files cause only together with another
session's uncommitted edit reads as `not-caused`.
<!-- source: internal/le/test/attribution/attribution.go -- Attributor.Attribute, unitArgv, compared -->
<!-- source: internal/le/test/attribution/observe.go -- observe, classify, classifyRed, classifyGreen -->
<!-- source: internal/le/test/attribution/actions.go -- answerReport, headReader, admittedRunner -->
<!-- source: internal/le/runlog/runlog.go -- FailedTests -->

## Which tests cost the most of their run

`./le test cost report` lists the tests that take the largest share of their
suite or package, as candidates to read against the testing rule's "one
question per test" point (`ai/rules/testing.md`). It reads one run:

| Line | Reads |
|------|-------|
| `./le test cost report suite <suite>` | that suite's entries in the `.ci` timing baseline, `tmp/test-timings.json` |
| `./le test cost report suite <suite> baseline <path>` | the same, from another baseline file |
| `./le test cost report log <path>` | a Go test log that kept per-test elapsed: `go test -v` (`--- PASS: TestX (1.20s)`) or `go test -json` |

A test is listed when its share of its suite or package is at least three
times an even share: `3/N` for a group of `N` tests, so 30% of a ten-test
suite and 15% of a twenty-test one. `N` counts every test of the group,
unmeasured ones included, the same tests whose time makes up the share. A
share is of the group's whole recorded time, so it sums to 100% over a suite
or package. The factor is declared once, as `shareFactor` in
`internal/le/test/cost/cost.go`. Each row gives the test's share, its time and
the question to ask of it: does its red say which behavior broke, and could a
cheaper route decide it? A `.ci` test with fewer than three baseline samples
is listed as unmeasured, never ranked.

A group of three tests or fewer ranks nothing, because three times an even
share is then 100% or more. The report names each such group as too few to
rank; read it whole instead.

The rule reads shares only, never seconds, so the same run ranks the same
tests on a fast host and a slow one. It has no floor in seconds, and that has
a cost: a package whose whole run takes under a second can list the test that
dominates it. The row shows its seconds, so such a row is one to dismiss.

A plain `go test` prints no time for a passing test, so a Go log must come
from a run with `-v`, which `./le test unit pkg` does not take. The long quiet
job route keeps it, and `runlog` still picks the same failure lines, because a
passing test's line never matches them:

```
./le job run label unit-pkg quiet command go test -v -race -tags "$tags" ./internal/core/eap
./le test cost report log tmp/session/<YYYY-MM-DD>-<HHMMSS>/scratch/job-unit-pkg-<key>.log
```

The report exits 0 whatever it lists: it is triage, never a gate. A line that
names neither source, or both, and a source it cannot read, answer 2, because
then it judged nothing. Its times are host-dependent triage, never a
performance figure: do not quote, record or compare them
(`ai/META-DECISIONS.md`, performance figures). A share compares tests from the
same run on the same host, which is why the report names the host it ran on.
<!-- source: internal/le/test/cost/cost.go -- shareFactor, answerReport, rankGroup -->
<!-- source: internal/le/test/cost/golog.go -- parseGoLog, testResultLine, packageResultLine -->
<!-- source: internal/le/test/cost/report.go -- Report, SmallGroup, Report.Text, notice -->

## Does my test go red under this break

A red walk asks whether a test fails when the code it guards is broken.
`./le test redwalk check` runs one walk with the shared tree untouched, for any
test, with no RFC tag needed:

| Line | Walks |
|------|-------|
| `./le test redwalk check break <patch> unit <Test> package <pkg>` | one Go test function, through `go test -run '^<Test>$' -v` |
| `./le test redwalk check break <patch> ci <suite>/<name>` | one `.ci` of a functional suite, through the isolated binaries the suite builds |
| `./le test redwalk check break <patch> scenario <lab>/<name>` | one interop scenario, through the action the lab's catalog declares |

The break is a `git diff` of tracked Go files, saved to a file:

```
git diff -- internal/core/eap/method.go > tmp/session/<YYYY-MM-DD>-<HHMMSS>/scratch/break.patch
./le test redwalk check break tmp/session/<YYYY-MM-DD>-<HHMMSS>/scratch/break.patch unit TestMethodRefuses package internal/core/eap
```

Make the edit, save the diff, then put the file back by hand before you
walk it. The walk applies the diff in memory to the file as the working tree
holds it, and refuses any hunk that does not match exactly. It runs the unit
clean, then with the broken files handed to the compiler through a Go overlay
staged in session scratch, the same overlay machinery `./le rfc record` uses
(`internal/le/test/overlay`). It removes the overlay once the broken run ends,
and never writes a tracked file, so a walk killed mid-run leaves no break in
the tree: at most a `run-*` directory under the scratch area `redwalk`. The
child runs are not admitted through `./le job run`, as `./le rfc record`'s are
not.

| Verdict | Exit | Meaning |
|---------|------|---------|
| `red` | 0 | clean pass, and the broken run fails as the unit's own red: its `--- FAIL: <Test>` line, the runner's `FAIL` or `TIME` for the `.ci`, or a scenario FAIL `in checker` |
| `green` | 1 | the unit stayed green under the break: the test does not discriminate it |
| `no-baseline` | 1 | the clean run was red, skipped, or never ran the unit (a test name `go test` did not find passes with no line) |
| `not-a-red` | 1 | the broken run failed some other way: the broken build does not compile, a sibling test failed, or a scenario failed `in setup` or `in readiness`, before its checker ran |
| `unobserved` | 1 | the broken run skipped the unit, printed no line for it, or did not finish inside its deadline |

The report gives the clean pass line, the broken line and the files the
overlay replaced, and for every verdict but `red` the reason, the fix and the
tail of the run's output. A line or a break the walk refuses answers 2 before
anything runs: a path that leaves the checkout (a symlink included), a file
git does not track, a file the patch creates or renames, and any file that is
not Go. A Go overlay changes only what the compiler reads, so it cannot reach
a `.ci`, a scenario config or a file a test opens at run time, and the walk
does not copy the tree to reach them.
<!-- source: internal/le/test/redwalk/redwalk.go -- answerCheck, parseTarget, carrierRunner -->
<!-- source: internal/le/test/redwalk/patch.go -- parseBreak, breakPath, applyHunks -->
<!-- source: internal/le/test/redwalk/verdict.go -- walk.check, target.judgeClean, target.judgeBroken -->

## Which native action owns the documentation gate

`./le doc check all` and `./le repo check generated` are separate actions.
`internal/le/doc/wiring.Verify` owns the ordered documentation gate, including the
`internal/le/doc/yangcontract` command and drift checks, the `internal/le/doc/check` links,
and RFC freshness. `internal/le/repo` owns the generated repository artifacts.

## Waiting for another session's job

`./le job report` shows who holds the job slots of this checkout, who waits
for one, and what the machine is doing. It only reads: it writes no file,
takes no lock and signals no process, so it is safe to run while other
sessions hold and wait.

```
job slots: 4 total, 1 occupied, 3 free
holders:
  lint-fixture pid 48213, running, 95s, session 5f0c2a7e-91d3-4b6a-8e42-0c1d9a7b3e55, entry tmp/.ze-jobs/lint-fixture.48213.531207368.job
    ./le go lint run scope ./internal/test/fixture/...
waiters:
  none
machine:
  cores: 16
  load 1m: 6.42 (0.40 per core)
  load 5m: 5.10
  load 15m: 3.87
  memory available: 21.4 GiB of 64.0 GiB total
  disk free, tmp and Go build cache (one volume): 412.3 GiB
  le test processes: 1
  go test processes: 9
the slots count only jobs admitted through this checkout's registry (tmp/.ze-jobs): commands run under the raw-admission escape (ZE_ADMIT_RAW), light programs le exec carries, the few actions declared slot-free, the post-edit lint, work started outside ./le and other checkouts appear only in the machine readings
```

| Part | What it says |
|------|--------------|
| `job slots` | How many admitted jobs run at once, how many entries occupy a slot, and how many are left |
| `holders` | One row per entry whose process is running: its label, PID, age, the session and the agent that asked for it, the entry file, and its command on the next line. An entry that could not be read is a row marked `unreadable`, and it occupies a slot, as admission counts it |
| `waiters` | One row per job queued for a slot, with how long it has waited and who asked for it |
| `machine` | The core count, the 1, 5 and 15 minute load averages with the 1 minute load per core, available and total memory, the free space on the volumes that hold `tmp/` and the Go build cache (one line when they are one volume), and the number of `le test` and Go test processes running on the whole machine |
| The last line | What the slots leave out: commands run under the raw-admission escape, the light programs `./le exec` carries, the few actions declared slot-free, the main thread's post-edit lint, work started outside `./le`, and other checkouts |

An entry or a waiter record whose process has ended is in no row and no
count, because it holds nothing. A reading that failed prints `unavailable`
with its reason, and never a number: a `0` in the report is a reading that
succeeded and was zero. When the process table itself cannot be read, every
row's liveness is `unknown`, every entry counts as occupied, and the report
says so. `./le job report | json` answers the same document as data, with
memory and disk in bytes, and `| yaml` and `| table` render that document.
<!-- source: internal/le/job/overview.go -- Overview, readMachine, Reading -->
<!-- source: internal/le/job/answer.go -- answerReport -->
<!-- source: internal/core/hostload/readings.go -- LoadAverages, MemoryAvailable, MemoryTotal, HarnessProcesses, GoTestProcesses -->

The slots count only the jobs admitted through this checkout's registry. The
dispatcher takes one slot for every heavy `./le` action before its body runs,
so a Docker interop lab holds one slot for its whole run, as a QEMU guest
does. Five kinds of work take no slot here: a command run under the
raw-admission escape (`ZE_ADMIT_RAW`), a light program `./le exec` carries
and the few actions declared slot-free, the main thread's post-edit lint,
work started outside `./le`, and a job in another checkout. The post-edit
lint is the hook's own check of the Go file just written, bounded by its 60
second budget and serialized by golangci-lint's machine-wide lock. It resolves
the real `golangci-lint` the way `./le exec` does, with the same caches and
GOROOT: when the first `golangci-lint` on PATH is a shim, it runs the binary
that shim records, so the lint and every shimmed run use one linter, and else
the first real one on PATH. It runs it directly, so it never waits for a slot on
an edit and is never a row of the report. Free slots therefore do not
mean a free machine. Such work shows only in the machine readings: the load,
the memory and the process counts.
<!-- source: internal/le/job/central.go -- admitCentral -->
<!-- source: internal/le/job/overview.go -- slotsNotice -->
<!-- source: internal/le/hookruntime/postwrite.go -- postLinter -->
<!-- source: internal/le/exec/exec.go -- Program -->
<!-- source: internal/le/le/root/heavy.go -- RegisterNoSlot, SlotOfLine -->

`./le exec` takes a slot by the program it carries, judged by the definition
the Bash hook applies to a raw command (the Go toolchain's executing verbs,
the linters, the formatters), read the way the hook reads one: through the
assignments and launchers in front of the program (`env`, `nice -n 5`,
`timeout 600`) and the toolchain's `-C dir` in front of its verb, so
`./le exec env go test` and `./le exec go -C d test ./...` are heavy on both
sides: the verb decides, whatever packages follow it. A word in front of the
program is an assignment only when a shell name stands before its `=`, and the
first word after a shell's `-c` options is
the line, whatever it holds, so `bash -c 'go test -count=1'` is a shell
handed `go test -count=1`, never a shell handed an assignment. env's
`-S` string (`env -S '<line>'`, `--split-string`) is a handed line the same
way, with the words after it appended. A handed line is read by the hook,
which parses it, when the launcher stands on the line itself. When the outer
shell expands a word the line is read from (`bash -c "$X"`, `bash -c "echo
$HOME"`), or a command in the line runs an expansion as its program (`sh -c
'"$@"' _ go test`) or runs text as shell (`eval`, `source`, `.`: `bash -c
'eval "go test"'`), the hook cannot read what runs, and a subagent's line is
handed back; a single-quoted line (`bash -c 'echo $HOME'`) is read exactly
and judged as its own line. `./le exec` holds no shell parser, so a shell it
carries with `-c` (`./le exec bash -c '<line>'`), or an env with `-S`, is
heavy whatever the line runs: it takes a slot as `exec-bash` (or `exec-env`),
a carried `./le` inside runs in that slot, and the hook hands it back to a
subagent, `./le exec sh -c 'echo hi'` included. A light program (`gopls`, `go version`,
`golangci-lint config verify`) replaces the `le` process as it always did, and
reads no registry. A heavy tool (`go test`, `golangci-lint run`, `staticcheck`,
and so a `golangci-lint` or `staticcheck` shim) waits for a slot as a heavy
action does, holds it as `exec-` and the tool's name (`exec-go-test`), and
runs as `le`'s child, because a process that replaced itself could not release
the slot. The child keeps `le`'s terminal, and every SIGINT, SIGTERM, SIGHUP
and SIGQUIT sent to `le` reaches it, each one, until it exits, as for `./le
job run`; a signal `le` was started with ignored (SIGHUP under `nohup`) stays
ignored. `le` exits with the child's code, 128 plus the signal for a child a
signal killed, the code `./le job run` answers, and never re-raises the signal
on itself. What no forwarding covers: a SIGKILL of `le` cannot be caught, so
its tool is orphaned and runs on uncounted once the registry reads `le`'s dead
PID as a free slot. Inside a live parent's slot (`./le go lint run` starting
the linter, a verify stage) and outside a checkout, a heavy tool replaces the
process too, and holds nothing. A parent whose entry remains after its holder
ended (a parent `le` killed by SIGKILL) is no parent: its PID is asked, and the
tool takes a slot of its own; an entry whose liveness cannot be read counts as
a live parent, as the registry counts it as an occupied slot. A carried `./le` line is admitted
by that `le`. A subagent's `./le exec <program>` is judged by the same
program: `./le exec go version` runs, `./le exec go test` is handed back.
<!-- source: internal/le/job/tool.go -- HoldTool -->
<!-- source: internal/le/exec/exec.go -- holdHeavy -->
<!-- source: internal/le/exec/register.go -- carriesHeavy -->
<!-- source: internal/le/heavytool/program.go -- Started, StartedUnread, Split, ShellCommand, Assignment -->
<!-- source: internal/le/heavytool/heavytool.go -- Name, goVerbs -->
<!-- source: internal/le/hookruntime/subagent_heavy.go -- heavyWork, unreadHandedLine, unreadProgram -->
<!-- source: internal/le/hookruntime/session.go -- shellTextTools -->
<!-- source: internal/le/job/job.go -- forwardSignals, insideParent, parentRunning -->
<!-- source: internal/le/le/root/heavy.go -- RegisterCarrierJudge -->

The main thread reads the report before it starts a heavy job. The report
states readings and no verdict, and admission still queues whatever is
started. A low load average alone is never permission to start: read the
available memory beside it, because a run started on a quiet load average has
been killed for memory. On macOS the available figure is the free, speculative
and inactive pages `vm_stat` counts, an upper estimate; on Linux it is the
kernel's `MemAvailable`.
<!-- source: internal/core/hostload/parse.go -- parseVMStatAvailable, parseMeminfo -->

A job that finds every slot taken records that it waits, in a file of its own
beside the entries, and removes the record when it is admitted or attaches.
That record is what the `waiters` rows read.
<!-- source: internal/le/job/waiter.go -- announceWait -->

The files under `tmp/.ze-jobs/` are the registry itself. Dead entries and old
result receipts remain there until `./le scratch clean` runs, which removes
the dead ones older than its age floor (see "When the disk is full"). Their
presence alone does not prove that
work is running, which is why the report judges each one against the process
table. The registry is not a lock, and there is no
shared owner-copy file. A waiter leaves foreign evidence untouched even when
it cannot read it or the process has ended.
<!-- source: internal/le/job/prune.go -- Prune -->
<!-- source: internal/le/scratch/registryclean.go -- cleanJobRegistry -->
`./le verify status check` reports the last verify's verdict.
<!-- source: internal/le/job/registry.go -- scanAndClaim, take -->
<!-- source: internal/le/job/holders.go -- Holders -->

Raw heavy work that no registered action owns is admitted with
`./le job run label <label> command <argv...>`. One job runs and its peers queue
or attach; the child's exit status is preserved, so the command inside remains the
command being judged. The child runs inside that job's slot: its environment names
the job's entry as `ZE_RUN_JOB`, with every other spelling of `ze.run.job` the
caller carried removed, because `env.Get` prefers a dotted spelling and a child
that read an older parent would queue behind its own (`ChildEnviron`). A cheap subcommand of a heavy tool needs no admission:
`golangci-lint config verify` runs no analysis. A one-off that must not queue
states its reason in the command, as `ZE_ADMIT_RAW="<reason>"`. An empty reason
admits nothing, and the reason that is there lands in the transcript, which is
what makes the escape auditable by reading the session.
<!-- source: internal/le/job/job.go -- Admission.ChildEnviron -->

## The Bash guard matches your command text

`internal/le/hookruntime/bash.go` judges the command STRING. It reads a command
POSITION rather than a substring, so a verb at the start of the command or after a
separator is a run, and a verb inside quotes is prose: a search pattern, an echo,
or a commit message explaining the rule. `gitVerbRun` decides it, and the quote
exemption is withdrawn for a command that hands a string to another shell to run
(`bash -c`, `eval`), which is the one place quotes open a command position.

Git's pre-verb options are stripped before the comparison (`gitInvocation`), so
`git -C /other/tree commit` and `git -c commit.gpgsign=false commit` are refused
exactly as the bare verb is.

A verb ends where a git command name cannot continue, and only an ASCII letter,
a digit or a hyphen continues one. A pattern that ends in the verb, such as
`git merge` or `git commit`, matches only when the next byte is none of those,
so `git merge-base` and `git commit-tree` are other commands and pass, while
`git merge --ff-only` and `git merge;ls` are still the banned verb. A pattern
that continues past the verb with an argument, such as `git checkout --`,
`git checkout HEAD` or `git branch -d`, stays a prefix on purpose: its tail
covers a family of destructive forms, so `git checkout --ours`,
`git checkout HEAD~1` and `git branch -dr` stay refused. The git commands that
perform a merge into the index and working tree under a longer name
(`git merge-recursive`, `git merge-octopus`, `git merge-resolve`,
`git merge-ours`, `git merge-subtree`, `git merge-index`, `git merge-one-file`
and `git mergetool`) are named one by one in `bashBranchMove`. Their relatives
that write neither the index nor a branch, such as `git merge-tree`,
`git merge-file` and `git commit-graph`, pass.
<!-- source: internal/le/hookruntime/bash.go -- gitVerbRun -->

Two guards read the result. `bashDestructiveGit` refuses the verbs that discard
work or publish it, staging included, and names `./le commit create` as the route
that works. `bashBranchMove` refuses the verbs that create, switch, rename, delete
or integrate a branch, `git cherry-pick` and its `--abort` and `--continue` forms
included, and says the branch is the user's to move; `git branch` with no
mutating flag is a read and passes, and so do `git log --cherry-pick` and
`git cherry`, which only compare two branches. Each guard reads its verbs from
one declared table (`destructiveGitVerbs`, `branchMoveVerbs`).
<!-- source: internal/le/hookruntime/bash.go -- branchMoveVerbs -->
<!-- source: internal/le/hookruntime/bash.go -- destructiveGitVerbs -->

The guard is still coarse where quoting cannot help: an unquoted verb in a
pipeline reads as a run. One extra round-trip costs less than one real bare
staging or commit verb in a shared checkout. Running the scan through the harness
`Grep` tool avoids the question, because the query never enters a command line.

The same guard refuses a write to `plan/` or `ai/rules/` from Bash
(`bashGovernedWrite`), because the Write and Edit tools are where the document
checks in `internal/le/hookruntime/writeedit.go` run. The interpreter tier
covers Perl, Ruby, Python, Node, Deno and Bun payloads. It refuses one that
names a governed tree beside a write call: a write mode passed to `open`, a
write method, `writeFileSync`, or a rename, copy or move. A payload that only
reads passes. The tier over-matches on purpose, so a heredoc that merely NAMES those trees beside a write
primitive is refused too. A wrong refusal is answered with
`ZE_ADMIT_GOVERNED_WRITE="<reason>"`, never by rewording the command.

A governed tree is this checkout's own `plan/` and `ai/rules/`. A path that only
holds one of those names below an ordinary directory is not one:
`sed -i ... internal/le/ai/rules/x.go` edits Go code and passes. That holds
only for a literal relative path, optionally behind `./`, whose every segment
starts with a letter, digit or underscore, that does not itself start at
`plan/` or `ai/rules/` (so `plan/learned/plan/<name>` stays governed), and that
stops at the first `..` after the tree (`withoutNestedTreeNames`). Every other spelling
is still judged by the tree name alone and refused: `./plan/x`, `../plan/x`, a
path built from `$VAR`, `$(...)`, `~` or a string join in a script, a glob or
brace, a hidden directory such as `.claude/worktrees/<name>/plan/`, and any
absolute path, another checkout's included. An absolute path through this
checkout's root is read with the root removed (`rootRelative`), so a redirect,
`tee`, `cp` or `mv` target `<root>/plan/<name>` is refused like `plan/<name>`.
<!-- source: internal/le/hookruntime/bash_governed_taint.go -- withoutNestedTreeNames, rootRelative -->
A `cd` into an ordinary directory followed by a relative path is not followed:
`cd internal/le && sed -i ... ai/rules/x.go` is still refused.

A path that reaches the writer at run time is followed as a taint
(`internal/le/hookruntime/bash_governed_taint.go`). A variable is tainted when
it is assigned a governed path, when a `for` loop iterates over one, or when a
`while read` loop is fed from a command that lists or searches a governed tree
(`find plan`, `git ls-files ai/rules`, `done < <(find plan ...)`). A write
through a tainted `$f` or `${f}` is refused: an in-place editor, a redirect,
`tee`, or a `cp` or `mv` target. The guard also refuses an in-place editor run
by `xargs` or `find -exec` after a command that names a governed tree, one
handed its files by `$(find plan ...)`, and, after a `cd` or `pushd` into a
governed tree, any in-place editor or a relative redirect, `tee`, copy or move
target. A read into scratch passes, because the scratch variable never held a
governed path: `grep x plan/a.md > "$S/out"` is free. An awk comparison is no
redirect: in a call typed as `awk`, a `>` before the first `{` of its
single-quoted program, with no `"`, no `@` (GNU awk's strongly-typed regexp
constants `@/.../`), and neither `system` nor `getline` before that `{`, is
read as the comparison it is, since awk redirects only from a print inside an
action, so `cd plan/journal; awk 'NR>2{print $2}' f` passes
(`awkComparisonsMasked`, `bash_governed_redirect.go`). The guard reads this
from the syntax tree (never on a line holding `\r` or `\x00`, or one
`treeMisreadsLine` names) and never asks the reader set. A `>` inside an
action (`{print > "x.md"}`), in a `-v` value, in an awk string or GNU awk
`@/.../` constant handed to `system()` or `getline`, or on a line with a node
of any kind but the plain ones (`awkMaskDefeated`, refuse by default) is read
as before. The plain kinds are a statement, a pipe or list, a group, a
subshell, a command substitution, a word, a literal, a quoted string, a
comment, a redirection with a digit descriptor, a plain parameter, and a call
whose literal command word is no builtin or precommand modifier of
`awkNameBinders` (`eval`, `alias`, `hash`, `source`, `read`, `export`, `wait`,
`noglob`, `nocorrect`, `repeat`, `zformat`, `zregexparse`, `test`, `[` and the
rest). So a loop variable, arithmetic, `[[`, a coprocess, a function, a
declaration, any assignment, an expansion with an operator, slice or index, an
indirect `${!x}` and a named descriptor (`{PATH}>`) each keep the line read as
before, and so does a parameter that reads the line's own text back (`$_`,
`$BASH_EXECUTION_STRING`, `$ZSH_EXECUTION_STRING`, `$BASH_COMMAND`, `$$`,
`$PPID`), so `awk 'echo hi>plan/a.md' </dev/null; sh -c "$_"` stays refused.
Not seen: a masked line that reads its own text back by a route no node
shows, such as `ps` without `$$` (`ps -ef | grep awk | sh`) or `/proc/self`
reached another way, and a `cd` into a directory where a relative `PATH`
entry finds another `awk`. A file list read from a
file that is not itself governed, such as `sed -i x $(cat list.txt)`, is not
seen. Reading stays free: `grep`, `cat`, `sed -n` and `./le commit create file plan/spec-x.md
dry-run` bind on the write, not on the path.

## What a fork and a poll cost

On macOS each `fork+exec` costs about 4 to 5 ms. A loop over 400 files running one
`grep` per iteration spends about 2 seconds on fork overhead before any real work.
A second command per iteration doubles it, and a nested loop makes it quadratic.
One recursive `grep`, one glob, or one `find -exec +` is a single fork.

A poll loop's cost is not the fork. It is the wake and its lifetime: an abandoned
loop keeps taking CPU long after anybody wants its answer, and that contention is
what makes concurrent QEMU, Docker and verification work fail.

| Waiting for | Mechanism |
|-------------|-----------|
| A command this session launched in the background | Nothing. The completion notification is the wake-up |
| A file or log line one of your own commands will produce | ONE bounded loop in the background, wrapped in `timeout`. It notifies once, then it is gone |
| A repeated event (every ERROR line, every CI step) | A monitor with a deadline, never a persistent one |
| Another session's heavy job to free a slot | Do other work, and read `tmp/.ze-jobs/`. Never a watcher |
| Nothing in particular | Do not wait at all |

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Every Go command le starts, a test run included, keeps its temp dirs in one directory on the drive that holds the per-user cache: `<cache home>/zt`, where the cache home is `$XDG_CACHE_HOME` when it is set and `<home>/.cache` otherwise. The move of 2026-10-16 to `~/.zt` on the home device is reversed: on the Linux server `/` is too small to hold the go command's work directories, and `~/.cache` is a drive of its own. The known cost is the slower `fsync` measured on that drive (`plan/journal/full-disk-false-red.md`, 2026-10-16). In Thomas's words (voice-transcribed): "the .cache folder is a different drive on the claude machine. We cannot store things on slash, it is too small.", then "have the le test in .cache/<something> not .zt". | Setting `GOTMPDIR` under the home device or under the system `TMPDIR` for a Go command le starts; keeping `~/.zt`, as a location or as a fallback; a second temp directory for commands that run no test; placing the directory inside `~/.cache/ze`, where its path exceeds the 23 bytes a Unix socket under `t.TempDir()` can afford; and lifting that 23-byte refusal to make a longer base fit. | plan/records/ruling-go-temp-dir-on-the-cache-drive.md | 2026-12-07 |
| The age floor below which the store trim and `./le scratch clean` never remove a build cache entry, whatever the budget, is 90 minutes. It replaces owner decision D-3's three hours. Go refreshes an entry's mtime when it uses one, but at most once an hour (`mtimeInterval`), so an entry older than 90 minutes was last looked up at least 30 minutes ago; at three hours a busy machine wrote 25-45G that no trim could touch, and the 20G Go cache budget could not hold. The known cost: a single go command that opens an entry more than about 30 minutes after it looked it up can fail once with a missing cache file, and needs a rerun. Thomas was asked to approve shortening the floor to 90 minutes, and answered (voice-transcribed): "ok". | Keeping the three-hour floor of D-3, or any floor longer than 90 minutes, for the entries of the Go, golangci-lint and Staticcheck caches or for a `cache.stale-*` copy; and removing an entry younger than 90 minutes in either cleaner's default mode. | plan/records/ruling-go-cache-floor-ninety-minutes.md | 2026-12-07 |
| The Go build cache budget (`ze.le.store.go-cache-budget`) is 40G by default, replacing 20G. On 2026-12-21 sessions wrote 28G to 68G within the 90-minute floor, so at 20G each hourly trim removed every entry past the floor and the next build compiled those packages again. Thomas left the balance of the build-load changes to the main session ("I trust you to find the right balance on what to do"); the number is the main session's choice under that, and matches the 40G he gave on 2026-10-22. | A default below 40G while the cache drive holds it. The 90-minute floor of the row above is unchanged. | plan/records/ruling-build-load-on-the-shared-machine.md | 2026-12-21 |
