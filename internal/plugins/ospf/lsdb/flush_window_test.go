// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- a flush and what the database does next.
// Related: flooding.go -- floodEntry and copyToFloodLocked, aging.go -- Tick.
// Related: link_scope.go -- handleSelfLinkReceived, lsdb.go -- arrivedTooSoonLocked.
//
// VALIDATES: RFC 2328 Sections 13 (5), 13.4 and 14 at the moments around a flush: the neighbors
// hear of it also when the aging tick removes the LSA before the flood, the LSA can come back at
// once, and the flush of a Link-LSA reaches the other interface that kept a copy.
// PREVENTS: a neighbor that keeps a flushed LSA for an hour, and an LSA that its originator
// must retransmit after a flush.
package lsdb

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// acknowledge delivers an acknowledgment of h on eth0 from each neighbor in from.
func acknowledge(db *LSDB, h packet.LSAHeader, from ...string) {
	for _, id := range from {
		db.ReceiveAck(AckInput{Interface: "eth0", AreaID: area("0.0.0.0"), RouterID: rid(id), Ack: packet.LSAck{Headers: []packet.LSAHeader{h}}})
	}
}

// withdraw flushes the LSA key this router originated on eth0.
func (s floodBackScope) withdraw(db *LSDB, key types.LSAKey) bool {
	if s.link {
		_, ok := db.WithdrawLinkSelf("eth0", key)
		return ok
	}
	_, ok := db.WithdrawSelf(area("0.0.0.0"), key)
	return ok
}

// TestFlushIsFloodedWhenTheAgingTickRunsFirst runs the aging tick between the installation of a
// flushed LSA and its flood. The tick is on another worker, and no list holds the LSA yet, so it
// removes the LSA. Method: the topology function, which the flood calls first, runs the tick.
// The flush must still go out and wait on the list of each neighbor that has not sent it.
func TestFlushIsFloodedWhenTheAgingTickRunsFirst(t *testing.T) {
	all := []string{linkFloodSender, linkFloodOther, linkFloodThird}
	for _, scope := range floodBackScopes {
		base := withStates(linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird),
			NeighborStateFull, NeighborStateFull, NeighborStateFull)
		for _, tc := range []struct {
			name   string
			adv    string
			before func(t *testing.T, db *LSDB, lsa packet.LSA)
			flush  func(t *testing.T, db *LSDB, lsa packet.LSA)
			queued []string
		}{
			{
				name: "received", adv: linkFloodSender,
				before: func(t *testing.T, db *LSDB, lsa packet.LSA) {
					receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
				},
				flush: func(t *testing.T, db *LSDB, lsa packet.LSA) {
					receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, atMaxAge(t, lsa))
				},
				queued: []string{linkFloodOther, linkFloodThird},
			},
			{
				// RFC 2328 Section 13.4
				name: "of this router, from before a restart", adv: floodBackSelf,
				before: func(*testing.T, *LSDB, packet.LSA) {},
				flush: func(t *testing.T, db *LSDB, lsa packet.LSA) {
					receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
				},
				queued: all,
			},
			{
				// RFC 2328 Section 14.1
				name: "of this router, withdrawn", adv: floodBackSelf,
				before: func(t *testing.T, db *LSDB, lsa packet.LSA) {
					scope.own(t, db, lsa)
					acknowledge(db, lsa.Header, all...)
				},
				flush: func(t *testing.T, db *LSDB, lsa packet.LSA) {
					if !scope.withdraw(db, lsa.Header.Key()) {
						t.Fatal("setup: the LSA was not withdrawn")
					}
				},
				queued: all,
			},
		} {
			t.Run(scope.name+" "+tc.name, func(t *testing.T) {
				db, tx, clock := floodBackDB(base)
				lsa := scope.lsa(t, tc.adv, types.InitialSequenceNumber)
				key := lsa.Header.Key()
				tc.before(t, db, lsa)
				clock.Add(2 * time.Second)
				ticked := false
				db.SetTopology(func() []InterfaceInfo {
					if ticked {
						return base()
					}
					if held, ok := scope.lookup(db, key); ok && held.Header.Age.IsMaxAge() {
						ticked = true
						db.Tick(clock.Now())
					}
					return base()
				})
				tx.sends = nil
				tc.flush(t, db, lsa)

				if !ticked {
					t.Fatal("setup: the aging tick did not run after the installation")
				}
				if _, ok := scope.lookup(db, key); ok {
					t.Fatal("setup: the aging tick did not remove the LSA")
				}
				if updates, acks := sentOnEth0(tx); len(updates) != 1 || len(acks) != 0 {
					t.Errorf("updates to %v and acknowledgments to %v, want the flush in one multicast", updates, acks)
				}
				want := make(map[string]bool, len(tc.queued))
				for _, id := range tc.queued {
					want[id] = true
				}
				for _, id := range all {
					if pending := db.RetransmitPending(NeighborKey{Interface: "eth0", RouterID: rid(id)}, key); pending != want[id] {
						t.Errorf("on the retransmission list of %s = %v, want %v", id, pending, want[id])
					}
				}
			})
		}
	}
}

// TestNewerCopyIsFloodedInsteadOfAReplacedOne floods an instance the database has replaced since
// the caller installed it, as an origination on another worker does. The lists hold one instance
// per LSA, so they must get the newer one.
func TestNewerCopyIsFloodedInsteadOfAReplacedOne(t *testing.T) {
	for _, scope := range floodBackScopes {
		t.Run(scope.name, func(t *testing.T) {
			db, _, _ := floodBackDB(linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird))
			a := area("0.0.0.0")
			install := func(seq types.LSSequenceNumber) *Entry {
				lsa := scope.lsa(t, floodBackSelf, seq)
				var res installResult
				var ok bool
				if scope.link {
					res, ok = db.installLink("eth0", a, lsa, true, false)
				} else {
					res, ok = db.install(a, lsa, true, false)
				}
				if !ok {
					t.Fatalf("setup: instance %v was refused", seq)
				}
				return res.Entry
			}
			replaced := install(types.InitialSequenceNumber)
			current := install(types.InitialSequenceNumber.Next())
			if scope.link {
				db.floodLink("eth0", types.RouterID{}, a, replaced)
			} else {
				db.floodEntry("", types.RouterID{}, a, replaced)
			}
			queued := db.retransmit[NeighborKey{Interface: "eth0", RouterID: rid(linkFloodOther)}][current.Key()]
			if queued == nil {
				t.Fatal("no instance is on the retransmission list")
			}
			if queued.lsa.Sequence != current.header.Sequence {
				t.Errorf("sequence %v is on the retransmission list, want the current %v", queued.lsa.Sequence, current.header.Sequence)
			}
		})
	}
}

// TestInstanceInstalledDuringAFloodStaysOnTheLists has a newer instance installed and flooded while
// the flood of the older one is between two interfaces, as an origination on another worker does.
// Method: the first packet of the older flood does both. The lists of each interface then hold the
// newer instance, and the rest of the older flood must leave it there. A link-scope LSA has one
// interface, so it is not in this test.
//
// RFC 2328 Section 13.2: "This old instance must also be removed from all neighbors' Link state
// retransmission lists (see Section 10)."
func TestInstanceInstalledDuringAFloodStaysOnTheLists(t *testing.T) {
	for _, scope := range floodBackScopes {
		if scope.link {
			continue
		}
		t.Run(scope.name, func(t *testing.T) {
			db, _, _ := floodBackDB(linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird))
			a := area("0.0.0.0")
			install := func(seq types.LSSequenceNumber) *Entry {
				res, ok := db.install(a, scope.lsa(t, floodBackSelf, seq), true, false)
				if !ok {
					t.Fatalf("setup: instance %v was refused", seq)
				}
				return res.Entry
			}
			older := install(types.InitialSequenceNumber)
			var newer *Entry
			db.SetTx(func(string, netip.Addr, []byte) error {
				if newer == nil {
					newer = install(types.InitialSequenceNumber.Next())
					db.floodEntry("", types.RouterID{}, a, newer)
				}
				return nil
			})
			db.floodEntry("", types.RouterID{}, a, older)
			if newer == nil {
				t.Fatal("setup: the flood of the older instance sent no packet")
			}
			for _, iface := range []string{"eth0", "eth1"} {
				queued := db.retransmit[NeighborKey{Interface: iface, RouterID: rid(linkFloodOther)}][newer.Key()]
				if queued == nil {
					t.Errorf("no instance is on the retransmission list of %s on %s", linkFloodOther, iface)
					continue
				}
				if queued.lsa.Sequence != newer.header.Sequence {
					t.Errorf("sequence %v is on the retransmission list of %s on %s, want the newer %v", queued.lsa.Sequence, linkFloodOther, iface, newer.header.Sequence)
				}
			}
		})
	}
}

// TestAgingTickTakesOneTopologySnapshot keeps four flushed LSAs in the database with a neighbor in
// Loading. The tick that tries to remove them must ask for the topology once, not once per LSA.
func TestAgingTickTakesOneTopologySnapshot(t *testing.T) {
	base := withStates(linkFloodTopology(false, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird),
		NeighborStateFull, NeighborStateLoading)
	db, _, clock := floodBackDB(base)
	flushed := []packet.LSA{linkFloodLSA(t, false)}
	for _, adv := range []string{"7.7.7.7", "8.8.8.8", "9.9.9.9"} {
		flushed = append(flushed, routerLSA(t, rid(adv), types.InitialSequenceNumber, 10))
	}
	for _, lsa := range flushed {
		receiveLinkFlood(t, db, false, "eth0", linkFloodSender, atMaxAge(t, lsa))
	}
	snapshots := 0
	db.SetTopology(func() []InterfaceInfo {
		snapshots++
		return base()
	})
	db.Tick(clock.Now())
	if snapshots != 1 {
		t.Errorf("the tick took %d topology snapshots, want 1", snapshots)
	}
	if _, ok := db.LookupLink("eth0", flushed[0].Header.Key()); !ok {
		t.Error("the Type-9 LSA was removed while a neighbor is in Loading")
	}
	for _, lsa := range flushed[1:] {
		if _, ok := db.Lookup(area("0.0.0.0"), lsa.Header.Key()); !ok {
			t.Errorf("the Router-LSA of %v was removed while a neighbor is in Loading", lsa.Header.AdvertisingRouter)
		}
	}
}

// TestLSAComesBackRightAfterItsFlush receives an LSA again half a second after its flush was
// received, acknowledged by everybody and removed. MinLSArrival protects a database copy, and
// there is none, so the LSA is installed and flooded. The new copy is then protected in its turn.
//
// RFC 2328 Section 13 (5) (a): "If there is already a database copy, and if the database copy was
// received via flooding and installed less than MinLSArrival seconds ago, discard the new LSA
// (without acknowledging it) and examine the next LSA (if any) listed in the Link State Update
// packet."
func TestLSAComesBackRightAfterItsFlush(t *testing.T) {
	for _, scope := range floodBackScopes {
		t.Run(scope.name, func(t *testing.T) {
			base := linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird)
			db, tx, clock := floodBackDB(withStates(base, NeighborStateFull, NeighborStateFull, NeighborStateFull))
			lsa := scope.lsa(t, linkFloodSender, types.InitialSequenceNumber)
			key := lsa.Header.Key()
			holds := func(step string, want types.LSSequenceNumber) {
				t.Helper()
				held, ok := scope.lookup(db, key)
				if !ok {
					t.Fatalf("%s: the database holds no copy", step)
				}
				if held.Header.Sequence != want || held.Header.Age.IsMaxAge() {
					t.Fatalf("%s: the database holds sequence %v at age %v, want sequence %v below MaxAge", step, held.Header.Sequence, held.Header.Age, want)
				}
			}
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
			clock.Add(2 * time.Second)
			flushed := atMaxAge(t, lsa)
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, flushed)
			acknowledge(db, flushed.Header, linkFloodOther, linkFloodThird)
			if _, ok := scope.lookup(db, key); ok {
				t.Fatal("setup: the flushed LSA is still in the database")
			}

			clock.Add(500 * time.Millisecond)
			tx.sends = nil
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, lsa)
			holds("half a second after the flush", lsa.Header.Sequence)
			if updates, _ := sentOnEth0(tx); len(updates) != 1 {
				t.Errorf("flooded to %v, want one multicast", updates)
			}

			newer := scope.lsa(t, linkFloodSender, types.InitialSequenceNumber.Next())
			clock.Add(time.Second - time.Millisecond)
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, newer)
			holds("1 ms before MinLSArrival has passed", lsa.Header.Sequence)
			clock.Add(time.Millisecond)
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, newer)
			holds("when MinLSArrival has passed", newer.Header.Sequence)
		})
	}
}

// TestMinLSArrivalDoesNotProtectAnOwnCopy receives a newer instance of an LSA right after this
// router originated its own. The limit is for a copy that was "received via flooding" (RFC 2328
// Section 13 (5) (a)). A graceful restart lets such an instance through to the installation.
func TestMinLSArrivalDoesNotProtectAnOwnCopy(t *testing.T) {
	for _, scope := range floodBackScopes {
		t.Run(scope.name, func(t *testing.T) {
			db, _, _ := floodBackDB(linkFloodTopology(scope.v6, types.NetworkBroadcast, InterfaceStateDR, floodBackSelf, linkFloodThird))
			db.SetSelfFlushSuppress(func() bool { return true })
			scope.own(t, db, scope.lsa(t, floodBackSelf, types.InitialSequenceNumber))
			newer := scope.lsa(t, floodBackSelf, types.InitialSequenceNumber.Next())
			receiveLinkFlood(t, db, scope.v6, "eth0", linkFloodSender, newer)
			held, ok := scope.lookup(db, newer.Header.Key())
			if !ok {
				t.Fatal("the database holds no copy")
			}
			if held.Header.Sequence != newer.Header.Sequence {
				t.Errorf("the database holds sequence %v, want the received %v", held.Header.Sequence, newer.Header.Sequence)
			}
		})
	}
}

// TestLinkLSAOfAnotherInterfaceIsKeptAsReceived has two interfaces of this router on one link (RFC
// 5340 Section 4.9). eth0 keeps the Link-LSA of eth1 as received, with no own-sequence record, so
// the adjacency on eth0 can finish its database exchange. When eth1 flushes the LSA, the flush must
// replace the copy on eth0. A live answer there would bring the flushed LSA back.
func TestLinkLSAOfAnotherInterfaceIsKeptAsReceived(t *testing.T) {
	db, _, clock := floodBackDB(linkFloodTopology(true, types.NetworkBroadcast, "dr-other", linkFloodThird, linkFloodOther))
	lsa := linkLSAForTest(t, rid(floodBackSelf), 11, linkFloodAddr(true, 9), types.InitialSequenceNumber)
	key := lsa.Header.Key()
	if _, ok := db.installLink("eth1", area("0.0.0.0"), lsa, true, false); !ok {
		t.Fatal("setup: the link store of eth1 refused its Link-LSA")
	}
	receiveLinkFlood(t, db, true, "eth0", linkFloodThird, lsa)
	if held, ok := db.LookupLink("eth0", key); !ok || !SameInstance(held, lsa.Header) {
		t.Fatalf("eth0 holds %+v (%v), want the received instance", held, ok)
	}
	if rec, ok := db.linkOwn["eth0"][key]; ok {
		t.Errorf("eth0 has the own-sequence record %+v for the Link-LSA of eth1", rec)
	}

	clock.Add(2 * time.Second)
	if _, ok := db.WithdrawLinkSelf("eth1", key); !ok {
		t.Fatal("setup: eth1 did not flush its Link-LSA")
	}
	flushed, ok := db.LookupLinkLSA("eth1", key)
	if !ok {
		t.Fatal("setup: eth1 does not hold the flushed Link-LSA for its neighbors")
	}
	receiveLinkFlood(t, db, true, "eth0", linkFloodThird, flushed)
	held, ok := db.LookupLink("eth0", key)
	if !ok {
		t.Fatal("eth0 holds no copy, want the flushed one until its neighbors acknowledge it")
	}
	if !held.Age.IsMaxAge() || held.Sequence != flushed.Header.Sequence {
		t.Errorf("eth0 holds sequence %v at age %v, want the flush, sequence %v", held.Sequence, held.Age, flushed.Header.Sequence)
	}
}
