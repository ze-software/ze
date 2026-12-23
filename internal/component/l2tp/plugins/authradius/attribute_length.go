// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- an attribute of a wrong length refuses the login
// RFC: standards/rfc/short/rfc2865.md -- invalid attribute length (Section 5) and the attributes of Sections 5.6 to 5.28
// RFC: standards/rfc/short/rfc2548.md -- MS-Primary-DNS-Server and MS-Secondary-DNS-Server (Sections 2.7.6 and 2.7.7)
// RFC: standards/rfc/short/rfc2869.md -- Acct-Interim-Interval (Section 5.16) and Framed-Pool (Section 5.18)
// RFC: standards/rfc/short/rfc3162.md -- Framed-IPv6-Route (Section 2.5)
// Related: handler.go -- doRADIUS refuses the login before it reads the profile
// Related: extract.go -- extractAuthMetadata reads the attributes listed here
// Related: doctor_codes.go -- codeDoctorRADIUSAttributeInvalid

package l2tpauthradius

import (
	"github.com/ze-software/ze/internal/component/radius"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// attributeLengthReply is what the subscriber is told. The log line and the
// event name the attribute.
const attributeLengthReply = "an attribute from the RADIUS server has a wrong length"

// fixedValueOctets is the length of the value of an attribute whose RFC section
// gives Length 6: the type octet, the length octet and four octets of value.
const fixedValueOctets = 4

// judgedAttribute is an attribute Ze reads from an Access-Accept, whose length
// its RFC gives.
type judgedAttribute struct {
	vendor uint32 // the Vendor-Id, or 0 for an attribute of the RFCs
	number uint8  // the attribute type, or the vendor type
	// variable marks an attribute whose RFC section gives Length >= 3, so any
	// value of one octet or more is right. Without it the value has
	// fixedValueOctets.
	variable bool
	name     string // the name and the RFC section, for the operator
}

// judgedAttributes holds every attribute of the package that this file judges.
// MS-MPPE-Encryption-Policy and MS-CHAP2-Success have checks of their own
// (refuseForEncryption, decodeMSCHAP2Success). Ze reads no fixed-length IPv6
// attribute from an Access-Accept, so none is listed.
var judgedAttributes = []judgedAttribute{
	{number: radius.AttrServiceType, name: "Service-Type (RFC 2865 Section 5.6)"},
	{number: radius.AttrFramedProtocol, name: "Framed-Protocol (RFC 2865 Section 5.7)"},
	{number: radius.AttrFramedIPAddress, name: "Framed-IP-Address (RFC 2865 Section 5.8)"},
	{number: radius.AttrFramedIPNetmask, name: "Framed-IP-Netmask (RFC 2865 Section 5.9)"},
	{number: radius.AttrFilterID, variable: true, name: "Filter-Id (RFC 2865 Section 5.11)"},
	{number: radius.AttrFramedMTU, name: "Framed-MTU (RFC 2865 Section 5.12)"},
	{number: radius.AttrFramedRoute, variable: true, name: "Framed-Route (RFC 2865 Section 5.22)"},
	{number: radius.AttrClass, variable: true, name: "Class (RFC 2865 Section 5.25)"},
	{number: radius.AttrSessionTimeout, name: "Session-Timeout (RFC 2865 Section 5.27)"},
	{number: radius.AttrIdleTimeout, name: "Idle-Timeout (RFC 2865 Section 5.28)"},
	{number: radius.AttrAcctInterimInterval, name: "Acct-Interim-Interval (RFC 2869 Section 5.16)"},
	{number: radius.AttrFramedPool, variable: true, name: "Framed-Pool (RFC 2869 Section 5.18)"},
	{number: radius.AttrFramedIPv6Route, variable: true, name: "Framed-IPv6-Route (RFC 3162 Section 2.5)"},
	{vendor: radius.VendorMicrosoft, number: radius.MSPrimaryDNSServer, name: "MS-Primary-DNS-Server (RFC 2548 Section 2.7.6)"},
	{vendor: radius.VendorMicrosoft, number: radius.MSSecondaryDNSServer, name: "MS-Secondary-DNS-Server (RFC 2548 Section 2.7.7)"},
}

// attributeLengthRefusal says what is wrong with an attribute and how to correct
// it. It holds no octet of the attribute's value.
type attributeLengthRefusal struct {
	problem string
	fix     string
}

// refuseForAttributeLength answers the first attribute of an Access-Accept that
// Ze reads and whose value has the wrong length, and false when there is none.
// Every instance is judged, not only the first, which is the one Ze applies.
//
// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
// Access-Reject or Access-Challenge packet with an invalid length, the packet
// MUST either be treated as an Access-Reject or else silently discarded."
//
// Ze treats the Access-Accept as an Access-Reject, so the operator reads which
// attribute to correct. A Vendor-Specific attribute too short for RFC 2865 Section
// 5.26 is refused whoever the vendor is. Any other attribute Ze does not read, or
// a sub-attribute it cannot decode, changes nothing here.
func refuseForAttributeLength(resp *radius.Packet) (attributeLengthRefusal, bool) {
	if octets, short := resp.ShortVendorSpecific(); short {
		return shortVendorRefusal(octets), true
	}
	for _, attr := range resp.Attrs {
		if refusal, refused := judgeAttributeLength(0, attr.Type, attr.Value); refused {
			return refusal, true
		}
	}
	for vsa, err := range resp.VSAs() {
		if err != nil {
			continue
		}
		if refusal, refused := judgeAttributeLength(vsa.VendorID, vsa.VendorType, vsa.Value); refused {
			return refusal, true
		}
	}
	return attributeLengthRefusal{}, false
}

// shortVendorRefusal words a Vendor-Specific value of octets, too few to hold a
// Vendor-Id and one octet of String (RFC 2865 Section 5.26, Length ">= 7").
func shortVendorRefusal(octets int) attributeLengthRefusal {
	var problem textbuf.Buffer
	problem.Str("the RADIUS server sent Vendor-Specific (RFC 2865 Section 5.26) with a value of ").Int(int64(octets)).Str(" octets, and its RFC gives it at least 5")
	return attributeLengthRefusal{
		problem: problem.String(),
		fix:     "on the RADIUS server, give Vendor-Specific (RFC 2865 Section 5.26) a vendor number and at least 1 octet after it, or remove it from the subscriber's profile",
	}
}

// judgeAttributeLength answers the refusal for one attribute, and false when Ze
// does not read it or its value has a right length.
func judgeAttributeLength(vendor uint32, number uint8, value []byte) (attributeLengthRefusal, bool) {
	for _, attr := range judgedAttributes {
		if attr.vendor != vendor {
			continue
		}
		if attr.number != number {
			continue
		}
		if attr.variable {
			return attr.judgeVariable(value)
		}
		return attr.judgeFixed(value)
	}
	return attributeLengthRefusal{}, false
}

// judgeVariable refuses an empty value. RFC 2865 Sections 5.11, 5.22 and 5.25,
// RFC 2869 Section 5.18 and RFC 3162 Section 2.5 each give Length ">= 3" for the
// two octets of type and length and one octet of value.
func (attr judgedAttribute) judgeVariable(value []byte) (attributeLengthRefusal, bool) {
	if len(value) != 0 {
		return attributeLengthRefusal{}, false
	}
	var problem, fix textbuf.Buffer
	problem.Str("the RADIUS server sent ").Str(attr.name).Str(" with no value, and its RFC gives it at least 1 octet")
	fix.Str("on the RADIUS server, give ").Str(attr.name).Str(" a value, or remove it from the subscriber's profile")
	return attributeLengthRefusal{problem: problem.String(), fix: fix.String()}, true
}

// judgeFixed refuses a value that has not fixedValueOctets.
func (attr judgedAttribute) judgeFixed(value []byte) (attributeLengthRefusal, bool) {
	if len(value) == fixedValueOctets {
		return attributeLengthRefusal{}, false
	}
	var problem, fix textbuf.Buffer
	problem.Str("the RADIUS server sent ").Str(attr.name).Str(" with a value of ").Int(int64(len(value))).Str(" octets, and its RFC gives it 4")
	fix.Str("on the RADIUS server, define ").Str(attr.name).Str(" as a four-octet attribute, or remove it from the subscriber's profile")
	return attributeLengthRefusal{problem: problem.String(), fix: fix.String()}, true
}
