// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- Backend registration

package firewallvpp

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

func init() {
	if err := firewall.RegisterBackend("vpp", newBackend); err != nil {
		panic("BUG: firewallvpp: registration failed: " + err.Error())
	}
	if err := firewall.RegisterVerifier("vpp", Verify); err != nil {
		panic("BUG: firewallvpp: verifier registration failed: " + err.Error())
	}
	if err := vppcomp.RegisterInterfaceRoleProvider(interfaceRoleProviderName, interfaceRoleUsages); err != nil {
		panic("BUG: firewallvpp: interface role provider registration failed: " + err.Error())
	}
	if err := config.RegisterTreeValidator(natMasqueradeTreeValidatorName, verifyVPPNATTree); err != nil {
		panic("BUG: firewallvpp: NAT tree validator registration failed: " + err.Error())
	}
}
