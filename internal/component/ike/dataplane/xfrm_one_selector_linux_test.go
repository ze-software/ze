// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Policy ownership, one selector and several entries
// Related: policy_final.go -- policyPlace, yield and takeOver, the order under test
// Related: policy_owner.go -- claim, release and deleteThenRelease, the refusals under test
// Related: xfrm_final_entry_linux_test.go -- newFinalFakeKernel, the kernel stand-in
//
// No kernel is touched. The stand-in keeps the two rules of XFRM this is about: an update
// replaces the policy that has the selector, whatever the priority
// (xfrm_policy_insert_list), and a delete of a selector it holds nothing on answers
// ENOENT (xfrm_get_policy). XFRM refuses neither for the priority or the owner, and the
// stand-in does not either, so a request the ledger should have kept back shows as a
// changed policy and not as an error.

//go:build linux

package dataplane

import (
	"errors"
	"net"
	"syscall"
	"testing"

	"github.com/vishvananda/netlink"
)

// oneSelectorLab is the XFRM backend over the stand-in. refuse, when set, is what the
// kernel answers to the next update or delete, which then changes nothing.
type oneSelectorLab struct {
	backend *xfrmBackend
	kernel  *finalFakeKernel
	refuse  error
}

func newOneSelectorLab(t *testing.T) *oneSelectorLab {
	t.Helper()
	lab := &oneSelectorLab{backend: &xfrmBackend{}, kernel: newFinalFakeKernel(t)}
	update, del := xfrmPolicyUpdate, xfrmPolicyDel
	xfrmPolicyUpdate = func(p *netlink.XfrmPolicy) error {
		if err := lab.takeRefusal(); err != nil {
			return err
		}
		return update(p)
	}
	xfrmPolicyDel = func(p *netlink.XfrmPolicy) error {
		if err := lab.takeRefusal(); err != nil {
			return err
		}
		return del(p)
	}
	// newFinalFakeKernel restores the two calls of the process when the test ends.
	return lab
}

func (l *oneSelectorLab) takeRefusal() error {
	err := l.refuse
	l.refuse = nil
	return err
}

func (l *oneSelectorLab) install(t *testing.T, step string, p *SPParams) {
	t.Helper()
	if err := l.backend.InstallPolicy(*p); err != nil {
		t.Fatalf("%s: install answered %v, want success", step, err)
	}
}

func (l *oneSelectorLab) remove(t *testing.T, step string, p *SPParams) {
	t.Helper()
	if err := l.backend.RemovePolicyParams(*p); err != nil {
		t.Fatalf("%s: remove answered %v, want success", step, err)
	}
}

// requests answers how many updates and deletes reached the kernel while do ran.
func (l *oneSelectorLab) requests(do func()) (updates, deletes int) {
	updates, deletes = l.kernel.updates, l.kernel.deletes
	do()
	return l.kernel.updates - updates, l.kernel.deletes - deletes
}

// wantHeld fails the test unless the kernel holds want and nothing else on its selector,
// read through ListPolicies as `show vpn ipsec dataplane policy` reads it.
func (l *oneSelectorLab) wantHeld(t *testing.T, step string, want *SPParams) {
	t.Helper()
	rows := l.rowsOn(t, want)
	if len(rows) != 1 {
		t.Fatalf("%s: the kernel holds %d policies on the selector, want 1", step, len(rows))
	}
	got := &rows[0]
	if got.Action != want.Action || got.Priority != want.Priority {
		t.Fatalf("%s: the kernel holds action %v at rank %d, want action %v at rank %d",
			step, got.Action, got.Priority, want.Action, want.Priority)
	}
	if got.Owner != want.Owner || got.Role != want.Role {
		t.Fatalf("%s: the row is listed for owner %q with role %v, want %q and %v",
			step, got.Owner, got.Role, want.Owner, want.Role)
	}
}

func (l *oneSelectorLab) wantNone(t *testing.T, step string, selector *SPParams) {
	t.Helper()
	if rows := l.rowsOn(t, selector); len(rows) != 0 {
		t.Fatalf("%s: the kernel holds %d policies on the selector, want none: %+v", step, len(rows), rows)
	}
}

func (l *oneSelectorLab) rowsOn(t *testing.T, selector *SPParams) []PolicyInfo {
	t.Helper()
	all, err := l.backend.ListPolicies()
	if err != nil {
		t.Fatalf("list the SPD: %v", err)
	}
	var on []PolicyInfo
	for i := range all {
		held := SPParams{
			Src: all[i].Src, Dst: all[i].Dst, Dir: all[i].Dir, UpperProto: all[i].UpperProto,
			SrcPort: all[i].SrcPort, DstPort: all[i].DstPort, IfIndex: all[i].IfIndex, IfID: all[i].IfID,
		}
		if PolicySelectorsEqual(held, *selector) {
			on = append(on, all[i])
		}
	}
	return on
}

// oneSelectorTunnel builds the PROTECT policy of a tunnel, as engine/child.go
// childPairPolicy does, for 10.2.0.0/16 to 10.1.0.0/16.
func oneSelectorTunnel(t *testing.T, dir SADir, owner string) SPParams {
	t.Helper()
	return SPParams{
		Src: overlapTestNet(t, "10.2.0.0/16"), Dst: overlapTestNet(t, "10.1.0.0/16"), Dir: dir,
		Action: SPActionProtect, Owner: owner, Role: PolicyRoleChildSA,
		Proto: ProtoESP, Mode: ModeTunnel, ReqID: 0x0d31, Priority: PriorityChildSA,
		TunnelSrc: net.ParseIP("192.0.2.10"), TunnelDst: net.ParseIP("192.0.2.20"),
	}
}

// oneSelectorAllow builds the entry of another tunnel that hands a packet on, on the
// same selector: its delivery entry in OUT, its outbound forward entry in FWD.
func oneSelectorAllow(t *testing.T, dir SADir, owner string) SPParams {
	t.Helper()
	return SPParams{
		Src: overlapTestNet(t, "10.2.0.0/16"), Dst: overlapTestNet(t, "10.1.0.0/16"), Dir: dir,
		Action: SPActionBypass, Owner: owner, Role: PolicyRoleChildSA, Priority: PriorityChildSA + 1,
	}
}

// oneSelectorWide gives p the IPv4 wildcard on both sides.
func oneSelectorWide(t *testing.T, p SPParams) SPParams {
	t.Helper()
	p.Src, p.Dst = overlapTestNet(t, "0.0.0.0/0"), overlapTestNet(t, "0.0.0.0/0")
	return p
}

// TestOneSelectorKeepsTheFirstEntry proves that of several entries Ze wants on one kernel
// selector the kernel always holds the one that must win, that the next takes its place
// in one request when it goes, and that nothing the kernel refuses, a rekey or another
// peer does changes that.
//
// VALIDATES: a hub with one traffic selector for each pair of spokes gets both tunnels,
// because the delivery and forward entries of one wait behind the PROTECT policies of
// the other.
// PREVENTS: PolicyOwnedError for the tunnel that comes second, and a packet for a live
// tunnel that meets a template-free allow and leaves in the clear.
//
// Method: InstallPolicy and RemovePolicyParams over the stand-in, which reads back after
// every step what the kernel holds and counts what reached it.
//
// MUTATION: in policy_final.go,
//   - sharesSelector, policyPlacePassOn: `return false` makes the second install of the
//     first two pairs answer PolicyOwnedError.
//   - sharesSelector, policyPlaceTunnel: `return heldPlace == policyPlaceFinal` makes
//     the same pairs fail in the other order of arrival.
//   - waitsBehind: `return false` lets the second entry be written over the first one,
//     and "both asked for" fails for every pair.
//   - takeOver: drop the record before install, and "the kernel refuses the take-over"
//     fails.
//   - takeOver: `return false, nil` before install makes the removal a delete, and
//     "the first one leaves" finds no policy.
//   - deleteThenRelease (policy_owner.go): drop the `at > 0` branch, and "the one that
//     waits leaves" sends the kernel a delete.
//   - InstallPolicy (xfrm_linux.go): drop the release after a refused update, and "the
//     kernel refuses the tunnel" lists the allow for the tunnel's peer.
func TestOneSelectorKeepsTheFirstEntry(t *testing.T) {
	final := SPParams{
		Dir: SADirOut, Action: SPActionDiscard, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched,
	}
	operator := SPParams{Dir: SADirOut, Action: SPActionBypass, Role: PolicyRoleOperator, Priority: 500}
	narrowOperator := operator
	narrowOperator.Src, narrowOperator.Dst = overlapTestNet(t, "10.2.0.0/16"), overlapTestNet(t, "10.1.0.0/16")
	gate := narrowOperator
	gate.Priority = PriorityTransitGate
	pairs := []struct {
		name          string
		first, second SPParams
	}{
		{
			"the delivery entry of another tunnel",
			oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-b"),
		},
		{
			"the forward entry of another tunnel",
			oneSelectorTunnel(t, SADirFwd, "spoke-b"), oneSelectorAllow(t, SADirFwd, "spoke-a"),
		},
		{
			"the delivery entry of the same peer",
			oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-a"),
		},
		{
			"the hold of the tunnel",
			oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorHold(t, "spoke-a"),
		},
		{
			"a hold and the delivery entry of another tunnel",
			oneSelectorHold(t, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-b"),
		},
		{
			"an operator entry and a delivery entry",
			narrowOperator, oneSelectorAllow(t, SADirOut, "spoke-b"),
		},
		{
			"a tunnel and the gate of an operator bypass",
			oneSelectorTunnel(t, SADirOut, "spoke-a"), gate,
		},
		{
			"an operator entry and the gate of another",
			narrowOperator, gate,
		},
		{
			"a hold and the gate of an operator bypass",
			oneSelectorHold(t, "spoke-a"), gate,
		},
		{
			"a delivery entry and the gate of an operator bypass",
			oneSelectorAllow(t, SADirOut, "spoke-b"), gate,
		},
		{
			"the final entry and a tunnel",
			oneSelectorWide(t, oneSelectorTunnel(t, SADirOut, "spoke-a")), oneSelectorWide(t, final),
		},
		{
			"the final entry and an operator entry",
			oneSelectorWide(t, operator), oneSelectorWide(t, final),
		},
	}
	for i := range pairs {
		first, second := &pairs[i].first, &pairs[i].second
		t.Run(pairs[i].name, func(t *testing.T) {
			if !PolicySelectorsEqual(*first, *second) {
				t.Fatal("the two entries are not one kernel policy; the test does not hold the collision")
			}
			t.Run("first one first", func(t *testing.T) { oneSelectorFirstLeaves(t, first, second, first, second) })
			t.Run("first one second", func(t *testing.T) { oneSelectorFirstLeaves(t, second, first, first, second) })
			t.Run("the one that waits leaves", func(t *testing.T) { oneSelectorWaitingLeaves(t, first, second) })
		})
	}
	t.Run("the kernel refuses", oneSelectorKernelRefuses)
	t.Run("a rekey", oneSelectorRekey)
	t.Run("another peer deletes", oneSelectorForeignDelete)
	t.Run("what stays refused", oneSelectorStaysRefused)
	t.Run("two peers want one hold", oneSelectorSharedHold)
}

// oneSelectorHold builds the entry that drops the traffic of owner's tunnel while that is
// down, on the selector of the tunnel's OUT policy.
func oneSelectorHold(t *testing.T, owner string) SPParams {
	t.Helper()
	return SPParams{
		Src: overlapTestNet(t, "10.2.0.0/16"), Dst: overlapTestNet(t, "10.1.0.0/16"), Dir: SADirOut,
		Action: SPActionDiscard, Owner: owner, Role: PolicyRoleTunnelHold, Priority: PriorityTunnelHold,
	}
}

// oneSelectorSharedHold proves that a hold two peers want stays until the last of them
// goes, whichever goes first, with the delivery entry of a third tunnel waiting behind both.
//
// MUTATION: dropping the last two returns of waitsBehind for `return false` sends the second
// hold to the kernel, and "the second hold" counts an update.
func oneSelectorSharedHold(t *testing.T) {
	one, two := oneSelectorHold(t, "spoke-a"), oneSelectorHold(t, "spoke-c")
	delivery := oneSelectorAllow(t, SADirOut, "spoke-b")
	for _, leaves := range [][2]*SPParams{{&one, &two}, {&two, &one}} {
		t.Run(leaves[0].Owner+" leaves first", func(t *testing.T) {
			lab := newOneSelectorLab(t)
			lab.install(t, "the delivery entry", &delivery)
			lab.install(t, "the first hold", &one)
			updates, deletes := lab.requests(func() { lab.install(t, "the second hold", &two) })
			if updates != 0 || deletes != 0 {
				t.Errorf("the second hold sent %d updates and %d deletes, want none", updates, deletes)
			}
			lab.remove(t, "the first peer leaves", leaves[0])
			lab.wantHeld(t, "one peer still wants the hold", leaves[1])
			lab.remove(t, "the last peer leaves", leaves[1])
			lab.wantHeld(t, "no peer wants the hold", &delivery)
			lab.remove(t, "the delivery entry leaves", &delivery)
			lab.wantNone(t, "nothing is left", &delivery)
		})
	}
}

// oneSelectorFirstLeaves installs one and then other, which are first and second in
// either order, and then removes first and second.
func oneSelectorFirstLeaves(t *testing.T, one, other, first, second *SPParams) {
	lab := newOneSelectorLab(t)
	lab.install(t, "the first to arrive", one)
	lab.wantHeld(t, "alone", one)
	lab.install(t, "the second to arrive", other)
	lab.wantHeld(t, "both asked for", first)

	updates, deletes := lab.requests(func() { lab.remove(t, "the first one leaves", first) })
	lab.wantHeld(t, "the first one leaves", second)
	if updates != 1 || deletes != 0 {
		t.Fatalf("the first one leaves: %d updates and %d deletes reached the kernel, want one update: "+
			"a delete leaves the selector empty until the next request", updates, deletes)
	}

	lab.remove(t, "the second one leaves", second)
	lab.wantNone(t, "both left", second)
	if len(lab.backend.policies.lists) != 0 {
		t.Fatalf("both left: the ledger still records %d selectors, want none", len(lab.backend.policies.lists))
	}
}

// oneSelectorWaitingLeaves removes the entry that waits, which the kernel does not hold.
func oneSelectorWaitingLeaves(t *testing.T, first, second *SPParams) {
	lab := newOneSelectorLab(t)
	lab.install(t, "the first one", first)
	updates, deletes := lab.requests(func() {
		lab.install(t, "the one that waits", second)
		lab.remove(t, "the one that waits leaves", second)
	})
	if updates != 0 || deletes != 0 {
		t.Fatalf("the one that waits came and left: %d updates and %d deletes reached the kernel, want none: "+
			"the kernel holds the other entry there", updates, deletes)
	}
	lab.wantHeld(t, "the one that waits left", first)

	updates, deletes = lab.requests(func() { lab.remove(t, "the first one leaves", first) })
	if updates != 0 || deletes != 1 {
		t.Fatalf("nothing waits: %d updates and %d deletes reached the kernel, want one delete", updates, deletes)
	}
	lab.wantNone(t, "the first one left", first)
}

// oneSelectorKernelRefuses proves that a change the kernel refuses leaves the kernel and
// the ledger as they were, and that the next try succeeds.
func oneSelectorKernelRefuses(t *testing.T) {
	lab := newOneSelectorLab(t)
	tunnel, allow := oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-b")
	lab.install(t, "spoke-b up", &allow)

	lab.refuse = syscall.ENOBUFS
	if err := lab.backend.InstallPolicy(tunnel); !errors.Is(err, syscall.ENOBUFS) {
		t.Fatalf("the kernel refuses the tunnel: install answered %v, want the kernel's ENOBUFS", err)
	}
	lab.wantHeld(t, "the kernel refuses the tunnel", &allow)
	lab.install(t, "the tunnel is tried again", &tunnel)
	lab.wantHeld(t, "the tunnel is tried again", &tunnel)

	lab.refuse = syscall.EPERM
	if err := lab.backend.RemovePolicyParams(tunnel); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("the kernel refuses the take-over: remove answered %v, want the kernel's EPERM", err)
	}
	lab.wantHeld(t, "the kernel refuses the take-over", &tunnel)
	lab.remove(t, "the removal is tried again", &tunnel)
	lab.wantHeld(t, "the removal is tried again", &allow)

	lab.refuse = syscall.EPERM
	if err := lab.backend.RemovePolicyParams(allow); !errors.Is(err, syscall.EPERM) {
		t.Fatalf("the kernel refuses the delete: remove answered %v, want the kernel's EPERM", err)
	}
	lab.wantHeld(t, "the kernel refuses the delete", &allow)
	lab.remove(t, "the delete is tried again", &allow)
	lab.wantNone(t, "the delete is tried again", &allow)
}

// oneSelectorRekey re-installs each of the two entries as a Child SA rekey does, with a
// changed rank to tell the new one from the old one.
func oneSelectorRekey(t *testing.T) {
	lab := newOneSelectorLab(t)
	tunnel, allow := oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-b")
	lab.install(t, "spoke-a up", &tunnel)
	lab.install(t, "spoke-b up", &allow)

	rekeyed := tunnel
	rekeyed.Priority = 1500
	lab.refuse = syscall.ENOBUFS
	if err := lab.backend.InstallPolicy(rekeyed); !errors.Is(err, syscall.ENOBUFS) {
		t.Fatalf("the kernel refuses the rekey of spoke-a: install answered %v, want ENOBUFS", err)
	}
	lab.wantHeld(t, "the kernel refuses the rekey of spoke-a", &tunnel)
	lab.install(t, "spoke-a rekeys", &rekeyed)
	lab.wantHeld(t, "spoke-a rekeys", &rekeyed)

	waiting := allow
	waiting.Priority = 1501
	updates, _ := lab.requests(func() { lab.install(t, "spoke-b rekeys", &waiting) })
	if updates != 0 {
		t.Fatalf("spoke-b rekeys: %d updates reached the kernel, want 0: the tunnel of spoke-a holds the selector", updates)
	}
	lab.wantHeld(t, "spoke-b rekeys", &rekeyed)

	lab.remove(t, "spoke-a leaves", &rekeyed)
	lab.wantHeld(t, "spoke-a leaves: the entry of the last rekey", &waiting)
	lab.remove(t, "spoke-b leaves", &waiting)
	lab.wantNone(t, "both left", &waiting)
}

// oneSelectorForeignDelete asks for deletes of entries that are not there. None may reach
// the kernel, which would delete whatever has the selector.
func oneSelectorForeignDelete(t *testing.T) {
	lab := newOneSelectorLab(t)
	tunnel, allow := oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-b")
	lab.install(t, "spoke-a up", &tunnel)
	lab.install(t, "spoke-b up", &allow)

	foreignTunnel := tunnel
	foreignTunnel.Owner = "spoke-b"
	operator := allow
	operator.Owner, operator.Role = "", PolicyRoleOperator
	updates, deletes := lab.requests(func() {
		for _, foreign := range []*SPParams{&foreignTunnel, &operator} {
			var owned *PolicyOwnedError
			if err := lab.backend.RemovePolicyParams(*foreign); !errors.As(err, &owned) || owned.HeldBy != "spoke-a" {
				t.Errorf("a delete for owner %q with role %v answered %v, want PolicyOwnedError held by spoke-a",
					foreign.Owner, foreign.Role, err)
			}
		}
		// Neither spoke-a nor spoke-c has a delivery entry here. Such an entry may wait
		// behind the tunnel, so its absence is the kernel's ENOENT and no refusal.
		for _, owner := range []string{"spoke-a", "spoke-c"} {
			absent := allow
			absent.Owner = owner
			if err := lab.backend.RemovePolicyParams(absent); !errors.Is(err, syscall.ENOENT) {
				t.Errorf("%s's delete of an entry it never installed answered %v, want ENOENT", owner, err)
			}
		}
	})
	if updates != 0 || deletes != 0 {
		t.Fatalf("%d updates and %d deletes reached the kernel, want none", updates, deletes)
	}
	lab.wantHeld(t, "after the foreign deletes", &tunnel)
	lab.remove(t, "spoke-a leaves", &tunnel)
	lab.wantHeld(t, "the entry of spoke-b still waited", &allow)

	// A Child SA that the peer deleted is removed again when its session ends.
	updates, deletes = lab.requests(func() {
		if err := lab.backend.RemovePolicyParams(tunnel); !errors.Is(err, syscall.ENOENT) {
			t.Errorf("spoke-a's repeated delete answered %v, want ENOENT: its policy is gone", err)
		}
	})
	if updates != 0 || deletes != 0 {
		t.Fatalf("the repeated delete: %d updates and %d deletes reached the kernel, want none", updates, deletes)
	}
	lab.wantHeld(t, "after the repeated delete", &allow)
}

// oneSelectorStaysRefused proves the installs that no order between entries may allow.
func oneSelectorStaysRefused(t *testing.T) {
	tunnel, allow := oneSelectorTunnel(t, SADirOut, "spoke-a"), oneSelectorAllow(t, SADirOut, "spoke-b")
	otherTunnel := tunnel
	otherTunnel.Owner = "spoke-b"
	operator := allow
	operator.Owner, operator.Role, operator.Priority = "", PolicyRoleOperator, 500
	final := SPParams{Dir: SADirOut, Action: SPActionDiscard, Role: PolicyRoleCatchAll, Priority: PriorityUnmatched}
	wideFinal, wideAllow := oneSelectorWide(t, final), oneSelectorWide(t, allow)
	forward, operatorForward := allow, operator
	forward.Dir, operatorForward.Dir = SADirFwd, SADirFwd
	hold := oneSelectorHold(t, "spoke-a")
	for _, tc := range []struct {
		name         string
		held, wanted *SPParams
	}{
		{"a second tunnel", &tunnel, &otherTunnel},
		{"an operator entry on a tunnel", &tunnel, &operator},
		{"a tunnel on an operator entry", &operator, &tunnel},
		{"an operator entry on a forward entry", &forward, &operatorForward},
		{"a forward entry on an operator entry", &operatorForward, &forward},
		{"an operator entry on a hold", &hold, &operator},
		{"a hold on an operator entry", &operator, &hold},
		{"a delivery entry on the final entry", &wideFinal, &wideAllow},
		{"the final entry on a delivery entry", &wideAllow, &wideFinal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := newOneSelectorLab(t)
			lab.install(t, "the one that is there", tc.held)
			updates, _ := lab.requests(func() {
				var owned *PolicyOwnedError
				if err := lab.backend.InstallPolicy(*tc.wanted); !errors.As(err, &owned) {
					t.Errorf("install answered %v, want PolicyOwnedError", err)
				}
			})
			if updates != 0 {
				t.Errorf("%d updates reached the kernel, want none", updates)
			}
			lab.wantHeld(t, "after the refusal", tc.held)
			lab.remove(t, "the one that is there leaves", tc.held)
			lab.wantNone(t, "the refused one does not come back", tc.held)
		})
	}
}
