# BGP Resilience

BGP resilience is a set of separate mechanisms. Route Refresh reapplies policy without dropping the session. Graceful Restart retains forwarding during a restart. The RIB keeps eligible sent history in process memory for peer reconnects. Route reflection distributes iBGP routes without a full mesh. Use only the mechanisms the topology requires.

## Route Refresh

When both peers negotiate Route Refresh, request a new advertisement without tearing down TCP:

```console
ze cli -c "request peer transit-a refresh ipv4/unicast"
ze cli -c "request peer transit-a clear soft"
```

Enhanced Route Refresh adds Begin-of-RR and End-of-RR markers so stale routes can be removed after the replacement stream completes. Verify the negotiated capability with `show bgp peer | limit name transit-a | capabilities` before relying on it.

## Graceful Restart

Ze loads the `bgp-gr` and `bgp-rib` plugins that Graceful Restart uses from the `bgp` section, so you do not declare them. The restarting speaker advertises the capability, while the receiving speaker retains stale routes until End-of-RIB or timer expiry.

```ze
bgp {
    router-id 192.0.2.1
    peer upstream1 {
        connection { local { ip 192.0.2.1; } remote { ip 192.0.2.2; } }
        session {
            asn { local 64500; remote 64501; }
            family {
                ipv4/unicast { prefix { maximum 1300000; } }
            }
            capability {
                graceful-restart {
                    short-lived {
                        restart-time 120
                    }
                    long-lived {
                        family {
                            ipv4/unicast 3600
                        }
                    }
                }
            }
        }
        filter {
            import { final accept; }
            export { final deny; }
        }
    }
}
```

`upstream1` is an external peer. RFC 8212 rejects every route in a direction that has no explicit policy, so without the `filter` block there would be no routes to retain. This example accepts the peer's routes and announces nothing. To announce your own prefixes, name them in an [export policy](../bgp-policy/index.md). The prefix maximum leaves room above a full IPv4 table, which held [1,083,585 routes on 10 October 2026](https://seclists.org/nanog/2026/Oct/13).
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

Long-Lived Graceful Restart (LLGR) extends the stale period and deprioritizes stale routes. It is active only when both peers negotiate it. Routes carrying `NO_LLGR` are removed rather than retained.

Ze withdraws a long-lived stale route from every neighbor that did not advertise LLGR, internal neighbors included. To send these routes to an internal neighbor without LLGR, set `advertise-llgr-stale enable` in the `session` block of that peer or its group. See [Stale routes toward a neighbor without LLGR](../graceful-restart/index.md#stale-routes-toward-a-neighbor-without-llgr).
<!-- source: internal/component/bgp/plugins/gr/gr_egress.go -- LLGREgressFilter -->
<!-- source: internal/component/bgp/plugins/gr/gr_advertise_stale.go -- enabledFor -->

Ze runs `bgp-gr` in the daemon. To run it in a separate process, declare `bus { endpoint gr { internal bgp-gr; process separate; } }`. The RFC 9494 egress filter and the retention verdict the route reflector reads both run over the plugin connection, so either placement behaves the same. Both `bgp-gr` and `bgp-rib` receive and send the bus messages they registered for by default, with no per-peer attachment needed.

See [Graceful Restart](../graceful-restart/index.md) for timers, stale levels, communities, and failure handling.

## Restarting Ze

Use the restart path when peers should see a planned Graceful Restart:

```console
ze signal restart
```

A normal stop does not claim that forwarding state will survive:

```console
ze signal stop
```

After restart, confirm that peers negotiated GR, stale routes were retained only for the intended families, fresh routes replaced them, and no stale entries remain after End-of-RIB.

## RIB reconnect replay

The mandatory `bgp-rib` plugin keeps sent history in process memory across peer
disconnects. BGP loads it automatically and delivers its registered UPDATE,
state, and refresh messages by default unless narrowed by a peer `bus` block.
The RIB restores only eligible history: source incarnation,
received path and revision, native NLRI identity, and the captured Initial
replay session must remain valid. It does not overwrite a route already
accepted on the new session.

When the RIB had no room to keep the attributes of a sent route, it cannot send that
route again. Ze logs how many routes it left out of the replay. A route that a command
announced is then missing at the peer until it is announced again.

This is not durable storage across daemon or RIB plugin restarts. Config-static
routes come from the current configuration instead of old sent history.
Operators migrating from the removed `bgp-persist` plugin must remove its
instance and replace its peer bindings with RIB bindings; there is no config
alias. See [migration instructions](../plugins/index.md#migrating-from-bgp-persist).

Use `show rib bgp | status`, `show rib bgp | limit peer <sel>`, warnings, and the receiving
peer's routes to inspect replay results. A session-ready report means replay
attempts finished, not that every historical route was delivered.
<!-- source: internal/component/bgp/plugins/rib/register.go -- ConfigRoots -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay.go -- collectPeerUpReplay, replayGroupsContext -->
<!-- source: internal/component/bgp/plugins/rib/rib_source_shutdown.go -- runPeerUpReplay -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- checkInitialWrite, allow -->

## Route reflection

Route reflection replaces an iBGP full mesh with client and non-client relationships. Ze applies ORIGINATOR_ID and CLUSTER_LIST loop protection and retains ordinary import and export policy per destination.

Design points:

- Give each reflector a stable router ID and cluster identity.
- Mark clients explicitly.
- Use at least two reflectors for a production cluster.
- Keep client export policy separate from eBGP policy.
- Verify that a route learned from one client reaches other clients and eligible non-clients, but does not return to its originator.

For a task-oriented example, see the [FlowSpec route-reflector guide](../flowspec-route-reflector/index.md). The same reflection topology applies to other negotiated families, subject to their plugin support.

## ADD-PATH and multipath

ADD-PATH advertises more than one path for a prefix. Multipath installs equal-cost next hops in the local RIB and FIB. These are independent:

- ADD-PATH changes what paths cross a BGP session.
- Multipath changes what equal candidates are installed locally.

Verify send and receive modes, path identifiers, best-path state, and installed ECMP next hops separately. See [ADD-PATH](../add-path/index.md) and the [BGP protocol page](../../features/bgp-protocol/index.md) for current support.

## Malformed-NLRI session isolation

When one neighbor sends a syntactically invalid or unkeyable NLRI (for example,
an EVPN route whose inner prefix length exceeds its family bounds), Ze resets
only that neighbor's session with `NOTIFICATION 3/9` and isolates sibling peers
and forward workers so healthy announcements and withdrawals keep flowing. The
offending peer reconnects with exponential backoff (`5s` up to `60s`) in
`Peer.run`.

Inspect the trigger and remediate the sender before traffic flaps repeatedly:

1. Check `show system bad-packets | json` (or Warn logs matching `RFC 7606
   session-reset`) for `peer`, `family`, `reason`, and `route-hex`.
2. Verify whether the sender is corrupting a single address family or route type.
3. Disable the affected peer or address family (`shutdown` or removing the
   family from `session family`) until the remote speaker is fixed.
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.run -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- rfc7606ResetNotificationWithRoute -->
<!-- source: internal/component/bgp/reactor/session_validation_nlritype.go -- typedNLRIEdit -->
<!-- source: internal/core/badpacket/badpacket.go -- RecordWithRouteInInstance -->

## Failure checklist

During a maintenance test:

1. Record peer state and RIB counts.
2. Trigger the intended refresh, session restart, or process restart.
3. Watch peer state and recent events.
4. Confirm forwarding remains valid where GR or LLGR promises it.
5. Confirm stale routes disappear after refresh completion or timer expiry.
6. Confirm every peer receives one coherent replacement stream.
7. Check `show warnings`, `show errors`, and `show health`.

## Related guides

- [BGP peering](../bgp-peering/index.md)
- [BGP policy](../bgp-policy/index.md)
- [Graceful Restart](../graceful-restart/index.md)
- [ADD-PATH](../add-path/index.md)
- [Lifecycle and rollback](../lifecycle/index.md)


## Feature overview

- [BGP ADD-PATH](https://ze-software.net/release/master/features/#feature-add-path) — Exchange multiple paths for a prefix with a capable peer.


## Main guide

- [BGP ADD-PATH guide](https://ze-software.net/release/master/guides/add-path/)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
