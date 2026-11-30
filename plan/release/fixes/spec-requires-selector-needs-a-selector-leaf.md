# Spec: requires-selector-needs-a-selector-leaf

| Field | Value |
|-------|-------|
| Status | design |
| Scope | cli |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Shipped CLI correctness: the daemon accepts a command registration that refuses every operator line, and the CLI rule tells authors to write that registration. It has shipped twice (`announce` 2026-08-31, `request plugin restart` 2026-11-12), and the second one broke a fix line `ze doctor` prints. Each was fixed for its own command only, so the producer of the defect is still in the tree. That is incorrect shipped behaviour (`plan/README.md`, `release/fixes/`), not tooling |
| RFC gaps | - |
| Depends | - |
| Phase | design |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Refuse a builtin command whose registration sets the peer guard (`RequiresSelector`) when its effective arguments do not include a leaf named `selector`. Check the command as soon as the dispatcher has its CLI path, wire owner and model, before publishing the handler. Inspect each alias separately. An invalid linked command prevents the daemon from starting and the refusal tells its maintainer which declaration to repair.

A named restart once carried this peer guard even though the operator had already supplied its mandatory `name`. The handler never ran and the recovery command printed by doctor failed. Commit ce86ac4a64 repaired that command. The August announce failure and November restart failure are recorded in `plan/journal/guard-demands-what-the-model-cannot-supply.md`. The dispatcher still admits that combination, and the authoring rule still tells authors to write it.

Correct the two general instructions on the command verbs page and the source point for the CLI rule. A peer-scoped command that requires this guard can declare or inherit the leaf. A typed member action such as restart uses its mandatory named argument. A leaf alone does not require a command to set the flag. Retain the explicit-everything rule, its documented exception, and the dispatch, authorization and argument behavior of valid registrations.

## Required Reading

- `ai/doors/system.md`, `commands-cli.md`, `config-yang.md`, `plugin-infra.md`, `api-surfaces.md` → Constraint: the linked registry and resolved command model are shared by every command adapter. The check belongs at builtin admission. A subprocess plugin is not a builtin registration.
- `docs/architecture/cli/command-verbs.md`, “Action verbs and their selector” and “Adding a command”, and `ai/rules/cli.md` → Decision: distinguish the peer leaf from a typed mandatory member. Keep the current explicit-all boundary and the narrow `delete agent skill` exception.
- `docs/architecture/api/commands.md`, “Design decisions”, and the 2026-08-21 pipe audit → Constraint: selectors that narrow an answer use pipes. The object an action acts on must be identified before execution. A pipe cannot supply a missing action target.
- `docs/contributing/rule-authoring.md`, “The order the generators run in” → Decision: edit the point, render then condense, and check metadata and freshness. Commit only the generated changes attributable to this point.
- `ai/rules/user-facing-errors.md`, `docs/architecture/cli/error-surface.md`, “The operator error” → Constraint: say which built-in is broken, why that stops startup and how its maintainer can repair and check the build. There is no operator input that supplies a missing schema leaf.

## Current Behavior (MANDATORY)

`RPCRegistration` (server/handler.go) is process-local. `RegisterRPCs` collects it; `AllBuiltinRPCs` exposes it. In server/command.go, `LoadBuiltins` uses its caller’s one path per wire method. `WireMethodToPath` selects the lexicographically first spelling. `loadBuiltinsWithAliases` first checks for duplicate wire methods, then visits every modeled path. Both skip unmapped registrations and call `RegisterWithOptions` with `Owner = reg.WireMethod` and `ArgDefs = pathToArgDefs[name]`. Its current admission check rejects a case-insensitive held name, then publishes the command, rebuilds the key index and reserves the name against process plugins. Errors can leave earlier commands in the local dispatcher. The server constructor discards that dispatcher on error.

`BuildCommandTree` merges the linked command modules and then runs `inheritArgDefs`. A container may live in a different module from the command below it. `PathToArgDefs` reads the resulting tree. `Dispatch` binds effective arguments, may adopt a lone positional that validated specifically as `selector`, and applies its peer guard. `ctx.Peer` can satisfy that guard on a plugin dispatch; it does not waive independently mandatory arguments. `argFaultOutsideSelector` and `restateArgumentFaults` preserve specific/multiple input faults. `selectorDef` already identifies the exact leaf in the effective definitions. `ValidateArgs` and the mandatory `name` leaf guard a non-peer restart.

**Every registration that sets the flag today (28), and where its `selector` leaf comes from:**

| Wire methods (`ze-bgp:`) | Registered in | Selector leaf |
|--------------------------|---------------|---------------|
| `peer-create`, `peer-delete`, `rib-clear-advertised` | `internal/component/bgp/plugins/cmd/peer/peer.go` | On the command node itself, `internal/component/bgp/plugins/cmd/peer/yang/ze-peer-cmd.yang` |
| `rib-clear-in`, `rib-clear-out` | `internal/component/bgp/plugins/cmd/rib/rib.go` | On the command node itself, `internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang` |
| `peer-history`, `peer-rib` | `internal/component/bgp/plugins/cmd/peer/peer.go`, `internal/component/bgp/plugins/cmd/rib/rib.go` | Inherited from `show bgp peer`, `ze-peer-cmd.yang` |
| `update-peer-prefix` | `internal/component/bgp/plugins/cmd/peer/peer.go` | Inherited from `update bgp peer`, `ze-peer-cmd.yang` |
| `peer-teardown`, `peer-notify`, `peer-disable`, `peer-enable`, `peer-pause`, `peer-resume`, `peer-flush` | `internal/component/bgp/plugins/cmd/peer/peer.go` | Inherited from `request peer`, `ze-peer-cmd.yang` |
| `peer-refresh`, `peer-borr`, `peer-eorr`, `peer-clear-soft` | `internal/component/bgp/plugins/route_refresh/handler/refresh.go`, `internal/component/bgp/plugins/route_refresh/handler/clear_soft.go` | Inherited from `request peer` (`ze-peer-cmd.yang`, whose description says so), merged with `internal/component/bgp/plugins/route_refresh/yang/ze-refresh-cmd.yang` |
| `peer-raw`, `peer-update`, `announce-unicast`, `announce-blackhole`, `announce-flowspec`, `withdraw-tag`, `withdraw-id`, `withdraw-all`, `cache-forward` | `internal/component/bgp/plugins/cmd/raw/raw.go`, `internal/component/bgp/plugins/cmd/update/update_text.go`, `internal/component/bgp/plugins/cmd/announce/announce.go`, `internal/component/bgp/plugins/cmd/cache/cache.go` | Inherited from `send bgp`, declared in `internal/component/bgp/plugins/cmd/raw/yang/ze-raw-cmd.yang`; the update, announce and cache modules state in a comment that they inherit it |

There are 28 distinct expanded paths for these 28 wire methods in this snapshot, five direct and 23 inherited. The announce and withdraw groupings are each used once. The build composition root links their registrars and schemas through `all_ze_bgp.go`. A build without BGP can legitimately have none of them. A new alias can share a wire owner while inheriting different leaves.

`process.RestartCommand` emits the existing positional form. `plugin_restart_dispatch_test.go` exercises both spellings and the bare refusal at the dispatcher. The functional test `test/plugin/plugin-restart-external-running.ci` proves a live positional restart by observing a new process generation and also refuses an unknown name. It does not yet cover the keyword form or bare refusal over SSH.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where | Existing behavior and disposition |
|-----------|-------|-----------------------------------|
| Builtin admission and key ownership | server/command.go: RegisterWithOptions, heldCommandError, LoadBuiltins, loadBuiltinsWithAliases; server/server.go: NewServer | Add the one directional check after held-name rejection and before publishing the candidate Command. Use its Owner when present; a direct caller without Owner still gets the path and reason. The wire collision preflight stays ahead of all per-path checks. Each caller gets the existing error return. |
| Exact peer-leaf lookup | server/incomplete.go: selectorDef, writeSelectedPath; server/command.go: selectorLeaf | Ask selectorDef about the candidate command while it is still local. This reuses the diagnostic’s leaf predicate, including nil/empty definitions. Do not substitute a mandatory bit, a leaf type, the presence of an arbitrary anchor, or a case-insensitive name. |
| Merged grammar and runtime guards | config/yang/command.go: BuildCommandTree, inheritArgDefs, PathToArgDefs; command/argbind.go: ValidateArgs; server/command.go: Dispatch | The check consumes the existing path’s final definitions. Preserve anchor selection, positional fallback, argument faults, out-of-band peer context, explicit all, authorization and handler dispatch. Unflagged commands keep their current admission, including those declaring selector. |
| External registration and schema readers | server/startup.go: registerProcessCommands; server/command_registry.go: CommandRegistry; server/rpc_register.go; internal/le/cli/dispatch/resolver.go: newSurface | A process CommandDef and the SDK do not carry RequiresSelector. Completion, documentation and the resolver are readers of paths or registrations; none supplies this builtin flag. Give them no second validator. |
| Refusal and startup propagation | server/server.go: NewServer; cmd/ze/hub/main.go: runYANGConfig; cmd/ze/hub/service_web.go: runWebOnly; internal/core/opererr | Identify the command and wire method, explain why Ze cannot start, and distinguish repairing a peer schema from removing an inapplicable guard. Both startup owners already propagate a failed constructor. Retain their exit behavior. |
| Registration tests and benchmarks | server/command_test.go: held-name/wire collision tests; server/rpc_registration_test.go: TestRPCRegistrationTable; server/usage_model_test.go and all_import_test.go; server/benchmark_test.go and command_audit_test.go | The registration table checks wire syntax, handlers and uniqueness. It does not prove a command has a modeled target. Use both a malformed fixture and an external-package linked-schema walk. Supply real path arguments to the five benchmarks and the audit test; no exemption for partial fixtures. |
| Rule rendering and command author's instructions | docs/contributing/rule-authoring.md, rule point acting-on-everything-needs-an-explicit-all.md, command-verbs.md | Correct the point once and regenerate. Correct the introductory table and “Adding a command” step 4. Keep the working typed-restart example and its existing guard. |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/process-protocol.md` | Design decisions | native command.go page/anchor | "Every engine operation names the message it carries" | agrees | This preflight reads builtin metadata. It adds no engine operation and does not bypass the participant’s authorization. |
| `docs/architecture/api/process-protocol.md` | Design decisions | native command.go page/anchor | "never drops events on queue overflow" | agrees | The check completes before the server serves. Event queues and their lossless delivery contract are unaffected. |
| `docs/architecture/api/process-protocol.md` | Design decisions | native command.go page/anchor | "only an optional dependency edge loads" | agrees | This refusal concerns a malformed builtin before plugin boot. No optional process failure is promoted to a fatal dependency error. |
| `docs/architecture/api/commands.md` | Design decisions | native command.go page/anchor | "The pipe wins: a command path names the subject and stops" | agrees | The historical ruling and its audit concern narrowing the rows of an answer. This change introduces no alternative spelling for a read, including the existing guarded peer views. |
| `docs/architecture/api/commands.md` | Design decisions | native command.go page/anchor | "it never changes what the command does" | agrees | The action determines its target from its declared arguments before execution. Pipes on its response retain the generic and command-specific answer contract, including format and delivery. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "it keeps the line intact" | agrees | No implied-config rendering or configuration line is altered by registration. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "Everything on the bus is a participant named by its configuration path" | agrees | Process identity and message registration continue to use the participant graph. The builtin wire method already identifies the owner for this refusal. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "replaces the destinations its messages have by registration" | agrees | Per-alias argument admission does not resolve or extend bus destinations. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "limits who may address a participant" | agrees | No sender or receiver is added by admission; the existing receive restriction continues to apply. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "The bus enforces them when it receives the message" | agrees | Declaring a valid command does not grant permission to send or receive its message. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "compile into one filter per participant" | agrees | Startup consumes the command model, separate from compiling and reconciling bus policy. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "The bus does not arbitrate between participants" | agrees | The existing builtin-name collision check and the new shape check choose no bus participant or winner. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "One display shows every registered default" | agrees | This defect does not involve the effective bus display; the display can still show all registration defaults. |
| `docs/architecture/api/architecture.md` | Design decisions | native command.go page/anchor | "Keep allowing plaintext gNMI on loopback" | agrees | Command admission changes no listener addresses or transport policy. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "refuse to start Looking Glass unless auth-mode" | agrees | The command-registry startup check is independent of the configured Looking Glass mode. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "Login form + session cookie" | agrees | The check reads no request credentials and changes neither browser login nor script authentication. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "same per-user authentication as HTML pages" | agrees | The admitted command is still reached through the authenticated JSON and HTML surfaces. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "Enforce each authenticated user's RBAC profile" | agrees | The existing per-user show-command authorization still runs for a valid registered command. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "is sent to the login page" | agrees | Malformed builtins return an error before serving. A healthy service retains its redirect behavior for browsers. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "both named `secret`" | agrees | There is no new auth-mode spelling, credential setting or alias. The alias check concerns command paths only. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "The looking glass is a public service" | agrees | Checking builtin registrations supplies no new authentication or TLS condition to an open looking glass. |
| `docs/architecture/web-interface.md` | Design decisions | native command.go page/anchor | "The RFC 8522 API follows the same rule" | agrees | The builtin guard neither binds a listener nor alters the mode, transport or authorization for looking-glass queries. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "Both builtin loaders pass the wire method, the registration’s RequiresSelector flag and each selected CLI path’s own ArgDefs to Dispatcher.RegisterWithOptions. NewServer builds those maps from one resolved model, calls the all-alias loader and returns a nil server on its first error, before registering socket RPCs. The daemon and standalone web startup both return status 1 when NewServer refuses." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "BuildCommandTree merges the linked command modules before it inherits container arguments. PathToArgDefs reads the resulting leaves by CLI path. In the 2026-11-30 source census the 28 flagged BGP registrations in eight Go files had 28 expanded CLI paths. Five declared selector directly. Of the 23 others, eleven inherited it from request peer, nine from send bgp, two from show bgp peer and one from update bgp peer." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "Dispatch uses the leaf named selector or an out-of-band peer for its peer guard. ValidateArgs independently checks the model’s arguments, and a separate argument fault can take precedence over a missing-selector message. The restart registration carries no peer guard: its mandatory name accepts both a lone name and the name keyword with a value. Commit ce86ac4a64 removed the peer guard after it had refused the doctor’s named restart." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "At f5fa4e26860e the benchmark wrapper used by five benchmarks passed nil argument definitions to LoadBuiltins. TestLoadersCarryTheDeclaredAuditAction did so on its single-path route as well. Both setups already resolved the linked schema, and the server’s external tests link the plugin composition root." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Action verbs and their selector | maintained authoring contract | "Two declarations make the selector mandatory, and both are owed." | departs | The introduction must say this pair applies to the peer guard. Typed member actions use their own mandatory leaf. |
| `docs/architecture/cli/command-verbs.md` | Action verbs and their selector | dispatch contract | "`RequiresSelector` is the guard of the leaf named `selector` and of no other" | agrees | Apply this exact name check in admission. Existing typed names still bind normally. |
| `docs/architecture/cli/command-verbs.md` | Adding a command | maintained author checklist | "For an action on one member, declare `leaf selector { mandatory true; }`" | departs | Narrow step 4 to the intended peer case and give the mandatory typed leaf as the alternative. |
| `ai/rules/cli.md` | CLI Grammar: Keywords Before Values | rendered rule from acting-on-everything-needs-an-explicit-all.md | "The selector is mandatory in both declarations" | departs | Preserve the explicit-all requirement and its named exception; qualify this unscoped declaration instruction in the source point. |
| `docs/contributing/rule-authoring.md` | The order the generators run in | rule point and its rendering | "parses the RENDERED rules" | agrees | Render first, then condense and verify freshness and metadata. |
| `docs/architecture/cli/error-surface.md` | The operator error | startup diagnostic | "what went wrong, why it matters, and the" | agrees | Use the existing operator-error representation and distinguish the installed binary defect from the author’s model repair. |

## Data Flow (MANDATORY)

1. Registrars link handlers and embedded modules. During startup NewServer resolves the schema, gathers WireMethodToPaths and PathToArgDefs, then calls the alias loader. The public single-path loader receives its caller's equivalent maps.
2. The loader pairs each modeled path with its owner, flag and effective arguments. Reject a held name first, construct the candidate and check it before writing the command map, rebuilding the sorted keys or marking it builtin. On refusal the offending name is still available.
3. A loader returns the first error. NewServer prefixes it with `builtin commands` and returns no server, before installing socket RPC handlers. The main service logs startup failure and exits 1. Standalone web likewise exits 1 before listening. Valid builtins use the existing dispatch machinery.

### Changed-Wire Census

No message or serialized field changes. The flag is held by server.RPCRegistration and Command, and the new reader runs before a listener serves. A process command registration, a wire RPC client, and a plugin supplying a peer in the request retain their existing vocabulary. No RFC obligations change.

### Architectural Verification

| Boundary | Verification |
|----------|--------------|
| Registration and model ownership | Effective ArgDefs are read from each alias. A feature build supplies precisely the registrars and modules it links. No central command allow-list. |
| Command boundary | Both loaders and direct registration converge on the same pre-publication check. NewServer discards its partially built dispatcher on error, as it does for collisions. |
| Presentation, plugin and API surfaces | CLI, process and wire calls use the existing registered commands. No handler or client changes its accepted arguments, authorization or response. |

## Risks & Assumptions

| ID | Assumption | Basis and check | Consequence if wrong |
|----|------------|-----------------|----------------------|
| A-1 | The startup maps contain fully merged path-specific definitions. | Verified by reading NewServer, BuildCommandTree and PathToArgDefs. Test the direct, inherited and cross-module cases in the BGP composition. | Otherwise the daemon would refuse valid peer commands. |
| A-2 | No currently linked flagged command relies only on a peer arriving out of band. | All 28 source paths have the literal leaf. Exercise the full linked model plus an out-of-band dispatch control with independently satisfiable arguments. | A legitimate plugin command could become unreachable. |
| A-3 | Some valid profiles omit BGP. | The BGP registrar and module imports are behind the ze_bgp composition gate. Run the nonvacuous census with that gate and a linked startup in a BGP-free profile. | A fixed-count assertion across all profiles would fail on a healthy image. |

| Risk | Detection and consequence | Control |
|------|---------------------------|---------|
| An alias admits the wrong path's arguments, or inheritance is tested before merge | The first spelling loads while an unusable second spelling reaches dispatch | An alias with separate definitions must fail even beside a valid direct/inherited spelling. Test valid aliases together as a control. |
| A malformed registration reserves a name or masks the holder | A corrected registration cannot use the name, or a real collision loses its diagnostic | Test a retry and an existing holder, and preserve duplicate-wire preflight. Earlier valid registrations can remain on a discarded dispatcher. |
| A test hides the failure by skipping nil definitions or every flagged command | A broken binary can start or the proof passes on an empty registry | Reject nil, repair the tests and benchmarks supplying it, and check representative actual owners plus a baseline floor in the BGP-enabled census. |

## Blast Radius

A broken linked registration prevents both services that construct the plugin server from starting. A command without a modeled path is still skipped. Runtime plugin handshakes, working command dispatch, feature gates, handler responses and the shape of the RPC protocol keep their existing behavior.

## Wiring Test (MANDATORY)

| Entry point | Test and observable result |
|-------------|----------------------------|
| NewServer with the real restart registration given its old erroneous flag in an isolated test process | TestBuiltinStartupRefusesUnmodeledPeerGuard. Use the normal model and constructor in a child process so no fixture mutates another test's registry. Assert nil server, builtin-command context, restart path, wire owner and action. Run the unmodified constructor as a positive control. |
| Public LoadBuiltins with the resolved single-path map and malformed named restart | The same fixture calls the public loader on a fresh dispatcher. It must attribute the refusal to that same path/owner. |
| ze start and an SSH client | plugin-restart-external-running exercises the unmodified daemon, a real external process, both accepted name forms, the refused bare command and the observed replacement generation. |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|--------------------|-----------------------------|
| AC-1 | A builtin asks for RequiresSelector but the effective ArgDefs on its CLI path contain no leaf named exactly selector (nil, empty, mandatory name only, or only a differently cased name). | Direct admission and both builtin loaders refuse before publishing or reserving the offending name. The refusal names the CLI path and its wire method when available, states that this build cannot serve the command, and explains how to remove the inapplicable guard or declare/inherit the peer selector. NewServer returns nil with the cause before serving. A corrected registration can claim the name. | Unflagged registrations keep their current admission. A flagged registration with the literal leaf is eligible, whether direct, inherited, mandatory or optional. No reverse implication makes a selector-bearing read set the flag. |
| AC-2 | Every flagged registration and alias in the BGP-enabled linked schema, and the linked set in other shipped compositions. | Each modeled path loads with its owner, guard and its own effective selector. Confirm the 28 existing owners/paths (five direct, 23 inherited) without restricting future additions. For each current command, an otherwise valid invocation missing only its selector is refused with the missing selector and the appropriate fix, before a handler runs. Keep the existing more-specific/multiple-fault cases and out-of-band peer behavior. In a BGP-free composition, startup accepts the smaller linked set. | Direct, cross-module and inherited peer leaves work. Omitted paths stay skipped. A flag-free path with a typed or optional selector keeps its existing behavior. |
| AC-3 | A configured external plugin is running. Enter a bare restart, restart with the standalone name and restart with the name keyword followed by the same value through ze cli. | The bare command names the missing name and shows the whole name fix; the same generation continues serving. Both named invocations reach the handler, report the requested name and replace the serving process, one generation per success. Keep the existing unknown-name refusal and health assertions. | A typed name is sufficient because binding enforces the mandatory model leaf. Only the named configured plugin is restarted. |
| AC-4 | Read the source point, its freshly rendered CLI rule, and both general instructions in command-verbs.md. | Each distinguishes the required peer guard from typed mandatory member arguments. The point preserves explicit all / typed wildcard, refusal of the bare form and the specific delete agent skill exception. The holding page and its “Adding a command” instructions agree; renderer and condensed freshness checks pass. | The owner’s existing exception survives on this one command. Selector presence alone creates no new obligation. |
| AC-5 | A valid alias and a malformed alias share a wire owner, a previously held name is submitted with a malformed flag, or two registrations claim one wire method in the alias loader. | Check each modeled alias independently; report the failing alias and owner. Case-insensitive held-name and duplicate-wire errors keep priority and original ownership. A guard failure leaves the path available to another valid command. | A good earlier alias may remain on a private partial load; the constructor never returns that dispatcher as a serving server. |

## End-to-End User Stories

| Reader | Scenario | Proof |
|--------|----------|-------|
| Operator recovering an external plugin | Follow the doctor’s restart line or use the explicit name keyword; a malformed bare line changes no process | Real ze cli checks in AC-3 |
| Maintainer adding a builtin or alias | A build refuses a path that could never supply its required peer and identifies its registration | Checked through NewServer, both loaders and the real model in AC-1, AC-2 and AC-5 |

## 🧪 TDD Test Plan

| Test | Method and positive control |
|------|-----------------------------|
| TestBuiltinStartupRefusesUnmodeledPeerGuard | Use the child-process isolation pattern of server/subsystem_initializer_external_test.go for the historical restart registration/model mismatch. Exercise both loaders as above. Baseline accepts it; repair refuses the actual constructor while a clean constructor succeeds. |
| TestBuiltinPeerGuardChecksEffectiveSelector | Direct, nil, empty, typed-name, differently cased, optional literal selector, inherited and unflagged cases. Include an anonymous direct registration, a retry of the refused name, and a held name with an invalid incoming registration. |
| TestBuiltinPeerGuardChecksEachAlias | Use the supplied-regs alias loader with two paths for one owner, first both good then one modeled without selector. Assert offender and owner for both alias orders, positive alias availability and preserved held-wire errors. |
| TestLinkedPeerGuardPaths | In an external-package server test importing the composition root under ze_bgp, iterate actual RPCs, WireMethodToPaths, PathToArgDefs and served commands. Exercise all current guarded paths with other required arguments supplied, using inert handlers for negative dispatch examples to prevent side effects. Include a direct and cross-module inherited path as sentinels and a selector-bearing unflagged read. Keep the full coverage of existing inherited/positional tests, specific-fault tests and an explicit out-of-band guard control. Include a BGP-disabled startup check with its linked model. |
| plugin_restart_dispatch_test.go and test/plugin/plugin-restart-external-running.ci | Preserve the dispatcher checks. Extend the existing SSH scenario to observe generation 1 after the bare refusal, generation 2 after positional restart, and generation 3 after keyword restart. Keep the exact existing data and doctor assertions. |
| Benchmark and audit controls | Give the existing benchmark setup and TestLoadersCarryTheDeclaredAuditAction both the YANG wire map and the argument definitions from the same resolved schema. Run all five affected benchmarks once and the audit-action test under the feature tags linking BGP. |
| Docs and generator checks | Inspect the point, the rendered directive and both architectural instructions for the correct direction. Run the render, condensed and metadata checks and verify no unrelated generated hunk gets attributed to this change. |

There are no numeric boundaries or protocol changes. AC-1 and AC-5 concern model shapes; the nil, empty, differently named and correctly named controls cover their boundaries. Run scoped server package tests, the tagged census and the plugin functional suite from the main checkout.

## Files to Modify

- `internal/component/plugin/server/command.go` — check the unpublished candidate; retire or adapt the benchmark-only wrapper that discards ArgDefs.
- `internal/component/plugin/server/benchmark_test.go` and `internal/component/plugin/server/benchmark_support_test.go` — obtain both maps from one model for all five callers.
- `internal/component/plugin/server/command_audit_test.go` — load the argument definitions for its canonical-map control.
- `internal/component/plugin/server/command_test.go` — direct refusal, per-alias and construction/propagation tests.
- `test/plugin/plugin-restart-external-running.ci` — preserve positional, health and unknown-name checks and prove the other two forms through SSH.
- `ai/rules/points/cli/cli-grammar-keywords-before-values/acting-on-everything-needs-an-explicit-all.md` — correct the scope of RequiresSelector.
- `ai/rules/cli.md` — regenerate; include derived condensed changes only if the point changes their output.
- `docs/architecture/cli/command-verbs.md` — owning facts, action table, and author checklist.

## Files to Create

- `internal/component/plugin/server/builtin_selector_model_test.go` — composition-root test of the current linked BGP registrations, merged definitions and their guarded dispatch.

### Integration Checklist

| Integration | Applies / evidence |
|-------------|--------------------|
| Builtin registration, CLI authoring and errors | Yes. The builtin admission point and authoring contract change, plus startup refusal of malformed linked code. |
| Functional test for command/API path | Yes. Keep the live named restart and extend it through the same SSH client and process. |
| YANG schema, validation, custom validators; editor completion; pipe completeness | No grammar or schema changes. Effective leaf lookup consumes the existing model. |
| Environment, doctor check/code, metrics, BGP family registration | No environment input, new host dependency, diagnostic class, metric or protocol family. Doctor keeps its existing working fix command. |

### Documentation Update Checklist

| # | Applies? | Disposition |
|---|----------|-------------|
| 1, 3, 12, 16, 17 | Yes | Explain the startup refusal and correct both authoring instructions in command-verbs.md. Recheck all source anchors and the named restart/peer examples against the linked model. |
| 2, 4, 5, 6, 7, 8, 9 | No | No configuration, CLI syntax, API, SDK, plugin, RFC/wire or user guide example changes; the broken historical line already works. |
| 10, 11, 13, 14, 15 | No | Uses the existing runner and fixture. No comparison, route metadata, metric or registered inventory changes. |

## Design presentation

### What changes

Ze will catch a broken builtin when it starts. If a command requires a peer, each spelling of the command must give the caller a way to name one. A named plugin restart uses its ordinary mandatory name. Command authors will find both cases in the rule and on the verb page.

### Before and after

1. A build that accidentally puts the peer guard back on `request plugin restart` starts today. A valid name then fails when the operator needs it. With this change startup identifies `request plugin restart` and `ze-plugin:system-plugin-restart`, explains the missing peer target, and directs the maintainer to remove the guard for a named member or declare the intended peer leaf and rebuild.
2. On a healthy build, `request plugin restart restart-generation` and `request plugin restart name restart-generation` both replace that process. Bare `request plugin restart` reports the missing name and leaves the running process alone.
3. A BGP command can get its peer from an enclosing command group, even when two modules provide the group and command. If one of two future spellings loses that leaf, startup identifies just that spelling as the cause.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Check RegisterRPCs during init | The wire owner and flag are present there, but the final model and per-alias inherited leaves do not exist yet. The 23 inherited cases show the consequence of checking local declarations. |
| Check only the real tree in a test and leave startup unchanged | The census protects linked fixtures, but another composition or alias could still publish a broken command. Admission covers every caller when it actually registers the path. |
| Infer a peer from the first mandatory argument or relax Dispatch | That would turn a plugin name or route prefix into a peer and could act on the wrong target. The existing binder and typed mandatory leaf already handle legitimate names. |

### Documents departed from

- `docs/architecture/cli/command-verbs.md`, “Action verbs and their selector” and “Adding a command”. The general instructions currently prescribe both declarations to every one-member action. Narrow those instructions to commands that require the peer guard and describe the typed mandatory alternative already documented on the same page.
- `ai/rules/cli.md`, “CLI Grammar: Keywords Before Values”. The existing rule point extends both declarations to set actions in general. Keep the explicit-everything rule and its single documented exception, and distinguish peer targeting from typed member arguments in its implementation guidance.

### Choices for Thomas

Approve catching the broken registration at startup, checking each alias against its own model, and correcting the two general instructions and the CLI rule to match the existing named-member behavior. No new CLI spelling, pipe meaning, or exception to explicit all is proposed.

## Implementation Steps

1. **Wiring.** Reproduce the historical mismatch using the real constructor and public loader. Record baseline acceptance. Write the isolated alias, retry and valid shape controls.
2. **Registration.** Use the existing selector lookup on the candidate command after collision detection and before publication. Validate propagation and startup refusal. Fix nil-schema test/benchmark setups, adding no production exception. Run the linked-model census and existing dispatch controls.
3. **Named restart.** Extend the current SSH fixture and observe the generation before and after each attempted restart. Run the plugin suite with the new and old assertions.
4. **Authoring.** Correct the owning rule point and both places on the verb page. Regenerate and verify the rule views, update the owned journal row at closure and document the malformed-build diagnostic.

### Critical Review Checklist

| Check | Evidence owed |
|-------|---------------|
| Admission | All supported inputs, collision precedence, no reservation on failure, full per-path model/alias coverage and constructor propagation. |
| Dispatch | A working named plugin is restarted; missing names and missing peer selectors stop before their handlers. Preserve specific faults, valid out-of-band context, control of actual targets and pipe behavior. |

### Deliverables Checklist

| Deliverable | Verification |
|-------------|--------------|
| Builtin admission plus fixtures | Scoped package tests, both startup/loader routes and BGP-enabled modeled-path census; reach healthy BGP-free startup. |
| Named restart and operator guidance | Plugin suite, both accepted spellings and bare refusal; two architecture instructions and rendered source rule reviewed. |

### Security Review Checklist

| Check | Evidence owed |
|-------|---------------|
| Scope of guard | A name or route prefix never substitutes for a peer. Keep the existing dispatch guard and authorization path; no malformed handler may run or reserve the path. |
| Correct target | An omitted typed name changes no process; valid names reach only the configured plugin. Existing explicit-all semantics remain. |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

Registration metadata and merged YANG arguments first meet at the same admission point for both loader forms. One check there covers aliases and direct callers without extending the runtime grammar.

## Owned journal rows

The 2026-08-31 and 2026-09-15 rows of the same class are already `fixed:` for their own commands; this spec owns the producer they share.

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-demands-what-the-model-cannot-supply.md` | 2026-11-12 | `request plugin restart <name>` refused every line under `RequiresSelector` |

## Key Design Decisions

Use the existing peer-leaf lookup at the point that can still refuse a candidate without publishing its name. The flag implies the leaf. A mandatory argument can enforce a different kind of target on its own.

## Known Limitations

The startup check validates the declared path’s ability to name a peer. It does not infer whether a command should have declared a guard or whether its handler follows its own schema. Each composition verifies what it links; the tagged census prevents an empty set from being counted as the production proof.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Targeted tests named for this spec pass: `./le test unit pkg path ./internal/component/plugin/server/` (AC-1, AC-2) and `./le test functional plugin` on `plugin-restart-external-running` (AC-3)
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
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
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-requires-selector-needs-a-selector-leaf.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
