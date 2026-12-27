// Design: docs/architecture/iface/README.md -- original-tree validator registration for VPP WireGuard plugin check
// Related: verify_wireguard.go -- verifyWireguardPluginTree implementation

package ifacevpp

import "github.com/ze-software/ze/internal/component/config"

// init registers the two WireGuard tree validators, so commit, reload, boot and
// `ze config validate` all refuse a WireGuard interface under backend vpp when
// vpp.plugins.wireguard is not true, and one that VPP could not send from.
func init() {
	if err := config.RegisterTreeValidator(wireguardTreeValidatorName, verifyWireguardPluginTree); err != nil {
		panic("BUG: iface-vpp: wireguard tree validator registration failed: " + err.Error())
	}
	if err := config.RegisterTreeValidator(wireguardSourceValidatorName, verifyWireguardSourceTree); err != nil {
		panic("BUG: iface-vpp: wireguard source validator registration failed: " + err.Error())
	}
	if err := config.RegisterTreeValidator(wireguardFWMarkValidatorName, verifyWireguardFWMarkTree); err != nil {
		panic("BUG: iface-vpp: wireguard fwmark validator registration failed: " + err.Error())
	}
}
