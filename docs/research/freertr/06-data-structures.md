# Core Data Structures: tabGen vs Ze's Pools and RIBs

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

freeRtr and Ze store route data in fundamentally different ways. freeRtr uses `tabGen`, a
general sorted collection made of blocks, and `tabRouteAttr`, one object with a field for
every attribute any protocol can give a route. Ze stores BGP attributes as wire bytes in
shared, reference-counted pools, stores prefixes in a trie, and gives all protocols a
separate, smaller route record in a unified Loc-RIB.

---

## freeRtr: tabGen, A Block-Array Sorted Collection

### Structure

`tabGen<T>` (`src/org/freertr/tab/tabGen.java`, 407 lines) is a sorted, synchronised list
used for nearly every table: routes, interfaces, VRFs, access lists and more.

```java
public class tabGen<T extends Comparable<? super T>> {   // shortened
    private final static int thrsElm = 1000;   // block split threshold
    private final static int thrsBlkA = 100;   // block array growth increment
    private final static int thrsBlkD = 200;   // block array shrink threshold

    private T[][] valD;    // blocks of elements
    private int[] begD;    // global index of each block's first element
    private int[] sizD;    // number of elements in each block
    private int valN;      // total element count
    private int blkN;      // number of active blocks
    private int lstB;      // last accessed block
    private int lstI;      // last accessed index within the block
    private final Object lck;
}
```

A block that reaches 1000 elements splits in half. An empty block is removed and the
higher blocks move down. `begD` holds the global index at which each block starts.

### Search

Lookup is a binary search over blocks, then one within the block. Shortened:

```java
private int doFind(T val) {
    int lower = 0;
    int upper = blkN - 1;
    if (upper > 0) {
        // compare with the first and last element of block lstB
        // to narrow the range, then:
        for (; lower <= upper;) {
            lstB = (lower + upper) >>> 1;
            cmp = valD[lstB][0].compareTo(val);
            // ... halve the range, or return begD[lstB] on a match
        }
        lstB = lower - 1;          // clamped to 0
    } else {
        lstB = 0;
    }
    // shortcuts: before the first element, or after the last one
    // binary search within valD[lstB]
    return -rowB - lower - 1;      // not found: encodes the insertion point
}
```

Two shortcuts help common patterns. The last block used narrows the search when accesses
are close together. A value beyond either end of the table is detected with one
comparison, which makes loading an already sorted table cheap.

### Insertion Cost

An insertion shifts up to 1000 references within its block, then adds one to the start
index of every later block (`doBegs`). A split also moves the block arrays along by one.
For N elements the search is O(log N), but the insertion is O(block size + number of
blocks). With a million entries there are between 1000 and 2000 blocks, so the update is
short and sequential, but it is not logarithmic.

The blocks hold references, not values. Each comparison follows a pointer to an object
elsewhere on the heap. 1000 references occupy 4 to 8 KB.

### Thread Safety

Every operation takes the same lock:

```java
public T find(T val) {
    synchronized (lck) {
        int i = doFind(val);
        if (i < 0) return null;
        return doGet(i);
    }
}
```

The lock must be exclusive even for reads, because a search updates `lstB` and `lstI`.
Copying a table clones its blocks under this lock but shares the elements. Work such as
encoding can then run on a stable list without holding the lock for long.

---

## freeRtr: tabRoute, The Prefix Table

`tabRoute<T>` (1026 lines) wraps a `tabGen<tabRouteEntry<T>>` and adds an optional trie
(`tabGep`) for longest-match lookup, a `version` counter and default distance, metric and
protocol values. A consumer compares versions to decide whether it has work to do.

### Add Modes

`add()` takes one of ten modes:

| Mode | Behaviour |
|------|----------|
| `notyet` | Add only if the prefix does not exist |
| `better` | Replace only if the new route is better |
| `ecmp` | Add as ECMP if equally good, replace if better |
| `always` / `never` | Unconditional replace, or no change |
| `alters` | Keep every alternative |
| `lnkEcmp` / `lnkAlters` | As above, sharing the attribute objects |
| `lnkBcmp` | ECMP with strict best selection, sharing the attribute objects |
| `altEcmp` | ECMP, assuming ECMP when copying |

Best-path selection is thus part of insertion. The `lnk` modes matter for memory: they
put a reference to an existing `tabRouteAttr` in the new table. The other modes copy it.
freeRtr uses the linking modes when it merges neighbours' tables into the best-path table.

---

## freeRtr: tabRouteEntry, A Route with Alternatives

```java
public class tabRouteEntry<T extends addrType>   // shortened
    implements Comparable<tabRouteEntry<T>> {
    public long rouDst;                    // route distinguisher
    public long oldDst;                    // previous route distinguisher
    public addrPrefix<T> prefix;
    public byte[] nlri;
    public tabRouteAttr<T> best;
    public List<tabRouteAttr<T>> alts;     // all paths, best included
    public counter cntr;                   // software counter
    public counter hwCntr;                 // hardware counter
}
```

`best` is one of the `alts` entries, not a copy. `selectBest()` scans `alts` with
`isOtherBetter()`. `hashBest()` picks `prefix.network.getHashB() % alts.size()`, which
spreads prefixes, not individual flows, over the alternatives.

---

## freeRtr: tabRouteAttr, The Rich Attribute Object

`tabRouteAttr` (2421 lines) has 74 public instance fields and covers every protocol.

| Group | Fields (sample) |
|-------|-----------------|
| Any protocol | `distance`, `metric`, `tag`, `nextHop`, `iface`, `rouTyp`, `protoNum`, `time`, `version` |
| BGP | `originType`, `locPref`, `accIgp`, `bandwidth`, `atomicAggr`, `aggrAs`, `aggrRtr`, `originator`, `clustList` |
| AS path | `pathSeq`, `pathSet`, `confSeq`, `confSet` (`smalist`) |
| Communities | `stdComm` (`smalist`), `extComm` (`List<Long>`), `lrgComm` (`List<tabLargeComm>`), `ip6comm` |
| Validation | `validRoa`, `validAspa`, `onlyCust` |
| Segment routing, BIER | `segrouIdx`, `segrouBeg`, `segrouPrf`, `bierIdx`, `bierSub` |
| Labels, VPN, EVPN | `labelLoc`, `labelRem` (`smalist`), `evpnLab`, `tunelTyp`, `tunelVal`, `pmsiTyp`, `pmsiLab` |
| Newer drafts | `nshChain`, `domainPath`, `safiSpec`, `bfdDiscr`, `hopCapa` |
| Other | `linkStat` (BGP-LS), `unknown` (`List<tabRouteBlob>`) |

### Compact Integer Lists: smalist

`util/smalist.java` (368 lines) holds the AS path, standard communities and
remote labels. It stores an `int[]` of exactly the needed size. A boxed `List<Integer>`
would need an object per element (outside Java's small-integer cache), a reference to
each and spare capacity. This is a real saving for every route and it removes pointer
chasing when paths are compared.

It is a more compact copy, not a shared one. Each `smalist` still belongs to one
attribute object. An append allocates a new array, which suits lists that are built once
and read often.

### The routeType Enum

`routeType` has 50 values, for connected, local, static and other local sources, and for
each routing protocol or route-producing service, usually in IPv4 and IPv6 variants:

```java
public enum routeType {   // shortened
    conn, local, remote, automesh, defpref, staticRoute,
    rip4, rip6, babel4, babel6, blackhole4, blackhole6, olsr4, olsr6,
    ospf4, ospf6, isis4, isis6, rift4, rift6, pvrp4, pvrp6, lsrp4, lsrp6,
    eigrp4, eigrp6, bgp4, bgp6, msdp4, msdp6, rpki4, rpki6,
    // flowspec, ghosthunt, uni2multi, uni2flow, logger,
    // download, deaggr, aggreg, mobile: each in two variants
}
```

### What This Design Means

Every attribute object has room for every protocol, and unused fields are zero or null.
The benefit is uniformity. Comparison, filtering, redistribution and display never ask
which protocol produced a route, and a new attribute is one field plus its copy, compare
and print code.

The cost of the uniform copy is that each field must be listed by hand in `copyBytes()`.

---

## Ze: Attribute Pools

BGP routes in Ze's RIB plugin hold references to attribute bytes. The bytes are stored
once per distinct value in per-type pools (`internal/component/bgp/attrpool`). <!-- doc-links: ignore (the package was removed after this study; the page keeps the source it measured or read) -->
Since this review, `internal/component/bgp/attrtable` has replaced these pools
(`docs/architecture/pool-architecture.md`). Details
are in `21-attribute-pools.md`. The essentials are:

- A `Handle` is **32 bits**: one buffer bit, five bits of pool index and 26 bits of slot.
- Each pool is split into 1 or 16 shards, each with its own lock, slot table and index.
- `Intern(data)` returns the existing handle for equal bytes, or stores them.
- Each shard has two buffers, so live data can be compacted in small steps while old
  handles remain valid.

### RouteEntry

A BGP route is a 64-byte `RouteEntry` (`plugins/rib/storage/routeentry.go`), shortened:

```go
type RouteEntry struct {
	StaleLevel        uint8
	ReceivedLLGRStale bool
	partial           uint8
	ChangedAt         RouteTime
	MsgID             uint64
	SourcePolicyEpoch uint64
	SourceReceipt     uint64
	AttrFingerprint   uint64
	AttrLen           uint32
	Bundle            attrpool.Handle // the 12 non-AS_PATH attributes
	ASPath            attrpool.Handle
	source            *SourceReference
}
```

Attributes take 8 of the 64 bytes. The 12 handles other than AS_PATH form a `Bundle`,
which is itself shared between routes. Most of the record is provenance and staleness,
which cannot be shared. `AttrFingerprint` lets an unchanged re-announcement skip
attribute parsing.

### Prefix Storage

Prefixes are not kept in a sorted list. `internal/core/rib/store` wraps a BART trie
(`github.com/gaissmai/bart`) with values held inline, and a map-based build is available
as a fallback. Each peer's `FamilyRIB` uses the trie for CIDR families, with a small path
set per prefix under ADD-PATH, and maps for families such as EVPN and FlowSpec whose keys
are not prefixes. The trie gives longest-match lookup without a second structure.

---

## Ze: The Unified Loc-RIB

BGP, the IGPs and static, kernel and connected routes contribute to one store (`internal/core/rib/locrib`), and the
system RIB (`internal/component/sysrib`) resolves next hops and feeds the FIB from it.

```go
type PathGroup struct {
	Paths []Path // one per source and instance, typically 1 to 3
	Best  int    // index into Paths, or -1
}
```

`Path` is Ze's counterpart to `tabRouteAttr` at this level. It holds the source,
instance, next hop, interface, distance, metric, labels, SRv6 SID, backup next hop, ECMP
members and a few flags. Selection compares administrative distance, then metric.

The design differs from freeRtr in one important way. Protocol-specific attributes stay
in the protocol's own store, and only what forwarding and arbitration need crosses into
the shared one. BGP, for instance, elects one best path itself and contributes that.
The store is sharded (`ze.rib.shards`, from 1 to 64, one per processor by default) and
there is one per route table.

The boundary is not strict: `Path` carries fields such as `IsEBGP`, `AIGP`
and `BackupRepairLabels` that only some sources set. freeRtr accepted that growth from
the start.

---

## Comparison

| Aspect | freeRtr | Ze |
|--------|------|-----|
| Prefix container | Sorted blocks, optional trie | BART trie, maps for non-CIDR families |
| BGP route | Entry plus a full attribute object per path | 64-byte record with two handles |
| Equal attributes on different prefixes | One copy each | Stored once |
| Equal attributes across tables | Often linked, sometimes copied | Shared through handles |
| AS path and communities | `int[]` per route (`smalist`) | Wire bytes in a pool |
| Attribute access | Direct field access | Resolve the handle, decode wire bytes |
| Locking | One exclusive lock per table | Locks per pool shard and per RIB shard |
| Multipath | `alts` list in the entry | Path set (ADD-PATH), ECMP members in `Path` |
| Reclaiming memory | Garbage collector | Reference counts plus compaction |
| Cross-protocol routes | One attribute class for everything | Compact `Path` in the Loc-RIB |

### Trade-offs

**freeRtr favours simplicity.** A route is a fully decoded object, comparison is field by
field, and any policy can read any attribute. The cost is memory: prefixes that share an
AS path each hold a copy, although `smalist` keeps each copy compact. No figure is
given here for the size of a `tabRouteAttr`, since it was not measured.

**Ze favours density.** Sharing pays because BGP attributes repeat heavily. The cost is
indirection, reference counting that must be exact, and a compactor. freeRtr
leaves lifetimes to the garbage collector.

**The universal object is a good fit for freeRtr.** A route learned from OSPF and one
learned from BGP go through the same `isOtherBetter()` and the same route maps. Ze
runs several protocols too, and answers the same need with the Loc-RIB.
Its policy code can see fewer attributes across protocol boundaries as a result.

**Sorted blocks against a trie.** `tabGen` gives ordered iteration and access by index,
and one class serves every table in the program. Ze's trie is specialised for prefixes
and gives longest match directly, but other tables need other structures.
