// Design: docs/architecture/api/process-protocol.md -- peer startup after config publication
// Related: reactor.go -- StartPeers and the plugin startup barrier
package reactor

import (
	"context"
	"maps"
	"net/netip"

	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

func init() {
	if err := pluginserver.RegisterConfigPreparation("bgp-refused-peer-start", prepareRefusedPeerStart); err != nil {
		panic("BUG: BGP peer startup preparation registration failed: " + err.Error())
	}
}

// peerStartPublication holds the peer definitions before the first overlapping
// candidate. A newer pending candidate can still own tentative live peers.
type peerStartPublication struct {
	reactor    *Reactor
	pending    map[uint64]bool
	accepted   uint64
	unrestored uint64
	confirmed  uint64
	before     map[peerStartIdentity]peerStartBaseline
	groups     map[string]peerStartBaseline
}

// Each successful preparation MUST receive one completion for its generation.
type peerStartCandidate struct {
	publication *peerStartPublication
	generation  uint64
}

// The editor name survives an endpoint change. A group's dynamic members
// share its editor path, so their learned addresses distinguish them.
type peerStartIdentity struct {
	owner  string
	member netip.AddrPort
}

func startIdentity(s *PeerSettings) peerStartIdentity {
	id := peerStartIdentity{owner: peerListenOwner(s)}
	if s.IsDynamic || s.Name == "" {
		id.member = s.PeerKey()
	}
	return id
}

type peerStartBaseline struct {
	settings  *PeerSettings
	undecoded bool
	released  bool
}

func prepareRefusedPeerStart(server *pluginserver.Server, ctx context.Context, tree map[string]any, generation uint64) (pluginserver.ConfigPreparation, error) {
	return preparePeerStartCandidate(server, ctx, tree, generation, false)
}

func preparePeerStartCandidate(server *pluginserver.Server, ctx context.Context, tree map[string]any, generation uint64, firstAttachment bool) (pluginserver.ConfigPreparation, error) {
	adapter, _ := server.Reactor().(*reactorAPIAdapter)
	if adapter == nil {
		if tree["bgp"] != nil {
			// This reload can attach its first BGP reactor after preparation.
			// Only its post-plugin-readiness refusal gives completion work.
			return &initialPeerStartCandidate{server: server, generation: generation}, nil
		}
		return nil, nil //nolint:nilnil // No BGP reactor owns this reload.
	}
	r := adapter.r
	r.peerStartMu.Lock()
	defer r.peerStartMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if firstAttachment && generation <= r.peerStartAccepted {
		return nil, nil //nolint:nilnil // A later reload already owns the live definitions.
	}

	if !r.hasRefusedPeerStartLocked() {
		if tree["bgp"] != nil && !r.peersStarted && !r.stopping {
			return &initialPeerStartCandidate{server: server, generation: generation, reactor: r}, nil
		}
		return nil, nil //nolint:nilnil // Ordinary peer startup belongs to plugin readiness.
	}
	if r.peerStartPublication == nil {
		p := &peerStartPublication{reactor: r, pending: make(map[uint64]bool), before: make(map[peerStartIdentity]peerStartBaseline, r.totalPeerCountLocked()), groups: make(map[string]peerStartBaseline, len(r.dynamicGroups))}
		decoders := r.peerFamilyDecoders()
		r.forEachPeerLocked(func(_ peerKey, peer *Peer) {
			s := peer.reloadSettingsSnapshot()
			p.before[startIdentity(s)] = peerStartBaseline{settings: s, undecoded: decoders.refusal(peer) != nil, released: peer.releasedAfterRefusal}
		})
		for _, group := range r.dynamicGroups {
			if s := group.Settings; s != nil {
				p.groups[group.GroupName] = peerStartBaseline{settings: s, undecoded: decoders.missingFamily(s.Capabilities) != ""}
			}
		}
		r.peerStartPublication = p
	}
	// Preparation follows the server's successful retry of any failed restoration.
	if pluginserver.ConfigRuntimeReconciled(ctx) && generation > r.peerStartPublication.unrestored {
		r.peerStartPublication.confirmed = max(r.peerStartPublication.confirmed, generation)
		r.peerStartPublication.unrestored = 0
	}
	r.peerStartPublication.pending[generation] = true
	return &peerStartCandidate{publication: r.peerStartPublication, generation: generation}, nil
}

// hasRefusedPeerStartLocked reports whether the running reactor is waiting
// for a published correction. The caller holds r.mu.
func (r *Reactor) hasRefusedPeerStartLocked() bool {
	return r.running && !r.stopping && r.peerStartRefusal != nil
}

type initialPeerStartCandidate struct {
	reactor    *Reactor
	server     *pluginserver.Server
	generation uint64
}

func (c *initialPeerStartCandidate) Complete(ctx context.Context, accepted bool) error {
	if !accepted {
		return nil
	}
	if c.reactor != nil {
		adapter, _ := c.server.Reactor().(*reactorAPIAdapter)
		if adapter == nil {
			return nil
		}
		if adapter.r != c.reactor {
			return nil
		}
	}
	p, err := preparePeerStartCandidate(c.server, ctx, nil, c.generation, true)
	if err != nil {
		return err
	}
	if p == nil {
		return nil
	}
	return p.Complete(ctx, true)
}

// Complete runs after the outer publication decision, including rollback.
// A newer tentative config MUST keep an older acceptance from opening peers.
// Once no newer candidate owns the live peers, compare their definitions
// under the same start lock as a plugin callback.
func (c *peerStartCandidate) Complete(ctx context.Context, accepted bool) error {
	incomplete := pluginserver.ConfigRestorationIncomplete(ctx)
	p := c.publication
	r := p.reactor
	r.peerStartMu.Lock()
	defer r.peerStartMu.Unlock()
	r.mu.Lock()
	if r.peerStartPublication != p {
		r.mu.Unlock()
		return nil // The reactor began another lifetime.
	}
	delete(p.pending, c.generation)
	if incomplete && c.generation >= p.confirmed {
		p.unrestored = max(p.unrestored, c.generation)
	}
	if accepted {
		p.accepted = max(p.accepted, c.generation)
		r.peerStartAccepted = max(r.peerStartAccepted, c.generation)
		if pluginserver.ConfigRuntimeReconciled(ctx) && c.generation > p.unrestored {
			p.unrestored = 0
			p.confirmed = max(p.confirmed, c.generation)
		}
	}
	if p.unrestored != 0 {
		r.mu.Unlock()
		return nil
	}
	for generation := range p.pending {
		if generation > p.accepted {
			r.mu.Unlock()
			return nil
		}
	}
	if !r.hasRefusedPeerStartLocked() {
		r.peerStartPublication = nil
		r.mu.Unlock()
		return nil
	}
	population := r.peersOfEveryInstanceLocked()
	waiting := make(map[peerKey]*Peer)
	decoders := r.peerFamilyDecoders()
	groups := make(map[string]bool, len(r.dynamicGroups))
	for _, group := range r.dynamicGroups {
		s := group.Settings
		if s == nil {
			continue
		}
		if decoders.missingFamily(s.Capabilities) != "" {
			continue
		}
		before, existed := p.groups[group.GroupName]
		if r.releasedDynamicGroups[group.GroupName] || p.accepted != 0 && (!existed || before.requiresStart(s, nil)) {
			groups[group.GroupName] = true
		}
	}
	var blocker *undecodedFamilyRefusal
	for key, peer := range population {
		s := peer.reloadSettingsSnapshot()
		before := p.before[startIdentity(s)]
		if current := decoders.refusal(peer); current != nil {
			if blocker == nil {
				blocker = current
			}
			continue
		}
		if peer.releasedAfterRefusal {
			continue
		}
		// A rollback can have rebuilt an already admitted peer. Only an
		// accepted change can admit one that was still waiting beforehand.
		if before.released {
			waiting[key] = peer
			continue
		}
		// groups names the dynamic groups of the default instance alone. A
		// member in a named one waits until the barrier opens.
		if key.instance == "" && s.IsDynamic && groups[s.GroupName] {
			waiting[key] = peer
			continue
		}
		if p.accepted != 0 && before.requiresStart(s, peer.currentSession()) {
			waiting[key] = peer
		}
	}
	open := p.accepted != 0 && blocker == nil
	if blocker != nil {
		r.peerStartRefusal = blocker
	}
	if !open && len(waiting) == 0 && maps.Equal(r.releasedDynamicGroups, groups) {
		r.peerStartPublication = nil
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	// GTSM reconciliation and the locator event call other owners and must
	// run without r.mu. peerStartMu keeps another publication from starting.
	r.preparePeerStartupByKey(population)
	r.mu.Lock()
	if r.peerStartPublication != p {
		r.mu.Unlock()
		return nil
	}
	r.peerStartPublication = nil
	if !r.hasRefusedPeerStartLocked() {
		r.mu.Unlock()
		return nil
	}
	decoders = r.peerFamilyDecoders()
	if !r.peersStarted {
		r.releasedDynamicGroups = groups
		for addr, peer := range r.peers {
			s := peer.Settings()
			if !peer.releasedAfterRefusal && s.IsDynamic && groups[s.GroupName] && decoders.refusal(peer) == nil {
				waiting[peerKey{addr: addr}] = peer
			}
		}
	}
	// A member can arrive while the startup dependencies run. Recheck the
	// live families before opening the global barrier and never start a peer
	// whose configuration was removed meanwhile. The barrier holds the peers of
	// every network instance, so it opens for all of them.
	if open {
		if current := r.validatePeerFamiliesByKey(r.peersOfEveryInstanceLocked()); current == nil {
			waiting = r.openPeerStartBarrierByKeyLocked()
		} else {
			r.peerStartRefusal = current
		}
	}
	for key, peer := range waiting {
		if r.peerMapLocked(key.instance)[key.addr] != peer {
			continue
		}
		if !r.peersStarted {
			if decoders.refusal(peer) != nil {
				continue
			}
			peer.releasedAfterRefusal = true
		}
		peer.StartWithContext(r.ctx)
	}
	started := r.peersStarted
	r.mu.Unlock()
	if started {
		reactorLogger().Info("bgp peers started")
	}
	return nil
}

// peersOfEveryInstanceLocked copies the peers of every network instance, the
// default one included. Caller MUST hold r.mu.
func (r *Reactor) peersOfEveryInstanceLocked() map[peerKey]*Peer {
	peers := make(map[peerKey]*Peer, r.totalPeerCountLocked())
	r.forEachPeerLocked(func(key peerKey, peer *Peer) { peers[key] = peer })
	return peers
}

func (b peerStartBaseline) requiresStart(current *PeerSettings, session *Session) bool {
	if b.undecoded {
		return true
	}
	if b.settings == nil {
		// The accepted configuration added a static peer. A new dynamic
		// address by itself is a connection, not a configuration repair.
		return !current.IsDynamic
	}
	return !peerSettingsEqual(b.settings, current) && peerSettingsRestartRequired(b.settings, current, session)
}
