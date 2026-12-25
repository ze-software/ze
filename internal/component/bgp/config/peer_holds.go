// Design: docs/architecture/config/syntax.md -- a route one peer cannot run keeps that peer down, not the daemon
// Overview: resolve.go -- ResolveBGPTree, which leaves the held peers out
// Related: internal/component/bgp/configjson/peer_hold.go -- RegisterPeerHolds, where a plugin declares its holds

package bgpconfig

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// heldPeersKey carries the peers a plugin keeps down from ResolveBGPTree to
// CheckRequiredFields (logging) and peerSummariesFromTree. Unlike
// nameCollisionsKey it is no refusal of a reload: the plugin refuses the
// commit itself, and the rebuild `ze start` runs before it opens a session
// MUST accept the configuration the daemon started on.
const heldPeersKey = "peers-held-by-plugins"

// peersHeldInTree answers the peers of tree a plugin keeps down, in name order.
//
// The plugins read tree in the shape Stage 2 delivers, not the resolved tree.
// Resolution merges the update blocks of the bgp level, the group and the peer,
// so a route written in two of them no longer shows twice.
func peersHeldInTree(tree *config.Tree) ([]configjson.PeerHold, error) {
	sections, err := config.BuildPluginConfigSections(tree.ToPluginMap(), []string{"bgp"})
	if err != nil {
		return nil, err
	}
	byPeer, err := configjson.PeerHolds(sections)
	if err != nil {
		// The plugin refuses the same section at Stage 2 and at a commit, so
		// the resolution does not refuse it a second time.
		configLogger().Warn("a plugin could not read which peers it keeps down",
			"code", diagnostic.CodeConfigPluginVerify, "error", err, "fix", "ze config validate")
	}
	held := make([]configjson.PeerHold, 0, len(byPeer))
	for _, name := range slices.Sorted(maps.Keys(byPeer)) {
		held = append(held, byPeer[name])
	}
	return held, nil
}

// resolvedPeerHolds answers what ResolveBGPTree carried in bgpTree.
func resolvedPeerHolds(bgpTree map[string]any) []configjson.PeerHold {
	held, _ := bgpTree[heldPeersKey].([]configjson.PeerHold)
	return held
}

// logPeerHolds has the plugin that keeps each peer down log it under its code.
func logPeerHolds(held []configjson.PeerHold) {
	for _, hold := range held {
		configjson.ReportPeerHold(configLogger(), hold)
	}
}
