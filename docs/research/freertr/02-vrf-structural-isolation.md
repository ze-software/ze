# freeRtr's VRF as Structural Isolation

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr implements VRF (Virtual Routing and Forwarding) as genuine structural isolation, not policy filtering. Each VRF has its own IP forwarders, transport protocols, routing tables and multicast groups. VRFs are not fully disjoint: they share one JVM, one platform-wide MPLS label table (`tab/tabLabel.java`) and the global configuration lists in `cfgAll`. Since November 2026 an operator can also leak routes between them with one command.

## VRF Configuration Object: cfgVrf

The `cfgVrf` class reveals the scope of isolation through its fields:

```java
// src/org/freertr/cfg/cfgVrf.java
public class cfgVrf implements Comparable<cfgVrf>, cfgGeneric {
    public String name;

    // Dual-stack forwarding planes
    public ipFwd fwd4;         // IPv4 forwarder -- own route tables, interfaces, protocols
    public ipFwd fwd6;         // IPv6 forwarder -- completely independent

    // IP protocol cores
    public ipCor4 core4;       // IPv4 core (header parsing, checksum)
    public ipCor6 core6;       // IPv6 core

    // ICMP handlers
    public ipIcmp4 icmp4;
    public ipIcmp6 icmp6;

    // Multicast handlers
    public ipMhost4 mhst4;     // IGMPv4
    public ipMhost6 mhst6;     // MLDv6

    // Transport protocols -- per-VRF instances
    public prtUdp  udp4, udp6;
    public prtLudp ludp4, ludp6;
    public prtDccp dccp4, dccp6;
    public prtSctp sctp4, sctp6;
    public prtTcp  tcp4, tcp6;

    // The one label of the VRF per family (label4mode per-vrf)
    public int label4comm, label6comm;
```

Every transport protocol (TCP, UDP, SCTP, DCCP, LUDP) exists as a separate instance per VRF per address family. This is not a reference to a shared instance with a VRF filter: each VRF has its own socket tables, connection tracking, and port space.

## VRF Allocation: allocThisVrf()

The `allocThisVrf()` method shows how a VRF boots as a complete networking stack:

```java
public synchronized void allocThisVrf() {
    core4 = new ipCor4();
    core6 = new ipCor6();
    icmp4 = new ipIcmp4();
    icmp6 = new ipIcmp6();
    mhst4 = new ipMhost4();
    mhst6 = new ipMhost6();
    ipx = new ipxFwd(name);

    fwd4 = new ipFwd(core4, icmp4, mhst4, name, name + ":4");
    fwd6 = new ipFwd(core6, icmp6, mhst6, name, name + ":6");
    fwd4.other = fwd6;    // cross-reference for dual-stack operations
    fwd6.other = fwd4;

    // Each transport protocol gets its own per-VRF forwarder
    udp4  = new prtUdp(fwd4);    udp6  = new prtUdp(fwd6);
    ludp4 = new prtLudp(fwd4);   ludp6 = new prtLudp(fwd6);
    dccp4 = new prtDccp(fwd4);   dccp6 = new prtDccp(fwd6);
    sctp4 = new prtSctp(fwd4);   sctp6 = new prtSctp(fwd6);
    tcp4  = new prtTcp(fwd4);    tcp6  = new prtTcp(fwd6);
}
```

The `fwd4.other = fwd6` cross-linking enables dual-stack operations (like getting the IPv6 interface matching an IPv4 interface) while keeping the forwarding planes otherwise independent.

## ipFwd: Per-VRF Forwarding Engine

`ipFwd` is the forwarding engine. Each instance carries:

```java
// src/org/freertr/ip/ipFwd.java
public class ipFwd implements Runnable, Comparable<ipFwd> {
    public final int ipVersion;
    public final String cfgName;
    public final String vrfName;

    // Cross-AFI reference
    public ipFwd other;

    // Per-VRF routing tables
    public final tabGen<ipFwdRoute> staticU;    // static unicast
    public final tabGen<ipFwdRoute> staticM;    // static multicast
    public final tabGen<ipFwdLeak> leaks;       // routes taken from other VRFs
    public tabRoute<addrIP> connedR;            // connected routes
    public tabRoute<addrIP> directR;            // direct routes
    public tabRoute<addrIP> labeldR;            // labeled routes
    public tabRoute<addrIP> actualU;            // computed unicast RIB
    public tabRoute<addrIP> actualM;            // computed multicast RIB
    public tabRoute<addrIP> actualF;            // computed flowspec RIB

    // Per-VRF interface list
    public final tabGen<ipFwdIface> ifaces;

    // Per-VRF protocol bindings
    public final tabConnect<addrIP, ipFwdProto> protos;

    // Per-VRF routers (routing protocol instances)
    public final tabGen<ipRtr> routers;

    // Per-VRF MPLS infrastructure
    public final tabGen<ipFwdTrfng> trafEngs;   // TE tunnels
    public final tabGen<ipFwdMpmp> mp2mpLsp;     // MP2MP LSPs
    public final tabGen<rtrLdpNeigh> ldpNeighs;  // LDP neighbors
    public final tabGen<rtrLdpTrgtd> ldpTarget;  // targeted LDP

    // Per-VRF multicast groups
    public final tabGen<ipFwdMcast> groups;

    // Per-VRF policy infrastructure
    public final tabListing<tabPbrN, addrIP> pbrCfg;     // PBR
    public final tabListing<tabNatCfgN, addrIP> natCfg;   // NAT
    public final tabGen<tabNatTraN> natTrns;              // active NAT translations

    // VPN route targets
    public long rd;
    public List<Long> rtImp, rtExp;
```

Every `ipFwd` instance is a self-contained forwarding domain with its own:
- **Routing tables** (unicast, multicast, flowspec, labelled, static, connected, direct)
- **Interface table** (which interfaces belong to this VRF)
- **Protocol connection table** (`protos`) binding upper-layer protocols to ports/addresses
- **Routing protocol instances** (OSPF, BGP, IS-IS, etc.)
- **MPLS state** (LDP neighbours, TE tunnels, MP2MP paths), but labels come from the shared `tabLabel` table
- **NAT and PBR tables** (per-VRF policy)
- **Multicast group table**

## Protocol Binding via protos

The `protos` field is a `tabConnect<addrIP, ipFwdProto>`, a connection table that maps (interface, address, protocol-number) tuples to protocol handlers. This is how TCP, UDP, and other transport protocols register themselves within a specific VRF:

```java
// Registration:
protos.add(ifc, trg, ntry.proto, ntry.proto, ntry, "" + upper);

// Lookup (four-level fallback):
prt = protos.get(lower, pck.IPsrc, pck.IPprt, pck.IPprt);  // exact match
prt = protos.get(null, pck.IPsrc, pck.IPprt, pck.IPprt);    // any interface
prt = protos.get(lower, null, pck.IPprt, pck.IPprt);         // any source
prt = protos.get(null, null, pck.IPprt, pck.IPprt);          // wildcard
```

(Excerpt shortened: each step runs only when the one before it found nothing.) The four-level fallback enables increasingly specific bindings: a socket listening on all interfaces in a VRF, or bound to a specific interface and source address. Because each VRF has its own `protos` table, port 80 in VRF "customer-A" is completely unrelated to port 80 in VRF "customer-B".

## VRF Accessor Methods

The `cfgVrf` class provides protocol-agnostic accessors that select the right instance based on address family:

```java
public ipFwd getFwd(addrIP adr) {
    if (adr.isIPv4()) return fwd4;
    else return fwd6;
}

public prtTcp getTcp(addrIP adr) {
    if (adr.isIPv4()) return tcp4;
    else return tcp6;
}

public prtUdp getUdp(addrIP adr) {
    if (adr.isIPv4()) return udp4;
    else return udp6;
}
```

This means a caller like `BGP peering session` asks its VRF for the TCP instance, and gets the one scoped to that VRF and address family. The BGP code itself does not need to know about VRF isolation: it just uses whatever TCP stack its VRF provides.

## Explicit Route Leaking: ipFwdLeak

`src/org/freertr/ip/ipFwdLeak.java` (214 lines, first commit 2026-11-03) adds a direct leak from one VRF's computed table into another. The test `cfg/rout-static29.tst` ("static route leaking") shows the syntax, target VRF first:

```
ipv4 leak v2 v1 prefix-list all4 dist 254
ipv6 leak v2 v1 prefix-list all6 dist 254
```

A leak holds its source `ipFwd` and optional `distance`, `metric`, `tag`, `tracker`, `prefix-list`, `route-map` and `route-policy`. During the target's table computation, `ipFwdTab.leaks2table` walks the source's `actualU` (and `actualM` for multicast) and passes each route through `convPrefix`:

```java
// src/org/freertr/ip/ipFwdLeak.java, shortened
public tabRouteEntry<addrIP> convPrefix(tabRouteEntry<addrIP> rou) {
    if (dist >= tabRouteAttr.distanMax) return null;
    if (track != null && !track.getStatus()) return null;
    rou = tabRoute.doUpdateEntry(rtrBgpUtil.sfiUnicast, 0, rou, roumap, rouplc, prflst);
    if (rou == null) return null;
    if (dist > 0) rou.best.distance = dist;
    // metric and tag likewise
    return rou;
}
```

The full computation and the incremental one (`updateTableRouteEntry`) both consult `leaks`. Three points matter for a comparison:

- **The filter is optional.** `ipv4 leak v2 v1` with no list leaks every route.
- **Leaks can chain.** The source table includes routes that were themselves leaked in, so a route can pass from A to B to C. The test uses distance 254 in both directions, which keeps native routes preferred.
- **It reads the source object directly.** The target's computation dereferences `ntry.src.actualU`. Isolation is a default here, not an impossibility.

Leaking is not the only crossing. A policy-routing entry with `setVrf` calls `forwardPacket` on the other VRF (`ip/ipFwd.java`), and BGP VPN import and export move routes by route target.

## Structural vs. Policy-Based Isolation

| Approach | How it works | Failure mode |
|----------|-------------|--------------|
| **Filtered** | One route table, each lookup or route tagged and filtered by VRF | A missed filter leaks routes |
| **Separate tables, shared process** (Linux VRF, Ze) | One kernel FIB table per VRF device; sockets are bound to the device | An unbound socket or a stray routing rule crosses over |
| **Separate objects** (freeRtr) | Each VRF has its own tables, sockets and protocols as Java objects | Only an explicit reference crosses: leak, PBR, VPN import |

Linux VRF is not a shared table with filters. Each VRF device selects its own FIB table.

With freeRtr's approach each VRF has its own `tabRoute` objects, its own `prtTcp` instance and its own LDP neighbour table. A routing protocol in one VRF cannot affect another by accident, because they register with different `ipFwd` instances.

## How Different VRFs Can Run Different Protocol Stacks

Because each VRF allocates its own `ipFwd`, the `routers` table (type `tabGen<ipRtr>`) per VRF determines which routing protocols run. One VRF can run OSPF + BGP while another runs IS-IS + RIP. The router configurations are bound per-VRF in the config:

```
vrf definition customer-a
 rd 65000:1

router ospf4 1
 vrf customer-a
 ...

router bgp4 1
 vrf customer-a
 ...

vrf definition customer-b
 rd 65000:2

router isis4 1
 vrf customer-b
 ...
```

Each routing protocol instance registers itself in the `routers` table of its VRF's `ipFwd`. Route computation runs per-VRF: when VRF "customer-a" recomputes its routing table, it only considers protocols registered in `fwd4.routers` for that VRF.

## Why This Matters for Multi-Tenancy

**Security.** There is little shared surface at the routing layer. Everything still runs in one JVM, so a VRF is not a protection boundary against exhausted memory or a process crash.

**Predictability.** Each `ipFwd` is a `Runnable` with its own thread (`startThisVrf`, `run`), which waits on `triggerUpdate` and calls `ipFwdTab.updateEverything(this)`. A slow computation in one VRF does not hold the thread of another, although they compete for CPU.

**Flexibility.** Tenants can run different protocols, label modes, policies and NAT configurations.

**Simplicity.** `ipFwd` works on its own tables and interfaces. Its VRF name and number serve logging, sorting and export rather than filtering.

## Relevance to Ze

A Ze **network instance is a VRF**. `features/network-instance.md` declares it `experimental` with `partial` scope.

```
network {
    instance red  { table 1001; interface [ eth1 ]; }
    instance blue { table 1002; interface [ eth2 ]; }
}
```

### How Ze isolates

| Layer | Mechanism | Path |
|-------|-----------|------|
| Data plane | A Linux VRF device per instance (`netlink.Vrf{Table: ...}`), or a VPP table | `internal/plugins/iface/netlink/instance_linux.go`, `internal/plugins/iface/vpp/vrf.go` |
| Selected routes | One Loc-RIB store per route table | `internal/core/rib/locrib/table_set.go` (`TableSet`) |
| BGP | One `Reactor`, with peers and listeners keyed by `(instance, address)`; one `RIBManager` per instance inside `bgp-rib` | `internal/component/bgp/reactor/instance.go`, `internal/component/bgp/plugins/rib/rib_vrf_runtime.go` |
| IS-IS, OSPF | One runtime that holds one engine per instance | `internal/plugins/isis/instance.go`, `internal/plugins/ospf/vrf_runtime.go` |
| Sockets | Bound to the VRF device | `internal/core/vrffollow` |
| Names, tables, members | Validated registry; tables 1000 to 1999, one interface in one instance | `internal/core/networkinstance` |

The `network-instance` plugin (`internal/plugins/networkinstance`) owns the schema, the config check and `show network instance`. It creates no device: the interface component does.

So Ze is structural in its tables and keyed in its processes. State is split by instance within one VRF-aware process per protocol. This lets BGP share its attribute pools and RPKI cache across instances. The cost is that every keyed lookup must carry the instance, where freeRtr code simply holds the right object.

### Ze's leaking compared

| Aspect | freeRtr `ipFwdLeak` | Ze `import { from <instance> }` |
|--------|---------------------|---------------------------------|
| Where written | Global command, target then source | In the target: `network { instance red { import { from default { ipv4; } } } }` |
| Filter | Optional prefix list, route map or policy | Optional; `filters` requires an explicit `final accept` or `final deny` |
| Set distance, metric, tag, tracker | On the leak itself | Through filters: the `bgp-rib` import attachment can set tag, metric and distance. No tracker |
| Re-leaking to a third VRF | Allowed | Blocked: leaking is direct only |
| Unknown source VRF | Refused | Refused |

Ze's code is `internal/plugins/redistribute/instance_import.go` and `internal/component/bgp/plugins/rib/rib_leak.go`. Ze also has a static `next-table` and a policy-route action `network-instance` for crossing at lookup time. With route distinguishers and targets a named instance acts as an L3VPN PE, with the FRR interop scenario `bgp/l3vpn-pe-frr`.

### Coverage and Cost

- **Coverage.** In freeRtr nearly everything is per VRF, because every service takes its VRF's transport objects. In Ze, LDP, RSVP-TE, VRRP, DHCP, L2TP, IPsec, the REST API and most non-unicast BGP families run in `default` only (`docs/guide/network-instances.md`, "What runs in the default instance only"). `show ping` and `show traceroute` cannot choose an instance either.
- **Cost of a new feature.** A freeRtr protocol is VRF-capable as soon as it uses its `ipFwd`. A Ze feature must opt in, and until then Ze registers what it uses (`InterfaceUse`) and refuses the config.
- **Dependence on the kernel.** Named instances need Linux with `CONFIG_NET_VRF`, or VPP.

Ze makes these limits visible: a feature that cannot work in an instance is named at commit, with the reason and the fix.

### The Same Idea Inside Ze

freeRtr isolates by holding the right object rather than passing a key. That cannot be carried across kernel sockets, but inside a process Ze does the same where it matters most: one Loc-RIB per table, one `RIBManager` per BGP instance, one engine per IS-IS or OSPF instance.
