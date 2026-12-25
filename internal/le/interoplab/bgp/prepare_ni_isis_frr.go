// Design: docs/architecture/testing/interop.md -- dual-stack L1/L2 IS-IS inside a Linux VRF against FRR.
// Related: register_ni_isis_frr.go -- registers this peer preparation hook.
// Related: check_ni_isis_frr.go -- asserts routes for the prefixes added here.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	niISISFRRScenario = "ni-isis-frr"

	// niISISInstanceName and niISISTableID match the Linux VRF configured on
	// both Ze (`network { instance red { table 1001 } }`) and FRR (`vrf red`).
	niISISInstanceName = "red"
	niISISTableID      = 1001
	niISISTableIDText  = "1001"

	// niISISZeHostname and niISISFRRSystemID identify the two IS-IS speakers
	// across the VRF link.
	niISISZeHostname  = "ze-ni-red"
	niISISFRRSystemID = "0000.0000.0002"
	niISISFRRLSPID    = "0000.0000.0002.00-00"

	// niISISZePrefixV4 and niISISZePrefixV6 are the static prefixes Ze
	// redistributes into VRF `red`'s IS-IS so FRR learns both families.
	niISISZePrefixV4 = "198.51.100.0/24"
	niISISZePrefixV6 = "2001:db8:100::/48"

	// niISISFRRPrefixV4 and niISISFRRPrefixV6 are assigned to FRR's passive
	// dummy interface `dum0` inside VRF `red` so Ze installs both families
	// into Linux kernel routing table 1001 alone.
	niISISFRRPrefixV4 = "203.0.113.1/32"
	niISISFRRHostV4   = "203.0.113.1"
	niISISFRRPrefixV6 = "2001:db8:113::1/128"
	niISISFRRHostV6   = "2001:db8:113::1"
)

// prepareNIISISFRRPeers creates Linux VRF `red` (table 1001) on FRR, enslaves
// `eth0` to `red`, and creates passive dummy `dum0` in `red` with dual-stack
// loopback prefixes before FRR starts. The core start wrapper runs Prestart
// under `sh -e`, so any refused netlink command stops the container instead of
// hiding a broken VRF setup behind a timeout.
func prepareNIISISFRRPeers(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	at := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == peerFRR })
	if at < 0 {
		return peers, errors.New(niISISFRRScenario + " starts no frr peer to configure VRF " + niISISInstanceName)
	}
	peers[at].Prestart += "ip link add " + niISISInstanceName + " type vrf table " + niISISTableIDText + "\n" +
		"ip link set dev " + niISISInstanceName + " up\n" +
		"ip link set dev " + containerInterface + " master " + niISISInstanceName + "\n" +
		"ip link add dum0 type dummy\n" +
		"ip link set dev dum0 master " + niISISInstanceName + "\n" +
		"ip link set dev dum0 up\n" +
		"ip -4 address add " + niISISFRRPrefixV4 + " dev dum0\n" +
		"ip -6 address add " + niISISFRRPrefixV6 + " dev dum0 nodad\n"
	return peers, nil
}
