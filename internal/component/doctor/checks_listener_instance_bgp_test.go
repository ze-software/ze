// Design: docs/architecture/doctor-and-health-checks.md -- listener doctor checks across network instances
// Related: checks_listener.go -- extractBGPListeners, dedupeListeners, listenerProbeFinding

package doctor

import (
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// TestExtractBGPListenersIncludesNamedInstances verifies AC-22 and AC-50:
// extractBGPListeners walks all BGP blocks (including a BGP-in-VRF-only config
// with no top-level bgp), keeps overlapping local addresses across instances
// distinct via l.device, and names `network instance <name>` in findings.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-22, AC-50 -- listener doctor
// checks walk named-instance BGP blocks and identify the instance on failure.
// PREVENTS: doctor skipping VRF BGP listeners or deduplicating overlapping
// VRF listener addresses into one probe.
func TestExtractBGPListenersIncludesNamedInstances(t *testing.T) {
	makeVRFBGP := func(localIP string) *config.Tree {
		bgp := config.NewTree()
		peer := config.NewTree()
		conn := config.NewTree()
		local := config.NewTree()
		local.Set("ip", localIP)
		conn.SetContainer("local", local)
		peer.SetContainer("connection", conn)
		bgp.AddListEntry("peer", "customer", peer)
		return bgp
	}

	tree := config.NewTree()
	netTree := config.NewTree()

	red := config.NewTree()
	red.Set(networkinstance.TableLeaf, "1001")
	red.SetContainer("bgp", makeVRFBGP("192.0.2.1"))
	netTree.AddListEntry(networkinstance.InstanceListKey, "red", red)

	blue := config.NewTree()
	blue.Set(networkinstance.TableLeaf, "1002")
	blue.SetContainer("bgp", makeVRFBGP("192.0.2.1"))
	netTree.AddListEntry(networkinstance.InstanceListKey, "blue", blue)

	tree.SetContainer(networkinstance.ConfigRoot, netTree)

	listeners := dedupeListeners(extractBGPListeners(tree))
	require.Len(t, listeners, 2, "identical local IP in two VRFs must remain two distinct listeners")
	assert.Equal(t, "blue", listeners[0].device)
	assert.Equal(t, "192.0.2.1", listeners[0].host)
	assert.Equal(t, "179", listeners[0].port)
	assert.Equal(t, "red", listeners[1].device)
	assert.Equal(t, "192.0.2.1", listeners[1].host)

	var tb textbuf.Buffer
	finding := listenerProbeFinding(&tb, listeners[1], syscall.EADDRNOTAVAIL)
	assert.Contains(t, finding.Message, "bgp in network instance red")
	assert.Contains(t, finding.Message, "192.0.2.1:179")
}
