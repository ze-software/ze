// Design: docs/architecture/plugin/rib-storage-design.md -- compact route-server withdrawal inventory
// Related: server_inventory.go -- route-server inventory lifecycle and NLRI extraction
// Related: server_handlers.go -- peer-down departure command batching

package rs

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/family"
)

const (
	// rsWithdrawalReclaimPeakThreshold is the minimum peak entry count a CIDR
	// or opaque map must reach before emptying it nil-reclaims its backing table.
	rsWithdrawalReclaimPeakThreshold = 1024
)

const (
	rsFlagNoLLGR uint8 = 1 << iota
	rsFlagRetained
	rsFlagHasWire
)

type rsWithdrawalKeyKind uint8

const (
	rsKeyOpaque rsWithdrawalKeyKind = iota
	rsKeyCIDR4
	rsKeyCIDR6
)

// rsOwnerFamily partitions a peer's withdrawal inventory by (key.owner, key.fam).
type rsOwnerFamily struct {
	owner uint64
	fam   family.Family
}

// rsCIDR4Key is a pointer-free map key for IPv4 CIDR withdrawal entries.
// Layout: pathID(4) + addr(4) + prefixLen(1) + addPath(1) + pad(2) = 12 bytes, 0 GC pointers.
type rsCIDR4Key struct {
	pathID    uint32
	addr      [4]byte
	prefixLen uint8
	addPath   bool
}

// rsCIDR6Key is a pointer-free map key for IPv6 CIDR withdrawal entries.
// Layout: pathID(4) + addr(16) + prefixLen(1) + addPath(1) + pad(2) = 24 bytes, 0 GC pointers.
type rsCIDR6Key struct {
	pathID    uint32
	addr      [16]byte
	prefixLen uint8
	addPath   bool
}

// rsCompactEntry is a pointer-free value for IPv4 and IPv6 CIDR withdrawal entries.
// Shared per-session fields live in the peer's refcounted metadata table (metaID);
// rare native announcement hex strings live in a lazy side-table when rsFlagHasWire
// is set.
// Layout: msgID(8) + metaID(4) + flags(1) + pad(3) = 16 bytes, 0 GC pointers.
type rsCompactEntry struct {
	msgID  uint64
	metaID uint32
	flags  uint8
}

// rsWithdrawalMeta groups the per-session fields of withdrawalEntry that repeat
// verbatim across every route announced by a peer session.
type rsWithdrawalMeta struct {
	connectionID      uint64
	owner             uint64
	sourceReceipt     uint64
	generation        uint64
	sourcePolicyEpoch uint64
	addPath           bool
}

// rsMetaSlot is one refcounted entry in a peer's metadata table.
type rsMetaSlot struct {
	meta rsWithdrawalMeta
	refs uint32
}

// rsMetaCache amortizes metadata interning across all NLRIs in one UPDATE.
// Zero value is ready to use.
type rsMetaCache struct {
	peer  *peerWithdrawals
	meta  rsWithdrawalMeta
	id    uint32
	valid bool
}

// rsFamilyWithdrawals holds one peer's withdrawal entries for one (owner, family),
// partitioned into pointer-free CIDR maps and an opaque fallback map.
type rsFamilyWithdrawals struct {
	v4     map[rsCIDR4Key]rsCompactEntry
	v6     map[rsCIDR6Key]rsCompactEntry
	opaque map[withdrawalKey]withdrawalEntry
	wire4  map[rsCIDR4Key]string
	wire6  map[rsCIDR6Key]string
	peakV4 int
	peakV6 int
	peakOp int
}

// peerWithdrawals holds all withdrawal families and the refcounted metadata
// table for one source peer address or one detached departure set.
// NOT safe for concurrent use; callers MUST synchronize access externally.
type peerWithdrawals struct {
	families     map[rsOwnerFamily]*rsFamilyWithdrawals
	metas        []rsMetaSlot
	metaIndex    map[rsWithdrawalMeta]uint32
	freeMetas    []uint32
	zeroMetaRefs uint32
}

// withdrawalStore stores announced-route withdrawal inventory for all source
// peers in a compact pointer-free CIDR representation with an opaque fallback
// for non-CIDR keys. Zero value is ready to use. NOT safe for concurrent use;
// callers MUST hold routeServer.withdrawalMu.
type withdrawalStore struct {
	peers map[string]*peerWithdrawals
}

func (k rsCIDR4Key) withdrawalKey(of rsOwnerFamily) withdrawalKey {
	return withdrawalKey{
		owner:   of.owner,
		fam:     of.fam,
		prefix:  netip.PrefixFrom(netip.AddrFrom4(k.addr), int(k.prefixLen)),
		pathID:  k.pathID,
		addPath: k.addPath,
	}
}

func (k rsCIDR6Key) withdrawalKey(of rsOwnerFamily) withdrawalKey {
	return withdrawalKey{
		owner:   of.owner,
		fam:     of.fam,
		prefix:  netip.PrefixFrom(netip.AddrFrom16(k.addr), int(k.prefixLen)),
		pathID:  k.pathID,
		addPath: k.addPath,
	}
}

func rsMetaFromEntry(e *withdrawalEntry) rsWithdrawalMeta {
	return rsWithdrawalMeta{
		connectionID:      e.connectionID,
		owner:             e.owner,
		sourceReceipt:     e.sourceReceipt,
		generation:        e.generation,
		sourcePolicyEpoch: e.sourcePolicyEpoch,
		addPath:           e.addPath,
	}
}

func rsFlagsFromEntry(e *withdrawalEntry, hasWire bool) uint8 {
	var f uint8
	if e.noLLGR {
		f |= rsFlagNoLLGR
	}
	if e.retained {
		f |= rsFlagRetained
	}
	if hasWire {
		f |= rsFlagHasWire
	}
	return f
}

// classifyWithdrawalKey partitions a withdrawalKey into IPv4 CIDR, IPv6 CIDR,
// or opaque fallback so non-CIDR keys, wireForm keys, and zoned prefixes
// round-trip verbatim.
func classifyWithdrawalKey(key withdrawalKey) (rsWithdrawalKeyKind, rsCIDR4Key, rsCIDR6Key) {
	if key.nlriStr != "" {
		return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
	}
	if key.wireForm {
		return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
	}
	if !key.prefix.IsValid() {
		return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
	}
	addr := key.prefix.Addr()
	if addr.Zone() != "" {
		return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
	}
	bits := key.prefix.Bits()
	if bits < 0 {
		return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
	}
	if addr.Is4() {
		if bits > 32 {
			return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
		}
		return rsKeyCIDR4, rsCIDR4Key{
			pathID:    key.pathID,
			addr:      addr.As4(),
			prefixLen: uint8(bits),
			addPath:   key.addPath,
		}, rsCIDR6Key{}
	}
	if addr.Is6() {
		if bits > 128 {
			return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
		}
		return rsKeyCIDR6, rsCIDR4Key{}, rsCIDR6Key{
			pathID:    key.pathID,
			addr:      addr.As16(),
			prefixLen: uint8(bits),
			addPath:   key.addPath,
		}
	}
	return rsKeyOpaque, rsCIDR4Key{}, rsCIDR6Key{}
}

func (f *rsFamilyWithdrawals) len() int {
	return len(f.v4) + len(f.v6) + len(f.opaque)
}

func (f *rsFamilyWithdrawals) reclaimEmptyMaps() {
	if len(f.v4) == 0 && f.peakV4 >= rsWithdrawalReclaimPeakThreshold {
		f.v4 = nil
		f.peakV4 = 0
	}
	if len(f.v6) == 0 && f.peakV6 >= rsWithdrawalReclaimPeakThreshold {
		f.v6 = nil
		f.peakV6 = 0
	}
	if len(f.opaque) == 0 && f.peakOp >= rsWithdrawalReclaimPeakThreshold {
		f.opaque = nil
		f.peakOp = 0
	}
	if len(f.wire4) == 0 {
		f.wire4 = nil
	}
	if len(f.wire6) == 0 {
		f.wire6 = nil
	}
}

func (p *peerWithdrawals) metaOf(id uint32) rsWithdrawalMeta {
	if id == 0 {
		return rsWithdrawalMeta{}
	}
	return p.metas[id-1].meta
}

func (p *peerWithdrawals) internMeta(meta rsWithdrawalMeta) uint32 {
	if meta == (rsWithdrawalMeta{}) {
		p.zeroMetaRefs++
		return 0
	}
	if id, ok := p.metaIndex[meta]; ok {
		p.metas[id-1].refs++
		return id
	}
	if p.metaIndex == nil {
		p.metaIndex = make(map[rsWithdrawalMeta]uint32, 4)
	}
	var id uint32
	if n := len(p.freeMetas); n > 0 {
		id = p.freeMetas[n-1]
		p.freeMetas = p.freeMetas[:n-1]
		p.metas[id-1] = rsMetaSlot{meta: meta, refs: 1}
	} else {
		p.metas = append(p.metas, rsMetaSlot{meta: meta, refs: 1})
		id = uint32(len(p.metas))
	}
	p.metaIndex[meta] = id
	return id
}

func (p *peerWithdrawals) internMetaCached(meta rsWithdrawalMeta, cache *rsMetaCache) uint32 {
	if cache != nil && cache.valid && cache.peer == p && cache.meta == meta {
		if cache.id == 0 {
			p.zeroMetaRefs++
			return 0
		}
		slot := &p.metas[cache.id-1]
		if slot.refs > 0 && slot.meta == meta {
			slot.refs++
			return cache.id
		}
	}
	id := p.internMeta(meta)
	if cache != nil {
		cache.peer = p
		cache.meta = meta
		cache.id = id
		cache.valid = true
	}
	return id
}

func (p *peerWithdrawals) releaseMeta(id uint32) {
	if id == 0 {
		if p.zeroMetaRefs > 0 {
			p.zeroMetaRefs--
		}
		return
	}
	slot := &p.metas[id-1]
	if slot.refs > 1 {
		slot.refs--
		return
	}
	delete(p.metaIndex, slot.meta)
	*slot = rsMetaSlot{}
	p.freeMetas = append(p.freeMetas, id)
}

func (p *peerWithdrawals) replaceMeta(oldID uint32, newMeta rsWithdrawalMeta, cache *rsMetaCache) uint32 {
	if oldID == 0 {
		if newMeta == (rsWithdrawalMeta{}) {
			return 0
		}
		newID := p.internMetaCached(newMeta, cache)
		p.releaseMeta(0)
		return newID
	}
	if p.metas[oldID-1].meta == newMeta {
		return oldID
	}
	newID := p.internMetaCached(newMeta, cache)
	p.releaseMeta(oldID)
	return newID
}

func (p *peerWithdrawals) decodeCIDR(ce rsCompactEntry, wire string) withdrawalEntry {
	meta := p.metaOf(ce.metaID)
	return withdrawalEntry{
		msgID:             ce.msgID,
		noLLGR:            ce.flags&rsFlagNoLLGR != 0,
		retained:          ce.flags&rsFlagRetained != 0,
		connectionID:      meta.connectionID,
		owner:             meta.owner,
		sourceReceipt:     meta.sourceReceipt,
		wire:              wire,
		addPath:           meta.addPath,
		generation:        meta.generation,
		sourcePolicyEpoch: meta.sourcePolicyEpoch,
	}
}

func (p *peerWithdrawals) familyForWrite(of rsOwnerFamily) *rsFamilyWithdrawals {
	if p.families == nil {
		p.families = make(map[rsOwnerFamily]*rsFamilyWithdrawals, 2)
	}
	f := p.families[of]
	if f == nil {
		f = &rsFamilyWithdrawals{}
		p.families[of] = f
	}
	return f
}

func (p *peerWithdrawals) putCIDR4(of rsOwnerFamily, key rsCIDR4Key, entry withdrawalEntry, cache *rsMetaCache) (withdrawalEntry, bool) {
	f := p.familyForWrite(of)
	if f.v4 == nil {
		f.v4 = make(map[rsCIDR4Key]rsCompactEntry)
	}
	newMeta := rsMetaFromEntry(&entry)
	newHasWire := entry.wire != ""
	oldCE, existed := f.v4[key]
	var oldEntry withdrawalEntry
	var metaID uint32
	if existed {
		oldHasWire := oldCE.flags&rsFlagHasWire != 0
		var oldWire string
		if oldHasWire {
			oldWire = f.wire4[key]
		}
		oldEntry = p.decodeCIDR(oldCE, oldWire)
		metaID = p.replaceMeta(oldCE.metaID, newMeta, cache)
		if !newHasWire && oldHasWire {
			delete(f.wire4, key)
			if len(f.wire4) == 0 {
				f.wire4 = nil
			}
		}
	} else {
		metaID = p.internMetaCached(newMeta, cache)
	}
	if newHasWire {
		if f.wire4 == nil {
			f.wire4 = make(map[rsCIDR4Key]string, 1)
		}
		f.wire4[key] = entry.wire
	}
	f.v4[key] = rsCompactEntry{
		msgID:  entry.msgID,
		metaID: metaID,
		flags:  rsFlagsFromEntry(&entry, newHasWire),
	}
	if len(f.v4) > f.peakV4 {
		f.peakV4 = len(f.v4)
	}
	return oldEntry, existed
}

func (p *peerWithdrawals) putCIDR6(of rsOwnerFamily, key rsCIDR6Key, entry withdrawalEntry, cache *rsMetaCache) (withdrawalEntry, bool) {
	f := p.familyForWrite(of)
	if f.v6 == nil {
		f.v6 = make(map[rsCIDR6Key]rsCompactEntry)
	}
	newMeta := rsMetaFromEntry(&entry)
	newHasWire := entry.wire != ""
	oldCE, existed := f.v6[key]
	var oldEntry withdrawalEntry
	var metaID uint32
	if existed {
		oldHasWire := oldCE.flags&rsFlagHasWire != 0
		var oldWire string
		if oldHasWire {
			oldWire = f.wire6[key]
		}
		oldEntry = p.decodeCIDR(oldCE, oldWire)
		metaID = p.replaceMeta(oldCE.metaID, newMeta, cache)
		if !newHasWire && oldHasWire {
			delete(f.wire6, key)
			if len(f.wire6) == 0 {
				f.wire6 = nil
			}
		}
	} else {
		metaID = p.internMetaCached(newMeta, cache)
	}
	if newHasWire {
		if f.wire6 == nil {
			f.wire6 = make(map[rsCIDR6Key]string, 1)
		}
		f.wire6[key] = entry.wire
	}
	f.v6[key] = rsCompactEntry{
		msgID:  entry.msgID,
		metaID: metaID,
		flags:  rsFlagsFromEntry(&entry, newHasWire),
	}
	if len(f.v6) > f.peakV6 {
		f.peakV6 = len(f.v6)
	}
	return oldEntry, existed
}

func (p *peerWithdrawals) putOpaque(of rsOwnerFamily, key withdrawalKey, entry withdrawalEntry) (withdrawalEntry, bool) {
	f := p.familyForWrite(of)
	if f.opaque == nil {
		f.opaque = make(map[withdrawalKey]withdrawalEntry)
	}
	old, existed := f.opaque[key]
	f.opaque[key] = entry
	if len(f.opaque) > f.peakOp {
		f.peakOp = len(f.opaque)
	}
	return old, existed
}

func (p *peerWithdrawals) removeCIDR4(f *rsFamilyWithdrawals, key rsCIDR4Key) (withdrawalEntry, bool) {
	oldCE, existed := f.v4[key]
	if !existed {
		return withdrawalEntry{}, false
	}
	var oldWire string
	if oldCE.flags&rsFlagHasWire != 0 {
		oldWire = f.wire4[key]
		delete(f.wire4, key)
		if len(f.wire4) == 0 {
			f.wire4 = nil
		}
	}
	oldEntry := p.decodeCIDR(oldCE, oldWire)
	delete(f.v4, key)
	p.releaseMeta(oldCE.metaID)
	if len(f.v4) == 0 && f.peakV4 >= rsWithdrawalReclaimPeakThreshold {
		f.v4 = nil
		f.peakV4 = 0
	}
	return oldEntry, true
}

func (p *peerWithdrawals) removeCIDR6(f *rsFamilyWithdrawals, key rsCIDR6Key) (withdrawalEntry, bool) {
	oldCE, existed := f.v6[key]
	if !existed {
		return withdrawalEntry{}, false
	}
	var oldWire string
	if oldCE.flags&rsFlagHasWire != 0 {
		oldWire = f.wire6[key]
		delete(f.wire6, key)
		if len(f.wire6) == 0 {
			f.wire6 = nil
		}
	}
	oldEntry := p.decodeCIDR(oldCE, oldWire)
	delete(f.v6, key)
	p.releaseMeta(oldCE.metaID)
	if len(f.v6) == 0 && f.peakV6 >= rsWithdrawalReclaimPeakThreshold {
		f.v6 = nil
		f.peakV6 = 0
	}
	return oldEntry, true
}

// Len returns the total number of withdrawal entries stored in p.
func (p *peerWithdrawals) Len() int {
	if p == nil {
		return 0
	}
	total := 0
	for _, f := range p.families {
		total += f.len()
	}
	return total
}

// Empty reports whether p holds zero withdrawal entries.
func (p *peerWithdrawals) Empty() bool {
	return p.Len() == 0
}

// Get retrieves the entry for key from p.
func (p *peerWithdrawals) Get(key withdrawalKey) (withdrawalEntry, bool) {
	if p == nil {
		return withdrawalEntry{}, false
	}
	of := rsOwnerFamily{owner: key.owner, fam: key.fam}
	f := p.families[of]
	if f == nil {
		return withdrawalEntry{}, false
	}
	kind, k4, k6 := classifyWithdrawalKey(key)
	switch kind {
	case rsKeyCIDR4:
		ce, ok := f.v4[k4]
		if !ok {
			return withdrawalEntry{}, false
		}
		var wire string
		if ce.flags&rsFlagHasWire != 0 {
			wire = f.wire4[k4]
		}
		return p.decodeCIDR(ce, wire), true
	case rsKeyCIDR6:
		ce, ok := f.v6[k6]
		if !ok {
			return withdrawalEntry{}, false
		}
		var wire string
		if ce.flags&rsFlagHasWire != 0 {
			wire = f.wire6[k6]
		}
		return p.decodeCIDR(ce, wire), true
	case rsKeyOpaque:
		e, ok := f.opaque[key]
		return e, ok
	}
	// The kind set is closed: only classifyWithdrawalKey produces it.
	return withdrawalEntry{}, false
}

// Set stores entry under key in p and returns any previous entry.
func (p *peerWithdrawals) Set(key withdrawalKey, entry withdrawalEntry) (withdrawalEntry, bool) {
	return p.SetCached(key, entry, nil)
}

// SetCached stores entry under key in p using cache to amortize metadata
// interning across repeated writes in one UPDATE.
func (p *peerWithdrawals) SetCached(key withdrawalKey, entry withdrawalEntry, cache *rsMetaCache) (withdrawalEntry, bool) {
	of := rsOwnerFamily{owner: key.owner, fam: key.fam}
	kind, k4, k6 := classifyWithdrawalKey(key)
	switch kind {
	case rsKeyCIDR4:
		return p.putCIDR4(of, k4, entry, cache)
	case rsKeyCIDR6:
		return p.putCIDR6(of, k6, entry, cache)
	case rsKeyOpaque:
		return p.putOpaque(of, key, entry)
	}
	// The kind set is closed: only classifyWithdrawalKey produces it.
	return withdrawalEntry{}, false
}

// Delete removes key from p and prunes any emptied family bucket.
func (p *peerWithdrawals) Delete(key withdrawalKey) (withdrawalEntry, bool) {
	if p == nil {
		return withdrawalEntry{}, false
	}
	of := rsOwnerFamily{owner: key.owner, fam: key.fam}
	f := p.families[of]
	if f == nil {
		return withdrawalEntry{}, false
	}
	var old withdrawalEntry
	var existed bool
	kind, k4, k6 := classifyWithdrawalKey(key)
	switch kind {
	case rsKeyCIDR4:
		old, existed = p.removeCIDR4(f, k4)
	case rsKeyCIDR6:
		old, existed = p.removeCIDR6(f, k6)
	case rsKeyOpaque:
		old, existed = f.opaque[key]
		if existed {
			delete(f.opaque, key)
			if len(f.opaque) == 0 && f.peakOp >= rsWithdrawalReclaimPeakThreshold {
				f.opaque = nil
				f.peakOp = 0
			}
		}
	}
	if !existed {
		return withdrawalEntry{}, false
	}
	if f.len() == 0 {
		delete(p.families, of)
	}
	return old, true
}

// Range calls fn for every stored (key, entry) in p until fn returns false.
func (p *peerWithdrawals) Range(fn func(key withdrawalKey, entry withdrawalEntry) bool) {
	if p == nil {
		return
	}
	for of, f := range p.families {
		for k4, ce := range f.v4 {
			var wire string
			if ce.flags&rsFlagHasWire != 0 {
				wire = f.wire4[k4]
			}
			if !fn(k4.withdrawalKey(of), p.decodeCIDR(ce, wire)) {
				return
			}
		}
		for k6, ce := range f.v6 {
			var wire string
			if ce.flags&rsFlagHasWire != 0 {
				wire = f.wire6[k6]
			}
			if !fn(k6.withdrawalKey(of), p.decodeCIDR(ce, wire)) {
				return
			}
		}
		for k, e := range f.opaque {
			if !fn(k, e) {
				return
			}
		}
	}
}

// Update visits every entry in p and updates or removes it in place according
// to fn's return values. Emptied maps and families are reclaimed and pruned.
func (p *peerWithdrawals) Update(fn func(key withdrawalKey, entry *withdrawalEntry) (updated, remove bool)) {
	if p == nil {
		return
	}
	for of, f := range p.families {
		for k4, ce := range f.v4 {
			hasWire := ce.flags&rsFlagHasWire != 0
			var wire string
			if hasWire {
				wire = f.wire4[k4]
			}
			entry := p.decodeCIDR(ce, wire)
			updated, remove := fn(k4.withdrawalKey(of), &entry)
			if remove {
				delete(f.v4, k4)
				if hasWire {
					delete(f.wire4, k4)
				}
				p.releaseMeta(ce.metaID)
				continue
			}
			if updated {
				newHasWire := entry.wire != ""
				metaID := p.replaceMeta(ce.metaID, rsMetaFromEntry(&entry), nil)
				if newHasWire {
					if f.wire4 == nil {
						f.wire4 = make(map[rsCIDR4Key]string, 1)
					}
					f.wire4[k4] = entry.wire
				} else if hasWire {
					delete(f.wire4, k4)
				}
				f.v4[k4] = rsCompactEntry{
					msgID:  entry.msgID,
					metaID: metaID,
					flags:  rsFlagsFromEntry(&entry, newHasWire),
				}
			}
		}
		for k6, ce := range f.v6 {
			hasWire := ce.flags&rsFlagHasWire != 0
			var wire string
			if hasWire {
				wire = f.wire6[k6]
			}
			entry := p.decodeCIDR(ce, wire)
			updated, remove := fn(k6.withdrawalKey(of), &entry)
			if remove {
				delete(f.v6, k6)
				if hasWire {
					delete(f.wire6, k6)
				}
				p.releaseMeta(ce.metaID)
				continue
			}
			if updated {
				newHasWire := entry.wire != ""
				metaID := p.replaceMeta(ce.metaID, rsMetaFromEntry(&entry), nil)
				if newHasWire {
					if f.wire6 == nil {
						f.wire6 = make(map[rsCIDR6Key]string, 1)
					}
					f.wire6[k6] = entry.wire
				} else if hasWire {
					delete(f.wire6, k6)
				}
				f.v6[k6] = rsCompactEntry{
					msgID:  entry.msgID,
					metaID: metaID,
					flags:  rsFlagsFromEntry(&entry, newHasWire),
				}
			}
		}
		for k, entry := range f.opaque {
			updated, remove := fn(k, &entry)
			if remove {
				delete(f.opaque, k)
				continue
			}
			if updated {
				f.opaque[k] = entry
			}
		}
		f.reclaimEmptyMaps()
		if f.len() == 0 {
			delete(p.families, of)
		}
	}
}

// HasOwnerConnection reports whether p holds at least one entry belonging to
// (owner, connectionID). CIDR entries are checked in O(len(metas)) without
// scanning individual prefixes.
func (p *peerWithdrawals) HasOwnerConnection(owner, connectionID uint64) bool {
	if p == nil {
		return false
	}
	if owner == 0 && connectionID == 0 && p.zeroMetaRefs > 0 {
		return true
	}
	for i := range p.metas {
		slot := &p.metas[i]
		if slot.refs == 0 {
			continue
		}
		if slot.meta.owner != owner {
			continue
		}
		if slot.meta.connectionID == connectionID {
			return true
		}
	}
	for _, f := range p.families {
		for _, entry := range f.opaque {
			if entry.owner != owner {
				continue
			}
			if entry.connectionID == connectionID {
				return true
			}
		}
	}
	return false
}

// stampGeneration sets generation on every entry in p. When all CIDR entries
// use non-zero interned metadata without post-stamp collisions, the CIDR update
// runs in O(len(metaIndex)) without touching individual route entries.
func (p *peerWithdrawals) stampGeneration(generation uint64) {
	if p == nil {
		return
	}
	for _, f := range p.families {
		for k, entry := range f.opaque {
			entry.generation = generation
			f.opaque[k] = entry
		}
	}
	if len(p.metaIndex) == 0 && p.zeroMetaRefs == 0 {
		return
	}
	if p.zeroMetaRefs == 0 && len(p.metaIndex) == 1 {
		for oldMeta, id := range p.metaIndex {
			newMeta := oldMeta
			newMeta.generation = generation
			if newMeta != (rsWithdrawalMeta{}) {
				if newMeta != oldMeta {
					delete(p.metaIndex, oldMeta)
					p.metas[id-1].meta = newMeta
					p.metaIndex[newMeta] = id
				}
				return
			}
		}
	}
	if p.zeroMetaRefs == 0 && len(p.metaIndex) > 1 {
		rebuilt := make(map[rsWithdrawalMeta]uint32, len(p.metaIndex))
		canUpdateInPlace := true
		for oldMeta, id := range p.metaIndex {
			newMeta := oldMeta
			newMeta.generation = generation
			if newMeta == (rsWithdrawalMeta{}) {
				canUpdateInPlace = false
				break
			}
			if _, dup := rebuilt[newMeta]; dup {
				canUpdateInPlace = false
				break
			}
			rebuilt[newMeta] = id
		}
		if canUpdateInPlace {
			for newMeta, id := range rebuilt {
				p.metas[id-1].meta = newMeta
			}
			p.metaIndex = rebuilt
			return
		}
	}
	// General fallback: rebuild the metadata table when zero-meta entries exist
	// or distinct slots collapse to one key after stamping generation.
	oldMetas := p.metas
	p.metas = nil
	p.metaIndex = nil
	p.freeMetas = nil
	p.zeroMetaRefs = 0
	var cache rsMetaCache
	for _, f := range p.families {
		for k4, ce := range f.v4 {
			var meta rsWithdrawalMeta
			if ce.metaID != 0 {
				meta = oldMetas[ce.metaID-1].meta
			}
			meta.generation = generation
			ce.metaID = p.internMetaCached(meta, &cache)
			f.v4[k4] = ce
		}
		for k6, ce := range f.v6 {
			var meta rsWithdrawalMeta
			if ce.metaID != 0 {
				meta = oldMetas[ce.metaID-1].meta
			}
			meta.generation = generation
			ce.metaID = p.internMetaCached(meta, &cache)
			f.v6[k6] = ce
		}
	}
}

// ToMap materializes all entries in p into a fresh map. Intended for diagnostics
// and test assertions, never for hot paths.
func (p *peerWithdrawals) ToMap() map[withdrawalKey]withdrawalEntry {
	n := p.Len()
	if n == 0 {
		return nil
	}
	out := make(map[withdrawalKey]withdrawalEntry, n)
	p.Range(func(key withdrawalKey, entry withdrawalEntry) bool {
		out[key] = entry
		return true
	})
	return out
}

// peerWithdrawalsFromMap constructs a peerWithdrawals populated from entries.
func peerWithdrawalsFromMap(entries map[withdrawalKey]withdrawalEntry) *peerWithdrawals {
	if len(entries) == 0 {
		return nil
	}
	p := &peerWithdrawals{}
	var cache rsMetaCache
	for k, e := range entries {
		p.SetCached(k, e, &cache)
	}
	return p
}

// mergePeerWithdrawals combines dst and src, letting src win on key collisions
// while avoiding copies when one side is empty or smaller.
func mergePeerWithdrawals(dst, src *peerWithdrawals) *peerWithdrawals {
	dstLen := dst.Len()
	if dstLen == 0 {
		return src
	}
	srcLen := src.Len()
	if srcLen == 0 {
		return dst
	}
	var cache rsMetaCache
	if srcLen > dstLen {
		for of, df := range dst.families {
			sf := src.families[of]
			for k4, ce := range df.v4 {
				if sf != nil {
					if _, exists := sf.v4[k4]; exists {
						continue
					}
				}
				var wire string
				if ce.flags&rsFlagHasWire != 0 {
					wire = df.wire4[k4]
				}
				src.putCIDR4(of, k4, dst.decodeCIDR(ce, wire), &cache)
				sf = src.families[of]
			}
			for k6, ce := range df.v6 {
				if sf != nil {
					if _, exists := sf.v6[k6]; exists {
						continue
					}
				}
				var wire string
				if ce.flags&rsFlagHasWire != 0 {
					wire = df.wire6[k6]
				}
				src.putCIDR6(of, k6, dst.decodeCIDR(ce, wire), &cache)
				sf = src.families[of]
			}
			for k, e := range df.opaque {
				if sf != nil {
					if _, exists := sf.opaque[k]; exists {
						continue
					}
				}
				src.putOpaque(of, k, e)
				sf = src.families[of]
			}
		}
		return src
	}
	for of, sf := range src.families {
		for k4, ce := range sf.v4 {
			var wire string
			if ce.flags&rsFlagHasWire != 0 {
				wire = sf.wire4[k4]
			}
			dst.putCIDR4(of, k4, src.decodeCIDR(ce, wire), &cache)
		}
		for k6, ce := range sf.v6 {
			var wire string
			if ce.flags&rsFlagHasWire != 0 {
				wire = sf.wire6[k6]
			}
			dst.putCIDR6(of, k6, src.decodeCIDR(ce, wire), &cache)
		}
		for k, e := range sf.opaque {
			dst.putOpaque(of, k, e)
		}
	}
	return dst
}

func (s *withdrawalStore) peerForWrite(source string) *peerWithdrawals {
	if s.peers == nil {
		s.peers = make(map[string]*peerWithdrawals)
	}
	p := s.peers[source]
	if p == nil {
		p = &peerWithdrawals{}
		s.peers[source] = p
	}
	return p
}

// Peer returns the peerWithdrawals bucket for source, or nil when absent.
func (s *withdrawalStore) Peer(source string) *peerWithdrawals {
	return s.peers[source]
}

// HasPeer reports whether source currently holds at least one withdrawal entry.
func (s *withdrawalStore) HasPeer(source string) bool {
	p := s.peers[source]
	if p == nil {
		return false
	}
	return p.Len() > 0
}

// PeerCount returns the number of source peer addresses currently tracked.
func (s *withdrawalStore) PeerCount() int {
	return len(s.peers)
}

// PeerLen returns the total number of withdrawal entries stored for source.
func (s *withdrawalStore) PeerLen(source string) int {
	return s.peers[source].Len()
}

// TotalLen returns the total number of withdrawal entries across all peers.
func (s *withdrawalStore) TotalLen() int {
	total := 0
	for _, p := range s.peers {
		total += p.Len()
	}
	return total
}

// Get retrieves the entry for (source, key).
func (s *withdrawalStore) Get(source string, key withdrawalKey) (withdrawalEntry, bool) {
	return s.peers[source].Get(key)
}

// Set stores entry under (source, key) and returns any previous entry.
func (s *withdrawalStore) Set(source string, key withdrawalKey, entry withdrawalEntry) (withdrawalEntry, bool) {
	return s.SetCached(source, key, entry, nil)
}

// SetCached stores entry under (source, key) using cache to amortize metadata
// interning across repeated writes in one UPDATE.
func (s *withdrawalStore) SetCached(source string, key withdrawalKey, entry withdrawalEntry, cache *rsMetaCache) (withdrawalEntry, bool) {
	return s.peerForWrite(source).SetCached(key, entry, cache)
}

// SetPeerMap replaces source's bucket with the contents of entries. An empty
// map removes source from the store.
func (s *withdrawalStore) SetPeerMap(source string, entries map[withdrawalKey]withdrawalEntry) {
	if len(entries) == 0 {
		delete(s.peers, source)
		return
	}
	if s.peers == nil {
		s.peers = make(map[string]*peerWithdrawals)
	}
	s.peers[source] = peerWithdrawalsFromMap(entries)
}

// Delete removes (source, key) and prunes source if its bucket becomes empty.
func (s *withdrawalStore) Delete(source string, key withdrawalKey) (withdrawalEntry, bool) {
	p := s.peers[source]
	if p == nil {
		return withdrawalEntry{}, false
	}
	old, existed := p.Delete(key)
	if !existed {
		return withdrawalEntry{}, false
	}
	if len(p.families) == 0 {
		delete(s.peers, source)
	}
	return old, true
}

// DeletePeer removes source and all of its withdrawal entries from the store.
func (s *withdrawalStore) DeletePeer(source string) {
	delete(s.peers, source)
}

// DetachPeer removes and returns source's entire peerWithdrawals bucket in O(1)
// without copying any route entries.
func (s *withdrawalStore) DetachPeer(source string) *peerWithdrawals {
	p := s.peers[source]
	delete(s.peers, source)
	return p
}

// RangePeer calls fn for every stored (key, entry) of source until fn returns false.
func (s *withdrawalStore) RangePeer(source string, fn func(key withdrawalKey, entry withdrawalEntry) bool) {
	s.peers[source].Range(fn)
}

// UpdatePeer visits every entry of source, updating or removing entries in place
// according to fn's return values, and prunes source when empty.
func (s *withdrawalStore) UpdatePeer(source string, fn func(key withdrawalKey, entry *withdrawalEntry) (updated, remove bool)) {
	p := s.peers[source]
	if p == nil {
		return
	}
	p.Update(fn)
	if len(p.families) == 0 {
		delete(s.peers, source)
	}
}

// Clear drops all stored withdrawal entries across all peers.
func (s *withdrawalStore) Clear() {
	s.peers = nil
}
