package reactor

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
)

// RFC requirement: RFC7432-8.2.1-9 positive -- a complete per-ES Ethernet A-D route survives the session ingress boundary byte-identically for RIB storage and propagation.
func TestEVPNIngressPreservesPerESZeroLabel(t *testing.T) {
	registerEVPNRecognizer(t)
	route := []byte{1, 25, 0, 1, 192, 0, 2, 1, 0, 7, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 255, 255, 255, 255, 0, 0, 0}
	body := makeUpdateBody(nil, mpReachAttrs(evpnFam, route), nil)
	update, action, err := nlriTypeTestSession().enforceRFC7606(wireu.NewWireUpdate(body, 0))
	require.NoError(t, err)
	require.Equal(t, message.RFC7606ActionNone, action)
	got, found := mpReachNLRIOf(t, update.Payload())
	require.True(t, found)
	require.Equal(t, route, got)
}

// Missing or extra Ethernet A-D label octets are framing errors, not a
// negative case of the requirement to support per-ES routes.
func TestEVPNIngressRejectsVariableLengthADLabels(t *testing.T) {
	registerEVPNRecognizer(t)
	for _, length := range []byte{22, 28} {
		for _, withdraw := range []bool{false, true} {
			route := append([]byte{1, length}, make([]byte, int(length))...)
			attrs := mpReachAttrs(evpnFam, route)
			if withdraw {
				attrs = mpUnreachAttrs(evpnFam, route)
			}
			body := makeUpdateBody(nil, attrs, nil)
			_, action, err := nlriTypeTestSession().enforceRFC7606(wireu.NewWireUpdate(body, 0))
			require.Error(t, err, "length %d, withdraw %t", length, withdraw)
			require.Equal(t, message.RFC7606ActionSessionReset, action)
		}
	}
}

// TestEVPNIngressAcceptsOnlyTheLengthsOfEachRouteType offers every Length from 0 to
// 60 for route types 2 to 5, announced and withdrawn.
//
// VALIDATES: RFC 7606 Section 5.3 -- an MP attribute is incorrect when "The length of
// any of the included NLRI is inconsistent with the given AFI/SAFI" -- with the
// lengths that the formats of RFC 7432 Sections 7.2 to 7.4 and RFC 9136 Section 3.1
// can have. Each other length is a session reset, and each of those is taken.
// PREVENTS: a route that no key function can name, stored by its raw octets, left out
// of the prefix count and refused when Ze sends it on.
func TestEVPNIngressAcceptsOnlyTheLengthsOfEachRouteType(t *testing.T) {
	registerEVPNRecognizer(t)
	for _, tc := range []struct {
		routeType byte
		lengths   []int
	}{
		{2, []int{33, 36, 37, 40, 49, 52}},
		{3, []int{17, 29}},
		{4, []int{23, 35}},
		{5, []int{34, 58}},
	} {
		t.Run(fmt.Sprintf("type %d", tc.routeType), func(t *testing.T) {
			for length := range 61 {
				route := append([]byte{tc.routeType, byte(length)}, make([]byte, length)...)
				for _, attrs := range [][]byte{mpReachAttrs(evpnFam, route), mpUnreachAttrs(evpnFam, route)} {
					body := makeUpdateBody(nil, attrs, nil)
					_, action, err := nlriTypeTestSession().enforceRFC7606(wireu.NewWireUpdate(body, 0))
					if slices.Contains(tc.lengths, length) {
						require.NoError(t, err, "length %d", length)
						require.Equal(t, message.RFC7606ActionNone, action, "length %d", length)
						continue
					}
					require.Error(t, err, "length %d", length)
					require.Equal(t, message.RFC7606ActionSessionReset, action, "length %d", length)
				}
			}
		})
	}
}
