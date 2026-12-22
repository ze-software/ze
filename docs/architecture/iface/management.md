# Interface Management

ze creates, deletes and configures its own interfaces through netlink. The
config model is YANG, the operator surface is `ze interface`, and the monitor
sees every management change with no extra wiring.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- interface-physical, interface-unit -->
<!-- source: internal/component/iface/cli/main.go -- CLI dispatch -->
<!-- source: internal/plugins/iface/netlink/manage_linux.go -- link create, delete, address management -->

## Two layers, not one flat list

The schema separates physical properties from logical ones, which mirrors the
JunOS IFD and IFL model:

| Layer | Holds |
|-------|-------|
| interface | MTU, description, disable |
| unit | addresses, VLAN, VRF, sysctl |

Interface kinds are grouped type-first (ethernet, dummy, veth, bridge,
loopback), aligned with VyOS. Each kind is its own YANG list, so a kind can
carry its own constraint. A veth requires a peer name, and a flat interface
list cannot state that.

A VLAN unit creates a real OS subinterface named `<parent>.<vlan-id>`. A
non-VLAN unit above 0 is logical grouping only: its addresses go on the parent.

Validation happens at the YANG layer, so an invalid MTU, an out-of-range VLAN
ID or an unknown interface kind is rejected before any netlink call.

The resolved schema includes only kinds available on the running OS. For
example, `xfrm` and `pppoe-client` are declared by the interface module with
`ze:os "linux"`, so they are absent on macOS. The MTU regression test walks
every interface list in that resolved schema, requires an MTU leaf without a
default on each, and fails if it finds no lists. A newly registered kind is
therefore covered without adding its name to a test inventory. The test also
checks that `parseIfaceEntry` leaves an omitted MTU at zero.

## Name validation is a security control, not a length check

An interface name reaches a `/proc/sys/net/ipv4/conf/<name>/` path, so a name
is restricted to alphanumeric characters, hyphen and dot. Length alone
(IFNAMSIZ is 15) does not stop path traversal.

<!-- source: internal/component/iface/config_sysctl.go -- name validation and sysctl writes -->

The VLAN composite name can exceed IFNAMSIZ when the parent name is long.
Validation checks the combined name, not the parent alone.

## Sysctl writes go through an overridable root

The sysctl root is a variable, not the literal `/proc/sys`. A unit test
redirects writes to a temporary directory, so it needs neither root nor
`/proc`.

`accept_ra` must be `2`, not `1`, when `forwarding` is true. With `1` the
kernel ignores Router Advertisements on a forwarding interface. Neither setting
states this on its own.

## Partial creation is cleaned up

If `LinkSetUp` fails after `LinkAdd` succeeded, the created interface is
deleted. Without that, a failed apply leaves a down interface behind and they
accumulate.

## Address origin comes from the kernel

ze does not run a Router Advertisement client. `addrOrigin()` maps the
`IFA_F_*` flags the kernel reports to `AddrInfo.Origin`, which is one of
static, slaac, temporary or dynamic. ze classifies what the kernel
autoconfigured and rides the existing coalesced netlink monitor. `AddrInfo`
also carries the valid and preferred lifetimes, and both reach `show interface`
JSON and the address event stream with no new surface.

<!-- source: internal/plugins/iface/netlink/slaac_linux.go -- addrOrigin -->
<!-- source: internal/component/iface/iface.go -- AddrInfo -->

`InterfaceInfo.DADReported` says whether a flagless IPv6 address completed
DAD: it is true from the kernel backend, and false from a backend that reads
addresses but no DAD outcome (VPP) and wherever `AddressesRead` is false. A
reader MUST NOT take a flagless address as unique where it is false. A nil
`Stats` means the counters were not read, never zero counters.
<!-- source: internal/component/iface/iface.go -- InterfaceInfo -->

A manually added IPv6 address with a finite valid and preferred lifetime has
`IFA_F_PERMANENT` clear, so it is flag-equivalent to a SLAAC address. An
integration test classifies `origin=slaac` against the real kernel with no
radvd and no RA daemon.

## RA options the kernel hands up

The netlink monitor also joins `RTNLGRP_ND_USEROPT`. For every Router
Advertisement the kernel accepts (its `accept_ra` lets it process the RA,
`ndisc_router_discovery` in `net/ipv6/ndisc.c`), the kernel sends each option
it does not consume itself (RDNSS, DNSSL, Prefix Information, PREF64) as one
`RTM_NEWNDUSEROPT` message. The monitor emits each as an
`(interface, nd-user-option)` event carrying the device name, the RA's source
address and the option bytes as received. It reads that socket on a goroutine
of its own, apart from the link, address and neighbor loop, so the subscriber
may do its one registry write on it.

The interface component consumes the RDNSS options: a unit with `accept-ra`
set above 0, and an enabled pppoe-client whose `ipv6 accept-ra` is above 0
(matched by its session device, which the dialer names after the client),
gets an `ra` resolver record (`docs/features/dns-resolver.md`,
"Where the router's servers come from"). The other option types have no
consumer yet.
<!-- source: internal/plugins/iface/netlink/nduseropt_linux.go -- decodeNDUserOpt, readNDUserOpts, handleNDUserOpt -->
<!-- source: internal/component/iface/ra_rdnss.go -- raRDNSS.handle, raRDNSS.setTargets, raRDNSS.targetFor -->

## Carrier events are queued per interface, never dropped

The event bus dispatches a subscriber synchronously on the emitter's goroutine,
and for a link event that goroutine is the netlink monitor's own read loop. A
subscriber that does netlink API work there stops the loop, and the kernel-side
subscription queue overflows behind it. So the `up`, `down`, `router-discovered`
and `router-lost` subscribers do no work at all: each pushes onto a queue, and
one worker goroutine does every route call.

The queue holds ONE pending entry per subject: an interface for a carrier
transition, an (interface, router) pair for a router transition. A second push
for a subject that is still pending replaces the first. Nothing the consumers
read is lost by that, because they act on the state a subject ended in, and the
memory it costs is bounded by the number of subjects with an unconsumed event.

The replaced design was a 16-deep channel with a `default:` branch that dropped
the event when the buffer was full. A config commit was exactly when it filled,
because the commit holds the lock the worker takes across DHCP client stop and
start. The route handlers are idempotent by their recorded metric state, which
is what makes them safe against a duplicate event and helpless against a missing
one: a dropped `up` after an applied `down` left the default route at
`route-priority + 1024` with the link up, and nothing read live carrier state
afterwards to repair it.

Two things read live carrier state now. The worker applies the queued final
state, and a resync compares the recorded metric state against the interface
list the rate tracker already dumps every second, moving a route only where the
two definitely contradict each other. A recorded state of "unknown" is not a
contradiction: a DHCP lease sets it on every renewal, and repairing it would
re-install the route the client has just installed.

## Restoring configured IPv6 addresses

Linux can remove IPv6 addresses when a device is taken administratively down.
Once the device is back up, Ze uses the rate tracker's existing interface scan
to find missing static IPv6 addresses on enabled units. The worker rechecks
the device before adding the missing addresses and waits for any interface
configuration transaction to finish. DHCPv6 and SLAAC still manage their own
addresses. An administrative bounce needs no configuration reload.

<!-- source: internal/component/iface/static_ipv6.go -- restoreStaticIPv6, restoreIPv6Prefixes -->

## The resolver fan-out discards the oldest, never the newest

A second subscriber reads the same three events: the logical-name resolver. It
invalidates its cached binding for every logical name the device backs, then
fans a `LinkEvent` out to that name's subscribers. Among them are the IS-IS, OSPF,
OSPFv3, LDP and VRRP transports, the router-advertisement sender, and the
flow-export sampling worker, which resolves the name again at each event.

It does no I/O either, for the same reason. Until 2026-08-22 it asked the
backend for the device's hardware MAC on every `up` and `appeared` event, so a
freshly appeared device could reach a mac/match binding it had never been bound
to. That was a plugin round-trip on the read loop wherever the backend is not
the kernel. It now reaches those bindings without the MAC: an appearing device
wakes every mac/match name that does not currently know its device, and each
woken consumer re-resolves and gets the same answer. The set is empty in the
steady state, because a successful resolve caches its binding.

Its per-subscriber sends stay non-blocking, so a subscriber that falls behind
loses an event rather than stalling the read loop. WHICH event it loses is the
guarantee. `sendLatest` discards the OLDEST event buffered for that subscriber
and delivers the new one, so the state an interface ENDED in always arrives.
The subscriber is then late by the middle of a burst, and never left believing
the wrong final state. Each discard is counted in
`ze_iface_resolver_events_dropped_total`, labelled with the logical name.

The direction is load-bearing, and a per-consumer audit is what it replaces.
Three consumers re-attempt on a timer (30 seconds for the IS-IS, OSPF and
OSPFv3 rescans, 5 seconds for the LDP discovery retry) and VRRP recomputes
readiness on every wake-up, so for those four a lost event costs latency. The
router-advertisement sender does not: `Sender.onLinkEvent` records a down in
`state.linkDown`, and its timer branch returns without rearming while that flag
is set, so the next `up` is the only thing that can restart advertisements.
Discarding the newest stopped advertisements on that interface for the life of
the process. Note also what the audit missed: it counted five subscribers when
the tree held six. One guarantee at the producer is what the next subscriber
inherits without anyone re-deriving it.

The two rescans are also narrower than "recompute from a full listing".
`RescanInterfaces` re-opens an enabled circuit that is closed. It never closes
one, and it reads no carrier state, so it repairs a lost `up` and not a lost
`down`. A circuit left open on a down link is then closed by the protocol's own
adjacency timer, which is the same outcome as a link that dies with no
notification at all.

<!-- source: internal/component/iface/link_queue.go -- the queue, the worker and the carrier resync -->
<!-- source: internal/component/iface/register.go -- the subscribers that push and the handlers the worker calls -->
<!-- source: internal/component/iface/resolve.go -- onLinkEvent, sendLatest, logicalsForLocked and the discard counter -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- Sender.onLinkEvent, state.linkDown and the timer branch that does not rearm -->
<!-- source: internal/plugins/isis/transport/transport.go -- rescanInterval, RescanInterfaces -->
<!-- source: internal/plugins/ldp/register.go -- ldpInterfaceRetry, waitForInterface -->
<!-- source: internal/component/plugin/server/engine_event.go -- EmitEngineEvent dispatches subscribers on the caller's goroutine -->

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| Vendored `vishvananda/netlink` `Bond` and `BondSlave` expose `Mode`, `XmitHashPolicy`, `LacpRate`, `MinLinks`, `AdSelect`, `AdActorSysPrio`, `Primary`, `PrimaryReselect`, `FailOverMac`, `Miimon`, `UpDelay`, `DownDelay`, `BondSlave.State`, `MiiStatus`, `LinkFailureCount`, `PermHardwareAddr`, `AggregatorId`, `AdActorOperPortState`, and `AdPartnerOperPortState`, while omitting `IFLA_BOND_AD_LACP_ACTIVE` and leaving `parseBondData` `IFLA_BOND_AD_INFO` as an unimplemented `TODO`. | vendor/github.com/vishvananda/netlink/link.go NewLinkBond, vendor/github.com/vishvananda/netlink/link_linux.go addBondAttrs, vendor/github.com/vishvananda/netlink/link_linux.go parseBondData, vendor/github.com/vishvananda/netlink/link_linux.go parseBondSlaveData | verified: read vendored netlink link.go and link_linux.go in this checkout | 2026-12-21 |
| Ze's runtime kernel profile (`deploy/kernel/runtime/runtime.config` and `deploy/kernel/runtime/runtime.require`) currently omits `CONFIG_BONDING` (built kernel `7.3.0-ze` records `# CONFIG_BONDING is not set`), whereas `CONFIG_BRIDGE`, `CONFIG_VETH`, `CONFIG_DUMMY`, `CONFIG_VLAN_8021Q`, `CONFIG_WIREGUARD`, and `CONFIG_XFRM_INTERFACE` are built in (`=y`). | deploy/kernel/runtime/runtime.config, deploy/kernel/runtime/runtime.require | verified: inspected deploy/kernel/runtime/ and /boot/config-7.3.0-ze | 2026-12-21 |
| Linux 7.3 UAPI (`include/uapi/linux/if_link.h`) defines `IFLA_BOND_AD_LACP_ACTIVE` (29, `u8`: `0`=passive, `1`=active), `IFLA_BOND_AD_INFO_*` (aggregator, num_ports, actor_key, partner_key, partner_mac), and `IFLA_BOND_SLAVE_*` (state, mii_status, link_failure_count, perm_hwaddr, queue_id, ad_aggregator_id, ad_actor_oper_port_state `u8`, ad_partner_oper_port_state `u16`, prio, actor_port_prio, ad_churn_actor_state, ad_churn_partner_state), and defines no netlink attribute for per-member LACPDU packet counters. | https://github.com/torvalds/linux v7.3 include/uapi/linux/if_link.h | verified: read /usr/include/linux/if_link.h lines 1490-1557 on kernel 7.3.0-ze | 2026-12-21 |
| In Linux bonding (`drivers/net/bonding/`), `bond_enslave` copies the first slave's MAC onto a bond whose address type is `NET_ADDR_RANDOM` (`bond_set_dev_addr` -> `NET_ADDR_STOLEN`), preserves the bond MAC when subsequent slaves are appended or an explicit MAC is set (`NET_ADDR_SET`), and sets `IFF_NO_ADDRCONF` after `dev_close` so enslaved slaves carry no active IPv6 link-local; `bond_3ad_set_carrier` checks `__agg_active_ports(active) < bond->params.min_links` so carrier-up non-collecting slaves do not satisfy `min_links`; `bond_options.c` permits live updates to `xmit_hash_policy`, `min_links`, `ad_actor_sys_prio`, `primary`, `primary_reselect`, and `miimon`, requires `BOND_OPTFLAG_IFDOWN` for `lacp_rate`, `lacp_active`, and `ad_select`, and requires `BOND_OPTFLAG_NOSLAVES` for `mode` and `fail_over_mac`. | https://github.com/torvalds/linux v7.3 drivers/net/bonding/bond_main.c bond_enslave, https://github.com/torvalds/linux v7.3 drivers/net/bonding/bond_3ad.c bond_3ad_set_carrier, https://github.com/torvalds/linux v7.3 drivers/net/bonding/bond_options.c bond_opts | verified: proven on rebuilt Ze runtime kernel 7.3.0-ze (CONFIG_BONDING=y) in QEMU via TestBondKernelCapProbeIntegration, TestBondLACPPeerAndMinLinksIntegration, TestBondStaticModesAndReloadFlagsIntegration, and TestBondMACAndLinkLocalIntegration | 2026-12-21 |
| On Linux 7.3.0-ze (`CONFIG_BONDING=y`), `bond_changelink` accepts live `IFLA_BOND_AD_ACTOR_SYS_PRIO` (attr 24) updates with ACK 0, while `bond_fill_info` omits `IFLA_BOND_AD_ACTOR_SYS_PRIO` (24), `IFLA_BOND_AD_USER_PORT_KEY` (25), and `IFLA_BOND_AD_ACTOR_SYSTEM` (26) from `RTM_NEWLINK` `IFLA_INFO_DATA` dumps. | internal/plugins/iface/netlink/bond_integration_linux_test.go TestBondStaticModesAndReloadFlagsIntegration | verified: observed raw RTM_NEWLINK IFLA_INFO_DATA attrs in QEMU on kernel 7.3.0-ze | 2026-12-21 |
| Linux v7.3 adds the l3mdev routing rule at priority 1000 when the first VRF device of a network namespace is created: for IPv4 and IPv6, and for the IPv4 and IPv6 multicast rules when the kernel is built with several multicast tables for that family. It never adds the rule again in that namespace, and the deletion of a VRF device never removes it. | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_add_fib_rules, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_newlink, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_dellink | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 takes a running interface down and up again when it joins or leaves a VRF device, and the deletion of a VRF device does so to every member. The master is set or cleared first, while the interface still runs, and only then is the interface taken down. It refuses `lo`, another VRF device, and an interface that is already in a VRF. | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c cycle_netdev, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_add_slave | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| When an interface joins a VRF, Linux v7.3 moves the local and connected routes of its addresses to the VRF table and drops every other route over the interface. Its global IPv6 addresses are lost when it goes down, unless `keep_addr_on_down` is set. | https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst, https://github.com/torvalds/linux v7.3 net/ipv6/addrconf.c addrconf_ifdown | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 accepts a new IPv4 route through a gateway only when it finds the gateway on a connected network. It looks in the table of the route first, unless that is the main table, and then by the routing rules. When the route names a member of a VRF, the lookup by the rules uses the table of the VRF, and both lookups accept only a route over that member. When the route names the VRF device, that lookup also uses the table of the VRF, but a miss can go on to the main table. When the route names no device, the lookup by the rules ends in the main table. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_check_nh_v4_gw, https://github.com/torvalds/linux v7.3 net/ipv4/fib_trie.c fib_lookup_good_nhc, https://github.com/torvalds/linux v7.3 net/ipv4/fib_rules.c __fib_lookup, https://github.com/torvalds/linux v7.3 net/l3mdev/l3mdev.c l3mdev_update_flow | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 looks up the gateway of a new IPv6 route in the table of the route first, and then by the routing rules with the device the route names. A route it finds over another device is refused with "no route to host". | https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_route_check_nh, https://github.com/torvalds/linux v7.3 net/ipv6/fib6_rules.c fib6_lookup | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| When an interface goes down, Linux v7.3 deletes the IPv4 routes over it. When it comes up again the kernel adds the routes of its addresses, and no other route. Loss of carrier alone deletes no route. The kernel also deletes the routes over an interface that joins or leaves a VRF, and over one that loses its last IPv4 address. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_netdev_event, https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_inetaddr_event, https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_sync_down_dev | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Once Linux v7.3 has found the gateway of a new IPv4 route on a connected network, it accepts the route when the interface is up. When that interface has lost its carrier, it accepts the route too and marks it link-down (`RTNH_F_LINKDOWN`). When the interface is not up, it refuses the route with "network is down". `fib_check_nh_v4_gw` is the same in v6.12. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_semantics.c fib_check_nh_v4_gw, https://github.com/torvalds/linux v6.12 net/ipv4/fib_semantics.c fib_check_nh_v4_gw | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| For a packet received on a member of a VRF, Linux v7.3 compares the input interface of a routing rule with the VRF device, not with the member. The netfilter prerouting hook sees the packet twice, first with the member and then with the VRF device, and the input hook sees the VRF device. | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip_rcv, https://github.com/torvalds/linux v7.3 net/core/fib_rules.c fib_rule_match | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| The nftables match `fib daddr type` with no interface flag treats a packet of a VRF member by kernel version. In Linux v6.12 and v6.15 it knows no VRF, and finds the addresses of the default instance only. From v6.16, and in v7.3, it looks in the table of the VRF. With the flag for the input interface, all of them find an address of the VRF only when that interface holds it, and not when another member does. For a packet of an interface in no VRF, all of them read the local table. | https://github.com/torvalds/linux v6.12 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.12 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v6.15 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.16 net/ipv4/netfilter/nft_fib_ipv4.c nft_fib4_eval_type, https://github.com/torvalds/linux v6.16 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c __inet_dev_addr_type | verified: read in the Linux v6.12, v6.15, v6.16 and v7.3 sources, not run | 2026-12-22 |
| In Linux v7.3 `raw_l3mdev_accept` is 1 by default, so a raw socket bound to no device receives the packets of every VRF. `tcp_l3mdev_accept` and `udp_l3mdev_accept` are 0 by default. | https://github.com/torvalds/linux v7.3 net/ipv4/raw.c, https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A TCP MD5 key set in Linux v7.3 without an interface index matches a peer in any VRF, so a socket bound to a VRF device needs no other form of the option. | https://github.com/torvalds/linux v7.3 net/ipv4/tcp_ipv4.c __tcp_md5_do_lookup | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 cannot change the table of a VRF device: the VRF driver has no change operation, and the kernel answers such a request with "operation not supported". | https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_link_ops, https://github.com/torvalds/linux v7.3 net/core/rtnetlink.c rtnl_changelink | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a socket bound to a device holds the index of that device, and the deletion of the device does not change it. A device made again with the same name gets a new index, so the socket stays bound to the device that is gone. | https://github.com/torvalds/linux v7.3 net/core/sock.c sock_bindtoindex_locked, https://github.com/torvalds/linux v7.3 net/core/dev.c dev_index_reserve | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| When an interface joins or leaves a VRF, Linux v7.3 keeps its IPv4 addresses and sends no netlink address message for them. | https://github.com/torvalds/linux v7.3 net/ipv4/devinet.c inetdev_event, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c cycle_netdev | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A VLAN device of Linux v7.3 follows the state of its parent in deferred work, which reads the state of the parent when it runs. A parent that is down and up again before the work runs leaves the VLAN device up. A parent that stays down takes the VLAN device down with it, and up again when the parent is up. The VLAN device keeps its own master when its parent joins a VRF. | https://github.com/torvalds/linux v7.3 net/8021q/vlan.c vlan_device_event, https://github.com/torvalds/linux v7.3 net/8021q/vlan_dev.c vlan_dev_work | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a network device has at most one master, whatever its kind (a bridge, a bond or a VRF device). A second one is refused with "device or resource busy". | https://github.com/torvalds/linux v7.3 net/core/dev.c __netdev_upper_dev_link | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| The rule for the local table that Linux v7.3 adds at priority 0, for IPv4 and IPv6, is not a permanent rule. It can be deleted, and added again at another priority. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_rules.c fib_default_rules_init, https://github.com/torvalds/linux v7.3 net/ipv6/fib6_rules.c fib6_rules_net_init, https://github.com/torvalds/linux v7.3 net/core/fib_rules.c fib_delrule | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A lookup of Linux v7.3 that finds no route in the table of one routing rule continues with the next rule. An unreachable route ends the lookup, and the sender of a forwarded packet gets an ICMP unreachable message. The kernel's VRF guide gives an unreachable default route at metric 4278198272 for this purpose: any other default route of the table wins over it. | https://github.com/torvalds/linux v7.3 net/core/fib_rules.c fib_rules_lookup, https://github.com/torvalds/linux v7.3 net/ipv4/route.c ip_error, https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 `CONFIG_NET_VRF` can be built in or be the module `vrf`. It depends on `CONFIG_NET_L3_MASTER_DEV`, on `CONFIG_IP_MULTIPLE_TABLES` and, in a kernel with IPv6, on `CONFIG_IPV6_MULTIPLE_TABLES`. | https://github.com/torvalds/linux v7.3 drivers/net/Kconfig NET_VRF, https://github.com/torvalds/linux v7.3 net/l3mdev/Kconfig NET_L3_MASTER_DEV | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| A VRF of Linux v7.3 acts on layer 3 and above only. Programs and protocols of layer 2, such as LLDP, work on a member as on any other interface. | https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a socket bound to a member of a VRF, or to the VRF device, receives a packet that arrives on that member. A socket bound to no device receives it only when the l3mdev value of its protocol is 1. The same address and port can be open once in a VRF and once outside it. IPv6 neighbour discovery (router and neighbour solicitations and advertisements, and redirects) is the exception: the packet stays on the member, so a raw socket bound to no device receives it whatever the value, and a socket bound to the VRF device does not. | https://github.com/torvalds/linux v7.3 include/net/inet_sock.h inet_bound_dev_eq, https://github.com/torvalds/linux v7.3 net/ipv4/inet_connection_sock.c inet_csk_get_port, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip6_rcv, https://github.com/torvalds/linux v7.3 include/linux/ipv6.h inet6_sdif, https://github.com/torvalds/linux v7.3 Documentation/networking/vrf.rst | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| In Linux v7.3 a raw IPv6 socket bound to a member of a VRF receives the packets that arrive on that member, neighbour discovery included, with `raw_l3mdev_accept` 0. | https://github.com/torvalds/linux v7.3 net/ipv6/raw.c raw_v6_match, https://github.com/torvalds/linux v7.3 include/linux/ipv6.h inet6_iif, https://github.com/torvalds/linux v7.3 include/net/inet_sock.h inet_bound_dev_eq | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 sends a link message (`RTM_NEWLINK`) when a device gets or loses its master. | https://github.com/torvalds/linux v7.3 net/core/rtnetlink.c rtnetlink_event, https://github.com/torvalds/linux v7.3 net/core/dev.c NETDEV_CHANGEUPPER | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 looks the outer packet of a GRE, GRETAP, IPIP, SIT or IPv6 tunnel up by the underlay device and the mark the tunnel names, that of a WireGuard interface by no device but its mark, and that of a VXLAN interface by its underlay device and the mark of the inner packet. A VRF the tunnel or WireGuard interface itself is in has no part in that lookup. | https://github.com/torvalds/linux v7.3 include/net/ip_tunnels.h ip_tunnel_init_flow, https://github.com/torvalds/linux v7.3 net/ipv4/ip_tunnel.c ip_tunnel_xmit, https://github.com/torvalds/linux v7.3 net/ipv6/sit.c ipip6_tunnel_xmit, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_tunnel.c ip6_tnl_xmit, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_gre.c, https://github.com/torvalds/linux v7.3 net/ipv4/udp_tunnel_core.c udp_tunnel_dst_lookup, https://github.com/torvalds/linux v7.3 drivers/net/wireguard/socket.c send4 | verified: read in the Linux v7.3 source, not run. An IPv6 tunnel with the flag `IP6_TNL_F_USE_ORIG_FWMARK`, which Ze does not set, takes the inner packet's mark too | 2026-12-22 |
| Linux v6.12 and v7.3 look the outer packet of a tunnel-mode IPsec SA up with mark 0 when the SA has no output mark, whatever the mark of the inner packet. An SA with an output mark uses that mark, with the bits of the inner packet's mark outside its mask. | https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_policy.c xfrm_bundle_create, https://github.com/torvalds/linux v6.12 net/xfrm/xfrm_policy.c xfrm_bundle_create, https://github.com/torvalds/linux v7.3 net/ipv4/xfrm4_policy.c __xfrm4_dst_lookup, https://github.com/torvalds/linux v6.12 net/ipv4/xfrm4_policy.c __xfrm4_dst_lookup, https://github.com/torvalds/linux v7.3 net/ipv6/xfrm6_policy.c xfrm6_dst_lookup, https://github.com/torvalds/linux v6.12 net/ipv6/xfrm6_policy.c xfrm6_dst_lookup, https://github.com/torvalds/linux v7.3 include/net/xfrm.h xfrm_smark_get | verified: read in the Linux v6.12 and v7.3 sources, not run. Ze sets no output mark (`internal/component/ike/dataplane/xfrm_linux.go`, `xfrmStateFromParams`) | 2026-12-22 |
| Linux v6.12 and v7.3 keep the mark of a packet that a virtual device passes back into the receive path of the same network namespace: over a veth pair, from a bridge, a macvlan, a VRF device or the loopback device, and for the inner packet of a GRE, IPIP, IPv6 or VXLAN tunnel or of IPsec. The mark goes when the packet crosses to another network namespace, and always when it leaves a WireGuard interface. | https://github.com/torvalds/linux v7.3 net/core/skbuff.c skb_scrub_packet, https://github.com/torvalds/linux v6.12 net/core/skbuff.c skb_scrub_packet, https://github.com/torvalds/linux v7.3 include/linux/netdevice.h ____dev_forward_skb, https://github.com/torvalds/linux v6.12 include/linux/netdevice.h ____dev_forward_skb, https://github.com/torvalds/linux v7.3 net/core/dev.c __dev_forward_skb, https://github.com/torvalds/linux v7.3 drivers/net/veth.c veth_forward_skb, https://github.com/torvalds/linux v6.12 drivers/net/veth.c veth_forward_skb, https://github.com/torvalds/linux v7.3 net/bridge/br_input.c br_pass_frame_up, https://github.com/torvalds/linux v7.3 drivers/net/macvlan.c macvlan_handle_frame, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip_rcv, https://github.com/torvalds/linux v7.3 drivers/net/loopback.c loopback_xmit, https://github.com/torvalds/linux v7.3 net/ipv4/ip_tunnel.c ip_tunnel_rcv, https://github.com/torvalds/linux v7.3 net/ipv4/ip_tunnel_core.c __iptunnel_pull_header, https://github.com/torvalds/linux v7.3 net/ipv6/ip6_tunnel.c __ip6_tnl_rcv, https://github.com/torvalds/linux v7.3 drivers/net/vxlan/vxlan_core.c vxlan_rcv, https://github.com/torvalds/linux v7.3 net/xfrm/xfrm_input.c xfrm_input, https://github.com/torvalds/linux v7.3 drivers/net/wireguard/queueing.h wg_reset_packet | verified: read in the Linux v6.12 and v7.3 sources, not run. `skb_scrub_packet` clears the mark only when the two devices are in different namespaces, and WireGuard calls it as if they were. A VXLAN interface with group policy takes the mark from the VXLAN header, and an IPsec SA can set one | 2026-12-22 |
| The nftables match on the kind of the input device (`meta iifkind`) of Linux v6.12 and v7.3 finds `vrf` for every VRF device. For a device with no link operations, such as many network cards, the match fails. It needs no kernel option of its own. | https://github.com/torvalds/linux v7.3 net/netfilter/nft_meta.c nft_meta_get_eval_kind, https://github.com/torvalds/linux v6.12 net/netfilter/nft_meta.c nft_meta_get_eval_kind, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_link_ops, https://github.com/torvalds/linux v6.12 drivers/net/vrf.c vrf_link_ops | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| When a match of an nftables rule fails, Linux v7.3 leaves that rule and evaluates the next rule of the chain. A packet that meets `return` in a chain it reached by `jump` goes on with the rule after the jump. | https://github.com/torvalds/linux v7.3 net/netfilter/nf_tables_core.c nft_do_chain | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| For an address on an interface that is up, Linux v7.3 also takes as its own the IPv4 broadcast address of the prefix, when the prefix is shorter than /31, and, on an interface that forwards, the IPv6 subnet-router anycast address of a prefix shorter than /127. | https://github.com/torvalds/linux v7.3 net/ipv4/fib_frontend.c fib_add_ifaddr, https://github.com/torvalds/linux v7.3 net/ipv6/addrconf.c addrconf_join_anycast | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| For an IPv6 multicast address (`ff00::/8`) the nftables match `fib daddr type` of Linux v6.12 and v7.3 gives the type multicast, never local. Both versions look a received IPv6 multicast packet up by the routing rules with its mark, and accept only a route over the interface it arrived on. So a marked neighbour solicitation can take a default route of the table of its mark, and is then forwarded and not received. For a packet of a VRF member the kernel sets the route from the table of the VRF before it reads the routing rules, so a mark has no part in it. It reads the rules only when that table has no route for the group over the member; the kernel puts `ff00::/8` over each multicast-capable member in that table. An IPv4 multicast packet is handled before the routing rules. | https://github.com/torvalds/linux v6.12 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v7.3 net/ipv6/netfilter/nft_fib_ipv6.c __nft_fib6_eval_type, https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_route_input, https://github.com/torvalds/linux v7.3 net/ipv6/route.c ip6_rt_init_dst, https://github.com/torvalds/linux v7.3 drivers/net/vrf.c vrf_ip6_input_dst, https://github.com/torvalds/linux v7.3 net/ipv4/route.c ip_route_input_rcu | verified: read in the Linux v6.12 and v7.3 sources, not run | 2026-12-22 |
| Vendored `vishvananda/netlink` `Rule` has no field for the l3mdev attribute of a routing rule, and `RuleList` drops the attribute, so a listed l3mdev rule reads as a rule with no table. | vendor/github.com/vishvananda/netlink/rule.go Rule, vendor/github.com/vishvananda/netlink/rule_linux.go RuleList | verified: read in the vendored source of this checkout | 2026-12-22 |
| The name of a network device of Linux v7.3 holds 1 to 15 bytes: `IFNAMSIZ` is 16 and counts the terminating zero byte. The names `.` and `..`, and a name that holds `/`, `:` or white space, are refused. | https://github.com/torvalds/linux v7.3 include/uapi/linux/if.h IFNAMSIZ, https://github.com/torvalds/linux v7.3 net/core/dev.c dev_valid_name | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| Linux v7.3 makes the loopback device `lo` with each network namespace, so every namespace has one. A netlink request to delete it is refused with "operation not supported", because the device has no link operations, and it cannot move to another namespace. | https://github.com/torvalds/linux v7.3 drivers/net/loopback.c loopback_net_init, https://github.com/torvalds/linux v7.3 drivers/net/loopback.c gen_lo_setup, https://github.com/torvalds/linux v7.3 net/core/rtnetlink.c rtnl_delete_link | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
| The main route table of Linux v7.3 is table 254 (`RT_TABLE_MAIN`). | https://github.com/torvalds/linux v7.3 include/uapi/linux/rtnetlink.h RT_TABLE_MAIN | verified: read in the Linux v7.3 source, not run | 2026-12-22 |
