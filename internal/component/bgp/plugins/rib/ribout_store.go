// Design: docs/architecture/plugin/rib-storage-design.md -- compact Adj-RIB-Out storage
// Related: ribout_entry.go -- ribOutKey and ribOutEntry types reconstructed on demand
// Related: rib_structured.go -- hot-path structured sent route storage (storeSentEntries)
package rib

import (
	"encoding/binary"
	"net/netip"

	"github.com/ze-software/ze/internal/component/bgp/attrpool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	// ribOutReclaimPeakThreshold is the minimum peak entry count a CIDR or
	// opaque map must reach before emptying it nil-reclaims its backing table.
	ribOutReclaimPeakThreshold = 1024
)

const (
	ribOutFlagConfigStatic uint16 = 1 << iota
	ribOutFlagNextHopSelf
	ribOutFlagSelected
	ribOutFlagDirectOrigin
	ribOutFlagAddPath
	ribOutFlagSourceAddPath
	ribOutFlagLocalOrigin
	ribOutFlagInputASN4
	ribOutFlagHasExtra
)

type ribOutKeyKind uint8

const (
	ribOutKeyOpaque ribOutKeyKind = iota
	ribOutKeyCIDR4
	ribOutKeyCIDR6
)

// cidr4OutKey is a pointer-free map key for IPv4 CIDR Adj-RIB-Out routes.
// Layout: pathID(4) + addr(4) + prefixLen(1) + pad(3) = 12 bytes, 0 GC pointers.
type cidr4OutKey struct {
	pathID    uint32
	addr      [4]byte
	prefixLen uint8
}

// cidr6OutKey is a pointer-free map key for IPv6 CIDR Adj-RIB-Out routes.
// Layout: pathID(4) + addr(16) + prefixLen(1) + pad(3) = 24 bytes, 0 GC pointers.
type cidr6OutKey struct {
	pathID    uint32
	addr      [16]byte
	prefixLen uint8
}

// cidr4PrefixOnly identifies an IPv4 prefix without its ADD-PATH identifier
// for distinct-prefix counting.
type cidr4PrefixOnly struct {
	addr      [4]byte
	prefixLen uint8
}

// cidr6PrefixOnly identifies an IPv6 prefix without its ADD-PATH identifier
// for distinct-prefix counting.
type cidr6PrefixOnly struct {
	addr      [16]byte
	prefixLen uint8
}

// cidrOutEntry is a pointer-free value for IPv4 and IPv6 CIDR Adj-RIB-Out routes.
// Shared per-source/session fields live in the peer's refcounted provenance table
// (provID); rare fields (NativeNLRI, InputMeta) live in a lazy side-table when
// ribOutFlagHasExtra is set.
// Layout: 8 + 8 + 4 + 4 + 4 + 4 + 2 + 1 + 1 + 1 (+ 3 pad) = 40 bytes, 0 GC pointers.
type cidrOutEntry struct {
	msgID           uint64
	sourceMessageID uint64
	attrHandle      attrpool.Handle
	inputHandle     attrpool.Handle
	provID          uint32
	sourcePath      uint32
	flags           uint16
	staleLevel      uint8
	inputKind       ribOutInputKind
	inputRail       wireu.PrePolicyRail
}

// ribOutProvenance groups the per-source and per-session fields that repeat
// verbatim across thousands of CIDR routes advertised to a peer.
type ribOutProvenance struct {
	destinationSession uint64
	sourceOwner        uint64
	sourceConnectionID uint64
	sourcePolicyEpoch  uint64
	sourceID           uint32
	sourcePeer         string
	nextHop            string
	inputMPNextHop     string
}

// ribOutProvSlot is one refcounted entry in a peer's provenance table.
type ribOutProvSlot struct {
	prov ribOutProvenance
	refs uint32
}

// ribOutExtra holds rare fields that are empty/nil on standard CIDR routes.
type ribOutExtra struct {
	nativeNLRI string
	inputMeta  map[string]any
}

// ribOutProvCache amortizes provenance interning across all NLRIs in a single
// BGP UPDATE. Zero value is ready to use.
type ribOutProvCache struct {
	peer  *peerRibOut
	prov  ribOutProvenance
	id    uint32
	valid bool
}

// familyRibOut holds one destination peer's Adj-RIB-Out entries for one address
// family, partitioned into pointer-free CIDR maps and an opaque fallback map.
type familyRibOut struct {
	v4     map[cidr4OutKey]cidrOutEntry
	v6     map[cidr6OutKey]cidrOutEntry
	opaque map[ribOutKey]ribOutEntry
	extra4 map[cidr4OutKey]ribOutExtra
	extra6 map[cidr6OutKey]ribOutExtra
	peakV4 int
	peakV6 int
	peakOp int
}

// peerRibOut holds all Adj-RIB-Out families and the refcounted provenance table
// for one destination peer owner.
type peerRibOut struct {
	families  map[family.Family]*familyRibOut
	provs     []ribOutProvSlot
	provIndex map[ribOutProvenance]uint32
	freeProvs []uint32
}

// ribOutFamilyView is a read-only handle to one (destinationOwner, family) table.
// Zero value represents an empty family. NOT safe for concurrent use; callers
// MUST hold RIBManager.peerMu.
type ribOutFamilyView struct {
	peer   *peerRibOut
	family *familyRibOut
}

// ribOutStore stores Adj-RIB-Out entries for all destination peers in a compact
// pointer-free CIDR representation with an opaque fallback for non-CIDR families.
// Zero value is ready to use. NOT safe for concurrent use; callers MUST hold
// RIBManager.peerMu.
type ribOutStore struct {
	peers map[uint64]*peerRibOut
}

func (k cidr4OutKey) ribOutKey() ribOutKey {
	return ribOutKey{
		Prefix: netip.PrefixFrom(netip.AddrFrom4(k.addr), int(k.prefixLen)),
		PathID: k.pathID,
	}
}

func (k cidr6OutKey) ribOutKey() ribOutKey {
	return ribOutKey{
		Prefix: netip.PrefixFrom(netip.AddrFrom16(k.addr), int(k.prefixLen)),
		PathID: k.pathID,
	}
}

func releaseCIDRHandles(ce cidrOutEntry) {
	if ce.attrHandle.IsValid() {
		_ = pool.RibOut.Release(ce.attrHandle)
	}
	if ce.inputKind == ribOutInputDistinct {
		_ = pool.RibOut.Release(ce.inputHandle)
	}
}

func provenanceFromEntry(e *ribOutEntry) ribOutProvenance {
	return ribOutProvenance{
		destinationSession: e.DestinationSession,
		sourceOwner:        e.SourceOwner,
		sourceConnectionID: e.SourceConnectionID,
		sourcePolicyEpoch:  e.SourcePolicyEpoch,
		sourceID:           e.SourceID,
		sourcePeer:         e.SourcePeer,
		nextHop:            e.NextHop,
		inputMPNextHop:     e.InputMPNextHop,
	}
}

func flagsFromEntry(e *ribOutEntry, hasExtra bool) uint16 {
	var f uint16
	if e.ConfigStatic {
		f |= ribOutFlagConfigStatic
	}
	if e.NextHopSelf {
		f |= ribOutFlagNextHopSelf
	}
	if e.Selected {
		f |= ribOutFlagSelected
	}
	if e.DirectOrigin {
		f |= ribOutFlagDirectOrigin
	}
	if e.AddPath {
		f |= ribOutFlagAddPath
	}
	if e.SourceAddPath {
		f |= ribOutFlagSourceAddPath
	}
	if e.LocalOrigin {
		f |= ribOutFlagLocalOrigin
	}
	if e.InputASN4 {
		f |= ribOutFlagInputASN4
	}
	if hasExtra {
		f |= ribOutFlagHasExtra
	}
	return f
}

func entryHasExtra(e *ribOutEntry) bool {
	if e.NativeNLRI != "" {
		return true
	}
	return e.InputMeta != nil
}

// classifyRibOutKey partitions a ribOutKey into IPv4 CIDR, IPv6 CIDR, or opaque.
func classifyRibOutKey(key ribOutKey) (ribOutKeyKind, cidr4OutKey, cidr6OutKey) {
	if key.Native != "" {
		return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
	}
	if !key.Prefix.IsValid() {
		return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
	}
	addr := key.Prefix.Addr()
	if addr.Zone() != "" {
		return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
	}
	bits := key.Prefix.Bits()
	if bits < 0 {
		return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
	}
	if addr.Is4() {
		if bits > 32 {
			return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
		}
		return ribOutKeyCIDR4, cidr4OutKey{
			pathID:    key.PathID,
			addr:      addr.As4(),
			prefixLen: uint8(bits),
		}, cidr6OutKey{}
	}
	if addr.Is6() {
		if bits > 128 {
			return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
		}
		return ribOutKeyCIDR6, cidr4OutKey{}, cidr6OutKey{
			pathID:    key.PathID,
			addr:      addr.As16(),
			prefixLen: uint8(bits),
		}
	}
	return ribOutKeyOpaque, cidr4OutKey{}, cidr6OutKey{}
}

// wireToCIDR4OutKey decodes one IPv4 wire NLRI (with optional 4-byte ADD-PATH
// path identifier) directly into a masked cidr4OutKey without allocating.
func wireToCIDR4OutKey(raw []byte, addPath bool) (cidr4OutKey, bool) {
	var key cidr4OutKey
	if addPath {
		if len(raw) < 4 {
			return cidr4OutKey{}, false
		}
		key.pathID = binary.BigEndian.Uint32(raw)
		raw = raw[4:]
	}
	if len(raw) == 0 {
		return cidr4OutKey{}, false
	}
	prefixLen := raw[0]
	if prefixLen > 32 {
		return cidr4OutKey{}, false
	}
	byteCount := int(prefixLen+7) / 8
	if len(raw) < 1+byteCount {
		return cidr4OutKey{}, false
	}
	copy(key.addr[:], raw[1:1+byteCount])
	if rem := prefixLen % 8; rem != 0 {
		key.addr[byteCount-1] &= ^byte(0xff >> rem)
	}
	key.prefixLen = prefixLen
	return key, true
}

// wireToCIDR6OutKey decodes one IPv6 wire NLRI (with optional 4-byte ADD-PATH
// path identifier) directly into a masked cidr6OutKey without allocating.
func wireToCIDR6OutKey(raw []byte, addPath bool) (cidr6OutKey, bool) {
	var key cidr6OutKey
	if addPath {
		if len(raw) < 4 {
			return cidr6OutKey{}, false
		}
		key.pathID = binary.BigEndian.Uint32(raw)
		raw = raw[4:]
	}
	if len(raw) == 0 {
		return cidr6OutKey{}, false
	}
	prefixLen := raw[0]
	if prefixLen > 128 {
		return cidr6OutKey{}, false
	}
	byteCount := int(prefixLen+7) / 8
	if len(raw) < 1+byteCount {
		return cidr6OutKey{}, false
	}
	copy(key.addr[:], raw[1:1+byteCount])
	if rem := prefixLen % 8; rem != 0 {
		key.addr[byteCount-1] &= ^byte(0xff >> rem)
	}
	key.prefixLen = prefixLen
	return key, true
}

func (f *familyRibOut) len() int {
	return len(f.v4) + len(f.v6) + len(f.opaque)
}

func (f *familyRibOut) reclaimEmptyMaps() {
	if len(f.v4) == 0 && f.peakV4 >= ribOutReclaimPeakThreshold {
		f.v4 = nil
		f.peakV4 = 0
	}
	if len(f.v6) == 0 && f.peakV6 >= ribOutReclaimPeakThreshold {
		f.v6 = nil
		f.peakV6 = 0
	}
	if len(f.opaque) == 0 && f.peakOp >= ribOutReclaimPeakThreshold {
		f.opaque = nil
		f.peakOp = 0
	}
	if len(f.extra4) == 0 {
		f.extra4 = nil
	}
	if len(f.extra6) == 0 {
		f.extra6 = nil
	}
}

func (p *peerRibOut) provOf(id uint32) ribOutProvenance {
	if id == 0 {
		return ribOutProvenance{}
	}
	return p.provs[id-1].prov
}

func (p *peerRibOut) internProv(prov ribOutProvenance) uint32 {
	if prov == (ribOutProvenance{}) {
		return 0
	}
	if id, ok := p.provIndex[prov]; ok {
		p.provs[id-1].refs++
		return id
	}
	if p.provIndex == nil {
		p.provIndex = make(map[ribOutProvenance]uint32, 4)
	}
	var id uint32
	if n := len(p.freeProvs); n > 0 {
		id = p.freeProvs[n-1]
		p.freeProvs = p.freeProvs[:n-1]
		p.provs[id-1] = ribOutProvSlot{prov: prov, refs: 1}
	} else {
		p.provs = append(p.provs, ribOutProvSlot{prov: prov, refs: 1})
		id = uint32(len(p.provs))
	}
	p.provIndex[prov] = id
	return id
}

func (p *peerRibOut) internProvCached(prov ribOutProvenance, cache *ribOutProvCache) uint32 {
	if cache != nil && cache.valid && cache.peer == p && cache.prov == prov {
		if cache.id == 0 {
			return 0
		}
		slot := &p.provs[cache.id-1]
		if slot.refs > 0 && slot.prov == prov {
			slot.refs++
			return cache.id
		}
	}
	id := p.internProv(prov)
	if cache != nil {
		cache.peer = p
		cache.prov = prov
		cache.id = id
		cache.valid = true
	}
	return id
}

func (p *peerRibOut) releaseProv(id uint32) {
	if id == 0 {
		return
	}
	slot := &p.provs[id-1]
	if slot.refs > 1 {
		slot.refs--
		return
	}
	delete(p.provIndex, slot.prov)
	*slot = ribOutProvSlot{}
	p.freeProvs = append(p.freeProvs, id)
}

func (p *peerRibOut) replaceProv(oldID uint32, newProv ribOutProvenance, cache *ribOutProvCache) uint32 {
	if oldID == 0 {
		if newProv == (ribOutProvenance{}) {
			return 0
		}
		return p.internProvCached(newProv, cache)
	}
	if p.provs[oldID-1].prov == newProv {
		return oldID
	}
	newID := p.internProvCached(newProv, cache)
	p.releaseProv(oldID)
	return newID
}

func (p *peerRibOut) decodeCIDR(ce cidrOutEntry, extra ribOutExtra, hasExtra bool) ribOutEntry {
	prov := p.provOf(ce.provID)
	e := ribOutEntry{
		MsgID:              ce.msgID,
		DestinationSession: prov.destinationSession,
		AttrHandle:         ce.attrHandle,
		StaleLevel:         ce.staleLevel,
		ConfigStatic:       ce.flags&ribOutFlagConfigStatic != 0,
		NextHopSelf:        ce.flags&ribOutFlagNextHopSelf != 0,
		Selected:           ce.flags&ribOutFlagSelected != 0,
		DirectOrigin:       ce.flags&ribOutFlagDirectOrigin != 0,
		AddPath:            ce.flags&ribOutFlagAddPath != 0,
		NextHop:            prov.nextHop,
		SourcePeer:         prov.sourcePeer,
		SourceMessageID:    ce.sourceMessageID,
		SourcePolicyEpoch:  prov.sourcePolicyEpoch,
		SourceID:           prov.sourceID,
		SourceOwner:        prov.sourceOwner,
		SourceConnectionID: prov.sourceConnectionID,
		SourcePath:         ce.sourcePath,
		SourceAddPath:      ce.flags&ribOutFlagSourceAddPath != 0,
		LocalOrigin:        ce.flags&ribOutFlagLocalOrigin != 0,
		InputKind:          ce.inputKind,
		InputRail:          ce.inputRail,
		InputASN4:          ce.flags&ribOutFlagInputASN4 != 0,
		InputHandle:        ce.inputHandle,
		InputMPNextHop:     prov.inputMPNextHop,
	}
	if hasExtra {
		e.NativeNLRI = extra.nativeNLRI
		e.InputMeta = extra.inputMeta
	}
	return e
}

func (p *peerRibOut) encodeCIDR(entry *ribOutEntry, provID uint32, hasExtra bool) cidrOutEntry {
	return cidrOutEntry{
		msgID:           entry.MsgID,
		sourceMessageID: entry.SourceMessageID,
		attrHandle:      entry.AttrHandle,
		inputHandle:     entry.InputHandle,
		provID:          provID,
		sourcePath:      entry.SourcePath,
		flags:           flagsFromEntry(entry, hasExtra),
		staleLevel:      entry.StaleLevel,
		inputKind:       entry.InputKind,
		inputRail:       entry.InputRail,
	}
}

func (p *peerRibOut) familyForWrite(fam family.Family) *familyRibOut {
	if p.families == nil {
		p.families = make(map[family.Family]*familyRibOut, 2)
	}
	f := p.families[fam]
	if f == nil {
		f = &familyRibOut{}
		p.families[fam] = f
	}
	return f
}

func (p *peerRibOut) putCIDR4(f *familyRibOut, key cidr4OutKey, entry ribOutEntry, cache *ribOutProvCache) (ribOutEntry, bool) {
	if f.v4 == nil {
		f.v4 = make(map[cidr4OutKey]cidrOutEntry)
	}
	newProv := provenanceFromEntry(&entry)
	newHasExtra := entryHasExtra(&entry)
	oldCE, existed := f.v4[key]
	var oldEntry ribOutEntry
	var provID uint32
	if existed {
		oldHasExtra := oldCE.flags&ribOutFlagHasExtra != 0
		var oldExtra ribOutExtra
		if oldHasExtra {
			oldExtra = f.extra4[key]
		}
		oldEntry = p.decodeCIDR(oldCE, oldExtra, oldHasExtra)
		provID = p.replaceProv(oldCE.provID, newProv, cache)
		if !newHasExtra && oldHasExtra {
			delete(f.extra4, key)
			if len(f.extra4) == 0 {
				f.extra4 = nil
			}
		}
	} else {
		provID = p.internProvCached(newProv, cache)
	}
	if newHasExtra {
		if f.extra4 == nil {
			f.extra4 = make(map[cidr4OutKey]ribOutExtra, 1)
		}
		f.extra4[key] = ribOutExtra{nativeNLRI: entry.NativeNLRI, inputMeta: entry.InputMeta}
	}
	f.v4[key] = p.encodeCIDR(&entry, provID, newHasExtra)
	if len(f.v4) > f.peakV4 {
		f.peakV4 = len(f.v4)
	}
	return oldEntry, existed
}

func (p *peerRibOut) putCIDR6(f *familyRibOut, key cidr6OutKey, entry ribOutEntry, cache *ribOutProvCache) (ribOutEntry, bool) {
	if f.v6 == nil {
		f.v6 = make(map[cidr6OutKey]cidrOutEntry)
	}
	newProv := provenanceFromEntry(&entry)
	newHasExtra := entryHasExtra(&entry)
	oldCE, existed := f.v6[key]
	var oldEntry ribOutEntry
	var provID uint32
	if existed {
		oldHasExtra := oldCE.flags&ribOutFlagHasExtra != 0
		var oldExtra ribOutExtra
		if oldHasExtra {
			oldExtra = f.extra6[key]
		}
		oldEntry = p.decodeCIDR(oldCE, oldExtra, oldHasExtra)
		provID = p.replaceProv(oldCE.provID, newProv, cache)
		if !newHasExtra && oldHasExtra {
			delete(f.extra6, key)
			if len(f.extra6) == 0 {
				f.extra6 = nil
			}
		}
	} else {
		provID = p.internProvCached(newProv, cache)
	}
	if newHasExtra {
		if f.extra6 == nil {
			f.extra6 = make(map[cidr6OutKey]ribOutExtra, 1)
		}
		f.extra6[key] = ribOutExtra{nativeNLRI: entry.NativeNLRI, inputMeta: entry.InputMeta}
	}
	f.v6[key] = p.encodeCIDR(&entry, provID, newHasExtra)
	if len(f.v6) > f.peakV6 {
		f.peakV6 = len(f.v6)
	}
	return oldEntry, existed
}

func (p *peerRibOut) removeCIDR4(f *familyRibOut, key cidr4OutKey) (ribOutEntry, bool) {
	oldCE, existed := f.v4[key]
	if !existed {
		return ribOutEntry{}, false
	}
	oldHasExtra := oldCE.flags&ribOutFlagHasExtra != 0
	var oldExtra ribOutExtra
	if oldHasExtra {
		oldExtra = f.extra4[key]
		delete(f.extra4, key)
		if len(f.extra4) == 0 {
			f.extra4 = nil
		}
	}
	oldEntry := p.decodeCIDR(oldCE, oldExtra, oldHasExtra)
	delete(f.v4, key)
	p.releaseProv(oldCE.provID)
	if len(f.v4) == 0 && f.peakV4 >= ribOutReclaimPeakThreshold {
		f.v4 = nil
		f.peakV4 = 0
	}
	return oldEntry, true
}

func (p *peerRibOut) removeCIDR6(f *familyRibOut, key cidr6OutKey) (ribOutEntry, bool) {
	oldCE, existed := f.v6[key]
	if !existed {
		return ribOutEntry{}, false
	}
	oldHasExtra := oldCE.flags&ribOutFlagHasExtra != 0
	var oldExtra ribOutExtra
	if oldHasExtra {
		oldExtra = f.extra6[key]
		delete(f.extra6, key)
		if len(f.extra6) == 0 {
			f.extra6 = nil
		}
	}
	oldEntry := p.decodeCIDR(oldCE, oldExtra, oldHasExtra)
	delete(f.v6, key)
	p.releaseProv(oldCE.provID)
	if len(f.v6) == 0 && f.peakV6 >= ribOutReclaimPeakThreshold {
		f.v6 = nil
		f.peakV6 = 0
	}
	return oldEntry, true
}

func (p *peerRibOut) updateFamilyEntries(f *familyRibOut, fn func(key ribOutKey, entry *ribOutEntry) (updated, remove bool)) {
	for k, ce := range f.v4 {
		hasExtra := ce.flags&ribOutFlagHasExtra != 0
		var extra ribOutExtra
		if hasExtra {
			extra = f.extra4[k]
		}
		entry := p.decodeCIDR(ce, extra, hasExtra)
		updated, remove := fn(k.ribOutKey(), &entry)
		if remove {
			delete(f.v4, k)
			if hasExtra {
				delete(f.extra4, k)
			}
			p.releaseProv(ce.provID)
			continue
		}
		if updated {
			newProv := provenanceFromEntry(&entry)
			newHasExtra := entryHasExtra(&entry)
			provID := p.replaceProv(ce.provID, newProv, nil)
			if newHasExtra {
				if f.extra4 == nil {
					f.extra4 = make(map[cidr4OutKey]ribOutExtra, 1)
				}
				f.extra4[k] = ribOutExtra{nativeNLRI: entry.NativeNLRI, inputMeta: entry.InputMeta}
			} else if hasExtra {
				delete(f.extra4, k)
			}
			f.v4[k] = p.encodeCIDR(&entry, provID, newHasExtra)
		}
	}
	for k, ce := range f.v6 {
		hasExtra := ce.flags&ribOutFlagHasExtra != 0
		var extra ribOutExtra
		if hasExtra {
			extra = f.extra6[k]
		}
		entry := p.decodeCIDR(ce, extra, hasExtra)
		updated, remove := fn(k.ribOutKey(), &entry)
		if remove {
			delete(f.v6, k)
			if hasExtra {
				delete(f.extra6, k)
			}
			p.releaseProv(ce.provID)
			continue
		}
		if updated {
			newProv := provenanceFromEntry(&entry)
			newHasExtra := entryHasExtra(&entry)
			provID := p.replaceProv(ce.provID, newProv, nil)
			if newHasExtra {
				if f.extra6 == nil {
					f.extra6 = make(map[cidr6OutKey]ribOutExtra, 1)
				}
				f.extra6[k] = ribOutExtra{nativeNLRI: entry.NativeNLRI, inputMeta: entry.InputMeta}
			} else if hasExtra {
				delete(f.extra6, k)
			}
			f.v6[k] = p.encodeCIDR(&entry, provID, newHasExtra)
		}
	}
	for k := range f.opaque {
		entry := f.opaque[k]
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
}

// Empty reports whether the family view holds zero routes.
func (v ribOutFamilyView) Empty() bool {
	if v.family == nil {
		return true
	}
	return v.family.len() == 0
}

// Len returns the number of routes in the family view.
func (v ribOutFamilyView) Len() int {
	if v.family == nil {
		return 0
	}
	return v.family.len()
}

// Get retrieves the entry for key from the family view.
func (v ribOutFamilyView) Get(key ribOutKey) (ribOutEntry, bool) {
	if v.family == nil {
		return ribOutEntry{}, false
	}
	if v.peer == nil {
		return ribOutEntry{}, false
	}
	kind, k4, k6 := classifyRibOutKey(key)
	switch kind {
	case ribOutKeyCIDR4:
		ce, ok := v.family.v4[k4]
		if !ok {
			return ribOutEntry{}, false
		}
		hasExtra := ce.flags&ribOutFlagHasExtra != 0
		var extra ribOutExtra
		if hasExtra {
			extra = v.family.extra4[k4]
		}
		return v.peer.decodeCIDR(ce, extra, hasExtra), true
	case ribOutKeyCIDR6:
		ce, ok := v.family.v6[k6]
		if !ok {
			return ribOutEntry{}, false
		}
		hasExtra := ce.flags&ribOutFlagHasExtra != 0
		var extra ribOutExtra
		if hasExtra {
			extra = v.family.extra6[k6]
		}
		return v.peer.decodeCIDR(ce, extra, hasExtra), true
	case ribOutKeyOpaque:
		e, ok := v.family.opaque[key]
		return e, ok
	}
	// The kind set is closed: only classifyRibOutKey produces it.
	return ribOutEntry{}, false
}

// Range iterates every (key, entry) in the family view until fn returns false.
func (v ribOutFamilyView) Range(fn func(key ribOutKey, entry ribOutEntry) bool) {
	if v.family == nil {
		return
	}
	if v.peer == nil {
		return
	}
	for k, ce := range v.family.v4 {
		hasExtra := ce.flags&ribOutFlagHasExtra != 0
		var extra ribOutExtra
		if hasExtra {
			extra = v.family.extra4[k]
		}
		if !fn(k.ribOutKey(), v.peer.decodeCIDR(ce, extra, hasExtra)) {
			return
		}
	}
	for k, ce := range v.family.v6 {
		hasExtra := ce.flags&ribOutFlagHasExtra != 0
		var extra ribOutExtra
		if hasExtra {
			extra = v.family.extra6[k]
		}
		if !fn(k.ribOutKey(), v.peer.decodeCIDR(ce, extra, hasExtra)) {
			return
		}
	}
	for k := range v.family.opaque {
		if !fn(k, v.family.opaque[k]) {
			return
		}
	}
}

// DistinctPrefixCount returns the number of distinct destinations in the family
// view ignoring ADD-PATH path identifiers.
func (v ribOutFamilyView) DistinctPrefixCount() int {
	if v.family == nil {
		return 0
	}
	count := 0
	if len(v.family.v4) > 0 {
		seen4 := make(map[cidr4PrefixOnly]struct{}, len(v.family.v4))
		for k := range v.family.v4 {
			seen4[cidr4PrefixOnly{addr: k.addr, prefixLen: k.prefixLen}] = struct{}{}
		}
		count += len(seen4)
	}
	if len(v.family.v6) > 0 {
		seen6 := make(map[cidr6PrefixOnly]struct{}, len(v.family.v6))
		for k := range v.family.v6 {
			seen6[cidr6PrefixOnly{addr: k.addr, prefixLen: k.prefixLen}] = struct{}{}
		}
		count += len(seen6)
	}
	if len(v.family.opaque) > 0 {
		seenOp := make(map[ribOutKey]struct{}, len(v.family.opaque))
		for k := range v.family.opaque {
			k.PathID = 0
			seenOp[k] = struct{}{}
		}
		count += len(seenOp)
	}
	return count
}

func (s *ribOutStore) peerForWrite(owner uint64) *peerRibOut {
	if s.peers == nil {
		s.peers = make(map[uint64]*peerRibOut)
	}
	p := s.peers[owner]
	if p == nil {
		p = &peerRibOut{}
		s.peers[owner] = p
	}
	return p
}

func (s *ribOutStore) peerFamilyForWrite(owner uint64, fam family.Family) (*peerRibOut, *familyRibOut) {
	p := s.peerForWrite(owner)
	f := p.familyForWrite(fam)
	return p, f
}

func (s *ribOutStore) pruneFamily(owner uint64, p *peerRibOut, fam family.Family, f *familyRibOut) {
	if f.len() != 0 {
		return
	}
	delete(p.families, fam)
	if len(p.families) == 0 {
		delete(s.peers, owner)
	}
}

// PruneEmpty removes empty family and peer containers after a batch delete.
func (s *ribOutStore) PruneEmpty(owner uint64, fam family.Family) {
	p := s.peers[owner]
	if p == nil {
		return
	}
	f := p.families[fam]
	if f == nil {
		if len(p.families) == 0 {
			delete(s.peers, owner)
		}
		return
	}
	f.reclaimEmptyMaps()
	s.pruneFamily(owner, p, fam, f)
}

// FamilyView returns a read-only view for (owner, fam).
func (s *ribOutStore) FamilyView(owner uint64, fam family.Family) ribOutFamilyView {
	if p := s.peers[owner]; p != nil {
		return ribOutFamilyView{peer: p, family: p.families[fam]}
	}
	return ribOutFamilyView{}
}

// Get retrieves the entry for (owner, fam, key).
func (s *ribOutStore) Get(owner uint64, fam family.Family, key ribOutKey) (ribOutEntry, bool) {
	return s.FamilyView(owner, fam).Get(key)
}

// Set stores entry under (owner, fam, key) and returns the previous entry if
// one existed. Callers manage pool.RibOut refcounts explicitly.
func (s *ribOutStore) Set(owner uint64, fam family.Family, key ribOutKey, entry ribOutEntry) (ribOutEntry, bool) {
	p, f := s.peerFamilyForWrite(owner, fam)
	kind, k4, k6 := classifyRibOutKey(key)
	switch kind {
	case ribOutKeyCIDR4:
		return p.putCIDR4(f, k4, entry, nil)
	case ribOutKeyCIDR6:
		return p.putCIDR6(f, k6, entry, nil)
	case ribOutKeyOpaque:
		if f.opaque == nil {
			f.opaque = make(map[ribOutKey]ribOutEntry)
		}
		old, existed := f.opaque[key]
		f.opaque[key] = entry
		if len(f.opaque) > f.peakOp {
			f.peakOp = len(f.opaque)
		}
		return old, existed
	}
	// The kind set is closed: only classifyRibOutKey produces it.
	return ribOutEntry{}, false
}

// Delete removes (owner, fam, key) and prunes any emptied family or peer.
// Callers manage pool.RibOut refcounts explicitly.
func (s *ribOutStore) Delete(owner uint64, fam family.Family, key ribOutKey) (ribOutEntry, bool) {
	p := s.peers[owner]
	if p == nil {
		return ribOutEntry{}, false
	}
	f := p.families[fam]
	if f == nil {
		return ribOutEntry{}, false
	}
	old, existed := p.deleteKey(f, key)
	if !existed {
		return ribOutEntry{}, false
	}
	s.pruneFamily(owner, p, fam, f)
	return old, true
}

// DeleteKeepingContainer removes (owner, fam, key) without pruning the family
// or peer container. Used during a batch write (storeSentEntries) whose loop
// still writes into the same family container and calls PruneEmpty at the end.
func (s *ribOutStore) DeleteKeepingContainer(owner uint64, fam family.Family, key ribOutKey) (ribOutEntry, bool) {
	p := s.peers[owner]
	if p == nil {
		return ribOutEntry{}, false
	}
	f := p.families[fam]
	if f == nil {
		return ribOutEntry{}, false
	}
	return p.deleteKey(f, key)
}

func (p *peerRibOut) deleteKey(f *familyRibOut, key ribOutKey) (ribOutEntry, bool) {
	kind, k4, k6 := classifyRibOutKey(key)
	switch kind {
	case ribOutKeyCIDR4:
		return p.removeCIDR4(f, k4)
	case ribOutKeyCIDR6:
		return p.removeCIDR6(f, k6)
	case ribOutKeyOpaque:
		old, existed := f.opaque[key]
		if !existed {
			return ribOutEntry{}, false
		}
		delete(f.opaque, key)
		if len(f.opaque) == 0 && f.peakOp >= ribOutReclaimPeakThreshold {
			f.opaque = nil
			f.peakOp = 0
		}
		return old, true
	}
	// The kind set is closed: only classifyRibOutKey produces it.
	return ribOutEntry{}, false
}

// DeletePeer removes owner from the store without releasing pool references.
func (s *ribOutStore) DeletePeer(owner uint64) {
	delete(s.peers, owner)
}

// ReleaseAndDeletePeer releases every pool reference owned by owner and removes
// owner from the store.
func (s *ribOutStore) ReleaseAndDeletePeer(owner uint64) {
	p := s.peers[owner]
	if p == nil {
		return
	}
	for _, f := range p.families {
		for _, ce := range f.v4 {
			releaseCIDRHandles(ce)
		}
		for _, ce := range f.v6 {
			releaseCIDRHandles(ce)
		}
		for k := range f.opaque {
			e := f.opaque[k]
			e.release()
		}
	}
	delete(s.peers, owner)
}

// ReleaseAll releases every pool reference in the store and empties it.
func (s *ribOutStore) ReleaseAll() {
	for _, p := range s.peers {
		for _, f := range p.families {
			for _, ce := range f.v4 {
				releaseCIDRHandles(ce)
			}
			for _, ce := range f.v6 {
				releaseCIDRHandles(ce)
			}
			for k := range f.opaque {
				e := f.opaque[k]
				e.release()
			}
		}
	}
	s.peers = nil
}

// Clear drops all stored entries without releasing pool references.
func (s *ribOutStore) Clear() {
	s.peers = nil
}

// PeerCount returns the number of destination peer owners currently stored.
func (s *ribOutStore) PeerCount() int {
	return len(s.peers)
}

// HasPeer reports whether owner currently holds at least one stored route.
func (s *ribOutStore) HasPeer(owner uint64) bool {
	return s.peers[owner] != nil
}

// PeerFamilyCount returns the number of non-empty families stored for owner.
func (s *ribOutStore) PeerFamilyCount(owner uint64) int {
	if p := s.peers[owner]; p != nil {
		return len(p.families)
	}
	return 0
}

// HasFamily reports whether (owner, fam) holds at least one stored route.
func (s *ribOutStore) HasFamily(owner uint64, fam family.Family) bool {
	return s.FamilyLen(owner, fam) > 0
}

// FamilyLen returns the number of routes stored for (owner, fam).
func (s *ribOutStore) FamilyLen(owner uint64, fam family.Family) int {
	if p := s.peers[owner]; p != nil {
		if f := p.families[fam]; f != nil {
			return f.len()
		}
	}
	return 0
}

// PeerLen returns the total number of routes stored across all families for owner.
func (s *ribOutStore) PeerLen(owner uint64) int {
	total := 0
	if p := s.peers[owner]; p != nil {
		for _, f := range p.families {
			total += f.len()
		}
	}
	return total
}

// TotalLen returns the total number of routes stored across all peers and families.
func (s *ribOutStore) TotalLen() int {
	total := 0
	for _, p := range s.peers {
		for _, f := range p.families {
			total += f.len()
		}
	}
	return total
}

// RangePeers calls fn for each destination peer owner until fn returns false.
func (s *ribOutStore) RangePeers(fn func(owner uint64) bool) {
	for owner := range s.peers {
		if !fn(owner) {
			return
		}
	}
}

// RangePeerFamilies calls fn for each non-empty family of owner until fn returns false.
func (s *ribOutStore) RangePeerFamilies(owner uint64, fn func(fam family.Family, view ribOutFamilyView) bool) {
	p := s.peers[owner]
	if p == nil {
		return
	}
	for fam, f := range p.families {
		if !fn(fam, ribOutFamilyView{peer: p, family: f}) {
			return
		}
	}
}

// RangeFamily calls fn for each (key, entry) of (owner, fam) until fn returns false.
func (s *ribOutStore) RangeFamily(owner uint64, fam family.Family, fn func(key ribOutKey, entry ribOutEntry) bool) {
	s.FamilyView(owner, fam).Range(fn)
}

// RangePeer calls fn for each (fam, key, entry) of owner until fn returns false.
func (s *ribOutStore) RangePeer(owner uint64, fn func(fam family.Family, key ribOutKey, entry ribOutEntry) bool) {
	p := s.peers[owner]
	if p == nil {
		return
	}
	for fam, f := range p.families {
		stopped := false
		ribOutFamilyView{peer: p, family: f}.Range(func(key ribOutKey, entry ribOutEntry) bool {
			if !fn(fam, key, entry) {
				stopped = true
				return false
			}
			return true
		})
		if stopped {
			return
		}
	}
}

// RangeAll calls fn for every stored (owner, fam, key, entry) until fn returns false.
func (s *ribOutStore) RangeAll(fn func(owner uint64, fam family.Family, key ribOutKey, entry ribOutEntry) bool) {
	for owner, p := range s.peers {
		for fam, f := range p.families {
			stopped := false
			ribOutFamilyView{peer: p, family: f}.Range(func(key ribOutKey, entry ribOutEntry) bool {
				if !fn(owner, fam, key, entry) {
					stopped = true
					return false
				}
				return true
			})
			if stopped {
				return
			}
		}
	}
}

// UpdateFamily visits every entry of (owner, fam) and updates or removes it in
// place according to fn's return values. Empty families and peers are pruned.
func (s *ribOutStore) UpdateFamily(owner uint64, fam family.Family, fn func(key ribOutKey, entry *ribOutEntry) (updated, remove bool)) {
	p := s.peers[owner]
	if p == nil {
		return
	}
	f := p.families[fam]
	if f == nil {
		return
	}
	p.updateFamilyEntries(f, fn)
	s.pruneFamily(owner, p, fam, f)
}

// UpdateAll visits every entry matching filterFam (or every family when
// filterFam is zero) across all peers and updates or removes entries in place.
func (s *ribOutStore) UpdateAll(filterFam family.Family, fn func(owner uint64, fam family.Family, key ribOutKey, entry *ribOutEntry) (updated, remove bool)) {
	hasFilter := filterFam != (family.Family{})
	for owner, p := range s.peers {
		if hasFilter {
			f := p.families[filterFam]
			if f == nil {
				continue
			}
			p.updateFamilyEntries(f, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
				return fn(owner, filterFam, key, entry)
			})
			s.pruneFamily(owner, p, filterFam, f)
			continue
		}
		for fam, f := range p.families {
			p.updateFamilyEntries(f, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
				return fn(owner, fam, key, entry)
			})
			if f.len() == 0 {
				delete(p.families, fam)
			}
		}
		if len(p.families) == 0 {
			delete(s.peers, owner)
		}
	}
}

// UpdateAllMatchingFamilies visits every entry whose family satisfies matchFam
// (or all families when matchFam is nil) across all peers.
func (s *ribOutStore) UpdateAllMatchingFamilies(matchFam func(family.Family) bool, fn func(owner uint64, fam family.Family, key ribOutKey, entry *ribOutEntry) (updated, remove bool)) {
	for owner, p := range s.peers {
		for fam, f := range p.families {
			if matchFam != nil && !matchFam(fam) {
				continue
			}
			p.updateFamilyEntries(f, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
				return fn(owner, fam, key, entry)
			})
			if f.len() == 0 {
				delete(p.families, fam)
			}
		}
		if len(p.families) == 0 {
			delete(s.peers, owner)
		}
	}
}
