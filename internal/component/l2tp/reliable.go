// Design: docs/architecture/wire/l2tp.md — L2TP reliable delivery engine
// RFC: standards/rfc/short/rfc2661.md — RFC 2661 Section 3.1 (Ns/Nr optional on data messages), Section 4.4.1 (Message Type AVP first), Section 5.8 (reliable delivery) + Appendix A (congestion)
// Related: reliable_seq.go — seqBefore, constants, retentionDuration
// Related: reliable_window.go — CWND/SSTHRESH state and advancement
// Related: reliable_reorder.go — out-of-order ring buffer

package l2tp

import (
	"encoding/binary"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/core/bufpool"
)

// Pool sizing for the reliable engine's send/rtms queues. A TACACS+-style
// max-size slab (1023 bytes = 10-bit Length field ceiling) is borrowed on
// Enqueue and Put back on ACK in processNr. 16 slabs cover two generous
// windows of in-flight messages per tunnel; overflow falls through to
// the pool's `New` path, which is a plain `make` -- acceptable because
// L2TP control traffic is slow-paced (tunnel setup + periodic HELLO).
const (
	reliableSlabSize = 0x03FF // 1023 octets; matches 10-bit Length field cap
	reliableSlabSeed = 16
)

// Classification tags the outcome of processing one inbound control
// message. The caller (phase 3's tunnel state machine) uses it to decide
// whether to deliver the payload to upper layers, skip it, or treat it
// as a data-plane message.
type Classification int

const (
	// ClassDelivered means the message arrived in order; its payload is
	// delivered to the upper layer. The engine advances nextRecvSeq and
	// may flush any subsequent buffered reorder entries in the same call.
	ClassDelivered Classification = iota

	// ClassDuplicate means the message was already seen and processed.
	// The engine does NOT deliver it again but MUST acknowledge it
	// (RFC 2661 S5.8 line 2550) -- needsZLB is set.
	ClassDuplicate

	// ClassReorderQueued means the message is out of order within the
	// advertised receive window. RFC 2661 S5.8 line 2569-2571 permits
	// the engine to buffer it: "Messages arriving out of order may be
	// queued for in-order delivery when the missing messages are
	// received, or they may be discarded requiring a retransmission by
	// the peer." No ACK is emitted yet, because Nr carries "the
	// sequence number of the message the peer expects to receive next"
	// (S5.8 line 2560-2561) and a queued message does not advance it.
	ClassReorderQueued

	// ClassDiscarded means the message is out of order beyond the
	// advertised window; the peer violated our RWS or reordering is
	// worse than one window. Dropped; peer will retransmit.
	ClassDiscarded

	// ClassZLB means the message is a Zero-Length Body ACK. Its Nr is
	// processed (clears rtms_queue) but the message itself is not
	// delivered anywhere. No counter-ACK is needed.
	ClassZLB

	// ClassDataMessage means the header carries T=0 (data plane).
	// Phase 3 should pass it to the kernel data path, not to the
	// reliable engine. The engine refuses to update state: RFC 2661
	// S3.1 makes Ns and Nr optional on data messages and required only
	// on control messages.
	ClassDataMessage
)

// Errors returned by the engine.
var (
	// ErrEngineClosed is returned by Enqueue after Close has been called.
	ErrEngineClosed = errors.New("l2tp: reliable engine is closed")

	// ErrBodyTooLarge is returned by Enqueue when header+body would
	// exceed the 10-bit L2TP Length field (1023 octets).
	ErrBodyTooLarge = errors.New("l2tp: message body exceeds 10-bit Length field")

	// ErrSendQueueFull is returned by Enqueue when the gated send queue
	// has reached sendQueueLimit. The cap prevents an unbounded
	// allocation if the peer stops acknowledging entirely.
	ErrSendQueueFull = errors.New("l2tp: send queue full")

	// ErrBodyEmpty is returned by Enqueue when the supplied body would
	// produce a message indistinguishable from a ZLB on the wire (RFC
	// 2661 S5.8: a control message with no AVPs). Callers wanting to
	// emit a Zero-Length Body ACK MUST use BuildZLB instead; it does
	// not consume a sequence number. The minimum legal body is a
	// Message Type AVP (8 octets: 6-byte header + 2-byte value), per
	// RFC 2661 S4.4.1 which requires every control message to carry a
	// Message Type AVP as its first attribute.
	ErrBodyEmpty = errors.New("l2tp: body missing Message Type AVP (use BuildZLB for ZLB)")
)

// MaxSendQueueDepth is how many messages may wait on the gated send queue
// besides the ones the tunnel's sessions account for (sendQueueLimit).
const MaxSendQueueDepth = 256

// sessionSendQueueShare is how many waiting messages each session adds to the
// limit: the reply that sets it up and the CDN that ends it.
const sessionSendQueueShare = 2

// ReliableConfig carries the engine's per-tunnel parameters.
// LocalTunnelID and PeerTunnelID are required; other fields default
// when zero.
type ReliableConfig struct {
	// LocalTunnelID is the tunnel ID we assigned to the peer for this
	// tunnel. It appears in the TunnelID header field of inbound
	// messages (the peer addresses us with it) but is NOT written into
	// outbound headers -- the outbound field carries the peer's ID.
	LocalTunnelID uint16

	// PeerTunnelID is the tunnel ID the peer assigned for this tunnel,
	// learned from the Assigned Tunnel ID AVP in SCCRQ (LAC->LNS) or
	// SCCRP (LNS->LAC). Every outbound header carries this value in its
	// TunnelID field. Zero until the peer has assigned one.
	PeerTunnelID uint16

	// RTimeout is the initial retransmission timeout. Zero means
	// DefaultRTimeout (1s).
	RTimeout time.Duration

	// RTimeoutCap caps exponential backoff. Zero means DefaultRTimeoutCap
	// (16s). RFC 2661 S5.8 requires this to be no less than 8 seconds.
	RTimeoutCap time.Duration

	// MaxRetransmit is the maximum retransmit count before the engine
	// signals teardown. Zero means DefaultMaxRetransmit (5).
	MaxRetransmit int

	// RecvWindow is the value we advertise to the peer. It also sizes
	// our reorder ring buffer. Zero means DefaultRecvWindow (16).
	RecvWindow uint16

	// InitialPeerRWS is the initial assumption about the peer's window
	// before the peer's Receive Window Size AVP arrives. Zero means
	// DefaultPeerRcvWindow (4).
	InitialPeerRWS uint16
}

// RecvEntry is one message delivered to the upper layer by OnReceive.
// The payload is the AVP bytes after the 12-byte header; the engine has
// already processed Ns/Nr. The MessageType is extracted from the first
// AVP (Message Type AVP MUST be first per RFC 2661 S4.4.1) as a
// convenience for phase 3.
//
// Payload ownership is asymmetric and callers MUST handle it correctly:
//
//   - For in-order delivery (the first entry in ReceiveResult.Delivered
//     when Class == ClassDelivered), Payload aliases the caller's
//     OnReceive `payload` argument. Caller MUST process it before the
//     caller's read buffer is reused.
//   - For gap-fill delivery (entries after the first when a reorder
//     queue flush happens), Payload references the engine's internal
//     reorder-queue copy. That copy remains valid until the next engine
//     method call that mutates the queue.
//
// The safe rule for phase 3: process every delivered Payload before
// invoking another engine method, or copy with bytes.Clone if
// retention is required.
type RecvEntry struct {
	Ns          uint16
	SessionID   uint16
	MessageType uint16
	Payload     []byte

	// MessageTypeMandatory is the M bit of the Message Type AVP. RFC 2661
	// Section 4.4.1: "if the M-bit is set within the Message Type AVP and
	// the Message Type is unknown to the implementation, the tunnel MUST be
	// cleared", so the dispatcher reads it before it drops an unknown type.
	MessageTypeMandatory bool

	// Malformed reports a body that does not open with a well-formed Message
	// Type AVP, which RFC 2661 Section 7.1 calls "a message that is missing a
	// required AVP" and answers by clearing the control connection. It is a
	// field rather than a reserved MessageType because zero is a value a ZLB
	// legitimately carries: OnReceive classifies a zero-length body as
	// ClassZLB and never builds a RecvEntry for one, so a delivered entry
	// always has a body and this flag is the only thing that says the body
	// could not be read. MessageType is meaningless while it is set.
	Malformed bool
}

// ReceiveResult bundles the outputs of OnReceive. A single inbound
// message can deliver multiple messages (gap fill) and release
// previously queued sends (window open).
type ReceiveResult struct {
	Class     Classification
	Delivered []RecvEntry
	NewSends  [][]byte
	// Acked is the number of previously-outstanding control messages that
	// this receive acknowledged (via the Nr field). It is non-zero for any
	// inbound control frame whose Nr advanced past one of our unacked
	// messages, INCLUDING a ZLB ACK of a HELLO. Callers use it as a proof
	// of peer liveness for dead-peer detection (a ZLB does not appear in
	// Delivered, so Delivered alone misses the idle-but-alive case).
	Acked int
}

// TickResult bundles the outputs of Tick. Retransmits are fully
// encoded message bytes (with Nr rewritten to the current expected
// value per RFC 2661 S5.8 line 2589-2590).
type TickResult struct {
	Retransmits      [][]byte
	TeardownRequired bool
}

// rtmsEntry is one unacknowledged outbound message. The engine owns
// bytes and mutates byte positions 10-11 (Nr) on retransmit. `bytes`
// is a sub-slice of a `bufpool.Pool` slab (cap == reliableSlabSize) so
// processNr can return it via `e.bufs.Put` on ACK.
type rtmsEntry struct {
	ns    uint16
	bytes []byte
}

// pendingSend is a message waiting for the window to open. The slab is
// a pool buffer with the AVP body already copied into
// slab[ControlHeaderLen:ControlHeaderLen+bodyLen]; send() stamps the
// header into slab[:ControlHeaderLen] when the window reopens.
type pendingSend struct {
	sessionID uint16
	slab      []byte // full pool slab; cap == reliableSlabSize
	bodyLen   int
}

// ReliableEngine implements RFC 2661 Section 5.8 reliable delivery for
// one L2TP control connection. NOT safe for concurrent use; the caller
// (phase 3's reactor) must serialize all method invocations.
type ReliableEngine struct {
	cfg ReliableConfig

	// Sequencing state.
	nextSendSeq uint16 // Ns we will assign to the next outbound non-ZLB
	nextRecvSeq uint16 // Ns we expect from the peer next
	peerNr      uint16 // highest Nr the peer has acknowledged

	// Outbound queues.
	sendQueue []pendingSend // gated by window
	rtmsQueue []rtmsEntry   // in flight, awaiting ACK

	// sessions is the tunnel's session count, and sessionPeak its highest
	// value since sendQueue was last empty. See sendQueueLimit.
	sessions    int
	sessionPeak int

	// Inbound buffering.
	reorder *reorderQueue

	// Congestion / flow control.
	win *window

	// Retransmission.
	rtimeout      time.Duration // current timeout (doubles on expiry)
	attempts      int           // consecutive retransmit count
	deadline      time.Time     // earliest retransmit deadline (zero if idle)
	maxRetransmit int
	rtimeoutCap   time.Duration

	// Acknowledgment.
	needsZLB bool

	// Pre-allocated 1023-byte slabs for control-message wire buffers.
	// Every pendingSend and rtmsEntry borrows from here on Enqueue and
	// returns on processNr ACK -- eliminates the per-message `make` on
	// the send path per the "No make where pools exist" design rule.
	bufs *bufpool.Pool

	// Teardown.
	closed    bool
	closedAt  time.Time
	retention time.Duration
}

// ReliableStats is a point-in-time snapshot of the reliable engine state.
type ReliableStats struct {
	NextSendSeq     uint16
	NextRecvSeq     uint16
	PeerNr          uint16
	Outstanding     int
	RetransmitCount int
	CWND            uint16
	SSThresh        uint16
	PeerRWS         uint16
}

// Stats returns a snapshot of the engine's sequencing and congestion state.
func (e *ReliableEngine) Stats() ReliableStats {
	s := ReliableStats{
		NextSendSeq:     e.nextSendSeq,
		NextRecvSeq:     e.nextRecvSeq,
		PeerNr:          e.peerNr,
		Outstanding:     len(e.rtmsQueue),
		RetransmitCount: e.attempts,
	}
	if e.win != nil {
		s.CWND = e.win.cwnd
		s.SSThresh = e.win.ssthresh
		s.PeerRWS = e.win.peerRWS
	}
	return s
}

// NewReliableEngine constructs an engine with the supplied config. Zero
// fields are populated with defaults. RecvWindow and InitialPeerRWS are
// clamped to RecvWindowMax (32768) because advertising or assuming a
// larger peer window breaks the 32767-half sequence-number
// classification (RFC 2661 S5.8 "preceding 32767 values, inclusive").
func NewReliableEngine(cfg ReliableConfig) *ReliableEngine {
	if cfg.RTimeout == 0 {
		cfg.RTimeout = DefaultRTimeout
	}
	if cfg.RTimeoutCap == 0 {
		cfg.RTimeoutCap = DefaultRTimeoutCap
	}
	if cfg.MaxRetransmit == 0 {
		cfg.MaxRetransmit = DefaultMaxRetransmit
	}
	if cfg.RecvWindow == 0 {
		cfg.RecvWindow = DefaultRecvWindow
	}
	if cfg.RecvWindow > RecvWindowMax {
		cfg.RecvWindow = RecvWindowMax
	}
	if cfg.InitialPeerRWS == 0 {
		cfg.InitialPeerRWS = DefaultPeerRcvWindow
	}
	// newWindow clamps InitialPeerRWS via clampPeerRWS; no duplicate
	// clamp needed here.
	return &ReliableEngine{
		cfg:           cfg,
		reorder:       newReorderQueue(cfg.RecvWindow),
		win:           newWindow(cfg.InitialPeerRWS),
		rtimeout:      cfg.RTimeout,
		rtimeoutCap:   cfg.RTimeoutCap,
		maxRetransmit: cfg.MaxRetransmit,
		retention:     retentionDuration(cfg.RTimeout, cfg.RTimeoutCap, cfg.MaxRetransmit),
		bufs:          bufpool.New(reliableSlabSeed, reliableSlabSize, "l2tp-reliable"),
	}
}

// noteSessions records how many sessions the tunnel holds. The tunnel calls it
// each time it adds or removes sessions.
func (e *ReliableEngine) noteSessions(count int) {
	e.sessions = count
	if len(e.sendQueue) == 0 {
		e.sessionPeak = count
		return
	}
	e.sessionPeak = max(e.sessionPeak, count)
}

// sendQueueLimit is the depth past which Enqueue refuses a message.
//
// A fixed limit loses calls: a LAC that reconnects 1000 subscribers sends 1000
// ICRQs faster than it acknowledges the ICRPs, and a call whose ICRP is refused
// gets no answer at all, so the LAC waits out its own timeout. The limit
// therefore grows with the sessions. It counts the peak since the queue was
// last empty, not the current number, because the CDNs of an operator's clear
// wait here after their sessions are gone. It stays bounded: max-sessions, or
// the 16-bit session ID space, bounds the peak, and calls that come and go
// while the peer acknowledges nothing do not raise it.
func (e *ReliableEngine) sendQueueLimit() int {
	return MaxSendQueueDepth + sessionSendQueueShare*e.sessionPeak
}

// Enqueue requests transmission of a control message with the given
// session ID and AVP body. The engine constructs the 12-byte header,
// assigns Ns (incrementing nextSendSeq), and fills Nr from current
// state. If the window allows immediate send, the fully encoded bytes
// are returned. Otherwise the message is queued and sent via NewSends
// in a later OnReceive or UpdatePeerRWS return.
//
// The returned byte slice is owned by the engine. It remains valid
// until the next engine method call that mutates rtms_queue
// (subsequent Enqueue, Tick, OnReceive with Nr advance). Specifically,
// Tick will rewrite the Nr field at offset 10-11 in place on
// retransmission. Callers MUST write the bytes to the transport
// before invoking another engine method, or copy if retention is
// required.
//
// Returns ErrEngineClosed after Close has been called.
// Returns ErrBodyEmpty if len(body) < AVPHeaderLen+2; an empty body
// would be indistinguishable from a ZLB on the wire but would still
// consume a sequence number. For ZLB ACKs, use BuildZLB.
// Returns ErrBodyTooLarge if len(body) > 1023 - ControlHeaderLen.
// Returns ErrSendQueueFull if the gated send queue is full
// (sendQueueLimit). Priority messages (StopCCN, HELLO) are
// exempt from the depth cap and prepended so they transmit before
// queued session messages when the window reopens.
func (e *ReliableEngine) Enqueue(sessionID uint16, body []byte, now time.Time, priority bool) ([]byte, error) {
	if e.closed {
		return nil, ErrEngineClosed
	}
	if len(body) < AVPHeaderLen+2 {
		return nil, ErrBodyEmpty
	}
	if len(body)+ControlHeaderLen > 0x03FF {
		return nil, ErrBodyTooLarge
	}

	// Borrow one slab for this message's lifetime. Body is copied into
	// slab[ControlHeaderLen:ControlHeaderLen+bodyLen] so both the queued
	// path and the direct-send path can hand the same slab to send(),
	// which only needs to stamp the header at slab[:ControlHeaderLen].
	slab := e.bufs.Get()
	bodyLen := len(body)
	copy(slab[ControlHeaderLen:ControlHeaderLen+bodyLen], body)

	// If outstanding count is at the window limit, queue.
	outstanding := uint16(len(e.rtmsQueue)) //nolint:gosec // rtmsQueue is bounded by window <= 32768
	if e.win.available(outstanding) == 0 {
		if !priority && len(e.sendQueue) >= e.sendQueueLimit() {
			e.bufs.Put(slab)
			return nil, ErrSendQueueFull
		}
		ps := pendingSend{sessionID: sessionID, slab: slab, bodyLen: bodyLen}
		if priority {
			// RFC 2661 does not define control-channel priority, but
			// tunnel-level messages (StopCCN, HELLO) should not sit
			// behind session-level traffic. Ns is assigned at send()
			// time, so prepending does not break wire ordering.
			e.sendQueue = append([]pendingSend{ps}, e.sendQueue...)
		} else {
			e.sendQueue = append(e.sendQueue, ps)
		}
		return nil, nil
	}

	return e.send(sessionID, slab, bodyLen, now), nil
}

// send stamps the header into slab[:ControlHeaderLen] (body is already
// at slab[ControlHeaderLen:ControlHeaderLen+bodyLen]), records the
// resulting wire bytes in the rtms_queue, schedules the retransmit
// deadline if needed, and returns a sub-slice of the slab for
// transmission. Caller owns the transmission; the returned slice remains
// valid only until the next engine call. The slab's capacity is
// reliableSlabSize so processNr can return it to `e.bufs` on ACK.
func (e *ReliableEngine) send(sessionID uint16, slab []byte, bodyLen int, now time.Time) []byte {
	length := uint16(ControlHeaderLen + bodyLen) //nolint:gosec // bounded by Enqueue's 1023-octet check
	// RFC 2661 Section 5.8: sender assigns Ns = next_send_seq, Nr =
	// next expected from peer. WriteControlHeader stamps flags 0xC802.
	WriteControlHeader(slab[:ControlHeaderLen], 0, length, e.cfg.PeerTunnelID, sessionID, e.nextSendSeq, e.nextRecvSeq)
	bytes := slab[:length]

	e.rtmsQueue = append(e.rtmsQueue, rtmsEntry{ns: e.nextSendSeq, bytes: bytes})
	e.nextSendSeq++

	// Needs-ZLB is cleared whenever we piggyback an outbound message:
	// the message itself carries our latest Nr.
	e.needsZLB = false

	// Start or extend the retransmit deadline if this is the first
	// in-flight message.
	if e.deadline.IsZero() {
		e.deadline = now.Add(e.rtimeout)
		e.attempts = 0
	}
	return bytes
}

// drainSendQueue promotes queued messages to the wire as the window
// allows. Returns the newly-sent bytes. Called after events that grow
// the window: OnReceive advancing peerNr, UpdatePeerRWS enlarging the
// cap.
//
// After each dequeue, the freed slot in the backing array is cleared
// before the slice header advances, so the old slab reference is not
// retained via the backing-array root even though the slice view no
// longer covers that index.
func (e *ReliableEngine) drainSendQueue(now time.Time) [][]byte {
	var sent [][]byte
	for len(e.sendQueue) > 0 {
		outstanding := uint16(len(e.rtmsQueue)) //nolint:gosec // rtmsQueue bounded by window
		if e.win.available(outstanding) == 0 {
			break
		}
		head := e.sendQueue[0]
		e.sendQueue[0] = pendingSend{}
		e.sendQueue = e.sendQueue[1:]
		sent = append(sent, e.send(head.sessionID, head.slab, head.bodyLen, now))
	}
	if len(e.sendQueue) == 0 {
		// Release the array a burst grew.
		e.sendQueue = nil
		e.sessionPeak = e.sessions
	}
	return sent
}

// OnReceive classifies an inbound control message and updates engine
// state. hdr must already be parsed (phase 1's ParseMessageHeader);
// payload is the raw bytes AFTER the 12-byte header.
//
// Side effects depend on classification (see Classification docs). The
// returned ReceiveResult.NewSends is populated when this receive
// advanced peerNr enough to open the send window.
func (e *ReliableEngine) OnReceive(hdr MessageHeader, payload []byte, now time.Time) ReceiveResult {
	// RFC 2661 Section 3.1: "In data messages, Nr is reserved and, if
	// present (as indicated by the S-bit), MUST be ignored upon
	// receipt." The early return leaves nextRecvSeq, the rtms queue and
	// the send window untouched, so the data message's Nr changes no
	// reliable-delivery state. Phase 3 should not route data messages
	// here, but defend in depth.
	if !hdr.IsControl {
		return ReceiveResult{Class: ClassDataMessage}
	}

	if e.acknowledgesUnsent(hdr) {
		return ReceiveResult{Class: ClassDiscarded}
	}

	// Process Nr: clear acknowledged entries from the rtms queue. This
	// applies to EVERY control message, including duplicates and ZLBs,
	// because Nr is advisory across the whole control channel.
	acked := e.processNr(hdr.Nr)

	// If any entries were cleared, the window may have grown. Drain
	// queued sends.
	var newSends [][]byte
	if acked > 0 {
		if len(e.rtmsQueue) == 0 {
			// All outstanding acked -- stop the retransmit timer.
			e.deadline = time.Time{}
			e.attempts = 0
			e.rtimeout = e.cfg.RTimeout
		} else {
			// Partial ack -- reset timer to initial for remaining entries.
			e.deadline = now.Add(e.cfg.RTimeout)
			e.attempts = 0
			e.rtimeout = e.cfg.RTimeout
		}
		newSends = e.drainSendQueue(now)
	}

	// Is this a ZLB? A control message with payload length 0 is a ZLB
	// acknowledgment. ZLBs do not consume Ns (RFC 2661 S5.8 line 2556-2557
	// "Ns is not incremented after a ZLB message is sent"), so we do
	// not compare against nextRecvSeq.
	if len(payload) == 0 {
		return ReceiveResult{Class: ClassZLB, NewSends: newSends, Acked: acked}
	}

	// Non-ZLB control message: classify by Ns vs nextRecvSeq.
	if hdr.Ns == e.nextRecvSeq {
		// In order.
		entry := e.makeRecvEntry(hdr.Ns, hdr.SessionID, payload)
		e.nextRecvSeq++
		e.needsZLB = true
		delivered := []RecvEntry{entry}
		// Drain any consecutive reorder-queued messages. Each carries the
		// Session ID from its OWN header (reorderEntry.sessionID): the FSM
		// routes session-scoped messages on RecvEntry.SessionID, and Session
		// ID 0 is reserved, so substituting 0 here would silently drop every
		// gap-filled ICCN / ICRP / OCCN / OCRP / CDN / WEN / SLI.
		for _, r := range e.reorder.popInOrder(e.nextRecvSeq) {
			delivered = append(delivered, e.makeRecvEntry(r.ns, r.sessionID, r.payload))
			e.nextRecvSeq++
		}
		return ReceiveResult{Class: ClassDelivered, Delivered: delivered, NewSends: newSends, Acked: acked}
	}
	if seqBefore(hdr.Ns, e.nextRecvSeq) {
		// Duplicate. MUST ACK per RFC 2661 S5.8 line 2550.
		e.needsZLB = true
		return ReceiveResult{Class: ClassDuplicate, NewSends: newSends, Acked: acked}
	}
	// Out of order: hdr.Ns > nextRecvSeq in sequence terms.
	// Try to queue; if beyond window, discard.
	if e.reorder.store(hdr.Ns, hdr.SessionID, e.nextRecvSeq, payload) {
		return ReceiveResult{Class: ClassReorderQueued, NewSends: newSends, Acked: acked}
	}
	return ReceiveResult{Class: ClassDiscarded, NewSends: newSends, Acked: acked}
}

// acknowledgesUnsent reports whether the Nr of hdr acknowledges a message the
// engine never sent. Such a message is discarded whole: taking its Nr would drop
// every message in flight, and the peer's true Nr would then read as old.
//
// RFC 2661 Section 5.8: "Nr, is used to acknowledge messages received".
func (e *ReliableEngine) acknowledgesUnsent(hdr MessageHeader) bool {
	return seqBefore(e.nextSendSeq, hdr.Nr)
}

// expects reports whether hdr is the message the engine delivers next.
func (e *ReliableEngine) expects(hdr MessageHeader) bool {
	if e.acknowledgesUnsent(hdr) {
		return false
	}
	return hdr.Ns == e.nextRecvSeq
}

// processNr removes rtms_queue entries acknowledged by the peer's Nr,
// and drives CWND growth. Returns the number of entries removed.
//
// Each freed rtmsEntry's bytes reference is returned to the engine's
// slab pool (cap matches `reliableSlabSize`, so `bufs.Put` accepts it)
// and then the backing-array slot is cleared before the slice header
// advances so the pool-owned memory is not also retained via the
// backing-array root.
func (e *ReliableEngine) processNr(nr uint16) int {
	// Nr is "next expected from peer", i.e., every Ns < nr is acked.
	// Only advance peerNr if the new nr is newer.
	if !seqBefore(e.peerNr, nr) {
		return 0
	}
	e.peerNr = nr

	n := 0
	for len(e.rtmsQueue) > 0 && seqBefore(e.rtmsQueue[0].ns, nr) {
		e.bufs.Put(e.rtmsQueue[0].bytes)
		e.rtmsQueue[0] = rtmsEntry{}
		e.rtmsQueue = e.rtmsQueue[1:]
		e.win.onAck()
		n++
	}
	return n
}

// makeRecvEntry extracts the Message Type from the first AVP (RFC 2661
// S4.4.1: "The Message Type AVP MUST be the first AVP in a message,
// immediately following the control message header") and returns a
// RecvEntry. The payload reference is NOT copied -- the caller (phase 3)
// must process it before calling another engine method that might reuse
// the buffer.
//
// A body that does not open with a well-formed Message Type AVP sets
// Malformed and leaves MessageType at zero, which is what the dispatcher
// reads. Reading the two octets at AVPHeaderLen unconditionally, as this
// did until 2026-09-20, routed such a message on whatever the first AVP
// happened to hold and dropped a body under 8 octets on message type 0.
func (e *ReliableEngine) makeRecvEntry(ns, sessionID uint16, payload []byte) RecvEntry {
	entry := RecvEntry{Ns: ns, SessionID: sessionID, Payload: payload}
	iter := NewAVPIterator(payload)
	vendorID, attrType, flags, value, ok := iter.Next()
	if !ok {
		entry.Malformed = true
		return entry
	}
	if vendorID != 0 || attrType != AVPMessageType {
		entry.Malformed = true
		return entry
	}
	// RFC 2661 Section 4.4.1: "This AVP may not be hidden (the H-bit
	// MUST be 0)." Ciphertext must never select a message handler.
	if flags&FlagHidden != 0 {
		entry.Malformed = true
		return entry
	}
	// RFC 2661 S4.4.1: "The Message Type is a 2 octet unsigned integer" and
	// "The Length of this AVP is 8", so any other value length is malformed.
	if len(value) != 2 {
		entry.Malformed = true
		return entry
	}
	entry.MessageType = binary.BigEndian.Uint16(value)
	entry.MessageTypeMandatory = flags&FlagMandatory != 0
	return entry
}

// UpdatePeerRWS notifies the engine that the peer's Receive Window Size
// AVP has been parsed from an inbound message. Subsequent send gating
// uses the new cap. Returns any newly-sendable queued messages.
func (e *ReliableEngine) UpdatePeerRWS(size uint16, now time.Time) [][]byte {
	e.win.updatePeerRWS(size)
	return e.drainSendQueue(now)
}

// Tick processes retransmit deadlines. If now is past the current
// deadline and the rtms_queue is non-empty, every outstanding message
// is retransmitted (Nr rewritten to current nextRecvSeq, deadline
// doubled up to rtimeoutCap). If the attempt counter reaches
// maxRetransmit, TeardownRequired is returned.
func (e *ReliableEngine) Tick(now time.Time) TickResult {
	if e.deadline.IsZero() || now.Before(e.deadline) || len(e.rtmsQueue) == 0 {
		return TickResult{}
	}

	e.attempts++
	if e.attempts > e.maxRetransmit {
		// Nothing is sent again, so no tick is due for it. A deadline left in the
		// past would call Tick without a pause until the retention ends.
		e.deadline = time.Time{}
		return TickResult{TeardownRequired: true}
	}

	// Rewrite Nr in each outstanding message's bytes (offset 10-11 of
	// the 12-byte control header). RFC 2661 S5.8 line 2589-2590: "Nr
	// value MUST be updated with the sequence number of the next
	// expected message".
	retrans := make([][]byte, 0, len(e.rtmsQueue))
	for i := range e.rtmsQueue {
		binary.BigEndian.PutUint16(e.rtmsQueue[i].bytes[10:12], e.nextRecvSeq)
		retrans = append(retrans, e.rtmsQueue[i].bytes)
	}

	// Congestion signal: halve SSTHRESH, reset CWND per Appendix A.
	e.win.onRetransmit()

	// Double the timeout for the next expiry, capped.
	e.rtimeout *= 2
	if e.rtimeout > e.rtimeoutCap {
		e.rtimeout = e.rtimeoutCap
	}
	e.deadline = now.Add(e.rtimeout)

	return TickResult{Retransmits: retrans}
}

// NextDeadline returns the earliest retransmit deadline, or a zero Time
// if the rtms_queue is empty. Phase 3 aggregates this across all
// tunnels in its global min-heap.
func (e *ReliableEngine) NextDeadline() time.Time {
	return e.deadline
}

// NeedsZLB reports whether there is a pending acknowledgment that has
// not yet been piggybacked on an outbound message. Phase 3 should call
// BuildZLB when no outbound control message is due.
func (e *ReliableEngine) NeedsZLB() bool {
	return e.needsZLB
}

// BuildZLB writes a 12-byte Zero-Length Body ACK into buf at off. The
// ZLB carries the current nextSendSeq (NOT incremented -- RFC 2661
// S5.8 line 2556-2557) and nextRecvSeq. Returns ControlHeaderLen.
// Clears the needsZLB flag.
//
// Callers MUST ensure buf has at least ControlHeaderLen bytes available
// at off.
func (e *ReliableEngine) BuildZLB(buf []byte, off int) int {
	WriteControlHeader(buf, off, ControlHeaderLen, e.cfg.PeerTunnelID, 0, e.nextSendSeq, e.nextRecvSeq)
	e.needsZLB = false
	return ControlHeaderLen
}

// Close transitions the engine to the closed state. Subsequent Enqueue
// calls return ErrEngineClosed. The engine continues to handle
// OnReceive for duplicate StopCCN retransmits and BuildZLB for their
// acknowledgments until Expired(now) returns true.
//
// RFC 2661 S5.8 line 2602-2605: "the state and reliable delivery
// mechanisms MUST be maintained and operated for the full retransmission
// interval after the final message exchange has occurred".
func (e *ReliableEngine) Close(now time.Time) {
	if e.closed {
		return
	}
	e.closed = true
	e.closedAt = now
}

// Expired reports whether the post-teardown retention period has
// elapsed. Before Close returns false; after Close, returns true once
// now is at least retentionDuration past closedAt.
func (e *ReliableEngine) Expired(now time.Time) bool {
	if !e.closed {
		return false
	}
	return now.Sub(e.closedAt) >= e.retention
}

// RetentionEnd answers when Expired turns true, or the zero time before Close.
func (e *ReliableEngine) RetentionEnd() time.Time {
	if !e.closed {
		return time.Time{}
	}
	return e.closedAt.Add(e.retention)
}

// setPeerTunnelID records the tunnel ID the peer assigned for this tunnel,
// learned from the Assigned Tunnel ID AVP in the peer's SCCRP. From this
// point every outbound header carries it in the TunnelID field. Called by
// the initiator FSM (handleSCCRP) exactly once, before the first message is
// enqueued after SCCRP; an initiated tunnel sends its SCCRQ with
// PeerTunnelID=0 (the peer has no tunnel yet) and adopts the real value here.
//
// Caller MUST be the reactor goroutine that owns this engine (same
// single-owner contract as every other engine method); no internal lock.
func (e *ReliableEngine) setPeerTunnelID(peerTID uint16) { e.cfg.PeerTunnelID = peerTID }

// Outstanding reports the number of unacknowledged messages in flight.
// Exposed for observability (phase 3 logging / metrics).
func (e *ReliableEngine) Outstanding() int { return len(e.rtmsQueue) }

// CWND reports the current congestion window. Exposed for observability.
func (e *ReliableEngine) CWND() uint16 { return e.win.cwnd }

// SSTHRESH reports the current slow-start threshold. Exposed for
// observability.
func (e *ReliableEngine) SSTHRESH() uint16 { return e.win.ssthresh }
