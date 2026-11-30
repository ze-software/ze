// Design: docs/architecture/plugin/rib-storage-design.md -- the export input's original MP next-hop field an Adj-RIB-Out entry retains
// Related: rib_sent_input.go -- newSentInput and sentInput.stamp, which store the field
// Related: rib_refresh_prepolicy_test.go -- the non-MP half of the same input
package rib

import (
	"bytes"
	"encoding/hex"
	"maps"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	pluginapi "github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	mpHopOwner       uint64 = 1
	mpHopDestination        = "192.0.2.9"
)

var (
	// ORIGIN IGP and a four-octet AS_PATH [65000]: the non-MP attributes every
	// section below shares, so each input is the sent block (SharesSent).
	mpHopOrigin = []byte{0x40, 0x01, 0x01, 0x00}
	mpHopASPath = []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xfd, 0xe8}
	// mpHopLegacyNextHop is NEXT_HOP (attribute 3) 10.0.0.1.
	mpHopLegacyNextHop = []byte{0x40, 0x03, 0x04, 0x0a, 0x00, 0x00, 0x01}

	mpHopGlobal    = netip.MustParseAddr("2001:db8::1").AsSlice()
	mpHopGlobalTwo = netip.MustParseAddr("2001:db8::2").AsSlice()
	mpHopSentHop   = netip.MustParseAddr("2001:db8::ff").AsSlice()
	mpHopLinkLocal = netip.MustParseAddr("fe80::1").AsSlice()
	mpHopRD        = make([]byte, 8)

	mpHopIPv6VPN  = family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}
	mpHopFlowSpec = family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}

	// Two routes per family, so one section's field is stamped on each.
	mpHopIPv6NLRI = []byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01, 48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x02}
	// RFC 4364/4659 VPN NLRI: bit length (24 label + 64 RD + 48), label, RD, prefix.
	mpHopVPNNLRI = []byte{
		136, 0x00, 0x01, 0x01, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01,
		136, 0x00, 0x01, 0x01, 0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x02, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x02,
	}
	// RFC 8955 flow specifications: length 5, destination prefix 10.0.1.0/24
	// and 10.0.2.0/24.
	mpHopFlowNLRI = []byte{0x05, 0x01, 0x18, 0x0a, 0x00, 0x01, 0x05, 0x01, 0x18, 0x0a, 0x00, 0x02}
	// Two IPv4 body routes: 10.88.1.0/24 and 10.88.2.0/24.
	mpHopBodyNLRI = []byte{24, 10, 88, 1, 24, 10, 88, 2}
)

// mpHopField answers an MP next-hop field as the sent event carries it: AFI
// (2), SAFI (1), next-hop length (1) and every next-hop octet.
func mpHopField(fam family.Family, nextHop ...[]byte) []byte {
	field := []byte{byte(fam.AFI >> 8), byte(fam.AFI), byte(fam.SAFI), 0}
	for _, part := range nextHop {
		field = append(field, part...)
	}
	field[3] = byte(len(field) - 4)
	return field
}

// mpHopSection answers a path-attribute section: ORIGIN, AS_PATH, legacy (an
// attribute 3 or nil), then MP_REACH_NLRI with field, the reserved octet and
// nlri (RFC 4760 Section 3), or no MP_REACH_NLRI when field is nil.
func mpHopSection(legacy, field, nlri []byte) []byte {
	section := append(bytes.Clone(mpHopOrigin), mpHopASPath...)
	section = append(section, legacy...)
	if field == nil {
		return section
	}
	value := append(bytes.Clone(field), 0)
	value = append(value, nlri...)
	section = append(section, 0x90, 14, byte(len(value)>>8), byte(len(value)))
	return append(section, value...)
}

// mpHopBody answers an UPDATE body with no withdrawn routes, attrs and the
// body NLRI bodyNLRI.
func mpHopBody(attrs, bodyNLRI []byte) []byte {
	body := []byte{0, 0, byte(len(attrs) >> 8), byte(len(attrs))}
	body = append(body, attrs...)
	return append(body, bodyNLRI...)
}

// mpHopMessage answers the sent UPDATE body as a structured RawMessage whose
// export input the producer builds from the input section.
func mpHopMessage(t *testing.T, id uint64, body, inputSection []byte) *bgptypes.RawMessage {
	t.Helper()
	attrOctets := int(body[2])<<8 | int(body[3])
	sentSection := body[4 : 4+attrOctets]
	input, err := wireu.NewPrePolicyInput(wireu.PrePolicyRailForward, true, inputSection, sentSection)
	require.NoError(t, err)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(body, encoding)
	attributes, err := update.Attrs()
	require.NoError(t, err)
	return &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, Direction: rpc.DirectionSent, MessageID: id,
		RawBytes: body, WireUpdate: update, AttrsWire: attributes, PrePolicy: input}
}

// mpHopJSON answers message written as a format=full sent event, the way a
// forked bgp-rib receives it.
func mpHopJSON(message *bgptypes.RawMessage) []byte {
	peer := pluginapi.PeerInfo{PeerOwner: mpHopOwner, Address: netip.MustParseAddr(mpHopDestination),
		PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000}
	return format.AppendSentMessage(nil, &peer, *message,
		bgptypes.ContentConfig{Encoding: pluginapi.EncodingJSON, Format: pluginapi.FormatFull})
}

// mpHopDeliver feeds message to r over the structured transport or the JSON one.
func mpHopDeliver(t *testing.T, r *RIBManager, structured bool, message *bgptypes.RawMessage) {
	t.Helper()
	if structured {
		r.handleSentStructured(&rpc.StructuredEvent{PeerOwner: mpHopOwner, PeerAddress: mpHopDestination,
			PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000, MessageID: message.MessageID, RawMessage: message})
		return
	}
	event, err := parseEvent(mpHopJSON(message))
	require.NoError(t, err)
	r.handleSent(event)
}

// mpHopEntries answers a copy of the destination's stored routes of fam.
func mpHopEntries(t *testing.T, r *RIBManager, fam family.Family) map[ribOutKey]ribOutEntry {
	t.Helper()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	entries := make(map[ribOutKey]ribOutEntry, len(r.ribOut[mpHopOwner][fam]))
	maps.Copy(entries, r.ribOut[mpHopOwner][fam])
	return entries
}

// newMPHopRIB answers a RIB whose stored entries return their pool references
// when the test ends.
func newMPHopRIB(t *testing.T) *RIBManager {
	t.Helper()
	r := newTestRIBManager(t)
	t.Cleanup(func() {
		r.peerMu.Lock()
		defer r.peerMu.Unlock()
		for _, families := range r.ribOut {
			for _, routes := range families {
				for _, entry := range routes {
					entry.release()
				}
			}
		}
		r.ribOut = make(map[uint64]map[family.Family]map[ribOutKey]ribOutEntry)
	})
	return r
}

func mpHopTransports() map[string]bool {
	return map[string]bool{"structured": true, "full-json": false}
}

// TestRefreshOriginalMPNextHop stores sent UPDATEs whose export input carries
// an MP_REACH_NLRI next hop other than the one sent, through both sent
// handlers, and reads the field each stored route keeps.
//
// VALIDATES: AC-3, AC-4 -- every route of the input's MP family keeps the
// complete original next-hop field, byte for byte: a 16-octet global IPv6
// address, a 32-octet global plus link-local pair, a VPN next hop with its
// route distinguisher, and a declared length of zero (RFC 8955). The field is
// kept when the non-MP attributes equal the sent ones and when an attribute 3
// coexists with it, and both transports store the same octets.
// PREVENTS: a refresh judging the next hop Ze sent, a displayed IP or a family
// default as the route's input, or losing the link-local half or the RD.
func TestRefreshOriginalMPNextHop(t *testing.T) {
	cases := []struct {
		name   string
		fam    family.Family
		legacy []byte
		input  []byte
		sent   []byte
		nlri   []byte
	}{
		{"ipv6-global", family.IPv6Unicast, nil,
			mpHopField(family.IPv6Unicast, mpHopGlobal), mpHopField(family.IPv6Unicast, mpHopSentHop), mpHopIPv6NLRI},
		{"ipv6-global-link-local", family.IPv6Unicast, nil,
			mpHopField(family.IPv6Unicast, mpHopGlobal, mpHopLinkLocal), mpHopField(family.IPv6Unicast, mpHopSentHop), mpHopIPv6NLRI},
		{"ipv6-vpn-rd", mpHopIPv6VPN, nil,
			mpHopField(mpHopIPv6VPN, mpHopRD, mpHopGlobal), mpHopField(mpHopIPv6VPN, mpHopRD, mpHopSentHop), mpHopVPNNLRI},
		{"flowspec-zero-length", mpHopFlowSpec, nil,
			mpHopField(mpHopFlowSpec), mpHopField(mpHopFlowSpec), mpHopFlowNLRI},
		{"attribute-3-coexists", family.IPv6Unicast, mpHopLegacyNextHop,
			mpHopField(family.IPv6Unicast, mpHopGlobal), mpHopField(family.IPv6Unicast, mpHopSentHop), mpHopIPv6NLRI},
	}
	for _, tc := range cases {
		for transport, structured := range mpHopTransports() {
			t.Run(tc.name+"/"+transport, func(t *testing.T) {
				r := newMPHopRIB(t)
				body := mpHopBody(mpHopSection(tc.legacy, tc.sent, tc.nlri), nil)
				message := mpHopMessage(t, 30, body, mpHopSection(tc.legacy, tc.input, tc.nlri))
				require.Equal(t, tc.input, message.PrePolicy.MPNextHop, "the producer kept the input's field")
				mpHopDeliver(t, r, structured, message)

				entries := mpHopEntries(t, r, tc.fam)
				require.Len(t, entries, 2, "both routes of the section are stored")
				for key, entry := range entries {
					require.Equal(t, ribOutInputSharesSent, entry.InputKind, "%v: equal non-MP input shares the sent block", key)
					require.Equal(t, string(tc.input), entry.InputMPNextHop, "%v: the original next-hop field", key)
					attributes, ok := entry.prePolicyAttributes()
					require.True(t, ok, "%v: the input is recorded", key)
					require.Equal(t, mpHopSection(tc.legacy, nil, nil), attributes, "%v: the non-MP input, attribute 3 included", key)
				}
			})
		}
	}
}

// TestRefreshMPNextHopFollowsItsSection stores two sent UPDATEs whose non-MP
// attributes and sent next hop are byte-identical while their inputs name
// different MP next hops, each for its own route.
//
// VALIDATES: AC-3 -- the field is kept per source section and route, apart
// from attribute equality: two routes reading one identical non-MP input keep
// the next hop their own input carried.
// PREVENTS: a field kept beside the pooled attribute block, so a refresh of
// one route replays the other route's next hop.
func TestRefreshMPNextHopFollowsItsSection(t *testing.T) {
	first := mpHopField(family.IPv6Unicast, mpHopGlobal)
	second := mpHopField(family.IPv6Unicast, mpHopGlobalTwo)
	sent := mpHopField(family.IPv6Unicast, mpHopSentHop)
	firstRoute, secondRoute := mpHopIPv6NLRI[:7], mpHopIPv6NLRI[7:]
	for transport, structured := range mpHopTransports() {
		t.Run(transport, func(t *testing.T) {
			r := newMPHopRIB(t)
			mpHopDeliver(t, r, structured, mpHopMessage(t, 31,
				mpHopBody(mpHopSection(nil, sent, firstRoute), nil), mpHopSection(nil, first, firstRoute)))
			mpHopDeliver(t, r, structured, mpHopMessage(t, 32,
				mpHopBody(mpHopSection(nil, sent, secondRoute), nil), mpHopSection(nil, second, secondRoute)))

			entries := mpHopEntries(t, r, family.IPv6Unicast)
			require.Len(t, entries, 2)
			byMessage := make(map[uint64]ribOutEntry, 2)
			for _, entry := range entries {
				byMessage[entry.MsgID] = entry
			}
			firstInput, firstOK := byMessage[31].prePolicyAttributes()
			secondInput, secondOK := byMessage[32].prePolicyAttributes()
			require.True(t, firstOK)
			require.True(t, secondOK)
			require.Equal(t, firstInput, secondInput, "both routes read one identical non-MP input")
			require.Equal(t, ribOutInputSharesSent, byMessage[31].InputKind)
			require.Equal(t, ribOutInputSharesSent, byMessage[32].InputKind)
			require.Equal(t, string(first), byMessage[31].InputMPNextHop, "the first route keeps its own next hop")
			require.Equal(t, string(second), byMessage[32].InputMPNextHop, "the second route keeps its own next hop")
		})
	}
}

// TestRefreshMPNextHopOnlyOnItsFamily stores one sent UPDATE announcing IPv4
// body routes beside IPv6 routes in MP_REACH_NLRI, its input carrying both an
// attribute 3 and an MP next hop.
//
// VALIDATES: AC-3 -- only the routes of the MP_REACH_NLRI family keep the MP
// field; a body route of the same section is a legacy input and keeps none.
// PREVENTS: a refresh of an IPv4 body route replaying it with an IPv6 next
// hop, or an IPv6 route losing its field to the legacy half.
func TestRefreshMPNextHopOnlyOnItsFamily(t *testing.T) {
	input := mpHopField(family.IPv6Unicast, mpHopGlobal, mpHopLinkLocal)
	sent := mpHopField(family.IPv6Unicast, mpHopSentHop)
	for transport, structured := range mpHopTransports() {
		t.Run(transport, func(t *testing.T) {
			r := newMPHopRIB(t)
			body := mpHopBody(mpHopSection(mpHopLegacyNextHop, sent, mpHopIPv6NLRI), mpHopBodyNLRI)
			mpHopDeliver(t, r, structured, mpHopMessage(t, 33, body, mpHopSection(mpHopLegacyNextHop, input, mpHopIPv6NLRI)))

			legacy := mpHopEntries(t, r, family.IPv4Unicast)
			require.Len(t, legacy, 2, "both body routes are stored")
			for key, entry := range legacy {
				require.Equal(t, ribOutInputSharesSent, entry.InputKind, "%v", key)
				require.Empty(t, entry.InputMPNextHop, "%v: a body route is a legacy input", key)
			}
			mp := mpHopEntries(t, r, family.IPv6Unicast)
			require.Len(t, mp, 2, "both MP routes are stored")
			for key, entry := range mp {
				require.Equal(t, string(input), entry.InputMPNextHop, "%v: the MP route keeps the field", key)
			}
		})
	}
}

// TestRefreshMalformedMPNextHopRecordsNoInput edits the format=full sent event
// of an MP route the way a broken or foreign writer could, and stores it.
//
// VALIDATES: AC-3 -- a pre-policy-mp-next-hop shorter than its own length
// octet, shorter than its header or not hex, and an event missing the rail or
// the width it requires, each store the route with no input: the sent view is
// kept for show and withdrawal, and a refresh has no input to judge.
// PREVENTS: a guessed or truncated next hop recorded as the route's input,
// which a refresh would then replay.
func TestRefreshMalformedMPNextHopRecordsNoInput(t *testing.T) {
	input := mpHopField(family.IPv6Unicast, mpHopGlobal, mpHopLinkLocal)
	field := `"pre-policy-mp-next-hop":"` + hex.EncodeToString(input) + `"`
	edits := []struct {
		name, old, new string
	}{
		{"truncated-next-hop", field, field[:len(field)-17] + `"`},
		{"shorter-than-header", field, `"pre-policy-mp-next-hop":"0002"`},
		{"not-hex", field, `"pre-policy-mp-next-hop":"zz"`},
		{"rail-absent", `"pre-policy-rail":"forward",`, ``},
		{"width-absent", `,"pre-policy-asn4":true`, ``},
	}
	for _, edit := range edits {
		t.Run(edit.name, func(t *testing.T) {
			r := newMPHopRIB(t)
			body := mpHopBody(mpHopSection(nil, mpHopField(family.IPv6Unicast, mpHopSentHop), mpHopIPv6NLRI), nil)
			data := mpHopJSON(mpHopMessage(t, 34, body, mpHopSection(nil, input, mpHopIPv6NLRI)))
			require.Contains(t, string(data), edit.old, "the writer's event carries the member this case edits")
			event, err := parseEvent(bytes.Replace(data, []byte(edit.old), []byte(edit.new), 1))
			require.NoError(t, err)
			r.handleSent(event)

			entries := mpHopEntries(t, r, family.IPv6Unicast)
			require.Len(t, entries, 2, "the sent routes are still stored")
			for key, entry := range entries {
				require.True(t, entry.AttrHandle.IsValid(), "%v: the sent view is kept", key)
				require.Equal(t, ribOutInputUnrecorded, entry.InputKind, "%v: no input is recorded", key)
				require.Empty(t, entry.InputMPNextHop, "%v: no next-hop field is recorded", key)
			}
		})
	}
}
