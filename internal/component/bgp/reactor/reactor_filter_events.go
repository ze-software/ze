// Design: docs/architecture/core-design.md -- Policy Filter Chain, external filter definition change
// Related: stale_readvertise_chain.go -- noteExportPolicyChangeLocked, the watermark it raises
// Related: ../filterapi/policy.go -- Policy.NamesExternalFilter, the match
// Related: reactor_peer_list.go -- publishedPeers, the peer list read without r.mu

package reactor

import (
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

// filterDefinitionRef is one "<plugin>:<filter>" ref of a definition notice.
type filterDefinitionRef struct {
	plugin, filter string
}

// subscribeFilterDefinitions makes a filter plugin's definition change reach
// the export watermark. A change inside an external plugin's own data leaves
// the chain text, and so Policy.SameDecisions, unchanged, so only the plugin can
// say it happened. Must be called after SetEventBus and before StartWithContext
// starts the listeners and peers, so every active policy is covered; the
// unsubscribe is kept with eventBusUnsubs.
func (r *Reactor) subscribeFilterDefinitions() {
	if r.eventBus == nil {
		return
	}
	unsubscribe := filterDefinitionChanged.Subscribe(r.eventBus, r.onFilterDefinitionChanged)
	r.eventBusUnsubs = append(r.eventBusUnsubs, unsubscribe)
}

// onFilterDefinitionChanged raises the export generation and watermark of every
// peer whose installed export policy runs a named member, so its stale routes
// re-judge whole-chain on their next pass. It schedules no RIB scan and sends no
// UPDATE.
//
// It runs synchronously on the engine side of the emit (the plugin server's
// dispatchEngineEvent), so the emitting plugin's EmitEvent returns, and its
// Apply or rollback acknowledges, only after every matching watermark moved.
// It therefore reads only resolved member identities and moves counters: it
// runs no evaluator and does no I/O.
//
// It never takes r.mu: it reads the published peer list (publishedPeers) and
// takes each peer's p.mu only for its own match. The emit can arrive from a
// filter plugin's config-apply while a reload waits on r.mu as writer, behind a
// route refresh that holds r.mu as reader across a session write waiting on
// that plugin's filter-update. Queued on r.mu here, the emit would close that
// cycle until rpc.FilterUpdateTimeout. A peer added after the load starts with
// its watermark raised (raiseExportPolicyFrom) and has sent nothing, so it owes
// no raise; a peer removed after the load is raised to no effect.
func (r *Reactor) onFilterDefinitionChanged(notice bgpevents.FilterDefinitionChanged) {
	refs := make([]filterDefinitionRef, 0, len(notice.Refs))
	for _, ref := range notice.Refs {
		plugin, filter, named := strings.Cut(ref, ":")
		// A ref without a plugin names no external member, so no policy can
		// run it: like an unknown ref, it changes nothing.
		if !named {
			continue
		}
		refs = append(refs, filterDefinitionRef{plugin: plugin, filter: filter})
	}
	if len(refs) == 0 {
		return
	}
	for _, peer := range r.publishedPeers() {
		peer.noteFilterDefinitionsChanged(refs)
	}
}

// noteFilterDefinitionsChanged raises p's export generation and watermark once
// when its installed export policy runs any of refs, however many it runs. A
// dynamic peer's installed policy is its resolved one, so a notice for one
// concrete instance moves only the peers that resolved to it. Safe for
// concurrent use: it takes p.mu for writing, as every export policy publish
// does (noteExportPolicyChangeLocked).
func (p *Peer) noteFilterDefinitionsChanged(refs []filterDefinitionRef) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ref := range refs {
		if p.settings.ExportPolicy.NamesExternalFilter(ref.plugin, ref.filter) {
			// By analogy with RFC 2918 Section 4 (runStaleChain): the routes
			// already sent were judged by the definition this notice replaced.
			p.noteExportPolicyChangeLocked()
			return
		}
	}
}
