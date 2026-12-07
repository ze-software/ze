# Spec: single-owner-reload-reconcile-2-iface-reconcile

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Interface reconciliation acts on stale state in three paths: a registry change reconciles against an `activeCfg` that VPP refused, the 1 Hz carrier resync repairs against a snapshot older than the link worker's last applied transition, and DHCPv6 DAD mistakes an undelivered down-and-up flap for a duplicate address (false RFC 9915 Decline). |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-single-owner-reload-reconcile.md` (Family S3, part 2 of 3).

## Task

**Root cause.** Three interface reconcile paths judge live state against stale or unordered snapshots instead of event-ordered state owned by the apply/link path:

1. `reconcileOnRegistryChange` (`internal/component/iface/config_apply.go`) loads `activeCfg` and runs `reconcileOnReady` without asking `applyIsOwed()`. While VPP refused the last apply and left it owed, `activeCfg` holds a config the dataplane never received, so every address-registry event targets devices VPP never created and logs a warning per address.
2. `resyncCarrierState` (`internal/component/iface/link_queue.go`) compares acted-on route metric state against a carrier snapshot the rate tracker took on its 1 Hz tick (`SubscribeCollectNotify` in `register.go`). A carrier transition processed by the link worker after the snapshot was taken looks like a contradiction, causing a transient route metric move and a false increment of `ze_iface_carrier_resyncs_total`.
3. `goneWhileUp` (`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`) judges an address missing during DAD by calling `iface.ReadAddressState` a second time and draining `w.links`. A down-and-up transition between the two reads whose netlink monitor events have not yet reached `w.links` leaves both reads `up` with nothing to drain, so a unique address deleted by the kernel on link-down is falsely Declined under RFC 9915.

In addition, AC-5 of the umbrella requires confirming that learned addresses (DHCP, SLAAC, IPv6 link-local, and VPP-shaped zero-lifetime registered leases) are never removed by a commit reconcile. Kernel DHCP/SLAAC/link-local preservation is already landed at HEAD (`learnedAddrSet`, `RegisterLeasedAddresses`, `TestIntegrationReconcileKeepsLearnedAddresses`); this spec adds explicit unit coverage for VPP-shaped zero-lifetime leased addresses and link-locals (`ValidLifetime == 0`, since VPP's `ip_address_details` carries no kernel-style lifetime per `docs/features/interfaces.md` note `[2]`).

**Goal.**

1. Guard `reconcileOnRegistryChange` with `applyIsOwed()`: while an apply is owed, skip the registry reconcile and touch no address until `applyOwedConfig` succeeds (which then reconciles the full desired state including `ownedAddresses()`).
2. Order carrier resync snapshots against link-worker transitions: capture a monotonic carrier sequence before the rate tracker's `ListInterfaces()` dump and attach it to `linkEventResync`; in `linkEventQueue`, record each interface's last applied carrier sequence and skip any interface in `resyncCarrierState` whose carrier was updated at or after the snapshot sequence (or still has a pending carrier event in the queue).
3. Surface Linux `IFLA_CARRIER_CHANGES` (`unix.IFLA_CARRIER_CHANGES`) from `counterSource.consume` (`internal/plugins/iface/netlink/counter_linux.go`) onto `iface.InterfaceInfo` and `iface.AddressState`, and have `v6Worker` (`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`) record `CarrierChanges` at address install and compare it on DAD reads (`goneDuplicates` / `goneWhileUp`). Any increase in `CarrierChanges` proves an undelivered link flap occurred, routing to `noteMove()` instead of Declining.
4. Add unit coverage proving VPP-shaped `AddrInfo` (zero `ValidLifetime`) spares registered leased addresses (`RegisterLeasedAddresses`) and kernel IPv6 link-locals across commits.

**Why it matters for shipping.** A VPP router with an owed apply stops spamming address errors against absent devices; `ze_iface_carrier_resyncs_total` stops false-firing during link flaps; and a DHCPv6 client on a flapping WAN link stops falsely Declining its own unique lease under RFC 9915.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, boundaries
  → Constraint: `ifacedhcp` reads `iface.AddressState` and never imports a backend package; a new fact crosses as a value field.
- [ ] `ai/doors/forwarding.md` - iface ownership, VPP backend limits, traps
  → Constraint: a reconciler never deletes state another owner installed (DHCP leases, SLAAC, link-local), and "A reconcile ran against a config the data plane never received" is the trap AC-1 closes.
- [ ] `ai/doors/le-tooling.md` - Linux integration test conventions (`//go:build linux`, `userns.Enter`)
  → Constraint: a kernel-backed proof runs under the Linux integration runner, never as a plain unit test.
- [ ] `docs/features/interfaces.md` - learned addresses, VPP address lifetimes note `[2]`, `counter-generation`, owed apply
  → Decision: the config owns only its configured addresses; learned and leased addresses survive every commit.
- [ ] `docs/architecture/iface/management.md` - carrier event queue and resync design
  → Constraint: carrier events are queued per interface and never dropped; the resync repairs only a definite contradiction.

## Current Behavior (MANDATORY)

Verified at the producers on 2026-11-26, and again at HEAD on 2026-12-07.

**Source files read:**
- [ ] `internal/component/iface/config_apply.go` - `reconcileOnRegistryChange` calls `reconcileOnReady(cfg, b)` without checking `applyIsOwed()`. `applyConfig` sets `owedApply` only when `applyConfigPass` reports the backend not ready (the VPP backend before it connects), and `applyOwedConfig` replays it. `learnedAddrSet` and `reconcileOnReadyWithJournal` already spare `ValidLifetime > 0`, `leasedAddressSet()`, and unconfigured `fe80::`.
- [ ] `internal/component/iface/link_queue.go` - `pushCarrier` and `pushResync` push keyed entries with no sequence, and `resyncCarrierState` compares the snapshot's `carrier` map against acted-on metric state with no causal order against carrier events the worker handled.
- [ ] `internal/component/iface/rate.go` - `rateTracker.collect` calls `b.ListInterfaces()` on the 1 Hz ticker goroutine and then notifies every `SubscribeCollectNotify` subscriber with that list.
- [ ] `internal/component/iface/register.go` - the `SubscribeCollectNotify` callback passes the tracker's interface list to `linkQueue.pushResync`.
- [ ] `internal/component/iface/iface.go` & `resolve.go` - `InterfaceInfo` and `AddressState` carry `AddressesRead` and `DADReported` but no `CarrierChanges` / `HasCarrierChanges`; `ReadAddressState` copies `State` and `DADReported` from one `GetInterface` read.
- [ ] `internal/plugins/iface/netlink/counter_linux.go` & `show_linux.go` - `counterSource.consume` parses raw `RTM_GETLINK` replies, and `ListInterfaces` copies `CounterGeneration` and `BridgeSTP` from the counter snapshot onto `InterfaceInfo`; `unix.IFLA_CARRIER_CHANGES` (`0x23`) is available in `golang.org/x/sys/unix`.
- [ ] `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` - `goneWhileUp` reads `ReadAddressState` again, checks `later.State` and `w.drainLinks()`, and its own comment names the undelivered down-and-up it misses.
- [ ] `internal/plugins/iface/vpp/query.go` - `fillAddresses` / `addrInfoOf` read `ip.IPAddressDetails`, which carries no lifetime field; VPP has no kernel-style address lifetimes (`docs/features/interfaces.md` note `[2]`).

**Behavior to preserve:**
- `reconcileOnVPPConnected` / `reconcileOnVPPReady` still runs `applyOwedConfig` when VPP connects, and that pass reconciles `ownedAddresses()` automatically.
- `resyncCarrierState` still repairs genuine missed events or failed `AddRoute` calls (where no newer carrier event superseded the snapshot) and still increments `ze_iface_carrier_resyncs_total` once per genuine repair.
- `goneWhileUp` still Declines genuine DAD failures where `CarrierChanges` did not advance and no link move occurred.
- On backends that do not report `CarrierChanges` (`HasCarrierChanges == false`), `goneWhileUp` preserves its existing two-read fallback.

**Behavior to change:**
- `reconcileOnRegistryChange` returns early when `applyIsOwed()` is true.
- `linkEventQueue` tracks per-interface carrier sequence numbers and `resyncCarrierState` skips interfaces whose carrier state was applied or queued at or after the snapshot's sequence.
- `ifacenetlink` parses `IFLA_CARRIER_CHANGES` into `InterfaceInfo.CarrierChanges` + `HasCarrierChanges`, `ReadAddressState` copies them into `AddressState`, and `v6Worker` compares `CarrierChanges` across install and DAD reads to detect undelivered down+up transitions.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| iface owed-apply record | `internal/component/iface/config_apply.go` `applyIsOwed`, `applyOwedConfig`, `owedApply` | Defers an apply refused by a not-ready VPP backend and replays it on VPP connect; not consulted by `reconcileOnRegistryChange` | Extends: `reconcileOnRegistryChange` checks `applyIsOwed()` before calling `reconcileOnReady` |
| Learned-address and leased-address sparing | `internal/component/iface/config_apply.go` `learnedAddrSet`, `addrLearned`, `reconcileOnReadyWithJournal`; `internal/component/iface/address_owner.go` `RegisterLeasedAddresses`, `leasedAddressSet` | Spares finite-lifetime addresses (SLAAC, kernel DHCP), `RegisterLeasedAddresses` entries (finite or infinite, backend-agnostic), and unconfigured IPv6 link-locals; proven on kernel by `TestIntegrationReconcileKeepsLearnedAddresses` | Extends: adds unit proof for VPP-shaped zero-lifetime `AddrInfo` with `RegisterLeasedAddresses` and `fe80::` (VPP carries no kernel-style lifetime in `ip_address_details`) |
| Carrier event queue and 1 Hz resync | `internal/component/iface/link_queue.go` `linkEventQueue`, `pushCarrier`, `pushResync`, `resyncCarrierState`; `internal/component/iface/rate.go` `collect`, `SubscribeCollectNotify` | Coalesces carrier/router events per key and runs a 1 Hz resync from the rate tracker's interface dump | Extends: stamps each resync snapshot with a monotonic sequence taken before `ListInterfaces()` and skips any interface whose worker-applied carrier sequence is at or above that stamp |
| Raw `RTM_GETLINK` attribute reader | `internal/plugins/iface/netlink/counter_linux.go` `counterSource.consume`, `bridgeSTPFromAttrs`; `show_linux.go` `ListInterfaces`, `GetInterface` | Reads `RTM_GETLINK` attributes directly from the kernel socket alongside `LinkDeserialize` | Extends: extracts `unix.IFLA_CARRIER_CHANGES` (`uint32`) from the same `RTM_GETLINK` message with zero extra syscalls |
| DHCPv6 DAD address state read | `internal/component/iface/resolve.go` `AddressState`, `ReadAddressState`; `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` `v6Worker.goneDuplicates`, `goneWhileUp` | Reads addresses and link state twice and drains `w.links` before Declining a gone address | Extends: carries `CarrierChanges` + `HasCarrierChanges` on `AddressState` and treats an advanced counter between install and DAD read (or between the two reads) as a link move rather than a duplicate |

## Data Flow (MANDATORY)

### Entry Point
- `RegisterOwnedAddresses` / `UnregisterOwnedAddresses` triggering `reconcileOnRegistryChange`.
- Rate tracker `collect()` tick triggering `SubscribeCollectNotify` -> `linkQueue.pushResync`.
- DHCPv6 `v6Worker` DAD poll calling `iface.ReadAddressState` -> `goneDuplicates` -> `goneWhileUp`.

### Transformation Path
1. **Owed-apply guard:** `reconcileOnRegistryChange` returns before loading/reconciling `activeCfg` while `applyIsOwed()` reports an owed apply. When VPP later connects, `applyOwedConfig` applies the deferred config and reconciles the live `ownedAddresses()` snapshot in one pass.
2. **Event-ordered carrier resync:** `linkEventQueue` owns a monotonic carrier sequence incremented inside `pushCarrier` and recorded on the queue entry. Before `rate.go` calls `b.ListInterfaces()`, the rate tracker reads the current carrier sequence through a queue method. When the worker drains a carrier entry, it records the last applied sequence for that interface. When `resyncCarrierState` runs for a resync entry stamped with the snapshot sequence, it skips any interface whose last applied sequence is above the stamp or that has a newer carrier entry pending. Only a genuine contradiction whose link state predates the snapshot is repaired and counted in `ze_iface_carrier_resyncs_total`.
3. **Link change counter on DHCPv6 DAD:** In `counterSource.consume`, a helper parses `unix.IFLA_CARRIER_CHANGES` (`uint32`, 4-byte native-endian payload) from the attributes that follow the `ifinfomsg` header into the counter link record, with a flag saying it was present. `show_linux.go` copies them onto `InterfaceInfo.CarrierChanges` / `HasCarrierChanges`, and `ReadAddressState` copies them onto `AddressState`. When `v6Worker` installs addresses, it records the counter and its presence flag from `ReadAddressState`. In `goneDuplicates` / `goneWhileUp`, if `HasCarrierChanges` is true and either the read's counter differs from the one recorded at install (when recorded) or the second read's counter differs from the first, `v6Worker` calls `w.noteMove()` and declines nothing.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `iface` component <-> `ifacenetlink` backend | `InterfaceInfo.CarrierChanges` and `HasCarrierChanges` Go struct fields (`json:"-"`, internal backend read) | Yes, same pattern as `AddressesRead` and `DADReported` |
| `iface` component <-> `ifacedhcp` plugin | `iface.AddressState.CarrierChanges` and `HasCarrierChanges` (in-process; `ifacedhcp` already requires internal mode per `internal/plugins/iface/dhcp/register.go`) | Yes |

### Changed-Wire Census

No network protocol wire format, RPC message, EventBus payload, YANG leaf, or persisted state format changes in this spec.

**Search evidence:** `InterfaceInfo.CarrierChanges` / `HasCarrierChanges` and `AddressState.CarrierChanges` / `HasCarrierChanges` are in-process Go fields carrying kernel `IFLA_CARRIER_CHANGES` from `ifacenetlink` to `ifacedhcp` (`json:"-"` on `InterfaceInfo`, matching `AddressesRead` and `DADReported`). `reconcileOnRegistryChange` and `linkEventQueue` are internal to `internal/component/iface`.

### Integration Points
- `internal/component/iface/config_apply.go`: `reconcileOnRegistryChange` guard.
- `internal/component/iface/link_queue.go`, `rate.go`, `register.go`: monotonic carrier snapshot sequence.
- `internal/component/iface/iface.go`, `resolve.go`: `CarrierChanges` / `HasCarrierChanges` fields.
- `internal/plugins/iface/netlink/counter_linux.go`, `show_linux.go`: `IFLA_CARRIER_CHANGES` attribute parse.
- `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`: `CarrierChanges` check in `v6Worker`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | `IFLA_CARRIER_CHANGES` rides the existing `counterSource` `RTM_GETLINK` path and `ReadAddressState` |
| No unintended coupling | Yes | `ifacedhcp` reads `iface.AddressState`, never importing `ifacenetlink` |
| No duplicated functionality | Yes | Reuses `applyIsOwed()`, `counterSource.consume`, and `RegisterLeasedAddresses` |
| Zero-copy preserved where applicable | Yes | Single `uint32` attribute read during existing `RTM_GETLINK` parse; zero extra syscalls |
| Registration over hardcoding, outbound | Yes | No backend name switches; `HasCarrierChanges` flag lets any backend opt in cleanly |
| Registration over hardcoding, inbound | Yes | No interface-name or backend hardcoding |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Linux reports `IFLA_CARRIER_CHANGES` in every `RTM_GETLINK` reply on the kernels Ze ships | `IFLA_CARRIER_CHANGES` is core rtnetlink since Linux 3.15 | `HasCarrierChanges` stays false and DHCPv6 keeps the two-read fallback, so AC-4 is unproven on that kernel | `TestIntegrationCarrierChangesReadOnLinkFlap` under the Linux integration runner | unvalidated |
| A-2 | An owed apply exists only while the VPP backend is not connected | `applyConfig` sets `owedApply` only when `applyConfigPass` reports deferral, which the VPP backend does before connect | A kernel deferral would also skip registry reconciles until the apply runs, which is still correct: the dataplane has not received `activeCfg` | `TestRegistryReconcileWaitsForOwedApply` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | The sequence read and the `ListInterfaces()` dump are not ordered, so a carrier event between them is still judged stale | The resync repairs an interface the worker just moved | The rate tracker reads the sequence BEFORE the dump, so any event after the read has a higher sequence and is skipped |
| R-2 | A skipped interface hides a genuine missed event for one more tick | A failed `AddRoute` repairs one second later | Acceptable: the next tick's snapshot carries a newer stamp and repairs it; AC-3 permits only that delay |
| R-3 | `CarrierChanges` wraps at `2^32` | A wrapped counter reads lower than the recorded one | The comparison is inequality, never ordering, so a wrap still reads as a move |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `RegisterOwnedAddresses` while `applyIsOwed()` is true | -> | `reconcileOnRegistryChange` early return | `TestRegistryReconcileWaitsForOwedApply` (`internal/component/iface/config_apply_deferred_test.go`) |
| `SubscribeCollectNotify` racing `pushCarrier` on `linkEventQueue` | -> | `resyncCarrierState` snapshot-sequence guard | `TestCarrierResyncSkipsInterfaceUpdatedAfterSnapshot` (`internal/component/iface/link_queue_test.go`) |
| `v6Worker` DAD poll after undelivered down+up (`IFLA_CARRIER_CHANGES` incremented) | -> | `goneDuplicates` / `goneWhileUp` carrier-change check | `TestDHCPv6UndeliveredDownUpNotDeclined` (`internal/plugins/iface/dhcp/rfc9915_dhcp_v6_attach_linux_test.go`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | VPP refuses an apply (leaving `applyIsOwed() == true`), then an owned-address registry event triggers `reconcileOnRegistryChange` | `reconcileOnRegistryChange` returns immediately leaving the owed-apply record intact and issuing zero backend calls; once VPP connects and `applyOwedConfig` succeeds, that pass applies the deferred config together with the current `ownedAddresses()` snapshot | Registry-triggered reconciles when `applyIsOwed() == false` remain permitted to run `reconcileOnReady` immediately because the dataplane already holds `activeCfg` |
| AC-2 | DHCP, SLAAC, IPv6 link-local, and VPP-shaped zero-lifetime registered leased addresses (`ValidLifetime == 0` via `RegisterLeasedAddresses`) exist on an enabled unit and a commit runs | The commit keeps every DHCP, SLAAC, unconfigured IPv6 link-local, and registered leased address (including zero-lifetime VPP-shaped leases) on the unit while removing any dropped configured address | Learned addresses (finite-lifetime DHCP/SLAAC), unconfigured `fe80::` link-locals, and `RegisterLeasedAddresses` entries remain permitted on the unit because Ze owns only configured addresses; dropped configured addresses have no permitted survivors |
| AC-3 | A carrier event is queued or applied by `linkEventQueue` after the rate tracker began its `ListInterfaces()` snapshot | `resyncCarrierState` skips that interface, keeps the worker-applied route metric and `ze_iface_carrier_resyncs_total` unchanged, and repairs and increments `ze_iface_carrier_resyncs_total` once for any genuine missed carrier transition predating the snapshot | Genuine carrier contradictions whose last worker-applied carrier sequence predates the snapshot sequence (with no newer pending carrier event) remain permitted for resync repair so missed netlink events and failed `AddRoute` calls self-heal |
| AC-4 | On Linux, an interface goes down and back up between `v6Worker` address installation (or first `ReadAddressState`) and the second `ReadAddressState` with netlink monitor events undelivered | `InterfaceInfo.CarrierChanges` and `AddressState.CarrierChanges` increase across the reads with `HasCarrierChanges == true`, and `v6Worker` calls `noteMove()` to treat the missing address as a link move rather than sending a DHCPv6 Decline (RFC 9915) | Backends that do not report `IFLA_CARRIER_CHANGES` (`HasCarrierChanges == false`) remain permitted to use the existing two-read `goneWhileUp` fallback because they expose no carrier-change counter |
| AC-5 | On a genuine duplicate address where `IFLA_CARRIER_CHANGES` is unchanged and the link stays up | `v6Worker` sends the RFC 9915 DHCPv6 Decline for the duplicate address | None for genuine DAD failures on a stable link; every confirmed duplicate address must be Declined under RFC 9915 |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestRegistryReconcileWaitsForOwedApply` | `internal/component/iface/config_apply_deferred_test.go` | AC-1 | |
| `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` | `internal/component/iface/reconcile_learned_test.go` | AC-2 | |
| `TestCarrierResyncSkipsInterfaceUpdatedAfterSnapshot` | `internal/component/iface/link_queue_test.go` | AC-3 | |
| `TestCarrierChangesFromAttrs` | `internal/plugins/iface/netlink/counter_linux_test.go` | AC-4 | |
| `TestDHCPv6UndeliveredDownUpNotDeclined` | `internal/plugins/iface/dhcp/rfc9915_dhcp_v6_attach_linux_test.go` | AC-4, AC-5 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `IFLA_CARRIER_CHANGES` (`uint32`) | `0..4294967295` (equality comparison handles uint32 wrap) | `0xFFFFFFFF` -> wraps to `0`, still unequal | N/A (unsigned) | N/A (truncated attribute < 4 bytes ignored with `HasCarrierChanges = false`) |

### Functional / Integration Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `TestIntegrationCarrierChangesReadOnLinkFlap` (`//go:build linux`, `userns.Enter`) | `internal/plugins/iface/netlink/counter_integration_linux_test.go` | Real Linux veth down+up increments `InterfaceInfo.CarrierChanges` read through `GetInterface` / `ReadAddressState` (AC-4) | |
| `iface-link-flap-during-commit` (existing QEMU `.ci`) | `test/plugin/iface-link-flap-during-commit.ci` | Proves `ze_iface_carrier_resyncs_total` stays 0 across 6 commit-overlapping flap rounds (AC-3) | |

### Interop Tests (Scope: config)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | Host kernel / local reconciler correctness only; no wire change to DHCPv6 message encoding | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add failing tests `TestRegistryReconcileWaitsForOwedApply`, `TestCarrierResyncSkipsInterfaceUpdatedAfterSnapshot`, `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease`, and `TestDHCPv6UndeliveredDownUpNotDeclined`.
2. **Phase: Owed-apply guard and VPP learned-address proof** -- make `reconcileOnRegistryChange` return while `applyIsOwed()` is true and verify AC-1 and AC-2.
3. **Phase: Event-ordered carrier resync** -- add monotonic sequence stamping on `linkEventQueue` and `rate.go` `collect()`, and skip interfaces updated at/after the snapshot sequence in `resyncCarrierState` (AC-3).
4. **Phase: `IFLA_CARRIER_CHANGES` and DHCPv6 `goneWhileUp`** -- parse `unix.IFLA_CARRIER_CHANGES` in `counter_linux.go`, expose `CarrierChanges`/`HasCarrierChanges` on `InterfaceInfo` and `AddressState`, and check it in `v6Worker` (`dhcp_v6_attach_linux.go`) with Linux `userns.Enter` integration test (AC-4, AC-5).
5. **Phase: Docs** -- update `docs/architecture/iface/management.md` ("Carrier events are queued per interface, never dropped") and `docs/features/interfaces.md` (`ReadAddressState` / DAD flap evidence) in the same work.

## Files to Modify
- `internal/component/iface/config_apply.go`
- `internal/component/iface/config_apply_deferred_test.go`
- `internal/component/iface/reconcile_learned_test.go`
- `internal/component/iface/link_queue.go`
- `internal/component/iface/link_queue_test.go`
- `internal/component/iface/rate.go`
- `internal/component/iface/register.go`
- `internal/component/iface/iface.go`
- `internal/component/iface/resolve.go`
- `internal/plugins/iface/netlink/counter_linux.go`
- `internal/plugins/iface/netlink/counter_linux_test.go`
- `internal/plugins/iface/netlink/counter_integration_linux_test.go`
- `internal/plugins/iface/netlink/show_linux.go`
- `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`
- `internal/plugins/iface/dhcp/rfc9915_dhcp_v6_attach_linux_test.go`
- `docs/architecture/iface/management.md`
- `docs/features/interfaces.md`

## Files to Create
- None.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| reconciler-repairs-against-a-stale-snapshot | 2026-08-23 | `resyncCarrierState` judges carrier from a 1 Hz sample |
| reconciler-repairs-against-a-stale-snapshot | 2026-10-17 | `reconcileOnRegistryChange` ignores `applyIsOwed` |
| reconciler-repairs-against-a-stale-snapshot | 2026-10-19 | `goneWhileUp` misses an undelivered down and up |

## Work Not Done

Sibling children of `plan/release/fixes/spec-single-owner-reload-reconcile.md`:
- `plan/release/fixes/spec-single-owner-reload-reconcile-1-tx-conformance.md` (reload-wide pre-autoload verification and registered conformance suite)
- `plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md` (nftables `NFTA_TABLE_USERDATA` ownership marker and restart reclaim)
- `plan/release/fixes/spec-single-owner-reload-reconcile-4-web-form-atomic-save.md` (atomic web form save)
- `plan/post-release/features/spec-single-owner-reload-reconcile-5-isis-identity-purge.md` (IS-IS old-SystemID LSP purge on `SystemID` change)

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A config change is a transaction of stream events (verify, apply, rollback) that each plugin answers for its own roots (`docs/architecture/config/transaction-protocol.md`)." | agrees | `reconcileOnRegistryChange` defers owned-address reconcile while an owed config apply has not yet reached the backend, and carrier/DHCPv6 reconcile stays aligned with kernel state. |
| `docs/features/interfaces.md` | Key Design Decisions | the `// Design:` page of `config_apply.go`, `reconcile_learned_test.go`, `rate.go`, `register.go`, `iface.go`, `counter_linux.go`, `show_linux.go`, `dhcp_v6_attach_linux.go`; a page this spec modifies | "The config owns its addresses, not every address on the unit." | agrees | Extends unit proofs to cover VPP-shaped zero-lifetime registered leases and adds `IFLA_CARRIER_CHANGES` to `InterfaceInfo` / `AddressState` so DHCPv6 avoids false Declines on missed carrier flaps. |
| `docs/architecture/core-design.md` | 14. Interface Management | anchored to `config_apply.go`, `register.go`, `iface.go` | "The `iface` component (`internal/component/iface/`) manages OS network interfaces through a pluggable backend architecture." | agrees | `IFLA_CARRIER_CHANGES` flows through the existing `Backend` / `InterfaceInfo` / `AddressState` abstractions, with `HasCarrierChanges` false on backends that do not report it. |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | the `// Design:` page of `resolve.go`; anchored to `config_apply.go`, `register.go`, `iface.go`, `resolve.go`, `show_linux.go` | "`Addresses` and `ReadAddressState` read the addresses too (`GetInterface`) and report that failure." | agrees | `ReadAddressState` copies `CarrierChanges` and `HasCarrierChanges` from the existing `GetInterface` read without adding a new syscall or bypassing the resolver. |
| `ai/doors/forwarding.md` | Traps | the door covering `internal/component/iface/*`, `internal/plugins/iface/netlink/*`, `internal/plugins/iface/dhcp/*` | "**A reconcile ran against a config the data plane never received** while a VPP apply was still owed (`plan/journal/reconciler-repairs-against-a-stale-snapshot.md`)." | agrees | This spec closes that trap, plus the carrier resync and DHCPv6 carrier-change defects under the same journal class. |
| `docs/architecture/iface/management.md` | Carrier events are queued per interface, never dropped | the `// Design:` page of `link_queue.go`, `link_queue_test.go`; anchored to `register.go`, `iface.go`, `resolve.go`; a page this spec modifies | "Two things read live carrier state now. The worker applies the queued final state, and a resync compares the recorded metric state against the interface list the rate tracker already dumps every second, moving a route only where the two definitely contradict each other." | agrees | Adds a monotonic carrier-event sequence to `linkEventQueue` so `resyncCarrierState` skips interfaces updated at or after the 1 Hz dump started, which narrows "definitely contradict" to a contradiction older than the dump; the page gains the sequence and `CarrierChanges` beside `DADReported`. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device" | agrees | `ze init` device claiming is untouched. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an" | agrees | The `ze init --confirm` prompt is untouched. |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | No interface command is added; the carrier and DAD changes act only on kernel state the daemon already reads. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures" | agrees | The kernel-on-VPP commit refusal is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a" | agrees | The data-plane mismatch verdict is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a" | agrees | The VPP firewall verifier is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane" | agrees | `interface backend` keeps its `kernel` / `vpp` values; the new counter is reported by the kernel backend under the plane it already names. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | BGP next-hop policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | BGP next-hop policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | BGP export chain compilation is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | BGP export chain folding is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP explicit next-hop support is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | BGP originated-route next-hop handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | The implied-filter seam is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of" | agrees | No startup refusal is added; every change is a runtime reconcile or a DAD judgement. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | Start-time mismatch handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | Interfaces stay an essential service that holds the boot; the change alters no boot classification. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | `interface` and `iface-dhcp` keep their management-plane declarations; the change alters none. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | The BGP reactor's peer list is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | BGP peer failure reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | BGP neighbour retry is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | Firewall address leaf-lists are untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS ingress handling is untouched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command" | agrees | External query mode is untouched. |

## Design presentation

### What changes
- `reconcileOnRegistryChange` skips while `applyIsOwed()` is true so it never reconciles against an `activeCfg` VPP never received.
- `linkEventQueue` stamps each 1 Hz resync snapshot with a monotonic carrier sequence read before `ListInterfaces()`, and `resyncCarrierState` skips interfaces whose carrier state the worker updated at or after that sequence.
- `ifacenetlink` reads Linux `IFLA_CARRIER_CHANGES` on the existing `RTM_GETLINK` dump, exposes it on `InterfaceInfo` and `AddressState`, and DHCPv6 `v6Worker` treats an increased counter across install/DAD reads as a link move instead of a duplicate address.
- `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` proves VPP-shaped zero-lifetime leased addresses registered with `RegisterLeasedAddresses` and kernel IPv6 link-locals survive commit reconciliation.

### Before and after
- **Before:** An owned-address event while VPP owed an apply reconciled against absent VPP devices; a carrier event arriving during the 1 Hz rate dump caused a false route metric repair and incremented `ze_iface_carrier_resyncs_total`; an undelivered down-and-up between two `ReadAddressState` calls caused DHCPv6 to send a false RFC 9915 Decline.
- **After:** Registry reconcile waits until `applyOwedConfig` succeeds; `resyncCarrierState` only repairs genuine contradictions predating the last worker carrier event; `v6Worker` detects undelivered down-and-up flaps via `IFLA_CARRIER_CHANGES` and re-installs via `noteMove()` instead of Declining.

### Alternatives set aside
- **Reconciling against `owedApply.previous` in `reconcileOnRegistryChange`:** Rejected because the dataplane is not yet converged on the committed config and may not even have a connected VPP channel; skipping until `applyOwedConfig` succeeds matches AC-1 and guarantees `ownedAddresses()` is applied in the exact pass that brings the dataplane current.
- **Requiring two consecutive 1 Hz resync ticks to confirm a contradiction:** Rejected in favor of monotonic snapshot sequencing, which is deterministic, adds no 1-second delay to genuine repairs, and eliminates the race structurally rather than widening a polling window.
- **Reading `/sys/class/net/<dev>/carrier_changes` in `ifacedhcp`:** Rejected because `counterSource` already reads the exact `RTM_GETLINK` netlink message (zero extra syscalls, works inside read-only `/sys` namespaces, and stays behind the `iface.Backend` abstraction).

### Documents departed from
None.

### Choices for Thomas
none

## Review Gate

- [ ] `/ze-review` passed on diff
- [ ] `/ze-review-spec` confirmed all acceptance criteria and files

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Producer evidence re-read for every row
- [ ] No code snippets

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-5 each proven by a named test
- [ ] Wiring Test table complete
- [ ] Targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/iface/`, `./le test unit pkg path ./internal/plugins/iface/netlink/`, `./le test unit pkg path ./internal/plugins/iface/dhcp/`, and `./le test integration iface` / QEMU run for `iface-link-flap-during-commit.ci`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Linux integration test using `//go:build linux` + `userns.Enter`

### Closure
- [ ] Owned journal rows marked `fixed:` with commit and test evidence

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | ab1b1789a4 |
| Verdict | CURRENT |
| Evidence | `internal/component/iface/config_apply.go` `reconcileOnRegistryChange` still calls `reconcileOnReady` with no `applyIsOwed` check |
| Evidence | `internal/component/iface/link_queue.go` `pushCarrier` and `pushResync` carry no sequence, and `resyncCarrierState` judges the snapshot alone |
| Evidence | No Go file under `internal/` reads `IFLA_CARRIER_CHANGES`, and `goneWhileUp` in `dhcp_v6_attach_linux.go` still names the undelivered down-and-up it misses |

All three defects still occur at HEAD and the design fits `main`. AC-1 and AC-2 have an effect only on the VPP backend, which is post-release; they stay here because AC-1 is one guard in the shared `iface` component and AC-2 is test coverage only, and the release owes nothing of VPP beyond them.
