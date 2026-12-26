// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- non-Linux deny-ACL stub callbacks
// Related: register_startup.go -- registers these callbacks on firewall-acl

//go:build !linux

package firewallvpp

import vppcomp "github.com/ze-software/ze/internal/component/vpp"

func bindWaitingTunnelDenyACL(_ *vppcomp.Connector, _ uint32) error {
	return nil
}

func removeWaitingTunnelDenyACL(_ *vppcomp.Connector, _ uint32) error {
	return nil
}

func sweepWaitingTunnelDenyACLs(_ *vppcomp.Connector, _ map[uint32]bool) error {
	return nil
}
