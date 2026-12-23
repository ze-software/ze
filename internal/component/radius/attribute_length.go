// Design: docs/architecture/aaa-tacacs.md -- an answer with an attribute of a wrong length rejects the login
// Related: dict.go -- the attribute types, each of which has a row here
// Related: empty_attribute.go -- refusesAttributeLength, the operator login
// RFC: standards/rfc/short/rfc2865.md -- Section 5 and the lengths of Sections 5.1 to 5.41
// RFC: standards/rfc/short/rfc2866.md -- the lengths of Sections 5.1 to 5.11
// RFC: standards/rfc/short/rfc2869.md -- the lengths of Sections 5.1 to 5.18
// RFC: standards/rfc/short/rfc3162.md -- the lengths of Sections 2.1 to 2.5
// RFC: standards/rfc/short/rfc3579.md -- the lengths of Sections 3.1 and 3.2
// RFC: standards/rfc/short/rfc5176.md -- the length of Section 3.5

package radius

import "github.com/ze-software/ze/internal/core/textbuf"

const (
	// maxAttributeValue is the longest value the one-octet Length field can give
	// an attribute, and so the maximum of each one whose RFC gives only a minimum.
	maxAttributeValue = MaxAttrLen - 2
	// fourOctets is the value of an address, integer or time attribute, whose RFC
	// gives Length 6.
	fourOctets = 4
)

// ValueLength is what an RFC says about the length of one attribute's value. All
// lengths are octets of value: an RFC gives the Length field, which also counts
// the type octet and the length octet, so each is two less than the RFC's number.
type ValueLength struct {
	Name string // the attribute and its RFC section, for the operator
	Min  int
	Max  int

	// content says what a value must hold, for an attribute whose minimum is not
	// explained by its length alone. It is empty for every other one.
	content string
	// unknown marks an attribute whose RFC text the repository does not hold, so
	// no length is claimed and no value is refused.
	unknown bool
}

// exactly is the length of an attribute whose RFC gives one Length.
func exactly(octets int, name string) ValueLength {
	return ValueLength{Name: name, Min: octets, Max: octets}
}

// atLeastOne is the length of an attribute whose RFC gives Length ">= 3".
func atLeastOne(name string) ValueLength {
	return ValueLength{Name: name, Min: 1, Max: maxAttributeValue}
}

// attributeLengths has one row for each attribute type dict.go declares. Each
// name cites the section whose Length field the row states.
var attributeLengths = map[uint8]ValueLength{
	AttrUserName: atLeastOne("User-Name (RFC 2865 Section 5.1)"),
	// RFC 2865 Section 5.2: "At least 18 and no larger than 130."
	AttrUserPassword: {Name: "User-Password (RFC 2865 Section 5.2)", Min: 16, Max: MaxUserPasswordLen},
	// RFC 2865 Section 5.3 gives Length 19.
	AttrCHAPPassword:    exactly(17, "CHAP-Password (RFC 2865 Section 5.3)"),
	AttrNASIPAddress:    exactly(fourOctets, "NAS-IP-Address (RFC 2865 Section 5.4)"),
	AttrNASPort:         exactly(fourOctets, "NAS-Port (RFC 2865 Section 5.5)"),
	AttrServiceType:     exactly(fourOctets, "Service-Type (RFC 2865 Section 5.6)"),
	AttrFramedProtocol:  exactly(fourOctets, "Framed-Protocol (RFC 2865 Section 5.7)"),
	AttrFramedIPAddress: exactly(fourOctets, "Framed-IP-Address (RFC 2865 Section 5.8)"),
	AttrFramedIPNetmask: exactly(fourOctets, "Framed-IP-Netmask (RFC 2865 Section 5.9)"),
	AttrFilterID:        atLeastOne("Filter-Id (RFC 2865 Section 5.11)"),
	AttrFramedMTU:       exactly(fourOctets, "Framed-MTU (RFC 2865 Section 5.12)"),
	AttrReplyMessage:    atLeastOne("Reply-Message (RFC 2865 Section 5.18)"),
	AttrFramedRoute:     atLeastOne("Framed-Route (RFC 2865 Section 5.22)"),
	AttrState:           atLeastOne("State (RFC 2865 Section 5.24)"),
	AttrClass:           atLeastOne("Class (RFC 2865 Section 5.25)"),
	// RFC 2865 Section 5.26 gives Length ">= 7": a Vendor-Id of four octets, and a
	// String that "is one or more octets".
	AttrVendorSpecific: {
		Name: "Vendor-Specific (RFC 2865 Section 5.26)", Min: 5, Max: maxAttributeValue,
		content: "a vendor number and at least 1 octet after it",
	},
	AttrSessionTimeout:   exactly(fourOctets, "Session-Timeout (RFC 2865 Section 5.27)"),
	AttrIdleTimeout:      exactly(fourOctets, "Idle-Timeout (RFC 2865 Section 5.28)"),
	AttrCalledStationID:  atLeastOne("Called-Station-Id (RFC 2865 Section 5.30)"),
	AttrCallingStationID: atLeastOne("Calling-Station-Id (RFC 2865 Section 5.31)"),
	AttrNASIdentifier:    atLeastOne("NAS-Identifier (RFC 2865 Section 5.32)"),
	AttrProxyState:       atLeastOne("Proxy-State (RFC 2865 Section 5.33)"),
	// RFC 2865 Section 5.40 gives Length ">= 7".
	AttrCHAPChallenge: {Name: "CHAP-Challenge (RFC 2865 Section 5.40)", Min: 5, Max: maxAttributeValue},
	AttrNASPortType:   exactly(fourOctets, "NAS-Port-Type (RFC 2865 Section 5.41)"),

	AttrAcctStatusType:     exactly(fourOctets, "Acct-Status-Type (RFC 2866 Section 5.1)"),
	AttrAcctDelayTime:      exactly(fourOctets, "Acct-Delay-Time (RFC 2866 Section 5.2)"),
	AttrAcctInputOctets:    exactly(fourOctets, "Acct-Input-Octets (RFC 2866 Section 5.3)"),
	AttrAcctOutputOctets:   exactly(fourOctets, "Acct-Output-Octets (RFC 2866 Section 5.4)"),
	AttrAcctSessionID:      atLeastOne("Acct-Session-Id (RFC 2866 Section 5.5)"),
	AttrAcctSessionTime:    exactly(fourOctets, "Acct-Session-Time (RFC 2866 Section 5.7)"),
	AttrAcctInputPackets:   exactly(fourOctets, "Acct-Input-Packets (RFC 2866 Section 5.8)"),
	AttrAcctOutputPackets:  exactly(fourOctets, "Acct-Output-Packets (RFC 2866 Section 5.9)"),
	AttrAcctTerminateCause: exactly(fourOctets, "Acct-Terminate-Cause (RFC 2866 Section 5.10)"),
	AttrAcctMultiSessionID: atLeastOne("Acct-Multi-Session-Id (RFC 2866 Section 5.11)"),

	AttrAcctInputGigawords:  exactly(fourOctets, "Acct-Input-Gigawords (RFC 2869 Section 5.1)"),
	AttrAcctOutputGigawords: exactly(fourOctets, "Acct-Output-Gigawords (RFC 2869 Section 5.2)"),
	AttrEventTimestamp:      exactly(fourOctets, "Event-Timestamp (RFC 2869 Section 5.3)"),
	AttrAcctInterimInterval: exactly(fourOctets, "Acct-Interim-Interval (RFC 2869 Section 5.16)"),
	AttrNASPortID:           atLeastOne("NAS-Port-Id (RFC 2869 Section 5.17)"),
	AttrFramedPool:          atLeastOne("Framed-Pool (RFC 2869 Section 5.18)"),

	AttrEAPMessage: atLeastOne("EAP-Message (RFC 3579 Section 3.1)"),
	// RFC 3579 Section 3.2 gives Length 18.
	AttrMessageAuthenticator: exactly(AuthenticatorLen, "Message-Authenticator (RFC 3579 Section 3.2)"),

	// RFC 3162 Section 2.1 gives Length 18.
	AttrNASIPv6Address: exactly(16, "NAS-IPv6-Address (RFC 3162 Section 2.1)"),
	// RFC 3162 Section 2.2 gives Length 10. The RFC misprints its heading as "3.2.".
	AttrFramedInterfaceID: exactly(8, "Framed-Interface-Id (RFC 3162 Section 2.2)"),
	// RFC 3162 Section 2.3: "At least 4 and no larger than 20."
	AttrFramedIPv6Prefix: {Name: "Framed-IPv6-Prefix (RFC 3162 Section 2.3)", Min: 2, Max: 18},
	AttrFramedIPv6Route:  atLeastOne("Framed-IPv6-Route (RFC 3162 Section 2.5)"),

	AttrErrorCause: exactly(fourOctets, "Error-Cause (RFC 5176 Section 3.5)"),

	// The text of RFC 4372 is not in standards/rfc/full, so its Length is not
	// stated here. Give this row its length when the text is added.
	AttrChargeableUserID: {Name: "Chargeable-User-Identity (RFC 4372)", unknown: true},
}

// InvalidAttributeLength answers the first attribute of the packet whose value
// has a length its RFC does not allow, with what the RFC gives it, and false when
// there is none. Every instance is judged, not only the first of its type.
//
// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
// Access-Reject or Access-Challenge packet with an invalid length, the packet
// MUST either be treated as an Access-Reject or else silently discarded."
//
// The caller MUST do so on true. An attribute type dict.go does not declare is
// unknown to Ze and never invalid: "A RADIUS client MAY ignore Attributes with an
// unknown Type." The sub-attributes of a Vendor-Specific attribute are not judged.
func (p *Packet) InvalidAttributeLength() (attr Attr, length ValueLength, invalid bool) {
	for _, received := range p.Attrs {
		allowed, known := attributeLengths[received.Type]
		if !known {
			continue
		}
		if !allowed.Allows(len(received.Value)) {
			return received, allowed, true
		}
	}
	return Attr{}, ValueLength{}, false
}

// Allows reports whether the RFC allows a value of octets.
func (l ValueLength) Allows(octets int) bool {
	if l.unknown {
		return true
	}
	return octets >= l.Min && octets <= l.Max
}

// Problem says that the server sent a value of octets, which Allows refused, and
// what the RFC gives. It holds no octet of the value.
func (l ValueLength) Problem(octets int) string {
	var problem textbuf.Buffer
	problem.Str("the RADIUS server sent ").Str(l.Name)
	if octets == 0 && l.Min == 1 {
		return problem.Str(" with no value, and its RFC gives it at least 1 octet").String()
	}
	return problem.Str(" with a value of ").Int(int64(octets)).
		Str(" octets, and its RFC gives it ").Str(l.octets()).String()
}

// Fix says how to correct the attribute on the RADIUS server. otherwise is the
// other change that ends the fault, such as "remove it from the user's reply".
func (l ValueLength) Fix(otherwise string) string {
	var fix textbuf.Buffer
	fix.Str("on the RADIUS server, ")
	switch {
	case l.content != "":
		fix.Str("give ").Str(l.Name).Str(" ").Str(l.content)
	case l.Min == 1:
		fix.Str("give ").Str(l.Name).Str(" a value")
	case l.Max == fourOctets:
		fix.Str("define ").Str(l.Name).Str(" as a four-octet attribute")
	default:
		fix.Str("give ").Str(l.Name).Str(" a value of ").Str(l.octets()).Str(" octets")
	}
	return fix.Str(", or ").Str(otherwise).String()
}

// octets words the lengths the RFC allows, without a unit.
func (l ValueLength) octets() string {
	var said textbuf.Buffer
	switch l.Max {
	case l.Min:
		return said.Int(int64(l.Min)).String()
	case maxAttributeValue:
		return said.Str("at least ").Int(int64(l.Min)).String()
	default:
		return said.Int(int64(l.Min)).Str(" to ").Int(int64(l.Max)).String()
	}
}
