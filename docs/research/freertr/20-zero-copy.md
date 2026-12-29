# Ze's Zero-Copy Wire Handling

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## The Problem: BGP Route Server Forwarding

A BGP route server receives one UPDATE and may have to send it to every other peer. With
500 members, one route change can cause 499 outbound messages. Decoding the UPDATE into
objects, changing them for each peer and encoding them again repeats nearly identical
work 499 times.

Ze's answer is to keep the received bytes and copy or rewrite only what a destination
needs. "Zero-copy" is the usual name for this, but it is accurate only for parts of the
path. This report says which parts.

## ContextID: Identifying an Encoding

`ContextID` is a compact identifier for everything that affects how an UPDATE is encoded
on a session (`internal/core/bgp/context/`):

```go
type ContextID uint16

type EncodingContext struct {   // shortened
	identity   *capability.PeerIdentity
	encoding   *capability.EncodingCaps
	direction  Direction
	addPath    map[family.Family]bool
	pathsLimit map[family.Family]uint16
	hash       uint64
}
```

A registry gives equal contexts the same identifier, by hash. The hash covers the
direction, ASN4, Extended Message, whether the session is IBGP, the local and peer AS
numbers, ADD-PATH per family, Extended Next Hop and path limits.

## The Same-Context Branch

The forwarding code compares the two identifiers (`buildFwdBody` in
`reactor/forward_body.go`):

```go
srcCtxID := peerWire.SourceCtxID()
sameCtx := srcCtxID != 0 && destCtxID != 0 && srcCtxID == destCtxID
```

When they match, the payload is passed on without being unpacked. A received UPDATE
carries the source peer's **receive** context, the destination is described by its
**send** context, and the direction and AS numbers are part of the hash. The branch
therefore serves messages that Ze built in a send context. An UPDATE forwarded from one
peer to another takes the branch described in the next section.

Even in this branch the bytes are not always untouched. With ADD-PATH, Ze must replace
the source's path identifiers with its own (RFC 7911), and an oversized or mixed UPDATE
is split.

## What Happens Otherwise

The other branch is cheaper than "re-encode" suggests:

1. `message.UnpackUpdate` slices the payload into its sections, without copying. The
   result is cached and shared between destinations (`fwdParseCache`).
2. AS_PATH is transcoded only when the two sides differ on four-byte AS numbers, into a
   buffer borrowed from the read-buffer pool.
3. NLRIs are reframed only when either side uses ADD-PATH for the family. Otherwise
   `fwdReencodeNLRIs` returns its input:

```go
if len(data) == 0 || (!srcAddPath && !destAddPath) {
	return data, nil
}
```

For two ordinary peers, the attribute and NLRI bytes sent are still slices of the bytes
received. The extra cost is small: an `Update` struct is built and the message
header is written again.

## The Last Copy

No path writes the received buffer straight to the socket. `writeUpdateBodyWithOptions`
(`reactor/session_write.go`) copies the body into the session's own write buffer,
applies the final checks (for example RFC 7607, AS 0, and RFC 9774, AS_SET) and writes
through a buffered writer. There is no vectored write. Each destination therefore costs
at least one copy of the message in user space. That copy is small and sequential. The
work Ze avoids is parsing, building objects and encoding.

## WireUpdate: Views Over the Payload

`WireUpdate` (`internal/component/bgp/wireu/wire_update.go`) holds the payload and caches
what has been derived from it:

```go
type WireUpdate struct {   // shortened
	payload     []byte
	sourceCtxID bgpctx.ContextID
	messageID   uint64
	sourceID    source.SourceID

	sectionOnce sync.Once
	sections    wire.UpdateSections
	parseErr    error

	attrsOnce   sync.Once
	cachedAttrs *attribute.AttributesWire

	ownsPayload bool
}
```

The accessors `Withdrawn()`, `NLRI()`, `Attrs()`, `MPReach()` and `MPUnreach()` return
slices or typed views of the payload. Three points matter:

- Derivation is guarded by `sync.Once`, so concurrent readers are safe.
- `AttributesWire` builds its index of attribute positions at once, and the index never
  changes afterwards. Attribute **values** are still decoded only on demand.
- Every received UPDATE is checked under RFC 7606 before it is published. No UPDATE
  passes through Ze unexamined, whichever branch forwards it.

`Snapshot()` makes an owned copy for a consumer that keeps the message after the read
buffer has been returned.

## Writing: WriteTo and Buffers

Messages, attributes and NLRIs implement `WriteTo(buf, off, ...) int`, which writes at an
offset into a caller's buffer. The details are in `05-wire-encoding.md`.

The buffers come from two sources. Session read buffers and 4 KB build buffers come from
**BufMux**, a block allocator with a byte budget. `sync.Pool` is used for
scratch space, for example the fallback buffer when a peer's own pool is empty.

A received buffer stays referenced for as long as the UPDATE may still be forwarded. The
cache that holds it counts consumers and returns the buffer when the last one finishes.
Items that overflow into the congestion pool copy their bodies, because the cache can
evict the source buffer under pressure.

## Changing Attributes: Copy on Modify

EBGP prepending, next-hop changes, reflection attributes and export policy all change the
message:

1. Each required change, the AS prepend included (`wireu.ASPathEdit`), is recorded as an
   edit.
2. `buildModifiedPayload` (`reactor/forward_build.go`) plans the result, computes its
   exact size and writes it once into a buffer owned by the destination peer. Unchanged
   attributes are copied as raw bytes.
3. `fwdDedupTable` (`reactor/forward_dedup.go`) finds destinations that need the same
   edits on the same base. Later ones copy the finished result and do not rebuild it.
   The match uses a fingerprint confirmed by full comparison.

`docs/architecture/bgp/fanout-dedup.md` records the measured effect on per-destination
cost: 28.6% less for 100 destinations in two policy groups, and about 3% more when no two
destinations share a group.

This matters because in ordinary EBGP every destination needs a changed AS_PATH. A
transparent route server is the case that needs no change.

## The Forward Pool and the Route Server Path

Each destination has a worker that takes a batch of items, holds the session write path
once, and flushes once (`fwdBatchHandler`). An item carries either raw bodies or unpacked
updates, plus the ownership records for every borrowed buffer. Items with byte-identical
attributes can be merged into fewer UPDATEs (`fwdBucketMerge`).

The route server has a shorter path. `reactorForwardRS` (`reactor/forward_rs.go`) runs on
the goroutine that read the UPDATE and writes to the destinations' buffered writers
directly, without passing through the workers.

When a destination is slow, items go to an overflow pool with its own limits. Ze can
refuse further items, or tear the session down, before memory runs out.

## How This Differs from freeRtr

freeRtr does not relay UPDATEs. It synchronises tables:

1. The speaker reads the UPDATE into a holder it reuses and parses the attributes once
   into a `tabRouteAttr` (2421 lines, 74 instance fields).
2. Each prefix in the UPDATE gets its own entry with a deep copy of those attributes
   (`parseUpdate` in `rtrBgpSpeak.java`).
3. A computation round selects best paths over all neighbours. Between tables it often
   links to the same attribute object and does not copy it (the `lnk` add modes).
4. Neighbours with the same outbound configuration form a group (`rtrBgpGroup`). Export
   policy runs once per group and produces the `willing` tables.
5. Each neighbour compares `willing` with what it last advertised, packs consecutive
   prefixes with equal attributes, and encodes the messages for itself.

| Aspect | freeRtr | Ze |
|--------|---------|-----|
| Unit of work | A computation round over changed prefixes | One received UPDATE |
| Attributes parsed | Always, into fields | Checked always, decoded on demand |
| Bytes reused on forward | None | Unchanged sections and attributes |
| Export policy | Once per neighbour group | Per destination, with results shared |
| Encoding | Once per neighbour | Header per destination, edits shared |
| Bursts for one prefix | Merge naturally into the next round | Overflow queue replaces only an equal body |
| Slow neighbour | Falls behind, then sends the current state | Overflow pool, limits, then teardown |

The table is not one-sided. Because freeRtr sends the difference between two tables, a
slow neighbour never builds up a queue of obsolete messages, and policy cost depends on
the number of groups, not the number of peers. Ze's design favours low latency for each
UPDATE and does less work per message, but needs much more machinery to handle
congestion and buffer ownership.

## Conclusion

Ze avoids building objects and re-encoding attributes on the forwarding path. That is a
real difference from freeRtr. It is not zero-copy to the socket: each destination
costs at least one copy of the message.

Ze's own benchmark page (`docs/performance.md`) has one run with both routers: on
2026-06-05, 100,000 IPv4 routes converged in 62 ms through Ze and 2,218 ms through
freeRtr. That page warns that the routers performed different work and that its results
do not establish relative speed. The freeRtr configuration left `scantime` at its default
of one second, so its figure can include waits between route calculations. The November run has no freeRtr result.
