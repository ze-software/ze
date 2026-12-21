// Design: docs/architecture/ospf/ospf-ext-14-debug-introspection.md -- the injected-LSA record.
// Related: origination.go -- OriginateSelf and nextOwnSequenceForce, which leave a recorded LSA alone.
// Related: link_scope.go -- OriginateLinkSelf, nextLinkOwnSequence and ReleaseLink, the same for a link.
// Related: router_id.go -- RetireRouterID, which ends every injection.
//
// An operator can put a crafted LSA in the database. It names this router, so the
// self-origination passes would flush it as stale, or replace it with the LSA they build under
// the same key. The database records each one, and the functions every pass goes through read the
// record. An LSA leaves the record when the operator withdraws it, when its link is released, when
// the Router ID changes, when the engine stops and when the LSA itself leaves the database. The
// record is not persisted.

package lsdb

import (
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// lsaRef names one LSA of this router in the store that holds it. iface is set for a link-scope
// LSA only, and area for an area-scope one only.
type lsaRef struct {
	iface string
	area  types.AreaID
	key   types.LSAKey
}

func refOnLink(iface string, key types.LSAKey) lsaRef {
	return lsaRef{iface: iface, key: key}
}

// refInArea leaves the area out for an AS-scope LSA. The database holds one such LSA, and its
// own-sequence record can stand under the area a neighbor returned it from.
func refInArea(area types.AreaID, key types.LSAKey) lsaRef {
	if isASWideType(key.Type) {
		return lsaRef{key: key}
	}
	return lsaRef{area: area, key: key}
}

// SetInjectedObserver wires fn to hear of each LSA that enters the injected record (delta 1) and
// leaves it (delta -1). fn runs under the database lock, so it MUST NOT call the LSDB.
func (d *LSDB) SetInjectedObserver(fn func(key types.LSAKey, delta float64)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.onInjected = fn
}

// InjectSelf originates an LSA of area or AS scope for the operator, as OriginateSelf does for
// Ze, and records it. From then on Ze neither flushes nor replaces the LSA under key, until the
// record ends. It answers false when it installed nothing. Safe for concurrent use.
func (d *LSDB) InjectSelf(area types.AreaID, key types.LSAKey, body []byte, enc SelfLSAEncoder) (packet.LSAHeader, bool) {
	return d.inject(refInArea(area, key), func() (packet.LSAHeader, bool) {
		return d.originateSelf(area, key, body, enc)
	})
}

// InjectLinkSelf is InjectSelf for an LSA of link scope on iface. ReleaseLink ends it too. Safe
// for concurrent use.
func (d *LSDB) InjectLinkSelf(iface string, area types.AreaID, key types.LSAKey, body []byte, enc SelfLSAEncoder) (packet.LSAHeader, bool) {
	return d.inject(refOnLink(iface, key), func() (packet.LSAHeader, bool) {
		return d.originateLinkSelf(iface, area, key, body, enc)
	})
}

// inject records ref before originate installs the LSA, so that no pass can flush the LSA in
// between. An origination that installed nothing leaves the record as it was, and so does one that
// flushed the LSA because its sequence number is the last one (RFC 2328 Section 12.1.6). A stopped
// database takes no injection.
func (d *LSDB) inject(ref lsaRef, originate func() (packet.LSAHeader, bool)) (packet.LSAHeader, bool) {
	d.injectMu.Lock()
	defer d.injectMu.Unlock()
	if d.injectClosed {
		return packet.LSAHeader{}, false
	}
	d.mu.Lock()
	_, held := d.injected[ref]
	if !held {
		d.injected[ref] = struct{}{}
		d.countInjectedLocked(ref, 1)
	}
	d.mu.Unlock()
	h, installed := originate()
	if installed && d.keepInjected(ref) {
		return h, true
	}
	if !held {
		d.forgetInjected(func(other lsaRef) bool { return other == ref })
	}
	return h, false
}

// keepInjected reports whether the database holds the LSA ref names and has not flushed it, and
// records ref again when its record is gone. The flushed copy of an earlier withdrawal can leave
// the database after inject recorded the key and before it installed the new LSA, and it takes the
// record with it (endInjectionLocked). The caller MUST NOT hold d.mu.
func (d *LSDB) keepInjected(ref lsaRef) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	store := d.dbForReadLocked(ref.area, ref.key)
	if ref.iface != "" {
		store = d.linkForReadLocked(ref.iface)
	}
	if store == nil {
		return false
	}
	entry := store.entries[ref.key]
	if entry == nil {
		return false
	}
	if entry.purged {
		return false
	}
	if !d.isInjectedLocked(ref) {
		d.injected[ref] = struct{}{}
		d.countInjectedLocked(ref, 1)
	}
	return true
}

// endInjectionLocked drops the record of ref when its LSA leaves the database. A withdrawal has
// dropped it before that. What is left is an LSA that reached the last sequence number or MaxAge
// by itself, and its record would keep Ze's own LSA out for ever. The caller MUST hold d.mu.
func (d *LSDB) endInjectionLocked(ref lsaRef) {
	d.forgetInjectedLocked(func(other lsaRef) bool { return other == ref })
}

// WithdrawInjected MaxAge-flushes the LSA the operator injected under key, on every link for one
// of link scope, and answers how many it withdrew. It answers 0, and flushes nothing, when none
// is recorded: Ze's own LSAs are not the operator's to withdraw. The next pass originates the LSA
// of Ze's own under key when there is one. Safe for concurrent use.
func (d *LSDB) WithdrawInjected(key types.LSAKey) int {
	d.injectMu.Lock()
	defer d.injectMu.Unlock()
	withdrawn := d.forgetInjected(func(ref lsaRef) bool { return ref.key == key })
	for _, ref := range withdrawn {
		// RFC 2328 Section 14.1
		d.flushRef(ref)
	}
	return len(withdrawn)
}

// EndInjections drops the record of every injected LSA and refuses each later injection. The
// engine calls it when it stops for good, after its origination passes ended. It waits for an
// injection in progress, whose flood asks for the topology, so the caller MUST NOT hold a lock the
// topology function takes. It flushes nothing.
func (d *LSDB) EndInjections() {
	d.injectMu.Lock()
	defer d.injectMu.Unlock()
	d.injectClosed = true
	d.forgetInjected(func(lsaRef) bool { return true })
}

// flushRef MaxAge-flushes the LSA ref names, unless the operator holds it.
func (d *LSDB) flushRef(ref lsaRef) {
	if ref.iface != "" {
		d.flushSelfLinkOpaque(ref.iface, ref.key)
		return
	}
	d.flushSelfLSA(ref.area, ref.key)
}

// isInjected reports whether the operator holds the LSA ref names. The caller MUST NOT hold d.mu.
func (d *LSDB) isInjected(ref lsaRef) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.isInjectedLocked(ref)
}

// isInjectedLocked is isInjected for a caller that holds d.mu.
func (d *LSDB) isInjectedLocked(ref lsaRef) bool {
	_, held := d.injected[ref]
	return held
}

// forgetInjected drops each record that match names, and answers the ones it dropped. The caller
// MUST NOT hold d.mu.
func (d *LSDB) forgetInjected(match func(lsaRef) bool) []lsaRef {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.forgetInjectedLocked(match)
}

// forgetInjectedLocked is forgetInjected for a caller that holds d.mu.
func (d *LSDB) forgetInjectedLocked(match func(lsaRef) bool) []lsaRef {
	var dropped []lsaRef
	for ref := range d.injected {
		if !match(ref) {
			continue
		}
		delete(d.injected, ref)
		d.countInjectedLocked(ref, -1)
		dropped = append(dropped, ref)
	}
	return dropped
}

// countInjectedLocked tells the observer of a change to the record. The caller MUST hold d.mu.
func (d *LSDB) countInjectedLocked(ref lsaRef, delta float64) {
	if d.onInjected != nil {
		d.onInjected(ref.key, delta)
	}
}
