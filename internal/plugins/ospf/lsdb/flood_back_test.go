// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- receiving, flushing and reclaiming an LSA.
// Related: flooding.go -- ReceiveUpdate and floodInterface, aging.go -- Tick.
// Related: link_scope.go and origination.go -- the RFC 2328 Section 13.4 special action.
//
// VALIDATES: RFC 2328 Sections 13, 13.3, 13.4 and 14 in area scope and in link scope: this
// router's own LSA back from a neighbor is an acknowledgment, an LSA it does not flood back
// stays on the retransmission lists, a flushed LSA leaves the database, and an LSA from before
// a restart is replaced or flushed.
// PREVENTS: a neighbor that retransmits one LSA for ever, a MaxAge LSA that stays in the
// database, and an adjacency that never leaves Loading.
package lsdb

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	ospfv3packet "github.com/ze-software/ze/internal/plugins/ospf/v3/packet"
	ospfv3types "github.com/ze-software/ze/internal/plugins/ospf/v3/types"
)

const floodBackSelf = "1.1.1.1"

// floodBackScope is one kind of LSA the tests of this file deliver.
type floodBackScope struct {
	name string
	v6   bool
	link bool
	lsa  func(t *testing.T, adv string, seq types.LSSequenceNumber) packet.LSA
}

var floodBackScopes = []floodBackScope{
	{name: "OSPFv2 Router-LSA", lsa: func(t *testing.T, adv string, seq types.LSSequenceNumber) packet.LSA {
		return routerLSA(t, rid(adv), seq, 10)
	}},
	{name: "OSPFv3 Router-LSA", v6: true, lsa: routerLSAv6},
	{name: "OSPFv2 Type-9", link: true, lsa: func(t *testing.T, adv string, seq types.LSSequenceNumber) packet.LSA {
		return opaqueLSA(t, types.LSTypeOpaqueLink, 1, 0x30, rid(adv), seq, []byte{1, 2, 3, 4})
	}},
	{name: "OSPFv3 Link-LSA", v6: true, link: true, lsa: func(t *testing.T, adv string, seq types.LSSequenceNumber) packet.LSA {
		return linkLSAForTest(t, rid(adv), 10, linkFloodAddr(true, 9), seq)
	}},
}

// routerLSAv6 is an OSPFv3 Router-LSA as the OSPFv3 codec hands it to the database.
func routerLSAv6(t *testing.T, adv string, seq types.LSSequenceNumber) packet.LSA {
	t.Helper()
	lsa := ospfv3packet.LSA{
		Header: ospfv3packet.LSAHeader{
			Type:              ospfv3types.LSTypeRouter,
			AdvertisingRouter: ospfv3types.RouterID(rid(adv)),
			Sequence:          ospfv3types.LSSequenceNumber(int32(uint32(seq))),
		},
		Router: &ospfv3packet.RouterLSA{},
	}
	raw := make([]byte, lsa.EncodedLen())
	lsa.WriteTo(raw, 0)
	decoded, err := ospfv3packet.DecodeLSA(raw)
	if err != nil {
		t.Fatalf("DecodeLSA(OSPFv3 Router-LSA): %v", err)
	}
	return packet.LSA{
		Header: packet.LSAHeader{
			Type: types.LSType(decoded.Header.Type), AdvertisingRouter: rid(adv), Sequence: seq,
			Checksum: decoded.Header.Checksum, Length: decoded.Header.Length,
		},
		Body: raw[types.LSAHeaderLen:], RawBytes: raw,
	}
}

func (s floodBackScope) lookup(db *LSDB, key types.LSAKey) (packet.LSA, bool) {
	if s.link {
		return db.LookupLinkLSA("eth0", key)
	}
	return db.LookupLSA(area("0.0.0.0"), key)
}

// own puts lsa in the database of eth0 as one this router originated, and floods it.
func (s floodBackScope) own(t *testing.T, db *LSDB, lsa packet.LSA) {
	t.Helper()
	a, key := area("0.0.0.0"), lsa.Header.Key()
	if s.link {
		res, ok := db.installLink("eth0", a, lsa, true, false)
		if !ok {
			t.Fatal("setup: the link store refused this router's LSA")
		}
		db.floodLink("eth0", types.RouterID{}, a, res.Entry)
		return
	}
	if _, ok := db.install(a, lsa, true, false); !ok {
		t.Fatal("setup: the area store refused this router's LSA")
	}
	db.floodExcept("", types.RouterID{}, a, key)
}

func floodBackDB(topology func() []InterfaceInfo) (*LSDB, *rawTxRecorder, *fakeClock) {
	clock := &fakeClock{now: time.Unix(0, 0)}
	db := newTestDB(clock)
	db.SetPacketEncoder(linkFloodEncoder{})
	tx := &rawTxRecorder{}
	db.SetTx(tx.Send)
	db.SetTopology(topology)
	return db, tx, clock
}

// sentOnEth0 splits the destinations of the packets sent on eth0 into LS Updates and LS Acks.
func sentOnEth0(tx *rawTxRecorder) (updates, acks []netip.Addr) {
	for _, s := range tx.sends {
		if s.iface != "eth0" {
			continue
		}
		if s.raw[0] == 0 {
			acks = append(acks, s.dst)
			continue
		}
		updates = append(updates, s.dst)
	}
	return updates, acks
}

// withStates is the eth0 of topology alone, with one neighbor per state: the sender first.
func withStates(topology func() []InterfaceInfo, states ...string) func() []InterfaceInfo {
	return func() []InterfaceInfo {
		ifs := topology()[:1]
		ifs[0].Neighbors = ifs[0].Neighbors[:len(states)]
		for i, state := range states {
			ifs[0].Neighbors[i].State = state
		}
		return ifs
	}
}

func atMaxAge(t *testing.T, lsa packet.LSA) packet.LSA {
	t.Helper()
	out, ok := restampLSA(lsa, types.LSAge(types.MaxAge), lsa.Header.Sequence)
	if !ok {
		t.Fatal("setup: the LSA has no encoded bytes")
	}
	out.Body = out.RawBytes[types.LSAHeaderLen:]
	return out
}

// TestOwnLSABackIsAnAcknowledgment has the Designated Router return this router's own LSA.
//
// RFC 2328 Section 13 (7) (a): the returned copy takes the LSA off the list of the Designated
// Router, and Table 19 sends no acknowledgment for it. The next copy is a duplicate that is on
// no list, which Table 19 acknowledges directly. Step (8): an older instance is answered with
// the database copy, once MinLSArrival has passed since the refresh flooded that copy.
func TestOwnLSABackIsAnAcknowledgment(t *testing.T) {
	for _, scope := range floodBackScopes {
		t.Run(scope.name, func(t *testing.T) {
			db, tx, clock := floodBackDB(linkFloodTopology(scope.v6, types.NetworkBroadcast, "dr-other", linkFloodThird, linkFloodOther))
			lsa := scope.lsa(t, floodBackSelf, types.InitialSequenceNumber)
			key := lsa.Header.Key()
			scope.own(t, db, lsa)
			dr := NeighborKey{Interface: "eth0", RouterID: rid(linkFloodThird)}
			backup := NeighborKey{Interface: "eth0", RouterID: rid(linkFloodOther)}
			if !db.RetransmitPending(dr, key) {
				t.Fatal("setup: the LSA is not on the retransmission list of the Designated Router")
			}

			tx.sends = nil
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodThird, lsa)
			if db.RetransmitPending(dr, key) {
				t.Error("the returned LSA is still on the retransmission list of the Designated Router")
			}
			if !db.RetransmitPending(backup, key) {
				t.Error("the returned LSA left the retransmission list of the Backup, which sent nothing")
			}
			if n := db.FlushDelayedAcks("eth0"); n != 0 || len(tx.sends) != 0 {
				t.Errorf("%d delayed acknowledgments and packets %+v for an implied acknowledgment, want none", n, tx.sends)
			}

			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodThird, lsa)
			updates, acks := sentOnEth0(tx)
			if len(updates) != 0 || len(acks) != 1 || acks[0] != linkFloodAddr(scope.v6, 4) {
				t.Errorf("a duplicate on no list gave updates to %v and acknowledgments to %v, want one acknowledgment to its sender", updates, acks)
			}

			clock.Add(time.Duration(types.LSRefreshTime) * time.Second)
			if n := db.RefreshSelf(clock.Now()); n != 1 {
				t.Fatalf("setup: refreshed %d LSAs, want 1", n)
			}
			clock.Add(time.Second)
			tx.sends = nil
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodThird, lsa)
			updates, acks = sentOnEth0(tx)
			if len(acks) != 0 || len(updates) != 1 || updates[0] != linkFloodAddr(scope.v6, 4) {
				t.Errorf("an older instance gave updates to %v and acknowledgments to %v, want the database copy to its sender", updates, acks)
			}
		})
	}
}

// TestDatabaseCopyIsSentBackOncePerMinLSArrival has a neighbor send an older instance of an LSA
// again and again. RFC 2328 Section 13 (8) sends the database copy back only when it has not
// left in a Link State Update within MinLSArrival: as such an answer, in a flood, or in an
// answer to a Link State Request, which the neighbor machine sends and notes.
func TestDatabaseCopyIsSentBackOncePerMinLSArrival(t *testing.T) {
	for _, scope := range floodBackScopes {
		t.Run(scope.name, func(t *testing.T) {
			db, tx, clock := floodBackDB(linkFloodTopology(scope.v6, types.NetworkBroadcast, "dr-other", linkFloodThird, linkFloodOther))
			older := scope.lsa(t, "9.9.9.9", types.InitialSequenceNumber)
			held := scope.lsa(t, "9.9.9.9", types.InitialSequenceNumber.Next())
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, held)
			answered := func(step string, want bool) {
				t.Helper()
				tx.sends = nil
				receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodThird, older)
				updates, acks := sentOnEth0(tx)
				if len(acks) != 0 {
					t.Errorf("%s: acknowledgments to %v for an older instance, want none", step, acks)
				}
				if got := len(updates) == 1; got != want {
					t.Errorf("%s: updates to %v, want the database copy sent back = %v", step, updates, want)
				}
			}

			clock.Add(2 * time.Second)
			answered("2 s after the LSA came in", true)
			answered("at once after that answer", false)
			clock.Add(time.Second - time.Millisecond)
			answered("1 ms before MinLSArrival has passed", false)
			clock.Add(time.Millisecond)
			answered("when MinLSArrival has passed", true)

			clock.Add(2 * time.Second)
			db.NoteUpdateSent("eth0", area("0.0.0.0"), []packet.LSA{older})
			answered("after a note for an instance the database does not hold", true)
			clock.Add(2 * time.Second)
			db.NoteUpdateSent("eth0", area("0.0.0.0"), []packet.LSA{held})
			answered("at once after an answer to a Link State Request", false)
		})
	}
}

// TestReceivedAreaLSAOnItsInterface delivers an area-scope LSA on eth0 in each role of
// floodRoles: what goes back out of eth0, the lists there, and the acknowledgment.
func TestReceivedAreaLSAOnItsInterface(t *testing.T) {
	for _, tc := range floodRoles(false, transport.AllSPFRouters) {
		t.Run(tc.name, func(t *testing.T) {
			db, tx, _ := floodBackDB(linkFloodTopology(false, tc.network, tc.state, tc.dr, tc.bdr))
			lsa := routerLSA(t, rid("9.9.9.9"), types.InitialSequenceNumber, 10)
			receiveLinkFlood(t, db, false, "eth0", tc.from, lsa)

			updates, acks := sentOnEth0(tx)
			if len(acks) != 0 {
				t.Errorf("direct acknowledgments to %v, want none", acks)
			}
			if len(updates) != len(tc.sends) {
				t.Fatalf("flooded back to %v, want %v", updates, tc.sends)
			}
			for i, dst := range tc.sends {
				if updates[i] != dst {
					t.Fatalf("flooded back to %v, want %v", updates, tc.sends)
				}
			}
			for _, id := range []string{linkFloodSender, linkFloodOther, linkFloodThird} {
				want := id != tc.from
				if pending := db.RetransmitPending(NeighborKey{Interface: "eth0", RouterID: rid(id)}, lsa.Header.Key()); pending != want {
					t.Errorf("on the retransmission list of %s = %v, want %v", id, pending, want)
				}
			}
			if acked := db.FlushDelayedAcks("eth0") == 1; acked != tc.acked {
				t.Errorf("delayed acknowledgment = %v, want %v", acked, tc.acked)
			}
		})
	}
}

// TestFlushedLSALeavesTheDatabase receives an LSA and then its MaxAge instance. RFC 2328
// Section 14 keeps the second while a list holds it or a neighbor is in Exchange or Loading.
func TestFlushedLSALeavesTheDatabase(t *testing.T) {
	for _, scope := range floodBackScopes {
		base := linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird)
		flush := func(t *testing.T, db *LSDB, clock *fakeClock) packet.LSAHeader {
			t.Helper()
			lsa := scope.lsa(t, linkFloodSender, types.InitialSequenceNumber)
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
			clock.Add(2 * time.Second)
			flushed := atMaxAge(t, lsa)
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, flushed)
			held, ok := scope.lookup(db, lsa.Header.Key())
			if !ok || !held.Header.Age.IsMaxAge() {
				t.Fatalf("setup: the database holds %+v (%v), want the MaxAge instance", held.Header, ok)
			}
			return flushed.Header
		}
		holds := func(db *LSDB, h packet.LSAHeader) bool {
			_, ok := scope.lookup(db, h.Key())
			return ok
		}

		t.Run(scope.name+", the last acknowledgment", func(t *testing.T) {
			db, _, clock := floodBackDB(withStates(base, NeighborStateFull, NeighborStateFull, NeighborStateFull))
			h := flush(t, db, clock)
			ack := func(id string) {
				db.ReceiveAck(AckInput{Interface: "eth0", AreaID: area("0.0.0.0"), RouterID: rid(id), Ack: packet.LSAck{Headers: []packet.LSAHeader{h}}})
			}
			ack(linkFloodOther)
			if db.Tick(clock.Now()); !holds(db, h) {
				t.Fatal("removed while it is on the retransmission list of the third neighbor")
			}
			if ack(linkFloodThird); holds(db, h) {
				t.Fatal("still in the database after the last acknowledgment")
			}
		})
		t.Run(scope.name+", nobody to acknowledge it", func(t *testing.T) {
			db, _, clock := floodBackDB(withStates(base, NeighborStateFull))
			h := flush(t, db, clock)
			if db.Tick(clock.Now()); holds(db, h) {
				t.Fatal("still in the database, on no retransmission list")
			}
		})
		for _, state := range []string{NeighborStateExchange, NeighborStateLoading} {
			t.Run(scope.name+", a neighbor in "+state, func(t *testing.T) {
				db, _, clock := floodBackDB(withStates(base, NeighborStateFull, state))
				h := flush(t, db, clock)
				db.ReceiveAck(AckInput{Interface: "eth0", AreaID: area("0.0.0.0"), RouterID: rid(linkFloodOther), Ack: packet.LSAck{Headers: []packet.LSAHeader{h}}})
				if db.Tick(clock.Now()); !holds(db, h) {
					t.Fatalf("removed while a neighbor is in %s", state)
				}
				db.SetTopology(withStates(base, NeighborStateFull, NeighborStateFull))
				if db.Tick(clock.Now()); holds(db, h) {
					t.Fatalf("still in the database after the neighbor left %s", state)
				}
			})
		}
	}
}

// TestFlushedLinkLSAIsJudgedOnItsLink flushes a Type-9 LSA on eth0 while the LSA of eth1 with
// the same key still waits for an acknowledgment there (RFC 5250 Section 3.1).
func TestFlushedLinkLSAIsJudgedOnItsLink(t *testing.T) {
	db, _, clock := floodBackDB(linkFloodTopology(false, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird))
	lsa := linkFloodLSA(t, false)
	key := lsa.Header.Key()
	receiveLinkFlood(t, db, false, "eth1", linkFloodSender, lsa)
	receiveLinkFlood(t, db, false, "eth0", linkFloodSender, lsa)
	clock.Add(2 * time.Second)
	flushed := atMaxAge(t, lsa)
	receiveLinkFlood(t, db, false, "eth0", linkFloodSender, flushed)
	for _, id := range []string{linkFloodOther, linkFloodThird} {
		db.ReceiveAck(AckInput{Interface: "eth0", AreaID: area("0.0.0.0"), RouterID: rid(id), Ack: packet.LSAck{Headers: []packet.LSAHeader{flushed.Header}}})
	}
	if !db.RetransmitPending(NeighborKey{Interface: "eth1", RouterID: rid(linkFloodOther)}, key) {
		t.Fatal("setup: the LSA of eth1 is on no retransmission list")
	}
	if _, ok := db.LookupLink("eth0", key); ok {
		t.Error("the LSA flushed on eth0 is kept for a retransmission list of eth1")
	}
	if _, ok := db.LookupLink("eth1", key); !ok {
		t.Error("the LSA of eth1 was removed with the one of eth0")
	}
}

// TestLateFlushIsAcknowledgedAndDropped delivers a MaxAge LSA the database does not hold, of
// another router and of this one. RFC 2328 Section 13 (4) acknowledges it directly and discards
// it, unless a neighbor is in Exchange or Loading.
func TestLateFlushIsAcknowledgedAndDropped(t *testing.T) {
	for _, scope := range floodBackScopes {
		base := linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird)
		for _, adv := range []string{"9.9.9.9", floodBackSelf} {
			t.Run(scope.name+" of "+adv, func(t *testing.T) {
				db, tx, _ := floodBackDB(withStates(base, NeighborStateFull, NeighborStateFull))
				lsa := atMaxAge(t, scope.lsa(t, adv, types.InitialSequenceNumber))
				receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
				updates, acks := sentOnEth0(tx)
				if len(updates) != 0 || len(acks) != 1 || acks[0] != linkFloodAddr(scope.v6, 2) {
					t.Errorf("updates to %v and acknowledgments to %v, want one acknowledgment to the sender", updates, acks)
				}
				if _, ok := scope.lookup(db, lsa.Header.Key()); ok {
					t.Error("the discarded LSA is in the database")
				}

				db, tx, _ = floodBackDB(withStates(base, NeighborStateFull, NeighborStateLoading))
				receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
				if _, ok := scope.lookup(db, lsa.Header.Key()); !ok {
					t.Error("the LSA was discarded while a neighbor is in Loading")
				}
				if updates, _ := sentOnEth0(tx); len(updates) != 1 {
					t.Errorf("flooded to %v, want one multicast", updates)
				}
			})
		}
	}
}

// TestRestartedRouterReplacesItsOldLSAs delivers this router's LSA from before a restart, five
// sequence numbers past the one it holds, or with none held. The sender is in Loading and asked
// for nothing else, so the database must end with an instance at least as new as that one.
//
// RFC 2328 Section 13.4: "In most cases, the router must then advance the LSA's LS sequence
// number one past the received LS sequence number, and originate a new instance of the LSA."
func TestRestartedRouterReplacesItsOldLSAs(t *testing.T) {
	old := types.InitialSequenceNumber
	for range 5 {
		old = old.Next()
	}
	for _, scope := range floodBackScopes {
		base := linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird)
		for _, held := range []bool{true, false} {
			name := scope.name + ", none held"
			if held {
				name = scope.name + ", still originated"
			}
			t.Run(name, func(t *testing.T) {
				db, tx, _ := floodBackDB(withStates(base, NeighborStateLoading))
				if held {
					scope.own(t, db, scope.lsa(t, floodBackSelf, types.InitialSequenceNumber))
				}
				tx.sends = nil
				lsa := scope.lsa(t, floodBackSelf, old)
				receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)

				got, ok := scope.lookup(db, lsa.Header.Key())
				if !ok {
					t.Fatal("the database holds no instance, so the sender's request list never empties")
				}
				if !packet.VerifyLSAChecksum(got.RawBytes) {
					t.Error("the database copy has a wrong LS checksum")
				}
				want := old
				if held {
					want = old.Next()
				}
				if got.Header.Sequence != want || got.Header.Age.IsMaxAge() == held {
					t.Errorf("database copy: sequence %v, age %v; want sequence %v, MaxAge %v", got.Header.Sequence, got.Header.Age, want, !held)
				}
				if updates, _ := sentOnEth0(tx); len(updates) != 1 {
					t.Errorf("flooded to %v, want one multicast", updates)
				}
			})
		}
	}
}

// TestLinkLSAOfAnotherInterfaceIsNotFlushed has two interfaces of this router on one link (RFC
// 5340 Section 4.9): eth0 receives the Link-LSA of eth1, newer than any copy on eth0.
func TestLinkLSAOfAnotherInterfaceIsNotFlushed(t *testing.T) {
	db, tx, _ := floodBackDB(linkFloodTopology(true, types.NetworkBroadcast, "dr-other", linkFloodThird, linkFloodOther))
	lsa := linkLSAForTest(t, rid(floodBackSelf), 11, linkFloodAddr(true, 9), types.InitialSequenceNumber)
	if _, ok := db.installLink("eth1", area("0.0.0.0"), lsa, true, false); !ok {
		t.Fatal("setup: the link store of eth1 refused its Link-LSA")
	}
	receiveLinkFlood(t, db, true, "eth0", linkFloodThird, lsa)
	if updates, _ := sentOnEth0(tx); len(updates) != 0 {
		t.Errorf("flooded to %v, want the Link-LSA of eth1 left alone", updates)
	}
	if h, ok := db.LookupLink("eth1", lsa.Header.Key()); !ok || h.Age.IsMaxAge() {
		t.Errorf("the Link-LSA of eth1 is %+v (%v), want it as originated", h, ok)
	}
}
