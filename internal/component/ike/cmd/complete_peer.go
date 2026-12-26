// Design: docs/architecture/ike/ipsec-10-cli-diag.md -- Tab completion of the peer name
// Related: ipsec.go -- clear vpn ipsec sa peer, served by completeConfiguredPeers
// Related: show_ipsec.go -- show vpn ipsec, which narrows via `| limit peer <name>`

package cmd

import (
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/ike/engine"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
)

// peerNameLeaf is the YANG leaf that carries the peer name on clear vpn ipsec sa peer.
const peerNameLeaf = "name"

// completeConfiguredPeers offers the peers `clear vpn ipsec sa peer` can act
// on: the keys of the active peer map, sorted. TerminatePeerSA looks the name up
// in that map, which holds every configured peer whose session started, with or
// without an SA.
func completeConfiguredPeers(_ plugindispatch.Runtime, completed []string) []plugindispatch.Completion {
	if !atPeerNameSlot(completed) {
		return nil
	}
	return peerCompletions(slices.Sorted(maps.Keys(engine.ActivePeers())), "Configured IPsec peer")
}

// atPeerNameSlot reports whether the next word is the peer name: straight after
// the command path (completed empty), or after the leaf keyword typed on its own
// (completed is just `name`).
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
func peerCompletions(names []string, help string) []plugindispatch.Completion {
	out := make([]plugindispatch.Completion, 0, len(names))
	for _, name := range names {
		out = append(out, plugindispatch.Completion{Value: name, ShortHelp: help})
	}
	return out
}
