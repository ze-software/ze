# Spec: doctor-reports-failed-plugin-startup-4-mandatory-declaration

| Field | Value |
|-------|-------|
| Status | deferred |
| Scope | plugin |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Withdrawn. No implementation or approval pending. |
| RFC gaps | - |
| Depends | - |
| Phase | Withdrawn by owner. Historical design only. |
| Handoff | - |
| Updated | 2026-12-14 |

## Withdrawn on 2026-12-14

The [owner’s ruling](../../records/ruling-essential-services-hold-boot.md#current-scope-2026-12-14)
withdraws this proposal. Do not implement it or require it for another spec.
The text below preserves the earlier design for reference. The separate
[configuration apply order](../../../docs/architecture/config/apply-ordering.md#management-and-routing)
remains in force with existing plugin failure handling.

## Task

Give every plugin one place to declare the two facts the ruling
`plan/records/ruling-essential-services-hold-boot.md` (2026-11-29) asks of it,
which the boot bullet of `ai/META-DECISIONS.md`, "Goal and scope", states as a
rule:

1. **Its default `mandatory` value** (requirement 7): "Every plugin registers
   its own name in `plugin { mandatory { } }` with a default value it declares
   in its own registration; no central list names them. Every plugin Ze has
   today declares `yes`; a plugin may declare `no`."
2. **The essential service it provides** (requirement 12): "Each such plugin
   declares in its own registration that it is warned about; no central list
   names them."

Both plugin kinds use the same Stage 1 words
(`docs/architecture/api/process-protocol.md`, "5-Stage Startup Protocol"). An external program declares them
on the wire alone. A compiled-in plugin states each fact twice, in its `registry.Registration`, read with no daemon, and
in its Stage 1 declaration (`rpc.DeclareRegistrationInput`, which
`sdk.Registration` names), read from a running or a queried process. This
child adds the two fields to both, the one definition of their words, the
accessors the other children read, and the gate that keeps a plugin's two
declarations equal. It also carries one registration-only field child 1 reads
under its C-11 (b): whether a compiled-in plugin serves the management plane,
stated by `sysctl`, `interface`, `iface-dhcp` and `firewall` (AC-35).

Amendment (2026-12-11), from `plan/post-release/features/spec-service-source-access-lists.md`:
that spec adds a firewall plugin for WireGuard
(`internal/component/firewall/plugins/wireguard`) that lowers a WireGuard
interface's source lists into a reserved firewall table. Its lists are
firewall configuration, so in the management-plane-only mode of core-design
row 2026-11-30 the plugin counts as part of `firewall`: it states the
management-plane field in its own registration, and AC-35 and its test expect
it once it is linked. That spec writes the declaration; whichever of the two
specs lands second adds the plugin to the test's expected set. No name is added
to any list, as the row forbids.

This child records membership and defaults. The siblings apply them. What reads the declarations is the
siblings' work, and each waits on this child:

- `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-1-mandatory-value-holds-boot.md`
  resolves a plugin's value (the written entry, else the declared default) and
  lets it decide a start failure.
- `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-2-mandatory-implied-display.md`
  shows the declared defaults under `| implied`.
- `plan/post-release/features/spec-doctor-reports-failed-plugin-startup-3-essential-service-warning.md`
  writes the essential service into each plugin of the ruling's services and
  adds the `ze doctor` warning.

The goal: after this work a plugin author, in Go or in any other language, can
state "ze may start without me" and "I provide this essential service" in the
plugin's own declaration; every plugin of the tree states `yes`; and a plugin
whose two declarations disagree, or whose declaration holds a word ze does not
know, is refused before anything reads it as a default.

## Required Reading

### Architecture Docs
- [ ] `plan/records/ruling-essential-services-hold-boot.md` - the ruling
  → Decision: requirement 7 gives the default to the plugin's own registration and fixes today's value for every plugin at `yes`; requirement 12 gives the "warned about" declaration to the same registration. Neither allows a central list.
  → Constraint: his words, as voice-transcribed: "by default all plugin register their name and the value is yes" and "all our current plugin are yes, but a plugin could say no". The first reads as "a plugin that says nothing is `yes`"; C-7 explains how omission preserves the default.
- [ ] `ai/doors/system.md` - "Ze is a platform", "A plugin can run in another process", "The core knows nothing, and everything registers"
  → Constraint: `pkg/plugin/rpc` and `pkg/plugin/sdk` are the public API. A field, a JSON key and its words are a published contract, changed on purpose with its page (`docs/plugin-development/protocol.md`).
  → Constraint: a declaration is a pure value. Nothing this child adds starts or reads anything at declare time.
- [ ] `internal/component/plugin/README.md`, `pkg/plugin/README.md` and `docs/architecture/api/commands.md` - registration, wire contracts and declaration checks
  → Constraint: the two public wire keys are `mandatory` and `essential-service`, kebab-case, and a plugin in another language writes them.
  → Constraint: extend the existing check for a declaration missing from either reader. `Registration.Commands` and the `sdk.Registration` must agree, and so must the two new facts.
  → Constraint: a test that changes the registry takes `registry.Snapshot()` and restores it in `t.Cleanup`.
- [ ] `internal/le/README.md` - command ownership and package boundaries
  → Constraint: `./le plugin declarations check` lives in `internal/le/plugin/declarations`, the path its name predicts; product code never imports it; its package test runs through `./le test unit pkg path`.
- [ ] `ai/rules/principles.md` - "A value that is silently wrong MUST NOT be reachable"
  → Constraint: the zero value of the default ("declared nothing") is relied on to mean `yes`. That reliance is a guard and is named as one: one function turns a declaration into a default, and a word that is neither `yes` nor `no` is refused, never read as either.

**Key insights:**
- The Stage 1 declaration already carries a typed word a plugin declares about itself, `failure-policy` (`rpc.FailurePolicy`): a zero value that means "declared nothing", text decoding that refuses an unknown word with the valid ones, and one function that turns the zero into an outcome. The default `mandatory` value is the same shape.
- Every reader of a Stage 1 declaration decodes it through one function, `rpc.DecodeDeclaration`, so a word refused by the type's own decoding is refused for the daemon, the early read, `show plugin declarations` and the conformance checker alike.
- `./le plugin declarations check` already reads both `Registration` literals of every plugin package from their syntax, whatever the build flavor. It compares list fields today; the two facts are scalar fields of the same two literals.
- No existing registration needs an explicit mandatory value. Every plugin of the tree declares `yes` by declaring nothing, and a test over the tree proves none declares otherwise.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/enums.go` - `FailurePolicy` is a `uint8` enum: `FailureUnspecified` (zero, "what a plugin that declared nothing carries", "never an answer"), `FailureRestart`, `FailureIgnore`, `FailureFatal`. `MarshalText` refuses the unspecified value; `UnmarshalText` refuses an unknown word and names the three valid ones. The file's header states the convention for every enum of the package: a zero sentinel, typed constants, `String`/`AppendTo`, and text marshalling for the wire.
- [ ] `pkg/plugin/rpc/types.go` - `DeclareRegistrationInput` is the Stage 1 input. Its `FailurePolicy` field is tagged `failure-policy,omitempty`, so a plugin that declares nothing writes no key. It holds no `mandatory` and no essential-service field.
- [ ] `pkg/plugin/rpc/declaration.go` - `WriteDeclaration` is the one writer of the declaration line (the ze binary and the SDK both call it). `DecodeDeclaration` is the one reader: it decodes strictly, refuses a key ze does not know with an operator error naming the plugin and `docs/plugin-development/protocol.md`, section "Stage 1: Registration (Plugin to Engine)", and answers a JSON decode error (an unknown `failure-policy` word is one) for its caller to place in a sentence.
- [ ] `pkg/plugin/sdk/sdk_types.go` - `Registration` is an alias of `rpc.DeclareRegistrationInput`, and `FailurePolicy` with its three constants is re-exported from `rpc`, so a plugin author imports the SDK alone.
- [ ] `internal/component/plugin/registry/registry.go` - `Registration` is what a compiled-in plugin hands `Register` from `init()`. The file imports `pkg/plugin/rpc` already. `Register` refuses an invalid registration with an error naming the plugin, then stores a clone. `Lookup` answers a clone. `IsFatalOnConfigError`, `ProgramsFIB` and `NeedsDataPlane` are the model of an accessor that answers one field by plugin name under the read lock; each answers false for a name that is not registered. `PluginForDataPlane` is the model of an accessor that answers a value with whether it was found, "rather than an empty name, which a caller could otherwise start as a plugin".
- [ ] `internal/component/plugin/registry/registration_clone.go` - `cloneRegistration` copies by reflection over the type, "so a field added to Registration or to a type it holds is copied with no edit here"; `deepCopyInto` copies a scalar and a string by value.
- [ ] `internal/le/plugin/declarations/plugindeclarations.go` - `Check` walks `internal/` for every package that builds both a `registry.Registration` and an `sdk.Registration` literal (`collect`, `readPackage`, `isPlugin`), and compares two list fields, `Commands` and `Pipes` (`channels`, `compareChannel`), in both directions and field by field. A package that builds more than one literal on a side is refused as unpairable. An entry the reader cannot resolve is reported, never counted as an agreement. A package that builds only one of the two literals is passed over. `fieldValue` answers the expression a literal writes for one named field, and nil when it does not set it.
- [ ] `internal/component/plugin/declarations.go` - `declarationFromStdout`, the query-mode reader, decodes each declaration line through `rpc.DecodeDeclaration`. An operator-error refusal (an unknown key) is answered as the refusal; a line that fails to decode for any other reason is skipped, so a program whose only declaration line does not decode reads as one that declared nothing.
- [ ] `internal/component/plugin/conformance/checks.go` - `declarationDecodes`, the `declaration-decodes` row of `ze show plugin conformance run`, decodes the strict line through `rpc.DecodeDeclaration` and, on an error, fails the row with "the JSON does not decode as a declaration:" followed by the decoder's error; a refusal the query reader kept fails it the same way.
- [ ] `internal/component/plugin/cli/main.go` - `answerQuery`, the query answer of a plugin the ze binary carries (`ze plugin <name>` under `ZE_PLUGIN_MODE=declare`), builds a `rpc.DeclareRegistrationInput` from four fields of the looked-up `registry.Registration` (`Commands`, `Pipes`, `Claims`, `Dissemination`) and the protocol version, and writes it through `rpc.WriteDeclaration`. Its comment: "Stage 1 fields with no compiled-in twin are not answered". The two facts have a compiled-in twin, so they are owed in this answer, and a field the registration gains reaches it today only by an edit here.
- [ ] `internal/component/plugin/server/early_stage1.go` - `readEarlyDeclaration`, the early read at `ze start`, decodes through `rpc.DecodeDeclaration`. An operator error from the decoder is returned as it is; any other decode error becomes "external plugin ... sent no declaration: its declaration is not valid JSON" (`unreadableDeclarationRefusal`).
- [ ] `internal/component/plugin/server/startup_driver.go` - the handshake reader answers any decode error to the plugin as "invalid registration: " followed by the error's text, and fails Stage 1 with it.
- [ ] `pkg/plugin/rpc/declaration.go`, `DecodeDeclaration` (read again on 2026-11-30): a word a field's text decoding refuses makes the lenient `json.Unmarshal` fail too, so the decoder answers the bare JSON error, not an operator error. That is why the early read calls such a declaration "not valid JSON" and the query reader skips the line, so `show plugin declarations` lists the program as declaring nothing. An unknown `failure-policy` word takes that route today.

Searches made on 2026-11-30, as evidence of the population:
`registry.Registration{` is written in 123 non-test files under `internal/`
and in none under `cmd/` or `pkg/`; `sdk.Registration{` in 292 non-test files
under `internal/`. These are candidate file counts. They include comments
and synthetic fixtures. Use `readPackage` and `importAlias` in
`internal/le/plugin/declarations/plugindeclarations.go` to identify the
actual registration types, including `pluginregistry.Registration` in
`internal/plugins/crashes/register.go`. A search of the packages of `## Subsystems changed`
for `mandatory` and `essential` finds no declaration field of either name.
`rpc.DecodeDeclaration` has four callers outside its package:
`internal/component/plugin/declarations.go` (query mode),
`internal/component/plugin/conformance/checks.go` (the conformance checker),
and `early_stage1.go` and `startup_driver.go` of
`internal/component/plugin/server` (the daemon). A search of `internal/`,
`pkg/` and `cmd/` for `DeclareRegistrationInput{` in non-test files finds two
literals that fill a declaration from something other than an
`sdk.Registration`: `answerQuery` (`internal/component/plugin/cli/main.go`)
and a fixture of `internal/test/localdatacoverage` (`localdatacoverage.go`),
which writes a declaration of one command for the conformance check. The rest
are the zero values the readers answer beside an error.

**What exists today:** a plugin cannot say whether ze may start without it, nor
that it provides an essential service. The nearest declarations are
`FatalOnConfigError` (compiled-in plugins only, one failure kind only) and
`failure-policy`, and neither is a default the operator can override.

**Behavior to preserve:**
- A Stage 1 declaration that states neither key is read exactly as today, from a plugin in any language.
- Every other key of the declaration, the strict decoding and its refusals.
- Every finding `./le plugin declarations check` gives today for `Commands` and `Pipes`, and the packages it passes over.
- `registry.Register` accepts every registration it accepts today.

**Behavior to change:**
- `registry.Registration` and the Stage 1 declaration each gain the default `mandatory` value and the essential service.
- A declaration whose `mandatory` word is not `yes` or `no`, or whose essential service is not a well-formed word, is refused where it is decoded or registered.
- `rpc.DecodeDeclaration` answers a word a field's text decoding refuses as an operator error naming the plugin, the key, the word and the words the key takes, for `mandatory`, `essential-service` and `failure-policy` alike, so every reader shows it as it shows an unknown key today. The unknown `failure-policy` word, read as "not valid JSON" today, is the same defect and is fixed by the same change.
- `answerQuery` writes the two facts of the carried plugin's registration.
- `./le plugin declarations check` refuses a plugin whose two declarations state the two facts differently.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The registration of a compiled-in plugin | `registry.Registration`, `registry.Register` (`registry.go`) | Holds what a plugin declares to anything that links it, validated at `init()` | Extends: two fields, the default `mandatory` value and the essential service, and one refusal in `Register` for a malformed service word |
| The Stage 1 declaration | `rpc.DeclareRegistrationInput` (`types.go`), `rpc.WriteDeclaration` and `rpc.DecodeDeclaration` (`declaration.go`) | Carries what a running or queried plugin declares; one writer and one reader for every carrier | Extends: two optional keys, `mandatory` and `essential-service`. The writer and the reader are unchanged: the keys arrive with the type |
| A typed word a plugin declares about itself | `rpc.FailurePolicy` (`enums.go`): the zero sentinel, `MarshalText`, `UnmarshalText`, `AllowsRestart` | A `uint8` enum whose unknown word is refused at decode with the valid words, and whose zero is turned into an outcome by one function | Extends: the default `mandatory` value is a second enum of that file, built the same way. It is not a third meaning of `FailurePolicy`: that one answers a crash while running (child 1, C-3) |
| Strict decoding of a declaration | `rpc.DecodeDeclaration` | Refuses a key ze does not know with an operator error, and answers a value its type refuses as a bare JSON error | Extends: each word type's text decoding answers one refusal value of `rpc` holding the key, the word and the words it takes, and the decoder turns that value into an operator error naming the plugin beside them, as it does for an unknown key. The unknown `mandatory` word, the malformed service word and the unknown `failure-policy` word all take this route. Every value the refusal quotes from the plugin passes through the bound of declared text (next row): the refused word, and the unknown key that `encoding/json`'s own error quotes whole today |
| The bound of a declared text | `clampDeclared` and `validateDeclaredText` with its `textShape` (`internal/component/plugin/server/startup.go`); `ai/rules/plugins.md`, Directives, "A text a plugin declares that reaches an operator MUST be bounded" | `clampDeclared` cuts a value a plugin sent to its first 64 bytes on a rune boundary and adds `...`, before a refusal quotes it, "so a plugin cannot write an unbounded string into the daemon log" (`process-protocol.md`); `validateDeclaredText` refuses a declared text past its bound or holding a control character its shape does not allow. Both are unexported in the plugin server, which imports `rpc`, so the decoder cannot call them: a refusal it writes today quotes the plugin's value whole, up to a 16 MiB line (`rpc.MaxMessageSize`) | Extends by moving: both, with the shape type, move into `pkg/plugin/rpc`, the package every reader of a declaration imports, and are deleted from the server, whose validators call them there (no copy is kept, `ai/rules/no-layering.md`). The decoder quotes every refused word and key through the clamp, and the essential-service word's text decoding is the next declared text the directive names: it calls `validateDeclaredText` with its 32-character bound and the one-line shape, then checks its form. The directive's last sentence and the anchors of `process-protocol.md`, "Filter Insertion", are repointed to the new home |
| A clamp of the command package | `echoValue` (`internal/component/command/argvalidate.go`), used by `PluginShapesFromDecls` (`answer_shape.go`) | Quotes a value in a refusal at 64 characters; the comment of `PluginShapesFromDecls` says it uses its own clamp because "clampDeclared lives in plugin/server, which imports this package" | Extends: once the clamp of declared text is in `rpc`, which the command package imports, `PluginShapesFromDecls` quotes a declared name through it and its comment says so. `echoValue` stays the clamp of a value an operator typed |
| The readers' handling of an operator error | `readEarlyDeclaration` (`early_stage1.go`), the handshake reader (`startup_driver.go`), `declarationFromStdout` (`declarations.go`), `declarationDecodes` (`checks.go`) | The early read and the query reader pass an operator error through and treat any other error as unreadable or skip it; the handshake and the checker carry the error's text | Does not apply as code: once the decoder answers an operator error, each reader already surfaces it. Each gains a test that it does (AC-21) |
| The query answer of a carried plugin | `answerQuery` (`internal/component/plugin/cli/main.go`) | Copies four fields of the registration into a declaration, one by one | Extends: the two facts live in one value type of `rpc` that both `registry.Registration` and `rpc.DeclareRegistrationInput` embed, and `answerQuery` copies that value in one assignment, so a fact added to it reaches the query answer, the registration and the Stage 1 key with no edit here (AC-32) |
| The SDK's names for the declaration | `sdk.Registration`, `sdk.FailurePolicy` and its constants (`sdk_types.go`) | Aliases, so a plugin author imports `pkg/plugin/sdk` alone | Extends: the default's type and its two values are re-exported the same way |
| Accessors by plugin name | `registry.ProgramsFIB`, `registry.NeedsDataPlane`, `registry.IsFatalOnConfigError`; `registry.PluginForDataPlane` | Answer one registration field under the read lock; the first three answer false for an unregistered name, the last answers whether it found one | Extends, on the model of the last: the two new accessors answer whether the name is registered beside the value, because "not registered" must not read as "declares `yes`" or "provides no essential service" (principles, silent zero) |
| Registration clone | `cloneRegistration` (`registration_clone.go`) | Copies every field by reflection | Does not apply: two scalar fields are copied with no edit; a test asserts `Lookup` answers them |
| Comparison of a plugin's two declarations | `./le plugin declarations check`, `Check` and `compareChannel` (`internal/le/plugin/declarations`) | Compares the `Commands` and `Pipes` lists of the two `Registration` literals of each plugin package | Extends: the same walk reads the two scalar fields of both literals and reports a difference, a value on one side only, and a value it cannot read |
| The walk's population | `collect`, `isPlugin` (same file) | Keeps a package that builds both literals; passes over one that builds a single literal | Extends for one question only: "does any literal of the tree declare `no`" is asked of every `Registration` literal of either type the walk parses, paired or not, because a registration with no runner still names a plugin of the section |
| The declared registration walk | `repoinventory` `Snapshot.DeclaredPlugins` (`internal/le/repo/inventory/registrations.go`), `TestBuiltZeRegistersTheDeclaredPlugins`; `docs/architecture/plugin/feature-gates.md`, "Committed plugin source population" | Reads the registration metadata of every plugin the committed build reaches, from the initializers that call `Register` (`registrationFunction`), as a linux/amd64 build whatever the host; refuses an expression it cannot resolve; a Linux test compares it with the built registry on every field both carry | Does not apply: it reads the `registry.Registration` side only, and AC-15 and AC-23 need both literals of each plugin, which the declarations walk already pairs. That walk takes its rule: a value it cannot read is a finding, never a default (R-1). Carrying the default in the inventory's `Plugin` rows, so the built-registry comparison also checks it, is not needed for any criterion here |
| The conformance report | `declarationDecodes` (`internal/component/plugin/conformance/checks.go`), `ze show plugin conformance run` | Fails its `declaration-decodes` row with the decoder's error | Does not apply as code: unchanged, and a test proves it carries the operator error. It is how a plugin author sees the refusal of an unknown word before deploying (AC-21) |
| Config-refusal flag | `registry.Registration.FatalOnConfigError` | A compiled-in plugin's statement that its config refusal stops ze | Does not apply: child 1 deletes its reader and child 5 the field. The default `mandatory` value is not a second decider beside it: nothing reads the default until child 1 does |
| A doctor check a plugin declares | `registry.DoctorCheckDef`, `rpc.DoctorCheckDecl` | A plugin declares a check over the config tree | Does not apply: the essential service is a fact the plugin states, and child 3's one check reads it; a check per plugin would be twenty copies of one message |
| Derived "essential" from other fields | `Registration.ProgramsFIB`, `Registration.FilterTypes` | Decide the data-plane writer check and filter typing | Does not apply: they cover the FIB and the filters only, and reading them as "essential" would give them a second meaning the ruling does not state |
| The declare-registration YANG node | `internal/core/ipc/yang/ze-plugin-engine.yang`, `rpc declare-registration` | Describes the method and some of its input leaves; `failure-policy` is a key the daemon reads that a search of the module does not find | Does not apply: the keys are defined by the type and documented by the protocol page, as `failure-policy` is (A-4) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/process-protocol.md` | Facts | `internal/component/plugin/server` | "The early startup reader and the query reader both return a typed operator error from `rpc.DecodeDeclaration` unchanged. For other decoding errors the early reader reports unreadable JSON and the query reader returns no declaration." | agrees | AC-21 requires both readers to preserve the decoder refusal for an invalid mandatory word. |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "It never needs an edit to a switch, a factory, a field list, a" | agrees | Each plugin states its default and its service in its own registration; the registry, the check and the test name no plugin |
| `docs/plugin-development/protocol.md` | Stage 1: Registration (Plugin to Engine) | `pkg/plugin/rpc`, `pkg/plugin/sdk`; this spec changes the page | "Ze reads every key of a declaration, and refuses one it does not know." | agrees | The table of keys gains `mandatory` and `essential-service`, so the strict reader knows both; a word the key does not take is refused by the same reader |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin/registry`, `internal/le/plugin/declarations`, `pkg/plugin/rpc`, `pkg/plugin/sdk`; this spec changes the page | "`./le plugin declarations check` holds the two readings together, in both directions and field by field" | agrees | The table gains the two registration fields, each saying the gate holds it equal to the Stage 1 key. The `FatalOnConfigError` row of the same table is child 1's and child 5's |
| `docs/architecture/plugin/plugin-system.md` | The process boundary | same directories | "Both readers therefore call one" | agrees | Read: the paragraph on a plugin's command declaration crossing the boundary. The two facts are scalar values a plugin writes on both literals, not a list one function answers; the paragraph gains one sentence saying the gate compares them too |
| `docs/architecture/api/commands.md` | A plugin declares a pipe operation the same way | `internal/component/plugin/registry`, `internal/le/plugin/declarations`, `pkg/plugin/rpc`, `pkg/plugin/sdk`; this spec changes the page | "`./le plugin declarations check` gates BOTH channels." | agrees | Read: the three paragraphs on the gate. The command and pipe comparison is unchanged; one sentence is added saying the gate also compares the two scalar facts, and points to `plugin-system.md` for them |
| `docs/architecture/api/process-protocol.md` | 5-Stage Startup Protocol | `internal/component/plugin/registry`, `pkg/plugin/rpc`, `pkg/plugin/sdk`; this spec changes the page | "The declaration is VOLUNTARY." | agrees | Read: the paragraph "Failure-Policy Declaration (Stage 1)" and the lines before it. A paragraph of the same form is added beside it for `mandatory` and `essential-service`: voluntary, what absence means, and that another word fails the declaration. The rest of this section was not read; child 1 rewrites its "Tier-Ordered Startup" |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | `internal/component/plugin/server/stage1_help.go` and `startup.go`, `internal/component/command/answer_shape.go` | "cannot write an unbounded string into the daemon log." | agrees | The help anchor names `refuseUnsummarizedCommandNodes` and `refuseNodeHelp`. The latter calls `validateDeclaredText`. Keep those server checks and `validateShapeDecls` in place. The answer-shape anchor names `clampDeclared`. When the shared bound moves to `pkg/plugin/rpc`, move only the clamp reference out of that server anchor and add the RPC source for both shared functions. Refusals still bound a quoted value to 64 bytes. |
| `docs/architecture/api/ipc_protocol.md` | Plugin-Provided Commands | `pkg/plugin/rpc`, `pkg/plugin/sdk`; this spec changes the page | "The same message carries `failure-policy`" | agrees | Read: the end of the section, from the pipe entries on. One sentence is added: the same message carries `mandatory` and `essential-service`, with the pointer to `process-protocol.md` |
| `docs/architecture/command-ownership.md` | `plugins/` -- Self-Contained Feature Owners | `internal/le/plugin/declarations` | "fails with the package and the command when the two" | agrees | Read: the paragraph on `commandDecls()` and its anchors. It describes the command comparison, which is unchanged, so the sentence stays true and the page is not edited |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/plugin/registry`, `internal/le/plugin/declarations`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "The pipe wins: a command path names the subject" | agrees | No command, subcommand or pipe is added or changed |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/registry`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "Every engine operation names the message it carries or" | agrees | No engine operation is added: the two keys ride the existing Stage 1 declaration, and no plugin identity is authorized differently |
| `docs/architecture/api/process-protocol.md` | Design decisions | same directories | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery is untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | same directories | "At boot, a plugin that only an optional dependency edge loads" | agrees | This child changes no start outcome: nothing reads the declared default until child 1, which carries the departure from this row |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/plugin/registry`, `pkg/plugin/rpc` | "it keeps the line intact and places an inline" | agrees | No config line and no `\| implied` output is touched |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "Everything on the bus is a participant named by" | agrees | The two facts are not bus messages; `Sends`, `Receives` and `ParticipantNodes` are unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "A `send > to` list written on a participant" | agrees | No destination list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "A `receive > from` list limits who may address" | agrees | No receive list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "A send and a receive allow-list of message names" | agrees | No allow-list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "What is written on the participant and what is" | agrees | No bus filter is compiled differently |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "The bus does not arbitrate between participants: no exclusive-role" | agrees | The declarations give the bus nothing to arbitrate: they state facts about the declaring plugin alone |
| `docs/architecture/api/architecture.md` | Design decisions | same directories | "One display shows every registered default beside what the" | agrees | The declared default is a registered default. Nothing acts on it in this child, so no relationship is implied yet; child 1 makes it decide and child 2 shows it under `\| implied`, through the accessor this child adds |
| `docs/architecture/core-design.md` | Design decisions | `pkg/plugin/rpc` | "Each plugin registers its own implied entry" | agrees | A missing declaration carries the default yes. The plugin may declare no. C-7 explains the encoding. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/plugin/registry`, `internal/le/plugin/declarations`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "A commit fails when it configures a feature that" | agrees | Untouched: no commit verdict changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "A configuration that holds such a mismatch is refused" | agrees | Untouched: no start, reload or validate verdict changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | Untouched: no verifier or annotation changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "Every data-plane selector names the plane it programs" | agrees | Untouched: `DataPlane` and `ProgramsFIB` keep their one meaning; the essential service is a field of its own and no selector value |
| `docs/architecture/core-design.md` | Design decisions | same directories | "BGP egress next-hop rewriting belongs exclusively in the export" | agrees | Untouched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Untouched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "are BGP engine steps compiled into" | agrees | `rpc.FilterInsertion` is not widened: the two keys are fields of the declaration itself |
| `docs/architecture/core-design.md` | Design decisions | same directories | "Within an export chain, explicit next-hop sets" | agrees | Untouched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "Explicit next-hop addresses in" | agrees | Untouched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "applies only to forwarded routes and preserves the originator-chosen" | agrees | Untouched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | same directories | "Every automatic filter-chain member Ze inserts" | agrees | Untouched: no chain member is inserted or displayed |
| `docs/architecture/core-design.md` | Design decisions | same directories | "Ze always starts. The configuration of one service never" | agrees | This child changes no start outcome. A declaration it refuses (an unknown word) is a plugin failing its Stage 1, which today's rules judge as they judge any refused declaration; child 1 carries the departure from this row |
| `docs/architecture/core-design.md` | Design decisions | same directories | "The rule of 2026-11-23 above, that a configuration which" | agrees | Untouched: the data-plane mismatch at start is not changed |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/registry`, `internal/le/plugin/declarations`, `pkg/plugin/rpc`, `pkg/plugin/sdk` | "With no daemon running, a command that parses a" | agrees | Query mode reads the two keys through the same decoder as the daemon, so a config command with no daemon validates against the same declaration; a line whose word the type refuses is answered as the decoder's operator error, and the program is never listed with a default it did not state |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "An install of Ze that is not a package" | agrees | Untouched: nothing is installed or laid out |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The launcher runs the latest installed version, unless an" | agrees | Untouched: the launcher is not changed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The systemd unit that ze install systemd writes runs" | agrees | Untouched: no unit is written |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "Old versions are kept: installing a version removes no" | agrees | Untouched: no version is installed or removed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "The version commands take the spelling the CLI grammar" | agrees | Untouched: no command is added or spelled |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "There is no install.sh. The Linux tarball holds its" | agrees | Untouched: no release artifact changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "Ze does not require root to run. It runs" | agrees | Untouched: no privilege is needed to declare or to read a declaration |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same directory | "A first-release version directory holds ze alone: the VPP" | agrees | Untouched: no directory layout changes |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/registry` | "The BGP RIB resolves next hops against directly connected" | agrees | The BGP RIB still loads `connected` through the dependency its own registration declares; the default `mandatory` value is a separate field that loads nothing, and `connected` declares `yes` like every plugin (what its failure at boot then does is child 1's, its former choice C-1) |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Stagger eligible routing protocol starts by one second" | agrees | The mandatory declaration governs failure handling and does not affect the interval between protocol starts. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Start configured SSH without waiting for VPP firewall programming" | agrees | Management membership does not make pending VPP programming a prerequisite for SSH. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Start eligible routing protocols in ascending order" | agrees | The declaration controls failure handling. The configured distance determines routing startup order. |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/plugin/registry` | "Start interfaces first, then configured SSH independently of BGP" | agrees | The declaration identifies management plugins. The hub owns SSH and orders startup independently of the mandatory value. |
| `docs/architecture/hub-architecture.md` | Stage 1: Declaration Messages | `internal/component/plugin/registry` (`boot.go`: anchor and `// Design:` page) | "The same message carries what the plugin asks ze to do when the plugin fails" | agrees | Read: "What the daemon does at start", "Stage 1: Declaration Messages" (its "Failure policy (Stage 1)" paragraph), "Boot effects", "Before Anything: the plugin setup gate", "Current 5-Stage Protocol". The two keys ride the same message beside `failure-policy`, and the paragraph sends its reader to `process-protocol.md` for the values, which AC-24 edits, so this page is not edited. A declaration whose word the type refuses is a refused Stage 1 declaration on the paths of the start table, as an unknown `failure-policy` word is today; what that does to the start is child 1's. "Boot effects" describes `Registration.BootEffect`: the two fields run nothing at boot |
| `docs/plugin-development/README.md` | Core Types | `pkg/plugin/sdk` (`startup_error.go`: `// Design:` page) | "Stage 1 declaration (= `rpc.DeclareRegistrationInput`), passed to `Run` and `RunOrDeclare` by pointer" | agrees | Read: "1. Create a Plugin", "3. Configure Ze", "Architecture", "Core Types", "Lifecycle". The alias is kept, so the row stays true. The table lists the SDK's types without `FailurePolicy`, and the default's type joins the SDK the same way, with no row here. The example's `sdk.Registration` states neither key, so that plugin is mandatory and provides no essential service (A-1). The keys are documented in `protocol.md`, which this page links for the protocol |
| `docs/architecture/doctor-and-health-checks.md` | The runtime phase: checks only the daemon runs | `pkg/plugin/rpc` (`types.go`), `pkg/plugin/sdk` (`report.go`), `internal/component/plugin/registry` (`doctor.go`, `setup.go`) | "through the `DoctorChecks` of the `sdk.Registration` it sends at Stage 1," | agrees | Read: "The runtime phase: checks only the daemon runs" (to the doctor worker paragraphs), "Plugin lifecycle checks" (its check table), "Where each owner registers its check". This child declares no check, raises nothing and adds no code; the essential service is a declared fact, not a `DoctorChecks` entry (Existing Mechanisms). The warning for an essential plugin set to `no` is child 3's one check. The `hub-services-not-started` paragraph's "Ze always starts" is the row child 1 departs from |
| `docs/architecture/config/transaction-protocol.md` | Plugin SDK | `pkg/plugin/rpc` (`types.go`), `pkg/plugin/sdk` (`config_tx.go`, `config_tx_gate.go`, `sdk_callbacks.go`, `restart_text.go`, `sdk.go`, `journal.go`), `internal/component/plugin/registry` (`registry.go`) | "At Stage 1, the plugin sends `sdk.Registration` with the roots it reads and" | silent | Read: "Plugin SDK" with its Stage 1 table, "Broken Plugin Recovery". The table lists the declaration fields the config transaction reads, and neither new key takes part in a transaction. The failure-policy checks a recovery's handshake runs are unchanged |
| `docs/architecture/plugin-manager-wiring.md` | Stage 1 Registration: Config Transaction Fields | `pkg/plugin/rpc` (`types.go`) | "Stage 1 (`declare-registration`) includes fields for the config transaction protocol:" | silent | Read: that section, "Process Lifetime (PluginManager owns)", "Phase 2: Protocol Handshake (Server owns)", "Auto-Load Flow". The table names the transaction fields only, and the two keys start, spawn or order no process |
| `docs/architecture/config/syntax.md` | bus | `internal/component/plugin/registry` (`registry.go`) | "Whether to restart when the process exits (subject to Stage 1 `failure-policy`)" | silent | Read: "bus" (its keyword table), "The upstream check a role inserts" (the registry anchor, `FilterTypes`). This child adds no config: the `bus` keywords are unchanged, and the `plugin { mandatory { } }` section is child 1's, documented by it |
| `docs/guide/plugins.md` | When a Reload Changes a Plugin's Capability | `pkg/plugin/sdk` (`restart_text.go`: `// Design:` page) | "The restart steps a refusal ends with give the route for the ze that refused." | silent | Read: that section, "Bus Endpoint Settings", "External Plugins with Their Own YANG Schema and Commands", and each line holding "mandatory". No operator-visible behaviour changes in this child. The "Storage and Policy" description of `bgp-rib` ("Mandatory Route Information Base") and the "Route Filters" kind "Mandatory" use the word in other senses; child 1, which edits this guide when the word names the config section, owns that wording |
| `docs/architecture/plugin/rib-storage-design.md` | Original source terminal removal and late validation | `pkg/plugin/rpc` (`enums.go`, `selected.go`) | "is an owner-terminal state event" | silent | Read: the two anchored passages, and each line holding "mandatory" ("Mandatory FlowSpec authorization", "the mandatory selecting RIB"): a FlowSpec term, not the plugin declaration. `enums.go` gains an enum; `ReasonPeerRemoved` and the selected-output declaration are unchanged |
| `docs/architecture/update-cache.md` | Opting In | `pkg/plugin/rpc` (`types.go`) | "A plugin declares itself as a cache consumer during Stage 1 registration:" | silent | Read: both sections and "Consumer Tracking". `cache-consumer` is another optional key of the same declaration, unchanged; the two new keys take its shape, an absent key meaning the default |
| `docs/architecture/system-architecture.md` | 5-Stage Protocol (Per Plugin) | `pkg/plugin/rpc` (`types.go`) | "The RPC of each stage, its input and its answer are in" | agrees | Read: "5-Stage Protocol (Per Plugin)", "Third-Party Plugins", "Schema Registration". The page sends the reader to `process-protocol.md` for the input, which AC-24 edits; the `respawn` comment naming `failure-policy` is unchanged |
| `docs/architecture/resolve.md` | Clearing a resolver cache | `pkg/plugin/rpc` (`resolver_cache.go`), `pkg/plugin/sdk` (`sdk_resolver_cache.go`) | "no list of owners exists anywhere." | silent | Read: that section. `ResolverCaches` is another Stage 1 key, judged by a Stage 1 check; unchanged |
| `docs/architecture/firewall/firewall-irr.md` | A crash starts the plugin again | `pkg/plugin/rpc` (`types.go`) | "The plugin declares `failure-policy: restart`, so a process that ends is started" | silent | Read: that section. The plugin keeps its `failure-policy`; whether a firewall plugin states an essential service is child 3's |
| `docs/architecture/api/wire-format.md` | JSON Conventions | `pkg/plugin/rpc` (`framing.go`, `message.go`, `conn.go`, `answer_write.go`, `batch.go`, `types.go`) | "Keys use kebab-case" | agrees | Read: "Framing", "Method Naming", the "Response Mapping" anchors, "JSON Conventions". The keys are `mandatory` and `essential-service`. No method is added, so method naming and framing are untouched |
| `docs/architecture/api/json-format.md` | Common Fields | `pkg/plugin/rpc` (`bridge.go`, `remote_as.go`) | "still carries its mandatory, explicit `peer-owner` in the receipt." | silent | Read: the two anchored passages: BGP event JSON, not the declaration |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Both ESP forms on one inbound state | `pkg/plugin/rpc` (`bridge.go`, `conn.go`, `mux.go`), `pkg/plugin/sdk` (`report.go`, `sdk.go`) | "`sdk.Plugin.RaiseIssue` builds a request local to the call; the pipe path" | silent | Read: the anchored paragraph, and the line holding "mandatory" (RFC text on the DF bit). The RPC and report paths are untouched |
| `docs/architecture/plugin/show-enrichers.md` | The decisions | `pkg/plugin/rpc` (`bridge.go`) | "An external plugin declares its enrichers at Stage 1 registration, not after" | agrees | Read: the whole page. The two facts are declared the same way: in the Stage 1 declaration, never after ready |
| `docs/architecture/behavior/peer-lifecycle.md` | What the End-of-RIB marker orders, and what it does not | `pkg/plugin/rpc` (`remote_as.go`) | "carries the peer's AS as `rpc.RemoteAS`, through" | silent | Read: the anchored paragraph, and the line holding "mandatory" (an RFC 4271 FSM attribute). BGP behaviour, untouched |
| `docs/architecture/rib/unified-locrib.md` | Authoritative selected views | `pkg/plugin/rpc` (`route_view.go`) | "The daemon owns the selected-view service for the system RIB. Its Open, Read" | silent | Read: the opening of that section, at the anchor. The selected-view RPCs are untouched |
| `docs/architecture/zefs-format.md` | Key Registry | `pkg/plugin/rpc` (`state.go`) | "`ze-plugin-engine.yang` models the largest one" | silent | Read: "Key Registry". The state RPC bounds are untouched |
| `docs/architecture/config/apply-ordering.md` | The decisions | `pkg/plugin/rpc` (`types.go`) | "as `modify`: a default would give a create the dependencies of a change in" | silent | Read: the verb, cycle, readiness and contract paragraphs of that section. They govern config operations. The nearest shape, a missing value never read as a default, is not this child's case: the ruling makes "declared nothing" the default `yes`, the guard that relies on it is named (Required Reading, principles), and an unknown word is refused, never read as either value |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `pkg/plugin/rpc` (`types.go`) | "travel. The payload names the protocol and the engine looks the name up with" | silent | Read: the opening, that section and "Scope" (its "mandatory" is the forked RIB's route-metrics feed). The route-install wire is untouched |
| `docs/architecture/wire/nlri.md` | AFI/SAFI Registry | `pkg/plugin/rpc` (`types.go`), `internal/component/plugin/registry` (`registry.go`) | "Ze uses the canonical `afi/safi` names from the family registry:" | silent | Read: the anchored passages. The registry functions they cite (`SectionRouteParserFor`, `DecodeNLRIByFamily`) are untouched |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `pkg/plugin/sdk` (`config_tx.go`) | "uses `handleConfigure` as the install. Its Stage 1 `WantsConfig` requests both:" | silent | Read: the anchored paragraph. `WantsConfig` and `ConfigTx` are untouched; the filter is a BGP filter, whose service word is child 3's |
| `docs/architecture/dns/server-harness.md` | Boot binds leniently, a reload binds all or nothing | `pkg/plugin/sdk` (`config_tx.go`) | "boot (Stage 2) policy: a listener that cannot be bound, or DoT and DoH TLS" | silent | Read: that section. The bind policies are untouched; what a boot failure of the plugin then does is child 1's |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: one transaction owns runtime config and the export chain | `pkg/plugin/sdk` (`config_tx.go`, `config_tx_gate.go`) | "`sdk.ConfigTx` retains the parsed IS-IS config and its compiled export chain as" | silent | Read: that section. The transaction is untouched; IS-IS is an IGP of the ruling's essential services, whose word child 3 writes |
| `docs/architecture/ospf/ospf-4-component-config.md` | Decisions | `pkg/plugin/sdk` (`config_tx.go`) | "fails, `ErrRunningConfigLost` makes rollback retry the running configuration," | silent | Read: the anchored decision. Untouched; OSPF's service word is child 3's |
| `docs/architecture/provisioning/dhcp-server.md` | Config reload | `pkg/plugin/sdk` (`config_tx.go`) | "error at boot fails the plugin and aborts the whole daemon start, so it logs" | silent | Read: "Config reload". This child changes no start outcome; the sentence describes today's outcome for a plugin that declares `yes`, which child 1 decides from the resolved value |
| `docs/architecture/provisioning/image-server.md` | Config reload | `pkg/plugin/sdk` (`config_tx.go`) | "alone: `sdk.ConfigTx` finds the parsed config equal to the running one and" | silent | Read: "Config reload". Untouched |
| `docs/architecture/provisioning/tftp-server.md` | Config reload | `pkg/plugin/sdk` (`config_tx.go`) | "configure is not strict: a configure error at boot fails the plugin and aborts" | silent | Read: "Config reload". As for `dhcp-server.md`: today's outcome for a plugin that declares `yes`, child 1's to decide |
| `docs/plugin-development/handlers.md` | Route filters | `pkg/plugin/sdk` (`filter_conformance.go`, `sdk_native.go`: `// Design:` page) | "pass to `p.Run`: that Stage 1 declaration is all ze knows of a third-party" | agrees | Read: "Registration", "Route filters" (the insertion paragraphs), "TryEngineNative". The two facts are stated the same way, in the `Registration` passed to `p.Run`, because that declaration is all ze knows of a third-party plugin |
| `docs/plugin-development/metrics.md` | Plugin Metrics | `pkg/plugin/sdk` (`metrics.go`, `metrics_series.go`: `// Design:` page) | "produce the observations use the existing `ConfigureMetrics` callback in the" | silent | Read: the opening, "Implementation Pattern", "A plugin run in its own process". A declaration is not an event and adds no metric |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Current Ze State | `pkg/plugin/sdk` (`metrics.go`), `internal/component/plugin/registry` (`registry.go`) | "`ConfigureMetrics func(reg any)` remains on `plugin.Registration`." | silent | Read: the anchored passages of both sections. `ConfigureMetrics` is untouched |
| `docs/architecture/module-tiers.md` | The two axes | `pkg/plugin/sdk` (`sdk.go`) | "package from a genuine core candidate. It catches every registration shape:" | silent | Read: "The two axes". No package is placed or moved |
| `docs/architecture/rib/forward-handle.md` | The fast-path tracker | `pkg/plugin/sdk` (`sdk.go`) | "Tracker `Stop` fences callback admission before joining its worker and releasing" | silent | Read: the anchored paragraph. Untouched |
| `docs/architecture/firewall/firewall-domain-group.md` | A write the store refuses | `pkg/plugin/sdk` (`sdk_callbacks.go`) | "process that answers doctor. The plugin declares a `runtime` check," | silent | Read: that section. Its Stage 1 doctor check is untouched; a firewall plugin's service word is child 3's |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Decisions | `pkg/plugin/sdk` (`sdk_callbacks.go`), `internal/component/plugin/registry` (`registry.go`) | "Config-path auto-loading runs it as an internal plugin goroutine in the daemon," | silent | Read: the three anchored passages (auto-load, the inventory, config apply). `PluginsForConfigPaths` is untouched: the declared default loads nothing |
| `docs/architecture/behavior/signals.md` | Startup Paths | `pkg/plugin/sdk` (`signal.go`) | "There is one startup path, `runYANGConfig`, and every config takes it:" | silent | Read: "Startup Paths". The start path is untouched in this child |
| `docs/architecture/traffic/fw-7b-backend-hardening.md` | The context comes from the plugin's own signal handler | `pkg/plugin/sdk` (`signal.go`) | "The traffic component's `runEngine` synthesises the context from its own plugin" | silent | Read: the opening of the anchored section. Untouched |
| `docs/architecture/diagnostics/crash-capture.md` | The decisions | `internal/component/plugin/registry` (`boot.go`) | "never repeats it. The registration's engine is a no-op that nothing auto-loads:" | silent | Read: the boot-effect decision. The `crashes` registration states neither fact, so it declares `yes` like every plugin (AC-15) |
| `docs/architecture/plugin/feature-gates.md` | Committed plugin source population | `internal/component/plugin/registry` (`compiled_out_value.go`, `config_need.go`, `gated_plugins.go`, `gated_plugins_gen.go`, `seal.go`) | "An expression the reader cannot resolve, an ambiguous schema source or changed" | agrees | Read: "Committed plugin source population", "What makes the declared list complete", "The one invariant", the opening of "The registration shapes" and of "Naming a plugin the build left out". The walk of AC-15 and AC-23 is the declarations check, not this inventory (Existing Mechanisms), and it keeps the inventory's rule: a default it cannot read is a finding, never a `yes` (R-1, R-2). The accessors answer "not registered" apart from a value, as the page has a caller tell a name `Lookup` finds from one it does not; naming the tags of a plugin the build left out stays `GatedPluginTags` |
| `docs/architecture/static-routes.md` | A main-table route reaches the FIB through the Loc-RIB | `internal/component/plugin/registry` (`dataplane_writer.go`) | "the config selects, static and `bgp-epe` alike. It keys on the registration, so" | silent | Read: the anchored passage. `JudgeDataPlaneWriter` is untouched; static routes is a service of the ruling, whose word child 3 writes |
| `docs/features/ai-first.md` | Structured Diagnostics | `internal/component/plugin/registry` (`doctor.go`: `// Design:` page) | "The readiness checks `ze doctor` runs report codes from the same table, which the" | silent | Read: "Structured Diagnostics". No code is added in this child |
| `docs/architecture/api/update-syntax.md` | Accumulator → Family Support | `internal/component/plugin/registry` (`registry.go`) | "fields only. The plugin declares this with `NLRISectionCarriesAttributes`." | silent | Read: the anchored passage. Untouched |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | `internal/component/plugin/registry` (`registry.go`) | "for every process whose registration declares `FencesLiveForwards`, resolved" | silent | Read: the two anchored passages, and the line holding "mandatory" (FlowSpec authorization). `RelaysOnRSFastPath` and `FencesLiveForwards` are untouched |
| `docs/architecture/dns/geodns.md` | Observability | `internal/component/plugin/registry` (`registry.go`) | "Metrics are registered through `ConfigureMetrics(reg any)` into the host" | silent | Read: "Observability". Untouched |
| `docs/architecture/api/process-protocol.md` | Query Mode: Stage 1 and No Stage 2 | `internal/component/plugin/cli` (`main.go`: anchored, `answerQuery`); this spec changes the page | "For a plugin the ze binary carries, `cli.Run` answers from the looked-up registration and calls no plugin code." | agrees | Read: the whole section, to "Tier-Ordered Startup". `answerQuery` keeps answering from the registration alone and calls no plugin code; the registration now holds the two facts, so the answer states them. The table's "the same line, byte for byte for the same declaration" holds for the two facts once the gate holds the two literals equal (AC-23, AC-32). One sentence is added after "Two routes write that line": a carried plugin's answer states the default and the essential service its registration states. The reader's paragraph gains that a refused word is shown as the refusal, as a text-era declaration is |
| `docs/architecture/fleet-config.md` | Interval negotiation and device-side hidden source producers | `internal/component/plugin/server` (the managed server, registry, history, chain, audit, report, sample-source, visibility and doctor files: anchored, fifteen of them also `// Design:` page), `internal/component/plugin` (`types.go`, `ipc/tls.go`, `doctor/check_managed_runtime.go` and others: anchored) | "in its Stage 1 `CommandDecl` list with `Hidden: true`. `FleetSampleCollector`" | silent | Read: the 25 anchored sections, from the page's opening through "Hub certificate and client trust" (among them "Device registry", "Per-Client Secrets", "What doctor reads from the managed listener", "Config Storage (Hub Side)", "The baseline and the hold", "RPCs", "Inventory and health reporting", this section, the history, chain, audit and alarm sections, "Connection Lifecycle", "YANG Structure" and "First start trust"). They describe the managed listener, its RPCs, stores, doctor codes and certificates. The one line on a Stage 1 declaration is this one: a forkable plugin's hidden `show fleet source` command in its `CommandDecl` list, which this child leaves as it is, and which the declarations gate keeps comparing. No fleet code, key, RPC or doctor code changes: both packages gain tests and comment edits, and the server's bound of declared text moves to `rpc`, which no section of this page names (a search of `docs/` and `ai/` for `clampDeclared` and `validateDeclaredText` finds `process-protocol.md` and the rule alone). The page holds no line with "mandatory", "essential", "failure-policy" or "declare-registration" |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server`, `internal/component/plugin` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Untouched: no listener or certificate; the server gains tests and comment edits, and its bound of declared text moves to `rpc` |
| `docs/architecture/fleet-config.md` | Design decisions | same directory | "An authorized operator can commit the first or a later version" | agrees | Untouched: no fleet web operation |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default" | agrees | Untouched: `ze init` is not changed |
| `docs/features/interfaces.md` | Design decisions | same directory | "`ze init --confirm` takes only an explicit answer" | agrees | Untouched. The same rule shape holds here: `mandatory` takes only `yes` or `no`, and any other word is refused, never read as either |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/plugin/server` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Untouched: an ExaBGP endpoint's wrapper states neither key, so it is mandatory and provides no essential service, like any endpoint |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same directories | "ExaBGP wrapper endpoints request `base64`" | agrees | Untouched: no event delivery format |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/server`, `internal/component/plugin` | "After the configured offline grace period from declaration" | agrees | Untouched: no fleet alarm timer |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The looking glass may serve plain HTTP" | agrees | Untouched: no listener |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same directory | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | Untouched: no certificate selection |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same directory | "A certificate that cannot be presented never stops ze from starting" | agrees | Untouched: this child changes no start outcome; the refusal of a word is a refused Stage 1, which child 1 judges |
| `docs/architecture/pki/tls-listeners.md` | Decision: doctor reads the parsed config, not the live store | `internal/component/plugin/server` (`managed_apply.go`: anchored and `// Design:` page; `managed_serve.go`: anchored) | "`CheckCertReference` validates a configured name against a config parsed" | silent | Read: that section. It covers the certificate reference checks of the web, looking glass and managed listeners; no listener, certificate or doctor code is touched; the server gains tests and comment edits, and its bound of declared text moves to `rpc` |
| `docs/architecture/overview.md` | 4.1 Plugin Server (`internal/component/plugin/server/`) | `internal/component/plugin/server` (`server.go`: anchored) | "Manages plugin lifecycle and communication:" | silent | Read: that section. It lists the server's roles; the server gains tests and comment edits, its bound of declared text moves to `rpc`, and no role changes |
| `docs/architecture/traffic/traffic-usage-monitor.md` | The monitor provider registry | `internal/component/plugin/server` (`handler.go`: anchored) | "`RegisterMonitorProvider` is the generic registry, and it is the" | silent | Read: that section. No monitor provider is registered or changed |
| `docs/architecture/encoding-context.md` | RawMessage Integration | `internal/component/plugin` (`types.go`: anchored) | "type RawMessage struct {" | silent | Read: that section. `RawMessage` is untouched; the root package gains a test and comment edits only |
| `docs/architecture/plugin/component-boundaries.md` | The Bus was deleted, not kept beside the stream system | `internal/component/plugin/server` (`engine_event.go`: anchored), `internal/component/plugin` (`manager/manager.go`: `// Design:` page) | "The Bus was absorbed into the stream system behind a public `ze.EventBus`" | silent | Read: that section, and the page's opening with "The four components" (the `ze.PluginManager` row). No event is emitted and no `pkg/ze` interface changes |
| `docs/architecture/diagnostics/event-history-rings.md` | Event History and FSM Transition Rings | `internal/component/plugin/server` (`event_ring.go`: anchored and `// Design:` page; `dispatch.go`, `engine_event.go`, `engine_event_gateway.go`: anchored) | "no debug logging and no external tooling. Three rings supply it." | silent | Read: the page's opening, at the anchors. A declaration is no event, and no ring changes |
| `docs/architecture/rib-transition.md` | Ordinary selected-route advertisement | `internal/component/plugin/server` (`dissemination.go`: anchored) | "Attach one `bgp-rib` process to the source and destination peers with the" | silent | Read: that section. `ResolveDisseminationOwner` and route advertisement are untouched |
| `docs/architecture/pki/pki-store.md` | The PKI certificate store | `internal/component/plugin` (`leaf.go`: anchored) | "Shared certificate infrastructure: CA certificates and device certificates" | silent | Read: the page's opening, at the anchor, and each line holding "mandatory" (a YANG `confirm` leaf and RFC 9190). `ServingLeaf` is untouched |
| `docs/architecture/container/runtime.md` | The container runtime | `internal/component/plugin` (`all/all_ze_container.go`: anchored) | "How Ze runs an OCI container itself: the upstream `runc` library" | silent | Read: the page's opening, at the anchor, and each line holding "Stage 1" (the drain budget, the runtime checks and the sibling commands the plugin declares there). Those declarations are unchanged; the `container` registration states neither new fact, so it declares `yes` like every plugin (AC-15), and the ruling names no container service |
| `docs/architecture/isis/isis-5-adjacency.md` | Decision: a failed Hello send warns once per failure run | `internal/component/plugin` (`issuequeue/raises.go`: anchored) | "A Hello that does not go out (the link is down, the kernel refuses the frame," | silent | Read: that section. `RunRaises` is untouched; IS-IS's service word is child 3's |
| `docs/architecture/iface/management.md` | The resolver fan-out discards the oldest, never the newest | `internal/component/plugin/server` (`engine_event.go`: anchored) | "A second subscriber reads the same three events: the logical-name resolver. It" | silent | Read: that section. Event dispatch is untouched |
| `docs/architecture/l2tp/subscriber-session-model.md` | Pool ownership across reload | `internal/component/plugin/server` (`reload_compensation.go`: anchored) | "An external pool process is refused before configuration callbacks or SDK" | silent | Read: that section. The refusal of an external pool process is a placement rule of the pool plugin, not a word of its declaration, and reload compensation is untouched |
| `docs/architecture/plugin/plugin-relationships.md` | Startup Tiers | `internal/component/plugin/server` (`autoload_reasons.go`, `startup_optional.go`: anchored; `autoload_required.go`: anchored and `// Design:` page; `autoload_required_test.go`: `// Design:` page) | "A written block keeps its owner's failure fatal to the start." | silent | Read: that section, which holds the anchors and the `autoload_required.go` label (a required plugin kept running and shown as implied). It states what a start failure does and what `\| implied` shows. This child changes neither: the declared default loads, orders and shows nothing until children 1 and 2 read it, and child 1 owns this section's start sentences |
| `docs/architecture/api/capability-contract.md` | Startup Protocol (✅ DONE) | `internal/component/plugin/server` (`delivery_graph.go`: anchored), `internal/component/plugin` (`process/process.go`: anchored) | "On timeout/failure: plugin marked failed, startup aborted" | silent | Read: that section and "Config Validation (✅ DONE)". The stage timeouts and the capability check of the delivery graph are untouched; what a failed plugin does to the start is child 1's |
| `docs/architecture/ospf/bfd-client.md` | Decisions | `internal/component/plugin/server` (`startup_autoload.go`: anchored) | "BFD plugin is absent logs a warning and opens no session. BFD is additive: a" | silent | Read: that section. Config-path auto-load (`getConfigPathPlugins`) is untouched: the declared default loads nothing |
| `docs/architecture/cli/error-surface.md` | The operator error | `internal/component/plugin` (`types.go`: anchored) | "from three parts, all required: what went wrong, why it matters, and the" | agrees | Read: that section. The refusal of a word a key does not take is one `opererr` operator error, built once by `rpc.DecodeDeclaration`, which holds the fact, with the problem (plugin, key, word), the why and the fix (the words the key takes and the page) of AC-21; the readers pass it on without appending to it |
| `docs/architecture/diagnostics/procfs-diagnostics.md` | The decisions | `internal/component/plugin/cli` (`main.go`: anchored), `internal/component/plugin` (`process/host_inspect.go`: `// Design:` page) | "in `internal/component/plugin/cli/main.go` strictly after the query-mode fast" | agrees | Read: that section. `answerQuery` is that fast path: it gains the copy of the two facts (AC-32), still calls no plugin code, and still writes its line and exits before the sampling is enabled. Host-side inspection is untouched |
| `docs/architecture/config/environment.md` | Env Var Registry | `internal/component/plugin` (`declarations.go`, `process/process.go`, `process/connect_back.go`: anchored; `process/process_config_env_test.go`, `process/process_env_test.go`: `// Design:` page) | "unchanged. The live plugin start and the declaration query both build the child" | silent | Read: "Env Var Registry" (its OS and shell spellings, the two test labels) and "Plugin Start". No env var is added; the declaration query keeps its environment, and the two keys are read from the line it writes |
| `docs/architecture/aaa-tacacs.md` | Accounting hangs off one dispatch point | `internal/component/plugin/server` (`command.go`: anchored; `rfc8907_accounting_test.go`: `// Design:` page) | "Every dispatched command, from SSH exec, the interactive TUI, the local CLI and" | silent | Read: that section and "Authorization arguments are enforced", whose "mandatory attributes" are TACACS+ attributes. Command dispatch is untouched |
| `docs/architecture/meta/role.md` | Learned role lifecycle | `internal/component/plugin/server` (`delivery_graph.go`: anchored) | "For a peer whose role is observed, the learned value is re-established on" | silent | Read: that section. BGP role behaviour, untouched |
| `docs/architecture/debugging/plugin-testing.md` | Examples | `internal/component/plugin/cli` (`test_cmd.go`: anchored; `test_cmd_modules_test.go`: `// Design:` page), `internal/component/plugin/server` (`config_test.go`: anchored), `internal/component/plugin` (`capability_injection_test.go`: anchored) | "The list names each module under the file name its yang package registers," | silent | Read: "Options", "Examples", "Troubleshooting", "Hostname Plugin Tests", "Capability Injection Tests". `ze plugin test` is untouched: the change to `internal/component/plugin/cli` is `answerQuery` alone |
| `docs/architecture/irr-owner.md` | Who may touch which key | `internal/component/plugin/server` (`dispatch_state_owner_stopped_test.go`: `// Design:` page, "reads go to the daemon store, not to the owner") | "store, not to the owner, so a consumer reads the stored copy while the owner" | silent | Read: that section, which holds the label's sentence, and "What a consumer reads". State key grants and reads are untouched |
| `docs/features/interfaces.md` | Compound Commands (Auto-Ensure Parent) | `internal/component/plugin/server` (`ensure.go`: `// Design:` page, "Auto-ensure parent resources for compound commands") | "The mechanism is driven by the `ze:ensure-exists` YANG extension on the" | silent | Read: that section. Its "That report is mandatory" is the ensure-exists contract of a creation handler, not the declared default; the ensure chain is untouched |
| `docs/architecture/exabgp-bridge.md` | Script exit, respawn, and route ownership | `internal/component/plugin/server` (`failure_policy.go`, `reload_declarations.go`: anchored), `internal/component/plugin` (`process/delivery.go`, `process/event_queue.go`: anchored) | "The wrapper declares `failure-policy: restart` at" | agrees | Read: that section, "Virtual session capabilities and migration output" and "Cost breakdown". The wrapper keeps its `failure-policy: restart`, a word that decodes as today; an unknown word there is now the decoder's operator error (AC-21). It states neither new key, so its endpoint is mandatory and provides no essential service. Its Stage 1 capability declarations and `RefuseChangedDeclarations` are untouched |
| `docs/architecture/mcp/overview.md` | Auto-Generated Tools | `internal/component/plugin/server` (`local_bridge.go`: anchored) | "`CommandLister` returns every registered CLI command (`CommandInfo`). The" | silent | Read: that section. No command is added, so no tool is |
| `docs/architecture/cli/command-verbs.md` | Action verbs and their selector | `internal/component/plugin/server` (`arg_faults.go`, `command.go`, `handler.go`, `ensure.go`: anchored; `incomplete.go`: anchored and `// Design:` page; `send_test.go`: `// Design:` page), `internal/component/plugin` (`types.go`: anchored) | "Two declarations make the selector mandatory, and both are owed." | silent | Read: "Read verbs and their guarantee", "Action verbs and their selector", "Everything is a selector the operator types", "Narrowing and shaping: the pipe layer", "Idempotency: what the model records", and "The send shape" (the `send_test.go` label). Their "mandatory" is a selector leaf. No verb, selector or pipe changes |
| `docs/architecture/testing/ci-format.md` | The compiled observer API | `internal/component/plugin` (`process/process.go`: anchored), `internal/component/plugin/server` (`dispatch.go`: anchored) | "Compiled `.ci` observers live under `internal/test/fixture`. They use" | silent | Read: that section and "expect=event". The new `mandatory-declaration-conformance.ci` embeds a script plugin and uses neither a compiled observer nor an event step |
| `docs/architecture/memory/lifetime-contracts.md` | A. WireUpdate — eager copy | `internal/component/plugin` (`process/selected_owner.go`: anchored) | "Received-UPDATE `RawBytes` point at a reactor receive buffer reused after the" | silent | Read: that section. Buffer lifetimes are untouched; a declaration is decoded into a value it owns |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | `internal/component/plugin/server` (`command.go`: anchored) | "Only the SSH password callback sets it, from the accepted socket peer: a unix" | silent | Read: that section. Credential masking is untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 4: an attack-response table is cleared at the next start | `internal/component/plugin/server` (`startup.go`, `startup_autoload.go`: anchored) | "`runPluginPhase` starts all engines before their handshakes, then" | silent | Read: that section and "Rule 3: teardown belongs to the firewall engine, gated by config". The plugin phase order and the teardown are untouched: the declared default orders and starts nothing. The firewall's service word is child 3's |
| `docs/architecture/fleet-alarms.md` | Alarm kinds | `internal/component/plugin/server` (`managed_alarms.go`, `managed_alarms_kinds.go`, `managed_alarms_store.go`, `managed_alarms_version.go`, `register_alarms.go`: anchored and `// Design:` page; `managed_chain.go`, `managed_serve.go`: anchored; two test files: `// Design:` page), `internal/component/plugin` (`doctor/check_managed_runtime.go`, `types.go`, `yang/ze-plugin-conf.yang`: anchored) | "Kinds register into an open hub registry so later features add a condition without editing a central list" | silent | Read: "Configuration", "Alarm kinds", "Alarm causes", "Device offline", "Occurrence identity and reconnect semantics", "Storage keys and retention bounds", "Operator commands". No alarm, key or command changes |
| `docs/architecture/l2tp/cpe-1-pppoe-client.md` | Scripted kernel tests | `internal/component/plugin/server` (`startup.go`, `daemon_restart.go`: anchored) | "The plugin coordinator carries its tree to the production server, which selects" | silent | Read: that section and "Original native writer and retained cleanup". Startup config delivery and the restart are untouched |
| `docs/architecture/config/yang-config-design.md` | `ze config fmt`, `dump`, `diff` and `graph` take the same route | `internal/component/plugin` (`declarations.go`: anchored; `all/config_claims_test.go`, `all/schema_build_bench_test.go`: anchored), `internal/component/plugin/server` (`server.go`, `stage1_checks.go`, `stage1_schema.go`, `stage1_schema_test.go`: anchored; `external_roots.go`: `// Design:` page, "config claim model") | "command by running each external plugin of the file in declare mode" | agrees | Read: "Phase 2: Registered (plugin-contributed)", "Publishing the joined set to the whole process", that section, and "Claim Completeness Gate" (the claim model). `show plugin declarations config` keeps reading each external plugin in declare mode through the query reader; a line whose word its type refuses is shown as the decoder's refusal (AC-21), never as a program declaring nothing. The publish and the Stage 1 `schema-unchanged` entry compare YANG modules, and the two keys carry none |
| `docs/plugin-development/testing.md` | The report | `internal/component/plugin` (`conformance/run_context_test.go`: `// Design:` page, "an actively canceled query is not a plugin violation") | "a key ze does not know, the retired `schema` key among them, fails the row with the daemon's own refusal" | agrees | Read: "Checking That a Program Is a Valid Plugin" (the label's cancellation paragraph), "The report", "What this version does not judge". The `declaration-decodes` row reads the line as the daemon reads it; a word a key does not take now fails it with the daemon's own refusal too (AC-21, `mandatory-declaration-conformance.ci`). The sentence stays true, so the page is not edited; the words each key takes are `protocol.md`'s (AC-24) |
| `ai/rules/plugins.md` | Directives | `internal/component/plugin` (`all/all_ze_*.go`: `// Design:` page, "feature-gated plugin composition"; `all/health_rpcs_owner_test.go`: `// Design:` page, "a plugin owns its whole surface, its rpcs included") | "its declaration MUST be a pure value, and every side effect MUST sit inside the function that a declaration query never calls" | agrees | Read: "Directives" and the first point of "Feature-Gate Registration". Each plugin states its two facts in its own registration, so a removed plugin takes its declaration with it; the two facts are values, and `answerQuery` copies them without calling plugin code. No composition-root file changes |
| `ai/rules/plugins.md` | Directives | same labels; this spec changes the rule (its point file `ai/rules/points/plugins/directives/bound-and-clean-every-declared-text.md`) | "A text a plugin declares that reaches an operator MUST be bounded, and MUST be refused when it carries a control character its shape does not allow." | agrees | Read: the point as `ai/rules/plugins.md` prints it, under "Directives". The essential-service word reaches an operator (child 3's `ze doctor` row), so it is a declared text under this rule: bounded at 32 characters and refused for any control character, through `validateDeclaredText`, "where the next declared text joins". It is checked where the declaration is decoded, which is before the handshake stores it ("The check runs at Stage 1, before the declaration is stored") and also before query mode and the conformance checker read it. A refused word is quoted through `clampDeclared`. Both move into `pkg/plugin/rpc` so the decoder can call them; the point's last sentence is edited to name them there, in the phase that moves them |
| `ai/rules/cli.md` | Directives | `internal/component/plugin/server` (`session_output_yang_test.go`, `response_format_audit_test.go`: `// Design:` page) | "Every JSON key MUST be lowercase kebab-case matching its YANG leaf or config tree key" | agrees | Read: the two points the labels name. The new keys are `mandatory` and `essential-service`, kebab-case. No command answer changes, so the structured-payload point is untouched |
| `docs/architecture/cli/command-namespacing.md` | Which register a token belongs to | `internal/component/plugin/server` (`grammar_audit_test.go`: `// Design:` page, "CLI command grammar gate") | "Feeder 7 of the grammar gate checks all of this." | silent | Read: that section. No command, token or flag is added |
| `docs/guide/command-reference.md` | show plugin list | `internal/component/plugin` (`plugin_info_test.go`, `register_test.go`: `// Design:` page) | "The plugins compiled into this binary, and what each one's own `init()`" | silent | Read: that section with its key table. Its keys are unchanged: this child adds no key to the answer, and where the declared default is shown is child 2's (`\| implied`) |
| `docs/architecture/bgp/replay-cursor.md` | The decisions | `internal/component/plugin` (`process/clear_out_sent_barrier_test.go`: `// Design:` page) | "an external plugin, and can be logged and read." | silent | Read: that section and "Stale replay and evidence boundary". The replay cursor is untouched |
| `docs/architecture/cli/command-completion.md` | The three completion paths are distinct | `internal/component/plugin/server` (`arg_completion.go`, `command.go`, `command_registry.go`, `local_bridge.go`, `register_plugin_restart.go`, `startup.go`, `system.go`: anchored; `arg_completion.go` and five test files: `// Design:` page) | "A builtin `ArgCompleter` receives the completed argument values after the" | silent | Read: the four anchored sections, "The producers", "What Tab and `?` reveal", "Why web sources at request time" and "The three completion paths are distinct", which hold what the five test files' labels name (live and position-aware arguments, caller overlays, registered operational input). They describe how each surface lists, completes and explains commands, and that `signalStartupComplete` freezes the command registry. No command, argument completer or explanation is added, `request plugin restart` keeps offering every configured plugin, and the server gains tests of its Stage 1 readers and comment edits, and moves its bound of declared text to `rpc`, which these sections do not name. The page holds no line with "mandatory", "essential", "failure-policy" or "declare-registration" |
| `docs/architecture/testing/runner-architecture.md` | How a suite's child processes end | `internal/component/plugin` (`sysproc.go`, `sysproc_linux.go`, `startup_coordinator.go`: anchored), `internal/component/plugin/server` (`server.go`: anchored) | "`plugin.KillGroupOnCancel` is what closes it." | silent | Read: the two anchored sections, "How a suite's child processes end" and "Shared reporting". They describe the fork attributes and cancellation every runner child takes from `plugin.NewSysProcAttr`, `plugin.StartChild` and `plugin.KillGroupOnCancel`, and the plugin-startup stall window that `StartupCoordinator.WaitForStageProgress` and `defaultStageTimeout` bound. This child forks nothing and changes no stage timeout: both packages gain tests and comment edits, the server's bound of declared text moves to `rpc`, and `mandatory-declaration-conformance.ci` runs under the runner as it is. The page's one "mandatory" (an editor test's replacement load) lies outside both sections, in another sense |
| `docs/architecture/web-interface.md` | Per-User Editor | `internal/component/plugin/server` (`arg_completion.go`, `command.go`: anchored), `internal/component/plugin` (`types.go`: anchored) | "Operational completion overlays the current plugin registry on each request." | silent | Read: the whole of "Per-User Editor". Its anchors are browser completion through `Server.WithArgCompletion` and `WireArgCompletion`, operational recognition through `RecognizesCommand`, and the config permission strings `types.go` declares. No completion, recognition or permission string changes: both packages gain tests and comment edits, and the server's only code change, its bound of declared text moving to `rpc`, reaches none of them. The page's two lines holding "mandatory" (a blank control of the admin command form, an API's `age` member) lie outside the section, in other senses |
| `docs/architecture/bgp/on-demand-origination.md` | Constraints the code does not state | `internal/component/command` (`usage.go`, `completer.go`: anchored) | "The model states the obligation the handler enforces." | silent | Read: the two paragraphs before the anchors (the `ze:modifier "one-of"` usage line and completion, and `parseTrailingOpts`). They describe the usage line and completion of a FlowSpec command; neither `modifierChildren`, `usageOneOfToken` nor `matchChildren` changes |
| `docs/architecture/cli/root-namespace-grammar.md` | Decision: a seventh feeder for which register a token belongs to | `internal/component/command` (`grammar/flags.go`: `// Design:` page and anchored) | "Feeder 7 asks the four questions `ai/rules/cli.md` asks of a flag, from source." | silent | Read: that section, "Decision: a declared name is a literal or a package constant" and "Decision: F3 asks about the flag, never about the registration". They describe the flag-register checks; no flag, root or check changes |
| `docs/architecture/testing/interop.md` | Querying Ze | `internal/component/command` (`pipe.go`: anchored) | "`Ze.cli(command)` is the only way to ask the Ze daemon anything." | silent | Read: that section, to its anchors. It describes how an interop checker reads a piped answer; `collectPipeMeta`, `injectPipeMeta` and `unwrapSingleKeyArray` are untouched, and no interop scenario is owed (Functional Tests) |
| `docs/architecture/testing/interop.md` | Design decisions | same directory | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite or scenario is added, and no kernel capability is checked or enrolled |
| `docs/guide/config-editor.md` | Editing Modes | `internal/component/command` (`registry/config_commit.go`: `// Design:` page, "daemon-owned configuration publication") | "A stored editor's direct `Save` needs its owning publication callback when the" | silent | Read: the backup and publication paragraphs of "Editing Modes" (`--backup`, `PublishArtifactConfig`, the active version, the stored editor's `Save`). Configuration publication is untouched: this child adds no config and changes no commit |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Ze refuses to run VPP unmanaged. When VPP is external" | agrees | The new fields describe plugin startup. They neither transfer ownership of a VPP process nor change how Ze reconnects to it. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "through a systemd unit, or by starting the binary directly" | agrees | The new fields describe plugin startup. They neither transfer ownership of a VPP process nor change how Ze reconnects to it. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "After a failure, when the VPP process is alive, forwarding" | agrees | The new fields describe plugin startup. They neither transfer ownership of a VPP process nor change how Ze reconnects to it. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "When VPP could have crashed or stopped forwarding, Ze reflects" | agrees | The new fields describe plugin startup. They neither transfer ownership of a VPP process nor change how Ze reconnects to it. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "One timer: the alive test and the loss declaration use" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "As soon as a loss is declared, Ze makes sure" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "has exactly two forms. (1)" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "systemd configuration: Ze cannot be sure that an OS update" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Two limits. The alive test and the loss declaration use" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Form (1) adopts on the presence of data ("We should" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "A recovery deadline and a crash-loop limit (N restarts inside" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "After a withdrawal Ze keeps retrying recovery with a growing" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "The VPP loss itself triggers no withdrawal: no VPP-backed interface" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "A process on VPP's API socket whose pidfd does not" | agrees | VPP liveness, recovery timers and route withdrawal stay with the VPP supervisor. Neither new key is an instruction to restart a process. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Ze's own VPP build is always installed with Ze: no" | agrees | The registration adds no VPP binary, patch, packaging step or release dependency. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Ze starts only its own VPP, the one installed with" | agrees | The registration adds no VPP binary, patch, packaging step or release dependency. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Every Ze patch is ported to VPP version 26, and" | agrees | The registration adds no VPP binary, patch, packaging step or release dependency. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "Every appliance image carries Ze's VPP, test images included, by" | agrees | The registration adds no VPP binary, patch, packaging step or release dependency. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "The DEB "built the usual Debian way" of the row" | agrees | The registration adds no VPP binary, patch, packaging step or release dependency. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | the // Design: page of internal/component/iface/lcp_pair.go | "VPP is post-release. The first release ships the Linux kernel" | agrees | The registration adds no VPP binary, patch, packaging step or release dependency. |
| `docs/architecture/update-building.md` | Design decisions | the // Design: page of internal/component/iface/neighbor_table.go | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit" | agrees | Only the plugin declaration changes on the wire. BGP UPDATE construction and peer-session state stay unchanged. |
| `docs/architecture/update-building.md` | Design decisions | the // Design: page of internal/component/iface/neighbor_table.go | "A condition-flip rebuild of a direct row (`refeed-local`) is a" | agrees | Only the plugin declaration changes on the wire. BGP UPDATE construction and peer-session state stay unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "It may narrow that answer, extend it, transform it, or" | agrees | The fields belong to registration. They do not define a pipe operation. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "When BGP graceful restart is enabled, reserve storage for its" | agrees | The declaration neither configures graceful restart nor reserves BGP state. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "In `\| text` and `\| table` output, a record holding" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "`show bgp peer` and `show bgp family` are retired into" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "The shell commands `ze interface up`, `down`, `mtu` and `mac`" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Each operational subject owns one rich, logically nested data tree" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "`\| status` and `\| summary` are standard pipe commands across" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Human rendering (`\| text` and `\| table`) fits the terminal" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Identity-keyed maps no longer exist in `show bgp*` or anywhere" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "`peer` vs `address` field names across all five `show bgp`" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Uniform route payload shape and pipe lookup: Nest `show bgp rib`" | agrees | The query response carries registration metadata. Command names, operational records and their renderers are unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Every command that has `\| limit` keys declares one default" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "When the one word typed after a command names a" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "A word left over after a command's declared grammar, and" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Every command declares, for each of its `\| limit` keys" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "On `show bgp` and `show bgp rib`, whose `\| limit family`" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "A command may not register a view (a pipe operation" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "A configured object whose name is the word of a" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "The one word typed after `show bgp rib` is an" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/commands.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "`\| limit` is pre-processing: it narrows the command's own data" | agrees | The declaration adds no command argument, selector, view or pipe alias. The command grammar and evaluation order stay intact. |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to pkg/plugin/rpc/answer_write.go | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints" | agrees | Neither field grants a bus permission or changes the profile assigned to a participant. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | The management flag selects no listener address or transport security mode. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "Route distribution that is not normal BGP distribution is controlled" | agrees | A plugin reports its boot default without altering the route dissemination graph or any NLRI. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "An origin NLRI that carries an explicit `path-information` (Path Identifier" | agrees | A plugin reports its boot default without altering the route dissemination graph or any NLRI. |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "The dissemination role graph is compiled once per input generation" | agrees | A plugin reports its boot default without altering the route dissemination graph or any NLRI. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "The two rows of 2026-11-26 above hold for the additional" | agrees | Essential service names describe warnings. They do not replace the operator override or change configuration pruning. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "When a plugin whose `mandatory` value is `yes` fails at" | agrees | AC-35 puts management membership in the compiled registration. Only child 1 uses it to decide whether to exit or keep management running. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without" | agrees | Registration metadata leaves BGP filter subscriptions, peer validation and retry on commit unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | Registration metadata leaves BGP filter subscriptions, peer validation and retry on commit unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "An accepted configuration commit retries every BGP neighbour whose effective" | agrees | Registration metadata leaves BGP filter subscriptions, peer validation and retry on commit unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the" | agrees | Marking the firewall as a management plugin leaves its address leaf lists intact. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in" | agrees | The default carries no route or MPLS forwarding action. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "Ze provides the built-in `admin` and `read-only` authorization profiles that" | agrees | Neither a service name nor a management flag grants a role or privileges. |
| `docs/architecture/core-design.md` | Design decisions | anchored to pkg/plugin/rpc/bridge.go | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Declaring a service does not resolve or rewrite BGP prefix-list entries. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | anchored to pkg/plugin/rpc/enums.go | "The RIB owes no order between different prefixes it sends" | agrees | No declaration field orders RIB entries or changes the storage backend. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | anchored to pkg/plugin/sdk/sdk.go | "On vendor Linux kernels, the generated ze.service unit emits the" | agrees | A boot default does not select a kernel or rewrite a kernel capability check. |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | anchored to pkg/plugin/sdk/sdk_callbacks.go | "Replace `firewall domain-group` with an address group: a list fed" | agrees | Declaring firewall management membership adds no group type to firewall configuration. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Record the exact count, latest reason and time for each" | agrees | The decoder reports invalid registration words without touching forwarding counters. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The short form at the edge of the tree is" | agrees | The Stage 1 decoder reads JSON. It makes no change to configuration editing, printing, validation locations or storage. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A list the printer groups into one multi-entry block prints" | agrees | The Stage 1 decoder reads JSON. It makes no change to configuration editing, printing, validation locations or storage. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A validation hint whose line is the line that opens" | agrees | The Stage 1 decoder reads JSON. It makes no change to configuration editing, printing, validation locations or storage. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A deactivated list entry never shares its key with another" | agrees | The Stage 1 decoder reads JSON. It makes no change to configuration editing, printing, validation locations or storage. |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "`ze config edit -f` refuses a config name the folder's" | agrees | The Stage 1 decoder reads JSON. It makes no change to configuration editing, printing, validation locations or storage. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "we should use/store the hash of the yang we pre-compiled" | agrees | Both declaration keys use the existing RPC payload. There is no new YANG cache or compilation step. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A fresh download generates the built-in YANG cache on its" | agrees | Both declaration keys use the existing RPC payload. There is no new YANG cache or compilation step. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The interactive CLI and config editor follow shell key conventions" | agrees | The SDK fields have no effect on keyboard handling. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The settings a client gives feature X (the BFD timers" | agrees | A plugin default has no BFD client settings. BFD grammar and per-client ownership stay unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with" | agrees | A plugin default has no BFD client settings. BFD grammar and per-client ownership stay unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize" | agrees | A plugin default has no BFD client settings. BFD grammar and per-client ownership stay unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A session editor (SSH, attached console) offers adoption when it" | agrees | The management flag cannot grant editing rights or change how sessions are listed, adopted or discarded. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The adoption offer is by identity (account and origin). It" | agrees | The management flag cannot grant editing rights or change how sessions are listed, adopted or discarded. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Adopting requires the `config set` permission, the one typing the" | agrees | The management flag cannot grant editing rights or change how sessions are listed, adopted or discarded. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Only the sessions of the same user and the same" | agrees | The management flag cannot grant editing rights or change how sessions are listed, adopted or discarded. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The config editor's session verbs are verb first: `show sessions`" | agrees | The management flag cannot grant editing rights or change how sessions are listed, adopted or discarded. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The allow and deny source lists of a service are" | agrees | AC-35 describes who serves management. The service or WireGuard firewall still enforces its own source lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "WireGuard, whose socket the kernel holds, offers the same allow" | agrees | AC-35 describes who serves management. The service or WireGuard firewall still enforces its own source lists. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "`policy { address-group <name> }` is Ze's one named list" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Refuse the commit: a deny, drop or reject rule that" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "One keyword, `none`, may stand alone in any address list" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A deny, drop or reject rule whose own address list" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The row above that begins "One keyword, `none`" is superseded" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Every named definition a config references by `@name` lives under" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "An address group names each source of its members by" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A list may name a defined empty group alongside other" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A nonempty group with no address of the table’s family" | agrees | An essential service word identifies the service for a warning. It cannot define a group or change address membership or family validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | The new keys make no admission or commit decision. Prefix precedence and protection of the committing session stay with source access checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Equal-length matches on both service lists deny access. This applies" | agrees | The new keys make no admission or commit decision. Prefix precedence and protection of the committing session stay with source access checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "A management access change that would lock out the committing" | agrees | The new keys make no admission or commit decision. Prefix precedence and protection of the committing session stay with source access checks. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | AC-35 adds a management flag distinct from HoldsBoot. It does not authorize pruning any part of policy. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Investigate chained set lookups and XFRM marks before setting any" | agrees | A management declaration sets no IPsec expansion limit and performs no kernel lookup. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "An address group has at most one membership source among" | agrees | The metadata contains no address source, URL or inversion flag. Membership evaluation is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "An address group `url` accepts HTTP and HTTPS without a" | agrees | The metadata contains no address source, URL or inversion flag. Membership evaluation is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "Use the group-level `invert yes` modifier for the complement of" | agrees | The metadata contains no address source, URL or inversion flag. Membership evaluation is unchanged. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to internal/component/plugin/registry/registry.go | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | The metadata contains no address source, URL or inversion flag. Membership evaluation is unchanged. |
| `docs/features/interfaces.md` | Design decisions | the // Design: page of internal/component/iface/address_lease_test.go | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration" | agrees | The interface plugin supplies a management flag. Its interface state operations are unaffected. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/firewall/backend.go | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | Management plugin declarations do not control packet learning or expiry. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/firewall/backend.go | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | The management declaration does not partition runtime group membership by table. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | anchored to internal/component/firewall/backend.go | "Static policy groups hold values without per-entry expiry. This applies" | agrees | AC-35 neither creates an nftables table nor changes ownership of group elements. |
| `docs/architecture/cli/command-completion.md` | Design decisions | the // Design: page of internal/component/plugin/server/arg_completion.go | "A keyed `\| limit` key that declares a value check" | agrees | Neither new word is a command selector. Existing value checks still run. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "No default: refuse to start Looking Glass unless auth-mode (open" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "Login form + session cookie (matching the web UI), plus" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "Gate the JSON API under the same per-user authentication as" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "Enforce each authenticated user's RBAC profile against the underlying show" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "A browser that presents no credential to the web UI" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "The shared-secret authentication mode, and the leaf that holds its" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "The looking glass is a public service that needs neither" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/web-interface.md` | Design decisions | anchored to internal/component/plugin/server/arg_completion.go | "The RFC 8522 API follows the same rule as the" | agrees | Management membership does not configure a looking glass, authenticate web users or authorize API calls. |
| `docs/architecture/meta/role.md` | Design decisions | anchored to internal/component/plugin/server/delivery_graph.go | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | Plugin registration adds no BGP role or AS path handling. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | anchored to internal/component/plugin/server/failure_policy.go | "A peer with `rib from disable` answers a route refresh" | agrees | Older scripts can omit both words. No ExaBGP route handling or neighbor format changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | anchored to internal/component/plugin/server/failure_policy.go | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Older scripts can omit both words. No ExaBGP route handling or neighbor format changes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | anchored to internal/component/plugin/server/failure_policy.go | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Older scripts can omit both words. No ExaBGP route handling or neighbor format changes. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the // Design: page of internal/component/plugin/server/grammar_audit_test.go | "The token-position rule for operational commands stays unchanged. BGP family" | agrees | No new operational command or command token enters the namespace. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | the // Design: page of internal/component/plugin/server/grammar_audit_test.go | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | No new operational command or command token enters the namespace. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | the // Design: page of internal/component/plugin/server/managed_apply.go | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers" | agrees | The declaration cannot select an authentication mode for an HTTP endpoint. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/command/pipe.go | "End the historical 4.2 api-flow comparison when the first route" | agrees | The conformance fixture exercises a declaration independently of interop scenario selection or peer timing. |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to internal/component/command/pipe.go | "Repair the scoped VPN helper startup race in spec #4" | agrees | The conformance fixture exercises a declaration independently of interop scenario selection or peer timing. |

The first 50 rows were written in the design session of 2026-11-30. The 45
rows from `hub-architecture.md` on were written in a second session of the
same day: each page was read at the sections its derivation anchors (the source
file of the four directories it cites) and at every line holding a word of
this change, and its last column names those sections. A page whose sections
say nothing about a plugin's declaration is `silent` for that reason, never
for a section left unread. The 40 rows that follow the last decision row of
`tls-listeners.md` were written in a fourth session the same way, for the
pages `internal/component/plugin`, `internal/component/plugin/server` and
`internal/component/plugin/cli` derive: each page was read at every section
holding an anchor to one of their files, at the section a file's `// Design:`
label names, and at its lines holding "mandatory", "essential",
"failure-policy" or "declare-registration". The four page rows written last,
for `command-completion.md`, `runner-architecture.md`, `web-interface.md` and
the page row of `fleet-config.md`, were written in a fifth session the same
way, each page read whole at every section an anchor of the four directories
falls in. The rows of `process-protocol.md` "Filter Insertion", of the second
`ai/rules/plugins.md` point, and of the five pages `internal/component/command`
adds (its door, `on-demand-origination.md`, `root-namespace-grammar.md`,
`interop.md` and `config-editor.md`) were written in a sixth session, when the
bound of declared text moved to `rpc`, each page read at the sections its
anchors and labels name.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A compiled-in plugin's `registry.Register` call from `init()`.
- A plugin's Stage 1 declaration line, written by the SDK or by a program in any language: at the handshake, at the early read of `ze start`, or on stdout in query mode.
- The source of every plugin package, read by `./le plugin declarations check`.

### Transformation Path
1. A plugin author writes the default (`no`, or nothing for `yes`) and, for a plugin of an essential service, the service's word, in the plugin's `registry.Registration` and in the `sdk.Registration` its runner passes to the SDK.
2. `registry.Register` refuses a malformed service word, naming the plugin and the form a word takes; it stores the two fields with the rest of the registration.
3. `rpc.WriteDeclaration` writes the two keys only when the plugin stated them: a default that was not declared and an empty service are omitted from the line. The SDK route writes what the runner's `sdk.Registration` states; the route of a carried plugin, `answerQuery`, copies the registration's one value holding both facts into the declaration it writes, so both routes state the same two facts.
4. `rpc.DecodeDeclaration` decodes the line for every reader. The default's text decoding refuses a word other than `yes` and `no`, the service's a malformed word, and `failure-policy`'s a word other than its three, each with one refusal value naming the key, the word and the words the key takes. The decoder answers that value as an operator error that also names the plugin, and quotes the word, like an unknown key, through the bound of declared text (at most 64 bytes, then `...`). A refused declaration is no declaration: no reader holds a default from it, and each reader shows the refusal: the early read and the handshake fail the plugin's Stage 1 with it, `show plugin declarations` shows it in the plugin's row, and the conformance command fails its `declaration-decodes` row with it.
5. Two registry accessors answer, for a plugin name, the declared default (as `yes` or `no`, the undeclared case already turned into `yes`) and the declared service, each with whether the name is registered. The same turn from "declared nothing" to `yes` is one method of the default's type, so child 1 applies it to a Stage 1 declaration with the same function.
6. `./le plugin declarations check` reads both literals of each plugin package and reports a plugin whose two declarations differ on either fact.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin package ↔ registry | Two fields of the registration value handed over at `init()` | No |
| Plugin process ↔ engine | Two optional keys of the Stage 1 declaration, on the hub connection and on stdout in query mode | No |
| Plugin source ↔ gate | The two `Registration` literals, read from syntax | No |

### Changed-Wire Census

**Search evidence:** searches refreshed on 2026-12-13 over `examples/`, `internal/`, `pkg/`, `cmd/`, `test/`, `docs/` and `ai/`, in files of every type: `failure-policy` (the nearest existing key, to find every place a declared word is written, read or described), `declare-registration` in files that are not Go (to find writers in other languages), `DecodeDeclaration(` (every reader), `registry.Registration{` and `sdk.Registration{` (every Go writer), and `DeclareRegistrationInput{` in non-test Go (every writer that fills a declaration from something other than an `sdk.Registration` literal; the search of the first census missed this one, and with it `answerQuery`). Positive controls: the `declare-registration` search finds the Python plugin embedded in `test/plugin/filter-wire-python-plugin.ci`, and the `DecodeDeclaration(` search finds the daemon's handshake reader in `startup_driver.go`. No writer in another language exists outside the `.ci` files listed.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 declaration (JSON) | writer | `examples/plugin/go/main.go` `declaration` | The example passes the result to `Plugin.Run` | Keep the example working with both keys omitted. |
| Stage 1 declaration (JSON) | writer | `internal/component/plugin/ipc/rpc.go` `PluginConn.sendDeclareRegistration` | `MethodDeclareRegistration` in the IPC test path | The helper forwards the entire typed input. It needs no second list of fields. |
| Stage 1 declaration (JSON) | reader | `internal/test/pluginengine/pluginengine.go` `Engine.startup` and `internal/test/fixture/plugin_fixture_11.go` `eofNoSpin` | Both recognize `MethodDeclareRegistration` | These fixtures check the method only. They consume neither new value and must continue accepting old inputs. |
| Stage 1 declaration (JSON) | writer | `pkg/plugin/sdk/sdk.go` `Plugin.Run` and `pkg/plugin/sdk/sdk_query.go` `runOrDeclare` | `MethodDeclareRegistration` and `WriteDeclaration` | Carry both optional words on the live RPC and the single query line. Exercise both paths with the same SDK declaration. |
| Stage 1 declaration (JSON) | writer | `examples/plugin/python/ze_plugin.py` `registration` | Both the query line and the live call use this dictionary | Preserve omission in this example. The existing Python client must still work without either key. |
| Stage 1 declaration (JSON) | writer | `rpc.WriteDeclaration`, called by the SDK and by the ze binary for a plugin it carries | `declaration.go`: "Two binaries write it" | Preserve the function: it marshals the value it is given, so both keys are written when that value states them and omitted when not. It does not decide what a carried plugin's value holds: `answerQuery` does (next row) |
| Stage 1 declaration (JSON) | writer | The query answer of a carried plugin, `answerQuery` (`internal/component/plugin/cli/main.go`), for `ze plugin <name>` under `ZE_PLUGIN_MODE=declare`; read by the query-mode reader below | the `DeclareRegistrationInput{` search, and the function read | Change: today it copies four fields of the registration and would omit both facts while the plugin's live Stage 1 states them. It copies the registration's embedded value of the two facts in one assignment, so the query answer and the live Stage 1 state the same two facts (AC-32) |
| Stage 1 declaration (JSON) | writer | The conformance fixture of `internal/test/localdatacoverage` (`localdatacoverage.go`) | the `DeclareRegistrationInput{` search | Preserve: it declares one command and neither key, which stays valid |
| Stage 1 declaration (JSON) | writer | SDK literals under `internal/` identified by import path | the `sdk.Registration{` search | Preserve: none sets either field in this child, so no line changes. Child 3 sets `essential-service` in twenty of them |
| Stage 1 declaration (JSON) | writer | Programs embedded in `.ci` tests: the 22 candidate files under `test/plugin/` the `declare-registration` search finds, the Python plugin of `filter-wire-python-plugin.ci` among them | the search | Preserve: both keys are optional, and none of them writes either. The new test `mandatory-declaration-conformance.ci` embeds the one program that does |
| Stage 1 declaration (JSON) | writer | Go test fixtures, `internal/test/fixture` (`plugin_fixture_failure_policy.go` and its siblings) | the `failure-policy` search | Preserve: no fixture declares either key |
| Stage 1 declaration (JSON) | writer | A third-party plugin outside the repository | `ai/doors/system.md`, "Ze is a platform, and other people's code runs against it" | Preserve: both keys optional; documented in `docs/plugin-development/protocol.md` |
| Stage 1 declaration (JSON) | reader | The daemon's handshake, `startup_driver.go`, through `rpc.DecodeDeclaration` | the `DecodeDeclaration(` search | Preserve the call. It now refuses the two malformed values with the decoder's operator error, which it answers to the plugin and fails Stage 1 with; carrying the decoded fields into the process's registration is child 1's. Test: `TestStage1HandshakeRefusesUnknownMandatoryWord` |
| Stage 1 declaration (JSON) | reader | The early read at `ze start`, `readEarlyDeclaration` (`early_stage1.go`) | same search, and the function read | Preserve the call: the decoder's operator error is returned as it is, so the refusal names the key, the word and `yes` or `no`, never "its declaration is not valid JSON". Test: `TestEarlyStage1RefusesUnknownMandatoryWord` |
| Stage 1 declaration (JSON) | reader | Query mode, `declarationFromStdout` (`internal/component/plugin/declarations.go`) | same search, and the function read | Preserve the call: a line whose word the type refuses is answered as the decoder's operator error, which `show plugin declarations` shows in the plugin's row (`queriedDeclarationRow`), never a program declaring nothing. Today such a line is skipped. Test: `TestDeclarationFromStdoutKeepsTheUnknownMandatoryWordRefusal` |
| Stage 1 declaration (JSON) | reader | The conformance checker, `declarationDecodes` (`internal/component/plugin/conformance/checks.go`) | same search, and the function read | Preserve the call: `ze show plugin conformance run` fails its `declaration-decodes` row with the decoder's operator error, which names the key, the word and `yes` or `no` (AC-21). Tests: `TestRunFailsTheDecodeRowForAnUnknownMandatoryWord`, `mandatory-declaration-conformance.ci` |
| `registry.Registration` (in process) | writer | Compiled registration literals under `internal/` identified by import path | the `registry.Registration{` search and import resolution | Preserve: none sets either field in this child |
| `registry.Registration` (in process) | reader | The two new accessors; `Lookup` and `All` | `registry.go` | Change: two accessors added; `Lookup` and `All` carry the fields through the clone |
| `registry.Registration` (in process) | reader | `answerQuery` (`internal/component/plugin/cli/main.go`), on the registration `cli.Run` looked up | the function read | Change: it reads the embedded value of the two facts (AC-32) |

### Integration Points
- `registry.Registration` and `rpc.DeclareRegistrationInput` - the two declarations.
- `rpc.DecodeDeclaration` - the one reader, which refuses through the types.
- `Check` of `internal/le/plugin/declarations` - the comparison.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The keys travel in the one declaration message, written and read by its one writer and one reader |
| No unintended coupling (components stay isolated) | Yes | The registry already imports `pkg/plugin/rpc`; nothing new is imported anywhere |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: the enum convention, the strict decoder and the declarations walk are each extended |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot path: a declaration is read once per plugin start |
| Registration over hardcoding, outbound | Yes | Each plugin states both facts in its own registration |
| Registration over hardcoding, inbound | Yes | Asked of the registry, the decoder, the check and the test: a plugin arrives and nobody edits them. The registry answers its declaration, the check compares its two literals, and the test fails only if it declares `no`. No table of plugins or of services exists; a service is the word the plugin wrote |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A plugin that declares nothing declares `yes` | His words, as voice-transcribed: "by default all plugin register their name and the value is yes"; child 1's census ("every plugin of the tree keeps the default, so none writes `mandatory`") | All registrations and their runners are edited, their directories join Subsystems changed, and the check refuses a literal that states nothing | C-7 and declaration tests | unvalidated |
| A-2 | `ze show plugin conformance run` reports a declaration whose word the type refuses, with the type's words | `declarationDecodes` puts the error of `rpc.DecodeDeclaration` in its row's reason (read on 2026-11-30) | The checker needs a row for the refusal, in `internal/component/plugin/conformance`, which joins Subsystems changed | `mandatory-declaration-conformance.ci`, written first | confirmed |
| A-3 | `omitempty` leaves an undeclared default off the line, though its text marshalling refuses the zero value | `FailurePolicy` has the same two properties and the same tag, and declarations without it are written today | The default's marshalling writes nothing for the zero value instead of refusing it | `TestDeclarationOmitsUndeclaredMandatory` | unvalidated |
| A-4 | No gate compares the input leaves of the `declare-registration` YANG node with the keys of the type | A search of `ze-plugin-engine.yang` for `failure-policy`, a key the daemon reads, finds nothing | Two leaves are added to `ze-plugin-engine.yang`, and `internal/core/ipc/yang` joins Subsystems changed | Searched on 2026-11-30: the input of `rpc declare-registration` lists `protocol-version`, `config-completion`, `started-handler`, `source-policy-owner`, `source-policy`, `origin-intake`, `origin-admission-lookup`, `current-selection` and others, and no `failure-policy`. The tests of `internal/core/ipc/yang` that read the method assert named leaves one at a time (`TestOriginIntakeDeclarationAndUpdateDeadlineAreInSchema`: the `origin-intake` leaf; `TestRegistrationReplyDeclaresConfiguredIdentity`: the output's `plugin-name`); the only whole-set comparison of YANG leaves with a Go type's JSON fields there is of `update-route`'s answer (`rpc.UpdateRouteOutput`, `rpc.RouteAdmission`). The tests of `internal/core/ipc` name `DeclareRegistrationInput` only to marshal that one key, and no non-test Go file under `internal/le` names it. So no gate compares the input leaves with the type's keys | confirmed |
| A-5 | Every `registry.Registration` of the product is a composite literal under `internal/` | The search finds none under `cmd/` or `pkg/`; the check's own `scanRoot` comment says the same | The walk's root widens | The package floor of the walk, and the search repeated at implementation | confirmed |
| A-6 | The lenient `json.Unmarshal` of `DecodeDeclaration` hands back the error a field's `UnmarshalText` returned, so the decoder finds the refusal value with `errors.As` | `encoding/json` keeps the first error a text unmarshaler returns and answers it at the end of the decode; today's "not valid JSON" text for an unknown `failure-policy` word is that error | The refusal value is not found and the readers keep today's text; the decoder then finds the refused key by decoding the line into a map and asking each word type, still in `rpc` | `TestDecodeDeclarationRefusesUnknownMandatoryWord`, written first | unvalidated |
| A-7 | A struct embedded without a JSON tag in `DeclareRegistrationInput` puts its fields' keys at the top level of the declaration, and the strict decoder knows them | `encoding/json` promotes the fields of an untagged embedded struct; `DisallowUnknownFields` reads the promoted set | The keys nest under a key of their own and the wire changes; the fields are then written on each type separately and `answerQuery` copies them from one accessor of the shared type | `TestDecodeDeclarationCarriesMandatoryAndEssentialService` and `TestDeclarationOmitsUndeclaredMandatory` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A literal states the default through an expression the syntactic reader cannot resolve (a function call, a variable) | A plugin declares `no` and the tree test stays green | A value the reader cannot read is a finding and fails the tree test: it is never counted as `yes` |
| R-2 | The default is set by an assignment after the literal is built, which the literal reader never sees | The same | The walk reports an assignment to either field of a `Registration` value outside a literal as a declaration it cannot read |
| R-3 | A plugin's two declarations use different spellings of one value (the registry's name for a constant on one side, the SDK's on the other) and the check reports a false difference | A red gate on a plugin that agrees | The check resolves each side to its word before comparing; the constants and the two quoted words are the whole vocabulary of the default |
| R-4 | An external program writes a service word built to mislead an operator in a `ze doctor` row | A row that reads as another message | The word's form is letters, digits and hyphens of bounded length, refused at decode otherwise; child 3 prints it inside a fixed sentence |
| R-5 | A package that builds more than one `Registration` literal on a side (unpairable today) hides a `no` | A second registration in one package | The tree test reads every literal, paired or not; the pairing rule keeps refusing the package for the comparison |
| R-6 | A sibling describes the refusal of the unknown word, or the two fields, as its own work, and two children build it | A sibling's implementation adds a Stage 1 check-table entry or a field of its own | Closed in the text: child 1 names this child's AC-21 for the refusal and dropped its own test (653f36474a); child 3 reads its fields from this child (10ecd88df5); the umbrella's TDD table and Implementation Steps no longer name `TestStage1RefusesUnknownMandatoryWord` (dbcc3c430e). A review of either sibling checks it adds neither |
| R-7 | A reader keeps its own text for a refused word: the early read's "its declaration is not valid JSON", or query mode skipping the line so `show plugin declarations` lists a program declaring nothing | A reader's test sees another text than the decoder's operator error | The decoder answers an operator error (A-6), which each reader already passes on; one test per reader asserts the key, the word and `yes` or `no` in what it shows (AC-21) |
| R-8 | A plugin built on an older SDK declares neither key | None: both are optional | Read as `yes` and no service; pre-release, no compatibility is owed either way |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A declared `no` read as `yes`, or the reverse, once child 1 reads it. Alone, this child changes no behaviour of a running ze except the refusal of a malformed declaration |
| How is it reverted? | A revert of the implementation commits; nothing is stored and no declaration in the tree writes either key |
| Who else touches this path? | Every plugin's registration and Stage 1 declaration, by type; children 1, 2 and 3, which read the fields |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze show plugin conformance run` on a program whose declaration states `mandatory` `no` and an `essential-service` | → | the two keys, decoded by `rpc.DecodeDeclaration` | `test/plugin/mandatory-declaration-conformance.ci` |
| The same command on a program whose declaration states `mandatory` `maybe` | → | the refusal of the default's text decoding | `test/plugin/mandatory-declaration-conformance.ci` |
| `./le plugin declarations check` over the checkout | → | the comparison of the two facts in `Check` | `TestEveryRunnerDeclarationIsOnItsRegistration` (the existing test of the real tree), `TestEveryRegistrationDefaultsToMandatory` |
| `ze plugin <name>` under `ZE_PLUGIN_MODE=declare`, for a carried plugin | → | `answerQuery` writing the registration's value of the two facts | `TestQueryModeDeclaresTheRegistrationsMandatoryDeclaration` |

## Acceptance Criteria

The ids continue those of the set. AC-15 was named by child 1 for this child;
AC-20 to AC-24, AC-32 and AC-35 are new here (AC-35, added on 2026-11-30, is
the management-plane declaration child 1's C-11 (b) reads, the next id the
set had not used). AC-1 to AC-14, AC-16 to AC-19, AC-25 to AC-31, AC-33 and
AC-34 are the other children's.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-15 | Every `registry.Registration` and `sdk.Registration` literal under `internal/`, in every build flavor | Each declares the default `yes`: the registry accessor answers `yes` for every registered plugin, and a test that reads every literal from its syntax finds none that states `no` and none whose default it cannot read | A literal in a test file may state `no`: it registers no plugin of the product. A plugin that one day declares `no` changes this test on purpose, as the ruling allows ("a plugin could say no") |
| AC-20 | A compiled-in plugin whose registration states the default `no` and the essential service `firewall` | `registry.Register` accepts it; the registry answers `no` and `firewall` for its name, and `Lookup` carries both. For a name that is not registered both accessors say so, apart from any value | A registration that states nothing answers `yes` and no service: that is the declared default (A-1). A service word that is empty means "none" and is accepted |
| AC-21 | A Stage 1 declaration, from a plugin in any language, that states `"mandatory":"no"` and `"essential-service":"firewall"`; and the same declaration stating `"mandatory":"maybe"` | The first: `rpc.DecodeDeclaration` answers a declaration holding both, and `ze show plugin conformance run` passes the program's `declaration-decodes` row. A declaration built from the SDK's `Registration` with both set writes both keys; one that sets neither writes neither key. The second: `rpc.DecodeDeclaration` answers an operator error whose problem names the plugin, the key `mandatory` and the word `maybe`, whose why says ze reads the key to know whether it may start without the plugin, and whose fix says to write `yes` or `no` and names `docs/plugin-development/protocol.md`, "Stage 1: Registration (Plugin to Engine)". All four readers show that operator error, each proven by its own test: the handshake answers it to the plugin and fails Stage 1 with it; the early read at `ze start` returns it, never "its declaration is not valid JSON"; the query reader answers it as the refusal, so `show plugin declarations` shows it in the plugin's row, never a program declaring nothing; the conformance command fails its `declaration-decodes` row with it. The word is quoted through the bound of declared text: a `mandatory` word of 1 MiB is refused with its first 64 bytes followed by `...`, the operator error's text holds no more of it and stays under 1 KiB, and the same holds for a long `failure-policy` word and for a long unknown key | An explicit `"mandatory":"yes"` is accepted. A word of 64 bytes or fewer is quoted whole, so a short refused word reads as the plugin sent it. An unknown `failure-policy` word gets the same treatment, naming `restart`, `ignore` and `fatal`: it is the same defect today and is fixed by the same change. JSON that is no declaration keeps each reader's own text ("not valid JSON" at the early read), because no key or word can be named for it |
| AC-22 | An essential-service word that is not lower-case letters, digits and hyphens starting with a letter, or is longer than 32 characters | `registry.Register` refuses the registration, naming the plugin, the word and the form a word takes; `rpc.DecodeDeclaration` refuses the declaration, naming the word and the form. Both refusals come from one check, the word's text decoding, which applies `validateDeclaredText` (32 characters, one line) before the form, and both quote the word through the clamp of declared text: a word of 1 MiB is refused with its first 64 bytes followed by `...`, and the refusal's text stays under 1 KiB | The words child 3 writes (`interfaces`, `firewall`, `fib`, `rib`, `igp`, `bgp`, `static-routes`, `bgp-filter`, `route-filter`) are accepted. No closed list of services exists: any well-formed word is accepted, because the ruling forbids a central list |
| AC-23 | A plugin package whose `registry.Registration` and `sdk.Registration` state the default or the essential service differently, or one of which states a fact the other does not | `./le plugin declarations check` fails with one finding per fact, naming the package, the fact, what each literal states, and the file and line. Over the checkout it stays green | Two literals that both state nothing agree. A package that builds one literal only is passed over for the comparison, as today, and is still read for AC-15 |
| AC-24 | The pages that describe the two declarations | `docs/plugin-development/protocol.md` lists `mandatory` and `essential-service` in the Stage 1 table with their words and what absence means; `docs/architecture/api/process-protocol.md` describes the two keys beside "Failure-Policy Declaration (Stage 1)" and says in "Query Mode: Stage 1 and No Stage 2" that a carried plugin's answer states them, and `docs/architecture/api/ipc_protocol.md` names them where it names `failure-policy`; `docs/architecture/plugin/plugin-system.md` lists the two registration fields; `docs/architecture/api/commands.md` and `docs/architecture/plugin/plugin-system.md` say what `./le plugin declarations check` now compares | What the value decides (child 1), where it is shown (child 2) and which plugins declare a service (child 3) are described by those children's page edits |
| AC-32 | A compiled-in plugin whose registration states the default `no` and the essential service `firewall`, queried as `ze plugin <name>` under `ZE_PLUGIN_MODE=declare` | The line it writes decodes, through `rpc.DecodeDeclaration`, to a declaration stating `mandatory` `no` and `essential-service` `firewall`: the same two facts its live Stage 1 states, because `answerQuery` copies the registration's one embedded value of the two facts and the gate holds the registration and the runner's `sdk.Registration` equal on it (AC-23). A registration that states neither writes neither key. No list of the two facts' fields is written in `answerQuery` | Keys the registration has no field for (`failure-policy`, the config schema and the others of the comment "Stage 1 fields with no compiled-in twin are not answered") stay out of the query answer, as today: `answerQuery` calls no plugin code, and the registration is all it reads |
| AC-35 | The management-plane declaration child 1 reads under C-11 (b) (the 2026-11-30 row of `docs/architecture/core-design.md`, "Design decisions"): a compiled-in plugin states in its own `registry.Registration` that it serves the management plane, and `sysctl`, `interface`, `iface-dhcp` and `firewall` state it, `firewall` counting the WireGuard firewall plugin of `plan/post-release/features/spec-service-source-access-lists.md` (`internal/component/firewall/plugins/wireguard`), whose source lists are firewall configuration | `registry.Register` accepts the field; an accessor by plugin name answers yes for a registration that states it, no for one that does not, and says when the name is not registered, apart from any answer; `Lookup` carries the field. Over the real tree the three common registrations state it, plus `iface-dhcp` on Linux only, and the WireGuard firewall plugin's too once it is linked (whichever of the two specs lands second adds it to the test's expected set), so no list in the plugin server or anywhere else names them | The field is the registration's alone, not a Stage 1 key: the management plane is what the hub's own CLI and SSH server need from plugins at boot, which the compiled-in plugins that bring up the addresses and the filter provide, so `./le plugin declarations check` has no second literal to compare it with. Which plugins the field holds running, and when ze exits, is child 1's (its AC-3) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 6 | Writes a plugin in another language that says ze may start without it, and checks it before deploying | declaration line → `rpc.DecodeDeclaration` → conformance report | `mandatory-declaration-conformance.ci` |
| 7 | Adds a Go plugin and states a service in its registration only | the two literals → `./le plugin declarations check` → a finding naming the package | `TestCheckNamesAnEssentialServiceOnlyOneLiteralStates` |

Stories 1 to 5 are the other children's.

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestMandatoryTextRoundTrip` (`pkg/plugin/rpc`) | AC-21: `yes` and `no` encode and decode to themselves | |
| `TestMandatoryRefusesUnknownWord` (`pkg/plugin/rpc`) | AC-21: any other word is refused, naming both valid words | |
| `TestMandatoryUndeclaredReadsAsYes` (`pkg/plugin/rpc`) | AC-15, A-1: the one function that turns "declared nothing" into `yes` | |
| `TestDeclarationOmitsUndeclaredMandatory` (`pkg/plugin/rpc`) | AC-21, A-3: a declaration that states neither fact writes neither key | |
| `TestDecodeDeclarationCarriesMandatoryAndEssentialService` (`pkg/plugin/rpc`) | AC-21 | |
| `TestDecodeDeclarationRefusesUnknownMandatoryWord` (`pkg/plugin/rpc`) | AC-21, A-6: the refusal is an operator error naming the plugin, `mandatory`, the word, `yes` and `no`, and `protocol.md` | |
| `TestDecodeDeclarationRefusesUnknownFailurePolicyWord` (`pkg/plugin/rpc`) | AC-21: the same operator error for `failure-policy`, naming its three words | |
| `TestStage1HandshakeRefusesUnknownMandatoryWord` (`internal/component/plugin/server`, beside `TestStage1HandshakeRefusesUndecodableDeclaration`) | AC-21: the handshake answers the plugin with the operator error's text and fails Stage 1 | |
| `TestEarlyStage1RefusesUnknownMandatoryWord` (`internal/component/plugin/server`, beside `TestEarlyStage1RefusesUndecodableDeclaration`) | AC-21: the early read returns the operator error, and its text holds no "not valid JSON" | |
| `TestDeclarationFromStdoutKeepsTheUnknownMandatoryWordRefusal` (`internal/component/plugin`, beside `TestDeclarationFromStdoutKeepsTheDecoderRefusal`) | AC-21: the query reader answers declared with the operator error as refusal, not "declared nothing" | |
| `TestRunFailsTheDecodeRowForAnUnknownMandatoryWord` (`internal/component/plugin/conformance`, beside `TestRunFailsTheDecodeRowForTheRetiredSchemaKey`) | AC-21: the `declaration-decodes` row fails with the key, the word and `yes` or `no` | |
| `TestQueryModeDeclaresTheRegistrationsMandatoryDeclaration` (`internal/component/plugin/cli`, through the `parseDeclaration` helper of `main_test.go`) | AC-32: `no` and `firewall` in the query answer; neither key for a registration that states neither | |
| `TestEssentialServiceRefusesMalformedWord` (`pkg/plugin/rpc`) | AC-22: upper case, a space, a leading digit, 33 characters | |
| `TestDecodeDeclarationBoundsALongRefusedWord` (`pkg/plugin/rpc`) | AC-21: a `mandatory` word, a `failure-policy` word and an unknown key, each of 1 MiB, are each refused with the first 64 bytes and `...`, and the error's text is under 1 KiB | |
| `TestEssentialServiceBoundsALongRefusedWord` (`pkg/plugin/rpc`) | AC-22: a 1 MiB service word is refused with its first 64 bytes and `...`, under 1 KiB | |
| `TestClampDeclaredStopsOnARuneBoundary` (`pkg/plugin/rpc`) | The moved clamp: a value of 64 bytes or fewer is returned whole, a longer one is cut to 64 bytes or fewer on a rune boundary and ends with `...` | |
| `TestValidateDeclaredTextHoldsItsBoundAndShape` (`pkg/plugin/rpc`) | The moved validator: past the bound refused, a newline refused on one line and kept in a paragraph, every other control character refused in both, an empty text accepted | |
| `TestSDKDeclarationWritesMandatoryAndEssentialService` (`pkg/plugin/sdk`) | AC-21: a plugin built on the SDK names the type and its values from the SDK alone, and its declare-mode line holds both keys | |
| `TestRegistryAnswersDeclaredMandatoryDefault` (`registry`) | AC-20: `no` when declared, `yes` when nothing is, and "not registered" apart | |
| `TestRegistryAnswersDeclaredEssentialService` (`registry`) | AC-20 | |
| `TestLookupCarriesMandatoryAndEssentialService` (`registry`) | AC-20: the clone holds both | |
| `TestRegisterRefusesMalformedEssentialService` (`registry`) | AC-22 | |
| `TestRegistryAnswersManagementPlane` (`registry`) | AC-35: yes when stated, no when not, "not registered" apart, and `Lookup` carries the field | |
| `TestManagementPlaneDeclarations` (`internal/component/plugin/all`, beside `TestRegisteredPluginNames`, over every linked plugin) | AC-35: `sysctl`, `interface` and `firewall` answer yes on every platform. Require `iface-dhcp` only on Linux (`internal/plugins/iface/dhcp/register.go` has a Linux build constraint, as covered by `TestPlatformPlugins`). Reject any other positive answer except for the WireGuard firewall plugin of `spec-service-source-access-lists.md` once linked | |
| `TestRegisterBoundsALongEssentialServiceWord` (`registry`) | AC-22: a 1 MiB service word in a registration is refused with its first 64 bytes and `...` | |
| `TestEveryRegistrationDefaultsToMandatory` (`internal/le/plugin/declarations`) | AC-15: over the real tree, no literal states `no` and none is unreadable | |
| `TestCheckNamesAMandatoryDefaultTheTwoLiteralsStateDifferently` (same package) | AC-23 | |
| `TestCheckNamesAnEssentialServiceOnlyOneLiteralStates` (same package) | AC-23 | |
| `TestCheckAcceptsLiteralsThatStateNeitherFact` (same package) | AC-23: no finding for the shape every plugin has today | |
| `TestCheckReportsAMandatoryDefaultItCannotRead` (same package) | R-1, R-2 | |
| `TestCheckReadsTheDefaultOfAPackageItCannotPair` (same package) | R-5 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Length of the essential-service word, in characters | 1 to 32 when stated | 32 | N-A: an empty word means no service | 33 |
| Length of a refused word a refusal quotes whole, in bytes | 0 to 64 | 64 (quoted whole) | N-A | 65 (cut to 64 or fewer on a rune boundary, then `...`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mandatory-declaration-conformance` | `test/plugin/` | A script plugin that declares `mandatory` `no` and `essential-service` `firewall` passes `ze show plugin conformance run`; the same script declaring `mandatory` `maybe` is reported as refused, with both valid words | |

No interop scenario is owed: the plugin protocol's other implementation is a
plugin in another language, and the functional test's program is one, written
against the wire and not the SDK.

## Subsystems changed
- `pkg/plugin/rpc` - the default's enum and the service word's type, with their text encoding and refusals; the struct type holding the two facts, embedded in the Stage 1 declaration; the one refusal value of a refused word, which `DecodeDeclaration` answers as an operator error (`failure-policy`'s decoding answers it too); the bound of declared text, `clampDeclared` and `validateDeclaredText` with its shape type, moved here from the plugin server, through which every refusal of the decoder quotes what the plugin sent, the unknown key included. The decoder's doc comment, which says a refused declaration "carries a key ze does not know", names the refused word too.
- `pkg/plugin/sdk` - the SDK's names for the two facts' struct type, the default's type and its two values.
- `internal/component/plugin/registry` - the two facts' struct embedded in the registration, the refusal of a malformed service word, and the two accessors by plugin name; the management-plane field and its accessor (AC-35).
- `internal/component/sysctl` - the `sysctl` registration states the management-plane field (AC-35).
- `internal/component/iface` - the `interface` registration states the management-plane field (AC-35).
- `internal/plugins/iface/dhcp` - the `iface-dhcp` registration states the management-plane field (AC-35).
- `internal/component/firewall` - the `firewall` registration states the management-plane field (AC-35).
- `internal/le/plugin/declarations` - the comparison of the two facts between a plugin's two literals, the reading of every literal's default, and the tree test.
- `internal/component/plugin/cli` - `answerQuery` writes the registration's one declared value holding both facts, so a carried plugin's query answer states what its live Stage 1 states (AC-32), and its test.
- `internal/component/plugin/server` - tests: the handshake reader and the early read at `ze start` each surface the refusal of an unknown word as the decoder's operator error (AC-21); neither reader's code changes, because both already pass an operator error through. Code: `clampDeclared`, `validateDeclaredText` and its shape type are deleted here and the server's validators call them in `rpc`, with no change to what they refuse or quote. Comments: the early read's comment on an operator error from the decoder ("A declaration that carries a key ze does not know") and the handshake's comment above its `DecodeDeclaration` call ("a declaration carrying a key ze does not know") each name the refused word too (`ai/rules/stale-comments.md`).
- `internal/component/plugin/conformance` - tests: the `declaration-decodes` row fails with that refusal (AC-21). Comment: the one above the row's `DecodeDeclaration` call ("a key ze does not know fails here with the daemon's own refusal") names the refused word too. No other change.
- `internal/component/plugin` - tests: the query-mode reader `declarationFromStdout` answers that refusal, so `show plugin declarations` shows it (AC-21). Comments: the doc comment of `declarationFromStdout` ("carries a key ze does not know"), the comment above the row's refusal in the `show plugin declarations` row builder ("for a key ze does not know"), and the comment of the query result's `Refusal` field ("one that carries a key ze does not know") each name the refused word too. No other change.
- `internal/component/command` - `PluginShapesFromDecls` quotes a declared name through the clamp of declared text in `rpc`, and its comment, which says "clampDeclared lives in plugin/server, which imports this package, so this package's own clamp is the one used", says so instead. `echoValue` and every other user of it are unchanged.

Pages edited in the same phase as the code that makes each wrong:
`docs/plugin-development/protocol.md` (the Stage 1 table),
`docs/architecture/api/process-protocol.md` (a paragraph beside
"Failure-Policy Declaration (Stage 1)", and one sentence in "Query Mode: Stage 1
and No Stage 2"),
`docs/architecture/api/ipc_protocol.md` (one sentence),
`docs/architecture/plugin/plugin-system.md` (the registration fields),
`docs/architecture/api/commands.md` and `docs/architecture/plugin/plugin-system.md` (what the
declarations gate compares); in the phase that moves the bound of declared
text, keep the server help anchor in `docs/architecture/api/process-protocol.md`,
"Filter Insertion". Remove only `clampDeclared` from the server answer-shape
anchor. Add the RPC source for the shared clamp and text validator. Update
the last sentence of the rule point
`ai/rules/points/plugins/directives/bound-and-clean-every-declared-text.md`
(with `ai/rules/plugins.md`, `ai/rules/CORE.md` and `ai/rules/TRIGGERS.md`
regenerated from it by `./le ai rules update condensed`).

The readers of the fields are not changed here: the plugin server (child 1),
the implied report (child 2), the doctor check and each plugin that states a
service (child 3).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No RPC and no config node is added; the keys belong to an existing method (A-4) |
| YANG validation constraints | No | The words are refused by the types' text decoding |
| YANG custom validators | No | none |
| CLI commands/flags | No | No command is added; `./le plugin declarations check` and `ze show plugin conformance run` keep their grammar |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | No | The config section is child 1's |
| Functional test for new RPC/API | Yes | `test/plugin/mandatory-declaration-conformance.ci` |
| Pipe completeness | N-A | No command answer changes shape |
| Env var registration | No | None is added |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | N-A | The one new refusal is of a Stage 1 declaration. The existing refusal path does not report it as such today (the early read calls it "not valid JSON", query mode skips it); AC-21 makes the decoder answer an operator error that the four readers already pass on, so it reaches the operator on the paths a refused declaration takes today, under the codes those paths already carry. The warning for an essential plugin set to `no` is child 3's code |
| Prometheus counters/metrics | No | A declaration is not an event |
| BGP family surface | N-A | No family, capability or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope changed? | No | The feature page is edited by child 1, where the value starts to decide |
| 2 | Config syntax changed? | No | Child 1's |
| 3 | CLI command added/changed? | No | none |
| 4 | API/RPC added/changed? | Yes | `docs/plugin-development/protocol.md`, the Stage 1 table: two keys |
| 5 | Plugin added/changed? | No | No plugin states either fact in this child |
| 6 | Has a user guide page? | No | `docs/guide/plugins.md` is child 1's and child 3's |
| 7 | Wire format changed? | Yes | The Stage 1 declaration: `docs/plugin-development/protocol.md` |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/protocol.md`; `docs/architecture/api/process-protocol.md` and `docs/architecture/api/ipc_protocol.md`, beside `failure-policy`; `docs/architecture/plugin/plugin-system.md`, the registration fields |
| 9 | RFC behavior implemented? | No | none |
| 10 | Test infrastructure changed? | No | none |
| 11 | Affects daemon comparison? | No | none |
| 12 | Internal architecture changed? | Yes | `docs/architecture/api/commands.md` (what the declarations gate compares) |
| 13 | Route metadata keys? | No | none |
| 14 | Prometheus counters? | No | none |
| 15 | Registered plugin, command, capability or inventory changed? | No | none |
| 16 | Changed source files referenced by doc source anchors? | Yes | Derived at implementation by `./le spec citation anchors` |
| 17 | Existing docs show examples for this area? | Yes | `docs/architecture/plugin/plugin-system.md`, the registration fields and `./le plugin declarations check` |

## Design presentation

### What changes

A plugin can now say two things about itself, in the same place it already
says everything else: whether ze may start without it, and which essential
service it provides. A compiled plugin writes them in its registration and its
startup declaration. An external program in any language can send two keys
in its Stage 1 declaration, `mandatory` (`yes` or `no`) and `essential-service`
(a short word).

A plugin that says nothing is mandatory and provides no essential service.
Every plugin Ze has today says nothing about `mandatory`, so every one is
`yes`, and a test over the whole tree fails the day one says `no` without the
test being changed on purpose.

This change validates the declarations. Child 1 makes the default decide a start
failure, child 2 shows it, and child 3 writes the services and warns about
them. This child alone changes what ze does in three cases: a declaration with
a `mandatory` word that is neither `yes` nor `no`, or with a malformed service
word, is refused; that refusal, and the refusal of an unknown `failure-policy`
word, now name the key and the word wherever a declaration is read, where
today two readers call it "not valid JSON" or show nothing; and `ze plugin
<name>` in declare mode states the two facts of a carried plugin's
registration.

### Before and after

1. **A Go plugin that ze may start without.** Before: no way to say it. After:
   its registration and its Stage 1 declaration each state the default `no`.
   With nothing else changed, child 1 then leaves it out when it fails at
   start.
2. **A plugin in Python that provides the firewall and may be left out.**
   Before: its declaration is `{"protocol-version":1}`. After, it may send
   `{"protocol-version":1,"mandatory":"no","essential-service":"firewall"}`.
   The first form still means mandatory, no essential service.
3. **A declaration that states `"mandatory":"maybe"`.** Before: refused as a
   key ze does not know. After: refused for the word. At `ze start` the
   operator reads that plugin `acme` sent a Stage 1 declaration whose
   `mandatory` is `maybe`, why ze reads that key, and the fix: write `yes` or
   `no`, as `docs/plugin-development/protocol.md` lists the keys.
   `show plugin declarations` shows the same text in `acme`'s row, and
   `ze show plugin conformance run` fails its `declaration-decodes` row with
   it, before the plugin is deployed. Today an unknown `failure-policy` word
   reads "its declaration is not valid JSON" at `ze start` and an empty row in
   `show plugin declarations`; after, it gets the same kind of text.
4. **A Go plugin whose registration states the service `firewall` and whose
   runner states none.** Before: nothing to compare. After:
   `./le plugin declarations check` fails, naming the package, the fact (the
   essential service), that the registration states `firewall` and the runner
   nothing, and the file and line.
5. **Existing plugins.** The registry supplies `yes` for every current
   plugin without an explicit mandatory field. AC-35 adds a separate
   management flag to `sysctl`, `interface`, `firewall` and, on Linux,
   `iface-dhcp`. The flag stays out of the Stage 1 message. The WireGuard
   firewall plugin adds its flag when it lands.
6. **A carried plugin queried as `ze plugin <name>` in declare mode.** Before:
   the line holds its commands, pipes, claims and dissemination. After: it
   also holds `"mandatory":"no"` and the essential service when the
   registration states them, the same as the plugin's live Stage 1, and still
   neither key when it states neither.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Every registration writes `yes` in so many words, and the check refuses one that states nothing | All registrations and their runners edited to state what the ruling calls the default, and a field every future plugin must remember. C-7 retains compatibility with registrations that omit the field |
| The default is a boolean "may start without me" | A boolean cannot tell "declared `yes`" from "declared nothing" on the wire or in a literal, and its two words would be `true` and `false` where the config section and the ruling say `yes` and `no`. One vocabulary for the operator's entry and the plugin's default |
| The Stage 1 key is a plain string, and a Stage 1 check-table entry in the plugin server refuses an unknown word (child 1's first design) | Two of the four readers of a declaration never run that table, so query mode would accept a word the daemon refuses. `DecodeDeclaration` exists so "none of them can accept a declaration another refuses", and an unknown `failure-policy` word is already refused there |
| The essential service is a boolean "warn about me" | Child 3's warning names the service the router may run without; a boolean gives the operator the plugin's name only. The ruling's "declares that it is warned about" is met by stating the service |
| A closed list of service words in `rpc` | A central list of what the ruling says no list names; a third-party plugin of a service Ze does not know could not declare it |
| The registry reads the default out of the Stage 1 declaration type, one declaration for both readers | A compiled-in plugin's `sdk.Registration` is built inside its runner, which the registry cannot evaluate without starting it. The two literals stay, and the gate holds them equal, as it does for `Commands` |
| A runtime test over the linked registry in place of the syntactic one | It sees only the plugins of the flavor it was built in; the syntactic walk reads every build flavor at once |
| `answerQuery` copies the two new fields one by one, beside the four it copies today | A second field list of the two facts beside the registration's: a fact added later reaches the registration and the Stage 1 key and silently misses the query answer, as both facts would have today. One embedded value, copied whole, carries them all |
| A clamp of its own in `rpc` for the decoder's refusals, beside the plugin server's `clampDeclared` | A second statement of one bound, which drifts from the first; the server already imports `rpc`, so the one function can live where both reach it, and the rule names one place where a declared text joins |
| Each reader turns a refused word into its own message | Four texts for one refusal, and the two readers that get it wrong today show why: the decoder is the one place that knows the key and the word, and every reader already passes its operator error on |

### Documents departed from

none

### Choices for Thomas

[Plugin failure decisions](../../../docs/architecture/core-design.md#plugin-failure-decisions)
links the rulings to the code and tests. The decision cells distinguish
existing behavior from design choices that follow from the rulings.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-7 | An older external endpoint `acme` omits `mandatory` from its Stage 1 declaration. The operator supplied no override. | (a) Accept the declaration and use `yes`. (b) Require the explicit word from every author and reject this older declaration. | (a) The [boot ruling](../../records/ruling-essential-services-hold-boot.md) supplies the default. Omission preserves existing clients. Child 2 shows `acme yes` as implied. Under child 1, if this non-management endpoint fails startup, Ze keeps only management running while its required plugins are healthy (AC-3 and AC-8). With `plugin { mandatory { acme no; } }` the failed endpoint stays down and the other independent services start. |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the bound of declared text moved from the plugin server into `pkg/plugin/rpc` (the server's validators and `PluginShapesFromDecls` calling it there); the two types with their text encoding, and the two keys on the Stage 1 declaration, reachable through `ze show plugin conformance run`; every quote of a refusal of the decoder through the bound; the reader comments that said "a key ze does not know".
   - Tests: the `pkg/plugin/rpc` tests of the Unit Tests table, the four reader tests (`server`, `plugin`, `conformance`), `mandatory-declaration-conformance`; the existing tests of the server's help, shape and field-name validators and of `PluginShapesFromDecls` stay green unchanged
   - Verify: AC-21, the wire half of AC-22; A-3, A-4, A-6 and A-7 settled. Pages: `docs/plugin-development/protocol.md`; the server answer-shape and new RPC anchors of `process-protocol.md`, "Filter Insertion"; the rule point of `ai/rules/plugins.md` and the regenerated rule files.
2. **Phase: SDK, registry and the carried plugin's query answer** -- the SDK's names; the embedded value in the registration, the refusal of a malformed word and the two accessors; `answerQuery` copying the value.
   - Tests: `TestSDKDeclarationWritesMandatoryAndEssentialService`, the `registry` tests, `TestQueryModeDeclaresTheRegistrationsMandatoryDeclaration`
   - Verify: AC-20, AC-22, AC-32. Pages: `docs/architecture/plugin/plugin-system.md`; `docs/architecture/api/process-protocol.md`, "Query Mode: Stage 1 and No Stage 2".
3. **Phase: The gate** -- the comparison of the two facts and the reading of every literal's default.
   - Tests: the `internal/le/plugin/declarations` tests, `TestEveryRegistrationDefaultsToMandatory` over the tree
   - Verify: AC-15, AC-23, AC-24. Pages: `docs/architecture/api/commands.md`, `docs/architecture/plugin/plugin-system.md`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| One vocabulary | The words `yes` and `no` are spelled once, in `pkg/plugin/rpc`, and the registry and the SDK name that definition |
| One turn from nothing to `yes` | A single function answers the default of a declaration that states none, and no caller compares against the zero value itself |
| Refuse by default | An unknown word, a malformed word and an unreadable literal are each refused or reported, never read as `yes`, `no` or "none" |
| No central list | No file names a plugin or a service to give it a declaration |
| Both transports | A fact a compiled-in plugin can state, an external program can state with the same word |
| Not registered is not a value | Both accessors answer "not registered" apart from the default and the service |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| The two keys are documented | `docs/plugin-development/protocol.md` lists `mandatory` and `essential-service` in the Stage 1 table |
| No plugin of the tree states `no` | `TestEveryRegistrationDefaultsToMandatory`, run by the main thread |
| The gate is green on the checkout | `./le plugin declarations check`, run by the main thread |
| The functional test | `./le test functional plugin`, run by the main thread, for `mandatory-declaration-conformance` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-open default | Any path on which a declaration that could not be read yields `no` |
| Untrusted word | The essential-service word of an external program is bounded in form and length before anything prints it |
| Self-scope | A declaration states facts about the plugin that sent it only; no key names another plugin |
| Error text | A refusal quotes the word it refused as data, inside a fixed sentence, and never more than the clamp of declared text lets through: no refusal of the decoder or of `Register` quotes a value the plugin sent past 64 bytes |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| A-4 breaks | `internal/core/ipc/yang` joins Subsystems changed, and `## Design documents` is derived again before the code is written |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The handoff that split this child out placed the refusal of an unknown `mandatory` word in the plugin server's Stage 1 check table. Reading `rpc.FailurePolicy` and `rpc.DecodeDeclaration` moved it to the type: the table is run by two of a declaration's four readers, the decoder by all four.
- The judge's reading of the first design found that "refused at the decoder" was not yet "shown by every reader": a word the type refuses reaches the decoder as a bare JSON error, which two readers mislabel or drop. The decoder is the one place that can name the key and the word, so it answers an operator error, and the readers stay as they are.
- A declaration has a third writer besides the SDK and the plugins' literals: the query answer of a carried plugin, built field by field from the registration. Holding the two facts in one embedded value is what keeps that writer from becoming a second list.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| none | - | - |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The default is a typed enum of `pkg/plugin/rpc` with a zero that means "declared nothing" | A boolean; a plain string | The convention of the package (`FailurePolicy`), one spelling of `yes` and `no`, and a refusal at the one decoder |
| One type serves the registry field and the Stage 1 key | A registry type of its own | The registry already imports `rpc`; two types would be two spellings to keep equal |
| The two facts are one struct type of `rpc`, embedded untagged in `registry.Registration` and in `rpc.DeclareRegistrationInput`, so its keys sit at the top of the declaration (A-7) | Two loose fields on each type, copied one by one into the query answer | `answerQuery` copies one value, so the query answer cannot miss a fact the registration states (AC-32) |
| A refused word is one refusal value of `rpc` that `DecodeDeclaration` turns into an operator error | Each reader writes its own message | One text at four readers; the readers already pass an operator error on (AC-21) |
| The essential service is a free, well-formed word | A boolean; a closed list | The warning names the service; the ruling forbids a central list |
| The bound of declared text moves into `pkg/plugin/rpc`, and every refusal of the decoder quotes through it | A second clamp in `rpc`; quoting the word whole | A plugin's line reaches 16 MiB, and a refusal reaches the operator's log and terminal; one bound, the one `ai/rules/plugins.md` names, serves the server, the decoder and the command package |
| The accessors answer "not registered" apart from the value | Answer `yes` / none for an unknown name, as `ProgramsFIB` answers false | An unknown name read as `yes` is a default nobody declared; child 1 decides what an undeclared plugin gets (its AC-8), and it can only decide if it is told |
| The tree test reads syntax | A test over the linked registry | Every build flavor in one run |

## Known Limitations

- The gate compares the two literals of a package; a plugin whose runner builds its declaration in a way the syntactic reader cannot follow is reported as unreadable and must be written as a literal or a parameterless function.
- A service word is not checked against the services of the ruling: a plugin may declare a service Ze has no name for, and child 3 prints the word as declared.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row

### Goal Gates (MUST pass)
- [ ] Design judged by `ze-design-judge`, then approved by Thomas
- [ ] AC-15 and AC-20 to AC-24 all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./pkg/plugin/rpc/`, `./le test unit pkg path ./pkg/plugin/sdk/`, `./le test unit pkg path ./internal/component/plugin/registry/`, `./le test unit pkg path ./internal/le/plugin/declarations/`, `./le test unit pkg path ./internal/component/plugin/cli/`, `./le test unit pkg path ./internal/component/plugin/server/ run 'UnknownMandatoryWord'`, `./le test unit pkg path ./internal/component/plugin/ run 'UnknownMandatoryWord'`, `./le test unit pkg path ./internal/component/plugin/conformance/ run 'UnknownMandatoryWord'`, then `./le plugin declarations check` and `./le test functional plugin` for `mandatory-declaration-conformance`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove` of this spec's path
