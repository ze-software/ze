// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: reactor_filter_events.go -- onFilterDefinitionChanged, the reader that takes no r.mu
// Related: reactor_peers.go -- addPeerLocked, doRemovePeer, the configured peer mutations
// Related: reactor_dynamic.go -- createDynamicPeer, removeDynamicPeer, the dynamic peer mutations
// Related: reactor_api.go -- reconcilePeersJournaled, the reload's remove and undo closures

package reactor

import "net/netip"

// putPeerLocked records peer under key in r.peers and republishes the peer
// list. Every production insert into r.peers goes through it, and
// TestPeerMapWritesGoThroughThePublishers refuses one that does not. The
// caller MUST hold r.mu for writing.
func (r *Reactor) putPeerLocked(key netip.AddrPort, peer *Peer) {
	r.peers[key] = peer
	if r.rmetrics != nil {
		r.rmetrics.bindPeerFSMStateGauge(key, peer)
	}
	r.publishPeersLocked()
}

// dropPeerLocked removes key from r.peers and republishes the peer list. Every
// production delete from r.peers goes through it, and
// TestPeerMapWritesGoThroughThePublishers refuses one that does not. The
// caller MUST hold r.mu for writing.
func (r *Reactor) dropPeerLocked(key netip.AddrPort) {
	if r.rmetrics != nil {
		if peer, exists := r.peers[key]; exists {
			r.rmetrics.deletePeerFSMStateGauge(key, peer)
		}
	}
	delete(r.peers, key)
	r.pruneBindFailures()
	r.publishPeersLocked()
}

// publishPeersLocked replaces the published peer list with a fresh slice of
// every peer in r.peers, configured and dynamic alike. It never changes a
// slice it published: a reader that loaded the old one keeps a whole, if
// older, view. peerSlice is not this: it answers the configured peers of a
// start map and leaves the dynamic ones out. The caller MUST hold r.mu for
// writing, so two publishers cannot interleave and leave the older list
// stored.
func (r *Reactor) publishPeersLocked() {
	list := make([]*Peer, 0, len(r.peers))
	for _, peer := range r.peers {
		list = append(list, peer)
	}
	r.peerList.Store(&list)
}

// publishedPeers returns the peer list as last published, taking no lock.
// It is for a reader that MUST NOT wait on r.mu (onFilterDefinitionChanged);
// any other reader takes r.mu and reads r.peers. The slice is shared with
// every other reader and MUST NOT be changed. A peer added after the load is
// missing from it, and a peer removed after the load is still in it.
func (r *Reactor) publishedPeers() []*Peer {
	list := r.peerList.Load()
	if list == nil {
		// New stores the first list before it returns the reactor, so only a
		// reactor built without New reaches this.
		panic("BUG: reactor: the peer list was read before New published one")
	}
	return *list
}
