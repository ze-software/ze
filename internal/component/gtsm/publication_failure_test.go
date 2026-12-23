// Design: docs/architecture/gtsm.md -- what a publication does after one the kernel refused
// Overview: gtsm.go -- SetPeers, the code under test
// Related: gtsm_test.go -- captureSeams, and the publications the kernel takes

package gtsm

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// errKernelRefused is the failure these tests make a kernel writer answer.
var errKernelRefused = errors.New("nftables: device or resource busy")

// refuseFilter makes the next count filter publications fail. Each one is still
// recorded, as the firewall registry keeps the tables of a failed apply.
func refuseFilter(c *capture, count int) {
	publishFilter = func(tables []firewall.Table) error {
		c.tables = append(c.tables, tables)
		if count > 0 {
			count--
			return errKernelRefused
		}
		return nil
	}
}

// otherPeer is a GTSM peer that shares nothing with gtsmPeer.
func otherPeer() Peer {
	return Peer{Addr: netip.MustParseAddr("192.0.2.2"), Port: 179, HopLimit: 255, Floor: 255}
}

// publishes reports whether a table set holds the listen-port rule of p.
func publishes(tables []firewall.Table, p Peer) bool {
	want := listenTermName(netip.PrefixFrom(p.Addr, p.Addr.BitLen()))
	for i := range tables {
		for _, chain := range tables[i].Chains {
			if slices.ContainsFunc(chain.Terms, func(term firewall.Term) bool { return term.Name == want }) {
				return true
			}
		}
	}
	return false
}

// TestGTSMPublicationAfterARefusedFilter publishes A, then B, which the kernel
// refuses at the filter, then A or B.
//
// VALIDATES: the third publication hands the filter its own set whichever that
// is, and gives the route step B's peer to withdraw when B is no longer wanted.
// A fourth one of the same set does no kernel work.
// PREVENTS: the rollback of a rejected commit doing nothing because its set is
// the one from before the failure, so that B's routes stay and the firewall
// registry installs B's rules at its next apply.
func TestGTSMPublicationAfterARefusedFilter(t *testing.T) {
	for name, next := range map[string]Peer{"the set before it": gtsmPeer(), "the same set": otherPeer()} {
		t.Run(name, func(t *testing.T) {
			c := captureSeams(t)
			if err := SetPeers([]Peer{gtsmPeer()}, nil); err != nil {
				t.Fatalf("SetPeers A: %v", err)
			}
			refuseFilter(c, 1)
			if err := SetPeers([]Peer{otherPeer()}, nil); !errors.Is(err, errKernelRefused) {
				t.Fatalf("SetPeers B = %v, want the refusal of the filter", err)
			}

			if err := SetPeers([]Peer{next}, nil); err != nil {
				t.Fatalf("SetPeers after the refusal: %v", err)
			}
			if len(c.tables) != 3 {
				t.Fatalf("the filter was published %d times, want 3: the kernel holds no set it was asked for", len(c.tables))
			}
			if !publishes(c.tables[2], next) {
				t.Errorf("the last filter does not carry the wanted peer %s: %+v", next.Addr, c.tables[2])
			}
			if next == gtsmPeer() {
				if len(c.routesGone) != 3 || !slices.Contains(c.routesGone[2], otherPeer()) {
					t.Errorf("the route of the refused set was not handed back for removal: %v", c.routesGone)
				}
			}

			if err := SetPeers([]Peer{next}, nil); err != nil {
				t.Fatalf("SetPeers unchanged: %v", err)
			}
			if len(c.tables) != 3 {
				t.Errorf("the filter was published %d times, want 3: the kernel took the set", len(c.tables))
			}
		})
	}
}

// TestGTSMWithdrawsALeftRouteAtTheNextPublication makes the withdrawal of one
// peer's route fail, then publishes the same set again.
//
// VALIDATES: the route is handed back for removal until the kernel gives it up,
// and not after that.
// PREVENTS: a host route that outlives its peer and pins an old next hop.
func TestGTSMWithdrawsALeftRouteAtTheNextPublication(t *testing.T) {
	c := captureSeams(t)
	refusals := 0
	applyRoutes = func(_, gone []Peer) error {
		c.routesGone = append(c.routesGone, gone)
		if refusals > 0 {
			refusals--
			return &routesLeftError{peers: []Peer{otherPeer()}, cause: errKernelRefused}
		}
		return nil
	}
	if err := SetPeers([]Peer{gtsmPeer(), otherPeer()}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	kept := []Peer{gtsmPeer()}
	refusals = 1
	if err := SetPeers(kept, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the refused withdrawal", err)
	}
	if err := SetPeers(kept, nil); err != nil {
		t.Fatalf("SetPeers retry: %v", err)
	}
	if len(c.routesGone) != 3 || !slices.Contains(c.routesGone[2], otherPeer()) {
		t.Fatalf("the route the kernel kept was not handed back again: %v", c.routesGone)
	}
	if err := SetPeers(kept, nil); err != nil {
		t.Fatalf("SetPeers unchanged: %v", err)
	}
	if len(c.routesGone) != 3 {
		t.Errorf("the routes were applied %d times, want 3: nothing is left", len(c.routesGone))
	}
}

// TestGTSMFirstPublicationWithdrawsRoutesOfAnEarlierRun starts with a GTSM host
// route in the kernel and a configuration that has no GTSM peer.
//
// VALIDATES: the first publication hands the route back for removal and leaves
// the firewall alone, and the routes are read once in a process. A read that
// fails is reported and done again.
// PREVENTS: the route of a peer deleted while Ze was down staying for ever, and
// a router with no GTSM peer loading the firewall backend to remove it.
func TestGTSMFirstPublicationWithdrawsRoutesOfAnEarlierRun(t *testing.T) {
	c := captureSeams(t)
	reads := 0
	listRoutes = func() ([]Peer, error) {
		reads++
		if reads == 1 {
			return nil, errKernelRefused
		}
		return []Peer{otherPeer()}, nil
	}
	if err := SetPeers(nil, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the failed read", err)
	}
	for range 2 {
		if err := SetPeers(nil, nil); err != nil {
			t.Fatalf("SetPeers: %v", err)
		}
	}
	if len(c.routesGone) != 1 || !slices.Equal(c.routesGone[0], []Peer{otherPeer()}) {
		t.Errorf("routes handed back = %v, want the earlier run's route once", c.routesGone)
	}
	if reads != 2 {
		t.Errorf("the kernel routes were read %d times, want 2: one failure and one answer", reads)
	}
	if len(c.tables) != 0 {
		t.Errorf("the filter was published %d times for a set with no GTSM peer", len(c.tables))
	}
}

// TestGTSMDoctorReportsAnUpdateTheKernelRefused raises the floor of a running
// peer and refuses the filter. Every rule keeps its name, so the kernel's older
// rules answer for the new ones when only names are compared.
//
// VALIDATES: the check names the refusal and compares the kernel with the last
// set asked for, and says nothing of it once a publication goes through.
// PREVENTS: `show doctor` finding nothing after the daemon's warning sent the
// operator to it.
func TestGTSMDoctorReportsAnUpdateTheKernelRefused(t *testing.T) {
	c := captureSeams(t)
	peer := gtsmPeer()
	peer.HopLimit = 0 // the route half is not under test
	peer.Floor = 254
	if err := SetPeers([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	read := readKernelTables
	t.Cleanup(func() { readKernelTables = read })
	readKernelTables = func() ([]firewall.Table, error) { return c.tables[0], nil }

	peer.Floor = 255
	refuseFilter(c, 1)
	if err := SetPeers([]Peer{peer}, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the refusal", err)
	}
	if peers, _, _ := publishedPeers(); !slices.Equal(peers, []Peer{peer}) {
		t.Errorf("the check would compare the kernel with %v, want the set last asked for", peers)
	}

	check := registeredKernelStateCheck(t)
	diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 1 || !strings.Contains(diags[0].Message, errKernelRefused.Error()) {
		t.Fatalf("diagnostics = %+v, want one that names the refused update", diags)
	}

	if err := SetPeers([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetPeers retry: %v", err)
	}
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()}); len(diags) != 0 {
		t.Errorf("diagnostics = %+v, want none after the update went through", diags)
	}
}
