// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- flooding a received link-scope LSA.
// Related: link_scope.go -- floodLink, and flooding.go -- floodsBack, queueFlood, sendFlood.
//
// VALIDATES: RFC 5340 Section 4.5.2 with RFC 2328 Section 13.3 for a received LSA whose
// flooding scope is the link: an OSPFv3 Link-LSA and an OSPFv2 Type-9 opaque LSA. The
// Designated Router floods it to the other routers of that link, any other router only keeps it
// for retransmission, and no other link sees it.
// PREVENTS: two routers of a LAN that Ze leads missing each other's newer Link-LSAs, which
// RFC 5340 Section 4.8.2 takes their next hops from.
package lsdb

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const (
	linkFloodSender = "2.2.2.2"
	linkFloodOther  = "3.3.3.3"
	linkFloodThird  = "4.4.4.4"
)

// linkFloodTopology is a LAN eth0 with three Full neighbors, and a second LAN eth1 of the same
// area, led by this router, with two of the same neighbors on it.
func linkFloodTopology(v6 bool, network, state, dr, bdr string) func() []InterfaceInfo {
	neighbors := func(third bool) []NeighborInfo {
		out := make([]NeighborInfo, 0, 3)
		for i, id := range []string{linkFloodSender, linkFloodOther, linkFloodThird} {
			if id == linkFloodThird && !third {
				continue
			}
			out = append(out, NeighborInfo{RouterID: rid(id), Address: linkFloodAddr(v6, byte(i+2)), State: NeighborStateFull, OpaqueCapable: true})
		}
		return out
	}
	return func() []InterfaceInfo {
		return []InterfaceInfo{
			{
				Name: "eth0", AreaID: area("0.0.0.0"), AreaType: types.AreaTypeNormal, NetworkType: network, State: state,
				RouterID: rid("1.1.1.1"), DR: rid(dr), BDR: rid(bdr), IsV6: v6, TransmitDelay: 1, Neighbors: neighbors(true),
			},
			{
				Name: "eth1", AreaID: area("0.0.0.0"), AreaType: types.AreaTypeNormal, NetworkType: types.NetworkBroadcast, State: InterfaceStateDR,
				RouterID: rid("1.1.1.1"), DR: rid("1.1.1.1"), IsV6: v6, TransmitDelay: 1, Neighbors: neighbors(false),
			},
		}
	}
}

func linkFloodAddr(v6 bool, host byte) netip.Addr {
	if v6 {
		return netip.AddrFrom16([16]byte{0xfe, 0x80, 15: host})
	}
	return netip.AddrFrom4([4]byte{10, 0, 0, host})
}

// linkFloodEncoder stands for the address-family encoder: it marks an LS Update with the
// number of LSAs in it and an LS Ack with 0, so one recorder serves both families.
type linkFloodEncoder struct{}

func (linkFloodEncoder) EncodeLSUpdate(_ types.RouterID, _ types.AreaID, u packet.LSUpdate) []byte {
	return []byte{byte(len(u.LSAs))}
}

func (linkFloodEncoder) EncodeLSAck(types.RouterID, types.AreaID, packet.LSAck) []byte {
	return []byte{0}
}

// linkFloodLSA is a link-scope LSA the sender originated.
func linkFloodLSA(t *testing.T, v6 bool) packet.LSA {
	t.Helper()
	if v6 {
		return linkLSAForTest(t, rid(linkFloodSender), 10, linkFloodAddr(true, 2), types.InitialSequenceNumber)
	}
	return opaqueLSA(t, types.LSTypeOpaqueLink, 1, 0x30, rid(linkFloodSender), types.InitialSequenceNumber, []byte{1, 2, 3, 4})
}

// receiveLinkFlood delivers lsa from the neighbor from on iface.
func receiveLinkFlood(t *testing.T, db *LSDB, v6 bool, iface, from string, lsa packet.LSA) {
	t.Helper()
	if reason := db.ReceiveUpdate(ReceiveInput{
		Interface: iface, AreaID: area("0.0.0.0"), RouterID: rid(from), Src: linkFloodAddr(v6, rid(from)[0]),
		Update: packet.LSUpdate{LSAs: []packet.LSA{lsa}},
	}); reason != "" {
		t.Fatalf("ReceiveUpdate on %s: %s", iface, reason)
	}
}

// floodRole is one role of this router on the interface it receives an LSA on.
type floodRole struct {
	name           string
	network, state string
	dr, bdr        string
	from           string
	sends          []netip.Addr // the destinations of the copies it floods back there
	acked          bool         // a delayed acknowledgment is owed to the sender
}

// floodRoles lists the roles, and what RFC 2328 Section 13.3 and Table 19 require in each. all
// is the AllSPFRouters group of the family.
func floodRoles(v6 bool, all netip.Addr) []floodRole {
	const self = "1.1.1.1"
	each := []netip.Addr{linkFloodAddr(v6, 2), linkFloodAddr(v6, 3), linkFloodAddr(v6, 4)}
	return []floodRole{
		{
			name: "Designated Router", network: types.NetworkBroadcast, state: InterfaceStateDR,
			dr: self, bdr: linkFloodThird, from: linkFloodSender, sends: []netip.Addr{all},
		},
		{
			name: "Designated Router, from the Backup", network: types.NetworkBroadcast, state: InterfaceStateDR,
			dr: self, bdr: linkFloodThird, from: linkFloodThird, acked: true,
		},
		{
			name: "Backup", network: types.NetworkBroadcast, state: InterfaceStateBackup,
			dr: linkFloodThird, bdr: self, from: linkFloodSender,
		},
		{
			name: "neither, from the Designated Router", network: types.NetworkBroadcast, state: "dr-other",
			dr: linkFloodThird, bdr: linkFloodOther, from: linkFloodThird, acked: true,
		},
		// The copy to the sender is the acknowledgment of Table 19.
		{
			name: "NBMA Designated Router", network: types.NetworkNBMA, state: InterfaceStateDR,
			dr: self, bdr: linkFloodThird, from: linkFloodSender, sends: each,
		},
		{
			name: "NBMA Designated Router, from the Backup", network: types.NetworkNBMA, state: InterfaceStateDR,
			dr: self, bdr: linkFloodThird, from: linkFloodThird, acked: true,
		},
		{
			name: "NBMA Backup", network: types.NetworkNBMA, state: InterfaceStateBackup,
			dr: linkFloodThird, bdr: self, from: linkFloodSender,
		},
		{
			name: "NBMA neither, from the Designated Router", network: types.NetworkNBMA, state: "dr-other",
			dr: linkFloodThird, bdr: linkFloodOther, from: linkFloodThird, acked: true,
		},
		{
			name: "Point-to-MultiPoint", network: types.NetworkPointToMultipoint, state: "point-to-point",
			dr: "0.0.0.0", bdr: "0.0.0.0", from: linkFloodSender, sends: each,
		},
	}
}

// TestReceivedLinkScopeLSAIsFloodedOnItsLink delivers one link-scope LSA on eth0 in each role
// this router can have there.
func TestReceivedLinkScopeLSAIsFloodedOnItsLink(t *testing.T) {
	for _, fam := range []struct {
		name string
		v6   bool
		all  netip.Addr // AllSPFRouters
	}{
		{name: "OSPFv3 Link-LSA", v6: true, all: allSPFRoutersV6},
		{name: "OSPFv2 Type-9", all: transport.AllSPFRouters},
	} {
		for _, tc := range floodRoles(fam.v6, fam.all) {
			t.Run(fam.name+", "+tc.name, func(t *testing.T) {
				clock := &fakeClock{now: time.Unix(0, 0)}
				db := newTestDB(clock)
				db.SetPacketEncoder(linkFloodEncoder{})
				tx := &rawTxRecorder{}
				db.SetTx(tx.Send)
				db.SetTopology(linkFloodTopology(fam.v6, tc.network, tc.state, tc.dr, tc.bdr))
				lsa := linkFloodLSA(t, fam.v6)
				key := lsa.Header.Key()

				receiveLinkFlood(t, db, fam.v6, "eth0", tc.from, lsa)

				var got []netip.Addr
				for _, s := range tx.sends {
					if s.iface != "eth0" || s.raw[0] != 1 {
						t.Fatalf("sent %v to %s on %s, want only LS Updates of one LSA on eth0", s.raw, s.dst, s.iface)
					}
					got = append(got, s.dst)
				}
				if len(got) != len(tc.sends) {
					t.Fatalf("flooded to %v, want %v", got, tc.sends)
				}
				for i, dst := range tc.sends {
					if got[i] != dst {
						t.Fatalf("flooded to %v, want %v", got, tc.sends)
					}
				}
				for _, id := range []string{linkFloodSender, linkFloodOther, linkFloodThird} {
					want := id != tc.from
					if pending := db.RetransmitPending(NeighborKey{Interface: "eth0", RouterID: rid(id)}, key); pending != want {
						t.Errorf("on the retransmission list of %s = %v, want %v", id, pending, want)
					}
					if db.RetransmitPending(NeighborKey{Interface: "eth1", RouterID: rid(id)}, key) {
						t.Errorf("a link-scope LSA of eth0 is on the retransmission list of %s on eth1", id)
					}
				}
				if acked := db.FlushDelayedAcks("eth0") == 1; acked != tc.acked {
					t.Errorf("delayed acknowledgment = %v, want %v", acked, tc.acked)
				}
			})
		}
	}
}

// TestLinkScopeRetransmitListsAreKeptPerLink delivers two LSAs of one neighbor with the same key on two
// links, as its Grace-LSAs have. The one received second must leave the first link's
// retransmission lists alone.
func TestLinkScopeRetransmitListsAreKeptPerLink(t *testing.T) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	db := newTestDB(clock)
	db.SetPacketEncoder(linkFloodEncoder{})
	db.SetTx((&rawTxRecorder{}).Send)
	db.SetTopology(linkFloodTopology(false, types.NetworkBroadcast, InterfaceStateDR, "1.1.1.1", linkFloodThird))
	lsa := linkFloodLSA(t, false)

	receiveLinkFlood(t, db, false, "eth0", linkFloodSender, lsa)
	receiveLinkFlood(t, db, false, "eth1", linkFloodSender, lsa)
	for _, iface := range []string{"eth0", "eth1"} {
		if !db.RetransmitPending(NeighborKey{Interface: iface, RouterID: rid(linkFloodOther)}, lsa.Header.Key()) {
			t.Errorf("the LSA of %s is not on the retransmission list of %s", iface, linkFloodOther)
		}
	}
}
