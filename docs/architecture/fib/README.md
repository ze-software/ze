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
| `(bgp-rib, selection-complete)` after a `selection-deferred` | At once |
| `selection-complete` with no `selection-deferred` before it: BGP waited for nothing there | `sweep-delay` after the start, or at once when that has passed |

The configured instances are read once, when the sweep starts, so `fib-kernel` starts after the `network-instance` plugin. The routes of a table that no configured instance has go with those of the default instance. Each instance has its own `fib-orphan` warning, so a clean sweep of one does not clear what another reported.

The AF_MPLS in-labels and the nexthop objects belong to no single instance. `sweepShared` removes them once, after the last instance: a leftover label can still carry traffic into an instance that waits, and deleting a nexthop object removes every route that uses it.

<!-- source: internal/plugins/fib/kernel/sweep_schedule.go -- sweepSchedule, newSweepSchedule, readNotes, selectionDeferred, selectionComplete, takeDue -->
<!-- source: internal/plugins/fib/kernel/fibkernel.go -- waitAndSweepStale, sweepInstance, sweepShared, orphanSubject -->
<!-- source: internal/plugins/fib/kernel/register.go -- init -->
<!-- test: internal/plugins/fib/kernel/sweep_instance_test.go -- TestSweepLeavesTheInstanceStillDeferred, TestSweepWaitsForANamedInstanceAlone, TestShortBoundFedInstanceOutlastsItsFeeder, TestInstanceThatWaitedForNothingIsSweptAtSweepDelay, TestSweepKeepsTheOrphanWarningOfEachInstance, TestLabelsAreSweptWithTheLastInstance -->
<!-- test: internal/plugins/fib/kernel/register_test.go -- TestFIBKernelStartsAfterTheNetworkInstances -->

## The routes the kernel still holds

`registry.ForwardingStateHeld` answers which of a list of routes the forwarding planes still hold. A plugin that keeps its routes when ze stops (`PreservesForwardingState`) also declares `HoldsForwardingState`, and a route counts only when every such plugin holds it. A plugin that has no answer, or fails to look, holds nothing, and the caller gets an error to report.

`fib-kernel` answers from a listing of the kernel, by table and prefix, on a socket of its own. It needs no running plugin and changes nothing. A route is held when Ze installed it and one of its next hops is live. A route can also redirect: a next hop sends the packet to be looked up again in another table. Such a route is held only when each table it names forwards the same prefix, by a route of any owner. That target does not count when it is gone, has only dead next hops, discards the packet, or is itself a redirect. The other tables are listed only when a held route has a redirect.

<!-- source: internal/component/plugin/registry/forwarding_held.go -- ForwardingStateHeld, ForwardingRoute -->
<!-- source: internal/plugins/fib/kernel/forwarding_held.go -- heldForwardingState, forwardingTargets -->
<!-- source: internal/plugins/fib/kernel/forwarding_held_linux.go -- openForwardingReader, listTableRoutes, parseTableRoute, applyNexthopObject -->
<!-- test: internal/component/plugin/registry/forwarding_held_test.go -- TestForwardingStateHeldNeedsEveryPreservingPlane -->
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
