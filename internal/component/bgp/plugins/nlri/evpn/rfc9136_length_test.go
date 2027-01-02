package evpn

import (
	"encoding/hex"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// TestRFC9136IPPrefixRouteSentWithLength34Or58 encodes EVPN IP Prefix routes
// through the in-process encoder every Ze announcement of the family uses.
//
// VALIDATES: RFC 9136 Section 3.1 -- "The Length field of the BGP EVPN NLRI for
// an EVPN IP Prefix route MUST be either 34 (if IPv4 addresses are carried) or
// 58 (if IPv6 addresses are carried)." The send half: an IPv4 route leaves with
// Length 0x22 and 34 octets after it, an IPv6 route with 0x3A and 58, with or
// without an operator label.
// PREVENTS: an encoder whose Length follows the label count instead of the
// address family.
//
// RFC requirement: RFC9136-3.1-1 positive -- sent: EncodeNLRIHex type5 with prefix 10.1.2.0/24 (with label 100, and with no label) emits route type 05, Length 22, then 34 octets; with prefix 2001:db8::/32 it emits 05, Length 3A, then 58 octets.
func TestRFC9136IPPrefixRouteSentWithLength34Or58(t *testing.T) {
	for _, tc := range []struct {
		command string
		length  string
		octets  int
	}{
		{"type5 rd 65000:7 prefix 10.1.2.0/24 label 100", "0522", 34},
		{"type5 rd 65000:7 prefix 10.1.2.0/24", "0522", 34},
		{"type5 rd 65000:7 prefix 2001:db8::/32 label 100", "053A", 58},
		{"type5 rd 65000:7 prefix 2001:db8::/32", "053A", 58},
	} {
		t.Run(tc.command, func(t *testing.T) {
			encoded, err := EncodeNLRIHex("l2vpn/evpn", strings.Fields(tc.command))
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(encoded), 4)
			assert.Equal(t, tc.length, encoded[:4], "route type 5 and its Length octet")
			assert.Len(t, encoded, 2*(2+tc.octets), "the Length counts every octet that follows it")
		})
	}
}

// TestRFC9136IPPrefixRouteNeverSentWithAnotherLength asks the encoder for an IP
// Prefix route with two label fields, the one input that would add three octets
// past 34 or 58.
//
// VALIDATES: RFC 9136 Section 3.1 Length rule on the send side: the route is
// refused with "IP Prefix route requires one label field" and nothing is
// encoded.
// PREVENTS: a 37- or 61-octet IP Prefix route reaching a peer.
//
// RFC requirement: RFC9136-3.1-1 negative -- sent: EncodeNLRIHex type5 with two label fields (label 100 label 200), for IPv4 and for IPv6, returns the error "IP Prefix route requires one label field" and no encoding.
func TestRFC9136IPPrefixRouteNeverSentWithAnotherLength(t *testing.T) {
	for _, prefix := range []string{"10.1.2.0/24", "2001:db8::/32"} {
		encoded, err := EncodeNLRIHex("l2vpn/evpn", strings.Fields("type5 rd 65000:7 prefix "+prefix+" label 100 label 200"))
		require.Error(t, err, prefix)
		assert.Contains(t, err.Error(), "IP Prefix route requires one label field")
		assert.Empty(t, encoded)
	}
}

// wrongIPPrefixLengths is the Length one octet either side of 34 and 58, each
// made by a label field of two or four octets in place of three.
//
// With the Length check gone, ParseEVPN decodes the routes of 33, 35 and 59
// octets. It answers nlri.ErrShortRead for 57, whose label field is short.
var wrongIPPrefixLengths = []struct {
	name        string
	length      byte
	prefix      netip.Prefix
	labelOctets int
}{
	{"Length 33", 33, netip.MustParsePrefix("10.1.2.0/24"), 2},
	{"Length 35", 35, netip.MustParsePrefix("10.1.2.0/24"), 4},
	{"Length 57", 57, netip.MustParsePrefix("2001:db8::/32"), 2},
	{"Length 59", 59, netip.MustParsePrefix("2001:db8::/32"), 4},
}

// ipPrefixSection is an EVPN NLRI section of two IP Prefix routes: route, whose
// label field holds labelOctets octets, then a well-formed one for 10.9.9.0/24.
// Three label octets give the first route Length 34 or 58. Its other fields are
// valid, and the second route supplies octets past its end, so a parser that
// lets a wrong Length through finds something to decode.
func ipPrefixSection(prefix netip.Prefix, labelOctets int) (route, section []byte) {
	route = ipPrefixRoute(prefix, []byte{0x00, 0x01, 0x01, 0x00}[:labelOctets])
	follower := ipPrefixRoute(netip.MustParsePrefix("10.9.9.0/24"), []byte{0x00, 0x02, 0x01})
	return route, append(append([]byte{}, route...), follower...)
}

// ipPrefixRoute is one IP Prefix route with RD 65000:7, a zero ESI, Ethernet
// Tag and gateway, and label as its label field.
func ipPrefixRoute(prefix netip.Prefix, label []byte) []byte {
	head := make([]byte, 22) // RD (8), ESI (10), Ethernet Tag (4)
	copy(head, []byte{0x00, 0x00, 0xFD, 0xE8, 0x00, 0x00, 0x00, 0x07})
	address := prefix.Addr().AsSlice()
	gateway := make([]byte, len(address))
	length := len(head) + 1 + len(address) + len(gateway) + len(label)
	return buildEVPNData(EVPNRouteType5, byte(length),
		head, []byte{byte(prefix.Bits())}, address, gateway, label)
}

// TestRFC9136IPPrefixRouteReceivedWithAnotherLengthIsRefused decodes IP Prefix
// routes whose Length is one octet either side of 34 and 58.
//
// VALIDATES: RFC 9136 Section 3.1 Length rule on the receive side: each is
// refused with ErrEVPNInvalidAddress, the parser's error for this check, and
// the same route with Length 34 or 58 decodes.
// PREVENTS: a parser that refuses only short routes, or refuses for another
// reason after slicing past the field.
//
// RFC requirement: RFC9136-3.1-1 negative -- received: an RT-5 NLRI with Length 33, 35, 57 or 59 fails ParseEVPN with ErrEVPNInvalidAddress, where the same route with a three-octet label field, Length 34 or 58, decodes.
func TestRFC9136IPPrefixRouteReceivedWithAnotherLengthIsRefused(t *testing.T) {
	for _, tc := range wrongIPPrefixLengths {
		t.Run(tc.name, func(t *testing.T) {
			_, control := ipPrefixSection(tc.prefix, 3)
			parsed, _, err := ParseEVPN(control, false)
			require.NoError(t, err)
			route, ok := parsed.(*EVPNType5)
			require.True(t, ok, "expected EVPNType5, got %T", parsed)
			require.Equal(t, tc.prefix, route.Prefix())

			_, data := ipPrefixSection(tc.prefix, tc.labelOctets)
			require.Equal(t, tc.length, data[1], "the Length the route states")
			_, _, err = ParseEVPN(data, false)
			require.ErrorIs(t, err, ErrEVPNInvalidAddress, "Length %d", tc.length)
		})
	}
}

// TestRFC9136IPPrefixRouteWithAnotherLengthIsReportedUnparsed decodes the same
// routes through DecodeNLRIHex, the decoder the plugin registers for the family.
//
// VALIDATES: RFC 9136 Section 3.1 Length rule where the routes of a section are
// reported: the route is an unparsed entry holding its octets, and the
// well-formed route after it is still decoded.
// PREVENTS: a prefix reported for a route whose Length is neither 34 nor 58.
//
// RFC requirement: RFC9136-3.1-1 negative -- received: DecodeNLRIHex reports an RT-5 NLRI with Length 33, 35, 57 or 59 as parsed false with its raw octets and no prefix, and decodes the 34-octet route that follows it.
func TestRFC9136IPPrefixRouteWithAnotherLengthIsReportedUnparsed(t *testing.T) {
	for _, tc := range wrongIPPrefixLengths {
		t.Run(tc.name, func(t *testing.T) {
			malformed, section := ipPrefixSection(tc.prefix, tc.labelOctets)
			require.Equal(t, tc.length, section[1], "the Length the route states")
			decoded, err := DecodeNLRIHex(familyNameEVPN, hex.EncodeToString(section), false, false)
			require.NoError(t, err)
			routes, ok := decoded.([]map[string]any)
			require.True(t, ok, "expected a route list, got %T", decoded)
			require.Len(t, routes, 2)
			assert.Equal(t, map[string]any{
				"code":        int(EVPNRouteType5),
				jsonKeyParsed: false,
				jsonKeyRaw:    strings.ToUpper(hex.EncodeToString(malformed)),
			}, routes[0], "Length %d must not be decoded", tc.length)
			assert.Equal(t, true, routes[1][jsonKeyParsed])
			assert.Equal(t, "10.9.9.0/24", routes[1][fieldPrefix])
		})
	}
}

// TestRFC9136IPPrefixRouteCommandAndConfigSentWithLength34Or58 builds IP Prefix
// routes through the two producers that do not use EncodeNLRIHex: the route
// command and the native configuration, which share l2vpnRouteToEVPNParams.
//
// VALIDATES: RFC 9136 Section 3.1 Length rule for both: an IPv4 route has
// Length 34 and that many octets, an IPv6 route 58, with or without a label,
// and the UPDATE of the route command carries those octets.
// PREVENTS: one of these producers writing a label stack of its own.
//
// RFC requirement: RFC9136-3.1-1 positive -- sent: EncodeRoute ip-prefix and the registered config route parser build route type 5 with Length 34 and 34 octets for 10.1.2.0/24, and Length 58 and 58 octets for 2001:db8::/32, each with label 100 and with no label; the UPDATE body of EncodeRoute holds that NLRI.
func TestRFC9136IPPrefixRouteCommandAndConfigSentWithLength34Or58(t *testing.T) {
	parser := registry.ConfigRouteParserByFamily(familyNameEVPN)
	require.NotNil(t, parser)
	for _, tc := range []struct {
		command string
		octets  int
	}{
		{"ip-prefix rd 65000:7 prefix 10.1.2.0/24 next-hop 192.0.2.1 label 100", 34},
		{"ip-prefix rd 65000:7 prefix 10.1.2.0/24 next-hop 192.0.2.1", 34},
		{"ip-prefix rd 65000:7 prefix 2001:db8::/32 next-hop 192.0.2.1 label 100", 58},
		{"ip-prefix rd 65000:7 prefix 2001:db8::/32 next-hop 192.0.2.1", 58},
	} {
		t.Run(tc.command, func(t *testing.T) {
			update, route, err := EncodeRoute(tc.command, familyNameEVPN, 65000, true, true, false)
			require.NoError(t, err)
			require.GreaterOrEqual(t, len(route), 2)
			require.Equal(t, []byte{byte(EVPNRouteType5), byte(tc.octets)}, route[:2], "route type 5 and its Length octet")
			require.Len(t, route, 2+tc.octets, "the Length counts every octet that follows it")
			require.Contains(t, string(update), string(route), "the UPDATE carries the NLRI")

			configured, err := parser(registry.ConfigRouteRequest{Content: strings.Fields(tc.command)})
			require.NoError(t, err)
			require.Equal(t, route, configured.NLRI, "the configured route has the same octets")
		})
	}
}
