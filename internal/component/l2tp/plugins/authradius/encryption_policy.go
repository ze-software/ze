// Design: docs/architecture/l2tp/bng-1-radius-attributes.md -- MS-MPPE-Encryption-Policy
// RFC: standards/rfc/short/rfc2548.md -- MS-MPPE-Encryption-Policy (Section 2.4.4)
// Related: handler.go -- doRADIUS refuses the login of a profile that requires encryption
// Related: doctor_codes.go -- codeDoctorRADIUSEncryptionRequired

package l2tpauthradius

import (
	"encoding/binary"

	"github.com/ze-software/ze/internal/component/l2tp/ppp"
	"github.com/ze-software/ze/internal/component/radius"
)

const (
	// msEncryptionPolicyOctets is the length of the Policy field.
	// RFC 2548 Section 2.4.4: "The Policy field is 4 octets in length."
	msEncryptionPolicyOctets = 4
	// msEncryptionRequired is the Encryption-Required value of that field.
	msEncryptionRequired = 2
)

// encryptionPolicyFix is what changes on the RADIUS server for a policy Ze read.
const encryptionPolicyFix = "on the RADIUS server, remove MS-MPPE-Encryption-Policy from the subscriber's profile, or set it to 1 (Encryption-Allowed)"

// encryptionRefusal is one reason to refuse a login over PPP encryption. No
// text of it holds octets of the Access-Accept.
type encryptionRefusal struct {
	problem string // what the operator is told is wrong
	fix     string // what to change on the RADIUS server
	reply   string // what the subscriber is told
}

var (
	// encryptionRequired is Encryption-Required. Ze negotiates no CCP and holds
	// no MPPE keys, so no Ze setting can satisfy the profile.
	encryptionRequired = encryptionRefusal{
		problem: "the subscriber's RADIUS profile requires PPP encryption (MS-MPPE-Encryption-Policy 2), and Ze does not encrypt PPP",
		fix:     encryptionPolicyFix,
		reply:   "PPP encryption required but not supported",
	}
	// encryptionPolicyLength is a policy that is not four octets.
	encryptionPolicyLength = encryptionRefusal{
		problem: "the subscriber's RADIUS profile carries an MS-MPPE-Encryption-Policy that is not four octets, so Ze cannot tell whether it requires PPP encryption",
		fix:     encryptionPolicyFix,
		reply:   "the RADIUS encryption policy cannot be read",
	}
	// microsoftAttributeUnreadable is a Microsoft attribute Ze cannot decode.
	microsoftAttributeUnreadable = encryptionRefusal{
		problem: "the Access-Accept carries a Microsoft vendor attribute that Ze cannot decode, so Ze cannot tell whether it holds a policy that requires PPP encryption",
		fix:     "on the RADIUS server, correct the Microsoft (vendor 311) attributes of the subscriber's profile: the length octet of each sub-attribute must count its type octet, itself and its value",
		reply:   "a Microsoft attribute from the RADIUS server cannot be read",
	}
)

// refuseForEncryption answers the first reason an Access-Accept gives to refuse
// a session without PPP encryption, and false when the session can run without
// it.
//
// Wire format of the sub-attribute, inside a Vendor-Specific attribute (RFC
// 2865 Section 5.26) whose Vendor-Id is 311 (Microsoft):
//
//	 0                   1                   2                   3
//	 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	|  Vendor-Type  | Vendor-Length |             Policy
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//	           Policy (cont)        |
//	+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
//
//	offset 0: Vendor-Type, 7
//	offset 1: Vendor-Length, 6
//	offset 2: Policy, 4 octets (1 Encryption-Allowed, 2 Encryption-Required)
//
// Every policy of the packet is read, so a second one that requires encryption
// is not hidden by a first one that allows clear text. Any value other than 2
// requires nothing.
//
// RFC 2548 Section 2.4.4: "If the Policy field is equal to 2
// (Encryption-Required), any of the encryption types specified in the
// MS-MPPE-Encryption-Types Attribute MAY be used, but at least one MUST be
// used."
func refuseForEncryption(resp *radius.Packet) (encryptionRefusal, bool) {
	for vsa, err := range resp.VSAs() {
		if vsa.VendorID != radius.VendorMicrosoft {
			continue
		}
		// RFC 2865 Section 5: "If an Attribute is received in an Access-Accept,
		// Access-Reject or Access-Challenge packet with an invalid length, the
		// packet MUST either be treated as an Access-Reject or else silently
		// discarded."
		//
		// The octets Ze cannot decode can hold the encryption policy, so the
		// Accept is treated as a reject. Another vendor's cannot hold it.
		// refuse-by-default: guards doRADIUS -- true refuses the login, so the unreadable octets are never served.
		if err != nil {
			return microsoftAttributeUnreadable, true
		}
		if vsa.VendorType != radius.MSMPPEEncryptionPolicy {
			continue
		}
		if len(vsa.Value) != msEncryptionPolicyOctets {
			return encryptionPolicyLength, true
		}
		if binary.BigEndian.Uint32(vsa.Value) == msEncryptionRequired {
			return encryptionRequired, true
		}
	}
	return encryptionRefusal{}, false
}

// reportEncryptionRefusal logs the refusal of one login and raises it on the
// report bus (raiseLoginRefusal).
// No key attribute of the Access-Accept is read or copied. Safe for concurrent
// use.
func reportEncryptionRefusal(req ppp.EventAuthRequest, refusal encryptionRefusal) {
	logger().Warn("l2tp-auth-radius: login refused: "+refusal.problem,
		"code", codeDoctorRADIUSEncryptionRequired,
		"tunnel", req.TunnelID, "session", req.SessionID,
		"subscriber", req.Username, "fix", refusal.fix)
	raiseLoginRefusal(req, codeDoctorRADIUSEncryptionRequired, refusal.problem, refusal.fix)
}
