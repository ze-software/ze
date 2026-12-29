// Design: docs/architecture/testing/interop.md -- dual-VRF BGP (MD5, BFD, GR, overlapping IPs/prefixes) against FRR.
// Related: register_ni_bgp_frr.go -- registers this peer preparation hook and VLAN links.
// Related: check_ni_bgp.go -- asserts sessions, BFD, routes, kernel tables, and ZGR3 restart.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	niBGPFRRScenario = "ni-bgp-frr"

	niBGPRedName      = "red"
	niBGPBlueName     = "blue"
	niBGPRedTable     = "1001"
	niBGPBlueTable    = "1002"
	niBGPRedLinkName  = "vrf-red"
	niBGPBlueLinkName = "vrf-blue"
	niBGPRedVLAN      = 101
	niBGPBlueVLAN     = 102
	niBGPRedDev       = "eth1"
	niBGPBlueDev      = "eth2"

	// Overlapping local/remote peer addresses shared identically by both VRFs.
	niBGPZeIP        = "192.0.2.1"
	niBGPFRRIP       = "192.0.2.2"
	niBGPFRRIPCIDR   = "192.0.2.2/24"
	niBGPRedNextHop  = "192.0.2.10"
	niBGPBlueNextHop = "192.0.2.20"

	// Overlapping prefix FRR advertises into both VRFs with distinct next hops.
	niBGPOverlapPrefix = "10.0.0.0/8"
	niBGPOverlapDummy  = "10.0.0.1/8"

	// Per-VRF static prefixes Ze redistributes into FRR's matching VRF alone.
	niBGPRedZePrefix  = "198.51.100.0/24"
	niBGPBlueZePrefix = "203.0.113.0/24"

	// Writable runtime config path inside Ze's container so `request restart`
	// persists its sibling ZGR3 restart record across container restart.
	niBGPZeRuntimeDir  = "/run/ze"
	niBGPZeRuntimeConf = "/run/ze/ze.conf"
	niBGPZeStartVerb   = "start"
	niBGPGRLogLevel    = "info"
)

// prepareNIBGPFRRPeers prepares both the FRR and Ze containers for ni-bgp-frr.
// On FRR, it creates Linux VRFs `red` (table 1001) and `blue` (table 1002),
// enslaves `eth1` and `eth2` with the exact same IPv4 address `192.0.2.2/24`,
// and attaches dummy interfaces `dumred` and `dumblue` holding the overlapping
// `10.0.0.1/8` prefix. On Ze, it copies `/etc/ze/ze.conf` into writable
// `/run/ze/ze.conf` and enables `ZE_LOG_BGP_GR=info` so `request restart` can
// write and consume the ZGR3 restart record across container restarts.
func prepareNIBGPFRRPeers(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	frrAt := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })
	if frrAt < 0 {
		return peers, errors.New(niBGPFRRScenario + " starts no frr peer to configure VRFs " + niBGPRedName + " and " + niBGPBlueName)
	}
	zeAt := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if zeAt < 0 {
		return peers, errors.New(niBGPFRRScenario + " starts no ze peer to configure runtime storage")
	}

	peers[frrAt].Prestart += "ip link add " + niBGPRedName + " type vrf table " + niBGPRedTable + "\n" +
		"ip link set dev " + niBGPRedName + " up\n" +
		"ip link set dev " + niBGPRedDev + " master " + niBGPRedName + "\n" +
		"ip -4 address add " + niBGPFRRIPCIDR + " dev " + niBGPRedDev + "\n" +
		"ip link add dumred type dummy\n" +
		"ip link set dev dumred master " + niBGPRedName + "\n" +
		"ip link set dev dumred up\n" +
		"ip -4 address add " + niBGPOverlapDummy + " dev dumred\n" +
		"ip link add " + niBGPBlueName + " type vrf table " + niBGPBlueTable + "\n" +
		"ip link set dev " + niBGPBlueName + " up\n" +
		"ip link set dev " + niBGPBlueDev + " master " + niBGPBlueName + "\n" +
		"ip -4 address add " + niBGPFRRIPCIDR + " dev " + niBGPBlueDev + "\n" +
		"ip link add dumblue type dummy\n" +
		"ip link set dev dumblue master " + niBGPBlueName + "\n" +
		"ip link set dev dumblue up\n" +
		"ip -4 address add " + niBGPOverlapDummy + " dev dumblue\n"

	peers[zeAt].Prestart += "mkdir -p " + niBGPZeRuntimeDir + "\n" +
		"cp " + zeMountedConfig + " " + niBGPZeRuntimeConf + "\n"
	peers[zeAt].Command = []string{niBGPZeStartVerb, niBGPZeRuntimeConf}
	peers[zeAt].Environment = append(peers[zeAt].Environment,
		interoplab.EnvironmentVariable{Name: "ZE_LOG_BGP_GR", Value: niBGPGRLogLevel},
	)
	return peers, nil
}
