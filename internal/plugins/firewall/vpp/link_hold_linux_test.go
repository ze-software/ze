// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Links wait for their ACLs
// Related: link_hold_linux.go -- LinkHoldBackend implementation on *backend
// Related: deny_acl_linux.go -- waiting-tunnel deny-ACL callbacks and aclMu

//go:build linux

package firewallvpp

import (
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/adapter"
	govppacl "go.fd.io/govpp/binapi/acl"
	"go.fd.io/govpp/binapi/interface_types"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	testWanInputTag    = "ze/wan/input"
	testOperatorInTag  = "operator/in"
	testOperatorOutTag = "operator/out"
)

// lockedFakeOps wraps fakeOps with a mutex and implements both vppOps and
// denyACLOps so unit tests can drive concurrent reconcileWithOps and deny-ACL
// calls cleanly under -race.
type lockedFakeOps struct {
	*fakeOps
	mu            sync.Mutex
	onListDump    func(swIf interface_types.InterfaceIndex, call int)
	listDumpCalls int
}

func newLockedFakeOps(ifaces map[string]interface_types.InterfaceIndex) *lockedFakeOps {
	return &lockedFakeOps{fakeOps: newFakeOps(ifaces)}
}

func (l *lockedFakeOps) dumpInterfaces() ([]vppInterface, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeOps.dumpInterfaces()
}

func (l *lockedFakeOps) aclAddReplace(req *govppacl.ACLAddReplace) (uint32, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeOps.aclAddReplace(req)
}

func (l *lockedFakeOps) aclDel(aclIndex uint32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeOps.aclDel(aclIndex)
}

func (l *lockedFakeOps) aclDump() ([]aclDumpEntry, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeOps.aclDump()
}

func (l *lockedFakeOps) aclInterfaceListDump(swIfIndex interface_types.InterfaceIndex) (ifaceACLList, error) {
	l.mu.Lock()
	l.listDumpCalls++
	callNum := l.listDumpCalls
	hook := l.onListDump
	list, err := l.fakeOps.aclInterfaceListDump(swIfIndex)
	l.mu.Unlock()

	if hook != nil {
		hook(swIfIndex, callNum)
	}
	return list, err
}

func (l *lockedFakeOps) aclInterfaceListDumpAll() (map[interface_types.InterfaceIndex]ifaceACLList, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[interface_types.InterfaceIndex]ifaceACLList, len(l.ifaceLists))
	for swIf, binding := range l.ifaceLists {
		out[swIf] = ifaceACLList{
			nInput: binding.nInput,
			acls:   slices.Clone(binding.acls),
		}
	}
	return out, nil
}

func (l *lockedFakeOps) aclInterfaceSetACLList(swIfIndex interface_types.InterfaceIndex, nInput uint8, acls []uint32) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fakeOps.aclInterfaceSetACLList(swIfIndex, nInput, acls)
}

func (l *lockedFakeOps) close() {}

func (l *lockedFakeOps) binding(swIf interface_types.InterfaceIndex) ifaceACLList {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.ifaceLists[swIf]
	b.acls = slices.Clone(b.acls)
	return b
}

func (l *lockedFakeOps) aclsSnapshot() []aclDumpEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.existingACL)
}

func stubDenyACLOps(t *testing.T, ops denyACLOps) {
	t.Helper()
	prev := newDenyACLOps
	newDenyACLOps = func(conn *vppcomp.Connector) (denyACLOps, error) {
		if conn == nil {
			return nil, fmt.Errorf("firewall-vpp: %w", core.ErrNotConnected)
		}
		return ops, nil
	}
	t.Cleanup(func() { newDenyACLOps = prev })
}

func newTestLinkHold(t *testing.T) (*vppcomp.LinkHold, vppcomp.LinkOwner, *[]uint32, func(vppcomp.RaiseFunc)) {
	t.Helper()
	hold := vppcomp.NewLinkHold()
	hold.SetDesiredHold(true)
	var mu sync.Mutex
	var raised []uint32
	var raiseFn vppcomp.RaiseFunc = func(_ *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
		mu.Lock()
		raised = append(raised, link.SwIfIndex)
		mu.Unlock()
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	}
	owner, err := hold.RegisterLinkRaiser("test-iface", func(conn *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
		mu.Lock()
		fn := raiseFn
		mu.Unlock()
		return fn(conn, link)
	})
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}
	setRaise := func(fn vppcomp.RaiseFunc) {
		mu.Lock()
		raiseFn = fn
		mu.Unlock()
	}
	return hold, owner, &raised, setRaise
}

func newLinkHoldTestBackend(hold *vppcomp.LinkHold, conn *vppcomp.Connector) *backend {
	b := newOpsBackend()
	b.hold = hold
	b.connector = func() *vppcomp.Connector { return conn }
	return b
}

// VALIDATES: AC-1 -- an apply that fails in any step (plan, interface dump,
// ACL discovery, binding read, ACL write, ACL bind, NAT write, or replaced
// removal) records no bound interfaces and marks nothing; only a pass that
// succeeds in every step marks the interfaces it bound, and mayMark=false marks
// nothing.
// PREVENTS: a failed or non-marking pass releasing waiting VPP links before
// every rule, limit, and NAT object is in VPP.
func TestApplyMarksOnlyWhatItBound(t *testing.T) {
	type failCase struct {
		name  string
		setup func(ops *fakeOps) []firewall.Table
	}
	cases := []failCase{
		{
			name: "planLimits",
			setup: func(_ *fakeOps) []firewall.Table {
				tbl := inputTable(sshTerm(1_000_000))
				tbl[0].Chains[0].Policy = firewall.PolicyAccept
				return tbl
			},
		},
		{
			name: "planACLs",
			setup: func(_ *fakeOps) []firewall.Table {
				return []firewall.Table{{
					Name:   "bad",
					Family: firewall.FamilyARP,
					Chains: []firewall.Chain{{Name: "in", IsBase: true, Type: firewall.ChainFilter, Hook: firewall.HookInput, Policy: firewall.PolicyDrop}},
				}}
			},
		},
		{
			name: "planNAT",
			setup: func(_ *fakeOps) []firewall.Table {
				return []firewall.Table{{
					Name:   "nat",
					Family: firewall.FamilyIP6,
					Chains: []firewall.Chain{{
						Name: "post", IsBase: true, Type: firewall.ChainNAT, Hook: firewall.HookPostrouting, Policy: firewall.PolicyAccept,
						Terms: []firewall.Term{{Name: "m", Actions: []firewall.Action{firewall.Masquerade{}}}},
					}},
				}}
			},
		},
		{
			name: "dumpInterfaces",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.dumpErr = errors.New("dump failed")
				return oneChainTable()
			},
		},
		{
			name: "discoverACLs",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.aclDumpErr = errors.New("acl dump failed")
				return oneChainTable()
			},
		},
		{
			name: "readACLBindings",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.listFailOn[5] = errors.New("list dump failed")
				return oneChainTable()
			},
		},
		{
			name: "programACLs",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.addFailOn[testWanInputTag] = errors.New("add ACL failed")
				return oneChainTable()
			},
		},
		{
			name: "bindACLs",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.bindFailOn[5] = errors.New("bind ACL failed")
				return oneChainTable()
			},
		},
		{
			name: "writeNAT",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.natStaticFailOn[natOutsideRecordTag] = errors.New("nat write failed")
				return natMasqueradeTable()
			},
		},
		{
			name: "removeReplaced",
			setup: func(ops *fakeOps) []firewall.Table {
				ops.existingACL = []aclDumpEntry{{Index: 99, Tag: "ze/stale/input"}}
				ops.delFailOn[99] = errors.New("delete stale failed")
				return oneChainTable()
			},
		},
	}

	for _, tc := range cases {
		t.Run("fail_"+tc.name, func(t *testing.T) {
			hold, owner, raised, _ := newTestLinkHold(t)
			if !hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner}) {
				t.Fatal("eth0 should wait while unfiltered")
			}
			b := newLinkHoldTestBackend(hold, nil)
			ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
			desired := tc.setup(ops)

			ticket := b.PrepareLinkHoldApply()
			if err := applyWithOpsLocked(b, ops, desired); err == nil {
				t.Fatalf("expected failure in step %s", tc.name)
			}
			if len(b.lastBoundIndexes) != 0 {
				t.Fatalf("failed step %s recorded bound indexes %v", tc.name, b.lastBoundIndexes)
			}
			// Even if CompleteLinkHoldApply were called, nothing was recorded so nothing is marked.
			if err := b.CompleteLinkHoldApply(ticket, true, true); err != nil {
				t.Fatalf("CompleteLinkHoldApply: %v", err)
			}
			if len(*raised) != 0 {
				t.Fatalf("failed step %s raised links %v", tc.name, *raised)
			}
			if !hold.ShouldWait(5) {
				t.Fatalf("eth0 must still wait after failed step %s", tc.name)
			}
		})
	}

	t.Run("success_marks_only_bound_and_respects_ticket_and_mayMark", func(t *testing.T) {
		hold, owner, raised, _ := newTestLinkHold(t)
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner})
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 6, Name: "eth1", Owner: owner})
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 7, Name: "eth2", Owner: owner})

		b := newLinkHoldTestBackend(hold, nil)
		ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5, "eth1": 6})

		// mayMark=false marks nothing and raises nothing.
		ticket := b.PrepareLinkHoldApply()
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if !slices.Equal(b.lastBoundIndexes, []uint32{5, 6}) {
			t.Fatalf("lastBoundIndexes = %v, want [5 6]", b.lastBoundIndexes)
		}
		if err := b.CompleteLinkHoldApply(ticket, false, false); err != nil {
			t.Fatalf("CompleteLinkHoldApply(mayMark=false): %v", err)
		}
		if len(*raised) != 0 || !hold.ShouldWait(5) || !hold.ShouldWait(6) {
			t.Fatalf("mayMark=false released links: raised=%v", *raised)
		}

		// Mid-pass creation of index 6 invalidates it against the ticket; index 7 was not listed.
		ticket = b.PrepareLinkHoldApply()
		hold.OnCreated(6)
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 6, Name: "eth1", Owner: owner})
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if err := b.CompleteLinkHoldApply(ticket, true, true); err != nil {
			t.Fatalf("CompleteLinkHoldApply(mayMark=true): %v", err)
		}
		if !slices.Equal(*raised, []uint32{5}) {
			t.Fatalf("raised = %v, want [5] (6 was recreated after ticket, 7 was not listed)", *raised)
		}
		if hold.ShouldWait(5) {
			t.Fatal("eth0 (5) should be marked and raised")
		}
		if !hold.ShouldWait(6) {
			t.Fatal("eth1 (6) recreated after ticket must still wait")
		}
		if !hold.ShouldWait(7) {
			t.Fatal("eth2 (7) absent from VPP dump must still wait")
		}
	})
}

// VALIDATES: the firewall pass's ACL binding step and bindWaitingTunnelDenyACL
// share aclMu so neither overwrites the other's ACL binding when interleaved or
// run concurrently.
// PREVENTS: a lost waiting-tunnel deny ACL (allowing unfiltered tunnel traffic)
// or a lost firewall ACL when a tunnel is created during a firewall pass.
func TestDenyACLAndAPassShareOneLock(t *testing.T) {
	t.Run("bind_between_step1_read_and_step3_write", func(t *testing.T) {
		ops := newLockedFakeOps(map[string]interface_types.InterfaceIndex{"tun0": 7})
		ops.onListDump = func(swIf interface_types.InterfaceIndex, call int) {
			// Call 1 is readACLBindings (Step 1), before bindACLs takes aclMu.
			if call == 1 && swIf == 7 {
				if err := bindDenyACLWithOps(ops, 7); err != nil {
					t.Errorf("bindDenyACLWithOps between read and write: %v", err)
				}
			}
		}
		b := newOpsBackend()
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		denyIdx := findTagIndex(t, ops.aclsSnapshot(), denyACLTag)
		fwIdx := findTagIndex(t, ops.aclsSnapshot(), testWanInputTag)
		got := ops.binding(7)
		if got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, fwIdx}) {
			t.Fatalf("tun0 binding = %+v, want nInput=2 acls=[%d %d]", got, denyIdx, fwIdx)
		}
	})

	t.Run("bind_after_pass_preserves_firewall_acls", func(t *testing.T) {
		ops := newLockedFakeOps(map[string]interface_types.InterfaceIndex{"tun0": 7})
		b := newOpsBackend()
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if err := bindDenyACLWithOps(ops, 7); err != nil {
			t.Fatalf("bindDenyACLWithOps: %v", err)
		}
		denyIdx := findTagIndex(t, ops.aclsSnapshot(), denyACLTag)
		fwIdx := findTagIndex(t, ops.aclsSnapshot(), testWanInputTag)
		got := ops.binding(7)
		if got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, fwIdx}) {
			t.Fatalf("tun0 binding = %+v, want nInput=2 acls=[%d %d]", got, denyIdx, fwIdx)
		}
	})

	t.Run("concurrent_pass_and_deny_bind_never_lose_either", func(t *testing.T) {
		for iter := range 30 {
			ops := newLockedFakeOps(map[string]interface_types.InterfaceIndex{"tun0": 7})
			// Only enable overlap tracking once Step 1 readACLBindings has finished
			// (call 1 is readACLBindings, which does not hold aclMu; bindACLs and
			// bindDenyACLWithOps both hold aclMu across their dump+set pair).
			ops.onListDump = func(_ interface_types.InterfaceIndex, call int) {
				if call > 1 {
					runtime.Gosched()
				}
			}
			b := newOpsBackend()

			var wg sync.WaitGroup
			errCh := make(chan error, 2)
			wg.Add(2)
			go func() {
				defer wg.Done()
				errCh <- applyWithOpsLocked(b, ops, oneChainTable())
			}()
			go func() {
				defer wg.Done()
				errCh <- bindDenyACLWithOps(ops, 7)
			}()
			wg.Wait()
			close(errCh)
			for err := range errCh {
				if err != nil {
					t.Fatalf("iter %d: concurrent op failed: %v", iter, err)
				}
			}
			denyIdx := findTagIndex(t, ops.aclsSnapshot(), denyACLTag)
			fwIdx := findTagIndex(t, ops.aclsSnapshot(), testWanInputTag)
			got := ops.binding(7)
			if got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, fwIdx}) {
				t.Fatalf("iter %d: lost ACL under concurrency: binding=%+v, want nInput=2 acls=[%d %d]",
					iter, got, denyIdx, fwIdx)
			}
		}
	})
}

// VALIDATES: AC-9(b) -- waiting-tunnel deny ACLs are removed and swept using
// the VPP connector directly with no firewall plugin or backend running,
// leftover deny ACLs from an earlier Ze are deleted when the hold is off, and
// operator/foreign ACLs stay intact.
// PREVENTS: tunnels stuck with a deny-all ACL after the firewall leaves VPP,
// or operator ACLs being wiped when deny ACLs are removed.
func TestDenyACLGoesWithTheFirewall(t *testing.T) {
	ops := newLockedFakeOps(map[string]interface_types.InterfaceIndex{"tun0": 7, "tun1": 8, "eth0": 5})
	ops.existingACL = []aclDumpEntry{
		{Index: 100, Tag: testOperatorInTag},
		{Index: 200, Tag: testOperatorOutTag},
	}
	ops.ifaceLists[7] = ifaceACLList{nInput: 1, acls: []uint32{100, 200}}
	ops.ifaceLists[8] = ifaceACLList{nInput: 1, acls: []uint32{100}}
	ops.ifaceLists[5] = ifaceACLList{nInput: 1, acls: []uint32{100, 200}}

	stubDenyACLOps(t, ops)
	conn := &vppcomp.Connector{}

	// Invoke through ActiveLinkHold (the StartupLinkHold registered on firewall-acl)
	// with NO *backend instance created at all.
	hold := vppcomp.ActiveLinkHold()
	if err := hold.BindDenyACL(conn, 7); err != nil {
		t.Fatalf("BindDenyACL(7): %v", err)
	}
	if err := hold.BindDenyACL(conn, 8); err != nil {
		t.Fatalf("BindDenyACL(8): %v", err)
	}

	denyIdx := findTagIndex(t, ops.aclsSnapshot(), denyACLTag)
	if countTag(ops.aclsSnapshot(), denyACLTag) != 1 {
		t.Fatalf("expected one shared deny ACL, got %+v", ops.aclsSnapshot())
	}
	wantRules := []string{"deny ip4/0 ip4/0 proto 0", "deny ip6/0 ip6/0 proto 0"}
	for _, entry := range ops.aclsSnapshot() {
		if entry.Index == denyIdx {
			if got := describeRules(entry.Rules); !slices.Equal(got, wantRules) {
				t.Fatalf("deny ACL rules = %v, want %v", got, wantRules)
			}
		}
	}
	if got := ops.binding(7); got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, 100, 200}) {
		t.Fatalf("tun0 after bind = %+v, want nInput=2 acls=[%d 100 200]", got, denyIdx)
	}
	if got := ops.binding(8); got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, 100}) {
		t.Fatalf("tun1 after bind = %+v, want nInput=2 acls=[%d 100]", got, denyIdx)
	}

	// Removing from tun0 strips denyIdx and preserves operator ACLs 100/200,
	// while keeping the deny ACL object because tun1 still binds it.
	if err := hold.RemoveDenyACL(conn, 7); err != nil {
		t.Fatalf("RemoveDenyACL(7): %v", err)
	}
	if got := ops.binding(7); got.nInput != 1 || !slices.Equal(got.acls, []uint32{100, 200}) {
		t.Fatalf("tun0 after remove = %+v, want nInput=1 acls=[100 200]", got)
	}
	if countTag(ops.aclsSnapshot(), denyACLTag) != 1 {
		t.Fatalf("deny ACL deleted while tun1 still binds it: %+v", ops.aclsSnapshot())
	}

	// Simulate an additional leftover deny ACL left on eth0 by an earlier Ze.
	ops.mu.Lock()
	ops.existingACL = append(ops.existingACL, aclDumpEntry{Index: 55, Tag: denyACLTag})
	ops.ifaceLists[5] = ifaceACLList{nInput: 2, acls: []uint32{55, 100, 200}}
	ops.mu.Unlock()

	// Hold is off: SweepDenyACLs with empty keepWaiting removes every deny ACL
	// (both tun1's and eth0's leftover) and deletes both deny ACL objects while
	// preserving every operator ACL.
	if err := hold.SweepDenyACLs(conn, nil); err != nil {
		t.Fatalf("SweepDenyACLs(nil): %v", err)
	}
	if countTag(ops.aclsSnapshot(), denyACLTag) != 0 {
		t.Fatalf("deny ACLs survived sweep with hold off: %+v", ops.aclsSnapshot())
	}
	if got := ops.binding(8); got.nInput != 1 || !slices.Equal(got.acls, []uint32{100}) {
		t.Fatalf("tun1 after sweep = %+v, want nInput=1 acls=[100]", got)
	}
	if got := ops.binding(5); got.nInput != 1 || !slices.Equal(got.acls, []uint32{100, 200}) {
		t.Fatalf("eth0 after sweep = %+v, want nInput=1 acls=[100 200]", got)
	}
	if countTag(ops.aclsSnapshot(), testOperatorInTag) != 1 || countTag(ops.aclsSnapshot(), testOperatorOutTag) != 1 {
		t.Fatalf("operator ACLs modified by sweep: %+v", ops.aclsSnapshot())
	}

	// Absent ACL plugin during remove/sweep returns nil cleanly.
	ops.mu.Lock()
	ops.aclDumpErr = fmt.Errorf("ACLDump: %w", &adapter.UnknownMsgError{MsgName: "acl_dump"})
	ops.mu.Unlock()
	if err := removeWaitingTunnelDenyACL(conn, 7); err != nil {
		t.Fatalf("removeWaitingTunnelDenyACL with absent ACL plugin: %v", err)
	}
	if err := sweepWaitingTunnelDenyACLs(conn, nil); err != nil {
		t.Fatalf("sweepWaitingTunnelDenyACLs with absent ACL plugin: %v", err)
	}

	// Reply timeout surfaces as firewall.ErrKernelTimeout and core.ErrReplyTimeout.
	ops.mu.Lock()
	ops.aclDumpErr = fmt.Errorf("ACLDump: %w", core.ErrReplyTimeout)
	ops.mu.Unlock()
	err := bindWaitingTunnelDenyACL(conn, 7)
	if !errors.Is(err, firewall.ErrKernelTimeout) || !errors.Is(err, core.ErrReplyTimeout) {
		t.Fatalf("bind timeout error = %v, want ErrKernelTimeout and ErrReplyTimeout", err)
	}
	if err := bindWaitingTunnelDenyACL(nil, 7); !errors.Is(err, core.ErrNotConnected) {
		t.Fatalf("bind with nil conn = %v, want core.ErrNotConnected", err)
	}
}

// VALIDATES: AC-18 -- a waiting tunnel keeps its deny-all ACL at index 0 of
// its input ACL vector through a flush, a non-marking pass, and another
// owner's pass while an open commit holds the tunnel; at release, the deny ACL
// is removed before the link is raised and deleted once unused.
// PREVENTS: packets crossing a waiting tunnel during a firewall flush, an
// unrelated owner pass, or before the tunnel is raised.
func TestWaitingTunnelKeepsTheDenyACL(t *testing.T) {
	ops := newLockedFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5, "tun0": 7, "tun1": 8})
	ops.existingACL = []aclDumpEntry{
		{Index: 100, Tag: testOperatorInTag},
		{Index: 200, Tag: testOperatorOutTag},
	}
	ops.ifaceLists[7] = ifaceACLList{nInput: 1, acls: []uint32{100, 200}}
	stubDenyACLOps(t, ops)

	conn := &vppcomp.Connector{}
	hold := vppcomp.NewLinkHold()
	hold.SetDesiredHold(true)

	var raiseOrder []string
	var tun0ListAtRaise ifaceACLList
	owner, err := hold.RegisterLinkRaiser("test-iface", func(_ *vppcomp.Connector, link vppcomp.WaitingLink) vppcomp.RaiseResult {
		raiseOrder = append(raiseOrder, fmt.Sprintf("raise:%d", link.SwIfIndex))
		if link.SwIfIndex == 7 {
			tun0ListAtRaise = ops.binding(7)
		}
		return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
	})
	if err != nil {
		t.Fatalf("RegisterLinkRaiser: %v", err)
	}

	// Bind deny ACL on waiting tunnel tun0 (7) and a leftover deny ACL on non-waiting eth0 (5).
	if err := hold.BindDenyACL(conn, 7); err != nil {
		t.Fatalf("BindDenyACL(7): %v", err)
	}
	if err := hold.BindDenyACL(conn, 5); err != nil {
		t.Fatalf("BindDenyACL(5): %v", err)
	}
	if !hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 7, Name: "tun0", Owner: owner, NeedsDenyACL: true}) {
		t.Fatal("tun0 should wait")
	}
	denyIdx := findTagIndex(t, ops.aclsSnapshot(), denyACLTag)

	b := newLinkHoldTestBackend(hold, conn)

	// 1. Flush (empty tables) keeps denyIdx at index 0 on tun0 and does not delete it.
	b.OnLinkHoldFlush()
	if err := applyWithOpsLocked(b, ops, nil); err != nil {
		t.Fatalf("flush apply: %v", err)
	}
	if got := ops.binding(7); got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, 100, 200}) {
		t.Fatalf("tun0 after flush = %+v, want nInput=2 acls=[%d 100 200]", got, denyIdx)
	}

	// 2. Non-marking pass binds Ze ACL behind denyIdx and operator ACLs, keeping denyIdx at index 0.
	ticket := b.PrepareLinkHoldApply()
	if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
		t.Fatalf("non-marking apply: %v", err)
	}
	fwIdx := findTagIndex(t, ops.aclsSnapshot(), testWanInputTag)
	if got := ops.binding(7); got.nInput != 3 || !slices.Equal(got.acls, []uint32{denyIdx, 100, fwIdx, 200}) {
		t.Fatalf("tun0 after non-marking apply = %+v, want nInput=3 acls=[%d 100 %d 200]", got, denyIdx, fwIdx)
	}
	if err := b.CompleteLinkHoldApply(ticket, false, false); err != nil {
		t.Fatalf("CompleteLinkHoldApply(false): %v", err)
	}
	if len(raiseOrder) != 0 {
		t.Fatalf("non-marking pass raised links: %v", raiseOrder)
	}

	// 3. Add tun1 (8) inside an open commit with its own deny ACL.
	hold.BeginOpenCommit()
	hold.OnCreated(8)
	if err := hold.BindDenyACL(conn, 8); err != nil {
		t.Fatalf("BindDenyACL(8): %v", err)
	}
	if !hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 8, Name: "tun1", Owner: owner, NeedsDenyACL: true}) {
		t.Fatal("tun1 should wait in open commit")
	}

	// 4. Marking non-commit pass: releases tun0 (removing its deny ACL BEFORE raising it),
	// sweeps leftover deny ACL off non-waiting eth0 (5), and keeps tun1's deny ACL at index 0.
	ticket = b.PrepareLinkHoldApply()
	if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
		t.Fatalf("marking non-commit apply: %v", err)
	}
	if err := b.CompleteLinkHoldApply(ticket, true, false); err != nil {
		t.Fatalf("CompleteLinkHoldApply(true, false): %v", err)
	}
	if !slices.Equal(raiseOrder, []string{"raise:7"}) {
		t.Fatalf("raiseOrder = %v, want [raise:7]", raiseOrder)
	}
	if tun0ListAtRaise.nInput != 2 || !slices.Equal(tun0ListAtRaise.acls, []uint32{100, fwIdx, 200}) {
		t.Fatalf("tun0 ACL list when raised = %+v, want deny ACL already removed: nInput=2 acls=[100 %d 200]",
			tun0ListAtRaise, fwIdx)
	}
	if got := ops.binding(5); slices.Contains(got.acls, denyIdx) {
		t.Fatalf("eth0 kept leftover deny ACL after marking sweep: %+v", got)
	}
	if got := ops.binding(8); got.nInput != 2 || !slices.Equal(got.acls, []uint32{denyIdx, fwIdx}) {
		t.Fatalf("open-commit tun1 lost deny ACL: %+v, want nInput=2 acls=[%d %d]", got, denyIdx, fwIdx)
	}
	if countTag(ops.aclsSnapshot(), denyACLTag) != 1 {
		t.Fatalf("deny ACL deleted while open-commit tun1 still waits: %+v", ops.aclsSnapshot())
	}

	// 5. Commit ends: next marking pass releases tun1 and deletes the now-unused deny ACL object.
	hold.EndOpenCommit()
	ticket = b.PrepareLinkHoldApply()
	if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
		t.Fatalf("final marking apply: %v", err)
	}
	if err := b.CompleteLinkHoldApply(ticket, true, false); err != nil {
		t.Fatalf("CompleteLinkHoldApply after commit end: %v", err)
	}
	if !slices.Equal(raiseOrder, []string{"raise:7", "raise:8"}) {
		t.Fatalf("raiseOrder = %v, want [raise:7 raise:8]", raiseOrder)
	}
	if got := ops.binding(8); got.nInput != 1 || !slices.Equal(got.acls, []uint32{fwIdx}) {
		t.Fatalf("tun1 after release = %+v, want nInput=1 acls=[%d]", got, fwIdx)
	}
	if countTag(ops.aclsSnapshot(), denyACLTag) != 0 {
		t.Fatalf("unused deny ACL object survived final release: %+v", ops.aclsSnapshot())
	}
}

// VALIDATES: AC-17, AC-20, AC-21 (firewall/vpp half) -- RaiseNoAnswer from
// ReleaseWaiting surfaces as firewall.ErrKernelTimeout without publishing
// terminal interface/down; RaiseRefused keeps CompleteLinkHoldApply nil (so
// the pass still answers ReconcileApplied), records the refused failure until
// the next clean release, and publishes terminal interface/down once;
// OnLinkHoldApplyOutcome notifies LinkHold on rules refusals only, never on
// timeouts, unconfirmed applies, or lost connections.
// PREVENTS: an unanswered raise being mistaken for a refusal (withdrawing
// routes instead of retrying), or a refused raise failing a firewall apply
// whose rules VPP accepted.
func TestUnansweredRaiseIsAMissingAnswer(t *testing.T) {
	t.Run("raise_no_answer_surfaces_ErrKernelTimeout_and_no_down", func(t *testing.T) {
		hold, owner, _, setRaise := newTestLinkHold(t)
		var terminalDown []uint32
		unsub := hold.RegisterTerminalDownListener(func(link vppcomp.WaitingLink) {
			terminalDown = append(terminalDown, link.SwIfIndex)
		})
		defer unsub()

		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner})
		setRaise(func(_ *vppcomp.Connector, _ vppcomp.WaitingLink) vppcomp.RaiseResult {
			return vppcomp.RaiseResult{Outcome: vppcomp.RaiseNoAnswer, Err: core.ErrReplyTimeout}
		})

		b := newLinkHoldTestBackend(hold, nil)
		ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
		ticket := b.PrepareLinkHoldApply()
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		err := b.CompleteLinkHoldApply(ticket, true, true)
		if !errors.Is(err, firewall.ErrKernelTimeout) {
			t.Fatalf("CompleteLinkHoldApply error = %v, want firewall.ErrKernelTimeout", err)
		}
		b.OnLinkHoldApplyOutcome(firewall.LinkHoldPassOutcome{
			Result:                 firewall.ReconcileApplied,
			RaiseErr:               err,
			ReachedApply:           true,
			IsConfigApply:          true,
			HasPriorAcceptedConfig: true,
		})
		if len(terminalDown) != 0 {
			t.Fatalf("unanswered raise published terminal down: %v", terminalDown)
		}
		if !hold.HasWaitingLinks(false) {
			t.Fatal("unanswered link must keep waiting for retry")
		}
	})

	t.Run("raise_refused_returns_nil_records_failure_and_clears_on_clean_release", func(t *testing.T) {
		hold, owner, _, setRaise := newTestLinkHold(t)
		var terminalDown []uint32
		unsub := hold.RegisterTerminalDownListener(func(link vppcomp.WaitingLink) {
			terminalDown = append(terminalDown, link.SwIfIndex)
		})
		defer unsub()

		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner})
		refuseCause := errors.New("vpp sw_interface_set_flags retval -1")
		setRaise(func(_ *vppcomp.Connector, _ vppcomp.WaitingLink) vppcomp.RaiseResult {
			return vppcomp.RaiseResult{Outcome: vppcomp.RaiseRefused, Err: refuseCause}
		})

		b := newLinkHoldTestBackend(hold, nil)
		ops := newFakeOps(map[string]interface_types.InterfaceIndex{"eth0": 5})
		ticket := b.PrepareLinkHoldApply()
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("apply: %v", err)
		}
		if err := b.CompleteLinkHoldApply(ticket, true, true); err != nil {
			t.Fatalf("CompleteLinkHoldApply with RaiseRefused = %v, want nil (pass stays ReconcileApplied)", err)
		}
		if !slices.Equal(terminalDown, []uint32{5}) {
			t.Fatalf("terminalDown = %v, want [5]", terminalDown)
		}
		recorded := b.refusedRaiseFailuresSnapshot()
		if len(recorded) != 1 || recorded[0].Link.SwIfIndex != 5 || !errors.Is(recorded[0].Result.Err, refuseCause) {
			t.Fatalf("recorded refused failures = %+v, want link 5 with %v", recorded, refuseCause)
		}

		// Next clean release raises the link and clears recorded refused failures.
		setRaise(func(_ *vppcomp.Connector, _ vppcomp.WaitingLink) vppcomp.RaiseResult {
			return vppcomp.RaiseResult{Outcome: vppcomp.RaiseUp}
		})
		ticket = b.PrepareLinkHoldApply()
		if err := applyWithOpsLocked(b, ops, oneChainTable()); err != nil {
			t.Fatalf("second apply: %v", err)
		}
		if err := b.CompleteLinkHoldApply(ticket, true, true); err != nil {
			t.Fatalf("second CompleteLinkHoldApply: %v", err)
		}
		if got := b.refusedRaiseFailuresSnapshot(); len(got) != 0 {
			t.Fatalf("refused failures not cleared on clean release: %+v", got)
		}
	})

	t.Run("outcome_distinguishes_refusal_from_missing_answer_and_disconnect", func(t *testing.T) {
		nonRefusals := []struct {
			name string
			err  error
		}{
			{"nil", nil},
			{"ErrKernelTimeout", fmt.Errorf("wrap: %w", firewall.ErrKernelTimeout)},
			{"ErrApplyUnconfirmed", fmt.Errorf("wrap: %w", firewall.ErrApplyUnconfirmed)},
			{"ErrReplyTimeout", fmt.Errorf("wrap: %w", core.ErrReplyTimeout)},
			{"RunningConfigLost_wrapping_timeout", sdk.RunningConfigLost(fmt.Errorf("%w: %w", firewall.ErrKernelTimeout, core.ErrReplyTimeout), "why", "fix")},
			{"not_reachable", fmt.Errorf("firewall-vpp: %w", errVPPNotReachable)},
			{"connection_lost", fmt.Errorf("%w: eof", errVPPConnectionLost)},
			{"not_connected", core.ErrNotConnected},
			{"eof", io.EOF},
			{"net_closed", net.ErrClosed},
		}
		for _, tc := range nonRefusals {
			hold, owner, _, _ := newTestLinkHold(t)
			var terminalDown []uint32
			unsub := hold.RegisterTerminalDownListener(func(link vppcomp.WaitingLink) {
				terminalDown = append(terminalDown, link.SwIfIndex)
			})
			hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner})
			b := newLinkHoldTestBackend(hold, nil)
			b.OnLinkHoldApplyOutcome(firewall.LinkHoldPassOutcome{
				Err:                    tc.err,
				ReachedApply:           true,
				IsConfigApply:          true,
				HasPriorAcceptedConfig: true,
			})
			unsub()
			if len(terminalDown) != 0 {
				t.Errorf("%s: unexpectedly published terminal down: %v", tc.name, terminalDown)
			}
		}

		// Pre-config verifier refusal before Apply does not publish terminal down.
		hold, owner, _, _ := newTestLinkHold(t)
		var terminalDown []uint32
		unsub := hold.RegisterTerminalDownListener(func(link vppcomp.WaitingLink) {
			terminalDown = append(terminalDown, link.SwIfIndex)
		})
		defer unsub()
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 5, Name: "eth0", Owner: owner})
		hold.BeginOpenCommit()
		hold.OnCreated(6)
		hold.RequestUp(vppcomp.WaitingLink{SwIfIndex: 6, Name: "eth1", Owner: owner})

		b := newLinkHoldTestBackend(hold, nil)
		refusal := errors.New("vpp refused ACL")
		b.OnLinkHoldApplyOutcome(firewall.LinkHoldPassOutcome{Err: refusal})
		if len(terminalDown) != 0 {
			t.Fatalf("pre-config verifier refusal published terminal down: %v", terminalDown)
		}

		// Real rules refusal publishes terminal down once for non-open-commit link 5
		// and skips open-commit link 6.
		refusalOutcome := firewall.LinkHoldPassOutcome{
			Err:                    refusal,
			ReachedApply:           true,
			HasPriorAcceptedConfig: true,
		}
		b.OnLinkHoldApplyOutcome(refusalOutcome)
		b.OnLinkHoldApplyOutcome(refusalOutcome)
		if !slices.Equal(terminalDown, []uint32{5}) {
			t.Fatalf("rules refusal terminalDown = %v, want [5] (once, skipping open-commit 6)", terminalDown)
		}
	})
}

func findTagIndex(t *testing.T, entries []aclDumpEntry, tag string) uint32 {
	t.Helper()
	for _, entry := range entries {
		if trimCString(entry.Tag) == tag {
			return entry.Index
		}
	}
	t.Fatalf("ACL with tag %q not found in %+v", tag, entries)
	return 0
}

func countTag(entries []aclDumpEntry, tag string) int {
	n := 0
	for _, entry := range entries {
		if trimCString(entry.Tag) == tag {
			n++
		}
	}
	return n
}

// VALIDATES: AC-6 -- Apply returns firewall.ErrBackendNotReady immediately with
// zero wait when the connector callback is nil, returns nil, or returns an
// unconnected Connector.
// PREVENTS: holding reconcileMu for 5s+5s polling loops while VPP is absent or
// restarting.
func TestApplyWithoutVPPAnswersAtOnce(t *testing.T) {
	disconnected := vppcomp.NewConnector("/nonexistent/vpp.sock")
	cases := []struct {
		name      string
		connector func() *vppcomp.Connector
	}{
		{"nil_accessor", nil},
		{"nil_connector", func() *vppcomp.Connector { return nil }},
		{"disconnected_connector", func() *vppcomp.Connector { return disconnected }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newOpsBackend()
			b.connector = tc.connector
			start := time.Now()
			err := b.Apply(oneChainTable())
			elapsed := time.Since(start)
			if !errors.Is(err, firewall.ErrBackendNotReady) {
				t.Fatalf("Apply() error = %v, want firewall.ErrBackendNotReady", err)
			}
			if elapsed > 500*time.Millisecond {
				t.Fatalf("Apply() took %v, want immediate return (<500ms)", elapsed)
			}
		})
	}
}
