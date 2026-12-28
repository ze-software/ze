// Design: docs/architecture/testing/interop.md -- cross-connect VLAN multiplexing proof on real VPP
// Related: vppifacevrf.go -- base VRF isolation and pipe cross-connect proof
// Related: internal/plugins/iface/vpp/pipe.go -- createXCVLANLocked, deletePipeLocked

package testdeployment

import (
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	ccVLANRed10Table  = uint32(1001)
	ccVLANBlue10Table = uint32(1002)
	ccVLANRed20Table  = uint32(1003)
	ccVLANBlue20Table = uint32(1004)
)

// vppCCVLANInitialConfig builds a Ze configuration with one cross-connect
// (`xc0`: `xc-a` <-> `xc-b`) carrying two VLAN units (`vlan-id 10` in
// `red-10`/`blue-10` and `vlan-id 20` in `red-20`/`blue-20`) alongside four
// AF_PACKET endpoint interfaces so real IPv4 and IPv6 traffic traverses each
// per-VLAN pipe independently.
func vppCCVLANInitialConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n")
	tb.Str(ccVLANHostIfaceBlock("host-r10-vpp", "10.10.1.1/24", "fd00:10:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b10-vpp", "10.10.2.1/24", "fd00:10:2::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-r20-vpp", "10.20.1.1/24", "fd00:20:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b20-vpp", "10.20.2.1/24", "fd00:20:2::1/64"))
	tb.Str("    cross-connect xc0 {\n")
	tb.Str("        port xc-a {\n")
	tb.Str(ccVLANUnitBlock("10", "10.254.10.1/30", "fd00:254:10::1/126"))
	tb.Str(ccVLANUnitBlock("20", "10.254.20.1/30", "fd00:254:20::1/126"))
	tb.Str("        }\n")
	tb.Str("        port xc-b {\n")
	tb.Str(ccVLANUnitBlock("10", "10.254.10.2/30", "fd00:254:10::2/126"))
	tb.Str(ccVLANUnitBlock("20", "10.254.20.2/30", "fd00:254:20::2/126"))
	tb.Str("        }\n")
	tb.Str("    }\n}\n")
	tb.Str("network {\n")
	tb.Str(vrfNetworkInstanceBlock("red-10", ccVLANRed10Table, []string{"host-r10-vpp", "xc-a.10"},
		joined(vrfStaticRouteLine("10.10.2.0/24", "10.254.10.2"), vrfStaticRouteLine("fd00:10:2::/64", "fd00:254:10::2"))))
	tb.Str(vrfNetworkInstanceBlock("blue-10", ccVLANBlue10Table, []string{"host-b10-vpp", "xc-b.10"},
		joined(vrfStaticRouteLine("10.10.1.0/24", "10.254.10.1"), vrfStaticRouteLine("fd00:10:1::/64", "fd00:254:10::1"))))
	tb.Str(vrfNetworkInstanceBlock("red-20", ccVLANRed20Table, []string{"host-r20-vpp", "xc-a.20"},
		joined(vrfStaticRouteLine("10.20.2.0/24", "10.254.20.2"), vrfStaticRouteLine("fd00:20:2::/64", "fd00:254:20::2"))))
	tb.Str(vrfNetworkInstanceBlock("blue-20", ccVLANBlue20Table, []string{"host-b20-vpp", "xc-b.20"},
		joined(vrfStaticRouteLine("10.20.1.0/24", "10.254.20.1"), vrfStaticRouteLine("fd00:20:1::/64", "fd00:254:20::1"))))
	tb.Str("}\n")
	return tb.String()
}

// vppCCVLANOnly10Config drops VLAN 20 and instances red-20/blue-20 while
// preserving VLAN 10 and base cross-connect xc0.
func vppCCVLANOnly10Config() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n")
	tb.Str(ccVLANHostIfaceBlock("host-r10-vpp", "10.10.1.1/24", "fd00:10:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b10-vpp", "10.10.2.1/24", "fd00:10:2::1/64"))
	tb.Str("    cross-connect xc0 {\n")
	tb.Str("        port xc-a {\n")
	tb.Str(ccVLANUnitBlock("10", "10.254.10.1/30", "fd00:254:10::1/126"))
	tb.Str("        }\n")
	tb.Str("        port xc-b {\n")
	tb.Str(ccVLANUnitBlock("10", "10.254.10.2/30", "fd00:254:10::2/126"))
	tb.Str("        }\n")
	tb.Str("    }\n}\n")
	tb.Str("network {\n")
	tb.Str(vrfNetworkInstanceBlock("red-10", ccVLANRed10Table, []string{"host-r10-vpp", "xc-a.10"},
		joined(vrfStaticRouteLine("10.10.2.0/24", "10.254.10.2"), vrfStaticRouteLine("fd00:10:2::/64", "fd00:254:10::2"))))
	tb.Str(vrfNetworkInstanceBlock("blue-10", ccVLANBlue10Table, []string{"host-b10-vpp", "xc-b.10"},
		joined(vrfStaticRouteLine("10.10.1.0/24", "10.254.10.1"), vrfStaticRouteLine("fd00:10:1::/64", "fd00:254:10::1"))))
	tb.Str("}\n")
	return tb.String()
}

// vppCCVLANTornDownConfig removes cross-connect xc0 and both VRFs so VPP
// tears down remaining per-VLAN and base pipe instances atomically.
func vppCCVLANTornDownConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n}\n")
	return tb.String()
}

func ccVLANHostIfaceBlock(name, v4CIDR, v6CIDR string) string {
	var tb textbuf.Buffer
	return tb.Str("    ethernet ").Str(name).Str(" {\n        unit 0 {\n").
		Str("            ipv4 { address [ ").Str(v4CIDR).Str(" ]; }\n").
		Str("            ipv6 { address [ ").Str(v6CIDR).Str(" ]; }\n").
		Str("        }\n    }\n").String()
}

func ccVLANUnitBlock(vlanID, v4CIDR, v6CIDR string) string {
	var tb textbuf.Buffer
	return tb.Str("            unit ").Str(vlanID).Str(" {\n").
		Str("                vlan-id ").Str(vlanID).Str(";\n").
		Str("                ipv4 { address [ ").Str(v4CIDR).Str(" ]; }\n").
		Str("                ipv6 { address [ ").Str(v6CIDR).Str(" ]; }\n").
		Str("            }\n").String()
}
