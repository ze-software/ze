# Attribute Storage

`bgp-rib` and `bgp-adj-rib-in` hold the attributes of every route that Ze receives, and
`bgp-rib` those of every route that it sends. Most routes share their attributes with many
others, so both plugins keep each value once, in the tables of
`internal/component/bgp/attrtable`. This page says why the tables have the form they have,
how they work, and what they cost.

| Question | Page |
|----------|------|
| What does a route record hold, and what happens when a table is full? | [rib-storage-design.md](plugin/rib-storage-design.md#how-the-attributes-of-a-route-are-stored) |
| How long may code look at a stored value? | [lifetime-contracts.md](memory/lifetime-contracts.md), "B. Attribute tables" |
| Which pool or table fits another need? | [buffer-architecture.md](buffer-architecture.md#choosing-a-pool) |

The engine keeps no attributes of a route. It hands each plugin the octets of the UPDATE.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Each path attribute has a table of its own, which holds each value once with the number of its references, and reuses the position of a value that nothing references. An integer attribute is a number in the route's record or in its attribute list, never a reference to a table of numbers. AS paths are a tree held in one memory block and linked by indexes, where a route points at the last element and the chain leads back to the first. Thomas said (dictated) of the attribute pool: "The design is wrong", "We should have a table per attribute", for integers "we could have a number in that case which is not linking to an attribute", "The value itself and the number of referee. So we can effectively free the position in that list later on", "instead of using pointer for the structure and a tree, we can still use effectively a memory block with indexes", "We point to the last element and the chain brings us back to the first to rebuild the AS path", "I want to know what is the best design in terms of performance and memory usage". He ordered: "document that design for the change to make sure we have it documented and then implement it", with "a quick test before implementation". The sentences outside his quotes are the main session's wording | Repairing the double buffer and its compaction in place of replacing them; a table for ORIGIN, MULTI_EXIT_DISC or LOCAL_PREF; a tree of Go pointers; keeping `attrpool` beside the tables once nothing uses it | plan/post-release/engineering/spec-compact-adj-rib-in-storage.md | 2027-01-01 |
| A released value is not freed at once. It goes into a buffer, and the oldest one in the buffer is freed instead, so there is always a delay between the request and the free. Thomas said (dictated): "instead of freeing the immediate one, we free the one left in the buffer, having effectively always a delay between the moment we request a free and the moment the free is effectively enacted, we should prevent freeing something still in usage" | Giving a position to another value in the release that gave up its last reference | plan/post-release/engineering/spec-compact-adj-rib-in-storage.md | 2027-01-01 |
| A node of the AS path tree holds two AS numbers, and the last node of a path with an odd count holds one. Thomas proposed (dictated): "not have the value by single ASN but by two of them", with a single value for the last one. Measured on a recorded table, it was faster than one AS number in each node in every operation, with one neighbour. Its memory is 5% more with one neighbour, 6% less with ten and 7% more with 93. The sentences outside his quote are the main session's wording | One AS number in each node | plan/post-release/engineering/spec-compact-adj-rib-in-storage.md | 2027-01-01 |

The four points below are the main session's recommendations. None is a ruling of Thomas. He was
told the second and the fourth, and that the main session would go with them unless he objected. He
answered with the refinements above and no objection. He was told of the third as a likely layout,
before its figures were known.

- **The oldest released value is freed only when every reader that ran while it was queued has
  finished.** A delay counted in releases alone is no guarantee: a mass withdrawal empties a buffer
  of any fixed size while one reader is paused. So the buffer grows while such a reader runs.
- **The tree starts at the neighbour's AS.** Thomas proposed to start at the origin. Measured on
  a recorded table with two AS numbers a node, the tree from the neighbour takes 5.4 MB against
  9.7 MB with one neighbour, and 36.9 MB against 42.6 MB with ten. With all 93 neighbours the tree
  from the origin takes 18% less, 115.8 MB against 140.5 MB. A router has one to some tens of
  neighbours. A route collector would pay for this choice.
- **A `bgp-rib` route holds its path and one reference to a shared list of its other attributes.**
  The ten-neighbour table has 1,550,481 distinct attribute sets, and 315,647 without the path. The
  reason is that one attribute, or an integer, is read without parsing a block. It is not memory:
  with the references of the routes it takes 199.4 MB with ten neighbours, and the path beside one
  block of everything else takes 171.6 MB.
- **`bgp-adj-rib-in` keeps the attribute block of an UPDATE as one value**, because a replay has to
  give back the received bytes. It costs about 2 octets a route with one neighbour and 5 with ten,
  against a block without its path, and it loads in half the time.

## Why attribute dedup pays

Attribute deduplication is worth its machinery because real BGP attribute bytes
overlap heavily. Training intuition says the opposite, so these four facts are
the ones to check a design against.

| Fact | Why it matters |
|------|---------------|
| NEXT_HOP is set at the eBGP border router, so all IBGP routes share a small set of next-hops: the L3 device originating the prefix, or the eBGP peer | Attribute byte overlap across IBGP peers is high, not low |
| MED, LOCAL_PREF and communities are policy-set by the sender, and tend to be identical across many routes from the same peer | Same-peer attribute reuse is very high |
| AS_PATH is identical for all routes learned from the same external source, and IBGP does not prepend | Cross-peer attribute overlap within an AS is significant |
| UPDATE packing groups NLRIs with identical attributes into one message, but convergence events and incremental announcements spread them across several UPDATEs | Attribute reuse across UPDATEs from one peer is common |

## How a table works

A plugin process makes one `Group`, which holds its tables, and every network instance of
the process uses them. There are three kinds of table:

| Table | What it holds once | Used for |
|-------|--------------------|----------|
| `Values` | The octets of one attribute | Every attribute that is no integer, MPLS label stacks, sent attribute blocks, and the blocks and next hops of `bgp-adj-rib-in` |
| `Paths` | An AS path, as a chain of nodes with two AS numbers each. Paths that begin alike share those nodes | AS_PATH |
| `Lists` | A struct of numbers and references | The attributes of a route other than its path |

Each has a reference type of its own, so the compiler refuses a reference to a next hop
where one to a community list belongs. A reference is a number of 32 bits and not a Go
pointer, so the garbage collector does not follow it.
<!-- source: internal/component/bgp/attrtable/group.go -- Group -->
<!-- source: internal/component/bgp/attrtable/values.go -- Values, ValueRef -->
<!-- source: internal/component/bgp/attrtable/paths.go -- Paths, node -->
<!-- source: internal/component/bgp/attrtable/lists.go -- Lists -->

**To store a value,** the table hashes it and looks it up. A value that is there gets one
more reference. A new value takes a free position. A table has 16 sections, each with its
own lock, and the hash chooses the section, so two sessions seldom wait for each other. The
index grows in small segments, and no single insert rehashes a whole table.
<!-- source: internal/component/bgp/attrtable/section.go -- sectionCount -->
<!-- source: internal/component/bgp/attrtable/index.go -- Index -->

**To read a value** takes no lock. The reader holds a reference, or has the lock that keeps
the route in its store, or has made a mark that says when its read began.
<!-- source: internal/component/bgp/attrtable/mark.go -- Mark, ReaderKind -->

**To release a value** puts it in the queue of its section when that was the last
reference. The oldest entry of the queue is freed once every read that was running when it
was released has ended. A quiet queue keeps its last 16 entries. Nothing ever moves a
stored value: a freed position takes the next value of its size, and a block of positions
that holds nothing goes back to the garbage collector.
<!-- source: internal/component/bgp/attrtable/section.go -- drop, turns, queueRest -->
<!-- source: internal/component/bgp/attrtable/queue.go -- waitQueue -->
<!-- source: internal/component/bgp/attrtable/slab.go -- slab -->
<!-- test: internal/component/bgp/attrtable/delayed_free_model_test.go -->

A debug build scrambles a freed value and never uses its position again. Code that keeps a
reference too long then reads the scramble, and not the attributes of another route.

### The worker

A release frees at most two entries, so that no session pays for a mass withdrawal. One
worker of each plugin process frees the rest. It starts with the plugin and stops when the
plugin has released its routes. It reports a read that has kept values waiting for 30 seconds,
as a warning that says what the read is for.
<!-- source: internal/component/bgp/attrtable/worker.go -- Worker, longReadAfter -->
<!-- source: internal/component/bgp/plugins/rib/compaction.go -- startTableWorker, reportLongRead -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- startWorkers, shutdown -->

`pool.AllNamedPools()` is the one list of the tables of `bgp-rib`. `show metrics pool` and
the `ze_attr_pool_*` gauges read it, so a table added there is in both, under one name.
<!-- source: internal/component/bgp/plugins/rib/pool/reference.go -- AllNamedPools -->

## pool-stats, the operator view of the attribute tables

`show metrics pool` (RPC `ze-bgp:pool-stats`) shows the tables of `bgp-rib`.
It answers one row per table in
`pool.AllNamedPools()` order, which is by name: `live-slots`, `waiting-slots`,
`free-slots`, `live-bytes`, `waiting-bytes`, `free-bytes`, `intern`, `hits` and
`dedup-rate`, then the `count` of rows and the `total-*` sums. What each key
tells an operator is in [the command page](./api/commands.md#metrics-commands-ze).
<!-- source: internal/component/bgp/plugins/rib/poolcmd/pool_stats.go -- handlePoolStats -->
<!-- source: internal/component/bgp/plugins/rib/pool/reference.go -- AllNamedPools -->

A slot is the position of one stored value, of one node of the AS path tree, or
of one attribute list. Each slot is counted once:

- **Live:** something holds a reference to it. A value that only a waiting list
  holds is live, and so is a node that only a waiting node holds. The release
  that gives the last reference back takes the slot out of this count at once.
- **Waiting:** nothing holds a reference to it, and its position is not given to
  another value yet. A quiet queue keeps its last 16 entries. Each table has 16
  queues, and `as-path` has 32, so up to 256 slots, or 512, wait on a quiet router.
- **Free:** the next value can take it. Ze gives a block of slots back when none of
  them holds a value, and the free slots of every other block stay in this count. A
  value above 4096 octets has an allocation of its own, which goes when it is freed,
  so its slot adds nothing to `free-bytes`.

The bytes are those of the positions, which can be larger than the values in
them. A row is read one section after the other, so while routes change it is not
the state of one moment.
<!-- source: internal/component/bgp/attrtable/section.go -- Figures, core.addTo, core.drop, core.turns, queueRest -->
<!-- source: internal/component/bgp/attrtable/values.go -- cells.spare -->
<!-- source: internal/component/bgp/attrtable/paths.go -- Paths.Figures -->
<!-- source: internal/component/bgp/attrtable/slab.go -- slab.free, slab.drop -->

The handler is the `poolcmd` package inside the rib plugin
(`internal/component/bgp/plugins/rib/poolcmd/`), with its command module
`ze-rib-poolstats-cmd.yang` beside it in `poolcmd/yang/`. It reads the tables
the rib plugin owns, in process, so removing the rib plugin removes the command
with it. The `ze-bgp:` prefix on the RPC name is a legacy label, not an
ownership claim. `test/plugin/bgp-pool-stats.ci` proves the path.
<!-- source: internal/component/bgp/plugins/rib/poolcmd/register.go -- init -->

## Sent attribute blocks

`bgp-rib` keeps the attribute block of each sent UPDATE as one value of `pool.RibOut`. The
same UPDATE sent to many peers is one value with a reference for each of them. What else a
sent route records is in
[rib-storage-design.md](plugin/rib-storage-design.md#adj-rib-out-native-inventory).
<!-- source: internal/component/bgp/plugins/rib/pool/ribout.go -- RibOut -->

Each `ribOutEntry` also retains the original export input export policy judged
before it ran (`InputKind`, `InputHandle`, `InputMPNextHop`, `InputMeta`):
- **Equal non-MP input (`ribOutInputSharesSent`)**: reuses the single sent
  `AttrHandle` reference with no second pool reference or copy.
- **Distinct nonempty non-MP input (`ribOutInputDistinct`)**: holds one
  additional `pool.RibOut` reference per stored entry (`InputHandle`). An
  intern hit reuses the existing pooled slot; an intern miss stores the
  distinct packed attribute bytes in `pool.RibOut`.
- **MP-only change or empty input (`ribOutInputEmpty`)**: needs no second
  packed `pool.RibOut` handle; original MP next-hop octets live on the entry
  (`InputMPNextHop`) and empty inputs carry no handle.
- **Pending desired entries and in-flight replay stages**: transferring a
  policy-withdrawn route's input into `replayPendingStore` or
  `replayInFlightStage` holds one `pool.RibOut` reference for its distinct
  nonempty input (adding a ref when detaching from a `SharesSent` sent entry
  before the sent entry is released). Restoration, cancellation, source
  withdrawal or replacement, retired-session settlement, and teardown release
  every pending and staged handle back to baseline.
<!-- source: internal/component/bgp/plugins/rib/rib_sent_input.go -- newSentInput, ribOutEntry.replaceSentHandle -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_pending.go -- pendingDesiredEntry.release, pendingDesiredFromRibOut -->
<!-- source: internal/component/bgp/plugins/rib/rib_replay_tx.go -- replayInFlightStage.release, settleReplaySessionRetired -->
<!-- test: internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go BenchmarkRefreshInputStorage -->

## What it costs

Measured on 2027-01-02 with the code of the two plugins, on the RouteViews table
`rib.20251201.0000.bz2`: IPv4 and IPv6 unicast, heap after two collections, on an Apple
silicon Mac. MP_REACH_NLRI and MP_UNREACH_NLRI are left out. The one and the ten neighbors
are those with the most routes.

| What is stored | 1 neighbor, 1,048,248 routes | 10 neighbors, 10,236,321 routes | 93 neighbors, 37,469,414 routes |
|----------------|------------------------------|---------------------------------|---------------------------------|
| AS paths | 4.5 MB | 38.1 MB | 131.2 MB |
| All attributes of `bgp-rib`, AS paths included | 6.5 MB | 67.3 MB | not measured |
| `bgp-rib` with its route records and prefixes | 104.4 MB, 100 octets a route | 1,022 MB, 100 octets a route | not measured |
| Attribute blocks of `bgp-adj-rib-in` | 8.4 MB | 145.6 MB | not measured |
| `bgp-adj-rib-in` with its route records, each route in an UPDATE of its own | 51.2 MB, 49 octets a route | 563.0 MB, 55 octets a route | not measured |

The storage before this one, on the same table with one neighbor:

| | Before | Now |
|---|---|---|
| `bgp-adj-rib-in`, all routes | 461.2 MB | 51.2 MB |
| `bgp-rib`, attributes alone | 18.8 MB | 6.5 MB |
| `bgp-rib`, all routes | 116.7 MB | 104.4 MB |
| Attribute memory that stays when every route is gone | 15 MB | 3.4 MB in `bgp-rib` (10.0 MB with ten neighbors) and 1.9 MB in `bgp-adj-rib-in` (4.3 MB with ten), the 16 released values kept at rest in each section's queue |
| `bgp-rib`, withdraw and announce one route | 1,668 ns of processor time | 1,172 ns |
| `bgp-rib`, write the attributes of one route back as octets | 215 ns | 314 ns |

The last row is the price: a route's attributes are put together from several places when a
command or a replay asks for them. An election does not do that.

## Related pages

- [RIB storage](plugin/rib-storage-design.md): what the two plugins keep for a route
- [Measurements that chose this design](../research/attribute-bundle-dedup.md)
- [Plugins and the RIB](rib-transition.md): why the routes are in plugins and not in the engine
