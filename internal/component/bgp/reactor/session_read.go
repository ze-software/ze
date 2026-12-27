// Design: docs/architecture/core-design.md — BGP message read loop
// RFC: standards/rfc/short/rfc7606.md — UPDATE error handling before plugin dispatch
// Overview: session.go — BGP session struct and lifecycle
// Related: session_write.go — wire write primitives and Send* methods
// Related: session_connection.go — session connect, accept, teardown
// Related: session_prefix.go — prefix limit check before plugin delivery

package reactor

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/wireu"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/badpacket"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/source"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ReadAndProcess reads and processes a single message.
// Exposed for testing.
func (s *Session) ReadAndProcess() error {
	// Capture conn + bufReader atomically. connectionEstablished writes
	// both under s.mu.Lock(); readers MUST take s.mu.RLock() to get a
	// consistent view. Without capturing bufReader here, the direct field
	// read inside readAndProcessMessage would race the locked write in
	// connectionEstablished.
	s.mu.RLock()
	conn := s.conn
	bufReader := s.bufReader
	s.mu.RUnlock()

	if conn == nil {
		return ErrNotConnected
	}

	// Set read deadline.
	_ = conn.SetReadDeadline(s.clock.Now().Add(5 * time.Second))

	return s.readAndProcessMessage(conn, bufReader)
}

// readAndProcessMessage reads a message from the connection and processes it.
// Uses clean get/return pool pattern for buffer lifecycle.
//
// bufReader is passed as a parameter rather than read from s.bufReader so
// that the caller captures conn + bufReader together under a single RLock,
// making them a consistent pair relative to connectionEstablished's locked
// write. Reading s.bufReader directly here would be a data race with the
// locked write in session_connection.go.
func (s *Session) readAndProcessMessage(conn net.Conn, bufReader *bufio.Reader) error {
	frame, err := s.readFrame(conn, bufReader)
	if err != nil {
		return err
	}
	return s.dispatchFrame(frame)
}

func (s *Session) readFrame(conn net.Conn, bufReader *bufio.Reader) (receivedFrame, error) {
	// Get buffer from multiplexer.
	buf := s.getReadBuffer()
	if buf.Buf == nil {
		return receivedFrame{}, errReadBufferExhaustedPoolAtMaximum
	}

	// The constructor owns its handle until it transfers a complete frame.
	// Validation failure or panic returns it here.
	transferred := false
	defer func() {
		if !transferred {
			s.returnReadBuffer(buf)
		}
	}()

	// Read header -- through bufio.Reader to batch kernel read syscalls.
	_, err := io.ReadFull(bufReader, buf.Buf[:message.HeaderLen])
	if err != nil {
		return receivedFrame{}, s.headerReadFailed(err)
	}

	if s.onRead != nil {
		s.onRead()
	}

	hdr, err := message.ParseHeader(buf.Buf[:message.HeaderLen])
	if err != nil {
		badpacket.Record("bgp", s.settings.Address.String(), "HEADER", "header-error", err.Error(), buf.Buf[:message.HeaderLen])
		// RFC 4271 Section 6.1 and Section 8.2.2 (Event 21)
		s.notifyHeaderErr(conn, buf.Buf[:message.HeaderLen], err)
		s.logFSMEvent(fsm.EventBGPHeaderErr)
		s.closeConn()
		return receivedFrame{}, fmt.Errorf("parse header: %w", err)
	}

	// RFC 8654 Section 6: "For all messages except for OPEN and KEEPALIVE
	// messages, if the receiver has advertised the BGP Extended Message
	// Capability, this document raises that limit to 65,535."
	if err := hdr.ValidateLengthWithMax(s.extendedMessage); err != nil {
		badpacket.Record("bgp", s.settings.Address.String(), "HEADER", "header-error", err.Error(), buf.Buf[:message.HeaderLen])
		// RFC 8654 Section 5: Send NOTIFICATION with Bad Message Length.
		var lengthBuf [2]byte
		binary.BigEndian.PutUint16(lengthBuf[:], hdr.Length)
		s.logNotifyErr(conn,
			message.NotifyMessageHeader,
			message.NotifyHeaderBadLength,
			lengthBuf[:],
		)
		s.logFSMEvent(fsm.EventBGPHeaderErr)
		s.closeConn()
		return receivedFrame{}, fmt.Errorf("message length %d exceeds max for %s: %w", hdr.Length, hdr.Type, err)
	}

	// Read body
	bodyLen := int(hdr.Length) - message.HeaderLen
	if bodyLen > 0 {
		_, err = io.ReadFull(bufReader, buf.Buf[message.HeaderLen:hdr.Length])
		if err != nil {
			return receivedFrame{}, fmt.Errorf("read body: %w", err)
		}
	}

	s.observeReceivedFrame(hdr.Type, buf.Buf[:hdr.Length])

	transferred = true
	return receivedFrame{header: hdr, buffer: buf}, nil
}

// headerReadFailed handles err, a failed read of a message header, and answers
// the error the read loop returns. The first reader to meet the error MUST call
// it, because a socket reports a pending error once and end-of-file after it.
func (s *Session) headerReadFailed(err error) error {
	// Handle connection close: EOF or connection reset by peer.
	// Clean close does not increment wireReadErrors (not an error).
	closed := errors.Is(err, io.EOF)
	if isConnectionReset(err) {
		closed = true
	}
	if closed {
		s.handleConnectionClose()
		return ErrConnectionClosed
	}
	// Actual read error (timeout, network failure): count it.
	if s.prefixMetrics != nil {
		s.prefixMetrics.wireReadErrors.With(s.addrLabel, s.networkInstanceLabel()).Inc()
	}
	return err
}

// observeReceivedFrame tees only complete original frames. Pre-read buffered
// receipts call it once on installation; candidate tokens already observed by
// readFrame MUST NOT call it again when selected.
func (s *Session) observeReceivedFrame(kind msgtype.MessageType, wire []byte) {
	if len(wire) == 0 {
		return
	}
	s.wireMessages.received.Add(1)
	s.sessionMessages.addReceived(kind)
	if s.peerWireMessages != nil {
		s.peerWireMessages.received.Add(1)
	}
	s.teeCapture(uint8(kind), wire)
	s.observeReceivedWire(wire)
	if s.prefixMetrics != nil {
		s.prefixMetrics.wireBytesRecv.With(s.addrLabel, s.networkInstanceLabel()).Add(float64(len(wire)))
	}
}

// receivedFrame owns one complete original packet. The caller MUST dispatch
// it or return its handle. Only readFrame constructs one; all TCP ingress uses
// its header validation, capture tee and original-wire observation.
// It transfers by value so a complete read needs no separate heap wrapper.
type receivedFrame struct {
	header message.Header
	buffer BufHandle
}

func (f *receivedFrame) body() []byte { return f.buffer.Buf[message.HeaderLen:f.header.Length] }
func (f *receivedFrame) wire() []byte { return f.buffer.Buf[:f.header.Length] }

func (s *Session) dispatchFrame(frame receivedFrame) error {
	kept := false
	frameLen := int(frame.header.Length)
	defer s.finishReadBuffer(frame.buffer, &frameLen, &kept)
	if err := s.beginFrameAdmission(frame.header.Type == msgtype.TypeUPDATE); err != nil {
		return err
	}
	defer s.endAdmission()
	err, owned := s.processMessage(&frame.header, frame.body(), frame.buffer)
	kept = owned
	return err
}

// transferredReadBufferPanic carries the callback's ownership result when a
// panic prevents its normal bool return. Only the callback that adopted the
// exact buffer constructs it. The read owner MUST unwrap and re-panic its
// original cause; this receipt never turns a failed publication into success.
type transferredReadBufferPanic struct {
	cause  any
	buffer BufHandle
}

// finishReadBuffer is deferred by every selected read-buffer owner, including
// the coalesced synthetic body. Its kept and frameLen pointers belong to that
// read call so defers installed before the header is read see the final frame
// length without heap-allocating on the happy path.
// A callback can already have adopted (and aborted) this buffer when it panics;
// returning or reading it here would touch a slot owned by an active forward.
func (s *Session) finishReadBuffer(buf BufHandle, frameLen *int, kept *bool) {
	cause := recover()
	if transferred, ok := cause.(transferredReadBufferPanic); ok {
		if len(buf.Buf) > 0 {
			if len(transferred.buffer.Buf) > 0 {
				if &buf.Buf[0] == &transferred.buffer.Buf[0] {
					*kept = true
					s.panicFrameSuppressed.Store(true)
				}
			}
		}
		cause = transferred.cause
	}
	if cause != nil {
		if !*kept {
			// Owned exclusively by the read goroutine; copy BEFORE returnReadBuffer
			// recycles or memguard.Poisons the slot. Never reads transferred buffers.
			s.capturePanicFrame(buf.Buf, frameLen)
		}
	}
	if !*kept {
		s.returnReadBuffer(buf)
	}
	if cause != nil {
		panic(cause)
	}
}

// capturePanicFrame detaches up to badpacket.MaxPayloadBytes from an owned read
// buffer during a panic unwind so describeRead can hand it to taskguard.
// Uses CompareAndSwap(nil, ...) so an inner flushCoalesce panic frame is not
// overwritten by an outer readAndProcessCoalesced defer, and honors
// panicFrameSuppressed so an outer defer never misattributes an unrelated frame
// after an inner transferredReadBufferPanic.
func (s *Session) capturePanicFrame(buf []byte, frameLen *int) {
	if s.panicFrameSuppressed.Load() {
		return
	}
	if frameLen == nil {
		return
	}
	if *frameLen <= 0 {
		return
	}
	if len(buf) == 0 {
		return
	}
	if s.panicFrame.Load() != nil {
		return
	}
	n := min(*frameLen, len(buf))
	if copied := badpacket.CopyBounded(buf[:n]); len(copied) > 0 {
		s.panicFrame.CompareAndSwap(nil, &copied)
	}
}

// readBufferRecheck bounds one wait of awaitReadBuffer. A Return to the
// session's own pool wakes it at once, but capacity also comes back without
// one: auto-sizing raises the byte budget (updateBufMuxBudget), and the other
// multiplexer's collapse releases budget bytes. The wait retries Get at least
// this often so neither leaves a reader asleep.
const readBufferRecheck = 100 * time.Millisecond

// awaitReadBuffer blocks the read loop until the session's read pool can hand
// out a buffer, the session closes (stop), or ctx ends. It is backpressure:
// the connection is not read meanwhile, so the peer's TCP window fills and
// the peer slows down. The buffers come back as the forward workers write
// what holds them (queued forwards, staged recovery keys) and as plugins
// release cached UPDATEs.
//
// The wait has no bound of its own and sends nothing to the peer. FRR's read
// path does the same on a full input queue (bgp_io.c bgp_process_reads logs
// "Peer Input-Queue is full" and re-arms the read), and RFC 4486 Section 4
// makes the Cease / Out of Resources a speaker that decides to reset "MAY"
// send, not a duty. The session ends during the wait only as any session
// ends: it closes, or its hold timer expires and the OnHoldTimerExpires
// callback (session.go) tears it down under RFC 4271 Section 8.2.2, Event 10,
// which closes stop. With a hold time of zero no hold timer runs, and the
// session waits as long as it stays open.
//
// The first wait of an episode logs a warning; the loop logs the resume.
// Called only by the connection's current read goroutine (Run or the private
// incoming reader).
func (s *Session) awaitReadBuffer(ctx context.Context, stop <-chan struct{}) error {
	pool := bufMuxStd
	if s.extendedMessage {
		pool = bufMuxExt
	}
	if !s.readBufferStarved.Swap(true) {
		total, used := combinedBufMuxStats()
		sessionLogger().Warn("session read paused: the read buffer pool is at its byte budget",
			"code", codeDoctorBGPReadPaused,
			"peer", s.settings.Address,
			"reason", "every buffer is held by a forward or a cached UPDATE not yet written",
			"pool-bytes", total, "pool-bytes-in-use", used,
			"effect", "the session waits and reads again as soon as a buffer is returned; "+
				"meanwhile the peer is held back by TCP, and if the hold timer runs out first "+
				"the session ends with Hold Timer Expired",
			"fix", readBufferPoolFix())
	}

	// No iteration bound, by design: the loop ends on a buffer, stop or ctx.
	for {
		// The channel is taken before Get, so a Return between the two wakes us.
		freed := pool.freed()
		probe := pool.Get()
		if probe.Buf != nil {
			pool.Return(probe)
			return nil
		}
		timer := s.clock.NewTimer(readBufferRecheck)
		select {
		case <-freed:
		case <-timer.C():
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-stop:
			timer.Stop()
			if reason := s.closeReason.Load(); reason != nil {
				return *reason
			}
			return ErrConnectionClosed
		}
		timer.Stop()
	}
}

// readBufferPoolFix names the config leaf that sizes the read buffer pool.
// An explicit forward-pool-max-bytes is the budget itself; without one the
// reactor auto-sizes the budget from the peers' prefix maximums and adds
// forward-pool-headroom (reactor.go, the weight tracker callback).
func readBufferPoolFix() string {
	if env.GetInt64("ze.fwd.pool.maxbytes", 0) > 0 {
		return "raise environment reactor forward-pool-max-bytes (env ze.fwd.pool.maxbytes), " +
			"or remove it to let the pool auto-size"
	}
	return "the pool is auto-sized from the peers' prefix maximums: raise environment reactor " +
		"forward-pool-headroom (env ze.fwd.pool.headroom), or set environment reactor " +
		"forward-pool-max-bytes (env ze.fwd.pool.maxbytes) above pool-bytes"
}

// notifyHeaderErr sends the NOTIFICATION for a message header that ParseHeader
// refused. header is the 19 octets read from the wire. Both read paths
// (readAndProcessMessage and the coalescing reader) call it before they fire
// Event 21 and close the connection, in every state that reads a header.
//
// RFC 4271 Section 6.1: "All errors detected while processing the Message
// Header MUST be indicated by sending the NOTIFICATION message with the Error
// Code Message Header Error."
// RFC 4271 Section 8.2.2 (OpenSent, Event 21): "sends a NOTIFICATION message
// with the appropriate error code".
func (s *Session) notifyHeaderErr(conn net.Conn, header []byte, err error) {
	if errors.Is(err, message.ErrInvalidMarker) {
		// RFC 4271 Section 6.1: "If the Marker field of the message header is
		// not as expected, then a synchronization error has occurred and the
		// Error Subcode MUST be set to Connection Not Synchronized."
		s.logNotifyErr(conn, message.NotifyMessageHeader, message.NotifyHeaderConnectionNotSync, nil)
		return
	}
	if errors.Is(err, message.ErrInvalidLength) {
		// RFC 4271 Section 6.1: "if the Length field of the message header is
		// less than 19 ... then the Error Subcode MUST be set to Bad Message
		// Length. The Data field MUST contain the erroneous Length field."
		s.logNotifyErr(conn, message.NotifyMessageHeader, message.NotifyHeaderBadLength, header[16:18])
		return
	}
	// ParseHeader returns no other error for a full 19-octet header. Should it
	// gain one, the peer is still told: RFC 4271 Section 6: "If no Error Subcode
	// is specified, then a zero MUST be used."
	s.logNotifyErr(conn, message.NotifyMessageHeader, 0, nil)
}

// processMessage handles a received BGP message.
// Returns (error, kept) where kept indicates if callback took buffer ownership.
func (s *Session) processMessage(hdr *message.Header, body []byte, buf BufHandle) (error, bool) {
	// The read task's boundary names this type in its report: describeRead.
	s.receivedType = hdr.Type
	var validation rfc7606Validation
	if hdr.Type == msgtype.TypeUPDATE {
		// RFC 4271 Sections 8.2.2 and 9: an UPDATE before Established
		// cannot reach consumers. Resolve that admission here: a timer may
		// change the state before dispatch, but cannot turn this rejected
		// message into an unclassified UPDATE handed to enforcement.
		if updateIsUnexpected(s.fsm.State()) {
			return s.fsmMessageEvent(fsm.EventUpdateMsg, msgtype.TypeUPDATE), false
		}
		// RFC 7606 Sections 3 and 5.3: classify the original message once.
		validation = s.classifyRFC7606(body)
		s.prepareRFC7606FirstAS(body, &validation)
	}
	return s.processValidatedMessage(hdr, body, buf, &validation)
}

// processValidatedMessage dispatches a message whose UPDATE classification is
// already available. UPDATE admission is settled before entering this function;
// non-UPDATE messages do not use the classification.
// RFC 7606 Section 2: "the UPDATE message containing the path attribute in
// question MUST be treated as though all contained routes had been withdrawn".
func (s *Session) processValidatedMessage(hdr *message.Header, body []byte, buf BufHandle, validation *rfc7606Validation) (error, bool) {
	// Set again here: flushCoalesce dispatches a held UPDATE straight to this
	// function while the message that triggered the flush is another type.
	s.receivedType = hdr.Type
	s.mu.RLock()
	ctxID := s.recvCtxID
	sourceID := s.sourceID
	s.mu.RUnlock()

	// For UPDATE: create WireUpdate once, use for callback and handler
	var wireUpdate *wireu.WireUpdate
	// The receive ceiling's journal for this UPDATE, nil when no family is
	// limited. Rolled back if the prefix limits drop the UPDATE, reported if it
	// is delivered, released either way.
	var pathsLimitAdmitted *pathsLimitChanges
	if hdr.Type == msgtype.TypeUPDATE {
		// Empty in every shipped build; a ze_le build panics here on demand
		// (session_panic_inject_le.go), inside the read task's boundary. Here
		// and not in processMessage, because the coalescing reader hands a
		// plain announcement straight to this function: every received UPDATE
		// reaches this line, on either reader.
		injectReadPanic(s.settings.Address)
		wireUpdate = wireu.NewWireUpdate(body, ctxID)
		wireUpdate.SetSourceID(sourceID)
		receivedUpdate := wireUpdate

		// RFC 7606: Validate BEFORE dispatching to plugins.
		// Enforcement must happen before callback so malformed UPDATEs
		// are never delivered to plugins as valid routes.
		// applyRFC7606 returns the UPDATE already rewritten for attribute-discard
		// (attributes tombstoned); treat-as-withdraw synthesis is handled below because it
		// is negotiation-aware and may produce more than one UPDATE.
		var err error
		var action message.RFC7606Action
		wireUpdate, action, err = s.applyRFC7606(wireUpdate, validation)
		if err != nil {
			s.recordMalformedAction(action)
			// session-reset: error propagated, no dispatch
			return err, false
		}
		// A withdrawal holds no AS number, so a withdraw-only body is already in the
		// four-octet form the AS4 collapse gives every other UPDATE leaving ingest, and
		// it carries that form's context, which keeps the NLRI framing for ADD-PATH: an
		// export member reading as-path refuses a two-octet one
		// (docs/architecture/edge-cases/as4.md, "Where it runs").
		//
		// It is derived only where a withdraw-only body exists, here and in the
		// treat-as-withdraw branch below: on a two-octet session the derivation
		// copies the receive context's maps, which a plain announcement must not
		// pay for on every UPDATE.
		var typedWithdrawCtxID bgpctx.ContextID
		if len(validation.typedWithdrawBodies) != 0 {
			typedWithdrawCtxID = fwdContextIDWithASN4(wireUpdate.SourceCtxID(), true)
		}
		for _, extra := range validation.typedWithdrawBodies {
			// RFC 7606 Section 2 treat-as-withdraw for malformed typed NLRIs, carried
			// in withdraw-only UPDATEs because this one already holds an
			// MP_UNREACH_NLRI (Section 3(g)) or would pass the message limit.
			// Dispatched like the treat-as-withdraw extra bodies below: a fresh heap
			// body under the noPoolBufID sentinel, so the forward cache finds it and
			// eviction frees no pool slot. Its withdrawals reach the receive ceiling
			// and the prefix accounting before it is delivered, final whatever
			// happens to the primary body.
			s.deliverWithdrawOnlyBody(extra, typedWithdrawCtxID, wireUpdate.SourceID(), ctxID)
		}

		observedAction := action
		if action < message.RFC7606ActionTreatAsWithdraw && s.invalidReceiveNextHop(wireUpdate) {
			observedAction = message.RFC7606ActionTreatAsWithdraw
			// RFC 4271 Section 6.3: "the error SHOULD be logged", "the route
			// SHOULD be ignored" and "the connection SHOULD NOT be closed".
			// Withdraw a replaced announcement so an earlier route cannot
			// remain usable.
			s.logIgnoredNextHopRoute(wireUpdate)
			wireUpdate = s.withdrawLegacyAnnouncements(wireUpdate)
			s.rfc7606Diagnostics("invalid-next-hop", receivedUpdate,
				uint8(attribute.AttrNextHop), "NEXT_HOP is local or outside the directly connected subnets")
		}
		var lateAttributeError string
		if action < message.RFC7606ActionTreatAsWithdraw {
			// Draft ASPA verification -28 Section 5 requires the reconstructed
			// AS_PATH. First finish raw-wire error handling, including AS 0 and
			// AS4 attribute discards, then compare the canonical neighbor AS.
			// An AS_TRANS peer on a two-octet session is compared on the AS_PATH
			// as received instead (firstASOnWire), which leaves the reconstructed
			// path's first AS unconfirmed: ASPA verification performs that
			// neighbor-AS step itself for an AS_TRANS peer.
			collapsed, collapseErr := s.collapseASPathFamily(wireUpdate, validation)
			if collapseErr != nil {
				sessionLogger().Error("cannot reconcile received AS path",
					"code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()),
					"peer", s.settings.Address, "error", collapseErr)
				lateAttributeError = "AS_PATH cannot be reconciled: " + collapseErr.Error()
			} else {
				wire := wireUpdate
				wireUpdate = collapsed
				if !validation.firstASChecked && s.firstASMismatch(wire, wireUpdate) {
					lateAttributeError = "AS_PATH first AS does not match the neighbor AS"
				}
			}
		}
		if lateAttributeError != "" {
			// RFC 7606 Section 5.2 applies to errors found after raw-wire
			// validation too. Use original reachability before any synthesis;
			// an empty MP_REACH must not become a false End-of-RIB.
			action, err = s.rfc7606LateAttributeError(receivedUpdate, validation,
				uint8(attribute.AttrASPath), lateAttributeError)
			if err != nil {
				s.recordMalformedAction(action)
				return err, false
			}
		}

		s.recordValidationAction(max(action, observedAction), validation)

		if action == message.RFC7606ActionTreatAsWithdraw {
			// RFC 7606 Section 2: "MUST be handled as though all of the routes contained in
			// an UPDATE message ... had been withdrawn". Turn the announced routes into
			// withdrawals so the malformed UPDATE removes them from the Adj-RIB-In instead of
			// leaving a previously-announced prefix installed and stale. Synthesis is
			// negotiation-aware (D-5) and splits two MP families across two UPDATEs (RFC 7606
			// Section 3.g: one MP_UNREACH per UPDATE; D-8).
			//
			// This branch used to return here without dispatching. That is NOT
			// treat-as-withdraw: the re-announced prefix kept its old entry and went stale.
			// RFC 4271 Section 8.2.2 Event 27 (UpdateMsg) is still satisfied: the primary
			// rides the normal path, whose FSM handler restarts the HoldTimer.
			bodies := message.SynthesizeWithdrawFamilies(wireUpdate.Payload(), s.mpFamilyDispatchable, s.mpAddPathReceiveWire)
			if len(bodies) == 0 {
				// Nothing left to withdraw: an UPDATE whose only routes belong to a
				// non-negotiated MP family (RFC 7606 Section 3.j: nothing is installed to
				// remove) is dropped exactly as before treat-as-withdraw dispatch existed --
				// no NOTIFICATION, no teardown (D-5). The FSM handler still restarts the
				// HoldTimer per RFC 4271 Section 8.2.2 Event 27.
				s.logFSMEvent(fsm.EventUpdateMsg)
				return nil, false
			}
			// The primary body rides the unchanged normal dispatch path below (sourceID and
			// the context's NLRI framing preserved so ADD-PATH decoding in the RIB is
			// unaffected, D-6). Like the typed NLRI withdrawals above, it carries the
			// four-octet context of a withdrawal: it holds no AS number.
			withdrawCtxID := fwdContextIDWithASN4(wireUpdate.SourceCtxID(), true)
			primary := wireu.NewWireUpdate(bodies[0], withdrawCtxID)
			primary.SetSourceID(wireUpdate.SourceID())
			// Each further MP family rides its own withdraw-only UPDATE. It carries a
			// non-pool BufHandle (noPoolBufID sentinel) over its own heap-allocated body so
			// the receive path enters it in the recentUpdates forward cache exactly like the
			// primary (reactor_notify.go: the cache gate requires buf.Buf != nil). A route
			// server forwarding this body -- the reactor RS fast path, or the rs plugin's
			// ForwardCached -> ForwardUpdatesDirect -- then finds its cache entry instead of
			// missing it, which would log a false "BUG: ForwardUpdatesDirect: msgID missing
			// from cache" and silently drop the second family's withdrawal (D-8).
			//
			// Ownership: buildWithdrawBody makes each body a fresh allocation, never a slice
			// into the session pool buffer, so it cannot alias the primary's buffer. The
			// sentinel makes cache eviction's returnReadBuffer a no-op (the body is GC-owned,
			// not a pool slot), so there is no double-free and no pool slot is consumed (D-7).
			//
			// Each further body's withdrawals reach the prefix accounting before it is
			// delivered, as they reach the receive ceiling: its routes leave the
			// family's received route set, final whatever happens to the primary body.
			for _, extra := range bodies[1:] {
				s.deliverWithdrawOnlyBody(extra, withdrawCtxID, wireUpdate.SourceID(), ctxID)
			}
			wireUpdate = primary
		} else {
			// RFC 7606 Section 6 diagnostics precede RFC 4271 Section 9's
			// Partial stamping: an error must retain what the peer sent.
			wireUpdate = s.publishBase(wireUpdate)
		}
		// RFC 8097 Section 2: enforce EBGP default drop, Reserved ignore,
		// multi-instance greatest-value selection, and >2 discard + log.
		wireUpdate = s.sanitizeOriginValidationState(wireUpdate)

		// ActionNone or ActionAttributeDiscard: continue to dispatch.
		// For attribute-discard, the malformed attributes are logged but the
		// UPDATE is still dispatched — the attribute bytes are still present
		// in the wire format, but plugins receiving this UPDATE should not
		// rely on the discarded attribute values for route selection.
		//
		// Loop detection (RFC 4271 S9, RFC 4456 S8) runs as an ingress filter
		// in the reactor's message receiver callback (plugins/loop package).
		famDrop, famErr := s.validateUpdateFamilies(wireUpdate.Payload())
		if famErr != nil {
			if errors.Is(famErr, ErrFamilyNotNegotiated) {
				s.mu.RLock()
				conn := s.conn
				s.mu.RUnlock()

				// RFC 4760 Section 7: "The session SHOULD be terminated with the
				// Notification message code/subcode indicating 'UPDATE Message Error'/
				// 'Optional Attribute Error'."
				s.logNotifyErr(conn, message.NotifyUpdateMessage, message.NotifyUpdateOptionalAttr, nil)
				s.logFSMEvent(fsm.EventUpdateMsgErr)
				s.closeConn()
			}
			return famErr, false
		}
		if famDrop {
			// The operator asked to ignore this family, so Section 7's other two
			// remedies apply instead of the session: no route of that AFI/SAFI is
			// taken, and the peering survives. Same shape as the prefix-limit drop
			// below, including the HoldTimer restart RFC 4271 Section 8.2.2
			// Event 27 owes a well-formed UPDATE.
			s.logFSMEvent(fsm.EventUpdateMsg)
			return nil, false
		}

		// The ignored prefixes leave before the receive ceiling and the prefix
		// limits, so neither counts them, and before every consumer.
		// RFC 4271 Section 6.3
		var routesLeft bool
		wireUpdate, routesLeft = s.ignoreMulticastPrefixes(wireUpdate)
		if !routesLeft {
			// Consumed like the prefix-limit drop below, HoldTimer restart
			// included (RFC 4271 Section 8.2.2 Event 27).
			s.logFSMEvent(fsm.EventUpdateMsg)
			return nil, false
		}

		// The receive ceiling runs after error handling and family validation,
		// so it counts only paths that can install, and before the prefix
		// limits, so they count the UPDATE without its refused paths.
		if len(s.pathsLimitRecv) != 0 {
			var delivered bool
			// draft-abraitis-idr-addpath-paths-limit Section 3
			wireUpdate, pathsLimitAdmitted, delivered = s.receiveCeiling(wireUpdate)
			if !delivered {
				// Consumed like the prefix-limit drop below, HoldTimer restart
				// included (RFC 4271 Section 8.2.2 Event 27).
				s.logFSMEvent(fsm.EventUpdateMsg)
				return nil, false
			}
		}
	}

	// RFC 4486: Check prefix limits BEFORE delivering to plugins.
	// Over-limit UPDATEs must not reach the RIB or be forwarded.
	if hdr.Type == msgtype.TypeUPDATE && wireUpdate != nil {
		prefixNotif, prefixDrop := s.checkPrefixLimits(wireUpdate)
		if pathsLimitAdmitted != nil {
			s.settleReceiveCeiling(pathsLimitAdmitted, prefixNotif != nil || prefixDrop)
		}
		if prefixNotif != nil {
			// teardown=true: send NOTIFICATION and close session.
			s.mu.RLock()
			conn := s.conn
			s.mu.RUnlock()
			s.logNotifyErr(conn, prefixNotif.ErrorCode, prefixNotif.ErrorSubcode, prefixNotif.Data)
			s.logFSMEvent(fsm.EventNotifMsg)
			s.closeConn()
			// The cause names the offending family. peer_run.go reads that
			// family's own idle-timeout, and the operator log says which
			// family stopped the session.
			return fmt.Errorf("%w: %w", ErrConnectionClosed, s.prefixTeardownCause()), false
		}
		if prefixDrop {
			// AC-27: teardown=false, exceeded. Skip plugin delivery but keep session.
			// The UPDATE is consumed but not forwarded. What its withdrawals did to
			// the count depends on the family's `count` mode: an `offered` family
			// keeps them, an `installed` family had them rolled back by
			// checkPrefixLimits, because this message reached no RIB.
			// The FSM handler for EventUpdateMsg restarts the HoldTimer per §8.2.2 Event 27.
			s.logFSMEvent(fsm.EventUpdateMsg)
			return nil, false
		}
		s.noteReceivedRoute(wireUpdate)
		if eorFam, isEOR := wireUpdate.IsEOR(); isEOR {
			// RFC 7313 Section 4: track per-family received EoR for GR BoRR gating.
			s.recordReceivedEOR(eorFam)
		}
	}

	// Screen a ROUTE-REFRESH before callback delivery, so malformed peer input
	// never reaches a plugin. Which NOTIFICATION a bad body length earns is
	// RFC-scoped, and screenRouteRefresh (session_handlers.go) owns that decision
	// for both of its call sites. A message RFC 7313 Section 5 or RFC 2918
	// Section 4 obliges ze to ignore stops here too, without a NOTIFICATION and
	// without ending the session.
	if hdr.Type == msgtype.TypeROUTEREFRESH {
		// RFC 2918 Section 4
		ignore, refreshErr := s.screenRouteRefresh(body)
		if refreshErr != nil {
			return refreshErr, false
		}
		if ignore {
			return nil, false
		}
		// RFC 7313 Section 4
		if s.routeRefreshBoRRBeforeEOR(body) {
			return nil, false
		}
		// RFC 2918 Section 3, RFC 7313 Sections 4 and 5: whether the third octet
		// is a Message Subtype or the Reserved octet is decided here, once. Every
		// reader of the message reads this one body: the received route set
		// below, the delivered event and the import observation, and
		// handleRouteRefresh.
		body = s.normalizeReceivedRouteRefresh(body)
		// RFC 7313 Section 4
		s.applyReceivedRefreshMarker(body)
	}

	// Refuse an unexpected OPEN before callback delivery. A plugin that stored it
	// would hold capabilities this session never negotiated: bgp-gr replaces the
	// peer's Graceful Restart capability on every OPEN it is given, and reads it
	// back when the session ends.
	if hdr.Type == msgtype.TypeOPEN {
		// RFC 6608 Section 4
		if openErr := s.refuseUnexpectedOpen(); openErr != nil {
			return openErr, false
		}
	}

	// Notify callback after pre-delivery validation for rejectable messages.
	// Received UPDATE ownership may leave here, and the cache may recycle buf
	// before the callback returns. Never read that UPDATE's bytes afterward.
	// Control-message buffers remain borrowed through their handlers below.
	err, kept := s.deliverReceivedMessage(hdr.Type, body, wireUpdate, ctxID, buf)
	if err != nil {
		return err, kept
	}

	switch hdr.Type {
	case msgtype.TypeUPDATE:
		// All payload checks ran before publication. Only the FSM event remains:
		// RFC 4271 Section 8.2.2 Event 27 restarts a nonzero HoldTimer.
		err = s.fsm.Event(fsm.EventUpdateMsg)
	case msgtype.TypeOPEN:
		err = s.handleOpen(body)
	case msgtype.TypeKEEPALIVE:
		err = s.handleKeepalive()
	case msgtype.TypeNOTIFICATION:
		err = s.handleNotification(body)
	case msgtype.TypeROUTEREFRESH:
		err = s.handleRouteRefresh(body)
	default:
		// Peer-supplied message types form an open set; unknown types retain the rejection path.
		err = s.handleUnknownType(hdr.Type)
	}
	return err, kept
}

// deliverWithdrawOnlyBody delivers a withdraw-only UPDATE body Ze built beside
// the primary body of one received UPDATE. Its withdrawals reach the receive
// ceiling and the prefix accounting first, and are final whatever happens to the
// primary body. body is a fresh heap allocation under the noPoolBufID sentinel,
// so the forward cache finds it and eviction frees no pool slot. withdrawCtxID is
// the four-octet context of a body that holds no AS number; ctxID is the
// session's receive context.
func (s *Session) deliverWithdrawOnlyBody(body []byte, withdrawCtxID bgpctx.ContextID, sourceID source.SourceID, ctxID bgpctx.ContextID) {
	if len(s.pathsLimitRecv) != 0 {
		s.receiveCeilingWithdrawals(body)
	}
	wu := wireu.NewWireUpdate(body, withdrawCtxID)
	wu.SetSourceID(sourceID)
	// RFC 7606 Section 2
	s.settleWithdrawOnlyBody(wu)
	if s.onMessageReceived != nil {
		s.onMessageReceived(s, s.settings.Address, msgtype.TypeUPDATE, body, wu, ctxID, rpc.DirectionReceived, BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
	}
}

// deliverReceivedMessage is shared by ordinary dispatch and a first OPEN
// admitted before collision. Control bytes stay borrowed through validation.
func (s *Session) deliverReceivedMessage(kind msgtype.MessageType, body []byte, wireUpdate *wireu.WireUpdate, ctxID bgpctx.ContextID, buf BufHandle) (error, bool) {
	var kept bool
	if s.onMessageReceived != nil {
		kept = s.onMessageReceived(s, s.settings.Address, kind, body, wireUpdate, ctxID, rpc.DirectionReceived, buf, nil, "", 0)
	}

	// A policy filter on the import chain (e.g. filter_family tear-down) may have
	// requested a session teardown during the callback. Honor it here, on the
	// session read goroutine, before the normal UPDATE FSM event — mirroring the
	// family-not-negotiated teardown above (RFC 4760 §7). The accepted-message
	// event must not advance the FSM for a session being closed.
	if req := s.takePolicyTeardown(); req != nil {
		s.setCloseReason(ErrPolicyTeardown)
		s.mu.RLock()
		conn := s.conn
		s.mu.RUnlock()
		s.logNotifyErr(conn, req.code, req.subcode, nil)
		s.logFSMEvent(fsm.EventUpdateMsgErr)
		s.closeConn()
		return ErrPolicyTeardown, kept
	}

	return nil, kept
}

// collapseASPathFamily reconciles the AS-path family of a received UPDATE to
// four-octet truth, and answers the WireUpdate the rest of the receive path
// carries.
//
// RFC 6793 Section 4.2.3 constructs the AS path information from a received
// AS_PATH and AS4_PATH, and Section 4.1 forbids either AS4 attribute in an
// UPDATE between NEW BGP speakers. Running both once, here, is what lets every
// consumer downstream read one canonical path rather than resolve the pair for
// itself. FRR (aspath_reconcile_as4, from bgp_attr_parse) and BIRD
// (bgp_process_as4_attrs) both place it on the receive decode for the same
// reason.
//
// The answer is wireUpdate itself whenever nothing is owed, which is every
// UPDATE a NEW BGP speaker sends. That path allocates nothing and parses no
// AS_PATH, so a four-octet fleet pays nothing for the transition machinery.
//
// A rewritten payload is carried by a NEW WireUpdate, because Attrs FREEZES the
// attribute index of the one it replaces, and it is labeled with a context
// reporting four octets: the bytes are four-octet while the session's receive
// context still describes the wire, and every consumer reads the width from the
// payload's own context.
//
// The error means no canonical AS path exists. The caller MUST treat the UPDATE
// as withdrawn and MUST NOT dispatch its announcements: the NLRI was validated
// before this call, but a half-rewritten path cannot be used.
func (s *Session) collapseASPathFamily(wireUpdate *wireu.WireUpdate, validation *rfc7606Validation) (*wireu.WireUpdate, error) {
	// The width is read from the context the PAYLOAD carries, never from the
	// negotiated capability, so it describes the bytes rather than the session.
	// rib_structured.go reads the same field the same way, missing context
	// included: with no width to read there is nothing to reconcile against, so
	// the UPDATE travels on exactly as it arrived.
	srcCtx := bgpctx.Registry.Get(wireUpdate.SourceCtxID())
	srcASN4 := srcCtx == nil || srcCtx.ASN4()

	if srcASN4 && ((validation.batchable() && !validation.result.AS4Present) || !carriesAS4Attributes(wireUpdate)) {
		return wireUpdate, nil
	}

	payload := wireUpdate.Payload()
	dst := make([]byte, wireu.CollapseAS4FamilySize(payload))
	var n int
	var discards []attribute.ASPathDiscard
	var err error
	if validation.as4Prepared {
		n, discards, err = validation.as4Plan.WriteTo(dst, payload)
	} else {
		n, discards, err = wireu.CollapseAS4Family(dst, payload, srcASN4)
	}
	if err != nil {
		return nil, fmt.Errorf("reconcile the AS path family: %w", err)
	}

	if len(discards) != 0 {
		validation.observedAction = max(validation.observedAction, message.RFC7606ActionAttributeDiscard)
		s.logAS4Discards(discards)
	}

	if n == 0 {
		return wireUpdate, nil
	}

	// Capped at n so nothing appends into the headroom CollapseAS4FamilySize
	// reserved for the widest possible reconciliation.
	collapsed := wireu.NewWireUpdate(dst[:n:n], fwdContextIDWithASN4(wireUpdate.SourceCtxID(), true))
	collapsed.SetSourceID(wireUpdate.SourceID())
	return collapsed, nil
}

// logAS4Discards records the existing reconciliation's nonfatal decisions.
// RFC 6793 Section 6: "The error SHOULD be logged locally for analysis".
func (s *Session) logAS4Discards(discards []attribute.ASPathDiscard) {
	for _, discard := range discards {
		problem := "discarded a received AS4 attribute"
		if errors.Is(discard.Reason, attribute.ErrAS4PathConfedSegments) {
			// The rest of this AS4_PATH is still used.
			problem = "discarded the confederation segments of a received AS4 attribute"
		}
		sessionLogger().Warn(problem,
			"code", codeDoctorBGPMalformedFromPeer, "fix", peerShowFix(s.settings.Address.String()),
			"peer", s.settings.Address, "attribute", discard.Code, "reason", discard.Reason)
	}
}

// carriesAS4Attributes reports whether a received UPDATE holds an AS4_PATH or
// an AS4_AGGREGATOR, which is the only reason an UPDATE from a NEW BGP speaker
// owes the RFC 6793 reconciliation.
//
// It answers from the span index enforceRFC7606 already built, so the question
// costs two bit tests and no allocation. An attribute section that did not
// index answers false: enforceRFC7606 owns the verdict on such a section, and
// the reconciliation adds none of its own.
func carriesAS4Attributes(wireUpdate *wireu.WireUpdate) bool {
	attrs, err := wireUpdate.Attrs()
	if err != nil || attrs == nil {
		return false
	}
	hasAS4Path, err := attrs.Has(attribute.AttrAS4Path)
	if err != nil {
		return false
	}
	if hasAS4Path {
		return true
	}
	hasAS4Aggregator, err := attrs.Has(attribute.AttrAS4Aggregator)
	if err != nil {
		return false
	}
	return hasAS4Aggregator
}

// handleConnectionClose handles TCP connection close on the read loop. It
// never waits for openMu: a holder may be inside a peer callback that only
// the session end releases (Peer.announceNegotiated, joined by
// endNegotiatedSession after Run returns). When openMu is held, the Event 18
// delivery is left owed and the holder runs it as it releases (unlockOpen),
// after its own action list and before any other waiter takes the lock, which
// is the order a wait would have given.
func (s *Session) handleConnectionClose() {
	s.closeOwed.Store(true)
	s.runOwedOpenWork()
}

// unlockOpen runs the end-of-session work the read loop left owed, then
// releases openMu. Every openMu holder MUST release through it: a bare Unlock
// strands an owed Event 18 or timer retire. The owed work runs before the
// Unlock, so no other waiter's action list can run ahead of an owed Event 18,
// and a holder (stopSessionTimers included) returns only after it ran. The
// trailing runOwedOpenWork catches a flag the read loop stored after the
// holder's own check.
func (s *Session) unlockOpen() {
	s.runOwedAndUnlock()
	s.runOwedOpenWork()
}

// runOwedOpenWork runs the owed work under openMu when the lock is free, and
// otherwise leaves it to the holder. The owing side stores its flag before it
// tries the lock, and a holder loads the flags before it unlocks and again
// after, so one of the two always sees the other: either the try succeeds, or
// the holder that made it fail finds the flag. The loop ends when nothing is
// owed or the lock is held, and each pass clears what it ran, so it runs at
// most twice.
func (s *Session) runOwedOpenWork() {
	for s.closeOwed.Load() || s.retireOwed.Load() {
		if !s.openMu.TryLock() {
			return
		}
		s.runOwedAndUnlock()
	}
}

// runOwedAndUnlock runs the owed work and releases openMu, which the caller
// MUST hold. The Unlock is deferred: Event 18 reaches the Peer's FSM callback,
// and a panic there must not leave openMu locked, or the Peer's final
// stopSessionTimers blocks for ever and the peer never reconnects. A panic
// in the Event 18 delivery leaves the retire owed; stopSessionTimers runs it.
func (s *Session) runOwedAndUnlock() {
	defer s.openMu.Unlock()
	if s.closeOwed.Swap(false) {
		s.handleConnectionCloseLocked()
	}
	if s.retireOwed.Swap(false) {
		s.retireTimers()
	}
}

// handleConnectionCloseLocked owns transport-failure delivery. Caller holds
// openMu; both the delayed writer and the reader it wakes use this owner.
func (s *Session) handleConnectionCloseLocked() {
	if s.transportFailed {
		return
	}
	s.transportFailed = true
	// RFC 4271 Section 8.2.2 (Connect): "If the TCP connection fails (Event 18), the local system checks the DelayOpenTimer."
	// Deliver the event before teardown clears that timer. When a teardown
	// began on this session, the connection went because of it (the peer
	// closes on the NOTIFICATION while the teardown is still in its close), so
	// the FSM is told that teardown's stop event and not Event 18 (endEvent).
	event := s.endEvent()
	s.logFSMEvent(event)
	if event == fsm.EventTCPConnectionFails {
		// RFC 4271 Section 8.2.2: Active Event 18 restarts retry even
		// after strict Event 20 consumed DelayOpen. The FSM owns whether
		// this failure arms retry: held Connect and every Active failure
		// do; OpenSent does not, so its absent budget keeps ordinary backoff.
		// Snapshot the actual arm before StopAll cancels it.
		s.retryBudget = s.timers.ConnectRetryBudget()
	}
	s.timers.StopAll()
	s.closeConn()
}

// isConnectionReset checks if an error is a connection reset by peer.
// This happens when the remote side closes the connection abruptly,
// or when we close the connection ourselves (close-on-cancel pattern).
func isConnectionReset(err error) bool {
	if err == nil {
		return false
	}
	// Check for common connection close errors
	if errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) {
		return true
	}
	// Check error message for connection reset indicators
	errStr := err.Error()
	return strings.Contains(errStr, "connection reset by peer") ||
		strings.Contains(errStr, "broken pipe") ||
		strings.Contains(errStr, "use of closed network connection")
}
