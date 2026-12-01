# Spec: Restore the filtering inputs with a configuration

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | config |
| Subsystem | config-cli |
| Priority | P1 |
| Release reason | A successful configuration restore can change which routes a router accepts and which addresses its firewall matches. |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Updated | 2026-12-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

When an operator restores a configuration from a Ze backup, restore the saved
inputs needed to enforce its filters. For example, router A's configuration
allows prefixes in `AS-CUSTOMERS`. At backup time the set includes
`192.0.2.0/24`. Router B has an older expansion containing `198.51.100.0/24`
instead. With the IRR server unreachable, restoring A's configuration on B
must let through the first prefix and reject the second. The same requirement
applies to firewall rules that refer to DNS names.

The owner identified the recovery boundary on 2026-12-01. The portable inputs
are the configuration and the saved data used to evaluate it. BGP establishes
fresh sessions and learns routes from its neighbours. A source router's learned
routes, session state, counters and graceful-restart marker confer no authority
on the destination. The [BGP graceful-restart permission](../../../docs/architecture/storage-backends.md#bgp-graceful-restart-permission)
section documents how the host-local restart marker stays outside the database
tree replaced by full-store recovery.

## Current Behavior

| Operator action | What Ze does today |
|-----------------|-------------------|
| `request data backup` | `Backup` walks the persistent store under its guard. The artifact can already contain the IRR datasets and stored firewall DNS answers alongside configuration, credentials and other keys. |
| Restore one configuration | `ReadRestoreSource` checks the artifact, selects the named or unambiguous configuration, reads its active version or file mirror, and returns only its name and bytes. The caller has lost access to the saved filter inputs by the time it stages the configuration. |
| Full-store restore | Replaces the configuration database, including saved filter inputs, identity, credentials and other configurations. BGP restart permission is host-local beside `database.lock`, outside the backup. |
| Restart on the same store | IRR consumers can read the owner's stored dataset. The firewall can reload the last DNS answer for each name and address family. These paths establish what already works when the underlying data survives. |

The selection defect is visible in `internal/component/config/storage/restore.go`.
`TestRestoreConfigTouchesOnlyConfig` in `internal/component/config/storage/restore_test.go`
and `test/plugin/data-restore-config.ci` document the current expectation that
all other keys survive untouched. Keep the checks for unrelated keys and add
separate checks for the referenced data that must travel.

Reproduced on 2026-12-01 with two private stores and the standalone Ze CLI.
The source configuration had a firewall term allowing the `customers` domain
group. Its saved IPv4 answer for `permit.example` was `192.0.2.8`. The
destination held `198.51.100.8` for the same group and name. After
`ze data backup`, the archive contained the source address. After
`ze data restore <archive> config`, Ze reported the version committed and the
destination's active configuration matched the source byte for byte. Reading
the destination's stored answer still returned `198.51.100.8`. This exercise
checked the stored inputs. The wiring test below checks live enforcement.

## Required Reading

- `ai/doors/system.md`, `ai/doors/config-yang.md`, `ai/doors/system-plugins.md` and `ai/doors/forwarding.md` define ownership of configuration publication and enforcement.
  → Constraint: Owners discover references and validate their inputs through registration. Restore must work when a filter runs out of process.
- `docs/architecture/storage-backends.md`, “Restoring a config from an artifact”, describes selection, source validation, candidate promotion and recovery.
  → Constraint: Selection must finish while the source is open. Use the candidate and its active pointer as the existing publication boundary.
- [BGP graceful-restart permission](../../../docs/architecture/storage-backends.md#bgp-graceful-restart-permission) describes the host-local restart record.
  → Constraint: A backup may contain an old marker key. The key grants no restart permission.
- `docs/architecture/irr-owner.md` identifies who publishes and consumes enforced lists. `docs/architecture/firewall/firewall-domain-group.md`, “What earns a write”, explains why an authoritative empty answer and the original expiry matter.
  → Constraint: Use the active IRR pointer and validate the referenced object and any ASN binding. Retain DNS records per group, name and family, with their original timestamps.
- `docs/architecture/config/transaction-protocol.md`, “Completion”, describes deferred reload acceptance. `docs/architecture/fleet-config.md`, “Protocol”, describes `config-fetch`.
  → Constraint: A live restore must participate when the config diff is empty. The managed protocol currently carries and identifies configuration text only.

## Existing Mechanisms

| Mechanism | Where | Use in this fix |
|-----------|-------|-----------------|
| Guarded backup and verified selection of an active version | `internal/component/config/storage/backup.go`, `internal/component/config/storage/restore.go` | Read references and their saved inputs from the same artifact. Keep name selection, object integrity checks and mirror-only seeds. |
| Offline promotion and daemon candidate reload | `internal/component/config/storage/cli/cmd_restore.go`, `internal/component/config/storage/cli/data_rpc.go` | Carry the selected inputs through acceptance, preserving existing candidate, rollback and confirmed-commit protections. |
| Private artifact publication | `internal/component/config/cli/artifact_restore.go` | The browser command shares the native restore path. Collect the complete selection while the private source is available. |
| IRR dataset owner | `internal/plugins/irr/datasets.go`, `pkg/zefs/keys.go` | Follow the selected AS-SET's active pointer to its verified dataset, including the source's ASN-to-AS-SET binding when a filter uses a bare ASN. Consumers include BGP and the firewall. Rebuild destination subscriptions through their normal owners. |
| Firewall domain groups | `internal/component/firewall/plugins/domain/cache.go` | Preserve the answer for each referenced group, name and family, with the timestamps its owner uses. Ordinary DNS refresh continues under the restored configuration. |
| Native reload preparation and acceptance | `internal/component/plugin/server/config_prepare.go` `RegisterConfigPreparation`, `internal/component/plugin/server/reload.go` `reloadConfig` | Preparation runs under transaction exclusion before the empty-diff return. Completion follows outer publication. Assess this seam for preparation and cleanup. |
| Config operation journal and callbacks | `internal/component/config/transaction/orchestrator.go` `TxCoordinator.runOperationPath`, `internal/component/plugin/server/config_tx_bridge.go` `subscribeOperationApply` and `subscribeOperationRollback` | Use the existing transaction identity, operation acknowledgments and rollback journal. Enlist owners for changes to saved inputs even when the config maps match. |
| Plugin state reads | `pkg/plugin/sdk/sdk_state.go` `StateGet`, `internal/component/plugin/server/dispatch_state.go` `opStateGet` | Keep the existing state-get transport and native key grants. Extend the dispatch with a candidate view restricted to the captured transaction and plugin connection. |
| Managed fetch | `cmd/ze/hub/managed_server.go` `startManagedServer`, `internal/component/plugin/server/managed.go` `handleConfigFetchWithReason` | The hub reads the named client's config bytes and hashes them. Configuration delivery carries either the complete text or a text diff. |
| BGP input admission | `internal/component/bgp/reactor` `prepareImportInvalidation`, `Session.PauseAdmission` | Reuse the existing receive frontier, captured session checks and hold-timer reserve. Add restore-specific expiry behavior and cover new session incarnations. |
| Firewall reconciliation | `internal/component/firewall/registry.go` `ApplyAll`, `internal/plugins/firewall/nft/backend_linux.go` `Apply` | Reuse the merged ruleset and the single nftables batch. Stage all changes to the merge and retain the previous contributions for compensation. |
| Firewall table preparation | `internal/component/firewall/producer_verify.go` `ConfigTableBuilder`, `RegisterConfigTableBuilder` | Extend the registered builders to use the restore input view during preparation. Keep the merge and backend ownership in the firewall component. |
| Loose config recovery | `cmd/ze/hub/config_source.go` `promoteConfigCandidate`, `recoverFileCommit` | Use the existing file durability and conflict checks. The restore intent must own one outcome for both the loose file and the filter inputs. |

## Data Flow

Both the standalone command and the running daemon select a configuration from
an artifact. The daemon can take a filesystem path or a private upload token.
A restore for a managed client publishes to the named client's configuration
on its hub. A local daemon restore stages a candidate and applies it through
reload. An offline restore promotes the candidate for the next startup.
Each path needs the same definition of the selected configuration's inputs.

### Key Insights

- `internal/component/config/storage/store.go` `ReadKey` takes the per-access
  store mutex. Native key writes can become visible one by one even with both
  writer guards held.
- `internal/component/plugin/server/reload.go` `reloadConfig` returns before
  plugin callbacks when the maps are equal. BGP IRR's `handleConfigure`
  can also publish a changed reference before its asynchronous stored-data
  read. A successful ordinary reload gives no receipt for the restored lists.
- Firewall DNS `verify` reads current store values into a separate candidate
  cache. `configure` can return success after `applyTables` fails. Restore
  needs verification against the captured answers and a result that accounts
  for enforcement.
- The IRR generation and interest keys coordinate the destination's refresh
  and consumers. The source's pointer, dataset and applicable binding supply
  the portable input. DNS `recordSteadyAnswer` saves authoritative empty answers
  per family. An absent record and a decoded empty record give different results.
- `internal/plugins/irr/datasets.go` `writeDataset` installs the dataset, active
  pointer and any waiting bindings before notifying consumers. The backup's
  writer guard protects its key walk. An evaluator can still be reading a
  prior copy when the walk reads the new pointer.
- `internal/plugins/irr/legacy.go` `convertLegacyKey` migrates the old per-name
  JSON cache during owner startup. The design must state which old records
  provide enough evidence for restore and when to refuse a legacy artifact.

### Input selection

| Owner | What the selected config references | What restore reads |
|-------|-------------------------------------|--------------------|
| BGP IRR | Static enrolled peers and the configured AS-SET or the resolved bare ASN, using the BGP filter's existing precedence and effective peer config. A dynamic template without an ASN contributes no reference before OPEN. | Canonical source ASN binding when used, the referenced active AS-SET pointer, and its verified dataset. |
| Firewall IRR | Active rule and interface references found by the firewall IRR owner. | The same active IRR records with the firewall owner's prefix and capacity checks. Identical selections share one stored object. |
| Firewall domain groups | Each name and address family in a group referenced by an active firewall rule. | The owner's valid recorded answer with address family, expiry and outage timestamps. An authoritative empty record restores that family's empty set. |

Parse with the available YANG schema using the side-effect-free config reader.
Use each owner's existing config interpretation, including inactive nodes and
effective inheritance. A required reference the available schema cannot
establish refuses before staging. Source extraction cannot execute a program
declared in the selected config. Owners register their selection and validation
with the coordinator. The coordinator holds generic records and ownership.

The current IRR records take precedence. Legacy per-name records count only
where the owner's existing conversion establishes a complete, unambiguous
record for that reference. They cannot repair a malformed current pointer or
missing current pointer target. If captured records disagree for a shared
reference, refuse the selection. The restore retains the original source
record times. Refresh generations and subscriptions are assigned by the target.

### Publication and recovery

| Stage | Action | Authority on failure |
|-------|--------|----------------------|
| Select | Verify the artifact and the active version, then collect its filter records while the source access is held. Bound the selection by the artifact and owner limits. | Prior destination. No target mutation during selection. |
| Admit and stage | Admit the destination through the existing config and confirmed-commit checks. Validate participant and backend capability. Stage immutable input objects and their manifest beside the candidate. Persist an intent with the candidate stamp and digest, prior active selection, prior rollback pointer, and any pre-existing explicit file data required for recovery. | Prior selection. Withdraw only the candidate and staged records owned by this attempt. |
| Prepare runtime | Pass the actual staged version to the reload acceptance scope. Verify and prepare the owners against an isolated read view of the captured records. Load newly needed owners into the preparation path. Build the BGP snapshot and the one merged firewall replacement before gating BGP. An input delta triggers this path even for equal config maps. | Prior policy. Verify failures and insufficient hold-timer reserve refuse before cutover. |
| Cutover | Freeze refresh publication and drain affected admitted BGP work. Hold subsequent affected evaluation, including replacement sessions. Send the complete candidate firewall merge through one atomic backend operation. Install the prepared import snapshot under the same hold. | For a definite failure before active selection, acknowledge compensation of the original full firewall merge and owner state before reopening evaluation and reporting rejection. |
| Select active | Atomically publish the active version. Its stamp selects the matching manifest. Finish the rollback pointer and mirror from the retained intent. Publish any explicit file through the same restore decision. | Inspect the actual backing record after a rename or sync uncertainty. The installed active stamp selects recovery. Do not decide from equal bytes or stale memory. |
| Settle | Require completion from the participating process incarnations. Retire the intent when the selected policy and its persistent records agree. Resume refresh from that generation and reopen affected evaluation. | Retain the intent while outcome is unknown. Report recovery required if bounded reconciliation cannot establish the result. |

Use the config reload operation journal for reversible changes and the existing
outer reload acceptance boundary for completion. An operation is addressed to
the captured process incarnation. Its existing operation params carry a small
transaction-scoped reference. Use the existing state read transport to supply
bounded bytes from the staged version to an authorized owner. The coordinator
binds the read view to the actual transaction and plugin identity. It remains
read-only and inaccessible to normal reads, other transactions and owners.

| Stored value | Contents | Readers |
|--------------|----------|---------|
| Candidate input object | Owner record bytes under their content digest. Each object retains its owner's format and size bound. | Restore and recovery. The transaction view checks the original record grant before serving bytes. |
| Input manifest | Candidate stamp and immutable entries with owner, original key, digest and decoded size. Sorted by owner and key. | Candidate admission, participant preparation and boot recovery. |
| Publication intent | Candidate and manifest identity, previous active and rollback state, and expected and candidate loose-file contents when applicable. | The configuration owner and boot recovery. |

The existing state-get key field can name a transaction-scoped view entry.
The daemon checks the view identifier against the current reload and captured
process connection. It applies the existing read grant and byte limit to the
original key. A stale, foreign or write access to a view entry refuses. Native
and forked owners use the same check. Extend the firewall component's existing
registered table builders to receive the captured input view when preparing a
restore. The existing operation transport settles the participating owners.
Merged publication stays with the daemon firewall registry.

Settle BGP ingress through the receive frontier and any resulting route work
that can reach the affected policy. Respect the shortest affected admission
receipt and its hold-timer reserve. Prepare large work before taking the hold.
Join both established and replacement session incarnations before they can
evaluate. Deadline or cancellation before the firewall submission restores
ordinary admission. If an uncertain outcome outlasts the available hold,
stop affected sessions before releasing the hold and keep them from evaluating
until recovery establishes a complete policy. Unaffected sessions continue.

The firewall registry stages the contributions of the rule, IRR and domain
owners privately, including owners starting during this reload. A merge that
lacks a supplied set refuses during preparation. Use a disposable nftables
batch and a bounded final publication. An acknowledged apply must cover the
whole merge. Include a generation receipt in the same batch. Store it in a
backend-owned nftables object with no hooks or policy rules. Capture the prior
receipt during preparation. Use an absolute deadline for the final netlink call
and its readback, within the BGP admission reserve. If an acknowledgment is lost,
read the receipt after establishing that the submitted batch has settled. A
failed, unordered or different readback keeps the outcome uncertain. Keep one
firewall writer admission from final merge validation through the receipt,
selection and any compensation. Preserve unrelated registrations in the
registry, with their reconcile held until the restore settles. If the command
has to return while its result is uncertain, the recovery owner holds that
same publication admission. A packet can see a complete tentative ruleset
while affected BGP evaluations are held. Restore the complete prior ruleset
before reporting a definite rejection.

Before starting affected filters, recover the retained intent against the
actual installed version. An old selection restores the original policy and
exact rollback pointer. A new selection finishes the new policy and keeps the
previous active version as rollback. Keep a loose file's old and candidate
contents available through this decision. Recover the file only if its contents
match one of those values. Preserve an unrelated external edit and name it in a
recovery refusal. In a writable ZeFS artifact, use the single full flush of the
version, inputs and pointers. On post-rename failure inspect the actual backing
inode or equivalent publication receipt. Resync the parent directory and
confirm the selected version before reporting success. If durability remains
uncertain, retain the recovery intent and report recovery required.

Fence all IRR and DNS publications from older reads, including DNS refresh and
clear commands. Round trips started before the restore can finish later. Only
the current generation can publish their result. Materialize the accepted
saved values through the owning store contracts. Future backups use the latest
active records after normal refresh resumes. While publication is unsettled,
refuse a backup of that store before its walk so it cannot capture partial
materialization as an active saved input.

The domain owner recognizes complete authoritative empty records during normal
verification, startup and refresh. A group with all valid empty answers always
contributes both empty sets to its rules. An otherwise empty group with missing
answers still follows its unresolved policy. An expired saved answer remains
the last good result while the authority is unavailable.

### Changed wire and record census

| Contract | Producer and consumer evidence | Disposition |
|----------|--------------------------------|-------------|
| ZeFS backup, IRR and DNS data | `Backup`, `OpenBlob`, IRR `ReadSet`, domain `store.open` | Preserve existing framing and owner codecs. New private restore keys hold immutable candidate inputs and the recovery intent. They cannot be mistaken for new native filter inputs in a backup. |
| Owner callback and state read | `ConfigOperationParams.Spec`, `config_tx_bridge` operation dispatch, SDK `OnConfigOperationVerify` and `OnConfigOperationApply`, `StateGet` and `opStateGet` | Add restore operation semantics and the scoped input reference within the existing generic envelope. Use the same callback and read transport for built-in and forked owners. |
| BGP UPDATE and filter verdict | `Session` admission and BGP IRR `handleFilterUpdate` | Preserve message framing and verdict format. Admission timing selects a complete input view. |
| Fleet config fetch | `startManagedServer`, `handleConfigFetchWithReason`, `pkg/fleet` envelopes | Preserve all existing wire fields and version hashing. Refuse a managed restore with input requirements before staging. |

The census checked the operation and state-get commands in Go, YANG, shell,
Python and `.ci` sources. The existing engine and callback YANG and SDK keep
their request fields. The external transaction fixture under
`internal/test/fixture/` and the operation consumer in `test/reload/` remain
controls. The new cross-process test must read an authorized staged input and
fail reads for a replaced process, foreign owner or expired transaction.

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/storage-backends.md` | Design decisions | Configuration restore | uses the active saved filter records in an existing backup | agrees | AC-3 and AC-7 use the saved active records and refuse invalid required inputs before publication. |
| `docs/architecture/storage-backends.md` | Design decisions | Live restore | Hold affected BGP evaluations while the firewall switches the complete rules and sets | agrees | Prepare the complete new policy and hold affected evaluations until acceptance or compensation. Refuse managed input-bearing restores before publication while delivery carries only text. |
| `docs/architecture/storage-backends.md` | Design decisions | BGP graceful restart | Keep the BGP graceful-restart marker beside the database | agrees | The selected restore copies owner-validated filter inputs. The BGP doctor spec owns recovery of the host-local marker. |
| `docs/architecture/storage-backends.md` | Restoring a config from an artifact | Storage selection and authorization | Source selection returns complete owned bytes before the artifact owner lock releases | departs | The complete selection includes the version's captured filter inputs. Source access still ends before target publication. |
| `docs/architecture/storage-backends.md` | Facts | File and directory durability barriers | A file write can become visible before it is durable. A failed sync leaves durability uncertain, and a rename needs a successful sync of the containing directory for the new name to survive a crash. | agrees | Read back the installed version and obtain a successful directory sync before accepting a previously uncertain publication. |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | Reload acceptance | The hub promotes a candidate after runtime reload succeeds | agrees | Live restore prepares and verifies its policy under reload acceptance. The active version selects the recovery outcome. |
| `docs/architecture/irr-owner.md` | Stored keys and notices | IRR selection | Which dataset is enforced now | agrees | Resolve a reference through the backed-up active pointer and applicable binding. Use the destination's generation and rebuild its subscriptions. |
| `docs/architecture/firewall/firewall-domain-group.md` | What earns a write | DNS cache | The first answer for a name and family | agrees | Check each configured unit and preserve its original recorded expiry and answer. |
| `docs/architecture/firewall/firewall-domain-group.md` | A group that never resolved is refused at commit | DNS verification | An empty set was rejected as an alternative | departs | A restore can establish that every required answer was recorded and is empty. Publish the empty sets with the rules in one transaction. Refuse a missing answer. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Facts | nftables batch publication | Ze's nftables backend submits the desired table changes in one netlink batch. nftables commits that batch as one ruleset change. | agrees | Put all rule and set changes and the receipt in the same batch. Verify the installed merge and compensation in a real Linux kernel. |
| `docs/architecture/api/commands.md` | Design decisions | Owner decision | The pipe wins | agrees | The existing restore command and selectors carry the new behavior. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Owner decision | An operational command token position after a shared prefix | agrees | The existing restore syntax carries the change. BGP family commands remain with their current command registrations. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | Owner decision | The BGP Egress Peer Engineering and link-state exporter configuration paths are | agrees | Restore parses the selected configuration using the published schema, including the existing `bgp epe` and `bgp ls-export` paths. |
| `docs/architecture/api/commands.md` | Design decisions | Owner decision | A pipe operation works on the answer | agrees | The existing answer and pipe handlers keep their roles. |
| `docs/architecture/api/commands.md` | Design decisions | Owner decision | When BGP graceful restart is enabled | agrees | The selected restore only installs declared filter input records and withdraws its own rejected candidate. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | unless auth-mode | agrees | Looking Glass listener admission stays with its existing owner. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | Login form + session cookie | agrees | The private artifact command retains its existing authentication. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | same per-user authentication | agrees | The current per-user web checks admit the request. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | each authenticated user's RBAC profile | agrees | The existing command grants authorize restore. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | The web UI always requires a login | agrees | The browser takes the existing authenticated command route. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | The shared-secret authentication mode | agrees | The existing command authorization reads the current shared-secret configuration. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | The looking glass is a public service | agrees | Looking Glass transport is outside the restore publication mechanism. |
| `docs/architecture/web-interface.md` | Design decisions | Owner decision | The RFC 8522 API follows the same rule | agrees | The existing listener still owns its API transport. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Owner decision | a plugin identity is authorized by a profile | agrees | The scoped read verifies the captured identity and the grant on the native key. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Owner decision | never drops events on queue overflow | agrees | The restore waits for accepted work to settle and bounds admission at its existing receipt. |
| `docs/architecture/api/process-protocol.md` | Design decisions | Owner decision | every reload stay fail-closed | agrees | An affected owner must prepare and acknowledge its work before the restore can succeed. |
| `docs/architecture/fleet-config.md` | Design decisions | Owner decision | changes the certificate a serving hub's managed listener presents | agrees | The regular listener migration remains inside ordinary reload acceptance. |
| `docs/architecture/fleet-config.md` | Design decisions | Owner decision | An authorized operator can commit | agrees | Input-free managed restores keep their offline provisioning route. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | A commit fails when it configures a feature that programs only the Linux kernel | agrees | The existing backend verdict still runs. Live cutover also requires an atomic merge capability. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | by one verdict that is the same at each | agrees | Existing backend validation continues to decide the effective config. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | The VPP firewall verifier | agrees | Backend capabilities and verification remain declared by the backend. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | Every data-plane selector names the plane | agrees | The restore uses the configured backend selector and an explicit capability verdict. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | BGP egress next-hop rewriting | agrees | The temporary hold applies at the affected import admission boundary. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | one underlying `policychain.Sets` next-hop intent | agrees | Effective policy still comes from the normal configuration pipeline. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | compiled into `policychain.Chain` | agrees | The built-in tail and its existing rules stay in the policy chain. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | standard last-write-wins folding | agrees | The restore changes the selected inputs without changing the chain evaluation rules. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | support both IPv4 (attr 3) and IPv6/MP_REACH | agrees | The existing validation rules compile the effective policy. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | applies only to forwarded routes | agrees | The restore hold drains prior input and does not change path origin. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | one queryable implied-filter seam | agrees | The existing implied filter source selects the effective members before input discovery. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | A reload whose config cannot be served stays refused as a whole | agrees | A definite refusal completes compensation before it returns. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | A commit, a reload and `ze config validate` still refuse | agrees | The restore runs the same verdict for backend compatibility. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | The essential services | agrees | A required unresolved firewall or routing input blocks service until recovery. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | keeps only the management plane running | agrees | Incomplete restore recovery retains the existing boot-failure disposition. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | without the reactor lock `r.mu` | agrees | Reuse the existing peer admission and receipt path without taking the reactor lock across a filter callback. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | is reported for the affected peers | agrees | Recovery failure is recorded for the affected peers while unaffected peers can continue. |
| `docs/architecture/core-design.md` | Design decisions | Owner decision | A neighbour that can apply its change live keeps its session | agrees | An acknowledged cutover resumes the same session. An unresolved cutover keeps the affected evaluation unavailable and reports the fault. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | keeps the line intact | agrees | The restore keeps the selected config text and does not introduce new implied members. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | a participant named by its configuration path | agrees | Scope every preparation and receipt to the registered participant and process incarnation. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | replaces the destinations its messages have by registration | agrees | The existing compiled send profile applies to restore participants. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | limits who may address a participant | agrees | The existing receive profile continues to decide delivery. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | The bus enforces them when it receives the message | agrees | Restore operations use declared and authorized messages. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | compile into one filter per participant | agrees | Normal candidate verification still checks both sources of authorization. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | The bus does not arbitrate between participants | agrees | Each input owner supplies its own records. The coordinator refuses conflicting values for one logical reference. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | One display shows every registered default | agrees | Restore publication state is version metadata, with no changed default grant. |
| `docs/architecture/api/architecture.md` | Design decisions | Owner decision | Keep allowing plaintext gNMI on loopback | agrees | Existing gNMI transport behavior follows its listener configuration. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Owner decision | use/store the hash of the yang we pre-compiled | agrees | The artifact selection parser uses the available compiled schema and its existing validation. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | Owner decision | A fresh download generates the built-in YANG cache on its first build | agrees | Restore uses the current build's schema. The existing build generates the cache from its tracked sources. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | Detached schema validation | With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration | departs | A detached restore parses for input discovery without executing an artifact-declared program. If the available schema cannot establish the references, restore refuses before staging. |
| `docs/architecture/testing/interop.md` | Design decisions | Owner decision | checks only the kernel capabilities it actually requires | agrees | The live functional proof requires the kernel firewall. Offline source validation tests run without it. |
| `docs/architecture/testing/interop.md` | Design decisions | Owner decision | End the historical 4.2 api-flow comparison | agrees | Historical ExaBGP comparison remains outside the restore fixture. |
| `docs/architecture/testing/interop.md` | Design decisions | Owner decision | Repair the scoped VPN helper startup race | agrees | The restore fixtures exercise the operator restore paths. |
| `docs/architecture/route-selection.md` | Design decisions | Owner decision | resolves next hops against directly connected networks | agrees | The BGP RIB retains its normal connected-source dependency during cutover. |
| `docs/features/interfaces.md` | Design decisions | Owner decision | `ze init` claims every discovered device | agrees | Offline restore publishes a selected config after the target store has been selected. |
| `docs/features/interfaces.md` | Design decisions | Owner decision | `ze init --confirm` takes only an explicit answer | agrees | The config restore path reuses storage admission without changing device confirmation. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Owner decision | An ExaBGP script is an ordinary bus endpoint | agrees | The existing plugin declarations select all participants. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | Owner decision | UPDATE delivery at Stage 5 | agrees | The existing UPDATE format remains in use after admission resumes. |
| `docs/architecture/fleet-alarms.md` | Design decisions | Owner decision | After the configured offline grace period | agrees | Managed refusal occurs before the fleet device record or its configuration changes. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Owner decision | The looking glass may serve plain HTTP | agrees | The existing listener decides transport independently of restore. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Owner decision | use the shared `listenerTLSMaterial` precedence | agrees | The normal reload path retains its shared listener update behavior. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Owner decision | A certificate that cannot be presented | agrees | Configuration and listener verification still run in the ordinary reload. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | Owner decision | answers on every listener the operator configures | agrees | The restore leaves API access rules with the existing listener validation. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | Owner decision | Record the exact count, latest reason and time | agrees | A held BGP update waits for its policy generation. Existing policy refusals retain their accounting. |
| `docs/architecture/fleet-interface.md` | Design decisions | Owner decision | A missing relay grant stays visible | agrees | Managed refusal keeps the existing device state and alarm processing. |
| `docs/architecture/fleet-interface.md` | Design decisions | Owner decision | End the old occurrence | agrees | A refused restore produces no reconnect or alarm-state change at the managed client. |
| `docs/architecture/fleet-interface.md` | Design decisions | Owner decision | show its toast to an authorized viewer | agrees | The existing device alarm authorization applies. |
| `docs/architecture/fleet-interface.md` | Design decisions | Owner decision | Leave unstarted devices on their prior version | agrees | The managed adapter refuses before publishing a version with undeliverable inputs. |
| `docs/architecture/fleet-interface.md` | Design decisions | Owner decision | Add the device Alarms tab | agrees | Restore keeps the existing fleet presentation and authorization. |
| `docs/architecture/update-building.md` | Design decisions | Owner decision | FlowSpec MP_REACH next-hop emission | agrees | BGP wire features remain selected by the existing session config. |
| `docs/architecture/update-building.md` | Design decisions | Owner decision | A condition-flip rebuild of a direct row | agrees | The hold respects the existing source writer and replay boundaries. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Owner decision | coalesces bursts behind a per-peer cooldown | agrees | Existing interface-driven re-advertisement and its scheduling still run. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Owner decision | the candidate family toward the peer | agrees | The input cutover adds no new link-event re-advertisement. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | Owner decision | inside the peer's publication section | agrees | The admission fence uses existing session and peer identity checks. |
| `docs/guide/graceful-restart.md` | Design decisions | Owner decision | use symmetric `short-lived` and `long-lived` containers | agrees | Restore reads the existing grammar and never imports a host restart marker. |

## Risks & Assumptions

Existing backups can already carry complete input data. Verify compatibility
against those backups before proposing a format change. Some artifacts are
hand-built seeds, some archives contain several configurations, and some source
filters may never have resolved. A structurally valid archive alone cannot
prove that a referenced dataset is present. The design must establish which of
these conditions the source can distinguish and how a refusal identifies the
affected configuration and reference.

### Assumptions

| ID | Assumption | Basis | If wrong | Validation | Status |
|----|------------|-------|----------|------------|--------|
| A-1 | A complete existing backup can supply valid active IRR and DNS records using their current codecs. | `Backup`, IRR `ReadSet`, DNS `store.open` | Restore may need to qualify what an older artifact can recover. | Restore a guarded backup with both owners' production records and independent source and target stores. | confirmed by the offline restore QEMU case |
| A-2 | The existing managed transfer cannot carry inputs alongside the selected client configuration. | `startManagedServer`, `handleConfigFetchWithReason` | The design can reuse a scoped transfer if one exists. | Trace the read callback and `config-fetch` response. An equal config hash returns current. | confirmed |
| A-3 | A destination writer guard is insufficient to publish all restored values together. | `ReadKey` serializes access to individual values. | A storage mode with transactional read visibility could simplify the publication design. | Follow the reader and the guarded writer through the tree backend. | confirmed |
| A-4 | The active saved records define a recoverable snapshot for complete earlier backups. | Thomas chose the active saved records as the recovery authority. | A backup would need explicit evidence from the live evaluators. | Demonstrate the chosen behavior with a backup taken before a consumer processes a notice. | confirmed by `TestBGPIRRBackupSelectsSavedPointerBeforeConsumerNotice` |

### Risks

| ID | Risk | Early signal | Mitigation to validate in design |
|----|------|--------------|----------------------------------|
| R-1 | An equal-text restore promotes a version while filters keep their previous inputs. | `reloadConfig` returns at the empty-diff branch. | Require a publication result from affected owners even when the text compares equal. |
| R-2 | A rejected or interrupted restore exposes part of a new policy. | A native key or a firewall owner advances while another participant still holds its previous view. | Account for each reader's visibility, the durable commit point, participant rollback and pre-reload admission failures. Compose recovery with the existing explicit-file publication intent. |
| R-3 | A named-client restore overwrites shared hub policy, or the client fetches configuration without its inputs. | The source references filter inputs and the target can transfer only configuration text. | Prove isolated client delivery and activation or exercise the pre-publication refusal in AC-6. |
| R-4 | A missing or malformed answer is accepted as empty. | An uninitialized DNS record decodes, or an IRR answer has no active pointer. | Distinguish evidence of an authoritative empty answer from absence and verify what a wholly empty group does when the firewall lowers it. |
| R-5 | Inspecting a backup starts a program named in its configuration. | A declared-schema helper invokes external declaration mode. | Use the existing side-effect-free parser with the available schema. Refuse when the available schema cannot establish the references. |
| R-6 | A lost kernel acknowledgment or post-rename sync error leaves the result uncertain past the hold deadline. | The destination cannot confirm the kernel generation or read back the installed active version. | Retain the intent. Keep affected evaluation unavailable if the hold cannot continue. Report recovery required and expose the cause in doctor until the selected policy is reconciled. |
| R-7 | Another backup records restored values during materialization. | A selected active version still has an unsettled restore intent. | Refuse backup admission under the writer guard until the intent settles. |

### File publication review

Review each actual writer under `ai/META-DECISIONS.md`, “Code and dependencies.”

| Path | Source evidence | Design consequence |
|------|-----------------|--------------------|
| Live tree key and explicit config file | `treeEncoding.WriteFile` and `WriteConfigFile` use `installBytes`. It syncs a private staged frame, renames it into place, and syncs the destination directory. | Reuse these writes. The active pointer still needs to select the configuration and its complete inputs together. |
| Writable ZeFS target | `writeNewVersionLocked` adds a fresh version entry. `BlobStore.flush` chooses `flushFull` when the guard adds a key. `flushInPlace` can write data and the checksum separately for other mutations. | Include version and inputs in one private publication. Verify the restore reaches the full rename path and cannot succeed through `flushInPlace`. |
| Private-token source | `artifactRestoreConfig` selects through `Owner.ViewSource`. | Read and own the complete selection before releasing the source. |
| Backup creation and replacement | `populateBlob` stages the complete image. On replacement, `replaceBlob` preserves the predecessor before its one atomic rename, and `populateBlob` then syncs the parent directory. | An earlier file descriptor retains the predecessor. If the new image cannot be installed, the original stays at its canonical name. |

## Wiring Test

| Test | Entry point | What proves wiring |
|------|-------------|--------------------|
| `data-restore-config-filter-inputs-offline` | `ze data restore … config` | Back up A with real responses. Restore into B with conflicting data and into a fresh target. Start each target with the authorities offline. Observe which prefixes pass BGP and which addresses appear in the firewall sets. |
| `data-restore-config-filter-inputs-live` | `request data restore … config` | Restore into B with identical config and conflicting data. Observe the source-only prefix pass, the destination-only prefix fail and the complete firewall sets switch. Verify unrelated data and the BGP session. |
| `TestArtifactRestoreCarriesFilterInputs` | `request config artifact restore` | Release the private source after selection. The live target still receives and applies the selected inputs. |
| `TestManagedRestoreRequiresFilterInputDelivery` | `request data restore … client …` | An input-bearing restore refuses before staging. An input-free restore publishes to the declared client. Hub and sibling configs and filter records retain their prior values. |

## Acceptance Criteria

| AC ID | Input / condition | Expected behavior |
|-------|-------------------|-------------------|
| AC-1 | Restore an IRR-filtered configuration with the authority offline and an absent or conflicting destination dataset. | BGP and firewall consumers enforce the source backup's saved prefixes. A source-only prefix passes an allow-list and a destination-only prefix fails it. Cover explicit AS-SET and bare-ASN references. |
| AC-2 | Restore a firewall domain group with last-good DNS answers while DNS is unavailable, including a group with valid authoritative empty answers for every name and family. | The firewall sees the captured IPv4 and IPv6 sets. The wholly empty group keeps both empty sets and the rules that use them after publication, startup and an unsuccessful refresh. Original expiry and outage state travel with the records. |
| AC-3 | A referenced pointer is dangling, a digest is wrong, a required binding is missing, or the source backup lacks a valid active record for a required reference. | Identify the configuration and affected reference before applying any part of the restore. Recover a valid recorded empty answer. A refusal preserves the destination's active policy. |
| AC-4 | The source has several configurations, unrelated datasets, credentials and a BGP restart marker. | Restore only the selection and its filtering inputs. Preserve destination credentials, identity, unrelated configurations and datasets. The source marker cannot cause the destination to advertise a BGP restart. |
| AC-5 | The running target has identical configuration text and different filter inputs, or a restore races with refresh, fails partway, or is retried. | Success publishes the captured policy even when text matches. A rejection preserves the prior policy. Crash recovery and retry produce a consistent configuration and filter inputs. No intermediate empty or mixed policy becomes active. |
| AC-6 | Restore offline, on a running daemon by path or private token, or for a named managed client. | Offline and live restore select and publish the configuration and its inputs. A managed restore with no referenced external inputs still publishes only the named client's configuration. With the current fleet protocol, a managed restore requiring external inputs refuses before staging. Hub and sibling policy retain their prior values. |
| AC-7 | Restore an existing backup with complete valid active records, or a configuration-only seed with no external filter inputs. | Both remain usable. A fresh target can enforce the restored policy while the authorities are offline and resume normal refresh when they return. |

## 🧪 TDD Test Plan

- Reproduce the current selection loss with a backup containing a referenced dataset, a conflicting destination and an unrelated sentinel. Verify both positive import and isolation. Add missing-record, wrong-digest and known-empty fixtures.
- Extend the existing offline and live restore fixtures. Exercise a rejected reload, a pending candidate, the confirmed-commit window, interruption during publication and retry. Verify the effective policy after each outcome.
- Use independent source and target stores in the IRR and DNS functional tests. Keep the existing same-store restart tests as controls. Prove the new tests fail when only configuration bytes travel.
- Restore a group with complete empty records in both families. Check the rule and both empty sets after intent retirement, after a restart with DNS offline, and after a failed refresh. Prove a group with a missing record refuses before publication.
- Race a separately registered firewall contribution with a lost restore receipt. Verify the unrelated contribution can reconcile after the restore without replacing its generation receipt during settlement.
- In the Linux kernel fixture, verify one merge contains the new rules, both owners' sets and the receipt. Refuse one operation in a batch and confirm the previous full ruleset and receipt remain. Lose the acknowledgment after submission and verify the cutover resolves against the ordered kernel receipt.
- Exercise the private-token and managed-client adapters, and verify that a legacy `meta/bgp/gr-marker` in the source cannot authorize a destination restart. Use the [full-store restart contract](../../../docs/architecture/storage-backends.md#bgp-graceful-restart-permission) for the on-wire control.

## Subsystems changed

- `internal/component/config/storage/` — select and validate the configuration and its referenced inputs.
- `internal/component/config/storage/cli/` — publish them through the existing offline, daemon and managed-client restore paths.
- `internal/component/config/cli/` — retain the selected inputs across private artifact access.
- `internal/component/config/transaction/` — enlist restore input changes in the operation and rollback sequence when the config maps compare equal.
- `internal/component/plugin/server/` — bind scoped input reads and acknowledgments to the actual reload and participant lifetimes.
- `cmd/ze/hub/` — recover unfinished restore publication before boot uses the configuration and filter inputs.
- `pkg/zefs/` — register private keys for versioned restore records and their publication intent.
- `internal/component/resolve/irr/store/` — share the IRR codec and validation used by restore, owner and consumers.
- `internal/plugins/irr/` — identify and validate the enforced datasets and bindings owned by IRR.
- `internal/component/bgp/plugin/` — enlist the existing BGP ingress admission fence in cutover.
- `internal/component/bgp/reactor/` — hold affected evaluations in existing and replacement sessions during cutover.
- `internal/component/bgp/plugins/filter_irr/` — prepare the selected IRR snapshot and invalidate superseded refresh results.
- `internal/component/firewall/` — apply the candidate rules and owner sets as one verified merge.
- `internal/component/firewall/plugins/irr/` — prepare its captured sets for the merged firewall apply.
- `internal/component/firewall/plugins/domain/` — identify and validate saved answers for configured domain groups.
- `internal/plugins/firewall/nft/` — prepare and settle the merged atomic firewall transaction.
- `test/plugin/` — exercise offline startup and live enforcement through operator restore commands.

### Integration Checklist

| Integration point | Applies? | Design |
|-------------------|----------|--------|
| YANG schema, leaf validation and custom validators | N-A | Existing config fields and operation and state RPC envelopes carry the restore. |
| CLI commands, grammar, completion and pipes | N-A | Existing restore paths, arguments and output entry points carry the new behavior. |
| Functional test | Yes | Run the four wiring cases and exercise both process transports for owner preparation. |
| Environment | N-A | Use the existing ownership and transaction limits. |
| Runtime dependency | N-A | The live path uses the configured nftables backend and the existing store. |
| Doctor conditions | Yes | The storage owner reports an unsettled intent and its recovery steps during boot and runtime. Reuse each owner's unreadable record and apply diagnostics. A source selection refusal names the archive, config and reference in its command result. |
| Metrics | N-A | Existing config transaction and firewall apply metrics record outcomes. |
| BGP family or capability | N-A | Existing BGP admission and import filters carry the change. |

### Documentation Update Checklist

| # | Surface | Applies? | Update or reason |
|---|---------|----------|------------------|
| 1 | Feature | Yes | Describe selected outputs and refusals in `features/backup-and-restore.md`. |
| 2 | Config syntax | N-A | The existing schema still defines the input references. |
| 3 | CLI | Yes | Update restore modes and failure examples in `docs/guide/command-reference.md`. |
| 4 | API | Yes | Update restore outcomes in `docs/architecture/api/commands.md`. |
| 5 | Plugin guide | N-A | Existing plugins and their command identities stay in use. |
| 6 | User guide | Yes | Explain recovery with the authority offline and remedies for missing saved inputs in the command reference. |
| 7 | Wire format | N-A | Existing BGP and fleet messages retain their framing and fields. |
| 8 | Plugin protocol | Yes | Document operation semantics and the authorized transaction-scoped state view in `docs/architecture/api/process-protocol.md`. |
| 9 | RFC obligations | N-A | Restore changes when an existing filter sees its input snapshot. |
| 10 | Test infrastructure | N-A | Existing functionality and kernel test runners run the new cases. |
| 11 | Comparison | N-A | The restore contract is documented on the feature and command pages. |
| 12 | Architecture | Yes | Update storage publication, transaction completion, IRR refresh, domain group verification, nftables publication and fleet refusal on their owning pages. |
| 13 | Route metadata | N-A | The existing route metadata travels unchanged through the cutover. |
| 14 | Metrics | N-A | The existing counters retain their meanings. |
| 15 | Inventory | N-A | Existing plugin, command and event registrations service the restore. |
| 16 | Source anchors | Yes | Check the declarations and anchors for changed files in each phase, including the pages named in the design table. |
| 17 | Examples | Yes | Exercise the standalone, daemon and named-client examples on the actual restore paths. |

## Design presentation

### What changes

The proposed design attaches a validated set of filter inputs to the staged
configuration version. Each filter owner enumerates its references and reads
its records through its existing codec. Selection uses the backup's active
saved records. The destination prepares enforcement against the staged values.
For the live path, the configuration transaction must hold affected evaluations
and refresh publications through cutover. The firewall must publish its merged
rules and sets through one backend operation. The active version selects the
durable outcome for restart recovery. An interrupted attempt must recover that
outcome before its policy serves traffic.

The storage and config owners continue to own candidate admission, promotion,
recovery, and confirmed commits. The live path needs acknowledgments from the
filter owners even when the configuration diff is empty. The design must prove
the cutover and compensation sequence for both filter owners before approval.

Use the existing active version as the commit point for recovery of staged
inputs. A failure after a successful rename can leave directory durability
uncertain. Recover the actual installed version and its matching inputs before
reporting acceptance or a rejection. A fresh daemon must resolve any retained
publication before starting affected filters.

### Before and after

Today the destination can keep its previous list after a successful restore.
Restoring a backup with `AS-CUSTOMERS` selects its saved list. With the authority
offline, a source-only prefix passes the configured allow-list. A conflicting
destination prefix fails it. A missing binding names the config and the ASN
before staging begins.

### Alternatives set aside

Direct native-key writes with a replay intent can recover from a process stop.
They need a separate transaction view to hide staged values from normal readers
and a separate activation receipt for equal-text restores. Binding the inputs to
the candidate version gives readers and recovery one version to select.

### Documents departed from

“Restoring a config from an artifact” in `docs/architecture/storage-backends.md`
describes selection and publication of config bytes. Its restore contract will
include the owner-validated inputs and joint publication boundary.

“A group that never resolved is refused at commit” in
`docs/architecture/firewall/firewall-domain-group.md` describes the refusal when
a group has zero addresses. A group with valid authoritative empty records for
every configured unit will restore both empty sets with the rule that uses
them. A group with an absent record still refuses.

The offline config parsing decision on
`docs/architecture/plugin/plugin-system.md` gives normal validation a
declared-program query step. Detached restore reads the backup to discover
which records it must recover. It uses the available schema and runs no
program named by the backup. An unavailable schema refuses selection before
publication.

### Choices for Thomas

Thomas chose “Restore active saved records and refuse missing or invalid data.”
The active saved records define the recovery authority for an existing backup.
Missing and invalid required inputs refuse before publication.

Thomas chose “Use this live cutover and refuse unsupported managed restores.”
The local daemon holds affected BGP evaluations while the firewall switches
the complete rules and sets. A managed restore with filter inputs refuses
before staging while managed delivery carries only configuration text.

## Implementation Steps

1. **Wiring.** Exercise the existing offline, daemon, private-source and managed paths with the wiring tests. Each path currently loses the inputs or commits an input-bearing managed config.
2. **Selection and offline recovery.** Add owner registration and capture. Verify old backups, missing and invalid records, valid empty answers, isolated selection, full-rename ZeFS publication, and restart recovery from the selected version.
3. **Live cutover.** Prepare the owner state and verify the merged firewall rules. Cover equal text, bounded holds, IRR and DNS refresh races, new BGP sessions, and acknowledged compensation before normal rejection.
4. **Adapters and proof.** Exercise private tokens and managed pre-publication refusal. Verify kernel and routing outcomes in the functional tests and update the operator contract.

### Critical Review Checklist

| Review item | What to verify |
|-------------|----------------|
| Named file publication | Follow each changed write to the actual filesystem publisher. Prove atomic rename and both durability barriers, including writable ZeFS targets and the explicit config file. Inject a failure before and after rename and check what a reader can open. |
| Whole policy publication | Observe active config, routing decisions and firewall sets through an equal-text restore, a rejected restore, and an interrupted restore that restarts. Inspect the boundary between the BGP snapshot and the merged firewall apply. |
| Source and target isolation | A valid earlier backup works offline. Missing and invalid inputs name the selected configuration. A named managed client must get a scoped result or a refusal before staging. Verify the hub, siblings and unrelated destination data retain their prior values. |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Selected configuration restore with saved IRR and DNS records | Run `data-restore-config-filter-inputs-offline` in QEMU and check source policy in both a fresh and a conflicting destination. Run the storage CLI tests for invalid records, old layouts and explicit-file publication. |
| Live cutover on the established BGP session and one firewall merge | Run `data-restore-config-filter-inputs-live` in QEMU, then run the isolated Linux `TestNftRestoreKernelReceiptAndBootIsolation` and the BGP bare-ASN restore test. |
| Recovery across publication failure | Run `TestFilterRestoreRecoveryWaitsForTimedOutPublisher`, `TestLiveFilterRestoreOldStampInvokesOnlyItsKernelRecovery` and the atomic ZeFS publication tests. Verify that the retained intent is reported by both doctor paths. |
| Private and managed operator paths | Run `TestArtifactRestoreCarriesFilterInputs`, `TestManagedRestoreRequiresFilterInputDelivery` and the existing managed client configuration restore case. |
| Operator and owner documentation | Check the documentation checklist above against the changed commands, process protocol and storage and firewall design pages. |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Archive data and path | Run source validation before target staging. Check that source selection does not execute declared programs and is limited by the registered key and object bounds. |
| Captured read view | Verify each read against the open transaction, captured process and connection, original read grant and native record size. Reject writes and stale, malformed or foreign references. |
| Destination authority | Follow the installed version stamp, file identity and authenticated kernel receipt through uncertain publication. Check that a source artifact cannot install credentials, unrelated key data or restart permission. |
| Rejected and incomplete restores | Check both sides of the cutover for partial publication. Verify that the recovery owner keeps control until the outcome is known and that managed delivery refuses required inputs before it creates a candidate. |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `restore-omits-referenced-data.md` | 2026-12-01 | Selected-configuration restore |

## Review Gate

The independent review led to the firewall writer admission, known-empty DNS
lifecycle and rename recovery changes above. An independent Antigravity
reviewer recorded `approve` for design digest `54232f1f6a37` after verifying
the derived decisions, the cited facts and the three departures. Thomas
approved that digest from his terminal on 2026-12-01. The implementation
reached phase 4 and entered independent closure review.

### Independent closure review

Both promoted QEMU cases completed 80 of 80 runs. A replay passed both
promoted cases and the three existing standalone, live and managed restore
controls. The scoped native batch passed, including
`TestNftRestoreKernelReceiptAndBootIsolation` in an isolated Linux network
namespace. The broader `./le test unit config` run hit a pre-existing panic
in `backend_gate_test.go` `walkForAnnotations`, which dereferences the nil
node of a synthetic YANG module root. The run stopped after a separate,
unrelated assertion failure in `TestArtifactSessionNativeEditingForms`.

The selected restore writers use a staged file, a file sync, a rename and a
directory sync. The tree and explicit-file paths converge at
`installBytesChecked`. Stopped ZeFS uses `WriteLock.ReleaseAtomic` and verifies
the installed inode after an uncertain rename barrier. The DNS change log uses
`changeLog.replaceLocked` for both append and eviction. The forced-backup
regression `TestCreateBlobPopulatedKeepsBackupWhenPublicationFails` reproduced
the missing backup at its original path after publication failed. It passed
with the revised writer, along with `TestCreateBlobPopulatedPreservesPreviousBackup`
and `TestBackupReplaceKeepsStoreList` in `job-unit-pkg-89a4350b.log`.

A-4 now has a passing test with the source store already pointing to the new
IRR dataset while the source consumer still enforces the earlier one.
The same run shows ordinary DNS refresh replacing both saved address sets
after the authority returns. The IRR refresh test passed through the real
owner worker in `job-unit-pkg-60bb2bb9.log`, including its release after
accepted completion. Both promoted cases passed again on the rebuilt Ze
`7.3.0-ze` guest after the descriptor and registration changes.

The second review cleared three findings. `viewRestoreSource` validates and
reads the same open artifact under the shared lock. An owner's registration
now drives incumbent enlistment and selects which BGP endpoint to hold.
`docs/architecture/plugin/plugin-system.md` records the approved detached
restore exception in its binding decisions and accompanying description.
The native design check passed after that document change.

## Implementation Summary

### What Was Implemented

- Standalone and daemon restore select the configuration and its required
  saved IRR and DNS records before releasing the backup. `viewRestoreSource`
  checks and reads the same locked descriptor. `RestoreSelectedConfig`
  publishes complete target versions, and `RecoverConfigFilterRestoreBeforeStart`
  uses the installed version to finish or withdraw interrupted work.
- Live restore prepares the participating owners and the full firewall merge.
  Registered owners identify which BGP imports must wait. The daemon confirms
  the kernel switch before releasing those imports, including when the
  configuration text matches the active version.
- Private artifact restore uses the same selection and daemon publication.
  The managed-client path refuses a selection with required filter inputs
  before staging. It continues to accept a selection that needs only its
  configuration text.

### Bugs Found and Fixed

- Forced backup replacement now keeps a durable copy of the predecessor and
  installs the new image in one rename. Both the refused final publication
  and the still-readable predecessor passed in `job-unit-pkg-89a4350b.log`.
- Archive validation and selection now share a descriptor. Both acquisition
  orderings in `TestRestoreValidatesConsumedArtifactDescriptor` and the
  registered-owner admission test passed in `job-unit-pkg-95f19c0d.log`.

### Documentation Updates

The storage and command pages trace the restore to its selection and
publication functions. The transaction and firewall pages document the
cutover, and the plugin system page records the detached-restore schema
exception at `ReadSelectedRestoreSource`. The targeted design check passed.
The repository-wide documentation check reported an unrelated drift between
the live BGP command catalog and the wiki catalog.

The named-file Go style check passed for 85 Go files. The full scoped lint
stopped before analysis because its input fingerprint rejects ignored
compiled YANG Go files pulled in by the current checkout.

The native commit gate found five warnings or errors with no registered
doctor code. The hub now distinguishes unfinished restore settlement from
ordinary firewall updates that fail after settlement. The DNS owner reports
history access failures and clears them on recovery. The focused hub and
domain tests passed in `job-unit-pkg-3fbfdc71.log`. The DNS test for a lost
warning acknowledgment passed in `job-unit-pkg-7c9996d8.log`, and independent
review found no remaining issue in that fix.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|------------------------|----------------|--------|
| approach | The selected source used the inherited check and reopen sequence. | The canonical name could change before the selected bytes were read. | Independent tracing of `viewRestoreSource` and `CheckArtifact`. | Check and read the descriptor acquired under the shared lock. Both replacement orderings passed. |
| approach | The forced backup writer staged the new image but moved the old name away first. | A failed final rename could leave the canonical backup absent. | `TestCreateBlobPopulatedKeepsBackupWhenPublicationFails` reproduced the missing name in `job-unit-pkg-c5d9171e.log`. | Archive the predecessor separately and rename directly over the canonical name. The failure and success tests passed. |
| approach | The detached-restore exception was described without updating the plugin system's binding decision. | The previous decision still read as applying to every detached parser. | Independent comparison with the approved departure row. | Record the exception in the rule and decision rows. The native design check passed. |

## Goal Validation

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Restore the source's filtering policy while the authorities are offline. | Linux guest | The promoted offline case proved source-only BGP acceptance and destination-only rejection, together with the saved firewall sets, on both a fresh and a conflicting target. The promoted offline and live cases each completed 80 of 80 runs. |
| Change live enforcement even when the configuration text matches. | Linux guest and isolated kernel test | The live case checked both policy decisions on the original BGP connection and read back the kernel rules, sets and receipt. `TestNftRestoreKernelReceiptAndBootIsolation` passed on the real Linux kernel. |
| Refuse incomplete inputs before affecting destination policy. | Native restore command test | `TestOfflineRestoreRefusesIncompleteFilterInputs` refused a dangling pointer, wrong digest, missing ASN binding and incomplete DNS and verified the destination store snapshot was identical. |
| Restore only the selected configuration and its inputs. | Native restore command and Linux guest | `TestOfflineRestorePublishesSelectedFilterInputs` retained target data and confirmed source identity and legacy restart permission were absent on the target. The Linux guest retained the independently seeded target sentinel. |
| Select the source's active saved records and let ordinary refresh resume. | Native component tests | `TestBGPIRRBackupSelectsSavedPointerBeforeConsumerNotice` selected the newer saved pointer while the source consumer still enforced its older copy. `TestDomainLiveRestoreResumesRefreshWhenAuthorityReturns` preserved both saved families during an outage, then replaced the stored answers and applied both new sets. Both passed in `job-unit-pkg-89a4350b.log`. `TestIRRLiveRestoreResumesRefreshWhenAuthorityReturns` drove the ordinary worker after accepted completion and saw the restored prefixes through an outage, followed by the new native generation and its exact publication notice. It passed in `job-unit-pkg-60bb2bb9.log`. |

## Blocker

The BGP engine doctor spec names this restore spec twice in its approved
**Design documents** table, in the two rows covering saved inputs and live
config-only activation. It also links here in its full-store recovery notes.
The original approved **Task** links back to the doctor spec, so either
deletion would leave an active citation to a missing file. The unrelated
missing login-identity spec citation is already reported by the
repository-wide check.

`DesignDigest` and `carryChanges` in `internal/le/spec/design` bind the Task
and the table's verdict rationale. `specClosed` in
`internal/le/commit/specmechanisms.go` accepts a closed citation only after
`ClosedIn` can verify the deletion in history. Closure's first commit needs
the live citations repaired before its second commit deletes the spec.

Thomas approved digest `6f0d311bc654` after independent review. The Task now
links to the durable
[BGP graceful-restart permission](../../../docs/architecture/storage-backends.md#bgp-graceful-restart-permission)
section. Commit `87fc1f8dfc` records that approval. Commit `aff2719551` also
repointed both storage architecture decision sources to the original approval.

The BGP doctor spec still waits on the approved route-server grant reference
in the BGP plugins spec's AC-16. The durable citation belongs at the
route-server attachment row under [BGP problems the supplied configuration alone shows](../../../docs/architecture/doctor-and-health-checks.md#bgp-problems-the-supplied-configuration-alone-shows).
Once the BGP doctor spec closes, its references to this restore spec are gone.
