// Design: docs/architecture/testing/interop.md -- dual-stack OSPFv2 and OSPFv3 inside a Linux VRF against FRR.
// Related: register_ni_ospf_frr.go -- registers this peer preparation hook.
// Related: check_ni_ospf_frr.go -- asserts adjacencies, LSDBs, and routes for the prefixes added here.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	niOSPFFRRScenario = "ni-ospf-frr"

	// niOSPFInstanceName and niOSPFTableID match the Linux VRF configured on
	// both Ze (`network { instance red { table 1001 } }`) and FRR (`vrf red`).
	niOSPFInstanceName = "red"
	niOSPFTableID      = 1001
	niOSPFTableIDText  = "1001"

	// niOSPFZePrefixV4 and niOSPFZePrefixV6 are the static prefixes Ze
	// redistributes into VRF `red`'s OSPF so FRR learns both families.
	niOSPFZePrefixV4    = "198.51.100.0/24"
	niOSPFZePrefixV4LSA = "198.51.100.0"
	niOSPFZePrefixV6    = "2001:db8:100::/48"

	// niOSPFFRRPrefixV4 and niOSPFFRRPrefixV6 are assigned to FRR's passive
	// dummy interface `dum0` inside VRF `red` so Ze installs both families
	// into Linux kernel routing table 1001 alone.
	niOSPFFRRPrefixV4 = "203.0.113.1/32"
	niOSPFFRRHostV4   = "203.0.113.1"
	niOSPFFRRPrefixV6 = "2001:db8:113::1/128"
	niOSPFFRRHostV6   = "2001:db8:113::1"
)

// prepareNIOSPFFRRPeers creates Linux VRF `red` (table 1001) on FRR, enslaves
// `eth0` to `red`, and creates passive dummy `dum0` in `red` with dual-stack
// loopback prefixes before FRR starts. The core start wrapper runs Prestart
// under `sh -e`, so any refused netlink command stops the container instead of
// hiding a broken VRF setup behind a timeout.
func prepareNIOSPFFRRPeers(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	at := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })
	if at < 0 {
		return peers, errors.New(niOSPFFRRScenario + " starts no frr peer to configure VRF " + niOSPFInstanceName)
	}
	peers[at].Prestart += "ip link add " + niOSPFInstanceName + " type vrf table " + niOSPFTableIDText + "\n" +
		"ip link set dev " + niOSPFInstanceName + " up\n" +
		"ip link set dev " + containerInterface + " master " + niOSPFInstanceName + "\n" +
		"ip link add dum0 type dummy\n" +
		"ip link set dev dum0 master " + niOSPFInstanceName + "\n" +
		"ip link set dev dum0 up\n" +
		"ip -4 address add " + niOSPFFRRPrefixV4 + " dev dum0\n" +
		"ip -6 address add " + niOSPFFRRPrefixV6 + " dev dum0 nodad\n"
	return peers, nil
}
