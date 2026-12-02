// Design: docs/architecture/core-design.md — immutable received UPDATE snapshot
// Design: docs/architecture/buffer-architecture.md -- zero-copy, copy-on-modify (holds Incoming Peer Pool buffer read-only)
// Related: recent_cache.go — RecentUpdateCache stores ReceivedUpdate entries
// Related: reactor_notify.go — creates ReceivedUpdate on inbound UPDATE

package reactor

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// msgIDCounter generates unique message IDs.
// Atomic for concurrent access from multiple peer goroutines.
var msgIDCounter atomic.Uint64

// nextMsgID returns the next unique message ID.
func nextMsgID() uint64 {
	return msgIDCounter.Add(1)
}

// currentMsgID returns the latest allocated message ID without advancing it.
// Used by RunStopDrain as the message-ID cut M after all peer writeMu fences.
func currentMsgID() uint64 {
	return msgIDCounter.Load()
}

// ReceivedUpdate represents an immutable snapshot of a received UPDATE.
// Each UPDATE gets a unique ID; updates to same NLRI create new IDs.
//
// The accepted WireUpdate is shared with delivery. It may borrow poolBuf.Buf
// or hold a policy replacement. Eviction returns the original poolBuf.
// Per-forward wire variants (dual-AS prepend, per-key local-AS override,
// ASN4->ASN2 transcode, export-filter override) hang their read-pool handle on
// fwdHandles via adoptFwdHandle and are returned on eviction as well -- the same
// single return point as poolBuf (recent_cache.go evictLocked / Delete).
// Message ID is stored in WireUpdate, accessible via WireUpdate.MessageID().
type ReceivedUpdate struct {
	// WireUpdate contains the UPDATE payload with zero-copy accessors.
	// Provides Payload(), Attrs(), NLRI(), MPReach(), MPUnreach(), SourceCtxID(), MessageID().
	WireUpdate *wireu.WireUpdate

	// poolBuf remains the original receipt even when policy replaces its bytes.
	poolBuf BufHandle

	// SourcePeerIP is the IP address of the peer that sent this UPDATE.
	SourcePeerIP netip.Addr

	// ReceivedAt is when this UPDATE was received.
	ReceivedAt time.Time

	// Meta holds route metadata set at ingress by filters.
	// Read-only after creation. May be nil if no filter set metadata.
	// Does NOT contain "source-peer"; use SourcePeerIP or SourcePeerStr instead.
	Meta map[string]any

	// SourcePeerStr caches SourcePeerIP.String() to avoid per-forward allocations.
	// Set once at creation from the peer's cached address string.
	SourcePeerStr string

	// Live admission and stored replay retain the dispatch peer and current
	// session fence. SourcePolicyEpoch always names the ORIGINAL route admission.
	receivedPeer       *Peer
	receivedGeneration uint64
	SourcePolicyEpoch  uint64
	SourceReceipt      uint64 // Original session identity, never reconstructed from the current peer.
	SourceOwner        uint64 // Original stable Peer incarnation.

	// A replay gets a new cache ID but retains the received generation for the
	// validation gate. Zero is explicitly unversioned for a removed route.
	validationReplay bool
	validationMsgID  uint64
	aigpReplay       *aigpReplayTicket

	// fwdHandleMu is a leaf mutex guarding fwdHandles. The forward path may
	// hold the source's validationForwardMu; eviction holds cache.mu. Neither
	// path acquires another lock while holding fwdHandleMu, and eviction never
	// acquires validationForwardMu.
	fwdHandleMu sync.Mutex

	// fwdHandles holds read-pool buffer handles borrowed on the forward path
	// (reactor_api_forward.go / forward_rs.go) for per-destination wire variants.
	// Same ownership contract as poolBuf: returned to the pool exactly once when
	// the cache evicts this entry. Appended by adoptFwdHandle immediately after
	// the wire is built on the success path; drained by returnFwdHandles.
	fwdHandles []BufHandle

	// prePolicyOwned is the heap copy of this update's path-attribute section
	// that every overflow item forwarded from it shares as its export input
	// (ownedPrePolicy). Guarded by fwdHandleMu; nil until an item needs it.
	prePolicyOwned []byte
}

// rebuiltReceivedUpdate keeps the wrapper and cache record in one allocation
// when stored-route replay constructs both from scratch.
type rebuiltReceivedUpdate struct {
	ReceivedUpdate
	wire wireu.WireUpdate
}

// sourceMessageID names the received generation even when a retained replay
// has a newer cache ID. The same fence governs eligibility and AIGP replay.
func (u *ReceivedUpdate) sourceMessageID() uint64 {
	if u.validationReplay {
		return u.validationMsgID
	}
	return u.WireUpdate.MessageID()
}

// adoptFwdHandle takes ownership of a read-pool buffer handle borrowed on the
// forward path for a per-destination wire variant (dual-AS prepend, per-key
// local-AS override, ASN4->ASN2 transcode, or export-filter override). The handle
// backs a *wireu.WireUpdate that is aliased zero-copy into async worker writes, so
// it MUST NOT be returned at end of the forward call; it is returned exactly once
// when the cache evicts this entry -- the same point that returns poolBuf
// (spec-fixit-forward-readbuf-leak D-1/D-2). Callers adopt on the
// success path ONLY; error paths return the handle immediately (D-5). A zero
// handle (Buf == nil) is ignored. Callers MUST follow the lock order above.
func (u *ReceivedUpdate) adoptFwdHandle(h BufHandle) {
	if h.Buf == nil {
		return
	}
	u.fwdHandleMu.Lock()
	u.fwdHandles = append(u.fwdHandles, h)
	u.fwdHandleMu.Unlock()
}

// ownedPrePolicy answers the one owned copy of borrowed, this update's export
// input section, made on the first call and shared by every later one
// (forwardPrePolicy.own). The copy is GC memory, so eviction, which returns
// poolBuf, leaves it valid for as long as an item holds it. An empty section
// answers an empty, non-nil copy: an empty input is still an input.
// buffer-architecture.md, "When a copy is deliberate": an export input that
// outlives its queued producer's backing. Safe for concurrent use.
func (u *ReceivedUpdate) ownedPrePolicy(borrowed []byte) []byte {
	u.fwdHandleMu.Lock()
	defer u.fwdHandleMu.Unlock()
	if u.prePolicyOwned == nil {
		u.prePolicyOwned = append(make([]byte, 0, len(borrowed)), borrowed...)
	}
	return u.prePolicyOwned
}

// returnFwdHandles returns every adopted forward-path handle to the pool and
// empties the list. Called by the cache under cache.mu when the entry is evicted
// (evictLocked) or deleted (Delete) -- the single return point for entry-owned
// per-forward read-pool handles. Idempotent: a second call (e.g. a hypothetical
// double-evict) finds an empty list and returns nothing twice. returnReadBuffer
// runs outside fwdHandleMu so the leaf lock never nests the pool mutex.
func (u *ReceivedUpdate) returnFwdHandles() {
	u.fwdHandleMu.Lock()
	handles := u.fwdHandles
	u.fwdHandles = nil
	u.fwdHandleMu.Unlock()
	for _, h := range handles {
		returnReadBuffer(h)
	}
}

// getReadBuf gets a buffer handle from the appropriate multiplexer.
// Uses the same multiplexers as session reads for uniform lifecycle management.
func getReadBuf(extendedMessage bool) BufHandle {
	if extendedMessage {
		return bufMuxExt.Get()
	}
	return bufMuxStd.Get()
}
