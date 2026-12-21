// Design: docs/guide/vpp.md -- original-tree validator registration for VPP LACP plugin check
// Related: verify_lacp.go -- verifyLACPPluginTree implementation

package ifacevpp

import "github.com/ze-software/ze/internal/component/config"

// init registers the VPP LACP plugin tree validator so commit, reload, boot
// and `ze config validate` all refuse 802.3ad bonds under backend vpp when
// vpp.plugins.lacp is not true.
func init() {
	if err := config.RegisterTreeValidator(lacpTreeValidatorName, verifyLACPPluginTree); err != nil {
		panic("BUG: iface-vpp: lacp tree validator registration failed: " + err.Error())
	}
}
