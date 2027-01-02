# Interface Management

Ze manages Linux network interfaces via pure netlink sockets (no iproute2 shell-outs).
JunOS-style two-layer model: physical interfaces with named logical units.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang — interface container -->
<!-- source: internal/component/iface/register.go — registration -->

Interface operation journals survive the inner operation commit. A later owner
failure or outer candidate-publication failure replays their original inverses;
whole-reload acceptance releases them through the acknowledged `config-complete`
callback. Config restoration also restores the active interface configuration
and reconciles its DHCP, PPPoE and Router Advertisement workers.
<!-- source: internal/component/iface/register.go -- runEngine -->

The `interface` plugin declares `DriftSubsystems: ["interface"]` at Stage 1 and
answers `OnDriftCheck` (`ze-plugin-callback:drift-check`) read-only by comparing
the last applied configuration (`desiredState`, configured non-zero MTUs, and
`desiredAddrs`) against `Backend.ListInterfaces()`, without mutating links,
addresses, or report-bus warnings.
<!-- source: internal/component/iface/drift.go -- checkIfaceDrift, configuredDriftMTUs -->
<!-- source: internal/component/iface/register.go -- runEngine -->

## Capability Table

| Category | Feature | Status | Priority |
|---|---|---|---|
| **Interface Types** | Ethernet (physical) | have | |
| | Dummy (virtual) | have | |
| | Veth pairs | have | |
| | Cross-connect (a pair of connected ports) | have | `veth` pairs on `kernel`, `pipe` pairs on `vpp` (untagged `pipe` pairs for ports and per-VLAN `pipe` pairs for `vlan-id` units; QoS maps/`class-of-service` on `vlan-id` units remain refused on `vpp`, while joining distinct `cross-connect` ports into a VPP `bridge` and terminating BGP/host listeners over unbridged `cross-connect` ports when `vpp.lcp.enabled` mirrors to the host netns via BVI-wrapped LCP TAPs are supported) <!-- source: internal/component/iface/cross_connect_apply.go -- applyCrossConnects --> <!-- source: internal/component/iface/cross_connect_vpp.go -- verifyCrossConnectVPP --> <!-- source: internal/plugins/iface/vpp/pipe.go -- CreateVeth, createXCVLANLocked, deletePipeLocked --> <!-- source: internal/plugins/iface/vpp/host_side.go -- EnsureHostSide --> |
| | Bridge (basic) | have | `kernel` and `vpp` (`CreateBridge` creates a VPP bridge domain with `Learn: true` + deterministic BVI loopback, adopting via `BridgeDomainDump` on reconnect; `stp true` and same-`cross-connect` loops refused on `vpp`) |
| | VLAN 802.1Q | have | |
| | VLAN 802.1p QoS maps (ingress/egress PCP-priority) | have | |
| | Class-of-service named profiles (802.1p, interface-level inheritance) | have | |
| | Loopback | have | |
| | Bonding / LACP | have | Kernel backend proven in QEMU on `7.3.0-ze` (`bond_integration_linux_test.go` and seven `test/plugin/iface-bond-*.ci` tests). VPP backend (`ze_vpp`) proven against VPP v26.06 by `TestVPPBondLACPDeployment` <!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember --> <!-- source: internal/plugins/iface/vpp/bond.go -- CreateBond, BondAddMember, BondDelMember, fillBondInfos --> |
| | VXLAN (a `tunnel` encapsulation, kernel and VPP) | have | <!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildVxlan --> |
| | GRE / GRETAP / IPIP / SIT tunnels | have | |
| | IP6GRE / IP6GRETAP / IP6TNL / IPIP6 tunnels | have | |
| | ERSPAN | missing | lower |
| | WireGuard (declarative peers, `$9$`-encoded keys) | have | |
| | MACsec | missing | lower |
| | MACVLAN | partial | Ze creates the MACVLAN device a VRRP group needs. There is no MACVLAN interface to configure |
| | Geneve | missing | lower |
| | PPPoE client (`pppoe-client`; the session device carries the configured name, so routes, firewall and NAT name it directly) | have | <!-- source: internal/component/l2tp/ppp/kernel/devppp_linux.go -- DevPPPSetup --> |
| | L2TPv3 | missing | lower |
| | WiFi | missing | lower |
| | XFRM (route-based IPsec, if_id) | have | |
| | VTI (legacy IPsec tunnel) | missing | lower |
| | QinQ (802.1ad) | missing | lower |
| **Logical Model** | Two-layer physical + unit | have | |
| | Unit 0 implicit | have | |
| | VLAN units create subinterfaces | have | |
| **Lifecycle** | Create (dummy, veth, bridge, VLAN, tunnel) | have | |
| | Delete | have | |
| | Auto-up on create | have | |
| | Admin state control (explicit up/down) | have | |
| | Interface rename | missing | lower |
| **Address Management** | Add/remove IPv4/IPv6 CIDR | have | |
| | DAD-aware monitoring | have | |
| | MAC address set/get | have | |
| | Gratuitous ARP on add | missing | medium |
| | Neighbor table (ARP/NDP) | have | Read with `show neighbor`. Static entries are not configurable |
| **DHCP** | DHCPv4 (RFC 2131, full DORA) | have | |
| | DHCPv6 (SARR, IA_NA, IA_PD) | have | |
| | Concurrent v4+v6 | have | |
| | Direct netlink link install | have | |
| | DHCPv4 address lifetime equals the lease, refreshed by every renewal; an infinite lease (0xffffffff) installs as infinite and is not renewed | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- v4AddressLifetime, installV4Lease, holdV4 --> |
| | DHCPv4 lease kept for as long as a server answers: RENEW unicast to the leasing server at every T1, REBIND broadcast to any server at T2, both retransmitted on the RFC 2131 Section 4.4.5 schedule (half the time left, at least 60 s); the address goes only when the lease expires. Deadlines count from the instant the REQUEST was sent | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- holdV4, extendV4, v4NextAttempt, v4LeaseFromAck --> |
| | DHCPv4 T1 and T2 from the server (options 58 and 59) when T1 < T2 < lease, otherwise the defaults (half and seven eighths of the lease) | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- v4LeaseTimers --> |
| | DHCPv4 DHCPNAK to a RENEW or REBIND removes the address and route and restarts DORA at once. The RENEW is sent from the leased address but its answer is read from the device, so a DHCPNAK the server broadcasts is seen as well as a DHCPACK it unicasts | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- extendV4 --> <!-- source: internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go -- newV4UnicastClient, v4UnicastConn --> |
| | DHCPv4 ACK without a lease time (option 51), or with 0, is refused: nothing is installed and DORA retries after 10 s; during a renewal it counts as no answer. The Warn names the server and says option 51 is missing | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- v4LeaseTime, logV4Refusal --> |
| | DHCPv4 DORA, RENEW and REBIND open their sockets on the kernel device the interface name resolves to (`os-name`, `mac/match`) | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- acquireV4, sendV4Extend --> |
| | DHCPv4 RENEW and REBIND carry the same client-id (option 61) and hostname (option 12) as the DORA REQUEST | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- v4ExtendRequest --> |
| | DHCPv4 lease registered as leased, so a commit keeps it; `iface-dhcp` refuses to run as an external plugin, because the registry is a same-process call | have | <!-- source: internal/plugins/iface/dhcp/register.go -- runDHCPPlugin --> |
| | Bus events (acquired/renewed/expired) | have | |
| | Config-driven (`dhcp { enabled true }`) | have | |
| | DHCPv4 and DHCPv6 on a VLAN unit: the client, the leased address and the default route are on the VLAN (`uplink.100`), not on its parent | have | <!-- source: internal/component/iface/register.go -- reconcileDHCP --> |
| | Default route from DHCP Router option; a failed install is retried while the lease is held (5 s, doubling to 60 s), and a renewal naming another router, or none, removes the old route | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- applyV4Route, installV4Route --> |
| | Route priority per unit (`route-priority`) | have | |
| | Link-down route deprioritization (metric + 1024) | have | |
| | IPv6 default route from RA with configurable metric (`route-priority` above 0 and `ipv6 accept-ra 2` both written) | have | |
| | Routes carry `proto 253` (`ze-iface`), so a teardown removes only its own | have | <!-- source: internal/plugins/iface/netlink/manage_linux.go -- AddRoute stamps rtm_protocol, RemoveRoute matches on it --> |
| | Learned default routes rank at metric 254, clear of a static route's metric | have | <!-- source: internal/component/iface/config.go -- defaultLearnedRouteMetric --> |
| | DNS from DHCP and from PPPoE IPCP (RFC 1877) into the in-memory resolver registry (and `resolv-conf-path` when configured off the appliance), tracked per lease and ordered DHCPv4, DHCPv6, PPP: a renewal or renegotiation without DNS, or a lease or session end, removes that lease's servers only | have | <!-- source: internal/component/config/system/resolv.go -- Resolvers --> |
| | Hostname in DHCPv4 (option 12) | have | |
| | Client-ID in DHCPv4 (option 61) | have | |
| | DHCPv4 flags bits 1 to 15 sent as zero, even when the server's OFFER or ACK sets them (RFC 2131 section 2) | have | |
| | NTP servers from DHCP (option 42), requested in every DHCPv4 message, because a server may send only the options a client asks for | have | <!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- v4RequestModifiers --> |
| | DHCPv6 proper Renew (not re-solicit) | have | |
| | DHCP relay | missing | lower |
| | DHCPv4 server (RFC 2131) on each `listen-interface`, with pools, static mappings and PXE options | have | <!-- source: internal/plugins/dhcpserver/register.go -- bindListeners, serveRequests --> |
| | DHCPv4 server: several subnets on one interface (`shared-network`), a static mapping in any subnet of the segment before any pool, new addresses from the subnet of the interface's primary address first; a listener answers only for the shared networks its interface is addressed in | have | <!-- source: internal/plugins/dhcpserver/segment.go -- resolveSegment, segment.discover --> |
| | DHCPv4 server identifier (option 54) is the interface's own address in the client's subnet, the interface's primary address for a relay-only subnet, or the `server-identifier` leaf while the interface holds it; a REQUEST naming any of the server's addresses on the segment is accepted (RFC 2131 section 4.1) | have | <!-- source: internal/plugins/dhcpserver/segment.go -- segment.serverID, segment.serverIDOwner --> |
| **Monitoring** | Netlink multicast (link + addr + neigh) | have | |
| | Virtual iface state detection | have | |
| | 11 bus topics, JSON payloads | have | |
| | Interface statistics/counters | have | |
| | Persistent counter tracking | missing | medium |
| **Per-Interface Tuning** | IPv4 forwarding | have | |
| | ARP filter / ARP accept | have | |
| | IPv6 autoconf (SLAAC), kernel backend only | have | |
| | IPv6 accept-ra (0/1/2), kernel backend only | have | |
| | IPv6 forwarding | have | |
| | Proxy ARP | have | |
| | ARP announce / ARP ignore | have | |
| | RPF / source validation (IPv4 `rp_filter` sysctl, plus VPP uRPF on backend vpp; IPv6 nftables fib lookup in `ip6 ze_iface_rpf`, kernel backend only) | have | See "Reverse-path check" |
| | TCP MSS clamping (v4+v6) | have | Firewall actions `tcp-mss` and `tcp-mss-clamp-to-pmtu`, not an interface leaf. See the [firewall guide](../../guides/firewall/index.md) |
| | Directed broadcast | missing | lower |
| **IPv6 Extended** | EUI-64 address generation | missing | medium |
| | DAD configuration (messages, accept) | missing | medium |
| | Custom interface identifiers | missing | lower |
| **Router Advertisement** | RA sender per unit (RFC 4861) | have | |
| | Prefix Information options for SLAAC | have | |
| | RDNSS resolver option (RFC 8106) | have | |
| | Router Solicitation answers with rate limit | have | |
| | Route Information option (RFC 4191), for the delegated prefix of a unit that numbers from one | have | One option per delegated prefix, with the delegation's remaining valid lifetime; see "Send loop" <!-- source: internal/plugins/iface/ra/advertiser.go -- build, withRoute --> <!-- source: internal/core/ndp/ra.go -- writeRouteInformation --> |
| | A LAN /64 from a DHCPv6 delegated prefix, with lifetimes bounded by the delegation (RFC 7084 L-2, RFC 9915 Section 6.3) | have | `ipv6 delegated-prefix <pppoe-client> { subnet-id; interface-identifier }`; the source must be a `pppoe-client` whose `dhcpv6` asks for a prefix (`docs/guide/pppoe.md`, "PPPoE client IPv6") <!-- source: internal/component/iface/delegated_prefix.go -- deriveDelegatedAddress, verifyDelegatedPrefixes, requestsDelegation --> <!-- source: internal/component/iface/delegated_consumer.go -- installDelegatedAddress --> |
| | CE Router Lifetime: 0 without a WAN default route or a prefix, and an immediate zero-lifetime RA when either is lost (RFC 7084 G-4, G-5, L-4) | have | Applies only to a unit with `delegated-prefix`; see "Send loop" <!-- source: internal/plugins/iface/ra/advertiser.go -- routerLifetime, urgent --> |
| **Traffic Mirroring** | Ingress/egress via tc mirred | have | |
| | Idempotent setup/cleanup | have | |
| | Traffic redirect (vs mirror) | missing | lower |
| **Traffic Control** | QoS / shaping | have | Configured under `traffic control`, not under `interface`. See [traffic control](../../guides/traffic-control/index.md) |
| | Policing | partial | VPP class policers, under `traffic control`. The kernel backend shapes and has no policer |
| | Queuing disciplines | have | HTB, HFSC, FQ, TBF, netem and others, under `traffic control` |
| **Migration** | Ordered move in one commit: stop the sessions, remove the address, add it, start the sessions | have | |
| | BGP readiness signaling | have | |
| | Per-phase rollback | have | |
| **BGP Integration** | Reactor subscribes to addr events | have | |
| | Listener start/stop on addr change | have | |
| | bgp/listener/ready publish | have | |
| **Bridge Features** | Create and bring up | have | |
| | STP | have | |
| | VLAN filtering | missing | medium |
| | Add/remove member ports | have | |
| | Multicast snooping | missing | lower |
| | Port isolation | missing | lower |
| | Ageing/forward delay/hello/max age | missing | lower |
| **Bonding** | Mode selection | have | `802.3ad`, `active-backup`, `balance-xor`, `broadcast`, `balance-rr` on kernel (`7.3.0-ze` QEMU) and VPP (`ze_vpp`, VPP v26.06) <!-- source: internal/component/iface/bond.go -- ParseBondMode --> |
| | Hash policy | have | Six policies on kernel; `layer2`, `layer2+3`, `layer3+4` on VPP (others refused) <!-- source: internal/component/iface/config_bond_verify.go -- verifyBondVPPHashPolicy --> |
| | LACP rate | have | `slow` (30 s) and `fast` (1 s), plus `lacp mode` (`active`/`passive`) on kernel and VPP; `system-priority` and `select` are kernel-only <!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond, container lacp --> |
| | MII monitoring | have | `miimon`, `up-delay`, `down-delay` on kernel (`7.3.0-ze` QEMU) <!-- source: internal/component/iface/config_bond_verify.go -- verifyBondDelayMultiple --> |
| | Min active links | have | `min-links` on kernel (`7.3.0-ze` QEMU) and checked by `doctor-iface-bond-degraded` <!-- source: internal/component/iface/doctor_bond.go -- evaluateBondHealth --> |
| | Member management | have | Unified Phase 2a release-before-enslave, admin-down before `LinkSetMaster`, enslaved-member skips on kernel; VPP detach/reattach, recreate, role guards, and `OnDrain` withdrawal <!-- source: internal/component/iface/config_bond_apply.go -- releaseRemovedAggregatorMembers, enslaveBondMembers, drainActiveBonds --> |
| **VRF** | Network instances (`network instance`) | have | On Linux with the `kernel` backend, and on `vpp` (`ze_vpp`). An instance has static routes, IS-IS, OSPF, and unicast BGP (each with per-instance `redistribute`, with `destination bgp` accepted when the instance configures `bgp`), policy routing, and BFD sessions of its own; on `kernel` (and on `vpp` when `vpp.lcp.enabled`, empty `vpp.lcp.netns`, `fib kernel`, and an LCP-shadowed interface hold), all seven remote management services (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus) can listen in it and outbound management clients (RADIUS, TACACS+, NTP, syslog, `system name-server`, `system irr`, `dns-resolver forward`, RPKI `cache-server`, and BMP sender `collector`) bind to a named instance via `network-instance` without falling back to `default`; top-level `firewall {}` rules match named instances (`input-network-instance`/`output-network-instance`) and enslaved member interfaces (`meta sdifname` and `ze_vrf_conntrack` zone isolation on `kernel`, and stateless per-instance ACLs bound solely to member interfaces on `vpp`). Default-only BGP plugins, non-unicast BGP families, and default-only services (REST, `bus hub`, `as112`, `geodns`, `dns-resolver` listeners, DHCP, TFTP, L2TP, BMP receiver) run in the default instance only. See [Network instances](../../guides/network-instances/index.md) <!-- source: internal/plugins/networkinstance/validate.go -- validateNetworkInstanceTree --> <!-- source: internal/plugins/networkinstance/dataplane.go -- networkInstanceDataPlane --> <!-- source: internal/component/firewall/conntrack_zones.go -- BuildVRFConntrackTables --> <!-- source: internal/plugins/firewall/nft/lower_linux.go -- lowerInputNetworkInstance, lowerInputInterfaceBranches --> <!-- source: internal/plugins/firewall/vpp/instance_acl.go -- expandChainACLTargets --> <!-- source: internal/plugins/isis/instance.go -- isisRuntime --> <!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime --> <!-- source: internal/component/bgp/reactor/instance.go -- instanceBGPConfig --> <!-- source: internal/component/bgp/config/instance_validate.go -- validateInstanceBGPBlocks --> <!-- source: internal/component/ssh/listener_open.go -- openListener --> <!-- source: internal/component/config/listener_instance.go -- RegisterListenerInstances --> <!-- source: internal/component/config/source_address.go -- SourceAddressRegistration.SupportsNetworkInstance --> |
| | Route table isolation | have | Each instance has a kernel table of its own, with its connected routes and the default route of its PPPoE session or IPv6 router. The router uses no DNS server learned there <!-- source: internal/component/iface/instance_route.go -- tableFor, InDefaultInstance --> |
| | Per-VRF address assignment | have | The addresses of an interface go with it into its instance <!-- source: internal/component/iface/instance_place.go -- placeInterfaces --> |
| | VRF-aware DHCP | missing | medium: a DHCP client on an interface of an instance is refused <!-- source: internal/component/iface/register_interface_use.go -- dhcpClientUses --> |
| | Commands for one instance | have | `show network instance <name> rib` is `show rib` for that instance, `show`/`clear network instance <name> isis` and `show`/`clear`/`request network instance <name> ospf` inspect or control IS-IS and OSPF in that instance, every BGP verb (`show`, `clear`, `request`, `monitor`, `update`, `create`, `delete`, `send`) accepts `network instance <name>` directly after the verb, and `route` and `route lookup` read its kernel table. A command that cannot answer for one is refused. See [Run a command in one instance](../../guides/network-instances/index.md#run-a-command-in-one-instance) <!-- source: internal/component/command/instance_line.go -- SplitInstance, AnswersInInstance --> <!-- source: internal/plugins/isis/instance.go -- isisRuntime.executeCommand --> <!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime.executeCommand --> <!-- source: internal/component/bgp/plugins/cmd/peer/instance.go -- effectiveInstance --> |
| **Gateway Redundancy** | VRRP / keepalived | have | |
| | Virtual MAC | have | |
| | State monitoring/failover | missing | medium |
| **Physical Layer** | Speed / duplex / autoneg | missing | medium |
| | Hardware offload (GRO/GSO/TSO/LRO) | have | `offload` on an ethernet interface, kernel backend |
| | Ring buffer sizing | missing | lower |
| | RPS / RFS | have | `offload rps` and `offload rfs`, kernel backend |
| | ethtool integration | partial | Offload features only |
| **Security** | 802.1X / EAPoL | missing | lower |
| | Storm control | missing | lower |
| **Configuration** | YANG model (all types + units) | have | |
| | Input validation (name, VLAN, MTU) | have | A `pppoe-client` key is the kernel device name, so it is 1 to 15 octets (IFNAMSIZ), starts with a letter, holds only letters, digits, `_`, `.` and `-`, and may not repeat the key of any other configured interface of any kind |
| **Platform** | Pluggable backend interface | have | |
| | Linux kernel backend (default) | have | |
| | YANG `backend` leaf (config-driven selection) | have | `backend vpp` starts the VPP component with the interface plugin. A build without `ze_vpp` refuses it when the config is validated, committed or booted, naming the leaf and the tag, rather than at apply |
| | VPP backend (ifacevpp, via GoVPP) | have | Built with `ze_vpp`. Implements lifecycle, addressing, `TableInstanceBackend` (`1000..1999` IPv4/IPv6 tables, `sw_interface_set_table`, address-preserving rebind, teardown, and dump reconcile), untagged and per-VLAN `pipe` `cross-connect` pairs, VPP bridge domains (BVI loopbacks, `BridgeDomainDump` adoption, member readback), VLANs, GRE/GRETAP/IPIP/VXLAN tunnels and WireGuard (with underlay table lookups in `fib vpp table-id` and `fwmark` refused as kernel-only), SPAN mirroring, LCP TAP pairs (with conditional Linux VRF mirroring and TAP enslavement), IPv4 uRPF, MPLS input, ResetCounters via `sw_interface_clear_stats`, `ListKernelRoutes` via `ip_route_v2_dump`, `RouteLookup` and `AddressIsLocal` via `IPRouteLookupV2` (across `default` via `fib vpp table-id` and named instances `1000..1999`), and `ListNeighbors` via `ip_neighbor_dump`. STP (`BridgeSetSTP` skipped when `BridgeSTPUnreported`, explicit `stp true` refused) and stats-socket readback remain unimplemented <!-- source: internal/plugins/iface/vpp/ifacevpp.go -- Backend implementation --> <!-- source: internal/plugins/iface/vpp/vrf.go -- EnsureInstanceTable, SetInterfaceTable --> <!-- source: internal/plugins/iface/vpp/pipe.go -- CreateVeth, deletePipeLocked --> <!-- source: internal/plugins/iface/vpp/bridge.go -- CreateBridge, deleteBridgeLocked, reconstructBridgeDomains --> <!-- source: internal/plugins/iface/vpp/fib_instance.go -- resolveInstanceTables --> <!-- source: internal/plugins/iface/vpp/tunnel.go -- CreateTunnel --> <!-- source: internal/plugins/iface/vpp/vxlan.go -- createVxlanTunnel --> <!-- source: internal/plugins/iface/vpp/wireguard.go -- CreateWireguardDevice --> <!-- source: internal/plugins/iface/vpp/mirror.go -- SetupMirror --> <!-- source: internal/plugins/iface/vpp/host_side.go -- EnsureHostSide --> |
| | macOS / Darwin | missing | lower |
| | FreeBSD / OpenBSD | missing | lower |
| | systemd-networkd | missing | lower |
| **Quality** | Context-wrapped errors | have | |
| | Panic recovery | have | |
| | Unit and integration tests | have | |

<!-- source: internal/component/iface/backend.go — Backend interface, RegisterBackend, LoadBackend -->
<!-- source: internal/component/iface/dispatch.go — package-level functions delegating to backend -->

Session providers that require a particular interface backend use
`RequireActiveBackend(name)`. It checks the selected name and returns the
matching backend under one lock; a missing or different selection is an error.
This prevents a reload between separate name and backend reads from mixing
different data planes. The returned backend remains subject to the existing
reload and close lifecycle.
<!-- source: internal/component/iface/backend.go -- RequireActiveBackend -->

A consumer whose resources belong to another data plane uses `OpenBackend(name)`
to obtain a separate owner from the registered factory. This does not replace or
close the active backend, change its generation, or start its monitor. The
consumer MUST close its owner after its dependent resources stop. L2TP uses this
for Linux PPP interfaces even when the interface configuration selects VPP.
<!-- source: internal/component/iface/backend.go -- OpenBackend -->

Kernel PPPoE preparation also owns an independent kernel backend. Each prepared
access opens its sessions through `AccessOwner.Open` and shares that backend
across them. The caller MUST stop admission and join its sessions. It MUST then
close the access and its backend.
<!-- source: internal/component/l2tp/pppoe/dataplane/access.go -- AccessOwner, preparedAccess.Open -->
<!-- source: internal/component/l2tp/pppoe/dataplane/kernel/prepare.go -- Prepare, kernelAccessOwner.Open, kernelAccessOwner.Close -->

<!-- source: internal/component/iface/iface.go — bus topics, payload types, InterfaceStats -->
<!-- source: internal/plugins/iface/netlink/manage_linux.go — CreateDummy, CreateVeth, CreateBridge, etc. -->
Under `interface backend vpp`, a `vxlan` tunnel makes Ze load
`vxlan_plugin.so` in the VPP it starts, and a `gre` or `gretap` tunnel
`gre_plugin.so`. An `ipip` tunnel needs no plugin, and a disabled tunnel loads
none. `ze doctor` reports a running VPP without the plugin as
`doctor-vpp-vxlan-plugin` or `doctor-vpp-gre-plugin`. The first such tunnel
restarts VPP
([VPP guide](../../guides/vpp/index.md#plugins-loaded-for-the-firewall-and-tunnels)).
<!-- source: internal/plugins/iface/vpp/register_startup.go -- init, vxlanPluginRequired, grePluginRequired -->
<!-- source: internal/plugins/iface/vpp/tunnel.go -- tunnelPluginAbsent -->

<!-- source: internal/plugins/iface/netlink/tunnel_linux.go — CreateTunnel for 8 tunnel kinds via Gretun/Gretap/Iptun/Sittun/Ip6tnl -->
<!-- source: internal/plugins/iface/netlink/wireguard_linux.go — CreateWireguardDevice (via netlink), ConfigureWireguardDevice and GetWireguardDevice (wgctrl) -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go — netlink multicast subscription -->
<!-- source: internal/plugins/iface/netlink/bridge_linux.go — bridge ports, STP over rtnetlink (IFLA_BR_STP_STATE) -->
<!-- source: internal/component/sysctl/backend_linux.go -- per-interface sysctl writes -->
<!-- source: internal/plugins/iface/netlink/mirror_linux.go — traffic mirroring via traffic control -->
<!-- source: internal/plugins/iface/vpp/ifacevpp.go — VPP Backend implementation (lazy GoVPP channel) -->
<!-- source: internal/plugins/iface/vpp/query.go — ListInterfaces/GetInterface/Get/SetMACAddress via SwInterfaceDump, IPAddressDump and SwInterfaceSetMacAddress -->
<!-- source: internal/plugins/iface/vpp/monitor.go — StartMonitor via WantInterfaceEvents + SubscribeNotification -->
<!-- source: internal/plugins/iface/vpp/naming.go — ze short name <-> VPP SwIfIndex bidirectional map -->
<!-- source: internal/plugins/iface/vpp/fib.go — RouteLookup via IPRouteLookupV2; ListKernelRoutes via ip_route_v2_dump over both v4 and v6 tables -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go — DHCPv4 worker -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_linux.go — DHCPv6 worker -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go — BGP integration -->

### Creating a device

Each apply creates the devices the config names: dummy, veth, bridge, tunnel,
wireguard, xfrm, and the VLAN of each unit with a `vlan-id`. Whether a device
exists is read before its create, never after, and it is read from the link
alone (`GetLink`), as are the MTU and admin state the undo puts back: a failed
address read cannot make a present device read as absent. Only the backend's
"no such device" answer is absence: a link read that fails (a socket that does
not open, ENOBUFS, a dump interrupted on every retry) fails the commit, naming
the device and `ze show interface | limit name <name> | extensive`, rather than reading as absent and
creating a present device again. A device that existed is kept,
and the undo of a failed apply leaves it in place. Once the commit is accepted, a
device that the config names is Ze's, whoever made it: a Docker bridge that the
config names is deleted by the commit that removes it from the config. The end of a
`commit confirmed` window leaves what was there before the window, but for what
somebody removed in the window
([a config that comes back](https://github.com/ze-software/ze/blob/main/docs/architecture/config/apply-ordering.md#a-config-that-comes-back)). Ze refuses a
device that another component of Ze made, and a WireGuard device whose keys, port or
peers are not those of the config
([what a refused commit leaves](https://github.com/ze-software/ze/blob/main/docs/architecture/config/apply-ordering.md#phases-2-and-5-for-bgp)).
<!-- source: internal/component/iface/adopted.go -- refuseTakeOver, refuseOwnedDevices --> A commit that gives a name to
another kind of interface deletes the old device and makes the new one; the changes that
no commit can make are refused with the command to type
([a config that comes back](https://github.com/ze-software/ze/blob/main/docs/architecture/config/apply-ordering.md#a-config-that-comes-back)).
<!-- source: internal/component/iface/name_takeover.go -- takenNames, refuseKindChange --> A create that fails for a
device that did not exist fails the commit, even when the backend left a
partial device behind, and the undo deletes only the devices the apply created.

<!-- source: internal/component/iface/config_apply.go — applyConfig create steps, interfaceExists -->
<!-- source: internal/component/iface/backend.go — Backend.GetLink -->

### Bond interface management

Ze manages bond and IEEE 802.3ad Link Aggregation Control Protocol (LACP)
interfaces under `interface bond <name>`. The kernel backend, config
verification, and Phase 2a apply logic are implemented. The `ze doctor` checks
are also implemented, and so are the [Prometheus metrics](../../guides/monitoring/index.md#bond-metrics):
the state of each bond, and its configured and active members. Unit tests,
`internal/plugins/iface/netlink/bond_integration_linux_test.go`, and seven
`test/plugin/iface-bond-*.ci` tests cover the kernel path on `7.3.0-ze`
(`CONFIG_BONDING=y`) in QEMU. The VPP backend (`backend vpp`,
`ze_vpp`) is implemented with `vpp.plugins.lacp`, `doctor-vpp-lacp`, LCP
pairing on bonds, member role guards, and `OnDrain` withdrawal on managed VPP
stops. `TestVPPBondLACPDeployment` proves an `802.3ad` bond against real VPP v26.06.
VPP takes the five modes. It hashes in `802.3ad` and `balance-xor` only, and in the
other three it uses the load balance of the mode.
<!-- source: internal/plugins/iface/vpp/bond.go -- mapVPPBondModeAndLB -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember -->
<!-- source: test/plugin/iface-bond-member-refused.ci -->

`list bond` accepts `mode` (`802.3ad` default, `active-backup`, `balance-xor`,
`broadcast`, `balance-rr`). It accepts `hash-policy` (`layer2+3` default,
`layer2`, `layer3+4`, and kernel-only `encap2+3`, `encap3+4`, `vlan+srcmac`).
It also accepts the `lacp` container (`rate`, `mode`, kernel-only
`system-priority`, and kernel-only `select`). Kernel-only link options are
`min-links`, `primary`, `primary-reselect`, `fail-over-mac`, `miimon`,
`up-delay`, and `down-delay`.

Verification refuses `mac match` on a bond, mode-mismatched options, and
`primary` absent from `member`. It also refuses `min-links` greater than the
configured member count, and `up-delay` or `down-delay` values that are not
multiples of `miimon`. It rejects non-Ethernet members and duplicate members
across bonds and bridges. Verification refuses member-local `mtu`, `mac address`,
and `unit` settings on enslaved Ethernet entries. It permits `mac match` and
`os-name` on those entries.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bond -->
<!-- source: internal/component/iface/config_bond_verify.go -- verifyBonds, verifyBondModeLeaves, verifyBondNumericBounds, verifyBondVPPHashPolicy, verifyBondMembers, verifyBondMemberOptions -->

During apply, Phase 1 creates new bonds before bridges. A bridge can then
enslave a bond on first apply. Phase 1 adopts existing `TypeBond` links and
skips `CreateBond`.

Phase 2a runs unified release-before-enslave ordering. It detaches removed bond
and bridge members first. Next, `applyBondReload` updates existing bonds. Then
`enslaveBondMembers` attaches bond members, and `enslaveBridgeMembers` runs
last. Phase 2, Phase 2c, Phase 3, and address installation skip enslaved bond
members. Before `LinkSetMaster`, `BondAddMember` calls `LinkSetDown` on the
member to flush any pre-existing link-local address.
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass bond creation and Phase 2a -->
<!-- source: internal/component/iface/config_bond_apply.go -- releaseRemovedAggregatorMembers, applyBondReload, enslaveBondMembers, bondMemberDevices -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- BondAddMember -->

Reload impact on the Linux kernel backend depends on the changed leaf:

| Changed parameter | Kernel reload action | Effect on bond and members |
|---|---|---|
| `hash-policy`, `min-links`, `lacp system-priority`, `primary`, `primary-reselect`, `miimon`, `up-delay`, `down-delay` | `live` | Updates attributes in place without admin-down or member release |
| `lacp rate`, `lacp mode`, `lacp select` | `ifdown` | Sets the bond admin-down, updates attributes, and restores admin-up. Members stay enslaved. |
| `mode`, `fail-over-mac` | `noslaves` | Releases enslaved members, sets the bond admin-down, updates attributes, and re-enslaves members |

<!-- source: internal/component/iface/config_bond_apply.go -- classifyBondReload, classifyBondSpecReload, runBondIfDownReload, runBondNoSlavesReload -->

The Linux backend reads bond and member state from raw rtnetlink `RTM_NEWLINK`
attributes (`IFLA_INFO_DATA` and `IFLA_INFO_SLAVE_DATA`) with zero `/proc`
reads. Those attributes include `IFLA_BOND_AD_LACP_ACTIVE` and slave LACP port
state flags. If the kernel refuses `IFLA_BOND_AD_LACP_ACTIVE` with `EINVAL` or
`EOPNOTSUPP`, `CreateBond` deletes the bond and returns an error.

On startup, the `kernelcap` probe checks `CONFIG_BONDING` inside a throwaway
network namespace. It emits `doctor-bond-unavailable` if the option is absent,
or `doctor-bond-unknown` if the probe cannot decide. At runtime, the
`iface-bond` doctor check emits `doctor-iface-bond-degraded` for any degraded
bond: absent device, down link with configured members, or fewer active members
than `min-links`. It also emits that code when active members are fewer than
configured members, or when an `802.3ad` member lacks `collecting` or
`distributing`.
<!-- source: internal/plugins/iface/netlink/bond_rtnetlink_linux.go -- bondInfoFromAttrs, bondSlaveInfoFromAttrs, formatLACPPortState -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, setBondLACPActive, lacpActiveUnsupportedError -->
<!-- source: internal/plugins/iface/netlink/kernelcap_linux.go -- bondInterfaceProbe, askBondInterface, classifyBondInterfaceProbe -->
<!-- source: internal/plugins/iface/netlink/register_doctor_codes.go -- codeDoctorBondUnavailable, codeDoctorBondUnknown -->
<!-- source: internal/component/iface/doctor_bond.go -- bondDoctorCheck, checkBondInterfaces, bondMemberIsActive -->
<!-- source: internal/component/iface/doctor_codes.go -- codeDoctorIfaceBondDegraded -->

### Writing only what differs

An interface in the config can name a device ze did not make and whose
settings already match, such as a Docker host bridge `docker0` with no `stp`
leaf. Each apply reads the device's current state and writes a link setting
only when the device holds another value, so an unprivileged ze applies such
a config: every one of these writes needs CAP_NET_ADMIN, even one that changes
nothing.

| Setting | Read from | Skipped when |
|---------|-----------|--------------|
| Bridge STP | `GetLink`, the bridge's `IFLA_BR_STP_STATE` | the bridge reports the state the `stp` leaf asks for (absent means off; kernel or user-space STP both count as on) |
| MTU | `GetLink` | the device holds the configured MTU (VLAN units already compared) |
| MAC address | `GetMACAddress` | the device holds the same address, whatever its spelling |
| Admin state | `GetLink`, the administrative state (`IFF_UP`), never the operational one | the device is administratively up, with or without a carrier |
| Bridge member | `GetLink` of the bridge and the port | the port is already a member of that bridge |
| VLAN QoS maps | `GetLink` of the VLAN | the VLAN holds maps that program the same translation (an entry at 0 equals an absent one) |
| `dhcp-auto` interface up | `GetLink` | the interface is administratively up |
| WireGuard keys and peers | `GetWireguardDevice` (wgctrl on kernel), when the device existed before the apply | the device holds the private key and fwmark, the listen port when the leaf is set, and exactly the enabled peers, each with the configured preshared key, endpoint, keepalive and allowed-IP set and nothing else (the write replaces the peer set, so an extra peer, a learned endpoint or a disabled peer still present is a difference; allowed IPs compare as masked prefixes in any order) |

A state that cannot be read is written, never taken for one that matches, and
a backend that does not report a setting (the VPP backend reports no STP state,
no QoS maps, and no WireGuard fwmark or preshared key) keeps writing it, except
for `BridgeSetSTP` when `stpHeld == BridgeSTPUnreported` under `backend vpp`,
which `applyConfigPass` skips (while `verifyBridgeSTPVPP` refuses explicit `stp true`
under `vpp`; `backend kernel` preserves the `BridgeSetSTP(..., false)` write). A
failed read of a device's link state is logged at warning and raised on the
report bus under `doctor-iface-state-unread`, so `show doctor` names the
device, the backend's answer and `ze show interface | limit name <device> | extensive`; a
later apply whose read of that device answers clears it. A failed read of a
WireGuard device's keys and peers is raised the same way under the subject
`<device> wireguard`, so the link read of the same device does not clear it.
On Linux the kernel answers a WireGuard read only to a process with
CAP_NET_ADMIN, as it does a write, so an unprivileged ze cannot read the
device: the read is reported and the write that follows fails with the
capability named. A privileged start over a device that already holds its
config no longer replaces its peers, which kept each peer's session. A backend that is not ready yet (the VPP
startup path) and a device the read does not find by its name are logged at
debug only, because the write that follows reports them. A skipped setting adds no step to the apply
journal, so a failed commit does not undo with a write what it did not change:
the bridge keeps its STP state and its ports, and a device that was up stays
up. A write that is needed still fails without CAP_NET_ADMIN, with the
capability named in the error.

Devices are still created on every apply, and a create refused for a device
that existed is ignored, as above.

<!-- source: internal/component/iface/config_apply_held.go -- linkFacts, logUnreadState, logUnreadStateAs, sameMAC, vlanQoSNeedsWrite, portInBridge, adminUpHeld, wireguardNeedsWrite, wireguardHolds -->
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass STP, MTU, MAC, QoS, admin and WireGuard steps -->
<!-- source: internal/plugins/iface/netlink/wireguard_linux.go -- GetWireguardDevice, deviceToSpec, buildWireguardConfig -->
<!-- source: internal/plugins/iface/vpp/wireguard.go -- GetWireguardDevice -->
<!-- source: internal/plugins/iface/netlink/bridge_linux.go -- bridgeSTPFromAttrs -->
<!-- source: internal/plugins/iface/netlink/show_linux.go -- linkToInfo AdminState, QoSMapsRead -->

### Restoring the permanent or original MAC

Deleting `mac { address }`, removing an `ethernet` entry, or releasing a bond
member restores the device's permanent hardware address (`IFLA_PERM_ADDRESS`)
unless the candidate config keeps an explicit `mac { address }` on that device
or moves it into another bond.

For devices that report no `IFLA_PERM_ADDRESS` (such as Linux veths and
VPP interfaces), Ze persists the pre-override MAC before the first
override or first free-port bond enslavement under the registered ZeFS runtime
key `meta/iface/original-mac` (`zefs.KeyIfaceOriginalMAC`), accessed through the
plugin SDK `StateGet`/`StatePut`/`StateRemove` APIs and scoped to the running
Linux kernel's `/proc/sys/kernel/random/boot_id`. On daemon start within the
same boot ID, any recorded device without an explicit `mac { address }` in the
config is restored; snapshots from a prior boot ID are discarded without
changing device addresses. Each restore runs as a journaled step, and the
snapshot entry is removed only after the apply succeeds so a rolled-back commit
retains the original address. A corrupt or unreadable snapshot logs a warning
and never prevents `ze start`.

<!-- source: internal/component/iface/mac_restore.go -- macSnapshotTracker, recordOriginalMACBeforeOverride, restoreRemovedMACAddresses -->
<!-- source: internal/component/iface/config_bond_apply.go -- releaseRemovedBondMembers, enslaveBondMembers -->
<!-- source: pkg/zefs/keys.go -- KeyIfaceOriginalMAC -->

### Restoring the original MTU

Deleting `mtu`, or the entry that carries it, puts back the MTU the device had
before Ze first changed it. For example, an `ethernet uplink` that came up at 1500:

| Commit | `uplink` | VLAN `uplink.100` |
|--------|----------|-------------------|
| `mtu 9000` | 9000 | 9000 |
| `mtu 4000` | 4000 | 4000 |
| `mtu` deleted | 1500 | 1500 |

Before its first MTU write to a device, Ze saves what the device and its configured
VLAN units hold under the ZeFS runtime key `meta/iface/original-mtu`
(`zefs.KeyIfaceOriginalMTU`), scoped to the kernel boot ID as the original MAC is.
A VLAN that existed then gets its own MTU back, and a VLAN Ze created gets its
parent's. A VLAN no unit names is not saved: when a lower `mtu` makes Linux cap it,
it stays capped. Disabling the entry restores like deleting `mtu`. An `mtu` deleted while Ze is stopped is restored at the next start of
the same boot.

Ze leaves the MTU alone when it never changed it: the device already held the
configured value, or the device was replaced by another of the same name (the
saved kernel index differs). A bond member keeps its bond's MTU, and gets its own
back on the first apply after the bond releases it. A commit that fails puts the
configured MTU back and keeps the saved one. Without a ZeFS store nothing is saved,
so nothing is restored.

<!-- source: internal/component/iface/mtu_restore.go -- recordOriginalMTUs, restoreRemovedMTUs, planMTURestore -->
<!-- source: internal/component/iface/device_snapshot.go -- deviceSnapshotTracker -->
<!-- source: pkg/zefs/keys.go -- KeyIfaceOriginalMTU -->

### Unnumbered IPv4 units

A unit can borrow the IPv4 address of another interface instead of holding a
subnet of its own (Cisco `ip unnumbered`, Junos `unnumbered-address`):

```ze
interface {
	loopback { unit 0 { ipv4 { address [ 192.0.2.1/32 ]; } } }
	ethernet uplink { mac { match 00:00:5e:00:53:01; } unit 0 { ipv4 { unnumbered loopback; } } }
}
```

The value names the donor, any interface in the config, or `loopback` for the
loopback block. Ze installs the donor's address on the unit as a /32, the shape
FRR and the Linux kernel use for an unnumbered point-to-point link. When the
donor holds several IPv4 addresses, `unnumbered-source <a.b.c.d>` picks one;
without it ze takes the donor's first address, in unit name order and then in
address order (Junos `preferred-source-address`).

The commit is refused when the unit also sets `address` or enables `dhcp`, when
the donor is not in the config, is disabled, is itself unnumbered or holds no
IPv4 address, when `unnumbered-source` names an address the donor does not
hold, and when `unnumbered-source` is set without `unnumbered`. It is refused
too when the unit and the interface that lends the address are in two network
instances. The loopback is always in the default one.
<!-- source: internal/component/iface/instance_pairs.go -- instancePlaces.refuseDonor -->

The /32 is a copy of the donor's address, so Ze keeps it only while the donor
holds that address on a device that is up. When the donor goes down or loses
the address, Ze removes the /32 from the unnumbered unit; when the donor
recovers, Ze installs it again. Every interface link or address event, and
every config apply, re-checks this. While a reload is open, the check waits for
its end. A protocol on the unit sees the address go:
OSPF takes the link out of service until the address returns.

<!-- source: internal/component/iface/unnumbered.go -- parseIPv4Unnumbered, resolveUnnumbered, pickDonorAddress -->
<!-- source: internal/component/iface/unnumbered_donor.go -- reconcileUnnumbered, donorLive -->

### Reverse-path check

Each apply builds the complete set of reverse-path checks the config asks for,
one per unit and address family, and hands it to the backend whole:
`ReplaceIPv4RPF` and `ReplaceIPv6RPF`. A check whose leaf, unit or interface
left the config is absent from the set, so the backend removes it, and the
apply journal restores the previous set when a later step fails.

nftables refuses even the removal of `ip6 ze_iface_rpf` to a process without
CAP_NET_ADMIN. When the config asks for no IPv6 check, the kernel backend
therefore accepts that refusal with a warning, so an unprivileged ze still
applies its interfaces. A config that asks for an IPv6 check still fails
without the capability.

The table name is reserved for the reverse-path check: a firewall table named
`iface_rpf` (kernel name `ze_iface_rpf`) is refused at verify, naming the
owner `iface-rpf`, because the firewall backend and the reverse-path check
would each delete and recreate the shared table.
<!-- source: internal/plugins/iface/netlink/register_tables.go -- rpfTableName, rpfTableOwner -->

| Family | kernel backend | vpp backend |
|--------|-----------------|-------------|
| IPv4 | `net.ipv4.conf.<dev>.rp_filter`, written by the sysctl phase; `ReplaceIPv4RPF` installs nothing more | `urpf_update` on the receive path of the VPP interface (strict or loose), read back with `urpf_interface_dump` so a check no longer configured is turned off. The sysctl still reaches the Linux Control Plane tap, which judges only what VPP punts to the host |
| IPv6 | nftables table `ip6 ze_iface_rpf` | refused at commit (`ze:backend "kernel"`) and by the backend |

VPP's uRPF (`urpf_plugin.so`, always enabled in the startup.conf ze writes)
passes a packet to a multicast destination or to 255.255.255.255, so DHCP from
0.0.0.0 passes. Loose accepts a source whose route has a real path, a default
route included, and drops one that only VPP's drop default covers. IPv6 is not
offered on VPP because VPP's `fe80::/10` entry carries an empty uRPF list:
measured on VPP 26.06 with the packet generator, strict and loose both drop a
unicast packet from a link-local source, which would break neighbor discovery,
DHCPv6 and link-local BGP. An external VPP without the plugin accepts a config
with no IPv4 `rpf-check` and refuses one that sets it, naming the plugin.

<!-- source: internal/component/iface/rpf.go -- RPFCheck, desiredRPF -->
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass, the two rpf-check phases -->
<!-- source: internal/plugins/iface/vpp/rpf.go -- ReplaceIPv4RPF, ReplaceIPv6RPF, errIPv6RPFUnsupported -->
<!-- source: internal/plugins/iface/netlink/rpf_linux.go -- ReplaceIPv4RPF, ReplaceIPv6RPF -->
<!-- source: internal/component/vpp/startupconf.go -- plugin urpf_plugin.so -->

## Architecture

```
Config (YANG: ze-iface-conf.yang, "backend" leaf selects backend)
  |
  v
iface component (register.go) -- OnConfigure() loads backend, starts monitor
  |
  v
Backend interface (backend.go) -- lifecycle, address, route, bridge, mirror, monitor
  |
  v
+------------------+--------------------+
|                  |                    |
kernel backend     DHCP plugin          (future: networkd, FreeBSD)
(ifacenetlink/)    (ifacedhcp/)
|                  |
netlink calls      lease negotiation
|                  |
v                  v
Bus topics -- interface/{created,deleted,up,down,addr/*,dhcp/*}
  |
  v
Subscribers -- BGP reactor (starts/stops listeners on address changes)
```

## Interface Discovery

During `ze init`, Ze discovers OS network interfaces and generates initial configuration
entries, written after the SSH listener the CLI reaches the daemon through. The
`DiscoverInterfaces` function enumerates interfaces via `ListInterfaces`
(netlink sockets on Linux, stdlib on other platforms) and classifies each by Ze type: ethernet,
bond, bridge, veth, dummy, tunnel, wireguard, xfrm, or loopback. On Linux, the netlink link
`device` type maps to ethernet (except `lo`, which maps to loopback). Results are sorted by type
then name. A tunnel or a bond is discovered and gets no generated entry. A VRF device is
discovered as an ethernet interface. `show interface | limit type` knows it as `vrf`.
<!-- source: internal/component/iface/discover.go -- DiscoverInterfaces, infoToZeType -->
<!-- test: internal/component/iface/discover_vrf_test.go TestVRFInterfaceType -->

A managed client (`ze init --managed`) and an appliance seed (`ze init --seed`) skip
discovery and write no initial config: the managed client takes its first config from
its hub, and the appliance discovers on the device at first boot.

By default `ze init` writes every other device discovery finds, including the ones another
program owns (`docker0`, `br-*`, `virbr0`, container veths, `wg-quick` devices), and a
root ze then manages each of them. `ze init --confirm` asks about each device the config
can hold, the loopback included, and writes only the ones answered yes. Each question
shows the device's kind and name, its MAC address, the bridge or bond it is a member of,
and its kernel alias: the hints that name the program that owns it. Devices are asked in
the order `ze interface scan` lists them, and only an explicit answer decides: `yes` or `y`
writes the device, and `no` or `n` leaves it out, in any case. The prompt shows no default.
An empty line or any other answer is not accepted: `ze init` writes one notice line on
stderr naming the four answers and asks about the same device again, reading the next
line, until it gets one of them. Input that ends before every device is answered is
refused before the store is published. A script works the same as a terminal: on a pipe a
line that is not accepted is consumed and noted, and the next line answers the same
device. When discovery fails, `--confirm` asks nothing and `ze init` warns as it does
without the flag. `--confirm` is refused with `--seed`, `--managed` and `--from`, which
write no discovered interface.

A kept ethernet's selector is still judged against every discovered device: when two
NICs report one factory address and only one is kept, the kept entry binds by `os-name`,
because a `mac { match }` on that address would name both devices and refuse the commit.

<!-- source: internal/plugins/init/main.go -- runInitPublished, writeInitialConfig, profileFromFlags, confirmInterfaces, describeDevice, readAnswer, writeNotAccepted -->
<!-- source: internal/component/iface/emit.go -- Emits, EmitConfigKept -->

<!-- source: internal/component/iface/discover.go -- DiscoverInterfaces, infoToZeType -->

The generated config uses descriptive names as YANG list keys (the OS interface name at
discovery time). The MAC address serves as the physical binding between configuration and
hardware. For ethernet, veth, and bridge interfaces, the MAC address (`mac { address }`) is
optional and, when set, must be unique within each list. Omit it to keep the
hardware-assigned MAC, or set it to override the address and pin the named config entry to
a specific physical device.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- unique on ethernet/veth/bridge lists -->

Discovery writes one selector per entry. An ethernet that reports a factory address
(`IFLA_PERM_ADDRESS`) is bound by `mac { match }` against that address, so the entry
follows the NIC across a kernel rename. Every other discovered kind records an `os-name`
hidden leaf holding the original OS interface name, which remains available for debugging
and internal binding after the user renames the config entry. A discovered ethernet gets no
`mac { address }` override: that leaf imposes an address on whatever device the entry
resolves to, which is a wrong write the moment the name reaches a different port.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- os-name hidden leaf in interface-common grouping -->

Operator-facing interface operations resolve the logical name to its kernel
device through the shared resolver before touching the kernel, so a configured
name that differs from the OS device (via the `os-name` or `mac/match` selector)
is honored uniformly: the `iface` CLI ops (set MTU, add/remove address, admin
up/down, bridge, mirror, ...), the DHCP client socket binding, and the
routing/protocol consumers all act on the bound kernel device. The dispatch
layer performs this translation for the by-name backend ops and leaves
`GetInterface` and `ListInterfaces` raw because the resolver is built on them.
`./le arch iface-resolution check` keeps new consumers from resolving the kernel
directly instead of through the resolver.

The **config apply path** resolves separately, and on purpose. It takes ONE interface
listing per apply and binds every ethernet entry from it, so each logical name resolves
once and Phase 2, Phase 2c and the address reconcile all key their work by the same
kernel device. Going through the dispatch wrappers instead would translate at each of
about twenty call sites and still miss the sites that take a device string rather than
make a backend call: the per-interface sysctl keys and the ethtool offload ioctls.

An entry whose selector names no present device is **unbound**: every phase skips it,
and none falls back to the logical name. That fallback is what made an aliased entry
configure whatever else carried its name. An entry whose `mac/match` names more than one
device refuses the apply, and a device only answers a `mac/match` when the address it is
matched on is its own: a VLAN inherits its parent's, and a bridge or bond wears a
member's, so neither is a candidate. `ResolveDevice` draws the same line for the by-name
dispatch ops: a name with no selector passes through unchanged, and a name WITH a
selector that fails to resolve returns an error rather than the name.

The **metrics** join a listing of each second with the configuration by the same rules,
through one index by name and one by MAC. So the traffic of an aliased card counts under the
name in the configuration, a unit with a `vlan-id` counts its own device, and an interface
whose selector finds no single device is `missing`. The objects come with the apply and go
with the end of the reload: see [Interface Traffic Metrics](../../guides/monitoring/index.md#interface-traffic-metrics).
The link of the card and its link events count under that name too: see
[Interface Link Metrics](../../guides/monitoring/index.md#interface-link-metrics).
<!-- source: internal/component/iface/metric_traffic.go -- interfaceListing.index, interfaceListing.deviceOf, interfaceListing.objectOfDevice -->
<!-- test: internal/component/iface/metric_traffic_test.go -- TestListingFindsTheDeviceOfTheApply -->

The two settings that name a SECOND interface resolve through the same map: a bridge
member is enslaved by the kernel device its entry selects, and a mirror sends its copy
to the capture port's kernel device. A mirror's `ingress` or `egress` must name an
interface the config declares (an entry, a veth peer, or a VLAN unit written
`<interface>.<vlan-id>`): the commit refuses any other name, and names the set command
that declares it. A VLAN unit target is the VLAN on the device its parent entry
selects, so a mirror toward `capture.100` of a `mac match` entry copies to
`<selected device>.100`, and waits, with a warning, while the parent selects no device.

Created kinds need no resolution, because Ze makes the device under its configured
name: dummy, veth, bridge, tunnel, WireGuard, XFRM, and the `pppoe-client` session
device. The PPPoE client creates its PPP unit under the list key on every session and
every reconnect, so `pppoe-client pppoe0` is the kernel device `pppoe0` and never a
`pppN`. A static route `next { interface pppoe0 }`, a firewall `output-interface
"pppoe0"` match and a masquerade rule therefore reach the session. The device exists
only while a session is up. A static route through it waits for the device and follows
it across a reconnect (`docs/guide/static-routes.md`, "Interface-only next-hops").

<!-- source: internal/component/l2tp/ppp/kernel/devppp_linux.go -- DevPPPSetup, devPPPSetup -->
<!-- source: internal/component/iface/config_apply.go -- bindDevices, deviceFor, validateSelectors -->
<!-- source: internal/component/iface/dispatch.go -- ResolveDevice translation in the by-name dispatch ops -->
<!-- source: internal/component/iface/resolve.go -- Resolve / Addresses / Subscribe logical-name resolver -->
<!-- source: internal/le/arch/ifaceresolution/ifaceresolution.go -- Answer -->

A MAC address validator (`ze:validate "mac-address"`) provides format checking (colon-separated
hex octets) and live OS autocomplete. The `CompleteFn` calls `DiscoverInterfaces` on each
tab press, returning MAC addresses from currently active OS interfaces. The `os-name`
selector carries the sibling validator `ze:validate "os-device-name"`, which screens the
FORM of a kernel device name and completes to the device names present on the box. It
does not check that the device exists: the YANG promises a binding that defers until its
device appears, and a config is validated on machines that will never run it.

<!-- source: internal/component/config/validators.go -- MACAddressValidator, OSDeviceNameValidator -->
<!-- source: internal/component/iface/validators.go -- macAddressCompleteFn, osDeviceNameCompleteFn -->

<!-- source: internal/component/config/validators.go -- MACAddressValidator, CompleteFn -->
<!-- source: internal/component/config/validators_register.go -- mac-address registration -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| `ze init` claims every discovered device by default, including the ones another program owns. `ze init --confirm` asks about each discovered device and writes only the ones the operator confirms | Leaving a discovered device out of the default `ze init` config by kind, membership, alias or any other ownership guess; asking about devices without `--confirm`; writing a device `--confirm` did not get a yes for | plan/records/ruling-ze-init-claims-discovered-devices.md | 2026-11-22 |
| `ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`. Anything else, an empty line included, is not accepted, and the same device is asked again | A default answer, an empty line read as no, refusing the whole init over an answer that is not accepted, and moving on to the next device before an explicit answer | plan/records/ruling-ze-init-claims-discovered-devices.md | 2026-11-22 |
| Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists | Any `request interface` (`migrate`, `up`, `down`, `mtu`, `mac`), `ze interface migrate`, `ze-iface:interface-*` mutation RPC (`migrate`, `up`, `down`, `mtu`, `mac`), `rpc interface-migrate`, or `iface.MigrateInterface` command or API | plan/records/ruling-no-request-interface-mutations.md | 2026-12-06 |

## Key Design Decisions

- **Descriptive names as keys, MAC as binding.** Interface names in config are user-chosen
  descriptive labels. The MAC address ties the config entry to physical hardware. This
  separates the logical identity (name) from the physical identity (MAC).
- **Pluggable backends.** The iface component defines the `Backend` interface.
  OS-specific operations live in backend plugins (`ifacenetlink` for Linux). The YANG
  `backend` leaf selects the backend (default: `kernel`). DHCP is a separate plugin
  (`ifacedhcp`) that uses the backend for address operations.
- **Pure netlink API, no shell-outs.** The kernel backend uses `github.com/vishvananda/netlink`.
- **Event-driven.** The monitor publishes to the bus, and consumers react to
  those events. The rate tracker also samples interfaces for counters, route
  metric recovery and missing configured IPv6 addresses.
- **Per-family addresses.** Addresses live inside `ipv4 { address [...]; }` and
  `ipv6 { address [...]; }` containers within each unit, following the Junos/Nokia model.
- **DAD-aware.** IPv6 addresses with `IFA_F_TENTATIVE` flag are held until DAD completes.
- **The config owns its addresses, not every address on the unit.** Every commit, VPP
  connect and owned-address change reconciles each enabled unit: it adds the addresses
  the config and the owned-address registry name, and removes the other addresses on the
  unit, such as one an operator added by hand or one a dropped config line left behind.
  Four kinds stay in place. A DHCPv4 lease stays because its client registers it as
  leased while it holds it, finite or infinite: an infinite lease (RFC 2131 lease time
  0xffffffff) is installed with the kernel's infinite lifetime, which makes it permanent like
  a static address, so only the registration tells the two apart. The reconcile never
  installs a leased address and never changes its lifetime, so a lease its client removed
  is not put back. A DHCPv6 lease stays the same way: its client registers every leased
  address, finite or infinite, and installs it with exactly the lifetimes the lease
  carries. An address with a finite valid lifetime stays: a SLAAC address. Its owner renews
  it and the kernel expires it. An IPv6 link-local address the replaced config did not name stays, because the
  kernel generates one on every IPv6 link (RFC 4291 Section 2.1). A link-local the operator
  configured and then dropped is removed. The kernel's own 127.0.0.1/8 and ::1/128 on the
  loopback device always stay, because every service on localhost binds them: a plugin
  that puts an address on `lo`, as AS112 does, makes it an interface the reconcile visits.
<!-- source: internal/component/iface/config_apply.go -- reconcileOnReadyWithJournal, learnedAddrSet, kernelLoopbackAddr, addrLearned -->
<!-- source: internal/component/iface/address_owner.go -- RegisterLeasedAddresses, leasedAddressSet -->

An interface that asks for its address by DHCP and has none is a fault. A lease that runs
out or that the server takes back is reported at once, and so is a leased address that Ze
could not put on the interface. An interface that never got a lease is reported by the
first attempt that fails after a minute, so an ordinary start raises nothing.
`ze show doctor` and `ze show warnings` list the fault under
`doctor-iface-dhcp-no-address`, `ze show health` reports `dhcp-client` as degraded, and a
lost address gives one warning in the log. The message names the interface and the
address family, says since when, and gives the reason that Ze can see: the interface is
turned off, its link is down, its network card is not there, its PPPoE session is down, or
no server answers. The fault
ends when an address arrives, or when DHCP is removed from the interface. IPv4 and IPv6
are separate faults. A server that only ever leases an IPv6 prefix raises none, but a
prefix does not hide the loss of an address. The metric `ze_iface_dhcp_address_held` shows
the same state ([monitoring](../../guides/monitoring/index.md#dhcp-client-address-metric)). Both
follow the lease: an address that another program removes from the interface is not seen.
<!-- source: internal/plugins/iface/dhcp/dhcp_address_fault_linux.go -- settleFamily, noAddress, faultMessage, endFamilies -->
<!-- test: internal/plugins/iface/dhcp/dhcp_address_fault_linux_test.go -->

The DHCPv6 client follows RFC 9915. It acquires a lease with Solicit, Advertise,
Request and Reply, or with a Rapid Commit Reply. It extends the lease with Renew to
the leasing server at the earliest T1 of its IAs and with Rebind to any server at
the earliest T2, for as long as a server answers. When every valid lifetime has run
out it removes the addresses, publishes one `dhcp-expired` per lease (a delegated
prefix included) and solicits again. Each exchange retransmits on the RFC 9915
Section 15 schedule, with Solicit backing off to SOL_MAX_RT (3600 s, or the value a
server sends between 60 and 86400) and never stopping, and at most 20 messages in
any 20 s per interface. One Warn reports an outage, and retransmissions log at
Debug. A valid lifetime of 0 removes the lease; an address with a preferred lifetime
above its valid lifetime, or an IA with T1 above T2, is discarded. With `pd` set,
every message carries an IA_PD, with a prefix-length hint when `pd { length }` is
set. Every message carries one stable DUID: the `duid` leaf when set, otherwise a
DUID-LL built from the device MAC. A DUID-LL is a known deviation from RFC 9915
Section 11.4, which advises against it when the client cannot tell the interface is
permanently attached; set `duid` where that matters. A `duid` is colon-separated
hex octets, the 2-octet type code then 1 to 128 octets of identifier (RFC 9915
Section 11.1), and a commit refuses any other form. Ze changed from a fresh
time-stamped DUID per Solicit to this stable one, so a server hands out one new
binding once after the upgrade. On stop the client removes its addresses, then sends
a Release and waits at most 3 s for the answer. A delegated prefix a LAN unit took a
/64 from is left out of that Release, and when nothing else is held no Release is
sent: RFC 9915 Section 6.3 forbids releasing a delegated prefix while any of its
space is outstanding.

The kernel runs duplicate address detection on every leased address the client
installs. The client reads the outcome while the address is tentative: when the
kernel marks the address `dadfailed`, or deletes it (what it does to an address of
finite lifetime whose DAD failed) while the link is up, the client removes it from
the lease, logs a Warn naming the address, and sends a Decline for it to the server
that leased it. The other bindings are kept, and when nothing is left the client
solicits again. Whether the link is up is read from the kernel, not only from link
events, because the kernel deletes the addresses of a device set down before the
client can receive the down event. The kernel backend reads the link before the
addresses, so an address found gone with the link up is declined only when a second
read, whose link state is read after those addresses, still reports the link up. A
device the kernel reports down deleted the address with the link, so nothing is
declined, and the next up counts as a move. When the backend reports a link state
that is neither up nor down, the client declines nothing, logs one Warn for each such
state naming it and the interface, and reads again at the next DAD poll. A read that
fails declines nothing either. The VPP backend enables VPP v26.06 core IPv6 DAD (`ip6_dad` v1.0.0) with RFC 4862
defaults (1 transmit, 1.0 s retransmit delay) and subscribes to `ip6_dad_event`
notifications when its monitor starts (`StartMonitor`). Newly added unicast IPv6
addresses are pre-marked tentative until VPP reports `PREFERRED` or `DUPLICATE`.
On conflict, the VPP backend marks the address `DADFailed`, logs an error, and
removes the duplicate address from VPP (RFC 4862 Section 5.4.5) on a dedicated
monitor worker so VPP does not leave it configured. A conflict that VPP reports on a
loopback, which is what a `dummy` interface and the address of a `bridge` are in VPP,
is ignored and the address stays. The DHCPv6 client binds
its socket on the interface's settled LCP TAP via `iface.ResolveLinuxControl` and
declines the conflicting address (RFC 9915 Section 18.2.10.1 & 18.2.8). While DAD
monitoring is inactive or if VPP refuses `ip6_dad` setup, `DADReported` stays
false and the client declines nothing, logging one Warn rather than taking an
unflagged address as unique; while VPP is connected and monitoring,
`ze show doctor` also warns under `doctor-iface-vpp-dad-inactive` (`iface-vpp-dad`,
fix `ze request plugin restart interface`) and stays silent while `ip6_dad` is
active or VPP is stopped or unreachable. When the bound device goes down and comes back up, the client may
have moved to a new link: with a delegated prefix held it sends a Rebind for every
lease, on the Confirm timers (RFC 9915 Section 18.2.12), at most once every 30 s,
and it installs every leased address again with what is left of its lifetimes,
because the kernel deletes them when the interface is set down, then runs DAD on
them again. A lease of addresses alone sends a Confirm instead, after a random
delay of up to 1 s and under the same 30 s limit, carrying every leased address with its
lifetimes set to 0. A Reply with Success, stated or implied by a missing Status Code,
keeps the lease, and so does no answer at all. When every Reply that arrives in a
listen window says NotOnLink, the client removes every leased address, publishes
one `dhcp-expired` for each, and solicits again.
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_attach_linux.go -- v6Worker.checkDAD, v6Worker.goneDuplicates, v6Worker.goneWhileUp, v6Worker.warnLinkState, v6Worker.dadUnreported, v6Worker.decline, v6Worker.noteMove, v6Worker.startMoveExchange, v6Worker.rebindAfterMove, v6Worker.confirmAfterMove, v6Worker.dropAddresses -->
<!-- source: internal/component/iface/resolve.go -- ReadAddressState -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_linux.go -- runV6, v6Worker.openOnce, v6Worker.maintain, v6Worker.extend, v6Worker.shutdown, v6Worker.identify -->
<!-- source: internal/plugins/iface/vpp/dad.go -- dadTracker, startDAD, handleDADEvent, runDuplicateRemoval -->
<!-- source: internal/plugins/iface/vpp/doctor_runtime.go -- checkIfaceVPPDAD -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- startMonitor, stop -->
<!-- source: internal/plugins/iface/vpp/query.go -- fillAddresses -->
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- AddAddress, ReplaceAddressWithLifetime, RemoveAddress -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf duid pattern -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go -- v6Worker.runExchange, v6Worker.admitTransmission, v6AdvertiseCollector, v6ConfirmCollector, v6Worker.buildConfirm, v6Worker.setConfirmIAs, v6Worker.emptyIAPD -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v6_lease_linux.go -- v6Lease.apply, v6Lease.renewTimes -->
<!-- source: internal/plugins/iface/dhcp/dhcp_v4_linux.go -- installV4Lease, v4AddressLifetime, teardownV4 -->
- **A VLAN unit carries its parent's MTU.** A unit has no `mtu` leaf, so every
  commit sets each VLAN sub-interface of an ethernet entry with an `mtu` to that
  MTU, and a VLAN already at it gets no call. Neither backend does it alone: Linux
  gives a VLAN its parent's MTU when it is created and keeps it when the parent's
  later rises (it caps it when the parent's falls), and VPP rewrites a
  sub-interface's MTU only when its parent's link MTU changes, not when the
  parent takes a protocol MTU alone. An entry that never had an `mtu` leaf leaves
  its VLANs alone; each backend still creates a VLAN at its parent's MTU. A commit that
  fails after changing a parent's MTU puts the parent's old MTU back first, then
  the MTU each existing VLAN held before the commit: Linux caps a VLAN when its
  parent falls and refuses a VLAN above its parent, so a VLAN restored first, or
  read after the parent changed, would stay capped.
- **An omitted `mtu` leaves the device's MTU alone, and a deleted one restores it**
  ("Restoring the original MTU"). The schema declares no MTU
  default, because each kind has its own: a device ze creates keeps the kernel's
  value, 1500 for a dummy, veth or bridge, 1420 for wireguard, and the underlay
  MTU less the encapsulation for a tunnel (1476 for gre).
<!-- source: internal/component/iface/config_apply.go -- applyConfig, applyVLANMTU, readVLANMTUs, restoreMTUs -->
<!-- source: internal/component/iface/config.go -- parseIfaceEntry -->
- **The first configured address is the primary.** A unit's `address` leaf-list is installed
  in the order it is written, IPv4 before IPv6, so the first address is added first and the
  kernel lists it first. That address is the interface's primary: the DHCPv4 server takes the
  segment's home subnet from it, and source-address selection prefers it. Every install path
  keeps the order: the commit's reconcile, the reconcile after a VPP connect or a registry
  change, the additive pass a not-ready backend takes, and the transaction's add-address
  operations. Addresses a plugin registers follow the configured ones. A reconcile adds only
  the addresses missing from the device, so reordering the leaf-list of a live interface does
  not move an address that is already installed.
<!-- source: internal/component/iface/config_apply.go -- desiredState, reconcileOnReadyWithJournal, addDesiredAddresses -->
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations -->
- **A moved address restarts the sessions on it.** A commit that moves an address to another
  interface stops the BGP sessions bound to it, removes the address, adds it, and starts the
  sessions again. A commit that removes an address BGP still names is refused
  ([the rule](../../guides/config-reload/index.md#an-address-that-bgp-still-uses)).
<!-- source: internal/component/iface/operation.go -- decomposeIfaceOperations -->
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations -->
<!-- source: internal/component/bgp/config/local_address_removed.go -- verifyLocalAddressKept -->
- **Same-subnet renumbers keep working.** A reconcile adds the new address first, so a renumber
  inside one subnet (`10.0.0.1/24` -> `10.0.0.2/24`) briefly leaves the new address as a Linux
  IPv4 *secondary* of the old one, and Linux deletes every secondary of a subnet along with its
  primary. Before such a removal the kernel backend enables
  `net.ipv4.conf.<device>.promote_secondaries` so the kernel promotes a secondary instead of
  flushing the subnet, logging `enabled promote_secondaries` when it changes the knob. If the
  knob cannot be set the removal fails, naming the addresses that would have been destroyed,
  rather than silently emptying the interface. The knob is left enabled: restoring it would
  re-arm the same hazard on the next removal. IPv6 has no primary/secondary distinction and is
  untouched, as is the VPP backend, which deletes exactly the requested address.
<!-- source: internal/plugins/iface/netlink/addr_primary.go -- ensureDeleteIsolated, flushedByDelete -->
<!-- source: internal/plugins/iface/netlink/manage_linux.go -- RemoveAddress delegates to removeAddressGuarded -->
- **Point-to-point address removal.** `RemoveAddress` selects by local CIDR and retains the installed peer metadata for deletion.
  `RemoveAddressP2P` requires the exact installed local/peer pair before deletion.
  A successful dump proving that pair absent completes removal without a delete call.
  A failed dump or lookup remains an error. IPv4 deletion also accepts the kernel's
  `EADDRNOTAVAIL` when the pair disappeared after the dump.
  Requests and installed addresses use the same normalization, including equal IPv4 endpoints.
  The primary/secondary guard uses the selected pair and its peer subnet to protect other addresses before deletion.
<!-- source: internal/plugins/iface/netlink/addr_primary_linux.go -- resolveAddressRemoval, netlinkAddrRemover.resolve, toDeviceAddress -->
<!-- source: internal/plugins/iface/netlink/addr_primary.go -- selectDeleteTarget, addressSubnet, ensureDeleteIsolated -->
- **Virtual interface state.** Dummy/bridge/veth report `OperUnknown` not `OperUp`;
  monitor checks `IFF_UP` flag as fallback.
- **Tunnel encapsulation as YANG choice/case.** The `tunnel` list at the iface level
  is one container with an `encapsulation` choice that branches into one case per
  Linux netlink link kind (gre, gretap, ip6gre, ip6gretap, ipip, sit, ip6tnl, ipip6).
  Per-case leaf sets are constrained by the schema: `key` only appears in GRE-family
  cases, `hoplimit`/`tclass`/`encaplimit` only in v6-underlay cases. Local and
  remote endpoints use the same `local { ip ... } remote { ip ... }` shape as the
  BGP peer connection block, with `local { interface ... }` as an alternative when
  the source should be taken from another interface. The remote is mandatory and
  must be a specific address, on every tunnel kind: config verify refuses
  `0.0.0.0` and `::` (and a remote that is not an address), so `ze config
  validate` and a commit refuse it on either backend, naming the `set interface
  tunnel <name> encapsulation <kind> remote ip <address>` command that fixes it.
  The decapsulator matches the outer source address against the remote, and an
  unspecified remote accepts packets from any source (RFC 4213 Section 3.6
  requires the decapsulator to verify the tunnel source). The kernel and VPP
  backends run the same check again before they program a tunnel.
<!-- source: internal/component/iface/tunnel.go -- TunnelSpec.CheckRemote -->
<!-- source: internal/component/iface/config.go -- parseTunnelEntry -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- parseTunnelRemote -->
<!-- source: internal/plugins/iface/vpp/tunnel.go -- tunnelEndpoints -->
- **Idempotent cleanup.** Delete and mirror removal succeed even if already gone.
- **The mirror shares its qdisc, so it owns only its filters.** Mirroring attaches a
  tc mirred filter at priority 1 to the qdisc at handle `ffff:` on the source
  interface. That qdisc is a shared attachment point: flow-export sampling attaches
  its own filter at priority 100 to the same object, and both hooks, ingress and
  egress, hang off it. So mirror setup accepts a qdisc another subsystem created
  (`EEXIST` is not an error), and mirror teardown deletes its own filters and leaves
  the qdisc standing, empty. A teardown cannot know who created a shared qdisc, and
  the set of filters on it can change between the moment it is read and the moment
  it is acted on. An empty qdisc carries no filter and classifies no packet, and the
  next mirror or sampling setup adopts it. Only the rollback of a failed setup
  deletes a qdisc, because it created that qdisc moments earlier and knows so. Ze always creates clsact, never the older ingress qdisc, because clsact
  carries both hooks and can therefore serve a mirror with a different destination
  per direction. `tc qdisc show` on an interface that once mirrored reports a clsact
  qdisc with no filter on it, which is expected.
<!-- source: internal/plugins/iface/netlink/mirror_linux.go -- RemoveMirror, removeMirrorFilters, undoMirrorSetup, ensureClsactQdisc -->
- **A mirror the config drops is removed.** `applyConfig` compares the mirrors the
  new config asks for against the mirrors the previous config installed, and removes
  every one that was dropped or changed before it installs the new set. A changed
  destination is a remove followed by an install, because tc filters are additive:
  installing the new destination would otherwise leave the old one duplicating
  traffic.
- **The reconcile reads the dataplane, so a restart retires a stranded mirror.**
  A second pass runs inside the config reconcile. It compares the mirrors the
  dataplane carries against the mirrors the configuration asks for, so it needs
  no previous config. A mirror the operator deleted while ze was down is
  therefore removed on the next boot. So is a mirror an earlier apply failed to
  remove. A backend that cannot read its live mirrors removes nothing, because
  "the read failed" is not "no mirror is installed".
- **The pass acts only on the interfaces the configuration names.** A priority-1
  matchall mirred filter is a shape, not a mark of ownership, and another tool
  can install the same one. So ze removes a mirror only on an interface named by
  the current config or the previous one. One case is out of reach: an interface
  whose whole stanza was deleted while ze was down keeps its mirror. Nothing then
  tells that mirror apart from a filter ze never installed. To retire that
  mirror, delete the interface from the configuration while ze runs, or clear the
  mirror leaves first.
<!-- source: internal/component/iface/config_mirror.go -- indexMirrorSpecs, removeStaleMirrors, reconcileMirrors, applyMirror -->
<!-- source: internal/plugins/iface/netlink/mirror_linux.go -- ListMirrors, mirrorDestinationName -->

## Tunnel Configuration

```ze
interface {
    tunnel gre0 {
        encapsulation {
            gre {
                local  { ip 192.0.2.1; }
                remote { ip 198.51.100.1; }
                key 42
            }
        }
        unit default {
            ipv4 {
                address [ 10.0.0.1/30 ]
            }
        }
    }

    tunnel sixin4 {
        encapsulation {
            sit {
                local  { ip 192.0.2.1; }
                remote { ip 198.51.100.1; }
            }
        }
        unit default {
            ipv6 {
                address [ 2001:db8::1/64 ]
            }
        }
    }

    tunnel v6ov6 {
        encapsulation {
            ip6tnl {
                local  { ip 2001:db8::1; }
                remote { ip 2001:db8::2; }
                hoplimit 64
                encaplimit 4
            }
        }
    }
}
```

The nine supported encapsulation kinds map to Linux netlink link kinds:

| Kind | Linux netlink link | Underlay | Layer | Notes |
|------|--------------|----------|-------|-------|
| `gre` | gre | IPv4 | L3 | RFC 2784, RFC 2890 key |
| `gretap` | gretap | IPv4 | L2 (bridgeable) | Ethernet over GRE |
| `ip6gre` | ip6gre | IPv6 | L3 | hoplimit/tclass per RFC 2473 |
| `ip6gretap` | ip6gretap | IPv6 | L2 (bridgeable) | |
| `ipip` | ipip | IPv4 | L3 | RFC 2003, no key |
| `sit` | sit | IPv4 | L3 | 6in4 per RFC 4213 |
| `ip6tnl` | ip6tnl | IPv6 | L3 | RFC 2473 with Proto=IPV6 |
| `ipip6` | ip6tnl | IPv6 | L3 | RFC 2473 with Proto=IPIP |
| `vxlan` | vxlan | IPv4 (UDP) | L2 (bridgeable) | RFC 7348. Mandatory `vni` 1..16777215, `port` default 4789 |

`ipip6` shares the kernel `ip6tnl` netdev with a different inner protocol byte (4 vs 41).
Both surface as distinct YANG cases so the schema and config are unambiguous.

A GRE-family `key` is any 32-bit value, and 0 is a key like any other: the packet
carries the Key field with 0 in it (RFC 2890 Section 2.1). On `gre` and `gretap` a
tunnel with `key 0` refuses a packet with no key. On `ip6gre` and `ip6gretap` Linux
compares only the value and takes a packet with no key as key 0. A tunnel with `key 0`
therefore receives both, and the kernel refuses a second tunnel between the same
endpoints when one has `key 0` and the other has no key.
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildGretun, buildGretap -->
<!-- source: internal/plugins/iface/netlink/gre_key_integration_linux_test.go -- TestGREKeyOnTheWire, TestGREKeyZeroReceive -->

L2 tunnel kinds (`gretap`, `ip6gretap`) support an optional `mac` container (with an
`address` leaf) inside the case container. L3 kinds do not carry a MAC address (the
kernel does not assign one).

### Outer-header TTL

A tunnel that names no `ttl` carries an outer TTL of 64, and a tunnel that names no
`hoplimit` carries an outer hop limit of 64. The value 0 keeps its meaning: it tells
the kernel to copy the inner packet's TTL onto the outer header, and an operator who
wants that mode writes `ttl 0`.

64 is the default because inherit blackholes a multi-hop underlay. A locally
originated packet can carry a small inner TTL, and every underlay router decrements
the outer header, so an inherited value expires the encapsulated packet before it
reaches the far endpoint. The tunnel then works between directly connected endpoints
and drops everything else.

Each default is declared once, in the YANG leaf, and the parse materializes it into
the tunnel spec before the backend reads the leaves. No Go constant repeats it, so
the schema, the CLI completion, the config diff and the device cannot disagree.

The defaults reach kernel-backed tunnels. The VPP tunnel calls carry no outer-TTL
field, so the `ttl` leaf is declared `ze:backend "kernel"` and a commit that names
one on the vpp backend is refused by path:

```
/interface/tunnel/t0/encapsulation/gre/ttl: feature not supported by backend "vpp" (supported: kernel)
```

A vpp-backed tunnel that names no `ttl` still commits, because the gate reads what
the operator wrote and the schema default is materialized after it. `sit` and the
other kernel-only kinds are refused at the kind rather than at this leaf.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- the ttl and hoplimit leaves and their defaults -->
<!-- source: internal/component/iface/tunnel.go -- tunnelSchema, loadTunnelSchema, applyDefaults -->
<!-- source: internal/plugins/iface/vpp/tunnel.go -- createGRETunnel and createIPIPTunnel, which carry no TTL field -->
<!-- source: test/plugin/tunnel-ttl-default.ci -- the outer TTL read back from each device -->
<!-- source: internal/component/config/backend_gate.go -- walkBackendFeaturesTree, judges the tree as written before schema defaults materialize -->

`ttl 0` copies the inner TTL, or the inner hop limit, on all four IPv4-underlay kinds.
On `sit` the kernel reads a create message with no TTL as 64, so Ze sends the 0.
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildSittun -->
<!-- source: internal/plugins/iface/netlink/sit_outer_ttl_integration_linux_test.go -- TestSITOuterTTLFollowsTheLeaf -->

### Path MTU Discovery and the outer TTL

A `gre`, `gretap`, `ipip` or `sit` tunnel does Path MTU Discovery by default: its
outer IPv4 header carries the Don't Fragment bit. `no-pmtu-discovery` clears the bit.
On `gre`, `gretap` and `ipip`, an inner IPv4 packet that has the bit set still sets it
on the outer header.

Linux ties the bit to the outer TTL on two of the four kinds: an `ipip` or `sit`
device that is given a TTL sets the bit, whatever it is told about discovery. Ze
refuses the pairs the kernel cannot apply, at `ze config validate` and at commit:

| Kind | `no-pmtu-discovery` works with | Refused with | The command that fixes it |
|------|--------------------------------|--------------|---------------------------|
| `gre`, `gretap` | any `ttl` | none | none |
| `sit` | `ttl` 64 (the default) or 0 | any other `ttl` | `delete interface tunnel <name> encapsulation sit ttl` |
| `ipip` | `ttl 0` | any other `ttl`, and no `ttl` leaf, because the default is 64 | `set interface tunnel <name> encapsulation ipip ttl 0` |

`sit` keeps 64 because 64 is the TTL the kernel gives a sit device whose create
message names none, so Ze names none. `ipip` has no such value. Ze does not turn the
`ipip` default into `ttl 0` by itself: `ttl 0` copies the inner packet's TTL, which
drops traffic on an underlay of more than one hop when the inner TTL is small, so the
operator writes it.

The refusal applies to the kernel backend.

<!-- source: internal/component/iface/tunnel.go -- TunnelSpec.CheckNoPMTUDiscovery, verifyTunnelPMTUDiscovery -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- buildSittun, buildTunnelLink -->
<!-- source: test/parse/iface-tunnel-no-pmtu-discovery.ci -- the accepted and the refused pairs -->

ERSPAN, GRE keepalives, VRF underlay/overlay leaves, and `ignore-df` on gretap are
out of scope for v1.

All nine kinds are creatable on the gokrazy appliance image. Nine kinds need six
kernel symbols plus the GRE demux gate, and the appliance kernel builds all seven
in: `NET_IPGRE_DEMUX`, `NET_IPGRE`, `IPV6_GRE`, `NET_IPIP`, `IPV6_TUNNEL`,
`IPV6_SIT`, `VXLAN`. `runtime.require` pins the same seven and the required-symbol
check accepts `=y` alone, so a Kconfig `default m` answer fails the image build
rather than shipping a kind nobody can create. Earlier images carried two of the
nine, so a config Ze accepted produced a device that never appeared. Measured cost
of the seven: vmlinuz grew 98304 bytes, 0.60%.

<!-- source: deploy/kernel/runtime/runtime.config -- the seven tunnel symbols set to =y -->
<!-- source: deploy/kernel/runtime/runtime.require -- the same seven pinned -->
<!-- source: test/plugin/iface-tunnel-kinds.ci -- every kind created on the appliance kernel -->

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list tunnel, choice kind, tunnel-v4-endpoints / tunnel-v6-endpoints groupings -->
<!-- source: internal/component/iface/tunnel.go -- TunnelKind enum, TunnelSpec struct -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- CreateTunnel switch and per-kind builders -->

## Tunnel Reload Behaviour

On config reload (SIGHUP or transaction commit), `applyConfig` compares each
tunnel's spec against the previously applied config, which `indexTunnelSpecs`
indexes by name. Tunnels
whose spec is unchanged are left alone; MTU, MAC, and addresses still reconcile
through later phases, so non-spec changes still take effect. Tunnels whose spec
changed (encapsulation kind, `local`, `remote`, `key`, `ttl`, `hoplimit`, and
the rest of the per-case leaves) are deleted and recreated, because Linux does
not support in-place modification of most tunnel kinds. The recreate briefly
drops traffic on the changed tunnel only; unrelated tunnels are not disturbed.

A third case applies when the previously applied config is not available. The
comparison above reads the config this process applied before, and a netdev
outlives the process that made it. A tunnel therefore has no previous spec at
every plugin start, at every daemon start, and in the second apply of a reload
that starts the interface plugin, so the apply tries to create a link that is
already there. What holds the name decides the result:

| What holds the name | Result |
|---------------------|--------|
| Nothing | The create runs. A failure here is the kernel's own answer, and it fails the apply |
| A tunnel of the configured kind | Ze keeps it and logs a WARN. The link is not deleted and not rebuilt, so traffic crossing it is not interrupted. Its encapsulation parameters are not compared: the read-back carries the link type and no encapsulation field |
| Any other device: a dummy, a bridge, a physical NIC, or a tunnel of a different kind | The apply fails. Ze does not delete a device it did not create, and it does not push this tunnel's MTU, admin state and addresses onto a device that is not the tunnel |

<!-- source: internal/component/iface/config_apply.go — applyConfig, the tunnel create step -->
<!-- source: test/plugin/iface-tunnel-restart.ci — ze runs twice over one tunnel config; the kernel ifindex is compared across the restart -->

The last row is also what an operator meets after editing `encapsulation` while
the daemon is down. There is no previous spec to compare against, so the edit
does not reach the delete-and-recreate path. Ze refuses the config instead of
running the old encapsulation under the new addresses. Delete the tunnel, or
give the new encapsulation a new interface name.

<!-- source: internal/component/iface/config_apply.go -- applyConfig, indexTunnelSpecs -->
<!-- source: internal/component/iface/tunnel.go -- kernelLinkTypes, the link type each kind reports -->

The table above is for the Linux kernel. With `interface backend vpp`,
Ze reads the endpoints of the tunnel that holds the name. A tunnel of the configured kind with the same endpoints is kept.
Any other interface that Ze made is deleted, and the tunnel is made again. Ze
refuses to replace an interface that it did not make. The
[VPP guide](../../guides/vpp/index.md) says how Ze recognizes its own interfaces.
<!-- source: internal/plugins/iface/vpp/kept.go -- keepTunnelLocked, isTunnelOf -->

## Tunnel Validation Scope

`ze config validate`, API pre-save validation, and CLI commit validation run
YANG schema checks plus registered side-effect-free in-process plugin verifiers.
They do not call live external plugin `OnConfigVerify` callbacks because those
callbacks are runtime transaction participants. Live external plugin verification
runs when the daemon loads, reloads, or commits config; failed API commits roll
the saved file back to the previous content before returning the reload error.

Interface validation that has an in-process verifier, such as tunnel case
consistency and backend feature gates, is visible in static validation. Any
third-party external plugin that only implements a live `OnConfigVerify`
callback is verified at daemon transaction time, not by `ze config validate`.

<!-- source: internal/component/config/cli/cmd_validate.go -- runValidation generic in-process plugin verifier loop -->
<!-- source: internal/component/config/plugin_verify.go -- VerifyPluginConfig uses InProcessConfigVerifier only -->
<!-- source: internal/component/iface/config.go -- parseTunnelEntry used by iface in-process verifier and OnConfigVerify -->
<!-- source: internal/component/api/config_session.go -- failed reload restores previous content -->

## WireGuard Configuration

WireGuard interfaces are a top-level `wireguard` list under `interface`,
alongside `ethernet`, `tunnel`, and the other iface kinds. Each entry carries
interface-level parameters plus a nested `peer` list; unit-level addresses
ride the same `interface-unit` grouping used everywhere else.

```ze-wireguard
interface {
    wireguard wg0 {
        listen-port 51820
        fwmark 0
        private-key "$9$..."        # $9$-encoded; see below
        peer site2 {
            public-key "<base64-32-byte-pubkey>"           # base64, plaintext
            preshared-key "$9$..."      # optional, also $9$-encoded
            endpoint {
                ip 198.51.100.2
                port 51820
            }
            allowed-ips [ 10.0.0.2/32 192.168.10.0/24 ]
            persistent-keepalive 25
        }
        unit default {
            ipv4 {
                address [ 10.0.0.1/24 ]
            }
        }
    }
}
```

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list wireguard, ze:sensitive on private-key and peer preshared-key, ze:listener on the list entry -->
<!-- source: internal/component/iface/wireguard.go -- WireguardSpec / WireguardPeerSpec types -->
<!-- source: internal/component/iface/config.go -- parseWireguardEntry, parseWireguardPeerWithOrigins, resolveWireguardAllowedIPs -->
<!-- source: internal/component/iface/register.go -- BootHoldRoots -->
<!-- source: internal/component/iface/config_apply.go -- applyConfig, indexWireguardSpecs, wireguardSpecEqual -->

### Source address on VPP

Under `backend vpp`, a WireGuard interface needs `source-address`, the address of
this router that the encapsulated packets are sent from:

```ze-wireguard
vpp {
    plugins {
        wireguard true
    }
}
interface {
    backend vpp
    wireguard wg0 {
        listen-port 51820
        source-address 192.0.2.1
        private-key "$9$..."
        peer site2 {
            public-key "<base64-32-byte-pubkey>"
            endpoint {
                ip 198.51.100.2
                port 51820
            }
            allowed-ips [ 10.0.0.2/32 ]
        }
    }
}
```

VPP sends from the address it is given. Without one it sends from `0.0.0.0`, and no
handshake completes, also when the peer starts it. Ze refuses a configuration that omits the leaf, and there is no
`auto`: VPP does not choose an address by its routes, as Linux does.

VPP keeps one source address for the interface, so the endpoint of each enabled peer
must be of the same family. Put IPv4 and IPv6 endpoints on two interfaces. A commit
that changes the address makes the interface again, which ends its sessions.

`backend kernel` refuses the leaf, because Linux chooses the address.

<!-- source: internal/plugins/iface/vpp/yang/ze-iface-vpp-conf.yang -- augment /iface:interface/iface:wireguard, leaf source-address -->
<!-- source: internal/plugins/iface/vpp/verify_wireguard_source.go -- verifyWireguardSourceTree -->
<!-- source: internal/plugins/iface/vpp/wireguard.go -- ensureWireguardInterfaceLocked -->
<!-- test: internal/plugins/iface/vpp/kept_test.go TestWireguardSourceOnVPP -->

### Packet mark of the tunnel

`fwmark` marks the encapsulated packets the tunnel sends, and 0 sets no mark. Ze
refuses a mark from 327680 to 393215 (`0x50000` to `0x5ffff`), which policy
routing uses, and one from 1509949440 to 1510014975 (`0x5a000000` to
`0x5a00ffff`), which the MPLS bypass uses. The kernel would look such a packet up
in the table of a policy or a bypass, and the tunnel could lose its peer. The
refusal holds on every router, whether or not it has a policy. Correct it with
another mark, for example `set interface wireguard wg0 fwmark 16`.
On `interface backend vpp`, `fwmark` is kernel-only (`ze:backend "kernel"`), and
any non-zero value is refused at YANG/verify (`verifyWireguardFWMarkTree`) and
in `CreateWireguardDevice`, because VPP routes WireGuard outer packets via
`WireguardPeer.TableID` (`fib vpp table-id`) rather than Linux packet marks.

<!-- source: internal/component/iface/wireguard_mark.go -- checkWireguardMark -->
<!-- source: internal/plugins/iface/vpp/verify_wireguard.go -- verifyWireguardFWMarkTree -->
<!-- source: internal/plugins/iface/vpp/wireguard.go -- CreateWireguardDevice -->
<!-- source: internal/core/iprule/marks.go -- PolicyRouteMarks, MPLSContextMarks -->
<!-- test: internal/component/iface/wireguard_mark_test.go TestWireguardMarkRefused -->

### Allowed IPs and policy address groups

Each peer's `allowed-ips` leaf-list uses `policy:address-member`, accepting
canonical CIDR prefixes, bare hosts (normalized to `/32` or `/128`), lone
`none`, and static `@<name>` references to `policy address-group` definitions
delivered via `ConfigReads: ["policy"]`.

- **Host bits refused:** a prefix with host bits set (such as `10.0.0.1/24`) is
  refused at validation and commit with the exact repair command to set the
  canonical network.
- **No duplicate prefixes across peers:** after expanding all `@group`
  references, two peers on the same WireGuard interface cannot carry the same
  prefix (distinct more-specific prefixes on different peers remain allowed).
- **Clearing allowed IPs:** setting `allowed-ips [ none ]`, referencing a group
  holding `none`, or referencing an inverted group that evaluates to an empty
  complement (`EmptyComplements`) alone replaces the peer's prefixes with an
  empty allowed-IP list on the kernel device (`ReplacePeers: true`), rather than
  retaining stale prefixes.
- **Startup boot hold:** `interface` declares narrow
  `BootHoldRoots: ["interface/wireguard"]` rather than a broad root-wide
  `HoldsBoot`. A WireGuard peer referencing an unknown or invalid policy group
  stops startup, while VPP startup pruning of kernel-only `interface/.../dhcp`
  and `interface/tunnel/.../gre/ttl` remains unaffected.

<!-- source: test/parse/wireguard-allowed-ips-group.ci -- WireGuard allowed-ips policy address-group resolution and host-bit refusal -->
<!-- source: test/parse/wireguard-allowed-ips-duplicate.ci -- WireGuard duplicate prefix across peers refused after group expansion -->
<!-- source: test/reload/wireguard-group-replace.ci -- WireGuard allowed-ips reload updates and clears kernel peer prefixes via policy group -->

### Routes to the peers on VPP

On Linux, the prefix of a WireGuard interface is enough to reach the tunnel
addresses of its peers. VPP needs a route with an address of the peer as its next
hop, and drops the packet without one. Ze adds these routes on the `vpp` backend.
They do not depend on `vpp lcp enabled`, and there is nothing to configure.

With `10.0.0.1/24` on the interface:

| `allowed-ips` of a peer | Routes that Ze adds |
|-------------------------|---------------------|
| `10.0.0.2/32` | `10.0.0.2/32` |
| `10.0.0.64/26` | `10.0.0.64/26` |
| `0.0.0.0/0`, or any other prefix that holds all of `10.0.0.0/24` | `10.0.0.0/25` and `10.0.0.128/25` |
| `192.168.10.0/24` | none: it is outside the prefix of the interface. Add a static route, or let a protocol give one, as on Linux |

A disabled peer gets no route. A `/32` or `/128` on the interface holds no address
of a peer, so it gives none either. An IPv6 link-local prefix gives none.

- **Another route wins.** The routes are under the VPP source `ze-wireguard` at
  priority `0x90`, behind those of the operator, of a protocol and of Linux. When
  such a route for the same prefix goes, the one of Ze is used again.
- **A commit changes only what differs.** A route goes before its peer, its
  address or its interface does. A peer that VPP holds as configured keeps its
  session. One that connected from an endpoint the configuration does not name is
  made again, as on Linux.
- **After a restart of Ze,** the routes that are still needed stay, the missing
  ones are added, and the others go.
- **When VPP refuses a route,** the commit fails with the answer of VPP.
- **When the `allowed-ips` of two peers overlap,** VPP sends by the first peer
  that matches, where Linux takes the longest prefix. Give each peer its own
  prefixes.

`vppctl show ip fib 10.0.0.2/32` shows the route and its source.

<!-- source: internal/plugins/iface/vpp/wireguard_routes.go -- wireguardRoutesWanted, settleWireguardRoutes, adoptWireguardRoutes, withdrawPeerRoutes, withdrawAddressRoutes -->
<!-- source: internal/plugins/iface/vpp/wireguard.go -- ConfigureWireguardDevice, samePeer -->
<!-- test: internal/plugins/iface/vpp/wireguard_routes_test.go TestWireguardPeerRoutesWanted, TestWireguardPeerRoutesFollowPeersAndAddresses, TestWireguardPeerRoutesAfterRestart -->

### Key material and `$9$` encoding

`private-key` and peer `preshared-key` are marked `ze:sensitive` in YANG.
The config parser auto-decodes `$9$`-prefixed values on load
(`internal/component/config/parser.go`); `ze config show` / `ze config
dump` always re-encodes them on output (`internal/component/config/cli/cmd_dump.go`),
so the plaintext base64 form never reaches the config file on disk. Public
keys are public and stored plaintext.

**`$9$` is JunOS-compatible obfuscation, not encryption.** Anyone with
read access to the config file (or the `database/` store) can trivially
recover the plaintext key via `secret.Decode`. The protection is on the
filesystem layer: `chmod 600 /etc/ze/ze.conf` (the store's tree is 0700 and
its files 0600, see [storage-backends.md](https://github.com/ze-software/ze/blob/main/docs/architecture/storage-backends.md)). This is the same posture ze uses for BGP
MD5 passwords, SSH secrets, MCP tokens, and API tokens.

<!-- source: internal/component/config/secret/secret.go -- Encode, Decode, IsEncoded ($9$ implementation) -->

### Reconciliation

On reload, `applyConfig` compares the new spec to the previously
applied spec via `wireguardSpecEqual`. Unchanged entries are a no-op; the
kernel is not touched and peer handshake state is preserved. A changed
entry, and every entry at the first apply after start, is then compared
with what the device holds, read through `GetWireguardDevice`: a device
that already holds the spec gets no write ("Writing only what differs"
above). Otherwise a single `ConfigureWireguardDevice` call sends the whole
spec with `wgtypes.Config{ReplacePeers: true}`, which makes the kernel
remove every current peer before it adds the configured ones
(`WGDEVICE_F_REPLACE_PEERS`): each peer starts again with no session and
no learned endpoint until its next handshake. The `vpp` backend replaces only
the peers that differ from what VPP holds. New wireguard entries get a
`CreateWireguardDevice` (via netlink) before the Configure call, and a device
the apply has just created is written without a read. Wireguard list
entries removed from config are deleted by Phase 4 reconciliation, same as
tunnels.

Peer names in config (`peer site2 { ... }`) are operator-chosen labels.
The kernel tracks peers only by public key, so the label can change
freely without affecting the handshake. `ze init` emits discovered peers
with synthetic names (`peer0`, `peer1`, ...) which operators typically
rename via `ze config edit`.

<!-- source: internal/component/iface/config_apply.go -- wireguardSpecEqual, wireguardPeerEqual -->
<!-- source: internal/component/iface/config_apply_held.go -- wireguardNeedsWrite, wireguardHolds -->
<!-- source: internal/component/iface/backend.go -- CreateWireguardDevice, ConfigureWireguardDevice, GetWireguardDevice interface methods -->

### Port conflict detection

`listen-port` participates in the same conflict-detection mechanism as
TCP services (web, ssh, mcp, etc.) with one Phase-5 extension:
`ListenerEndpoint` gained a `Protocol` field so wireguard's UDP ports
never clash with a TCP service on the same port. Two wireguards with
the same `listen-port` are rejected at reload time.

<!-- source: internal/component/config/listener.go -- ListenerEndpoint.Protocol, buildListenerService, CollectListeners, FindListenerConflict -->

### Dependencies

WireGuard peer and key configuration uses
[`golang.zx2c4.com/wireguard/wgctrl`](https://github.com/WireGuard/wgctrl-go),
the reference Go client maintained by the WireGuard authors (Donenfeld,
Layher). It is vendored under `vendor/golang.zx2c4.com/wireguard/wgctrl`
along with its transitive dependencies `github.com/mdlayher/genetlink`
and `github.com/mdlayher/netlink`. WireGuard has no RFC; reference
material is the original whitepaper
(https://www.wireguard.com/papers/wireguard.pdf), the Linux kernel
genetlink spec
(https://www.kernel.org/doc/html/latest/userspace-api/netlink/specs/wireguard.html),
and `wg(8)`.

## IPv6 Router Advertisements

Ze sends IPv6 Router Advertisements on a LAN unit, which is the job radvd does on
other systems. Hosts on the link build addresses by stateless address
autoconfiguration (SLAAC), learn a default router, and learn DNS resolvers. The
`iface-ra` plugin owns the socket, the timers, and the answers to Router
Solicitations (RFC 4861).

The `router-advertisement` container sits inside the per-unit `ipv6` container.
It carries `ze:os "linux"` and `ze:backend "kernel"`. The schema walker prunes
it on another platform, and a tree with `backend vpp` rejects it at config verify
with `feature not supported by backend "vpp"`.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container router-advertisement -->
<!-- source: internal/component/config/backend_gate.go -- ze:backend commit-time feature gate -->
<!-- source: internal/plugins/iface/ra/register.go -- iface-ra registration -->

### Send and accept are separate

An advertising interface tells hosts to send it their off-link traffic. Set
`ipv6 forwarding true` on that unit, or the kernel drops that traffic and every
host on the link loses connectivity. Linux forwards IPv6 only while
`net.ipv6.conf.all.forwarding` is 1 (or the receiving device's
`force_forwarding` is), so while any unit forwards Ze holds that switch at 1
and writes back each unit's own `forwarding` leaf, which the kernel overwrites
when the switch changes. Leave `accept-ra` at 0 unless the same
interface also learns from another router.

Config verify cannot catch this, because forwarding can arrive from a sysctl
profile after verify runs. Ze reports the state instead. The
`doctor-iface-ra-forwarding` check emits one warning for each advertising
interface whose `net.ipv6.conf.<device>.forwarding` is 0, and one for each whose
kernel forwards no IPv6 (`all.forwarding` 0 and the device's `force_forwarding`
not 1).

<!-- source: internal/plugins/iface/ra/doctor.go -- checkRAForwarding, doctor-iface-ra-forwarding -->

### Receiving advertisements needs the kernel backend

The `autoconf` and `accept-ra` leaves of the per-unit `ipv6` container each carry
`ze:backend "kernel"`. The kernel builds a SLAAC address only when Router
Advertisements reach the device it owns. On the kernel backend that device is
the NIC. On the vpp backend VPP owns the NIC and the kernel sees the Linux Control
Plane tap. VPP v26.06 keeps the advertisements that a port receives, so the tap gets
none and no address could appear. Real VPP v26.06 measurement (`vpp-slaac-tap`)
confirmed that neither a parent port LCP tap nor its VLAN sub-interface LCP tap
receives Router Advertisements or learns a SLAAC address even with `accept_ra=2`
and `autoconf=1`, while a kernel-owned interface and VLAN in the same container
learn SLAAC addresses on both.

Ze also turns `net.ipv6.conf.<device>.autoconf` and
`net.ipv6.conf.<device>.accept_ra` off on each tap it asked for. That is a guard: if an
advertisement did reach the tap, Linux would learn no address and no route from it. A
`sysctl` value of the operator for the device wins.

A tree that sets either leaf with `backend vpp` is rejected at config verify with
`feature not supported by backend "vpp" (supported: kernel)`, and the message
names the unit. This matches the refusal the `dhcp`, `dhcpv6` and
`router-advertisement` containers already carry.

<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf autoconf, leaf accept-ra -->
<!-- source: internal/component/config/backend_gate.go -- validateBackendFeatures, backendAnnotation -->
<!-- source: internal/component/iface/config_sysctl.go -- applySysctl emits the two keys -->
<!-- source: internal/component/iface/host_side_settings.go -- hostSideSettings.write, writeHostSideLeaf -->
<!-- source: internal/le/test/deployment/vppifacebgpslaac.go -- proveSLAACTap -->

### Container leaves

| Leaf | Type | Range | Unit | Default | Meaning |
|------|------|-------|------|---------|---------|
| `enabled` | boolean | | | `false` | Send advertisements on this unit. RFC 4861 Section 6.2.1 requires the default `false`, so a node never becomes a router by accident |
| `maximum-interval` | uint16 | 4..1800 | seconds | 600 | Longest wait between unsolicited advertisements (MaxRtrAdvInterval) |
| `minimum-interval` | uint16 | 3..1350 | seconds | 200 | Shortest wait between unsolicited advertisements (MinRtrAdvInterval) |
| `router-lifetime` | uint16 | 0..9000 | seconds | 1800 | How long hosts keep Ze in their default router list (AdvDefaultLifetime) |
| `hop-limit` | uint8 | 0..255 | | 64 | Value hosts put in the Hop Limit field of their outgoing packets. 0 states no value |
| `managed` | boolean | | | `false` | The M flag: hosts get their addresses from DHCPv6 |
| `other-config` | boolean | | | `false` | The O flag: hosts get other configuration, such as DNS, from DHCPv6 |
| `reachable-time` | uint32 | 0..3600000 | milliseconds | 0 | How long a host treats a neighbor as reachable after a confirmation. 0 states no value |
| `retransmit-timer` | uint32 | | milliseconds | 0 | Time between retransmitted Neighbor Solicitations on this link. 0 states no value |

Ze picks each unsolicited interval at random between `minimum-interval` and
`maximum-interval`, which keeps two routers on one link from synchronizing
(RFC 4861 Section 6.2.4). The first three advertisements after a start wait
16 seconds at most, so a new router is found quickly.

<!-- source: internal/core/ndp/schedule.go -- UnsolicitedInterval, MaxInitialAdvertisements -->

### Prefix list

Each `prefix` entry becomes one Prefix Information option (RFC 4861
Section 4.6.2). The list key is the prefix in CIDR notation. SLAAC needs a
64-bit prefix (RFC 4862 Section 5.5.3).

| Leaf | Type | Unit | Default | Meaning |
|------|------|------|---------|---------|
| `on-link` | boolean | | `true` | The L flag: hosts treat addresses in this prefix as on-link |
| `autonomous` | boolean | | `true` | The A flag: hosts build addresses from this prefix by SLAAC |
| `valid-lifetime` | uint32 | seconds | 2592000 | How long the prefix stays valid. 30 days. 4294967295 never expires |
| `preferred-lifetime` | uint32 | seconds | 604800 | How long addresses from the prefix stay preferred. 7 days |

<!-- source: internal/component/iface/config_ra.go -- raParsePrefixEntry, raDefaultValidLifetime, raDefaultPreferredLifetime -->

### Resolvers (RDNSS)

The `rdnss` container points a link at a resolver without a DHCPv6 server
(RFC 8106 Section 5.1). `server` is a leaf-list of up to 8 IPv6 addresses, and
all of them share one `lifetime`.

`lifetime` has no default, and the two zero-like cases stay apart because of
that.

| You write | Ze advertises | Hosts do |
|-----------|---------------|----------|
| No `lifetime` leaf | 3 x `maximum-interval` | Use the resolvers, and refresh them on each advertisement |
| `lifetime 0` | 0 | Stop using these resolvers |
| `lifetime 4294967295` | 4294967295 | Use the resolvers, and never expire them |

<!-- source: internal/component/iface/config_ra.go -- raUnitConfig.RDNSSLifetime, EffectiveRDNSSLifetime -->

`rdnss dns-source` chooses where the advertised resolvers come from: the
`dns-source` list of `docs/features/dns-resolver.md`. `configured` is
`server`, `received` is every IPv6 resolver Ze learned (DHCPv6 or an accepted
Router Advertisement), and `self` is the unit's own
global or unique-local address. `radius` is refused. With no `dns-source`
the list is `source [ configured received ]`, `mode first-usable`: a unit
with `server` set advertises exactly that, and a unit with none advertises
the learned resolvers instead of no RDNSS option.

| Case | What the RDNSS option carries |
|------|-------------------------------|
| a learned resolver | a lifetime no longer than what remains of the lease that supplied it, recomputed at every send |
| a resolver the unit stops advertising (lease withdrawn, `server` committed) | one advertisement, sent at once, with a second RDNSS option of lifetime 0 for it; past 8 withdrawals the rest go in the next advertisements, at the RA rate limit |
| withdrawals queued while nothing can be sent (the link is down) | at most 24, what the 3 advertisements of the initial burst carry; each older one dropped is logged at WARN, and hosts keep it until its last advertised lifetime ends |
| a loopback or zone-less link-local address | never advertised; each drop is logged at WARN with the path |
| a link-local address learned on another link (`fe80::1%wan0` on a LAN unit) | never advertised: the option carries no zone, so a host would query it on its own link (RFC 8106 Section 5.1); each drop is logged at WARN. One learned on the unit's own device is advertised |
| more than 8 selected | the first 8 in list order; the rest are logged |

<!-- source: internal/component/iface/ra_dns_source.go -- raSelectRDNSS, receivedEnd, raSelfAddress, logRDNSSSelection -->
<!-- source: internal/component/iface/ra_dns_source.go -- raOnLink, raOffLink, raUnitDevice -->
<!-- source: internal/plugins/iface/ra/advertiser.go -- advertiser.update, advertiser.build, advertiser.sent, advertiser.rdnssLifetime, retiringRDNSSMax -->

### Validation

The YANG ranges bound each leaf on its own. Config verify applies the cross-leaf
rules of RFC 4861 that no single range can express, and every one of them
rejects the commit.

| Rule | Rejected input | Message |
|------|----------------|---------|
| `minimum-interval` is at most 0.75 x `maximum-interval` | `minimum-interval 500` with `maximum-interval 600` | `above three quarters of maximum-interval` |
| `router-lifetime` is 0, or at least `maximum-interval` | `router-lifetime 300` with `maximum-interval 600` | `below maximum-interval, and not 0` |
| `preferred-lifetime` is at most `valid-lifetime` | `valid-lifetime 3600` alone | `preferred-lifetime 604800 is above valid-lifetime 3600` |
| The prefix carries no host bits | `prefix 2001:db8:1::1/64` | `host bits set below the prefix length, write 2001:db8:1::/64` |
| The prefix is not link-local | `prefix fe80::/64` | `the link-local prefix is not advertised` |

Two of these rows are traps worth reading twice.

`router-lifetime 0` is valid input, and it means that Ze advertises its prefixes
and its resolvers while it is not a default router (RFC 4861 Section 4.2). The
"at least `maximum-interval`" rule applies to every other value.

`preferred-lifetime` defaults to 604800, so lowering only `valid-lifetime` below
that number is rejected. Set both leaves together.

Ze rejects a prefix with host bits rather than masking them, because a masked
prefix advertises something the operator did not write.

<!-- source: internal/component/iface/config_ra.go -- raValidate, raParsePrefixEntry -->

### Example

A LAN unit that advertises one prefix, two resolvers, and itself as the default
router:

```ze
interface {
    backend kernel;
    ethernet lan {
        mac { match 00:00:5e:00:53:02; }
        unit 0 {
            ipv6 {
                address [ 2001:db8:1::1/64 ];
                forwarding true;
                router-advertisement {
                    enabled true;
                    maximum-interval 900;
                    minimum-interval 300;
                    router-lifetime 1800;
                    hop-limit 64;
                    prefix 2001:db8:1::/64 {
                        on-link true;
                        autonomous true;
                        valid-lifetime 86400;
                        preferred-lifetime 43200;
                    }
                    rdnss {
                        server [ 2001:db8:1::53 2001:db8:1::54 ];
                        lifetime 3600;
                    }
                }
            }
        }
    }
}
```

<!-- source: test/parse/iface-router-advertisement.ci -- accepted router-advertisement unit -->

### Send loop

One goroutine owns the socket and every timer of one sender. It joins `ff02::2`
to receive Router Solicitations, and it sends to `ff02::1`. Every advertisement
leaves with Hop Limit 255, which RFC 4861 Section 6.1.2 makes a receiver check.

A solicitation draws an answer after a random wait of 500 milliseconds at most,
and a burst of solicitations draws one answer, timed from the first of them.
Consecutive multicast advertisements stay 3 seconds apart, so a flood of
solicitations cannot become a flood of advertisements (RFC 4861 Section 6.2.6).
A sender that stops sends ONE advertisement with a Router Lifetime of 0, so each
host drops Ze from its default router list at once instead of waiting the
lifetime out (RFC 4861 Section 6.2.5). The RFC permits up to three. Ze sends one
because three leave in a single scheduler tick, so a receiver cannot tell them
apart and a link that drops one drops all three; radvd, FRR and BIRD each send
one as well.

Nothing leaves a link that is down. The next link-up event restarts the initial
burst.

A config change or a lease renew updates a running sender in place. It is never
restarted, because a restart would send the zero Router Lifetime above and
withdraw Ze from every host for nothing.

A unit with `ipv6 delegated-prefix <wan>` is in the CE role. Its advertisement
carries the unit's /64 with the L and A flags, and a Route Information option
(RFC 4191) for the whole delegated prefix. Both carry the lifetimes that remain of
the delegation at the moment of each send, so they never outlive it (RFC 9915
Section 6.3). Its Router Lifetime is the configured value only while its routing table
holds an IPv6 default route through the WAN device and the unit advertises a prefix;
otherwise it is 0 (RFC 7084 G-4 and L-4). When either is lost after a non-zero
Router Lifetime went out, an advertisement with Router Lifetime 0 leaves at once
rather than at the next periodic one (G-5), still carrying the prefix and route
while the delegation holds (L-3). The change back, when both hold again, leaves at
once the same way, and "at once" still keeps the 3 second spacing above. A /64 whose delegation ended is advertised once
with zero lifetimes, then dropped. A unit without `delegated-prefix` keeps its
configured Router Lifetime whatever the WAN does. A WAN whose device Ze cannot
resolve holds no default route, and Ze logs it at WARN, naming the LAN and the WAN,
when it starts failing, and at INFO when it resolves again.

Each CE unit follows one kernel routing table on a socket of its own, and learns the
IPv6 default routes by reading it. That is the table of the network instance the unit is
in, or the main table when it is in none, and a unit that moves goes to the other table
without a restart. The `unreachable` default route of an instance does not count. The sender waits for the first read, or for
an error, before it advertises. Every member of a multipath default route counts for
its WAN. A default route limited to a source prefix (`from S`) does not count.

Ze reads the table again when an IPv6 default route is added, replaced or removed, when
the kernel reports that it lost events, and after a link change if the kernel is set to
drop IPv6 routes without an event. A default route that changes during a read makes Ze
read once more, so a route removed at that moment is not kept. No other route calls for
a read, so BGP changes in a full IPv6 table do not. The read begins at once, unless
another one just ended: Ze then waits 100 ms, or nine times the duration of that read
if this is longer, so reads take a tenth of the time at most.

A read can pass over a route while other IPv6 routes are removed, as when a BGP peer
withdraws a full table. Ze then drops a default route that the read did not find only if
an event said that one through the same device was removed, and goes on reading until a
read is complete. Until then, two mistakes are possible: a default route lost with no
event is kept, and a WAN that lost one of its two default routes can count as having
none.

When the table cannot be opened or read, Ze logs it at WARN, naming the LAN, and tries
again after a wait that doubles from one second to 32. Until a read succeeds, `ze doctor`
shows the warning `doctor-iface-ra-default-routes` with the cause. Ze logs at INFO when a
read succeeds again. The Router Lifetime is 0 until a first read succeeds. After that, Ze
keeps the routes it last read until the next successful read.

<!-- source: internal/plugins/iface/ra/advertiser.go -- build, routerLifetime, urgent -->
<!-- source: internal/plugins/iface/ra/wan_defaults.go -- wanDefaults, settle, defaultsWatch, defaultsFollower, defaultsReader -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- wanResolver, holdsDefault, openDefaultsTable -->
<!-- source: internal/core/routewatch/maintable_linux.go -- MainTable, limitedToSource, hidesIPv6Losses -->
<!-- test: internal/plugins/iface/ra/wan_defaults_test.go -- TestWANDefaultRemovedDuringARead, TestWANDefaultsWhenReadsMayMiss -->
<!-- source: internal/component/iface/delegated_consumer.go -- runDelegationWorker, installDelegatedAddress -->

When Ze stops, each LAN gets one last advertisement with Router Lifetime 0, so its hosts
drop Ze as default router at once. It leaves at least 3 seconds after the one before (RFC
4861 Section 6.2.6), and all LANs wait at the same time. The stop of the daemon has about
3 seconds too, so a LAN whose last advertisement left just before the stop can miss it. Its
hosts then keep Ze until the lifetime runs out or the neighbor no longer answers.
<!-- source: internal/component/iface/reconcile_ra.go -- stopAllRASenders -->
<!-- test: internal/component/iface/reconcile_ra_test.go -- TestStopAllRASendersTogether -->
<!-- source: internal/plugins/iface/ra/sender_linux.go -- openRASocket, run, sendFinal -->
<!-- source: internal/core/ndp/schedule.go -- SolicitedDelay, SolicitedSendTime, MinDelayBetweenRAs -->

### Counters

| Metric | Type | Labels | Counts |
|--------|------|--------|--------|
| `ze_iface_ra_sent_total` | CounterVec | `interface` | Every advertisement put on the wire, unsolicited and solicited together |
| `ze_iface_ra_solicited_total` | CounterVec | `interface` | The advertisements that answered a Router Solicitation |

A solicited advertisement increments both counters, so `ze_iface_ra_sent_total`
stays the total.

<!-- source: internal/plugins/iface/ra/ifacera.go -- SetMetricsRegistry, incSent, incSolicited -->

## Plugin-Owned Devices (Macvlan)

Beyond the plugin-owned **address** registry (a plugin declares addresses ze
should keep on an interface), iface offers a plugin-owned **device** registry
for macvlan devices. A same-process plugin asks iface to maintain a
macvlan carrying a caller-chosen unicast MAC on a parent interface; iface
creates it, keeps it reconciled, and deletes it on release or after a crash. The
one consumer today is VRRP (one macvlan per group carrying the RFC virtual MAC),
but the mechanism is generic and carries zero VRRP knowledge.

An owned macvlan derives no IPv6 link-local of its own: iface sets its IPv6
address generation mode to none before bringing it up, because the MAC it
carries is the caller's choice (for VRRP, a MAC every router of the group
shares) and Linux would otherwise build the link-local's identifier from it. The
owner installs whatever IPv6 address the device needs.

The API is a small value struct plus three calls (mirroring the address
registry):

- `MacvlanSpec{Name, Parent, MAC, Mode}` -- `Parent` is the parent's OS device name.
  The owner chooses the mode, `MacvlanModeBridge` (the zero value) or
  `MacvlanModePrivate`. VRRP uses private mode, because in bridge mode the parent can
  answer ARP for the virtual address with its own MAC.
- `ComposeOwnedDeviceName(prefix, parentIfindex, id)` -- builds a deterministic,
  collision-free name `<prefix>-<parentIfindex>-<id>` that fits the 15-char
  IFNAMSIZ budget, rejecting (never truncating) an over-budget candidate.
- `RegisterOwnedMacvlan(owner, spec)`, `UnregisterOwnedMacvlan(owner, name)`,
  `UnregisterOwnedMacvlans(owner)`.

**Ownership marker.** The device's kernel link alias (IFLA_IFALIAS) carries
`ze:owned:<owner>`. The kernel ignores the alias in the RTM_NEWLINK that
creates a device (Linux limitation `LL-RTNL-NEWLINK-NO-ALIAS`,
`docs/architecture/linux-limitations.md`), so `CreateMacvlanDevice` creates the
device with its MAC, then sets the alias with a second message, and deletes the
device if that fails, before it sets the IPv6 address generation mode to none
and brings the device up. A crash between the two messages can leave an
unmarked device under a registered name; the reconcile pass adopts and re-marks
it. The reconcile pass reads ownership back from the kernel rather than remembering
history, so orphan cleanup works across restarts and crashes -- the one
structural difference from the address registry (which must track its own stale
interfaces because an address carries no owner).

**A name that the config takes.** When a `commit confirmed` window ends and the earlier
config has the name of a macvlan that was registered in the window, iface deletes the
macvlan. The pass leaves that registration alone until its owner registers or unregisters the
name again, which it does when its own config is back.
<!-- source: internal/component/iface/device_owner.go -- yieldOwnedMacvlan, resumeOwnedMacvlan, remakeOwnedMacvlan -->
<!-- test: internal/component/iface/name_takeover_test.go TestARevertTakesTheNameOfAnOwnedMacvlan -->

**Reconcile ordering.** The device pass runs inside the same reconcile as
addresses, BEFORE the address loops, in this order:

1. The macvlans with the `ze:owned:` alias that nobody registers are deleted. They go before
   any macvlan is made, because two of them can have one MAC address. VRRP gives the macvlan
   of a group another name when the group moves to another network card, with the same virtual
   MAC address, and Linux refuses to bring the second one up while the first is on that card
   ([the fact](https://github.com/ze-software/ze/blob/main/docs/architecture/iface/management.md#facts)).
2. The registered macvlans are created, or re-asserted on MAC, parent or mode drift by
   delete + recreate. A VIP registered on the device name via the address registry so lands
   on an existing device in the same pass, also on one that was made again. Another MTU is set
   in place: Linux lowers a macvlan with its parent and does not raise it again, and a macvlan
   that is made again takes the sockets of its owner away. Owned bridges follow.
3. The bridges and veths with the alias that no registration or link record names are deleted.

Each deletion requires BOTH one of those owned kinds AND the alias, so an operator's
own device, and a marked device of any other kind, is never touched. Macvlans are not
in the Phase 4 prune set (`zeManageable`) -- they are alias-guarded, not
YANG-managed.

**What the pass leaves out.** Two things keep a registered macvlan from being made, and
neither fails the pass or refuses the commit that runs it:

| Cause | What ends it |
|-------|--------------|
| Its parent is not there: a missing network card, or a bridge that the same commit deleted | The parent appears: the monitor events `interface/created` and `interface/up` start the pass again |
| The interface backend makes no macvlan. VPP and the systems other than Linux refuse `CreateMacvlanDevice` with `ErrMacvlanUnsupported` | The owner takes its registration back, as VRRP does when a commit to VPP is accepted |

The addresses registered on that macvlan wait with it. Its owner reports that it has no
device: VRRP does with `doctor-vrrp-group-waiting`. Any other refusal still fails the pass.
<!-- source: internal/component/iface/owned_macvlan.go -- makeOwnedMacvlan, deleteOrphanDevices -->
<!-- test: internal/component/iface/owned_macvlan_test.go -- TestOwnedPassDeletesBeforeItMakes, TestOwnedMacvlanWaitsForItsParent, TestOwnedPassOnABackendWithoutMacvlans -->

**When the interface backend changes.** A commit that leaves the kernel backend deletes the
macvlans with the `ze:owned:` alias first, because VPP does not see the devices of Linux. One that stayed
would hold the virtual address in Linux beside the group that VPP runs. When the new backend
does not load, or the commit is refused later, the macvlans are made again, and VRRP opens its
sockets on the new ones. A group is away meanwhile
([what VRRP does](https://github.com/ze-software/ze/blob/main/docs/architecture/vrrp/vrrp-first-hop-redundancy.md#a-commit-that-moves-the-interfaces-between-the-kernel-and-vpp-interrupts-a-group)).
Ze watches the links of the backend that is active after the switch, or after its undo. When it cannot, `ze doctor` reports `doctor-iface-monitor`.
<!-- source: internal/component/iface/backend_switch.go -- takeBackend, watchLinksOf -->
<!-- source: internal/component/iface/owned_macvlan.go -- removeOwnedMacvlans -->
<!-- test: internal/component/iface/owned_macvlan_test.go -- TestABackendIsLeftWithoutOwnedMacvlans -->
<!-- test: internal/component/iface/backend_watch_test.go -- TestBackendOfACommitIsWatched -->

A `ze doctor` check (`doctor-iface-macvlan`) probes kernel macvlan capability
(create + delete a throwaway device pair), and the gauge
`ze_iface_owned_devices{owner}` tracks the registry.

<!-- source: internal/component/iface/macvlan.go -- MacvlanSpec, ComposeOwnedDeviceName -->
<!-- source: internal/component/iface/device_owner.go -- RegisterOwnedMacvlan, alias marker, gauge -->
<!-- source: internal/component/iface/config_apply.go -- reconcileOwnedDevices (device pass) -->
<!-- source: internal/plugins/iface/netlink/macvlan_linux.go -- CreateMacvlanDevice -->
<!-- source: internal/plugins/iface/netlink/doctor.go -- doctor-iface-macvlan capability check -->

## Plugin-Owned Bridges and Links

A plugin compiled into ze that granted itself device name prefixes
(`iface.MustGrantOwnedDeviceNames`, from its `init()`) can also own bridges and
links. The engine checks the grant against the plugin's compiled registration
name, even when the endpoint uses an alias. To fork a plugin that holds a
grant, configure `bus { endpoint <name> { internal <granted-plugin>; process separate; } }`.
An `external` endpoint receives no grant, even when it runs the same binary.
See [Owned interface devices and firewall table contribution](https://github.com/ze-software/ze/blob/main/docs/architecture/api/process-protocol.md#owned-interface-devices-and-firewall-table-contribution).

**Bridges.** A plugin sends its complete set of bridges: name, MTU and
addresses. Each name lies inside one of its granted prefixes. iface records the
set and runs the owned-device pass before it answers, so the answer is the
kernel's outcome. The pass creates a missing bridge, sets its MTU, marks it
with the alias `ze:owned:<owner>` and brings it up, then makes the bridge's
addresses exactly the set's, leaving the kernel's IPv6 link-local in place. A
marked bridge already present, after a restart for example, is adopted: its MTU
and addresses are put back in place, and it is never deleted and re-made,
because that would drop the links that joined it. A name held by a bridge
without the owner's mark, or by a device of another kind, is refused and the
device is left alone. A bridge left out of the next set is deleted with the
plugin's links that joined it. When the kernel refuses a step, the pass's steps
are undone, the previous set is restored and reconciled again, and the request
is refused.

The bridge's addresses are kept by this pass, not by the plugin-owned address
registry: that registry is applied by the config-driven reconcile, which runs
later in the background, while the bridge request answers with the kernel's
result.

**Links.** A link is a veth pair: the host end is a member of an owned bridge
of the plugin, and the peer end is inside another process's network namespace.
The request names that namespace by a process id and the namespace's inode
number. iface opens `/proc/<pid>/ns/net` once, refuses the request when the
opened descriptor's inode differs, and creates the link through that
descriptor. The host end is named with `ComposeOwnedDeviceName` from the
plugin's first granted prefix, the bridge's interface index and a slot. The
kernel backend creates the pair in one message, with the peer end directly
inside the namespace under its final name, hardware address and MTU, so the
peer is never visible on the host. It then marks the host end, joins it to the
bridge and sets it up, and configures the peer through a netlink socket opened
in the namespace: its addresses (IPv6 without duplicate address detection),
link up, and one default route per gateway. When any step fails the pair is
deleted.

A link is made once and never re-made by a reconcile. When the process that
holds the namespace ends, the kernel removes the pair with the namespace, and
the next owned-device pass forgets a link record whose host end is gone. A
plugin may also remove the links recorded under a key it chose.

**Cleanup.** When a plugin process ends, the bridges and links it declared are
withdrawn and their devices deleted. The owned macvlans are not touched by
that cleanup: they are registered in process, not through the engine
operations. A withdrawal that fails is logged with the code
`doctor-iface-owned-device-cleanup`.

**Stop.** When the interface engine stops in an orderly way, it deletes every
device that carries the `ze:owned:` alias and is a macvlan, bridge or veth,
then closes its backend, both under one lock so no owned-device request lands
in between. Plugins stop together with no order, so an owner releasing its own
devices would race the backend close. The registrations stay, and an engine
that starts again re-asserts them. A device without the mark is never deleted.

**Configured names.** A configured interface name, or a veth peer name, that
lies inside a prefix a plugin granted itself is refused when the config is
parsed, naming the plugin and the prefix. The grants are made from `init()`,
so every process of the ze binary holds the same prefixes.

**Backends.** Only the kernel backend on Linux creates owned bridges and
links. The VPP backend refuses both, naming `set interface backend kernel`,
and the backend of a build for another system refuses both as unsupported. The gauge
`ze_iface_owned_devices{owner}` counts an owner's bridges and links with its
macvlans.

<!-- source: internal/component/iface/owned_bridge_link.go -- ReplaceOwnedBridges, CreateOwnedLink, RemoveOwnedLink, WithdrawOwnedDevices, reconcileOwnedBridges, reassertOwnedBridge, reconcileOwnedBridgeAddresses, forgetGoneOwnedLinks, deleteOwnedDevicesOnStop, closeBackendAfterOwnedDevices -->
<!-- source: internal/component/iface/owned_namespace_linux.go -- openOwnedLinkNamespace -->
<!-- source: internal/component/iface/config_apply.go -- reconcileOwnedDevices (bridge pass, orphan scan) -->
<!-- source: internal/component/iface/device_owner.go -- ownedDevicePrefixes, refuseGrantedDeviceName, updateOwnedDeviceGauge, RefuseUngrantedDeviceOwner -->
<!-- test: internal/component/iface/device_owner_test.go -- TestOwnedDeviceRefusalNamesForkedRegistration -->
<!-- source: internal/component/iface/config.go -- refuseDuplicateInterfaceNames -->
<!-- source: internal/component/iface/register.go -- the stop path -->
<!-- source: internal/component/iface/cmd/owned_devices.go -- ownedDevicesCleanup -->
<!-- source: internal/plugins/iface/netlink/owned_bridge_linux.go -- CreateOwnedBridge -->
<!-- source: internal/plugins/iface/netlink/owned_link_linux.go -- CreateOwnedLink, configureOwnedPeer -->

## Bus Topics

| Topic | Trigger | Payload |
|---|---|---|
| `interface/created` | First RTM_NEWLINK for an index | name, unit, type, index, mtu |
| `interface/up` | OperUp or OperUnknown+IFF_UP | name, unit, index |
| `interface/down` | Other oper states or RTM_DELLINK | name, unit, index; deletion also carries type and mtu |
| `interface/addr-added` | Usable address of the default network instance added, initial netlink dump, or retained address replay | name, unit, index, address, prefix-length, family, origin |
| `interface/addr-removed` | Such an address removed, its interface deleted, or its interface moved to a named instance | name, unit, index, address, prefix-length, family, origin |
| `interface/instance-addr-added` | The same for an interface in a named network instance | the fields of `addr-added`, table-id |
| `interface/instance-addr-removed` | The same for an interface in a named network instance | the fields of `addr-removed`, table-id |
| `interface/address-replay-request` | Consumer requests the active monitor's current usable addresses | none |
| `interface/router-discovered` | The kernel has a default route through this router from a Router Advertisement, a router with such a route that did not answer is heard again, or its neighbor entry gets the router flag back. The kernel writes no such route on an interface that accepts no advertisement | name, router-ip |
| `interface/router-lost` | The kernel deleted its default route through the router with the link up (`route-deleted`), the address of the router does not resolve with the link up (`unreachable`), the router is a host now (`became-host`; the kernel can keep its own route, and when it deletes it there is a `route-deleted` too), or the interface is deleted (`device-deleted`). A lifetime that ended gives this event when the kernel deletes the route, up to 30 seconds later | name, router-ip, cause |
| `interface/dhcp-acquired` | DHCPv4 ACK | name, unit, address, prefix-length, router, dns, lease-time |
| `interface/dhcp-renewed` | Renewal success | name, unit, address, prefix-length, router, dns, lease-time |
| `interface/dhcp-expired` | Lease timeout | name, unit, address, prefix-length, router, dns, lease-time |
| `interface/dhcp-replay-request` | Consumer requests the leases the DHCP clients hold | none |
| `interface/dhcp-held` | Answer to that request, once for each lease held | the fields of the last `dhcp-acquired` or `dhcp-renewed` event |

<!-- source: internal/core/iface/events/events.go -- interface event names -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- event payloads -->

The netlink monitor starts after the boot-time apply has assigned the
configured addresses, and a netlink subscription delivers only changes. It
therefore asks the kernel for every existing address on the subscribed socket
when it starts, and announces each before any later change: as
`interface/addr-added`, or as `interface/instance-addr-added` when its interface
is in a named network instance. Without that dump no consumer heard of an address that predated the
monitor: `connected` published no prefix for it, so the system RIB could not
prove a static gateway inside it, and a multipath group that also names a
device-only next-hop dropped that gateway. A consumer can meet the same address
announced twice (the dump overlapping a live change, or the kernel announcing
an IPv6 address again when its lifetimes change), so a consumer that counts
addresses keys them by identity: `connected` keeps the set of addresses that
cover each prefix, not a count of events.
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- start, ListExisting -->

The dump request goes to the kernel by unicast, while the subscribed socket
keeps receiving multicast address changes. Sending the request to those groups
would require `CAP_NET_ADMIN`, preventing a read-only daemon from starting.
The vendored netlink library patch keeps the two addresses separate, and a Linux test
reads the existing loopback address with that capability removed.
<!-- source: vendor/github.com/vishvananda/netlink/nl/nl_linux.go -- Send -->
<!-- source: internal/le/vendorpatch/netlink_subscribe_linux_test.go -- TestAddressSubscriptionDumpsWithoutNetAdmin -->

Links and addresses reach the monitor on two netlink subscriptions, and nothing
orders one against the other: an interface created and addressed straight away
(`ip link add`, then `ip addr add`) can deliver its address before the monitor
has read the link. The monitor then asks the kernel for that link by index and
announces the address under its name, so the address is not lost; the link's
own update still announces `interface/created` and its state afterwards. An
address whose link the kernel no longer holds is not announced, since its link
deletion follows.

The same race hides a network instance: the first address of an interface that
has just joined one can arrive before the message of the join. So on a router
with an instance the monitor asks the kernel for the interface of every added
address, and for its master. A router with no instance is asked nothing for an
interface the monitor knows. That a router has an instance is one fact of the
process, set once and never cleared: the monitor sets it when it first sees a VRF
device with Ze's mark, and the code that makes such a device must set it before it
makes one. Once it has a complete list of the links, the monitor also tells the
process that it watches them, so other readers of addresses learn "no instance" with
no request to the kernel. It takes that back when it stops or can have missed a link
message. An address read before the first instance is known is announced in the default instance, and
the message of the join moves it. An interface whose master is a VRF device with Ze's mark, and that device itself, are
in the instance, and their addresses go out as `instance-addr-added` with its
table. A VRF device without the mark is no instance. The monitor remembers the
table it announced each address in, and a removal names that table.

The kernel sends no address message when an interface gets another master and
keeps its addresses. The monitor learns it from the link message, and announces
each address it holds as removed from the old table and added to the new one. A
link message can be older than the last lookup, so one that disagrees with a held
address is checked against the kernel first. The message of the new master can also be
read before the message of an address that was removed ahead of it, as when a refused
commit takes a member out of its instance. So the monitor asks the kernel which addresses
the interface still has, and moves only those. One that is gone is withdrawn from its old
table when its removal is read, and is never announced in the new one.
<!-- source: internal/plugins/iface/netlink/monitor_instance_linux.go -- readLinkPlace, followLink, goneBeforeMove, followMembers -->
<!-- source: internal/core/vrfnet/links_linux.go -- InstanceTable -->
<!-- source: internal/core/vrfnet/inuse.go -- MarkInUse, InUse, Watching -->
<!-- test: internal/plugins/iface/netlink/monitor_instance_linux_test.go TestAddressEventsOfMember -->

A lookup can also fail because the kernel did not answer. An address of an
interface the monitor knows is then announced all the same, in the instance the
monitor last knew it to be in: where it already announced that address, or else
where the link messages placed the interface. The monitor logs that at WARN and raises a
`doctor-iface-netlink-read` error, at most once a minute, and a
later link message moves the address if its place was wrong. Only an address of an
interface the monitor has no name for stays unannounced until it changes. The
monitor logs it at WARN and raises a
`doctor-iface-address-unattributed` error naming the address, the index and
the kernel's error, with the commands that add the address again.
<!-- test: internal/plugins/iface/netlink/monitor_lookup_linux_test.go TestAddressOfKnownLinkSurvivesFailedLookup -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- resolveAddrLink, handleAddrUpdate -->
<!-- source: internal/plugins/iface/netlink/monitor_report_linux.go -- reportAddressUnattributed -->
<!-- source: internal/plugins/connected/connected.go -- routeObserver.prefixes, handleAddrAdded, handleAddrRemoved -->

A DHCP client announces a lease once. A consumer that can start later, such as
NTP, subscribes to `interface/dhcp-held` and then emits
`interface/dhcp-replay-request`. Each client repeats the leases it holds as
`dhcp-held`, a separate event, so that a consumer of `dhcp-acquired` does not act
twice on one lease. The answer and the live events have no common order. A
consumer therefore ignores a `dhcp-held` event for a unit that has sent a live
event since the request.
<!-- source: internal/core/iface/events/register.go -- DHCPReplayRequest -->
<!-- source: internal/plugins/iface/dhcp/dhcp_replay_linux.go -- heldLeases, replayLeases -->
<!-- source: internal/plugins/ntp/learned.go -- subscribe, storeHeld -->

A late subscriber emits `interface/address-replay-request` after subscribing
to the address events. The active monitor publishes its retained addresses as
ordinary `addr-added` and `instance-addr-added` events. Replay and live changes share one publication
order, so a removed address cannot return from an older snapshot. Requests
coalesce while a replay is pending. A request starts no backend and has no
answer when the interface provider is inactive.
<!-- source: internal/core/iface/events/register.go -- AddressReplayRequest -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- run, requestReplay, handleAddrUpdate, handleLinkUpdate -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- seedAddresses, replayAddresses, emitAddress, handleEvent -->

The VPP monitor seeds its retained addresses from the interface and address
API dumps. Monitor startup and complete address changes share a lock, so an
address changed during startup cannot overwrite the newer state with an older
dump. Stopping either monitor removes its replay subscription and joins its
worker before returning.
<!-- source: internal/plugins/iface/vpp/monitor.go -- StartMonitor, seedAddresses, stop -->
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- AddAddress, RemoveAddress -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- run, stop -->

Neighbor table changes are not a bus topic. These topics come from the
interface monitor, which starts only when an `interface` block configures a
backend, and BGP needs neighbor changes in every config. The interface
component registers the neighbor table in `internal/core/network` as a reader
and a watcher (`network.RegisterNeighborTable`). The BGP reactor starts the
watch when it starts, so a next hop naming another router on a shared subnet
carries that router's link-local (RFC 2545 Section 3) in the advertisements
made after the router's entry changes, with or without an `interface` block.

The watch loads the default backend when none is loaded, as the reader does.
The kernel backend watches with its own netlink subscription to neighbor
changes, which starts with a dump of the table, so an entry that existed
before the watch started is known and its deletion signals. If the kernel
flags that dump as interrupted, a deletion of an entry the watch never saw
signals too. It signals only when an IPv6 entry (global or link-local) appears,
goes away, changes its link-layer address, or crosses between resolved
(reachable, stale, delay, probe, permanent) and unresolved. A flip inside one
class signals nothing. Closing the backend, at a reload or at boot when the
interface component loads its backend a second time, ends that backend's
watch, and the interface component moves the watch to the backend that
replaced it and signals once, so BGP reads the new table and logs nothing. A
watch that ends any other way (its netlink subscription failed, or the backend
was closed with none in its place) is reported to BGP, which logs that the
table is not watched and starts the watch again after a delay that doubles
from one second to one minute. The
VPP backend refuses the watch, because it subscribes to no VPP neighbor event.
While no watch runs, BGP logs a warning that names the reason, and a next hop
sent without its router's link-local says that the table it read is not
watched.

<!-- source: internal/core/network/neighbors.go -- RegisterNeighborTable, NeighborWatcher, WatchNeighbors -->
<!-- source: internal/component/iface/neighbor_table.go -- watchIPv6Neighbors, followNeighborWatch -->
<!-- source: internal/plugins/iface/netlink/neighbor_watch_linux.go -- WatchNeighbors, neighborWatch.note -->
<!-- source: internal/plugins/iface/vpp/neighbor.go -- WatchNeighbors -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go -- neighborWatchWorker -->

BGP does not read `interface/addr-added` or `interface/addr-removed` either,
for the same reason: it needs address changes with or without an `interface`
block. The kernel backend package registers a watcher of the kernel address
table in `internal/core/network` (`network.RegisterAddressWatcher`) at init,
whichever backend is active, with its own netlink subscriptions to address and
link changes. On a router with a network instance, a link message signals when the
interface has another master, or became or stopped being the device of an instance. The BGP reactor opens the watch when it starts, re-reads the table on
each signal, starts a listener for a passive peer's local address that
appeared, on the port that peer listens on, stops it when the address goes
away, and re-settles RFC 2545 Section 3's
common-subnet condition. On a platform with no kernel backend the watch
cannot start, and BGP logs a warning that names the cause. Other consumers
(OSPF, the unnumbered donor, the connected-route plugin) still read the bus
topics. The unnumbered donor and the connected-route plugin read both pairs; OSPF
reads the pair of the default instance.

<!-- source: internal/core/network/addresses.go -- RegisterAddressWatcher, WatchAddresses -->
<!-- source: internal/plugins/iface/netlink/address_watch_linux.go -- watchKernelAddresses -->
<!-- source: internal/component/bgp/reactor/reactor_address_watch.go -- addressWatchWorker, addressSync.apply -->

Each RTM_NEWLINK also emits the current `up` or `down` state, including the first
update that emits `created`. An interface can exist before the monitor starts,
so its first observed update can already be a link failure.

<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- handleLinkUpdate -->

## Compound Commands (Auto-Ensure Parent)

When a command creates a sub-resource (VLAN unit, address) on an interface
that may not exist yet, the compound form auto-creates the parent:

| Command | Behavior |
|---------|----------|
| `create interface dummy name <name> unit <vid>` | Creates dummy `<name>` if missing, then creates VLAN `<name>.<vid>` |
| `create interface dummy name <name> address <prefix>` | Creates dummy `<name>` if missing, then adds address |
| `create interface bridge name <name> unit <vid>` | Creates bridge `<name>` if missing, then creates VLAN |
| `create interface bridge name <name> address <prefix>` | Creates bridge `<name>` if missing, then adds address |
| `create interface name <name> unit <vid>` | Direct form: parent must already exist |
| `create interface name <name> address <prefix>` | Direct form: interface must already exist |

The type keyword (`dummy`, `bridge`) is required when the parent does not
exist, because the system needs to know what kind of interface to create.
If the parent already exists with a different type, the command fails
(e.g., `create interface dummy name br0 unit 100` rejects if `br0` is a bridge).

Rollback: if the sub-resource creation fails after the parent was
auto-created, the parent is deleted. Pre-existing parents are never
deleted on failure.

The mechanism is driven by the `ze:ensure-exists` YANG extension on the
type containers (`dummy`, `bridge`). The dispatch system builds an ensure
chain at registration time and wraps the leaf handler automatically.

Telling those two rollback cases apart requires the creation handler to
report whether it created the resource or found it already present. That
report is mandatory: if a handler on an ensure-exists path returns no
`created` flag, the command is refused with `ensure-exists contract
violation` naming the handler, and the sub-resource step never runs.
Ze fails closed here rather than guessing, because each guess corrupts a
different case: assuming "created" would delete an interface the operator
already owned, and assuming "not created" would leave a half-built
interface behind.

`veth` has no compound form. Creating a veth creates a *pair*, so it needs
a peer name, and the ensure chain invokes parent handlers with no arguments
(it only knows the parent's name selector). There is nowhere in
`create interface veth name <name> unit <vid>` to put the peer, so veth is
deliberately absent from the table above; create the pair first, then use
the direct form on either end.

<!-- source: internal/component/iface/yang/ze-iface-cmd.yang — ze:ensure-exists on dummy, bridge; veth has none -->
<!-- source: internal/component/plugin/dispatch/ensure.go — WrapWithEnsureChain, BuildEnsureChain, wasCreated, ErrEnsureContract -->
<!-- source: internal/component/iface/cmd/manage.go — idempotent handleCreateTyped; handleCreateVeth requires a peer arg -->

## Backend Implementations

The `Backend` interface defines the contract between the `iface` component and
its backend plugins. Three implementations ship in tree, and coverage varies
per platform and dataplane. The table below lists each method against the
backend and whether it is wired or returns an error. `err` means the method is
implemented as a stub that rejects every call with a descriptive error. `real`
means the method drives the underlying mechanism. Cells with a footnote carry a
caveat.

| Category | Method | kernel (Linux) | VPP | stub (non-Linux) |
|---|---|---|---|---|
| **Lifecycle** | `CreateDummy` | real | real (CreateLoopback) | err |
| | `CreateVeth` | real | real (`pipe_create` / `pipe_delete` for untagged VPP `cross-connect`) | err |
| | `CreateBridge` | real | real (BridgeDomainAddDelV2) [3] | err |
| | `CreateVLAN` | real | real (CreateVlanSubif) | err |
| | `CreateTunnel` | real [1] | real for gre, gretap, ipip and vxlan; err for the other kinds | err |
| | `GetTunnelInfo` | real (rtnetlink) | real (GRE, GRETap, IPIP, VXLAN) | err | <!-- source: internal/component/iface/backend.go -- Backend.GetTunnelInfo; internal/plugins/iface/netlink/tunnel_linux.go -- GetTunnelInfo; internal/plugins/iface/vpp/tunnel.go -- GetTunnelInfo -->
| | `CreateWireguardDevice` | real (rtnetlink) | real (VPP wireguard plugin) | err |
| | `ConfigureWireguardDevice` | real (wgctrl) | real (VPP wireguard plugin) | err |
| | `GetWireguardDevice` | real (wgctrl) | real (VPP wireguard plugin) | err |
| | `CreateXFRM` | real (rtnetlink) | err (XFRM is Linux kernel only) | err |
| | `GetXFRMInfo` | real (rtnetlink+xfrm) | err (XFRM is Linux kernel only) | err |
| | `DeleteInterface` | real | real (DeleteLoopback/DeleteSubif) | err |
| **Address** | `AddAddress` | real | real (SwInterfaceAddDelAddress; pre-marks unicast IPv6 tentative when DAD active) | err |
| | `RemoveAddress` | real | real (SwInterfaceAddDelAddress; wraps ADDRESS_NOT_FOUND_FOR_INTERFACE as `os.ErrNotExist`) | err |
| | `ReplaceAddressWithLifetime` | real | real (idempotent refresh on exact existing prefix) [2] | err |
| | `AddAddressP2P` | real | err (PPP NCP not supported yet) | err |
| | `RemoveAddressP2P` | exact installed pair | err (PPP NCP not supported yet) | err |
| **Route** | `AddRoute` | real | err (use fib-vpp plugin) | err |
| | `RemoveRoute` | real | err (use fib-vpp plugin) | err |
| | `ListRoutes` | real | err (use fib-vpp plugin) | err |
| | `RouteLookup` | real (netlink route RouteGet), in each network instance | real (`IPRouteLookupV2` LPM), in `default` (`fib vpp table-id`) and named instances (`1000..1999`) | err |
| | `AddressIsLocal` | real (netlink route RouteGet), in each network instance | real (local path in VPP FIB), in `default` (`fib vpp table-id`) and named instances (`1000..1999`) | err |
| | `ListKernelRoutes` | real, in each network instance | real (`ip_route_v2_dump`), in `default` (`fib vpp table-id`) and named instances (`1000..1999`) | err |
| **Link state** | `SetAdminUp` | real | real (SwInterfaceSetFlags) | err |
| | `SetAdminDown` | real | real (SwInterfaceSetFlags) | err |
| **Properties** | `SetMTU` | real | real (HwInterfaceSetMtu, then SwInterfaceSetMtu) | err |
| | `SetMACAddress` | real | real (SwInterfaceSetMacAddress; structured `*opererr.Error` refusals) | err |
| | `MACChangeVerifier` (optional) | absent | real (`VerifyMACChange` via SwInterfaceDump; refuses zero-`L2Address` interfaces at live commit verify) | absent |
| | `GetMACAddress` | real | real (via SwInterfaceDump) | err |
| | `GetStats` | real | real (VPP stats segment) | err |
| | `ResetCounters` | real [4] | real (SwInterfaceClearStats) | err |
| **Query** | `ListInterfaces` | real | real (SwInterfaceDump, IPAddressDump per family; live `ip6_dad` state while monitor active) | real (net.Interfaces) |
| | `GetInterface` | real | real (SwInterfaceDump, IPAddressDump per family; live `ip6_dad` state while monitor active) | real (net.InterfaceByName) |
| | `GetLink` | real (no address dump; ENODEV is not-found) | real (SwInterfaceDump, no address dump) | real (net.Interfaces) |
| | `ListNeighbors` | real | real (neighbor dump) | err |
| **Bridge** | `BridgeAddPort` | real | real (SwInterfaceSetL2Bridge) | err |
| | `BridgeDelPort` | real | real (SwInterfaceSetL2Bridge) | err |
| | `BridgeSetSTP` | real (rtnetlink IFLA_BR_STP_STATE; works with a read-only /sys) | err (`applyConfigPass` skips when `BridgeSTPUnreported` on `vpp`; `stp true` refused) | err |
| **Mirror** | `SetupMirror` | real (tc mirred) | real (device SPAN) | err |
| | `RemoveMirror` | real | real (device SPAN) | err |
| | `ListMirrors` | real (tc filter dump) | real (SwInterfaceSpanDump) | err |
| **Monitor** | `StartMonitor` | real (netlink multicast) | real (WantInterfaceEvents, WantIP6DadEvents, IP6DadEnableDisable) | err |
| | `StopMonitor` | real | real | no-op |
| | `Close` | real | real | no-op |
| **Network instances** | `InstanceBackend` (optional) | real (VRF devices, rules and routes; needs `CONFIG_NET_VRF`) | absent (conditional Linux VRF mirroring uses `OpenBackend("kernel")` for LCP shadows) | absent |
| | `TableInstanceBackend` (optional) | absent | real (`ip_table_add_del`, `sw_interface_set_table`, `ListInstanceTables`, `ListInterfaceTableBindings`) | absent |
<!-- source: internal/component/iface/instance_backend.go -- InstanceBackend, TableInstanceBackend -->
<!-- source: internal/component/iface/backend.go -- MACChangeVerifier -->
<!-- source: internal/plugins/iface/vpp/mac_capability.go -- VerifyMACChange, macChangeRefusal -->

[1] `CreateTunnel` rejects an unknown kind with `unsupported tunnel kind
<k>`. Valid kinds are gre, gretap, ip6gre, ip6gretap, ipip, sit, ip6tnl,
ipip6, vxlan.

[2] VPP has no kernel-style address lifetimes: `ip_address_details` carries no
expiry and VPP runs no SLAAC. The VPP backend ignores `validLft`/`preferredLft`
and treats an exact already-present prefix on the same interface as an idempotent
refresh, while DHCPv6 leases on VPP are registered with
`iface.RegisterLeasedAddresses` (with `OsName -> Name` projection for Ze-created
interfaces) so commits spare them and the DHCPv6 client manages lease expiry.
IPv4 DHCP remains kernel-only.

[3] The VPP backend implements bridge domains, but no configuration reaches them:
the `interface bridge` list is accepted for the kernel backend alone.
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- list bridge, ze:backend -->

[4] Linux netlink API has no generic counter-reset syscall. The kernel
backend returns `iface.ErrCountersNotResettable` and the dispatch layer
falls back to a per-interface baseline-delta model: the current values
become a baseline and `GetStats` / `ListInterfaces` / `GetInterface`
subtract the baseline before returning, so the operator sees
"since last clear" values.

Raw snapshots also carry `counter-generation`, an opaque process-local
continuity token. The Linux backend reads counters and link lifecycle events
on one socket subscribed to `RTNLGRP_LINK`, so a delete and recreate at the same
ifIndex changes the token even if the replacement's counters have already
overtaken the previous values. Renames and ordinary down/up transitions preserve
it. Decreases in exported raw 64-bit counters change it; truncation to a 32-bit
wire counter does not.
<!-- source: internal/component/iface/iface.go -- InterfaceInfo.CounterGeneration -->
<!-- source: internal/plugins/iface/netlink/show_linux.go -- ListInterfaces, GetInterface -->
<!-- source: internal/plugins/iface/netlink/counter_linux.go -- counterSource.consume, counterStatsDecreased -->

Socket errors discard the incomplete snapshot and invalidate notification
history. The next successful read assigns fresh tokens rather than treating
possibly replaced interfaces as continuous. Backends without this metadata
report zero. Display-counter clearing only changes the baseline, not raw
continuity.
<!-- source: internal/plugins/iface/netlink/counter_linux.go -- counterSource.snapshot, counterSource.invalidate -->
<!-- source: internal/component/iface/counters.go -- ResetCounters -->

The backend owns this subscribed socket. `Close` stops its monitor, waits for
any bounded counter read, closes the socket and rejects later reads. The iface
component calls `Close` when replacing or shutting down its backend; direct
backend users must do the same.
<!-- source: internal/plugins/iface/netlink/backend_linux.go -- netlinkBackend.Close -->
<!-- source: internal/plugins/iface/netlink/counter_linux.go -- counterSource.close -->

Native callers can create a link exclusively and receive a raw-counter reader
bound to the original creation echo's index and generation. The backend validates
the current namespace, owns the subscribed socket, and copies the request before
taking its lock. Callers MUST keep the request immutable until creation returns
and MUST retain the backend until their last reader call; the backend owner MUST
then call `Close`. Readers own no separate socket. A renamed original remains
readable, including from another caller namespace. Deletion, movement, reuse,
lost notification history or backend closure permanently refuses that reader.
A current reply without statistics can recover on a later confirmed reply.
Returned totals are the current native raw values, without the display-reset
baseline. Callers MUST preserve the attempted flag and any partial link receipt
on failure: an uncertain send can have created a link without returning an echo,
and an echo followed by failure returns the original link with a permanently
refused reader. The backend does not delete that link on the caller's behalf.
<!-- source: internal/plugins/iface/netlink/counter_create_linux.go -- netlinkBackend.CreateLinkCounterReader, counterSource.finishCreate, counterSource.boundCounters -->
<!-- source: internal/plugins/iface/netlink/counter_create_request_linux.go -- newCounterCreateRequest, validateCounterCreatePayload -->

A failed creation grants a safe-retry receipt only when the original socket
received one matched negative acknowledgment, validated its original exclusive
creation request and consumed the complete batch without a transport or parser
failure. No creation echo may have been received. The returned error preserves
the native errno and exposes `NativeLinkCreationRejected`; the attempted flag
alone does not prove rejection. The same errno from an uncertain send or receive,
a partial echo, or an invalid later message grants no receipt. A caller retries
a name collision only after that definitive rejection and successful closure of
its original rejected resource. Other failures retain their original cleanup
owner; no name or index lookup supplies deletion or retry authority.
<!-- source: internal/plugins/iface/netlink/counter_create_rejection_linux.go -- counterCreateNegativeReply, completedCounterCreateRejection -->

Native PPP callers can bind an optional `NativePPPWriter` through the backend
retained at unit creation. Binding runs inside the original namespace helper:
the provider captures its route socket and obtains a positive creator-only
`PPPIOCGOWNER` receipt on the same retained original unit file, captured index
and unit. It retains the supported feature mask from that receipt.
<!-- source: internal/component/iface/native_ppp.go -- NativePPPBackend, NativePPPUnitOwner, NativePPPWriter -->
<!-- source: internal/plugins/iface/netlink/native_ppp_linux.go -- netlinkBackend.BindNativePPPUnit, nativePPPProbe, nativePPPCheckOwnerReply -->

The writer supports MTU, administrative state, alias, exact point-to-point
address pairs and simple IPv4/IPv6 routes. It preserves peer masks, including
IPv6 /64, and RouteReplace semantics. Address deletion additionally requires
the kernel's EXACT_ADDR_PAIR capability; matching and sibling preservation
happen under the native writer lock. An absent capability refuses the write.
<!-- source: internal/plugins/iface/netlink/native_ppp_request_linux.go -- nativePPPWriter.RemoveAddressP2P, nativePPPAddressRequest, nativePPPRouteRequest -->

The provider fills OWNER_FD during a short borrow of the original creator file,
sends once, then erases that descriptor slot before releasing the borrow. ACK
waiting happens afterward on the original socket. Unknown send, receive or
parse outcomes retain the transaction and prevent another mutation. `Settle`
receives the original ACK without resubmission. The writer can also observe
its original owner's optional passive retirement capability. That capability
must confirm successful closure of the original unit file, every short borrow
and its tracked library duplicate; a failed close grants no retirement. The
caller MUST finish accounting and disconnect and arrange original and seal
closure before final writer settlement. Successful unit retirement can end
uncertain transport custody, retaining the unknown outcome and its causes.
<!-- source: internal/plugins/iface/netlink/native_ppp_linux.go -- nativePPPWriter.mutate, nativePPPWriter.Settle, nativePPPResources.close -->
<!-- source: internal/component/iface/native_ppp.go -- NativePPPUnitRetirementOwner, ErrNativePPPUnavailable -->
<!-- source: internal/plugins/iface/netlink/native_ppp_retirement_linux.go -- observeUnitRetirementLocked, settleRetiredUnitLocked -->

A negative ACK validates the complete original request against its captured
digest and preserves the native errno. It proves a terminal kernel response;
an operation may have changed state before returning an error. The caller MUST
retain its effect and cleanup receipts after transport settlement. Historical
unknown-outcome errors remain available after successful physical socket Close
and permit final backend cleanup. A delayed settlement through `Settle` keeps
the causes its earlier waits met, and its matched NACK, as that history: every
later `Settle`, writer Close and backend Close returns them. A response the
write itself received is returned once and is not retained. A failed physical socket Close retains the
writer, backend resources and original cause. Close is attempted only once;
neither a later `os.ErrClosed` nor the socket number authorizes another close
or proves release.

This custody rule also covers construction. A socket Bind, name query or
original-unit probe failure attempts Close once. Successful physical Close
returns no writer. Failed Close returns a refused partial writer with zero
features, retaining the original socket and both failure causes in the backend
registry. It grants no mutation authority; callers retain the partial result
even when binding returns an error.
<!-- source: internal/plugins/iface/netlink/native_ppp_transport_linux.go -- nativePPPParseACK, nativePPPRejected -->
<!-- source: internal/plugins/iface/netlink/native_ppp_linux.go -- nativePPPWriter.closeOriginal -->
<!-- source: internal/plugins/iface/netlink/native_ppp_retirement_linux.go -- ClosePending -->
<!-- source: internal/plugins/iface/netlink/backend_linux.go -- netlinkBackend.Close -->

This provider does not itself establish that shared PPP session and client
consumers use it. Their entry-point and replacement controls prove that wiring.

Linux requires statistics to persist “across routine operations like bringing
the interface down and up” ([networking statistics documentation](https://docs.kernel.org/networking/statistics.html)).
Its generic statistics API provides no driver-reset epoch. A driver reset whose
new counters exceed the previous sample before the next read cannot be inferred
from these values; the token does not claim to detect it.
<!-- source: internal/plugins/iface/netlink/counter_linux.go -- counterStatsDecreased -->

### Kernel (Linux, default)

Pure netlink API via `vishvananda/netlink`, with WireGuard peer/key
operations via `golang.zx2c4.com/wireguard/wgctrl`. Every method is
implemented; the only caveats are `CreateTunnel` rejecting unknown kinds
and `ResetCounters` using baseline-delta (both noted above). No
iproute2 shell-outs. Non-Linux builds of this package compile into the
stub backend described below.

<!-- source: internal/plugins/iface/netlink/manage_linux.go -- CreateDummy/CreateVeth/CreateBridge/CreateVLAN/Delete/AddAddress/RemoveAddress/ReplaceAddressWithLifetime/AddAddressP2P/SetAdminUp/SetAdminDown/SetMTU -->
<!-- source: internal/plugins/iface/netlink/tunnel_linux.go -- CreateTunnel switch over 8 kinds -->
<!-- source: internal/plugins/iface/netlink/wireguard_linux.go -- CreateWireguardDevice/ConfigureWireguardDevice/GetWireguardDevice -->
<!-- source: internal/plugins/iface/netlink/bridge_linux.go -- BridgeAddPort/BridgeDelPort/BridgeSetSTP -->
<!-- source: internal/plugins/iface/netlink/mirror_linux.go -- SetupMirror/RemoveMirror via traffic control -->
<!-- source: internal/plugins/iface/netlink/route_linux.go -- AddRoute/RemoveRoute/ListRoutes/ListKernelRoutes -->
<!-- source: internal/plugins/iface/netlink/route_instance_linux.go -- listInstanceRoutes, routesTo -->
<!-- source: internal/plugins/iface/vpp/fib_instance.go -- resolveInstanceTables -->
<!-- source: internal/plugins/iface/netlink/neighbor_linux.go -- ListNeighbors, ResetCounters returning ErrCountersNotResettable -->
<!-- source: internal/plugins/iface/netlink/show_linux.go -- ListInterfaces/GetInterface/GetStats -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- StartMonitor/StopMonitor -->
<!-- source: internal/component/iface/counters.go -- ResetCounters baseline-delta fallback -->

### VPP (opt-in, via GoVPP)

Selected by the `backend vpp` leaf. Most methods drive the VPP binary API through GoVPP; the ones marked
`err` in the table above return `errNotSupported` with a string naming the reason. The channel to VPP is acquired
lazily on first method call; before the first successful acquire, every
method returns `iface.ErrBackendNotReady`.

With `vpp lcp enabled`, the default, these interfaces of VPP have a Linux device that
holds their addresses, so BGP and SSH can use them:

| Interface | Linux device |
|-----------|--------------|
| Ethernet port, VXLAN or GRETAP tunnel, dummy, bond | a TAP with the name of the interface in the configuration |
| GRE tunnel, IPIP tunnel, WireGuard | a TUN with that name |
| VLAN | a VLAN device on the TAP of its parent, such as `wan0.100` |
| Bond member, mirror destination | none: it carries the traffic of another interface |

An interface whose device cannot be made still forwards. [Linux devices of VPP
interfaces](../../guides/vpp/index.md#linux-devices-of-vpp-interfaces) gives the reasons and what
to do for each.
<!-- source: internal/plugins/iface/vpp/host_side.go -- EnsureHostSide, pairHostType -->
<!-- source: internal/component/iface/host_side_apply.go -- hostSidePass -->

The first call then reads the interfaces VPP already holds, so that Ze finds the
ones it made before. When VPP leaves that read unanswered, the call fails and the
next call reads again. An interface whose delete VPP does not answer, or refuses,
can be deleted by a later call.
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- ensureChannel, readNames -->
<!-- source: internal/plugins/iface/vpp/delete.go -- deleteByKindLocked -->
<!-- test: internal/plugins/iface/vpp/channels_test.go TestCommitViewKeepsFirstMissingAnswer, TestStoredDeleteOutlivesItsView -->

Under `opMu`, every VPP mutating operation, `GetLink`/`detailsByName`, and
`DeleteInterface` (with parameterized `b.deleters`) verifies the cached
`sw_if_index` against a live `SwInterfaceDump` (`resolveVerified` /
`resolveVerifiedLocked`) before touching VPP. A Ze-created interface must carry
tag `"ze:" + name`; a native port must match its native name with no `"ze:"`
tag. A clean 0-row dump evicts the stale alias and returns
`iface.ErrInterfaceNotFound`. When another live interface now occupies that
`sw_if_index`, Ze evicts only the stale name mapping (preserving the live
occupant), sends zero mutating or delete RPCs, and returns an `*opererr.Error`
wrapping `iface.ErrStaleInterfaceIndex`, which `takenAway` (`already_gone.go`)
preserves rather than hiding as already-gone.

To protect reused indices from delayed delete notifications, `DeleteInterface`
clears cached monitor addresses synchronously and marks the index released.
`monitor.handleEvent` checks `consumeReleased` (`wasReleased` from
`nameMap.removeReported`) and probes live occupants (`evictStaleAtLiveIndex`)
when an unexpected delete arrives, so delayed `ev.Deleted` events never wipe a
live occupant's addresses or emit a spurious `EventDown`.

Rolling back the removal of a managed interface (such as a VPP dummy) calls
`remakeHostSide` unconditionally in `wholeDevices.remake` after `makeAgain` and
before `giveBack` restores addresses, followed by `finishRemadeHostSides`, so
the LCP TAP pair and its synced addresses are restored even when an earlier undo
step already recreated the VPP device.

Whenever VPP allocates a fresh `sw_if_index` (in `finishCreateLocked` and in
`CreateVLAN` before `inheritParentMTU` and `setAdminUpLocked`),
`clearNewInputFeaturesLocked` queries live VPP MPLS input
(`mplsEnabledInterfaces`) and IPv4 uRPF (`urpfInstalledIPv4`) state and sends
disable RPCs only when VPP reports that index enabled, preventing stale state
from an external delete or crash from leaking onto a reused index.
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- resolveVerified, resolveVerifiedLocked, evictStaleAtLiveIndex, CreateVLAN -->
<!-- source: internal/plugins/iface/vpp/delete.go -- DeleteInterface, clearNewInputFeaturesLocked -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- handleEvent -->
<!-- source: internal/plugins/iface/vpp/naming.go -- removeReported, consumeReleased -->
<!-- source: internal/component/iface/already_gone.go -- takenAway -->
<!-- source: internal/component/iface/remade_device.go -- wholeDevices.remake -->
<!-- source: internal/component/iface/host_side_apply.go -- remakeHostSide, finishRemadeHostSides -->

A commit fails at the first request that VPP leaves unanswered, whatever that request
was. A step of the commit works on a view of the backend (`CommitView`), which keeps
the first missing answer and then sends nothing more, so no write follows a read that
hid its error. The step asks the view when it ends. A refusal by VPP is an answer.

| Missing | Error | Counted in `ze_iface_backend_timeouts_total` |
|---------|-------|---|
| the answer, within `ze.vpp.reply-timeout` | `ErrBackendTimeout`, `VPP did not answer within the limit` | yes |
| the connection the step began with | `ErrBackendNotConnected`, `Ze has no connection to VPP` | no |

Ze then undoes the steps before it, and the unanswered change too, because VPP can have
made it. Each request of the undo is sent, also after one that got no answer. A VPP that
restarted since the step began holds nothing of it and is sent nothing.

From the start of the undo, the earlier config is the running one and is owed to VPP
until its apply succeeds, so a new VPP process never gets the refused one. While it is
owed after an undo that did not finish, `ze show doctor` reports
`doctor-iface-vpp-restore`. The next connection or the next interface commit pays it.

A commit first takes the refused one back, and only then compares its own config with the
running one. So a second commit of the same config is applied whole, and Ze never has more
than one refused commit to take back. A tunnel that both commits change is made twice: as
the earlier config has it, and then as the new one does. When VPP does not answer that
undo, or refuses it, the new commit does not start and the undo stays owed.

When the first interface config is refused, no earlier one exists. A new connection to the
same VPP then changes nothing, and the next interface commit removes what the refused one
made.

The plugin declares 2 seconds for the verify and 10 for the apply. In a build with the
VPP backend, the reply limit is added once to the first and twice to the second: 12 and
30 seconds at the default limit of 10.
<!-- source: internal/component/iface/commit_step.go -- commitStep, missingAnswerError, oweUndo, endOwedUndo, afterOwedUndo, commitBudgets -->
<!-- source: internal/component/iface/backend.go -- CommitView, ErrBackendTimeout, ErrBackendNotConnected -->
<!-- source: internal/component/iface/config_apply.go -- applyBackendStep, applyConfig, payOwedApply -->
<!-- source: internal/component/iface/rate.go -- publishBackendTimeouts -->
<!-- test: internal/component/iface/commit_step_test.go TestIfaceCommitFailsOnAnyMissingAnswer, TestHiddenReadLeavesABondMemberInPlace, TestCreateWithoutItsTagIsUndone, TestIfaceBudgetsFollowReplyLimit, TestRefusedCommitCommittedAgainIsApplied, TestEveryRefusedCommitIsTakenBack, TestFirstCommitThatIsRefusedIsTakenBack -->
<!-- test: internal/component/iface/restored_test.go TestRefusedCommitIsNotPutBackAfterVPPRestart, TestRefusedOperationsAreTakenBack -->

Nothing makes the interface plugin wait for the GoVPP handshake, so its first
apply can run before VPP answers. An apply whose step meets that answer is
deferred whole rather than failed: it creates nothing, reports no error, logs
`iface config: apply deferred, the vpp backend has not connected yet` at info
level, and the plugin performs it in full (loopbacks and their LCP pairs, MTU,
admin state, addresses) when `vppevents.EventConnected` fires, then logs
`iface config: deferred apply performed` at info level. A commit that arrives
first replaces the deferred apply. Any other error still fails the apply. A
deferred apply that then fails is logged as a warning that names the error and
the fix, and stays deferred, so the next commit is measured against what the
dataplane was last told. Nothing retries it on a timer: only a VPP restart
(`vppevents.EventReconnected`) or the next commit does.

After a VPP restart, `vppevents.EventReconnected` reloads the backend to drop the
dead channel and its name map. A new VPP process holds none of the interfaces Ze
made, so Ze then applies the whole interface config as at boot: loopbacks,
tunnels, LCP pairs, MTU, admin state and addresses. When the same VPP process
answers again after a lost API connection, everything is still there, and Ze
performs a deferred apply, or makes the LCP pairs that are missing and reconciles
the addresses. When it cannot tell which
of the two happened, it applies everything. A commit in progress ends first.

If VPP does not take the config back, the error is logged and
`ze show doctor` reports `doctor-iface-vpp-restore` with the fix. The next apply
that succeeds clears it. The same finding reports a config that was committed before
VPP connected and that VPP then refuses. While VPP is connected and interfaces are
configured, if reading VPP's interface table (`sw_interface_dump`) fails or produces
an empty name map, `ze show doctor` reports `doctor-iface-vpp-name-map-empty`
(`iface-vpp-name-map`, fix `ze request plugin restart interface`), staying silent while
VPP is stopped or unreachable.
<!-- source: internal/component/iface/config_apply.go -- reconcileOnVPPEvent, clearRestoreFailure -->
<!-- source: internal/plugins/iface/vpp/doctor_runtime.go -- checkIfaceVPPNameMap -->
<!-- source: internal/plugins/iface/vpp/register_doctor_codes.go -- codeDoctorIfaceVPPNameMapEmpty, codeDoctorIfaceVPPDADInactive -->

The firewall, the traffic control and the static routes in named tables follow:
each is applied again once this pass has ended, even when it failed, because the
interfaces that exist still need their filters. The same followers also apply
again after a commit undo (`switchBack`) or failed backend leave (`leaveBackend`)
returns the interfaces to VPP, once that apply ends or once a deferred return
owed apply finishes. `iface.FollowDataplaneRestored` is how they wait for it,
and `RestoreFollower.InterfacesWaitForVPP` answers whether interfaces currently
wait for VPP to receive a pending apply (false when nothing is owed, when only
the undo of a refused commit is owed, or when VPP already refused the owed apply).

Under `firewall backend vpp`, the VPP interface backend asks `vpp.LinkHold`
before raising any interface: newly created or restarted VPP links stay admin
down until the firewall binds its ACLs (with parents raised before their VLAN
sub-interfaces), and newly created IPIP, GRE, and WireGuard tunnels receive a
waiting deny ACL before returning from creation so no packet crosses while the
tunnel is down. Every interface creation and deletion invalidates any filtered
mark on a reused `sw_if_index`, `DataplaneRestarted` reads the same-process
verdict directly from `vpp.LinkHold`, and the interface monitor checks VPP's live
flags (`ADMIN_UP` and `LINK_UP`) through its look worker rather than reading
`SwInterfaceEvent.Flags` as state: a new waiting link was never announced `up`, so
it emits no `interface/down` while waiting or on an initial port without a cable,
publishes `interface/down` once on refusal if never announced, emits
`interface/up` once when the link is raised with carrier (including when a monitor
starts for links raised while no monitor was listening), and leaves an up link
whose firewall re-apply refuses still up while VPP keeps carrier. When the hold
turns off, `ReleaseWaitingLinksWhenHoldOff` sweeps
leftover deny ACLs and raises waiting links.

<!-- source: internal/component/iface/config_apply.go -- applyConfig, applyOwedConfig, reconcileOnVPPConnected, reconcileOnVPPReady, dataplaneRestarted, interfacesWaitForVPP -->
<!-- source: internal/component/iface/restored.go -- FollowDataplaneRestored, RestoreFollower.InterfacesWaitForVPP, notifyDataplaneRestored -->
<!-- source: internal/component/iface/backend_switch.go -- switchBack, leaveBackend -->
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- DataplaneRestarted, CreateVLAN, SetAdminUp, SetAdminDown -->
<!-- source: internal/plugins/iface/vpp/link_hold.go -- raiseInterfaceLink, requestAdminUpLocked, bindTunnelDenyACLLocked, BeginOpenCommit, EndOpenCommit, HasWaitingLinks, ReleaseWaitingLinksWhenHoldOff -->
<!-- source: internal/plugins/iface/vpp/kept.go -- finishCreateLocked, forgetDeleted -->
<!-- source: internal/plugins/iface/vpp/query.go -- detailsIsUp, detailsToInfo -->
<!-- source: internal/plugins/iface/vpp/monitor_look.go -- runLook, lookOnce -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- startMonitor, handleEvent, handleTerminalDown, collectMissedUpsLocked -->
<!-- test: internal/component/iface/restored_test.go TestInterfacesSayWhetherTheyWaitForVPP, TestReturnToVPPTellsTheFollowers -->
<!-- test: internal/plugins/iface/vpp/restored_test.go TestDataplaneRestartedWhenTheProcessIsUnknown, TestClosedBackendRefusesACall -->
<!-- test: internal/plugins/iface/vpp/link_hold_test.go TestSetAdminUpWaitsForTheFilter, TestEveryCreateDropsTheMark, TestRaiseUsesTheConnectionOfTheMoment, TestUnansweredRaiseIsAMissingAnswer, TestMonitorIsSilentForAWaitingLink, TestLinkLeftDownIsPublishedDown, TestMonitorThatStartsReadsTheWaitingLinks -->
<!-- test: internal/plugins/iface/vpp/monitor_look_test.go TestLookAnnouncesEachChangeOnce, TestWaitingLinkIsAnnouncedByItsHold, TestWaitingLinkThatWasUpIsAnnouncedDownOnce -->

An MTU on a NIC goes to its link first (`hw_interface_set_mtu`), which hands
the frame size to the driver, so a NIC that takes no larger frame refuses it and
the commit fails naming the interface, the asked MTU, the link MTU VPP reports
and the `set interface ethernet <name> mtu <link MTU>` command that fits it. VPP
then writes the new MTU on every sub-interface of that NIC. The protocol MTUs
(`sw_interface_set_mtu`) follow, with the per-protocol values left at 0 so each
tracks the L3 MTU. That message alone is never enough: VPP stores it without
reading the link, so it would accept `mtu 9000` over a NIC capped at 1500. An
interface whose frame size VPP cannot change (a loopback, a tunnel) takes the
protocol MTU alone, up to the link MTU it reports, and a sub-interface is bounded
by its parent's link MTU.

Some DPDK drivers change the frame size of a stopped port only: i40e answers
`EBUSY` while the port runs, and VPP relays it as `Busy`. A raise that meets that
answer on an interface that is admin up is retried with the port stopped: Ze sets
the interface down, raises the link, and sets it up again, which interrupts the
link for that moment. An MTU the link already carries never stops the port, since
the protocol MTU serves it, and an interface left down because VPP would not set
it up again fails the commit saying so.

VPP creates a VLAN sub-interface down, and drops every packet for it. Ze sets up each
one it creates. The first apply after a start also sets up a configured VLAN that VPP
already holds and that is down. A later apply leaves it, so a VLAN that an operator
took down stays down.
<!-- source: internal/component/iface/config_apply.go -- applyConfigPass -->
<!-- test: internal/component/iface/instance_ports_test.go TestStartRaisesAVLANThatWasThere -->

A VLAN sub-interface Ze creates in VPP takes its parent's MTU: VPP creates it with
an MTU of 0, which it reads as 9000, so without this a parent with no `mtu` leaf
at 1500 would carry a 9000 VLAN. A configured VLAN that VPP already holds, left by
an earlier run, a VPP startup script or linux-cp mirroring a Linux VLAN, gets its
parent's MTU the same way when VPP has none on it; one that already carries an MTU
keeps it. A sub-interface whose MTU VPP refuses is deleted
and the create fails. So is one whose `ingress-qos-map` or `egress-qos-map` VPP
refuses to program: left in place, the existing VLAN would let the commit succeed
with its QoS maps not applied.

Ze sets no MTU on a linux-cp tap itself. With `lcp sync` true, the default, VPP's
linux-cp copies every MTU change of a paired interface to its tap, on the VPP
side and on the Linux side, and gives a sub-interface with no MTU its parent's
(`lcp_itf_mtu_change` and `lcp_itf_pair_sync_state` in
`src/plugins/linux-cp/lcp_interface_sync.c`, VPP 25.10). With `lcp sync false`
the tap keeps the MTU it was created with, which is the drift that leaf
describes.

<!-- source: internal/plugins/iface/vpp/mtu.go -- SetMTU, setLinkMTU, setProtocolMTU, linkRefusal, raiseStoppedLink, inheritParentMTU -->
<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- CreateVLAN -->
<!-- source: internal/component/vpp/startupconf.go -- GenerateStartupConf -->

During live commit verification, `verifyMACChanges` queries optional
`MACChangeVerifier` backends for every configured MAC change across registered
interface kinds (skipping unchanged MACs, bond members, absent devices, and
offline validation). On VPP, `VerifyMACChange` reads `SwInterfaceDetails`
without mutating dataplane state and refuses interfaces with an all-zero
`L2Address` (no hardware L2 address, such as `local0` or L3 tunnels) with a
structured `*opererr.Error` and exact `delete <config-path> mac address` fix
command before apply modifies any interface. Interfaces with a non-zero
`L2Address` proceed to apply, where any VPP `SwInterfaceSetMacAddress` refusal
(including driver `UNIMPLEMENTED` or `INVALID_SW_IF_INDEX`) returns a structured
`*opererr.Error` naming the interface, VPP device class, requested MAC address,
named VPP API error, and runnable fix command while rolling back earlier steps.

<!-- source: internal/component/iface/backend.go -- MACChangeVerifier -->
<!-- source: internal/component/iface/mac_verify.go -- verifyMACChanges -->
<!-- source: internal/plugins/iface/vpp/mac_capability.go -- VerifyMACChange, macChangeRefusal -->

The first release supports the kernel backend and the VPP backend. On VPP,
routes, stats, counter reset, neighbour table, mirrors, and STP are the
main gaps against feature parity.

Across VPP failure-lifecycle events (`docs/guide/vpp.md`,
`docs/research/vpp-deployment-reference.md`):

- On `vpp/withdrawn`, the monitor publishes sorted `addr-removed` /
  `instance-addr-removed` followed by sorted `down` events while retaining
  its `b.names` mapping so connected/static routes withdraw cleanly without
  tearing down connections during brief Form 1/Form 2 restarts (`vpp/lost` alone
  publishes no interface withdrawal).
- On `vpp/recovered`, the monitor replays live VPP interface `up` and
  addresses; on `vpp/adopted` (Form 1 reconnect with live VPP state intact), the
  monitor renews its GoVPP `SwInterfaceEvent`/DAD subscription channel without
  emitting false down/withdrawal events, while `iface` reconciles VPP state
  without requiring a config reload.
- `iface-vpp` registers the `iface-vpp` VPP presence check and
  `iface-vpp-ports` recovery condition, and runs `runLatePortWorker`
  (`pollAbsentPorts` via `AbsentPortTracker`): any configured VPP port absent at
  boot/reconnect is polled periodically on `sw_interface_dump` and emits
  `interface/created` (`"ethernet"`) as soon as VPP creates it so `iface` binds
  and programs it with zero config commit.

<!-- source: internal/plugins/iface/vpp/ifacevpp.go -- full Backend implementation, SetPortBindingState, runLatePortWorker, pollAbsentPorts -->
<!-- source: internal/plugins/iface/vpp/register.go -- checkVPPInterfacesPresent, checkVPPRecoveryPorts -->
<!-- source: internal/plugins/iface/vpp/query.go -- ListInterfaces/GetInterface/GetMACAddress/SetMACAddress via SwInterfaceDump, IPAddressDump (fillAddresses), SwInterfaceSetMacAddress -->
<!-- source: internal/plugins/iface/vpp/monitor.go -- StartMonitor/StopMonitor, publishWithdrawn, publishRecovered, renewAdopted -->
<!-- source: internal/plugins/iface/vpp/naming.go -- ze short name <-> VPP SwIfIndex map -->
<!-- source: internal/component/iface/register.go -- subscribeReconcileOnReady -->
<!-- source: internal/component/iface/restored.go -- FollowDataplaneRestored -->
<!-- source: internal/component/iface/config_apply.go -- AbsentPortTracker, applyConfigPass -->

### Stub (non-Linux)

On darwin, macOS, BSD, and Windows the kernel backend package compiles
to a stub whose constructor succeeds. `ListInterfaces`, `GetInterface` and
`GetLink` read the host's interfaces through the Go standard library, so `ze init`
discovers them and writes an initial config: the loopback is typed by its
flag, and any other interface with a hardware address is classified as
ethernet. Every other method returns
`"interface management not supported on <GOOS>"`. `StopMonitor` and
`Close` are no-ops. The stub exists so the rest of the daemon can load
and the binary remains testable on developer machines; real interface
management requires Linux.

The stub never installs itself as the default silently. A macOS daemon
can list its interfaces, but any config-driven reconciliation that
creates, addresses or changes one sees the explicit error and rejects
under exact-or-reject.

<!-- source: internal/plugins/iface/netlink/backend_other.go -- stubBackend, unsupported() returning "not supported on <GOOS>" -->
<!-- source: internal/plugins/iface/netlink/show_other.go -- ListInterfaces/GetInterface/GetLink via net.Interfaces -->


## Original native VLAN custody

A kernel VLAN created through Ze retains its original CREATE transaction,
resource birth and transport. One backend-local initialization lock publishes
that transport for both synchronous creator rollback and first worker admission.
The route socket is opened on the caller before launching the worker, preserving
its namespace. A failed open publishes no transport and permits a later retry;
a successful open is never replaced by another admission. Close retains the
original worker until its actual completion channel closes. A stopped admission
with an unjoined worker returns a bounded pending result; a retry cannot reopen
the transport or report successful release before that original worker returns.
A cleanup operation that times out ends its current turn and retains its next
resource cursor. A later Close starts with that next resource, so a repeatedly
timing-out original cannot starve its retained siblings. The original failure,
worker and transport remain owned until their cleanup is confirmed.
<!-- source: internal/plugins/iface/netlink/native_access_linux.go -- initializeOps, beginLocked, close, closeWithContext -->
<!-- source: internal/plugins/iface/netlink/native_access_worker_linux.go -- loop, join -->
<!-- source: internal/plugins/iface/netlink/native_access_worker_linux.go -- run -->

Capturing a native map lease requires that retained creator record; matching
discovery labels cannot reconstruct it.
While a map lease remains live, Ze refuses deletion of that VLAN or a parent
whose deletion would remove it, conflicting name-based map writes, and closing
or replacing its backend. An unknown original request retains its transaction
and socket for a later bounded join; caller expiry does not publish another
owner or authorize stamping a matching replacement. Preexisting VLANs remain
available through ordinary interface discovery without gaining this lease.
<!-- source: internal/component/iface/native_access.go -- ResolvePreparedAccess, NativeVLANProvider -->
<!-- source: internal/plugins/iface/netlink/native_access_linux.go -- createDirect, captureNativeVLANDirect, legacyTargetLocked, closeDirect -->
<!-- source: internal/plugins/iface/netlink/native_access_worker_linux.go -- JoinNativeVLAN -->
<!-- source: internal/plugins/iface/netlink/native_access_transport_linux.go -- nativeVLANTransaction -->
<!-- source: internal/plugins/iface/netlink/native_access_delete_linux.go -- deleteLinkOriginalLocked -->
