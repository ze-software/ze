# Spec: Restore the filtering inputs with a configuration

| Field | Value |
|-------|-------|
| Status | skeleton |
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
- `docs/architecture/storage-backends.md`, “Restoring a config from an artifact”, describes selection, source validation, candidate promotion and recovery.
- `docs/architecture/irr-owner.md` identifies who publishes and consumes enforced lists. `docs/architecture/firewall/firewall-domain-group.md`, “What earns a write”, explains why an authoritative empty answer and the original expiry matter.

## Existing Mechanisms

| Mechanism | Where | Use in this fix |
|-----------|-------|-----------------|
| Guarded backup and verified selection of an active version | `internal/component/config/storage/backup.go`, `internal/component/config/storage/restore.go` | Read references and their saved inputs from the same artifact. Keep name selection, object integrity checks and mirror-only seeds. |
| Offline promotion and daemon candidate reload | `internal/component/config/storage/cli/cmd_restore.go`, `internal/component/config/storage/cli/data_rpc.go` | Carry the selected inputs through acceptance, preserving existing candidate, rollback and confirmed-commit protections. |
| Private artifact publication | `internal/component/config/cli/artifact_restore.go` | The browser command shares the native restore path. Collect the complete selection while the private source is available. |
| IRR dataset owner | `internal/plugins/irr/datasets.go`, `pkg/zefs/keys.go` | Follow the selected AS-SET's active pointer to its verified dataset, including the source's ASN-to-AS-SET binding when a filter uses a bare ASN. Consumers include BGP and the firewall. Rebuild destination subscriptions through their normal owners. |
| Firewall domain groups | `internal/component/firewall/plugins/domain/cache.go` | Preserve the answer for each referenced group, name and family, with the timestamps its owner uses. Ordinary DNS refresh continues under the restored configuration. |

## Data Flow

Both the standalone command and the running daemon select a configuration from
an artifact. The daemon can take a filesystem path or a private upload token.
A restore for a managed client publishes to the named client's configuration
on its hub. A local daemon restore stages a candidate and applies it through
reload. An offline restore promotes the candidate for the next startup.
Each path needs the same definition of the selected configuration's inputs.

## Design documents

The existing storage contract documents publishing only the selected bytes.
The design review must reconcile that contract with the IRR and DNS owners'
rules for validating and publishing their data. Inventory other persisted
inputs by following configured filters to the values they actually consume.
Record the owner and test for each supported input. The artifact layout and
the interface between the restore coordinator and these owners are open.

## Risks & Assumptions

Existing backups can already carry complete input data. Verify compatibility
against those backups before proposing a format change. Some artifacts are
hand-built seeds, some archives contain several configurations, and some source
filters may never have resolved. A structurally valid archive alone cannot
prove that a referenced dataset is present. The design must establish which of
these conditions the source can distinguish and how a refusal identifies the
affected configuration and reference.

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
| AC-3 | A referenced pointer is dangling, a digest is wrong, a required binding is missing, or the source cannot establish what was enforced. | Identify the configuration and affected reference before applying any part of the restore. A valid recorded empty answer is recoverable. A reference never resolved on the source cannot silently inherit a destination answer. |
| AC-4 | The source has several configurations, unrelated datasets, credentials and a BGP restart marker. | Restore only the selection and its filtering inputs. Preserve destination credentials, identity, unrelated configurations and datasets. The source marker cannot cause the destination to advertise a BGP restart. |
| AC-5 | The running target has identical configuration text and different filter inputs, or a restore races with refresh, fails partway, or is retried. | Success publishes the captured policy even when text matches. A rejection preserves the prior policy. Crash recovery and retry produce a consistent configuration and filter inputs. No intermediate empty or mixed policy becomes active. |
| AC-6 | Restore offline, on a running daemon by path or private token, or for a named managed client. | Preserve the normal selection, promotion and reload semantics of each entry point. A managed restore scopes saved inputs to the client and leaves hub and sibling policy intact. If safe publication is unavailable, report that before changing anything. |
| AC-7 | Restore an existing complete backup, or a configuration-only seed with no external filter inputs. | Both remain usable. A fresh target can enforce the restored policy while the authorities are offline and resume normal refresh when they return. |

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

The recovery outcome above follows the owner's requirement. Before choosing a
storage representation, trace shared datasets on a multi-configuration hub
and prove the live publication boundary with both filter owners. Record how
older backups distinguish a valid empty result from a missing input.

## Implementation Steps

1. Inventory the filter inputs and their owners, document compatibility with existing artifacts, and complete design review.
2. Reproduce the defect at the restore command. Add selection, validation and publication through the existing restore paths.
3. Verify the routing and firewall outcomes, failure recovery, isolation and documented operator commands.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `restore-omits-referenced-data.md` | 2026-12-01 | Selected-configuration restore |

## Review Gate

Design review, implementation and scoped verification are pending.
