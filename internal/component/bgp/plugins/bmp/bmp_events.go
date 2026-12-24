// RFC: standards/rfc/short/rfc7854.md
// Design: docs/architecture/core-design.md -- BMP plugin lifecycle
//
// Overview: bmp.go -- plugin lifecycle, config, receiver, sender set
// Related: sender.go -- the per-collector session these events are written to
//
// Turning reactor events into BMP messages: the OnStructuredEvent delivery loop
// and everything downstream of it (Peer Up/Down, Route Monitoring, Route
// Mirroring), plus the per-peer state a collector that connects later has to be
// told about.

package bmp

import (
	"errors"
	"hash/fnv"
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// --- Sender event handling ---

// handleStructuredEvent processes a reactor event and forwards it to all sender sessions.
func (bp *bmpPlugin) handleStructuredEvent(se *rpc.StructuredEvent) {
	bp.eventMu.Lock()
	defer bp.eventMu.Unlock()

	// cause is the Peer Down this event owes a collector, and only the down arm
	// below can build it: RFC 7854 Section 4.9 makes the Data field the
	// NOTIFICATION PDU that ended the session, and the same teardown drops that
	// PDU from the cache. The down arm of the sender switch is its only reader,
	// so the zero value this declaration holds for every other event is never
	// looked at.
	var cause peerDownCause

	// Maintain internal state regardless of whether senders are connected.
	// Peers may establish before any collector connects (AC-3).
	// Only OPEN, NOTIFICATION and state events update the pre-sender cache.
	//exhaustive:ignore
	switch se.EventType {
	case rpc.EventKindOpen:
		bp.cacheOpenPDU(se)
	case rpc.EventKindNotification:
		bp.cacheNotificationPDU(se)
	case rpc.EventKindState:
		switch se.State {
		case rpc.SessionStateUp:
			// Recorded even when no collector is connected: a collector that
			// connects later still has to be told this peer is up.
			bp.recordPeerUp(se)
		case rpc.SessionStateDown:
			cause = bp.clearPeerState(se)
		case rpc.SessionStateUnspecified, rpc.SessionStateCount:
			// These states do not change the peer cache.
		default:
			// The plugin state set is open; unknown states leave the cache unchanged.
		}
	}

	// ONE snapshot of the sender set and the three config leaves that decide what
	// this event produces, taken together under a single read lock.
	//
	// Together, not one atomic each: an event must be processed under one
	// configuration. Reading route-monitoring-policy from the config that was
	// live a microsecond ago and route-mirroring from the one that replaced it
	// would emit a message set matching neither -- Route Monitoring filtered by
	// the old policy alongside Route Mirroring enabled by the new one. Folding
	// them into the lock the sender set already needs also makes the config
	// snapshot coherent with the sessions it will be written to, and costs
	// nothing: it is the same critical section.
	//
	// statistics-timeout joins them because it decides what is MEASURED rather
	// than what is emitted: the duplicate detector that feeds RFC 7854 Section
	// 4.8 Stat Type 13 has to run for a received UPDATE the policy does not
	// stream (handleSenderUpdate).
	bp.mu.RLock()
	senders := bp.senders
	mirroring := bp.routeMirroring
	policy := bp.routeMonitorPolicy
	prePolicyOut := bp.adjRIBOutPrePolicy
	statistics := bp.statisticsInterval > 0
	bp.mu.RUnlock()

	// Zero configured collectors owe no Adj-RIB replay snapshot (AC-3 covers
	// configured collectors that are temporarily disconnected, where
	// len(senders) > 0). Still forget any prior dedup memo for this stream so a
	// collector removed and re-added later does not suppress a return to an
	// earlier body.
	if len(senders) == 0 {
		bp.forgetSkippedBody(se)
		return
	}

	switch se.EventType {
	case rpc.EventKindState:
		bp.handleSenderState(se, senders, cause)
	case rpc.EventKindOpen:
		if mirroring {
			bp.handleSenderMirror(se, senders)
		}
	case rpc.EventKindUpdate:
		// Maintain both directions whenever at least one collector is configured,
		// because live reload can widen route-monitoring-policy (e.g. pre-policy
		// to all) and bounceMonitoredPeers replays the newly selected direction
		// without reconnecting the BGP peer.
		if err := bp.cacheAdjUpdate(se); err != nil {
			bp.replayFailure(se, err, senders)
			return
		}
		bp.handleSenderUpdate(se, senders, policyStreams(policy, se.Direction), statistics)
		if mirroring {
			bp.handleSenderMirror(se, senders)
		}
	case rpc.EventKindUpdatePrePolicyOut:
		if !prePolicyOut {
			bp.forgetSkippedBody(se)
			return
		}
		if err := bp.cacheAdjUpdate(se); err != nil {
			bp.replayFailure(se, err, senders)
			return
		}
		bp.handleSenderPrePolicyOut(se, senders)
	case rpc.EventKindNotification, rpc.EventKindKeepalive, rpc.EventKindRefresh:
		if mirroring {
			bp.handleSenderMirror(se, senders)
		}
	case rpc.EventKindUnspecified, rpc.EventKindEOR, rpc.EventKindBoRR,
		rpc.EventKindEoRR, rpc.EventKindSent, rpc.EventKindNegotiated,
		rpc.EventKindUpdateFiltered, rpc.EventKindCount:
		// These events have no collector message.
	default:
		// The plugin event set is open; unknown events have no collector message.
	}
}

// bgpPDU builds a complete BGP message from a message body: the 16-byte
// marker, the 2-byte length, the 1-byte type, then the body (RFC 4271 Section
// 4.1). A StructuredEvent carries the body alone, and BMP asks for whole PDUs
// inside a Peer Up (RFC 7854 Section 4.10) and inside a Peer Down (Section
// 4.9), so both cache paths below build one here.
func bgpPDU(msgType msgtype.MessageType, body []byte) []byte {
	pduLen := message.HeaderLen + len(body)
	pdu := make([]byte, pduLen)
	copy(pdu, message.Marker[:])
	pdu[message.MarkerLen] = byte(pduLen >> 8)     //nolint:gosec // pduLen bounded by maxBMPMsgSize
	pdu[message.MarkerLen+1] = byte(pduLen & 0xFF) //nolint:gosec // pduLen bounded by maxBMPMsgSize
	pdu[message.MarkerLen+2] = byte(msgType)
	copy(pdu[message.HeaderLen:], body)
	return pdu
}

// cacheOpenPDU caches a real BGP OPEN PDU from an OPEN message event.
// RawMessage.RawBytes is the OPEN body (no 19-byte BGP header); we synthesize
// the full BGP OPEN PDU (marker + length + type + body) for Peer Up.
// Non-UPDATE RawBytes are independently allocated copies (reactor_notify.go),
// safe to hold beyond the event handler.
func (bp *bmpPlugin) cacheOpenPDU(se *rpc.StructuredEvent) {
	rawBytes, msgType := rawUpdateBytes(se)
	if rawBytes == nil || msgType != msgtype.TypeOPEN {
		return
	}

	// RFC 7854 S4.10: Peer Up includes complete BGP OPEN messages.
	pdu := bgpPDU(msgtype.TypeOPEN, rawBytes)

	bp.mu.Lock()
	pair, ok := bp.openCache[se.PeerAddress]
	if !ok {
		pair = &openPair{}
		bp.openCache[se.PeerAddress] = pair
	}
	if se.Direction == rpc.DirectionSent {
		pair.sent = pdu
	} else {
		pair.received = pdu
	}
	bp.mu.Unlock()
}

// cacheNotificationPDU caches the BGP NOTIFICATION PDU a peer exchanged, with
// the direction it traveled in, so the peer-down event that follows can carry
// it as the Data of its Peer Down.
//
// RFC 7854 Section 4.9: "Reason 1: The local system closed the session.
// Following the Reason is a BGP PDU containing a BGP NOTIFICATION message that
// would have been sent to the peer." A BGP PDU is the whole message, so the
// 19-byte header StructuredEvent does not carry is synthesized here, exactly as
// cacheOpenPDU does for the OPEN.
//
// The last NOTIFICATION wins. RFC 4271 Section 6 closes the connection as soon
// as one is sent or received, so a second one only exists when the two crossed
// on the wire, and the later event is the one that describes this teardown.
func (bp *bmpPlugin) cacheNotificationPDU(se *rpc.StructuredEvent) {
	rawBytes, msgType := rawUpdateBytes(se)
	if rawBytes == nil || msgType != msgtype.TypeNOTIFICATION {
		return
	}

	notify := &notifyPDU{
		pdu:  bgpPDU(msgtype.TypeNOTIFICATION, rawBytes),
		sent: se.Direction == rpc.DirectionSent,
	}

	bp.mu.Lock()
	if bp.notifyCache == nil {
		bp.notifyCache = make(map[string]*notifyPDU)
	}
	bp.notifyCache[se.PeerAddress] = notify
	bp.mu.Unlock()
}

// peerDownCause is the RFC 7854 Section 4.9 Reason and the Data that reason
// obliges, for one peer that has left Established.
//
// reported is the guard on the whole message: it is true only when a Peer Up
// was recorded for the peer, and a peer never reported up is owed no Peer Down
// (RFC 7854 Section 3.3). Its false zero value is the answer for every peer
// clearPeerState finds no Peer Up for, so the guard is a named field rather
// than a reason byte that happens to stay zero.
type peerDownCause struct {
	peer     PeerHeader
	reason   uint8
	data     []byte
	reported bool
}

// fsmEventData is the Data of a reason 2 Peer Down: the FSM event that closed
// the session, as two octets in network order.
//
// RFC 7854 Section 4.9: "Reason 2: The local system closed the session.  No
// notification message was sent.  Following the reason code is a 2-byte field
// containing the code corresponding to the Finite State Machine (FSM) Event
// that caused the system to close the session (see Section 8.1 of [RFC4271]).
// Two bytes both set to 0 are used to indicate that no relevant Event code is
// defined."
//
// The event is the one the reactor observed on the closing transition
// (rpc.StructuredEvent FSMEvent), so zero arrives only where no event applies.
func fsmEventData(event uint16) []byte {
	return []byte{byte(event >> 8), byte(event)}
}

// clearPeerState drops everything the plugin holds for a peer that has left
// Established, and answers with the Peer Down that event owes the collectors.
// The answer is marked reported only when a Peer Up was recorded for the peer;
// otherwise the collectors were never told the peer was up and are owed nothing.
//
// One function for the two jobs because they read one piece of state: the Data
// of a reason 1 or reason 3 Peer Down is the NOTIFICATION PDU, and this
// teardown is what removes it. Splitting them would leave the cache entry alive
// for a peer with no collector attached, or make the Peer Down read a cache the
// teardown had already emptied.
func (bp *bmpPlugin) clearPeerState(se *rpc.StructuredEvent) peerDownCause {
	bp.mu.Lock()
	notify := bp.notifyCache[se.PeerAddress]
	// The Peer Down names the peer its Peer Up reported, never the teardown
	// event: that event can arrive after the reactor has cleared the
	// negotiated identity. With no Peer Up there is no Peer Down to write
	// (cause.reported), so no header is built.
	var peer PeerHeader
	st := bp.peerUps[se.PeerAddress]
	if st != nil {
		peer = st.peer
		peer.TimestampSec, peer.TimestampUsec = 0, 0
	}
	delete(bp.openCache, se.PeerAddress)
	delete(bp.notifyCache, se.PeerAddress)
	delete(bp.dedupState, se.PeerAddress)
	delete(bp.dedupCount, se.PeerAddress)
	delete(bp.unreportedPeers, se.PeerAddress)
	bp.clearSnapshotAbortedForPeerLocked(se.PeerAddress)
	bp.forgetAdjRoutes(st)
	delete(bp.peerUps, se.PeerAddress)
	bp.mu.Unlock()

	cause := peerDownFor(notify, se.Reason, se.FSMEvent)
	cause.peer = peer
	cause.reported = st != nil
	return cause
}

// peerDownFor chooses the RFC 7854 Section 4.9 Reason, and the Data that reason
// makes mandatory, from what ze OBSERVED on the session.
//
// The NOTIFICATION decides, because the RFC ties the two together. Section 4.9
// reason 1 is "The local system closed the session.  Following the Reason is a
// BGP PDU containing a BGP NOTIFICATION message that would have been sent to
// the peer", and reason 3 is the same sentence for one "as received from the
// peer". A reason ze cannot supply the Data for is a reason ze must not send,
// so the cached PDU is what makes reason 1 and reason 3 reachable at all.
//
// The close reason answers what no NOTIFICATION describes. A peer the
// operator removed from the configuration is reason 5, "Information for this
// peer will no longer be sent to the monitoring station for configuration
// reasons", which the figure in the same section gives no Data.
//
// A transport that ended with no NOTIFICATION is reason 4. RFC 7854 Section
// 4.9: "Reason 4: The remote system closed the session without a notification
// message.  This includes any unexpected termination of the transport
// session". The figure gives it no Data either.
//
// Everything else is reason 2, carrying the FSM event that closed the session.
func peerDownFor(notify *notifyPDU, reason string, fsmEvent uint16) peerDownCause {
	if notify != nil {
		if notify.sent {
			return peerDownCause{reason: PeerDownLocalNotify, data: notify.pdu}
		}
		return peerDownCause{reason: PeerDownRemoteNotify, data: notify.pdu}
	}
	if reason == rpc.ReasonPeerRemoved {
		return peerDownCause{reason: PeerDownDeconfigured}
	}
	// RFC 7854 Section 4.9: "This includes any unexpected termination of the
	// transport session".
	if reason == rpc.ReasonTCPFailure {
		return peerDownCause{reason: PeerDownRemoteNoData}
	}
	return peerDownCause{reason: PeerDownLocalNoNotify, data: fsmEventData(fsmEvent)}
}

// reasonOpenCacheMiss names the Peer Up suppression reason recorded when either
// sent or received OPEN PDU is absent from openCache (AC-33).
const (
	reasonOpenCacheMiss      = "OPEN PDU missing from cache"
	peerHeaderBuildErrPrefix = "peer header could not be built: "
)

func (bp *bmpPlugin) recordUnreportedPeer(peer, reason string) {
	if peer == "" {
		return
	}
	bp.mu.Lock()
	if bp.unreportedPeers == nil {
		bp.unreportedPeers = make(map[string]string)
	}
	bp.unreportedPeers[peer] = reason
	bp.mu.Unlock()
}

// recordPeerUp captures the Peer Up state of a peer that has just reached
// Established, so it can be emitted to any collector that is connected now and
// re-emitted to any collector that connects later. Records nothing when either
// OPEN PDU is missing: RFC 7854 Section 4.10 requires both, and a Peer Up
// without them would be malformed.
func (bp *bmpPlugin) recordPeerUp(se *rpc.StructuredEvent) {
	// The openPair FIELDS are read inside the lock, not just the map lookup:
	// cacheOpenPDU assigns pair.sent / pair.received under the write lock, so
	// reading them after releasing would be an unguarded read of shared state.
	// It happens to be safe today -- both run on the one event-delivery
	// goroutine -- but that is a property of the caller, not of this code.
	bp.mu.RLock()
	var sentOpen, recvOpen []byte
	if pair := bp.openCache[se.PeerAddress]; pair != nil {
		sentOpen, recvOpen = pair.sent, pair.received
	}
	hasCollector := len(bp.senders) > 0
	bp.mu.RUnlock()

	if sentOpen == nil || recvOpen == nil {
		bp.recordUnreportedPeer(se.PeerAddress, reasonOpenCacheMiss)
		return
	}
	peer, err := peerHeaderFromEvent(se)
	if err != nil {
		reason := peerHeaderBuildErrPrefix + err.Error()
		bp.recordUnreportedPeer(se.PeerAddress, reason)
		if hasCollector {
			bp.reportPeerNotReported(se.PeerAddress, "Peer Up", reason)
		}
		return
	}

	st := &peerUpState{
		peer: peer,
		// RFC 7854 Section 4.10 reports the established TCP endpoints,
		// including the ephemeral port of an active opener.
		localPort:  se.LocalPort,
		remotePort: se.RemotePort,
		sentOpen:   sentOpen,
		recvOpen:   recvOpen,
	}
	parseIPInto(se.LocalAddress, &st.localAddr)

	bp.mu.Lock()
	if bp.peerUps == nil {
		bp.peerUps = make(map[string]*peerUpState)
	}
	bp.forgetAdjRoutes(bp.peerUps[se.PeerAddress])
	bp.peerUps[se.PeerAddress] = st
	delete(bp.unreportedPeers, se.PeerAddress)
	bp.mu.Unlock()
}

// primeSender queues everything a freshly connected collector must be told
// before it can make sense of anything else: a Peer Up for every BGP peer that
// is currently established, and (when Loc-RIB monitoring is on) the RFC 9069
// Loc-RIB Peer Up. A BMP session carries no state across TCP connections, so
// without this the collector receives Route Monitoring for peers it never saw
// come up, and never learns about a peer that established while it was away.
//
// Runs on the session goroutine with ss.writeMu HELD (senderSession.onPrimed),
// which is what makes the ordering a guarantee rather than a race: every
// producer must take writeMu before it can enqueue, so none can get a message
// in front of these. Nothing here blocks on the socket -- the writes go into
// the session's transmit queue.
//
// Caller (run) MUST hold ss.writeMu.
func (bp *bmpPlugin) primeSender(ss *senderSession) {
	// run holds eventMu before writeMu. No peer transition or UPDATE can
	// interleave with the snapshot, even between storing state and fan-out.
	bp.mu.RLock()
	for peerAddr, st := range bp.peerUps {
		if err := ss.writePeerUpLocked(st.peer, st.localAddr, st.localPort, st.remotePort, st.sentOpen, st.recvOpen, nil); err != nil {
			bp.mu.RUnlock()
			bp.abortSenderAdjReplay(ss, peerAddr, err)
			return
		}
	}
	for peerAddr, st := range bp.peerUps {
		if err := bp.replayPeerLocked(ss, st, bp.routeMonitorPolicy, bp.adjRIBOutPrePolicy); err != nil {
			bp.mu.RUnlock()
			bp.abortSenderAdjReplay(ss, peerAddr, err)
			return
		}
	}
	locRIB := bp.locRIBUnsub != nil
	bp.mu.RUnlock()
	bp.clearSnapshotAborted(ss.name)
	if locRIB {
		bp.primeLocRIBPeerUp(ss)
	}
}

// bounceMonitoredPeers re-announces every established BGP peer on sessions that
// a config change altered the behavior of.
//
// RFC 8671 Section 7.2: "In case of any change that results in the alteration
// of behavior of an existing BMP session (i.e., changes to filtering and table
// names), the session MUST be bounced with a Peer Down/Peer Up sequence." What
// is bounced is each peer, not the transport: the BMP session stays up, so the
// collector keeps its connection and re-reads each peer's state under the new
// configuration. Ending the session instead would cost every collector a full
// re-dump of everything, including the state the change did not touch.
//
// A Peer Down implicitly withdraws the collector's table. The replacement
// Peer Up is therefore followed by a current snapshot and its per-family EOR,
// including when no routes changed while the configuration was applied.
//
// The reason code is PeerDownDeconfigured (RFC 7854 Section 4.9 reason 5,
// "Information for this peer will no longer be sent to the monitoring station
// for configuration reasons"). It is the only defined reason that reports a
// LOCAL configuration decision, and the only one whose text says outright that
// it "does not, strictly speaking, indicate that the peer has gone down". The
// BGP session is untouched here, so reason 2 (the local system closed the
// session) would tell the collector something false about the peer.
//
// A Peer Down implicitly withdraws every route the collector holds for that
// peer (RFC 7854 Section 4.9), so the per-peer Route Monitoring dedup state is
// dropped with it. Keeping it would suppress the next UPDATE that repeats a
// body the collector has just been made to forget.
//
// Peers are snapshotted under bp.mu and written outside it, which is a lock
// ORDER requirement rather than a preference: primeSender takes bp.mu while
// holding a session's writeMu, so taking writeMu under bp.mu here would invert
// the two. The snapshot cannot go stale meanwhile, because a peer state event
// and a config apply reach the plugin on the same delivery goroutine.
func (bp *bmpPlugin) bounceMonitoredPeers(senders []*senderSession) {
	bp.eventMu.Lock()
	defer bp.eventMu.Unlock()
	if len(senders) == 0 {
		return
	}

	type bouncePeer struct {
		addr string
		st   *peerUpState
	}

	bp.mu.Lock()
	states := make([]bouncePeer, 0, len(bp.peerUps))
	for address, st := range bp.peerUps {
		states = append(states, bouncePeer{addr: address, st: st})
		delete(bp.dedupState, address)
		delete(bp.dedupCount, address)
	}
	policy := bp.routeMonitorPolicy
	prePolicyOut := bp.adjRIBOutPrePolicy
	bp.mu.Unlock()

	if len(states) == 0 {
		return
	}

	for _, ss := range senders {
		// One critical section for the whole sequence: every other producer
		// takes writeMu before it can enqueue, so none can put a Route
		// Monitoring message between a peer's Peer Down and its Peer Up.
		aborted := false
		ss.writeMu.Lock()
		for _, item := range states {
			st := item.st
			if err := ss.writePeerDownLocked(st.peer, PeerDownDeconfigured, nil); err != nil {
				// A session with no connection has no replay to abort, and
				// reportSenderWriteFailure counts that drop without a warning.
				if !errors.Is(err, errNotConnected) {
					bp.abortSenderAdjReplay(ss, item.addr, err)
				}
				bp.reportSenderWriteFailure(ss.name, bmpMsgKindPeerDown, err)
				aborted = true
				break
			}
			if err := ss.writePeerUpLocked(st.peer, st.localAddr, st.localPort, st.remotePort, st.sentOpen, st.recvOpen, nil); err != nil {
				logger().Debug("bmp: peer bounce up failed", "collector", ss.name, "error", err)
				bp.abortSenderAdjReplay(ss, item.addr, err)
				aborted = true
				break
			}
			if err := bp.replayPeerLocked(ss, st, policy, prePolicyOut); err != nil {
				bp.abortSenderAdjReplay(ss, item.addr, err)
				aborted = true
				break
			}
		}
		ss.writeMu.Unlock()
		if !aborted {
			bp.clearSnapshotAborted(ss.name)
		}

		logger().Info("bmp: bounced peers after a sender configuration change",
			"collector", ss.name, "peers", len(states))
	}
}

// handleSenderState sends Peer Up or Peer Down to all collectors.
//
// cause carries the Peer Down reason and its Data, built by clearPeerState for
// this same event, and whether a Peer Up was ever recorded for the peer. It is
// read on the down arm alone, which sends nothing for a peer never reported up.
func (bp *bmpPlugin) handleSenderState(se *rpc.StructuredEvent, senders []*senderSession, cause peerDownCause) {
	switch se.State {
	case rpc.SessionStateUp:
		// RFC 7854 S4.10: Peer Up MUST include sent and received OPEN PDUs.
		// recordPeerUp (run just before this, from handleStructuredEvent) built
		// the message content from the cached real OPENs, and returns nothing
		// when either OPEN is missing.
		bp.mu.RLock()
		st := bp.peerUps[se.PeerAddress]
		unreportedReason := bp.unreportedPeers[se.PeerAddress]
		policy := bp.routeMonitorPolicy
		prePolicyOut := bp.adjRIBOutPrePolicy
		bp.mu.RUnlock()
		if st == nil {
			if unreportedReason == "" || unreportedReason == reasonOpenCacheMiss {
				bp.reportPeerNotReported(se.PeerAddress, "Peer Up", reasonOpenCacheMiss)
			}
			return
		}

		for _, ss := range senders {
			ss.writeMu.Lock()
			if err := ss.writePeerUpLocked(st.peer, st.localAddr, st.localPort, st.remotePort, st.sentOpen, st.recvOpen, nil); err != nil {
				bp.reportSenderWriteFailure(ss.name, bmpMsgKindPeerUp, err)
				ss.writeMu.Unlock()
			} else if err := bp.replayPeerLocked(ss, st, policy, prePolicyOut); err != nil {
				bp.abortSenderAdjReplay(ss, se.PeerAddress, err)
				ss.writeMu.Unlock()
			} else {
				ss.writeMu.Unlock()
				bp.clearSnapshotAbortedPeer(ss.name, se.PeerAddress)
			}
		}
	case rpc.SessionStateDown:
		// RFC 7854 Section 3.3: "If any BGP peers for which Peer Up messages
		// were sent transition out of the Established state, corresponding
		// Peer Down messages are sent."
		// A peer recordPeerUp recorded nothing for (an OPEN was never cached,
		// as on a binding without `open`) was never reported up, so neither its
		// session loss nor its detach is reported down.
		if !cause.reported {
			return
		}
		// RFC 7854 Section 4.9: "Data (present if Reason = 1, 2 or 3)". The
		// Data is not decoration: a collector that decodes to the figure reads
		// the NOTIFICATION PDU, or the 2-byte FSM event code, straight after
		// the reason byte, so a Peer Down that omits it for one of those three
		// reasons runs the collector off the end of the message. peerDownFor
		// pairs each reason with the Data it obliges.
		for _, ss := range senders {
			if err := ss.writePeerDown(cause.peer, cause.reason, cause.data); err != nil {
				bp.reportSenderWriteFailure(ss.name, bmpMsgKindPeerDown, err)
			}
		}
	case rpc.SessionStateUnspecified, rpc.SessionStateCount:
		// These states have no Peer Up or Peer Down message.
	default:
		// The plugin state set is open; unknown states have no collector message.
	}
}

// handleSenderMirror sends a Route Mirroring message wrapping the verbatim
// BGP PDU to all collectors. RFC 7854 Section 4.7: TLV type 0 carries the
// complete BGP message (marker + length + type + body).
// Unlike Route Monitoring, nil body is valid (e.g. KEEPALIVE = header only).
func (bp *bmpPlugin) handleSenderMirror(se *rpc.StructuredEvent, senders []*senderSession) {
	msg, ok := se.RawMessage.(*bgptypes.RawMessage)
	if !ok || msg == nil {
		return
	}

	// RFC 7854 Section 4.2: "Peer AS: The Autonomous System number of the peer from which the encapsulated PDU was received."
	// A dynamic peer's OPEN exchange happens before its AS is negotiated, and
	// the header has no way to say "not known", so that message is not mirrored
	// rather than mirrored under AS 0.
	peer, err := peerHeaderFromEvent(se)
	// refuse-by-default: guards peerHeaderFromEvent -- dynamic peer OPEN precedes AS negotiation; RFC 7854 Section 4.2 has no unknown-AS encoding so mirror skips until negotiated
	if err != nil {
		logger().Debug("bmp: route mirroring skipped", "peer", se.PeerAddress, "error", err)
		return
	}
	rawBytes := msg.RawBytes
	msgType := msg.Type
	for _, ss := range senders {
		if err := ss.writeRouteMirroring(peer, msgType, rawBytes); err != nil {
			bp.reportSenderWriteFailure(ss.name, bmpMsgKindRouteMirroring, err)
		}
	}
}

// policyStreams reports whether route-monitoring-policy streams direction as
// Route Monitoring: "pre-policy" carries the received direction (Adj-RIB-In),
// "post-policy" the sent direction (Adj-RIB-Out, RFC 8671), "all" carries both.
//
// An empty policy is the YANG default, which is "all". parseSenderConfig fills
// it, so an empty string here means no configuration has been installed yet.
func policyStreams(policy string, direction rpc.MessageDirection) bool {
	switch policy {
	case "", policyAll:
		return true
	case policyPrePolicy:
		return direction == rpc.DirectionReceived
	case policyPostPolicy:
		return direction == rpc.DirectionSent
	}
	return false
}

// handleSenderUpdate accounts for one UPDATE event and, when the
// route-monitoring policy streams its direction, sends Route Monitoring to
// every collector. The O flag in the per-peer header distinguishes the two
// directions.
//
// stream says the policy carries this direction. statistics says a periodic
// Statistics Report is configured, and it is what makes the duplicate detector
// run over a RECEIVED UPDATE the policy does not stream: the count it produces
// is RFC 7854 Section 4.8 Stat Type 13, and a counter that stopped being
// measured under `post-policy` would report a zero ze never measured
// (ai/rules/principles.md).
//
// Dedup: a body that repeats the previous body this peer carried in this
// direction produces no Route Monitoring (AC-7). Any other body passes,
// including one whose attributes differ (AC-8) and the return to an earlier
// body (duplicateUpdate).
func (bp *bmpPlugin) handleSenderUpdate(se *rpc.StructuredEvent, senders []*senderSession, stream, statistics bool) {
	received := se.Direction == rpc.DirectionReceived
	measure := statistics && received
	if !stream && !measure {
		bp.forgetSkippedBody(se)
		return
	}

	rawBytes, msgType := rawUpdateBytes(se)
	if rawBytes == nil {
		return
	}
	if bp.duplicateUpdate(se.PeerAddress, received, rawBytes) {
		return
	}
	if !stream {
		return
	}
	// An UPDATE arrives only in Established, where the peer's AS is always
	// negotiated: one without it is a Ze defect, refused rather than reported
	// under AS 0.
	peer, err := peerHeaderFromEvent(se)
	if err != nil {
		bp.reportPeerNotReported(se.PeerAddress, "Route Monitoring", peerHeaderBuildErrPrefix+err.Error())
		return
	}
	for _, ss := range senders {
		if err := ss.writeRouteMonitoring(peer, msgType, rawBytes); err != nil {
			bp.reportSenderWriteFailure(ss.name, bmpMsgKindRouteMonitoring, err)
		}
	}
}

// handleSenderPrePolicyOut streams an RFC 8671 Section 5.2 pre-policy
// Adj-RIB-Out Route Monitoring message (O=1, L=0) to all collectors,
// normalizing unknown mandatory attributes (such as next hop) to zero or empty
// length.
func (bp *bmpPlugin) handleSenderPrePolicyOut(se *rpc.StructuredEvent, senders []*senderSession) {
	msg, ok := se.RawMessage.(*bgptypes.RawMessage)
	if !ok {
		return
	}
	if msg == nil {
		return
	}
	if msg.RawBytes == nil {
		return
	}
	body := normalizePrePolicyAdjRIBOutBody(msg.RawBytes, msg.PrePolicyNextHopUnknown)
	if bp.duplicatePrePolicyOut(se.PeerAddress, body) {
		return
	}
	peer, err := peerHeaderFromEvent(se)
	if err != nil {
		bp.prePolicyOutDropped.Add(1)
		bp.reportPeerNotReported(se.PeerAddress, "pre-policy Adj-RIB-Out Route Monitoring", peerHeaderBuildErrPrefix+err.Error())
		return
	}
	for _, ss := range senders {
		if err := ss.writeRouteMonitoring(peer, msg.Type, body); err != nil {
			bp.prePolicyOutDropped.Add(1)
			bp.reportSenderWriteFailure(ss.name, bmpMsgKindRouteMonitoring, err)
		}
	}
}

// duplicatePrePolicyOut reports whether this body repeats the previous body of
// the peer's RFC 8671 Section 5.2 pre-policy Adj-RIB-Out stream, and records it
// as that stream's previous body when it does not. The stream is compared with
// itself alone, for the reason duplicateUpdate gives: a body that one of the
// peer's other two streams carried is new here.
//
// Caller MUST NOT hold bp.mu (duplicateUpdate says why the hasher needs no
// lock).
func (bp *bmpPlugin) duplicatePrePolicyOut(address string, rawBytes []byte) bool {
	if bp.dedupState == nil {
		return false
	}
	key := dedupKey(bp.bodySum(rawBytes), dedupStreamPrePolicyOut)

	bp.mu.Lock()
	defer bp.mu.Unlock()
	return repeatsPrevious(bp.peerDedupLocked(address), key)
}

// duplicateUpdate reports whether this UPDATE body repeats the previous body
// this peer carried in this direction, and records it as that direction's
// previous body when it does not. A repeat in the RECEIVED direction also
// increments the peer's RFC 7854 Section 4.8 Stat Type 13 counter, "Number of
// duplicate update messages received".
//
// Only the previous body is compared, because no earlier body is known to
// describe the peer's routes as they stand. RFC 7854 Section 5: "When a change
// occurs to a route, such as an attribute change, the router must update the
// monitoring station with the new attribute." A body seen before can carry a
// change again: in A, B, A for one prefix the second A moves the prefix back
// from B, and suppressing it would leave the collector holding B while ze
// holds A. Announce P, withdraw P, announce P again is the same sequence. A
// body that repeats the one before it changes no route, so dropping it is the
// compression Section 4.6 permits ("Route monitoring messages are
// state-compressed").
//
// Each direction is its own stream: a body ze received from a peer and then
// advertised back to it is not a repeat of itself, and counting it would
// report a duplicate ze never received.
//
// Caller MUST NOT hold bp.mu. The hasher is reused without a lock because only
// the plugin's one event-delivery goroutine reaches this function (bmpPlugin,
// dedupHasher).
func (bp *bmpPlugin) duplicateUpdate(address string, received bool, rawBytes []byte) bool {
	if bp.dedupState == nil {
		return false
	}
	stream := dedupStreamSent
	if received {
		stream = dedupStreamReceived
	}
	key := dedupKey(bp.bodySum(rawBytes), stream)

	bp.mu.Lock()
	defer bp.mu.Unlock()

	if !repeatsPrevious(bp.peerDedupLocked(address), key) {
		return false
	}
	if !received {
		return true
	}
	if bp.dedupCount == nil {
		bp.dedupCount = make(map[string]uint32)
	}
	bp.dedupCount[address]++
	return true
}

// bodySum is the FNV-64a hash of one UPDATE body. NOT safe for concurrent use:
// it reuses dedupHasher, which only the event-delivery goroutine touches.
func (bp *bmpPlugin) bodySum(rawBytes []byte) uint64 {
	if bp.dedupHasher == nil {
		bp.dedupHasher = fnv.New64a()
	}
	bp.dedupHasher.Reset()
	bp.dedupHasher.Write(rawBytes) //nolint:errcheck // hash.Hash.Write never returns an error, which its own documentation states
	return bp.dedupHasher.Sum64()
}

// forgetSkippedBody keeps the dedup memo true for an UPDATE event that does not
// pass through duplicateUpdate or duplicatePrePolicyOut: no collector is
// configured, the route-monitoring policy does not stream its direction and no
// Statistics Report measures it, or pre-policy Adj-RIB-Out monitoring is off.
//
// The memo holds the previous body of each stream, and a skipped UPDATE has
// changed the stream without becoming that body. Kept, the memo would read the
// next body as a repeat although the routes moved in between: collector up,
// A sent; collector removed, B arrives; collector added again and replayed B;
// A arrives and is suppressed, so the collector holds B while ze holds A, and
// a received A also counts a duplicate ze never received. Forgetting the
// stream's previous body makes that next body new. The plugin's other paths
// need nothing: every UPDATE a collector can be sent either passes the dedup
// or reaches this function, and peer down and a configuration bounce clear
// the whole peer.
//
// Caller MUST NOT hold bp.mu.
func (bp *bmpPlugin) forgetSkippedBody(se *rpc.StructuredEvent) {
	stream := dedupStreamOf(se)
	// An event that is no UPDATE feeds no stream: nothing to forget.
	if stream == dedupStreamUnspecified {
		return
	}
	bp.mu.Lock()
	defer bp.mu.Unlock()
	seen, ok := bp.dedupState[se.PeerAddress]
	if !ok {
		return
	}
	forgetStream(seen, stream)
}

// dedupStreamOf names the Route Monitoring stream an UPDATE event feeds, the
// way duplicateUpdate and duplicatePrePolicyOut name it, and
// dedupStreamUnspecified for any other event.
func dedupStreamOf(se *rpc.StructuredEvent) dedupStream {
	if se.EventType == rpc.EventKindUpdatePrePolicyOut {
		return dedupStreamPrePolicyOut
	}
	if se.EventType != rpc.EventKindUpdate {
		return dedupStreamUnspecified
	}
	if se.Direction == rpc.DirectionReceived {
		return dedupStreamReceived
	}
	return dedupStreamSent
}

// peerDedupLocked returns the peer's dedup set, creating it on first use.
// Caller MUST hold bp.mu for writing.
func (bp *bmpPlugin) peerDedupLocked(address string) map[uint64]struct{} {
	seen, ok := bp.dedupState[address]
	if !ok {
		seen = make(map[uint64]struct{})
		bp.dedupState[address] = seen
	}
	return seen
}

// errPeerASUnknown is peerHeaderFromEvent's refusal: the event names no
// negotiated peer AS, and the BMP per-peer header cannot say "not known".
var errPeerASUnknown = errors.New("the peer's AS is not negotiated, and the BMP per-peer header has no value for an unknown AS")

// peerHeaderFromEvent builds a BMP PeerHeader from a StructuredEvent.
// Sets flags based on event metadata:
//   - V flag: IPv6 peer address
//   - L flag: post-policy (sent direction)
//   - O flag: Adj-RIB-Out (sent direction, RFC 8671)
//
// RFC 7854 Section 4.2: "Peer AS: The Autonomous System number of the peer
// from which the encapsulated PDU was received." The field has no value for
// "not known", so an event whose peer AS is not yet negotiated (a dynamic
// peer's OPEN exchange) yields errPeerASUnknown and no header: no caller can
// write AS 0 for a peer whose AS it does not know.
func peerHeaderFromEvent(se *rpc.StructuredEvent) (PeerHeader, error) {
	asn, known := se.PeerAS.ASN()
	if !known {
		return PeerHeader{}, errPeerASUnknown
	}
	ph := PeerHeader{
		PeerType:  PeerTypeGlobal,
		PeerAS:    asn,
		PeerBGPID: se.RemoteRouterID,
	}
	// RFC 7854 Section 5: "Otherwise, the BMP Timestamp field MUST be set
	// to 0, indicating that time is not available." Delivery time is not
	// receipt time: only the message's timestamp can date the routes.
	if msg, ok := se.RawMessage.(*bgptypes.RawMessage); ok && msg != nil {
		if !msg.Timestamp.IsZero() {
			ph.TimestampSec = uint32(msg.Timestamp.Unix())               //nolint:gosec // BMP timestamps are uint32 Unix seconds.
			ph.TimestampUsec = uint32(msg.Timestamp.Nanosecond() / 1000) //nolint:gosec // bounded to 999999.
		}
		if msg.WireUpdate != nil {
			ctx := bgpctx.Registry.Get(msg.WireUpdate.SourceCtxID())
			if ctx != nil && !ctx.ASN4() {
				ph.Flags |= PeerFlagA
			}
		}
	}

	if parseIPInto(se.PeerAddress, &ph.Address) {
		ph.Flags |= PeerFlagV
	}

	// RFC 8671 Section 5.2: "The L flag MUST be set to 0 to indicate pre-policy."
	// RFC 8671 Section 5.1: "The L flag MUST be set to 1 to indicate post-policy."
	if se.EventType == rpc.EventKindUpdatePrePolicyOut {
		ph.Flags |= PeerFlagO
		ph.Flags &^= PeerFlagL
	} else if se.Direction == rpc.DirectionSent {
		ph.Flags |= PeerFlagO | PeerFlagL
	}

	return ph, nil
}

// parseIPInto writes the BMP address field and reports whether it is IPv6.
// RFC 7854 Section 4.2 requires IPv4's "12 most significant bytes zero-filled".
func parseIPInto(addr string, out *[16]byte) bool {
	parsed, err := netip.ParseAddr(addr)
	if err != nil {
		return false
	}
	parsed = parsed.Unmap()
	if parsed.Is4() {
		clear(out[:12])
		v4 := parsed.As4()
		copy(out[12:], v4[:])
		return false
	}
	*out = parsed.As16()
	return true
}

// rawUpdateBytes returns the BGP message body bytes (without the 19-byte BGP
// header) and the BGP message type from a StructuredEvent, or (nil, 0) if
// not available. The BGP message header is synthesized downstream by
// writeRouteMonitoring using the returned msgType.
//
// se.RawMessage is interface{}-typed for SDK-protocol reasons, but in
// production it is always *bgptypes.RawMessage (set by server/events.go
// getStructuredEvent); msg.RawBytes is documented as the message body without
// marker/header, matching session_read.go body and session_write.go body.
func rawUpdateBytes(se *rpc.StructuredEvent) ([]byte, msgtype.MessageType) {
	msg, ok := se.RawMessage.(*bgptypes.RawMessage)
	if !ok || msg == nil {
		return nil, 0
	}
	return msg.RawBytes, msg.Type
}
