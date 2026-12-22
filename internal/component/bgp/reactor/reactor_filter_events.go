// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: stale_readvertise_chain.go -- noteExportPolicyChangeLocked, the watermark it raises
// Related: policy_reload_reconcile.go -- enqueueExportReconcile, post-commit per-peer reconciliation
// Related: ../filterapi/policy.go -- Policy.NamesExternalFilter, the match
// Related: reactor_peer_list.go -- publishedPeers, the peer list read without r.mu

package reactor

import (
	"net/netip"
	"strings"

	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/events"
)

// filterDefinitionChanged is the typed handle of bgp:filter-definition-changed.
// Registering the payload type makes the plugin server decode an emitted JSON
// payload once, and refuse the emit to its emitter when it does not decode, so
// the subscriber below never sees a notice it cannot read.
var filterDefinitionChanged = events.Register[bgpevents.FilterDefinitionChanged](
	bgpevents.Namespace, bgpevents.EventFilterDefinitionChanged)

// peerReadinessChanged is the typed handle of bgp:peer-readiness-changed. An
// emit whose payload does not decode is refused to its emitter, as above.
var peerReadinessChanged = events.Register[bgpevents.PeerReadinessChanged](
	bgpevents.Namespace, bgpevents.EventPeerReadinessChanged)

// filterDefinitionRef is one "<plugin>:<filter>" ref of a definition notice.
type filterDefinitionRef struct {
	plugin, filter string
}

// subscribeFilterDefinitions makes a filter plugin's definition change reach
// the export watermark and post-commit export reconciliation worker. A change
// inside an external plugin's own data leaves the chain text, and so
// Policy.SameDecisions, unchanged, so only the plugin can say it happened.
// Must be called after SetEventBus and before StartWithContext starts the
// listeners and peers, so every active policy is covered; the unsubscribe is
// kept with eventBusUnsubs.
func (r *Reactor) subscribeFilterDefinitions() {
	if r.eventBus == nil {
		return
	}
	unsubscribe := filterDefinitionChanged.Subscribe(r.eventBus, r.onFilterDefinitionChanged)
	r.eventBusUnsubs = append(r.eventBusUnsubs, unsubscribe)
}

// subscribePeerReadiness makes a filter plugin's readiness notice reach the
// peers it names. It has the same ordering contract as
// subscribeFilterDefinitions: after SetEventBus, before the peers start.
func (r *Reactor) subscribePeerReadiness() {
	if r.eventBus == nil {
		return
	}
	unsubscribe := peerReadinessChanged.Subscribe(r.eventBus, r.onPeerReadinessChanged)
	r.eventBusUnsubs = append(r.eventBusUnsubs, unsubscribe)
}

// onPeerReadinessChanged leaves a wake for each peer the notice names, so a
// peer that waits for a filter's data asks its plugins again. The notice never
// starts or ends a session: only an answer to the peer-ready question does. A
// peer that does not wait needs no notice, because its plugins are asked once
// more before its session is Established.
//
// It runs inside the emit, so it calls no plugin and writes to no session, and
// like onFilterDefinitionChanged it NEVER takes r.mu.
func (r *Reactor) onPeerReadinessChanged(notice bgpevents.PeerReadinessChanged) {
	named := peerScopeOf(notice.Peers)
	if len(named) == 0 {
		return
	}
	for _, peer := range r.publishedPeers() {
		if peer.namedIn(named) {
			peer.wakeReadiness()
		}
	}
}

// namedIn reports whether scope (peerScopeOf) holds p's name or address.
// Safe for concurrent use: it takes p.mu alone.
func (p *Peer) namedIn(scope map[string]struct{}) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.matchesDefinitionScopeLocked(scope, nil)
}

// wakeReadiness tells p that a filter's answer about it may have changed: the run
// loop through a channel that holds one token, where a token already waiting
// carries the same news, each connection that holds its OPEN through
// readinessNotice, and filterRecheckWorker, which asks about a member of a listen
// range that left. It takes no lock, because a commit calls it with p.mu held.
func (p *Peer) wakeReadiness() {
	next := make(chan struct{})
	if notice := p.readinessNotice.Swap(&next); notice != nil {
		close(*notice)
	}
	select {
	case p.readinessWake <- struct{}{}:
	default: // a wake is already pending
	}
	p.wakeRecheck()
}

// peerScopeOf answers the set of peer identities a notice names: each name as
// written, and an address in its canonical form too. An empty name is dropped.
func peerScopeOf(names []string) map[string]struct{} {
	scope := make(map[string]struct{}, len(names))
	for _, raw := range names {
		if raw == "" {
			continue
		}
		scope[raw] = struct{}{}
		if addr, err := netip.ParseAddr(raw); err == nil {
			scope[addr.Unmap().String()] = struct{}{}
		}
	}
	return scope
}

// onFilterDefinitionChanged handles bgp:filter-definition-changed notices:
//   - "apply" and "rollback": advance the export generation and watermark of
//     matching peers only, with zero reconciliation enqueued (so rolled-back
//     transactions never emit UPDATEs).
//   - "commit": enqueue matching established peers onto the long-lived
//     coalescing exportReconcileWorker without blocking.
//   - "" (legacy third-party filter plugin): advance watermarks and enqueue
//     matching established peers.
//   - Any other phase value: ignored cleanly.
//
// When notice.Peers or notice.Groups is non-empty, matching is narrowed to
// peers whose canonical address or name appears in notice.Peers, or whose
// GroupName appears in notice.Groups.
//
// It runs synchronously on the engine side of the emit (the plugin server's
// dispatchEngineEvent), so it reads only resolved member identities, moves
// counters, and enqueues onto the leaf-locked worker queue without running any
// evaluator or doing I/O.
//
// It NEVER takes r.mu: it reads the published peer list (publishedPeers),
// takes each peer's p.mu only for its own match, and enqueues under the leaf
// exportReconcile.mu after releasing p.mu. The emit can arrive from a filter
// plugin's config-apply while a reload waits on r.mu as writer, behind a reader
// of r.mu that waits on that same plugin. Queued on r.mu here, the emit would
// close that cycle until rpc.FilterUpdateTimeout. The route refresh commands
// were such readers; they now release r.mu before they write
// (chooseRefreshTargets), and this rule stands for any other.
func (r *Reactor) onFilterDefinitionChanged(notice bgpevents.FilterDefinitionChanged) {
	var bumpWatermark, enqueue bool
	switch notice.Phase {
	case bgpevents.FilterDefinitionPhaseApply, bgpevents.FilterDefinitionPhaseRollback:
		bumpWatermark = true
	case bgpevents.FilterDefinitionPhaseCommit:
		enqueue = true
	case "":
		bumpWatermark = true
		enqueue = true
	default:
		return
	}

	refs := make([]filterDefinitionRef, 0, len(notice.Refs))
	for _, ref := range notice.Refs {
		plugin, filter, named := strings.Cut(ref, ":")
		// A ref without both a non-empty plugin and filter names no external
		// member, so no policy can run it: like an unknown ref, it changes nothing.
		if !named {
			continue
		}
		if plugin == "" {
			continue
		}
		if filter == "" {
			continue
		}
		refs = append(refs, filterDefinitionRef{plugin: plugin, filter: filter})
	}
	if len(refs) == 0 {
		return
	}

	scoped := len(notice.Peers) > 0 || len(notice.Groups) > 0
	var peerScope, groupScope map[string]struct{}
	if scoped {
		if len(notice.Peers) > 0 {
			peerScope = peerScopeOf(notice.Peers)
		}
		if len(notice.Groups) > 0 {
			groupScope = make(map[string]struct{}, len(notice.Groups))
			for _, grp := range notice.Groups {
				if grp != "" {
					groupScope[grp] = struct{}{}
				}
			}
		}
	}

	var toEnqueue []*Peer
	for _, peer := range r.publishedPeers() {
		if !peer.matchFilterDefinitionsChanged(refs, bumpWatermark, scoped, peerScope, groupScope) {
			continue
		}
		if enqueue && peer.State() == PeerStateEstablished {
			toEnqueue = append(toEnqueue, peer)
		}
	}
	if len(toEnqueue) > 0 {
		r.enqueueExportReconcile(toEnqueue...)
	}
}

// matchFilterDefinitionsChanged checks whether p's installed export policy
// runs any of refs (and matches the optional peer/group scope). When
// bumpWatermark is true and p matches, it raises p's export generation and
// watermark once. A dynamic peer's installed policy is its resolved one, so a
// notice for one concrete instance matches only the peers that resolved to it.
// Safe for concurrent use: it takes p.mu without ever acquiring Reactor.mu.
func (p *Peer) matchFilterDefinitionsChanged(refs []filterDefinitionRef, bumpWatermark, scoped bool, peerScope, groupScope map[string]struct{}) bool {
	if bumpWatermark {
		p.mu.Lock()
		defer p.mu.Unlock()
	} else {
		p.mu.RLock()
		defer p.mu.RUnlock()
	}
	matchedRef := false
	for _, ref := range refs {
		if p.settings.ExportPolicy.NamesExternalFilter(ref.plugin, ref.filter) {
			matchedRef = true
			break
		}
	}
	if !matchedRef {
		return false
	}
	if scoped && !p.matchesDefinitionScopeLocked(peerScope, groupScope) {
		return false
	}
	if bumpWatermark {
		// By analogy with RFC 2918 Section 4 (runStaleChain): the routes
		// already sent were judged by the definition this notice replaced.
		p.noteExportPolicyChangeLocked()
	}
	return true
}

func (p *Peer) matchesDefinitionScopeLocked(peerScope, groupScope map[string]struct{}) bool {
	if len(peerScope) > 0 {
		if _, ok := peerScope[p.addrString]; ok {
			return true
		}
		if p.settings.Address.IsValid() {
			if _, ok := peerScope[p.settings.Address.Unmap().String()]; ok {
				return true
			}
		}
		if p.settings.Name != "" {
			if _, ok := peerScope[p.settings.Name]; ok {
				return true
			}
		}
	}
	if len(groupScope) > 0 && p.settings.GroupName != "" {
		if _, ok := groupScope[p.settings.GroupName]; ok {
			return true
		}
	}
	return false
}
