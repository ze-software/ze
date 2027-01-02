// Design: docs/architecture/plugin/rib-storage-design.md -- what bgp-rib does with a route whose attributes it cannot read
// Related: rib_structured.go -- handleReceivedStructured and storeWithLabels, under test
// Related: rib_full_table_test.go -- a route that the tables have no room for, which does replace the older one

package rib

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestUnreadableUpdateLeavesTheOlderRouteAsItWas receives a route, and then an
// UPDATE for the same prefix with an attribute that is there twice. The session
// takes the second one out of an UPDATE of a BGP peer, so only another producer of
// events can send this. The event names the prefixes and the attributes apart, and
// only the attributes are wrong here: an UPDATE that is wrong itself gives no prefix
// of MP_REACH_NLRI.
//
// VALIDATES: the route that is stored keeps its message, its source and its labels,
// nothing keeps the labels of the other one, and the doctor says that an UPDATE was
// dropped.
// PREVENTS: a route with the attributes of one UPDATE and the identity of another.
// A check that the source still has the route it announced then answers wrongly. And
// a route that is missing with no word of it.
//
// MUTATION: in handleReceivedStructured, stamp the entry when insertErr is not nil
// (two places). In storeWithLabels, go on after an error that is not for room, or
// keep the reference to the labels. Remove the call of noteReceivedDrop.
func TestUnreadableUpdateLeavesTheOlderRouteAsItWas(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.1")
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0}
	hop := []byte{0x40, 3, 4, 10, 0, 0, 1}
	reach := func(fam family.Family, nextHop, nlri []byte) []byte {
		value := slices.Concat([]byte{0, byte(fam.AFI), byte(fam.SAFI), byte(len(nextHop))}, nextHop, []byte{0}, nlri)
		return append([]byte{0x80, 14, byte(len(value))}, value...)
	}
	address := netip.MustParseAddr("2001:db8::1").AsSlice()
	prefix := netip.MustParsePrefix("10.0.0.0/8")
	labeled := func(label uint32) []byte {
		return slices.Concat(attrs, reach(labeledFamily, []byte{10, 0, 0, 1}, labeledNLRI(0, false, prefix, []uint32{label})))
	}
	for _, tc := range []struct {
		name         string
		fam          family.Family
		first, later []byte // the attributes of each UPDATE, without the repeated one
		nlri         []byte // after the attributes
		stored       []byte
	}{
		{"prefix of the UPDATE body", family.IPv4Unicast, slices.Concat(attrs, hop), slices.Concat(attrs, hop), []byte{8, 10}, []byte{8, 10}},
		{
			"prefix of MP_REACH_NLRI", family.IPv6Unicast,
			slices.Concat(attrs, reach(family.IPv6Unicast, address, []byte{32, 0x20, 1, 0xd, 0xb8})),
			slices.Concat(attrs, reach(family.IPv6Unicast, address, []byte{32, 0x20, 1, 0xd, 0xb8})),
			nil,
			[]byte{32, 0x20, 1, 0xd, 0xb8},
		},
		{"labeled prefix", labeledFamily, labeled(100), labeled(200), nil, []byte{8, 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestRIBManager(t)
			t.Cleanup(r.shutdownReceivedSources)
			encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
			require.NoError(t, err)
			receive := func(message uint64, attributes, repeated []byte) {
				update := wireu.NewWireUpdate(buildTestIPv4UpdateBody(nil, attributes, tc.nlri), encoding)
				packed, err := wireu.NewWireUpdate(buildTestIPv4UpdateBody(nil, slices.Concat(attributes, repeated), nil), encoding).Attrs()
				require.NoError(t, err)
				update.SetSourceOwner(1)
				r.handleReceivedStructured(&rpc.StructuredEvent{
					EventType: rpc.EventKindUpdate, ConnectionID: 41,
					PeerAddress: peer.String(), PeerOwner: 1, PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000,
					RawMessage: &bgptypes.RawMessage{
						Type: msgtype.TypeUPDATE, SourceOwner: 1,
						WireUpdate: update, AttrsWire: packed, MessageID: message, SourcePolicyEpoch: message, SourceReceipt: message,
					},
				})
			}
			receive(81, tc.first, nil)
			before, stored := r.bgpPeers[1].Lookup(tc.fam, tc.stored)
			require.True(t, stored)
			require.Equal(t, uint64(81), before.MsgID)
			labels := r.bgpPeers[1].LookupLabels(tc.fam, tc.stored)

			origin := []byte{0x40, 1, 1, 0}
			_, _, _, err = storage.ParseRouteEntry(slices.Concat(tc.later, origin))
			require.Error(t, err)
			require.False(t, storage.RefusedForRoom(err))
			require.Empty(t, r.receivedDropDoctorCheck())
			require.Zero(t, pool.DrainForTest())
			stacks := tableFigures(t, "labels").Live
			receive(82, tc.later, origin)
			require.Zero(t, pool.DrainForTest())
			require.Equal(t, stacks, tableFigures(t, "labels").Live, "the refused labels are still held")
			dropped := r.receivedDropDoctorCheck()
			require.Len(t, dropped, 1)
			require.Contains(t, dropped[0].Message, "1 received BGP UPDATE")
			require.Contains(t, dropped[0].Message, "its path attributes could not be read")

			after, stored := r.bgpPeers[1].Lookup(tc.fam, tc.stored)
			require.True(t, stored)
			require.Equal(t, before, after)
			require.Equal(t, labels, r.bgpPeers[1].LookupLabels(tc.fam, tc.stored))
			require.Equal(t, tc.fam == labeledFamily, labels != pool.LabelsRef{})
		})
	}
}

// TestUnreadableTextEventIsReported is the same for the routes of a text event.
//
// VALIDATES: nothing is stored, and the doctor says that an UPDATE was dropped.
// PREVENTS: a route that is missing with no word of it.
//
// MUTATION: in insertPoolNLRIs, remove the call of noteReceivedDrop.
func TestUnreadableTextEventIsReported(t *testing.T) {
	r := newTestRIBManager(t)
	received := storage.NewPeerRIB("192.0.2.12")
	twice := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 1, 1, 0}
	require.False(t, r.insertPoolNLRIs(received, family.IPv4Unicast, []byte{8, 10}, twice, false, 1, 0, 0, false, nil))
	require.Zero(t, received.Len())
	dropped := r.receivedDropDoctorCheck()
	require.Len(t, dropped, 1)
	require.Contains(t, dropped[0].Message, "its path attributes could not be read")
}
