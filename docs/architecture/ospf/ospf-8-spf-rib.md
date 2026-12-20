# OSPF SPF and RIB install

`internal/plugins/ospf/spf` computes the shortest-path tree and the route table.
`spf_wiring.go` in the plugin root installs the result into the Loc-RIB.

## Decisions

- **The package mirrors the IS-IS structure, not its code**: `graph.go`,
  `spf.go`, `route.go`, `install.go`, `computer.go`, plus `spf_wiring.go` in the
  plugin root.
  <!-- source: internal/plugins/ospf/spf/computer.go -- Computer -->
  <!-- source: internal/plugins/ospf/spf_wiring.go -- initSPF, configureSPF -->
- **Route install is a Loc-RIB insertion only.** Redistribution stays in the
  redistribution events path and never touches the kernel.
  <!-- source: internal/plugins/ospf/spf/install.go -- Installer -->
- **One `locrib.Path` per equal-cost next-hop, each with a distinct
  `Instance`.** OSPF resolves intra-area preference before insertion. Resolved
  physical adjacencies retain their interface and `OnLink` flag, including ECMP
  siblings with the same IPv6 link-local address on different interfaces.
  <!-- source: internal/plugins/ospf/spf/route.go -- BuildRoutes -->
- **OSPFv3 resolves a first hop by adjacency, not address.** The native graph
  preserves each root link's local Interface ID. `NextHopSource` returns the
  address, physical interface and Router ID of the neighbor on that link, which is
  Full or which Ze helps restart.
  Parallel links to one router remain distinct; broadcast and LFA resolution use
  the same scoped source. An address-only resolver is used only for OSPFv2.
  <!-- source: internal/plugins/ospf/afstrategy_v6.go -- v6RouterLinks, v6NextHop -->
  <!-- source: internal/plugins/ospf/neighbor/table.go -- NextHopOnLink -->
- **On an OSPFv3 broadcast or NBMA network the next router need not be Full, nor a
  neighbor.** The Designated Router's Network-LSA decides which routers are attached,
  and two that are neither Designated Router nor Backup stay 2-Way. A neighbor in
  2-Way or above therefore gives its Hello's source address. When there is no such
  neighbor (two NBMA routers of priority 0 send each other no Hello, a restarting
  router lists nobody), Ze reads the address from the router's Link-LSA, which it
  finds by the Interface ID in that router's link to the same network (RFC 5340
  Section 4.8.2). An IPv4 address family always reads the Link-LSA. With neither
  there is no next hop, and no route through that router.
  OSPFv2 takes the address from the Router-LSA and does not have this case.
  <!-- source: internal/plugins/ospf/afstrategy_v6.go -- v6NextHop.TransitNextHop, notNeighbor, linkLSAAddress -->
  <!-- source: internal/plugins/ospf/neighbor/table.go -- NextHopOnLink, InterfaceOnLink -->
  <!-- test: internal/plugins/ospf/lan_nexthop_test.go TestLANRoutersReachEachOtherWithoutTheDR -->
- **OSPFv2 gives each link to one neighbor the address at the far end of that
  same link** (RFC 2328 Section 16.1.1). The neighbor's Router-LSA lists one link
  back per parallel link, and nothing in it names the local link it belongs to.
  Ze decides in this order:
  1. One link back that carries an address: that address is the next hop. This
     also covers the moment after the far end drops a link, before the local dead
     timer expires.
  2. Several links back: the one whose address is inside the subnet of the local
     link. That subnet is the longest stub network in this router's own
     Router-LSA that holds the local link's address (Section 12.4.1.1, option 2).
  3. The Router-LSAs do not name the end (a Point-to-MultiPoint interface
     advertises a host route only, two links share one subnet, the far end is
     unnumbered or outside the subnet): the Full adjacency on the interface that
     holds the local address, as for an unnumbered link.
  4. There is no such adjacency, or the neighbor lists every link back by address
     and the adjacency's address is not among them (it dropped its end): the
     first address the neighbor lists. The route stays. It reaches the neighbor
     while the link that address belongs to is up, which can be another link than
     the one the route was computed over. This happens just after an adjacency left
     Full, until Ze originates its Router-LSA again.

  A neighbor that Ze helps through a graceful restart answers step 3 although it is
  not Full ([ospf-ext-9-graceful-restart.md](ospf-ext-9-graceful-restart.md)).

  The address of step 4 can belong to another link, so fast reroute claims
  nothing from it: it is never an LFA or TI-LFA alternate, and another link to the same
  neighbor does not protect it. A link to another router still can.
  <!-- source: internal/plugins/ospf/spf/lfa.go -- neighborLinks, selectLFA -->
  <!-- test: internal/plugins/ospf/spf/rfc5286_parallel_links_test.go TestParallelLinkWithoutItsAdjacencyKeepsTheRoute -->

  Two cases stay open. With two links in one subnet, of which the neighbor's end
  of one is unnumbered, step 2 finds one address in the subnet and gives it to
  both links. And two local interfaces that borrow the same address
  put the same Link Data in this router's Router-LSA, so the graph cannot say
  which interface a link came from. Both links then use the adjacency of the
  interface whose name sorts first: the neighbor is reached, but the two links
  count as one. Closing that one needs the graph to carry the interface of each of this
  router's own links.

  A virtual link takes none of these steps. Its next hop is a marker that the
  Section 16.3 pass replaces.
  <!-- source: internal/plugins/ospf/spf/spf.go -- v4NextHop.P2PNextHop, reciprocalLink, linkSubnet, v4NextHop.parallelNextHop -->
  <!-- source: internal/plugins/ospf/neighbor/table.go -- NextHopFromAddress -->
- **Native reachability is one completed SPF view, not prefix ownership.**
  `Reachability()` captures immutable per-area trees and inter-area border
  candidates under one lock. A router with no advertised prefix can still be
  reachable. Area-scoped queries never borrow a path from another area;
  AS-scoped queries may use resolved inter-area candidates. OSPFv3 network
  identities are resolved from the real DR and Interface ID, not the graph's
  synthetic vertex ID.
  Known-origin queries distinguish an input absent from the completed run from a
  known unreachable origin. The native graph builders retain live source
  advertisers by flooding scope, including RI-only inputs, and exact decoded
  Network-LSA identities before graph-key selection. Inter-area and external
  calculation retain unresolved ASBR targets and AS-scope input advertisers.
  New LSAs do not become negative reachability evidence merely because they
  arrived after the captured native input.
  <!-- source: internal/plugins/ospf/spf/reachability.go -- ReachabilitySnapshot, Reachability -->
  `ASBRReachable()` uses this view for Type-11 opaque processing (RFC 5250
  Section 5): an originator is usable only when the run holds an AS boundary
  router entry for it, meaning an intra-area Router-LSA with the E-bit or an
  inter-area ASBR from a Type-4 summary, with a finite cost and a next hop. A
  prefixless ASBR is accepted, a router SPF reaches without the E-bit is not,
  and removed areas invalidate the entry. The calculating router's own
  Type-11 LSAs are always usable.
  <!-- source: internal/plugins/ospf/spf/computer.go -- ASBRReachable -->
  <!-- source: internal/plugins/ospf/spf/reachability.go -- ASBRReachable -->
- **Publication rejects obsolete computations.** Monotonic run tokens keep an
  earlier-started calculation from replacing a later published result.
  Root, area, area-policy and virtual-link configuration changes invalidate
  readiness until a matching calculation publishes. Captured views remain
  immutable across later runs and configuration changes.
  <!-- source: internal/plugins/ospf/spf/computer.go -- Run, SetRoot, SetAreas, SetAreaConfigs -->
  <!-- source: internal/plugins/ospf/spf/transitarea.go -- SetVirtualLinks -->
- **SPF does not run on an engine that is configured and not started.** A run applies
  label entries at once, and an OSPFv3 engine has the pops of its own Prefix-SIDs to
  apply even with an empty LSDB. At `OnConfigure` the plugin that writes them can still
  be starting, so an entry applied then is logged as refused. `Computer.Hold` therefore
  makes every trigger wait, whether it comes from the configuration or from an LSDB
  change such as a redistributed route. `Release` arms one run for all of them, after
  `spf-delay-ms`. The two engine sets hold SPF until they start. `openInterfaces` and
  `reconcile` release it: a plugin that started without OSPF configuration goes live
  through a reload. `reconcile` sets the new configuration first, so the run waits the
  delay of that configuration. An engine that such a reload creates is never held.
  <!-- source: internal/plugins/ospf/spf/computer.go -- Hold, Release, TriggerArea -->
  <!-- source: internal/plugins/ospf/spf_wiring.go -- holdSPF, releaseSPF -->
  <!-- test: internal/plugins/ospf/spf_hold_test.go TestOSPFv3ProgramsNoLabelBeforeStart, TestOSPFv2RunsSPFOnlyOnceStarted -->
- **BGP-LS is notified after every published SPF result.** The post-run hook
  retains Segment Routing installation first, then queues native BGP-LS
  publication. Reachability changes therefore propagate even when the IP
  route delta is empty.
  <!-- source: internal/plugins/ospf/spf_wiring.go -- initSPF -->

## Traps

- **A protocol that inserts a later equal-cost sibling needs a membership-only
  `ChangeUpdate`.** Loc-RIB ECMP expansion originally carried siblings only when
  the best path changed, so sysrib and fibkernel saw one next-hop.
- A membership-only `ChangeUpdate` must NOT carry the new sibling's
  `ForwardHandle` when the selected best path did not change. That handle
  belongs to the inserted sibling, not to the `Best` path in the event.
- Loc-RIB snapshot replay is a separate ECMP path from live mutation dispatch.
  sysrib carries `PathGroup.ECMPNextHops` into the synthetic add at startup, or
  routes installed before sysrib subscribes collapse to the primary next-hop.
- **Interface-down self-LSA refresh has two halves.** Origination is scheduled
  without deadlocking the engine stop path, and the down active interface stays
  in the topology long enough to preserve area membership. Origination, not the
  topology snapshot, suppresses the links of a down active interface and flushes
  its stale Network-LSA. Passive and loopback stubs stay advertised.
- `.ci` command parsing splits on whitespace and does not apply shell quoting. A
  quoted `-run` regex is passed literally. With `tmpfs` files the command runs
  from the tmpfs directory, so a repo-relative `go test ./...` fails.
