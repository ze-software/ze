// Design: docs/research/l2tpv2-ze-integration.md -- L2TP reactor pattern
// RFC: standards/rfc/short/rfc2661.md -- RFC 2661 Sections 4.4.2, 4.4.3, 5.3, 5.5, 5.8, 7.2, 8.1
// Related: listener.go -- source of incoming packets and outbound sender
// Related: tunnel.go -- dispatch target and FSM state holder
// Related: tunnel_fsm.go -- message handling inside a tunnel
// Related: subsystem.go -- owns the reactor's lifecycle
// Related: reactor_kernel.go -- kernel and PPP event handling

package l2tp

import (
	"bytes"
	"container/list"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/pkg/ze"
)

// pppDriverIface is the subset of *ppp.Driver the reactor uses. Defined
// as an interface so subsystem_test.go can plug in a fake without
// constructing a real ppp.Driver and its per-session stream owners.
type pppDriverIface interface {
	SessionsIn() chan<- ppp.StartSession
	EventsOut() <-chan ppp.Event
}

// pppEventTypeFreeze pins the set of ppp.Event concrete types the
// reactor's handlePPPEvent switch knows about. Bumping the count here
// without adding the new type to the switch will compile (Go allows
// wider array literals), but every author touching this file is
// expected to treat this assertion as a checklist: the length MUST
// equal the number of ppp.Event cases handled in handlePPPEvent. When
// spec-6b adds EventAuthRequest etc., bump the length AND add a case.
var _ = [8]ppp.Event{
	ppp.EventLCPUp{},
	ppp.EventLCPDown{},
	ppp.EventSessionUp{},
	ppp.EventSessionParamsChanged{},
	ppp.EventSessionDown{},
	ppp.EventSessionRejected{},
	ppp.EventEchoRTT{},
	ppp.EventEchoUnsupported{},
}

// peerKey uniquely identifies a tunnel during SCCRQ retransmit dedup.
// RFC 2661 S5.3 allows multiple tunnels between the same IP pair, so
// peer address alone is insufficient; the peer's Assigned Tunnel ID AVP
// disambiguates.
type peerKey struct {
	addr netip.AddrPort
	tid  uint16
}

// reactorParams carries the per-reactor configuration. Constructed by
// the subsystem from parsed Parameters + hardcoded defaults (phase 3
// hardcodes host name and capabilities; phase 7 wires them through
// YANG).
type reactorParams struct {
	Generation       l2tpevents.ObservationGeneration // original native scope, set before publication
	LCP              ppp.LCPConfig
	ServerName       string         // `environment l2tp server` key of this reactor's listener, for operator errors
	ConfiguredListen netip.AddrPort // the listener the config declares now; a reload moves it, never the bound socket
	MaxTunnels       uint16         // 0 = unbounded (by this knob; uint16 still caps at 65535)
	MaxSessions      uint16         // 0 = unbounded per-tunnel session limit
	AuthMethod       ppp.AuthMethod // PPP Auth-Protocol first advertised to new sessions
	MRU              uint16
	AuthAllow        []ppp.AuthMethod
	AuthRequired     bool           // fail if LCP opens with AuthMethodNone
	ProxyLCP         ProxyLCPPolicy // `l2tp proxy-lcp`; Unspecified (tests) behaves as accept
	AuthTimeout      time.Duration  // PPP auth-phase timeout
	ReauthInterval   time.Duration  // periodic re-auth; 0 = disabled
	HelloInterval    time.Duration  // peer silence before HELLO; 0 = no keepalive
	HelloRetries     uint8          // dead-peer detection: unanswered HELLO intervals before teardown; 0 = disabled
	EnableIPCP       bool           // IPCP NCP enabled
	EnableIPv6CP     bool           // IPv6CP NCP enabled
	NCPTimeout       time.Duration  // NCP negotiation timeout
	CQMEchoInterval  time.Duration  // when >0, overrides PPP echo interval for CQM sampling
	Defaults         TunnelDefaults
	Clock            func() time.Time // injected for tests; time.Now if nil
}

// l2tpReactor is the single goroutine that owns the tunnel map and
// dispatches incoming datagrams to per-tunnel FSMs. All per-tunnel state
// (ReliableEngine, FSM state, peer addr:port) is mutated exclusively
// from this goroutine, which matches the phase-2 contract that
// ReliableEngine is not safe for concurrent use.
//
// tunnelsMu protects the two tunnel maps and the per-tunnel fields
// that tests introspect (state, peerAddr, peerHostName). Runtime hot
// paths (the reactor goroutine itself) still hold the lock for the
// brief moments of map mutation and tunnel state transition; tests
// grab it through TunnelCount/tunnelByLocalID/State accessors.
//
// Caller MUST call Stop after Start. Start is not idempotent; the
// underlying UDPListener must already be Start()ed before the reactor
// runs.
type l2tpReactor struct {
	listener *UDPListener
	logger   *slog.Logger
	params   reactorParams

	tunnelsMu        sync.Mutex
	tunnelsByLocalID map[uint16]*L2TPTunnel
	tunnelsByPeer    map[peerKey]*L2TPTunnel
	nextLocalTID     uint16
	// halfOpen lists the tunnels that peers opened and that never came up, oldest
	// first, and halfOpenBySource counts them for each address
	// (trackHalfOpenLocked, untrackHalfOpenLocked).
	halfOpen         list.List
	halfOpenBySource map[netip.Addr]int
	// l2tpV3WarnedAt is when an L2TPv3 message last logged its line (warnL2TPv3Due).
	l2tpV3WarnedAt time.Time
	// Removed admissions retain their original native and PPP receipts;
	// reusable wire labels never replace a pending cleanup owner. Each entry
	// holds an admission slot of the tunnel it was removed from until its
	// cleanup is confirmed (L2TPTunnel.retainedCleanups), which bounds the
	// map (retainRemovedSessions).
	retiredSessions map[*L2TPSession]*L2TPTunnel
	// retainingTunnels counts the discarded tunnels whose retainedCleanups
	// is nonzero. Each still holds a max-tunnels slot (tunnelSlotsFullLocked),
	// so tunnel churn cannot add roots past max-tunnels times max-sessions.
	retainingTunnels int

	// stopCCNLastSent bounds every StopCCN the reactor sends outside a
	// tunnel (answerRefusedSCCRQ). One slot per hash of the source
	// IP, so a spoofed flood allocates nothing and the table never grows.
	// Read and written only on the reactor goroutine, which is the sole
	// caller of handle, so it needs no lock.
	stopCCNLastSent [stopCCNLimitSlots]time.Time

	// hiddenLogLastSent bounds the "hidden AVP left hidden" line a TunnelID=0
	// SCCRQ earns (revealSCCRQ), with the slots and interval of
	// stopCCNLastSent but a table of its own: an SCCRQ whose unrevealed AVP
	// has M=0 draws no StopCCN, so sharing that table would leave its line
	// unbounded, and a logged line must not use up the StopCCN the same
	// datagram may still owe. Reactor goroutine only, no lock.
	hiddenLogLastSent [stopCCNLimitSlots]time.Time

	// Timer channels. Created by the reactor; the tunnelTimer goroutine
	// is owned by the subsystem, not the reactor, but the reactor creates
	// the channels at construction time so tests can work without a
	// subsystem. tickCh receives tick requests from the timer; updateCh
	// sends heap updates back to the timer.
	tickCh   chan tickReq
	updateCh chan heapUpdate

	// dialCh carries Dial requests from foreign goroutines to the single
	// reactor goroutine, which is the sole writer of the tunnel map (R-2).
	// Buffered so brief dial bursts do not block callers before the run
	// loop picks them up.
	dialCh chan dialRequest

	// Kernel integration channels. nil on non-Linux or when no kernel
	// worker is configured. The reactor checks for nil before use.
	// Phase 5 kernel integration. kernelWorkerSet tracks whether
	// SetKernelWorker has been called so the guard catches second calls
	// even when both pointers happen to be nil.
	kernelWorker    *kernelWorker
	kernelErrCh     <-chan kernelSetupFailed
	kernelSuccessCh <-chan kernelSetupSucceeded
	kernelWorkerSet bool

	// Phase 6a: PPP driver dispatch. nil when no PPP driver is wired
	// (non-Linux, no iface backend, or test paths that exercise only the
	// kernel layer). pppEventsOut mirrors pppDriver.EventsOut() so the
	// run-loop select can safely read it; a nil channel blocks forever
	// when pppDriver is unset, which is the desired semantics.
	pppDriver    pppDriverIface
	pppEventsOut <-chan ppp.Event
	// Captured before Start; its subsystem retains this OS owner until all
	// reactors and PPP sessions stop, independent of active-backend reloads.
	kernelBackend pppkernel.InterfaceOperations
	// newPPPSession MUST be bound before Start; the factory MUST consume both
	// descriptors on every outcome. The reactor transfers its claim only once.
	newPPPSession func(pppkernel.SessionConfig) (ppp.FrameChannel, ppp.SessionHandle, error)

	// observer belongs to this original generation, including retained cleanup.
	// The subsystem MUST assign it before Start; readers MUST never replace it.
	observer *Observer

	// spec-l2tp-8a: EventBus for emitting (l2tp, session-down) events.
	// Set by subsystem via SetEventBus before Start.
	eventBus ze.EventBus

	// diag-4: control packet capture ring.
	capture    *captureRing
	rawCapture atomic.Pointer[RawCaptureRing]

	mu      sync.Mutex
	stop    chan struct{}
	wg      sync.WaitGroup
	started bool
}

// newL2TPReactor constructs a reactor bound to the given listener. The
// listener must be started before the reactor is started; the reactor
// does not manage the listener's lifecycle.
func newL2TPReactor(listener *UDPListener, logger *slog.Logger, params reactorParams) *l2tpReactor {
	if logger == nil {
		logger = slog.Default()
	}
	if params.Clock == nil {
		params.Clock = time.Now
	}
	if params.Defaults.RecvWindow == 0 {
		params.Defaults.RecvWindow = 16
	}
	if params.Defaults.HostName == "" {
		params.Defaults.HostName = "ze"
	}
	return &l2tpReactor{
		listener:         listener,
		logger:           logger,
		params:           params,
		newPPPSession:    pppkernel.NewSession,
		nextLocalTID:     listener.bind.Port(),
		tunnelsByLocalID: make(map[uint16]*L2TPTunnel),
		tunnelsByPeer:    make(map[peerKey]*L2TPTunnel),
		tickCh:           make(chan tickReq, 1),
		updateCh:         make(chan heapUpdate, 16),
		dialCh:           make(chan dialRequest, dialChanDepth),
	}
}

// EnableCapture allocates the capture ring. Called when YANG
// diagnostics.capture is true. No-op if already enabled.
func (r *l2tpReactor) EnableCapture() {
	if r.capture == nil {
		r.capture = newCaptureRing()
	}
}

// CaptureSnapshot returns captured control messages. Nil-safe.
func (r *l2tpReactor) CaptureSnapshot(limit int, tunnelID uint16, peer string) []CaptureEntry {
	if r.capture == nil {
		return nil
	}
	return r.capture.Snapshot(limit, tunnelID, peer)
}

// EnableRawCapture allocates the raw byte capture ring for pcap export.
func (r *l2tpReactor) EnableRawCapture() {
	r.rawCapture.CompareAndSwap(nil, NewRawCaptureRing())
}

// DisableRawCapture releases the raw capture ring.
func (r *l2tpReactor) DisableRawCapture() {
	r.rawCapture.Store(nil)
}

// RawCaptureSnapshot returns raw captured bytes. Nil-safe.
func (r *l2tpReactor) RawCaptureSnapshot(limit int) []RawCaptureEntry {
	rc := r.rawCapture.Load()
	if rc == nil {
		return nil
	}
	return rc.Snapshot(limit)
}

// Start launches the reactor goroutine. Returns an error if already started.
func (r *l2tpReactor) Start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return errors.New("l2tp: reactor already started")
	}
	r.stop = make(chan struct{})
	r.started = true
	r.wg.Add(1)
	go r.run()
	return nil
}

// Stop signals the reactor to exit and waits for it. Idempotent.
func (r *l2tpReactor) Stop() {
	r.mu.Lock()
	if !r.started {
		r.mu.Unlock()
		return
	}
	r.started = false
	stop := r.stop
	r.mu.Unlock()

	close(stop)
	r.wg.Wait()
}

// run is the reactor's main loop. It consumes packets from the listener,
// timer tick requests, and dispatches each accordingly. The loop exits
// when r.stop fires. On stop, any packets already buffered in the RX
// channel are drained with release() only so the listener's slot pool
// frees promptly.
func (r *l2tpReactor) run() {
	defer r.wg.Done()
	rx := r.listener.RX()
	for {
		select {
		case pkt, ok := <-rx:
			if !ok {
				return
			}
			r.handle(pkt)
		case tr := <-r.tickCh:
			r.handleTick(tr)
		case dr := <-r.dialCh:
			r.handleDial(dr)
		case kerr := <-r.kernelErrCh:
			r.handleKernelError(kerr)
		case ksucc := <-r.kernelSuccessCh:
			r.handleKernelSuccess(ksucc)
		case ev := <-r.pppEventsOut:
			r.handlePPPEvent(ev)
		case <-r.stop:
			r.drainOnStop(rx)
			return
		}
	}
}

// drainOnStop releases every packet currently buffered in rx without
// dispatching it. Called from run() exclusively after r.stop has fired.
// Keeps the listener's slot pool available for readLoop's own shutdown
// path, which otherwise would wait on GC to reclaim abandoned closures.
// Bounded by rxPoolSize (the listener cannot produce more than that in
// flight at any moment).
func (r *l2tpReactor) drainOnStop(rx <-chan rxPacket) {
	for len(rx) > 0 {
		pkt, ok := <-rx
		if !ok {
			return
		}
		pkt.release()
	}
}

// handle processes one received datagram:
//   - Drop too-short and unsupported-version datagrams (phase 2 behavior).
//   - TunnelID == 0: parse the AVP body first; if the body is a
//     well-formed SCCRQ the reactor looks up or creates a tunnel keyed
//     by (peer addr:port, peer's Assigned Tunnel ID). A malformed body
//     is dropped BEFORE any state is allocated, so a peer cannot fill
//     our tunnel map with half-formed SCCRQs.
//   - TunnelID != 0: look up by local TID, and drop a datagram from another
//     address than the peer's. RFC 2661 S8.1 requires the peer to keep its
//     address and port static for the life of the tunnel. Following the port
//     (followPeer) is a TOLERANCE of a peer that does not (a NAT rebind, most
//     often), not a rule S8.1 states.
//   - Hand the packet to the tunnel's Process method which runs the
//     reliable engine and FSM, then send every resulting outbound
//     datagram AFTER releasing tunnelsMu so a slow UDP write does not
//     serialize inbound dispatch.
//
// The pool slot is released before return. `bytes` MUST NOT be retained
// past this call.
//
// handle is the control task's panic boundary (panic_guard.go): a panic
// anywhere below it is contained, the tunnel the datagram reached is cleared,
// and run goes on to the next event. tunnelsMu is released by a deferred
// check, so a panic inside the locked dispatch never leaves the map locked
// for the teardown and every other tunnel. The session-downs a drain returned
// are delivered by a deferred call that runs after that unlock and before the
// teardown, so a contained panic leaves no order ticket open for the
// teardown's own ticket to wait behind.
func (r *l2tpReactor) handle(pkt rxPacket) {
	defer pkt.release()

	dispatch := controlDispatch{from: pkt.from}
	defer l2tpPanics().control.Contain(dispatch.describe, r.clearTunnelAfterPanic(&dispatch))

	if len(pkt.bytes) < 6 {
		r.logger.Debug("l2tp: short datagram dropped", "from", pkt.from.String(), "len", len(pkt.bytes))
		return
	}

	hdr, err := ParseMessageHeader(pkt.bytes)
	if err != nil {
		if errors.Is(err, ErrUnsupportedVersion) {
			ver := pkt.bytes[1] & 0x0F
			if ver == 3 {
				if !r.warnL2TPv3Due() {
					return
				}
				r.logger.Warn("l2tp: L2TPv3 peer rejected (StopCCN emission arrives in later phase)", "from", pkt.from.String())
				return
			}
			r.logger.Debug("l2tp: unsupported version dropped", "from", pkt.from.String(), "version", ver)
			return
		}
		r.logger.Debug("l2tp: malformed header dropped", "from", pkt.from.String(), "error", err.Error())
		return
	}
	if !hdr.IsControl {
		r.handleDataMessage(pkt, hdr)
		return
	}
	payload := pkt.bytes[hdr.PayloadOff:int(hdr.Length)]
	dispatch.messageType = extractMsgType(payload)

	if r.capture != nil {
		r.capture.appendInbound(hdr.TunnelID, hdr.SessionID, extractMsgType(payload), pkt.from, int(hdr.Length), 0)
	}
	if rc := r.rawCapture.Load(); rc != nil {
		rc.Append(0, pkt.bytes[:hdr.Length])
	}

	// For TunnelID=0 (expected to be SCCRQ) parse the full AVP body
	// BEFORE grabbing tunnelsMu. A malformed body is rejected here,
	// without allocating a tunnel entry or consuming a local TID.
	var sccrq *sccrqInfo
	if hdr.TunnelID == 0 {
		// RFC 2661 Section 4.3
		info, perr := parseSCCRQ(r.revealSCCRQ(pkt.from, payload))
		if perr != nil {
			// RFC 2661 Section 7.2.1, idle state: "Receive SCCRQ, not
			// acceptable | Send StopCCN, Clean up | idle". parseSCCRQ marks
			// the failures that reach that row -- an AVP Section 6.1 makes
			// mandatory that is absent, unreadable, or out of range -- as an
			// *sccrqRejection; every other parse failure keeps its silent
			// drop. The answer is emitted here, still before tunnelsMu, so it
			// allocates no tunnel entry and consumes no local TID.
			if rejection, ok := errors.AsType[*sccrqRejection](perr); ok {
				r.answerRefusedSCCRQ(pkt.from, hdr.Ns, rejection)
			}
			r.logger.Debug("l2tp: TunnelID=0 packet with malformed body dropped",
				"from", pkt.from.String(), "error", perr.Error())
			return
		}
		if info.MessageType != MsgSCCRQ {
			r.logger.Debug("l2tp: TunnelID=0 packet that is not SCCRQ dropped",
				"from", pkt.from.String(), "message-type", uint16(info.MessageType))
			return
		}
		if info.ChallengePresent && r.cannotAnswerChallenge(pkt.from, info.AssignedTunnelID) {
			// RFC 2661 Section 7.2.1, idle state: "Receive SCCRQ, not
			// acceptable | Send StopCCN, Clean up | idle". Ze cannot answer the
			// challenge, and a tunnel made only to refuse it would hold a slot for
			// its whole retention, at an address that anybody can write.
			rejection := *errChallengeWithoutSecret
			rejection.PeerTunnelID = info.AssignedTunnelID
			r.answerRefusedSCCRQ(pkt.from, hdr.Ns, &rejection)
			return
		}
		sccrq = &info
	}

	// undelivered holds every session-down a drain below returned, until the
	// delivery takes it. Each down carries its tunnel's order ticket, and a
	// ticket never finished stops that tunnel's notifications for ever: the
	// teardown clearTunnelAfterPanic runs after a contained panic would wait
	// on it here, on the reactor goroutine, and every tunnel would stop. So a
	// panic between a drain and the delivery delivers the downs on the way
	// out. The call is deferred before tunnelsMu is taken, so it runs after
	// the deferred unlock below, and no reader ever runs under the lock.
	//
	// One window stays outside it: a panic inside locateTunnelLocked after a
	// tie-breaker discard, before the discarded downs reach undelivered. Those
	// downs are lost and their ticket stays open, and nothing waits on it:
	// discardTunnelLocked removed the tunnel from both maps in the step that
	// drained it, so no later path can reach that tunnel to take a ticket.
	var undelivered []sessionDown
	defer func() { r.deliverSessionDowns(undelivered) }()

	// Hold tunnelsMu across dispatch so every per-tunnel mutation (map
	// insert, FSM state change, peerAddr update) is race-free with
	// test introspection. We release the lock BEFORE sending outbound
	// bytes because listener.Send may block on a full kernel TX queue.
	r.tunnelsMu.Lock()
	tunnelsHeld := true
	defer func() {
		if tunnelsHeld {
			r.tunnelsMu.Unlock()
		}
	}()
	tunnel, discardTeardowns, discardDowns := r.locateTunnelLocked(pkt.from, hdr, sccrq)
	undelivered = discardDowns
	if tunnel == nil {
		tunnelsHeld = false
		r.tunnelsMu.Unlock()
		// Even if no tunnel is dispatched (peer lost the tie-breaker), the
		// loser tunnel may have queued kernel teardowns and session-downs we
		// must drain. The deferred delivery above delivers the downs as this
		// returns, after the teardowns are enqueued.
		r.enqueueKernelEvents(nil, discardTeardowns)
		return
	}
	dispatch.localTID = tunnel.localTID
	tunnel.followPeer(pkt.from, hdr, payload)
	now := r.params.Clock()
	stateBefore := tunnel.state
	outbound := tunnel.Process(hdr, payload, now, r.params.Defaults, sccrq)
	acknowledgeTo(pkt.from, outbound)
	// lastActivity is set inside Process only when the engine delivers
	// at least one new message (not on duplicates/out-of-window).

	// Initiator orchestration: a dialed tunnel that just reached established
	// originates its pending call (ICRQ for a LAC incoming call, OCRQ for an
	// LNS outgoing call). Runs on the reactor goroutine under tunnelsMu, so
	// no second writer touches the tunnel map (R-2); the ICRQ/OCRQ send joins
	// this dispatch's outbound batch.
	if stateBefore != L2TPTunnelEstablished && tunnel.state == L2TPTunnelEstablished {
		r.untrackHalfOpenLocked(tunnel)
		outbound = append(outbound, r.placePendingCallLocked(tunnel, now)...)
	}

	// Phase 5: collect kernel events while still holding tunnelsMu.
	// Tie-breaker losers add their teardowns into discardTeardowns above.
	setupEvents, teardownEvents, tunnelDowns := r.collectKernelEventsLocked(tunnel)
	tunnelDowns = append(tunnelDowns, undelivered...)
	undelivered = tunnelDowns
	teardownEvents = append(teardownEvents, discardTeardowns...)

	// Capture the tunnel's new deadline for the timer heap update.
	// If the tunnel just reached established and the engine has no
	// pending retransmits, schedule a HELLO deadline so the keepalive
	// timer is armed from the start.
	newDeadline := r.tunnelDeadlineLocked(tunnel, now)
	// spec-l2tp-9: capture tunnel info for event emission after unlock.
	stateAfter := tunnel.state
	localTID := tunnel.localTID
	peerAddr := tunnel.peerAddr.String()
	peerHostName := tunnel.peerHostName
	tunnelsHeld = false
	r.tunnelsMu.Unlock()

	// Withdraw the subscriber routes of the sessions a peer-initiated event
	// just tore down (incoming StopCCN clears the tunnel's sessions; CDN
	// clears one; tie-breaker losses discard a tunnel), then tell the readers
	// of (l2tp, session-down). Without the withdrawal the redistribute source
	// keeps the /32 injected after the session is gone. A peer hanging up is
	// the ORDINARY end of a session, so this is where most of an LNS's
	// Accounting-Stop records come from. The downs leave undelivered before
	// the call, so a reader that panics inside it is not delivered to twice
	// by the deferred delivery.
	//
	// This is the first step after the unlock, before the tunnel events
	// below: a tunnel-up or tunnel-down reader runs on this goroutine and may
	// end a session through the reactor, and that teardown's own ticket would
	// wait for ever behind a ticket this path still held undelivered.
	downs := undelivered
	undelivered = nil
	r.deliverSessionDowns(downs)

	// spec-l2tp-9 AC-1: emit tunnel lifecycle events after releasing lock.
	if r.eventBus != nil {
		if stateBefore != L2TPTunnelEstablished && stateAfter == L2TPTunnelEstablished {
			if _, err := l2tpevents.TunnelUp.Emit(r.eventBus, &l2tpevents.TunnelUpPayload{
				TunnelID:     localTID,
				PeerAddr:     peerAddr,
				PeerHostName: peerHostName,
			}); err != nil {
				r.logger.Warn("l2tp: tunnel-up emit failed", "error", err)
			}
		}
		if stateBefore != L2TPTunnelClosed && stateAfter == L2TPTunnelClosed {
			if _, err := l2tpevents.TunnelDown.Emit(r.eventBus, &l2tpevents.TunnelDownPayload{
				TunnelID: localTID,
				Reason:   "peer",
			}); err != nil {
				r.logger.Warn("l2tp: tunnel-down emit failed", "error", err)
			}
		}
	}

	// Phase 5: enqueue kernel events after releasing the lock.
	r.enqueueKernelEvents(setupEvents, teardownEvents)

	for _, req := range outbound {
		if r.capture != nil && len(req.bytes) > 12 {
			outSID := uint16(req.bytes[8])<<8 | uint16(req.bytes[9])
			r.capture.appendOutbound(localTID, outSID, extractMsgType(req.bytes[12:]), req.to, len(req.bytes))
		}
		if rc := r.rawCapture.Load(); rc != nil {
			rc.Append(1, req.bytes)
		}
		if err := r.listener.Send(req.to, req.bytes); err != nil {
			r.logger.Warn("l2tp: outbound send failed",
				"to", req.to.String(), "len", len(req.bytes), "error", err.Error())
		}
	}
	// Notify the timer of the tunnel's new deadline. Non-blocking because
	// updateCh is buffered (16 slots); if it is full, the timer will catch
	// up on the next drain. A dropped update only delays a tick by one
	// retransmit interval, which is acceptable.
	select {
	case r.updateCh <- heapUpdate{tunnelID: localTID, deadline: newDeadline}:
	case <-r.stop:
	}
}

// handleDataMessage hands one data message to the PPP side of its session.
//
// Data messages belong to the kernel's PPPoL2TP session. Linux passes one up to
// the tunnel socket when it does not take it itself, for two reasons:
//   - The kernel session does not exist yet. A LAC may send PPP right after its
//     ICCN, and the worker creates the kernel session only after that ICCN. The
//     frame is the subscriber's first LCP Configure-Request, so dropping it
//     holds the subscriber up for a whole LCP restart timer.
//   - The UDP payload is shorter than L2TP_HDR_SIZE_MAX (14 octets,
//     l2tp_udp_recv_core), such as an IPCP Terminate-Request sent without
//     Address and Control.
//
// A relayed session has no PPP side here, so its frames are dropped. So is a
// frame from an address that is not the tunnel's peer. The drop is logged at
// debug, because a peer can send these at line rate.
func (r *l2tpReactor) handleDataMessage(pkt rxPacket, hdr MessageHeader) {
	end := len(pkt.bytes)
	if hdr.HasLength {
		end = int(hdr.Length)
	}
	// hdr.PayloadOff is within end: ParseMessageHeader refuses the rest.
	queue, local := r.pppFramesFor(pkt.from, hdr.TunnelID, hdr.SessionID)
	if local {
		if queue.Hand(pkt.bytes[hdr.PayloadOff:end]) {
			return
		}
	}
	r.logger.Debug("l2tp: data message reached the tunnel socket and was dropped: "+
		"no local PPP session took it",
		reportFieldTunnelID, hdr.TunnelID, reportFieldSessionID, hdr.SessionID,
		"len", len(pkt.bytes), "from", pkt.from.String())
}

// pppFramesFor answers the queue of the established local session a data
// message names, or false when no local PPP session may take its frame. Caller
// MUST NOT hold tunnelsMu.
func (r *l2tpReactor) pppFramesFor(from netip.AddrPort, tid, sid uint16) (*ppp.FrameQueue, bool) {
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	tunnel := r.tunnelsByLocalID[tid]
	if tunnel == nil {
		return nil, false
	}
	if tunnel.peerAddr != from {
		return nil, false
	}
	sess := tunnel.lookupSession(sid)
	if sess == nil {
		return nil, false
	}
	if sess.state != L2TPSessionEstablished {
		return nil, false
	}
	if sess.relay != nil {
		return nil, false
	}
	if sess.channel != nil {
		return nil, false
	}
	return sess.pppFrames(), true
}

// stopCCNLimitSlots is the width of the table that bounds every StopCCN
// ze sends outside a tunnel, and stopCCNLimitInterval is the minimum gap
// between two emissions charged to one slot. A source is
// mapped to a slot by hashing its IP address, so two addresses can share
// one budget: the sharing is deliberate, because it fails towards sending
// LESS. Fixed width is what keeps a spoofed flood from allocating.
const (
	stopCCNLimitSlots    = 256
	stopCCNLimitInterval = time.Second
)

// tidNoTunnel is the Assigned Tunnel ID ze puts in a StopCCN it sends
// before any tunnel exists. RFC 2661 Section 4.4.3 requires the AVP to
// carry a non-zero value and requires a StopCCN to repeat "the Assigned
// Tunnel ID AVP first sent to the receiving peer" -- ze has sent none
// here, so it needs a value it will never hand to a real tunnel.
// allocateLocalTID skips this one, so a peer that keeps talking to it
// reaches no tunnel of ours.
const tidNoTunnel uint16 = 0xFFFF

// stopCCNSlot maps a source IP address to a slot in stopCCNLastSent
// (FNV-1a over the 16-byte form, so v4 and v6 hash alike).
func stopCCNSlot(a netip.Addr) int {
	const (
		offset64 uint64 = 14695981039346656037
		prime64  uint64 = 1099511628211
	)
	b := a.As16()
	h := offset64
	for _, c := range b {
		h ^= uint64(c)
		h *= prime64
	}
	return int(h % stopCCNLimitSlots)
}

// revealSCCRQ reveals the hidden AVPs of a TunnelID=0 body under the
// reactor's global shared secret, the one every answering tunnel
// authenticates with (L2TPTunnel.sharedSecret). setSharedSecret writes that
// secret under tunnelsMu, so it is read under the lock, which is taken only
// when the body carries a hidden AVP: a flood of plain SCCRQs never touches
// it. Caller MUST NOT hold tunnelsMu.
//
// An SCCRQ that wins a tie-break against a tunnel Ze dialed with a
// per-remote secret is revealed under the global secret too. That is the
// secret the answering tunnel it opens authenticates with (handleSCCRQ reads
// defaults.SharedSecret), and finding the dialed tunnel here would mean a walk
// of every tunnel per unauthenticated datagram.
//
// The datagram is unauthenticated and its source spoofable, so the one line
// an SCCRQ with AVPs left hidden earns is written at most once per
// stopCCNLimitInterval per source slot (hiddenLogLastSent), the bound
// answerRefusedSCCRQ puts on the StopCCN. Runs on the reactor goroutine.
func (r *l2tpReactor) revealSCCRQ(from netip.AddrPort, payload []byte) []byte {
	if !carriesHiddenAVP(payload) {
		return payload
	}
	r.tunnelsMu.Lock()
	secret := r.params.Defaults.SharedSecret
	r.tunnelsMu.Unlock()
	// RFC 2661 Section 4.3
	revealed, left := revealHiddenAVPs(payload, secret)
	if left.count == 0 {
		return revealed
	}
	now := r.params.Clock()
	slot := stopCCNSlot(from.Addr())
	if last := r.hiddenLogLastSent[slot]; !last.IsZero() && now.Sub(last) < stopCCNLimitInterval {
		return revealed
	}
	r.hiddenLogLastSent[slot] = now
	left.log(r.logger, from)
	return revealed
}

// answerRefusedSCCRQ replies to an SCCRQ that parseSCCRQ refused, and bounds
// how often it does so. RFC 2661 Section 7.1: "Receipt of an invalid or
// unrecoverable malformed control message should be logged appropriately and
// the control connection cleared to ensure recovery to a known state."
//
// The datagram that reaches here is unauthenticated and its source address is
// spoofable, so an unconditional reply would make ze a reflector. One rule
// bounds it and carries no exception: a slot is
// answered at most once per stopCCNLimitInterval, and every datagram
// above that is dropped in silence. A source address maps to exactly one
// slot, so no victim receives more than one StopCCN per interval, and the
// whole reactor emits at most stopCCNLimitSlots of them per interval.
//
// A source that owns a live tunnel gets no exemption. Nothing here proves
// return-routability: an attacker who knows the address of any current
// peer spoofs it, and an exemption keyed on that address would answer him
// at his own packet rate, aimed at that peer. What a real peer loses when
// it shares a busy slot is one diagnostic StopCCN. It retransmits, and a
// refused SCCRQ could not have opened a tunnel anyway.
//
// Runs on the reactor goroutine, before tunnelsMu is taken for dispatch,
// and allocates no tunnel entry. A suppressed datagram takes no lock and
// walks no table. An emitted one takes the two capture-ring locks inside
// sendUnassociatedStopCCN, and no other.
//
// The refused datagram is not logged here. handle logs every dropped
// TunnelID=0 body, this sentinel included, immediately after this call
// returns, so a second line would only add one netip.AddrPort.String and
// one slog call to each datagram of a flood.
func (r *l2tpReactor) answerRefusedSCCRQ(from netip.AddrPort, peerNs uint16, rejection *sccrqRejection) {
	now := r.params.Clock()
	slot := stopCCNSlot(from.Addr())
	if last := r.stopCCNLastSent[slot]; !last.IsZero() && now.Sub(last) < stopCCNLimitInterval {
		return
	}
	r.stopCCNLastSent[slot] = now
	r.sendUnassociatedStopCCN(from, peerNs, rejection)
}

// sendUnassociatedStopCCN transmits one StopCCN to a peer for which no
// tunnel exists and none is created. Every other StopCCN in ze leaves
// through teardownStopCCN, which needs a tunnel to hold the reliable
// engine; this one carries its own sequence numbers instead.
//
// RFC 2661 Section 4.4.3: "Before the Assigned Tunnel ID AVP is received
// from a peer, messages MUST be sent to that peer with a Tunnel ID value
// of 0 in the header of all control messages." The peer's Assigned Tunnel
// ID was 0, so ze has none and the header carries 0.
//
// Ns is 0 because this is the first control message ze sends on a control
// connection that never opened. Nr is the peer's Ns plus one, which is the
// sequence number ze would expect next (RFC 2661 Section 5.8).
func (r *l2tpReactor) sendUnassociatedStopCCN(to netip.AddrPort, peerNs uint16, rejection *sccrqRejection) {
	buf := GetBuf()
	defer PutBuf(buf)
	b := *buf
	// The rejection carries both codes, because RFC 2661 Section 4.4.2 does not
	// give every refusal the same pair. Result Code 2 says the Error Code names
	// the problem, and the Error Code is then 8 for an unknown AVP with the
	// M-bit set or 3 for "One of the field values was out of range or reserved
	// field was non-zero". That list defines no code for an ABSENT AVP, and 3 is
	// the code its own sentence in Section 7.1 pairs with one, so every
	// rejection but the vendor-AVP one takes 3. An unsupported Protocol Version
	// is the exception to the whole shape: Section 4.4.2 reserves Result Code 5
	// for it, and there the Error Code carries the highest version ze supports
	// rather than a fault, which is why neither value is fixed here. The
	// Error Message field carries the AVP's name either way: "an arbitrary
	// string providing further (human readable) text associated with the
	// condition". The details are fixed strings under 90 octets (errors.go),
	// so the body fits the 1500-octet pooled buffer.
	n := writeStopCCNBody(b[ControlHeaderLen:], tidNoTunnel, ResultCodeValue{
		Result:         rejection.Result,
		ErrorPresent:   true,
		Error:          rejection.ErrorCode,
		Message:        rejection.Detail,
		MessagePresent: true,
	})
	total := ControlHeaderLen + n
	WriteControlHeader(b, 0, uint16(total), rejection.PeerTunnelID, 0, 0, peerNs+1)

	// Both capture rings, as every other outbound send does, so `ze diag
	// l2tp` shows this reply beside the SCCRQ that drew it. The header
	// carries Tunnel ID 0 and Session ID 0 because no tunnel exists.
	if r.capture != nil {
		r.capture.appendOutbound(0, 0, MsgStopCCN, to, total)
	}
	if rc := r.rawCapture.Load(); rc != nil {
		rc.Append(1, b[:total])
	}
	if err := r.listener.Send(to, b[:total]); err != nil {
		r.logger.Warn("l2tp: StopCCN for refused SCCRQ not sent",
			"to", to.String(), "reason", rejection.Detail, "error", err.Error())
		return
	}
	r.logger.Info(rejection.Log,
		"to", to.String(), "reason", rejection.Detail,
		"result-code", rejection.Result, "error-code", rejection.ErrorCode)
}

// handleTick processes a tick request from the timer goroutine. It runs
// the engine's Tick for the specified tunnel, sends any retransmits,
// checks the HELLO keepalive interval for established tunnels, handles
// TeardownRequired, and reaps expired closed tunnels. After processing,
// it sends a heapUpdate back to the timer with the tunnel's new deadline.
//
// The tick also serves as the reaper sweep: every tick examines ALL
// closed tunnels for expiry, not just the one that fired. This is cheap
// at phase-5 scale (tens of tunnels).
func (r *l2tpReactor) handleTick(tr tickReq) {
	now := r.params.Clock()
	r.tunnelsMu.Lock()

	// Reaper sweep: check all closed tunnels for expiry. The returned
	// IDs are notified to the timer AFTER releasing the lock.
	reaped, reapTeardowns, reapDowns := r.reapExpiredLocked(now)

	tunnel, ok := r.tunnelsByLocalID[tr.tunnelID]
	if !ok {
		// Tunnel was reaped or discarded between the timer firing and
		// this dispatch. Send a zero-deadline update to remove the
		// stale heap entry.
		r.tunnelsMu.Unlock()
		r.enqueueKernelEvents(nil, reapTeardowns)
		r.deliverSessionDowns(reapDowns)
		r.notifyReaped(reaped)
		select {
		case r.updateCh <- heapUpdate{tunnelID: tr.tunnelID}:
		case <-r.stop:
		}
		return
	}

	// Run engine.Tick for retransmission.
	result := tunnel.engine.Tick(now)
	stateBefore := tunnel.state
	var outbound []sendRequest

	// Dead-peer detection: an Established tunnel whose peer has not proven
	// liveness for HelloRetries * HelloInterval is declared dead. Liveness
	// is a delivered control message OR an acknowledgement of one of our
	// outstanding messages (including a ZLB ACK of a HELLO), tracked as
	// tunnel.lastLiveness. This fires before the reliable engine's
	// retransmit exhaustion (~31s with defaults) whenever the threshold is
	// shorter, giving fast teardown when a peer (e.g. xl2tpd) dies without
	// sending StopCCN. It is deliberately kept separate from the retransmit
	// backoff and gated on Established, so setup (pre-Established) and
	// teardown (Closed) retain the full retransmit budget.
	// RFC 2661 Section 5.5: HELLO is used as a keepalive for the control
	// channel.
	deadPeer := false
	if !result.TeardownRequired && tunnel.state == L2TPTunnelEstablished &&
		r.params.HelloRetries > 0 && r.params.HelloInterval > 0 &&
		!tunnel.lastLiveness.IsZero() {
		deadline := time.Duration(r.params.HelloRetries) * r.params.HelloInterval
		if now.Sub(tunnel.lastLiveness) >= deadline {
			deadPeer = true
		}
	}

	teardownReason := "retransmit-timeout"
	if result.TeardownRequired || deadPeer {
		// Retransmit limit exhausted, or dead-peer keepalive timeout. Tear
		// down the tunnel.
		if deadPeer {
			teardownReason = "keepalive-timeout"
			r.logger.Info("l2tp: dead peer; keepalive timeout teardown",
				"tunnel", tunnel.localTID,
				"hello-retries", r.params.HelloRetries,
				"hello-interval", r.params.HelloInterval.String(),
				"since-liveness", now.Sub(tunnel.lastLiveness).String())
		} else if tunnel.state != L2TPTunnelClosed {
			// The peer never acknowledged a control message, an unanswered
			// SCCRQ included: an LNS that discards the LAC's address (accel-ppp
			// outside its client-ip-range) or a blocked path. The StopCCN
			// below is logged at Info, so without this line the operator sees
			// only that the tunnel failed, never that the peer was silent.
			r.logger.Warn("l2tp: peer never acknowledged a control message, so the tunnel is torn down; check that the peer accepts L2TP from this address and that UDP reaches it",
				"tunnel", tunnel.localTID,
				"peer", tunnel.peerAddr.String(),
				"state", tunnel.state.String())
		}
		if tunnel.state != L2TPTunnelClosed {
			// Both branches are the peer no longer answering: the keepalive
			// went unacknowledged, or the retransmit budget ran out. RFC 2866
			// Section 5.10 value 2, Lost Carrier, "DCD was dropped on the
			// port", is what ze already reports when LCP echo probes stop
			// being answered one layer up.
			outbound = append(outbound,
				tunnel.teardownStopCCN(now, ResultCodeValue{Result: resultGeneralError}, l2tpevents.TerminateCauseLostCarrier)...)
		}
	} else {
		// Queue retransmits produced by the engine.
		for _, wire := range result.Retransmits {
			outbound = append(outbound, sendRequest{to: tunnel.peerAddr, bytes: wire})
		}

		// HELLO keepalive check for established tunnels. Skip if the
		// engine already has outstanding retransmits: those serve as
		// keepalive signals, and adding a HELLO would consume an extra
		// retransmit slot that could cause premature TeardownRequired.
		if tunnel.state == L2TPTunnelEstablished && r.params.HelloInterval > 0 && tunnel.engine.Outstanding() == 0 {
			if !tunnel.lastActivity.IsZero() && now.Sub(tunnel.lastActivity) >= r.params.HelloInterval {
				outbound = append(outbound, tunnel.handleHelloTimer(now)...)
			}
		}
	}

	outbound = append(outbound, r.endStalledTunnelLocked(tunnel, now)...)
	if tunnel.state == L2TPTunnelEstablished {
		outbound = append(outbound, r.endStalledSetupsLocked(tunnel, now)...)
	}
	newDeadline := r.tunnelDeadlineLocked(tunnel, now)

	// Phase 5: collect kernel events (teardownStopCCN may have cleared
	// sessions). Last before the unlock, so the order ticket the drain issues
	// meets nothing that can panic before its delivery below. handleTick has
	// no panic boundary: a panic here ends the daemon, so it leaves no ticket
	// for anybody to wait on. The tickets reapExpiredLocked issued above
	// belong to tunnels already gone from both maps, which no later path can
	// reach to wait behind them.
	//
	// The setups are the ones an earlier dispatch could not hand out: a
	// session whose packet-path collection failed to read the listener's
	// socket keeps kernelSetupNeeded, and this collection clears it, so the
	// tick MUST enqueue what it collected or the session never reaches the
	// kernel or PPP.
	tickSetups, tickTeardowns, tickDowns := r.collectKernelEventsLocked(tunnel)
	stateAfter := tunnel.state
	localTID := tunnel.localTID
	r.tunnelsMu.Unlock()

	// A dead peer or an exhausted retransmit budget ends every session the
	// tunnel carried, and the subscriber never sent anything to say so. The
	// withdrawal of their subscriber routes, their Accounting-Stop, pool
	// release and shaper cleanup start here. A reaped tunnel was closed in an
	// earlier tick or packet, which delivered its sessions then, so its batch
	// is normally empty.
	//
	// The downs are delivered before the tunnel-down below: its reader runs on
	// this goroutine and may end a session through the reactor, and that
	// teardown's own ticket would wait for ever behind one still undelivered.
	r.deliverSessionDowns(append(reapDowns, tickDowns...))

	// spec-l2tp-9: emit tunnel-down when tick-driven teardown closes the tunnel.
	if r.eventBus != nil && stateBefore != L2TPTunnelClosed && stateAfter == L2TPTunnelClosed {
		if _, err := l2tpevents.TunnelDown.Emit(r.eventBus, &l2tpevents.TunnelDownPayload{
			TunnelID: localTID,
			Reason:   teardownReason,
		}); err != nil {
			r.logger.Warn("l2tp: tunnel-down emit failed", "error", err)
		}
	}

	// Phase 5: enqueue kernel events after releasing the lock.
	r.enqueueKernelEvents(tickSetups, append(reapTeardowns, tickTeardowns...))

	r.notifyReaped(reaped)
	for _, req := range outbound {
		if err := r.listener.Send(req.to, req.bytes); err != nil {
			r.logger.Warn("l2tp: outbound send failed",
				"to", req.to.String(), "len", len(req.bytes), "error", err.Error())
		}
	}

	select {
	case r.updateCh <- heapUpdate{tunnelID: localTID, deadline: newDeadline}:
	case <-r.stop:
	}
}

// notifyReaped sends zero-deadline heap updates for reaped tunnel IDs.
// Called AFTER releasing tunnelsMu.
func (r *l2tpReactor) notifyReaped(ids []uint16) {
	for _, tid := range ids {
		select {
		case r.updateCh <- heapUpdate{tunnelID: tid}:
		case <-r.stop:
			return
		}
	}
}

// reapExpiredLocked removes all tunnels in the closed state whose
// engine retention window has elapsed. Returns the IDs of reaped
// tunnels so the caller can notify the timer AFTER releasing the lock,
// plus any kernel teardown events from reaped tunnels whose sessions
// had kernel resources, plus the session-downs they queued, each reaped
// tunnel's batch under its own order ticket, which the caller MUST deliver
// (deliverSessionDowns).
//
// A tunnel reaches retention already closed, and closing it cleared its
// sessions, so both lists are normally empty here. They are returned rather
// than dropped because a session that reaches this point ended without
// telling anybody, which is the defect this plumbing exists to prevent.
// Caller MUST hold tunnelsMu.
func (r *l2tpReactor) reapExpiredLocked(now time.Time) ([]uint16, []kernelTeardownEvent, []sessionDown) {
	// Collect IDs first to avoid modifying the map during iteration.
	var expired []uint16
	for tid, t := range r.tunnelsByLocalID {
		if t.state == L2TPTunnelClosed && t.engine.Expired(now) {
			expired = append(expired, tid)
		}
	}
	teardowns := make([]kernelTeardownEvent, 0, len(expired))
	var downs []sessionDown
	for _, tid := range expired {
		t := r.tunnelsByLocalID[tid]
		// discardTunnelLocked drains and returns everything the tunnel
		// queued; the tunnel is about to become unreachable.
		tearDown, down := r.discardTunnelLocked(t, "retention expired")
		teardowns = append(teardowns, tearDown...)
		downs = append(downs, down...)
	}
	return expired, teardowns, downs
}

// locateTunnelLocked resolves the target tunnel for an inbound control
// datagram. Returns nil if the packet should be dropped (unknown TID or
// max-tunnels limit reached). The caller MUST hold tunnelsMu; mutations
// to tunnelsByLocalID / tunnelsByPeer happen inline. For TunnelID=0
// the caller MUST pass a pre-validated sccrqInfo (parseSCCRQ has
// already run); no tunnel is created for malformed input.
//
// The second and third return values carry what discarding a tunnel during
// tie-breaker resolution queued (Phase 5): the kernel teardowns the caller
// MUST enqueue to the kernel worker, and the session-downs it MUST deliver
// (deliverSessionDowns), which carry each discarded tunnel's order ticket.
// Both are owed after releasing tunnelsMu, even when the tunnel return is nil.
func (r *l2tpReactor) locateTunnelLocked(from netip.AddrPort, hdr MessageHeader, sccrq *sccrqInfo) (*L2TPTunnel, []kernelTeardownEvent, []sessionDown) {
	if hdr.TunnelID != 0 {
		t, ok := r.tunnelsByLocalID[hdr.TunnelID]
		if !ok {
			r.logger.Debug("l2tp: packet for unknown tunnel dropped",
				"from", from.String(), reportFieldTunnelID, hdr.TunnelID)
			return nil, nil, nil
		}
		if !t.isPeerAddress(from) {
			r.logger.Debug("l2tp: control message from an address that is not the tunnel's peer dropped",
				"from", from.String(), reportFieldTunnelID, hdr.TunnelID, "peer", t.peerAddr.String())
			return nil, nil, nil
		}
		return t, nil, nil
	}
	// TunnelID=0: caller has already parsed and validated the SCCRQ.
	// sccrq.AssignedTunnelID is guaranteed non-zero by parseSCCRQ.
	if sccrq == nil {
		panic("BUG: locateTunnelLocked called with TunnelID=0 and nil sccrqInfo")
	}
	key := peerKey{addr: from, tid: sccrq.AssignedTunnelID}
	if existing, ok := r.tunnelsByPeer[key]; ok {
		// Retransmitted SCCRQ. Let the existing tunnel's reliable engine
		// handle dedup + ACK. INFO level so operators can see retransmit
		// pressure in a log -- legitimate first-contact retransmits are
		// rare enough that this does not flood.
		r.logger.Info("l2tp: SCCRQ retransmit matched existing tunnel",
			"from", from.String(), "peer-tid", sccrq.AssignedTunnelID, "local-tid", existing.localTID)
		return existing, nil, nil
	}
	// The SCCRQ opens the control connection, so it is the sender's first message
	// and answers none. RFC 2661 Section 3.1: "Ns indicates the sequence number for
	// this data or control message, beginning at zero". Any other number would leave a tunnel whose engine discards the SCCRQ, and
	// which nothing then ends.
	if hdr.Ns != 0 {
		r.logger.Debug("l2tp: SCCRQ that is not its sender's first message dropped", "from", from.String(), "ns", hdr.Ns)
		return nil, nil, nil
	}
	if hdr.Nr != 0 {
		r.logger.Debug("l2tp: SCCRQ that acknowledges a message dropped", "from", from.String(), "nr", hdr.Nr)
		return nil, nil, nil
	}
	// Tie breaker resolution (RFC 2661 S4.4.3; S7.2 names the collision).
	// When a second SCCRQ arrives
	// from the same peer address with a Tie Breaker AVP, compare it
	// byte-wise against tie breakers stored on any existing tunnel from
	// the same peer address. Lower value wins and keeps its tunnel;
	// higher value's SCCRQ is dropped. Equal means both discard (RFC 2661
	// S4.4.3: "both sides MUST discard their tunnels").
	//
	// This runs only when BOTH the new SCCRQ and an existing tunnel carry
	// tie breakers; a peer that omits the AVP on either SCCRQ keeps both
	// tunnels per RFC 2661 S5.3 (multiple concurrent tunnels between
	// the same addr pair are legitimate).
	var (
		teardowns []kernelTeardownEvent
		downs     []sessionDown
	)
	if sccrq.TieBreakerPresent {
		tunnel, tieTeardowns, tieDowns := r.resolveTieBreakerLocked(from, sccrq.TieBreakerValue)
		teardowns = tieTeardowns
		downs = tieDowns
		if tunnel == nil {
			return nil, teardowns, downs
		}
	}
	if r.sourceFullLocked(from.Addr()) {
		r.logger.Debug("l2tp: SCCRQ dropped: its address has too many tunnels that never came up", "from", from.String())
		return nil, teardowns, downs
	}
	// Max-tunnels enforcement. MaxTunnels == 0 means bounded only by the
	// uint16 TID ceiling. Discarded tunnels whose session cleanup is
	// unconfirmed still hold their slot (tunnelSlotsFullLocked).
	if r.tunnelSlotsFullLocked("SCCRQ rejected", slog.String("from", from.String())) {
		// Phase 3 drops; phase 4 will emit StopCCN Result Code 2.
		return nil, teardowns, downs
	}
	localTID, err := r.allocateLocalTID()
	if err != nil {
		r.logger.Warn("l2tp: local tunnel ID allocation failed; SCCRQ dropped",
			"from", from.String(), "error", err.Error())
		return nil, teardowns, downs
	}
	t := newTunnel(localTID, sccrq.AssignedTunnelID, from, r.reliableConfig(), r.logger, r.params.Clock())
	r.bindTunnelAdmissionLocked(t)
	r.tunnelsByLocalID[localTID] = t
	r.tunnelsByPeer[t.peerIndexKey] = t
	r.trackHalfOpenLocked(t)
	r.logger.Info("l2tp: new tunnel created from SCCRQ",
		"from", from.String(), "local-tid", localTID, "peer-tid", sccrq.AssignedTunnelID)
	return t, teardowns, downs
}

// resolveTieBreakerLocked compares the new SCCRQ's Tie Breaker value
// against every tunnel with the same peer address that carries a Tie Breaker
// and whose setup runs. RFC 2661 Section 4.4.3 chooses a tunnel "where both LAC
// and LNS request a tunnel concurrently", so a tunnel that is up or closed is in
// no collision, and an SCCRQ whose source anybody can write never discards it.
// An SCCRQ that arrives after the collision ended opens a tunnel of its own: it
// can also come from a peer that restarted, which Ze must not lock out. Returns nil tunnel if the new SCCRQ must be dropped (it
// lost the comparison, or the values were equal and both sides discard).
// On success (new SCCRQ wins or has no conflict) returns a non-nil
// sentinel. The teardowns return value carries kernel cleanup events
// from any discarded loser tunnels and the downs value the session-downs
// they queued, each loser's batch under that loser's own order ticket; the
// caller MUST enqueue the first and deliver the second (deliverSessionDowns).
//
// Caller MUST hold tunnelsMu. Called only when sccrq.TieBreakerPresent
// is true and newTB is non-nil.
func (r *l2tpReactor) resolveTieBreakerLocked(from netip.AddrPort, newTB []byte) (*L2TPTunnel, []kernelTeardownEvent, []sessionDown) {
	sentinel := &L2TPTunnel{} // non-nil "proceed" return value
	var losers []*L2TPTunnel
	newLoses := false
	for _, existing := range r.tunnelsByLocalID {
		if existing.peerAddr.Addr() != from.Addr() {
			continue
		}
		if existing.tieBreaker == nil {
			continue
		}
		if !existing.inSetup() {
			continue
		}
		cmp := bytes.Compare(newTB, existing.tieBreaker)
		if cmp < 0 {
			// New SCCRQ's tie breaker is lower -> new wins, existing discarded.
			losers = append(losers, existing)
			continue
		}
		if cmp > 0 {
			// Existing is lower -> existing wins, new SCCRQ dropped.
			newLoses = true
			continue
		}
		// Equal -> both sides discard (RFC 2661 S4.4.3).
		losers = append(losers, existing)
		newLoses = true
	}
	teardowns := make([]kernelTeardownEvent, 0, len(losers))
	var downs []sessionDown
	for _, loser := range losers {
		tearDown, down := r.discardTunnelLocked(loser, "tie-breaker lost")
		teardowns = append(teardowns, tearDown...)
		downs = append(downs, down...)
	}
	if newLoses {
		r.logger.Info("l2tp: new SCCRQ discarded by tie breaker",
			"from", from.String())
		return nil, teardowns, downs
	}
	return sentinel, teardowns, downs
}

// discardTunnelLocked removes this original tunnel's entries from both lookup
// maps and marks it closed. A reused key's new owner is preserved. Returns what
// clearSessions queued: the kernel teardown events for
// the sessions that held kernel resources, which the caller MUST enqueue to
// the kernel worker, and one session-down per session under the tunnel's
// order ticket, which the caller MUST deliver after it unlocks
// (deliverSessionDowns). Caller MUST hold tunnelsMu.
func (r *l2tpReactor) discardTunnelLocked(t *L2TPTunnel, reason string) ([]kernelTeardownEvent, []sessionDown) {
	// AC-4: a dialed tunnel that loses the tie-breaker (or expires in
	// retention) is discarded before it establishes, so its pending call is
	// never placed on a session and would otherwise be dropped silently. Fail
	// the blocking RPC with the discard reason (e.g. "tie-breaker lost").
	t.resolvePendingCall(callOutcome{err: fmt.Errorf("%w (%s)", errCallTunnelSetupFailed, reason)})
	// Phase 5: clear sessions so kernel teardown events are queued. Ze is
	// discarding this tunnel from its own state after detecting a collision
	// or an expiry, which RFC 2866 Section 5.10 value 9 states as "NAS
	// detected some error (other than on the port) which required ending the
	// session".
	t.clearSessions(l2tpevents.TerminateCauseNASError)
	teardowns, downs := t.drainPendingTeardowns()
	if r.tunnelsByLocalID[t.localTID] == t {
		delete(r.tunnelsByLocalID, t.localTID)
	}
	if r.tunnelsByPeer[t.peerIndexKey] == t {
		delete(r.tunnelsByPeer, t.peerIndexKey)
	}
	r.untrackHalfOpenLocked(t)
	t.state = L2TPTunnelClosed
	r.markTunnelDiscardedLocked(t)
	r.logger.Info("l2tp: tunnel discarded",
		"local-tid", t.localTID, "peer", t.peerAddr.String(), "reason", reason)
	return teardowns, downs
}

// allocateLocalTID picks a non-zero uint16 not already present in
// tunnelsByLocalID. It uses a monotonic counter with wrap-around that
// skips zero and tidNoTunnel; on collision it scans forward up to 8
// slots. Returns an error only if the 65534 address space is fully
// occupied (which coincides with max-tunnels at its ceiling).
func (r *l2tpReactor) allocateLocalTID() (uint16, error) {
	const maxProbe = 8
	for range maxProbe {
		r.nextLocalTID++
		// tidNoTunnel is the Assigned Tunnel ID a tunnel-free StopCCN
		// carries, so no real tunnel may hold it: a peer that answers one
		// must not reach a stranger's tunnel.
		if r.nextLocalTID == 0 || r.nextLocalTID == tidNoTunnel {
			r.nextLocalTID = 1
		}
		if _, taken := r.tunnelsByLocalID[r.nextLocalTID]; !taken {
			return r.nextLocalTID, nil
		}
	}
	return 0, fmt.Errorf("l2tp: no free tunnel IDs after %d probes", maxProbe)
}

// TunnelCount returns the number of tunnels currently tracked by the
// reactor. Acquires tunnelsMu so tests may call it concurrently with
// reactor-goroutine map mutations.
func (r *l2tpReactor) TunnelCount() int {
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	return len(r.tunnelsByLocalID)
}

// tunnelByLocalID returns the tunnel with the given local TID, or nil
// if none. Intended for tests; thread-safe.
func (r *l2tpReactor) tunnelByLocalID(tid uint16) *L2TPTunnel {
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	return r.tunnelsByLocalID[tid]
}
