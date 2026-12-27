// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- VPP VRRP backend registration
// Related: verify.go -- VPP exact-or-reject config verifier
// Related: interface_roles.go -- VPP VRRP interface role provider

package vrrpvpp

import (
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/opererr"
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

// newDriver constructs the VPP VRRP runtime driver. Phase 1 wires verification,
// translation, startup requirements, and interface roles; runtime programming
// lands in Phase 2.
func newDriver(_ vrrp.BackendDeps) (vrrp.Driver, error) {
	return nil, opererr.New(
		"VPP VRRP runtime driver is not yet implemented",
		"VPP VRRP runtime reconciliation is not yet wired into this build phase",
		"set interface backend kernel",
	)
}
