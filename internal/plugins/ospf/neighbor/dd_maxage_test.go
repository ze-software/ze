// Design: docs/architecture/ospf/ospf-6-neighbor-nsm.md -- the Database summary list.
// Related: table.go -- databaseSummaryLocked, queueMaxAgeLocked, dd.go -- handleExStartDDLocked.
//
// VALIDATES: RFC 2328 Sections 10.3 and 14 with RFC 5250 Section 3.2: when an adjacency enters
// Exchange, its Database summary list holds the database of that moment without the MaxAge
// LSAs, and those go on the neighbor's Link state retransmission list.
// PREVENTS: a neighbor asking for an LSA this router is flushing, or never hearing of the flush,
// and a neighbor missing an LSA installed while it was in ExStart.
package neighbor

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// TestMaxAgeLSAsGoOnTheRetransmissionList flushes one Router-LSA, one Type-9 and one Type-10
// LSA, and then takes the neighbor from ExStart to Exchange, with and without the O-bit.
func TestMaxAgeLSAsGoOnTheRetransmissionList(t *testing.T) {
	for _, opaque := range []bool{true, false} {
		name := "neighbor without the O-bit"
		if opaque {
			name = "opaque-capable neighbor"
		}
		t.Run(name, func(t *testing.T) {
			tbl, cfg := testTable(t, types.NetworkPointToPoint)
			db := lsdb.New(func() time.Time { return time.Unix(1, 0) })
			db.SetSelfRouterID(cfg.RouterID)
			db.SetAreaTypes(map[types.AreaID]string{cfg.AreaID: types.AreaTypeNormal})
			router := func(adv types.RouterID, age types.LSAge) types.LSAKey {
				h := rfc5250Header(types.LSTypeRouter, types.LinkStateID(adv), adv)
				h.Age = age
				return rfc5250Install(t, db, cfg.AreaID, packet.LSA{Header: h, Router: &packet.RouterLSA{}})
			}
			flushedOpaque := func(scope types.LSType, id uint32) types.LSAKey {
				key := rfc5250Opaque(t, db, scope, cfg.AreaID, cfg.Name, cfg.RouterID, id)
				ok := false
				if scope == types.LSTypeOpaqueLink {
					// A neighbor in Exchange on the link keeps the flushed LSA in the database.
					db.SetTopology(func() []lsdb.InterfaceInfo {
						return []lsdb.InterfaceInfo{{Name: cfg.Name, AreaID: cfg.AreaID, Neighbors: []lsdb.NeighborInfo{{State: lsdb.NeighborStateExchange}}}}
					})
					_, ok = db.WithdrawLinkSelf(cfg.Name, key)
				} else {
					_, ok = db.WithdrawSelf(cfg.AreaID, key)
				}
				if !ok {
					t.Fatalf("setup: the type-%d LSA was not flushed", scope)
				}
				return key
			}
			live := router(rid(t, "2.2.2.2"), 0)
			flushed := map[types.LSAKey]bool{
				router(rid(t, "3.3.3.3"), types.LSAge(types.MaxAge)): true,
				flushedOpaque(types.LSTypeOpaqueLink, 9):             opaque,
				flushedOpaque(types.LSTypeOpaqueArea, 10):            opaque,
			}
			tbl.SetLSDB(db)
			peer := rid(t, "10.0.0.2")
			if reason := tbl.Hello(hello(cfg, peer, true, time.Unix(1, 0))); reason != "" {
				t.Fatal(reason)
			}
			late := router(rid(t, "4.4.4.4"), 0)

			dd := masterDD(99, packet.DDFlagInit|packet.DDFlagMore|packet.DDFlagMaster)
			if opaque {
				dd.Options |= types.OptionO
			}
			if reason := tbl.HandleDBDesc(cfg.Name, peer, dd); reason != "" {
				t.Fatalf("negotiation refused: %s", reason)
			}
			n, ok := tbl.lookupLocked(cfg.Name, peer)
			if !ok || n.State != stateExchange {
				t.Fatalf("setup: the neighbor is not in Exchange: %+v", n)
			}
			listed := summaryKeys(n.SummaryList)
			if len(listed) != 2 || !listed[live] || !listed[late] {
				t.Errorf("Database summary list %v, want %v and %v, installed during ExStart", listed, live, late)
			}
			for key, want := range flushed {
				if queued := db.RetransmitPending(lsdb.NeighborKey{Interface: cfg.Name, RouterID: peer}, key); queued != want {
					t.Errorf("MaxAge LSA %v on the retransmission list = %v, want %v", key, queued, want)
				}
			}
		})
	}
}

// notedLSDB records the LSAs the neighbor machine reports as sent.
type notedLSDB struct {
	*lsdb.LSDB
	noted []types.LSAKey
}

func (n *notedLSDB) NoteUpdateSent(iface string, area types.AreaID, lsas []packet.LSA) {
	for i := range lsas {
		n.noted = append(n.noted, lsas[i].Header.Key())
	}
	n.LSDB.NoteUpdateSent(iface, area, lsas)
}

// TestLinkStateRequestAnswerIsNoted answers a Link State Request for one LSA of two. The database
// must hear of that LSA alone, because it does not send one that left within MinLSArrival back to
// a neighbor (RFC 2328 Section 13 (8)).
func TestLinkStateRequestAnswerIsNoted(t *testing.T) {
	tbl, cfg := testTable(t, types.NetworkPointToPoint)
	sender := &fakeSender{}
	tbl.SetSender(sender)
	db := &notedLSDB{LSDB: lsdb.New(func() time.Time { return time.Unix(1, 0) })}
	install := func(adv string) types.LSAKey {
		h := rfc5250Header(types.LSTypeRouter, types.LinkStateID(rid(t, adv)), rid(t, adv))
		return rfc5250Install(t, db.LSDB, cfg.AreaID, packet.LSA{Header: h, Router: &packet.RouterLSA{}})
	}
	asked := install("2.2.2.2")
	install("3.3.3.3")
	tbl.SetLSDB(db)
	peer := rid(t, "10.0.0.2")
	if reason := tbl.Hello(hello(cfg, peer, true, time.Unix(1, 0))); reason != "" {
		t.Fatal(reason)
	}
	if reason := tbl.HandleDBDesc(cfg.Name, peer, masterDD(99, packet.DDFlagInit|packet.DDFlagMore|packet.DDFlagMaster)); reason != "" {
		t.Fatalf("negotiation refused: %s", reason)
	}
	if len(db.noted) != 0 {
		t.Fatalf("setup: %v noted before any request", db.noted)
	}
	sender.sent = nil
	if reason := tbl.HandleLSReq(cfg.Name, peer, packet.LSReq{Requests: []packet.LSRequestEntry{packet.LSRequestEntry(asked)}}); reason != "" {
		t.Fatalf("request refused: %s", reason)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("the request gave %d packets, want one LS Update", len(sender.sent))
	}
	if len(db.noted) != 1 || db.noted[0] != asked {
		t.Errorf("noted %v, want %v alone", db.noted, asked)
	}
}
