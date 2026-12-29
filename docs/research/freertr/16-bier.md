# BIER: Bit Index Explicit Replication

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## What BIER Is

BIER (RFC 8279, with the MPLS encapsulation in RFC 8296) forwards multicast without
per-group state in the core. The ingress router writes the set of egress routers into
the packet as a bitstring, one bit per egress. Transit routers replicate from a table
that maps bits to next hops, built from the unicast IGP.

freeRtr's files, under `src/org/freertr/`:

- `ip/ipFwdBier.java`: head end, peer resolution and sending
- `tab/tabLabelBier.java`: transit forwarding entry
- `tab/tabLabelBierN.java`: next hop with its bitstring
- `ip/ipMpls.java`: header encoding and decoding
- `tab/tabRouteAttr.java`: BIER attributes of a route
- `clnt/clntMplsBier.java`: BIER tunnel interface

## Bitstrings

Each edge router has an index (BFR-ID), starting at 1, which sets bit "index minus one".
The bitstring length (BSL) is coded as a power of two:

| BSL code | 0 | 1 | 2 | 3 | 4 | 5 | 6 | 7 |
|----------|---|---|---|---|---|---|---|---|
| Bits | 32 | 64 | 128 | 256 | 512 | 1024 | 2048 | 4096 |

```java
public static int bsl2num(int i) {
    return bits.bitVals[i + 5];
}
```

A domain larger than one bitstring is split into sets, each with a Set Identifier (SI).
The MPLS label carries it: label = base + SI.

## Header

```java
public static void createBIERheader(packHolder pck) {
    int i = pck.MPLSntr & 0xfffff;          // entropy
    i |= (pck.BIERbsl & 0x7) << 20;
    i |= bierV << 24;                       // 0x50: nibble 5, version 0
    pck.msbPutD(0, i);
    i = pck.BIERid & 0xffff;                // ingress BFR-ID
    i |= (pck.IPprt & 0x3f) << 16;
    i |= (pck.IPtos & 0x3f) << 22;
    i |= pck.BIERoam << 28;
    pck.msbPutD(4, i);
    // then the bitstring, BSL/8 bytes
}
```

```
Bytes 0-3:  [Nibble 5:4][Version:4][zero:1][BSL:3][Entropy:20]
Bytes 4-7:  [OAM and reserved:4][DSCP:6][Proto:6][BFIR-ID:16]
Bytes 8-N:  [BitString: BSL/8 bytes]
```

Payload types:

| Constant | Value | Payload |
|----------|-------|---------|
| `bierLabD` | 1 | MPLS, downstream label |
| `bierLabU` | 2 | MPLS, upstream label |
| `bierEth` | 3 | Ethernet |
| `bierIp4` | 4 | IPv4 |
| `bierOam` | 5 | OAM |
| `bierIp6` | 6 | IPv6 |
| `bierVxl` | 7 | VXLAN |
| `bierNvg` | 8 | NVGRE |
| `bierGnv` | 9 | Geneve |

## Forwarding

### Building the head end's table

`ipFwdBier.updatePeers()` looks up each destination in the unicast table and groups them
by next hop:

```java
if (rou.best.bierIdx < 1) continue;     // peer has no BIER index
if (rou.best.bierBeg < 1) continue;     // next hop has no label base
tabLabelBierN ntry = new tabLabelBierN(trg.fwd, rou.best.iface,
        rou.best.nextHop, rou.best.bierBeg, trg.label);
tabLabelBierN old = trgs.add(ntry);
if (old != null) ntry = old;
ntry.bsl = rou.best.bierHdr;
ntry.setBit(rou.best.bierIdx - 1);
```

Destinations behind the same neighbour share one entry, so one copy is sent per next hop
and set, not per destination.

### Sending

`sendPack()` picks the payload type, then for each next hop walks the sets. For each set
with a bit it copies the packet, adds a VPN label if there is one (payload type
`bierLabU`), writes the BIER header, and pushes `label + SI`:

```java
for (int o = 0;; o++) {
    byte[] ned = trg.getAndShr(tabLabelBier.bsl2msk(trg.bsl), sft * o);
    if (ned == null) break;           // past the last set
    if (ned.length < 1) continue;     // no bit in this set
    // copy, BIER header, MPLS label trg.label + o, transmit
}
```

### Transit

`tabLabelBier` holds the label base, the BSL, the router's own index or indexes (`idx`,
`idx2`) and the peers. `untestMine()` tests and clears the router's own bit. If it was
set, a copy is delivered locally. The rest is ANDed with each neighbour's mask.

## Route Attributes and Protocols

```java
public int bierIdx;    // BFR-ID
public int bierSub;    // sub-domain
public int bierBeg;    // label base of the next hop
public int bierOld;    // previous label base
public int bierHdr;    // BSL code
public int bierSiz;    // number of labels
```

Because these are ordinary route attributes, every protocol that carries a prefix can
carry them:

| Protocol | Files (`rtr/`) |
|----------|----------------|
| OSPFv2, OSPFv3 | `rtrOspf4.java`, `rtrOspf4area.java`, `rtrOspf6.java`, `rtrOspf6area.java`, `rtrOspfBr.java` |
| IS-IS | `rtrIsis.java`, `rtrIsisLevel.java`, `rtrIsisBr.java` |
| BGP, BGP SPF | `rtrBgp.java`, `rtrBgpAttr.java`, `rtrBgpGroup.java`, `rtrBgpSpf.java` |
| LSRP | `rtrLsrp.java`, `rtrLsrpData.java`, `rtrLsrpIface.java`, `rtrLsrpOther.java` |
| PVRP | `rtrPvrp.java`, `rtrPvrpIface.java`, `rtrPvrpNeigh.java`, `rtrPvrpOther.java` |

PIM appears in a different role: `rtrPimIface`
can tunnel joins over BIER, so PIM still signals group membership between edges while
the core stays stateless.

## Data Planes and Tests

The shared C core advertises `bier`, and both P4 programs have `hdr_bier.p4` with table
code for BIER labels. On Tofino it is behind a build option (`HAVE_BIER`). The in-kernel
eBPF data plane does not support it.

`cfg/` has 18 `mpls-bier*.tst` scenarios, covering bitstrings of 64 to 4096 bits, mixed
lengths, several sets, and star and chain topologies. 79 test files mention BIER,
including multicast VPN over BIER. `intop9-isis11` and `intop9-ospf12` test it against
a peer with Junos-style configuration.

## Compared With PIM

| Aspect | PIM | BIER |
|--------|-----|------|
| Core state | Per group, or per source and group | Per egress router |
| After a topology change | Trees are rebuilt | Follows the unicast IGP |
| Core signalling | Join and prune hop by hop | IGP extensions only |
| New receiver site | Join travels toward the source | Ingress sets one more bit |
| Limits | State in every router | Header grows with the domain; more sets mean more copies |
| Hardware | Universal | Needs BIER support in every transit router, or a workaround |

BIER does not remove membership signalling. The ingress must still learn which egress
routers want a group, by MVPN, by PIM over BIER or by another overlay.

freeRtr's coverage is broad: five protocol families, three encodings of payload beyond
plain IP, and hardware support. Ze's own comparison data
(`website/data/comparisons/igp.json`, reviewed 2026-12-26) records no BIER in FRR's OSPF
or IS-IS.

## Relevance to Ze

Ze has no BIER. In `internal/`, `git grep -iw bier` finds only a VPP path type name
in `internal/plugins/iface/vpp/fib.go`, for a kind of path Ze does not program. More important, Ze has none of the layers BIER needs above it:

- no multicast forwarding and no PIM, IGMP or MLD routing plugin
- multicast VPN exists only as a BGP address family
  (`internal/component/bgp/plugins/nlri/mvpn`): Ze carries the routes and does not
  forward on them

What Ze does have is the lower layer: OSPF Segment Routing with prefix SIDs, label
ranges and an MPLS FIB shared with LDP and RSVP-TE. BIER advertisement would use the same
kind of sub-TLV.

No Ze data plane backend programs BIER, and whether Linux can forward it was not verified.

freeRtr's use of plain route attributes keeps the work small on its side: each protocol
only encodes and decodes, and one piece of code computes forwarding.
