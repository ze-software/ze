# Spec: resolve and origin over rows keyed by identity

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Existing address decoration operators must handle the declared identity-keyed BGP answers. |
| Scope | cli |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**The problem.** Two `show bgp` answers are rows keyed by the peer's IP
address, and neither `| resolve` nor `| origin` can decorate that address. Both
operators act on a FIELD of a row, and here the address is the KEY the row
sits under.

- `show bgp peer | resolve` is accepted and adds no name for any peer: the
  bare rows hold no address field at all.
- `show bgp adj-rib-in | resolve` is refused with "no field of this command's
  answer is declared to hold an IP address", although every row is addressed
  by one.

**The decision.** Thomas decided on 2026-11-24 that the key stays the raw IP
address and the decoration goes inside each row: the 2026-11-24 row of
`docs/architecture/api/commands.md`, "Design decisions", on the decoration
shape over identity-keyed maps (record
`plan/records/ruling-show-bgp-decoration-inside-keyed-rows.md`), cited in
`## Design documents`.

**What the decision leaves open, and how this design settles it.**

- The decoration needs a NAME. A field `address` gains a sibling
  `address-name`. A map key has no field name, and no declaration names what
  the key of a keyed answer holds. This design adds that declaration: a
  command says what its row key is called, once, beside its address fields.
- A row of `show bgp adj-rib-in` is a LIST of route objects, so it has no
  "row object". This design decorates each route object of the list.

**What moved since the skeleton was written.** The skeleton named four
commands. Read at HEAD `df2a90c8d6`:

| Skeleton named | At HEAD | In this spec |
|----------------|---------|--------------|
| `show bgp peer list` | The path is gone (`bb18cacad0`). `show bgp peer` answers the rows, keyed by peer address under `peers` | Yes |
| `show bgp peer detail` | The path is gone. `show bgp peer \| extensive` answers the rows, keyed the same way | Yes |
| `show bgp adj-rib-in` | Rows keyed by peer address under `adj-rib-in`, each row a list of route objects | Yes |
| `show bgp rib status` | Declared one document. `route-counts` inside it is keyed by peer address; `gr-state` is keyed by owner id and holds the address in a field | No: D-1 |

The spec named in the old `Depends` row, `spec-cli-show-bgp-answer-shapes`, is
closed (`d34c07634a`), so this spec depends on nothing.

**The work.** Declare the name of the row key on the two commands, teach the
one walk both operators share to decorate each row from its key under that
name, carry the declaration through the plugin Stage 1 message so
`show bgp adj-rib-in` (served by a plugin process) can state it, and correct
the comments that still describe the retired paths.

**Where this stands against the rulings of 2026-12-07.** Thomas ruled on
2026-12-07 that each operational subject owns one rich data tree, that
`show bgp` absorbs `show bgp peer*`, and that a collection is a list of rows
each carrying its identity as a field, never a map keyed by identity
(`plan/records/ruling-cli-structured-tree-and-pipes.md`;
`docs/architecture/cli/output-and-pipes.md`, "How to structure a command
payload so pipes work"). That restructuring is
`plan/post-release/features/spec-show-bgp-structured-tree.md`, filed
post-release by the commit that recorded the ruling (`dc66a691f1`). Its Task
names this spec as the one that "decorates the shipped keyed maps for the
release and adds the row-key declaration", and says of itself that it
"converts those maps to lists of rows and deletes that declaration", as its
"Keyed answers and the row-key declaration" states. This spec does not
duplicate it and does not pre-empt it:

| Settled | How, and from what |
|---------|--------------------|
| D-0, order of the two specs | This spec fixes the answers as they are shipped; the structured tree replaces them after the release. Its Task, "Keyed answers and the row-key declaration" (amended 2026-12-08), turns `show bgp peer` into the `peers[]` list of `show bgp`, the bare `show bgp adj-rib-in` into a list of route rows holding the peer's IP under `address` in the `show bgp rib` subject, and the members of `show bgp rib status` keyed by identity into lists of rows (its AC-K1 to AC-K3). Release scope (`ai/META-DECISIONS.md`, "Goal and scope") keeps a spec in `plan/release/` when a feature Ze implements does not work as advertised: `show bgp peer \| resolve` is accepted and decorates nothing, and `show bgp adj-rib-in \| resolve` is refused although its rows are addressed. The restructuring is a new shape and is post-release by its own filing |
| D-0b, what this spec leaves for the structured tree | No answer changes shape here: no key is rewritten, no map becomes a list, no command path moves. The row-key declaration and the public `identity-key` member of `pkg/plugin/rpc` that carries it live only as long as a Ze answer is keyed, and the structured tree owns their deletion (its "Keyed answers and the row-key declaration", AC-K4 and AC-K5): converting a command's answer deletes that command's declaration in the same work (`ai/rules/no-layering.md`), and the work that converts Ze's last keyed answer deletes the member, its leaf in the engine YANG module, its Stage 1 check, the per-command registry and the key arm of the walk. No third-party keyed answer keeps the member alive: the payload rule makes every answer a list of rows, and before the first release the plugin protocol and SDK owe no backward compatibility (`ai/META-DECISIONS.md`, "Ze is pre-release"). That rule frees the deletion only before the release, and the structured tree is filed post-release and may run after it: its R-K1 records that case, keeps the deletion its own, and has its design phase read the compatibility rule in force when it runs. Decided by the main session on 2026-12-08. The pages this spec writes for the member say so: it names the key of a keyed answer Ze ships today, it goes away with the last of them, and a new command answers a list of rows. R-7 holds this |
| D-1, `show bgp rib status` (was C-1) | Left as it is: one document, the address operators refused by name. Release scope answers it: the refusal is the advertised behaviour, and decorating a one-document answer is a new capability for every one-document command. The structured tree moves that answer under `show bgp rib \| status`, where `route-counts`, `route-counts-by-owner` and `gr-state` become lists of rows holding their identity as a field, and the answer declares `address` as an address field, so the field walk reaches `route-counts` (its "Keyed answers and the row-key declaration" table and AC-K3) |
| D-2, the key name of `show bgp adj-rib-in` (was C-2) | `address`. The key of these rows is the peer's IP address, and the 2026-11-24 row of `docs/architecture/api/commands.md` on `peer` and `address` gives that fact the name `address` and gives `peer` the configured name; the payload rule "One vocabulary per subject" (`output-and-pipes.md`) forbids naming the peer's IP `peer` in one view and `address` in another. `spec-show-bgp-one-name-for-the-peer-address` applies the row to the peer rows, and `spec-show-bgp-rib-best-row-top-level-fields` (its D-5, 2026-12-08) gives the route rows of `show bgp rib` the same two keys, so `\| resolve` names the decoration of a peer's IP `address-name` on every view. One view of the subject names the IP otherwise today, and it is the outlier: the rows of `show bgp adj-rib-in pre-policy` hold the IP under `peer` and the configured name under `peer-name` (`prePolicyViewPath.row` in `adj_rib_in/pre_policy_view.go`, through the constants `routeKeyPeer` and `routeKeyPeerName` of `adj_rib_in/rib_commands.go`). Those rows are a list, not a keyed map, so this spec leaves them as they are; `spec-show-bgp-structured-tree` aligns them to `address` and `peer` when it folds the view into `show bgp rib \| pre-policy` (its "Keyed answers and the row-key declaration") |
| D-3, the origin keys (was C-3) | The three siblings `<name>-asn`, `<name>-as-name` and `<name>-prefix`. The decision of 2026-11-24 writes `<key>-origin` as the shorthand of "the origin decoration under the key's name"; read for its intent, it puts the decoration inside the row under a name derived from the key. The decision of 2026-11-30 on `commands.md` makes each pipe operation one generic implementation with one data format, so `\| origin` writes the same three keys beside a row key as beside a field |
| D-4, recording the decision of 2026-11-24 (was C-4) | Recorded: commit `9dd069326e` wrote it as a 2026-11-24 row of `docs/architecture/api/commands.md`, "Design decisions". This spec keeps no copy of it and cites the row in `## Design documents`, with an `agrees` verdict |

## Required Reading

- [ ] `ai/doors/system.md` - who outside the repository reads a declaration and an answer
  → Constraint: a member of `pkg/plugin/rpc` is wire for a plugin in any language; the new member is optional, lowercase kebab-case, and absent means "declares none"
  → Constraint: a declaration is a pure value; the new member is a string and starts nothing
- [ ] `ai/doors/core.md` and `ai/doors/plugin-infra.md` ("Who depends on it from outside") - the engine YANG module is the method contract of a plugin in any language
  → Constraint: `internal/core/ipc/yang` is core and imports no component, so a schema test there compares the module with `pkg/plugin/rpc` only; the Stage 1 bounds it checks against become exported `rpc` constants, as `CommandTimeoutCeilingSeconds` already is
  → Constraint: the module is compiled into a generated Go file; the module edit owes its regeneration
- [ ] `ai/doors/commands-cli.md` - the command model holds no owner's knowledge
  → Constraint: the pipe layer names no BGP word; the name `address` is declared by the command's owner and read by the operator as data
  → Constraint: a string a plugin declares at Stage 1 is bounded and free of control characters
- [ ] `ai/doors/plugin-infra.md` - Stage 1 and the two transports
  → Constraint: the declaration reaches the engine the same way over DirectBridge and over RPC, because it rides in the Stage 1 registration both use
- [ ] `ai/doors/bgp-plugins.md` - a plugin declares its commands twice
  → Constraint: `adj_rib_in` builds both declarations from one `commandDecls` function, so the new member appears in both and `./le plugin declarations check` stays green
- [ ] `docs/architecture/api/commands.md` - "Per-command declarations: what a command says about itself"
  → Decision: an address-field list is an admission gate and a selector; the row key is decorated only when its declared name is in that list
  → Constraint: a row operator keeps the spelling of the answer, so the keyed map stays a keyed map with the same keys
- [ ] `ai/rules/cli.md` - payloads are structured data and every operator is answered or refused by name
  → Constraint: JSON keys are lowercase kebab-case; the derived keys are the name plus the suffix the operator already writes
- [ ] `docs/architecture/cli/output-and-pipes.md` - the payload rules, the pipe table, screen-width fitting
  → Constraint: "Never use a map keyed by identity" is the target shape; this spec adds no keyed map and changes no answer's shape, and the structured-tree spec converts the existing ones (D-0, D-0b)
  → Constraint: "Declare metadata once": the key name is declared in the same declaration as `answer-shape`, `column-orders` and `address-fields`, never inferred
  → Constraint: `| resolve` and `| origin` are the shipped "IP enrichment" operators; no operator is added, renamed or retired, and `| display` stays the projection operator until `spec-cli-pipe-column-modifiers` renames it `| select`
  → Constraint: the human renderers may transpose or stack a table that overflows; an AC on `| table` names the field, never its orientation
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` and `plan/post-release/features/spec-show-bgp-structured-tree.md` - the 2026-12-07 rulings and the spec that applies them to `show bgp*`
  → Decision: this spec is the release fix of the shipped shapes; the restructuring stays in the post-release spec, which already cites this one (D-0)
- [ ] `pkg/plugin/rpc/declaration.go` - `DecodeDeclaration`
  → Constraint: the Stage 1 decoder refuses a member it does not know (`DisallowUnknownFields`), so `identity-key` exists in `rpc.CommandDecl` before any plugin sends it; in-tree plugins and the engine are built together, and pre-release no older plugin is owed compatibility

**Key insights:** (minimal context to resume after compaction)
- One helper finds keyed rows today (`rowsInKeyed`), and both operators parse the whole answer before they walk it, so the key arm is added once and serves both.
- Nothing names the key. The new declaration is the only new concept; everything else is an existing mechanism read once more.
- `show bgp peer` already declares `address` as an address field, so only the key name is new there. `show bgp adj-rib-in` declares neither today.
- The derived keys of `| origin` are the three it writes beside a field (`-asn`, `-as-name`, `-prefix`); there is no single `-origin` key anywhere in the tree.

## Current Behavior

**Source files read:**
- [ ] `internal/component/command/pipe_resolve.go` - `resolveJSON` walks the decoded answer with a stack. In each object it reads every value: a string value that is selected by `addressFieldSelected`, is not `*` and parses as an address gains a sibling `<field>-name` holding `ReverseLookup`, unless that sibling exists. A map KEY is never examined. `applyResolve` runs the walk over the whole answer through `applyJSONTransform`
- [ ] `internal/component/command/pipe_origin.go` - `originJSON` is the same walk; it writes `<field>-asn`, `<field>-as-name` and `<field>-prefix`, each only when the lookup has a value for it and the sibling is absent
- [ ] `internal/component/command/answer_shape.go` - `RegisterAddressFields` and `AddressFieldsForCommand` hold the per-command list; `PluginShape`, `PluginShapesFromDecls`, `RegisterPluginShapes` and `UnregisterPluginShapes` carry a plugin's shape, columns and address fields in and out together; `rowSet` reads a map whose values are all objects, or all lists, as rows keyed by identity, and `rowsInKeyed` answers the rows, their keys and the envelope key. The comments of `rowSet` and `rowsInKeyed` still name `show bgp peer list`
- [ ] `internal/component/command/pipe.go` - `pipeOp` carries `addressFields` and `allAddressFields`; `bindAddressFields` copies the declared list onto each address operator when the chain is parsed; `validateDeclaredShape` refuses an address operator when the command declares no shape or an empty address-field list, with `addressOperatorRefusal`; the `pipeResolve` and `pipeOrigin` arms call `applyResolve` and `applyOrigin`. The comment of `rowHoldsText` names `show bgp peer list`
- [ ] `internal/component/command/pipe_catalog.go` - `resolve` and `origin` apply to row shapes only (`shapes: rowShapes`) and set `NeedsAddressField`
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `handleBgpPeerList` and `buildPeerDetailResponse` answer rows keyed by `p.Address.String()` under `peers`; the bare row holds no address field. The bare row holds `uptime`, the state keys `addPeerStateFields` writes (`state`, `peer-state`, `state-reason`), `remote-as`, and the configured peer name under `name` (`fieldName` in `fields.go`) when the peer has one; it holds no `peer` key. `registerShapes` declares `show bgp peer` as `tab` with the address fields `local-ip`, `peer` and `address`
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - `commandDecls` declares `show bgp adj-rib-in` with shape `map`, no columns and no address fields; its comment names `show bgp peer list`
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` - `(*AdjRIBInManager).show` answers a map from peer address to a list of route objects; no route object holds the peer address
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `(*RIBManager).status` writes `route-counts` (keyed by peer address, through `encodeRIBStatusCounts`), `route-counts-by-owner` (keyed by owner id) and `gr-state` (keyed by owner id, each object holding `peer-address`); `bestPathStatus` writes three scalars
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `registerRibAnswerShapes` declares `show bgp rib status` and `show bgp rib best status` as `doc` with an empty address-field list; its comment says both hold peer addresses as map keys, which is true of neither `gr-state` nor the best status
- [ ] `pkg/plugin/rpc/types.go` - `CommandDecl` carries `shape`, `columns` and `address-fields`, all optional
- [ ] `internal/component/plugin/server/startup.go` - `validateShapeDecls` bounds and checks the three members at Stage 1; `registerPluginShapes` converts and registers them
- [ ] `internal/test/fixture/ui_fixture_show_bgp_plugin_shapes.go` - asserts that `show bgp adj-rib-in | resolve` is refused for want of an address field
- [ ] `internal/component/plugin/server/stage1_checks.go` - the `answer-shapes` row of the Stage 1 check table calls `validateShapeDecls`. The same table judges the daemon's Stage 1, the query-mode reading of `show plugin declarations` (its `judgement.Refusal`), `ze show plugin conformance run`, and `request plugin conformance` (`internal/component/plugin/yang/ze-plugin-show-cmd.yang`: it "judges its output with the daemon's Stage 1 check table"), so a refusal added to `validateShapeDecls` appears on all four under `answer-shapes`
- [ ] `internal/component/plugin/declarations.go` - `declarationRow.Commands` is `[]rpc.CommandDecl` with no projection: `inTreeDeclarationRow` copies `registration.Commands` and `queriedDeclarationRow` copies the decoded query-mode line, so `show plugin declarations` answers every member of every command entry a plugin declares
- [ ] `pkg/plugin/rpc/declaration.go` - `DecodeDeclaration` reads a Stage 1 line strictly: a member the Go type does not carry is refused
- [ ] `test/plugin/plugin-conformance-declare.ci` - a shell program written by `printf` declares a command with `"shape":"no-such-shape"` (the `answer-shape.sh` case) and the scenario expects the `answer-shapes` row to fail
- [ ] `internal/plugins/help/help_command.go` and `internal/component/plugin/server/system.go` - the help record of a command publishes its declared `address-fields` (`commandEntry.AddressFields`; the `address-fields` member `BuildCommandHelp` writes from `AddressFieldsForCommand`)
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang` - the `list command` of `declare-registration` models `name`, `description`, `args`, `completable`, `failures` and `timeout`, and none of `shape`, `columns` or `address-fields`, although its description says the answer shape is validated. It models none of `short-help`, `hidden` or `deprecated-names` either; the retired `help` key is refused at Stage 1 (`validateHelpDecls`) and is not a member to model. The module is compiled into the generated `compiled.go` of the same package (`./le yang glue update`)
- [ ] `internal/core/ipc/yang/command_timeout_schema_test.go` - `TestDeclareRegistrationCommandModelsTimeout` parses the module, walks to `declare-registration` `input` `list command`, and checks the `timeout` leaf's type and range against `rpc.CommandTimeoutCeilingSeconds`; `TestDeclareRegistrationCommandModelsFailuresList` does the same for `failures`. No test compares the members of `rpc.CommandDecl` with the leaves of `list command`, which is how the gap stayed open
- [ ] `internal/component/plugin/server/startup.go` `validateShapeDecls` - the bounds are three constants local to the function: 64 columns, 16 address fields, 64 bytes per name

**Behavior to preserve:**
- A field that holds an address keeps its sibling decoration, on every command and on standalone stdin.
- A keyed answer stays keyed: the same keys, the same rows, the same order.
- A command that declares no address field keeps the refusal text of `addressOperatorRefusal`.
- `show bgp rib status` and `show bgp rib best status` stay one document, and the address operators stay refused there by name (D-1).
- The list views of `show bgp peer` (`| capabilities`, `| statistics`, `| session-facts`) keep field decoration only.
- A plugin that declares no key name behaves as today.

**Behavior to change:**
- `show bgp peer | resolve` and `| origin` decorate each row from the address it is keyed by.
- `show bgp adj-rib-in` accepts both operators and decorates each route object of each row from the row's key.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Address-field declaration | `internal/component/command/answer_shape.go` `RegisterAddressFields`; `pkg/plugin/rpc/types.go` `CommandDecl.AddressFields` | Admits `\| resolve` and `\| origin` on a command and names the keys they may decorate | extends: it stays the one statement that a name holds an address. The row key is decorated only when its declared name is in this list, so admission and selection keep one source |
| The plugin answer-shape declaration | `answer_shape.go` `PluginShape`, `PluginShapesFromDecls`, `RegisterPluginShapes`, `UnregisterPluginShapes` | Carries shape, columns and address fields of a plugin's command in and out together | extends: the key name is a fourth member that travels with the three and is withdrawn with them |
| The keyed-row finder | `answer_shape.go` `rowsInKeyed`, `rowSet` | Finds the one row set of an answer and answers its keys when it is a map keyed by identity | extends by use: the address operators call it to find the keys. It is not changed |
| The shared address walk | `pipe_resolve.go` `resolveJSON`; `pipe_origin.go` `originJSON` | Decorates declared address fields with siblings, never overwriting one | extends: a key arm runs after the walk and writes the same siblings under the declared key name, with the same never-overwrite rule, so a row's own field of that name keeps its decoration |
| Binding at parse time | `pipe.go` `bindAddressFields`, `applyBoundAddressFields`, `pipeOp` | Copies the declared address fields onto each address operator so a registry withdrawal cannot change a chain in flight | extends: the key name is copied in the same step |
| Stage 1 shape validation | `internal/component/plugin/server/startup.go` `validateShapeDecls`, `registerPluginShapes` | Bounds and checks what a plugin declares about an answer, then registers it | extends: the key name is bounded and checked by the rule a field name is |
| The Stage 1 check table | `internal/component/plugin/server/stage1_checks.go`, the `answer-shapes` row | One check of a declaration, run by the daemon at Stage 1, by `show plugin declarations`, by `ze show plugin conformance run` and by `request plugin conformance` | extends by use: the key-name check lives in `validateShapeDecls`, so all four readers refuse the same declaration with the same text, and no new row is added |
| The engine module's schema tests | `internal/core/ipc/yang` `TestDeclareRegistrationCommandModelsTimeout`, `TestDeclareRegistrationCommandModelsFailuresList` | Parse `ze-plugin-engine.yang` and check one member of `list command` against the `rpc` contract, its bound read from an exported `rpc` constant | extends: the same walk checks every member of `rpc.CommandDecl` by its JSON name, and the answer-shape leaves against their bounds, which move to exported `rpc` constants beside `CommandTimeoutCeilingSeconds` (AC-17) |
| The declaration listing | `internal/component/plugin/declarations.go` `declarationRow`, `inTreeDeclarationRow`, `queriedDeclarationRow` | Answers each plugin's command entries whole under `show plugin declarations` | extends by use: the new member appears in the entry of a command that declares it, and is omitted (`omitempty`) for every other entry, so the listing needs no code change (AC-16) |
| Record and positional transforms | `pipe_records.go` `recordsTransformed`, `positionalAddressFields` | Decorate one record of a row generator | does not apply: a record is an item of an array, and an answer keyed by identity is a built document that reaches the operator whole (A-1) |
| Standalone stdin | `pipe.go` `ProcessStandalonePipesChecked`, `allAddressFields` | Decorates every field whose value parses as an address | does not apply: stdin has no command and so no declared key name; its keys stay as they are |
| The address written into the row by the producer | `cmd/peer/session_facts.go`, the `address` key of a `\| session-facts` row | A list row carries its own address as a field | does not apply: the owner decision keeps the address as the key and puts the decoration, not the address, in the row |

## Design documents

The change adds one declaration and one arm to two pipe operators. Most
decision rows below govern config, the bus, forwarding, listeners or the
installer, which this spec does not touch; each still carries its verdict.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The command registry and its declared answer shapes, the YANG schema, the JSON format" | agrees | The answer gains keys only under an operator the caller typed; the keyed map and its keys are unchanged, and the pages that state the answers and the declaration change in the same work |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "A declaration is a pure value." | agrees | The key name is one string in the Stage 1 declaration; it reaches the engine the same way from a goroutine and from a forked process |
| `ai/doors/commands-cli.md` | Where it sits | the door covering `internal/component/command` | "it must hold no knowledge of any one owner" | agrees | The pipe layer reads a declared name and never spells `address`, `peer` or any BGP word; each owner declares its own |
| `ai/doors/commands-cli.md` | Who depends on it from outside | the door covering `internal/component/command` | "bounded and control-character free" | agrees | The declared key name is 1 to 64 bytes and refused with a control character, by the check a declared field name already passes |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | the door covering `pkg/plugin` | "renaming a JSON tag breaks" | agrees | No member is renamed. One optional member is added, and a plugin that does not send it declares no key name |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | the door covering `pkg/plugin` | "the method names in `internal/core/ipc/yang/ze-plugin-engine.yang`" | agrees | The module a plugin in another language reads gains the new member and the six members of a command entry it omits today, and a test compares its `list command` with `rpc.CommandDecl` member by member, so the module and the Go type cannot part again unseen (AC-17) |
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "It changes on purpose, with its page, never as a side effect." | agrees | The member is added with its pages, its YANG leaf and its Stage 1 check in one phase, and its removal is planned, not left to drift: `spec-show-bgp-structured-tree` deletes it with Ze's last keyed answer, its pages and leaf included (its AC-K5; D-0b) |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins` | "A plugin declares its commands twice, and both must agree." | agrees | `adj_rib_in` builds both declarations from `commandDecls`, so the new member is in both |
| `docs/architecture/api/commands.md` | Per-command declarations: what a command says about itself | a section the design relies on | "A MAP whose values share one shape is rows keyed by" | agrees | The key arm acts on exactly the rows this paragraph defines, found by the same helper |
| `docs/architecture/api/commands.md` | Per-command declarations: what a command says about itself | a section the design relies on | "A declared address-field list is an ADMISSION gate AND a selector." | agrees | The key is decorated only when its declared name is in the list, so the list still decides both |
| `docs/architecture/api/commands.md` | Facts | a fact the design rests on | "`show bgp rib status` is declared one document: its `route-counts` member is keyed by peer address, and its `route-counts-by-owner` and `gr-state` members are keyed by owner id, each `gr-state` object holding the address in `peer-address`. `show bgp rib best status` holds no peer address." | agrees | The design leaves both status answers as they are, because neither is rows keyed by identity; D-1 settles why the address operators stay refused there |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path, selector or operator name changes. A refusal of `show bgp adj-rib-in \| resolve` is removed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | The key arm is part of the generic `resolve` and `origin`; it reads a declaration and names no command. It extends the answer and changes nothing the command does |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Restart, reboot and restore are not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | No layout rule changes. The derived key is one more key of a row, and the structured formats keep the keyed map |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "never subcommands under `show bgp peer`" | agrees | No subcommand is added; the list views keep their field decoration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command is touched, on the shell or in the CLI; the change is confined to two BGP show answers and the Stage 1 command declaration |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | No subcommand, view or sub-table is added, and no subject is split: the two commands exist today and keep their paths. The bare answers are unchanged, since a decoration appears only under an operator the caller typed. Under `show bgp adj-rib-in \| resolve` the decoration is one lookup per peer, never a collection the operator did not ask for. Moving `show bgp peer` into `show bgp` is the post-release `spec-show-bgp-structured-tree` (D-0, D-0b) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Generic row filtering and shaping follow a simpler Nushell-inspired set" | agrees | No pipe is added, renamed or path-baked, and no single-key pipe name is created. `\| resolve` and `\| origin` keep their names and act through their generic walk; the new declaration only lets that walk name a row key. AC-12 uses `\| display`, the projection operator shipped today, which `spec-cli-pipe-column-modifiers` renames `\| select` |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | No renderer changes. The derived key is one more field of a row: a human table shows it as a column, or as a row of a transposed or stacked layout when the table overflows, and AC-12 names the field, not the orientation. The JSON answer holds the same keyed map with the added key at every width |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Keep the raw IP address as the map key" | agrees | This is the decision the design builds (D-4). No key of `show bgp peer` or `show bgp adj-rib-in` is rewritten or replaced (AC-6), and the decoration is written inside the row the key names: into the row object, or into each route object of a row that is a list. `<key>-origin` is read as the origin decoration under the key's name, the three keys `\| origin` writes beside a field (D-3) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "holds the configured peer name" | agrees | The declared key name is `address`, the name the row gives the peer's IP address, and the key of both answers is that IP, so `address-name` decorates the fact the row calls `address` (D-2). No peer row gains or loses a field here: the bare `show bgp peer` row keeps its configured name under `name`, and moving it to `peer` is `spec-show-bgp-one-name-for-the-peer-address`'s work (R-4) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Uniform route payload shape and pipe lookup" | agrees | No route row of `show bgp rib` or `show bgp rib best` changes here; that nesting is `spec-show-bgp-rib-best-row-top-level-fields`'s work. The key arm writes the decoration at the top of each Adj-RIB-In route object, beside the route's own facts, and the field walk keeps reaching an address field at any depth, so a field inside `attributes` stays reachable |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No egress path and no route attribute is touched; the page is reached only through the plugin server's delivery graph, which this change does not edit |
| `docs/architecture/cli/output-and-pipes.md` | How to structure a command payload so pipes work | a section the design relies on | "Never use a map keyed by identity." | agrees | The design adds no keyed map and keeps the shape of every answer. It decorates the keyed maps two shipped commands already write, so that the advertised operators work on them until `spec-show-bgp-structured-tree` removes them: its Task, "Keyed answers and the row-key declaration", turns `show bgp peer` into `peers[]` of `show bgp` and the bare `show bgp adj-rib-in` into a list of route rows holding `address` (its AC-K1, AC-K2). The `identity-key` member is no standing invitation to the shape the rule forbids: that spec deletes each command's declaration with its keyed map (AC-K4) and the member itself with Ze's last keyed answer (AC-K5), no third-party keyed answer keeps it (D-0b), and the pages this spec writes tell a plugin author that a new command answers a list of rows (R-7) |
| `docs/architecture/cli/output-and-pipes.md` | How to structure a command payload so pipes work | a section the design relies on | "Register `answer-shape` (`tab`, `map`, `doc`, `blob`), human-first `column-orders`, and `address-fields` alongside the command." | agrees | The key name is declared once, in the same per-command declaration and the same Stage 1 command entry as these three, and the operator reads it as data. The one-vocabulary rule of the same table decides the name `address` (D-2) |
| `docs/architecture/cli/output-and-pipes.md` | The pipe language: Nushell, but simpler | a section the design relies on | "Adds reverse DNS or ASN/network fields on declared `address-fields`" | agrees | The operators still act only on what the address-field list selects: a row key is decorated only when its declared name is in that list. The row of the table gains "or a declared row key" in the phase that changes the operators |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added; the Stage 1 command declaration gains one optional member |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | Event delivery is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "is dropped when it fails, and ze starts without it" | agrees | Plugin start is not touched; a refused declaration fails Stage 1 as a refused shape does today |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant is touched and none reaches the wire |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | The declaration stays a pure value, so a program asked in query mode states its key name with the rest |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | The implied display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | No bus registration changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No send list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No receive list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | That display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "is controlled on the bus only, never on a BGP peer" | agrees | Route distribution is not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values" | agrees | No token is added before the pipe on any command |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No configuration path is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "lives under /usr/local, as the Filesystem Hierarchy Standard says" | agrees | The install layout is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | The launcher is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | The unit is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Installed versions are not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No version command is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The Linux tarball holds its files under the paths where they are installed" | agrees | No release artifact is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | No privilege is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | The version directory is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "emits the root-privileged kernel-module loading pre-step" | agrees | The service unit is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | The Declaration phase edits `ze-plugin-engine.yang` (AC-17) and regenerates the compiled module built from it, `compiled.go` of `internal/core/ipc/yang`, in the same phase (R-9), so no build runs on a precompiled schema older than the module; the generated-file check names a stale one |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | The design commits the module edit and no generated file: `compiled.go` of `internal/core/ipc/yang` is untracked (`.gitignore`, `/internal/**/yang/compiled.go`; `git ls-files internal/core/ipc/yang/` lists the module and no `compiled.go`), so the regeneration R-9 owes is a local build step, and a fresh download builds the file from the edited module on its first build |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "Ctrl+C cancels active overlays or confirmation prompts" | agrees | Key handling is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "are X's configuration" | agrees | The seven leaves AC-17 adds to `ze-plugin-engine.yang` `declare-registration` `list command` are RPC input of the engine's own Stage 1 registration, modeling members of `rpc.CommandDecl`; none is a setting a client gives another feature, and no config module gains, moves or augments a node |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BGP's BFD leaves are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client grammar is touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The config printer is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | The config printer is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | The editor view is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | No start, commit, reload or validate verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | The firewall is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No backend selector is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No export chain is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "exposed in two authoring forms" | agrees | No policy syntax is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop set is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No forwarding behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | The implied display is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | No start path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | No boot ordering is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No boot failure handling is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list" | agrees | The handlers read peers as they do today; the subscriber path is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "is reported for the affected peers" | agrees | Peer failure reporting is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No commit or session behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall schema is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS is not touched |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The RIB and its output order are not touched; the Adj-RIB-In answer keeps the routes it holds in the order it writes them |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks without the operator writing a" | agrees | Next-hop resolution is not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Refusal accounting is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | The bridge builds its own neighbor answer and sends no address operator |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Migration is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "over pooled `WriteBatchFrame` `MuxConn` batching" | agrees | Event transport is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched; the change is not wire-visible to a peer |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No interop fixture is touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | No interop helper is touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | Listeners are not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "can commit the first or a later version of a declared device" | agrees | Fleet editing is not touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "claims every discovered device by default" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "takes only an explicit answer" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "`MigrateInterface` RPC exists" | agrees | No interface command or RPC is added |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Login is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | The API gate is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "against the underlying show commands Looking Glass dispatches" | agrees | The looking glass sends no address operator, so the answers it reads are unchanged |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Login redirects are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | No auth leaf is touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Transport is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Transport is not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | Listeners are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "Serving the API, in `secret` or `user` mode, on a non-loopback listener without TLS" | agrees | Transport is not touched |

## Data Flow

### Entry Point
- An operator, a script or an API client runs `show bgp peer` or `show bgp adj-rib-in` with `| resolve` or `| origin` in the chain, on any surface.
- At start, a plugin sends its Stage 1 registration, which may name the row key of a command.

### Transformation Path
1. Declaration: an in-tree package declares the key name of its command from `init()`, beside its address fields. A plugin states it in the Stage 1 command declaration; the plugin server checks it and registers it under the plugin's name, and withdraws it when the plugin leaves.
2. Parse: the chain parser binds the command's address fields, and now its key name, onto each address operator.
3. Admission: `validateDeclaredShape` admits the operator when the command declares a shape and a non-empty address-field list, as today.
4. Apply: the operator decodes the answer and walks its fields as today.
5. Key arm: when the bound key name is selected by the address-field list, the operator asks `rowsInKeyed` for the rows and their keys. For each key that parses as an address it looks the address up once and writes the siblings into the row, where they are absent: into the row object, or into each object of a row that is a list. The format operator then renders the result.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin to engine | the Stage 1 command declaration, one optional string member | No |
| Command owner to pipe layer | the per-command declaration registries | No |
| Handler to pipe layer | the decoded answer, rows keyed by identity under one envelope key | No |
| Daemon to REST, gRPC, MCP, SSH, web and CLI clients | the JSON answer with the added row keys | No |

### Changed-Wire Census

**Search evidence:** redone on 2026-12-08, after the judge found two sites the first search missed: that search looked only for `address-fields` and `AddressFields`, so it could not see a writer that sends another member of a command entry, nor a reader that passes the entry on whole. This one searched the whole command entry, over `internal`, `cmd`, `pkg`, `test`, `examples` and `docs` (there is no `scripts` directory) in Go, Python, shell, `.ci`, YANG, JSON and Markdown, leaving out the copy of the tree under `.claude/worktrees` and `website/`. (1) `declare-registration` in every file that is not Go or Markdown, for a Stage 1 line a script writes: `ze-plugin-engine.yang` and 21 `.ci` files under `test/plugin` (recounted on 2026-12-08 with `grep -rl declare-registration test/`). (2) `"shape"`, `"columns"` and `"address-fields"` in the same files, for a script that writes an answer-shape member: the `answer-shape.sh` program of `test/plugin/plugin-conformance-declare.ci`, the positive control and the site the judge named, beside catalog JSON under `internal/le/site/testdata`. (3) `"commands"` in `.py` files: `examples/plugin/python/ze_plugin.py` `registration()`, which writes `name` and `short-help` only. (4) `CommandDecl` (rpc and sdk) and `Registration.Commands` in Go outside tests: 93 files, the plugins that declare commands and the readers below; positive control `adj_rib_in` `commandDecls`. (5) `AddressFields` in Go outside tests, for every reader of the address-field list `show bgp adj-rib-in` now fills; positive control `pkg/plugin/rpc/types.go` `CommandDecl.AddressFields`. (6) The chains `show bgp peer`, `adj-rib-in` and `rib status` followed by `| resolve` or `| origin`: `ui_fixture_show_bgp_plugin_shapes.go` and `test/ui/show-bgp-plugin-shapes.ci` only; positive control the refusal row. The 21 `.ci` writers send command entries with `name` and help members, one of them also sends `shape`, and none sends `address-fields`, `columns` or a key name.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|---------------------------------------|
| Stage 1 command declaration, member `identity-key` | writer | `pkg/plugin/rpc/types.go` `CommandDecl`, encoded by the SDK registration | carries `shape`, `columns`, `address-fields` today | new optional member, `omitempty`; absent means none |
| Stage 1 command declaration, member `identity-key` | writer | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` | declares shape `map` alone for `show bgp adj-rib-in` | migrates: declares the key name `address` and the address field `address` |
| Stage 1 command declaration, member `identity-key` | writer | every other in-tree and test plugin that builds a `CommandDecl` (search 4) | none sets a key name | preserved: they declare none, and the encoded line is unchanged because the member is omitted when empty |
| Stage 1 command declaration, member `identity-key` | writer | the `.ci` shell programs under `test/plugin`, among them the `answer-shape.sh` program of `plugin-conformance-declare.ci` (`printf` of a `declare-registration` line carrying `shape`) | none writes a key name | preserved: each line still decodes and is judged as today. `plugin-conformance-declare.ci` gains one program that declares a key name on a `doc` shape (AC-11) |
| Stage 1 command declaration, member `identity-key` | writer | `examples/plugin/python/ze_plugin.py` `registration()` | writes `name` and `short-help` only | preserved: the example declares no answer shape |
| Stage 1 command declaration, member `identity-key` | reader | `pkg/plugin/rpc/declaration.go` `DecodeDeclaration` | strict decoder, refuses an unknown member | migrates by the type: once `CommandDecl` carries the member, the strict read accepts it; before that, a plugin sending it is refused (A-3) |
| Stage 1 command declaration, member `identity-key` | reader | `internal/component/plugin/server/startup.go` `validateShapeDecls`, `registerPluginShapes`, through the `answer-shapes` row of `stage1_checks.go` | check and register the three members | migrates: checks and registers the fourth. The same row judges `show plugin declarations`, `ze show plugin conformance run` and `request plugin conformance`, which refuse a bad key name with the same text (AC-11) |
| Stage 1 command declaration, member `identity-key` | reader | `internal/component/plugin/declarations.go` `declarationRow` (`inTreeDeclarationRow` from `registration.Commands`, `queriedDeclarationRow` from the query-mode line) | answers each `[]rpc.CommandDecl` whole under `show plugin declarations` | migrates with no code change: the member appears in the Adj-RIB-In plugin's `show bgp adj-rib-in` entry and in a queried external plugin's entry that declares it, and is absent from every other entry (AC-16). The pages that describe that answer follow |
| Stage 1 command declaration, member `identity-key` | reader | `internal/component/command/answer_shape.go` `PluginShapesFromDecls`, `RegisterPluginShapes`, `UnregisterPluginShapes` | convert, write and withdraw the three members | migrates with them |
| Stage 1 command declaration, member `identity-key` | reader | `internal/component/plugin/registry/registration_clone.go` | copies a `CommandDecl`'s nested slices | preserved: the member is a string, copied by value |
| Stage 1 command declaration, member `identity-key` | reader | `internal/component/command/declared.go`, the join the catalog generators read | reads shape, columns and address fields | preserved: the published operator list and address-field list do not depend on the key name, and `address` is published as an address field |
| Stage 1 command declaration, member `identity-key` | reader | `./le plugin declarations check` (`internal/le/plugin/declarations/plugindeclarations.go` `commandIdentity`) | compares the two `Commands` lists by command name | preserved: both lists come from one function |
| Stage 1 command declaration, member `identity-key` | reader | `internal/core/ipc/yang/ze-plugin-engine.yang`, `declare-registration` `list command` | models none of `shape`, `columns`, `address-fields`, `short-help`, `hidden` or `deprecated-names` | migrates: the module models every member of `rpc.CommandDecl` the engine accepts, the new `identity-key` and the six it omits today, each answer-shape leaf with the bound Stage 1 enforces, and the generated `compiled.go` is regenerated (AC-17, R-9). The strict decoder still reads the line; the module is the contract a plugin in another language reads (`ai/doors/plugin-infra.md`, "Who depends on it from outside"), and a test now compares it with the Go type |
| Stage 1 command declaration, member `identity-key` | reader | a plugin outside the repository, in any language | none in the tree | no migration: the member is optional |
| address-field list of `show bgp adj-rib-in` | writer | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls`, the `AddressFields` member | declares none today | migrates: declares `address` |
| address-field list of `show bgp adj-rib-in` | reader | `internal/plugins/help/help_command.go` `commandEntry.AddressFields`; `internal/component/plugin/server/system.go` `BuildCommandHelp` (`address-fields`); `internal/le/cli/catalog` and `internal/le/site` (the published command catalog) | publish a command's declared address fields | migrates: the help record and the catalog list `address` for that command, and `resolve` and `origin` among its operators; the generated catalog is regenerated (R-5) |
| row keys `<name>-name`, `<name>-asn`, `<name>-as-name`, `<name>-prefix` of a keyed answer | writer | `pipe_resolve.go` `resolveJSON`; `pipe_origin.go` `originJSON` | write the same siblings beside a field | new for a row key |
| row keys `<name>-name`, `<name>-asn`, `<name>-as-name`, `<name>-prefix` of a keyed answer | reader | `pipe_table.go` `renderMapOfMaps`, and `\| display` | render and select the keys a row holds | preserved: the new key is a column like any other |
| row keys `<name>-name`, `<name>-asn`, `<name>-as-name`, `<name>-prefix` of a keyed answer | reader | `internal/test/fixture/ui_fixture_show_bgp_plugin_shapes.go` and `test/ui/show-bgp-plugin-shapes.ci` | assert `show bgp adj-rib-in \| resolve` is refused | migrates: the row asserts acceptance and the decoration; the change goes to `ze-test-judge` |
| row keys `<name>-name`, `<name>-asn`, `<name>-as-name`, `<name>-prefix` of a keyed answer | reader | a script or API client outside the repository | none in the tree | no migration: keys are added under an operator the caller typed, none is renamed |

### Integration Points
- `RegisterAddressFields` and `CommandDecl.AddressFields` - the list the key name must be in.
- `rowsInKeyed` - the one finder of keyed rows.
- `bindAddressFields` - where the key name is bound to the operator.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | An answer keyed by identity always reaches the address operator as one decoded document, never as a stream of records | `handleBgpPeerList` answers `plugin.Map`; `(*AdjRIBInManager).show` answers one map; a record is an item of an array (`applyRecordOp`). The plugin-to-engine path of the `adj-rib-in` answer was not traced | the functional test runs both commands through the daemon; if a keyed answer arrives as records, the key arm is also needed in `recordsTransformed` and the spec gains that AC | unvalidated |
| A-2 | `rowsInKeyed` finds the peer rows of `show bgp peer \| extensive` although each row holds nested objects | `rowsInKeyed` looks one level down for a row set and `peers` is the only top-level key | `TestShowBgpPeerResolvesTheAddressItIsKeyedBy` runs the extensive shape | unvalidated |
| R-1 | A row already holds a field with the derived name, or the field the key is named after | a row shows a name that belongs to another address | the key arm never overwrites a sibling, and the field walk decorates a row's own `address` field first, so that row keeps the decoration of its field; `TestIdentityKeyDecorationNeverOverwritesARowField` | open |
| R-2 | A key that is not an address is decorated or rewritten | a family-keyed or name-keyed answer gains keys | only a key that parses as an address and is not `*` is used, and no key is ever rewritten; `TestIdentityKeyNotAnAddressIsLeftAlone` | open |
| R-3 | A large Adj-RIB-In gains one key per route under `\| resolve` | the answer of a full table grows and renders slower | one lookup per peer key, never per route; the operator is opt-in, and `show bgp rib \| resolve` already writes one sibling per route | open |
| R-4 | The sibling spec edits the same declaration | `spec-show-bgp-one-name-for-the-peer-address` removes `peer` from the address fields of `show bgp peer` | this spec adds the key name and leaves the address-field list of `show bgp peer` as it finds it; `address` is in the list before and after the sibling, so either order of landing works | open |
| R-5 | A published catalog golden changes because `show bgp adj-rib-in` now declares an address field | a generated-file check goes red | the implementation regenerates the catalog through its own tool in the phase that changes the declaration | open |
| R-6 | The chain is parsed, the plugin restarts, and the key name is withdrawn before the operator runs | a chain in flight loses its decoration | the name is copied onto the operator at parse time, as the address fields are | open |
| A-3 | A plugin can send `identity-key` only once `rpc.CommandDecl` carries it | read at the producer: `DecodeDeclaration` decodes with `DisallowUnknownFields`, so an unknown member refuses the whole declaration | the member is added to the type in the Declaration phase, before any plugin declares it; the engine and the in-tree plugins are built together, and pre-release no older plugin is owed compatibility (`ai/META-DECISIONS.md`, "Ze is pre-release") | validated by reading |
| R-7 | The key-name declaration outlives the keyed map it was made for | `spec-show-bgp-structured-tree` turns `show bgp peer` into rows of `show bgp` carrying `address`, and the declaration stays on a command that no longer answers a keyed map | a declared key name acts only when `rowsInKeyed` finds keyed rows, so a stale one decorates nothing and changes no answer. `spec-show-bgp-structured-tree` owns the end of it, in its Task ("Keyed answers and the row-key declaration") and its AC-K4 and AC-K5: the work that converts a command's answer deletes that command's declaration with it (`ai/rules/no-layering.md`), and the work that converts Ze's last keyed answer deletes the `identity-key` member, its YANG leaf, its Stage 1 check, the registry and the key arm (D-0b). The pages this spec writes describe the member as serving the keyed answers Ze ships today and going away with them, and tell a plugin author to answer a list of rows, so no third party is invited to build a keyed answer on it | open |
| R-9 | The engine module gains leaves and its generated compiled form goes stale | `compiled.go` in `internal/core/ipc/yang` is generated from `ze-plugin-engine.yang` by `./le yang glue update`, and a stale one keeps the old schema in the binary | the Declaration phase regenerates it with the module edit, run by the main thread as an owed command; the generated-file check names it if missed | open |
| R-8 | A reader of `show plugin declarations` compares a command entry whole | a `.ci` or a script that matches the Adj-RIB-In plugin's entry exactly goes red when `identity-key` appears in it | the member is omitted for every command that declares none, so only that one entry changes; the functional tests that read the listing match by pattern, and any exact reader the implementation meets is converted in the same work | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp peer \| resolve \| json` through `ze cli -c` | → | the key arm of `resolveJSON` | `test/ui/show-bgp-identity-key-resolve.ci` | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `show bgp adj-rib-in \| resolve \| json` through `ze cli -c`, the plugin's Stage 1 declaration included | → | `validateShapeDecls`, `RegisterPluginShapes`, the key arm of `resolveJSON` | `test/ui/show-bgp-identity-key-resolve.ci` | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `show bgp peer \| origin \| json` through the pipe entry point | → | the key arm of `originJSON` | `TestShowBgpPeerResolvesTheAddressItIsKeyedBy` |
| `ze show plugin conformance run` on a shell program that declares a key name on a `doc` shape | → | the `answer-shapes` row, `validateShapeDecls` | `test/plugin/plugin-conformance-declare.ci` |
| `ze show plugin declarations \| json` | → | `inTreeDeclarationRow`, the Adj-RIB-In plugin's `commandDecls` | `test/plugin/plugin-declarations-identity-key.ci` | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| the engine module `ze-plugin-engine.yang`, `declare-registration` `list command`, as a plugin in another language reads it | → | the module's leaves against `rpc.CommandDecl` and the exported Stage 1 bounds | `TestDeclareRegistrationCommandModelsEveryMember`, `TestDeclareRegistrationCommandModelsAnswerShape` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show bgp peer \| resolve \| json` with peers at `192.0.2.1` and `2001:db8::1` | the row under each key holds `address-name` with the reverse DNS name of that key | an empty `address-name` when the lookup fails: a field decoration writes the empty string then too |
| AC-2 | `show bgp peer \| origin \| json` | the row under each key holds `address-asn`, `address-as-name` and `address-prefix` for that key | any of the three is absent when the lookup has no value for it, as beside a field |
| AC-3 | `show bgp peer \| extensive \| resolve \| json` | each row holds `address-name` from its key and `local-ip-name` from its `local-ip` field | `router-id` and `cluster-id` gain nothing: they are not declared address fields |
| AC-4 | `show bgp adj-rib-in \| resolve \| json` with two peers holding routes | the chain is accepted, and every route object under a peer's key holds `address-name` for that key; the resolver is asked once per peer | a list member that is not an object is left as it is: it has no keys |
| AC-5 | `show bgp adj-rib-in \| origin \| json` | every route object under a peer's key holds the origin siblings of AC-2 | as AC-2 |
| AC-6 | any chain of AC-1 to AC-5, and the same chain with `\| first 1` before or after the address operator | the answer is keyed by the same raw addresses as without the operator, holds the same rows in the same order, and the kept row is the same either way | none: a rewritten, dropped or reordered key is not permitted |
| AC-7 | a keyed answer, under a command that declares a key name, with one row keyed `*` and one row keyed by a word that is not an IP address | the answer holds both rows under their keys with every field they held, and a declared address field inside either row is decorated as on any row | the two rows hold no key derived from their map key: a key that is not an address has nothing to look up |
| AC-8 | a keyed answer whose command declares no key name, or a key name that is not in its address-field list; and a keyed document on standalone stdin | the answer holds every row under its key, with its address fields decorated as today | the rows hold no key derived from their map key: without a declared name that is an address field, the operator has no name to write and no statement that the key is an address |
| AC-9 | a row that already holds `address-name`, or holds its own `address` field | the existing `address-name` is kept; where the row holds `address`, its `address-name` is the name of that field's value | none: an overwritten sibling is not permitted |
| AC-10 | a plugin's Stage 1 declaration that names a row key for a command | accepted with shape `map` or `tab`, and `\| resolve` then decorates that command's rows; the declaration is gone once the plugin has left | a declaration with no row-key member behaves as today |
| AC-11 | a Stage 1 row-key name with no shape, with shape `doc` or `blob`, longer than 64 bytes, or holding a control character; sent to the daemon at Stage 1, and run through `ze show plugin conformance run` | the daemon refuses the plugin's registration, and the conformance run reports the `answer-shapes` row failed; both messages name the command and the fault, in the same text | none: a key name that can never act, or that reaches a terminal unchecked, is not permitted |
| AC-12 | `show bgp peer \| resolve \| table`, and `\| resolve \| display address-name` | the human table shows `address-name` for each peer, as a column, or as a row when the renderer transposes or stacks a table wider than the terminal; `display` answers that field for each row, under the peer address it is keyed by | in the horizontal layout the first column, which holds the key, keeps its empty header |
| AC-13 | `show bgp peer \| capabilities \| resolve`, `\| statistics \| resolve` | each list row is decorated beside its address field as today, and gains nothing else | none |
| AC-14 | `show bgp rib status \| resolve` and `show bgp rib best status \| resolve` | each answers the refusal that names `resolve`, before the command runs, as today | the refusal stands: D-1 |
| AC-15 | the comments of the keyed-row helpers, of the `show bgp adj-rib-in` declaration and of the two RIB status declarations | each names `show bgp peer` and states what the status answers hold: `route-counts` keyed by peer address, `gr-state` keyed by owner id with a `peer-address` field, the best status holding three scalars | a mention of `show bgp peer list` in a history record under `plan/` stays: records are not rewritten |
| AC-16 | `ze show plugin declarations \| json`, in a daemon-less run and with a config naming an external plugin whose query-mode line declares a key name | the Adj-RIB-In plugin's `show bgp adj-rib-in` entry holds `"identity-key": "address"` beside its `shape` and `address-fields`, and the external plugin's entry holds the key name it declared | every other command entry of every plugin is unchanged and holds no `identity-key` member: the member is omitted when a command declares none |
| AC-17 | `ze-plugin-engine.yang`, `rpc declare-registration`, `input`, `list command`, parsed as the module's schema tests parse it | every JSON member of `rpc.CommandDecl` has a node of the same name: `identity-key`, `shape`, `columns`, `address-fields`, `short-help`, `hidden` and `deprecated-names` join the six modeled today. `shape` is a string leaf whose description names the four spellings and the `answer-shapes` refusal; `columns` and `address-fields` are leaf-lists with `max-elements` 64 and 16, and `identity-key` and each entry of the two lists are strings of length 1 to 64, each bound equal to an exported `pkg/plugin/rpc` constant that `validateShapeDecls` reads in place of its local one. Each new node is optional, with no default | the retired `help` key has no node: Stage 1 refuses it (`validateHelpDecls`), so it is no member of the contract. `shape` is no YANG enumeration: its spellings are declared once, by `command.ParseAnswerShape`, which a core package cannot import |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestResolveDecoratesIdentityKeyedObjectRows` (command package) | AC-1, AC-6: red today, the rows gain nothing | |
| `TestOriginDecoratesIdentityKeyedObjectRows` | AC-2 | |
| `TestResolveDecoratesEachObjectOfAListRow` | AC-4: a counting resolver is asked once per key | |
| `TestIdentityKeyNotAnAddressIsLeftAlone` | AC-7 | |
| `TestIdentityKeyUndeclaredOrUnselectedDecoratesNoKey` | AC-8 | |
| `TestIdentityKeyDecorationNeverOverwritesARowField` | AC-9 | |
| `TestIdentityKeyIsBoundWhenTheChainIsParsed` | R-6: a withdrawal after parse does not change the chain | |
| `TestPluginShapesCarryAndWithdrawTheIdentityKey` | AC-10, the registry half | |
| `TestStage1IdentityKeyDeclaration` (plugin server package) | AC-10, AC-11: one row per accepted and refused declaration | |
| `TestShowBgpPeerResolvesTheAddressItIsKeyedBy` (BGP peer command package) | AC-1, AC-2, AC-3, AC-12, AC-13 over the shapes `handleBgpPeerList` and `buildPeerDetailResponse` write, under the package's own declarations | |
| `TestAdjRibInDeclaresItsIdentityKey` (Adj-RIB-In package) | AC-4, AC-5: the answer `show` writes, rendered under the plugin's own Stage 1 declaration | |
| `TestRibStatusRefusesAddressOperators` (BGP RIB command package) | AC-14 | |
| `TestDeclareRegistrationCommandModelsEveryMember` (engine module package, beside `TestDeclareRegistrationCommandModelsTimeout`) | AC-17: each JSON name of `rpc.CommandDecl`, read from the encoded type, names a node of `list command`, the retired `help` excepted; red today for `shape`, `columns`, `address-fields`, `short-help`, `hidden` and `deprecated-names` | |
| `TestDeclareRegistrationCommandModelsAnswerShape` (same package) | AC-17: the four answer-shape nodes carry the type, the `max-elements` and the length bound the exported `rpc` constants hold, and none is mandatory or defaulted | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-bgp-identity-key-resolve` | `test/ui/show-bgp-identity-key-resolve.ci` | an operator types `show bgp peer \| resolve \| json` and `show bgp adj-rib-in \| resolve \| json` against a running daemon and reads `address-name` under each peer address. The test asserts the key is present, never the name, because the test host's DNS decides the value | | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `show-bgp-plugin-shapes` | `test/ui/show-bgp-plugin-shapes.ci` | existing scenario; its row that expects `show bgp adj-rib-in \| resolve` to be refused becomes an acceptance row. No other assertion changes | |
| `plugin-conformance-declare` | `test/plugin/plugin-conformance-declare.ci` | existing scenario; gains one shell program, beside `answer-shape.sh`, that declares `identity-key` on a command of shape `doc`, and asserts the `answer-shapes` row fails naming the command (AC-11). No existing assertion changes | |
| `plugin-declarations-identity-key` | `test/plugin/plugin-declarations-identity-key.ci` | an operator runs `ze show plugin declarations \| json`, with a config naming a shell program that declares a key name, and reads the key name on the Adj-RIB-In entry and on the program's entry, and on no other entry (AC-16) | | <!-- doc-links: ignore (file this spec plans and has not created yet) -->

## Subsystems changed
- `internal/component/command` - a per-command declaration of the name of the row key, bound to the address operators at parse; the key arm of the walk both operators share; the comments that name the retired `show bgp peer list`
- `pkg/plugin/rpc` - one optional member of the command declaration, the name of the row key; the three answer-shape bounds as exported constants beside `CommandTimeoutCeilingSeconds`
- `internal/component/plugin/server` - the Stage 1 check and registration of that member; `validateShapeDecls` reads the exported bounds
- `internal/core/ipc/yang` - the engine module's `declare-registration` `list command` models every member of `rpc.CommandDecl`, and its generated compiled form is regenerated (AC-17)
- `internal/component/bgp/plugins/cmd/peer` - `show bgp peer` declares its row key as `address`
- `internal/component/bgp/plugins/adj_rib_in` - `show bgp adj-rib-in` declares its row key as `address` and `address` as its address field
- `internal/component/bgp/plugins/cmd/rib` - the comment on the two status declarations states what the answers hold

### Integration Checklist
- [ ] YANG: Yes, `internal/core/ipc/yang/ze-plugin-engine.yang`: `declare-registration` `list command` gains `identity-key`, `shape`, `columns`, `address-fields`, `short-help`, `hidden` and `deprecated-names` (AC-17), and its compiled form is regenerated (R-9); no config or command module changes. `plan/post-release/engineering/spec-plugin-command-decl-yang-only.md` later removes `short-help`, `description` and `args` from the type and the module together, and AC-17's member test then holds that removal to both sides. CLI grammar: N-A, no token changes. Pipe completeness: Yes, `show bgp adj-rib-in` gains the two address operators it refused. Plugin declarations: Yes, the Stage 1 member and `./le plugin declarations check`. Doctor check: N-A, no new problem class; a failed reverse lookup already reports `doctor-resolve-ptr-failed`. Env var, metrics, BGP family surface: N-A

### Documentation Update Checklist
- [ ] `docs/architecture/api/commands.md` ("Per-command declarations", the paragraphs on keyed rows and on the address-field list, and "A plugin declares its own answer shape"), `docs/plugin-development/protocol.md` (the table of command declaration members gains `identity-key`, and the sentence after it that counts "The last five (`shape`, `columns`, `address-fields`, `failures` and `timeout`)" counts six with `identity-key`), `docs/plugin-development/commands.md` (its own Go-field table gains `IdentityKey`, and its list "Four rules decide whether the engine accepts the declaration" becomes five, the fifth reading: an `IdentityKey` MUST come with a `Shape` that has rows, `map` or `tab`, and is 1 to 64 bytes with no control character; the paragraph that introduces the member says it names the key of an answer keyed by identity, which Ze ships for two commands until `spec-show-bgp-structured-tree` turns them into lists of rows and removes the member, and that a new command answers a list of rows), `docs/guide/plugins.md` ("Declaring what your command's answer holds": the sentence "Each `CommandDecl` carries an optional `Shape`, `Columns` and `AddressFields`" becomes "Each `CommandDecl` carries an optional `Shape`, `Columns`, `AddressFields` and `IdentityKey`", and "the four refusals" becomes "the five rules", naming `plugin-development/commands` as today), `docs/architecture/api/process-protocol.md` (the `commands[]` member table), `docs/architecture/api/ipc_protocol.md` (the paragraph that says each command entry carries "an optional `shape`, `columns` and `address-fields`" and that the engine "validates the three fields": it gains the key name and says four), `docs/architecture/cli/output-and-pipes.md` (the "IP enrichment" row of the pipe table, and the "Declare metadata once" payload rule, which gain the row key), `docs/guide/command-reference.md` (the `resolve` and `origin` operators, the `show bgp adj-rib-in` row, and the `show plugin declarations` section wherever it names the members of a command entry) and `docs/features/cli-commands.md`: each follows in the phase that changes the code it describes. `./le spec citation anchors spec plan/release/fixes/spec-show-bgp-operators-over-identity-keyed-rows.md` lists the anchored claims

## Design presentation

### What changes
- A command whose answer is rows keyed by identity can declare what the key is called. `show bgp peer` and `show bgp adj-rib-in` declare `address`.
- When that name is also a declared address field, `| resolve` and `| origin` decorate each row from its key, under that name. The key itself never changes.
- A row that is a list, as under `show bgp adj-rib-in`, has each of its objects decorated.
- A plugin states the name in its Stage 1 command declaration, in one optional member.

### Before and after
- **`show bgp peer | resolve | json`, before** (the bare row as `handleBgpPeerList` writes it today, the other state keys elided): `{"peers": {"192.0.2.1": {"uptime": "4h0m0s", "state": "established", "remote-as": 64500, "name": "edge1"}}}`, with no DNS name anywhere.
- **After:** `{"peers": {"192.0.2.1": {"address-name": "edge1.example.net", "uptime": "4h0m0s", "state": "established", "remote-as": 64500, "name": "edge1"}}}`. The configured name stays under `name`; whatever `spec-show-bgp-one-name-for-the-peer-address` later renames, this spec adds only `address-name`.
- **`show plugin declarations | json`, after:** the Adj-RIB-In plugin's entry for `show bgp adj-rib-in` reads `{"name": "show bgp adj-rib-in", "short-help": "...", "shape": "map", "address-fields": ["address"], "identity-key": "address"}`; every other entry reads as before.
- **`ze-plugin-engine.yang`, before:** `list command` of `declare-registration` holds `name`, `description`, `args`, `completable`, `failures` and `timeout`; a plugin author in another language reading it learns of no `shape`. **After:** it also holds `short-help`, `hidden`, `deprecated-names`, `shape`, `columns` (at most 64), `address-fields` (at most 16) and `identity-key` (1 to 64 bytes), each optional.
- **`show bgp peer | origin | json`, after:** the same row holds `"address-asn": 64500`, `"address-as-name": "EXAMPLE"` and `"address-prefix": "192.0.2.0/24"`.
- **`show bgp adj-rib-in | resolve`, before:** `resolve cannot apply here: no field of this command's answer is declared to hold an IP address`.
- **After:** `{"adj-rib-in": {"192.0.2.1": [{"address-name": "edge1.example.net", "family": "ipv4/unicast", "key": "..."}]}}`.
- **`show bgp peer | resolve | table`, after:** the table gains an `address-name` column; the first column still holds the address.

### Alternatives set aside
- **Write the address into each row at the producer**, so the existing field walk decorates it with no operator change. Set aside: the decision of 2026-11-24 keeps the address as the key and puts the decoration in the row, the fact would then be stated twice in every row, and a row that is a list has nowhere to hold it.
- **Rewrite the key** to carry the name. Set aside by the decision: a caller that indexes the answer by peer address breaks.
- **A fixed derived name for every command** (`key-name`). Set aside: a script that reads `address-name` from `show bgp | resolve` would read another key from `show bgp peer | resolve` for the same fact.
- **Infer the key name from the address-field list**, for instance its first entry. Set aside: the list would do a second, unnamed job, and `show bgp peer` declares several address fields.
- **Publish the key name as a new member of the command help record.** Set aside: the name is already published there as an address field, which is what tells a reader that `address-name` can appear.
- **One `address-origin` object in place of the three origin siblings.** Set aside: `| origin` would then answer two formats, one beside a field and one for a key (D-3).
- **Keep the `identity-key` member for keyed answers a third-party plugin writes**, after Ze's own are gone. Set aside: it would publish, for good, support for the shape "Never use a map keyed by identity" forbids, and before the first release the protocol owes no plugin that compatibility (D-0b); should the deletion run after the release, the structured tree's R-K1 has it read the compatibility rule then in force. `spec-show-bgp-structured-tree` deletes it with Ze's last keyed answer.
- **Leave the engine module without the answer-shape members**, as the strict decoder reads the line and not the module. Set aside: the module is the contract a plugin in another language reads, a fourth member outside it widens a gap in this spec's own subject, and the gap is small enough to close here (AC-17).
- **Model `shape` as a YANG enumeration.** Set aside: the four spellings are declared once, by `command.ParseAnswerShape`, which the core package of the module cannot import, so an enumeration would be a second declaration no check compares; the leaf is a string, and the Stage 1 check refuses another spelling by name.
- **Convert the two answers to lists of rows carrying `address` now**, the payload rule's target, so the field walk decorates them with no new declaration. Set aside: it changes the shape of two shipped answers for every reader, reverses the decision of 2026-11-24 that keeps the address as the key, and is the post-release work of `spec-show-bgp-structured-tree` (D-0).

### Documents departed from
none

### Choices for Thomas
None. On 2026-12-08 each earlier choice was read again against the rulings and the pages, under the rule that a question the rulings answer is not asked: C-1 to C-3 are settled in the Task as D-1 to D-3, with the source that settles each, and C-4 was the recording of a decision Thomas already made, now a row of `docs/architecture/api/commands.md` (D-4). The 2026-11-24 row on `peer` and `address`, recorded the same day, confirms D-2. The earlier text is kept below as history.

- **Was C-1, `show bgp rib status`.** The skeleton listed it. It is declared one document, so the address operators are refused there by name; inside it `route-counts` is keyed by peer address and `gr-state` holds the address in a `peer-address` field. This design leaves it as it is (recommended): the same names are read with `show bgp peer | resolve`. The other answer is to let the address operators act on a document, which changes them for every one-document command (`show bgp rib rpf` among them) and is a design of its own. Example of the other answer: `show bgp rib status | resolve | json` would answer `"route-counts": {"192.0.2.1": {"address-name": "edge1.example.net", "in": 12, "out": 3}}`.
- **Was C-2, the key name of `show bgp adj-rib-in`.** This design declares `address`, the one name the decision of 2026-11-24 on peer rows gives a peer's IP address (recommended), so a route gains `address-name`. The other answer is `peer`, the key `show bgp rib` route rows hold the peer address under today, so a route would gain `peer-name` as it does under `show bgp rib | resolve`. It follows the answer to the route-row choice of `spec-show-bgp-one-name-for-the-peer-address`.
- **Was C-3, the origin keys.** The decision row reads `<key>-origin`. No operator writes a key of that form: `| origin` writes `-asn`, `-as-name` and `-prefix` beside a field. This design writes those three for a row key too (recommended), so one operator answers one format. The other answer is one `address-origin` key holding the three values.
- **Was C-4, where the decision of 2026-11-24 is recorded.** It is recorded in this spec only. Its row in the `## Design decisions` section of `docs/architecture/api/commands.md` is the main session's to add (D-4).

## Implementation Steps

1. **Phase: Wiring** -- write the unit tests of the test plan against the current code and see each red for the reason its row states. Write `show-bgp-identity-key-resolve.ci` outside `test/` first (`/ze-test`).
2. **Phase: Declaration** -- add the per-command key-name declaration beside the address-field declaration, with the same registry, the same child-boundary and withdrawal behavior, and the same normalization of a name. Carry it in the plugin shape declaration and in the Stage 1 command declaration; check it at Stage 1 (a shape with rows, 1 to 64 bytes, no control character) inside `validateShapeDecls`, so the daemon, `show plugin declarations` and `ze show plugin conformance run` refuse alike. The member is `omitempty`. Move the three answer-shape bounds of `validateShapeDecls` to exported `pkg/plugin/rpc` constants and read them there. Model `identity-key` and the six omitted members in `ze-plugin-engine.yang` `list command` (AC-17), with the two schema tests, and hand the regeneration of the compiled module (`./le yang glue update`) to the main thread. Add the conformance program of AC-11 and write `plugin-declarations-identity-key.ci` (`/ze-test`). Update the plugin protocol pages, `docs/guide/plugins.md` and `ipc_protocol.md` in this phase.
3. **Phase: Operators** -- bind the key name at parse time; add the key arm to the walk both operators share, with one lookup per key. Constraints: no key is rewritten, no sibling is overwritten, a row's own field of the same name is decorated first, a key that is `*` or not an address is skipped, a list row has each object member decorated. Update `commands.md` and the command reference in this phase.
4. **Phase: Owners** -- `show bgp peer` declares `address` as its row key; `show bgp adj-rib-in` declares `address` as its row key and its address field. Convert the fixture row that asserts the refusal, through `ze-test-judge`. Correct the comments of AC-15.
5. **Phase: Prove** -- the scoped package tests, the two `.ci` scenarios, `./le plugin declarations check`, `./le doc check all`, the regenerated catalog if R-5 fires, and the changed-code lint of each package, run by the main thread.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/command/`, the same for `internal/component/plugin/server/`, `pkg/plugin/rpc/`, `internal/component/bgp/plugins/cmd/peer/`, `internal/component/bgp/plugins/adj_rib_in/`, `internal/component/bgp/plugins/cmd/rib/` and `internal/core/ipc/yang/`, `./le yang glue update` after the module edit, `./le test functional ui`, and `./le go lint run scope` for each of those packages
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
