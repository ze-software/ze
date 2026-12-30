// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an attribute of a wrong length refuses the login
// RFC: standards/rfc/short/rfc2865.md -- invalid attribute length (Section 5)
// RFC: standards/rfc/short/rfc2548.md -- MS-Primary-DNS-Server and MS-Secondary-DNS-Server (Sections 2.7.6 and 2.7.7)
// Related: handler.go -- doRADIUS refuses the login before it reads the profile
// Related: internal/component/radius/attribute_length.go -- the length of each attribute type
// Related: extract_dns.go -- extractMSDNSServers reads the sub-attributes judged here
// Related: doctor_codes.go -- codeDoctorRADIUSAttributeInvalid

package l2tpauthradius

import "github.com/ze-software/ze/internal/component/radius"

// attributeLengthReply is what the subscriber is told. The log line and the
// event name the attribute.
const attributeLengthReply = "an attribute from the RADIUS server has a wrong length"

// attributeRemoval is the other change that ends each fault judged here.
const attributeRemoval = "remove it from the subscriber's profile"

// msDNSLengths holds the two Microsoft sub-attributes this file judges, by vendor
// type. RFC 2548 Sections 2.7.6 and 2.7.7 give each Vendor-Length 6: the type, the
// length and an address of four octets. MS-MPPE-Encryption-Policy and
// MS-CHAP2-Success have checks of their own (refuseForEncryption,
// decodeMSCHAP2Success).
var msDNSLengths = map[uint8]radius.ValueLength{
	radius.MSPrimaryDNSServer:   {Name: "MS-Primary-DNS-Server (RFC 2548 Section 2.7.6)", Min: msDNSServerOctets, Max: msDNSServerOctets},
	radius.MSSecondaryDNSServer: {Name: "MS-Secondary-DNS-Server (RFC 2548 Section 2.7.7)", Min: msDNSServerOctets, Max: msDNSServerOctets},
}

// wisprBandwidthLengths holds the two WISPr bandwidth sub-attributes (Vendor 14122).
// Both carry a 4-octet unsigned big-endian integer in bits per second.
var wisprBandwidthLengths = map[uint8]radius.ValueLength{
	radius.WISPrBandwidthMaxUp:   {Name: "WISPr-Bandwidth-Max-Up", Min: 4, Max: 4},
	radius.WISPrBandwidthMaxDown: {Name: "WISPr-Bandwidth-Max-Down", Min: 4, Max: 4},
}

// attributeLengthRefusal says what is wrong with an attribute and how to correct
// it. It holds no octet of the attribute's value.
type attributeLengthRefusal struct {
	problem string
	fix     string
}

// refuseForAttributeLength answers the first attribute of an Access-Accept whose
// value has a wrong length, and false when there is none. The attributes of the
// packet come first (InvalidAttributeLength), then the two of msDNSLengths. Every
// instance is judged, not only the first, which is the one Ze applies.
//
// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
// Access-Reject or Access-Challenge packet with an invalid length, the packet
// MUST either be treated as an Access-Reject or else silently discarded."
//
// Ze treats the Access-Accept as an Access-Reject, so the operator reads which
// attribute to correct. An attribute type Ze does not know, a sub-attribute of
// another vendor, or one Ze cannot decode, changes nothing here.
func refuseForAttributeLength(resp *radius.Packet) (attributeLengthRefusal, bool) {
	if attr, length, invalid := resp.InvalidAttributeLength(); invalid {
		return wrongLength(length, attr.Value), true
	}
	for vsa, err := range resp.VSAs() {
		if err != nil {
			continue
		}
		var length radius.ValueLength
		var judged bool
		switch vsa.VendorID {
		case radius.VendorMicrosoft:
			length, judged = msDNSLengths[vsa.VendorType]
		case radius.VendorWISPr:
			length, judged = wisprBandwidthLengths[vsa.VendorType]
		default:
			continue
		}
		if !judged {
			continue
		}
		if !length.Allows(len(vsa.Value)) {
			return wrongLength(length, vsa.Value), true
		}
	}
	return attributeLengthRefusal{}, false
}

// wrongLength words the refusal of value, whose length its RFC does not allow.
func wrongLength(length radius.ValueLength, value []byte) attributeLengthRefusal {
	return attributeLengthRefusal{
		problem: length.Problem(len(value)),
		fix:     length.Fix(attributeRemoval),
	}
}
