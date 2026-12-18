# OSPF LSDB, origination and flooding

`internal/plugins/ospf/lsdb` owns raw-byte LSA storage, freshness comparison,
self-origination, flooding, retransmit, acknowledgement, MaxAge purge retention,
LSRefresh and MaxSequenceNumber restart (RFC 2328 Sections 12 to 14).

## Decisions

- **Self-LSAs are fully regenerated, never edited incrementally.** This is the
  IS-IS origination model. A link record change rebuilds the LSA body.
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateRouter, OriginateNetwork -->
- **Retransmit lists live in `lsdb`, not in `neighbor`.** Flooding policy, ack
  policy, purge retention and Type 5 AS-wide scope need one owner.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate, ReceiveAck, RetransmitTick -->
- **The retransmit list holds the unincremented copy; the sent copy carries
  InfTransDelay.** RFC 2328 Section 13.3 (5) bumps the LS age when the LSA is
  copied into an outgoing LS Update, so the normal flood sends `floodCopy`
  (age plus the interface's InfTransDelay, at least 1, stopping at MaxAge)
  while the queued copy keeps the database age. The queued copy is held as an
  `Entry` that ages from queue time, so it stays at the database copy's age
  while it waits (Section 14 ages an LSA while it is in the database), and
  `RetransmitTick` sends that age plus InfTransDelay: the bump is counted once
  per transmission, and a retransmission never leaves younger than it is.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- floodCopy, floodExcept, RetransmitTick -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink -->
- **Self-originated Grace-LSA queue evidence outlives acks and link teardown.**
  When `floodLink` queues a self-originated Grace-LSA (checked against
  `d.selfRouter` under `d.mu`, excluding peer Grace-LSAs aged to MaxAge by
  `Tick`) onto a neighbor's retransmit list, `recordSelfGraceQueued` records the
  instance header in `graceQueued[nbr][key]`. Neither `ReceiveAck` nor
  `ReleaseLink` clears `graceQueued`, so restart-kind drain can verify via
  `GraceQueued` and `SameInstance` whether a specific originated instance was
  queued for each `(interface, neighbor)` pair even when an LSAck or interface
  teardown raced ahead of the wait-set build, and poll completion with
  `RetransmitPending`.
  <!-- source: internal/plugins/ospf/lsdb/lsdb.go -- LSDB -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink, recordSelfGraceQueued -->
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- RetransmitPending, GraceQueued, SameInstance -->
- **A link-scope flush is newer than the copy it flushes, and leaves at once.**
  After a restart the stored copy is the one a neighbor returned, and this router
  has no own-sequence record of it. The next sequence therefore counts from the
  stored copy when that is the newer of the two (RFC 2328 Section 13.4). A flush
  is no origination, so MinLSInterval does not delay it, and it does not delay
  the next origination. `RenewLinkSelf` sends a new instance with the same
  contents, and MinLSInterval limits it as any origination.
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- nextLinkOwnSequence, RenewLinkSelf -->
  <!-- source: internal/plugins/ospf/lsdb/opaque_as.go -- flushSelfLinkOpaque -->
  <!-- test: internal/plugins/ospf/lsdb/link_flush_test.go TestLinkFlushIsNewerThanAReturnedCopy -->
  <!-- test: internal/plugins/ospf/lsdb/link_flush_test.go TestLinkFlushIsNotRateLimited -->
- **Application validation precedes every LS Update disposition.** A malformed
  understood extension LSA is neither stored, acknowledged nor reflooded, even
  when self-originated or MaxAge. Valid companion LSAs continue through the
  update. Unknown opaque applications are not parsed as known extensions.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate -->
  <!-- source: internal/plugins/ospf/opaque.go -- wireOpaqueDelivery -->
- **A bad LSA costs only itself (RFC 2328 Section 13 steps 1 and 2).** An LSA
  with an invalid LS checksum, or of an LS type Ze does not know, is discarded
  without storage or acknowledgment, and the next LSA of the same LS Update is
  processed. The decoder drops an unknown-type LSA but still counts it against
  the packet's `# LSAs` field; the checksum discard is per LSA in
  `ReceiveUpdate`, so it records no packet drop reason. An Opaque LSA (types 9,
  10 and 11) whose body is not a multiple of 4 octets is discarded the same
  way, because RFC 5250 Section 3 defines its body as 32-bit aligned.
  <!-- source: internal/plugins/ospf/packet/lsa.go -- LSAIterator.Next -->
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate -->
- **Native link-scope extension LSAs share the interface lifetime.** E-Link
  and link-scope Router Information LSAs enter the link store, not the area
  store. Origination, purge and interface release notify readers outside the
  LSDB lock, including the asynchronous native BGP-LS snapshot publisher.
  <!-- source: internal/plugins/ospf/types/lstype.go -- LSType.LinkLocal -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- installLinkOriginated, ReleaseLink -->
  <!-- source: internal/plugins/ospf/neighbor/lsreq.go -- lookupLSAHeaderLocked, lookupLSALocked -->
- **The neighbor Loading path drains an LS Request entry only after the LSDB
  confirms it accepted an equal or newer instance.** Otherwise Loading bypasses
  the flooding receive policy.
- **Type 5 LSAs are stored once in an AS-wide store.** Area scoping is applied
  at the visibility and retransmit edges.
  <!-- source: internal/plugins/ospf/lsdb/lsdb.go -- LSDB, Install -->
- **The engine maintenance worker retries self-origination every second.**
  It starts for any enrolled interface, including passive and loopback
  interfaces, and reads the current topology on each pass. Unchanged bodies
  do not flood, and MinLSInterval defers changed bodies until a later pass.
  <!-- source: internal/plugins/ospf/instance.go -- openInterfaces, openConfiguredInterface, startNeighborRetransmitLoop -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- OriginateRouter, OriginateNetwork -->
- **Cost-only reloads preserve adjacency and regenerate self-LSA metrics.**
  Adding, changing, or removing an explicit interface cost updates the enrolled
  topology and the CLI runtime cost in place, as a reference-bandwidth reload
  does. Both address families use that topology, including passive and loopback
  interfaces. MinLSInterval still bounds publication, and the maintenance
  worker retries any deferred change.
  <!-- source: internal/plugins/ospf/instance.go -- reconcile, repriceInterfaceLocked, lsdbTopology, originateSelfLSAs -->

## Constraints on callers

- Engine dispatch gates LS Update and LS Ack by neighbor state before the LSDB
  processes them. Test at the dispatcher level, not only at package level.
- Type 5 cleanup is AS-wide. A newer AS-external LSA clears retransmits for that
  key in every normal area, and a Type 5 purge is retained until every relevant
  area has acknowledged it.
- Stub and NSSA Type 5 filtering runs on receive AND on summary and lookup
  visibility, so the DD and LS Request paths cannot leak AS-external LSAs into
  those areas.
- Neighbor and interface callbacks MUST enqueue self-LSA origination. Physical
  and virtual interfaces share one capacity-one notification channel. The
  maintenance worker consumes a request before reading current topology, so
  changes during an active pass can queue another pass. A full channel
  coalesces requests without blocking receive processing on topology queries.
  Full-state transitions use the same queue. Interface-down callbacks can hold
  the engine lock, so they also MUST return without inline origination.
  <!-- source: internal/plugins/ospf/instance.go -- originateSelfLSAsDeferred, startNeighborRetransmitLoop, startInterfaceLocked -->
  <!-- source: internal/plugins/ospf/virtual_link.go -- startVirtualInterface -->
  <!-- source: internal/plugins/ospf/bfd_client.go -- neighborEventSinkValue -->
- SR Adj-SID Full/Down hooks use the same origination queue after the label
  lifecycle operation. The adjacency manager serializes allocation and
  withdrawal with OSPFv3 origination and TI-LFA label reads. An install emission
  completes before the label becomes visible to either address family's
  origination. Withdrawal clears the advertisement and completes its FIB
  emission before freeing the label for reuse.
  <!-- source: internal/plugins/ospf/sr_adjsid.go -- srAdjManager, srAdjNeighborFull, srAdjNeighborLost -->
  <!-- source: internal/plugins/ospf/sr_tilfa.go -- adjLabelForRouter -->
- Lazy maintenance registration and shutdown cancellation share `spawnMu`.
  Nested locking MUST take `mu` before `spawnMu`. Shutdown MUST release
  `spawnMu` before taking `mu` or waiting for the worker. Cancellation prevents
  new registration, and shutdown joins any origination already active in the
  worker.
  <!-- source: internal/plugins/ospf/instance.go -- startNeighborRetransmitLoop, originateSelfLSAs, shutdown -->

## Traps

- Running neighbor Loading after an LSDB receive is safe only while the neighbor
  path never calls `Install`. A neighbor-side install reinserts LSAs that
  flooding rejected for checksum, MinLSArrival, unknown MaxAge or stub and NSSA
  Type 5 policy.
- MaxSequenceNumber wrap completes only when the acknowledged MaxAge purge
  deletes the entry and resets the own-sequence record to
  `InitialSequenceNumber`.
- Loss of the DR role flushes stale self Network-LSAs. Stopping origination is
  not enough.
- A DR with no Full neighbor originates no Network-LSA and no transit link, in
  both versions, and flushes the LSA when its last Full neighbor leaves (RFC 2328
  Sections 12.4.1.2 and 12.4.2, RFC 5340 Sections 4.4.3.2 and 4.4.3.3). A router
  that is not the DR adds the transit link only once it is Full with the DR. The
  connected prefix does not depend on either: OSPFv2 always adds the subnet's
  stub link, and OSPFv3 always lists it in the Intra-Area-Prefix-LSA that
  references the Router-LSA.
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- TransitAdjacent, OriginateFromTopology, routerLinks -->
  <!-- source: internal/plugins/ospf/origination_v6.go -- v6OriginatesNetworkLSA, v6TransitLink, v6InterfacePrefixes -->
  <!-- test: internal/plugins/ospf/lsdb/rfc2328_network_lsa_adjacency_test.go TestRFC2328DRNeedsAFullNeighborForTheNetworkLSA -->
- An immediate origination attempt does not guarantee publication. RFC 2328
  Section 12.4 permits MinLSInterval to delay the next instance. The maintenance
  ticker remains the retry source after a coalesced notification is consumed.
  <!-- source: internal/plugins/ospf/instance.go -- reconcile, startNeighborRetransmitLoop -->
- A Type 5 area label on a retransmit entry is TRANSMISSION scope, not database
  scope. Deleting or replacing the AS-wide LSA considers every normal area.
- Any store that the aging tick walks must also be walked by the self-refresh
  pass. The two iterate the same set, or self-LSAs expire silently.
  <!-- source: internal/plugins/ospf/lsdb/aging.go -- Tick, RefreshSelf -->
- `RetransmitPending` returning false does NOT by itself prove an LSAck arrived:
  interface teardown (`ReleaseLink`) and newer-instance replacement also clear
  the retransmit list. Callers waiting for acknowledgement MUST pair
  `RetransmitPending` with a neighbor-liveness check (`hasFullNeighbor`) and
  confirm queue admission via `GraceQueued` + `SameInstance`.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- RetransmitPending, GraceQueued -->
