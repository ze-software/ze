# Route Reflection

Ze can operate as a route server (RFC 7947) or route reflector, forwarding received routes to other peers. The `bgp-rs` plugin handles route forwarding with zero-copy wire optimization when peers share the same encoding context.
<!-- source: internal/component/bgp/plugins/rs/register.go -- bgp-rs registration, RFC 7947 -->

## Configuration

```ze
bgp {
    router-id 10.0.0.254;
    filter {
        import { final accept; }
        export { final accept; }
    }
    peer client-a {
        connection {
            remote { ip 10.0.0.1; }
            local { ip 10.0.0.254; }
        }
        session {
            asn { local 65000; remote 65001; }
            rs-client true;
            family { ipv4/unicast { prefix { maximum 1000; } } }
        }
    }

    peer client-b {
        connection {
            remote { ip 10.0.0.2; }
            local { ip 10.0.0.254; }
        }
        session {
            asn { local 65000; remote 65002; }
            rs-client true;
            family { ipv4/unicast { prefix { maximum 1000; } } }
        }
    }
}
```

`rs-client true` makes a peer a route-server client. `bgp-rs` forwards between
those peers alone: a peer without the leaf is an ordinary BGP peer, and
`bgp-rib` advertises to it ([below](#without-route-reflection)).
<!-- source: internal/component/bgp/plugins/rs/register.go -- ClaimSessionScope -->

Both clients are external peers. RFC 8212 rejects every route in a direction
that has no explicit policy, and a route server is not exempt. The `filter`
block applies to both clients and permits all routes in both directions. Add
your own filters before you accept real members.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

### A Route Server Without Per-Peer Entries

An IXP route server can accept its members from a dynamic peer group instead of a `peer` block for each one. The group opens its own listening socket, so a configuration that names no static peer still accepts members.

```ze
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 701 3356 ];
    }
    statement reject-asn-NO-TRANSIT {
        rule allow-clean {
            when { reject-asn NO-TRANSIT; }
            action continue;
        }
        default deny;
    }
}

bgp {
    group ix {
        connection {
            remote {
                ip dynamic
                connect false
                range 198.51.100.0/24
                max-peers 500
            }
            local {
                ip 198.51.100.1
                accept true
            }
        }
        session {
            asn {
                local 64500
            }
            router-id 198.51.100.1
            rs-client true
            family {
                ipv4/unicast {
                    prefix {
                        maximum 200000
                    }
                }
            }
        }
        role {
            import rs
        }
        filter {
            import {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
            export {
                filters [ reject-asn-NO-TRANSIT ];
                final accept;
            }
        }
    }
}
```

The `role { import rs }` leaf inserts the RFC 7454 Section 9 upstream check, `bgp-role:upstream-asn`, on each member's import chain: a route whose AS path carries one of your transit providers' ASNs is rejected, with no filter for you to write. The check is not required. To run a session without it, name the member with the `inactive:` prefix. The chain records the decision, and the check never executes:

```ze-filter
filter {
    import {
        filters [ inactive:bgp-role:upstream-asn ];
        final accept;
    }
}
```

The prefix goes on the member, inside the brackets. Keep the `final accept;` decision when the member is inactive. See
[config deactivation](../config-deactivate/index.md) for both forms, and [BGP role](../bgp-role/index.md) for the derived provider set.
<!-- source: internal/component/bgp/plugins/role/upstream.go -- upstreamInsertions -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

A member inherits the group's whole settings, its `bus` block overrides and its per-peer plugin config included. A single peer whose address is inside the range is refused: leave its address out of the range to give it its own settings. See [BGP peering](../bgp-peering/index.md) for that rule, the group leaves and the reload rules.
<!-- source: internal/component/config/bgp_peer_in_range.go -- BGPPeersInRanges, RefuseBGPPeersInRanges -->

## How It Works

### Forwarding and Destination Election

Receive validation and each destination's export policy apply before a route can
reach a client. At a destination without ADD-PATH, a competing source is deferred
to `bgp-rib` election when that recovery owner receives the source's UPDATEs.
The first eligible route and an uncontested owner's re-announcement can be sent
directly; ADD-PATH destinations retain distinct paths.

All forwarding paths share the destination session's final writer ownership
check. For each native route and outgoing ADD-PATH identifier, the writer
remembers the source peer and received path that last advertised it. A received
withdrawal removes only that owner's route; an unknown withdrawal or a withdrawal
from another source cannot erase a replacement or a locally originated route.
Competing announcements are therefore not an unconditional latest-wins contract.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- oweAnnouncement, adjOutContests -->

With `bgp-rib` loaded, a destination without ADD-PATH holds the route the
`bgp-rib` election picks, on an announcement as on a withdrawal: the first route
of a prefix is written as it arrives, and when another source announces a prefix
the destination already holds, the announcement is decided by that election
rather than written as the newest arrival. Explicit-final policy validation is a
separate check and does not decide which route the election picks.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- oweAnnouncement -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryWorker -->


When the owner withdraws its route, or `bgp-rib` removes it, and `bgp-rib` is
loaded, a destination without ADD-PATH is not sent the bare withdrawal. The
`bgp-rib` election decides instead: the destination receives the best remaining
route from another source, or the withdrawal when none remains. So when B
announces a prefix, then A announces it, then A withdraws it, the client keeps
B's route. When
`bgp-rib` is not loaded, the withdrawal is sent as before and a warning names the
missing plugin.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryWorker -->

A policy-generated withdrawal is sent only to a client that was advertised the
route: a client that never received it is sent nothing, because only a
previously advertised route can be withdrawn (RFC 4271 Section 3.1). A received
withdrawal follows the same rule, and is sent only where its source still owns
the client's route. A buffered batch uses its ordered pending ownership,
so A, B, A-withdraw preserves B before the batch flushes. A write or flush failure
invalidates that ownership and closes only the failed destination session.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody, flushWrites -->

When receive validation is enabled, pending and rejected paths are withheld on both the cached forwarding path and the reactor fast path. An UPDATE containing paths with different verdicts forwards only its eligible NLRIs. A later validation change withdraws an advertised path that has become ineligible; recovery replays the retained route with its received attributes, without waiting for another UPDATE. ADD-PATH withdrawals keep the identifier used for the advertisement.
<!-- source: internal/component/bgp/plugins/rs/server_validation.go -- validationChanged, processValidation -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateCore, forwardValidationWire -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS validation fallback -->

The route reflector also reconciles retained unicast paths on validation
changes. It coalesces notifications before requesting replay, so a receive-store
callback never waits for an RPC into that same store. Replayed routes pass the
reactor's ordinary reflection rules and egress policy. A route that becomes invalid is
withdrawn from each client that was sent it. Each client gets its changes
independently, so a client that is slow, or still replays, delays no other. The
reflector tries a change that failed again after a pause of 1 to 30 seconds, until the
client has it or its session ends.
<!-- source: internal/component/bgp/plugins/rr/validation.go -- validationChanged, relayValidationChange -->
<!-- source: internal/component/bgp/plugins/rr/validation_lane.go -- runValidationLane -->

For IPv4 and IPv6 unicast from a source that negotiated ADD-PATH, the route
server and reflector track each path by prefix and Path Identifier, so a
withdrawal of one path leaves the source's other paths of that prefix to be
withdrawn when the source leaves. That departure withdrawal names the native
NLRI with the source's identifier. The route server and the reflector both hand
it to the engine as a recovery, which withdraws each destination's own copy
under the identifier that destination was sent. Toward a destination that
negotiated ADD-PATH send, that is ze's own identifier, not the source's
(RFC 7911 Section 2). The reflector's VPN and labeled departures go out the
same way.
<!-- source: internal/component/bgp/plugins/rr/withdrawal.go -- updateWithdrawalMapWire -->
<!-- source: internal/component/bgp/plugins/rr/stored_membership.go -- nativeInventory, applyInventoryLocked -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- sendPeerDown, recoverRouteSel -->
<!-- source: test/plugin/addpath-departure-rr-addpath-receiver.ci -- unicast departure under ze's identifiers -->
<!-- source: test/plugin/addpath-departure-rr-addpath-receiver-vpn.ci -- VPNv4 departure under ze's identifiers -->
<!-- source: internal/component/bgp/plugins/rs/server_inventory.go -- appendUnicastRecords, recordKey -->

For VPNv4 and VPNv6, a received withdrawal removes only the route with the
matching RD, prefix and negotiated Path Identifier. The Compatibility field
does not affect the match. In the route server and the reflector, a source-peer departure
reconciles the remaining inventory through the selecting RIB. On a destination without ADD-PATH, an
eligible surviving best route replaces the departed source with its own
attributes; a route without a usable replacement is withdrawn. A candidate
reflection may not send to that destination, a non-client's route toward a
non-client (RFC 4456 Section 6), is stepped past for the next in election
order. ADD-PATH
destinations keep surviving source paths and withdraw only the departed source's
advertised identifiers, including zero. Native VPN identity is preserved.
A departure is decided by the same `bgp-rib` election as an owner withdrawal.
Ze keeps each withdrawal, or its replacement, as owed until the client gets it or its
session ends. A client that still loads its first table gets it when that table is
complete, and delays nobody. A client that reads slowly gets it when it can, and delays
the withdrawals toward the clients after it by a few seconds. If the RIB
cannot establish truthful sent ownership, the affected destination session is
reset rather than left with routes that should have been withdrawn. Recovery
does not reset a destination that has already reconnected. A destination whose
session ended before the departure reached it is owed nothing: the engine
refuses the request as bound to a retired session, nothing was sent, and what
that session had been advertised ended with it. The route server and the
reflector both settle that refusal, and the departure still goes to every other
destination.
<!-- source: internal/component/bgp/plugins/rr/rr.go -- sendDepartureBatch -->
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- sendDepartureTo -->
<!-- test: internal/component/bgp/plugins/rr/retired_target_settlement_test.go TestDepartureToRetiredTargetOwesNothing -->
<!-- test: internal/component/bgp/reactor/departure_slow_client_test.go TestDepartureDoesNotWaitForTheFence, TestDepartureDoesNotWaitForASlowClient -->
<!-- source: internal/component/bgp/plugins/rs/server_inventory.go -- appendOpaqueRecords, recordKey -->
<!-- source: internal/component/bgp/plugins/rr/withdrawal.go -- walkVPNNLRIs -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- handleStateDown -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryRoutes, recoverySentNLRI -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- recoverNLRIBatch, oweDeparture, queueRecoveryOutcome -->
<!-- source: test/plugin/addpath-departure-rr-replacement.ci -- the surviving route replaces the departed best -->
<!-- source: test/plugin/addpath-departure-rr-nonclient-skip.ci -- a non-client candidate is stepped past toward a non-client -->

A departure decides a prefix at a client only where the departed source owns
the route the client holds. When A and B both send a prefix and the client
holds B's route, A leaving writes nothing to that client for it. When the
client holds A's route, it is sent the best remaining route, or the withdrawal
when none remains. A labeled or VPN route that carried a stack of several labels
is withdrawn with the single Compatibility field 0x800000 in place of the stack
(RFC 8277 Section 2.4), so the client matches the route it holds.

The reflector honours Graceful Restart the way the route server does. When
`bgp-gr` retains a departed source's address family, the reflector leaves that
family's routes in place: clients keep them through the restart, because RFC
4724 Section 4.2 says the router "MUST NOT differentiate between stale and other
routing information during forwarding". They leave when `bgp-rib` purges them,
at the restart-time expiry, at the source's End-of-RIB, or on `release-routes`,
and that purge is decided like an owner withdrawal: the client receives the best
remaining route, or the withdrawal when none remains. A family the source did not
retain departs at once, as above.
<!-- source: internal/component/bgp/plugins/rr/rr.go -- handleStateDown, sendPeerDown, nlriDelCmd -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- oweDeparture, departureOweFraming -->
<!-- source: internal/component/bgp/reactor/rr_withdrawal_replacement_test.go -- TestRRDepartureRecoversThroughOwedSet, TestRRDepartureHonoursRetention, TestRRGRPurgeRecoversSurvivor -->

When Long-Lived Graceful Restart (LLGR) follows the restart time, a client of the
route server or the reflector that did not advertise LLGR loses the stale routes
at the start of the long-lived period. An internal client keeps them, as a last
resort, when it has `session { advertise-llgr-stale enable; }`. See
[Stale routes toward a neighbor without LLGR](../graceful-restart/index.md#stale-routes-toward-a-neighbor-without-llgr).

When the reflector itself restarts and forwards no traffic, its peers keep its routes
only if you name the address families under `forwarding-state-always`. See
[Always claim preserved forwarding](../graceful-restart/index.md#always-claim-preserved-forwarding).
<!-- source: internal/component/bgp/plugins/gr/gr_egress.go -- LLGREgressFilter -->
<!-- source: test/plugin/llgr-advertise-stale-reload-rr.ci -- a bgp-rr client with and without the setting -->

The VPN daemon fixtures wait for the owning server or reflector to report both
peers UP before releasing the source's first route. They then fence each marker
on the destination's sent UPDATE count; the receiving peer checks the actual
VPN bytes, not those counters. A test can also hold back another source until
the destination is up (`release <peer address>`: the fixture sends that peer a
trigger route, and its script announces on receipt), and make the first source
wait until bgp-rib holds a route from a named peer (`held <peer address>`).
<!-- source: internal/test/fixture/register_vpn_withdrawal.go -- vpnWithdrawalInventory, vpnWithdrawalWaitSent, vpnWithdrawalPeerArgs -->

The reflector forwards each received UPDATE through `UpdateRoute` with the
`cached <id>` command. The engine adds `send bgp <selector>` and dispatches
the registered cache command. Inventory-only tests do not exercise this
dispatch boundary; the VPN peer exchanges check both forwarding and withdrawal.
<!-- source: internal/component/bgp/plugins/rr/rr.go -- forwardUpdate -->
<!-- source: internal/component/plugin/server/dispatch_registry.go -- opUpdateRoute -->
<!-- source: internal/component/bgp/plugins/cmd/cache/yang/ze-cli-cache-cmd.yang -- send bgp cached -->
<!-- source: test/plugin/vpn-withdrawal-inventory-rr-ipv4.ci -- complete VPNv4 MP attributes -->
<!-- source: test/plugin/vpn-withdrawal-inventory-rr-ipv6.ci -- complete VPNv6 MP attributes -->

### Zero-Copy Forwarding

When two peers negotiate identical capabilities (same ADD-PATH mode, same ASN format, same extended message support), they share the same encoding context. If no destination-specific rewrite is needed, their routes are forwarded as raw wire bytes without decoding attribute values, rebuilding the UPDATE, or allocating a new payload.

For a session configured as a route-server client, received optional attributes
are retained for transparent redistribution, including unknown transitive and
unknown non-transitive attributes. The route server does not add a Partial bit
to an unknown transitive attribute on client redistribution. Ordinary sessions
still mark unknown transitive attributes Partial and discard unknown
non-transitive attributes. Forwarding from a route-server client to an ordinary
peer applies those ordinary rules to a separate outgoing copy; it never changes
the bytes shared with other route-server clients. Explicit operator policy may
modify route-server attributes; malformed attributes still follow their
error-handling rules.
<!-- source: internal/component/bgp/reactor/session_validation.go -- publishBase -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- forwardWire, buildFwdBody -->

### Original source workers

Route-server source work is ordered by the original peer owner and captured
physical connection. An address is display and explicit-selector data: two
owners at one address, and an old connection beside its successor, have separate
queues, batches and pressure state. An original transport DOWN joins only its
captured worker; an actual terminal peer removal joins all current workers of
that original owner. It leaves every other owner alone.
<!-- source: internal/component/bgp/plugins/rs/worker.go -- workerKey, newWorkerKey, PeerDown, endOwner -->

A source-policy receipt joins every physical worker already admitted for its
captured original owner. The pool takes that bounded snapshot and enqueues its
markers under the same lock, then waits without a route-server lock. An idle
worker cannot disappear between capture and enqueue and cause a new lane to be
created from an old key. Each handler flushes its batch before acknowledging its
marker. Another owner's held work does not delay that receipt. Physical DOWN,
terminal removal and plugin stop share each worker's stop signal; concurrent
retirement closes its queue once and all callers join its actual handler.
Captured worker references stay registered until their handler and close callback
finish, including when terminal removal overlaps plugin stop. The channel closes
only after its overflow producer is joined; an empty queue alone is not completion.
Both close exits complete the last handled forward batch before the close callback
and retirement acknowledgment. A batch already flushed earns no repeated callback.
An idle callback that meets a physical retirement takes the same close path.
A later repeated join cannot remove a replacement or clear its pressure state.
<!-- source: internal/component/bgp/plugins/rs/worker.go -- settleOwner, dispatchLocked, captureRetirementLocked, finishRetirement, runWorker, Stop -->

### Forwarding and Congestion

Each destination peer has a dedicated forwarding worker (long-lived goroutine with a buffered channel). When a destination peer is slower than the update rate:

1. The channel buffer absorbs short bursts (default capacity: 64 items)
2. If the channel is full, items go into a per-worker overflow buffer
3. The worker fires a congestion event (visible in logs and Prometheus metrics)
4. When the peer catches up and the channel drains below 25%, congestion clears

Overflow uses a two-tier pool: per-peer pools (64 slots) absorb steady-state traffic, and a shared MixedBufMux overflow pool (auto-sized from peer prefix maximums, overridable via `ze.fwd.pool.size` byte budget) bounds overflow memory. When the overflow pool is exhausted, items proceed without a pool handle and a warning is logged. Routes are never dropped -- missing a route update is worse than using extra memory. Prometheus metrics expose per-destination overflow depth (`ze_bgp_overflow_items`), per-source overflow ratio (`ze_bgp_overflow_ratio`), and global pool utilization (`ze_bgp_pool_used_ratio`).
<!-- source: internal/component/bgp/reactor/forward_pool.go -- per-destination forward workers, overflow pool -->
<!-- source: internal/component/bgp/reactor/reactor_metrics.go -- overflow Prometheus metrics -->

### Convergent Replay

When a peer reconnects, the route server replays eligible stored routes from other peers (import-filtered pre-policy entries retained for `rs-client true` peers under RFC 7947 Section 2.1 are skipped by `walkReplayRoutesLocked`, `replayPathCommand`, and `routeEligible`, so denied routes are never selected or re-advertised):
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- walkReplayRoutesLocked -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go -- replayPathCommand -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- routeEligible -->

1. Full snapshot replay of non-FlowSpec routes from adj-rib-in
2. Delta loop catches those routes received during replay
3. Authorized FlowSpec paths replay from the mandatory selecting RIB
4. The route server reports the replay as complete, and the End-of-RIB follows

FlowSpec has one snapshot source: ordinary adj-rib-in store replay excludes
those families. Both the route server and reflector replay current authorized rules
from `bgp-rib` before End-of-RIB even when optional-store replay fails. The
route server preserves its received-generation cut, and both roles check the
destination's reconnect generation. Reconstructed routes still pass ordinary
authorization, reflection and export policy.
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- replayForPeer -->

The role process admits a peer-up replay before starting its lifecycle
goroutine. The lifecycle covers stored-route reads, relays, the FlowSpec
phase and the final readiness report. A reconnect can replace the
peer's current replay gate, and the older lifecycle stays registered until it
ends; completed replays leave no history. Stopping the role seals admission,
cancels those lifecycles and joins them before closing the engine connection.

Before stale routes are removed, the reflector waits for the routes it already
handed to the engine, not for the replays that still run. A replay that goes on
afterwards leaves the removed routes out. So a client whose replay is slow does not
keep the stale routes at the other clients.
<!-- source: internal/component/bgp/plugins/rr/source_cleanup.go -- settleEvents -->
<!-- source: internal/component/bgp/plugins/rr/stored_admission.go -- enrollStoredRoutes -->
<!-- source: internal/component/bgp/plugins/rs/replay_lifecycle.go -- replayLifetimes -->
<!-- source: internal/component/bgp/plugins/rr/replay_lifecycle.go -- replayLifetimes -->


The route server splits the UPDATEs for a peer that comes up at a message-id
cut. The replay delivers every UPDATE at or below the cut, and the live forward
delivers every UPDATE above it. The two rails are separate calls into the
engine, the replay a relay of stored routes and the live forward a forward of
cached UPDATEs, so the engine orders them for that peer alone. While a process that
reports the peer's initial update (the route server, the route reflector) has not
yet reported it done, the engine holds the peer's live forwards and validation
changes in the peer's forward queue. The replayed routes pass. After the report the
held changes go out in the order they arrived, and the End-of-RIB goes behind them
([what the marker follows](https://github.com/ze-software/ze/blob/main/docs/architecture/behavior/peer-lifecycle.md#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
A live withdrawal can then never arrive before a replayed announcement
of the same prefix, and the first route the source announced arrives first.

Other peers are not held. A live UPDATE goes to every other destination at
once, whatever replay is running. The held changes wait in the peer's forward
overflow queue, so the congestion controls of that queue apply to them: overflow
denial, then teardown of the peer, never a silent drop (see
[the replay fence](https://github.com/ze-software/ze/blob/main/docs/architecture/forward-congestion-pool.md#the-replay-fence)).

A peer-down withdrawal leaves the route server by selector, on the announce
rail. For a peer whose replay is still running, the engine puts it in the same
forward queue as the held live changes, so the replay passes it and it reaches
the peer after the replayed routes. A replay read before the receive store
processed the peer-down can still carry the route, and the withdrawal that
follows it removes it.
<!-- source: internal/component/bgp/reactor/peer.go -- forwardOrderHold, initialUpdateOwed, withdrawBehindForwards -->
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes, queueInitialMarkers -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleStateUp, endReplay -->
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- flushBatch -->
<!-- source: internal/component/bgp/plugins/rs/server_validation.go -- replayFlowSpecs -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- replayForPeer -->
<!-- source: internal/component/bgp/plugins/rr/validation.go -- replayFlowSpecs -->

The reflector first checks that the receive store has applied the UPDATEs
it already processed from each live source that can feed the new peer. Each
check names the original peer and physical connection. A different source
or a replacement session cannot satisfy it. If a configured store still
owes this progress, the replay keeps its readiness report pending.
<!-- source: internal/component/bgp/plugins/rr/replay_sources.go -- captureReplaySources, waitReplaySources -->

The reflector completes its readiness report when no receive store runs, after
the independent mandatory FlowSpec replay and its required output. When a read of
a running store fails, the client gets its FlowSpec rules, but no End-of-RIB from the
reflector and no readiness report, because it misses stored routes. Earlier successful
pages have already joined their output. After a page that could not be read, only a new
session of the client starts another replay. After a failed eligibility question the
replay stays owed to that client. So does a replay that met a source whose import policy
was being changed for as long as the replay could wait. The next received UPDATE, the end
of the next settlement, or a timer of 1 to 30 seconds starts it again, in the background
and without a process restart. It goes on after the last page that was sent. A failed End-of-RIB request or readiness
report leaves the replay owed in the same way, and its repeat does both steps again.
A route relay whose outcome is unknown withholds completion too. Until it is settled,
the reflector starts no repeat and stale routes are not removed, and `ze show doctor`
names it. The reactor rejects a late token from an old Session,
so an old lifecycle cannot release a replacement Session's queued live work.
<!-- source: internal/component/bgp/plugins/rr/rr.go -- replayForPeer, signalSessionReady -->
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- startOwedReplays -->
<!-- source: internal/component/bgp/reactor/peer.go -- creditAPIReadyContext -->

If no other plugin owns replay for a particular peer, `bgp-adj-rib-in` obtains
the same authorized FlowSpec snapshot from `bgp-rib` before reporting that its
initial update is ready. A delegated replay owner suppresses this self-replay;
if no owner both receives state events and has permission to send UPDATEs for
the peer, the engine's unheld-role marker restores it. The bounded relay uses
the reactor's existing destination session, family, source-generation and
export checks. An up whose reason is `attached` replays nothing: a reload
attached `bgp-adj-rib-in` to a session that was already up, and the peer's
initial update went out without it.
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- handleStructuredState, handleState -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_replay_path.go -- replayFlowSpecsTo -->

The route server and reflector advertise the same `bgp-peer-up-replay` role
at startup. Adj-RIB-In consumes that claim during configure, before peers
start; the engine retracts it per peer when no owner both receives that peer's
state event and has `send [ update ]` permission. An observer or a plugin with
only `send [ raw ]` does not suppress Adj-RIB-In's self-replay.
If a reflector joins later or restarts, its post-startup callback uses the
existing `claim-replay` command to notify a receive store that is already
running. The startup declaration still provides ordering for the first peer.
<!-- source: internal/component/bgp/plugins/rr/register.go -- init -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_claims.go -- applyStartupClaims, replayDrivenElsewhere -->
<!-- source: internal/component/bgp/plugins/rr/rr.go -- runRouteReflector OnAllPluginsReady -->
<!-- source: internal/component/bgp/server/events.go -- onPeerStateChange -->

### Removing a Client's Last Import Policy

When a commit removes the last accepting import policy of an established EBGP
peer, RFC 8212 Section 3 makes that peer's routes ineligible, and Ze keeps the
session up and invalidates them in place under a prepare, apply, abort and
finalize transaction. The copies `bgp-rr` reflected to its clients are
withdrawn and restored by `bgp-rib`, which `bgp-rr` depends on: its sent
inventory holds every copy `bgp-rr` reflected, so it withdraws them on apply,
elects what replaces them, and re-announces them on abort, for every family.
`bgp-rr` is an owner too, and its part is its own work and its withdrawal map.
It sends nothing to a client in any phase:

| Phase | What `bgp-rr` does |
|-------|--------------------|
| Prepare | Settles its work for the source (below), then pins the routes the source announced. It refuses, naming the peer, a source whose session is down, a capture older than a route it already reflected, and a source another open transaction holds |
| Apply | Marks the routes held at or below the captured epoch as denied, keeping them stored for an abort, then settles its work |
| Abort | With no target (the apply never ran) it only releases the pins. With a target it restamps the pinned routes still held unchanged to that target, drops any other denied route, and settles its work |
| Finalize | Drops the denied routes from its withdrawal map, so a later session down does not withdraw them again |

Settling means each phase answers only once no departure recovery of the
source is queued or running, no received UPDATE of the source is still being
reflected, no page of stored routes that holds one of its routes is with the
engine, and every revalidation relay `bgp-adj-rib-in` queued for `bgp-rr` when it changed
the paths' eligibility has reached the engine. A departure is settled once it has reached
the engine. The engine can then still owe the withdrawals to a client that loads its
first table or reads slowly, and sends them later. A client that takes no relay for 10
seconds is passed over, and gets its changes later. A phase whose work does not
finish before the transaction's deadline fails, naming the peer, and the
transaction rolls back. A prepare that expires keeps the work-specific cause
in its error and pins no routes. `ze show doctor` reports the reflector's
current unresolved work. Routes of another neighbor that wait for a client whose
first table still loads do not hold up the commit.
<!-- source: internal/component/bgp/plugins/rr/source_policy.go -- prepareSourcePolicy, applySourcePolicy, abortSourcePolicy, finalizeSourcePolicy, settleSource -->
<!-- test: internal/component/bgp/plugins/rr/replay_owed_test.go TestDepartureWaitsForTheOutputOfItsSource -->
<!-- source: internal/component/bgp/plugins/rr/departure_wait.go -- awaitDepartures -->
<!-- source: internal/component/bgp/plugins/rr/forward_gate.go -- forwardGate -->
<!-- source: internal/component/bgp/plugins/rr/validation.go -- settleValidation -->
<!-- source: internal/component/bgp/plugins/rib/source_policy.go -- applySourcePolicy, abortSourcePolicy, restoreSentLocked -->

## Plugin Bindings

The `bgp-rs` plugin registers for its bus messages when it loads, so a peer needs
no `bus` block. If you write one, keep these messages:
- it receives `bgp:update` and `bgp:open`, both only in the received direction,
  and `bgp:state`: the UPDATEs the peer sends, the capabilities in its OPEN and
  its session state
- it sends `bgp:update`: the forwarded routes
<!-- source: internal/component/bgp/plugins/rs/register.go -- rsBusReceives, rsBusSends -->

The received direction is not a preference. A route server that also receives the
UPDATEs ze sends deadlocks: forwarding one raises the sent event that the forward
is waiting on.
<!-- source: internal/component/bgp/plugins/rs/server.go -- SetStartupSubscriptions and the deadlock rationale -->

The same bus delivery rules govern `behavior { rs-fast-path enable; }`. The fast path
forwards in place of `bgp-rs`, so it obeys the compiled bus filter `bgp-rs` does. By
default, `bgp-rs` receives `bgp:update-received` from every BGP peer and sends
`bgp:update` to every BGP peer. If an operator narrows a peer's `bus` block so the
source peer does not deliver `bgp:update-received` to the route server, the fast path
declines it and `bgp-rs` never sees its UPDATEs. If a destination peer's `bus` filter
does not admit `bgp:update` from the route server, the fast path hands it back to
`bgp-rs`, whose forward is refused and logged as `send refused`, exactly as with the
fast path off. When a peer with `rs-fast-path` excludes the route server from either
direction, Ze logs one warning for it as its session comes up (`rs-fast-path: this peer
does not grant the route server what the fast path needs`), naming the missing direction,
under the doctor code `doctor-bgp-route-server-not-attached` with the command that fixes
it. `ze doctor` reports the same finding from the configuration before the daemon starts:
its `bgp-route-server-attach` check runs the reactor's own grant walks over the delivery
graph config validation compiles. To fix either, remove the restricting `bus` override,
add `bgp:update` to the peer's `send > allow` or `receive > allow` list when that list
leaves it out, or give `message bgp:update` a `to` or `from` list that includes the
route server (`/bgp/route-server` or `/bus/endpoint/<rs-name>`). A message-specific
grant keeps a block-wide `to none` or `from none` in effect for other messages.
Where the list being changed contains `none`, doctor gives both editor commands.
Delete the `none` member and set the required member in the same candidate before committing.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- rsRelaySendProcessName, rsRelayReceiveGranted, reportRSRelayGrants -->
<!-- source: internal/component/bgp/reactor/doctor_config_findings.go -- RSRelaySendProcess, RSRelayReceiveGranted, RSRelayGrantFindings, rsRelayGrantFix -->
<!-- source: internal/component/bgp/config/config_findings_doctor.go -- doctorCheckBGPRouteServerAttach -->
<!-- test: internal/component/bgp/config/config_findings_doctor_test.go TestDoctorBGPRouteServerAttach -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver fast-path gate -->
<!-- test: test/plugin/bgp-rs-fastpath-relay-grants.ci -- a destination excluding bgp:update gets nothing and logs send refused; a source excluding bgp:update-received is relayed to nobody -->

The `bgp-adj-rib-in` plugin stores received routes for replay on peer reconnect and
registers `bgp:update-received`, `bgp:update-filtered-received`, and `bgp:state` by
default. On route-server client peers (`rs-client true`), `bgp:update-filtered-received`
retains ingress-denied UPDATEs pre-policy without replaying them (RFC 7947 Section 2.1).
When a peer comes up, the route server or reflector reads the stored routes from
`bgp-adj-rib-in`, page by page, and sends them to the peer itself, so the route server's
(or reflector's) `bgp:update` permission covers the replay.
<!-- source: internal/component/bgp/plugins/rs/ -- RunRouteServer; internal/component/bgp/plugins/adj_rib_in/ -- adj-rib-in for replay -->
<!-- source: internal/core/bgp/ribevents/replay.go -- RelayReplay -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/replay_page.go -- replayRoutesCommand -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- maySend -->

A peer whose `bus` override admits `bgp-rs` to receive its updates and state but
blocks `bgp:update` toward that peer keeps the peer as a route source while skipping
automatic replay and live output to it. Explicit send requests still pass through the engine's
send-permission check.
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- handleState -->
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- selectForwardTargets -->
<!-- source: internal/component/bgp/reactor/send_permission.go -- maySend -->

## Cache Commands

Routes in transit can be managed via cache commands:

| Command | Description |
|---------|-------------|
| `show cache` | List cached messages |
| `request cache retain <id>` | Prevent cache eviction |
| `request cache release <id>` | Release a cached message |
| `request cache expire <id>` | Remove a cached message immediately |
| `send bgp <peer> cached <id>` | Forward a cached message to a peer |
<!-- source: internal/component/bgp/plugins/cmd/cache/yang/ze-cli-cache-cmd.yang -- module ze-cli-cache-cmd -->

## Without Route Reflection

Ordinary BGP transit needs no `bus` block: by default `bgp-rib` receives the
messages below from every peer and may send UPDATEs to every peer. A peer whose
`bus` block narrows that must keep them for `bgp-rib`. The source delivers
received UPDATEs and state; the destination delivers state, received refresh and
sent UPDATE observations, and accepts UPDATEs. A peer carrying `rib { to disable; }` grants
no received UPDATEs to the RIB and is not refused for it: `validateDisseminationProcess`
treats `rib to disable` as an explicit opt-out of the source half for the
ordinary role holder. The RIB advertises the selected learned
route. Each destination also needs an export policy for learned routes;
an absent export policy rejects them. Local origins keep their separate
policy rules.

Use `bgp-rs` for an explicit route-server role or `bgp-rr` for a reflector
role. Those roles retain their own route population and replay behavior.
<!-- source: internal/component/bgp/plugins/rib/rib_selected_dispatch.go -- selectedDispatch.run -->
<!-- source: internal/component/bgp/reactor/peer_selected_state.go -- selectedDestinationForSession -->

### IPv6 Link-Scope Condition Flips

When a kernel interface-address or neighbor-table change flips a peer's RFC 2545,
RFC 4659, or third-party IPv6 link-local next-hop answer, Ze re-advertises the
affected IPv6-capable candidate families in place without resetting the BGP
session. The peer's re-advertisement worker runs the first flip immediately and
coalesces bursts behind a 1 s per-peer cooldown into at most one trailing pass.
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- readvertiseWorker, waitReadvertiseCooldown, candidateReadvertiseFamilies, runReadvertisePass -->

Toward an explicit-role destination (`bgp-rs` or `bgp-rr`), the worker raises the
live-forward hold before capturing per-source receive cuts, drains the receive
store, and replays family-scoped pages from `bgp-adj-rib-in` before releasing
the hold so a live withdrawal is never overtaken. Toward an ordinary `bgp-rib`
destination, the worker runs static, default-originate, and direct local refeed
for each candidate family, waits for the RIB process to apply those sent events,
and dispatches a settled family refresh (`request bgp rib refresh-selected`).
When the peer negotiated Enhanced Route Refresh (RFC 7313), that refresh
brackets the family with BoRR and EoRR markers.
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- runExplicitReadvertisePass, waitReadvertiseReceiveBarrier, runOrdinaryReadvertisePass -->
<!-- source: internal/component/bgp/plugins/rib/rib_commands.go -- refreshSelectedCommand, refreshSelected -->

If the receive store is absent or unhealthy, a receive or applied-event barrier
times out, or a refeed or refresh step fails, Ze raises
`doctor-bgp-next-hop-readvertise` in `ze show doctor`. Some routes advertised to
that peer can still carry the previous link-local next hop until the next clean
re-advertisement pass succeeds or the session resets, which clears the warning.
When the RIB process missed an event, the warning names it and asks for
`ze request plugin restart <name>`: toward a route-server or route-reflector client
Ze still sends the learned routes with the new next hop, and only a direct
announcement can keep the previous one.
<!-- source: internal/component/bgp/reactor/readvertise_diagnostic.go -- CodeDoctorBGPNextHopReadvertise, registerReadvertiseDiagnostic, raiseReadvertiseWarning, clearReadvertiseWarning -->


## Feature overview

- [Dynamic BGP Peers](https://ze-software.net/release/master/features/#feature-dynamic-peers) — Accept neighbours from configured ranges without listing each address.


## Main guide

- [Dynamic BGP Peers guide](https://ze-software.net/release/master/guides/bgp-peering/#dynamic-peer-groups)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
