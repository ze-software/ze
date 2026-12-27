// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP backend registration
// Related: verify.go -- VPP exact-or-reject config verifier
// Related: driver.go -- VPP VRRP runtime driver
// Related: interface_roles.go -- VPP VRRP interface role provider

package vrrpvpp

import (
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/plugins/vrrp"
)

func init() {
	if err := vrrp.RegisterBackend(vrrp.BackendVPP, Verify, newDriver); err != nil {
		panic("BUG: vrrpvpp: backend registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, interfaceRoleUsages); err != nil {
		panic("BUG: vrrpvpp: interface role provider registration failed: " + err.Error())
	}
}

func newDriver(deps vrrp.BackendDeps) (vrrp.Driver, error) {
	return NewDriver(deps)
}
