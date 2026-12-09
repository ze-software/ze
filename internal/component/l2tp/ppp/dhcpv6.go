// Design: docs/research/l2tpv2-ze-integration.md -- DHCPv6-PD codec for BNG PPP sessions
// RFC: standards/rfc/short/rfc9915.md -- RFC 9915 delegating-router server role for IA_PD
// Related: ra.go -- Router Advertisement sent before DHCPv6
// Related: session_run.go -- afterLCPOpen starts DHCPv6 goroutine

package ppp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
	"net/netip"
)

// DHCPv6 message types (RFC 9915 Section 7.3).
const (
	DHCPv6Solicit   uint8 = 1
	DHCPv6Advertise uint8 = 2
	DHCPv6Request   uint8 = 3
	DHCPv6Renew     uint8 = 5
	DHCPv6Rebind    uint8 = 6
	DHCPv6Reply     uint8 = 7
	DHCPv6Release   uint8 = 8
	DHCPv6InfoReq   uint8 = 11
)

// DHCPv6 option codes, each defined in the RFC 9915 section beside it, except
// the DNS servers option, which RFC 3646 defines.
const (
	D6OptClientID   uint16 = 1  // RFC 9915 Section 21.2
	D6OptServerID   uint16 = 2  // RFC 9915 Section 21.3
	D6OptIAPD       uint16 = 25 // RFC 9915 Section 21.21
	D6OptIAPrefix   uint16 = 26 // RFC 9915 Section 21.22
	D6OptStatusCode uint16 = 13 // RFC 9915 Section 21.13
	D6OptDNSServers uint16 = 23 // RFC 3646 Section 3
)

// DHCPv6 status codes (RFC 9915 Section 21.13).
const (
	D6StatusSuccess       uint16 = 0
	D6StatusNoBinding     uint16 = 3
	D6StatusNoPrefixAvail uint16 = 6
)

// DUID types (RFC 9915 Section 11.1).
const (
	DUIDTypeLLT uint16 = 1
	DUIDTypeEN  uint16 = 2
	DUIDTypeLL  uint16 = 3
)

// DHCPv6DUID represents a DHCP Unique Identifier.
type DHCPv6DUID struct {
	Type          uint16
	HWType        uint16 // for LLT and LL
	Time          uint32 // for LLT only
	EnterpriseNum uint32 // for EN only
	ID            []byte
}

// DHCPv6IAPrefix is one IA Prefix option (RFC 9915 Section 21.22), decoded.
type DHCPv6IAPrefix struct {
	PrefLifetime  uint32
	ValidLifetime uint32
	PrefixLen     uint8
	Prefix        netip.Prefix
}

// dHCPv6Message is a parsed DHCPv6 message. Its IA_PD options are not
// decoded: iaPDs walks them in the received buffer, so the message MUST NOT
// outlive the buffer parseDHCPv6 read it from.
type dHCPv6Message struct {
	Type          uint8
	TransactionID [3]byte
	ClientID      *DHCPv6DUID
	ServerID      *DHCPv6DUID
	StatusCode    *uint16
	// options is the message's option area. parseDHCPv6 checked that every
	// option in it is framed and that every IA_PD holds its fixed fields.
	options []byte
	// iaPDEntries is the number of IA_PD options in options.
	iaPDEntries int
}

// A DUID is a 2-octet type code followed by its identifier. The identifier
// bounds also cap what a crafted packet can make parseDUID allocate.
//
// RFC 9915 Section 11.1: "The length of the DUID (not including the type
// code) is at least 1 octet and at most 128 octets."
const (
	duidTypeLen     = 2
	duidIDOctetsMin = 1
	duidIDOctetsMax = 128
	duidOctetsMin   = duidTypeLen + duidIDOctetsMin
	duidOctetsMax   = duidTypeLen + duidIDOctetsMax
)

// The fixed sizes of the options the server reads and writes.
const (
	// optionHeaderOctets is option-code and option-len (RFC 9915 Section 21.1).
	optionHeaderOctets = 4
	// iaPDFixedOctets is the IAID, T1 and T2 of an IA_PD (RFC 9915 Section 21.21).
	iaPDFixedOctets = 12
	// iaPrefixBodyOctets is the preferred and valid lifetimes, the prefix
	// length and the 16-octet prefix of an IA Prefix (RFC 9915 Section 21.22).
	iaPrefixBodyOctets = 25
	// statusCodeFixedOctets is the status-code of a Status Code option
	// (RFC 9915 Section 21.13), before its status message.
	statusCodeFixedOctets = 2
)

var (
	errDHCPv6TooShort       = errors.New("dhcpv6: message too short")
	errDHCPv6OptOverrun     = errors.New("dhcpv6: option length exceeds packet")
	errDHCPv6BadDUID        = errors.New("dhcpv6: DUID too short")
	errDHCPv6DUIDTooBig     = errors.New("dhcpv6: DUID exceeds maximum length")
	errDHCPv6IAPDTooShort   = errors.New("dhcpv6: IA_PD too short")
	errDHCPv6BufferTooSmall = errors.New("dhcpv6: reply exceeds buffer")
)

// parseDHCPv6 parses a DHCPv6 message from wire bytes. It decodes the
// identifiers and the status code, and checks every option's framing and
// every IA_PD's fixed fields without decoding the IA_PDs: a message may carry
// any number of them, and the server walks them with iaPDs.
func parseDHCPv6(buf []byte) (*dHCPv6Message, error) {
	if len(buf) < 4 {
		return nil, errDHCPv6TooShort
	}

	msg := &dHCPv6Message{
		Type:    buf[0],
		options: buf[4:],
	}
	copy(msg.TransactionID[:], buf[1:4])

	off := 4
	for off < len(buf) {
		if len(buf)-off < optionHeaderOctets {
			return nil, errDHCPv6OptOverrun
		}
		optCode := binary.BigEndian.Uint16(buf[off:])
		optLen := int(binary.BigEndian.Uint16(buf[off+2:]))
		off += optionHeaderOctets
		if off+optLen > len(buf) {
			return nil, errDHCPv6OptOverrun
		}
		data := buf[off : off+optLen]

		switch optCode {
		case D6OptClientID:
			duid, err := parseDUID(data)
			if err != nil {
				return nil, err
			}
			msg.ClientID = duid
		case D6OptServerID:
			duid, err := parseDUID(data)
			if err != nil {
				return nil, err
			}
			msg.ServerID = duid
		case D6OptIAPD:
			if len(data) < iaPDFixedOctets {
				return nil, errDHCPv6IAPDTooShort
			}
			msg.iaPDEntries++
		case D6OptStatusCode:
			if len(data) >= statusCodeFixedOctets {
				code := binary.BigEndian.Uint16(data)
				msg.StatusCode = &code
			}
		}
		off += optLen
	}
	return msg, nil
}

// iaPDs yields every IA_PD option of the message in wire order, each a view
// into the received buffer.
func (m *dHCPv6Message) iaPDs() iter.Seq[dhcpv6IAPD] {
	return func(yield func(dhcpv6IAPD) bool) {
		for code, body := range dhcpv6Options(m.options) {
			if code != D6OptIAPD {
				continue
			}
			if !yield(dhcpv6IAPD(body)) {
				return
			}
		}
	}
}

// dhcpv6Options yields the code and body of each option in area, in wire
// order, and stops at the first option whose header or body overruns area.
//
// Wire format (RFC 9915 Section 21.1):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-------------------------------+-------------------------------+
//	|          option-code          |           option-len          |  off 0
//	+-------------------------------+-------------------------------+
//	.                 option-data (option-len octets)               .  off 4
//	+---------------------------------------------------------------+
func dhcpv6Options(area []byte) iter.Seq2[uint16, []byte] {
	return func(yield func(uint16, []byte) bool) {
		off := 0
		for len(area)-off >= optionHeaderOctets {
			code := binary.BigEndian.Uint16(area[off:])
			end := off + optionHeaderOctets + int(binary.BigEndian.Uint16(area[off+2:]))
			if end > len(area) {
				return
			}
			if !yield(code, area[off+optionHeaderOctets:end]) {
				return
			}
			off = end
		}
	}
}

// dhcpv6IAPD is the body of one received IA_PD option, a view into the
// message: parseDHCPv6 checked it holds at least its fixed 12 octets.
//
// Wire format (RFC 9915 Section 21.21, the option-data of OPTION_IA_PD):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+---------------------------------------------------------------+
//	|                         IAID (4 octets)                       |  off 0
//	+---------------------------------------------------------------+
//	|                              T1                               |  off 4
//	+---------------------------------------------------------------+
//	|                              T2                               |  off 8
//	+---------------------------------------------------------------+
//	.                       IA_PD-options                           .  off 12
//	+---------------------------------------------------------------+
type dhcpv6IAPD []byte

// IAID returns the IA_PD's identity association identifier.
func (p dhcpv6IAPD) IAID() uint32 { return binary.BigEndian.Uint32(p) }

// Prefixes yields each IA Prefix option the IA_PD carries, in wire order. An
// IA Prefix shorter than its 25 fixed octets is skipped, and a sub-option that
// overruns the IA_PD ends the walk.
func (p dhcpv6IAPD) Prefixes() iter.Seq[DHCPv6IAPrefix] {
	return func(yield func(DHCPv6IAPrefix) bool) {
		for code, body := range dhcpv6Options(p[iaPDFixedOctets:]) {
			if code != D6OptIAPrefix {
				continue
			}
			if len(body) < iaPrefixBodyOctets {
				continue
			}
			if !yield(parseIAPrefix(body)) {
				return
			}
		}
	}
}

func parseDUID(data []byte) (*DHCPv6DUID, error) {
	// RFC 9915 Section 11.1: "The length of the DUID (not including the type
	// code) is at least 1 octet and at most 128 octets."
	if len(data) < duidOctetsMin {
		return nil, errDHCPv6BadDUID
	}
	if len(data) > duidOctetsMax {
		return nil, errDHCPv6DUIDTooBig
	}
	d := &DHCPv6DUID{
		Type: binary.BigEndian.Uint16(data),
	}
	rest := data[2:]

	switch d.Type {
	case DUIDTypeLLT:
		if len(rest) < 6 {
			return nil, errDHCPv6BadDUID
		}
		d.HWType = binary.BigEndian.Uint16(rest)
		d.Time = binary.BigEndian.Uint32(rest[2:])
		d.ID = make([]byte, len(rest)-6)
		copy(d.ID, rest[6:])
	case DUIDTypeEN:
		if len(rest) < 4 {
			return nil, errDHCPv6BadDUID
		}
		d.EnterpriseNum = binary.BigEndian.Uint32(rest)
		d.ID = make([]byte, len(rest)-4)
		copy(d.ID, rest[4:])
	case DUIDTypeLL:
		if len(rest) < 2 {
			return nil, errDHCPv6BadDUID
		}
		d.HWType = binary.BigEndian.Uint16(rest)
		d.ID = make([]byte, len(rest)-2)
		copy(d.ID, rest[2:])
	default:
		d.ID = make([]byte, len(rest))
		copy(d.ID, rest)
	}
	return d, nil
}

// parseIAPrefix decodes the 25-octet body of an IA Prefix option (see
// dhcpv6Reply.iaPrefix for its layout).
func parseIAPrefix(data []byte) DHCPv6IAPrefix {
	var addr [16]byte
	copy(addr[:], data[9:25])
	return DHCPv6IAPrefix{
		PrefLifetime:  binary.BigEndian.Uint32(data),
		ValidLifetime: binary.BigEndian.Uint32(data[4:]),
		PrefixLen:     data[8],
		Prefix:        netip.PrefixFrom(netip.AddrFrom16(addr), int(data[8])),
	}
}

// dhcpv6ReplyOctetsMax bounds an Advertise or Reply this server writes: the
// IPv6 minimum link MTU of 1280 octets less the IPv6 and UDP headers, so no
// reply needs fragmenting on any link.
const dhcpv6ReplyOctetsMax = 1280 - 40 - 8

// dhcpv6Reply writes one Advertise or Reply into a fixed buffer, option by
// option. A write that does not fit writes nothing and records the error, and
// every later write is skipped, so bytes returns that error rather than a
// truncated message. NOT safe for concurrent use.
type dhcpv6Reply struct {
	buf []byte
	off int
	err error
}

// room reports whether n more octets fit, and records the error on the first
// write that does not.
func (w *dhcpv6Reply) room(n int) bool {
	if w.err != nil {
		return false
	}
	if n <= len(w.buf)-w.off {
		return true
	}
	w.err = fmt.Errorf("%w: needs at least %d bytes but buffer has %d", errDHCPv6BufferTooSmall, w.off+n, len(w.buf))
	return false
}

// bytes returns the reply written so far, or the error of the first write
// that did not fit.
func (w *dhcpv6Reply) bytes() ([]byte, error) {
	if w.err != nil {
		return nil, w.err
	}
	return w.buf[:w.off], nil
}

// header writes the message header and the two identifier options every
// Advertise and Reply of this server carries.
//
// RFC 9915 Section 18.3.9: "The server includes its server identifier in a
// Server Identifier option (see Section 21.3) and copies the Client
// Identifier option (see Section 21.2) from the Solicit message into the
// Advertise message."
// RFC 9915 Section 18.3.4: "The server MUST include in the Reply message a
// Server Identifier option (see Section 21.3) containing the server's DUID and
// the Client Identifier option (see Section 21.2) from the Renew message."
// Sections 18.3.2, 18.3.5 and 18.3.7 say the same of the Request, the Rebind
// and the Release.
//
// Wire format (RFC 9915 Section 8 message header, Section 21.3 Server
// Identifier, Section 21.2 Client Identifier):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+---------------+-----------------------------------------------+
//	|   msg-type    |   transaction-id of the client's message      |  off 0
//	+---------------+---------------+-------------------------------+
//	|     OPTION_SERVERID (2)       |   option-len (server DUID)    |  off 4
//	+-------------------------------+-------------------------------+
//	.                        server DUID                            .
//	+-------------------------------+-------------------------------+
//	|     OPTION_CLIENTID (1)       |   option-len (client DUID)    |
//	+-------------------------------+-------------------------------+
//	.               client DUID from the client's message           .
//	+---------------------------------------------------------------+
func (w *dhcpv6Reply) header(msgType uint8, transactionID [3]byte, server, client *DHCPv6DUID) {
	if !w.room(4) {
		return
	}
	w.buf[w.off] = msgType
	copy(w.buf[w.off+1:w.off+4], transactionID[:])
	w.off += 4
	w.duidOption(D6OptServerID, server)
	w.duidOption(D6OptClientID, client)
}

func (w *dhcpv6Reply) duidOption(optCode uint16, d *DHCPv6DUID) {
	if !w.room(duidOptionLen(d)) {
		return
	}
	w.off += writeDUIDOption(w.buf[w.off:], optCode, d)
}

// statusCode writes a Status Code option, at the top level of the message or
// inside the IA_PD the caller has open.
//
// Wire format (RFC 9915 Section 21.13):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-------------------------------+-------------------------------+
//	|    OPTION_STATUS_CODE (13)    |    option-len (2 + message)   |  off 0
//	+-------------------------------+-------------------------------+
//	|          status-code          |  status-message (UTF-8)       .  off 4
//	+-------------------------------+-------------------------------+
func (w *dhcpv6Reply) statusCode(code uint16, message string) {
	n := optionHeaderOctets + statusCodeFixedOctets + len(message)
	if !w.room(n) {
		return
	}
	b := w.buf[w.off:]
	binary.BigEndian.PutUint16(b, D6OptStatusCode)
	binary.BigEndian.PutUint16(b[2:], uint16(statusCodeFixedOctets+len(message)))
	binary.BigEndian.PutUint16(b[4:], code)
	copy(b[6:], message)
	w.off += n
}

// openIAPD writes the header, IAID, T1 and T2 of an IA_PD option and returns
// the offset it starts at. The caller writes the IA_PD-options, then MUST call
// closeIAPD with that offset to fill in the option length.
//
// Wire format (RFC 9915 Section 21.21):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-------------------------------+-------------------------------+
//	|        OPTION_IA_PD (25)      |  option-len (closeIAPD)       |  off 0
//	+-------------------------------+-------------------------------+
//	|                         IAID (4 octets)                       |  off 4
//	+---------------------------------------------------------------+
//	|                              T1                               |  off 8
//	+---------------------------------------------------------------+
//	|                              T2                               |  off 12
//	+---------------------------------------------------------------+
//	.                       IA_PD-options                           .  off 16
//	+---------------------------------------------------------------+
func (w *dhcpv6Reply) openIAPD(iaid, t1, t2 uint32) int {
	start := w.off
	if !w.room(optionHeaderOctets + iaPDFixedOctets) {
		return start
	}
	b := w.buf[w.off:]
	binary.BigEndian.PutUint16(b, D6OptIAPD)
	binary.BigEndian.PutUint32(b[4:], iaid)
	binary.BigEndian.PutUint32(b[8:], t1)
	binary.BigEndian.PutUint32(b[12:], t2)
	w.off += optionHeaderOctets + iaPDFixedOctets
	return start
}

// closeIAPD fills in the option-len of the IA_PD openIAPD started at start.
// MUST be called after openIAPD and the IA_PD-options. The reply buffer is
// smaller than 65535 octets, so the length always fits its field.
func (w *dhcpv6Reply) closeIAPD(start int) {
	if w.err != nil {
		return
	}
	binary.BigEndian.PutUint16(w.buf[start+2:], uint16(w.off-start-optionHeaderOctets))
}

// iaPrefix writes an IA Prefix option inside the IA_PD the caller has open.
//
// Wire format (RFC 9915 Section 21.22):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-------------------------------+-------------------------------+
//	|     OPTION_IAPREFIX (26)      |        option-len (25)        |  off 0
//	+-------------------------------+-------------------------------+
//	|                      preferred-lifetime                       |  off 4
//	+---------------------------------------------------------------+
//	|                        valid-lifetime                         |  off 8
//	+---------------+-----------------------------------------------+
//	| prefix-length |  IPv6-prefix (16 octets) ...                  |  off 12
//	+---------------+-----------------------------------------------+
//	.                  ... IPv6-prefix, to off 29                   .  off 13
//	+---------------------------------------------------------------+
func (w *dhcpv6Reply) iaPrefix(prefix netip.Prefix, preferred, valid uint32) {
	if !w.room(optionHeaderOctets + iaPrefixBodyOctets) {
		return
	}
	b := w.buf[w.off:]
	binary.BigEndian.PutUint16(b, D6OptIAPrefix)
	binary.BigEndian.PutUint16(b[2:], iaPrefixBodyOctets)
	binary.BigEndian.PutUint32(b[4:], preferred)
	binary.BigEndian.PutUint32(b[8:], valid)
	b[12] = uint8(prefix.Bits())
	addr := prefix.Addr().As16()
	copy(b[13:29], addr[:])
	w.off += optionHeaderOctets + iaPrefixBodyOctets
}

// statusIAPD writes an IA_PD that carries no prefix, only a Status Code with
// the given code and status message. Its T1 and T2 are 0: it holds no lease
// to renew.
//
// RFC 9915 Section 18.3.7: "For each IA in the Release message for which the
// server has no binding information, the server adds an IA option using the
// IAID from the Release message and includes a Status Code option with the
// value NoBinding in the IA option.  No other options are included in the IA
// option."
// RFC 9915 Section 18.3.9: "If the server will not assign any prefixes to an
// IA_PD in subsequent Request messages from the client, the server MUST
// include the IA_PD option (see Section 21.21) in the Advertise message with
// no prefixes in the IA_PD option and a Status Code option encapsulated in the
// IA_PD containing status code NoPrefixAvail."
func (w *dhcpv6Reply) statusIAPD(iaid uint32, code uint16, message string) {
	start := w.openIAPD(iaid, 0, 0)
	w.statusCode(code, message)
	w.closeIAPD(start)
}

// duidLen reports the bytes writeDUID writes for d, mirroring its type switch.
func duidLen(d *DHCPv6DUID) int {
	n := 2 // Type
	switch d.Type {
	case DUIDTypeLLT:
		n += 2 + 4 // HWType + Time
	case DUIDTypeEN:
		n += 4 // EnterpriseNum
	case DUIDTypeLL:
		n += 2 // HWType
	}
	return n + len(d.ID)
}

// duidOptionLen reports the bytes writeDUIDOption writes: the 4-byte option
// header plus the DUID body.
func duidOptionLen(d *DHCPv6DUID) int { return optionHeaderOctets + duidLen(d) }

func writeDUIDOption(buf []byte, optCode uint16, d *DHCPv6DUID) int {
	binary.BigEndian.PutUint16(buf, optCode)
	duidStart := optionHeaderOctets
	n := writeDUID(buf[duidStart:], d)
	binary.BigEndian.PutUint16(buf[2:], uint16(n))
	return duidStart + n
}

func writeDUID(buf []byte, d *DHCPv6DUID) int {
	binary.BigEndian.PutUint16(buf, d.Type)
	off := 2
	switch d.Type {
	case DUIDTypeLLT:
		binary.BigEndian.PutUint16(buf[off:], d.HWType)
		off += 2
		binary.BigEndian.PutUint32(buf[off:], d.Time)
		off += 4
		copy(buf[off:], d.ID)
		off += len(d.ID)
	case DUIDTypeEN:
		binary.BigEndian.PutUint32(buf[off:], d.EnterpriseNum)
		off += 4
		copy(buf[off:], d.ID)
		off += len(d.ID)
	case DUIDTypeLL:
		binary.BigEndian.PutUint16(buf[off:], d.HWType)
		off += 2
		copy(buf[off:], d.ID)
		off += len(d.ID)
	default:
		copy(buf[off:], d.ID)
		off += len(d.ID)
	}
	return off
}
