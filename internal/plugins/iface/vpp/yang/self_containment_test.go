// Design: docs/architecture/iface/README.md -- VPP interface YANG self-containment

package yang

import (
	"strings"
	"testing"

	ifaceyang "github.com/ze-software/ze/internal/component/iface/yang"
)

func TestVPPCmdSchemaOwnsShowVPP(t *testing.T) {
	for _, want := range []string{
		`ze:command "ze-iface:show-vpp-trace-start"`,
		`ze:command "ze-iface:show-vpp-trace-show"`,
		`ze:command "ze-iface:show-vpp-trace-clear"`,
		`ze:command "ze-iface:show-vpp-runtime"`,
		"container vpp",
		"container trace",
		"container runtime",
	} {
		if !strings.Contains(ZeVPPCmd.SourceText(), want) {
			t.Errorf("ze-vpp-cmd.yang must declare %q so removing vpp removes the surface", want)
		}
	}
}

// VALIDATES: VPP-only WireGuard source-address lives in the ze_vpp-gated augment
// module rather than always-on ze-iface-conf.yang.
// PREVENTS: builds without ze_vpp carrying a VPP-only setting.
func TestIfaceVPPConfOwnsWireguardSourceAddress(t *testing.T) {
	for _, want := range []string{
		`augment "/iface:interface/iface:wireguard"`,
		"leaf source-address",
		`ze:backend "vpp"`,
	} {
		if !strings.Contains(ZeIfaceVPPConf.SourceText(), want) {
			t.Errorf("ze-iface-vpp-conf.yang must declare %q so removing ze_vpp removes the leaf", want)
		}
	}
	if strings.Contains(ifaceyang.ZeIfaceConf.SourceText(), "leaf source-address") {
		t.Error("ze-iface-conf.yang must not declare VPP-only leaf source-address; it belongs in ze-iface-vpp-conf.yang")
	}
}
