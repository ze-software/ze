// Design: docs/architecture/ospf/ospf-af-unify.md -- OSPFv3 link-local-scope LSDB (Link-LSA store)
// RFC: standards/rfc/short/rfc5340.md (sec 4.4.3.8 Link-LSA, link-local flooding scope)

package lsdb

import (
	"bytes"
	"net/netip"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const linkLSALinkLocalRawOff = types.LSAHeaderLen + 4

// LinkLSARef identifies a self-originated OSPFv3 Link-LSA by local interface and key.
type LinkLSARef struct {
	Interface string
	Key       types.LSAKey
}

func (d *LSDB) linkForLocked(iface string) *areaDB {
	store := d.links[iface]
	if store == nil {
		store = newAreaDB()
		d.links[iface] = store
	}
	return store
}

func (d *LSDB) linkForReadLocked(iface string) *areaDB { return d.links[iface] }

func (d *LSDB) installLink(iface string, area types.AreaID, lsa packet.LSA, self, enforceMinArrival bool) (installResult, bool) {
	raw, h, ok := normaliseLSA(lsa)
	if !ok || !h.Type.LinkLocal() || iface == "" {
		return installResult{Freshness: Older}, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.installLinkLocked(iface, area, raw, h, self, enforceMinArrival)
}

func (d *LSDB) installLinkLocked(iface string, area types.AreaID, raw []byte, h packet.LSAHeader, self, enforceMinArrival bool) (installResult, bool) {
	now := d.now()
	key := h.Key()
	store := d.linkForLocked(iface)
	d.linkAreas[iface] = area
	existing := store.entries[key]
	if existing != nil {
		fr := CompareHeaders(h, existing.Header(now))
		if fr == Older || fr == Equal {
			return installResult{Freshness: fr, Entry: existing, Previous: existing}, true
		}
		// RFC 2328 Section 13 (5) (a)
		if enforceMinArrival && d.arrivedTooSoonLocked(existing, now) {
			return installResult{Freshness: Equal, Entry: existing, Previous: existing, TooSoon: true}, true
		}
		entry := newEntry(h, raw, now, self)
		store.entries[key] = entry
		return installResult{Freshness: Newer, Stored: true, Entry: entry, Previous: existing}, true
	}
	if len(store.entries) >= MaxLSAsPerArea {
		return installResult{Freshness: Older}, false
	}
	entry := newEntry(h, raw, now, self)
	store.entries[key] = entry
	store.rebuildSortedLocked()
	d.publishSizeMetricLocked(area, key.Type)
	return installResult{Freshness: Newer, Stored: true, Entry: entry}, true
}

// LookupLink returns the current header for a link-scoped LSA on iface.
func (d *LSDB) LookupLink(iface string, key types.LSAKey) (packet.LSAHeader, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	store := d.linkForReadLocked(iface)
	if store == nil {
		return packet.LSAHeader{}, false
	}
	entry := store.entries[key]
	if entry == nil {
		return packet.LSAHeader{}, false
	}
	return entry.Header(d.now()), true
}

// LookupLinkLSA returns a lazy LSA view backed by an owned raw-byte copy from iface's link store.
func (d *LSDB) LookupLinkLSA(iface string, key types.LSAKey) (packet.LSA, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	store := d.linkForReadLocked(iface)
	if store == nil {
		return packet.LSA{}, false
	}
	entry := store.entries[key]
	if entry == nil {
		return packet.LSA{}, false
	}
	return entry.LSA(d.now())
}

// LinkLSAs returns every link-local-scope LSA stored for iface in stable key order.
func (d *LSDB) LinkLSAs(iface string) []packet.LSA {
	d.mu.RLock()
	defer d.mu.RUnlock()
	store := d.linkForReadLocked(iface)
	if store == nil {
		return nil
	}
	out := make([]packet.LSA, 0, len(store.entries))
	for _, key := range store.sorted {
		lsa, ok := store.entries[key].LSA(d.now())
		if ok {
			out = append(out, lsa)
		}
	}
	return out
}

// ReleaseLink drops all link-scoped state tied to iface, used when the interface is removed.
func (d *LSDB) ReleaseLink(iface string) int {
	if iface == "" {
		return 0
	}
	d.mu.Lock()
	area := d.linkAreas[iface]
	count := 0
	if store := d.links[iface]; store != nil {
		count = len(store.entries)
	}
	delete(d.links, iface)
	delete(d.linkAreas, iface)
	delete(d.linkOwn, iface)
	d.forgetInjectedLocked(func(ref lsaRef) bool { return ref.iface == iface })
	delete(d.delayedAck, iface)
	for nbr := range d.retransmit {
		if nbr.Interface == iface {
			delete(d.retransmit, nbr)
		}
	}
	d.mu.Unlock()
	if count != 0 {
		d.notifyChange(area)
	}
	return count
}

// OriginateLinkSelf installs and floods one self-originated OSPFv3 Link-LSA on iface only. An
// LSA the operator injected on iface under key stays as it is.
func (d *LSDB) OriginateLinkSelf(iface string, area types.AreaID, key types.LSAKey, body []byte, enc SelfLSAEncoder) (packet.LSAHeader, bool) {
	if d.isInjected(refOnLink(iface, key)) {
		h, _ := d.LookupLink(iface, key)
		return h, false
	}
	return d.originateLinkSelf(iface, area, key, body, enc)
}

// originateLinkSelf is OriginateLinkSelf for an LSA that may be an injected one.
func (d *LSDB) originateLinkSelf(iface string, area types.AreaID, key types.LSAKey, body []byte, enc SelfLSAEncoder) (packet.LSAHeader, bool) {
	if enc == nil || iface == "" || key.AdvertisingRouter == (types.RouterID{}) || !key.Type.LinkLocal() {
		return packet.LSAHeader{}, false
	}
	if h, same := d.existingLinkSelfBodyUnchanged(iface, key, body); same {
		return h, false
	}
	seq, ok, purge := d.nextLinkOwnSequence(iface, key, false)
	if !ok {
		h, _ := d.LookupLink(iface, key)
		return h, false
	}
	return d.installLinkOriginated(iface, area, enc(seq, purge), key)
}

// RenewLinkSelf originates and floods a new instance of the link-scoped LSA this router holds on
// iface under key, with the same contents and LS age 0. It answers false, and sends nothing, when
// there is none, when it is already flushed, or within MinLSInterval of its last origination.
func (d *LSDB) RenewLinkSelf(iface string, key types.LSAKey) (packet.LSAHeader, bool) {
	lsa, ok := d.LookupLinkLSA(iface, key)
	if !ok {
		return packet.LSAHeader{}, false
	}
	if lsa.Header.Age.IsMaxAge() {
		return packet.LSAHeader{}, false
	}
	seq, ok, purge := d.nextLinkOwnSequence(iface, key, false)
	if !ok {
		return packet.LSAHeader{}, false
	}
	age := types.LSAge(0)
	if purge {
		age = types.LSAge(types.MaxAge)
	}
	return d.restampLinkSelf(iface, d.linkAreaOf(iface), key, lsa, age, seq)
}

// restampLinkSelf installs and floods lsa again as an instance with the given age and sequence.
// It re-stamps the encoded bytes, so it serves OSPFv2 and OSPFv3 alike.
func (d *LSDB) restampLinkSelf(iface string, area types.AreaID, key types.LSAKey, lsa packet.LSA, age types.LSAge, seq types.LSSequenceNumber) (packet.LSAHeader, bool) {
	out, ok := restampLSA(lsa, age, seq)
	if !ok {
		return packet.LSAHeader{}, false
	}
	return d.installLinkOriginated(iface, area, out, key)
}

// restampLSA returns a copy of lsa as the instance with the given age and sequence. It works on
// the encoded bytes of lsa, because encoding the fields again writes the OSPFv2 format and no
// OSPFv3 LSA survives that. It answers false when lsa carries no encoded bytes.
func restampLSA(lsa packet.LSA, age types.LSAge, seq types.LSSequenceNumber) (packet.LSA, bool) {
	raw := bytes.Clone(lsa.RawBytes)
	cksum, ok := packet.RefreshLSAInPlace(raw, age, seq)
	if !ok {
		return packet.LSA{}, false
	}
	h := lsa.Header
	h.Age = age
	h.Sequence = seq
	h.Checksum = cksum
	return packet.LSA{Header: h, RawBytes: raw}, true
}

func (d *LSDB) existingLinkSelfBodyUnchanged(iface string, key types.LSAKey, body []byte) (packet.LSAHeader, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	store := d.linkForReadLocked(iface)
	if store == nil {
		return packet.LSAHeader{}, false
	}
	entry := store.entries[key]
	if entry == nil || !entry.self || entry.purged || len(entry.raw) < types.LSAHeaderLen {
		return packet.LSAHeader{}, false
	}
	if !bytes.Equal(entry.raw[types.LSAHeaderLen:], body) {
		return packet.LSAHeader{}, false
	}
	return entry.Header(d.now()), true
}

// nextLinkOwnSequence returns the next sequence number for a self-originated Link-LSA, whether
// to (re)originate, and whether this is a MaxAge purge. It mirrors the area path
// (nextOwnSequence): at MaxSequenceNumber it MaxAge-flushes the instance (purge) instead of
// re-originating at the max, so the Link-LSA can later restart from InitialSequenceNumber
// (RFC 2328 sec 12.1.6).
//
// flush is set by a caller that flushes the LSA. A flush is no origination: MinLSInterval does
// not delay it (as in nextOwnSequenceForce), and it does not delay the next origination. It
// refuses a flush of an LSA the operator injected, and an origination under a retired Router ID.
func (d *LSDB) nextLinkOwnSequence(iface string, key types.LSAKey, flush bool) (types.LSSequenceNumber, bool, bool) {
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if flush {
		if d.isInjectedLocked(refOnLink(iface, key)) {
			return 0, false, false
		}
	} else if key.AdvertisingRouter == d.retiredRouter {
		return 0, false, false
	}
	own := d.linkOwn[iface]
	if own == nil {
		own = make(map[types.LSAKey]ownRecord)
		d.linkOwn[iface] = own
	}
	rec, exists := own[key]
	if !flush && exists && !rec.last.IsZero() && now.Sub(rec.last) < d.timers.MinLSInterval {
		return rec.sequence, false, false
	}
	if !flush {
		rec.last = now
	}
	// A neighbor returns the copy the engine before a restart originated, and this engine has no
	// record of it. An instance counted from the record alone would be older than that copy, and
	// the install refuses an older one.
	//
	// RFC 2328 Section 13.4: "In most cases, the router must then advance the LSA's LS
	// sequence number one past the received LS sequence number, and originate a new instance
	// of the LSA."
	if store := d.links[iface]; store != nil {
		if held := store.entries[key]; held != nil {
			if rec.sequence == 0 || held.header.Sequence.NewerThan(rec.sequence) {
				rec.sequence = held.header.Sequence
			}
		}
	}
	switch {
	case rec.sequence == 0:
		rec.sequence = types.InitialSequenceNumber
	case rec.sequence.IsMax():
		own[key] = rec
		return rec.sequence, true, true
	default:
		rec.sequence = rec.sequence.Next()
	}
	own[key] = rec
	return rec.sequence, true, false
}

func (d *LSDB) installLinkOriginated(iface string, area types.AreaID, lsa packet.LSA, key types.LSAKey) (packet.LSAHeader, bool) {
	raw, hdr, ok := normaliseLSA(lsa)
	if !ok || !hdr.Type.LinkLocal() {
		return packet.LSAHeader{}, false
	}
	d.mu.Lock()
	res, ok := d.installLinkLocked(iface, area, raw, hdr, true, false)
	if !ok || res.Entry == nil {
		d.mu.Unlock()
		return packet.LSAHeader{}, false
	}
	h := res.Entry.Header(d.now())
	inst := d.metricInstanceLocked()
	d.mu.Unlock()
	d.mOriginations.With(key.Type.String(), inst).Inc()
	d.floodLink(iface, types.RouterID{}, area, res.Entry)
	d.notifyChange(area)
	return h, true
}

// floodLink floods entry, a link-scope LSA the caller installed on ifaceName, out of that
// interface, its only eligible one: an OSPFv3 Link-LSA or Grace-LSA, or an OSPFv2 Type-9 opaque
// LSA. queueFlood chooses the instance. sender is the neighbor the LSA was received from,
// and zero for an LSA this router originated or aged out. It reports whether a received LSA was
// flooded back out, so that its sender needs no acknowledgment (RFC 2328 Table 19).
//
// RFC 5340 Section 4.5.2: "If the flooding scope is "link-local flooding scope", then there is
// a single eligible interface, the one connecting to the LSA's associated link (which is also
// the interface on which the LSA was received in a Link State Update packet)."
func (d *LSDB) floodLink(ifaceName string, sender types.RouterID, area types.AreaID, entry *Entry) bool {
	if ifaceName == "" {
		return false
	}
	received := sender != (types.RouterID{})
	iface := interfaceIn(d.topologySnapshot(), ifaceName)
	if iface == nil {
		return false
	}
	if !received && isGraceLSA(d.keyOf(entry)) && d.selfFlushSuppressed() {
		// RFC 2328 Section 13.3 (1)
		flood, ok := d.queueFlood(iface, area, entry, sender)
		if !ok {
			return false
		}
		// RFC 3623 Section 5: "The grace-LSAs are encapsulated in Link State Update Packets
		// and sent out to all interfaces, even though the restarted router has no adjacencies
		// and no knowledge of previous adjacencies." and "On broadcast networks, this LSA must
		// be flooded to the AllSPFRouters multicast address (224.0.0.5) since the restarting
		// router is not aware of its previous DR state."
		// RFC 2328 Section 13.3 (5).
		d.sendLSUpdate(iface.Name, allSPFRoutersFor(iface), area, []packet.LSA{floodCopy(flood.lsa, iface.TransmitDelay)})
		return false
	}
	// RFC 2328 Section 13.3
	sent := d.floodInterface(iface, area, entry, sender, received)
	return received && sent
}

// recordSelfGraceQueuedLocked records h as the last self-originated Grace-LSA instance queued
// for nbr under key. Comparing with d.selfRouter excludes a neighbor's Grace-LSA that Tick
// aged to MaxAge and flooded through floodLink. The caller MUST hold d.mu.
func (d *LSDB) recordSelfGraceQueuedLocked(nbr NeighborKey, key types.LSAKey, h packet.LSAHeader) {
	if d.selfRouter == (types.RouterID{}) {
		return
	}
	if key.AdvertisingRouter != d.selfRouter {
		return
	}
	byKey := d.graceQueued[nbr]
	if byKey == nil {
		byKey = make(map[types.LSAKey]packet.LSAHeader)
		d.graceQueued[nbr] = byKey
	}
	byKey[key] = h
}

// isGraceLSA reports whether key names a Grace-LSA: the OSPFv2 Type-9 opaque LSA of opaque
// type 3 (RFC 3623 Appendix A) or the OSPFv3 Grace-LSA (RFC 5187 Section 2.1).
func isGraceLSA(key types.LSAKey) bool {
	if key.Type == types.LSTypeGraceV6 {
		return true
	}
	if key.Type != types.LSTypeOpaqueLink {
		return false
	}
	return packet.OpaqueTypeOf(key.LinkStateID) == packet.GraceOpaqueType
}

// allSPFRoutersFor returns the AllSPFRouters group of the interface's address family.
func allSPFRoutersFor(iface *InterfaceInfo) netip.Addr {
	if iface.IsV6 {
		return allSPFRoutersV6
	}
	return transport.AllSPFRouters
}

// deletePurgedLinkIfAcked removes the flushed link-scope LSA key from the store of iface once
// nothing retains it there. Another link can hold another LSA under the same key, so only the
// lists and the neighbors of iface count. The caller takes topology, so that one snapshot serves
// every LSA of an aging tick.
//
// RFC 2328 Section 14: "A MaxAge LSA must be removed immediately from the router's link state
// database as soon as both a) it is no longer contained on any neighbor Link state
// retransmission lists and b) none of the router's neighbors are in states Exchange or
// Loading."
func (d *LSDB) deletePurgedLinkIfAcked(topology []InterfaceInfo, iface string, area types.AreaID, key types.LSAKey) {
	if info := interfaceIn(topology, iface); info != nil && hasExchangeOrLoadingNeighbor(info) {
		return
	}
	d.mu.Lock()
	changed := false
	defer func() {
		d.mu.Unlock()
		if changed {
			d.notifyChange(area)
		}
	}()
	store := d.links[iface]
	if store == nil {
		return
	}
	entry := store.entries[key]
	if entry == nil || !entry.purged {
		return
	}
	for nbr, lst := range d.retransmit {
		if nbr.Interface != iface {
			continue
		}
		if lst[key] != nil {
			return
		}
	}
	delete(store.entries, key)
	d.endInjectionLocked(refOnLink(iface, key))
	changed = true
	store.rebuildSortedLocked()
	if own := d.linkOwn[iface]; own != nil {
		delete(own, key)
	}
}

func (d *LSDB) sendDirectLinkLSUpdate(iface string, dst netip.Addr, area types.AreaID, entry *Entry, transmitDelay uint16) {
	if !dst.IsValid() {
		return
	}
	lsa, ok := d.lsaOf(entry)
	if !ok {
		return
	}
	lsa.Header.Age = lsa.Header.Age.Add(transmitDelay)
	lsa.Header.Age.WriteTo(lsa.RawBytes, 0)
	d.sendLSUpdate(iface, dst, area, []packet.LSA{lsa})
}

// handleSelfLinkReceived is the special action of RFC 2328 Section 13.4 on iface for a received
// link-scope LSA of this router that is newer than the copy it holds: an instance from before
// this router restarted, or one of another router with the same Router ID. It reports whether
// the caller is done with the LSA. This router's own instance back from a neighbor is not
// newer, and takes the ordinary steps of Section 13 as an implied acknowledgment.
//
// When this router originates the LSA on iface, it sends the contents it holds in an instance one
// past the received one. When another interface of this router originates it, the LSA takes the
// ordinary steps and iface keeps it as it keeps the LSA of any other router, because that other
// interface answers for it. In any other case the received instance is flushed, also when iface
// holds a copy it kept that way. The database of iface then holds an instance that satisfies a
// Link State Request for the LSA, so the adjacency can leave Loading.
//
// RFC 2328 Section 13.4: "In most cases, the router must then advance the LSA's LS sequence
// number one past the received LS sequence number, and originate a new instance of the LSA."
// and "In all these cases, instead of updating the LSA, the LSA should be flushed from the
// routing domain by incrementing the received LSA's LS age to MaxAge and reflooding (see
// Section 14.1)."
func (d *LSDB) handleSelfLinkReceived(iface string, lsa packet.LSA) bool {
	// RFC 3623 sec 2: during graceful restart the restarting router keeps (does not flush) its
	// received self-originated link-scope LSAs, including its own pre-restart Grace-LSAs.
	if d.selfFlushSuppressed() {
		return false
	}
	d.mu.RLock()
	self := d.selfRouter
	d.mu.RUnlock()
	if self == (types.RouterID{}) || lsa.Header.AdvertisingRouter != self {
		return false
	}
	key := lsa.Header.Key()
	local, have := d.LookupLink(iface, key)
	if have && CompareHeaders(lsa.Header, local) != Newer {
		return false
	}
	d.mu.Lock()
	// The own-sequence record of the LSA is on the interface that originates it, not here.
	if d.originatesElsewhereLocked(iface, key) {
		d.mu.Unlock()
		return false
	}
	own := d.linkOwn[iface]
	if own == nil {
		own = make(map[types.LSAKey]ownRecord)
		d.linkOwn[iface] = own
	}
	// Bump our record to the received sequence (clearing last so the next origination is not
	// rate-limited) unless we already hold a strictly newer one, so the next origination
	// produces received.Sequence.Next() and reclaims the LSA. A zero record is "no sequence yet"
	// (0 is not a valid signed OSPF sequence, and would falsely compare newer than the negative
	// InitialSequenceNumber), so always bump in that case.
	if rec := own[key]; rec.sequence == 0 || !rec.sequence.NewerThan(lsa.Header.Sequence) {
		own[key] = ownRecord{sequence: lsa.Header.Sequence}
	}
	originated := d.originatesOnLinkLocked(iface, key)
	d.mu.Unlock()
	if originated && !local.Age.IsMaxAge() {
		d.RenewLinkSelf(iface, key)
		return true
	}
	raw, h, ok := normaliseLSA(lsa)
	// refuse-by-default: guards ReceiveUpdate -- true drops an LSA that cannot be flushed, so it is not installed as received
	if !ok {
		return true
	}
	info, ok := d.interfaceByName(iface)
	// refuse-by-default: guards ReceiveUpdate -- true drops the LSA of an interface that left, so it is not installed as received
	if !ok {
		return true
	}
	d.restampLinkSelf(iface, info.AreaID, key, packet.LSA{Header: h, RawBytes: raw}, types.LSAge(types.MaxAge), h.Sequence)
	return true
}

// originatesOnLinkLocked reports whether this router originates the link-scope LSA key on iface:
// iface holds an instance this router originated there and has not flushed. A received copy is
// none, even when it names this router. The caller MUST hold d.mu.
func (d *LSDB) originatesOnLinkLocked(iface string, key types.LSAKey) bool {
	store := d.linkForReadLocked(iface)
	if store == nil {
		return false
	}
	entry := store.entries[key]
	if entry == nil {
		return false
	}
	return entry.self && !entry.purged
}

// originatesElsewhereLocked reports whether key is the Link-LSA of an interface of this router
// other than iface. Two interfaces can attach to one link, and the Link-LSA of one is then flooded
// to the other. It is not a stale LSA: flushing it would make this router flush it and originate
// it in turn. The Link State ID of a Link-LSA is its Interface ID, so no two interfaces share the
// key. The caller MUST hold d.mu.
//
// RFC 5340 Section 4.9: "In addition, a link-LSA will be generated for each of the interfaces."
func (d *LSDB) originatesElsewhereLocked(iface string, key types.LSAKey) bool {
	if key.Type != types.LSTypeLink {
		return false
	}
	for name := range d.links {
		if name == iface {
			continue
		}
		if d.originatesOnLinkLocked(name, key) {
			return true
		}
	}
	return false
}

// FlushStaleLinkSelfLSAs flushes the self Link-LSAs no longer present in the regenerated keep
// set, and reports how many it flushed. Each one is flooded at MaxAge (RFC 2328 Section 14.1),
// because a neighbor keeps an LSA it is not told about until the LSA reaches MaxAge by itself.
// Grace-LSAs (OSPFv2 Opaque Type 3 and OSPFv3 LSTypeGraceV6) are excluded: their lifecycle is
// owned by the Graceful Restart restarter (prepareRestart / exitRestart), not by link-LSA
// self-origination, so a maintenance origination pass must not flush an in-flight Grace-LSA.
// An LSA the operator injected is not flushed either (injected.go).
func (d *LSDB) FlushStaleLinkSelfLSAs(router types.RouterID, keep map[LinkLSARef]struct{}) int {
	d.mu.RLock()
	var stale []LinkLSARef
	for iface, own := range d.linkOwn {
		for key := range own {
			if key.AdvertisingRouter != router {
				continue
			}
			if !key.Type.LinkLocal() {
				continue
			}
			if isGraceLSA(key) {
				continue
			}
			ref := LinkLSARef{Interface: iface, Key: key}
			if _, ok := keep[ref]; !ok {
				stale = append(stale, ref)
			}
		}
	}
	d.mu.RUnlock()
	count := 0
	for _, ref := range stale {
		if _, ok := d.flushSelfLinkOpaque(ref.Interface, ref.Key); ok {
			count++
		}
	}
	return count
}

func linkLocalFromRaw(raw []byte) (netip.Addr, bool) {
	if len(raw) < linkLSALinkLocalRawOff+16 {
		return netip.Addr{}, false
	}
	var a [16]byte
	copy(a[:], raw[linkLSALinkLocalRawOff:linkLSALinkLocalRawOff+16])
	addr := netip.AddrFrom16(a)
	return addr, addr.IsValid()
}
