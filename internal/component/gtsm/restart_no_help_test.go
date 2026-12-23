// Design: docs/architecture/gtsm.md -- what a publication replaces, and what a restart does not correct
// Overview: gtsm.go -- previousRoutes and earlierRunFailures, the code under test
// Related: fortest.go -- KeepFromKernelForTest; gtsm_test.go -- captureSeams

package gtsm

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestPublicationReplacesTheLeftRouteOfAPeerThatReturns removes a peer whose
// route the kernel keeps, and then adds the same peer again.
//
// VALIDATES: the route step does not get the left route as one of an unchanged
// peer, so it resolves the peer.
// PREVENTS: a peer that was removed and added to move it to its new path keeping
// the old next hop, because the delete between the two had failed.
func TestPublicationReplacesTheLeftRouteOfAPeerThatReturns(t *testing.T) {
	captureSeams(t)
	peer := gtsmPeer()
	if err := SetPeers([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	applyRoutes = func(_, _ []Peer) error {
		return &routesLeftError{peers: []Peer{peer}, cause: errKernelRefused}
	}
	if err := SetPeers(nil, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the refused withdrawal", err)
	}

	steps := 0
	applyRoutes = func(wanted, previous []Peer) error {
		steps++
		if !slices.Contains(wanted, peer) || slices.Contains(previous, peer) {
			t.Errorf("wanted %v and previous %v, want the peer as a new one", wanted, previous)
		}
		return nil
	}
	if err := SetPeers([]Peer{peer}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	if steps != 1 {
		t.Errorf("%d route steps, want 1", steps)
	}
}

// TestGTSMDoctorAdvisesNoRestartForATableTheBackendLeaves has a backend that takes
// the removal of the earlier table and leaves it, as VPP does. The operator then
// removes the table by hand.
//
// VALIDATES: the fix is the command that removes the table although the
// configuration has `bgp`, and the finding ends once the table is gone.
// PREVENTS: a restart, which ends every session, advised for a table that is
// still there after it.
func TestGTSMDoctorAdvisesNoRestartForATableTheBackendLeaves(t *testing.T) {
	captureSeams(t)
	held := true
	filterHeld = func() (bool, error) { return held, nil }
	if err := SetPeers(nil, nil); err == nil {
		t.Fatal("SetPeers = nil, want the table that stays")
	}

	check := registeredKernelStateCheck(t)
	diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 1 {
		t.Fatalf("diagnostics = %+v, want 1", diags)
	}
	if diags[0].Fix != removeFilterCommand || !strings.HasSuffix(diags[0].Message, removeFilterCommand) {
		t.Errorf("diagnostic = %+v, want the fix %q", diags[0], removeFilterCommand)
	}

	held = false
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()}); len(diags) != 0 {
		t.Errorf("diagnostics = %+v after the table was removed, want none", diags)
	}
}

// TestKeepFromKernelForTestStopsEveryWriter publishes under the hook, and again
// after its restore.
//
// VALIDATES: no route step and no filter publication under the hook, and both
// after the restore.
// PREVENTS: a test of another package that starts a reactor withdrawing the
// routes and the table of a Ze on the same machine.
func TestKeepFromKernelForTestStopsEveryWriter(t *testing.T) {
	c := captureSeams(t)
	reads := 0
	listRoutes = func() ([]Peer, error) { reads++; return nil, nil }
	filterHeld = func() (bool, error) { reads++; return false, nil }

	restore := KeepFromKernelForTest()
	for _, peers := range [][]Peer{nil, {gtsmPeer()}} {
		if err := SetPeers(peers, nil); err != nil {
			t.Fatalf("SetPeers: %v", err)
		}
	}
	if len(c.tables)+len(c.routesWanted)+reads != 0 {
		t.Errorf("%d tables, %d route steps and %d reads under the hook, want none", len(c.tables), len(c.routesWanted), reads)
	}

	restore()
	if err := SetPeers([]Peer{otherPeer()}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	if len(c.tables) != 1 || len(c.routesWanted) != 1 {
		t.Errorf("%d tables and %d route steps after the restore, want 1 of each", len(c.tables), len(c.routesWanted))
	}
}
