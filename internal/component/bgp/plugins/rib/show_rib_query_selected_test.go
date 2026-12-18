// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib query-selected batch handler
// Related: rib_query_selected.go -- querySelectedCommand and queryPathSelected
// Related: ../../ribinspect/selection.go -- SelectionQuery, SelectionRequest, SelectionAnswer, QuerySelectedBatch
package rib

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// wireLocalPrefAttr builds a 7-byte LOCAL_PREF attribute TLV for lp.
func wireLocalPrefAttr(lp uint32) []byte {
	buf := []byte{0x40, byte(attribute.AttrLocalPref), 4, 0, 0, 0, 0}
	binary.BigEndian.PutUint32(buf[3:], lp)
	return buf
}

// wireNextHopAttr builds a 7-byte IPv4 NEXT_HOP attribute TLV.
func wireNextHopAttr(ip [4]byte) []byte {
	return []byte{0x40, byte(attribute.AttrNextHop), 4, ip[0], ip[1], ip[2], ip[3]}
}

// wireVPNv4NLRI encodes one IPv4 MPLS-VPN NLRI: 1-byte bit length, 3-byte
// bottom-of-stack label, 8-byte RD (type 0: 2-byte ASN + 4-byte val), and
// 3-byte /24 IPv4 prefix.
func wireVPNv4NLRI(label uint32, rdASN uint16, rdVal uint32, pfx [3]byte) []byte {
	// Bits: 24 (label) + 64 (RD) + 24 (/24) = 112 bits.
	l := (label << 4) | 0x01 // bottom-of-stack bit set
	out := make([]byte, 1+3+8+3)
	out[0] = 112
	out[1] = byte(l >> 16)
	out[2] = byte(l >> 8)
	out[3] = byte(l)
	// RD type 0 (0x00, 0x00) + ASN(2) + Value(4)
	binary.BigEndian.PutUint16(out[6:8], rdASN)
	binary.BigEndian.PutUint32(out[8:12], rdVal)
	copy(out[12:15], pfx[:])
	return out
}

// TestQuerySelectedAnswersSelection proves `request bgp rib query-selected`
// answers BGP's recorded selection in exact query order across CIDR winners,
// multipath siblings, unselected paths, unknown prefixes, ADD-PATH distinct
// path identifiers, VPN routes with different labels, and FlowSpec winners,
// and rejects malformed arguments cleanly.
//
// VALIDATES: spec-show-rib-11-bgp-received AC-17 and C-3 (bgp-rib half).
// PREVENTS: bgp-adj-rib-in receiving wrong selection verdicts for multipath
// siblings, ADD-PATH path-ids, relabeled VPN paths, or FlowSpec winners.
func TestQuerySelectedAnswersSelection(t *testing.T) {
	found, _, _ := declByName(ribinspect.CommandQuerySelected)
	require.True(t, found, "bgp-rib must declare %s", ribinspect.CommandQuerySelected)

	r := newTestRIBManager(t)
	r.maximumPaths.Store(2)
	r.relaxASPath.Store(true)

	nh1 := netip.MustParseAddr("10.0.0.1")
	nh2 := netip.MustParseAddr("10.0.0.2")
	nh3 := netip.MustParseAddr("10.0.0.3")
	electionFixtureLocRIB(t, r, nh1, nh2, nh3)

	p1Addr := netip.MustParseAddr("192.0.2.1")
	p2Addr := netip.MustParseAddr("192.0.2.2")
	p3Addr := netip.MustParseAddr("192.0.2.3")

	peer1 := storage.NewPeerRIB(p1Addr.String())
	peer2 := storage.NewPeerRIB(p2Addr.String())
	peer3 := storage.NewPeerRIB(p3Addr.String())
	peer1.SetAddPath(family.IPv4Unicast, true)

	r.peerMeta[1] = &peerMetadata{Address: p1Addr, ConnectionID: 11, LocalASN: 65000, PeerASN: 65001, RemoteRouterID: 0x01010101}
	r.peerMeta[2] = &peerMetadata{Address: p2Addr, ConnectionID: 22, LocalASN: 65000, PeerASN: 65002, RemoteRouterID: 0x02020202}
	r.peerMeta[3] = &peerMetadata{Address: p3Addr, ConnectionID: 33, LocalASN: 65000, PeerASN: 65003, RemoteRouterID: 0x03030303}
	r.bgpPeers[1] = peer1
	r.bgpPeers[2] = peer2
	r.bgpPeers[3] = peer3

	attrs1High := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, wireNextHopAttr([4]byte{10, 0, 0, 1}), wireLocalPrefAttr(200))
	attrs2High := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, wireNextHopAttr([4]byte{10, 0, 0, 2}), wireLocalPrefAttr(200))
	attrs3Low := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, wireNextHopAttr([4]byte{10, 0, 0, 3}), wireLocalPrefAttr(100))

	// 1. CIDR prefix 10.10.0.0/24: peer1 (ADD-PATH pathID=7) winner, peer2 multipath sibling, peer3 unselected loser.
	p10NLRIAddPath := []byte{0, 0, 0, 7, 24, 10, 10, 0}
	p10NLRIPlain := []byte{24, 10, 10, 0}
	peer1.Insert(family.IPv4Unicast, attrs1High, p10NLRIAddPath)
	peer2.Insert(family.IPv4Unicast, attrs2High, p10NLRIPlain)
	peer3.Insert(family.IPv4Unicast, attrs3Low, p10NLRIPlain)

	// 2. ADD-PATH distinct path-ids on 10.20.0.0/24 from peer1: pathID=1 (LP 200, winner) vs pathID=2 (LP 100, loser).
	attrs1Low := concatBytes(wireOriginAttr(attribute.OriginIGP), testWireASPath65001, wireNextHopAttr([4]byte{10, 0, 0, 1}), wireLocalPrefAttr(100))
	peer1.Insert(family.IPv4Unicast, attrs1High, []byte{0, 0, 0, 1, 24, 10, 20, 0})
	peer1.Insert(family.IPv4Unicast, attrs1Low, []byte{0, 0, 0, 2, 24, 10, 20, 0})

	// 3. VPNv4 route (RD 65000:1, 10.30.0.0/24): peer1 with label 100 wins, peer2 with label 200 loses.
	// Querying peer1 with label 300 must still match because routeIdentity strips labels.
	vpnFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	flowFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	vpnPeer1Label100 := wireVPNv4NLRI(100, 65000, 1, [3]byte{10, 30, 0})
	vpnPeer1Label300 := wireVPNv4NLRI(300, 65000, 1, [3]byte{10, 30, 0})
	vpnPeer2Label200 := wireVPNv4NLRI(200, 65000, 1, [3]byte{10, 30, 0})
	peer1.Insert(vpnFam, attrs1High, vpnPeer1Label100)
	peer2.Insert(vpnFam, attrs3Low, vpnPeer2Label200)

	// Run elections for all stored CIDR and VPN routes.
	r.reselectAIGPRoutes()

	// 4. FlowSpec winner recorded in immutable flowSpecState snapshot.
	// Wire FlowSpec NLRI: length=5, type=1 (dest prefix), prefixLen=24, 198.51.100.
	flowWire := []byte{5, 1, 24, 198, 51, 100}
	flowRuleKey := ribevents.FlowSpecKey(flowWire)
	require.NotEmpty(t, flowRuleKey)
	r.flowSpec.Store(&flowSpecState{
		best: map[flowSpecRule]*flowSpecWinner{
			{family: flowFam, nlri: flowRuleKey}: {
				key: ribevents.ValidationRoute{
					Peer:         p1Addr,
					PeerOwner:    1,
					ConnectionID: 11,
					Family:       flowFam,
					NLRI:         flowRuleKey,
				},
				storeOwner: 1,
				addPath:    false,
			},
		},
	})

	queries := []ribinspect.SelectionQuery{
		// [0] CIDR winner (peer1, ADD-PATH pathID=7) -> true
		{Peer: p1Addr, PeerOwner: 1, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.10.0.0/24"), PathID: 7, AddPath: true},
		// [1] CIDR multipath sibling (peer2) -> true
		{Peer: p2Addr, PeerOwner: 2, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.10.0.0/24")},
		// [2] CIDR unselected loser (peer3) -> false
		{Peer: p3Addr, PeerOwner: 3, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.10.0.0/24")},
		// [3] Unknown prefix -> false
		{Peer: p1Addr, PeerOwner: 1, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.99.0.0/24"), PathID: 7, AddPath: true},
		// [4] ADD-PATH winner (pathID=1) -> true
		{Peer: p1Addr, PeerOwner: 1, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.20.0.0/24"), PathID: 1, AddPath: true},
		// [5] ADD-PATH loser (pathID=2) -> false
		{Peer: p1Addr, PeerOwner: 1, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.20.0.0/24"), PathID: 2, AddPath: true},
		// [6] ADD-PATH wrong mode (AddPath=false for ADD-PATH winner) -> false
		{Peer: p1Addr, PeerOwner: 1, Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.20.0.0/24")},
		// [7] VPN winner with original label 100 -> true
		{Peer: p1Addr, PeerOwner: 1, Family: vpnFam, NLRIHex: hex.EncodeToString(vpnPeer1Label100)},
		// [8] VPN winner queried with different label 300 (same RD+prefix) -> true
		{Peer: p1Addr, PeerOwner: 1, Family: vpnFam, NLRIHex: hex.EncodeToString(vpnPeer1Label300)},
		// [9] VPN unselected loser (peer2, label 200) -> false
		{Peer: p2Addr, PeerOwner: 2, Family: vpnFam, NLRIHex: hex.EncodeToString(vpnPeer2Label200)},
		// [10] FlowSpec winner (exact peer, owner, connection) -> true
		{Peer: p1Addr, PeerOwner: 1, ConnectionID: 11, Family: flowFam, NLRIHex: hex.EncodeToString(flowWire)},
		// [11] FlowSpec wrong peer -> false
		{Peer: p2Addr, PeerOwner: 2, ConnectionID: 22, Family: flowFam, NLRIHex: hex.EncodeToString(flowWire)},
		// [12] FlowSpec wrong connectionID -> false
		{Peer: p1Addr, PeerOwner: 1, ConnectionID: 99, Family: flowFam, NLRIHex: hex.EncodeToString(flowWire)},
	}

	want := []bool{
		true,  // [0] CIDR winner
		true,  // [1] CIDR multipath sibling
		false, // [2] CIDR loser
		false, // [3] unknown prefix
		true,  // [4] ADD-PATH pathID=1 winner
		false, // [5] ADD-PATH pathID=2 loser
		false, // [6] ADD-PATH mode mismatch
		true,  // [7] VPN winner label 100
		true,  // [8] VPN winner label 300
		false, // [9] VPN loser
		true,  // [10] FlowSpec winner
		false, // [11] FlowSpec wrong peer
		false, // [12] FlowSpec wrong connection
	}

	// Drive end-to-end through ribinspect.QuerySelectedBatch -> r.handleCommand.
	dispatch := func(_ context.Context, cmd string, args ...string) (string, json.RawMessage, error) {
		status, data, err := r.handleCommand(cmd, "", args)
		if err != nil {
			return status, nil, err
		}
		raw, err := json.Marshal(data)
		return status, raw, err
	}
	got, err := ribinspect.QuerySelectedBatch(context.Background(), dispatch, queries)
	require.NoError(t, err)
	assert.Equal(t, want, got, "verdicts must match in exact query order")

	// Argument and payload validation errors.
	status, _, err := r.handleCommand(ribinspect.CommandQuerySelected, "", nil)
	assert.Equal(t, statusError, status)
	require.Error(t, err)

	status, _, err = r.handleCommand(ribinspect.CommandQuerySelected, "", []string{"not-json"})
	assert.Equal(t, statusError, status)
	require.Error(t, err)
}
