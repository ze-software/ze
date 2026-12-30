// Design: docs/architecture/core-design.md — route server plugin
// Overview: server.go — RouteServer uses PeerState for peer tracking and forwarding decisions

package rs

import (
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// PeerState tracks the state of a BGP peer.
type PeerState struct {
	// These are current obligations of this exact physical actor, under mu.
	leaseMu       sync.Mutex
	nativeMu      sync.Mutex
	sourceReceipt uint64
	sourceLease   bool
	// A release revokes authority before its RPC can time out. This is one
	// current join obligation, not permission to admit another output.
	sourceReleaseOwed bool
	// withdrawalMu owns these scalars. A cold query MUST carry processedMsgID
	// and MUST recheck inventoryRevision before put and output enrollment.
	inventoryRevision uint64
	processedMsgID    uint64
	// processedReceipt and processedPolicyEpoch are those of the UPDATE that
	// processedMsgID names, under withdrawalMu too. A removed path is withdrawn
	// under them, because no inventory row names them once the source withdrew it
	// (nameRemovedPath). They stay when the lease goes, unlike sourceReceipt.
	processedReceipt     uint64
	processedPolicyEpoch uint64
	pendingAdoptions     uint64
	pendingUpdates       uint64
	adoptionOpen         bool
	sourceRetained       bool
	replayFailure        error
	// replayWalk is what a failed replay already sent. Its repeat goes on from there.
	// It is guarded by mu, and goes when replayFailure does.
	replayWalk       replayWalk
	departure        *sourceDeparture
	downPending      bool
	downGeneration   uint64
	retainedFamilies map[family.Family]bool
	cleanup          []retention.Cleanup

	downApplied bool // Exact physical DOWN was consumed; retained actors own this until release.
	// SessionGeneration is the published original UP generation, never a physical ID.
	SessionGeneration uint64
	// DestinationSession is the original UP output receipt, independent of physical identity.
	DestinationSession uint64
	Address            string // Peer IP address
	Name               string // Configured peer name
	ASN                uint32 // Peer AS number
	Up                 bool   // Session is established
	RSClient           bool   // Session is a route-server client (RFC 7947).
	updateSendDenied   bool   // The current state event excluded this recipient from UPDATE output.
	// StateSeen records that handleState has processed at least one state event
	// for this peer, which is what makes Up == false READABLE.
	//
	// Without it, `!Up` conflates two opposite situations. A PeerState is created
	// by handleOpen (server_handlers.go) as well as by handleState, and the engine
	// relays a peer's OPEN and its first UPDATE from the session read path while
	// the state transition travels the FSM goroutine -- so an UPDATE can reach a
	// worker while the peer is still `Up == false` and merely NOT YET UP. Reading
	// that as "down" made processForward discard the whole UPDATE, and because
	// dispatchStructured has already advanced seenMsgID past it, the cut
	// handleStateUp then captures excludes it from the replay as well: permanent
	// route loss on a healthy session. StateSeen is false only in the not-yet
	// window; a peer that went down keeps its entry with StateSeen true.
	StateSeen bool
	// replayDone is the peer-up REPLAY GATE: non-nil from the instant
	// handleStateUp makes this peer a live forward target until the replay
	// goroutine for that session ends, then cleared and closed by that
	// goroutine alone (endReplay). A replaying peer IS still selected by
	// selectForwardTargets -- excluding it lost routes when peers connected
	// together.
	//
	// The replay and the live rail carry disjoint messages (see ForwardFrom),
	// yet reach the peer through different processes with no ordering between
	// them, so a live WITHDRAW could reach the peer before a replayed announce
	// of the same prefix and leave a withdrawn route installed there. The
	// engine orders the two for this peer alone: it holds the peer's live
	// forwards behind its replay fence until signalSessionReady, sent at the
	// end of the replay, and lets the replay's relays pass. No live rail here
	// waits, so one peer's replay delays no other destination.
	//
	// The peer-down withdrawal, sent by selector on the announce rail, joins
	// the same hold: the engine queues it behind the peer's held live changes
	// (reactor Peer.withdrawBehindForwards), so the replay passes it too.
	//
	// Protected by rs.mu. Set in the same critical section that sets Up and
	// ForwardFrom, so no selection can see the peer as a target without its gate.
	replayDone chan struct{}

	ReplayGen    uint64                 // Incremented on each handleStateUp, guards stale goroutines
	Capabilities map[string]bool        // Capabilities of the peer's OPEN, by name (e.g., "multiprotocol": true)
	Families     map[family.Family]bool // Supported AFI/SAFI

	// ForwardFrom is the peer-up CUT: the newest reactor MessageID this plugin
	// had seen at the instant this peer became a live forward target. It is
	// captured under rs.mu in the same critical section that sets Up, so there is
	// no instant at which the peer is a forward target without a cut, or has a
	// cut without being a forward target.
	//
	// It partitions every route exactly once:
	//   msgID <= ForwardFrom  -> the peer's Adj-RIB-In replay delivers it
	//   msgID >  ForwardFrom  -> the live forward delivers it
	//
	// FlowSpec uses the same partition. replayFlowSpecs supplies known paths
	// at or below the cut; the source worker supplies later paths through
	// its validation relay after preceding unicast work.
	//
	// MessageID is the right quantity because it is the only one bgp-rs and
	// bgp-adj-rib-in both observe per route (reactor.nextMsgID stamps it on the
	// RawMessage both plugins are handed). A wall-clock instant or either
	// plugin's own counter would need the two event streams to be ordered
	// against each other, which they are not.
	//
	// Zero means "no UPDATE seen before this peer came up", which makes the
	// replay unbounded -- correct, since nothing this plugin forwarded can
	// predate the cut.
	ForwardFrom uint64

	// InitialReplay is the receipt the peer-up event carried: the engine
	// takes it when the session is established, from the counter that numbers
	// every UPDATE. An UPDATE numbered below it may have met the reactor fast
	// path before this session was a destination there, so the fast path did
	// not deliver it and hands nobody back for it; one above ForwardFrom is
	// then this plugin's live forward to make (batchForwardUpdateSkipped).
	// Zero, for an attached up, owes nothing.
	InitialReplay uint64

	// seenMsgID is the highest MessageID this plugin took delivery of from this
	// source, noted on the event goroutine before the UPDATE reaches a worker
	// (noteSourceUpdate). Guarded by rs.mu. processedMsgID above trails it until
	// the worker has applied the UPDATE.
	seenMsgID uint64

	// replaySources names each source and the last UPDATE it had sent when this
	// peer came up as a client. The peer's replay waits for them before its
	// first page (waitReplaySources). Written with ForwardFrom, under rs.mu, and
	// kept for a retry of the same session's replay.
	replaySources []ribevents.ReplaySource

	// forwardFromTaken is the count of UPDATEs this plugin had taken delivery
	// of when this peer came up as a client, captured with ForwardFrom. An
	// UPDATE numbered at or below ForwardFrom and taken later (workItem.taken)
	// is not one the replay waited for (replayCarries).
	forwardFromTaken uint64

	// discards bounds the discard reports of this source (discardReports). It
	// goes with the actor, so an ended source leaves no state. Guarded by rs.mu.
	discards discardReports
}

// progressFloorLocked is the source UPDATE a store must have applied before it
// judges a route of this source. A source whose session ended owes none: the
// receive store tracks the progress of live sources alone and refuses a floor of
// an ended one, and the route a graceful restart retained is judged by its own
// message ID and by this plugin's exact membership. Zero asks for no floor.
// Caller MUST hold withdrawalMu, then mu.
func (p *PeerState) progressFloorLocked() uint64 {
	if !p.Up {
		return 0
	}
	if p.downPending {
		return 0
	}
	if p.downApplied {
		return 0
	}
	return p.processedMsgID
}

// updateTarget reports whether this established actor can be an UPDATE target.
// The caller holds the route server's peer lock.
func (p *PeerState) updateTarget() bool {
	return p.Up && p.RSClient && !p.updateSendDenied
}

// nonRSClient reports whether this actor is known not to be a route-server client.
// An actor that has only recorded OPEN (StateSeen == false and !Up) is not yet classified.
// The caller holds the route server's peer lock.
func (p *PeerState) nonRSClient() bool {
	if p == nil {
		return false
	}
	if p.RSClient {
		return false
	}
	if p.StateSeen {
		return true
	}
	return p.Up
}

// ended reports whether this source's session went down. The receive store
// keeps the progress of every other source, one whose state-up event has not
// arrived included, and forgets a source that ended. The caller holds the route
// server's peer lock.
func (p *PeerState) ended() bool {
	if !p.StateSeen {
		return false
	}
	return !p.Up
}

// SupportsFamily returns true if peer supports the given AFI/SAFI.
// A nil Families map means no OPEN was recorded for the session, and "accept
// all" is the answer then. It is not a window between state-up and OPEN
// processing: the OPEN is delivered, and handled, before the state-up event.
func (p *PeerState) SupportsFamily(fam family.Family) bool {
	if p.Families == nil {
		return true
	}
	return p.Families[fam]
}
