//go:build integration && linux

// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- a group starts when the commit has ended
// Related: vppvrrp_leaves_vpp_integration_linux_test.go -- the move the other way, and the shared helpers
// Related: internal/component/iface/backend_switch.go -- takeBackend, which deletes the virtual devices in Linux

package testdeployment

import "testing"

// TestVRRPMovesToVPPInOneCommit runs the real ze with a VRRP group on the kernel. One commit
// adds the vpp block and moves the interfaces to VPP. The group then has to run in VPP, and
// Linux has to keep nothing of it.
//
// VPP drives the card through AF_PACKET, so Linux sees the card the whole time. This is the
// case where no driver takes the virtual device away together with the card.
//
// AF_PACKET names its port host-<card>, and VPP has no command to name it otherwise. In the
// run where the card has the name of the interface, the port therefore carries the tag that Ze
// gives an interface of its own, and the VPP backend then lists the port as `lan`. That is what
// a DPDK port with the name `lan` gives.
//
// VPP starts in the commit, after the interfaces applied, so their apply waits for it. That a
// VPP which runs already refuses a macvlan inside the commit, and that the commit goes on, is
// not proven here: TestOwnedPassOnABackendWithoutMacvlans has that.
//
// VALIDATES: spec-vrrp-follows-a-commit AC-16 and A-5.
// PREVENTS: a virtual device that stays in Linux and holds the gateway address beside VPP.
func TestVRRPMovesToVPPInOneCommit(t *testing.T) {
	v := newVRRPMoveRun(t)
	for _, run := range []struct {
		name, feature, card, selector string
		ports                         []string
	}{
		{
			name: "the card has another name", feature: "vrrp-enters-vpp-mac",
			card: vrrpMoveOtherCard, selector: vrrpMoveByMAC,
		},
		{
			name: "the card has the name of the interface", feature: "vrrp-enters-vpp-name",
			card: "lan", ports: []string{"set interface tag host-lan ze:lan"},
		},
	} {
		t.Run(run.name, func(t *testing.T) {
			proveVRRPMove(t, v, run.feature, func(l *standaloneLab) error {
				return l.proveVRRPEntersVPP(run.card, run.selector, run.ports)
			})
		})
	}
}

func (l *standaloneLab) proveVRRPEntersVPP(card, selector string, ports []string) error {
	if err := l.cableCard(card, ports...); err != nil {
		return err
	}
	if err := l.startVRRP(vrrpMoveConfig(false, selector)); err != nil {
		return err
	}
	if err := l.awaitVRRPInLinux(card); err != nil {
		return err
	}
	if err := l.reloadZe(vrrpMoveConfigFile, vrrpMoveConfig(true, selector)); err != nil {
		return err
	}
	if err := l.awaitCondition("the group runs in VPP and has left Linux", l.vrrpRunsInVPP); err != nil {
		return err
	}
	l.pass("the group runs in VPP, and Linux has neither its MAC address nor its address")
	return nil
}
