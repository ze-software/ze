// Design: docs/architecture/testing/interop.md -- live VPP multi-instance NAT44-ED overlapping subnet configs

package testdeployment

import (
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	nat44MultiRedTable  = uint32(1001)
	nat44MultiBlueTable = uint32(1002)
)

// vppFirewallNAT44MultiNIInitialConfig builds a 2-instance (`red` table 1001,
// `blue` table 1002) VPP deployment with identical overlapping 10.0.0.0/24
// LANs (`lan-red`, `lan-blue`) and isolated WAN links (`wan-red` running SNAT
// + DNAT, `wan-blue` running reactive masquerade + DNAT).
func vppFirewallNAT44MultiNIInitialConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n")
	tb.Str(ccVLANHostIfaceBlock("host-r-lan", "10.0.0.1/24", "fd00:10:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-r-wan", "198.51.100.1/24", "fd00:51:100::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b-lan", "10.0.0.1/24", "fd00:20:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-b-wan", "203.0.113.20/24", "fd00:113:20::1/64"))
	tb.Str("}\n")
	tb.Str("network {\n")
	tb.Str(vrfNetworkInstanceBlock("red", nat44MultiRedTable, []string{"host-r-lan", "host-r-wan"}, ""))
	tb.Str(vrfNetworkInstanceBlock("blue", nat44MultiBlueTable, []string{"host-b-lan", "host-b-wan"}, ""))
	tb.Str("}\n")
	tb.Str(`firewall {
    backend vpp;
    table nat {
        family ip;
        chain post {
            type nat;
            hook postrouting;
            priority 100;
            policy accept;
            term red-snat {
                when {
                    output-interface host-r-wan;
                    output-network-instance red;
                }
                then { snat { to "198.51.100.10-198.51.100.11"; } }
            }
            term blue-masq {
                when {
                    output-interface host-b-wan;
                    output-network-instance blue;
                }
                then { masquerade; }
            }
        }
        chain pre {
            type nat;
            hook prerouting;
            priority -100;
            policy accept;
            term red-dnat {
                when {
                    input-interface host-r-wan;
                    input-network-instance red;
                    destination-address 198.51.100.10/32;
                    protocol tcp;
                    destination-port 8080;
                }
                then { dnat { to "10.0.0.2:8080"; } }
            }
            term blue-dnat {
                when {
                    input-interface host-b-wan;
                    input-network-instance blue;
                    destination-address 203.0.113.20/32;
                    protocol tcp;
                    destination-port 8080;
                }
                then { dnat { to "10.0.0.2:8080"; } }
            }
        }
    }
}
`)
	return tb.String()
}

// vppFirewallNAT44MultiNIRedOnlyConfig removes instance blue and its NAT terms
// while preserving instance red (`table 1001`).
func vppFirewallNAT44MultiNIRedOnlyConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n")
	tb.Str(ccVLANHostIfaceBlock("host-r-lan", "10.0.0.1/24", "fd00:10:1::1/64"))
	tb.Str(ccVLANHostIfaceBlock("host-r-wan", "198.51.100.1/24", "fd00:51:100::1/64"))
	tb.Str("}\n")
	tb.Str("network {\n")
	tb.Str(vrfNetworkInstanceBlock("red", nat44MultiRedTable, []string{"host-r-lan", "host-r-wan"}, ""))
	tb.Str("}\n")
	tb.Str(`firewall {
    backend vpp;
    table nat {
        family ip;
        chain post {
            type nat;
            hook postrouting;
            priority 100;
            policy accept;
            term red-snat {
                when {
                    output-interface host-r-wan;
                    output-network-instance red;
                }
                then { snat { to "198.51.100.10-198.51.100.11"; } }
            }
        }
    }
}
`)
	return tb.String()
}

// vppFirewallNAT44MultiNITornDownConfig removes all NAT terms and VRFs for clean
// VPP teardown verification.
func vppFirewallNAT44MultiNITornDownConfig() string {
	var tb textbuf.Buffer
	tb.Str(vppBase)
	tb.Str("interface {\n    backend vpp;\n}\n")
	return tb.String()
}
