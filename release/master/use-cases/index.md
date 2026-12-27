# Where would you put Ze?

Eight places in a network, and the problem Ze solves in each. Ze is pre-release, so try them in a lab first.

1. **1**Carry traffic between other networks
2. **2**Easily refuse the routes you should not accept
3. **3**One session for each exchange member
4. **4**Announce a service only while it works
5. **5**Drop an attack at the edge of your network
6. **6**Connect broadband customers
7. **7**Keep the office online when a router fails
8. **8**Join your sites over the Internet

**1**Transit router

## Carry traffic between other networks

Your customers pay you to reach the rest of the Internet. Their traffic crosses your routers, and each router has to know every route.

- Takes full Internet tables from several providers and picks the best path
- Works as a route reflector, so your routers do not each need a BGP session with all the others
- Marks each neighbour as a customer, a peer or a provider, so routes do not leak between providers
- Finds the way across your network with OSPF or IS-IS, and uses BFD to notice a dead link

 [See the configuration](https://ze-software.net/release/master/guides/bgp-role/) **2**Internet edge

## Easily refuse the routes you should not accept

A customer leaks a full table, or a neighbour announces somebody else's prefix. Your edge has to say no by itself.

- Checks the origin of each route with RPKI
- Builds each customer's prefix list from the IRR
- Uses the same IRR list in the firewall

Instead of the bgpq4 job and the prefix lists it writes.

 [See the configuration](https://ze-software.net/release/master/use-cases/transit-edge-rpki/) **3**Internet exchange

## One session for each exchange member

Without a route server, every member of an exchange needs a session with every other member.

- Each member keeps one BGP session, with Ze
- Ze passes on the routes and leaves the next hop alone
- Traffic goes straight between members, never through Ze

Instead of a full mesh of member sessions.

 [See the configuration](https://ze-software.net/release/master/use-cases/route-server/) **4**Anycast and high availability

## Announce a service only while it works

The server is up, the DNS process on it is dead, and the network still sends users there.

- Runs your own check every few seconds
- Announces the service address after the check passes
- Withdraws it when the check fails, if you set `withdraw-on-down`, so users reach another site

Instead of ExaBGP and its healthcheck program.

 [See the configuration](https://ze-software.net/release/master/guides/bgp-healthcheck/) **5**DDoS protection

## Drop an attack at the edge of your network

Attack traffic enters through one router and crosses your whole network to reach the server.

- Learns what normal traffic looks like, and raises the alarm when it changes
- Sends a FlowSpec rule to your own edge routers, which drop the attack where it enters
- Can start with the alarm alone, so you can check it before you trust it

 [See the configuration](https://ze-software.net/release/master/guides/ddos-mitigation/) **6**Internet provider

## Connect broadband customers

Each home needs a login, an address and a speed limit before the first packet goes through.

- Ends the PPPoE or L2TP session of each customer
- Asks your RADIUS server who they are
- Gives them an address and announces the route

 [See the configuration](https://ze-software.net/release/master/guides/pppoe/) **7**Office or campus

## Keep the office online when a router fails

Every PC and phone knows one gateway address. If the router that holds it dies, they all go offline.

- Two routers share one gateway address with VRRP
- The standby router takes it over when the first one fails
- Nothing changes on the PCs and phones

Instead of keepalived beside your routing software.

 [See the configuration](https://ze-software.net/release/master/guides/vrrp/) **8**IPsec and WireGuard tunnels

## Join your sites over the Internet

Your branch office and your cloud servers reach the main site over ordinary Internet lines that you do not control.

- Builds IPsec tunnels with IKEv2, to another Ze or to strongSwan
- Builds WireGuard tunnels where both ends support it
- Routes through both, with static routes or a routing protocol

Instead of strongSwan, WireGuard tools and a routing daemon set up separately.

 [See the configuration](https://ze-software.net/release/master/use-cases/site-to-site-vpn/)

## More ways to use Ze

- [AS112 anycast DNS inside a network](https://ze-software.net/release/master/use-cases/as112/)

 Use Ze as an AS112 anycast DNS node inside a network, with peer configs for FRR, BIRD, VyOS, Junos, and Cisco IOS XR.
- [ExaBGP Migration](https://ze-software.net/release/master/use-cases/exabgp-migration/)

 Convert an ExaBGP config and run existing process scripts with Ze.
- [BGP performance testing with Ze](https://ze-software.net/release/master/use-cases/bgp-performance/)

 Route-server performance tests with le perf sender, receiver, and JSON reports.
- [FlowSpec Injection](https://ze-software.net/release/master/use-cases/flowspec-injection/)

 Inject and withdraw FlowSpec rules through an authorized workflow with visible state and logs.
- [Chaos-Tested BGP Peering](https://ze-software.net/release/master/use-cases/chaos-tested-peering/)

 Check BGP convergence and recovery with deterministic chaos scenarios.
- [AS-Path Topology](https://ze-software.net/release/master/use-cases/as-path-topology/)

 Use the Looking Glass AS-path graph to investigate routing visibility and changes.
- [Home and SMB FTTP CPE](https://ze-software.net/release/master/use-cases/fttp-cpe/)

 Deploy Ze as a Linux FTTP CPE with PPPoE, DHCPv6-PD, Router Advertisements, DHCPv4, LAN DNS forwarding, and nftables NAT.
- [Campus and IGP edge (OSPF, IS-IS, BFD, and VRRP)](https://ze-software.net/release/master/use-cases/igp-edge/)

 Run OSPFv2 with BFD or dual-stack IS-IS alongside VRRPv3 first-hop redundancy and uplink tracking.
- [Fleet configuration management](https://ze-software.net/release/master/use-cases/fleet-management/)

 Enroll managed Ze devices to a central TLS hub, push live config changes, and resolve local divergence with audit logs.
- [Immutable appliance A/B lifecycle and safe rollback](https://ze-software.net/release/master/use-cases/appliance-lifecycle/)

 Build immutable gokrazy Ze appliances, push A/B testboot updates, guard edits with commit confirmed, and back up live ZeFS state.

**Every example, with its neighbors and its tests**

Use these pages when you want Ze to play a concrete role in a network.

Each example brings together the Ze configuration, the neighboring router configuration, and the lab checks for that setup. The feature guides describe individual settings; these pages explain how to combine them for a network role.

| Example | Ze role | Network side | Evidence |
| --- | --- | --- | --- |
| [AS112 anycast DNS inside a network](https://ze-software.net/release/master/use-cases/as112/) | Authoritative AS112 DNS sink plus BGP origin for the AS112 covering prefixes | VyOS, Junos, Cisco IOS XR, BIRD, and FRR receive the routes from Ze | Existing AS112 interop scenarios cover the DNS server, BGP redistribution, origin AS, communities, and the covering-prefix guard |
| [ExaBGP migration](https://ze-software.net/release/master/use-cases/exabgp-migration/) | Ze as a replacement engine for an existing ExaBGP deployment | Existing ExaBGP config and process scripts are converted or bridged into Ze | The migration command, compatibility bridge, and staged workflow are linked to implementation sources |
| [BGP performance testing with Ze](https://ze-software.net/release/master/use-cases/bgp-performance/) | Ze provides the sender, receiver, timing, and JSON report for a route-server performance test | FRR, BIRD, Ze, or another DUT receives and exports generated BGP routes | Existing Ze performance tooling supplies the report; the page links to AMS-IX, LINX, and bgperf prior art |
| [Route server at an IXP](https://ze-software.net/release/master/use-cases/route-server/) | RFC 7947 route server with member policy, ADD-PATH, and RPKI validation | IXP members establish one eBGP session and receive eligible member routes | Configuration checks, replay, Adj-RIB-Out inspection, and restart behavior |
| [Transit edge with RPKI](https://ze-software.net/release/master/use-cases/transit-edge-rpki/) | Dual-transit Internet edge with origin validation and deterministic preference | Two transit providers advertise full or partial tables | RPKI state changes, failover, prefix-limit, memory, and convergence checks |
| [FlowSpec injection](https://ze-software.net/release/master/use-cases/flowspec-injection/) | Authorized source or relay for FlowSpec rules | Mitigation automation and enforcing BGP peers | Commit, propagation, enforcement, expiry, and withdrawal checks |
| [Chaos-tested BGP peering](https://ze-software.net/release/master/use-cases/chaos-tested-peering/) | Peer configuration tested against deterministic failures | A controlled peer or route-server scenario | Recorded seed, replay, property deadlines, shrinking, and recovery checks |
| [AS-path topology](https://ze-software.net/release/master/use-cases/as-path-topology/) | Looking Glass graph for one prefix and its visible paths | Authenticated workbench or public Looking Glass clients | Peer, prefix, route, and graph inspection before and after changes |
| [Home and SMB FTTP CPE](https://ze-software.net/release/master/use-cases/fttp-cpe/) | PPPoE WAN client, DHCPv6-PD + RA, DHCPv4 server, LAN DNS forwarding, nftables MSS/NAT | ISP access concentrator (`accel-ppp`) and LAN hosts | Topology interop against `accel-ppp` plus PPPoE, DHCP, and DNS `.ci` tests |
| [Site-to-site IPsec and WireGuard VPN](https://ze-software.net/release/master/use-cases/site-to-site-vpn/) | Route-based IKEv2 IPsec on Linux XFRM VTI interfaces or kernel WireGuard tunnels | strongSwan 6.1.0 responder or WireGuard peer | strongSwan interop scenarios, QEMU kernel cipher proofs, and reload `.ci` tests |
| [Campus and IGP edge](https://ze-software.net/release/master/use-cases/igp-edge/) | OSPFv2 + single-hop BFD or dual-stack IS-IS with VRRPv3 and uplink tracking | FRR IGP peers and keepalived VRRPv3 standby router | FRR OSPF/IS-IS/BFD interop and keepalived VRRPv3 Docker and QEMU labs |
| [Fleet configuration management](https://ze-software.net/release/master/use-cases/fleet-management/) | Central TLS hub enrolling managed devices, pushing live configs, and resolving divergence | Managed Ze devices booting from hub or local cache | Managed-fleet `.ci` tests covering enrollment, freeze, live push, adopt, and revert |
| [Immutable appliance A/B lifecycle](https://ze-software.net/release/master/use-cases/appliance-lifecycle/) | Gokrazy read-only appliance with `--testboot` A/B OTA, `commit confirmed`, and ZeFS backups | Operator workstation running `./bin/ze-host` over HTTPS and SSH | QEMU `appliance-ota` and `appliance-config` labs plus commit-confirmed and backup `.ci` tests |

What each example holds:

- A topology with clear addresses and ASNs.
- A full Ze config for the role.
- The neighboring router or daemon config.
- The verification command or lab scenario that tests the important behavior.

Reference-only material stays in [Documentation](https://ze-software.net/release/master/docs/). Raw interop evidence stays in [Labs](https://ze-software.net/release/master/labs/).

How much is tested? [Completion by use case](https://ze-software.net/release/master/quality/rfc-compliance/profiles/) counts the RFC requirements that the tests verify for each role. The [labs](https://ze-software.net/release/master/labs/) show Ze beside other programs, and the [documentation](https://ze-software.net/release/master/docs/) describes each setting.
