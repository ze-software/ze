// Design: docs/research/l2tpv2-implementation-guide.md -- S10 session state machines
// Related: tunnel.go -- L2TPTunnel owns the session map
// Related: tunnel_fsm.go -- handleMessage dispatches session-scoped messages

package l2tp

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"log/slog"
	"math"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/core/callsink"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// L2TPSessionState enumerates the session FSM states from RFC 2661 S10.
// The set covers both incoming and outgoing call flows.
type L2TPSessionState uint8

// Session FSM states.
const (
	L2TPSessionIdle         L2TPSessionState = iota // no call
	L2TPSessionWaitTunnel                           // LAC: waiting for tunnel to establish (deferred)
	L2TPSessionWaitReply                            // sent ICRQ or OCRQ, waiting for peer reply
	L2TPSessionWaitConnect                          // LNS incoming: sent ICRP, waiting ICCN; LNS outgoing: got OCRP, waiting OCCN
	L2TPSessionWaitCSAnswer                         // LAC outgoing: sent OCRP, waiting bearer answer
	L2TPSessionEstablished                          // call connected
)

// String returns the lowercase name of the state. Used in logs.
func (s L2TPSessionState) String() string {
	switch s {
	case L2TPSessionIdle:
		return "idle"
	case L2TPSessionWaitTunnel:
		return "wait-tunnel"
	case L2TPSessionWaitReply:
		return "wait-reply"
	case L2TPSessionWaitConnect:
		return "wait-connect"
	case L2TPSessionWaitCSAnswer:
		return "wait-cs-answer"
	case L2TPSessionEstablished:
		return bucketStateEstablishedStr
	default:
		panic("BUG: unknown L2TP session state")
	}
}

// L2TPSession carries one call's state within a tunnel. NOT safe for
// concurrent use; only the reactor goroutine accesses its fields (same
// guarantee as L2TPTunnel).
//
// RFC 2661 Section 10: each session has its own state machine, but all
// session control messages are sequenced by the tunnel's ReliableEngine.
//
// Fields are added incrementally as each FSM handler is implemented.
// Phase 6 (PPP) consumes the proxy LCP/auth fields.
type L2TPSession struct {
	// birth is minted before publication and never changes with reusable IDs.
	// Zero belongs only to an unadmitted fixture or incomplete raw value.
	birth        subscriberid.L2TPBirth
	subscriberID string // canonical DTO cached before publication; never rebuilt from wire labels
	localSID     uint16
	remoteSID    uint16
	state        L2TPSessionState

	// createdAt is the time.Now() when the session was allocated
	// (handleICRQ on LNS side, handleOCRQ on LAC side). Used by the
	// CLI snapshot to report uptime. Immutable after creation.
	createdAt time.Time

	// repliedAt is when the peer's OCRP arrived, zero for an incoming call.
	repliedAt time.Time

	// assignedAddr is the peer IPv4 address PPP IPCP negotiated. It is
	// zero before the assignment arrives or after that network phase ends.
	// The reactor sends the original address to the shared route reader.
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	assignedAddr netip.Addr

	// username is the PPP-authenticated peer identity. Populated from
	// proxyAuthenName on ICCN (LAC->LNS proxy auth) or from the auth
	// plugin response (spec-l2tp-8). Empty until populated.
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	username string

	// negotiatedMRU is the peer's receive MRU (our transmit MTU), not the
	// configured local request. Zero guards sessionSnapshot: LCP has not
	// opened, or has since gone down, so neither negotiated value is known.
	// Both fields are written together from EventLCPUp under tunnelsMu.
	negotiatedMRU        uint16
	negotiatedAuthMethod ppp.AuthMethod

	// interfaceMTU is the IP MTU PPP configured on pppN for the current
	// network lifetime (the LCP transmit limit, lowered to an accepted RADIUS
	// Framed-MTU). Zero guards sessionSnapshot: the network lifetime is not
	// up. Written from EventSessionUp and cleared on EventLCPDown under
	// tunnelsMu.
	interfaceMTU uint16

	// networkWithdrawn is true from the LCP-down that withdrew the session's
	// network lifetime and published its (l2tp, session-down) until LCP opens
	// again. PPP requests an address only with LCP Opened, so while it is true
	// the session's removal has no subscriber session-down left to publish:
	// removeSession copies it onto the removal's down, and the subscriber
	// bridge reads it there. Written by handleLCPDown and handleLCPUp under
	// tunnelsMu.
	networkWithdrawn bool

	// Connection parameters captured from ICCN/OCCN.
	txConnectSpeed     uint32
	rxConnectSpeed     uint32
	framingType        uint32
	sequencingRequired bool

	// Proxy LCP state captured from ICCN (phase 6 PPP engine consumes these).
	// RFC 2661 Section 4.4.5.
	proxyInitialRecvLCPConfReq []byte
	proxyLastSentLCPConfReq    []byte
	proxyLastRecvLCPConfReq    []byte

	// proxyLCPOutcome is what the PPP driver did with the proxy LCP above,
	// written from the first EventLCPUp and kept across later LCP lifetimes.
	// Unknown until LCP first opens. Caller MUST hold tunnelsMu.
	proxyLCPOutcome ppp.ProxyLCPOutcome

	// Proxy authentication captured from ICCN (phase 6 PPP engine consumes these).
	// RFC 2661 Sections 4.4.5 and 9.5.
	proxyAuthenType      uint16
	proxyAuthenName      string
	proxyAuthenChallenge []byte
	proxyAuthenID        uint8
	proxyAuthenResponse  []byte

	// WEN error counters (RFC 2661 S19.1). Updated on each WEN received.
	callErrors CallErrorsValue

	// SLI ACCM values (RFC 2661 S19.2). Updated on each SLI received.
	accm ACCMValue

	// kernelSetupNeeded is set to true by handleICCN/handleOCCN when the
	// session transitions to L2TPSessionEstablished. The reactor checks
	// this flag after Process() returns and enqueues a kernelSetupEvent.
	// Phase 5 kernel integration.
	kernelSetupNeeded bool

	// handedFrames carries this session's PPP frames that the kernel passed up
	// to the tunnel socket. pppFrames creates it. Protected by tunnelsMu.
	handedFrames *ppp.FrameQueue

	// removed revokes queued setup before an asynchronous native worker can
	// acquire resources. nativeOwner retains this admission's cleanup receipt.
	removed     atomic.Bool
	nativeOwner atomic.Pointer[pppSessionFDs] //nolint:unused // read and written in kernel_linux.go

	// lnsMode records whether this session was established via handleICCN
	// (LNS side, true) or handleOCCN (LAC side, false). Used by the
	// kernel worker to set L2TP_ATTR_LNS_MODE.
	lnsMode bool

	// callingNumber is the Calling Number AVP (RFC 2661 Section 4.4.3) the
	// peer sent on the ICRQ, or the value ze put on an ICRQ it originated.
	// It is what RADIUS accounting reports as Calling-Station-Id (RFC 2865
	// Section 5.31). Empty when neither side named one, and an empty value
	// sends no attribute (RFC 2865 Section 5).
	callingNumber string

	// pppInterface is the kernel pppN interface name (e.g. "ppp0").
	// pppIfIndex is the immutable original kernel interface index captured at creation.
	pppInterface string
	pppIfIndex   uint32

	// pppAttempt identifies this exact local PPP handoff. Teardown MUST cancel
	// it even before admission has delivered a worker Control.
	pppAttempt ppp.SessionAttempt
	// framedRoutesRefused is the route count of the RADIUS profile PPP ended
	// this session for (ppp.EventSessionDown). handlePPPEvent sets it under
	// tunnelsMu before it removes the session; zero means no such refusal.
	framedRoutesRefused int
	// pppConstruction is published under tunnelsMu before the worker transfers
	// descriptors. A zero attempt cannot certify release while it is pending.
	pppConstruction *pppConstruction

	// channel retains the relayed PPPoE transport owner until the worker
	// borrows its descriptor for bridging. A departed subscriber refuses
	// that borrow instead of exposing a descriptor number the OS could reuse.
	// Nil means this session has no relayed PPPoE transport.
	channel callsink.RelayChannel
	// beforeBridge is optional resource preparation supplied only by an
	// accepted Service-Name relay. The kernel worker runs it before attaching
	// its own PPP channel; nil means no local lease needs releasing.
	beforeBridge callsink.BridgePreparation

	// relay is the exact owner of an accepted Service-Name or realm call.
	// Ordinary sessions carry no relay owner.
	relay *relayCall

	// RADIUS timeout cancellation. Set by handleSessionUp when the
	// RADIUS Access-Accept carried Session-Timeout or Idle-Timeout.
	// Canceled on session teardown. nil when no timeout is active.
	sessionTimeoutCancel  func()
	idleTimeoutCancel     func()
	sessionTimeoutContext context.Context
	idleTimeoutContext    context.Context
	timeoutLifetime       *sessionTimeoutLifetime

	// callResult carries the outcome of an operator-initiated call
	// (spec-followup-l2tp-call AC-4) back to the blocking RPC. Set when a
	// pendingCall with a result channel is placed on this session
	// (placePendingCallLocked); nil for peer-initiated sessions and
	// fire-and-forget (config-driven relay) calls. Signaled exactly once by
	// resolveCall: success when the session establishes, failure when it is
	// torn down before establishing. Buffered (cap 1) so the reactor never
	// blocks even if the RPC caller already timed out.
	callResult chan callOutcome

	fsmHistory *fsmHistoryRing
}

// resolveCall delivers the call outcome to a waiting RPC exactly once and
// clears the channel so a later teardown signal is a no-op. Non-blocking:
// callResult is buffered (cap 1) and a caller that already timed out simply
// leaves the value unread. No-op when callResult is nil (peer-initiated or
// fire-and-forget session). Caller MUST hold the owning reactor's tunnelsMu.
func (s *L2TPSession) resolveCall(o callOutcome) {
	if s.callResult == nil {
		return
	}
	s.callResult <- o
	s.callResult = nil
}

// State returns the session's current FSM state.
func (s *L2TPSession) State() L2TPSessionState { return s.state }

func (s *L2TPSession) transition(to L2TPSessionState, trigger string) {
	from := s.state
	s.state = to
	if s.fsmHistory != nil {
		s.fsmHistory.append(FSMTransition{
			Timestamp: time.Now(),
			From:      from.String(),
			To:        to.String(),
			Trigger:   trigger,
		})
	}
}

// LocalSID returns the session ID we assigned. Immutable after creation.
func (s *L2TPSession) LocalSID() uint16 { return s.localSID }

// Birth returns the immutable logical identity minted at admission. A nil
// session has no birth; it never manufactures one from its wire labels.
func (s *L2TPSession) Birth() subscriberid.L2TPBirth {
	if s == nil {
		return subscriberid.L2TPBirth{}
	}
	return s.birth
}

// SubscriberID returns the canonical DTO cached with the original birth.
// Constructors MUST set both before publication; readers MUST preserve them.
// A nil or unadmitted raw value has no identity and never gets a tuple fallback.
func (s *L2TPSession) SubscriberID() string {
	if s == nil {
		return ""
	}
	return s.subscriberID
}

// matchesPPPIdentity checks copied logical facts, not mutation authority.
// The caller MUST also validate the original Attempt or admitted Control.
func (s *L2TPSession) matchesPPPIdentity(birth subscriberid.L2TPBirth, id string) bool {
	if s == nil {
		return false
	}
	if !birth.IsValid() {
		return false
	}
	if id == "" {
		return false
	}
	if s.birth != birth {
		return false
	}
	return s.subscriberID == id
}

// RemoteSID returns the peer's Assigned Session ID.
func (s *L2TPSession) RemoteSID() uint16 { return s.remoteSID }

// CreatedAt returns the wall-clock time the session was allocated.
// Caller MUST hold the owning reactor's tunnelsMu.
func (s *L2TPSession) CreatedAt() time.Time { return s.createdAt }

// AssignedAddr returns the peer IP negotiated via IPCP / IPv6CP, or a
// zero netip.Addr when no NCP has completed yet.
// Caller MUST hold the owning reactor's tunnelsMu.
func (s *L2TPSession) AssignedAddr() netip.Addr { return s.assignedAddr }

// Username returns the PPP-authenticated peer identity, or "" when
// authentication is not yet complete or was not required.
// Caller MUST hold the owning reactor's tunnelsMu.
func (s *L2TPSession) Username() string { return s.username }

// maxAllocRetries caps the session ID collision retry loop to prevent
// infinite spinning when the ID space is exhausted.
const maxAllocRetries = 100

// allocateSessionID picks a random non-zero uint16 that is not already
// in use by this tunnel's session map. Returns 0 if the ID space is
// exhausted after maxAllocRetries attempts.
//
// RFC 2661: Session ID 0 is reserved and never assigned.
func (t *L2TPTunnel) allocateSessionID() uint16 {
	var buf [2]byte
	for range maxAllocRetries {
		if _, err := rand.Read(buf[:]); err != nil {
			return 0
		}
		sid := binary.BigEndian.Uint16(buf[:])
		if sid == 0 {
			continue
		}
		if _, exists := t.sessions[sid]; !exists {
			return sid
		}
	}
	return 0
}

// addSession inserts a session into the tunnel's session map.
// Caller MUST have verified that localSID is not already present.
func (t *L2TPTunnel) addSession(s *L2TPSession) {
	if t.sessions == nil {
		t.sessions = make(map[uint16]*L2TPSession)
	}
	t.sessions[s.localSID] = s
	t.armSetupCheck(s)
	t.noteSessionCount()
}

// noteSessionCount tells the reliable engine how many sessions its send queue
// must have room for. A tunnel built without an engine carries no messages.
func (t *L2TPTunnel) noteSessionCount() {
	if t.engine != nil {
		t.engine.noteSessions(len(t.sessions))
	}
}

// pppFrames answers the queue that hands PPP frames to this session's PPP side,
// and creates it on first use. Caller MUST hold tunnelsMu.
func (s *L2TPSession) pppFrames() *ppp.FrameQueue {
	if s.handedFrames == nil {
		s.handedFrames = ppp.NewFrameQueue()
	}
	return s.handedFrames
}

// sessionDown is one session a teardown removed from the tunnel, held on the
// tunnel until the reactor can deliver it after it releases tunnelsMu: the
// route observer's withdrawal, then (l2tp, session-down).
//
// The username is captured at removal because it lives only on the session
// struct the removal drops: a read taken after the map is cleared returns an
// empty string, which reaches RADIUS as a Stop record with no User-Name.
type sessionDown struct {
	// Original owners survive removal until physical cleanup is confirmed.
	session *L2TPSession
	tunnel  *L2TPTunnel
	// localTID travels with the event because a single drain can carry
	// sessions from more than one tunnel: a tie-breaker loss discards a
	// tunnel whose local TID is not the one the inbound packet named.
	localTID       uint16
	localSID       uint16
	username       string
	birth          subscriberid.L2TPBirth
	subscriberID   string
	cause          l2tpevents.TerminateCause
	network        l2tpevents.NetworkLifetime
	counterReceipt ppp.NetworkCounterReceipt
	// networkWithdrawn is the session's mark at removal: an LCP-down already
	// published the end of its network lifetime and LCP has not opened since.
	networkWithdrawn bool
	// framedRoutesRefused is the session's count at removal: the framed routes
	// of the RADIUS profile PPP ended it for. Zero means it ended otherwise.
	framedRoutesRefused int
	// ticket is the tunnel's order ticket for the drain that returned this
	// down. Every down of one drain carries the same ticket, and they are
	// delivered together in its one turn. drainPendingTeardowns sets it; a
	// down still queued on the tunnel has none.
	ticket sessionNoticeTicket
}

// sessionNoticeOrder orders every (l2tp, session-ip-assigned), session-up and
// session-down notification of every session the tunnel ever holds, a reused session ID
// included. tunnelsMu orders the state changes; a path that changed a session
// and has a notification to deliver takes a ticket while it still holds
// tunnelsMu, so tickets are issued in the order of the state changes. After it
// releases tunnelsMu it waits until every earlier ticket of the tunnel has
// finished, delivers, and finishes its own. No lock is held while a reader
// runs, so a slow reader delays only the later notifications of its own
// tunnel and the goroutine that carries them.
//
// The two counts are written only by issue and finish. Tickets finish in the
// order they were issued, because each one waits for its turn before it
// delivers. Safe for concurrent use.
type sessionNoticeOrder struct {
	mu sync.Mutex
	// turn is signaled on mu whenever either count moves.
	turn     *sync.Cond
	issued   uint64 // tickets handed out; the next ticket's number
	finished uint64 // tickets whose delivery ended, all numbered below this
}

func newSessionNoticeOrder() *sessionNoticeOrder {
	o := &sessionNoticeOrder{}
	o.turn = sync.NewCond(&o.mu)
	return o
}

// sessionNoticeTicket is one turn in a tunnel's sessionNoticeOrder. Only
// sessionNoticeOrder.issue makes one; the zero value is no ticket and MUST NOT
// be delivered.
type sessionNoticeTicket struct {
	order  *sessionNoticeOrder
	number uint64
}

// issueNoticeTicket takes the tunnel's next order ticket, for a session
// notification its caller has to deliver.
//
// Caller MUST hold tunnelsMu, and MUST deliver the ticket
// (sessionNoticeTicket.deliver) exactly once after it releases tunnelsMu, on
// every exit of its path, the exit of a panic the path recovers included: a
// ticket that is never delivered stops every later notification of the
// tunnel. The path meets this in one of two ways. Either the issue is its last
// step before it releases tunnelsMu and the delivery its first after, so
// nothing that can panic runs between them (handleSessionUp, teardownTunnel),
// or it defers the delivery before it takes tunnelsMu, so the deferred call
// runs after its deferred unlock (handle). A path with nothing to deliver
// MUST NOT take one.
func (t *L2TPTunnel) issueNoticeTicket() sessionNoticeTicket {
	if t.noticeOrder == nil {
		t.noticeOrder = newSessionNoticeOrder()
	}
	return t.noticeOrder.issue()
}

// issue hands out the next ticket. Called only by issueNoticeTicket, under
// tunnelsMu, which makes the ticket order the order of the state changes.
func (o *sessionNoticeOrder) issue() sessionNoticeTicket {
	o.mu.Lock()
	defer o.mu.Unlock()
	ticket := sessionNoticeTicket{order: o, number: o.issued}
	o.issued++
	o.turn.Broadcast()
	return ticket
}

// finish ends the delivery of the ticket whose turn it is. Called only by
// deliver, deferred, after that ticket's turn came.
func (o *sessionNoticeOrder) finish() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.finished++
	o.turn.Broadcast()
}

// awaitTurn blocks until every ticket numbered below number has finished.
//
// The wait is bounded by the deliveries ahead of it: each runs the readers of
// one notification, and the slowest reader in the tree is RADIUS accounting
// sending its Accounting-Stop, which is bounded at 10 seconds. The number of
// deliveries ahead is bounded by the goroutines that can carry one for this
// tunnel at once: the reactor goroutine and the operator, CoA and timeout
// callers, each of which holds at most one ticket of a tunnel at a time.
func (o *sessionNoticeOrder) awaitTurn(number uint64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	for o.finished < number {
		o.turn.Wait()
	}
}

// deliver waits until every earlier ticket of the tunnel has finished, runs
// notify, and finishes the ticket. The finish is deferred, so a reader that
// panics inside notify still finishes it and the tunnel's later notifications
// are not stopped.
//
// MUST be called exactly once for every ticket issueNoticeTicket returned, on
// every exit of the path that took it (the two shapes issueNoticeTicket
// names), and never while holding tunnelsMu: the wait would hold every state
// change of the reactor behind the slowest reader. notify runs on the caller's goroutine and
// MUST NOT deliver another ticket of the same tunnel: that ticket waits behind
// this one.
func (t sessionNoticeTicket) deliver(notify func()) {
	t.order.awaitTurn(t.number)
	defer t.order.finish()
	notify()
}

// removeSession is the ONE place a session leaves a tunnel, so it performs
// every obligation a removal carries: it cancels the session and idle
// timers, drops the session metadata, queues the kernel teardown when kernel
// resources exist, fails a call still waiting on an RPC, and queues the
// (l2tp, session-down) the reactor emits after it unlocks.
//
// cause is why this session ended, and it reaches RADIUS accounting as the
// Acct-Terminate-Cause of RFC 2866 Section 5.10. Every caller MUST name one
// that is true of its own path: a peer CDN names what the CDN Result Code
// says, a tunnel that went away names Lost Service, and an error ze detected
// names NAS Error.
//
// Removing a session the tunnel does not hold is a no-op and queues nothing.
func (t *L2TPTunnel) removeSession(sid uint16, cause l2tpevents.TerminateCause) {
	sess := t.sessions[sid]
	if sess == nil {
		return
	}
	// Capture the exact published network and attempt before cancellation
	// clears the timer cell or any asynchronous owner can finish release.
	var network l2tpevents.NetworkLifetime
	if sess.timeoutLifetime != nil {
		network = sess.timeoutLifetime.network
	}
	var counterReceipt ppp.NetworkCounterReceipt
	if sess.timeoutLifetime != nil {
		counterReceipt = sess.timeoutLifetime.counters
	}
	// Cancel only this admission; a reused wire SID cannot select a successor.
	sess.removed.Store(true)
	sess.pppAttempt.Cancel()
	cancelSessionTimeouts(sess)
	ClearSessionMetadata(sess.SubscriberID())
	established := sess.state == L2TPSessionEstablished
	if established {
		t.pendingKernelTeardowns = append(t.pendingKernelTeardowns, kernelTeardownEvent{
			localTID: t.localTID,
			localSID: sid,
			session:  sess,
			relay:    sess.relay,
		})
	}
	// AC-4: an operator call torn down before it established fails its RPC.
	// No-op once the session established (resolveCall already fired success).
	sess.resolveCall(callOutcome{err: errCallTornDown})
	// Every accepted relay reports its end. The access owner decides
	// when discovery has completed and may publish PADT.
	if sess.relay != nil {
		sess.relay.end("L2TP session to " + sess.relay.target() + " ended")
	}
	// The removed admission keeps its slot until the reactor confirms its
	// cleanup (retainedCleanups); deliverSessionDowns retains the root.
	t.retainedCleanups++
	t.pendingSessionDowns = append(t.pendingSessionDowns, sessionDown{
		session:        sess,
		tunnel:         t,
		localTID:       t.localTID,
		localSID:       sid,
		username:       sess.username,
		birth:          sess.Birth(),
		subscriberID:   sess.SubscriberID(),
		network:        network,
		counterReceipt: counterReceipt,
		cause:          cause,
		// The LCP-down that withdrew this network lifetime published its
		// subscriber session-down; the bridge does not publish it again.
		networkWithdrawn:    sess.networkWithdrawn,
		framedRoutesRefused: sess.framedRoutesRefused,
	})
	delete(t.sessions, sid)
	t.noteSessionCount()
}

// drainPendingTeardowns returns everything the removals queued on this tunnel
// and resets both lists: the kernel teardown events for the kernel worker,
// and one sessionDown for every session removed.
//
// The two lists differ deliberately. A kernel teardown exists only for a
// session that reached established, because only that session holds kernel
// resources. A sessionDown exists for every session removed, because the
// subscribers of the event decide for themselves whether they hold state for
// it.
//
// When it returns at least one down, the drain takes the tunnel's next order
// ticket for them (issueNoticeTicket) and stamps it on each, so the ticket
// travels with its batch through every caller that gathers downs:
// discardTunnelLocked, reapExpiredLocked, resolveTieBreakerLocked and
// locateTunnelLocked. A drain that returns no down takes no ticket.
//
// Caller MUST hold tunnelsMu, and MUST hand the downs to deliverSessionDowns
// after it unlocks, on every exit of its path, the exit of a panic the path
// recovers included, in one of the two shapes issueNoticeTicket names: a
// ticket never delivered stops every later notification of the tunnel, and a
// reader run under the lock would hold every state change of the reactor
// behind it.
func (t *L2TPTunnel) drainPendingTeardowns() ([]kernelTeardownEvent, []sessionDown) {
	teardowns := t.pendingKernelTeardowns
	t.pendingKernelTeardowns = nil
	downs := t.pendingSessionDowns
	t.pendingSessionDowns = nil
	if len(downs) == 0 {
		return teardowns, downs
	}
	ticket := t.issueNoticeTicket()
	for i := range downs {
		downs[i].ticket = ticket
	}
	return teardowns, downs
}

// sessionCount returns the number of active sessions on this tunnel.
func (t *L2TPTunnel) sessionCount() int {
	return len(t.sessions)
}

// sessionSlotLimit is the admission limit live and retained sessions share:
// max-sessions, or the 16-bit session ID space when max-sessions is 0.
func (t *L2TPTunnel) sessionSlotLimit() int {
	if t.maxSessions == 0 {
		return math.MaxUint16
	}
	return int(t.maxSessions)
}

// sessionSlotsHeld counts the admission slots in use: live sessions plus the
// removed ones whose cleanup is unconfirmed (retainedCleanups).
func (t *L2TPTunnel) sessionSlotsHeld() int {
	return t.sessionCount() + t.retainedCleanups
}

// sessionSlotsFull reports whether the tunnel admits no new session, and logs
// the refusal it causes, naming it with refusal ("ICRQ rejected"). Before it
// refuses for slots that removed sessions hold, it asks the reactor to release
// the ones whose cleanup is now confirmed, so a confirmed slot frees at once.
// When removed sessions still hold slots at the limit, the refusal is the
// operator error of reportCleanupHeldSessionSlots, raised as a
// doctor-ppp-cleanup warning; otherwise it is reportSessionLimit's
// doctor-l2tp-admission-limit event. Caller MUST hold tunnelsMu.
func (t *L2TPTunnel) sessionSlotsFull(refusal string, logger *slog.Logger) bool {
	limit := t.sessionSlotLimit()
	if t.sessionSlotsHeld() < limit {
		return false
	}
	if t.retainedCleanups != 0 {
		if t.releaseConfirmedCleanups != nil {
			t.releaseConfirmedCleanups()
		}
	}
	if t.sessionSlotsHeld() < limit {
		return false
	}
	if t.retainedCleanups != 0 {
		reportCleanupHeldSessionSlots(logger, refusal, t.localTID, limit, t.sessionCount(), t.retainedCleanups)
		return true
	}
	reportSessionLimit(logger, refusal, t.localTID, limit, t.sessionCount())
	return true
}

// lookupSession finds a session by our local session ID (the ID in the
// header of inbound packets). Returns nil if not found.
func (t *L2TPTunnel) lookupSession(localSID uint16) *L2TPSession {
	return t.sessions[localSID]
}

// lookupSessionByRemote finds a session by the peer's assigned session ID.
// Used to detect duplicate ICRQ/OCRQ from a malicious peer sending the
// same Assigned Session ID with different Ns values. Linear scan is
// acceptable: session counts per tunnel are small (typically < 100).
func (t *L2TPTunnel) lookupSessionByRemote(remoteSID uint16) *L2TPSession {
	for _, s := range t.sessions {
		if s.remoteSID == remoteSID {
			return s
		}
	}
	return nil
}

// clearSessions removes every session from the tunnel and returns the ones it
// removed, for the caller's logging. Used whenever the tunnel itself ends:
// RFC 2661 Section 6.4 says a StopCCN implicitly clears all active sessions.
//
// cause carries the obligation removeSession states, and it is the same for
// every session here because they all end for the one reason the tunnel did.
func (t *L2TPTunnel) clearSessions(cause l2tpevents.TerminateCause) []*L2TPSession {
	if len(t.sessions) == 0 {
		return nil
	}
	result := make([]*L2TPSession, 0, len(t.sessions))
	for _, s := range t.sessions {
		result = append(result, s)
	}
	// The sessions are collected before the first removal, so the walk never
	// reads the map removeSession is deleting from.
	for _, s := range result {
		t.removeSession(s.localSID, cause)
	}
	t.sessions = nil
	return result
}
