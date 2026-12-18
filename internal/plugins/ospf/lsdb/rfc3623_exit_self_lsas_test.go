// Design: docs/architecture/ospf/ospf-ext-9-graceful-restart.md -- actions on exiting a graceful restart
// Related: origination.go -- areaSelfKeys, flushStaleNetworkLSAs, nextOwnSequenceForce
//
// VALIDATES: RFC 3623 Section 2.3: the LSAs a restarted router received back from its
// neighbors are flushed on exit when they are no longer valid, and replaced when they are.
// PREVENTS: a pre-restart network-LSA, summary-LSA or router-LSA that stays in the routing
// domain until it ages out, because the router stored it with no record of originating it.
package lsdb

import (
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// restartedDR is a router 1.1.1.1 in graceful restart on the 10.0.0.0/24 segment. Its
// database holds the pre-restart router-LSA (a transit link) and network-LSA it received
// back from 2.2.2.2.
type restartedDR struct {
	db         *LSDB
	clock      *fakeClock
	tx         *txRecorder
	restarting bool
	router     packet.LSAHeader
	network    packet.LSAHeader
}

func newRestartedDR(t *testing.T, lan *InterfaceInfo) *restartedDR {
	t.Helper()
	self := rid("1.1.1.1")
	r := &restartedDR{clock: &fakeClock{now: time.Unix(0, 0)}, tx: &txRecorder{}, restarting: true}
	r.db = newTestDB(r.clock)
	r.db.SetTx(r.tx.Send)
	r.db.SetTopology(func() []InterfaceInfo { return []InterfaceInfo{*lan} })
	r.db.SetSelfFlushSuppress(func() bool { return r.restarting })

	body := packet.RouterLSA{Links: []packet.RouterLink{{LinkID: lsid("10.0.0.1"), LinkData: ip4("10.0.0.1"), Type: packet.RouterLinkTypeTransit, Metric: 99}}}
	router := encodeDecodeLSA(t, packet.LSA{Header: packet.LSAHeader{Options: types.OptionE, Type: types.LSTypeRouter, LinkStateID: types.LinkStateID(self), AdvertisingRouter: self, Sequence: types.InitialSequenceNumber + 7}, Router: &body})
	network := selfDetectNetworkLSA(t, "10.0.0.1", self)
	receiveOnEth0(t, r.db, router)
	receiveOnEth0(t, r.db, network)
	r.router, r.network = router.Header, network.Header
	r.requireHeld(t, &r.router)
	r.requireHeld(t, &r.network)
	return r
}

// requireHeld checks that the database still holds the received instance, unchanged.
func (r *restartedDR) requireHeld(t *testing.T, want *packet.LSAHeader) {
	t.Helper()
	got, ok := r.db.Lookup(area("0.0.0.0"), want.Key())
	if !ok {
		t.Fatalf("%v: no database copy, want the received instance", want.Key())
	}
	if got.Sequence != want.Sequence || got.Age.IsMaxAge() {
		t.Fatalf("%v: database copy = %+v, want sequence %v below MaxAge", want.Key(), got, want.Sequence)
	}
}

// requireReplaced checks that this router originated the instance after the received one.
func (r *restartedDR) requireReplaced(t *testing.T, received *packet.LSAHeader) {
	t.Helper()
	got, ok := r.db.Lookup(area("0.0.0.0"), received.Key())
	if !ok {
		t.Fatalf("%v: no database copy, want a new instance", received.Key())
	}
	if got.Sequence != received.Sequence.Next() || got.Age.IsMaxAge() {
		t.Fatalf("%v: database copy = %+v, want sequence %v below MaxAge", received.Key(), got, received.Sequence.Next())
	}
}

// exit ends the graceful restart and originates from the current topology, as the engine does.
func (r *restartedDR) exit() {
	r.restarting = false
	r.db.OriginateFromTopology(rid("1.1.1.1"), false, false)
}

// RFC requirement: RFC3623-2.3-4 positive -- on exit from a graceful restart, the pre-restart network-LSA the router received back is set to LS age MaxAge when the router has no Full neighbor on the segment, and when another router is now the Designated Router, where it is also flooded at MaxAge to the Full neighbor.
func TestRFC3623ExitFlushesAReceivedNetworkLSANoLongerValid(t *testing.T) {
	alone := originTopology()[0]
	alone.Neighbors = []NeighborInfo{{RouterID: rid("2.2.2.2"), Address: naddr4("10.0.0.2"), State: "two-way"}}
	deposed := originTopology()[0]
	deposed.State = "dr-other"
	deposed.DR, deposed.BDR = rid("2.2.2.2"), types.RouterID{}

	for _, tc := range []struct {
		name    string
		lan     *InterfaceInfo
		flooded bool
		transit int
	}{
		{"designated router with no full neighbor", &alone, false, 0},
		{"no longer the designated router", &deposed, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRestartedDR(t, tc.lan)
			r.exit()

			got, held := r.db.Lookup(area("0.0.0.0"), r.network.Key())
			if !held || !got.Age.IsMaxAge() {
				t.Fatalf("network-LSA after the exit = %+v (held %v), want it held at MaxAge", got, held)
			}
			if flooded := selfFlushMaxAgeFlooded(r.tx, r.network.Key()); flooded != tc.flooded {
				t.Fatalf("network-LSA flooded at MaxAge = %v, want %v", flooded, tc.flooded)
			}
			// RFC 3623 Section 2.3: "The router should reoriginate its router-LSAs for all
			// attached areas in order to make sure they have the correct contents."
			r.requireReplaced(t, &r.router)
			if transit, _ := lanLinks(t, r.db); len(transit) != tc.transit {
				t.Fatalf("transit links after the exit = %+v, want %d", transit, tc.transit)
			}
		})
	}
}

// RFC requirement: RFC3623-2.3-4 negative -- on exit from a graceful restart, the received pre-restart network-LSA of a segment where the router is still the Designated Router with a Full neighbor is not flushed: the router originates the instance one LS sequence number past the received one, below MaxAge, and no LS Update carries the LSA at MaxAge.
func TestRFC3623ExitKeepsAReceivedNetworkLSAStillValid(t *testing.T) {
	r := newRestartedDR(t, &originTopology()[0])
	r.exit()

	r.requireReplaced(t, &r.network)
	if selfFlushMaxAgeFlooded(r.tx, r.network.Key()) {
		t.Fatal("a network-LSA that is still valid was flooded at MaxAge")
	}
}

// TestGracefulRestartLeavesReceivedSelfLSAsUntilTheExit runs an origination pass and both
// sweeps while the restart lasts, then ends it.
//
// VALIDATES: RFC 3623 Section 2, "the restarting router does not modify or flush received
// self-originated LSAs", and that the sequence numbers such a pass used up do not hold the
// router-LSA back once the restart ends.
// PREVENTS: the sweep that serves the exit withdrawing the LSAs a helper relies on.
func TestGracefulRestartLeavesReceivedSelfLSAsUntilTheExit(t *testing.T) {
	self := rid("1.1.1.1")
	backbone := area("0.0.0.0")
	lan := originTopology()[0]
	lan.Neighbors = nil
	r := newRestartedDR(t, &lan)
	body := packet.SummaryLSA{NetworkMask: ip4("255.255.255.0"), Metric: 5}
	summary := encodeDecodeLSA(t, packet.LSA{Header: packet.LSAHeader{Options: types.OptionE, Type: types.LSTypeSummaryNetwork, LinkStateID: lsid("10.9.0.0"), AdvertisingRouter: self, Sequence: types.InitialSequenceNumber + 3}, Summary: &body})
	receiveOnEth0(t, r.db, summary)

	r.db.OriginateFromTopology(self, false, false)
	if n := r.db.FlushStaleSummaryLSAs(backbone, self, nil); n != 0 {
		t.Fatalf("summary-LSAs flushed while restarting = %d, want 0", n)
	}
	manage := map[types.LSType]struct{}{types.LSTypeRouter: {}, types.LSTypeNetwork: {}, types.LSTypeSummaryNetwork: {}}
	if n := r.db.FlushStaleSelfLSAs(self, manage, nil); n != 0 {
		t.Fatalf("self-originated LSAs flushed while restarting = %d, want 0", n)
	}
	for _, received := range []*packet.LSAHeader{&r.router, &r.network, &summary.Header} {
		r.requireHeld(t, received)
	}

	// Past MinLSInterval, so the pass after the exit is not delayed.
	r.clock.Add(6 * time.Second)
	r.exit()
	r.requireReplaced(t, &r.router)
	if n := r.db.FlushStaleSummaryLSAs(backbone, self, nil); n != 1 {
		t.Fatalf("summary-LSAs flushed after the exit = %d, want the 1 received back", n)
	}
	if got, held := r.db.Lookup(backbone, summary.Header.Key()); !held || !got.Age.IsMaxAge() {
		t.Fatalf("summary-LSA after the sweep = %+v (held %v), want it held at MaxAge", got, held)
	}
}
