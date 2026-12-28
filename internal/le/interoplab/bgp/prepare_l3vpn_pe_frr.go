// Design: docs/architecture/testing/interop.md -- dual-VRF IPv4/IPv6 L3VPN PE peer preparation.
// Related: register_l3vpn_pe_frr.go -- registers peer preparation and kernel capabilities.
// Related: check_l3vpn_pe_frr.go -- validates LDP, VPNv4/VPNv6, MPLS, VRF isolation, and forwarding.
package bgp

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	l3vpnLeBinaryTarget = "/usr/local/bin/le"
	l3vpnRedName        = "red"
	l3vpnBlueName       = "blue"
	l3vpnRedTable       = "1001"
	l3vpnBlueTable      = "1002"

	l3vpnZeLoopbackIP  = "10.255.0.2"
	l3vpnFRRLoopbackIP = "10.255.0.3"
	l3vpnBGPASN        = uint32(65000)

	// Distinct routable IPv4/IPv6 customer prefixes per VRF (Ze vs FRR).
	l3vpnRedZeV4Prefix  = "10.201.1.0/24"
	l3vpnRedZeV4IP      = "10.201.1.1"
	l3vpnRedZeV4CIDR    = "10.201.1.1/24"
	l3vpnRedZeV6Prefix  = "fd00:201:1::/64"
	l3vpnRedZeV6IP      = "fd00:201:1::1"
	l3vpnRedZeV6CIDR    = "fd00:201:1::1/64"
	l3vpnRedFRRV4Prefix = "10.201.2.0/24"
	l3vpnRedFRRV4IP     = "10.201.2.1"
	l3vpnRedFRRV4CIDR   = "10.201.2.1/24"
	l3vpnRedFRRV6Prefix = "fd00:201:2::/64"
	l3vpnRedFRRV6IP     = "fd00:201:2::1"
	l3vpnRedFRRV6CIDR   = "fd00:201:2::1/64"

	l3vpnBlueZeV4Prefix  = "10.202.1.0/24"
	l3vpnBlueZeV4IP      = "10.202.1.1"
	l3vpnBlueZeV4CIDR    = "10.202.1.1/24"
	l3vpnBlueZeV6Prefix  = "fd00:202:1::/64"
	l3vpnBlueZeV6IP      = "fd00:202:1::1"
	l3vpnBlueZeV6CIDR    = "fd00:202:1::1/64"
	l3vpnBlueFRRV4Prefix = "10.202.2.0/24"
	l3vpnBlueFRRV4IP     = "10.202.2.1"
	l3vpnBlueFRRV4CIDR   = "10.202.2.1/24"
	l3vpnBlueFRRV6Prefix = "fd00:202:2::/64"
	l3vpnBlueFRRV6IP     = "fd00:202:2::1"
	l3vpnBlueFRRV6CIDR   = "fd00:202:2::1/64"

	// Overlapping customer prefixes shared identically by both red and blue VRFs.
	l3vpnOverlapZeV4IP      = "10.99.1.1"
	l3vpnOverlapZeV4Prefix  = "10.99.1.0/24"
	l3vpnOverlapZeV6IP      = "fd00:99:1::1"
	l3vpnOverlapZeV6Prefix  = "fd00:99:1::/64"
	l3vpnOverlapFRRV4IP     = "10.99.2.1"
	l3vpnOverlapFRRV4CIDR   = "10.99.2.1/24"
	l3vpnOverlapFRRV4Prefix = "10.99.2.0/24"
	l3vpnOverlapFRRV6IP     = "fd00:99:2::1"
	l3vpnOverlapFRRV6CIDR   = "fd00:99:2::1/64"
	l3vpnOverlapFRRV6Prefix = "fd00:99:2::/64"
)

// l3vpnFRRVRFPrestart returns shell commands configuring Linux VRFs red and
// blue (tables 1001 and 1002). It also attaches customer dummy interfaces and
// enables AF_MPLS input on mplsDev.
func l3vpnFRRVRFPrestart(mplsDev string) string {
	return "sysctl -w net.mpls.conf." + mplsDev + ".input=1\n" +
		"sysctl -w net.ipv4.conf." + mplsDev + ".rp_filter=0\n" +
		"ip link add " + l3vpnRedName + " type vrf table " + l3vpnRedTable + "\n" +
		"ip link set dev " + l3vpnRedName + " up\n" +
		"ip link add dumred type dummy\n" +
		"ip link set dev dumred master " + l3vpnRedName + "\n" +
		"ip link set dev dumred up\n" +
		"ip -4 address add " + l3vpnRedFRRV4CIDR + " dev dumred\n" +
		"ip -4 address add " + l3vpnOverlapFRRV4CIDR + " dev dumred\n" +
		"ip -6 address add " + l3vpnRedFRRV6CIDR + " dev dumred nodad\n" +
		"ip -6 address add " + l3vpnOverlapFRRV6CIDR + " dev dumred nodad\n" +
		"ip link add " + l3vpnBlueName + " type vrf table " + l3vpnBlueTable + "\n" +
		"ip link set dev " + l3vpnBlueName + " up\n" +
		"ip link add dumblue type dummy\n" +
		"ip link set dev dumblue master " + l3vpnBlueName + "\n" +
		"ip link set dev dumblue up\n" +
		"ip -4 address add " + l3vpnBlueFRRV4CIDR + " dev dumblue\n" +
		"ip -4 address add " + l3vpnOverlapFRRV4CIDR + " dev dumblue\n" +
		"ip -6 address add " + l3vpnBlueFRRV6CIDR + " dev dumblue nodad\n" +
		"ip -6 address add " + l3vpnOverlapFRRV6CIDR + " dev dumblue nodad\n"
}

// l3vpnMPLSSysctlArguments returns the container sysctl flags enabling MPLS
// label table capacity and IPv4/IPv6 forwarding inside a Linux router peer.
func l3vpnMPLSSysctlArguments() []string {
	return []string{
		dockerSysctlFlag, "net.mpls.platform_labels=1048575",
		dockerSysctlFlag, "net.mpls.conf.lo.input=1",
		dockerSysctlFlag, "net.ipv4.ip_forward=1",
		dockerSysctlFlag, "net.ipv4.conf.all.rp_filter=0",
		dockerSysctlFlag, "net.ipv4.conf.default.rp_filter=0",
		dockerSysctlFlag, "net.ipv4.conf.lo.rp_filter=0",
		dockerSysctlFlag, "net.ipv6.conf.all.forwarding=1",
	}
}

func stagedLePath(root string) string {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return ""
	}
	for _, binary := range LabBinaries() {
		if binary.Name == "le" {
			return filepath.Join(trimmed, filepath.FromSlash(binary.Output))
		}
	}
	return ""
}

// prepareL3VPNPEFRRPeers prepares FRR for l3vpn-pe-frr. It enables AF_MPLS
// platform labels and forwarding, grants writable /proc/sys/net, mounts staged
// `le` read-only for `interop/vrf-ping`, and adds VRFs red (1001) and blue (1002).
func prepareL3VPNPEFRRPeers(peers []interoplab.PeerConfig, root, _ string) ([]interoplab.PeerConfig, error) {
	frrAt := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })
	if frrAt < 0 {
		return peers, errors.New(l3vpnPEFRRScenario + " starts no frr peer to configure VRFs " + l3vpnRedName + " and " + l3vpnBlueName)
	}
	stagedLe := stagedLePath(root)
	if stagedLe == "" {
		return peers, errors.New(l3vpnPEFRRScenario + " could not resolve staged le binary path")
	}
	peers[frrAt].WritableNetSysctl = true
	peers[frrAt].Arguments = append(slices.Clone(peers[frrAt].Arguments), l3vpnMPLSSysctlArguments()...)
	peers[frrAt].Mounts = append(slices.Clone(peers[frrAt].Mounts),
		interoplab.Mount{Source: stagedLe, Target: l3vpnLeBinaryTarget, ReadOnly: true},
	)
	peers[frrAt].Prestart += l3vpnFRRVRFPrestart(containerInterface)
	return peers, nil
}
