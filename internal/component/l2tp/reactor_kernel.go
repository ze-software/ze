// Design: docs/research/l2tpv2-ze-integration.md -- Kernel and PPP event handling
// Related: reactor.go -- core L2TP reactor loop

package l2tp

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"slices"

	l2tpevents "github.com/ze-software/ze/internal/component/l2tp/events"
	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	pppkernel "github.com/ze-software/ze/internal/component/l2tp/ppp/kernel"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/subscriberid"
)

// Keys shared by the log lines and diagnostic report details that name a
// session, so every surface spells a field the same way.
const (
	reportFieldTunnelID     = "tunnel-id"
	reportFieldSessionID    = "session-id"
	reportFieldSubscriberID = "subscriber-id"
	reportFieldPPPUnit      = "ppp-unit"
	reportFieldCause        = "cause"
	reportFieldError        = "error"
)

const sessionAssignmentReportSubject = "subscriber network assignment"

var errPPPLogicalIdentity = errors.New("l2tp: session has no admitted logical identity")

// collectKernelEventsLocked scans the tunnel for sessions that need
// kernel setup and drains everything a session removal queued on it.
// Caller MUST hold tunnelsMu, and MUST deliver the downs as
// drainPendingTeardowns states.
func (r *l2tpReactor) collectKernelEventsLocked(tunnel *L2TPTunnel) ([]kernelSetupEvent, []kernelTeardownEvent, []sessionDown) {
	var setups []kernelSetupEvent
	if r.kernelWorker != nil {
		setups = r.kernelSetupsLocked(tunnel)
	}
	// Drain last, so the order ticket it issues is in the caller's hands the
	// moment it exists: a panic in the setup scan above takes no ticket with
	// it. Unconditionally: the route observer and the session-down readers
	// must learn of torn sessions even when no kernel worker is present
	// (non-Linux, tests), so the drain cannot be gated on r.kernelWorker.
	teardowns, downs := tunnel.drainPendingTeardowns()
	return setups, teardowns, downs
}

// kernelSetupsLocked answers the kernel setup event of every session of the
// tunnel that needs one, and clears its need. Caller MUST hold tunnelsMu, and
// MUST enqueue every event it answers.
func (r *l2tpReactor) kernelSetupsLocked(tunnel *L2TPTunnel) []kernelSetupEvent {
	var setups []kernelSetupEvent
	socketFD := -1 // resolved lazily below

	for _, sess := range tunnel.sessions {
		if !sess.kernelSetupNeeded {
			continue
		}
		if socketFD < 0 {
			fd, err := r.listener.SocketFD()
			if err != nil {
				r.logger.Warn("l2tp: cannot get socket fd for kernel setup", "error", err.Error())
				// Do NOT clear kernelSetupNeeded: retry on next dispatch.
				continue
			}
			socketFD = fd
		}
		sess.kernelSetupNeeded = false
		setups = append(setups, kernelSetupEvent{
			localTID:                   tunnel.localTID,
			remoteTID:                  tunnel.remoteTID,
			peerAddr:                   tunnel.peerAddr,
			localSID:                   sess.localSID,
			remoteSID:                  sess.remoteSID,
			session:                    sess,
			socketFD:                   socketFD,
			lnsMode:                    sess.lnsMode,
			sequencing:                 sess.sequencingRequired,
			channel:                    sess.channel,
			beforeBridge:               sess.beforeBridge,
			relay:                      sess.relay,
			proxyInitialRecvLCPConfReq: sess.proxyInitialRecvLCPConfReq,
			proxyLastSentLCPConfReq:    sess.proxyLastSentLCPConfReq,
			proxyLastRecvLCPConfReq:    sess.proxyLastRecvLCPConfReq,
		})
	}
	return setups
}

// enqueueKernelEvents sends setup and teardown events to the kernel
// worker. Called after releasing tunnelsMu.
func (r *l2tpReactor) enqueueKernelEvents(setups []kernelSetupEvent, teardowns []kernelTeardownEvent) {
	if r.kernelWorker == nil {
		return
	}
	// Index rather than range-copy: kernelSetupEvent grew past 128 bytes
	// when it gained the proxy LCP slices, making a value copy per
	// iteration wasteful (gocritic rangeValCopy).
	for i := range setups {
		r.kernelWorker.Enqueue(setups[i])
	}
	for i := range teardowns {
		r.kernelWorker.Enqueue(teardowns[i])
	}
}

// handleKernelSuccess processes a successful kernel-side session setup
// reported by the kernel worker. Builds a ppp.StartSession from the
// event and writes it to the PPP driver's SessionsIn channel.
//
// When pppDriver is nil (no iface backend configured, test paths,
// non-Linux platforms), the success is logged and the fds remain owned
// by the kernel worker; the worker will close them on teardownAll.
func (r *l2tpReactor) handleKernelSuccess(ksucc kernelSetupSucceeded) {
	// spec-followup-l2tp-call A-4: a LAC-relayed session's PPP frames flow
	// through the kernel channel bridge (PPPoE <-> pppol2tp); no local PPP
	// unit is driven for it, so skip ppp.StartSession. The kernel worker owns
	// the bridged fds and releases them (unbridge + close) on teardown.
	if ksucc.fds.bridged {
		r.logger.Info("l2tp: LAC-bridged session established; frames relayed in kernel, no local PPP",
			reportFieldTunnelID, ksucc.localTID, reportFieldSessionID, ksucc.localSID)
		return
	}
	if r.pppDriver == nil {
		r.logger.Warn("l2tp: kernel session ready but no PPP driver wired; fds remain in worker",
			reportFieldTunnelID, ksucc.localTID, reportFieldSessionID, ksucc.localSID,
			reportFieldPPPUnit, ksucc.fds.unitNum)
		return
	}
	if r.kernelWorker == nil {
		return
	}

	// A delayed setup may arrive after CDN or tunnel removal. Only the
	// still-live session may claim the worker's descriptors.
	var peerAddr netip.AddrPort
	var policy reactorParams
	var construction *pppConstruction
	var handedFrames *ppp.FrameQueue
	r.tunnelsMu.Lock()
	tunnel := r.tunnelsByLocalID[ksucc.localTID]
	live := tunnel != nil
	if live {
		live = ksucc.session != nil
	}
	if live {
		live = tunnel.lookupSession(ksucc.localSID) == ksucc.session
	}
	if live {
		live = ksucc.session.pppConstruction == nil
	}
	if live {
		peerAddr = tunnel.peerAddr
		policy = r.params
	}
	r.tunnelsMu.Unlock()
	if !live {
		return
	}
	// Check the exact worker receipt before fallible creator/configuration
	// preflight. A stale success must neither consume files nor publish a
	// failure for the current subscriber using those numeric labels.
	transfer, current, err := r.kernelWorker.preparePPPTransfer(ksucc, r.kernelBackend)
	if !current {
		return
	}
	if err != nil {
		ppp.ReportAdmissionFailure(r.logger, fmt.Sprintf("tunnel %d session %d", ksucc.localTID, ksucc.localSID),
			ppp.AdmissionSessionFactory, err, map[string]any{
				reportFieldTunnelID: ksucc.localTID, reportFieldSessionID: ksucc.localSID, reportFieldPPPUnit: ksucc.fds.unitNum,
			})
		r.teardownCapturedSession(tunnel, ksucc.session, nil, cdnResultGeneralError, l2tpevents.TerminateCauseNASError)
		return
	}
	// Preflight ran outside tunnelsMu. Revalidate the admitted original
	// before giving its construction a completion receipt.
	r.tunnelsMu.Lock()
	live = r.tunnelsByLocalID[ksucc.localTID] == tunnel
	if live {
		live = tunnel.lookupSession(ksucc.localSID) == ksucc.session
	}
	if live {
		live = ksucc.session.pppConstruction == nil
	}
	if live {
		construction = newPPPConstruction()
		ksucc.session.pppConstruction = construction
		handedFrames = ksucc.session.pppFrames()
	}
	r.tunnelsMu.Unlock()
	if !live {
		return
	}
	cleanupErr := ErrSessionCleanupPending
	var unusedOwner ppp.SessionHandle
	defer func() { construction.finish(cleanupErr, unusedOwner) }()
	config, claimed := r.kernelWorker.takePPPConfig(ksucc, transfer)
	if !claimed {
		// Nothing left the worker. Do not consume a later valid receipt merely
		// because a stale success event reached this live original first.
		r.tunnelsMu.Lock()
		if ksucc.session.pppConstruction == construction {
			ksucc.session.pppConstruction = nil
		}
		r.tunnelsMu.Unlock()
		cleanupErr = nil
		return
	}
	frames, dataplane, err := r.newPPPSession(config)
	if err != nil {
		cleanupErr = pppkernel.SetupCleanupFailure(err)
		ppp.ReportAdmissionFailure(r.logger, fmt.Sprintf("tunnel %d session %d", ksucc.localTID, ksucc.localSID),
			ppp.AdmissionSessionFactory, err, map[string]any{
				reportFieldTunnelID: ksucc.localTID, reportFieldSessionID: ksucc.localSID, reportFieldPPPUnit: ksucc.fds.unitNum,
			})
		r.teardownCapturedSession(tunnel, ksucc.session, nil, cdnResultGeneralError, l2tpevents.TerminateCauseNASError)
		return
	}
	unusedOwner = dataplane

	birth := ksucc.session.Birth()
	subscriberID := ksucc.session.SubscriberID()
	if !ksucc.session.matchesPPPIdentity(birth, subscriberID) {
		ppp.ReportAdmissionFailure(r.logger, subscriberID, ppp.AdmissionOwnership, errPPPLogicalIdentity,
			map[string]any{reportFieldTunnelID: ksucc.localTID, reportFieldSessionID: ksucc.localSID, reportFieldPPPUnit: ksucc.fds.unitNum})
		cleanupErr = r.closeUntransferredPPPSession(dataplane)
		r.teardownCapturedSession(tunnel, ksucc.session, nil, cdnResultGeneralError, l2tpevents.TerminateCauseNASError)
		return
	}
	attempt, err := ppp.NewSessionAttempt(subscriberID, dataplane)
	if err != nil {
		ppp.ReportAdmissionFailure(r.logger, subscriberID, ppp.AdmissionOwnership, err,
			map[string]any{reportFieldTunnelID: ksucc.localTID, reportFieldSessionID: ksucc.localSID, reportFieldPPPUnit: ksucc.fds.unitNum})
		cleanupErr = r.closeUntransferredPPPSession(dataplane)
		r.teardownCapturedSession(tunnel, ksucc.session, nil, cdnResultGeneralError, l2tpevents.TerminateCauseNASError)
		return
	}

	// The session's DHCPv6-PD server reaches the prefix pool through this
	// binding: PPP is a leaf and imports no pool.
	prefixDelegation := BindPrefixDelegation(PrefixRequest{
		SubscriberID: subscriberID, TunnelID: ksucc.localTID, SessionID: ksucc.localSID,
	}, r.logger)
	start := ppp.StartSession{
		LCP:                 policy.LCP,
		TunnelID:            ksucc.localTID,
		SessionID:           ksucc.localSID,
		SubscriberID:        subscriberID,
		L2TPBirth:           birth,
		Attempt:             attempt,
		Frames:              frames,
		Dataplane:           dataplane,
		HandedFrames:        handedFrames,
		LNSMode:             ksucc.lnsMode,
		PeerAddr:            peerAddr,
		AuthMethod:          policy.AuthMethod,
		MaxMRU:              policy.MRU,
		AuthFallbackOrder:   policy.AuthAllow,
		AuthRequired:        policy.AuthRequired,
		AuthTimeout:         policy.AuthTimeout,
		ReauthInterval:      policy.ReauthInterval,
		DisableIPCP:         !policy.EnableIPCP,
		DisableIPv6CP:       !policy.EnableIPv6CP,
		PrefixDelegation:    prefixDelegation,
		IPTimeout:           policy.NCPTimeout,
		ProxyLCPInitialRecv: ksucc.proxyInitialRecvLCPConfReq,
		ProxyLCPLastSent:    ksucc.proxyLastSentLCPConfReq,
		ProxyLCPLastRecv:    ksucc.proxyLastRecvLCPConfReq,
		// RFC 2661 Section 4.4.5: the operator's LNS policy for proxy LCP.
		RenegotiateProxyLCP: policy.ProxyLCP == ProxyLCPRenegotiate,
		EchoInterval:        policy.CQMEchoInterval,
	}

	identity := dataplane.Identity()
	r.tunnelsMu.Lock()
	live = r.tunnelsByLocalID[ksucc.localTID] == tunnel
	if live {
		live = tunnel.lookupSession(ksucc.localSID) == ksucc.session
	}
	if live {
		live = ksucc.session.pppAttempt == (ppp.SessionAttempt{})
	}
	if live {
		ksucc.session.pppInterface = identity.InterfaceName
		ksucc.session.pppIfIndex = identity.NativeIndex
		ksucc.session.pppAttempt = attempt
	}
	r.tunnelsMu.Unlock()
	if !live {
		attempt.Cancel()
		cleanupErr = r.closeUntransferredPPPAttempt(attempt, dataplane)
		return
	}

	// This exact attempt is retained before transfer. A concurrent teardown
	// cancels it, so the Driver refuses a queued handoff before protocol I/O.
	select {
	case r.pppDriver.SessionsIn() <- start:
		cleanupErr = nil
		unusedOwner = nil
	case <-r.stop:
		attempt.Cancel()
		cleanupErr = r.closeUntransferredPPPAttempt(attempt, dataplane)
	}
}

// closeUntransferredPPPAttempt MUST run only before channel delivery, after
// canceling the exact attempt. Its actual Close result finishes this producer's
// handoff observation; a logged failure is never a deletion receipt.
func (r *l2tpReactor) closeUntransferredPPPAttempt(attempt ppp.SessionAttempt, owner ppp.SessionHandle) error {
	cleanupErr := r.closeUntransferredPPPSession(owner)
	if err := attempt.RecordUntransferredClose(owner, cleanupErr); err != nil {
		ppp.ReportCleanupFailure(owner.Identity(), ppp.CleanupSession, err)
		r.logger.Warn("l2tp: unused PPP handoff cleanup could not be recorded", "error", err,
			"code", ppp.CodeDoctorPPPCleanup, "fix", ppp.CleanupFailureFix)
		return errors.Join(cleanupErr, err)
	}
	return cleanupErr
}

// closeUntransferredPPPSession releases only a factory result still owned by
// this producer. Callers MUST NOT use it after the StartSession channel send.
// Its actual result MUST remain attached to the original construction/attempt.
func (r *l2tpReactor) closeUntransferredPPPSession(owner ppp.SessionHandle) error {
	if owner == nil {
		return nil
	}
	value := reflect.ValueOf(owner)
	// Only nil-capable kinds need the typed-nil check.
	//exhaustive:ignore
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		if value.IsNil() {
			return nil
		}
	}
	err := owner.Close()
	if err != nil {
		ppp.ReportCleanupFailure(owner.Identity(), ppp.CleanupSession, err)
		r.logger.Warn("l2tp: untransferred PPP session cleanup failed", "error", err,
			"code", ppp.CodeDoctorPPPCleanup, "fix", ppp.CleanupFailureFix)
	}
	return err
}

// handlePPPEvent reacts to a PPP lifecycle event. EventSessionDown and a
// refused new session emit a CDN so the L2TP-side state matches PPP. Refusing
// another admission for an active key preserves its existing transport.
// LCP events publish and withdraw the negotiated session values;
// EventSessionUp publishes the authenticated network lifetime, once;
// EventSessionParamsChanged updates the renegotiated session in place and
// publishes nothing.
//
// EXHAUSTIVENESS: every ppp.Event concrete type MUST appear in this
// switch. Adding a new event type (e.g., spec-6b's auth events) without
// updating this switch would silently fall through and hit the WARN
// below. The compile-time assertion in `var _ [...]` below freezes the
// set at the count the reactor knows about; bumping the count in a
// future spec forces the author to handle the new type here too.
func (r *l2tpReactor) handlePPPEvent(ev ppp.Event) {
	// spec-l2tp-9: EventEchoRTT carries LCP echo round-trip time
	// for CQM aggregation. Relay to EventBus.
	if echoRTT, ok := ev.(ppp.EventEchoRTT); ok {
		r.handleEchoRTT(echoRTT)
		return
	}
	if unsupported, ok := ev.(ppp.EventEchoUnsupported); ok {
		r.handleEchoUnsupported(unsupported)
		return
	}

	// spec-l2tp-7 Phase 6: EventSessionIPAssigned drives the route
	// observer. Handled before the teardown switch so it does not
	// accidentally reach the "unknown ppp.Event" fallback.
	if ipAssigned, ok := ev.(ppp.EventSessionIPAssigned); ok {
		r.handleSessionIPAssigned(ipAssigned)
		return
	}
	if ipReleased, ok := ev.(ppp.EventSessionIPReleased); ok {
		r.handleSessionIPReleased(ipReleased)
		return
	}

	var tid, sid uint16
	var reason string
	var cause l2tpevents.TerminateCause
	var control ppp.SessionControl
	var attempt ppp.SessionAttempt
	var birth subscriberid.L2TPBirth
	var subscriberID string
	var event string
	var framedRoutesRefused int
	switch e := ev.(type) {
	case ppp.EventSessionDown:
		event = l2tpevents.SessionDownEvent
		framedRoutesRefused = e.FramedRoutesRefused
		birth, subscriberID = e.Birth, e.SubscriberID
		tid, sid, reason, cause = e.TunnelID, e.SessionID, e.Reason, e.Cause
		control = e.Control
		attempt = control.Attempt()
	case ppp.EventSessionRejected:
		birth, subscriberID = e.Birth, e.SubscriberID
		// Refusal of a duplicate says nothing about the admitted session's
		// lifetime. A reused owner under another key still refuses a new call.
		if e.ExistingSession {
			return
		}
		// A refused new StartSession never ran a session goroutine. The NAS
		// supplied invalid ownership or setup: RFC 2866 Section 5.10 value 9.
		tid, sid, reason, cause = e.TunnelID, e.SessionID, e.Reason, l2tpevents.TerminateCauseNASError
		attempt = e.Attempt
		event = "session-rejected"
	case ppp.EventLCPDown:
		r.handleLCPDown(e)
		return
	case ppp.EventLCPUp:
		r.handleLCPUp(e)
		return
	case ppp.EventSessionUp:
		r.handleSessionUp(e)
		return
	case ppp.EventSessionParamsChanged:
		r.handleSessionParamsChanged(e)
		return
	}
	if tid == 0 && sid == 0 {
		r.logger.Warn("l2tp: unknown ppp.Event type ignored; handlePPPEvent needs an updated switch",
			"type", fmt.Sprintf("%T", ev))
		return
	}

	r.tunnelsMu.Lock()
	tunnel, ok := r.tunnelsByLocalID[tid]
	if !ok {
		r.tunnelsMu.Unlock()
		r.refusePPPEvent(event, tid, sid, "no tunnel holds this tunnel ID")
		return
	}
	sess := tunnel.lookupSession(sid)
	if sess == nil {
		r.tunnelsMu.Unlock()
		r.refusePPPEvent(event, tid, sid, "no session holds this session ID")
		return
	}
	if !sess.matchesPPPIdentity(birth, subscriberID) {
		r.tunnelsMu.Unlock()
		r.refusePPPEvent(event, tid, sid, "the session holding these IDs has another birth or subscriber ID")
		return
	}
	if attempt == (ppp.SessionAttempt{}) {
		r.tunnelsMu.Unlock()
		r.refusePPPEvent(event, tid, sid, "the event carries no PPP attempt")
		return
	}
	if sess.pppAttempt != attempt {
		r.tunnelsMu.Unlock()
		r.refusePPPEvent(event, tid, sid, "the session holding these IDs has another PPP attempt")
		return
	}
	if attempt.SubscriberID() != subscriberID {
		r.tunnelsMu.Unlock()
		r.refusePPPEvent(event, tid, sid, "the event's PPP attempt belongs to another subscriber ID")
		return
	}
	if control != (ppp.SessionControl{}) {
		bound, admitted := sess.pppAttempt.Control()
		if !admitted {
			r.tunnelsMu.Unlock()
			r.refusePPPEvent(event, tid, sid, "the session's PPP attempt was never admitted")
			return
		}
		if bound != control {
			r.tunnelsMu.Unlock()
			r.refusePPPEvent(event, tid, sid, "the session's admitted PPP control is another worker")
			return
		}
	}
	// removeSession carries the count onto the session's down, whose delivery
	// reports it (notifySessionDowns).
	sess.framedRoutesRefused = framedRoutesRefused
	now := r.params.Clock()
	outbound := tunnel.teardownSession(sess, cdnResultGeneralError, cause, now, r.logger)
	teardowns, downs := tunnel.drainPendingTeardowns()
	r.tunnelsMu.Unlock()

	// spec-l2tp-7 Phase 6: withdraw the subscriber route before the CDN
	// goes on the wire so it is withdrawn promptly even if the outbound
	// send blocks. spec-l2tp-8a: then publish (l2tp, session-down) so
	// the session's readers release what they hold.
	r.deliverSessionDowns(downs)

	r.logger.Info("l2tp: PPP requested session teardown; sending CDN",
		reportFieldTunnelID, tid, reportFieldSessionID, sid, "reason", reason)
	for _, req := range outbound {
		if err := r.listener.Send(req.to, req.bytes); err != nil {
			r.logger.Warn("l2tp: outbound send failed (PPP teardown CDN)",
				"to", req.to.String(), "error", err.Error())
		}
	}
	r.enqueueKernelEvents(nil, teardowns)
}

// pppSessionLocked selects only the worker originally admitted for this
// transport. A retired worker remains identifiable for terminal Down, but an
// invalid control or a reused wire ID never selects a session.
// Caller MUST hold tunnelsMu.
func (r *l2tpReactor) pppSessionLocked(event string, tid, sid uint16, control ppp.SessionControl, birth subscriberid.L2TPBirth, subscriberID string) (*L2TPTunnel, *L2TPSession) {
	if control == (ppp.SessionControl{}) {
		r.refusePPPEvent(event, tid, sid, "the event carries no PPP control")
		return nil, nil
	}
	tunnel := r.tunnelsByLocalID[tid]
	if tunnel == nil {
		r.refusePPPEvent(event, tid, sid, "no tunnel holds this tunnel ID")
		return nil, nil
	}
	sess := tunnel.lookupSession(sid)
	if sess == nil {
		r.refusePPPEvent(event, tid, sid, "no session holds this session ID")
		return nil, nil
	}
	if !sess.matchesPPPIdentity(birth, subscriberID) {
		r.refusePPPEvent(event, tid, sid, "the session holding these IDs has another birth or subscriber ID")
		return nil, nil
	}
	if control.SubscriberID() != subscriberID {
		r.refusePPPEvent(event, tid, sid, "the event's PPP control belongs to another subscriber ID")
		return nil, nil
	}
	if sess.pppAttempt != control.Attempt() {
		r.refusePPPEvent(event, tid, sid, "the session holding these IDs has another PPP attempt")
		return nil, nil
	}
	bound, admitted := sess.pppAttempt.Control()
	if !admitted {
		r.refusePPPEvent(event, tid, sid, "the session's PPP attempt was never admitted")
		return nil, nil
	}
	if bound != control {
		r.refusePPPEvent(event, tid, sid, "the session's admitted PPP control is another worker")
		return nil, nil
	}
	return tunnel, sess
}

// refusePPPEvent records one PPP event dropped because no session holds its
// wire IDs, or because the session holding them is not the one the event was
// made for: a late event of an ended session whose IDs a replacement drew
// again. That is expected protocol churn, never an operator problem, so the
// line is debug. It is the only log line a refused PPP event produces.
// It touches only the logger, so the caller MAY hold tunnelsMu.
func (r *l2tpReactor) refusePPPEvent(event string, tid, sid uint16, why string) {
	r.logger.Debug("l2tp: PPP event refused; it was not made for the session holding these IDs",
		"event", event, reportFieldTunnelID, tid, reportFieldSessionID, sid, "why", why)
}

// handleLCPUp retains the actual peer receive MRU and selected method from the
// driver, and clears the withdrawn-network mark handleLCPDown set. Normal and
// accepted proxy negotiation use the same event contract.
func (r *l2tpReactor) handleLCPUp(ev ppp.EventLCPUp) {
	r.tunnelsMu.Lock()
	defer r.tunnelsMu.Unlock()
	_, sess := r.pppSessionLocked("lcp-up", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		return
	}
	// An opened LCP can request an address again, so the session's removal
	// owes its subscriber session-down again. This runs for every EventLCPUp
	// of the admission, an inactive control included: a mark left standing
	// would drop the down the address pool releases on.
	sess.networkWithdrawn = false
	if !ev.Control.Active() {
		return
	}
	sess.negotiatedMRU = ev.NegotiatedMRU
	sess.negotiatedAuthMethod = ev.NegotiatedAuthMethod
	// The outcome is decided once per session, before LCP first opens, and
	// every later reopen reports the same value; an Unknown recorded outcome
	// is therefore what marks the first open, which the metric counts.
	firstOpen := sess.proxyLCPOutcome == ppp.ProxyLCPOutcomeUnknown
	sess.proxyLCPOutcome = ev.ProxyLCP
	if !firstOpen {
		return
	}
	// refuse-by-default: guards countSessionLCPOpened -- an event with no outcome is no session-establishment fact to count
	if ev.ProxyLCP == ppp.ProxyLCPOutcomeUnknown {
		r.logger.Warn("l2tp: LCP opened with no proxy LCP outcome; not counted",
			reportFieldTunnelID, ev.TunnelID, reportFieldSessionID, ev.SessionID)
		return
	}
	countSessionLCPOpened(ev.ProxyLCP)
}

// handleLCPDown clears negotiated values and withdraws any network lifetime
// while keeping the L2TP transport available for the resumed LCP exchange.
// The withdrawal and its (l2tp, session-down) are delivered in the turn of the
// tunnel's order ticket taken under tunnelsMu; the deferred Acknowledge runs
// after that delivery returned. That session-down is the one subscriber
// session-down of the ended network lifetime: the session is marked
// networkWithdrawn until handleLCPUp, so its removal publishes no second.
func (r *l2tpReactor) handleLCPDown(ev ppp.EventLCPDown) {
	defer ev.Acknowledge()
	r.tunnelsMu.Lock()
	tunnel, sess := r.pppSessionLocked("lcp-down", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	sess.negotiatedMRU = 0
	sess.negotiatedAuthMethod = ppp.AuthMethodNone
	sess.interfaceMTU = 0
	if !ev.NetworkPhase {
		r.tunnelsMu.Unlock()
		return
	}
	username := sess.username
	birth := sess.Birth()
	subscriberID := sess.SubscriberID()
	sess.assignedAddr = netip.Addr{}
	sess.username = ""
	cancelSessionTimeouts(sess)
	if r.eventBus == nil {
		ClearSessionMetadata(subscriberID)
		r.tunnelsMu.Unlock()
		return
	}
	// Marked under the same lock that takes the ticket: a removal on another
	// goroutine takes a later ticket and already reads the mark, so its down
	// follows this one and the bridge does not publish the lifetime's end twice.
	sess.networkWithdrawn = true
	ticket := tunnel.issueNoticeTicket()
	r.tunnelsMu.Unlock()

	ticket.deliver(func() {
		r.notifyNetworkLifetimeDown(birth, subscriberID, ev.TunnelID, ev.SessionID, username, ev.NetworkLifetime, ev.TerminalCounters)
	})
	r.tunnelsMu.Lock()
	_, current := r.pppSessionLocked("lcp-down", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if current == sess {
		ClearSessionMetadata(subscriberID)
	}
	r.tunnelsMu.Unlock()
}

// notifyNetworkLifetimeDown publishes the (l2tp, session-down) that ends the
// network lifetime, including routes through the subscriber bridge. Runs
// inside handleLCPDown's ticket turn.
func (r *l2tpReactor) notifyNetworkLifetimeDown(birth subscriberid.L2TPBirth, subscriberID string, tid, sid uint16, username string, network l2tpevents.NetworkLifetime, terminal l2tpevents.TrafficSample) {
	if _, err := l2tpevents.SessionDown.Emit(r.eventBus, &l2tpevents.SessionDownPayload{
		Birth: birth, SubscriberID: subscriberID, Generation: r.params.Generation,
		TunnelID: tid, SessionID: sid, Username: username,
		NetworkLifetime: network, TerminalCounters: terminal,
		Cause: l2tpevents.TerminateCauseUserRequest,
	}); err != nil {
		r.logger.Warn("l2tp: network lifetime withdrawal failed", "error", err)
	}
}

// handleSessionIPAssigned records the NCP-negotiated peer IP on the
// session struct and publishes (l2tp, session-ip-assigned), which reaches the
// route reader through the subscriber bridge, within the tunnel's order ticket
// it took under tunnelsMu, so a teardown that follows on another goroutine
// is delivered after them. Called from handlePPPEvent for every
// EventSessionIPAssigned (once per family per session in dual-stack flows).
// The consumer MUST acknowledge after synchronous publication completes, before
// PPP can enable forwarding: the deferred Acknowledge runs after the
// delivery returned.
func (r *l2tpReactor) handleSessionIPAssigned(ev ppp.EventSessionIPAssigned) {
	defer ev.Acknowledge()

	if ev.Peer.IsValid() && !ev.Peer.Is4() || !ev.Peer.IsValid() && ev.InterfaceID == [8]byte{} {
		r.logger.Warn("l2tp: invalid IP-assigned event", "address", ev.Peer, "session", ev.SessionID)
		return
	}
	r.tunnelsMu.Lock()
	tunnel, sess := r.pppSessionLocked("ip-assigned", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	// Accounting captures its original raw baseline inside this publication,
	// before the assignment ACK enables forwarding. SessionUp follows later.
	// The second address family MUST retain the same network lifetime.
	if sess.timeoutLifetime == nil {
		receipt, err := ev.Control.CaptureNetworkCounters(ev.NetworkLifetime)
		if err != nil {
			r.tunnelsMu.Unlock()
			ev.Cancel() // The ready assignment ACK MUST NOT enable forwarding.
			// The producer prepares this receipt before publication and retains
			// it through cancellation. Absence here is a Ze defect, not an
			// unavailable native measurement or an ordinary retired session.
			const problem = "L2TP refused a subscriber address assignment"
			const why = "Ze could not retain this network's original counters, so forwarding remains disabled"
			const fix = "ze show doctor"
			refusal := opererr.Wrap(err, problem, why, fix)
			r.logger.Warn(refusal.Error(), "code", diagnostic.CodeDoctorInternalDefect,
				"fix", fix, "error", err, reportFieldTunnelID, ev.TunnelID, reportFieldSessionID, ev.SessionID)
			report.RaiseWarningFix(SubsystemName, diagnostic.CodeDoctorInternalDefect,
				sessionAssignmentReportSubject, problem+": "+why, fix,
				map[string]any{reportFieldTunnelID: ev.TunnelID, reportFieldSessionID: ev.SessionID,
					reportFieldSubscriberID: ev.SubscriberID, reportFieldCause: err.Error()})
			return
		}
		sess.timeoutLifetime = &sessionTimeoutLifetime{network: ev.NetworkLifetime, counters: receipt}
	}
	var addr netip.Addr
	if ev.Peer.Is4() {
		addr = ev.Peer
		sess.assignedAddr = ev.Peer
	}
	if ev.Username != "" {
		sess.username = ev.Username
	}
	username := sess.username
	pppIface := sess.pppInterface
	birth := sess.Birth()
	subscriberID := sess.SubscriberID()
	if r.eventBus == nil {
		r.tunnelsMu.Unlock()
		r.logIPAssigned(ev, username, addr)
		return
	}
	var framedRoutes []FramedRoute
	if meta := LoadSessionMetadata(subscriberID); meta != nil {
		// This notification owns its immutable value beyond the actor lock.
		framedRoutes = slices.Clone(meta.FramedRoutes)
	}
	callingNumber := sess.callingNumber
	// The ticket is the last step under tunnelsMu and its delivery the first
	// after it, so nothing that can panic runs between the two.
	ticket := tunnel.issueNoticeTicket()
	r.tunnelsMu.Unlock()

	ticket.deliver(func() {
		r.logIPAssigned(ev, username, addr)
		peerAddr := ""
		if addr.IsValid() {
			peerAddr = addr.String()
		}
		if _, err := l2tpevents.SessionIPAssigned.Emit(r.eventBus, &l2tpevents.SessionIPAssignedPayload{
			NetworkLifetime:  ev.NetworkLifetime,
			BaselineCounters: ev.BaselineCounters,
			Birth:            birth,
			SubscriberID:     subscriberID,
			FramedRoutes:     framedRoutes,
			Generation:       r.params.Generation,
			TunnelID:         ev.TunnelID,
			SessionID:        ev.SessionID,
			Username:         username,
			PeerAddr:         peerAddr,
			CallingStationID: callingNumber,
			PppInterface:     pppIface,
			InterfaceID:      ev.InterfaceID,
			DNSPrimary:       ev.DNSPrimary,
			DNSSecondary:     ev.DNSSecondary,
		}); err != nil {
			r.logger.Warn("l2tp: session-ip-assigned emit failed", "error", err)
		}
	})
}

// handleSessionIPReleased removes one family from the L2TP session and
// publishes (l2tp, session-ip-released) in the tunnel's order ticket, as
// handleSessionIPAssigned publishes the install, so a teardown that follows
// is delivered after it. An IPv4 release clears assignedAddr, which `show l2tp
// sessions` prints; the next IPv4 assignment sets it again. The subscriber
// bridge carries the release to the registry and the route observer, and
// RADIUS accounting stops reporting the released IPv4 address.
func (r *l2tpReactor) handleSessionIPReleased(ev ppp.EventSessionIPReleased) {
	family := ev.Family.NoticeFamily()
	r.tunnelsMu.Lock()
	tunnel, sess := r.pppSessionLocked("ip-released", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	if family == l2tpevents.AddressFamilyIPv4 {
		sess.assignedAddr = netip.Addr{}
	}
	birth := sess.Birth()
	subscriberID := sess.SubscriberID()
	if r.eventBus == nil {
		r.tunnelsMu.Unlock()
		return
	}
	// The ticket is the last step under tunnelsMu and its delivery the first
	// after it, so nothing that can panic runs between the two.
	ticket := tunnel.issueNoticeTicket()
	r.tunnelsMu.Unlock()

	ticket.deliver(func() {
		r.logger.Info("l2tp: session family released",
			reportFieldTunnelID, ev.TunnelID, reportFieldSessionID, ev.SessionID, "family", family.String())
		if _, err := l2tpevents.SessionIPReleased.Emit(r.eventBus, &l2tpevents.SessionIPReleasedPayload{
			Birth:           birth,
			SubscriberID:    subscriberID,
			NetworkLifetime: ev.NetworkLifetime,
			Generation:      r.params.Generation,
			TunnelID:        ev.TunnelID,
			SessionID:       ev.SessionID,
			Family:          family,
		}); err != nil {
			r.logger.Warn("l2tp: session-ip-released emit failed", "code", diagnostic.CodeDoctorInternalDefect,
				"fix", "ze show doctor", "error", err)
		}
	})
}

// logIPAssigned records the IPv4 address IPCP assigned a session. An event
// that carries only an IPv6 interface identifier logs nothing.
func (r *l2tpReactor) logIPAssigned(ev ppp.EventSessionIPAssigned, username string, addr netip.Addr) {
	if !addr.IsValid() {
		return
	}
	r.logger.Info("l2tp: session IP assigned",
		reportFieldTunnelID, ev.TunnelID,
		reportFieldSessionID, ev.SessionID,
		"username", username,
		"address", addr.String())
}

// handleSessionUp emits the (l2tp, session-up) EventBus event when a
// PPP session completes LCP, auth, and all NCPs. The shaper plugin
// subscribes to this event to apply TC rules on the pppN interface. The event
// is published in the turn of the tunnel's order ticket taken under
// tunnelsMu, so a teardown that follows on another goroutine is delivered
// after it. The RADIUS timeouts start after the publication returned.
func (r *l2tpReactor) handleSessionUp(ev ppp.EventSessionUp) {
	r.tunnelsMu.Lock()
	tunnel, sess := r.pppSessionLocked("session-up", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	sess.interfaceMTU = ev.MTU
	ifaceName := sess.pppInterface
	ifIndex := sess.pppIfIndex
	username := sess.username
	birth := sess.Birth()
	subscriberID := sess.SubscriberID()
	if ifaceName == "" {
		r.tunnelsMu.Unlock()
		return
	}
	if r.eventBus == nil {
		r.tunnelsMu.Unlock()
		r.logSessionUp(ev, ifaceName)
		return
	}
	if sess.timeoutLifetime == nil {
		sess.timeoutLifetime = &sessionTimeoutLifetime{}
	}
	lifetime := sess.timeoutLifetime
	// The ticket is the last step under tunnelsMu and its delivery the first
	// after it, so nothing that can panic runs between the two.
	ticket := tunnel.issueNoticeTicket()
	r.tunnelsMu.Unlock()

	ticket.deliver(func() {
		r.logSessionUp(ev, ifaceName)
		if _, err := l2tpevents.SessionUp.Emit(r.eventBus, &l2tpevents.SessionUpPayload{
			Birth:        birth,
			SubscriberID: subscriberID,
			Generation:   r.params.Generation,
			TunnelID:     ev.TunnelID,
			SessionID:    ev.SessionID,
			Interface:    ifaceName,
			IfIndex:      ifIndex,
		}); err != nil {
			r.logger.Warn("l2tp: session-up emit failed", "error", err)
		}
		// PPP starts its echo ticker right after it published session-up.
		r.observer.startEchoes(r.params.Generation, birth, username)
	})

	// RFC 2865 Section 5.27/5.28: start RADIUS-driven timeouts.
	r.startSessionTimeouts(tunnel, sess, lifetime)
}

// handleSessionParamsChanged records the pppN MTU an established session's
// LCP renegotiation left in place. The session is the one handleSessionUp
// published, with its identity, addresses, network lifetime and RADIUS timers
// kept: PPP applied the renegotiated MTU and MRU to pppN itself and published
// each reopened family's release and assignment, so this path takes no order
// ticket, publishes nothing and leaves the timers running toward the deadline
// counted from the first activation (RFC 2865 Section 5.27).
func (r *l2tpReactor) handleSessionParamsChanged(ev ppp.EventSessionParamsChanged) {
	r.tunnelsMu.Lock()
	_, sess := r.pppSessionLocked("session-params-changed", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	sess.interfaceMTU = ev.MTU
	ifaceName := sess.pppInterface
	username := sess.username
	r.tunnelsMu.Unlock()
	// PPP starts its echo ticker again right after it published this event.
	r.observer.startEchoes(r.params.Generation, ev.Birth, username)
	r.logger.Info("l2tp: PPP session renegotiated",
		reportFieldTunnelID, ev.TunnelID,
		reportFieldSessionID, ev.SessionID,
		"interface", ifaceName,
		"mtu", ev.MTU)
}

// logSessionUp records that a session's PPP reached session-up.
func (r *l2tpReactor) logSessionUp(ev ppp.EventSessionUp, ifaceName string) {
	r.logger.Info("l2tp: PPP session up",
		reportFieldTunnelID, ev.TunnelID,
		reportFieldSessionID, ev.SessionID,
		"interface", ifaceName,
		"mtu", ev.MTU)
}

// handleEchoRTT relays a PPP echo round-trip measurement to the
// EventBus for CQM aggregation (spec-l2tp-9-observer AC-3).
func (r *l2tpReactor) handleEchoRTT(ev ppp.EventEchoRTT) {
	if r.eventBus == nil {
		return
	}
	r.tunnelsMu.Lock()
	_, sess := r.pppSessionLocked("echo-rtt", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	username := sess.username
	r.tunnelsMu.Unlock()
	if _, err := l2tpevents.EchoRTT.Emit(r.eventBus, &l2tpevents.EchoRTTPayload{
		Birth:        ev.Birth,
		SubscriberID: ev.SubscriberID,
		Generation:   r.params.Generation,
		TunnelID:     ev.TunnelID,
		SessionID:    ev.SessionID,
		RTT:          ev.RTT,
		Username:     username,
	}); err != nil {
		r.logger.Warn("l2tp: echo-rtt emit failed", "error", err)
	}
}

// handleEchoUnsupported tells the CQM observer that PPP sends this peer no
// echo, so the answers that never come are no loss.
func (r *l2tpReactor) handleEchoUnsupported(ev ppp.EventEchoUnsupported) {
	r.tunnelsMu.Lock()
	_, sess := r.pppSessionLocked("echo-unsupported", ev.TunnelID, ev.SessionID, ev.Control, ev.Birth, ev.SubscriberID)
	if sess == nil {
		r.tunnelsMu.Unlock()
		return
	}
	if !ev.Control.Active() {
		r.tunnelsMu.Unlock()
		return
	}
	username := sess.username
	r.tunnelsMu.Unlock()
	r.observer.refuseEchoes(r.params.Generation, ev.Birth, username)
}

// handleKernelError processes a setup failure reported by the kernel
// worker. Grabs tunnelsMu, looks up the session, and sends a CDN to
// the peer if the session still exists.
func (r *l2tpReactor) handleKernelError(kerr kernelSetupFailed) {
	r.tunnelsMu.Lock()
	tunnel, ok := r.tunnelsByLocalID[kerr.localTID]
	if !ok {
		r.tunnelsMu.Unlock()
		return
	}
	sess := tunnel.lookupSession(kerr.localSID)
	if sess == nil {
		// Session was already removed (CDN arrived from peer concurrently).
		r.tunnelsMu.Unlock()
		return
	}
	// A delayed setup refusal belongs only to its exact accepted relay.
	if kerr.session != sess {
		r.tunnelsMu.Unlock()
		return
	}
	if sess.relay != kerr.relay {
		r.tunnelsMu.Unlock()
		return
	}
	now := r.params.Clock()
	// RFC 2866 Section 5.10 value 9, NAS Error: "NAS detected some error
	// (other than on the port) which required ending the session." Kernel
	// setup failed inside ze, before PPP ran and before any address was
	// assigned, so no subscriber holds state for this session and every
	// subscriber of the event will find none. It is emitted anyway because
	// the session did end, and a removal that tells nobody is the defect
	// this path is drained to prevent.
	outbound := tunnel.teardownSession(sess, cdnResultGeneralError,
		l2tpevents.TerminateCauseNASError, now, r.logger)
	teardowns, downs := tunnel.drainPendingTeardowns()
	r.tunnelsMu.Unlock()

	r.deliverSessionDowns(downs)
	for _, req := range outbound {
		if err := r.listener.Send(req.to, req.bytes); err != nil {
			r.logger.Warn("l2tp: outbound send failed (kernel error CDN)",
				"to", req.to.String(), "error", err.Error())
		}
	}
	r.enqueueKernelEvents(nil, teardowns)
}

// setKernelWorker configures the kernel worker for this reactor.
// Called by the subsystem after creating the worker. MUST be called
// before Start(); the goroutine creation barrier in Start synchronizes
// the writes here with reads in r.run().
//
// Calling setKernelWorker more than once is a programmer error -- the
// reactor goroutine could observe a torn read of the channel triple.
// Panics on second call, even when arguments are nil.
//
// successCh may be nil for tests that exercise the failure path only.
func (r *l2tpReactor) setKernelWorker(w *kernelWorker, errCh <-chan kernelSetupFailed, successCh <-chan kernelSetupSucceeded) {
	if r.kernelWorkerSet {
		panic("BUG: SetKernelWorker called twice on the same reactor")
	}
	r.kernelWorkerSet = true
	r.kernelWorker = w
	r.kernelErrCh = errCh
	r.kernelSuccessCh = successCh

	// Wire the worker's per-tunnel sockets back into THIS reactor's listener.
	// Once a kernel tunnel exists, its connected socket outranks the listener for
	// every datagram from that peer, so without this the reactor stops seeing the
	// peer's control messages entirely (UDPListener.adoptTunnelSocket documents
	// the kernel demux rule). Wired here, where the worker and the listener are
	// both in scope, rather than in the subsystem, which holds neither.
	if w != nil && r.listener != nil {
		w.setSocketHooks(r.listener.adoptTunnelSocket, r.listener.releaseTunnelSocket)
	}
}

// setPPPDriver wires the reactor's success-event dispatch to a PPP
// driver. The reactor sends ppp.StartSession on the driver's
// SessionsIn() channel after every kernelSetupSucceeded event, and
// reads ppp.Event values from EventsOut() to react to peer-side
// teardown signals.
//
// MUST be called before Start(); the goroutine creation barrier in
// Start synchronizes the writes here with reads in r.run(). If never
// called, the reactor falls back to logging success events without
// dispatching, which is acceptable on non-Linux or when the iface
// backend is unavailable.
func (r *l2tpReactor) setPPPDriver(d pppDriverIface) {
	r.pppDriver = d
	if d != nil {
		r.pppEventsOut = d.EventsOut()
	}
}
