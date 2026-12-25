# IS-IS Link-State Database

`internal/plugins/isis/lsdb` is the per-level store of every LSP plus own-LSP
origination: the entry model, the freshness compare, the per-circuit flooding
flags, aging with zero-age purge, refresh, sequence wraparound, and fragmentation
across LSP numbers 0 to 255.

The **wire** contents of an originated LSP, the aging and purge timings, and the
fragmentation rules are documented in
[`../wire/isis.md`](../wire/isis.md). This page carries the storage and
engine-side design.

| Concern | File |
|---------|------|
| The two-level store and flag API | `lsdb/lsdb.go` |
| Per-LSP entry, lazy decode, freshness compare | `lsdb/entry.go` |
| Own-LSP origination and the fragment packer | `lsdb/origination.go` |
| Aging, purge, garbage collection | `lsdb/aging.go` |
| IPv6 scope filters | `lsdb/origination_ipv6.go` |
| Engine glue | `lsdb_wiring.go` |
| Own-LSP sequence and conflict state | `own_lsp_conflict.go` |

## Decision: store raw bytes, parse TLVs lazily

An entry holds one **owned** copy of the verbatim PDU plus a small typed header
(LSP ID, sequence, remaining lifetime, checksum, type block) and parses TLVs only
on demand. This mirrors the BGP `WireUpdate` model: an LSP carrying an unknown
TLV re-floods byte for byte (ISO/IEC 10589 clause 7.3.14), and SPF and the CLI
parse only what they need.

Receive and insert always copy into an entry-owned slice, so a reused transport
receive buffer cannot corrupt a stored entry. A test scribbles the caller's
buffer after the store and asserts the stored bytes are intact.

<!-- source: internal/plugins/isis/lsdb/entry.go -- Entry, Raw, Decode, compareFreshness -->
<!-- source: internal/plugins/isis/lsdb/lsdb.go -- the two-level store, Receive, Insert, the flag API -->

## Decision: the LSDB stores the flooding flags, the flooding layer drives them

The send-routeing-message (SRM) and send-sequence-number (SSN) flags are per-LSP,
per-circuit maps keyed by a small engine-assigned circuit ID rather than the
sparse kernel ifindex. The LSDB stores, queries and clears them; the flooding
layer drives them. A third map distinguishes a first flood from a true
retransmission, so the resend counter is accurate. Closing a circuit drops it
from every entry.

## Decision: freshness has three tiers, in order

Sequence, then a purge tiebreak, then checksum.

- A higher sequence is newer.
- At an equal sequence a remaining-lifetime-0 purge beats a live LSP (clause
  7.3.16.1): a withdrawn LSP cannot be resurrected.
- At an equal sequence and equal purge state, a differing checksum keeps **ours**
  so a bit-flipped duplicate cannot displace a good LSP. The originator bumps its
  sequence to resolve genuine ambiguity.

Skipping the lifetime tier loses every purge that arrives at the same sequence.

Freshness is a local comparison result, not a received numeric code. The LSDB,
flooder and engine handle all three outcomes explicitly. An unknown result is a
`BUG` assertion; raw sequence, lifetime and checksum values still pass through the
comparison before these consumers see them. Zero remains `Older`.

<!-- source: internal/plugins/isis/lsdb/entry.go -- Freshness, compareFreshness -->
<!-- source: internal/plugins/isis/lsdb/lsdb.go -- Receive -->
<!-- source: internal/plugins/isis/lsdb/flooding.go -- ReceiveLSP -->
<!-- source: internal/plugins/isis/flooding_wiring.go -- handleLSP -->

## Decision: purge is not expiry, and both are retained

A lifetime-0 LSP is **marked** purged, not deleted, and kept for the zero-age
lifetime before it is collected. A purge that arrived on the wire is re-flooded
once inside that window, guarded so there is no per-second storm, and it stays
observably distinct from a local expiry through a received-purge flag.

<!-- source: internal/plugins/isis/lsdb/aging.go -- Tick, markPurgedLocked, the zero-age grace and collection -->

## Decision: origination is a pure function, so a redundant regeneration is free

Origination is full regeneration from `(node info, level state, signer)`. Because it is
pure, the engine compares the freshly built input against the last-originated
input and skips a regeneration that would produce the same bytes. An adjacency
flap that fires origination from several goroutines for the **same** resulting
state collapses to one sequence bump and one re-flood, while a real topology
change always falls through. This is the flooding-amplification fix.

<!-- source: internal/plugins/isis/lsdb/origination.go -- the Originator, full regeneration, the fragment packer -->

The metric style is the one origination input the Originator holds itself
(`SetMetricStyle`, wide from `NewOriginator`): narrow, transition or wide
decides whether neighbors and IPv4 prefixes are packed as TLV 2 / TLV 128, as
TLV 22 / TLV 135, or as both, each family as its own run so the packer extends
one open TLV. A style change leaves the `(node info, level state)` input equal,
so the engine drops the own and pseudo-node coalescing records when it applies
one (`applyMetricStyle`), and the next pass re-originates instead of skipping.
The TLV 2 value opens with a Virtual Flag octet; `addLedEntry` writes it at the
start of every TLV 2 it opens, so a run that overflows one TLV stays decodable.

<!-- source: internal/plugins/isis/lsdb/metric_style.go -- MetricStyle -->
<!-- source: internal/plugins/isis/lsdb/encode.go -- fragmentPacker.addLedEntry, narrowISReachEntryBytes -->
<!-- source: internal/plugins/isis/server.go -- applyMetricStyle -->

## Decision: sequence wraparound is purge, suspend, then restart at 1

At the 32-bit maximum the originator purges the LSP ID at that sequence, records
a suspension deadline of max age plus the zero-age lifetime, and refuses to
re-originate that ID until the window elapses. It then restarts at 1.

The wrap pass itself does **not** produce the sequence-1 LSP: a wrapped fragment
is purged, suspended and skipped on that same pass, and a **later** origination
call after the deadline produces it.

## Decision: engine glue lives in its own root file

`lsdb_wiring.go` owns the engine's LSDB and originator, the adjacency-up
origination trigger, the one-second aging loop, SRM arming on eligible circuits,
and the snapshot proxy. It is a sibling of `flooding_wiring.go` and
`dis_wiring.go` rather than being threaded through the circuit or LSDB packages.

On each origination pass, `originate` snapshots the active shutdown-drain state
(`e.draining`) once and feeds it into both `nodeInfo` and `levelState`:

- `nodeInfo` sets `Overload` from `cfg.Overload || draining` (RFC 3787 Section
  4), so LSP number zero carries the overload bit during a shutdown drain even
  when `isis overload` is false, and `show isis database` reflects it directly
  from the stored LSP entry.
- While draining, `levelState` raises every advertised prefix metric in the
  assembled copy (`applyDrainPrefixMetrics`): wide IPv4 (TLV 135) and IPv6
  (TLV 236) prefixes take `0x7f000000` (half of `MAX_PATH_METRIC` `0xfe000000`,
  keeping Ze's prefixes and loopback routable at distant receivers while
  preferring any realistic alternate), and narrow leaked entries
  (`PrefixInfo.Narrow`, TLV 128/130) take `63`. The engine's stored
  `e.prefixes`, `e.redistPrefixes`, and `e.leakedPrefixes` sets (and their IPv6
  counterparts) are never mutated in place. Because `originationUnchanged`
  compares the assembled `(NodeInfo, LevelState)` input, entering drain always
  registers as a change and any later regeneration during the drain wait keeps
  both the overload bit and the raised prefix metrics.

<!-- source: internal/plugins/isis/lsdb_wiring.go -- the engine LSDB, the aging loop, SRM arming, nodeInfo, levelState, applyDrainPrefixMetrics -->
<!-- source: internal/plugins/isis/drain.go -- drain -->

Every LSDB change is published as an `lsp-change` event by `publishLSPChange`.
An emit the bus refuses is a defect in Ze and leaves the LSDB as it is:
`noteLSPChangeRefused` counts each one in
`ze_isis_lsp_change_events_refused_total{network_instance}` and logs only the
first per engine, because the event is per LSP
([`isis-4-component-config.md`](isis-4-component-config.md), "a refused event
emit is a defect"). All five LSDB-owned series (`ze_isis_lsps`,
`ze_isis_lsp_fragments`, `ze_isis_lsp_originations_total`,
`ze_isis_sequence_wraps_total`, `ze_isis_purges_total`) carry
`{level,network_instance}`, and removing a named instance zeroes and deletes
its `ze_isis_lsps` and `ze_isis_lsp_fragments` cells.

<!-- source: internal/plugins/isis/lsdb_wiring.go -- publishLSPChange -->
<!-- source: internal/plugins/isis/events.go -- noteLSPChangeRefused -->

## Trap: the aging tick is the only refresh driver in a quiescent network

The aging pass folds in own-LSP and pseudo-node refresh. Without that, nothing
else calls origination in a settled network, the node's own LSPs age to max age
and purge, and the node vanishes from its peers' databases. Refresh is cheap when
it is not due: a timestamp compare and a signer compare, with no level-state rebuild.

<!-- source: internal/plugins/isis/lsdb_wiring.go -- ageOnce, refreshDueLevels -->

## Trap: stale-fragment purge stops at the first gap

The stale-fragment walk stops at the first absent fragment number. Fragments are
always contiguous from 0, so a gap means "no more own fragments", not "skip and
continue".

## Trap: an equal-sequence update does not re-store bytes

Only a newer LSP, or a first sighting, copies raw bytes and bumps the size gauge.
An equal-sequence update touches the lifetime alone; an older one stores nothing.
The sorted-ID cache is rebuilt only when the **key set** changes, never on a
freshness overwrite, so the hot flood and CSNP path copies an already-sorted
slice under the read lock.

## Trap: a purge must strip the body and be re-signed

RFC 5304 section 2 requires an originator that purges to remove the LSP body and
add the authentication TLV. Every purge routes through the body strip and then
the signer, so a purge can never carry a stray body and always carries a valid
TLV 10 when signing is on. A purge that cannot be signed is not stored, and the entry
stays as it was until a later pass can sign it.

<!-- source: internal/plugins/isis/lsdb/origination.go -- buildPurgeLocked, purgeFragmentLocked -->

## Decision: the aging tick finishes the withdrawals

Origination covers only the LSPs this node still originates. `RenewWithdrawals`, at the
end of each aging tick, covers the ones it no longer does. It writes a purge for:

- an own LSP under an earlier System ID, at a new sequence number;
- a stored purge whose authentication is not the current one, at the same sequence
  number;
- an own LSP that aged out here, whose stored bytes still carry the lifetime it was
  originated with.

The new sequence number is one above the higher of the stored one and the last one this
node assigned or was shown in a claim. A purge replaces an entry only while that entry
is still the stored one (`replaceIfCurrent`), so a newer LSP that arrives while the
purge is signed is kept.

An LSP ID under an earlier System ID that another router claimed is left alone for
`ZeroAgeLifetime` (60 seconds) after this node answered the claim
(`RaiseSequenceFloor`, `yieldedLocked`). There are two ways to get such a claim:

- Two routers have one System ID, and this node takes another one. The other router
  answers this node's higher sequence number with a new claim. That claim is now an LSP
  of another system, so it replaces the copy stored here and is never purged.
- This node restarted, and a neighbor sent back its own LSP from before the restart.
  Nobody repeats that claim, so the purge goes out when the 60 seconds are over.

The hold is short because nothing refreshes the LSP any more. With a hold as long as the
LSP lifetime, the LSP would age out first and the purge would never be sent. A purge that
is wrong all the same is repaired by the router that uses the ID: it holds an un-expired
LSP of its own, so it originates that LSP again above the purge (ISO/IEC 10589 clause
7.3.16.4 c). A claimed LSP that does age out here is not flooded and not purged
(`Yielded`), because it aged out at every peer too.

<!-- source: internal/plugins/isis/lsdb/origination.go -- RenewWithdrawals, renewWithdrawalLocked, yieldedLocked, nextPurgeSequenceLocked -->
<!-- source: internal/plugins/isis/lsdb/lsdb.go -- ownWithdrawals, replaceIfCurrent -->
<!-- source: internal/plugins/isis/lsdb_wiring.go -- renewWithdrawals, finishWithdrawals, yielded, refloodPurge -->
<!-- test: internal/plugins/isis/lsdb/withdrawal_review_test.go TestClaimHoldsAPurgeForTheZeroAgeLifetimeOnly, TestWrongPurgeIsAnsweredByTheRouterThatUsesTheID -->

## Trap: the metric handle read is the race, not the increment

`SetMetrics` rebinds the interface value under the write lock while the
originator increments counters holding its **own** mutex. The counter increment
is concurrency-safe; the **handle read** is not, so it is taken under the lock.
The LSDB never acquires the originator's mutex, so there is no lock-ordering
cycle.

## Bounds

A 256-fragment cap and a per-level maximum LSP count bound memory against a
hostile flood of distinct LSP IDs. An LSP ID already present is always updatable,
so a refresh or a purge is never dropped by the cap.
