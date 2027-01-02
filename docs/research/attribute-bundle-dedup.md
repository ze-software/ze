# Attribute Bundle Dedup Analysis

## Overview

`./le mrt attributes <mrt-file.gz>` measures how much route attribute data
can be deduplicated by hashing attribute bundles. The analysis processes
RIPE RIS and RouteViews MRT dumps (TABLE_DUMP_V2 RIB snapshots and BGP4MP
live update streams), fetched via `./le mrt download`.

## What is a "bundle"?

A bundle is an FNV-64a hash of concatenated `(type_code, raw_wire_value)` pairs
from a route's path attributes. Hashing operates on raw wire bytes as they appear
in the MRT dump, not parsed or reconstructed data.

Four bundle variants are computed per route simultaneously
(`attrAnalyzeRoute` in `internal/analyze/attributes.go`):

| Bundle | Includes | Excludes |
|---|---|---|
| Without AS_PATH | All path attributes except AS_PATH (2), AS4_PATH (17), MP_REACH (14), MP_UNREACH (15) | AS_PATH, AS4_PATH, MP_REACH/UNREACH |
| With AS_PATH | All path attributes except MP_REACH (14), MP_UNREACH (15) | MP_REACH/UNREACH only |
| No communities | Like "Without AS_PATH" but also excludes COMMUNITY (8), LARGE_COMMUNITY (32), EXT_COMMUNITY (16) | AS_PATH + all community types |
| Minimal | Only ORIGIN (1) + NEXT_HOP (3) + LOCAL_PREF (5) | Everything else |

MP_REACH/MP_UNREACH are always excluded because they carry per-prefix NLRI data
that is inherently unique per route.

## How uniqueness is counted

Each hash is used as a key in `map[uint64]uint64` (hash to occurrence count).
Unique bundles = `len(map)`. Dedup rate = `(total - unique) / total`.

```go
func jsonBundle(bs *bundleStats) *attrJSONBundle {
    u := uint64(len(bs.Values))
    hr := 0.0
    if bs.Total > 0 {
        hr = float64(bs.Total-u) / float64(bs.Total)
    }
    return &attrJSONBundle{Total: bs.Total, Unique: u, CacheHitRate: hr}
}
```

## Results (55M routes, full table)

| AS_PATH | Unique bundles | Dedup rate |
|---------|---------------|------------|
| With | 9M / 55M | 84% |
| Without | 1.7M / 55M | 97% |

### Interpretation

- **With AS_PATH (84%):** when AS_PATH is part of the bundle hash, 9M unique
  attribute combinations exist across 55M routes. 84% of routes share their
  full attribute set (including AS_PATH) with at least one other route.

- **Without AS_PATH (97%):** dropping AS_PATH from the hash collapses uniqueness
  to 1.7M. This shows AS_PATH is the primary differentiator between routes that
  otherwise share identical attributes. 97% of routes share their non-AS_PATH
  attributes with other routes.

The gap between 84% and 97% quantifies the cost of AS_PATH diversity. All other
attributes (NEXT_HOP, COMMUNITY, ORIGIN, LOCAL_PREF, etc.) are highly shared.

## Consecutive hit rate (temporal locality)

The code also tracks whether consecutive routes in the MRT stream share the same
bundle hash. This measures whether a single-entry "last bundle" cache would hit,
which is relevant for UPDATE streams where consecutive routes from the same peer
often share attributes.

## AS_PATH suffix sharing analysis

`./le mrt aspath <mrt-file.gz>` builds a reversed trie over all AS_PATHs
to measure suffix sharing. Each AS_PATH is inserted origin-first (reversed),
so paths sharing the same origin and transit chain share trie nodes.

### Results (three vantage points, 2026-03-24)

| Metric | RIPE RIS rrc00 | LINX rrc01 | RouteViews |
|---|---|---|---|
| Collector type | Amsterdam multi-hop | LINX IXP | Oregon multi-hop |
| Total AS_PATHs | 54,680,391 | 44,848,097 | 17,820,553 |
| Unique AS_PATHs | 7,001,820 (87.2%) | 5,610,294 (87.5%) | 2,217,557 (87.6%) |
| Naive storage | 260M slots (~994 MB) | 197M slots (~752 MB) | 77M slots (~296 MB) |
| Reversed trie nodes | 11,284,707 (~43 MB) | 7,064,085 (~27 MB) | 3,487,550 (~13 MB) |
| **Trie compression** | **95.67%** | **96.42%** | **95.50%** |
| Chain nodes | 69.2% | 52.6% | ~68% |

Compression is consistently above 95% across all vantage points. The LINX
collector shows the best compression (96.42%), which makes sense: IXP peers
produce more path diversity at the edge but stronger convergence through
transit, maximizing suffix sharing.

### Path length distribution

75% of paths are 3-5 ASNs long across all three datasets. Peak at length 4
(32%). LINX has more length-2 paths (6% vs 3%) from direct IXP peering.

| Length | RIS rrc00 | LINX rrc01 | RouteViews |
|---|---|---|---|
| 1-2 | 2.9% | 6.0% | 5.4% |
| 3 | 18.2% | 27.7% | 29.4% |
| 4 | 32.1% | 32.4% | 32.5% |
| 5 | 24.0% | 16.0% | 15.9% |
| 6 | 10.9% | 7.4% | 7.2% |
| 7+ | 11.9% | 10.5% | 9.6% |

### Trie shape

- ~86K origin ASNs at trie root (depth 0)
- Branching peaks at depth 2-4 (transit layer)
- LINX has fewer chain nodes (52.6%) than transit collectors (~69%),
  meaning more branching: path compression helps less, but raw
  compression is already higher
- Top origin ASNs by path count: AS16509 (Amazon), AS9808 (China Mobile),
  AS8151 (Uninet), AS12479 (Orange Espana), AS13335 (Cloudflare)

### Implications for Ze's architecture (2026-03-24)

The measurement of 2027-01-01 below replaces the recommendation of this section
for a router. The counts of the section stand.

Per-attribute-type pooling (dedup NEXT_HOP, COMMUNITY, etc. independently)
captures most of the memory savings (97% without AS_PATH).

For AS_PATH itself, a reversed trie with path-compressed chains is the
recommended approach:

- **23x memory reduction** vs storing full paths per route (994 MB to 43 MB
  for raw ASN data, before pointers and bookkeeping)
- Append-only during RIB loading (insert leaf for each new path)
- Prepend-on-export adds one new leaf node (cheap)
- AS_PATH length comparison for best-path requires walking to root (trade-off)
- Path compression on the 69% single-child chains would reduce further

The alternative (whole-path interning, hash to pool index) gets 87% dedup
but stores each of the 7M unique paths fully. That is simpler but uses ~7x
more memory for AS_PATH storage than the trie approach.

## Attribute tables, measured on 2027-01-01

The sections above count values and nodes. This one measures what stores of
different shapes take in memory, and how long their operations take. It was made
to choose the attribute storage that replaced `attrpool` in `bgp-rib` and
`bgp-adj-rib-in` (`spec-compact-adj-rib-in-storage`). None of the new shapes was in
the product then, and the program was a test bench outside the repository. The
figures of the product itself are in
[Attribute Storage](../architecture/pool-architecture.md#what-it-costs).

### Input

| | |
|---|---|
| Recorded table | RouteViews `rib.20251201.0000.bz2` |
| Neighbors | 93 |
| Routes | 37,469,376, IPv4 and IPv6 unicast |
| Left out | 38 routes with an AS_PATH above 255 octets |
| Paths that are not one plain AS_SEQUENCE | 6,573 routes, 0.018%. The trees store them whole |
| Machine | Apple silicon Mac, one goroutine, no lock except in today's pool |
| Memory | Heap after two garbage collections |
| Check | Every 101st route was read back and compared, after the load and after 2 million withdrawals and announcements. Releasing every route left no entry |

The table was measured with one neighbor, with ten, and with all 93.

| Neighbors | Routes | Distinct AS paths |
|---|---|---|
| 1 | 1.05 million | 130,104 |
| 10 | 10.2 million | 1,279,747 |
| 93 | 37.5 million | 4,439,635 |

### Shapes

- **Today's pool**: `attrpool`, one value for each distinct path.
- **Go map**: a Go map with one allocation for each distinct path.
- **Cells**: each distinct path whole, in the smallest fixed-size cell that fits it.
- **Tree**: nodes in one memory block, linked by index. A route holds the last
  node, and the chain leads back to the first. A node holds one AS number (12
  octets) or two (16 octets, and a single one at the end of an odd path). The
  first node is at the neighbor or at the origin.

### Memory of the AS paths, in MB

| Shape | 1 neighbor | 10 neighbors | 93 neighbors |
|---|---|---|---|
| Today's pool | 14.1 | 119.6 | 450.7 |
| Go map | 13.9 | 120.6 | 464.1 |
| Cells | 8.4 | 54.3 | 177.0 (an earlier form, with a shorter length field) |
| Tree from the neighbor, one AS a node | 5.1 | 39.4 | 131.0 |
| Tree from the origin, one AS a node | 12.5 | 41.0 | 120.7 |
| Tree from the neighbor, two ASes a node | 5.3 to 5.4 | 36.9 | 140.5 |
| Tree from the origin, two ASes a node | 9.7 | 42.6 | 115.8 |

With one AS a node, a distinct path costs 1.52, 1.49 and 1.47 nodes from the
neighbor with 1, 10 and 93 neighbors, and 4.31, 1.60 and 1.28 from the origin.
The likely reason is that one neighbor gives few paths to each origin, so few paths
share their end, while they all share their beginning.

### Processor time of the AS paths, in ns an operation

These times are for the shapes alone. "With sections, locks, a queue and read marks"
below says what a product adds to them.

**Compare two figures of one table with each other only.** The times are processor
time of one goroutine, and the machine was busy with other work, so every figure
is higher than on a quiet machine. The two tables are from different runs.

One neighbor, three runs:

| Shape | Load | Store a known path again | Read | Withdraw and announce | Release all |
|---|---|---|---|---|---|
| Today's pool | 182-189 | 190-197 | 29-32 | 552-571 | 50-51 |
| Go map | 100-109 | 83-88 | 31-36 | 238-261 | 25-26 |
| Cells | 102-104 | 83-91 | 7-8 | 248-275 | 24-26 |
| Tree from the neighbor, one AS | 142-151 | 130-137 | 60-65 | 375-411 | 23-25 |
| Tree from the neighbor, two ASes | 105-125 | 98-110 | 40-52 | 260-333 | 11-19 |
| Tree from the origin, one AS | 223-238 | 174-184 | 67-72 | 507-534 | 38-54 |

Two ASes a node, from the neighbor / from the origin:

| Neighbors | Load | Read | Withdraw and announce |
|---|---|---|---|
| 1 | 115 / 150 | 43 / 44 | 287 / 334 |
| 10 | 149 / 163 | 66 / 68 | 403 / 405 |
| 93 | 180 / 176 | 78 / 85 | 427 / 523 |

### All attributes of a route

MP_REACH_NLRI and MP_UNREACH_NLRI are left out. The path, where it is apart, is in
the tree from the neighbor with two ASes a node. The first figure is what the
tables hold. The second adds the references that a route itself holds, 4 octets in
the first three layouts and 8 in the last.

| Layout | 1 neighbor, MB | 10 neighbors, MB | Load, ns a route, 1 / 10 neighbors |
|---|---|---|---|
| The whole block as one value | 14.4 / 18.6 | 185.2 / 226.1 | 121 / 105 |
| The path, and the rest as one block. The pair is stored once | 12.2 / 16.4 | 130.7 / 171.6 | 241 / 254 |
| Every attribute apart, with one list of them all | 17.7 / 21.9 | 193.0 / 233.9 | 239 / 265 |
| The path in the route, with a shared list of the rest | 9.4 / 17.8 | 117.5 / 199.4 | 208 / 215 |

| Distinct | 1 neighbor | 10 neighbors |
|---|---|---|
| Attribute sets, path included | 148,530 | 1,550,481 |
| Attribute sets without the path | 19,218 | 315,647 |

### With sections, locks, a queue and read marks

The tables above time the trees alone: one goroutine, no lock, and a node freed at
once. **They are not the times of a router.** A second run on 2027-01-01 added to the
tree from the neighbor, with two ASes a node, what a product needs:

- 16 sections with a lock each
- an index that grows in parts of at most 1024 entries
- a queue of 256 released nodes in each section
- a mark around each read, so that no node is freed under a reader

The program emptied the queues itself, so a worker that does it is not in the figures.
The machine was quiet enough for wall time and processor time to agree with one session.

All nodes of a path have to be in one section. Two rules for the choice of that section
were measured: the first AS of the path, and its first node, which is its first two ASes.

| Shape | 1 neighbor, MB | 10 neighbors, MB |
|---|---|---|
| Today's pool | 14.1 | 119.7 |
| Tree alone | 5.34 | 36.9 |
| Tree with the additions, the first AS chooses | 5.28 | 39.0 |
| Tree with the additions, the first node chooses, chunks of 1024 nodes | 5.27 | 38.5 |

Processor time with one neighbor, in ns an operation. The last row is one run:

| Shape | Load | Store a known path again | Read | Withdraw and announce | Release all |
|---|---|---|---|---|---|
| Today's pool | 125-135 | 131-141 | 14-19 | 380-420 | 27-29 |
| Tree alone | 89 | 75-85 | 26-30 | 210-235 | 10-12 |
| The first AS chooses | 125-128 | 106-114 | 30-32 | 332-357 | 24-25 |
| The first node chooses, chunks of 1024 nodes | 147 | 122 | 35 | 363 | 26 |

One mark for 64 reads, in place of a mark for each, made no difference that shows.

Sessions that load the whole table at the same time, wall time in ns a route, best of
five:

| Sessions | Today's pool | The first AS chooses | The first node chooses |
|---|---|---|---|
| One | 125-132 | 127 | 144 |
| Two, with one neighbor AS | 94-95 | 151 | 103 |
| Two, with two neighbor ASes | 82-112 | 57 | 104 |

What this says:

- **Memory holds.** The additions cost at most 5% over the tree alone. The AS paths take
  about a third of what they take today.
- **Speed is about what it is today, and no better.** With the first node as the rule, a
  load is about 10% slower than in today's pool, and a withdrawal with an announcement is
  about 10% faster. A path takes about twice as long to read.
- **The first node chooses the section.** With the first AS, two sessions with one
  neighbor AS wait for one lock, and together they load more slowly than one session
  alone.

A list of 48 octets for the attributes beside the path takes the same memory as one of
40, because both are in the cell of 48 octets: 9.4 MB with one neighbor and 117.5 MB with
ten. So the list has places for ORIGINATOR_ID and CLUSTER_LIST at no cost.

### Not measured

- The pauses while an index grows.
- The worker that empties long queues, and the times with the additions side by side with
  today's pool for more than one neighbor.
- `bgp-rib` as a whole with today's `Bundle`, and the dead octets that today's pool
  keeps after churn.
- The pair {path, list of the rest} stored once. By arithmetic it takes about
  16.7 MB with one neighbor and 191 MB with ten, references included.
- The number of neighbors, between 10 and 93, where the tree from the origin
  starts to take less memory than the tree from the neighbor.
- A tree whose single-child chains are collapsed.

### What it changes

| The recommendation of 2026-03-24 | What the measurement says |
|---|---|
| The tree starts at the origin | On a router with one to ten neighbors, the tree from the neighbor takes less memory: 5.4 MB against 9.7, and 36.9 MB against 42.6. The origin takes 18% less with all 93. The counts of 2026-03-24 were made on route collectors, and from the origin alone |
| Chains with a single child are collapsed | Two ASes in a node do a part of it with nodes of one size, which an index can name. It halves the steps of a chain, and with one neighbor it was faster than one AS a node in every operation |
| Whole paths take about 7 times the memory of the trie | That counted AS numbers alone, with no links, reference counts or index. With them, whole paths in cells take 1.3 to 1.6 times the memory of the tree from the neighbor with two ASes a node, and they are read faster |
| A prepend on export adds one node | That holds from the origin only. From the neighbor, a prepended path starts another tree and shares no node with the received one |
| The length of a path needs a walk to the root | It still does. The design keeps the length in the route record, so best path does not walk |

## Related

- `docs/research/mrt-attribute-caching.md` -- earlier caching analysis
- `docs/research/performance-analysis.md` -- broader performance findings
- `internal/analyze/attributes.go` -- bundle dedup implementation
- `internal/analyze/aspath.go` -- suffix sharing trie implementation
