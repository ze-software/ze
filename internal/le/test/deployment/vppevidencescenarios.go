// Design: docs/architecture/testing/interop.md -- the seventeen real VPP proof scenarios
// Overview: vppevidence.go -- the run that drives these configurations
//
// The constants and configurations are data shared by the native scenarios.
// The parity test compares every value and every written file.
package testdeployment

import "github.com/ze-software/ze/internal/core/textbuf"

// The first sixteen producer scenarios, in execution order (telemetry-stat-groups
// is declared in vppevidencetelemetry.go as the seventeenth).
const (
	VPPScenarioIPsec                  = "ipsec"
	VPPScenarioIPv4FIB                = "ipv4-fib"
	VPPScenarioMPLSFIB                = "mpls-fib"
	VPPScenarioMPLSLabelPop           = "mpls-label-pop"
	VPPScenarioFIBECMP                = "fib-ecmp"
	VPPScenarioFIBStaleSweep          = "fib-stale-sweep"
	VPPScenarioFIBVRFTable            = "fib-vrf-table"
	VPPScenarioTrafficInterface       = "traffic-interface-class"
	VPPScenarioTrafficProtocol        = "traffic-protocol-class"
	VPPScenarioTrafficDSCP            = "traffic-dscp-class"
	VPPScenarioTrafficMultiClass      = "traffic-multi-class"
	VPPScenarioFirewall               = "firewall-acl"
	VPPScenarioFirewallNAT44          = "firewall-nat44"
	VPPScenarioFirewallLinksWait      = "firewall-links-wait"
	VPPScenarioFirewallLinksWaitPPPoE = "firewall-links-wait-pppoe"
	VPPScenarioFirewallLimitRate      = "firewall-limit-rate"
	VPPScenarioIPsecVPPTunnel         = "ipsec-vpp-tunnel"
	VPPScenarioMemoryTunnels          = "ipsec-wireguard-vpp-memory"
	VPPScenarioMemoryNoReadlink       = "vpp-memory-without-readlink"
)

// Values both the producer and the Go runner send to ze and VPP.
const (
	VPPFIBPrefix                    = "10.20.0.0/24"
	VPPNextHop                      = "10.0.0.1"
	VPPNextHopLoopAddress           = "10.0.0.254/24"
	VPPMPLSPrefix                   = "10.30.0.0/24"
	VPPMPLSLabel                    = 100
	VPPTrafficPolicerClass          = "default"
	VPPTrafficProtocolClass         = "tcp"
	VPPTrafficProtocolNumber        = 6
	VPPTrafficDSCPClass             = "cs6"
	VPPTrafficDSCPValue             = 48
	VPPTrafficMultiClassA           = "web"
	VPPTrafficMultiProtocolA        = 6
	VPPTrafficMultiClassB           = "dns"
	VPPTrafficMultiProtocolB        = 17
	VPPIPsecReportPrefix            = "ze-vpp-ipsec:"
	VPPIPsecSPI              uint64 = 0x11223344
	VPPIPsecInboundSPI       uint64 = 0x55667788
	VPPIPsecSalt                    = "0xdeadbeef"
	VPPIPsecCipherKey               = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f" //nolint:gosec // G101: a public fixed test vector
	VPPFirewallACLTag               = "ze/ze_wan/input"
)

// The fib-ecmp and fib-stale-sweep inputs. VPPFIBSourceName is the VPP FIB
// source fib-vpp registers and installs every IP route under
// (fibSourceName, internal/plugins/fib/vpp/routesource.go).
const (
	VPPFIBSourceName           = "ze-fib-vpp"
	VPPECMPPrefix              = "10.28.0.0/24"
	VPPECMPLoopAddressA        = "10.28.98.254/24"
	VPPECMPNextHopA            = "10.28.98.1"
	VPPECMPLoopAddressB        = "10.28.99.254/24"
	VPPECMPNextHopB            = "10.28.99.1"
	VPPStaleSweepPrefix        = "10.29.0.0/24"
	VPPStaleSweepControlPrefix = "10.29.1.0/24"
	VPPStaleSweepLoopAddress   = "10.29.99.254/24"
	VPPStaleSweepNextHop       = "10.29.99.1"
)

const vppExternalConfig = `vpp {
    enabled true;
    api-socket /run/vpp/api.sock;
    stats { socket-path /run/vpp/stats.sock; }
}
`

func vppManagedEvidenceConfig(startupCLI string) string {
	return vppManagedBlock(startupCLI, false, false, false)
}

func vppFIBConfigWithPorts(mpls bool, portsCLI string) string {
	var tb textbuf.Buffer
	if mpls {
		tb.Str(`bgp {
    peer peer1 {
        connection {
            remote { ip 127.0.0.1; }
            local  { ip 127.0.0.1; accept false; }
        }
        session {
            asn { local 1; remote 1; }
            router-id 1.2.3.4;
            family {
                ipv4/unicast { prefix { maximum 10000; } }
                ipv4/mpls-label { prefix { maximum 10000; } }
            }
            capability { graceful-restart disable; }
        }
        behavior { group-updates disable; }
    }
}

`)
	} else {
		tb.Str(`bgp {
    peer peer1 {
        connection {
            remote { ip 127.0.0.1; }
            local  { ip 127.0.0.1; accept false; }
        }
        session {
            asn { local 1; remote 1; }
            router-id 1.2.3.4;
            family { ipv4/unicast { prefix { maximum 10000; } } }
            capability { graceful-restart disable; }
        }
        behavior { group-updates disable; }
    }
}

`)
	}
	tb.Str(vppManagedEvidenceConfig(portsCLI)).Str(`interface {
    backend vpp;
}
fib {
    vpp { }
}
`)
	return tb.String()
}

// vppStaticRoute is one main-table static route rendered into a VPP FIB
// evidence configuration.
type vppStaticRoute struct {
	prefix   string
	nextHops []string
}

// vppStaticFIBConfig answers a Ze configuration with external VPP, fib-vpp
// enabled, and the given main-table static routes. An empty routes slice omits
// the static block so a reload withdraws every previously programmed route.
func vppStaticFIBConfig(routes []vppStaticRoute) string {
	var tb textbuf.Buffer
	tb.Str(vppExternalConfig).Byte('\n').Str("interface {\n    backend vpp;\n}\n\nfib {\n    vpp { }\n}\n")
	renderStaticFIBRoutes(&tb, routes)
	return tb.String()
}

func vppStaticFIBConfigWithPorts(routes []vppStaticRoute, portsCLI string) string {
	var tb textbuf.Buffer
	tb.Str(vppManagedEvidenceConfig(portsCLI)).Str("interface {\n    backend vpp;\n}\nfib {\n    vpp { }\n}\n")
	renderStaticFIBRoutes(&tb, routes)
	return tb.String()
}

func renderStaticFIBRoutes(tb *textbuf.Buffer, routes []vppStaticRoute) {
	if len(routes) == 0 {
		return
	}
	tb.Str("\nstatic {\n    table default {\n")
	for _, route := range routes {
		tb.Str("        route ").Str(route.prefix).Str(" {\n            next {\n")
		for _, hop := range route.nextHops {
			tb.Str("                hop ").Str(hop).Str(" { }\n")
		}
		tb.Str("            }\n        }\n")
	}
	tb.Str("    }\n}\n")
}

// The mpls-label-pop inputs. The packet-generator interface is the one ze
// enables MPLS input on, so a frame it injects is accepted only because ze
// enforced `mpls { enabled true; }` in VPP. LDP runs Hello discovery on the
// container's Linux loopback, which offers no advertisable prefix
// (advertisablePrefix in internal/plugins/ldp/local.go), so the LSR-ID host
// route is the only FEC LDP originates and its local label is the only one
// table 0 holds above the reserved range.
const (
	VPPMPLSPopInterface    = "pg0"
	VPPMPLSPopInterfaceMAC = "02:fe:00:00:30:01"
	VPPMPLSPopLSRID        = "10.0.0.1"
	// VPPMPLSPopUnprogrammedLabel is the control frame's label: LDP allocates
	// upward from 16 and this run binds one FEC, so no entry holds it.
	VPPMPLSPopUnprogrammedLabel uint32 = 999999
)

// vppMPLSLabelPopConfig is LDP over the VPP backend with no fib block, so the
// engine, not the config, chooses fib-vpp as the label writer. withLDP false
// is the reload that removes LDP and must remove its label entries.
func vppMPLSLabelPopConfig(withLDP bool) string {
	return vppMPLSLabelPopConfigWithPorts(withLDP, "")
}

func vppMPLSLabelPopConfigWithPorts(withLDP bool, portsCLI string) string {
	var tb textbuf.Buffer
	tb.Str(vppManagedEvidenceConfig(portsCLI)).Byte('\n').Str("interface {\n    backend vpp;\n    ethernet ").Str(VPPMPLSPopInterface).
		Str(" {\n        unit default { mpls { enabled true; } }\n    }\n}\n")
	if withLDP {
		tb.Byte('\n').Str("ldp {\n    lsr-id ").Str(VPPMPLSPopLSRID).Str(";\n    transport-address ").
			Str(VPPMPLSPopLSRID).Str(";\n    interfaces lo;\n}\n")
	}
	return tb.String()
}

func vppTrafficConfig(iface, kind string, withInterface bool) string {
	var tb textbuf.Buffer
	tb.Str(vppExternalConfig).Byte('\n').Str("interface {\n    backend vpp;\n}\n\ntraffic {\n    control {\n        backend vpp;\n")
	if withInterface {
		tb.Str("        interface ").Str(iface).Str(" {\n            qdisc {\n                type htb;\n")
		switch kind {
		case VPPScenarioTrafficInterface:
			tb.Str("                default-class ").Str(VPPTrafficPolicerClass).Str(";\n").
				Str("                class ").Str(VPPTrafficPolicerClass).Str(` {
                    rate 1mbit;
                    ceil 2mbit;
                }
`)
		case VPPScenarioTrafficProtocol:
			tb.Str("                default-class ").Str(VPPTrafficProtocolClass).Str(";\n").
				Str("                class ").Str(VPPTrafficProtocolClass).Str(` {
                    rate 1mbit;
                    ceil 2mbit;
                    match protocol { value `).Int(VPPTrafficProtocolNumber).Str(`; }
                }
`)
		case VPPScenarioTrafficDSCP:
			tb.Str("                default-class ").Str(VPPTrafficDSCPClass).Str(";\n").
				Str("                class ").Str(VPPTrafficDSCPClass).Str(` {
                    rate 1mbit;
                    ceil 2mbit;
                    match dscp { value `).Int(VPPTrafficDSCPValue).Str(`; }
                }
`)
		case VPPScenarioTrafficMultiClass:
			tb.Str("                class ").Str(VPPTrafficMultiClassA).Str(` {
                    rate 10mbit;
                    ceil 100mbit;
                    match protocol { value `).Int(VPPTrafficMultiProtocolA).Str(`; }
                }
`).Str("                class ").Str(VPPTrafficMultiClassB).Str(` {
                    rate 1mbit;
                    ceil 100mbit;
                    match protocol { value `).Int(VPPTrafficMultiProtocolB).Str(`; }
                }
`)
		}
		tb.Str("            }\n        }\n")
	}
	tb.Str("    }\n}\n")
	return tb.String()
}

func vppFirewallConfig(withRules bool) string {
	var tb textbuf.Buffer
	tb.Str(vppExternalConfig).Byte('\n').Str("interface {\n    backend vpp;\n}\n\nfirewall {\n    backend vpp;\n")
	if withRules {
		tb.Str(`    table wan {
        family inet;
        chain input {
            type filter;
            hook input;
            priority 0;
            policy drop;
            term allow-ssh {
                when {
                    protocol tcp;
                    destination-port 22;
                }
                then {
                    accept;
                }
            }
            term drop-all {
                then {
                    drop;
                }
            }
        }
    }
`)
	}
	tb.Str("}\n")
	return tb.String()
}

func vppPolicerName(iface, class string) string {
	var tb textbuf.Buffer
	return tb.Str("ze/").Str(iface).Byte('/').Str(class).String()
}
