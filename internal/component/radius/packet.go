// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS wire format
// RFC: standards/rfc/short/rfc2865.md -- Section 3 packet format and Response Authenticator
// RFC: standards/rfc/short/rfc2866.md -- Section 3 Accounting-Request Authenticator
// RFC: standards/rfc/short/rfc2869.md -- Section 5.14 Message-Authenticator on a response
// RFC: standards/rfc/short/rfc5176.md -- Section 2.3 Request Authenticator, Section 3.4 Message-Authenticator
// RFC: standards/rfc/short/rfc3579.md -- Section 3.2 Message-Authenticator on an Access-Request
// Related: dict.go -- packet codes and attribute type constants
// Related: attr.go -- attribute encode/decode helpers

package radius

import (
	"crypto/hmac"
	"crypto/md5" //nolint:gosec // RFC 2865 requires MD5 for authenticator computation
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
)

// Packet is a decoded RADIUS packet.
type Packet struct {
	Code          uint8
	Identifier    uint8
	Authenticator [AuthenticatorLen]byte
	Attrs         []Attr

	// OmitAcctDelayTime keeps Exchange from writing Acct-Delay-Time on this
	// Accounting-Request. RFC 2866 Section 5.13 gives the attribute a count of
	// "0-1", so a record without it is a conformant record.
	//
	// The decision and the value belong to different places, which is why this
	// is a field rather than a caller writing the attribute itself. Only the
	// author of the record knows which attributes the operator held back, and
	// only the client knows how long it has been trying to send. The zero value
	// writes the attribute, which is what a caller with no opinion wants.
	OmitAcctDelayTime bool
}

// Attr is a decoded RADIUS attribute (Type-Length-Value).
type Attr struct {
	Type  uint8
	Value []byte
}

// RandomAuthenticator generates a cryptographically random 16-byte authenticator.
func RandomAuthenticator() ([AuthenticatorLen]byte, error) {
	var auth [AuthenticatorLen]byte
	if _, err := rand.Read(auth[:]); err != nil {
		return auth, fmt.Errorf("radius: random authenticator: %w", err)
	}
	return auth, nil
}

// EncodeTo writes the packet into buf starting at offset off.
// Returns the number of bytes written. The caller MUST provide a
// buffer of at least MaxPacketLen bytes.
//
// RFC 2865 Section 3: Code(1) + Identifier(1) + Length(2) + Authenticator(16) + Attributes.
func (p *Packet) EncodeTo(buf []byte, off int) (int, error) {
	start := off

	if len(buf)-off < HeaderLen {
		return 0, errors.New("radius: buffer too small for header")
	}

	buf[off] = p.Code
	off++
	buf[off] = p.Identifier
	off++

	lengthPos := off
	off += 2

	copy(buf[off:off+AuthenticatorLen], p.Authenticator[:])
	off += AuthenticatorLen

	for _, a := range p.Attrs {
		// RFC 2865 Section 5: "Text of length zero (0) MUST NOT be sent; omit the
		// entire attribute instead." The next paragraph repeats it for String, and
		// address, integer and time are each four octets, so no RADIUS data type
		// has a legal zero-octet value. Omitting is what the RFC asks for.
		//
		// AppendTextAttr (attr.go) holds the same rule on the caller's side, where
		// the empty value is known by name. This is the paired check at the wire
		// boundary, so an attribute assembled any other way cannot go out empty.
		if len(a.Value) == 0 {
			continue
		}

		attrLen := 2 + len(a.Value)
		if attrLen > MaxAttrLen {
			return 0, fmt.Errorf("radius: attribute type %d too long (%d)", a.Type, attrLen)
		}
		if off+attrLen > start+MaxPacketLen {
			return 0, errors.New("radius: packet exceeds 4096 bytes")
		}
		buf[off] = a.Type
		buf[off+1] = uint8(attrLen)
		copy(buf[off+2:], a.Value)
		off += attrLen
	}

	totalLen := off - start
	binary.BigEndian.PutUint16(buf[lengthPos:], uint16(totalLen))

	return totalLen, nil
}

// Decode parses a RADIUS packet from wire bytes.
func Decode(data []byte) (*Packet, error) {
	if len(data) < MinPacketLen {
		return nil, fmt.Errorf("radius: packet too short (%d < %d)", len(data), MinPacketLen)
	}
	if len(data) > MaxPacketLen {
		return nil, fmt.Errorf("radius: packet too long (%d > %d)", len(data), MaxPacketLen)
	}

	pktLen := int(binary.BigEndian.Uint16(data[2:4]))
	if pktLen < MinPacketLen || pktLen > len(data) {
		return nil, fmt.Errorf("radius: invalid length field %d (data %d)", pktLen, len(data))
	}

	p := &Packet{
		Code:       data[0],
		Identifier: data[1],
	}
	copy(p.Authenticator[:], data[4:4+AuthenticatorLen])

	off := HeaderLen
	for off < pktLen {
		if off+2 > pktLen {
			return nil, errors.New("radius: truncated attribute header")
		}
		attrType := data[off]
		attrLen := int(data[off+1])
		if attrLen < 2 || off+attrLen > pktLen {
			return nil, fmt.Errorf("radius: invalid attribute length %d at offset %d", attrLen, off)
		}
		val := make([]byte, attrLen-2)
		copy(val, data[off+2:off+attrLen])
		p.Attrs = append(p.Attrs, Attr{Type: attrType, Value: val})
		off += attrLen
	}

	return p, nil
}

// FindAttr returns the value of the first attribute with the given type, or nil.
func (p *Packet) FindAttr(attrType uint8) []byte {
	for _, a := range p.Attrs {
		if a.Type == attrType {
			return a.Value
		}
	}
	return nil
}

// FindAllAttr returns all attribute values with the given type.
func (p *Packet) FindAllAttr(attrType uint8) [][]byte {
	var result [][]byte
	for _, a := range p.Attrs {
		if a.Type == attrType {
			result = append(result, a.Value)
		}
	}
	return result
}

// ResponseAuthenticator computes the expected response authenticator.
// RFC 2865 Section 3: MD5(Code+ID+Length+RequestAuth+Attributes+Secret).
func ResponseAuthenticator(code, id uint8, length uint16, requestAuth [AuthenticatorLen]byte, attrs, secret []byte) [AuthenticatorLen]byte {
	h := md5.New() //nolint:gosec // RFC 2865 mandates MD5
	h.Write([]byte{code, id})
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], length)
	h.Write(lenBuf[:])
	h.Write(requestAuth[:])
	h.Write(attrs)
	h.Write(secret)
	var auth [AuthenticatorLen]byte
	copy(auth[:], h.Sum(nil))
	return auth
}

// VerifyResponseAuth checks that a response packet's authenticator matches
// the expected value. Uses constant-time comparison.
func VerifyResponseAuth(response []byte, requestAuth [AuthenticatorLen]byte, secret []byte) bool {
	if len(response) < MinPacketLen {
		return false
	}
	pktLen := binary.BigEndian.Uint16(response[2:4])
	if int(pktLen) > len(response) {
		return false
	}
	expected := ResponseAuthenticator(
		response[0], response[1], pktLen,
		requestAuth, response[HeaderLen:pktLen], secret,
	)
	return subtle.ConstantTimeCompare(response[4:4+AuthenticatorLen], expected[:]) == 1
}

// VerifyCoARequestAuth checks the Request Authenticator of a CoA-Request or
// Disconnect-Request. It reports whether a Dynamic Authorization Server may act
// on the datagram. Uses constant-time comparison.
//
// RFC 5176 Section 2.3: "In Request packets, the Authenticator value is a
// 16-octet MD5 [RFC1321] checksum, called the Request Authenticator.  The
// Request Authenticator is calculated the same way as for an
// Accounting-Request, specified in [RFC2866]." AccountingRequestAuth is that
// formula.
//
// The octet stream the MD5 covers, with byte offsets:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|     Code      |  Identifier   |            Length             |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|      Request Authenticator (16 octets of zero, substituted)   |  4..19
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Attributes, Message-Authenticator value AS RECEIVED ...      |  20..Length-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Shared secret ...                                            |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// RFC 5176 Section 3.4: "The Message-Authenticator Attribute is calculated and
// inserted in the packet before the Request Authenticator is calculated." The
// attribute therefore holds its real HMAC in the stream this MD5 covers, so it
// is passed through unchanged rather than zeroed.
func VerifyCoARequestAuth(data, secret []byte) bool {
	if len(data) < MinPacketLen {
		return false
	}
	pktLen := int(binary.BigEndian.Uint16(data[2:4]))
	if pktLen < MinPacketLen || pktLen > len(data) {
		return false
	}
	expected := AccountingRequestAuth(data[:pktLen], pktLen, secret)
	return subtle.ConstantTimeCompare(data[4:4+AuthenticatorLen], expected[:]) == 1
}

// VerifyCoAMessageAuthenticator checks the Message-Authenticator attribute
// (type 80) of a CoA-Request or Disconnect-Request. It reports whether a
// Dynamic Authorization Server may act on the datagram.
//
// A datagram carrying no Message-Authenticator fails, because this function
// answers one question only: does a present attribute verify. RFC 5176 Section
// 3.4 makes the attribute a MAY, so absence is not a refusal, and the caller
// decides. coaListener.handlePacket
// (internal/component/l2tp/plugins/authradius/coa.go) reads presence itself and
// calls this function only when the attribute is there; the absent case is the
// `require-message-authenticator` leaf's business. A datagram whose attribute
// list cannot be walked fails too.
//
// RFC 5176 Section 3.4: "A Dynamic Authorization Server receiving a CoA-Request
// or Disconnect-Request with a Message-Authenticator Attribute present MUST
// calculate the correct value of the Message-Authenticator and silently discard
// the packet if it does not match the value sent."
//
// RFC 5176 Section 3.4: "Message-Authenticator = HMAC-MD5 (Type, Identifier,
// Length, Request Authenticator, Attributes)".
//
// The octet stream the HMAC covers, with byte offsets:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|     Code      |  Identifier   |            Length             |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|      Request Authenticator (16 octets of zero, substituted)   |  4..19
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Attributes, Message-Authenticator value zeroed ...           |  20..Length-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// The wire datagram carries a computed Request Authenticator at offsets 4 to
// 19, because RFC 5176 Section 3.4 computes the Message-Authenticator first and
// the Request Authenticator over the finished packet. Sixteen zeros are
// substituted there before the HMAC runs. An Access-Request differs and is not
// this function's business: RFC 3579 Section 3.2 carries a random nonce in that
// field and hashes it as it stands.
func VerifyCoAMessageAuthenticator(data, secret []byte) bool {
	if len(data) < MinPacketLen {
		return false
	}
	pktLen := int(binary.BigEndian.Uint16(data[2:4]))
	if pktLen < MinPacketLen || pktLen > len(data) {
		return false
	}

	buf := make([]byte, pktLen)
	copy(buf, data[:pktLen])
	maOff, present, ok := messageAuthenticatorValueOffset(buf)
	if !ok || !present {
		return false
	}
	var received [AuthenticatorLen]byte
	copy(received[:], buf[maOff:maOff+AuthenticatorLen])

	// RFC 5176 Section 3.4: "When the HMAC-MD5 message integrity check is
	// calculated the Request Authenticator field and Message-Authenticator
	// Attribute MUST each be considered to be sixteen octets of zero."
	clear(buf[4 : 4+AuthenticatorLen])
	clear(buf[maOff : maOff+AuthenticatorLen])

	mac := hmac.New(md5.New, secret) //nolint:gosec // RFC 5176 Section 3.4 mandates HMAC-MD5.
	mac.Write(buf)
	return hmac.Equal(received[:], mac.Sum(nil))
}

// verifyResponseMessageAuthenticator checks the Message-Authenticator
// attribute (type 80) of an Access-Accept, Access-Reject or Access-Challenge
// against the Request Authenticator of the Access-Request it answers. It
// returns the verdict, and only responseIntegrityAccepted lets a RADIUS client
// accept the datagram.
//
// A datagram carrying no Message-Authenticator passes unless it carries an
// EAP-Message attribute. RFC 2869 Section 5.14 conditions the obligation on
// the attribute being present, and RFC 2869 Section 5.19 Note 1 makes it
// mandatory only for a packet that also carries an EAP-Message attribute. A
// datagram whose attribute list cannot be walked fails.
//
// RFC 3579 Section 3.1: "Access-Challenge, Access-Accept, or Access-Reject
// packets including EAP-Message attribute(s) without a Message-Authenticator
// attribute SHOULD be silently discarded by the NAS."
//
// RFC 2869 Section 5.14: "A RADIUS Client receiving an Access-Accept,
// Access-Reject or Access-Challenge with a Message-Authenticator Attribute
// present MUST calculate the correct value of the Message-Authenticator and
// silently discard the packet if it does not match the value sent."
//
// RFC 2869 Section 5.14: "For Access-Challenge, Access-Accept, and
// Access-Reject packets, the Message-Authenticator is calculated as follows,
// using the Request-Authenticator from the Access-Request this packet is in
// reply to: Message-Authenticator = HMAC-MD5 (Type, Identifier, Length,
// Request Authenticator, Attributes)". The same section adds "When the
// checksum is calculated the signature string should be considered to be
// sixteen octets of zero."
//
// The octet stream the HMAC covers, with byte offsets:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|     Code      |  Identifier   |            Length             |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|         Request Authenticator (16 octets, substituted)        |  4..19
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|    Attributes, Message-Authenticator value zeroed ...         |  20..Length-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// The wire datagram carries the Response Authenticator at offsets 4 to 19,
// because RFC 2869 Section 5.14 computes the Message-Authenticator first and
// the Response Authenticator over the finished packet. The Request
// Authenticator is substituted there before the HMAC runs.
func verifyResponseMessageAuthenticator(data []byte, requestAuth [AuthenticatorLen]byte, secret []byte) responseIntegrity {
	if len(data) < MinPacketLen {
		return responseIntegrityMalformed
	}
	pktLen := int(binary.BigEndian.Uint16(data[2:4]))
	if pktLen < MinPacketLen {
		return responseIntegrityMalformed
	}
	if pktLen > len(data) {
		return responseIntegrityMalformed
	}

	buf := make([]byte, pktLen)
	copy(buf, data[:pktLen])
	maOff, present, ok := messageAuthenticatorValueOffset(buf)
	if !ok {
		return responseIntegrityMalformed
	}
	if !present {
		// RFC 3579 Section 3.1: "Access-Challenge, Access-Accept, or
		// Access-Reject packets including EAP-Message attribute(s) without a
		// Message-Authenticator attribute SHOULD be silently discarded by the
		// NAS."
		if datagramCarriesAttr(buf, AttrEAPMessage) {
			return responseIntegrityUnsignedEAP
		}
		return responseIntegrityAccepted
	}

	var received [AuthenticatorLen]byte
	copy(received[:], buf[maOff:maOff+AuthenticatorLen])
	copy(buf[4:4+AuthenticatorLen], requestAuth[:])
	clear(buf[maOff : maOff+AuthenticatorLen])
	mac := hmac.New(md5.New, secret) //nolint:gosec // RFC 2869 Section 5.14 mandates HMAC-MD5.
	mac.Write(buf)
	if hmac.Equal(received[:], mac.Sum(nil)) {
		return responseIntegrityAccepted
	}
	return responseIntegrityMismatch
}

// responseIntegrity is the verdict verifyResponseMessageAuthenticator reaches
// on a reply. The zero value is no verdict, so a caller that reads an unset
// value refuses the datagram rather than accepting it.
type responseIntegrity uint8

const (
	responseIntegrityUnspecified responseIntegrity = iota
	// responseIntegrityAccepted: the Message-Authenticator matches, or is
	// absent from a reply that carries no EAP-Message.
	responseIntegrityAccepted
	// responseIntegrityMalformed: the length or the attribute list does not walk.
	responseIntegrityMalformed
	// responseIntegrityUnsignedEAP: an EAP-Message with no Message-Authenticator.
	responseIntegrityUnsignedEAP
	// responseIntegrityMismatch: the Message-Authenticator does not match.
	responseIntegrityMismatch
)

// String names the verdict for a log line.
func (v responseIntegrity) String() string {
	switch v {
	case responseIntegrityUnspecified:
		return "no verdict"
	case responseIntegrityAccepted:
		return "accepted"
	case responseIntegrityMalformed:
		return "malformed attribute list"
	case responseIntegrityUnsignedEAP:
		return "EAP-Message without Message-Authenticator (RFC 3579 Section 3.1)"
	case responseIntegrityMismatch:
		return "Message-Authenticator mismatch (RFC 2869 Section 5.14)"
	}
	return "unknown verdict"
}

// datagramCarriesAttr reports whether the attribute list of an encoded packet,
// already walked by messageAuthenticatorValueOffset, holds an attribute of the
// given type. The caller MUST have established that the list walks.
func datagramCarriesAttr(data []byte, attrType uint8) bool {
	off := HeaderLen
	for off+2 <= len(data) {
		attrLen := int(data[off+1])
		if attrLen < 2 {
			return false
		}
		if data[off] == attrType {
			return true
		}
		off += attrLen
	}
	return false
}

// SignMessageAuthenticator computes the Message-Authenticator of an ENCODED
// RADIUS request and writes it over the attribute's sixteen value octets. It
// reports whether the packet carried the attribute at all, so a caller that
// owes one can tell a signed packet from an unsigned one.
//
// RFC 3579 Section 3.2: "When present in an Access-Request packet,
// Message-Authenticator is an HMAC-MD5 [RFC2104] hash of the entire
// Access-Request packet, including Type, ID, Length and Authenticator, using
// the shared secret as the key, as follows.  Message-Authenticator = HMAC-MD5
// (Type, Identifier, Length, Request Authenticator, Attributes)". The same
// section adds "When the message integrity check is calculated the signature
// string should be considered to be sixteen octets of zero."
//
// The octet stream the HMAC covers, with byte offsets:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|     Code      |  Identifier   |            Length             |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|      Request Authenticator (16 octets, as it stands)          |  4..19
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|    Attributes, Message-Authenticator value zeroed ...         |  20..Length-1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// The Request Authenticator is hashed AS IT STANDS, which is what separates
// this from VerifyCoAMessageAuthenticator above: RFC 3579 Section 3.2 carries a
// random nonce in that field of an Access-Request, while RFC 5176 Section 3.4
// derives the field from the packet and therefore substitutes zeros.
//
// verifyResponseMessageAuthenticator is the mirror of this function on a reply,
// and TestSignAndVerifyMessageAuthenticatorAgree holds the two together.
func SignMessageAuthenticator(buf []byte, length int, secret []byte) (bool, error) {
	if length < MinPacketLen || length > len(buf) {
		return false, fmt.Errorf("radius: cannot sign a %d-octet packet", length)
	}
	packet := buf[:length]
	off, present, ok := messageAuthenticatorValueOffset(packet)
	if !ok {
		return false, errors.New("radius: cannot sign, the attribute list does not walk")
	}
	if !present {
		return false, nil
	}

	// The caller may have put anything in the value, and the HMAC is defined
	// over sixteen zeros there. Writing them here rather than trusting the
	// caller keeps this the only place that has to know it.
	clear(packet[off : off+AuthenticatorLen])
	mac := hmac.New(md5.New, secret) //nolint:gosec // RFC 3579 Section 3.2 mandates HMAC-MD5.
	mac.Write(packet)
	copy(packet[off:off+AuthenticatorLen], mac.Sum(nil))
	return true, nil
}

func messageAuthenticatorValueOffset(data []byte) (offset int, present, ok bool) {
	off := HeaderLen
	for off < len(data) {
		if off+2 > len(data) {
			return 0, false, false
		}
		attrType := data[off]
		attrLen := int(data[off+1])
		if attrLen < 2 || off+attrLen > len(data) {
			return 0, false, false
		}
		if attrType == AttrMessageAuthenticator {
			if attrLen != 2+AuthenticatorLen {
				return 0, false, false
			}
			return off + 2, true, true
		}
		off += attrLen
	}
	return 0, false, true
}

// AccountingRequestAuth computes the authenticator for an Accounting-Request.
// RFC 2866 Section 3: MD5(Code+ID+Length+16zero+Attributes+Secret).
// RFC 5176 Section 2.3: same formula for CoA-Request and Disconnect-Request.
func AccountingRequestAuth(buf []byte, length int, secret []byte) [AuthenticatorLen]byte {
	h := md5.New() //nolint:gosec // RFC 2866 mandates MD5
	h.Write(buf[:4])
	var zeros [AuthenticatorLen]byte
	h.Write(zeros[:])
	h.Write(buf[HeaderLen:length])
	h.Write(secret)
	var auth [AuthenticatorLen]byte
	copy(auth[:], h.Sum(nil))
	return auth
}
