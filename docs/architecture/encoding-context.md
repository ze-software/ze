# Encoding Context System

## TL;DR (Read This First)

| Concept | Description |
|---------|-------------|
| **Purpose** | Capability-dependent encoding, zero-copy when contexts match |
| **Key Types** | `EncodingContext`, `NegotiatedCapabilities`, `ContextID` (uint16) |
| **Key Functions** | `FromNegotiatedRecv/Send()`, `Registry.Register()`, `nc.Has()`, `nc.Families()` |
| **Zero-Copy Rule** | If `sourceCtxID == destCtxID`, forward the received wire bytes unchanged |
| **Files** | `internal/core/bgp/context/`, `internal/component/bgp/reactor/peer.go`, `internal/component/bgp/wireu/wire_update.go` |

**When to read full doc:** Route forwarding, peer session, encoding mismatches, new capabilities.

---

## Overview

The encoding context system enables capability-dependent message encoding and
zero-copy route forwarding. It consists of four layers:

1. **NegotiatedCapabilities** - Tracks "what was negotiated" (which families)
2. **EncodingContext** - Tracks "how to encode" (ASN4, ADD-PATH, ExtNH per family)
3. **ContextRegistry** - Deduplicates contexts, assigns compact IDs
4. **Route Wire Cache** - Stores original wire bytes for zero-copy forwarding

**Separation of Concerns:** NegotiatedCapabilities answers "is this family enabled?"
while EncodingContext answers "how do we encode for this peer?"

## Package Structure

```
internal/core/bgp/context/
├── context.go      # EncodingContext struct, Hash(), ToPackContext()
├── registry.go     # ContextRegistry, ContextID, global Registry
└── negotiated.go   # FromNegotiatedRecv/Send() helpers

internal/component/bgp/reactor/
└── negotiated.go   # NegotiatedCapabilities struct
```
<!-- source: internal/core/bgp/context/context.go -- EncodingContext struct -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID, ContextRegistry -->
<!-- source: internal/component/bgp/reactor/negotiated.go -- NegotiatedCapabilities struct -->

## Family Type

All AFI/SAFI types are consolidated in `family.Family`. Other packages use type aliases:

```go
// internal/core/bgp/nlri/nlri.go - canonical definition
type Family struct { AFI AFI; SAFI SAFI }

// internal/core/bgp/capability/capability.go - alias for backward compat
type Family = family.Family

// internal/core/bgp/context/context.go - alias
type Family = family.Family
```

## NegotiatedCapabilities

Tracks "what was negotiated" - which families are enabled. Lives in `internal/component/bgp/reactor/`.

```go
type NegotiatedCapabilities struct {
    families             map[family.Family]bool  // private, O(1) lookup
    ExtendedMessage      bool                  // RFC 8654: peer permits extended sends
    EnhancedRouteRefresh bool                  // RFC 7313
}
```

### Key Methods

```go
// Has returns whether the family was negotiated
func (nc *NegotiatedCapabilities) Has(f family.Family) bool

// Families returns all negotiated families in deterministic order (sorted by AFI, SAFI)
// Used for EOR sending where order should be reproducible for testing
func (nc *NegotiatedCapabilities) Families() []family.Family
```

### Usage

```go
nc := p.negotiated.Load()
if nc.Has(family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}) {
    // family is negotiated, send routes
}

// Send EOR for all families in deterministic order
for _, family := range nc.Families() {
    p.SendUpdate(message.BuildEOR(family))
}
```

## EncodingContext

Captures all capability flags that affect wire encoding. Lives in `internal/core/bgp/context/`.
References sub-components from `capability.Negotiated` for zero duplication.

```go
type EncodingContext struct {
    // References to sub-components (no copy)
    identity  *capability.PeerIdentity
    encoding  *capability.EncodingCaps

    // Direction-specific derived data
    direction Direction
    addPath   map[family.Family]bool  // Derived from encoding.AddPathMode + direction
}

// EncodingCaps in internal/core/bgp/capability/encoding.go
type EncodingCaps struct {
    ASN4            bool                      // RFC 6793: 4-byte ASN support
    ExtendedMessageRecv bool                  // RFC 8654: local advertisement
    ExtendedMessageSend bool                  // RFC 8654: peer advertisement
    Families        []Family                  // Negotiated address families
    AddPathMode     map[Family]AddPathMode    // RFC 7911: per-family ADD-PATH mode
    ExtendedNextHop map[Family]AFI            // RFC 8950: next-hop AFI per family
}
```
<!-- source: internal/core/bgp/context/context.go -- EncodingContext struct -->
<!-- source: internal/core/bgp/capability/encoding.go -- EncodingCaps struct -->

**ExtendedMessage:** Receive permission comes from the local advertisement;
send permission comes from the peer advertisement. `EncodingContext.ExtendedMessage`
selects the field for its direction. `computeHash` includes only that direction's
permission, not the opposite direction's field.
<!-- source: internal/core/bgp/context/context.go -- ExtendedMessage, computeHash -->

**ExtendedNextHop:** Stores the next-hop AFI (not just bool). For example,
`ExtendedNextHop[IPv4Unicast] = AFIIPv6` means IPv4 unicast can use IPv6 next-hop.

### Key Methods

- `ASN4() bool` - Returns true if 4-byte ASN negotiated
- `ExtendedMessage() bool` - Returns extended-message permission for this direction
- `MaxMessageSize() int` - Returns 65535 if extended, 4096 otherwise
- `AddPath(family) bool` - Returns true if ADD-PATH enabled for family in this direction
- `LocalASN() uint32` - Returns local AS number
- `PeerASN() uint32` - Returns peer AS number
- `IsIBGP() bool` - Returns true if iBGP session
- `ToPackContext(family) *nlri.PackContext` - Convert to NLRI pack context
- `Hash() uint64` - FNV-64 hash for deduplication

## ContextRegistry

Thread-safe registry that deduplicates contexts and assigns compact IDs:

```go
type ContextID uint16  // Compact ID for fast comparison

type ContextRegistry struct {
    contexts map[ContextID]*EncodingContext
    byHash   map[uint64]ContextID
    nextID   ContextID
}

var Registry = NewRegistry()  // Global instance
```
<!-- source: internal/core/bgp/context/registry.go -- ContextRegistry, Register, Get -->

### Usage Pattern

```go
// At session establishment
ctx := context.FromNegotiatedRecv(negotiated, localAS)
ctxID := context.Registry.Register(ctx)

// For route forwarding (fast path)
if attrs.SourceContext() == destCtxID {
    return attrs.Packed()  // Zero-copy
}

// Slow path: re-encode
destCtx := context.Registry.Get(destCtxID)
```

## WireUpdate: Zero-Copy Receive Path

When UPDATE messages are received, the session creates a `WireUpdate` for zero-copy
from read to API notification. The buffer is returned to pool after processing.

### Buffer Pools

Two size-appropriate pools handle standard (4K) and extended (64K) messages:

```go
// internal/component/bgp/reactor/session.go
var readBufPool4K = sync.Pool{
    New: func() any { return make([]byte, message.MaxMsgLen) },  // 4096
}
var readBufPool64K = sync.Pool{
    New: func() any { return make([]byte, message.ExtMsgLen) }, // 65535
}

// returnReadBuffer returns buffer to appropriate pool (exported for cache)
func returnReadBuffer(buf []byte)
```

### Session Flow (Zero-Copy with Ownership Transfer)

```go
// In readAndProcessMessage():

// 1. Get buffer from appropriate pool (4K before OPEN, 64K after Extended Message)
buf := s.getReadBuffer()

// 2. Read message into buffer
conn.Read(buf[:HeaderLen])
conn.Read(buf[HeaderLen:msgLen])

// 3. Process message - callback returns kept=true if it took buffer ownership
err, kept := s.processMessage(&hdr, buf[HeaderLen:msgLen], buf)

// 4. Return buffer to pool only if callback didn't keep it
if !kept {
    s.returnReadBuffer(buf)
}

// In processMessage():
// 5. For UPDATE: create WireUpdate, notify callback with buf
wireUpdate := api.NewWireUpdate(body, ctxID)
kept = s.onMessageReceived(addr, TypeUPDATE, body, wireUpdate, ctxID, "received", buf)
s.handleUpdate(wireUpdate)
return err, kept
```

**Key principle:** Zero-copy ownership transfer. Cache takes buffer ownership for received UPDATEs;
buffer returned to pool when cache entry is evicted or deleted.

### WireUpdate Structure

```go
// internal/component/bgp/wireu/wire_update.go
type WireUpdate struct {
    payload     []byte               // UPDATE body bytes (owned, not copied)
    sourceCtxID bgpctx.ContextID     // Encoding context for zero-copy decisions
    messageID   uint64               // Unique ID for forward-by-id
    sourceID    source.SourceID      // Source that sent/created this message
}

// Derived accessors (all zero-copy slices into payload)
// Return (nil, nil) for valid empty, (nil, error) for malformed
func (u *WireUpdate) Withdrawn() ([]byte, error)           // RFC 4271 withdrawn routes
func (u *WireUpdate) Attrs() (*AttributesWire, error)      // Lazy-parsed attributes
func (u *WireUpdate) NLRI() ([]byte, error)                // RFC 4271 NLRI
func (u *WireUpdate) MPReach() (MPReachWire, error)        // RFC 4760 MP_REACH_NLRI
func (u *WireUpdate) MPUnreach() (MPUnreachWire, error)    // RFC 4760 MP_UNREACH_NLRI
```
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate struct and accessors -->

### Context Propagation

The session's `recvCtxID` is set by Peer after capability negotiation:

```go
// internal/component/bgp/reactor/peer.go - setEncodingContexts()
p.recvCtxID = bgpctx.Registry.Register(recvCtx)
p.session.setRecvCtxID(p.recvCtxID)  // Propagate to session
```
<!-- source: internal/component/bgp/reactor/peer.go -- setEncodingContexts -->

This ensures WireUpdate carries the correct context for forwarding decisions.
Receive storage grows to 64K only after our local OPEN advertises capability 6.
A peer-only advertisement grants send permission, not a larger receive buffer.
<!-- source: internal/component/bgp/reactor/session.go -- getReadBuffer -->

### RawMessage Integration

```go
// internal/component/plugin/types.go (RawMessage)
type RawMessage struct {
    Type       message.MessageType
    RawBytes   []byte              // Zero-copy reference to WireUpdate.Payload()
    WireUpdate *WireUpdate         // Non-nil for UPDATE messages
    AttrsWire  *AttributesWire     // Derived from WireUpdate.Attrs()
    // ...
}
```
<!-- source: internal/component/plugin/types.go -- RawMessage struct -->

### Zero-Copy Flow (Ownership Transfer)

```
┌─────────────────────────────────────────────────────────────────┐
│                    RECEIVE PATH (Zero-Copy)                      │
│                                                                 │
│  buf := s.getReadBuffer()  ← Get from appropriate pool (4K/64K) │
│         ↓                                                       │
│  conn.Read(buf)            ← Read directly into pool buffer     │
│         ↓                                                       │
│  processMessage(buf)       ← Callback + handler                 │
│         ↓                                                       │
│  For UPDATE: WireUpdate(slice) → callback(wireUpdate, buf)      │
│         ↓                                                       │
│  receiver.OnMessageReceived() ← Callback FIRST (buf valid)      │
│         ↓                                                       │
│  Cache.Add(buf)?  ─── YES ──→ Cache takes buf ownership         │
│         │                     kept=true, buf NOT returned       │
│         NO                              ↓                       │
│         ↓                     Take() transfers ownership        │
│  kept=false                             ↓                       │
│         ↓                     caller.Release() → pool           │
│  s.returnReadBuffer(buf)                                        │
└─────────────────────────────────────────────────────────────────┘
```

**Cache contract:**
- Callback executes BEFORE caching (buffer always valid during callback)
- Cache takes ownership via `Add()`, no copy
- `Take(id)` removes entry and transfers ownership to caller
- Caller MUST call `ReceivedUpdate.Release()` to return buffer to pool
- `Contains(id)` checks existence without taking ownership

## Where the Wire Bytes Live

The received wire bytes live on the `WireUpdate`, never on a route struct:

```go
type WireUpdate struct {
    payload     []byte     // UPDATE body (after the BGP header)
    sourceCtxID ContextID  // The context that produced those bytes
    // ...
}
```
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate, SourceCtxID -->

`rib.Route` carries no wire cache. It holds NLRI, next hop, attributes and
AS-PATH, and it is built through one constructor:

```go
NewRouteWithASPath(nlri, nextHop, attrs, asPath)  // asPath may be nil
```
<!-- source: internal/component/bgp/rib/route.go -- Route, NewRouteWithASPath -->

### Zero-Copy Forwarding

`forwardUpdateCore` compares contexts once per destination and caches each built
body under its `(destCtxID, wire, extended)` key, so every destination on the
same ContextID reuses one build:

```go
srcCtx := bgpctx.Registry.Get(update.WireUpdate.SourceCtxID())
// ... one entry per (destCtxID, wire, extended) for the whole fan-out
```
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateCore -->

`AttributesWire.PackFor` applies the same rule to one attribute block: it returns
the packed bytes unchanged when `sourceCtxID == destCtxID`, and re-encodes with
the destination context otherwise.
<!-- source: internal/core/bgp/attribute/wire.go -- AttributesWire.PackFor -->

## Peer Integration

Each Peer holds negotiated capabilities and encoding contexts:

```go
type Peer struct {
    // What was negotiated (which families enabled)
    negotiated atomic.Pointer[NegotiatedCapabilities]

    // How to encode/decode (capabilities that affect wire format)
    recvCtx   *EncodingContext  // For parsing routes FROM peer
    recvCtxID ContextID
    sendCtx   *EncodingContext  // For encoding routes TO peer
    sendCtxID ContextID
}
```
<!-- source: internal/component/bgp/reactor/peer.go -- Peer struct, negotiated/recvCtx/sendCtx fields -->

Created at session establishment:
- `NewNegotiatedCapabilities(neg)` - Which families are enabled
- `FromNegotiatedRecv(neg)` - How peer sends to us (their send capabilities)
- `FromNegotiatedSend(neg)` - How we send to peer (their receive capabilities)

`Session.setSendCtxID` publishes the session and observed-writer context under
`Session.writeMu` alone. Writers retain `writeMu` through transport completion
and their semantic callback, so the publication waits for them.
`Peer.setEncodingContexts` releases `Peer.mu` before publication, so a writer
callback can acquire it without a lock inversion.
<!-- source: internal/component/bgp/reactor/session.go -- setSendCtxID -->
<!-- source: internal/component/bgp/reactor/peer.go -- setEncodingContexts -->

### Usage Pattern

```go
// Check if family is negotiated
nc := p.negotiated.Load()
if !nc.Has(family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIUnicast}) {
    return // family not negotiated, skip
}

// Get encoding context for building UPDATE
ctx := p.packContext(family)  // uses sendCtx internally
ub := message.NewUpdateBuilder(localAS, isIBGP, ctx)
```

## Performance Characteristics

### Memory

| Component | Size |
|-----------|------|
| Per Peer | +20 bytes (2 pointers + 2 IDs) |
| Per WireUpdate | +2 bytes for the ContextID, beside the payload it already holds |
| Registry | ~100 bytes per unique context |

### CPU

| Operation | Cost |
|-----------|------|
| Context compatibility check | O(1) - uint16 compare |
| Zero-copy forward | O(1) - slice reference |
| Re-encode | O(n) - n = attribute count |

### Route Reflection Optimization

With same-capability clients, route reflection is O(1):
- Compare context IDs (uint16)
- Reuse the body already built for that ContextID
- No re-encoding needed

## Context-Dependent Encoding

### WireWriter Interface

All wire types (Message, Attribute, NLRI) implement a common interface:

```go
// internal/core/bgp/context/context.go
// Note: In context package (not wire) due to import cycle: wire→context→nlri→wire
type WireWriter interface {
    // Len returns wire size in bytes. Pass nil for context-independent types.
    Len(ctx *EncodingContext) int

    // WriteTo writes to buf at offset, returns bytes written.
    // Caller guarantees capacity. Pass nil for context-independent types.
    WriteTo(buf []byte, off int, ctx *EncodingContext) int
}
```

Message and Attribute interfaces embed WireWriter:

```go
// internal/component/bgp/message/message.go
type Message interface {
    context.WireWriter
    Type() MessageType
}

// internal/core/bgp/attribute/attribute.go
type Attribute interface {
    context.WireWriter
    Code() AttributeCode
    Flags() AttributeFlags
}
```

### ASN4 (RFC 6793)

AS_PATH and AGGREGATOR encode differently based on ASN4:
- ASN4=true: 4-byte AS numbers
- ASN4=false: 2-byte AS numbers, use AS_TRANS for >65535

```go
func (p *ASPath) Len(ctx *EncodingContext) int {
    if ctx == nil || ctx.ASN4() {
        return p.len4byte()
    }
    return p.len2byte()
}

func (p *ASPath) WriteTo(buf []byte, off int, ctx *EncodingContext) int {
    if ctx == nil || ctx.ASN4() {
        return p.writeTo4byte(buf, off)
    }
    return p.writeTo2byte(buf, off)
}
```

#### The receive-side ASN4 relabel

A context relabel is normally an egress step. There is one on the RECEIVE
path, and it exists because a received payload and the session that read
it can disagree about width.

`Session.collapseASPathFamily`
(`internal/component/bgp/reactor/session_read.go`) reconciles the AS-path
family of every received UPDATE to four-octet truth (RFC 6793 Sections
4.1 and 4.2.3). The reconciled bytes are four-octet while the session's
`recvCtxID` still describes the wire that session reads, so the rewritten
payload is carried by a `WireUpdate` labeled with
`fwdContextIDWithASN4(recvCtxID, true)`
(`internal/component/bgp/reactor/forward_context.go`). That helper copies
the source encoding, flips ASN4, and preserves the ADD-PATH map, the
family list and the extended-next-hop map, so nothing else about the
context moves.

The relabel is reached from three sites and each one is load-bearing:

| Site | Why the label must change |
|------|---------------------------|
| `collapseASPathFamily` (`session_read.go`) | the reconciled payload the RIB, the ingress filters, the forward cache and both forward rails all read |
| `resolveRelaySource` (`reactor_api_relay.go`) | `buildRelayUpdate` reconstructs a wire from stored `adj_rib_in` bytes, which are post-reconciliation four-octet ones |
| the two forward rails | the egress narrowing an OLD-speaker destination gets |

`computeHash` folds ASN4, so two contexts differing only in width can
never share an id and the relabel always yields a distinct one
(`TestEncodingContextIDDiffersOnASN4Alone`).

Every consumer of a received UPDATE reads the width from the payload's
own context rather than from the negotiated capability, which is what
makes the relabel sufficient: `rib_structured.go` reads
`ctx == nil || ctx.ASN4()`, `forward_body.go` reads `srcCtx.ASN4()`, and
`notifyMessageReceiver` sets `PeerFilterInfo.ASN4` from the WireUpdate's
context for `LoopIngress` to parse AS_PATH at.

<!-- source: internal/component/bgp/reactor/session_read.go -- collapseASPathFamily -->
<!-- source: internal/component/bgp/reactor/forward_context.go -- fwdContextIDWithASN4 -->

### Transcoding (srcCtx → dstCtx)

For attributes that may need transcoding between different encoding contexts:

```go
// Only AS_PATH and Aggregator implement this
type Transcoder interface {
    WireWriter
    LenTranscode(srcCtx, dstCtx *EncodingContext) int
    WriteToTranscode(buf []byte, off int, srcCtx, dstCtx *EncodingContext) int
}
```

### ADD-PATH (RFC 7911)

NLRI encoding includes path-id when ADD-PATH negotiated:
- Without: `[payload]` (length + prefix)
- With: `[path-id(4)][payload]`

**Canonical encoding method:**

```go
packCtx := destCtx.ToPackContext(family)

// Calculate wire length
size := nlri.LenWithContext(n, packCtx)  // +4 when packCtx.AddPath=true

// Write NLRI with ADD-PATH handling
buf := make([]byte, size)
nlri.WriteNLRI(n, buf, 0, packCtx)  // Prepends path ID when AddPath=true
```

**Note:** NLRI `Len()` and `WriteTo()` return payload-only (no path ID).
Use `LenWithContext()` and `WriteNLRI()` for ADD-PATH aware encoding.

## API Summary

### ID-Only Pattern

All forwarding methods take only `ContextID`, not context pointer:

```go
attrBytes, err := attrs.PackFor(peer.sendCtxID)
```

Benefits:
- Fast path only needs ID comparison
- Slow path does single registry lookup
- Caller doesn't manage context lifecycle

### Callers Must Register

Context IDs must be registered via `Registry.Register()`:
- Unregistered ID (0) may cause incorrect zero-copy decisions
- `Registry.Get(0)` returns nil (defaults to ASN4=true behavior)

## Files

| File | Purpose |
|------|---------|
| `internal/core/bgp/nlri/nlri.go` | Canonical `Family` type, `FamilyLess()` |
| `internal/core/bgp/context/context.go` | EncodingContext struct (references sub-components) |
| `internal/core/bgp/context/registry.go` | ContextRegistry, global Registry |
| `internal/core/bgp/context/negotiated.go` | FromNegotiatedRecv/Send factories |
| `internal/core/bgp/capability/identity.go` | PeerIdentity sub-component |
| `internal/core/bgp/capability/encoding.go` | EncodingCaps sub-component |
| `internal/core/bgp/capability/session.go` | SessionCaps sub-component |
| `internal/component/bgp/reactor/negotiated.go` | NegotiatedCapabilities struct |
| `internal/component/bgp/reactor/reactor_api_forward.go` | Per-destination context resolution and the shared body cache |
| `internal/component/bgp/reactor/peer.go` | Peer.negotiated, recvCtx, sendCtx fields |
<!-- source: internal/core/bgp/context/ -- encoding context package -->
<!-- source: internal/component/bgp/reactor/peer.go -- Peer struct -->
<!-- source: internal/component/bgp/reactor/negotiated.go -- NegotiatedCapabilities -->

## Related Specs

Summaries 039, 057, 059, 063, 078 and 343 were retired on 2026-08-01. Their
surviving knowledge is in `plan/learned/DESIGN-HISTORY.md`, "BGP engine: wire
encoding and RIB".

- `plan/spec-context-full-integration.md` - Full integration plan (active)
- DESIGN-HISTORY > Evolution - original encoding-context design and the
  AFI/SAFI map consolidation into `NegotiatedCapabilities` (039, 063)
- DESIGN-HISTORY > Load-bearing invariants - `ContextID` is a `uint16` and not
  a pointer (039); anything derived from a Go map must be sorted before it is
  hashed (039, 063); `AttributesWire` does not own its `packed []byte` (057)
- DESIGN-HISTORY > Evolution and Load-bearing invariants - the two fixed read
  pools and the `cap(buf)` return rule (343); splitter posture and the progress
  guard (078)
- DESIGN-HISTORY > Abandoned approaches - the pool-handle migration was
  designed and abandoned (059). It is not a shipped step in the pool chain.

---

**Last Updated:** 2026-01-30
