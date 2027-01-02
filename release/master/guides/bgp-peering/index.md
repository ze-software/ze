# BGP Peering

To try BGP on one Linux host, [start r1 and r2](../quickstart/index.md#local-two-peer-lab).
If both are running, [check the routes](../quickstart/index.md#verify-a-session-and-received-routes)
or [stop and restore the session](#stop-and-restore-the-lab-session).
For an external peer, start with the [minimal peer](#minimal-peer).

## Minimal peer

This example connects Ze at `192.0.2.10` in AS 64500 to `transit-a` at
`192.0.2.1` in AS 64496. Replace the addresses and AS numbers on both
routers to match your lab.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, session -->

An EBGP session can establish without policy, but it cannot exchange routes.
RFC 8212 requires an explicit import policy for received routes and an explicit
export policy for advertised routes. Without a policy, IBGP accepts received
routes, but Ze sends a learned route to an IBGP peer only under an export policy
or through a route-server or reflector role. Automatic filters do not supply
operator policy.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd, InternalPolicy -->
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->

This example deliberately permits both directions with `final accept`. Use
that choice only when unrestricted exchange is intended, or add the filters
your routing agreement requires.

The prefix maximums on this page leave room above a full table. On 10 October
2026 the weekly routing table reports counted
[1,083,585 IPv4 entries](https://seclists.org/nanog/2026/Oct/13) and
[253,727 IPv6 entries](https://thyme.apnic.net/ipv6/au/2026/10/10/weekly).
Check the current size before you set a limit for a full-table peer.

```ze
bgp {
    router-id 192.0.2.10

    peer transit-a {
        connection {
            local { ip 192.0.2.10 }
            remote { ip 192.0.2.1 }
        }
        session {
            asn { local 64500; remote 64496 }
            family {
                ipv4/unicast {
                    prefix { maximum 1300000 }
                }
            }
        }
        filter {
            import {
                final accept
            }
            export {
                final accept
            }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- bgp, peer-fields, filter-policy -->

Add this BGP block to your lab configuration. Keep the
[SSH listener](../operations/index.md#setup) so you can use `ze cli`.
If your file is `ze.conf`, check it before you start Ze or
[reload the configuration](../config-reload/index.md#reload-workflow).

```bash
ze config validate ze.conf
ze doctor config ze.conf
```
<!-- source: internal/component/ssh/yang/ze-ssh-conf.yang -- enabled -->
<!-- source: internal/component/doctor/answer.go -- readDoctorRequest -->
<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->

[Verify the session](#verify-the-session) after you apply the configuration.
This example defines no local announcement. For a test with two advertised
prefixes, use the [external peer example](../quickstart/index.md#minimal-config).
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendInitialRoutes -->

To run BGP inside a named [network instance](../network-instances/index.md#bgp-in-a-network-instance)
on Linux, place a `bgp` block under `network { instance <name> { bgp { ... } } }` with its
own `router-id` and `local` AS (nothing is inherited from top-level `bgp`). Named instances
support `ipv4/unicast`, `ipv6/unicast`, filters, AIGP, TCP-MD5, GTSM, CoPP, BFD, per-instance
redistribution, and Graceful Restart, and refuse non-unicast families and default-only plugins
(`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`) by name with the exact `delete` fix.
Put `network instance <name>` after the verb on every BGP command (`show network instance red
bgp peer`, `clear network instance red bgp rib out ...`, `request network instance red peer ...`,
`monitor network instance red bgp`). A top-level `bgp` peer still runs in `default` and is
refused if its `local ip` or named interface belongs to a named instance.
<!-- source: internal/component/bgp/config/register_interface_use.go -- init -->
<!-- source: internal/component/bgp/config/instance_validate.go -- validateInstanceBGPBlocks, checkInstanceBGPFamilies, checkInstanceBGPPlugins -->
<!-- source: internal/component/bgp/reactor/instance.go -- instanceBGPConfig -->

Use the generated [configuration reference](https://ze-software.net/release/master/reference/configuration/) for the current leaf names and constraints.

## Groups and inheritance

Put shared settings in a group and override only what differs on each peer:

```ze
bgp {
    router-id 192.0.2.10

    group transit {
        session {
            asn { local 64500 }
            family {
                ipv4/unicast { prefix { maximum 1300000 } }
                ipv6/unicast { prefix { maximum 300000 } }
            }
        }
        timer { receive-hold-time 90 }
        filter {
            import {
                final accept
            }
            export {
                final accept
            }
        }

        peer transit-a {
            connection {
                local { ip 192.0.2.10 }
                remote { ip 192.0.2.1 }
            }
            session { asn { remote 64496 } }
        }

        peer transit-b {
            connection {
                local { ip 2001:db8::10 }
                remote { ip 2001:db8::1 }
            }
            session { asn { remote 64497 } }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- group, peer-fields, filter-policy -->

Peer values override group values. Group values override the global BGP block. Inspect the resolved result with `show config dump` rather than reasoning about inheritance from the source file alone.
<!-- source: internal/component/bgp/config/resolve.go -- ResolveBGPTree -->

The group explicitly permits import and export for both transit peers. A global
`bgp filter` policy also counts as explicit policy for peers that inherit it.
Filters accumulate from BGP to group to peer. The most-specific configured
direction supplies the final decision, and an absent child inherits it.
<!-- source: internal/component/policy/chain.go -- ConcatChains -->

## Dynamic peer groups

A group with `connection { remote { ip dynamic } }` accepts a session from any address in its ranges. Use it for an IXP route server or any fabric where the members are not known when you write the configuration.

A member that connects while Ze is still starting its plugins is held: its session opens only once every plugin is running, the same as a configured peer, so its first UPDATE meets the filters its policy names.
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- createDynamicPeer -->

```ze
policy {
    reject-asn NO-TRANSIT {
        indirect [ 174 701 3356 ]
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
                range 2001:db8:1::/64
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
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- peer-fields, filter-policy -->

The `role { import rs }` leaf needs no filter of yours beyond RFC 8212's explicit
policy: the role inserts the RFC 7454 upstream check, `bgp-role:upstream-asn`, on
the session's import chain for you. It rejects a route whose AS path carries one of
your transit providers' ASNs. The check is not required: to run a session without
it, name the member with the `inactive:` prefix. The member remains in the chain
but never executes:

```ze-filter
filter {
    import {
        filters [ inactive:bgp-role:upstream-asn ];
        final accept;
    }
}
```

The prefix goes on the member, inside the brackets. Keep the `final accept;`
decision: that explicit final, not the inactive reference, supplies operator
policy. See [config-deactivate.md](../config-deactivate/index.md) for both forms, and
[bgp-role.md](../bgp-role/index.md) for which directions each role checks and how the
provider set is derived.
<!-- source: internal/component/bgp/plugins/role/upstream.go -- upstreamInsertions -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->

`ip dynamic` is valid at group level only. A peer that states it is refused. Two more statements are required, and the configuration is refused without them: at least one `range`, and an explicit `connect false`. Ze only accepts on a dynamic group and never dials one, so an absent `connect` leaf, which YANG defaults to true, is refused rather than corrected.

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `connection / remote / ip` | `dynamic` | -- | Marks the group as a dynamic peer group. |
| `connection / remote / range` | leaf-list of prefixes | -- | The addresses that can open a session. Overlapping ranges take the longest match among groups accepting on the connection's local address and port. |
| `connection / remote / max-peers` | uint32 | 1000 | Maximum number of members of this group. |

A member is built from the group's own resolved settings, so it inherits every leaf the group states. That covers:

- address families and their prefix limits
- ADD-PATH require and refuse sets
- import and export filter chains
- static routes
- BFD and capture
- `bus` block overrides
- community send, AS override, route reflector client and cluster ID
- the local-AS options

A TCP-MD5 password (RFC 2385) on a dynamic group is not enforced yet. A member
inherits the password, but Ze sets a listen socket's keys from the peers that
exist, and from the configured ones a commit is replacing at that moment, one
address each. A member exists only after its connection was accepted. So no listen socket holds the group's password for the group's
range. A neighbor in the range that sends no password is accepted, and its
session runs unauthenticated. A neighbor configured with the password cannot
connect, because Linux drops a signed SYN from an address the listen socket
holds no key for. Do not rely on
`md5` on a dynamic group: configure a neighbor that needs TCP-MD5 as a peer
with its own address.

A TCP-MD5 password has at most 80 octets, the room Linux has for the key. Ze
refuses a longer one on a peer, a group or a dynamic group when it reads the
configuration. The limit counts octets: `é` takes two.
<!-- source: internal/component/bgp/reactor/config.go -- parsePeerSettings -->
<!-- source: internal/core/network/network.go -- TCPMD5KeyMaxOctets -->
<!-- source: internal/component/bgp/reactor/reactor.go -- md5PeersForListener -->
<!-- source: internal/core/network/md5_linux.go -- setTCPMD5Sig -->

A dynamic group's `ttl` (GTSM, RFC 5082) is not applied to the listen socket
either. Ze chooses a listen socket's TTL when it opens the socket. It is 255
when a peer that exists then sends with TTL 255, or one that a commit is
replacing at that moment. Otherwise the socket keeps the default TTL, and so
does the SYN-ACK that answers the first SYN of a group's neighbor. A GTSM peer
added later does not change a socket that another peer keeps open. Restart Ze
to open that socket with TTL 255. A lower `ttl set`, as an eBGP multihop peer has, is never on
the listen socket. It applies to that peer's own connection.

When a member connects, Ze gives it the rest of the GTSM protection before it
sends its OPEN: a route that sends related ICMP errors with TTL 255, and rules
that drop those that arrive below the member's floor. Both go when the member is
removed.
<!-- source: internal/component/bgp/reactor/reactor.go -- listenTTLForListener -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- tryCreateDynamicPeerEligible -->

Seven values diverge, and only these seven.

| Field | Value on a member |
|-------|-------------------|
| Name | `dyn-<address>` |
| Group name | The group's name |
| Address | The address the connection arrived from |
| Port | The canonical BGP port |
| Remote AS | Learned from the peer's OPEN (RFC 4271 Section 4.2) |
| Connection mode | Passive |
| Dynamic flag | Set |

A filter chain on a dynamic group can name a filter per member through a variable: `$remote_as` (the AS the member announces in its OPEN), `$local_as` or `$remote_ip`. With `import { filters [ ALLOW-$remote_as ]; final accept; }`, a member that announces AS 65010 runs the filter `ALLOW-65010`. The name is judged twice:

- When the configuration loads, every variable must be one of the three, and at least one filter under `policy` must match the pattern. Otherwise the configuration is refused. A static peer naming a variable is refused too, because only a dynamic group resolves one.
- When a member establishes, and again when a reload changes its group's chain, the resolved name is judged as a static peer's chain is at load. A member whose resolved name no filter has, or names a filter the attachment refuses, rejects every route in that direction. Ze logs an error naming the member and the reason, and the next reload that defines the filter brings the member back to normal filtering.
<!-- source: internal/component/bgp/config/templated_chain.go -- checkTemplatedMember, templatedChain.CompileResolved -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- resolveDynamicPolicy -->

A dynamic group is held to the same rules as a static peer. A family with no prefix maximum is refused (RFC 4486). A hold time RFC 4271 Section 4.2 refuses is refused here too.

The group opens its own listening socket on `connection/local/ip` and the group's listen port. A configuration that names no static peer is enough to accept members. Ze selects a dynamic group using the connection's actual local address and port before choosing the longest remote prefix. An `auto` local address accepts any local address on that listen port. Explicit wildcard addresses `0.0.0.0` and `::` keep TCP wildcard binding semantics while still checking the receiving port. A group whose local address or port does not admit the socket cannot create or reuse a member through it. The member keeps the remote address's interface zone in its identity.
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- findDynamicGroupEligible, tryCreateDynamicPeerAt -->

An address belongs to a single peer or to a dynamic group, never to both. Ze refuses a configuration where the address of a single peer is inside a dynamic group's range: otherwise the group would admit the neighbor, without the peer's own password and filters, whenever Ze does not run the peer. `ze config validate`, a commit and a reload refuse it, `create bgp peer` refuses an address a running group accepts, and a reload refuses a range that contains the address of a peer `create bgp peer` added. `ze start` stops with the same refusal, and `ze doctor` names the peer and the group. A link-local address counts whatever its interface, because a range names no interface: `fe80::1%eth0` is inside `fe80::/10`.

An earlier configuration always comes back. When a confirmed commit is reverted or aborted, or a reload is rejected, a range of the earlier configuration can contain the address of a peer that `create bgp peer` added meanwhile. Ze then removes that peer with a Cease and logs `doctor-bgp-created-peer-removed`, which names the peer, the group and the range, and gives the command that creates the peer again. The peer stays removed until you run that command, which Ze accepts once the range leaves the address out. Add the options the peer was created with.

For a member of the fabric that needs its own settings, leave its address out of the group. Write the range as prefixes that do not contain it, or name an address group that leaves it out. The refusal names each member of the range that contains the address, so the other members stay as they are:

```ze
policy {
    address-group ix-members {
        cidr [ 198.51.100.0/25 198.51.100.128/26 ]
    }
}
bgp {
    router-id 198.51.100.1
    session {
        asn {
            local 64500
        }
    }
    filter {
        import {
            final accept
        }
        export {
            final accept
        }
    }
    group ix {
        connection {
            remote {
                ip dynamic
                connect false
                range [ @ix-members ]
            }
            local {
                ip 198.51.100.1
                accept true
            }
        }
        session {
            family {
                ipv4/unicast {
                    prefix {
                        maximum 200000
                    }
                }
            }
        }
    }
    peer customer {
        connection {
            remote {
                ip 198.51.100.200
            }
            local {
                ip 198.51.100.1
            }
        }
        session {
            asn {
                remote 65010
            }
            family {
                ipv4/unicast {
                    prefix {
                        maximum 200000
                    }
                }
            }
        }
    }
}
```

A peer written inside a group that has no range is not affected. A deactivated peer or group does not count.
<!-- source: internal/component/config/bgp_peer_in_range.go -- BGPPeersInRanges, RefuseBGPPeersInRanges -->
<!-- source: internal/component/bgp/config/resolve.go -- refuseUnusablePeers -->
<!-- source: internal/component/bgp/reactor/created_peer_in_range.go -- createdPeerInRangeLocked, refuseRangesOverCreatedPeersLocked, yieldCreatedPeersLocked -->

When a static peer and a dynamic group share one socket, Ze attributes each connection by remote address. The incoming source port is ephemeral; it does not replace the configured remote port in the peer's key.
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- peerForConnection, handleListenerConnection -->

A per-peer plugin config that a group states reaches its members. RFC 9234 role checks, the RPKI action, the blackhole block, and the community policy all resolve through the group when the member has no entry of its own. See the [BGP Role guide](../bgp-role/index.md).

A configuration reload keeps a member's session up when its settings did not change. On a reload, Ze removes a member in three cases only: its group is gone, its address left every range, or the group template would now build different settings for that address. A wider range or a raised `max-peers` changes no member and bounces no session.

When a member's session has ended and its address connects again with another AS, Ze accepts it as it accepted the first one: the same member, `dyn-<address>`, then shows the new remote AS in `show bgp peer`, its filters are resolved for that AS, and any route Graceful Restart still kept from the previous AS is withdrawn before the new session starts. While the first session is up, a second connection from the address with another AS is refused with Bad Peer AS. Between the two sessions `show bgp peer` keeps the AS of the one that ended.
<!-- source: internal/component/bgp/reactor/dynamic_peer_as.go -- openingSettings, dropDepartedAS -->

A member with no session is removed one `connect-retry` of its group (120 seconds by default) after its last session ended, and its place under `max-peers` is free again. While Graceful Restart still retains its routes it stays, and keeps that place, until the retention is over. See [graceful-restart.md](../graceful-restart/index.md), "When the engine ends a retention".
<!-- source: internal/component/bgp/reactor/dynamic_peer_idle.go -- removeIdleDynamicPeer -->

## A peer whose local address is absent

A peer starts only when an interface of this router has its `connection local ip`.
While the address is absent, the peer waits. It makes no connection, and it opens no
BFD session. The peer starts by itself when the address is there.
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- awaitLocalAddress, localAddressAllowsStart -->

Use this for an address that comes later or that moves between routers, such as an
address from DHCP or a [VRRP virtual address](../vrrp/index.md#requirements-and-limits). Give
such a peer `connection local accept false`:

```ze
bgp {
    router-id 192.0.2.1
    peer edge1 {
        connection {
            local {
                ip 192.0.2.1
                accept false
            }
            remote { ip 192.0.2.2 }
        }
        session {
            asn { local 65000; remote 65001; }
            family { ipv4/unicast { prefix { maximum 1000 } } }
        }
        filter {
            import { final accept }
            export { final accept }
        }
    }
}
```

With `accept false`, Ze connects to the neighbor and does not listen for it, so the
neighbor must accept connections. The default is `accept true`, and Ze must then
open a listener on the address. If no interface has the address and the
configuration gives it to none, that listener cannot open:

- At startup, BGP does not start.
- A commit that adds the peer is refused.

The error starts with `cannot listen on 192.0.2.1:179 for bgp peer edge1`. It lists the
addresses that the router has, with their interfaces. When exactly one of them is in the
network of the peer's `remote ip`, the last line is the command to type, for example
`fix: set bgp peer edge1 connection local ip 192.0.2.7`. Otherwise you choose the
address: check with `show interface`.
<!-- source: internal/core/network/listen_address.go -- addressRefusal -->

A peer that
already runs and then loses its address waits, whatever `accept` says.
<!-- source: internal/component/bgp/reactor/reactor.go -- startListenerForAddressPort -->
<!-- source: internal/component/bgp/reactor/listen_wait.go -- listenerWaitForInInstance -->

`show bgp peer | limit name edge1` gives these fields for a peer that waits:

| Field | Value |
|-------|-------|
| `state` | `idle` |
| `peer-state` | `idle-hold` |
| `state-reason` | `address-wait` |
| `reason-detail` | `no interface has the local address 192.0.2.1; the peer starts when it is there` |

`show bgp | summary` shows the same peer as `idle (address-wait)`.
<!-- source: internal/component/bgp/plugins/cmd/peer/fields.go -- addPeerStateFields -->
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- addressWaitDetail -->

If you did not expect the wait, do one of these:

1. Look for the address with `ze show interface | summary`, and put it on an interface.
2. Change the address of the peer with
   `set bgp peer edge1 connection local ip <address>`, then commit.

Ze looks again at once when an address appears on an interface, and every 10 seconds
otherwise. You do not have to restart the peer. An IPv6 address counts as absent until
duplicate address detection ends.
<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- wakeAddressWaits -->

After more than one minute, `ze show doctor` reports the warning
`doctor-bgp-peer-awaits-address`. It names the peer, the address and the time when the
wait started. The gauge `ze_peer_address_wait` is 1 for as long as the peer waits.
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- addressWaitFinding -->

Two kinds of peers never wait for an address:

- a peer with `connection local ip auto`
- a member of a [dynamic peer group](#dynamic-peer-groups)
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- localAddressAllowsStart -->

### An established session that loses its address

When the address goes away without a commit, Ze does not end an Established session.
The session ends when TCP fails or when the hold time ends, and the peer then waits. If
the address returns before that, the session can continue.

Ze refuses a commit that removes the address while the peer still uses it. See
[An Address That BGP Still Uses](../config-reload/index.md#an-address-that-bgp-still-uses).
<!-- source: internal/component/bgp/reactor/peer_local_address.go -- awaitLocalAddress -->
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->

### If you know FRR or BIRD

Four things are different in Ze:

- Ze refuses a commit that removes an address a peer uses. FRR accepts it, and BIRD
  does not configure addresses.
- A peer whose local address is absent shows `idle` with the reason `address-wait`.
  FRR, and BIRD in multihop mode, show Active and try again and again. Ze tries nothing
  until the address is there.
- An Established session does not end when its local address is lost. It ends when TCP
  fails or the hold time ends. BIRD in direct mode ends it at once when the neighbor is
  in no connected subnet any more.
- A commit that moves an address to another interface, or changes its prefix length,
  restarts the sessions that use it. FRR, and BIRD in multihop mode, do not. See
  [Which Changes Interrupt a Session](../config-reload/index.md#which-changes-interrupt-a-session).
<!-- source: docs/architecture/bgp/interface-event-reactions.md -- FRR 10.7.1 and BIRD 3.4.1 facts of 2026-12-24 -->

## What a refused neighbor reads

When Ze refuses a BGP connection, it sends the NOTIFICATION Cease / Connection Rejected
(code 6, subcode 5) and then closes the connection. The neighbor reads it when:

- no peer and no dynamic group accepts its address
- it connected to another local address or port than the peer names
- the peer has `connection local accept false`
- the peer waits for its local address
- an operator shut the peer down, or a prefix limit holds it down
- another connection of the same peer replaced this one

Ze closes without a NOTIFICATION while it stops, and when a session took the connection
and could not use it. A neighbor with a wrong TCP MD5 password usually reads nothing,
because the kernel drops its packets before Ze sees a connection.

On this router, the log has a warning with the code `doctor-bgp-inbound-refused` and the
reason. Ze logs at most one a minute for each peer, and one a minute for all unknown
addresses together. A refusal over the TCP MD5 password is always logged.
<!-- source: internal/component/bgp/reactor/inbound_refusal_diagnostic.go -- refuseInbound, inboundOutcome.tellsNeighbor, reportInboundRefused, reportUnknownInbound -->

## TTL security and the path to a peer

For each peer to which Ze sends with TTL 255 (`ttl max`, or `ttl set 255`), Ze
adds a host route to the kernel. It is a copy of the path to that peer at that
moment, and it does not follow a later change of the path. When you
add, change or remove another peer, a peer keeps its route, with one exception: a
peer in the subnet of an interface whose route does not go straight to that
interface gets a new one.

| Situation | What to do |
|-----------|------------|
| The path to a multi-hop peer changed, and packets to it still use the old next hop | Delete the peer and commit, then add it again and commit. This ends its session. A restart of Ze does the same for every peer |
| The subnet of a directly connected peer moved to another interface, and packets to it still leave through the old one | The same: delete the peer and commit, then add it again and commit, or restart Ze. Ze also corrects this at the next commit that adds, changes or removes another peer with TTL security. In each case the new interface must be up |
| A directly connected peer does not establish, because its interface was down when Ze started or when you added the peer: `ip route get <address>` shows a gateway, such as the one of the default route | Bring the interface up, then do the same as in the row above |
| The log says that a route to an IPv6 peer has metric 1, which the GTSM route needs | Another route to exactly that address is there already. Give it a higher metric or distance: `ip -6 route show exact <address>/128` shows it. Ze never replaces it. Until then, ICMP errors to that peer leave with the default hop limit |
| A static route to exactly the address of an IPv6 peer with TTL security | Give it a distance above 1, or the kernel cannot hold both routes. The default, 10, is correct |
| The log says that a link-local address names no interface | Write the Linux name of the interface after the address of the peer, as in `fe80::1%eth0`, or after its `local ip`. One address on two interfaces is two peers, and then at least one of them needs the interface in its own address, because Ze refuses two peers with the same `remote ip`. `fe80::1` with a `local ip` on `eth1`, such as `fe80::2%eth1`, and `fe80::1%eth1` are one neighbor, so Ze refuses the two together, also with two remote ports. Each peer has its own route and its own `ze_gtsm` rule, and the rule of one does not judge the packets of the other. Without the interface the peer has neither |
| The log or `ze show doctor` says that no rule protects a link-local peer, or applies to the range of a group, whose interface is a number, as in `fe80::1%3` | No interface had that index when Ze published the rules. `ip link show` lists the indexes. Write the name of the interface instead, because an interface that is made again gets another index |
| You gave an interface another name, and a link-local peer, or the local address of a group, is written with the old one | Write the new name and commit. Until then no `ze_gtsm` rule matches the packets of that peer or group. Ze removes the host route that the peer had under the old name at that commit, or when you remove the peer |
| You removed `bgp` | A running Ze removes that instance's routes and `ze_gtsm` rules at that commit (and withdraws `ze_gtsm` when the last instance's GTSM rules are removed). `ze show doctor` reports what it could not remove, with the command that does |
| You removed `bgp` while Ze was stopped | Nothing removes what the last run left. Run `ip -4 route flush table <table-id> proto 249; ip -6 route flush table <table-id> proto 249` (`main` for the default instance, or the instance's table number), then `nft delete table inet ze_gtsm` if that table is there |

<!-- source: internal/component/gtsm/route_linux.go -- applyHopLimitRoutes, installHopLimitRoute, occupiedRouteError -->
<!-- source: internal/component/gtsm/link_local_linux.go -- peerLink, peerOnLink, leaving -->
<!-- source: internal/component/gtsm/gtsm.go -- fromLink, unnamedLinks -->
<!-- source: internal/component/gtsm/doctor.go -- unsettledDiagnostics, unnamedLinkDiagnosticInInstance, removeRoutesCommand -->
<!-- source: internal/component/bgp/plugin/register.go -- withdrawStoppedKernelState -->

## Address families

The engine provides IPv4 and IPv6 unicast and multicast. Plugins register VPN, EVPN, FlowSpec, labeled-unicast, BGP-LS, MVPN, RTC, MUP, VPLS, and SR Policy families. The current encode, decode, and route-configuration status is maintained on the [BGP protocol page](../../features/bgp-protocol/index.md).

Each enabled family requires an explicit prefix limit. Set it from expected operational volume rather than accepting a migration default. A full-table peer and a customer announcing one aggregate should not share the same limit.

## Exchange SRv6 routes

For an SRv6 service, agree on the service address family and the
Segment Routing domain with the peer operator. The egress router must
already handle the Service SID (segment identifier). On the ingress
router, make sure the local routing table has an IPv6 route that covers
the SID. An Established BGP session alone cannot establish that the
router can reach the SID.
<!-- source: internal/component/bgp/plugins/rib/rib_next_hop.go -- candidateSRv6SIDResolved -->
<!-- source: internal/component/sysrib/sysrib.go -- srv6SIDResolvable, resolvedFibEntry -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- Linux SEG6 encapsulation -->

### Permit the Prefix-SID attribute

Start with a [configured peer](#minimal-peer) and enable the family
that carries your service. This example uses IPv6 unicast over an EBGP
session inside the same SR domain. On an existing peer, add only the
two Prefix-SID settings to its `session` block. Keep its AS numbers,
families, prefix limits and import and export policies in place.

```ze
bgp {
    router-id 192.0.2.1
    peer pe1 {
        connection {
            local { ip 2001:db8::1 }
            remote { ip 2001:db8::2 }
        }
        session {
            asn { local 65000; remote 65001; }
            family { ipv6/unicast { prefix { maximum 1000 } } }
            accept-srv6-prefix-sid true
            propagate-srv6-prefix-sid true
        }
        filter {
            import { final accept }
            export { final accept }
        }
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- accept-srv6-prefix-sid, propagate-srv6-prefix-sid -->

The first setting lets Ze accept the attribute from that peer. The
second lets Ze send it to the peer. Leave both unset on EBGP sessions
outside the domain. IBGP needs neither setting. If a forwarded route
loses its Service SID, also check whether the next hop changed.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- accept-srv6-prefix-sid, propagate-srv6-prefix-sid -->
<!-- source: internal/component/bgp/reactor/forward_prefix_sid.go -- prefixSIDAllowedTo, applyEgressPrefixSIDNextHop -->

Validate and [reload](../config-reload/index.md) the configuration. Have the
peer advertise a test service prefix. Replace `pe1` with the peer name.

```bash
ze cli -c "show bgp peer | limit name pe1 | capabilities"
ze cli -c "show rib bgp | limit peer pe1 | received"
ze cli -c "show rib bgp | hidden"
ze cli -c "show rib"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/plugins/help/help_ai.go -- printRIBPipeline -->
<!-- source: internal/component/bgp/plugins/rib/rib_pipeline_bestfact.go -- hiddenReason -->

Check the negotiated family and look for the prefix in the received
routes. If `hidden-reason` is `srv6-sid-unresolvable`, find the missing
IPv6 locator route in the underlay. Restore it and check the hidden
routes again. Bypassing the BGP check with `ignore true` still leaves
the forwarding check in place. See [SRv6](../../features/srv6/index.md) for
per-family exceptions and explicit Service SID advertisements.
<!-- source: internal/component/bgp/plugins/rib/doctor_codes.go -- codeDoctorBGPSRv6SIDUnresolvable -->
<!-- source: internal/component/bgp/plugins/rib/rib_srv6_resolvability_config.go -- srv6SIDResolvabilityIgnoredLocked -->
<!-- source: internal/component/sysrib/sysrib.go -- srv6SIDResolvable, resolvedFibEntry -->

### Advertise an SR Policy with an SRv6 binding SID

An SR Policy has its own address family. Choose `ipv4/sr-policy` or
`ipv6/sr-policy` to match the policy endpoint. An SRv6 binding SID
always takes an IPv6 address, even for an IPv4 endpoint. This lab
example advertises a policy for color 100 to an IBGP peer. Replace
the addresses and set a prefix limit appropriate to your lab.
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/register.go -- IPv4SRPolicy, IPv6SRPolicy -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/encode.go -- validateSRPolicyEndpoint -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/config.go -- parseConfigRoute -->

```ze
bgp {
    peer pe1 {
        connection {
            local {
                ip 192.0.2.1
            }
            remote {
                ip 192.0.2.2
            }
        }
        session {
            asn {
                local 65000
                remote 65000
            }
            router-id 192.0.2.1
            family {
                ipv4/sr-policy {
                    prefix {
                        maximum 100
                    }
                }
            }
        }
        update {
            attribute {
                next-hop 192.0.2.1
            }
            nlri {
                ipv4/sr-policy add distinguisher 0 color 100 endpoint 192.0.2.9 preference 100 binding-sid srv6 2001:db8::b5
            }
        }
    }
}
```
<!-- source: test/parse/srpolicy-binding-sid-srv6.ci -- IPv4 policy endpoint with an IPv6 binding SID -->

After applying the example, check that both peers negotiated
`ipv4/sr-policy`. On the receiving peer, look for color 100 and
endpoint `192.0.2.9`. Check forwarding separately. Receiving a policy
establishes that BGP delivered it.
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/config.go -- parseConfigRoute -->
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/encode.go -- EncodeRoute -->

## Exchange accumulated IGP metrics

Use the Accumulated IGP Metric (AIGP) when neighboring ASes share an
administrative domain and agree on the meaning of a path cost. Ze enables
AIGP on IBGP sessions and disables it on EBGP sessions by default. Leave it
disabled at the boundary with an unrelated network.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container aigp, leaf enabled -->
<!-- source: internal/component/bgp/reactor/config_aigp.go -- AIGPEnabled -->

This example enables AIGP on an EBGP peer called `internal-edge` inside
that domain. For an existing peer, merge only `aigp { enabled true; }`
into the session. Keep its addresses, AS numbers, families and import
and export policy.

```ze
bgp {
    router-id 192.0.2.1
    peer internal-edge {
        connection {
            local { ip 192.0.2.1 }
            remote { ip 192.0.2.2 }
        }
        session {
            asn { local 65000; remote 65001; }
            family { ipv4/unicast { prefix { maximum 1000 } } }
            aigp { enabled true; }
        }
        filter {
            import { final accept }
            export { final accept }
        }
    }
}
```
<!-- source: internal/component/bgp/config/aigp_binding_test.go -- aigpDeliveryConfig -->
<!-- source: internal/component/bgp/reactor/config_aigp.go -- applyAIGPSettings -->

If the commit reports a missing feed for AIGP selection, check
[message bus delivery](#message-bus-delivery). When you explicitly enable
AIGP, Ze checks that the selected RIB receives updates and session state
from every peer.
<!-- source: internal/component/bgp/config/bus_requirements.go -- checkExplicitAIGPRequirements -->

Ask the other router to send a test prefix with a known metric. Use
`ze cli -c "show rib bgp | limit peer internal-edge | received"` to
check that the route arrived. Inspect the selected path with
`ze cli -c "show rib"`. At the AIGP step, Ze compares the received
metric plus the interior cost to the next hop. The session setting
alone does not originate a metric. To restore the EBGP default, remove
the override.
<!-- source: internal/plugins/help/help_ai.go -- printRIBPipeline -->
<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- compareAIGP -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf originate -->

## Prefix limits are per family

Every leaf in the `prefix` container belongs to the family that holds it. The family that exceeded its maximum decides what happens next. Another family's value never applies.

```ze-routing-session
session {
    family {
        ipv4/unicast {
            prefix {
                maximum      1300000
                warning      1170000
                teardown         true
                idle-timeout      300
                reconnect       timer
            }
        }
        ipv6/unicast {
            prefix {
                maximum       300000
                teardown        false
            }
        }
    }
}
```

| Leaf | Type | Default | Description |
|------|------|---------|-------------|
| `maximum` | uint32 | required | Hard cap. Exceeding it stops the session with NOTIFICATION Cease / Maximum Number of Prefixes Reached. |
| `warning` | uint32 | 90% of `maximum` | Warning threshold. Logged and exported as a metric. |
| `teardown` | boolean | `true` | Stop the session on exceed. `false` keeps the session up, logs an error and drops each whole UPDATE that takes the count above `maximum`, its withdrawals included. |
| `count` | enum | `offered` | `offered` counts each announcement on the wire. `installed` counts the prefix set this family holds. Every family keeps that set whatever `count` says, and its size is the peer's `routes-received` in `show bgp peer`; `count` chooses only which number `maximum` judges. Exported as the `mode` label on count-derived prefix-limit Prometheus metrics (`ze_bgp_prefix_count`, `ze_bgp_prefix_ratio`, `ze_bgp_prefix_warning_exceeded`, `ze_bgp_prefix_maximum_exceeded_total`). |
| `idle-timeout` | uint16 | `0` | Seconds to wait before reconnect. The wait doubles on each repeat teardown, up to one hour. |
| `reconnect` | enum | see below | `never`, `backoff`, or `timer`. |

`reconnect` with no value means `timer` when `idle-timeout` is above zero, and
`never` when it is zero. With neither setting configured, the peer stays down
after a teardown. The peer commands report `state: idle`,
`peer-state: idle-hold`, and `state-reason: prefix-limit` until an operator
restarts it. `reason-detail` names the family, such as `ipv4/unicast`. A peer
waiting on a prefix reconnect timer reports the same reason and includes
`next-retry`. `ze show warnings` carries the prefix-hold warning for the
whole hold.
<!-- source: internal/component/bgp/reactor/peer_run.go -- holdDownAfterPrefixTeardown, run -->
<!-- source: internal/component/bgp/reactor/peer_reason.go -- stateReasonLocked -->

Both reconnect waits forget their history after a stable session. Ze waits 5 seconds before it redials a peer whose session failed, and doubles the wait after each new failure, up to 60 seconds. A `timer` wait doubles the same way, up to one hour. When a session stayed established for at least 60 seconds before it ended, the next wait starts again from 5 seconds, and the `timer` wait from `idle-timeout`. A session that ends sooner keeps the longer wait, so a peer that flaps is still slowed down. A teardown you request and an inbound connection from the peer still redial at once.

<!-- source: internal/component/bgp/reactor/peer_run.go -- run, cycleStayedEstablished -->

The teardown NOTIFICATION and the log line name the family that exceeded its maximum.

## Message bus delivery

Every BGP peer, BGP group, and configured plugin is a participant on Ze's message bus. With nothing written on a peer, each configured plugin automatically receives and sends the messages it registered for, and `show config running | implied` shows those defaults beside what you wrote.

Write a `bus { ... }` block on a peer or group only when you want to override defaults — to narrow allowed message names, restrict which endpoints receive the peer's events (`send { to [ ... ]; }`), limit which endpoints may address the peer (`receive { from [ ... ]; }`), or filter by message tags:

```ze
bgp {
    router-id 192.0.2.1;
    peer transit-a {
        connection {
            local { ip 192.0.2.1; }
            remote { ip 192.0.2.2; }
        }
        session { asn { local 64500; remote 64501; } }
        filter {
            import { final accept; }
            export { final accept; }
        }
        bus {
            receive {
                allow [ bgp:update ];
                from  [ /bus/endpoint/bgp-rib ];
            }
            send {
                allow [ bgp:update bgp:state bgp:refresh ];
                to    [ /bus/endpoint/bgp-rib ];
            }
        }
    }
}
```

| Half | Meaning |
|------|---------|
| `receive` | Which messages and senders (`allow`, `from`, per-message `message <name>`) may address this peer. |
| `send` | Which messages and destinations (`allow`, `to`, per-message `message <name>`) this peer sends on the bus. |

`send > to` replaces the registered destination set whole (there is no add form); `none` sends to nobody. `receive > from` defaults to everybody; `none` accepts from nobody. On a group, each field is inherited item by item, and any field a member peer writes replaces that field from its group whole.

The peer uses `bgp:update` in both directions. The `send` and `receive` blocks select the direction. The BGP namespace also registers `bgp:open`, `bgp:notification`, `bgp:keepalive`, `bgp:refresh`, `bgp:state`, `bgp:negotiated`, `bgp:eor`, `bgp:raw`, `bgp:congested`, `bgp:resumed`, `bgp:rpki`, `bgp:listener-ready`, `bgp:update-notification`, `bgp:connected`, `bgp:fsm`, and `bgp:signal`. Plugins can register additional messages. For example, `bgp-rpki-decorator` sends `bgp:update-rpki`.
<!-- source: internal/component/bgp/plugins/rpki_decorator/register.go -- rpkiDecoratorSends -->

An operator command is not gated by a peer's `bus` block. The bus filter governs plugin and participant messages, while AAA checks the operator.

## ADD-PATH

ADD-PATH is configured per family. The peers must negotiate compatible send and receive modes before additional paths can be exchanged. See the [ADD-PATH guide](../add-path/index.md) for the mode matrix, path limits, and verification commands.

## BGP Role

RFC 9234 roles describe the business relationship between peers and let Ze enforce valid pairings and OTC handling. Configure roles deliberately on eBGP sessions. See the [BGP Role guide](../bgp-role/index.md) for valid peer pairs and policy effects.

## Session lifecycle

### Delay sending OPEN

Set `timer { delay-open 5; }` inside a peer to hold its local OPEN for up to five
seconds after TCP connects. An incoming OPEN releases the wait immediately;
otherwise timer expiry sends OPEN. The range is 0..240 seconds, and the default
zero keeps immediate OPEN transmission. The setting is inherited from BGP and
group blocks too.

While the wait runs, peer detail reports Connect or Active, not OpenSent. A
second connection waits for its OPEN before collision arbitration; it cannot
displace the held connection merely by connecting.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf delay-open -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- acceptOrReject -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision -->

With `connection { bfd { enabled true; strict true; } }` and strict mode
negotiated by both peers, an early OPEN sends Ze's OPEN but withholds KEEPALIVE
until BFD permits the session. `show bgp peer` reports a Connect or Active
DelayOpen BFD pending sub-state. A nonzero negotiated HoldTimer bounds that wait;
zero hold uses the configured BFD `hold-time` instead.
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- advanceAfterOpen -->
<!-- source: internal/component/bgp/fsm/delay_open.go -- EnterDelayOpenBfdUpPending -->


### Hold timer expiry

When the hold timer expires, Ze runs the full RFC 4271 Section 8.2.2 Event 10 action list. It sends NOTIFICATION Hold Timer Expired (error 4), releases the session resources, moves the FSM to Idle, and increases the ConnectRetryCounter.

Ze granted one reprieve on a hold expiry until 2026-08-03. That grace is removed. Event 10 does not permit it, and worst-case dead-peer detection falls from two hold times to one. A daemon whose CPU is saturated now drops sessions that the grace used to keep.

ConnectRetryCounter is mandatory session attribute 2 of RFC 4271 Section 8. Read it as `connect-retry-counter` in `show bgp peer | limit name <name>`, or as the `ze_bgp_connect_retry_counter` gauge. It is a gauge and not a counter, because the RFC resets it to zero on an operator start and on an operator stop.

### A second OPEN is refused

An OPEN that arrives while the connection is already in Established or OpenConfirm is refused with NOTIFICATION Finite State Machine Error (error 5), subcode 2 in OpenConfirm or 3 in Established (RFC 6608). Ze does not process it, so a peer cannot rewrite the negotiated capability set of a live session. The `ze_bgp_open_in_established_total` counter names the peer that tried.

### The session always ends when the read loop ends

Every exit from the read loop ends the session and closes the connection. An import policy teardown, an OPEN that fails to unpack, an OPEN the validator rejects, and a local capability parse error each close the socket and mark the peer down. A peer marked up with a dead socket cannot happen through these paths.

### BGP Identifier validation (RFC 6286)

Ze answers an OPEN with Bad BGP Identifier when the identifier is zero, and when the identifier equals its own and the peer is internal. The same identifier from an external peer is accepted, which is what Section 2.2 requires.

Both checks now run for a dynamic peer. A dynamic peer has no configured remote AS when the OPEN arrives, so Ze reads the AS the peer advertises in its 4-octet AS capability (RFC 6793). A peer that advertises no such capability is judged on its My AS field.

The AS-wide uniqueness claim of Section 2.1 reads the same value. A 4-byte-AS speaker sends AS_TRANS (23456) in My AS, so every such peer used to claim in one shared bucket, and two peers in genuinely different 4-byte ASes that share an identifier collided. Section 2.1 scopes uniqueness per AS and licenses no such rejection.

## Verify the session

For the [minimal peer](#minimal-peer), look for an established session with
`transit-a` in AS 64496. Ask the other router to advertise a test prefix.
If Ze runs `bgp-rib`, check for that prefix in the received routes.

```bash
ze cli -c "show bgp peer | limit name transit-a"
ze cli -c "show rib bgp | limit peer transit-a | received"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderKeys, ribProviderViews -->

If the peer stays down, check [the BGP connection](../production-diagnostics/index.md#1-bgp-session-wont-establish).
If the session is established but the prefix is missing, check
[received routes and import policy](../production-diagnostics/index.md#3-bgp-routes-not-received).

### More ways to inspect peers

The short form `show bgp peer transit-a` also selects the peer by name.

```console
ze cli -c "show bgp peer transit-a"
ze cli -c "show bgp peer"
ze cli -c "show bgp | summary"
ze cli -c "show bgp peer | limit ip 192.0.2.1"
ze cli -c "show bgp peer | limit asn 64496"
ze cli -c "show bgp peer | limit name transit-a | capabilities"
ze cli -c "show rib bgp | status"
ze cli -c "show rib bgp | limit peer transit-a | pre-policy"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->

Use `| limit ip` to select peers by remote IPv4 or IPv6 address.
If two sessions share that address, both appear. Add `| limit name transit-a`
to keep only the session named `transit-a`.
<!-- source: internal/component/bgp/plugins/cmd/peer/session_facts.go -- selectSessionFactPeers, filterSessionFactPeers -->

To see all peers in remote AS 64496, use `| limit asn 64496`.
To see the peer named `as65001`, use `| limit name as65001`.
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes, peerLimitSelectors -->

Use `show bgp peer | limit family <afi/safi>` to inspect all peers configured for one address family, including down sessions. To reset sessions in bulk, use `request bgp reset all`, `request bgp reset external <afi> <safi>`, or `request bgp reset peer-group hard|soft in|out|both <group> <afi> <safi>`.
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, parseLimitFamilies -->
<!-- source: internal/component/bgp/plugins/cmd/peer/yang/ze-bgp-reset-cmd.yang -- request > bgp > reset -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go -- show -->

Check that:

1. The session is Established.
2. The negotiated families match the intended configuration.
3. Prefix counts remain below the configured limits.
4. Capabilities such as ADD-PATH, Graceful Restart, and BGP Role were negotiated rather than merely configured locally.
5. `show warnings` and `show errors` are clean.

If the session is down, run `show bgp peer | limit name transit-a | json` and read
`state-reason`. For example, `connect-refused` includes the socket error and
the deadline while Ze waits to retry. `operator-shutdown` includes the
message supplied when the hold began, when one was supplied.
`address-wait` means that [no interface has the peer's local address](#a-peer-whose-local-address-is-absent),
and `reason-detail` names the address.
`filter-data-wait` means that an import filter does not have the data to judge
the peer's routes yet, so Ze brings up no session. `reason-detail` says what is
missing and the command that fetches it. The peer starts by itself once the
data is there. If the neighbor connects meanwhile, Ze keeps the connection and
sends its OPEN when the data arrives. After the neighbor's own OPEN it waits at
most 30 seconds, then closes the connection without a NOTIFICATION, and the
neighbor connects again. When the wait lasts more than one minute, `show doctor`
reports `doctor-bgp-peer-awaits-filter-data` with the same reason and command.
The gauge `ze_peer_filter_data_wait` is 1 for as long as the peer waits.
A commit can add such a filter to a running peer, or make the filter need other
data, for example another `session irr as-set`. An Established session stays up.
Ze asks the filter once more just before each new session is Established. When the
filter has no data for the peer, the session ends with Cease / Other Configuration
Change, and the peer then waits. The commit does not wait for the filter's answer.
With a hold time of 3 to 4 seconds and a filter plugin that answers slowly, that last
question can end in Hold Timer Expired instead, and the neighbor connects again.
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- awaitFilterData, awaitSessionFilterData, filterWaitFinding, setFilterWaitLocked -->
<!-- source: internal/component/bgp/reactor/session_filter_wait.go -- filterHoldBound, filterHoldExpired, holdKeepaliveForFilterLocked, endUnfiltered -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- handleBgpOverview, buildBgpOverviewResponse -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- addPeerDetailFields -->
<!-- source: internal/component/bgp/reactor/peer_reason.go -- stateReasonLocked -->

If the daemon reports `doctor-bgp-peers-not-started` in `show doctor`, read
the configured family, the peer list and the editor command in the finding.
Correct the family or load its decoder, then commit. The accepted correction
starts eligible peers. Run `show doctor` again to confirm that the finding
cleared.
<!-- source: internal/component/bgp/reactor/register_doctor_runtime.go -- peersNotStartedFinding -->
<!-- source: internal/component/bgp/reactor/doctor_snapshot.go -- Reactor.doctorSnapshot -->
<!-- source: test/plugin/doctor-bgp-cold-family.ci -- SSH peer correction and cleared doctor finding -->

## Stop and restore the lab session

Use only the [local two-peer lab](../quickstart/index.md#local-two-peer-lab).
If you tried the import filter, [restore the original policy](../bgp-policy/index.md#restore-the-import-policy).
Start with [both prefixes present](../quickstart/index.md#verify-a-session-and-received-routes).

In the same shell as the checks, disable the BGP session to r2 on r1.
Both Ze daemons keep running.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "request peer r2 disable lab test"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/admin.go -- handlePeerDisable -->
<!-- source: internal/component/bgp/reactor/peer_admin.go -- Peer.Disable, holdAdminDown -->

Inspect r1 after the session closes.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show bgp peer | limit name r2 | json"
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "show rib bgp | received"
```
<!-- source: internal/component/bgp/plugins/cmd/peer/fields.go -- addPeerStateFields -->
<!-- source: internal/component/bgp/plugins/cmd/rib/show_rib_provider.go -- ribProviderViews -->

Look for `state` of `idle`, `state-reason` of `operator-shutdown` and
`reason-detail` of `lab test`. The route `198.51.100.0/24` from r2
disappears. The [policy exercise](../bgp-policy/index.md#reject-one-prefix-on-r1)
removes the same route while the session stays established.
<!-- source: internal/component/bgp/reactor/peer_reason.go -- stateReasonLocked -->
<!-- source: internal/component/bgp/plugins/rib/rib.go -- applyPeerTransitionLocked -->
<!-- source: test/plugin/peer-admin-shutdown.ci -- operator shutdown and reason detail -->
<!-- source: examples/quickstart/r2.conf -- advertised prefix -->

Release the hold on r1.

```bash
ZE_SSH_PASSWORD=lab ./ze cli --remote 127.0.0.1:2221 --user lab -c "request peer r2 enable"
```
<!-- source: internal/component/bgp/reactor/peer_admin.go -- Peer.Enable -->

Repeat the [session and route checks](../quickstart/index.md#verify-a-session-and-received-routes).
Wait for the session to establish and both prefixes to return.
If either check fails, [inspect the lab logs](../quickstart/index.md#if-a-check-fails).
Then [stop both daemons](../quickstart/index.md#stop-and-keep-or-remove-the-lab).

## Related guides

- [Configuration](../configuration-model/index.md) covers syntax and the full configuration model.
- [BGP policy](../bgp-policy/index.md) covers import, export, and redistribution.
- [BGP resilience](../bgp-resilience/index.md) covers route refresh, restart, in-memory reconnect replay, and reflection.
- [Route injection](../route-injection/index.md) covers on-demand announcements.


## Related features

### Segment Routing over IPv6

- [Jump to Segment Routing over IPv6](https://ze-software.net/release/master/guides/bgp-peering/#exchange-srv6-routes)
- [Segment Routing over IPv6 overview and evidence](https://ze-software.net/release/master/features/#feature-segment-routing)
- [Check the session](https://ze-software.net/release/master/guides/bgp-peering/#verify-the-session)
- [BGP policy](https://ze-software.net/release/master/guides/bgp-policy/)
- [Control the FIB](https://ze-software.net/release/master/guides/configuration-model/#fib-programming)
- [SRv6 capabilities](https://ze-software.net/release/master/features/srv6/)


### Native BGP Engine

- [Native BGP Engine overview and evidence](https://ze-software.net/release/master/features/#feature-bgp)
- [BGP session down](https://ze-software.net/release/master/guides/production-diagnostics/#1-bgp-session-wont-establish)
- [Limit received prefixes](https://ze-software.net/release/master/guides/bgp-peering/#prefix-limits-are-per-family)
- [Exchange AIGP metrics](https://ze-software.net/release/master/guides/bgp-peering/#exchange-accumulated-igp-metrics)
- [Configure graceful restart](https://ze-software.net/release/master/guides/graceful-restart/)
- [How BGP works in Ze](https://ze-software.net/release/master/features/bgp-protocol/)


### Dynamic BGP Peers

- [Jump to Dynamic BGP Peers](https://ze-software.net/release/master/guides/bgp-peering/#dynamic-peer-groups)
- [Dynamic BGP Peers overview and evidence](https://ze-software.net/release/master/features/#feature-dynamic-peers)
- [Route server](https://ze-software.net/release/master/guides/route-reflection/#a-route-server-without-per-peer-entries)


## Browse

- [All guides](https://ze-software.net/release/master/guides/)
