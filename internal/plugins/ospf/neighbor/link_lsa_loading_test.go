// Design: docs/architecture/ospf/ospf-6-neighbor-nsm.md -- the end of Loading.
// Related: lsreq.go -- handleLSUpdate, and ../lsdb/link_scope.go -- handleSelfLinkReceived.
//
// VALIDATES: RFC 2328 Section 10.9 with RFC 5340 Section 4.9: the Link-LSA of another interface of
// this router, listed by a neighbor both interfaces have, satisfies the Link State Request for it.
// PREVENTS: an adjacency that stays in Loading for ever when two interfaces attach to one link.
package neighbor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

// encodeLinkLSA returns the encoder of the Link-LSA key, as the OSPFv3 engine gives the database.
func encodeLinkLSA(t *testing.T, key types.LSAKey) lsdb.SelfLSAEncoder {
	t.Helper()
	return func(seq types.LSSequenceNumber, _ bool) packet.LSA {
		lsa := ospfv3packet.LSA{
			Header: ospfv3packet.LSAHeader{
				Type:              ospfv3types.LSTypeLink,
				LinkStateID:       ospfv3types.LinkStateID(key.LinkStateID),
				AdvertisingRouter: ospfv3types.RouterID(key.AdvertisingRouter),
				Sequence:          ospfv3types.LSSequenceNumber(int32(uint32(seq))),
			},
			Link: &ospfv3packet.LinkLSA{RtrPriority: 1, LinkLocalAddr: netip.MustParseAddr("fe80::b").As16()},
		}
		raw := make([]byte, lsa.EncodedLen())
		lsa.WriteTo(raw, 0)
		decoded, err := ospfv3packet.DecodeLSA(raw)
		if err != nil {
			t.Fatalf("DecodeLSA(Link-LSA): %v", err)
		}
		return packet.LSA{
			Header: packet.LSAHeader{
				Type: key.Type, LinkStateID: key.LinkStateID, AdvertisingRouter: key.AdvertisingRouter,
				Sequence: seq, Checksum: decoded.Header.Checksum, Length: decoded.Header.Length,
			},
			Body: raw[types.LSAHeaderLen:], RawBytes: raw,
		}
	}
}

// TestLoadingEndsWithTheLinkLSAOfAnotherInterface has eth0 and eth1 of this router on one link. A
// neighbor holds the Link-LSA of eth1 and lists it to eth0, which asks for it. Method: the answer
// goes through the database and then the neighbor machine, as the engine does.
func TestLoadingEndsWithTheLinkLSAOfAnotherInterface(t *testing.T) {
	tbl, cfg := testTable(t, types.NetworkPointToPoint)
	tbl.SetSender(&fakeSender{})
	peer := rid(t, "10.0.0.2")
	src := netip.AddrFrom4([4]byte(peer))
	db := lsdb.New(func() time.Time { return time.Unix(1, 0) })
	db.SetSelfRouterID(cfg.RouterID)
	db.SetTopology(func() []lsdb.InterfaceInfo {
		return []lsdb.InterfaceInfo{{
			Name: cfg.Name, AreaID: cfg.AreaID, NetworkType: cfg.NetworkType, RouterID: cfg.RouterID, IsV6: true,
			Neighbors: []lsdb.NeighborInfo{{RouterID: peer, Address: src, State: lsdb.NeighborStateLoading}},
		}}
	})
	key := types.LSAKey{Type: types.LSTypeLink, LinkStateID: types.LinkStateID{0, 0, 0, 11}, AdvertisingRouter: cfg.RouterID}
	if _, ok := db.OriginateLinkSelf("eth1", cfg.AreaID, key, nil, encodeLinkLSA(t, key)); !ok {
		t.Fatal("setup: eth1 did not originate its Link-LSA")
	}
	lsa, ok := db.LookupLinkLSA("eth1", key)
	if !ok {
		t.Fatal("setup: eth1 does not hold its Link-LSA")
	}

	tbl.SetLSDB(db)
	if reason := tbl.Hello(hello(cfg, peer, true, time.Unix(1, 0))); reason != "" {
		t.Fatal(reason)
	}
	if reason := tbl.HandleDBDesc(cfg.Name, peer, masterDD(99, packet.DDFlagInit|packet.DDFlagMore|packet.DDFlagMaster)); reason != "" {
		t.Fatalf("negotiation refused: %s", reason)
	}
	last := masterDD(100, packet.DDFlagMaster)
	last.Headers = []packet.LSAHeader{lsa.Header}
	if reason := tbl.HandleDBDesc(cfg.Name, peer, last); reason != "" {
		t.Fatalf("last Database Description refused: %s", reason)
	}
	n, ok := tbl.lookupLocked(cfg.Name, peer)
	if !ok || n.State != stateLoading || len(n.RequestList) != 1 {
		t.Fatalf("setup: the neighbor is not in Loading with one request: %+v", n)
	}

	update := packet.LSUpdate{LSAs: []packet.LSA{lsa}}
	if reason := db.ReceiveUpdate(lsdb.ReceiveInput{Interface: cfg.Name, AreaID: cfg.AreaID, RouterID: peer, Src: src, Update: update}); reason != "" {
		t.Fatalf("the database refused the answer: %s", reason)
	}
	if reason := tbl.HandleLSUpdate(cfg.Name, peer, update); reason != "" {
		t.Fatalf("the neighbor machine refused the answer: %s", reason)
	}
	n, ok = tbl.lookupLocked(cfg.Name, peer)
	if !ok {
		t.Fatal("the table lost the neighbor")
	}
	if n.State != stateFull {
		t.Errorf("the neighbor is in %v with the request list %v, want Full", n.State, n.RequestList)
	}
}
