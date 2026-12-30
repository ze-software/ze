// Design: docs/architecture/core-design.md — BGP reactor event loop
// Detail: delivery.go — deliveryItem struct and batch drain
// Detail: peer_connection.go — peer TCP connection management
// Detail: peer_send.go — peer outbound message sending
// Detail: peer_initial_sync.go — initial route synchronization
// Detail: peer_rib_routes.go — RIB route extraction
// Detail: peer_static_routes.go — static route injection
// Detail: peer_stats.go — atomic message/route counters and uptime
// Detail: peer_run.go — peer run loop and session lifecycle
// Detail: routerid_unique.go — router-ID conflict detection
// Related: update_group.go — group join/leave keyed by sendCtxID

package reactor

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/source"
	"github.com/ze-software/ze/internal/core/syncutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// peerLogger is the peer subsystem logger (lazy initialization).
// Controlled by ze.log.bgp.peer environment variable.
var peerLogger = slogutil.LazyLoggerWithDesc("bgp.peer", "BGP peer lifecycle and FSM transitions")

// PeerState represents the high-level state of a peer.
type PeerState int32

const (
	// PeerStateStopped means the peer is not running.
	PeerStateStopped PeerState = iota
	// PeerStateConnecting means the peer is attempting to connect.
	PeerStateConnecting
	// PeerStatePassive means the peer is waiting for an incoming connection.
	PeerStatePassive
	// PeerStateEstablished means the BGP session is established.
	PeerStateEstablished
	// PeerStateIdleHold means the peer is deliberately down and is trying
	// nothing. Two holds wait for an operator: a prefix limit
	// stopped the session and the offending family asked for no reconnect
	// (ze-bgp-conf.yang, prefix reconnect never), or the peer is held
	// administratively down (the shutdown container or request peer disable,
	// peer_admin.go). A third ends by itself: an import filter waits for its
	// data (peer_readiness.go). It is distinct from PeerStateStopped, which
	// means the peer is not running at all.
	//
	// New values go at the END: plugin.PeerState mirrors this list and
	// PluginState converts by value (types_bgp.go).
	PeerStateIdleHold
)

// PeerState names, as PeerState.String() renders them. They reach an operator
// as the value of the ze_peer_state_transitions_total from and to labels, so
// peerStateNames (peer_stats.go) must list exactly this set for the metric
// cleanup to find every series a removed peer left behind.
const (
	peerStateNameStopped     = "stopped"
	peerStateNameConnecting  = "connecting"
	peerStateNamePassive     = "passive"
	peerStateNameEstablished = "established"
	peerStateNameIdleHold    = "idle-hold"
)

func (s PeerState) String() string {
	switch s {
	case PeerStateStopped:
		return peerStateNameStopped
	case PeerStateConnecting:
		return peerStateNameConnecting
	case PeerStatePassive:
		return peerStateNamePassive
	case PeerStateEstablished:
		return peerStateNameEstablished
	case PeerStateIdleHold:
		return peerStateNameIdleHold
	default:
		panic("BUG: invalid peer state")
	}
}

func (s PeerState) PluginState() plugin.PeerState {
	return plugin.PeerState(s)
}

// Default reconnect delays.
const (
	DefaultReconnectMin = 5 * time.Second
	DefaultReconnectMax = 60 * time.Second
)

// Next-hop resolution errors.
var (
	// ErrNextHopUnset is returned when RouteNextHop has zero-value policy.
	ErrNextHopUnset = errors.New("next-hop policy not set")

	// ErrNextHopSelfNoLocal is returned when Self policy is used but the
	// session holds no connected local endpoint a next hop can carry
	// (connectedLocalAddress).
	ErrNextHopSelfNoLocal = errors.New("next-hop self: the session has no local address")

	// ErrNextHopIncompatible is the cause of the operator error resolveNextHop
	// returns when the next hop (self or explicit) is incompatible with the
	// NLRI family and Extended Next Hop is not negotiated: nextHopIncompatible
	// wraps it with the families, the next hop and the fixes, so callers match
	// it with errors.Is.
	ErrNextHopIncompatible = errors.New("next-hop incompatible with family")

	// ErrNextHopLinkLocalOnly is returned when the next hop resolves to an IPv6
	// link-local address on a session that may not carry the 16-octet
	// Link-Local-only Next Hop field that address would produce
	// (draft-ietf-idr-linklocal-capability Sections 2, 3 and 5).
	ErrNextHopLinkLocalOnly = errors.New("next-hop link-local-only: capability 77 not negotiated for this family")
)

// PeerCallback is called when peer state changes.
type PeerCallback func(from, to PeerState)

// PeerOpType identifies the type of queued operation.
type PeerOpType int

const (
	PeerOpAnnounce PeerOpType = iota
	PeerOpWithdraw
	PeerOpTeardown
	PeerOpRefreshMarker
)

// peerOp represents a queued operation (announce, withdraw, teardown, or an
// Enhanced Route Refresh marker).
type peerOp struct {
	Type          PeerOpType
	Route         *rib.Route             // For PeerOpAnnounce
	NextHopPolicy bgptypes.NextHopPolicy // Resolve against the session that drains this announcement.
	Replay        bgptypes.ReplayKind    // Preserve the sent entry's origin when a refresh or drain replay is queued.
	// Admission is the accepted redistribution ID a PeerOpAnnounce was admitted
	// under, zero for every other announce. Retired is set under p.mu by the
	// queued withdrawal of the same ID and route (queueWithdrawBatch), and when the
	// participant whose route it is took it back and the queue was full
	// (retireQueuedVersions). Both drains drop a retired announce instead of
	// writing it.
	Admission            uint64 // For PeerOpAnnounce
	Retired              bool   // For PeerOpAnnounce
	AllowASSet           bool   // For PeerOpAnnounce: bridge-granted RFC 9774 AS_SET origination
	LegacyOriginFallback bool   // For PeerOpAnnounce: fallback around non-OriginIntake ordinary owner
	DirectOrigin         bool   // For PeerOpAnnounce: route tracked in reactor directOriginTable
	// Slots limits which slots a PeerOpAnnounce may take when a drain writes it: a
	// hand-back that waited MUST NOT replace a route sent since (fwdItem.slots).
	Slots slotLimit
	// Participant is the tracked participant whose route a PeerOpAnnounce carries, and
	// the zero value for every other announce (retireQueuedVersions).
	Participant plugin.SelectedOwner
	// Batch names the command call that queued a PeerOpAnnounce or a
	// PeerOpWithdraw beside the other NLRIs of its batch, all under one p.mu
	// hold (queueAnnounceBatch, queueWithdrawBatch), so a drain frames them in
	// one UPDATE as the direct write would have (queuedAnnounceRunLocked,
	// queuedWithdrawalRunLocked). Zero is a route queued on its own
	// (QueueAnnounce): it is framed alone. A withdrawal always carries one.
	Batch uint64 // For PeerOpAnnounce and PeerOpWithdraw
	// Withdrawal is the command a PeerOpWithdraw came from, so the drain frames
	// the same UPDATE the direct write would have (queuedWithdrawal), and Index
	// the position of the entry's NLRI in that command's NLRIs
	// (peerOp.withdrawnNLRI).
	Withdrawal *queuedWithdrawal // For PeerOpWithdraw
	Index      int               // For PeerOpWithdraw
	Notice     teardownNotice    // For PeerOpTeardown: the NOTIFICATION it sends

	// Automatic is set when the LOCAL SYSTEM chose this teardown rather than
	// the operator, so draining it raises RFC 4271 Event 8 (AutomaticStop)
	// instead of Event 2 (ManualStop). It has to survive the queue: the two
	// events differ on the ConnectRetryCounter (§8.2.2), and a teardown that
	// waited for End-of-RIB is not thereby an operator's decision.
	Automatic bool // For PeerOpTeardown

	// TeardownSession is the session a teardown ends, or nil for a peer-level
	// teardown that ends whichever session drains it. The queue outlives a
	// session, and a restart decided for one session must not end the next, so
	// the drain drops a teardown whose session is no longer the peer's.
	TeardownSession *Session // For PeerOpTeardown

	// Marker is a whole BoRR or EoRR ROUTE-REFRESH message, and MarkerSession
	// the session it was answered on. The queue outlives a session, and a
	// marker belongs to the refresh of the session that asked for it, so the
	// drain drops one whose session is no longer the peer's.
	Marker        []byte   // For PeerOpRefreshMarker
	MarkerSession *Session // For PeerOpRefreshMarker
}

// sessionTeardown routes a teardown to the Session method whose RFC 4271 stop
// event matches its origin. One call site would otherwise have to repeat the
// if/else at every drain point (peer_initial_sync.go has two).
func sessionTeardown(session *Session, notice teardownNotice, automatic bool) error {
	if automatic {
		if notice.subcode == message.NotifyCeaseOutOfResources {
			session.forwardCondition.tornDown.Store(true)
		}
		return session.teardownWith(notice, fsm.EventAutomaticStop)
	}
	return session.teardownWith(notice, fsm.EventManualStop)
}

// DefaultOpQueueSize is the default maximum number of operations that can be
// queued when the session is not established. Scaled up when the peer has
// prefix-maximum configured (one queue slot per expected prefix).
const DefaultOpQueueSize = 10000

const maxOpQueueSize = 2_000_000

func (settings *PeerSettings) operationQueueLimit() int {
	if settings.OpQueueSize != 0 {
		return int(min(settings.OpQueueSize, maxOpQueueSize)) //nolint:gosec // The queue cap fits in a 32-bit int.
	}
	limit := uint32(DefaultOpQueueSize)
	for _, maximum := range settings.PrefixMaximum {
		limit = max(limit, maximum)
	}
	return int(min(limit, maxOpQueueSize)) //nolint:gosec // The queue cap fits in a 32-bit int.
}

// Peer wraps a Session with reconnection logic.
//
// It manages the connection lifecycle in its own goroutine,
// automatically reconnecting on failure with exponential backoff.
//
// # Route Queuing Architecture
//
// The peer uses opQueue for ordering when session is not established.
// Maintains strict ordering of announce/withdraw/teardown operations.
// Processed on session establishment until a queued teardown ends the sync.
//
// When a route is announced:
//   - Session ESTABLISHED → sent immediately
//   - Session NOT ESTABLISHED → queued to opQueue
//
// On session establishment:
//  1. opQueue is processed in order until a teardown is encountered
//  2. Teardown sends EOR + NOTIFICATION and discards unsent queue items.
//
// Note: Route persistence across reconnects is delegated to external API programs.
// See capability contract for route-refresh handling.
type Peer struct {
	recoveryProviderMiss atomic.Bool // this source lost a withdrawal election
	settings             *PeerSettings
	resolvedPeerAS       atomic.Uint32 // Lock-free mirror of settings.PeerAS for publishDeliveryGraphLocked
	clock                clock.Clock
	dialer               network.Dialer
	session              *Session
	fsmStateGauge        metrics.Gauge // Protected by mu. Nil when the peer owns no series.
	filterWaitGauge      metrics.Gauge // Protected by mu. Nil when the peer owns no series.

	// defaultOriginateRefusalLog bounds the Warn for a default-originate route
	// the builder refuses to one line per second for this peer. The refusal
	// recurs on every session establishment, so a flapping peer would otherwise
	// repeat it at the flap rate. Zero value is ready; see peer_initial_sync.go.
	defaultOriginateRefusalLog wellKnownScanLog

	// openValidation is the last OPEN of this peer that was refused because a
	// plugin holding its OPEN policy could not be asked, for the bgp-runtime
	// doctor check; nil while the last validation was answered. See
	// recordOpenValidation (doctor_snapshot.go).
	refusals                    peerRefusals
	importHoldExpired           atomic.Bool
	asSetWithdrawn              atomic.Uint64
	openValidation              atomic.Pointer[openValidationSnapshot]
	openTooLarge                atomic.Pointer[OpenTooLargeError]
	establishedForwardCondition atomic.Pointer[forwardCondition]
	// releasedAfterRefusal marks a member that an accepted correction started
	// while another peer still blocked the global startup barrier. Under r.mu.
	releasedAfterRefusal bool

	// routeNotSentLog bounds the Warn for skipped static, queued, or plugin
	// routes to one line per second for this peer. Zero value is ready; see
	// peer_static_wire.go and peer_initial_sync.go.
	routeNotSentLog wellKnownScanLog
	// configuredRecipeEpoch advances whenever configured static/default/plugin
	// route recipes change on this peer so transactional refresh restores fail
	// closed if a configured recipe was removed or replaced.
	configuredRecipeEpoch atomic.Uint64

	// remoteRouterID is the peer's BGP Identifier from their OPEN message.
	// Set in validateOpen when OPEN is received, cleared on teardown.
	// Used by route reflection to set ORIGINATOR_ID (RFC 4456 Section 8).
	remoteRouterID atomic.Uint32

	// Negotiated capabilities: tracks which families are enabled.
	// Set when session transitions to Established, cleared on teardown.
	// Encoding details (AddPath, ExtNH, ASN4) live in sendCtx/recvCtx.
	// Uses atomic.Pointer for thread-safe access from multiple goroutines.
	negotiated atomic.Pointer[NegotiatedCapabilities]

	// Encoding contexts for this peer session.
	// Created at session establishment, cleared on teardown.
	// recvCtx is used when parsing routes FROM peer.
	// sendCtx is used when encoding routes TO peer.
	// sendCtx uses atomic.Pointer for lock-free reads from plugin dispatch goroutines
	// (e.g., WithdrawNLRIBatch via DirectBridge) that race with FSM teardown writes.
	recvCtx   *bgpctx.EncodingContext
	recvCtxID bgpctx.ContextID
	sendCtx   atomic.Pointer[bgpctx.EncodingContext]
	sendCtxID bgpctx.ContextID

	// updateGroupKey is the key under which this peer was registered in
	// the update group index. Stored here so Remove can find the correct
	// group even if sendCtxID has been cleared by clearEncodingContexts.
	// Zero value means not in any group.
	updateGroupKey GroupKey

	// Per-peer message and route counters for operational statistics.
	counters peerCounters

	// Negotiated timer values (set during OPEN exchange, cleared on teardown).
	negotiatedHoldTime      atomic.Uint32 // seconds
	negotiatedKeepaliveTime atomic.Uint32 // seconds

	state           atomic.Int32
	callback        PeerCallback
	messageCallback MessageCallback // Called when any BGP message is received
	history         *fsmHistory

	// Per-peer async delivery channel for received UPDATEs.
	// Created in runOnce() before session.Run(), closed after session exits.
	// nil means synchronous delivery (no channel configured).
	// Guarded by mu; message observers capture it with the Session pointer.
	deliverChan chan deliveryItem
	// One scalar publication frontier per delivery lifetime. Cold recovery
	// waits until accepted receive IDs reach plugin queues, without a hot lock.
	receivePublication atomic.Pointer[receivePublication]
	// sessionEndHooks holds nil outside tests: test seams that runOnce, its
	// delivery worker and its FSM callback read (peer_session_end.go).
	sessionEndHooks atomic.Pointer[sessionEndHooks]

	// validationForwardMu orders received and retained-route dispatch for this
	// source. Callers MUST hold it from eligibility lookup through FIFO enqueue.
	validationForwardMu sync.Mutex

	// forwardCached latches once this source uses validation or AIGP forwarding.
	// Later UPDATEs MUST use the same source FIFO, including attribute-free
	// withdrawals. Reconnect and settings reload MUST NOT clear this latch.
	forwardCached atomic.Bool

	// forwardGeneration fences delayed live forwards across sessions. Publishing
	// Established MUST advance it; receive snapshots MUST retain its value.
	// Only advanceForwardGeneration writes it, from forwardGenerationClock, so
	// a generation is ordered against every other Peer's too: departures and
	// exclusions compare generations by source address, and a Peer rebuilt
	// for an address (config remove and re-add, a dynamic peer re-created)
	// holds zero until its first session reaches Established, and that
	// session MUST be above every generation its predecessor stamped.
	forwardGeneration atomic.Uint64

	// sourcePolicyEpoch identifies the import-policy admission that owns received
	// routes. It survives ordinary reconnects and is unique across Peer lifetimes.
	// Only advanceSourcePolicyEpochLocked writes it; retained work MUST keep its original
	// value, but for an announcement that an aborted invalidation left valid (judgeWaited).
	sourcePolicyEpoch atomic.Uint64

	// sourcePolicyMu makes a change of the epoch, the window and sourcePolicyRestored
	// one step for judgeSourcePolicy. It is a leaf: nothing is called under it.
	sourcePolicyMu sync.Mutex

	// sourcePolicyRestored is the oldest epoch that the live one stands for, because
	// aborted invalidations put back the policy that admitted under it. Zero: the live
	// epoch stands for itself alone. Guarded by sourcePolicyMu.
	sourcePolicyRestored uint64

	// sourcePolicyWindow is the in-place import invalidation this source
	// holds open, nil when none: the epoch its apply issued and, once it
	// aborted, the epoch the abort issued. Only the coordinator writes it, under
	// sourcePolicyMu (source_policy_window.go); the final writer reads it to keep and to
	// re-admit released receipts (adjOutWrite.keepReleased, sentOwnerCurrent).
	sourcePolicyWindow atomic.Pointer[sourcePolicyWindow]

	// establishGate joins establishment to an import swap's admission
	// boundary (enterEstablished, swapImportFalling): a swap that removes the
	// last accepting import policy of a peer it finds not Established
	// publishes under it, and establishment waits it out before admitting.
	establishGate sync.Mutex

	// forwardRevocation fences this source's Adj-RIB-Out ownership across a
	// targeted down on a session that stays up (unbindProcesses), which moves no
	// generation. Every adj-out owner records it at write (adjOutPath.revocation);
	// an owner written before the advance is no longer current, so the
	// departure the down provokes owes its keys. A session loss MUST NOT advance
	// it: the generation already fences that, and AC-18 needs a reconnected
	// session's newer route to stay current against an old DOWN.
	forwardRevocation atomic.Uint64

	// owedRefused counts the bgp-rib replays (ROUTE-REFRESH, clear bgp rib
	// out, a drain replay) this destination's writer refused because the key
	// was owed to recovery. Monotonic and never reset; a reader takes the
	// delta between two loads. It lives on Peer because the Adj-RIB-Out is
	// reset per session.
	owedRefused atomic.Uint64

	// drainReadvertised, drainWithheld, and drainSentUntagged count NLRI
	// outcomes on graceful-shutdown drain writes toward this peer (written
	// under Session.writeMu, read atomically by RunStopDrain). Monotonic and
	// never reset; RunStopDrain takes the delta between two loads.
	drainReadvertised atomic.Uint64
	drainWithheld     atomic.Uint64
	drainSentUntagged atomic.Uint64

	// drainStdCommSuppressedLogged ensures the warning that standard
	// communities are suppressed toward an eBGP peer during drain is logged
	// at most once per peer.
	drainStdCommSuppressedLogged atomic.Bool

	// Reconnect configuration
	reconnectMin time.Duration
	reconnectMax time.Duration

	// prefixTeardownCount counts the prefix-limit teardowns since the last
	// stable session, and doubles the `reconnect timer` wait for each one.
	// Peer.run restarts it at zero after a session that stayed in Established
	// at least reconnectMax (cycleStayedEstablished), and when a cycle returns
	// no error. Read and written by the run goroutine only.
	prefixTeardownCount uint32

	// connectRetryCounter is RFC 4271 Section 8 mandatory session attribute 2:
	// "the number of times a BGP peer has tried to establish a peer session".
	// The FSM §8.2.2 handlers own every mutation; the Peer owns the VALUE,
	// because runOnce builds a new Session and a new FSM per cycle and the
	// counter has to outlive them to count them (see fsm.ConnectRetryCounter).
	// runOnce hands it to each cycle's FSM.
	connectRetryCounter fsm.ConnectRetryCounter

	// operatorStarted is false until StartWithContext has handed the first
	// connection cycle its RFC 4271 Event 1 (ManualStart). Later cycles get
	// Event 3 (AutomaticStart) or Event 6
	// (AutomaticStart_with_DampPeerOscillations) instead, chosen by
	// cycleReachedEstablished, so the §8.2.2 "sets ConnectRetryCounter to
	// zero" clause fires when the operator starts the peer or a session ran,
	// and not on every damped retry. Reset by
	// StartWithContext so stopping and restarting a peer is a fresh start.
	operatorStarted atomic.Bool

	// cycleReachedEstablished records that the connection cycle in progress
	// (or the one that just ended) reached Established. The FSM state callback
	// in runOnce sets it beside PeerStateEstablished; the next runOnce swaps it
	// to false before its start event and fires RFC 4271 Event 3
	// (AutomaticStart) when it was true, Event 6 when it was false. It is the
	// only input to that choice: the backoff delay cannot carry it, because
	// inboundNotify resets the delay without any session having run. Peer.run
	// also loads it, without a swap, between the cycle's end and the next
	// runOnce, for the stable-session restart of the backoff
	// (cycleStayedEstablished).
	cycleReachedEstablished atomic.Bool

	// stopping is set by Reactor.stop (reactor.go) on every peer BEFORE it
	// notifies them, by stopWithCease on one removed peer before its Cease (the
	// same window, for one peer), and by Reactor.cleanup for a run that its
	// caller's context ended, which had no stop. It closes the only window in which p.ctx says "keep
	// going" while the engine is already leaving. Stop has to notify first --
	// the cancel closes the sockets the NOTIFICATION needs -- so for the whole
	// shutdown budget every peer context is still live, and a session torn down
	// by shutdownNotify would send run() straight back round the loop to dial
	// again.
	//
	// It is read TWICE, and the second read is the load-bearing one. run()'s
	// loop top is the cheap early exit. runOnce reads it again inside the p.mu
	// hold that publishes p.session (peer_run.go), which is the field
	// shutdownNotify reads under the same lock: that pairing is what makes "the
	// notify covered this session, or this session was never published" a
	// guarantee rather than a likelihood. The loop top alone can be passed
	// before Reactor.stop sets the mark, and the dial that follows takes a TCP
	// handshake.
	//
	// Cleared only by Reactor.StartWithContext, for every peer under the r.mu
	// that stop() and cleanup() set it under. Peer.StartWithContext holds no such lock, so it
	// must not clear it: Reactor.StartPeers reaches that method with r.mu
	// released, and a SIGTERM during plugin startup used to re-open the outbound
	// rail on a peer the stop had already marked and notified.
	//
	// Nothing on the accept path reads it -- acceptOrReject runs on a Listener
	// goroutine (reactor_connection.go) and asks the peer, not this flag. What
	// this flag gives that path is narrower and is what the seal is built on:
	// after the mark, the peer publishes NO new session, so the accept rail can
	// only reach the one session that was already published. Reactor.stop seals
	// that one directly (sealSession below), and Session.connectionEstablished
	// reads the seal inside the s.mu hold that publishes s.conn.
	//
	// Shutting the listeners and the r.stopping reads in
	// startListenerForAddressPort and tryCreateDynamicPeer stop new SOCKETS and
	// new PEERS. Neither of them stops a conn that a Listener had already
	// accepted for a configured peer, which is why the seal is read at the two
	// places a conn becomes a session rather than on each rail that reaches them.
	stopping atomic.Bool

	// adminDown holds the peer administratively down (peer_admin.go): the run
	// loop opens no session while it is set. NewPeer seeds it from the
	// `shutdown` container; Disable and Enable change it at runtime. runOnce
	// reads it in the p.mu hold that publishes a session, and Disable writes it
	// in a p.mu hold, so a session can never start unseen by a Disable.
	adminDown atomic.Bool
	// shutdownMessage belongs to the current administrative hold, under p.mu.
	shutdownMessage string
	// adminWake carries one token to the run loop when adminDown changes.
	adminWake chan struct{}
	// readinessWake carries one token when a filter plugin says its answer
	// about this peer may have changed (onPeerReadinessChanged). A token left
	// from before a wait costs that wait one extra question.
	readinessWake chan struct{}
	// recheckWake carries one token to filterRecheckWorker when a connection
	// waits for the last answer of the import filters, or a wait may have ended.
	recheckWake chan struct{}
	// readinessNotice is closed and replaced by wakeReadiness. It wakes every
	// session that holds its OPEN for a filter's data, where readinessWake
	// wakes the run loop.
	readinessNotice atomic.Pointer[chan struct{}]
	// readinessConfig covers the peer-ready questions asked under the present
	// configuration, and readinessInterrupt ends it. An answer about a
	// configuration that ended lets no session into Established. Both are nil
	// until the first question after a change. Guarded by p.mu.
	readinessConfig    context.Context
	readinessInterrupt context.CancelFunc
	// readyToDial says the last answer let the peer start, and its configuration
	// did not change since. Guarded by p.mu.
	readyToDial bool
	// inboundOnly makes the next runOnce take the connection in the inbound
	// slot and never dial, because the peer still waits for a filter's data.
	// Only the run loop reads and writes it.
	inboundOnly bool
	// filterWait says why an import filter holds the peer back and how to
	// repair it, empty when none does (peer_readiness.go). It covers the wait
	// before a dial and the one before Ze's OPEN. setFilterWaitLocked writes it.
	// Guarded by p.mu.
	filterWait string
	// filterHeld is the wait show doctor reports. Guarded by p.mu.
	filterHeld filterHeld

	// addressWait is the wait for the local address (peer_local_address.go).
	// Guarded by p.mu.
	addressWait addressWait
	// addressWake makes a peer in that wait ask again. Only wakeAddress sends.
	addressWake chan struct{}

	// prefixHold is the limit decision that still holds the peer down. The peer
	// publishes it for doctor during the wait in holdDownAfterPrefixTeardown.
	// The report bus serves prefix warnings to show warnings and the login banner.
	prefixHold atomic.Pointer[prefixLimitError]
	// The peer run loop publishes these facts under p.mu for command snapshots.
	dialFailure peerDialFailure
	retryWait   peerRetryWait

	// notificationExchanged is set true by incrNotificationSent / incrNotificationReceived
	// when a NOTIFICATION is sent or received during the current session lifecycle.
	// Read by the FSM Established->Idle transition handler in peer_run.go to suppress
	// the session-dropped error report when a notification has already been raised.
	// Reset to false at the start of each runOnce iteration.
	notificationExchanged atomic.Bool

	// asMigrationFallback selects which of the two RFC 7705 Section 4.2 AS numbers the
	// NEXT OPEN carries: false is the local AS, true is the migration AS. It lives on the
	// Peer rather than on the Session because the fallback is a decision about the next
	// CONNECTION, and a Session lasts one connection (NewSession, peer_run.go).
	//
	// Set by handleNotification when a peer answers OPEN Message Error / Bad Peer AS, read
	// by buildOpen through openLocalAS (session_as_migration.go). It stays false for every
	// peer that configures no migration AS, and openLocalAS never reads it for one.
	asMigrationFallback atomic.Bool

	// Ordered operation queue: Used when session is NOT established.
	// Maintains strict ordering of announce/withdraw/teardown operations.
	// Processed on session establishment; teardowns act as batch separators.
	opQueue           []peerOp
	opQueueMax        int
	opQueueFullWarned atomic.Bool
	// opQueueBatch is the batch number queueAnnounceBatch gave the last command
	// it queued (peerOp.Batch), so a drain can tell one command's routes from
	// the next. Guarded by mu, under which each command is queued whole.
	opQueueBatch uint64

	// establishedSession is the session whose initial-sync gate the forward
	// worker reads (forwardOrderHold), published without p.mu because that
	// worker runs under its overflow lock and MUST NOT take p.mu
	// (forward_pool.go, takeOverflowReleased). p.session, under p.mu, stays the
	// declaration of which session holds the peer; this pointer is a lock-free
	// copy of it for one reader.
	//
	// Two writers: enterEstablished stores the session before it publishes
	// PeerStateEstablished, and the runOnce session-end defer clears it after it
	// joined that session's initial sync. The initial-sync facts themselves live
	// on the session (Session.sendingInitialRoutes, Session.initialSyncEOROwed).
	establishedSession atomic.Pointer[Session]

	// initialSyncEOR records, per family, that THIS session's automatic
	// End-of-RIB is claimed: written, or queued to be. Ze sends one automatic
	// marker per family per session (its own rule; RFC 4724 has no such
	// sentence), and there are two automatic producers: sendInitialRoutes' own
	// loop, and a route server announcing EoR when its replay finishes
	// (rs/server_handlers.go sendEOR -> AnnounceReplayEOR). A requested marker
	// (AnnounceEOR) claims an unclaimed family too, and is written either way.
	//
	// It replaces a TIME-WINDOW test as the de-duplicator. AnnounceEOR gated on
	// shouldQueue(), i.e. on sendingInitialRoutes still being non-zero; when the
	// route-server replay finished after that flag cleared, the guard failed open
	// and the peer received the same family's EoR twice
	// (ai/rules/evidence.md). Whether the marker is already on the wire
	// is a FACT about this session, not a question about how long ago something
	// started, so it is recorded as one.
	//
	// Guarded by mu. Reset with the session in runOnce's teardown defer, so a
	// reconnect legitimately sends EoR again.
	initialSyncEOR map[family.Family]bool

	// The session-ready expectation set: the processes whose `plugin session
	// ready` report this session credits. Reset on each session establishment
	// (resetAPISync). A report does one thing: it lowers the replay fence
	// (initialUpdateOwed, below) once every fence owner has reported. The
	// session's automatic End-of-RIB waits for that fence, and for no process
	// that only creates routes (owner ruling, 2026-09-18,
	// docs/architecture/behavior/peer-lifecycle.md).
	//
	// The set holds NAMES, not a count. A count is fungible: every `plugin
	// session ready` satisfies one unit of it, whoever sent it, so a process this
	// peer attaches for events alone would answer for a fence owner whose replay
	// is still passing, and a live forward could overtake it.
	apiSyncExpected  []string            // Process names this session credits a report from
	apiSyncSignalled map[string]struct{} // Those of them that have reported, deduped by name

	// initialUpdateOwed is the REPLAY FENCE: true from raiseReplayFence while
	// some process in replayFence has not yet reported that its peer-up replay
	// is out, false once every one has (SignalAPIReady). A reporter that did
	// not declare the fence never holds it: a process that never reports must
	// not hold this peer's forwarding rails. While it holds, a forwarded LIVE change for this peer
	// waits in its forward worker's overflow, and an item marked as part of the
	// initial update passes it (Peer.forwardOrderHold). A route server's peer-up
	// replay and its live forwards reach this peer on two rails with no order
	// between them, so without the fence a live withdraw could overtake the
	// replayed announce of the same prefix and leave it installed here.
	// Atomic so the hold reads it without p.mu (forward_pool.go, takeOverflowReleased).
	// `request quiesce` waits on it too (Peer.syncOwed): while it holds, the
	// replay it fences is still owed to this peer. So does the session's
	// automatic End-of-RIB (Peer.awaitFirstRoutes). Code that takes it from true
	// to false MUST do it through dropReplayFenceLocked, which wakes that wait.
	initialUpdateOwed atomic.Bool
	// establishedReceipt is the initial-replay receipt enterEstablished took
	// for the latest session (Session.initialReplay), kept here so the RS fast
	// path reads it per UPDATE without p.mu (Peer.replayOwns). A value left by
	// an earlier session only hands back UPDATEs older than that session's
	// establishment, which the route server's cut already places.
	establishedReceipt atomic.Uint64
	// policyReplayHolds extends the same live-forward fence during a final
	// restoration on an established session. Reconciliation MUST increment it
	// under writeMu before reading retained pages and MUST decrement it only
	// after its replay completion marker, then wakeForwardOverflow.
	policyReplayHolds atomic.Int32
	// exportGeneration counts this Peer's export policy changes, zero until the
	// first. It rises under p.mu with the policy, so buildForwardFacts and
	// staleChainFor read it together with the chain a decision then runs, and the
	// writer compares that stamp with it (Session.noteExportWrite).
	exportGeneration atomic.Uint64
	// exportSettledFrom is the exportGeneration for which the peer's received routes
	// were last settled as a whole, zero before the first: they were all withdrawn
	// (reconcileExportFinalKinds) or all offered again (replayNonSelectedRoutes). A
	// forward that an earlier policy judged and that still waits is then over
	// (fwdItem.exportOvertaken). It only rises (settleExportFrom).
	exportSettledFrom atomic.Uint64
	// staticIndexed is the index of the configured static routes that was built
	// last (Peer.staticIndex).
	staticIndexed atomic.Pointer[staticRouteIndex]
	// exportPolicyFrom is the lowest message id known to be decided under the
	// current export policy: a sent route older than it, or naming no receipt, is
	// re-judged by the whole chain on the stale rail (staleChainFor). It only rises:
	// with a policy change (noteExportPolicyChangeLocked), and past the receipt of
	// a write whose decision read an older chain (Session.noteExportWrite). A Peer
	// the reactor built starts above zero, because the RIB's sent routes outlive
	// the Peer that wrote them (addPeerLocked, createDynamicPeer). Zero guards
	// exportPolicyNewerThan: no reactor site built this Peer, so it has sent nothing
	// older than itself.
	exportPolicyFrom atomic.Uint64
	// replayFence names the processes whose report lowers initialUpdateOwed:
	// the reporters that declared registry.FencesLiveForwards. Protected by p.mu.
	replayFence []string
	// replayFenceDown is closed when the fence falls, whatever lowered it. Nil
	// unless an initial sync waits for that (awaitFirstRoutes makes it).
	// Guarded by p.mu.
	replayFenceDown    chan struct{}
	replayFenceTimer   clock.Timer   // Looks at replayProgress, so an owner that stopped cannot wedge forwarding. Guarded by p.mu.
	replayFenceSeq     uint64        // Monotonic generation identifying the armed replayFenceTimer. Guarded by p.mu.
	replayFenceTimeout time.Duration // The time without progress. Zero selects defaultReplayFenceTimeout. Guarded by p.mu.
	// replayProgress is when the first routes of this session last made progress.
	// Nil while no fence timer runs. Written under p.mu, and read by the rails
	// without it.
	replayProgress atomic.Pointer[replayProgress]

	// Peer-up barrier: plugins that must have PROCESSED this session's peer-up
	// event before its initial-sync End-of-RIB goes out, so that "End-of-RIB
	// sent" implies "every such plugin has registered this peer". Distinct from
	// the session-ready expectation set above, which names plugins that SEND
	// routes: a route sender
	// signaling early must not satisfy a registrar's obligation, so the two
	// barriers never share state (ai/rules/evidence.md).
	//
	// Guarded by mu, reset per session establishment before plugins are notified.
	//
	// peerUpArmed distinguishes "not armed yet" from "armed, expecting none".
	// Without it both read as expected==0 and a signal arriving before the count
	// is set would satisfy `count >= expected`, close the channel and spend the
	// sync.Once, leaving the session's barrier permanently open with nothing able
	// to reinstate it short of another reset.
	peerUpArmed     bool          // SetPeerUpBarrier has run for this session
	peerUpExpected  int32         // Barrier-declaring plugins the peer-up event is delivered to
	peerUpReady     chan struct{} // Closed once every one of them has taken delivery
	peerUpReadyOnce sync.Once     // Ensures the channel is closed only once
	peerUpCount     atomic.Int32  // Deliveries acknowledged since session start

	// How far the plugins were told that upSession is up (markSessionUp). Both
	// are guarded by mu and written with the reactor's mu held as well, so a
	// reload's graph publish, which holds the reactor's mu, is ordered against
	// every phase change (applyHotSwappableSettings).
	upSession *Session
	upPhase   sessionUpPhase

	// Goroutine control
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu sync.RWMutex

	// staticMu serializes the two writers of this peer's static route set on the
	// wire: sendInitialRoutes, on the establishment goroutine, and the reload
	// delta, on the config goroutine (peer_static_wire.go). It guards staticWire
	// as well, so the recorded set and the frames that produced it are decided in
	// one critical section.
	//
	// The lock order is staticMu then p.mu, and never the reverse: both writers
	// read the settings through the p.mu accessors while holding this one, and
	// applyHotSwappableSettings releases p.mu before it calls the delta.
	staticMu sync.Mutex

	// staticWire is the static route set this peer's CURRENT connection has been
	// sent, and the connection it was sent on. Guarded by staticMu.
	//
	// A reload's delta is computed against it rather than against the previous
	// configuration: RFC 4271 Section 4.3 identifies a withdrawn route "in the
	// context of the BGP speaker - BGP speaker connection to which it has been
	// previously advertised", so the set that matters is what reached the wire.
	// A route the configuration named and next-hop resolution refused never
	// reaches it, and is never withdrawn.
	//
	// The session pointer guards concurrent reloads during transitions, and
	// Peer.clearStaticWire clears this record on session teardown (Peer.runOnce)
	// so a disconnected peer does not pin the ended *Session in memory.
	staticWire staticWireSet

	// reactor is set when peer is added to reactor.
	// Used to notify reactor of state changes.
	reactor *Reactor

	// sourceID identifies this peer in the source registry.
	// Assigned at creation, never changes.
	sourceID source.SourceID

	// sourceOwner distinguishes Peer incarnations even when the source registry
	// reuses an address's ID. It remains typed through internal sent delivery.
	sourceOwner uint64

	// SENT publication spans every original Session, including raw writes before
	// source receipt capture. This leaf mutex never crosses I/O or other locks.
	sentObservationMu   sync.Mutex
	sentObservations    uint64
	sentObservationIdle chan struct{}

	// addrString caches settings.Address.String() to avoid per-message
	// string allocation on the hot path (Prometheus labels, bus notifications,
	// forward pool keys). Computed once at peer creation.
	addrString string
	// localAddrString caches settings.LocalAddress.String() for PeerInfo snapshots.
	localAddrString string

	// dynImportPolicy/dynExportPolicy hold a dynamic peer's unresolved policies,
	// its group template's, so each establishment resolves $remote_as and
	// $remote_ip from the template rather than from a chain an earlier session
	// already resolved. NewPeer captures them before the peer starts, and a
	// reload's dynamic swap replaces them (writeDynamicTemplateLocked). Both are
	// read and written under p.mu only, and every write bumps dynGeneration, so
	// resolveDynamicPeerSettings, which resolves with the lock released, can tell
	// that the pair it resolved was replaced meanwhile.
	dynImportPolicy filterapi.Policy
	dynExportPolicy filterapi.Policy
	dynGeneration   uint64

	// peerASConnection is the connectionID of the session whose OPEN named the
	// AS a dynamic peer's settings hold, 0 while settings.PeerAS is what the
	// configuration says. The AS outlives that session in the settings, for the
	// paths Graceful Restart retains, so a reader that asks about one session
	// compares this (openingSettings, peerASOn). Guarded by p.mu and written
	// with settings.PeerAS.
	peerASConnection uint64

	// idleTimer runs while a dynamic peer has no Established session, nil
	// otherwise (dynamic_peer_idle.go). Guarded by the reactor's r.mu, never by
	// p.mu.
	idleTimer *dynamicIdleTimer
	// builtFrom is the group this dynamic peer was built from, nil for any other
	// peer. It is an identity and never a source of settings: a later load that
	// keeps the peer installs another group and leaves this as it is.
	// createDynamicPeer sets it. Guarded by the reactor's r.mu.
	builtFrom *DynamicGroupConfig
	// inboundAccepts counts the connections on their way into a session: out of
	// the inbound slot, or handed over by the reactor, and not yet the
	// session's own. holdsConnection reads it.
	inboundAccepts atomic.Int32

	// Collision detection (RFC 4271 §6.8):
	// When an incoming connection arrives while we're in OpenConfirm,
	// we queue it here and wait for its OPEN to resolve the collision.
	pending        pendingConnection
	incomingWG     sync.WaitGroup
	incomingClosed bool // guarded by mu; cleanup seals admission before joining workers

	// One connection waits for the next runOnce epoch. A collision winner
	// retains its already-read OPEN and original wire bytes with the socket.
	inbound       inboundConnection
	inboundNotify chan struct{}
	// inboundRefusals bounds the lines about connections from this peer that
	// Ze closed before a session took them (reportInboundRefused).
	inboundRefusals logWindow
	// passwordMoveFix is the operator's next step after a refusal for the
	// TCP-MD5 password when this peer has the password of the one it replaced,
	// and only the local address or listen port moved. It is empty otherwise.
	// recordPasswordChangeLocked writes it before a connection can find the
	// peer, and nothing writes it later.
	passwordMoveFix string
	// Guarded by mu. The selected winner reserves the replacement session
	// from selection through installation, including after the slot is taken.
	collisionHandoff bool

	// bfd is the per-peer BFD client state. Zero value means no BFD
	// session is currently open; startBFDClient populates it after
	// the FSM reaches Established and the peer opted in via config.
	// releaseBFDClient clears it on session teardown. See peer_bfd.go.
	bfd bfdClient

	health *sessionHealth

	// adjOut is the final writer's per-session native ownership frontier and
	// local duplicate evidence. It retains no forwarded attributes and is reset
	// on teardown; source candidate selection remains the selecting RIB's job.
	adjOut adjRIBOut

	// typedNLRIHeld is the last well-formed generation of each route key this
	// peer announced in a body-judged family, kept across sessions as long as the
	// routes it mirrors (session_validation_nlritype_held.go). Every session of
	// the peer files into it (newSession).
	typedNLRIHeld typedNLRIHeldRoutes

	fwdFacts atomic.Pointer[peerForwardFacts]

	// fwdOverflowPending is this peer's handle to the count its forward worker
	// keeps of the bytes it still owes this peer through overflow
	// (forward_pool.go, fwdWorker.overflowPending). dispatchOverflow publishes
	// it when it parks the first real item for this peer, and nothing clears
	// it: the counter it names reads zero once the worker has written what it
	// owed, and a later worker for the same peer republishes its own.
	//
	// The counter stays on the worker, mutated only under that worker's
	// overflowMu. This is a read handle, so the route-server rail asks with two
	// atomic loads (forwardOverflowPending) instead of a pool lock and a key
	// lookup. That rail exists to bypass the pool.
	fwdOverflowPending atomic.Pointer[atomic.Int64]

	// fwdChannelPending counts the forwarded items TryDispatch put straight on
	// this peer's worker channel that the worker has not yet written. The
	// overflow count above does not see them: TryDispatch refuses its channel
	// only while overflow is owed, so an item that took the channel leaves that
	// count at zero. Two consumers bypass the pool and must still queue behind
	// these items: the route-server rail's direct write (forward_rs.go) and an
	// announce-rail withdrawal (withdrawBehindForwards).
	//
	// TryDispatch adds one before its send and takes it back if the send
	// fails. safeBatchHandle subtracts one for each counted item once the batch
	// handler has returned, which is after the bytes are in the session's
	// write buffer. Every item on a channel reaches safeBatchHandle, Stop
	// included, because a closed channel still delivers what it holds.
	fwdChannelPending atomic.Int64

	// llScope holds the host facts RFC 2545 Section 3 needs to decide whether
	// the link-local address belongs in the MP_REACH_NLRI Next Hop field. It is
	// published under scopePublishMu together with fwdFacts; nil means the
	// interface table has not been read for this peer yet, which appends no
	// link-local (link_scope.go).
	llScope atomic.Pointer[linkScope]
	// scopePublishMu serializes link-scope and forwarding-facts publication for
	// this peer across the watch fan-out, config reload, and session
	// establishment so an older table read never replaces a newer one.
	// Publication takes p.mu.RLock to read the peer address, forwarding
	// settings and session. Callers MUST release p.mu before taking scopePublishMu.
	scopePublishMu sync.Mutex
	// scopeTableSeq is the highest linkTableSeq published for this peer under
	// scopePublishMu, including equal-table skips that kept the existing pointer.
	scopeTableSeq uint64
	// scopeGeneration counts effective RFC 2545 / RFC 4659 / third-party
	// Link-Local answer changes on this peer. Initialized above zero on session
	// establishment (refreshForwardFacts) and incremented in
	// publishLinkScopeAndFacts AFTER storing both llScope and fwdFacts.
	// Builders load it before reading scope or next-hop facts and stamp writes.
	scopeGeneration atomic.Uint64
	// thirdPartyGlobals records global IPv6 next hops evaluated against this
	// peer's linkScope on the current session, so watch fan-out ignores
	// unrelated neighbor entries. Reset on session teardown.
	thirdPartyGlobals thirdPartyGlobalTracker
	// readvertiseWake carries one pending signal to this peer's coalescing
	// readvertise worker. Capacity 1; senders never block.
	readvertiseWake chan struct{}
	// refreshWake asks the same worker to look up the route to this peer again and
	// to send the ROUTE-REFRESH requests the session then owes (senderRecheck).
	// Capacity 1; senders never block.
	refreshWake chan struct{}
	// postponedRefreshWake asks the same worker to answer the refreshes that
	// waited for an End-of-RIB (answerPostponedRefreshes). Capacity 1; senders
	// never block.
	postponedRefreshWake chan struct{}
	// nextHopLog bounds the records about the next hops this peer sends. It
	// outlives the sessions.
	nextHopLog nextHopLog
	// readvertiseCooldown overrides defaultReadvertiseCooldown for this peer
	// when positive (unit tests). Zero uses defaultReadvertiseCooldown.
	readvertiseCooldown time.Duration
	// readvertiseAllFamilies records that a stale-stamp write or unnarrowed
	// flip requires re-advertising every IPv6-capable candidate family.
	readvertiseAllFamilies atomic.Bool
	// readvertiseSignalHook is nil in production; unit tests install it to
	// observe readvertise signals directly.
	readvertiseSignalHook atomic.Pointer[func(session *Session, allCandidates bool)]
	// readvertisePassHook is nil in production; unit tests install it to
	// observe or synchronize per-peer readvertise passes deterministically.
	readvertisePassHook atomic.Pointer[func(context.Context)]
	// readvertiseDiag tracks this peer's active doctor-bgp-next-hop-readvertise
	// warning state for coded-Warn deduplication (readvertise_diagnostic.go).
	readvertiseDiag readvertiseDiagState

	// neighborTableUnreadWarned is set once this peer has warned that a
	// third-party next hop went out without its router's Link-Local because
	// the neighbor table cannot be read (no interface backend, a platform
	// without one, or a build without a reader). The cause holds for every
	// route until it is fixed, so the warning is once per peer; a scope built
	// from a table that was read clears it (refreshLinkScopeWith), so a later
	// failure warns again.
	neighborTableUnreadWarned atomic.Bool

	// prefixMetricsMu is a leaf mutex guarding prefixMetricEmitted, which tracks
	// every (family, mode) pair emitted on the four count-derived prefix-limit
	// metric vectors for this Peer. Only acquired on first emission per Session
	// (deduplicated on the session read goroutine) and on cold peer removal or
	// cleanup paths. Never held across I/O or any other lock.
	//
	// prefixMetricsRemoved is set true in Reactor.removalLocked once this Peer
	// has been deleted from r.peers, so Peer.cleanupPrefixMetrics deletes the
	// series of a removed peer only.
	prefixMetricsMu      sync.Mutex
	prefixMetricEmitted  map[prefixMetricKey]struct{}
	prefixMetricsRemoved atomic.Bool
}

// NewPeer creates a new peer for the given settings.
func NewPeer(settings *PeerSettings) *Peer {
	// Reconnect backoff uses the exponential range DefaultReconnectMin..
	// DefaultReconnectMax (see peer_run.go run()), NOT the RFC 4271
	// ConnectRetryTimer (settings.ConnectRetry, default 120s). Wiring ConnectRetry
	// in as the backoff floor made floor(120s) exceed ceiling(60s) and stranded a
	// peer 'connecting' for 2 minutes after a single failed attempt, so any
	// transient establishment hiccup read as "never established"
	// (spec-fixit-redistribute-establishment-stall). ConnectRetry remains the
	// connect timeout (reactor_dynamic.go).
	reconnectMin := DefaultReconnectMin
	addrStr := settings.Address.String()
	clk := clock.RealClock{}

	sourceOwner := nextMsgID()
	p := &Peer{
		settings:        settings,
		clock:           clk,
		dialer:          &network.RealDialer{},
		reconnectMin:    reconnectMin,
		reconnectMax:    DefaultReconnectMax,
		opQueue:         make([]peerOp, 0, 16), // Pre-allocate small capacity
		opQueueMax:      settings.operationQueueLimit(),
		sourceID:        source.DefaultRegistry.RegisterPeer(settings.Address, settings.PeerAS),
		sourceOwner:     sourceOwner,
		inboundNotify:   make(chan struct{}, 1),
		adminWake:       make(chan struct{}, 1),
		readinessWake:   make(chan struct{}, 1),
		addressWake:     make(chan struct{}, 1),
		recheckWake:     make(chan struct{}, 1),
		readvertiseWake: make(chan struct{}, 1),
		refreshWake:     make(chan struct{}, 1),
		addrString:      addrStr,
		localAddrString: settings.LocalAddress.String(),
		history:         newFSMHistory(),
		health:          newSessionHealthInInstance(settings.NetworkInstance, addrStr, clk),
	}
	p.postponedRefreshWake = make(chan struct{}, 1)
	p.adjOut.giveBackWake = make(chan struct{}, 1)
	p.advanceSourcePolicyEpoch()
	readinessNotice := make(chan struct{})
	p.readinessNotice.Store(&readinessNotice)

	p.adminDown.Store(settings.AdminShutdown.Held)
	if settings.AdminShutdown.Held {
		p.shutdownMessage = settings.AdminShutdown.Message
	}
	p.resolvedPeerAS.Store(settings.PeerAS)

	// A dynamic peer's template pair is captured here, before the peer starts,
	// so no establishment and no reload swap ever sees it unset: the chains
	// still carry $remote_as and $remote_ip, because buildDynamicPeerSettings
	// copies them from the group template unresolved.
	if settings.IsDynamic {
		p.dynImportPolicy = settings.ImportPolicy
		p.dynExportPolicy = settings.ExportPolicy
	}

	return p
}

// Settings returns the configured peer settings.
//
// The returned pointer is shared. A reload can replace the entire settings
// value of a dynamic peer waiting for its first start under r.mu and p.mu.
// Concurrent readers of any field during this correction MUST hold either
// lock or use settingsSnapshot.
//
// After start, resolveDynamicPeerSettings (reactor_dynamic.go)
// writes PeerAS, ImportPolicy and ExportPolicy when a dynamic peer's session
// establishes; applyHotSwappableSettings (peer_settings_apply.go) writes ImportPolicy,
// ExportPolicy, PrefixUpdated, StaticRoutes, Description and a non-strict BFD opt-in
// when a config reload delivers a hot-swappable change, and Capabilities as well when
// the reload proved the negotiation unchanged (peer_settings_negotiation.go). A caller
// running on a different goroutine than those writes MUST read those eight fields
// through PeerAS()/ImportPolicy()/ExportPolicy()/oldestPrefixUpdated()/
// ConfiguredCapabilities()/staticRoutes()/bfdSettings()/Description(), not off this
// pointer, or it races the write. Bus is written under r.mu and p.mu and read under
// either (hotSwappableSettings).
//
// A caller that needs the WHOLE struct rather than one field uses settingsSnapshot.
// There is no goroutine that owns every write to this struct, so no caller can be
// excused the lock by naming one: applyHotSwappableSettings runs on the reload
// goroutine and resolveDynamicPeerSettings runs on the establishment goroutine, and
// the two write overlapping fields.
func (p *Peer) Settings() *PeerSettings {
	return p.settings
}

// settingsSnapshot returns a copy of the peer's settings taken under p.mu, for a
// caller that must read the struct as a whole.
//
// The reload path is that caller. A Session preparing its OPEN takes openingSettings.
// reconcilePeersJournaled (reactor_api.go) compares
// the configured peers against the running ones and hands the result to
// peerSettingsSwapPlan (peer_settings_apply.go), which copies the struct and reads
// Capabilities off it. Both are whole-struct reads of the five mutable fields, so
// neither is served by the per-field accessors, and taking the lock here rather than
// inside the decision keeps that decision a pure function of two PeerSettings.
//
// The copy is shallow, and that is sufficient rather than a shortcut: every writer
// REPLACES a slice header or a map (resolveDynamicPeerSettings, reactor_dynamic.go,
// and applyHotSwappableSettings, peer_settings_apply.go), and no backing array or map
// is mutated in place. A shallow copy under the lock therefore observes one consistent
// set of headers, and what they point at never changes afterwards.
func (p *Peer) settingsSnapshot() *PeerSettings {
	p.mu.RLock()
	defer p.mu.RUnlock()
	snapshot := *p.settings
	return &snapshot
}

// PeerAS returns the peer's ASN under p.mu. For a dynamic peer this is 0 until the OPEN is
// processed and resolveDynamicPeerSettings publishes the learned ASN. The ASN then stays after
// its session ended, until a peer of another AS establishes (dropDepartedAS), so a reader that
// names the AS of ONE session MUST use peerASOn. A static peer sets it
// at construction and never mutates it. Cross-goroutine readers MUST use this accessor
// rather than p.settings.PeerAS, which resolveDynamicPeerSettings writes under p.mu.
func (p *Peer) PeerAS() uint32 {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.PeerAS
}

// Description returns the operator's label for the peer under p.mu, empty when
// the config states none. Cross-goroutine readers MUST use this accessor rather
// than p.settings.Description, which applyHotSwappableSettings writes under p.mu
// when a reload changes the label.
func (p *Peer) Description() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.Description
}

// ImportPolicy returns a coherent policy snapshot under p.mu. Callers MUST use
// this accessor across goroutines and MUST NOT mutate its borrowed references.
func (p *Peer) ImportPolicy() filterapi.Policy {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.ImportPolicy
}

// staticRoutes returns the routes the configuration asks this peer to originate,
// under p.mu. A reload swap replaces this slice on a running peer
// (applyHotSwappableSettings, peer_settings_apply.go), so cross-goroutine readers
// MUST use this accessor rather than p.settings.StaticRoutes. The returned header
// is a snapshot; the backing array is never mutated in place, because every writer
// of the field builds a fresh slice (patchStaticRoutes, bgp/config/peers.go).
func (p *Peer) staticRoutes() []StaticRoute {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.StaticRoutes
}

// ExportPolicy returns a coherent policy snapshot under p.mu. See ImportPolicy.
func (p *Peer) ExportPolicy() filterapi.Policy {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.ExportPolicy
}

// configuredCapabilities returns the capabilities the config asks this peer to
// advertise, under p.mu. A reload swap replaces the slice when the new set would
// negotiate to the same result (peer_settings_negotiation.go), so cross-goroutine
// readers MUST use this accessor rather than p.settings.Capabilities. The returned
// header is a snapshot; the backing array is never mutated in place.
func (p *Peer) configuredCapabilities() []capability.Capability {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.Capabilities
}

// oldestPrefixUpdated returns the oldest per-family PeeringDB refresh date under p.mu.
// applyHotSwappableSettings (peer_settings_apply.go) replaces the whole PrefixUpdated map
// when a reload delivers new dates, so cross-goroutine readers MUST use this accessor:
// PeerSettings.oldestPrefixUpdated walks the map and reads the field more than once, and
// an unguarded walk can pair the old map's keys with the new map's values.
func (p *Peer) oldestPrefixUpdated() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.oldestPrefixUpdated()
}

// IsIBGP reports whether this is an IBGP session under p.mu.
// Cross-goroutine callers MUST use this rather than settings.IsIBGP(), which reads the
// mutable PeerAS off the shared settings pointer without synchronization.
//
// The lock is the whole difference between the two. The VERDICT is settings.IsIBGP, taken
// here under p.mu, so a session cannot be internal to one caller and external to another
// (session_as_migration.go, isIBGPWith).
func (p *Peer) IsIBGP() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.IsIBGP()
}

// IsEBGP reports whether this is an EBGP session under p.mu. See IsIBGP.
func (p *Peer) IsEBGP() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.IsEBGP()
}

// peerASLockFree returns the peer's ASN without taking p.mu. For dynamic peers
// it reads only the atomic resolvedPeerAS mirror written under p.mu by
// publishDynamicResolution, so hot-path readers never race p.settings.PeerAS.
func (p *Peer) peerASLockFree() uint32 {
	if p.settings.IsDynamic {
		return p.resolvedPeerAS.Load()
	}
	if peerAS := p.resolvedPeerAS.Load(); peerAS != 0 {
		return peerAS
	}
	return p.settings.PeerAS
}

// isIBGPLockFree classifies this peer as IBGP without taking p.mu, using the
// atomic resolvedPeerAS mirror for dynamic peers and the immutable LocalAS and
// MigrationAS fields.
func (p *Peer) isIBGPLockFree() bool {
	return p.settings.isIBGPWith(p.peerASLockFree())
}

// NegotiatedHoldTime returns the negotiated hold time in seconds.
func (p *Peer) NegotiatedHoldTime() uint32 { return p.negotiatedHoldTime.Load() }

// NegotiatedKeepaliveTime returns the negotiated keepalive time in seconds.
func (p *Peer) NegotiatedKeepaliveTime() uint32 { return p.negotiatedKeepaliveTime.Load() }

// tCPPorts returns the local and remote TCP ports of the active session.
// Returns 0, 0 if no session or connection is active.
func (p *Peer) tCPPorts() (localPort, remotePort uint16) {
	p.mu.RLock()
	sess := p.session
	p.mu.RUnlock()
	if sess == nil {
		return 0, 0
	}
	sess.mu.RLock()
	conn := sess.conn
	sess.mu.RUnlock()
	if conn == nil {
		return 0, 0
	}
	if addr := conn.LocalAddr(); addr != nil {
		if la, ok := unwrapTCPAddr(addr); ok {
			localPort = uint16(la.Port)
		}
	}
	if addr := conn.RemoteAddr(); addr != nil {
		if ra, ok := unwrapTCPAddr(addr); ok {
			remotePort = uint16(ra.Port)
		}
	}
	return localPort, remotePort
}

// SourceID returns the unique source ID for this peer.
func (p *Peer) SourceID() source.SourceID {
	return p.sourceID
}

// SetClock sets the clock used for delay and timeout operations.
// Propagated to sessions created by this peer. Must be called before Start.
func (p *Peer) SetClock(c clock.Clock) {
	p.clock = c
}

// SetDialer sets the dialer used for outbound connections.
// Propagated to sessions created by this peer. Must be called before Start.
func (p *Peer) SetDialer(d network.Dialer) {
	p.dialer = d
}

// resetAPISync resets the per-session API synchronization state.
// Called when session transitions to Established.
// expected names the endpoints permitted by the compiled delivery graph to push
// routes into this peer's initial routing update (`bgp:update` or `bgp:raw`)
// that also receive `bgp:state` and declare SignalsSessionReady (peer_run.go).
//
// The names are deduplicated and sorted by initialUpdateReporters, so no
// process appears twice and the report set below can be compared against this
// one by length.
func (p *Peer) resetAPISync(expected []string) {
	p.mu.Lock()
	p.stopReplayFenceTimerLocked()
	p.apiSyncExpected = expected
	p.apiSyncSignalled = make(map[string]struct{}, len(expected))
	p.replayFence = nil
	p.dropReplayFenceLocked()
	p.mu.Unlock()
}

// dropReplayFenceLocked takes the replay fence down and wakes the initial sync
// whose End-of-RIB waits for it (awaitFirstRoutes). It wakes no parked forward:
// that takes the pool lock, so the caller does it after it released p.mu
// (wakeForwardOverflow). Caller MUST hold p.mu.
func (p *Peer) dropReplayFenceLocked() {
	p.initialUpdateOwed.Store(false)
	if p.replayFenceDown != nil {
		close(p.replayFenceDown)
		p.replayFenceDown = nil
	}
}

// raiseReplayFence raises the replay fence for this session over the
// reporters that declared it. Called after resetAPISync and before setState
// publishes Established (enterEstablished), so no forward sees the session
// Established with the fence still down.
func (p *Peer) raiseReplayFence() {
	p.mu.Lock()
	p.replayFence = p.replayFenceOwners()
	raised := len(p.replayFence) > 0
	p.initialUpdateOwed.Store(raised)
	if raised {
		p.armReplayFenceTimerLocked()
	} else {
		p.stopReplayFenceTimerLocked()
	}
	p.mu.Unlock()
}

// takeInitialReplayReceipt numbers the current session's initial replay again,
// at the instant enterEstablished takes it. Caller MUST be enterEstablished.
// The caller MUST NOT hold p.mu. Mint/store share its lock with original-target
// capture, including an UPDATE numbered while the fresh token is being published.
func (p *Peer) takeInitialReplayReceipt() {
	p.mu.Lock()
	defer p.mu.Unlock()
	session := p.session
	if session == nil {
		return
	}
	receipt := nextMsgID()
	session.initialReplay.Store(receipt)
	p.establishedReceipt.Store(receipt)
	progress := p.replayProgress.Load()
	progress.bind(receipt)
	if delivery := session.peerUpDelivery.Load(); delivery != nil {
		delivery.replay = progress
	}
}

// replayOwns reports whether the route server, and not the RS fast path,
// decides the UPDATE numbered updateID for this destination. It does until
// Established is published, while the replay fence is up
// (Peer.initialUpdateOwed), and for an UPDATE numbered below the session's
// initial-replay receipt even once the fence is down: that UPDATE may have
// reached the fast path before this session was a destination, so the route
// server forwards it when it is above its cut, and a fast-path copy as well
// would reach the peer twice. Safe for concurrent use.
func (p *Peer) replayOwns(updateID uint64) bool {
	// The Established callback publishes the forward facts
	// (setEncodingContexts) before enterEstablished raises the fence and
	// takes the receipt, so in that window neither check below can answer
	// yet. Established is published after both (enterEstablished), so a
	// session short of it is the route server's: its peer-up cut decides
	// between the replay and its live rail. Served here as well, the
	// UPDATE reached the peer twice, and the replay's copy re-announced a
	// route after its withdrawal (RFC 4271 Section 9.2).
	if p.State() != PeerStateEstablished {
		return true
	}
	if p.initialUpdateOwed.Load() {
		return true
	}
	return updateID < p.establishedReceipt.Load()
}

// SignalAPIReady is called when "plugin session ready" is received for this
// peer. It credits the report to the process that SENT it, and the report does
// one thing: once every fence owner has reported, it lowers the replay fence
// (Peer.initialUpdateOwed). The session's automatic End-of-RIB waits for that
// fence (Peer.awaitFirstRoutes). It waits for no report of a process that holds
// no fence: ze never holds its own marker for a process that only creates
// routes (owner ruling, 2026-09-18,
// docs/architecture/behavior/peer-lifecycle.md).
//
// A report from a process the expectation set does not name is not credited,
// and the line says only that: the set holds the names it holds, and the
// sender is not one of them. A second report from the same process is not
// credited again, which is why the record is a SET and not a count: a count
// would let one talkative process stand in for a fence owner whose replay is
// still passing.
//
// The line does NOT say the sender pushes no route into this update, because
// this function cannot know that. Two different situations reach it. The
// ordinary one is bgp-adj-rib-in, which reports on every peer-up including for
// the peers that attach it for events alone. The other is an expectation set
// that MISSED a process which does push: a declaration looked up under a name
// the registry does not hold used to answer false for every process an
// operator attached under an alias, and this line read as confirmation. It
// stays at Debug because the ordinary case is one line per peer-up on a common
// config, and the name beside the set's own names is what tells the two apart.
// The line's wording ("barrier") is asserted by
// test/plugin/session-ready-contract.ci.
//
// An unnamed sender is refused and says so: the set's population is a set of
// process names, so nothing else can be matched against it, and reading a miss
// as one of them is what this function exists to stop (ai/rules/evidence.md).
// The operator is refused in silence, because `send` grants authority to a
// process and never to a person, so an operator is never a member of this set.
//
// A report that completes the set lowers the replay fence
// (Peer.initialUpdateOwed) and releases the live forwards parked behind it.
func (p *Peer) SignalAPIReady(sender plugin.Sender, initialReplay uint64) error {
	return p.signalAPIReadyContext(context.Background(), sender, initialReplay)
}

func (p *Peer) signalAPIReadyContext(ctx context.Context, sender plugin.Sender, initialReplay uint64) error {
	if _, named := sender.Issuer(); !named {
		if sender.IsOperator() {
			return nil
		}
		reportUncreditedReadiness(p.settings.Address.String(), "Readiness signal names no plugin process")
		routesLogger().Warn("plugin session ready names no process, so this peer cannot tell which of its route-pushing processes reported", "code", codeDoctorBGPReadinessUncredited, "fix", exampleShowBGPPeerList,
			"peer", p.settings.Address.String())
		return errors.New("plugin session ready requires a named process; explicit operator readiness is a no-op")
	}

	owner, session := sender.Destination()
	lowered, err := p.creditAPIReadyContext(ctx, sender, initialReplay, owner, session)
	if err != nil {
		return err
	}
	if lowered {
		// The last report lowered the replay fence. Wake the forward worker
		// so the live changes parked behind it go out now, not with the next
		// forward (wakeForwardOverflow). Outside p.mu: the wake takes the
		// pool lock.
		p.wakeForwardOverflow()
	}
	return nil
}

// creditAPIReadyContext validates the captured Session receipt and records the
// report of sender atomically, returning whether the replay fence was lowered.
// Caller MUST NOT hold p.mu. The same lock owns session replacement and
// resetAPISync, so old work cannot credit a replacement session's expectation
// set or lower its replay fence.
func (p *Peer) creditAPIReadyContext(ctx context.Context, sender plugin.Sender, initialReplay, owner, session uint64) (bool, error) {
	process, named := sender.Issuer()
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if owner != 0 {
		if p.sourceOwner != owner {
			return false, errAdjOutSession
		}
		if p.session == nil {
			return false, errAdjOutSession
		}
		if p.session.initialReplay.Load() != session {
			return false, errAdjOutSession
		}
	}

	if initialReplay == 0 {
		return false, errors.New("plugin session ready requires session <initial-replay token> from the peer UP event")
	}
	if p.session == nil {
		return false, errors.New("plugin session ready has no current session; wait for the next peer UP event")
	}
	if p.session.initialReplay.Load() != initialReplay {
		return false, errors.New("plugin session ready names an old session; use the token captured by this replay's peer UP event")
	}
	if p.session.tearingDown.Load() {
		return false, errors.New("plugin session ready names a retired session; wait for the next peer UP event")
	}

	expected := named && slices.Contains(p.apiSyncExpected, process)
	if !expected {
		routesLogger().Debug("plugin session ready from a process this peer's barrier does not name, so the report is not credited",
			"peer", p.settings.Address.String(), "process", sender.String(), "barrier", p.apiSyncExpected)
		return false, nil
	}
	if _, reported := p.apiSyncSignalled[process]; reported {
		return false, nil
	}
	p.apiSyncSignalled[process] = struct{}{}

	// The credit is what an operator can see, and it is the only voice this
	// path has for the POSITIVE case: the not-named branch above says when a
	// report is dropped, and nothing said when one landed. A dropped process
	// declaration is silent on the wire, and so is the report of a process that
	// holds no fence, so a test proving that a report reached the barrier that
	// names it reads this line.
	routesLogger().Debug("plugin session ready credited to this peer's barrier",
		"peer", p.settings.Address.String(), "process", process,
		"reported", len(p.apiSyncSignalled), "expected", len(p.apiSyncExpected))

	lowered := p.lowerReplayFence()
	if len(p.apiSyncSignalled) < len(p.apiSyncExpected) {
		return lowered, nil
	}
	routesLogger().Debug("every route-pushing process has reported",
		"peer", p.settings.Address.String(), "processes", p.apiSyncExpected)
	return lowered, nil
}

// lowerReplayFence lowers the replay fence once every process that holds it
// has reported, and reports whether this call lowered it. Caller MUST hold p.mu.
func (p *Peer) lowerReplayFence() bool {
	if !p.initialUpdateOwed.Load() {
		return false
	}
	for _, name := range p.replayFence {
		if _, reported := p.apiSyncSignalled[name]; !reported {
			return false
		}
	}
	p.dropReplayFenceLocked()
	p.stopReplayFenceTimerLocked()
	return true
}

func (p *Peer) effectiveReplayFenceTimeoutLocked() time.Duration {
	if p.replayFenceTimeout > 0 {
		return p.replayFenceTimeout
	}
	return defaultReplayFenceTimeout
}

// armReplayFenceTimerLocked arms the timer of the current replay fence, so a dead
// or unresponsive owner cannot wedge live forwarding, and starts the progress that
// the timer reads (replayProgress). No route resets the timer: a rail stores the
// time of a first route, and the timer looks at it when it fires.
// Caller MUST hold p.mu.
func (p *Peer) armReplayFenceTimerLocked() {
	p.stopReplayFenceTimerLocked()
	clk := p.clock
	if clk == nil {
		clk = clock.RealClock{}
	}
	progress := newReplayProgress(p, clk)
	p.replayProgress.Store(progress)
	p.scheduleReplayFenceLocked(progress, p.effectiveReplayFenceTimeoutLocked())
}

// scheduleReplayFenceLocked has the timer look at progress after wait. Caller MUST
// hold p.mu.
func (p *Peer) scheduleReplayFenceLocked(progress *replayProgress, wait time.Duration) {
	seq := p.replayFenceSeq
	p.replayFenceTimer = progress.clock.AfterFunc(wait, func() {
		p.expireReplayFence(seq)
	})
}

// stopReplayFenceTimerLocked stops any armed replay fence timer, drops the
// progress it reads and advances the fence sequence, so a racing callback becomes
// a no-op. Caller MUST hold p.mu.
func (p *Peer) stopReplayFenceTimerLocked() {
	p.replayFenceSeq++
	p.replayProgress.Store(nil)
	if p.replayFenceTimer != nil {
		p.replayFenceTimer.Stop()
		p.replayFenceTimer = nil
	}
}

// stopReplayFenceTimer stops any armed replay fence timer outside p.mu.
func (p *Peer) stopReplayFenceTimer() {
	p.mu.Lock()
	p.stopReplayFenceTimerLocked()
	p.mu.Unlock()
}

// suspendReplayFenceTimer stops the timer of a raised replay fence and leaves the
// fence up, because a startup hold is about to keep the session: its owners are not
// told of it before the release, so they can make no progress. The progress stays,
// and a racing callback becomes a no-op. A peer with no fence is left alone.
func (p *Peer) suspendReplayFenceTimer() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.replayFenceTimer == nil {
		return
	}
	p.replayFenceSeq++
	p.replayFenceTimer.Stop()
	p.replayFenceTimer = nil
}

// resumeReplayFenceTimer starts a suspended timer afresh. It does nothing when the
// fence is down, when its session ended, and when the timer runs.
func (p *Peer) resumeReplayFenceTimer() {
	p.mu.Lock()
	defer p.mu.Unlock()
	progress := p.replayProgress.Load()
	if progress == nil {
		return
	}
	if p.replayFenceTimer != nil {
		return
	}
	progress.restart()
	p.scheduleReplayFenceLocked(progress, p.effectiveReplayFenceTimeoutLocked())
}

// expireReplayFence is the callback of the fence timer. It takes the fence down when
// no first route made progress for the whole limit, and otherwise has the timer look
// again when that limit can be reached. The sequence, the progress and the new timer
// are one step under p.mu, so a session that ends leaves no timer behind.
func (p *Peer) expireReplayFence(seq uint64) {
	p.mu.Lock()
	if p.replayFenceSeq != seq {
		p.mu.Unlock()
		return
	}
	if !p.initialUpdateOwed.Load() {
		p.mu.Unlock()
		return
	}
	// The sequence still matches, so the progress this timer was armed with stands.
	progress := p.replayProgress.Load()
	idle := progress.idle()
	if left := p.effectiveReplayFenceTimeoutLocked() - idle; left > 0 {
		p.scheduleReplayFenceLocked(progress, left)
		p.mu.Unlock()
		return
	}
	var unreported []string
	for _, name := range p.replayFence {
		if _, reported := p.apiSyncSignalled[name]; !reported {
			unreported = append(unreported, name)
		}
	}
	manualEOR := p.settings.ManualEOR
	p.dropReplayFenceLocked()
	p.stopReplayFenceTimerLocked()
	p.mu.Unlock()

	routesLogger().Warn(replayFenceWarning(manualEOR),
		"code", CodeDoctorBGPReplayFenceReleased,
		"fix", replayFenceFix(p.networkInstance(), p.peerAddrLabel()),
		"peer", p.peerAddrLabel(),
		"owners", unreported,
		"without-progress", idle,
	)
	p.wakeForwardOverflow()
}

// releaseReplayFenceOwner drops owner's hold on this peer's replay fence when
// the owning plugin exits or fails before reporting ready, lowering the fence
// and waking parked live forwards once no remaining owner is pending.
func (p *Peer) releaseReplayFenceOwner(owner, reason string) bool {
	if owner == "" {
		return false
	}
	p.mu.Lock()
	if !p.initialUpdateOwed.Load() {
		p.mu.Unlock()
		return false
	}
	if !slices.Contains(p.replayFence, owner) {
		p.mu.Unlock()
		return false
	}
	if _, reported := p.apiSyncSignalled[owner]; reported {
		p.mu.Unlock()
		return false
	}
	if p.apiSyncSignalled == nil {
		p.apiSyncSignalled = make(map[string]struct{}, len(p.replayFence))
	}
	p.apiSyncSignalled[owner] = struct{}{}
	lowered := p.lowerReplayFence()
	p.mu.Unlock()

	routesLogger().Warn("replay fence owner left before reporting ready; releasing owner hold",
		"code", CodeDoctorBGPReplayFenceReleased,
		"fix", exampleShowBGPPeerList,
		"peer", p.peerAddrLabel(),
		"owner", owner,
		"reason", reason,
		"lowered", lowered,
	)
	if lowered {
		p.wakeForwardOverflow()
	}
	return lowered
}

// releaseReplayFenceAbsentOwners credits any replay fence owner that is no
// longer attached to this peer in the delivery graph (e.g. removed on reload),
// returning true when this call lowered the fence so the caller wakes overflow
// after releasing any reactor lock.
func (p *Peer) releaseReplayFenceAbsentOwners(present []string) bool {
	if !p.initialUpdateOwed.Load() {
		return false
	}
	p.mu.Lock()
	if !p.initialUpdateOwed.Load() {
		p.mu.Unlock()
		return false
	}
	var removed []string
	for _, owner := range p.replayFence {
		if _, reported := p.apiSyncSignalled[owner]; reported {
			continue
		}
		if slices.Contains(present, owner) {
			continue
		}
		if p.apiSyncSignalled == nil {
			p.apiSyncSignalled = make(map[string]struct{}, len(p.replayFence))
		}
		p.apiSyncSignalled[owner] = struct{}{}
		removed = append(removed, owner)
	}
	if len(removed) == 0 {
		p.mu.Unlock()
		return false
	}
	lowered := p.lowerReplayFence()
	p.mu.Unlock()

	routesLogger().Warn("replay fence owner removed from peer delivery graph; releasing owner hold",
		"code", CodeDoctorBGPReplayFenceReleased,
		"fix", exampleShowBGPPeerList,
		"peer", p.peerAddrLabel(),
		"owners", removed,
		"lowered", lowered,
	)
	return lowered
}

// ResetPeerUpBarrier clears the peer-up barrier for a new session.
// Called at Established BEFORE plugins are notified, so the barrier state a
// signal lands on always belongs to the session that is establishing.
//
// Expected starts at zero: a session whose peer-up event reaches no
// barrier-declaring plugin must not wait at all. SetPeerUpBarrier raises it.
func (p *Peer) ResetPeerUpBarrier() {
	p.mu.Lock()
	p.peerUpArmed = false
	p.peerUpExpected = 0
	p.peerUpReady = make(chan struct{})
	p.peerUpReadyOnce = sync.Once{}
	p.peerUpCount.Store(0)
	p.mu.Unlock()
}

// SetPeerUpBarrier declares how many barrier plugins this session's peer-up
// event is being delivered to. Called by the event dispatcher before the first
// delivery, so it is always ordered before any SignalPeerUpBarrier and before
// sendInitialRoutes reads the barrier: the sync reads it only once the peer-up
// notification has returned (Session.awaitInitialSyncStart,
// Peer.awaitPeerUpDeliveryForMarker).
//
// Also the release valve: the dispatcher lowers the count to the number of
// acknowledgements it actually obtained when a delivery is skipped or fails.
// Lowering it opens the barrier at once, because no further acknowledgement can
// arrive and waiting out the timeout would only delay the End-of-RIB without
// making the guarantee any truer.
//
// expected <= 0 opens the barrier immediately: there is nothing to wait for.
func (p *Peer) SetPeerUpBarrier(expected int) {
	p.mu.Lock()
	p.peerUpArmed = true
	p.peerUpExpected = int32(expected)                                                      //nolint:gosec // plugin count will never overflow int32
	if p.peerUpReady != nil && (expected <= 0 || p.peerUpCount.Load() >= int32(expected)) { //nolint:gosec // plugin count will never overflow int32
		p.peerUpReadyOnce.Do(func() { close(p.peerUpReady) })
	}
	p.mu.Unlock()
}

// SignalPeerUpBarrier records that one barrier plugin has taken delivery of
// this session's peer-up event. Opens the barrier once all expected plugins
// have.
//
// Ignores the close while unarmed. A signal that arrives before the count is
// set cannot satisfy a count nobody has stated yet, and letting it close the
// channel would spend the sync.Once and leave the session's barrier open for
// good. The count is still recorded, so SetPeerUpBarrier settles it.
//
// Single Lock (not RLock then Lock) for the same reason SignalAPIReady uses
// one: ResetPeerUpBarrier must not be able to replace the channel between the
// read and the close.
func (p *Peer) SignalPeerUpBarrier() {
	count := p.peerUpCount.Add(1)
	p.mu.Lock()
	if p.peerUpArmed && count >= p.peerUpExpected && p.peerUpReady != nil {
		p.peerUpReadyOnce.Do(func() { close(p.peerUpReady) })
	}
	p.mu.Unlock()
}

// peerUpBarrierOutcome is what ended a peer-up barrier wait
// (Peer.waitPeerUpBarrier). The values start at one, so the zero value is no
// outcome and the wait never answers it.
type peerUpBarrierOutcome uint8

const (
	peerUpBarrierOpened       peerUpBarrierOutcome = iota + 1 // every barrier plugin took delivery, or none was expected
	peerUpBarrierTimedOut                                     // peerUpBarrierTimeout passed on a live session
	peerUpBarrierSessionEnded                                 // the session the sync serves ended first
)

// waitPeerUpBarrier blocks until every barrier plugin has taken delivery of the
// peer-up event, until peerUpBarrierTimeout, or until session ends, and reports
// which of the three ended the wait. session is the one the calling initial
// sync serves.
//
// Returns immediately when nothing is expected, and in production it nearly
// always does. The dispatcher delivers the peer-up event to each barrier plugin
// and waits for its answer on the FSM callback goroutine, and the sync reads the
// barrier only after that notification has returned (deliverPeerState,
// bgp/server/events.go, and Peer.startEstablishedSession): an acknowledgement
// opens the barrier, and a refusal lowers the expected count to what was
// acknowledged, which opens it too. The wait is reached with the barrier still
// shut only when the dispatcher could not find the peer to record a signal or
// the lowered count (Reactor.SignalPeerUpBarrier, Reactor.SetPeerUpBarrier).
//
// Bounded on purpose. A plugin that never takes delivery must not wedge
// establishment, so the timeout releases the End-of-RIB -- and says so, because
// past that point a peer treating the End-of-RIB as "I am a registered forward
// target" is being told something the engine could not confirm. A session that
// ends first ends the wait at once and logs no warning: its sync owes nothing
// more, and its join in the runOnce session-end defer (Session.endInitialSync)
// MUST NOT wait out the timeout.
func (p *Peer) waitPeerUpBarrier(session *Session) peerUpBarrierOutcome {
	p.mu.RLock()
	expected := p.peerUpExpected
	ready := p.peerUpReady
	p.mu.RUnlock()

	if expected == 0 || ready == nil {
		return peerUpBarrierOpened
	}

	select {
	case <-ready:
		return peerUpBarrierOpened
	case <-session.Done():
		return peerUpBarrierSessionEnded
	case <-p.clock.After(peerUpBarrierTimeout):
		session.pluginReadiness.PeerUpRefused()
		routesLogger().Warn("peer-up barrier timeout; end-of-rib no longer implies every plugin registered this peer", "code", bgpserver.CodeDoctorBGPPluginsNotReady, "fix", bgpserver.PluginEventsUndeliveredFix,
			"peer", p.settings.Address,
			"acknowledged", p.peerUpCount.Load(),
			"expected", expected,
			"timeout", peerUpBarrierTimeout)
		return peerUpBarrierTimedOut
	}
}

// recvContext returns the receive encoding context.
// Used when parsing routes received FROM this peer.
// Returns nil if session is not established.
func (p *Peer) recvContext() *bgpctx.EncodingContext {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.recvCtx
}

// sessionAdvertisedLLGR reports whether the OPEN the peer's current session
// sent carried the LLGR Capability, false when the peer has no session. Safe for
// concurrent use: p.mu guards the session pointer, and Session.advertisedLLGR
// is an atomic load that takes no session lock.
func (p *Peer) sessionAdvertisedLLGR() bool {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()
	if session == nil {
		return false
	}
	return session.advertisedLLGR()
}

// recvContextID returns the receive context ID.
// Used for fast compatibility checks.
func (p *Peer) recvContextID() bgpctx.ContextID {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.recvCtxID
}

// sendContext returns the send encoding context.
// Used when encoding routes TO this peer.
// Returns nil if session is not established.
func (p *Peer) sendContext() *bgpctx.EncodingContext {
	return p.sendCtx.Load()
}

// sendContextID returns the send context ID.
// Used for fast compatibility checks.
func (p *Peer) sendContextID() bgpctx.ContextID {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.sendCtxID
}

// setEncodingContexts creates and stores encoding contexts from negotiation.
// Called when session transitions to Established.
func (p *Peer) setEncodingContexts(neg *capability.Negotiated) {
	p.mu.Lock()

	p.recvCtx = bgpctx.FromNegotiatedRecv(neg)
	if p.recvCtx != nil {
		id, err := bgpctx.Registry.Register(p.recvCtx)
		if err != nil {
			reactorLogger().Error("context ID exhausted for recv context", "code", codeDoctorBGPContextExhausted,
				"peer", p.addrString, "error", err, "fix", privilege.RestartRemedy())
		} else {
			p.recvCtxID = id
		}
	}

	sctx := bgpctx.FromNegotiatedSend(neg)
	p.sendCtx.Store(sctx)
	if sctx != nil {
		id, err := bgpctx.Registry.Register(sctx)
		if err != nil {
			reactorLogger().Error("context ID exhausted for send context", "code", codeDoctorBGPContextExhausted,
				"peer", p.addrString, "error", err, "fix", privilege.RestartRemedy())
		} else {
			p.sendCtxID = id
		}
	}

	// Capture this connection before releasing mu. A write callback acquires
	// p.mu, so context publication MUST NOT wait for writeMu while holding it.
	session := p.session
	recvCtxID, sendCtxID := p.recvCtxID, p.sendCtxID
	p.mu.Unlock()

	if session != nil {
		session.setRecvCtxID(recvCtxID)
		session.setSendCtxID(sendCtxID)
	}

	p.refreshForwardFacts()
}

// initialReplayToken is published only while this connection's initial routing
// update is owed. The writer MUST match both the token and that live phase;
// a delayed old UP event cannot authorize replay on another connection.
func (p *Peer) initialReplayToken() uint64 {
	session := p.currentSession()
	if session == nil {
		return 0
	}
	if !session.initialSyncEOROwed.Load() && !p.initialUpdateOwed.Load() {
		return 0
	}
	return session.initialReplay.Load()
}

// RemoteRouterID returns the peer's BGP Identifier from their OPEN message.
// Returns 0 if session has not been established or has been torn down.
// Used by route reflection to set ORIGINATOR_ID (RFC 4456 Section 8).
func (p *Peer) RemoteRouterID() uint32 {
	return p.remoteRouterID.Load()
}

// hasAdvertised reports whether this peer's CURRENT connection has been sent an
// UPDATE that makes a destination reachable.
//
// RFC 4271 Section 4.3 identifies a withdrawn route "in the context of the BGP
// speaker - BGP speaker connection to which it has been previously advertised",
// so the question is asked of the connection and not of the peer: a peer with
// no session has advertised nothing, and so has one whose session was replaced.
// The state itself is Session.advertised, set at the three points a message
// reaches the socket (session_write.go).
func (p *Peer) hasAdvertised() bool {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return false
	}
	return session.advertised.Load()
}

// clearEncodingContexts clears the encoding contexts and the Adj-RIB-Out.
// Called when session is torn down.
//
// The Adj-RIB-Out goes with them for the same reason: it models what the PEER
// holds, and RFC 4271 Section 6.3 has a receiver delete every route learned over
// a session that closed. A table kept across the teardown would suppress the
// re-advertisement the next session is owed.
func (p *Peer) clearEncodingContexts() {
	p.fwdFacts.Store(nil)
	if !p.initialUpdateOwed.Load() {
		p.adjOut.dropReplayedOperators()
	}
	p.adjOut.reset()
	p.thirdPartyGlobals.reset()
	p.clearReadvertiseWarning()

	p.mu.Lock()
	defer p.mu.Unlock()

	p.recvCtx = nil
	p.recvCtxID = 0
	p.sendCtx.Store(nil)
	p.sendCtxID = 0
	p.remoteRouterID.Store(0)
}

// SetReactor sets the reactor reference.
// Called by Reactor.AddPeer().
func (p *Peer) SetReactor(r *Reactor) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reactor = r
}

// pluginCapabilitySnapshot captures capabilities declared by API plugins once
// and derives both the raw declaration index and the wire offer from that read.
// The returned snapshot MUST remain immutable after publication to a Session.
// Resolves the peer's name, its address and, for a peer built from a dynamic
// group's template, that group -- in one query, so per-peer and per-group
// declarations are not lost behind a plugin's global ones.
//
// It also writes the two bits of code 64 that report on a restart of Ze
// (RFC 4724 Section 4.1). The Restart State bit follows the start and this
// peer's first Established session, never a time. The Forwarding State bit
// follows the window of a planned restart (RestartUntil).
func (p *Peer) pluginCapabilitySnapshot() pluginCapabilitySnapshot {
	injected := p.pluginCapabilityDeclarations()
	if len(injected) == 0 {
		return pluginCapabilitySnapshot{}
	}
	declarations := pluginDeclarationIndex(injected)
	p.mu.RLock()
	r := p.reactor
	settings := p.settings
	p.mu.RUnlock()

	restartUntil, forwardingPreserved := r.instanceRestartFlags(settings.NetworkInstance)
	inRestartWindow := !restartUntil.IsZero() && p.clock.Now().Before(restartUntil)
	injected = restartFlagsFor(injected, r.owesRestartState(settings), inRestartWindow, forwardingPreserved)

	caps := make([]capability.Capability, len(injected))
	for i, ic := range injected {
		caps[i] = capability.NewPlugin(ic.Code, ic.Value)
	}
	return pluginCapabilitySnapshot{declarations: declarations, capabilities: caps}
}

// pluginCapabilityDeclarations returns what the injector store declares for
// this peer, as the plugins wrote it: before the restart flags
// pluginCapabilitySnapshot sets, so the reload probe comparing snapshots sees a
// declaration change, and never the end of the restart window or of the Restart
// State bit.
func (p *Peer) pluginCapabilityDeclarations() []plugin.InjectedCapability {
	p.mu.RLock()
	r := p.reactor
	settings := p.settings
	p.mu.RUnlock()

	if r == nil {
		return nil
	}
	return r.capabilityDeclarationsFor(settings)
}

// capabilityDeclarationsFor returns what the injector store declares for the
// peer settings describes, or for the members of the dynamic group whose
// template it is.
func (r *Reactor) capabilityDeclarationsFor(settings *PeerSettings) []plugin.InjectedCapability {
	switch {
	case r.pluginCapabilitySeam != nil:
		return r.pluginCapabilitySeam(capabilitySelectors(settings)...)
	case r.api != nil:
		return r.api.GetPluginCapabilitiesForSelectorsInInstance(settings.NetworkInstance, capabilitySelectors(settings)...)
	}
	return nil
}

// capabilitySelectors returns the names under which a plugin can have declared a
// capability for this peer: its name first, then its IP address (plugins may key by
// either), then the group a dynamic peer was built from.
//
// The whole list goes to the injector in one call. Every answer carries the
// plugin-declared GLOBAL capabilities, so probing one selector at a time and stopping at
// the first non-empty result stops at the globals and never reaches the address or the
// group. One plugin declaring one global capability was enough to cost every peer its
// own declarations.
func capabilitySelectors(settings *PeerSettings) []string {
	// A dynamic peer is created from its group's template when the connection
	// arrives (reactor.tryCreateDynamicPeer), so neither its generated name
	// ("dyn-<addr>") nor its address appears in the config a plugin read. Its
	// group's name does, and buildDynamicPeerSettings put it here.
	//
	// Gated on IsDynamic so a STATIC peer can never draw a capability declared
	// for a group: a peer and a group may share a name (nothing compares the
	// two namespaces in config.ResolveBGPTree), and the prefix
	// configjson.CapabilityGroupKey adds is what separates them in the one
	// string space rpc.CapabilityDecl.Peers gives both.
	var dynamicGroup string
	if settings.IsDynamic {
		dynamicGroup = settings.GroupName
	}
	// configjson.PeerSelectors is the one declaration of this set.
	return configjson.PeerSelectors(settings.Name, settings.Address, dynamicGroup)
}

// openPolicyPlugins names the plugins that hold OPEN-validation policy for THIS peer
// alone, sorted, and returns nothing for a peer that no plugin singled out.
//
// broadcastValidateOpen (internal/component/bgp/server/validate.go) requires an answer
// from every name in this list, and refuses the OPEN when one does not answer. The list
// is therefore what separates a peer whose RFC 9234 role pair was checked from one whose
// check silently did not run.
func (p *Peer) openPolicyPlugins() []string {
	p.mu.RLock()
	r := p.reactor
	settings := p.settings
	p.mu.RUnlock()

	if r == nil || r.api == nil {
		return nil
	}

	return r.api.PluginsWithPerPeerOpenPolicyInInstance(settings.NetworkInstance, capabilitySelectors(settings)...)
}

// getPluginFamilies returns decode families declared by plugins attached to
// THIS peer in the compiled delivery graph (owner decision 2026-12-06,
// Choice 1 Option A).
//
// Used as callback for Session.setPluginFamiliesGetter(). A peer with no
// explicit `family` block and no attached decode plugin receives nil so
// capability.Negotiate applies RFC 4271 implicit ipv4/unicast without
// advertising unrelated loaded decode plugins (FlowSpec, BGP-LS, MUP, etc.).
func (p *Peer) getPluginFamilies() []string {
	p.mu.RLock()
	r := p.reactor
	p.mu.RUnlock()

	if r == nil || r.api == nil {
		return nil
	}
	g := r.DeliveryGraph()
	if g == nil {
		return nil
	}

	return r.api.DecodeFamiliesForPlugins(g.ProcessListForPeerInInstance(p.networkInstance(), p.addrString))
}

// checkOpenSize builds this peer's OPEN message through the single OPEN
// producer (buildOpenMessage) and returns an *OpenTooLargeError when it
// exceeds the RFC 8654 Section 6 4096-octet ceiling.
func (p *Peer) checkOpenSize() *OpenTooLargeError {
	settings := p.settingsSnapshot()
	plugins := p.pluginCapabilitySnapshot()
	_, err := buildOpenMessage(settings, settings.Capabilities, p.getPluginFamilies, &p.asMigrationFallback, plugins)
	if err == nil {
		return nil
	}
	if tooLarge, ok := errors.AsType[*OpenTooLargeError](err); ok {
		return tooLarge
	}
	return nil
}

// holdOpenTooLarge records that this peer was left unstarted because its OPEN
// message exceeds 4096 octets and logs the declared doctor code.
func (p *Peer) holdOpenTooLarge(err *OpenTooLargeError) {
	p.openTooLarge.Store(err)
	peerLogger().Error("peer not started: OPEN message exceeds 4096-octet RFC 8654 limit",
		"code", CodeDoctorBGPOpenTooLarge,
		"fix", err.Fix,
		"peer", p.peerAddrLabel(),
		"owner", err.Owner,
		"size", err.Size,
		"limit", err.Limit,
		"capabilities", summarizeCapabilitySet(err.Capabilities),
	)
}

func (p *Peer) clearOpenTooLarge() {
	p.openTooLarge.Store(nil)
}

func (p *Peer) openTooLargeRefusal() *OpenTooLargeError {
	return p.openTooLarge.Load()
}

// validateOpen checks router-ID uniqueness and delegates OPEN validation to plugins.
// Used as callback for Session.setOpenValidator().
func (p *Peer) validateOpen(session *Session, peerAddr string, remote *message.Open) error {
	proposal, err := session.openProposal()
	if err != nil {
		return err
	}
	local := proposal.message
	p.mu.RLock()
	r := p.reactor
	settings := p.settings
	p.mu.RUnlock()

	if r == nil {
		return nil
	}

	// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer that should be unique within an AS."
	// The peer CLAIMS its identifier here, while its OPEN is validated -- so two peers of one
	// AS presenting one identifier at the same instant see each other, whatever the scheduler
	// does. One router peering over both IPv4 and IPv6 is such a pair, so by default the
	// second one is accepted with a warning. bgp/session/allow-shared-router-id drops the
	// warning or refuses the second peer (SharedRouterIDPolicy).
	//
	// This is independent of RFC 6286 Section 2.2 (a zero identifier, or this speaker's OWN
	// identifier from an internal peer), which Session.validateOpenIdentifier has already
	// rejected on both OPEN rails and which no policy relaxes.
	peerAS := proposal.judgedPeerAS(remote)
	inst := canonicalInstance(settings.NetworkInstance)
	routerIDs := r.routerIDsFor(inst)
	switch r.sharedRouterIDPolicyFor(inst) {
	case SharedRouterIDRefuse:
		conflictAddr, claimed := routerIDs.claim(p, session, settings.Address, peerAS, remote.BGPIdentifier)
		if !claimed {
			return &routerIDConflictError{
				conflictAddr: conflictAddr,
				peerAS:       peerAS,
				bgpID:        remote.BGPIdentifier,
			}
		}
	case SharedRouterIDAccept:
		routerIDs.claimShared(p, session, settings.Address, peerAS, remote.BGPIdentifier)
	case SharedRouterIDUnset:
		other, shared := routerIDs.claimShared(p, session, settings.Address, peerAS, remote.BGPIdentifier)
		if shared {
			p.warnRouterIDShared(other, peerAS, remote.BGPIdentifier)
		}
	}

	if r.eventDispatcher == nil {
		p.publishValidatedRouterID(session, remote.BGPIdentifier)
		return nil
	}

	// The group travels with the peer id. A peer created from a dynamic group's
	// template appears in the operator's config document under neither its
	// generated name ("dyn-<addr>") nor its address. Its group's name is the one
	// identity it shares with that document, and buildDynamicPeerSettings put it
	// here. A plugin without the group resolves no config for such a peer. For
	// bgp-role that skipped every RFC 9234 Section 4.2 OPEN check.
	//
	// The clock reading orders this OPEN against the peer's state events, which
	// a plugin receives on another loop (rpc.ValidateOpenInput.Generation): a
	// removal issues a generation as it deletes its peer (doRemovePeer), so the
	// removal of an earlier peer of this name is at or below this reading, and
	// this peer's own removal is above it.
	//
	// The session keeps the request: a plugin that starts later is given this
	// OPEN again under the same generation (repeatOpens). It is stored BEFORE the
	// broadcast reads which plugins run, so that a plugin the broadcast misses
	// finds it. A refused OPEN is not repeated.
	generation := forwardGenerationClock.Load()
	_, provisional := session.negotiationEpoch.(*privateNegotiationEpoch)
	if !provisional {
		session.setAskedOpen(&askedOpen{generation: generation, local: local, remote: remote})
	}
	verdict := r.eventDispatcher.BroadcastValidateOpen(peerAddr, settings.GroupName, generation, provisional, p.openPolicyPlugins(), local, remote)
	p.recordOpenValidation(verdict, session.connectionID, provisional)
	if verdict != nil {
		session.setAskedOpen(nil)
		return verdict
	}
	p.publishValidatedRouterID(session, remote.BGPIdentifier)
	return nil
}

// publishValidatedRouterID publishes only the selected connection's validated
// identity. A pending connection owns its own OPEN and claim; it must not
// replace the identity used by the incumbent's route-reflection work.
// Safe for concurrent use. The caller MUST have accepted the OPEN first.
// RFC 4456 Section 8: "This attribute will carry the BGP Identifier of the originator of the route in the local AS."
func (p *Peer) publishValidatedRouterID(session *Session, identifier uint32) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.session == session {
		p.remoteRouterID.Store(identifier)
	}
}

// sessionPeerAS returns the AS a session's peer is judged by: the CONFIGURED remote AS when
// the session has one, and the AS the peer advertises in its OPEN when it does not.
//
// It is the ONE answer to that question. Every AS-scoped decision taken at or before
// establishment reads it: the RFC 6286 Section 2.1 identifier claim (validateOpen), the
// Section 2.2 internal-peer test (validateOpenIdentifier), the Section 2.3 equal-identifier
// tie-break (detectCollision), and the identity the capability negotiation carries
// (negotiateWith). They were four copies of these two branches, and each copy that was
// missed read a configured 0 as if it were an AS.
//
// The configured value comes first because a session's own AS facts must not be derived from
// what the peer advertised (session_as_migration.go). A DYNAMIC peer has no configured AS to
// prefer: buildDynamicPeerSettings leaves PeerAS 0 and resolveDynamicPeerSettings fills it at
// establishment, strictly after every caller above, so the OPEN is the only source there.
// validateOpenPeerAS has already refused an OPEN whose advertised AS is not one this session
// accepts (session_open_as.go), so the fallback widens nothing the peer can claim.
//
// localASN4 says whether this session advertises the Four-octet AS capability. It decides
// which OPEN field names the peer (capability.OpenPeerAS), so the fallback reads
// the same AS validateOpenPeerAS judged.
func sessionPeerAS(configured uint32, localASN4 bool, remote *message.Open) uint32 {
	if configured != 0 {
		return configured
	}
	if remote == nil {
		return 0
	}
	return openAdvertisedAS(remote, localASN4)
}

// openAdvertisedAS returns the AS a peer advertises in its OPEN, per RFC 6793:
// the 4-byte ASN from the AS4 capability when present and this session advertises
// the capability too (localASN4, capability.OpenPeerAS), else the
// two-octet My AS.
//
// It parses the capability out of OptionalParams rather than reading
// message.Open.ASN4, which is NEVER set on a received OPEN -- UnpackOpen does not
// populate it and no other code assigns it, so a `remote.ASN4 > 0` test is dead.
// The consequence of that dead branch was not cosmetic: every 4-byte-AS peer
// whose settings carry no AS fell through to My AS, which RFC 6793 requires such
// a speaker to send as AS_TRANS (23456). All of them then claimed their BGP
// Identifier in one shared 23456 bucket, so two peers in genuinely DIFFERENT
// 4-byte ASes that legitimately share an identifier collided and the second was
// refused with Bad BGP Identifier -- a rejection RFC 6286 Section 2.1 does not
// license, since its uniqueness requirement is scoped per-AS.
//
// Capability parse errors are swallowed deliberately: this runs before
// negotiation, where a malformed capability gets its own OPEN error with the
// right subcode (rejectOpenCapabilityError). Falling back to My AS here keeps
// that the single place a capability problem is reported.
//
// A capability AS of zero falls back to My AS: validateOpenPeerAS refuses that OPEN on
// both rails (RFC 7607 Section 2), and this answer must not be the zero sentinel.
func openAdvertisedAS(remote *message.Open, localASN4 bool) uint32 {
	caps, err := capability.ParseFromOptionalParams(remote.OptionalParams, remote.ExtendedParams)
	if err != nil {
		return uint32(remote.MyAS)
	}
	// RFC 6793 Section 4.1
	if advertised := capability.OpenPeerAS(remote.MyAS, caps, localASN4); advertised != 0 {
		return advertised
	}
	return uint32(remote.MyAS)
}

// releaseSessionRouterIDClaim gives up only the ending connection's identifier.
// The caller MUST join its OPEN work first, so no claim can follow this release.
// Safe for concurrent use and for a Session holding nothing.
// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer that should be unique within an AS."
func (p *Peer) releaseSessionRouterIDClaim(session *Session) {
	p.mu.RLock()
	r := p.reactor
	inst := canonicalInstance(p.settings.NetworkInstance)
	p.mu.RUnlock()
	if r == nil {
		return
	}
	if r.routerIDsFor(inst).releaseSession(p, session) {
		clearRouterIDSharedInInstance(inst, p.peerAddrLabel())
	}
}

// releaseRouterIDClaim drops every identifier held by this Peer when it is
// removed or its run loop ends. Removal may release immediately; the lifecycle
// owner MUST release again after joining OPEN work. A Peer holding nothing is a no-op.
// RFC 6286 Section 2.1.
func (p *Peer) releaseRouterIDClaim() {
	p.mu.RLock()
	r := p.reactor
	inst := canonicalInstance(p.settings.NetworkInstance)
	p.mu.RUnlock()

	if r == nil {
		return
	}
	p.releaseRouterIDClaimWith(inst, r.routerIDsFor(inst))
}

// releaseRouterIDClaimWith drops every identifier held by this Peer from claims
// without reacquiring r.mu. Callers already holding r.mu pass
// r.routerIDsForLocked(inst) here so removing a named-instance peer never
// deadlocks on r.mu.
func (p *Peer) releaseRouterIDClaimWith(inst string, claims *routerIDClaims) {
	if claims == nil {
		return
	}
	// Only the release that dropped a claim clears the warning. A later one can
	// run after a new Peer at the same address raised its own.
	if claims.release(p) {
		clearRouterIDSharedInInstance(inst, p.peerAddrLabel())
	}
}

// addPathFor returns whether ADD-PATH is negotiated for the given family.
// RFC 7911: ADD-PATH requires 4-byte path identifier prefix on NLRI.
// Returns false if session not established.
func (p *Peer) addPathFor(fam family.Family) bool {
	ctx := p.sendCtx.Load()
	if ctx == nil {
		return false
	}
	return ctx.AddPath(fam)
}

// asn4 returns whether 4-byte ASN is negotiated.
// RFC 6793: ASN4 determines 2-byte vs 4-byte AS numbers in AS_PATH.
// Returns true if session not established (default to modern).
func (p *Peer) asn4() bool {
	ctx := p.sendCtx.Load()
	if ctx == nil {
		return true
	}
	return ctx.ASN4()
}

// linkLocalOnlyNextHopPermitted reports whether this session may send a 16-octet
// Link-Local-only Next Hop field for an NLRI of fam.
//
// The rule itself is attribute.LinkLocalOnlyNextHopPermitted, which quotes the
// two sentences behind it. This method supplies the session's two answers: what
// capability 77 negotiated to (NegotiatedCapabilities.LinkLocalNextHop,
// negotiated.go), and whether RFC 8950 Extended Next Hop Encoding was negotiated
// for this family, which Section 5 makes the second half of the combination.
//
// A session with no negotiation state yet answers false for both, so the form is
// refused until the OPEN exchange has settled it.
func (p *Peer) linkLocalOnlyNextHopPermitted(fam family.Family) bool {
	nc := p.negotiated.Load()
	ctx := p.sendCtx.Load()
	return attribute.LinkLocalOnlyNextHopPermitted(
		rfc8950Family(fam),
		nc != nil && nc.LinkLocalNextHop,
		ctx != nil && ctx.ExtendedNextHopFor(fam) == family.AFIIPv6,
	)
}

// resolveNextHop returns the actual IP address for a RouteNextHop policy.
// Self names the connected session endpoint, not a configured listener address.
//
// RFC 4271 Section 5.1.3 - NEXT_HOP attribute.
// RFC 5549/8950 - Extended Next Hop Encoding.
//
// An IPv6 link-local address is refused on a session that may not carry the
// form it produces (linkLocalOnlyNextHopPermitted). The refusal is here,
// on the one function every origination rail resolves through, rather than at
// each of them: a route the speaker cannot encode conformantly is left out of
// the announcement, which is what draft-ietf-idr-linklocal-capability Section 4
// asks for -- "If, after completing these procedures, there are no IPv6 next hop
// addresses included in the next hop, the BGP route MUST not be advertised to
// its peer" -- and each caller already logs the skip.
// resolveNextHop resolves nh against session and fam.
// The caller binds self to the session that will write the UPDATE.
// Queued operations retain the policy, so reconnecting cannot replay an old
// connection's resolved address as though it were an explicit next hop.
func (p *Peer) resolveNextHop(session *Session, nh bgptypes.RouteNextHop, fam family.Family) (netip.Addr, error) {
	addr, _, err := p.resolveNextHopIntent(session, nh, fam)
	return addr, err
}

// resolveNextHopIntent resolves nh against session and fam, and also reports
// whether the resolved origination intent was next-hop self (either explicitly
// requested via NextHopSelf or selected by NextHopDefault).
func (p *Peer) resolveNextHopIntent(session *Session, nh bgptypes.RouteNextHop, fam family.Family) (addr netip.Addr, self bool, err error) {
	switch nh.Policy {
	case bgptypes.NextHopDefault:
		p.mu.RLock()
		chosen, chosenErr := defaultOriginationNextHop(p.settings, nh.Addr)
		p.mu.RUnlock()
		if chosenErr != nil {
			return netip.Addr{}, false, chosenErr
		}
		return p.resolveNextHopIntent(session, chosen, fam)
	case bgptypes.NextHopExplicit:
		// An invalid explicit address is left to the wire builder, which refuses
		// it (errAnnounceNextHopUnencodable). No builder knows the negotiated
		// Extended Next Hop pairs, so the family check is made here.
		addr = nh.Addr
		// RFC 8950 Section 4: "A BGP speaker MUST only advertise the IPv4 or
		// VPN-IPv4 NLRI with an IPv6 next hop to a BGP peer if the BGP speaker
		// has first ascertained via the BGP Capability Advertisement that the BGP
		// peer supports the Extended Next Hop Encoding capability for the
		// relevant AFI/SAFI pair."
		// RFC 8950 Section 3: the gate covers only the families it extends.
		if rfc8950Family(fam) && addr.Is6() && !p.canUseNextHopFor(addr, fam) {
			return netip.Addr{}, false, p.nextHopIncompatible(session, addr, fam)
		}
	case bgptypes.NextHopSelf:
		self = true
		addr = connectedLocalAddress(session)
		if !addr.IsValid() {
			return netip.Addr{}, false, ErrNextHopSelfNoLocal
		}
		// RFC 4659 Section 3.2.1.2: when VPN-IPv6 runs over an IPv4 transport
		// session, next-hop self encodes the local IPv4 address as an IPv4-mapped
		// IPv6 address (::ffff:a.b.c.d).
		if addr.Is4() {
			profile := attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI))
			if profile.EncodeIPv4Mapped {
				addr = profile.SelectAddress(addr, true)
			}
		}
		if !p.canUseNextHopFor(addr, fam) {
			return netip.Addr{}, false, p.nextHopIncompatible(session, addr, fam)
		}
	case bgptypes.NextHopUnset:
		return netip.Addr{}, false, ErrNextHopUnset
	default:
		// API-supplied policies form an open set; unknown values remain unset errors.
		return netip.Addr{}, false, ErrNextHopUnset
	}
	if p.linkLocalOnlyNextHopRefused(addr, fam) {
		return netip.Addr{}, false, ErrNextHopLinkLocalOnly
	}
	return addr, self, nil
}

// defaultOriginationNextHop chooses the policy for a locally originated route.
// The candidate is its internal gateway, not an explicit BGP API override.
//
// RFC 4271 Section 5.1.3: "By default (if none of the above conditions apply),
// the BGP speaker SHOULD use the IP address of the interface that the speaker
// uses to establish the BGP connection to peer X in the NEXT_HOP attribute."
// An internal peer keeps the gateway unless it is IPv6 link-local or names that peer.
// External third-party next hops are optional; the default here is self unless
// the peer's static export policy selects next-hop:unchanged.
func defaultOriginationNextHop(s *PeerSettings, candidate netip.Addr) (bgptypes.RouteNextHop, error) {
	if !candidate.IsValid() {
		return bgptypes.RouteNextHop{}, ErrNextHopUnset
	}
	if intent, static := staticExportNextHop(s.ExportPolicy); static {
		switch intent.Mode {
		case policychain.NextHopModeUnchanged:
			return bgptypes.NewNextHopExplicit(candidate), nil
		case policychain.NextHopModeSelf:
			return bgptypes.NewNextHopSelf(), nil
		case policychain.NextHopModeAuto, policychain.NextHopModeExplicit, policychain.NextHopModeUnspecified:
			// Apply RFC 4271 Section 5.1.3 default below.
		default:
			panic("BUG: reactor: invalid policychain.NextHopMode")
		}
	}
	if !s.IsIBGP() {
		return bgptypes.NewNextHopSelf(), nil
	}
	// The IPv6 gateway's interface scope does not identify a next hop on
	// this BGP session. Use self before checking its advertised wire form.
	if candidate.Is6() {
		if candidate.IsLinkLocalUnicast() {
			return bgptypes.NewNextHopSelf(), nil
		}
	}
	if candidate == s.Address {
		return bgptypes.NewNextHopSelf(), nil
	}
	return bgptypes.NewNextHopExplicit(candidate), nil
}

// linkLocalOnlyNextHopRefused reports whether addr, written alone in the Next
// Hop field for an NLRI of fam, is a Link-Local-only Next Hop this session may
// not carry (linkLocalOnlyNextHopPermitted).
//
// It is the ONE test for that refusal. The announce rail asks it of the address
// it resolves (resolveNextHop above), and the two forward rails ask it of the
// next hop they emit, written or received (egressNextHopLinkLocalOnlyRefused,
// forward_next_hop.go).
// Next hop self resolves to the session's connected endpoint on every rail, and
// on a session that runs over a link-local address that endpoint is link-local,
// so a rail that skipped this test would send what the others refuse.
func (p *Peer) linkLocalOnlyNextHopRefused(addr netip.Addr, fam family.Family) bool {
	if !addr.Is6() {
		return false
	}
	if !addr.IsLinkLocalUnicast() {
		return false
	}
	return !p.linkLocalOnlyNextHopPermitted(fam)
}

// safiVPNMulticast is SAFI 129, Multicast for BGP/MPLS IP VPNs (RFC 6513,
// RFC 6514). No Ze family decodes it; RFC 8950 names it.
const safiVPNMulticast family.SAFI = 129

// rfc8950Family reads the capability scope from the authoritative field profile.
// Explicit origination and forwarding therefore select the same exact pair.
//
// Another AFI 1 family defines its own next hop and is not governed by RFC 8950:
// IPv4 SR Policy (1/73), for one, takes an IPv6 next hop under RFC 9830
// Section 2.1 (canUseNextHopFor).
func rfc8950Family(fam family.Family) bool {
	// RFC 8950 Section 3: the profile declares the extended IPv4 families.
	return attribute.MPNextHopProfile(attribute.AFI(fam.AFI), attribute.SAFI(fam.SAFI)).ExtendedIPv6
}

// canUseNextHopFor checks if addr is valid as next-hop for family.
// Natural match (IPv4 for IPv4, IPv6 for IPv6) always allowed.
// Cross-family allowed if Extended NH capability negotiated.
//
// RFC 5549/8950: Extended Next Hop Encoding for cross-family next-hops.
func (p *Peer) canUseNextHopFor(addr netip.Addr, fam family.Family) bool {
	// RFC 9552 Section 5.5: link-state information "can be carried over
	// either an IPv4 BGP session or an IPv6 BGP session"; the next-hop
	// length specifies its address family. Neither LS SAFI requires
	// Extended Next Hop negotiation to use the transport's IP family.
	if fam.AFI == family.AFIBGPLS &&
		(fam.SAFI == family.SAFIBGPLinkState || fam.SAFI == family.SAFIBGPLinkStateVPN) {
		return addr.IsGlobalUnicast() || addr.IsLoopback() || addr.IsLinkLocalUnicast()
	}
	// RFC 9830 Section 2.1: "The next-hop network address field in SR Policy
	// SAFI (73) updates may be either a 4-octet IPv4 address or a 16-octet IPv6
	// address, independent of the SR Policy AFI." No Extended Next Hop pair is
	// involved.
	if fam.SAFI == family.SAFISRPolicy {
		return addr.Is4() || addr.Is6()
	}
	// Natural match - always allowed
	if addr.Is4() && fam.AFI == family.AFIIPv4 {
		return true
	}
	if addr.Is6() && fam.AFI == family.AFIIPv6 {
		return true
	}

	// Cross-family via Extended NH (RFC 5549/8950)
	ctx := p.sendCtx.Load()
	if ctx != nil {
		nhAFI := ctx.ExtendedNextHopFor(fam)
		if nhAFI != 0 {
			if addr.Is6() && nhAFI == family.AFIIPv6 {
				return true
			}
			if addr.Is4() && nhAFI == family.AFIIPv4 {
				return true
			}
		}
	}
	return false
}

// State returns the current peer state.
func (p *Peer) State() PeerState {
	return PeerState(p.state.Load())
}

// forwardGenerationClock issues every forward generation in the process.
// Departures and Adj-RIB-Out exclusions name a source by address and compare
// generations across Peer objects, so one Peer's count would restart low on a
// Peer rebuilt for the same address, and a departure queued by the old Peer
// would owe, or keep excluded, routes the new one wrote. One clock orders them
// all. Safe for concurrent use.
var forwardGenerationClock atomic.Uint64

// sourcePolicyEpochClock issues policy provenance independently of session
// generations and targeted source revocations. Safe for concurrent use.
var sourcePolicyEpochClock atomic.Uint64

// advanceSourcePolicyEpoch invalidates prior policy admissions without changing
// the session. The coordinator MUST close receive admission before calling and
// settle affected destination writers under their writeMu before resuming input.
// Writers MUST compare captured provenance under that same writeMu. Safe for
// concurrent use; a concurrent newer advance is never overwritten.
func (p *Peer) advanceSourcePolicyEpoch() uint64 {
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	p.sourcePolicyRestored = 0
	return p.advanceSourcePolicyEpochLocked()
}

// advanceSourcePolicyEpochLocked issues the epoch and leaves sourcePolicyRestored to
// its caller, which MUST hold sourcePolicyMu.
func (p *Peer) advanceSourcePolicyEpochLocked() uint64 {
	next := sourcePolicyEpochClock.Add(1)
	for {
		current := p.sourcePolicyEpoch.Load()
		if current >= next {
			return current
		}
		if p.sourcePolicyEpoch.CompareAndSwap(current, next) {
			return next
		}
	}
}

// forwardGenerationCut makes an advance (the clock's issue and the Peer's
// store) indivisible against a recovery round's source snapshot
// (reactorAPIAdapter.recoverySources): advances share it, the snapshot holds
// it alone. Without it an advance could issue g before the snapshot read the
// clock and store it after the snapshot read the Peer, or issue g after the
// clock read and store it before the Peer read, and the snapshot's clock
// would then not separate the sessions its receipts name from the ones they
// do not. Lock order: Reactor.mu first, then this. Nothing is called while it
// is held except atomic loads and stores.
var forwardGenerationCut sync.RWMutex

// advanceForwardGeneration moves the peer to a generation newer than every
// generation issued so far, to any Peer. It never moves the peer backward: of
// two concurrent advances, the later issue stands, and a store that lost the
// race finds the peer already past it. The loop is bounded, because each
// failed swap means another advance stored a larger value. The issue and the
// store happen under forwardGenerationCut, so a recovery snapshot sees both
// or neither. Safe for concurrent use.
func (p *Peer) advanceForwardGeneration() {
	forwardGenerationCut.RLock()
	defer forwardGenerationCut.RUnlock()
	next := forwardGenerationClock.Add(1)
	for {
		current := p.forwardGeneration.Load()
		if current >= next {
			return
		}
		if p.forwardGeneration.CompareAndSwap(current, next) {
			return
		}
	}
}

// setState updates state and calls callback.
//
// Publishing PeerStateEstablished advances the forward generation first. The
// initial-sync gate of the session is closed before this call, by its one
// production caller for Established (enterEstablished), which holds the
// session the gate belongs to.
func (p *Peer) setState(s PeerState) {
	if s == PeerStateEstablished {
		p.advanceForwardGeneration()
		if session := p.establishedSession.Load(); session != nil {
			session.publishedGeneration.Store(p.forwardGeneration.Load())
		}
	}
	old := p.changeState(s)
	if old == s {
		return
	}
	p.mu.RLock()
	cb := p.callback
	p.mu.RUnlock()
	if cb != nil {
		cb(old, s)
	}
}

// changeState stores s and, when the peer was in another state, updates what is
// derived from it: the counters, the gauge and the health record. It returns the state it replaced, and leaves the callback to its
// caller. It takes no p.mu, so its caller may hold that lock for reading.
func (p *Peer) changeState(s PeerState) PeerState {
	old := PeerState(p.state.Swap(int32(s)))
	if old == s {
		return old
	}
	if old == PeerStateEstablished {
		p.incrConnectionsDropped()
	}
	p.updatePeerStateMetric(old, s)
	if p.health != nil {
		p.health.onStateChange(old, s)
	}
	return old
}

// setConnectingOf moves the peer to Connecting because session is being ended,
// and reports whether it did. When the peer no longer holds session it writes
// nothing and answers false: the run loop has published the state since, and
// this write would land on the session that followed. Nothing publishes
// Established a second time, so that session would stay up and read as down.
//
// The state and everything derived from it change under one hold of p.mu.
// runOnce publishes the next session under p.mu (setSessionLocked), so the next
// session's own Established always comes after them. Lock order: p.mu, then the
// locks changeState takes. The callback runs with p.mu released. The caller
// MUST NOT hold p.mu. Safe for concurrent use.
func (p *Peer) setConnectingOf(session *Session) bool {
	p.mu.RLock()
	if p.session != session {
		p.mu.RUnlock()
		return false
	}
	old := p.changeState(PeerStateConnecting)
	cb := p.callback
	p.mu.RUnlock()
	if old == PeerStateConnecting {
		return true
	}
	if cb != nil {
		cb(old, PeerStateConnecting)
	}
	return true
}

// SetCallback sets the state change callback.
func (p *Peer) SetCallback(cb PeerCallback) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.callback = cb
}

// setReconnectDelay configures reconnection delays.
func (p *Peer) setReconnectDelay(min, max time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reconnectMin = min
	p.reconnectMax = max
}

// Start begins the peer goroutine with a background context.
func (p *Peer) Start() {
	p.StartWithContext(context.Background())
}

// StartWithContext begins the peer goroutine with the given context.
func (p *Peer) StartWithContext(ctx context.Context) {
	p.mu.Lock()
	if p.cancel != nil {
		p.mu.Unlock()
		return // Already running
	}
	p.ctx, p.cancel = context.WithCancel(ctx)
	runCtx := p.ctx
	p.mu.Unlock()

	// The next connection cycle is the operator's start, so runOnce fires
	// RFC 4271 Event 1 (ManualStart) for it, and Event 3 or Event 6 for every
	// cycle after (runOnce). Event 1's §8.2.2 clause zeroes the
	// ConnectRetryCounter, which is what an operator starting (or restarting)
	// a peer means.
	p.operatorStarted.Store(false)

	// p.stopping is deliberately NOT cleared here. Clearing it is the act of
	// beginning a new engine generation, and that authority belongs to
	// Reactor.StartWithContext, which clears it for every peer under the same
	// r.mu that Reactor.stop sets it under (reactor.go). This method has no such
	// lock and cannot order itself against a stop: Reactor.StartPeers reaches it
	// through OnRoutingActivate with r.mu released, so a SIGTERM landing
	// during plugin startup used to be answered by re-opening the outbound rail
	// on a peer the stop had already marked and notified.

	p.wg.Add(3)
	go p.run()
	go p.readvertiseWorker(runCtx)
	go p.filterRecheckWorker(runCtx)
}

// ConnectRetryCounter returns RFC 4271 Section 8 mandatory session attribute 2:
// "the number of times a BGP peer has tried to establish a peer session".
//
// It counts across connection cycles, not within one: the FSM §8.2.2 handlers
// raise it on every teardown the RFC gives a "increments the
// ConnectRetryCounter" clause and zero it on an operator start or stop. Read
// by Stats (peer_stats.go), which carries it to `show bgp peer | limit ip <ip>`
// and to the ze_bgp_connect_retry_counter gauge.
func (p *Peer) ConnectRetryCounter() uint32 {
	return p.connectRetryCounter.Load()
}

// shutdownNotify tells this peer's live session that the local system is being
// taken out of service, with Cease / Administrative Shutdown (RFC 4486 subcode
// 2). It is the ManualStop action of RFC 4271 Section 8.2.2, which OpenSent,
// OpenConfirm and Established all list, and Teardown is state-blind for the
// same reason: what it needs is an open socket, not a particular FSM state.
//
// It does NOT go through Peer.teardown, and the difference is the point. That
// path QUEUES the teardown when no session is up or when the initial routes are
// still going out, so the peer receives it after the queue drains -- and on the
// way to exit nothing drains it, so the queued NOTIFICATION would simply never
// be sent. A peer with no session here has nothing to say goodbye on and is
// skipped. Nor does it set PeerStateConnecting: this peer is not reconnecting.
func (p *Peer) shutdownNotify() {
	p.mu.Lock()
	session := p.session
	p.mu.Unlock()

	if session == nil {
		return
	}
	// Session.teardown returns nil on every path (session_connection.go): a
	// NOTIFICATION that cannot be written is reported where the cause is
	// known. A write that failed is logged by logNotifyErr (session.go,
	// "notification send failed"). A write path another writer held for the
	// whole wait is reported by the close that follows, under
	// doctor-bgp-write-path-held (Session.reportWritePathHeld). There
	// is nothing to branch on here, and a branch that cannot run reads as
	// coverage of a path nothing takes -- which is the defect this whole spec
	// was written about.
	_ = session.Teardown(message.NotifyCeaseAdminShutdown, "")
}

// sealSession is the peer's half of Reactor.stop's seal: it carries the seal to
// the one session that can still publish a connection.
//
// Marking p.stopping stops a NEW session being published (runOnce reads it inside
// the p.mu hold that publishes p.session), which leaves exactly one session per
// peer -- the one already published when the stop landed. That one is reached by
// the accept rail through acceptConnection, so the seal has to land ON it, and
// Session.connectionEstablished is where it is read (session_connection.go).
//
// It reads p.session under the same lock shutdownNotify does, and after the same
// mark, so the pairing is the one runOnce is written against: either the publish
// got in first and is sealed here, or it never happens.
//
// This is not shutdownNotify with the message removed. shutdownNotify runs on
// the notify path only, so without this a StopForRestart would seal no session
// at all, and it also spends up to shutdownNotifyBudget on the wire -- the seal
// must be in place before any of that starts.
func (p *Peer) sealSession() {
	p.mu.Lock()
	session := p.session
	var pendingSession *Session
	if candidate, ok := p.pending.(*incomingCandidate); ok {
		pendingSession = candidate.session
	}
	var inboundSession *Session
	if candidate := inboundCandidate(p.inbound); candidate != nil {
		inboundSession = candidate.session
	}
	p.mu.Unlock()

	if session != nil {
		session.seal()
	}
	if pendingSession != nil {
		if pendingSession != session {
			pendingSession.seal()
		}
	}
	if inboundSession != nil {
		if inboundSession != session {
			if inboundSession != pendingSession {
				inboundSession.seal()
			}
		}
	}
}

// Stop signals the peer to stop.
//
// A peer with a run loop is canceled, and its cleanup closes what the peer
// holds. A peer with no run loop (never started, or already cleaned up) has no
// cleanup to come, so Stop closes the connection its inbound slot holds: a
// connection the listener accepted before the start barrier opened would
// otherwise stay open with no owner, and the neighbor would wait on it for an
// OPEN that never comes. The close is a plain TCP close, with no NOTIFICATION:
// the daemon stop reaches here too, and StopForRestart owes silence. A caller
// that de-configures the peer rejects the connection first (stopWithCease).
func (p *Peer) Stop() {
	// Stop may precede asynchronous session teardown during configuration removal.
	// Fence already queued live UPDATEs before another peer can reuse the address.
	p.advanceForwardGeneration()
	p.mu.Lock()
	cancel := p.cancel
	p.mu.Unlock()

	if cancel != nil {
		cancel()
		return
	}
	discardInbound(p.takeUnstartedInbound())
}

// stopWithCease ends the peer the way a configuration change owes it: a Cease
// NOTIFICATION on the live session, then Stop. Stop alone only cancels a
// context, and the session then closes TCP with no NOTIFICATION at all.
//
// RFC 4486 Section 4: "If a BGP speaker decides to de-configure a peer, then
// the speaker SHOULD send a NOTIFICATION message with the Error Code Cease and
// the Error Subcode "Peer De-configured"."
//
// RFC 4486 Section 4: "If a BGP speaker decides to administratively reset the
// peering with a neighbor due to a configuration change other than the ones
// described above, then the speaker SHOULD send a NOTIFICATION message with the
// Error Code Cease and the Error Subcode "Other Configuration Change"."
//
// The caller picks the subcode, because only the caller knows which of the two
// decisions it made.
//
// The peer is marked stopping BEFORE the Cease, for the reason Reactor.stop
// marks every peer (peer.stopping): the teardown ends the session with
// ErrTeardown, which run() answers by dialing again with no wait, and the
// cancel in Stop comes after. Without the mark, the removed peer redials in
// that window and reaches Established. The cancel then closes that session
// with an Administrative Shutdown, and the remote reads it as the session the
// re-added peer should own. The peer is never started again: a restart or a
// rollback adds a new Peer.
func (p *Peer) stopWithCease(subcode uint8) {
	p.stopping.Store(true)

	p.mu.Lock()
	session := p.session
	p.mu.Unlock()

	if session != nil {
		// Session.teardown returns nil on every path: a NOTIFICATION that
		// cannot be written is logged where the write error exists
		// (logNotifyErr), as shutdownNotify also relies on.
		_ = session.Teardown(subcode, "")
	}
	// A peer that never started has no session to tell, but it may hold a
	// connection the listener accepted before the start barrier opened. The
	// peer is leaving the configuration, so that connection is refused.
	// RFC 4486 Section 4, "Connection Rejected" (rejectHeldInbound). A peer the
	// reconcile restarts holds nothing here: its connection went to the
	// replacement (reconcilePeersJournaled).
	rejectHeldInbound(p.takeUnstartedInbound(), p.clock)
	p.Stop()
	// The stopped Peer never restarts, so no abort restore can name its
	// released receipts again.
	p.mu.RLock()
	reactor := p.reactor
	p.mu.RUnlock()
	reactor.dropReleasedSource(p)
}

// peerStop is a stop a caller decided under r.mu and runs once it has released
// the lock (peerStop.run). stopWithCease writes a NOTIFICATION, and a peer whose
// TCP send buffer is full blocks that write up to the write deadline, which is
// at least 10 seconds. Run under r.mu, that one peer would stall every path that
// takes the reactor lock, the other sessions' reload included.
type peerStop struct {
	peer    *Peer
	subcode uint8
}

// run sends the Cease and stops the peer. The caller MUST NOT hold r.mu.
func (s peerStop) run() {
	s.peer.stopWithCease(s.subcode)
}

// ErrOpQueueFull is returned when the operation queue is full and the teardown
// cannot be queued. This prevents the API from reporting success when the
// teardown was silently dropped.
var ErrOpQueueFull = errors.New("operation queue full")

// errQueueGateOpen is the queue's refusal (QueueAnnounce, queueAnnounceBatch,
// queueWithdrawBatch) when the queueing gate opened after the caller's
// shouldQueue read: the initial sync
// drained the opQueue and finished, so nothing would ever drain an operation
// appended now. The caller MUST send the operation directly instead.
var errQueueGateOpen = errors.New("queueing gate open: send directly")

// Teardown sends a Cease NOTIFICATION with the given subcode and closes.
// The session will send NOTIFICATION before closing the connection.
// RFC 4486 defines Cease subcodes; RFC 8203 defines the shutdown message.
// If called when sendInitialRoutes is running, queues the teardown so that
// EOR can be sent before NOTIFICATION. If not connected, also queues, except
// for a peer that waits for its local address: it asks for the address again.
// Returns ErrOpQueueFull if the teardown could not be queued.
func (p *Peer) Teardown(subcode uint8, shutdownMsg string) error {
	return p.teardown(subcode, shutdownMsg, false)
}

// teardownAutomatic is Teardown for a stop the LOCAL SYSTEM chose rather than
// the operator, so it raises RFC 4271 Event 8 (AutomaticStop) instead of Event
// 2 (ManualStop). §8.2.2 has Event 8 increment the ConnectRetryCounter where
// Event 2 zeroes it, and a peer torn down because BFD went down or the forward
// pool ran out of room has just failed an attempt, not been told to forget the
// ones before it. Everything else matches Teardown, queuing included.
//
// The subcode stays a parameter because it is the RFC 4486 Cease subcode the
// NOTIFICATION carries, the contract Teardown and Session.teardownAutomatic share.
func (p *Peer) teardownAutomatic(subcode uint8, shutdownMsg string) error { //nolint:unparam // the only automatic stop today is forward-pool exhaustion; the subcode is the Cease contract, not a constant
	return p.teardown(subcode, shutdownMsg, true)
}

func (p *Peer) teardown(subcode uint8, shutdownMsg string, automatic bool) error {
	return p.teardownOf(nil, ceaseNotice(subcode, shutdownMsg), automatic)
}

// TeardownNotification closes the peer's session with the NOTIFICATION an
// operator named: code, subcode and the Data field, sent as given. It is an
// operator's stop (Event 2), queued as Teardown is. Data that does not fit
// returns the refusal and leaves the session untouched.
func (p *Peer) TeardownNotification(code, subcode uint8, data []byte) error {
	// RFC 4271 Section 4.5
	notice, err := operatorNotice(code, subcode, data)
	if err != nil {
		return err
	}
	return p.teardownOf(nil, notice, false)
}

// teardownOf is teardown for one session. A nil target is a peer-level teardown
// and ends whichever session holds the peer, or the next one if it is queued.
// A non-nil target ends that session only: when the peer has already moved to
// another session it returns nil and does nothing, and the queued form carries
// the target so the drain drops it once a later session holds the peer. A
// restart decided for one session therefore never ends the session after it.
//
// The teardown closes the connection, so the peer may hold its next session by
// the time this writes the state. That session keeps its own
// (setConnectingOf).
func (p *Peer) teardownOf(target *Session, notice teardownNotice, automatic bool) error {
	ended, _, err := p.teardownOfResult(target, notice, automatic)
	if ended != nil {
		p.setConnectingOf(ended)
	}
	return err
}

// teardownOfResult reports the queue decision while holding the same lock that
// checks the target. Only the captured form can distinguish a stale session.
// ended is the session it tore down, and nil with every result other than
// plugin.BGPSessionResetRequested.
func (p *Peer) teardownOfResult(target *Session, notice teardownNotice, automatic bool) (ended *Session, result plugin.BGPSessionResetResult, err error) {
	p.mu.Lock()
	session := p.session
	if target != nil && session != target {
		p.mu.Unlock()
		peerLogger().Debug("teardown of an earlier session dropped", "peer", p.settings.Address)
		return nil, plugin.BGPSessionResetSkipped, nil
	}

	// If the session's initial sync is pending (1) or running (2), queue the
	// teardown so it can send EOR before executing the teardown. This ensures
	// proper BGP protocol sequencing: routes + EOR + NOTIFICATION.
	if session != nil && session.sendingInitialRoutes.Load() != 0 {
		if notice.subcode == message.NotifyCeaseAdminShutdown {
			session.adminCloseRefused.Store(len(p.opQueue) >= p.opQueueMax)
		} else if target != nil && notice.subcode == message.NotifyCeaseOtherConfigChange {
			session.bindingRestartRefused.Store(len(p.opQueue) >= p.opQueueMax)
		}
		if len(p.opQueue) < p.opQueueMax {
			p.opQueue = append(p.opQueue, peerOp{
				Type: PeerOpTeardown, Notice: notice, Automatic: automatic, TeardownSession: target,
			})
			p.mu.Unlock()
			return nil, plugin.BGPSessionResetQueued, nil
		}
		size, limit := len(p.opQueue), p.opQueueMax
		p.mu.Unlock()
		routesLogger().Warn("opQueue full, dropping teardown", "peer", p.settings.Address, "queueSize", size, "code", codeDoctorBGPOpQueueFull)
		p.raiseOpQueueFull(size, limit, "teardown")
		return nil, plugin.BGPSessionResetUnspecified, ErrOpQueueFull
	}

	if session != nil {
		p.mu.Unlock()
		// refuse-by-default: guards sessionTeardown -- teardown still moves the peer to PeerStateConnecting if the NOTIFICATION write fails on a lost socket
		if err := sessionTeardown(session, notice, automatic); err != nil {
			peerLogger().Debug("teardown error", "peer", p.settings.Address, "error", err)
		}
		// The FSM's leave arm publishes Connecting for the session it ended.
		// A scoped reset does not update the Peer after that Session closes.
		return session, plugin.BGPSessionResetRequested, nil
	}

	// A peer that waits for its local address has no session to end, and a queued
	// teardown would end the one it starts later. The request makes it ask again.
	if p.addressWait.local.IsValid() {
		p.mu.Unlock()
		p.wakeAddress()
		return nil, plugin.BGPSessionResetSkipped, nil
	}

	// No active session - queue teardown to maintain operation order
	if len(p.opQueue) < p.opQueueMax {
		p.opQueue = append(p.opQueue, peerOp{Type: PeerOpTeardown, Notice: notice, Automatic: automatic})
		p.mu.Unlock()
		return nil, plugin.BGPSessionResetQueued, nil
	}
	size, limit := len(p.opQueue), p.opQueueMax
	p.mu.Unlock()
	routesLogger().Warn("opQueue full, dropping teardown", "peer", p.settings.Address, "queueSize", size, "code", codeDoctorBGPOpQueueFull)
	p.raiseOpQueueFull(size, limit, "teardown")
	return nil, plugin.BGPSessionResetUnspecified, ErrOpQueueFull
}

// claimInitialSyncEOR records that an End-of-RIB for fam is about to go on the
// wire for THIS session, and reports whether the caller is the one that may send
// it. It returns false when the family is already claimed, so an automatic
// producer stands down instead of duplicating it. One AUTOMATIC End-of-RIB per
// family per session is Ze's own rule, not an RFC sentence: the automatic
// producers are the initial sync and a plugin's replay (AnnounceReplayEOR). A
// marker a process or the operator asks for (AnnounceEOR) claims an unclaimed
// family too, so the automatic one that would follow stands down, and it is
// written whether or not it took the claim.
//
// Claim-then-send, not send-then-mark: the producers run on different
// goroutines (sendInitialRoutes, and the route server's replay goroutine via
// AnnounceReplayEOR), so the check and the record must be one atomic step or
// both can pass the check before either marks.
//
// A caller whose send then FAILS MUST release the claim with
// releaseInitialSyncEOR when it took it, and MUST NOT release one it did not
// take: otherwise the family is left marked and the peer never receives the
// automatic marker, or a second one is let out.
func (p *Peer) claimInitialSyncEOR(fam family.Family) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.initialSyncEOR == nil {
		p.initialSyncEOR = make(map[family.Family]bool, 2)
	}
	if p.initialSyncEOR[fam] {
		return false
	}
	p.initialSyncEOR[fam] = true
	return true
}

// releaseInitialSyncEOR undoes a claim whose send failed, so the other producer
// may still deliver the marker. Pairs with claimInitialSyncEOR.
func (p *Peer) releaseInitialSyncEOR(fam family.Family) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.initialSyncEOR, fam)
}

// resetInitialSyncEOR clears every claim, so the next session sends End-of-RIB
// again. Called from the session teardown defer, after it joined the session's
// initial sync (Session.endInitialSync), so no claim of the ended session can
// land after the reset.
func (p *Peer) resetInitialSyncEOR() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initialSyncEOR = nil
}

// shouldQueue returns true if routes should be queued rather than sent directly.
// Routes must be queued when:
//   - Session is not established
//   - The session's initial sync is pending or running (its
//     sendingInitialRoutes non-zero)
//   - There are pending queued operations (preserves insertion order)
//
// This prevents a race where routes sent directly during sendInitialRoutes
// processing arrive at the peer before older queued routes.
//
// The second condition covers the whole of establishment, not just the running
// goroutine: enterEstablished closes the session's gate before it publishes
// PeerStateEstablished, so an observer that sees Established already sees a
// non-zero gate. Reading the state first and the gate second is therefore safe
// in either order.
//
// The answer is advisory: the gate can open between this read and a later
// QueueAnnounce, queueAnnounceBatch or queueWithdrawBatch, so those re-ask under p.mu
// (queueGateClosedLocked) and refuse with errQueueGateOpen rather than park an
// operation behind a drain that has already finished.
func (p *Peer) shouldQueue() bool {
	if p.State() != PeerStateEstablished {
		return true
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.queueGateClosedLocked()
}

// queueGateClosedLocked is shouldQueue's answer for an Established peer, read
// under p.mu. drainAndCloseQueueGate empties the opQueue and opens the session's
// gate (Session.sendingInitialRoutes) under one p.mu hold, so a caller holding
// p.mu sees the gate either closed with a drainer still owed or open with
// nothing to drain. A sealed session also queues: a NOTIFICATION observer may
// submit routes before teardown publishes the peer's next state, and only the
// next session can send them. The gate read is p.session's, and a peer that holds no
// session reads as an open gate. A peer that is not Established always queues:
// its next session's initial sync drains the queue. MUST be called with p.mu
// held (read or write).
func (p *Peer) queueGateClosedLocked() bool {
	if p.State() != PeerStateEstablished {
		return true
	}
	if p.session != nil {
		if p.session.tearingDown.Load() {
			return true
		}
		if p.session.sendingInitialRoutes.Load() != 0 {
			return true
		}
	}
	return len(p.opQueue) > 0
}

// initialSyncInProgress reports whether the initial sync of the peer's
// established session still holds its queueing gate. It distinguishes the three
// conditions shouldQueue folds together, so a caller that suppresses work can say
// WHICH one applied (logEORSuppressed, reactor_api_forward.go).
//
// It reads the lock-free copy of the session (Peer.establishedSession), never
// p.mu, because forwardOrderHold calls it under the forward worker's overflow
// lock. A peer with no established session is not in its sync. Two atomic loads,
// no allocation.
func (p *Peer) initialSyncInProgress() bool {
	session := p.establishedSession.Load()
	if session == nil {
		return false
	}
	return session.sendingInitialRoutes.Load() != 0
}

// initialSyncMarkerOwed reports whether the current session's initial sync still
// owes its End-of-RIB (Session.initialSyncEOROwed). A peer that holds no session
// owes none. Reads p.session under p.mu: it is called once per End-of-RIB command
// per peer (AnnounceEOR, logEORSuppressed), never per UPDATE.
func (p *Peer) initialSyncMarkerOwed() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.session != nil && p.session.initialSyncEOROwed.Load()
}

// forwardOrderHold reports whether a forwarded UPDATE for this peer must be
// parked behind the peer's own route operations instead of going to the wire.
// ONE predicate for both halves of that decision: the dispatch gates on the two
// forwarding rails (reactor_api_forward.go, forward_rs.go) and the hold in
// drainOverflow (forward_pool.go, takeOverflowReleased). A gate wider than its hold
// parks items nothing will release, and a hold wider than its gate releases
// items the gate never parked.
//
// It is shouldQueue() narrowed twice, and each narrowing is load-bearing.
//
// Not-Established is excluded: that peer will never drain an opQueue, so holding
// for it parks the items until its REPLACEMENT session has finished its own
// sync, and then delivers a dead session's UPDATE after a full RIB dump -- the
// duplicate delivery test/plugin/role-otc-rs-withdraw-eor.ci refuses. Not
// gating instead lets fwdBatchHandler discard them, which is what the forwarding
// rail already does for a destination that is not Established.
//
// A non-empty opQueue is excluded for the same reason by a different route.
// enterEstablished closes the session's gate and publishes the session as the
// established one BEFORE it publishes Established, so from establishment until
// sendInitialRoutes opens the gate, every queued operation is covered by the
// gate alone. An opQueue that is still non-empty with the gate OPEN is one
// nothing will drain -- sendInitialRoutes is the only drainer and it has
// finished draining -- so ordering a forwarded UPDATE behind it would park that
// UPDATE for the life of the session.
//
// The gate is read through Peer.establishedSession (initialSyncInProgress),
// never through p.session, because this runs under the forward worker's
// overflow lock, where p.mu MUST NOT be taken. No lock, no allocation.
//
// It holds for a second reason, the replay fence (Peer.initialUpdateOwed): a
// process that owes this session part of its initial routing update, a route
// server's peer-up replay for one, has not reported it done. That hold is for
// LIVE changes only. initialUpdate is true for an item that IS part of the
// initial update (rpc.StoredRoute.InitialUpdate), which must pass the fence or
// the fence would wait on itself. Only this peer is held: other destinations,
// and their workers, never read its fence.
func (p *Peer) forwardOrderHold(initialUpdate bool) bool {
	if p.State() != PeerStateEstablished {
		return false
	}
	if p.initialSyncInProgress() {
		return true
	}
	if initialUpdate {
		return false
	}
	return p.initialUpdateOwed.Load() || p.policyReplayHolds.Load() != 0
}

// forwardOverflowPending reports whether the forward pool still owes this peer
// bytes it took through overflow: items queued in its worker's overflow buffer,
// snapshotted by an in-flight drain, sitting in that worker's channel, or in the
// batch being written right now.
//
// TryDispatch reads the same count inside the pool and refuses a channel send
// while it is nonzero, so the pool's own rails preserve FIFO without asking. The
// route-server fast path does not go through the pool at all --
// tryDirectWriteNoFlush writes into the destination's bufWriter under the same
// session.writeMu the worker has not taken yet -- so it asks here instead
// (forward_rs.go). Reaching the wire first is exactly the inversion the ordering
// hold exists to prevent, which is why the count covers the in-flight items and
// not only the queued ones (forward_pool.go, fwdWorker.overflowPending).
//
// Two atomic loads, no lock and no map hash: the destination peer is already in
// hand at the call site, and this runs per destination per UPDATE.
//
// A nil handle means no real item was ever parked for this peer, so this peer is
// owed nothing through overflow. A barrier sentinel can raise the count on its
// own (forward_pool_barrier.go) without naming a peer, and it carries no bytes:
// a destination owed nothing but sentinels is owed nothing.
func (p *Peer) forwardOverflowPending() bool {
	c := p.fwdOverflowPending.Load()
	return c != nil && c.Load() > 0
}

// forwardChannelPending reports whether this peer's forward worker still owes
// it an item that TryDispatch put on the worker's channel. The route-server
// rail's direct write and an announce-rail withdrawal each bypass the pool, and
// either one written now would reach the wire ahead of that item. One atomic
// load: it runs per destination per UPDATE.
func (p *Peer) forwardChannelPending() bool {
	return p.fwdChannelPending.Load() > 0
}

// forwardQueuePending samples channel debt before overflow debt. A worker
// publishes overflow debt before giving up its channel credit.
func (p *Peer) forwardQueuePending() bool {
	if p.forwardChannelPending() {
		return true
	}
	return p.forwardOverflowPending()
}

// withdrawBehindForwards reports whether an announce-rail withdrawal for this
// peer must join the peer's forward queue instead of reaching the wire at once
// (announceTarget.queueBehindForwards). A peer that is not Established has
// no forward queue that will drain, so the answer is false there.
//
// Two facts each make the direct write wrong. During the initial routing update
// or its replay fence, a withdrawal is a live change like any other: written at
// once, it reaches the peer before the replayed announce of the same prefix,
// which passes the fence later and leaves a withdrawn route installed. While
// forwarded items are owed through overflow (forwardOverflowPending) or through
// the worker's channel (forwardChannelPending), a queued forwarded announce of
// the same prefix would follow the withdrawal to the wire and install it again. In both cases the withdrawal takes its place in the same
// FIFO, and the fence holds it with the other live changes.
//
// A reactor without a forward pool holds no forwards, so nothing is owed ahead.
func (p *Peer) withdrawBehindForwards() bool {
	if p.State() != PeerStateEstablished {
		return false
	}
	if p.reactor == nil || p.reactor.fwdPool == nil {
		return false
	}
	if p.forwardOrderHold(false) {
		return true
	}
	return p.forwardQueuePending()
}

// wakeForwardOverflow releases the forwarded UPDATEs parked behind this peer's
// initial route sync or its replay fence. Call it after every store that opens
// a session's sendingInitialRoutes gate or clears initialUpdateOwed, and after
// the session-end defer clears Peer.establishedSession.
//
// The forwarding rails park an UPDATE for a peer that forwardOrderHold()s in the
// destination worker's overflow buffer, and drainOverflow keeps it there while
// that stays true (forward_pool.go, takeOverflowReleased). The worker re-evaluates the
// hold only after something reaches its channel, and a held worker's channel is
// empty by construction, so the store alone would leave the items parked until
// the next forward to this peer.
//
// p.reactor is read WITHOUT p.mu, like every other reader of it (peer_run.go).
// The sendInitialRoutes recovery also calls here; its queue drain MUST release
// any owned p.mu hold before recovery wakes the forwarded overflow.
func (p *Peer) wakeForwardOverflow() {
	r := p.reactor
	if r == nil || r.fwdPool == nil {
		return
	}
	// The key both forwarding rails dispatch under (peerForwardFacts.fwdKey,
	// peer_forward_facts.go). Read without p.mu like buildForwardFacts reads the
	// same fields: instance, address and port are set before the peer is added
	// (fwdKeyForSettings).
	r.fwdPool.wakeOverflow(fwdKeyForSettings(p.settings))
}

// handOffForwardFlush asks this peer's forward worker to flush session's
// bufWriter. Session.flushFwdDirty calls it for a route-server fast-path write
// whose deferred flush found session.writeMu held. The worker runs
// fwdBatchHandler, which takes writeMu with a blocking Lock, sets the write
// deadline and flushes once the holder releases, whether or not the holder
// flushed. The item carries no bytes, so the batch writes nothing of its own.
//
// TryDispatch refuses when the worker's channel is full or overflow is owed
// ahead of it, and the item then joins the overflow queue behind that work, so
// the flush still comes after every write already queued for this peer.
//
// Returns false when no worker can take the flush: a nil peer, no reactor, no
// forward pool, or a stopped pool. The caller then keeps the session dirty.
// Safe for concurrent use. It runs on the source session's read goroutine, off
// the per-UPDATE path: only a contended batch-boundary flush reaches it.
func (p *Peer) handOffForwardFlush(session *Session) bool {
	if p == nil {
		return false
	}
	r := p.reactor
	if r == nil {
		return false
	}
	if r.fwdPool == nil {
		return false
	}
	// The key both forwarding rails dispatch under (wakeForwardOverflow reads it
	// the same way, without p.mu).
	key := fwdKeyForSettings(p.settings)
	flush := fwdItem{peer: p, session: session}
	if r.fwdPool.TryDispatch(key, &flush) {
		return true
	}
	return r.fwdPool.dispatchOverflow(key, &flush)
}

// pendingSync reports whether the peer still owes the wire something from this
// session's initial update: routes queued while not-yet-established, an in-flight
// initial-route sync, the End-of-RIB that closes it, a peer-up or policy replay
// still passing, or forwarded items its worker has not written. Unlike shouldQueue it does
// NOT gate on state -- a not-yet-established peer with queued routes IS pending
// (those routes drain when it establishes), while a down/idle peer with an empty
// queue is not. Used by the DrainPeerSync barrier so a test can wait for
// send()-during-establishment routes to reach the wire.
//
// It reads the session's initialSyncEOROwed as well as its queueing gate, and
// that is what keeps `request quiesce` meaning what it meant before the two
// facts were split: the initial-sync goroutine opens the gate before it writes
// its End-of-RIB, so the gate alone would report a peer settled while its
// marker was still owed.
//
// Both facts are read from p.session, the session that holds the peer now, so
// a session's sync settles only that session: a sync of the session it
// replaced cannot clear them (Session.sendingInitialRoutes).
//
// It also waits for what the initial sync does not cover. The automatic
// End-of-RIB follows a route server's, reflector's or RIB's peer-up replay, but
// a manual-eor peer has no such marker, so the two facts above can settle while
// that replay is still passing. The replay fence (initialUpdateOwed)
// says that replay has not reported done, a policy restoration
// (policyReplayHolds) is the same work after a policy change, and the peer's
// forward queue (fwdOverflowPending, fwdChannelPending) holds what a replay or
// a forward enqueued and the worker has not written yet: a replayed route, or
// an End-of-RIB that went behind it (queueEndOfRIB).
//
// The gate and the marker are set by enterEstablished at Established, so a
// peer that has not got there yet has neither and used to read as SETTLED.
// That is "no work pending" and "work not started" answering the same way
// (ai/rules/principles.md): a peer mid-handshake owes its whole initial
// routing update, and a caller told it was settled tore the daemon down
// between the OPEN exchange and the End-of-RIB.
//
// The facts and the lock order are Peer.syncOwed's (peer_sync_owed.go).
func (p *Peer) pendingSync() bool {
	return p.syncOwed() != peerSyncSettled
}

// handshakeInFlight reports whether this peer holds a BGP handshake that is
// going to resolve, so its initial routing update is work OWED rather than work
// absent.
//
// OpenSent and OpenConfirm ONLY, and the narrowness is the point. Both mean a
// TCP connection exists and the far end answered, so the session reaches
// Established or dies inside the OPEN hold timer either way: waiting on it
// terminates. Connect and Active are excluded because a peer dialing a port
// nobody listens on sits in them for the life of the process, and counting that
// as pending would hang every quiesce behind a peer that is never coming up --
// 52 cases under test/plugin configure exactly that shape.
//
// This narrows the window rather than closing it. A quiesce that lands while
// the TCP connect is still in flight still reads the peer as settled. That
// window is the connect itself, against the OpenSent-to-Established window this
// covers, which is where the failures were measured
// (test/plugin/dns-cache-show.ci, a peer that got OPEN then Cease).
func handshakeInFlight(session *Session) bool {
	if session == nil {
		return false
	}
	// Only OPEN handshake phases count as an in-flight handshake.
	//exhaustive:ignore
	switch session.State() {
	case fsm.StateOpenSent, fsm.StateOpenConfirm:
		return true
	default:
		return false
	}
}

// QueueAnnounce queues a route announcement for when session establishes.
// Used when session is not established to maintain operation order.
// nextHopPolicy retains the policy until the receiving session drains the queue.
// If queue is full, the operation is dropped with a warning.
// Returns errQueueGateOpen when the gate opened after the caller's shouldQueue
// read, and the caller sends the route directly (see queueGateClosedLocked).
// Returns ErrOpQueueFull when the queue is at its cap and the route was NOT
// queued. The error is the point: past the cap this route reaches the peer
// NEVER, because the queue is the only path while the gate is closed, and a
// caller that cannot tell a queued route from a dropped one reports success for
// a RIB the peer will never receive (ai/rules/principles.md).
//
// The route is framed alone (peerOp.Batch zero). A command's NLRIs are queued
// together through queueAnnounceBatch instead, which also carries the
// accepted redistribution ID and the origination grants.
func (p *Peer) QueueAnnounce(route *rib.Route, nextHopPolicy bgptypes.NextHopPolicy, replay bgptypes.ReplayKind) error {
	p.mu.Lock()
	if !p.queueGateClosedLocked() {
		p.mu.Unlock()
		return errQueueGateOpen
	}
	if len(p.opQueue) >= p.opQueueMax {
		size, limit := len(p.opQueue), p.opQueueMax
		p.mu.Unlock()
		routesLogger().Warn("opQueue full, dropping announce", "peer", p.settings.Address, "queueSize", size, "nlri", route.NLRI(), "code", codeDoctorBGPOpQueueFull)
		p.raiseOpQueueFull(size, limit, "announcement")
		return ErrOpQueueFull
	}
	p.opQueue = append(p.opQueue, peerOp{Type: PeerOpAnnounce, Route: route, NextHopPolicy: nextHopPolicy, Replay: replay})
	p.mu.Unlock()
	return nil
}

// raiseOpQueueFull puts the drop in front of the operator rather than in a log
// line nobody reads.
//
// The startup convergence hold is what made this reachable in normal operation.
// Before it, the gate that fills this queue was open within milliseconds of
// establishment; `bgp update-delay max-delay 3600` holds it closed for up to an
// hour, and a full-table feed arriving in that window overruns a 10000-entry
// queue and loses routes silently. The cap is derived from the configured
// prefix maximums; inspect the peer and retry the rejected operation once its queue drains.
//
// The caller MUST NOT hold p.mu: report.RaiseWarningFix takes its own locks and
// runs the subscriber chain.
func (p *Peer) raiseOpQueueFull(size, limit int, operation string) {
	inst := p.networkInstance()
	var message textbuf.Buffer
	message.Str("peer operation queue holds ").Int(int64(size)).Str(" entries with a limit of ").Int(int64(limit)).
		Str(": Ze dropped the ").Str(operation).Byte('.')
	var fix string
	if size < maxOpQueueSize {
		next := min(max(2*limit, size+1), maxOpQueueSize)
		fix = "set " + peerListenOwner(p.settings) + " behavior op-queue-size " + textbuf.StringInt(int64(next))
	} else {
		message.Str(" The queue is at the largest supported size. Reduce the operation rate and retry the dropped operation after the queue drains.")
		fix = peerShowFixInInstance(inst, p.addrString)
	}
	p.opQueueFullWarned.Store(true)
	report.RaiseWarningFixInInstance(inst, reportSourceBGP, codeDoctorBGPOpQueueFull, p.addrString, message.String(), fix,
		map[string]any{"operation": operation, "queue-size": size, "queue-max": limit})
}

// clearOpQueueFull removes any active op-queue-full warning for this peer from
// the report bus. Called unconditionally from Peer.cleanup (ClearWarning on an
// unraised subject is a no-op). Caller MUST NOT hold p.mu.
func (p *Peer) clearOpQueueFull() {
	p.opQueueFullWarned.Store(false)
	report.ClearWarningInInstance(p.networkInstance(), reportSourceBGP, codeDoctorBGPOpQueueFull, p.addrString)
}

// clearOpQueueFullIfWarned clears the op-queue-full warning once the operation
// queue drains below its cap, avoiding report-bus lock contention on normal
// drains where the warning was never raised. Caller MUST NOT hold p.mu.
func (p *Peer) clearOpQueueFullIfWarned() {
	if p.opQueueFullWarned.Swap(false) {
		report.ClearWarningInInstance(p.networkInstance(), reportSourceBGP, codeDoctorBGPOpQueueFull, p.addrString)
	}
}

// retireQueuedAcceptedLocked marks every queued announce of the accepted
// original admission names for route n as retired, so no drain writes it after
// its withdrawal has returned. The withdrawal still follows it in the queue.
// An announce a drain has already taken off the queue for its unlocked write is
// beyond reach; the withdrawal queued behind it is then written after it.
//
// The scan is bounded by opQueueMax and runs only for an accepted withdrawal.
// MUST be called with p.mu held for writing.
func (p *Peer) retireQueuedAcceptedLocked(admission uint64, n nlri.NLRI) {
	for i := len(p.opQueue) - 1; i >= 0; i-- {
		op := &p.opQueue[i]
		if op.Type != PeerOpAnnounce {
			continue
		}
		if op.Admission != admission {
			continue
		}
		queued := op.Route.NLRI()
		if queued.Family() != n.Family() {
			continue
		}
		if !bytes.Equal(queued.Bytes(), n.Bytes()) {
			continue
		}
		op.Retired = true
	}
}

// nowUnixNano reads the peer's injected clock (or the real clock for zero-value
// test peers) so rate-limit windows honor simulated time.
func (p *Peer) nowUnixNano() int64 {
	c := p.clock
	if c == nil {
		c = clock.RealClock{}
	}
	return c.Now().UnixNano()
}

// Wait waits for the peer to stop.
func (p *Peer) Wait(ctx context.Context) error {
	return syncutil.WaitGroupWait(ctx, &p.wg)
}
