// VALIDATES: spec-ipsec-rules-outlive-a-planned-restart AC-4, the part of the kernel backend: after
// LeaveRules each policy of IPsec stays, each SA goes, and so do the entries of an XFRM
// interface and those of OSPFv3.
// PREVENTS: a tunnel whose traffic leaves in the clear between two engines, and a key that
// outlives its engine.

//go:build linux

package dataplane

import (
	"net"
	"testing"

	"github.com/vishvananda/netlink"
)

// METHOD: a tunnel entry with a hold that waits behind it, an operator entry and a final entry
// are asked out after LeaveRules. Nothing may reach the kernel: a hold in the place of the tunnel
// entry would be a change too.
func TestKernelRulesStayAfterLeaveRules(t *testing.T) {
	lab := newOneSelectorLab(t)
	hold := oneSelectorHold(t, "spoke-a")
	tunnel := oneSelectorTunnel(t, SADirOut, "spoke-a")
	operator := SPParams{Src: overlapTestNet(t, "192.0.2.0/24"), Dst: overlapTestNet(t, "198.51.100.0/24"), Dir: SADirOut,
		Action: SPActionBypass, Role: PolicyRoleOperator, Priority: 100}
	stay := append([]SPParams{hold, tunnel, operator}, finalCatchAll(SPActionDiscard)...)
	// These three have to go.
	exemption, closing, ospf := operator, operator, operator
	exemption.Role, exemption.Dst = PolicyRoleInterfaceExemption, overlapTestNet(t, "203.0.113.0/24")
	closing.Role, closing.Action, closing.IfID = PolicyRoleInterfaceCatchAll, SPActionDiscard, 42
	ospf.Role, ospf.UpperProto = PolicyRoleOSPF, 89
	leave := []SPParams{exemption, closing, ospf}
	for i := range stay {
		lab.install(t, "start", &stay[i])
	}
	for i := range leave {
		lab.install(t, "start", &leave[i])
	}
	held := len(lab.kernel.policies)

	lab.backend.LeaveRules()
	updates, deletes := lab.requests(func() {
		for i := range stay {
			lab.remove(t, "after LeaveRules", &stay[i])
		}
	})
	if updates != 0 || deletes != 0 {
		t.Errorf("the kernel got %d updates and %d deletes, want none", updates, deletes)
	}
	if got := len(lab.kernel.policies); got != held {
		t.Errorf("the kernel holds %d policies, want the %d of before", got, held)
	}

	_, deletes = lab.requests(func() {
		for i := range leave {
			lab.remove(t, "after LeaveRules", &leave[i])
		}
	})
	if deletes != len(leave) {
		t.Errorf("%d of the %d entries of an XFRM interface and OSPFv3 went", deletes, len(leave))
	}
}

// METHOD: the delete of an SA is counted.
func TestKernelSAGoesAfterLeaveRules(t *testing.T) {
	previous := xfrmStateDel
	t.Cleanup(func() { xfrmStateDel = previous })
	deleted := 0
	xfrmStateDel = func(*netlink.XfrmState) error { deleted++; return nil }

	b := &xfrmBackend{}
	b.LeaveRules()
	if err := b.RemoveSA(0x101, net.IPv4(192, 0, 2, 20), ProtoESP); err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Errorf("%d SAs went, want the one that was asked out", deleted)
	}
}

// listenOnFreeName is listenOnRulesSign on a name that no Ze uses.
func listenOnFreeName(t *testing.T) (*net.UnixListener, error) {
	t.Helper()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: rulesSignName + "-" + t.Name(), Net: "unix"})
	if err == nil {
		t.Cleanup(func() { listener.Close() }) //nolint:errcheck // the kernel frees the name with the descriptor
	}
	return listener, err
}

// METHOD: a stop of ze takes the rules out of the kernel, because the kernel forwards on.
func TestKernelRulesGoAtAStop(t *testing.T) {
	if (&xfrmBackend{}).StopLeavesRules() {
		t.Error("a stop leaves the rules in a kernel that forwards on")
	}
}
