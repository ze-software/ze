// Design: docs/architecture/config/syntax.md -- single walk over top-level and per-instance BGP blocks
// Related: bgp_blocks.go -- BGPBlocks, WalkBGPBlocks, HasAnyBGPBlock
// Related: validate_mandatory_bgp.go -- bgpMandatoryFailures
// Related: bgp_peer_in_range.go -- BGPPeersInRangesForTree
// Related: bgp_neighbor_sources.go -- BGPNeighborSourcesByInstance

package config

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestBGPBlocksWalkAndHelpers verifies that BGPBlocks returns top-level bgp
// first followed by named network instances sorted by name with accurate table
// IDs, member interfaces, and operator paths, and that peer-in-range,
// neighbor-source, and mandatory checks walk every block independently.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine Phase 6 -- shared single BGP block
// walk across BGPBlocks, bgpMandatoryFailures, BGPPeersInRangesForTree, and
// BGPNeighborSourcesByInstance.
// PREVENTS: validators reading only top-level `bgp`, cross-VRF dynamic range
// collisions, or missing `network instance <name>` paths in refusals.
func TestBGPBlocksWalkAndHelpers(t *testing.T) {
	tree := NewTree()

	topBGP := NewTree()
	topBGP.Set("router-id", "10.0.0.1")
	topPeer := NewTree()
	topConn := NewTree()
	topRemote := NewTree()
	topRemote.Set("ip", "192.0.2.2")
	topConn.SetContainer("remote", topRemote)
	topPeer.SetContainer("connection", topConn)
	topBGP.AddListEntry("peer", "p1", topPeer)
	tree.SetContainer("bgp", topBGP)

	// Build two named instances out of alphabetical order ("zebra" then "alpha")
	// plus one instance ("static-only") without a bgp block.
	netTree := NewTree()

	zebra := NewTree()
	zebra.Set(networkinstance.TableLeaf, "1002")
	zebra.SetSlice(networkinstance.InterfaceLeaf, []string{"eth2", "eth3"})
	zebraBGP := NewTree()
	zebraPeer := NewTree()
	zebraConn := NewTree()
	zebraRemote := NewTree()
	zebraRemote.Set("ip", "192.0.2.2")
	zebraConn.SetContainer("remote", zebraRemote)
	zebraPeer.SetContainer("connection", zebraConn)
	zebraBGP.AddListEntry("peer", "p1", zebraPeer)
	zebra.SetContainer("bgp", zebraBGP)
	netTree.AddListEntry(networkinstance.InstanceListKey, "zebra", zebra)

	alpha := NewTree()
	alpha.Set(networkinstance.TableLeaf, "1001")
	alpha.Set(networkinstance.InterfaceLeaf, "eth1")
	alphaBGP := NewTree()
	// Put a dynamic group and an overlapping peer inside alpha only.
	dynGroup := NewTree()
	dynConn := NewTree()
	dynRemote := NewTree()
	dynRemote.Set("ip", "dynamic")
	dynRemote.SetSlice("range", []string{"192.0.2.0/24"})
	dynConn.SetContainer("remote", dynRemote)
	dynGroup.SetContainer("connection", dynConn)
	alphaBGP.AddListEntry("group", "dyn", dynGroup)

	alphaPeer := NewTree()
	alphaConn := NewTree()
	alphaRemote := NewTree()
	alphaRemote.Set("ip", "192.0.2.2")
	alphaConn.SetContainer("remote", alphaRemote)
	alphaPeer.SetContainer("connection", alphaConn)
	alphaBGP.AddListEntry("peer", "p1", alphaPeer)
	alpha.SetContainer("bgp", alphaBGP)
	netTree.AddListEntry(networkinstance.InstanceListKey, "alpha", alpha)

	staticOnly := NewTree()
	staticOnly.Set(networkinstance.TableLeaf, "1003")
	netTree.AddListEntry(networkinstance.InstanceListKey, "static-only", staticOnly)

	tree.SetContainer(networkinstance.ConfigRoot, netTree)

	blocks := BGPBlocks(tree)
	require.Len(t, blocks, 3)

	assert.Equal(t, "", blocks[0].Instance)
	assert.Equal(t, networkinstance.DefaultTableID, blocks[0].TableID)
	assert.Equal(t, "bgp", blocks[0].OperatorPath)

	assert.Equal(t, "alpha", blocks[1].Instance)
	assert.Equal(t, uint32(1001), blocks[1].TableID)
	assert.Equal(t, []string{"eth1"}, blocks[1].MemberIfaces)
	assert.Equal(t, "network instance alpha bgp", blocks[1].OperatorPath)

	assert.Equal(t, "zebra", blocks[2].Instance)
	assert.Equal(t, uint32(1002), blocks[2].TableID)
	assert.Equal(t, []string{"eth2", "eth3"}, blocks[2].MemberIfaces)
	assert.Equal(t, "network instance zebra bgp", blocks[2].OperatorPath)

	// WalkBGPBlocks visits the exact same order.
	var visited []string
	require.NoError(t, WalkBGPBlocks(tree, func(b BGPBlock) error {
		visited = append(visited, b.OperatorPath)
		return nil
	}))
	assert.Equal(t, []string{"bgp", "network instance alpha bgp", "network instance zebra bgp"}, visited)

	// Peer-in-range flags ONLY alpha's peer against alpha's dynamic group,
	// never top-level or zebra's identical 192.0.2.2 peer.
	inRanges := BGPPeersInRangesForTree(tree, policygroup.Lookup{})
	require.Len(t, inRanges, 1)
	assert.Equal(t, "alpha", inRanges[0].Instance)
	assert.Equal(t, "p1", inRanges[0].Peer)
	assert.Equal(t, "delete network instance alpha bgp peer p1", inRanges[0].Fix())
	assert.Contains(t, inRanges[0].Problem(), "network instance alpha bgp peer p1")
	assert.Contains(t, inRanges[0].Why(), "network instance alpha bgp group dyn connection remote range")

	// Neighbor sources are isolated per instance.
	byInst, err := BGPNeighborSourcesByInstance(tree, policygroup.Lookup{})
	require.NoError(t, err)
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")}, byInst[""])
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.0.2.2/32")}, byInst["alpha"])
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("192.0.2.2/32")}, byInst["zebra"])

	// bgpMandatoryFailures checks named instances too, refusing missing
	// router-id even on an empty named-instance bgp block.
	const mandatoryMod = `module t-bgp-inst-mandatory-conf {
		namespace "urn:t-bgp-inst-mandatory-conf"; prefix t;
		container bgp {
			leaf router-id { type string; mandatory true; }
			container session {
				container asn {
					leaf local { type uint32; mandatory true; }
				}
			}
		}
	}`
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleFromText("t-bgp-inst-mandatory-conf.yang", mandatoryMod))
	resolved, err := loader.Resolve()
	require.NoError(t, err)

	vrfOnly := NewTree()
	vrfNet := NewTree()
	red := NewTree()
	red.Set(networkinstance.TableLeaf, "1001")
	red.SetContainer("bgp", NewTree())
	vrfNet.AddListEntry(networkinstance.InstanceListKey, "red", red)
	vrfOnly.SetContainer(networkinstance.ConfigRoot, vrfNet)

	failures := bgpMandatoryFailures(yang.NewValidator(resolved), vrfOnly)
	require.Len(t, failures, 1)
	assert.Equal(t, "network", failures[0].Section)
	assert.Equal(t, "network/instance[red]/bgp/router-id", failures[0].Err.Path)
	assert.Contains(t, failures[0].Err.Message, "network instance red bgp router-id: missing, and every peer needs one")
	assert.Contains(t, failures[0].Err.Message, "fix: set network instance red bgp router-id <address>")
}
