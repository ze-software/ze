# Spec: start-survives-a-refused-value

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | One value the YANG type refuses, in one service, stops `ze start` as a whole, which the decision of 2026-11-26 forbids. A BGP peer that a start leaves out can come in through a wider dynamic group without its own MD5 and filters, today. Both are defects of shipped behavior (`plan/README.md`, "Split fixes from features") |
| RFC gaps | - |
| Depends | Split on 2026-12-22 from `plan/release/fixes/spec-validation-walks-every-schema-section.md`, which keeps the wider validation walk. That walk lands after AC-1 to AC-4 of this spec, and its start-time blocks for containers land after AC-5. Only AC-8 waits for another spec: phase 1 of `plan/release/fixes/spec-outbound-source-address-explicit.md` |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-23 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Problem.** `ze start` may leave out one service whose configuration is wrong and start the rest. Today it does so only when the validation walk finds the failure. A value the YANG type refuses never reaches the walk, because the parse fails first. One wrong TFTP timeout then keeps BGP, SSH and every other service down.

Leaving a block out has two costs of its own. The operator cannot correct the file, because the editor of the stored config does not open a file that holds a refused value. And a BGP peer that was left out no longer holds its address, so a wider dynamic group accepts that neighbor without the peer's MD5 password and filters. The second one happens today, for a failure the walk finds.

**Goal.**

- A BGP peer or group that a start does not run keeps its addresses closed to every dynamic group (AC-1 to AC-4).
- `update bgp config` refuses to save while something is left out, so it never removes a left-out block from the file (AC-9).
- A container that a start leaves out keeps its images, its layers and its volumes: no command deletes them, and `ze doctor` never offers to (AC-5).
- A refused value in a registered block leaves out that block, and the rest of Ze starts (AC-6, AC-8).
- The editor opens the stored config that holds the refused value, so the operator can correct it (AC-7).

**Status of the design.** This is an agent's proposal of 2026-12-22, awaiting Thomas's approval. Nothing here is implemented before he approves it. His answer to the one question under `### Choices for Thomas` decides what a refused value in one policy route does.

**Numbers before the split.**

| Criterion before the split | Criterion here |
|----------------------------|----------------|
| AC-9 (a), (b), (c) | AC-1 (a), (b), (c) |
| - (a peer the BGP builder skips) | AC-2, added |
| - (a peer and a group that share a name) | AC-3, added |
| AC-9, its last sentences on the correcting commit | AC-4, extended to a refused and a rolled-back reload |
| AC-6, its sentence on the data of a left-out container | AC-5 |
| AC-7 (a) and (c) to (h) | AC-6 (a) and (c) to (h) |
| AC-7 (b), a closed leaf at a fixed path | AC-6 (b) |
| AC-7 (b), a closed leaf below a list entry | AC-8 |
| AC-8 | AC-7 |
| - (`update bgp config` after such a start) | AC-9, added |
| AC-1 to AC-5, and the rest of AC-6 | Stay in `plan/release/fixes/spec-validation-walks-every-schema-section.md` |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/core-design.md`, `## Design decisions`
  → Decision: "Ze always starts" (2026-11-26); the essential services hold the start (2026-11-29); an incomplete BGP peer is reported and Ze stays in service (2026-12-01)
- [ ] `docs/architecture/config/yang-config-design.md`, "Value refusals" and the kept-at-start rule
  → Constraint: a value refusal names the path, the accepted values and the fix, in the form of the file. The parse that keeps refused values serves the editor's hints only, and its tree is never applied
- [ ] `ai/doors/system.md`, "The core knows nothing, and everything registers"
  → Constraint: the config code names no BGP leaf and no container. BGP's registration says what its block reserves, and the plugin channel carries paths
- [ ] `docs/architecture/api/process-protocol.md`, the stage table and the participant filter text
  → Constraint: a plugin gets state at Stage 2, and a later change by a callback of its own. An external plugin may decline an optional callback
- [ ] `docs/architecture/container/operator-surface.md`, the doctor checks of the store
  → Constraint: the fix of an orphan finding is the command that deletes the data
- [ ] `docs/guide/bgp-peering.md`, dynamic groups
  → Constraint: TCP-MD5 is not enforced on a dynamic group, so a neighbor that enters through one is not authenticated
- [ ] `docs/guide/config-editor.md`, the table of unknown lines
  → Constraint: no commit drops a line without the operator's word

**Key insights:**
- The start decides in two places. The parse refuses a value before any isolation runs. The walk refuses the rest, and only the walk's refusals are isolated today.
- A BGP peer can be missing after a start for three reasons: its block was left out, the BGP builder skipped it as incomplete, or it shares its name with a group. Only the first is in `ExcludedBlocks`.
- What a left-out block still reserves belongs to the running configuration. It must be restored, replaced and dropped together with it.
- An incomplete peer, and a peer and a group that share a name, stay in the running tree. Every later use of that tree meets them again: the rebuild of the boot, the return to it after a refused reload, and a BGP plugin that restarts. The unchanged file equals that tree too, so a reload has to judge the peers before it may answer "no changes".

## Current Behavior (MANDATORY)

Everything below was read on 2026-12-22 and 2026-12-23. Nothing was run.

**Source files read, the start and the parse:**
- [ ] `internal/component/config/loader.go` `loadConfig` - returns the parse error before it calls `excludeInvalidServiceBlocks`, so a refused value never reaches the isolation
- [ ] `internal/component/config/service_blocks.go` `excludeInvalidServiceBlocks`, `RegisterServiceBlock`, `RegisterServiceChildren`, `RegisterDefinitionBlock`, `RegisterClosedBlock` - leaves out the registered block that holds a walk failure and records it. A left-out definition takes its dependents with it. A closed block stays in the tree with its `KeptEffect`; it accepts a fixed path or a path that ends in a list entry, and refuses a leaf below a list entry. Only `system/authorization/profile[*]` uses it
- [ ] `cmd/ze/hub/main.go` `runYANGConfig`, `recoverableLoadError` - prints `error: load config: ...` and returns 1. The one exception is a config stamped by a newer release, which is recovered from the store's history. A start that left a block out does not write the config back
- [ ] `cmd/ze/hub/service_not_started.go` `reportServiceNotStarted`, `serviceBlockRefusal`, `checkServicesNotStarted` - reports each left-out block on the terminal, in the log and to `ze doctor`. Its fix ends in "restart ze". The record is emptied only by the next start, so the finding stays after a commit corrected the block
- [ ] `cmd/ze/hub/bng_start_refused.go` `clearServiceNotStarted`, `l2tpAvailability`, `pppoeAvailability` - the one place that drops a finding while Ze runs, for PPPoE. L2TP binds its listeners only when Ze starts
- [ ] `internal/component/config/first_pass.go` `FirstPass` - parses the blocks read before plugins start. A refusal there joins no external plugin
- [ ] `internal/component/config/parser_diagnostics.go` `prependSyntaxPath` - adds the path to the refusal of a value. The refusal of an unknown name carries only its line, so the start cannot tell which block holds that name
- [ ] `internal/component/config/parser_validation.go` `ParseDiagnostics`, `ParseSetDiagnostics` - collect value refusals for `ze config validate` and return no tree. Collection stops at a wrong-type value, and in file form at a refused list key
- [ ] `internal/component/config/parser_record.go` `KeepRefusedValues`, `Statements` - keeps a refused leaf value, in file form only. It keeps no unknown name and no refused list key
- [ ] `internal/component/config/setparser.go` `skipsLine`, `candidateValues` - in set form, the lines of a block are those with any of the verbs `set`, `nop`, `delete`, `inactive`, `replace-members` and `comment` whose path is under it
- [ ] `internal/plugins/tftpserver/register.go` - registers `service/tftp-server`. Its `timeout` has the range 1..255, so only the order, parse before isolation, keeps the isolation from acting
- [ ] `test/plugin/enum-refusal-daemon-start.ci`, `test/plugin/enum-refusal-daemon-start-set.ci` - expect exit 1 for a refused value inside one `bgp` peer, although `bgp/peer[*]` is a registered block

**Source files read, a BGP peer or group that does not run:**
- [ ] `internal/component/bgp/reactor/reactor_dynamic.go` `admitDynamicPeer`, `findDynamicGroupEligible`, `buildDynamicPeerSettings` - a connection from an address no running peer holds goes to the dynamic group with the longest matching range, and runs on that group's settings. One address is refused there today: that of a peer which a commit is replacing (`replacementForLocked`)
- [ ] `internal/component/bgp/reactor/config.go` `PeersAndSkippedFromTree`, `parsePeerFromTree` - a static peer with no `session asn remote`, no remote address or no local AS is skipped with a log line and a `SkippedPeer`. The list reaches the peer summary and `ze doctor`, never the reactor's admission. An unknown family and an invalid address are hard errors that stop the start
- [ ] `internal/component/bgp/config/resolve.go` `ResolveBGPTree` - a static peer and a dynamic group that share a name are both left out and reported. When the group is not dynamic, only the peer is left out. Every other member still starts
- [ ] `internal/component/bgp/config/loader_create.go` `CreateReactorFromTree`, `createTreeReloadFunc` - hands the reactor its peers, then its dynamic groups, and nothing about a peer or group that is missing
- [ ] `internal/component/bgp/plugin/register.go` `OnRoutingActivate`; `internal/component/bgp/reactor/reload_tree.go` `RebuildRunningPeers` - every boot rebuilds the peers from the running tree once before they start, through the code of a reload. That code, `reloadPeersFromTree` in `internal/component/bgp/config/loader_create.go`, refuses an incomplete peer and a shared name (`refuseIncompletePeers` in `internal/component/bgp/config/resolve.go`), and the refusal is returned as the start error. So by reading, `ze start` exits 1 today for both, and a reload that changes something refuses both. A static peer that writes `ip dynamic` holds a value for each required setting, so nothing there refuses it: the builder skips it, and the boot, commit and reload go on without it. The same rebuild runs again while Ze runs, when a plugin restarts with other peer declarations or a reload stops one
- [ ] `internal/component/config/loader.go` `LoadRunningConfig` - the reactor factory of BGP builds a new reactor from the running tree through it, at the boot and when the BGP plugin restarts. It answers no `ExcludedBlocks`, so a BGP plugin that restarts knows nothing of what the start left out
- [ ] `internal/component/config/bgp_neighbor_sources.go` `BGPNeighborSources` - the one reader of the addresses a neighbor may connect from. It takes a peer's address from the peer, its group or the `bgp` level, and stops at the first address it cannot read
- [ ] `test/plugin/bgp-bfd-profile-undefined-boot.ci` - proves today's isolation: a peer that names a BFD profile the file does not define is left out, the other peer runs, and `doctor-service-not-started` names it
- [ ] `test/ui/doctor-bgp-peer-incomplete.ci` - runs `ze doctor` only. It says that the daemon still starts on that config, and no test starts one
- [ ] `test/plugin/dynamic-group-static-peer-wins.ci` - proves that a running static peer wins over a dynamic range

**Source files read, a reload:**
- [ ] `internal/component/plugin/server/reload.go` `reloadConfig` - a reload whose file equals the running tree answers "no changes" and applies nothing. After a start that left a block out, that is also the reload that follows the deletion of the block from the file. The answer comes before the candidate checks and the reactor's `VerifyConfig`, and the loader of the file refuses neither an incomplete peer nor a shared name. Both are in the running tree, so the unchanged file that holds one is accepted without a judgement of its peers, once Ze starts on such a file (A-1). A reload that changes something reaches `VerifyConfig`, which refuses both
- [ ] `internal/component/plugin/server/reload_compensation.go` `reloadCompensation`, `restoreReload` - when a later step refuses a reload the reactor already applied, it applies the earlier tree again: it restarts the owners the reload removed, runs a reverse transaction with its own checks, then calls `ApplyConfigDiff` with the earlier tree. That tree does not hold a left-out block. It does hold an incomplete peer or a shared name, and `ApplyConfigDiff` refuses those. The compensation then stays pending, and `retryReloadCompensation` runs it again, with the same refusal, before every later reload, the correcting one included
- [ ] `internal/component/bgp/reactor/reactor_api.go` `ApplyConfigDiff`, `SetConfigTree` - the first reconciles peers and groups under a journal that restores the earlier groups. The second makes a tree the running one
- [ ] `internal/component/bgp/reactor/operation_candidate.go` `BindConfigTransaction` - a daemon with no config file binds each transaction, a reverse one included, to the tree it is handed, and the checks of BGP read that tree through the same reader. A daemon started from a file reads the stored file in those checks

**Source files read, a command that writes the running configuration to the file:**
- [ ] `internal/component/bgp/plugins/cmd/peer/save.go` `handleBgpPeerSave`, `savePeerSet` - `update bgp config` compares the `bgp peer` entries of the file with those of the running tree. It adds a running peer the file lacks, and deletes each file entry that does not run. A peer whose block the start left out does not run, so the command deletes it from the file, and its address is open to the dynamic groups from then on. The command reads no group and no peer inside a group, so it deletes none of those today. An incomplete peer is in the running tree, so it stays. The command first makes three checks that only refuse: BGP runs, no argument is given, and Ze was started from a file. Only then does it read the running tree and open the file
- [ ] `internal/component/bgp/reactor/reactor_api.go` `ReloadRunning`, `SetConfigTree`, `dropPeerConfig` - an accepted reload keeps a peer that `create bgp peer` built, also when the file does not hold it. When the file declares a peer with the same name or address, that peer takes over. A peer that `delete bgp peer` removed and the file still declares starts again at the next accepted reload
- [ ] `cmd/ze/hub/config_source.go` `commitRuntimeConfig`, `writeRuntimeConfig` - the save of that command stages the new file and reloads it. A reload refuses a file that still holds a left-out block
- [ ] `cmd/ze/hub/main_reload.go` `parseReloadConfigText`, `runReloadContext` - a reload parses the whole file strictly before anything is applied. Its later steps, after the reactor applied the tree, are the reload of the other subsystems and the promotion of the candidate, and each one can refuse
- [ ] `cmd/ze/hub/main_evolve.go` `applyEvolutions` - the other code that writes the running tree to the file. It already writes nothing after a start that left a block out
- [ ] `internal/component/bgp/plugins/cmd/peer/prefix_update.go` `updatePeerPrefixConfig` - `update bgp peer <sel> prefix` writes two leaves of a running peer into a draft and deletes nothing

Search for the others: every caller of `WriteCandidateVersion`, `StageMachineCandidate`, `WriteConfigFile`, `CommitConfigWithGuard`, `SetCommitWriter` and `RuntimeConfigCommit` in `internal/` and `cmd/`, tests and the storage package left out. The positive control is `save.go`, which the search finds. The other callers write what an operator edited, what a hub sent, a stored rollback, or a config recovered from history. None writes the running tree.

**Source files read, the editor:**
- [ ] `internal/component/cli/editor_parse.go` `parseEditingLines` - the reader of the stored config leaves out unknown fields of the set form and fails on a refused value
- [ ] `internal/component/cli/editor_unknown_lines.go` `unknownLine`, `unknownLinesRefusal` - keeps each skipped line beside the tree, shows it with its secrets masked, and refuses a write that would lose it
- [ ] `internal/component/cli/editor_commit.go` `commitSession`, `commitSessionCandidate` - parse the committed file again, strictly. The commit that corrects the value would itself be refused, because the committed file still holds it
- [ ] `cmd/ze/hub/editor_adapter.go` `configMutationOwner`; `internal/component/web/editor.go` `NewEditorManager`, `GetOrCreate` - the web editor and the SSH editor open the same stored config through `NewEditorWithStorage`, so both fail on it

**Source files read, containers and the plugin channel:**
- [ ] `internal/plugins/container/doctor.go` `answerStoreOrphan`, `syncOrphanIssues`; `internal/plugins/container/imagestore/delete.go` - data of a container the plugin's configuration does not hold is an orphan. The finding offers the command that deletes the layer or the volume, an issue is raised, and the store accepts the deletion
- [ ] `internal/plugins/container/imagestore/delete.go` `protectedImages`, `DeleteImage`, `DeleteAllImages`; `internal/plugins/container/imagestore/config_snapshot.go` `configuredInstances` - the store protects the current and the previous image of each configured container, and each image a running one holds. The images of a left-out container are neither, so both commands delete them
- [ ] `internal/plugins/container/imagestore/generations.go` `ClearLayer` - clears the layer of a container the configuration does not hold, and refuses only while the container runs
- [ ] `internal/plugins/container/doctor_store.go` `FixDeleteAllImages`, `answerStorageUsage`; `internal/plugins/container/imagestore/quota.go` `CheckStorageUsage`, `folderCapFix` - the finding of a full store offers `ze delete container image all`. The finding of a layer that reached its cap scans the folders of the store, so it names a left-out container too, and offers `ze clear container layer name`. A cap that cannot be applied offers the same command, or the deletion of the volume from the configuration
- [ ] `internal/component/authz/authz.go` `authorizeDetail` - the profiles of a user are read in order, and the first one with a matching entry decides. The default action counts only when no entry of any profile matches, and then it is the one of the first profile
- [ ] `pkg/plugin/rpc/types.go` `ConfigureInput`; `pkg/plugin/sdk/sdk_dispatch.go` `handleConfigure`; `internal/component/plugin/ipc/configure_serving.go` `SendConfigureServing` - a plugin gets its configuration at Stage 2, with its claims, the bus catalog and its filter. Nothing tells it that a block was left out
- [ ] `internal/component/plugin/server/participant_filter_delivery.go` `sendParticipantFilter`, `optionalParticipantFilter` - the filter that Stage 2 carries is sent again by a callback of its own when it changes. A plugin that does not know the callback may decline it

**Behavior to preserve:**
- Commit, reload and `ze config validate` refuse the whole config for a refused value, an unknown name and a failed check, with today's text. A commit or reload that changes something refuses an incomplete peer and a shared name. `ze config validate` refuses a shared name; for an incomplete peer it exits 0 and names the peer (`test/parse/required-field-missing.ci`).
- The file on disk is not rewritten by a start that left a block out.
- An essential service whose configuration is wrong still refuses the start.
- A dynamic group accepts every address that no running or reserved peer or group holds.
- Secrets stay masked in the log, in `ze doctor` and in the editor.

**Behavior to change:**
- A dynamic group refuses the addresses of a peer or group that this start does not run (AC-1 to AC-4).
- A tree that already runs is applied again with what the start tolerated in it (AC-4).
- A reload that changes nothing that runs is judged while the start's record holds anything, and refused when its file still holds an incomplete peer or a shared name (AC-4).
- A container left out at start is not an orphan, and its images are protected like those of a configured container (AC-5).
- `update bgp config` is refused while the record of what the start left out holds a block, and names each one (AC-9).
- A refused value or an unknown name inside a registered block leaves that block out (AC-6, AC-8). The two `enum-refusal-daemon-start` tests move to a value outside every registered block, with the test judge's approval.
- The editor opens the stored config that holds a refused statement (AC-7).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Start-time isolation of a block | `internal/component/config/service_blocks.go` `excludeInvalidServiceBlocks`; `internal/component/config/loader.go` `LoadConfigForStart` | Leaves out the registered block of a walk failure and records it in `ExcludedBlocks` | Extends: a refusal of the parse leaves a block out too, with the same record and the same report (AC-6). The record gains what the block reserves (AC-1) |
| Blocks kept at start | `internal/component/config/service_blocks.go` `RegisterClosedBlock` | Keeps an authorization profile whose walk fails, and reports what stays closed | Extends: a refusal of the parse inside a closed block keeps the block too (AC-6, AC-8) |
| Definitions a start leaves out | `internal/component/config/service_blocks.go` `RegisterDefinitionBlock`, `excludedDefinitions` | A left-out group is remembered, so each block that names it is left out with it | Extends: a group the parse leaves out goes into the same record before the walk runs (AC-6) |
| Statement skipping | `internal/component/config/parser.go` `skipStatement`; `internal/component/config/setparser.go` `skipsLine` | Leaves out one whole statement or line whose name this build does not know, for the first pass | Extends: the start leaves out every statement or line of one registered block the same way, and parses again (AC-6) |
| Value refusal collection | `internal/component/config/parser_validation.go` `ParseDiagnostics`, `ParseSetDiagnostics` | Collects the value refusals of a config for `ze config validate` | Does not apply: it returns no tree, and it does not collect a wrong-type value or a refused list key |
| Parse that keeps refused values | `internal/component/config/parser_record.go` `KeepRefusedValues` | Stores a refused value as written, for the editor's hints | Does not apply, to the start or to the editor: it keeps no unknown name and no refused list key, it has no set form, and its tree must never be saved or applied |
| Lines the editor could not read | `internal/component/cli/editor_unknown_lines.go` `unknownLine`, `unknownLinesRefusal` | Keeps each unknown line of the set form beside the tree, and refuses a write that would lose it | Extends: the same list holds every refused statement of the stored config, in both forms, and a session commit reads the committed file through it (AC-7) |
| The addresses a BGP neighbor may connect from | `internal/component/config/bgp_neighbor_sources.go` `BGPNeighborSources` | One reader answers a peer's address and a group's ranges | Extends: it also answers for one peer or one group (AC-1) |
| Dynamic admission | `internal/component/bgp/reactor/reactor_dynamic.go` `admitDynamicPeer` | Gives an unknown address to the longest matching range, and refuses the address of a peer being replaced | Extends: it refuses a reserved address at the same point (AC-1 to AC-4) |
| Skipped peers | `internal/component/bgp/reactor/config.go` `PeersAndSkippedFromTree`; `internal/component/bgp/config/resolve.go` `ResolveBGPTree` | Report a peer that is incomplete, and a peer and a group that share a name | Extends: each answer also gives the addresses it reserves (AC-2, AC-3) |
| Reload journal and compensation | `internal/component/bgp/reactor/reactor_dynamic.go` `reconcileDynamicGroupsJournaled`; `internal/component/plugin/server/reload_compensation.go` | Restore the earlier dynamic groups, and the earlier tree | Extends: what is reserved is restored in the same steps, and the earlier tree is applied together with its record (AC-4) |
| Refusal of an incomplete peer or a shared name | `internal/component/bgp/config/resolve.go` `refuseIncompletePeers`, reached from `reloadPeersFromTree` | Refuses the config for a candidate and for the running tree alike | Extends: it refuses what the record that comes with the tree does not name. A candidate comes with no record (AC-4) |
| Answer "no changes" of a reload | `internal/component/plugin/server/reload.go` `reloadConfig` | Ends a reload whose file equals the running tree, before the candidate checks and `VerifyConfig` | Extends: while the record holds anything, those checks run first (AC-4). With an empty record it answers as today |
| Save of the running peers | `internal/component/bgp/plugins/cmd/peer/save.go` `handleBgpPeerSave` | Makes three checks that only refuse, then deletes from the file each `bgp peer` that does not run | Extends: one more check beside the three, that the record is empty (AC-9). The save itself does not change |
| Protection of images | `internal/plugins/container/imagestore/delete.go` `protectedImages` | Protects the current and the previous image of each configured container, from its generation record | Extends: it reads the generation record of each left-out container too (AC-5) |
| State sent at Stage 2 and again by callback | `internal/component/plugin/server/participant_filter_delivery.go`; `docs/architecture/api/process-protocol.md` | Sends a plugin its bus filter at Stage 2, and a changed filter by a callback the plugin may decline | Extends: the paths of the left-out blocks travel the same way (AC-5) |
| Report of a service that is not started | `cmd/ze/hub/service_not_started.go` `reportServiceNotStarted`, `checkServicesNotStarted`; `cmd/ze/hub/bng_start_refused.go` `clearServiceNotStarted` | One log line and one `ze doctor` finding for each left-out block | Extends: the report prints what is exposed or reserved, and the finding goes when the block is in force again (AC-4, AC-6) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "**A feature registers from `init()` in its own `register.go` and is discovered.** It never needs an edit to a switch, a factory, a field list, a help string or a completion table elsewhere" | agrees | BGP's registration answers what its block reserves, each owner states its own exposure, and the plugin channel carries paths. The config code names no feature |
| `docs/architecture/config/yang-config-design.md` | Value refusals | a page this spec modifies | "Daemon parsing still stops at its first error." | departs | Each parse still stops at its first refusal, but `ze start` then leaves out the registered block that holds it and parses again. Reload still stops there. This spec updates the section in the same change |
| `docs/guide/configuration.md` | Upgrading from a release that validated only on demand | a page this spec modifies | "**A value a registered validator refuses now stops the daemon.**" | departs | A refused value inside a registered block leaves out that block, and one outside every registered block still stops the daemon. This spec updates the section in the same change |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | the governing standard of the mandatory check | "[RFC7950-7.6.5-3] [MUST] Otherwise, the leaf MUST exist if the ancestor node exists in the data tree." | agrees | A start leaves out the block that holds the failure, so the tree Ze runs still meets the rule. A closed leaf that reads as not stated is reported |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration" | agrees | AC-6 applies this row to a value the parse refuses. The block is left out and reported, and commit and reload refuse it |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above" | agrees | Not touched: a data-plane mismatch keeps its own exclusion at start |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26" | agrees | The essential services register no block, so a refused value there refuses the start. `control-plane-protection` and `vpn ipsec` are not on this row's list, so Ze starts without them and reports what is exposed. One policy route is the question under `### Choices for Thomas` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | AC-2 and AC-3 make the whole boot follow this row: the rebuild of the boot no longer refuses what the start reported. The peer's address stays closed meanwhile. When that address cannot be read, no dynamic group accepts a member, which holds more than the affected peer; the design section says why |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries" | agrees | A peer left out at start is absent from the running tree, so the commit that corrects it adds and starts it, and ends its reservation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "fails at boot, ze keeps" | agrees | Not touched: the blocks are left out before any plugin starts |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the" | agrees | Not touched: no filter definition is delivered another way |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Not touched: no implied entry changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling" | agrees | AC-6 acts on the config before any plugin starts. The handling of a plugin that fails is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The built-in profiles need no definition, so a refused value in the file cannot reach them |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | A prefix list is a BGP filter, which registers no block. When its group is refused, the start is refused |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session" | agrees | Not touched: a reservation refuses only addresses of a peer or group that does not run |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session" | agrees | Not touched: no reactor command changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it" | agrees | Not touched: the data-plane verdict of a commit does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such" | agrees | Not touched: the data-plane verdict does not change |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not" | agrees | Not touched: no firewall verifier changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the" | agrees | Not touched: no selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs" | agrees | Not touched: no next-hop rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop" | agrees | Not touched: no next-hop rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled" | agrees | Not touched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit" | agrees | Not touched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Not touched: no next-hop rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes" | agrees | Not touched: no next-hop rule changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze" | agrees | Not touched: no filter chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config" | agrees | Not touched: no leaf changes shape |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow" | agrees | Not touched: no MPLS programming changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of" | agrees | The callback module changes, so its compiled form is generated again, as this row rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in" | agrees | Not touched: the generation on a first build stays |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor" | agrees | Not touched: no key binding changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X" | agrees | Not touched: no setting moves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BGP BFD leaves" | agrees | Not touched: the BFD leaves serve as the example of a failure only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "BFD client grammar across BGP" | agrees | Not touched: no BFD grammar changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption" | agrees | Opening a config that holds a refused value changes no draft, so what a session is offered stays the same |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity" | agrees | Not touched: adoption keeps its rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Not touched: adoption keeps its rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin" | agrees | Not touched: adoption keeps its rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Not touched: `set` and `delete` correct a refused statement, and no verb is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service itself" | agrees | The lists sit in the service's own block, so they are left out only together with the listener they guard |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds" | agrees | WireGuard registers no block, so a refused value in its lists refuses the start |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Not touched: no list type changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | A left-out group is never read as an empty one: whatever names it is left out too, or the start is refused |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "may stand alone in any address list and means nobody" | agrees | Not touched: the word keeps its meaning |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "whose own address list is the literal" | agrees | Not touched: the literal keeps its meaning |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule" | agrees | Not touched: no rule on empty groups changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by" | agrees | Leaving out a definition uses the registration that already takes its dependents with it, so no reference dangles |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form" | agrees | Not touched: no group form changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members" | agrees | Not touched: no rule on empty groups changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`" | agrees | Not touched: no group form changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A nonempty group with no address of the table’s family" | agrees | Not touched: no firewall rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | A list is never read with one of its members missing, because the whole block goes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access" | agrees | A list is never read with one of its members missing, because the whole block goes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | Not touched: this is a commit check, and AC-6 acts at start only |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning" | agrees | The check this row rules on stays as it is: a data plane that cannot run one policy route still stops the start. Whether a refused value in one policy route must stop the start too is the question under `### Choices for Thomas`, which quotes this row |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | Not touched: no kernel rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | Not touched: no group form changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Not touched: no URL rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier" | agrees | A refused `invert` leaves the whole group out. Dropping it alone would turn the group into its opposite |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Not touched: no group form changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Not touched: no kernel rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "beside `address-group`, `port-group`, `interface-group`, `mark-group` and `mac-group`" | agrees | Not touched: no group type is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "Add `external` as a 6th mutually exclusive" | agrees | Not touched: no group source is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded" | agrees | Not touched: no group type or source is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | The configure input and the new callback carry the same list, so the callback module declares it once and both use it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "Use `tcp-mss` for the fixed MSS" | agrees | Not touched: no leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | The closed-leaf exception of AC-8 serves this rule: a refused source address keeps the server entry, treats the source as not stated, and reports it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "The source address of the row above is set on each server" | agrees | The exception names one leaf of one server entry, so the other servers keep working |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Ze has no built-in server" | agrees | A left-out service gets no server in its place |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | The peer's `local-address` is to be a closed leaf, so a refused value there keeps the peer and the IPsec service and is reported |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Not touched: no completion changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the" | agrees | Not touched: a refused statement is shown as the file writes it |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups" | agrees | Not touched: no list display changes |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line" | agrees | The refusal of a refused statement stands on that statement's own line, so no hint moves to a header line |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never" | agrees | A report names each entry by the key the operator wrote. A deactivated peer is not left out and reserves nothing |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | This row is why the editor of the stored config must open a file that holds a refused value: the loose-file editor refuses that name |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "`connection md5` of a BGP peer, a group and a dynamic group" | agrees | A refused value in an MD5 setting holds the whole peer. The peer never runs without the MD5 the file asks for, and no dynamic group accepts it without that MD5 |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-09 | "A Ze release is named YY.WW.DR" | agrees | Not touched: the start reads the release stamp of a config only to decide whether history is tried first |
| `docs/architecture/config/system-update.md` | Design decisions | decision of 2026-12-17 | "is the build's number within its UTC day" | agrees | Not touched: no release number changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The blocks are left out before anything starts, so the order of what remains is unchanged. A refused value in `environment/ssh` itself starts Ze with no SSH: this row rules the order and the independence from BGP, not a wrong SSH block. The table "Blocks whose absence opens something" states that case |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | The order of what remains is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming" | agrees | Not touched: no start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | Not touched: no start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "The three ordering decisions of 2026-12-13 govern" | agrees | Not touched: no apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | Not touched: no apply order changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the" | agrees | Not touched: the new callback goes from Ze to the plugin and gives the plugin no operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Not touched: the callback is no event. When it fails, the plugin keeps the older list, which protects more data |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that" | agrees | Not touched: a block is left out before any plugin starts |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23" | agrees | Not touched: no origination grant changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Not touched: only the first pass of `ze start` changes, and `ze config validate` keeps its way |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "`ze_exabgp` is a dependent gate of `ze_bgp`" | agrees | Not touched: no build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | Each owner registers its own answers, so a feature compiled out takes them with it |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order" | agrees | Not touched: the tests assert which neighbor establishes, never an order of prefixes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start" | agrees | A looking glass with no `auth-mode` keeps its refusal, which leaves only the looking glass out |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | Not touched: no login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under" | agrees | Not touched: no login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC" | agrees | A closed profile gives less than written, never more, on this surface too |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no" | agrees | Not touched: no login changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and" | agrees | Not touched: no leaf is renamed |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a" | agrees | Not touched: no listener rule changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows" | agrees | Not touched: no listener rule changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active" | agrees | Not touched: a full restore keeps its rules |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore" | agrees | Not touched: a full restore keeps its rules |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker" | agrees | Not touched: no marker changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "modifies an existing config line" | agrees | Not touched: no display of implied values changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is" | agrees | Not touched: the left-out paths are part of the plugin's configuration and no bus message |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list written on a participant" | agrees | Not touched: no bus rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "list limits who may address" | agrees | Not touched: no bus rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive" | agrees | Not touched: no bus rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the" | agrees | Not touched: no bus rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate" | agrees | Not touched: no bus rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered" | agrees | Not touched: no bus display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on" | agrees | Not touched: a refused value in `environment gnmi` leaves the whole listener out |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not" | agrees | Not touched: no distribution setting changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | A refused value in one of these blocks leaves the whole listener out, so nothing listens without its login check |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit" | agrees | Not touched: no route origination changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Not touched: no dissemination rule changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | An API session opens the stored config as the editor does, and its commit is refused while a refused value remains |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the" | agrees | Not touched: no certificate change at reload |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning" | agrees | Not touched: no fleet editing changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "For a declared device that" | agrees | Not touched: no fleet alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | Not touched: no fleet alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose the following rule for Resource high at reconnect." | agrees | Not touched: no fleet alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears" | agrees | Not touched: no fleet alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | Not touched: no staged rollout changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Add the device Alarms tab”." | agrees | Not touched: no fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | Not touched: no default build changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and" | agrees | Not touched: no interop scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow" | agrees | Not touched: no interop scenario changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper" | agrees | Not touched: no interop scenario changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve" | agrees | Not touched: no listener rule changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass" | agrees | Not touched: no TLS material changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be" | agrees | AC-6 follows this row's rule for a refused value: the failing service stays down at start, the others serve, and a reload stays refused |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "mode the RFC 8522 API" | agrees | Not touched: no listener rule changes |
| `docs/architecture/mcp/overview.md` | Design decisions | decision of 2026-12-22 | "MCP gives no access to a caller that did not log in." | agrees | A refused value inside `environment mcp` leaves the whole MCP block out, so it opens no listener and weakens no credential check |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it" | agrees | Not touched: a refused value is found before any server is asked. A login method registers no block, so a refused value there refuses the start |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "with an address group: a list fed by DNS names" | agrees | Not touched: no source of a group's members changes |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Not touched: no change log changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry" | agrees | Not touched: no firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share" | agrees | Not touched: no firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address" | agrees | Not touched: no firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-13 cross-table row above is narrowed" | agrees | Not touched: no firewall set changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | Not touched: no firewall reload changes |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list is downloaded" | agrees | AC-1 refuses a reserved address before any member is built, so it opens no session without its list. A member of any other address waits for its list as this row rules |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval" | agrees | Not touched: no list refresh changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer" | agrees | Not touched: AC-1 refuses a connection, not a route |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening" | agrees | Not touched: no route is suppressed |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Not touched: no re-advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement" | agrees | Not touched: no re-advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Not touched: no link scope changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh" | agrees | Not touched: no route refresh changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Not touched: no ExaBGP format changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint" | agrees | Not touched: no endpoint changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Not touched: no bus setting changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | Not touched: no message format changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit" | agrees | Not touched: no RIB code changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next" | agrees | Not touched: no next-hop resolution changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH" | agrees | Not touched: no UPDATE changes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a" | agrees | Not touched: no UPDATE changes |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | Not touched: no route attribute changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful" | agrees | Not touched: no graceful-restart leaf changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | Not touched: no community of a route changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Toward an IBGP neighbour without LLGR" | agrees | Not touched: no community of a route changes |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "The IPsec engine (the `ike` plugin) runs inside the daemon only" | agrees | Not touched: this spec does not change where the engine runs. A refused value under `vpn ipsec` leaves IPsec out at start, and the report states what is exposed |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | - | "When no Linux XFRM policy matches a packet, the default policy of the network namespace decides, and a new namespace accepts in all three directions (IN, FWD, OUT). The packet then keeps the route it had, with no transform, so traffic meant for a tunnel leaves in clear when no policy matches it. Ze changes the FWD default only, and only while its IPsec engine runs." | agrees | This is the exposure AC-6 (g) reports. A start without `vpn ipsec` does not run the IPsec engine, so Ze installs no policy and no final entry, and leaves the kernel's default, which accepts |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | A left-out image server opens no listener. Its `listen-interface` is never guessed |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | A left-out resolver is reported and has no fallback to the host's resolver |
| `docs/features/dns-resolver.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | A left-out resolver is reported and has no fallback to the host's resolver |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default" | agrees | Not touched: `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer" | agrees | Not touched: `ze init` does not change |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address" | agrees | Not touched: no interface command is added |
| `docs/architecture/appliance/self-update.md` | Design decisions | decision of 2026-11-28 | "The automatic update is for" | agrees | Not touched: `system/update-check` stays a registered block |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | Not touched: no completion changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged" | agrees | Not touched: no command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Not touched: no configuration path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Not touched: no install path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Not touched: no launcher changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | Not touched: no systemd unit changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Not touched: no installed version is added or removed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Not touched: no command changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | Not touched: no installer changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | Not touched: the start needs no new right |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Not touched: no installed file changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit" | agrees | Not touched: no systemd unit changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is" | agrees | Not touched: no marker changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "output, a record holding scalar" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "MTU, MAC address, and interface/IP" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into `show bgp`" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "field names across all five `show bgp` peer-row commands" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "keys declares one default selector" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "When the one word typed after a command names a view" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of its" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "key has the BGP address family as its type (the" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Before the first release Ze owes no backward compatibility" | agrees | No old form is kept: every editor of the stored config moves to the one reader |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "The one word typed after `show bgp rib` is an IP form" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "names the configured peer in `name`, not `peer`" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Every operational JSON key and every displayed CLI table heading" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "On `show bgp peer`, the default key is `name`" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "`name` selects a configured name only" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | Not touched: AC-9 adds a refusal, and no command, view, pipe or answer field changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A config file at `ze start`, in file form or set form. The same file opened by an editor. A connection to the BGP port.

### Transformation Path
1. The start parses the file. A refusal inside a registered block leaves out every copy of that block, records it in `ExcludedBlocks`, and the start parses again (AC-6).
2. The walk runs on the tree that remains, as today. A failure there leaves its block out, as today.
3. When a block is left out, for either reason, the owner's registration says what the block still reserves, and the record carries the answer (AC-1).
4. The BGP loader builds the peers. For a peer it skips as incomplete, and for a peer and a group that share a name, it answers what they reserve from the tree (AC-2, AC-3).
5. The loader hands all reservations to the reactor together with the dynamic groups. `admitDynamicPeer` refuses a connection from a reserved address, and one whose longest matching range is a reserved range.
6. The plugin server sends each plugin the paths of the left-out blocks under the configuration roots it reads (AC-5).
7. Whoever applies a tree that already runs hands over its record with it: the rebuild of the running peers, the return to the earlier tree after a refused reload, and a BGP plugin that starts again (AC-4).
8. While the record holds anything, a commit or reload judges its candidate, the peers included, before it may answer "no changes". One that is accepted, its later steps included, replaces the running tree and empties the record beside it. The reservations, the paths a plugin holds and the `ze doctor` findings follow the record (AC-4).
9. In the editor, the reader of the stored config keeps each refused statement beside the tree. A commit is refused while one remains (AC-7).
10. `update bgp config` reads the record before it opens the file, and is refused while the record holds a block (AC-9).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config to BGP reactor | The record carries what BGP's registration answered, and the BGP loader hands it to the reactor | No |
| Plugin server to plugin | A new field of the Stage 2 configure input, and a callback that carries the same field when it changes | No |
| Start to the running configuration | The record of the left-out blocks is held beside the running tree, and replaced and restored with it | No |

### Changed-Wire Census

One wire changes: the plugin protocol. The Stage 2 configure input gains the optional field `left-out-blocks`, a list of configuration paths such as `container/instance[web]`. A new callback `ze-plugin-callback:left-out-blocks` carries the same list when it changes. The config file syntax and the BGP messages do not change. No command is added, and no answer of a command gains a field: AC-9 adds one refusal to `update bgp config`, as an operator error, a form the command already answers with.

**Search evidence:** Searched `internal/`, `pkg/`, `cmd/` and `docs/` for `ConfigureInput`, `SendConfigure`, `ParticipantFilterInput`, `participant-filter` and `callback:configure`. Positive control: the field `participant-filter` of the same input was found at its writer, its SDK reader, its YANG declaration and its page. The tests that send a configure input by hand set no new field and keep working.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 2 configure input | writer | `internal/component/plugin/server/startup.go` `deliverConfigRPCWithRefresh` -> `internal/component/plugin/ipc/configure_serving.go` `SendConfigureServing` -> `SendConfigure` | Builds `ConfigureInput` from sections, claims, bus catalog and filter | Changes: adds the field when a block under one of the plugin's roots was left out, and omits it otherwise |
| Stage 2 configure input | reader | `pkg/plugin/sdk/sdk_dispatch.go` `handleConfigure` | Reads the input and stores claims, catalog and filter before the plugin's own handler runs | Changes: stores the list the same way, so the handler can read it |
| Stage 2 configure input | reader | A third-party plugin that speaks the protocol without the SDK, documented in `docs/plugin-development/protocol.md` | Reads JSON objects by field name | Preserved: an absent or unknown field changes nothing for it |
| `left-out-blocks` callback | writer | `internal/component/plugin/server`, beside `participant_filter_delivery.go` | New. Follows `sendParticipantFilter` | New: sent only to a running plugin whose last list differs |
| `left-out-blocks` callback | reader | `pkg/plugin/sdk/sdk_dispatch.go`, beside `handleParticipantFilter` | New. The container plugin registers a handler | New: replaces the stored list |
| `left-out-blocks` callback | reader | A third-party plugin without the SDK | `optionalParticipantFilter` already accepts "unknown method" and "not-understood" for the filter callback | New: the same two answers are accepted, and the plugin keeps the list it had |
| YANG declaration of the callbacks | writer | `internal/core/ipc/yang/ze-plugin-callback.yang` | Declares the configure input and the filter callback | Changes: declares the field and the callback |
| YANG declaration of the callbacks | reader | The compiled form of that module in `internal/core/ipc/yang` | Generated from the module, not edited | Changes: generated again |

### Integration Points
- `LoadConfigForStart` and `FirstPass` (`internal/component/config`) - leave out the block the parse refuses, with one shared rule, so both give the same answer.
- `RegisterServiceBlock` (`internal/component/config/service_blocks.go`) - a registration may add what the block reserves and what its absence exposes.
- `CreateReactorFromTree` and `createTreeReloadFunc` (`internal/component/bgp/config/loader_create.go`) - hand the reservations over with the dynamic groups.
- `reloadPeersFromTree` (`internal/component/bgp/config/loader_create.go`) - the one reader of BGP peers behind a candidate and behind a running tree. It takes the record with the tree, leaves out what the record names, and refuses everything else as today. With no record it refuses as today, so a candidate is judged as today.
- `RebuildRunningPeers` (`internal/component/bgp/reactor/reload_tree.go`) - hands over the record with the running tree, at the boot and at each later rebuild.
- `reloadCompensation`, `restoreReload` (`internal/component/plugin/server/reload_compensation.go`) - keep the record beside the earlier tree. The record is put back first, before the owners the reload removed are started again. The reverse transaction, its checks and `ApplyConfigDiff` get it with the earlier tree.
- `BindConfigTransaction` (`internal/component/bgp/reactor/operation_candidate.go`) - binds the record together with the tree, so a check of a reverse transaction tolerates what the start tolerated. For a reverse transaction it binds on a daemon started from a file too, which today reads the stored file there. On such a daemon the release of the binding must leave later forward transactions on the stored file: today `operationCandidateSlot.drop` keeps the identity of the released transaction, and every other transaction is then refused with "has no active fileless candidate". Only a late callback of the released transaction itself stays refused.
- `createReactorFromCoordinator` (`internal/component/bgp/config/register.go`) with `LoadRunningConfig` (`internal/component/config/loader.go`) - a BGP plugin that starts reads the record beside the running tree, whether the boot, the recovery of a refused reload or a restart of the plugin starts it.
- `reloadConfig` and the acceptance of the outer scope (`internal/component/plugin/server/reload.go`) - the one place that empties the record. While the record holds anything, `reloadConfig` runs the candidate checks and the reactor's `VerifyConfig` before it may answer "no changes".
- `handleBgpPeerSave` (`internal/component/bgp/plugins/cmd/peer/save.go`) - asks the plugin server for the record, right after the three checks it makes today. It already holds the plugin server, which holds the record beside the running tree.
- `protectedImages`, `ClearLayer`, `CheckStorageUsage` (`internal/plugins/container/imagestore`) - read the list of left-out containers beside the configured ones.
- `NewEditorWithStorage` (`internal/component/cli/editor.go`) - the one reader behind the SSH editor, the attached console, `ze config edit`, the web editor and an API config session.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | The start, the first pass and the editor read the file through the one parser. The reservation reaches the reactor through the BGP loader |
| No unintended coupling (components stay isolated) | No | `internal/component/config` carries the answer of a registration and does not read it. The container plugin learns paths from the protocol, not from the config package |
| No duplicated functionality (extends existing, does not recreate) | No | One record, one address reader, one list of statements beside the editor's tree, and the delivery the bus filter already has |
| Zero-copy preserved where applicable (refs, not copies) | No | Start, commit and connection admission only. No message path changes |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | What a block reserves and what its absence exposes are answers of its registration. The protocol field names no feature |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Searched for every caller of `RegisterServiceBlock` and `RegisterServiceChildren`: each sits in the package that owns the block. The new callback joins the YANG declaration of the callbacks |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Today `ze start` exits 1 for a peer with no `session asn remote`, and for a peer and a group that share a name, and a reload that changes something refuses both. So the hole that is open today is the one of AC-1 only. AC-2 and AC-3 stay needed: the decision of 2026-12-01 says the start must not stop for one peer, and once it does not, the same hole opens there | Read, not run: `OnRoutingActivate` -> `RebuildRunningPeers` -> `ApplyConfigDiff` -> `loadPeersFromConfig` -> `reloadPeersFromTree` -> `refuseIncompletePeers`, and the refusal is the daemon's startup error. `test/ui/doctor-bgp-peer-incomplete.ci` says the opposite in a comment and starts no daemon | The hole of AC-2 and AC-3 is open today already. The work is the same, and the tests are red for the other reason | The first red run of the two `.ci` tests of AC-2 and AC-3 | unvalidated |
| A-2 | Every refusal of the parse can name the registered block it sits in | `parser_diagnostics.go`: the refusal of a value collects its path, and the parser holds the path it is in when it refuses a name | A refusal with no block refuses the start, as today. Nothing opens, but the service still holds the start | `TestStartExcludesRefusedValueBlock`, one case for each kind of refusal in both forms | unvalidated |
| A-3 | An authorization entry with no action and nothing to compare denies every command that reaches it, so one such entry in first place closes a section, also for a user with a second profile | `internal/component/authz/authz.go` `authorizeDetail`: the first profile with a matching entry decides. Read, not run | A closed profile would allow a command | `TestStartClosesRefusedProfile`, with a user of one profile and a user of two | unvalidated |
| A-4 | A commit that brings a left-out block back starts its service while Ze runs, for every registered block except those that bind only at a start, as L2TP does | `reload.go` starts the plugin of an added root; `bng_start_refused.go` says L2TP needs a restart. The other registrations were not traced | The finding of one more service goes only at the next start | Phase 4 lists each registered block with its answer. `TestCorrectedBlockLeavesReport` holds one of each kind | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A block left out opens something the file closed | A refused value in a deny list, a profile or an access list, followed by an access the file denies | The table "Blocks whose absence opens something" lists each case and what the start does. `control-plane-protection` and `vpn ipsec` stay exposed until the correction, by the decisions of 2026-11-26 and 2026-11-29, and the report says so. One policy route is the question for Thomas |
| R-2 | When the address of a left-out peer cannot be read, no dynamic group accepts a member until the correction | An exchange-point router accepts no dynamic neighbor after a start | The report of the peer says so and names the fix. Accepting members instead could give the peer's address to a group without its MD5 and filters |
| R-3 | A reservation outlives its reason, and a valid neighbor stays refused | The operator deletes the left-out peer from the file, reloads, and the group still refuses the address | An accepted reload empties the record even when the file then equals the running tree. It is accepted only after it was judged, so a file that still holds an incomplete peer or a shared name is refused and releases nothing. `TestReloadWithoutChangesReleasesReservation` and `test/reload/unchanged-reload-keeps-incomplete-peer.ci` hold the two sides |
| R-4 | A reload that is refused late loses the reservation, because the earlier tree does not hold the left-out block | After a rolled-back reload, a dynamic group accepts the address | The record is kept beside the earlier tree and restored with it. `TestRolledBackReloadRestoresReservation` |
| R-5 | The start tolerates an incomplete peer or a shared name, and a later use of the same running tree refuses it: the rebuild of the boot, a rebuild while Ze runs, the return to the tree after a refused reload, a check in its reverse transaction, or a BGP plugin that starts again | `ze start` ends with an error that names an incomplete peer. Or, after one refused reload, every later reload fails with that refusal, the correcting one included, because the compensation stays pending | One rule: applying a tree that already runs tolerates what the start tolerated, and only a candidate is refused. The record travels with the tree to every one of these places. The `.ci` tests of AC-1 to AC-3 pass through the whole boot, and `test/reload/refused-reload-keeps-incomplete-peer.ci` through a refused reload and the correction after it |
| R-6 | Ze starts on a config that `ze config validate` refuses, and the operator does not notice the service that is down | A left-out block is in no log line and `ze doctor` is silent | The start reports each block under `doctor-service-not-started` with the refused value and its fix, as for a walk failure |
| R-7 | Ze starts, and the operator cannot correct the stored config | The editor prints `parse configuration` and exits, or it opens and its commit answers `parse config` | AC-7 lands in the same change as AC-6. Its tests end with the committed correction, not with the opened editor |
| R-8 | A block written twice loses one copy only, and the service starts without the deny list that stood in the other copy | A service listens although one of its statements was refused | The start leaves out every occurrence of the block. `TestStartLeavesOutEveryCopyOfBlock` |
| R-9 | A container left out at start looks removed, and `ze doctor` offers the command that deletes its data | `doctor-container-store-orphan`, `doctor-container-store-full` or `doctor-container-storage-full` offers a command that would delete data of a container the file still holds | AC-5 lands before any container block can be left out. Until then a failure under `container` refuses the start, as today, and no data is at risk |
| R-10 | The callback that ends the protection of a container does not reach the plugin | A log line names the failed delivery | The plugin keeps the older list, so it protects data it could release. It never deletes data it should keep |
| R-11 | `update bgp config` deletes a left-out peer from the file, and opens its address to a dynamic group | The answer lists under `removed` a peer that nobody deleted | The command is refused while the record holds a block (AC-9). `TestSaveRefusedWhileRecordHoldsBlock` |
| R-12 | The commit that makes the save possible again starts a peer that `delete bgp peer` had stopped, because the file still declares it | A session comes up that the operator had ended | Every reload does this today. The refusal of AC-9 says it, and says how to avoid it: delete that peer in the same commit |
| R-13 | A neighbor enters through a dynamic group while a reload that deleted its peer is applied, and stays after that reload is refused | A dynamic member runs from a reserved address | The return of a reservation removes each dynamic member it covers. `TestReloadRollbackRestoresReservation` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A dynamic group could refuse a valid neighbor, or accept a neighbor it must refuse. A service could start on less than the file says, or a deny rule could be lost. A commit could lose a statement. Container data could be offered for deletion |
| How is it reverted? | One revert for each landed change, the newest first. AC-1 to AC-4 with AC-9, AC-5, AC-6 with AC-7, and AC-8 each land on their own |
| Who else touches this path? | `plan/release/fixes/spec-validation-walks-every-schema-section.md` (the walk and the start-time blocks), `plan/release/fixes/spec-outbound-source-address-explicit.md` and `plan/release/fixes/spec-ipsec-local-address-explicit.md` (closed leaves) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A connection from the address of a BGP peer the start left out, inside a wider dynamic range | → | `ReadConfigForStart` records what the block reserves -> the BGP loader hands it to the reactor -> `admitDynamicPeer` refuses the address | `test/plugin/left-out-peer-not-taken-by-dynamic-group.ci` |
| The same, for a peer with no `session asn remote` | → | `PeersAndSkippedFromTree` answers the reservation -> the rebuild of the boot keeps it -> `admitDynamicPeer` | `test/plugin/incomplete-peer-not-taken-by-dynamic-group.ci` |
| The same, for a peer and a group that share a name | → | `ResolveBGPTree` answers the reservation -> the rebuild of the boot keeps it -> `admitDynamicPeer` | `test/plugin/name-shared-peer-not-taken-by-dynamic-group.ci` |
| A reload that the daemon refuses after the reactor applied it | → | `restoreReload` restores the tree and the record -> the reactor reserves the address again | `TestRolledBackReloadRestoresReservation` |
| A commit that corrects an incomplete peer and that a later step refuses, then the same correction again | → | `restoreReload` -> `ApplyConfigDiff` with the earlier tree and its record -> `reloadPeersFromTree` tolerates it -> the next commit passes | `test/reload/refused-reload-keeps-incomplete-peer.ci` |
| SIGHUP on the unchanged file while an incomplete peer or a shared name is in the record | → | `reloadConfig` judges the candidate before "no changes" -> `VerifyConfig` -> `reloadPeersFromTree` refuses it -> the record stays | `test/reload/unchanged-reload-keeps-incomplete-peer.ci`, `TestReloadWithoutChangesReleasesReservation` |
| `update bgp config` on a Ze whose start left out a peer | → | `handleBgpPeerSave` reads the record in the plugin server and refuses before it opens the file | `test/plugin/save-refused-while-peer-left-out.ci`, `TestSaveRefusedWhileRecordHoldsBlock` |
| `delete container image all` while a container is left out | → | `DeleteAllImages` -> `protectedImages` reads the generation record of the left-out container | `TestLeftOutContainerKeepsItsImages` |
| A left-out block under a root a plugin reads | → | The plugin server's Stage 2 delivery -> the SDK -> `answerStoreOrphan` | `TestConfigureCarriesLeftOutBlocks`, `TestStoreOrphanSparesLeftOutContainer` |
| `ze start` on a config with a value the YANG type refuses inside `service tftp-server` | → | `ReadConfigForStart` leaves out the block the parse refuses and parses again, then `excludeInvalidServiceBlocks` | `test/plugin/start-leaves-out-refused-value.ci`, `TestStartExcludesRefusedValueBlock` |
| The SSH editor opened on the stored config of that running Ze | → | `NewEditorWithStorage` -> `parseEditingLines`, then `commitSession`, which reads the committed file the same way | `test/plugin/editor-corrects-value-refused-at-start.ci`, `TestSessionCommitCorrectsRefusedStatement` |
| The web editor opened on the same stored config | → | `EditorManager.GetOrCreate` -> `configMutationOwner.editorFactory` -> `NewEditorWithStorage` | `TestWebEditorOpensRefusedValue` |

## Acceptance Criteria

Every criterion is a proposal of 2026-12-22, awaiting Thomas's approval.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `ze start` leaves out the registered block of: (a) a static BGP peer whose remote address lies in the range of a dynamic group that starts; (b) a dynamic group whose range lies in the wider range of another; (c) a peer whose remote address is itself the refused value, once AC-6 lets Ze start with it | **(a)** A connection from that address is refused, and the group accepts the other addresses of its range. **(b)** A connection from the left-out range, or from the address of a static peer of the left-out group, is refused, and the rest of the wider range is accepted. **(c)** Every connection that only a dynamic group could accept is refused, and the static peers run. The report of the left-out block says which addresses are refused, and for (c) that every dynamic neighbor is. BGP's registration gives the answer, so `internal/component/config` names no BGP leaf for it | A more specific range of a running group, inside a left-out range, still accepts its own addresses, because the file gives them to that group. A peer the operator deactivated is not left out: it reserves nothing, as today |
| AC-2 | `ze start` on a config where the BGP builder skips a static peer as incomplete, reproduced with a peer that has no `session asn remote` and whose address lies in the range of a dynamic group | Ze starts and stays in service. The other peers run, the skipped peer is reported as today, and a connection from its address is refused. The report says that its address is refused to dynamic groups. Commit and reload refuse every config that still holds the incomplete peer. For a config that changes something this is as today. For the unchanged file it is new: the reload code of today would answer "no changes" (AC-4) | A peer that writes no remote address claims none, so it reserves nothing and the groups accept as today. A static peer that writes `ip dynamic` names no address either, and holds a value for each required setting: the start, a commit and a reload accept the file and leave that peer out with today's report, so it is not in the record. This is the agent's reading |
| AC-3 | `ze start` on a config where a static peer and a dynamic group share a name, beside a wider dynamic group | Ze starts and stays in service. The peer and the group are reported as today, the other members run, and a connection from the peer's address or from the group's range is refused. Commit and reload refuse every config that still holds the shared name, the unchanged file included, as in AC-2 | The rest of the wider range is accepted, because no other block claims it. When the group that shares the name is not dynamic, only the peer is left out, as today, and only its address is reserved |
| AC-4 | After a start of AC-1, AC-2 or AC-3: (a) the boot rebuilds the peers before they start; (b) a commit or a reload is refused, by a check, by the reactor, or by a later step after the reactor applied it; (c) a commit or a reload is accepted, also when it only deletes the left-out block and so changes nothing that runs; (d) the BGP plugin starts again, or the peers are rebuilt, while Ze runs; (e) a reload changes nothing that runs, but its file still holds an incomplete peer or a shared name: the file is unchanged, or only another, left-out block was deleted from it | **One rule:** applying a tree that already runs tolerates what the start tolerated in it, and only a candidate is refused. **Every candidate is judged:** while the record holds anything, a commit or reload never answers "no changes" before the candidate is judged, its peers included. **(a)**, **(b)** and **(d)** The same peers run and the same addresses are refused as before. For **(b)** this holds after a start with an incomplete peer or a shared name too: the return to the earlier configuration succeeds, its own checks included, so no later commit or reload fails because of an unfinished return. The commit that corrects the peer then passes. A dynamic member that came in while the refused reload was applied, from an address that is reserved again, is removed. **(e)** The reload is refused and names the incomplete peer or the shared name. The whole record stays, that of a block just deleted from the file included, and the same addresses are refused. **(c)** The candidate holds no refused, incomplete or shared-name block. Exactly the new configuration decides: a corrected peer runs with its own MD5 and filters, a deleted peer's address is open to the dynamic groups, and `ze doctor` no longer reports the block | None. The record of what a start left out has no life of its own: it is replaced, restored and dropped with the running configuration |
| AC-5 | Ze runs with one container left out by the start, and the store holds its current image, its previous image, its writable layer and a volume of it | `ze doctor` names the container as left out and tells the operator to correct its configuration. `delete container image digest` refuses for its current and its previous image. `delete container image all` keeps both and lists them under `kept`. `clear container layer` and `delete container volume` refuse for it, and the volume list shows its volumes as declared. No finding and no raised issue offers a command that would delete any of these: not the orphan finding, not the finding of a full store, not a fetch that lacks space, not a layer or a volume that reached its cap, and not a cap that cannot be applied. A finding may still offer `delete container image all`, because that command keeps the images. Where a finding would offer to clear the layer or to delete the volume, it offers the correction of the configuration. The plugin learns the path of the container from Ze, as an in-process plugin and as a forked one. When an accepted configuration no longer holds the container, its data is an orphan as today, and its images can be deleted | A container the file does not hold is an orphan as today. When the whole `container` section is left out, the plugin does not run, so nothing is reported and nothing can be deleted |
| AC-6 | `ze start` on a config that holds a refused value or an unknown name, in file form and in set form: (a) in a registered block, reproduced with `service tftp-server timeout 0` and with a misspelled leaf in the same block, beside healthy services; (b) in a leaf at a fixed path registered as a closed block; (c) in an authorization profile, reproduced with a refused `regex` value in a deny entry, a refused entry number and a refused `default-action`; (d) outside every registered block; (e) a brace that is not closed, inside a registered block; (f) in a block the file writes twice, with a `deny-from` list in one copy and the refused value in the other; (g) in `control-plane-protection` and in `vpn ipsec`; (h) in an address group a service's `deny-from` names | **(a)** Ze runs without the TFTP server. The log and `ze doctor` report `doctor-service-not-started` with `service tftp-server timeout: "0" is outside the accepted range`, `timeout accepts a value in 1..255`, and the fix in the form of the file: `fix: timeout <1..255>;` in file form, the matching `set` line in set form. The whole block is left out, every copy of it in file form and every line under its path in set form: the refused value alone is never dropped or replaced by its default. The report says that a commit of the correction starts the service, or that a restart does when the service binds only at a start. **(b)** The entry and its other values stay in force, the leaf reads as not stated, and `ExcludedBlocks` holds the entry with its `KeptEffect` and the parser's refusal and fix. **(c)** Ze runs and the profile stays in force. No command the written profile denies is allowed, and the profile is reported with its `KeptEffect`. **(d)** and **(e)** The start is refused with the verdict of `ze config validate`. **(f)** The service does not start, in both forms. **(g)** Ze runs without the block. The report gives the refusal and states what is exposed until the correction: for `control-plane-protection`, that the BGP port answers every source; for `vpn ipsec`, that traffic meant for a tunnel can leave in clear. **(h)** The service is left out too, and its report names the group as the cause, not an unknown group. **In every case:** the file on disk is not rewritten; commit, reload and `ze config validate` refuse the whole config with today's text; a list entry is named by its key; the first pass and the full parse give the same answer; a config stamped by a newer release is recovered from history first | A refused value in a `policy route` follows Thomas's answer under `### Choices for Thomas`. Until he answers, it refuses the start as today. The exposure of (g) stands until the correction, by the decisions of 2026-11-26 and 2026-11-29 |
| AC-7 | The editor of the stored config opens a config that holds a refused value, an unknown name or a refused list key in a registered block, in file form and in set form: over SSH, on the attached console, with `ze config edit`, in the web editor, and in an API config session (REST, gRPC, gNMI) | The editor opens and shows each refused statement as written, its secrets masked, with its refusal and fix. A commit that would lose one is refused and names every one that remains, whatever else the commit changes. The operator corrects a refused statement with a `set`, or removes it with a `delete` of its path as written, or of a block that holds it, also when this build does not know the name. The commit that resolves the last one passes, and the service that was left out starts as AC-6 (a) reports. A forced session commit is refused as well. No part of Ze ever applies a refused value | A file with a broken structure still does not open, because its statements cannot be placed. It is corrected with `ze config edit -f` on a copy, then loaded. An editor with no session keeps its rules of today: a forced write in set form leaves the statements out and names each one, and in file form the write is refused. `update bgp config` is such an editor and has no force, so it refuses a file that someone changed after the start and that now holds a refused statement |
| AC-8 | `ze start` on a config that holds a refused value in a leaf below a list entry that is registered as a closed block, such as the source address of one RADIUS server | The entry and every other value of it stay in force, the leaf reads as not stated and never as its default, and the entry is reported with its `KeptEffect` and the parser's refusal and fix, as in AC-6 (b) | A refused value in another leaf of the same entry follows AC-6, because only the registered leaf is closed |
| AC-9 | `update bgp config` while the record of what the start left out holds a block, after a start of AC-1, AC-2, AC-3 or AC-6. A peer that `create bgp peer` built runs, and a peer that `delete bgp peer` removed is still in the file | The command is refused as a whole, before it opens the file. The file does not change, the same peers run, the same addresses are refused, and `ze doctor` reports the same blocks. The refusal names every block of the record by its path and the reason, secrets masked: a peer, a group, a block outside `bgp`, and a block the start kept closed. It says that the command ends in a commit, and that every commit is refused until each of these blocks is corrected or deleted, which is true of every kind. Its last line is the next step: correct or delete each block, commit, then run `update bgp config` again. It also says what that commit does to the peers of the two commands: a created peer keeps running, and a deleted peer that the file still declares starts again unless the same commit deletes it. After that commit the command works as today: the created peer, which ran all the time, is written to the file | When the correcting commit declares a peer with the name or the address of a created one, the peer of the file takes over, as today. Once the record is empty nothing is refused, also while a service that only a restart starts keeps its `ze doctor` finding. A feature that a start turned off because the data plane cannot run it has a record of its own and is no `bgp peer`, so it does not block the command |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Restarts an exchange router whose file names a missing BFD profile on one static peer, inside the range of a dynamic group | config file → `ze start` → the peer is left out and its address reserved → the dynamic group refuses that address and accepts the others → the corrected commit brings the peer up with its own MD5 and filters | `test/plugin/left-out-peer-not-taken-by-dynamic-group.ci` |
| 2 | Restarts a router where one static peer has no `session asn remote` | config file → `ze start` → the peer is skipped and reported → its address is refused → the other peers run | `test/plugin/incomplete-peer-not-taken-by-dynamic-group.ci` |
| 3 | Restarts a router whose file holds a wrong TFTP timeout, logs in over SSH and corrects it | config file → `ze start` → the TFTP block is left out and the file parsed again → BGP and SSH run → the editor opens the stored config → the corrected commit starts the TFTP server and ends the finding | `test/plugin/start-leaves-out-refused-value.ci`, `test/plugin/editor-corrects-value-refused-at-start.ci` |
| 4 | Runs `ze doctor` on a router that left one container out | the start's record → Stage 2 of the container plugin → the store check names the container as left out | `TestConfigureCarriesLeftOutBlocks`, `TestStoreOrphanSparesLeftOutContainer`, and `test/container/doctor-left-out-container-keeps-data.ci` once a container block is registered |
| 5 | Frees space on that router with `delete container image all` | command → the store reads the generation record of the left-out container → its two images are listed under `kept` → the corrected container starts from its own image | `TestLeftOutContainerKeepsItsImages` |
| 6 | Commits the missing `session asn remote`, and another part of the commit is refused late | commit → the reactor applies it → a later step refuses → the earlier configuration returns with its record → the second commit passes | `test/reload/refused-reload-keeps-incomplete-peer.ci` |
| 7 | Reloads the unchanged file of a router whose start tolerated an incomplete peer | SIGHUP → the peers of the file are judged → the reload is refused and names the peer → its address stays refused to the dynamic groups → the reload of the corrected file is accepted | `test/reload/unchanged-reload-keeps-incomplete-peer.ci` |
| 8 | Creates a peer on a router that left one peer out, then runs `update bgp config` | command → refused, naming the left-out peer and the next step → the corrected commit starts that peer, and the created peer keeps running → the command writes the created peer | `test/plugin/save-refused-while-peer-left-out.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestBlockReservationReachesRecord` (`internal/component/config`) | AC-1: a test owner registers what its block reserves. Its answer is in the record of a block the walk leaves out, and with AC-6 of one the parse leaves out. An answer it cannot read says so | |
| `TestLeftOutPeerReservesItsAddress` (`internal/component/bgp/plugin`) | AC-1: the reservation of a peer reads its address from the peer, its group or the `bgp` level. A left-out group reserves its ranges and its static peers' addresses. A refused address is reported as unreadable | |
| `TestReservedAddressAdmitsNoDynamicPeer` (`internal/component/bgp/reactor`) | AC-1: a reserved address and a reserved range admit nobody, a neighbor outside them is admitted, a longer range of another group still admits, and an unreadable reservation admits nobody at all | |
| `TestSkippedPeerReservesItsAddress` (`internal/component/bgp/config`) | AC-2, AC-3: a peer with no `session asn remote` reserves its address, one with no remote address reserves nothing, one with `ip dynamic` reserves nothing and is not in the record, and a peer and a dynamic group that share a name reserve the address and the range. With a group that is not dynamic, only the peer's address is reserved | |
| `TestBootRebuildKeepsReservations` (`internal/component/bgp/config`) | AC-4 (a): a rebuild of the running tree leaves out the same peers as the start and keeps every reservation, while the same tree offered as a commit, with no record, is refused. A second incomplete peer that the record does not name is refused too | |
| `TestReloadRollbackRestoresReservation` (`internal/component/bgp/reactor`) | AC-4 (b): when the reactor's own journal rolls back, groups and reservations return together, and a dynamic member admitted meanwhile from a reserved address is removed | |
| `TestRolledBackReloadRestoresReservation` (`internal/component/plugin/server`) | AC-4 (b): when a later step refuses a reload the reactor applied, the restored tree has its record again, and an owner the recovery restarts already sees that record. The case where the refused commit removed the whole `bgp` section is one of them | |
| `TestRefusedReloadReturnsToToleratedTree` (`internal/component/bgp/config`) | AC-4 (b), through the real BGP loader and reactor and the real reload coordinator: a start with an incomplete peer, and one with a shared name; a commit that corrects it and that a later step refuses; the compensation completes, its reverse checks included; the same peers run and the same addresses are refused; a second correcting commit passes | |
| `TestRestartedBGPReadsRecord` (`internal/component/bgp/config`) | AC-4 (d): a reactor built again from the running tree, and a rebuild while Ze runs, leave out the same peers and reserve the same addresses | |
| `TestSaveRefusedWhileRecordHoldsBlock` (`internal/component/bgp/plugins/cmd/peer`) | AC-9: with a left-out peer, a left-out group, an incomplete peer, a block outside `bgp` and a kept closed block in the record, one case each and all together, the command is refused, names each path and reason, says what the commit does to a created and to a deleted peer, and ends with the next step. The file is unchanged and no commit is asked for. With the record empty the command saves | |
| `TestReloadWithoutChangesReleasesReservation` (`internal/component/plugin/server`) | AC-4 (c) and (e): with a record, a reload whose file equals the running tree is judged first. When the judgement passes, the record is emptied, and the reactor and the plugins are told. When it refuses, the reload is refused, the whole record stays and nobody is told. With the BGP plugin down, the plugin is started before the judgement. With no record, the reload answers "no changes" as today | |
| `TestCorrectedBlockLeavesReport` (`cmd/ze/hub`) | AC-4 (c), AC-6 (a): an accepted commit drops the finding of a block that is in force again, and keeps the one of a service that binds only at a start, with the restart as its fix | |
| `TestConfigureCarriesLeftOutBlocks` (`internal/component/plugin/server`) | AC-5: a plugin gets the left-out paths under its own roots and no others, in process and forked, and gets the new list when it changes. A plugin that declines the callback keeps running | |
| `TestStoreOrphanSparesLeftOutContainer` (`internal/plugins/container`) | AC-5: the store check and the raised issue spare a left-out container, and once the path is no longer listed and no container is declared, it is an orphan. Each finding that offers a deletion is a case: a full store, a fetch that lacks space, a layer and a volume at their cap, and a cap that cannot be applied | |
| `TestLeftOutContainerKeepsItsImages` (`internal/plugins/container/imagestore`) | AC-5: for a left-out container, the deletion of its current or previous image is refused, the deletion of all images lists both under `kept`, and the deletions of its layer and volumes are refused. Once the path is no longer listed, all of them pass | |
| `TestStartExcludesRefusedValueBlock` (`internal/component/config`) | AC-6 (a), (d) and (e), in file and set form: a range, pattern or enum refusal, a wrong-type value, a refused list key and an unknown name inside a registered block each land in `ExcludedBlocks`, the whole block is gone from the tree, and a keyed block names its entry. Two bad blocks are both left out. A refusal outside every registered block, and a brace that is not closed, refuse the start. `LoadConfig` refuses every one of them. `FirstPass` gives the same answers. The record of a refused sensitive leaf holds no secret | |
| `TestNewerReleaseConfigRecoversBeforeExclusion` (`cmd/ze/hub`) | AC-6: a config stamped by a newer release that holds a refused value in a registered block starts from history. With nothing in history, the block is left out | |
| `TestStartLeavesOutEveryCopyOfBlock` (`internal/component/config`) | AC-6 (f). File form: `service tftp-server` written twice, and its parent `service` written twice, with `deny-from` in one copy and the refused timeout in the other; no statement of the block is left in the tree. Set form: the block's `set`, `inactive`, `nop`, `delete`, `replace-members` and `comment` lines all go | |
| `TestStartLeavesOutDependentsOfRefusedGroup` (`internal/component/config`) | AC-6 (h): a group the parse leaves out takes the blocks that name it with it, and each record names the group as the cause | |
| `TestStartReportsExposureOfLeftOutBlock` (`internal/component/config`, `internal/plugins/copp`, `internal/component/ike/engine`) | AC-6 (g): a block whose registration states an exposure is left out like any other, for a refused value and for a walk failure, and its record holds that text. Each of the two owners states one | |
| `TestStartKeepsEntryOfRefusedClosedLeaf` (`internal/component/config`) | AC-6 (b): with a leaf at a fixed path registered as a closed block, the other values of its container stay, the leaf reads as not stated even when it has a default, and the record holds the `KeptEffect` and the parser's refusal, once. AC-8 adds a leaf below a list entry | |
| `TestStartClosesRefusedProfile` (`internal/component/config/infra`) | AC-6 (c): for a refusal in each part of a profile, every command the written profile denies is still denied. Each case runs for a user with that profile alone, and for a user whose second profile allows the command. A refused `regex` value in a deny entry is one of the cases | |
| `TestStartJudgesRefusedPolicyRouteAsRuled` (`internal/plugins/policyroute`) | AC-6: a refused `order` in one rule of a policy route does what Thomas answers under `### Choices for Thomas`. The expected result is written when he has answered | |
| `TestStoredEditorOpensRefusedValue` (`internal/component/cli`) | AC-7, in file and set form, for a refused value, an unknown name and a refused list key: the editor opens and shows the statement with its refusal, a secret in it masked, and the tree does not hold it. A write with no session is refused. A forced one names each statement it drops in set form, and is refused in file form | |
| `TestSessionCommitCorrectsRefusedStatement` (`internal/component/cli`) | AC-7, for a session commit and a candidate commit, over a committed file that still holds the refused statement: an unrelated commit is refused naming it, and so is a forced one; a `set` that corrects it commits; a `delete` of an unknown name commits; the written file parses strictly and has lost no other statement | |
| `TestWebEditorOpensRefusedValue` (`cmd/ze/hub`) | AC-7: the web editor and an API session, built by the daemon's own factories, open the config, show the statement, refuse an unrelated commit and accept the correction | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | this spec adds no numeric input or bound | N/A | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `left-out-peer-not-taken-by-dynamic-group` | `test/plugin/left-out-peer-not-taken-by-dynamic-group.ci` | AC-1, AC-4: a static peer that names a missing BFD profile is left out inside a dynamic range, and a narrower group is left out beside a wider one. Connections from those addresses are refused, `ze doctor` says which addresses are refused, a neighbor elsewhere in the range establishes, a refused reload changes nothing, and the corrected commit brings the static peer up with its own settings. AC-6 adds the peer whose address is the refused value | |
| `incomplete-peer-not-taken-by-dynamic-group` | `test/plugin/incomplete-peer-not-taken-by-dynamic-group.ci` | AC-2: a static peer has no `session asn remote`. Ze starts, another peer establishes, a connection from the peer's address is refused, and the report says so | |
| `name-shared-peer-not-taken-by-dynamic-group` | `test/plugin/name-shared-peer-not-taken-by-dynamic-group.ci` | AC-3: a static peer and a dynamic group share a name beside a wider group. Ze starts, and connections from the peer's address and from the group's range are refused while the rest of the wider range is accepted | |
| `refused-reload-keeps-incomplete-peer` | `test/reload/refused-reload-keeps-incomplete-peer.ci` | AC-4 (b): Ze starts with a peer that has no `session asn remote`, inside a dynamic range. A commit adds it, and another change of the same commit is refused after the reactor applied it, such as a listener that L2TP cannot bind again while it runs. The other peers keep running, and a connection from the peer's address is refused. A second commit with the correction alone passes, and the peer comes up | |
| `unchanged-reload-keeps-incomplete-peer` | `test/reload/unchanged-reload-keeps-incomplete-peer.ci` | AC-2, AC-3, AC-4 (e): Ze starts with a peer that has no `session asn remote`, a second peer left out for a missing BFD profile, and a peer that shares its name with a dynamic group, all inside a wider dynamic range. SIGHUP on the unchanged file is refused, and so is SIGHUP after only the second peer was deleted from it. SIGHUP after the first peer was corrected is refused too, and names the shared name. After each one, connections from the reserved addresses are still refused. After the shared name is removed as well, the reload is accepted, the corrected peer comes up, and the address of the deleted peer is open to the group | |
| `save-refused-while-peer-left-out` | `test/plugin/save-refused-while-peer-left-out.ci` | AC-9: with one peer left out, `create bgp peer` and then `update bgp config`. The command is refused and names the left-out peer, its reason and the next step, the file is unchanged, and a connection from the address of that peer is still refused. The correcting commit starts the peer and the created one keeps running. The command then writes the created peer | |
| `doctor-left-out-container-keeps-data` | `test/container/doctor-left-out-container-keeps-data.ci` | AC-5: a container that ran before is left out at the next start. `ze doctor` names it as left out and offers no deletion, its volume cannot be deleted, and `delete container image all` keeps its image. It lands with the first container block, which `plan/release/fixes/spec-validation-walks-every-schema-section.md` registers | |
| `start-leaves-out-refused-value` | `test/plugin/start-leaves-out-refused-value.ci` | AC-6 (a): `ze start` with `service tftp-server timeout 0`, in file and set form, starts, serves its other services, reports the refused value and its fix under `doctor-service-not-started` in the log and in `ze doctor`, and leaves the file unchanged; `ze config validate` and reload refuse the same file | |
| `start-leaves-out-every-copy-of-block` | `test/plugin/start-leaves-out-every-copy-of-block.ci` | AC-6 (f): with `service tftp-server` written twice, a `deny-from` in one copy and the refused timeout in the other, nothing listens on the TFTP port. In set form the block's lines stand apart in the file | |
| `start-closes-refused-authz-profile` | `test/plugin/start-closes-refused-authz-profile.ci` | AC-6 (c): Ze starts with a refused `regex` value in a deny entry, the user of that profile is refused the command the entry denies, and `ze doctor` names the profile | |
| `editor-corrects-value-refused-at-start` | `test/plugin/editor-corrects-value-refused-at-start.ci` | AC-7: after such a start, an SSH session opens the config, an unrelated commit is refused naming the value, a forced one too, and the commit that corrects it starts the TFTP server and ends the finding | |
| `enum-refusal-daemon-start`, `enum-refusal-daemon-start-set` (changed) | `test/plugin/enum-refusal-daemon-start.ci`, `test/plugin/enum-refusal-daemon-start-set.ci` | AC-6 (d): the refused value moves from a `bgp` peer to a leaf outside every registered block, and the start still exits 1 with the same form of message. Needs the test judge's approval | |

### Interop Tests (Scope: protocol)
N-A: no BGP message changes. A refused connection ends before a session exists, and the three `.ci` tests of AC-1 to AC-3 prove it.

## Subsystems changed
- `internal/component/config` - the start and the first pass leave out the block the parse refuses and parse again. A registration can state what its block reserves and what its absence exposes, and the record carries both. A closed leaf keeps its entry, and a refused authorization profile is closed. The reader of the BGP neighbor addresses answers for one peer or one group
- `internal/component/bgp/plugin` - BGP's registration answers what a left-out peer or group reserves
- `internal/component/bgp/config` - the builder answers what a skipped peer and a shared name reserve, and the loader hands every reservation to the reactor. The one reader of peers tolerates what the record that comes with the tree names, and refuses the rest. A reactor that starts reads the record
- `internal/component/bgp/reactor` - admission refuses reserved addresses, a reload journal restores them with the groups, and every use of a running tree carries its record
- `internal/component/bgp/plugins/cmd/peer` - `update bgp config` is refused while the start's record holds a block
- `internal/component/bgp/yang` - the description of that command says so
- `internal/component/plugin/server` - holds the record beside the running tree, replaces and restores it with the tree, judges a reload that changes nothing while the record holds anything, and sends each plugin its left-out paths
- `internal/component/plugin/ipc` - carries the new field and the new callback
- `internal/core/ipc` - declares both in the callback YANG module
- `pkg/plugin/rpc` - the types of the field and the callback
- `pkg/plugin/sdk` - gives a plugin the list, and a handler for a changed one
- `internal/plugins/container` - spares the images, layers and volumes of a left-out container in the store's commands and in every finding
- `internal/component/cli` - keeps each refused statement of a stored config beside the tree, and refuses every commit that would lose one
- `internal/component/web` - shows the refused statements and their refusal in the web editor
- `internal/plugins/copp` - its registration states what is exposed while `control-plane-protection` is left out
- `internal/component/ike/engine` - its registration states what is exposed while `vpn ipsec` is left out
- `internal/plugins/policyroute` - what a refused value in one policy route does, as Thomas answers. Its registration changes only if he chooses to refuse the start
- `cmd/ze/hub` - recovers a config stamped by a newer release from history before a block is left out, prints what is exposed or reserved, and drops the finding of a block that is in force again

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-callback.yang`: the field and the callback. No configuration node changes |
| YANG validation constraints | No | No configuration leaf is added |
| YANG custom validators | No | None is added |
| CLI commands/flags | Yes | No command or flag is added. `update bgp config` gains a refusal, and its description in `internal/component/bgp/yang/ze-bgp-api.yang` states it |
| CLI grammar (keyword before value) | N-A | No command changes |
| Editor autocomplete | No | No completion changes |
| Functional test for new RPC/API | Yes | `test/container/doctor-left-out-container-keeps-data.ci`, and until a container block exists `TestConfigureCarriesLeftOutBlocks` over a forked plugin |
| Pipe completeness | N-A | No answer of a command changes |
| Env var registration | No | None is added |
| Doctor check for runtime dependencies | No | No runtime dependency is added |
| Doctor code per problem class | Yes | A left-out block: `doctor-service-not-started`. A skipped peer keeps its code of today. A left-out container is named by the store check under `doctor-service-not-started`, never under the orphan code. A failed delivery of the list: `CodeDoctorPluginDeliveryDisagreement`, as for the filter |
| Prometheus counters/metrics | No | A refused dynamic connection is logged as today |
| BGP family surface (new SAFI / capability / attribute) | No | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The feature files named under `### Public Pages` |
| 2 | Config syntax changed? | No | The grammar is unchanged |
| 3 | CLI command added/changed? | Yes | `update bgp config` is refused while something is left out: `docs/guide/command-reference.md`, `docs/guide/config-reload.md`, and `docs/guide/command-catalogue.md`, which is generated from the description of the command. The image and layer commands protect a left-out container: `docs/guide/command-reference.md`, `docs/guide/containers.md` |
| 4 | API/RPC added/changed? | Yes | `ze-bgp:peer-save` gains a refusal: `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | No | No plugin is added |
| 6 | Has a user guide page? | Yes | The guide pages named under `### Public Pages` |
| 7 | Wire format changed? | No | No network format changes |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` (stage table and the callback), `docs/plugin-development/protocol.md` (Stage 2 fields) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | Standard `.ci` and Go unit tests |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `### Public Pages` gives the search |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/yang-config-design.md` ("Value refusals", the kept-at-start rule), `docs/architecture/core-design.md` (the start-time isolation), `docs/architecture/doctor-and-health-checks.md` (the start table), `docs/architecture/container/operator-surface.md` (the store checks), `docs/architecture/container/image-store.md` (which images, layers and volumes are protected), `docs/architecture/config/transaction-protocol.md` (the record travels with a running tree, the recovery tolerates what it names, and a reload that changes nothing is judged while it holds anything) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived with `./le spec citation anchors spec plan/release/fixes/spec-start-survives-a-refused-value.md` when a phase knows its files. The pages of rows 8, 12 and 17 are known now |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/config/yang-config-design.md`, "Value refusals", says that daemon parsing stops at its first error. `docs/guide/configuration.md`, "Upgrading from a release that validated only on demand", says that a refused value stops the daemon |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/dynamic-peer-groups.md`, `features/configuration.md`, `features/containers.md` | Which addresses a group refuses after a start; that a refused value leaves out one block; that a left-out container keeps its data | 2, 4, 3 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/bgp-peering.md`, `docs/guide/configuration.md`, `docs/guide/config-editor.md`, `docs/guide/authorization.md`, `docs/guide/firewall.md`, `docs/guide/ipsec.md`, `docs/guide/containers.md`, `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/guide/config-reload.md` | Which neighbors a dynamic group accepts; when `update bgp config` is refused and what to do then; that a reload of an unchanged file is refused while it holds an incomplete peer or a shared name; which images, layers and volumes the container commands keep; what a refused value does at start; that every editor of the stored config opens such a file; the profile kept at start; what is exposed while `control-plane-protection` or `vpn ipsec` is left out | 2 for the neighbors and for `update bgp config`, 3 for the containers, 4 for the others |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched the four directories for "dynamic group" and "ze start" | - | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: the three pages name dynamic groups only to say which software has them, and that does not change | - | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `peers.md`, `authorization.md`, `firewall.md`, `command-reference.md`, `command-catalog.md` | They follow the guide pages above | wiki sync |

## Design presentation

### What changes

When `ze start` meets a value it cannot accept in one service, it leaves that service out, says so, and starts everything else. Commit, reload and `ze config validate` keep refusing the whole config. Every editor of the stored config opens the file, shows the refused statement with its fix, and commits only once it is corrected.

A BGP peer that a start does not run keeps its address. No dynamic group accepts a connection from it, whether the peer was left out, is incomplete, or shares its name with a group. A container that a start leaves out keeps its images, its layers and its volumes. `update bgp config` is refused until everything the start left out is corrected or deleted, as every other commit is.

### Before and after

1. **A BGP peer that a start does not run, inside the range of a dynamic group.** The router has the static peer `transit` at 192.0.2.10, with an MD5 password and its own filters, and a dynamic group that accepts 192.0.2.0/24.

   | What is wrong with `transit` | Before | After |
   |---|---|---|
   | Its `bfd` names a profile the file does not define | Ze starts without the peer. A connection from 192.0.2.10 goes to the dynamic group, and comes up without the password and without the filters of `transit` | Ze starts without the peer. A connection from 192.0.2.10 is refused. The group accepts every other address of 192.0.2.0/24 |
   | It has no `session asn remote` | `ze start` exits 1, against the decision of 2026-12-01, and a reload refuses the config. No connection is accepted, so nothing is open today. Once Ze starts, nothing would reserve the address. This is read in the code, and the first red run settles it (A-1) | Ze starts without the peer, and a connection from 192.0.2.10 is refused |
   | It has the name of a dynamic group | The same as the row above, for the peer and for the group | Ze starts without the two, and connections from 192.0.2.10 and from the range of that group are refused |
   | Its address is written `192.0.2.300` | `ze start` exits 1, and no neighbor comes up | Ze starts and the peer is held. **No dynamic group of the router accepts anyone** until the address is corrected. The static peers come up. The log and `ze doctor` say so and give the fix |

   The last row holds more than the one peer, and that is an agent's reading, not a decision of Thomas. Ze cannot tell which address belongs to `transit`. If the group kept accepting members, `transit` could come in through it without its password. The other choice is to let the groups accept members and to say in the report that `transit` may be among them.

2. **`ze start` on a value the YANG type refuses:**
   - Before: `service tftp-server timeout 0` fails the parse, `ze start` exits 1, and no service starts.
   - After: Ze starts without the TFTP server, and the log and `ze doctor` name the value, the accepted range and the fix.

3. **Correcting that value in the config editor, over SSH or in the web interface:**
   - Before: the editor of the stored config fails with `parse configuration ...` and does not open. If it did open, the commit that corrects the value would be refused too, because a session commit parses the committed file again and that file still holds the refused value.
   - After: it opens and shows the refused line with its fix. A commit is refused while the line stays, and the commit that corrects it starts the TFTP server.

4. **`ze doctor` after the correction:**
   - Before: the finding of a block that a start left out stays until Ze restarts, although the commit put the block in force.
   - After: the finding goes with that commit. A service that binds only at a start, such as L2TP, keeps its finding, and the fix is the restart.

5. **A container that a start leaves out:**
   - Before: a failure under `container` stops the start. Once the other spec lets a start leave one container out, `ze doctor` would call its data an orphan and offer the command that deletes it. `delete container image all`, which the finding of a full store offers, would delete its images.
   - After: `ze doctor` says that the container was left out and how to correct it. Its current and previous image, its layers and its volumes cannot be deleted while the file holds it.

6. **`update bgp config` after a start that left the peer `transit` out:**
   - Before: the command deletes `transit` from the file, because it does not run. The next start knows nothing of it, and a dynamic group accepts 192.0.2.10.
   - After: the command is refused, and the file stays as it is. The operator corrects `transit`, commits, and runs the command again. The peers he created keep running all the time. The refusal, with the wording of the reason as an example:

   ```
   error: update bgp config was refused, because 1 block of the configuration is not in force as written:
     bgp peer transit: its bfd profile "fast" is not defined
   The command ends in a commit, and every commit is refused until each such block is
   corrected or deleted.
   A peer made with `create bgp peer` keeps running after the commit below. A peer
   removed with `delete bgp peer` starts again at that commit if the file still
   declares it, unless the same commit deletes it.
   fix: correct or delete each block, commit, then run `update bgp config` again
   ```

7. **A commit that corrects an incomplete peer, and that a later step refuses:**
   - Before: `ze start` does not get that far. Once it does, the return to the earlier configuration would refuse the incomplete peer, and every later commit would fail for the same reason until a restart.
   - After: the earlier configuration returns as the start left it, and the next commit is judged on its own.

8. **A reload of the unchanged file, while it still holds an incomplete peer or a shared name:**
   - Before: `ze start` does not get that far. Once it does, the reload would answer "no changes", although a reload that changes one other line of the same file is refused.
   - After: the reload is refused and names the peer or the shared name. The running peers stay, and the same addresses stay refused.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Drop the refused value alone, or use its default | The service would run on a value the operator did not write. A dropped list member or `regex` value can open what the file closes |
| Collect every refusal in one parse, then leave out all the blocks | The collecting parse stops at a wrong-type value and at a refused list key, so it needs new recovery code for each. Leaving out one block and parsing again needs none |
| Put the refused value in the tree and let the walk find it | A tree that holds a refused value must never be applied |
| Leave out a whole top-level section whenever no owner of it holds the boot (`registry.Registration.HoldsBoot`) | The firewall, the WireGuard plugin, `static` and `policy` declare `HoldsBoot`, and interfaces and BGP hold the boot by `BootHoldRoots`. That flag says which plugin must run. It names no block, `bgp` has many owners, RPKI among them, and it would refuse the start for the whole of `policy`, which is the question below |
| Wait for phase 1 of the outbound spec | Only a leaf below a list entry needs that phase, and no such leaf is registered today |
| Open the config with the parse that keeps refused values (`KeepRefusedValues`) | It keeps no unknown name and no refused list key, it has no set form, and its tree must never be saved |
| Name BGP's address leaves in the config code | The core names no feature (`ai/doors/system.md`). BGP's own registration answers what its block reserves |
| Let the dynamic groups accept members when the address of a left-out peer cannot be read | The peer could come in through a group without its MD5 and filters |
| Work out what is reserved from the running tree at each reload | The running tree does not hold a left-out block, so a rolled-back reload would lose the reservation |
| Keep the reservation until the next start | An operator who deletes the peer would find its address refused for no reason he can see |
| Tolerate every incomplete peer when a running tree is applied again, with no record | The reactor cannot tell what the start tolerated from what a defect lost, and a BGP plugin that restarts would still not know the left-out blocks |
| Let `update bgp config` keep the left-out blocks in the file and save the rest | A reload refuses such a file, so this needs a second way to save, for one command. Every other commit is refused while a left-out block remains, and a created peer keeps running until it can be saved |
| Let the container plugin read the config file to find what was left out | A plugin gets its configuration from Ze only, and a forked one may not read the file |

### Documents departed from

1. **`docs/architecture/config/yang-config-design.md`**, section `Value refusals`: departs from "Daemon parsing still stops at its first error." After this work, the section states that each parse still stops at its first refusal, and that `ze start` then leaves out the registered block that holds it and parses again. Reload still stops there.
2. **`docs/guide/configuration.md`**, section `Upgrading from a release that validated only on demand`: departs from "**A value a registered validator refuses now stops the daemon.**" After this work, the section states that a refused value stops the daemon only outside every registered block, and that inside one it leaves that block out.

### Refused values at start (AC-6 and AC-8)

The rows this design cites are Thomas's, in `docs/architecture/core-design.md`, `## Design decisions`. How they apply here is the agent's reading.

**The example.** A router runs BGP and SSH. Its file also holds a TFTP server, and someone wrote a timeout the server does not accept:

```
service {
    tftp-server {
        enabled true;
        listen-interface [ lan0 ];
        root-directory /srv/tftp;
        timeout 0;
    }
}
```

| | Today | With AC-6 |
|---|---|---|
| `ze start` | Exits 1. BGP, SSH and every other service stay down | BGP and SSH run. The TFTP server does not |
| What the operator reads | `error: load config: ...` on the terminal | The same refusal, on the terminal, in the log and in `ze doctor`: `service tftp-server timeout: "0" is outside the accepted range`, `timeout accepts a value in 1..255`, `fix: timeout <1..255>;` |
| The file on disk | Unchanged | Unchanged |
| `ze config validate`, commit and reload | Refuse the file | Refuse the file, with the same text |

**Why the start goes on.** The decision of 2026-11-26 says "Ze always starts", and that the configuration of one service never makes `ze start` refuse to start. The decision of 2026-11-29 lists the essential services that hold the start, and TFTP is not one of them. Today's behavior breaks the first decision only because the parse runs before the isolation.

**How it works.**

1. The start parses the file. The parser stops at its first refusal, as today.
2. When the refusal sits inside a registered block, the start leaves out that block everywhere the file writes it, records the refusal, and parses again. In file form that is every statement that opens the block, also when the file writes the block or one of its parents twice. In set form it is every line under the block's path, the `inactive`, `nop`, `delete`, `replace-members` and `comment` lines included. Ze merges two copies of a block, so skipping one copy could start a service without the deny list that stood in the other.
3. It stops when the parse passes, or when a refusal sits outside every registered block. In the second case the start is refused with that refusal. Each turn leaves out one block, so the loop ends.

An address group the parse leaves out is recorded with the groups the walk leaves out, so the services that name it are reported as left out with it.

The whole block goes, never the one value. A service without its refused value would run on a default or without a list the operator wrote. The start therefore never applies a value the operator did not write.

**What the start does, by the kind of refusal.** A refused value is a value out of range, one that does not match its pattern, an unknown enum word, a value of the wrong type, or a refused list key.

| Refusal | Where | `ze start` |
|---------|-------|------------|
| Refused value | In a registered block | Leaves the block out |
| A name Ze does not know | In a registered block | Leaves the block out. This is the agent's reading: the decision of 2026-11-26 does not name unknown words. A misspelled `allow-from` opens nothing, because its service goes with it |
| Refused value or unknown name | Outside every registered block, the essential services included | Refuses the start |
| Broken structure: a brace, a quote or a list that is not closed | Anywhere | Refuses the start. Ze cannot tell where the service's block ends |

The refusal of an unknown name carries only its line today. The work adds the path of the block the parser was in.

**Closed leaves.** One exception to the rule that the whole block is left out comes from `plan/release/fixes/spec-outbound-source-address-explicit.md` and `plan/release/fixes/spec-ipsec-local-address-explicit.md`:

> When the refused value sits in a leaf registered as a closed block (`RegisterClosedBlock`), the start keeps the entry that holds it and every other value of the entry, treats that leaf as not stated and never as its default, and records the entry in `ExcludedBlocks` with its `KeptEffect` and the parser's own refusal and fix, not as a missing leaf; this is the one exception to the rule that the whole block is left out.

**Blocks whose absence opens something.** Leaving out a block should not give more access than the file asked for. Where it does, because the decisions of 2026-11-26 and 2026-11-29 let that service be missing, the report states what is exposed.

| Part of the config | What its absence would open | What the start does with a refused value there |
|--------------------|-----------------------------|-----------------------------------------------|
| Authorization profile | A lost `deny` entry allows its command | Keeps the profile and closes it, as described below |
| Firewall, static routes, interfaces, BGP filters | Traffic or routes the file refuses | Refuses the start. These are essential services (decision of 2026-11-29) and register no block |
| Login methods and `login-service` sets | An account could use a door the file closes | Refuses the start. They register no block |
| The allow and deny lists of a service | The service would answer any source | The lists go together with their service, so nothing listens. On `bus hub` and on the RADIUS CoA port, the lists and the listener are left out as one unit |
| An address, port, interface, mark or MAC group | A `deny-from` that names it would match nobody | The group's dependents are left out with it. When the firewall or a BGP filter names it, the start is refused |
| `control-plane-protection` | The BGP port answers every source | Starts without it, as today for a failure the walk finds, and the report says the BGP port answers every source until the correction. Not an essential service (decision of 2026-11-29) |
| `vpn ipsec` | Traffic meant for a tunnel can leave in clear: the final `unmatched` entry goes with the block, and Linux accepts what no policy matches | Starts without it, as today for a failure the walk finds, and the report says so. Not an essential service (decision of 2026-11-29) |
| One `policy route` | A `drop` rule is lost, or traffic takes the main table | The question below |
| A BGP peer or group | A wider dynamic group accepts its addresses, without its MD5 and filters. This happens today for a failure the walk finds | Holds the peer or the group, and no dynamic group accepts its addresses (AC-1) |
| `environment/ssh` | Nothing opens, but the engineer cannot log in over SSH | Starts Ze with no SSH, so the correction needs the console. Today such a value stops Ze as a whole, SSH included. The decision of 2026-12-13 orders SSH before routing and independent of BGP; it does not say what a wrong SSH block does, and the decision of 2026-11-26 forbids starting a service on an approximation of its configuration |
| Every other registered block: RPKI cache servers, `ddos/detect`, `anomaly/shape`, and the listeners and servers that carry their own lists | A protection, a count or a service is missing. None of them grants an access when it is absent | Leaves the block out and reports it. By the decision of 2026-11-29 these are additional services, and Thomas named RPKI as one. A block registered later answers the same question in its registration |

**An authorization profile.** Authorization is not an essential service, so by the decisions of 2026-11-26 and 2026-11-29 it does not stop Ze. Ze starts, and the profile gives less access than written, never more:

- A refusal inside an entry: the entry keeps its number and loses all its contents. An entry with no action and nothing to compare denies every command that reaches it, as today.
- A refused `default-action`: it is `deny`.
- Any other refusal in the `run` or `edit` section, such as a refused entry number or a misspelled `entry`: the whole section denies every command.
- A refusal in the profile outside both sections: both sections deny every command.

A section is closed by one deny entry that matches every command and stands first in it, not by its default action. The profiles of a user are read in order, and the first one with a matching entry decides. A default action counts only when no entry of any profile matches. So a closed section with only a default action would let the user's second profile allow the command that the first one denied.

Dropping only the refused value is not safe here. A refused `regex` value, once dropped, reads as `false`. The pattern of a deny entry is then compared as plain text, matches nothing, and the command is allowed. The recovery account still logs in and can correct the file, whatever the profiles say.

### A BGP peer or group that does not run (AC-1 to AC-4)

**What is reserved.** Three places know that a peer or a group does not run, and each one answers for its own case:

| Why it does not run | Who answers | What is reserved |
|---------------------|-------------|------------------|
| The start left its block out | BGP's registration, asked when the block is left out, with the statements of the block that were not refused | The peer's remote address, from the peer, its group or the `bgp` level. For a group, its ranges and the addresses of its static peers |
| The peer is incomplete | The BGP builder, which still has the peer in its tree | The peer's remote address, when it has one |
| A peer and a group share a name | The BGP builder | The peer's address and the group's ranges |

- One reader of addresses serves all three: the code that `BGPNeighborSources` uses. It stops today at the first address it cannot read, so it gains an answer for one peer or one group.
- The config code carries the answer of a registration and does not read it.

**What admission does.** `admitDynamicPeer` already refuses the address of a peer that a commit is replacing. The reserved addresses are checked at the same point. A reserved address always wins. A reserved range takes part in the longest-match choice, and the connection is refused when it wins or ties. When an address was written and cannot be read, no dynamic group accepts a member.

**How long it lasts.** The record of what a start left out is held beside the running tree. It is handed over and restored together with that tree, and it is emptied when a commit or reload is accepted.

**One rule for what is refused.** Applying a tree that already runs tolerates what the start tolerated in it. Only a candidate is refused. The record is what tells the two apart: a running tree is always handed over with its record, and a candidate comes with none. The reader of the peers leaves out what the record names and refuses everything else.

**Every candidate is judged.** A left-out block is not in the running tree, but an incomplete peer and a shared name are. So the unchanged file equals the running tree in the last two cases, and the reload code of today would answer "no changes" before anything judges the peers. While the record holds anything, a commit or reload judges the candidate first, its peers included, with the checks a changed candidate gets. One that still holds a refused, incomplete or shared-name block is refused, and the record stays whole. One that holds none is accepted, and the record is emptied, also when nothing that runs changes. When the BGP plugin is down, the reload starts it first, as today, and then judges the peers. The record is never emptied by a candidate whose `bgp` block nobody judged.

The table holds for each kind of entry: a block left out for a refused value or a failed check, an incomplete peer, and a shared name. Where the kinds differ, the row says so.

| Event | What happens to the running tree | What happens to the record and the reservations |
|-------|----------------------------------|--------------------------------------------------|
| The boot rebuilds the peers before they start | Stays | Stay. The rebuild leaves out the same incomplete peers and shared names as the start did, and does not refuse them. A left-out block is not in the tree. Only a commit or a reload refuses any of them |
| The peers are rebuilt while Ze runs, because a plugin restarted or stopped | Stays | Stay, by the same rule as at the boot |
| The BGP plugin starts again while Ze runs | Stays, in the plugin server | Stay, in the plugin server. The new reactor reads the record with the tree, reserves the same addresses and leaves out the same peers |
| A commit or reload is refused before anything is applied | Stays | Stay |
| The reactor applies a reload and fails partway | The reactor's journal restores its peers and groups | The journal restores the reservations with the groups, under the same lock. A dynamic member admitted meanwhile from a reserved address is removed at that moment, as the reactor already removes a member of a group set that is taken back |
| A later step refuses a reload the reactor already applied | The compensation applies the earlier tree again | The compensation holds the earlier record beside the earlier tree and hands both back. The left-out block is not in that tree, so its reservation could not be worked out again. An incomplete peer or a shared name is in that tree, and the record makes the return tolerate it. The checks of the reverse transaction read the earlier tree with its record, never the stored file, which holds the refused candidate or the failure of the start. A dynamic member admitted meanwhile from a reserved address is removed |
| The same, and the refused commit had removed the whole `bgp` section | The recovery starts BGP again from the earlier tree, before the reverse transaction | The record is back before BGP starts again, so the new reactor reads it and no address is open in between |
| `update bgp config` is run while the record holds a block | Stays | Stay. The command is refused before it opens the file (AC-9) |
| A commit or reload is accepted, once its last step has passed and not when the reactor applied it | The new tree replaces it | The record is emptied. The candidate was judged, so it holds no refused, incomplete or shared-name block. The new peers and groups decide alone |
| A reload changes nothing that runs, and its file holds no refused, incomplete or shared-name block, because the operator deleted the left-out block. This happens for a left-out block only: to correct or delete an incomplete peer or a shared name changes the running tree | Stays, and the reload applies nothing | The candidate is judged and accepted. The record is emptied at the same place, where the outer scope accepts the reload, and not where the tree is replaced. The reactor, the plugins and `ze doctor` are told |
| A reload changes nothing that runs, and its file still holds a block of the record. For a left-out block, the parse or the walk refuses the file, as today. For an incomplete peer or a shared name, the new judgement of the peers refuses it, also when another, left-out block was deleted from the file | Stays | Stay, all of them. The reservation of the deleted block stays too, until a candidate is accepted |
| The correction was a `commit confirmed`, and nobody accepts it before its deadline | Stays. The revert is a reload of the file that holds the failure, and a reload refuses that file, as today | Stay empty, because the corrected configuration still runs. A restart reverts the file, as today, and that start leaves the block out and records it again |

### Saving the running peers after such a start (AC-9)

`update bgp config` writes the running peers into the file. It takes a peer that does not run for a peer that `delete bgp peer` removed. After a start that left a peer out, that is wrong: the file would lose the peer, the reload of the save would empty the record, and the address would be open to the dynamic groups at once.

- While the record holds a block, the command is refused as a whole. Every other commit is refused then too, so there is one rule for all of them.
- The command asks the plugin server, which holds the record beside the running tree. It asks right after its three checks of today, which only refuse. Nothing is opened, staged, written or reloaded before that.
- Any block of the record refuses the command, not only a `bgp peer`. The save ends in a reload of the whole file, and that reload would refuse any of them. The operator gets one answer that names all of them.
- The correcting commit does not lose a peer that `create bgp peer` built: a reload keeps it, although the file does not hold it. A restart of Ze before the save does lose it, as today. A peer that `delete bgp peer` removed starts again at that commit when the file still declares it. The refusal says so, because its own next step causes it.
- The accepted commit empties the record, and the command then works as today.

No other command writes the running configuration to the file: the search is under `## Current Behavior`.

### A container that a start leaves out (AC-5)

**How the plugin learns it.** Ze sends each plugin, with its configuration at Stage 2, the paths of the blocks this start left out under the roots the plugin reads, for example `container/instance[web]`. When the record changes, Ze sends the new list by a callback. The bus filter of a plugin travels the same way today. A forked plugin and an in-process plugin get the same list, and a plugin that does not know the field ignores it.

**What the plugin does with it.** A container on the list counts as declared, although the plugin has no configuration to run it from:

- The store check names it as left out, with the correction of its configuration as the fix. It never offers the command that deletes its layer or its volumes.
- The issue the plugin raises for orphan data is not raised for it.
- Its generation record is still in the store and names its current and its previous image. Both are protected, as for a declared container: the deletion of one image refuses, and the deletion of all images lists them under `kept`. When that record cannot be read, the store does what it does for a declared container.
- The commands that delete a layer or a volume refuse, as for a declared container. The volume list shows its volumes as declared.
- The findings that offer a deletion follow the same list:

| Finding or issue | Offers today | For a left-out container |
|------------------|--------------|--------------------------|
| Data of no container (`doctor-container-store-orphan`), and the raised issue | The deletion of the volume or the layer | Not reported for it |
| The store is full (`doctor-container-store-full`) | `ze delete container image all` | The same offer. The command keeps its images |
| A fetch lacks space (`doctor-container-fetch-no-space`) | `ze delete container image all` | The same offer, for the same reason |
| A layer or a volume reached its cap (`doctor-container-storage-full`) | `ze clear container layer name`, or a larger volume | The correction of its configuration |
| A cap cannot be applied | Clearing the layer, or deleting the volume from the configuration | The correction of its configuration |

When a list without the container arrives, the plugin judges its data as today. If a list does not arrive, the plugin keeps the older one and protects data for longer than needed.

**The order.** No container block is registered today, so a failure there refuses the start. `plan/release/fixes/spec-validation-walks-every-schema-section.md` registers `container/instance[*]` and `container`. It may do so only after AC-5 has landed.

### How the editor keeps a refused statement (AC-7)

- Every editor of the stored config opens it through one reader: the SSH editor, the attached console, `ze config edit`, the web editor and the API config sessions. The work is in that reader, so all of them open the file.
- The unit is one whole statement in file form and one line in set form. The editor already keeps the unknown lines of the set form beside its tree. It does the same for a refused value, an unknown name and a refused list key, in both forms. A refused list key takes its whole entry with it. The tree never holds them, so nothing can save or apply them.
- The view shows each one where the file has it, as written, with secrets masked and its refusal and fix. The web editor shows them above the tree, because its pages follow the tree and the tree does not hold them.
- A `set` of the same path corrects a refused value. A `delete` of the path as written removes any of them. It is matched against the refused statements first, so it works for a name this build does not know, and the session's change file records it the same way. A `delete` of a block that holds a refused statement removes the statement too.
- At commit, for a session and a candidate alike, the committed file is read by the same reader that opened it, not by the strict parse. Every refused statement the session did not resolve refuses the commit, by name. The new text is parsed strictly before it is published.
- Force on a session overrides conflicts between sessions only, as today, so it does not pass this refusal. An editor with no session keeps the table of `docs/guide/config-editor.md`. Where force writes without the statements, its warning must show the masked text of each, not only its line number.

**After such a start.**

| The operator | What happens |
|--------------|--------------|
| Reads the terminal or the log | One error for each block left out: the service that is not started, the refused value, the accepted values and the fix |
| Runs `ze doctor` | One `doctor-service-not-started` error for each block, and `doctor-config-parse` for the stored file. The verdict is "not ready". The checks that need a parsed config do not run until the value is corrected, as today for a file that does not parse |
| Reloads | The reload is refused, and the running services stay as they are |
| Commits an unrelated change | The commit is refused, a forced session commit too, because a commit writes the whole file and would lose the statement. The refusal names every one that remains and its fix |
| Commits the correction | The commit passes, the service starts, and the error is gone from `ze doctor`. A service that binds only at a start keeps its error, and the fix is the restart |

A config stamped by a newer release is recovered from history first, as today. Only when history holds nothing does the start leave a block out.

### The order of the work

Each step waits for the one before it:

1. AC-1 to AC-4, the closed address, with AC-9 in the same change, because `update bgp config` would otherwise delete the left-out peer from the file and open its address. It lands before any new block is left out at start, because every BGP peer newly left out widens the hole. The wider walk of `plan/release/fixes/spec-validation-walks-every-schema-section.md` lands after it for the same reason: that walk newly leaves out a peer with an unknown family.
2. AC-6 with AC-7 in the same change. No closed leaf exists today, so this step proves the exception on a leaf at a fixed path that a test registers. It waits for no other spec.
3. Phase 1 of `plan/release/fixes/spec-outbound-source-address-explicit.md`. It lets `RegisterClosedBlock` name a leaf below a list entry, such as the source address of one RADIUS server.
4. AC-8, the exception for a closed leaf below a list entry. Phase 2 of the outbound spec, and the peer's `local-address` of the IPsec spec, need steps 2, 3 and 4.

AC-5 needs only the record of step 1. It lands any time after step 1, and before the other spec registers a container block.

### Choices for Thomas

The design needs Thomas's approval, as any design does. One question has no ruling that answers it.

1. **One value is wrong in one policy route. Does Ze start without that route, or not start at all?**

   ```
   policy {
       route guests {
           interface [ lan1 ];
           rule block-mail {
               when {
                   protocol tcp;
                   destination-port 25;
               }
               then {
                   drop;
               }
           }
           rule use-second-line {
               order ten;
               then {
                   table 100;
               }
           }
       }
   }
   ```

   `order` takes a number, so `ten` is refused.

   - **Start without the route `guests`, and report it (the agent's recommendation).** BGP, SSH and the other routes run. Until the value is corrected, guests can send mail that the file drops, and their other traffic takes the main routing table instead of table 100. The log and `ze doctor` say so.
   - **Do not start.** Nothing opens, and one wrong value in one policy route keeps BGP and SSH down.

   Two of your decisions apply. On 2026-11-29 you listed the services that must hold the start, and policy routes are not on that list, so every other service "could be missing and it would not prevent the engineer to fix it". On 2026-12-12 you ruled "Protect the entire `policy` root against data-plane pruning at startup. Refuse startup if that pruning would change policy. Keep separate handling for invalid group definitions." That decision is about a data plane that cannot run a policy, and Ze already refuses to start then. It does not say what a wrong value does.

   Today Ze does both. A route that names an address group that does not exist is left out, and Ze starts. A value the parser refuses, such as `ten`, stops the start. The recommendation makes the two cases the same and keeps today's rule for the first. Refusing the start would be stricter than today: it would also change the first case, and the policy route part of AC-6 of `plan/release/fixes/spec-validation-walks-every-schema-section.md`.

**Questions a ruling already answers.**

| Question the spec asked before | Answer | Settled by |
|--------------------------------|--------|------------|
| Does one refused value leave out only its own service? | Yes | Decisions of 2026-11-26 and 2026-11-29, `docs/architecture/core-design.md` |
| Does an unknown name in one service's block refuse the start? | No, the block is left out. A broken structure still refuses the start | The decision of 2026-11-26. It does not name unknown words: applying it to them is the agent's reading |
| Does a refused value in an authorization profile refuse the start? | No. The profile is kept and closed | The decision of 2026-11-29, whose essential list does not hold authorization. How the profile is closed is the agent's design |
| Does Ze start without `control-plane-protection` or `vpn ipsec` when one of their values is refused? | Yes, and the report states what is exposed | Decisions of 2026-11-26 and 2026-11-29: neither is on the essential list |
| Does Ze start when one BGP peer is incomplete? | Yes, and the peer is reported | The decision of 2026-12-01 |

## Implementation Steps

No phase starts before Thomas approves the design.

1. **Phase: Wiring (MANDATORY FIRST)** -- write the three `.ci` tests of AC-1 to AC-3 and observe them red. The red run of the last two settles A-1: it shows whether the boot ends with an error or the wider group accepts the neighbor. The test of AC-1 uses a peer that names a missing BFD profile, a failure that leaves a peer out today, and a group that a missing profile leaves out.
2. **Phase: Closed addresses (AC-1 to AC-4, and AC-9)** -- `test/reload/refused-reload-keeps-incomplete-peer.ci`, `test/reload/unchanged-reload-keeps-incomplete-peer.ci` and `test/plugin/save-refused-while-peer-left-out.ci` are written first and observed red. While the record holds anything, a reload judges its candidate before it may answer "no changes". The registration of BGP answers what a left-out peer or group reserves, and the record carries it. The BGP builder answers for a skipped peer and for a shared name. The loader hands the reservations to the reactor with the groups, and admission refuses them. Every use of a running tree hands over its record: the rebuild, the return after a refused reload with its reverse checks, and a BGP plugin that starts again. `update bgp config` is refused while the record holds a block. The record is held beside the running tree: the reload path replaces it, restores it and empties it as the table "How long it lasts" says, and the finding of `ze doctor` follows it. AC-1 (c) is tested on the reactor here, and through a start in phase 4.
3. **Phase: A left-out container keeps its data (AC-5)** -- the field and the callback, from the YANG declaration through the server and the SDK to the container plugin, then the protection of its images, layers and volumes in the store's commands, and the offers of the findings. Its unit tests use a block that a test registers. `test/container/doctor-left-out-container-keeps-data.ci` lands with the first registered container block, in the other spec's change.
4. **Phase: Refused values at start, and the editor (AC-6 and AC-7)** -- one change, in this order: the editor opens a stored config that holds a refused statement, and a session commit reads the committed file the same way; every refusal names the block it sits in; the start and the first pass leave out every copy of that block and parse again, with recovery of a newer-release config first; the dependents of a refused group; the exposure text in the registrations of `control-plane-protection` and `vpn ipsec`; the closed-leaf exception for a leaf at a fixed path; the authorization profile; one policy route, as Thomas answers. List every registered block with whether a commit starts its service or only a restart does (A-4), and print the matching fix. Extend the `.ci` of AC-1 with a peer whose address is the refused value. Move the two `enum-refusal-daemon-start` tests to a value outside every registered block, with the test judge's approval.
5. **Phase: Closed leaf below a list entry (AC-8)** -- waits for phase 1 of `plan/release/fixes/spec-outbound-source-address-explicit.md`. Extend `TestStartKeepsEntryOfRefusedClosedLeaf` with such a leaf and observe it red. Then a refused value there keeps its entry, as at a fixed path.

Each phase updates the pages its row of `### Public Pages` and of the Documentation Update Checklist names, in its own change.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has an implementation at file and symbol |
| One record | The reservations, the paths a plugin holds and the `ze doctor` findings all follow the one record beside the running tree. No second list has a life of its own. One finding outlives the record: that of a corrected service that only a restart starts |
| Every writer of the running tree | Each caller of `SetConfigTree` and `ApplyConfigDiff` replaces, restores or keeps the record as the table "How long it lasts" says, the reload that changes nothing included |
| One rule for refusals | No caller that applies a running tree does so without its record, and no candidate comes with one. No path empties the record before the candidate was judged, its peers included |
| Correctness | A dynamic group refuses the reserved addresses and accepts every other one. A valid config behaves as before |
| Data flow | `internal/component/config` names no BGP leaf for a reservation and no container, and never reads a reservation |
| Operator errors and doctor codes | Each report gives the refused value, the accepted values and the fix. The fix says commit or restart, whichever starts the service |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| A peer or group that does not run keeps its addresses (AC-1 to AC-4) | `test/plugin/left-out-peer-not-taken-by-dynamic-group.ci`, `test/plugin/incomplete-peer-not-taken-by-dynamic-group.ci`, `test/plugin/name-shared-peer-not-taken-by-dynamic-group.ci`, and the reload tests of the TDD plan |
| A left-out container keeps its data (AC-5) | `./le test unit pkg path ./internal/plugins/container/ run TestStoreOrphanSparesLeftOutContainer`, `./le test unit pkg path ./internal/plugins/container/imagestore/ run TestLeftOutContainerKeepsItsImages` |
| A refused reload returns to a tolerated configuration (AC-4) | `test/reload/refused-reload-keeps-incomplete-peer.ci`, `TestRefusedReloadReturnsToToleratedTree` |
| A reload that changes nothing is judged before the record is emptied (AC-4) | `test/reload/unchanged-reload-keeps-incomplete-peer.ci`, `TestReloadWithoutChangesReleasesReservation` |
| `update bgp config` is refused while something is left out (AC-9) | `test/plugin/save-refused-while-peer-left-out.ci`, `TestSaveRefusedWhileRecordHoldsBlock` |
| A refused value leaves out its block only (AC-6) | `test/plugin/start-leaves-out-refused-value.ci`, `test/plugin/start-leaves-out-every-copy-of-block.ci`, `test/plugin/start-closes-refused-authz-profile.ci` |
| Every editor corrects such a file (AC-7) | `test/plugin/editor-corrects-value-refused-at-start.ci`, `TestWebEditorOpensRefusedValue` |
| A closed leaf below a list entry keeps its entry (AC-8) | `TestStartKeepsEntryOfRefusedClosedLeaf` |
| Doc anchors valid | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Access after a start that left a block out | For each row of "Blocks whose absence opens something", no command, login, source address, BGP neighbor or packet the file refuses is accepted. The exceptions are the two exposures of AC-6 (g), which the report prints, and one policy route as Thomas answers |
| A neighbor that enters by another way | No path but `admitDynamicPeer` creates a dynamic member, and no order of boot, reload and rollback leaves a moment in which the groups accept and the reservations are not installed |
| Refused secret | A refused value of a sensitive leaf stays masked in the log, in `ze doctor`, in the SSH editor and in the web editor |
| Paths sent to a plugin | A plugin gets only paths under the roots it reads, and never a refused value |

### Failure Routing

| Failure | Route To |
|---------|----------|
| The red run of phase 1 contradicts A-1 | Correct the "Before" text of the example. The design stays |
| A registered block whose service neither a commit nor its report covers (A-4) | Its owner states the restart in its registration |
| A test fails on behavior mismatch | Read the source in Current Behavior again |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The reload that follows the deletion of a left-out block changes nothing in the running tree. Whatever hangs on "the configuration changed" never runs for it.
- The boot builds the BGP peers twice. The second time runs the code of a reload, which is stricter than the start.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `one-failure-skips-independent-startup-work.md` | 2026-12-22 | config load at start |

## Key Design Decisions

Every row is the agent's proposal, awaiting Thomas's approval.

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| At `ze start` a value the YANG type refuses leaves out the registered block that holds it (AC-6) | Drop the value alone or use its default; keep the refused value in the tree; keep refusing the whole start | A default is not what the operator wrote, a tree with refused values must never be applied, and refusing the start keeps every service down for one value in one of them (`core-design.md` decision of 2026-11-26) |
| The start leaves out the refused block's text and parses again (AC-6) | Collect every refusal in one parse | It needs no recovery inside the parser, treats every kind of refusal alike, and ends because each turn removes one block |
| A refused leaf registered as a closed block keeps its entry, and a refused authorization profile is kept and closed (AC-6, AC-8) | Leave the whole entry or profile out; refuse the start | Leaving a profile out would drop its deny entries. Refusing the start is what the decision of 2026-11-26 forbids |
| A block whose absence exposes something states it in its registration, and the report prints it (AC-6) | Refuse the start for `control-plane-protection` and `vpn ipsec` | Neither is on the essential list of 2026-11-29, so the start may not stop for them. The operator has to read what is open until the correction |
| The editor opens a stored config that holds a refused statement, keeps the statement beside its tree, and commits only once it is corrected (AC-7) | Leave the editor as it is; open the config with `KeepRefusedValues` | Ze starts so that the engineer can fix the router. He must be able to open the file he has to fix. A statement beside the tree can be neither saved nor applied by mistake |
| A BGP peer or group that a start does not run keeps its addresses, for whatever reason it does not run (AC-1 to AC-3) | Reserve only for a left-out block; leave admission as it is | The neighbor would come in through a wider group without its MD5 and filters. The reason the peer is missing does not change that |
| The record of what a start left out lives and dies with the running tree (AC-4) | Work it out from the tree; keep it until the next start | The tree does not hold a left-out block, and a reservation that outlives the block refuses a neighbor for no reason the operator can see |
| Applying a tree that already runs tolerates what the start tolerated, and only a candidate is refused (AC-4) | Refuse in both, as today; tolerate every incomplete peer with no record | Refusing would leave the recovery of a refused reload pending, and then every later commit fails |
| While the start's record holds anything, a reload is judged before it may answer "no changes" (AC-4) | Accept the unchanged file, as the reload code does today; accept it and keep the record | Accepting it and emptying the record would open the address of a peer that still does not run. Accepting it with the record kept would pass a file that every changed reload refuses |
| `update bgp config` is refused while the start's record holds a block, and names each one (AC-9) | Delete what does not run, as today; keep the left-out blocks and save the rest | Deleting the peer opens its address to a dynamic group. Saving the rest needs a second way to save, while every other commit is refused. A created peer keeps running until it can be saved |
| Ze sends each plugin the left-out paths under its own roots (AC-5) | Name containers in the plugin server; let the plugin read the file | The field names no feature, and it works for a forked plugin |

## Known Limitations
- The correction of a left-out block can be committed with `commit confirmed`, but its revert at the deadline fails, because a reload refuses the earlier file. The window then stays open until its owner accepts it or Ze restarts, and every other commit is refused meanwhile. A failure the walk finds does this today. Read in `internal/component/config/confirm/confirm.go` `deadlineRevert`, not run.
- A section with no registered block, such as `ldp`, still stops the start on a refused value until `plan/release/fixes/spec-validation-walks-every-schema-section.md` registers it. From then on it follows this spec. That spec registers no block for `class-of-service`, because the interface component reads the section at start, and registers `bfd` only in parts: its profiles and its pinned sessions. So a refused value in `class-of-service`, or directly under `bfd` outside its profiles and sessions, still stops the start after both specs land.
- When the refused value is in `environment/ssh`, Ze starts with no SSH, and the correction needs the console.
- When the address of a left-out peer was written and cannot be read, no dynamic group accepts a member until the correction.
- A static peer that writes no remote address reserves nothing, because Ze cannot know which neighbor was meant. Its report names the missing address.
- A connection to a listener on another port than 179, which only one passive static peer uses, goes to that peer without a match of its address, as today. No dynamic group is involved, so this spec does not change it.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path <package>` for each package of the TDD plan, `./le test functional plugin`, `./le test functional reload`, `./le test functional ui`, `./le test functional editor`, `./le test functional web`, `./le test functional container`, `./le test functional installer` (it runs `test/install/`), `./le test functional parse`, `./le doc check all`, and the suites `./le repo changed scope print both` reaches
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests N-A: no numeric input is added
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests N-A: no BGP message changes

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + the journal row marked `fixed:`
- [ ] **Commit B:** `remove plan/release/fixes/spec-start-survives-a-refused-value.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
