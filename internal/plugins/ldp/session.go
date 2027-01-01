// RFC: standards/rfc/short/rfc5036.md -- Section 2.5 session establishment, Section 3.5.3 Initialization
// Design: docs/architecture/ldp/mpls-ldp.md -- LDP session FSM
// Related: wire.go -- message encoding/decoding
// Related: discovery.go -- adjacency triggers session initiation
// Related: lib.go -- label bindings exchanged during session
//
// RFC 5036 Section 2.5: LDP session establishment uses TCP on port 646.
// The LSR with the higher transport address initiates the TCP connection.
// After TCP connect, Initialization messages are exchanged, then Keepalive.
package ldp

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// RFC 5036 Section 2.5.3: Session states.
type SessionState uint8

const (
	StateNonExistent SessionState = iota
	StateInitialized
	StateOpenReceived
	StateOpenSent
	StateOperational
)

func (s SessionState) String() string {
	switch s {
	case StateNonExistent:
		return "non-existent"
	case StateInitialized:
		return "initialized"
	case StateOpenReceived:
		return "open-received"
	case StateOpenSent:
		return "open-sent"
	case StateOperational:
		return "operational"
	default:
		panic("BUG: invalid LDP session state")
	}
}

// RFC 5036 Section 2.5.3: Default keepalive.
const (
	DefaultKeepaliveTime = 60 * time.Second
	DefaultMaxPDULength  = 4096
	// maxPDULengthDefaultThreshold is the largest Max PDU Length proposal that
	// means "the default". RFC 5036 Section 3.5.3: "A value of 255 or less
	// specifies the default maximum length of 4096 octets".
	maxPDULengthDefaultThreshold = 255
)

// keepaliveTimeMax is the largest KeepAlive Time the wire can carry. RFC 5036
// Section 3.5.3: "Two octet unsigned non zero integer that indicates the number
// of seconds that the sending LSR proposes for the value of the KeepAlive Time."
// One second is the smallest, 65535 the largest.
const keepaliveTimeMax = 65535 * time.Second

// notificationWriteTimeout bounds the write of a Notification that ends a session.
// The peer is being told the session is over, so there is nothing to wait for
// beyond the time a healthy TCP stack needs to accept 32 octets.
const notificationWriteTimeout = 5 * time.Second

var (
	errSessionClosed    = errors.New("ldp: session closed")
	errKeepaliveExpiry  = errors.New("ldp: keepalive timer expired")
	errBadKeepaliveTime = errors.New("ldp: peer proposed a KeepAlive Time of 0")
	// errNoHelloAdjacency is an Initialization whose LDP Identifier matches no
	// Hello adjacency of this session (RFC 5036 Section 3.5.3).
	errNoHelloAdjacency = errors.New("ldp: initialization matches no hello adjacency")
	// errPeerFatalNotification is a Notification from the peer whose Status Code
	// carries the E bit (RFC 5036 Section 3.5.1.1).
	errPeerFatalNotification = errors.New("ldp: peer sent a fatal notification")
	// Initialization accepts only the next message prescribed by the session FSM.
	errUnexpectedInitializationMessage = errors.New("ldp: unexpected message during initialization")
	// errBadMessageLength ends a session whose peer sent a Message Length that does
	// not fit its message.
	errBadMessageLength = errors.New("ldp: bad message length")
	// errFatalNotificationSent refuses a PDU write after ze has written, or tried
	// to write, a fatal Notification: that Notification is the session's last PDU.
	errFatalNotificationSent = errors.New("ldp: session ending, a fatal notification was sent")
	// errStreamBroken refuses a PDU write after an earlier write stopped part way
	// through a PDU: the peer would read the next PDU as that PDU's tail.
	errStreamBroken = errors.New("ldp: session stream broken by a partial write")
)

// Session represents a single LDP TCP session with a peer.
type Session struct {
	mu sync.Mutex

	state SessionState
	// initAccepted records that ze, having sent its own Initialization, accepted
	// the peer's (OPENSENT to OPENREC). Only then does the peer's KeepAlive make
	// the session operational: an OPENREC reached without ze's Initialization is
	// not a session the peer can have confirmed.
	initAccepted bool
	// adjacencyExpired records that expireAdjacencies ended this session because
	// its Hello adjacency timed out, so the end is not a failed setup attempt.
	// Guarded by mu; set once, never cleared.
	adjacencyExpired bool
	conn             net.Conn
	// writeMu serializes every PDU ze writes on conn, so no two PDUs interleave
	// and a fatal Notification is the last PDU of the session. Lock order for a
	// Notification: arm the write deadline FIRST, then take writeMu
	// (sendNotification), so the deadline also fails a write blocked under it.
	writeMu sync.Mutex
	// writeRefusal is nil while writes are allowed. Once set, under writeMu, every
	// later write returns it: errFatalNotificationSent after a fatal Notification
	// was written or attempted, errStreamBroken after a partial write.
	writeRefusal  error
	peerAddr      netip.Addr
	localLSRID    [4]byte
	localLabelSpc uint16
	peerLSRID     [4]byte
	peerLabelSpc  uint16

	keepaliveTime time.Duration
	holdTime      time.Duration
	maxPDU        uint16
	// hopCountMax is the configured maximum allowable hop count of RFC 5036
	// Section 3.4.4.1: a Label Mapping whose Hop Count TLV exceeds it is
	// answered with Loop Detected and not applied.
	hopCountMax uint8

	nextMsgID atomic.Uint32

	// peerAddrs are the interface addresses the peer advertises via Address
	// messages (RFC 5036 Section 3.5.5), used to resolve a label binding to the IP
	// next hop on the shared link.
	peerAddrs []netip.Addr

	log      *slog.Logger
	lib      *LIB
	stopOnce sync.Once
	stopCh   chan struct{}
	// keepaliveChanged carries one token when handleInit lowers keepaliveTime,
	// so the KeepAlive sender re-arms from the negotiated value instead of
	// finishing a period it sized from the proposal (RFC 5036 Section 3.5.4.1).
	// Buffered to one: a second change before the sender wakes needs no second
	// token, because the sender re-reads currentKeepalive on every wake.
	keepaliveChanged chan struct{}
	// handlingType is the type of the message ReadLoop is applying, zero before
	// the first one. Only the ReadLoop goroutine writes it, and only the session
	// task's panic guard on that goroutine reads it (describeSession), so it
	// needs no lock.
	handlingType uint16
	// incompleteReported records that this session reported an ignored message
	// with a missing parameter. Only the ReadLoop goroutine uses it.
	incompleteReported bool
	// limitReported records that this session reported a limit its peer reached.
	// Only the ReadLoop goroutine uses it.
	limitReported bool
	// nextHops is the answer of candidateNextHops, kept until the peer's addresses
	// change. nil means it must be built. Protected by mu.
	nextHops []netip.Addr
}

// peerAddressesMax bounds the interface addresses kept for one peer. Each label of
// the peer is matched against all of them, and 64 KB of an Address message holds
// 16,000.
const peerAddressesMax = 1024

// errTooManyAddresses says that a peer advertised more than peerAddressesMax.
var errTooManyAddresses = errors.New("the neighbor advertised more than 1024 interface addresses")

// candidateNextHops answers the next hops a label of this peer can have
// (bindingNextHops). The caller MUST NOT change the answer: every label of the
// peer shares it.
func (s *Session) candidateNextHops(localPrefixes []netip.Prefix) []netip.Addr {
	peer := s.PeerAddr()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nextHops == nil {
		s.nextHops = bindingNextHops(pickNextHop(peer, s.peerAddrs, localPrefixes), s.peerAddrs, peer)
	}
	return s.nextHops
}

// addPeerAddresses records interface addresses learned from an Address message. It
// keeps peerAddressesMax of them, and answers false when it dropped one.
func (s *Session) addPeerAddresses(addrs []netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextHops = nil
	for _, a := range addrs {
		if !a.IsValid() {
			continue
		}
		if slices.Contains(s.peerAddrs, a) {
			continue
		}
		if len(s.peerAddrs) >= peerAddressesMax {
			return false
		}
		s.peerAddrs = append(s.peerAddrs, a)
	}
	return true
}

// removePeerAddresses drops addresses withdrawn via an Address Withdraw message.
func (s *Session) removePeerAddresses(addrs []netip.Addr) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextHops = nil
	for _, a := range addrs {
		if i := slices.Index(s.peerAddrs, a); i >= 0 {
			s.peerAddrs = slices.Delete(s.peerAddrs, i, i+1)
		}
	}
}

// peerAddresses returns a copy of the peer's advertised interface addresses.
func (s *Session) peerAddresses() []netip.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]netip.Addr, len(s.peerAddrs))
	copy(out, s.peerAddrs)
	return out
}

// SessionConfig carries the parameters a session is created with. LocalLSRID and
// LocalLabelSpace name this LSR, PeerLSRID, PeerLabelSpace and PeerAddr come from
// the discovered neighbor's Hello, and KeepaliveTime is the KeepAlive Time this
// LSR proposes to that neighbor.
type SessionConfig struct {
	LocalLSRID      [4]byte
	LocalLabelSpace uint16
	PeerLSRID       [4]byte
	PeerLabelSpace  uint16
	PeerAddr        netip.Addr
	KeepaliveTime   time.Duration
	HopCountMax     uint8
}

// NewSession creates a session for one discovered adjacency. cfg.PeerLSRID and
// cfg.PeerLabelSpace come from the neighbor's Hello: the Initialization message
// ze sends first must address the peer's LDP Identifier (RFC 5036 Section 3.5.3
// "Receiver LDP Identifier"), or a compliant peer (e.g. FRR) rejects the session.
// cfg.KeepaliveTime is what SendInit proposes, and handleInit lowers it to the
// peer's value when the peer proposes less.
func NewSession(conn net.Conn, cfg SessionConfig, lib *LIB, log *slog.Logger) *Session {
	keepalive := cfg.KeepaliveTime
	if keepalive < time.Second || keepalive > keepaliveTimeMax {
		// The Common Session Parameters carry whole seconds in two octets, so a
		// value outside that range cannot be proposed. Say so and propose the
		// default rather than truncate to a number the peer would read as another
		// interval (RFC 5036 Section 3.5.3).
		log.Warn("ldp: keepalive time is outside the range RFC 5036 can carry, proposing the default",
			"requested", keepalive, "proposed", DefaultKeepaliveTime)
		keepalive = DefaultKeepaliveTime
	}

	return &Session{
		state:         StateInitialized,
		conn:          conn,
		peerAddr:      cfg.PeerAddr,
		localLSRID:    cfg.LocalLSRID,
		localLabelSpc: cfg.LocalLabelSpace,
		peerLSRID:     cfg.PeerLSRID,
		peerLabelSpc:  cfg.PeerLabelSpace,
		keepaliveTime: keepalive,
		// Initial hold time governs the wait for the peer's first Initialization
		// message; handleInit replaces it with the negotiated value. Without this
		// the first ReadLoop deadline is now+0 and times out before the peer's
		// Init can arrive, so the session never establishes (RFC 5036 Section 2.5.3).
		holdTime:    3 * keepalive,
		maxPDU:      DefaultMaxPDULength,
		hopCountMax: cfg.HopCountMax,
		lib:         lib,
		log:         log,
		stopCh:      make(chan struct{}),

		keepaliveChanged: make(chan struct{}, 1),
	}
}

// currentHoldTime returns the session hold time under lock (handleInit updates it
// after keepalive negotiation while ReadLoop reads it each iteration).
func (s *Session) currentHoldTime() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holdTime
}

// KeepaliveChanged is signaled once each time handleInit changes the negotiated
// KeepAlive Time. The KeepAlive sender selects on it beside its period timer.
func (s *Session) KeepaliveChanged() <-chan struct{} {
	return s.keepaliveChanged
}

// currentKeepalive returns the negotiated keepalive interval under lock. handleInit
// lowers it during the Initialization exchange, so the keepalive sender must read
// it each cycle rather than caching the pre-negotiation default.
func (s *Session) currentKeepalive() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.keepaliveTime
}

// State returns the current session state.
func (s *Session) State() SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// PeerAddr returns the peer's transport address.
func (s *Session) PeerAddr() netip.Addr {
	return s.peerAddr
}

// PeerLSRID returns the peer's LSR ID.
func (s *Session) PeerLSRID() [4]byte {
	return s.peerLSRID
}

// markAdjacencyExpired records that the session is being ended because its Hello
// adjacency expired. The caller MUST call it before Stop, so the session's end
// already carries the reason when the end-of-session work reads it with
// endedByAdjacencyExpiry. Safe for concurrent use.
func (s *Session) markAdjacencyExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.adjacencyExpired = true
}

// endedByAdjacencyExpiry reports whether markAdjacencyExpired was called. It is
// read once the session has ended, and markAdjacencyExpired MUST have been
// called before Stop for the answer to cover that end. Safe for concurrent use.
func (s *Session) endedByAdjacencyExpiry() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.adjacencyExpired
}

// Stop terminates the session.
func (s *Session) Stop() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
		_ = s.conn.Close()
		s.mu.Lock()
		s.state = StateNonExistent
		s.mu.Unlock()
	})
}

func (s *Session) stopped() bool {
	select {
	case <-s.stopCh:
		return true
	default: // non-blocking check
		return false
	}
}

// SendInit sends an Initialization message to the peer. Its Common Session
// Parameters carry the KeepAlive Time the session was created with, which is the
// value the operator configured. RFC 5036 Section 3.5.3: the field "indicates the
// number of seconds that the sending LSR proposes for the value of the KeepAlive
// Time". SendInit runs before ReadLoop, so no peer message can change
// s.keepaliveTime while this reads it.
func (s *Session) SendInit() error {
	var buf [256]byte
	msgID := s.nextMsgID.Add(1)

	bodyLen := EncodeInit(buf[ldpHeaderLen:], initMessage{
		MessageID:          msgID,
		ProtocolVersion:    ldpVersion,
		KeepaliveTime:      uint16(s.keepaliveTime.Seconds()),
		MaxPDULength:       s.maxPDU,
		ReceiverLSRID:      s.peerLSRID,
		ReceiverLabelSpace: s.peerLabelSpc,
	})

	pduLen := uint16(bodyLen + 6)
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  pduLen,
		LSRID:      s.localLSRID,
		LabelSpace: s.localLabelSpc,
	})

	if err := s.writePDU(buf[:ldpHeaderLen+bodyLen]); err != nil {
		return err
	}

	s.mu.Lock()
	s.state = StateOpenSent
	s.mu.Unlock()
	return nil
}

// writePDU writes one whole PDU under writeMu. It returns writeRefusal, and
// writes nothing, once a fatal Notification or a partial write ended the stream.
// It never touches the write deadline: only sendNotification arms one, so no
// writer here can clear a deadline the expiry path armed.
func (s *Session) writePDU(pdu []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if s.writeRefusal != nil {
		return s.writeRefusal
	}
	return s.writeLocked(pdu)
}

// writeLocked writes pdu on conn. The caller MUST hold writeMu. A write that
// fails after some but not all octets left the peer mid-PDU, so it refuses
// every later write: the peer would read the next PDU as this one's tail.
func (s *Session) writeLocked(pdu []byte) error {
	written, err := s.conn.Write(pdu)
	if err == nil {
		return nil
	}
	if written > 0 {
		if written < len(pdu) {
			s.writeRefusal = errStreamBroken
		}
	}
	return err
}

// SendKeepalive sends a KeepAlive message to the peer.
func (s *Session) SendKeepalive() error {
	var buf [64]byte
	msgID := s.nextMsgID.Add(1)

	bodyLen := encodeKeepalive(buf[ldpHeaderLen:], keepaliveMessage{
		MessageID: msgID,
	})

	pduLen := uint16(bodyLen + 6)
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  pduLen,
		LSRID:      s.localLSRID,
		LabelSpace: s.localLabelSpc,
	})

	return s.writePDU(buf[:ldpHeaderLen+bodyLen])
}

// SendLabelMapping sends a Label Mapping message for a FEC.
func (s *Session) SendLabelMapping(prefix netip.Prefix, label uint32) error {
	var buf [256]byte
	msgID := s.nextMsgID.Add(1)

	bodyLen := encodeLabelMapping(buf[ldpHeaderLen:], labelMappingMessage{
		MessageID: msgID,
		FEC: FECElement{
			Type:   FECPrefix,
			Prefix: prefix,
		},
		Label: label,
	})

	pduLen := uint16(bodyLen + 6)
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  pduLen,
		LSRID:      s.localLSRID,
		LabelSpace: s.localLabelSpc,
	})

	return s.writePDU(buf[:ldpHeaderLen+bodyLen])
}

// SendLabelWithdraw sends a Label Withdraw message for a FEC.
func (s *Session) SendLabelWithdraw(prefix netip.Prefix, label uint32) error {
	var buf [256]byte
	msgID := s.nextMsgID.Add(1)

	bodyLen := EncodeLabelWithdraw(buf[ldpHeaderLen:], labelWithdrawMessage{
		MessageID: msgID,
		FEC: FECElement{
			Type:   FECPrefix,
			Prefix: prefix,
		},
		Label:    label,
		HasLabel: true,
	})

	pduLen := uint16(bodyLen + 6)
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  pduLen,
		LSRID:      s.localLSRID,
		LabelSpace: s.localLabelSpc,
	})

	return s.writePDU(buf[:ldpHeaderLen+bodyLen])
}

// ldpMaxAddrsPerMessage caps addresses per Address / Address Withdraw message
// so even 16-byte IPv6 entries stay well within RFC 5036's 4096-byte minimum PDU
// length and fit in a fixed stack buffer.
const ldpMaxAddrsPerMessage = 64

// SendAddress sends Address messages advertising this LSR's local interface
// addresses to the peer (RFC 5036 Section 3.5.5).
func (s *Session) SendAddress(addrs []netip.Addr) error {
	return s.sendAddressList(MsgTypeAddress, addrs)
}

// SendAddressWithdraw sends Address Withdraw messages withdrawing local
// interface addresses from the peer (RFC 5036 Section 3.5.6).
func (s *Session) SendAddressWithdraw(addrs []netip.Addr) error {
	return s.sendAddressList(MsgTypeAddressWithdraw, addrs)
}

func (s *Session) sendAddressList(msgType uint16, addrs []netip.Addr) error {
	if len(addrs) == 0 {
		return nil
	}
	var v4, v6 []netip.Addr
	for _, a := range addrs {
		a = a.Unmap()
		if !a.IsValid() {
			continue
		}
		if a.Is4() {
			v4 = append(v4, a)
			continue
		}
		if a.Is6() {
			v6 = append(v6, a)
		}
	}
	if err := s.sendAddressFamily(msgType, AFIIPv4, v4); err != nil {
		return err
	}
	return s.sendAddressFamily(msgType, AFIIPv6, v6)
}

func (s *Session) sendAddressFamily(msgType, family uint16, addrs []netip.Addr) error {
	var buf [1200]byte
	for off := 0; off < len(addrs); off += ldpMaxAddrsPerMessage {
		end := min(off+ldpMaxAddrsPerMessage, len(addrs))
		msgID := s.nextMsgID.Add(1)
		bodyLen := encodeAddressList(buf[ldpHeaderLen:], msgType, addressListMessage{
			MessageID: msgID,
			Family:    family,
			Addresses: addrs[off:end],
		})
		pduLen := uint16(bodyLen + 6)
		encodePDUHeader(buf[:], PDUHeader{
			Version:    ldpVersion,
			PDULength:  pduLen,
			LSRID:      s.localLSRID,
			LabelSpace: s.localLabelSpc,
		})
		if err := s.writePDU(buf[:ldpHeaderLen+bodyLen]); err != nil {
			return err
		}
	}
	return nil
}

// ReadLoop reads messages from the TCP connection and processes them.
// Blocks until the connection is closed or an error occurs. onAccepted fires when
// ze accepts the peer's Initialization, so the caller replies with a KeepAlive.
// onOperational fires once, after the PDU carrying the peer's KeepAlive that made
// the session operational (RFC 5036 Section 2.5.3), so the caller can advertise
// its local label mappings and announce the session. Either may be nil.
func (s *Session) ReadLoop(onLabel func(labelMappingMessage, [4]byte), onWithdraw func(labelWithdrawMessage, [4]byte), onAccepted, onOperational func()) error {
	operational := false
	var hdrBuf [ldpHeaderLen]byte
	for {
		if s.stopped() {
			return errSessionClosed
		}

		if err := s.conn.SetReadDeadline(time.Now().Add(s.currentHoldTime())); err != nil {
			return err
		}

		if _, err := io.ReadFull(s.conn, hdrBuf[:]); err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				return s.keepaliveTimerExpired()
			}
			return err
		}

		pdu, err := decodePDUHeader(hdrBuf[:])
		if err != nil {
			return err
		}

		bodyLen := int(pdu.PDULength) - 6
		if bodyLen <= 0 {
			continue
		}

		body := make([]byte, bodyLen)
		if _, err := io.ReadFull(s.conn, body); err != nil {
			return err
		}

		if err := s.processMessages(body, pdu.LSRID, pdu.LabelSpace, onLabel, onWithdraw, onAccepted); err != nil {
			return err
		}
		if operational {
			continue
		}
		if s.State() != StateOperational {
			continue
		}
		operational = true
		if onOperational != nil {
			onOperational()
		}
	}
}

// processMessages applies every message of one PDU body. peerLSRID and
// peerLabelSpace are the LDP Identifier of the PDU header, which names the
// sender's label space (RFC 5036 Section 3.5.3, Receiver LDP Identifier).
// onAccepted fires when ze accepts the peer's Initialization in OPENSENT, so the
// caller replies with the KeepAlive. It may be nil.
func (s *Session) processMessages(body []byte, peerLSRID [4]byte, peerLabelSpace uint16, onLabel func(labelMappingMessage, [4]byte), onWithdraw func(labelWithdrawMessage, [4]byte), onAccepted func()) error {
	off := 0
	for off < len(body) {
		if len(body[off:]) < ldpMsgHdrLen {
			break
		}
		msgHdr, err := decodeMessageHeader(body[off:])
		if err != nil {
			return err
		}
		s.handlingType = msgHdr.Type
		msgEnd := off + ldpTLVHdrLen + int(msgHdr.Length)
		// RFC 5036 Section 3.5.1.2.1: "The Message Length is too large, that is,
		// indicates that the message extends beyond the end of the containing LDP
		// PDU. This is a fatal error signaled by the Bad Message Length Status
		// Code."
		if msgEnd > len(body) {
			return s.badMessageLength(msgHdr)
		}
		// RFC 5036 Section 3.5.1.2.1: "The Message Length is too small, that is,
		// smaller than the smallest possible value component. This is a fatal
		// error signaled by the Bad Message Length Status Code." The length counts
		// the 4-octet Message ID, so a smaller one ends the body before it starts.
		if msgEnd < off+ldpMsgHdrLen {
			return s.badMessageLength(msgHdr)
		}
		// RFC 5036 Section 2.5.4, OPENSENT and OPENREC: "Receive Any other
		// LDP msg NON EXISTENT Action: Transmit Error Notification msg (NAK)
		// and close transport connection". OPENSENT expects Initialization;
		// OPENREC expects KeepAlive. Check before decoding or applying a body.
		var expectedType uint16
		switch s.State() {
		case StateOpenSent:
			expectedType = MsgTypeInitialize
		case StateOpenReceived:
			expectedType = MsgTypeKeepAlive
		case StateNonExistent, StateInitialized, StateOperational:
			// Other states retain their normal message dispatch.
		default:
			panic("BUG: invalid LDP session state")
		}
		if expectedType != 0 {
			// RFC 5036 Section 3.5.1.1: "When an LSR receives a Shutdown
			// message during session initialization, it SHOULD transmit a
			// Shutdown message and then close the transport connection."
			// Thus even a Notification is NAK'd here, before normal dispatch.
			if msgHdr.Type != expectedType {
				if err := s.sendNotification(statusShutdown, msgHdr.MessageID, msgHdr.Type); err != nil {
					s.log.Warn("ldp: initialization shutdown notification could not be sent", "error", err)
				}
				return fmt.Errorf("%w: type %#04x", errUnexpectedInitializationMessage, msgHdr.Type)
			}
		}
		msgBody := body[off+ldpMsgHdrLen : msgEnd]

		switch msgHdr.Type {
		case MsgTypeKeepAlive:
			if s.keepaliveReceived() {
				s.log.Info("ldp: session operational", "peer", s.peerAddr.String())
			}
		case MsgTypeInitialize:
			initMsg, err := DecodeInit(msgHdr.MessageID, msgBody)
			if err != nil {
				if err := s.ignoreUnknownTLV(err, msgHdr); err != nil {
					return err
				}
				break
			}
			// RFC 5036 Section 3.5.3: "If there is no matching Hello adjacency,
			// the LSR MUST send a Session Rejected/No Hello Notification message
			// in response to the Initialization message and not establish the
			// session." The session was opened for one Hello adjacency, whose
			// LDP Identifier it holds, so a PDU header naming another label space
			// matches no adjacency of this session.
			if peerLSRID != s.peerLSRID || peerLabelSpace != s.peerLabelSpc {
				s.log.Warn("ldp: initialization rejected, no matching hello adjacency",
					fieldLSRID, netip.AddrFrom4(peerLSRID).String(), "label-space", peerLabelSpace,
					"want-lsr-id", netip.AddrFrom4(s.peerLSRID).String(), "want-label-space", s.peerLabelSpc)
				return s.rejectInit(statusSessionRejectedNoHello, msgHdr.MessageID, errNoHelloAdjacency)
			}
			// RFC 5036 Section 3.5.3: "Two octet unsigned integer containing the
			// version number of the protocol.  This version of the specification
			// specifies LDP protocol version 1."
			// A session proposing any other version is rejected rather than
			// negotiated, with the Bad Protocol Version status code of Section 3.9.
			if initMsg.ProtocolVersion != ldpVersion {
				s.log.Warn("ldp: initialization rejected, unsupported protocol version",
					"version", initMsg.ProtocolVersion, "want", ldpVersion)
				return s.rejectInit(statusBadProtocolVersion, msgHdr.MessageID,
					fmt.Errorf("%w: initialization protocol version %d", errBadVersion, initMsg.ProtocolVersion))
			}
			// RFC 5036 Section 3.5.3: "Two octet unsigned non zero integer that
			// indicates the number of seconds that the sending LSR proposes for the
			// value of the KeepAlive Time."
			// Zero is outside what the field can carry, and the negotiation in
			// handleInit takes the smaller of the two proposals, so a zero would win
			// it and leave the hold time at zero: the next read deadline would be
			// now+0 and the session would die reported as a keepalive expiry. RFC 5036
			// Section 3.9 gives this refusal a status code of its own, Session
			// Rejected/Bad KeepAlive Time.
			if initMsg.KeepaliveTime == 0 {
				s.log.Warn("ldp: initialization rejected, peer proposed a KeepAlive Time of 0",
					"peer", s.peerAddr.String())
				return s.rejectInit(statusSessionRejectedBadKeepaliveTime, msgHdr.MessageID, errBadKeepaliveTime)
			}
			if s.handleInit(initMsg, peerLSRID) && onAccepted != nil {
				// Fire after handleInit has released s.mu so the callback can
				// safely send on the session without re-entering the lock.
				onAccepted()
			}
		case MsgTypeLabelMapping:
			lm, err := decodeLabelMapping(msgHdr.MessageID, msgBody)
			if err != nil {
				if err := s.ignoreUnknownTLV(err, msgHdr); err != nil {
					return err
				}
				break
			}
			// RFC 5036 Section 3.4.4.1: "If an LSR receives a message containing a
			// Hop Count TLV, it MUST check the hop count value to determine whether
			// the hop count has exceeded its configured maximum allowable value.
			// If so, it MUST behave as if the containing message has traversed a
			// loop by sending a Notification message signaling Loop Detected in
			// reply to the sender of the message." The mapping is not applied: a
			// looped label is one ze must not forward on.
			if lm.HasHopCount && lm.HopCount > s.hopCountMax {
				s.log.Warn("ldp: label mapping dropped, hop count exceeds the maximum",
					"fec", lm.FEC.Prefix.String(), "hop-count", lm.HopCount, "max", s.hopCountMax)
				if err := s.sendNotification(statusLoopDetected, msgHdr.MessageID, msgHdr.Type); err != nil {
					return err
				}
				break
			}
			if onLabel != nil {
				onLabel(lm, peerLSRID)
			}
		case MsgTypeLabelWithdraw:
			lw, err := s.decodeLabelWithdraw(msgHdr.MessageID, msgBody)
			if err != nil {
				if err := s.ignoreUnknownTLV(err, msgHdr); err != nil {
					return err
				}
				break
			}
			if onWithdraw != nil {
				onWithdraw(lw, peerLSRID)
			}
		case MsgTypeAddress:
			am, err := decodeAddressList(msgHdr.MessageID, msgBody)
			if err != nil {
				if err := s.ignoreUnknownTLV(err, msgHdr); err != nil {
					return err
				}
				break
			}
			if !s.addPeerAddresses(am.Addresses) {
				s.reportLimit(errTooManyAddresses)
			}
			s.log.Debug("ldp: peer addresses learned", "count", len(am.Addresses))
		case MsgTypeAddressWithdraw:
			am, err := decodeAddressList(msgHdr.MessageID, msgBody)
			if err != nil {
				if err := s.ignoreUnknownTLV(err, msgHdr); err != nil {
					return err
				}
				break
			}
			s.removePeerAddresses(am.Addresses)
			s.log.Debug("ldp: peer addresses withdrawn", "count", len(am.Addresses))
		case MsgTypeNotification:
			nm, err := decodeNotification(msgHdr.MessageID, msgBody)
			if err != nil {
				if err := s.ignoreUnknownTLV(err, msgHdr); err != nil {
					return err
				}
				break
			}
			// RFC 5036 Section 3.5.1.1: "When an LSR receives a Notification
			// message that carries a Status Code that indicates a fatal error, it
			// SHOULD terminate the LDP session immediately by closing the session
			// TCP connection and discard all state associated with the session".
			// Returning ends the read loop, and the caller closes the connection
			// and drops the peer's bindings.
			//
			// The problem is the session ending, which reportSessionEnd WARNs and
			// raises under doctor-ldp-session-ended with this error as its cause, so
			// the error carries the status and the message type it refers to, and
			// this line only records the PDU at INFO: a second WARN would report the
			// one end twice.
			if nm.Status&statusFatalBit != 0 {
				s.log.Info("ldp: fatal notification received, closing the session",
					"status", nm.Status, "refers-to", nm.ReferMessageType)
				return fmt.Errorf("%w: status %#08x, refers to message type %#04x",
					errPeerFatalNotification, nm.Status, nm.ReferMessageType)
			}
			s.log.Info("ldp: advisory notification received",
				"status", nm.Status, "refers-to", nm.ReferMessageType)
		case MsgTypeLabelRequest, MsgTypeLabelRelease, MsgTypeLabelAbortReq:
			s.log.Debug("ldp: unhandled message type", "type", msgHdr.Type)
		default:
			s.log.Warn("ldp: unknown message type", "type", msgHdr.Type)
		}

		off = msgEnd
	}
	return nil
}

func (s *Session) decodeLabelWithdraw(msgID uint32, msgBody []byte) (labelWithdrawMessage, error) {
	lw := labelWithdrawMessage{MessageID: msgID}
	for bOff := 0; bOff < len(msgBody); {
		tlv, n, err := DecodeTLV(msgBody[bOff:])
		if err != nil {
			return lw, err
		}
		switch tlv.Type {
		case TLVTypeFEC:
			fec, err := decodeFECElement(tlv.Value)
			if err != nil {
				return lw, err
			}
			lw.FEC = fec
		case TLVTypeGenericLabel:
			label, err := decodeGenericLabel(tlv.Value)
			if err != nil {
				return lw, err
			}
			lw.Label = label
			lw.HasLabel = true
		default:
			if err := skipTLV(tlv); err != nil {
				return lw, err
			}
		}
		bOff += n
	}
	return lw, nil
}

// ignoreUnknownTLV applies RFC 5036 Section 3.3 to a decode error. An unknown
// TLV with the U bit clear draws an Unknown TLV Notification naming the message
// it arrived in, and the message is ignored, so it returns nil and the caller
// goes on to the next message. A message without a mandatory parameter is ignored
// in the same way, with a Missing Message Parameters Notification (Section
// 3.5.1.2.1). Any other decode error is returned and ends the session, through
// refuseMalformedTLV, which first tells the peer when the error is a malformed
// TLV Value.
func (s *Session) ignoreUnknownTLV(err error, msgHdr MessageHeader) error {
	if errors.Is(err, errMissingParameter) {
		if !s.incompleteReported {
			s.incompleteReported = true
			reportMessageIgnored(s.log, s.peerAddr.String(), err)
		}
		return s.sendNotification(statusMissingMessageParameters, msgHdr.MessageID, msgHdr.Type)
	}
	var unknown *unknownTLVError
	if !errors.As(err, &unknown) {
		return s.refuseMalformedTLV(err, msgHdr)
	}
	s.log.Warn("ldp: message ignored, it carries an unknown TLV with the U bit clear",
		"message-type", msgHdr.Type, "tlv-type", unknown.Type)
	return s.sendNotification(statusUnknownTLV, msgHdr.MessageID, msgHdr.Type)
}

// refuseMalformedTLV returns err, which ends the read loop, so the caller closes
// the transport connection and drops the peer's bindings. When err is a malformed
// TLV Value it first sends the fatal Notification that names the message. Every
// other error is returned with nothing sent.
//
// A write failure is logged and not returned, as in rejectInit: err is what the
// caller has to see.
func (s *Session) refuseMalformedTLV(err error, msgHdr MessageHeader) error {
	if !errors.Is(err, errMalformedTLVValue) {
		return err
	}
	// RFC 5036 Section 3.5.1.2.2: "It is a fatal error signaled by the Malformed
	// TLV Value Status Code."
	if sendErr := s.sendNotification(statusMalformedTLVValue, msgHdr.MessageID, msgHdr.Type); sendErr != nil {
		s.log.Warn("ldp: the malformed TLV value notification could not be sent",
			"code", codeLDPSessionEnded, "peer", s.peerAddr.String(), "message-type", msgHdr.Type,
			"error", sendErr, "fix", showNeighborCommand)
	}
	return fmt.Errorf("%w, in message type %#04x", err, msgHdr.Type)
}

// rejectInit NAKs an Initialization message ze will not accept: it sends the
// Notification carrying status, then returns cause so the read loop ends and the
// caller closes the transport connection. RFC 5036 Section 3.5.1.1: "In this
// case, after sending the Notification message the LSR SHOULD terminate the LDP
// session by closing the session TCP connection and discard all state associated
// with the session, including all label-FEC bindings learned via the session."
//
// A write failure is logged and not returned. The peer is already being refused,
// so cause is what the caller has to see; replacing it with a socket error would
// hide which parameter was unacceptable.
func (s *Session) rejectInit(status, initMsgID uint32, cause error) error {
	if err := s.sendNotification(status, initMsgID, MsgTypeInitialize); err != nil {
		s.log.Warn("ldp: the rejection notification could not be sent",
			"status", status, "error", err)
	}
	return cause
}

// reportLimit reports the first limit the peer reached in this session. Only the
// ReadLoop goroutine calls it: the peer chooses how often it happens.
func (s *Session) reportLimit(err error) {
	if s.limitReported {
		return
	}
	s.limitReported = true
	reportNeighborLimit(s.log, s.PeerAddr().String(), err)
}

// badMessageLength tells the peer that the length of msg is wrong, and answers the
// error that ends the session.
func (s *Session) badMessageLength(msg MessageHeader) error {
	cause := fmt.Errorf("%w: type %#04x, length %d", errBadMessageLength, msg.Type, msg.Length)
	if err := s.sendNotification(statusBadMessageLength, msg.MessageID, msg.Type); err != nil {
		return fmt.Errorf("%w, and the notification could not be sent: %w", cause, err)
	}
	return cause
}

// keepaliveTimerExpired tells the peer that ze's KeepAlive Timer expired, then
// returns errKeepaliveExpiry so the caller closes the transport connection. It
// runs in every state the timer is armed in: OPENSENT and OPENREC NAK a Timeout
// with the same code, because the timer that expired is the same one.
//
// A write failure is logged once and not returned: the session ends either way,
// and the caller has to see that the timer expired, not the socket error.
func (s *Session) keepaliveTimerExpired() error {
	// RFC 5036 Section 2.5.4, OPERATIONAL: "Timeout NON EXISTENT Action:
	// Transmit Shutdown msg and close transport connection". The same section:
	// "Note that a Shutdown message is implemented as a Notification message
	// with a Status TLV indicating a fatal error." RFC 5036 Section 3.5.1.2.3:
	// "This is a fatal error signaled by the KeepAlive Timer Expired Status
	// Code." The expiry answers no peer message, so both references are zero
	// (Section 3.4.6).
	if err := s.sendNotification(statusKeepaliveTimerExpired, 0, 0); err != nil {
		s.log.Warn("ldp: the keepalive timer expired notification could not be sent",
			"peer", s.peerAddr.String(), "status", statusKeepaliveTimerExpired, "error", err)
	}
	return errKeepaliveExpiry
}

// sendNotification sends a Notification message carrying one Status TLV.
// status is a 32-bit Status Code of RFC 5036 Section 3.9. referMsgID and
// referMsgType name the peer message the status answers, and both are zero when
// it answers no particular message (RFC 5036 Section 3.4.6).
//
// The write is bounded by notificationWriteTimeout: a peer that has stopped
// reading MUST NOT be able to hold the read loop open by never draining its
// receive window. The deadline is armed BEFORE writeMu is taken, so it also
// fails a KeepAlive blocked under writeMu on that peer, and the wait for the
// lock and the write share one budget. A fatal status (E bit set) refuses every
// later write, sent or not, so it is the last PDU of the session. An advisory
// status (E bit clear) leaves the session up, so its deadline is cleared before
// writeMu is released: the writes that follow carry no deadline of their own.
// Every caller runs on the ReadLoop goroutine, so that clear never undoes the
// deadline of a concurrent fatal Notification.
func (s *Session) sendNotification(status, referMsgID uint32, referMsgType uint16) error {
	var buf [64]byte
	msgID := s.nextMsgID.Add(1)

	bodyLen := encodeNotification(buf[ldpHeaderLen:], notificationMessage{
		MessageID:        msgID,
		Status:           status,
		ReferMessageID:   referMsgID,
		ReferMessageType: referMsgType,
	})

	pduLen := uint16(bodyLen + 6)
	encodePDUHeader(buf[:], PDUHeader{
		Version:    ldpVersion,
		PDULength:  pduLen,
		LSRID:      s.localLSRID,
		LabelSpace: s.localLabelSpc,
	})

	pdu := buf[:ldpHeaderLen+bodyLen]

	if err := s.conn.SetWriteDeadline(time.Now().Add(notificationWriteTimeout)); err != nil {
		return err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	if s.writeRefusal != nil {
		return s.writeRefusal
	}
	if status&statusFatalBit != 0 {
		s.writeRefusal = errFatalNotificationSent
		return s.writeLocked(pdu)
	}
	if err := s.writeLocked(pdu); err != nil {
		return err
	}
	return s.conn.SetWriteDeadline(time.Time{})
}

// keepaliveReceived applies a received KeepAlive to the FSM. It returns true when
// the KeepAlive makes the session operational, which happens once.
func (s *Session) keepaliveReceived() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.state != StateOpenReceived {
		return false
	}
	if !s.initAccepted {
		return false
	}
	// RFC 5036 Section 2.5.3: "When LSR1 has received both an acceptable
	// Initialization message and a KeepAlive message, the session is operational
	// from LSR1's point of view."
	s.state = StateOperational
	return true
}

// handleInit applies a received Initialization message and advances the FSM.
// It returns true when ze, in OPENSENT, accepts the message: the session moves to
// OPENREC and the caller MUST reply with a KeepAlive. The session becomes
// operational only on the peer's KeepAlive (keepaliveReceived).
//
// The caller MUST have accepted msg first: processMessages rejects an
// unacceptable Initialization before it gets here, so msg.KeepaliveTime is
// non-zero and msg.ProtocolVersion is 1. handleInit only ever LOWERS the
// negotiated keepalive, so a zero reaching it would zero the hold time.
func (s *Session) handleInit(msg initMessage, peerLSRID [4]byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.peerLSRID = peerLSRID
	negotiatedKA := msg.KeepaliveTime
	localKA := uint16(s.keepaliveTime.Seconds())
	if negotiatedKA > localKA {
		negotiatedKA = localKA
	}
	s.keepaliveTime = time.Duration(negotiatedKA) * time.Second
	// RFC 5036 Section 3.5.3: "The receiving LSR MUST calculate the value of the
	// KeepAlive Timer by using the smaller of its proposed KeepAlive Time and the
	// KeepAlive Time received in the PDU." The timer is the negotiated time
	// itself, not a multiple of it: ReadLoop arms it as the read deadline.
	s.holdTime = s.keepaliveTime
	// RFC 5036 Section 3.5.4.1: "An LSR MUST arrange that its peer receive an
	// LDP message from it at least every KeepAlive Time period." The sender may
	// be waiting out a period sized from ze's own proposal, which can exceed the
	// value just negotiated, so it is told to re-arm now.
	select {
	case s.keepaliveChanged <- struct{}{}:
	default:
	}

	// RFC 5036 Section 3.5.3: "The receiving LSR MUST calculate the maximum PDU
	// length for the session by using the smaller of its and its peer's
	// proposals for Max PDU Length." A proposal "of 255 or less specifies the
	// default maximum length of 4096 octets", so it is read as 4096 and never as
	// a literal length below what one PDU header needs.
	peerMaxPDU := msg.MaxPDULength
	if peerMaxPDU <= maxPDULengthDefaultThreshold {
		peerMaxPDU = DefaultMaxPDULength
	}
	if peerMaxPDU < s.maxPDU {
		s.maxPDU = peerMaxPDU
	}
	// msg.OnDemand is not negotiated: the session is not on a label-controlled
	// ATM or Frame Relay link, so "Otherwise, Downstream Unsolicited MUST be
	// used" (RFC 5036 Section 3.5.3), whatever the peer proposed. Downstream
	// Unsolicited is always acceptable to ze, so no Session Rejected/Parameters
	// Advertisement Mode is ever owed here.

	switch s.state {
	case StateOpenSent:
		// RFC 5036 Section 2.5.4: "OPENSENT  Receive acceptable Initialization
		// msg  OPENREC  Action: Transmit KeepAlive msg". The session is not yet
		// operational: that waits for the peer's KeepAlive (keepaliveReceived).
		s.state = StateOpenReceived
		s.initAccepted = true
		return true
	case StateInitialized:
		s.state = StateOpenReceived
	case StateNonExistent, StateOpenReceived, StateOperational:
		s.log.Warn("ldp: init received in unexpected state", "state", s.state.String())
	default:
		panic("BUG: invalid LDP session state")
	}
	return false
}
