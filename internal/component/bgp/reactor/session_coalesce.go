// Design: docs/architecture/core-design.md — IPv4 unicast UPDATE coalescing
// Related: session_read.go — standard (non-coalescing) read path

package reactor

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/badpacket"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/env"
)

// errReadBufferExhaustedPoolAtMaximum: the read pool had no buffer, so nothing
// was read from the connection. Session.Run waits for one (awaitReadBuffer)
// and retries; it is backpressure, never a reason to end the session.
var errReadBufferExhaustedPoolAtMaximum = errors.New("read buffer exhausted: pool at maximum allocation")

var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.bgp.reactor.coalesce",
	Type:        "bool",
	Default:     "true",
	Description: "Coalesce consecutive IPv4 unicast UPDATEs sharing identical attributes",
})

// coalesceState holds a pending UPDATE whose NLRIs may be extended
// by subsequent UPDATEs carrying identical path attributes.
// Embedded in Session to avoid per-batch heap allocation.
//
// The body slice uses len() as write position and cap() as space limit.
// It is carved from the pool buffer: buf.Buf[:written] with cap(buf.Buf).
//
// Original per-message pool buffers are returned immediately after their
// NLRI bytes are copied into body. Only the coalesce pool buffer is held.
type coalesceState struct {
	buf        BufHandle         // pool buffer backing body
	body       []byte            // synthetic UPDATE body; len=written, cap=available
	attrLen    int               // cached attribute length for fast pre-check
	validation rfc7606Validation // clean attribute verdict; each original NLRI was checked
}

// coalesceEnabled returns true if UPDATE coalescing is active.
func coalesceEnabled() bool {
	return env.GetBool("ze.bgp.reactor.coalesce", true)
}

// readAndProcessCoalesced reads one BGP message and either processes it
// immediately or accumulates it into the held coalesce batch. After each
// read, checks bufReader.Buffered() to decide whether to flush.
func (s *Session) readAndProcessCoalesced(conn net.Conn, bufReader *bufio.Reader) error {
	buf := s.getReadBuffer()
	if buf.Buf == nil {
		if err := s.beginFrameAdmission(len(s.coalesce.body) != 0); err != nil {
			return err
		}
		defer s.endAdmission()
		if err := s.flushCoalesce(); err != nil {
			return err
		}
		return errReadBufferExhaustedPoolAtMaximum
	}

	kept := false
	frameLen := 0
	defer s.finishReadBuffer(buf, &frameLen, &kept)

	_, err := io.ReadFull(bufReader, buf.Buf[:message.HeaderLen])
	if err != nil {
		s.resetCoalesce()
		if errors.Is(err, io.EOF) || isConnectionReset(err) {
			s.handleConnectionClose()
			return ErrConnectionClosed
		}
		if s.prefixMetrics != nil {
			s.prefixMetrics.wireReadErrors.With(s.settings.Address.String()).Inc()
		}
		return err
	}

	hdr, err := message.ParseHeader(buf.Buf[:message.HeaderLen])
	if err != nil {
		badpacket.Record("bgp", s.settings.Address.String(), "HEADER", "header-error", err.Error(), buf.Buf[:message.HeaderLen])
		s.resetCoalesce()
		// RFC 4271 Section 6.1 and Section 8.2.2 (Event 21)
		s.notifyHeaderErr(conn, buf.Buf[:message.HeaderLen], err)
		s.logFSMEvent(fsm.EventBGPHeaderErr)
		s.closeConn()
		return fmt.Errorf("parse header: %w", err)
	}

	if err := hdr.ValidateLengthWithMax(s.extendedMessage); err != nil {
		badpacket.Record("bgp", s.settings.Address.String(), "HEADER", "header-error", err.Error(), buf.Buf[:message.HeaderLen])
		s.resetCoalesce()
		var lengthBuf [2]byte
		binary.BigEndian.PutUint16(lengthBuf[:], hdr.Length)
		s.logNotifyErr(conn,
			message.NotifyMessageHeader,
			message.NotifyHeaderBadLength,
			lengthBuf[:],
		)
		s.logFSMEvent(fsm.EventBGPHeaderErr)
		s.closeConn()
		return fmt.Errorf("message length %d exceeds max for %s: %w", hdr.Length, hdr.Type, err)
	}

	bodyLen := int(hdr.Length) - message.HeaderLen
	if bodyLen > 0 {
		_, err = io.ReadFull(bufReader, buf.Buf[message.HeaderLen:hdr.Length])
		if err != nil {
			s.resetCoalesce()
			return fmt.Errorf("read body: %w", err)
		}
	}
	frameLen = int(hdr.Length)

	// Protocol event capture tee (capture_replay.go), at the same logical point
	// as the standard read path's: the complete wire message, before anything
	// consumes it. Capturing here rather than at flushCoalesce is what makes
	// the two paths produce IDENTICAL streams for identical input (AC-8) --
	// flushCoalesce dispatches a synthetic UPDATE with a header the peer never
	// sent, which would replay as one message where the peer sent several.
	s.teeCapture(uint8(hdr.Type), buf.Buf[:hdr.Length])
	s.observeReceivedWire(buf.Buf[:hdr.Length])

	// Counts actual wire bytes, not coalesced synthetic size.
	if s.prefixMetrics != nil {
		s.prefixMetrics.wireBytesRecv.With(s.settings.Address.String()).Add(float64(hdr.Length))
	}

	// Preserve this packet and the existing bounded batch while admission is
	// stopped. The gate precedes every semantic path, including batch flush.
	if err := s.beginFrameAdmission(hdr.Type == msgtype.TypeUPDATE || len(s.coalesce.body) != 0); err != nil {
		return err
	}
	defer s.endAdmission()

	body := buf.Buf[message.HeaderLen:hdr.Length]

	if hdr.Type != msgtype.TypeUPDATE {
		if err := s.flushCoalesce(); err != nil {
			return err
		}
		var processErr error
		processErr, kept = s.processMessage(&hdr, body, buf)
		return processErr
	}

	if updateIsUnexpected(s.fsm.State()) {
		if err := s.flushCoalesce(); err != nil {
			return err
		}
		// This admission was rejected already. Do not re-enter processMessage
		// and reinterpret it after an asynchronous FSM transition.
		return s.fsmMessageEvent(fsm.EventUpdateMsg, msgtype.TypeUPDATE)
	}

	sections, parseErr := wire.ParseUpdateSections(body)
	if parseErr != nil {
		if err := s.flushCoalesce(); err != nil {
			return err
		}
		var processErr error
		processErr, kept = s.processMessage(&hdr, body, buf)
		return processErr
	}

	wdLen := sections.WithdrawnLen()
	nlriBytes := sections.NLRI(body)
	attrBytes := sections.Attrs(body)
	attrLen := sections.AttrsLen()

	if wdLen != 0 || len(nlriBytes) == 0 {
		if err := s.flushCoalesce(); err != nil {
			return err
		}
		var processErr error
		processErr, kept = s.processMessage(&hdr, body, buf)
		return processErr
	}

	// RFC 7606 Section 5.3: "When parsing NLRI contained in the field, the length
	// of the last NLRI found exceeds the amount of unconsumed data remaining in
	// the field." The field ends at this original UPDATE, not the next message.
	// Validate before append: [24,192,0] followed by [0] must not become /24.
	if result := s.validateRFC7606IPv4(nlriBytes); result != nil {
		if err := s.flushCoalesce(); err != nil {
			return err
		}
		validation := rfc7606Validation{result: result, syntaxField: "nlri"}
		var processErr error
		processErr, kept = s.processValidatedMessage(&hdr, body, buf, &validation)
		return processErr
	}

	coal := &s.coalesce
	if coal.body != nil {
		if coal.attrLen == attrLen &&
			cap(coal.body)-len(coal.body) >= len(nlriBytes) &&
			bytes.Equal(coal.body[4:4+coal.attrLen], attrBytes) {
			coal.body = append(coal.body, nlriBytes...)
			if bufReader.Buffered() == 0 {
				return s.flushCoalesce()
			}
			return nil
		}
		if err := s.flushCoalesce(); err != nil {
			return err
		}
	}

	// RFC 7606 Sections 3 and 6: classify each new attribute set before batching.
	// Identical attributes above reuse a clean verdict; errors and MP-bearing
	// messages retain their original boundary for enforcement and diagnostics.
	validation := rfc7606Validation{
		result:      s.validateRFC7606Attrs(attrBytes, true),
		attrsOffset: 4, attrsLen: attrLen, hasNLRI: true,
	}
	s.prepareRFC7606FirstAS(body, &validation)
	if !validation.batchable() {
		var processErr error
		processErr, kept = s.processValidatedMessage(&hdr, body, buf, &validation)
		return processErr
	}

	coalBuf := s.getReadBuffer()
	if coalBuf.Buf == nil {
		var processErr error
		processErr, kept = s.processValidatedMessage(&hdr, body, buf, &validation)
		return processErr
	}

	off := 0
	coalBuf.Buf[off] = 0
	coalBuf.Buf[off+1] = 0
	off += 2

	binary.BigEndian.PutUint16(coalBuf.Buf[off:], uint16(attrLen))
	off += 2

	copy(coalBuf.Buf[off:], attrBytes)
	off += attrLen

	copy(coalBuf.Buf[off:], nlriBytes)
	off += len(nlriBytes)

	maxBody := message.MaxMsgLen - message.HeaderLen
	if s.extendedMessage {
		maxBody = message.ExtMsgLen - message.HeaderLen
	}
	bodyCap := min(len(coalBuf.Buf), maxBody)

	coal.buf = coalBuf
	coal.body = coalBuf.Buf[:off:bodyCap]
	coal.attrLen = attrLen
	coal.validation = validation

	if bufReader.Buffered() == 0 {
		return s.flushCoalesce()
	}
	return nil
}

// flushCoalesce dispatches the validated batch without repeating attribute or NLRI
// validation, then releases the pool buffer unless the callback retains it.
func (s *Session) flushCoalesce() error {
	coal := &s.coalesce
	if coal.body == nil {
		return nil
	}

	coalBuf := coal.buf
	kept := false
	body := coal.body
	frameLen := len(body)
	defer s.finishReadBuffer(coalBuf, &frameLen, &kept)
	validation := coal.validation

	coal.buf = BufHandle{}
	coal.body = nil
	coal.attrLen = 0
	coal.validation = rfc7606Validation{}

	totalLen := message.HeaderLen + len(body)
	hdr := message.Header{
		Length: uint16(totalLen),
		Type:   msgtype.TypeUPDATE,
	}

	processErr, owned := s.processValidatedMessage(&hdr, body, coalBuf, &validation)
	kept = owned
	return processErr
}

// resetCoalesce releases any held coalesce state without dispatching.
func (s *Session) resetCoalesce() {
	coal := &s.coalesce
	if coal.body == nil {
		return
	}
	s.returnReadBuffer(coal.buf)
	coal.buf = BufHandle{}
	coal.body = nil
	coal.attrLen = 0
	coal.validation = rfc7606Validation{}
}
