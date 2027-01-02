// Related: takeover_linux.go -- the takeover of the kernel backend
// Related: xfrm_one_selector_linux_test.go -- oneSelectorLab, the stand-in for the kernel
// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-6, AC-7 and AC-8, the part of the
// kernel backend: the old rules go in three rounds, nothing of IPsec goes in while the kernel
// does not list them, and a stop after a takeover leaves a kernel that forwards.
// PREVENTS: an old bypass that passes the traffic of a tunnel once the entry before it left, and a
// router that stays shut after a stop.

//go:build linux

package dataplane

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// takeoverLab is a oneSelectorLab whose kernel holds the rules and the SAs of an earlier engine.
// events are the requests that the next engine made, in order.
type takeoverLab struct {
	*oneSelectorLab
	events []string
	sas    []netlink.XfrmState
	// keepSA is what the kernel answers to the delete of an SA.
	keepSA error
}

// The networks behind the tunnels and entries of the lab.
const (
	netStays  = "10.1.0.0/16"
	netGone   = "10.3.0.0/16"
	netNew    = "10.4.0.0/16"
	netBypass = "10.5.0.0/16"
	netDrop   = "10.6.0.0/16"
)

func newTakeoverLab(t *testing.T, old ...SPParams) *takeoverLab {
	t.Helper()
	lab := &takeoverLab{oneSelectorLab: newOneSelectorLab(t)}
	holdRulesAs(t, nil) // A Ze that runs on the host of the test holds the sign there.
	earlier := &xfrmBackend{}
	for i := range old {
		if err := earlier.InstallPolicy(old[i]); err != nil {
			t.Fatal(err)
		}
	}
	update, del, list := xfrmPolicyUpdate, xfrmPolicyDel, xfrmPolicyList
	xfrmPolicyUpdate = func(p *netlink.XfrmPolicy) error {
		lab.events = append(lab.events, "put "+p.Dst.String())
		return update(p)
	}
	xfrmPolicyDel = func(p *netlink.XfrmPolicy) error {
		lab.events = append(lab.events, "delete "+p.Dst.String())
		return del(p)
	}
	// Newest first, so that no order of the kernel helps the three rounds.
	xfrmPolicyList = func(family int) ([]netlink.XfrmPolicy, error) {
		policies, err := list(family)
		slices.SortFunc(policies, func(a, b netlink.XfrmPolicy) int { return b.Index - a.Index })
		return policies, err
	}
	states, stateDel := xfrmStateList, xfrmStateDel
	t.Cleanup(func() { xfrmStateList, xfrmStateDel = states, stateDel })
	xfrmStateList = func(int) ([]netlink.XfrmState, error) { return slices.Clone(lab.sas), nil }
	xfrmStateDel = func(s *netlink.XfrmState) error {
		if lab.keepSA != nil {
			return lab.keepSA
		}
		lab.events = append(lab.events, "delete an SA")
		for i := range lab.sas {
			if lab.sas[i].Spi == s.Spi {
				lab.sas = slices.Delete(lab.sas, i, i+1)
				break
			}
		}
		return nil
	}
	return lab
}

func (l *takeoverLab) hold(t *testing.T, operator ...SPParams) bool {
	t.Helper()
	tookOver, err := l.backend.HoldTunnels(nil, operator)
	if err != nil {
		t.Fatalf("the takeover answers %v", err)
	}
	return tookOver
}

func (l *takeoverLab) wantEvents(t *testing.T, step string, want ...string) {
	t.Helper()
	if !slices.Equal(l.events, want) {
		t.Errorf("%s: the kernel was asked for\n got %q\nwant %q", step, l.events, want)
	}
	l.events = nil
}

// oldEntry is an entry to the network dst: a tunnel of owner, a hold of it, or an entry of the
// operator.
func oldEntry(t *testing.T, role PolicyRole, action SPAction, owner, dst string, priority int) SPParams {
	t.Helper()
	p := oneSelectorTunnel(t, SADirOut, owner)
	p.Dst, p.Priority = overlapTestNet(t, dst), priority
	if action == SPActionProtect {
		return p
	}
	return SPParams{Src: p.Src, Dst: p.Dst, Dir: SADirOut, Action: action, Owner: owner, Role: role, Priority: priority}
}

func tunnelTo(t *testing.T, owner, dst string) SPParams {
	t.Helper()
	return oldEntry(t, PolicyRoleChildSA, SPActionProtect, owner, dst, PriorityChildSA)
}

func holdTo(t *testing.T, owner, dst string) SPParams {
	t.Helper()
	return oldEntry(t, PolicyRoleTunnelHold, SPActionDiscard, owner, dst, PriorityTunnelHold)
}

func operatorTo(t *testing.T, action SPAction, dst string, order int) SPParams {
	t.Helper()
	return oldEntry(t, PolicyRoleOperator, action, "", dst, order)
}

// METHOD: an earlier engine leaves two tunnels, a bypass of order 900 and a discard of order 950,
// and the configuration keeps one of the tunnels alone. The engine does the steps of a start.
func TestSettlementRemovesWhatPassesFirst(t *testing.T) {
	ospf := operatorTo(t, SPActionBypass, "203.0.113.0/24", 50)
	ospf.Role = PolicyRoleOSPF
	lab := newTakeoverLab(t, tunnelTo(t, "stays", netStays), tunnelTo(t, "gone", netGone),
		operatorTo(t, SPActionBypass, netBypass, 900), operatorTo(t, SPActionDiscard, netDrop, 950), ospf)

	if !lab.hold(t) {
		t.Error("the old rules were not found")
	}
	lab.wantEvents(t, "before the first rule")
	if err := lab.backend.RemoveOldPasses(); err != nil {
		t.Fatal(err)
	}
	stays := holdTo(t, "stays", netStays)
	lab.install(t, "the hold", &stays)
	lab.wantEvents(t, "round 1 and the holds", "delete "+netBypass, "put "+netStays)

	outcome := lab.backend.SettleOldRules()
	lab.wantEvents(t, "the settlement", "delete "+netGone, "delete "+netDrop)
	if outcome.Entries != 3 || outcome.TryAgain() {
		t.Errorf("the settlement answers %+v, want that the 3 old rules went", outcome)
	}
	lab.wantHeld(t, "the settlement", &stays)
	lab.wantHeld(t, "the settlement", &SPParams{Src: ospf.Src, Dst: ospf.Dst, Dir: ospf.Dir, Action: ospf.Action, Priority: ospf.Priority})

	// Each later commit asks for the same, and the kernel hears nothing of it.
	if lab.hold(t) {
		t.Error("a later commit took the old rules over again")
	}
	if err := lab.backend.RemoveOldPasses(); err != nil {
		t.Error(err)
	}
	lab.backend.SettleOldRules()
	lab.wantEvents(t, "a later commit")
}

// METHOD: the kernel refuses to delete the old bypass. One tunnel is an old one, and one is new.
func TestOldBypassThatStaysHoldsTheOldTunnelsBack(t *testing.T) {
	lab := newTakeoverLab(t, tunnelTo(t, "stays", netStays), operatorTo(t, SPActionBypass, netBypass, 900))
	lab.hold(t)
	lab.refuse = unix.EBUSY
	err := lab.backend.RemoveOldPasses()
	if !errors.Is(err, ErrTakeoverWaits) {
		t.Fatalf("the refused delete answers %v, want that the takeover waits", err)
	}
	for _, part := range []string{netBypass, "sudo ip xfrm policy delete dir out"} {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("the refusal does not say %q: %v", part, err)
		}
	}
	oldHold, newHold := holdTo(t, "stays", netStays), holdTo(t, "new", netNew)
	if err := lab.backend.InstallPolicy(oldHold); !errors.Is(err, ErrTakeoverWaits) {
		t.Errorf("the hold in the place of the old tunnel entry answers %v, want that it waits", err)
	}
	lab.install(t, "the hold of a new tunnel", &newHold)

	if err := lab.backend.RemoveOldPasses(); err != nil {
		t.Fatalf("the second try answers %v", err)
	}
	lab.install(t, "the hold after the bypass went", &oldHold)

	// "Not there" counts as done.
	lab = newTakeoverLab(t, operatorTo(t, SPActionBypass, netBypass, 900))
	lab.hold(t)
	clear(lab.kernel.policies)
	if err := lab.backend.RemoveOldPasses(); err != nil {
		t.Errorf("a bypass that is gone already answers %v", err)
	}
}

// METHOD: the kernel refuses an operator entry that has an old one on its selector.
func TestOldEntryStaysUntilItsSuccessorIsIn(t *testing.T) {
	letIn := operatorTo(t, SPActionBypass, netBypass, 900)
	lab := newTakeoverLab(t, letIn)
	lab.hold(t, letIn)
	lab.refuse = unix.ENOMEM
	if err := lab.backend.InstallPolicy(letIn); err == nil {
		t.Fatal("the kernel took the entry, so the test proves nothing")
	}
	if err := lab.backend.RemoveOldPasses(); err != nil {
		t.Errorf("round 1 answers %v", err)
	}
	if outcome := lab.backend.SettleOldRules(); !outcome.Waiting || len(lab.kernel.policies) != 1 {
		t.Errorf("the settlement answers %+v with %d rules in the kernel, want the old entry there", outcome, len(lab.kernel.policies))
	}
	lab.install(t, "the second try", &letIn)
	if outcome := lab.backend.SettleOldRules(); outcome.TryAgain() {
		t.Errorf("the settlement answers %+v, and the successor is in", outcome)
	}
	lab.wantHeld(t, "the settlement", &letIn)
}

// METHOD: a kill leaves the SAs of a tunnel, and another program has one.
func TestOldSAsGoBeforeTheFirstRule(t *testing.T) {
	tunnel := tunnelTo(t, "stays", netStays)
	lab := newTakeoverLab(t, tunnel)
	ours := netlink.XfrmState{Src: tunnel.TunnelSrc, Dst: tunnel.TunnelDst, Proto: netlink.XFRM_PROTO_ESP,
		Mode: netlink.XFRM_MODE_TUNNEL, Reqid: int(tunnel.ReqID), Spi: 0x101}
	theirs := ours
	theirs.Reqid, theirs.Spi = ours.Reqid+1, 0x102
	lab.sas = []netlink.XfrmState{ours, theirs}

	lab.hold(t)
	lab.wantEvents(t, "the takeover", "delete an SA")
	if len(lab.sas) != 1 || lab.sas[0].Spi != theirs.Spi {
		t.Errorf("the kernel holds the SAs %+v, want the one of the other program", lab.sas)
	}
	if outcome := lab.backend.SettleOldRules(); outcome.SAs != 1 {
		t.Errorf("the settlement answers %+v, want the SA that went", outcome)
	}

	// An SA that the kernel keeps is tried again, and holds nothing back.
	lab = newTakeoverLab(t, tunnel)
	lab.sas, lab.keepSA = []netlink.XfrmState{ours}, unix.EBUSY
	lab.hold(t)
	outcome := lab.backend.SettleOldRules()
	if len(outcome.Refused) != 1 || !strings.Contains(outcome.Refused[0].Fix, "spi 0x00000101") {
		t.Errorf("the settlement answers %+v, want the SA and its command", outcome)
	}
	lab.keepSA = nil
	if outcome = lab.backend.SettleOldRules(); outcome.TryAgain() || len(lab.sas) != 0 {
		t.Errorf("the second try answers %+v, and %d SAs are left", outcome, len(lab.sas))
	}
}

// METHOD: the kernel refuses each of the two lists, and then answers.
func TestKernelTakeoverWaitsForTheLists(t *testing.T) {
	newForwardDefaultFixture(t)
	lab := newTakeoverLab(t, tunnelTo(t, "stays", netStays))
	listPolicies, listStates := xfrmPolicyList, xfrmStateList
	letIn := operatorTo(t, SPActionBypass, netBypass, 900)
	ospf := operatorTo(t, SPActionBypass, "203.0.113.0/24", 50)
	ospf.Role = PolicyRoleOSPF
	waits := func(step, says string) {
		t.Helper()
		_, err := lab.backend.HoldTunnels(nil, nil)
		if !errors.Is(err, ErrTakeoverWaits) || !strings.Contains(err.Error(), says) {
			t.Fatalf("%s: the takeover answers %v, want that it waits and says %q", step, err, says)
		}
		// Ze cannot know whether old rules are there, so it says what happens in both cases.
		for _, part := range []string{"they stay in force and drop the traffic of its tunnels", "If the kernel holds none, all traffic leaves in the clear"} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: the refusal does not say %q: %v", step, part, err)
			}
		}
		if err := lab.backend.InstallPolicy(letIn); !errors.Is(err, ErrTakeoverWaits) {
			t.Errorf("%s: an operator entry answers %v", step, err)
		}
		if _, err := lab.backend.ApplyForwardDefault(SPActionDiscard); !errors.Is(err, ErrTakeoverWaits) {
			t.Errorf("%s: the forwarding default answers %v", step, err)
		}
		if err := lab.backend.RemoveOldPasses(); !errors.Is(err, ErrTakeoverWaits) {
			t.Errorf("%s: round 1 answers %v", step, err)
		}
		if outcome := lab.backend.SettleOldRules(); !outcome.Waiting {
			t.Errorf("%s: the settlement answers %+v", step, outcome)
		}
		lab.wantEvents(t, step)
	}

	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) { return nil, unix.EPERM }
	waits("no right to read", "CAP_NET_ADMIN")
	lab.install(t, "OSPFv3 beside it", &ospf)
	lab.events = nil
	xfrmPolicyList = listPolicies
	xfrmStateList = func(int) ([]netlink.XfrmState, error) { return nil, unix.EIO }
	waits("the SAs are not listed", "every 10 seconds")
	xfrmStateList = listStates

	if !lab.hold(t) {
		t.Error("the old rules were not found once the kernel answered")
	}
	lab.install(t, "the operator entry", &letIn)

	// A kernel without XFRM has no old rules.
	xfrmPolicyList = func(int) ([]netlink.XfrmPolicy, error) { return nil, unix.EPROTONOSUPPORT }
	if tookOver, err := (&xfrmBackend{}).HoldTunnels(nil, nil); err != nil || tookOver {
		t.Errorf("a kernel without XFRM answers %t, %v", tookOver, err)
	}
}

// METHOD: an earlier engine blocked the forwarding default. An engine stops after a takeover, and
// one is refused its first apply.
func TestForwardingDefaultAfterATakeover(t *testing.T) {
	for name, tt := range map[string]struct {
		old  []SPParams
		want xfrmDefaultAction
	}{
		"beside old rules": {old: []SPParams{tunnelTo(t, "stays", netStays)}, want: xfrmDefaultAccept},
		"without old ones": {want: xfrmDefaultBlock},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newForwardDefaultFixture(t)
			fixture.current.fwd = xfrmDefaultBlock
			lab := newTakeoverLab(t, tt.old...)
			lab.hold(t)
			undo, err := lab.backend.ApplyForwardDefault(SPActionDiscard)
			if err != nil {
				t.Fatal(err)
			}
			if err := undo(); err != nil {
				t.Fatal(err)
			}
			if fixture.current.fwd != xfrmDefaultBlock {
				t.Errorf("after a refused apply the kernel has the default %d, want the one of before", fixture.current.fwd)
			}
			if _, err := lab.backend.ApplyForwardDefault(SPActionDiscard); err != nil {
				t.Fatal(err)
			}
			if err := lab.backend.ReleaseForwardDefault(); err != nil {
				t.Fatal(err)
			}
			if fixture.current.fwd != tt.want {
				t.Errorf("after the stop the kernel has the default %d, want %d", fixture.current.fwd, tt.want)
			}
		})
	}
}
