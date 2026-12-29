# Wire Encoding and Buffer Management Compared

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

Both freeRtr and Ze encode and decode BGP messages at the wire level, with different
memory strategies. freeRtr passes one packet object through every protocol layer and
builds attributes in a scratch packet, copying between the two. Ze writes at an offset
into a buffer the caller supplies, and takes its session buffers from a bounded,
budgeted pool.

---

## freeRtr: packHolder, The Universal Packet Container

### Dual-Buffer Architecture

The central abstraction is `packHolder` (`src/org/freertr/pack/packHolder.java`, 1403
lines). Every packet, from Ethernet frames to BGP UPDATEs, passes through it. It has two
fixed-size byte arrays:

```java
public final static int maxData = 32768;
public final static int maxHead = 16384;

private byte[] headD;   // header buffer for the current layer
private byte[] dataD;   // payload buffer
private int dataE;      // end of payload
private int dataO;      // current read offset in payload
private int headS;      // bytes written to header by the current layer
```

Each protocol layer writes into `headD` without disturbing the payload in `dataD`.

### Allocation Model

`new packHolder(true, true)` allocates 48 KB (16 KB header, 32 KB data). `allocHuge` is
the variant for larger buffers. There is no buffer pool: the garbage collector reclaims
the arrays.

That does not mean 48 KB per BGP message. The BGP speaker keeps four holders for the
life of a session (`pckRx`, `pckRh`, `pckTx`, `pckTh` in `rtrBgpSpeak.java`) and clears
and refills them for each UPDATE. New holders are allocated for the rarer messages:
end-of-RIB, route refresh, notifications and capability messages. The interface receive
loop in `ifcThread.java` likewise creates one holder and clears it for every packet.

### Offset-Write Primitives (bits.java)

All byte manipulation flows through static helpers in `util/bits.java`:

```java
public static void msbPutW(byte[] buf, int ofs, int val) {
    buf[ofs + 0] = (byte) (val >>> 8);
    buf[ofs + 1] = (byte) val;
}
```

`packHolder` wraps these. Writes go to `headD` relative to `headS`; reads come from
`dataD` relative to `dataO`:

```java
public void msbPutW(int rofs, int val) {
    bits.msbPutW(headD, headS + rofs, val);
}
public int getByte(int rofs) {
    return bits.getByte(dataD, dataO + rofs);
}
```

After writing fields, `putSkip(N)` advances `headS`, as `getSkip(N)` advances `dataO`
when reading. This is an offset-write design as well. The difference from Ze is who owns
the buffer and how often its content is moved.

### The merge2beg / merge2end Pattern

After a layer writes its header bytes into `headD`, it merges them into `dataD`:

- **`merge2beg()`** prepends the header to the payload. This is the usual case for
  encapsulation, and also how the BGP code adds a length field once the body is known.
- **`merge2end()`** appends the header after the payload, for trailers or for content
  that an outer header will wrap.

`mergeHeader()` does the work: it copies `headD` into `dataD` at the right position and
adjusts `dataO` and `dataE`. A 512-byte margin (`marginMove`) reduces the need to shift
the payload.

### The Helper Packet

For BGP attributes, a second `packHolder` is the scratch buffer. From
`rtrBgpAttr.java`, shortened:

```java
public static void placeReachable(rtrBgpSpeak spkr, int idx, boolean addpath,
    packHolder trg, packHolder hlp, List<tabRouteEntry<addrIP>> lst) {
    hlp.clear();
    hlp.msbPutD(0, rtrBgpUtil.safi2triplet(safi));
    hlp.putByte(3, i);              // next-hop length
    hlp.putSkip(4);
    // ... write next hop and NLRIs into hlp ...
    placeAttrib(spkr, rtrBgpUtil.flagOptional, rtrBgpUtil.attrReachable, trg, hlp);
}

public static void placeAttrib(rtrBgpSpeak spkr, int flg, int typ,
    packHolder trg, packHolder attr) {
    attr.merge2beg();
    // ... attribute statistics ...
    byte[] buf = attr.getCopy();    // new byte[dataSize()]
    // ... flags, type, one or two length bytes into trg ...
    trg.putCopy(buf, 0, 0, buf.length);
    trg.putSkip(buf.length);
}
```

Each attribute therefore costs one allocation and three copies (helper header to helper
data, to a new array, to the target). The encoding code stays simple: the length is
always known before the attribute header is written, so choosing the one-byte or two-byte
length form is trivial. `parseAttrib` is symmetrical on receive: it allocates an array of
the attribute's length and copies the value into the helper.

### Packing and Compression

One UPDATE carries every consecutive prefix whose attributes compare equal, up to a
bound (`advertFull` and `advertIncr` in `rtrBgpNeigh.java`). The encoded buffer is then
sent to one peer. freeRtr can also compress the BGP message stream when both ends
negotiate it (`compressRx` and `compressTx` in `rtrBgpSpeak.java`).

### Metadata Accumulation

packHolder also carries parsed header fields from every layer as public fields:
Ethernet (`ETHcos`, `ETHvlan`, `ETHsrc`, `ETHtrg`), IP (`IPsrc`, `IPtrg`, `IPttl`,
`IPtos`, `IPdf`), TCP (`TCPseq`, `TCPflg`, `TCPwin`), MPLS (`MPLSlabel`, `MPLSttl`) and
more. There are 57 public field declarations of this kind, and `clear()` resets them.

A packet so carries its own history, and an access list can match on any layer without a
separate context object. The cost is that every holder has room for every protocol. For a
router that forwards packets in the same process, this is a sensible trade.

---

## Ze: Bounded Buffers Written at an Offset

### BufMux and sync.Pool: Which Is Used Where

Ze uses both, for different jobs.

- **BufMux** (`internal/component/bgp/reactor/bufmux.go`) owns the session read buffers
  and the 4 KB build buffers. There are two: `bufMuxStd` (4096 bytes) and `bufMuxExt`
  (65535 bytes), both created in `reactor/session.go`. `getBuildBuf()` is
  `bufMuxStd.Get()`.
- **sync.Pool** remains for scratch space whose loss costs nothing, such as
  `modBufPool` and `spanIndexPool` in `reactor/forward_build.go`, the UPDATE builder and
  splitter pools in `message/`, and scratch in other protocols.

The reason for the split is accounting. A `sync.Pool` has no upper bound and gives no
signal when memory is short. Read buffers stay referenced while an UPDATE is cached for
forwarding, so they need a limit.

### Buffer Multiplexer

BufMux allocates contiguous blocks (128 buffers each) divided into equal buffers:

```go
type BufHandle struct {
	ID  uint32 // block this buffer belongs to
	idx int    // buffer index within the block
	Buf []byte // slice into the block's backing array
}

type BufMux struct {
	mu        sync.Mutex
	blocks    []*bufBlock
	bufSize   int
	blockSize int
	maxBlocks int             // 0 = unlimited
	nextID    uint32
	budget    *combinedBudget // shared across instances; nil = unlimited
	freed     bufWake         // wakes a reader waiting for a buffer
}
```

Its rules are:
1. **Allocate from the lowest block**, so that higher blocks drain and can be freed.
2. **Grow on demand**, within a byte budget shared by both muxes and updated by atomic
   compare-and-swap. The budget is sized from the peers' prefix limits, or set with
   `ze.fwd.pool.maxbytes`.
3. **Collapse the highest block** when it is fully returned and the block below is at
   least half free. This happens on a return that empties a block, or from a periodic
   probe driven by traffic.

A mux that finds the budget spent can reclaim an idle block from the other
one. When there is still no buffer, the reader waits (`awaitReadBuffer` in
`session_read.go`). It stops reading the socket, so TCP slows the sender and no message
is dropped. Double returns are refused, and debug builds overwrite returned memory.

### The WriteTo(buf, off) int Pattern

Wire types write into a buffer the caller owns and return the number of bytes written:

```go
func (u *Update) WriteTo(buf []byte, off int, _ *EncodingContext) int
func (h Header) WriteTo(buf []byte, off int) int
```

Attributes (`internal/core/bgp/attribute`) and NLRIs (`internal/core/bgp/nlri`) use the
second form. `CheckedWriteTo` variants test capacity first. Small attributes need no
intermediate value (`reactor/reactor_wire.go`):

```go
func writeOriginAttr(buf []byte, off int, origin uint8) int {
	buf[off] = byte(attribute.FlagTransitive)
	buf[off+1] = byte(attribute.AttrOrigin)
	buf[off+2] = 1
	buf[off+3] = origin
	return 4
}
```

The writers fill the caller's buffer, but the whole path is not free of allocation.
`writeAnnounceUpdate`, for example, extracts communities and the AS path from the stored
attributes into slices before it writes them.

### Skip-and-Backfill

BGP has length fields that precede variable-length content. Where the length is not
known in advance, Ze skips the field, writes the body and fills the field in afterwards.
From `Update.WriteTo` (`message/update.go`), shortened:

```go
lengthPos := off
off += 2
buf[off] = byte(msgtype.TypeUPDATE)
off++
// ... withdrawn routes, path attributes, NLRI ...
totalLen := off - start
binary.BigEndian.PutUint16(buf[lengthPos:lengthPos+2], uint16(totalLen))
```

`writeAnnounceUpdate` nests the same pattern for the total path attribute length. The
pattern is not universal: `Update.WriteTo` already knows the lengths of its three
sections, and the AS_PATH writer computes its length first, because the length decides
the size of the attribute header.

### Socket Side

Each session has a 64 KB buffered reader and a 16 KB buffered writer
(`ze.buf.read.size`, `ze.buf.write.size`). Outgoing UPDATE bodies are assembled in a
per-session buffer and written through the buffered writer. A batch is flushed once.

---

## Key Differences

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Buffer ownership | Holders kept per BGP session, others left to the GC | Handles with explicit get and return |
| Buffer sizes | 32 KB data and 16 KB header per holder | 4 KB, or 65535 bytes with Extended Message |
| Encoding target | Header buffer, then merged into data | Caller's buffer at an offset |
| Layer composition | `merge2beg()` / `merge2end()` copies | One buffer, nested backfill |
| Attribute encoding | Helper holder plus `getCopy()` | Written in place, some slice extraction |
| Length handling | Body first, then prepend the length | Skip, write the body, backfill |
| Metadata | 57 public field declarations on the packet | Separate types per concern |
| Memory limit | JVM heap | Shared byte budget, with reader back-pressure |
| Session compression | Yes, negotiated | Not found in this review |
| Locking | None needed: each holder has a single user | Mutex per BufMux, atomic budget |

### What the Copies Cost

freeRtr's cost per attribute is a small, short-lived array and a few short copies. That
suits a generational collector, and no measurement here shows it to be freeRtr's
bottleneck. Ze avoids those copies but pays in code: handles, double-return guards,
ownership transfer when a buffer outlives the read, and a budget to tune. Ze's
scheme depends on exact buffer ownership, which is why the guards and the debug poisoning
exist.

### Eager Copy vs Views

freeRtr decodes each attribute into fields of `tabRouteAttr` and discards the wire bytes.
Ze keeps the wire bytes, and `WireUpdate` (`internal/component/bgp/wireu`) returns slices
into them. Ze still examines every received UPDATE before publishing it, because RFC 7606
error handling requires it. Data is copied when a filter changes it, when it must outlive
the read buffer, and when the sender assembles the outgoing message. See
`20-zero-copy.md`.

### Conclusion

The main differences are where an attribute is assembled and who bounds the memory. Ze's
design gives bounded memory and back-pressure. freeRtr's gives simplicity, and its single
packet type also serves every protocol in the router, where Ze has separate buffer
handling per component.
