// Design: docs/architecture/doctor-and-health-checks.md -- kernel capabilities
// Related: doctor_checks.go -- md5Configured resolves the peer's effective key
// Related: bus_participants.go -- isDynamicGroupTree identifies peer templates

//go:build linux

package bgpconfig

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	kernelcap.MustRegisterOption(kernelcap.Capability{
		Subsystem: "bgp-tcp-md5", Component: doctorComponentBGP, Kernel: "CONFIG_TCP_MD5SIG",
		ConfigLeaf: "bgp peer connection md5 password", InUse: bgpTCPMD5InUse,
		CodeAbsent: "doctor-bgp-tcp-md5-unavailable", CodeUnknown: "doctor-bgp-tcp-md5-unknown",
	})
}

// bgpTCPMD5InUse reads the parsed tree after inactive nodes have been pruned.
// A dynamic group can accept peers without a declared member. A static group
// supplies a default only, and each member can clear it with an empty key.
func bgpTCPMD5InUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	bgp := tree.GetContainer(configRootBGP)
	if bgp == nil {
		return false
	}
	for _, peer := range bgp.GetListOrdered(configListPeer) {
		if md5Configured(nil, peer.Value) {
			return true
		}
	}
	for _, group := range bgp.GetListOrdered(configListGroup) {
		if isDynamicGroupTree(group.Value) {
			if md5Configured(nil, group.Value) {
				return true
			}
		}
		for _, peer := range group.Value.GetListOrdered(configListPeer) {
			if md5Configured(group.Value, peer.Value) {
				return true
			}
		}
	}
	return false
}
