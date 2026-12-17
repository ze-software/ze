# Spec: show-rib-2-plugin-declaration

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (the protocol provider registry this child registers into and reads, its single validator of a provider declaration and its collision refusals, and the reading of the line that names the selected provider). Closure also waits for `spec-show-rib-3-sysrib`, which opens `show rib` to providers: this child's code lands before child 3 (child 3 depends on its forwarding), and its functional test over `show rib` runs once child 3 has landed (D-2). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 5/5 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-16 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 2 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child carries the plugin side and the dispatcher side of the protocol providers of umbrella D-2: the Stage 1 `ProtocolProviders` member by which an external plugin declares a provider on a command open to providers, its judgment in the Stage 1 check table, its registration into child 1's provider registry and its release with the plugin, the SDK type that exposes it, and its YANG in the engine module; the leftover-word redirect of child 1 (its ordered `{key, kind, why}` entries, a pure value) carried at Stage 1 on a provider and on a command beside its default-selector choices, so an external owner declares what a compiled-in one registers; the dispatcher's forwarding of a line whose `| limit protocol <p>` selects a provider to that provider's hidden RPC, resolved as the dispatcher resolves any command, an engine-side RPC handler first and then a plugin command (D-10); the refusal of an operator who types a provider's hidden RPC (AC-11 of the original); and authorization on the canonical line `show rib | limit protocol <p> ...` (AC-18 of the original, umbrella D-8). It deletes no spelling and reshapes no answer, so it converts no user. Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): no refusal or hint here names a deleted spelling. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration check is owed, so AC-19 and Choice C-1 of the original have no object here.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`
  -> Constraint: a plugin can run in another process, so a provider is reached through the dispatcher (an engine-side RPC handler, or a plugin command over DirectBridge in-process and RPC forked), never a plain Go call ("A plugin can run in another process").
  -> Constraint: a declaration is a pure value, so the redirect crosses Stage 1 as key names, kind names and sentences ("A declaration is a pure value").
  -> Constraint: a change under `pkg/` is a change to a published contract; `ProtocolProviders` is a new member of the Stage 1 registration, changed on purpose with its page.
  -> Constraint: every RPC carries a YANG registration; the Stage 1 input is declared in `ze-plugin-engine.yang`.
- [ ] `pkg/plugin/README.md`, `internal/component/plugin/README.md`, `internal/core/README.md`
  -> Constraint: `pkg/plugin/sdk` stays generic and exposes the `rpc` wire types by alias.
- [ ] `docs/architecture/plugin/plugin-system.md` - "One table of Stage 1 checks", "One plugin, two ways to reach the bus", "The SDK stays generic".
  -> Constraint: one ordered table holds every Stage 1 check, and `JudgeDeclaration` runs the same entries for a program nobody started.
  -> Constraint: a compiled-in and an external plugin are judged by the same code; a rule for external plugins alone exists only when it follows from the transport, and a design states which reason applies.
- [ ] `docs/architecture/module-tiers.md` - `internal/core/ipc/yang` is a core schema package.
  -> Constraint: core imports nothing from a component; the YANG change is data only.
- [ ] `docs/architecture/api/commands.md` - Design decisions on the default selector, the view word and the pipe as the canonical spelling.
  -> Decision: the pipe form stays the canonical spelling in help and documentation (2026-12-09), so a refusal's fix names `show rib | limit protocol <p>`.

**Key insights:**
- The dispatcher already authorizes the line as read: `Dispatcher.Dispatch` reads the line once (`command.ReadDispatchLineWith`), takes `DispatchLine.Text` as the input, and `dispatchLine` authorizes `DispatchLine.TypedTokens` (the command words, then each pipe operation) on the builtin path and on the plugin-command path alike. Once child 3 registers `show rib`'s selector, `show rib bgp` is authorized as `show rib | limit protocol bgp`. AC-18 then needs three things: the forwarded provider call is not authorized again on the hidden RPC's path, the protocol stage has one position in the line as read (D-4), and a test that proves a deny entry sees the canonical line.
- An external plugin cannot add a protocol name to the engine: `resolveProtocol` (`dispatch_route.go`) looks a wire protocol name up in `redistevents` and refuses an unknown one rather than registering it, because wire-supplied names would pollute the process-global registry. A Stage 1 provider follows the same rule.
- The dispatcher knows two kinds of command, and `ForwardToPluginWithPipe` reaches only one. `resolveLine` matches an engine-side RPC handler (a builtin registered through `RegisterRPCs`, held in `Dispatcher.commands`, found by `matchBuiltinTokens` or `Dispatcher.Lookup`) before a plugin command (`CommandRegistry`, found by `d.registry.Lookup`); `ForwardToPlugin` and `ForwardToPluginWithPipe` look in the plugin registry alone. A compiled-in plugin's command is a builtin RPC that forwards to its plugin command, and an external plugin's declared command is its own handler (`stage1_commands.go`, the comment above `refuseUnservedCommandNodes`). The `bgp` provider's hidden RPC is the engine-side `request bgp rib provider-query` (child 4, handler today's `forwardRibRoutes`), so provider forwarding through `ForwardToPluginWithPipe` alone would answer `forwardRefusal` for it (D-10).
- `forwardRibRoutes` reads `validated.PipeOperations()` and falls back to `ctx.PipeOperations()`, then forwards to `bgp-adj-rib-in`'s hidden commands or by `ForwardToPlugin` to a `bgp-rib` command: an engine handler reached by the forwarding receives the declared operations on its context, as a plugin command receives them through `ForwardToPluginWithPipe`.
- The Stage 1 `command-declarations` entry already splits a member's judgment the way a provider's needs it: `rpc.ValidateCommandDeclarations` judges what the message alone answers (a choice's key among the command's `| limit` keys, a well-formed kind), and the server's `validateCommandDeclarations` then asks the value-kind registry whether each named kind is registered in this build.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/types.go` - `DeclareRegistrationInput` holds the Stage 1 members (`Commands`, `Pipes`, `Enrichers`, `FilterInsertions` and others); `PipeDecl` bounds `Keys` to 16 unique 1..64-byte tokens matching `[a-z][a-z0-9-]*` and types them with `KeyValues`; `CommandDecl` carries no hidden flag (the node's `ze:hidden` declares visibility), and carries `DefaultSelector` and `DefaultSelectorChoices` (the declaration an in-process owner makes with `command.SelectByFirstAccepting`).
- [ ] `pkg/plugin/rpc/command_declarations.go` - `SelectorChoiceDecl` is `{key, kind}`, kind empty meaning the key's own kind; `ValidateCommandDeclarations` judges what only the message answers (a choice beside a default-selector, fewer than two choices, a key the command's `| limit` does not declare or names twice, an untyped key, a malformed kind) and leaves "is this kind registered" to the engine.
- [ ] `internal/component/command/command_scope.go` - `PluginCommandDeclarationsFromDecls` and `declaredSelector` convert a Stage 1 command's choices into the `SelectByFirstAccepting` selector an in-process owner registers; `RegisterPluginCommandDeclarations` records it under the owner's name, withdrawing all on a refusal, and `UnregisterPluginCommandDeclarations` takes it back.
- [ ] `internal/component/plugin/server/stage1_commands.go` - `refuseUnservedCommandNodes` is an isolated check that reads the plugin's own modules (`commandModules`: the published external set, or for a checker the compiled-in set joined to the modules the declaration carries) and skips a compiled-in site, whose modules are judged when ze is built; its comment states that a compiled-in plugin's handler is a builtin RPC forwarding to its plugin command and an external plugin's declared command is the handler.
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `forwardRibRoutes` reads the declared operations from its validated arguments or its context and forwards `| pre-policy` and `| adj-rib-in` to `bgp-adj-rib-in`'s hidden commands and everything else to a `bgp-rib` plugin command by `ForwardToPlugin`.
- [ ] `pkg/plugin/sdk/sdk_types.go` - `Registration` and `PipeDecl` are type aliases of the `rpc` types.
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang` - `rpc declare-registration` declares the Stage 1 input; its `list pipe` carries the bounds `PipeDecl` states and says the engine registers a word under the plugin's name and removes it when the plugin stops; its `list command` declares `leaf default-selector` and no node for `default-selector-choices`, a member `CommandDecl` carries and the engine judges (a gap this child closes, AC-9).
- [ ] `internal/component/plugin/server/stage1_checks.go` - the one ordered table of Stage 1 checks: a sink-phase entry is judged before anything is stored (`pipe-aliases` runs `validatePipeDecls`, `command-declarations` runs `validateCommandDeclarations`), an inline-phase entry is judged where the check and its write are one step; `JudgeDeclaration` runs the isolated entries for a program nobody started.
- [ ] `internal/component/plugin/server/startup.go` - `onRegistration` registers, under `startupRegistrationMu`, the registry rows, the pipes, the shapes, the failures, the examples, the families, the bus sends and the drift subsystems, each refusal unwinding what the steps above it wrote; `validatePipeDecls` bounds pipe declarations (at most 32, names at most 64 bytes) and refuses a pipe on a command the message does not declare.
- [ ] `internal/component/plugin/server/restart.go` - `releasePluginRegistrations` takes back everything keyed by the plugin's name on four paths (a startup that failed, a plugin removed from the config, a restart, an ended generation retired with no successor), pipe filters included, so a replacement can declare the same names.
- [ ] `internal/component/plugin/server/command.go` - `Dispatch` reads the line once and takes its pipe form as the input; `resolveLine` matches a builtin (`matchBuiltinTokens`, engine-side RPC handlers in `Dispatcher.commands`) before a plugin command path; `dispatchLine` sets the context's declared operations and authorizes `DispatchLine.TypedTokens` before execution, on the builtin path and on the plugin-command path; `Dispatcher.Lookup` finds a builtin by exact name; `ForwardToPlugin` and `ForwardToPluginWithPipe` look up the plugin registry alone (`d.registry.Lookup`), route a command to its plugin by exact name with no authorization of their own, and answer `forwardRefusal` when no running plugin serves it.
- [ ] `internal/component/plugin/server/dispatch.go` - `dispatchCommandArgsResponse` serves a plugin's dispatch with the plugin's `Process` on the context and `internalPluginIdentity` as the user, authorizes it against the plugin's compiled bus command profile, then calls `ForwardToPlugin`.
- [ ] `internal/component/plugin/server/command_registry.go` - a registered command's `Hidden` is `HiddenAtPath` over the bound tree: hidden from completion and help, still dispatched when typed in full.
- [ ] `internal/component/plugin/server/dispatch_route.go` - `resolveProtocol` maps a wire protocol name to the engine's `redistevents.ProtocolID` by lookup only, refusing an empty, over-long or unregistered name.
- [ ] `internal/component/command/dispatch_line.go` - `DispatchLine.Text` is the line as read; `TypedTokens` answers its command words then each chain operation as a pipe token, for accounting and authorization only.
- [ ] `internal/component/command/pipe_filter_plugin.go` - `RegisterPluginPipeFilters(owner, commands, declared)` checks every collision before it stores anything, declares under the owner name `UnregisterPluginPipeFilters` takes back, and needs its caller to serialize owners (`startupRegistrationMu`).
- [ ] `internal/core/redistevents/registry.go` - `RegisterProtocol` runs in a protocol's `init()` and allocates a 16-bit ID, panicking past 65535 names.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` - the hidden plumbing commands (`request bgp adj-rib-in query-routes` and its siblings) are the precedent of a plugin RPC another plugin forwards to.

**Behavior to preserve:**
- Every existing Stage 1 member, check, refusal, and the order of the check table.
- A plugin's dispatch of a command (`internalPluginIdentity`) and the dispatcher's own forwarding reach any registered command, hidden ones included.
- A hidden command that is no provider's RPC still runs when typed in full.
- Authorization of every line on the line as read, with accounting and audit naming the same line.

**Behavior to change:**
- Stage 1 accepts a `ProtocolProviders` member, its redirect included, judged by the check table (D-8 names each check and why it runs there), registered into child 1's provider registry under the plugin's name after its pipes, unwound on a later refusal, and released on the four paths of `releasePluginRegistrations`.
- A Stage 1 command entry accepts a `leftover-redirect` beside `default-selector-choices`, judged by the `command-declarations` entry and recorded with the command's default selector under the plugin's name.
- A line whose `| limit protocol <p>` selects a registered provider is forwarded, after authorization, to the provider's hidden RPC, found as the dispatcher finds any command: an engine-side RPC handler first, then a plugin command (D-10); a line that selects none runs the command's own handler.
- An operator who types a provider's hidden RPC, engine-side or a plugin command, is refused with the canonical fix `show rib | limit protocol <p>`.
- The engine YANG module declares `default-selector-choices` on a command, a member the engine already reads and the module never declared.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Stage 1 check table and its judge | `internal/component/plugin/server/stage1_checks.go` (the ordered table), `JudgeDeclaration`; `docs/architecture/plugin/plugin-system.md`, "One table of Stage 1 checks" | One ordered list of every Stage 1 check, run by the daemon and by the judge of a program nobody started | Extends: a sink-phase entry `protocol-providers` after `command-declarations` (isolated: the declaration alone), and an inline-phase step in `onRegistration` for the registration, whose collision refusals need the live registry |
| Stage 1 pipe declarations and their lifetime | `rpc.PipeDecl`, `validatePipeDecls`, `registerPluginPipes`, `releasePluginRegistrations` (`restart.go`), the `OnStop` hook of `onRegistration` | Bounded, validated, registered under the plugin's name, unwound on a later refusal, released on the four paths | The model this child follows: same bounds for keys and views, same owner name, same unwinding and release points (D-7) |
| Stage 1 wire types and SDK aliases | `rpc.DeclareRegistrationInput`, `sdk.Registration`, `sdk.PipeDecl` | The SDK exposes each wire type by alias | Extends: `ProtocolProviders []ProtocolProviderDecl` on the input, a `RedirectEntryDecl` type (`{key, kind, why}`) used by a provider's `Redirect` and a command's `LeftoverRedirect`, and `sdk` aliases for both; no builder (D-5) |
| A Stage 1 command's default selector | `rpc.CommandDecl.DefaultSelectorChoices`, `rpc.SelectorChoiceDecl`, `rpc.ValidateCommandDeclarations`, the server's `validateCommandDeclarations`, `command.PluginCommandDeclarationsFromDecls`, `RegisterPluginCommandDeclarations` | The ordered choices cross Stage 1 as `{key, kind}` values, are judged by the message then by the value-kind registry, and are recorded under the owner's name as the `SelectByFirstAccepting` an in-process owner registers | Extends: `CommandDecl.LeftoverRedirect` sits beside the choices, is judged by the same entry in the same two steps, and is recorded with the selector under the owner's name through child 1's owner-keyed redirect registration (D-11) |
| Engine YANG of Stage 1 | `internal/core/ipc/yang/ze-plugin-engine.yang`, `rpc declare-registration`, `list pipe`, `list command` | Declares the Stage 1 input and its bounds; `list command` declares `default-selector` and not `default-selector-choices` | Extends: `list protocol-provider` beside `list pipe` with its `list redirect`; `list default-selector-choices` (the missing node) and `list leftover-redirect` in `list command` (AC-9) |
| Provider registry and its validator | Child 1 (`command` package: the provider registry, its in-tree registration from `init()`, its plugin-owner entry, its one exported validator) | Holds `(command, protocol)` providers with their extra keys, views, families, hidden RPC and redirect, refusing collisions at registration; the validator judges name bounds, lowercase token spelling, redirect entry shape and duplicates | Reused: the Stage 1 entry calls child 1's validator and its plugin-owner entry, so a compiled-in and an external provider pass the same code; the entry adds the checks D-8 lists, each with the reason it runs at Stage 1 |
| Registry walk test | Child 1 (`internal/component/command/registrywalk`) | Once every `init()` has run, judges each in-tree provider's protocol against `redistevents`, its hidden command against the recorded command paths, and each redirect entry's key and kind | Does not reach a Stage 1 plugin, which arrives after the walk ran: the Stage 1 entry carries the same judgments for it (D-8) |
| Hidden commands | `command.HiddenAtPath`, `RegisteredCommand.Hidden` (`command_registry.go`) | Hidden from completion and help, still run when typed in full | Extends: a provider's RPC must be hidden at its path, and an operator who types it is refused (AC-5) |
| Authorization on the line as read | `Dispatcher.Dispatch`, `dispatchLine`, `isAuthorized` with `DispatchLine.TypedTokens` | Authorizes the line in its pipe form, stages rewritten from a typed word included | Reused unchanged for AC-18; the forwarding runs after it and is not authorized again (D-3) |
| Command lookup in the dispatcher | `Dispatcher.resolveLine` (`matchBuiltinTokens` before a plugin command path), `Dispatcher.Lookup`, `CommandRegistry.Lookup` | Engine-side RPC handlers (builtins from `RegisterRPCs`) are found before plugin commands | Reused for provider dispatch in the same order: the hidden RPC is looked up by exact name among the builtins, then among the plugin commands (D-10) |
| Command forwarding | `Dispatcher.ForwardToPluginWithPipe`, `forwardRefusal` | Routes a command to its plugin by exact name with an explicit declared operation list, looking in the plugin registry alone; refuses when no running plugin serves it | Reused for a provider whose hidden RPC is a plugin command: it receives the line's declared operations without the selecting stage. Not used for an engine-side hidden RPC, which it cannot find (D-10) |
| Plugin-originated dispatch | `dispatchCommandArgsResponse`, `internalPluginIdentity` (`dispatch.go`) | A plugin's dispatch, authorized against its bus command profile, then forwarded | Preserved: a plugin and the dispatcher still reach a provider's RPC; only an operator's line is refused |
| Protocol names known to the engine | `redistevents.ProtocolIDOf`; `resolveProtocol` (`dispatch_route.go`) | Wire protocol names are looked up, never registered | Followed: a Stage 1 provider's protocol is a name the engine registered (D-1) |
| Retired spellings | (none) | No retired-spelling facility remains in the tree | Does not apply (Ruling 2) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | A provider is reached only through the dispatcher: its engine-side RPC handler, which reaches plugins by command forwarding itself, or its plugin command through `ForwardToPluginWithPipe` (DirectBridge in-process, RPC forked) (D-10); the Stage 1 declaration and its redirect are pure values; AC-4 runs a forked provider |
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "A change under `pkg/` is a change to a published contract." | agrees | `ProtocolProviders` and its SDK alias are added on purpose, with `docs/architecture/api/process-protocol.md` and `pkg/plugin/README.md` edited in the same work |
| `docs/architecture/plugin/plugin-system.md` | One plugin, two ways to reach the bus | `internal/component/plugin/server` (primary design document) | "A design for a plugin feature states which of the reasons above, if any, makes an external plugin behave differently." | agrees | D-8: a compiled-in plugin registers its provider and its redirects from `init()` and an external one at Stage 1, the transport reason the page names; an external provider carries the same members, the redirect included, and both pass child 1's one validator and its registry's collision checks. Each check the Stage 1 entry adds states its reason in D-8: the walk test's judgments (protocol, kinds, redirect keys) because the external plugin arrives after the compiled-in set and after the walk ran; the counts and the why sentence because they bound input read off a connection; the hidden RPC among the message's own commands and hidden in its own module because its modules and commands arrive at Stage 1; a supported family a registered name, or one the same message declares, because the families are fixed by then save those the plugin's own `families` member adds (D-1 follows from the same arrival) |
| `docs/architecture/plugin/plugin-system.md` | One table of Stage 1 checks, and the conformance checker | `internal/component/plugin/server` (primary design document) | "The daemon and a checker therefore cannot disagree about what a valid declaration is." | agrees | The `protocol-providers` entry is isolated, so `JudgeDeclaration` gives the daemon's verdict (AC-2) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A provider declaration is pure data in the Stage 1 message a query-mode program writes, and `JudgeDeclaration` judges it there; nothing starts a run loop |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Every engine operation names the message it carries" | agrees | No engine operation is added: the provider is declared in the existing `declare-registration` and reached through command forwarding; a plugin's own dispatch of a provider RPC is still authorized by its compiled bus command profile |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "a plugin that only an optional dependency edge loads" | agrees | No boot or optional-dependency behavior changes; a refused provider declaration fails Stage 1 as any refused member does |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant is added; the new member grants nothing |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/plugin/server` | "key that declares a value check completes its value from that declaration" | agrees | Each extra key a Stage 1 provider declares carries a registered value kind (AC-2), so it completes from the same registry as a compiled-in key; completion itself is child 1's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "a command path names the subject and stops" | agrees | The protocol is a `\| limit` stage, never a path word; the provider RPC is plumbing an operator cannot type (AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "hands the whole query to the provider the plugin that owns protocol `<p>` registered" | agrees | The amended 2026-11-30 row now states the hand-off this child's forwarding performs: the line selecting the provider goes, after authorization, to the provider's hidden RPC (D-10), the provider's keys and views join the command's on that line alone (child 1's merge), and the answer keeps the command's data format |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "reserve storage for its restart marker before it is needed" | agrees | No storage or restart path changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No `show bgp` change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Each operational subject owns one rich, logically nested data tree" | agrees | A provider's table is materialized only when its `\| limit protocol <p>` selects it (forwarding on demand) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "are standard pipe commands across subjects" | agrees | Provider views are declared views of the selected protocol; no ad-hoc single-key pipe name is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "fits the terminal horizontally" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | The new Stage 1 member is a list of provider entries; no `identity-key` member returns |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Carry both fields with distinct meanings on all five commands" | agrees | No peer-row command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Uniform route payload shape and pipe lookup" | agrees | The forwarding passes the provider's answer unchanged; the envelope is children 3 to 9's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "The plugin declares it where it registers its pipe filters" | agrees | A provider declares no default selector; `show rib`'s selector is `sysrib`'s (child 3) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "When the one word typed after a command names a view that command registers" | agrees | No change to the judgment of one word, which is child 1's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "A word left over after a command's declared grammar" | agrees | The leftover-word refusal stays child 1's; this child carries its source, the registered redirect, at Stage 1 on a provider and on a command, so a word left over after an external owner's command is refused with the fix the owner declared, as for a compiled-in owner (AC-1, D-11); an operator's provider RPC line is refused with a problem, a why and a fix (AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Every command declares, for each of its" | agrees | Every extra key of a Stage 1 provider declares a value kind registered in this build, or the declaration is refused (AC-2, D-8) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Keep it refused as long as the tab completion offers the autocomplete for the family" | agrees | A Stage 1 provider's supported families are registered canonical names or names its own `families` member declares, refused otherwise (AC-2, D-8), so `\| limit family` on its line completes only values the key's type accepts |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | The new member recognises no former spelling, and no refusal here names one (Ruling 2) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "A command may not register a view" | agrees | A provider view named like a child of the command is refused at Stage 1 by child 1's registry when the provider registers through its plugin-owner entry, as the same registry refuses it for a compiled-in owner (AC-2, D-8) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "A configured object whose name is the word of a child command" | agrees | No change to the hiding-word warning |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | No change to the IP-form selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "is pre-processing: it narrows the command's own data" | agrees | The provider receives the line's declared operations in typed order, every `\| limit` before every view as child 1's partition enforces it; the provider narrows its own data |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "The BGP peers are their own subject" | agrees | No `show bgp peer` change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "answers the peer rows themselves, a list, not the overview record" | agrees | No `show bgp peer` change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No `show bgp` summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "the state cell of each peer of" | agrees | No summary rendering change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/server` | "A transition row of" | agrees | No history row change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | A looking-glass query of `show rib \| limit protocol bgp ...` is authorized on the canonical line under the user's identity (AC-6), and the forwarded provider call adds no second authorization that would bypass or override it (D-3) |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "A browser that presents no credential to the web UI" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth-mode change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport change |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/plugin/server` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No listener change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server` | "An authorized operator can commit the first or a later version" | agrees | No fleet change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "keeps the line intact and places an inline" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The bus does not arbitrate between participants" | agrees | The provider registry refuses a second claim of one `(command, protocol)` at registration, as the command registry refuses a second claim of one command name; it is no bus role rule and arbitrates no bus message |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/server` | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/server` | "The BGP RIB resolves next hops against directly connected networks" | agrees | No load or next-hop resolution change |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Start interfaces first, then configured SSH independently of BGP" | agrees | No startup order change; a provider registers inside the existing Stage 1 of its plugin |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | No startup order change |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH change |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Stagger eligible routing protocol starts by one second" | agrees | No startup timing change |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No configuration apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/server` | "Order BGP in the routing configuration apply sequence" | agrees | No configuration apply order change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/server` | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/server` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/server` | "A validation hint whose line is the line that opens a context" | agrees | No editor view change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/server` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/plugin/server` | "refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/plugin/server` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No egress change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/plugin/server` | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB output change |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/component/plugin/server` | "Owing work for a forked system RIB, or any other forked plugin, to decode an address family the daemon implements" | agrees | This child adds no address-family decoding to the system RIB or to any forked plugin: the families a Stage 1 provider declares are judged at Stage 1 (AC-2, D-8) and narrow `\| limit family` only on the line the provider itself answers (D-10) |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/plugin/server` | "Replace `firewall domain-group` with an address group" | agrees | No address-group change |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/plugin/server` | "Move the bounded change log for sourced address groups" | agrees | No address-group history change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change; no `FilterInsertion` change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | A refused provider declaration fails its plugin's Stage 1 as any refused member does; no new start-time refusal |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No essential-service change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-plugin change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "ze keeps only the management plane running" | agrees | No boot failure change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Keep existing plugin failure handling" | agrees | Plugin failure handling is unchanged; a provider is released on the existing release paths (D-7) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "An accepted configuration commit retries every BGP neighbour" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration change; the dispatcher names no protocol |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The built-in profiles judge `show rib` lines as any line, on the canonical line; the forwarded provider call meets no profile (D-3) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/server` | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init --confirm` takes only an explicit answer" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "or `MigrateInterface` RPC exists" | agrees | No interface RPC is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "we should use/store the hash of the yang we pre-compiled" | agrees | The engine module change goes through normal YANG regeneration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The settings a client gives feature X" | agrees | `list protocol-provider` is a member of the Stage 1 input the engine module owns; no client module defines it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The adoption offer is by identity (account and origin)" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Adopting requires the `config set` permission" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The config editor's session verbs are verb first" | agrees | No session verb change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address leaf is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No commit validation change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "One keyword, `none`, may stand alone in any address list" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | No blocking-rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "An address group names each source of its members by the form of its entries" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A list may name a defined empty group alongside other members" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "is refused even beside usable literals or groups" | agrees | No firewall family check change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Equal-length matches on both service lists deny access" | agrees | No service ACL change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "A management access change that would lock out the committing session" | agrees | No management-access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "An address group has at most one membership source among" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "Refuse inversion on an empty placeholder or explicit `none`" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/plugin/server` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No address-group change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No bridge format change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change; the wrapper declares no provider |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The token-position rule for operational commands stays unchanged" | agrees | No token-position change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No config path change |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/server` | "For a declared device that has never connected" | agrees | No fleet change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No listener change |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/plugin/server` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/plugin/server` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "Static policy groups hold values without per-entry expiry" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "restrict each `dynamic` address group to at most one firewall table" | agrees | No firewall change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/plugin/server` | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No firewall change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "An install of Ze that is not a package lives under /usr/local" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "The launcher runs the latest installed version" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "Old versions are kept: installing a version removes no other" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "The version commands take the spelling the CLI grammar requires" | agrees | No version command change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "There is no install.sh" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "Ze does not require root to run" | agrees | No privilege change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "A first-release version directory holds ze alone" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/plugin/server` | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No service unit change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/command` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite or kernel capability check changes; the command-package change is the redirect conversion alone |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/command` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No historical api-flow comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/command` | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper or fixture changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An external plugin's Stage 1 registration carrying `ProtocolProviders`.
- An operator line on any command surface reaching `Dispatcher.Dispatch`: `show rib <p> | ...`, `show rib | limit protocol <p> | ...`, or a provider's hidden RPC typed in full.

### Transformation Path
1. **Stage 1 declaration.** The plugin sends `ProtocolProviders`; each entry names the command, the protocol, its hidden RPC (a command the same message declares), extra `| limit` keys with value kinds, extra views, supported canonical families, and its redirect (ordered `{key, kind, why}` entries). A command entry may carry a `leftover-redirect` of the same entries beside its `default-selector-choices`.
2. **Stage 1 checks.** The `protocol-providers` entry (sink phase, isolated) first calls child 1's exported validator (name bounds of 1-64 bytes, keys and kinds as lowercase tokens, each redirect entry holding a key or a kind, nothing named twice), then runs the checks D-8 lists, each with its reason: the counts and the why sentence (wire input), the protocol, the kinds and the redirect keys (the judgments child 1's walk test makes for an in-tree provider, which a Stage 1 plugin arrives too late for), the families (arrival), the hidden RPC among this message's `Commands` and hidden in the plugin's own module (its commands and modules arrive at Stage 1). The `command-declarations` entry judges a command's `leftover-redirect` in its two existing steps: `rpc.ValidateCommandDeclarations` (in `pkg/`, which imports no child 1 code) judges only what the message answers and no shape rule of child 1's: the count and the why (wire input) and each key among the command's `| limit` keys; then the server's `validateCommandDeclarations` runs child 1's exported validator over the entries (each holds a key or a kind, keys and kinds as lowercase tokens) and asks the value-kind registry whether each kind is registered. The command-redirect rows of the D-8 table give each check's reason. Refusal: problem, why, fix, as every other entry.
3. **Registration (inline).** Under `startupRegistrationMu`, after the pipes, into child 1's registry through its plugin-owner entry under the plugin's name; a collision child 1's registry refuses (duplicate `(command, protocol)`, command not open, a protocol, view or key named like a child, a base view, a base key or a generic operator) is the Stage 1 refusal, and everything this plugin registered is unwound. A command's redirect is converted by this child in `command.PluginCommandDeclarationsFromDecls` into the redirect member child 1 adds to `PluginCommandDeclaration`, entries in declared order (the field exists only once this child's `CommandDecl.LeftoverRedirect` lands), and recorded with its default selector by `RegisterPluginCommandDeclarations` under the same name. Released on the four paths of `releasePluginRegistrations` and by the `OnStop` hook, with the plugin's other command-side declarations.
4. **Reading and authorization.** The line is read once (child 1 judges the words and rewrites `show rib <p>` into `| limit protocol <p>`, placed first among the stages, D-4); `dispatchLine` authorizes the line as read.
5. **Operator refusal of a hidden provider RPC.** An operator's line whose command is a registered provider's RPC, on the builtin path or the plugin-command path, is refused after authorization and before any handler, with the canonical fix.
6. **Forwarding.** When the line's `| limit protocol <p>` selects a registered provider, the dispatcher takes the declared operations with the selecting stage consumed and resolves the provider's hidden RPC by exact name in the order `resolveLine` uses: an engine-side RPC handler (`Dispatcher.Lookup`) is called with a context carrying those operations and its arguments validated against its own leaves, as `dispatchLine` calls a builtin; else a plugin command is reached with `ForwardToPluginWithPipe`; else the line is refused with `forwardRefusal`'s operator error. Otherwise, with no provider selected, the command's own handler runs. The residual chain runs over the answer as for any line. No recursion: the forwarding calls the handler or the plugin command directly, never `Dispatch`, so the line is not read, authorized or provider-selected again; and the hidden RPC's name is not a command open to providers, so whatever it forwards to (for `bgp`, `request bgp rib query-routes` of `bgp-rib` or a hidden `bgp-adj-rib-in` command) is reached by its own distinct name and selects no provider.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin -> engine, Stage 1 registration | `ProtocolProviders` member of `rpc.DeclareRegistrationInput`, declared in `ze-plugin-engine.yang`, judged by the Stage 1 table | No |
| Engine -> engine-side RPC handler, provider dispatch | The hidden RPC found by `Dispatcher.Lookup`, called in the daemon; it reaches its plugins by its own command forwarding, in-process or forked | No |
| Engine -> plugin, provider dispatch | `ForwardToPluginWithPipe` to the provider's hidden RPC when it is a plugin command, in-process or forked | No |

### Changed-Wire Census

**Search evidence:** this child adds one Stage 1 member, one command member, two YANG nodes for members already read, and one refusal; it deletes and reshapes nothing. `git grep -n 'LeftoverRedirect\|ProtocolProvider'` over `pkg internal cmd test` on 2026-12-15 found no occurrence, so no reader of the new members exists yet; `git grep -n default-selector-choices` finds the member only in `pkg/plugin/rpc` (no YANG node). No provider exists before children 4 to 9, so no line in the tree types a provider's RPC. Positive control for the member's neighbour: `rpc.PipeDecl`, read by `validatePipeDecls`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 `protocol-providers` member, its `redirect` included | writer | An external plugin built on `pkg/plugin/sdk` (`sdk.Registration`), including the functional test's plugin | New member | Added. A compiled-in plugin writes none: it registers from `init()` through child 1 (D-8) |
| Stage 1 `protocol-providers` member, its `redirect` included | reader | `internal/component/plugin/server` Stage 1 table, `onRegistration`, `JudgeDeclaration` | New member | Added |
| Stage 1 command `leftover-redirect` member | writer | An external plugin whose command declares `default-selector-choices` | New member | Added. A compiled-in owner registers its redirect from `init()` through child 1 |
| Stage 1 command `leftover-redirect` member | reader | The `command-declarations` entry, `command.PluginCommandDeclarationsFromDecls`, `RegisterPluginCommandDeclarations` | New member | Added |
| Stage 1 command `default-selector-choices` member | writer | An external plugin on `pkg/plugin/sdk` (`rpc.CommandDecl.DefaultSelectorChoices`) | Existing member; `ze-plugin-engine.yang` declares no node for it | Preserved on the wire; the module gains the node that declares it (AC-9) |
| Stage 1 command `default-selector-choices` member | reader | `rpc.ValidateCommandDeclarations`, the server's `validateCommandDeclarations`, `command.declaredSelector` | Existing reader | Preserved |
| Operator line naming a provider's hidden RPC | writer | Every operator surface (CLI, SSH, web, REST, gRPC, MCP) sending a typed line to `Dispatcher.Dispatch` | No provider exists today, so no such line exists in the tree | Refused with the canonical fix (AC-5) |
| Operator line naming a provider's hidden RPC | reader | `Dispatcher.Dispatch`, plugin-command path | Today a hidden command runs when typed in full (`RegisteredCommand.Hidden`) | Refused for a provider's RPC only |

### Integration Points
- The Stage 1 check table (`stage1_checks.go`) and `JudgeDeclaration`.
- `onRegistration` registration and unwinding; `releasePluginRegistrations` and the `OnStop` hook.
- Child 1's provider registry, its validator and its plugin-owner entries (provider, command redirect), read by the Stage 1 entries, the forwarding and the operator refusal.
- `Dispatcher.dispatchLine`, after authorization and before the handler; `Dispatcher.Lookup` and `CommandRegistry.Lookup`, in that order, for the hidden RPC.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Forwarding runs after the line is read and authorized in `dispatchLine` |
| No unintended coupling (components stay isolated) | Yes | The dispatcher reads child 1's registry; it names no protocol, no command and no RPC; the fix is built from the registered entry |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: the check table, the pipe-declaration lifetime, `ForwardToPluginWithPipe`, line-as-read authorization, child 1's validator |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane command answers only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | An external plugin declares its provider; the engine stores it in the registry |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes, to prove at review | The operator refusal and the forwarding read the provider registry; no list names a protocol or an RPC |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | An authorization entry naming `show rib \| limit protocol bgp` matches, at a word boundary, the typed tokens of `show rib \| limit protocol bgp \| advertised` | `DispatchLine.TypedTokens` carries the chain as pipe tokens for authorization (`dispatch_line.go`; `isAuthorized` comment in `command.go`) | A pipe-stage deny entry never matches; `internal/component/authz` joins Subsystems changed | AC-6 | confirmed: `TestProtocolProviderAuthorizedOnCanonicalLine` (`internal/component/plugin/server/protocol_provider_forward_test.go`) denies all four spellings with one entry naming `show rib \| limit protocol <p>`; `test/plugin/show-rib-external-provider.ci` seq 8-10 refuse `noc`'s three spellings through the daemon, and the red walk's break of the authorization input (the line as typed in place of the line as read) turns seq 8 red |
| A-2 | Child 1's reading of the line places the provider-selecting `\| limit protocol <p>` first among the stages of the line as read (D-4) | Umbrella D-1 (`show rib <p>` and `show rib \| limit protocol <p>` give identical answers and authorization) | A deny entry fails open for `show rib \| limit family ipv4/unicast \| limit protocol bgp` | AC-6 | confirmed: `readDispatchLine` (`internal/component/command/dispatch_line.go`) calls `protocolFirstLine` (`provider_merge.go`) after `judgeDeclaredLimits` and reads the moved line again, so the line as read holds the protocol stage first; `TestProtocolProviderAuthorizedOnCanonicalLine` exercises it through authorization |
| A-3 | `ForwardToPluginWithPipe` performs no authorization of its own | `command.go`: it looks the command up and routes it | The forwarded call is judged on the hidden RPC's path, and a profile allowing `show rib` is refused | AC-6 | confirmed: `Dispatcher.ForwardToPluginWithPipe` (`internal/component/plugin/server/command.go`) is a `registry.Lookup` then `routeToProcessWithEvents`, and neither body calls an authorizer |
| A-4 | Child 1 offers a command owner's redirect an owner-keyed registration withdrawn with the owner (as `RegisterPluginCommandDeclarations` records a selector), and its exported validator's redirect-shape check can judge a command's redirect alone | Child 1 C-1 and C-5 (one validator for both transports), its A-3 (child 2 carries the redirect through Stage 1); child 1's Existing Mechanisms `PluginCommandDeclaration` row and AC-1 add the owner-keyed form beside the in-tree `command.RegisterLeftoverRedirect`, recorded by `RegisterPluginCommandDeclarations` and withdrawn by `UnregisterPluginCommandDeclarations` | An external command's redirect has no owner to be withdrawn with, or is judged by a second copy of the shape rule | AC-1, AC-2, AC-3 | confirmed: `RegisterPluginCommandDeclarations` (`internal/component/command/command_scope.go`) runs `ValidateLeftoverRedirect` over every declaration, then records the redirect with `leftoverRedirectRegistry.declareFor(owner, ...)`; `UnregisterPluginCommandDeclarations` withdraws it; `ValidateLeftoverRedirect` (`leftover_redirect.go`) takes one redirect alone |
| A-5 | An engine-side handler called by the forwarding reads the declared operations from its context, as a builtin called by `dispatchLine` does | `forwardRibRoutes` reads `validated.PipeOperations()` then `ctx.PipeOperations()` (`rib.go`); `dispatchLine` sets `ctx.pipeOperations` (`command.go`) | The `bgp` provider answers the unnarrowed table | AC-7 | confirmed: `forwardRibRoutes` (`internal/component/bgp/plugins/cmd/rib/rib.go`) reads `validated.PipeOperations()` then `ctx.PipeOperations()`, and `Dispatcher.forwardToProvider` (`provider_forward.go`) sets both |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A third-party plugin claims a provider slot another plugin owns, or names a child or a view of the command | AC-2 | Child 1's registry refuses; the first owner keeps the slot; the refused plugin's registrations are unwound |
| R-2 | A deny entry fails open because the protocol stage sits after another `\| limit` | AC-6 | D-4 |
| R-3 | An operator reaches a provider's table outside `show rib`, past its authorization | AC-5 | The operator path refuses a provider's RPC |
| R-4 | A provider outlives its plugin and a line is forwarded to an RPC nobody serves | AC-3 | Release on the four paths and by the `OnStop` hook |
| R-5 | A provider whose hidden RPC is engine-side (the `bgp` provider of child 4) is looked up among plugin commands only and answers `forwardRefusal` | AC-7 | D-10: builtins first, then plugin commands |
| R-6 | The forwarding re-enters provider selection and loops | AC-7 | D-10: the forwarding calls the handler or plugin command directly, never `Dispatch`; the hidden RPC's name is distinct and is no command open to providers |
| R-7 | An external provider or command lacks the redirect a compiled-in one registers, so its leftover word gets no fix | AC-1 | The redirect members on `ProtocolProviderDecl` and `CommandDecl` (D-11) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | External plugins' Stage 1 handshake (a check refusing too much), `show rib <p>` dispatch for every provider, operator authorization of `show rib` lines |
| How is it reverted? | Standard revert of the implementation commit; no persisted state |
| Who else touches this path? | Child 1 (registry, validator, reading of the line), child 3 (`show rib` open to providers), children 4 to 9 (in-tree providers forwarded here) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| External plugin declaring `ProtocolProviders` at Stage 1 | -> | Stage 1 check, registration into child 1's registry | `TestStage1ProtocolProviderDeclared` |
| `show rib <p> \| ...` typed by an operator, with an external provider for `<p>` | -> | Authorization on the line as read, forwarding to the hidden RPC | `test/plugin/show-rib-external-provider.ci` |
| A line selecting a provider whose hidden RPC is an engine-side RPC handler | -> | Hidden RPC resolution, builtins first | `TestProtocolProviderEngineSideRPC` |
| A provider's hidden RPC typed by an operator | -> | Operator refusal | `TestProviderHiddenRPCRefusedWhenTyped`, `test/plugin/show-rib-external-provider.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An external plugin declares, at Stage 1, a provider on a command open to providers for a protocol the engine registered, naming a hidden RPC it declares, extra keys typed by registered value kinds, extra views, canonical families and a redirect (an entry with a key and a kind, an entry with a key alone, an entry with a kind alone naming no key, each with a why); and a command of its own with `default-selector-choices` and a `leftover-redirect` | The provider passes the `protocol-providers` entry and is registered in child 1's registry under the plugin's name with its redirect in declared order; the command's redirect passes the `command-declarations` entry, is converted by `command.PluginCommandDeclarationsFromDecls` into the `PluginCommandDeclaration` redirect member with every entry's key, kind and why in declared order (none dropped, none reordered, an entry with a kind alone kept with no key), and is recorded with its selector under the plugin's name; a leftover word on the command and on `<command> <p>` gets the fix child 1's refusal builds from the declared redirect, as it does for a compiled-in owner's; `JudgeDeclaration` gives the same verdict for the same program not started | None |
| AC-2 | Stage 1 declarations each with one fault. Child 1's validator: an empty or 65-byte protocol name; a key or a kind not matching `[a-z][a-z0-9-]*`; a duplicate key or view; a redirect entry with neither key nor kind. The `protocol-providers` entry: 17 provider entries, 17 keys, 33 views, 17 families, 17 redirect entries, an empty or 513-byte why or one holding a control character (wire input); a protocol the engine did not register, a key or redirect kind no package registers, a redirect key neither the base command nor the provider declares (the walk test's judgments); a family neither registered nor declared by the same message (arrival); a hidden RPC the message does not declare, a hidden RPC not hidden in the plugin's module (Stage 1 commands and modules). The `command-declarations` entry, on a command's `leftover-redirect`: in `rpc.ValidateCommandDeclarations`, 17 entries, an empty or 513-byte why or one holding a control character (wire input), a key the command's `\| limit` does not declare (the walk test's judgment); in the server's `validateCommandDeclarations`, an entry with neither key nor kind and a kind that is not a lowercase token (child 1's validator), and an unregistered kind (the walk test's judgment). Child 1's registry at registration: duplicate `(command, protocol)`, protocol, view or key named like a child, a base view, a base key or a non-overridable generic operator, command not open to providers | Each refused at Stage 1 with a problem, a why and a fix, by the check D-8 assigns it; every fault that needs no live registry gets the same verdict from `JudgeDeclaration`; the first owner keeps its slot; nothing the refused plugin declared stays registered | None |
| AC-3 | A plugin that registered a provider fails its startup at a later stage, is removed from the config, is restarted, or ends with no successor; the daemon stops | On each path its provider is released with its other command-side declarations; a restarted plugin's Stage 1 declaration registers it again; a line selecting the protocol while it is released runs as for a protocol with no provider | None |
| AC-4 | `show rib <p>` and `show rib \| limit protocol <p> \| <view>` with a registered provider, the provider in-process and forked | Each is forwarded after authorization to the provider's hidden RPC, which receives the line's declared operations in typed order without the selecting `\| limit protocol` stage; both spellings give identical answers; bare `show rib` and a protocol with no provider run the command's own handler | None |
| AC-5 | An operator types a registered provider's hidden RPC in full, once for a plugin-command RPC and once for an engine-side RPC | Each refused after authorization and before any handler runs, with a problem, a why and the fix `show rib \| limit protocol <p>`; the same RPC reached by the dispatcher's forwarding answers, and the plugin-command RPC reached by a plugin's dispatch (`internalPluginIdentity`) answers | None |
| AC-6 | An authorization profile allows `show rib` and denies `show rib \| limit protocol <p>`; the operator runs `show rib <p>`, `show rib \| limit protocol <p>`, `show rib <p> \| <view>`, and `show rib \| limit family ipv4/unicast \| limit protocol <p>` | All four are refused by the deny entry, because authorization judges the canonical line with the protocol stage first; `show rib` and `show rib \| best` stay allowed; a profile allowing `show rib` alone runs `show rib <p>` with no entry for the hidden RPC | None |
| AC-7 | A test provider registered in-tree whose hidden RPC is an engine-side RPC handler (registered through `RegisterRPCs`, no plugin command of that name), which records the context's declared operations and forwards to a test plugin command by `ForwardToPlugin`; the line `show rib <p> \| limit family ipv4/unicast \| <view>` | The dispatcher finds the hidden RPC among the builtins and calls its handler once, with the declared operations in typed order and the selecting `\| limit protocol` stage consumed; the handler's forwarded plugin command answers once and no provider is selected again; with the engine handler unregistered and no plugin command of the name, the line is refused with `forwardRefusal`'s operator error | None |
| AC-8 | A provider whose hidden RPC is a plugin command (no builtin of that name), in-process and forked; and a name held by both a builtin and a plugin command | The plugin command is reached through `ForwardToPluginWithPipe` with the same operations AC-4 states; where both hold the name, the builtin answers, the order `resolveLine` uses for a typed line | None |
| AC-9 | `ze-plugin-engine.yang` after this work | `list protocol-provider` (with `list redirect`) sits beside `list pipe`; `list command` declares `default-selector-choices` and `leftover-redirect`; each node carries the bound its Go validator enforces (token pattern and 1..64 length, `max-elements`, why length 1..512) and states, as `list pipe` does, that the engine registers the member under the plugin's name and removes it when the plugin stops | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | A third-party plugin author exposes a routing table on `show rib` | Stage 1 `ProtocolProviders` -> check table -> registry; `show rib <p>` -> forwarding -> the plugin's hidden RPC | `test/plugin/show-rib-external-provider.ci` |
| 2 | An administrator denies one protocol's table to a profile | `show rib <p>` read as `show rib \| limit protocol <p>` -> authorization refuses | `TestProtocolProviderAuthorizedOnCanonicalLine`, `test/plugin/show-rib-external-provider.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestStage1ProtocolProviderDeclared` | AC-1: a valid declaration, its redirect included, registers under the plugin's name; `JudgeDeclaration` agrees | |
| `TestPluginCommandDeclarationsCarryRedirect` | AC-1: in `internal/component/command`, `PluginCommandDeclarationsFromDecls` over a command with choices and a three-entry `LeftoverRedirect` (key and kind, key alone, kind alone) answers a declaration whose redirect member holds the three entries with their whys in declared order, beside the `SelectByFirstAccepting` selector; a command with no redirect answers an empty member | |
| `TestStage1CommandLeftoverRedirect` | AC-1, AC-2: a command's `leftover-redirect` beside its choices is recorded under the plugin's name and read by child 1's leftover refusal; each of its faults refused by the `command-declarations` entry | |
| `TestStage1ProtocolProviderRefusals` | AC-2: every fault, refused with problem, why, fix by the check D-8 assigns it; the isolated faults judged alike by `JudgeDeclaration`; unwinding of the refused plugin's registrations | |
| `TestProtocolProviderReleasedWithPlugin` | AC-3: each of the four paths and the daemon stop | |
| `TestProtocolProviderForwarding` | AC-4: forwarding through `Dispatcher.Dispatch` on a test command opened to providers through child 1's API, the selecting stage consumed, declared operations in typed order, in-process and over the RPC transport; no provider runs the command's handler | |
| `TestProviderHiddenRPCRefusedWhenTyped` | AC-5: operator refusal with the canonical fix; plugin dispatch and forwarding still answer | |
| `TestProtocolProviderAuthorizedOnCanonicalLine` | AC-6: the four lines denied by one entry; `show rib` and `show rib \| best` allowed; no authorization on the hidden RPC's path | |
| `TestProtocolProviderEngineSideRPC` | AC-7: an engine-side hidden RPC called once with the declared operations, its forward answering once, no second provider selection; `forwardRefusal` when neither kind holds the name | |
| `TestProtocolProviderPluginCommandRPC` | AC-8: a plugin-command hidden RPC reached in-process and forked; a name both kinds hold answered by the builtin | |
| `TestEngineModuleDeclaresProviderAndRedirect` | AC-9: the engine module's nodes and their bounds, read from the embedded module | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Protocol name length | 1-64 bytes | 64 | 0 (empty) | 65 |
| Extra keys per provider | 0-16 (as `PipeDecl.Keys`) | 16 | N-A | 17 |
| Extra views per provider | 0-32 (as `validatePipeDecls`) | 32 | N-A | 33 |
| Provider entries per plugin | 0-16 | 16 | N-A | 17 |
| Supported families per provider | 0-16 | 16 | N-A | 17 |
| Redirect entries per provider or per command | 0-16 | 16 | N-A | 17 |
| Redirect why sentence length | 1-512 bytes (as an example's summary) | 512 | 0 (empty) | 513 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-external-provider` | `test/plugin/` | AC-1, AC-4 (forked), AC-5, AC-6, stories 1 and 2: an external SDK test plugin declares a provider for a registered protocol no in-tree plugin provides; `show rib <p>` answers its rows; typing its RPC is refused; a profile denying `show rib \| limit protocol <p>` refuses `show rib <p>`. Runs once child 3 has opened `show rib` to providers (D-2) | pass, promoted to `test/plugin/` (2026-12-16, main thread): fixture unit tests `TestShowRIBProviderDeclarationJudged` and `TestShowRIBProviderAnswerEchoesItsPipe` green; lint clean on the new fixture files (the package's other findings predate this work); draft run PASS (2.6s); stress-repro of 80 invocations under load, 80 PASS, no flake reproduced; red walk by `./le test redwalk` (Go overlay) of three breaks, each red at its own step and green once restored: forwarding to the provider disabled on both dispatch paths, red at seq 2 (the await of the provider's next hop); `hiddenProviderRefusal` made to answer nil, red at seq 7 (the typed hidden command exits 0); authorization fed the line as typed instead of the line as read, red at seq 8 (noc's `show rib fakeredist` allowed) |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes; the plugin protocol change is internal to Ze.

## Subsystems changed
- `internal/component/plugin/server` - the `protocol-providers` Stage 1 entry, the redirect checks of the `command-declarations` entry, registration with unwinding, release with the plugin, forwarding of a provider-selecting line with the hidden RPC resolved builtins first, operator refusal of a provider's hidden RPC on both paths, no second authorization of the forwarded call
- `pkg/plugin/rpc` - the `ProtocolProviders` member of `DeclareRegistrationInput`, its `ProtocolProviderDecl` type, the `RedirectEntryDecl` type, `CommandDecl.LeftoverRedirect`, and its message-only judgment in `ValidateCommandDeclarations`
- `pkg/plugin/sdk` - the `ProtocolProviderDecl` and `RedirectEntryDecl` aliases
- `internal/component/command` - narrowly, the conversion in `PluginCommandDeclarationsFromDecls` of a Stage 1 command's `LeftoverRedirect` into the redirect member child 1 adds to `PluginCommandDeclaration` (child 1's Existing Mechanisms `PluginCommandDeclaration` row and AC-1), in declared order, as `declaredSelector` converts its choices; nothing else of the package
- `internal/core/ipc/yang` - `list protocol-provider` (with `list redirect`), and `list default-selector-choices` and `list leftover-redirect` under `list command`, in `rpc declare-registration` of `ze-plugin-engine.yang`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `list protocol-provider` with its `list redirect`, and `list default-selector-choices` and `list leftover-redirect` under `list command`, in the engine module's `declare-registration` (AC-9) |
| YANG validation constraints | Yes | Bounds of the lists and their leaves, as for `list pipe`, equal to the Go validators' (AC-9) |
| YANG custom validators | N-A | The Stage 1 table judges the declaration |
| CLI commands/flags | N-A | No command added; `show rib`'s grammar is children 1 and 3 |
| CLI grammar (keyword before value) | N-A | No command added |
| Editor autocomplete | N-A | Child 1 |
| Functional test for new RPC/API | Yes | `show-rib-external-provider` |
| Pipe completeness | N-A | The provider's answer passes through the existing residual chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | Stage 1 refusals use the table's refusal log lines |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | The `show rib` feature page belongs to children 3 to 9 |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` (the Stage 1 member) |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | No | None |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/plugin/plugin-system.md` (the check table), `docs/plugin-development/commands.md`, `docs/plugin-development/protocol.md`, `pkg/plugin/README.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `internal/component/plugin/README.md` (provider forwarding in the dispatcher) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/features/spec-show-rib-2-plugin-declaration.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | None |

## Design presentation

### What changes

- **Stage 1 `ProtocolProviders`:** an external plugin declares a provider as data, its leftover-word redirect included, judged by one new entry of the Stage 1 table with child 1's validator and the Stage 1 checks D-8 lists, registered into child 1's registry, and released with the plugin.
- **Stage 1 command redirect:** a command declares its leftover-word redirect beside its default-selector choices, judged and recorded as the choices are.
- **Forwarding in the dispatcher:** a line whose `| limit protocol <p>` selects a provider goes, after authorization, to that provider's hidden RPC, found among the engine-side RPC handlers first and then among the plugin commands.
- **Hidden provider RPCs:** reachable by the dispatcher (and a plugin command by plugins), refused to an operator with the canonical fix.
- **Engine YANG:** the new members, and the `default-selector-choices` node the module lacked.
- **Canonical-line authorization:** the line as read, with the protocol stage first, is what authorization judges.

### Before and after

| Situation | Before | After |
|-----------|--------|-------|
| An external plugin wants its table on `show rib` | No Stage 1 member says so; only a command of its own path | `ProtocolProviders` at Stage 1, judged by the table, registered under its name, released with it |
| `show rib <p>` with a provider for `<p>` | No provider mechanism | Forwarded after authorization to the provider's hidden RPC (engine-side handler first, then plugin command), the selecting stage consumed |
| A word left over after an external plugin's command or provider | No Stage 1 member carries a redirect, so the fix cannot name the owner's key | The fix comes from the redirect the plugin declared at Stage 1, as for a compiled-in owner |
| An operator types a provider's hidden RPC | A hidden command runs when typed in full | Refused with the fix `show rib \| limit protocol <p>` |
| A profile denies `show rib \| limit protocol <p>`; the operator types `show rib \| limit family ipv4/unicast \| limit protocol <p>` | (no provider existed) | Refused: the line as read puts the protocol stage first (D-4) |

### Decisions

| ID | Decision | Source |
|----|----------|--------|
| D-1 | A Stage 1 provider's protocol is a name the engine registered (`redistevents` lookup, never registration), as for route installation; a third-party protocol name has no provider. The reason for the difference with a compiled-in plugin is the one the plugin-system page names: the external plugin arrives after the compiled-in set, which fixes the protocol names | `resolveProtocol` (`dispatch_route.go`); `docs/architecture/plugin/plugin-system.md`, "One plugin, two ways to reach the bus" |
| D-2 | This child's code lands before child 3, which depends on its forwarding; its closure waits for child 3, because its functional test needs `show rib` open to providers. Until then the unit tests drive `Dispatcher.Dispatch` with a test command opened to providers through child 1's API | `ai/rules/principles.md` (done means a user reaches the behavior through the real entry point); `ai/META-DECISIONS.md` (commit known work in increments) |
| D-3 | The forwarded provider call is not authorized again: the operator's authorization is the one on the canonical line; the hidden RPC's path and its read-only flag never meet the operator's profile | Umbrella D-8 |
| D-4 | The line as read places the provider-selecting `\| limit protocol <p>` first among its stages, so a deny entry naming `show rib \| limit protocol <p>` matches wherever the operator typed the stage. **Child 1 owes** this in its reading of the line (`command.ReadDispatchLineWith`); this child's AC-6 proves it | Umbrella D-1 (identical authorization); R-2 |
| D-5 | The SDK exposes the member by type alias, with no builder | The alias of every Stage 1 member (`sdk_types.go`); "The SDK stays generic"; `ai/rules/simplicity.md` |
| D-7 | A Stage 1 provider lives as the plugin's pipe declarations live: registered under the plugin's name, released on the four paths of `releasePluginRegistrations` and by the `OnStop` hook; while it is released, the protocol is one with no provider (child 3's AC-3) | `ze-plugin-engine.yang` `list pipe` ("removes it when the plugin stops"); `restart.go` |
| D-8 | A compiled-in plugin registers its provider and its redirects from `init()` through child 1 and sends no `ProtocolProviders` at Stage 1; one that did would be refused by child 1's registry as a duplicate `(command, protocol)`, so nothing is declared twice. An external provider carries the same members, the redirect included, and passes the same code a compiled-in one passes: child 1's exported validator (name bounds of 1-64 bytes, keys and kinds as lowercase tokens, each redirect entry holding a key or a kind, nothing named twice) and child 1's registry collision checks at registration. Child 1's validator judges nothing more, so every other Stage 1 refusal of AC-2 is a check of this child, listed in "Stage 1 checks of a provider declaration" below, each with the reason the plugin-system page admits for judging an external plugin there: the input arrives over a connection (bounds), or the plugin arrives after the compiled-in set and after child 1's registry walk test ran (the walk's judgments, the families), or its commands and modules arrive at Stage 1 | "One plugin, two ways to reach the bus" ("What either one declares is judged by the same code", and the reasons a rule for an external plugin alone may have); child 1, "Registration" (its validator, its registry, its walk test) |
| D-9 | The operator refusal's fix names the canonical pipe form `show rib \| limit protocol <p>`, built from the registered entry, not the one-word form | `docs/architecture/api/commands.md`, 2026-12-09 (the pipe stays the canonical spelling) |
| D-10 | The provider's hidden RPC is resolved as the dispatcher resolves any command: by exact name among the engine-side RPC handlers (`Dispatcher.Lookup`) first, then among the plugin commands (`CommandRegistry.Lookup`), the order `resolveLine` uses for a typed line. An engine-side handler is called with a context carrying the line's declared operations without the selecting stage and arguments validated against its own leaves; a plugin command is reached with `ForwardToPluginWithPipe` and the same operations; a name neither holds answers `forwardRefusal`'s operator error. There is no recursion: the forwarding never calls `Dispatch`, so the line is not read, authorized or provider-selected again, and the hidden RPC's name is distinct from the command open to providers, so what its handler forwards to (for `bgp`, the engine-side `request bgp rib provider-query` of child 4 routes `\| adj-rib-in` and `\| pre-policy` to `bgp-adj-rib-in` and every other line by `ForwardToPlugin` to `bgp-rib`'s plugin command `request bgp rib query-routes` of child 5) is reached by its own name and selects no provider | `resolveLine`, `ForwardToPluginWithPipe` (`command.go`); a compiled-in plugin's command is a builtin forwarding to its plugin command (`stage1_commands.go`); independent review of 2026-12-15, R1 |
| D-11 | A command's leftover-word redirect crosses Stage 1 as `CommandDecl.LeftoverRedirect`, beside `DefaultSelectorChoices` and of the same `{key, kind}` shape plus the why sentence, judged by the `command-declarations` entry in its two steps: `rpc.ValidateCommandDeclarations` judges the count, the why and each key among the command's `\| limit` keys, and the server's `validateCommandDeclarations` runs child 1's exported validator for the entry shape, then the value-kind registry, so no rule of child 1's validator is written in `pkg/` (the command-redirect rows of the D-8 table); it is recorded with the command's default selector under the plugin's name, withdrawn with it. **Child 1 owes** the owner-keyed registration of a command's redirect (the redirect member of `PluginCommandDeclaration`, written by `RegisterPluginCommandDeclarations` and taken back by `UnregisterPluginCommandDeclarations`, its Existing Mechanisms `PluginCommandDeclaration` row and AC-1) and its validator's redirect-shape check callable on a command's redirect alone, as it owes D-4 (A-4). **This child owns** filling that member: `command.PluginCommandDeclarationsFromDecls` converts `CommandDecl.LeftoverRedirect` into it, entries in declared order, beside `declaredSelector`'s conversion of the choices, because the source field exists only once this child lands (AC-1, `TestPluginCommandDeclarationsCarryRedirect`) | Child 1 C-1 (the redirect is a pure value Stage 1 carries), C-5 (one validator for both transports); the `default-selector-choices` route (`command_declarations.go`, `validateCommandDeclarations`, `command_scope.go`) |

#### Stage 1 checks of a provider declaration (D-8)

| Check | Where it runs | Reason it runs at Stage 1 |
|-------|---------------|---------------------------|
| Name bounds (1-64 bytes), keys and kinds as lowercase tokens, each redirect entry holds a key or a kind, no key or view named twice | Child 1's exported validator, called first by the `protocol-providers` entry | None of its own: the same validator judges an in-tree provider |
| At most 16 provider entries per message, 16 keys, 32 views, 16 families and 16 redirect entries per provider; a why of 1-512 bytes with no control character | `protocol-providers` entry, isolated | A bound on wire input: the declaration is read off a connection, as `PipeDecl` keys and `validatePipeDecls` bound the pipes |
| The protocol is a name `redistevents` registered (lookup, never registration) | `protocol-providers` entry, isolated | The plugin arrives after the compiled-in set, which fixed the protocol names, and after child 1's walk test judged the in-tree providers' protocols (D-1, `resolveProtocol`) |
| Each key kind and redirect kind is registered (`command.LookupValueKind`) | `protocol-providers` entry, isolated | The walk test judges in-tree kinds after every `init()`; a Stage 1 plugin arrives after it ran, as `validateCommandDeclarations` already judges a Stage 1 choice's kind |
| Each redirect key is a key of the base command's `\| limit` set or one of the provider's extra keys | `protocol-providers` entry, isolated | The walk test judges it for in-tree providers; a Stage 1 plugin arrives after it ran |
| Each supported family is a registered canonical name or one the same message's `families` member declares | `protocol-providers` entry, isolated | The plugin arrives after the compiled-in set, whose families are fixed by then save those its own `families` member registers at Stage 1 |
| The hidden RPC is a command of this message's `commands` | `protocol-providers` entry, isolated | Its commands arrive at Stage 1: an external plugin reaches the engine only through the commands it declares, while child 1's walk judges an in-tree hidden command against the recorded command paths |
| The hidden RPC's node in the plugin's own module carries `ze:hidden` | `protocol-providers` entry, isolated, reading the modules as `refuseUnservedCommandNodes` reads them | Its modules arrive at Stage 1; a compiled-in module is judged when ze is built, the split the existing check states |
| Duplicate `(command, protocol)`; command not open to providers; a protocol, view or key named like a child, a base view, a base key or a non-overridable generic operator | Child 1's registry, through its plugin-owner entry, inline in `onRegistration` | None of its own: the same registry refuses an in-tree provider; it needs the live registry, so `JudgeDeclaration` answers it unjudged |
| Command redirect: each entry holds a key or a kind, keys and kinds as lowercase tokens | Child 1's exported validator, called by the server's `validateCommandDeclarations` (`command-declarations` entry, isolated) | None of its own: the same validator judges an in-tree owner's redirect; it runs in the server step because `pkg/plugin/rpc` cannot call it |
| Command redirect: at most 16 entries; a why of 1-512 bytes with no control character | `rpc.ValidateCommandDeclarations` (`command-declarations` entry, isolated) | A bound on wire input: the declaration is read off a connection |
| Command redirect: each key is a key of the command's own `\| limit` operation in this message | `rpc.ValidateCommandDeclarations` (`command-declarations` entry, isolated) | Child 1's walk test judges an in-tree owner's redirect keys after every `init()`; a Stage 1 plugin arrives after it ran, and the message alone answers it, as it answers a choice's key |
| Command redirect: each kind is registered (`command.LookupValueKind`) | The server's `validateCommandDeclarations` (`command-declarations` entry, isolated) | The walk test judges in-tree kinds after every `init()`; a Stage 1 plugin arrives after it ran, as the same step already judges a choice's kind |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Collision and shape checks written again in the Stage 1 validator | Two copies of one rule; child 1's validator answers both transports (D-8) |
| `sysrib`'s handler forwarding to the provider | `sysrib` would dispatch on a protocol (umbrella I-1) and could not when forked; the dispatcher already owns forwarding |
| Letting a Stage 1 plugin register a new protocol name | Pollutes the process-global registry from plugin input (`resolveProtocol`) |
| Reordering the tokens in the dispatcher only for authorization | Authorization and audit would name two lines; the line as read is the one canonical form (D-4) |
| An SDK builder for providers | No other Stage 1 member has one (D-5) |
| Keeping a released provider's entry so a line gets `forwardRefusal` | A second lifetime beside the pipe declarations' (D-7) |
| Forwarding with `ForwardToPluginWithPipe` alone | It looks among the plugin commands only, so the `bgp` provider's engine-side hidden RPC would answer `forwardRefusal` (D-10, R-5) |
| Dispatching the hidden RPC as a typed line through `Dispatch` | The line would be read and authorized a second time on the hidden RPC's path (D-3), meet the operator refusal (AC-5), and could select a provider again (R-6) |
| Plugin commands before engine-side handlers | The reverse of the order a typed line resolves in, so one name would reach two handlers depending on the route (AC-8) |
| A Stage 1 provider or command with no redirect, the fix derived by the engine | Child 1 replaced every derived fix by a registered redirect; an external owner would be the one owner whose leftover word gets no owner-declared fix, a difference with no transport or arrival reason |
| Child 1's validator owning the Stage 1 bounds and family check | The bounds exist because the input crosses a connection, and the family and kind lookups because the plugin arrives late; an in-tree provider has neither reason, and its checks after every `init()` are the walk test's |

### Documents departed from

None live: this design departs from no page.

History: the 2026-11-30 row of `docs/architecture/api/commands.md` ("A pipe operation works on the answer of the command before it") was once departed from, because a line whose `| limit protocol <p>` selects a provider is answered by the provider's hidden RPC, which this child's forwarding reaches. Child 1 amended that row, as the umbrella's "Documents departed from" assigned, and it now carries the provider hand-off, so the Design documents table holds an `agrees` verdict for it and no departure remains.

### Choices for Thomas

None open.

## Implementation Steps

1. **Phase: wire and YANG** -- `ProtocolProviderDecl` with its `Redirect`, `RedirectEntryDecl`, the `ProtocolProviders` member, `CommandDecl.LeftoverRedirect` and its message-only judgment in `ValidateCommandDeclarations`, the SDK aliases, and in the engine module `list protocol-provider` with `list redirect`, `list default-selector-choices` and `list leftover-redirect`.
   - Tests: `TestEngineModuleDeclaresProviderAndRedirect`, `TestStage1ProtocolProviderDeclared` (red until phase 2)
2. **Phase: Stage 1 entries, registration and release** -- the `protocol-providers` table entry with child 1's validator first and then each check D-8 lists, the redirect kind check in `validateCommandDeclarations`, registration through child 1's plugin-owner entries under `startupRegistrationMu` with unwinding, release with the plugin.
   - Tests: `TestStage1ProtocolProviderDeclared`, `TestPluginCommandDeclarationsCarryRedirect`, `TestStage1CommandLeftoverRedirect`, `TestStage1ProtocolProviderRefusals`, `TestProtocolProviderReleasedWithPlugin`
3. **Phase: dispatcher** -- forwarding after authorization with the hidden RPC resolved builtins first (D-10), operator refusal of a provider's RPC on both paths.
   - Tests: `TestProtocolProviderForwarding`, `TestProtocolProviderEngineSideRPC`, `TestProtocolProviderPluginCommandRPC`, `TestProviderHiddenRPCRefusedWhenTyped`, `TestProtocolProviderAuthorizedOnCanonicalLine`
4. **Phase: docs** -- the pages of the Documentation Update Checklist.
5. **Phase: functional proof after child 3 lands** -- `show-rib-external-provider`.
   - Progress (2026-12-16): done. The fixture plugin (`internal/test/fixture`: `show_rib_provider_fixture.go`, `register_show_rib_provider.go`, `show_rib_provider_fixture_test.go`), the test `test/plugin/show-rib-external-provider.ci` and its paragraph in `docs/functional-tests.md` are written; the main thread ran the evidence the Functional Tests row records (fixture unit tests green, lint clean on the new files, draft PASS, 80 of 80 PASS under load, three-break red walk red at seq 2, 7 and 8 and green restored) and promoted the test to `test/plugin/`. Committed in 1b91eb712e.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-9 each at file:line |
| Correctness | Every Stage 1 check is child 1's code or a row of "Stage 1 checks of a provider declaration" with its reason, and no rule of child 1's validator is written twice; forwarding after authorization; no second authorization; the hidden RPC resolved builtins first, never through `Dispatch` |
| Naming | `protocol-providers` (JSON, YANG) kebab-case |
| Data flow | Protocol dispatch in the dispatcher only |
| Operator errors and doctor codes | Every refusal has a problem, a why and a fix naming a living spelling (umbrella I-6) |
| Rule: no-layering | One registration path per plugin kind (D-8); one lookup order for a hidden RPC (D-10) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Stage 1 members (provider, redirects), entries, registration and release | AC-1..AC-3 unit tests |
| Forwarding, refusal, canonical authorization | AC-4..AC-8 unit tests and `show-rib-external-provider` |
| Engine YANG | AC-9 unit test |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | AC-6: one canonical line, protocol stage first; no fail-open order; no second authorization on the hidden path |
| Input validation | AC-2: every Stage 1 field bounded and typed before anything is stored, the redirect's why sentence included (it reaches operators' terminals) |
| Exposure | AC-5: a provider's RPC is not an operator entry point |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| A deny entry does not see pipe tokens (A-1 broken) | DESIGN: `internal/component/authz` joins Subsystems changed |
| Child 1 does not place the protocol stage first (A-2 broken) | Back to child 1 (D-4) |
| Child 1 has no owner-keyed command redirect registration or no redirect-shape check callable alone (A-4 broken) | Back to child 1 (D-11) |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Authorization on the line as read already exists, so canonical-line authorization costs no new mechanism: it needs the forwarded call to stay unauthorized and the protocol stage to have one position.
- A forwarding helper named for plugins finds only plugin commands; a compiled-in owner's command is usually a builtin that forwards on, so a hand-off by name must look where a typed line looks, builtins first.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| One provider validator, child 1's, for both transports | A second copy in the Stage 1 check | "One plugin, two ways to reach the bus" |
| Forwarding in the dispatcher | In `sysrib` | Umbrella I-1; forked placement |
| Hidden RPC resolved builtins first, then plugin commands, never through `Dispatch` | `ForwardToPluginWithPipe` alone; a re-dispatched line | The `bgp` provider's RPC is engine-side; one order for typed and forwarded names; no second authorization or provider selection (D-10) |
| The redirect carried at Stage 1 on providers and commands | No Stage 1 redirect | An external owner declares what a compiled-in one registers (D-8, D-11) |
| Protocol stage first in the line as read | Reorder only for authorization | One canonical line for authorization and audit |
| Provider lifetime as the pipe declarations' | Kept past the plugin's release | One lifetime for a plugin's command-side declarations |

## Known Limitations
- A third-party plugin can provide only for a protocol name the engine binary registered (D-1).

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
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./pkg/plugin/rpc/`, `./le test unit pkg path ./pkg/plugin/sdk/`, `./le test unit pkg path ./internal/core/ipc/yang/`, `./le test unit pkg path ./internal/component/command/`, and the `show-rib-external-provider` functional test after child 3
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests: N-A, no wire-visible protocol change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/features/spec-show-rib-2-plugin-declaration.md`

## Implementation Summary

### What Was Implemented
- Phase 1, eac12c86ef: `rpc.ProtocolProviderDecl`, `rpc.ProviderViewDecl`, `rpc.RedirectEntryDecl` and their bounds with `rpc.ValidateRedirectBounds` (`pkg/plugin/rpc/protocol_providers.go`); `DeclareRegistrationInput.ProtocolProviders` and `CommandDecl.LeftoverRedirect` (`types.go`); the message-only judgment `validateLeftoverRedirect` in `ValidateCommandDeclarations` (`command_declarations.go`); the three SDK aliases (`pkg/plugin/sdk/sdk_types.go`); in `ze-plugin-engine.yang`, `list protocol-provider` (keys, views, families, redirect), `list default-selector-choices` and `list leftover-redirect` under `list command`.
- Phase 2, 85b736de54: the isolated sink entry `protocol-providers` (`stage1_checks.go`) running `validateProtocolProviderDecls` (`stage1_providers.go`: child 1's `command.ValidateProtocolProvider` first, then `providerBoundsRefusal`, `providerArrivalRefusal`, `providerHiddenCommandRefusal`); `registerPluginProtocolProviders` in `onRegistration` after the pipes, unwound on every later arm, withdrawn by the `OnStop` hook and by `releasePluginRegistrations` (`restart.go`); `validateLeftoverRedirectKinds` in the server's `validateCommandDeclarations` (`startup.go`); `command.RedirectEntriesFromDecls`, used by `PluginCommandDeclarationsFromDecls` (`command_scope.go`).
- Phase 3, b8a75b2fa8: `Dispatcher.forwardToProvider`, `withoutProviderSelection` and `hiddenProviderRefusal` (`provider_forward.go`), called from both routes of `Dispatcher.dispatchLine` (`command.go`) after authorization.
- Phase 4, 0906d92913: the pages of the Documentation Update Checklist (below).
- Phase 5, 1b91eb712e: the external SDK fixture `plugin/show-rib-provider` (`internal/test/fixture/show_rib_provider_fixture.go`) and `test/plugin/show-rib-external-provider.ci`.

### Bugs Found/Fixed
- A gocritic `equalFold` finding in `providerHiddenCommandRefusal`, met by lint in phase 2 and fixed in b8a75b2fa8. The closure's review found no product defect.

### Documentation Updates
- `docs/architecture/api/process-protocol.md` (the Stage 1 member, its refusals, run-time forwarding), `docs/architecture/plugin/plugin-system.md` ("One table of Stage 1 checks": the `protocol-providers` entry; "One plugin, two ways to reach the bus": the provider row), `docs/architecture/api/commands.md` (the forwarding paragraph, the hidden-command exception, the plugin-owner provider sentence), `docs/architecture/aaa-tacacs.md` and `docs/guide/authorization.md` (authorization on the line as read), `docs/plugin-development/commands.md`, `protocol.md` and `testing.md`, `internal/component/plugin/README.md`, `pkg/plugin/README.md`, `docs/functional-tests.md` (the fixture). Each claim carries a `<!-- source: -->` anchor naming the producer.
- `./le doc check all` at closure: no finding on any page or source file of this spec; it fails on 17 anchors and one command example elsewhere, all on files this spec did not touch.

### Deviations from Plan
- `rpc.ProviderViewDecl` is a type the plan did not name: a provider view is declared as a pipe operation without its command and keys, so `PipeDecl` could not carry it; the SDK aliases it beside the two named types.
- `command.RedirectEntriesFromDecls` is exported, since the server converts a provider's redirect with the same function `PluginCommandDeclarationsFromDecls` uses for a command's.
- The words `limit` and `protocol` of the selecting stage are copied in `provider_forward.go`, since the command package exports no spelling of them and this spec's `internal/component/command` scope is the conversion alone; the copy names its source (`command.isProtocolStage`) and `TestProviderHiddenRPCRefusedWhenTyped` dispatches the refusal's fix and requires it to select the same provider, so a drift turns it red.
- An AC-10 (a provider registering before its command's owner reaches Stage 1) was drafted and removed: Thomas rejected it as contrary to the plugin startup design (the main thread's account of his ruling: no plugin starts before every plugin is initialised); it is not reintroduced.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | An AC-10 was drafted to let a provider register before its command's owner reached Stage 1 | By the startup design, as Thomas ruled it (relayed by the main thread), every plugin is initialised before any starts, so the ordering it guarded against does not arise | Thomas rejected it | The criterion and its uncommitted edits were dropped with his permission; the closure read the plugin design pages before judging |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Stage 1 `ProtocolProviders` member, SDK alias and YANG | Done | `pkg/plugin/rpc/types.go` `DeclareRegistrationInput.ProtocolProviders`; `pkg/plugin/sdk/sdk_types.go`; `ze-plugin-engine.yang` `list protocol-provider` | |
| Judgment in the Stage 1 table | Done | `stage1_checks.go` entry `protocol-providers`; `stage1_providers.go` `validateProtocolProviderDecls` | |
| Registration into child 1's registry, release with the plugin | Done | `stage1_providers.go` `registerPluginProtocolProviders`; `startup.go` `onRegistration`; `restart.go` `releasePluginRegistrations` | |
| Leftover-word redirect at Stage 1 on a provider and a command | Done | `ProtocolProviderDecl.Redirect`, `CommandDecl.LeftoverRedirect`; `command_declarations.go` `validateLeftoverRedirect`; `startup.go` `validateLeftoverRedirectKinds`; `command_scope.go` `RedirectEntriesFromDecls` | |
| Forwarding of a provider-selecting line, builtins first | Done | `provider_forward.go` `Dispatcher.forwardToProvider`; `command.go` `dispatchLine` | |
| Refusal of a typed hidden RPC | Done | `provider_forward.go` `hiddenProviderRefusal` | |
| Authorization on the canonical line | Done | `command.go` `dispatchLine` (authorization before forwarding, none after) | Protocol stage first is child 1's `readDispatchLine` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestStage1ProtocolProviderDeclared`, `TestStage1CommandLeftoverRedirect`, `TestPluginCommandDeclarationsCarryRedirect`, `TestShowRIBProviderDeclarationJudged`; `.ci` seq 2-3 | The leftover-word fix from a Stage 1 redirect is proven by composition: these tests pin the registry content exactly, and child 1's `TestLeftoverRedirectRegistered` and `TestProtocolProviderLeftoverRedirect` build the fix from that registry |
| AC-2 | Done | `TestStage1ProtocolProviderRefusals`, `TestStage1CommandLeftoverRedirect`, `TestValidateCommandDeclarationsLeftoverRedirect` | |
| AC-3 | Done | `TestProtocolProviderReleasedWithPlugin` | |
| AC-4 | Done | `TestProtocolProviderForwarding` (in process and forked); `.ci` seq 3-6 | |
| AC-5 | Done | `TestProviderHiddenRPCRefusedWhenTyped`; `.ci` seq 7 | |
| AC-6 | Done | `TestProtocolProviderAuthorizedOnCanonicalLine`; `.ci` seq 8-13 | |
| AC-7 | Done | `TestProtocolProviderEngineSideRPC` | |
| AC-8 | Done | `TestProtocolProviderPluginCommandRPC` | |
| AC-9 | Done | `TestEngineModuleDeclaresProviderAndRedirect` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestStage1ProtocolProviderDeclared`, `TestStage1ProtocolProviderRefusals`, `TestProtocolProviderReleasedWithPlugin`, `TestStage1CommandLeftoverRedirect` | Done | `internal/component/plugin/server/protocol_provider_stage1_test.go` | |
| `TestProtocolProviderForwarding`, `TestProviderHiddenRPCRefusedWhenTyped`, `TestProtocolProviderAuthorizedOnCanonicalLine`, `TestProtocolProviderEngineSideRPC`, `TestProtocolProviderPluginCommandRPC` | Done | `internal/component/plugin/server/protocol_provider_forward_test.go` | |
| `TestPluginCommandDeclarationsCarryRedirect` | Done | `internal/component/command/selector_choices_test.go` | |
| `TestEngineModuleDeclaresProviderAndRedirect` | Done | `internal/core/ipc/yang/pipe_keys_schema_test.go` | |
| `show-rib-external-provider` | Done | `test/plugin/show-rib-external-provider.ci` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The spec names no file; the change set is the 34 files of eac12c86ef, 85b736de54, b8a75b2fa8, 0906d92913 and 1b91eb712e | Done | Each lies under a directory of Subsystems changed, or is a planned test, fixture or page |

### Audit Summary
- **Total items:** 9 ACs, 7 task requirements, 12 planned tests
- **Done:** all
- **Partial:** none
- **Skipped:** none
- **Changed:** three, recorded in Deviations

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| An external plugin declares a provider at Stage 1, judged, registered and released with it | functional + unit | `.ci` seq 2-3: the forked fixture's provider for `fakeredist` answers `show rib fakeredist`, which only a registered provider can; `TestStage1ProtocolProviderRefusals`, `TestProtocolProviderReleasedWithPlugin` |
| A line selecting a provider reaches its hidden RPC, builtins first, the selecting stage consumed | functional + unit | `.ci` seq 3-6 (`provider-pipe` is `none`, then `limit family ipv4/unicast` alone; bare `show rib` never reaches it); red walk: forwarding disabled turns seq 2 red; `TestProtocolProviderEngineSideRPC`, `TestProtocolProviderPluginCommandRPC` |
| An operator cannot type a provider's hidden RPC | functional, negative | `.ci` seq 7 exits 1 with the fix `show rib \| limit protocol fakeredist`; red walk: `hiddenProviderRefusal` answering nil turns seq 7 red |
| Authorization judges the canonical line, the forwarded call never again | functional, negative | `.ci` seq 8-10 refuse `noc`'s three spellings, seq 11-12 allow `show rib` and `show rib \| best`, seq 13 lets `ribonly` reach the provider; red walk: authorization fed the line as typed turns seq 8 red |
| An external owner's leftover-word redirect, on a provider and on a command | unit | `TestStage1ProtocolProviderDeclared`, `TestStage1CommandLeftoverRedirect` (registry content, in order), with child 1's refusal tests on that registry |
| The engine module declares the new members with their bounds | unit | `TestEngineModuleDeclaresProviderAndRedirect` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Nothing in scope | Every AC is done; the rejected AC-10 was removed from scope by Thomas, not left undone | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-2-plugin-declaration-bca36fc2-97a1-4da1-9f29-5b36bffc0672.md` |
| `./le spec review check` | clean: 22 code files, hashes match |
| Rounds | 1 |
| Reviewer lenses used | wiring and functional coverage; logic, guards and security (Stage 1 input bounds, authorization, hidden-command exposure); design documents (`./le spec design check`: ready); style pass on every changed Go file; `/ze-review-spec` over AC-1..AC-9, the TDD plan and the Wiring Test table |

Run 1, the closing agent over the combined diff of the five commits: 0 BLOCKER, 0 ISSUE. `./le test weakened check base origin/main` clean; `./le repo check` finds 3 issues, all in files this spec did not touch (`internal/component/firewall/applied_destinations.go`, `internal/plugins/addressgroup/config.go`, `internal/plugins/addressgroup/rir_parse.go`).

NOTEs, recorded and not blocking:
1. `providerKindRefusal` and `providerHiddenCommandRefusal` (`stage1_providers.go`) echo the provider's command and hidden-command paths unclamped, as child 1's `providerRefusal` does; the existing pipe refusals of `validatePipeDecls` do the same with a pipe's command, and the whole message is bounded by its frame.
2. The words `limit` and `protocol` copied in `provider_forward.go` (Deviations).
3. `hiddenProviderRefusal` walks `command.ProtocolProviders()` on each operator line; a plugin's dispatch returns before the walk, and an operator line is no hot path.
4. `registerPluginProtocolProviders` takes the wire type the table judged, as `registerPluginPipes` does, the split "One table of Stage 1 checks" documents.
5. AC-1's leftover-word fix is proven by composition, not by the `.ci`, whose fixture declares no redirect.

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | - | None: Run 1 found no BLOCKER or ISSUE | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `pkg/plugin/rpc/protocol_providers.go`, `protocol_providers_test.go` | Yes | `ls` at closure |
| `internal/component/plugin/server/stage1_providers.go`, `provider_forward.go`, `protocol_provider_stage1_test.go`, `protocol_provider_forward_test.go` | Yes | `ls` at closure |
| `internal/test/fixture/show_rib_provider_fixture.go`, `register_show_rib_provider.go`, `show_rib_provider_fixture_test.go` | Yes | `ls` at closure |
| `test/plugin/show-rib-external-provider.ci` | Yes | `ls` at closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-3 | Stage 1 declaration, refusals, release | Main thread, 2026-12-16: `plugin/server` package green except the foreign `TestBuildTxInputsSplitsOwnedFromReadRoots`; `command` and `command/registrywalk` green |
| AC-4..AC-6 | Forwarding, hidden-command refusal, canonical authorization | Main thread, 2026-12-16: `show-rib-external-provider` draft PASS, 80 of 80 PASS under load, red walk red at seq 2, 7 and 8 |
| AC-7, AC-8 | Hidden RPC resolution order | `TestProtocolProviderEngineSideRPC`, `TestProtocolProviderPluginCommandRPC` in the green `plugin/server` run |
| AC-9 | Engine YANG | `TestEngineModuleDeclaresProviderAndRedirect`, green in phase 1 (eac12c86ef) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib <p> \| ...` with an external provider | `test/plugin/show-rib-external-provider.ci` | Yes: read at closure, seq 2-6 and 13 drive `ze cli -c` over SSH to the forked fixture |
| A provider's hidden RPC typed by an operator | `test/plugin/show-rib-external-provider.ci` | Yes: seq 7 |
| External plugin declaring `ProtocolProviders`; engine-side hidden RPC | unit (`TestStage1ProtocolProviderDeclared`, `TestProtocolProviderEngineSideRPC`) | Yes: the Wiring Test table names unit tests for these rows |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestProtocolProviderAuthorizedOnCanonicalLine`; `.ci` seq 8-10 |
| A-2 | confirmed | `readDispatchLine` calls `protocolFirstLine` (`internal/component/command/provider_merge.go`) |
| A-3 | confirmed | `Dispatcher.ForwardToPluginWithPipe` calls no authorizer (`command.go`) |
| A-4 | confirmed | `RegisterPluginCommandDeclarations` runs `ValidateLeftoverRedirect` and records with `declareFor` (`command_scope.go`) |
| A-5 | confirmed | `forwardToProvider` sets `ctx.pipeOperations` and `validated.WithPipeOperations` (`provider_forward.go`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| API/RPC, plugin SDK (#4, #8) | `process-protocol.md`, `plugin-system.md`, `plugin-development/*.md`, `pkg/plugin/README.md` anchor `stage1_providers.go` and `provider_forward.go` symbols that exist | Yes: `./le doc check all` names none of them |
| Internal architecture (#12) | `internal/component/plugin/README.md` `server` row states builtins-first forwarding, as `forwardToProvider` does | Yes |
| Authorization pages | `aaa-tacacs.md`, `guide/authorization.md` state the line as read and no second authorization, as `dispatchLine` and `forwardToProvider` do | Yes |
| No for #1, #2, #3, #5-#7, #9-#11, #13-#15 | No command, config leaf, plugin, wire format, RFC or metric is added; the `show rib` feature page is children 3 to 9's | Yes |
