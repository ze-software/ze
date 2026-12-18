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
  families.
  <!-- source: internal/plugins/ospf/gr.go -- suppressInstall -->
  <!-- source: internal/plugins/ospf/spf/install.go -- Installer -->
- **Preparing a planned restart runs SPF before it raises the graceful stop.**
  An LSDB change arms the SPF back-off timer, so a result can still be pending
  when the operator prepares the restart. Left to fire later, that run would
  compute the route under suppression and the retained FIB would be stale. The
  run happens while install still applies, so the FIB kept across the restart
  is up to date (RFC 3623 section 2.1).
  <!-- source: internal/plugins/ospf/gr_restarter.go -- prepareRestart, grRefreshFIB -->
- **The restarter exits on three triggers**: every pre-restart adjacency is Full
  again, an inconsistent LSA arrives, or the grace period expires. The re-Full
  trigger is wired through the production neighbour Full sink, and the grace
  timer is the always-armed backstop.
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
  restart facts with `doctor-ospf-graceful-restart-nvs`.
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
  <!-- source: internal/plugins/ospf/instance.go -- openInterfaces, releaseHelloHold -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- maybeUnplannedRestart -->
  <!-- source: internal/plugins/ospf/lsdb/link_scope.go -- floodLink -->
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
  pre-flood Full neighbor snapshot. `buildGraceWaitSet` admits a Full
  `(interface, router-id)` pair only when its interface installed a new instance
  and `LSDB.GraceQueued` holds that exact instance (`SameInstance`), logging
  unadmitted pairs; `waitGraceAcks` waits (RFC 3623 Section 2.1) until every
  pair is acknowledged (`!RetransmitPending` while still Full), loses its Full
  adjacency (logged as adjacency lost, never counted acknowledged), or the drain
  deadline ends (logging unacknowledged pairs). Engines without the restarter
  role run stop drain instead.
  <!-- source: internal/plugins/ospf/drain.go -- drainOSPFRestart, graceReasonForCause, buildGraceWaitSet, waitGraceAcks -->
  <!-- source: internal/plugins/ospf/gr_restarter.go -- graceOriginationResult, grOriginateGraceLSAs, prepareRestart -->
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
