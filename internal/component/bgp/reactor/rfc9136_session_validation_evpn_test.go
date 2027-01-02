// Design: docs/architecture/wire/nlri-evpn.md -- received EVPN route lengths
// RFC: standards/rfc/short/rfc9136.md -- Section 3.1, the Length of an IP Prefix route

package reactor

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// TestRFC9136SessionRefusesAnotherIPPrefixLength gives a session UPDATEs that carry
// one IP Prefix route, at 34 and 58 and one octet either side of each.
//
// VALIDATES: RFC 9136 Section 3.1 -- "The Length field of the BGP EVPN NLRI for an
// EVPN IP Prefix route MUST be either 34 (if IPv4 addresses are carried) or 58 (if
// IPv6 addresses are carried)." Another Length is a session reset, by RFC 7606
// Sections 5.3 and 3(j), whether the route is announced or withdrawn. An announced
// route of 34 or 58 leaves the check with the octets it arrived with.
// PREVENTS: the session taking such a route, and the RIB storing it by its raw octets.
//
// RFC requirement: RFC9136-3.1-1 negative -- received: Session.enforceRFC7606 answers a session reset for an MP_REACH_NLRI and for an MP_UNREACH_NLRI whose RT-5 NLRI has Length 33, 35, 57 or 59, and takes the same route with Length 34 or 58 unchanged.
func TestRFC9136SessionRefusesAnotherIPPrefixLength(t *testing.T) {
	registerEVPNRecognizer(t)
	for _, tc := range []struct {
		length byte
		taken  bool
	}{
		{34, true},
		{58, true},
		{33, false},
		{35, false},
		{57, false},
		{59, false},
	} {
		for _, withdraw := range []bool{false, true} {
			t.Run(fmt.Sprintf("Length %d withdraw %t", tc.length, withdraw), func(t *testing.T) {
				// RD 65000:7, zero ESI and Ethernet Tag, prefix length 24, prefix 10.1.2.0.
				value := make([]byte, tc.length)
				copy(value, []byte{0x00, 0x00, 0xFD, 0xE8, 0x00, 0x00, 0x00, 0x07})
				copy(value[22:], []byte{24, 10, 1, 2})
				route := append([]byte{5, tc.length}, value...)
				attrs := mpReachAttrs(evpnFam, route)
				if withdraw {
					attrs = mpUnreachAttrs(evpnFam, route)
				}
				received := makeUpdateBody(nil, attrs, nil)
				update, action, err := nlriTypeTestSession().enforceRFC7606(wireu.NewWireUpdate(received, 0))
				if !tc.taken {
					require.Error(t, err, "Length %d must not be taken", tc.length)
					require.Equal(t, message.RFC7606ActionSessionReset, action)
					return
				}
				require.NoError(t, err)
				require.Equal(t, message.RFC7606ActionNone, action)
				require.Equal(t, received, update.Payload(), "the UPDATE is unchanged")
			})
		}
	}
}
