// Design: docs/architecture/gtsm.md -- the start of a process, and what an earlier one left
// Overview: gtsm.go -- SetFilter, SetPeers and clearEarlierFilter, the code under test
// Related: publication_failure_test.go -- the publications the kernel refuses

package gtsm

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestSetFilterLeavesTheRoutesToTheNextSetPeers publishes one set through
// SetFilter and then, unchanged, through SetPeers.
//
// VALIDATES: the first call publishes the rules and asks for no route, and the
// second asks for the route and repeats no rule.
// PREVENTS: a host route copied from the default route, because Ze's static
// routes come after the listeners open.
func TestSetFilterLeavesTheRoutesToTheNextSetPeers(t *testing.T) {
	c := captureSeams(t)
	peers := []Peer{gtsmPeer()}

	if err := SetFilter(peers, nil); err != nil {
		t.Fatalf("SetFilter: %v", err)
	}
	if len(c.tables) != 1 || !publishes(c.tables[0], gtsmPeer()) {
		t.Fatalf("SetFilter published %v, want the rules of the peer once", c.tables)
	}
	if len(c.routesWanted) != 0 {
		t.Fatalf("SetFilter asked for the routes %v, want none", c.routesWanted)
	}
	if err := SetPeers(peers, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	if len(c.routesWanted) != 1 || !slices.Equal(c.routesWanted[0], peers) {
		t.Errorf("SetPeers asked for the routes %v, want the one of the peer", c.routesWanted)
	}
	if len(c.tables) != 1 {
		t.Errorf("the unchanged rules were published %d times, want once", len(c.tables))
	}
}

// TestSetFilterRemembersTheRouteItLeaves publishes a peer with its route, then
// SetFilter with another peer, then SetPeers with that one.
//
// VALIDATES: the route step of the last call gets the first peer to withdraw.
// PREVENTS: a route no peer asks for staying in the kernel, because SetFilter
// replaced the set that named it.
func TestSetFilterRemembersTheRouteItLeaves(t *testing.T) {
	c := captureSeams(t)
	next := []Peer{otherPeer()}
	for _, err := range []error{SetPeers([]Peer{gtsmPeer()}, nil), SetFilter(next, nil), SetPeers(next, nil)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if last := c.routesGone[len(c.routesGone)-1]; !slices.Contains(last, gtsmPeer()) {
		t.Errorf("the route step got %v to withdraw, want %v in it", last, gtsmPeer())
	}
}

// holdEarlierFilter makes the kernel hold a ze_gtsm table until an empty
// ruleset is published, and counts the looks at it.
func holdEarlierFilter(c *capture) *int {
	looks := 0
	filterHeld = func() (bool, error) {
		looks++
		withdrawn := slices.ContainsFunc(c.tables, func(tables []firewall.Table) bool { return tables == nil })
		return !withdrawn, nil
	}
	return &looks
}

// TestFirstEmptySetRemovesTheTableOfAnEarlierRun starts with no GTSM session
// while the kernel holds the table of an earlier process.
//
// VALIDATES: the name is claimed with an empty table and withdrawn, and a later
// publication does neither.
// PREVENTS: the rules of an earlier configuration dropping the packets of a
// neighbor that has no TTL security any more.
func TestFirstEmptySetRemovesTheTableOfAnEarlierRun(t *testing.T) {
	c := captureSeams(t)
	looks := holdEarlierFilter(c)

	for range 2 {
		if err := SetFilter(nil, nil); err != nil {
			t.Fatalf("SetFilter: %v", err)
		}
	}
	claim := []firewall.Table{{Name: filterTableName, Family: firewall.FamilyInet}}
	if !reflect.DeepEqual(c.tables, [][]firewall.Table{claim, nil}) {
		t.Errorf("published %v, want an empty %s table and then none", c.tables, filterTableName)
	}
	if *looks != 2 {
		t.Errorf("the kernel was read %d times, want twice: before the removal and after it", *looks)
	}
}

// TestNoFirewallWorkWithoutATableOfAnEarlierRun starts with no GTSM session and
// a kernel that holds no ze_gtsm table.
//
// VALIDATES: nothing reaches the firewall, so no backend is loaded.
// PREVENTS: a router with no TTL security starting the firewall for a cleanup
// that has nothing to remove.
func TestNoFirewallWorkWithoutATableOfAnEarlierRun(t *testing.T) {
	c := captureSeams(t)
	if err := SetPeers(nil, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	if len(c.tables) != 0 {
		t.Errorf("published %v, want nothing", c.tables)
	}
}

// TestRemovalOfAnEarlierTableIsTriedAgain refuses the claim once.
//
// VALIDATES: the failure is returned and kept for the doctor, and the next
// publication of the same empty set removes the table.
// PREVENTS: one busy moment at the start leaving old rules for the whole run.
func TestRemovalOfAnEarlierTableIsTriedAgain(t *testing.T) {
	c := captureSeams(t)
	refuseFilter(c, 1)
	holdEarlierFilter(c)

	if err := SetPeers(nil, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the refusal of the kernel", err)
	}
	if _, filterErr := earlierRunFailures(); !errors.Is(filterErr, errKernelRefused) {
		t.Errorf("the failure kept for the doctor is %v, want the refusal", filterErr)
	}
	if err := SetPeers(nil, nil); err != nil {
		t.Fatalf("the second SetPeers: %v", err)
	}
	if _, filterErr := earlierRunFailures(); filterErr != nil {
		t.Errorf("the doctor still gets %v after the removal", filterErr)
	}
	if last := c.tables[len(c.tables)-1]; last != nil {
		t.Errorf("the last ruleset is %v, want none", last)
	}
}

// TestEarlierTableTheBackendLeavesIsReported keeps the table in the kernel
// whatever the firewall answers, as the VPP backend does.
//
// VALIDATES: the publication returns an error with the command that removes the
// table, and the doctor keeps it.
// PREVENTS: Ze taking the rules of an earlier process for removed because a
// backend that has no nftables accepted the withdrawal.
func TestEarlierTableTheBackendLeavesIsReported(t *testing.T) {
	c := captureSeams(t)
	filterHeld = func() (bool, error) { return true, nil }

	err := SetPeers(nil, nil)
	if err == nil || !strings.Contains(err.Error(), removeFilterCommand) {
		t.Fatalf("SetPeers = %v, want an error with %q", err, removeFilterCommand)
	}
	if len(c.tables) != 2 {
		t.Errorf("published %v, want the claim and the withdrawal", c.tables)
	}
	if _, kept := earlierRunFailures(); kept == nil {
		t.Error("the doctor gets nothing, want the table that stays")
	}
}

// TestUnseenEarlierTableIsReportedOnce has no right to read nftables.
//
// VALIDATES: the first publication returns it and the second does not.
// PREVENTS: a warning at each publication of a daemon that runs without
// CAP_NET_ADMIN.
func TestUnseenEarlierTableIsReportedOnce(t *testing.T) {
	captureSeams(t)
	filterHeld = func() (bool, error) { return false, errFilterUnseen }
	if err := SetPeers(nil, nil); !errors.Is(err, errFilterUnseen) {
		t.Errorf("the first SetPeers = %v, want %v", err, errFilterUnseen)
	}
	if err := SetPeers(nil, nil); err != nil {
		t.Errorf("the second SetPeers = %v, want nil", err)
	}
}

// TestFailedReadOfEarlierRoutesIsKept fails the read of the earlier routes once.
//
// VALIDATES: the failure is kept until a later publication reads them.
// PREVENTS: the doctor finding nothing wrong while the routes of an earlier
// process can still steer packets.
func TestFailedReadOfEarlierRoutesIsKept(t *testing.T) {
	captureSeams(t)
	listRoutes = func() ([]Peer, error) { return nil, errKernelRefused }
	if err := SetPeers(nil, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the failed read", err)
	}
	if routesErr, _ := earlierRunFailures(); !errors.Is(routesErr, errKernelRefused) {
		t.Errorf("the failure kept for the doctor is %v, want the failed read", routesErr)
	}
	listRoutes = func() ([]Peer, error) { return nil, nil }
	if err := SetPeers(nil, nil); err != nil {
		t.Fatalf("the second SetPeers: %v", err)
	}
	routesErr, _ := earlierRunFailures()
	if routesErr != nil {
		t.Errorf("the doctor still gets %v after a good read", routesErr)
	}
}

// TestGTSMDoctorReportsWhatAnEarlierRunLeft fails the read of the earlier routes
// and the look at the earlier table, with no GTSM peer configured.
//
// VALIDATES: the registered check names both failures, and leaves out the one a
// process has for want of a right.
// PREVENTS: `show doctor` answering healthy after the daemon logged a warning
// that names it as the command to run.
func TestGTSMDoctorReportsWhatAnEarlierRunLeft(t *testing.T) {
	captureSeams(t)
	errLook := errors.New("nftables does not answer")
	listRoutes = func() ([]Peer, error) { return nil, errKernelRefused }
	filterHeld = func() (bool, error) { return false, errLook }
	if err := SetPeers(nil, nil); err == nil {
		t.Fatal("SetPeers = nil, want both failures")
	}
	check := registeredKernelStateCheck(t)
	diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 2 || !strings.Contains(diags[0].Message, errKernelRefused.Error()) || !strings.Contains(diags[1].Message, errLook.Error()) {
		t.Fatalf("diagnostics = %+v, want one for the routes and one for the table", diags)
	}

	listRoutes = func() ([]Peer, error) { return nil, nil }
	filterHeld = func() (bool, error) { return false, errFilterUnseen }
	if err := SetPeers(nil, nil); !errors.Is(err, errFilterUnseen) {
		t.Fatalf("SetPeers = %v, want %v", err, errFilterUnseen)
	}
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()}); len(diags) != 0 {
		t.Errorf("diagnostics = %+v, want none", diags)
	}
}

// TestGTSMDoctorReportsWhatARemovedBGPLeft withdraws the last peer, whose route
// the kernel keeps, and asks the doctor with a configuration that has no `bgp`.
//
// VALIDATES: the check names the route and the command that deletes it, and does
// not advise a restart, which starts no BGP.
// PREVENTS: `show doctor` answering healthy after the daemon logged a warning
// that names it as the command to run.
func TestGTSMDoctorReportsWhatARemovedBGPLeft(t *testing.T) {
	captureSeams(t)
	if err := SetPeers([]Peer{gtsmPeer()}, nil); err != nil {
		t.Fatalf("SetPeers: %v", err)
	}
	applyRoutes = func([]Peer, []Peer) error {
		return &routesLeftError{peers: []Peer{gtsmPeer()}, cause: errKernelRefused}
	}
	if err := SetPeers(nil, nil); !errors.Is(err, errKernelRefused) {
		t.Fatalf("SetPeers = %v, want the refused withdrawal", err)
	}

	diags := registeredKernelStateCheck(t).Check(diagnostic.DoctorCheckContext{Tree: config.NewTree()})
	const fix = "ip -4 route del 192.0.2.1/32 table main proto 249"
	if len(diags) != 1 || diags[0].Fix != fix || !strings.Contains(diags[0].Message, fix) {
		t.Fatalf("diagnostics = %+v, want one with the command %q", diags, fix)
	}
}

// TestQueuedRemovalOfAnEarlierTableSettles has a restore own the firewall when
// the first empty set claims the table of an earlier process.
//
// VALIDATES: the doctor says that the removal waits and advises no restart. It
// says nothing once the firewall applied the claim, and the next publication
// removes the empty table.
// PREVENTS: a finding that stays for the whole run after the rules are gone, and
// a restart in the middle of a restore.
func TestQueuedRemovalOfAnEarlierTableSettles(t *testing.T) {
	c := captureSeams(t)
	holdEarlierFilter(c)
	accept := publishFilter
	publishFilter = func(tables []firewall.Table) error {
		_ = accept(tables)
		return errFilterQueued
	}
	t.Cleanup(func() { firewall.StoreLastApplied(nil) })
	firewall.StoreLastApplied(nil)

	if err := SetPeers(nil, nil); !errors.Is(err, errFilterQueued) {
		t.Fatalf("SetPeers = %v, want %v", err, errFilterQueued)
	}
	check := registeredKernelStateCheck(t)
	diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()})
	if len(diags) != 1 || diags[0].Fix != "ze show doctor" {
		t.Fatalf("diagnostics during the restore = %+v, want one that says to look again", diags)
	}

	firewall.StoreLastApplied(c.tables[len(c.tables)-1]) // the restore ended
	if diags := check.Check(diagnostic.DoctorCheckContext{Tree: bgpTree()}); len(diags) != 0 {
		t.Errorf("diagnostics after the restore = %+v, want none", diags)
	}
	publishFilter = accept
	if err := SetPeers(nil, nil); err != nil {
		t.Fatalf("SetPeers after the restore: %v", err)
	}
	if last := c.tables[len(c.tables)-1]; last != nil {
		t.Errorf("the last ruleset is %v, want none", last)
	}
}

// restorableBackend is a firewall backend that a configuration restore can own.
type restorableBackend struct{}

func (restorableBackend) Apply([]firewall.Table) error                         { return nil }
func (restorableBackend) ListTables() ([]firewall.Table, error)                { return nil, nil }
func (restorableBackend) GetCounters(string) ([]firewall.ChainCounters, error) { return nil, nil }
func (restorableBackend) Close() error                                         { return nil }
func (restorableBackend) PrepareTableRestore(context.Context, []firewall.Table, []firewall.Table, string) (firewall.TableRestoreBackendPlan, error) {
	return nil, errors.New("this test prepares no restore")
}

// TestFilterQueuedByARestoreIsNotInForce publishes through the real firewall
// registry while a configuration restore owns its writer.
//
// VALIDATES: the publication answers errFilterQueued and stays unsettled, and it
// is settled once the firewall applied the rules, with no other publication.
// PREVENTS: Ze reporting the rules as installed while the kernel does not hold
// them, or the doctor reporting them missing for good.
func TestFilterQueuedByARestoreIsNotInForce(t *testing.T) {
	realPublish := publishFilter
	captureSeams(t)
	publishFilter = realPublish

	const backend = "gtsm-queued"
	if err := firewall.RegisterBackend(backend, func() (firewall.Backend, error) { return restorableBackend{}, nil }); err != nil {
		t.Fatal(err)
	}
	if err := firewall.LoadBackend(backend); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := firewall.RegisterTables(filterOwner, nil); err != nil {
			t.Error(err)
		}
		if err := firewall.CloseBackend(); err != nil {
			t.Error(err)
		}
		if err := firewall.UnregisterBackendForTest(backend); err != nil {
			t.Error(err)
		}
		firewall.StoreLastApplied(nil)
	})
	restore, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"gtsm-test-restore"}, backend)
	if err != nil {
		t.Fatal(err)
	}

	published := SetPeers([]Peer{gtsmPeer()}, nil)
	_, during := unsettledState()
	if err := restore.Settle(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(published, errFilterQueued) || !errors.Is(during, errFilterQueued) {
		t.Fatalf("during the restore SetPeers = %v and the state is %v, want %v", published, during, errFilterQueued)
	}
	if err := firewall.ApplyAll(); err != nil {
		t.Fatal(err)
	}
	if _, after := unsettledState(); after != nil {
		t.Errorf("the state is %v once the firewall applied the rules, want nil", after)
	}
}
