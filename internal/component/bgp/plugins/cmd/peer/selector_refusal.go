// Design: docs/architecture/api/commands.md — show bgp | limit peer selection
// Overview: summary.go — handleBgpOverview, which refuses an unmatched peer selector
// Related: session_facts.go — the session-facts view, which refuses one the same way

package peer

import (
	"cmp"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// knownPeerListMax bounds how many peers the refusal of an unmatched selector
// lists, so a speaker with thousands of peers still answers a message an
// operator can read.
const knownPeerListMax = 16

// knownPeer is one peer the caller may see, as the refusal of an unmatched
// selector lists it and names it in its fix.
type knownPeer struct {
	name    string
	address netip.Addr
}

// unmatchedPeerSelector answers the first of selectors that, judged alone,
// selects no peer the caller may see, and whether there is one. selects
// reports whether one selector selects at least one such peer.
//
// The peer key's value kind (checkPeerSelection) judges the selector's form
// before the handler runs; whether it names a peer is runtime state the kind
// cannot read, so it is judged here, against the peers the caller may see.
//
// `*` and an exclusion are never answered. `*` over no peer, and a complement
// that removes every peer, are true answers that hold no rows. Any other
// selector names peers, so when it selects none the operator typed a peer
// that does not exist, or one the caller may not see, and an answer with no
// rows would read as "that peer has nothing to show". A selector that selects
// peers on its own but none in common with another selector is not answered
// either: that empty intersection is the true answer of the narrowing.
func unmatchedPeerSelector(selectors []string, selects func(string) bool) (string, bool) {
	for _, selector := range selectors {
		sel := peersel.ParseDefault(selector)
		if sel.SelectorKind() == peersel.KindAll {
			continue
		}
		if sel.IsExclude() {
			continue
		}
		if !selects(selector) {
			return selector, true
		}
	}
	return "", false
}

// unmatchedLivePeerSelector judges selectors against visible, the live peers
// the caller may see, with the selection every live `show bgp` view applies
// (selectPeersBySelector).
func unmatchedLivePeerSelector(visible []plugin.PeerInfo, selectors []string) (string, bool) {
	return unmatchedPeerSelector(selectors, func(selector string) bool {
		return len(selectPeersBySelector(visible, selector)) > 0
	})
}

// liveKnownPeers lists visible for the refusal of an unmatched selector.
func liveKnownPeers(visible []plugin.PeerInfo) []knownPeer {
	known := make([]knownPeer, 0, len(visible))
	for i := range visible {
		known = append(known, knownPeer{name: visible[i].Name, address: visible[i].Address})
	}
	return known
}

// unmatchedSessionFactSelector judges selectors against visible, the
// session-facts entries the caller may see (live peers and configured-only
// static peers), with the selection the session-facts view applies.
func unmatchedSessionFactSelector(visible []*sessionFactEntry, selectors []string) (string, bool) {
	live := make([]plugin.PeerInfo, 0, len(visible))
	var configuredOnly []plugin.AppliedPeerInfo
	for _, entry := range visible {
		if entry.live {
			live = append(live, *entry.peer)
			continue
		}
		configuredOnly = append(configuredOnly, *entry.applied)
	}
	return unmatchedPeerSelector(selectors, func(selector string) bool {
		if len(selectSessionFactPeers(live, selector)) > 0 {
			return true
		}
		return len(selectAppliedStaticPeers(configuredOnly, selector)) > 0
	})
}

// sessionFactKnownPeers lists visible for the refusal of an unmatched selector.
func sessionFactKnownPeers(visible []*sessionFactEntry) []knownPeer {
	known := make([]knownPeer, 0, len(visible))
	for _, entry := range visible {
		if entry.live {
			known = append(known, knownPeer{name: entry.peer.Name, address: entry.peer.Address})
			continue
		}
		known = append(known, knownPeer{name: entry.applied.Name, address: entry.applied.Address})
	}
	return known
}

// unmatchedSelectorResponse refuses selector, which selects no peer in known,
// the peers the caller may see. The why lists at most knownPeerListMax of
// them, named peers first, and the fix selects the first one listed. With no
// peer to list, the fix is the bare command, which shows the caller every
// peer it may see.
func unmatchedSelectorResponse(selector string, known []knownPeer) (*plugin.Response, error) {
	slices.SortFunc(known, compareKnownPeers)
	known = slices.Compact(known)

	var problem textbuf.Buffer
	problem.Str("no BGP peer matches ").Quoted(selector)

	if len(known) == 0 {
		fault := opererr.New(problem.String(),
			"no BGP peer that you may see is configured, so a peer selector selects none and the answer would hold no rows",
			cmdBgp)
		return plugin.OperatorErrorResponse(fault), fault
	}

	var why textbuf.Buffer
	why.Str("no configured BGP peer that you may see matches it, so the answer would hold no rows. The peers you may see are ")
	listed := min(len(known), knownPeerListMax)
	for i := range listed {
		if i > 0 {
			why.Str(", ")
		}
		writeKnownPeer(&why, known[i])
	}
	if unlisted := len(known) - listed; unlisted > 0 {
		why.Str(" and ").Int(int64(unlisted)).Str(" more")
	}

	var fix textbuf.Buffer
	fix.Str(cmdBgp).Str(" | limit peer ").Str(knownPeerSelector(known[0]))

	fault := opererr.New(problem.String(), why.String(), fix.String())
	return plugin.OperatorErrorResponse(fault), fault
}

// compareKnownPeers orders named peers before unnamed ones, then by name, then
// by address, so the list and the peer the fix names do not depend on the
// order the reactor answered its peers in.
func compareKnownPeers(a, b knownPeer) int {
	aUnnamed := a.name == ""
	bUnnamed := b.name == ""
	if aUnnamed != bUnnamed {
		if aUnnamed {
			return 1
		}
		return -1
	}
	if c := cmp.Compare(a.name, b.name); c != 0 {
		return c
	}
	return a.address.Compare(b.address)
}

// writeKnownPeer writes a named peer as `name (address)` and an unnamed one
// as its address.
func writeKnownPeer(tb *textbuf.Buffer, p knownPeer) {
	if p.name == "" {
		tb.Str(p.address.String())
		return
	}
	tb.Str(p.name).Str(" (").Str(p.address.String()).Str(")")
}

// knownPeerSelector answers the selector that selects p: its name, or its
// address when it has none.
func knownPeerSelector(p knownPeer) string {
	if p.name == "" {
		return p.address.String()
	}
	return p.name
}
