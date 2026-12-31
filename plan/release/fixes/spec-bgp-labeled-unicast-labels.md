# Spec: bgp-labeled-unicast-labels -- the labels on a BGP labeled unicast packet

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Ze's feature pages say that it forwards labeled traffic for BGP labeled unicast. In three configurations, one of them the default towards an external peer, the packet carries a label that the receiving router did not give out, and the traffic is lost or misdirected. |
| RFC gaps | RFC8277-3.2.2-1 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-31 |

## Task

A BGP labeled unicast route (SAFI 4, RFC 8277) binds a label to a prefix at one
next hop. A packet reaches its destination only if each router on the way
receives a label that this router gave out. Ze breaks that in three places. All
three were verified by reading live `HEAD` on 2026-12-31, and none was
reproduced on a running router yet.

1. **Multipath labels.** With `maximum-paths` above 1, Ze sends traffic to every
   equal-cost next hop with the label of the best route. The other next hops
   receive a label that they did not give out.
2. **Tunnel label.** When the BGP next hop is several hops away, Ze sends the
   packet with the BGP label alone, even if LDP, OSPF Segment Routing or RSVP-TE
   gives a label for the path to that next hop. The first router on the way
   receives a label that belongs to another router.
3. **Next hop self.** When Ze sets itself as next hop, it changes the next hop
   and leaves the received label in the route. Ze never installed that label, so
   it cannot forward what the peer sends. This is the default towards an external
   peer, and it is the recorded gap `RFC8277-3.2.2-1`.

**Goal:** for each labeled unicast route that Ze installs or announces, every
packet carries the labels that the receiving router expects. Where Ze has no
such label, it does not install or does not announce the route, and it tells the
operator why.

**Why one spec.** The three defects decide one thing, the label stack of a
labeled unicast packet. The label that Ze announces for itself (3) has to be
swapped for the label of each next hop (1), below the label of the tunnel to
that next hop (2). The phases below can still land one at a time.

**Out of scope:**
- several labels in one route (the Multiple Labels Capability) and the other
  open rows of `standards/rfc/short/rfc8277.md`;
- dataplane forwarding and PE VRF label allocation for VPN routes (SAFI 128), which
  closed specs `spec-vrf-8a-l3vpn-dataplane.md` and `spec-vrf-8b-l3vpn-pe.md`
  implemented (`rib_l3vpn_pe.go`, `rib_l3vpn_label.go`). Forwarding/relayed
  announcement of a SAFI 128 route with a changed next hop (RR/ASBR without VRF
  PE ownership) remains open as Choice `C-7`, because `RFC8277-3.2.2-1` covers
  both families;
- VPP backend (`fib-vpp`) SAFI-4 multi-member/local-swap parity (first release
  supports VPP via separate specs, while SAFI-4 swap and multipath extensions in
  this spec target `fib-kernel` first; VPP parity is deferred post-release);
- SRv6 for labeled unicast (`spec-srv6-labeled-unicast.md`).

## Required Reading

### Doors and Subsystem Indices
- [ ] `ai/doors/system.md` - platform boundaries, `pkg/plugin/rpc` wire contract, internal vs forked plugin equality
- [ ] `internal/component/bgp/README.md`, `internal/component/bgp/plugins/rib/README.md`, `internal/core/rib/README.md`, `internal/component/sysrib/README.md`, `internal/component/plugin/README.md`, `internal/plugins/fib/README.md` - local boundaries and primary design docs

### Architecture Docs
- [ ] `docs/architecture/rib/unified-locrib.md` - the Loc-RIB, `ForwardingMembers`, `selectedProjection`, and the LDP step
  -> Constraint: the system RIB works the same inside the daemon and as a separate process.
  -> Constraint: a member of another protocol keeps that protocol's own labels.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - how `bgp-rib` stores labels and multipath siblings
  -> Constraint: each path of a labeled prefix has its own label, and a relabel replaces the label of that path only.
- [ ] `docs/architecture/mpls/mpls-kernel.md` - label entries in the kernel, their owners and refusals
  -> Constraint: a caller must not advertise forwarding that the label writer refused.
- [ ] `docs/architecture/fib/README.md` - `fib-kernel` stale sweeps, ECMP nexthop objects, and `HoldsForwardingState` for planned Graceful Restart
  -> Constraint: once Ze binds local `AF_MPLS` swaps for SAFI 4, planned-restart preservation checks (`PreservesForwardingState` / `ForwardingStateHeld`) must account for those swaps too.
- [ ] `docs/architecture/core-design.md`, `## Design decisions` - next hop rewriting and MPLS ingress
  -> Decision (2026-11-23): an automatic `next-hop:auto` at the end of the export chain rewrites to self towards an external peer.
  -> Decision (2026-11-28): label pushes go through the Loc-RIB and the system RIB. The `(mpls-fib, entry)` event carries `OpSwap`/`OpPop` and private-table pushes (`TableID != 0`), not table-0 pushes.
  -> Constraint (2026-11-28): the system RIB must not decorate a `bgp` route with an LDP binding. See R-1 and C-4.
- [ ] `docs/architecture/forked-route-install.md` - routes from a producer in its own process

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc8277.md` - Sections 2.5, 3.2.1, 3.2.2 and 4
  -> Constraint: Section 3.2.2 requires the label bound to the prefix at the new next hop, or explicit non-propagation (and withdrawal of any prior route).
  -> Constraint: Section 4 requires the received labels to be pushed first, and the packet to be tunneled to the next hop after that.
- [ ] `standards/rfc/short/rfc3031.md`, `standards/rfc/short/rfc3032.md` - label operations and Implicit NULL
  -> Constraint: label 3 (Implicit NULL) never travels in a packet.

**Key insights:**
- Most of the per-member path already exists: `locrib.ECMPMember`, `rpc.RouteViewNextHop.Labels`, `sysrib` `ECMPPath.Labels`, and `fib-kernel` `RTA_MULTIPATH` per-member encap all handle member labels once `bgp-rib`, `locrib.appendForwardingTarget`, `rpc.RouteNextHop`, and `plugin/server` `parseWireNextHops` stop dropping them.
- `sysrib` already implements recursive transport-label stacking (`nhResolver.ResolveWithTransport`, `hopTransportLabels`, `applyLabelBindings` cascade, and `mplsfib.MaxLabelStack` check in `resolveMemberChecked`), but gates it behind `crossTableL3VPNTransport` for cross-table L3VPN routes (`table 1000..1999` -> `254`). Table-254 SAFI-4 routes still call `Resolve` (`ldpLookup == nil`).
- `bgp-rib` already implements an `l3vpnLabelAllocator` using `(mpls-fib, entry)` / `ze-plugin:mpls-fib-apply` with `mplsfib.SourceL3VPN` (`100000..1048575`), and `fib-kernel` already installs `AF_MPLS` swaps/pops (`addMPLSSwap`), though `mplsfib.Entry` and `addMPLSSwap` currently carry a single `NextHop` rather than ECMP next hops (C-5).

## Current Behavior (MANDATORY)

### HEAD Reconciliation (2026-12-31)

| Defect | Status on HEAD | What exists vs what is still missing |
|--------|----------------|--------------------------------------|
| 1. Multipath sibling labels | Still unfixed | `locrib.ECMPMember.Labels`, `rpc.RouteViewNextHop.Labels`, `sysrib` `forwardingPath.Labels`, and `fib-kernel` ECMP encap exist. Still missing: `checkRouteBestChange` strips sibling `labelHandle`/`leakedLabels` when building `ecmpNextHops`; `locrib.appendForwardingTarget` stamps `path.Labels` (winner) onto every `best.ECMP` member; `rpc.RouteNextHop`, `routeinstall.Sink.InsertForward`, and `plugin/server.parseWireNextHops` omit `Labels`. |
| 2. Tunnel label for remote BGP next hop | Partially built for L3VPN; unfixed for SAFI 4 | `ResolveWithTransport`, `hopTransportLabels`, `applyLabelBindings` cascade, and `resolveMemberChecked` stack check exist for cross-table L3VPN (`crossTableL3VPNTransport`). Still missing: table-254 SAFI-4 routes still take `Resolve` (`ldpLookup == nil`), push bare BGP labels without tunnel labels or refusal (C-6), and do not merge covering tunnel `PathMTU`. `TestSysRIBImposesNoImplicitNull` already uses directly connected gateways for labeled cases on HEAD. |
| 3. Next hop self (`RFC8277-3.2.2-1`) | Still unfixed | `mplsfib` `(mpls-fib, entry)`, `ze-plugin:mpls-fib-apply`, `fib-kernel` `addMPLSSwap`, and `bgp-rib` `l3vpnLabelAllocator` (`SourceL3VPN = 6`, `100000..1048575`) exist. Still missing: `mpReachNextHopHandler` keeps the received NLRI verbatim on SAFI-4 and forwarded SAFI-128 `AttrModSet` next-hop rewrites; no BGP-LU local-label owner/allocator or withholding path exists; `mplsfib.Entry` and `addMPLSSwap` support one `NextHop` only (C-5). |

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `checkRouteBestChange` reads `bestLabels` of the winner (`pool.ResolveLabels(newBest.labelHandle)` or `newBest.leakedLabels`). For each `siblings` entry it appends `nexthop.NextHop{Addr: ...}` and discards the sibling's labels.
- [ ] `internal/core/rib/locrib/candidate.go`, `internal/core/rib/locrib/forwarding_members.go` - `Path.ECMP` is `[]NextHop` (no label field), whereas `ECMPMember` already has `Labels []uint32`, `SRv6SID`, `NextHopTableID`; `appendForwardingTarget` copies `path.Labels` onto every `ForwardingMember`.
- [ ] `pkg/plugin/rpc/types.go`, `internal/core/rib/routeinstall/sink.go`, `internal/component/plugin/server/dispatch_route.go` - `RouteNextHop` has `NextHop`, `Interface`, `OnLink`, `Weight` with no `Labels` field; `InsertForwarding` / `parseWireNextHops` drop sibling labels over the forked boundary (`rpc.RouteViewNextHop` in `pkg/plugin/rpc/route_view.go` already carries `Labels`).
- [ ] `internal/component/sysrib/nhresolver.go`, `internal/component/sysrib/sysrib.go`, `internal/component/sysrib/ldp_binding.go` - `resolveMemberChecked` invokes `ResolveWithTransport(path.NextHop, ldpLookup)` and stacks `TransportLabels` over `imposedLabels(path.Labels)` up to `mplsfib.MaxLabelStack` only when `crossTableL3VPNTransport` is true (`routeTable != gwTable && gwTable == DefaultTableID`); same-table SAFI-4 routes still call `Resolve` and ignore `TransportLabels` and `PathMTU`.
- [ ] `internal/component/sysrib/fibimport.go`, `internal/component/sysrib/route_view_output.go` - `fibChange` runs `decorateLDPPath` only when `len(path.Labels) == 0` and `ldpBindingApplies(key)` (`SAFIUnicast`); `routeViewValidateOutputTarget` checks each target's labels with `mplsfib.ValidateOutLabels`, refusing the batch on invalid stacks.
- [ ] `internal/component/bgp/reactor/filter_delta_handlers.go`, `internal/component/bgp/reactor/peer_forward_facts.go` - `mpReachNextHopHandler` patches `NHLen` and `NH` when `nlriIdx < 0` and emits the trailing NLRI (containing received labels) unchanged.
- [ ] `internal/core/mplsfib/label.go`, `internal/core/mplsfib/events.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_label.go`, `internal/plugins/fib/kernel/mplsentry.go`, `internal/plugins/fib/kernel/mplsentry_linux.go` - `Entry` carries a single `NextHop netip.Addr` (`Source` 1..6: RSVP-TE, LDP, OSPFv2 SR, OSPFv3 SR, EPE, L3VPN); `l3vpnLabelAllocator` demonstrates synchronous `Apply` over `mpls-fib-apply`; `addMPLSSwap` installs single-next-hop `AF_MPLS` routes via `netlink.Via`.

**Behavior to preserve:**
- A labeled route from a directly connected next hop is sent with its BGP label alone.
- Implicit NULL is stored and shown as received (`show rib`), and is stripped before `sysrib` sends labels to FIB writers.
- A route whose next hop Ze does not change keeps the received label (RFC 8277 Section 3.2.1).
- LDP labels on OSPF, IS-IS, and static routes, plus existing L3VPN `[transport, vpn]` stacking in VRFs (`1000..1999`).

**Behavior to change:** the three defects in `## Task`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Labels of each forwarding member | `internal/core/rib/locrib/candidate.go` (`ECMPMember`), `internal/component/sysrib/route_view_path.go` (`routeViewCopyEntry`), `docs/architecture/rib/unified-locrib.md` | `ECMPMember`, `RouteViewNextHop`, `sysrib` `ECMPPath`, and `fib-kernel` already carry per-member labels; `Path.ECMP` (`[]NextHop`), `appendForwardingTarget`, `checkRouteBestChange`, and `rpc.RouteNextHop` drop sibling labels | Extends: carry labels on `Path.ECMP` / `rpc.RouteNextHop` / `parseWireNextHops` and pass each sibling's resolved/leaked labels in `bgp-rib` |
| Recursive next-hop resolver | `internal/component/sysrib/nhresolver.go` (`ResolveWithTransport`, `hopTransportLabels`, `CoveredNHs`) | Resolves recursive gateway, metric, and (when called via `ResolveWithTransport`) outermost-first covering MPLS transport labels; tracks `CoveredNHs` dependents | Extends: invoke `ResolveWithTransport` for same-table SAFI-4 / labeled routes (per C-4/C-6), propagate covering tunnel `PathMTU`, and keep `ldpBindings` / `CoveredNHs` cascades updating dependent SAFI-4 routes |
| LDP binding cascade | `internal/component/sysrib/ldp_binding.go` (`decorateLDPPath`, `applyLabelBindings`, `ldpLabelForNextHop`) | Decorates unlabeled `ospf`/`isis`/`static` paths on their own prefix, and `applyLabelBindings` already cascades via `r.covered` for dependents | Extends: existing `r.covered` cascade already re-evaluates dependents when LDP bindings change; same-table SAFI-4 routes become dependents once resolved via `ResolveWithTransport` (subject to C-4/R-1) |
| Segment Routing and RSVP-TE labels | `docs/architecture/core-design.md` (`## Design decisions`, 2026-11-28), `internal/component/sysrib/nhresolver.go` (`hopTransportLabels`) | OSPF SR and RSVP-TE put outgoing labels and `PathMTU` on their own table-254 `locrib.Path`; `hopTransportLabels` already extracts them when `ResolveWithTransport` runs | Extends: already extracted by `ResolveWithTransport`; add combined `PathMTU` subtraction across stacked labels |
| Label entries and synchronous `mpls-fib-apply` | `internal/core/mplsfib/events.go` (`Entry`), `internal/plugins/fib/kernel/mplsentry_linux.go` (`addMPLSSwap`), `internal/component/plugin/server/dispatch_mpls.go` (`opMPLSFIBApply`), `internal/component/bgp/plugins/rib/rib_l3vpn_label.go` (`l3vpnLabelAllocator`) | Installs synchronous single-next-hop swap/pop entries (`Source` 1..6) via EventBus or `mpls-fib-apply` RPC, returning writer acceptance or refusal synchronously | Extends: add BGP labeled-unicast owner (`Source` / allocator per C-2, C-3); ECMP swap support (`ECMP` next hops on `mplsfib.Entry` and `addMPLSSwap`) depends on C-5 |
| Label ranges of LDP, RSVP-TE, SR, EPE, L3VPN | `docs/architecture/mpls/mpls-kernel.md`, `internal/plugins/rsvpte`, `internal/component/bgp/plugins/epe`, `internal/component/bgp/plugins/rib/rib_l3vpn_label.go` | Six non-overlapping/conventionally partitioned `Source` owners (`1` RSVP-TE, `2` LDP, `3/4` OSPF SR, `5` EPE configurable, `6` L3VPN `100000..1048575`) | Open (C-3): choose shared allocator vs BGP-LU sub-range and per-prefix vs per-next-hop-set allocation |
| Next hop rewrite at export | `internal/component/bgp/reactor/filter_delta_handlers.go` (`mpReachNextHopHandler`), `peer_forward_facts.go` | Rewrites `MP_REACH_NLRI` next hop bytes and leaves NLRI label bytes untouched | Extends: pair next-hop change with local label replacement (Phase 5) or non-propagation/withdrawal when unlabelable (Phase 4, C-1, C-7) |

## Design documents

Verdicts recorded from `./le spec design documents` plus protocol/dataplane standards for the subsystems in scope:

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `## Subsystems changed` | "The RIB owes no" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `## Subsystems changed` | "Thomas said (voice-transcribed):" | agrees | Preserves this ruling (2026-12-16). |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "Every Ze routing plugin" | agrees | Preserves this ruling (2026-12-25). |
| `docs/architecture/route-selection.md` | Design decisions | `## Subsystems changed` | "The BGP RIB resolves" | agrees | Preserves this ruling (2026-11-28). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The pipe wins: a" | agrees | Preserves this ruling (2026-08-21). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "only shape or deliver" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When BGP graceful restart is enabled, reserve" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "output, a record holding" | agrees | Preserves this ruling (2026-12-06). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are retired into" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Interface admin state (" | agrees | Preserves this ruling (2026-12-06). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The shell commands" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Each operational subject owns" | agrees | Preserves this ruling (2026-12-07). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are standard pipe commands" | agrees | Preserves this ruling (2026-12-07). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Human rendering (" | agrees | Preserves this ruling (2026-12-07). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Identity-keyed maps no longer" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "field names across all" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Uniform route payload shape" | agrees | Preserves this ruling (2026-12-17). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every command that has" | agrees | Preserves this ruling (2026-12-09). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When the one word" | agrees | Preserves this ruling (2026-12-09). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A word left over" | agrees | Preserves this ruling (2026-12-09). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every command declares, for" | agrees | Preserves this ruling (2026-12-10). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "key has the BGP" | agrees | Preserves this ruling (2026-12-10). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Before the first release" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A command may not" | agrees | Preserves this ruling (2026-12-10). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A configured object whose" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The one word typed" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "is pre-processing: it narrows" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The BGP peers are" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the peer rows themselves, a list," | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the BGP summary" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", the state cell" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A transition row of" | agrees | Preserves this ruling (2026-12-15). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every operational JSON key" | agrees | Preserves this ruling (2026-12-17). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", the default key" | agrees | Preserves this ruling (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Thomas said (voice-transcribed) “we" | agrees | Preserves this ruling (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects peers in remote" | agrees | Preserves this ruling (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects a configured name" | agrees | Preserves this ruling (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A named commit holds announcements through" | agrees | Preserves this ruling (2026-12-21). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A commit fails when" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A configuration that holds" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The VPP firewall verifier," | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Every data-plane selector names" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "BGP egress next-hop rewriting" | agrees | Keeps export next-hop selection in export chain and pairs next-hop changes with local label rewrite/withhold. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Egress export chains configure" | agrees | Keeps export next-hop selection in export chain and pairs next-hop changes with local label rewrite/withhold. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "are BGP engine steps" | agrees | Keeps export next-hop selection in export chain and pairs next-hop changes with local label rewrite/withhold. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Within an export chain, explicit" | agrees | Keeps export next-hop selection in export chain and pairs next-hop changes with local label rewrite/withhold. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Explicit next-hop addresses in" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "applies only to forwarded" | agrees | Keeps export next-hop selection in export chain and pairs next-hop changes with local label rewrite/withhold. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Every automatic filter-chain member" | agrees | Keeps export next-hop selection in export chain and pairs next-hop changes with local label rewrite/withhold. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze always starts. The" | agrees | Preserves this ruling (2026-11-26). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The rule of 2026-11-23" | agrees | Preserves this ruling (2026-11-26). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two rows of" | agrees | Preserves this ruling (2026-11-29). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Each plugin registers its" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "When a plugin whose" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Keep existing plugin failure" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The reactor's subscriber of" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two reactor commands" | agrees | Preserves this ruling (2026-12-18). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An incomplete BGP peer" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An accepted configuration commit" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A firewall term's" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Table-0 MPLS ingress pushes" | agrees | Table-0 SAFI-4 pushes stay in locrib/sysrib and swaps use (mpls-fib, entry); C-4/R-1 asks Thomas about covering-hop LDP lookup. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze provides the built-in" | agrees | Preserves this ruling (2026-12-09). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A BGP prefix-list entry" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze accepts by default" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze never starts with" | agrees | Preserves this ruling (2026-12-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-11-26 and" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "By default a long-lived" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "A reload that changes" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "Thomas chose “Allow first" | agrees | Preserves this ruling (2026-11-25). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Every engine operation names" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Engine-to-plugin event delivery never" | agrees | Preserves this ruling (2026-11-25). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "At boot, a plugin" | agrees | Preserves this ruling (2026-11-28). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Narrow exception to the" | agrees | Preserves this ruling (2026-12-06). |
| `docs/guide/graceful-restart.md` | Design decisions | `## Subsystems changed` | "Graceful Restart and Long-Lived" | agrees | Preserves this ruling (2026-11-22). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "The short form at" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | ", and two interfaces" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A validation hint whose" | agrees | Preserves this ruling (2026-12-05). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A deactivated list entry" | agrees | Preserves this ruling (2026-12-05). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "ze config edit -f" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "of a BGP peer," | agrees | Preserves this ruling (2026-12-18). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A BGP configuration where" | agrees | Preserves this ruling (2026-12-23). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A duplicate watchdog route," | agrees | Preserves this ruling (2026-12-25). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Gate draft-simpson 0x0800 FlowSpec" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "A condition-flip rebuild of" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Preserve LLGR_STALE on every" | agrees | Preserves this ruling (2026-10-14). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Toward an IBGP neighbour" | agrees | Preserves this ruling (2026-10-14). |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "Record the exact count," | agrees | Tracks SAFI-4 and SAFI-128 label-withhold refusals under peer refusal counters (AC-9, C-1, C-7). |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "When next-hop self resolves" | agrees | Preserves this ruling (2026-12-29). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "No default: refuse to" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Login form + session" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Gate the JSON API" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Enforce each authenticated user's" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "A browser that presents" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The shared-secret authentication mode," | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The looking glass is a public" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The RFC 8522 API" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The daemon's own web" | agrees | Preserves this ruling (2026-12-29). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "writes an audit row," | agrees | Preserves this ruling (2026-12-29). |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | `## Subsystems changed` | "we should treat process" | agrees | Preserves this ruling (2026-09-18). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "modifies an existing config" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Everything on the bus" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list written on a" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list limits who may" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "A send and a" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "What is written on" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The bus does not" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "One display shows every registered" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Keep allowing plaintext gNMI" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "REST, gRPC and gNMI give" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Route distribution that is" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An origin NLRI that" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The dissemination role graph" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An API config session" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "we should use/store the" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A fresh download generates" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The interactive CLI and" | agrees | Preserves this ruling (2026-12-02). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The settings a client" | agrees | Preserves this ruling (2026-10-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "BGP BFD leaves (" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "BFD client grammar across" | agrees | Preserves this ruling (2026-11-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A session editor (SSH," | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The adoption offer is" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Adopting requires the" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Only the sessions of" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The config editor's session" | agrees | Preserves this ruling (2026-12-09). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The allow and deny" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "WireGuard, whose socket the" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "policy { address-group <name>" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Refuse the commit: a" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ", may stand alone" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A deny, drop or" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The row above that" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Every named definition a" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An address group names" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A list may name" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "`address-group` with `cidr`, `port-group`" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A nonempty group with" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The longest matching prefix wins across service" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Equal-length matches on both" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A management access change" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Protect the entire" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Investigate chained set lookups" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An address group has" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "accepts HTTP and HTTPS" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Use the group-level" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". Refuse inversion on" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The 2026-12-12 row above" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "policy { address-pair-group <name>" | agrees | Preserves this ruling (2026-12-18). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "as a 6th mutually" | agrees | Preserves this ruling (2026-12-18). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-12-18 rows" | agrees | Preserves this ruling (2026-12-20). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When the same YANG" | agrees | Preserves this ruling (2026-12-21). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "for the fixed MSS" | agrees | Preserves this ruling (2026-12-21). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Every service that contacts" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The source address of" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Ze has no built-in" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An IPsec peer that" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Completion lists the well-known" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "On a service that" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "root protection row above" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The shared draft of" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Pending changes carry no" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When Ze cannot tell" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An entry renamed, saved," | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When you delete an" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "discard saved all" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "discard force <path>" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Resuming a session that" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/meta/role.md` | Design decisions | `## Subsystems changed` | "Follow the RFC, BIRD" | agrees | Preserves this ruling (2026-12-07). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "answers a route refresh" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "Use the 5.0 format" | agrees | Preserves this ruling (2026-12-03). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "An ExaBGP script is" | agrees | Preserves this ruling (2026-11-23). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "The routes of a migrated" | agrees | Preserves this ruling (2026-12-05). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "ExaBGP wrapper endpoints request" | agrees | Preserves this ruling (2026-11-27). |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "A peer filtered by" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "Lists refresh at the" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "A RADIUS or TACACS+" | agrees | Preserves this ruling (2026-12-22). |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "Nothing goes to a" | agrees | Preserves this ruling (2026-12-31). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Ze excludes BGP route-flap" | agrees | Preserves this ruling (2026-12-02). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Interface and neighbor change" | agrees | Preserves this ruling (2026-11-22). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The unit of an" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A peer's link scope is" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A commit that removes an address BGP uses is" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The loss of its" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start interfaces first, then" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start eligible routing protocols" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start configured SSH without" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Stagger eligible routing protocol" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "The three ordering decisions" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Order BGP in the" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Proactive dataplane drift sweep" | agrees | Preserves this ruling (2026-12-31). |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "(IP + MPLS) drift" | agrees | Preserves this ruling (2026-12-31). |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Dataplane drift checks use" | agrees | Preserves this ruling (2026-12-31). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Whenever a setting has" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Configuration settings remain in" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "The precedence order in" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "An environment-only bootstrap variable" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Syslog accepts hostnames as" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Logging configuration lives under" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "supports multiple syslog hosts" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Each Docker interop suite" | agrees | New FRR SAFI-4 interop scenarios declare MPLS kernel capabilities. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "End the historical 4.2" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Repair the scoped VPN" | agrees | Preserves this ruling (2026-11-30). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Configuration restore uses the" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "During a live configuration" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Keep the BGP graceful-restart" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `## Subsystems changed` | "When a primary link" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `## Subsystems changed` | "Fast-reroute metrics are split" | agrees | Preserves this ruling (2026-12-04). |
| `docs/architecture/cli/command-completion.md` | Design decisions | `## Subsystems changed` | "key that declares a" | agrees | Preserves this ruling (2026-12-10). |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "with an address group:" | agrees | Preserves this ruling (2026-12-11). |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "Move the bounded change" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | `## Subsystems changed` | "the code should only" | agrees | Preserves this ruling (2026-10-21). |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `## Subsystems changed` | "The token-position rule for" | agrees | Preserves this ruling (2026-12-08). |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `## Subsystems changed` | "The BGP Egress Peer" | agrees | Preserves this ruling (2026-12-01). |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `## Subsystems changed` | "rule must declare an" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `## Subsystems changed` | "then remove order from" | agrees | Preserves this ruling (2026-12-27). |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "at runtime on any platform:" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Ze CLI commands obtain" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Local CLI DNS configuration" | agrees | Preserves this ruling (2026-12-24). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Static policy groups hold" | agrees | Preserves this ruling (2026-12-12). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "All firewall tables referencing" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Refresh the shared expiry" | agrees | Preserves this ruling (2026-12-13). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "The 2026-12-13 cross-table row" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "group entries and remaining" | agrees | Preserves this ruling (2026-12-14). |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `## Subsystems changed` | "The IPsec engine (the" | agrees | Preserves this ruling (2026-12-18). |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `## Subsystems changed` | "is a dependent gate" | agrees | Preserves this ruling (2026-12-19). |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `## Subsystems changed` | "Every shipped optional feature" | agrees | Preserves this ruling (2026-12-21). |
| `docs/architecture/mpls/mpls-kernel.md` | Decision: reuse the IP-route plumbing for the push | `internal/core/mplsfib`, `internal/component/sysrib` | "The system RIB's publication check calls it first, for the primary and for each equal-cost and backup member." | agrees | Withholds single overflowing (>16) routes in sysrib before batch validation stops sysrib (`AC-13`, `R-6`). |
| `docs/architecture/fib/README.md` | The routes the kernel still holds | `internal/component/bgp/reactor`, `internal/plugins/fib/kernel` | "Labeled unicast (SAFI 4) has its routes in the table of unicast, each with the label to push." | agrees | Notes Phase 5 must also check bound SAFI-4 AF_MPLS swaps during planned Graceful Restart (`AC-10`). |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `internal/core/rib/routeinstall`, `internal/component/plugin/server` | "The entry carries the whole path." | agrees | Extends rpc.RouteNextHop with per-member Labels so forked bgp-rib keeps sibling labels (`AC-12`). |
| `standards/rfc/short/rfc8277.md` | Compliance Checklist | `internal/component/bgp/reactor`, `internal/component/bgp/plugins/rib` | "[RFC8277-3.2.2-1] [MUST] If the Network Address of Next Hop field is changed before a SAFI-4 or SAFI-128 route is propagated, the Label field(s) of the propagated route MUST contain the label(s) that is (are) bound to the prefix at the new next hop." | agrees | Closes RFC8277-3.2.2-1 in Phase 4 (withhold/withdraw on missing local label) and Phase 5 (swap + bound label). |
| `standards/rfc/short/rfc8277.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC8277-3.2.2-3] [MUST] It can decide not to propagate the route to the given peer. In that case, if a previous route with the same AFI, SAFI, and prefix (but with fewer labels) has already been propagated to that peer, that route MUST be withdrawn from that peer using the procedure of Section 2.4." | agrees | Validates Phase 4 explicit non-propagation plus prior-route withdrawal (`A-4`, `C-1`) and Phase 5 refusal (`AC-9`). |
| `standards/rfc/short/rfc8277.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC8277-3.2.1-1] [MUST] When a SAFI-4 or SAFI-128 route is propagated, if the Network Address of Next Hop field is left unchanged, the Label field(s) MUST also be left unchanged." | agrees | Preserves `AC-11` (next-hop:unchanged / iBGP without local rewrite). |
| `standards/rfc/short/rfc3032.md` | Compliance Checklist | `internal/component/sysrib`, `internal/core/mplsfib` | "[RFC3032-2.1-1] [MUST] A value of 3 represents the" | agrees | Strips label 3 from every pushed member/tunnel stack in sysrib while keeping it visible in show rib (`AC-3`, `AC-4`). |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A BGP UPDATE with labeled unicast routes, from two or more peers or from a remote peer.
- A label change from LDP, OSPF Segment Routing or RSVP-TE for the route to a BGP next hop.

### Transformation Path
1. `bgp-rib` elects the best route and its siblings, and hands each next hop to the Loc-RIB with its own labels.
2. The system RIB resolves each next hop and puts the labels of the tunnel above the BGP label.
3. The FIB writer installs the route with one label stack for each member.
4. For an announcement with next hop self, Ze binds a local label, installs the swap, and then announces the local label.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-rib` to the Loc-RIB | direct inside the daemon (`locrib.RIB.Insert`), or `ze-plugin-engine:route-install` RPC from forked `bgp-rib` (`routeinstall.Sink` -> `plugin/server.opRouteInstall`) | No |
| Loc-RIB to the system RIB | direct (`routeViewWorkerLocal`), or `ze-sysrib:route-view-*` RPCs | No |
| System RIB to FIB writers | `(system-rib, best-change)` EventBus batch (`ECMPPath.Labels`) | No |
| Label source to the label writer | `(mpls-fib, entry)` / `ze-plugin:mpls-fib-apply` synchronous RPC (`mplsfib.Apply`) | No |
| Owner of the local label to the reactor | open (C-2: `bgp-rib` vs `sysrib`) | No |

### Changed-Wire Census

| Wire | Direction | Role | Package / File | Change |
|------|-----------|------|----------------|--------|
| `bgp-rib:best-change` | internal RIB -> Loc-RIB | writer | `internal/component/bgp/plugins/rib/rib_bestchange.go` (`checkRouteBestChange`) | Populate `ecmpNextHops` with each sibling's resolved/leaked label slice (`locrib.ECMPMember`) |
| `bgp-rib:best-change` | internal RIB -> Loc-RIB | reader | `internal/core/rib/locrib/forwarding_members.go` (`appendForwardingTarget`) | Read per-member labels from `best.ECMP[i].Labels` rather than copying `path.Labels` |
| `ze-plugin-engine:route-install` | forked RIB -> engine | writer | `internal/core/rib/routeinstall/sink.go` (`Sink.InsertForward`) | Encode optional `Labels []uint32` on `rpc.RouteNextHop` (`pkg/plugin/rpc/types.go`) |
| `ze-plugin-engine:route-install` | forked RIB -> engine | reader | `internal/component/plugin/server/dispatch_route.go` (`parseWireNextHops`) | Decode `rpc.RouteNextHop.Labels` into `locrib.Path.ECMP` (validated 20-bit/stack rules) |
| `ze-sysrib:route-view-entry` | daemon -> external sysrib | writer | `internal/component/sysrib/route_view_path.go` (`routeViewCopyEntry`) | Wire type already carries `RouteViewNextHop.Labels`; newly populated for SAFI-4 ECMP siblings |
| `ze-sysrib:route-view-entry` | daemon -> external sysrib | reader | `internal/component/sysrib/projection_path.go` (`prepare`) | Reads per-member `RouteViewNextHop.Labels` into `selectedProjection` |
| `(system-rib, best-change)` | sysrib -> FIB writers | writer | `internal/component/sysrib/sysrib.go` (`resolveMemberChecked`), `nhresolver.go`, `fibimport.go` | Prepend covering tunnel labels above SAFI-4 labels, strip `3`, withhold stack > 16 or un-tunneled remote NH (`C-6`), adjust `PathMTU` |
| `(system-rib, best-change)` | sysrib -> FIB writers | reader | `internal/plugins/fib/kernel/fibkernel.go`, `nexthop_linux.go` | Installs distinct `ECMPPath.Labels` stacks per member via existing `buildMultiPathTargets` |
| `(mpls-fib, entry)` / `ze-plugin:mpls-fib-apply` | label source -> label writer | writer | Owner per `C-2` (`bgp-rib` or `sysrib`) | Emit `ActionAdd` `OpSwap` (using allocator per `C-3`, next-hop shape per `C-5`) and `ActionRemove` after BGP withdraw |
| `(mpls-fib, entry)` / `ze-plugin:mpls-fib-apply` | label source -> label writer | reader | `internal/plugins/fib/kernel/mplsentry.go` (`handleMPLSEntry`, `addMPLSSwap`), `internal/component/plugin/server/dispatch_mpls.go` | Validate via `mplsfib.ValidateEntry`; extend `Entry` / `addMPLSSwap` if `C-5` selects multi-nexthop swaps |
| `BGP MP_REACH_NLRI / MP_UNREACH_NLRI (SAFI 4 and forwarded SAFI 128)` | Ze -> BGP peer | writer | `internal/component/bgp/reactor/filter_delta_handlers.go` (`mpReachNextHopHandler`) | Emit replacement local label alongside rewritten next hop (Phase 5), or withhold/withdraw when unlabelable (Phase 4, `C-1`, `C-7`) |
| `BGP MP_REACH_NLRI / MP_UNREACH_NLRI (SAFI 4 and forwarded SAFI 128)` | Ze -> BGP peer | reader | Remote BGP speaker | Receives local label backed by Ze's `AF_MPLS` swap entry, or no route / explicit withdrawal |

### Integration Points

- Both `in-process` (`locrib.DefaultTables()`) and `forked` (`bgp-rib` / `sysrib` external plugin subprocesses) MUST produce identical FIB stacks and BGP announcements (`AC-12`).
- Label stack overflow (`> 16` after prepending tunnel labels) or missing remote tunnel (under `C-6(a)`) MUST withhold ONLY the affected route with a `ze doctor` diagnostic rather than failing the whole `routeViewValidateOutputTarget` batch (`R-6`).
- Planned restart preservation checks (`registry.ForwardingStateHeld` in `internal/plugins/fib/kernel/forwarding_held.go`) must account for locally bound SAFI-4 `AF_MPLS` swaps before setting the Graceful Restart Forwarding State bit for SAFI 4 (`AC-10`, `docs/architecture/fib/README.md`).

### Architectural Verification

| Requirement | Mechanism | Proof / Enforcement |
|-------------|-----------|---------------------|
| Works in-process and forked | `rpc.RouteNextHop.Labels` + `routeViewCopyEntry` + `mpls-fib-apply` | `test/plugin/mpls-multipath-labels-forked.ci`, `mpls-tunnel-label-forked.ci`, `mpls-next-hop-self-forked.ci` |
| No plugin/subsystem layer violations | `internal/core/rib` and `internal/core/mplsfib` stay leaf packages | `./le arch tier check`, `./le plugin boundary check` |
| Synchronous swap confirmation before wire announce | `mplsfib.Apply` acknowledgment before reactor emits `MP_REACH_NLRI` | Unit and `.ci` tests refusing/stopping `fib-kernel` or triggering `fib-dummy` |
| Label 3 never sent in packet | `sysrib` `imposedLabels` + `mplsfib.ValidateOutLabels` | `TestSysRIBImposesNoImplicitNull`, `TestForwardingMembersLabelsPerTarget` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The three defects happen on a running router as the code reads | the files in Current Behavior | the defect that does not reproduce leaves this spec | a failing test for each defect, before any fix | unvalidated |
| A-2 | The route that covers a BGP next hop carries the Segment Routing or RSVP-TE labels when the resolver reads it | `docs/architecture/core-design.md`, decision of 2026-11-28 | those labels need a source of their own, as LDP does | a system RIB test with each protocol as cover | unvalidated |
| A-3 | The Linux kernel accepts a different label stack on each member of a route, for IPv4 and IPv6 | the member labels that the kernel writer already sends | the group is split or refused | a kernel integration test with two label stacks | unvalidated |
| A-4 | The RFC allows Ze to withhold a route that it cannot label | RFC 8277 Section 3.2.2 read verbatim (`standards/rfc/full/rfc8277.txt`): if S1 cannot propagate the needed label(s) it may "decide not to propagate the route to the given peer" (withdrawing any previous route under Section 2.4) | withholding violates no RFC obligation and serves as a valid Phase 4 first step before Phase 5 local labels | reading Sections 3.2.2 and 4 at design + Phase 4 wire tests | text verified at design; runtime tests pending |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The decision of 2026-11-28 forbids decorating a `bgp` route with an LDP binding. Using the binding of the next hop's prefix can be read as that | the design document check | present it to Thomas as a choice (C-4); do not assume that the decision leaves it open |
| R-2 | A route that forwards by luck today, for example through a router that ignores the label problem, is withdrawn when Ze refuses to install it | a labeled route missing after the upgrade | the refusal names the route, the next hop and the fix |
| R-3 | A local label collides with a label of LDP, RSVP-TE or Segment Routing | the writer refuses the second owner | one source of labels, or ranges that cannot overlap (C-3) |
| R-4 | Two stacked tunnels lower the usable packet size, and large packets are lost | large packets lost, small ones pass | the installed path MTU counts every label |
| R-5 | A label entry for each prefix costs memory and kernel time on a large table | install time for a full table | measure before choosing between a label for each prefix and one for each next hop (C-3) |
| R-6 | A peer sends a deep label stack, the tunnel labels push it over 16, and the refused batch stops the system RIB | AC-13 | the system RIB checks the joined stack and withholds that one route, before it publishes |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Labeled traffic is lost or misdirected, or a labeled route is no longer announced. R-6 would stop all route installation |
| How is it reverted? | Each phase is one commit that can be reverted. No configuration is migrated, unless C-3 adds a label range |
| Who else touches this path? | `spec-vrf-8a-l3vpn-dataplane.md` and `spec-vrf-8b-l3vpn-pe` (closed) need the same tunnel label and local labels; `spec-fib-lfa-backup-takeover.md` rewrites installed routes with repair labels |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Two peers announce one labeled prefix with different labels, `maximum-paths 2` | → | sibling labels in `bgp-rib` | `test/plugin/mpls-multipath-labels.ci` |
| A labeled route whose next hop is reached through an LDP label | → | tunnel label in the system RIB | `test/plugin/mpls-tunnel-label.ci` |
| A labeled route exported to an external peer with the default next hop | → | label field in the reactor | `test/plugin/mpls-next-hop-self.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Two equal-cost peers announce one prefix with labels 100 and 200, `maximum-paths 2` | `ip route` and `show rib` list both next hops, the first with label 100 and the second with label 200 | none |
| AC-2 | As AC-1, then the second peer changes its label to 201 | Only the second next hop changes, to 201 | none |
| AC-3 | As AC-1, but one peer announces Implicit NULL | That next hop has no label, and the other keeps its own. This holds whichever of the two is the best route | none |
| AC-4 | A labeled route has a next hop several hops away, reached through an LDP label. The same for OSPF Segment Routing and for RSVP-TE | The installed route has two labels, the tunnel label above the BGP label, and a packet reaches the far end | none |
| AC-5 | As AC-4, then the tunnel label changes, or the tunnel goes away | The installed route follows without a new BGP UPDATE. Without a tunnel, AC-7 applies | none |
| AC-6 | The BGP next hop is directly connected | The route has the BGP label alone | none |
| AC-7 | The next hop is several hops away and no tunnel reaches it | Ze never sends the bare BGP label to the router in between. What it does instead, and how the operator sees it, is C-6 | none |
| AC-8 | Ze announces a labeled route with itself as next hop | The peer receives a label that `ze show mpls forwarding` lists as installed, and a packet that the peer sends with it reaches the far end. If C-1 chooses to withhold, the peer receives no route and the operator sees why | none |
| AC-9 | As AC-8, but the label writer refuses the entry, or none runs | The route is not announced, and `ze doctor` names the cause and the fix | none |
| AC-10 | The route of AC-8 is withdrawn, or Ze restarts | The label is released only after the withdrawal is sent. After a restart the peer never holds a label that Ze does not forward | none |
| AC-11 | Ze announces a labeled route and keeps the received next hop | The peer receives the received label unchanged | none |
| AC-12 | AC-1 to AC-10 with `bgp-rib` and the system RIB as separate processes | Same results | none |
| AC-13 | The BGP labels and the tunnel labels together exceed 16 | Ze does not install that route and reports it. All other routes stay installed and keep changing | none |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Balances labeled traffic over two providers | UPDATE, election, Loc-RIB, system RIB, kernel route with two label stacks | `bgp-labeled-multipath-frr` |
| 2 | Reaches a remote provider edge router over LDP | UPDATE, next hop resolution, LDP binding, kernel route with two labels | `bgp-labeled-remote-next-hop-ldp-frr` |
| 3 | Joins two networks with Ze as the border router | UPDATE, local label, kernel swap, UPDATE to the external peer | `bgp-labeled-next-hop-self-frr` |

## 🧪 TDD Test Plan

### Unit Tests

The names are proposals. Each fails on today's code, except the last one.

| Test | Validates | Status |
|------|-----------|--------|
| `TestMultipathSiblingKeepsItsLabel` (`internal/component/bgp/plugins/rib`) | AC-1, AC-2, AC-3 | |
| `TestForwardingMembersLabelsPerTarget` (`internal/core/rib/locrib`) | AC-1: a label change of one target updates the group | |
| `TestSinkCarriesMemberLabels` (`internal/core/rib/routeinstall`) | AC-12 | |
| `TestRouteInstallCarriesECMPMemberLabels` (`internal/component/plugin/server`) | AC-12: `parseWireNextHops` preserves per-member `Labels` across forked `route-install` | |
| `TestSysRIBTunnelLabelAboveBGPLabel` (`internal/component/sysrib`) | AC-4 for each label source (LDP, OSPF SR, RSVP-TE) and `PathMTU` propagation | |
| `TestSysRIBTunnelLabelChangeReachesDependents` (`internal/component/sysrib`) | AC-5 | |
| `TestSysRIBNoBareLabelToRemoteNextHop` (`internal/component/sysrib`) | AC-7 (behavior settled by `C-6`) | |
| `TestSysRIBDeepStackWithholdsOneRoute` (`internal/component/sysrib`) | AC-13 (single-route withhold keeps sibling routes installed) | |
| `TestNextHopSelfAnnouncesInstalledLabel` (`internal/component/bgp/reactor`) | AC-8, AC-9, AC-10 (behavior settled by `C-1`, `C-2`, `C-3`, `C-5`, `C-7`) | |
| `TestNextHopUnchangedKeepsLabel` (`internal/component/bgp/reactor`) | AC-11, green today | |

Note on `TestSysRIBImposesNoImplicitNull` (`internal/component/sysrib`): reconciled
on HEAD (2026-12-31) -- the test already uses directly connected gateways for
labeled test cases and recursive gateways only when `imposed` is empty, so no
test-judge edit to it is needed.

### Boundary Tests (numeric inputs)

| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Label stack with the tunnel labels | 1-16 labels | 16 | N/A | 17 |
| Local label | 16-1048575, or the range of C-3 | 1048575 | 15 | 1048576 |

### Functional Tests

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `mpls-multipath-labels` | `test/plugin/` | AC-1 to AC-3 in the installed route | |
| `mpls-tunnel-label` | `test/plugin/` | AC-4 to AC-7 in the installed route | |
| `mpls-next-hop-self` | `test/plugin/` | AC-8 to AC-11 in the announced route and the label entry | |
| the same three with separate processes | `test/plugin/` | AC-12 | |
| kernel forwarding | the kernel integration tests | packets with the right labels on the wire, for IPv4 and IPv6 | |

### Interop Tests (Scope: protocol)

| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-labeled-multipath-frr` | `test/interop/scenarios/` | FRR, two peers | Each peer receives its own label, and traffic passes over both | |
| `bgp-labeled-remote-next-hop-ldp-frr` | `test/interop/scenarios/` | FRR, a transit router with LDP and a remote peer | Traffic crosses a transit router that does not know the prefix | |
| `bgp-labeled-remote-next-hop-sr-frr` | `test/interop/scenarios/` | FRR with OSPF Segment Routing | The same over a Segment Routing label | |
| `bgp-labeled-next-hop-self-frr` | `test/interop/scenarios/` | FRR on both sides of Ze | FRR sends traffic with Ze's label, and it reaches the other side | |

FRR announces Implicit NULL for a prefix that it originates, according to the
review that found these defects. A scenario that needs an ordinary label must
therefore take the route from a router behind FRR, or set the label. Read FRR's
source before writing the check. An RSVP-TE scenario needs a peer that supports
it, so find one at design, or prove that case with the kernel test.

## Subsystems changed

- `internal/component/bgp/plugins/rib` - hands the label of each equal-cost next hop to the Loc-RIB; hosts Phase 5 local label allocator if C-2 chooses `bgp-rib`
- `internal/component/bgp/reactor` - withholds/rewrites the label field of a SAFI-4 or forwarded SAFI-128 route when next hop changes
- `internal/core/rib` - per-member `Labels` on `locrib.Path.ECMP` / `appendForwardingTarget` and forked `routeinstall.Sink`
- `internal/component/plugin/server` - decodes `RouteNextHop.Labels` in `parseWireNextHops` for forked `bgp-rib`
- `internal/component/sysrib` - applies `ResolveWithTransport` tunnel labels and `PathMTU` to table-254 SAFI-4 routes, withholds stack > 16 or un-tunneled remote NH per C-6; hosts Phase 5 local label allocator if C-2 chooses `sysrib`
- `internal/core/mplsfib` - BGP-LU label source constant (and ECMP swap fields if C-5 selects `(a)`)
- `pkg/plugin/rpc` - optional `Labels []uint32` on `rpc.RouteNextHop`

`internal/plugins/fib/kernel` joins this list in Phase 5 if `C-5` chooses `(a)` (ECMP `AF_MPLS` swaps) and for `HoldsForwardingState` swap verification during planned Graceful Restart (`AC-10`).

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Open (C-3/C-4) | No new config/RPC for Phases 1-4; optional label range (`C-3`) or tunnel selection (`C-4`) leaves live in `internal/component/bgp/yang/` and `internal/component/sysrib/yang/` |
| YANG validation constraints | Open (C-3) | Any label-range leaf uses `16..1048575` bounds matching `mplsfib.MaxLabel` via `ze-types.yang` |
| YANG custom validators | Open (C-3) | Reject overlapping LDP/RSVP-TE/EPE/L3VPN/BGP-LU label bounds at config verify if `C-3(b)` adds an operator range |
| CLI commands/flags | No | `show rib`, `show mpls forwarding`, and `ze doctor` reuse existing operational surfaces |
| CLI grammar (keyword before value) | No | No new CLI command added |
| Editor autocomplete | Open (C-3/C-4) | Automatic from YANG enums/ranges if `C-3`/`C-4` adds configuration leaves |
| Functional test for new RPC/API | Yes | Additive `rpc.RouteNextHop.Labels` on `ze-plugin-engine:route-install` covered by forked `test/plugin/mpls-multipath-labels-forked.ci` |
| Pipe completeness | No | Existing `show rib` / `show mpls forwarding` commands already route through `ApplyPipes` |
| Env var registration | No | No `environment/` setting added |
| Doctor check for runtime dependencies | Yes | Owning package registers doctor check + `diagnostic.Register` code for C-6 un-tunneled remote next hop (`AC-7`), stack > 16 (`AC-13`), and C-1/AC-9 label-writer refusal (`bgp-rib` / `sysrib`), with unit + `.ci` coverage |
| Doctor code per problem class | Yes | Distinct lowercase kebab-case `doctor-*` codes with `Fix` naming the prefix, next hop, and remediation for: missing tunnel (`AC-7`), stack overflow (`AC-13`), and local-label writer refusal/withhold (`AC-8`/`AC-9`) |
| Prometheus counters/metrics | Yes | Counters for SAFI-4 withdrawn/withheld routes (un-tunneled NH, stack > 16, next-hop-self withhold) and active local SAFI-4 swap labels registered in owning plugin |
| BGP family surface (new SAFI / capability / attribute) | No | SAFI 4 and SAFI 128 are already registered; no new SAFI, capability (Multiple Labels Cap 8 stays out of scope), or path attribute is added |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/mpls-ldp-rsvp-te.md` (`Scope gaps` currently names all three defects and cites this spec; update after Phases 2, 3, and 5) |
| 2 | Config syntax changed? | Open (C-3/C-4) | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` only if `C-3` or `C-4` adds operator config leaves |
| 3 | CLI command added/changed? | No | Verified: no new CLI command (`show mpls forwarding` / `show rib` unchanged) |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/architecture/forked-route-install.md` (`rpc.RouteNextHop.Labels`) |
| 5 | Plugin added/changed? | No | No plugin added or removed |
| 6 | Has a user guide page? | Yes | `docs/guide/mpls.md`, `docs/features/bgp-protocol.md`, `docs/guide/graceful-restart.md` (`AF_MPLS` swaps on planned restart) |
| 7 | Wire format changed? | Yes | Outbound `MP_REACH_NLRI` / `MP_UNREACH_NLRI` updates under RFC 8277 §3.2.2; document behavior in `docs/features/bgp-protocol.md` and `docs/guide/mpls.md` |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/architecture/forked-route-install.md` (optional `labels` on `RouteNextHop`) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc8277.md` (`RFC8277-3.2.2-1` gap cleared once Phases 4/5 land, plus `RFC8277-2.5-*` / `3.2.2-3` / `4-*` test links) and `standards/rfc/short/rfc3032.md` (`3.6-2` / `2.4.3-1` notes if LDP tunnel MTU resolved) |
| 10 | Test infrastructure changed? | No | Uses existing `test/plugin/` netns and `test/interop/` Docker lab runners |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `docs/comparison.md` and `website/compare/bgp.md` (both state "Labeled unicast can carry the wrong label when Ze becomes the next hop") |
| 12 | Internal architecture changed? | Yes | `docs/architecture/rib/unified-locrib.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/fib/README.md`, and `docs/architecture/core-design.md` (if `C-4` amends 2026-11-28) |
| 13 | Route metadata keys added/changed? | No | Verified in `docs/architecture/meta/README.md`: no `policyview` metadata keys added |
| 14 | Prometheus counters added/changed? | Yes | Document new BGP-LU withhold/local-label metrics in `docs/plugin-development/metrics.md` or BGP/sysrib telemetry section during Phase 3/5 |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `website/data/release-components.json` (`mpls` `limitations` explicitly names all three defects today) |
| 16 | Any changed source file referenced by existing doc source anchors? | Advisory | `./le spec citation anchors` found 185 docs referencing files under `## Subsystems changed` (`docs/architecture/core-design.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/fib/README.md`, `docs/guide/graceful-restart.md`, `docs/guide/mpls.md`, `features/mpls-ldp-rsvp-te.md`, etc.); affected docs are listed in rows 1..15 above and `### Public Pages`; unaffected docs are unchanged and verified during implementation |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/mpls.md` and `docs/guide/configuration.md` (verify any `ipv4/mpls-label` examples remain valid) |

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/mpls-ldp-rsvp-te.md` | `Scope gaps` lists the three BGP labeled-unicast defects; remove each resolved gap as its phase lands | Phases 2, 3, 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/mpls.md`, `docs/features/bgp-protocol.md`, `docs/guide/graceful-restart.md` | `docs/guide/mpls.md` explicitly lists the three broken cases; `docs/features/bgp-protocol.md` and `docs/guide/graceful-restart.md` note label behavior / planned-restart SAFI-4 swap preservation once Phase 5 lands | Phases 2, 3, 4, 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/data/release-components.json` (`mpls` entry); `none: rg -n -i "labeled unicast\|labeled-unicast\|8277\|mpls-label" website/use-cases/ website/faq/ website/labs/ website/guides/` | `release-components.json` repeats the three BGP-LU limitations verbatim; update as phases complete | Phases 2, 3, 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `docs/comparison.md`, `website/compare/bgp.md`; `none: rg ... website/compare/nos.md` | Both state "Labeled unicast can carry the wrong label when Ze becomes the next hop" | Phase 4 / Phase 5 |
| Wiki (`grep -il "mpls\|labeled" ../wiki/*.md`) | Follow-on sync for `docs/guide/mpls.md`, `docs/features/bgp-protocol.md`, `docs/guide/graceful-restart.md` | Update mirrored operator docs once feature phases land | wiki sync |

## Design presentation

### What changes

An operator running BGP labeled unicast (SAFI 4, IPv4 or IPv6) sees three concrete correctness fixes:
1. With `maximum-paths > 1`, each equal-cost member in `show rib` and Linux `ip route` receives the specific label stack that peer advertised (or none when that peer sent Implicit NULL `3`), and updating one sibling's label updates only that member.
2. When a SAFI-4 next hop is several hops away across an LDP, OSPF Segment Routing, or RSVP-TE tunnel, Ze pushes the BGP label underneath the covering tunnel's label stack (minus any Implicit NULL and subtracting full stacked label overhead from `PathMTU`), tracks covering tunnel/LDP binding changes dynamically, and never sends a bare BGP label into an un-tunneled transit core (reporting missing tunnels or >16-deep stacks via `ze doctor` while keeping sibling routes installed).
3. When Ze rewrites NEXT_HOP to itself (default toward external peers via `next-hop:auto`, or explicit `next-hop:self`), Ze never leaks an upstream peer's un-swapped label onto the wire: Phase 4 withholds/withdraws unlabelable SAFI-4 (and, subject to `C-7`, forwarded SAFI-128) routes cleanly under RFC 8277 Section 3.2.2, and Phase 5 allocates a local MPLS label, installs the `AF_MPLS` swap synchronously before advertising the new label, and withdraws before freeing the label on route removal or planned restart (`AC-10`).

### Before and after

1. **Equal-cost multipath (`maximum-paths 2`, peers P1 with label 100 and P2 with label 200):**
   - Before: Linux FIB programs `nexthop via P1 encap mpls 100` and `nexthop via P2 encap mpls 100` (P2 receives label 100 instead of 200).
   - After: Linux FIB programs `nexthop via P1 encap mpls 100` and `nexthop via P2 encap mpls 200`; if P2 announces Implicit NULL (`3`), P2 carries no encap while P1 keeps `100`.
2. **Multi-hop BGP next hop reached via LDP label 24001 (or OSPF SR / RSVP-TE):**
   - Before: `sysrib` resolves gateway `G1` via `Resolve` and installs bare BGP stack `[100]` (`ip route ... encap mpls 100 via G1`). Router `G1` receives unknown label `100`.
   - After: `sysrib` resolves via `ResolveWithTransport` and installs `[24001, 100]` (`encap mpls 24001/100 via G1`) when `len <= 16`; if no tunnel exists, it refuses the bare push (`C-6`) and raises `ze doctor`.
3. **Export toward an external peer (`next-hop:auto` -> self):**
   - Before: Ze advertises `MP_REACH_NLRI` with Ze's own address as next hop and the upstream peer's label `100`, with no matching `AF_MPLS` swap in `show mpls forwarding`.
   - After: Phase 4 withholds the unlabelable route (with explicit withdrawal if previously sent) and raises a `ze doctor` diagnostic (`C-1`); Phase 5 allocates local label `L_local` (`show mpls forwarding` shows `L_local -> swap [tunnel..., 100] via G1`), receives synchronous confirmation from `mplsfib.Apply`, and only then announces `L_local`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Rewriting SAFI-4 labels purely inside `sysrib` without keeping sibling labels in `bgp-rib` / `locrib` | `sysrib` has no visibility into un-selected BGP multipath siblings after election strips them; per-member labels must cross `bgp-rib` -> `locrib` (`ECMPMember`) -> `route-install` (`rpc.RouteNextHop`) |
| Letting a single `ValidateOutLabels` failure fail the entire `sysrib` batch when a tunnel + BGP stack exceeds 16 | Violates isolation (`R-6`, `AC-13`): one peer's deep stack would wedge unrelated routes; per-route withholding before batch publication contains the fault |
| Allocating local SAFI-4 labels lazily in the background after BGP advertisement | Race condition breaks RFC 8277 Section 3.2.2 and causes blackholed MPLS frames until kernel install settles; `mplsfib.Apply` provides synchronous confirmation before wire send |

### Documents departed from

`none` at this stage. Note open risk `R-1` / Choice `C-4`: `docs/architecture/core-design.md` (decision of 2026-11-28) forbids decorating `bgp` routes with LDP bindings; Phase 3 only touches tunnel hops covering a BGP next hop (matching L3VPN `ResolveWithTransport`), and Thomas's decision on `C-4` settles whether SAFI-4 table-254 lookup is allowed under that rule or explicitly amends `core-design.md`.

### Choices for Thomas

Nothing here is decided. A recommendation is the author's reading.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What Ze does when it sets itself as next hop | (a) recommended: first withhold the route (Phase 4 so wrong labels stop immediately with `ze doctor`), then add a local label and announce again (Phase 5); (b) only withhold; (c) go straight to local label in one step | |
| C-2 | Which part of Ze owns the local label and its swap | (a) `bgp-rib`, which already holds `l3vpnLabelAllocator` and `(mpls-fib, entry)` plumbing (`rib_l3vpn_label.go`) plus selected path revisions/withdrawals; (b) the system RIB, which knows gateways and resolved tunnel labels (note: requires reverse channel from `sysrib` back to BGP reactor before export) | |
| C-3 | Where the local label comes from, and how many there are | (a) shared label allocator across LDP, RSVP-TE, Segment Routing, L3VPN, and BGP; (b) partitioned static/configurable range (`l3vpnLabelMin` uses `100000..1048575` today for `SourceL3VPN`). In both cases: one label per `(prefix, rewrite)` vs one shared label per next-hop set (per-prefix follows Junos/IOS-XR `advertise-label` semantics; per-NH trades per-prefix MPLS ingress swaps for shared label scale if many prefixes share a NH) | |
| C-4 | Which tunnel Ze uses when several reach the BGP next hop (and `R-1` LDP scope check) | (a) recommended: follow the covering route in `locrib` (`ResolveWithTransport`, matching L3VPN PE: use explicit RSVP-TE / OSPF SR labels on the winning covering path, else covering-hop LDP binding if the covering route is LDP-decoratable `ospf`/`isis`/`static`); (b) explicit operator preference order (e.g., RSVP-TE > SR > LDP). Confirm whether using covering-hop LDP bindings for table-254 SAFI-4 routes is permitted under the 2026-11-28 `core-design.md` rule (`R-1`) | |
| C-5 | How a local label forwards over several equal-cost next hops (`AC-1` + `AC-8`) | (a) extend `mplsfib.Entry` and `fib-kernel` `addMPLSSwap` with ECMP multi-nexthop swap (`RTA_MULTIPATH` under `AF_MPLS`); (b) swap to the single best next hop first while ECMP swap support lands later | |
| C-6 | What Ze does when no tunnel reaches a multi-hop BGP next hop | (a) recommended: withhold installation in `sysrib` and report via `ze doctor` (never push a bare BGP label into an MPLS-unaware hop); (b) treat the BGP next hop as unresolvable in `bgp-rib` so another BGP path with a valid tunnel can win | |
| C-7 | Forwarded VPN route (SAFI 128) when a non-PE RR/ASBR rewrites next hop to self | (`spec-vrf-8b-l3vpn-pe` now handles PE-originated VRF export with local per-(VRF, AF) `OpPop` labels; forwarded SAFI-128 ASBR/Option-B next-hop-self still passes through `mpReachNextHopHandler` un-swapped): (a) recommended: withhold forwarded SAFI-128 routes on next-hop-self until ASBR Option-B swaps are designed (`RFC8277-3.2.2-1` covers both SAFI 4 and SAFI 128); (b) leave SAFI-128 ASBR relay untouched and scope `RFC8277-3.2.2-1` exception/split to SAFI-128 ASBR spec | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add the three failing functional `.ci` tests (`mpls-multipath-labels.ci`, `mpls-tunnel-label.ci`, `mpls-next-hop-self.ci`), confirming each reproduces its defect against current HEAD (`A-1`).
   - Tests: `test/plugin/mpls-multipath-labels.ci`, `test/plugin/mpls-tunnel-label.ci`, `test/plugin/mpls-next-hop-self.ci`
   - Verify: all three tests exist and fail specifically for the three defects (wrong sibling label, missing tunnel label, un-installed local label).
2. **Phase: Multipath labels (unblocked, no C-N choices)** -- carry per-sibling `Labels` from `bgp-rib` (`checkRouteBestChange`) through `locrib` (`Path.ECMP` / `appendForwardingTarget`), `rpc.RouteNextHop`, `routeinstall.Sink`, and `plugin/server.parseWireNextHops` to `sysrib` and `fib-kernel` (`AC-1`..`AC-3`, `AC-12`).
   - Tests: `TestMultipathSiblingKeepsItsLabel`, `TestForwardingMembersLabelsPerTarget`, `TestSinkCarriesMemberLabels`, `TestRouteInstallCarriesECMPMemberLabels`, `mpls-multipath-labels`, `mpls-multipath-labels-forked`, `bgp-labeled-multipath-frr`
   - Verify: new unit/functional/interop tests fail before edit, pass after, and `AC-1`..`AC-3` pass in both in-process and forked modes.
3. **Phase: Tunnel label (after `C-4` and `C-6`)** -- extend `ResolveWithTransport` / `resolveMemberChecked` to table-254 SAFI-4 routes, propagate covering tunnel `PathMTU` across total label stack overhead (`R-4`), keep LDP/IGP/RSVP-TE cascade updates reaching SAFI-4 dependents (`AC-5`), and withhold single overflowing (>16) or un-tunneled routes with `ze doctor` (`AC-4`..`AC-7`, `AC-13`, `R-6`).
   - Tests: `TestSysRIBTunnelLabelAboveBGPLabel`, `TestSysRIBTunnelLabelChangeReachesDependents`, `TestSysRIBNoBareLabelToRemoteNextHop`, `TestSysRIBDeepStackWithholdsOneRoute`, `mpls-tunnel-label`, `mpls-tunnel-label-forked`, `bgp-labeled-remote-next-hop-ldp-frr`, `bgp-labeled-remote-next-hop-sr-frr`
   - Verify: failing tests turn green, directly connected SAFI-4 routes still push single BGP label (`AC-6`), and batch isolation keeps sibling routes installed on >16 overflow.
4. **Phase: No false label (after `C-1` and `C-7`)** -- prevent exporting any SAFI-4 (and forwarded SAFI-128 per `C-7`) route whose next hop changed to self without a bound local swap label, sending explicit withdrawals when previously advertised and reporting via `ze doctor` (`RFC8277-3.2.2-1`).
   - Tests: `TestNextHopUnchangedKeepsLabel`, withdraw-on-next-hop-self unit/functional checks in `internal/component/bgp/reactor` and `mpls-next-hop-self.ci`
   - Verify: unchanged-NH (`next-hop:unchanged` / iBGP) keeps upstream label (`AC-11`), while `next-hop:self`/`auto` with no local label never leaks the upstream label.
5. **Phase: Local label & swap (after `C-2`, `C-3`, `C-5`)** -- allocate local MPLS labels, install `AF_MPLS` swaps synchronously via `(mpls-fib, entry)` / `mpls-fib-apply` before reactor advertisement (`AC-8`), withhold + raise `ze doctor` when label writer refuses or is absent (`AC-9`), order BGP withdrawal before label release and integrate planned-restart `AF_MPLS` swap checks (`AC-10`), and add ECMP swap support if `C-5(a)` is chosen.
   - Tests: `TestNextHopSelfAnnouncesInstalledLabel`, boundary tests (`1..16` stack, local label pool range), `mpls-next-hop-self`, `mpls-next-hop-self-forked`, kernel packet forwarding proof, `bgp-labeled-next-hop-self-frr`
   - Verify: end-to-end FRR packets forwarded across Ze with Ze's installed local label in both in-process and forked modes; `./le doc check all`, `./le rfc check`, and `features/mpls-ldp-rsvp-te.md` / public pages updated cleanly.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every `AC-1`..`AC-13` has an implementation and passing test |
| Feature completeness | Every user story has an end-to-end path verified in `.ci` and interop (no unlinked gaps) |
| Forked process parity | `route-install` (`rpc.RouteNextHop.Labels`), `route-view-*`, and `mpls-fib-apply` behave identically when `bgp-rib` and `sysrib` run as external subprocesses (`AC-12`) |
| Ordering invariant | Local `AF_MPLS` swap installation is synchronously acknowledged (`mplsfib.Apply`) before BGP `MP_REACH_NLRI` is sent; BGP `MP_UNREACH_NLRI` is sent before releasing `AF_MPLS` swap (`AC-10`) |
| Stack and Implicit NULL invariants | Label `3` stays visible in `show rib` yet is stripped in `sysrib` (`imposedLabels`); total tunnel+BGP stack > 16 withholds only the single route before batch validation (`AC-13`) |
| Operator errors and doctor codes | Missing tunnel (`AC-7`), >16 stack (`AC-13`), and unlabelable/writer-refused next-hop-self (`AC-8`/`AC-9`) use `opererr`/structured `doctor-*` codes naming prefix, next hop, and fix (`ai/rules/user-facing-errors.md`) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Per-sibling BGP-LU labels through `bgp-rib`, `locrib`, `routeinstall`, `plugin/server`, `sysrib`, and `fib-kernel` | Scoped Go tests + `./le test functional plugin` (`mpls-multipath-labels*`) |
| Covering tunnel label + `PathMTU` resolution & >16 batch isolation in `sysrib` | Scoped `sysrib` Go tests + `mpls-tunnel-label*` + FRR LDP/SR interop |
| RFC 8277 §3.2.2 next-hop-self non-leak & synchronous `AF_MPLS` local-swap allocation | Scoped `reactor`/`bgp-rib`/`mplsfib`/`fib-kernel` tests + `mpls-next-hop-self*` + `bgp-labeled-next-hop-self-frr` |
| Updated `standards/rfc/short/rfc8277.md`, `features/mpls-ldp-rsvp-te.md`, `docs/`, and comparison pages | `./le rfc check`, `./le doc check all`, `./le feature report` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Malformed / excessive incoming label stacks | Reject/withhold stacks > `mplsfib.MaxLabelStack` (`16`) per route in `sysrib` before FIB batch check (`AC-13`, prevents remote DoS stopping `sysrib`) |
| Label spoofing / un-owned label leakage | External peers receive only locally allocated `AF_MPLS` swap labels (`AC-8`) and never un-owned upstream labels; label release ordered after withdrawal (`AC-10`) prevents transient misdelivery |
| Wire input validation across forked boundary | `plugin/server` `parseWireNextHops` and `routeViewValidateOutputTarget` validate every member `Labels` slice (20-bit max, no `3`, max depth `16`) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior; if misunderstood -> RESEARCH |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Functional test fails | Check the AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Kernel / VPP behavior differs from assumption | Record observed behavior in `### Facts` / `## Design Insights` and re-check `C-5`/`C-6` |

## Design Insights

- **HEAD reconciliation (`2026-12-31`):** `sysrib` already solves recursive transport-label stacking (`ResolveWithTransport` + `applyLabelBindings` cascade) for cross-table L3VPN routes (`table 1000..1999`), and `bgp-rib` already solves synchronous `AF_MPLS` local-label allocation (`l3vpnLabelAllocator` via `mpls-fib-apply`) for per-(VRF, AF) pops, so both mechanisms provide proven patterns to extend rather than build from scratch.
- **Planned restart coupling:** Because `docs/architecture/fib/README.md` currently assumes Ze installs no `AF_MPLS` entries for SAFI 4, Phase 5 must update `fib-kernel` planned-restart preservation checks (`HoldsForwardingState`) so Graceful Restart does not keep stale Forwarding State bits if local SAFI-4 swaps were lost (`AC-10`).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `key-omits-a-fact-the-builder-uses.md` | 2026-12-22 | BGP labeled unicast multipath, labels of the siblings |
| `validated-value-discarded-by-its-caller.md` | 2026-12-22 | System RIB next-hop resolver, label of the tunnel |
| `announced-before-it-is-installed.md` | 2026-12-22 | BGP labeled unicast with next hop self, label never installed |

## Known Limitations

- Several labels in one route are not covered.
- VPP is not covered.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 8277 Section 3.2.2 | An external peer with no export filter: the announced label is bound to the prefix at Ze | `next-hop:unchanged` keeps the received label | `mpls-next-hop-self` | `TestNextHopUnchangedKeepsLabel` |
| RFC 8277 Section 4 | A remote next hop: the BGP label is pushed, then the packet is tunneled to the next hop | none | `mpls-tunnel-label` | none |
| RFC 8277 Section 2.5 | Several paths: each path is used with its own label | `maximum-paths` | `mpls-multipath-labels` | none |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: the scoped package tests of each subsystem above, `./le test functional plugin`, and the interop scenarios above
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] The row `RFC8277-3.2.2-1` states what Ze does after this work
- [ ] The public pages above are true after each phase

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features
