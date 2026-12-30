// Design: docs/architecture/core-design.md — BGP session struct, constructor, accessors, run loop
// Design: docs/architecture/buffer-architecture.md -- zero-copy, copy-on-modify (Incoming Peer Pool buffer allocated at receive)
// Detail: session_connection.go — connect, accept, teardown
// Detail: session_write.go — wire write primitives and Send* methods
// Detail: session_handlers.go — per-message-type handlers
// Detail: session_negotiate.go — capability negotiation
// Detail: session_read.go — message read loop
// Detail: session_validation.go — RFC 7606 validation
// Detail: session_flow.go — backpressure pause/resume gate
// Detail: session_prefix.go — prefix limit enforcement (RFC 4486)
// Related: bufmux.go — block-backed buffer multiplexer for read/build buffers

package reactor

import (
	"bufio"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/wireu"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/memguard"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/source"
	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// sessionLoggerRef holds the session subsystem logger provider (lazy initialization).
// Controlled by ze.log.bgp.session environment variable.
//
// The provider lives behind an atomic.Value so tests can override it (to measure logging
// cost when Debug is disabled) without racing the cold-path callers on background goroutines
// -- keepalive/hold timer callbacks and the cancel goroutine -- that log through
// sessionLogger(). A plain package var read/written concurrently is a data race that surfaces
// under stress when a test swaps the logger while another session's timer is still firing.
var sessionLoggerRef = func() *atomic.Pointer[sessionLoggerProvider] {
	p := new(atomic.Pointer[sessionLoggerProvider])
	base := sessionLoggerProvider(slogutil.LazyLoggerWithDesc("bgp.session", "BGP session wire protocol handling"))
	p.Store(&base)
	return p
}()

// sessionLoggerProvider resolves the current session subsystem logger (lazy).
type sessionLoggerProvider func() *slog.Logger

// sessionLogger returns the session subsystem logger.
func sessionLogger() *slog.Logger {
	return (*sessionLoggerRef.Load())()
}

// bufMuxBlockSize is the number of buffers per block in the pool multiplexer.
// Each block is one contiguous allocation. Sized for typical concurrent peer counts.
const bufMuxBlockSize = 128

// bufMuxProbeInterval is the number of Get() calls between collapse checks
// and overflow probe callbacks. Normal network traffic drives the interval.
const bufMuxProbeInterval = 100

// bufMuxStd is the block-backed multiplexer for 4K buffers.
// Serves both read (pre-Extended Message) and build (UPDATE attributes) paths.
// Collapse probe wired via withCollapseProbe; overflow probe available via AddProbe.
var bufMuxStd = withCollapseProbe(newProbedPool(message.MaxMsgLen, bufMuxBlockSize), bufMuxProbeInterval)

// bufMuxExt is the block-backed multiplexer for 64K buffers.
// Serves read path after Extended Message capability is negotiated (RFC 8654).
// Collapse probe wired via withCollapseProbe; overflow probe available via AddProbe.
var bufMuxExt = withCollapseProbe(newProbedPool(message.ExtMsgLen, bufMuxBlockSize), bufMuxProbeInterval)

// ReadPoolInUse returns the number of currently checked-out 4K (standard) and
// 64K (extended) read-pool buffers across the reactor. Used by simulation and
// leak-detection checkers after teardown.
func ReadPoolInUse() (stdInUse, extInUse int) {
	_, stdInUse = bufMuxStd.Stats()
	_, extInUse = bufMuxExt.Stats()
	return stdInUse, extInUse
}

// initBufMuxBudget wires a shared byte budget into both multiplexers.
// Called once from reactor startup, before any concurrent use.
// maxBytes <= 0 means unlimited initially (AC-27). A budget is always
// created so updateBufMuxBudget never needs the create-path concurrently.
func initBufMuxBudget(maxBytes int64) {
	cb := newCombinedBudget(maxBytes) // 0 = unlimited
	bufMuxStd.setBudget(cb)
	bufMuxExt.setBudget(cb)
}

// updateBufMuxBudget updates the shared byte budget limit atomically.
// Called by the weight tracker when the peer set changes and
// ze.fwd.pool.maxbytes is not explicitly set (auto-sizing, AC-28).
// maxBytes <= 0 means unlimited (tryReserve treats it as no-limit).
func updateBufMuxBudget(maxBytes int64) {
	bufMuxStd.mux.mu.Lock()
	b := bufMuxStd.mux.budget
	bufMuxStd.mux.mu.Unlock()
	if b != nil {
		b.maxBytes.Store(maxBytes)
	}
}

// combinedBufMuxStats returns total allocated and in-use byte counts
// across both the 4K and 64K buffer multiplexers. Used by metrics and
// backpressure decisions (AC-27: memory pressure is shared).
func combinedBufMuxStats() (totalBytes, usedBytes int64) {
	return combinedMuxStats(bufMuxStd.mux, bufMuxExt.mux)
}

// combinedBufMuxUsedRatio returns the fraction of allocated bytes in use
// across both multiplexers (0.0 to 1.0). Returns 0.0 if nothing is allocated.
func combinedBufMuxUsedRatio() float64 {
	return combinedMuxUsedRatio(bufMuxStd.mux, bufMuxExt.mux)
}

// getBuildBuf returns a reusable 4K buffer handle from the 4K multiplexer.
// Caller MUST call putBuildBuf when done.
func getBuildBuf() BufHandle {
	return bufMuxStd.Get()
}

// putBuildBuf returns a build buffer handle to the 4K multiplexer.
func putBuildBuf(h BufHandle) {
	bufMuxStd.Return(h)
}

// returnReadBuffer returns a buffer handle to the appropriate multiplexer.
// Used by cache to return buffers when entries are evicted.
//
// Skips handles carrying the noPoolBufID sentinel: these are backed by a
// standalone make([]byte, ...) slice with no corresponding pool slot -- the
// RFC 7606 treat-as-withdraw extra-family body in production (see session_read.go),
// and test fakes (see testPoolBuf in reactor_test.go). Without this skip, such a
// handle's ID/idx collide with a real slot in bufMuxStd.block[0] and either
// trigger a "double return detected" log or silently free an in-use slot
// (memory corruption).
func returnReadBuffer(h BufHandle) {
	if h.Buf == nil || h.ID == noPoolBufID {
		return
	}
	if memguard.Enabled {
		// Poison the whole slot before it re-enters the pool so a retained
		// RawBytes borrow into it (a received-UPDATE slice not owned via
		// WireUpdate.Snapshot) reads poison in debug rather than the next
		// message's bytes. Contract A; docs/architecture/memory/lifetime-contracts.md.
		memguard.Poison(h.Buf)
	}
	// Route by len(h.Buf), not cap(). Slices into backing arrays have
	// cap = len(backing) - offset, which varies by position. But len()
	// is always exactly bufSize since get() returns backing[off:off+bufSize].
	if len(h.Buf) >= message.ExtMsgLen {
		bufMuxExt.Return(h)
	} else {
		bufMuxStd.Return(h)
	}
}

// Session errors.
var (
	ErrNotConnected         = errors.New("not connected")
	ErrAlreadyConnected     = errors.New("already connected")
	ErrInvalidState         = errors.New("invalid FSM state")
	ErrNotificationRecv     = errors.New("notification received")
	ErrConnectionClosed     = errors.New("connection closed")
	ErrHoldTimerExpired     = errors.New("hold timer expired")
	ErrInvalidMessage       = errors.New("invalid message")
	ErrUnsupportedVersion   = errors.New("unsupported BGP version")
	ErrBadBGPIdentifier     = errors.New("bad BGP identifier (RFC 6286 Section 2.2)")
	ErrBadPeerAS            = errors.New("peer AS is zero (RFC 7607 Section 2)")
	ErrPeerASMismatch       = errors.New("peer AS is not the AS this peer is configured for (RFC 4271 Section 6.2)")
	ErrLocalASZero          = errors.New("local AS is zero (RFC 7607 Section 2)")
	ErrFamilyNotNegotiated  = errors.New("address family not negotiated")
	ErrSessionTearingDown   = errors.New("session is tearing down")
	ErrPrefixLimitExceeded  = errors.New("prefix limit exceeded")
	ErrSendHoldTimerExpired = errors.New("send hold timer expired")
)

// sendHoldTimerMin is the shortest automatic Send Hold Timer duration, the
// "8 minutes" of the default RFC 9687 Section 6 recommends (sendHoldDuration).
// Ze also refuses a configured send-hold-time below it (parsePeerFromTree).
// That floor is Ze's own limit: RFC 9687 Section 4.4 asks only for a non-zero
// value greater than the HoldTime.
const sendHoldTimerMin = 8 * time.Minute

// Session manages a single BGP peer connection.
//
// It integrates the FSM, timers, and message I/O to drive the BGP
// state machine through the connection lifecycle.

// MessageCallback is called when a BGP message is sent or received.
// captured is the actual producing Session, never a current address lookup.
// Session emitters MUST pass themselves; observer wrappers MUST forward it.
// peerAddr is the peer's address, msgType is the message type, rawBytes is the body (without header).
// direction is rpc.DirectionSent or rpc.DirectionReceived.
// wireUpdate is non-nil for UPDATE messages (zero-copy), nil for other types.
// ctxID is the encoding context for zero-copy decisions.
// buf is the pool buffer handle for received messages (zero-value for sent).
// meta is route metadata from ReceivedUpdate (sent events only); nil for received.
// sentSourcePeerStr is the forwarding source peer's address string for sent forward-pool
// writes (ribOut stale-scoping), captured at the write site inside the sender's writeMu
// critical section; "" for received messages and non-forward sends. It travels as an
// argument rather than being re-read from peer.session in the receiver, which would race
// the peer run goroutine that nils/replaces peer.session under peer.mu.
// Returns true if callback took ownership of buf (caller should not return to pool).
// The reactor takes ownership only of received UPDATEs. Their bytes may already
// be recycled when the callback returns; control messages remain borrowed until
// their session handlers finish.
type MessageCallback func(captured *Session, peerAddr netip.Addr, msgType msgtype.MessageType, rawBytes []byte, wireUpdate *wireu.WireUpdate, ctxID bgpctx.ContextID, direction rpc.MessageDirection, buf BufHandle, meta map[string]any, sentSourcePeerStr string, sourceMessageID uint64) (kept bool)

// Lock hierarchy (acquire in this order; never reverse):
//
//  1. s.writeMu    — writeBuf, bufWriter and sendCtxID. A writer holds it for as
//     long as its socket or a plugin takes, and its callbacks take r.mu and p.mu
//     (Reactor.notifyOneMessage), so nothing may wait for it under s.mu, r.mu or
//     p.mu
//  2. s.mu         — most fields (settings, conn, bufReader/Writer, peerOpen, ...);
//     acquired AFTER s.writeMu when both are needed (connectionEstablished,
//     publishNegotiation). It is held for a read or a publication and never
//     across a wait for s.writeMu, r.mu or p.mu, so a caller that holds r.mu or
//     p.mu may take it. clearClosedConn takes s.writeMu under it with TryLock,
//     which waits for nothing
//  3. s.sendHoldMu — sendHoldTimer; acquired AFTER s.writeMu via resetSendHoldTimer,
//     which Send* methods call from inside their writeMu critical section
//
// s.pauseMu protects the public pause claim and admission counters/signals. It
// is never held across callbacks, socket I/O, or acquisition of s.mu, s.writeMu,
// or s.sendHoldMu (see session_flow.go).
//
// One lock OUTSIDE this Session is ordered against it: Peer.mu comes BEFORE s.mu.
// Peer.resolveIncoming (incoming_candidate.go) holds p.mu.Lock() across
// detectCollision, which reads the proposal and peerOpen together under s.mu.
// Session callbacks that take Peer.mu MUST run without s.mu held, preserving
// that order for settings snapshots, OPEN validation and notifications too.
//
// Atomics (no lock interaction needed):
//
//	tearingDown   — one-way seal; no further conn is published on this session
//	stopEvent     — the FSM event of the teardown that began; first one wins
//	paused        — fast-path pause check for the read loop
//	closeReason   — first close reason wins (CompareAndSwap from nil)
type Session struct {
	pluginReadiness       sessionPluginReadiness
	adminCloseRefused     atomic.Bool // this session could not queue the configured shutdown
	bindingRestartRefused atomic.Bool // this session could not restart for a new feed
	// doctorPeer owns counters across connections, including failed receive actions.
	doctorPeer       *Peer
	malformedActions atomic.Uint32
	mu               sync.RWMutex

	// openMu serializes initial OPEN processing, DelayOpen expiry, BFD
	// releases, pre-established KEEPALIVEs, and the OPEN-less collision close.
	// It precedes s.mu. Callers MUST NOT hold Peer.mu: callbacks may acquire it.
	// A holder can sit in a peer callback for as long as a plugin takes
	// (Peer.announceNegotiated), and the session end joins that callback, so
	// the read loop's end never waits for openMu: it leaves its work owed
	// (closeOwed, retireOwed) and every holder releases through unlockOpen.
	//
	// About twenty close sites hold it across a NOTIFICATION and the close that
	// follows (handleOpen and its validators, processOpen, handleNotification,
	// handleConnectionCloseLocked, connectionEstablished, closeCollision,
	// handleBFDEvent, the hold timer callback). Behind a writer that was
	// already stuck when the NOTIFICATION asked for the path, a holder waits
	// for it once: the NOTIFICATION waits no longer than its deadline (the
	// control budget, one second for the hold timer), and a NOTIFICATION that
	// found the path held tells the close (notifyMetBusyPath), which then
	// interrupts the writer without a wait of its own (closeConnWithin). So
	// openMu is held behind that writer for one bounded wait, plus the second
	// the close gives it to fail and let go (closeClearWait). A writer that
	// takes the path after the NOTIFICATION went out is a second writer: the
	// close then waits for it too, once, for no longer than closeWait.
	//
	// The other terms of the bound are the close's own. A close that gets the
	// path flushes and drains under it (closeFlushBudget plus closeDrainWait)
	// and then clears the fields, waiting closeClearWait at most for a writer
	// that took the path meanwhile. A close of a connection another close has
	// claimed can first wait closeWait for the path, when the claim was taken
	// while it waited, and then waits no longer than closeClaimWait for that
	// close to finish. The NOTIFICATION itself costs up to twice its deadline:
	// its wait for the path, then its write budget (writeMessageWithin). So a
	// holder that sends a NOTIFICATION and closes holds openMu no longer than
	// twice the NOTIFICATION's deadline, plus closeWait, plus closeClaimWait,
	// which is larger by one closeDrainWait than the flush, the drain and
	// closeClearWait of a close that got the path.
	openMu sync.Mutex

	// filterHolds says whether a new connection must hold its OPEN because an
	// import filter lacks its data, and filterAwait blocks until the filters
	// have it (peer_readiness.go). dial is true for a connection Ze opened. The
	// Peer's factory sets both before TCP starts; a Session with no Peer holds
	// nothing.
	filterHolds func(dial bool) bool
	filterAwait func(ctx context.Context, remoteAS uint32) bool
	// addressLost reports that the peer's local address went away. Run calls it
	// only while the session has no connection. The Peer's factory sets it; it is
	// nil for a Session with no Peer.
	addressLost func() bool
	// filterMustAnswer says, under openMu, that an import filter has to say ready
	// before the session enters Established. It asks no plugin. filterAsk then
	// wakes Peer.filterRecheckWorker, which asks, and never blocks. The Peer's
	// factory sets both; a Session with no Peer holds no KEEPALIVE.
	filterMustAnswer func() bool
	filterAsk        func()
	// filterAnswered says the filters just said ready, so the KEEPALIVE that
	// resumeAfterRecheck acts on is not held again. Guarded by openMu.
	filterAnswered bool
	// filterKeepalive says the session holds the peer's KEEPALIVE until that
	// question is answered. It is set under openMu, and
	// cleared only after the transition and its callback, because the read loop
	// leaves an UPDATE unread while it is set (bfdHoldsReader).
	filterKeepalive atomic.Bool
	// filterHold is the hold on Ze's OPEN, nil on a connection that never had one.
	// Guarded by openMu (session_filter_wait.go).
	filterHold *filterHold
	// pendingOpen is a held admission that Run answers before it reads. Only
	// the goroutine that calls Run touches it.
	pendingOpen *openAdmission

	// transportFailed is guarded by openMu. A failed delayed OPEN write and
	// the reader it wakes share one non-idempotent Event 18 delivery.
	transportFailed bool

	// retryBudget preserves the FSM's actual Event 18 retry across retirement.
	// nil means this cycle owes ordinary Peer backoff. Written under openMu;
	// runOnce MUST read it only after stopSessionTimers joined the failure owner.
	retryBudget fsm.ConnectRetryBudget

	// closeOwed and retireOwed carry the read loop's end-of-session work when
	// another goroutine held openMu: the Event 18 delivery and the timer
	// retire. They are set before openMu is tried, and unlockOpen runs them
	// before it releases the lock, so the work lands after the holder's action
	// list and ahead of every other waiter, exactly as a wait would have.
	closeOwed  atomic.Bool
	retireOwed atomic.Bool

	settings *PeerSettings
	// bfdOptIn answers the BFD opt-in this session runs under. A reload swaps
	// a non-strict opt-in onto a running peer under the peer's p.mu, which
	// s.mu does not exclude, so a session a peer runs reads it through
	// Peer.bfdSettings (Peer.newSession installs it). NewSession's own reader
	// reads settings.BFD directly, which is safe only for a session no peer
	// runs, so no reload can write its settings. Set once, before the session
	// is shared; never written after.
	bfdOptIn   func() *BFDSettings
	fsm        *fsm.FSM
	timers     *fsm.Timers
	clock      clock.Clock
	dialer     network.Dialer
	conn       net.Conn
	bufReader  *bufio.Reader // Wraps conn to batch kernel read syscalls
	bufWriter  *bufio.Writer // Wraps conn to batch kernel write syscalls
	negotiated *capability.Negotiated
	// Negotiation publication is admitted once and joined before runOnce ends.
	// Admission fields are protected by mu; delivery itself holds no lock.
	negotiationStarted bool
	negotiationEnded   bool
	negotiationDone    sync.WaitGroup
	// Updated at connection setup and interface address events; immutable on receive.
	nextHopScope atomic.Pointer[receiveNextHopScope]
	// nextHopScopeMu orders the publishers of nextHopScope, nextHopNeighbors and
	// senderRoute. Only offLinkMu is taken inside it.
	nextHopScopeMu sync.Mutex
	// linkTableSeq numbers the table read nextHopScope and nextHopNeighbors come
	// from (takeLinkTablesLocked). nextHopScopeMu guards it.
	linkTableSeq uint64
	// nextHopNeighbors is the last neighbor table read, nil before the first.
	nextHopNeighbors atomic.Pointer[network.NeighborLinkLocals]
	// senderRoute is the last answer about the route to the sender
	// (readSenderDistance), immutable. Nil is the state before a first answer, and
	// guards refuseOffLinkRoutes: an unknown distance refuses nothing. An
	// unreadable table or route leaves the last answer in place.
	senderRoute atomic.Pointer[network.RemoteRoute]
	// routeLookupOwed says the last lookup of that route failed, so the peer's
	// worker repeats it (recheckSender).
	routeLookupOwed atomic.Bool
	// nextHopLog bounds the records about next hops. It is the Peer's.
	nextHopLog *nextHopLog
	// readLinkTables reads the interface and neighbor tables, and wakeSenderRecheck
	// asks for another route lookup. Both are the Peer's, immutable once TCP starts.
	readLinkTables    func() linkTableRead
	wakeSenderRecheck func()
	// offLinkFamilies are the refused next hops of each family of which a route
	// was refused as off-link (oweOffLinkRefresh). linkLocalKept are the families of
	// which a route with a Link-Local next hop alone was judged and kept
	// (keepLinkLocalRoute), and refreshOwed those of them a stricter route to the
	// sender makes the peer send again (readSenderDistance). offLinkMu guards all
	// three, and the negotiated families bound them.
	offLinkMu       sync.Mutex
	offLinkFamilies map[family.Family]map[netip.Addr]struct{}
	linkLocalKept   map[family.Family]struct{}
	refreshOwed     map[family.Family]struct{}
	// One entry per family whose latest origination or renewal failed.
	defaultOriginateMu       sync.Mutex
	defaultOriginateRefusals map[string]ConfigFinding
	// rfc7606Errors bounds the RFC 7606 error log, one window per attribute
	// code (session_rfc7606_errlog.go). Nil until this peer first sends a
	// malformed attribute, so a well-behaved peer pays nothing for it.
	rfc7606Errors atomic.Pointer[rfc7606ErrorLog]

	// bfdState reads the draft-ietf-idr-bgp-bfd-strict-mode Section 3
	// bfd.SessionState attribute for this peer. nil for a peer with no BFD
	// session, which is every peer that configured none. See
	// session_bfd_strict.go.
	bfdState bfdStateReader

	// bfdHoldDownKeepalive says the peer's KEEPALIVE arrived and the Section 10
	// hold-down interval is still being served, so the transition to
	// Established is owed once the interval ends. The KEEPALIVE arrived in
	// OpenConfirm (handleKeepalive), or in OpenSent before BFD came Up
	// (handleBFDEvent). Without it the interval's expiry would have nothing to
	// complete and the session would sit in OpenConfirm until its hold timer
	// expired. It is set under openMu, and cleared only after the transition
	// and its callback, because the read loop leaves an UPDATE unread while it
	// is set, whatever the FSM state (awaitBFDHoldDownRelease).
	bfdHoldDownKeepalive atomic.Bool

	// bfdReleasing says a BFD event is moving the session from OpenSent to
	// Established with no hold-down left. The read loop leaves an UPDATE unread
	// while it is set, for the same reason. It is set under openMu before Ze's
	// KEEPALIVE goes out, and cleared after the transition and its callback.
	bfdReleasing atomic.Bool

	// bfdMayHoldReader says one of the two flags above or filterKeepalive can be
	// set, so the read loop must look at them. Strict-mode negotiation sets it,
	// and so does a held filterKeepalive. The read loop clears it once the
	// session is Established with none of them set. Any other session reads this
	// flag and nothing else.
	bfdMayHoldReader atomic.Bool

	// bfdHoldDownObserved says the Section 10 hold-down interval has elapsed
	// with the BFD session Up, so the next release does not wait again. It is
	// per CONNECTION, because the Session is: a new connection cycle builds a
	// new Session and owes a fresh interval. It is written under openMu.
	bfdHoldDownObserved atomic.Bool

	// bfdHoldDownWhole says the hold-down timer was armed for the whole interval
	// on a BFD session that was Up since an unknown time. A timer that no longer
	// runs then served it. It is false again after Ze saw BFD leave Up. openMu
	// guards it.
	bfdHoldDownWhole bool

	// transport is immutable socket metadata captured before OPEN. Atomic, so
	// sent event callbacks and Peer.holdsConnection read it without mu.
	transport atomic.Pointer[sessionTransport]

	// negotiatedPeerAS is the peer AS the negotiation resolved from the peer's
	// OPEN (negotiated.PeerASN), zero until negotiateWith stored it. Atomic for
	// the same reason as transport: a sent event callback names the peer's AS
	// without mu.
	negotiatedPeerAS atomic.Uint32

	// proposal pairs the exact local OPEN with its immutable admission inputs.
	// prepareOpen MUST publish it before either received-OPEN rail runs; readers
	// MUST retain the proposal rather than reread live PeerSettings. Guarded by mu.
	proposal *preparedOpen

	// proposalMu owns input capture through publication in prepareOpen.
	// Acquire after openMu, before the input getters acquire Peer.mu, and
	// never while mu is held. Reload probes only TryLock it and MUST enter
	// without Peer.mu. Its release runs no protocol callbacks or owed work.
	proposalMu sync.Mutex

	// peerOpen retains the immutable remote OPEN after every semantic admission
	// check succeeds. Guarded by mu; nil means no OPEN has been admitted. It is
	// visible to reload probes before negotiation advances, but publishes no
	// negotiated capabilities or Peer state by itself.
	peerOpen *message.Open

	// askedOpen is the OPEN pair that Peer.validateOpen gives the plugins for
	// this session as the selected connection. It is set before the first plugin
	// is asked, so before peerOpen, and cleared when the validation refuses the
	// OPEN. nil means there is no pair to repeat. Guarded by mu.
	askedOpen *askedOpen

	// extendedMessage records our advertised receive permission (RFC 8654 Section 6).
	// Thread safety: only accessed from session's read goroutine:
	//   negotiate() ← handleOpen() ← processMessage() ← readAndProcessMessage()
	// No synchronization needed.
	extendedMessage bool

	// localRSClient is retained from our OPEN, even if the peer omits its Role
	// capability. Only the receive goroutine accesses it, after negotiation.
	// A transparent route server does not prepend its ASN (RFC 7947 Section 2.2.2).
	localRSClient bool

	// localLLGR records that our OPEN carried the Long-Lived Graceful Restart
	// Capability, stored by retainAdvertisedLLGR from our own capabilities
	// (negotiateWith). It is an atomic so that no reader takes mu: the receive
	// goroutine loads it after negotiation and so before the first UPDATE, and
	// the relay rail loads it through advertisedLLGR under the reactor lock,
	// where waiting on mu behind one of its holders could stall the reactor. The RFC 9494
	// Section 4.3 ingress step and the relay rail's egress recovery read it
	// through filterapi.PeerFilterInfo.LLGRAdvertised.
	localLLGR atomic.Bool

	// localGR records the GR capability in this connection's own OPEN.
	// publishNegotiation sets it from the retained local proposal under writeMu;
	// selected refresh reads it under that same lock, never from PeerSettings.
	localGR bool

	// recvEOR records address families for which the current negotiation epoch
	// has received an End-of-RIB marker from the neighbor (RFC 4724 Section 2 /
	// RFC 7313 Section 4), bound to recvEORFor so re-negotiation starts fresh.
	// Accessed only from the session's single read goroutine.
	recvEORFor *capability.Negotiated
	recvEOR    map[family.Family]bool

	// sourceReceipt captures this exact connection after negotiation. It stays
	// immutable through its ordered DOWN and never reads a replacement Session.
	sourceReceipt atomic.Pointer[liveSourceReceipt]

	// writeMu serializes all access to writeBuf.
	// Multiple goroutines send concurrently (keepalive timer, forward pool workers,
	// sendInitialRoutes, plugin RPC handlers) — this mutex prevents races on the
	// shared buffer. Lock ordering: s.writeMu before s.mu (never reverse).
	writeMu sessionWriteMutex
	// selectedMu serializes one selecting stream through stage, final writer
	// and flush. It MUST precede writeMu; other output rails never acquire it.
	selectedMu      sessionWriteMutex
	selectedAttempt uint64 // Owned by writeMu; never a per-key history.
	// selectedRefresh records only actual unfinished Begin writes in this
	// Session. Immutable publication keeps ended-owner scans independent of
	// unrelated Sessions' held selected/write paths. Marker mutations hold
	// both; terminal cleanup holds selectedMu after sealing this Session.
	selectedRefresh atomic.Pointer[selectedRefreshPending]
	// engineRefreshMu keeps one refresh the reactor answers whole, from its BoRR
	// to its EoRR: the read goroutine, a command and the peer's worker each send
	// them. It MUST precede selectedMu and writeMu.
	engineRefreshMu sessionWriteMutex

	// onTCPConnected observes this connection's published socket before its
	// FSM event and local OPEN lifecycle. The factory MUST install it before
	// Accept or Connect; callbacks MUST use this Session's own transport.
	onTCPConnected func()

	// Write buffer for zero-allocation message building.
	// Allocated at 4096 bytes initially, resized to 65535 if the peer advertises it.
	// All access must hold writeMu.
	writeBuf *wire.SessionBuffer

	// Final ownership is bound to this Session, not copied per route. Standalone
	// sessions allocate it lazily; Peer construction installs its existing table.
	// All access, including borrowed producer provenance, MUST hold writeMu.
	adjOut *adjRIBOut
	// recovery is this session's recovery worker (recovery_owed.go), nil
	// until the Established callback starts it and for a peer with no reactor.
	recovery    atomic.Pointer[recoveryWorker]
	sentForward *fwdItem
	// heldOrigin is the kind of origin of the routes written with no sentForward
	// (Session.writerOrigin), set for the length of one write hold.
	heldOrigin originSlotKind
	// sentConfigStatic, sentNextHopSelf, and sentDirectOrigin are send-scoped
	// attribution booleans carried into wireu.SentOrigin under writeMu without
	// allocating a metadata map.
	sentConfigStatic bool
	sentNextHopSelf  bool
	sentDirectOrigin bool
	// sentScopeGeneration carries the builder's link-scope generation stamp into
	// Session.noteLinkScopeWrite under writeMu. Zero means unstamped (took no
	// next hop from the link scope).
	sentScopeGeneration uint64
	// gateGeneration is the export generation of the facts the writer's own gate ran
	// (Peer.egressGate), for the write it is judging. Guarded by writeMu; zero outside
	// a write that ran the gate.
	gateGeneration uint64
	// gateScopeGeneration is the link-scope generation loaded before Peer.egressGate
	// read the peer's facts and scope for the write it is judging. Guarded by writeMu;
	// zero outside a write that ran the gate.
	gateScopeGeneration uint64
	// gateFailed records whether Peer.egressGate failed closed (transient filter error
	// or unresolved policy state) for the write it is judging. Guarded by writeMu;
	// cleared before and after every egressRouteFilter call so fail-closed never
	// synthesizes a withdrawal.
	gateFailed bool
	// gateUnbuilt narrows gateFailed: export policy answered, and the change it asks
	// for cannot be built, so writeUpdateGated refuses the route instead of keeping the
	// version the peer holds. Guarded by writeMu; cleared as gateFailed is.
	gateUnbuilt bool
	// gateExtraBodies holds additional post-policy UPDATE bodies when an export
	// statement splits an originated multi-prefix UPDATE across distinct attribute
	// groups. Guarded by writeMu; cleared before and after every egressRouteFilter call.
	gateExtraBodies [][]byte
	// sessionCtx is canceled when this session seals, closes admission, or exits Run.
	// Background per-session work (such as export policy reconciliation) derives its
	// context from sessionCtx via context.AfterFunc without spawning extra goroutines.
	sessionCtx    context.Context
	sessionCancel context.CancelFunc
	// The callback borrows scalar IDs and this typed, reusable origin receipt.
	sentReceipt wireu.WireUpdate
	sentOrigin  wireu.SentOrigin
	// prePolicy is the export input of the originated write in progress
	// (installPrePolicy). Guarded by writeMu; zero outside such a write.
	prePolicy prePolicyWrite
	// sendingInitialRoutes gates route QUEUEING during this session's
	// establishment. States: 0=open, 1=gate closed (queuing enabled), 2=closed
	// with the initial-sync goroutine running. Set to 1 by enterEstablished
	// before it publishes PeerStateEstablished, so no goroutine can ever read an
	// established peer whose route ops still bypass opQueue. Upgraded to 2 by
	// sendInitialRoutes, opened by it once it has drained the queue.
	//
	// It answers ONE question: is the initial-sync goroutine still writing the
	// routes it owns. initialSyncEOROwed below answers whether the End-of-RIB is
	// still owed. The two spans are different, and folding them made the plugin
	// barrier unwidenable: any hold taken before the marker also held this flag,
	// and holding this flag parks the forwarding rails and queues every route op
	// behind the wait.
	//
	// Both facts are the session's rather than the Peer's, so a sync can only
	// ever write the facts of the session it serves, never those of the session
	// that replaced it.
	sendingInitialRoutes atomic.Int32

	// initialSyncEOROwed records that this session's initial-sync End-of-RIB has
	// been neither written nor queued yet. Set by enterEstablished beside
	// sendingInitialRoutes, cleared by sendInitialRoutes once its marker loop
	// has run, and cleared on every path that abandons the sync.
	//
	// It is the WIDER of the two facts: the goroutine opens the queueing gate
	// once it has written every route it owns, and the marker is still owed
	// after that, while the first routes of the replay-fence owners are owed
	// (Peer.awaitFirstRoutes) and until its End-of-RIB loop has run. That loop
	// writes the marker, or queues it behind those first routes.
	//
	// Read by pendingSync, which also reads the peer's forward queue, so
	// `request quiesce` still means "this peer's initial update AND its marker
	// are on the wire", and by AnnounceEOR, so another
	// producer's marker does not overtake the one this sync owes.
	initialSyncEOROwed atomic.Bool

	// initialSyncStart is the start latch of this session's initial sync:
	// syncLatchNotStarted, syncLatchStarted or syncLatchEnded. Only the start
	// door (Peer.spawnInitialSync) and the runOnce session-end defer
	// (endInitialSync) write it, so at most one sync goroutine ever runs for a
	// session, and none starts once the session has ended.
	initialSyncStart atomic.Int32

	// initialSyncDone is closed by the sync goroutine as its last action, a
	// panic included (Peer.runInitialSync). endInitialSync waits on it when the
	// latch reads started. Created with the session (NewSession).
	initialSyncDone chan struct{}

	// peerUpDelivery is this session's peer-up notification, nil until the FSM
	// Established callback opens it (openPeerUpDelivery). The session's initial
	// sync waits on it before it starts (awaitInitialSyncStart), and the forward
	// pool reports a joined writer parked behind the session's gate through it
	// (noteInitialGateWaiter). A session whose sync is driven without the
	// callback leaves it nil, and that sync waits for nothing.
	peerUpDelivery atomic.Pointer[peerUpDelivery]

	// connectionID is issued once at birth, before either OPEN, and never changes.
	connectionID        uint64
	publishedGeneration atomic.Uint64 // Assigned at this Session's Established publication, independent of physical identity.

	// Receipt for this connection's deliberate initial replay. It is
	// published on peer-UP and expires with initialSyncEOROwed. NewSession
	// takes one, and enterEstablished takes it again, from the same counter as
	// every received UPDATE's MessageID, once the replay fence is up and before
	// Established is published: an UPDATE numbered below it may have been
	// decided by the fast path before this session was a destination, so the
	// route server's own rails own it (Peer.replayOwns). Atomic, because that
	// second take races every reader.
	initialReplay atomic.Uint64
	// A write failure seals this exact connection before any further writer.
	writeFailed error
	// writerRetired says retireWrite ended this session's output: its connection
	// is closed and its Adj-RIB-Out is cleared, although the FSM can still read
	// Established until the read loop sees the close. It only ever becomes true.
	// Atomic, so a reader that must not wait for writeMu can ask
	// (selectedDestination).
	writerRetired atomic.Bool
	// writeBudgetArmed says the socket carries a write deadline a writer armed
	// (armWriteDeadline) and no release has cleared, so releaseWrites owes its
	// clearing. Owned by writeMu. It is set by the holder of the path, or left
	// set by the route-server fast path, the one writer whose release keeps its
	// budget (releaseFastPathWrites): a mark still set when that path takes the
	// write path again says no other writer released it in between
	// (armFastPathBudget). A holder that armed nothing on a socket with no
	// standing budget, such as a writer on a retired session, leaves the
	// socket's deadline alone.
	writeBudgetArmed bool
	// writeBudget is the budget last armed, and writeBudgetEnd the
	// deadline it gave the socket. Owned by writeMu and read only while
	// writeBudgetArmed is set: a write that fails on a deadline is a budget
	// expiry only when writeBudgetEnd has passed (writeBudgetPassed), because
	// a canceled request expires the socket's deadline early to end its write.
	writeBudget    time.Duration
	writeBudgetEnd time.Time
	// writeBoundRequested says the armed deadline is a request's own, earlier
	// than the session write budget (acquireWriteContext). Owned by writeMu
	// and read only while writeBudgetArmed is set, like the two fields above.
	// A write that meets such a deadline met no write budget: its request
	// reports it (sendUpdateCounted), and writeBudgetPassed answers false.
	writeBoundRequested bool
	// A successful nonempty bufWriter.Write MUST set writePending under writeMu.
	// flushWrites consumes it only after flush succeeds, including direct writes
	// that bufio has already sent without retaining buffered bytes.
	writePending bool

	// Negotiated sender limits and final write totals, owned by writeMu.
	pathsLimit       pathsLimitAdmission
	updateSendTotals updateSendCounts

	// One count per complete original frame at the transport boundary.
	wireMessages     wireMessageCounts
	peerWireMessages *wireMessageCounts
	sessionMessages  sessionMessageCounts
	sessionPrefixes  sessionPrefixCounts
	// Replay transition state, owned by writeMu (zeroed on session retirement).
	// replayMACKey is a random 32-byte per-Session HMAC-SHA256 secret used to
	// authenticate opaque W denial certificates; replayRegister is the fixed
	// per-Session settlement register holding only scalar transaction outcomes
	// (zero candidate wire bytes).
	replayMACKey           [32]byte
	replayMACKeyValid      bool
	replayRegister         sessionReplayRegister
	sentReplayTransition   string
	sentReplayPriorReceipt uint64
	// egressGatePeer is the owning Peer whose export gate evaluates originated
	// routes on this session; nil for standalone test sessions without a Peer.
	egressGatePeer *Peer
	// pathsLimitElectionWarned holds each family whose send election could
	// not rank, so the warning is logged once per session and family.
	// Safe for concurrent use: the writer and the recovery worker both write.
	pathsLimitElectionWarned sync.Map

	// The receive ceiling under Ze's own advertised PATHS-LIMIT. Built at OPEN
	// negotiation and read only by processValidatedMessage; both run on the
	// session read goroutine, so it is not safe for concurrent use and needs no
	// lock.
	pathsLimitRecv pathsLimitAdmission

	// Error channel for timer callbacks to signal errors.
	errChan chan error

	// tearingDown says this session is finished and will publish no further
	// connection. Written only by seal and endUnconnected, and only ever to true,
	// so it is one-way: teardown seals on its way to the wire, and Reactor.stop
	// seals every live session as part of its own seal (session_connection.go,
	// reactor.go).
	//
	// Read by Accept, as the cheap early answer, and by connectionEstablished
	// inside the s.mu hold that publishes s.conn, which is the authoritative
	// one. Anything that cleared it would re-open that publish site to the whole
	// accept rail; Accept used to, and that is the defect this wording replaces.
	tearingDown atomic.Bool

	// stopEvent is the FSM event of the teardown that began on this session,
	// nil until one did. beginTeardown records it before the NOTIFICATION and
	// the close, and the first teardown wins. The teardown delivers the event
	// itself only after its close, and the close is what lets the read loop and
	// Run go on, so a goroutine that gets to the FSM first delivers this event
	// in place of Event 18 (endEvent): the session then leaves Established by
	// the stop that ended it, whichever goroutine tells the FSM.
	stopEvent atomic.Pointer[fsm.Event]

	// Backpressure pause gate: pauses the read loop without closing the connection.
	// When paused, TCP recv buffer fills → kernel shrinks window → sender throttles.
	// Write path (KEEPALIVE) is independent and continues during pause.
	// RFC 4271 §6.5: hold timer expires if paused long enough (safety valve).
	paused          atomic.Bool // Fast-path check — false in normal operation.
	pauseMu         sync.Mutex
	publicPause     bool
	admissionClaims int
	admissionActive int
	admissionClosed bool
	resumeCh        chan struct{} // Lazy broadcast for admission and public pause changes.

	// closeReason stores why the connection was closed (context cancel, hold timer,
	// teardown, etc.). Set atomically before closeConn() so the read loop can
	// distinguish close reasons after ReadFull returns an error.
	// Only the first reason wins (CompareAndSwap from nil).
	closeReason      atomic.Pointer[error]
	forwardCondition *forwardCondition

	// notifyMetBusyPath records that a NOTIFICATION sender found the write path
	// held for its whole wait, so nothing was sent (errWritePathBusy). The two
	// senders set it (sendNotificationWithin, tryNotificationWithin), and the
	// close that follows takes it: that close MUST NOT wait for the write path
	// a second time (closeConnWithin).
	notifyMetBusyPath atomic.Bool

	// socketClosed names the connection one close has claimed (claimSocket):
	// its socket is closed, or is being flushed and closed under the write
	// path, while s.conn still names it because the fields can be cleared only
	// under writeMu. Every other close of the same connection reads it,
	// closes nothing and reports no held path, and waits no longer than
	// closeClaimWait for the claimant to finish (socketClaim.done). Such a
	// close still writes the line of a NOTIFICATION that found the path busy
	// when it holds that mark (reportUnsentNotification). It is keyed on the connection,
	// never on the session: an unsealed Session is used again for a second
	// connection (a passive peer's Run and Accept). Cleared with the fields.
	socketClosed atomic.Pointer[socketClaim]

	// writePathHeldReported records that a close of this session met a held
	// write path and reported it (reportWritePathHeld). The session end reads
	// it through leaveCause, so that close raises no second event. It is never
	// cleared: a Peer runs one Session per session end.
	writePathHeldReported atomic.Bool

	// onMessageReceived delivers semantically validated messages, including
	// synthetic withdrawals. It is not a wire-observation boundary.
	onMessageReceived MessageCallback

	// onWireMessage borrows original complete packets synchronously. The callback
	// MUST NOT retain bytes or reenter writes; it is independent of semantic delivery.
	onWireMessage func([]byte, bgpctx.ContextID, bool, *sessionTransport)

	// egressRouteFilter, when non-nil, runs the peer's export filter chain on an
	// outbound route UPDATE body just before it is written (writeUpdate /
	// SendAnnounce). Returns suppress=true to omit the main route, or an override
	// body to write instead, and follow, owned source withdrawals written before
	// that body even when it is suppressed. These cover accepted subset removals
	// and the other family's withdrawal of a two-family withdraw verdict.
	// Set by Peer (capturing the reactor) so originated and
	// injected routes, and the bgp-rs `update text` re-advertisement, honor export
	// filters like forwarded ones. EORs and the forwarded path
	// (writeRawUpdateBody) do not call it, and neither does the bgp-adj-rib-in
	// stored-route replay, which is filtered in forwardUpdateCore.
	egressRouteFilter func(body []byte) (suppress bool, override []byte, follow [][]byte)

	// egressFinalAccepts reads the atomically published forwarding facts, falling
	// back to the locked peer policy before those facts exist. The writer MUST
	// check it even for pre-filtered routes under writeMu. Reload publishes first,
	// then joins writeMu before snapshotting withdrawals, without holding p.mu.
	egressFinalAccepts func(filterapi.ExportKind) bool

	// policyTeardownPending, when non-nil, queues a NOTIFICATION + session close
	// requested by the import policy filter chain (e.g. filter_family tear-down).
	// Set on the session read goroutine inside the onMessageReceived callback;
	// honored in session_read after the callback, before the normal UPDATE FSM
	// event. Accessed only from the session read goroutine — no lock.
	policyTeardownPending *policyTeardownRequest

	// advertised says an UPDATE that makes a destination reachable has been
	// written on THIS connection.
	//
	// RFC 4271 Section 4.3 identifies a withdrawn route by its destination,
	// "which unambiguously identifies the route in the context of the BGP
	// speaker - BGP speaker connection to which it has been previously
	// advertised". A withdrawal sent before this connection advertised anything
	// names no route, so the API rail declines to write one
	// (withdrawBatchFromPeers) and says which peer it declined for.
	//
	// It lives on the Session rather than on the Peer because the connection is
	// the unit the section names, so a new connection starts unset with nothing
	// to clear. It is set at the three points a message reaches the socket --
	// writeUpdateGated, writeRawUpdateBody and SendAnnounce -- so a route the
	// RIB forwarded arms it exactly as an API announce does.
	//
	// An End-of-RIB and a pure withdrawal leave it alone: neither makes a
	// destination reachable (RFC 4724 Section 2).
	advertised atomic.Bool

	// receivedRoute records that the peer announced at least one route on this
	// connection. The read goroutine sets it (noteReceivedRoute); a config
	// reload reads it from its own goroutine to decide whether a consumer newly
	// fed this peer's routes has anything to catch up on (feedCatchUp). A
	// withdrawal or an End-of-RIB leaves it alone, because neither leaves a
	// route for a consumer to hold.
	receivedRoute atomic.Bool

	// recvCtxID is the encoding context for received messages.
	// Set by Peer after capability negotiation for zero-copy WireUpdate creation.
	recvCtxID bgpctx.ContextID

	// sendCtxID is the encoding context for sent messages.
	// Set by Peer after capability negotiation for AttrsWire creation in callbacks.
	// All reads and writes MUST hold writeMu, including context publication.
	// The context cannot change between a transport write and its callbacks.
	sendCtxID bgpctx.ContextID

	// wireWriter is the observer of this connection's accepted outbound bytes.
	// Assigned under writeMu and mu (connectionEstablished), so a reader holds
	// either. Its context is atomic, for a reader that holds mu alone
	// (forwardRefusalContext).
	wireWriter *observedBGPWriter

	// sentMeta holds route metadata for the current forward pool write operation.
	// Lifecycle: set per-item by fwdBatchHandler, read by writeRawUpdateBody/writeUpdate
	// within the same writeMu critical section, cleared to nil by defer on all exit paths.
	// MUST NOT be read outside writeMu. Zero-value (nil) for non-forward writes.
	sentMeta map[string]any

	// sentSourcePeerStr holds the source peer address string for the current
	// forward pool write. Set alongside sentMeta by fwdBatchHandler. Used by
	// sent event callbacks for ribOut stale-scoping without map allocation.
	sentSourcePeerStr string
	// Original received generation for forwarded advertisements. Guarded
	// by writeMu with sentSourcePeerStr; zero for non-forwarded messages.
	sentSourceMessageID uint64
	// Forward authority and pending actual writes, all guarded by writeMu.
	sentAIGPOrigin   sendOrigin
	sentAIGPRevision uint64
	// Set only by applyFactsAIGP's unavailable-cost withdrawal, never by policy.
	sentAIGPCostWithheld bool

	aigpReactor *Reactor
	aigpPeer    *Peer // The Peer this session writes for, nil for a session no Peer runs.
	aigpPending []aigpAdvertisement

	// fwdDirty tracks destination sessions with unflushed writes from the RS
	// fast path (tryDirectWriteNoFlush). Flushed by flushFwdDirty when the
	// source bufReader has no more data. Only accessed from this session's
	// read goroutine -- no synchronization needed.
	fwdDirty []fwdDirtyTarget

	// sourceID identifies the peer in the source registry.
	// Set by Peer at creation time.
	sourceID source.SourceID

	// vrfDevice is the Linux VRF device to bind outbound TCP sockets to
	// (SO_BINDTODEVICE), empty for the default network instance.
	vrfDevice string

	// pluginCapabilityGetter captures the raw declarations and their wire
	// capabilities from one injector read. Set by Peer before the session runs.
	pluginCapabilityGetter func() pluginCapabilitySnapshot

	// settingsSnapshot reads OPEN inputs under the owning Peer's lock. It is
	// installed before TCP starts; prepareOpen retains that immutable result.
	// A standalone Session has no getter and no concurrent settings writer.
	settingsSnapshot func() *PeerSettings

	// asMigrationFallback points at the owning Peer's RFC 7705 Section 4.2 fallback flag,
	// which outlives this Session because it decides what the NEXT connection opens with
	// (Peer.asMigrationFallback, peer.go). buildOpen reads it through openLocalAS and
	// handleNotification sets it through noteASMigrationRejection.
	//
	// It is nil for a Session no Peer owns, which is what a test builds with NewSession.
	// That is the mechanism's initial state rather than a missing answer: no peer has
	// answered Bad Peer AS to a session that never connected, so the local AS is what
	// Section 4.2 asks ze to send.
	asMigrationFallback *atomic.Bool

	// pluginFamiliesGetter retrieves families from plugins that declared decode.
	// Used to auto-add Multiprotocol capabilities for plugin-provided families.
	// Set by Peer to link to plugin.Server registry.
	pluginFamiliesGetter func() []string

	// openValidator is called during OPEN processing to let plugins validate the OPEN pair.
	// Returns nil to accept, or an OpenValidationError to reject with NOTIFICATION.
	// Set by Peer to link to Server.BroadcastValidateOpen().
	openValidator func(peerAddr string, local, remote *message.Open) error

	// done is closed when the Run loop exits.
	done chan struct{}

	// prefixCounts tracks received prefix count per family for prefix limit enforcement.
	// Always initialized in NewSession, regardless of whether PrefixMaximum is
	// configured: without limits the tally still feeds route-count anomaly detection.
	// Only accessed from session's read goroutine (no synchronization needed).
	prefixCounts *prefixCounts

	// prefixExceeded keeps the limit decision before a refused UPDATE can roll
	// back its count. The teardown error hands it to the peer's reconnect logic.
	// Only the session read goroutine accesses it.
	prefixExceeded prefixLimitError

	// prefixSetJournal records the changes one UPDATE makes to the received
	// route set of each family it names, every family keeping one, so a message
	// the prefix maximum refuses or drops can be undone whole
	// (applyPrefixSetSections, session_prefix_set.go). It is reused across
	// messages and holds views into the message payload only while that message
	// is being checked, on the session read goroutine like prefixCounts.
	prefixSetJournal []prefixSetChange

	// prefixSetWalk holds the state of the NLRI section being applied to a
	// family's received route set, and prefixSetVisit is the visitor that reads
	// it. Both are set up once in NewSession, because the visitor is handed to a
	// registered NLRI splitter through a func value and would otherwise be a
	// heap allocation for every section of every inbound UPDATE
	// (applyPrefixSetSection, session_prefix_set.go). Read goroutine only.
	prefixSetWalk  prefixSetWalk
	prefixSetVisit func(entry []byte) bool

	// prefixMetrics is a reference to reactor-level Prometheus prefix metrics.
	// Set by Peer in newSessionWithEpoch(). Nil when metrics are not enabled.
	prefixMetrics *reactorMetrics
	// prefixMetricsRetired points to the owning Peer's stopping flag so a
	// stopping session does not recreate retired prefix metric series after
	// Reactor.removalLocked deletes them. Nil for standalone sessions.
	prefixMetricsRetired *atomic.Bool
	// onPrefixMetricFamily records each emitted (family, mode) pair on the
	// owning Peer once per session for removal and cleanup retirement.
	// Only invoked from the session read goroutine.
	onPrefixMetricFamily func(family string, mode PrefixCountMode)
	// emittedPrefixMetrics caches (family, mode) pairs already reported via
	// onPrefixMetricFamily so the per-UPDATE read path takes no peer lock
	// after first emission. Only accessed from the session read goroutine.
	emittedPrefixMetrics map[prefixMetricKey]struct{}

	// typedNLRIKeyScratch is the route key scratch the typed NLRI pass
	// (typedNLRIEdit) hands nlritype.Retain, so deciding whether a malformed NLRI
	// can be withdrawn allocates nothing. Only the receive path reads it.
	typedNLRIKeyScratch [nlrisplit.PrefixKeyScratchSize]byte

	// typedNLRIHeld is the Peer's hold of the last well-formed generation of each
	// route key of a family whose recognizer judges the NLRI body
	// (nlritype.JudgesBody), so the treat-as-withdraw of a later malformed NLRI is
	// relayed by bytes a receiver can decode (session_validation_nlritype_held.go).
	// Set by Peer.newSession; a Session built without a Peer makes its own.
	typedNLRIHeld         *typedNLRIHeldRoutes
	negotiationEpoch      negotiationEpoch
	beforeNotification    func()
	onNotificationFailure func(error) bool
	// typedNLRIWalk is the reusable state of the hold's section walks. Only the
	// receive goroutine reads it; nil until the first walk.
	typedNLRIWalk *typedNLRIWalk
	// typedNLRIUpdate numbers the UPDATEs the typed NLRI pass judges on this
	// session, so a withdrawal can tell a key the same UPDATE announced.
	typedNLRIUpdate uint64

	// addrLabel caches settings.Address.String() to avoid per-message allocations.
	addrLabel string

	// asSetSendLog bounds the RFC 9774 Section 3 send-guard warning to one line per
	// wellKnownScanLogInterval for this peer (session_rfc9774.go). The zero value is ready.
	asSetSendLog wellKnownScanLog
	// asZeroSendLog bounds the RFC 7607 outbound refusal warning. Its zero
	// value is ready, independently of the AS_SET operator override.
	asZeroSendLog wellKnownScanLog
	// malformedAttrIndexLog bounds the Warn when a received UPDATE's attribute
	// section cannot be indexed in publishBase (session_validation.go). Zero
	// value is ready.
	malformedAttrIndexLog wellKnownScanLog

	// onNotifSent is called after every NOTIFICATION write attempt, with
	// delivered saying whether the write returned no error. A refused write
	// still ends the session, and RFC 9384 Section 4 asks for that reason in
	// operational state, so the hook fires for it too.
	// Set by Peer in runOnce() for the Prometheus notification counter and
	// the last-error record.
	onNotifSent func(code, subcode uint8, delivered bool)

	// onWriteBudgetExpired is called when a write budget expiry closes the
	// session (reportWriteBudgetExpiry). It runs under writeMu, so it MUST NOT
	// block and MUST NOT take the session's locks. Set by Peer in runOnce() for
	// the last-error record.
	onWriteBudgetExpired func()

	// onNotifRecv is called when a NOTIFICATION is received from the peer.
	// Set by Peer in runOnce() for Prometheus notification counter.
	onNotifRecv func(code, subcode uint8)

	// onDialFailure reports a failed outbound TCP dial before session setup.
	onDialFailure func(error)

	// onOpenSent is called after an OPEN message is sent.
	onOpenSent func()

	// onOpenRecv is called after an OPEN message is received.
	onOpenRecv func()

	// onRefreshRecv is called after a ROUTE-REFRESH message is received.
	onRefreshRecv func()

	// onRead is called after any successful message read.
	onRead func()

	// onWrite is called after any successful message write.
	onWrite func()

	// onNegotiated is called after capability negotiation completes.
	// Receives the negotiated hold time and keepalive in seconds.
	onNegotiated func(holdSec, keepaliveSec uint32)

	// Send Hold Timer (RFC 9687): detects when the local side cannot send.
	// sendHoldDeadline stores the UnixNano of the next expiry; 0 = not running.
	// Updated atomically after successful emission and flush (zero-alloc hot path).
	// A single timer checks expiry and reschedules if writes pushed it forward.
	sendHoldDeadline atomic.Int64
	// sendHoldArmed is the duration the timer was last armed with, in
	// nanoseconds. startSendHoldTimer computes it once per arming, so a flush
	// adds it to the clock and takes no lock. It has a meaning only while
	// sendHoldDeadline is non-zero, and in the expiry that follows.
	sendHoldArmed atomic.Int64
	sendHoldTimer clock.Timer
	sendHoldMu    sync.Mutex // protects sendHoldTimer start/stop lifecycle
	// sendHoldRetired seals the Send Hold Timer once the session is over
	// (retireSendHoldTimer). Guarded by sendHoldMu; startSendHoldTimer reads
	// it under that lock and arms nothing.
	sendHoldRetired bool

	// coalesce holds a pending IPv4 unicast UPDATE whose NLRIs may be extended
	// by subsequent UPDATEs with identical path attributes. Only used when
	// ze.bgp.reactor.coalesce=true. Accessed only from the read goroutine (no lock).
	coalesce        coalesceState
	coalesceEnabled bool

	// receivedType is the type of the message processMessage is handling, or
	// last handled, so a contained read-path panic names it (describeRead).
	// Accessed only from the read goroutine (no lock).
	receivedType msgtype.MessageType

	// panicFrame carries an owned copy of the offending wire frame captured by
	// finishReadBuffer on a read-path panic unwind (only when !*kept, before
	// returnReadBuffer recycles or poisons the slot). Stored atomically so
	// describeRead can swap it out without racing any other goroutine.
	// panicFrameSuppressed is set when an inner finishReadBuffer observed a
	// transferredReadBufferPanic (buffer already handed off), preventing an
	// enclosing readAndProcessCoalesced defer from misattributing an unrelated
	// outer packet as the panicking frame.
	panicFrame           atomic.Pointer[[]byte]
	panicFrameSuppressed atomic.Bool

	// readBufferStarved is set while the read loop waits for a read buffer
	// (awaitReadBuffer), so one wait episode logs once. Doctor reads the flag
	// concurrently with the read goroutine.
	readBufferStarved atomic.Bool

	// captureWriter is the immutable input installed before TCP, nil when
	// capture is disabled. A candidate records into a bounded pending input;
	// selection activates its file without replacing the reader's sink.
	captureWriter protocolCapture
	// captureProposal publishes the exact prepared identity to a factory input.
	// Installed before TCP; nil means no deferred capture header is owned by
	// this Session. prepareOpen MUST publish once before any OPEN reaches wire.
	captureProposal *captureProposalPublisher
}

// NewSession creates a new BGP session for a peer.
func NewSession(settings *PeerSettings) *Session {
	vrfDevice := canonicalInstance(settings.NetworkInstance)
	dialer := &network.RealDialer{Device: vrfDevice}
	if settings.LocalAddress.IsValid() {
		dialer.LocalAddr = &net.TCPAddr{IP: settings.LocalAddress.AsSlice(), Zone: settings.LocalAddress.Zone()}
	}
	if settings.MD5Key != "" {
		dialer.PeerAddr = settings.Address.AsSlice()
		dialer.MD5Key = settings.MD5Key
	}
	if settings.OutTTL != 0 {
		dialer.OutTTL = settings.OutTTL
	}

	sessionCtx, sessionCancel := context.WithCancel(context.Background())

	s := &Session{
		forwardCondition: new(forwardCondition),
		negotiationEpoch: localNegotiationEpoch{},
		settings:         settings,
		bfdOptIn:         func() *BFDSettings { return settings.BFD },
		fsm:              fsm.New(),
		timers:           fsm.NewTimers(),
		clock:            clock.RealClock{},
		dialer:           dialer,
		vrfDevice:        vrfDevice,
		writeBuf:         wire.NewSessionBuffer(false), // Start with 4096, resize if Extended Message
		errChan:          make(chan error, 2),          // Buffer 2: normal error + teardown
		done:             make(chan struct{}),
		initialSyncDone:  make(chan struct{}),
		sessionCtx:       sessionCtx,
		sessionCancel:    sessionCancel,
		prefixCounts:     newPrefixCounts(settings),
		coalesceEnabled:  coalesceEnabled(),
		addrLabel:        settings.Address.String(),
		nextHopLog:       new(nextHopLog),
		readLinkTables: func() linkTableRead {
			return readLinkTablesUnnumberedForInstance(settings.NetworkInstance)
		},
		// A session with no Peer (tests) has no worker to wake.
		wakeSenderRecheck: func() {},
	}
	s.connectionID = nextMsgID()
	s.initialReplay.Store(s.connectionID)

	// The installed-mode prefix visitor is bound here, once for the session,
	// rather than for each NLRI section it walks.
	s.prefixSetWalk.session = s
	s.prefixSetVisit = s.prefixSetWalk.visit

	// Configure FSM connection mode: passive if active bit is NOT set.
	s.fsm.SetPassive(!settings.Connection.IsActive())

	// Wire FSM to the session timers so the FSM handler for RFC 4271
	// Events 26/27 can restart the HoldTimer directly, per §8.2.2.
	s.fsm.SetTimers(s.timers)

	// Configure timers.
	s.timers.SetHoldTime(settings.ReceiveHoldTime)
	s.timers.SetKeepaliveTime(settings.KeepaliveTime)
	s.timers.SetDelayOpenTime(settings.DelayOpen)
	s.timers.OnDelayOpenTimerExpires(s.delayOpenExpired)

	// Wire up timer callbacks.
	s.timers.OnHoldTimerExpires(func() {
		// Serialize the expiry with a strict OPEN entry or BFD release:
		// a release must not send KEEPALIVE after this timer committed Idle.
		s.openMu.Lock()
		defer s.unlockOpen()
		// RFC 4271 Section 8.2.2: Event10 has one action owner, including
		// admission that observes its expired deadline before this callback.
		s.holdTimerExpiredLocked()
	})

	s.timers.OnKeepaliveTimerExpires(func() {
		// RFC 4271 Section 8.2.2: Event 11 (KeepaliveTimer_Expires)
		// "sends a KEEPALIVE message" — fire the FSM event first, then send.
		s.logFSMEvent(fsm.EventKeepaliveTimerExpires)

		// A read lock: this callback only reads the connection.
		s.mu.RLock()
		conn := s.conn
		s.mu.RUnlock()

		// The KEEPALIVE waits for the write path no longer than the control
		// budget (writeMessageWithin). When another writer kept it that long
		// the send answers errWritePathBusy and this callback gives up: the
		// session is not retired by it, and a timer that keeps firing behind a
		// stuck writer parks a bounded number of goroutines, never one more
		// per fire for good.
		if conn != nil {
			// refuse-by-default: guards Session.sendKeepalive -- a busy write path or closed socket is handled by write-budget expiry and session teardown
			if err := s.sendKeepalive(conn); err != nil {
				sessionLogger().Debug("keepalive send failed", "peer", s.settings.Address, "error", err)
			}
		}
	})

	return s
}

// nowUnixNano reads the session's injected clock (or the real clock for
// zero-value test sessions) so rate-limit windows honor simulated time.
func (s *Session) nowUnixNano() int64 {
	c := s.clock
	if c == nil {
		c = clock.RealClock{}
	}
	return c.Now().UnixNano()
}

// peerAddrLabel returns the cached peer address string for logs and report-bus
// subjects, falling back to settings.Address for struct-literal test sessions.
func (s *Session) peerAddrLabel() string {
	if s.addrLabel != "" {
		return s.addrLabel
	}
	if s.settings != nil && s.settings.Address.IsValid() {
		return s.settings.Address.String()
	}
	return "unknown-peer"
}

// networkInstanceLabel returns the Prometheus network_instance label for s
// ("default" for the default instance, or the VRF name).
func (s *Session) networkInstanceLabel() string {
	if s != nil && s.settings != nil {
		return metricInstanceLabel(s.settings.NetworkInstance)
	}
	return metricInstanceLabel("")
}

// SetClock sets the clock used for deadline and sleep operations.
// Must be called before Run.
func (s *Session) SetClock(c clock.Clock) {
	s.clock = c
	s.timers.SetClock(c)
}

// SetDialer sets the dialer used for outbound connections.
// Must be called before Connect.
func (s *Session) SetDialer(d network.Dialer) {
	if rd, ok := d.(*network.RealDialer); ok {
		s.dialer = s.mergedRealDialer(rd)
		return
	}
	s.dialer = d
}

func (s *Session) mergedRealDialer(base *network.RealDialer) *network.RealDialer {
	merged := *base
	if s.vrfDevice != "" {
		merged.Device = s.vrfDevice
	} else if s.settings != nil {
		if dev := canonicalInstance(s.settings.NetworkInstance); dev != "" {
			merged.Device = dev
		}
	}
	if s.settings.LocalAddress.IsValid() {
		merged.LocalAddr = &net.TCPAddr{IP: s.settings.LocalAddress.AsSlice(), Zone: s.settings.LocalAddress.Zone()}
	}
	if s.settings.MD5Key != "" {
		merged.PeerAddr = s.settings.Address.AsSlice()
		merged.MD5Key = s.settings.MD5Key
	}
	if s.settings.OutTTL != 0 {
		merged.OutTTL = s.settings.OutTTL
	}
	return &merged
}

// State returns the current FSM state.
func (s *Session) State() fsm.State {
	return s.fsm.State()
}

// Conn returns the current connection (nil if not connected).
func (s *Session) Conn() net.Conn {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conn
}

// Done returns a channel that is closed when the session Run loop exits.
func (s *Session) Done() <-chan struct{} {
	return s.done
}

// The three values of Session.initialSyncStart.
const (
	syncLatchNotStarted int32 = iota // no sync goroutine was started for the session
	syncLatchStarted                 // one was started; initialSyncDone closes when it returns
	syncLatchEnded                   // the session ended; no sync goroutine starts any more
)

// claimInitialSyncStart moves the start latch from not started to started, and
// reports whether this caller won it. The winner, and only the winner, MUST run
// the session's initial sync on a goroutine that closes initialSyncDone as its
// last action (Peer.runInitialSync). A second start of the same session, or a
// start after the session ended, loses and MUST spawn nothing. Safe for
// concurrent use.
//
// RFC 4724 Section 4: "The End-of-RIB marker MUST be sent by a BGP speaker to
// its peer once it completes the initial routing update (including the case
// when there is no update to send) for an address family after the BGP session
// is established." One sync per session is what makes the marker this
// session's own: a second goroutine for the session, or a late one started for
// an ended session, could write a marker ahead of the routes it claims to end.
func (s *Session) claimInitialSyncStart() bool {
	return s.initialSyncStart.CompareAndSwap(syncLatchNotStarted, syncLatchStarted)
}

// endInitialSync moves the start latch to ended and, when a sync goroutine was
// started for this session, waits until that goroutine has returned. After it
// returns, nothing of this session's initial sync runs and none will start.
//
// MUST be called once, by the runOnce session-end defer, after sessionDown and
// before the End-of-RIB claims are reset and p.session is cleared. MUST NOT be
// called with p.mu, p.staticMu or the session's writeMu held: the sync goroutine
// takes all three on its way out.
func (s *Session) endInitialSync() {
	if s.initialSyncStart.Swap(syncLatchEnded) != syncLatchStarted {
		return
	}
	<-s.initialSyncDone
}

// initialSyncEnded reports whether the session-end defer has ended this
// session's initial sync (endInitialSync). A sync goroutine reads it to tell
// that its own session is gone while p.session still names it, during the
// join. Safe for concurrent use.
func (s *Session) initialSyncEnded() bool {
	return s.initialSyncStart.Load() == syncLatchEnded
}

// Negotiated returns the negotiated capabilities (nil until OPENCONFIRM).
func (s *Session) Negotiated() *capability.Negotiated {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.negotiated
}

// negotiatedPeerASNoWait answers the peer AS the negotiation resolved, zero
// when none is published yet, without ever waiting on s.mu. A sent event names
// the peer's AS on the write path, which this read never holds up.
//
// negotiateWith publishes the AS in negotiatedPeerAS beside s.negotiated, and
// that is the answer whenever it is set. A session whose negotiated state was
// installed without negotiateWith has only the field, which is read when s.mu
// is free at this instant; when it is not, the answer is zero, which the
// caller reports as an AS not resolved yet.
func (s *Session) negotiatedPeerASNoWait() uint32 {
	if peerAS := s.negotiatedPeerAS.Load(); peerAS != 0 {
		return peerAS
	}
	if s.mu.TryRLock() {
		defer s.mu.RUnlock()
		if s.negotiated != nil {
			return s.negotiated.PeerASN
		}
	}
	return 0
}

// setRecvCtxID sets the encoding context ID for received messages.
// Called by Peer after capability negotiation for zero-copy WireUpdate creation.
func (s *Session) setRecvCtxID(ctxID bgpctx.ContextID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recvCtxID = ctxID
}

// setSendCtxID sets the encoding context ID for sent messages.
// Called by Peer after capability negotiation for AttrsWire creation in callbacks.
// Takes writeMu alone, the guard of sendCtxID, and waits for the writer that
// holds it through its callbacks. The caller MUST hold neither s.mu, r.mu nor
// p.mu: such a callback can want each of them.
func (s *Session) setSendCtxID(ctxID bgpctx.ContextID) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.sendCtxID = ctxID
	if s.wireWriter != nil {
		s.wireWriter.context.Store(uint32(ctxID))
	}
}

// SetMessageCallback installs the per-message delivery callback. Peer's shared
// Session factory assigns the same field; this is the exported seam for a harness
// that drives a session without a Peer, which is what `le test replay` does
// (internal/test/cli/cmd_replay.go). Set it before the read loop starts.
func (s *Session) SetMessageCallback(cb MessageCallback) {
	s.onMessageReceived = cb
}

// SetSourceID sets the source ID identifying this peer.
// Called by Peer at creation time.
func (s *Session) SetSourceID(id source.SourceID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceID = id
}

// setPluginFamiliesGetter sets the callback for retrieving plugin decode families.
// Called by Peer at creation time to link to plugin.Server registry.
// Used to auto-add Multiprotocol capabilities for families that plugins can decode.
func (s *Session) setPluginFamiliesGetter(getter func() []string) {
	s.pluginFamiliesGetter = getter
}

// setOpenValidator sets the callback for validating OPEN message pairs.
// Called by Peer at creation time to link to Server.BroadcastValidateOpen().
// Plugins that register WantsValidateOpen will be consulted during OPEN processing.
func (s *Session) setOpenValidator(validator func(string, *message.Open, *message.Open) error) {
	s.openValidator = validator
}

// getReadBuffer gets an appropriately-sized buffer from pool.
// Uses the 64K pool only after our OPEN advertises extended receive permission.
func (s *Session) getReadBuffer() BufHandle {
	if s.extendedMessage {
		return bufMuxExt.Get()
	}
	return bufMuxStd.Get()
}

// returnReadBuffer returns buffer to the appropriate multiplexer.
func (s *Session) returnReadBuffer(h BufHandle) {
	returnReadBuffer(h)
}

// peerAdvertisedGRFamilies reports whether the peer's OPEN carried a Graceful
// Restart Capability with one or more AFI/SAFI tuples.
// RFC 4724 Section 5: "if the Graceful Restart Capability with one or more
// AFIs/SAFIs has been received for the session".
func (s *Session) peerAdvertisedGRFamilies() bool {
	neg := s.Negotiated()
	if neg == nil {
		return false
	}
	if neg.GracefulRestart == nil {
		return false
	}
	return len(neg.GracefulRestart.Families) > 0
}

// detectCollision checks if an incoming connection causes a collision.
// RFC 4271 §6.8 - BGP Connection Collision Detection.
// RFC 4724 §4.2 & §5 - Graceful Restart collision override on Established sessions.
//
// Returns (shouldAccept, shouldCloseExisting):
//   - shouldAccept: true if the new connection should be accepted
//   - shouldCloseExisting: true if the existing connection should be closed
//
// The collision resolution algorithm:
//   - ESTABLISHED: if peer advertised GR with one or more AFIs/SAFIs, accept new
//     and close existing without NOTIFICATION (RFC 4724 §4.2, §5); otherwise
//     always reject new connection (RFC 4271 §6.8)
//   - OPENCONFIRM: compare BGP IDs as uint32
//   - If local_id < remote_id: accept new, close existing
//   - If local_id >= remote_id: reject new, keep existing
//   - Other states: accept new (no collision detection possible)
func (s *Session) detectCollision(remoteBGPID uint32) (shouldAccept, shouldCloseExisting bool) {
	state := s.fsm.State()

	switch state {
	case fsm.StateEstablished:
		// RFC 4724 Section 4.2: "In case it does not detect the termination of the old TCP session and still considers the BGP session as being established, it MUST treat the subsequent open connection from the peer as an indication of the termination of the old TCP session and act accordingly (when the Graceful Restart Capability has been received from the peer)."
		if s.peerAdvertisedGRFamilies() {
			return true, true
		}
		// RFC 4271 §6.8: "collision with existing BGP connection that is in
		// the Established state causes closing of the newly created connection"
		return false, false

	case fsm.StateOpenConfirm:
		// RFC 4271 §6.8: "Upon receipt of an OPEN message, the local system
		// MUST examine all of its connections that are in the OpenConfirm state"
		s.mu.RLock()
		proposal := s.proposal
		peerOpen := s.peerOpen
		s.mu.RUnlock()
		if proposal == nil {
			return false, false
		}
		localID := proposal.message.BGPIdentifier

		// RFC 4271 §6.8: "Comparing BGP Identifiers is done by converting them
		// to host byte order and treating them as 4-octet unsigned integers"
		if localID < remoteBGPID {
			// RFC 4271 §6.8: "If the value of the local BGP Identifier is less
			// than the remote one, the local system closes the BGP connection
			// that already exists and accepts the BGP connection initiated by
			// the remote system"
			return true, true
		}

		if localID == remoteBGPID {
			// RFC 6286 §2.3: "If the BGP Identifiers of the peers involved in the
			// connection collision are identical, then the connection initiated by
			// the BGP speaker with the larger AS number is preserved."
			//
			// The pending connection is the one the remote initiated (it arrived
			// on our listener); the existing session is the one we initiated. So
			// the remote's connection is preserved exactly when its AS is larger.
			//
			// The incoming Session validates its OPEN before arbitration, so
			// validateOpenIdentifier already rejects an internal peer that
			// presents this speaker's identifier. The comparison remains
			// defined for equal AS numbers: it preserves the existing connection.
			// The prepared owner supplies both AS inputs. A dynamic peer still
			// has configured AS zero here; judgedPeerAS uses this connection's
			// received OPEN under the same ASN4 offer admission already judged.
			preserveRemote := proposal.judgedPeerAS(peerOpen) > proposal.settings.LocalAS
			return preserveRemote, preserveRemote
		}
		// RFC 4271 §6.8: "Otherwise, the local system closes the newly created
		// BGP connection and continues to use the existing one"
		return false, false

	case fsm.StateConnect, fsm.StateActive:
		// No identifier comparison before OPEN (RFC 4271 Section 6.8).
		// An inbound OPEN supersedes an OPEN-less held connection.
		return true, s.timers.IsDelayOpenTimerRunning()
	case fsm.StateIdle, fsm.StateOpenSent:
		// RFC 4271 §6.8: "a connection collision cannot be detected with
		// connections that are in Idle, Connect, or Active states"
		// OpenSent MAY detect if BGP ID known by other means - we don't implement this
		return true, false
	default:
		panic("BUG: invalid session collision state")
	}
}

// Start triggers the ManualStart event to begin the connection process.
//
// RFC 4271 Section 8.2.2, Idle + Event 1: this also sets the
// ConnectRetryCounter to zero. Only the operator's start belongs here; the
// peer reconnect loop uses startAutomatic after a cycle reached Established
// and startDamped after a failed attempt, preserving its retry history
// (peer_run.go, runOnce).
func (s *Session) Start() error {
	return s.fsm.Event(fsm.EventManualStart)
}

// startAutomatic triggers RFC 4271 Event 3 (AutomaticStart) for a connection
// cycle that follows a cycle which reached Established. It reaches Connect
// (or Active, when passive) exactly as Start does, and like Start it sets the
// ConnectRetryCounter to zero: §8.2.2 gives Events 1 and 3 one action list.
func (s *Session) startAutomatic() error {
	// RFC 4271 Section 8.2.2
	return s.fsm.Event(fsm.EventAutomaticStart)
}

// startDamped triggers RFC 4271 Event 6
// (AutomaticStart_with_DampPeerOscillations) to begin a connection cycle that
// the peer-level exponential backoff already delayed. It reaches Connect (or
// Active, when passive) exactly as Start does, and deliberately leaves the
// ConnectRetryCounter alone: §8.2.2 gives Event 6 no action list.
func (s *Session) startDamped() error {
	return s.fsm.Event(fsm.EventAutomaticStartWithDampPeerOscillations)
}

// SetConnectRetryCounter hands the peer's RFC 4271 Section 8
// ConnectRetryCounter to this session's FSM, so the §8.2.2 handlers can apply
// that section's increment and zero clauses to a value that outlives the
// session. Call it before Start.
func (s *Session) SetConnectRetryCounter(c *fsm.ConnectRetryCounter) {
	s.fsm.SetConnectRetryCounter(c)
}

// Stop triggers the ManualStop event.
func (s *Session) Stop() error {
	s.timers.StopAll()
	return s.fsm.Event(fsm.EventManualStop)
}

// ErrTeardown is returned when the session is torn down via API.
var ErrTeardown = errors.New("session teardown")

// ErrPolicyTeardown is returned when an import policy filter asked for the
// session to be torn down (e.g. filter_family). Deliberately DISTINCT from
// ErrTeardown: peer_run.go classifies ErrTeardown as an immediate reconnect,
// and a peer whose UPDATE tripped the filter typically re-offends on the first
// UPDATE of the next session, which turns immediate reconnect into a
// NOTIFICATION storm. This sentinel falls through to the exponential-backoff
// arm instead (spec-fixit-bgp-session-fsm-lifecycle D-7, resolved Q-4).
var ErrPolicyTeardown = errors.New("session teardown requested by import policy")

// logNotifyErr sends a NOTIFICATION and logs if the send fails.
// Used on error/shutdown paths where the connection may already be dead.
// It waits for the write path no longer than the control budget, and a wait
// that ran out tells the close that follows (sendNotificationWithin), so every
// caller that sends and then closes is bounded with no edit of its own.
func (s *Session) logNotifyErr(conn net.Conn, code message.NotifyErrorCode, subcode uint8, data []byte) {
	s.logNotifyOutcome(code, subcode, s.sendNotification(conn, code, subcode, data))
}

// logNotifyErrWithin is logNotifyErr with the deadline chosen by the caller.
// The Send Hold Timer expiry passes holdExpiryNotifyDeadline: its writer is
// stuck by definition, so it does not give it the control budget.
func (s *Session) logNotifyErrWithin(conn net.Conn, code message.NotifyErrorCode, subcode uint8, data []byte, deadline time.Duration) {
	s.logNotifyOutcome(code, subcode, s.sendNotificationWithin(conn, code, subcode, data, deadline))
}

// logNotifyOutcome logs a NOTIFICATION that could not be sent; err is the
// answer of its send, nil when it went out.
//
// A busy write path is not logged here, as ceaseAfterPanic does not log it:
// the sender left its mark (notifyMetBusyPath), and the close that follows
// logs at ERROR, under its own code, that no NOTIFICATION was sent
// (reportWritePathHeld). That close writes the line whether it closes the
// socket itself or finds that another close of the connection did
// (reportUnsentNotification). That line is the record, so one fact is logged
// once.
// Every caller closes the connection after the send.
func (s *Session) logNotifyOutcome(code message.NotifyErrorCode, subcode uint8, err error) {
	if err != nil && s.onNotificationFailure != nil {
		if s.onNotificationFailure(err) {
			return
		}
	}
	if errors.Is(err, errWritePathBusy) {
		return
	}
	if err != nil {
		// Same LEVEL and same rendering as the success WARN in session_write.go. A
		// send that failed is the worse news of the two -- the session is ending and
		// the peer was never told why -- so an operator at the default level who sees
		// every "notification sent" must not have this one hidden below it
		// (ai/rules/cli.md). At most one per teardown, the same as the success line.
		sessionLogger().Warn("notification send failed",
			"peer", s.settings.Address,
			"notify-code", code, "subcode", notifySubcodeValue(code, subcode),
			"code", codeDoctorBGPSessionDropped,
			"error", err,
		)
	}
}

// policyTeardownRequest carries a NOTIFICATION code/subcode for a deferred
// session teardown requested by a policy filter (honored in session_read).
type policyTeardownRequest struct {
	code    message.NotifyErrorCode
	subcode uint8
}

// requestPolicyTeardown queues a NOTIFICATION + session close to run after the
// current received UPDATE's filter chain (honored in session_read, before
// the normal UPDATE FSM event). Called on the session read goroutine from the import policy
// filter chain (notifyMessageReceiver via onMessageReceived). The first request
// for a given UPDATE wins.
func (s *Session) requestPolicyTeardown(code message.NotifyErrorCode, subcode uint8) {
	if s.policyTeardownPending == nil {
		s.policyTeardownPending = &policyTeardownRequest{code: code, subcode: subcode}
	}
}

// takePolicyTeardown returns and clears any pending policy teardown request.
// Called on the session read goroutine after the onMessageReceived callback.
func (s *Session) takePolicyTeardown() *policyTeardownRequest {
	req := s.policyTeardownPending
	s.policyTeardownPending = nil
	return req
}

// logFSMEvent fires an FSM event and logs if the transition fails.
// FSM transition failures on error paths indicate unexpected state.
// Callers MUST NOT hold s.mu: a transition callback may inspect the connection.
func (s *Session) logFSMEvent(event fsm.Event) {
	if err := s.fsm.Event(event); err != nil {
		sessionLogger().Warn("FSM event failed",
			"code", codeDoctorBGPSessionDropped,
			"peer", s.settings.Address,
			"event", event,
			"state", s.fsm.State(),
			"error", err,
		)
	}
}

// describeRead names the unit a contained read-task panic ended: the peer, and
// the message being processed when the read loop got that far. It runs on the
// goroutine that panicked, after the panic, and reads only the read goroutine's
// own field, the atomic panicFrame, and the immutable address.
func (s *Session) describeRead() taskguard.Context {
	described := taskguard.Context{Unit: s.settings.Address.String()}
	// Zero is "no message yet": RFC 4271 Section 4.1 assigns type codes from 1.
	if s.receivedType != 0 {
		described.MessageType = s.receivedType.String()
	}
	if pf := s.panicFrame.Swap(nil); pf != nil {
		described.RawFrame = *pf
	}
	s.panicFrameSuppressed.Store(false)
	return described
}

// describeCancel names the unit a contained cancel-goroutine panic ended. It
// reads only the immutable peer address and never touches read-goroutine
// fields (receivedType, panicFrame), avoiding cross-goroutine data races.
func (s *Session) describeCancel() taskguard.Context {
	return taskguard.Context{Unit: s.settings.Address.String()}
}

// Run is the main session loop. It processes messages until context is
// canceled or an error occurs.
//
// Uses close-on-cancel pattern: a cancel goroutine watches ctx.Done() and
// errChan, then closes the connection to unblock any pending io.ReadFull.
// This replaces the previous 100ms SetReadDeadline polling approach, providing
// instant cancellation response on all connection types (including net.Pipe).
//
// A panic in the read loop stops at the read task's boundary (bgpPanics), which
// is deferred after closeConn so it runs first, while the connection is still
// open: ceaseAfterPanic sends the peer a Cease / Unspecific, and Run returns
// the contained *taskguard.Panic, so runOnce's sessionDown and the run loop's
// backoff follow as for any session error. safeRunOnce stays the boundary for
// what runs outside Run (dial, OPEN setup).
func (s *Session) Run(ctx context.Context) (runErr error) {
	defer close(s.done)
	defer s.cancelSession()

	// When the read loop exits the session is finished, so retire its timers: no keepalive,
	// hold, or send-hold goroutine may outlive Run. The message-driven teardown paths
	// (handleConnectionClose, handleNotification, Close) already StopAll, but a plain
	// ctx-cancel exit does not — which would leave the PERIODIC keepalive timer firing after
	// the session is dead, its callback reading state (e.g. the package-global sessionLogger)
	// long after Run returned. The retire stops every timer, the Send Hold Timer included,
	// and seals them, so it is idempotent and a later arm is a no-op. Not a hot path (once
	// per session lifecycle). retireSessionTimers does not wait for an openMu holder; the
	// holder retires the timers when it releases, after its own action list.
	defer s.retireSessionTimers()

	// Same discipline for the CONNECTION: when the read loop exits, the TCP
	// connection is closed, whatever the exit path. Several error returns send
	// a NOTIFICATION and then return without closing — the OPEN unpack error
	// (session_handlers.go:87-91), the openValidator rejection (runOpenValidator
	// at session_open_validation.go:81-117, reached from session_handlers.go:139-141)
	// and the local-capability parse error (session_handlers.go:150-153) — and the
	// cancel goroutine exits on <-s.done without closing, so on those paths nothing
	// closed the socket at all. Per-site closeConn calls are the shape that produced
	// this bug class; one defer covers current and future exits. closeConn is
	// idempotent per connection (a connection no longer installed, or one whose
	// socket it already closed, is nothing to do), so the paths that already
	// close are unaffected (spec-fixit-bgp-session-fsm-lifecycle AC-7 / D-8).
	defer s.closeConn()

	// The read task's panic boundary, once per session and never per message.
	defer bgpPanics().read.Contain(s.describeRead, func(contained *taskguard.Panic) {
		s.ceaseAfterPanic()
		runErr = contained
	})

	// readStop is closed by the cancel goroutine once the session is closing,
	// so a read loop waiting for a buffer (awaitReadBuffer) leaves at once.
	readStop := make(chan struct{})

	// Cancel goroutine: watches for shutdown signals and closes the connection
	// to unblock ReadFull. Sets closeReason before closing so the read loop
	// can distinguish cancel from hold timer from teardown.
	go func() {
		// Its panic closes the connection, which unblocks the read loop.
		defer bgpPanics().cancel.Contain(s.describeCancel, func(*taskguard.Panic) { s.closeConn() })
		var reason error
		select {
		case <-ctx.Done():
			reason = ctx.Err()
		case err := <-s.errChan:
			reason = err
		case <-s.done:
			return // Run already exited, nothing to do.
		}
		s.setCloseReason(reason)
		s.closeConn()
		close(readStop) // Unblock a wait for a read buffer.
	}()

	defer s.resetCoalesce()

	if err := s.answerPendingOpen(); err != nil {
		return err
	}

	for {
		// Backpressure pause gate: if paused, block until resumed or shutdown.
		// Fast path: atomic load returns false, zero overhead when not paused.
		if s.paused.Load() {
			if err := s.waitForResume(ctx); err != nil {
				return err
			}
		}

		// Capture conn + bufReader atomically. connectionEstablished writes
		// both under s.mu.Lock(); we MUST read both under s.mu.RLock() to get
		// a consistent pair. Passing bufReader through readAndProcessMessage
		// as a parameter (rather than reading s.bufReader inside it) closes
		// the data race between this reader and the locked write in
		// connectionEstablished.
		s.mu.RLock()
		conn := s.conn
		bufReader := s.bufReader
		s.mu.RUnlock()

		if conn == nil {
			// No connection yet (waiting for Accept). Check for shutdown.
			if reason := s.closeReason.Load(); reason != nil {
				return *reason
			}
			// The next turn returns the close reason, or reads the connection
			// that arrived first (endUnconnected).
			if s.addressLost != nil && s.addressLost() {
				s.endUnconnected()
				continue
			}
			s.clock.Sleep(10 * time.Millisecond)
			continue
		}

		// A peer that is Established while Ze serves the BFD hold-down may send an
		// UPDATE. It stays in the reader until this session is Established too.
		err := s.awaitBFDHoldDownRelease(bufReader)

		// ReadFull blocks until data arrives or conn is closed by cancel goroutine.
		if err == nil {
			if s.coalesceEnabled {
				err = s.readAndProcessCoalesced(conn, bufReader)
			} else {
				err = s.readAndProcessMessage(conn, bufReader)
			}
		}

		// Flush RS fast path writes when no more source data is available.
		// bufReader.Buffered() == 0 is the natural batch boundary (same
		// signal used by UPDATE coalescing). On error, flush unconditionally
		// so data does not sit in destination bufWriters.
		if err != nil || bufReader.Buffered() == 0 {
			s.flushFwdDirty()
		}

		// A read buffer shortage is backpressure first: nothing was read
		// from the connection, so the loop waits for a buffer and reads the
		// same message then. The peer's TCP window fills meanwhile, which is
		// what slows it down. The wait has no bound of its own: only a close
		// or the hold timer ends the session meanwhile (awaitReadBuffer).
		if errors.Is(err, errReadBufferExhaustedPoolAtMaximum) {
			if waitErr := s.awaitReadBuffer(ctx, readStop); waitErr != nil {
				return waitErr
			}
			continue
		}
		if err == nil && s.readBufferStarved.Load() {
			s.readBufferStarved.Store(false)
			sessionLogger().Info("session read resumed: a read buffer is available again",
				"peer", s.settings.Address)
		}

		if err != nil {
			if errors.Is(err, ErrConnectionClosed) {
				if reason := s.closeReason.Load(); reason != nil {
					return *reason
				}
				return err
			}
			return err
		}
	}
}
