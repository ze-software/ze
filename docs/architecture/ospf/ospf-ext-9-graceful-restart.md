# OSPF graceful restart

Non-stop forwarding across a control-plane restart (RFC 3623 for IPv4, RFC 5187
for IPv6), in both roles. The restarter floods Grace-LSAs, keeps its FIB,
suppresses self-LSA origination and re-syncs without flapping. A helper holds
the adjacency at Full for the grace period.

## Decisions

- **The state machines are SHARED and only the Grace-LSA carriage differs.**
  IPv4 uses a link-scope Type-9 opaque LSA, Opaque type 3, riding the opaque
  carrier with three TLVs. IPv6 uses a NATIVE link-scope LSA with function code
  11 and two TLVs, routed through the link store.
  <!-- source: internal/plugins/ospf/gr_lsa.go -- grV4Body, grV4Parse -->
  <!-- source: internal/plugins/ospf/packet/grace_lsa.go -- GraceLSA -->
  <!-- source: internal/plugins/ospf/v3/packet/lsa_grace.go -- GraceLSA -->
  <!-- source: internal/plugins/ospf/v3/packet/tlv.go -- tlv, writeTLVs, tlvIterator -->
- **FIB retention is a suppression predicate on the installer.** Apply and
  remove-all are no-ops while the engine is restarting or stopping gracefully, so
  a graceful stop leaves the kernel routes in place. Self-LSA origination is
  gated at the shared origination chokepoint, which covers both address
  families. The Segment Routing label entries follow the same predicate, and
  Adj-SIDs are allocated again at the exit (`../wire/ospf.md`, Segment Routing
  label entries).
  <!-- source: internal/plugins/ospf/gr.go -- suppressInstall -->
  <!-- source: internal/plugins/ospf/spf/install.go -- Installer -->
- **Preparing a planned restart runs SPF before it raises the graceful stop.**
  An LSDB change arms the SPF back-off timer, so a result can still be pending
  when the operator prepares the restart. Left to fire later, that run would
  compute the route under suppression and the retained FIB would be stale. The
  run happens while install still applies, so the FIB kept across the restart
  is up to date (RFC 3623 section 2.1).
  <!-- source: internal/plugins/ospf/gr_restarter.go -- prepareRestart, grRefreshFIB -->
- **A preparation ends with its grace period when no restart took place.** The
  helpers give up then, so nothing is left to keep the FIB for. Preparing arms
  the one grace timer, and its expiry runs the same actions as the exit from a
  restart: the IP routes and the Segment Routing label entries follow SPF again,
  a neighbor lost meanwhile loses its Adj-SID, the Grace-LSAs are flushed and the
  restart fact is cleared. The engine logs a warning and raises an error event,
  both under `doctor-ospf-graceful-restart-lapsed`. It counts no restarter exit,
  because it never was in a restart. A grace end that has already passed fires
  the timer at once.
  <!-- source: internal/plugins/ospf/gr_restarter.go -- warnPreparedRestartLapsed -->
  <!-- test: internal/plugins/ospf/gr_prepared_limits_test.go TestPreparedRestartThatLapsesIsReported -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- armGraceLocked, endRestart -->
  <!-- source: internal/plugins/ospf/sr_adjsid.go -- srWithdrawKeptAdjSIDs -->
  <!-- test: internal/plugins/ospf/gr_prepared_test.go TestPreparedRestartFreesRoutesAtGraceEnd -->
  <!-- test: internal/plugins/ospf/gr_prepared_test.go TestPreparedRestartFreesLabelsAtGraceEnd -->
- **A second preparation replaces the one in force.** The operator can run the
  command twice, or run it right before a daemon restart, whose drain prepares
  again. The second one lifts the suppression first, so the routes, the label
  entries and the Adj-SIDs of lost neighbors are up to date when it raises it
  again. It then sends a new Grace-LSA instance even when the contents are the
  same, because the helpers count the grace period from the instance they hold,
  and this router moves its own grace end and restart fact with them.
  Within MinLSInterval (5 seconds by default) of the last Grace-LSA, OSPF may not
  send another one (RFC 2328 Section 12.4). The second preparation then keeps the
  Grace-LSAs, the grace end and the reason of the first, and the drain waits for
  the acknowledgement of those. One that cannot save its fact leaves the first
  in force.
  <!-- source: internal/plugins/ospf/gr_restarter.go -- openPreparation, nextGrace, graceLSAWait, grRenewGraceLSAs -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- RenewLinkSelf -->
  <!-- test: internal/plugins/ospf/gr_prepared_again_test.go TestSecondPreparationRestartsTheGracePeriod -->
  <!-- test: internal/plugins/ospf/gr_prepared_again_test.go TestSecondPreparationRefreshesRoutes -->
  <!-- test: internal/plugins/ospf/gr_prepared_again_test.go TestSecondPreparationWithinMinLSIntervalKeepsTheGraceEnd -->
- **A preparation that could send no Grace-LSA is refused.** A preparation or an
  unplanned restart whose grace period is shorter than MinLSInterval (restart
  interval 1 to 4 seconds by default) can end while OSPF may not send another
  Grace-LSA yet. The flushed ones serve nobody, and neighbors that were not asked
  to help route around this router, so the command answers how many seconds to
  wait. A daemon restart in that window withdraws the routes as an ordinary stop
  does, and its drain reports the refusal. With `support planned-and-unplanned`
  the next start finds no fact, as after any ordinary stop, and enters an
  unplanned restart: it asks the neighbors to keep forwarding to this router
  although its routes are gone, until that restart ends.
  <!-- source: internal/plugins/ospf/gr_restarter.go -- openPreparation, graceLSAWait, recordGraceLSAs -->
  <!-- test: internal/plugins/ospf/gr_prepared_limits_test.go TestPreparationThatCouldSendNoGraceLSAIsRefused -->
- **An engine still in a restart refuses to prepare another one.** It installs no
  route until it leaves the restart (RFC 3623 Section 2), so it cannot bring its
  forwarding table up to date as Section 2.1 asks. The restart in force keeps its
  grace end and its fact. A daemon restart at that moment resumes from that fact,
  and its drain reports the refusal. An unplanned restart saves no fact, so the
  next start enters a new unplanned one. It sends the Grace-LSA the neighbors
  already hold, so they keep their first grace end. The two differ only when one of
  them waited for the boot count and announces a shorter period (below).
  <!-- test: internal/plugins/ospf/gr_prepared_again_test.go TestPreparationRefusedDuringARestart -->
- **A preparation, the end of one and the engine stop exclude each other.** Each
  holds `transition` from its first look at the graceful state to its last
  action. A grace timer that fires during a second preparation waits, and then
  ends nothing, and a plugin exit finds a preparation complete or not begun. The
  shutdown stops the graceful-restart manager first, before it takes down a
  virtual link, so no neighbor is lost while a preparation has the suppression
  lifted. A stopped engine refuses a preparation before it touches the restart
  fact, so the fact of an earlier one stays for the next start. The end of a restart
  holds `transition` over the disk write that clears the restart fact too. An engine
  stop, and a reload that removes the engine, therefore wait for that write.
  <!-- source: internal/plugins/ospf/gr.go -- grManager, stop -->
  <!-- source: internal/plugins/ospf/instance.go -- shutdown -->
  <!-- test: internal/plugins/ospf/gr_prepared_limits_test.go TestShutdownStopsPreparationsBeforeItTakesALinkDown -->
  <!-- test: internal/plugins/ospf/gr_prepared_again_test.go TestSecondPreparationIsWholeForWhatEndsTheFirst -->
  <!-- test: internal/plugins/ospf/gr_prepared_again_test.go TestRefusedPreparationKeepsTheOneInForce -->
- **A reload that removes an engine is not a restart.** An address family or an
  instance that leaves the configuration ends its preparation, or the restart it
  is still in, before its shutdown, so the shutdown withdraws what it installed.
  The restart fact goes too, so the same engine configured again starts cold.
  The base OSPFv2 engine does the same when the whole `ospf` block is removed.
  The plugin exit does not end a preparation: that exit is the restart.
  <!-- source: internal/plugins/ospf/instance.go -- retire, reconcile -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- discardRestart -->
  <!-- test: internal/plugins/ospf/gr_prepared_test.go TestRemovedInstanceDropsPreparedRestart -->
  <!-- test: internal/plugins/ospf/gr_prepared_test.go TestRemovedOSPFDropsPreparedRestart -->
- **A reload that changes the Router ID ends the restart too**, in force or prepared, before
  anything else. The neighbors help the old Router ID, and a restart in force flushes nothing,
  so the LSAs of the old one would stay and the FIB would stay frozen until the grace period
  ends. An engine that gets its first Router ID keeps the restart it resumed.
  <!-- source: internal/plugins/ospf/instance.go -- reconcile -->
  <!-- test: internal/plugins/ospf/rfc2328_router_id_change_test.go TestRouterIDChangeEndsTheRestart, TestFirstRouterIDKeepsTheRestart -->
- **The restarter exits on two triggers**: every pre-restart adjacency is Full
  again, or the grace period expires. The re-Full trigger is wired through the
  production neighbour Full sink, and the grace timer is the always-armed
  backstop. The third trigger of RFC 3623 Section 2.2, an LSA inconsistent with
  the pre-restart Router-LSA, is not wired: `noteInconsistentLSA` has no
  production caller.
  <!-- source: internal/plugins/ospf/gr_restarter.go -- exitRestart -->
  <!-- source: internal/plugins/ospf/gr_helper.go -- helper -->
- **The exit settles every area LSA the router received back from its
  neighbors.** During the restart such a copy is stored as received, with no
  record that this router originated it, and no origination or sweep touches it.
  On exit the router originates one LS sequence number past the copy, so its own
  instance replaces it. A Router, Network, summary or OSPFv3 area-scope LSA it
  no longer wants is flushed at MaxAge: the Network-LSA of a segment where it
  lost the Designated Router role, or has no Full neighbor, is one. The sweeps
  therefore read the area database and not the own-sequence records (RFC 3623
  section 2.3).
  <!-- source: internal/plugins/ospf/lsdb/origination.go -- areaSelfKeys, nextOwnSequenceForce, FlushStaleSelfLSAs, FlushStaleSummaryLSAs -->
  <!-- test: internal/plugins/ospf/lsdb/rfc3623_exit_self_lsas_test.go TestRFC3623ExitFlushesAReceivedNetworkLSANoLongerValid -->
  <!-- test: internal/plugins/ospf/rfc3623_v6_exit_self_lsas_test.go TestRFC3623OSPFv3ExitFlushesAReceivedNetworkLSA -->
- **On OSPFv2 shared media the helper finds X by address, not by Router ID.**
  On a broadcast, NBMA or point-to-multipoint segment the restarting neighbour
  is the one at the IP interface address the Grace-LSA body carries, whatever
  the Advertising Router field says. A Grace-LSA without that TLV, or naming an
  address no neighbour holds, identifies nobody and is ignored, and a flush is
  matched the same way. Every other segment, and every OSPFv3 Grace-LSA, names
  X by the Advertising Router (RFC 3623 section 3.1; FRR and BIRD do the same).
  <!-- source: internal/plugins/ospf/gr_helper.go -- graceOnReceive, graceRestarterV4 -->
- **While Ze helps X, SPF keeps the next hops through X.** Ze's Router-LSA keeps the
  link to X whatever the state of the adjacency (RFC 3623 section 3), so SPF still
  computes paths over it. X leaves Full with its first Hello after the restart,
  because that Hello does not list Ze, and it can go Down before the grace period
  ends. The helper session holds the address and the OSPFv3 Interface ID that X had
  when the help began, and the next-hop lookup answers from them while X is not Full.
  This covers OSPFv3 links, OSPFv2 unnumbered links and parallel OSPFv2 links whose
  far end the Router-LSAs do not name. It also keeps the outgoing interface of a
  numbered link, unless that interface has left the configuration since. A Full
  adjacency answers for itself. The answer ends with the session, and the helper exit
  runs SPF again.
  <!-- source: internal/plugins/ospf/gr_helper.go -- helpedNeighbor, helpedInterfaces, endHelper -->
  <!-- source: internal/plugins/ospf/neighbor/table.go -- nextHopLocked, NeighborInterfaceID -->
  <!-- test: internal/plugins/ospf/gr_helper_nexthop_test.go TestHelpedNeighborKeepsItsRoutes -->
  <!-- test: internal/plugins/ospf/gr_helper_nexthop_test.go TestHelpedParallelLinkKeepsItsOwnAddress -->
  <!-- test: internal/plugins/ospf/gr_helper_nexthop_test.go TestHelpedInterfaceNoLongerConfiguredIsNotNamed -->
- **Help over a virtual link keeps the link and bit V.** The backbone Router-LSA keeps
  the virtual link to X, and the Router-LSA of the transit area keeps bit V, whatever the
  state of the adjacency (RFC 3623 section 3). Ze builds both from the neighbor list of
  the virtual link's synthetic interface, and adds the neighbors it helps to that list,
  as it does for a real interface.
  <!-- source: internal/plugins/ospf/virtual_link.go -- virtualNeighbors -->
  <!-- test: internal/plugins/ospf/rfc3623_helper_virtual_link_test.go TestRFC3623HelperKeepsBitVOverAVirtualLink -->
- **Strict LSA checking ends the help only on a change of topology contents.** The
  LSA must be of LS type 1 to 5 or 7, or an OSPFv3 LSA of area or AS scope, and
  its contents must differ from the copy it replaces. A periodic refresh does not
  count (RFC 3623 section 3.2). A link-scope LSA does not count either: the
  restarting router sends one Grace-LSA on each interface, and with two links to
  Ze the second one would end the help on the first. On a virtual link a changed
  AS-external-LSA does not end the help, because no virtual link carries one (RFC 2328
  section 15). Only a received LSA is judged. A change Ze originates itself, after the
  loss of another neighbour for example, does not end the help.
  <!-- source: internal/plugins/ospf/gr_helper.go -- helperShouldExitOnChange -->
  <!-- source: internal/plugins/ospf/lsdb/lsdb.go -- contentChanged -->
  <!-- test: internal/plugins/ospf/gr_helper_two_links_test.go TestGraceLSAOnASecondLinkKeepsTheFirstHelped -->
- **The grace period is measured from the Grace-LSA LS age against the Grace
  Period TLV.** The age starts at zero, is not reset on retransmit, and DoNotAge
  is clear.
- **The restart facts persist through daemon state RPCs**: the restarting flag,
  grace end, reason, IPv6 Interface-ID map and prefix to LSA-ID map. Each engine
  reads its fact after the plugin handshake and before packet processing; a
  reload-created engine does the same. An absent or expired fact permits a cold
  start, while unreadable or corrupt state refuses initialization. Preparing a
  planned restart waits for durable acknowledgement before retaining the FIB or
  originating Grace-LSAs. A failed write is reported as a refused preparation.
  The plugin opens no local store. Offline doctor inspects the supplied read-only
  handle; runtime doctor reads through the SDK and reports unavailable or corrupt
  restart facts with `doctor-ospf-graceful-restart-nvs`. Named network instances
  namespace their keys as `<vrf>-v4-<id>` and `<vrf>-v6-<af>` while default-instance
  keys stay verbatim (`v4-<id>`, `v6-<af>`), so a restart or cancel in one VRF
  never overwrites or clears another instance's restart fact.
  <!-- source: internal/plugins/ospf/gr.go -- engine.grStorageKey, engine.grFactKey -->
  <!-- source: internal/plugins/ospf/gr_nvs.go -- restartFact, writeRestartFact -->
  <!-- source: internal/plugins/ospf/gr_preserve.go -- captureInterfaceIDs, capturePrefixLSIDs -->
  <!-- source: internal/plugins/ospf/gr_show.go -- grSnapshot -->
- **An unplanned restart sends its Grace-LSAs before the first Hello.** With
  `support planned-and-unplanned` and no planned restart fact, engine start runs
  in two steps. It first opens and registers every configured interface with the
  Hellos held. It then enters in-restart and floods one Grace-LSA per active
  interface, in a Link State Update to AllSPFRouters, although no adjacency
  exists yet. Only then do the interfaces start and send Hellos. The Grace-LSA
  pass walks the running interfaces, so it cannot run before they open.
  When an interface signs with a cryptographic key chain and its boot count is
  not saved yet (`ospf-12-auth.md`), the Grace-LSA cannot leave on it. The
  Grace-LSAs and every Hello of that instance then wait, on all its interfaces,
  because RFC 3623 Section 5 puts the Grace-LSAs before any Hello. The router is in
  its restart meanwhile, so it originates and withdraws nothing. The wait ends when
  the count is saved, and the Grace-LSAs leave first, or when the grace period ends.
  A restart that is over has nothing to announce, so no Grace-LSA leaves then: the
  interfaces that need no count start, and the signed ones go on waiting for it.
  They start before the restart fact is cleared, because that write can wait for the
  same disk as the boot count.
  A waiting interface receives nothing, so no database exchange starts before the
  Grace-LSA.
  A Grace-LSA that waited announces the seconds that are left of the restart and not
  the whole interval, so the help ends with the restart.
  An interface whose keys all have a send-lifetime that starts later gets no Grace-LSA
  in this pass, and the other interfaces do not wait for it. When a key may sign, that
  interface sends its own Grace-LSA and then its first Hello, if the restart is not over
  (`ospf-12-auth.md`).
  <!-- source: internal/plugins/ospf/instance.go -- openInterfaces, releaseHelloHold, graceLSAsMustWait, startHeldInterfaces -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- maybeUnplannedRestart, originateUnplannedGraceLSAs, announceLateInterfaces, graceSecondsLeft, endRestart -->
  <!-- test: internal/plugins/ospf/boot_count_test.go TestUnplannedGraceLSAsWaitForTheBootCount -->
  <!-- test: internal/plugins/ospf/boot_count_hold_test.go TestGraceEndStartsTheInterfacesThatSignNothing -->
  <!-- test: internal/plugins/ospf/boot_count_hold_test.go TestHelloDuringTheGraceHoldStartsNoExchange -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink -->
- **A Grace-LSA sent while the restart ends is flushed too.** The grace timer can
  fire while the worker that got the boot count sends the Grace-LSAs, so the flush
  of the exit can run before the last one is in the database. That one would stay
  there as the router's own, and the refresh would send it again every 30 minutes.
  The sender therefore looks at the restart again after it sent, and flushes when the
  restart is over. The exit clears the restart before it flushes, so one of the two
  flushes always comes last. The sender does not hold `transition`: the exit calls
  the same function with it held.
  <!-- source: internal/plugins/ospf/gr_restarter.go -- originateUnplannedGraceLSAs, endRestart -->
  <!-- source: internal/plugins/ospf/lsdb/aging.go -- RefreshSelf -->
  <!-- test: internal/plugins/ospf/boot_count_hold_test.go TestGraceLSASentAsTheRestartEndsIsFlushed -->
- **A restored OSPFv3 Interface ID remains the protocol identity after restart.**
  Runtime Hellos, the neighbor table and native LSAs use the same ID even when the
  live kernel ifindex differs. Ending suppression does not renumber an adjacency;
  transport receive/egress still uses the kernel index.
  <!-- source: internal/plugins/ospf/instance.go -- interfaceRuntimeConfigLocked, lsdbTopology -->
  <!-- source: internal/plugins/ospf/gr_preserve.go -- grInterfaceID -->
- **Restart-kind daemon drain prepares planned GR and waits for Grace-LSA
  acknowledgements without originating MaxLinkMetric.** On drain kind `restart`,
  each active engine with the restarter role enabled maps `in-place` to reason 1
  (software restart) and `reboot` to reason 2 (software reload/upgrade) (RFC
  3623 Appendix A, Section 3.1 policy (c)) and calls `prepareRestart`.
  `grOriginateGraceLSAs` returns one `graceOriginationResult` per walked
  non-passive interface (including refused originations, while `graceLSAs`
  counts installed entries only) with the installed instance header and the
  pre-flood Full neighbor snapshot. An interface with no key that may sign yet has no
  result, because no Grace-LSA can leave on it. `buildGraceWaitSet` admits a Full
  `(interface, router-id)` pair only when its interface installed a new instance,
  or holds the one an earlier preparation sent, and `LSDB.GraceQueued` holds that exact instance (`SameInstance`), logging
  unadmitted pairs; `waitGraceAcks` waits (RFC 3623 Section 2.1) until every
  pair is acknowledged (`!RetransmitPending` while still Full), loses its Full
  adjacency (logged as adjacency lost, never counted acknowledged), or the drain
  deadline ends (logging unacknowledged pairs). Engines without the restarter
  role run stop drain instead.
  <!-- source: internal/plugins/ospf/drain.go -- drainOSPFRestart, graceReasonForCause, buildGraceWaitSet, waitGraceAcks -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- graceOriginationResult, grOriginateGraceLSAs, grOriginateGraceLSAsOn, prepareRestart -->
  <!-- source: internal/plugins/ospf/gr_preserve.go -- v6OriginateGraceLSA -->

## Traps

- **OSPFv3 Grace function code 11 (`0x000B`) equals the OSPFv2 Opaque-AS type 11
  (`0x000B`) in the address-family-neutral LS type.** Broadening the link-type
  predicate for `0x000B` would hijack OSPFv2 Type-11 opaque routing. A distinct
  internal sentinel `0x800B` is mapped ONLY at the v6 codec seam and never
  reaches the wire. The opaque and AS-wide predicates are false for it.
  <!-- source: internal/plugins/ospf/types/lstype.go -- LSTypeGraceV6 -->
- **An exit trigger needs PRODUCTION wiring, not a test caller.** With the
  adjacency-Full note wired only in tests, the restarter exits at grace expiry
  alone. The kernel route sweep then runs at about 30 seconds against a 120
  second grace period, which is the exact blackhole graceful restart exists to
  prevent.
- The exit path runs on the grace-timer goroutine. Snapshot the mutex-guarded
  fields INSIDE the lock before the post-unlock work.
- Engine shutdown marks the GR manager stopped. `time.Timer.Stop` cannot cancel
  a callback that has already begun, and the receive worker can still deliver a
  Grace-LSA before the engine is cancelled, so after `stop` the manager arms no
  timer and every exit refuses. A late timer would otherwise write the shared
  `ze_ospf_gr_*` series for an engine that is gone.
  <!-- source: internal/plugins/ospf/gr.go -- stop -->
- The carrier gained an additive LS-age field on a received opaque delivery, so
  the IPv4 helper can honour the grace clock. The v6 native path reads the LSA
  header age already. Other consumers ignore the field.
- Helper content-change callbacks snapshot their sessions under the GR mutex,
  then release it before looking up engine state or topology. An exit based on
  that snapshot must not remove a newer helper session at the same key.
  <!-- source: internal/plugins/ospf/gr_helper.go -- onContentChange, helperExit -->
