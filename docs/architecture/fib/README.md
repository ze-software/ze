# FIB Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for forwarding information base programming across the Linux kernel and VPP backends.

| Document | Summary |
|----------|---------|
| [fib-depth-4-srv6.md](fib-depth-4-srv6.md) | SRv6 ingress encapsulation programming in the kernel and VPP FIB backends |
| [fib-vpp-route-ownership.md](fib-vpp-route-ownership.md) | Route ownership tagging, stale IP route sweeping, and the routes VPP refused or did not answer for, in `fib-vpp` |

## Both writers run inside the daemon only

`fib-kernel` and `fib-vpp` declare `RunsInProcessOnly`, because each one uses state that a process of its own does not hold. `fib-vpp` reaches VPP through the connection that the `vpp` component holds in the daemon (`vppcomp.GetActiveConnector`). The reasons of `fib-kernel` are in [mpls-kernel.md](../mpls/mpls-kernel.md). Config validation refuses `process separate;` for both, and `ze plugin fib-kernel` and `ze plugin fib-vpp` exit 1 with the `internal` endpoint to write ([registration fields](../plugin/plugin-system.md#registration-fields)).

<!-- source: internal/plugins/fib/vpp/register.go -- init -->
<!-- source: internal/plugins/fib/kernel/register.go -- init -->
<!-- source: internal/component/vpp/vpp.go -- GetActiveConnector -->
<!-- test: internal/plugins/fib/vpp/register_external_test.go -- TestFibVPPRunsInProcessOnly, TestConfigRefusesFibVPPInAProcessOfItsOwn -->

## Kernel ECMP Nexthop Objects

In `fib-kernel`, single-path routes, discard routes, and kernel LFA/TI-LFA backup rewrites stay direct `netlink.Route` installs (`buildRichRoute`), preserving `RTA_PRIORITY = routePriority(Distance, Metric)` and avoiding unnecessary object churn. Equal-cost multipath routes yielding two or more distinct forwarding targets (`buildMultiPathTargets`) allocate reference-counted `rtprotZE` Linux member nexthops (`NHA_OIF` resolved via `RouteGetWithOptions` when gateway-only, `Nhmsg.Family = AF_INET6` for IPv4-via-IPv6, `RTNH_F_ONLINK`, and per-member `NHA_ENCAP`) and a `NEXTHOP_GRP_TYPE_MPATH` group above `0x40000000` via `RTM_NEWNEXTHOP`, point the route at the group via `RTA_NH_ID`, and release obsolete groups before unreferenced members on replace, withdraw, startup sweep, and stop flush.

<!-- source: internal/plugins/fib/kernel/nexthop_object_linux.go -- nexthopManager, buildMultiPathTargets, addECMPNexthopRoute, replaceECMPNexthopRoute, rawNexthopNetlinkOps -->
<!-- source: internal/plugins/fib/kernel/backend_replay_linux.go -- reassertRichRoute -->
<!-- test: internal/plugins/fib/kernel/nexthop_group_integration_linux_test.go -- TestKernelNexhopGroupIntegration -->

## One stale sweep for each network instance

After a restart `fib-kernel` and `fib-vpp` keep the routes a previous run left and remove the ones no protocol announces again. They do this separately for each network instance, because BGP finishes its route selection in one instance before another (RFC 4724 Section 4.1). One schedule times both (`stalesweep.Schedule`). It keeps the deadlines, hears the events and says when to ask for a replay. The writer removes the routes. `sweep-delay` is a setting of `fib kernel`, and 30 seconds in `fib-vpp` (`labelSweepDelay`):

| What the writer knows of the instance | When its stale routes are removed |
|---------------------------------------|-----------------------------------|
| Nothing from BGP | At the later of `sweep-delay` after the writer started and the answer to its opening request (below), or 5 minutes after the start when no answer comes |
| BGP noted a deferral before the writer listened | `sweep-delay` and the noted time after the start, or as the events below say |
| `(bgp-rib, selection-deferred)` arrived | The bound in the event and `sweep-delay` after it arrived. The bound can be longer than the instance's own wait, when it imports routes from an instance that waits longer |
| `(bgp-rib, selection-complete)` after a `selection-deferred` | When the system RIB answered a replay request that the writer sent after it, or 5 minutes after it when no answer comes |
| `selection-complete` with no `selection-deferred` before it: BGP waited for nothing there, or the writer started during the wait (a restart, a respawn, a VPP that connected late) and missed the event | At the later of `sweep-delay` after the start and that answer, or its 5 minutes |

The routes BGP selected reach the writer through the system RIB, so they can come after `selection-complete`. The writer therefore asks for a replay with a token of its own (`sysribevents.NewReplayToken`) and sweeps at the `(system-rib, replay-complete)` that carries it. The system RIB first passes on every change it took before the request ([unified-locrib.md](../rib/unified-locrib.md#authoritative-selected-views)), in either placement of the system RIB. `fib-kernel` programs each batch before the system RIB can send the next one, so the answer never overtakes a route. `fib-vpp` queues routes, so it sends VPP everything in its queue before it acts on an answer or sweeps (`settleRoutes`).

One request runs at a time and serves every instance that completed before it was sent. An instance that completes later waits for the next one. A request without an answer is sent again every 30 seconds, because a full queue refuses it and a system RIB that restarts forgets it.

BGP's start hook takes the stale routes out of the Loc-RIB at the same `selection-complete`. It subscribed first, and the bus of the daemon calls its subscribers in that order. So the replay also holds the route of another protocol that takes the place of a BGP route.

The configured instances are read once, when the schedule starts, so both writers start after the `network-instance` plugin. The routes of a table that no configured instance has go with those of the default instance. In `fib-kernel` each instance has its own `fib-orphan` warning, so a clean sweep of one does not clear what another reported.

What belongs to no single instance goes once, after the last instance (`SweepShared`): the label routes of both writers, and the nexthop objects of the kernel. A leftover label can still carry traffic into an instance that waits, and deleting a nexthop object removes every route that uses it.

Each writer gives the schedule one more request, the one it sends as it starts (`Opening`). An instance of which BGP says nothing is not swept before its answer, or before 5 minutes without one. A writer can start long after BGP selected its routes: after a restart of the plugin, and in `fib-vpp` also on `vpp/adopted` or when VPP connects late. Then no event and no note of BGP tells it to wait, and only the answer says that the selected routes have reached it. The request is sent again until it is answered, also after the last sweep, because VPP's recovery waits for the answer too ([fib-vpp-route-ownership.md](fib-vpp-route-ownership.md#the-sweep)). A request of `fib-vpp` is not sent again while a part of a replay arrives.

<!-- source: internal/component/sysrib/stalesweep/schedule.go -- Schedule, New, Step, InstanceOf, readNotes, selectionDeferred, selectionComplete, dueLocked, takeDue -->
<!-- source: internal/component/sysrib/stalesweep/schedule.go -- replayDue, replayComplete, ReplayRetry, ReplayWait, Opening -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- waitAndSweepStale, sweepInstance, sweepShared, orphanSubject -->
<!-- source: internal/plugins/fib/kernel/register.go -- init -->
<!-- source: internal/plugins/fib/vpp/fibvpp.go -- newSweepSchedule, settleRoutes -->
<!-- source: internal/plugins/fib/vpp/register.go -- init -->
<!-- test: internal/component/sysrib/stalesweep/schedule_test.go -- TestStepSettlesBeforeItSweeps, TestFailedSettleSweepsNothing, TestOpeningRequestOutlivesTheSweeps, TestInstanceOfATable -->
<!-- test: internal/plugins/fib/kernel/rfc4724_sweep_instance_test.go -- TestSweepLeavesTheInstanceStillDeferred, TestSweepWaitsForANamedInstanceAlone, TestShortBoundFedInstanceOutlastsItsFeeder, TestInstanceThatWaitedForNothingIsSweptAtSweepDelay, TestSweepKeepsTheOrphanWarningOfEachInstance, TestLabelsAreSweptWithTheLastInstance -->
<!-- source: internal/component/sysrib/route_view_output.go -- publish -->
<!-- source: internal/component/plugin/server/engine_event.go -- dispatch -->
<!-- test: internal/plugins/fib/kernel/rfc4724_sweep_replay_test.go -- TestRouteRefreshedAfterTheCompletionIsNotSwept, TestReplayAnswersOnlyTheInstancesCompletedBeforeIt, TestUnansweredReplayIsAskedAgainAndBounded, TestDeferralAfterTheCompletionKeepsTheRoutes, TestSweepAfterALateStartWaitsForTheReplay, TestSweepWaitsForTheFirstReplay -->
<!-- test: internal/plugins/fib/vpp/rfc4724_stale_sweep_test.go -- TestVPPStaleRouteOutlivesTheSelectionDeferral, TestVPPStaleSweepIsBounded, TestVPPSweepsEachInstanceAlone, TestVPPAdoptedSweepWaitsForItsReplay, TestVPPFirstReplayIsAskedUntilAnswered, TestFibVPPStartsAfterTheNetworkInstances -->
<!-- test: internal/component/plugin/server/engine_event_order_test.go -- TestEngineHandlersRunInSubscriptionOrder -->
<!-- test: internal/plugins/fib/kernel/register_test.go -- TestFIBKernelStartsAfterTheNetworkInstances -->

## The routes the kernel still holds

`registry.ForwardingStateHeld` answers which of a list of routes the forwarding planes still hold. It asks only the FIB writers that its caller names. At a planned restart BGP names the ones that run (`registry.LoadedPlugins`), because a reload keeps the writer that the engine added, also when `interface { backend }` changes. At the start no plugin runs yet, so BGP names the ones that the start loads for the configuration (`config.FIBWritersThatWillRun`). Both include a writer that the engine added for a route producer. A plugin that keeps its routes when ze stops (`PreservesForwardingState`) also declares `HoldsForwardingState`, and a route counts only when every such plugin that runs holds it. A FIB writer declares the address families it programs (`ForwardingStateFamilies`), whether or not it keeps them: `fib-kernel` declares IPv4 and IPv6 unicast and keeps both, unless it flushes at the stop. `fib-vpp` declares the same two and has no `PreservesForwardingState`, so it claims neither, and `ForwardingStateHeld` does not ask it. VPP can still hold the routes: one in its systemd unit keeps its FIB while Ze restarts ([fib-vpp-route-ownership.md](fib-vpp-route-ownership.md#the-sweep)), and one that Ze spawned stops with Ze. At a restart nothing compares what VPP holds with what the previous run installed, so Ze claims nothing. The drift check (`show system drift`) compares VPP only with what the running writer sent. A plugin that has no answer, or fails to look, holds nothing, and the caller gets an error to report.

What a protocol may tell its neighbors is a stricter question, and `registry.PreservedFamilies` answers it: a family counts only when every running writer that declares it keeps its routes, because the neighbors' traffic can enter any of the planes. With `fib-kernel` beside `fib-vpp`, `PreservedFamilies` is empty and `WritersLosingFamily` names `fib-vpp`, so BGP leaves the Forwarding State bit clear and logs that name. The kernel routes there serve the router's own traffic. `ForwardingStatePreserved` and `ForwardingStateHeld` still answer for `fib-kernel` alone, so those routes are recorded at a planned restart and put back at the start.

The family that a writer declares names a forwarding table, and one BGP family can use the table of another. Labeled unicast (SAFI 4) has its routes in the table of unicast, each with the label to push. BGP therefore asks the registry for the family that `ribevents.LocRIBTarget` answers, and no writer declares labeled unicast. A listing by table and prefix says enough for such a route, because Ze binds no label of its own to it ([MPLS](../../guide/mpls.md)), so the family has no `AF_MPLS` entry that a restart could lose. When Ze binds one, the answer has to cover that entry too. A lost route counts for every BGP family that uses the table it is missing from (`Start.Lost`), so for unicast and labeled unicast of one address family together, in the network instance of that table. The record holds only the winner of a prefix, so it cannot say whether the other family had a route for it too. A stale route that the end of route selection of one family removes counts for the other family as well (`StaleTableSwept`).

`fib-kernel` answers from a listing of the kernel, by table and prefix, on a socket of its own. It needs no running plugin and changes nothing. A route is held when Ze installed it and one of its next hops is live. A route can also redirect: a next hop sends the packet to be looked up again in another table. Such a route is held only when each table it names forwards the same prefix, by a route of any owner. That target does not count when it is gone, has only dead next hops, discards the packet, or is itself a redirect. The other tables are listed only when a held route has a redirect.

<!-- source: internal/component/plugin/registry/forwarding_held.go -- ForwardingStateHeld, ForwardingRoute, PreservedFamilies, WritersLosingFamily -->
<!-- test: internal/component/plugin/registry/forwarding_state_test.go -- TestPreservedFamiliesNeedEveryWriterOfTheFamily -->
<!-- test: internal/component/bgp/reactor/forwarding_state_test.go -- TestForwardingStateBitNeedsEveryWriterOfTheFamily -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- FamilyPreserved, WritersLosingFamily, Lost, StaleTableSwept -->
<!-- source: internal/component/bgp/retainedroutes/wait.go -- familyComplete, holdsStale -->
<!-- source: internal/core/bgp/ribevents/loc_rib_target.go -- LocRIBTarget -->
<!-- test: internal/component/bgp/reactor/forwarding_state_test.go -- TestForwardingStateBitOfLabeledUnicast -->
<!-- test: internal/component/bgp/retainedroutes/start_test.go -- TestLostRouteCountsForEveryFamilyOfItsTable, TestFamilyEndCountsForTheOtherFamilyOfItsTable -->
<!-- source: test/ldp/restart-keeps-bgp-route-at-push-slot.ci -- labeled routes stay in the kernel over `request restart`, and the bit is set -->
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
