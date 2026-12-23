// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Overview: resolve.go -- ResolveBGPTree, which skips what leftOutOfStart names

package bgpconfig

import (
	"github.com/ze-software/ze/internal/component/config"
)

// peersInRangesKey carries the single peers inside a dynamic group's range from
// ResolveBGPTree to CheckRequiredFields (startup logging) and
// refuseIncompletePeers (commit and reload refusal), as nameCollisionsKey does
// for a shared name. dropLeftOutKeys takes both out.
const peersInRangesKey = "peers-in-dynamic-ranges"

// leftOut names the peers and dynamic groups a start does not run because two
// entries of the configuration claim the same thing. Peer names are unique
// across the bgp block, so a peer's key is enough to name it.
type leftOut struct {
	peers  map[string]bool
	groups map[string]bool
}

// leftOutOfStart answers what collisions and inRanges keep out of a start. An
// address two entries claim leaves BOTH out: with the group still running, the
// neighbor would be admitted as a member, without the peer's own password and
// filters.
func leftOutOfStart(collisions []peerGroupNameCollision, inRanges []config.BGPPeerInRange) leftOut {
	left := leftOut{peers: make(map[string]bool), groups: make(map[string]bool)}
	for _, c := range collisions {
		left.peers[c.name] = true
		left.groups[c.name] = true
	}
	for _, p := range inRanges {
		left.peers[p.Peer] = true
		left.groups[p.Group] = true
	}
	return left
}

// peersInRangesOf answers the single peers of tree inside a dynamic group's
// range. The caller MUST have pruned the inactive entries of tree.
func peersInRangesOf(tree *config.Tree) []config.BGPPeerInRange {
	if tree == nil {
		return nil
	}
	bgp := tree.GetContainer("bgp")
	if bgp == nil {
		return nil
	}
	return config.BGPPeersInRanges(bgp.ToMap(), activePolicyLookup(tree))
}

// resolvedPeersInRanges answers what ResolveBGPTree carried in bgpTree.
func resolvedPeersInRanges(bgpTree map[string]any) []config.BGPPeerInRange {
	found, _ := bgpTree[peersInRangesKey].([]config.BGPPeerInRange)
	return found
}

// dropLeftOutKeys takes the synthetic keys ResolveBGPTree adds out of bgpTree.
func dropLeftOutKeys(bgpTree map[string]any) {
	delete(bgpTree, nameCollisionsKey)
	delete(bgpTree, peersInRangesKey)
}
