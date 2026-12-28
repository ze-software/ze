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
| Updated | 2026-12-22 |

## Task

A BGP labeled unicast route (SAFI 4, RFC 8277) binds a label to a prefix at one
next hop. A packet reaches its destination only if each router on the way
receives a label that this router gave out. Ze breaks that in three places. All
three were found by reading the code, and none was reproduced on a running
router yet.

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
- forwarding for VPN routes (SAFI 128), which `spec-vrf-8a-l3vpn-dataplane.md` and
  `spec-vrf-8b-l3vpn-pe` (closed) own. The announcement of a VPN route with a changed
  next hop is in scope, because `RFC8277-3.2.2-1` covers both families (C-7);
- the same behavior on VPP, which is planned after the release;
- SRv6 for labeled unicast (`spec-srv6-labeled-unicast.md`).

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/rib/unified-locrib.md` - the Loc-RIB, the forwarding group and the LDP step
  → Constraint: the system RIB works the same inside the daemon and as a separate process.
  → Constraint: a member of another protocol keeps that protocol's own labels.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - how `bgp-rib` stores labels and multipath siblings
  → Constraint: each path of a labeled prefix has its own label, and a relabel replaces the label of that path only.
- [ ] `docs/architecture/mpls/mpls-kernel.md` - label entries in the kernel, their owners and refusals
  → Constraint: a caller must not advertise forwarding that the label writer refused.
- [ ] `docs/architecture/core-design.md`, `## Design decisions` - next hop rewriting and MPLS ingress
  → Decision (2026-11-23): an automatic `next-hop:auto` at the end of the export chain rewrites to self towards an external peer.
  → Decision (2026-11-28): label pushes go through the Loc-RIB and the system RIB. The `(mpls-fib, entry)` event carries swaps and pops, not pushes in the main table.
  → Constraint (2026-11-28): the system RIB must not decorate a `bgp` route with an LDP binding. See R-1.
- [ ] `docs/architecture/forked-route-install.md` - routes from a producer in its own process

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc8277.md` - Sections 2.5, 3.2.1, 3.2.2 and 4
  → Constraint: Section 3.2.2 requires the label bound to the prefix at the new next hop.
  → Constraint: Section 4 requires the received labels to be pushed first, and the packet to be tunneled to the next hop after that.
- [ ] `standards/rfc/short/rfc3031.md`, `standards/rfc/short/rfc3032.md` - label operations and Implicit NULL
  → Constraint: label 3 (Implicit NULL) never travels in a packet.

**Key insights:**
- Most of the per-member path exists already. The labels are lost where BGP hands its siblings to the Loc-RIB.
- The next-hop resolver reads the route that covers the BGP next hop, labels included, and returns the gateway without them.
- Ze has no label range shared by its protocols, so BGP has nowhere to take a local label from.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `checkRouteBestChange` reads the labels of the winner. For each sibling it keeps the next hop address and not the label.
- [ ] `internal/core/rib/locrib/forwarding_members.go` - `appendForwardingTarget` gives each target of a path's equal-cost set the labels of the path, so of the winner.
- [ ] `internal/core/rib/routeinstall/sink.go` - `wireNextHops` sends the address, device, on-link flag and weight of each equal-cost next hop. The public type has no field for labels.
- [ ] `internal/component/sysrib/nhresolver.go` - `Resolve` follows the covering routes and returns the gateway, device and metric. It drops their labels.
- [ ] `internal/component/sysrib/ldp_binding.go` - `decorateLDPPath` returns at once for a route that has labels, looks up the binding of the route's own prefix, and serves only protocols that registered for it.
- [ ] `internal/component/bgp/reactor/filter_delta_handlers.go` - `mpReachNextHopHandler` writes the new next hop and copies the NLRI, which holds the label, unchanged.
- [ ] `internal/core/mplsfib/label.go` - `ValidateOutLabels` holds the checks that every label writer applies, including the stack limit of 16. Its comment says that the system RIB's publication check refuses the whole batch for one bad stack, which stops the system RIB.

**Behavior to preserve:**
- A labeled route from a directly connected next hop is sent with its BGP label alone.
- Implicit NULL is stored and shown as received, and is not sent.
- A route whose next hop Ze does not change keeps the received label (RFC 8277 Section 3.2.1).
- LDP labels on OSPF, IS-IS and static routes.

**Behavior to change:** the three defects in `## Task`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Labels of each forwarding member | `internal/core/rib/locrib`, `ForwardingMember`; `internal/component/sysrib`, `forwardingPath`; `docs/architecture/rib/unified-locrib.md` | Carries, compares and publishes a label stack for each member, up to the kernel route | Extends: BGP supplies the label of each sibling. The path after that stays |
| Recursive next-hop resolver | `internal/component/sysrib/nhresolver.go`, `Resolve`, `CoveredNHs` | Finds the gateway, and re-evaluates dependent routes when a covering route changes | Extends: it also returns the labels of the tunnel. The same tracking carries a label change |
| LDP binding step | `internal/component/sysrib/ldp_binding.go`, `decorateLDPPath`, `applyLabelBindings` | Adds an LDP label to an unlabeled route of a registered protocol | Extends: the binding of the prefix that covers the BGP next hop supplies the tunnel label. A binding change must also reach the routes that resolve through it |
| Segment Routing and RSVP-TE labels | `docs/architecture/core-design.md`, `## Design decisions`, 2026-11-28 | Each protocol puts its labels on its own Loc-RIB path; RSVP-TE also gives the path MTU | Extends: the covering path already holds them, so the resolver can return them with no new source |
| Label entries in the kernel | `internal/core/mplsfib`, `Entry`, `Apply`; `docs/architecture/mpls/mpls-kernel.md` | Installs a swap or a pop for LDP and RSVP-TE, and answers whether the writer accepted it. An entry has one next hop | Extends: BGP becomes a label source. An entry for an equal-cost group is open (C-5) |
| Label ranges of LDP, RSVP-TE and Segment Routing | `docs/architecture/mpls/mpls-kernel.md` | Each protocol picks labels from its own range. The kernel writer refuses a label that another source owns | Open (C-3): BGP needs labels that none of them uses |
| Next hop rewrite at export | `internal/component/bgp/reactor`, `mpReachNextHopHandler` | Rewrites the next hop once for each destination | Extends: the label field changes together with the next hop, or the route is not sent |

## Design documents

(fill during design from `./le spec design documents`)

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
| `bgp-rib` to the Loc-RIB | direct inside the daemon, the `route-install` call from a separate process | No |
| Loc-RIB to the system RIB | direct, or the `route-view-*` calls | No |
| Label source to the label writer | the `(mpls-fib, entry)` event | No |
| Owner of the local label to the reactor | open (C-2) | No |

### Changed-Wire Census

(fill during design: `route-install` gains labels for each equal-cost next hop,
and the label field of an announced route changes)

### Integration Points

(fill during design)

### Architectural Verification

(fill during design)

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The three defects happen on a running router as the code reads | the files in Current Behavior | the defect that does not reproduce leaves this spec | a failing test for each defect, before any fix | unvalidated |
| A-2 | The route that covers a BGP next hop carries the Segment Routing or RSVP-TE labels when the resolver reads it | `docs/architecture/core-design.md`, decision of 2026-11-28 | those labels need a source of their own, as LDP does | a system RIB test with each protocol as cover | unvalidated |
| A-3 | The Linux kernel accepts a different label stack on each member of a route, for IPv4 and IPv6 | the member labels that the kernel writer already sends | the group is split or refused | a kernel integration test with two label stacks | unvalidated |
| A-4 | The RFC allows Ze to withhold a route that it cannot label | RFC 8277 Section 3.2.2 binds a route that is propagated | withholding is not a valid first step for defect 3 | reading Sections 3.2.2 and 4 again at design | unvalidated |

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
| `TestSysRIBTunnelLabelAboveBGPLabel` (`internal/component/sysrib`) | AC-4 for each label source | |
| `TestSysRIBTunnelLabelChangeReachesDependents` (`internal/component/sysrib`) | AC-5 | |
| `TestSysRIBNoBareLabelToRemoteNextHop` (`internal/component/sysrib`) | AC-7 | |
| `TestSysRIBDeepStackWithholdsOneRoute` (`internal/component/sysrib`) | AC-13 | |
| `TestNextHopSelfAnnouncesInstalledLabel` (`internal/component/bgp/reactor`) | AC-8, AC-9 | |
| `TestNextHopUnchangedKeepsLabel` (`internal/component/bgp/reactor`) | AC-11, green today | |

`TestSysRIBImposesNoImplicitNull` (`internal/component/sysrib`) uses a next hop
behind a gateway and expects the bare BGP label. That is defect 2, so its setup
needs a directly connected next hop. The change goes through the test judge.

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

- `internal/component/bgp/plugins/rib` - hands the label of each equal-cost next hop to the Loc-RIB
- `internal/component/bgp/reactor` - the label field of a route whose next hop changes
- `internal/core/rib` - labels of each equal-cost target, inside the daemon and from a separate process
- `internal/component/sysrib` - the label of the tunnel to a next hop
- `internal/core/mplsfib` - BGP as a label source
- `pkg/plugin/rpc` - labels on the equal-cost next hops of `route-install`

The kernel writer joins this list if C-5 adds a swap over several next hops.

### Integration Checklist

(fill during design)

### Documentation Update Checklist (BLOCKING)

(fill during design)

### Public Pages (BLOCKING when an operator sees the change)

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/mpls-ldp-rsvp-te.md` | its scope gaps do not name the three defects | each phase |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/mpls.md`, `docs/features/bgp-protocol.md` | the forwarding claim and the multipath claim have no limit for labeled routes | each phase |
| Website-only | (fill during design) | | |
| Comparison | (fill during design) | | |
| Wiki | (fill during design) | | wiki sync |

## Design presentation

### What changes

(fill during design)

### Before and after

(fill during design)

### Alternatives set aside

(fill during design)

### Documents departed from

(fill during design; see R-1)

### Choices for Thomas

Nothing here is decided. A recommendation is the author's reading.

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What Ze does when it sets itself as next hop | (a) recommended: first withhold the route, then add a local label and announce again; (b) only withhold; (c) go straight to the local label | |
| C-2 | Which part of Ze owns the local label and its swap | (a) `bgp-rib`, which knows the route; (b) the system RIB, which knows the gateways and tunnel labels | |
| C-3 | Where the label comes from, and how many there are | (a) one allocator that LDP, RSVP-TE, Segment Routing and BGP share; (b) a range that the operator sets for BGP. In both cases, one label for each prefix or for each set of next hops | |
| C-4 | Which tunnel Ze uses when several reach the next hop | (a) recommended: the labels of the route that the RIB selected, and the LDP binding if that route has none; (b) an order that the operator sets. Both use an LDP binding for a BGP next hop, which the decision of 2026-11-28 may forbid (R-1) | |
| C-5 | How a local label forwards over several equal-cost next hops | (a) one entry with several next hops; (b) the best next hop only, as a first step | |
| C-6 | What Ze does when no tunnel reaches a remote next hop | (a) recommended: do not install the route, and report it in `ze doctor`; (b) treat the next hop as unreachable, so that another BGP route can win | |
| C-7 | A VPN route (SAFI 128) that Ze would announce with itself as next hop | (a) recommended: withhold it until the VPN specs give it a label; (b) wait for the VPN specs, which keeps `RFC8277-3.2.2-1` open | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the three functional tests, each failing for the defect that it names. This settles A-1.
2. **Phase: Multipath labels** -- AC-1 to AC-3. It needs none of the choices above.
3. **Phase: Tunnel label** -- AC-4 to AC-7 and AC-13, after C-4 and C-6.
4. **Phase: No false label** -- withhold a route that Ze would announce with a label that it does not forward, after C-1 and C-7.
5. **Phase: Local label** -- AC-8 to AC-10, after C-2, C-3 and C-5.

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
