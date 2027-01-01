# Spec: single-owner-reload-reconcile-2-iface-reconcile

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Interface reconciliation acts on stale state in two kernel paths: the 1 Hz carrier resync repairs against a snapshot older than the link worker's last applied transition, and DHCPv6 DAD mistakes an undelivered down-and-up flap for a duplicate address (false RFC 9915 Decline). |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-single-owner-reload-reconcile.md` (Family S3, part 2 of 3).

## Task

**Root cause.** Two interface reconcile paths judge live state against stale or unordered snapshots instead of event-ordered state owned by the link path:

1. `resyncCarrierState` (`internal/component/iface/link_queue.go`) compares acted-on route metric state against a carrier snapshot the rate tracker took on its 1 Hz tick (`SubscribeCollectNotify` in `register.go`). A carrier transition processed by the link worker after the snapshot was taken looks like a contradiction, causing a transient route metric move and a false increment of `ze_iface_carrier_resyncs_total`.
2. `goneWhileUp` (`internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go`) judges an address missing during DAD by calling `iface.ReadAddressState` a second time and draining `w.links`. A down-and-up transition between the two reads whose netlink monitor events have not yet reached `w.links` leaves both reads `up` with nothing to drain, so a unique address deleted by the kernel on link-down is falsely Declined under RFC 9915.

**Goal.**

1. Order carrier resync snapshots against link-worker transitions: capture a monotonic carrier sequence before the rate tracker's `ListInterfaces()` dump and attach it to `linkEventResync`; in `linkEventQueue`, record each interface's last applied carrier sequence and skip any interface in `resyncCarrierState` whose carrier was updated at or after the snapshot sequence (or still has a pending carrier event in the queue).
2. Surface Linux `IFLA_CARRIER_CHANGES` (`unix.IFLA_CARRIER_CHANGES`) from `counterSource.consume` onto `iface.InterfaceInfo` and `iface.AddressState`, and have `v6Worker` record `CarrierChanges` at address install and compare it on DAD reads (`goneDuplicates` / `goneWhileUp`). Any change in `CarrierChanges` proves an undelivered link flap occurred, routing to `noteMove()` instead of Declining.

**Added on 2027-01-01, not designed yet** (handed over by `spec-dataplane-drift-coverage-and-monitoring`, found by reading, not reproduced). A third path judges live state against a config that a commit is replacing:

3. `checkIfaceDrift` (`internal/component/iface/drift.go`) compares the live interfaces with `activeCfg`. A commit runs as separate operations, and the plugin is free between them. Operations such as `remove-address` and `remove-interface` run before `configure-interfaces`, which stores the new config (`internal/component/iface/register.go`). A check that lands between them finds an address or an interface gone that the old config still wants, and reports `missing`. The operator sees `drifted` in `show system drift`. The background check, every 300 seconds by default, raises the warning `doctor-dataplane-drift`, which stays until the next clean check. How often this happens is not measured; it needs a check inside the time of one commit that removes something.
   - Model: the `ipsec` check answers `unavailable` while a Child SA is being installed or removed (`driftReadFailure`, `internal/component/ike/engine/drift_check.go`).
   - Open for the design: which state says that a commit is in progress. It must cover a commit that is rolled back. The plugin already tracks open reloads for its own workers (`members.reloads`, `register.go`).
   - The firewall half is item 10 of `plan/post-release/features/spec-network-services-2-firewall-policyroute-defects.md`, because its window is another one.

**Historical scope split (2026-12-07; superseded on 2026-12-30 by `3c5ba4d6da`):** Under the earlier post-release deferral in effect on 2026-12-07, AC-1 (the owed-apply guard on `reconcileOnRegistryChange`) and AC-2 (unit coverage of VPP-shaped zero-lifetime registered leases) act only on the VPP backend: `owedApply` is set only when a step answers `ErrBackendNotReady` (`applyConfig`, `internal/component/iface/config_apply.go`), which only the VPP backend returns (`internal/plugins/iface/vpp/ifacevpp.go`, `lcp_query.go`), and kept only when `applyOwedConfig` fails after VPP connected. Both, with their tests and the journal row `reconciler-repairs-against-a-stale-snapshot` 2026-10-17, moved to AC-2 and AC-3 of `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`), which already owns VPP address reconciliation. Owner ruling `3c5ba4d6da` (2026-12-30) superseded the post-release VPP deferral so VPP is now supported in the first release alongside the Linux kernel dataplane (`spec-dhcpv6-dad-on-vpp` already landed the VPP half). The ids AC-1 and AC-2 are not renumbered here.

**Why it matters for shipping.** `ze_iface_carrier_resyncs_total` stops false-firing during link flaps, and a DHCPv6 client on a flapping WAN link stops falsely Declining its own unique lease under RFC 9915.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, boundaries
  → Constraint: `ifacedhcp` reads `iface.AddressState` and never imports a backend package; a new fact crosses as a value field.
- [ ] `ai/doors/forwarding.md` - iface ownership, backend split, traps
  → Constraint: interface names go through the shared resolver, so the carrier counter reaches `ifacedhcp` through `ReadAddressState`, never a direct kernel read.
- [ ] `ai/doors/le-tooling.md` - Linux integration test conventions (`//go:build linux`, `userns.Enter`)
  → Constraint: a kernel-backed proof runs under the Linux integration runner, never as a plain unit test.
- [ ] `docs/features/interfaces.md` - DHCPv6 DAD outcome reading (Key Design Decisions)
  → Decision: an address found gone with the link up is declined only when a second read still reports the link up; a device reported down deleted the address with the link, and the next up counts as a move.
- [ ] `docs/architecture/iface/management.md` - carrier event queue and resync design
  → Constraint: carrier events are queued per interface and never dropped; the resync repairs only a definite contradiction.

## Current Behavior (MANDATORY)

Verified at the producers on 2026-11-26, and again at HEAD on 2026-12-07.

**Source files read:**
- [ ] `internal/component/iface/link_queue.go` - `pushCarrier` and `pushResync` push keyed entries with no sequence, and `resyncCarrierState` compares the snapshot's `carrier` map against acted-on metric state with no causal order against carrier events the worker handled.
- [ ] `internal/component/iface/rate.go` - `rateTracker.collect` calls `b.ListInterfaces()` on the 1 Hz ticker goroutine and then notifies every `SubscribeCollectNotify` subscriber with that list.
- [ ] `internal/component/iface/register.go` - the `SubscribeCollectNotify` callback passes the tracker's interface list to `linkQueue.pushResync`.
- [ ] `internal/component/iface/iface.go` & `resolve.go` - `InterfaceInfo` and `AddressState` carry `AddressesRead` and `DADReported` but no `CarrierChanges` / `HasCarrierChanges`; `ReadAddressState` copies `State` and `DADReported` from one `GetInterface` read.
- [ ] `internal/plugins/iface/netlink/counter_linux.go` & `show_linux.go` - `counterSource.consume` parses raw `RTM_GETLINK` replies, and `ListInterfaces` and `readLink` (behind `GetInterface`) copy `CounterGeneration` and `BridgeSTP` from the counter snapshot onto `InterfaceInfo`; `unix.IFLA_CARRIER_CHANGES` (`0x23`) is available in `golang.org/x/sys/unix`.
- [ ] `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` - `goneWhileUp` reads `ReadAddressState` again, checks `later.State` and `w.drainLinks()`, and its own comment names the undelivered down-and-up it misses.

**Behavior to preserve:**
- `resyncCarrierState` still repairs genuine missed events or failed `AddRoute` calls (where no newer carrier event superseded the snapshot) and still increments `ze_iface_carrier_resyncs_total` once per genuine repair.
- `goneWhileUp` still Declines genuine DAD failures where `CarrierChanges` did not change and no link move occurred.
- On backends that do not report `CarrierChanges` (`HasCarrierChanges == false`), `goneWhileUp` preserves its existing two-read fallback.

**Behavior to change:**
- `linkEventQueue` tracks per-interface carrier sequence numbers and `resyncCarrierState` skips interfaces whose carrier state was applied or queued at or after the snapshot's sequence.
- `ifacenetlink` parses `IFLA_CARRIER_CHANGES` into `InterfaceInfo.CarrierChanges` + `HasCarrierChanges`, `ReadAddressState` copies them into `AddressState`, and `v6Worker` compares `CarrierChanges` across install and DAD reads to detect undelivered down+up transitions.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Carrier event queue and 1 Hz resync | `internal/component/iface/link_queue.go` `linkEventQueue`, `pushCarrier`, `pushResync`, `resyncCarrierState`; `internal/component/iface/rate.go` `collect`, `SubscribeCollectNotify` | Coalesces carrier/router events per key and runs a 1 Hz resync from the rate tracker's interface dump | Extends: stamps each resync snapshot with a monotonic sequence taken before `ListInterfaces()` and skips any interface whose worker-applied carrier sequence is at or above that stamp |
| Raw `RTM_GETLINK` attribute reader | `internal/plugins/iface/netlink/counter_linux.go` `counterSource.consume`, `bridgeSTPFromAttrs`; `show_linux.go` `ListInterfaces`, `readLink` | Reads `RTM_GETLINK` attributes directly from the kernel socket alongside `LinkDeserialize` | Extends: extracts `unix.IFLA_CARRIER_CHANGES` (`uint32`) from the same `RTM_GETLINK` message with zero extra syscalls |
| DHCPv6 DAD address state read | `internal/component/iface/resolve.go` `AddressState`, `ReadAddressState`; `internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go` `v6Worker.goneDuplicates`, `goneWhileUp` | Reads addresses and link state twice and drains `w.links` before Declining a gone address | Extends: carries `CarrierChanges` + `HasCarrierChanges` on `AddressState` and treats a changed counter between install and DAD read (or between the two reads) as a link move rather than a duplicate |
| iface owed-apply record | `internal/component/iface/config_apply.go` `applyIsOwed`, `applyOwedConfig`, `reconcileOnRegistryChange` | Defers an apply a not-ready VPP backend refused and replays it on VPP connect; the registry reconcile does not consult it | Does not apply here: its guard (AC-1) acts only on the VPP backend and moved on 2026-12-07 to `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`; VPP is first-release under `3c5ba4d6da`) |

## Data Flow (MANDATORY)

### Entry Point
- Rate tracker `collect()` tick triggering `SubscribeCollectNotify` -> `linkQueue.pushResync`.
- DHCPv6 `v6Worker` DAD poll calling `iface.ReadAddressState` -> `goneDuplicates` -> `goneWhileUp`.

### Transformation Path
1. **Event-ordered carrier resync:** `linkEventQueue` owns a monotonic carrier sequence incremented inside `pushCarrier` and recorded on the queue entry. Before `rateTracker.collect` calls `b.ListInterfaces()`, the rate tracker reads the current carrier sequence through a queue method. When the worker drains a carrier entry, it records the last applied sequence for that interface. When `resyncCarrierState` runs for a resync entry stamped with the snapshot sequence, it skips any interface whose last applied sequence is above the stamp or that has a newer carrier entry pending. Only a genuine contradiction whose link state predates the snapshot is repaired and counted in `ze_iface_carrier_resyncs_total`.
2. **Link change counter on DHCPv6 DAD:** In `counterSource.consume`, a helper parses `unix.IFLA_CARRIER_CHANGES` (`uint32`, 4-byte native-endian payload) from the attributes that follow the `ifinfomsg` header into the counter link record, with a flag saying it was present. The kernel backend's `ListInterfaces` and `readLink` copy them onto `InterfaceInfo.CarrierChanges` / `HasCarrierChanges`, and `ReadAddressState` copies them onto `AddressState`. When `v6Worker` installs addresses, it records the counter and its presence flag from `ReadAddressState`. In `goneDuplicates` / `goneWhileUp`, if `HasCarrierChanges` is true and either the read's counter differs from the one recorded at install (when recorded) or the second read's counter differs from the first, `v6Worker` calls `w.noteMove()` and declines nothing.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `iface` component <-> `ifacenetlink` backend | `InterfaceInfo.CarrierChanges` and `HasCarrierChanges` Go struct fields (`json:"-"`, internal backend read) | Yes, same pattern as `AddressesRead` and `DADReported` |
| `iface` component <-> `ifacedhcp` plugin | `iface.AddressState.CarrierChanges` and `HasCarrierChanges` (in-process; `ifacedhcp` already requires internal mode per `internal/plugins/iface/dhcp/register.go`) | Yes |

### Changed-Wire Census

No network protocol wire format, RPC message, EventBus payload, YANG leaf, or persisted state format changes in this spec.

**Search evidence:** `InterfaceInfo.CarrierChanges` / `HasCarrierChanges` and `AddressState.CarrierChanges` / `HasCarrierChanges` are in-process Go fields carrying kernel `IFLA_CARRIER_CHANGES` from `ifacenetlink` to `ifacedhcp` (`json:"-"` on `InterfaceInfo`, matching `AddressesRead` and `DADReported`). `linkEventQueue` and its sequence are internal to the `iface` component.

### Integration Points
- `linkEventQueue.pushCarrier`, `pushResync`, the worker's carrier drain and `resyncCarrierState`: the per-interface carrier sequence and the resync stamp.
- `rateTracker.collect` and the `SubscribeCollectNotify` callback: the sequence read before the interface dump, carried to `pushResync`.
- `InterfaceInfo`, `AddressState` and `ReadAddressState`: the `CarrierChanges` / `HasCarrierChanges` fields.
- `counterSource.consume`, `ListInterfaces` and `readLink` of the kernel backend: the `IFLA_CARRIER_CHANGES` attribute parse and copy.
- `v6Worker` address install, `goneDuplicates` and `goneWhileUp`: the counter record and comparison.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | `IFLA_CARRIER_CHANGES` rides the existing `counterSource` `RTM_GETLINK` path and `ReadAddressState` |
| No unintended coupling | Yes | `ifacedhcp` reads `iface.AddressState`, never importing `ifacenetlink` |
| No duplicated functionality | Yes | Reuses `counterSource.consume`, `ReadAddressState` and the existing `linkEventQueue` worker |
| Zero-copy preserved where applicable | Yes | Single `uint32` attribute read during existing `RTM_GETLINK` parse; zero extra syscalls |
| Registration over hardcoding, outbound | Yes | No backend name switches; `HasCarrierChanges` flag lets any backend opt in cleanly |
| Registration over hardcoding, inbound | Yes | No interface-name or backend hardcoding |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | Linux reports `IFLA_CARRIER_CHANGES` in every `RTM_GETLINK` reply on the kernels Ze ships | `IFLA_CARRIER_CHANGES` is core rtnetlink since Linux 3.15 | `HasCarrierChanges` stays false and DHCPv6 keeps the two-read fallback, so AC-4 is unproven on that kernel | `TestIntegrationCarrierChangesReadOnLinkFlap` under the Linux integration runner | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | The sequence read and the `ListInterfaces()` dump are not ordered, so a carrier event between them is still judged stale | The resync repairs an interface the worker just moved | The rate tracker reads the sequence BEFORE the dump, so any event after the read has a higher sequence and is skipped |
| R-2 | A skipped interface hides a genuine missed event for one more tick | A failed `AddRoute` repairs one second later | Acceptable: the next tick's snapshot carries a newer stamp and repairs it; AC-3 permits only that delay |
| R-3 | `CarrierChanges` wraps at `2^32` | A wrapped counter reads lower than the recorded one | The comparison is inequality, never ordering, so a wrap still reads as a move |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `SubscribeCollectNotify` racing `pushCarrier` on `linkEventQueue` | -> | `resyncCarrierState` snapshot-sequence guard | `TestCarrierResyncSkipsInterfaceUpdatedAfterSnapshot` (`internal/component/iface/link_queue_test.go`) |
| `v6Worker` DAD poll after undelivered down+up (`IFLA_CARRIER_CHANGES` incremented) | -> | `goneDuplicates` / `goneWhileUp` carrier-change check | `TestDHCPv6UndeliveredDownUpNotDeclined` (`internal/plugins/iface/dhcp/rfc9915_dhcp_v6_attach_linux_test.go`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Moved on 2026-12-07 to `spec-dhcpv6-dad-on-vpp` (`b4da1cec22`, `93dc1db48f`; VPP is first-release under `3c5ba4d6da`) | Owed by AC-2 of `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`) (the owed-apply guard on `reconcileOnRegistryChange`), with its journal row; the id is not renumbered | Nothing here: the kernel criteria stand without it |
| AC-2 | Moved on 2026-12-07 to `spec-dhcpv6-dad-on-vpp` (`b4da1cec22`, `93dc1db48f`; VPP is first-release under `3c5ba4d6da`) | Owed by AC-3 of `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`) (VPP-shaped zero-lifetime registered leases spared by a commit); the id is not renumbered | Nothing here: kernel DHCP, SLAAC and link-local preservation is already landed (`TestIntegrationReconcileKeepsLearnedAddresses`) |
| AC-3 | A carrier event is queued or applied by `linkEventQueue` after the rate tracker began its `ListInterfaces()` snapshot | `resyncCarrierState` skips that interface, keeps the worker-applied route metric and `ze_iface_carrier_resyncs_total` unchanged, and repairs and increments `ze_iface_carrier_resyncs_total` once for any genuine missed carrier transition predating the snapshot | Genuine carrier contradictions whose last worker-applied carrier sequence predates the snapshot sequence (with no newer pending carrier event) remain permitted for resync repair so missed netlink events and failed `AddRoute` calls self-heal |
| AC-4 | On Linux, an interface goes down and back up between `v6Worker` address installation (or first `ReadAddressState`) and the second `ReadAddressState` with netlink monitor events undelivered | `InterfaceInfo.CarrierChanges` and `AddressState.CarrierChanges` increase across the reads with `HasCarrierChanges == true`, and `v6Worker` calls `noteMove()` to treat the missing address as a link move rather than sending a DHCPv6 Decline (RFC 9915) | Backends that do not report `IFLA_CARRIER_CHANGES` (`HasCarrierChanges == false`) remain permitted to use the existing two-read `goneWhileUp` fallback because they expose no carrier-change counter |
| AC-5 | On a genuine duplicate address where `IFLA_CARRIER_CHANGES` is unchanged and the link stays up | `v6Worker` sends the RFC 9915 DHCPv6 Decline for the duplicate address | None for genuine DAD failures on a stable link; every confirmed duplicate address must be Declined under RFC 9915 |
| AC-6 | A drift check of `interface` runs between two operations of a commit that removes an address or an interface (root cause 3; its test is owed at design) | The check answers `unavailable` and says that a commit is in progress. It reports no `missing` for what the commit removed, and the background check raises no `doctor-dataplane-drift`. The next check after the commit, or after its rollback, compares again | A difference that is still there when no commit is in progress is reported as today |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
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

## Subsystems changed

- `internal/component/iface` - the carrier event queue gains a monotonic carrier sequence, the rate tracker reads it before its 1 Hz interface dump and stamps the resync with it, and the resync skips an interface the worker moved at or after the stamp (AC-3); `InterfaceInfo` and `AddressState` gain `CarrierChanges` and `HasCarrierChanges`, and `ReadAddressState` copies them (AC-4).
- `internal/plugins/iface/netlink` - the raw `RTM_GETLINK` attribute reader extracts `IFLA_CARRIER_CHANGES` and the interface reads report it with its presence flag (AC-4).
- `internal/plugins/iface/dhcp` - the DHCPv6 `v6Worker` records the counter at address install and treats a changed counter on a DAD read as a link move, never a Decline (AC-4, AC-5).

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add failing tests `TestCarrierResyncSkipsInterfaceUpdatedAfterSnapshot` and `TestDHCPv6UndeliveredDownUpNotDeclined`.
2. **Phase: (moved)** -- the owed-apply guard and the VPP learned-address proof moved on 2026-12-07 to `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`; `3c5ba4d6da` later restored VPP to the first release), which carries this step.
3. **Phase: Event-ordered carrier resync** -- add monotonic sequence stamping on `linkEventQueue` and `rateTracker.collect`, and skip interfaces updated at/after the snapshot sequence in `resyncCarrierState` (AC-3).
4. **Phase: `IFLA_CARRIER_CHANGES` and DHCPv6 `goneWhileUp`** -- parse `unix.IFLA_CARRIER_CHANGES` in `counterSource.consume`, expose `CarrierChanges`/`HasCarrierChanges` on `InterfaceInfo` and `AddressState`, and check it in `v6Worker` with a Linux `userns.Enter` integration test (AC-4, AC-5).
5. **Phase: Docs** -- in the same work, update the sections the `## Design documents` table names as changed: the carrier event queue section (the sequence stamp, and `CarrierChanges` beside `DADReported`) and the DHCPv6 DAD paragraph (the counter as the evidence of an undelivered flap).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| reconciler-repairs-against-a-stale-snapshot | 2026-08-23 | `resyncCarrierState` judges carrier from a 1 Hz sample |
| reconciler-repairs-against-a-stale-snapshot | 2026-10-19 | `goneWhileUp` misses an undelivered down and up |
| reconciler-repairs-against-a-stale-snapshot | 2027-01-01 | `checkIfaceDrift` compares with the config that a commit is replacing (AC-6) |

## Work Not Done

| Item | Destination | Why |
|------|-------------|-----|
| AC-1: the owed-apply guard on `reconcileOnRegistryChange`, with `TestRegistryReconcileWaitsForOwedApply` and journal row `reconciler-repairs-against-a-stale-snapshot` 2026-10-17 | `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`) (AC-2 there) | Moved on 2026-12-07 (`3c5ba4d6da` later restored VPP to first-release); only the VPP backend leaves an apply owed |
| AC-2: VPP-shaped zero-lifetime registered leases and link-locals spared by a commit, with `TestLearnedAddrSetVPPZeroLifetimeRegisteredLease` | `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`) (AC-3 there) | Moved on 2026-12-07 (`3c5ba4d6da` later restored VPP to first-release); the kernel half is landed |
| Reload-wide pre-autoload verification and registered conformance suite | `spec-single-owner-reload-reconcile-1-tx-conformance` (closed sibling) | Sibling child of the umbrella |
| nftables `NFTA_TABLE_USERDATA` ownership marker and restart reclaim | `plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md` | Sibling child of the umbrella |
| Atomic web form save | `plan/release/fixes/spec-single-owner-reload-reconcile-4-web-form-atomic-save.md` | Sibling child of the umbrella |
| IS-IS old-SystemID LSP purge on `SystemID` change | `plan/post-release/features/spec-single-owner-reload-reconcile-5-isis-identity-purge.md` | Sibling child of the umbrella |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "What crosses a boundary is a self-contained value." | agrees | `CarrierChanges` and `HasCarrierChanges` reach `ifacedhcp` as plain value fields of `AddressState`, copied by `ReadAddressState`; no pointer into backend state crosses. |
| `docs/features/interfaces.md` | Key Design Decisions | the `// Design:` page of the iface component and the DHCP plugin; a page this spec modifies | "Whether the link is up is read from the kernel, not only from link events" | agrees | The carrier-change counter is one more kernel read on the same `GetInterface` answer, and it catches the down-and-up the second read alone misses; the paragraph gains the counter. |
| `docs/architecture/core-design.md` | 14. Interface Management | anchored to the iface component | "The `iface` component (`internal/component/iface/`) manages OS network interfaces through a pluggable backend architecture." | agrees | `IFLA_CARRIER_CHANGES` flows through the existing `Backend` / `InterfaceInfo` / `AddressState` abstractions, with `HasCarrierChanges` false on backends that do not report it. |
| `docs/architecture/iface/logical-name-resolution.md` | Where the resolver lives, and what it returns | the `// Design:` page of `resolve.go` | "`Addresses` and `ReadAddressState` read the addresses too (`GetInterface`) and report that failure." | agrees | `ReadAddressState` copies `CarrierChanges` and `HasCarrierChanges` from the existing `GetInterface` read without adding a new syscall or bypassing the resolver. |
| `docs/architecture/iface/management.md` | Carrier events are queued per interface, never dropped | the `// Design:` page of `link_queue.go`; a page this spec modifies | "Two things read live carrier state now. The worker applies the queued final state, and a resync compares the recorded metric state against the interface list the rate tracker already dumps every second, moving a route only where the two definitely contradict each other." | agrees | Adds a monotonic carrier-event sequence to `linkEventQueue` so `resyncCarrierState` skips interfaces updated at or after the 1 Hz dump started, which narrows "definitely contradict" to a contradiction older than the dump; the page gains the sequence and `CarrierChanges` beside `DADReported`. |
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
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject" | agrees | No command path or pipe operation is added or changed. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is touched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage" | agrees | The BGP restart marker is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a record holding scalar keys beside a nested list renders" | agrees | No command output layout changes; the new fields are `json:"-"` and never rendered. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations" | agrees | BGP peer views are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative" | agrees | No `request interface` command is added; the change only reads kernel carrier state. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added; the counter travels in-process on `AddressState`. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Carrier events stay queued and applied; the sequence only stops the resync from judging a snapshot older than an event the worker already applied, and no event is dropped. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | Plugin boot failure handling is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Bus-filter grants are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG changes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No YANG cache change. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | CLI key handling is untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Managed listener certificates are untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "An authorized operator can commit the first or a later version" | agrees | Fleet web editing is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze refuses to run VPP unmanaged" | agrees | VPP management is untouched; this spec changes kernel paths only. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | VPP restart methods are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a failure, when the VPP process is alive, forwarding continued" | agrees | VPP recovery is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "When VPP could have crashed or stopped forwarding, Ze reflects it" | agrees | VPP failure reflection is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "One timer: the alive test and the loss declaration use the same time" | agrees | VPP loss timing is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "As soon as a loss is declared, Ze makes sure the process is terminal" | agrees | VPP kill and restart are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "has exactly two forms. (1) Inside the single timer" | agrees | VPP recovery forms are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Blackholing during the restart is accepted. Routes are withdrawn" | agrees | VPP withdrawal is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "systemd configuration: Ze cannot be sure that an OS update" | agrees | systemd unit handling is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Two limits. The alive test" | agrees | VPP loss limits are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "Form (1) adopts on the presence of data" | agrees | VPP adoption and the iface background reconcile over VPP are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | VPP recovery bounds are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | VPP retry is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "The VPP loss itself triggers no withdrawal" | agrees | No timer is held or extended; the carrier resync and DAD changes act on kernel state. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-23 | "A process on VPP's API socket whose pidfd does not resolve" | agrees | Foreign VPP process handling is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze's own VPP build is always installed with Ze: no installation" | agrees | VPP packaging is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Ze starts only its own VPP, the one installed with Ze" | agrees | VPP start is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every Ze patch is ported to VPP version 26" | agrees | VPP patches are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "Every appliance image carries Ze's VPP, test images included" | agrees | Appliance images are untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "nFPM stays the tool that assembles the package" | agrees | Packaging is untouched. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | decision of 2026-11-28 | "VPP is post-release. The first release ships the Linux kernel data plane" | agrees | Historical 2026-11-28 deferral superseded on 2026-12-30 by `3c5ba4d6da` (VPP is supported in the first release alongside the Linux kernel dataplane). This spec already kept only kernel work, while its VPP part (AC-1, AC-2) moved to `spec-dhcpv6-dad-on-vpp` and landed (`b4da1cec22`, `93dc1db48f`) |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | BGP FlowSpec encoding is untouched. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | BGP rebuild receipts are untouched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | The resync skip orders a comparison against applied events; it suppresses no route by flap history. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | The worker still applies each carrier event at once; no settle delay is added. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | BGP re-advertisement is untouched. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | BGP link-scope publication is untouched. |

## Design presentation

### What changes
- `linkEventQueue` stamps each 1 Hz resync snapshot with a monotonic carrier sequence read before `ListInterfaces()`, and `resyncCarrierState` skips interfaces whose carrier state the worker updated at or after that sequence.
- `ifacenetlink` reads Linux `IFLA_CARRIER_CHANGES` on the existing `RTM_GETLINK` dump, exposes it on `InterfaceInfo` and `AddressState`, and DHCPv6 `v6Worker` treats a changed counter across install/DAD reads as a link move instead of a duplicate address.
- The VPP part (the owed-apply guard and the zero-lifetime lease proof) moved on 2026-12-07 to `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`; VPP is first-release under `3c5ba4d6da`).

### Before and after
- **Before:** a carrier event arriving during the 1 Hz rate dump caused a false route metric repair and incremented `ze_iface_carrier_resyncs_total`; an undelivered down-and-up between two `ReadAddressState` calls caused DHCPv6 to send a false RFC 9915 Decline.
- **After:** `resyncCarrierState` only repairs genuine contradictions predating the last worker carrier event; `v6Worker` detects undelivered down-and-up flaps via `IFLA_CARRIER_CHANGES` and re-installs via `noteMove()` instead of Declining.

### Alternatives set aside
- **Requiring two consecutive 1 Hz resync ticks to confirm a contradiction:** Rejected in favor of monotonic snapshot sequencing, which is deterministic, adds no 1-second delay to genuine repairs, and eliminates the race structurally rather than widening a polling window.
- **Reading `/sys/class/net/<dev>/carrier_changes` in `ifacedhcp`:** Rejected because `counterSource` already reads the exact `RTM_GETLINK` netlink message (zero extra syscalls, works inside read-only `/sys` namespaces, and stays behind the `iface.Backend` abstraction).

### Documents departed from
None.

### Choices for Thomas
none

## Review Gate

- [ ] `/ze-review` passed on diff
- [ ] `/ze-review-spec` confirmed all acceptance criteria and subsystems

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Producer evidence re-read for every row
- [ ] No code snippets

### Goal Gates (MUST pass)
- [ ] AC-3 to AC-5 each proven by a named test (AC-1 and AC-2 moved)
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

All three defects still occur at HEAD and the design fits `main`. AC-1 and AC-2 have an effect only on the VPP backend, which was previously deferred on 2026-11-28 (superseded on 2026-12-30 by `3c5ba4d6da`, making VPP first-release); leaving the VPP work in `spec-dhcpv6-dad-on-vpp` kept kernel work separated and already landed there (`b4da1cec22`, `93dc1db48f`).

On 2026-12-07 AC-1 and AC-2 moved under the earlier deferral to `spec-dhcpv6-dad-on-vpp` (landed `b4da1cec22`, `93dc1db48f`); `3c5ba4d6da` (2026-12-30) restored VPP to first-release support, and `spec-dhcpv6-dad-on-vpp` already holds the landed VPP half. `ErrBackendNotReady`, the only cause that leaves an apply owed, is returned by the VPP backend alone (`internal/plugins/iface/vpp/ifacevpp.go`, `lcp_query.go`).
