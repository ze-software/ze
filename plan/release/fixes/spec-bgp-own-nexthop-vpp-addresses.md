# Spec: bgp-own-nexthop-vpp-addresses

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | VPP is a first-release dataplane; today `announceLocalAddresses` (`internal/component/bgp/reactor/local_addresses.go`) reads only Linux kernel addresses via `readInstanceAddresses` (`reactor_address_watch.go`), so the address of a VPP interface with no Linux side never reaches `bgp:local-addresses` or `bgp-rib`'s `isSelfNextHop` (`internal/component/bgp/plugins/rib/rib_self_nexthop.go`), allowing an own VPN route naming that address to enter its source VRF (`RFC 7611 Section 2.1`) and leaving interface-address self-next-hop refusal (`RFC 4271 Section 5.1.3`) incomplete on VPP. |
| RFC gaps | RFC7611-2.1-1, RFC4271-5.1.3-2 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`bgp-rib` refuses to elect a route whose next hop is one of this router's own addresses (`isSelfNextHop` in `internal/component/bgp/plugins/rib/rib_self_nexthop.go`), enforcing both RFC 4271 Section 5.1.3 (do not install a route with this speaker as its next hop) and RFC 7611 Section 2.1 (do not accept an own VPN route back into its source VRF even without a matching `ORIGINATOR_ID`).

Today, the reactor publishes `bgp:local-addresses` (`announceLocalAddresses` and `announceChangedAddresses` in `internal/component/bgp/reactor/local_addresses.go`) solely from `readInstanceAddresses` (`internal/component/bgp/reactor/reactor_address_watch.go`), which calls `network.InterfacePrefixes` / `network.InterfacePrefixesInInstance` over the Linux kernel address table. When `interface backend vpp` is active, an address configured on a VPP interface that has no Linux side (no LCP mirror in Ze's namespace) never appears in the Linux table and therefore never reaches `bgp:local-addresses`. As a result, `bgp-rib` learns such an address only if a BGP session binds it as `peerMeta.LocalAddress`; an own VPN route naming any other VPP-only address can enter its source VRF, and an ordinary route naming that VPP-only address as next hop is not refused by `bgp-rib`.

**Goal:** Deliver VPP interface addresses (per network instance, excluding link-local unicast just as `routerAddresses` does today, and keeping both internal and forked `bgp-rib` in sync across starts, changes, reloads, and plugin restarts) into `bgp:local-addresses` without importing `iface/vpp` from the BGP reactor, preserving `RFC 4271 Section 5.1.3` and `RFC 7611 Section 2.1` on the VPP dataplane as on the kernel dataplane.

**Open questions for the `design` phase:**
- Which layer owns the VPP-only address source and change signal: a seam in `internal/core/network` registered by `internal/component/iface` / `internal/plugins/iface/vpp` (parallel to `network.RegisterNeighborTable` and `network.RegisterAddressOwedInInstance`), or widening `network.InterfacePrefixesInInstance` / a separate dataplane address reader so listener binding (`reactor_address_watch.go`) does not mistakenly try to bind TCP sockets on Linux for VPP-only addresses that have no Linux side?
- Should VPP address discovery read live VPP state (`IPAddressDump` in `internal/plugins/iface/vpp`), or a snapshot maintained by the VPP backend across apply/reconcile/restart, and how are VPP-table-to-network-instance mappings kept exact when VRF tables change or VPP restarts?
- What happens when VPP cannot be read (transient disconnect, crash, or restart): preserve the last announced per-instance set and warn the operator, matching `readLocalAddressesLocked` today?
- Does `routerAddresses` keep merging kernel and VPP addresses into one per-instance list in `bgp:local-addresses`, and must `bgp-rib` stay unchanged (receiving both halves through the existing event)?
- Are VPP-only addresses also relevant to RFC 4271 Section 6.3 receive-side `NEXT_HOP` validation on `session_next_hop.go` (`receiveNextHopScope`), or strictly to `bgp:local-addresses` / `isSelfNextHop` in this spec? Confirm at design time before splitting or expanding.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide registration, process-boundary, and `ze_vpp` / `ze_bgp` compile-tag boundaries
  → Constraint: `internal/component/bgp` must not import `internal/plugins/iface/vpp` or `internal/component/iface`; any seam between them must live in `internal/core/network` or the bus and survive a forked `bgp-rib` process and a build without `ze_vpp`.
- [ ] `docs/architecture/bgp/interface-event-reactions.md` - documents `bgp:local-addresses`, kernel address watching, and currently states that VPP interfaces with no Linux side are absent from the event
  → Decision: `bgp-rib` has no address watch of its own and receives every instance's non-link-local interface addresses via `bgp:local-addresses` at start, on change, on reload, and on plugin replacement.
  → Constraint: An address read failure retains the previously announced addresses for that instance rather than emitting an empty list; an event omitting an instance keeps that instance's last addresses in `bgp-rib`; listener opening stays before the event send so a slow `bgp-rib` delays no listener.
- [ ] `docs/architecture/bgp/README.md` - BGP engine boundaries and `ze_bgp` compile gate
  → Constraint: BGP listens on Linux sockets, so VPP-only addresses with no Linux side must not be treated as bindable listener addresses by `handleAddressAddedInInstance`.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - `bgp-rib` best-path candidate eligibility and process boundary
  → Decision: `isSelfNextHop` compares only routes received from peers of that instance against that instance's own-address set; cross-instance leaked and VPN-imported routes are judged in their source instance.
- [ ] `docs/architecture/iface/README.md` - interface backend boundary and `ze_vpp` gating
  → Constraint: VPP-specific logic remains behind `ze_vpp` and registers through existing seams rather than being imported by always-on code.
- [ ] `docs/research/vpp-deployment-reference.md` - first-release VPP scope and recovery lifecycle rulings
  → Decision: The first release supports VPP beside the Linux kernel, and VPP work belongs in `plan/release/`.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - `RFC4271-5.1.3-2` (`[SHALL NOT]` A BGP speaker SHALL NOT install a route with itself as the next hop (§5.1.3))
  → Constraint: Applies to every address of this router, including addresses on interfaces no BGP session binds.
- [ ] `standards/rfc/short/rfc7611.md` - `RFC7611-2.1-1` (`[MUST NOT]` A route MUST NOT ever be accepted back into its source VRF, even if it carries one or more RTs that match that VRF (§2.1))
  → Constraint: When `ORIGINATOR_ID` does not identify the route as ours, rejecting our own next-hop address is what keeps an own VPN route out of its source VRF.

**Key insights:**
- `internal/component/iface/register.go` already registers `network.RegisterNeighborTable` and `network.RegisterAddressOwedInInstance`; the reactor consumes `internal/core/network` without importing interface code.
- `internal/plugins/iface/vpp/query.go` already issues `ip.IPAddressDump` against VPP per interface and address family.
- `bgp:local-addresses` (`bgpevents.LocalAddresses`) carries per-instance sorted, deduplicated, unmapped, non-link-local addresses; `bgp-rib` already handles internal and forked delivery identically.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/local_addresses.go` - `announceLocalAddresses`, `announceChangedAddresses`, `readLocalAddressesLocked`, `sendLocalAddressesLocked`, `routerAddresses`. Calls `r.readInstanceAddresses(instance)` for each active BGP instance, strips link-local unicast, sorts/compacts unmapped addresses, deduplicates unchanged announcements in `announceChangedAddresses`, and emits `bgp:local-addresses`.
- [ ] `internal/component/bgp/reactor/reactor_address_watch.go` - `startAddressWatch`, `addressWatchWorker`, `addressSync.apply`, `readInstanceAddresses`. Calls `readAddressTableInInstance`, which delegates to `network.InterfacePrefixes` (default) or `network.InterfacePrefixesInInstance` (named instance) — Linux kernel addresses only. Also drives `handleAddressAddedInInstance`, `handleAddressRemovedInInstance`, `refreshPeerLinkScopes`, and `wakeAddressWaits`.
- [ ] `internal/component/bgp/plugins/rib/rib_self_nexthop.go` - `refreshSelfNextHopsLocked`, `isSelfNextHop`, `setRouterAddresses`, `handleLocalAddresses`, `applyLocalAddresses`, `logSelfNextHops`. Unions `r.routerAddresses` (from `bgp:local-addresses`) with every session's `meta.LocalAddress`, excludes matching routes from best-path selection with `codeDoctorBGPNextHopSelfExcluded`, and schedules re-election when the set changes (for forked `bgp-rib`, marks `remote.retryOwed = true`).

**Behavior to preserve:**
- Linux kernel address watching, listener opening before `bgp:local-addresses`, `handleAddressAddedInInstance` / `handleAddressRemovedInInstance`, `refreshPeerLinkScopes`, and `wakeAddressWaits` remain unchanged for bindable Linux addresses.
- Link-local unicast addresses continue to be omitted by `routerAddresses` (they match only via `peerMeta.LocalAddress`).
- Read failures preserve the last announced per-instance address list and report the error rather than sending an empty set.
- An event omitting an instance leaves that instance's last address list intact in `bgp-rib`.
- Cross-instance leaked and VPN-imported routes remain judged in their source instance, never re-checked against the receiving instance's own-address set.
- Unchanged address sets are still suppressed on `announceChangedAddresses` (unless `localAddressesOwed` is true), while `announceLocalAddresses` still re-sends on start, reload, and plugin replacement.
- Builds without `ze_vpp` continue to compile and behave identically to today.

**Behavior to change:**
- Addresses held by VPP interfaces without a Linux side must also be included in `bgp:local-addresses` for their owning network instance, and changes to those VPP-only addresses must trigger `announceChangedAddresses` (and `bgp-rib` re-election) while keeping Linux listener binding confined to addresses that actually exist in the Linux kernel table.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `bgp:local-addresses` emitter | `internal/component/bgp/reactor/local_addresses.go` (`announceLocalAddresses`, `announceChangedAddresses`, `readLocalAddressesLocked`, `routerAddresses`) | Reads per-instance addresses via `readInstanceAddresses`, filters link-local, deduplicates, and emits `bgpevents.LocalAddresses` | Extends: includes VPP-only interface addresses per instance without affecting listener binding or `peerLinkScope` |
| Kernel address watch & reader | `internal/component/bgp/reactor/reactor_address_watch.go` (`addressSync.apply`, `readInstanceAddresses`), `internal/core/network/addresses.go` (`RegisterAddressWatcher`), `internal/core/network/connected.go` (`InterfacePrefixesInInstance`) | Watches and reads Linux kernel addresses per network instance for listeners, RFC 2545 link scopes, dormant peers, and `bgp:local-addresses` | Extends or composes beside: keeps Linux addresses driving listeners/scopes; VPP-only addresses feed own-address announcement (design decides exact seam shape) |
| `bgp-rib` self-next-hop set | `internal/component/bgp/plugins/rib/rib_self_nexthop.go` (`handleLocalAddresses`, `setRouterAddresses`, `refreshSelfNextHopsLocked`, `isSelfNextHop`) | Unions `bgp:local-addresses` with session `LocalAddress`, excludes matching next hops in best-path selection, logs `codeDoctorBGPNextHopSelfExcluded`, re-elects on change | Preserves / reuses: already consumes `bgp:local-addresses` for both internal and forked `bgp-rib` with no RIB-side watch |
| Interface-to-core/network registry seams | `internal/component/iface/register.go` (`network.RegisterNeighborTable`, `network.RegisterAddressOwedInInstance`) | Lets `internal/component/iface` supply interface-owned runtime facts to `internal/core/network` without BGP importing interface or VPP packages | Extends: follows the same seam pattern for VPP-only interface addresses (exact registration API settled in `design`) |
| VPP address query | `internal/plugins/iface/vpp/query.go` (`ip.IPAddressDump`) | Dumps IPv4/IPv6 prefixes configured on VPP interfaces via GoVPP binary API | Reuses (not duplicated): design chooses between dumping through this path or exposing backend-maintained state |

## Design documents

Skeleton spec: full derivation (`./le spec design documents spec plan/release/fixes/spec-bgp-own-nexthop-vpp-addresses.md`) runs when advancing to `design`. Rows below capture the key constraints already read during skeleton creation.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | `// Design:` in `local_addresses.go` and `reactor_address_watch.go` | "The event does not hold the address of a VPP interface that has no Linux side, so a route that names such an address is refused only when a session uses it." | departs | This spec closes that exact gap by feeding VPP-only interface addresses into `bgp:local-addresses` and updates that paragraph in the same change (note: not a `## Design decisions` row; full check runs at `design`). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `// Design:` in `local_addresses.go` | "when the address goes away in another way, Ze handles it, on every backend" | agrees | Extending `bgp:local-addresses` to VPP-only addresses keeps self-next-hop refusal aligned across kernel and VPP backends. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/iface/vpp` | "the first release supports VPP beside the Linux kernel" | agrees | Places this fix in `plan/release/fixes/` at P1 rather than post-release. |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp` | "Ze always starts." | agrees | A transient VPP address read failure must warn and retain prior addresses, never abort BGP or daemon startup. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Every Ze routing plugin (`bgp`, `bgp-rib`, ...) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Reuses the single per-instance `bgp:local-addresses` event covering `default` and every named network instance for internal and forked `bgp-rib`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- [Skeleton — finalize in `design`: VPP interface address state inside `internal/plugins/iface/vpp` (IPv4/IPv6 prefixes per VPP interface and table/network-instance, including interfaces without an LCP Linux mirror) plus existing Linux kernel address table read via `network.InterfacePrefixesInInstance`.]

### Transformation Path
1. [Skeleton — finalize in `design`: Linux kernel addresses are read and watched as today for listeners, link scopes, and dormant peers.]
2. [Skeleton — finalize in `design`: VPP interface addresses are queried/observed per network instance through a `internal/core/network` seam registered by the interface/VPP backend (keeping `bgp` decoupled from `iface` and `ze_vpp`).]
3. [Skeleton — finalize in `design`: `readLocalAddressesLocked` unions Linux kernel and VPP addresses per active BGP instance, runs `routerAddresses` (unmap, drop link-local, sort, compact), and emits `bgp:local-addresses`.]
4. [Skeleton — finalize in `design`: `ribPlugin.handleLocalAddresses` updates `mgr.setRouterAddresses`, rebuilds `selfNextHops`, and schedules re-election on change (internal immediately on worker, forked on `retryOwed`).]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `iface/vpp` ↔ `bgp/reactor` | [TBD at design: seam in `internal/core/network` registered at `init()`, nil/no-op when `ze_vpp` is absent] | No |
| Engine (`bgp/reactor`) ↔ Plugin (`bgp-rib`) | Existing `bgp:local-addresses` (`bgpevents.LocalAddresses`) EventBus message (works internal and forked) | No |

### Changed-Wire Census

[Skeleton — run full search and fill table at `design`. Preliminary note: `bgp:local-addresses` event schema is unchanged (same `InstanceLocalAddresses` rows, now also holding VPP-only addresses). Any GoVPP API call reuses `ip.IPAddressDump` or existing VPP backend state; no BGP wire format changes.]

**Search evidence:** [TBD at design]

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `bgp:local-addresses` | writer | `internal/component/bgp/reactor/local_addresses.go` (`sendLocalAddressesLocked`) | read 2027-01-02 | preserve schema, expand per-instance address population with VPP-only addresses |
| `bgp:local-addresses` | reader | `internal/component/bgp/plugins/rib/rib_self_nexthop.go` (`handleLocalAddresses`) | read 2027-01-02 | preserve unchanged; verify internal and forked paths |

### Integration Points
- `internal/component/bgp/reactor/local_addresses.go` (`readLocalAddressesLocked`, `announceLocalAddresses`, `announceChangedAddresses`) - consumes merged per-instance addresses.
- `internal/component/bgp/reactor/reactor_address_watch.go` (`addressSync.apply`) - triggers `announceChangedAddresses` on kernel changes; design defines how VPP-only changes trigger it too without feeding VPP-only addresses into Linux listener binding.
- `internal/component/bgp/plugins/rib/rib_self_nexthop.go` (`handleLocalAddresses`, `setRouterAddresses`, `isSelfNextHop`) - unchanged consumer unless design finds a gap.
- `internal/core/network` - hosts any backend-agnostic interface address seam so `bgp` never imports `iface` or `iface/vpp`.
- `internal/plugins/iface/vpp` - supplies VPP-only addresses (or all VPP addresses) per network instance when `ze_vpp` is compiled and VPP backend is active.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | [verify at design] |
| No unintended coupling (components stay isolated) | No | [verify at design] |
| No duplicated functionality (extends existing, does not recreate) | No | [verify at design] |
| Zero-copy preserved where applicable (refs, not copies) | No | [verify at design] |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | [verify at design] |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | [verify at design] |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | A VPP interface without a Linux side is absent from `network.InterfacePrefixesInInstance` | `docs/architecture/bgp/interface-event-reactions.md` ("The event does not hold the address of a VPP interface that has no Linux side") | Fix scope or mechanism changes | Confirm in `internal/plugins/iface/vpp` and a VPP test during `design` | unvalidated |
| A-2 | `bgp-rib`'s `handleLocalAddresses` / `isSelfNextHop` requires no format change to refuse VPP-only addresses once they appear in `bgp:local-addresses` | `internal/component/bgp/plugins/rib/rib_self_nexthop.go` | Event schema or RIB logic must also change | Unit + daemon test during implementation | unvalidated |
| A-3 | VPP-only addresses must not be passed to Linux `handleAddressAddedInInstance` / listener binding | `docs/architecture/bgp/interface-event-reactions.md` (Linux bind fails with `EADDRNOTAVAIL` when no Linux device holds the address) | Spurious bind failures and doctor warnings | Design separation + unit test | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | VPP read fails during startup/restart and returns empty list, clearing previously announced own addresses in `bgp-rib` | Routes naming VPP addresses suddenly become eligible | Preserve last announced per-instance set on read error, matching `readLocalAddressesLocked` |
| R-2 | VPP-only address changes (add/remove/move across VRFs) fail to trigger `announceChangedAddresses` | Own route remains accepted or falsely excluded after VPP interface edit | Emit/signal VPP address change on every apply, reconcile, and VPP recovery path |
| R-3 | Cross-package coupling breaks `ze_vpp`-excluded builds or creates an import cycle between `bgp`, `iface`, and `core/network` | `./le arch tier check` or untagged build failure | Register VPP provider behind `internal/core/network` seam from `init()` under `ze_vpp` |
| R-4 | Calling `IPAddressDump` too often or under reactor locks slows VPP forwarding or deadlocks BGP | High VPP API call rate or lock ordering deadlock | Avoid per-UPDATE or locked dumps; settle cadence/caching in `design` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Over-announcing a wrong address or empty list causes `bgp-rib` to drop valid routes or accept own VPN routes into their source VRF; feeding VPP-only addresses to Linux listener binding emits spurious bind refusals. |
| How is it reverted? | Single commit revert; no persisted config or disk format changes. |
| Who else touches this path? | `bgp/reactor` (`local_addresses.go`, `reactor_address_watch.go`), `bgp/plugins/rib` (`rib_self_nexthop.go`), `core/network`, `iface` / `iface/vpp`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| VPP-only interface address configured / changed in an instance | → | `Reactor.announceLocalAddresses` / `announceChangedAddresses` → `bgp:local-addresses` → `ribPlugin.handleLocalAddresses` → `isSelfNextHop` | `TestReactorAnnouncesVPPOnlyLocalAddresses` and `TestBGPRIBExcludesVPPOnlySelfNextHop` (planned; finalize names at `design`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A VPP interface with no Linux side holds a non-link-local IPv4 or IPv6 address in `default` or a named network instance when BGP starts | `bgp:local-addresses` includes that unmapped address in that instance's row, and `bgp-rib` excludes routes received from peers of that instance naming that address as next hop (logging `codeDoctorBGPNextHopSelfExcluded`) | Link-local unicast addresses remain excluded from `bgp:local-addresses` (matching `routerAddresses`); routes leaked/imported from another instance remain judged in their source instance |
| AC-2 | A VPP-only address is added, removed, or moved between network instances while BGP runs | `announceChangedAddresses` sends the updated per-instance rows and `bgp-rib` (both internal and forked) re-elects stored routes accordingly, excluding routes naming an added address and restoring routes naming a removed address | Unchanged address sets emit no duplicate change event; existing Linux listener binding ignores VPP-only addresses with no Linux side |
| AC-3 | An own VPN route whose next hop is a VPP-only address of its source VRF (without a matching `ORIGINATOR_ID`) is evaluated by `bgp-rib` | `bgp-rib` refuses to accept the route back into its source VRF (`RFC 7611 Section 2.1`) | Routes carrying a non-self next hop in another VRF remain accepted according to RT policy |
| AC-4 | Reading VPP addresses fails transiently (disconnect/restart) | The reactor keeps and preserves the previously announced per-instance addresses and warns the operator rather than sending an empty set or aborting startup | None — silently clearing own addresses would admit self-next-hop routes |
| AC-5 | Binary built without `ze_vpp`, or running on the Linux kernel backend | Compiles cleanly with no import of `iface/vpp` from `bgp`; kernel behavior and `bgp:local-addresses` output remain identical | None — compile-tag boundary is mandatory |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs BGP on a router with `interface backend vpp` and an unmirrored VPP interface address, then receives an own VPN route (or peer route) naming that address as next hop | VPP interface address -> `core/network` seam -> `bgp/reactor` `bgp:local-addresses` -> `bgp-rib` `handleLocalAddresses` / `isSelfNextHop` -> excluded from best-path | [TBD at design: unit + `.ci` / VPP proof] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestReactorAnnouncesVPPOnlyLocalAddresses` | [planned: AC-1, AC-2, AC-5 — reactor unions kernel and VPP-only addresses per instance, skips link-local, keeps Linux listener binding untouched] | planned |
| `TestReactorRetainsLocalAddressesOnVPPReadError` | [planned: AC-4 — VPP read error keeps last announced addresses and logs error] | planned |
| `TestBGPRIBExcludesVPPOnlySelfNextHop` | [planned: AC-1, AC-3 — internal and forked `bgp-rib` refuse route / own VPN route naming a VPP-only address delivered in `bgp:local-addresses`] | planned |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [TBD at design] | - | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| [TBD at design — VPP unmirrored interface address + BGP peer / VPN route] | `test/vpp/` or `test/plugin/` | [AC-1..AC-3 end to end on real VPP v26.06] | planned |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| [TBD at design — evaluate whether FRR/BIRD interop or VPP-only functional test proves RFC 7611 / 4271 behavior] | `test/interop/scenarios/` | [TBD at design] | [RFC 7611 §2.1 & RFC 4271 §5.1.3 on VPP] | planned |

## Subsystems changed
- `internal/component/bgp/reactor` - include VPP-only per-instance addresses in `bgp:local-addresses` and react to their changes without binding Linux listeners to them
- `internal/component/bgp/plugins/rib` - verify/test self-next-hop exclusion for VPP-only addresses (code change only if design finds a gap)
- `internal/core/network` - backend-agnostic seam for non-kernel / VPP interface addresses and change notifications (exact shape decided at `design`)
- `internal/component/iface` - wire seam registration if routed through the interface component
- `internal/plugins/iface/vpp` - expose VPP interface addresses per network instance and notify on changes behind `ze_vpp`
- `docs/architecture/bgp` - update `interface-event-reactions.md` once the event carries VPP-only interface addresses

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new operator config or RPC anticipated; re-check at `design` |
| YANG validation constraints | N-A | No new YANG leaves |
| YANG custom validators | N-A | No new YANG leaves |
| CLI commands/flags | No | No CLI command change anticipated |
| CLI grammar (keyword before value) | N-A | No CLI change |
| Editor autocomplete | N-A | No config/CLI change |
| Functional test for new RPC/API | N-A | No new RPC/API |
| Pipe completeness | N-A | No CLI output change |
| Env var registration | N-A | No env var |
| Doctor check for runtime dependencies | [TBD at design] | Confirm whether existing `codeDoctorBGPAddressReadFailed` / `codeDoctorBGPPluginEventsUndelivered` / `codeDoctorBGPNextHopSelfExcluded` cover VPP read failure |
| Doctor code per problem class | [TBD at design] | Pair any new warning/error line with a doctor code (`ai/rules/user-facing-errors.md`) |
| Prometheus counters/metrics | No | Re-check at `design` |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new family, capability, or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | [TBD at design] | `features/bgp-protocol.md` (if evidence/claim shifts) |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | [TBD at design] | Check BGP/VPP guides when finalizing design |
| 7 | Wire format changed? | No | BGP wire format unchanged |
| 8 | Plugin SDK/protocol changed? | No | `bgp:local-addresses` schema unchanged (confirm at `design`) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4271.md`, `standards/rfc/short/rfc7611.md` (and audit records if carriers change) |
| 10 | Test infrastructure changed? | No | None anticipated |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Re-check at `design` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/interface-event-reactions.md` (currently states VPP-only addresses are absent from `bgp:local-addresses`) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | [TBD at design] | Run `./le spec citation anchors spec plan/release/fixes/spec-bgp-own-nexthop-vpp-addresses.md` at `design` |
| 17 | Existing docs show config/CLI/API examples for this area? | [TBD at design] | Re-check at `design` |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/bgp-protocol.md` | [verify at design whether self-next-hop/VPP scope text changes] | [TBD at design] |
| User documentation (`docs/guide/`, `docs/features/`) | [TBD at design: run `./le doc pages list`] | [TBD at design] | [TBD at design] |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | [TBD at design] | [TBD at design] | [TBD at design] |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | [TBD at design] | [TBD at design] | [TBD at design] |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | [TBD at design] | [TBD at design] | wiki sync |

## Design presentation

Skeleton spec — fill completely before advancing from `design` to `ready`.

### What changes

[TBD at design: one paragraph describing what operators see once VPP-only interface addresses feed `bgp:local-addresses` and `bgp-rib`'s self-next-hop check.]

### Before and after

[TBD at design: concrete operator example with a VPP-only interface address (using an operator-chosen interface name, never an OS device name) and an own VPN route naming that address as next hop.]

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| [TBD at design] | [TBD at design] |

### Documents departed from

`docs/architecture/bgp/interface-event-reactions.md`, section "The decisions": currently records that `bgp:local-addresses` does not hold the address of a VPP interface with no Linux side. That sentence is an implemented-behavior statement rather than a `## Design decisions` row and will be updated in the implementation diff. Full derived check runs at `design`.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | [TBD at design if any open choice remains beyond RFC/ruling defaults] | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- define/register the `internal/core/network` seam for VPP-only addresses, connect `internal/component/bgp/reactor/local_addresses.go`, write failing wiring tests (`TestReactorAnnouncesVPPOnlyLocalAddresses`, `TestBGPRIBExcludesVPPOnlySelfNextHop`).
2. **Phase: VPP address source and change signalling** -- implement per-instance VPP address reporting and change notifications in `internal/plugins/iface/vpp` (and `internal/component/iface` if routed there), handling read errors, VRF moves, and VPP recovery.
3. **Phase: Docs and verification** -- update `docs/architecture/bgp/interface-event-reactions.md` (and any RFC summaries/carriers identified at `design`), run unit, functional, and VPP proof tests, plus red-without-fix discrimination records for any changed RFC-tagged test.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-5 has an implementation at file:line |
| Feature completeness | End-to-end path works on VPP for both default and named network instances, internal and forked `bgp-rib` |
| Correctness | VPP-only addresses reach `bgp:local-addresses` without entering Linux listener binding |
| Naming | No OS device names in operator-facing examples, logs, or docs |
| Data flow | `bgp` never imports `iface` or `iface/vpp`; `ze_vpp`-excluded build compiles cleanly |
| Operator errors and doctor codes | Read failure preserves prior addresses and emits a warning/error with a doctor code and exact fix |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| [TBD at design] | [TBD at design] |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Unmapped canonical `netip.Addr`, link-local filtering, instance isolation so one VRF's VPP address never suppresses another VRF's legitimate route |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior; if misunderstood -> RESEARCH |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Functional test fails | Check AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Skeleton created from the 2027-01-02 journal row during closure of `spec-rfc-weak-verdict-proof-gaps` so the VPP half of `RFC7611-2.1-1` / `RFC4271-5.1.3-2` has an explicit release owner.
- `internal/plugins/iface/vpp/query.go` already uses `ip.IPAddressDump`, and `internal/component/iface/register.go` already demonstrates the `internal/core/network` registration seam pattern (`RegisterNeighborTable`, `RegisterAddressOwedInInstance`).

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `plan/journal/guard-added-to-one-half-of-a-pair.md` | 2027-01-02 | own next hop in bgp-rib, announceLocalAddresses (internal/component/bgp/reactor/local_addresses.go) |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
- None yet beyond the design-phase boundary question on whether `session_next_hop.go` (`RFC 4271 Section 6.3` receive-time validation) also needs VPP-only addresses in this spec or a sibling spec.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 5.1.3 (`RFC4271-5.1.3-2`) | On the default path with `interface backend vpp`, a BGP speaker SHALL NOT install a route whose next hop is any non-link-local address of this router in that network instance, including addresses on VPP interfaces without a Linux side | Link-local unicast addresses continue to match only via session `LocalAddress`; cross-instance imported/leaked routes stay judged in their source instance | `TestReactorAnnouncesVPPOnlyLocalAddresses`, `TestBGPRIBExcludesVPPOnlySelfNextHop` (planned) | Existing `router_address_nexthop_test.go` cases preserved |
| RFC 7611 Section 2.1 (`RFC7611-2.1-1`) | On the default path with `interface backend vpp`, an own VPN route naming a VPP-only interface address of its source VRF MUST NOT be accepted back into that source VRF even without a matching `ORIGINATOR_ID` | Routes in another VRF with a non-self next hop remain governed by RT import policy | `TestBGPRIBExcludesVPPOnlySelfNextHop` (planned; finalize VPP daemon carrier at `design`) | Existing `accept-own-*.ci` scenarios preserved |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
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
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
