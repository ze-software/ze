# Spec: Restore the filtering inputs with a configuration

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Subsystem | config-cli |
| Priority | P1 |
| Release reason | A successful configuration restore can change which routes a router accepts and which addresses its firewall matches. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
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
on the destination. The [BGP doctor spec](../validation/spec-doctor-coverage-6-bgp-engine.md)
owns the local restart marker, including its handling during full-store recovery.

## Current Behavior

| Operator action | What Ze does today |
|-----------------|-------------------|
| `request data backup` | `Backup` walks the persistent store under its guard. The artifact can already contain the IRR datasets and stored firewall DNS answers alongside configuration, credentials and other keys. |
| Restore one configuration | `ReadRestoreSource` checks the artifact, selects the named or unambiguous configuration, reads its active version or file mirror, and returns only its name and bytes. The caller has lost access to the saved filter inputs by the time it stages the configuration. |
| Full-store restore | Replaces the whole store, including saved filter inputs and any stored restart marker. This has a different effect on the destination's identity, credentials and other configurations. |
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
| Managed fetch | `cmd/ze/hub/managed_server.go` `startManagedServer`, `internal/component/plugin/server/managed.go` `handleConfigFetchWithReason` | The hub reads the named client's config bytes and hashes them. Configuration delivery carries either the complete text or a text diff. |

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

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/storage-backends.md` | Design decisions | Configuration restore | uses the active saved filter records in an existing backup | agrees | AC-3 and AC-7 use the saved active records and refuse invalid required inputs before publication. |
| `docs/architecture/storage-backends.md` | Design decisions | BGP graceful restart | Keep the BGP graceful-restart marker beside the database | agrees | The selected restore copies owner-validated filter inputs. The BGP doctor spec owns recovery of the host-local marker. |
| `docs/architecture/storage-backends.md` | Restoring a config from an artifact | Storage selection and authorization | Source selection returns complete owned bytes before the artifact owner lock releases | departs | The complete selection includes the version's captured filter inputs. Source access still ends before target publication. |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | Reload acceptance | The hub promotes a candidate after runtime reload succeeds | agrees | Live restore prepares and verifies its policy under reload acceptance. The active version selects the recovery outcome. |
| `docs/architecture/irr-owner.md` | Stored keys and notices | IRR selection | Which dataset is enforced now | agrees | Resolve a reference through the backed-up active pointer and applicable binding. Use the destination's generation and rebuild its subscriptions. |
| `docs/architecture/firewall/firewall-domain-group.md` | What earns a write | DNS cache | The first answer for a name and family | agrees | Check each configured unit and preserve its original recorded expiry and answer. |
| `docs/architecture/firewall/firewall-domain-group.md` | A group that never resolved is refused at commit | DNS verification | An empty set was rejected as an alternative | departs | A restore can establish that every required answer was recorded and is empty. Publish the empty sets with the rules in one transaction. Refuse a missing answer. |

Complete the derived decision rows when the live publication design names all
its participants. The artifact layout and the interface between the restore
coordinator and the filter owners still need design review.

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
| A-1 | A complete existing backup can supply valid active IRR and DNS records using their current codecs. | `Backup`, IRR `ReadSet`, DNS `store.open` | Restore may need to qualify what an older artifact can recover. | Restore a guarded backup with both owners' production records and independent source and target stores. | unvalidated |
| A-2 | The existing managed transfer cannot carry inputs alongside the selected client configuration. | `startManagedServer`, `handleConfigFetchWithReason` | The design can reuse a scoped transfer if one exists. | Trace the read callback and `config-fetch` response. An equal config hash returns current. | confirmed |
| A-3 | A destination writer guard is insufficient to publish all restored values together. | `ReadKey` serializes access to individual values. | A storage mode with transactional read visibility could simplify the publication design. | Follow the reader and the guarded writer through the tree backend. | confirmed |
| A-4 | The active saved records define a recoverable snapshot for complete earlier backups. | Thomas chose the active saved records as the recovery authority. | A backup would need explicit evidence from the live evaluators. | Demonstrate the chosen behavior with a backup taken before a consumer processes a notice. | confirmed by owner decision |

### Risks

| ID | Risk | Early signal | Mitigation to validate in design |
|----|------|--------------|----------------------------------|
| R-1 | An equal-text restore promotes a version while filters keep their previous inputs. | `reloadConfig` returns at the empty-diff branch. | Require a publication result from affected owners even when the text compares equal. |
| R-2 | A rejected or interrupted restore exposes part of a new policy. | A native key or a firewall owner advances while another participant still holds its previous view. | Account for each reader's visibility, the durable commit point, participant rollback and pre-reload admission failures. Compose recovery with the existing explicit-file publication intent. |
| R-3 | A named-client restore overwrites shared hub policy, or the client fetches configuration without its inputs. | The source references filter inputs and the target can transfer only configuration text. | Prove isolated client delivery and activation or exercise the pre-publication refusal in AC-6. |
| R-4 | A missing or malformed answer is accepted as empty. | An uninitialized DNS record decodes, or an IRR answer has no active pointer. | Distinguish evidence of an authoritative empty answer from absence and verify what a wholly empty group does when the firewall lowers it. |
| R-5 | Inspecting a backup starts a program named in its configuration. | A declared-schema helper invokes external declaration mode. | Use the existing side-effect-free parser with the available schema. Refuse when the available schema cannot establish the references. |

### File publication review

Review each actual writer under `ai/META-DECISIONS.md`, “Code and dependencies.”

| Path | Source evidence | Design consequence |
|------|-----------------|--------------------|
| Live tree key and explicit config file | `treeEncoding.WriteFile` and `WriteConfigFile` use `installBytes`. It syncs a private staged frame, renames it into place, and syncs the destination directory. | Reuse these writes. The active pointer still needs to select the configuration and its complete inputs together. |
| Writable ZeFS target | `writeNewVersionLocked` adds a fresh version entry. `BlobStore.flush` chooses `flushFull` when the guard adds a key. `flushInPlace` can write data and the checksum separately for other mutations. | Include version and inputs in one private publication. Verify the restore reaches the full rename path and cannot succeed through `flushInPlace`. |
| Private-token source | `artifactRestoreConfig` selects through `Owner.ViewSource`. | Read and own the complete selection before releasing the source. |
| Backup creation | `populateBlob` publishes a staged backup through `RenameNoReplace`. Its replacement branch first uses `moveAside`, removing the canonical name before the new rename. | The replacement writer fails the named-file review. The existing backup reader stays read-only. |

## Wiring Test

Back up A with real IRR and DNS answers. Give B conflicting answers for the
same references. Disconnect the authorities, run the operator's config restore,
then observe which routes pass B's filter and which addresses appear in its
firewall sets. Read back the target's active configuration and unrelated data.
Run the same check on an empty destination. A test that merely compares stored
configuration text would pass with the current defect.

## Acceptance Criteria

| AC ID | Input / condition | Expected behavior |
|-------|-------------------|-------------------|
| AC-1 | Restore an IRR-filtered configuration with the authority offline and an absent or conflicting destination dataset. | BGP and firewall consumers enforce the source backup's saved prefixes. A source-only prefix passes an allow-list and a destination-only prefix fails it. Cover explicit AS-SET and bare-ASN references. |
| AC-2 | Restore a firewall domain group with last-good DNS answers while DNS is unavailable. | The firewall receives exactly the captured IPv4 and IPv6 sets according to the owner's outage policy. Original expiry and authoritative empty answers survive. Restore does not renew a TTL. |
| AC-3 | A referenced pointer is dangling, a digest is wrong, a required binding is missing, or the source backup lacks a valid active record for a required reference. | Identify the configuration and affected reference before applying any part of the restore. Recover a valid recorded empty answer. A refusal preserves the destination's active policy. |
| AC-4 | The source has several configurations, unrelated datasets, credentials and a BGP restart marker. | Restore only the selection and its filtering inputs. Preserve destination credentials, identity, unrelated configurations and datasets. The source marker cannot cause the destination to advertise a BGP restart. |
| AC-5 | The running target has identical configuration text and different filter inputs, or a restore races with refresh, fails partway, or is retried. | Success publishes the captured policy even when text matches. A rejection preserves the prior policy. Crash recovery and retry produce a consistent configuration and filter inputs. No intermediate empty or mixed policy becomes active. |
| AC-6 | Restore offline, on a running daemon by path or private token, or for a named managed client. | Preserve the normal selection, promotion and reload semantics of each entry point. A managed restore scopes saved inputs to the client and leaves hub and sibling policy intact. If safe publication is unavailable, report that before changing anything. |
| AC-7 | Restore an existing backup with complete valid active records, or a configuration-only seed with no external filter inputs. | Both remain usable. A fresh target can enforce the restored policy while the authorities are offline and resume normal refresh when they return. |

## 🧪 TDD Test Plan

- Reproduce the current selection loss with a backup containing a referenced dataset, a conflicting destination and an unrelated sentinel. Verify both positive import and isolation. Add missing-record, wrong-digest and known-empty fixtures.
- Extend the existing offline and live restore fixtures. Exercise a rejected reload, a pending candidate, the confirmed-commit window, interruption during publication and retry. Verify the effective policy after each outcome.
- Use independent source and target stores in the IRR and DNS functional tests. Keep the existing same-store restart tests as controls. Prove the new tests fail when only configuration bytes travel.
- Exercise the private-token and managed-client adapters, and a conflicting source restart marker. For a full-store restore, coordinate the on-wire marker control with the BGP doctor spec.

## Subsystems changed

- `internal/component/config/storage/` — select and validate the configuration and its referenced inputs.
- `internal/component/config/storage/cli/` — publish them through the existing offline, daemon and managed-client restore paths.
- `internal/component/config/cli/` — retain the selected inputs across private artifact access.
- `internal/plugins/irr/` — identify and validate the enforced datasets and bindings owned by IRR.
- `internal/component/firewall/plugins/domain/` — identify and validate saved answers for configured domain groups.

### Documentation Update Checklist

- [ ] Update the restore contract in `docs/architecture/storage-backends.md` and the restore modes and failure examples in `docs/guide/command-reference.md`. Describe how to recover a configuration while its IRR or DNS source is offline.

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

### Choices for Thomas

Thomas chose “Restore active saved records and refuse missing or invalid data.”
The active saved records define the recovery authority for an existing backup.
Missing and invalid required inputs refuse before publication.

## Implementation Steps

1. Inventory the filter inputs and their owners, document compatibility with existing artifacts, and complete design review.
2. Reproduce the defect at the restore command. Add selection, validation and publication through the existing restore paths.
3. Verify the routing and firewall outcomes, failure recovery, isolation and documented operator commands.

### Critical Review Checklist

| Review item | What to verify |
|-------------|----------------|
| Named file publication | Follow each changed write to the actual filesystem publisher. Prove atomic rename and both durability barriers, including writable ZeFS targets and the explicit config file. Inject a failure before and after rename and check what a reader can open. |
| Whole policy publication | Observe active config, routing decisions and firewall sets through an equal-text restore, a rejected restore, and an interrupted restore that restarts. Inspect the boundary between the BGP snapshot and the merged firewall apply. |
| Source and target isolation | A valid earlier backup works offline. Missing and invalid inputs name the selected configuration. A named managed client must get a scoped result or a refusal before staging. Verify the hub, siblings and unrelated destination data retain their prior values. |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `restore-omits-referenced-data.md` | 2026-12-01 | Selected-configuration restore |

## Review Gate

Design review, implementation and scoped verification are pending.
