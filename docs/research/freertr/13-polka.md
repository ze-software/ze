# POLKA: Polynomial Packet Routing

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## What POLKA Is

POLKA (Polynomial Key-based Architecture) is a source routing scheme. Instead of a
stack of labels or a list of segments, a packet carries one 128-bit "routeID" that
encodes the whole path. Each transit switch divides the routeID by its own polynomial
over GF(2), which is a CRC computation, and the remainder is its forwarding decision.
The routeID is not rewritten on the way.

Transit switches hold no per-path or per-flow state. They are not table-free: the
remainder is an index, and the switch still looks it up in a small table to find the
neighbour (see "Packet Processing").

Source files, under `src/org/freertr/`:

- `ifc/ifcPolka.java` (364 lines): header, encoder, decoder, interface layer
- `cry/cryHashCrcPoly.java` (194 lines): polynomial arithmetic
- `ip/ipMpls.java`, `gotPolkaPack()`: forwarding
- `clnt/clntPolka.java`, `clnt/clntMpolka.java`: tunnel head ends for the unicast
  (`polka`) and multipath (`mpolka`) tunnel modes
- `ifc/ifcPppPolka.java`: POLKA over PPP

## The Mathematical Principle

POLKA applies the Chinese Remainder Theorem (CRT) to polynomials over GF(2), where
addition is XOR and multiplication is carry-less.

1. Each switch has a polynomial. All polynomials must be pairwise coprime.
2. The source computes `R` so that `R mod P(Si) = value for Si` for every switch Si on
   the path.
3. Switch Si computes `R mod P(Si)` and gets its value back.

freeRtr's `generatePolynomial(base, max)` does not look for irreducible polynomials. It
takes successive integers from the base, reads each as a polynomial, and keeps those
coprime with every one already kept:

```java
private static boolean checkPolynomial(cryHashCrcPoly[] s, int o, cryHashCrcPoly f) {
    for (int i = 0; i < o; i++) {
        cryHashCrcPoly[] r = s[i].modInv(f);
        if (r == null) return true;
        if (r[0] == null) return true;
        if (r[1].intCoeff() > 1) return true;  // not coprime, reject
    }
    return false;
}
```

Every router derives the same list from the same base and count, so only those two
numbers and the router's own index are configured, for example
`polka enable 1 65536 10` (index 1, base 65536, 10 polynomials). Base 65536 gives
degree-16 polynomials, which is what the CRC-16 decoder needs.

## Header Format

Ethertype `0x8842`, fixed 20 bytes:

```
Offset  Size  Field
0       1     Version (0 = unicast, other = multipath)
1       1     TTL
2       2     Protocol (inner payload type)
4       16    RouteID
```

## Encoding

`encodeRouteIdUni()` is a textbook CRT construction:

```java
cryHashCrcPoly pm = new cryHashCrcPoly(1);
for (int i = 0; i < o.length; i++) {
    pm = pm.mul(s[o[i]]);                   // product of the path's polynomials
}
cryHashCrcPoly r = new cryHashCrcPoly(0);
for (int i = 0; i < o.length; i++) {
    cryHashCrcPoly soi = s[o[i]];
    cryHashCrcPoly mi = pm.div(soi)[0];
    cryHashCrcPoly ni = mi.modInv(soi)[0];
    int p = routeNextValue(o, i);           // next switch index, 0 for the last hop
    r = r.add(new cryHashCrcPoly(p).mul(mi).mul(ni));
}
r = r.div(pm)[1];
byte[] b = r.getCoeff().toByteArray();
byte[] p = new byte[16 - b.length];
return bits.byteConcat(p, b);
```

`encodeRouteIdMul()` has the same structure but gives each switch a bitmap instead of
an index, so one routeID can describe a replication tree. With 16-bit remainders the
bitmap has at most 16 bits, one of which means "deliver locally".

## Decoding

The forwarding path uses a CRC over the first 14 bytes, XORed with the last two:

```java
public static int decodeRouteIdCrc(cryHashCrc16 h, byte[] v) {
    h.init();
    h.update(v, 0, v.length - 2);
    return bits.msbGetW(v, v.length - 2) ^ h.getCrc();
}
```

`decodeRouteIdPoly()` does the same with full polynomial division, for all switches at
once, and serves display and checking.

## Packet Processing

`ifcPolka.recvPack()` parses the header and calls `ipMpls.gotPolkaPack()`, which:

- decrements the TTL;
- for unicast, decodes the index. Zero means the packet is for this router. Any other
  value is looked up in `fwd.actualIU`, the segment routing index table, and the packet
  goes to that router's next hop with the same routeID;
- for multipath, reads the remainder as a bitmap over `fwd.actualIC` and sends one copy
  per bit, plus a local copy when bit 0 is set.

So POLKA in freeRtr depends on an IGP that distributes segment routing indexes. It
replaces the label stack, not the IGP.

## Path Length Limit

The routeID must be smaller than the product of the path's polynomials. With 16-bit
polynomials and 128 bits, the design holds up to 8 switches (128 / 16).

## Compared With Segment Routing

| Property | SR-MPLS / SRv6 | POLKA |
|----------|----------------|-------|
| Header size | 4 bytes per label, 16 bytes per SRv6 SID (less with compression) | Fixed 20 bytes |
| Transit work | Label swap or pop, or SID lookup | One CRC, then an index lookup |
| Path length | Bounded by MTU and by the hardware's stack depth | Up to 8 explicit hops with CRC-16 |
| Loose paths | Yes, a segment can span many hops | Tunnel lists every switch that must decide |
| Multicast | Separate mechanism (replication segments, BIER, trees) | Bitmap variant of the same header |
| Standard | IETF RFCs, many vendors | Research protocol, no interoperability target |

The fixed 20-byte header is smaller than a label stack only when the path has more than
five labels.

## Data Planes and Tests

- The shared C core (`misc/forward/p4emu_fwd.h`) advertises `polka` and `mpolka`; the
  in-kernel eBPF data plane (`p4xdp`) advertises `polka` only.
- BMv2 and Tofino both have `hdr_polka.p4` and `ig_ctl_polka.p4`.
- `cfg/` has 21 `mpls-polka*.tst` scenarios: 12 for `polka` over various link types and
  services, and 9 for `mpolka`. 39 test files mention POLKA.

freeRtr is the only implementation among the trees checked here. Whether any other
router has one was not verified.

## Relevance to Ze

Ze has no POLKA. `git grep -w polka` over the source, configuration models and docs
finds nothing. What Ze has for explicit paths:

- OSPF Segment Routing over MPLS (`internal/plugins/ospf/sr_*.go`)
- RSVP-TE (`internal/plugins/rsvpte`)
- SR Policy as a BGP address family (`internal/component/bgp/plugins/nlri/srpolicy`)
- SRv6 encapsulation for received BGP service routes in the kernel and VPP FIB writers

There is no RFC and no interoperability peer, and neither the Linux kernel nor VPP
forwards ethertype 0x8842 as POLKA, so support in Ze would need its own packet path. One
property of the design stands out: identifiers derived on every node from two shared
numbers need no allocation protocol.
