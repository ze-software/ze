// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the scenarios that start on these configurations

package testdeployment

import (
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// The network of a scenario. The router is .1 everywhere and the other end .9.
//
//	neighbor (FRR) cable0 -- tap2 [ VPP ] tap3 -- cable1 host
//
// VPP makes each cable as a TAP whose Linux end moves into the container of the
// other end. VPP names the interface tap<id>, and the configuration of Ze gives
// it another name through os-name. tap4 has no other end: a bond takes it.
const (
	bgpPortVPP   = "tap2"
	bgpSideVPP   = "tap3"
	bgpSpareVPP  = "tap4"
	bgpPortCable = "cable0"
	bgpSideCable = "cable1"
	// bgpSpareCable is the end of the last port that VPP makes.
	bgpSpareCable = "cable2"
	bgpVLANCable  = "cable0.100"
	bgpPort       = "port0"
	bgpVLAN       = "port0.100"

	bgpPort4     = "198.18.77.1"
	bgpPort6     = "2001:db8:77::1"
	bgpVLAN4     = "198.18.79.1"
	bgpVLAN6     = "2001:db8:79::1"
	bgpSide4     = "198.18.78.1"
	bgpNeighbor4 = "198.18.77.9"
	bgpNeighbor6 = "2001:db8:77::9"
	bgpNeighV4   = "198.18.79.9"
	bgpNeighV6   = "2001:db8:79::9"
	bgpHost4     = "198.18.78.9"
	bgpSide6     = "2001:db8:78::1"
	bgpHost6     = "2001:db8:78::9"

	bgpPortNet  = "198.18.77.0/24"
	bgpSideNet  = "198.18.78.0/24"
	bgpSideNet6 = "2001:db8:78::/64"

	// FRR announces each prefix over one session only, and holds its .1.
	bgpLearnedPort   = "203.0.113.0/24"
	bgpLearnedPortIP = "203.0.113.1"
	bgpLearnedVLAN   = "198.51.100.0/24"
	bgpLearnedVLANIP = "198.51.100.1"
	bgpLearnedPort6  = "2001:db8:c1::/48"
	bgpLearnedVLAN6  = "2001:db8:c2::/48"
	// The static route of Ze. FRR holds the address and does not announce it.
	bgpStatic   = "192.0.2.0/24"
	bgpStaticIP = "192.0.2.1"
)

// bgpSocketEarly is where VPP opens its API socket. Ze knows it under the usual
// name, which the lab makes once the ports exist (openSocketLate).
const (
	bgpSocketEarly = "/run/vpp/api.early"
	bgpSocket      = "/run/vpp/api.sock"
)

// bgpPortsCLI is what VPP runs as it starts. On a router the ports are cards that
// VPP has before it opens its API. VPP can answer the API before it has run this.
const bgpPortsCLI = `create tap id 2 host-if-name cable0
create tap id 3 host-if-name cable1
create tap id 4 host-if-name cable2
`

// bgpStartupConfig is the startup file of the shared proof with the ports
// added. Without linuxCP it leaves the two Linux control plane plugins out.
func bgpStartupConfig(linuxCP bool) string {
	base := vppIfaceStartupConfig
	if !linuxCP {
		base = VPPStartupConfig
	}
	base = strings.Replace(base, "socket-name "+bgpSocket+"\n", "socket-name "+bgpSocketEarly+"\n", 1)
	return strings.Replace(base, "unix {\n", "unix {\n  startup-config /run/vpp/ports.cli\n", 1)
}

const bgpPortsCLIPath = vppMount + "/ports.cli"

// bgpVPPBlock is the vpp block of the shared proof. lcp is empty unless the
// scenario is about a setting of the Linux control plane.
func bgpVPPBlock(lcp string) string { return bgpVPPBlockWith(lcp, "vpp { }") }

// bgpVPPBlockWith also names the places Ze writes its routes to.
func bgpVPPBlockWith(lcp, fib string) string {
	return joined(`vpp {
    enabled true;
    api-socket /run/vpp/api.sock;
    stats { socket-path /run/vpp/stats.sock; }
    plugins { wireguard true; }
`, lcp, "}\nfib {\n    ", fib, "\n}\n")
}

// bgpManagedVPPBlock renders a managed VPP block using bgpPortsCLIPath and
// default vpp FIB routing.
func bgpManagedVPPBlock(lcp string) string { return bgpManagedVPPBlockWith(lcp, "vpp { }") }

// bgpManagedVPPBlockWith renders a managed VPP block using bgpPortsCLIPath
// and custom fib routing.
func bgpManagedVPPBlockWith(lcp, fib string) string {
	return bgpManagedVPPBlockWithPorts(bgpPortsCLIPath, lcp, fib)
}

// bgpManagedVPPBlockWithPorts renders a managed VPP block using portsCLI plus
// fib configuration, omitting lcp when lcp is empty.
func bgpManagedVPPBlockWithPorts(portsCLI, lcp, fib string) string {
	return joined(`vpp {
    enabled true;
    api-socket `, vppManagedAPISock, `;
    stats { segment-size 16M; socket-path `, vppManagedStatsSock, `; }
    cpu { poll-sleep 1ms; }
    memory { main-heap 128M; buffers 8192; hugepage-size default; }
    plugins { dpdk false; wireguard true; }
    startup-cli-file `, portsCLI, `;
`, lcp, "}\nfib {\n    ", fib, "\n}\n")
}

// bgpInterfaces wraps interface entries in the VPP backend.
func bgpInterfaces(entries ...string) string {
	return joined("interface {\n    backend vpp;\n", joined(entries...), "}\n")
}

// bgpEntry is one entry of a kind, such as ethernet or dummy.
func bgpEntry(kind, name string, body ...string) string {
	return joined("    ", kind, " ", name, " {\n", joined(body...), "    }\n")
}

func bgpEthernet(name, device string, body ...string) string {
	return bgpEntry("ethernet", name, "        os-name ", device, ";\n", joined(body...))
}

// bgpUnit is one unit with its addresses, and a VLAN when id is set.
func bgpUnit(id string, addresses ...string) string {
	var tb textbuf.Buffer
	if id == "" {
		tb.Str("        unit default {\n")
	} else {
		tb.Str("        unit v").Str(id).Str(" {\n            vlan-id ").Str(id).Str(";\n")
	}
	for _, address := range addresses {
		family := "ipv4"
		if strings.Contains(address, ":") {
			family = "ipv6"
		}
		tb.Str("            ").Str(family).Str(" { address [ ").Str(address).Str(" ]; }\n")
	}
	return tb.Str("        }\n").String()
}

// bgpSideEntry is the port the traffic of a scenario comes in by.
var bgpSideEntry = bgpEthernet(bgpSide, bgpSideVPP, bgpUnit("", bgpSide4+"/24"))

// The units of the port toward FRR.
var (
	bgpPortUnit = bgpUnit("", bgpPort4+"/24", bgpPort6+"/64")
	bgpVLANUnit = bgpUnit("100", bgpVLAN4+"/24", bgpVLAN6+"/64")
)

// bgpPeer is one session of Ze. When dials is false, only FRR opens it.
type bgpPeer struct {
	name   string
	local  string
	remote string
	dials  bool
	// oneHop gives the packets of Ze a TTL of 1, as FRR does with its own.
	oneHop bool
	// far is a neighbor behind the next router: FRR uses its loopback address.
	far bool
	// sender is the second Ze, which sends SRv6 service routes.
	sender bool
}

// bgpPeers are the four sessions with FRR, the two of the port first. FRR is
// passive on the two that Ze dials, so each session shows who opened it. The
// port and the VLAN have one of each kind, and so has each family.
var bgpPeers = []bgpPeer{
	{name: "port4", local: bgpPort4, remote: bgpNeighbor4, dials: true},
	{name: "port6", local: bgpPort6, remote: bgpNeighbor6},
	{name: "vlan4", local: bgpVLAN4, remote: bgpNeighV4},
	{name: "vlan6", local: bgpVLAN6, remote: bgpNeighV6, dials: true},
}

func bgpBlock(peers ...bgpPeer) string {
	var tb textbuf.Buffer
	tb.Str("bgp {\n    filter {\n        import { final accept; }\n        export { final accept; }\n    }\n")
	for _, peer := range peers {
		family, connect, ttl := "ipv4/unicast", "", ""
		if strings.Contains(peer.local, ":") {
			family = "ipv6/unicast"
		}
		if !peer.dials {
			connect = " connect false;"
		}
		if peer.oneHop {
			ttl = "            ttl { set 1; }\n"
		}
		remoteAS, service := "65002", ""
		if peer.sender {
			remoteAS = bgpSenderAS
			service = "            accept-srv6-prefix-sid true;\n" + bgpIPv6NextHop
		}
		tb.Str("    peer ").Str(peer.name).Str(" {\n        connection {\n            remote { ip ").Str(peer.remote).
			Str(";").Str(connect).Str(" }\n            local { ip ").Str(peer.local).
			Str("; }\n").Str(ttl).Str("        }\n        session {\n            asn { local 65001; remote ").Str(remoteAS).
			Str("; }\n            router-id ").Str(bgpPort4).Str(";\n").Str(service).Str("            family { ").Str(family).
			Str(" { prefix { maximum 10000; } } }\n        }\n    }\n")
	}
	return tb.Str("}\n").String()
}

// bgpFRRPeers is what FRR needs for more sessions than those of bgpFRRConfig,
// which it follows. FRR announces nothing over them.
func bgpFRRPeers(peers ...bgpPeer) string {
	var tb, activated textbuf.Buffer
	tb.Str("!\nip prefix-list nothing deny any\nipv6 prefix-list nothing deny any\n!\nrouter bgp 65002\n")
	for _, peer := range peers {
		neighbor := joined(" neighbor ", peer.local)
		tb.Str(neighbor).Str(" remote-as 65001\n")
		if peer.dials {
			tb.Str(neighbor).Str(" passive\n")
		} else {
			tb.Str(neighbor).Str(" timers connect 2\n")
		}
		if peer.far {
			tb.Str(neighbor).Str(" ebgp-multihop\n").Str(neighbor).Str(" update-source ").Str(peer.remote).Byte('\n')
		}
		family := "ipv4"
		if strings.Contains(peer.local, ":") {
			family = "ipv6"
		}
		activated.Str(" !\n address-family ").Str(family).Str(" unicast\n ").Str(neighbor).Str(" activate\n ").Str(neighbor).
			Str(" prefix-list nothing out\n exit-address-family\n")
	}
	return tb.Str(activated.String()).String()
}

// bgpStaticBlock is the static route of Ze for the prefix FRR does not announce.
var bgpStaticBlock = bgpStaticRoute(bgpStatic, bgpNeighbor4)

// bgpStaticRoute is a static route of Ze by one next hop.
func bgpStaticRoute(prefix, hop string) string {
	return joined("static {\n    table default {\n        route ", prefix, " {\n            next {\n                hop ", hop,
		" { }\n            }\n        }\n    }\n}\n")
}

// bgpFRRConfig is the neighbor. It also advertises itself as a router on the
// port, for the proof that the Linux side learns nothing from that.
const bgpFRRConfig = `frr defaults traditional
hostname neighbor
!
interface cable0
 no ipv6 nd suppress-ra
 ipv6 nd ra-interval 3
 ipv6 nd prefix 2001:db8:77::/64
!
ip prefix-list port4 permit 203.0.113.0/24
ip prefix-list vlan4 permit 198.51.100.0/24
ipv6 prefix-list port6 permit 2001:db8:c1::/48
ipv6 prefix-list vlan6 permit 2001:db8:c2::/48
!
router bgp 65002
 bgp router-id 198.18.77.9
 no bgp ebgp-requires-policy
 no bgp network import-check
 no bgp default ipv4-unicast
 timers bgp 3 9
 neighbor 198.18.77.1 remote-as 65001
 neighbor 198.18.77.1 passive
 neighbor 2001:db8:77::1 remote-as 65001
 neighbor 2001:db8:77::1 timers connect 2
 neighbor 198.18.79.1 remote-as 65001
 neighbor 198.18.79.1 timers connect 2
 neighbor 2001:db8:79::1 remote-as 65001
 neighbor 2001:db8:79::1 passive
 !
 address-family ipv4 unicast
  network 203.0.113.0/24
  network 198.51.100.0/24
  neighbor 198.18.77.1 activate
  neighbor 198.18.77.1 prefix-list port4 out
  neighbor 198.18.79.1 activate
  neighbor 198.18.79.1 prefix-list vlan4 out
 exit-address-family
 !
 address-family ipv6 unicast
  network 2001:db8:c1::/48
  network 2001:db8:c2::/48
  neighbor 2001:db8:77::1 activate
  neighbor 2001:db8:77::1 prefix-list port6 out
  neighbor 2001:db8:79::1 activate
  neighbor 2001:db8:79::1 prefix-list vlan6 out
 exit-address-family
`
