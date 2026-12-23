// Related: extract_dns.go -- extractMSDNSServers
// Related: extract_vsa.go -- extractVSACoSProfile, extractVSARates
// Related: handler.go -- extractMSCHAP2Success
// Related: coa.go -- addVendorSpecific

package l2tpauthradius

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/radius"
)

// packedVSAttr builds one Vendor-Specific attribute that holds each attribute's
// sub-attributes. Every argument MUST name the same vendor.
func packedVSAttr(first radius.Attr, others ...radius.Attr) radius.Attr {
	const vendorIDLen = 4
	value := append([]byte(nil), first.Value...)
	for _, other := range others {
		value = append(value, other.Value[vendorIDLen:]...)
	}
	return radius.Attr{Type: radius.AttrVendorSpecific, Value: value}
}

// VALIDATES: both resolvers are read from one Vendor-Specific attribute, and
// both reach the session metadata.
// PREVENTS: the secondary resolver lost when a server packs the two.
func TestPackedVSACarriesBothDNSServers(t *testing.T) {
	resp := &radius.Packet{Attrs: []radius.Attr{packedVSAttr(
		buildVSAAttr(t, radius.VendorMicrosoft, radius.MSPrimaryDNSServer, []byte{192, 0, 2, 1}),
		buildVSAAttr(t, radius.VendorMicrosoft, radius.MSSecondaryDNSServer, []byte{192, 0, 2, 2}),
	)}}
	meta := extractAuthMetadata(resp, "alice")
	if meta == nil {
		t.Fatal("the packed attribute gave no session metadata")
	}
	if want := netip.MustParseAddr("192.0.2.1"); meta.DNSPrimary != want {
		t.Errorf("primary resolver %v, want %v", meta.DNSPrimary, want)
	}
	if want := netip.MustParseAddr("192.0.2.2"); meta.DNSSecondary != want {
		t.Errorf("secondary resolver %v, want %v", meta.DNSSecondary, want)
	}
}

// VALIDATES: a CoS profile that is not the first sub-attribute is read.
// PREVENTS: a subscriber served without the profile its RADIUS entry names.
func TestPackedVSACarriesCoSProfileAfterAnotherSubAttribute(t *testing.T) {
	resp := &radius.Packet{Attrs: []radius.Attr{packedVSAttr(
		buildVSAAttr(t, radius.VendorCisco, radius.CiscoAVPair, []byte("ip:addr-pool=pool1")),
		buildVSAAttr(t, radius.VendorCisco, radius.CiscoAVPair, []byte("subscriber:sub-qos-policy-in=gold")),
	)}}
	if got := extractVSACoSProfile(resp); got != "gold" {
		t.Errorf("CoS profile %q, want gold", got)
	}
}

// VALIDATES: a rate that is not the first sub-attribute is read.
// PREVENTS: a subscriber served with no rate limit.
func TestPackedVSACarriesRateAfterAnotherSubAttribute(t *testing.T) {
	const otherMikrotikType = 3
	resp := &radius.Packet{Attrs: []radius.Attr{packedVSAttr(
		buildVSAAttr(t, radius.VendorMikrotik, otherMikrotikType, []byte("group-a")),
		buildVSAAttr(t, radius.VendorMikrotik, radius.MikrotikRateLimit, []byte("10M/5M")),
	)}}
	down, up := extractVSARates(resp)
	if down != 10_000_000 || up != 5_000_000 {
		t.Errorf("rates %d/%d, want 10000000/5000000", down, up)
	}
}

// VALIDATES: MS-CHAP2-Success is found after another Microsoft sub-attribute,
// and the one that answers this exchange is used when another precedes it.
// PREVENTS: a login refused because the server packs its attributes, and an
// authenticator string of another exchange sent to the subscriber.
func TestMSCHAP2SuccessIsFoundByIdent(t *testing.T) {
	const (
		ident  = 7
		digits = "0123456789ABCDEF0123456789ABCDEF01234567"
		other  = "FFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFFF"
	)
	success := func(ident byte, digits string) radius.Attr {
		return buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAP2Success, mschap2SuccessAttr(ident, digits))
	}
	domain := buildVSAAttr(t, radius.VendorMicrosoft, 10, []byte("\x07EXAMPLE"))
	for _, tc := range []struct {
		name  string
		attrs []radius.Attr
		found bool
	}{
		{"packed after another", []radius.Attr{packedVSAttr(domain, success(ident, digits))}, true},
		{"after one of another exchange", []radius.Attr{success(ident+1, other), success(ident, digits)}, true},
		{"only one of another exchange", []radius.Attr{success(ident+1, digits)}, false},
		{"text after the digits", []radius.Attr{success(ident, digits+" M=welcome")}, false},
		{"one digit more", []radius.Attr{success(ident, digits+"0")}, false},
		{"no value", []radius.Attr{buildVSAAttr(t, radius.VendorMicrosoft, radius.MSCHAP2Success, nil)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := extractMSCHAP2Success(&radius.Packet{Attrs: tc.attrs}, ident)
			if !tc.found {
				if got != nil {
					t.Fatalf("used % x, want the attribute refused", got)
				}
				return
			}
			if len(got) != mschapv2AuthenticatorResponseLen {
				t.Fatalf("read %d octets, want %d", len(got), mschapv2AuthenticatorResponseLen)
			}
			if got[0] != 0x01 || got[1] != 0x23 {
				t.Fatalf("read % x, want the string of this exchange", got)
			}
		})
	}
}

// VALIDATES: a CoA-Request applies every sub-attribute of a packed attribute,
// and refuses the whole request for one it cannot read or does not support,
// wherever the attribute holds it.
// PREVENTS: a CoA-ACK for a change Ze did not make: the sub-attributes after
// the first were dropped without an answer.
func TestCoAReadsEverySubAttributeOfAPackedVSA(t *testing.T) {
	rate := vsa(t, radius.VendorMikrotik, radius.MikrotikRateLimit, "10M/10M")
	ingress := vsa(t, radius.VendorJuniper, radius.ERXIngressPolicyName, "gold")
	egress := vsa(t, radius.VendorJuniper, radius.ERXEgressPolicyName, "silver")
	truncated := packedVSAttr(rate)
	truncated.Value = append(truncated.Value, radius.MikrotikRateLimit, 9, '1')

	for _, tc := range []struct {
		name  string
		attrs []radius.Attr
		cause uint32
	}{
		{"one supported sub-attribute", []radius.Attr{rate}, 0},
		{"a second rate", []radius.Attr{packedVSAttr(rate, rate)}, radius.ErrorCauseInvalidAttributeValue},
		{"a second CoS profile", []radius.Attr{packedVSAttr(ingress, egress)}, radius.ErrorCauseInvalidAttributeValue},
		{"an unsupported second", []radius.Attr{packedVSAttr(rate, vsa(t, radius.VendorMikrotik, 200, "x"))}, radius.ErrorCauseInvalidAttributeValue},
		{"an empty second", []radius.Attr{packedVSAttr(rate, vsa(t, radius.VendorMikrotik, 200, ""))}, radius.ErrorCauseInvalidAttributeValue},
		{"a truncated second", []radius.Attr{truncated}, radius.ErrorCauseInvalidAttributeValue},
	} {
		t.Run(tc.name, func(t *testing.T) {
			change, cause := readCoAChange(&radius.Packet{Attrs: tc.attrs})
			if cause != tc.cause {
				t.Fatalf("Error-Cause %d, want %d", cause, tc.cause)
			}
			if cause != 0 && change != (coaChange{}) {
				t.Fatalf("a refused request left the change %+v", change)
			}
			if cause == 0 && change.download != 10_000_000 {
				t.Fatalf("download rate %d, want 10000000", change.download)
			}
		})
	}

	// A Cisco attribute can carry a pair Ze supports after one it does not: the
	// request is refused for the first, so the supported one is not applied.
	mixed := packedVSAttr(
		vsa(t, radius.VendorCisco, radius.CiscoAVPair, "ip:addr-pool=pool1"),
		vsa(t, radius.VendorCisco, radius.CiscoAVPair, "subscriber:sub-qos-policy-in=gold"))
	if _, cause := readCoAChange(&radius.Packet{Attrs: []radius.Attr{mixed}}); cause != radius.ErrorCauseInvalidAttributeValue {
		t.Fatalf("Error-Cause %d for an unsupported first sub-attribute, want 407", cause)
	}
}
