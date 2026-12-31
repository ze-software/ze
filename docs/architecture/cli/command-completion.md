# Plugin Commands in Interactive Completion

The interactive completion tree was built from YANG only. The commands that
plugins register through the plugin `CommandRegistry` worked when typed and were
invisible to Tab. The registry already carried `Hidden` and `Complete()`. The
gap was that the interactive tree never consulted it.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A keyed `\| limit` key that declares a value check completes its value from that declaration: the check is the type of the command's key (`docs/architecture/api/commands.md`, the row on per-command `\| limit` key types), and Tab in the value position offers the values that type accepts, enumerated from the registry its check reads and filtered by the typed prefix (`show bgp \| limit family ipv4<TAB>` offers the registered `ipv4/*` families). The BGP address family, the type of the `family` key of `show bgp` and `show bgp rib`, enumerates the registered families. A key that declares no value check, or whose type no registry enumerates (an IP prefix, an AS number), offers nothing there. Asked whether `show bgp \| limit family ipv4` should newly read as `ipv4/unicast`, Thomas answered (voice-transcribed): "Keep it refused as long as the tab completion offers the autocomplete for the family". Completion of the other types from their registries follows from the per-command key types; it is not part of his answer | A hardcoded value list, or a command name, in the completer; one completion path for a compiled-in owner's key (`command.PipeFilter`) and another for an external plugin's (`rpc.PipeDecl.KeyValues`); offering a value the key's type refuses (`ipv4` for the `family` key of `show bgp`); a type whose enumeration reads another registry than its check; a key whose type is the BGP address family whose value Tab does not complete | plan/records/ruling-cli-structured-tree-and-pipes.md | 2026-12-10 |

## The producers

Every producer asks one predicate what its surface owes a command:
`command.AnswerSurface` answers must offer, must not offer, or offer with a
qualifier (streaming on SSH, the browser CLI, `ze cli` and the shell for a monitor command;
TUI-only for a view its registration declares so), with the reason, from the
registration kind alone (builtin, local, local-data, plugin, view, hidden,
streaming). A producer that feeds one list to every daemon surface asks
`command.ListedOnDaemonSurfaces`. The parity check
`TestEveryCommandOnEverySurface` (`cmd/ze/hub/surface_parity_test.go`) asks
every producer below for its list and compares it with the predicate.

| Surface | Producer | How it stays live |
|---------|----------|-------------------|
| registry rows | `system command list` (`commandRows`) answers one row for every builtin and every registered plugin command, each with its node's two texts and its `hidden` flag (`ze:hidden` on the node or an ancestor); the registry's `Complete()` offers the plugin commands that are not hidden | read under the registry's lock when the answer is written, so a plugin that registers or goes away changes the next answer |
| argument copy | `WithArgCompletion` copies the nodes of the paths that complete arguments (`OverlayCommandPaths`) and hangs one request's argument producers on the copy. The copy carries the base node's own texts and adds no node | the base tree is never written; a path the tree does not hold, such as a streaming-only command a one-shot surface removed, adds nothing |
| injection | `MergeCommandPaths` splits each command name on spaces and inserts tree nodes, for the attached console's tree, which lacks the nodes of an external plugin's modules | preserves existing dispatch and argument metadata, writes a text only on a leaf it creates or one whose field is empty, and marks every merged leaf as a command. The texts are those of the daemon's `system command list` rows, which the daemon read from the node |
| SSH, `ze ssh` | `pluginAwareCommandCompleter` reads the per-session YANG tree, less the streaming-only commands, with no registry entries | every completion and explanation reads the node's texts and `ze:hidden`; queries retain the authenticated session context and policy |
| `ze cli` (local-render) | `RemoteCompleter` reads a hash-indexed local `SchemaGetResponse` bundle (`$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz`) or compiled local YANG on `hello.schema-match` | static commands, pipes, `?` explanations, and YANG/shadow-config paths complete locally with zero round trips; `cmd.complete` runs only for dynamic runtime items |
| Web | `pluginAwareCommandCompleter` reads the shared YANG tree the same way for each `/cli/complete` request, in web-only mode too; the browser CLI offers registered streams | the shared YANG tree stays immutable; `WithArgCompletion` copies one snapshot of builtin/plugin paths before attaching caller-bound argument producers |
| Web admin | `adminCommandTrees` (`cmd/ze/hub/service_web.go`) answers the YANG tree with every streaming-only command removed (`streamingPathsOff`), and no registry entries | the shared YANG tree is never written; a plugin command is offered whether or not its plugin runs, and running it then answers the dispatcher's refusal naming the plugin and its fix (`docs/architecture/api/commands.md`, "Plugin Command Completion") |
| MCP, REST, gRPC | `buildCommandMeta` (`cmd/ze/hub/command_meta.go`) lists the dispatcher's commands (builtins and the local-data commands it serves) and the plugin commands `ListedOnDaemonSurfaces` lists, minus every streaming-only command (`streamingPathsOff`) | built from the live dispatcher on each list call |
| attached console (`ze start --cli`) | `BuildRuntimeTreeFromDispatch` (`internal/component/cli/client/main.go`): the daemon's `system command list`, plus every local-data command `AnswerSurface` offers on `SurfaceCLI` (offering the declared `DaemonPath` for offline-root registrations instead of the offline root) | built at attach; offline-root local-data paths are excluded because the console dispatches through the daemon |

<!-- source: internal/component/command/surface.go -- AnswerSurface, ListedOnDaemonSurfaces -->
<!-- source: internal/component/plugin/server/system.go -- commandRows -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Complete -->
<!-- source: internal/component/command/node.go -- OverlayCommandPaths -->
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- WithArgCompletion -->
<!-- source: cmd/ze/hub/web_completer.go -- pluginAwareCommandCompleter -->
<!-- source: cmd/ze/hub/service_web.go -- adminCommandTrees -->
<!-- source: cmd/ze/hub/streaming_surface.go -- streamingPathsOff -->
<!-- source: internal/component/command/node.go -- MergeCommandPaths -->
<!-- source: internal/component/cli/client/inject.go -- injectPluginCommands, the attached console's tree -->
<!-- source: internal/component/cli/schema_cache.go -- SchemaCache, ComputeSchemaBundleHash, LocalSchemaBundle -->
<!-- source: internal/component/cli/remote_completer.go -- RemoteCompleter, NewRemoteCompleter -->
<!-- source: internal/component/cli/client/main.go -- runLocalInteractiveSession, runSSHInteractiveSession, BuildRuntimeTreeFromDispatch, RunAttached -->
<!-- source: internal/component/cli/client/main.go -- applyCommandText, nodeAtPath -->

Interactive `ze ssh` (and plain OpenSSH) runs the model and its completer on
the daemon. Interactive `ze cli` and live stored `ze config edit` render
`cli.Model` locally over the `ze-cli` SSH subsystem (`localclient`), keeping
typing, scrolling, resize, static command/pipe/`?` completion, and static YANG
config completion offline: `hello` sends the client's canonical schema hash,
and on mismatch `SchemaCache` loads `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz`
(falling back to `$HOME/.cache/ze/schemas`, or keeping the fetched bundle in
memory when unwritable) before calling `schema.get` once and verifying its
SHA-256 digest. `RemoteCompleter` builds a local `*command.Node` tree and
`yangSchemaNodeJSON` config schema tree (combined with local shadow-tree lines)
and queries `cmd.complete` (bounded `2s` timeout, `3s` / 64-entry TTL cache)
only when completion reaches a dynamic runtime argument position. The attached
console of `ze start --cli` runs inside the daemon process and builds its tree
from the daemon's command list. `injectPluginCommands`
drops a command `ListedOnDaemonSurfaces` does not list (a hidden one) and hands
every other one to `MergeCommandPaths`. A command therefore enters the console's
tree as it enters the SSH and web trees. `BuildRuntimeTreeFromDispatch` then
merges local-data registrations according to `command.OffersCommand` for
`SurfaceCLI` (`mergeLocalDataCommands`): direct verb-first local-data commands
are merged at their own path, while offline-root registrations (`DaemonPath !=
""`) are offered at their declared daemon path because every line typed in the
attached console is dispatched by the daemon.

That answer carries visibility and both texts of every command. The `short-help`
key holds the summary, and `description` holds the explanation. `applyCommandText`
retains a row's `hidden` flag and fills empty text fields in one walk over
`nodeAtPath`. A hidden row hides an existing builtin from discovery while keeping
its typed path and existing schema visibility. A command the tree does not hold
reaches it through the merge above, with the same texts.
<!-- source: internal/component/cli/client/main.go -- applyCommandText, nodeAtPath -->

A plugin command can never overwrite a node's `WireMethod`, its summary, or
its long help. `MergeCommandPaths` writes each of the two help fields only on a
leaf it creates, or on one whose own copy of that field is empty, and
`OverlayCommandPaths` writes neither: a copied node keeps the base node's
texts. The completer
offers a node on name prefix, visibility and `backendAllowed`, and never
requires `WireMethod`, so a completion-only node surfaces. YANG `ze:hidden true`
hides a command or grouping and its descendants. Merges and overlays retain
this visibility; completion and explanations stop at a hidden ancestor. The
full path remains available for execution. A grouping that is no command of its
own and every child of which is hidden, at any depth, is left out the same way
(`Node.concealed`): it leads only to hidden commands, and the dispatcher
refuses it as an unknown command, so Tab never completes a word that Enter
refuses. A protocol provider's grouping is that case when the provider's
hidden command (`show <protocol> rib`) is all it holds.
<!-- source: internal/component/config/yang/command.go -- BuildCommandTree, inheritCommandHidden -->
<!-- source: internal/component/command/completer.go -- resolve, TreeCompleter.matchChildrenForBound -->
<!-- source: internal/component/command/help.go -- concealed -->
<!-- source: internal/component/command/node.go -- MergeCommandPaths, OverlayCommandPaths -->
<!-- source: internal/component/command/valuehints.go -- MergeYANGNodes, mergeChildren -->

The dispatcher binds the schema tree before plugin command registration. Each
registered command's hidden fact is the visibility of its schema path alone:
`ze:hidden` on its node or an ancestor, read through `HiddenAtPath`. Its two
help texts are that node's too, read through `FindNode`, and nothing the
plugin declared at Stage 1 is read. Builtin and local-data rows carry the same
fact, so help, completion and API metadata read the same visibility.
<!-- source: internal/component/plugin/dispatch/command.go -- LoadBuiltins, loadBuiltinsWithAliases -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Register -->
<!-- source: internal/component/plugin/dispatch/local_bridge.go -- loadLocalData -->
<!-- source: internal/component/plugin/server/system.go -- commandRows, handleSystemHelp, handleSystemCommandComplete -->

A `command.CommandEntry` carries both fields. `ShortHelp` is the one-line
summary and `Description` is the long explanation the command's own help page prints.
Each field carries what the command's node declares, and nothing is filled
from a plugin.
<!-- source: internal/component/command/node.go -- CommandEntry -->

### A command open to protocol providers

On a command whose owner opened it to protocol providers, Tab after a pipe
reads the operation set the line typed so far reads, the one answer the
partition reads (`docs/architecture/api/commands.md`, "Per-command
declarations"): the command's own keys and views with no provider selected,
those plus the selected provider's when the line selects one (`show rib bgp |
limit <TAB>` and `show rib | limit protocol bgp | limit <TAB>` alike), and in
the value position of `| limit family` only the selected provider's supported
families when it declares some. The completer reads the command part as a
run of the line reads it: the dispatcher's tail judgment (`CanonicalLine`)
rewrites the one word after the command into its stage first, so `show rib
isis | limit family <TAB>` completes as `show rib | limit protocol isis |
limit family <TAB>`. Read as typed, that word sits below the command, where
the child boundary `show rib` registers for `rpf` and `nexthop`
(`RegisterChildBoundary`) answers an empty floor, and Tab offered nothing.
A command part the judgment refuses completes as typed, and its run refuses
it. Tab offers a provider's key or view only on
a line that selects that provider, so it never offers one the partition would
refuse as another protocol's; a line the partition refuses as a whole (two
protocols, say) selects no provider and completes over the command's own set.
After the bare command, Tab offers its child commands,
its views and the values its default selector's kinds enumerate, the
protocols included. A command no owner opened completes as before.
<!-- source: internal/component/command/completer.go -- judgedCompletionLine, completionOperations, completePipeKeyValue, appendSelectorWords -->

### A command typed for one network instance

After a verb with a command in the tree of the session that answers in a network instance,
Tab offers `network`, then `instance`, then the names of the instances of the running configuration, `default`
included. After the name it offers only a word that leads to a command that answers in an
instance. It offers a protocol, typed as a word or after `| limit protocol`, only when its
provider does.

The names are the values of the argument of `show network instance`, asked as any other
live value, so each surface asks the daemon and the daemon authorizes the user for that
command. A user it refuses gets the refusal and no name. A process that has no daemon to
ask offers no name. The completer never offers the names its own process knows.

The arguments, the other operations after a pipe and the text of `?` are those of the bare
command. Live argument values are asked for the instance: the request to the plugin names
it. A builtin's `ArgCompleter` takes no instance, so it offers no value there.
<!-- source: internal/component/command/instance_completion.go -- instanceCandidates, instanceNames, completeInInstanceAnswer, stageInInstance -->
<!-- source: internal/plugins/networkinstance/register.go -- completeInstanceName -->
<!-- source: internal/component/command/completer.go -- TreeCompleter.CompleteChecked, completeWordsAnswer, TreeCompleter.Explain -->
<!-- source: internal/component/plugin/server/system.go -- handleArgComplete -->
<!-- test: internal/component/command/instance_line_test.go TestCompletionAfterInstance -->
<!-- test: internal/component/plugin/server/instance_command_test.go TestInstanceNamesNeedTheRightToListThem -->

## What Tab and `?` reveal

The browser's authenticated `/cli/complete` endpoint uses the same command
completer for candidates and long explanations. Ordinary requests return the
candidate array. Adding `explain=true` returns an object with `explanation` and
`found`, for the complete `input` in the submitted `mode` and `path`. Operational
input is explained directly; config-mode `run` (including `top run`) explains
the operational tail. Config paths do not invent an operational explanation.
`found=false` distinguishes an undeclared explanation from declared text.

CLI and web completion use `LineBehindTop` to remove repeated leading `top`
words in configuration mode. Configuration paths then complete from the root.
The remaining input keeps quotes, empty arguments, incomplete values and trailing
spaces, so live argument completion receives the same values as ordinary `run`.
The request retains its authenticated caller, authorization policy and context.
<!-- source: internal/component/cli/model_commands.go -- LineBehindTop -->
<!-- source: internal/component/web/cli.go -- completeCLIInput, explainCLIInput -->

Interactive lifecycle aliases are also shared through
`contract.LifecycleCommand`: exact bare `stop` maps to `request shutdown` and
`restart` to `request restart`. The helper consumes no arguments or whitespace
and grants no permission. An interactive surface confirms before sending the returned
canonical command through its authenticated dispatcher; daemon execution and
response-completion remain with the registered command owner.

<!-- source: internal/component/cli/contract/lifecycle.go -- LifecycleCommand -->

Operational mode keeps a registered command operational even when its verb is
also an editor command. The dispatcher supplies `RecognizesCommand`, which
resolves builtin, subsystem and plugin registrations without running a handler
or granting authorization. `ShouldEnterConfigMode` retains automatic config
entry for editor inputs that do not resolve operationally. Enter, completion,
web mutation authorization and stream selection use that same decision.

Recognition requires closed quotes in the command portion. The shared scanner
still retains an open quote for completion while the operator is typing; an
unquoted pipe separates rendering input before this recognition check. A
subsystem's configured command list is copied for pre-registration, then
replaced by its actual Stage-1 declaration. Subsystem dispatch and recognition
match complete command words, so an argument separator cannot be confused with
a longer final word.

Executing input uses `ScanExecution`, which refuses an open quote with its
opening column before a local producer, dispatcher handler or monitor runs.
Completion remains on `ScanInvocation`: incomplete values are expected while
typing, so this execution check does not remove partial tokens from Tab or `?`.
<!-- source: internal/component/command/invocation_scan.go -- ScanInvocation, ScanExecution -->

After a pipe, Tab offers the command's `pipe-operations` list (`PipeOperationsForCommand`), ordered into four functional groups:

1. Command views and branches (`PipeGroupView`): command-owned views and aliases first, then generic `status`, `summary`, `get`, `depth`, and `recursive`.
2. Filters and search (`PipeGroupFilter`): `limit` when declared, then generic `where`, `match`, `exclude`, `first`, `last`, and `count`.
3. Shaping, orientation, and delivery (`PipeGroupShape`): `select`, `hide`, `fill`, `sort`, `resolve`, `origin`, `transpose`, `vertical`, `wide`, `no-more`, `save`, and `log`.
4. Output formats (`PipeGroupFormat`): `text`, `table`, `json`, `yaml`, `ndjson`, and `raw`.

Within each group, suggestions stay sorted alphabetically, and `cli.Completion.Group` carries the group tag forward.
Each candidate shows the description from `PipeOperationsForCommand`, so an override displays the command's own description and unsupported operators are omitted.

Once the command has stopped taking its own operations, Tab offers only what the pipe partition accepts there. The partition stops at the first view that replaces the command's answer (`| status`, `| summary`, `| count`, or an own-named operation marked `ReplacesAnswer`) and at the first operation it does not hand the command, and refuses every operation of the command's own name typed after that point with the reordered line (`docs/architecture/api/commands.md`, the row on `| limit` as pre-processing). So `show rib bgp | status | <TAB>` offers `where`, `count`, the other catalog operations and the formats, and no `limit`, `received` or second own-named view; `show rib bgp | status | limit <TAB>` offers no key. The completer does not restate that rule: `lateOperationJudge` appends each candidate to the stages typed before the one being typed and asks the partition whether it refuses it there, so Tab and a run of the line cannot disagree.

Argument completion after a pipe operator adapts to the operator:

- `| select` and `| hide` offer declared column names from `DeclaredColumnsForCommand`, skipping fields already named in that stage.
- `| get` offers declared field names on the first argument.
- `| where` offers declared field names on the first argument and the eight comparison operators (`=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`) on the second argument.
- `| sort` offers declared field names on the first argument and `asc` or `desc` on the second argument.
- `| limit` (and any keyed command-owned pipe declaring `PipeFilter.Keys`) offers the registered key names on the first argument. In the value position after the key it offers the values the key's value kind enumerates (`ValueKind.Enumerate`), sorted and filtered by the typed prefix: the kind is the one source, named on a compiled-in `PipeFilter.KeyKinds` entry or a plugin's `rpc.PipeDecl.KeyValues`, both read through the pipe-filter registry, so the completer holds no value list. A key whose kind is judged by form (an IP prefix, an AS number), or that names no registered kind, offers nothing there, and nothing is offered past the value. No positional family hint survives beside it: `show rib bgp <TAB>` offers no family, and `ze completion families` (`--family <TAB>`) writes `family.RegisteredFamilyNames`, sorted, with no description.

A value kind enumerates in the process that runs the completer. SSH (`ze ssh`),
the web and the attached console all complete inside the daemon, so a kind whose
values are the daemon's own (the routing tables, a plugin's address families) is
offered from the live registry with no query. `show rib | limit table-id <TAB>`
therefore offers the main table, every table that holds or held a route, and
every configured one. `ze config edit -f <file>` is an exception that runs its
editor in the client, so a value there comes from the client's registries, while
Enter runs the command in the daemon. In local-render `ze cli`, static value
kinds resolve locally from the cached/local schema bundle while daemon-state
runtime values fall back to `cmd.complete`.
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: internal/component/config/cli/cmd_edit.go -- runEditor, buildEditorCommandTree, wireSSHCommandExecutor -->
<!-- source: internal/component/sysrib/register_route_value_kinds.go -- routingTableIDs -->

The command part is read by `ReadCommandPart`, and the stage being typed starts after the last pipe that `scanChain` reads as a separator.
A bar inside a quoted value (`| match "a|b`) therefore stays inside its stage rather than starting a new one.
<!-- source: internal/component/command/pipe_catalog.go -- PipeCompletionGroup -->
<!-- source: internal/component/command/completer.go -- pipeCompletionGroupForEntry, completePipeForCommand, completePipeArg, completePipeKeys, completePipeKeyValue, completeCommandFields, completeWhereArg, completeSortArg, typedPipeStage -->
<!-- source: internal/component/command/pipe_partition.go -- lateOperationJudge, partitionPipeChainWith -->
<!-- source: internal/component/cli/completer_command.go -- Completion -->

The local `set cli format` preference is offered only in the session's current
operational mode. Browser completion preserves that distinction even when an
operational prefix selects schema completion. An explicit config-mode `set`
therefore remains a sole command candidate, allowing `?` to reveal the schema
children at the current edit path.

<!-- source: internal/component/plugin/dispatch/command.go -- RecognizesCommand -->
<!-- source: internal/component/cli/model_mode.go -- ShouldEnterConfigMode -->
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- WithArgCompletion, WireArgCompletion -->
<!-- source: internal/component/web/cli.go -- HandleCLICompleteWithCommandCompleter -->

Tab and `?` drive one state machine with three levels. The level is derived from the
fields that own each screen region. It is never stored.

| Level | On the screen | The field that owns it |
|-------|---------------|------------------------|
| nothing | the plain prompt | neither field is set |
| candidates | the completion menu, and the selected candidate's summary on message line 2 | `showDropdown` |
| explanation | the command's long explanation, in its own region | `explanation`, which holds the text |

`revealLevel` reads those two fields, so the level and the screen cannot
disagree. `View` tests the explanation before the menu, in the order
`revealLevel` ranks them. The box an operator asked for is the box they see.
`?` reveals an explanation with the menu open, and the menu waits under it. One
Escape takes off the explanation, and the candidate list is on the screen again.

Tab advances the level. With something left to complete it completes, as it
always did, with one exception: when a single schema suggestion carrying a
per-value comment (`Completion.Suggested` with a non-empty `ShortHelp`, from
`yang.RegisterSuggestion`) remains, the first Tab opens the candidate menu so
the operator sees the comment before the next Tab or Enter writes the value.
Command words and candidates with no per-value comment still complete at once
on the first Tab. The web command bar and web terminal apply the same rule from
the `suggested` field of `/cli/complete`. `updateCompletions` hides the menu
whenever one candidate or none is left, which is the state that exhausts Tab.
Tab then calls `revealExplanation`, which asks the command completer for the
long explanation the typed command declares. A second Tab reveals the same
text, so the level stops at two.

PgUp and PgDn page through a revealed explanation. The box shows the available
keys and current row range when the text needs more than one page. Page keys
leave the prompt, candidate selection and underlying output viewport alone.
They clamp at the beginning and end; reopening an explanation, explaining a
different candidate or dismissing the reveal resets its position. Page size and
offset clamping use the current terminal frame, including after a resize. The
4096-byte declaration allowance stays unchanged, and every wrapped row remains
reachable on an 80x24 terminal.
<!-- source: internal/component/cli/model_explanation.go -- explanationPage, scrollExplanation -->
<!-- source: internal/component/cli/model_render.go -- renderExplanationBox, screenHeight -->

The input width follows the current rendered prompt, including after entering a
configuration context without resizing the terminal. `fitPromptInput` reserves
the prompt and textinput's extra cursor cell, then reflows its horizontal window
without changing the input or cursor position. Resize, ordinary key handling and
the composed view share this sizing producer; navigation handlers carry no
separate width calculation.
<!-- source: internal/component/cli/model_input.go -- fitPromptInput -->

The bracketed context label is assembled separately from the full prompt, so
formatting it preserves the `ze` prefix, context styling and final `# ` marker.
Input sizing measures that complete styled prompt.
<!-- source: internal/component/cli/model_render.go -- buildPrompt -->

`?` explains the CANDIDATE, so an operator reads what a name does before they
take it. With the menu open it explains the selected candidate, and with the
menu closed it explains the one match ghost text offers. With neither it falls
through to Tab. `selectedCandidate` answers which of the three states the
operator is in.

A candidate is not the typed text: the operator has typed a prefix and
highlighted a name. `revealCandidateExplanation` asks `completedInput` for the
text the candidate would produce, which is the same function `applyCompletion`
writes into the prompt. A trailing word with no space after it is REPLACED by
the candidate, and otherwise the candidate is appended. One function declares
that rule, so the explanation describes the command the candidate completes.

Both keys read `commandCompleterInput`, which is the same text
`updateCompletions` gives `Complete`. In config mode that is the text after the
`run ` prefix, and in operational mode it is the whole input. One function
answers for all of them, so an explanation always describes the command the menu
was completing. `revealExplanationOf` takes the subject text from its caller and
puts the explanation on the screen.

Nothing is invented. `Explain` answers false for an input that names no command,
and for a command that declares no long explanation. The level then stays where
it is, and message line 2 reads `<command>: no explanation is declared`. Silence
would leave the operator unable to tell an undeclared explanation from a dead
key.

Terminal arguments retain a completed command's explanation. A described
grouping node does not claim an arbitrary argument tail. An open quote or an
invalid escape has no explanation.
<!-- source: internal/component/command/completer.go -- TreeCompleter.Explain -->

Every key that ends a reveal calls `dismissReveal`, which clears the hint and the
explanation in one place. The table below says what each key does at each level.

| Key | At the menu | At the explanation |
|-----|-------------|--------------------|
| Escape | closes the menu, and the summary goes with it | takes off the explanation alone, and a menu under it stays open |
| a text rune | dismisses the reveal, and the rune reaches the input | the same |
| Backspace | dismisses the reveal, and the deletion reaches the input | the same |
| Enter | accepts the highlighted candidate | dismisses the reveal, then runs the command as typed |
| Ctrl-C | dismisses the reveal, closes the menu, and clears the input line without quitting | the same |
| Ctrl-D | on an empty input, closes the menu and acts like `exit`; with text, deletes the character forward | on an empty input, dismisses the reveal and acts like `exit`; with text, dismisses the reveal and deletes forward |
| an arrow key | moves the selection, and the summary follows it | recalls a command, and the reveal goes with the input it replaced |
| PgUp / PgDn | leaves candidate selection unchanged | scrolls the explanation one visible page without dismissing it |

Escape descends one level for each press. `handleKeyMsg` tests the level before
the arm that clears the whole input. So the words the operator typed to reach an
explanation stay in the prompt. A second Escape then clears the prompt, as it
always did.

At the menu, Enter is the only key that accepts the highlighted candidate,
because Tab cycles the selection. Enter runs the command on the press after
that one, and what it runs is the input the menu completed.

`?` is bound to help, as Tab is. It reveals rather than dismisses, and it does
not reach the input, except inside a double-quoted value. When the input before
the cursor holds an open quote under the shared operational scanner, `?` is a character of the value and is
inserted like any other rune. Only the text before the cursor counts, because
that is where the character lands. An escaped literal quote (`\"`) inside a
double-quoted value leaves that value open; its final unescaped quote closes
it. Quoted backslashes and control spacing use the operational invocation
escapes; unquoted backslashes remain refused. A bracketed paste
never reaches the key handler, so a pasted `?` arrives whether quoted or not.
The scanner retains `""` as an empty token and preserves spaces inside quotes,
so completion can distinguish an empty argument from an absent argument.
<!-- source: internal/component/cli/model_commands.go -- quoteOpen -->
<!-- source: internal/component/command/invocation_scan.go -- ScanInvocation -->

`?` writes nothing on message line 2 while an explanation is declared.
`warningText` already reads the selected candidate's summary there, so a hint
of its own would be a second copy of that sentence.
<!-- source: internal/component/cli/model_keys.go -- handleKeyMsg, cursorInQuote -->
<!-- source: internal/component/cli/model_commands.go -- quoteOpen, tokenizeCommand -->

The explanation region is bounded at the render boundary, not at the
declaration. `renderExplanationBox` draws one page of the text wrapped at the box
width, and says `... more` when later rows remain. Wrapping reads at most the
sanitized input's byte count into rows, while the drawn page stays inside the
terminal frame. `sanitizeForDisplay` removes terminal escape sequences and
replaces unsafe controls. A plugin declares this text, so these bounds hold
whatever route supplied the declaration.

<!-- source: internal/component/cli/model_help_level.go -- revealLevel, dismissReveal -->
<!-- source: internal/component/cli/model_keys.go -- handleKeyMsg, handleTab, revealExplanation, selectedCandidate, revealCandidateExplanation, revealExplanationOf -->
<!-- source: internal/component/cli/model.go -- commandCompleterInput, updateCompletions, applyCompletion, completedInput -->
<!-- source: internal/component/cli/model_render.go -- View, renderExplanationBox, wrapForBox -->
<!-- source: internal/component/command/completer.go -- TreeCompleter.Explain -->

A value leaf is offered by its keyword, except when the keyword repeats the
command's own last path word. The dispatcher binds the word typed after that
path word to the leaf of the same name, so after `clear interface name `
Tab offers the interface names and never a second `name`. Offering it built
`clear interface name name`, which ran with the keyword as the interface name.
A flag and a positional-only leaf are not bound by the path word, and keep
their keyword.
<!-- source: internal/component/command/completer.go -- TreeCompleter.matchChildrenForBound, valueFollowsPathWord -->
<!-- source: internal/component/command/invocation_match.go -- MatchInvocationPath -->

## Why web sources at request time

`runYANGConfig` waits for plugin startup before `buildServices` constructs and
binds the optional looking-glass, web, and MCP management services.
`signalStartupComplete` freezes the dispatcher command registry before
`WaitForStartupComplete` returns. The MCP `tools/list` endpoint therefore cannot <!-- doc-links: ignore (JSON-RPC method name, not a repository path) -->
answer before the initial registry freeze.

The YANG tree already holds every plugin command's node, and the node holds
the command's only help texts and its hidden flag, so neither web nor SSH
reads help from the registry. What web reads per request is the argument
producers `WithArgCompletion` hangs on a request-owned copy, bound to the
caller of that request. SSH reads its per-session YANG tree the same way.

The attached console of `ze start --cli` builds its tree once, when `runYANGConfig`
attaches it. The operator detaches and attaches again to see the commands of a
plugin a later reload added.

<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/component/cli/client/main.go -- newAttachedModel -->
<!-- source: internal/component/plugin/server/startup.go -- signalStartupComplete, WaitForStartupComplete -->

## The three completion paths are distinct

1. The interactive SSH and web tree. This is the path plugin commands were
   missing from.
2. `ze completion words`. A standalone CLI process with no daemon. It stays
   YANG-only and cannot see live plugin commands.
3. The daemon's `system command complete` RPC. It completes plugin commands
   through `Registry().Complete()`, and with `args "<cmd>"` it answers the
   values a command's argument may take now. A builtin whose argument names
   something only the running daemon knows declares an `ArgCompleter` in the
   `Complete` field of its `RPCRegistration`, beside its handler
   (`request plugin restart` offers every configured plugin, saying which
   run). A plugin's daemon-side forwarder declares one the same way:
   `update irr as-set` and `clear irr as-set` offer the AS-SETs the irr
   owner's store keys hold, read in the daemon, so the answer does not depend
   on the owner's process (`docs/architecture/irr-owner.md`, "Completion").
   `handleArgComplete` asks that completer first and falls back to a
   `Completable` plugin command's own process. `args "<cmd>"` with no partial
   lists every candidate, and `system command list` marks each such command
   `completable`. The interactive trees use it through the shared
   `command.ArgumentSuggestions` query writer and response decoder. SSH binds
   its session context, authenticated identity and accepted authorizer; web
   binds those values for each request. `Server.WithArgCompletion` copies the
   current completable paths before wiring their argument hints. Completed
   arguments and the current partial retain operational quoting, including an
   explicitly empty partial. The target command is authorized before its
   argument producer runs, and plugin RPC deadlines derive from the caller's
   context. Query, authorization and cancellation failures remain errors:
   browser completion refuses the request and the terminal shows the reason.
   Static `ValueHints` and live argument hints may coexist: static candidates
   win duplicate names on the first argument; subsequent arguments use the
   argument-aware producer. Long explanations consume terminal arguments only
   after a command node, never after an arbitrary described grouping node.
   Shell completion (path 2) has no daemon and offers no such values.
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- ArgCompleter, BuiltinArgCompletions, WireArgCompletion -->
<!-- source: internal/component/plugin/server/system.go -- handleSystemCommandComplete, handleArgComplete, commandRows -->
<!-- source: internal/component/plugin/server/register_plugin_restart.go -- completePluginRestart -->
<!-- source: internal/plugins/irr/register_commands.go -- completeASSetArgument -->
<!-- source: cmd/ze/hub/session_factory.go -- buildSessionModelFactory -->
<!-- source: internal/component/cli/client/inject.go -- wireDaemonArgCompletion -->
<!-- source: internal/component/command/arg_completion.go -- ArgumentSuggestions -->

A builtin `ArgCompleter` receives the completed argument values after the
existing authorization check. It chooses values for the next argument
position. The current partial stays separate and the shared dispatcher filters
the returned candidates by that prefix. The producer must not change or retain
the completed-value slice. Single-value commands return no candidates after
their value is complete. The completion wire format and caller context stay
the same.

Builtins that need the caller's identity, path-value bindings, inner command
line, or error propagation declare a `ContextArgCompleter` (`CompleteWithContext`)
receiving an `ArgCompletionRequest` alongside a copied `CommandContext` carrying
extracted `Selectors`. A node awaiting a value typed inside a command path
reads `PathValueArg` using the same definition source as dispatch
(`argDefSource`), skips commands declaring `ze:inherit "none"`, and serves
`PathValueHints` alongside matching child commands before a value is typed; `HintProducer`
unifies `ArgumentHints` and `PathValueHints` around a single `HintRequest`
carrying the typed path, instance, completed words, and partial. Builtin
registrations may also declare `CompleteOnRequest`, `ArgumentCommandLine`
(requiring a `ze:rest-of-line` leaf), and `CompletePathValues`. In
`handleArgComplete`, command names carrying path values are parsed with
`ScanExecution`, validated through `ValidateArgString`, authorized as typed
with inner words expanded when `ArgumentCommandLine` is set, and path-value
candidates are filtered locally through `aaa.AuthorizeLocalScope` with zero
remote TACACS+ or RADIUS calls (failing closed when the authorizer cannot
project local scope, and allowing all when none is installed).
<!-- source: internal/component/command/node.go -- Node, HintRequest, HintProducer -->
<!-- source: internal/component/command/invocation_match.go -- PathValueArg -->
<!-- source: internal/component/command/completer.go -- TreeCompleter.resolve -->
<!-- source: internal/component/plugin/dispatch/arg_completion.go -- ArgCompleter, ContextArgCompleter, ArgCompletionRequest, BuiltinArgCompletions, WireArgCompletion, MatchPathValueCompletionTargets -->
<!-- source: internal/component/plugin/server/system.go -- handleArgComplete -->

### On-request and command-line argument completion

Commands whose live suggestions cross a slow boundary (such as a fleet relay) or
whose trailing argument carries an inner command line mark their schema node
with `CompleteOnRequest`, `ArgumentCommandLine`, and ancestor
`PathValueHints[leaf].CompleteOnRequest`. The daemon publishes the matching
YANG metadata (`complete-on-request`, `argument-command-line`,
`complete-path-values`) in `system command list`, and `wireDaemonArgCompletion`
wires those hints on the CLI client tree over a definitionless command tree by
scanning `PathValueAnchorIndex` across ancestor tokens.

Because typing each keystroke must not flood remote targets,
`TreeCompleter.CompleteTypingAnswer` returns `CompletionAnswer{Pending: true}`
without calling an on-request producer, while `CompleteCheckedAnswer`
(`CompleteTypingResult` vs `CompleteCheckedResult` on `CheckedCommandCompleter`)
executes it when the operator explicitly asks (for example via `Tab`). Once an
argument is marked `ArgumentCommandLine`:

- `commandLineWordAndTail` extracts only the inner partial word (respecting
  inner quotes and `typedPipeStage` pipes) so `TailBytes` replaces only that
  inner word while leaving completed outer prefix and inner tokens intact, and
  completion stops once a closing outer quote completes the argument.
- `CommandLineInsertText` computes two-level insertion text into
  `Suggestion.InsertText`: `WriteInvocationValue` formats the candidate once for
  the inner line, then either backslash-escapes `"` and `\` inside an open outer
  quote or calls `WriteInvocationValue` a second time on an unquoted outer line
  whenever inner quoting changed the word.
- `GhostTextFromAnswer` displays single-candidate ghost text only when the
  candidate shares an unescaped raw prefix, and suppresses multi-candidate
  common-prefix ghost text whenever any candidate requires escaping.
- Static child keyword fallback is suppressed inside the inner command line, and
  `TreeCompleter.Explain` returns no schema description once any inner word has
  been typed.

In the CLI TUI (`Model`), typing runs `updateCompletions`, whereas `Tab` invokes
`updateCompletionsOnRequest` only when no dropdown is open or `completionPending`
is true. Pressing `Tab` cycles an already-open dropdown without re-querying,
filters retained candidates in place when applying a multi-match common prefix
(or opens the dropdown instead of partial insertion if escaping applies), applies
`completionTail` + `InsertText` + trailing space keeping open outer quotes open,
displays request errors on one status row via `oneRow` without falling through to
`revealExplanation` (clearing on the next key), and treats `?` inside an open
quote as a literal character rather than inline help.
<!-- source: internal/component/command/command_line_completion.go -- CompletionAnswer, PathValueAnchorIndex, CommandLineInsertText, GhostTextFromAnswer -->
<!-- source: internal/component/command/completer.go -- Suggestion, TreeCompleter.CompleteCheckedAnswer, TreeCompleter.CompleteTypingAnswer, TreeCompleter.Explain -->
<!-- source: internal/component/command/instance_completion.go -- completeInInstanceAnswer -->
<!-- source: internal/component/cli/contract/contract.go -- Completion, CompletionResult, CheckedCommandCompleter -->
<!-- source: internal/component/cli/completer_command.go -- CommandGhostTextResult -->
<!-- source: internal/component/cli/remote_completer.go -- remoteCompleter.CompleteCheckedResult, remoteCompleter.CompleteTypingResult -->
<!-- source: internal/component/cli/model.go -- Model.applyCompletion, Model.completeOperational, Model.updateCompletionsOnRequest -->
<!-- source: internal/component/cli/model_keys.go -- Model.handleTab, Model.handleKeyMsg -->
<!-- source: internal/component/config/yang/coreyang/ze-types.yang -- complete-on-request, argument-command-line, complete-path-values -->
<!-- source: internal/component/plugin/dispatch/command_registry.go -- Completion -->
<!-- source: internal/component/plugin/dispatch/command.go -- DiscoveredCommands -->
<!-- source: internal/component/cli/client/inject.go -- wireDaemonArgCompletion -->
<!-- source: cmd/ze/hub/web_completer.go -- pluginAwareCommandCompleter.CompleteCheckedResult -->

The shell scripts `ze completion <shell>` generates use path 2 for the second
word of every registered root. A root's second words are the verbs its `Subs`
hint names: the first word of each comma-separated item, when that word is
spelled like a verb, so a placeholder (`<plugin-name>`), a flag (`-c`) or a
number is never offered. bash and zsh reach them through a default case arm
that asks `ze completion words` with the completed arguments at tab time, fish
through one rule per root with verbs, and nushell through its one completer for
every argument. A new root completes its verbs with no edit to any generator.
A few roots keep a
hand-written arm for what the registry does not hold: file names after
`config`, `exabgp` and `signal`, module names after `schema show`, plugin names
after `plugin`, and the descriptions of their verbs.
<!-- source: internal/plugins/completion/words.go -- rootSubVerbs, rootCommandTree -->

A command verb (`show`, `set`, `clear`, `request` and the rest of
`command.Verbs`) completes the same way: `ze completion words <verb> [path...]`
walks the command tree rooted at that verb, so `ze clear <TAB>` offers what
`ze clear` can run. A root registered under a verb's spelling (`resolve`) keeps
the word, as it does in dispatch.
bash, zsh and nushell reach a typed verb through the same default arm as a
root. fish has a rule for `show` only, and no script offers a verb other than
`show` as a first word.

The fish script reads the command line with `commandline -opc` in every
helper: the completed tokens of the current process, unquoted and unescaped,
with empty tokens kept. fish 3.x and 4.x both accept `-o`; fish 4.0 deprecated
it in favor of `-x` (`--tokens-expanded`) but did not remove it, and `-x` does
not exist before 4.0, so a script using it fails on every completion under
fish 3.7.
<!-- source: internal/plugins/completion/words.go -- completionTree -->
<!-- source: internal/plugins/completion/root_commands.go -- shellRootCommands -->
<!-- source: internal/plugins/completion/root_commands.go -- shellRootsWithSubVerbs, fishRootSubVerbLines -->
<!-- source: internal/plugins/completion/bash.go -- bashScript -->
<!-- source: internal/plugins/completion/zsh.go -- zshScript -->
<!-- source: internal/plugins/completion/fish.go -- fishScript -->

Offline flag completion reads each command's registered `ValueHint`. A text
value produces no candidates while the operator types it. After a completed
value, flag and command completion resume at the command path. The same parser
removes separate and equals-form flag values for both completion queries.
<!-- source: internal/plugins/completion/flags.go -- flagContext, flagValue, writeFlags -->
<!-- source: internal/plugins/completion/words.go -- completionTree -->

## Interactive output retention

Both editor-backed and command-only models own the same bounded display
scrollback. `outputBuffer` retains at most 512 KiB of source bytes in a lazy
session-owned ring. An overflowing append evicts the oldest text and reserves
space for one `[earlier output omitted]` notice. Its immutable `String` snapshot
uses the existing terminal sanitizer and bounds the resulting display text to
the same allowance, since replacing a control byte can expand it. Eviction
preserves UTF-8 boundaries. The viewport can sanitize that projection again
without changing it. `Reset` clears the text and notice while retaining only the
bounded allocation for reuse.

Monitor events, command answers, command echoes and ping/traceroute log views
write this display owner. Raw stream, download and pipe-save producers retain
their own output and never read the scrollback. The ring has no worker or lock;
the model update loop owns its mutation, and model copies share its pointer.
<!-- source: internal/component/cli/model_output.go -- outputBuffer, WriteString, String, Reset -->
<!-- source: internal/component/cli/model.go -- NewModel, NewCommandModel, handleCommandResult -->
