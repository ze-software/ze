// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS attribute encoding
// Related: dict.go -- attribute type constants

package radius

import (
	"bytes"
	"crypto/md5" //nolint:gosec // RFC 2865 Section 5.2 requires MD5 for User-Password encoding
	"encoding/binary"
	"errors"
	"fmt"
	"iter"
)

// EncodeUserPassword encodes a PAP password per RFC 2865 Section 5.2.
// The encoding XORs the password with MD5(secret+authenticator) in
// 16-byte blocks, chaining the previous ciphertext block into the next
// MD5 input.
//
// A password over MaxUserPasswordLen answers ErrUserPasswordTooLong and no
// octets. Section 5.2 does not say what to do with one. Cutting it would make
// the server judge a password the user did not type.
func EncodeUserPassword(password, secret []byte, authenticator [AuthenticatorLen]byte) ([]byte, error) {
	if len(password) > MaxUserPasswordLen {
		return nil, ErrUserPasswordTooLong
	}

	// RFC 2865 Section 5.2: "The password is first padded at the end with nulls
	// to a multiple of 16 octets."
	padLen := len(password)
	if padLen == 0 {
		padLen = 16
	} else if padLen%16 != 0 {
		padLen += 16 - padLen%16
	}

	padded := make([]byte, padLen)
	copy(padded, password)

	result := make([]byte, padLen)

	// First block: c[0] = p[0] XOR MD5(S + RA)
	h := md5.New() //nolint:gosec // RFC 2865 mandates MD5
	h.Write(secret)
	h.Write(authenticator[:])
	block := h.Sum(nil)

	for i := range 16 {
		if i < padLen {
			result[i] = padded[i] ^ block[i]
		}
	}

	// Subsequent blocks: c[i] = p[i] XOR MD5(S + c[i-1])
	for blockStart := 16; blockStart < padLen; blockStart += 16 {
		h.Reset()
		h.Write(secret)
		h.Write(result[blockStart-16 : blockStart])
		block = h.Sum(nil)
		for i := range 16 {
			if blockStart+i < padLen {
				result[blockStart+i] = padded[blockStart+i] ^ block[i]
			}
		}
	}

	return result, nil
}

// ErrUserPasswordTooLong says a password has more octets than a User-Password
// attribute can carry, so no Access-Request was built for it. It says nothing
// about a server: a caller MUST NOT count it as a server that failed.
var ErrUserPasswordTooLong = errors.New("the password is longer than the 128 octets a User-Password carries; use a shorter password")

// MaxUserPasswordLen is the longest password, in octets, that a User-Password
// attribute can carry.
//
// RFC 2865 Section 5.2: "The String field is between 16 and 128 octets long, inclusive."
//
// A caller that puts a password a user typed in an Access-Request MUST refuse
// the login of a longer one itself, before it sends the request. The error of
// EncodeUserPassword is no verdict on the login, so the AAA chain would ask the
// next login method.
const MaxUserPasswordLen = 128

// EncodeCHAPPassword encodes a CHAP-Password attribute value.
// RFC 2865 Section 5.3: CHAP-Ident (1 byte) + CHAP-Response (16 bytes).
func EncodeCHAPPassword(identifier uint8, response []byte) []byte {
	val := make([]byte, 1+len(response))
	val[0] = identifier
	copy(val[1:], response)
	return val
}

// maxVSAValueLen is the largest Attribute-Specific payload a Vendor-Specific
// attribute value can carry while keeping the enclosing RADIUS attribute within
// MaxAttrLen (255 octets): 255 - Type(1) - Length(1) - VendorID(4) -
// VendorType(1) - VendorLength(1) = 247.
const maxVSAValueLen = MaxAttrLen - 8

// EncodeMSCHAP2Response encodes an MS-CHAP2-Response as a vendor-specific
// attribute value (RFC 2548 Section 2.3.2, RFC 2865 Section 5.26), ready for
// Attr{Type: AttrVendorSpecific, Value: ...}. Vendor 311, type 25.
// Value format: Ident(1) + Flags(1) + Peer-Challenge(16) + Reserved(8) + Response(24).
func EncodeMSCHAP2Response(identifier uint8, peerChallenge, ntResponse []byte) ([]byte, error) {
	if len(peerChallenge) != 16 {
		return nil, fmt.Errorf("radius: MS-CHAP2 peer challenge must be 16 bytes, got %d", len(peerChallenge))
	}
	if len(ntResponse) != 24 {
		return nil, fmt.Errorf("radius: MS-CHAP2 NT response must be 24 bytes, got %d", len(ntResponse))
	}

	// Ident(1) + Flags(1) + PeerChallenge(16) + Reserved(8) + Response(24) = 50
	const msValueLen = 50
	msValue := make([]byte, msValueLen)
	msValue[0] = identifier
	msValue[1] = 0 // Flags
	copy(msValue[2:18], peerChallenge)
	// msValue[18:26] = Reserved (zero)
	copy(msValue[26:50], ntResponse)

	// RFC 2865 Section 5.26.
	return EncodeVSA(VendorMicrosoft, MSCHAP2Response, msValue)
}

// EncodeMSCHAPChallenge encodes an MS-CHAP-Challenge as a vendor-specific
// attribute value (RFC 2548 Section 2.1.2, RFC 2865 Section 5.26), ready for
// Attr{Type: AttrVendorSpecific, Value: ...}. Vendor 311, type 11.
func EncodeMSCHAPChallenge(challenge []byte) ([]byte, error) {
	// RFC 2865 Section 5.26.
	return EncodeVSA(VendorMicrosoft, MSCHAPChallenge, challenge)
}

// EncodeVSA encodes the value of a Vendor-Specific attribute (everything after
// the outer Type(26) and Length octets), ready to place in
// Attr{Type: AttrVendorSpecific, Value: ...}. It is the inverse of DecodeVSA on
// the same octets.
//
// RFC 2865 Section 5.26: "It SHOULD be encoded as a sequence of vendor type /
// vendor length / value fields, as follows."
// RFC 2865 Section 5.26: "The high-order octet is 0 and the low-order 3 octets
// are the SMI Network Management Private Enterprise Code of the Vendor in
// network byte order, as defined in the "Assigned Numbers" RFC [6]."
//
// Wire format of the returned attribute value (RFC 2865 Section 5.26), with
// byte offsets:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                          Vendor-Id                            |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Vendor type  | Vendor length |    Attribute-Specific ...     |  4..5, 6..
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// Packet.EncodeTo writes the outer Type (26) and Length octets.
func EncodeVSA(vendorID uint32, vendorType uint8, value []byte) ([]byte, error) {
	if len(value) > maxVSAValueLen {
		return nil, fmt.Errorf("radius: VSA value too long (%d > %d)", len(value), maxVSAValueLen)
	}
	vendorLen := uint8(2 + len(value)) // VendorType(1) + VendorLength(1) + Value
	valLen := 4 + int(vendorLen)       // VendorID(4) + vendor portion

	buf := make([]byte, valLen)
	binary.BigEndian.PutUint32(buf[0:4], vendorID)
	buf[4] = vendorType
	buf[5] = vendorLen
	copy(buf[6:], value)

	return buf, nil
}

// DecodeVSA decodes the value of a Vendor-Specific attribute (everything after
// the outer Type(26) and Length octets), the exact octets EncodeVSA produces
// and Packet.FindAllAttr(AttrVendorSpecific) returns.
//
// RFC 2865 Section 5.26: "It SHOULD be encoded as a sequence of vendor type /
// vendor length / value fields, as follows."
//
// Wire format of data (RFC 2865 Section 5.26), with byte offsets:
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|                          Vendor-Id                            |  0..3
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Vendor type  | Vendor length |    Attribute-Specific ...     |  4..5, 6..
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
// It reads an attribute that holds exactly one sub-attribute, and refuses one
// that holds more, so no caller loses the rest without an error. Code that
// reads what a server sent MUST use DecodeVSAs or Packet.VSAs.
//
// Returns vendorID, vendorType, and a subslice of data holding the
// Attribute-Specific octets.
func DecodeVSA(data []byte) (vendorID uint32, vendorType uint8, value []byte, err error) {
	if len(data) < vsaMinLen {
		return 0, 0, nil, fmt.Errorf("radius: VSA too short (%d)", len(data))
	}
	vendorType, value, err = decodeSubAttribute(data[vsaVendorIDLen:])
	if err != nil {
		return 0, 0, nil, err
	}
	if extra := len(data) - vsaMinLen - len(value); extra != 0 {
		return 0, 0, nil, fmt.Errorf("radius: VSA holds %d octets after its first sub-attribute", extra)
	}
	return binary.BigEndian.Uint32(data[:vsaVendorIDLen]), vendorType, value, nil
}

const (
	// vsaVendorIDLen is the Vendor-Id field, which opens the attribute value.
	vsaVendorIDLen = 4
	// subAttributeHeaderLen is the Vendor type octet and the Vendor length octet.
	subAttributeHeaderLen = 2
	// vsaMinLen is a Vendor-Specific value holding one empty sub-attribute.
	vsaMinLen = vsaVendorIDLen + subAttributeHeaderLen
	// vsaMinValueLen is the shortest value RFC 2865 Section 5.26 allows: Length
	// ">= 7", less the two octets of type and length.
	vsaMinValueLen = 5
)

// ShortVendorSpecific answers the length of the first Vendor-Specific value of
// the packet that is shorter than RFC 2865 Section 5.26 allows, and false when
// there is none. Section 5.26 gives the attribute Length ">= 7": the type, the
// length, a Vendor-Id of four octets, and a String that "is one or more octets".
//
// It judges the attribute alone, whoever the vendor is. How the String is laid
// out is a SHOULD of Section 5.26, and DecodeVSAs reads that.
func (p *Packet) ShortVendorSpecific() (octets int, short bool) {
	for _, value := range p.FindAllAttr(AttrVendorSpecific) {
		if len(value) < vsaMinValueLen {
			return len(value), true
		}
	}
	return 0, false
}

// VSA is one sub-attribute of a Vendor-Specific attribute. Value is a subslice
// of the decoded attribute and can be empty.
type VSA struct {
	VendorID   uint32
	VendorType uint8
	Value      []byte
}

// DecodeVSAs yields every sub-attribute of one Vendor-Specific attribute value
// (the octets DecodeVSA documents), in the order the attribute holds them. A
// malformed sub-attribute is yielded as an error and ends the walk: its length
// is what would locate the next one. The sub-attributes in front of it have
// been yielded by then, so a caller that must refuse the whole attribute acts
// on the error and applies nothing before the walk ends.
//
// The VSA beside an error holds the Vendor-Id alone, so a caller can tell whose
// attribute it could not read. It is the zero VSA when data is too short to hold
// a Vendor-Id.
//
// The walk is bounded by len(data): each step consumes at least two octets.
//
// RFC 2865 Section 5.26: "Multiple subattributes MAY be encoded within a single Vendor-
// Specific attribute, although they do not have to be."
//
// Wire format of data, with byte offsets, where L1 is the first Vendor length:
//
//	0..3        Vendor-Id
//	4           Vendor type 1
//	5           Vendor length 1 (L1, counts its own two header octets)
//	6..3+L1     Attribute-Specific 1
//	4+L1        Vendor type 2
//	5+L1        Vendor length 2
//	6+L1..      Attribute-Specific 2, and so on to the end of data
func DecodeVSAs(data []byte) iter.Seq2[VSA, error] {
	return func(yield func(VSA, error) bool) {
		if len(data) < vsaVendorIDLen {
			yield(VSA{}, fmt.Errorf("radius: VSA too short (%d)", len(data)))
			return
		}
		vendorID := binary.BigEndian.Uint32(data[:vsaVendorIDLen])
		if len(data) < vsaMinLen {
			yield(VSA{VendorID: vendorID}, fmt.Errorf("radius: VSA too short (%d)", len(data)))
			return
		}
		rest := data[vsaVendorIDLen:]
		for len(rest) > 0 {
			vendorType, value, err := decodeSubAttribute(rest)
			if err != nil {
				yield(VSA{VendorID: vendorID}, err)
				return
			}
			if !yield(VSA{VendorID: vendorID, VendorType: vendorType, Value: value}, nil) {
				return
			}
			rest = rest[subAttributeHeaderLen+len(value):]
		}
	}
}

// VSAs yields every sub-attribute of every Vendor-Specific attribute of the
// packet, in packet order. A malformed sub-attribute is yielded as an error with
// its Vendor-Id (DecodeVSAs) and ends only the attribute that holds it: the walk
// goes on with the next one.
func (p *Packet) VSAs() iter.Seq2[VSA, error] {
	return func(yield func(VSA, error) bool) {
		for _, raw := range p.FindAllAttr(AttrVendorSpecific) {
			// RFC 2865 Section 5.26.
			for sub, err := range DecodeVSAs(raw) {
				if !yield(sub, err) {
					return
				}
			}
		}
	}
}

// decodeSubAttribute decodes the sub-attribute at the start of data and
// returns its type and a subslice of data holding its value.
//
// RFC 2865 Section 5.26: "It SHOULD be encoded as a sequence of vendor type / vendor length
// / value fields, as follows."
func decodeSubAttribute(data []byte) (vendorType uint8, value []byte, err error) {
	if len(data) < subAttributeHeaderLen {
		return 0, nil, fmt.Errorf("radius: VSA sub-attribute too short (%d)", len(data))
	}
	vendorLen := int(data[1])
	if vendorLen < subAttributeHeaderLen {
		return 0, nil, fmt.Errorf("radius: VSA vendor length invalid (%d)", vendorLen)
	}
	if vendorLen > len(data) {
		return 0, nil, fmt.Errorf("radius: VSA vendor length invalid (%d)", vendorLen)
	}
	return data[0], data[subAttributeHeaderLen:vendorLen], nil
}

// AttrUint32 encodes a uint32 value as a 4-byte attribute value.
func AttrUint32(v uint32) []byte {
	buf := make([]byte, 4)
	binary.BigEndian.PutUint32(buf, v)
	return buf
}

// AttrString encodes a string as an attribute value.
func AttrString(s string) []byte {
	return []byte(s)
}

// AppendTextAttr appends a text attribute carrying value, and appends nothing
// when value is empty.
//
// RFC 2865 Section 5: "Text of length zero (0) MUST NOT be sent; omit the
// entire attribute instead."
//
// Every Access-Request builder routes a text attribute through here, so the
// rule is stated once for User-Name, NAS-Identifier and every other text type.
func AppendTextAttr(attrs []Attr, attrType uint8, value string) []Attr {
	if value == "" {
		return attrs
	}
	return append(attrs, Attr{Type: attrType, Value: AttrString(value)})
}

// AcceptedServiceType reports whether an Access-Accept authorizes a service
// this NAS provides. offered names the one Service-Type the caller implements,
// which is the value its Access-Request asked for.
//
// RFC 2865 Section 5.6: "A NAS is not required to implement all of these
// service types, and MUST treat unknown or unsupported Service-Types as though
// an Access-Reject had been received instead."
// RFC 2865 Section 1.1: "A NAS MUST treat a RADIUS access-accept authorizing an
// unavailable service as an access-reject instead."
//
// An Access-Accept carrying no Service-Type authorizes the service the
// Access-Request named, so it is accepted. A Service-Type that is not four
// octets names no service the NAS can identify, so it is unsupported and the
// Access-Accept is refused.
func AcceptedServiceType(resp *Packet, offered uint32) bool {
	value := resp.FindAttr(AttrServiceType)
	if value == nil {
		return true
	}
	return bytes.Equal(value, AttrUint32(offered))
}

// AcceptedFramedProtocol reports whether an Access-Accept authorizes framed
// access over a framing this NAS provides. offered names the one
// Framed-Protocol the caller carries.
//
// RFC 2865 Section 5.7: "This Attribute indicates the framing to be used for
// framed access." An Access-Accept naming another framing authorizes a service
// the NAS cannot bring up, so the caller treats it as a reject.
//
// An Access-Accept carrying no Framed-Protocol leaves the framing to the NAS,
// so it is accepted. A Framed-Protocol that is not four octets names no framing
// the NAS can identify, so the Access-Accept is refused.
func AcceptedFramedProtocol(resp *Packet, offered uint32) bool {
	value := resp.FindAttr(AttrFramedProtocol)
	if value == nil {
		return true
	}
	return bytes.Equal(value, AttrUint32(offered))
}

// decodeUint32 decodes a 4-byte attribute value as uint32.
func decodeUint32(data []byte) (uint32, error) {
	if len(data) != 4 {
		return 0, fmt.Errorf("radius: expected 4 bytes for uint32, got %d", len(data))
	}
	return binary.BigEndian.Uint32(data), nil
}
