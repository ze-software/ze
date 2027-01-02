//go:build integration && linux

// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- a group starts when the commit has ended
// Related: vppvrrp_leaves_vpp_integration_linux_test.go -- the helpers and the configuration

package testdeployment

import (
	"fmt"
	"strings"
	"testing"
)

// vrrpDownKills is how often VPP is killed before the commit. Ze waits 1, 2, 4 and then 8
// seconds before it starts VPP again, so the commit runs while no VPP is there.
const vrrpDownKills = 4

// TestCommitOfAGroupWhileVPPIsDown runs the real ze with its own VPP, kills that VPP, and
// commits a VRRP group while none runs. The interface component refuses the commit, because
// the group is a part of an interface. The same commit is accepted when VPP is back.
//
// VALIDATES: docs/guide/vrrp.md, what a commit does while VPP restarts.
// PREVENTS: a guide that says that such a commit is accepted and the group only waits.
func TestCommitOfAGroupWhileVPPIsDown(t *testing.T) {
	proveVRRPMove(t, newVRRPMoveRun(t), "vrrp-vpp-down", (*standaloneLab).proveVRRPCommitWithoutVPP)
}

func (l *standaloneLab) proveVRRPCommitWithoutVPP() error {
	withGroup := vrrpMoveConfig(true, vrrpMoveByMAC)
	before, rest, found := strings.Cut(withGroup, "                vrrp {\n")
	if !found {
		return fmt.Errorf("the configuration has no vrrp block:\n%s", withGroup)
	}
	_, after, found := strings.Cut(rest, "\n                }\n")
	if !found {
		return fmt.Errorf("the vrrp block of the configuration does not end:\n%s", withGroup)
	}

	if err := l.cableCard(vrrpMoveOtherCard); err != nil {
		return err
	}
	if err := l.startVRRP(before + after); err != nil {
		return err
	}
	last := ""
	for range vrrpDownKills {
		if err := l.awaitCondition("a new VPP runs", func() (string, error) {
			now, pending := l.vppProcesses()
			if pending != "" {
				return pending, nil
			}
			if now == "" || now == last {
				return joined("the VPP processes are: ", now), nil
			}
			last = now
			return "", nil
		}); err != nil {
			return err
		}
		if err := l.awaitCondition("Ze has set up the card in VPP", l.cardIsInVPP); err != nil {
			return err
		}
		if err := l.run(l.vpp, "pkill", "-9", "-x", "vpp_main"); err != nil {
			return err
		}
	}
	if err := l.reloadZe(vrrpMoveConfigFile, withGroup); err != nil {
		return err
	}
	if err := l.awaitCondition("the commit is refused, because Ze has no connection to VPP", func() (string, error) {
		log := strings.Join(l.seen.tailLines(), "\n")
		if strings.Contains(log, "sighup reload complete") {
			return "", fmt.Errorf("the commit was accepted:\n%s", log)
		}
		if !strings.Contains(log, "Ze has no connection to VPP") {
			return "the log does not say so", nil
		}
		return "", nil
	}); err != nil {
		return err
	}
	l.pass("the commit is refused while VPP is down")

	if err := l.awaitCondition("VPP is back", l.cardIsInVPP); err != nil {
		return err
	}
	if err := l.reloadZe(vrrpMoveConfigFile, withGroup); err != nil {
		return err
	}
	if err := l.awaitCondition("the group runs after the second commit", l.vrrpRunsInVPP); err != nil {
		return err
	}
	l.pass("the same commit is accepted when VPP is back, and the group runs")
	return nil
}

// cardIsInVPP answers what is missing until Ze has given the card its address in VPP, which
// needs a connection.
func (l *standaloneLab) cardIsInVPP() (string, error) {
	out, ok := l.vppctl(l.vpp, "show interface address")
	if !ok {
		return joined("VPP does not answer: ", strings.TrimSpace(out)), nil
	}
	if !strings.Contains(out, vrrpMoveCardCIDR) {
		return joined("VPP has no ", vrrpMoveCardCIDR, ": ", strings.TrimSpace(out)), nil
	}
	return "", nil
}
