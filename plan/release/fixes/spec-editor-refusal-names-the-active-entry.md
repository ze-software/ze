# Spec: editor refusal names the active entry

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | In the config editor, a BGP refusal about an entry written beside a deactivated twin names the twin, and its fix line (a `deactivate` line included) acts on the twin. The editor's messages and fix lines are a shipped feature, and these give a wrong answer. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-05 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Found 2026-12-05 by the main thread during the config-printer
review work (`plan/handover/2026-12-04-config-printer-review-findings.md`,
item 18). That work fixed the reactor peer pass and left the paths below. It
is recorded in `plan/journal/identity-default-hides-a-mapping.md`, row of
2026-12-05 on BGP config refusals. It is too large for that work, because its
fix needs one design across every producer.

**The problem.** A list entry written beside a deactivated entry under the
same key is stored under a generated key. `peer edge` written after
`inactive: peer edge` is stored as `edge#1`, and `Tree.ListEntryKey` keeps the
key as written, `edge`. The editor validates the configuration without its
deactivated entries, and `PruneInactive` leaves the active repeat under its
written key, so in that tree the active entry is named `edge`. At the editor
prompt, `edge` addresses the deactivated twin. A message that names the
active entry by that key points the operator at the wrong entry, and a `fix:`
line built from it changes the twin and leaves the faulty entry as it was.

**What is already right.** The reactor peer parser's refusals are typed
(`infra.BGPPeerRefusal`). `engineRefusalIssue`
(`internal/component/cli/validator.go`) translates one back to the key the
candidate stores the peer under, so its `fix:` line sets the active peer.
`docs/guide/config-editor.md`, "Editor Commands", promises this. The same
paragraph says a plugin's own refusal names the entry as written: that
sentence describes the current behavior, and this spec changes it.

**Goal.** Every refusal and `fix:` line the editor shows, on SSH and on the
web, names the entry the operator reaches at the prompt.

**State (2026-12-05).** The main thread relayed that Thomas approved the
design on 2026-12-05 (his answer, voice-transcribed, was "ok" after the design
was explained to him): one config-level error type that carries the address of
the list entry an error is about; every BGP configuration producer that names
a peer or a group answers it; the editor rewrites the address to the active
entry and builds the message, the line and the fix line again; a name used as
a value is never rewritten; `infra.BGPPeerRefusal` is deleted; the web commit
uses the same translation; the plugin protocol gains an optional location on a
verify refusal; a dynamic group is called `group g`. This spec makes those
points concrete against the producers. Where the producers' text forced a
detail the points do not state, "Refinements of the approved points" records
it with its reason. No code is written. The spec still owes the design judge's
verdict and Thomas's `./le spec design approve` from his terminal.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `docs/guide/config-editor.md`, "Editor Commands" - the paragraph on deactivated entries and the `fix:` lines the editor promises
  → Constraint: the active `peer edge` written after `inactive: peer edge` is `peer edge#1`, and a fix line sets the active peer, never its twin. The sentence that a plugin's refusal names the entry as written is rewritten by this spec.
- [ ] `docs/architecture/config/syntax.md`, "Entries written under one key" - which key each place holds for a repeat
  → Constraint: a path typed in the editor or the web UI reaches an entry by its storage key; the printed file form shows the written key.
- [ ] `docs/architecture/config/transaction-protocol.md`, "Phase 1: Verify", "Event Payloads", "Operation verify phase" - how a live plugin's verify refusal travels
  → Constraint: a live refusal leaves the plugin in the `config-verify` answer and reaches the transaction as the `verify-failed` acknowledgment. Both carry one text today, so both change.
- [ ] `docs/architecture/cli/error-surface.md` - where a refusal appears on each surface
  → Constraint: an operator error keeps its fix on the last line on every surface.
- [ ] `ai/rules/user-facing-errors.md` - what a refusal owes its reader
  → Constraint: the fix is the exact command, alone on the last line.
- [ ] `ai/doors/system.md`, "Ze is a platform" - who builds a verify answer
  → Constraint: a third-party plugin cannot import `internal/`, so the value a plugin returns is declared under `pkg/`.

**Key insights:**
- The pruned tree is what validation must judge, so the translation happens after the refusal is made, where the candidate's keys are known.
- Only a typed location is safe to translate: a key can occur inside a value (a filter name, a bus path the daemon resolves).
- `candidateKeys.candidatePath` already walks any path by the schema, at any depth, with keys of several leaves, and holds no BGP word.
- A compiled-in plugin's refusal reaches the editor as a Go error from its in-process verifier. Only a refusal that a live plugin alone makes crosses the plugin protocol.

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-05)
- [ ] `internal/component/cli/validator.go` - `activeTree`, `ValidateTransition`, `pluginVerifyTransitionError`, `sectionErrors`, `bgpPeerErrors`, `engineRefusalIssue`, `activePeer`, `candidateRefusal`: a typed peer refusal is readdressed only when it is the whole error; any wrapper relays the engine's words with no line
- [ ] `internal/component/cli/validator_candidate_keys.go` - `candidateKeys`, `entryAddress`, `recordCandidateKeys`, `candidatePath`
- [ ] `internal/component/cli/editor_commit.go` - `validateStagedTree`, `VerifySession`: the web door hands the serialized staged tree to an injected validator and wraps its error as `validation: <text>`
- [ ] `internal/component/config/tree.go` - `ListEntryKey`
- [ ] `internal/component/config/prune.go` - `PruneInactive`, `pruneNode`: a survivor written under a removed entry's key takes that key
- [ ] `internal/component/config/infra/bgp.go` - `BGPPeerRefusal`
- [ ] `internal/component/config/edit_path.go` - `FormatEditPath`
- [ ] `internal/component/bgp/reactor/config.go` - `peerRefusal`, `peerRefusalf`, `groupTemplateError`
- [ ] `internal/component/bgp/config/peers.go` - `validateExportPolicyReferences`
- [ ] `internal/component/bgp/config/resolve.go` - `ResolveBGPTree`
- [ ] `internal/component/bgp/config/redistribution.go` - `validateFilterPolicies`, `validatePolicyLayer`
- [ ] `internal/component/bgp/config/filter_insertion.go` - `requiredInsertionRefusal`, `peerConfigPathPrefix`
- [ ] `internal/component/bgp/config/library_chains.go` - `compileLibraryChains`
- [ ] `internal/component/bgp/config/statement_checks.go` - `peerOrGroupLabel`, `statementRSImportPrependError`, `statementNoPrependImportError`
- [ ] `internal/component/bgp/config/flowspec_binding.go` - `hasFlowSpecFamily`
- [ ] `internal/component/bgp/config/bus_requirements.go` - `validatePeerProcessCapsOnGraph`, `missingReceiveRequirementError`
- [ ] `internal/core/opererr/opererr.go` - `Error`, `New`, `Wrap`: the three lines an operator error renders
- [ ] `pkg/plugin/rpc/types.go` - `ConfigVerifyInput`, `ConfigVerifyOutput`: a status, an error text, the capabilities

Read for the data flow, in the same pass: `Plugin.configVerifyCallback`
(`pkg/plugin/sdk/sdk_callbacks.go`), `Plugin.composeCapabilityVerify`
(`pkg/plugin/sdk/capability_declaration.go`), `PluginConn.SendConfigVerify`
(`internal/component/plugin/ipc/rpc.go`), `phaseKind.runRPC` and
`configTxBridge.emitVerifyFailed`
(`internal/component/plugin/server/config_tx_bridge.go`), `VerifyAck`
(`internal/component/config/transaction/types.go`), the verify-failed case of
the orchestrator (`internal/component/config/transaction/orchestrator.go`),
`Editor.notifyReload` (`internal/component/cli/editor.go`),
`newSocketReloadNotifier` (`internal/component/cli/reload.go`, which no code
outside its test calls), `runStoredEditor` and `runEditor`
(`internal/component/config/cli/cmd_edit.go`), `notifyDaemonReload`
(`internal/component/config/cli/reload_notify.go`), `handleDaemonReload`
(`internal/component/plugin/server/system.go`),
`commitCandidateAndReload` (`internal/component/cli/model_commands_commit.go`),
`newSessionEditor` (`cmd/ze/hub/session_editor.go`), `newEditorFactory`
(`cmd/ze/hub/editor_adapter.go`), `ValidateContentWithContext`
(`internal/component/config/cli/cmd_validate.go`).

**The producers.** Every BGP configuration refusal that names a peer or a
group. "Design" marks a row the design pass read at its producer. "Census"
marks a row the census pass of the same day read, which the implementation
reads again before it changes it.

| Row | Producer | What it prints today | Read |
|-----|----------|----------------------|------|
| P-1 | `peerRefusal`, `peerRefusalf` (`reactor/config.go`), and the next-hop form refusal that names a setting | `peer <name>: <reason>`, typed | Design |
| P-2 | `groupTemplateError` (`reactor/config.go`), wrapped by `dynamicGroupsFromTree` (`bgp/config/peers.go`) | `bgp/group <g>: peer <g>: <reason>`, the type dropped | Design |
| P-3 | `ResolveBGPTree` (`resolve.go`): group name, peer name, duplicate name | `bgp/group <g> peer <p>: ...`, `bgp/peer <p>: ...`, `bgp/group <g>: duplicate peer name <p> (...)` | Design |
| P-4 | `checkDuplicateRemoteIPs` (`resolve.go`) | `duplicate remote IP <ip> in peer <a> (already used by peer <b>)` | Census |
| P-5 | `resolveDynamicGroup`, `validateDynamicGroupTTL` (`resolve.go`) | `bgp/group <g>: ...` | Census |
| P-6 | the bus sources `/bgp/group/<g> > bus` and `/bgp/group/<g>/peer/<p> > bus` handed to the bus block parser (`peers.go`) | a source string in the parser's refusals | Census |
| P-7 | `validateFilterPolicies`, `validatePolicyLayer` (`redistribution.go`), through `policy.ParseChainFinal` and `policy.ExtractChain` | the paths `bgp`, `bgp/group/<g>`, `bgp/group/<g>/peer/<p>`, `bgp/peer/<p>` | Design |
| P-8 | `validateExportPolicyReferences` (`peers.go`) | `<edit path of the reference>: export filter <f> is only supported on import ...`, then `top`, `deactivate <the same edit path>`, `commit now` | Design |
| P-9 | `validateChainNames` and its callees (`peers.go`, `statement_checks.go`, the policy package's chain checks) | the context `peer <name> import filters` or `peer <name> export filters` | Census |
| P-10 | the connection-mode check of `buildPeerPopulationsWithResolved` (`peers.go`) | `peer <name>: connect and accept cannot both be false` | Census |
| P-11 | `patchRoutes`, `patchStaticRoutes` (`peers.go`) | `peer <name> routes: ...`, `peer <name> static route <r>: ...`, `peer <name> VPN route <r> requires at least one label` | Census |
| P-12 | `insertionHolds`, `requiredInsertionRefusal` (`filter_insertion.go`) | `peer <name>: filter insertion <f>: ...`, `peer <name>: the <direction> filter list names <f> ...` | Design for the second |
| P-13 | `compileLibraryChains` (`library_chains.go`) | `peer <name> import filters: ...`, `peer <name> export filters: ...` | Design |
| P-14 | `statementRSImportPrependError`, `statementNoPrependImportError` (`statement_checks.go`) | an operator error whose problem and fix both name `peer <name>` or `group <g>` (`peerOrGroupLabel`) | Design |
| P-15 | `hasFlowSpecFamily` (`flowspec_binding.go`) | `peer <name>: configured family "<f>" is not registered` | Design |
| P-16 | `missingReceiveRequirementError`, `missingSendRequirementError`, `validatePeerProcessCapsOnGraph` (`bus_requirements.go`) | an operator error: `... peer "<name>" (<bus path>) ...`, with a fix in bus-path words | Design for the first and the third |
| P-17 | the verifiers of the BGP plugins: `bgp-gr` (`peer <name>: graceful-restart ...`), `bgp-watchdog` (`peer <name> watchdog <w>: ...`), `bgp-role` (`bgp-role: peer <name> ...`), and `bgp-rs` | the peer's name in a plugin refusal | text seen by search; `bgp-rs` not read |

A dynamic group is named `peer <g>` by rows P-9 to P-13 and P-15. They loop
over the peer settings, where a dynamic group's settings carry the group's
name as their name. `peerOrGroupLabel` and `peerConfigPathPrefix` already tell
a standalone peer, a grouped peer and a dynamic group apart from the settings.

**Behavior to preserve:** a configuration with no deactivated twin keeps every
message as it reads today, byte for byte, in the editor, in `ze config
validate` on a file and in the daemon log. The exceptions are the dynamic
group's label (AC-6) and the bus requirement's fix (AC-7).

**Behavior to change:**
- A refusal that names a list entry, shown in the editor on SSH or on the web, names the entry by the key the candidate stores it under, and its line is the entry's line.
- A `fix:` line of such a refusal addresses that key. The `deactivate` line of an export filter that only runs on import deactivates the active entry's reference.
- A refusal one layer wraps, or one of several joined refusals, is translated like a lone one. Members that name no entry are still shown.
- A message about a dynamic group calls it `group g`.
- A bus requirement's fix is an editor command.
- A plugin's refusal of an entry carries the refusal as data, and the editor translates it the same way: at `commit verify` from the in-process verifier, and at `commit` from a live plugin through the plugin protocol.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Typed peer refusal | `infra.BGPPeerRefusal` (`internal/component/config/infra/bgp.go`), built by `peerRefusal` (`internal/component/bgp/reactor/config.go`) | Carries a refusal of one peer as a value naming the peer, its reason and the setting that ends it | replaces: one type for every entry, at any depth, in the config package. The peer type is deleted, not kept beside it |
| Editor translation of one peer | `engineRefusalIssue`, `activePeer` (`internal/component/cli/validator.go`) | Readdresses a lone typed peer refusal by searching the bgp peer and group lists by name | replaces: the walk reads every typed refusal in the error and translates its paths by the schema; `activePeer` and its BGP words leave the editor |
| Schema walk to the storage key | `candidateKeys.candidatePath`, `entryAddress` (`internal/component/cli/validator_candidate_keys.go`) | Rewrites any setting path to the keys the candidate stores, and answers the deepest entry's written key and repeat | extends: it becomes the one translation for every refusal, and the deepest address gives the line |
| Translation of a section value refusal | `candidateRefusal` (`internal/component/cli/validator.go`) | Readdresses the path of a `yang.ValidationError` on the value-refusal branch of `sectionErrors` | extends: applied to every section failure that carries a path |
| Written key of a repeated entry | `Tree.ListEntryKey` (`internal/component/config/tree.go`) | Answers the key a repeat was written under beside its generated storage key | does not apply: `candidateKeys` already records it; nothing new reads it |
| Pruning of deactivated entries | `PruneInactive` (`internal/component/config/prune.go`) | Removes deactivated entries; the active repeat takes its written key | does not apply: the pruned tree stays what validation judges |
| Edit path of a fix line | `config.FormatEditPath` (`internal/component/config/edit_path.go`) | Spells a path with the quoting of configuration keys | extends: the refusal spells a location with it, from the path it holds |
| Operator error | `opererr.Error` (`internal/core/opererr/opererr.go`) | Renders problem, why and fix on three lines; several BGP refusals are built with it | extends: a refusal that states why and fix still answers as an operator error, with the same three lines |
| Group or peer label of settings | `peerOrGroupLabel` (`statement_checks.go`), `peerConfigPathPrefix` (`filter_insertion.go`) | Tell a standalone peer, a grouped peer and a dynamic group apart from the settings | replaces: one builder answers the entry's path from the settings, and both labels derive from it |
| Session-form fix of the content validator | `ValidateContentWithContext`, `sessionFixRefusal`, `contentRefusal` (`internal/component/config/cli/cmd_validate.go`) | Answers the web door, the API and the uploads with fixes a session types, and keeps each value refusal reachable through `errors.As` | extends: the answer keeps each entry refusal reachable the same way, so the editor that staged the tree translates it |
| Plugin verify answer | `rpc.ConfigVerifyOutput` (`pkg/plugin/rpc/types.go`), `Plugin.configVerifyCallback` (`pkg/plugin/sdk`), `InProcessConfigVerifier` (`internal/component/plugin/registry`) | A plugin refuses a candidate with a text | extends: the answer gains the optional refusal |
| Verify acknowledgment of the transaction | `transaction.VerifyAck`, `configTxBridge.emitVerifyFailed`, the orchestrator's verify-failed case | Carries a refused verify to the transaction as a plugin name and a text, which the orchestrator prints with `%s` | extends: the acknowledgment carries the refusal, and the transaction's error holds it |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge of the tree is a screen display only" | agrees | A refusal names a location by its path and storage key. It prints no configuration, so no form of the printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Same: the change prints no configuration |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is the line that opens a context" | agrees | The line of an entry refusal is the line that opens the entry. The design gives the refusal that line and changes no view, so a view under the entry's path still does not draw it |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "the generated key reaches the repeat" | agrees | The design relies on it: a message and a fix line shown at the prompt name the storage key |
| `docs/guide/config-editor.md` | Editor Commands | `internal/component/config/cli` | "A plugin's own refusal names the entry as written." | departs | A plugin's refusal that carries the refusal as data names the entry by its storage key, as the editor's own messages do. Presented under "Documents departed from" |
| `docs/architecture/config/transaction-protocol.md` | Phase 1: Verify | `internal/component/config` | "Every plugin that owns affected config roots validates the candidate config against its constraints." | agrees | The refusal is still made in this phase and still fails it. Only what the refusal carries changes |
| `docs/architecture/config/transaction-protocol.md` | Event Payloads | `internal/component/config` | "Failure reason" | agrees | The `verify-failed` payload keeps its reason text and gains the optional refusal. The page gains the row |
| `docs/architecture/config/transaction-protocol.md` | Operation verify phase | `internal/component/config` | "Phase 1 validates the overall candidate config, while operation verify validates each atomic operation in the context of the execution order." | agrees | A refusal of a configuration entry belongs to Phase 1, so the operation verify answer and its acknowledgment stay a text |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/config` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker is not touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass setting or check is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | No authentication path is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API route is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | No dispatch or authorization is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "A browser that presents no credential to the web UI" | agrees | The web commit door is reached after login, as today |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The shared-secret authentication mode, and the leaf that holds its value, are both named" | agrees | No authentication leaf or message of those modes is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener rule is touched |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/config` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No listener rule is touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The data-plane verdict is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and" | agrees | Every refusal of this spec keeps one verdict on every path. The editor changes only the key it names the entry by |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | No firewall verifier is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every data-plane selector names the plane it programs" | agrees | No selector is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The export chain keeps its members. Only the refusals of the chain checks change type |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No authoring form changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are BGP engine steps compiled into" | agrees | The built-in steps stay engine steps. The refusal of a built-in reference on an import chain (row P-9) keeps its rule and changes type |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Within an export chain, explicit next-hop sets" | agrees | No folding rule is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Explicit next-hop addresses in" | agrees | The import-chain refusal of an egress-only mode stays; its message names the entry by a path part |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | No route handling is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Every automatic filter-chain member Ze inserts" | agrees | The implied-filter seam is not touched. The refusals of a declared insertion (row P-12) change type and keep their words |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "Ze always starts. The configuration of one service never makes" | agrees | No start behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "is superseded for the start: ze starts, that feature stays off, and" | agrees | No start behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No boot rule is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "fails at boot, ze keeps only the management plane running" | agrees | No boot rule is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "reaches the peers without the reactor lock" | agrees | No reactor lock or subscriber is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Those reports keep their peers and their text. A dynamic group's refusal is still reported, under the label `group g` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No commit or retry behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | No firewall leaf is touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "modifies an existing config line (such as inserting automatic members into a" | agrees | The implied display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Everything on the bus is a participant named by its configuration path." | agrees | A participant keeps the path the daemon resolves. The design prints a bus path as a value and never rewrites it (AC-9) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "list written on a participant replaces the destinations its messages have by registration" | agrees | No bus list changes meaning |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | No bus list changes meaning |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "A send and a receive allow-list of message names" | agrees | The allow-lists keep their meaning. A requirement's fix names the `set` that widens one (AC-7) |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "What is written on the participant and what is written in the" | agrees | The compile and its refusal of a disagreement are not touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "One display shows every registered default beside what the operator wrote" | agrees | No display is touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener is touched |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | No distribution setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "check against it to prevent to use changed yang cache" | agrees | No schema or cache is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated file is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key handling changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config/cli` | "installs it on the running listener at that reload" | agrees | No listener or certificate is touched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/config/cli` | "An authorized operator can commit the first or a later version of a declared" | agrees | The fleet web editor is post-release and not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/config/cli` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Offline validation still never runs an external program's verify. Its refusal reaches the editor only from the live transaction (AC-10) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config/cli` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite is touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config/cli` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No interop fixture is touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/config/cli` | "Repair the scoped VPN helper startup race in spec #4." | agrees | Not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Every engine operation names the message it carries or" | agrees | No engine operation is added. The change is one field of a callback answer and of an acknowledgment |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No delivery policy is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/config` | "At boot, a plugin that only an optional dependency edge loads" | agrees | A reload stays fail-closed: a refused verify still refuses it |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use the shared" | agrees | No certificate selection is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented never stops ze from starting." | agrees | No start behavior is touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "answers on every listener the operator configures, HTTP or HTTPS, and the people calling it choose which to use" | agrees | No listener is touched |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/config` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a" | agrees | No RIB dependency is touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has never connected, Thomas chose" | agrees | No alarm is touched |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named by calendar version with a two-digit year" | agrees | No release name is touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux only. The appliance is immutable infrastructure." | agrees | No update path is touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No wire encoding is touched. The peer parser's refusal of that setting changes type and keeps its text |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct row" | agrees | No route replay is touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/reactor` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | That row is about refused routes. A configuration refusal is not counted there, before or after |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/reactor` | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB output is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "answers a route refresh the way ExaBGP does" | agrees | No refresh behavior is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No endpoint form is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | No setting is added on a peer |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "ExaBGP wrapper endpoints request" | agrees | No event transport is touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | Not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Not touched |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | No graceful-restart leaf is touched. The `bgp-gr` verifier's refusals keep their rule and name the peer by a path part |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "claims every discovered device by default, including the ones another program owns" | agrees | `ze init` is not touched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "takes only an explicit answer" | agrees | `ze init` is not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | No operational command is added. A fix line uses the editor's existing `set`, `delete` and `deactivate` |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No configuration path is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout is touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The launcher runs the latest installed version" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Old versions are kept: installing a version removes no other." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "There is no install.sh." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Ze does not require root to run." | agrees | Not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "A first-release version directory holds ze alone" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The proposed alarm defaults apply together." | agrees | No fleet surface is touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "When a critical alarm becomes visible again after its cause clears" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "For Force complete on a staged rollout, Thomas chose" | agrees | Not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze/hub` | "The post-release device page offers the same authorized alarm rows" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The operator runs `commit`, `commit verify` or a web commit on a candidate. The SSH editor hands the candidate text to `ConfigValidator.ValidateTransition`. The web editor hands the serialized staged tree to the validator the hub injected (`Editor.validateStagedTree`).
- On `commit` in an edit session of a running daemon, the editor then stages the candidate and calls the reload function the hub gave it (`Editor.notifyReload`).

### Transformation Path
1. The editor clones the candidate, records where each list entry sits (`recordCandidateKeys`) and prunes the clone (`activeTree`). The web door's editor does the same over the tree it staged.
2. The judges read the pruned configuration: the BGP peer resolution through `infra.ValidateBGPPeers`, the section walk, the in-process plugin verifiers, and on the web the content validator, which parses the serialized text and prunes it the same way.
3. A judge that refuses a list entry answers an entry refusal: the path of the entry in the tree it read, the message as parts, and the fix as a verb, a setting and its values. A layer above it wraps it or joins it with others. The content validator keeps each such refusal reachable in its answer, as it keeps a value refusal today.
4. The editor walks the error it gets back: every joined member, through every wrap. For an entry refusal it rewrites each path through `candidatePath`, renders the message again, takes the line from the deepest entry's address and builds the typed fix command from the readdressed path. Any other member is shown in its own words.
5. On a `commit` the daemon runs the transaction. A live plugin that refuses the candidate answers `config-verify` with the refusal beside its text. The transaction bridge keeps it, the `verify-failed` acknowledgment carries it, and the orchestrator's error holds it. The reload function returns that error to the editor, which walks it as in step 4 and prints the `commit failed:` line.
6. `ze config edit` beside a running daemon is such an edit session: it opens an interactive session on the daemon that owns the configuration (`runStoredEditor`, `sshclient.RunInteractive`), so its editor runs in the daemon and steps 1 to 5 hold for it. `ze config edit -f` edits a loose file with no reload function, so its `commit` reaches no live plugin.
7. Outside the editor (`ze config validate` on a file, the daemon at load, the daemon log, the answer of `request reload`) nobody rewrites: the refusal renders the paths as the producer gave them, which is the text of today.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP engine to always-on config code | the error of `infra.ValidateBGPPeers`; the error type lives in `internal/component/config`, which the engine already imports | No |
| Plugin to engine, in process | the Go error of an `InProcessConfigVerifier` | No |
| Plugin to engine, over the protocol | the `config-verify` answer, then the `verify-failed` acknowledgment | No |
| Engine to edit session | the error the hub's reload function returns, in process: the SSH service hands each session a function that calls the configuration owner's `Reload` directly, and the console of `ze start --cli` gets the same owner's (read in `cmd/ze/hub`, 2026-12-05). What `Reload` wraps below that call is A-8 | No |
| Engine to web commit | the error of the reload the hub's commit function runs (A-11) | No |
| Editor to web | the editor that staged the tree walks the injected validator's error | No |

### Changed-Wire Census

**Search evidence:** 2026-12-05. Go: `grep -rn 'config-verify\|ConfigVerify\|VerifyFailed\|verify-failed\|VerifyAck' --include='*.go'` over `pkg/plugin`, `internal/component/config/transaction`, `internal/component/plugin/server`, `internal/component/plugin/ipc`, `internal/core/ipc`, and `grep -rn 'ConfigVerifyOutput' --include='*.go' internal pkg cmd`. Other carriers: `grep -rlE 'config-verify|ConfigVerify|config_verify|verify-failed|verify_failed'` over `*.py`, `*.sh`, `*.yang`, `*.ci`, `*.et`, `*.js`, `*.ts`, `*.rs`, `*.proto` and `*.templ` outside `plan/`, `tmp/` and `vendor/`. Positive controls: the writer `Plugin.configVerifyCallback` and the reader `PluginConn.SendConfigVerify` are both among the hits. The second search found one writer outside Go, `examples/plugin/python/ze_plugin.py`, no YANG file, and `.ci` files that name the words in comment lines only (A-10).

| Wire | Role (writer / reader) | Carrier (file + symbol, or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|------------------------------------------|-----------------|---------------------------------------|
| `ze-plugin-callback:config-verify` answer | writer | `pkg/plugin/sdk/sdk_callbacks.go`, `Plugin.configVerifyCallback`: it answers a handler's error through `marshalStatusError`, as a text | read 2026-12-05 | migrates: when the handler's error holds a refusal, the answer carries it beside the text |
| same | writer and reader | `pkg/plugin/sdk/capability_declaration.go`, `Plugin.composeCapabilityVerify`: in the plugin's process it decodes the handler's answer, and returns a refused answer's bytes unchanged | read 2026-12-05 | preserved: a refused answer passes through whole, with its refusal |
| same | writer | `examples/plugin/python/ze_plugin.py`, `_on_config_verify`: it answers a status and an error text | lines seen by search, 2026-12-05 | preserved: an answer without the field is shown in the plugin's words |
| same | writer | a third-party plugin, in any language | `docs/architecture/api/process-protocol.md` | preserved: the field is optional |
| same | reader | `internal/component/plugin/ipc/rpc.go`, `PluginConn.SendConfigVerify`: it decodes the answer into `rpc.ConfigVerifyOutput` | read 2026-12-05 | migrates with the type: the field is decoded with the rest, and the function does not change |
| same | reader | `internal/component/plugin/server/config_tx_bridge.go`, `phaseKind.runRPC`: it keeps the answer's error text and its capabilities, and nothing else | read 2026-12-05 | migrates: it keeps the refusal, after the bounds check of the Security Review Checklist |
| `(config, verify-failed)` event payload | writer | `internal/component/plugin/server/config_tx_bridge.go`, `configTxBridge.emitVerifyFailed`, reached through `phaseKind.emitFailed` | read 2026-12-05 | migrates: the acknowledgment carries the refusal |
| same | reader | `internal/component/config/transaction/orchestrator.go`, the verify-failed case of the verify wait, fed by `subscribeVerifyAck` | read 2026-12-05 | migrates: its error holds the refusal, so `errors.As` reaches it through `plugin <name> verify failed:` |

The types are `rpc.ConfigVerifyOutput` (`pkg/plugin/rpc/types.go`, with its
alias in `pkg/plugin/sdk`) and `transaction.VerifyAck`
(`internal/component/config/transaction/types.go`). Each gains one optional
field with a kebab-case JSON key.

Wires that stay as they are, with the reason:
- The `config-operation-verify` answer and the `operation-verify-failed` acknowledgment. An operation verify judges one decomposed operation in the execution order (`transaction-protocol.md`, "Operation verify phase"). A refusal of a configuration entry belongs to Phase 1.
- The `config-apply` answer and its acknowledgment. An apply failure is not a refusal of an entry.
- The answer of `ze-plugin:system-daemon-reload` (`request reload`), which `handleDaemonReload` builds as `reload failed: <error text>`. No editor reads it. `ze config edit` beside a running daemon runs its editor in the daemon, where the reload is a Go call (step 6 of the transformation path). `newSocketReloadNotifier`, which reads that answer from the API socket, has no caller outside its test. `ze config set --reload` and `ze config deactivate --reload` send `request reload` over SSH after they saved (`notifyDaemonReload`) and print a failure as a warning, in the daemon's words; they are one-shot commands on a file, not an editor session.

### Integration Points
- `infra.ValidateBGPPeers` and `config.ValidateCustomSections`: unchanged signatures, richer errors.
- `config.VerifyPluginConfigTransition`: relays an in-process verifier's refusal as the Go error it returned.
- `Editor.validateStagedTree`, `VerifySession` and the draft save that calls the injected validator: walk the validator's error with the keys of the tree the editor holds.
- `Editor.notifyReload` and the `commit failed:` line: walk the reload function's error the same way.

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The pruned tree holds each active entry at the path the producer names, so `candidatePath` finds it | `candidateKeys` is recorded over the clone before `PruneInactive`; entries move and are never copied | A refusal stays in the engine's words | the twin unit tests | unvalidated |
| A-2 | A readdressed path has as many words as the path the producer gave | `candidatePath` keeps or replaces the key words of one step; BGP group and peer lists have one key leaf | A part that prints the last words of a path would cut a key | a unit test over a list keyed by several leaves | unvalidated |
| A-3 | No caller needs the concrete `*opererr.Error` return of the bus requirement builders | `missingReceiveRequirementError` returns that type; its callers were not listed | The builders keep their return type and the refusal wraps it | `gopls references` on both builders | unvalidated |
| A-4 | Other protocols call the policy package's chain checks with a context string | `internal/component/policy` is shared; callers not listed | Their call sites change in the same phase | `gopls references` on `ValidateName`, `ParseChainFinal`, `ExtractChain`, `CheckChain`, `ChainMemberCheck` | unvalidated |
| A-5 | The `bgp-rs` verifier refuses a peer by name, as the `bgp-gr`, `bgp-watchdog` and `bgp-role` verifiers do | the three were seen by search; `bgp-rs` was not read | `bgp-rs` leaves the list of converted verifiers | reading its verifier | unvalidated |
| A-6 | The staged tree of the web door, cloned and pruned, has the shape the content validator's own parse of the serialized text has | `validateStagedTree` serializes the tree it then validates; both sides prune with `PruneInactive` | A path the validator names is not found, and that refusal stays in the validator's words | the web-door test with a twin | unvalidated |
| A-7 | The narrowing a peer's or a group's own `bus` block makes ends with one `set` or `delete` under that entry's `bus` block | the fix text names `<bus path> > bus > send > allow`; `diagnoseMissingReceive` and `diagnoseMissingSend` and the bus schema were not read | The fix keeps its words and names the entry by a path part spelled as an edit path | reading both functions and the bus YANG | unvalidated |
| A-8 | Every wrap between the orchestrator's error and the configuration owner's `Reload`, which an edit session calls directly, keeps the chain (`%w`) | the session's call was read, and it is a direct Go call; the path below `Reload` down to the orchestrator was not read; the orchestrator's own line uses `%s` and changes with this spec | Each wrap on that path changes to keep the chain, in the same phase | reading the reload path from the configuration owner's `Reload` to the orchestrator, and `TestSessionReloadErrorHoldsRefusal` | unvalidated |
| A-12 | The functional harness can drive an editor session of a running daemon, `commit` included, and read what the session prints | not read; the compiled fixtures run single commands over SSH against a daemon under test | The session's path is proven by `TestSessionReloadErrorHoldsRefusal` and `TestCommitFailedNamesActiveTwin` together, and the harness gains the session driver in the same phase | reading `docs/functional-tests.md` and the fixture helpers under `internal/test/fixture` | unvalidated |
| A-11 | The web commit gets the reload's error as a Go error, in process, where the editor that staged the tree can walk it | the hub builds the web's commit function over the same reload (`commitRuntimeConfig`); its body and the web handler were not read | The web commit's failure path changes to hand the editor the reload's Go error, in the same phase | reading `commitRuntimeConfig` and the web commit handler | unvalidated |
| A-9 | The package that holds the orchestrator may build the config package's error type without an import cycle | not checked | The acknowledgment's refusal becomes the error type one layer up, where the plugin server returns the transaction's error | `go list -deps` on both packages | unvalidated |
| A-10 | No `.ci` file embeds a program that writes a `config-verify` answer of its own | `grep -rnE 'config-verify\|verify-failed' test --include='*.ci'`, with the comment lines removed, prints nothing: every `.ci` line that names either wire is a comment | Each such program is one more writer row, preserved as a text answer | that search, 2026-12-05 | validated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A converted message differs from today's by a byte | a test or `.ci` fixture pinning the text goes red | every producer gets a no-twin unit asserting today's text |
| R-2 | Files of the BGP config package and the editor validator carry another session's uncommitted edits | `git status --short` on the file | re-read right before each edit; report a file mid-rewrite instead of fighting it |
| R-3 | A wrapper nobody listed hides a typed refusal | a twin test still names `edge` | the editor walk handles `errors.Join` and `%w` generically; each known wrapper has a test |
| R-4 | The new label of a dynamic group reaches a pinned fixture | red in the BGP config or functional suites | each changed expectation is listed for the test judge |
| R-5 | A plugin sends a refusal that names a path the candidate does not hold, or one built to mislead | the walk does not find the entry | the refusal is shown with the paths the plugin gave, and a refusal over its bounds is dropped for the plugin's text (AC-11) |
| R-6 | The text and the refusal of one answer disagree | a reader that ignores the field shows another sentence | the SDK fills the text from the refusal's rendering; the page says the engine shows the refusal when one is present |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| editor `commit verify` on a twin peer whose export list names an import-only filter | → | `validateExportPolicyReferences`, the editor walk | `test/editor/validation/commit-verify-inactive-twin-export-filter.et` |
| editor `commit verify` on a twin dynamic group with a bad template | → | `resolveDynamicGroup`, the group template refusal, the editor walk | `test/editor/validation/commit-verify-inactive-twin-group.et` |
| editor `commit verify` on a twin peer a plugin verifier refuses | → | the plugin's verifier, `pluginVerifyTransitionError`, the editor walk | `test/editor/validation/commit-verify-inactive-twin-plugin.et` |
| web commit of a candidate with a twin peer, through the editor factory the hub builds | → | `ValidateContentWithContext`, `validateStagedTree`, the editor walk | `TestWebEditorCommitNamesActiveTwin`, beside the hub's editor adapter tests |
| a reload that a plugin in another process refuses with a refusal | → | the SDK callback, the transaction bridge, the orchestrator | `test/reload/tx-verify-refusal-names-entry.ci` |
| the reload an edit session calls, refused at a live verify with a refusal | → | the configuration owner's `Reload`, down to the orchestrator's error | `TestSessionReloadErrorHoldsRefusal`, beside the hub's reload tests |
| `ze config edit` beside a running daemon, `commit` refused by a live plugin | → | `runStoredEditor`, the daemon's session editor, the configuration owner's `Reload` | `test/reload/tx-verify-refusal-session-commit.ci` |
| editor `commit` whose reload function returns a transaction error that holds a refusal | → | `notifyReload`, the editor walk, the `commit failed:` line | `TestCommitFailedNamesActiveTwin`, beside the headless editor tests |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | In the editor, `inactive: peer edge { ... }` then an active `peer edge { ... }` (stored `edge#1`), standalone and inside a group, refused by each of the rows P-1 to P-16 | Every message names `peer edge#1`, its line is the active entry's line, and every `fix:` line, the `deactivate` line included, run as printed, changes the active entry and leaves the twin as it was | The same configuration without the twin keeps naming `peer edge`, because there the written key and the storage key are equal |
| AC-2 | A dynamic group written beside a deactivated twin (`g#1`) that the template check or the template parser refuses | The refusal names `group g#1`, once, and its fix line acts on the active group | None beyond AC-1's |
| AC-3 | The configuration of AC-1 committed, or checked with `commit verify`, through the web commit door | The web's refusal names `edge#1` in the message and in every fix line, as the SSH editor does for the same candidate | The frame around the findings (`validation: config validation failed:`) stays, because it is the web door's own |
| AC-4 | A compiled-in plugin's verifier refuses the active entry of AC-1 during `commit verify` or `commit` in the editor | The message names `edge#1`, and `docs/guide/config-editor.md` says so | A plugin whose verifier answers a plain error is shown in its own words, because nothing in a text says which entry to address |
| AC-5 | Any refusal of this spec on a configuration with no twin, in the editor, in `ze config validate` and at daemon load | The text is today's, byte for byte | A dynamic group is named `group g` where it was named `peer g` (AC-6); a bus requirement's fix is a command (AC-7) |
| AC-6 | A dynamic group refused by a chain, route, filter-insertion, family or connection-mode check, or by the template parser | The message names `group g`, never `peer g` | None |
| AC-7 | A bus requirement that a peer's or a group's own `bus` block narrows | The fix is the editor command that widens it, addressed to the entry by its storage key | An endpoint-side fix already is a command and stays |
| AC-8 | Several joined refusals, one of which names an entry | Each is shown; the one naming an entry is translated; none is dropped | None |
| AC-9 | A refusal whose value holds the entry's name (a filter named `edge`, a bus path `/bgp/peer/edge`) | The value is printed as written | None |
| AC-10 | An edit session of a running daemon (SSH, `ze config edit` beside a running daemon, the console of `ze start --cli`, or the web commit) commits the candidate of AC-1, and a live plugin's verify refuses the active entry with a refusal that crossed the plugin protocol | The commit's failure message names `edge#1` (on SSH, the `commit failed:` line), and its fix line, run as printed, changes the active entry | A plugin that answers a text only is shown in its words. The warning of `ze config set --reload` and `ze config deactivate --reload` stays in the daemon's words, because those commands are not an editor session and read the answer of `request reload` as a text |
| AC-11 | A `config-verify` answer whose refusal is over its bounds, holds a control character, or has no problem | The reload is refused as before, and the plugin's text is shown; the refusal is dropped and never rendered | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| config: the refusal renders the producer's text | each part kind, the reason, the operator-error lines; `errors.As` reaches the cause and the operator error | |
| config: a readdressed refusal renders the new keys and keeps literal parts | AC-9 at the type | |
| reactor: a peer refusal holds the entry path, with the group step for a grouped peer | P-1 | |
| reactor: a group template refusal holds the group's path and reads `group g: ...` | AC-2, AC-6 | |
| bgp config: one test per producer row asserting `errors.As` the type and its entry path, with a no-twin golden of today's text | AC-5 | |
| editor: standalone peer twin (connection mode, chain name) | AC-1 | |
| editor: grouped peer twin, export filter, asserting the fix `deactivate bgp group g peer edge#1 filter export filters X` | AC-1 | |
| editor: dynamic group twin `g#1` (template check, template parser) | AC-2 | |
| editor: duplicate name across a group and a standalone peer | AC-1 | |
| editor: joined bus requirement refusals | AC-7, AC-8 | |
| editor: a tree validator's refusal under `ErrCustomValidation` | AC-1 | |
| editor: a reference failure of the section walk | AC-1 | |
| sdk: a verify handler that returns a refusal answers it beside the text; a plain error answers the text alone | AC-10, the answer's writer | |
| plugin server: a verify answer with a refusal becomes a `verify-failed` acknowledgment that carries it; a refusal over its bounds is dropped | AC-10, AC-11 | |
| transaction: the error of a refused verify holds the acknowledgment's refusal | AC-10, the acknowledgment's reader | |
| `TestSessionReloadErrorHoldsRefusal`: the error the configuration owner's `Reload` returns for a live verify refused with a refusal answers `errors.As` with that refusal | AC-10, the hop from the transaction to the edit session (A-8) | |
| `TestCommitFailedNamesActiveTwin` | AC-10 at the editor | |
| `TestWebEditorCommitNamesActiveTwin` | AC-3 | |
| `TestWebCommitFailedNamesActiveTwin`: a web commit whose reload a live verify refuses with a refusal | AC-10 on the web (A-11) | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `commit-verify-inactive-twin-export-filter` | `test/editor/validation/` | The operator runs the printed `deactivate` line; the active peer's reference is deactivated and the twin's is not | |
| `commit-verify-inactive-twin-group` | `test/editor/validation/` | A twin dynamic group's template refusal; the printed fix changes the active group | |
| `commit-verify-inactive-twin-chain-name` | `test/editor/validation/` | A twin peer naming an unknown filter; the message names `edge#1` | |
| `commit-verify-inactive-twin-grouped-peer` | `test/editor/validation/` | A twin peer inside a group; the printed fix sets the active peer | |
| `commit-verify-inactive-twin-plugin` | `test/editor/validation/` | A BGP plugin verifier's refusal of the peer names the active entry | |
| `tx-verify-refusal-names-entry` | `test/reload/` | A plugin in another process refuses a reload with a refusal whose parts read differently from its text; the reload answer shows the parts' rendering, so a dropped field turns the test red | |
| `tx-verify-refusal-session-commit` | `test/reload/` | An operator runs `ze config edit` beside a running daemon, writes the active twin and commits; a plugin in another process refuses it; the session prints the commit failure naming `edge#1`, and the printed fix changes the active peer (A-12) | |

Each editor test is modelled on `test/editor/validation/commit-verify-inactive-twin-peer.et`, and the reload test on `test/reload/tx-protocol-external-plugin.ci`.

## Subsystems changed
<!-- Filled at design: one bullet per directory, never a file. -->
- `internal/component/config` - the entry refusal error type beside the edit path
- `internal/component/config/infra` - the peer refusal type is deleted
- `internal/component/config/cli` - the content validator's answer keeps each entry refusal typed
- `internal/component/config/transaction` - the verify-failed acknowledgment carries the refusal, and the transaction's error holds it
- `internal/component/cli` - the editor walk, on SSH, on the staged tree of the web door and on the commit failure line
- `internal/component/bgp/reactor` - the peer parser and the group template parser answer the new type
- `internal/component/bgp/config` - every producer of the census
- `internal/component/policy` - the chain checks stop printing a context
- `internal/component/bgp/plugins/rs` - its verifier answers the new type
- `internal/component/bgp/plugins/gr` - its verifier answers the new type
- `internal/component/bgp/plugins/watchdog` - its verifier answers the new type
- `internal/component/bgp/plugins/role` - its verifier answers the new type
- `internal/component/plugin/server` - the transaction bridge keeps the refusal of a verify answer
- `pkg/plugin/rpc` - the verify answer's optional refusal
- `pkg/plugin/sdk` - the verify callback answers the refusal a handler returns
- `cmd/ze/hub` - the reload function of an edit session keeps the refusal reachable
- `test/editor/validation` - the editor tests
- `test/reload` - the functional test of a refusal that crosses the plugin protocol

### Integration Checklist
- [ ] YANG: N-A. No schema changes, and no YANG file names the verify answer or the acknowledgment (the census search)
- [ ] CLI grammar: N-A. No command changes; fix lines use the editor's existing `set`, `delete` and `deactivate`
- [ ] Plugin protocol: Yes. The `config-verify` answer and the `verify-failed` acknowledgment each gain the optional refusal
- [ ] Doctor: N-A. No runtime dependency and no new log line

### Documentation Update Checklist (BLOCKING)
- [ ] Yes: `docs/guide/config-editor.md`, "Editor Commands" - the sentence on a plugin's refusal, rewritten to say when it names the storage key
- [ ] Yes: `docs/architecture/config/transaction-protocol.md`, "Event Payloads" - the `refusal` row of the `verify-failed` payload
- [ ] Yes: `docs/architecture/api/process-protocol.md` - the `config-verify` answer's refusal, with the field table of "What changes"
- [ ] Yes: `docs/plugin-development/handlers.md` - how a verify handler returns a refusal
- [ ] Yes: `docs/plugin-development/protocol.md`, `docs/plugin-development/testing.md` and `docs/guide/config-reload.md` - each names the verify answer or a refused reload (the docs search of the census); the refusal is added where the page states the answer's shape or prints a refusal's text
- [ ] Yes: `docs/architecture/cli/error-surface.md`, "A fix is framed for where the operator types it" - the entry refusal as the source of an editor fix, in place of the peer-only refusal where the page names it
- [ ] No: `ai/doors/config-yang.md` and `ai/doors/plugin-infra.md` - the type adds no boundary and no registration field

## Design presentation

### What changes
- A refusal of a list entry carries where the entry is, as data. The editor reads that, not the text, to name the entry the operator can reach.
- The data is one value. A plugin sends the same value in its verify answer.

The refusal value. It is declared once, among the plugin protocol's public
types, because a plugin outside the repository builds it. The config
package's error type holds the value and, in process, the cause as a Go error.

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| Entry | `entry` | list of words | The data path from the root to the refused entry, keys included: `bgp group g peer p`. It may hold no key, for a refusal of a container layer |
| Problem | `problem` | list of parts | What is refused, in the producer's words and order |
| Reason | `reason` | text | The cause, printed after the problem as `: <reason>` when set. In process the error type keeps the cause itself, so `errors.Is` and `errors.As` reach it |
| Why | `why` | list of parts | The second line of an operator error, when the producer states one |
| Fix words | `fix-text` | list of parts | The fix line in the producer's words, when the message prints one |
| Fix | `fix` | verb, setting, values | The editor command that ends the refusal: `set`, `deactivate` or `delete`, the setting path under the entry, and the value words; no value means the `<value>` placeholder. Only the editor prints it |

A part is literal words, or a reference to a path:

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| Words | `words` | text | Printed as it stands. Never rewritten |
| Path | `path` | list of words | An entry, or a setting, the message names: the refused entry, another entry, or the entry plus the setting |
| Shown | `shown` | number | How many trailing words of the path are printed; zero prints all |
| Separator | `separator` | text | Joins the printed words (a space, a slash); none spells them as an edit path |

The text of a refusal is its parts rendered in order, then the reason, then
the why and fix lines. A refusal that states why and fix answers as an
operator error with the same three lines.

The two wires each gain one optional field that holds this value:

| Wire | Field | JSON key | Meaning |
|------|-------|----------|---------|
| `config-verify` answer | Refusal | `refusal` | Present on a refused answer when the handler's error held a refusal. The `error` text stays. The SDK sets it to the refusal's rendering; the engine does not require the two to agree, and shows the refusal |
| `verify-failed` acknowledgment | Refusal | `refusal` | The refusal of the answer the bridge read |

A reader shows the refusal when one is present and within its bounds, and the
text otherwise.

### Before and after
- **Before:** `inactive: peer edge` beside `peer edge` whose export list names a loop-detection filter. `commit verify` prints `bgp peer edge filter export filters LOOP: export filter ... deactivate bgp peer edge filter export filters LOOP`, with no line. Run as printed, it deactivates the twin's reference, and the commit is refused again.
- **After:** the same check prints `bgp peer edge#1 filter export filters LOOP: ...`, on the active peer's line, with the fix `deactivate bgp peer edge#1 filter export filters LOOP`. `ze config validate` on the file prints `edge`, as today.
- **Before:** a dynamic group `ix` with a bad hold time prints `bgp/group ix: peer ix: invalid receive-hold-time ...`. **After:** `group ix: invalid receive-hold-time ...`.
- **Before:** the role plugin refuses the active twin with `bgp-role: peer edge ...`. **After:** in the editor, `bgp-role: peer edge#1 ...`, on the active peer's line.
- **Before:** a bus requirement the peer's own `bus` block narrows prints a fix in the words `add [ ... ] to <bus path> > bus > send > allow`. **After:** the fix is the `set` command under `bgp peer edge#1 bus`, and the bus path in the problem line stays `/bgp/peer/edge`.

### Refinements of the approved points
Each row is a detail the approved points do not state, with the producer text
that forces it.

| Refinement | Why the producers need it |
|------------|---------------------------|
| The message is ordered parts, where the points say words before and after the entry | P-8 prints the location twice, in the prefix and in the `deactivate` line. P-3 prints the group key and the peer key (`bgp/group g peer p`). P-4 names two peers. P-14 and P-16 name the entry in the problem and again in the fix. One before and after pair holds none of the four |
| The fix holds a verb and value words, where the points say a setting | P-8's fix is `deactivate <path>`, with no value. P-1's fix is `set <path> <value>` |
| The template parser's refusal reads `group g: <reason>` | Today it reads `bgp/group g: peer g: <reason>`: `groupTemplateError` rebuilds `peer <g>:` and the caller adds `bgp/group <g>:`. The points ask for one refusal and for the label `group g` |
| `validatePeerProcessCapsOnGraph` is a producer | It prints `peer <name> (<bus path>): <capability> requires an endpoint ...`, as the two bus requirement builders do, and the census had missed it |
| The whole refusal crosses the plugin protocol, where the points say a location | The editor never rewrites a text. With a location alone, the plugin's words would still name the twin. The parts cross, so the editor renders them again |
| The `verify-failed` acknowledgment changes too | The bridge keeps only the answer's error text (`runRPC`), publishes it as the acknowledgment (`emitVerifyFailed`), and the orchestrator prints it with `%s`. A field on the answer alone would reach nobody |
| On the web, the editor that staged the tree translates, and the content validator only keeps the refusal typed | `validateStagedTree` hands the validator the serialized tree, and the validator parses a tree of its own. The keys the operator reaches are those of the tree the editor holds |
| A bus requirement's fix becomes an editor command | A bus path is a value and is never rewritten, so a fix written in bus-path words cannot name the active entry. `ai/rules/user-facing-errors.md` asks for the exact command |

### Alternatives set aside
- Rewriting the text where every message passes. Set aside: a key can occur inside a value (a filter name, a bus path), so text cannot tell a location from a value.
- One refusal type per producer. Set aside: the editor would hold a central list of types, and a new producer would mean an edit there, against registration (`ai/rules/principles.md`).
- A function field that writes the message for a given path. Set aside: the plugin protocol carries the refusal, and a function does not cross it.
- Keeping `infra.BGPPeerRefusal` beside the new type. Set aside: two types for one fact (`ai/rules/no-layering.md`).
- Threading the group through every `peerRefusal` call site. Set aside: the resolved tree carries the group name, so the parser adds the step once where it returns.
- Handing the candidate's keys to the content validator. Set aside: the validator also answers `ze config validate` on a file, where no generated key exists, and the editor already holds the keys.

### Documents departed from
- `docs/guide/config-editor.md`, "Editor Commands": "A plugin's own refusal names the entry as written."
  - **Before:** the role plugin refuses the active `peer edge` written beside `inactive: peer edge`, and the editor prints `bgp-role: peer edge ...`. At the prompt, `edge` is the deactivated twin.
  - **After:** the editor prints `bgp-role: peer edge#1 ...`. A plugin that answers a plain text is still shown in its own words, and the page says both.

### Choices for Thomas
none

## Implementation Steps

1. **The type and the editor walk.** The value and the error type with their tests; the peer refusal type and `activePeer` deleted; the peer parser and the group template parser answer the new type; the editor walks joins and wraps, shows every member, translates the typed ones. One increment, because the old type is deleted first.
2. **The resolver and the peer walk.** Rows P-3 to P-6, P-8, P-10, P-11.
3. **The chain checks.** Rows P-7, P-9, P-13, P-14, with the policy package's signatures; the section walk's reference failures and tree validators.
4. **The files other sessions hold.** Rows P-12, P-15, P-16, with the bus requirement's command fix.
5. **The web door.** The content validator keeps the refusal typed; the editor that staged the tree walks it.
6. **The plugin verifiers.** Row P-17: each verifier answers the type from its in-process verifier.
7. **The protocol.** The answer's field and the SDK; the bridge and the acknowledgment; the transaction's error; the `commit failed:` line; the pages.
8. **The editor tests, the reload test and the guide.**

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC has an implementation and a test |
| Text preserved | Each converted producer has a no-twin test asserting the text it printed before |
| No text matching | No code reads a key out of a message; every translation starts from a path the refusal holds |
| Values untouched | A filter name or a bus path equal to an entry's name is printed as written |
| No second type | `infra.BGPPeerRefusal` and `activePeer` are gone, with no alias |
| Fix lines run | Each printed fix is run by an editor test that then reads the active entry and the twin |
| Both transports | A plugin's refusal reaches the editor from an in-process verifier and over the protocol |
| One value | The answer, the acknowledgment and the error type hold the same value, declared once |

### Deliverables Checklist
| Deliverable | Verification |
|-------------|--------------|
| Every census producer converted | `errors.As` unit per producer |
| Editor names the storage key on SSH and web | the twin units, the `.et` tests, the web-door test |
| A live plugin's refusal names the storage key at `commit` | the SDK, bridge, transaction and editor units, and the reload test |
| Guide and protocol pages updated | the pages read against the code |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Plugin-supplied refusal | A refusal off the wire is data: bounded in parts, words and length, free of control characters, and never used to address an edit without the operator running the fix. One over its bounds is dropped for the plugin's text (AC-11) |
| Operator error from outside | A refusal off the wire with an empty problem, why or fix is never handed to `opererr.New`, which panics on an empty part |
| Message content | A refusal prints no secret value it did not print before |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identity-default-hides-a-mapping.md` | 2026-12-05 | BGP config refusals at the editor prompt name the deactivated twin |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-11 all demonstrated
- [ ] The targeted tests for what changed pass, run by the main thread: `./le test unit pkg path` on `internal/component/cli/`, `internal/component/config/`, `internal/component/config/cli/`, `internal/component/config/transaction/`, `internal/component/bgp/config/`, `internal/component/bgp/reactor/`, `internal/component/policy/`, `internal/component/plugin/server/`, the plugin packages touched, `pkg/plugin/` and `cmd/ze/hub/`, the editor suite `./le test functional editor`, and the reload suite `./le test functional reload`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only
