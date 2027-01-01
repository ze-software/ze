// Design: docs/research/l2tpv2-implementation-guide.md -- tunnel state machine (S9)
// Related: tunnel_fsm.go -- Process / handleMessage / handleSCCRQ
// Related: reactor.go -- owns the tunnel map and calls newTunnel

package l2tp

import (
	"container/list"
	"log/slog"
	"net/netip"
	"time"
)

// L2TPTunnelState enumerates the four tunnel FSM states from RFC 2661 S7.2.
// Idle is the initial and terminal state; Closed is a transient state
// during which the reliable engine still serves ZLB ACKs for retransmitted
// StopCCNs (retention window).
type L2TPTunnelState uint8

// FSM states.
const (
	L2TPTunnelIdle         L2TPTunnelState = iota // no control connection
	L2TPTunnelWaitCtlReply                        // LAC side: sent SCCRQ, waiting SCCRP
	L2TPTunnelWaitCtlConn                         // LNS side: sent SCCRP, waiting SCCCN
	L2TPTunnelEstablished                         // three-way complete
	L2TPTunnelClosed                              // teardown in progress, engine retains
)

// String returns the lowercase RFC name of the state. Used in logs.
func (s L2TPTunnelState) String() string {
	switch s {
	case L2TPTunnelIdle:
		return "idle"
	case L2TPTunnelWaitCtlReply:
		return "wait-ctl-reply"
	case L2TPTunnelWaitCtlConn:
		return "wait-ctl-conn"
	case L2TPTunnelEstablished:
		return "established"
	case L2TPTunnelClosed:
		return "closed"
	default:
		panic("BUG: unknown L2TP tunnel state")
	}
}

// L2TPTunnel carries one control connection's state. NOT safe for
// concurrent use; only the reactor goroutine accesses its fields.
type L2TPTunnel struct {
	localTID  uint16
	remoteTID uint16 // peer's Assigned Tunnel ID
	// peerIndexKey is fixed at construction, before dispatch can refresh
	// peerAddr or an SCCRP can assign remoteTID. Secondary registration and
	// removal MUST use this key rather than the current wire coordinates.
	peerIndexKey peerKey
	// peerAddr is the peer's addr:port. RFC 2661 S8.1 requires both to stay
	// static for the life of the tunnel. The address does (isPeerAddress); ze
	// follows the port, to tolerate a NAT rebind (followPeer).
	peerAddr netip.AddrPort
	state    L2TPTunnelState
	engine   *ReliableEngine
	logger   *slog.Logger

	// Captured from the peer's SCCRQ. Used for logging and for future
	// phases that may enforce bearer/framing policy.
	peerHostName   string
	peerFraming    uint32
	peerBearer     uint32
	peerRecvWindow uint16

	// ourChallenge is the 16-byte random Challenge value we emitted in
	// SCCRP when peer authentication was requested (sccrq.ChallengePresent
	// + non-empty SharedSecret). Used to verify the peer's Challenge
	// Response AVP in SCCCN (RFC 2661 S5.1.1; the AVPs are defined in
	// S4.4.3). Nil when we did not challenge the peer, or has been
	// cleared after successful SCCCN verification.
	//
	// Caller MUST hold the owning reactor's tunnelsMu. Mutated by the FSM
	// during handleSCCRQ/handleSCCCN.
	ourChallenge []byte

	// initiatorSecret is the per-remote CHAP-MD5 shared secret this tunnel
	// dials with (empty for answering tunnels and for dials with no secret).
	// The answering path authenticates every peer with a single global
	// secret (reactorParams.Defaults.SharedSecret), but an initiator may
	// dial many remotes each with its own secret, so sharedSecret prefers
	// this field over the global default when non-empty.
	//
	// Caller MUST hold the owning reactor's tunnelsMu. Set once at dial time.
	initiatorSecret string

	// tieBreaker is the 8-byte Tie Breaker AVP value captured from the
	// peer's SCCRQ when present (RFC 2661 S4.4.3). Used by the reactor when
	// a second SCCRQ arrives from the same peer address to decide which
	// tunnel keeps and which is torn down. Nil when the SCCRQ carried no
	// Tie Breaker AVP.
	//
	// Caller MUST hold the owning reactor's tunnelsMu. Set once by
	// handleSCCRQ and read by locateTunnelLocked's tie-breaker path.
	tieBreaker []byte

	// lastActivity records the time.Now() of the most recent inbound
	// control message from the peer. Used by the reactor to decide when
	// to send a HELLO keepalive (AC-12). Updated on every Process call
	// that delivers at least one message. Zero until the first delivery.
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	lastActivity time.Time

	// lastLiveness records the most recent proof that the peer is alive: a
	// delivered control message OR an acknowledgement of one of our
	// outstanding messages (Nr advance), INCLUDING a ZLB ACK of a HELLO.
	// This differs from lastActivity, which is updated only by delivered
	// non-ZLB messages: an idle-but-alive peer that only ZLB-ACKs our
	// HELLOs refreshes lastLiveness but not lastActivity. Dead-peer
	// detection (handleTick) tears the tunnel down when lastLiveness ages
	// past HelloRetries * HelloInterval. Set at establishment and on every
	// liveness signal. Zero until established. See
	// spec-l2tp-dead-peer-detection.
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	lastLiveness time.Time

	// createdAt records the time the tunnel object was allocated (SCCRQ
	// receive on LNS side, SCCRQ send on LAC side). Used by the CLI
	// snapshot to report uptime. Immutable after newTunnel.
	createdAt time.Time

	// halfOpenEntry is the tunnel's place in the reactor's halfOpen list, nil when
	// it has none. halfOpenCounted says that halfOpenBySource counts it. Caller MUST
	// hold the owning reactor's tunnelsMu.
	halfOpenEntry   *list.Element
	halfOpenCounted bool

	// setupCheckAt is when the tick next looks for a call whose setup stalled, zero
	// when none waits. Caller MUST hold the owning reactor's tunnelsMu.
	setupCheckAt time.Time

	fsmHistory *fsmHistoryRing

	// sessions maps our locally-assigned Session ID to the session state.
	// Nil until the first session is created. Keyed by local SID (the ID
	// in the header of inbound session-scoped messages).
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	sessions map[uint16]*L2TPSession

	// maxSessions is the per-tunnel session limit (0 = bounded only by the
	// 16-bit session ID space). Copied from config at tunnel creation time.
	// Live sessions and retainedCleanups share it (sessionSlotsFull).
	maxSessions uint16

	// retainedCleanups counts the sessions this tunnel removed whose PPP or
	// native cleanup is not confirmed yet. Each keeps the admission slot it
	// held while live, as ppp.SessionControl.CloseCanceledOwner requires:
	// "The caller MUST retain its existing admission slot until CleanupStatus
	// reports Released && Err==nil". removeSession adds one at removal, so the
	// slot never frees between removal and retention, and the reactor's
	// pruneRetiredSessionsLocked takes it back when it drops the session from
	// retiredSessions. Bound: live plus retained never exceeds the limit the
	// admission checks, so the tunnel's retained roots stay within it.
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	retainedCleanups int

	// releaseConfirmedCleanups is the reactor's pruneRetiredSessionsLocked,
	// bound by bindTunnelAdmissionLocked. An admission at the limit calls it
	// before refusing, so a slot whose cleanup was confirmed frees at once
	// without a walk of the retained roots on every admission. Nil on a
	// tunnel no reactor bound (unit tests): the held slots then stay held,
	// which refuses rather than admits.
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	releaseConfirmedCleanups func()

	// discarded is set once discardTunnelLocked removed the tunnel from the
	// reactor's maps. A discarded tunnel whose retainedCleanups is nonzero
	// still holds one max-tunnels slot (l2tpReactor.retainingTunnels).
	//
	// Caller MUST hold the owning reactor's tunnelsMu.
	discarded bool

	// pendingKernelTeardowns collects sessions that were removed from the
	// tunnel and had kernel resources. The reactor drains this after
	// Process() returns and enqueues kernelTeardownEvents. Phase 5.
	pendingKernelTeardowns []kernelTeardownEvent

	// pendingSessionDowns collects every session the tunnel removed, with
	// the username and the RFC 2866 Section 5.10 cause captured at removal.
	// The reactor drains this with drainPendingTeardowns and delivers one
	// (l2tp, session-down) per entry after it releases tunnelsMu.
	pendingSessionDowns []sessionDown

	// noticeOrder orders this tunnel's session notifications
	// (sessionNoticeOrder). Nil until issueNoticeTicket takes the tunnel's
	// first ticket, which creates it.
	//
	// Caller MUST hold the owning reactor's tunnelsMu to read or set the
	// field; the order it points to is safe for concurrent use.
	noticeOrder *sessionNoticeOrder

	// pendingCalls are the calls the reactor must originate the moment this
	// initiated tunnel reaches established: the one its dial was issued for
	// (placeIncomingCall / PlaceOutgoingCall), then every incoming call to
	// the same remote that arrived while it was connecting, in arrival
	// order (AC-10, spec-home-cpe-14), at most pendingCallsMax. Empty for
	// answering tunnels, for a bare Dial, and once established. Consumed
	// once by the reactor's establishment hook.
	//
	// Caller MUST hold the owning reactor's tunnelsMu. Set at dial time.
	pendingCalls []*pendingCall
}

// isPeerAddress reports whether from has the address of the tunnel's peer. A
// control message from any other address is not the peer's, whatever Tunnel ID it
// names: the ID has 16 bits and no secret.
//
// RFC 2661 Section 8.1: "Once the source and destination ports and addresses are
// established, they MUST remain static for the life of the tunnel."
func (t *L2TPTunnel) isPeerAddress(from netip.AddrPort) bool {
	return from.Addr().Unmap() == t.peerAddr.Addr().Unmap()
}

// followPeer records from as the peer's address when the message it carries is
// the one the tunnel expects next. An empty, old or early message proves nothing
// about who sent it, so it does not move the peer to another port.
func (t *L2TPTunnel) followPeer(from netip.AddrPort, hdr MessageHeader, payload []byte) {
	if len(payload) == 0 {
		return
	}
	if !t.engine.expects(hdr) {
		return
	}
	t.peerAddr = from
}

// acknowledgeTo sends the empty acknowledgements of outbound to from, which has
// the peer's address and can have another port. A message that the peer sends
// again after a NAT rebind does not move the peer (followPeer), and its sender
// still has to learn that it arrived.
//
// RFC 2661 Section 5.8, for a duplicate: it "MUST be acknowledged".
func acknowledgeTo(from netip.AddrPort, outbound []sendRequest) {
	for index := range outbound {
		if len(outbound[index].bytes) == ControlHeaderLen {
			outbound[index].to = from
		}
	}
}

// inSetup reports whether the control connection is being set up.
func (t *L2TPTunnel) inSetup() bool {
	if t.state == L2TPTunnelWaitCtlReply {
		return true
	}
	return t.state == L2TPTunnelWaitCtlConn
}

// newTunnel constructs a tunnel in the idle state with a pre-wired
// reliable engine. Caller owns the tunnel map entry; this function only
// produces the value. A secondary registration MUST use peerIndexKey.
func newTunnel(localTID, remoteTID uint16, peer netip.AddrPort, cfg ReliableConfig, logger *slog.Logger, now time.Time) *L2TPTunnel {
	cfg.LocalTunnelID = localTID
	cfg.PeerTunnelID = remoteTID
	return &L2TPTunnel{
		localTID:     localTID,
		remoteTID:    remoteTID,
		peerIndexKey: peerKey{addr: peer, tid: remoteTID},
		peerAddr:     peer,
		state:        L2TPTunnelIdle,
		engine:       NewReliableEngine(cfg),
		logger:       logger.With("local-tid", localTID, "peer", peer.String()),
		createdAt:    now,
		fsmHistory:   newFSMHistoryRing(),
	}
}

func (t *L2TPTunnel) transition(to L2TPTunnelState, trigger string) {
	from := t.state
	t.state = to
	if t.fsmHistory != nil {
		t.fsmHistory.append(FSMTransition{
			Timestamp: time.Now(),
			From:      from.String(),
			To:        to.String(),
			Trigger:   trigger,
		})
	}
}

// CreatedAt returns the time the tunnel object was allocated.
// Caller MUST hold the owning reactor's tunnelsMu.
func (t *L2TPTunnel) CreatedAt() time.Time { return t.createdAt }

// State returns the tunnel's current FSM state.
//
// Caller MUST hold the owning reactor's tunnelsMu (or be inside the
// reactor goroutine's dispatch path). Reading without the lock races
// with FSM transitions driven by subsequent inbound packets.
func (t *L2TPTunnel) State() L2TPTunnelState { return t.state }

// LocalTID returns the tunnel ID we assigned to the peer. Immutable
// after newTunnel so no lock is required.
func (t *L2TPTunnel) LocalTID() uint16 { return t.localTID }

// RemoteTID returns the peer's Assigned Tunnel ID from its SCCRQ/SCCRP.
// Immutable after newTunnel so no lock is required.
func (t *L2TPTunnel) RemoteTID() uint16 { return t.remoteTID }

// PeerAddr returns the last known peer address:port.
//
// Caller MUST hold the owning reactor's tunnelsMu (or be inside the
// reactor goroutine). The field is updated on every inbound datagram, a
// tolerance of peers that move: RFC 2661 S8.1 requires the address and
// port to stay static for the life of the tunnel.
func (t *L2TPTunnel) PeerAddr() netip.AddrPort { return t.peerAddr }

// Reaper gap (phase 3 known limitation):
// A tunnel that reaches L2TPTunnelWaitCtlConn but never receives SCCCN
// (peer disappears, peer requires Challenge we cannot answer until
// phase 4, etc.) has no retransmit schedule once the engine's 5
// SCCRP retransmits exhaust -- the engine calls for teardown but
// phase 3 does not act on it. The entry persists until the subsystem
// stops. Phase 5's timer/reaper closes this by acting on the engine's
// TeardownRequired signal. Documented in plan/spec-l2tp-3-tunnel.md
// Deferred Items.
