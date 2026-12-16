# Spec: show-rib-1-command-providers

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | - (runs first, alone: `spec-show-rib-2-plugin-declaration` depends on this child's registry, its validator and its canonical line). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 4/4 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-16 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 1 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child builds, in the shared command infrastructure, what lets one command answer for many protocols without naming any: the protocol provider registry (a provider is registered by the plugin that owns the protocol, keyed by `(command, protocol)`, umbrella D-2), its collision refusals, the merging of the selected provider's `| limit` keys and views into the pipe-chain partition when `| limit protocol <p>` selects it (and the refusal of a key or view of a protocol the line did not select, naming its owner), the narrowing of `| limit family` to the provider's supported families (D-4), Tab completion and `show command help` over the merged set, and the leftover-word refusal that reads a REGISTERED ordered redirect rather than deriving a key itself (child 3's C-3, decided by the main session 2026-12-15). It also owes child 2 what child 2's D-4, D-8 and D-11 rest on: the canonical line `readDispatchLine` answers (and so `CanonicalLine`) puts the `| limit protocol <p>` stage first among the stages on a command open to providers, so an authorization entry written on `show rib | limit protocol <p>` matches whatever order the operator typed the `| limit` stages in; one exported validator of a provider declaration, which the in-tree registration and child 2's Stage 1 entry both call, so a compiled-in and an external plugin pass the same checks, with its redirect-shape check exported on its own for a command's redirect; and an owner-keyed command redirect, recorded by `RegisterPluginCommandDeclarations` and withdrawn by `UnregisterPluginCommandDeclarations`. A word after `show rib <p>` naming a provider's view is refused with the one fix `show rib <p> | <view>`, never run (the 2026-12-09 rows), and every refusal it words keeps the one fix line of the operator error. It registers no provider and opens no command: `sysrib` opens `show rib` (child 3), and each protocol registers its provider (children 4 to 9); its Stage 1 twin and the dispatcher's forwarding are child 2's. It converts, in the same work, the one user of what it replaces: the BGP leftover-word classifier `ribWordBelongs`, read today through the `Belongs` of the `ip-prefix-fragment` kind, becomes BGP's registered redirect for `show bgp rib`, with its order unchanged, and converts that classifier's direct test (`ai/META-DECISIONS.md`, "Ze is pre-release": a change converts every user of what it changes in the same work). Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): no retired-spelling refusal and no widened hiding-word warning are built here. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: a command path names the subject and stops; scope, presentation and format are pipe operations (2026-08-21).
  -> Decision: one word after a command is judged as child command, then declared view, then default selector (2026-12-09, 2026-12-12).
  -> Decision: `| limit` is pre-processing before any answer-replacing view, and `| where` is post-processing (2026-12-12).
  -> Constraint: every `| limit` key declares its value kind; a refused value gets a problem, a why and a fix (2026-12-10).
  -> Constraint: a pipe operation works on the answer of the command before it (2026-11-30); the provider hand-off departs from it, and this child edits the row.
- [ ] `docs/architecture/cli/command-completion.md` - "Design decisions".
  -> Constraint: a keyed `| limit` key completes its value from its declared kind, and a kind no registry enumerates offers nothing (2026-12-10).
- [ ] `docs/architecture/cli/error-surface.md` - "The operator error".
  -> Constraint: a refusal is one `opererr.Error` whose fix is the command alone, on the last line; several candidate lines go in the why, under one fix (C-2).
- [ ] `ai/doors/system.md`.
  -> Constraint: a compile tag is a boundary; `command` is always-on and names no protocol, reaching each only through a registry the protocol fills from its own `init()` ("The core knows nothing, and everything registers").
  -> Constraint: code that only works internal is broken; a provider declaration is a pure value, so the same declaration reaches the engine from an external plugin (child 2) ("A plugin can run in another process").
- [ ] `internal/component/command/README.md`.
  -> Constraint: the command package stays owner-agnostic and holds no protocol- or plugin-specific command or help text.

**Key insights:**
- The partition, the value judgment of a `| limit` key, the completer and `show command help` each read one command's operation set by its path (`lookupPipeFilters`, `limitKeyKinds`, `JudgeKeyValue`, `PipeOperationsForCommand`). A provider adds to that set only on a line that selects it, so the merge has to be one answer keyed by `(command, selected protocol)` that every one of those readers takes, or they disagree about what the line may hold.
- The leftover-word fix of `SelectByFirstAccepting` today asks the first choice kind's `Belongs`. Its only user is `show bgp rib`, whose `ip-prefix-fragment` kind carries `ribWordBelongs`. When child 3 moves that kind into `sysrib`, a kind can no longer carry BGP's order (I-1), so the order has to be registered by the command's owner, and on `show rib` by each provider.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/command/command_scope.go` - `SelectorChoice{Key, Kind}`; `SelectByFirstAccepting` keeps the choices in the order given; `RegisterDefaultSelector` panics with BUG on a bad selector and leaves whether each key is a `| limit` key to the registry walk test, because `init()` order is not controlled; `PluginCommandDeclarationsFromDecls` and `declaredSelector` turn a Stage 1 `rpc.CommandDecl` (`DefaultSelectorChoices`) into the same selector; `RegisterPluginCommandDeclarations` / `UnregisterPluginCommandDeclarations` record and withdraw a plugin's commands under its owner name; `limitKeyKinds(command)` answers the key kinds of the command's own `| limit` set by path.
- [ ] `internal/component/command/tail_judgment.go` - `choiceStage` judges one word against the choices in order (the choice's own kind, then the key's type through `JudgeKeyValue`); `choiceRedirect` answers the key the first choice kind's `Belongs` names for a word no choice took, when the command's `| limit` declares that key and the key's type accepts the word; `writeChoiceFix` uses it for one leftover word, else names the usage of the first choice's key; `leftoverRefusal` builds the problem (the line quoted, the leftover words), the why (two or more words: "one word after it is the value of its default selector, never two or more", plus each refusing kind's reason) and the fix; `limitKeys(path)` reads the path's own `| limit` set.
- [ ] `internal/component/command/tail_judgment.go` (canonical line) - `CanonicalLine` / `canonicalLineWith` answer the line every consumer reads, through `readDispatchLine`; their contract says "A line nothing rewrote is answered unchanged, byte for byte", and that the answer is idempotent.
- [ ] `internal/component/command/dispatch_line.go` - `readDispatchLine` scans the line once (`scanDispatchLine`), judges the words after the command (`judgeCommandTail`), scans a rewritten line again, judges each declared `| limit` value by its key's kind (`judgeDeclaredLimits`) and scans again when a value was rewritten to its canonical spelling, so every field of the answer describes the line as read; `ReadDispatchLine`, `ReadDispatchLineWith` and `CanonicalLine` all read through it, and nothing in it reorders the stages the operator typed.
- [ ] `internal/core/opererr/opererr.go` - `New(problem, why, fix)` holds one fix string, "the command alone, the exact text the operator types"; `Error()` renders the problem, the why, and `fix: <fix>` as the last line; `Fix()` answers that one string. `pipe_partition.go` `undeclaredOperationRefusal` is the package's precedent for a fix that is the command's help, `show command help "<command>"`.
- [ ] `internal/component/command/pipe_partition.go` - `partitionPipeChain` / `partitionPipeChainWith` take one operation set from `lookupPipeFilters(command)`; an operation neither generic nor declared is refused with the valid set (`unknownFilterError`, fix `show command help "<command>"`); `validateKeyedDeclaredArgument` refuses an undeclared key with "does not accept key ... (valid keys: ...)"; the prefix rule refuses an operation of the command's own name typed after the first residual operation or view, with the line reordered as the fix (`lateOperationRefusal`).
- [ ] `internal/component/command/pipe_filter_plugin.go` - `RegisterPluginPipeFilters` refuses a path that already holds an operation set ("A path holds one set"), a view named like a child (`viewChildRefusal`), an alias shadow, and a name declared twice; nothing is recorded on a refusal; `UnregisterPluginPipeFilters` withdraws by owner.
- [ ] `internal/component/command/view_child.go` - `commandPaths` records every served command path; `childNamedLikeView` and `viewNamedLikeChild` refuse a view named like a child command of the same parent, worded by `ViewChildClash`.
- [ ] `internal/component/command/completer.go` - `completePipeForCommand(command, chain, partial)` lists `PipeOperationsForCommand(command)` less what `lateOperationJudge` refuses; `completePipeKeys` offers the keys of the named keyed operation; `completePipeKeyValue` offers what the key's kind `Enumerate`s, and nothing for a kind with no enumeration.
- [ ] `internal/component/command/pipe_operations.go` - `PipeOperationsForCommand(command)` joins the generics and the command's own operations for one path; `show command help` and the completer read it.
- [ ] `internal/component/command/value_kind.go` - `ValueKind.Belongs` answers, for a value the kind refused, another key of the same operation and a sentence; `JudgeKeyValue` judges a key's value by the path's own set and, on a refusal, `misplacedRefusal` reads `Belongs` to type the value for the key it belongs to. That second reader serves the BGP monitor event kinds and is not changed here.
- [ ] `internal/component/bgp/plugins/cmd/monitor/register_value_kinds.go` - `directionTypedAsEvent` is the `Belongs` of the two event-selection kinds (a direction typed as an event selection belongs to `| limit direction`), read by `misplacedRefusal`, never by a selector.
- [ ] `internal/component/bgp/plugin/register_rib_value_kinds.go` - registers `ip-prefix-fragment` with `Belongs: ribWordBelongs`; `ribWordBelongs` answers, in order, `asn` for an AS number, `family` for a registered address family, `community` for a community, no key for a mistyped IP form (`mistypedIPForm`: only IP characters and a dot, colon or slash), and `peer` for any word a peer selection reads, each with its why sentence (`whyWordIsASN`, `whyWordIsFamily`, `whyWordIsCommunity`, `whyWordIsPeer`). Each named key's test is the check of a registered kind (`register_limit_value_kinds.go`: `as-number` `checkASNumber`, `address-family` `checkAddressFamily`, `peer-selection` `checkPeerSelection`; `community` `checkCommunity`), called directly; the mistyped IP form is a plain function, `mistypedIPForm`, of no kind.
- [ ] `internal/component/bgp/plugin/register_ip_prefix_fragment_test.go` - `TestRIBWordBelongs` calls `ribWordBelongs` directly over ten words (`65000`, `2001` -> `asn`; `ipv4/unicast` -> `family`; `65000:100` -> `community`; `member-a`, `as65001`, `192.0.2.*`, `fe80` -> `peer`; `256.`, `10.0.0.1/8` -> no key) and asserts a named key carries its sentence; `TestIPPrefixFragmentEdges` shows the fragment kind accepts `10` and refuses `65000`.
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `registerTailJudgment` is the only `SelectByFirstAccepting` registration in the tree (`show bgp rib`: `longest-match`, `exact`, `prefix` with kind `ip-prefix-fragment`); its comment says the fix types the word "for the key the IP prefix fragment kind says it belongs to", which this child rewords.
- [ ] `internal/core/redistevents/registry.go` - `ProtocolNames` answers the names registered at the moment of the call, sorted; `ProtocolIDOf` looks one name up.

**Behavior to preserve:**
- Every command that registers no provider reads its operation set, its key kinds, its completion and its help exactly as today.
- `show bgp rib member-a`, `show bgp rib 65000`, `show bgp rib 256.` keep their fixes (`| limit peer member-a`, `| limit asn 65000`, the IP forms), in the same order of judgment (`internal/component/bgp/plugins/cmd/rib/tail_judgment_test.go`, `internal/component/bgp/plugin/register_ip_prefix_fragment_test.go`).
- The prefix rule (`| limit` before any view that replaces the answer, the reordered line as the fix) is unchanged and applies to the merged set.
- A path holds one operation set, its owner's (`RegisterPluginPipeFilters`); a provider's keys and views are never written into it.
- The `Belongs` key-value refusal used by the BGP monitor event kinds is unchanged.
- On a command no owner opened to providers, `CanonicalLine` and `readDispatchLine` answer a line nothing rewrote unchanged, byte for byte, as today.
- Every refusal stays one `opererr.Error` with one fix line (`docs/architecture/cli/error-surface.md`, "The operator error").

**Behavior to change:**
- A command may be declared open to protocol providers by its owner; a provider registered on it adds its `| limit` keys (with kinds), its views, its supported families, its hidden command and its leftover-word redirect, keyed by `(command, protocol)`.
- On a line that selects a provider with `| limit protocol <p>` (typed, or rewritten from `show rib <p>` by the default selector), the partition, the key-value judgment, the completer and `show command help` read the base set merged with `<p>`'s; on any other line they read the base set, and a key or view that only a provider declares is refused naming the protocol that owns it.
- When the first word after a command open to providers selected provider `<p>`, a second word is a leftover word and is refused, never run: one that names a view of the merged set (a base view or one of `<p>`'s) gets the one fix `<command> <p> | <view>` (`show rib bgp received` -> `show rib bgp | received`), read before any choice or redirect (table "Leftover redirect").
- `readDispatchLine` gains one step after `judgeDeclaredLimits`: on a command open to providers, a `| limit protocol <p>` stage typed after another `| limit` stage moves first among the stages, and the line is scanned again, so `CanonicalLine`, `ReadDispatchLine` and child 2's authorization read the moved line. `CanonicalLine`'s byte-for-byte promise narrows to a line nothing rewrote or moved, and its doc comment says so.
- The leftover-word fix of `SelectByFirstAccepting` reads registered redirects and no value kind's `Belongs`, in one order (table "Leftover redirect"): on a line that selected no provider, the command's own redirect, then every provider's, protocol names sorted; on a line whose first word selected provider `<p>`, the command's own selector choices, then the command's own redirect, then `<p>`'s redirect. A redirect entry's kind is looked up by name (`LookupValueKind`), so an entry naming `address-family` reads whichever package registers that kind (child 3 moves it and `checkAddressFamily` into `sysrib`) and no copy of a check is kept for the redirect.
- `ribWordBelongs` becomes BGP's registered redirect for `show bgp rib`, its entries naming the kinds its checks are (`as-number`, `address-family`, `community`, a kind for the mistyped IP form naming no key, `peer-selection`), and the `ip-prefix-fragment` kind loses its `Belongs`.
- A command's redirect has an owner-keyed form: `RegisterPluginCommandDeclarations` records a declared command's redirect beside its default selector under the owner's name, and `UnregisterPluginCommandDeclarations` withdraws it with the rest (child 2 A-4, D-11).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Command-owned pipe operation sets, one per path | `internal/component/command/pipe_filter.go` `lookupPipeFilters`; `pipe_filter_plugin.go` `RegisterPluginPipeFilters` | One owner's set per command path, refused when a second owner claims the path | Extended, not replaced: the base set stays the command owner's alone; a provider's keys and views live in a separate registry keyed by `(command, protocol)` and are merged only into the answer for a line that selects that provider |
| Pipe-chain partition | `internal/component/command/pipe_partition.go` `partitionPipeChainWith`, `unknownFilterError`, `validateKeyedDeclaredArgument`, `lateOperationRefusal` | Splits a chain into declared and residual operations against one set; refuses unknown keys and views with the valid set; refuses late own operations with a reordered fix | Extended: the set it partitions against is the merged set of the line's selected provider; an operation or key only another provider declares is refused naming that provider's protocol, before the generic unknown refusal |
| Key-value judgment | `internal/component/command/value_kind.go` `JudgeKeyValue`; `command_scope.go` `limitKeyKinds` | Judge a key's value by the kind the path's own set declares | Extended: they read the merged set, so a provider key's value is judged by the kind the provider declared |
| Default selector of several choices | `internal/component/command/command_scope.go` `SelectByFirstAccepting`, `RegisterDefaultSelector`; `tail_judgment.go` `choiceStage` | Rewrites one word to the `\| limit` stage of the first choice whose kind accepts it | Used unchanged for the rewrite (child 3 registers it on `show rib` with `protocol` as the 4th choice); only its leftover fix changes |
| Leftover-word fix from a kind's `Belongs` | `internal/component/command/tail_judgment.go` `choiceRedirect`, `writeChoiceFix`; `internal/component/bgp/plugin/register_rib_value_kinds.go` `ribWordBelongs` | Asks the first choice kind which key a refused word belongs to | Replaced (`ai/rules/no-layering.md`): the fix reads a redirect the command's owner, or a provider, registers as an ordered list of `{key, kind, why}` entries; `choiceRedirect`'s `Belongs` read is deleted, and its one user, `ribWordBelongs`, is converted in the same work into BGP's registered redirect for `show bgp rib`, each entry naming a registered kind; its direct test `TestRIBWordBelongs` is converted with it (Census). `ValueKind.Belongs` itself stays for `misplacedRefusal`, which the monitor kinds use |
| View-named-like-a-child refusal | `internal/component/command/view_child.go` `viewNamedLikeChild`, `ViewChildClash` | Refuses a view of a parent named like one of its child commands | Reused: a provider's view, and a provider's protocol name, named like a child command of the command it registers on is refused through the same check and wording |
| Plugin declarations withdrawn by owner | `command_scope.go` `PluginCommandDeclaration`, `RegisterPluginCommandDeclarations` / `UnregisterPluginCommandDeclarations`; `pipe_filter_plugin.go` `UnregisterPluginPipeFilters` | A plugin's declarations are recorded under its owner and withdrawn when it stops; nothing survives a refusal | Extended: the provider registry has the same owner-keyed plugin entry and withdrawal, which child 2 calls from Stage 1; `PluginCommandDeclaration` gains the command's redirect beside its default selector, `RegisterPluginCommandDeclarations` records it under the owner (refusing a malformed one through the exported redirect-shape check, nothing recorded) and `UnregisterPluginCommandDeclarations` withdraws it, the owner-keyed form of `RegisterLeftoverRedirect`. Filling it from `rpc.CommandDecl.LeftoverRedirect` is child 2's, since that member arrives there (D-11) |
| Registry walk test | `internal/component/command/registrywalk` | Judges, once every `init()` has run, what a registration cannot judge at its own time (a selector key the `\| limit` set declares, a kind that is registered) | Extended: it judges each provider's protocol against `redistevents`, its hidden command against the recorded command paths, each redirect entry's key and kind, and each supported family against the kind of the command's `\| limit family` key (a family that kind refuses, one no family registration holds, is refused): the in-tree counterpart of child 2's Stage 1 family check |
| Canonical line | `internal/component/command/tail_judgment.go` `CanonicalLine`, `canonicalLineWith`; `dispatch_line.go` `readDispatchLine`, `ReadDispatchLine`, `ReadDispatchLineWith` | One reading of a line for every consumer; a line nothing rewrote is answered unchanged, byte for byte; stages stay in the order typed | Extended: on a command open to providers, `readDispatchLine` moves a `\| limit protocol` stage typed after another `\| limit` stage first among the stages and scans the moved line again (C-4); every consumer reads the moved line through the one reader. The byte-for-byte promise narrows to a line nothing rewrote or moved, and `CanonicalLine`'s comment and the commands.md section it cites ("The dispatcher takes the line with its pipe chain") say so (AC-11, AC-12). Idempotence holds: the moved line already has the protocol stage first. A command not open to providers reads exactly as today |
| Operator error | `internal/core/opererr` `New`, `Error`, `Fix`; `docs/architecture/cli/error-surface.md`, "The operator error"; `pipe_partition.go` `undeclaredOperationRefusal` | One refusal, three parts, one `fix:` line holding the exact command; a fix that lists the command's operations is `show command help "<command>"` | Used unchanged: every refusal here is one operator error with one fix; where several protocols each give a candidate line, the why names every candidate line in protocol-name order and the fix is `show command help "<command>"`, which lists each provider's keys and views under its protocol (AC-9); one candidate is the fix itself (C-2) |
| Pipe key completion and command help | `internal/component/command/completer.go` `completePipeForCommand`, `completePipeKeys`, `completePipeKeyValue`; `pipe_operations.go` `PipeOperationsForCommand` | Offer and list one path's operations and keys; values from the key's kind | Extended: they read the merged set of the line typed so far; help lists each provider's keys and views under its protocol name |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | Answers the protocol names this binary registered from `init()` | Read, not changed: a provider's protocol must be one of these names (D-2), judged by the registry walk test |
| Retired spellings | (removed from the tree, 56121033c4) | - | Does not apply (Ruling 2): no retired-spelling refusal, hint or warning is built |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | `command` imports no protocol and names none; providers and redirects are registered by their owners from `init()` (or Stage 1, child 2) and discovered |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | A provider declaration and a redirect are pure values (key names, kind names, sentences, a command path), so the Stage 1 twin of child 2 carries the same declaration from a forked plugin |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "The pipe wins: a command path names the subject and stops" | agrees | A protocol is selected by a `\| limit protocol` stage, never by a command path; `show rib <p>` is the selector's rewrite into that stage |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does. Every pipe operation has a generic implementation that works on any answer. A command may replace the generic implementation of any operation that works on its data with its own, provided its answer has the same data format as the generic's. The output format, paging, `save` and `log` only shape or deliver the answer, so a command never replaces them" | departs | On a command its owner opens to providers, `\| limit protocol <p>` does more than narrow the command's answer: it hands the whole query to `<p>`'s registered provider, whose own `\| limit` keys and views join the chain, and the answer keeps the command's data format (the D-3 envelope). Thomas approved this design on 2026-12-13 (`show rib <p>` as sugar for `show rib \| limit protocol <p>`, providers registered by each plugin); this child edits the row to state the hand-off (umbrella D-7, AC-11) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No storage or restart change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No `show bgp` command changes; the child boundary is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Each operational subject owns one rich, logically nested data tree" | agrees | Providers let one subject answer for every protocol instead of one command per protocol table |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Every provider key is a `\| limit <key> <value>` key and every provider view a pipe view; no single-key pipe name is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | No answer shape changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | None of those commands changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Uniform route payload shape and pipe lookup" | agrees | No payload change here; nested lookup is untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Every command that has `\| limit` keys declares one default selector" | agrees | The selector stays the owner's one declaration; `show rib <p>` is its one word rewritten to `show rib \| limit protocol <p>`, and any second word is refused, never taken as a selector value or as a view: with the `\| limit` fix of the key it belongs to (`show rib bgp member-a` -> `show rib bgp \| limit peer member-a`, AC-7), or, for a word naming a view, the pipe form of that view (`show rib bgp received` -> `show rib bgp \| received`, AC-3). The redirect is registered by the owner beside its selector, never listed in the dispatcher |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "When the one word typed after a command names a view that command registers" | agrees | The order child, view, selector is unchanged; a provider's view is not a view of the bare command, so its word is not taken as a view there. A word typed after `show rib <p>` is the second word after `show rib`, and the row forbids taking two or more words as a view: `show rib bgp received` is not run, it is refused as a leftover word with the one fix `show rib bgp \| received` (AC-3, AC-7). The pipe stays the only spelling of a provider's view |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "A word left over after a command's declared grammar" | agrees | Every leftover word is still refused with a problem, a why and a fix; only the source of the fix's key changes, to a registered redirect, read in the one order of the "Leftover redirect" table |
| `docs/architecture/cli/error-surface.md` | The operator error | cited: the contract of every refusal this child words | "The fix is the command alone, the exact text the operator types" | agrees | Every refusal is one `opererr.Error` with one `fix:` line. Where several protocols each give a candidate line (C-2: a leftover word several providers' redirects take, a key several providers declare, two `\| limit protocol` stages), the why names every candidate as the full line to type, in protocol-name order, and the fix is `show command help "<command>"`, the exact command whose answer lists each provider's keys and views under its protocol (AC-9), as `undeclaredOperationRefusal` already fixes an unknown operation; with one candidate, the fix is that line. No second `fix:` line and no fix holding several commands is written (AC-4, AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | A provider declares the kind of each of its keys; on a provider line the key is judged by the kind its provider gave it, so a type stays attached to a command's key and its provider, never to a key name |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | The family kind is unchanged; a provider's supported families narrow the accepted values further (AC-5) and expand no short form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | Nothing here recognises a former spelling; no retired-spelling registry is built |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "A command may not register a view" | agrees | A provider view, and a provider's protocol name, named like a child command of the command are refused at registration through the same check and wording, in-tree and (child 2) at Stage 1 (AC-2) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "A configured object whose name is the word of a child command" | agrees | The warning's derivation from child-command words is unchanged; a protocol word is a selector value, not a child command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "a selector that picks its key by a case in the dispatcher naming the RIB instead of a registration" | agrees | The fix's key for `show bgp rib member-a` and `65000` keeps BGP's order and comes from BGP's registered redirect, with no case in the dispatcher (AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "`\| limit` is pre-processing" | agrees | `\| limit protocol` and every provider key are `\| limit` stages and stay before every view; the reordered-line refusal runs over the merged set (AC-4) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "The BGP peers are their own subject, `show bgp peer`" | agrees | No `show bgp` change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "`show bgp peer` answers the peer rows themselves" | agrees | No peer-row change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "`show bgp \| summary` answers the BGP summary" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No BGP summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` (primary design document) | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "A keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | A provider key completes from the kind its provider declared, through the one completion path; `\| limit family` on a provider line offers only the provider's supported families, each a value the key's type accepts (AC-5, AC-8) |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | The provider registry refuses a second owner of one `(command, protocol)` at registration and arbitrates no bus message |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No config node moves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD grammar change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No session verb change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching config leaf is added; `\| limit` values are command input, not config |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No policy commit validation change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody, as the literal" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | No address-group leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address-group reference change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group name change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | No firewall family check change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | No management access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address-group schema change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address-group URL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No modifier change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No inversion change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No inversion change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged" | agrees | Keyword before value is unchanged; protocol scope stays on `\| limit protocol` |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No config path change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change; a bad provider in-tree is a Ze defect caught by the registration panic and the registry walk test, an external one is refused at Stage 1 as any bad declaration (child 2) |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No boot-holding change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration change; `command` names no protocol |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No authorization change; canonical-line authorization is child 2's |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No suite change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No helper change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | No dispatch or authorization change here |
| `docs/architecture/web-interface.md` | Design decisions | derived | "A browser that presents no credential to the web UI" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The launcher runs the latest installed version" | agrees | No launcher change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Old versions are kept: installing a version removes no other" | agrees | No version removal change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The version commands take the spelling the CLI grammar requires" | agrees | No version command change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "There is no install.sh" | agrees | No release artifact change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Ze does not require root to run" | agrees | No privilege change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "A first-release version directory holds ze alone" | agrees | No VPP packaging change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No unit change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No apply order change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | No wire emission change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A provider declaration is a pure value an external plugin returns in query mode (child 2); nothing here starts a run loop |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface, read by the dispatcher's line reader (`ReadDispatchLine`, `CanonicalLine`), such as `show rib bgp | limit peer edge1 | advertised`, `show rib | limit peer edge1`, `show rib member-a`, `show bgp rib 65000`.
- A Tab or `?` in the CLI on such a line, and `show command help "show rib"`.
- A registration: a command's owner declaring it open to providers and registering its redirect, and a protocol's owner registering its provider (in-tree from `init()`; through Stage 1 in child 2).

### Transformation Path
1. **Registration.** A command's owner declares the path open to providers. A protocol's owner registers `{command, protocol, hidden command, extra keys with kinds, extra views, supported families, redirect}`. One exported validator judges the declaration on its own (names and their 1-64 byte bound, keys and kinds as lowercase tokens, each redirect entry holding a key or a kind, nothing named twice); the in-tree registration and child 2's Stage 1 entry both call it. The registry then refuses, at registration (BUG panic in-tree, an error for a plugin owner): a duplicate `(command, protocol)` (the first owner keeps it); a command not declared open; a protocol named like a child command or a base view of the command; an extra view named like a child command, a base view, or a generic operator the catalog does not let a command override; an extra key named like a base key; a redirect entry with neither key nor kind. The registry walk test refuses, once every `init()` has run: a protocol no `redistevents` registration names, a hidden command that is not a recorded command path, a redirect key neither the base nor the provider declares, an unregistered kind, a supported family the kind of the command's `| limit family` key refuses. A command's own redirect is registered by its owner from `init()` (`RegisterLeftoverRedirect`, beside its default selector) or, for a plugin owner, recorded with its default selector by `RegisterPluginCommandDeclarations` and withdrawn by `UnregisterPluginCommandDeclarations`; both are judged by the redirect-shape check the validator exports on its own (each entry a key or a kind, keys and kinds lowercase tokens, a key named once), the same check the provider validator runs over a provider's redirect.
2. **Tail judgment.** One word after the command is judged as child, view, then default selector (unchanged). When that word selected provider `<p>`, a second word is a leftover word, whatever it names: a word naming a view of the merged set is refused with the one fix `<command> <p> | <view>` (`show rib bgp received` -> fix `show rib bgp | received`), never run. A word nothing takes is refused by `leftoverRefusal`, whose fix reads registered redirects (table "Leftover redirect" below) and renders as one operator error with one fix line.
3. **Canonical line.** In `readDispatchLine`, after `judgeDeclaredLimits`, the `| limit protocol <p>` stage, typed or rewritten from the selector, is moved first among the stages and the line is scanned again (`show rib | limit family ipv4/unicast | limit protocol bgp` reads as `show rib | limit protocol bgp | limit family ipv4/unicast`), so `CanonicalLine` answers the moved line. Every `| limit` stage is pre-processing and stands before every view, so the move changes no answer; it gives authorization (child 2) one prefix to match. A command not open to providers is never reordered.
4. **Partition.** The `| limit protocol <p>` stage of the line names the selected provider. The partition, the key-value judgment and the late-operation rule run over the merged set; an operation or key only another provider declares is refused naming its owner.
5. **Hand-off.** The partition's answer carries the selected provider's protocol and hidden command, which child 2's dispatcher forwards to; a line that selects none runs the command's own handler.

### Leftover redirect
One order, stated once; `Behavior to change` and AC-7 follow it. Every row ends in one operator error with one fix line.

| Line | Read, in order (the first that takes the word decides) | Fix |
|------|--------------------------------------------------------|-----|
| `<command> <word>`, no provider selected (the selector's choices, the protocol choice included, refused the word) | 1. the command's own redirect; 2. each provider's redirect, protocol names sorted, every provider read | 1: `<command> \| limit <key> <value>`. 2: one provider takes it: `<command> <p> \| limit <key> <value>`; two or more: the why names each `<command> <p> \| limit <key> <value>` in protocol-name order and the fix is `show command help "<command>"`; none: the selector's usage |
| `<command> <p> <word>` (the first word selected provider `<p>`; the second word is a leftover word, never run) | 1. the views of the merged set (the command's own and `<p>`'s); 2. the command's own selector choices, the protocol choice excepted; 3. the command's own redirect; 4. `<p>`'s redirect | 1: `<command> <p> \| <view>`. 2 to 4: `<command> <p> \| limit <key> <value>` of the first that takes the word; else the selector's usage after `<command> <p>` |
| An entry with no key that takes the word | - | No key is named (a mistyped form of the selector's own choices): the search stops there for that redirect, the provider gives no candidate line, and the fix shows the selector's forms |

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin -> engine, provider declaration | In-tree `init()` registration here; Stage 1 member and validation in child 2, through the plugin-owner entry of this registry | No |
| Engine -> plugin, provider dispatch | The partition names the provider; child 2's dispatcher forwards | No |

### Changed-Wire Census

**Search evidence:** `git grep -n 'Belongs'` over `*.go` on 2026-12-15 (positive control: `internal/component/command/tail_judgment.go` `choiceRedirect`): two kinds carry `Belongs`, `ip-prefix-fragment` (`ribWordBelongs`, BGP) and the monitor event kinds (`directionTypedAsEvent`); `git grep -n SelectByFirstAccepting` finds one registration, `show bgp rib` (`internal/component/bgp/plugins/cmd/rib/rib.go` `registerTailJudgment`). No command is open to providers before child 3, and no provider exists before children 4 to 9. `git grep -n ribWordBelongs` over `*.go` on 2026-12-15 finds the function, its kind registration and its comments in `internal/component/bgp/plugin/register_rib_value_kinds.go`, and one caller, `TestRIBWordBelongs` in `register_ip_prefix_fragment_test.go`. `git grep -ln 'CanonicalLine('` finds its consumers (`cmd/ze/internal/cmdutil/cmdutil.go` and tests across the command packages); none reads a line of a command open to providers, since none exists before child 3.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Leftover-word fix of `show bgp rib` | writer | `internal/component/bgp/plugin/register_rib_value_kinds.go` `ribWordBelongs` on the `ip-prefix-fragment` kind | The only `Belongs` a selector choice carries | Converted in this work into BGP's registered redirect for `show bgp rib` (`asn`, `family`, `community`, the mistyped IP form naming no key, `peer`), with the same checks and sentences; the kind loses its `Belongs` |
| Leftover-word fix of `show bgp rib` | reader | `internal/component/command/tail_judgment.go` `choiceRedirect`, `writeChoiceFix`; test `internal/component/bgp/plugins/cmd/rib/tail_judgment_test.go`, and `TestIPPrefixFragmentEdges` in `internal/component/bgp/plugin/register_ip_prefix_fragment_test.go` | Assert the fixes and the fragment's edges | Reader rewritten to the registered redirect; these tests keep their assertions and must stay green |
| Leftover-word fix of `show bgp rib` | reader (test) | `internal/component/bgp/plugin/register_ip_prefix_fragment_test.go` `TestRIBWordBelongs` | Calls `ribWordBelongs`, which this child deletes | Converted to `TestRIBLeftoverRedirect`, which reads BGP's registered redirect for `show bgp rib` as the tail judgment reads it and keeps every word -> key case: `65000`, `2001` -> `asn`; `ipv4/unicast` -> `family`; `65000:100` -> `community`; `member-a`, `as65001`, `192.0.2.*`, `fe80` -> `peer`; `256.`, `10.0.0.1/8` -> no key; each named key with its sentence. It adds the line reading of the corrected R6: `show bgp rib 10` reads as `show bgp rib \| limit prefix 10` (the `prefix` choice's `ip-prefix-fragment` kind takes `10` before any redirect entry is read), and `show bgp rib 65000` is refused with the fix `show bgp rib \| limit asn 65000` |
| Family check a redirect entry names | writer | `internal/component/bgp/plugin/register_limit_value_kinds.go`, the `address-family` kind with `checkAddressFamily` (moved with its kind into `sysrib` by child 3) | Registered by name from `init()` | Unchanged here; child 3 moves it |
| Family check a redirect entry names | reader | The `family` entry of BGP's redirect, judged through `command.LookupValueKind("address-family")`; today `ribWordBelongs` calls `checkAddressFamily` directly | The direct call is deleted with `ribWordBelongs` | The entry holds the kind's name, never a function, so after child 3 it reads the moved check and no BGP copy of `checkAddressFamily` is kept for the redirect; the `as-number`, `community` and `peer-selection` entries are read the same way |
| Canonical line of a line selecting a provider | writer | `internal/component/command/dispatch_line.go` `readDispatchLine` | Moves `\| limit protocol` first on a command open to providers | Added. No command is open to providers before child 3, so no line in the tree reads differently in this child |
| Canonical line of a line selecting a provider | reader | `CanonicalLine`, `ReadDispatchLine`, `ReadDispatchLineWith`; child 2's authorization of the line as read | Read the line `readDispatchLine` answers | Read unchanged through the one reader; child 2 matches its deny entries against the moved line (AC-12) |
| Monitor event kinds' `Belongs` | writer | `internal/component/bgp/plugins/cmd/monitor/register_value_kinds.go` `directionTypedAsEvent` | Registered on the event-selection kinds | Unchanged |
| Monitor event kinds' `Belongs` | reader | `internal/component/command/value_kind.go` `misplacedRefusal` | Read on a refused key value | Unchanged |
| Provider declaration | writer | None before child 3; the protocol plugins of children 4 to 9 in-tree, and child 2's Stage 1 conversion | New | Added: the registration entry and its plugin-owner pair |
| Provider declaration | reader | `internal/component/command`: the merged-set answer (partition, `JudgeKeyValue`, completer, `PipeOperationsForCommand`), the leftover redirect, the registry walk test; child 2's dispatcher through the partition's answer | New | Added |

### Integration Points
- `command.RegisterProviderCommand` (the owner's opening of a path) and `command.RegisterProtocolProvider`, with the plugin-owner pair child 2 calls.
- `command.RegisterLeftoverRedirect` (a command owner's ordered redirect, from `init()`), its owner-keyed form in `PluginCommandDeclaration` (recorded by `RegisterPluginCommandDeclarations`, withdrawn by `UnregisterPluginCommandDeclarations`), the exported redirect-shape check, and the redirect member of a provider declaration.
- The protocol-first step of `readDispatchLine`, read by `CanonicalLine`, `ReadDispatchLine` and child 2's authorization.
- The one merged-set answer for `(command, selected protocol)`, read by the partition, `JudgeKeyValue` and the selector's key judgment, the completer and `PipeOperationsForCommand`.
- The partition's answer naming the selected provider, for child 2's dispatcher.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every line still passes the tail judgment and the partition; only the set they read changes |
| No unintended coupling (components stay isolated) | Yes | `command` imports no protocol plugin and names no protocol (I-1) |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `viewNamedLikeChild`, the owner-keyed plugin registration pattern, the registry walk test, `SelectorChoice`'s shape for redirect entries |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Command-line reading only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | A provider and a redirect are registered by their owner |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes, to prove at review | The partition, the completer, help and the leftover fix read the provider and redirect registries; a test provider named `testproto` reaches all four with no edit (AC-10) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No registered `redistevents` name collides with a `show rib` child, a shared view, or an IP form | Umbrella A-1 | A protocol would be shadowed | The registration refusals (AC-2) and the registry walk test once children 3 to 9 register | confirmed 2026-12-16 as far as this child can: no provider is registered in-tree, so no protocol name collides today; a protocol named like a child or a base view is refused at registration (`providerClash` in `protocol_provider.go`, `TestProtocolProviderRegistrationRefusals`), a child recorded after it by `childNamedLikeView` (`TestProtocolProviderChildRecordedAfter`), and the rest by `TestProtocolProvidersWellFormed`, which judges every provider children 3 to 9 register |
| A-2 | `ribWordBelongs` is the only `Belongs` read through `choiceRedirect` | `git grep` of 2026-12-15 (Census) | Another selector command would lose its fix | The census grep repeated at implementation; `TestLeftoverRedirectRegistered` | confirmed 2026-12-16: `choiceRedirect` is deleted, and `git grep -n '\.Belongs\b'` over the non-test Go finds one reader left, `misplacedRefusal` in `internal/component/command/value_kind.go`; `git grep -n 'Belongs:'` finds only the two monitor event-selection kinds (`directionTypedAsEvent`); `git grep -n 'SelectByFirstAccepting('` finds one registration, `show bgp rib` (`internal/component/bgp/plugins/cmd/rib/rib.go` `registerTailJudgment`), beside the Stage 1 conversion `declaredSelector` in `command_scope.go`. `TestLeftoverRedirectRegistered` is owed its green run |
| A-3 | Child 2 carries the provider declaration, its redirect included, through Stage 1, calls this child's exported validator and this registry's plugin-owner entry, and authorizes on this child's canonical line | Umbrella split table; D-2 | An external provider could not register | Child 2's `TestStage1ProtocolProviderDeclared` | confirmed 2026-12-16 for this child's half: `ValidateProtocolProvider` and `ValidateLeftoverRedirect` are exported and called by both entries, `RegisterPluginProtocolProviders`/`UnregisterPluginProtocolProviders` and `PluginCommandDeclaration.LeftoverRedirect` exist, and `TestProtocolProviderValidatorShared` refuses the same declarations identically through both; the Stage 1 member and `TestStage1ProtocolProviderDeclared` are owned by `spec-show-rib-2-plugin-declaration` |
| A-4 | A compiled-in provider cannot judge from `init()` whether its command is open to providers, nor a clash with what registers after it, so `RegisterProtocolProvider` refuses only what is already registered and the registry walk judges the rest, as `RegisterDefaultSelector` leaves its keys to the walk; the plugin-owner entry, which runs after every `init()`, also refuses a command not open | `internal/component/command/protocol_provider.go` `RegisterProtocolProvider`, `RegisterPluginProtocolProviders`, `providerClash`; `command_scope.go` `RegisterDefaultSelector`; phase 1 (2026-12-16) | A defective in-tree provider would pass registration unseen | `TestProtocolProvidersWellFormed` (registry walk), `TestProtocolProviderRegistrationRefusals` | confirmed 2026-12-16: `RegisterProtocolProvider` panics only on `ValidateProtocolProvider` and `providerClash` over what is present, and its comment leaves the open check and later clashes to the walk |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A reader of a command's set keeps reading the base set by path and disagrees with the partition (Tab offers a key the partition refuses, or the reverse) | `TestProtocolProviderCompletion` | One merged-set answer every reader takes; the completer's late judgment already partitions the typed line |
| R-2 | A provider-only key or view leaks into bare `show rib` or another protocol's line | `TestProtocolProviderPipelinePartition` | Merge only for the provider the line's `\| limit protocol` names |
| R-3 | `show bgp rib`'s fixes change order in the conversion | `internal/component/bgp/plugins/cmd/rib/tail_judgment_test.go` red | The redirect lists the same checks in the same order, with the same sentences |
| R-4 | Two providers' redirects take one word on bare `show rib`, and a single fix would pick a protocol arbitrarily | `TestProtocolProviderLeftoverRedirect` | The why names every candidate line, protocol names sorted, and the one fix is `show command help "show rib"`; no priority between protocols is invented, and the one-fix contract of the operator error holds (C-2) |
| R-5 | The protocol-first move reorders a line someone compares byte for byte (a test of `CanonicalLine`, a stored authorization entry) | `TestCanonicalLineProtocolFirst`; the `CanonicalLine` tests of the command packages | The move applies only on a command open to providers, none of which exists before child 3; on every other command the byte-for-byte promise is unchanged (AC-12) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Pipe-chain validation, Tab completion and help of every command (the merged-set answer replaces the per-path read), and the leftover fix of `show bgp rib` |
| How is it reverted? | Standard revert of the implementation commit; no persisted state |
| Who else touches this path? | Child 2 (Stage 1 twin, forwarding), child 3 (opens `show rib`, registers its selector), children 4 to 9 (providers and BGP's provider redirect) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp rib member-a` on the CLI of a running daemon | -> | tail judgment, leftover refusal reading BGP's registered redirect | `test/ui/leftover-redirect-registered.ci` |
| A line through `ReadDispatchLine` on a command opened to providers with a test provider | -> | selector rewrite, merged-set partition, owner-naming refusals, provider named in the answer | `TestProtocolProviderPipelinePartition` |
| Tab on such a line through `TreeCompleter.Complete` | -> | merged-set completion | `TestProtocolProviderCompletion` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A command declared open to providers, and a provider registered on it (protocol, hidden command, extra keys with kinds, extra views, supported families, redirect) | The registry answers the provider for `(command, protocol)` and nothing for another protocol or command; a plugin-owned provider is withdrawn with its owner and the registry returns to what it held. A command redirect declared by a plugin owner through `RegisterPluginCommandDeclarations`, beside its default selector, is read by the leftover refusal while the owner holds it and is gone after `UnregisterPluginCommandDeclarations`, as a compiled-in owner's `RegisterLeftoverRedirect` is read from `init()` | None |
| AC-2 | Registering a duplicate `(command, protocol)`; a provider on a command not open to providers; a protocol named like a child command (`rpf`) or a base view (`best`) of the command; an extra view named like a child command, a base view, or a generic operator not overridable; an extra key named like a base key; a redirect entry with neither key nor kind; and, in the registry walk, a protocol `redistevents` does not name, a hidden command that is no recorded command path, a redirect key neither set declares, an unregistered kind, a supported family the kind of the command's `\| limit family` key refuses (a name no family registration holds) | Each refused with a problem, a why and a fix (BUG panic in-tree, an error for a plugin owner, nothing recorded); the first owner keeps the slot | None |
| AC-3 | With test providers `bgp` (keys `peer`, `community`; views `received`, `advertised`) and `ospf` (view `fast-reroute`) registered on a test command `show rib` open to providers: `show rib bgp \| limit peer edge1 \| advertised` and `show rib \| limit protocol bgp \| limit peer edge1 \| advertised`; `show rib bgp \| received`; `show rib bgp received`; `show rib ospf fast-reroute` | The first two read to the same canonical line and the same partition, the declared operations carrying every stage, and the partition names the selected provider (`bgp`, its hidden command); `show rib bgp \| received` runs the view. A word after `show rib <p>` is a second word after `show rib`, so it is never run as a view (the 2026-12-09 rows: two or more words are never a view): `show rib bgp received` is refused through the leftover path with the one fix `show rib bgp \| received`, and `show rib ospf fast-reroute` with `show rib ospf \| fast-reroute` (AC-7) | None |
| AC-4 | The providers of AC-3, plus a test provider `bmp` (key `community`): `show rib \| limit peer edge1`, `show rib \| advertised`, `show rib ospf \| limit community 65000:1`, `show rib bgp \| advertised \| limit peer edge1`, `show rib \| limit protocol bgp \| limit protocol ospf`, `show rib bgp \| limit nosuch x` | Each refused at the partition as one operator error, with a problem, a why and one `fix:` line (`docs/architecture/cli/error-surface.md`, "The operator error"). A key or view only one other provider declares names its owner and the fix is that line: `show rib bgp \| limit peer edge1`, `show rib bgp \| advertised`. A key several providers declare names each owner: the why lists `show rib bgp \| limit community 65000:1` then `show rib bmp \| limit community 65000:1`, protocol names sorted, each the full line to type, and the fix is `show command help "show rib"`. A `\| limit` after a view gets the reordered line (`show rib bgp \| limit peer edge1 \| advertised`). Two protocols are refused because one provider answers a line: the why names `show rib bgp`, `show rib ospf` and bare `show rib` (every protocol's selected routes), and the fix is `show command help "show rib"`. A key nobody declares gets the existing unknown-key refusal. No refusal carries a second `fix:` line or a fix holding two commands | `show rib 10.1.1.1 \| limit protocol bgp` and `show rib bgp \| limit longest-match 10.1.1.1` pass: both are `\| limit` stages before any view |
| AC-5 | Provider `ospf` declaring supported families `ipv4/unicast`, `ipv6/unicast`: `show rib ospf \| limit family l2vpn/evpn`, `show rib \| limit family l2vpn/evpn`, a provider declaring no families | The first is refused as one operator error: the why names `ospf`'s supported families, and the one fix line follows C-2, here `show command help "show rib"` since two families are candidates (a provider declaring one supported family gets `show rib <p> \| limit family <that family>`); the second is judged by the shared key's kind alone; a provider that declares no families narrows nothing (D-4) | None |
| AC-6 | `show bgp rib member-a`, `show bgp rib 65000`, `show bgp rib ipv4/unicast`, `show bgp rib 65000:1`, `show bgp rib 256.` after the conversion | Fixes `\| limit peer member-a`, `\| limit asn 65000`, `\| limit family ipv4/unicast`, `\| limit community 65000:1`, and for `256.` no key with the IP forms shown, each with today's why sentence, read from BGP's registered redirect, whose entries name the kinds `as-number`, `address-family`, `community`, the mistyped-IP-form kind (no key) and `peer-selection`, each looked up by name; `show bgp rib 10` is no leftover and reads as `show bgp rib \| limit prefix 10` (the corrected R6). The word -> key cases of the deleted `TestRIBWordBelongs` all hold through the registered redirect (`TestRIBLeftoverRedirect`, Census). No value kind's `Belongs` is read by the tail judgment, and `ip-prefix-fragment` carries none | None |
| AC-7 | The test command `show rib` with selector choices `longest-match`, `exact`, `prefix` (`ip-prefix-fragment`) and `protocol`, and its own redirect whose one entry takes a word beginning `vrf-` as `table`; test provider `bgp` registering BGP's redirect order; test provider `static` registering a redirect whose only entry takes a name as `table`; a provider with no redirect. Lines: `show rib vrf-red`, `show rib bgp vrf-red`, `show rib 65000`, `show rib member-a`, `show rib bgp member-a`, `show rib bgp 10.1.1.1`, `show rib bgp 10`, `show rib bgp 256.`, `show rib bgp received`, `show rib ospf fast-reroute`, `show rib bgp fast-reroute` | The reading order of the "Leftover redirect" table, each refusal one operator error with one `fix:` line. `show rib vrf-red` -> fix `show rib \| limit table vrf-red` (the command's own redirect before any provider's, though `bgp`'s `peer` entry takes the word too); `show rib bgp vrf-red` -> `show rib bgp \| limit table vrf-red` (the command's own redirect before `bgp`'s); `show rib 65000` -> the why names `show rib bgp \| limit asn 65000` then `show rib static \| limit table 65000`, and the fix is `show command help "show rib"`; `show rib member-a` -> the why names `show rib bgp \| limit peer member-a` then `show rib static \| limit table member-a`, and the fix is `show command help "show rib"`; `show rib bgp member-a` -> fix `show rib bgp \| limit peer member-a` alone; `show rib bgp 10.1.1.1` -> `show rib bgp \| limit longest-match 10.1.1.1` and `show rib bgp 10` -> `show rib bgp \| limit prefix 10` (the command's own selector choices first); `show rib bgp 256.` -> no key, the fix the selector's usage after `show rib bgp`; `show rib bgp received` -> refused, the why saying the word names a view of `bgp`'s merged set, which is typed after a pipe, and the fix `show rib bgp \| received` (a view of the merged set is read before any choice or redirect, so BGP's `peer` entry, which would also take the word, is not reached); `show rib ospf fast-reroute` -> fix `show rib ospf \| fast-reroute`; `show rib bgp fast-reroute` -> `fast-reroute` is `ospf`'s view, no view of `bgp`'s merged set, so BGP's `peer` entry takes it as a name: fix `show rib bgp \| limit peer fast-reroute`; a provider with no redirect gives no candidate line | None |
| AC-8 | `show rib \| limit <TAB>`, `show rib \| limit protocol <TAB>`, `show rib bgp \| limit <TAB>`, `show rib \| limit protocol bgp \| limit <TAB>`, `show rib bgp \| <TAB>`, `show rib ospf \| limit family <TAB>`, `show rib <TAB>` | Base keys only; the protocol key's kind's enumeration; base plus `bgp` keys (both spellings); base plus `bgp` views; `ospf`'s supported families only; the children, base views and the protocol choice's enumeration. Tab never offers a key or view the partition refuses on that line | None |
| AC-9 | `show command help "show rib"` with the test providers registered | Lists the base keys and views, then, under each protocol name, that provider's keys and views; a provider registered later appears with no edit | None |
| AC-10 | A provider named `testproto` registered from a test package | Reaches registration, partition, completion, help and the leftover fix with no edit to `internal/component/command`; no non-test file of `internal/component/command` names a protocol | None |
| AC-11 | `docs/architecture/api/commands.md`, `docs/architecture/cli/command-completion.md`, `docs/plugin-development/commands.md` after this work | The 2026-11-30 row states the provider hand-off for `\| limit protocol <p>` on a command open to providers; the section `CanonicalLine` cites ("The dispatcher takes the line with its pipe chain") states that the `\| limit protocol` stage moves first on such a command and that only a line nothing rewrote or moved is answered byte for byte, as `CanonicalLine`'s comment then says; the pages that describe the leftover fix name the registered redirect as its source, its one reading order, and the rendering of several candidates (the why lists them, the fix is `show command help "<command>"`); the completion page covers the merged set; the plugin page names the provider and redirect registrations, the owner-keyed command redirect included | None |
| AC-12 | With the test provider `bgp` on `show rib`: `show rib \| limit family ipv4/unicast \| limit protocol bgp`, `show rib bgp \| limit family ipv4/unicast`, `show rib \| limit protocol bgp \| limit family ipv4/unicast`, and an authorization profile that denies `show rib \| limit protocol bgp` | All three read, through `readDispatchLine` and so through `CanonicalLine`, to the one canonical line `show rib \| limit protocol bgp \| limit family ipv4/unicast`, the protocol stage first, and the first line is refused by the deny entry, as the other two are (child 2 D-4: a deny entry that the typed order could slip past would be a hole); the answer of every line is unchanged, since every `\| limit` stage is pre-processing; `CanonicalLine` of the canonical line answers it unchanged (idempotent); on a command not open to providers, `CanonicalLine` answers `<command> \| limit family ipv4/unicast \| limit protocol bgp`, a line nothing rewrote, byte for byte | None |
| AC-13 | A provider declaration with an empty or 65-byte protocol, a key or kind that is not a lowercase token, a key or view named twice, a redirect entry with neither key nor kind, offered once to the in-tree registration and once to the plugin-owner entry child 2's Stage 1 calls | Both refuse it through the one exported validator, with the same problem, why and fix text; a declaration the validator accepts is judged by the same registry checks on both entries (`docs/architecture/plugin/plugin-system.md`, "One plugin, two ways to reach the bus"). The redirect-shape check, called on a command's redirect alone (an entry with neither key nor kind, a key or kind that is not a lowercase token, a key named twice), refuses it with the same text it gives inside a provider declaration, both from `RegisterLeftoverRedirect` and from `RegisterPluginCommandDeclarations` (which then records nothing) | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Types `show bgp rib member-a` and is told to type `show bgp rib \| limit peer member-a` | Tail judgment -> leftover refusal -> BGP's registered redirect | `test/ui/leftover-redirect-registered.ci` |
| 2 | Types a provider key without the protocol and is told which protocol owns it | Partition over the base set -> owner-naming refusal | `TestProtocolProviderPipelinePartition`; end to end in child 4's `show-rib-bgp-provider` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestProtocolProviderRegistry` | AC-1 | |
| `TestProtocolProviderRegistrationRefusals` | AC-2 (registration side) | |
| `TestProtocolProvidersWellFormed` (in `internal/component/command/registrywalk`) | AC-2 (registry walk side), the supported-family check of every in-tree provider included | |
| `TestProtocolProviderPipelinePartition` | AC-3, AC-4 | |
| `TestProtocolProviderFamilyNarrowing` | AC-5 | |
| `TestLeftoverRedirectRegistered` | AC-6 in `internal/component/command` with a test redirect; AC-1's owner-keyed command redirect (read while held, gone after `UnregisterPluginCommandDeclarations`); the existing `show bgp rib` fix tests in `internal/component/bgp/plugins/cmd/rib` and `TestIPPrefixFragmentEdges` keep their assertions and stay green | |
| `TestRIBLeftoverRedirect` (in `internal/component/bgp/plugin`, replacing `TestRIBWordBelongs`) | AC-6: every word -> key case of `TestRIBWordBelongs` through BGP's registered redirect, each named key with its sentence; `show bgp rib 10` reads as `\| limit prefix 10`, `show bgp rib 65000` is refused with `\| limit asn 65000` | |
| `TestProtocolProviderLeftoverRedirect` | AC-7, AC-3's refusal of a view word after a selected provider, AC-5's one fix line, AC-4's rendering of several candidates (one `fix:` line, the candidates in the why) | |
| `TestProtocolProviderCompletion` | AC-8 | |
| `TestProtocolProviderHelp` | AC-9 | |
| `TestProtocolProviderNoProtocolNamed` | AC-10 | |
| `TestCanonicalLineProtocolFirst` | AC-12: the three lines read to one canonical line with the protocol stage first, and an authorization deny entry on `show rib \| limit protocol bgp` matched against that canonical line refuses the first line; the end-to-end refusal through the dispatcher is child 2's `TestProtocolProviderAuthorizedOnCanonicalLine` | |
| `TestProtocolProviderValidatorShared` | AC-13: the same declarations refused identically by the in-tree registration and the plugin-owner entry; the redirect-shape check on a command's redirect alone, through `RegisterLeftoverRedirect` and `RegisterPluginCommandDeclarations` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Provider protocol name length | 1-64 bytes (the umbrella's Stage 1 bound, applied in-tree too) | 64 | 0 (empty) | 65 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `leftover-redirect-registered` | `test/ui/` | AC-6, story 1 | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes; this child changes command-line reading only.

## Subsystems changed
- `internal/component/command` - protocol provider registry and its refusals, the merged-set answer read by the partition, key judgment, completer and help, the owner-naming refusals, family narrowing, the registered leftover-word redirect replacing `choiceRedirect`'s `Belongs` read (with its owner-keyed form and standalone shape check), the refusal of a view word after a selected provider, and the protocol-first step of `readDispatchLine` behind `CanonicalLine`
- `internal/component/command/registrywalk` - the registry walk checks of providers and redirects (AC-2)
- `internal/component/bgp/plugin` - `ribWordBelongs` converted into BGP's registered redirect for `show bgp rib` (entries naming registered kinds, a kind added for the mistyped IP form), the `Belongs` of `ip-prefix-fragment` removed, and `TestRIBWordBelongs` converted to `TestRIBLeftoverRedirect` (AC-6): the one user of what this child replaces
- `internal/component/bgp/plugins/cmd/rib` - the `registerTailJudgment` comment, which names the kind's `Belongs` as the fix's source, reworded to the registered redirect (`ai/rules/stale-comments.md`)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No RPC or config here; providers' hidden RPCs are declared in their own modules (children 4 to 9) |
| YANG validation constraints | N-A | No config leaf |
| YANG custom validators | N-A | No config leaf |
| CLI commands/flags | N-A | No command is added; the reading of existing lines changes |
| CLI grammar (keyword before value) | N-A | No grammar change |
| Editor autocomplete | Yes | Merged-set completion (AC-8) |
| Functional test for new RPC/API | N-A | No RPC; `leftover-redirect-registered` covers the line reading |
| Pipe completeness | Yes | The merged set is what every pipe reader takes |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | The refusals are operator command errors |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Operator surfaces arrive with child 3 and the providers |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (the 2026-11-30 row, the sections on default selectors and pipe filters) |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | No | None |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/commands.md` (provider and redirect registration; the Stage 1 member is child 2's) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/command-completion.md`, `docs/architecture/cli/output-and-pipes.md` (provider merging), `internal/component/command/README.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/features/spec-show-rib-1-command-providers.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | None |

## Design presentation

### What changes

One command can answer for many protocols, each protocol's keys and views reaching it only by registration, and the leftover-word fix comes from an order its owner registers.

- **Provider registry:** `(command, protocol)` -> hidden command, extra keys with kinds, extra views, supported families, redirect; refused on collision; plugin-owned entries withdrawn with their owner.
- **Merged set:** a line that selects `<p>` with `| limit protocol <p>` is read against the base set plus `<p>`'s, by every reader; any other line against the base set.
- **Owner-naming refusals:** a provider-only key or view on a line that did not select its provider names the protocol that owns it.
- **Registered redirect:** an ordered list of `{key, kind, why}` entries, the same shape as a selector choice plus its sentence; the leftover fix reads it in one order and derives nothing; several candidates are named in the why, under one fix line.
- **Canonical line:** on a command open to providers, `| limit protocol <p>` is moved first among the stages by the one line reader, so authorization has one prefix to match.

### Before and after

| Operator line | Before | After |
|---------------|--------|-------|
| `show bgp rib member-a` | Refused, fix `show bgp rib \| limit peer member-a`, key from the `ip-prefix-fragment` kind's `Belongs` | The same refusal and fix, key from BGP's registered redirect |
| `show rib \| limit peer edge1` (once `show rib` is open and `bgp` registered, children 3 and 4) | No such command | Refused at the partition, fix `show rib bgp \| limit peer edge1` |
| `show rib bgp \| limit peer edge1 \| advertised` | No such command | Partitioned against `show rib`'s set plus `bgp`'s, the provider named for the dispatcher |
| `show rib member-a` | No such command | Refused: the why names `show rib <p> \| limit <key> member-a` for each provider whose registered redirect takes the word, protocol names sorted; the fix is that line when one provider takes it, else `show command help "show rib"` |
| `show rib bgp received` | No such command | Refused as a word left over after `show rib bgp`, fix `show rib bgp \| received` |
| `show rib bgp \| limit <TAB>` | No such command | `show rib`'s keys plus `bgp`'s |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Let each provider write its keys and views into the command's own operation set | A path holds one owner's set (`RegisterPluginPipeFilters`), and a provider's keys would then reach every line, bare `show rib` and other protocols included (R-2) |
| Merge the provider's set in the partition only | The key judgment, the completer and help would read another set than the partition (R-1) |
| Derive the leftover fix's key by trying the declared keys' kinds in declared order | Child 3's C-3 (a): `KeyKinds` is a Go map with no order, and a name kind takes both `member-a` and `65000`, so no derivation reproduces BGP's order |
| Keep the `Belongs` read beside the registered redirect | Two sources of one fix (`ai/rules/no-layering.md`) |
| On bare `show rib`, take the first provider whose redirect accepts the word | It would invent a priority between protocols that no ruling gives (C-2) |
| One `fix:` line per candidate, or a fix holding several commands | `docs/architecture/cli/error-surface.md`, "The operator error": the fix is the command alone and always the last line, and `opererr.Error.Fix()` is one string (C-2) |
| Leave the `ribWordBelongs` conversion to child 3 | Between this child and child 3, `show bgp rib` would lose its fixes, or both reads would stay |

### Choices for Thomas

None open. The redirect's shape and the reading order on a command open to providers follow from child 3's C-3 (the main session, 2026-12-15) and the approved design (D-1, D-2); the decisions this child takes from them are the main session's reading, recorded here for the judge. The C-numbers below are this spec's own: child 1 C-3 is the row below (cited so by child 8), and child 3's decision is always written "child 3's C-3".

| # | Question | Decision | Source |
|---|----------|----------|--------|
| C-1 | What a redirect entry holds | A key (or none), the kind that recognises the word (empty: the key's declared type), and the why sentence; pure values, so Stage 1 carries them (child 2) | Child 3's C-3; `ai/doors/system.md` ("A declaration is a pure value") |
| C-2 | Several candidate lines for one refusal (bare `show rib <word>` taken by several providers' redirects, a key several providers declare, two `\| limit protocol` stages, a family outside a provider's several supported families, AC-5) | One operator error with one `fix:` line: the why names every candidate as the full line to type, protocol names sorted, and the fix is `show command help "<command>"`; with one candidate, the fix is that line. No protocol is preferred | No ruling ranks protocols; a sorted list is the registry's own order (`redistevents.ProtocolNames`); `docs/architecture/cli/error-surface.md`, "The operator error" (one fix, the command alone); `undeclaredOperationRefusal`'s help fix is the package's precedent |
| C-3 | Shared views and keys on a provider line | Every stage of the merged set travels to the provider, which answers the base keys and views over its own rows (children 7 and 9 already apply the shared keys) | D-1 (`show rib <p>` and `show rib \| limit protocol <p>` are one answer), D-2 |
| C-4 | Where `\| limit protocol <p>` sits in the canonical line | First among the stages, whatever order the operator typed the `\| limit` stages in; reordering `\| limit` stages changes no answer, since all of them run before every view | Child 2 D-4 (canonical-line authorization, original AC-18); the coordinator's message of 2026-12-15 |
| C-5 | Who validates a provider declaration, and a command's redirect | One exported validator in `internal/component/command`, called by the in-tree registration and by child 2's Stage 1 entry; its redirect-shape check is exported on its own too, so a command's `leftover-redirect` (child 2 D-11) is judged by the same code with no provider around it | Child 2 D-8 and its A-4; `docs/architecture/plugin/plugin-system.md`, "One plugin, two ways to reach the bus" |

### Documents departed from

| Page, row | Departure |
|-----------|-----------|
| `docs/architecture/api/commands.md`, 2026-11-30 ("A pipe operation works on the answer of the command before it") | `\| limit protocol <p>` on a command open to providers hands the query to `<p>`'s provider and merges its keys and views; this child edits the row (umbrella D-7) |

## Implementation Steps

1. **Phase: registry** -- open-to-providers declaration, provider registration and refusals, plugin-owner entry and withdrawal, registry walk checks.
   - Tests: `TestProtocolProviderRegistry`, `TestProtocolProviderRegistrationRefusals`, `TestProtocolProvidersWellFormed`
2. **Phase: merged set** -- one answer for `(command, selected protocol)`; partition, key judgment, completer and help read it; owner-naming refusals; family narrowing.
   - Tests: `TestProtocolProviderPipelinePartition`, `TestProtocolProviderFamilyNarrowing`, `TestProtocolProviderCompletion`, `TestProtocolProviderHelp`, `TestProtocolProviderNoProtocolNamed`
3. **Phase: registered redirect and line reading** -- delete `choiceRedirect`'s `Belongs` read, read registered redirects in the one order of the "Leftover redirect" table, rendered as one operator error with one fix (C-2); refuse a view word after a selected provider with the fix `<command> <p> | <view>`; add the owner-keyed command redirect and the standalone redirect-shape check; move `| limit protocol` first in `readDispatchLine` on a command open to providers and reword `CanonicalLine`'s comment; convert `ribWordBelongs` into BGP's redirect for `show bgp rib` in the same change (entries naming kinds), convert `TestRIBWordBelongs` to `TestRIBLeftoverRedirect`, and reword the `registerTailJudgment` and `SelectByFirstAccepting` comments.
   - Tests: `TestLeftoverRedirectRegistered`, `TestRIBLeftoverRedirect`, `TestProtocolProviderLeftoverRedirect`, `TestCanonicalLineProtocolFirst`, `TestProtocolProviderValidatorShared`, the existing `show bgp rib` fix tests, `leftover-redirect-registered`
4. **Phase: docs** -- the pages of the Documentation Update Checklist.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-13 has an implementation at file:line |
| Feature completeness | Every user story has a working path |
| Correctness | Every reader of a command's set takes the merged-set answer; none reads the path's set directly where a provider can apply |
| Naming | No protocol name in a non-test file of `internal/component/command` |
| Data flow | The partition names the provider; nothing in `command` forwards |
| Operator errors and doctor codes | Every refusal is one `opererr.Error` with a problem, a why and one fix line naming a living spelling; several candidates sit in the why, the fix `show command help "<command>"` |
| Canonical line | The protocol stage moves only on a command open to providers; every other line `CanonicalLine` answers is byte for byte as typed when nothing rewrote it |
| Rule: no-layering | `choiceRedirect`'s `Belongs` read and `ribWordBelongs` are gone, not kept beside the redirect |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Provider registry with refusals | `TestProtocolProviderRegistrationRefusals`, `TestProtocolProvidersWellFormed` |
| Merged-set reading everywhere | `TestProtocolProviderPipelinePartition`, `TestProtocolProviderCompletion`, `TestProtocolProviderHelp` |
| Registered redirect, `show bgp rib` fixes unchanged | `TestLeftoverRedirectRegistered`, `leftover-redirect-registered`, the existing BGP fix tests |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | A provider's keys are judged by their declared kinds before dispatch, as base keys are; refusals echo values through `echoValue` / `redact.Command` as today |
| Resource exhaustion | The merge reads two bounded sets; redirect judgment runs each entry's kind check once per leftover word, bounded by the word's length |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| A decision of the umbrella does not fit | DESIGN of the umbrella |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A provider changes what a line may hold only on the line that selects it, so the unit of the merge is the line, not the command path: every reader asks one question of `(command, selected protocol)`.
- A redirect shaped like a selector choice (key, kind) plus a sentence keeps the order with its owner and crosses a process boundary as data.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| A separate provider registry keyed by `(command, protocol)` | Letting providers write into the command's own set | A path holds one owner's set (`RegisterPluginPipeFilters`); D-2 |
| One merged-set answer for every reader | Merging in the partition only | Readers would disagree (R-1) |
| Registered redirect of `{key, kind, why}` entries | Derive the key from the declared keys' kinds (child 3's C-3 (a)); keep `Belongs` | Child 3's C-3; a Go map has no order; `Belongs` cannot carry BGP's order once the kind leaves BGP |
| Convert `ribWordBelongs` here | Leave it to child 3 | The change of reader would otherwise drop `show bgp rib`'s fixes until child 3 lands, or keep both reads (no-layering) |

## Known Limitations
- No command is open to providers until child 3 opens `show rib`, and no provider exists until children 4 to 9; this child's behavior is proved by test providers and by `show bgp rib`'s redirect.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/command/`, `./le test unit pkg path ./internal/component/command/registrywalk/`, `./le test unit pkg path ./internal/component/bgp/plugin/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test functional ui`
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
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
- [ ] **Commit:** the main session commits the set together with the removal of `spec-show-rib-every-protocol` (closed in ecb6563aba); this child's implementation commit carries code, tests, docs and the edited spec

## Implementation Summary

### What Was Implemented
- Commit ea9e497435 (`Spec-work: show-rib-1-command-providers`), four phases. Registry: `protocol_provider.go` (`RegisterProviderCommand`, `RegisterProtocolProvider`, `RegisterPluginProtocolProviders`/`UnregisterPluginProtocolProviders`, `ValidateProtocolProvider`, `providerClash`); `leftover_redirect.go` (`RedirectEntry`, `RegisterLeftoverRedirect`, `ValidateLeftoverRedirect`); `command_scope.go` `PluginCommandDeclaration.LeftoverRedirect`, recorded and withdrawn by owner; `view_child.go` `childNamedLikeView` refuses a child named like a provider's protocol or view; registry walk `TestProtocolProvidersWellFormed`.
- Merged set: `provider_merge.go` (`operationsForProtocol`, `readLineOperations`, `lineProtocols`, `typedProtocol`, `ownerRefusal`, `twoProtocolsRefusal`, `familyRefusal`, `providerOperationEntries`), read by `partitionPipeChainWith` and `unpipedPartition` (`pipe_partition.go`), `judgeKeyValue` (`value_kind.go`), `completionOperations`, `completePipeKeys`, `completePipeKeyValue`, `appendSelectorWords` (`completer.go`) and `PipeOperationsForCommand` (`pipe_operations.go`); `DispatchLine.Provider` names the selected provider for child 2's dispatcher.
- Registered redirect and line reading: `choiceRedirect` (the `Belongs` read) deleted; `writeChoiceFix` reads `writeRedirectFix`; `providerWordRefusal` refuses `<command> <p> <word>`; `protocolFirstLine` moves `| limit protocol` first inside `readDispatchLine`. BGP's `ribWordBelongs` deleted and replaced by `RegisterLeftoverRedirect("show bgp rib", ...)` with the new `mistyped-ip-form` kind (`checkMistypedIPForm`), in `internal/component/bgp/plugin/register_rib_value_kinds.go`.
- Closure (this commit): the stale section citation in the `writeRedirectFix` comment, and five comments citing this spec's choice label `C-2`, which names nothing once the spec is removed, now cite the page and `commandHelpFix` (`leftover_redirect.go`, `provider_merge.go`, `tail_judgment.go`).

### Bugs Found/Fixed
- `writeRedirectFix`'s comment cited a section "A word left over after the command" that `docs/architecture/api/commands.md` does not have; the material is under "Every route validates". Comment corrected (closure).

### Documentation Updates
- `docs/architecture/api/commands.md`: the 2026-11-30 Design decisions row states the provider hand-off (the approved departure); "The dispatcher takes the line with its pipe chain" states the protocol-first move and the narrowed byte-for-byte promise; "Every route validates" carries the redirect reading order; "Per-command declarations" carries the `RegisterLeftoverRedirect` and provider registry rows and the merged-set paragraph, each with source anchors.
- `docs/architecture/cli/command-completion.md` ("A command open to protocol providers"), `docs/architecture/cli/output-and-pipes.md` ("One command for many protocols: protocol providers"), `docs/plugin-development/commands.md` ("The leftover-word redirect", "Answering for Your Protocol on a Shared Command"), `internal/component/command/README.md`, and the `docs/guide/command-reference.md` anchor that named `ribWordBelongs`.
- `./le doc check all` (2026-12-16, closing agent): no finding on a page or anchor of this change; it fails only on the published website and wiki catalogs (`../gh-pages/reference/cli/index.html`, `../gh-pages/data/hidden-command-failures.json`, `../wiki/command-catalog.md`) disagreeing with the live command catalog, which `./le site build` regenerates; this change adds and removes no command.

### Deviations from Plan
- None in behavior. The leftover-word reading order is documented in "Every route validates" rather than a section of its own, since a new heading would split the section `docs/functional-tests.md` cites for route R9.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 3 wrote a comment citing a commands.md section by a name the page never had, and comments citing the spec-local label `C-2` | Code comments outlive the spec; they cite the durable page section or a symbol | Phase 4 handoff, then the closure review | Fixed in the closure commit |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Protocol provider registry keyed by `(command, protocol)`, collision refusals | Done | `internal/component/command/protocol_provider.go` `RegisterProtocolProvider`, `providerClash` | |
| Merged `\| limit` keys and views on a line selecting the provider; owner-naming refusal elsewhere | Done | `provider_merge.go` `readLineOperations`, `ownerRefusal` | |
| `\| limit family` narrowed to supported families | Done | `provider_merge.go` `familyRefusal`; `completer.go` `completePipeKeyValue` | |
| Tab and `show command help` over the merged set | Done | `completer.go` `completionOperations`; `pipe_operations.go` `providerOperationEntries` | |
| Leftover-word refusal reads registered redirects | Done | `leftover_redirect.go` `writeRedirectFix`, `providerWordRefusal`; `tail_judgment.go` `writeChoiceFix` | |
| Protocol-first canonical line | Done | `provider_merge.go` `protocolFirstLine`, called by `dispatch_line.go` `readDispatchLine` | |
| One exported validator, standalone redirect-shape check | Done | `ValidateProtocolProvider`, `ValidateLeftoverRedirect` | |
| Owner-keyed command redirect | Done | `command_scope.go` `RegisterPluginCommandDeclarations`, `UnregisterPluginCommandDeclarations` | |
| `ribWordBelongs` converted, `TestRIBWordBelongs` converted | Done | `register_rib_value_kinds.go` `init`; `register_ip_prefix_fragment_test.go` `TestRIBLeftoverRedirect` | Judge approved the deletion (commit trailer) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestProtocolProviderRegistry`, `TestLeftoverRedirectRegistered` | |
| AC-2 | Done | `TestProtocolProviderRegistrationRefusals`, `TestProtocolProviderChildRecordedAfter`, `TestProtocolProvidersWellFormed` | |
| AC-3 | Done | `TestProtocolProviderPipelinePartition`, `TestProtocolProviderLeftoverRedirect` | |
| AC-4 | Done | `TestProtocolProviderPipelinePartition` | |
| AC-5 | Done | `TestProtocolProviderFamilyNarrowing` | |
| AC-6 | Done | `TestRIBLeftoverRedirect`, `TestLeftoverRedirectRegistered`, `TestShowBGPRIBTailIsJudgedByTheDispatcher`, `test/ui/leftover-redirect-registered.ci` | |
| AC-7 | Done | `TestProtocolProviderLeftoverRedirect` | |
| AC-8 | Done | `TestProtocolProviderCompletion` | |
| AC-9 | Done | `TestProtocolProviderHelp` | |
| AC-10 | Done | `TestProtocolProviderNoProtocolNamed` | |
| AC-11 | Done | the pages under Documentation Updates | |
| AC-12 | Done | `TestCanonicalLineProtocolFirst` | the end-to-end deny is child 2's |
| AC-13 | Done | `TestProtocolProviderValidatorShared` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestProtocolProviderRegistry`, `TestProtocolProviderRegistrationRefusals` | Done | `internal/component/command/protocol_provider_test.go` | |
| `TestProtocolProvidersWellFormed` | Done | `internal/component/command/registrywalk/registry_walk_test.go` | |
| `TestProtocolProviderPipelinePartition`, `TestProtocolProviderFamilyNarrowing`, `TestProtocolProviderCompletion`, `TestProtocolProviderHelp`, `TestProtocolProviderNoProtocolNamed` | Done | `internal/component/command/provider_merge_test.go` | |
| `TestLeftoverRedirectRegistered`, `TestProtocolProviderLeftoverRedirect`, `TestCanonicalLineProtocolFirst`, `TestProtocolProviderValidatorShared` | Done | `internal/component/command/leftover_redirect_test.go` | |
| `TestRIBLeftoverRedirect` | Done | `internal/component/bgp/plugin/register_ip_prefix_fragment_test.go` | |
| `leftover-redirect-registered` | Done | `test/ui/leftover-redirect-registered.ci` | its red run is owed (closing agent's report) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/command` | Done | the spec names subsystems, not files |
| `internal/component/command/registrywalk` | Done | |
| `internal/component/bgp/plugin` | Done | |
| `internal/component/bgp/plugins/cmd/rib` | Done | comment of `registerTailJudgment` |

### Audit Summary
- **Total items:** 13 AC, 14 tests, 9 requirements
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** none

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| One command answers for many protocols without naming any | unit over a test provider through `ReadDispatchLine`, the completer and help | `TestProtocolProviderPipelinePartition`, `TestProtocolProviderCompletion`, `TestProtocolProviderHelp`, `TestProtocolProviderNoProtocolNamed` (green on ea9e497435); no command is open to providers before child 3, so the operator path is child 4's `show-rib-bgp-provider` |
| The leftover-word fix reads a registered redirect, `show bgp rib`'s fixes unchanged | functional, through the daemon over SSH | `test/ui/leftover-redirect-registered.ci` passing, 80 runs under load with no failure; `TestRIBLeftoverRedirect` |
| Child 2 can authorize on one canonical line | unit | `TestCanonicalLineProtocolFirst` |
| A compiled-in and an external declaration pass the same checks | unit | `TestProtocolProviderValidatorShared` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | every acceptance criterion is met; the Stage 1 member, the forwarding and every provider were never this child's scope | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-1-command-providers-ad4d3a89-b367-4cef-89e7-78ca1157a246.md` (27 files, verdict clean) |
| `./le spec review check` | clean: 21 code files, hashes match |
| Rounds | 1 |
| Reviewer lenses used | wiring, removed behavior, logic and guards, concurrency (lock order of `providerClash` against `registerCommandPathFor`), allocation, docs and design documents, style; `./le test weakened check base ea9e497435~1` holds no finding on this spec's files |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|

Notes, none blocking: (1) the `writeRedirectFix` comment cited a missing section, and five comments cited the label `C-2`, fixed in the closure commit; (2) `RegisterProviderCommand`, `RegisterProtocolProvider`, the plugin-owner pair and `DispatchLine.Provider` have no production caller yet, by the approved split: child 2 (`spec-show-rib-2-plugin-declaration`) calls the plugin-owner entry and `Provider`, child 3 (`spec-show-rib-3-sysrib`) opens `show rib`, children 4 to 9 register providers; (3) the registration refusals' fixes (`redirectEntryRefusal`, `providerRefusal`) state the change to make rather than a command, as declaration refusals elsewhere in the package do.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/command/protocol_provider.go`, `provider_merge.go`, `leftover_redirect.go` and their tests | Yes | `git show --stat ea9e497435` lists them; present in the working tree |
| `test/ui/leftover-redirect-registered.ci` | Yes | `ls -la` 3316 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-13 | Each test above passes | `./le test unit pkg path` of `internal/component/command/`, `command/registrywalk/`, `bgp/plugin/`, `bgp/plugins/cmd/rib/` green on ea9e497435 (main thread); the closure changes comments only |
| AC-6 | No value kind's `Belongs` is read by the tail judgment | `git grep -n '\.Belongs'` over non-test Go: one reader, `misplacedRefusal` in `value_kind.go` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show bgp rib member-a` on the CLI of a running daemon | `test/ui/leftover-redirect-registered.ci` | Yes: seq 3 to 5 run `ze cli -c` over SSH and assert the fix lines `\| limit peer member-a`, `\| limit asn 65000`, and no `\| limit peer 256.` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | the Risks row: no in-tree provider; refusals and the walk judge every later one |
| A-2 | confirmed | the Risks row's grep evidence |
| A-3 | confirmed (this child's half) | `TestProtocolProviderValidatorShared`; Stage 1 owned by `spec-show-rib-2-plugin-declaration` |
| A-4 | confirmed | `RegisterProtocolProvider` panics only on `ValidateProtocolProvider` and `providerClash` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| commands.md protocol-first move | `provider_merge.go` `protocolFirstLine`, called last in `readDispatchLine` | Yes |
| commands.md redirect reading order | `leftover_redirect.go` `writeRedirectFix` (own, then providers sorted by `ProtocolProviders`), `providerWordRefusal` (view, choices less protocol, own, provider) | Yes |
| command-completion.md merged set | `completer.go` `completionOperations` reads `partitionPipeChain` then `operationsForProtocol` | Yes |
| The 2026-11-30 departed row | page row edited in ea9e497435; Thomas's approval record lists the departure | Yes |
