# Spec: RPC invocation and reply honor mandatory, default, must and when on input and output

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Required correctness of shipped configuration, routing or forwarding behavior; existing partial implementations and remaining proof are retained. A plugin request that leaves out a mandatory field is read as zero instead of being refused, every declared rpc default is restated by hand in Go with nothing comparing the two, and no `must` an rpc declares is evaluated. |
| Scope | config |
| RFC gaps | RFC7950-7.14.2-1, RFC7950-7.14.3-1, RFC7950-8.1-1, RFC7950-7.5.3-1 |
| Depends | `plan/release/fixes/spec-config-yang-when-unique-choice.md`: its D-1 compiles every `when` and `must` at schema link, and its D-2 evaluator answers them. Phases 1 to 4 below need neither; phase 5 needs both. |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

RFC 7950 Sections 7.14.2 and 7.14.3 bind every `rpc` a YANG module declares. A mandatory leaf of the input tree is present in the invocation, and a mandatory leaf of the output tree is present in the reply. A leaf or leaf-list that declares a default is treated as present with that value when the invocation or the reply leaves it out, in the cases Sections 7.6.1 and 7.7.2 name. A node whose `when` is false is not present. Section 8.1 adds that a `must` defined on rpc input is true in the invocation, and one defined on rpc output is true in the reply.

Ze declares rpcs for three routes, and each has its own server and client.

| Route | Declared in | Server | Client | Form on the wire |
|-------|-------------|--------|--------|------------------|
| Command | the `-cmd` modules and the `-api` modules they point at with `ze:rpc` | the daemon dispatcher, or the caller's own process for a local-data command | the CLI, SSH, the web, REST, gRPC and MCP | a command line, judged by `command.ValidateArgs` |
| Engine operation | `ze-plugin-engine`, and the owner modules that carry a `ze:method` (`ze-bgp-api` `source-lease`, `ze-sysrib-api`, `ze-iface-owned-api`, `ze-firewall-api`) | the engine | a plugin, through `pkg/plugin/sdk` or its own code in any language | one JSON object of params, one JSON result |
| Callback | `ze-plugin-callback` | a plugin | the engine | one JSON object of params, one JSON result |

What is wrong today, at the producer:

1. **A missing mandatory field of an engine operation is read as zero.** `DecodeEngineOperationInput` refuses an unknown field and trailing JSON, and decodes with `encoding/json`, which leaves an absent field at the Go zero value. `source-lease` declares `peer-owner` as a mandatory `uint64` with no range, so a request without it is decoded with owner 0. Only the routing-view codec checks presence, by hand (`docs/plugin-development/protocol.md`, "Requests require every mandatory field even when its value is zero").
2. **Every rpc default is declared twice.** `ze-plugin-engine` declares defaults that are not the Go zero (`nlri` true and `on-error` reject in a filter entry, `encoding` hex, `peer-selector` `*`, `format` parsed), and their descriptions restate the hand rule ("An absent value is read as true", "An empty value is read as *"). Three command leaves declare a default (`spare` 0, `format` set, `part` full) that `command.ArgDef` does not carry, so `ValidatedArgs.Value` answers "not found" and each handler holds its own literal (`parseOutputForm` returns `formSet`). Nothing compares the two declarations.
3. **A reply is never judged.** Nothing checks that the result of an engine operation, or the result a plugin answers to a callback, holds the mandatory leaves its output tree declares, and nothing gives the engine an output default a plugin left out.
4. **No `must` of an rpc is evaluated.** `ze-plugin-engine` declares 26 and `ze-sysrib-api` 3 (`update-route` alone ties `destination-owner`, `destination-session`, `peer-marker`, `marker-family` and `command` together with them). Each owner restates in Go the ones it enforces.
5. **A `when` in an operation tree would be ignored.** No shipped rpc declares one. A module that did would be accepted, and the node would be read whatever the condition says.

What already holds, and stays: a command line that leaves out a mandatory argument is refused by `command.ValidateArgs` on every route, before the handler runs, naming each missing leaf.

The fix makes the YANG declaration the one source on every route. The command binder gives an absent argument its declared default. One operation contract, derived from the linked model, judges the JSON that crosses each process-protocol boundary into the engine: it refuses a missing mandatory leaf, fills the defaults in use, and evaluates each `when` and `must` with the evaluator `spec-config-yang-when-unique-choice` builds. What Ze itself sends is proven complete by tests that use the same contract.

Out of scope, owned elsewhere: `when`, `must`, `unique` and choice on configuration data, and the compiling of every expression at schema link (`plan/release/fixes/spec-config-yang-when-unique-choice.md`); a command whose leaves sit on the rpc input alone (`plan/release/fixes/spec-declared-commands-without-leaves.md`); the same leaf declared on the container and on the rpc input (`plan/release/fixes/spec-yang-command-arguments-by-leaf-name.md`); defaults of configuration data (`plan/release/fixes/spec-yang-defaults-applied-once.md`).

## Required Reading

- [ ] `ai/doors/system.md` - the outside parties of every change
  → Constraint: a third-party plugin in any language relies on the process protocol; a refusal added at its boundary is a contract change made on purpose, with its page.
  → Constraint: DirectBridge is an in-process optimization of the same protocol, so the JSON-shaped direct path is judged like the socket path.
- [ ] `ai/doors/plugin-infra.md` - the engine-operation registry and the SDK
  → Constraint: "One engine-op entry per RPC": the JSON path, the direct path and the typed bridge all derive from one entry, so the judgment hangs on that entry and no second path is added.
  → Constraint: a field name in `pkg/plugin/rpc` is wire; no JSON name changes here.
- [ ] `ai/doors/commands-cli.md` - the command model
  → Constraint: the command model holds no knowledge of one owner; the default reaches `ArgDef` as data from the YANG package.
  → Constraint: "The validator speaks before the handler": a default the binder supplies is judged by the same value validator as a typed value.
- [ ] `ai/doors/config-yang.md` - the linked model and its modules
  → Constraint: the schema is spread across components; the contract is derived from the linked model, never from a list of modules.
- [ ] `docs/architecture/api/commands.md`, "ArgDefs are extracted from YANG"
  → Decision: `argDefFor` reads the leaf's type and `mandatory`; `ArgOptions` is the one carrier of what every argument kind shares, so the default travels there.
- [ ] `docs/plugin-development/protocol.md`, routing-view requests
  → Constraint: a JSON `null` in a mandatory field counts as absent.
- [ ] `plan/release/fixes/spec-config-yang-when-unique-choice.md`, D-1, D-2, D-4, D-5
  → Decision: the link compiles every `when` and `must`, rpc ones included, in one language and refuses a module outside it; D-5 hands their evaluation on rpc input to this spec with the compiled expression and the evaluator.
  → Constraint: one evaluator. This spec calls it over an operation instance and writes no second one.
- [ ] `standards/rfc/short/rfc7950.md`, rows RFC7950-7.14.2-1 and RFC7950-7.14.3-1
  → Constraint: both rows are `{gap}` naming this spec; RFC7950-7.6.1-1 to 7.6.1-3 give the cases in which a default is in use.

## Current Behavior

**Source files read:**
- [ ] `internal/component/command/argbind.go` - `ValidateArgs` counts the mandatory definitions no token filled and refuses the call with one `MissingArgumentError` per missing leaf. `ValidatedArgs.Value` answers a typed value only; an absent leaf is "not found".
- [ ] `internal/component/command/argdef.go` - `ArgOptions` carries `Mandatory`, the help texts, the type name and the placement extensions. It has no default.
- [ ] `internal/component/config/yang/command.go` - `argDefFor` fills `ArgOptions` from the linked leaf and does not read `Defaults`.
- [ ] `internal/component/config/yang/rpc.go` - `operationLeaves` records `Mandatory` on the top-level leaves of an rpc side for help, the schema listing and the catalog. Its comment leaves structural children "to callers that consume the full linked operation schema". No reader of `RPCMeta.Input` or `RPCMeta.Output` runs on an invocation path.
- [ ] `internal/component/command/grammar/checker.go` - reads `Mandatory` as a grammar lint of the command tree, not at invocation.
- [ ] `internal/component/config/yang/validator_mandatory.go` - `requireMandatoryChildren` applies the RFC 7950 Section 7.6.5 ancestor rule to a `map[string]any` of configuration data: a mandatory node is owed when its closest ancestor that is not a non-presence container exists, and a case owes its nodes only when one of them is present.
- [ ] `internal/component/config/yang_schema.go` - `schemaLeafDefaults` answers a leaf's own defaults, else its type's default, for the configuration schema.
- [ ] `internal/component/plugin/server/engine_op_decode.go` - `DecodeEngineOperationInput` decodes strictly for unknown fields and trailing JSON; an absent field is left at zero.
- [ ] `internal/component/plugin/server/dispatch_registry.go` - `serveEngineOpJSONRequest` and `serveEngineOpDirect` hand the raw params to the operation's handler after `gateEngineOp`, and marshal its result.
- [ ] `internal/component/plugin/server/bus_op_gate.go` - `ValidateAllEngineOps` walks every engine operation and refuses one with no bus declaration.
- [ ] `internal/component/plugin/ipc/rpc.go` - `PluginConn.CallRPC` sends a callback and returns the plugin's raw JSON result to a typed sender, which decodes it.
- [ ] `internal/component/config/storage/cli/data_rpc.go` - `parseDataBackupArgs` reads `spare` from the tokens and leaves it 0 when absent.
- [ ] `internal/component/config/cli/cmd_migrate.go` - `parseOutputForm` answers `formSet` when no `format` word is typed.
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang`, `internal/core/ipc/yang/ze-plugin-callback.yang`, `internal/component/bgp/yang/ze-bgp-api.yang` - the defaults, the mandatory leaves and the `must` statements the Task names.
- [ ] `internal/component/config/storage/yang/ze-data-cmd.yang`, `internal/plugins/config-cli/yang/ze-config-cli-cmd.yang`, `internal/plugins/config-storage/yang/ze-storage-cli-cmd.yang` - the three command leaves that declare a default.

**Measured at HEAD `2f0d41480d` (grep over the tracked `.yang` files, test plugins left out):** 152 `rpc` statements in the 22 `-api` modules, with no `default` and no `when` under them and 3 `must`, all in `ze-sysrib-api`; 27 rpcs in `ze-plugin-engine` with 43 `default` lines, 77 `mandatory true` lines and 26 `must` lines; 20 rpcs in `ze-plugin-callback` with 5 `default` lines and 115 `mandatory true` lines; no `when` in either. The counts are of lines, not of the linked tree: a grouping is counted once however often it is used. The census of AC-8 replaces them with figures from the linked model.

**Behavior to preserve:**
- The refusal of a command line that leaves out a mandatory argument, its text and its order among the faults of the line.
- `ValidatedArgs.Tokens` and `PositionalTokens` answer what was typed, and nothing else.
- A complete, valid request and a complete reply cross every boundary byte for byte as they do today.
- The typed and native slots of an engine operation and of a callback (`TypedWire`, `Native`, the typed bridge senders) carry Go values and are not judged: a Go value has no absent leaf.
- The routing-view codec in `pkg/plugin/rpc` keeps its own checks. It is the public decoder, and the typed path has no boundary in front of it.
- The strict decoding of `DecodeEngineOperationInput` (unknown field, trailing JSON, frame bound).
- An owner's own validation of a request. The boundary answers first; what a handler checks beyond the model stays.

**Behavior to change:**
- A JSON request to an engine operation that leaves out a mandatory input leaf is refused before the handler, naming the leaf.
- A JSON request that leaves out a defaulted input leaf reaches the handler with the declared value.
- A JSON request whose `must` is false, or that sends a node whose `when` is false, is refused before the handler.
- A callback result that leaves out a mandatory output leaf, or breaks a `must` of the output, fails the call, naming the plugin and the leaf; one that leaves out a defaulted output leaf reaches the engine's decoder with the declared value.
- A command line that leaves out a defaulted argument gives the handler the declared value through `ValidatedArgs.Value`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Command argument validation and binding | `internal/component/command/argbind.go` `ValidateArgs`, `ValidatedArgs.Value` | Judges a command line against the argument definitions on every route and refuses a missing mandatory leaf | Extends: after the mandatory check, a definition with a default and no typed value is bound to that default |
| Argument definitions from YANG | `internal/component/config/yang/command.go` `argDefFor`; `internal/component/command/argdef.go` `ArgOptions` and the per-kind constructors | Builds one validated definition per command leaf from its type and `mandatory` | Extends: `ArgOptions` gains the default, and the constructors judge it against the definition's own type |
| Effective default of a leaf | `internal/component/config/yang_schema.go` `schemaLeafDefaults` | Answers the leaf's defaults, else the type's default, for the configuration schema | Extends: the one reader serves the command argument and the operation contract too, from the YANG package both can reach; no second reading of `Defaults` is written |
| Mandatory ancestor rule | `internal/component/config/yang/validator_mandatory.go` `requireMandatoryChildren`, `requireMandatoryInPresentCases` | Applies RFC 7950 Section 7.6.5 to configuration data held as `map[string]any` | Extends: the same walk judges an operation instance; Section 7.14.2 names the same cases |
| Case in effect | `internal/component/config/yang` `CaseInEffect`, named by `plan/release/fixes/spec-yang-defaults-applied-once.md` | Decides which case of a choice holds data, for configuration defaults | Extends: decides whether a default under a case is in use in an operation instance |
| Compiled `when` and `must`, and their evaluator | `plan/release/fixes/spec-config-yang-when-unique-choice.md`, D-1 and D-2 (designed, not yet built) | Will compile every expression at link, rpc ones included, and evaluate them over the configuration tree | Extends: the contract hands the evaluator an operation instance as its tree. No second evaluator, and no second parse of an expression |
| RPC metadata | `internal/component/config/yang/rpc.go` `ExtractRPCs`, `operationLeaves` | Lists the top-level leaves of each rpc side for help and catalogs, keyed by wire method | Does not apply as the judge: it drops structural children. The contract is derived from the same linked rpc node, and keyed by the same wire method |
| Strict engine-operation decoding | `internal/component/plugin/server/engine_op_decode.go` `DecodeEngineOperationInput` | Refuses an unknown field, trailing JSON and an oversized frame | Does not apply as the judge: after decoding, an absent field cannot be told from zero. It stays, and runs on the completed params |
| Engine-operation validation at start | `internal/component/plugin/server/bus_op_gate.go` `ValidateAllEngineOps` | Refuses an engine operation with no bus declaration | Extends: also refuses an engine operation whose method no rpc declares, so no operation is served unjudged |
| Routing-view presence checks | `pkg/plugin/rpc/route_view_input_codec.go` | Refuses an absent or null mandatory field of the six routing-view requests | Does not apply: it is one owner's hand copy of the rule this spec derives. It stays for the typed path |
| Operator error shape | `internal/core/opererr` `New`, `Wrap` | Carries what, why and fix of a refusal | Extends: the boundary's refusals are built with it |

## Design documents

Ninety-one decision rows sit on the twenty pages derived for the subsystems below. Four say something about this change: the engine-operation declaration rule, lossless event delivery, the ExaBGP wrapper's UPDATE transport, and query-mode validation. The others decide subjects the change does not reach, and each row says in a few words why it stays clear.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Every message a user sees names the problem, why, and the exact fix**" | agrees | Each new refusal names the method, the leaf path, that nothing was applied, and the resend (AC-4, AC-6, AC-7, AC-14). |
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "DirectBridge is an in-process optimization of the same protocol, not a second" | agrees | The JSON-shaped direct path and the socket path are judged by the same contract at the same point; the typed slots carry Go values with no absent leaf (AC-4). |
| `ai/doors/plugin-infra.md` | Boundaries | the door of `internal/component/plugin` | "**One engine-op entry per RPC.**" | agrees | The contract is resolved from the operation's one entry and judged where that entry's handler is called; no second path is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/plugin/server` | "Every engine operation names the message it carries" | agrees | No operation is added. The start validation that enforces this row gains one more refusal of the same kind: an operation whose method no rpc declares (AC-8). |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/plugin/server` | "never drops events on queue overflow" | agrees | Event delivery is engine to plugin and is not judged at run time; nothing is dropped. A callback result that fails the judgment fails that call, as any callback error does. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/plugin/server` | "is dropped when it fails, and ze starts without it" | agrees | A plugin whose startup request is refused by the contract has failed its start, and what ze does then is this row's rule, unchanged. |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived for `internal/component/plugin/server` | "mints one internal, non-wire boolean grant" | agrees | No grant is touched and none is put on the wire. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/component/plugin` | "request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5" | agrees | The positional UPDATE batch is not a JSON params object and is not read by the contract; UPDATE delivery is engine to plugin, which run time does not judge, so no hot UPDATE passes through a generic decode. The wrapper's `ready` request is judged once, at Stage 5. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/component/plugin` | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/component/plugin` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No ExaBGP format is touched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/component/plugin` | "is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper is judged as any endpoint is, with no rule of its own. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived for `internal/component/plugin` | "skip the RIB, and the switch is on the bus, never on the BGP peer" | agrees | No RIB setting is touched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived for `internal/component/plugin` | "starts each declared external program in query mode" | agrees | Query mode still reads the declaration line; the declaration is judged by the same contract as a live Stage 1 request, so offline validation and start agree. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/command` | "The pipe wins" | agrees | A default is bound to an argument leaf after the line is partitioned; no pipe becomes an argument. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/command` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/command` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/command` | "renders its scalar key-value block above" | agrees | No renderer is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/command` | "are declared command-owned pipe operations" | agrees | No BGP peer view is touched. |
| `docs/architecture/api/commands.md` | Design decisions | derived for `internal/component/command` | "no `request interface` command" | agrees | No command is added. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived for `internal/component/command` | "accepts fixed keywords or operator-supplied values" | agrees | No token position changes: a default fills a leaf nobody typed and adds no word to the grammar. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived for `internal/component/command` | "are `bgp epe` and `bgp ls-export`" | agrees | No configuration path is touched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config/yang` | "use/store the hash of the yang we pre-compiled" | agrees | No YANG input changes; the contract is derived from the linked model the cache already holds. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config/yang` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added to Git. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived for `internal/component/config/yang` | "follow shell key conventions" | agrees | No key binding is touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "Repeated members of a leaf-list are values, not entries, and keep their own rule" | agrees | No configuration list or leaf-list is touched; an operation instance is not configuration. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | No printer is touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "A list the printer groups into one multi-entry block" | agrees | No printer is touched. |
| `docs/architecture/config/syntax.md` | Design decisions | derived for `internal/component/config` | "is not shown in the view under that context's path" | agrees | No validation hint is added to the editor. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The editor is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No configuration verdict changes. A refused plugin request is a protocol answer to that plugin, not a start refusal. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is superseded for the start" | agrees | The data-plane mismatch verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which services hold the boot is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "ze keeps only the management plane running" | agrees | What ze does when a mandatory plugin fails at boot is not touched; an incomplete startup request is one more way a plugin fails. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane gate is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "by one verdict that is the same at each" | agrees | The data-plane verdict is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "The VPP firewall verifier, not a YANG annotation" | agrees | No verifier and no annotation is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector value is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP policy is touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "exposed in two authoring forms" | agrees | Policy statements are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step moves behind an RPC, and `FilterInsertion` gains no field. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "use standard last-write-wins folding" | agrees | Next-hop folding is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Next-hop address support is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Route origination is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is published through one queryable implied-filter seam" | agrees | The implied display is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "reaches the peers without the reactor lock `r.mu`" | agrees | The reactor is not touched; the judgment takes no lock of its own on a request path. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "is reported for the affected peers" | agrees | Peer definition failures are not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Commit-time peer retry is not touched. |
| `docs/architecture/core-design.md` | Design decisions | derived for `internal/component/config` | "flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Route installation is not touched; the routing-view requests keep their codec and gain the boundary in front of it. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "it keeps the line intact and places an inline `# implied: ...` comment" | agrees | The `\| implied` display is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Everything on the bus is a participant named by its configuration path" | agrees | Bus participants are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "replaces the destinations its messages have by registration" | agrees | Destination lists are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "limits who may address a participant" | agrees | Admission runs before the judgment and is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The bus still enforces the lists, before the contract reads a request. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "compile into one filter per participant" | agrees | Filter compilation is not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | That display shows bus registrations. A command argument's default is not configuration and is not shown there. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | Listener TLS rules are not touched. |
| `docs/architecture/api/architecture.md` | Design decisions | derived for `internal/component/config` | "is controlled on the bus only, never on a BGP peer" | agrees | No RIB distribution setting is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Login form + session cookie" | agrees | No login surface is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Gate the JSON API under the same per-user authentication" | agrees | No API route is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "Enforce each authenticated user's RBAC profile" | agrees | Authorization runs on the command line as today; a default binds after it. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "is sent to the login page and returned to the page it asked for after login" | agrees | No redirect is touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "are both named `secret` on every surface" | agrees | No leaf is renamed. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Looking-glass transport is not touched. |
| `docs/architecture/web-interface.md` | Design decisions | derived for `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The API's transport rule is not touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "lives under /usr/local, as the Filesystem Hierarchy Standard says" | agrees | The install layout is not touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "The launcher runs the latest installed version" | agrees | The launcher is not touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "The systemd unit that ze install systemd writes runs the launcher" | agrees | The unit is not touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "Old versions are kept: installing a version removes no other" | agrees | Version removal is not touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "take the spelling the CLI grammar requires" | agrees | No command is spelled or added. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "There is no install.sh" | agrees | No release artifact is touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "Ze does not require root to run" | agrees | No privilege is needed by the judgment. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "A first-release version directory holds ze alone" | agrees | No version directory is touched. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived for `internal/component/plugin` | "emits the root-privileged kernel-module loading pre-step" | agrees | The service unit is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "uses the active saved filter records in an existing backup" | agrees | Restore is not touched. The backup command reads `spare` by name and writes the same artifact. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "stage the selected configuration with its filter inputs" | agrees | Restore staging is not touched. |
| `docs/architecture/storage-backends.md` | Design decisions | derived for `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched, and a backup arms nothing it did not arm before. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "installs it on the running listener at that reload" | agrees | Managed listener reload is not touched. |
| `docs/architecture/fleet-config.md` | Design decisions | derived for `internal/component/config` | "while it is offline, through the post-release fleet web surface" | agrees | Fleet device editing is not touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/plugin` | "checks only the kernel capabilities it actually requires" | agrees | The two functional tests need no kernel feature and no interop suite. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/plugin` | "End the historical 4.2 api-flow comparison" | agrees | No historical fixture is touched. |
| `docs/architecture/testing/interop.md` | Design decisions | derived for `test/plugin` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That repair is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "The looking glass may serve plain HTTP" | agrees | Listener protocol choice is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificate selection is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificate handling at start is not touched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived for `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | The API's transport is not touched. |
| `docs/architecture/route-selection.md` | Design decisions | derived for `internal/component/config` | "resolves next hops against directly connected networks" | agrees | Implied plugin loading is not touched, and the contract reads statements, never a plugin's name. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived for `internal/component/plugin` | "owes no order between different prefixes it sends together" | agrees | The order of what the RIB sends is not touched. |
| `docs/features/interfaces.md` | Design decisions | derived for `internal/component/plugin` | "claims every discovered device by default" | agrees | `ze init` is not touched. |
| `docs/features/interfaces.md` | Design decisions | derived for `internal/component/plugin` | "takes only an explicit answer" | agrees | `ze init --confirm` is not touched. |
| `docs/features/interfaces.md` | Design decisions | derived for `internal/component/plugin` | "or `MigrateInterface` RPC exists" | agrees | No interface RPC is added; the owned-device operations are judged as declared and gain no mutation. |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived for `internal/component/config` | "After the configured offline grace period from declaration" | agrees | Fleet alarms are not touched. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived for `internal/component/plugin` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Route refusal accounting is not touched. A request the boundary refuses never becomes a route. |

## Data Flow

### Entry Point
- A command line, from any surface, at `command.ValidateArgs`.
- A plugin's JSON request for an engine operation, at the socket reader and at the JSON-shaped direct path.
- A plugin's JSON result for a callback, at `PluginConn.CallRPC`.

### Transformation Path
1. Linked model → for each rpc, by wire method and side: the operation contract (the mandatory rule of each node, the defaults, the compiled `when` and `must`). Derived once per rpc on first use and kept.
2. Command line → `ValidateArgs` binds typed values, refuses a missing mandatory leaf, then binds each absent defaulted leaf → handler reads `Value`.
3. Engine-operation request → admission (`gateEngineOp`) → the contract refuses a missing mandatory leaf, fills defaults in use, evaluates `when` and `must` → owner handler → result → the contract judges the result → answer.
4. Callback → engine marshals typed params → plugin → raw result → the contract judges and completes it → typed sender decodes.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| YANG package → command model | `ArgOptions` carries the default as a string; the model stays free of YANG | No |
| YANG package → plugin server | the server asks the contract by wire method; `plugin/server` already imports the YANG package for the schema listing | No |
| Plugin server → `plugin/ipc` | the server hands each connection its reply judge; `ipc` holds no model | No |
| Plugin process → engine | JSON params in, JSON result out; a refusal is the protocol's existing error answer | No |
| Contract → expression evaluator | the operation instance is the whole tree the evaluator is given; a path that leaves it reaches nothing | No |

### Integration Points
- `ValidateArgs`: one more step after the mandatory check, for every route that already calls it.
- The two places that call an engine operation's handler with raw params.
- `PluginConn.CallRPC`, the one function most typed callback senders go through.
- `ValidateAllEngineOps`, run where it runs today.
- The compiled expressions and the evaluator of `spec-config-yang-when-unique-choice`.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Every registered engine operation has an rpc that declares its method | 66 distinct `ze:method` values in the tracked modules; the system door states every RPC carries a YANG registration; not compared one by one | AC-8: the validation names each operation with none. Each one found gets its rpc declared in this work | unvalidated |
| A-2 | The hand default in each owner decoder equals the YANG default | Read for `format` (`formSet`) and `spare` (zero); the others were not read | The census of phase 1 lists every default; AC-5 shows the handler the declared value, and a disagreement found is fixed to the YANG value and named in the commit | unvalidated |
| A-3 | The handler behind `part` of `show data encode` holds its own default | The leaf declares `default full`; the handler was not located by its wire method | Phase 2 finds it through the command registry | unvalidated |
| A-4 | No command rpc reaches a mandatory output leaf through a grouping | Direct `mandatory true` under an rpc output was found only in `ze-sysrib-api` and `source-lease`; `uses` was not expanded | The census of AC-8 lists every rpc side that holds a mandatory node, by route | unvalidated |
| A-5 | Every default on a side the plugin decodes (callback input, engine-operation output) is the zero of its type | The lines read are `false` and `0` | AC-10 | unvalidated |
| A-6 | The data shape `requireMandatoryChildren` walks fits a decoded JSON object (a list as an array of objects) | The walk reads `map[string]any`; its list handling was not read | Phase 1 unit tests over a list entry and a case; the walk is extended where the shapes differ, not copied | unvalidated |
| A-7 | Every `must` of a shipped rpc reads only nodes of its own operation instance | The lines read are relative (`../destination-owner`, `not(../peer-marker)`); `spec-config-yang-when-unique-choice` A-3 says all are inside its language | AC-14: a path that leaves the instance is refused when the contract is derived, naming the statement | unvalidated |
| A-8 | The evaluator can be handed a tree that is not the lowered configuration | Its D-2 walks "the lowered tree"; the interface it takes was not designed for a second caller | Phase 5 starts by reading the evaluator as built. If it takes only the configuration tree, the change to its input is made in that spec's code under this spec's AC, with no copy | unvalidated |
| R-1 | Judging adds a decode of the params on a hot operation (`update-route`, `emit-event`) | Both declare defaults and `must` | An rpc side with nothing to judge is not read at all; a request with nothing absent is handed on as the same bytes; AC-11 records a benchmark of the JSON entry before and after. A regression there is resolved by narrowing what is read, never by dropping the judgment | open |
| R-2 | A plugin in the tree relies on leaving out a mandatory field or on breaking a `must` | The routing-view pages say presence is required; other operations were silent | The functional plugin suites run in phases 3 and 5; each red is a plugin defect fixed at the sender | open |
| R-3 | A third-party plugin that sent incomplete requests is now refused | Intended: the value it got was zero, not its own | `docs/plugin-development/protocol.md` states the rule and the error text; Ze is pre-release and owes no compatibility to an older SDK | open |
| R-4 | Removing a hand default or a hand `must` breaks the native slot that shared the decoder | A native slot passes a Go value through the same evaluator | A hand rule is removed only where the judged JSON path made it unreachable; each one kept is named with the slot that needs it | open |
| R-5 | A reply the engine refuses to send hides the result from the plugin | A missing mandatory output leaf is a Ze defect | The error names the leaf and is logged at error level; the tests of AC-6 and the suites catch it before release | open |
| R-6 | A `must` in YANG is stricter than what its handler accepted, so a working request is refused | The 29 statements were written beside handlers that enforce them by hand, with nothing comparing the two | Phase 5 compares each statement with its handler before the evaluation is switched on. A disagreement is settled at the producer: the handler's rule is what plugins run against today, so the wrong side is found by reading both, and the fix is named in the commit | open |
| R-7 | Phase 5 waits on a spec that is not built | `spec-config-yang-when-unique-choice` is at design | Phases 1 to 4 land without it. Until phase 5, the contract refuses to derive a side that holds a `when`, and `must` stays as it is today | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `request data backup path <file>` typed with no `spare`, through the daemon dispatcher | → | `ValidateArgs` default binding → `handleDataBackup` reading `spare` by name | `TestDataBackupReadsDeclaredSpareDefault` |
| A plugin sends `ze-bgp:source-lease` with no `peer-owner` over the socket | → | engine-operation boundary → contract judgment | `test/plugin/engine-op-missing-mandatory-refused.ci` |
| A plugin sends `ze-plugin-engine:declare-capabilities` with no `encoding` | → | contract completion → the capability decoder | `TestEngineOpAppliesDeclaredInputDefault` |
| A plugin sends `ze-plugin-engine:update-route` with `destination-session` and no `destination-owner` | → | contract → shared evaluator | `TestEngineOpRefusesFalseMust` |
| The engine calls a callback and the plugin's result lacks a mandatory leaf | → | `PluginConn.CallRPC` → contract judgment | `TestCallbackReplyMissingMandatoryFailsTheCall` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A command line leaves out an argument whose leaf declares a default (`spare`, `format`, `part`) | `ValidatedArgs.Value` and `Keyed` answer the declared value as found, and the command behaves as when the value is typed. The three handlers hold no literal of their own default. Permitted survivors: a typed value always wins; `Tokens` and `PositionalTokens` still answer only what was typed; a `type empty` flag has no default |
| AC-2 | An argument definition is built with a default its own type refuses, or with a default on a mandatory leaf | The constructor refuses it with an error wrapping `ErrArgDef` (RFC 7950 Section 7.6.4). No survivor: a definition that cannot hold its default is a declaration defect |
| AC-3 | A shipped command is dispatched without one of its mandatory arguments | Refused before the handler, naming the leaf, as today; the test carries the RFC7950-7.14.2-1 tag. Permitted survivor: a command whose leaves sit on the rpc input alone, which `spec-declared-commands-without-leaves` moves onto the container |
| AC-4 | A JSON request for an engine operation, by socket or by the JSON-shaped direct path, leaves out a mandatory input leaf: at the top level, inside a list entry that is present, or as JSON `null` | Refused before the owner's handler with an operator error naming the method and the leaf path, that no part of the request was applied, and `ze schema methods` as where the input is listed. The same request with the leaf present is served as today. Permitted survivors: a mandatory leaf under an absent presence container, an absent list or a case with no node present is not owed (Section 7.6.5); the typed and native slots are not judged |
| AC-5 | A JSON request leaves out an input leaf or leaf-list that declares a default, where Section 7.6.1 puts the default in use | The handler is given params that hold the declared value: `encoding` hex, `nlri` true in each filter entry, `peer-selector` `*`. A request that names the leaf is handed on with its own value. Each hand default the completion made unreachable is removed. Permitted survivors: a default under an absent presence container, list or case not in effect is not filled; a hand default a native slot still needs, each named in the implementation audit |
| AC-6 | An engine operation's handler returns a result without a mandatory output leaf | The engine answers an error naming the method and the leaf, logs it as a defect, and sends no partial result. A complete result is sent unchanged. No survivor on the JSON path; the typed slots return Go values |
| AC-7 | A plugin's JSON result for a callback leaves out a mandatory output leaf, or a defaulted one | Mandatory: the call fails with an error naming the plugin, the method and the leaf, and the engine acts as it does for any failed callback. Defaulted: the typed sender decodes a result that holds the declared value. Permitted survivor: the typed bridge senders, which exchange Go values |
| AC-8 | The linked model and the registries at start, and in a test | A census derived from the linked model lists every rpc with its route and, per side, whether it holds a mandatory node, a default, a `must` or a `when`. `ValidateAllEngineOps` refuses an engine operation whose method no rpc declares. Until phase 5 lands, deriving the contract of a side that holds a `when` fails naming the module, the rpc and the node. Permitted survivor: an rpc of a test plugin module, which the census marks as such |
| AC-9 | Each callback request the engine sends as JSON | Holds every mandatory input leaf of its rpc and breaks none of its `must`, shown by a test that drives each sender against a recording peer and judges the captured params with the contract. The test fails for a callback rpc with a mandatory input leaf that no sender in it covers. Permitted survivor: none |
| AC-10 | A default declared on a side the plugin decodes: a callback's input, an engine operation's output | A test over the linked model shows each is the zero of its type, so the SDK's typed decode of an absent leaf is the declared value. A default that is not zero fails the test and names the leaf. No survivor |
| AC-11 | The JSON entry of `update-route` and of an operation with nothing to judge | The second is not read by the contract at all. A request with nothing absent reaches the handler as the same bytes. The benchmark of the first, before and after, is pasted in this spec |
| AC-12 | `standards/rfc/short/rfc7950.md` | RFC7950-7.14.2-1 and RFC7950-7.14.3-1 lose `{gap}` once every sentence carries a tagged test with a discrimination record. RFC7950-8.1-1 states its rpc input and rpc output bullets tested by this spec's units, and RFC7950-7.5.3-1 names them for its rpc half |
| AC-13 | The pages | `docs/architecture/api/commands.md` states the argument default and where it is bound; `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` state the judgment at each boundary, the `null` rule, the `must` and `when` rule and the error text |
| AC-14 | A JSON request, or a callback result, in which a `must` of the judged side is false, or which holds a node whose `when` is false | Refused before the handler (a request) or failed (a callback result), with the module's `error-message` when the statement has one, else the expression and the values it read, then the method and the node. A `must` is evaluated for a present node and for a leaf whose default is in use; a default whose `when` is false is not filled. A statement whose path leaves the operation instance is refused when the contract is derived, naming the module, the rpc and the statement. Each hand copy of a `must` the judged JSON path made unreachable is removed. Permitted survivors: a `must` on a node absent from the instance with no default (Section 7.5.3 evaluates it for nodes in the accessible tree); the typed and native slots; a hand rule a native slot still needs, each named |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestValidateArgsBindsDeclaredDefault` | An absent defaulted leaf is answered by `Value` and `Keyed`; a typed value wins; `Tokens` is unchanged | |
| `TestArgDefRefusesDefaultItsTypeRefuses` | AC-2, one case per argument kind and the mandatory case | |
| `TestCommandArgumentDefaultComesFromTheModel` | `argDefFor` passes the leaf's default, and the type's default when the leaf has none | |
| `TestDataBackupReadsDeclaredSpareDefault` | AC-1 through the dispatcher for `spare`; siblings for `format` and `part` | |
| `TestRFC7950MandatoryCommandArgumentRefused` | AC-3, tagged RFC7950-7.14.2-1 | |
| `TestOperationContractMissingMandatory` | Top level, list entry, `null`, absent presence container, case with and without a node | |
| `TestOperationContractCompletesDefaults` | Leaf, leaf-list, type default, default under a list entry, default under a case not in effect | |
| `TestOperationContractRefusesWhenUntilEvaluated` | AC-8, the refusal of a side that holds a `when` before phase 5 | |
| `TestOperationContractLeavesCompleteBytesUnchanged` | AC-11, same bytes and no read for an rpc with nothing to judge | |
| `TestEngineOpRefusesMissingMandatoryInput` | AC-4 on the socket path and the JSON-shaped direct path, tagged RFC7950-7.14.2-1 | |
| `TestEngineOpAppliesDeclaredInputDefault` | AC-5, tagged RFC7950-7.14.2-1 | |
| `TestEngineOpReplyMissingMandatoryNotSent` | AC-6, tagged RFC7950-7.14.3-1 | |
| `TestCallbackReplyMissingMandatoryFailsTheCall` | AC-7, mandatory | |
| `TestCallbackReplyDefaultReachesTheDecoder` | AC-7, default, tagged RFC7950-7.14.3-1 | |
| `TestEveryEngineOperationHasADeclaredRPC` | AC-8 | |
| `TestOperationCensus` | AC-8: every rpc of the linked model has a route | |
| `TestCallbackRequestsHoldMandatoryInput` | AC-9 | |
| `TestPluginSideDefaultsAreZeroValues` | AC-10 | |
| `TestEngineOpRefusesFalseMust` | AC-14 on a request, with and without an `error-message`, tagged RFC7950-8.1-1 | |
| `TestOperationContractWhen` | AC-14: a present node whose `when` is false is refused; its default is not filled | |
| `TestOperationContractRefusesPathOutsideTheInstance` | AC-14, the derivation refusal | |
| `TestCallbackReplyFalseMustFailsTheCall` | AC-14 on a callback result | |
| `TestEveryRPCMustAgreesWithItsHandler` | R-6: each shipped `must`, a request that breaks it and one that holds it | |
| `BenchmarkEngineOpJSONEntry` | AC-11 | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `engine-op-missing-mandatory-refused` | `test/plugin/engine-op-missing-mandatory-refused.ci` | An external plugin sends a request without a mandatory field, then one that breaks a `must`, and reads each refusal; the same request made complete is served | |
| `command-default-argument` | `test/plugin/command-default-argument.ci` | An operator runs a command with and without its defaulted argument and reads the same answer | |

## Subsystems changed
- `internal/component/config/yang` - the operation contract derived from the linked rpc; the effective-default reader shared with the configuration schema; `argDefFor` passes the default; the contract calls the shared expression evaluator.
- `internal/component/command` - `ArgOptions` and the constructors carry and judge the default; `ValidateArgs` binds it.
- `internal/component/plugin/server` - the JSON entries of an engine operation judge and complete the params and judge the result; `ValidateAllEngineOps` refuses an operation no rpc declares.
- `internal/component/plugin/ipc` - `PluginConn.CallRPC` passes a callback result through the judge its server gave it.
- `internal/component/config/storage/cli` - the backup handler reads `spare` by name.
- `internal/component/config/cli` - the `format` handlers read the bound value.
- `test/plugin` - the two functional tests.
- `standards/rfc/short` - the rows of `rfc7950.md`.

### Integration Checklist
- [ ] YANG: no leaf is added or changed; a description that restates a hand default ("An absent value is read as true") stays true and is left
- [ ] CLI grammar, completion, env var, doctor check, metrics: N-A, no command, key or runtime dependency is added
- [ ] Functional test: the two `.ci` tests above
- [ ] Process protocol: the refusals are new answers on existing methods; `docs/plugin-development/protocol.md` carries them

### Documentation Update Checklist
- [ ] `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` edited in the phase that changes each behavior (AC-13)
- [ ] Updated any doc whose `<!-- source: -->` or `// Design:` claim changed (or verified unaffected via `./le spec citation anchors spec <path>`)

## Design presentation

### What changes
- An rpc's `mandatory`, `default`, `must` and `when` are read from the YANG on every route, in place of a hand rule in each Go decoder.
- A plugin request that leaves out a mandatory field or breaks a `must` is refused, and one that leaves out a defaulted field gets the declared value.
- A command argument's declared default reaches its handler from the model.

### Before and after
- **Before:** a plugin sends `ze-bgp:source-lease` with `action`, `source-receipt` and `deadline-ms` and no `peer-owner`. The request is decoded with owner 0.
- **After:** the engine answers an error: the request `ze-bgp:source-lease` is missing the mandatory field `peer-owner`; no part of the request was applied; resend it with `peer-owner` set, as `ze schema methods` lists the input.
- **Before:** `request data backup path /var/backup/ze.blob` reaches a handler that finds no `spare` and uses its own 0. Change the YANG default to 10 and the command still uses 0.
- **After:** the handler reads `spare` and is answered the YANG default, whatever it is.
- **Before:** a plugin sends `update-route` with `destination-session` and no `destination-owner`. Whether it is refused, and with what words, is what the handler's own Go says.
- **After:** the engine answers the `error-message` the module wrote for that `must`, then the method and the node, before the handler runs.

### Alternatives set aside
- **Keep a presence check, a default and a copy of each `must` in every owner's decoder, and add a test per operation.** It keeps two declarations of every fact, and an operation added later is served unjudged until someone writes its test. It builds beside `requireMandatoryChildren`, `schemaLeafDefaults` and the shared evaluator instead of extending them.
- **Generate the typed decoders from the YANG.** It replaces the public types of `pkg/plugin/rpc` and the hand codecs, which is a change of the SDK contract far wider than the defect.
- **Judge what Ze sends at run time too.** Every event delivered to every external plugin would be read twice. What Ze marshals comes from its own typed values, so a test with the same contract proves it (AC-9), and the reply of an engine operation is judged because its handler returns an untyped value.
- **Load the model in the SDK so a plugin judges callback requests.** Every plugin process would link and resolve the YANG. The engine is the only sender, and AC-9 proves what it sends.
- **Refuse any `when` in an operation tree for good.** No shipped rpc declares one, so it would cost nothing today, and it would leave a clause of both rows unmet although the evaluator it needs is the one phase 5 already calls for `must`.
- **Show the default in usage, help and the web form.** Useful, and not what the rows require; it adds a key to the published catalog, which a fix does not do.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Contract and census** - derive the operation contract from the linked rpc (mandatory rule, defaults, refusal of a side that holds a `when`), extending the mandatory walk and the default reader; write the census and the contract unit tests. Self-critical review: does any rpc of the linked model have no route?
2. **Phase: Command defaults** - `ArgOptions`, the constructors, `ValidateArgs`, `argDefFor`; the three handlers read by name and lose their literal; AC-1 to AC-3.
3. **Phase: Engine-operation boundary** - judge and complete params on both JSON entries, judge results, extend `ValidateAllEngineOps`; remove each hand default the completion made unreachable and name each one kept; AC-4 to AC-6, AC-8, AC-11 with its benchmark; run the functional plugin suites.
4. **Phase: Callback boundary** - the reply judge on `PluginConn.CallRPC`; the sender test and the zero-default test; AC-7, AC-9, AC-10.
5. **Phase: `must` and `when`** - after `spec-config-yang-when-unique-choice` has landed its D-1 and D-2: compare each shipped `must` with its handler (R-6), hand the evaluator the operation instance, replace the `when` refusal of phase 1 with evaluation, remove each hand copy made unreachable; AC-14.
6. **Phase: Record** - tag the tests, take the discrimination records, re-annotate the rows, edit the three pages; AC-12, AC-13.

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | `2f0d41480d` |
| Verdict | REWORK |
| Evidence | `internal/component/command/argbind.go` `ValidateArgs` already refuses a missing mandatory command argument, so the skeleton's "nothing on the invocation path refuses" was stale for the command route |
| Evidence | `internal/component/plugin/server/engine_op_decode.go` `DecodeEngineOperationInput` leaves an absent mandatory field at zero: the defect is live on the engine-operation route |
| Evidence | The skeleton counted 37 rpcs and named no process-protocol module; `ze-plugin-engine` and `ze-plugin-callback` declare 47 rpcs and every non-zero default |
| Evidence | `plan/release/fixes/spec-config-yang-when-unique-choice.md` D-5 hands this spec the evaluation of `must` on rpc input |
| Evidence | The skeleton cited `rfc/short/rfc7950.md`; the summary is at `standards/rfc/short/rfc7950.md` |

The goal holds: both rows are still `{gap}` and name this spec. The skeleton's picture of the code did not. The command route already enforces mandatory arguments and lacks only the declared default. The routes the skeleton did not name, a plugin's requests to the engine and a plugin's answers to a callback, are where a missing mandatory field is silently read as zero, where every non-zero default lives, and where every rpc `must` is declared. The design above covers the three routes with one contract derived from the linked model.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## RFC Documentation

Add `// RFC 7950 Section 7.14.2: "If a leaf in the input tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC invocation."` above the input judgment, the matching Section 7.14.3 sentence above the output judgment, the default sentences of both sections above the completion and above the argument binding, and the Section 8.1 rpc bullets above the call to the evaluator.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7950 Section 7.14.2 | Every declared rpc, no option: a JSON request without a mandatory input leaf is refused; an absent defaulted input leaf is given its value; a node whose `when` is false is refused; a command line is judged the same way by the binder | none: no option relaxes the judgment. The typed and native slots carry Go values and are outside it | `TestEngineOpRefusesMissingMandatoryInput`, `TestEngineOpAppliesDeclaredInputDefault`, `TestOperationContractWhen`, `TestRFC7950MandatoryCommandArgumentRefused`, `TestValidateArgsBindsDeclaredDefault` | none |
| RFC 7950 Section 7.14.3 | Every declared rpc, no option: a result without a mandatory output leaf is not sent by the engine and fails the call when a plugin answers it; an absent defaulted output leaf reaches the engine's decoder with its value | none | `TestEngineOpReplyMissingMandatoryNotSent`, `TestCallbackReplyMissingMandatoryFailsTheCall`, `TestCallbackReplyDefaultReachesTheDecoder` | none |
| RFC 7950 Section 8.1, rpc input and output | Every declared rpc, no option: a request or a callback result in which a `must` is false is refused | none | `TestEngineOpRefusesFalseMust`, `TestCallbackReplyFalseMustFailsTheCall` | none |

## Review Gate

| Run | Scope | Lenses | BLOCKER | ISSUE | NOTE | Verdict |
|-----|-------|--------|---------|-------|------|---------|

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/config/yang/`, `./le test unit pkg path ./internal/component/command/`, `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/component/plugin/ipc/` and the changed-code lint of each
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
