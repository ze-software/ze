// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Related: reactor_peers.go -- AddDynamicPeerWithGrant refuses a new peer inside a running group's range
// Related: reactor_dynamic.go -- planDynamicGroupsLocked refuses a new range over a created peer, and the dynamic step removes the peer for a returning one
// Related: register_created_peer_removed.go -- the code reportYieldedPeers logs
//
// The configuration holds no peer that `create bgp peer` added, so the check of
// a configuration (config.BGPPeersInRanges) cannot see one. The reactor holds
// both the created peers and the running groups, and compares them here.
//
// A configuration the operator chose is refused when its range contains the
// address of a created peer. One that comes BACK never is: refusing it would
// leave a router on the configuration its operator lost access through. The
// created peer yields its address to the returning range instead.

package reactor

import (
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// createdPeerRangeFix opens the configuration, which holds the group's range. A
// created peer is not in it, so no single command changes both.
const createdPeerRangeFix = "ze config edit"

// BeginConfigReturn says that the reload now running brings an earlier
// configuration back: the revert or the abort of a confirmed commit, or the
// compensation of a rejected reload. Until end runs, a range of that
// configuration removes a created peer it contains instead of being refused.
//
// The plugin server calls it holding its config transaction lock, so no reload
// of another kind runs meanwhile. Returns can nest: a revert that fails is
// compensated inside its own. The caller MUST call end exactly once.
func (a *reactorAPIAdapter) BeginConfigReturn() (end func()) {
	a.r.configReturns.Add(1)
	return func() { a.r.configReturns.Add(-1) }
}

// createdPeerInRangeLocked refuses the creation of a peer at addr when a
// running dynamic group's range in the default instance contains the address.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) createdPeerInRangeLocked(addr netip.Addr) error {
	return r.createdPeerInRangeInInstanceLocked("", addr)
}

// createdPeerInRangeInInstanceLocked refuses the creation of a peer at addr in
// instance when a running dynamic group's range in that instance contains addr.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) createdPeerInRangeInInstanceLocked(instance string, addr netip.Addr) error {
	inst := canonicalInstance(instance)
	for _, group := range r.dynamicGroupsLocked(inst) {
		held, inside := config.BGPRangeHolding(group.Ranges, addr)
		if !inside {
			continue
		}
		found := createdPeerInRange{addr: addr, group: group.GroupName, held: held}
		var problem, why textbuf.Buffer
		problem.Str(addr.String()).Str(" is inside the range ").Str(held.String()).Str(" of ").Str(found.groupText())
		why.Str("An address belongs to the peer or to the group, never to both, and ").Str(found.groupText()).
			Str(" already accepts a session from this one. The range is changed in the configuration, not at this prompt: open the configuration, write the range so that it leaves ").
			Str(addr.String()).Str(" out, commit, and create the peer again.")
		return opererr.New(problem.String(), why.String(), createdPeerRangeFix)
	}
	return nil
}

// createdPeerInRange is one address of a peer `create bgp peer` adds that a
// range of a dynamic group contains.
type createdPeerInRange struct {
	addr  netip.Addr
	group string
	held  netip.Prefix
}

// groupText answers the dynamic group as an edit path.
func (c createdPeerInRange) groupText() string {
	return config.FormatEditPath([]string{"bgp", "group", c.group})
}

// createdPeersInRangesLocked answers the created peers whose address a range of
// groups contains, sorted by address, each with the first group that does.
// Caller MUST hold r.mu (read or write).
func (r *Reactor) createdPeersInRangesLocked(groups []*DynamicGroupConfig) []createdPeerInRange {
	var found []createdPeerInRange
	for addr := range r.createdPeers {
		for _, group := range groups {
			held, inside := config.BGPRangeHolding(group.Ranges, addr)
			if !inside {
				continue
			}
			found = append(found, createdPeerInRange{addr: addr, group: group.GroupName, held: held})
			break
		}
	}
	slices.SortFunc(found, func(a, b createdPeerInRange) int { return a.addr.Compare(b.addr) })
	return found
}

// refuseRangesOverCreatedPeersLocked refuses groups, the dynamic groups a commit
// or a reload is about to install, when a range of one contains the address of
// a peer `create bgp peer` added. The created peer stays through a reload that
// does not name it, so the alternative is the overlap itself, or a session torn
// down that the operator did not ask to end.
//
// It refuses nothing while an earlier configuration comes back
// (BeginConfigReturn): the peer yields (yieldCreatedPeersLocked).
// Caller MUST hold r.mu (read or write).
func (r *Reactor) refuseRangesOverCreatedPeersLocked(groups []*DynamicGroupConfig) error {
	if r.configReturns.Load() > 0 {
		return nil
	}
	found := r.createdPeersInRangesLocked(groups)
	if len(found) == 0 {
		return nil
	}
	first := found[0]
	var problem, why, fix textbuf.Buffer
	problem.Str("the range ").Str(first.held.String()).Str(" of ").Str(first.groupText()).
		Str(" contains ").Str(first.addr.String()).Str(", the address of a running peer that `create bgp peer` added")
	why.Str("An address belongs to the peer or to the group, never to both. The new configuration is not applied and the peer keeps its session. To keep the peer, write the range with prefixes that leave ").
		Str(first.addr.String()).Str(" out.")
	fix.Str(`ze cli -c "delete bgp peer `).Str(first.addr.String()).Byte('"')
	return opererr.New(problem.String(), why.String(), fix.String())
}

// verifyRangesOverCreatedPeers runs refuseRangesOverCreatedPeersLocked over a
// candidate's groups before anything is applied. A load that read no groups
// leaves the running ones in place, so it has nothing to judge.
func (r *Reactor) verifyRangesOverCreatedPeers(groups dynamicGroupsLoad) error {
	if !groups.read {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.refuseRangesOverCreatedPeersLocked(groups.groups)
}

// yieldedPeer is one created peer removed for a returning range.
type yieldedPeer struct {
	createdPeerInRange
	remoteAS uint32
}

// yieldCreatedPeersLocked removes every created peer whose address a range of
// groups contains: the peer, its mark, its bus authority and its entry in the
// running configuration, as `delete bgp peer` does. groups are the ones just
// installed, so their listeners are claimed before a removal releases one.
//
// A set refuseRangesOverCreatedPeersLocked judged and accepted holds no such
// peer, so this removes one only for a configuration that comes back. The peer
// stays removed when that return is itself undone: reportYieldedPeers gives the
// command that creates it again.
//
// Caller MUST hold r.mu for writing, and after releasing it MUST pass the
// removals to completeRemovals and the peers to reportYieldedPeers.
func (r *Reactor) yieldCreatedPeersLocked(groups []*DynamicGroupConfig) ([]peerRemoval, []yieldedPeer) {
	var removals []peerRemoval
	var yielded []yieldedPeer
	for _, found := range r.createdPeersInRangesLocked(groups) {
		r.dropPeerConfigLocked(r.createdPeers[found.addr])
		delete(r.createdPeers, found.addr)
		delete(r.createdPeerMeta, found.addr)
		key, peer, running := r.findPeerKeyByAddr(found.addr)
		if !running {
			continue
		}
		yielded = append(yielded, yieldedPeer{createdPeerInRange: found, remoteAS: peer.settingsSnapshot().PeerAS})
		// RFC 4486 Section 4: subcode 3 "Peer De-configured".
		removals = append(removals, r.removePeerLocked(key, peer, message.NotifyCeasePeerDeconfigured))
	}
	return removals, yielded
}

// reportYieldedPeers tells the operator which created peers left, why, and how
// to create each again. Caller MUST NOT hold r.mu.
func reportYieldedPeers(yielded []yieldedPeer) {
	for i := range yielded {
		peer := &yielded[i]
		addr := peer.addr.String()
		var command, text textbuf.Buffer
		fix := command.Str(`ze cli -c "create bgp peer `).Str(addr).Str(" asn ").Uint32(peer.remoteAS).Byte('"').String()
		reactorLogger().Warn("a peer that `create bgp peer` added is removed and stays removed: the earlier configuration is back, and the range of a dynamic group in it contains the address. Once the range leaves the address out, create the peer again, with the options it was created with",
			"code", codeCreatedPeerRemoved,
			"peer", addr,
			"group", peer.groupText(),
			"range", peer.held.String(),
			"fix", fix)
		text.Str("the peer ").Str(addr).Str(" that `create bgp peer` added is removed and stays removed: the range ").
			Str(peer.held.String()).Str(" of ").Str(peer.groupText()).
			Str(" in the earlier configuration, now back, contains the address. Once the range leaves it out, create the peer again, with the options it was created with")
		report.RaiseErrorFix(reportSourceBGP, codeCreatedPeerRemoved, addr, report.FitMessage(text.String()), fix)
	}
}
