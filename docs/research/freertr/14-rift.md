# RIFT: Routing in Fat Trees

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## What RIFT Solves

RIFT is a routing protocol for data centre Clos and fat-tree fabrics. It uses the
levels of the fabric: leaves at the bottom, spines above, top of fabric at the top.
Topology and prefixes flow north, so the top sees everything. South, a node ideally
sends only a default route, so leaves stay small. When a link fails and the default
would lead to a black hole, the protocol defines disaggregation: more specific routes
sent south.

RIFT was published as RFC 9692. That is background knowledge, not something found in
either tree: freeRtr's source comment still says `rfcXXX`.

freeRtr's files, under `src/org/freertr/`:

| File | Lines | Role |
|------|-------|------|
| `rtr/rtrRift.java` | 1223 | Process, TIE origination, SPF, configuration |
| `rtr/rtrRiftIface.java` | 1050 | Adjacency, flooding, timers |
| `rtr/rtrRiftTie.java` | 253 | TIE database entry |
| `rtr/rtrRiftTieSpf.java` | 40 | SPF node key |
| `enc/encThrift.java`, `enc/encThriftEntry.java` | 397 + 323 | Thrift codec |

## Packets

RIFT runs over UDP with Thrift-encoded bodies:

```java
public final static int portL = 914;     // LIE port
public final static int portT = 915;     // TIE port
public final static int magic = 0xa1f7;
public final static int version = 6;
```

- **LIE** (Link Information Element): hello, sent to `224.0.0.120` or `ff02::a1f7`. It
  carries node ID, level, flooding port and the nonces of a three-way handshake. An
  adjacency is refused as "miscabled" when the levels differ by more than one.
- **TIE** (Topology Information Element): the database entry, sent to the neighbour's
  flooding port. TIDE and TIRE messages describe and request or acknowledge TIEs.

freeRtr sends security key ID 0: there is no RIFT authentication.

## The TIE Database

```java
public class rtrRiftTie implements Comparable<rtrRiftTie> {
    public long expire;
    public int direct;      // 1 = south, 2 = north
    public long origin;     // originator node ID
    public int type;        // 2 = node, 3 = prefix
    public int number;
    public long sequence;
    public encThriftEntry elements;
}
```

The protocol defines more TIE types, for positive and negative disaggregation and for
external prefixes. **freeRtr implements only node (2) and prefix (3).** `calcSpf()` has
a `case 2` and a `case 3` and nothing else, and no code originates another type.
Redistributed routes travel in ordinary prefix TIEs.

TIEs live 604800000 ms (7 days) by default and expire during route computation.

## Levels and Flooding

Level defaults to 24. Flooding is directional in one direction only:

- To a neighbour at a **lower** level, `sendTie()` sends only south TIEs.
- To a neighbour at the **same or a higher** level, it sends all TIEs.

Each node originates the same node TIE and the same prefixes in both directions
(`createNode(1)` and `createNode(2)`). A node therefore tells its leaves its own
prefixes as well as the default.

The default route goes into the south TIE when the node has a north neighbour:

```java
private boolean haveNorthPeer() {
    for (int i = 0; i < ifaces.size(); i++) {
        rtrRiftIface ntry = ifaces.get(i);
        if (ntry == null) continue;
        if (!ntry.ready) continue;
        if (level < ntry.level) return true;
    }
    return false;
}
```

A top-of-fabric node has no north neighbour, so it announces a default only with
`default-originate`. The default is automatic for middle levels, not for the top.

## Thrift

TIE headers and bodies are built by field number:

```java
public encThriftEntry putHeader1() {
    encThriftEntry th1 = new encThriftEntry();
    th1.putField(1, encThriftEntry.tpI32, direct);
    th1.putField(2, encThriftEntry.tpI64, origin);
    th1.putField(3, encThriftEntry.tpI32, type);
    th1.putField(4, encThriftEntry.tpI32, number);
    return th1;
}
```

freeRtr wrote its own codec in 720 lines rather than generating code from the
protocol's Thrift model. It is small and has no dependency, but the field numbers are
literals in the protocol code.

## Two SPF Runs

`calcSpf(dir)` builds a graph from the TIEs of one direction, and the two results are
merged:

```java
rou = calcSpf(1);                                             // south
rou.mergeFrom(tabRoute.addType.ecmp, calcSpf(2), ...);        // north
```

Both runs use `spfCalc`, the engine that freeRtr's other link-state protocols use, so
RIFT gets SPF logs, topology display, ECMP and hop listings with little code of its own.

## Configuration

Interface: hello 1000 ms, dead 3000 ms, metric 10, BFD, passive, address suppression
(`suppress-prefix`, `unsuppress-prefix`), `verify-source`, LDP synchronisation, and a
dynamic metric from ICMP echo, UDP echo, TWAMP or `reference`,
which derives the metric from interface speed and the process's `reference-bw`.

Process: `default-originate`, `spf-bidir`, `spf-topolog`, `spf-hops`, `spf-ecmp`,
`spf-log`.

The process serves IPv4 and IPv6 as `rift4` and `rift6`.

## Tests

`cfg/` holds 31 scenarios, `rout-rift01.tst` to `rout-rift31.tst`, plus
`intop9-rift01.tst`, an interoperability test against a peer with Junos-style
configuration at `level top-of-fabric`. That one external peer is the best evidence that
the encoding is right.

## Compared With OSPF and IS-IS

| Aspect | OSPF / IS-IS | RIFT as specified | RIFT in freeRtr |
|--------|--------------|-------------------|-----------------|
| Hierarchy | Areas or levels, configured | Level of each node | Level of each node, configured |
| Flooding | Everywhere within an area | Full north, reduced south | South TIEs only toward lower levels |
| Default route | Stub areas or configured | Automatic going south | Automatic except at the top |
| Failure handling | Reconvergence | Disaggregation | Reconvergence, no disaggregation |
| Encoding | TLVs or fixed structures | Thrift | Thrift |

The lack of disaggregation matters. A leaf that holds only a default can send traffic to
a spine that has lost its link to the destination leaf. Disaggregation exists for this
case.

## Relevance to Ze

Ze has no RIFT and no Thrift codec. `git grep -iw rift` matches only the comparison data
for the website, where Ze is marked "No".

What Ze has for a fabric:

- eBGP, the common choice for a routed fabric, with ECMP programmed through kernel
  nexthop groups
- OSPFv2 and OSPFv3 (`internal/plugins/ospf`), with stub and totally stubby areas
- IS-IS (`internal/plugins/isis`), levels 1 and 2

freeRtr has a working subset of the protocol and Ze has nothing. Ze's answer for a fabric
today is eBGP or a link-state IGP.
