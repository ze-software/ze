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
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- floodCopy, floodEntry, RetransmitTick -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink -->
- **Self-originated Grace-LSA queue evidence outlives acks and link teardown.**
  When `floodLink` queues a self-originated Grace-LSA (checked against
  `d.selfRouter` under `d.mu`, excluding peer Grace-LSAs aged to MaxAge by
  `Tick`) onto a neighbor's retransmit list, `recordSelfGraceQueuedLocked` records the
  instance header in `graceQueued[nbr][key]`. Neither `ReceiveAck` nor
  `ReleaseLink` clears `graceQueued`, so restart-kind drain can verify via
  `GraceQueued` and `SameInstance` whether a specific originated instance was
  queued for each `(interface, neighbor)` pair even when an LSAck or interface
  teardown raced ahead of the wait-set build, and poll completion with
  `RetransmitPending`.
  <!-- source: internal/plugins/ospf/lsdb/lsdb.go -- LSDB -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink, recordSelfGraceQueuedLocked -->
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
- **A received link-scope LSA is flooded on its own link, by the steps every other LSA
  takes.** The receiving interface is its only eligible interface (RFC 5340 Section
  4.5.2, and RFC 5250 Section 3.1 for a Type-9 opaque LSA). The retransmission lists
  are cleared per link, because one neighbor's Type-9 LSAs on two links can have the
  same key.
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink -->
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate, removeFromLinkRetransmit -->
  <!-- test: internal/plugins/ospf/lsdb/link_flood_test.go TestReceivedLinkScopeLSAIsFloodedOnItsLink -->
- **One function runs RFC 2328 Section 13.3 on an interface, for every scope.**
  `floodInterface` first fills the retransmission lists, and only then decides whether
  to send. On the interface the LSA came from, Ze sends it again in two cases: as
  Designated Router of a broadcast or NBMA network, when the sender is not the Backup,
  and on Point-to-MultiPoint, which has no Designated Router. In any other role Ze sends
  nothing at once, and the lists make it retransmit if the Designated Router fails. On
  NBMA and Point-to-MultiPoint every neighbor in Exchange or above gets a unicast copy,
  the sender included (Section 13.3 (5)). An LSA that was flooded back is not
  acknowledged (Table 19).
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- floodInterface, queueFlood, floodsBack, sendFlood, ackForReceive -->
  <!-- test: internal/plugins/ospf/lsdb/flood_back_test.go TestReceivedAreaLSAOnItsInterface -->
- **This router's own LSA back from a neighbor is an acknowledgment.** Only an instance
  newer than the database copy takes the special action of RFC 2328 Section 13.4. The
  same instance takes step (7) of Section 13, as any LSA does, and an older one step (8).
  Ignoring them leaves the LSA on a retransmission list on both sides.
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- handleSelfReceived -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- handleSelfLinkReceived -->
  <!-- test: internal/plugins/ospf/lsdb/flood_back_test.go TestOwnLSABackIsAnAcknowledgment -->
- **The database copy answers an older instance at most once per MinLSArrival** (RFC 2328
  Section 13 (8)). Each entry keeps the time its instance last left in a Link State
  Update, whoever asked for it: a flood, a retransmission, such an answer, or the answer
  to a Link State Request, which the neighbor machine sends and reports through
  `NoteUpdateSent`.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- NoteUpdateSent, sentTooRecently -->
  <!-- source: internal/plugins/ospf/neighbor/lsreq.go -- sendLSUpdatePacketLocked -->
  <!-- test: internal/plugins/ospf/lsdb/flood_back_test.go TestDatabaseCopyIsSentBackOncePerMinLSArrival -->
- **A Link-LSA this router no longer originates is flushed, never only deleted.** A
  neighbor keeps an LSA it is not told about until the LSA reaches MaxAge by itself
  (RFC 2328 Section 14.1).
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- FlushStaleLinkSelfLSAs -->
  <!-- test: internal/plugins/ospf/lsdb/link_scope_view_test.go TestFlushStaleLinkSelfLSAsRemovesDropped -->
- **A change of the Router ID flushes every LSA of the old one first** (RFC 2328 Appendix
  C.1, RFC 5340 Appendix C.1). `reconcile` calls `RetireRouterID` before it adopts the new
  configuration, because the neighbors discard an update sent under a Router ID they do not
  know. From then on the LSDB gives no sequence number for an origination under the old
  Router ID, so a pass that still reads the old configuration brings none back. The Router-
  and Network-LSAs leave last, those of the backbone first, so that a virtual link stays up
  while the other LSAs cross it. The Intra-Area-Prefix-LSAs of a non-backbone area leave with
  its topology, because the one of a transit area holds the address of an OSPFv3 virtual link
  (RFC 5340 Section 4.8.1). A graceful restart of the old Router ID ends before the
  flush ([ospf-ext-9-graceful-restart.md](ospf-ext-9-graceful-restart.md)).
  <!-- source: internal/plugins/ospf/lsdb/router_id.go -- RetireRouterID, flushTurn -->
  <!-- source: internal/plugins/ospf/instance.go -- reconcile -->
  <!-- test: internal/plugins/ospf/rfc2328_router_id_change_test.go TestRouterIDChangeFlushReachesTheNeighbor, TestRouterIDRollbackOriginatesUnderTheOldOneAgain -->
  <!-- test: internal/plugins/ospf/inject_lifetime_test.go TestRouterIDChangeFlushesTheLSAsOfTheOldOne -->
  <!-- test: internal/plugins/ospf/lsdb/router_id_test.go TestRetireRouterIDFlushesTheTopologyLast -->
- **An LSA from before a restart is replaced at once, or flushed.** When Ze still
  originates it, it sends the contents it holds one sequence number past the received
  instance. When it holds none, it floods the received instance at MaxAge. Either way
  the database satisfies the Link State Request for it, so the adjacency leaves Loading.
  Both re-stamp the encoded bytes, because encoding the fields again writes OSPFv2 bytes
  for an OSPFv3 LSA.
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- handleSelfLinkReceived, restampLSA -->
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- handleSelfReceived, flushReceivedSelfLSA -->
  <!-- test: internal/plugins/ospf/lsdb/flood_back_test.go TestRestartedRouterReplacesItsOldLSAs -->
- **An interface keeps the Link-LSA of another interface of this router as it keeps that of
  any router.** Two interfaces can attach to one link (RFC 5340 Section 4.9). Ze has no
  Active and Standby interfaces (the gap of requirement RFC5340-4.9-1), so it forms one
  adjacency on each, and each receives the Link-LSA of the other. The received copy
  satisfies the Link State Request for it, so Loading ends. The originating interface alone
  refreshes the LSA and answers for it. Its flush replaces the copies on the others.
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- originatesElsewhereLocked, originatesOnLinkLocked -->
  <!-- test: internal/plugins/ospf/lsdb/flush_window_test.go TestLinkLSAOfAnotherInterfaceIsKeptAsReceived -->
  <!-- test: internal/plugins/ospf/neighbor/link_lsa_loading_test.go TestLoadingEndsWithTheLinkLSAOfAnotherInterface -->
- **The flood takes the entry its caller installed, and does not depend on the database still
  holding it.** An installed flush is on no list until the flood puts it there, and the aging
  tick runs on another worker, so it can remove the LSA in between. The neighbors must hear
  of the flush all the same. When the database holds another instance by then, that one is
  flooded, because a list holds one instance per LSA and must keep the newer.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- floodEntry, copyToFloodLocked -->
  <!-- test: internal/plugins/ospf/lsdb/flush_window_test.go TestFlushIsFloodedWhenTheAgingTickRunsFirst, TestNewerCopyIsFloodedInsteadOfAReplacedOne -->
- **On each interface, the choice of the instance and its place on the lists are one step
  under the database lock.** Several workers originate LSAs. With two steps, an older flood
  could overwrite the newer instance that another worker queued in between, against RFC 2328
  Section 13.2. The packets leave after the step, outside the lock.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- queueFlood -->
  <!-- test: internal/plugins/ospf/lsdb/flush_window_test.go TestInstanceInstalledDuringAFloodStaysOnTheLists -->
- **MinLSArrival protects a database copy that came in by flooding, and nothing else** (RFC
  2328 Section 13 (5)(a)). The time is that of the copy itself. An LSA the database does not
  hold is installed whenever it comes in, so one that its originator brings back right after
  a flush does not wait for a retransmission.
  <!-- source: internal/plugins/ospf/lsdb/lsdb.go -- arrivedTooSoonLocked -->
  <!-- test: internal/plugins/ospf/lsdb/flush_window_test.go TestLSAComesBackRightAfterItsFlush, TestMinLSArrivalDoesNotProtectAnOwnCopy -->
- **A flushed LSA leaves the database as soon as nothing retains it** (RFC 2328 Section
  14): no retransmission list holds it, and no neighbor is in Exchange or Loading. For a
  link-scope LSA only the lists and the neighbors of its link count. An acknowledgment
  tries the removal, and so does each aging tick, because a list also empties without
  one. The tick judges every flushed LSA on one topology snapshot. So a withdrawn LSA is
  visible at MaxAge for a moment only when no neighbor is left to tell. A MaxAge LSA the
  database does not hold is acknowledged and discarded (Section 13 (4)), this router's own
  included.
  <!-- source: internal/plugins/ospf/lsdb/aging.go -- Tick -->
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- ReceiveUpdate, ReceiveAck, deletePurged -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- deletePurgedLinkIfAcked -->
  <!-- test: internal/plugins/ospf/lsdb/flood_back_test.go TestFlushedLSALeavesTheDatabase, TestFlushedLinkLSAIsJudgedOnItsLink, TestLateFlushIsAcknowledgedAndDropped -->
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
- **The flush of a Router ID change is sent once.** `reconcile` restarts every interface
  right after `RetireRouterID`, and that drops the neighbors and their retransmission lists.
  When an update of the flush is lost, the neighbor keeps the old LSA until the LSA reaches
  MaxAge by itself, up to one hour later, and Ze logs nothing. Ze does not wait for the
  acknowledgments. OSPF declares an apply budget of one second for all its instances and
  address families together, and a lost update is sent again only after RxmtInterval, 5
  seconds by default. A wait inside the budget would end before the first retransmission.
  <!-- source: internal/plugins/ospf/instance.go -- reconcile, startInterfaceLocked -->
  <!-- source: internal/plugins/ospf/register.go -- registerOSPF -->
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- RetransmitTick -->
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
  interface teardown (`ReleaseLink`), newer-instance replacement and the LSA
  itself back from that neighbor also clear the retransmit list. Callers waiting
  for acknowledgement MUST pair `RetransmitPending` with a neighbor-liveness
  check (`hasFullNeighbor`) and confirm queue admission via `GraceQueued` +
  `SameInstance`.
  <!-- source: internal/plugins/ospf/lsdb/flooding.go -- RetransmitPending, GraceQueued -->
