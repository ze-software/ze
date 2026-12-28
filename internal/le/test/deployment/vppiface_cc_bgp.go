// Design: docs/architecture/testing/interop.md -- VPP cross-connect BGP and LCP deployment configs

package testdeployment

import (
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	ccBGPRedTable  = uint32(1001)
	ccBGPBlueTable = uint32(1002)
	ccBGPPortA     = "xc-a"
	ccBGPPortB     = "xc-b"
	ccBGPPortA10   = "xc-a.10"
	ccBGPPortB10   = "xc-b.10"
)

// vppCCBGPInitialConfig builds a single-daemon VPP configuration connecting
// named network instances red (table 1001) and blue (table 1002) via an
// unbridged cross-connect xc0 (base ports xc-a/xc-b plus VLAN 10 units
// xc-a.10/xc-b.10) with host LCP mirroring and fib kernel enabled so both
// single-hop eBGP (TTL=1) and per-VLAN LCP TAP traffic run across VPP.
func vppCCBGPInitialConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBaseLCP)
	tb.Str("fib {\n    kernel { }\n    vpp { }\n}\n")
	tb.Str("interface {\n    backend vpp;\n")
	tb.Str(ccVLANHostIfaceBlock("host-r-vpp", "10.10.1.1/24", "fd00:10:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b-vpp", "10.10.2.1/24", "fd00:10:2::1/64"))
	tb.Str("    cross-connect xc0 {\n")
	tb.Str("        port xc-a {\n")
	tb.Str("            unit 0 {\n")
	tb.Str("                ipv4 { address [ 10.254.0.1/30 ]; }\n")
	tb.Str("            }\n")
	tb.Str("            unit 10 {\n")
	tb.Str("                vlan-id 10;\n")
	tb.Str("                ipv4 { address [ 10.254.10.1/30 ]; }\n")
	tb.Str("            }\n")
	tb.Str("        }\n")
	tb.Str("        port xc-b {\n")
	tb.Str("            unit 0 {\n")
	tb.Str("                ipv4 { address [ 10.254.0.2/30 ]; }\n")
	tb.Str("            }\n")
	tb.Str("            unit 10 {\n")
	tb.Str("                vlan-id 10;\n")
	tb.Str("                ipv4 { address [ 10.254.10.2/30 ]; }\n")
	tb.Str("            }\n")
	tb.Str("        }\n")
	tb.Str("    }\n}\n")
	tb.Str("network {\n")
	tb.Str(ccBGPInstanceBlock("red", ccBGPRedTable, []string{"host-r-vpp", ccBGPPortA, ccBGPPortA10},
		"10.254.0.1", 65001, "10.254.0.1", "to-blue", 65002, "10.254.0.2"))
	tb.Str(ccBGPInstanceBlock("blue", ccBGPBlueTable, []string{"host-b-vpp", ccBGPPortB, ccBGPPortB10},
		"10.254.0.2", 65002, "10.254.0.2", "to-red", 65001, "10.254.0.1"))
	tb.Str("}\n")
	return tb.String()
}

// vppCCBGPTornDownConfig removes both network instances and cross-connect xc0
// so VPP and Linux tear down pipes, BVI loopbacks, private BDs, LCP TAPs, and
// mirrored VRFs cleanly.
func vppCCBGPTornDownConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBaseLCP)
	tb.Str("fib {\n    kernel { }\n    vpp { }\n}\n")
	tb.Str("interface {\n    backend vpp;\n}\n")
	return tb.String()
}

func ccBGPInstanceBlock(
	name string,
	table uint32,
	ifaces []string,
	routerID string,
	localAS uint32,
	localIP string,
	peerName string,
	remoteAS uint32,
	remoteIP string,
) string {
	var tb textbuf.Buffer
	tb.Str("    instance ").Str(name).Str(" {\n")
	tb.Str("        table ").Int(int64(table)).Str(";\n")
	tb.Str("        interface [ ").Str(joinedSpace(ifaces)).Str(" ];\n")
	tb.Str("        bgp {\n")
	tb.Str("            router-id ").Str(routerID).Str(";\n")
	tb.Str("            session { asn { local ").Int(int64(localAS)).Str("; } }\n")
	tb.Str("            peer ").Str(peerName).Str(" {\n")
	tb.Str("                session {\n")
	tb.Str("                    asn { local ").Int(int64(localAS)).Str("; remote ").Int(int64(remoteAS)).Str("; }\n")
	tb.Str("                    family { ipv4/unicast { prefix { maximum 1000; } } }\n")
	tb.Str("                }\n")
	tb.Str("                connection {\n")
	tb.Str("                    local { ip ").Str(localIP).Str("; }\n")
	tb.Str("                    remote { ip ").Str(remoteIP).Str("; }\n")
	tb.Str("                }\n")
	tb.Str("                filter {\n")
	tb.Str("                    import { final accept; }\n")
	tb.Str("                    export { final accept; }\n")
	tb.Str("                }\n")
	tb.Str("            }\n")
	tb.Str("        }\n")
	tb.Str("        redistribute {\n")
	tb.Str("            destination bgp {\n")
	tb.Str("                import connected { }\n")
	tb.Str("            }\n")
	tb.Str("        }\n")
	tb.Str("    }\n")
	return tb.String()
}

func joinedSpace(items []string) string {
	var tb textbuf.Buffer
	for i, item := range items {
		if i > 0 {
			tb.Byte(' ')
		}
		tb.Str(item)
	}
	return tb.String()
}
