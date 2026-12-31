# Route Install from a Forked Plugin

OSPF, IS-IS, static routes and BGP selection do not program the FIB. They insert
`locrib.Path` values into the daemon's Loc-RIB. The Loc-RIB admits and selects
them, the system RIB resolves forwarding, and fib-kernel programs the result
as `RTPROT_ZE`.
<!-- source: internal/core/rib/locrib/manager.go -- insert -->
<!-- source: internal/core/rib/locrib/entry.go -- selectBest -->
<!-- source: internal/component/sysrib/route_view_forwarding.go -- applySelectedBatch -->

In a forked plugin subprocess, `locrib.Default()` returns nil, because the
singleton lives in the engine's address space. Both installers short-circuited
every insert and remove: SPF still computed and still snapshotted its routes,
and not one route reached the kernel. This is a silent black hole, so the
forked path carries the routes over RPC instead of failing fast.

<!-- source: internal/component/plugin/server/dispatch_route.go -- route-install and route-remove RPC -->
<!-- source: internal/core/rib/routeinstall/sink.go -- forked sink, buffering and retry -->
<!-- source: pkg/plugin/rpc/types.go -- RouteInstallEntry and RouteNextHop, the wire form -->
<!-- source: test/plugin/forked-route-install.ci -- a forked install reaches show rib | best, route-remove withdraws it, an unknown protocol name is refused -->

## The wire carries a name, the engine resolves it

The RPCs are `ze-plugin-engine:route-install` and `:route-remove`, both with a
batch payload. The engine applies each entry to the real Loc-RIB of the route
table the entry names, one of `locrib.DefaultTables()`.
The selected system-RIB reader consumes admitted winners, resolves their
forwarding targets and publishes through the daemon's acknowledged output sink.
<!-- source: internal/component/plugin/server/dispatch_route.go -- applyRouteInstall -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume -->
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publish -->

A protocol ID is per-process, allocated in registration order, so it cannot
travel. The payload names the protocol and the engine looks the name up with
`redistevents.ProtocolIDOf`, then REJECTS an unknown name.

**No protocol-wide distance crosses the boundary.** The declaration seam
(`internal/core/rib/distance`) is process-global and sysrib is its only publisher,
so a forked producer never sees it. It does not need to: the engine's Loc-RIB
resolves every path's distance from the declaration when it ranks
(`resolvedDistance`), and re-ranks on a reload (`(*RIB).Reselect`), so a forked
OSPF ranks at `rib { distance { ospf 5 } }` exactly as an in-process one does.
The entry's optional `distance` field carries only a route's OWN distance, the
static `distance` leaf, which overrides the declared value for that route alone.
<!-- source: internal/core/rib/locrib/distance.go -- resolvedDistance, Reselect -->
<!-- source: internal/component/plugin/server/dispatch_route.go -- applyRouteInstall -->

**The entry carries the whole path.** Besides the gateway, `RouteInstallEntry`
carries the outgoing device, the next-hop's weight, the forwarding action
(`route-type`, the `routetype` number) and the equal-cost set (`ecmp`, one
`RouteNextHop` per member). The primary and each equal-cost member also carry
`on-link`. The engine preserves this direct-adjacency marker when it rebuilds
the path, so a forked source retains the same gateway resolution behavior.
It also carries labels, `path-mtu`, the Service SID, received AIGP with its
presence bit, and the flags that distinguish BGP and recursively resolved metric
paths. The engine therefore answers metric queries from the same metadata in
either process layout. `local-aggregate` marks a route the plugin formed by
aggregation: while it stands, the engine selects none of the other routes the
same protocol installed for the prefix, whatever their distance or metric.

**Every entry names its route table.** `table-id` is mandatory on install and on
remove: `254` is the main table, and `1000` to `1999` are the tables of network
instances. An install entry may also carry `next-hop-table-id`, the table its
next hop and every equal-cost member are looked up in. Zero or an absent field
means the route's own table. An entry that names no table, or a table no route
can name, refuses the whole batch before any store is touched or created. The
refusal names the route and says what to write.
<!-- source: internal/component/plugin/server/dispatch_route.go -- checkRouteTable, parseRouteInstall, parseRouteRemove -->
<!-- source: internal/core/networkinstance/validate.go -- ValidateRouteTable -->
<!-- test: internal/component/plugin/server/dispatch_route_table_test.go TestRouteInstallRefusesMissingTable -->
<!-- test: internal/component/plugin/server/dispatch_route_table_test.go TestRouteInstallRefusesInvalidTable -->

Register-on-demand was the first cut and is a crash vector: a forked plugin
could exhaust the global protocol registry, which panics at about 65535 names.
Rejection is safe because the engine binary registers every in-tree protocol at
package init, regardless of config and regardless of forking. A third-party
external route installer under a new protocol would need an explicit
registration mechanism, which is not built.

## A sink per installer, not a remote Loc-RIB

Each installer holds a `RouteSink`: the local Loc-RIB in process, and the RPC
sink when forked. Making `locrib.Default()` return a remote proxy was refused,
because it would change a core contract and cross the module tiers.

The sink buffers and flushes once per SPF apply, so a delta costs few RPCs, with
a bounded retry on a transient error. One request holds at most 512 routes
(`flushRoutesMax`), which keeps it below the frame limit, and a flush sends all its
installs before its removes. The last operation on a route replaces an earlier one
that was not sent, so that order never decides how a route ends. A sink names
one table in every entry it sends: `254` for a sink of `routeinstall.New`, and the
table of a network instance for a sink of `routeinstall.NewForTable`. The connected
plugin opens one sink for each instance that has a prefix, static one for each
instance that has a static route, forked `isis` one sink per named network
instance (shared between that instance's IPv4 and IPv6 SPF installers), and
forked `ospf` one sink per engine in each named network instance (`initSPFWithLocRIB`).
<!-- source: internal/plugins/ospf/spf_wiring.go -- engine.initSPFWithLocRIB -->
Every caller of `routeinstall.New` (`bgp-rib`, `ospf`, `isis`, `static`,
`connected`, `rsvp-te`, and `redistribute`) passes the plugin's own run context rather than a background
context, so stopping a forked plugin unblocks any in-flight `route-install` or
`route-remove` RPC immediately.
A persistent install or remove failure while the plugin's run context is live
closes the SDK connection. A live connection with a rejected RPC is not
sufficient for recovery: disconnect is what triggers the engine's withdrawal of
that producer's routes. Ending because the sink's own run context was canceled
is an orderly plugin stop, so `Sink.send` exits quietly without retrying or
closing the client. A flush that fails after some of its requests sends no more, and
the same disconnect withdraws the routes that did arrive.

The sink itself waits for an answer as long as the plugin runs, and the engine drops a
request without an answer when its request queue stays full. `bgp-rib` therefore bounds
the wait on its own side (`routeClient`), also for the VRFs that run no BGP. When one
`route-install` or `route-remove` gets no answer for 60 seconds, the plugin raises an
error report, closes its connection, and ends with status 1. The log holds the cause.
`bgp-rib` does not send that batch again: the engine serves each request in a goroutine
of its own, so a late first copy could undo a later change of a route. A request whose
write timed out ends the plugin in the same way, and the log says so. That write closed
the connection
([one caller's expiry](./api/ipc_protocol.md#rpc-response-either-direction)), so the error
report cannot arrive.

A request that was never sent, because other messages held the connection for its 60
seconds, ends the plugin too. The engine has no copy of it, but an engine that took no
message for so long is stuck, and the metric feed on the same connection fails after the
same time. The error report says that the routes could not be sent, and the cause in the
log names the connection.

A request that the engine refuses is repeated by the sink, three tries in all. When the
sink gives up, `bgp-rib` ends in the same way too, with status 1. The error report says that
the engine refused the routes, and the log has the cause. A connection that the engine closed, and a stop of the plugin, are no failure: there
is no report, and the status stays 0. Each report names the command that starts the plugin
again, with the name that the operator configured (`restartCommand`).

<!-- source: internal/component/sysrib/sysrib_forked_withdraw_test.go -- withdrawal on plugin disconnect -->
<!-- source: internal/core/rib/routeinstall/sink.go -- Sink.Flush, Sink.replaceLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote_client.go -- routeClient, routeClient.Close, refusalEndsPlugin -->
<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- restartCommand, raiseEngineFailure, requestNotSent -->
<!-- source: pkg/plugin/rpc/conn.go -- writeFailure -->
<!-- source: pkg/plugin/rpc/write_cancel.go -- NotSentError, finishWrite -->
<!-- source: internal/component/plugin/server/request_runtime.go -- serveRuntimeRequests -->
<!-- test: internal/core/rib/routeinstall/sink_test.go TestSinkSendsBoundedRequests, TestSinkKeepsTheLastOperationOfARoute -->
<!-- test: internal/component/bgp/plugins/rib/rib_remote_issue_test.go TestUnansweredRouteInstallEndsThePlugin, TestUnsentRouteRequestNamesTheConnection, TestRouteRequestThatWasNotSent, TestRefusedRouteRequestEndsThePlugin, TestRIBPluginExitNamesTheFailedMetricFeed -->

## One BGP event sends its routes together

The engine waits at most five seconds for a plugin to handle a delivery, and a
delivery that fails once stays failed until the plugin restarts. A request for each
prefix passes that limit with some thousand routes. So a forked `bgp-rib` holds its
installs, removes and best-change events back while it handles one event or one
reselection (`beginForkedBatch`), and sends them at the end. It also sends when 1024
wait (`forkedBatchRoutesMax`). Outside a batch a route leaves at once. All
instances share the batch, because an election can import the route into another
instance.

What reads the engine must not meet a route that is still held back:

| Reader | What holds the order |
|--------|----------------------|
| A best-change event, and its replay | The routes are sent first (`sendForked`, `sendForkedRoutes`) |
| Selected output to a peer (RFC 4271 Section 9.1.3) | `sendBatch` sends the routes before it asks for the write |
| An L3VPN announcement: a customer route to the other PEs, or an imported route to the customer's peers (RFC 4271 Section 9.1.3) | `electRoute` sends the routes of the VRF before the L3VPN controller announces the elected one |
| A next-hop question of the same event | The engine is asked again after the routes are sent, when one of them can change the answer (`unsentMattersLocked`) |
| "Family complete", "selection complete" and the note that an UPDATE is processed | The batch ends before each |
| The next owner of the routes of an instance that is removed, or that gets or loses its `bgp` block | The old owner withdraws them before it returns, also when another batch is open (`withdrawAllInstalledLocRIB`, `teardownNonBGPVRF`). Each owner has a sink of its own, and nothing orders two sinks |

A next hop that one route decides, with no further next hop to follow, has the same
answer for every prefix that does not cover it. `bgp-rib` asks for it once
(`sharedDistanceLocked`). A next hop that resolves through another next hop is still
asked for once for each prefix, because the answer does not name the routes it
followed. While a route of the batch waits, it is also asked for twice, and the routes
leave one by one. Every next hop behind a static route with a gateway is of this kind.

What can still pass the limit:

- a long table behind next hops that resolve through another next hop
- many small UPDATEs in one delivery, because each UPDATE is a batch of its own
- an L3VPN export, or the announcement of imported routes to the customer's peers: one
  install request and one announcement for each prefix, and one withdrawal for each
  prefix when the session it came from ends

A command that elects many routes is a batch, and answers when it is sent. A command
that elects one route, such as `request bgp rib inject`, is not. While the batch of
another goroutine is open, such a command can answer before its install left. The
install then leaves with that batch.
<!-- source: internal/component/bgp/plugins/rib/rib_remote_batch.go -- forkedBatches, beginForkedBatch, publishElected, sendForked, holdForkedRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- sharedDistanceLocked, unsentMattersLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- electRoute -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go -- teardownNonBGPVRF -->
<!-- test: internal/component/bgp/plugins/rib/rib_remote_batch_test.go TestForkedUpdateInstallsItsRoutesTogether, TestForkedDeferredFamilyInstallsItsRoutesTogether, TestForkedBatchKeepsTheLastOperationOfAPrefix, TestForkedBestChangeFollowsItsInstall, TestForkedNextHopLookupSeesTheRoutesOfItsBatch -->
<!-- test: internal/component/bgp/plugins/rib/rib_remote_l3vpn_test.go TestForkedL3VPNAnnouncesAfterItsInstall, TestForkedVRFKeepsItsImportsWhenItStartsBGP -->
<!-- test: internal/component/bgp/plugins/rib/rib_remote_purge_test.go TestForkedStaleRemovalLeavesTogether, TestForkedRouteChangeForgetsTheNextHopsItCovers -->

## Disconnect withdraws, and that conflicts with graceful restart

The engine tracks the routes each plugin installed, by table, and withdraws them
in `cleanupProcess`, so a crashed forked plugin leaves no stale kernel route.

A route has one owner. When two plugins install the same table, prefix, protocol
and instance, the second path replaces the first, and the last installer owns the
route. The disconnect of the first plugin then leaves it in place. A plugin
withdraws only the routes it owns: `route-remove` skips any other entry, and the
count it answers holds the withdrawn routes alone. When the last installer
withdraws the route or disconnects, the first plugin's route does not come back:
that plugin must install it again.

The engine does not track an in-process producer. A plugin that installs over
such a path takes it over. In the other order, where the in-process producer
installs over a plugin's route, the plugin still counts as the owner, so its
withdrawal or disconnect removes the producer's route.
<!-- source: internal/component/plugin/server/dispatch_route.go -- recordInstalled, unrecordInstalled, removePluginRoutes, withdrawPluginRoutes -->
<!-- test: internal/component/plugin/server/dispatch_route_table_test.go TestDisconnectLeavesTheLastInstallersRoute -->
<!-- test: internal/component/plugin/server/dispatch_route_table_test.go TestRouteRemoveLeavesAnotherPluginsRoute -->

Forked graceful restart route retention is therefore NOT supported. A GR
restart is a subprocess disconnect, and the engine-side withdrawal cannot see
the plugin's GR suppress state. Resolving it needs a retain-across-restart
signal from the plugin to the engine.

Ordering makes the withdrawal safe against an in-flight install:
`handleSingleProcessCommandsRPC` registers `defer cleanupProcess` before
`defer wg.Wait()`, and LIFO runs the wait first, draining installs before the
withdrawal.

## Scope

The route-install transport is used by forked installers. In-process plugins
hold a non-nil Loc-RIB and use it directly; the registered RPC also supports
Direct dispatch. All seven route-installing plugins (`bgp-rib`, `ospf`, `isis`,
`static`, `connected`, `rsvp-te`, and `redistribute`, for the routes one instance imports
from another) install a `routeinstall.Sink` bound to their plugin run context when
`locrib.Default()` is nil.
<!-- source: internal/plugins/redistribute/instance_import.go -- leakManager -->

Static validates and retains its initial route set during configuration, then
applies it from `OnRoutingActivate`, after its BFD setup and all startup
subscriptions. It never flushes route-install during configure: those runtime
operations retain their readiness guard. Later configure deliveries and config
transactions apply immediately through the same route manager.
<!-- source: internal/plugins/static/register.go -- registerStaticCallbacks -->

The BGP RIB also reads the engine's `ze-plugin-engine:route-metrics` RPC,
passing mandatory `table-id` (`254` for the main table, or `1000..1999` for a
network instance table). Each reply contains the routing revision for that
table's Loc-RIB (`locrib.DefaultTables().Table(tableID)`) and resolved next-hop
distances, including received AIGP along recursive BGP paths. A missing AIGP is
reported separately from unresolved reachability. Both on-demand lookups
(`RIBManager.igpDistance` and `remoteRIB.prospectiveDistance`) derive their
five-second timeout from the plugin's run context so stopping a forked `bgp-rib`
cancels unanswered lookups promptly. When the routing revision changed, a
one-second revision poll clears the cached distances and reruns selection without
another BGP UPDATE. After a failed lookup it reruns selection alone. The feed is
mandatory in a forked RIB: startup refuses an unavailable RPC, and a live poll that
the engine refuses, or whose write fails, closes the plugin connection so
engine-side disconnect cleanup removes its routes. So does an engine that answered no
poll in time for 60 seconds. The plugin then exits with status 1 and logs the cause. One late
answer, or one poll that was never sent because other messages held the connection, is not
such a failure: the plugin keeps its connection, its routes and its cached distances, and
polls again
([Route Selection](route-selection.md#phase-2-best-path-selection-rfc-4271-section-912)).
Each query resolves strictly within its requested `table-id`: absent or
out-of-range `table-id` values and any prospective entry naming another table
(for the route or for its next hop) are refused fail-closed, and a VRF-pinned
external endpoint is restricted to its pinned instance's table.

`ze-plugin-engine:inject-wire-route` likewise requires a mandatory `table-id`
(`254` or `1000..1999`) so forked and external injectors name the exact target
table, and VRF-pinned external endpoints are refused if they target any table
other than their pinned network instance's table. `route-install` and
`route-remove` hold a pinned endpoint to the same table, for a route and for its
next hop, and refuse the whole batch.
<!-- source: internal/component/plugin/server/dispatch_route.go -- checkPinnedRouteTables -->
<!-- test: internal/component/plugin/server/vrf_pinned_endpoint_confinement_test.go TestVRFPinnedEndpointRouteTables -->

<!-- source: internal/component/bgp/plugins/rib/rib_remote.go -- metric feed and selected-route sink -->
<!-- source: internal/component/plugin/server/dispatch_route_metrics.go -- registered metric RPC -->
<!-- source: internal/component/plugin/server/dispatch_registry.go -- opInjectWireRoute -->

A kernel route needs an on-link next hop, so the kernel-level test adds a dummy
interface before it asserts that fib-kernel accepted the route.

## Data-plane writer boundaries and direct-write exceptions

- **Ze owns only what it marked:** Ze owns kernel routes by `rtm_protocol`
  (`internal/core/rtproto`, `FIBKernel` 250, `Static` 251), nft tables by the
  `ze_` name prefix (`docs/architecture/firewall/table-ownership-and-shutdown-flush.md`),
  and the tc qdisc it replaced (`docs/architecture/traffic/tc-original-qdisc-restore.md`).
- **One FIB writer per data plane, and `fib-dummy` mutual exclusion:** A FIB
  plugin declares `ProgramsFIB` and the `DataPlane` it programs (`kernel`,
  `vpp`), and `registry.Register` refuses a second claim on the same plane.
  `fib-dummy` declares `ProgramsFIB` and `NoDataPlaneChoice` with an empty
  `DataPlane` to hold selected routes in memory and program no data plane;
  `evaluateNoPlaneFIBChoice` refuses it alongside any other `ProgramsFIB`
  plugin in the same configuration.
- **Direct kernel route exceptions:** Routing protocols never write kernel
  routes directly. Only two narrow exceptions bypass the Loc-RIB/sysrib path:
  static routes in a named routing table (`docs/architecture/static-routes.md`),
  and the IKE engine's tunnel-source guard, which installs per-interface tables
  `3000`–`3999` (`iprule.IPsecSourceGuardTables`, `rtproto.IPsecSourceGuard`)
  and matching `ip rule` entries via `internal/core/iprule` to steer traffic
  originated from a tunnel address rather than forwarded routes
  (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`).
<!-- source: internal/component/config/dataplane_verdict.go -- evaluateNoPlaneFIBChoice -->
<!-- source: internal/core/iprule/iprule.go -- IPsecSourceGuardTables -->
<!-- source: internal/core/rtproto/rtproto.go -- IPsecSourceGuard -->

## Daemon operations for the system RIB

The selected forwarding group includes admitted equal-cost paths across protocol
sources. Each member keeps its own labels, Service SID and registered owner.
That ownership remains distinct when the member names the primary's address and
device, because its labels and FIB permission can differ.
An optional member `protocol` names an owner different from the primary;
omission means the primary's protocol owns the member. FIB withholding filters
that ownership before target deduplication, so a withheld duplicate cannot erase
a permitted source's path. The daemon owns this membership and its change
notifications; both placements consume the same result.
<!-- source: internal/core/rib/locrib/forwarding_members.go -- ForwardingMembers -->
<!-- source: internal/component/sysrib/route_view_path.go -- routeViewCopyEntry -->
<!-- source: internal/component/sysrib/ecmp.go -- siblingProtocol, ecmpGroup -->

The system RIB owns `ze-sysrib:route-view-distances` and
`ze-sysrib:route-view-candidates`. Both use the selected view's authenticated
process generation and session token. Distance application is allowed during
configuration; candidate reads wait for runtime. Shared dispatch discovers the
owner's registrations without holding a system-RIB method list.
<!-- source: internal/component/sysrib/register_route_view_policy.go -- routeViewCandidatesHandler, routeViewDistancesHandler -->

A distance request supplies the complete table resolved from `rib/distance`,
including schema defaults. The daemon validates every name and value before
publishing the immutable declaration and reselecting its Loc-RIB. Connected
distance zero is valid, and per-route overrides retain their existing meaning.
The ordered operation identity makes a retry return its original acknowledgement
without reselecting again. A failed apply restores the previous declaration and
reselects before returning the error, including when that declaration came from
an earlier system-RIB process generation.
<!-- source: internal/component/sysrib/route_view_distances.go -- applyDistances, routeViewDistanceTable, distanceBarrier -->
<!-- test: internal/component/sysrib/route_view_distances_test.go TestRouteViewDistanceApplyRollback -->
<!-- test: internal/component/sysrib/route_view_distances_test.go TestRouteViewDistanceRetryDoesNotReselect -->
<!-- test: internal/component/sysrib/route_view_distances_test.go TestRouteViewDistanceFailureRestoresDeclaration -->

A valid distance change may move more routes than the selected feed can retain.
It still applies: the daemon fences the old output and acknowledges an explicit
reset marker after reselection. The consumer must reopen and complete its
selected snapshot before publishing again. Cancellation detected during
application or a failed output withdrawal remains an apply failure and restores
the previous declaration.
<!-- test: internal/component/sysrib/route_view_distances_test.go TestRouteViewDistanceOverflowAcknowledgesReset -->
<!-- test: internal/component/sysrib/route_view_distances_test.go TestRouteViewDistanceCancellationRestoresDeclaration -->

Candidate reads capture the existing renderer's owned values from the daemon's
Loc-RIB, then encode them after releasing the RIB's shard locks. Each scan has
its own immutable snapshot and cursor, independent of the selected revision, so
a fresh scan sees hidden-only edits. Pages preserve whole prefixes and obey
both the 4096-prefix limit and the complete reply-frame budget. A prefix may
have more than 4096 paths when its complete entry fits that budget. One scan
remains pinned per session; completion, close, disconnect or the two-minute
lifetime releases its retained rows. The existing session worker performs idle
expiry, and page admission also checks the deadline.
<!-- source: internal/component/sysrib/route_view_candidates.go -- readCandidates, scanCandidates, page, expireCandidates, releaseCandidates -->
<!-- test: internal/component/sysrib/route_view_candidates_test.go TestRouteViewHiddenCandidatesStayFresh -->
<!-- test: internal/component/sysrib/route_view_candidates_test.go TestRouteViewCandidatePrefix4097Paths -->
<!-- test: internal/component/sysrib/route_view_candidates_test.go TestRouteViewCandidateCompleteFrameBudget -->
<!-- test: internal/component/sysrib/route_view_candidates_test.go TestRouteViewCandidateExpiration -->

These daemon-side handler tests establish the adapter behavior. Startup,
command and kernel parity for an external system RIB remain separate
integration requirements.

The consumer constructor opens its authenticated view and waits for the complete
distance declaration to be acknowledged by the daemon. Internal placement
requests the local-authority reader and requires a readable daemon Loc-RIB;
external placement uses the selected feed. The constructor retains owned
configuration values for display and forwarding permissions, and never writes
an external process's disconnected distance seam. A configure refusal leaves
lease cleanup to the stopped generation, because Close is a runtime operation.
The runtime worker starts without waiting for runtime admission, because the
SDK enters its callback loop only after the started callback returns. Its owner
cancels and joins the worker before closing the lease and SDK connection.
<!-- source: internal/component/sysrib/route_view_client.go -- openRouteViewClient, routeViewClientDistances -->
<!-- source: internal/component/sysrib/route_view_worker.go -- Start, run -->

Runtime configuration serializes with selected reads and commands. It has two
minutes to apply and acknowledge the complete declaration, selected frontier
and final forwarding permissions. A failed attempt receives an independent
two-minute restoration interval tied to worker shutdown. Restoration closes the
uncertain lease and reconstructs the previous configuration in a fresh session;
failed restoration reports that the running configuration was lost and closes
the SDK. Caller cancellation does not abandon the restoration verdict.
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- applyConfiguration, perform, configure, reopen -->

Selected Reset also reconstructs a fresh session and complete current snapshot.
An in-progress configuration supplies its desired declaration to that new
session. Pre-reset forwarding caches and pending output are discarded because
the daemon already withdrew the fenced lease's ledger. Normal stopped-transport
cleanup belongs to the daemon's process cleanup; a live output-withdrawal
refusal remains an error, and the consumer retains fatal worker failures for
the plugin owner's exit status. Concurrent shutdown suppresses only cancellation
or a stopped transport; it preserves a live publication refusal.
<!-- source: internal/component/sysrib/route_view_worker_operations.go -- reopen, reopenOnce -->
<!-- source: internal/component/sysrib/route_view_client.go -- Close, Failure -->

If a valid selected reply crosses a lease fence before its output is published,
the external worker can recover without a process restart. It first requires
an explicit read Reset on that exact lease, with `rejected-publication` proving
the same fully validated operation was refused before emission. It then uses
the ordinary close and reconstruction path. Delivery errors and malformed,
foreign or replacement refusals remain fatal. A broadcast replay interrupted
by this proven reset stays queued until current authority answers it.
<!-- source: internal/component/sysrib/route_view_worker_output.go -- publicationReset -->
<!-- source: internal/component/sysrib/route_view_output.go -- provePublicationReset -->
<!-- source: internal/component/sysrib/route_view_worker.go -- consume, replay -->
