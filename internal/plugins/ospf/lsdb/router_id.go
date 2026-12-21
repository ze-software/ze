// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- a change of the Router ID.
// Related: origination.go -- flushSelfLSA and nextOwnSequenceForce
// Related: injected.go -- the record of injected LSAs, which this ends

package lsdb

import (
	"cmp"
	"slices"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// RetireRouterID flushes every LSA this router originated under old, injected ones included, and
// answers how many it found. A pass that still reads the old configuration originates nothing
// under old after that. The caller MUST call it before the engine adopts the new Router ID, while
// the neighbors still accept what the router sends under old, and after it ended a graceful
// restart, whose LSAs must not be flushed (RFC 3623 Section 2). It asks for the topology, so the
// caller MUST NOT hold a lock the topology function takes. It waits for no acknowledgment.
//
// RFC 2328 Appendix C.1: "Before restarting in order to change its Router ID, the router should
// flush its self-originated LSAs from the routing domain (see Section 14.1), or they will persist
// for up to MaxAge minutes."
//
// RFC 5340 Appendix C.1: "Before restarting due to a Router ID change, the router should flush its
// self-originated LSAs from the routing domain (see Section 14.1 of [OSPFV2])."
func (d *LSDB) RetireRouterID(old types.RouterID) int {
	if old == (types.RouterID{}) {
		return 0
	}
	d.injectMu.Lock()
	defer d.injectMu.Unlock()
	var own []lsaRef
	collect := func(store *areaDB, iface string, area types.AreaID) {
		for key := range store.entries {
			if key.AdvertisingRouter == old {
				own = append(own, lsaRef{iface: iface, area: area, key: key})
			}
		}
	}
	d.mu.Lock()
	d.retiredRouter = old
	d.forgetInjectedLocked(func(lsaRef) bool { return true })
	for area, store := range d.areas {
		collect(store, "", area)
	}
	collect(d.asExternal, "", types.BackboneArea)
	collect(d.asOpaque, "", types.BackboneArea)
	for iface, store := range d.links {
		collect(store, iface, types.AreaID{})
	}
	d.mu.Unlock()
	slices.SortStableFunc(own, func(a, b lsaRef) int { return cmp.Compare(flushTurn(a), flushTurn(b)) })
	for _, ref := range own {
		d.flushRef(ref)
	}
	return len(own)
}

// flushTurn orders the flush of RetireRouterID, lowest first. A neighbor drops a virtual link to
// this router once the transit area no longer describes a path to it, or, on OSPFv3, no longer
// gives the address of its other end. So the LSAs that describe the topology leave last, and those
// of the backbone, which cross the virtual link, leave before those of the other areas, one of
// which is the transit area. The Intra-Area-Prefix-LSAs of such an area leave with its topology.
//
// RFC 5340 Section 4.8.1: "The collection of intra-area-prefix-LSAs originated by the virtual
// neighbor is examined, with the virtual neighbor's IP address being set to the first prefix
// encountered with the LA-bit set."
func flushTurn(ref lsaRef) int {
	if ref.key.Type.Topology() {
		if ref.area.IsBackbone() {
			return 1
		}
		return 2
	}
	if ref.key.Type.IntraAreaPrefix() {
		if ref.area.IsBackbone() {
			return 0
		}
		return 2
	}
	return 0
}
