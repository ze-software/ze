// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Linux-only VPP recovery-end registration

//go:build linux

package firewallvpp

import (
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

func init() {
	if err := vppcomp.RegisterRecoveryCondition("firewall-vpp", checkFirewallVPPRecovery); err != nil {
		panic("BUG: firewallvpp: recovery condition registration failed: " + err.Error())
	}
}
