# Ze's Per-Attribute-Type Pool Deduplication

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

Since this review, Ze has replaced the pools described here with one table for each attribute (`docs/architecture/pool-architecture.md`).

## The Problem: Attribute Redundancy in Large RIBs

BGP routes repeat the same attributes. Most routes have the same ORIGIN, routes from one
upstream share a next hop, and prefixes from one origin network often share an AS path.
A router that stores attributes per route stores the same bytes many times, and again for
each peer that sends the route.

Ze's own analysis of public route collector dumps (`docs/research/attribute-bundle-dedup.md`)
measures this over about 55 million routes:

| Attribute set | Unique | Routes that repeat a value already seen |
|---------------|--------|--------------------|
| All attributes, AS_PATH included | 9M | 84% |
| All attributes except AS_PATH | 1.7M | 97% |
| AS_PATH alone (54.7M paths, RIPE RIS rrc00) | 7.0M | 87% |

MP_REACH and MP_UNREACH are left out of the bundle figures. These figures shaped the
current design: AS_PATH is handled on its own, and everything else is shared as a group.
They come from collectors with many peers. A router with one or two peers will share less.

## Per-Type Pools

The RIB plugin keeps 13 attribute pools (`internal/component/bgp/plugins/rib/pool/`):

```go
Origin = mustPool(2, 64, shardsCold)        // 3 values (IGP/EGP/INCOMPLETE)
ASPath = mustPool(3, 1<<18, shardsHot)      // high cardinality, hot path
LocalPref = mustPool(4, 1<<12, shardsCold)
MED = mustPool(5, 1<<14, shardsCold)
NextHop = mustPool(6, 1<<14, shardsHot)
Communities = mustPool(7, 1<<16, shardsHot)
LargeCommunities = mustPool(8, 1<<14, shardsHot)
ExtCommunities = mustPool(9, 1<<14, shardsHot)
ClusterList = mustPool(10, 1<<12, shardsCold)
OriginatorID = mustPool(11, 1<<12, shardsCold)
AtomicAggregate = mustPool(12, 64, shardsCold)
Aggregator = mustPool(13, 1<<12, shardsCold)
OtherAttrs = mustPool(14, 1<<16, shardsHot) // unknown attributes
```

The second argument is the initial buffer capacity, reserved on first use. The third is
the shard count: 16 for hot pools and 1 for cold ones. Two more pools use the same code:

- `Labels` (index 15) holds MPLS label stacks.
- `RibOut` (index 16) holds complete attribute blocks for the Adj-RIB-Out. An UPDATE sent
  to many peers is stored once, with one handle per peer.

Splitting by type means that two routes that differ only in MED still share the other
attributes. The RibOut pool makes the opposite choice, because what was sent to a peer is
replayed as a block.

## Handles

```go
// BufferBit (1 bit) | PoolIdx (5 bits) | Slot (26 bits)
type Handle uint32
```

- **BufferBit**: which of the shard's two buffers holds the data.
- **PoolIdx**: 0 to 30. The value 31 marks an invalid handle.
- **Slot**: 4 bits of shard number and 22 bits of slot within the shard. That allows
  4,194,304 slots per shard and 67,108,864 per pool of 16 shards.

A single-shard pool is therefore limited to about 4.2 million distinct values. That is
ample for the attributes that use one.

## Bundles and RouteEntry

There is a second level of sharing. The 12 handles other than
AS_PATH form a `Bundle` of 48 bytes (`plugins/rib/storage/bundle.go`). Equal bundles are
stored once in a global `BundlePool`, with their own reference count. When the last
reference goes, the bundle releases its 12 handles.

```go
type RouteEntry struct {   // shortened
	StaleLevel      uint8
	ChangedAt       RouteTime
	MsgID           uint64
	AttrFingerprint uint64
	AttrLen         uint32
	Bundle          attrpool.Handle
	ASPath          attrpool.Handle
	source          *SourceReference
	// ... more provenance fields
}
```

The record is 64 bytes, of which the two handles are 8. Most of the rest is
provenance: which message and session a route came from, which policy admitted it, and
when it last changed. None of that can be shared.

AS_PATH stays outside the bundle for two reasons given in the code: best-path selection
reads it for every candidate, and it varies more than the rest.

`AttrFingerprint` and `AttrLen` identify the raw attribute block. When a peer announces a
route again without change, the RIB sees equal values and skips parsing and interning.

## Interning

Shortened from `internal/component/bgp/attrpool/pool.go` at the reviewed commit: <!-- doc-links: ignore (the package was removed after this study; the page keeps the source it measured or read) -->

```go
func (s *shard) intern(data []byte) (Handle, error) {
	lookupKey := bytesToString(data)
	s.mu.Lock()
	defer s.mu.Unlock()

	if h, ok := s.index[lookupKey]; ok {
		sl := &s.slots[h.shardSlot()]
		if !sl.dead && sl.refCount() > 0 {
			hBuf := h.BufferBit()
			sl.bufRefs[hBuf]++
			s.buffers[hBuf].refCount.Add(1)
			s.internHits.Add(1)
			return h, nil
		}
	}
	// ... reserve space, append data to the current buffer,
	//     take a free slot or add one ...
	h := NewHandleWithBuffer(bufIdx, s.idx, packShardSlot(s.id, slotIdx))
	bufferKey := bytesToString(buf.data[offset : offset+uint32(len(data))])
	s.index[bufferKey] = h
	return h, nil
}
```

The shard is chosen from a hash of the content, so equal values always meet in the same
shard and deduplication stays complete. The index keys are strings that point into the
buffer, so the bytes are not stored twice. A value may be at most 65,535 bytes long.

## Release

`Release` lowers the count for the buffer that the handle names. When the total reaches
zero, `retireSlot` marks the slot dead, removes it from the index and puts it on a free
list. The bytes stay in the buffer until compaction.

Debug builds behave differently on purpose. They never reuse a slot and overwrite the
released bytes, so a stale handle causes an error.

## Double-Buffer Compaction

1. The shard switches its current buffer. New values go to the new one.
2. Live slots are copied across in batches (100 slots by default). A slot records its
   offset in both buffers while this is going on.
3. Handles issued earlier name the old buffer and stay valid. Counts are kept per buffer.
4. The old buffer is freed once no handle refers to it.

The new buffer is sized from the live data plus a margin, so a pool shrinks after
routes are withdrawn. Until step 4, both buffers are held, so a long-lived old handle delays the
saving.

The scheduler checks every 50 ms and compacts one shard at a time, when at least 25% of
its slots are dead.

## What It Saves

What can be stated from the code is the fixed part: a million routes need 64 MB of
`RouteEntry` records, plus the trie, plus one copy of each distinct attribute. The gain
over inline storage grows with the length of the attributes and the number of peers that
send the same table. Long community lists and AS paths benefit most. For ORIGIN,
LOCAL_PREF or MED, a four-byte handle is no smaller than the value. The bundle, not the
individual pool, is what makes those cheap.

No measurement of total memory, for Ze or for freeRtr, was made for this report.

## How This Interacts with WireUpdate

1. The session reads the UPDATE into a pooled buffer, checks it under RFC 7606 and wraps
   it in a `WireUpdate`.
2. The RIB compares the attribute fingerprint with the stored route and stops there if
   nothing changed.
3. Otherwise each attribute's raw bytes are interned in the pool for its type. The bytes
   are copied at this point, once per new distinct value.
4. The bundle and the AS_PATH handle go into the `RouteEntry`, which is stored in the
   peer's table for the family.

Reading back, `pool.ASPath.Get(handle)` returns a slice of the pool's buffer, without a
copy. Forwarding does not depend on this: it uses the received bytes directly, as
`20-zero-copy.md` describes.

## Comparison with freeRtr's tabRouteAttr

freeRtr decodes attributes into a `tabRouteAttr` (2421 lines, 74 instance fields):

```java
public int originType;        // selected fields
public int locPref;
public int metric;
public smalist pathSeq;
public smalist confSeq;
public smalist stdComm;
public List<Long> extComm;
public List<tabLargeComm> lrgComm;
public byte[] tunelVal;
```

An UPDATE's attributes are parsed once, and then each prefix gets its own deep copy
(`copyBytes`). There is no sharing by content: a search of the `tab`, `rtr`, `pack` and
`util` packages found no interning or reference counting of attributes. Two points
qualify that:

- **References are shared between tables.** The `lnk` add modes put the same attribute
  object into the merged table, so best-path selection does not multiply the copies.
- **Each copy is compact.** `smalist` holds an exact `int[]`, not a list of boxed
  integers.

Two classes with similar names are unrelated. `rtrBgpMem` is an optional per-neighbour
ring of recent messages for troubleshooting, and it uses memory. `rtrBgpMpns` distributes
MPLS namespace labels.

| Aspect | Ze (attrpool) | freeRtr (tabRouteAttr) |
|--------|---------------|----------------------|
| Storage | Raw wire bytes in shared buffers | Decoded object per path |
| Sharing by content | Per attribute, then per bundle | None |
| Sharing by reference | Handles, counted | Between tables, through the GC |
| Fixed record per route | 64 bytes, attributes excluded | Entry and full attribute object, not measured |
| AS path and communities | One copy per distinct value | One `int[]` per route |
| Reading a value | Resolve the handle, decode bytes | Read a field |
| Changing a value | Intern the new value, release the old | Assign, after a copy if shared |
| Unchanged re-announcement | Detected by fingerprint before parsing | Parsed again |
| Reclaiming memory | Reference counts and compaction | Garbage collector |
| Upkeep | Exact reference counts | Every field listed in `copyBytes` |

## Conclusion

The pools give Ze a denser BGP RIB, most clearly with many peers sending similar tables.
The price is a hand-built memory manager: sharding, two reference-counted levels,
compaction and debug guards. freeRtr gets correct lifetimes from its runtime, and its
policy code reads plain fields.

freeRtr's `smalist` shows that a compact representation recovers part of the gap without
any of that machinery.

Ze is pre-release, and the pools' behaviour under long-running churn has not been
established by this report.
