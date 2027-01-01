# Buffer-First Architecture

**Status:** Implemented (all development should follow this pattern)
**Last Updated:** 2026-01-30

> **See also:** `docs/architecture/core-design.md` for the canonical architecture reference
> covering WireUpdate, RIB storage model, factory pattern, and type consolidation.

## Implementation Progress

| Phase | Status | Description |
|-------|--------|-------------|
| Phase 1 | ✅ Done | Core iterator types (`NLRIIterator`, `AttrIterator`, `ASPathIterator`) |
| Phase 2 | ✅ Done | WireUpdate integration (iterator methods) |
| Phase 3 | ✅ Done | Direct formatting functions (iterator-based AS_PATH / communities / NLRI emission in `text.go`, `text_json.go`, `text_update.go`) |
| Phase 4 | ✅ Done | RIB migration (retired: `Route.AttrIterator` and `Route.ASPathIterator` were deleted with the rest of the engine RIB's dead surface; iteration runs on `WireUpdate`) |
| Phase 5 | ✅ Done | Deprecate parsed types (PathAttributes, RouteUpdate, UpdateInfo) |
| Phase 6 | ✅ Done | RouteJSON, Builder done; PathAttributes removed (retired summary 105; see `plan/learned/DESIGN-HISTORY.md`, "BGP engine: wire encoding and RIB" > Abandoned approaches) |

The buffer-first migration plan was summary 102, retired on 2026-08-01. See
`plan/learned/DESIGN-HISTORY.md`, "BGP engine: wire encoding and RIB": Evolution
for the `Pack()` to `WriteTo(buf, off)` arc, and Abandoned approaches for the
Span type that was introduced and removed during it.

---

## Executive Summary

Ze uses a **buffer-first** architecture where BGP messages are represented as byte buffers with iterators and partial parsers. This eliminates duplication between wire format and parsed representations, enables zero-copy operations, and provides a single source of truth.

**Core principle:** One representation (bytes). Everything else is views/iterators.

---

## Architecture Overview

```
┌─────────────────────────────────────────────────────────────┐
│                      Message Buffer                         │
│  ┌──────────┬───────────┬──────────────┬─────────────────┐  │
│  │  Header  │ Withdrawn │  Attributes  │      NLRI       │  │
│  │ 19 bytes │   (var)   │    (var)     │     (var)       │  │
│  └──────────┴───────────┴──────────────┴─────────────────┘  │
└─────────────────────────────────────────────────────────────┘
                              │
            ┌─────────────────┼─────────────────┐
            ▼                 ▼                 ▼
      ┌───────────┐    ┌───────────┐     ┌───────────┐
      │ AttrIter  │    │ NLRIIter  │     │ASPathIter │
      │ (offset)  │    │ (offset)  │     │ (offset)  │
      └───────────┘    └───────────┘     └───────────┘
            │                 │                 │
            ▼                 ▼                 ▼
      ┌───────────┐    ┌───────────┐     ┌───────────┐
      │  Accessor │    │  Accessor │     │  Accessor │
      │ (no alloc)│    │ (no alloc)│     │ (no alloc)│
      └───────────┘    └───────────┘     └───────────┘
```

---

## Design Principles

### 1. Bytes Are the Source of Truth

- Store wire bytes, not parsed structs
- Parse on demand via iterators
- Never duplicate data in different representations

### 2. Iterators Instead of Slices

```go
// ❌ OLD: Allocates slice
func (u *Update) NLRIs() []nlri.NLRI

// ✅ NEW: Iterator, zero allocation
func (u *Update) NLRIIterator() *NLRIIterator

type NLRIIterator struct {
    data    []byte
    offset  int
    family  Family
    addPath bool
}

func (it *NLRIIterator) Next() (prefix []byte, pathID uint32, ok bool)
```

### 3. Partial Parsers (Stateless Functions)

```go
// Parse only what you need, where you need it
func ParseNLRI(buf []byte, off int, addPath bool) (prefix []byte, pathID uint32, nextOff int, err error)
func ParseASPathSegment(buf []byte, off int) (segType uint8, asns []byte, nextOff int, err error)

// Iterators return []byte views directly - no intermediate Span type
```

### 4. Context-Aware Parsing

Parsing depends on negotiated capabilities (ADD-PATH, ASN4).
Context is passed as parameters, not as a struct:

```go
// ADD-PATH: NLRI includes 4-byte path-id prefix
// ASN4: AS numbers are 4 bytes (not 2)

// Iterators accept context as constructor parameter
func NewNLRIIterator(data []byte, addPath bool) *NLRIIterator
func NewASPathIterator(data []byte, asn4 bool) *ASPathIterator
```

An UPDATE splitter cannot use one ADD-PATH boolean for a mixed-family body.
`Splitter.Split` and `SplitCompliant` accept a synchronous per-family selector:
legacy sections ask for IPv4 unicast, while each parsed MP section asks for its
own AFI/SAFI. The final ordinary writer and parsed relay borrow the destination
encoding context's selector; homogeneous builders supply their fixed mode.
This adds no context copy or registry, no route walk, and no selector call on
the unchanged size-fit path. The splitter does not retain either callback.

<!-- source: internal/component/bgp/message/update_split.go -- Split, SplitCompliant, splitByShape, splitUpdateWithMP -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeOrdinaryUpdateBody -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- fwdSplitParsedUpdate -->

### 5. Direct Formatting (No Intermediate Structs)

```go
// ❌ OLD: Parse to struct, then marshal
attrs := parseAttributes(buf)
json.Marshal(attrs)

// ✅ NEW: Format directly from buffer
func FormatAttributesJSON(buf []byte, asn4 bool, w io.Writer) error {
    iter := NewAttrIterator(buf)
    for typeCode, value, ok := iter.Next(); ok; typeCode, value, ok = iter.Next() {
        switch typeCode {
        case ORIGIN:
            fmt.Fprintf(w, `"origin":%d`, value[0])
        case AS_PATH:
            formatASPathJSON(value, asn4, w)
        // ...
        }
    }
}
```

---

## Component Design

### Message Buffer

The core type wrapping raw BGP message bytes:

```go
// WireUpdate wraps UPDATE message payload (after BGP header)
// Location: internal/component/bgp/wireu/wire_update.go
type WireUpdate struct {
    payload     []byte
    sourceCtxID ContextID      // For zero-copy decisions
    messageID   uint64         // Unique identifier
    sourceID    source.SourceID // Source that sent/created this message
}

// Existing section accessors (return raw bytes)
func (u *WireUpdate) Withdrawn() ([]byte, error)
func (u *WireUpdate) Attrs() (*AttributesWire, error)
func (u *WireUpdate) NLRI() ([]byte, error)

// Iterator accessors (Phase 2 - implemented)
func (u *WireUpdate) WithdrawnIterator(addPath bool) (*nlri.NLRIIterator, error)
func (u *WireUpdate) AttrIterator() (*attribute.AttrIterator, error)
func (u *WireUpdate) NLRIIterator(addPath bool) (*nlri.NLRIIterator, error)
```
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate struct -->

### Attribute Iterator

```go
type AttrIterator struct {
    data   []byte
    offset int
}

func NewAttrIterator(data []byte) AttrIterator  // value return — stack-allocated

// Next returns the next attribute
// Returns (0, 0, nil, false) when exhausted
func (it *AttrIterator) Next() (typeCode uint8, flags uint8, value []byte, ok bool)

// Convenience: find specific attribute
func (it *AttrIterator) Find(typeCode uint8) ([]byte, bool)

// Zero-alloc standalone find — no pointer receiver, no heap escape
func AttrFind(data []byte, code AttributeCode) (hdrStart int, flags AttributeFlags, value []byte, found bool)
```
<!-- source: internal/core/bgp/attribute/ -- AttrIterator -->

### NLRI Iterator

```go
type NLRIIterator struct {
    data    []byte
    offset  int
    addPath bool
}

func NewNLRIIterator(data []byte, addPath bool) *NLRIIterator

// Next returns next NLRI
// prefix is a view into the buffer (not a copy)
// pathID is 0 if addPath is false
// Returns (nil, 0, false) when exhausted
func (it *NLRIIterator) Next() (prefix []byte, pathID uint32, ok bool)
```
<!-- source: internal/core/bgp/nlri/ -- NLRIIterator -->

### AS-PATH Iterator

```go
type ASPathIterator struct {
    data   []byte
    offset int
    asn4   bool
}

func NewASPathIterator(data []byte, asn4 bool) *ASPathIterator

// Next returns next segment
// asns is a view into buffer (raw bytes, 2 or 4 bytes per ASN)
// Returns (0, nil, false) when exhausted
func (it *ASPathIterator) Next() (segType uint8, asns []byte, ok bool)

// Convenience: iterate ASNs within current segment
func (it *ASPathIterator) ASNIterator(asns []byte) *ASNIterator
```
<!-- source: internal/core/bgp/attribute/ -- ASPathIterator -->

### Update Builder (For Creating Messages)

```go
type UpdateBuilder struct {
    buf       []byte
    attrsOff  int
    nlriOff   int
    ctx       BuildContext
}

type BuildContext struct {
    ASN4      bool
    AddPath   bool
    MaxSize   int  // 4096 or 65535
}

func NewUpdateBuilder(ctx BuildContext) *UpdateBuilder

// Attribute writers
func (b *UpdateBuilder) WriteOrigin(origin uint8) error
func (b *UpdateBuilder) WriteASPath(segments []ASPathSegment) error
func (b *UpdateBuilder) WriteNextHop(addr netip.Addr) error
func (b *UpdateBuilder) WriteMED(med uint32) error
func (b *UpdateBuilder) WriteLocalPref(pref uint32) error
func (b *UpdateBuilder) WriteCommunities(comms []uint32) error

// NLRI writers
func (b *UpdateBuilder) WriteNLRI(prefix netip.Prefix, pathID uint32) error
func (b *UpdateBuilder) WriteWithdrawn(prefix netip.Prefix, pathID uint32) error

// Finalize
func (b *UpdateBuilder) Build() ([]byte, error)
func (b *UpdateBuilder) Reset()
```

---

## The Engine Route Value

The engine keeps no RIB. `rib.Route` is the value the reactor's `SendRoutes`
hands to `CommitService`, and it carries parsed fields only:

```go
// internal/component/bgp/rib/route.go
type Route struct {
    nlri       nlri.NLRI
    nextHop    netip.Addr
    attributes []attribute.Attribute
    asPath     *attribute.ASPath

    indexCache []byte  // Route key, derived on the first Index() call
}
```

`rib.Route` holds no wire bytes and no reference count. The wire-cache cluster
and the iterators over it were deleted once every one of their references was
shown to come from this package's own tests. Wire bytes reach the forward path
on the `WireUpdate` instead, and iteration over them is
`attribute.NewAttrIterator(payload)`.
<!-- source: internal/component/bgp/rib/route.go -- Route struct -->

---

## API Layer

### JSON Formatting (Direct from Buffer)

```go
// Format UPDATE event directly to JSON writer
func FormatUpdateEventJSON(u *WireUpdate, addPath bool, w io.Writer) error {
    w.Write([]byte(`{"type":"update"`))

    // Announce section
    w.Write([]byte(`,"announce":{`))
    nlriIter, _ := u.NLRIIterator(addPath)
    first := true
    for prefix, pathID, ok := nlriIter.Next(); ok; prefix, pathID, ok = nlriIter.Next() {
        if !first {
            w.Write([]byte(`,`))
        }
        formatPrefixJSON(prefix, pathID, w)
        first = false
    }
    w.Write([]byte(`}`))

    // Attributes
    w.Write([]byte(`,"attr":{`))
    iter, _ := u.AttrIterator()
    formatAttributesJSON(iter, w)
    w.Write([]byte(`}}`))

    return nil
}
```

### Text Formatting

```go
func FormatUpdateText(u *WireUpdate, addPath bool, w io.Writer) error {
    // "update text as-path [65001 65002] next-hop 192.168.1.1 nlri add 10.0.0.0/24"
    // Format directly from buffer bytes
}
```

---

## Migration Path

### Phase 1: Add Iterators (Non-Breaking)

Add iterator types alongside existing slice-returning methods:

```go
// Keep existing (deprecated)
func (u *Update) NLRIs() []nlri.NLRI

// Add new
func (u *Update) NLRIIterator() *NLRIIterator
```

### Phase 2: Migrate Internal Code

Update internal consumers to use iterators:
- RIB storage
- Route forwarding
- UPDATE building

### Phase 3: Migrate API Layer

Update API formatting to use direct buffer access:
- JSON encoder
- Text encoder

### Phase 4: Remove Parsed Types

Once all consumers migrated:
- Remove `PathAttributes` struct
- Remove `RouteUpdate` struct
- Remove slice-returning methods

---

## What Gets Removed

| Current Type | Replacement |
|--------------|-------------|
| `plugin.PathAttributes` | `AttrIterator` over buffer |
| `plugin.RouteUpdate` | Direct formatting from buffer |
| `[]attribute.Attribute` | `AttrIterator` |
| `[]nlri.NLRI` | `NLRIIterator` |
| `[]uint32` (AS-PATH) | `ASPathIterator` |
| `rr.UpdateInfo` | `WireUpdate` + iterators |
| `plugin.RawMessage` | Simplified to buffer ref |

---

## Benefits

| Benefit | Description |
|---------|-------------|
| **Zero-copy passthrough** | Route reflection = memcpy of buffer |
| **Single source of truth** | No sync between wire/parsed representations |
| **Parse on demand** | Only parse attributes API actually needs |
| **Memory efficient** | No slice allocations for AS-PATH, communities |
| **Consistent** | API and wire code use identical primitives |
| **Simpler code** | One way to do things, not three |

---

## Guidelines for New Code

1. **Never store parsed slices** - Store wire bytes, iterate on demand
2. **Never return slices from iterators** - Return views (subslices) or format directly
3. **Use builders for construction** - `UpdateBuilder` for new messages
4. **Pass context as params** - Context-dependent parsing (addPath bool, asn4 bool)
5. **Format directly to Writer** - No intermediate JSON structs

---

## Why allocations on the UPDATE path cost

Ze processes millions of BGP UPDATEs per second. Each UPDATE touches wire
parsing, attribute extraction, pool dedup, RIB storage, route selection, filter
evaluation, UPDATE building, and the TCP write. Every allocation on that path
adds GC pressure and latency, so the path is built from three interlocking
strategies: the caller owns the buffer, bounded pools replace `make()`, and the
read side stays lazy (raw byte slices plus offset iterators, never parsed
structs). `ai/rules/performance.md` carries the obligations.

## The wire-to-wire buffer path

```
TCP recv → bufMuxStd / bufMuxExt block-backed buffer
    → WireUpdate (lazy, references the pool buffer)
    → attribute extraction (lazy iterators, no copy)
    → attribute tables (each value stored once, with a reference count)
    → RIB entry (NLRI → references to the AS path and the attribute list)
    → route selection (reads the stored values in place, under a mark)
    → outbound building (WriteTo into the destination peerPool buffer)
    → TCP send → return the peerPool buffer
```

### Who owns the buffer at each stage

| Stage | Buffer owner | What happens |
|---|---|---|
| TCP read | `bufMuxStd` (4K) or `bufMuxExt` (64K) | Wire bytes land in a block-backed pool buffer |
| Parsing | Same buffer | `WireUpdate` holds a slice into the pool buffer, no copy |
| Attribute extract | Same buffer | Lazy iterators return sub-slices, no copy |
| Attribute storage | The attribute tables of the plugin | First time: copy into the table. Afterwards: one more reference |
| Forwarding, same context | Same pool buffer | Zero-copy: matching `ContextID` means the wire bytes are reusable |
| Forwarding, different context | Destination `peerPool` | Copy-on-modify: the modified UPDATE is built into the outgoing buffer |
| Overflow | `MixedBufMux` | Byte-budgeted, mixed 4K and 64K blocks |
| Export input of a forwarded announcement | Same pool buffer, then the `ReceivedUpdate` | Zero-copy on the channel and the direct write: every destination item borrows the received attribute section under the item's cache retain. An item entering overflow detaches it into one heap copy that every item of that update shares |
| Export input at the sent callback | `bgp-rib` | Borrowed for the callback. An input equal to the sent non-MP attributes is not copied; a distinct one is copied once into the sent event |
| Transactional replay candidate (`offer`/`renew` -> `commit`) | Caller (`bgp-rib`) | The writer copies the single planned effective UPDATE body out of pooled build/forward buffers and returns it on the bounded `offer`/`renew` RPC reply, retaining only its 32-byte SHA-256 hash and scalar state in the fixed per-Session settlement register (zero candidate bytes retained at the writer). The caller owns the staged bytes until `commit` echoes them back under the enrolled digest and cut |

<!-- source: internal/component/bgp/reactor/session.go -- bufMuxStd, bufMuxExt, getReadBuffer -->
<!-- source: internal/component/bgp/reactor/replay_transition.go -- handleReplayOffer, handleReplayCommit, handleReplayRenew, sessionReplayRegister -->
<!-- source: internal/component/bgp/reactor/forward_prepolicy.go -- newForwardPrePolicy, forwardPrePolicy.own -->
<!-- source: internal/component/bgp/wireu/sent_input.go -- NewPrePolicyInput -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool, peerPoolSize -->
<!-- source: internal/component/bgp/reactor/bufmux.go -- BufMux, MixedBufMux, BufHandle -->

The complete-frame reader transfers its parsed header and existing pooled
buffer handle by value to the selected or incoming reader. It creates no
separate heap wrapper for the frame. The receiving path must dispatch that
frame or return its handle exactly once.
If a received UPDATE callback panics after cache adoption, an exact-buffer
ownership receipt prevents the read owner's deferred cleanup from returning
that slot twice. The original panic still reaches the session task boundary.
Aborting publication closes new cache lookups; existing forward retains keep
the receipt and its adopted variants alive until their final release. Both
standard reads and coalesced flushes use this ownership finalizer.
<!-- source: internal/component/bgp/reactor/session_read.go -- readFrame, receivedFrame, dispatchFrame -->
<!-- source: internal/component/bgp/reactor/recent_cache.go -- abortPublication, getRetained -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- flushCoalesce -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- readOpen, admitFrame -->

### When a copy is deliberate

A copy on the wire path MUST match one of the triggers below. A copy that fits
none of them is a defect until this table names the new trigger.

| Copy trigger | What forces it | Producer |
|---|---|---|
| A private incoming connection observes an OPEN | Its decoded event must wait for selection, while read and write buffers are reused. The private epoch owns at most one actual sent and one actual received body; selection replays only those observations, without another wire write or counter increment | `(*pendingOpenPublication).retain`, `observedOpen.publish` |
| A punted PPP DHCPv6 request enters its session worker | The sole PPP reader reuses its receive buffer before the DHCPv6 worker consumes the request. Eight fixed-value slots per session own bounded payloads; outbound UDP and RA bodies copy into the caller-owned complete PPP frame | `(*controlSocket).dispatchDHCPv6`, `writeIPv6Control` |
| A received L2TP control message carries a hidden AVP | RFC 2661 Section 4.3: the parsers read the revealed value, and a revealed AVP is shorter than its hidden form, so the body is rewritten into one fresh buffer of the body's length. The parsers keep subslices of it after they return, so it is not pooled; the received body is never written. A message with no hidden AVP is not copied | `revealHiddenAVPs` |
| An attribute enters its pool for the first time | The pool owns the canonical copy, and the wire buffer is reused | `(*shard).intern` |
| An injected UPDATE (BMP Route Monitoring) needs an RFC 7606 attribute repair | The body belongs to the caller, so it is never written. An attribute discard copies the attribute section once into a pooled scratch buffer, where `ApplyAttrDiscard` may rewrite it in place, and returns the buffer once the routes are stored. Duplicate attributes (Section 3.g) are stripped into a fresh section and the UPDATE rebuilt around it, as on the session path. A clean UPDATE is never copied | `repairInjectedAttrs` |
| The destination has other capabilities | A `ContextID` mismatch (RFC 6793 ASN4 width) needs a re-encode | `buildFwdBody`, `fwdUpdateForDestination` |
| The destination negotiated ADD-PATH | RFC 7911 Section 2: the source's Path Identifiers are rewritten, into a copy, even when the contexts match | `fwdRegenerateRawPathIDs` |
| A per-destination attribute rewrite | Filter output, AS-path intent and ASN4, AS override, or next hop change the attributes. With no free `peerPool` slot, the `sync.Pool` fallback copies twice | `buildModifiedPayload` |
| Ordinary opaque-attribute treatment changes shared input | RFC 4271 Section 5 drops unknown non-transitive attributes and stamps unknown transitive attributes Partial. Shared bytes copy once into an adopted read buffer; an already-owned materialization compacts in place before dedup | `fwdParseCache.forwardWire`, `forwardOpaquePayload` |
| An announce becomes a withdrawal | LLGR or a destination withhold gate converts all named routes, retaining existing withdrawals as well as announcements. Legacy NLRI and matching-family MP NLRI move into a new payload; incompatible MP families are refused by this builder | `buildWithdrawalPayload` |
| The sender's MP attribute trails | RFC 7606 Section 5.1 makes MP_REACH_NLRI or MP_UNREACH_NLRI the very first path attribute. A received UPDATE that puts it elsewhere is relayed with the attributes moved, into a read-pool buffer on the same-context branch and a fresh attribute section on the re-encode branch. A compliant UPDATE is never copied for this | `buildFwdBody`, `fwdReorderMPFirst`, `fwdMPFirstUpdate` |
| The UPDATE does not fit | RFC 7606 Section 5.1 and the message size (4096, or 65535 with Extended Message) split one UPDATE into several; ordinary policy or next-hop growth is sized again before final writer admission | `SplitWireUpdate`, `fwdSplitParsedUpdate`, `(*Session).writeOrdinaryUpdateBody` |
| A mixed originated UPDATE names its recipient as a next hop | Refusing one announcement must preserve original withdrawals and permitted families. The input can borrow the session's output buffer, so one read-pool copy remains owned until every synchronous partition callback finishes | `(*Session).writeOriginatedPeerOwnUpdate` |
| Ingress PATHS-LIMIT refuses a path | A received UPDATE carries more paths for one prefix than Ze advertised it accepts. The refused NLRIs are removed into one fresh copy, keeping the session's `ContextID`; an UPDATE that refuses nothing is not copied | `(*Session).receiveCeiling` |
| A received UPDATE announces a multicast prefix as a unicast route | RFC 4271 Section 6.3: the prefix is ignored and the rest of the UPDATE is kept. The surviving NLRIs are rebuilt into a fresh body, keeping the session's `ContextID`; an UPDATE with no such prefix is not copied | `(*Session).ignoreMulticastPrefixes` |
| A received route has no next hop Ze can resolve | A route whose only next hop is Link-Local, on no link Ze shares with the peer, is taken out of its UPDATE. The rest of the UPDATE and the refused routes are each rebuilt into a fresh body. An UPDATE that refuses nothing is not copied | `(*Session).refuseOffLinkRoutes`, `splitOffLinkRoutes` |
| Ingress AS4 reconciliation | A 2-octet speaker, or an UPDATE that carries AS4_PATH or AS4_AGGREGATOR, gets one canonical four-octet AS path | `(*Session).collapseASPathFamily` |
| An external plugin reads the UPDATE | The plugin needs JSON text, not wire bytes | `appendParsedUpdateJSONDirect` |
| A forwarding receipt enters an asynchronous route-server worker | The worker outlives structured dispatch and must own the skipped-destination list independently of the publisher | `routeServer.dispatchStructured` |
| A selected revision leaves received bgp-rib storage | The winner's native route, attributes and label values must outlive its references to the attribute tables for ordinary output or monitoring subscribers. Capture owns the revision once and shares its immutable attribute bytes with best-change publication. Label comparison uses owned content because the position of a released label stack can be reused; reconstruction uses the winner's already resolved values. An unchanged route copies nothing; a changed source receipt, admission epoch or stale treatment owns a new revision even when monitoring best-path identity stays equal | `prepareAdvertise`, `recoveryCandidateWithLabels`, `recoveryCandidate`, `storedAttributes` |
| A domain event batch does not fit an RPC frame | The SDK takes one contiguous JSON string per event. Oversized best-change and redistribution arrays reuse their encoded entries inside independently framed payloads; validation rows are encoded once into owning chunks. `textbuf.Buffer.String` transfers each backing allocation because engine delivery may retain the string past its ACK; borrowing and resetting that storage would corrupt queued events | `sdkEventBus.Emit`, `AdjRIBInManager.emitValidationEvent` |
| A recovery election writes several keys of one received UPDATE | Each owed key is staged as its own UPDATE; adjacent announcements of one source message with identical attributes are packed into one body, a fresh copy, so the staged items keep their buffers until the admission releases them | `recoveryBucketMerge` |
| An owner withdrawal is owed to recovery | Twice. The writer stages the NLRI in its pooled staging storage, because a body that lost a path is copied over the session write buffer before the owe applies, and the owed path's bytes would then read as the emitted one. The owed record then copies them again, because it outlives the write and the pooled writer reuses that storage | `(*adjOutWrite).stageOwe`, `(*adjRIBOut).owe` |
| An original export input outlives its producer's backing | RFC 2918 Section 4: a refresh re-advertises "based on its outbound route filtering policy", so the route's input to that policy is kept beside what was sent. The originate gate's input lives in the session write buffer, which a filter's nested write and the writer itself reuse before the sent callback, so it is copied once before the filter runs. A forwarded input borrows the received section, which is immutable and pinned by the item's cache retain; only an item entering overflow, where the safety valve can recycle that buffer, detaches it, into one copy shared by every item of the update. At the sent callback an input equal to the sent non-MP attributes is not copied, and a distinct one is copied once. Overflow keeps its own copies of the final bodies. A refresh of a received route hands the input back to the stored relay as routes of wire octets: every route of the request borrows the one input block and next hop, the NLRI payloads are written once into one allocation, and the relay rebuilds the UPDATE in its pooled reconstruction buffer as it does for any stored route. This is the refresh path, bounded by the routes one request restates, never the live forward | `(*Session).capturePrePolicy`, `(*ReceivedUpdate).ownedPrePolicy`, `wireu.NewPrePolicyInput`, `replayStoredRoutes` |
| A malformed BGP frame or panic-unwind frame enters the bad-packet ring | Cold error/panic paths only: `badpacket.Record` copies up to `badpacket.MaxPayloadBytes` (4096 bytes) synchronously on BGP RFC 7606 actions and header/length parse errors across both standard (`readFrame`) and coalesced (`readAndProcessCoalesced`) read paths, and `finishReadBuffer` calls `capturePanicFrame` (`badpacket.CopyBounded`) during a panic unwind ONLY when `!*kept` (proving the buffer was not transferred or `memguard.Poison`ed) before `returnReadBuffer` recycles the slot. Happy paths copy and allocate nothing | `badpacket.Record`, `(*Session).recordBadUpdate`, `(*Session).finishReadBuffer`, `(*Session).capturePanicFrame` |
| A transactional refresh transition stages one effective candidate (`offer`/`renew`) | The writer must return one bounded effective UPDATE body to the calling RIB without retaining retryable wire bytes in the fixed per-Session settlement register, while pooled build and forward-pool buffers are recycled before the RPC returns. The candidate is copied once out of pooled storage into the `ReplayResult.Candidate` slice; the writer keeps only its 32-byte SHA-256 hash and scalar fence | `(*replayForwardPlan).capture`, `(*reactorAPIAdapter).evaluateOriginatedUpdatePlan`, `shapeOriginatedReplayBody` |

<!-- source: internal/component/bgp/attrtable/values.go -- Values.Store -->
<!-- source: internal/core/badpacket/badpacket.go -- Record, CopyBounded, MaxPayloadBytes -->
<!-- source: internal/component/bgp/reactor/session_read.go -- finishReadBuffer, capturePanicFrame, readFrame -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- readAndProcessCoalesced, flushCoalesce -->
<!-- source: internal/component/bgp/reactor/session_validation.go -- recordBadUpdate, applyRFC7606 -->
<!-- source: internal/component/l2tp/hidden.go -- revealHiddenAVPs -->
<!-- source: internal/component/bgp/reactor/session_open_publication.go -- pendingOpenPublication.retain, observedOpen.publish -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- buildFwdBody, fwdUpdateForDestination, fwdSplitParsedUpdate -->
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- fwdRegenerateRawPathIDs -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- buildModifiedPayload, buildWithdrawalPayload -->
<!-- source: internal/component/bgp/wireu/split.go -- SplitWireUpdate -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeOrdinaryUpdateBody -->
<!-- source: internal/component/bgp/reactor/session_aigp.go -- writeOriginatedPeerOwnUpdate -->
<!-- source: internal/component/bgp/reactor/session_read.go -- Session.collapseASPathFamily -->
<!-- source: internal/component/bgp/reactor/session_multicast_prefix.go -- Session.ignoreMulticastPrefixes -->
<!-- source: internal/component/bgp/reactor/session_paths_limit_recv.go -- Session.receiveCeiling -->
<!-- source: internal/component/bgp/format/text_update.go -- appendParsedUpdateJSONDirect -->
<!-- source: internal/component/bgp/plugins/rs/server.go -- routeServer.dispatchStructured -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- storedAttributes -->
<!-- source: internal/component/bgp/plugins/rib/rib_advertise_capture.go -- prepareAdvertise -->
<!-- source: internal/component/bgp/plugins/rib/rib_recovery.go -- recoveryCandidate, recoveryCandidateWithLabels -->
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut.owe -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- stageOwe -->
<!-- source: internal/component/bgp/reactor/forward_bucket.go -- recoveryBucketMerge -->
<!-- source: internal/component/bgp/reactor/sent_prepolicy.go -- capturePrePolicy -->
<!-- source: internal/component/bgp/reactor/received_update.go -- ownedPrePolicy -->
<!-- source: internal/component/bgp/plugins/rib/rib_event_sdk.go -- sdkEventBus.Emit, sdkEventChunkEnd -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_eligibility.go -- emitValidationEvent -->

## Choosing a pool

Take the first row that describes what you store. Do not write a new pool while
one of these fits.

| You store | Use | Where | What it gives you |
|---|---|---|---|
| Text you build | `textbuf` | `internal/core/textbuf` | Pooled string building with no allocation |
| Bytes that goroutines hold for a short time, such as one frame | `bufpool.Pool` | `internal/core/bufpool` | One buffer size, safe for concurrent use, no limit. The garbage collector can empty it |
| Records that many owners hold for a long time, such as one history for each session | `blockpool.Pool[Slot]` | `internal/core/blockpool` | Any Go type, strings and pointers included. A limit, memory taken by block when it is needed, and a panic on a double return. The owner holds the lock |
| BGP read, build and forward buffers | `BufMux`, `MixedBufMux` | `internal/component/bgp/reactor/bufmux.go` | Raw bytes by block, a byte budget that pools share, a wake-up for waiting readers, and idle blocks given back. Private to the reactor |
| The buffers one goroutine fills in sequence | A ring over one backing array, like `peerPool` | `internal/component/bgp/reactor/forward_pool.go` | No lock and no shared state |
| Equal BGP attribute values, stored once | `attrtable.Values`, `Paths`, `Lists` | `internal/component/bgp/attrtable` | One stored value for all its users, with a reference count and a delayed free ([pool-architecture.md](pool-architecture.md), "Design decisions") |

**A pool of bytes can not hold a value that has a pointer in it.** A string, a
slice, a map, an interface and a `time.Time` all have one. The garbage collector
does not see a pointer that is stored in a `[]byte`, so it can free the text that
is still in use. That is why `blockpool` is typed and `BufMux` is not used for
records.

A new pool type is right when no row fits and a measurement shows the need. Add
its row here in the same change, and name this section in the package's
`// Design:` line.
<!-- source: internal/core/blockpool/blockpool.go -- Pool, New, Get, Put -->
<!-- source: internal/core/bufpool/bufpool.go -- Pool -->
<!-- source: internal/component/bgp/reactor/bufmux.go -- BufMux, MixedBufMux -->

## The pools Ze runs

| Pool | Location | Shape | Purpose |
|---|---|---|---|
| `bufMuxStd` | `internal/component/bgp/reactor/session.go` | Block-backed multiplexer, `message.MaxMsgLen` (4096) buffers | Reads without a local Extended Message advertisement; standard-sized UPDATE building and rewrite scratch |
| `bufMuxExt` | `internal/component/bgp/reactor/session.go` | Block-backed multiplexer, `message.ExtMsgLen` (65535) buffers | Reads after a local Extended Message advertisement; outgoing rewrite scratch exceeding the standard body bound |
| `peerPool` | `internal/component/bgp/reactor/forward_pool.go` | Ring of `peerPoolSize` (64) slots over one contiguous backing array | Per-peer outgoing buffers for copy-on-modify forwarding |
| `MixedBufMux` | `internal/component/bgp/reactor/bufmux.go` | Byte-budgeted, mixed 4K and 64K blocks | Forward overflow when a peer pool is exhausted |
| `modBufPool` | `internal/component/bgp/reactor/forward_build.go` | `sync.Pool` of 4096-byte buffers | Progressive-build scratch when no peer-pool slot is free |
| Attribute tables | `internal/component/bgp/plugins/rib/pool/attributes.go`, `internal/component/bgp/plugins/adj_rib_in/compact_shared.go` | `attrtable` tables in chunks that never move: 11 in `bgp-rib`, 2 in `bgp-adj-rib-in` | Attributes that routes share |
| L2TP monitoring rings | `internal/component/l2tp/observer.go` | `blockpool.Pool` of events for each session and of samples for each login | Session history and echo quality |
| `textbuf` pool | `internal/core/textbuf/textbuf.go`, `parse.go` | `sync.Pool` reached through `Get()` and `Release()`; stack `Buffer` also takes ownership via `Adopt()` | String building, zero-allocation ownership transfer (`Adopt`), and positional counted wire parsing (`parse.go`) |

The `bufMuxStd` and `bufMuxExt` names are the two read multiplexers
`Session.getReadBuffer` and `getReadBuf` select between; there is no
`readBufPool4K`, `readBufPool64K`, or `buildBufPool` in the tree.
<!-- source: internal/component/bgp/reactor/session_aigp.go -- writeUpdateWithoutAIGP -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody -->
<!-- source: internal/core/textbuf/textbuf.go -- Buffer, Adopt, Get, Release -->
<!-- source: internal/core/textbuf/parse.go -- Word4, ReadUint, ReadCountedBytes -->

### Pool shape follows goroutine shape

| Goroutine pattern | Pool strategy | Example |
|---|---|---|
| Single goroutine, sequential processing | Ring over a contiguous backing array, index stack | `peerPool`: one reactor loop builds one modified payload at a time per destination |
| Multiple goroutines, concurrent access | Block-backed multiplexer or `sync.Pool` | `bufMuxStd`: many peers read at once |

Every buffer in one pool is the same maximum size. Variable-sized allocation
defeats the block accounting that lets a block be released whole.

## Key wire abstractions

| Type | Location | Purpose | Lifecycle |
|---|---|---|---|
| `WireUpdate` | `internal/component/bgp/wireu/wire_update.go` | Lazy-parsed UPDATE message, with `sync.Once`-guarded section, attribute and shape caches | Lives as long as the pool buffer its payload references |
| `EncodingContext` | `internal/core/bgp/context/context.go` | Negotiated capabilities for one peer and one direction; derives the per-family ADD-PATH and paths-limit maps | Created once per peer per direction at session establishment |
| `ContextID` | `internal/core/bgp/context/registry.go` | `uint16` naming a distinct encoding context | Same ID means same encoding, so wire bytes forward unchanged |
| `BufHandle` | `internal/component/bgp/reactor/bufmux.go` | `{ID, idx, Buf}`: the block, the slot inside it, and the buffer slice | Zero `Buf` means the pool was exhausted; the caller returns it exactly once |
| `BufWriter` | `internal/core/bgp/wire/writer.go` | `WriteTo(buf []byte, off int) int` | Implemented by every wire-encodable type |
| `CheckedBufWriter` | `internal/core/bgp/wire/writer.go` | `BufWriter` plus `CheckedWriteTo(buf, off) (int, error)` and `Len() int` | Implemented where capacity is validated or a length is needed before the write |

`Len()` is on `CheckedBufWriter`, not on `BufWriter`.

Context-dependent encoding adds a second method, carried by the `Attribute`
interface in `internal/core/bgp/attribute/attribute.go`:

```go
WriteToWithContext(buf []byte, off int, srcCtx, dstCtx *bgpctx.EncodingContext) int
```

## Encoding patterns

**Get, write, put.** Take a buffer from the pool, write with
`WriteTo(buf, off) int`, return it to the pool.

**Skip and backfill.** For a message with variable-length sections and a
fixed-position length field: write the fixed bytes, skip the length field and
save its offset (`lengthPos := off; off += 2`), write the payload forward at the
advancing offset, then backfill the length at the saved position. This avoids
the `Len()`-then-`WriteTo()` double traversal. `reactor_wire.go` holds the
canonical implementation.

### Where the buffer comes from

```
Is this on a per-UPDATE / per-route / per-NLRI path?
├── YES: Does the caller already have a buffer in scope?
│   ├── YES: Add buf/off parameters, write into it (WriteTo pattern)
│   └── NO: Is there a pool for this goroutine shape?
│       ├── YES: Get from pool, use, put back
│       └── NO: Can the buffer be a struct field reused across calls?
│           ├── YES: Store it on the struct, reset between uses
│           └── NO: Create a sync.Pool for this use case
└── NO (startup, config, CLI, one-shot):
    ├── One-shot allocation → make() is fine
    ├── String building / counted wire parsing → textbuf.Buffer (stack, 128B inline; Adopt + parse.go)
    └── fmt.Sprintf → acceptable on cold paths
```

## Caller-owned buffers

The most common allocation mistake is a callee allocating a buffer the caller
could have passed down. The caller knows the loop count, the bounded maximum
size, and when the buffer can be released; the callee knows none of the three.

```go
// BAD: allocates N times inside the loop
for _, attr := range attributes {
    packed := attr.Pack()         // make([]byte, attr.Len()) inside
    copy(buf[off:], packed)
    off += len(packed)
}

// GOOD: zero allocations
for _, attr := range attributes {
    off += attr.WriteTo(buf, off) // writes directly into the caller's buffer
}
```

```go
// BAD: buildPayload allocates its own scratch buffer
func buildPayload(attrs []Attribute) []byte {
    buf := make([]byte, totalLen(attrs))   // ALLOCATION
    off := 0
    for _, a := range attrs {
        off += a.WriteTo(buf, off)
    }
    return buf
}

// GOOD: the caller passes its buffer
func writePayload(buf []byte, off int, attrs []Attribute) int {
    start := off
    for _, a := range attrs {
        off += a.WriteTo(buf, off)
    }
    return off - start
}
```

When the caller cannot supply a buffer, because the function has many call
sites or the scratch size varies, use a `sync.Pool` seeded with the
common-case size. A caller needing more grows the slice with `append`, and the
grown slice returns to the pool for later reuse.

```go
var scratchPool = sync.Pool{
    New: func() any { return make([]byte, 0, 4096) },
}

func process(data []byte) Result {
    scratch := scratchPool.Get().([]byte)[:0]
    defer scratchPool.Put(scratch)

    scratch = append(scratch, data...)
    return buildResult(scratch)
}
```

| Situation | Use |
|---|---|
| The caller has a buffer in scope | Pass it as a parameter |
| The function has one or two call sites | Add a buf parameter to those callers |
| The function has many call sites and the scratch is internal | `sync.Pool` |
| The buffer is needed across goroutines | `sync.Pool` (goroutine-safe) |
| Single goroutine, sequential processing | Ring buffer or struct field |

## Common allocation mistakes

| Mistake | Why it is wrong | Fix |
|---|---|---|
| `make([]byte, n)` in a per-UPDATE function | Allocates on every UPDATE | Get from a pool, or write into the caller's buffer |
| `func Encode() []byte` returning allocated bytes | The caller must copy into its own buffer | `WriteTo(buf, off) int` |
| `fmt.Sprintf` in reactor, wire, or attribute code | Two or more allocations per call | `textbuf.Buffer` or a `textbuf.String*` helper |
| `addr.String()` in a loop | Allocates per iteration | `textbuf.Addr(buf[:0], addr)` into a stack buffer |
| Holding a `WireUpdate` past the return of its pool buffer | The payload is a slice into that buffer | Copy what is needed before returning the buffer |
| Building `[]string` then `strings.Join` in a loop | N+1 allocations | One `textbuf.Buffer` outside the loop |
| `string(bytes)` for a comparison in a filter | Allocates the string | Compare bytes, or compare a typed value |
| `map[string]V` keyed by a value from a known set | String keys hash over bytes and the GC scans their pointers | `map[uint16]V` or `map[TypedEnum]V`, parsing at the boundary |
| `BufHandle{Buf: make(...)}` | Corrupts pool tracking: the `ID` names no block | Only use pool-issued handles |

## Related Documentation

- `docs/architecture/encoding-context.md` - Context-dependent encoding
- `docs/architecture/update-building.md` - Wire format construction
- `docs/architecture/rib-transition.md` - RIB ownership model
- `plan/spec-buffer-first-migration.md` - Implementation spec

---

**Last Updated:** 2026-01-30
