// Design: docs/architecture/doctor-and-health-checks.md -- kernel capability predicates across network instances
// Related: predicate.go -- SRv6InUse, mplsConfigured

package kernelcap

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// TestKernelCapBGPInNamedInstanceOnly verifies that SRv6InUse and
// mplsConfigured inspect named-instance BGP blocks via config.BGPBlocks even
// when no top-level `bgp` block exists.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine Phase 6 -- kernelcap BGP predicates
// walk all BGP blocks through config.BGPBlocks.
// PREVENTS: SRv6InUse and mplsConfigured returning false on a BGP-in-VRF-only router.
func TestKernelCapBGPInNamedInstanceOnly(t *testing.T) {
	tree := config.NewTree()
	fib := config.NewTree()
	fib.SetContainer("kernel", config.NewTree())
	tree.SetContainer("fib", fib)

	netTree := config.NewTree()
	red := config.NewTree()
	red.Set(networkinstance.TableLeaf, "1001")

	bgp := config.NewTree()
	peer := config.NewTree()
	session := config.NewTree()
	session.AddListEntry("family", "ipv4/mpls-label", config.NewTree())
	peer.SetContainer("session", session)
	bgp.AddListEntry("peer", "customer-a", peer)
	red.SetContainer("bgp", bgp)
	netTree.AddListEntry(networkinstance.InstanceListKey, "red", red)
	tree.SetContainer(networkinstance.ConfigRoot, netTree)

	assert.True(t, SRv6InUse(tree), "SRv6InUse must detect peers configured inside network instance red bgp")
	assert.True(t, mplsConfigured(tree), "mplsConfigured must detect labeled families configured inside network instance red bgp")
}
