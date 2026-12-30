// Design: docs/architecture/plugin/rib-storage-design.md -- independent forwarding and learned scopes.
package rib

import (
	"bytes"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// captureScopedSourceKeysLocked preserves only this operation's current native
// keys while a route that no neighbor sent can win the forwarding and hide a
// different learned winner (forwardingCanHideLearnedLocked). It creates no
// history. Caller MUST hold peerMu and later reconcileSourceKeys unlocked.
func (r *RIBManager) captureScopedSourceKeysLocked(routes *storage.PeerRIB) []affectedPrefix {
	if !r.forwardingCanHideLearnedLocked() {
		return nil
	}
	if routes == nil {
		return nil
	}
	var keys []affectedPrefix
	flags := routes.AddPathFamilies()
	for _, fam := range routes.Families() {
		if ribevents.IsFlowSpec(fam) {
			continue
		}
		routes.IterateFamily(fam, func(raw []byte, _ storage.RouteEntry) bool {
			keys = append(keys, affectedPrefix{fam: fam, nlriBytes: bytes.Clone(raw), addPath: flags[fam]})
			return true
		})
	}
	return keys
}

// forwardingCanHideLearnedLocked reports whether this instance holds a route
// that can win the forwarding without entering the learned selection: an
// operator's injected route, or one that an import rule or a route target
// brought from another instance, such as a static or connected route. The best
// record then names no neighbor, so the purge of one (purgeBestPrevForOwner)
// does not find its route in the learned selection. Caller MUST hold peerMu.
func (r *RIBManager) forwardingCanHideLearnedLocked() bool {
	if len(r.ribInPool[bgpProtocolID]) != 0 {
		return true
	}
	if r.vrfLeaks != nil && len(r.vrfLeaks.entries) != 0 {
		return true
	}
	return r.hasL3VPNImportedLocked()
}

// reconcileSourceKeys MUST follow captureScopedSourceKeysLocked with peerMu
// released. Its finite operation-local key set is also its memory/work bound.
func (r *RIBManager) reconcileSourceKeys(keys []affectedPrefix) {
	batch := r.beginForkedBatch()
	defer batch.end()
	for _, key := range keys {
		if change, changed := r.checkBestPathChange(key.fam, key.nlriBytes, key.addPath, nil); changed {
			r.publishElected([]bestChangeEntry{change}, key.fam)
		}
	}
}
