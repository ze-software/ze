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

**Goal.** Every configuration refusal that names a list entry, and every fix
line of one, names the entry by the key the operator's own path reaches it by
(`edge#1` for the active twin), on every surface that shows it: the editor on
SSH, in `ze config edit`, on the console and on the web, a REST, gRPC or gNMI
configuration session, `ze config validate`, the answer of `request reload`
with the warning of `ze config set --reload` and `ze config deactivate
--reload`, and the daemon log. The BGP producers are the census below (rows
P-1 to P-19). The producers of the other subsystems, and the doctor findings
whose fix names a list entry, are found and converted in the last
implementation step (AC-15), so the goal has no remainder outside this spec.

**What the judge refused (2026-12-05).** The first design covered the editor
alone and called the text outside it "today's". The design judge refused it
on three points, each verified at the producer: the warning of `ze config set
--reload` is the same defect (B-1), the REST, gRPC and gNMI sessions address
entries by storage key and were not covered (B-2), and `ze config validate`
on a file does hold a generated key, because a repeat is stored under one
whatever the source (B-3). This revision answers them with one rule: a
refusal is readdressed once, by whoever holds the tree the operator's next
command addresses ("Refinements of the approved points").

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
it with its reason. No code is written. The judge refused the first design;
this revision owes a fresh verdict from a judge that did not write it, then
Thomas's `./le spec design approve` from his terminal. Three refinements
change what Thomas was shown and are named for him under "Choices for
Thomas": `ze config validate` and the reload answer name `edge#1`, the BGP
subsystem's verify stops wrapping an entry refusal in its generic operator
error, and the producers outside BGP are converted here.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress. -->

### Architecture Docs
- [ ] `docs/guide/config-editor.md`, "Editor Commands" - the paragraph on deactivated entries and the `fix:` lines the editor promises
  → Constraint: the active `peer edge` written after `inactive: peer edge` is `peer edge#1`, and a fix line sets the active peer, never its twin. The sentence that a plugin's refusal names the entry as written is rewritten by this spec.
- [ ] `docs/architecture/config/syntax.md`, "Entries written under one key" - which key each place holds for a repeat
  → Constraint: a repeat is stored under a generated key whatever its source, a file included: the first free `#N` in the order written. A path typed in the editor or the web UI, and every path a command takes (`ze config set <file> ...`), reaches an entry by its storage key; the printed file form shows the written key, so in a file both twins read `peer edge` and only the line tells them apart.
- [ ] `docs/architecture/config/transaction-protocol.md`, "Phase 1: Verify", "Event Payloads", "Operation verify phase" - how a live plugin's verify refusal travels
  → Constraint: a live refusal leaves the plugin in the `config-verify` answer and reaches the transaction as the `verify-failed` acknowledgment. Both carry one text today, so both change.
- [ ] `docs/architecture/cli/error-surface.md`, "The operator error" and "A fix is framed for where the operator types it" - how a refusal renders on each surface, and who writes an editor fix
  → Constraint: an operator error keeps its fix on the last line on every surface, a layer adds context to the first line only, and the unwind note of a refused reload takes a line of its own above the fix. A command's error answer carries a typed refusal only as the text of an operator error (`plugin.OperatorErrorResponse`): no other field carries one. An editor fix is a `cli.FixCommand` that `cli.FrameFix` writes for the operator's position.
- [ ] `ai/rules/user-facing-errors.md` - what a refusal owes its reader
  → Constraint: the fix is the exact command, alone on the last line.
- [ ] `ai/doors/system.md`, "Ze is a platform" - who builds a verify answer
  → Constraint: a third-party plugin cannot import `internal/`, so the value a plugin returns is declared under `pkg/`.

**Key insights:**
- The pruned tree is what validation must judge, so the translation happens after the refusal is made, where the candidate's keys are known.
- Only a typed location is safe to translate: a key can occur inside a value (a filter name, a bus path the daemon resolves).
- `candidateKeys.candidatePath` already walks any path by the schema, at any depth, with keys of several leaves, and holds no BGP word.
- A compiled-in plugin's refusal reaches the editor as a Go error from its in-process verifier. On a reload it crosses the plugin protocol like any other: the BGP subsystem's own verify is an `OnConfigVerify` handler, so every row of the census reaches a reload's reader through the `config-verify` answer, as a text today.
- The storage key is not an editor fact. Any reader of a text numbers its repeats the same way, so the daemon that loaded a file and the command that next opens it agree on `edge#1`. A session that holds a tree in memory is the one reader whose keys can differ, because it keeps the key of an entry after a sibling repeat is deleted.
- A reload knows who started it: a session's commit reloads as `reloadSourceCommit`, and `request reload` and SIGHUP as `reloadSourceSignal`.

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

Read for the judge's findings (2026-12-05, each by its producer):
`runValidationWithContext`, the `config-bgp-peer` diagnostic and
`sessionFixRefusal` (`internal/component/config/cli/cmd_validate.go`),
`cmdSetImpl` (`internal/component/config/cli/cmd_set.go`),
`configValidationHookWithStore` and `buildAPIShared` (`cmd/ze/hub/api.go`),
`ConfigSessionManager.SetSegments`, `Commit` and `commitSession`
(`internal/component/api/config_session.go`), the commit of a gNMI Set
(`internal/component/gnmi/set.go`), `EditorManager.commit`
(`internal/component/web/editor.go`), `newRequestReloadFunc`, `signalReload`
and the subsystem reload of `runReloadContext` (`cmd/ze/hub/main_reload.go`),
the BGP subsystem's `OnConfigVerify` handler and `wrapBGPVerifyErr`
(`internal/component/bgp/plugin/register.go`), `FixCommand` and `FrameFix`
(`internal/component/cli/fix_frame.go`), `RefusedValue`
(`internal/component/config/yang/refusal.go`), `ParseBusBlockFromMap`
(`internal/component/plugin/bus_config.go`), `diagnoseMissingReceive` and
`diagnoseMissingSend` (`bus_requirements.go`), `checkPeerBFDProfiles`
(`internal/component/bgp/reactor/peer_bfd.go`),
`refuseLinkLocalCapabilityWithoutAddress`
(`internal/component/bgp/plugins/llnh/llnh.go`), `findInvalidASSets` and the
fix builders above it (`internal/component/bgp/plugins/filter_irr/config.go`),
and the `cmdShowErrors` lines that print `Reload errors:`
(`internal/component/cli/model_commands_commit.go`).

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
| P-6 | the bus sources `/bgp/group/<g> > bus` and `/bgp/group/<g>/peer/<p> > bus` handed to the bus block parser (`peers.go`) | a source string in the parser's refusals. `ParseBusBlockFromMap` takes it as `location` and only prints it, so it is a location, not a value the bus resolves (AC-9) | Design |
| P-7 | `validateFilterPolicies`, `validatePolicyLayer` (`redistribution.go`), through `policy.ParseChainFinal` and `policy.ExtractChain` | the paths `bgp`, `bgp/group/<g>`, `bgp/group/<g>/peer/<p>`, `bgp/peer/<p>` | Design |
| P-8 | `validateExportPolicyReferences` (`peers.go`) | `<edit path of the reference>: export filter <f> is only supported on import ...`, then `top`, `deactivate <the same edit path>`, `commit now` | Design |
| P-9 | `validateChainNames` and its callees (`peers.go`, `statement_checks.go`, the policy package's chain checks) | the context `peer <name> import filters` or `peer <name> export filters` | Census |
| P-10 | the connection-mode check of `buildPeerPopulationsWithResolved` (`peers.go`) | `peer <name>: connect and accept cannot both be false` | Census |
| P-11 | `patchRoutes`, `patchStaticRoutes` (`peers.go`) | `peer <name> routes: ...`, `peer <name> static route <r>: ...`, `peer <name> VPN route <r> requires at least one label`. A grouped peer takes routes from its group's layer and from its own, and both are reported under the peer's name; the refusal's entry is the layer the route is written on, so a route of the group's layer holds the group's path | Census; the dynamic-group call read |
| P-12 | `insertionHolds`, `requiredInsertionRefusal` (`filter_insertion.go`) | `peer <name>: filter insertion <f>: ...`, `peer <name>: the <direction> filter list names <f> ...` | Design for the second |
| P-13 | `compileLibraryChains` (`library_chains.go`) | `peer <name> import filters: ...`, `peer <name> export filters: ...` | Design |
| P-14 | `statementRSImportPrependError`, `statementNoPrependImportError` (`statement_checks.go`) | an operator error whose problem and fix both name `peer <name>` or `group <g>` (`peerOrGroupLabel`) | Design |
| P-15 | `hasFlowSpecFamily` (`flowspec_binding.go`) | `peer <name>: configured family "<f>" is not registered` | Design |
| P-16 | `missingReceiveRequirementError`, `missingSendRequirementError`, `validatePeerProcessCapsOnGraph` (`bus_requirements.go`) | an operator error: `... peer "<name>" (<bus path>) ...`. A narrowing on the peer's side gets a fix in words (`add [ <messages> ] to <bus path> > bus > send > allow`, `add <endpoint path> to <bus path> > bus > send > to`), whatever block wrote it; a narrowing on the endpoint's side already gets a command (`set bus endpoint <name> receive allow <messages>`). The capability check's fix is words: `ensure an endpoint can send ... and remove any restrictive receive > from or send > allow block` | Design |
| P-17 | the verifiers of the BGP plugins: `bgp-gr` (`peer <name>: graceful-restart ...`), `bgp-watchdog` (`peer <name> watchdog <w>: ...`), `bgp-role` (`bgp-role: peer <name> ...`), `bgp-rs`, `bgp-llnh` and `bgp-filter-irr` | the peer's name in a plugin refusal. `bgp-llnh` (`refuseLinkLocalCapabilityWithoutAddress`) prints `peer <name>: session capability link-local-nexthop requires session link-local, ...` and registers `OnConfigVerify` only, so it refuses at a reload and never at `commit verify`. `bgp-filter-irr` (`findInvalidASSets`, in-process) names `peer <name>` or `group <g>` with the fix `set bgp [group <g>] peer <name> session irr as-set <as-set>`, and its refresh fixes (`refreshGrantFix`, `routeRefreshFix`) are `set bgp [group <g>] peer <name> ...` lines too | `bgp-llnh` and `bgp-filter-irr` read, Design; the first three seen by search; `bgp-rs` not read |
| P-18 | `checkPeerBFDProfiles` (`reactor/peer_bfd.go`), reached from the BGP subsystem's verify | `peer <address>: connection bfd: ...`: it names the peer by its remote address, not by its key | Design |
| P-19 | the policy absence warnings (`infra.BGPPolicyAbsence`: an owner `peer <name>` or `group <name>` and a fix, both as text), shown by `ze config validate` and by the editor | a warning whose fix is an editor command naming the entry | type read; its producer and the editor's use not read (A-16) |

Searched and set aside (2026-12-05, `grep` for `peer %s` and `group %s` in an
error or a fix under `internal/component/bgp/plugins` and `internal/plugins`):
`bgp-rib`, `bgp-bmp` and the peer command plugin name a peer in a runtime
answer, not in a configuration refusal. `bgp-epe`, `bgp-rpki`,
`bgp-adj-rib-in` and `bgp-ls-export` have no hit. `bgp-filter-community`
(a `peer`/`group` label and a doctor fix `set bgp [group <g>] peer <name>
blackhole ...`) and `bgp-softver` (`peer <address>: ...`) were seen by search
and not read (A-15).

A dynamic group is named `peer <g>` by rows P-9 to P-13 and P-15. They loop
over the peer settings, where a dynamic group's settings carry the group's
name as their name. `peerOrGroupLabel` and `peerConfigPathPrefix` already tell
a standalone peer, a grouped peer and a dynamic group apart from the settings.

**The surfaces.** Where a refusal of the active twin is shown today, what the
reader does next, and so which key is right. Every row was read at its
producer.

| Surface | What it prints today | The reader's next step | Right key |
|---------|----------------------|------------------------|-----------|
| The SSH editor, `ze config edit`, the console of `ze start --cli`: `commit verify`, `commit` | the engine's words with `edge`, except a lone typed peer refusal | types a path at the prompt | the storage key of the session's tree |
| The same sessions, a `commit` refused by the reload: the `commit failed:` line, and `Reload errors:` in `show \| errors` (`Editor.notifyReload` keeps the text in `lastReloadError`) | the reload's text with `edge` | types a path at the prompt | the storage key of the session's tree |
| The web editor: `commit verify`, and a commit refused at validation (`validateStagedTree`) or by the reload (`EditorManager.commit` returns the hook's error; the editor never sees it) | `validation: config validation failed: ...` or the reload's text, with `edge` | types a path in the web terminal, or opens the entry | the storage key of the session's tree |
| A REST or gRPC configuration session, and a gNMI Set (`ConfigSessionManager.Commit`) | `commit validation: config validation failed: ...` or `commit runtime reload failed: ...`, with `edge`; gNMI wraps it as `commit: ...` | sends a path to the same manager, which reaches an entry by its storage key (`SetSegments`) | the storage key of the session's tree |
| `ze config validate` on a file | the engine's words under the `config-bgp-peer` code, with `edge` and no line; P-8's lines `top`, `deactivate bgp peer edge ...`, `commit now` included | opens the file, where both twins read `peer edge`, or runs `ze config set <file> ...` or `ze config edit -f <file>`, which take the storage key | the storage key of the file as parsed, with the line of the active entry |
| The answer of `request reload`, from any caller (`handleDaemonReload`: `reload failed: <text>`), and SIGHUP in the log | the reload's text with `edge`; for a BGP refusal, inside the operator error of `wrapBGPVerifyErr` with the fix `show configuration bgp` | opens the editor or runs `ze config set <file> ...` | the storage key of the file the daemon loaded |
| `ze config set --reload`, `ze config deactivate --reload` (`notifyDaemonReload`) | `warning: could not notify daemon: reload failed: <text>`, with `edge`. The command validates nothing before it saves, and the text is the error of an SSH exec | runs `ze config set <file> ...` again | the storage key of the file, which the daemon that loaded it also holds |
| The daemon at start, in the log | the load's text with `edge` | opens the editor or the file | the storage key of the file as parsed |

**Behavior to preserve:** a configuration with no deactivated twin keeps every
message as it reads today, byte for byte, on every surface of the table
above. The exceptions, each with its acceptance criterion: the dynamic
group's label (AC-6), the bus requirement's fix (AC-7), the frame the BGP
subsystem's verify put around a refusal on a reload (AC-16), and the line
`ze config validate` gains (AC-14).

**Behavior to change:**
- A refusal that names a list entry names the entry by the storage key on every surface of the table above, and its line is the entry's line wherever the surface prints lines.
- A refused reload names the storage key in its answer, in the `--reload` warning, in the `commit failed:` line, in `Reload errors:` and on the web and API commit.
- A `fix:` line of such a refusal addresses that key. The `deactivate` line of an export filter that only runs on import deactivates the active entry's reference.
- A refusal one layer wraps, or one of several joined refusals, is translated like a lone one. Members that name no entry are still shown.
- A message about a dynamic group calls it `group g`.
- A bus requirement's fix is an editor command, addressed to where the narrowing is written: the peer's `bus` block, its group's, or the `bus participant` entry.
- A plugin's refusal of an entry carries the refusal as data, and its reader translates it the same way: at `commit verify` from the in-process verifier, and at a reload from a live plugin through the plugin protocol.
- The BGP subsystem's verify passes an entry refusal through as it passes an operator error, so a reload shows the refusal's own words and fix.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Typed peer refusal | `infra.BGPPeerRefusal` (`internal/component/config/infra/bgp.go`), built by `peerRefusal` (`internal/component/bgp/reactor/config.go`) | Carries a refusal of one peer as a value naming the peer, its reason and the setting that ends it | replaces: one type for every entry, at any depth, in the config package. The peer type is deleted, not kept beside it |
| Editor translation of one peer | `engineRefusalIssue`, `activePeer` (`internal/component/cli/validator.go`) | Readdresses a lone typed peer refusal by searching the bgp peer and group lists by name | replaces: the walk reads every typed refusal in the error and translates its paths by the schema; `activePeer` and its BGP words leave the editor |
| Schema walk to the storage key | `candidateKeys.candidatePath`, `entryAddress` (`internal/component/cli/validator_candidate_keys.go`) | Rewrites any setting path to the keys the candidate stores, and answers the deepest entry's written key and repeat. It imports the config package alone and holds no editor word | extends: it becomes the one translation for every refusal, the deepest address gives the line, and it moves to `internal/component/config`, beside `PruneInactive`, so that the loader and `ze config validate` record the keys of the text they prune and use the same walk |
| Translation of a section value refusal | `candidateRefusal` (`internal/component/cli/validator.go`) | Readdresses the path of a `yang.ValidationError` on the value-refusal branch of `sectionErrors` | extends: applied to every section failure that carries a path |
| Value refusal | `configyang.ValidationError` with `RefusedValue.Path`, `Correction`, `WithFix` (`internal/component/config/yang/refusal.go`) | The schema's refusal of one leaf's value: the setting path, the accepted values, a correction, and a fix a frame sets | extends, not duplicated: it stays the refusal of a value the schema judged, and the entry refusal is the refusal of an entry a judge made. Both answer the one readdress operation, which for the value refusal is what `candidateRefusal` does today, so one walk serves both and no judge builds a value refusal by hand |
| Editor fix command | `cli.FixCommand`, `cli.FrameFix` (`internal/component/cli/fix_frame.go`; `error-surface.md`, "A fix is framed for where the operator types it") | Holds a proposed command as a verb, a position and words with marked placeholders, and writes it for the operator's position, once for every editor surface | extends: an entry refusal's typed fix, once readdressed, becomes a `FixCommand` from the root and is written by `FrameFix`, as `engineRefusalIssue` does for a peer today. No second writer of a fix line is added |
| Operator error wrap of the BGP verify | `wrapBGPVerifyErr` (`internal/component/bgp/plugin/register.go`) | Passes an operator error through and wraps any other error of the BGP subsystem's verify as `BGP configuration verification failed`, with the fix `show configuration bgp` | extends: it passes an entry refusal through too, so one refusal reads the same at `commit verify` and at a reload, and its own fix is the only fix line |
| Unwind note of a refused reload | `withUnwind`, `unwoundError` (`cmd/ze/hub/reload_unwind.go`) | Adds the unwind steps that failed: in parentheses after a one-line refusal, on a line of their own above the fix of an operator error | extends: it answers the readdress operation by readdressing the refusal it holds and keeping its steps, so its shape is unchanged |
| Reload source | `reloadSource`, `signalReload`, `doReloadContext` (`cmd/ze/hub/main_reload.go`) | Tells a reload a session's commit started from one `request reload` or SIGHUP started, to promote the candidate by the right rule | extends: the same fact decides who readdresses a refusal: the reload itself for `reloadSourceSignal`, the session's editor for `reloadSourceCommit` |
| Reload error of a session | `Editor.notifyReload`, `lastReloadError`, `cmdShowErrors` (`internal/component/cli`) | Keeps the text of the last refused reload and prints it under `Reload errors:` in `show \| errors` | extends: the text kept is the readdressed rendering, so the `commit failed:` line and `show \| errors` agree |
| Configuration session of the API | `ConfigSessionManager`, `ConfigEditor` (`internal/component/api/config_session.go`), built by `buildAPIShared` (`cmd/ze/hub/api.go`) | Holds one editor per REST, gRPC or gNMI session, validates its working content through a hook and reloads through a hook | extends: `ConfigEditor` gains the readdress operation, and `Commit` asks the session's editor for both errors |
| Web commit | `EditorManager.commit` (`internal/component/web/editor.go`) | Stages the user's candidate, calls the reload hook itself and returns the hook's error as it is | extends: it hands the hook's error to the user's editor, through the editor contract, before it returns it |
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
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "the generated key reaches the repeat" | agrees | The design relies on it: a message and a fix line name the storage key, on every surface |
| `docs/architecture/config/syntax.md` | Entries written under one key | `internal/component/config` | "A later one is stored under a generated key, the written key followed by `#N` with the first free N" | agrees | The design relies on it twice. A file holds a generated key like any other source, so `ze config validate` and a reload with no session name it. And two readers of one text number its repeats alike, which is why the daemon's keys are the keys of the command that next opens the file |
| `docs/architecture/cli/error-surface.md` | The operator error | `internal/component/cli` | "no other field and no second constructor carries a typed refusal into the answer" | agrees | The answer of `request reload` keeps its status and its text. The reload readdresses the refusal before `handleDaemonReload` renders it, so the text the `--reload` warning prints names the storage key and no field is added |
| `docs/architecture/cli/error-surface.md` | The operator error | `internal/component/cli` | "The fix is always the last line, so a layer that prepends context to line 1 never moves it." | agrees | A readdressed refusal keeps each layer's words on its first line and one fix line, last. The BGP subsystem's verify stops adding a second operator error around an entry refusal, which would have put two fix lines in one text (AC-16) |
| `docs/architecture/cli/error-surface.md` | The operator error | `internal/component/cli` | "reports those failures on a line of their own" | agrees | `unwoundError` keeps that shape and answers the readdress operation with the refusal it holds |
| `docs/architecture/cli/error-surface.md` | A fix is framed for where the operator types it | `internal/component/cli` | "`cli.FrameFix` writes it for the operator's position, once, for every editor surface" | agrees | A typed fix of an entry refusal is a `cli.FixCommand` from the root, written by `FrameFix`. A surface with no editor prints the refusal's fix words and frames nothing |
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
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/config` | "What is written on the participant and what is written in the" | agrees | The compile and its refusal of a disagreement are not touched. The design relies on the two places: a requirement's fix addresses the place the narrowing is written, the participant's own block or the `bus` section's entry (AC-7) |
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
- A REST or gRPC client commits a configuration session, or a gNMI client sends a Set: `ConfigSessionManager.Commit`.
- With no session: the operator runs `ze config validate <file>`, `request reload`, `ze config set <file> ... --reload` or `ze config deactivate <file> ... --reload`, sends SIGHUP, or starts the daemon.

### Transformation Path
1. The editor clones the candidate, records where each list entry sits (`recordCandidateKeys`) and prunes the clone (`activeTree`). The web door's editor does the same over the tree it staged.
2. The judges read the pruned configuration: the BGP peer resolution through `infra.ValidateBGPPeers`, the section walk, the in-process plugin verifiers, and on the web the content validator, which parses the serialized text and prunes it the same way.
3. A judge that refuses a list entry answers an entry refusal: the path of the entry in the tree it read, the message as parts, and the fix as a verb, a setting and its values. A layer above it wraps it or joins it with others. The content validator keeps each such refusal reachable in its answer, as it keeps a value refusal today.
4. The editor walks the error it gets back: every joined member, through every wrap. For an entry refusal it rewrites each path through `candidatePath`, renders the message again, takes the line from the deepest entry's address and builds the typed fix command from the readdressed path. Any other member is shown in its own words.
5. On a `commit` the daemon runs the transaction. A plugin that refuses the candidate, the BGP subsystem included, answers `config-verify` with the refusal beside its text. The transaction bridge keeps it, the `verify-failed` acknowledgment carries it, and the orchestrator's error holds it. A reload a session's commit started (`reloadSourceCommit`) returns that error as it was made. The session's editor readdresses it as in step 4: the SSH editor in `notifyReload`, which keeps the readdressed text for `Reload errors:` and returns it for the `commit failed:` line; the web commit by handing the hook's error to the user's editor; the API session by asking its editor.
6. `ze config edit` beside a running daemon is such an edit session: it opens an interactive session on the daemon that owns the configuration (`runStoredEditor`, `sshclient.RunInteractive`), so its editor runs in the daemon and steps 1 to 5 hold for it. `ze config edit -f` edits a loose file with no reload function, so its `commit` reaches no live plugin.
7. A REST or gRPC configuration session and a gNMI Set hold an editor each (`ConfigSessionManager`). `Commit` validates the working content through the daemon's hook, then reloads through the commit hook. It asks the session's editor to readdress the error of either before it wraps it, so the answer of the API names the key the next request of that session addresses.
8. Where no session holds a tree, the code that parsed the text readdresses, with the keys of its own parse, recorded before it prunes:
   - `ze config validate` on a file (`runValidationWithContext`) readdresses each refusal before it becomes a diagnostic, and the diagnostic takes the line of the entry. `ValidateContentWithContext`, which the session doors call over the same walk, does not: it keeps each refusal as made, for the session's editor (step 4).
   - The loader (`LoadConfig`) records the keys before it prunes and hands the record on, with the tree it parsed and with a refusal of its own. It readdresses nothing itself, because it does not know who started the load.
   - A reload that `request reload` or SIGHUP started (`reloadSourceSignal`) readdresses the refusal it is about to return, the loader's or its transaction's, with that record. A reload a session started (`reloadSourceCommit`) does not. `handleDaemonReload` then builds `reload failed: <text>` from a text that already names the storage key, and `ze config set --reload` prints that text in its warning. No field is added to the command's answer.
   - The daemon at start readdresses the loader's refusal the same way before it logs it.
9. A refusal is readdressed once. The error type records that its paths hold storage keys, and a holder that meets such a refusal shows it as it is.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| BGP engine to always-on config code | the error of `infra.ValidateBGPPeers`; the error type lives in `internal/component/config`, which the engine already imports | No |
| Plugin to engine, in process | the Go error of an `InProcessConfigVerifier` | No |
| Plugin to engine, over the protocol | the `config-verify` answer, then the `verify-failed` acknowledgment | No |
| Engine to edit session | the error the hub's reload function returns, in process: the SSH service hands each session a function that calls the configuration owner's `Reload` directly, and the console of `ze start --cli` gets the same owner's (read in `cmd/ze/hub`, 2026-12-05). What `Reload` wraps below that call is A-8 | No |
| Engine to web commit | the Go error of the reload hook `EditorManager.commit` calls, in process (read 2026-12-05); the manager hands it to the user's editor | No |
| Editor to web | the editor that staged the tree walks the injected validator's error | No |
| Engine to API session | the Go errors of the validation hook and of the commit hook `ConfigSessionManager.Commit` calls, in process; the manager hands each to the session's editor | No |
| Daemon to a caller with no session | the text of `reload failed: <error>` in the answer of `request reload`, over any transport, SSH exec included. The reload readdressed the error before `handleDaemonReload` rendered it, so nothing typed crosses | No |
| Loader to reload | the record of keys of the text the loader parsed, handed on with the parsed tree (A-13) | No |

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
- The answer of `ze-plugin:system-daemon-reload` (`request reload`), which `handleDaemonReload` builds as `reload failed: <error text>`. Its shape stays: a status and a text, and `error-surface.md`, "The operator error", allows a command's answer no other carrier of a refusal. What changes is the text, which the reload has readdressed before the handler renders it (step 8 of the transformation path). Its readers are the operator who typed `request reload`, REST's convenience route, and `ze config set --reload` and `ze config deactivate --reload`, which send it over SSH after they saved (`notifyDaemonReload`) and print a failure as a warning. `ze config edit` beside a running daemon does not read it: its editor runs in the daemon, where the reload is a Go call. `newSocketReloadNotifier`, which reads that answer from the API socket, has no caller outside its test.

### Integration Points
- `infra.ValidateBGPPeers` and `config.ValidateCustomSections`: unchanged signatures, richer errors.
- `config.VerifyPluginConfigTransition`: relays an in-process verifier's refusal as the Go error it returned.
- `Editor.validateStagedTree`, `VerifySession` and the draft save that calls the injected validator: walk the validator's error with the keys of the tree the editor holds.
- `Editor.notifyReload` and the `commit failed:` line: walk the reload function's error the same way, and keep the readdressed text for `show | errors`.
- `EditorManager.commit` and `ConfigSessionManager.Commit`: hand the errors of their hooks to the editor they hold. The editor contract of each (`contract.Editor`, `api.ConfigEditor`) gains the one operation, which `cli.Editor` answers.
- `LoadConfig` and `runValidationWithContext`: record the keys before `PruneInactive`. `runValidationWithContext` readdresses with them for `ze config validate`; `LoadConfig` hands the record to its caller.
- `signalReload` and the daemon's start: readdress the refusal they return or log, with the loader's record.
- `Plugin.configVerifyCallback`: matches the refusal in the handler's error (the public contract, under "What changes").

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
| A-7 | The compiled bus can answer, for a rule that narrows, the configuration path of the block it is written in: the peer's `bus` block, its group's, or a `bus participant` entry | `diagnoseMissingReceive` and `diagnoseMissingSend` read the rule's origin (`AllowOrigin.Sources`, `ToOrigin.Sources`) as printed strings and fall back to the peer's bus path; the bus schema gives `bus endpoint` and `bus participant` the same `participant-bus` grouping the peer and group blocks use. The origin type itself was not read | The compiled bus's origin gains the path of the block, in the same step | reading the origin type of `pluginserver.CompiledBus` | unvalidated |
| A-8 | Every wrap between the orchestrator's error and the reload a session calls keeps the chain (`%w`) | read 2026-12-05 in `runReloadContext`: the load, the subsystem reload and the later steps wrap with `%w` and `withUnwind`, whose `Unwrap` answers the refusal; the orchestrator's own line uses `%s` and changes with this spec. The plugin server's path between the orchestrator and `runReloadContext` was not read | Each wrap on that path changes to keep the chain, in the same phase | reading the plugin server's reload from the orchestrator's error up, and `TestSessionReloadErrorHoldsRefusal` | unvalidated |
| A-13 | The loader can record the keys of the text before it prunes and hand the record on with the tree it parses, and `signalReload` can reach it when the transaction refuses | `LoadConfig` calls `PruneInactive` on the tree it parsed (`loader.go`), and the reload's loader returns that parse to `runReloadContext`; the result type was not read | The reload parses the staged text once more, on the refusal path only, to make the record | reading `LoadConfigResult` and `diskConfigLoaders` | unvalidated |
| A-14 | A session door's tree and a fresh parse of its text number the repeats alike, except after a sibling repeat is deleted in the session | `Editor.WorkingContent` writes the set form with its record lines only for a session with metadata, and the hierarchical form otherwise, which a parser numbers again by the first free number (`syntax.md`, "Entries written under one key") | The session's editor is the one that readdresses for every session door, which is what the design already says; the assumption only explains why the content validator does not do it | the API session test with a twin after a deleted repeat | unvalidated |
| A-15 | `bgp-filter-community` and `bgp-softver` name a peer or a group in a configuration refusal or in a fix | seen by search, not read | Each leaves the list of step 6, or joins step 9 when the hit is a doctor finding | reading both | unvalidated |
| A-16 | The policy absence warnings name the entry by the key of the pruned tree, and the editor shows them without readdressing | `infra.BGPPolicyAbsence` holds its owner and its fix as text; its producer and the editor's use were not read | Row P-19 leaves the census | reading the producer and the editor's warning path | unvalidated |
| A-12 | The functional harness can drive an editor session of a running daemon, `commit` included, and read what the session prints | not read; the compiled fixtures run single commands over SSH against a daemon under test | The session's path is proven by `TestSessionReloadErrorHoldsRefusal` and `TestCommitFailedNamesActiveTwin` together, and the harness gains the session driver in the same phase | reading `docs/functional-tests.md` and the fixture helpers under `internal/test/fixture` | unvalidated |
| A-11 | The web commit gets the reload's error as a Go error, in process, where the editor that staged the tree can walk it | read 2026-12-05: `EditorManager.commit` calls the hook under the user's editor lock and returns its error as it is, so the editor is in hand and never sees the error today | - | that read | validated |
| A-9 | The package that holds the orchestrator may build the config package's error type without an import cycle | `go list -deps`, 2026-12-05: `internal/component/config` does not reach `internal/component/config/transaction`, and the transaction package does not reach the config package. The config package already reaches `pkg/plugin/rpc`, where the value is declared, and `pkg/plugin/sdk` does not reach the config package | - | that command | validated |
| A-10 | No `.ci` file embeds a program that writes a `config-verify` answer of its own | `grep -rnE 'config-verify\|verify-failed' test --include='*.ci'`, with the comment lines removed, prints nothing: every `.ci` line that names either wire is a comment | Each such program is one more writer row, preserved as a text answer | that search, 2026-12-05 | validated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A converted message differs from today's by a byte | a test or `.ci` fixture pinning the text goes red | every producer gets a no-twin unit asserting today's text |
| R-2 | Files of the BGP config package and the editor validator carry another session's uncommitted edits | `git status --short` on the file | re-read right before each edit; report a file mid-rewrite instead of fighting it |
| R-3 | A wrapper nobody listed hides a typed refusal | a twin test still names `edge` | the editor walk handles `errors.Join` and `%w` generically; each known wrapper has a test |
| R-4 | The new label of a dynamic group reaches a pinned fixture | red in the BGP config or functional suites | each changed expectation is listed for the test judge |
| R-5 | A plugin sends a refusal that names a path the candidate does not hold, or one built to mislead | the walk does not find the entry | the refusal is shown with the paths the plugin gave, and a refusal over its bounds is dropped for the plugin's text (AC-11) |
| R-6 | The text and the refusal of one answer disagree | a reader that ignores the field shows another sentence | the text is the handler's whole error, which holds the refusal's rendering; the page says the engine shows the refusal when one is present |
| R-7 | A refusal is readdressed twice, or by the wrong holder | a session's message names a key its tree does not hold | the error type records that it was readdressed; `TestSignalReloadReaddressesRefusal` asserts both reload sources; the API test runs after a deleted sibling repeat |
| R-8 | The census of step 9 is larger than one work package | the census table grows past what one agent converts | the agent says so and the main thread cuts step 9 again; no producer is left out to fit |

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
| `show \| errors` after that refused `commit` | → | `notifyReload`, `lastReloadError`, the `Reload errors:` block | `TestShowErrorsReloadNamesActiveTwin`, beside the headless editor tests |
| `ze config set --reload` on a file that holds the twin, beside a running daemon whose BGP verify refuses the active entry | → | `notifyDaemonReload`, `handleDaemonReload`, `signalReload`, the loader's record of keys | `test/reload/set-reload-warning-names-entry.ci` |
| `request reload` typed at the daemon's CLI on the same file | → | `handleDaemonReload`, `signalReload` | `test/reload/request-reload-refusal-names-entry.ci` |
| a REST configuration session that sets the active twin and commits, refused at validation | → | `ConfigSessionManager.Commit`, the validation hook, the session editor's readdress | `TestAPISessionCommitValidationNamesActiveTwin`, beside the configuration session tests |
| the same session, refused by the reload hook with a transaction error that holds a refusal | → | `ConfigSessionManager.Commit`, `commitSession`, the session editor's readdress | `TestAPISessionCommitReloadNamesActiveTwin`, beside the configuration session tests |
| a gNMI Set on the active twin, refused at commit | → | the gNMI Set's commit, `ConfigSessionManager.Commit` | `TestGNMISetCommitNamesActiveTwin`, beside the gNMI Set tests |
| a REST commit through the session manager the hub builds | → | `buildAPIShared`, `configValidationHookWithStore`, `ValidateContentWithContext` | `TestAPISharedCommitNamesActiveTwin`, beside the hub's API tests |
| `ze config validate` on a file that holds the twin | → | `runValidationWithContext`, the record of keys, the `config-bgp-peer` diagnostic | `test/parse/validate-inactive-twin-names-storage-key.ci` |
| a web commit whose reload hook returns a transaction error that holds a refusal | → | `EditorManager.commit`, the user's editor | `TestWebCommitFailedNamesActiveTwin`, beside the web editor manager tests |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | In the editor, `inactive: peer edge { ... }` then an active `peer edge { ... }` (stored `edge#1`), standalone and inside a group, refused by each of the rows P-1 to P-16 and P-18, and warned about by row P-19 | Every message names `peer edge#1`, its line is the active entry's line, and every `fix:` line, the `deactivate` line included, run as printed, changes the active entry and leaves the twin as it was | The same configuration without the twin keeps naming `peer edge`, because there the written key and the storage key are equal |
| AC-2 | A dynamic group written beside a deactivated twin (`g#1`) that the template check or the template parser refuses | The refusal names `group g#1`, once, and its fix line acts on the active group | None beyond AC-1's |
| AC-3 | The configuration of AC-1 committed, or checked with `commit verify`, through the web commit door, or committed through a REST or gRPC configuration session or a gNMI Set | The refusal names `edge#1` in the message and in every fix line, as the SSH editor does for the same candidate. A path the client then sends with that key reaches the active entry | The frame around the findings stays, because it is each door's own: `validation: config validation failed:` on the web, `commit validation: config validation failed:` on the API, with `commit:` before it on gNMI |
| AC-4 | A compiled-in plugin's verifier refuses the active entry of AC-1 during `commit verify` or `commit` in the editor | The message names `edge#1`, and `docs/guide/config-editor.md` says so | A plugin whose verifier answers a plain error is shown in its own words, because nothing in a text says which entry to address |
| AC-5 | Any refusal of this spec on a configuration with no twin, on every surface of "The surfaces" | The text is today's, byte for byte. P-8 keeps its three lines `top`, `deactivate <path>`, `commit now` as it prints them today, so no fix of it is framed again | A dynamic group is named `group g` where it was named `peer g` (AC-6); a bus requirement's fix is a command (AC-7); `ze config validate` adds the entry's line (AC-14); a reload shows a BGP entry refusal without the frame `BGP configuration verification failed` (AC-16); a typed fix shown in the editor is framed for the operator's position by `FrameFix`, as the peer refusal's fix is today |
| AC-6 | A dynamic group refused by a chain, route, filter-insertion, family or connection-mode check, or by the template parser | The message names `group g`, never `peer g` | None |
| AC-7 | A bus requirement that a block narrows, written on the peer, on its group or on a `bus participant` entry; and a capability that needs a sending endpoint (`validatePeerProcessCapsOnGraph`) stopped by such a block | The fix is the editor command that widens the block where it is written: `set bgp [group <g>] peer <p> bus send allow <messages>` for the peer's own block, `set bgp group <g> bus ...` for an inherited one, `set bus participant <path> ...` for a participant entry, each addressed by storage key. The capability check reuses the send requirement's diagnosis and prints the same command | An endpoint-side fix already is a command and stays. Where no endpoint sends the message at all, the capability check keeps its words `ensure an endpoint can send ...`, because no single command adds an endpoint the operator has not named; the clause about removing a block leaves it |
| AC-8 | Several joined refusals, one of which names an entry | Each is shown; the one naming an entry is translated; none is dropped | None |
| AC-9 | A refusal whose value holds the entry's name: a filter named `edge`, a bus path the daemon resolves (`/bgp/peer/edge` as a participant, a destination or a source of a rule) | The value is printed as written | A string that only says where a block is written (the bus block parser's `/bgp/group/g/peer/p > bus`, the `narrowed by` origin of a requirement) is a location, not a value: it is a path part and names the storage key |
| AC-10 | A session of a running daemon (SSH, `ze config edit` beside a running daemon, the console of `ze start --cli`, the web commit, a REST or gRPC session, a gNMI Set) commits the candidate of AC-1, and a verify of the reload refuses the active entry with a refusal that crossed the plugin protocol: the BGP subsystem's, or `bgp-llnh`'s, which refuses nowhere else | The commit's failure message names `edge#1`: the `commit failed:` line and the `Reload errors:` block of `show \| errors` on SSH, the commit answer on the web and on the API. Its fix line, run as printed, changes the active entry | A plugin that answers a text only is shown in its words |
| AC-12 | A file that holds the twin of AC-1, reloaded with no session: `request reload`, SIGHUP, `ze config set --reload`, `ze config deactivate --reload`, and the daemon's start | The answer `reload failed: ...`, the warning `warning: could not notify daemon: reload failed: ...` and the log line name `edge#1`, the key `ze config set <file> ...` and the editor reach the active entry by. The answer of `request reload` keeps its shape: a status and a text | A plugin that answers a text only is shown in its words |
| AC-14 | `ze config validate` on a file that holds the twin of AC-1, refused by a row of the census | The finding names `edge#1`, carries the line of the active entry in the file, and P-8's `deactivate` line addresses `edge#1` | The same file without the twin keeps naming `edge`; it gains the line |
| AC-15 | A verifier, a section check or a doctor finding outside BGP whose refusal or fix names a list entry (for example the interface MTU refusal with `set interface ethernet <name> mtu <n>`), on a configuration with a twin of that entry | It answers the entry refusal, so every surface of this spec names the storage key. Each producer the census of step 9 finds has a twin unit test | A producer whose message names no list entry |
| AC-16 | A refusal that a layer wraps: `reload:`, `plugin <name> verify failed:`, `validation:`, `commit validation:`, `commit runtime reload failed:`, the unwind note of a refused reload, and the BGP subsystem's verify | The first line keeps each layer's words in their order, then the refusal's problem, readdressed. The unwind note keeps its place: in parentheses after a one-line refusal, on a line of its own above the fix otherwise. There is one `fix:` line, the refusal's own, and it is last. The BGP subsystem's verify adds nothing around an entry refusal | An error that holds no entry refusal keeps the operator error of `wrapBGPVerifyErr` |
| AC-11 | A `config-verify` answer whose refusal is over its bounds, holds a control character, or has no problem | The reload is refused as before, and the plugin's text is shown; the refusal is dropped and never rendered | None |
| AC-13 | A Go plugin that imports only `pkg/plugin/sdk` and `pkg/plugin/rpc`, run as another process, whose verify handler returns the public refusal value, alone or wrapped with `%w` | Its `config-verify` answer carries the refusal beside the text, and a reload names the storage key as it does for an in-tree plugin | A handler that returns any other error answers the text alone |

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
| sdk: a verify handler that returns the public refusal value, alone or wrapped with `%w`, answers it beside the handler's whole text; the config package's error type answers the same match; a plain error answers the text alone | AC-10, AC-13, the answer's writer | |
| each producer the census of step 9 finds: `errors.As` the type and its entry path, a no-twin golden of today's text, and a twin case naming the storage key | AC-15 | |
| plugin server: a verify answer with a refusal becomes a `verify-failed` acknowledgment that carries it; a refusal over its bounds is dropped | AC-10, AC-11 | |
| transaction: the error of a refused verify holds the acknowledgment's refusal | AC-10, the acknowledgment's reader | |
| `TestSessionReloadErrorHoldsRefusal`: the error the configuration owner's `Reload` returns for a live verify refused with a refusal answers `errors.As` with that refusal | AC-10, the hop from the transaction to the edit session (A-8) | |
| `TestCommitFailedNamesActiveTwin` | AC-10 at the editor | |
| `TestWebEditorCommitNamesActiveTwin` | AC-3 | |
| `TestWebCommitFailedNamesActiveTwin`: a web commit whose reload a live verify refuses with a refusal | AC-10 on the web | |
| `TestShowErrorsReloadNamesActiveTwin`: after a refused `commit`, `show \| errors` prints the readdressed text under `Reload errors:` | AC-10, the kept reload error | |
| `TestAPISessionCommitValidationNamesActiveTwin`, `TestAPISessionCommitReloadNamesActiveTwin`: a configuration session whose validation hook, then whose commit hook, answers an error that holds a refusal; the second also after a sibling repeat was deleted in the session, where a fresh parse would number the entry otherwise | AC-3, AC-10 on the API (A-14) | |
| `TestAPISharedCommitNamesActiveTwin`: the session manager the hub builds, with the real validation hook, on a candidate with a twin | AC-3 through the real hook | |
| `TestGNMISetCommitNamesActiveTwin` | AC-3 on gNMI | |
| config: the record of keys and the walk, in the config package: a path of the pruned tree becomes the storage keys; a list keyed by several leaves; a path the tree does not hold stops the walk | the moved translation (A-1, A-2) | |
| config: a refusal already readdressed is not readdressed again | the once-only rule | |
| `TestValidateNamesActiveTwin`: `runValidationWithContext` on a file text with a twin names `edge#1` and the active entry's line; `ValidateContentWithContext` on the same text keeps the refusal as made | AC-14, and the split between the command and the session doors | |
| `TestLoadConfigRefusalCarriesKeyRecord`: the loader's own refusal of a text with a twin comes with the record of keys, and readdressed with it names the storage key | AC-12 at the loader (A-13) | |
| `TestSignalReloadReaddressesRefusal`: a reload started as `reloadSourceSignal` whose transaction refuses with a refusal returns a text naming `edge#1`; the same reload started as `reloadSourceCommit` returns the refusal as made | AC-12, AC-10, the reload source rule | |
| `TestReloadHandlerAnswersReaddressedText`: `handleDaemonReload` over a reload function that returns a readdressed refusal answers `reload failed:` with that text and no other field | AC-12, the answer's shape | |
| bgp plugin: the subsystem's verify returns an entry refusal as it is, and wraps an error that holds none | AC-16 | |
| hub: an unwound refusal readdressed keeps its failed steps and its shape, for a one-line refusal and for one that ends in a fix line | AC-16 | |
| editor: a typed fix of a readdressed refusal is written by `FrameFix` at the root, inside the entry's own context and inside another context | AC-1, the fix frame | |
| bgp config: a bus requirement narrowed on the peer, on its group and on a `bus participant` entry, each asserting the command and its target | AC-7 | |
| plugin: the bus block parser's refusal holds the block's path as a path part | AC-9, the location rule | |
| bgp plugins: `bgp-llnh` and `bgp-filter-irr` answer the type, with a no-twin golden of today's text | P-17 | |
| reactor: the BFD profile refusal holds the peer's entry path and prints the address as today | P-18 | |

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
| `set-reload-warning-names-entry` | `test/reload/` | An operator runs `ze config set <file> ... --reload` on a file that holds the twin, with a value the BGP verify refuses; the warning names `edge#1`; the operator runs the printed fix as `ze config set <file> ...` and the active peer changes, the twin does not | |
| `request-reload-refusal-names-entry` | `test/reload/` | The same file, reloaded with `request reload` at the daemon's CLI; the answer names `edge#1` and holds one `fix:` line, last | |
| `validate-inactive-twin-names-storage-key` | `test/parse/` | `ze config validate` on that file prints `edge#1` and the line of the active `peer edge` | |

Each editor test is modelled on `test/editor/validation/commit-verify-inactive-twin-peer.et`, and the reload test on `test/reload/tx-protocol-external-plugin.ci`.

## Subsystems changed
<!-- Filled at design: one bullet per directory, never a file. -->
- `internal/component/config` - the entry refusal error type beside the edit path; the record of storage keys and its walk, moved from the editor; the loader hands the record of keys on with its tree and with its refusal
- `internal/component/config/infra` - the peer refusal type is deleted
- `internal/component/config/cli` - the content validator's answer keeps each entry refusal typed, and `ze config validate` readdresses to the keys of its own parse and prints the entry's line
- `internal/component/config/transaction` - the verify-failed acknowledgment carries the refusal, and the transaction's error holds it
- `internal/component/cli` - the editor's readdressing of a refusal: at validation, on the staged tree of a session door, on the commit failure line and in the reload errors of `show | errors`; the typed fix written by `FrameFix`
- `internal/component/api` - the REST, gRPC and gNMI configuration session asks its editor to readdress the errors of its validation and of its reload
- `internal/component/web` - the web commit hands the reload hook's error to the user's editor
- `internal/component/bgp/reactor` - the peer parser, the group template parser and the BFD profile check answer the new type
- `internal/component/bgp/config` - every producer of the census
- `internal/component/bgp/plugin` - the BGP subsystem's verify passes an entry refusal through
- `internal/component/policy` - the chain checks stop printing a context
- `internal/component/plugin` - the bus block parser names the block it reads by a path part
- `internal/component/bgp/plugins/rs` - its verifier answers the new type
- `internal/component/bgp/plugins/gr` - its verifier answers the new type
- `internal/component/bgp/plugins/watchdog` - its verifier answers the new type
- `internal/component/bgp/plugins/role` - its verifier answers the new type
- `internal/component/bgp/plugins/llnh` - its verifier answers the new type
- `internal/component/bgp/plugins/filter_irr` - its verifier and its fix builders answer the new type
- `internal/component/plugin/server` - the transaction bridge keeps the refusal of a verify answer
- `pkg/plugin/rpc` - the refusal value, and the verify answer's optional refusal
- `pkg/plugin/sdk` - the verify callback answers the refusal a handler returns
- `cmd/ze/hub` - a reload no session started readdresses its refusal, a session's reload keeps it reachable, and the unwind note answers the readdress operation

Step 9 of the implementation finds the producers outside BGP. Before its code
is written it adds one row here for each directory its census finds, and the
verdict rows those directories owe.
- `test/editor/validation` - the editor tests
- `test/reload` - the functional test of a refusal that crosses the plugin protocol

### Integration Checklist
- [ ] YANG: N-A. No schema changes, and no YANG file names the verify answer or the acknowledgment (the census search)
- [ ] CLI grammar: N-A. No command changes; fix lines use the editor's existing `set`, `delete` and `deactivate`
- [ ] Plugin protocol: Yes. The `config-verify` answer and the `verify-failed` acknowledgment each gain the optional refusal
- [ ] Doctor: No new check, runtime dependency or log line. A doctor finding whose fix names a list entry is a producer of step 9

### Documentation Update Checklist (BLOCKING)
- [ ] Yes: `docs/guide/config-editor.md`, "Editor Commands" - the sentence on a plugin's refusal, rewritten to say when it names the storage key
- [ ] Yes: `docs/architecture/config/transaction-protocol.md`, "Event Payloads" - the `refusal` row of the `verify-failed` payload
- [ ] Yes: `docs/architecture/api/process-protocol.md` - the `config-verify` answer's refusal, with the field table of "What changes"
- [ ] Yes: `docs/plugin-development/handlers.md` - how a verify handler returns a refusal
- [ ] Yes: `docs/plugin-development/protocol.md`, `docs/plugin-development/testing.md` and `docs/guide/config-reload.md` - each names the verify answer or a refused reload (the docs search of the census); the refusal is added where the page states the answer's shape or prints a refusal's text
- [ ] Yes: `docs/architecture/cli/error-surface.md`, "A fix is framed for where the operator types it" - the entry refusal as the source of an editor fix, in place of the peer-only refusal where the page names it; "The operator error" - a sentence that the unwind note keeps its place around a readdressed refusal
- [ ] Yes: `docs/architecture/config/syntax.md`, "Entries written under one key" - a row for refusals: every surface names a repeat by its storage key, and `ze config validate` adds the line
- [ ] Yes: `docs/guide/api.md` and `docs/architecture/api/architecture.md`, where each describes a configuration session's commit - a refused commit names an entry by the key the session's paths use
- [ ] Yes: `docs/guide/command-reference.md`, `ze config validate` and `ze config set --reload` - the key a finding and a reload warning name
- [ ] No: `ai/doors/config-yang.md` and `ai/doors/plugin-infra.md` - the type adds no boundary and no registration field

## Design presentation

### What changes
- A refusal of a list entry carries where the entry is, as data. Its reader uses that, not the text, to name the entry the operator can reach.
- The data is one value. A plugin sends the same value in its verify answer.
- A refusal is readdressed once, by whoever holds the tree the operator's next command addresses. In a session (the SSH editor, `ze config edit`, the console, the web, a REST, gRPC or gNMI session) that is the session's editor. With no session (`ze config validate`, `request reload`, SIGHUP, the daemon's start) it is the code that parsed the text, with the keys of its own parse.
- So the answer of `request reload`, the warning of `ze config set --reload` and the findings of `ze config validate` name the storage key too, with no new field on any answer.

The refusal value. It is declared once, among the plugin protocol's public
types, because a plugin outside the repository builds it. The config
package's error type holds the value and, in process, the cause as a Go error.

The public Go contract. The value is declared in `pkg/plugin/rpc` and aliased
in `pkg/plugin/sdk`, and it is itself an error whose text is its rendering. A
verify handler refuses an entry by returning it, alone or wrapped with `%w`.
`Plugin.configVerifyCallback` looks for that value in the handler's error
with `errors.As`; when it finds one, the answer carries it under `refusal`,
and `error` stays the handler's whole text. The config package's error type
is not a second thing to match: it answers the same `errors.As` with the
value it holds, so an in-tree producer and a third-party plugin take one
path through the SDK. A plugin in another language writes the `refusal`
object of the tables below.

| Field | JSON key | Type | Description |
|-------|----------|------|-------------|
| Entry | `entry` | list of words | The data path from the root to the refused entry, keys included: `bgp group g peer p`. It may hold no key, for a refusal of a container layer |
| Problem | `problem` | list of parts | What is refused, in the producer's words and order |
| Reason | `reason` | text | The cause, printed after the problem as `: <reason>` when set. In process the error type keeps the cause itself, so `errors.Is` and `errors.As` reach it |
| Why | `why` | list of parts | The second line of an operator error, when the producer states one |
| Fix words | `fix-text` | list of parts | The fix line in the producer's words, when the message prints one |
| Fix | `fix` | verb, path, values | The editor command that ends the refusal: `set` or `delete`, the full path of the setting from the root, and the value words; no value means the `<value>` placeholder. The path is its own, because the setting is not always under the refused entry: a bus narrowing can be written on the peer's group or on a `bus participant` entry. It is readdressed like any path part. An editor surface prints it, as a `cli.FixCommand` that `cli.FrameFix` writes for the operator's position; a surface with no editor prints the fix words |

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
| `config-verify` answer | Refusal | `refusal` | Present on a refused answer when the handler's error held a refusal. The `error` text stays the handler's whole text. The engine does not require the two to agree, and shows the refusal |
| `verify-failed` acknowledgment | Refusal | `refusal` | The refusal of the answer the bridge read |

A reader shows the refusal when one is present and within its bounds, and the
text otherwise.

### Before and after
- **Before:** `inactive: peer edge` beside `peer edge` whose export list names a loop-detection filter. `commit verify` prints `bgp peer edge filter export filters LOOP: export filter ... deactivate bgp peer edge filter export filters LOOP`, with no line. Run as printed, it deactivates the twin's reference, and the commit is refused again.
- **After:** the same check prints `bgp peer edge#1 filter export filters LOOP: ...`, on the active peer's line, with the line `deactivate bgp peer edge#1 filter export filters LOOP`.
- **Before:** `ze config validate` on a file with the same twin prints that refusal with `edge` and no line. Both entries read `peer edge` in the file, and `ze config set <file> bgp peer edge ...` changes the deactivated one. **After:** it prints `line 14: bgp peer edge#1 filter export filters LOOP: ...` (the line of the active entry) and `deactivate bgp peer edge#1 filter export filters LOOP`.
- **Before:** `ze config set router.conf bgp peer edge#1 session connection connect false --reload`, where the peer then neither connects nor accepts, prints
  `warning: could not notify daemon: reload failed: reload: plugin bgp verify failed: BGP configuration verification failed`, then `The candidate BGP configuration could not be validated.: peer edge: connect and accept cannot both be false`, then `fix: show configuration bgp`. It names the twin, and its fix shows the whole section.
  **After:** `warning: could not notify daemon: reload failed: reload: plugin bgp verify failed: peer edge#1: connect and accept cannot both be false`. `request reload` typed at the CLI answers the same text after `reload failed:`.
- **Before:** a REST session that sets `bgp.peer.edge#1...` and commits is answered `commit validation: config validation failed: ... peer edge: ...`. **After:** `... peer edge#1: ...`, the key its next request sends.
- **Before:** after a `commit` a live verify refused, `show | errors` prints `Reload errors:` and the reload's text with `edge`. **After:** the same block names `edge#1`, as the `commit failed:` line does.
- **Before:** a refused reload whose candidate cleanup also failed prints `reload: plugin bgp-role verify failed: bgp-role: peer edge ... (candidate cleanup failed: ...)`. **After:** `reload: plugin bgp-role verify failed: bgp-role: peer edge#1 ... (candidate cleanup failed: ...)`: each layer's words stay on the first line, and the note keeps its place.
- **Before:** a dynamic group `ix` with a bad hold time prints `bgp/group ix: peer ix: invalid receive-hold-time ...`. **After:** `group ix: invalid receive-hold-time ...`.
- **Before:** the role plugin refuses the active twin with `bgp-role: peer edge ...`. **After:** in the editor, `bgp-role: peer edge#1 ...`, on the active peer's line.
- **Before:** a bus requirement the peer's own `bus` block narrows prints a fix in the words `add [ ... ] to <bus path> > bus > send > allow`. **After:** the fix is `set bgp peer edge#1 bus send allow <messages>` when the peer's own block narrows, `set bgp group <g> bus send allow <messages>` when its group's does, and `set bus participant <path> send allow <messages>` when a participant entry does. The bus path in the problem line stays `/bgp/peer/edge`, because the daemon resolves it.

### Refinements of the approved points
Each row is a detail the approved points do not state, with the producer text
that forces it.

| Refinement | Why the producers need it |
|------------|---------------------------|
| The message is ordered parts, where the points say words before and after the entry | P-8 prints the location twice, in the prefix and in the `deactivate` line. P-3 prints the group key and the peer key (`bgp/group g peer p`). P-4 names two peers. P-14 and P-16 name the entry in the problem and again in the fix. One before and after pair holds none of the four |
| The fix holds a verb, its own path and value words, where the points say a setting | P-1's fix is `set <path> <value>`. A bus requirement's fix is a `set` whose path is the peer's block, its group's or a `bus participant` entry (`diagnoseMissingReceive` reads the rule's origin), so the path cannot be "under the refused entry". P-8 keeps its three lines `top`, `deactivate <path>`, `commit now` as fix words with the path as a part: they are exact from any position today, and framing them again would change the text of a configuration with no twin |
| A refusal is readdressed once, by whoever holds the tree the operator's next command addresses; the points say the editor | The judge's B-1 and B-3. `ze config validate` prints the engine's words, P-8's `deactivate` line included, and the only tools that take that path take the storage key. `request reload` and the `--reload` warning carry the reload's text over an SSH exec, where no typed value crosses, and `error-surface.md` gives a command's answer no field for one. A local check before the reload would miss a verifier that only runs live (`bgp-llnh`) and would not cover `request reload` typed by hand. The daemon parsed the same text the next command opens, so it holds the right keys |
| The record of keys and its walk move to the config package | The loader and `ze config validate` prune their own parse and are below the editor. `candidateKeys` imports the config package alone |
| A session door's refusal is readdressed by the session's editor, never by the content validator or by the reload | `Editor.WorkingContent` hands the validator the hierarchical form unless the session has metadata, and a parser numbers the repeats of that form again. After a sibling repeat is deleted in the session, the validator's `edge#1` is the session's `edge#2`. The reload knows which case it is in: `reloadSourceCommit` or `reloadSourceSignal` |
| The API session and the web commit hand their hooks' errors to the editor they hold | `ConfigSessionManager.Commit` wraps the hooks' errors itself, and `EditorManager.commit` calls the reload hook itself, so the editor never saw either error (B-2, I-4) |
| The BGP subsystem's verify passes an entry refusal through | `wrapBGPVerifyErr` wraps every error that is not an operator error as `BGP configuration verification failed` with the fix `show configuration bgp`. Around a refusal that has its own fix there would be two fix lines, and the first line would not name the problem. The same refusal reads without that frame at `commit verify` today, so one refusal has one text on every path |
| A wrapped refusal keeps its layers' words; three wrappers answer the readdress operation themselves | A layer that only prepends (`reload:`, `plugin <name> verify failed:`, `validation:`, `commit validation:`, `commit runtime reload failed:`) is rebuilt by the walk from its own words. An operator error that wraps a cause is rebuilt from its problem, why and fix. `unwoundError` and the content validator's answer place the refusal inside their own lines, so each rebuilds itself with the readdressed refusal (I-7) |
| A location string is a path part; a string the daemon resolves is a value | `ParseBusBlockFromMap` takes `/bgp/group/g/peer/p > bus` as `location` and only prints it. The `narrowed by` origin of a requirement is printed the same way. A participant, a destination and a source of a rule are resolved by the bus, and stay as written (AC-9, I-6) |
| The typed fix is written by `FrameFix` | `error-surface.md`, "A fix is framed for where the operator types it": one writer for every editor surface. `engineRefusalIssue` already builds a `FixCommand` for the peer refusal |
| The producers outside BGP are converted in this spec, in its last step | The type and the walk hold no BGP word, and a verifier of any subsystem that names a list entry has the same defect (`set interface ethernet <name> mtu <n>` in the interface MTU refusal). No other spec's scope takes them, and a second spec for the same mechanism would be claimed, reviewed and closed for nothing |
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
- Handing the candidate's keys to the content validator. Set aside: the validator parses a text of its own, so its entries are not the session's, and the session's editor already holds the keys and the tree. `ze config validate` on a file is the other case: there the validator's own parse is the only tree, a repeat in it is stored under a generated key like anywhere else, and the validator readdresses with it.
- A typed refusal on the answer of `request reload`, read by `ze config set --reload`. Set aside: it departs from `error-surface.md`, "The operator error", which allows no field but the operator error's text, and it would leave `request reload` typed by hand untranslated.
- Validating the candidate inside `ze config set --reload` before it asks for the reload. Set aside: a verifier that only runs live refuses nowhere else, the command would refuse or warn about what it does not judge today, and the answer of `request reload` would still name the twin.
- Letting the reload readdress for a session too. Set aside: the reload parses the staged text, and a session's tree can number a repeat otherwise (A-14).
- A new spec, or a journal row, for the producers outside BGP. Set aside: the mechanism is this spec's, and the rules ask for the lowest number of specs.

### Documents departed from
- `docs/guide/config-editor.md`, "Editor Commands": "A plugin's own refusal names the entry as written."
  - **Before:** the role plugin refuses the active `peer edge` written beside `inactive: peer edge`, and the editor prints `bgp-role: peer edge ...`. At the prompt, `edge` is the deactivated twin.
  - **After:** the editor prints `bgp-role: peer edge#1 ...`. A plugin that answers a plain text is still shown in its own words, and the page says both.

### Choices for Thomas
The design takes the first answer of each. Each changes what Thomas was shown
when he approved the core design, so the main session presents them.

- **C-1, what `ze config validate` and a reload with no session print.** (a) The storage key, `edge#1`, with the entry's line in `ze config validate`: the key every path-taking command reaches the entry by. (b) The written key, `edge`, as the first design said: the text of today, and its `deactivate` and `set` lines act on the deactivated twin.
- **C-2, the frame of the BGP subsystem's verify on a reload.** (a) An entry refusal passes through: `reload failed: reload: plugin bgp verify failed: peer edge#1: connect and accept cannot both be false`, and a refusal that has a fix ends with it. A refusal with no fix of its own then ends with no `fix:` line, as it does at `commit verify` today. (b) The frame stays around a refusal that has no fix: `BGP configuration verification failed`, the refusal on the second line, `fix: show configuration bgp`.
- **C-3, the producers outside BGP.** (a) Converted here, in step 9, with AC-15. (b) Left to a spec of their own, and this spec's goal says BGP only.

## Implementation Steps

1. **The type, the record and the editor walk.** The value and the error type with their tests; the record of keys and its walk moved to the config package; the peer refusal type and `activePeer` deleted; the peer parser and the group template parser answer the new type; the editor walks joins and wraps, shows every member, translates the typed ones and writes a typed fix through `FrameFix`. One increment, because the old type is deleted first.
2. **The resolver and the peer walk.** Rows P-3 to P-6, P-8, P-10, P-11, P-18, with the bus block parser's path part.
3. **The chain checks.** Rows P-7, P-9, P-13, P-14, P-19, with the policy package's signatures; the section walk's reference failures and tree validators.
4. **The files other sessions hold.** Rows P-12, P-15, P-16, with the bus requirement's command fix at the block that narrows.
5. **The session doors.** The content validator keeps the refusal typed; the editor that staged the tree walks it; the API session and the web commit hand their hooks' errors to their editor; `show | errors`.
6. **The plugin verifiers.** Row P-17: each verifier answers the type, from its in-process verifier or from its `OnConfigVerify` handler; the BGP subsystem's verify passes an entry refusal through.
7. **The protocol.** The answer's field and the SDK's match; the bridge and the acknowledgment; the transaction's error; the `commit failed:` line; the pages.
8. **No session.** `ze config validate` and the loader record and readdress; the reload readdresses for `reloadSourceSignal`; the unwind note answers the operation; the reload tests of `request reload` and `--reload`.
9. **The producers outside BGP.** A census of every verifier, section check and doctor finding outside BGP whose message or fix names a list entry, written into this spec with its subsystem rows before the code; then each one answers the type, with a twin test.
10. **The editor tests, the reload test and the guide.**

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
| Once only | No refusal is readdressed twice: the session doors' validator and a session's reload return it as made, and a readdressed refusal is shown as it is |
| No new answer field | The answer of `request reload` is still a status and a text, and no command's answer gained a typed refusal |
| One fix line | Every rendering of a wrapped refusal ends with one `fix:` line or none, with nothing after it |
| Every door | The web commit, the API session and gNMI each have a twin test through the function the hub wires, not only through the editor |

### Deliverables Checklist
| Deliverable | Verification |
|-------------|--------------|
| Every census producer converted | `errors.As` unit per producer |
| Editor names the storage key on SSH and web | the twin units, the `.et` tests, the web-door test |
| A live plugin's refusal names the storage key at `commit` | the SDK, bridge, transaction and editor units, and the reload test |
| REST, gRPC and gNMI sessions name the storage key | the configuration session, hub and gNMI units |
| `ze config validate`, `request reload` and the `--reload` warning name the storage key | the validate, loader and reload units, and the three functional tests |
| Producers outside BGP converted | the census in this spec, and a twin unit per producer |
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
- [ ] AC-1..AC-16 all demonstrated
- [ ] The targeted tests for what changed pass, run by the main thread: `./le test unit pkg path` on `internal/component/cli/`, `internal/component/config/`, `internal/component/config/cli/`, `internal/component/config/transaction/`, `internal/component/api/`, `internal/component/web/`, `internal/component/gnmi/`, `internal/component/bgp/config/`, `internal/component/bgp/reactor/`, `internal/component/bgp/plugin/`, `internal/component/policy/`, `internal/component/plugin/`, `internal/component/plugin/server/`, the plugin packages touched, `pkg/plugin/` and `cmd/ze/hub/`, the editor suite `./le test functional editor`, the reload suite `./le test functional reload`, and the parse suite `./le test functional parse`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only
