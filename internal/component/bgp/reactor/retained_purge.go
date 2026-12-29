// Design: docs/architecture/behavior/peer-lifecycle.md -- the purge of a peer's retained paths
// Related: source_policy_reload.go -- purgeStalePaths, which runs these commands
// Related: retention_withdrawn.go -- the purge that one setting's families limit

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// retainedPurge names the stale paths one purge deletes.
type retainedPurge struct {
	// instance is the network instance of the peer. bgp-rib keeps one store for
	// each, and the same address can be a peer in several.
	instance string
	address  string
	// scope limits the purge to its families, from its stale level up. The zero
	// scope is every stale path of the peer.
	scope retention.Scope
}

// wholePurge is the purge of every stale path of peer. The caller MUST NOT hold
// peer.mu.
func wholePurge(peer *Peer) retainedPurge {
	return retainedPurge{instance: peer.networkInstance(), address: peer.addrString}
}

// arguments answers the words of each purge command. A command takes one family.
func (p retainedPurge) arguments() [][]string {
	if len(p.scope.Families) == 0 {
		return [][]string{{p.address}}
	}
	level := textbuf.StringUint(uint64(p.scope.StaleLevel))
	lines := make([][]string, 0, len(p.scope.Families))
	for _, fam := range p.scope.Families {
		lines = append(lines, []string{p.address, fam.String(), level})
	}
	return lines
}

// fix is what an operator runs to purge the same paths: one command for each
// family of the scope.
func (p retainedPurge) fix() string {
	var tb textbuf.Buffer
	for i, words := range p.arguments() {
		if i > 0 {
			tb.Str(" && ")
		}
		tb.Str("ze ").Str(operatorInstancePrefix(p.instance)).Str(operatorPurgeCommand)
		for _, word := range words {
			tb.Byte(' ').Str(word)
		}
	}
	return tb.String()
}
