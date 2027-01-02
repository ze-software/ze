// Design: docs/research/vpp-deployment-reference.md -- VPP link hold behavior across process and manager lifetimes
// Related: link_hold.go -- LinkHold state machine and per-process lease tracking
// Related: link_hold_release.go -- parent-ordered release, terminal-down callbacks, and deny-ACL hooks

package vpp

import (
	"errors"
	"slices"
	"testing"

	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/config"
)

const (
	testLinkOwnerIface = "iface"
	testLinkOwnerPPPoE = "pppoe"
)

var (
	errTestVPPAdminRefused = errors.New("vpp refused sw_interface_set_flags")
	errTestDenyACLRefused  = errors.New("vpp refused deny acl removal")
)

func newTestLinkHold(t *testing.T, fn RaiseFunc) (*LinkHold, LinkOwner) {
	t.Helper()
	hold := NewLinkHold()
	t.Cleanup(func() {
		if err := hold.Close(); err != nil {
			t.Errorf("LinkHold.Close: %v", err)
		}
	})
	if fn == nil {
		fn = func(*Connector, WaitingLink) RaiseResult { return RaiseResult{Outcome: RaiseUp} }
	}
	owner, err := hold.RegisterLinkRaiser(testLinkOwnerIface, fn)
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	return hold, owner
}

// VALIDATES: LinkHold enforces the table of events: hold off lets links up
// immediately, hold on keeps unfiltered links down, SetDown cancels a waiting
// link, MarkFiltered plus ReleaseWaiting raises marked links, FlushMarks drops
// marks without touching waiting or raised links, NotifyRulesRefused fires
// terminal-down once, and waiting tunnels remove their deny ACL before raise.
// PREVENTS: links going admin up before firewall ACLs bind, stale marks
// surviving a flush, or duplicate interface/down notifications.
func TestLinkHoldKeepsAnUnfilteredLinkDown(t *testing.T) {
	var raised []uint32
	hold, owner := newTestLinkHold(t, func(_ *Connector, link WaitingLink) RaiseResult {
		raised = append(raised, link.SwIfIndex)
		return RaiseResult{Outcome: RaiseUp}
	})

	// Hold off: RequestUp lets the link up immediately and records it as raised.
	if hold.ShouldWait(1) {
		t.Fatal("ShouldWait(1) = true with hold off")
	}
	if hold.RequestUp(WaitingLink{SwIfIndex: 1, Name: "wan0", Owner: owner}) {
		t.Fatal("RequestUp held link 1 with hold off")
	}

	// Turn hold on: unfiltered links wait and suppress interface/down.
	hold.SetDesiredHold(true)
	if !hold.ShouldWait(2) {
		t.Fatal("ShouldWait(2) = false for unfiltered link")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 2, Name: "wan1", Owner: owner}) {
		t.Fatal("RequestUp let unfiltered link 2 up")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 3, Name: "wan2", Owner: owner}) {
		t.Fatal("RequestUp let unfiltered link 3 up")
	}
	waiting := hold.WaitingLinks(false)
	if len(waiting) != 2 || waiting[0].SwIfIndex != 2 || waiting[1].SwIfIndex != 3 {
		t.Fatalf("WaitingLinks(false) = %+v, want [2, 3]", waiting)
	}
	if !hold.HasPendingWaitingLinks(false) {
		t.Fatal("HasPendingWaitingLinks(false) = false while links 2 and 3 wait")
	}
	if !hold.HasWaitingLinks(false) {
		t.Fatal("HasWaitingLinks = false with 2 waiting links")
	}

	// SetDown cancels link 3 so a later apply does not raise it.
	hold.SetDown(3)
	if waiting := hold.WaitingLinks(false); len(waiting) != 1 || waiting[0].SwIfIndex != 2 {
		t.Fatalf("WaitingLinks(false) after SetDown(3) = %+v, want [2] only", waiting)
	}

	// Mark link 2 and release: only link 2 goes up.
	ticket := hold.TakeTicket()
	hold.MarkFiltered(ticket, []uint32{2, 3}, false)
	if hold.ShouldWait(2) {
		t.Fatal("ShouldWait(2) = true after MarkFiltered")
	}
	report := hold.ReleaseWaiting(nil, true)
	if len(report.Failures) != 0 {
		t.Fatalf("ReleaseWaiting failures = %+v", report.Failures)
	}
	if !slices.Equal(raised, []uint32{2}) {
		t.Fatalf("raised = %v, want [2]", raised)
	}
	if len(hold.WaitingLinks(false)) != 0 {
		t.Fatalf("WaitingLinks(false) after RaiseUp = %+v, want empty", hold.WaitingLinks(false))
	}

	// An already-marked link goes up immediately on RequestUp.
	if hold.RequestUp(WaitingLink{SwIfIndex: 3, Name: "wan2", Owner: owner}) {
		t.Fatal("RequestUp held already-marked link 3")
	}

	// FlushMarks drops all marks without dropping waiting links.
	hold.FlushMarks()
	if !hold.ShouldWait(2) {
		t.Fatal("ShouldWait(2) = false after FlushMarks")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 4, Name: "lan0", Owner: owner}) {
		t.Fatal("RequestUp let link 4 up after FlushMarks")
	}
	hold.FlushMarks()
	if !hold.HasWaitingLinks(false) {
		t.Fatal("FlushMarks dropped waiting link 4")
	}

	// NotifyRulesRefused emits terminal-down once per waiting link and ends suppression.
	var terminal []uint32
	unsub := hold.RegisterTerminalDownListener(func(link WaitingLink) {
		terminal = append(terminal, link.SwIfIndex)
	})
	defer unsub()
	hold.NotifyRulesRefused()
	hold.NotifyRulesRefused()
	if !slices.Equal(terminal, []uint32{4}) {
		t.Fatalf("terminal-down notifications = %v, want [4] once", terminal)
	}
	if !hold.HasWaitingLinks(false) || hold.HasPendingWaitingLinks(false) {
		t.Fatalf("after NotifyRulesRefused, HasWaitingLinks=%v HasPendingWaitingLinks=%v, want (true, false)",
			hold.HasWaitingLinks(false), hold.HasPendingWaitingLinks(false))
	}

	// Tunnel deny-ACL removal runs before raise; timeout/refusal keeps tunnel waiting.
	var denyRemoved []uint32
	denyErr := core.ErrReplyTimeout
	hold.startupHooks = func() []StartupLinkHold {
		return []StartupLinkHold{{
			BindDenyACL: func(*Connector, uint32) error { return nil },
			RemoveDenyACL: func(_ *Connector, idx uint32) error {
				denyRemoved = append(denyRemoved, idx)
				return denyErr
			},
			SweepDenyACLs: func(*Connector, map[uint32]bool) error { return nil },
		}}
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 5, Name: "ipip0", Owner: owner, NeedsDenyACL: true}) {
		t.Fatal("RequestUp let unfiltered tunnel 5 up")
	}
	t2 := hold.TakeTicket()
	hold.MarkFiltered(t2, []uint32{5}, false)
	fakeConn := NewConnector("/run/vpp/test.sock")

	// Timeout on RemoveDenyACL: no raise, no terminal-down (retryable).
	rTimeout := hold.ReleaseWaiting(fakeConn, true)
	if len(rTimeout.Failures) != 1 || rTimeout.Failures[0].Result.Outcome != RaiseNoAnswer {
		t.Fatalf("timeout deny-ACL release = %+v, want RaiseNoAnswer", rTimeout)
	}
	if !hold.HasPendingWaitingLinks(false) {
		t.Fatal("HasPendingWaitingLinks(false) = false after retryable deny-ACL timeout")
	}

	// Refusal on RemoveDenyACL: no raise, terminal-down fires once.
	denyErr = errTestDenyACLRefused
	rRefused := hold.ReleaseWaiting(fakeConn, true)
	if len(rRefused.Failures) != 1 || rRefused.Failures[0].Result.Outcome != RaiseRefused {
		t.Fatalf("refused deny-ACL release = %+v, want RaiseRefused", rRefused)
	}
	if !slices.Equal(terminal, []uint32{4, 5}) {
		t.Fatalf("terminal-down after deny-ACL refusal = %v, want [4 5]", terminal)
	}

	// Succeeding RemoveDenyACL lets tunnel 5 go up.
	denyErr = nil
	rOK := hold.ReleaseWaiting(fakeConn, true)
	if len(rOK.Failures) != 0 || len(rOK.Raised) != 1 || rOK.Raised[0].SwIfIndex != 5 {
		t.Fatalf("successful tunnel release = %+v, want link 5 raised", rOK)
	}
	if !slices.Equal(denyRemoved, []uint32{5, 5, 5}) {
		t.Fatalf("RemoveDenyACL calls = %v, want [5 5 5]", denyRemoved)
	}
}

// VALIDATES: AC-11 -- creating or deleting an interface between TakeTicket and
// MarkFiltered prevents the stale ticket from marking the reused index, and
// OnCreated/OnDeleted after a mark drop the prior mark immediately.
// PREVENTS: a filtered mark transferring from a deleted interface to a newly
// created interface that reused the same sw_if_index.
func TestLinkHoldForgetsAReusedIndex(t *testing.T) {
	hold, owner := newTestLinkHold(t, nil)
	hold.SetDesiredHold(true)

	// Case 1: delete + create between TakeTicket and MarkFiltered.
	ticket := hold.TakeTicket()
	hold.OnDeleted(10)
	hold.OnCreated(10)
	if !hold.RequestUp(WaitingLink{SwIfIndex: 10, Name: "new10", Owner: owner}) {
		t.Fatal("RequestUp let newly created link 10 up before mark")
	}
	hold.MarkFiltered(ticket, []uint32{10}, false)
	if !hold.ShouldWait(10) {
		t.Fatal("stale ticket marked index 10 reused after TakeTicket")
	}
	if report := hold.ReleaseWaiting(nil, true); len(report.Raised) != 0 {
		t.Fatalf("stale ticket released reused index 10: %+v", report)
	}

	// Case 2: delete only between TakeTicket and MarkFiltered.
	ticket2 := hold.TakeTicket()
	hold.OnDeleted(11)
	hold.MarkFiltered(ticket2, []uint32{11}, false)
	if !hold.ShouldWait(11) {
		t.Fatal("stale ticket marked index 11 deleted after TakeTicket")
	}

	// Case 3: fresh ticket marks index 10 and raises it.
	fresh := hold.TakeTicket()
	hold.MarkFiltered(fresh, []uint32{10}, false)
	if hold.ShouldWait(10) {
		t.Fatal("fresh ticket failed to mark index 10")
	}
	report := hold.ReleaseWaiting(nil, true)
	if len(report.Raised) != 1 || report.Raised[0].SwIfIndex != 10 {
		t.Fatalf("fresh ticket release = %+v, want [10]", report)
	}

	// Case 4: OnDeleted then OnCreated drops an existing mark on index 10.
	hold.OnDeleted(10)
	if !hold.ShouldWait(10) {
		t.Fatal("OnDeleted did not drop filtered mark on index 10")
	}
	hold.MarkFiltered(hold.TakeTicket(), []uint32{10}, false)
	hold.OnCreated(10)
	if !hold.ShouldWait(10) {
		t.Fatal("OnCreated did not drop filtered mark on index 10")
	}
}

// VALIDATES: marks and waiting links stay when the same VPP process reconnects,
// end when another process or an unidentifiable process connects, and
// DataplaneRestarted always returns the same verdict as OnConnected.
// PREVENTS: stale marks surviving a VPP restart, waiting links being lost on a
// same-process reconnect, or ifacevpp disagreeing with LinkHold on whether VPP
// restarted.
func TestLinkHoldOfAnotherProcess(t *testing.T) {
	hold, owner := newTestLinkHold(t, nil)
	hold.SetDesiredHold(true)

	// Before any connection, DataplaneRestarted fails closed (true).
	if !hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = false before first connection")
	}

	// First connection to process A.
	descA1 := &peerTestDescriptor{identity: processIdentity{device: 7, inode: 1001}}
	leaseA1 := equalityLease(t, descA1, 1, 1)
	if restarted := hold.OnConnected(leaseA1); restarted {
		t.Fatal("first OnConnected(leaseA1) reported restarted=true")
	}
	if hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = true after first identified connection")
	}

	// Establish a mark on 1 and a waiting link on 2.
	ticketA := hold.TakeTicket()
	hold.MarkFiltered(ticketA, []uint32{1}, false)
	if !hold.RequestUp(WaitingLink{SwIfIndex: 2, Name: "wan1", Owner: owner}) {
		t.Fatal("link 2 did not wait")
	}

	// Reconnect to the SAME process A (different connector/generation, same pidfs identity).
	descA2 := &peerTestDescriptor{identity: processIdentity{device: 7, inode: 1001}}
	leaseA2 := equalityLease(t, descA2, 2, 5)
	if restarted := hold.OnConnected(leaseA2); restarted {
		t.Fatal("same-process OnConnected reported restarted=true")
	}
	if hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = true after same-process reconnect")
	}
	if hold.ShouldWait(1) {
		t.Fatal("mark on link 1 was lost across same-process reconnect")
	}
	if !hold.HasWaitingLinks(false) {
		t.Fatal("waiting link 2 was lost across same-process reconnect")
	}

	// Connect to a DIFFERENT process B: drops marks, waiting links, and invalidates ticketA.
	descB1 := &peerTestDescriptor{identity: processIdentity{device: 7, inode: 2002}}
	leaseB1 := equalityLease(t, descB1, 3, 1)
	if restarted := hold.OnConnected(leaseB1); !restarted {
		t.Fatal("new-process OnConnected reported restarted=false")
	}
	if !hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = false after new-process connect")
	}
	if !hold.ShouldWait(1) {
		t.Fatal("mark on link 1 survived VPP restart")
	}
	if hold.HasWaitingLinks(false) {
		t.Fatal("waiting link 2 survived VPP restart")
	}
	hold.MarkFiltered(ticketA, []uint32{1}, false)
	if !hold.ShouldWait(1) {
		t.Fatal("ticket from process A marked link 1 on process B")
	}

	// Establish state on process B, then connect with an unidentifiable (nil) lease.
	hold.MarkFiltered(hold.TakeTicket(), []uint32{3}, false)
	if !hold.RequestUp(WaitingLink{SwIfIndex: 4, Name: "lan0", Owner: owner}) {
		t.Fatal("link 4 did not wait on process B")
	}
	if restarted := hold.OnConnected(nil); !restarted {
		t.Fatal("OnConnected(nil) reported restarted=false")
	}
	if !hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = false after unidentified connection")
	}
	if !hold.ShouldWait(3) || hold.HasWaitingLinks(false) {
		t.Fatal("marks or waiting links survived an unidentified connection")
	}

	// Connecting with a valid lease after an unidentified connection still counts as restarted.
	descC1 := &peerTestDescriptor{identity: processIdentity{device: 7, inode: 3003}}
	leaseC1 := equalityLease(t, descC1, 4, 1)
	if restarted := hold.OnConnected(leaseC1); !restarted {
		t.Fatal("OnConnected(leaseC1) after nil lease reported restarted=false")
	}
	if !hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = false after recovery from unidentified connection")
	}

	// A second connection to process C proves same process again.
	descC2 := &peerTestDescriptor{identity: processIdentity{device: 7, inode: 3003}}
	leaseC2 := equalityLease(t, descC2, 5, 2)
	if restarted := hold.OnConnected(leaseC2); restarted {
		t.Fatal("same-process OnConnected(leaseC2) reported restarted=true")
	}
	if hold.DataplaneRestarted() {
		t.Fatal("DataplaneRestarted = true after same-process connect to C")
	}
}

// VALIDATES: AC-9 -- LinkHold outlives vppLifecycle manager replacements over
// the same external VPP process across all three transitions: hold on before
// and after, hold turned off (releasing waiting links with deny ACL removed),
// and hold turned on (keeping already-up links up while holding new ones).
// PREVENTS: waiting links or marks being discarded when a commit replaces
// VPPManager on an external VPP.
func TestLinkHoldOutlivesItsManager(t *testing.T) {
	noopDeny := &StartupLinkHold{
		BindDenyACL:   func(*Connector, uint32) error { return nil },
		RemoveDenyACL: func(*Connector, uint32) error { return nil },
		SweepDenyACLs: func(*Connector, map[uint32]bool) error { return nil },
	}
	aclFeature, err := newStartupFeature("fw-acl", StartupFeature{
		Plugin:   "acl_plugin.so",
		Enabled:  func(*config.Tree) (bool, error) { return true, nil },
		LinkHold: noopDeny,
	})
	if err != nil {
		t.Fatal(err)
	}
	policerFeature, err := newStartupFeature("fw-policer", StartupFeature{
		Plugin:  "policer_plugin.so",
		Enabled: func(*config.Tree) (bool, error) { return true, nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	var raised []uint32
	var denyRemoved []uint32
	hold, owner := newTestLinkHold(t, func(_ *Connector, link WaitingLink) RaiseResult {
		raised = append(raised, link.SwIfIndex)
		return RaiseResult{Outcome: RaiseUp}
	})
	hold.startupHooks = func() []StartupLinkHold {
		return []StartupLinkHold{{
			BindDenyACL:   func(*Connector, uint32) error { return nil },
			RemoveDenyACL: func(_ *Connector, idx uint32) error { denyRemoved = append(denyRemoved, idx); return nil },
			SweepDenyACLs: func(*Connector, map[uint32]bool) error { return nil },
		}}
	}

	runtime, runs := startupLifecycleTestRuntime(t)
	runtime.linkHold = hold
	sameID := processIdentity{device: 9, inode: 4004}
	connectSame := func(gen uint64) {
		t.Helper()
		lease := equalityLease(t, &peerTestDescriptor{identity: sameID}, 10+gen, gen)
		if restarted := hold.OnConnected(lease); restarted {
			t.Fatalf("connect gen %d: same external VPP reported restarted", gen)
		}
	}

	// Start manager 1 with hold ON (acl + policer).
	if err := runtime.Install(startupNeedSettings(aclFeature, policerFeature)); err != nil {
		t.Fatal(err)
	}
	started := startupLifecycleCall(runtime.Start)
	run1 := <-runs
	connectSame(1)
	run1.ready <- nil
	if err := <-started; err != nil {
		t.Fatal(err)
	}
	if !hold.DesiredHold() {
		t.Fatal("DesiredHold = false after start with holding feature")
	}

	// Mark link 1, hold link 2 and tunnel 3.
	hold.MarkFiltered(hold.TakeTicket(), []uint32{1}, false)
	if !hold.RequestUp(WaitingLink{SwIfIndex: 2, Name: "wan0", Owner: owner}) {
		t.Fatal("link 2 did not wait")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 3, Name: "ipip0", Owner: owner, NeedsDenyACL: true}) {
		t.Fatal("tunnel 3 did not wait")
	}

	// Transition A: hold ON before and after (removing policer replaces manager).
	installedA := startupLifecycleCall(func() error {
		return runtime.Install(startupNeedSettings(aclFeature))
	})
	run2 := <-runs
	<-run1.stopped
	connectSame(2)
	run2.ready <- nil
	if err := <-installedA; err != nil {
		t.Fatal(err)
	}
	if !hold.DesiredHold() {
		t.Fatal("DesiredHold = false while holding feature stays enabled")
	}
	if hold.ShouldWait(1) {
		t.Fatal("mark on link 1 lost across manager replacement")
	}
	if len(hold.WaitingLinks(false)) != 2 {
		t.Fatalf("waiting links after manager replacement = %+v, want 2", hold.WaitingLinks(false))
	}

	// Transition B: hold turned OFF (removing firewall replaces manager); waiting
	// links survive so ReleaseWaiting(conn, false) removes deny ACL and raises them.
	installedB := startupLifecycleCall(func() error {
		return runtime.Install(startupNeedSettings())
	})
	run3 := <-runs
	<-run2.stopped
	connectSame(3)
	run3.ready <- nil
	if err := <-installedB; err != nil {
		t.Fatal(err)
	}
	if hold.DesiredHold() {
		t.Fatal("DesiredHold = true after removing holding feature")
	}
	fakeConn := NewConnector("/run/vpp/test.sock")
	report := hold.ReleaseWaiting(fakeConn, false)
	if len(report.Failures) != 0 {
		t.Fatalf("release after hold off failed: %+v", report.Failures)
	}
	if !slices.Equal(denyRemoved, []uint32{3}) {
		t.Fatalf("deny ACL removed = %v, want [3]", denyRemoved)
	}
	if !slices.Equal(raised, []uint32{2, 3}) {
		t.Fatalf("raised after hold off = %v, want [2 3]", raised)
	}

	// Transition C: hold turned ON in same process; link 2 (already up) stays up,
	// no link is marked, and a new link 4 waits.
	installedC := startupLifecycleCall(func() error {
		return runtime.Install(startupNeedSettings(aclFeature))
	})
	run4 := <-runs
	<-run3.stopped
	connectSame(4)
	run4.ready <- nil
	if err := <-installedC; err != nil {
		t.Fatal(err)
	}
	if !hold.DesiredHold() {
		t.Fatal("DesiredHold = false after re-enabling holding feature")
	}
	if !hold.ShouldWait(1) || !hold.ShouldWait(2) {
		t.Fatal("stale marks existed after hold turned back on")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 4, Name: "lan0", Owner: owner}) {
		t.Fatal("new link 4 did not wait after hold turned back on")
	}
}

// VALIDATES: AC-4 -- every row of "Links of an open commit":
// (1) interface created during commit waits until commit firewall apply or end;
// (2) link down before commit and set up during commit waits even if marked;
// (3) link up before commit taken down and up (MTU change) goes up immediately;
// (4) link already waiting before commit is raised by any non-commit pass;
// (5) runtime link outside commit (PPPoE session) wakes and goes up meanwhile.
// PREVENTS: a pass of another owner during an open commit marking, raising, or
// publishing interface/down for a new commit link, or blocking a PPPoE session.
func TestLinksOfAnOpenCommitWait(t *testing.T) {
	var raised []uint32
	hold, ifaceOwner := newTestLinkHold(t, func(_ *Connector, link WaitingLink) RaiseResult {
		raised = append(raised, link.SwIfIndex)
		return RaiseResult{Outcome: RaiseUp}
	})
	pppoeOwner, err := hold.RegisterLinkRaiser(testLinkOwnerPPPoE, func(_ *Connector, link WaitingLink) RaiseResult {
		raised = append(raised, link.SwIfIndex)
		return RaiseResult{Outcome: RaiseUp}
	})
	if err != nil {
		t.Fatal(err)
	}
	wakeCh, unsubWake := hold.SubscribeWake()
	defer unsubWake()
	var terminal []uint32
	unsubDown := hold.RegisterTerminalDownListener(func(link WaitingLink) {
		terminal = append(terminal, link.SwIfIndex)
	})
	defer unsubDown()

	hold.SetDesiredHold(true)

	// Pre-commit state:
	// - link 10: marked and UP before commit (for MTU down/up test)
	// - link 11: marked and DOWN before commit (commit will set it up)
	// - link 12: already waiting before commit (not marked yet)
	hold.MarkFiltered(hold.TakeTicket(), []uint32{10, 11}, false)
	if hold.RequestUp(WaitingLink{SwIfIndex: 10, Name: "up10", Owner: ifaceOwner}) {
		t.Fatal("pre-commit marked link 10 was held")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 12, Name: "prewait12", Owner: ifaceOwner}) {
		t.Fatal("pre-commit unfiltered link 12 was not held")
	}

	// Open commit begins.
	hold.BeginOpenCommit()

	// Row 1: interface 13 created during open commit.
	hold.OnCreated(13)
	// Another owner's pass binds 13 even BEFORE RequestUp: must not mark it.
	hold.MarkFiltered(hold.TakeTicket(), []uint32{13}, false)
	if !hold.ShouldWait(13) {
		t.Fatal("non-commit pass marked open-commit created link 13 before RequestUp")
	}
	if !hold.RequestUp(WaitingLink{SwIfIndex: 13, Name: "new13", Owner: ifaceOwner}) {
		t.Fatal("open-commit created link 13 went up immediately")
	}

	// Row 2: link 11 was down before commit (though marked); commit sets it up -> waits.
	if !hold.RequestUp(WaitingLink{SwIfIndex: 11, Name: "down11", Owner: ifaceOwner}) {
		t.Fatal("link 11 (down before commit) went up without waiting for commit firewall")
	}

	// Row 3: link 10 was up before commit; MTU change takes it down and up -> goes up now.
	hold.SetDown(10)
	if hold.RequestUp(WaitingLink{SwIfIndex: 10, Name: "up10", Owner: ifaceOwner}) {
		t.Fatal("MTU down/up on already-up link 10 was held by open commit")
	}

	// Row 5: PPPoE session 14 comes up during the open commit -> NOT an open-commit link, wakes.
	hold.OnCreatedOutsideCommit(14)
	if !hold.RequestUp(WaitingLink{SwIfIndex: 14, Name: "pppoe14", Owner: pppoeOwner, OutsideCommit: true}) {
		t.Fatal("unfiltered PPPoE session 14 was not held")
	}
	select {
	case <-wakeCh:
	default:
		t.Fatal("PPPoE session 14 did not wake filter subscriber")
	}

	// WaitingLinks(excludeOpenCommit=true) sees only pre-existing 12 and PPPoE 14.
	nonCommit := hold.WaitingLinks(true)
	if len(nonCommit) != 2 || nonCommit[0].SwIfIndex != 12 || nonCommit[1].SwIfIndex != 14 {
		t.Fatalf("non-commit waiting links = %+v, want [12 14]", nonCommit)
	}

	// A refusal from another owner's pass publishes nothing for open-commit links 11 and 13.
	hold.NotifyRulesRefused()
	if !slices.Equal(terminal, []uint32{12, 14}) {
		t.Fatalf("terminal-down during open commit = %v, want [12 14] only", terminal)
	}
	waitingAll := hold.WaitingLinks(false)
	var waitingIDs []uint32
	for _, w := range waitingAll {
		waitingIDs = append(waitingIDs, w.SwIfIndex)
	}
	if !slices.Contains(waitingIDs, 11) || !slices.Contains(waitingIDs, 13) || !hold.HasPendingWaitingLinks(false) {
		t.Fatalf("open-commit links 11 and 13 lost pending waiting state after another owner's refusal: waiting=%v", waitingIDs)
	}

	// Non-commit pass succeeds for [11, 12, 13, 14]: raises ONLY 12 and 14.
	hold.MarkFiltered(hold.TakeTicket(), []uint32{11, 12, 13, 14}, false)
	report := hold.ReleaseWaiting(nil, true)
	if len(report.Failures) != 0 {
		t.Fatalf("non-commit release failures = %+v", report.Failures)
	}
	if !slices.Equal(raised, []uint32{12, 14}) {
		t.Fatalf("non-commit pass raised = %v, want [12 14]", raised)
	}

	// Commit's own firewall apply (isCommitApply=true) marks and raises link 13.
	hold.MarkFiltered(hold.TakeTicket(), []uint32{13}, true)
	reportCommit := hold.ReleaseWaiting(nil, true)
	if len(reportCommit.Raised) != 1 || reportCommit.Raised[0].SwIfIndex != 13 {
		t.Fatalf("commit firewall apply raised = %+v, want [13]", reportCommit.Raised)
	}

	// Link 11 still waits until EndOpenCommit (e.g., interface-only commit or commit end).
	if !hold.HasWaitingLinks(false) {
		t.Fatal("link 11 should still wait before EndOpenCommit")
	}
	if hold.HasWaitingLinks(true) {
		t.Fatal("open-commit link 11 was counted as non-commit waiting")
	}
	hold.EndOpenCommit()
	if !hold.HasWaitingLinks(true) {
		t.Fatal("link 11 did not leave open-commit set on EndOpenCommit")
	}
	hold.MarkFiltered(hold.TakeTicket(), []uint32{11}, false)
	reportEnd := hold.ReleaseWaiting(nil, true)
	if len(reportEnd.Raised) != 1 || reportEnd.Raised[0].SwIfIndex != 11 {
		t.Fatalf("post-commit release raised = %+v, want [11]", reportEnd.Raised)
	}
}

// VALIDATES: AC-17 -- parents are raised before VLAN sub-interfaces; a refused
// parent skips its VLAN, notifies terminal-down once for both, and lets
// unrelated links go up; an unanswered parent skips its VLAN without
// terminal-down; a refused VLAN leaves its parent up and retries on the next
// pass.
// PREVENTS: VPP rejecting VLAN admin-up because its parent was raised later,
// or one refused link stalling unrelated links.
func TestLinkHoldRaisesAParentFirst(t *testing.T) {
	outcomes := make(map[uint32]RaiseResult)
	var order []uint32
	hold, owner := newTestLinkHold(t, func(_ *Connector, link WaitingLink) RaiseResult {
		order = append(order, link.SwIfIndex)
		if res, ok := outcomes[link.SwIfIndex]; ok {
			return res
		}
		return RaiseResult{Outcome: RaiseUp}
	})
	var terminal []uint32
	unsub := hold.RegisterTerminalDownListener(func(link WaitingLink) {
		terminal = append(terminal, link.SwIfIndex)
	})
	defer unsub()

	hold.SetDesiredHold(true)

	// Give the VLAN a LOWER sw_if_index than its parent to prove ordering uses
	// HasParent, not index order.
	vlan := WaitingLink{SwIfIndex: 2, Name: "wan0.100", Owner: owner, ParentSwIfIndex: 10, HasParent: true}
	parent := WaitingLink{SwIfIndex: 10, Name: "wan0", Owner: owner}
	other := WaitingLink{SwIfIndex: 20, Name: "lan0", Owner: owner}

	// Sub-case 1: parent unanswered -> VLAN skipped, other goes up, NO terminal-down.
	hold.RequestUp(vlan)
	hold.RequestUp(parent)
	hold.RequestUp(other)
	hold.MarkFiltered(hold.TakeTicket(), []uint32{2, 10, 20}, false)
	outcomes[10] = RaiseResult{Outcome: RaiseNoAnswer, Err: core.ErrReplyTimeout}

	r1 := hold.ReleaseWaiting(nil, true)
	if !slices.Equal(order, []uint32{10, 20}) {
		t.Fatalf("attempt order with unanswered parent = %v, want [10 20] (VLAN 2 skipped)", order)
	}
	if len(r1.Raised) != 1 || r1.Raised[0].SwIfIndex != 20 {
		t.Fatalf("raised with unanswered parent = %+v, want [20]", r1.Raised)
	}
	if len(terminal) != 0 {
		t.Fatalf("terminal-down after unanswered parent = %v, want empty", terminal)
	}

	// Sub-case 2: parent refused -> VLAN skipped, terminal-down fires once for both 10 and 2.
	order = nil
	outcomes[10] = RaiseResult{Outcome: RaiseRefused, Err: errTestVPPAdminRefused}
	r2 := hold.ReleaseWaiting(nil, true)
	if !slices.Equal(order, []uint32{10}) {
		t.Fatalf("attempt order with refused parent = %v, want [10]", order)
	}
	if len(r2.Failures) != 1 || r2.Failures[0].Link.SwIfIndex != 10 {
		t.Fatalf("failures with refused parent = %+v, want [10]", r2.Failures)
	}
	if !slices.Equal(terminal, []uint32{10, 2}) {
		t.Fatalf("terminal-down after refused parent = %v, want [10 2]", terminal)
	}
	// Repeating the refusal emits no duplicate terminal-down.
	hold.ReleaseWaiting(nil, true)
	if !slices.Equal(terminal, []uint32{10, 2}) {
		t.Fatalf("duplicate terminal-down emitted: %v", terminal)
	}

	// Sub-case 3: parent now succeeds, VLAN is refused -> parent up, VLAN stays waiting.
	order = nil
	delete(outcomes, 10)
	outcomes[2] = RaiseResult{Outcome: RaiseRefused, Err: errTestVPPAdminRefused}
	r3 := hold.ReleaseWaiting(nil, true)
	if !slices.Equal(order, []uint32{10, 2}) {
		t.Fatalf("parent-before-VLAN order = %v, want [10 2]", order)
	}
	if len(r3.Raised) != 1 || r3.Raised[0].SwIfIndex != 10 {
		t.Fatalf("raised = %+v, want [10]", r3.Raised)
	}
	if len(r3.Failures) != 1 || r3.Failures[0].Link.SwIfIndex != 2 {
		t.Fatalf("failures = %+v, want [2]", r3.Failures)
	}

	// Sub-case 4: next pass retries VLAN and succeeds.
	order = nil
	delete(outcomes, 2)
	r4 := hold.ReleaseWaiting(nil, true)
	if !slices.Equal(order, []uint32{2}) || len(r4.Raised) != 1 || r4.Raised[0].SwIfIndex != 2 {
		t.Fatalf("VLAN retry = order %v, report %+v, want [2] raised", order, r4)
	}
	if hold.HasWaitingLinks(false) {
		t.Fatal("waiting links remained after final retry succeeded")
	}
}

// VALIDATES: R-3 -- ReleaseWaiting invokes RaiseFunc and terminal-down
// listeners outside LinkHold.mu, and a link that closes (SetDown/OnDeleted)
// during its raise is neither marked raised nor notified terminal-down.
// PREVENTS: a lock cycle between LinkHold and a PPPoE session or interface
// monitor, and a closed session staying recorded as raised.
func TestRaiseRunsOutsideTheLockOfTheHold(t *testing.T) {
	var hold *LinkHold
	var owner LinkOwner
	var err error
	hold = NewLinkHold()
	t.Cleanup(func() {
		if closeErr := hold.Close(); closeErr != nil {
			t.Errorf("LinkHold.Close: %v", closeErr)
		}
	})

	owner, err = hold.RegisterLinkRaiser(testLinkOwnerPPPoE, func(_ *Connector, link WaitingLink) RaiseResult {
		// Acquiring LinkHold methods from inside RaiseFunc deadlocks immediately
		// if ReleaseWaiting holds h.mu across the callback.
		_ = hold.ShouldWait(link.SwIfIndex)
		if link.SwIfIndex == 7 {
			hold.SetDown(7)
			return RaiseResult{Outcome: RaiseUp}
		}
		return RaiseResult{Outcome: RaiseRefused, Err: errTestVPPAdminRefused}
	})
	if err != nil {
		t.Fatal(err)
	}

	listenerCheckedHold := false
	unsub := hold.RegisterTerminalDownListener(func(link WaitingLink) {
		// Calling back into LinkHold from a terminal-down listener must not deadlock.
		if hold.HasPendingWaitingLinks(false) {
			t.Errorf("HasPendingWaitingLinks(false) = true inside terminal-down listener for link %d", link.SwIfIndex)
		}
		listenerCheckedHold = true
	})
	defer unsub()

	hold.SetDesiredHold(true)
	hold.RequestUp(WaitingLink{SwIfIndex: 7, Name: "pppoe7", Owner: owner, OutsideCommit: true})
	hold.RequestUp(WaitingLink{SwIfIndex: 8, Name: "pppoe8", Owner: owner, OutsideCommit: true})
	hold.MarkFiltered(hold.TakeTicket(), []uint32{7, 8}, false)

	report := hold.ReleaseWaiting(nil, true)
	if len(report.Raised) != 0 {
		t.Fatalf("session 7 closed during raise was reported raised: %+v", report.Raised)
	}
	if len(report.Failures) != 1 || report.Failures[0].Link.SwIfIndex != 8 {
		t.Fatalf("failures = %+v, want only link 8", report.Failures)
	}
	if !listenerCheckedHold {
		t.Fatal("terminal-down listener did not run for link 8")
	}

	// Verify session 7 was NOT recorded as raised (so an open commit would not treat it as up).
	hold.BeginOpenCommit()
	if !hold.RequestUp(WaitingLink{SwIfIndex: 7, Name: "reused7", Owner: owner}) {
		t.Fatal("closed link 7 was still treated as up at commit start")
	}
	hold.EndOpenCommit()
}

// VALIDATES: spec-vpp-failure-lifecycle D-4, AC-43 (Phase 5) --
// LinkHold.HasPendingWaitingLinks(true) distinguishes waiting and unanswered
// links (stays pending) from VPP-refused terminalDown links (clears pending),
// while excluding open-commit links when requested.
// PREVENTS: a VPP refusal holding form-2 recovery open until deadline.
func TestLinkHoldHasPendingWaitingLinksRefusalVsWaiting(t *testing.T) {
	outcome := RaiseResult{Outcome: RaiseUp}
	hold, owner := newTestLinkHold(t, func(_ *Connector, _ WaitingLink) RaiseResult {
		return outcome
	})
	hold.SetDesiredHold(true)

	if hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) = true before any waiting link")
	}

	// Open-commit link is excluded by excludeOpenCommit=true.
	hold.BeginOpenCommit()
	hold.OnCreated(5)
	if !hold.RequestUp(WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner}) {
		t.Fatal("open-commit link 5 should wait")
	}
	if hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) counted open-commit link 5")
	}
	if !hold.HasPendingWaitingLinks(false) {
		t.Fatal("HasPendingWaitingLinks(false) = false for open-commit link 5")
	}
	hold.EndOpenCommit()
	if !hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) = false after EndOpenCommit")
	}

	// RaiseNoAnswer keeps link 5 pending.
	outcome = RaiseResult{Outcome: RaiseNoAnswer, Err: core.ErrReplyTimeout}
	hold.MarkFiltered(hold.TakeTicket(), []uint32{5}, false)
	hold.ReleaseWaiting(nil, true)
	if !hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) = false after RaiseNoAnswer")
	}

	// RaiseRefused marks terminalDown and clears HasPendingWaitingLinks.
	outcome = RaiseResult{Outcome: RaiseRefused, Err: errTestVPPAdminRefused}
	hold.ReleaseWaiting(nil, true)
	if hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) stayed true after RaiseRefused")
	}

	// NotifyRulesRefused also clears HasPendingWaitingLinks for newly waiting links.
	hold.OnCreated(6)
	hold.RequestUp(WaitingLink{SwIfIndex: 6, Name: "eth1", Owner: owner})
	if !hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) = false for waiting link 6")
	}
	hold.NotifyRulesRefused()
	if hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) stayed true after NotifyRulesRefused")
	}

	// Clean raise removes link 6 and leaves HasPendingWaitingLinks false.
	outcome = RaiseResult{Outcome: RaiseUp}
	hold.MarkFiltered(hold.TakeTicket(), []uint32{6}, false)
	hold.ReleaseWaiting(nil, true)
	if hold.HasPendingWaitingLinks(true) {
		t.Fatal("HasPendingWaitingLinks(true) = true after clean raise")
	}
}
