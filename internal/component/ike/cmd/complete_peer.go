// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- Tab completion of the peer name
// Related: show_ipsec.go -- show vpn ipsec peer name, served by completePeersWithSA
// Related: ipsec.go -- clear vpn ipsec sa peer, served by completeConfiguredPeers

package cmd

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/ike/engine"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

// peerNameLeaf is the YANG leaf that carries the peer in both peer commands.
const peerNameLeaf = "name"

// completePeersWithSA offers the peers `show vpn ipsec peer name` can answer
// for: the distinct peer names of the SAs in the active table, sorted. The
// handler matches only those names, so a configured peer with no IKE SA is not
// offered, because the handler would answer "peer not found" for it.
func completePeersWithSA(_ *pluginserver.Server, completed []string) []pluginserver.Completion {
	if !atPeerNameSlot(completed) {
		return nil
	}
	table := engine.ActiveTable()
	if table == nil {
		return nil
	}
	names := make(map[string]struct{})
	for _, sa := range table.All() {
		names[sa.PeerName] = struct{}{}
	}
	return peerCompletions(slices.Sorted(maps.Keys(names)), "IPsec peer with an IKE SA")
}

// completeConfiguredPeers offers the peers `clear vpn ipsec sa peer` can act
// on: the keys of the active peer map, sorted. TerminatePeerSA looks the name up
// in that map, which holds every configured peer whose session started, with or
// without an SA.
func completeConfiguredPeers(_ *pluginserver.Server, completed []string) []pluginserver.Completion {
	if !atPeerNameSlot(completed) {
		return nil
	}
	return peerCompletions(slices.Sorted(maps.Keys(engine.ActivePeers())), "Configured IPsec peer")
}

// atPeerNameSlot reports whether the next word is the peer name: straight after
// the command path (completed empty), or after the leaf keyword typed on its own
// (completed is just `name`). Both handlers read the peer from either spelling.
func atPeerNameSlot(completed []string) bool {
	if len(completed) == 0 {
		return true
	}
	if len(completed) != 1 {
		return false
	}
	return completed[0] == peerNameLeaf
}

// peerCompletions turns sorted peer names into completion candidates.
func peerCompletions(names []string, help string) []pluginserver.Completion {
	out := make([]pluginserver.Completion, 0, len(names))
	for _, name := range names {
		out = append(out, pluginserver.Completion{Value: name, ShortHelp: help})
	}
	return out
}
