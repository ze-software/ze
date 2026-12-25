# OSPF AS-external routes, redistribution and default-information

ASBR Type 5 origination (RFC 2328 Section 12.4.4), the Section 16.4 external
computation, bidirectional redistribution, and `default-information originate`.

## Decisions

- **Two route paths that are never merged.** FIB install is
  `locrib.Path` to sysrib to fibkernel, ranked at the declared OSPF distance
  (default 110). Redistribution is
  the redistribution events path in and out, and it never touches the kernel.
  OSPF resolves intra, then inter, then E1, then E2 internally and publishes ONE
  winning `locrib.Path` per prefix. Path TYPE is the primary key: E1 always
  beats E2 whatever the cost.
  <!-- source: internal/plugins/ospf/spf/external.go -- betterExternal -->
  NSSA source preference is a final tie-break for functionally equivalent
  LSAs with a shared non-zero forwarding address. It cannot override metric
  type or cost. The forwarding lookup retains area identity: Type 7 uses its
  own NSSA, and Type 5 uses a Type-5-capable area.
  <!-- source: internal/plugins/ospf/spf/external.go -- resolveForwarding, betterExternal -->
  <!-- source: internal/plugins/ospf/redistribute/redistribute.go -- ExternalInjector, OptionalInjector -->
- **The redistribution source name and the consumer name are both the single
  string `ospf`, and redistribution is isolated per network-instance table.**
  `RegisterOSPFSources` declares `InstanceRoutes: true`, and each `vrfOSPF`
  registers its own per-table `Consumer` (`configredist.ReregisterConsumer(table, c)`
  and `configredist.UnregisterConsumer(table, c)` on retirement) carrying its
  isolated export filter chain, alongside its own per-table `Source`
  (`NewSourceForTable(bus, table)`). The generic loop-prevention evaluator
  rejects OSPF self-import with no OSPF-specific code.
  <!-- source: internal/plugins/ospf/redistribute/source.go -- RegisterOSPFSources, NewSourceForTable -->
  <!-- source: internal/plugins/ospf/redistribute/consumer.go -- Consumer -->
  <!-- source: internal/plugins/ospf/vrf_runtime.go -- vrfOSPF.startWiring, vrfOSPF.detachRedistribution -->
- **The producer keeps the route set its SPF deltas built and answers a replay
  request with it, stamped with its owning routing table.** The redistribute
  orchestrator's late-join replay, and its reload and rollback reconciliation,
  judge only what each producer sends back for a request, so a producer that
  emitted deltas alone left a widened import chain with nothing to admit until
  the next SPF run. Each `vrfOSPF`'s `Source` stamps `Table: table` (`254` for
  default, `1000..1999` for named instances) on every live delta and on every
  replay batch, emitted under the lock that orders the deltas, so a replay never
  revives a route a later delta removed or crosses between VRFs.
  <!-- source: internal/plugins/ospf/redistribute/source.go -- Source.Replay, Source.recordAndSend, emitDeltaForTable -->
- **An external origination MinLSInterval defers starts the maintenance
  worker.** RFC 2328 Section 12.4 delays the next instance by up to
  MinLSInterval, and the worker's tick generates it by replaying every retained
  import. Interface enrolment is the other thing that starts the worker, so an
  ASBR with no interface yet would otherwise keep a withdrawn and re-offered
  route's LSA at MaxAge until an interface opened. OSPFv2 and OSPFv3 both do it.
  <!-- source: internal/plugins/ospf/redist_wiring.go -- injectExternalLocked -->
  <!-- source: internal/plugins/ospf/origination_v6_external.go -- v6InjectExternal -->
- **`default-information originate` lives on the engine, not in the
  redistribution package**, because it reads engine and LSDB state. `always`
  originates unconditionally. The bare form originates only while a NON-OSPF
  default exists in that instance's Loc-RIB, re-evaluated at config-apply and
  live through a per-table Loc-RIB change watcher. Each `vrfOSPF` reads and
  watches `locrib.DefaultTables().Table(table)` for its own routing table (`254`
  for default, `1000..1999` for named instances) so a default route in one VRF
  never triggers or withdraws origination in another.
  <!-- source: internal/plugins/ospf/default.go -- applyDefaultInformation, watchDefaultRoute, hasNonOSPFDefault -->
- **Every default-route decision asks the address family first.** One function
  answers which default prefix this engine advertises and which Loc-RIB family
  its condition reads. IPv4 OSPFv2 and IPv4-over-OSPFv3 instances use 0.0.0.0/0;
  IPv6 instances use ::/0. The multicast instances retain their own Loc-RIB
  family. Wire origination then chooses Type 5 or the OSPFv3 0x4005 LSA.
  An NSSA-only router suppresses that AS-wide copy, and an imported default
  is reconciled as Type 7 under the source's propagation policy.
  <!-- source: internal/plugins/ospf/default.go -- defaultRoute, originateDefaultExternal -->
- **The OSPFv3 default takes its Link State ID from the redistribution table.**
  RFC 5340 Section 4.4.3.6 strips the OSPFv3 external Link State ID of all
  addressing semantics, so nothing in ::/0 derives it. Allocating it from the one
  `redistV6` table is what makes the two intents reach the same LSA, and it also
  keeps the default inside the keep-set the redistribution withdrawal builds.
  <!-- source: internal/plugins/ospf/default.go -- v6OriginateDefaultExternal -->

## Traps

- **A new concurrent reader exposes a latent LSDB race. Fix the LSDB, do not
  serialize the caller.** The origination path mutated the `*Entry` returned by
  `install()` after the lock was released, while the self-external count read the
  same fields under `RLock`. Single-threaded origination hid it. The fix holds
  the LSDB mutex across install, header read and purge marking.
- **`locrib.RIB.Lookup` returns a shallow `PathGroup` copy whose `Paths` slice
  shares the stored backing array.** Ranging it after the shard lock is released
  races an in-place upsert. Scan inside `RIB.Inspect` or `RIB.Iterate`, under the
  lock.
- **Two independent intents that share one LSA key need a coordinated lifecycle,
  not a self-ownership flag.** `default-information originate` and a
  redistributed default share one AS-External key, in either address family:
  0.0.0.0/0 keyed Type 5 for OSPFv2, ::/0 keyed 0x4005 for OSPFv3. Both intents
  are tracked, and the key is purged only when neither wants it. All
  default-route mutations are serialized under one mutex, and the redistribution
  entry points hand the default to that coordinator BEFORE the address-family
  split, so neither family gets the coordination and the other the race.
- **A read-decide-write operation is serialized end to end.** A stale watcher
  must not re-originate a default that configuration has just withdrawn.
  Lock order is default-information mutex, then NSSA mutex when accessing
  redistribution intent, then engine mutex, then LSDB mutex. The external
  replay pass releases the NSSA mutex before entering the default coordinator.
- **A Loc-RIB change handler runs UNDER the shard write lock and must not
  re-enter the RIB.** The handler does a non-blocking send to a coalescing
  buffered channel, and a long-lived worker does the work outside the lock.
- **Conditional default-information excludes OSPF's own default**, or it
  self-sustains.
- **A purge bypasses MinLSInterval.** RFC 2328 Section 14.1 flushing is not
  rate-limited.
- **Self Type-5 LSAs are refreshed from the AS-wide store as well as the area
  stores.** A self-refresh that walks only the area stores lets every
  redistributed external, the originated default and every NSSA-translated Type
  5 reach MaxAge and be purged about `LSRefreshTime` after the last topology
  change. That blackholes the routes domain-wide while redistribution is active.
- **One bool cannot encode "no change" AND "install failed".** An external
  origination that returns a single `changed` flag hides a store-full rejection,
  and the consumer still counts the route as injected. Failures get their own
  error channel, and store exhaustion is logged where the install is rejected.
