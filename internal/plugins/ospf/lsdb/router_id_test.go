// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- a change of the Router ID.
// Related: router_id.go -- RetireRouterID and the order of its flush

package lsdb

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// TestRetireRouterIDFlushesTheTopologyLast gives an area border router with a virtual link its
// Router-LSA, an Intra-Area-Prefix-LSA and several other LSAs in both areas, because an order read
// from an unordered map can be the right one by chance.
//
// The database works on the encoded bytes of an LSA, so the OSPFv3 LS type 0x2009 travels here in
// the OSPFv2 encoding: its two octets are Options 0x20 and LS type 9 there.
//
// VALIDATES: the Router-LSAs leave after every other LSA, and the one of the backbone, which
// crosses the virtual link, before the one of the transit area. The Intra-Area-Prefix-LSA of the
// transit area, which holds the address of this end of the link, leaves after the backbone too.
// PREVENTS: a neighbor that drops the virtual link while flushed LSAs still have to cross it.
func TestRetireRouterIDFlushesTheTopologyLast(t *testing.T) {
	now := time.Unix(1000, 0)
	db := New(func() time.Time { return now })
	self := rid("1.1.1.1")
	db.SetSelfRouterID(self)
	backbone, transit := area("0.0.0.0"), area("0.0.0.1")
	neighbors := []NeighborInfo{{RouterID: rid("2.2.2.2"), Address: netip.MustParseAddr("192.0.2.2"), State: NeighborStateFull, OpaqueCapable: true}}
	db.SetTopology(func() []InterfaceInfo {
		return []InterfaceInfo{
			{Name: "vlink", AreaID: backbone, AreaType: types.AreaTypeNormal, NetworkType: types.NetworkVirtual, Neighbors: neighbors},
			{Name: "eth0", AreaID: transit, AreaType: types.AreaTypeNormal, NetworkType: types.NetworkPointToPoint, Neighbors: neighbors},
		}
	})
	const others = 6
	body := []byte{0, 1, 0, 4, 1, 2, 3, 4}
	router := routerLSA(t, self, types.InitialSequenceNumber, 10).Header.Key()
	prefix := types.LSAKey{Type: 0x2009, AdvertisingRouter: self}
	encoded := types.LSAKey{Type: types.LSTypeOpaqueLink, AdvertisingRouter: self}
	for _, in := range []types.AreaID{backbone, transit} {
		_, ok := db.OriginateSelf(in, router, nil, func(seq types.LSSequenceNumber, _ bool) packet.LSA {
			return routerLSA(t, self, seq, 10)
		})
		require.True(t, ok)
		_, ok = db.OriginateSelf(in, prefix, body, func(seq types.LSSequenceNumber, purge bool) packet.LSA {
			lsa := encodeDecodeLSA(t, opaqueEncoder(encoded, 0x20, body)(seq, purge))
			lsa.Header.Type = prefix.Type
			return packet.LSA{Header: lsa.Header, RawBytes: lsa.RawBytes}
		})
		require.True(t, ok)
		for id := range byte(others) {
			key := types.LSAKey{Type: types.LSTypeOpaqueArea, LinkStateID: types.LinkStateID{250, 0, 0, id}, AdvertisingRouter: self}
			_, ok = db.OriginateSelf(in, key, body, opaqueEncoder(key, 0, body))
			require.True(t, ok)
		}
	}

	type sent struct {
		link string
		typ  types.LSType
	}
	var left []sent
	db.SetTx(func(iface string, _ netip.Addr, payload []byte) error {
		p, err := packet.DecodePacket(payload)
		require.NoError(t, err)
		require.NotNil(t, p.LSUpdate)
		for _, lsa := range p.LSUpdate.LSAs {
			require.True(t, lsa.Header.Age.IsMaxAge())
			left = append(left, sent{link: iface, typ: lsa.Header.Type})
		}
		return nil
	})

	const total = 2 * (others + 2)
	require.Equal(t, total, db.RetireRouterID(self))

	require.Len(t, left, total)
	first, last := left[:total-3], left[total-3:]
	assert.Contains(t, first, sent{"vlink", encoded.Type}, "the prefixes of the backbone wait for no path")
	assert.NotContains(t, first, sent{"eth0", encoded.Type}, "the address of the virtual link left before the backbone")
	for _, lsa := range first {
		assert.False(t, lsa.typ.Topology(), "a Router-LSA left before another LSA")
	}
	assert.Equal(t, sent{"vlink", types.LSTypeRouter}, last[0])
	assert.ElementsMatch(t, []sent{{"eth0", types.LSTypeRouter}, {"eth0", encoded.Type}}, last[1:])
}
