# Spec: requires-selector-needs-a-selector-leaf

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Shipped CLI correctness: the daemon accepts a command registration that refuses every operator line, and the CLI rule tells authors to write that registration. It has shipped twice (`announce` 2026-08-31, `request plugin restart` 2026-11-12), and the second one broke a fix line `ze doctor` prints. Each was fixed for its own command only, so the producer of the defect is still in the tree. That is incorrect shipped behaviour (`plan/README.md`, `release/fixes/`), not tooling |
| RFC gaps | - |
| Depends | - |
| Phase | verification |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Refuse a builtin command whose registration sets the peer guard (`RequiresSelector`) when its effective arguments do not include a leaf named `selector`. Check the command as soon as the dispatcher has its CLI path, wire owner and model, before publishing the handler. Inspect each alias separately. An invalid linked command prevents the daemon from starting and the refusal tells its maintainer which declaration to repair.

A named restart once carried this peer guard even though the operator had already supplied its mandatory `name`. The handler never ran and the recovery command printed by doctor failed. Commit ce86ac4a64 repaired that command. The August announce failure and November restart failure are recorded in `plan/journal/guard-demands-what-the-model-cannot-supply.md`. The dispatcher still admits that combination, and the authoring rule still tells authors to write it.

For this linked-code defect, the recovery for an installed system is a corrected binary from the Ze maintainer. Each human diagnostic shows that next step once. On the daemon the separate structured startup log must still reach the configured backend, including the appliance serial console through kmsg. Classify this particular defect under the existing doctor-internal-defect code and raise its report-bus event. Standalone web must preserve the specific registration error in place of its generic command-setup advice.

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
| Refusal and startup propagation | server/server.go: NewServer; cmd/ze/hub/main.go: runYANGConfig; cmd/ze/hub/service_web.go: runWebOnly; internal/core/opererr | Identify the command and wire method, explain why Ze cannot start, and distinguish repairing a peer schema from removing an inapplicable guard. Both startup owners already exit 1 on constructor failure. runYANGConfig prints its cause directly then calls logStartupFailure. Keep the mirror in the log ring and configured backend; for this error only give it the existing code and raise the corresponding event. Retain the generic logger for other stages. Standalone web normally wraps it with a second fix. Recognize this particular cause there and print it once with the web context; other causes keep the existing wrapper. |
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
| `docs/architecture/fleet-interface.md` | Design decisions | standalone web startup owner | "A missing relay grant stays visible" | agrees | This startup refusal installs no fleet alarm and does not suppress or expire a missing-relay alarm. |
| `docs/architecture/fleet-interface.md` | Design decisions | standalone web startup owner | "End the old occurrence" | agrees | Neither reconnect samples nor the lifetime of a Resource high occurrence is involved in command registry construction. |
| `docs/architecture/fleet-interface.md` | Design decisions | standalone web startup owner | "show its toast to an authorized viewer" | agrees | A failed constructor never serves a web page. A healthy service keeps the same authorized alarm toast. |
| `docs/architecture/fleet-interface.md` | Design decisions | standalone web startup owner | "Leave unstarted devices on their prior version" | agrees | The refusal suggests contacting a maintainer. It performs no fleet rollout, forced completion or device upgrade. |
| `docs/architecture/fleet-interface.md` | Design decisions | standalone web startup owner | "Add the device Alarms tab" | agrees | The error exits before the web listener starts. The change does not alter the rows or access controls on a working device tab. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "a feature that programs only the Linux kernel" | agrees | The builtin guard reads no data-plane choice. The kernel/VPP mismatch rule and its allowed host-side cases keep their own validation. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "refused at daemon start as well as at commit" | agrees | This check identifies a broken linked command independently of the configuration validation and subsequent service-specific boot rulings. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "The VPP firewall verifier" | agrees | The startup diagnostic leaves permission for firewall connection-state and marks with the existing verifier. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "Every data-plane selector names the plane it programs" | agrees | A peer selector is a command argument. It does not select the forwarding plane or change any backend spelling. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Checking an RPC’s declared target neither changes a next hop nor adds any session setting. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "one underlying `policychain.Sets` next-hop intent" | agrees | Neither policy authoring form is read or changed by command admission. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "are BGP engine steps compiled into `policychain.Chain`" | agrees | The check never compiles policies or moves the built-in next-hop steps out of the engine. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "explicit next-hop sets" | agrees | Per-alias validation reads command arguments; it adds no export-chain step and cannot reorder or override any next hop. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "Explicit next-hop addresses" | agrees | The command guard validates no next-hop address and leaves both import and export policy decisions in the config layer. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "preserves the originator-chosen next hop" | agrees | Registration sets no next hop on forwarded or originated routes. All otherwise healthy registrations still dispatch unchanged. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "Every automatic filter-chain member Ze inserts" | agrees | The diagnostic changes no filter chain and leaves each automatically inserted step visible through the existing mechanism. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "The configuration of one service never makes" | agrees | This is an internally inconsistent linked executable before services start, independent of the configured services. An operator service’s configuration never triggers this guard. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "The rule of 2026-11-23 above" | agrees | No data-plane mismatch is reclassified. Per-feature boot exclusions and commit/reload refusals retain their separate behavior. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "the additional services only" | agrees | This is not a service failure. Both optional and boot-holding service rules continue to handle their own startup conditions. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "ze keeps only the management plane" | agrees | The new refusal precedes plugin boot. It does not change recovery when a mandatory plugin actually fails. |
| `docs/architecture/core-design.md` | Design decisions | daemon startup owner | "The reactor's subscriber" | agrees | Neither the subscription nor handling of filter-definition changes is involved in reporting a malformed linked command. |
| `docs/architecture/fleet-config.md` | Design decisions | daemon startup owner | "A reload that changes the certificate" | agrees | The constructor diagnostic changes no running listener and does not change which certificate the next handshake presents. |
| `docs/architecture/fleet-config.md` | Design decisions | daemon startup owner | "Allow first provisioning and later edits" | agrees | On a healthy service the same authorized users can still provision and edit their device through its Config tab. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | daemon startup owner | "The looking glass may serve plain HTTP" | agrees | This fix involves no address, protocol or listener policy and preserves simultaneous HTTP and HTTPS. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | daemon startup owner | "use the shared `listenerTLSMaterial` precedence" | agrees | No running listener, certificate choice, reload or TLS-material selection changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | daemon startup owner | "A certificate that cannot be presented" | agrees | A broken linked command is a different cause. This check makes no certificate problem a daemon-wide refusal. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | daemon startup owner | "answers on every listener the operator configures" | agrees | The registration check changes no configured listener, open-mode access or RFC 8522 endpoint policy. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "Both builtin loaders pass the wire method, the registration’s RequiresSelector flag and each selected CLI path’s own ArgDefs to Dispatcher.RegisterWithOptions. NewServer builds those maps from one resolved model, calls the all-alias loader and returns a nil server on its first error, before registering socket RPCs. The daemon and standalone web startup both return status 1 when NewServer refuses." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "BuildCommandTree merges the linked command modules before it inherits container arguments. PathToArgDefs reads the resulting leaves by CLI path. In the 2026-11-30 source census the 28 flagged BGP registrations in eight Go files had 28 expanded CLI paths. Five declared selector directly. Of the 23 others, eleven inherited it from request peer, nine from send bgp, two from show bgp peer and one from update bgp peer." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "Dispatch uses the leaf named selector or an out-of-band peer for its peer guard. ValidateArgs independently checks the model’s arguments, and a separate argument fault can take precedence over a missing-selector message. The restart registration carries no peer guard: its mandatory name accepts both a lone name and the name keyword with a value. Commit ce86ac4a64 removed the peer guard after it had refused the doctor’s named restart." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Facts | resolved schema, dispatch and startup investigation | "At f5fa4e26860e the benchmark wrapper used by five benchmarks passed nil argument definitions to LoadBuiltins. TestLoadersCarryTheDeclaredAuditAction did so on its single-path route as well. Both setups already resolved the linked schema, and the server’s external tests link the plugin composition root." | agrees | The corresponding registration boundary, linked-census cases, named restart or fixture correction in this design uses this observation. |
| `docs/architecture/cli/command-verbs.md` | Action verbs and their selector | maintained authoring contract | "Two declarations make the selector mandatory, and both are owed." | departs | The introduction must say this pair applies to the peer guard. Typed member actions use their own mandatory leaf. |
| `docs/architecture/cli/command-verbs.md` | Action verbs and their selector | dispatch contract | "`RequiresSelector` is the guard of the leaf named `selector` and of no other" | agrees | Apply this exact name check in admission. Existing typed names still bind normally. |
| `docs/architecture/cli/command-verbs.md` | Adding a command | maintained author checklist | "For an action on one member, declare `leaf selector { mandatory true; }`" | departs | Narrow step 4 to the intended peer case and give the mandatory typed leaf as the alternative. |
| `ai/rules/cli.md` | CLI Grammar: Keywords Before Values | rendered rule from acting-on-everything-needs-an-explicit-all.md | "The selector is mandatory in both declarations" | departs | Preserve the explicit-all requirement and its named exception; qualify this unscoped declaration instruction in the source point. |
| `docs/contributing/rule-authoring.md` | The order the generators run in | rule point and its rendering | "parses the RENDERED rules" | agrees | Render first, then condense and verify freshness and metadata. |
| `docs/architecture/cli/command-verbs.md` | Facts | two different startup reporters | "Before this repair runYANGConfig prints the NewServer error with the prefix `error: create plugin server:`, then logStartupFailure mirrors its stage and the full error to the configured slog backend without a doctor code. With the default CLI stderr backend this can print the error twice. On gokrazy the supervisor captures stderr and the kmsg mirror reaches the serial console. Standalone runWebOnly instead wraps the failure with a web-specific problem and impact and ends its human diagnostic with `fix: ze show doctor`. An opererr wrapper includes the full cause before its own fix." | agrees | Standalone web needs its specialized message; the daemon retains the complete, independently identifiable log mirror in addition to its interactive message. |
| `docs/architecture/cli/command-verbs.md` | Facts | existing registered codes | "The existing doctor-internal-defect code explicitly covers a registration failing when the binary starts and documents raising an error event on the report bus. The separate doctor-build-registration-unheld code covers compiled YANG ze:validate and ze:reference bindings missing from this build, with a persisted last-stop record." | agrees | Use the existing internal-defect class. The missing-validator record would attribute the failure to the wrong mechanism. |
| `ai/rules/user-facing-errors.md` | Directives | structured startup log | "Every `Warn` or `Error` log line and every report-bus raise MUST name, under its `code` attribute, a doctor code" | agrees | For this classified failure the daemon mirror carries doctor-internal-defect and an event uses the same registered code. |
| `docs/architecture/cli/error-surface.md` | The operator error | binary defect from startup admission | "The fix is the command alone, the exact text the operator types" | departs | Keep opererr’s problem, impact and final fix line. For this linked model defect the installed system has no command or configuration edit that repairs it. State the actual recovery in plain English. |
| `ai/rules/user-facing-errors.md` | Directives | how both startup owners report an unusable build | "the fix, which is the exact command alone on the last line" | departs | Except only this malformed linked builtin from the executable-command requirement. Give one human next step as the last line of each interactive diagnostic. |

## Data Flow (MANDATORY)

1. Registrars link handlers and embedded modules. During startup NewServer resolves the schema, gathers WireMethodToPaths and PathToArgDefs, then calls the alias loader. The public single-path loader receives its caller's equivalent maps.
2. The loader pairs each modeled path with its owner, flag and effective arguments. Reject a held name first, construct the candidate and check it before writing the command map, rebuilding the sorted keys or marking it builtin. On refusal the offending name is still available.
3. A loader returns the first error. NewServer prefixes it with `builtin commands` and returns no server, before installing socket RPC handlers. The main service logs startup failure and exits 1. Standalone web likewise exits 1 before listening; for this classified cause it prints the operator error directly with web context, so its generic fallback cannot replace the recovery. On the daemon the full failure is separately mirrored by logStartupFailure after the human diagnostic. Keep its stage and error; set its code to doctor-internal-defect for this cause. On either startup route raise the report-bus error once for the classified failure. Preserve the daemon’s kmsg mirror and avoid adding a second logger to standalone web or to direct loader calls. These events describe the running process; they do not promise persistence after it exits. Valid builtins use the existing dispatch machinery.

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
| NewServer with the real restart registration given its old erroneous flag in an isolated test process | TestBuiltinStartupRefusesUnmodeledPeerGuard. Use the normal model and constructor in a child process so no fixture mutates another test's registry. Assert nil server, builtin-command context, restart path, wire owner and action. Run the unmodified constructor as a positive control. For both startup reporters replay the classified refusal from the wrapped constructor and verify the last line of the human diagnostic block. Verify the separate daemon mirror using the existing startup_gate_test.go log-ring/stderr pattern and verify the coded report-bus event. Check a different web construction failure still receives its existing general diagnosis. |
| Public LoadBuiltins with the resolved single-path map and malformed named restart | The same fixture calls the public loader on a fresh dispatcher. It must attribute the refusal to that same path/owner. |
| ze start and an SSH client | plugin-restart-external-running exercises the unmodified daemon, a real external process, both accepted name forms, the refused bare command and the observed replacement generation. |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|--------------------|-----------------------------|
| AC-1 | A builtin asks for RequiresSelector but the effective ArgDefs on its CLI path contain no leaf named exactly selector (nil, empty, mandatory name only, or only a differently cased name). | Direct admission and both builtin loaders refuse before publishing or reserving the offending name. The refusal names the CLI path and its wire method when available, states that this build cannot serve the command, and explains how to remove the inapplicable guard or declare/inherit the peer selector. NewServer returns nil with the cause before serving. For either service the human diagnostic block before exit 1 ends with `fix: Contact your Ze maintainer for a corrected build.` It appears once within that block. On the daemon a distinct structured startup-failure record follows and may render the same error on stderr as well. Check its stage, error and doctor-internal-defect code and the matching report-bus event. Keep the appliance mirror. The preceding explanation identifies the maintainer’s two source repairs. The daemon preserves its existing prefix; standalone web gives its web context without a second fix. Its generic wrapper for other startup failures is unchanged. A corrected registration can claim the name. | Unflagged registrations keep their current admission. A flagged registration with the literal leaf is eligible, whether direct, inherited, mandatory or optional. No reverse implication makes a selector-bearing read set the flag. |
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
| TestBuiltinPeerGuardStartupDiagnostic | Exercise the human diagnostic of both startup owners and the daemon log mirror. Use TestTheRefusalReachesTheLogAndNotOnlyStderr’s pinned backend and ring assertions to distinguish the interactive fix from the later `startup failed` record. Check stage, cause, registered code and a single classified bus error. For standalone web check the event, human fix and generic-web-error control. Both startup owners exit 1. No assertion relies on the last byte of combined stderr. |
| TestBuiltinPeerGuardChecksEffectiveSelector | Direct, nil, empty, typed-name, differently cased, optional literal selector, inherited and unflagged cases. Include an anonymous direct registration, a retry of the refused name, and a held name with an invalid incoming registration. |
| TestBuiltinPeerGuardChecksEachAlias | Use the supplied-regs alias loader with two paths for one owner, first both good then one modeled without selector. Assert offender and owner for both alias orders, positive alias availability and preserved held-wire errors. |
| TestLinkedPeerGuardPaths | In an external-package server test importing the composition root under ze_bgp, iterate actual RPCs, WireMethodToPaths, PathToArgDefs and served commands. Exercise all current guarded paths with other required arguments supplied, using inert handlers for negative dispatch examples to prevent side effects. Include a direct and cross-module inherited path as sentinels and a selector-bearing unflagged read. Keep the full coverage of existing inherited/positional tests, specific-fault tests and an explicit out-of-band guard control. Include a BGP-disabled startup check with its linked model. |
| plugin_restart_dispatch_test.go and test/plugin/plugin-restart-external-running.ci | Preserve the dispatcher checks. Extend the existing SSH scenario to observe generation 1 after the bare refusal, generation 2 after positional restart, and generation 3 after keyword restart. Keep the exact existing data and doctor assertions. |
| Benchmark and audit controls | Give the existing benchmark setup and TestLoadersCarryTheDeclaredAuditAction both the YANG wire map and the argument definitions from the same resolved schema. Run all five affected benchmarks once and the audit-action test under the feature tags linking BGP. |
| Docs and generator checks | Inspect the point, the rendered directive and both architectural instructions for the correct direction. Run the render, condensed and metadata checks and verify no unrelated generated hunk gets attributed to this change. |

There are no numeric boundaries or protocol changes. AC-1 and AC-5 concern model shapes; the nil, empty, differently named and correctly named controls cover their boundaries. Run scoped server package tests, the tagged census and the plugin functional suite from the main checkout.

## Files to Modify

- `cmd/ze/hub/main.go` — keep logStartupFailure at fatal startup. For this classified failure include the existing internal-defect code in the mirror and produce the matching report event without changing other startup failures.
- `cmd/ze/hub/startup_gate_test.go` — pair the human diagnostic with the coded startup log ring/backend check.
- `cmd/ze/hub/service_web.go` — recognize only this classified builtin refusal and print its recovery intact; emit its coded report event; other constructor errors retain the existing web wrapper.
- `cmd/ze/hub/web_only_owner_test.go` — exercise the specific startup refusal and an ordinary web construction failure, and cover daemon startup formatting.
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
| Environment, doctor check/code, metrics, BGP family registration | Use the existing doctor-internal-defect code for the daemon’s structured log and the startup report event. No new health check, code, host dependency, metric or protocol family. The named restart remains the existing recovery for plugins. |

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
3. Both startup owners identify a broken builtin and exit 1. For the historical example the daemon’s first line starts `error: create plugin server: builtin commands:` and standalone web’s starts `error: The web interface could not prepare its commands:`. Each includes `request plugin restart` and `ze-plugin:system-plugin-restart`. The explanation tells the command maintainer to remove RequiresSelector for a typed target or declare/inherit the selector leaf for a peer target. Each human diagnostic ends with this exact line: `fix: Contact your Ze maintainer for a corrected build.` An operator cannot repair a linked Go/YANG mismatch by changing configuration. The daemon also logs the full failure with its stage and doctor-internal-defect code for the supervisor or appliance console. On a terminal using stderr for logs this record follows the interactive explanation. Both startup owners raise the corresponding error event. Standalone web presents its usual `fix: ze show doctor` only for other constructor failures.
4. A BGP command can get its peer from an enclosing command group, even when two modules provide the group and command. If one of two future spellings loses that leaf, startup identifies just that spelling as the cause.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Check RegisterRPCs during init | The wire owner and flag are present there, but the final model and per-alias inherited leaves do not exist yet. The 23 inherited cases show the consequence of checking local declarations. |
| Check only the real tree in a test and leave startup unchanged | The census protects linked fixtures, but another composition or alias could still publish a broken command. Admission covers every caller when it actually registers the path. |
| Infer a peer from the first mandatory argument or relax Dispatch | That would turn a plugin name or route prefix into a peer and could act on the wrong target. The existing binder and typed mandatory leaf already handle legitimate names. |

### Documents departed from

- `docs/architecture/cli/command-verbs.md`, “Action verbs and their selector” and “Adding a command”. The general instructions currently prescribe both declarations to every one-member action. Narrow those instructions to commands that require the peer guard and describe the typed mandatory alternative already documented on the same page.
- `ai/rules/cli.md`, “CLI Grammar: Keywords Before Values”. The existing rule point extends both declarations to set actions in general. Keep the explicit-everything rule and its single documented exception, and distinguish peer targeting from typed member arguments in its implementation guidance.

- `docs/architecture/cli/error-surface.md`, “The operator error”, and `ai/rules/user-facing-errors.md`, “Directives”. Both require an exact executable fix on the last line. For this registration error alone, give the concrete distribution-independent recovery instead: `fix: Contact your Ze maintainer for a corrected build.` The build’s maintainer can correct the flag or model and ship it. An install command depends on how this installation received its build. The error still has a problem, its impact and one actionable final line per human diagnostic; the daemon also emits its separate coded log mirror. No new general exemption is proposed.

### Choices for Thomas

For a binary that cannot start because a linked command is broken, approve telling the operator to contact their Ze maintainer for a corrected build. That instruction replaces an executable final command for this one defect on both startup surfaces.

Approve catching the broken registration at startup, checking each alias against its own model, and correcting the two general instructions and the CLI rule to match the existing named-member behavior. No new CLI spelling, pipe meaning, or exception to explicit all is proposed.

## Implementation Steps

1. **Wiring.** Reproduce the historical mismatch using the real constructor and public loader. Record baseline acceptance. Write the isolated alias, retry and valid shape controls.
2. **Registration.** Use the existing selector lookup on the candidate command after collision detection and before publication. Classify the specific registration error so the web caller can preserve its three-part message. Verify propagation, both human diagnostics, the independent typed daemon log (including its code and full cause), the matching report-bus event, exit status and the unrelated web-failure control. Fix nil-schema test/benchmark setups, adding no production exception. Run the linked-model census and existing dispatch controls.
3. **Named restart.** Extend the current SSH fixture and observe the generation before and after each attempted restart. Run the plugin suite with the new and old assertions.
4. **Authoring.** Correct the owning rule point and both places on the verb page. Regenerate and verify the rule views, update the owned journal row at closure and document the malformed-build diagnostic.

### Critical Review Checklist

| Check | Verification |
|-------|--------------|
| Admission | Verified by TestBuiltinPeerGuardChecksEffectiveSelector, TestBuiltinPeerGuardChecksEachAlias and TestBuiltinStartupRefusesUnmodeledPeerGuard in the final tagged job. |
| Dispatch | The linked-model proof passed with all 28 current peer paths. The live SSH fixture passed with both named restart forms and its missing-name control. TestDispatchTerminalNounSelectorNamesTheRealFault preserves specific argument fault diagnostics. |

### Deliverables Checklist

| Deliverable | Verification |
|-------------|--------------|
| Builtin admission plus fixtures | The final tagged job passed both registration routes, both startup reporters, the 28-path BGP census and five benchmarks. TestBuiltinStartupAcceptsLinkedModelWithoutBGP passed in the ze_core run. |
| Named restart and operator guidance | The case passed 80 stress invocations and its promoted run in the plugin suite. The CLI directive and the operator-error rule rendered freshly; command-verbs.md and error-surface.md were independently reviewed. |

### Security Review Checklist

| Check | Evidence owed |
|-------|---------------|
| Scope of guard | Verified at 7b5c7b5867 by TestBuiltinPeerGuardChecksEffectiveSelector, TestBuiltinPeerGuardChecksEachAlias and TestLinkedPeerGuardPaths. Omitted targets do not run or reserve malformed commands. TestMissingPeerFixMasksInlineCredentials checks diagnostic masking. |
| Correct target | Verified by the SSH fixture’s generations 1, 2 and 3. The real process remains after the bare refusal and is replaced once per accepted name. The rule retains its explicit-all boundary. |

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

## Implementation Summary

### What Was Implemented

The registration and startup repair landed in 7b5c7b5867. Dispatcher.RegisterWithOptions rejects the missing leaf before publishing a command. Its typed error reaches both startup owners. The first targeted run passed the AC-1 cases and both startup reporters, then exposed the missing withdrawal ID in AC-2. The final tagged run passed all specified cases and five one-iteration benchmarks (selector3-targets-and-benchmarks.log, exit 0 in 244.0s, detail in job-selector-targets-and-benchmarks-76784f72.log). The named restart fixture passed 80 times under load and is now in the live plugin suite. Commits 8bd8810d68 and ab5825d69d corrected the authoring and recovery guidance. Verification log names below are under `tmp/session/2026-11-27-223303/scratch/`.

### Bugs Found/Fixed

- The new negative cases originally admitted missing, empty, differently cased and typed-name argument definitions for a flagged command. The baseline output includes `--- FAIL: TestBuiltinPeerGuardChecksEffectiveSelector/nil` and failures for the other shapes.
- The linked BGP census identified a suggested withdrawal that dropped the supplied route ID. Its fix must retain the ID when inserting the missing peer. The producer repair in 7b5c7b5867 passed the complete linked-census withdrawal case and targeted inline-value and credential diagnostics.
- Review found that a second restart could clear a stopped warning from the first. The draft checks the health reports after each replacement.

### Documentation Updates

The rule point and the rendered CLI directive now distinguish guarded peers from mandatory member arguments. The verb page corrects its declaration table and author checklist, documents the startup refusal and gives the withdrawal fix with its supplied ID. The operator-error page and corresponding source directive state the approved recovery for this build defect. Commit ab5825d69d records the final source directive, rendered rule, verb example and startup-error page. The source-anchor check in selector3-doc-check-all.log passed all 6,317 paths across 931 packages; rule rendering, round trip, metadata and digest passed. The command returned 1 and reported 17 published catalog differences: the wiki catalog and the generated references for `show bgp peer rib`, `show bgp rib`, `show bgp rib best` and `show bgp rib protocol`. It also reported a stale local discovery index. The subsequent native index update added both new selector-model test files to ai/DOCS-TO-CODE.md. The two local index files are ignored generated artifacts. The opening and closing global citation reports both identify one dangling self-reference in the unrelated login-identity spec; a whole-tree search found no citing file for this spec outside itself.

### Deviations from Plan

The BGP census exposed the withdrawal-ID diagnostic while exercising AC-2. Its existing command syntax stays the same; the operator must be able to apply the suggested fix without losing a correctly supplied argument. No acceptance criterion has been removed.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| Approach | The extended SSH test initially read the health reports only after the second successful restart. | The next restart may clear a stopped warning from the first. | Independent review of the running-plugin fixture and its cleanup. | Read both errors and warnings after generation 2 and again after generation 3. |

## Implementation Audit

### Requirements from Task

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Refuse an unusable flag on any modeled builtin path. | Verified | command.go: RegisterWithOptions; command_test.go: TestBuiltinStartupRefusesUnmodeledPeerGuard | Both loaders propagate the typed cause; the direct and alias tests cover before-publication behavior and corrected retries. |
| Preserve valid peer commands and model-aware suggested fixes. | Verified for the linked BGP set | builtin_selector_model_test.go: TestLinkedPeerGuardPaths; arg_faults.go: writeMissingSelectorHead | The 28 original guarded paths accept the suggested command with its peer supplied. The repaired withdrawal retains its ID; the inline credential control confirms redaction. The ze_core run of TestBuiltinStartupAcceptsLinkedModelWithoutBGP passed (job-selector-no-bgp-f1a44fe2.log). |
| Name the affected build and recovery in both startup modes, retaining the daemon mirror. | Verified | main.go: logStartupFailure and reportBuiltinPeerGuardFailure; service_web.go: runWebOnly | The targeted hub tests passed on both surfaces; the generic web-failure control keeps its separate fix. |
| Keep restart operable by name and correct the authoring rule. | Verified on the named fixture | plugin-restart-external-running.ci, command-verbs.md, CLI and operator-error rule points | The draft passed all 80 repetitions under load. The promoted case passed in the full plugin run (case 1002, 8.4s). |

### Acceptance Criteria

| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Verified | TestBuiltinPeerGuardChecksEffectiveSelector, TestBuiltinStartupRefusesUnmodeledPeerGuard, TestBuiltinPeerGuardStartupDiagnostic, TestWebOnlyBuiltinPeerGuardStartupDiagnostic | Final tagged job passed the valid and refused shapes, both startup reporters, unknown-owner handling and typed cause. |
| AC-2 | Verified in BGP-enabled and BGP-free compositions | TestLinkedPeerGuardPaths, TestMissingPeerFixPreservesInlineValues, TestMissingPeerFixMasksInlineCredentials, TestDispatchTerminalNounSelectorNamesTheRealFault | The 28 BGP paths retain their valid targets, all five setup benchmarks ran once, and TestLoadersCarryTheDeclaredAuditAction passed. |
| AC-3 | Named end-to-end scenario passed 80/80; promoted | plugin-restart-external-running | Generation 1 serves after bare refusal, generation 2 after positional restart and generation 3 after keyword restart. Steps 7–8 and 11–12 check health after each success. Case 1002 passed in the full plugin run (8.4s). |
| AC-4 | Verified | 8bd8810d68, ab5825d69d; selector3-final-render.log, selector3-final-condensed.log, selector3-final-metadata.log | The author checklist, owning pages, source directives and rendered CLI and operator-error rules agree; existing explicit-all exception preserved. |
| AC-5 | Verified | TestBuiltinPeerGuardChecksEachAlias, TestBuiltinPeerGuardChecksEffectiveSelector | Both mixed-alias orders, retained held paths, retry after refusal and the wire-collision control pass. |

### Tests from TDD Plan

| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Registration shapes, alias orders and normal startup | PASS | server/command_test.go | The prefixed baseline log showed the malformed entries being admitted. Final tagged job passed all three tests. |
| Linked BGP model and suggested fixes | PASS | server/builtin_selector_model_test.go, server/command_test.go and server/dispatch_selector_fault_test.go | All 28 historical cases and the inline ID/credential controls passed. TestBuiltinStartupAcceptsLinkedModelWithoutBGP also passed under ze_core. |
| Human diagnostics and the daemon's coded mirror | PASS | hub/startup_gate_test.go, hub/web_only_owner_test.go | Both startup diagnostics passed, including the ordinary web construction failure. |
| Benchmarks and audit setup | PASS | server/benchmark_test.go, benchmark_support_test.go and command_audit_test.go | BenchmarkDispatch, BenchmarkDispatchLookup, BenchmarkPluginStartup, BenchmarkConnect and BenchmarkMemoryPerConnection all executed one iteration, and TestLoadersCarryTheDeclaredAuditAction passed. |
| External plugin restart | PASS, 80/80; promoted | test/plugin/plugin-restart-external-running.ci | The functional draft passed 1/1 in 6.0s. The stress log shows 80 successful invocations with four workers and two burners. |
| Rule checks | PASS | CLI and operator-error source directives, rendered rules and both architecture pages | Native render and condensed checks were fresh. Metadata passed. |

### Files from Plan

| File | Status | Notes |
|------|--------|-------|
| internal/component/plugin/server/command.go, command_test.go, builtin_selector_model_test.go, builtin_selector_nobgp_test.go | Landed | 7b5c7b5867. Admission, direct/alias tests, BGP model, and BGP-free model. |
| internal/component/plugin/server/benchmark_support_test.go, benchmark_test.go, command_audit_test.go | Landed and exercised | 7b5c7b5867. One resolved model supplies the path map and argument definitions. |
| cmd/ze/hub/main.go, service_web.go, startup_gate_test.go, web_only_owner_test.go | Landed and exercised | 7b5c7b5867. Two distinct startup reporters. |
| internal/component/plugin/server/arg_faults.go | Landed and exercised | writeMissingSelectorHead uses bound arguments when restating the missing-peer fix. |
| test/plugin/plugin-restart-external-running.ci | Landed | 7b5c7b5867. Both named forms, bare, unknown and health observations. |
| CLI/operator-error point files and rendered directives; command-verbs.md and error-surface.md | Landed and reviewed | 8bd8810d68 and ab5825d69d. Source anchor finalized in 7b5c7b5867. |
| website/changes/fragments/requires-selector-needs-a-selector-leaf.md | Prepared and independently reviewed | Release fragment SHA-256 ebf2e4e81fbd009f241e381a447acd501e456e9460a1a66ea41f53dfc3d13247. |

### Broader package run

The full server and hub package run in `job-unit-pkg-b001ceb0.log` returned 1. The seven server failures appear below so the package result can be distinguished from the targeted #3 cases. The hub groups follow the server table.

| Failing server tests | Evidence and owning behavior |
|----------------------|------------------------------|
| TestDisseminationOwnerUsesSameInstance, TestDisseminationOwnerRequiresCompleteGrants, TestDisseminationValidationCompletesConfiguredInstance | The synthetic dissemination message declares no `direction` tag, but the fixture config uses it. `job-unit-pkg-10a7b02a.log` recorded the same failures before #3. The grant/validator work is recorded at f6710d6e5f. |
| TestDeclarationsConfigRefusedReadOnly | The unflagged declarations query returned done and the fixture could not find its helper-started marker (local_bridge_test.go). The same failure is present in the earlier full-package log. |
| TestDeclarationChangesNamesEachDifference | The test treats ReceiveUpdate alone as a process declaration change. externalDeclarationsEqual in reload_declarations.go omits the bus fields, as reload_declarations_bus_test.go requires (34f8c2b490). The earlier run did not reach this test. |
| TestJudgeDeclarationAgreesWithTheValidators | Stage-1 JudgeDeclaration expected an unserved-command refusal for the external acme-probe target. refuseUnservedCommandNodes depends on the published external schema rows (c370011e55). This is an external-plugin declaration check. The earlier run did not reach this test. |
| TestReloadRollbackOfLostRunningConfigReachesRestart | The expected message says Ze could not restart it. The transaction orchestrator deliberately reports an ErrRestartRefused as “ze refused to restart it” (5966274823). The earlier run did not reach this test. |

The same full-package log reports 37 hub test functions red. Source triage separated their failure points from the two targeted startup reporters that passed on the committed repair.

| Hub group | What failed |
|-----------|-------------|
| Configured plugin conformance | Eleven TestConfiguredPluginConformance cases received unknown command for `request plugin conformance name accepted`. Two have matching November 29 evidence in session 2026-11-29-103048 (job-unit-pkg-872fbfba.log and job-unit-pkg-4cfd1147.log). The remainder have current-run attribution only. |
| RADIUS and context propagation | The RADIUS accounting fixture timed out waiting for its first packet before it started the reload. Two request-context identity/dispatcher tests expected the original or nil context and received the timeout context produced by command_timeout.go (ebe5ba49ae). |
| Key paths, key permissions and MCP listener/TLS | Fourteen key tests, four RFC 9728 listener tests and the TLS portions of two MCP service tests report a group-writable fixture directory (mode 0775, observed umask 0002). The no-TLS subcase calls startMCPServer directly, bypassing the boot-time filterMgmtListener responsible for exposure policy. All 14 key-file tests passed on rerun under umask 022 (job-selector-final-hub-06bdee03.log). The listener and MCP results are from the original run. |
| SSH editor and surface parity | The two SSH PTY failures timed out waiting for config-set screen text or for storage shutdown (session_authz_test.go). No earlier runtime comparison was found for these or for the surface-parity results. The command-surface test successfully constructed NewServer, then reported 30 missing shell completions and two unserved thanks paths. The restart SSH fixture separately passed all 80 stress runs. |

The scoped two-package lint identified one finding on a changed line. In a startup test, iterating over a slice copied a 160-byte Issue. Commit 65643a6ac9 corrected the loop. Both startup tests passed on those bytes. The final hub lint run still reported the same 11 findings in each of its five build profiles, all in six files untouched by this spec (main_reload.go, its auth and managed test files, managed_owner.go, managed_server.go and session_editor.go). See `selector3-scoped-lint.log` and `selector3-final-lint-hub.log`.

### Broader functional run

The full plugin run exited 1 after 576 seconds within its 1,500-second budget. Of 1,441 cases, 1,261 passed, 147 skipped, 31 failed assertions and two timed out. The promoted plugin restart passed in 8.4 seconds. The detailed results and duration are in `selector3-full-plugin.log` and `selector3-plugin-cost.log`.

Earlier runs in the same checkout had already reported 25 of the 33 unsuccessful cases, including both editor-commit timeouts. Eight cases had passed previously. Two external CLI clients could not connect to SSH, one unguarded plugin completion missed its command text, one policy observer timed out draining plugin events, two route-server observers missed End-of-RIB, and MUP and NO_ADVERTISE failed their packet comparisons. Their reported failures concern those observations. None reported a selector registration refusal or failed a selector criterion.

### Audit Summary

All five acceptance criteria have passing scoped evidence. The tagged run exercised all 28 linked BGP commands and both startup reporters. The BGP-free startup passed in 47.5s (job-selector-no-bgp-f1a44fe2.log). The named restart passed 80 end-to-end repetitions and the full plugin run’s live case. The aggregate package and functional failures are recorded above. The independent four-round review is clean at the final test-only lint revision, 65643a6ac9. Both startup tests passed again on those bytes (job-selector-final-hub-06bdee03.log). No whole-tree verification was run.

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Refuse malformations while preserving valid commands. | Scoped tests, positive controls and pre-fix comparison | Pre-fix bootstrap admitted a nil argument list with the flag. The tagged server/command cases and TestLinkedPeerGuardPaths subsequently passed (selector3-targets-and-benchmarks.log). The separate ze_core startup passed (job-selector-no-bgp-f1a44fe2.log). |
| Identify an unusable build in both startup modes. | Startup test and structured log/report capture | TestBuiltinPeerGuardStartupDiagnostic and TestWebOnlyBuiltinPeerGuardStartupDiagnostic passed with the classified signal, ordinary web control and the daemon log mirror. |
| Preserve the named operation and correct author guidance. | Live SSH process observations and anchored document changes | Commits 8bd8810d68 and ab5825d69d document the two target shapes and recovery. The draft passed 80/80. The promoted fixture passed in the full plugin run (8.4s). The local discovery index now covers both added Go tests. |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None within the approved scope. | All five acceptance criteria passed their scoped checks. The package, functional, document and lint checks retain the independent failures described in this audit. | None. |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | tmp/review/requires-selector-needs-a-selector-leaf-fa2c3a81-8a07-4c39-9832-7480e28ed4a1.md |
| `./le spec review check` | CLEAN. The native check verified 13 executable/source/test files and their hashes. All 17 reviewed blob contents and modes, including the four departed pages, matched 65643a6ac9 with zero working-copy discrepancies. |
| Rounds | 4. The final round checked the test-only lint correction. The independent review found no outstanding issue. |
| Reviewer lenses used | selector_review examined registration and security, both startup diagnostics, test behavior, and the corresponding documentation in the product revision. The release fragment was reviewed separately. |

### Findings fixed

| Finding | Fix | Verified by |
|---------|-----|-------------|
| A missing-peer fix could drop an already-bound route ID. Preserving inline arguments also needed to account for quoted values and sensitive data. | Reconstruct the suggested command from the bound arguments, quote their values and mask sensitive leaves and anchors when printing it. | TestLinkedPeerGuardPaths/send_bgp_withdraw_id, TestMissingPeerFixPreservesInlineValues and TestMissingPeerFixMasksInlineCredentials passed in the final tagged run. |
| The author checklist still said that every action takes a positional selector before the action word. | State where the action must name its target and let its model define the placement and spelling. | The reviewed command-verbs.md checklist and the positional and keyword calls in the promoted fixture. |
| The startup test copied a 160-byte Issue on each iteration. | Read the slice element by index in 65643a6ac9. | Both hub startup tests passed again in job-selector-final-hub-06bdee03.log. The reviewer checked the final test blob in round 4. |
| A second restart could mask an erroneous stopped warning from the first. | Keep the original generation-2 health checks before the keyword restart and run both checks again after generation 3. | Live fixture steps 7–8 and 11–12; 80 successful draft invocations (selector3-functional-stress.log). |

## Pre-Commit Verification

### Files Exist (ls)

| File | Exists | Evidence |
|------|--------|----------|
| internal/component/plugin/server/builtin_selector_model_test.go | Yes | ls -l: 6,203 bytes. TestLinkedPeerGuardPaths is defined in the added file at 7b5c7b5867. |
| internal/component/plugin/server/builtin_selector_nobgp_test.go | Yes | ls -l: 957 bytes. The BGP-free companion at 7b5c7b5867 defines TestBuiltinStartupAcceptsLinkedModelWithoutBGP and checks the linked schema before starting the server. |
| website/changes/fragments/requires-selector-needs-a-selector-leaf.md | Yes | ls -l: 590 bytes. The fragment names this spec stem, CLI, and cli-commands. |
| test/plugin/plugin-restart-external-running.ci | Yes | ls -l: 8,043 bytes. The promoted file contains the bare refusal at step 3, positional restart at step 5 and keyword restart at step 9. |

### AC Verified (grep/test)

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Invalid registrations fail before publication; both frontends report the defect. | Baseline red retained. The targeted run passed the admission and both startup reporter cases (selector3-red-all.log, selector3-green-targets.log). |
| AC-2 | Correctly linked and dispatchable peer commands survive. | TestLinkedPeerGuardPaths exercised the actual 28-member model, and the five setup benchmarks all ran. The separate ze_core startup passed (job-selector-no-bgp-f1a44fe2.log). |
| AC-3 | Only named restarts replace the target. | selector3-functional-draft.log: “pass  1/1  100.0%  6.0s”. selector3-functional-stress.log: “not reproduced in 80 invocation(s) under load”. Promoted fixture passed on its live run (PASS 1002 plugin-restart-external-running, 8.4s). |
| AC-4 | Rules, architecture and recovery guidance match the implementation. | Commits 8bd8810d68 and ab5825d69d; all 35 rules rendered and round-tripped and all 6,317 source anchors passed. |
| AC-5 | Wire and alias conflicts retain their identity and precedence. | Final tagged job: PASS TestBuiltinPeerGuardChecksEachAlias and TestBuiltinPeerGuardChecksEffectiveSelector. |

### Wiring Verified (end-to-end)

| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| NewServer and public LoadBuiltins | Go fixture that reintroduces the historical malformed linked registration | PASS TestBuiltinStartupRefusesUnmodeledPeerGuard (3.48s). |
| Daemon and standalone web startup | Real startup-owner tests (Go) | PASS TestBuiltinPeerGuardStartupDiagnostic and TestWebOnlyBuiltinPeerGuardStartupDiagnostic in the tagged job. |
| SSH restart and real process replacement | test/plugin/plugin-restart-external-running.ci | Promoted file read: steps 3–4 retain generation 1, 5–8 observe generation 2 and its health, 9–12 observe generation 3 and its health, and 13 retains the unknown-name refusal. Case 1002 passed in the full plugin run (8.4s). |

### Assumptions Resolved

| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | Confirmed | TestLinkedPeerGuardPaths exercised NewServer’s fully resolved model for the original direct and inherited command paths. |
| A-2 | Confirmed | All 28 guarded paths in the BGP-enabled model have the required leaf. The direct control distinguishes out-of-band peer context from mandatory input validation. |
| A-3 | Confirmed | TestBuiltinStartupAcceptsLinkedModelWithoutBGP passed with ze_core. Its control established that the BGP peer-delete path was absent, then NewServer successfully constructed the smaller registry. |

### Documentation Verified

| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Action rule and author checklist | command.go, RegisterWithOptions and Dispatch; incomplete.go, selectorDef; argbind.go, ValidateArgs | Authoring commits 8bd8810d68 and ab5825d69d; all rule and source-anchor checks passed. |
| Startup recovery and log delivery | hub/main.go, runYANGConfig and logStartupFailure; hub/service_web.go, runWebOnly; opererr.go, Error.Error | Commit ab5825d69d records the approved single-defect recovery on both pages; both hub reporter tests passed in selector3-green-targets.log. |
| Valid supplied withdrawal ID in the proposed fix | TestLinkedPeerGuardPaths, withdraw-id row; YANG command send bgp withdraw id | PASS TestLinkedPeerGuardPaths/send_bgp_withdraw_id and TestMissingPeerFixPreservesInlineValues; command-verbs.md anchors the ID-preserving suggested line to arg_faults.go. |
| User guide, protocol and inventory | CLI guide already documents both restart name spellings; no new command, schema or protocol field | Checked the 7b5c7b5867 footprint: there are no YANG, wire, SDK, inventory or public grammar changes. |
