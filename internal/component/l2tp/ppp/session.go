// Design: docs/research/l2tpv2-ze-integration.md -- per-session PPP state ownership
// RFC: standards/rfc/short/rfc5072.md -- RFC 5072 Section 4.1 (Interface-Identifier comparison outcomes, referenced by peerInterfaceIDNegotiated)
// Related: manager.go -- Driver owns pppSession values in sessions map
// Related: session_run.go -- per-session goroutine main loop
// Related: auth_events.go -- authEventsOut requests on pppSession

package ppp

import (
	"io"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// pppSession is the per-session state owned by one goroutine in the
// Manager. Field writes are exclusive to the goroutine that owns the
// session; reads from outside (e.g. sessionForControl for `show l2tp
// session`) MUST acquire mu.
//
// Mirrors the L2TP reactor's per-tunnel ownership model: writer is
// the goroutine, readers lock briefly. RFC 1661 FSM transitions are
// dispatched via LCPDoTransition (pure function, no I/O) and the
// resulting actions are performed inline by the goroutine.
type pppSession struct {
	// Identification (immutable after StartSession).
	tunnelID     uint16
	sessionID    uint16
	l2tpBirth    subscriberid.L2TPBirth // zero means the transport supplied no L2TP birth
	subscriberID string
	attempt      SessionAttempt
	control      SessionControl
	// driver is the immutable owner even for a rejected cleanup-only handoff.
	driver      *Driver
	cleanupOnly bool
	// Immutable report ownership captured from the factory before admission.
	nativeBirthTag string
	nativeIdentity SessionIdentity
	// nativeReleaseMu is never acquired while d.mu is held.
	nativeReleaseMu sync.Mutex
	// Writes hold nativeReleaseMu AND driver.mu; pure observers hold driver.mu.
	nativeReleaseErr error
	// Physical release is distinct from index/budget retirement below.
	// Worker-owned IPv6 service startup/stop publishes this under Driver.mu.
	// A canceled-owner callback must never join the service or delete it early.
	ownerServicePending bool
	ownerServiceErr     error // retained child outcome, independent of physical Close
	ownerCloseAttempted bool
	ownerReleased       bool
	// Native-retention flags are protected by Driver.mu, never session.mu.
	nativeReserved bool
	nativeRetired  bool
	nativeReleased bool
	// Pending pointers are worker-owned; answers synchronize on request state.
	authRequest *authRequest
	ipRequest   *ipRequest
	// The worker opens each round; original cancellation/Close may end it.
	// This mutex covers metadata only and never spans native operations.
	authAdmissionMu     sync.Mutex
	authAdmission       *authAdmissionBinding
	authAdmissionClosed bool

	// networkCounterMu protects only these pointers/sequence, never native I/O.
	// The previous receipt survives removal until a new network supersedes it.
	networkCounterMu sync.Mutex
	networkSequence  l2tpevents.NetworkLifetime
	networkCurrent   *networkCounterLifetime
	networkPrevious  *networkCounterLifetime

	// The channel carries userspace PPP control frames. unitFile owns
	// the kernel PPP unit attached by PPPIOCCONNECT; framesIn is fed
	// by the lifetime reader on chanFile.
	//
	// Once the channel is connected, Linux ppp_input queues only a frame
	// whose protocol is 0xc000 or above (LCP, PAP, CHAP), or a CCP
	// fragment (PPP_CCPFRAG), on the channel,
	// and ppp_receive_nonmp_frame queues every other non-network frame
	// (IPCP, IPv6CP, CCP, an unknown protocol) on the unit
	// (drivers/net/ppp/ppp_generic.c, v6.12 lines 2318 and 2472).
	// unitFramesIn is fed by readUnitFrames, the lifetime reader on
	// unitFile, which unitConnected wakes after each connect. Both are nil
	// when unitFile is nil. unitIdle carries one signal each time the reader
	// reads EOF and goes back to sleep, and unitGone closes when it returns.
	// resetNCP (LCP leaving Opened) and resetRenegotiatedNetwork (an
	// established session's renegotiation) MUST each set unitDrainOwed when
	// they disconnect, and afterLCPOpen MUST then run awaitUnitDrained before
	// it connects again.
	chanFile      io.ReadWriter
	unitFile      io.Reader
	framesIn      <-chan []byte
	frameQueue    *FrameQueue // owns framesIn; nil in tests that feed framesIn
	unitFramesIn  <-chan []byte
	unitConnected chan struct{}
	unitIdle      chan struct{}
	unitGone      chan struct{}
	unitDrainOwed bool
	frames        FrameChannel
	dataplane     SessionHandle
	lnsMode       bool
	pppoe         bool

	// Protected by mu: descriptor shutdown cannot race post-NCP ioctls.
	filesClosed bool
	// afterLCPOpen MUST set this only after connect succeeds; resetNCP
	// MUST disconnect it before another authentication/NCP lifetime.
	channelConnected bool

	// Configuration captured from StartSession (immutable after
	// goroutine start).
	maxMRU            uint16
	echoInterval      time.Duration
	echoFailures      uint8
	authTimeout       time.Duration
	authRequired      bool
	authFallbackOrder []AuthMethod
	reauthInterval    time.Duration

	// configuredAuthMethod is the Auth-Protocol value ze will
	// advertise in its next LCP Configure-Request. Initialized from
	// StartSession.AuthMethod by manager.spawnSession BEFORE the
	// per-session goroutine starts (happens-before established by
	// the spawn); thereafter it is goroutine-owned. The session
	// goroutine mutates it on LCP Configure-Nak / Configure-Reject
	// of the Auth-Protocol option (RFC 1661 §5.3-5.4, spec Phase 8,
	// AC-13). No lock is held on read/write because the goroutine
	// is the sole accessor after spawn.
	configuredAuthMethod AuthMethod

	// Initial offer and bounded retry state belong to one LCP lifetime.
	// sendConfigureRequest MUST record actual offers; resetAuthNegotiation
	// MUST clear them only when a new lifetime starts, never on a timeout.
	initialAuthMethod      AuthMethod
	authNegotiationStarted bool
	authMethodsTried       uint8
	lcpRejectedAuth        bool
	authRefusalReason      string

	// Magic-Number for THIS session. Generated via crypto/rand by
	// the goroutine on entry; non-zero per RFC 1661 §6.4. Redrawn when a
	// Configure-Nak names it (RFC 1661 Section 6.4).
	magic uint32

	// magicNegotiated is set once the peer has Configure-Acked the
	// Magic-Number option, or a proxied LCP carried one. RFC 1661 Section
	// 5.8: "Until the Magic-Number Configuration Option has been
	// successfully negotiated, the Magic-Number MUST be transmitted as
	// zero." Every Echo packet ze sends reads it. A new Configure-Request
	// clears it, because it opens a new negotiation. Goroutine-owned.
	magicNegotiated bool

	// lastLCPRequest holds the options emitted by sendConfigureRequest:
	// MRU (4 octets), Magic-Number (6), and Authentication-Protocol (5).
	// Replies are checked against these exact bytes before entering the FSM.
	lastLCPRequest    [4 + 6 + 5]byte
	lastLCPRequestLen int
	// proxyCapture records the LCP exchange for a realm relay; nil unless
	// StartSession.CaptureProxyLCP. Session goroutine only.
	proxyCapture         *lcpCapture
	lastLCPRequestID     uint8
	lastLCPRequestSent   bool
	lastLCPReplyReceived bool
	localMRU             uint16
	lcpRejectedMRU       bool
	lcpRejectedMagic     bool

	// lcpProxied is true while the current LCP lifetime is the one that opened
	// on values the LAC negotiated, so no Configure-Request of Ze's own opened
	// it. run sets it when it admits proxy LCP, and resetAuthNegotiation clears
	// it when a new lifetime starts. Goroutine-owned.
	lcpProxied bool

	// proxyLCPOutcome is what run decided about the LAC's proxy LCP AVPs
	// before LCP could open. Every EventLCPUp of the session carries it.
	// Goroutine-owned.
	proxyLCPOutcome ProxyLCPOutcome

	// Cached authenticator decision, cleared when LCP restarts. Goroutine-owned.
	papReplyCode uint8

	// Accepted request principal for this LCP lifetime. Goroutine-owned.
	authenticatedUsername string
	// Immutable copied profile from this LCP lifetime's accepted request.
	// Goroutine-owned. Each assignment borrows its own copy.
	authenticatedFramedRoutes []l2tpevents.FramedRoute
	// framedRoutesRefused is the route count checkFramedRoutesLimit refused,
	// which fail reports on EventSessionDown; zero means it refused none. A
	// refusal always ends the session, so nothing clears it. Goroutine-owned.
	framedRoutesRefused int
	// RFC 2865 Section 5.12 Framed-MTU from this LCP lifetime's accepted
	// request, from 68 to 65535; zero means it carried none. Goroutine-owned.
	authenticatedFramedMTU uint16

	// Tracks final teardown publication. Owned by the session goroutine.
	sessionDownSent bool
	// sessionUpSent records that EventSessionUp was published: the session is
	// established, and stays so for its life. It decides what an LCP
	// renegotiation does (lcpRenegotiating): an established session keeps its
	// identity, authorization, addresses and network lifetime, names no
	// Authentication-Protocol unless reauthInForce, and reports the reopen with
	// EventSessionParamsChanged, never a second EventSessionUp. Session
	// goroutine only; afterLCPOpen MUST set it once, after publishing
	// EventSessionUp.
	sessionUpSent bool
	// lcpRenegotiating is true while one LCP transition of an established
	// session leaves Opened for Link Establishment (lcpRenegotiationEdge), so
	// its tld keeps the subscriber session (renegotiateNCP). Session goroutine
	// only; applyTransition MUST set it for the actions of that one transition
	// and clear it before it returns.
	lcpRenegotiating bool

	// peerTerminated is true from the peer's Terminate-Request in Opened
	// until negotiation restarts. While it holds, Stopped waits for a new
	// Configure-Request instead of ending the session (sessionEndedAt), and
	// a later teardown reports the peer's request as its cause
	// (terminateCause). Owned by the session goroutine.
	peerTerminated bool

	// peerMagic is the Magic-Number ze Configure-Acked in the peer's
	// Configure-Request, or the proxied one; zero when the peer did not
	// negotiate the option. RFC 1661 Section 6.4: "All received
	// Magic-Number fields MUST be equal to either zero or the peer's
	// unique Magic-Number, depending on whether or not the peer negotiated
	// a Magic-Number." Every received Echo packet is held to it.
	// Goroutine-owned.
	peerMagic uint32

	// echoID and terminateID are the Identifier counters for the
	// Echo-Request and Terminate-Request ze sends. RFC 1661 Sections 5.5
	// and 5.8: the Identifier "MUST be changed whenever the content of the
	// Data field changes, and whenever a valid reply has been received for
	// a previous request", so each send draws the next value. Goroutine-
	// owned.
	echoID      uint8
	terminateID uint8

	// Per-session CHAP Identifier counter. Shared between CHAP-MD5
	// (runCHAPAuthPhase) and MS-CHAPv2 (runMSCHAPv2AuthPhase) because
	// LCP negotiates exactly one Auth-Protocol method per session and
	// both methods use the same RFC 1994 Identifier-MUST-change-per-
	// Challenge rule (RFC 2759 Section 4 inherits the discipline).
	// Wraps at 256 which is far beyond any realistic re-auth cadence.
	chapIdentifier uint8

	// Driver's lifecycle events channel (write-only from this
	// goroutine). Carries Event (EventLCPUp / EventSessionUp / ...).
	eventsOut chan<- Event

	// Driver's auth events channel (write-only from this goroutine).
	// Carries EventAuthRequest / EventAuthSuccess / EventAuthFailure
	// consumed by the external auth handler (l2tp-auth plugin in
	// production, auto-accept responder in tests). Separate from
	// eventsOut so L2TP's reactor is not forced to pattern-match
	// auth types -- see auth_events.go.
	authEventsOut chan<- AuthEvent

	// Driver's IP events channel (write-only from this goroutine).
	// Carries EventIPRequest consumed by the external IP handler
	// (l2tp-pool plugin in production, in-test pool stub). Separate
	// channel for the same reason the auth channel is separate.
	ipEventsOut chan<- IPEvent

	// NCP configuration captured from StartSession. Zero/false means
	// the NCP is enabled (spec default "enable-*cp=true").
	disableIPCP   bool
	disableIPv6CP bool
	ipTimeout     time.Duration
	// prefixDelegation is StartSession.PrefixDelegation, handed to every
	// IPv6 service this session starts. Immutable after construction.
	prefixDelegation PrefixDelegation
	// Each NCP has the same RFC automaton as LCP and an independent Restart
	// budget. The session goroutine owns these; run/resetNCP MUST stop them.
	ipcpRestart   ncpRestart
	ipv6cpRestart ncpRestart
	// noNCPBound is the no-NCP bound (ncp_bound.go): one timer of
	// noNCPTimeout that runs while no enabled NCP is Opened, armed at the
	// start of the NCP phase or when the last Opened NCP leaves Opened, and
	// canceled by an NCP reaching Opened. Nil until the first NCP phase arms
	// it. Session goroutine only. resetNCP and run MUST cancel it.
	noNCPBound *time.Timer
	// noNCPBoundExpired records that the bound expired after session-up and
	// Ze drove LCP Close for it (closeIdleLink), so the Closed that Close
	// reaches reports Idle Timeout rather than User Request. Session
	// goroutine only; set once, the session ends at that Closed.
	noNCPBoundExpired bool

	// echoRequestRejected and echoReplyRejected record that the peer
	// Code-Rejected an LCP Echo-Request or Echo-Reply (receiveCodeReject),
	// after which Ze sends no packet of that Code for the life of the link:
	// the peer named it a Code it does not implement, which no LCP
	// renegotiation with the same peer changes. Session goroutine only.
	echoRequestRejected bool
	echoReplyRejected   bool
	// lcpRejectFatalReason records that the peer rejected a Code or Protocol
	// LCP cannot work without (RXJ-), and names what it rejected, so the
	// Closed or Stopped that event leads to reports NAS Error with that reason
	// rather than User Request. Empty until then. Session goroutine only; set
	// once, the session ends at that state.
	lcpRejectFatalReason string

	// NCP dispatch starts only after authentication completes. runNCPPhase
	// MUST set ncpStarted; LCP This-Layer-Down MUST clear it through resetNCP.
	ncpStarted bool

	// Driver's shutdown signal (the goroutine selects on this and
	// the chan fd's blocking read).
	stopCh <-chan struct{}

	// Per-session cancellation, closed by Driver.StopSession via
	// sessStopOnce.Do. The auth phase selects on this in addition
	// to stopCh so a single-session teardown (as opposed to a
	// whole-driver shutdown) unblocks a goroutine parked on
	// its request's answer channel. Closing chanFile alone is insufficient because
	// the auth phase runs before or alongside readFrames rather
	// than consuming from it. sessStopOnce guarantees idempotent
	// close if a future cleanup path joins StopSession.
	sessStop     chan struct{}
	sessStopOnce sync.Once

	// Realm relay handoff (relay_handoff.go). readerQuiesce is closed by
	// Driver.QuiesceSession through readerQuiesceOnce and tells readFrames
	// to return without reporting a read error; readerGone is closed by
	// readFrames when it returns. Both are nil for a session started
	// without StartSession.CaptureProxyLCP, which cannot be quiesced.
	// released is set by Driver.ReleaseSession before sessStop closes, and
	// run's teardown then sends no EventSessionDown: the transport still
	// carries the subscriber.
	readerQuiesce     chan struct{}
	readerQuiesceOnce sync.Once
	readerGone        chan struct{}
	released          atomic.Bool

	// done is closed by the goroutine on exit; the manager waits on
	// it during StopSession to confirm cleanup.
	done chan struct{}

	logger *slog.Logger

	// State below is mu-protected; written by the goroutine, read
	// by SessionByID.
	mu                   sync.Mutex
	state                LCPState
	negotiatedMRU        uint16
	negotiatedAuthMethod AuthMethod
	echoOutstanding      uint8     // count of unanswered Echo-Request
	lastEchoSentAt       time.Time // wall-clock of most recent Echo-Request; goroutine-owned

	// LCP Restart counter and Restart timer (RFC 1661 Section 4.6),
	// goroutine-owned: the session goroutine is the sole reader and writer,
	// so no lock is taken. restartCount is the value the Timeout event
	// branches on, TO+ while it is above zero and TO- once it reaches zero.
	// The timer is armed by the three actions RFC 1661 Section 4.1 names:
	// "Only the Send-Configure-Request, Send-Terminate-Request and
	// Zero-Restart-Count actions start or re-start the Restart timer."
	restartCount int
	restartTimer *time.Timer
	// Owned by run and adjusted at actual FSM edges, including transitions
	// handled inside authentication/NCP before the outer loop regains control.
	lcpConvergenceTimer *time.Timer
	lcpConfig           LCPConfig
	// Number of Configure-Naks sent since the last Configure-Ack. Owned by run.
	lcpNakCount int

	// chapRestart is the interval between two CHAP or MS-CHAPv2
	// Challenges of one authentication round (waitCHAPLike). Zero means
	// three seconds, the value every production session uses; only
	// a test sets it, to see retransmission without waiting seconds.
	chapRestart time.Duration

	// protocolRejectID is the Identifier of the next Protocol-Reject.
	// RFC 1661 Section 5.7: "The Identifier field MUST be changed for each
	// Protocol-Reject sent." Goroutine-owned; wraps at 256.
	protocolRejectID uint8

	// lcpCodeRejectID, ipcpCodeRejectID and ipv6cpCodeRejectID are the
	// Identifiers of the last Code-Reject sent on LCP, IPCP and IPv6CP.
	// RFC 1661 Section 5.6: "The Identifier field MUST be changed for each
	// Code-Reject sent." Goroutine-owned; each wraps at 256.
	lcpCodeRejectID    uint8
	ipcpCodeRejectID   uint8
	ipv6cpCodeRejectID uint8

	// NCP state, goroutine-owned after session spawn; no lock needed
	// because every writer is the session goroutine. Snapshot under
	// mu if SessionByID grows NCP-aware in a later phase.
	ipcpState        LCPState
	ipv6cpState      LCPState
	ipcpIdentifier   uint8
	ipv6cpIdentifier uint8

	// Last successfully transmitted NCP Configure-Request, retained for
	// reply correlation. writeNCPOptions emits one IP-Address (6 octets) or
	// one Interface-Identifier (10 octets). resetNCP MUST clear Sent while
	// preserving the identifier counters above for the next lifetime.
	lastIPCPRequest       [ipcpIPv4OptLen]byte
	lastIPCPRequestLen    int
	lastIPCPRequestID     uint8
	lastIPCPRequestSent   bool
	lastIPv6CPRequest     [ipv6cpInterfaceIDOptLen]byte
	lastIPv6CPRequestLen  int
	lastIPv6CPRequestID   uint8
	lastIPv6CPRequestSent bool

	localIPv4 netip.Addr
	peerIPv4  netip.Addr
	// peerIPv4Selectable is true when the address handler returned
	// PeerNegotiated (RFC 2865 Section 5.8, Framed-IP-Address == 0xFFFFFFFF).
	// While true, peerIPv4 starts unset and is populated only when IPCP is
	// about to send Configure-Ack for a validated proposal admitted by
	// admitPeerIPv4. checkPeerIPv4 performs side-effect-free eligibility checks
	// during request evaluation and Configure-Reject construction. resetNCP
	// MUST call releasePeerIPv4 and clear all four fields on LCP down.
	peerIPv4Selectable bool
	checkPeerIPv4      func(netip.Addr) bool
	admitPeerIPv4      func(netip.Addr) bool
	releasePeerIPv4    func()
	// refusedPeerIPv4 records an address refused at the LCPActSCA admission
	// commit point for the current packet only, so copyRejectedIPCPOptions
	// deterministically echoes it in Configure-Reject even if availability
	// changes between admission failure and reply construction.
	refusedPeerIPv4 netip.Addr
	dnsPrimary      netip.Addr
	dnsSecondary    netip.Addr
	// installedIPv4 owns the successful address installation independently
	// of the proposal, which a Configure-Nak can change before TLD runs.
	// Only confirmed withdrawal clears it; FSM state is not a resource receipt.
	installedIPv4 netip.Prefix
	// installedFramedIPv4 holds a receipt for each Framed-Route the session
	// asked its data plane to install, recorded before the call so an
	// uncertain add is still withdrawn. Only confirmed withdrawal removes a
	// receipt. Owned under nativeReleaseMu (framed_route.go).
	installedFramedIPv4 []framedRouteReceipt
	// localInterfaceID is Ze's own IPv6CP Interface-Identifier, seeded
	// once by requestIPv6CPInterfaceID (ncp.go) from
	// generateIPv6CPInterfaceID (ipv6cp.go), which retries until the
	// draw passes isValidIPv6CPInterfaceID -- so this field is never
	// legitimately the zero value. buildNakOrReject's equal-zero
	// Configure-Reject branch (ncp.go) is unreachable in production
	// for that reason; it exists for a peer that could otherwise force
	// the comparison RFC 5072 Section 4.1 still defines.
	localInterfaceID [8]byte
	peerInterfaceID  [8]byte

	// peerInterfaceIDNegotiated is the companion fact peerInterfaceID
	// needs and does not carry on its own: an all-zero identifier is
	// both the Go zero value and the one value RFC 5072 Section 4.1
	// never lets stand as the negotiated result, so the field alone
	// cannot tell "never set" from "set to a value ze would refuse".
	// True once peerInterfaceID holds a
	// value ze can trust, on either of its two legitimate paths:
	// evalIPv6CPRequest (ncp.go) accepted a Configure-Request that
	// carried the option, or requestIPv6CPInterfaceID (ncp.go) took an
	// explicit override from the address handler's IPResponse
	// (HasPeerInterface). The second path is not IPv6CP negotiation --
	// it is the operator's own assignment -- but it is an equally
	// trustworthy origin for the value, so it sets this fact too
	// (ai/rules/principles.md: a zero must never be a valid-looking
	// answer). Consulted by onNCPOpened (ncp.go) and
	// afterLCPOpenIPv6Service (session_run.go) before either publishes
	// or acts on peerInterfaceID.
	peerInterfaceIDNegotiated bool

	// ipv6cpMissingIdentifierNaked is RFC 5072 Section 4.1's one-shot
	// guard: "If the next Configure-Request does not include this
	// option, the peer MUST NOT send another Configure-Nak with this
	// option included." evalIPv6CPRequest (ncp.go) sets this true the
	// first time a Configure-Request arrives with no
	// Interface-Identifier option (earning one Configure-Nak
	// suggesting it), and Acks every later request that still omits
	// it, so a peer that never sends the option converges instead of
	// being Naked forever. resetNCP MUST clear it when LCP goes down.
	ipv6cpMissingIdentifierNaked bool

	// ipv4AssignmentPublished and ipv6AssignmentPublished record that this
	// LCP lifetime published that family's EventSessionIPAssigned and that
	// no EventSessionIPReleased has withdrawn it since. They are the guard
	// publishNCPRelease (ncp.go) reads: a family that reached Opened without
	// publishing (IPv6CP with no negotiated peer identifier, or an MRU below
	// the IPv6 minimum, onNCPOpened) holds nothing in the transport to
	// release. The network lifetime cannot answer this: it is one per
	// session, so the other family's assignment sets it too. Session
	// goroutine only. resetNCP MUST clear both when LCP goes down.
	ipv4AssignmentPublished bool
	ipv6AssignmentPublished bool

	// ipcpProtocolRejected and ipv6cpProtocolRejected record that the peer
	// Protocol-Rejected that NCP in this LCP lifetime, which took it to
	// Starting or Initial (stopRejectedNCP, ncp.go). The state alone cannot
	// say so: Starting is also the state of an NCP not yet started. The
	// NCP-phase settle (ncpSettled) counts a rejected NCP finished, and the
	// initial-negotiation bound (ncpPending) counts it no longer pending.
	// Session goroutine only. resetNCP MUST clear both when LCP goes down,
	// because the NCPs restart from Initial in the next LCP lifetime.
	ipcpProtocolRejected   bool
	ipv6cpProtocolRejected bool

	ipv6Svc *IPv6Service
}

// sessionInfo is a snapshot of pppSession state suitable for `show
// l2tp session` and tests. Returned by Manager.SessionByID under
// the per-session lock; safe to use after the lock is released.
type sessionInfo struct {
	TunnelID        uint16
	SessionID       uint16
	Identity        SessionIdentity
	State           LCPState
	NegotiatedMRU   uint16
	EchoOutstanding uint8
}

// snapshot copies the locked state into a SessionInfo. Caller MUST
// hold s.mu.
func (s *pppSession) snapshot() sessionInfo {
	return sessionInfo{
		TunnelID:        s.tunnelID,
		SessionID:       s.sessionID,
		Identity:        s.dataplane.Identity(),
		State:           s.state,
		NegotiatedMRU:   s.negotiatedMRU,
		EchoOutstanding: s.echoOutstanding,
	}
}
