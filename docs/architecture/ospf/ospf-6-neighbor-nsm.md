# OSPF neighbor state machine

`internal/plugins/ospf/neighbor` turns a 2-Way neighbour into a Full adjacency:
the RFC 2328 Section 10 NSM, the Database Description exchange, the LS Request
drain, adjacency events and snapshots.

## Decisions

- **The ISM drives NSM events. The NSM does not parse Hellos.** RFC 2328 splits
  the Section 9 interface and election logic from the Section 10 neighbour
  exchange.
  <!-- source: internal/plugins/ospf/neighbor/nsm.go -- nsm -->
- **The NSM sees the LSDB through an area-scoped interface, not a concrete
  import.** The `lsdb` package owns storage, flooding and install policy.
  <!-- source: internal/plugins/ospf/neighbor/table.go -- SetLSDB -->
- **A nil LSDB means request nothing.** Treating nil as "request every header"
  is a Loading deadlock: Exchange enters Loading and retransmits LS Requests
  forever.
- **A DD received in Init supplies the 2-WayReceived event.** The NSM applies
  the same adjacency decision as a two-way Hello. If adjacency is required, it
  enters ExStart and processes that DD immediately; otherwise it stays 2-Way.
  This lets the first master DD negotiate even when it arrives before the
  next Hello lists the local router (RFC 2328 Sections 10.3 and 10.6).
  Down neighbours and non-adjacent 2-Way neighbours still reject DDs.
  <!-- source: internal/plugins/ospf/neighbor/table.go -- twoWayReceivedLocked -->
  <!-- source: internal/plugins/ospf/neighbor/dd.go -- handleDBDesc -->
- **The Database summary list is taken when the negotiation ends, without the
  MaxAge LSAs.** No flood reaches a neighbour below Exchange, so a list from the
  start of ExStart would miss what was installed since. The list taken at ExStart
  is a candidate only. A MaxAge LSA goes on the neighbour's retransmission list
  instead (RFC 2328 Sections 10.3 and 14, RFC 5250 Section 3.2). The LSDB owns
  that list, and the NSM reaches it through `QueueDatabaseCopy`.
  <!-- source: internal/plugins/ospf/neighbor/dd.go -- handleExStartDDLocked -->
  <!-- source: internal/plugins/ospf/neighbor/table.go -- databaseSummaryLocked, queueMaxAgeLocked -->
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- QueueDatabaseCopy -->
  <!-- test: internal/plugins/ospf/neighbor/dd_maxage_test.go TestMaxAgeLSAsGoOnTheRetransmissionList -->
- **Every Exchange DD carries the negotiated master/slave role.** The shared
  sender sets MS for the master before encoding and caching the packet.
  This covers the first summary, later pages, empty final packets and
  retransmissions. Both routers still send I/M/MS in ExStart, before the
  role is negotiated (RFC 2328 Sections 10.6, 10.8 and Appendix A.3.3).
  <!-- source: internal/plugins/ospf/neighbor/dd.go -- sendInitialDDLocked, sendDBDescLocked, resendLastDDLocked -->
- **Chunking budgets the OSPF payload, `InterfaceMTU - IPv4HeaderLen`, not the
  full interface MTU.** The raw IPv4 send adds the IP header. The DD Interface
  MTU field still advertises the full interface MTU.
  <!-- source: internal/plugins/ospf/neighbor/dd.go -- ddHeaderCapacity -->
  <!-- source: internal/plugins/ospf/neighbor/lsreq.go -- lsReqEntryCapacity, lsUpdateBodyCapacity -->
- **Down neighbours are reaped at admission, not deleted at once.** Snapshots
  keep recent Down state, and churn cannot permanently exhaust `maxNeighbors`.
  That bound is for each interface, so a host that invents Router IDs on one link
  keeps no other link from taking a new neighbor.
  <!-- source: internal/plugins/ospf/neighbor/table.go -- Table -->

## Constraints on callers

- The LSDB owner calls `SetLSDB` with lookup, install and summary access before
  LS Request synchronization can request real LSAs.
- The lookup given to `SetHelped` answers for the neighbors Ze helps restart
  ([ospf-ext-9-graceful-restart.md](ospf-ext-9-graceful-restart.md)). It runs under
  the table's lock, so it MUST NOT call the table. `setMetrics` replaces the table, so
  it installs the lookup again, and a consumer built before that call MUST read the
  engine's table at each use instead of keeping a pointer to it.
  <!-- source: internal/plugins/ospf/neighbor/table.go -- SetHelped, HelpedLookup -->
  <!-- source: internal/plugins/ospf/spf_wiring.go -- engineAdjacency -->
- A packet-handler test feeds encoded packets through the dispatcher. A test
  that calls `HandleDBDesc` directly proves no registration, checksum, decode,
  area or ifindex lookup.

## Traps

- DD ExStart slave-side negotiation requires I, M and MS together. Requiring I
  and MS alone accepts a packet it must reject.
- Rejecting every DD below ExStart loses a valid first master DD in Init.
  Both routers may then remain in ExStart until a retransmission arrives.
  The DD receive path MUST perform 2-WayReceived before its state admission
  check, while retaining the configured DR/BDR adjacency decision.
- A master that omits MS from an Exchange DD causes the slave's role check to
  restart ExStart. The sender MUST preserve MS after negotiation; a receive-side
  exception would accept an inconsistent role.
- A functional test that delegates to a Go fixture still misses packet dispatch
  when the fixture calls the handler directly.
