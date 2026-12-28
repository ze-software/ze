// Design: docs/architecture/testing/interop.md -- 3-NI cross-connect VPP bridge deployment configs

package testdeployment

import (
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	ccBridgeRedTable   = uint32(1001)
	ccBridgeBlueTable  = uint32(1002)
	ccBridgeGreenTable = uint32(1003)
)

// vppCCBridge3NIInitialConfig builds a 3-instance (red/blue/green) VPP
// configuration joined via three cross-connect pipes (xcr/xcb/xcg) into one
// VPP bridge domain br0, alongside three AF_PACKET endpoint interfaces so live
// unicast forwarding and L2 MAC learning across VPP can be measured.
func vppCCBridge3NIInitialConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n")
	tb.Str(ccVLANHostIfaceBlock("host-r-vpp", "10.10.1.1/24", "fd00:10:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b-vpp", "10.10.2.1/24", "fd00:10:2::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-g-vpp", "10.10.3.1/24", "fd00:10:3::1/64"))
	tb.Str(ccBridgePipeBlock("xcr", "xc-r-ni", "10.99.0.1/24", "xc-r-br"))
	tb.Str(ccBridgePipeBlock("xcb", "xc-b-ni", "10.99.0.2/24", "xc-b-br"))
	tb.Str(ccBridgePipeBlock("xcg", "xc-g-ni", "10.99.0.3/24", "xc-g-br"))
	tb.Str("    bridge br0 {\n")
	tb.Str("        member [ xc-r-br xc-b-br xc-g-br ];\n")
	tb.Str("    }\n}\n")
	tb.Str("network {\n")
	tb.Str(vrfNetworkInstanceBlock("red", ccBridgeRedTable, []string{"host-r-vpp", "xc-r-ni"},
		joined(vrfStaticRouteLine("10.10.2.0/24", "10.99.0.2"), vrfStaticRouteLine("10.10.3.0/24", "10.99.0.3"))))
	tb.Str(vrfNetworkInstanceBlock("blue", ccBridgeBlueTable, []string{"host-b-vpp", "xc-b-ni"},
		joined(vrfStaticRouteLine("10.10.1.0/24", "10.99.0.1"), vrfStaticRouteLine("10.10.3.0/24", "10.99.0.3"))))
	tb.Str(vrfNetworkInstanceBlock("green", ccBridgeGreenTable, []string{"host-g-vpp", "xc-g-ni"},
		joined(vrfStaticRouteLine("10.10.1.0/24", "10.99.0.1"), vrfStaticRouteLine("10.10.2.0/24", "10.99.0.2"))))
	tb.Str("}\n")
	return tb.String()
}

// vppCCBridge3NITornDownConfig removes bridge br0, all three cross-connects,
// and all three network instances for clean VPP teardown verification.
func vppCCBridge3NITornDownConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n}\n")
	return tb.String()
}

func ccBridgePipeBlock(xcName, niPort, niCIDR, brPort string) string {
	var tb textbuf.Buffer
	return tb.Str("    cross-connect ").Str(xcName).Str(" {\n").
		Str("        port ").Str(niPort).Str(" {\n").
		Str("            unit 0 {\n").
		Str("                ipv4 { address [ ").Str(niCIDR).Str(" ]; }\n").
		Str("            }\n        }\n").
		Str("        port ").Str(brPort).Str(" {\n").
		Str("        }\n    }\n").String()
}
