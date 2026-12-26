// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- deny ACL for waiting tunnels
// Related: register_startup.go -- registers these callbacks on firewall-acl

//go:build linux

package firewallvpp

import vppcomp "github.com/ze-software/ze/internal/component/vpp"

// bindWaitingTunnelDenyACL binds a deny-all ACL on a newly created tunnel
// before its addresses are configured. Phase 1 wiring stub; Phase 2 programs
// the ACL under the firewall ACL lock.
func bindWaitingTunnelDenyACL(_ *vppcomp.Connector, _ uint32) error {
	return nil
}

// removeWaitingTunnelDenyACL detaches and deletes the deny-all ACL on a
// waiting tunnel during link release. Phase 1 wiring stub; Phase 2 programs
// the removal under the firewall ACL lock.
func removeWaitingTunnelDenyACL(_ *vppcomp.Connector, _ uint32) error {
	return nil
}

// sweepWaitingTunnelDenyACLs deletes leftover deny-all ACLs whose tunnels are
// not in keepWaiting. Phase 1 wiring stub; Phase 2 sweeps VPP under the
// firewall ACL lock.
func sweepWaitingTunnelDenyACLs(_ *vppcomp.Connector, _ map[uint32]bool) error {
	return nil
}
