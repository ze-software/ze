# FIB Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for forwarding information base programming across the Linux kernel and VPP backends.

| Document | Summary |
|----------|---------|
| [fib-depth-4-srv6.md](fib-depth-4-srv6.md) | SRv6 ingress encapsulation programming in the kernel and VPP FIB backends |
| [fib-vpp-route-ownership.md](fib-vpp-route-ownership.md) | Route ownership tagging, stale IP route sweeping, and the routes VPP refused or did not answer for, in `fib-vpp` |

## Kernel ECMP Nexthop Objects

In `fib-kernel`, single-path routes, discard routes, and kernel LFA/TI-LFA backup rewrites stay direct `netlink.Route` installs (`buildRichRoute`), preserving `RTA_PRIORITY = routePriority(Distance, Metric)` and avoiding unnecessary object churn. Equal-cost multipath routes yielding two or more distinct forwarding targets (`buildMultiPathTargets`) allocate reference-counted `rtprotZE` Linux member nexthops (`NHA_OIF` resolved via `RouteGetWithOptions` when gateway-only, `Nhmsg.Family = AF_INET6` for IPv4-via-IPv6, `RTNH_F_ONLINK`, and per-member `NHA_ENCAP`) and a `NEXTHOP_GRP_TYPE_MPATH` group above `0x40000000` via `RTM_NEWNEXTHOP`, point the route at the group via `RTA_NH_ID`, and release obsolete groups before unreferenced members on replace, withdraw, startup sweep, and stop flush.

<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- nexthopManager, buildMultiPathTargets, addECMPNexthopRoute, replaceECMPNexthopRoute, rawNexthopNetlinkOps -->
<!-- source: internal/plugins/fib/kernel/backend_replay_linux.go -- reassertRichRoute -->
<!-- test: internal/plugins/fib/kernel/nexthop_group_integration_linux_test.go -- TestKernelNexhopGroupIntegration -->

## One stale sweep for each network instance

After a restart `fib-kernel` keeps the routes a previous run left and removes the ones no protocol announces again. It does this separately for each network instance (`sweepSchedule`), because BGP finishes its route selection in one instance before another (RFC 4724 Section 4.1):

| What fib-kernel knows of the instance | When its stale routes are removed |
|---------------------------------------|-----------------------------------|
| Nothing from BGP | `sweep-delay` after fib-kernel started |
| BGP noted a deferral before fib-kernel listened | `sweep-delay` and the noted time after the start, or as the events below say |
| `(bgp-rib, selection-deferred)` arrived | The bound in the event and `sweep-delay` after it arrived. The bound can be longer than the instance's own wait, when it imports routes from an instance that waits longer |
| `(bgp-rib, selection-complete)` after a `selection-deferred` | When the system RIB answered a replay request that `fib-kernel` sent after it, or 5 minutes after it when no answer comes |
| `selection-complete` with no `selection-deferred` before it: BGP waited for nothing there, or `fib-kernel` started during the wait (a restart, a respawn) and missed the event | At the later of `sweep-delay` after the start and that answer, or its 5 minutes |

The routes BGP selected reach `fib-kernel` through the system RIB, so they can come after `selection-complete`. `fib-kernel` therefore asks for a replay with a token of its own (`sysribevents.NewReplayToken`) and sweeps at the `(system-rib, replay-complete)` that carries it. The system RIB first passes on every change it took before the request ([unified-locrib.md](../rib/unified-locrib.md#authoritative-selected-views)). `fib-kernel` programs each batch before the system RIB can send the next one, in either placement of the system RIB, so the answer never overtakes a route.

One request runs at a time and serves every instance that completed before it was sent. An instance that completes later waits for the next one. A request without an answer is sent again every 30 seconds, because a full queue refuses it and a system RIB that restarts forgets it.

BGP's start hook takes the stale routes out of the Loc-RIB at the same `selection-complete`. It subscribed first, and the bus of the daemon calls its subscribers in that order. So the replay also holds the route of another protocol that takes the place of a BGP route.

The configured instances are read once, when the sweep starts, so `fib-kernel` starts after the `network-instance` plugin. The routes of a table that no configured instance has go with those of the default instance. Each instance has its own `fib-orphan` warning, so a clean sweep of one does not clear what another reported.

The AF_MPLS in-labels and the nexthop objects belong to no single instance. `sweepShared` removes them once, after the last instance: a leftover label can still carry traffic into an instance that waits, and deleting a nexthop object removes every route that uses it.

<!-- source: internal/plugins/fib/kernel/sweep_schedule.go -- sweepSchedule, newSweepSchedule, readNotes, selectionDeferred, selectionComplete, dueLocked, takeDue -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- waitAndSweepStale, sweepInstance, sweepShared, orphanSubject -->
<!-- source: internal/plugins/fib/kernel/register.go -- init -->
<!-- test: internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go -- TestSweepLeavesTheInstanceStillDeferred, TestSweepWaitsForANamedInstanceAlone, TestShortBoundFedInstanceOutlastsItsFeeder, TestInstanceThatWaitedForNothingIsSweptAtSweepDelay, TestSweepKeepsTheOrphanWarningOfEachInstance, TestLabelsAreSweptWithTheLastInstance -->
<!-- source: internal/plugins/fib/kernel/sweep_schedule.go -- replayDue, replayComplete, sweepReplayRetry, sweepReplayWait -->
<!-- source: internal/component/sysrib/route_view_output.go -- publish -->
<!-- source: internal/component/plugin/server/engine_event.go -- dispatch -->
<!-- test: internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go -- TestRouteRefreshedAfterTheCompletionIsNotSwept, TestReplayAnswersOnlyTheInstancesCompletedBeforeIt, TestUnansweredReplayIsAskedAgainAndBounded, TestDeferralAfterTheCompletionKeepsTheRoutes, TestSweepAfterALateStartWaitsForTheReplay -->
<!-- test: internal/component/plugin/server/engine_event_order_test.go -- TestEngineHandlersRunInSubscriptionOrder -->
<!-- test: internal/plugins/fib/kernel/register_test.go -- TestFIBKernelStartsAfterTheNetworkInstances -->

## The routes the kernel still holds

`registry.ForwardingStateHeld` answers which of a list of routes the forwarding planes still hold. It asks only the FIB writers that its caller names. At a planned restart BGP names the ones that run (`registry.LoadedPlugins`), because a reload keeps the writer that the engine added, also when `interface { backend }` changes. At the start no plugin runs yet, so BGP names the ones that the start loads for the configuration (`config.FIBWritersThatWillRun`). Both include a writer that the engine added for a route producer. A plugin that keeps its routes when ze stops (`PreservesForwardingState`) also declares `HoldsForwardingState`, and a route counts only when every such plugin that runs holds it. A FIB writer declares the address families it programs (`ForwardingStateFamilies`), whether or not it keeps them: `fib-kernel` declares IPv4 and IPv6 unicast and keeps both, unless it flushes at the stop. `fib-vpp` declares the same two and has no `PreservesForwardingState`, so it claims neither, and `ForwardingStateHeld` does not ask it. VPP can still hold the routes: one in its systemd unit keeps its FIB while Ze restarts ([fib-vpp-route-ownership.md](fib-vpp-route-ownership.md#the-sweep)), and one that Ze spawned stops with Ze. Nothing compares what VPP holds with what Ze installed, so Ze claims nothing. A plugin that has no answer, or fails to look, holds nothing, and the caller gets an error to report.

What a protocol may tell its neighbors is a stricter question, and `registry.PreservedFamilies` answers it: a family counts only when every running writer that declares it keeps its routes, because the neighbors' traffic can enter any of the planes. With `fib-kernel` beside `fib-vpp`, `PreservedFamilies` is empty and `WritersLosingFamily` names `fib-vpp`, so BGP leaves the Forwarding State bit clear and logs that name. The kernel routes there serve the router's own traffic. `ForwardingStatePreserved` and `ForwardingStateHeld` still answer for `fib-kernel` alone, so those routes are recorded at a planned restart and put back at the start.

`fib-kernel` answers from a listing of the kernel, by table and prefix, on a socket of its own. It needs no running plugin and changes nothing. A route is held when Ze installed it and one of its next hops is live. A route can also redirect: a next hop sends the packet to be looked up again in another table. Such a route is held only when each table it names forwards the same prefix, by a route of any owner. That target does not count when it is gone, has only dead next hops, discards the packet, or is itself a redirect. The other tables are listed only when a held route has a redirect.

<!-- source: internal/component/plugin/registry/forwarding_held.go -- ForwardingStateHeld, ForwardingRoute, PreservedFamilies, WritersLosingFamily -->
<!-- test: internal/component/plugin/registry/forwarding_state_test.go -- TestPreservedFamiliesNeedEveryWriterOfTheFamily -->
<!-- test: internal/component/bgp/reactor/forwarding_state_test.go -- TestForwardingStateBitNeedsEveryWriterOfTheFamily -->
<!-- source: internal/component/bgp/retainedroutes/record.go -- runningFIBWriters, fibWritersOfStart -->
<!-- source: internal/plugins/fib/kernel/forwarding_held.go -- heldForwardingState, forwardingTargets -->
<!-- source: internal/plugins/fib/kernel/forwarding_held_linux.go -- openForwardingReader, listTableRoutes, parseTableRoute, applyNexthopObject -->
<!-- test: internal/component/plugin/registry/forwarding_held_test.go -- TestForwardingStateHeldNeedsEveryPreservingPlane -->
<!-- source: internal/plugins/fib/kernel/register.go -- preservesForwardingState, preservedFamilies -->
<!-- test: internal/plugins/fib/vpp/forwarding_families_test.go -- TestFibVPPDeclaresItsFamiliesAndPreservesNone -->
<!-- source: internal/component/vpp/lifecycle.go -- stopAndCleanupActive, startSystemdVPPInstance -->
<!-- test: internal/plugins/fib/kernel/preserved_families_test.go -- TestForwardingStatePreservedAsksWritersThatRun -->
<!-- test: internal/plugins/fib/kernel/preserved_families_integration_linux_test.go -- TestKernelPlaneDeclaresOnlyFamiliesItKeeps -->
<!-- test: internal/plugins/fib/kernel/forwarding_held_test.go -- TestForwardingStateHeldListsZeRoutes -->
<!-- test: internal/plugins/fib/kernel/forwarding_held_linux_test.go -- TestParseTableRoute, TestApplyNexthopObject -->

## Dynamic network-instance retirement and missing devices

`fib-kernel` participates in Phase 2 `OperationSectionRetire` before Zone 2 tears down Linux VRF devices: `retireTables` flushes owned routes and clears pending retries and diagnostics for each retired non-main table, while `OnConfigOperationRollback` broadcasts `(system-rib, replay-request)` if the transaction rolls back. When VRF deletion races ahead of a withdrawal, `delOwnedRoute`, `delChange`, and `deleteEntriesLocked` treat missing table or device errors (`ESRCH`, `ENODEV`, `ENXIO`, `iface.ErrInterfaceNotFound`, `netlink.LinkNotFoundError`) on removal as idempotent cleanup, and `retryOnePendingLocked` and `recoverMissingRoutes` drop parked retries and recovery entries for non-main tables instead of retrying against a deleted VRF indefinitely (preserving main-table retries for hotplugged interfaces).

<!-- source: internal/plugins/fib/kernel/backend.go -- isMissingTableOrDevice -->
<!-- source: internal/plugins/fib/kernel/backend_linux.go -- delOwnedRoute, isPlatformMissingTableOrDevice -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- delChange, purgeRouteKeyLocked, retireTables -->
<!-- source: internal/plugins/fib/kernel/pending_retry.go -- fibKernel.retryOnePendingLocked -->
<!-- source: internal/plugins/fib/kernel/route_recovery.go -- fibKernel.recoverMissingRoutes -->
<!-- source: internal/plugins/fib/kernel/register.go -- runFIBKernelPlugin -->
<!-- test: internal/plugins/fib/kernel/vrf_retire_test.go TestFIBKernelDropsMissingTableRetriesAndRetires, TestFIBKernelSectionRetireParsing -->
