// Design: docs/architecture/plugin/rib-storage-design.md -- L3VPN PE Route Target import store keyed by (rd, fam, prefix)
// Design: docs/architecture/rib/unified-locrib.md -- Loc-RIB installation under vpnLocRIBInstance with MPLS VPN labels
// RFC: standards/rfc/short/rfc4364.md -- Section 4.3.2 RT import filtering and Section 4.3.6 same-PE forwarding
// RFC: standards/rfc/short/rfc4659.md -- VPN-IPv6 NLRI parsing and unmapped next-hop installation
// Related: rib_l3vpn_pe.go -- l3vpnPEController coordination and snapshot dispatch
// Related: rib_bestchange.go -- checkRouteBestChangeLocked integration and replayPath support

package rib

import (
	"encoding/hex"
	"errors"
	"hash/fnv"
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/store"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type vpnImportKey struct {
	rd  nlri.RouteDistinguisher
	fam family.Family
	pfx netip.Prefix
}

type vpnPrefixKey struct {
	fam family.Family
	pfx netip.Prefix
}

type vpnImportEntry struct {
	key            vpnImportKey
	entry          storage.RouteEntry
	labels         []uint32
	nextHop        netip.Addr
	nextHopTableID uint32
	peerAddr       string
	peerIP         netip.Addr
	peerASN        uint32
	localASN       uint32
	routerID       uint32
	pathID         uint32
	addPath        bool
	med            uint32
	aigp           uint64
	hasAIGP        bool
	isEBGP         bool
	samePE         bool
	seq            uint64
}

// vpnImportStore holds imported L3VPN PE routes inside a VRF keyed by
// (rd, fam, pfx) so identical customer prefixes from multiple PEs/RDs compete
// cleanly in BGP best-path selection rather than overwriting one another.
type vpnImportStore struct {
	byKey    map[vpnImportKey]vpnImportEntry
	byPrefix map[vpnPrefixKey][]vpnImportKey
}

func newVPNImportStore() *vpnImportStore {
	return &vpnImportStore{
		byKey:    make(map[vpnImportKey]vpnImportEntry),
		byPrefix: make(map[vpnPrefixKey][]vpnImportKey),
	}
}

func (s *vpnImportStore) upsertLocked(item vpnImportEntry) (*storage.RouteEntry, bool) {
	if s == nil {
		return nil, false
	}
	if prev, exists := s.byKey[item.key]; exists {
		if prev.seq > item.seq {
			return nil, true
		}
		oldEntry := prev.entry
		s.byKey[item.key] = item
		return &oldEntry, false
	}
	s.byKey[item.key] = item
	pk := vpnPrefixKey{fam: item.key.fam, pfx: item.key.pfx}
	s.byPrefix[pk] = append(s.byPrefix[pk], item.key)
	return nil, false
}

func (s *vpnImportStore) deleteLocked(key vpnImportKey) (*storage.RouteEntry, bool) {
	if s == nil {
		return nil, false
	}
	prev, exists := s.byKey[key]
	if !exists {
		return nil, false
	}
	delete(s.byKey, key)
	pk := vpnPrefixKey{fam: key.fam, pfx: key.pfx}
	keys := s.byPrefix[pk]
	filtered := keys[:0]
	for _, k := range keys {
		if k != key {
			filtered = append(filtered, k)
		}
	}
	if len(filtered) == 0 {
		delete(s.byPrefix, pk)
	} else {
		s.byPrefix[pk] = filtered
	}
	oldEntry := prev.entry
	return &oldEntry, true
}

func (s *vpnImportStore) clearLocked() []vpnImportEntry {
	if s == nil {
		return nil
	}
	out := make([]vpnImportEntry, 0, len(s.byKey))
	for k := range s.byKey {
		out = append(out, s.byKey[k])
		delete(s.byKey, k)
	}
	clear(s.byPrefix)
	return out
}

type defaultVPNBest struct {
	fam      family.Family
	routeKey string
	rd       nlri.RouteDistinguisher
	pfx      netip.Prefix
	labels   []uint32
	nextHop  netip.Addr
	entry    storage.RouteEntry
	hasEntry bool
	peerAddr string
	peerIP   netip.Addr
	peerASN  uint32
	localASN uint32
	routerID uint32
	pathID   uint32
	addPath  bool
	med      uint32
	aigp     uint64
	hasAIGP  bool
	isEBGP   bool
	seq      uint64
}

func (d *defaultVPNBest) release() {
	if d.hasEntry {
		d.entry.Release()
		d.hasEntry = false
	}
}

var errInvalidVPNNLRI = errors.New("invalid VPN NLRI wire bytes")

// parseVPNWireNLRI decodes a single RFC 4364 / RFC 4659 wire NLRI
// (lengthBits | label3... | rd(8) | pfxBytes).
func parseVPNWireNLRI(fam family.Family, wire []byte) (nlri.RouteDistinguisher, []uint32, netip.Prefix, error) {
	if len(wire) < 12 {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, errInvalidVPNNLRI
	}
	totalBits := int(wire[0])
	labelEntries, rem, err := nlri.ParseLabelStack(wire[1:])
	if err != nil {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, err
	}
	labelBits := len(labelEntries) * 24
	if totalBits < labelBits+64 {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, errInvalidVPNNLRI
	}
	if len(rem) < 8 {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, errInvalidVPNNLRI
	}
	rd, err := nlri.ParseRouteDistinguisher(rem[:8])
	if err != nil {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, err
	}
	pfxBits := totalBits - labelBits - 64
	maxBits := 32
	if fam.AFI == family.AFIIPv6 {
		maxBits = 128
	}
	if pfxBits < 0 {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, errInvalidVPNNLRI
	}
	if pfxBits > maxBits {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, errInvalidVPNNLRI
	}
	pfxBytes := nlri.PrefixBytes(pfxBits)
	pfxData := rem[8:]
	if len(pfxData) < pfxBytes {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, errInvalidVPNNLRI
	}
	var addr netip.Addr
	if fam.AFI == family.AFIIPv6 {
		var ip [16]byte
		copy(ip[:], pfxData[:pfxBytes])
		addr = netip.AddrFrom16(ip)
	} else {
		var ip [4]byte
		copy(ip[:], pfxData[:pfxBytes])
		addr = netip.AddrFrom4(ip)
	}
	pfx, err := addr.Prefix(pfxBits)
	if err != nil {
		return nlri.RouteDistinguisher{}, nil, netip.Prefix{}, err
	}
	return rd, nlri.LabelValues(labelEntries), pfx, nil
}

// writeVPNWireNLRI writes (rd, label, pfx) in RFC 4364 / RFC 4659 wire NLRI
// format into dst and returns the bytes written.
func writeVPNWireNLRI(dst []byte, rd nlri.RouteDistinguisher, label uint32, pfx netip.Prefix) int {
	pfx = pfx.Masked()
	pfxBits := pfx.Bits()
	pfxBytes := nlri.PrefixBytes(pfxBits)
	labelEntries := nlri.LabelEntriesFor([]uint32{label})
	totalLen := 1 + len(labelEntries)*3 + 8 + pfxBytes
	if totalLen > len(dst) {
		return 0
	}
	dst[0] = byte(len(labelEntries)*24 + 64 + pfxBits)
	cur := 1
	cur += nlri.WriteLabelStack(dst, cur, labelEntries)
	rdBytes := rd.Bytes()
	copy(dst[cur:], rdBytes)
	cur += 8
	if pfxBytes > 0 {
		if pfx.Addr().Is4() {
			a := pfx.Addr().As4()
			copy(dst[cur:], a[:pfxBytes])
		} else {
			a := pfx.Addr().As16()
			copy(dst[cur:], a[:pfxBytes])
		}
	}
	return totalLen
}

// writeUnicastWireNLRI writes one IPv4 or IPv6 unicast NLRI (lengthBits | prefix)
// into dst and returns the bytes written.
func writeUnicastWireNLRI(dst []byte, pfx netip.Prefix) int {
	pfx = pfx.Masked()
	bits := pfx.Bits()
	nbytes := nlri.PrefixBytes(bits)
	totalLen := 1 + nbytes
	if totalLen > len(dst) {
		return 0
	}
	dst[0] = byte(bits)
	if nbytes > 0 {
		if pfx.Addr().Is4() {
			a := pfx.Addr().As4()
			copy(dst[1:], a[:nbytes])
		} else {
			a := pfx.Addr().As16()
			copy(dst[1:], a[:nbytes])
		}
	}
	return totalLen
}

// extractEntryRouteTargets decodes the 8-octet Route Target extended communities
// carried on entry, ignoring non-Route-Target extended communities.
// Reports false if the pooled ExtendedCommunities handle could not be resolved.
func extractEntryRouteTargets(entry *storage.RouteEntry) ([]attribute.ExtendedCommunity, bool) {
	if entry == nil {
		return nil, true
	}
	b := entry.Attributes()
	if !b.HasExtCommunities() {
		return nil, true
	}
	data, err := b.ExtCommunities()
	if err != nil {
		return nil, false
	}
	var out []attribute.ExtendedCommunity
	for off := 0; off+8 <= len(data); off += 8 {
		var ec attribute.ExtendedCommunity
		copy(ec[:], data[off:off+8])
		if attribute.IsRouteTarget(ec) {
			out = append(out, ec)
		}
	}
	return out, true
}

func routeTargetIntersects(routeRTs, policyRTs []attribute.ExtendedCommunity) bool {
	if len(routeRTs) == 0 {
		// refuse-by-default: guards routeTargetIntersects -- VPN route carrying no Route Targets cannot match any VRF import policy.
		return false
	}
	if len(policyRTs) == 0 {
		// refuse-by-default: guards routeTargetIntersects -- VRF with empty import policy rejects all remote VPN routes.
		return false
	}
	for _, rt := range routeRTs {
		if slices.Contains(policyRTs, rt) {
			return true
		}
	}
	return false
}

func (ctrl *l3vpnPEController) applyDefaultVPNBestSnapshot(snap *l3vpnBestSnapshot) {
	if snap == nil {
		return
	}
	if !snap.present {
		ctrl.mu.Lock()
		prev, existed := ctrl.defaultVPN[snap.routeKey]
		if existed {
			delete(ctrl.defaultVPN, snap.routeKey)
		}
		vrfs := make([]l3vpnVRFConfig, 0, len(ctrl.vrfs))
		for k := range ctrl.vrfs {
			vrfs = append(vrfs, ctrl.vrfs[k])
		}
		ctrl.mu.Unlock()
		snap.release()
		if !existed {
			return
		}
		unicastFam := family.Family{AFI: prev.fam.AFI, SAFI: family.SAFIUnicast}
		for i := range vrfs {
			ctrl.removeImportedRouteFromVRF(&vrfs[i], prev.rd, unicastFam, prev.pfx)
		}
		prev.release()
		return
	}

	rd, labels, pfx, err := parseVPNWireNLRI(snap.fam, snap.vpnNLRI)
	if err != nil {
		snap.release()
		return
	}
	if !pfx.IsValid() {
		snap.release()
		return
	}
	if len(labels) == 0 {
		snap.release()
		return
	}

	unicastFam := family.Family{AFI: snap.fam.AFI, SAFI: family.SAFIUnicast}
	vrfs, isRR := ctrl.snapshotVRFs()
	routeRTs, rtOK := extractEntryRouteTargets(&snap.entry)
	if !rtOK {
		snap.release()
		return
	}

	bestRec := defaultVPNBest{
		fam:      snap.fam,
		routeKey: snap.routeKey,
		rd:       rd,
		pfx:      pfx,
		labels:   slices.Clone(labels),
		nextHop:  snap.nextHop,
		entry:    snap.entry,
		hasEntry: true,
		peerAddr: snap.peerAddr,
		peerIP:   snap.peerIP,
		peerASN:  snap.peerASN,
		localASN: snap.localASN,
		routerID: snap.routerID,
		pathID:   snap.pathID,
		addPath:  snap.addPath,
		med:      snap.med,
		aigp:     snap.aigp,
		hasAIGP:  snap.hasAIGP,
		isEBGP:   snap.isEBGP,
	}
	// Transfer ownership to bestRec so snap.release is not double-called.
	snap.hasEntry = false

	// RFC 4364 Section 4.3.2: "A VPN-IPv4 route is eligible for installation in a VRF only if at least one of the route's Route Targets matches one of the VRF's Import Targets."
	var matchedVRFs []l3vpnVRFConfig
	var unmatchedVRFs []l3vpnVRFConfig
	for i := range vrfs {
		vcfg := &vrfs[i]
		if routeTargetIntersects(routeRTs, vcfg.routeTargets.ImportWire) {
			matchedVRFs = append(matchedVRFs, *vcfg)
		} else {
			unmatchedVRFs = append(unmatchedVRFs, *vcfg)
		}
	}

	// Non-RR PEs discard VPN routes whose Route Targets match no local VRF;
	// explicit Route Reflectors retain them in defaultVPN for reflection and
	// future VRF import additions while still filtering them out of every VRF.
	keepRetained := len(matchedVRFs) > 0
	if isRR {
		keepRetained = true
	}

	var oldBest defaultVPNBest
	var hadOld bool
	ctrl.mu.Lock()
	if prev, ok := ctrl.defaultVPN[snap.routeKey]; ok {
		oldBest = prev
		hadOld = true
	}
	if keepRetained {
		bestRec.seq = nextL3VPNSeq()
		ctrl.defaultVPN[snap.routeKey] = bestRec
	} else {
		delete(ctrl.defaultVPN, snap.routeKey)
	}
	ctrl.mu.Unlock()

	if hadOld {
		oldFam := family.Family{AFI: oldBest.fam.AFI, SAFI: family.SAFIUnicast}
		changedKey := oldBest.rd != rd
		if oldFam != unicastFam {
			changedKey = true
		}
		if oldBest.pfx != pfx {
			changedKey = true
		}
		if changedKey {
			for i := range vrfs {
				ctrl.removeImportedRouteFromVRF(&vrfs[i], oldBest.rd, oldFam, oldBest.pfx)
			}
		}
		oldBest.release()
	}

	for i := range unmatchedVRFs {
		ctrl.removeImportedRouteFromVRF(&unmatchedVRFs[i], rd, unicastFam, pfx)
	}
	if !keepRetained {
		bestRec.release()
		return
	}
	for i := range matchedVRFs {
		ctrl.installImportedRouteInVRF(&matchedVRFs[i], &bestRec, unicastFam, ni.DefaultTableID, false)
	}
}

func (ctrl *l3vpnPEController) reevaluateDefaultVPNImports() {
	ctrl.mu.Lock()
	vrfs := make([]l3vpnVRFConfig, 0, len(ctrl.vrfs))
	for k := range ctrl.vrfs {
		vrfs = append(vrfs, ctrl.vrfs[k])
	}
	isRR := ctrl.isRouteReflector
	records := make([]defaultVPNBest, 0, len(ctrl.defaultVPN))
	var discarded []defaultVPNBest
	for k := range ctrl.defaultVPN {
		rec := ctrl.defaultVPN[k]
		routeRTs, rtOK := extractEntryRouteTargets(&rec.entry)
		matched := false
		if rtOK {
			for i := range vrfs {
				if routeTargetIntersects(routeRTs, vrfs[i].routeTargets.ImportWire) {
					matched = true
					break
				}
			}
		}
		drop := !matched
		if isRR {
			drop = false
		}
		if drop {
			delete(ctrl.defaultVPN, k)
			discarded = append(discarded, rec)
			continue
		}
		if cloned := rec.entry.Clone(); cloned != nil {
			copyRec := rec
			copyRec.entry = *cloned
			copyRec.hasEntry = true
			records = append(records, copyRec)
		}
	}
	ctrl.mu.Unlock()

	for i := range discarded {
		rec := &discarded[i]
		unicastFam := family.Family{AFI: rec.fam.AFI, SAFI: family.SAFIUnicast}
		for j := range vrfs {
			ctrl.removeImportedRouteFromVRF(&vrfs[j], rec.rd, unicastFam, rec.pfx)
		}
		rec.release()
	}

	for i := range records {
		rec := &records[i]
		unicastFam := family.Family{AFI: rec.fam.AFI, SAFI: family.SAFIUnicast}
		routeRTs, rtOK := extractEntryRouteTargets(&rec.entry)
		for j := range vrfs {
			if rtOK && routeTargetIntersects(routeRTs, vrfs[j].routeTargets.ImportWire) {
				ctrl.installImportedRouteInVRF(&vrfs[j], rec, unicastFam, ni.DefaultTableID, false)
			} else {
				ctrl.removeImportedRouteFromVRF(&vrfs[j], rec.rd, unicastFam, rec.pfx)
			}
		}
		rec.release()
	}
}

func (ctrl *l3vpnPEController) installImportedRouteInVRF(vcfg *l3vpnVRFConfig, rec *defaultVPNBest, unicastFam family.Family, nextHopTableID uint32, samePE bool) {
	cloned := rec.entry.Clone()
	if cloned == nil {
		return
	}
	labels := slices.Clone(rec.labels)
	if samePE {
		labels = nil
	}
	seq := rec.seq
	if seq == 0 {
		seq = nextL3VPNSeq()
	}
	item := vpnImportEntry{
		key:            vpnImportKey{rd: rec.rd, fam: unicastFam, pfx: rec.pfx},
		entry:          *cloned,
		labels:         labels,
		nextHop:        rec.nextHop,
		nextHopTableID: nextHopTableID,
		peerAddr:       rec.peerAddr,
		peerIP:         rec.peerIP,
		peerASN:        rec.peerASN,
		localASN:       rec.localASN,
		routerID:       rec.routerID,
		pathID:         rec.pathID,
		addPath:        rec.addPath,
		med:            rec.med,
		aigp:           rec.aigp,
		hasAIGP:        rec.hasAIGP,
		isEBGP:         rec.isEBGP,
		samePE:         samePE,
		seq:            seq,
	}

	if vcfg.hasBGP {
		mgr := ctrl.ribManagerForVRF(vcfg.name)
		if mgr == nil {
			item.entry.Release()
			return
		}
		st := attachManagerToL3VPN(mgr, ctrl, vcfg.name, vcfg.tableID)
		st.mu.Lock()
		oldEntry, stale := st.imported.upsertLocked(item)
		st.mu.Unlock()
		if oldEntry != nil {
			oldEntry.Release()
		}
		if stale {
			item.entry.Release()
			return
		}
		incL3VPNImported()
		mgr.reselectVPNImportedPrefix(unicastFam, rec.pfx)
		return
	}

	ctrl.installNonBGPImportedRoute(vcfg, item)
}

func (ctrl *l3vpnPEController) removeImportedRouteFromVRF(vcfg *l3vpnVRFConfig, rd nlri.RouteDistinguisher, unicastFam family.Family, pfx netip.Prefix) {
	key := vpnImportKey{rd: rd, fam: unicastFam, pfx: pfx}
	if vcfg.hasBGP {
		mgr := ctrl.ribManagerForVRF(vcfg.name)
		if mgr == nil {
			return
		}
		st, ok := loadL3VPNManagerState(mgr)
		if !ok {
			return
		}
		st.mu.Lock()
		oldEntry, removed := st.imported.deleteLocked(key)
		st.mu.Unlock()
		if oldEntry != nil {
			oldEntry.Release()
		}
		if removed {
			mgr.reselectVPNImportedPrefix(unicastFam, pfx)
		}
		return
	}
	ctrl.removeNonBGPImportedRoute(vcfg, key)
}

func (ctrl *l3vpnPEController) clearVRFImports(vcfg *l3vpnVRFConfig) {
	mgr := ctrl.ribManagerForVRF(vcfg.name)
	if mgr != nil {
		if st, ok := loadL3VPNManagerState(mgr); ok {
			st.mu.Lock()
			entries := st.imported.clearLocked()
			st.mu.Unlock()
			seen := make(map[vpnPrefixKey]struct{}, len(entries))
			for i := range entries {
				pk := vpnPrefixKey{fam: entries[i].key.fam, pfx: entries[i].key.pfx}
				seen[pk] = struct{}{}
				entries[i].entry.Release()
			}
			for pk := range seen {
				mgr.reselectVPNImportedPrefix(pk.fam, pk.pfx)
			}
		}
	} else if tables := locrib.DefaultTables(); tables != nil {
		if tbl, err := tables.Table(vcfg.tableID); err == nil && tbl != nil {
			for _, fam := range []family.Family{family.IPv4Unicast, family.IPv6Unicast} {
				var pfxs []netip.Prefix
				tbl.Iterate(fam, func(pfx netip.Prefix, group locrib.PathGroup) bool {
					for i := range group.Paths {
						if group.Paths[i].Source == bgpProtocolID && group.Paths[i].Instance == vpnLocRIBInstance {
							pfxs = append(pfxs, pfx)
							break
						}
					}
					return true
				})
				for _, pfx := range pfxs {
					tbl.Remove(fam, pfx, bgpProtocolID, vpnLocRIBInstance)
				}
			}
		}
	}
	ctrl.clearVRFCEOriginations(vcfg.name)
}

func (r *RIBManager) reselectVPNImportedPrefix(fam family.Family, pfx netip.Prefix) {
	if r == nil {
		return
	}
	if !pfx.IsValid() {
		return
	}
	var buf [cidrKeyOctetsMax]byte
	nlriBytes := store.PrefixToNLRIInto(pfx, buf[:])
	if nlriBytes == nil {
		return
	}
	pass := r.beginAggregateReselection()
	defer pass.end()
	change, changed := r.electRoute(fam, nlriBytes, false, false, nil, pass)
	if changed {
		r.publishElected([]bestChangeEntry{change}, fam)
	}
}

// vpnImportedPrefixesLocked answers the prefixes of fam that import route
// targets brought into this instance. Caller MUST hold r.peerMu.
func (r *RIBManager) vpnImportedPrefixesLocked(fam family.Family) []netip.Prefix {
	st, ok := loadL3VPNManagerState(r)
	// refuse-by-default: guards reselectDeferredFamily -- an instance the VPN controller never attached imports nothing
	if !ok {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	var prefixes []netip.Prefix
	for imported := range st.imported.byPrefix {
		if imported.fam == fam {
			prefixes = append(prefixes, imported.pfx)
		}
	}
	return prefixes
}

func (r *RIBManager) gatherVPNImportedCandidatesLocked(
	fam family.Family,
	pfx netip.Prefix,
	requiresResolution bool,
	recordSideEffects bool,
	selfNextHops *[]netip.Addr,
	candidates []*Candidate,
	unresolved []unresolvedCandidate,
	unresolvedSRv6 []unresolvedCandidate,
	selfExcluded []unresolvedCandidate,
) ([]*Candidate, []unresolvedCandidate, []unresolvedCandidate, []unresolvedCandidate) {
	st, ok := loadL3VPNManagerState(r)
	if !ok {
		return candidates, unresolved, unresolvedSRv6, selfExcluded
	}
	pk := vpnPrefixKey{fam: fam, pfx: pfx}

	st.mu.Lock()
	keys := slices.Clone(st.imported.byPrefix[pk])
	if len(keys) == 0 {
		st.mu.Unlock()
		return candidates, unresolved, unresolvedSRv6, selfExcluded
	}
	ctrl := st.ctrl
	items := make([]vpnImportEntry, 0, len(keys))
	for _, k := range keys {
		item, ok := st.imported.byKey[k]
		if !ok {
			continue
		}
		cloned := item.entry.Clone()
		if cloned == nil {
			continue
		}
		item.entry = *cloned
		items = append(items, item)
	}
	st.mu.Unlock()

	var resolveDist func(uint32, netip.Addr) bool
	if ctrl != nil {
		ctrl.mu.Lock()
		resolveDist = ctrl.resolveDistance
		ctrl.mu.Unlock()
	}

	var scratch Candidate
	for i := range items {
		item := &items[i]
		owner := vpnImportedStoreOwner(item.nextHopTableID)
		nh := item.nextHop
		if nh.IsValid() {
			if !item.samePE && isSelfNextHop(selfNextHops, nh) {
				if recordSideEffects {
					selfExcluded = append(selfExcluded, unresolvedCandidate{
						owner:    owner,
						peerAddr: item.peerAddr,
						pathID:   item.pathID,
						addPath:  item.addPath,
						nextHop:  nh,
					})
				}
				item.entry.Release()
				continue
			}
		}

		r.extractCandidateInto(&scratch, fam, owner, item.peerIP, item.peerAddr, item.entry)
		scratch.PeerASN = item.peerASN
		scratch.LocalASN = item.localASN
		if !scratch.OriginatorIP.IsValid() && item.routerID != 0 {
			id := item.routerID
			scratch.OriginatorIP = netip.AddrFrom4([4]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)})
		}
		scratch.PathID = item.pathID
		scratch.AddPath = item.addPath
		scratch.MED = item.med
		scratch.AIGP = item.aigp
		scratch.HasAIGP = item.hasAIGP
		scratch.entry = item.entry
		scratch.vpnImported = true
		scratch.vpnNextHop = item.nextHop
		scratch.vpnNextHopTableID = item.nextHopTableID
		scratch.vpnLabels = item.labels

		resolved := true
		if requiresResolution && nh.IsValid() {
			if r.resolveSourceTableDistance != nil {
				dist := r.resolveSourceTableDistance(item.nextHopTableID, nh)
				resolved = dist.Resolved
				if resolved {
					scratch.IGPCost = dist.Cost
				} else {
					scratch.IGPCost = ^uint64(0)
				}
			} else if resolveDist != nil {
				resolved = resolveDist(item.nextHopTableID, nh)
			}
		}
		if !resolved {
			if recordSideEffects {
				unresolved = append(unresolved, unresolvedCandidate{
					owner:    owner,
					peerAddr: item.peerAddr,
					pathID:   item.pathID,
					addPath:  item.addPath,
					nextHop:  nh,
				})
			}
			item.entry.Release()
			continue
		}
		accepted := scratch
		candidates = append(candidates, &accepted)
	}
	return candidates, unresolved, unresolvedSRv6, selfExcluded
}

func (r *RIBManager) lookupVPNImportedRetainedLocked(owner uint64, fam family.Family, pfx netip.Prefix) (storage.RouteEntry, bool) {
	st, ok := loadL3VPNManagerState(r)
	if !ok {
		return storage.RouteEntry{}, false
	}
	targetTable := vpnImportedSourceTable(owner)
	pk := vpnPrefixKey{fam: fam, pfx: pfx}

	st.mu.Lock()
	defer st.mu.Unlock()
	for _, k := range st.imported.byPrefix[pk] {
		item, ok := st.imported.byKey[k]
		if !ok {
			continue
		}
		if item.nextHopTableID != targetTable {
			continue
		}
		cloned := item.entry.Clone()
		if cloned == nil {
			return storage.RouteEntry{}, false
		}
		return *cloned, true
	}
	return storage.RouteEntry{}, false
}

// announces reports whether the dispatch of s can announce a route of a VRF: a
// customer route to the other PEs, or an imported one to the customer's peers.
func (s *l3vpnBestSnapshot) announces() bool {
	if !s.isVRFExport {
		return false
	}
	if s.isCEOrigin {
		return true
	}
	return s.present
}

// syncCEOrigination originates or withdraws a winning imported VPN route toward
// a VRF's CE BGP peers using `update hex attr set <raw> nhop set self nlri <fam> add|del <pfx>`.
func (ctrl *l3vpnPEController) syncCEOrigination(vrfName string, fam family.Family, pfx netip.Prefix, entry *storage.RouteEntry, present bool) {
	key := originatedCEKey{vrfName: vrfName, fam: fam, pfx: pfx}

	ctrl.mu.Lock()
	sink := ctrl.updateSink
	prev, existed := ctrl.originatedCE[key]
	if !present {
		delete(ctrl.originatedCE, key)
	}
	ctrl.mu.Unlock()

	if sink == nil {
		return
	}

	if !present {
		if !existed {
			return
		}
		if !prev.sent {
			return
		}
		cmd := formatHexWithdrawCommand(fam, prev.nlri)
		if err := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
			NetworkInstance: vrfName,
			PeerSelector:    "*",
			Command:         cmd,
		}); err != nil {
			ctrl.reportUpdateRouteError("ce-withdraw", vrfName, fam, pfx, err)
		}
		return
	}

	// The customer peers must not keep an older route whose attributes this one
	// replaces, so a route that cannot be made is withdrawn.
	refuse := func(err error) {
		ctrl.syncCEOrigination(vrfName, fam, pfx, nil, false)
		ctrl.reportDerivedRefused(derivedToCustomer, vrfName, fam, pfx.String(), err)
	}
	cloned := entry.Clone()
	if cloned == nil {
		refuse(errDerivedReference)
		return
	}
	defer cloned.Release()
	if err := stripAllRTOverride(cloned); err != nil {
		refuse(err)
		return
	}
	wireBytes, err := cloned.ToWireBytes()
	if err != nil {
		refuse(err)
		return
	}
	strippedWire := stripNextHopAttrsWire(wireBytes)
	h := fnv.New64a()
	_, _ = h.Write(strippedWire)
	attrHash := h.Sum64()

	if existed {
		if prev.sent && prev.attrHash == attrHash {
			return
		}
	}

	var nlriScratch [24]byte
	n := writeUnicastWireNLRI(nlriScratch[:], pfx)
	if n == 0 {
		return
	}
	nlriBytes := slices.Clone(nlriScratch[:n])
	cmd := formatHexAnnounceCommand(fam, strippedWire, nlriBytes)
	sendErr := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
		NetworkInstance: vrfName,
		PeerSelector:    "*",
		Command:         cmd,
	})
	if sendErr != nil {
		ctrl.reportUpdateRouteError("ce-announce", vrfName, fam, pfx, sendErr)
		if !isNoPeersMatchError(sendErr) {
			return
		}
	}
	delivered := sendErr == nil

	ctrl.mu.Lock()
	ctrl.originatedCE[key] = originatedCEState{
		fam:          fam,
		nlri:         nlriBytes,
		strippedWire: slices.Clone(strippedWire),
		attrHash:     attrHash,
		sent:         delivered,
	}
	ctrl.mu.Unlock()
}

func (ctrl *l3vpnPEController) resyncVRFCEOriginations(vrfName string, peer netip.Addr) {
	type pendingCE struct {
		key   originatedCEKey
		state originatedCEState
	}
	ctrl.mu.Lock()
	sink := ctrl.updateSink
	var items []pendingCE
	for k, st := range ctrl.originatedCE {
		if k.vrfName == vrfName {
			items = append(items, pendingCE{key: k, state: st})
		}
	}
	ctrl.mu.Unlock()

	if sink == nil {
		return
	}
	peerSel := ""
	if peer.IsValid() {
		peerSel = peer.String()
	}
	for _, it := range items {
		sel := peerSel
		if !it.state.sent {
			sel = "*"
		}
		if sel == "" {
			continue
		}
		cmd := formatHexAnnounceCommand(it.state.fam, it.state.strippedWire, it.state.nlri)
		sendErr := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
			NetworkInstance: vrfName,
			PeerSelector:    sel,
			Command:         cmd,
		})
		if sendErr != nil {
			ctrl.reportUpdateRouteError("ce-announce", vrfName, it.state.fam, it.key.pfx, sendErr)
			continue
		}
		if !it.state.sent {
			ctrl.mu.Lock()
			if cur, still := ctrl.originatedCE[it.key]; still && cur.attrHash == it.state.attrHash {
				cur.sent = sendErr == nil
				ctrl.originatedCE[it.key] = cur
			}
			ctrl.mu.Unlock()
		}
	}
}

func (ctrl *l3vpnPEController) clearVRFCEOriginations(vrfName string) {
	type pendingWithdraw struct {
		key   originatedCEKey
		state originatedCEState
	}
	ctrl.mu.Lock()
	sink := ctrl.updateSink
	var todo []pendingWithdraw
	for k, st := range ctrl.originatedCE {
		if k.vrfName == vrfName {
			if st.sent {
				todo = append(todo, pendingWithdraw{key: k, state: st})
			}
			delete(ctrl.originatedCE, k)
		}
	}
	ctrl.mu.Unlock()

	if sink == nil {
		return
	}
	for _, item := range todo {
		cmd := formatHexWithdrawCommand(item.state.fam, item.state.nlri)
		if err := sink.UpdateRoute(ctrl.ctx, rpc.UpdateRouteInput{
			NetworkInstance: vrfName,
			PeerSelector:    "*",
			Command:         cmd,
		}); err != nil {
			ctrl.reportUpdateRouteError("ce-clear", vrfName, item.state.fam, item.key.pfx, err)
		}
	}
}

func stripAllRTOverride(entry *storage.RouteEntry) error {
	b := entry.Attributes()
	if !b.HasExtCommunities() {
		return nil
	}
	data, err := b.ExtCommunities()
	if err != nil {
		return err
	}
	var kept []attribute.ExtendedCommunity
	hasRT := false
	for off := 0; off+8 <= len(data); off += 8 {
		var ec attribute.ExtendedCommunity
		copy(ec[:], data[off:off+8])
		if attribute.IsRouteTarget(ec) {
			hasRT = true
			continue
		}
		kept = append(kept, ec)
	}
	if !hasRT {
		return nil
	}
	return overrideEntryExtCommunities(entry, kept)
}

func l3vpnFamilyName(fam family.Family) string {
	switch fam {
	case family.IPv4Unicast:
		return "ipv4/unicast"
	case family.IPv6Unicast:
		return "ipv6/unicast"
	case family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}:
		return "ipv4/mpls-vpn"
	case family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}:
		return "ipv6/mpls-vpn"
	default:
		return fam.String()
	}
}

func formatHexAnnounceCommand(fam family.Family, attrsWire, nlriWire []byte) string {
	var buf textbuf.Buffer
	buf.Str("update hex attr set ")
	buf.Str(hex.EncodeToString(attrsWire))
	buf.Str(" nhop set self nlri ")
	buf.Str(l3vpnFamilyName(fam))
	buf.Str(" add ")
	buf.Str(hex.EncodeToString(nlriWire))
	return buf.String()
}

func formatHexWithdrawCommand(fam family.Family, nlriWire []byte) string {
	var buf textbuf.Buffer
	buf.Str("update hex nlri ")
	buf.Str(l3vpnFamilyName(fam))
	buf.Str(" del ")
	buf.Str(hex.EncodeToString(nlriWire))
	return buf.String()
}

var nextL3VPNSeqCounter uint64

func nextL3VPNSeq() uint64 {
	return atomic.AddUint64(&nextL3VPNSeqCounter, 1)
}

// selectBestFromVPNEntries picks the best vpnImportEntry for non-BGP VRFs
// using BGP tie-breaking semantics across RDs.
func selectBestFromVPNEntries(items []vpnImportEntry) (*vpnImportEntry, bool) {
	if len(items) == 0 {
		return nil, false
	}
	candidates := make([]*Candidate, 0, len(items))
	for i := range items {
		c := extractCandidateFromImported(&items[i])
		candidates = append(candidates, c)
	}
	best := SelectBest(candidates)
	if best == nil {
		return nil, false
	}
	for i, cand := range candidates {
		if cand == best {
			return &items[i], true
		}
	}
	return nil, false
}

func extractCandidateFromImported(item *vpnImportEntry) *Candidate {
	mark := pool.Mark(attrtable.ReadElection)
	defer mark.End()
	var c Candidate
	b := item.entry.Attributes()
	c.PeerAddr = item.peerAddr
	c.PeerIP = item.peerIP
	c.PeerASN = item.peerASN
	c.LocalASN = item.localASN
	// RFC 4271 Section 9.1.2: default LOCAL_PREF is 100 when absent.
	c.LocalPref = 100
	if lp, ok := b.LocalPref(); ok {
		c.LocalPref = lp
	}
	if origin, ok := b.Origin(); ok {
		c.Origin = origin
	}
	c.ASPathRef = item.entry.ASPathRef()
	if item.entry.HasASPath() {
		if facts, err := item.entry.ASPathFacts(); err == nil {
			c.ASPathLen = facts.Length
			c.FirstAS = facts.FirstAS
		}
	}
	c.MED = item.med
	c.AIGP = item.aigp
	c.HasAIGP = item.hasAIGP
	if b.HasOriginatorID() {
		if id, err := b.OriginatorID(); err == nil {
			c.OriginatorIP = id
		}
	}
	if b.HasClusterList() {
		if data, err := b.ClusterList(); err == nil {
			c.ClusterListEntries = uint16(len(data) / 4)
		}
	}
	c.Family = item.key.fam
	c.StaleLevel = storage.AdvertisedStaleLevel(item.entry.StaleLevel, item.entry.ReceivedLLGRStale)
	return &c
}

// buildImportLocRIBPath constructs the Loc-RIB Path for an imported VPN route
// with its MPLS VPN label stack (or nil for same-PE RFC 4364 Section 4.3.6).
func buildImportLocRIBPath(winner *vpnImportEntry) locrib.Path {
	return locrib.Path{
		Source:         bgpProtocolID,
		Instance:       vpnLocRIBInstance,
		NextHop:        winner.nextHop,
		NextHopTableID: winner.nextHopTableID,
		IsEBGP:         winner.isEBGP,
		IsBGP:          true,
		AIGP:           winner.aigp,
		AIGPPresent:    winner.hasAIGP,
		Metric:         winner.med,
		Labels:         slices.Clone(winner.labels),
	}
}
