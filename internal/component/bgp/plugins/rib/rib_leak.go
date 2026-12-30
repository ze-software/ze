// Design: docs/architecture/plugin/rib-storage-design.md — Option B2 in-process BGP-to-BGP VRF route leaking
// Related: rib_vrf_runtime.go — single-process multi-VRF runtime and reload reconciliation
// Related: rib_bestchange.go — best-path capture, Loc-RIB NextHopTableID stamping, replay
// Related: rib_commands.go — leaked candidate gathering and source-table resolution

package rib

import (
	"encoding/binary"
	"hash/fnv"
	"maps"
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	configredist "github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
	"github.com/ze-software/ze/internal/core/rib/store"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// leakedOwnerMask marks a synthetic storeOwner encoding the originating tableID
// for an in-process cross-VRF leaked BGP route. Real BGP peer owner IDs never
// set bit 63, so bestPrev and show/replay paths distinguish leaked winners from
// native BGP peer paths unambiguously.
const leakedOwnerMask uint64 = 1 << 63

func leakedStoreOwner(sourceTable uint32) uint64 {
	return leakedOwnerMask | uint64(sourceTable)
}

func isLeakedStoreOwner(owner uint64) bool {
	return owner&leakedOwnerMask != 0
}

func leakedSourceTable(owner uint64) uint32 {
	return uint32(owner &^ leakedOwnerMask)
}

// leakSeqCounter numbers every leak of the process in the order of its source's
// shard locks. It is not a field of the source: a source that is removed and
// configured again would start at one, behind the numbers its targets have seen.
var leakSeqCounter atomic.Uint64

func nextLeakSeq() uint64 {
	return leakSeqCounter.Add(1)
}

type vrfLeakKey struct {
	sourceTable uint32
	fam         family.Family
	pfx         netip.Prefix
}

type vrfLeakPrefixKey struct {
	fam family.Family
	pfx netip.Prefix
}

type vrfLeakEntry struct {
	sourceTable    uint32
	sourceInstance string
	peerAddr       string
	peerIP         netip.Addr
	peerASN        uint32
	localASN       uint32
	remoteRouterID uint32
	pathID         uint32
	addPath        bool
	entry          storage.RouteEntry
	labels         []uint32
	sets           ribpolicy.Sets
	seq            uint64
}

// vrfLeakStore holds all routes leaked into one target RIBManager from active
// source network instances. Every read and mutation MUST hold target r.peerMu.
type vrfLeakStore struct {
	entries  map[vrfLeakKey]vrfLeakEntry
	byPrefix map[vrfLeakPrefixKey]map[uint32]struct{}
	lastSeq  map[vrfLeakKey]uint64
}

func newVRFLeakStore() *vrfLeakStore {
	return &vrfLeakStore{
		entries:  make(map[vrfLeakKey]vrfLeakEntry),
		byPrefix: make(map[vrfLeakPrefixKey]map[uint32]struct{}),
		lastSeq:  make(map[vrfLeakKey]uint64),
	}
}

func (s *vrfLeakStore) hasPrefixLocked(fam family.Family, pfx netip.Prefix) bool {
	if s == nil {
		return false
	}
	return len(s.byPrefix[vrfLeakPrefixKey{fam: fam, pfx: pfx}]) > 0
}

func (s *vrfLeakStore) getRetainedLocked(sourceTable uint32, fam family.Family, pfx netip.Prefix) (storage.RouteEntry, bool) {
	if s == nil {
		return storage.RouteEntry{}, false
	}
	e, ok := s.entries[vrfLeakKey{sourceTable: sourceTable, fam: fam, pfx: pfx}]
	if !ok {
		return storage.RouteEntry{}, false
	}
	cloned := e.entry.Clone()
	if cloned == nil {
		return storage.RouteEntry{}, false
	}
	return *cloned, true
}

// upsertForKeyLocked installs or replaces (sourceTable, fam, pfx) if seq is not
// behind the latest sequence number observed for that key. Caller holds peerMu.Lock.
// On success (stale == false), ownership of item.entry transfers into s and any
// displaced entry is released; when stale is true, caller releases item.entry.
func (s *vrfLeakStore) upsertForKeyLocked(fam family.Family, pfx netip.Prefix, item vrfLeakEntry) (stale bool) {
	k := vrfLeakKey{sourceTable: item.sourceTable, fam: fam, pfx: pfx}
	if prevSeq, ok := s.lastSeq[k]; ok && item.seq < prevSeq {
		return true
	}
	s.lastSeq[k] = item.seq
	if old, exists := s.entries[k]; exists {
		old.entry.Release()
	}
	s.entries[k] = item
	pk := vrfLeakPrefixKey{fam: fam, pfx: pfx}
	tables := s.byPrefix[pk]
	if tables == nil {
		tables = make(map[uint32]struct{}, 1)
		s.byPrefix[pk] = tables
	}
	tables[item.sourceTable] = struct{}{}
	return false
}

// deleteForKeyLocked removes (sourceTable, fam, pfx) if seq is not behind the
// latest sequence number observed for that key. Returns removed == true only
// when an entry was actually present and removed. Caller holds peerMu.Lock.
func (s *vrfLeakStore) deleteForKeyLocked(sourceTable uint32, fam family.Family, pfx netip.Prefix, seq uint64) (removed bool) {
	if s == nil {
		return false
	}
	k := vrfLeakKey{sourceTable: sourceTable, fam: fam, pfx: pfx}
	if prevSeq, ok := s.lastSeq[k]; ok && seq < prevSeq {
		return false
	}
	s.lastSeq[k] = seq
	old, exists := s.entries[k]
	if !exists {
		return false
	}
	old.entry.Release()
	delete(s.entries, k)
	pk := vrfLeakPrefixKey{fam: fam, pfx: pfx}
	if tables := s.byPrefix[pk]; tables != nil {
		delete(tables, sourceTable)
		if len(tables) == 0 {
			delete(s.byPrefix, pk)
		}
	}
	return true
}

func (s *vrfLeakStore) releaseAllLocked() {
	if s == nil {
		return
	}
	for k := range s.entries {
		e := s.entries[k]
		e.entry.Release()
		delete(s.entries, k)
	}
	clear(s.byPrefix)
	clear(s.lastSeq)
}

func (s *vrfLeakStore) removeKeyUnorderedLocked(k vrfLeakKey) bool {
	if s == nil {
		return false
	}
	old, exists := s.entries[k]
	if !exists {
		return false
	}
	old.entry.Release()
	delete(s.entries, k)
	delete(s.lastSeq, k)
	pk := vrfLeakPrefixKey{fam: k.fam, pfx: k.pfx}
	if tables := s.byPrefix[pk]; tables != nil {
		delete(tables, k.sourceTable)
		if len(tables) == 0 {
			delete(s.byPrefix, pk)
		}
	}
	return true
}

// leakSnapshot captures one source RIB's selected native BGP route (or its
// withdrawal) under the source shard lock so projection to importing target VRFs
// runs after every source lock is released.
type leakSnapshot struct {
	sourceInstance string
	sourceTable    uint32
	fam            family.Family
	pfx            netip.Prefix
	present        bool
	entry          storage.RouteEntry
	labels         []uint32
	peerAddr       string
	peerIP         netip.Addr
	peerASN        uint32
	localASN       uint32
	remoteRouterID uint32
	pathID         uint32
	addPath        bool
	med            uint32
	originAS       uint32
	hasOriginAS    bool
	isEBGP         bool
	nextHop        netip.Addr
	seq            uint64
}

func (s *leakSnapshot) release() {
	if s.present {
		s.entry.Release()
		s.present = false
	}
}

func isLeakableFamily(fam family.Family) bool {
	return fam == family.IPv4Unicast || fam == family.IPv6Unicast
}

// captureLeakSnapshot clones newBest's retained entry when it is a native BGP
// winner in a leakable unicast family, or produces a withdrawal snapshot when
// a previously selected route is gone or the new best is a cross-VRF leak.
//
// Caller MUST hold the source bestPrev shard lock (and candidate refs when
// newBest != nil) and MUST NOT invoke onLeakChange until after dropping sh.mu.
func (r *RIBManager) captureLeakSnapshot(fam family.Family, pfx netip.Prefix, newBest *Candidate, havePrev bool) (leakSnapshot, bool) {
	if !r.hasImporters.Load() {
		return leakSnapshot{}, false
	}
	if !isLeakableFamily(fam) {
		return leakSnapshot{}, false
	}
	if !pfx.IsValid() {
		return leakSnapshot{}, false
	}
	if newBest == nil {
		if !havePrev {
			return leakSnapshot{}, false
		}
		return leakSnapshot{
			sourceInstance: r.metricInstance(),
			sourceTable:    r.tableNumber(),
			fam:            fam,
			pfx:            pfx,
			present:        false,
			seq:            nextLeakSeq(),
		}, true
	}
	if newBest.leakedFromTable != 0 {
		// havePrev false proves nothing here: the purge of an ended session deletes
		// the record of the route it leaked before this election.
		return leakSnapshot{
			sourceInstance: r.metricInstance(),
			sourceTable:    r.tableNumber(),
			fam:            fam,
			pfx:            pfx,
			present:        false,
			seq:            nextLeakSeq(),
		}, true
	}

	cloned := newBest.entry.Clone()
	if cloned == nil {
		return leakSnapshot{}, false
	}
	var originAS uint32
	var hasOriginAS bool
	if newBest.ASPathHandle.IsValid() {
		if data, err := pool.ASPath.Get(newBest.ASPathHandle); err == nil {
			if asPath := formatASPath(data); len(asPath) > 0 {
				originAS = asPath[len(asPath)-1]
				hasOriginAS = true
			}
		}
	}
	var labels []uint32
	if fam.SAFI == family.SAFIMPLSLabel {
		labels = pool.ResolveLabels(newBest.labelHandle)
	}
	var remoteRouterID uint32
	if meta := r.peerMeta[newBest.storeOwner]; meta != nil {
		remoteRouterID = meta.RemoteRouterID
	}
	return leakSnapshot{
		sourceInstance: r.metricInstance(),
		sourceTable:    r.tableNumber(),
		fam:            fam,
		pfx:            pfx,
		present:        true,
		entry:          *cloned,
		labels:         labels,
		peerAddr:       newBest.PeerAddr,
		peerIP:         newBest.PeerIP,
		peerASN:        newBest.PeerASN,
		localASN:       newBest.LocalASN,
		remoteRouterID: remoteRouterID,
		pathID:         newBest.PathID,
		addPath:        newBest.AddPath,
		med:            newBest.MED,
		originAS:       originAS,
		hasOriginAS:    hasOriginAS,
		isEBGP:         r.protocolType(newBest) == routeaction.ProtocolEBGP,
		nextHop:        entryNextHopAddr(fam, newBest.entry),
		seq:            nextLeakSeq(),
	}, true
}

func ribPolicyRouteFromLeak(snap *leakSnapshot) ribpolicy.Route {
	return ribpolicy.Route{
		Family:      snap.fam,
		Prefix:      snap.pfx,
		Source:      bgpProtocolID,
		IsEBGP:      snap.isEBGP,
		IsBGP:       true,
		NextHop:     snap.nextHop,
		Metric:      snap.med,
		OriginAS:    snap.originAS,
		HasOriginAS: snap.hasOriginAS,
	}
}

// overrideEntryMED replaces the MED inside entry.Bundle while keeping ASPath
// and all non-MED handles shared zero-copy with the source entry.
func overrideEntryMED(entry *storage.RouteEntry, med uint32) error {
	b := entry.GetBundle()
	if b.HasMED() {
		if data, err := pool.MED.Get(b.MED); err == nil {
			if cur, ok := formatUint32Attr(data); ok && cur == med {
				return nil
			}
		}
	}
	var medBuf [4]byte
	binary.BigEndian.PutUint32(medBuf[:], med)
	newMED, err := pool.MED.Intern(medBuf[:])
	if err != nil {
		return err
	}
	if err := b.AddRefInnerHandles(); err != nil {
		_ = pool.MED.Release(newMED)
		return err
	}
	if b.HasMED() {
		_ = pool.MED.Release(b.MED)
	}
	b.MED = newMED
	newBundle := storage.Bundles.Intern(b)
	if entry.Bundle.IsValid() {
		storage.Bundles.Release(entry.Bundle)
	}
	entry.Bundle = newBundle
	if wireBytes, err := entry.ToWireBytes(); err == nil {
		h := fnv.New64a()
		_, _ = h.Write(wireBytes)
		entry.AttrFingerprint = h.Sum64()
		entry.AttrLen = uint32(len(wireBytes))
	}
	return nil
}

// applyLeakToTarget evaluates rule for snap and installs, replaces, or removes
// the leaked entry on targetMgr. Always consumes or releases snap's entry ref
// (caller keeps no separate ownership after calling).
func (target *RIBManager) applyLeakToTarget(rule *configredist.InstanceImportRule, snap leakSnapshot) {
	if target == nil {
		snap.release()
		return
	}
	if target.vrfLeaks == nil {
		snap.release()
		return
	}
	if !snap.present {
		target.peerMu.Lock()
		removed := target.vrfLeaks.deleteForKeyLocked(snap.sourceTable, snap.fam, snap.pfx, snap.seq)
		target.peerMu.Unlock()
		if removed {
			target.reselectLeakedPrefix(snap.fam, snap.pfx)
		}
		return
	}

	sets, accept := rule.Accept(ribPolicyRouteFromLeak(&snap))
	if !accept {
		snap.release()
		target.peerMu.Lock()
		removed := target.vrfLeaks.deleteForKeyLocked(snap.sourceTable, snap.fam, snap.pfx, snap.seq)
		target.peerMu.Unlock()
		if removed {
			target.reselectLeakedPrefix(snap.fam, snap.pfx)
		}
		return
	}

	if sets.HasMetric {
		if err := overrideEntryMED(&snap.entry, sets.Metric); err != nil {
			snap.release()
			return
		}
	}

	item := vrfLeakEntry{
		sourceTable:    snap.sourceTable,
		sourceInstance: snap.sourceInstance,
		peerAddr:       snap.peerAddr,
		peerIP:         snap.peerIP,
		peerASN:        snap.peerASN,
		localASN:       snap.localASN,
		remoteRouterID: snap.remoteRouterID,
		pathID:         snap.pathID,
		addPath:        snap.addPath,
		entry:          snap.entry,
		labels:         slices.Clone(snap.labels),
		sets:           sets,
		seq:            snap.seq,
	}

	target.peerMu.Lock()
	stale := target.vrfLeaks.upsertForKeyLocked(snap.fam, snap.pfx, item)
	target.peerMu.Unlock()
	if stale {
		item.entry.Release()
		return
	}
	target.reselectLeakedPrefix(snap.fam, snap.pfx)
}

func (r *RIBManager) reselectLeakedPrefix(fam family.Family, pfx netip.Prefix) {
	if r == nil {
		return
	}
	if !pfx.IsValid() {
		return
	}
	var buf [cidrKeyOctetsMax]byte
	nlri := store.PrefixToNLRIInto(pfx, buf[:])
	if nlri == nil {
		return
	}
	pass := r.beginAggregateReselection()
	defer pass.end()
	change, changed := r.electRoute(fam, nlri, false, false, nil, pass)
	if changed {
		r.publishElected([]bestChangeEntry{change}, fam)
	}
}

// collectNativeBestLeaks snapshots every native BGP best route held by r across
// IPv4/IPv6 unicast without holding sh.mu across peerMu (R-14).
func (r *RIBManager) collectNativeBestLeaks() []leakSnapshot {
	if r == nil {
		return nil
	}
	if r.bestPrev == nil {
		return nil
	}
	type pendingBest struct {
		fam      family.Family
		pfx      netip.Prefix
		owner    uint64
		peerAddr string
		pathID   uint32
		addPath  bool
		med      uint32
		seq      uint64
	}
	var pending []pendingBest
	for _, fam := range []family.Family{family.IPv4Unicast, family.IPv6Unicast} {
		fs := r.bestPrev.familyShards(fam, false)
		if fs == nil {
			continue
		}
		for i := range fs.shards {
			sh := &fs.shards[i]
			sh.mu.RLock()
			if sh.store.direct != nil {
				sh.store.direct.Iterate(func(pfx netip.Prefix, prev bestPrevRecord) bool {
					owner := r.bestPathInterner.ownerAt(prev.rec.peerIdx())
					if isLeakedStoreOwner(owner) {
						return true
					}
					peerAddr := r.bestPathInterner.peerAt(prev.rec.peerIdx())
					metric := r.bestPathInterner.metricAt(prev.rec.metricIdx())
					pending = append(pending, pendingBest{
						fam:      fam,
						pfx:      pfx,
						owner:    owner,
						peerAddr: peerAddr,
						pathID:   prev.pathID,
						addPath:  prev.addPath,
						med:      metric.MED,
						seq:      nextLeakSeq(),
					})
					return true
				})
			}
			sh.mu.RUnlock()
		}
	}
	if len(pending) == 0 {
		return nil
	}

	out := make([]leakSnapshot, 0, len(pending))
	var pathsArray [4]storage.PrefixPath
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	for _, pb := range pending {
		peerRIB := r.bgpPeers[pb.owner]
		if pb.owner == 0 {
			peerRIB = r.ribInPool[bgpProtocolID][pb.peerAddr]
		}
		if peerRIB == nil {
			continue
		}
		paths, _ := peerRIB.AppendPrefixPathsRetained(pb.fam, pb.pfx, pathsArray[:0])
		var matched *storage.PrefixPath
		for i := range paths {
			if matched == nil && paths[i].PathID == pb.pathID {
				matched = &paths[i]
			} else {
				paths[i].Release()
			}
		}
		if matched == nil {
			continue
		}
		var peerASN, localASN, remoteRouterID uint32
		if meta := r.peerMeta[pb.owner]; meta != nil {
			peerASN = meta.PeerASN
			localASN = meta.LocalASN
			remoteRouterID = meta.RemoteRouterID
		}
		var originAS uint32
		var hasOriginAS bool
		if matched.Entry.HasASPath() {
			if data, err := pool.ASPath.Get(matched.Entry.ASPath); err == nil {
				if asPath := formatASPath(data); len(asPath) > 0 {
					originAS = asPath[len(asPath)-1]
					hasOriginAS = true
				}
			}
		}
		var labels []uint32
		if pb.fam.SAFI == family.SAFIMPLSLabel {
			labels = pool.ResolveLabels(matched.Labels)
		}
		peerIP, _ := netip.ParseAddr(pb.peerAddr)
		out = append(out, leakSnapshot{
			sourceInstance: r.metricInstance(),
			sourceTable:    r.tableNumber(),
			fam:            pb.fam,
			pfx:            pb.pfx,
			present:        true,
			entry:          matched.Entry,
			labels:         labels,
			peerAddr:       pb.peerAddr,
			peerIP:         peerIP,
			peerASN:        peerASN,
			localASN:       localASN,
			remoteRouterID: remoteRouterID,
			pathID:         pb.pathID,
			addPath:        pb.addPath,
			med:            pb.med,
			originAS:       originAS,
			hasOriginAS:    hasOriginAS,
			isEBGP:         localASN == 0 || peerASN != localASN,
			nextHop:        entryNextHopAddr(pb.fam, matched.Entry),
			seq:            pb.seq,
		})
	}
	return out
}

func (r *RIBManager) dispatchLeakSnapshot(snap leakSnapshot, hasLeak bool) {
	if !hasLeak {
		return
	}
	if r.onLeakChange != nil {
		r.onLeakChange(snap)
	} else {
		snap.release()
	}
}

// gatherLeakedCandidatesLocked appends retained cross-VRF leaked candidates
// for (fam, pfx) to candidates. Caller MUST hold r.peerMu.RLock.
func (r *RIBManager) gatherLeakedCandidatesLocked(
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
	if r.vrfLeaks == nil {
		return candidates, unresolved, unresolvedSRv6, selfExcluded
	}
	if len(r.vrfLeaks.entries) == 0 {
		return candidates, unresolved, unresolvedSRv6, selfExcluded
	}
	tables := r.vrfLeaks.byPrefix[vrfLeakPrefixKey{fam: fam, pfx: pfx}]
	if len(tables) == 0 {
		return candidates, unresolved, unresolvedSRv6, selfExcluded
	}

	tableIDs := make([]uint32, 0, len(tables))
	for tableID := range tables {
		tableIDs = append(tableIDs, tableID)
	}
	slices.Sort(tableIDs)

	var scratch Candidate
	for _, sourceTable := range tableIDs {
		leak, ok := r.vrfLeaks.entries[vrfLeakKey{sourceTable: sourceTable, fam: fam, pfx: pfx}]
		if !ok {
			continue
		}
		cloned := leak.entry.Clone()
		if cloned == nil {
			continue
		}
		retained := *cloned
		owner := leakedStoreOwner(sourceTable)
		if nh := entryNextHopAddr(fam, retained); nh.IsValid() && isSelfNextHop(selfNextHops, nh) {
			if recordSideEffects {
				selfExcluded = append(selfExcluded, unresolvedCandidate{
					owner:    owner,
					peerAddr: leak.peerAddr,
					pathID:   leak.pathID,
					addPath:  leak.addPath,
					nextHop:  nh,
				})
			}
			retained.Release()
			continue
		}

		r.extractCandidateInto(&scratch, fam, owner, leak.peerIP, leak.peerAddr, retained)
		scratch.PeerASN = leak.peerASN
		scratch.LocalASN = leak.localASN
		if !scratch.OriginatorIP.IsValid() && leak.remoteRouterID != 0 {
			id := leak.remoteRouterID
			scratch.OriginatorIP = netip.AddrFrom4([4]byte{byte(id >> 24), byte(id >> 16), byte(id >> 8), byte(id)})
		}
		scratch.PathID = leak.pathID
		scratch.AddPath = leak.addPath
		scratch.entry = retained
		scratch.leakedFromTable = sourceTable
		scratch.leakedLabels = leak.labels
		scratch.leakedSets = leak.sets

		nh := entryNextHopAddr(fam, retained)
		var nhDist igpcost.Distance
		switch {
		case !nh.IsValid():
			nhDist = igpcost.Distance{Resolved: true}
		case r.resolveSourceTableDistance != nil:
			nhDist = r.resolveSourceTableDistance(sourceTable, nh)
		default:
			nhDist = igpcost.Distance{Resolved: true}
		}
		if nhDist.Resolved {
			scratch.IGPCost = nhDist.Cost
		} else {
			scratch.IGPCost = ^uint64(0)
		}

		if requiresResolution {
			if !nhDist.Resolved {
				if recordSideEffects {
					unresolved = append(unresolved, unresolvedCandidate{
						owner:    owner,
						peerAddr: leak.peerAddr,
						pathID:   leak.pathID,
						addPath:  leak.addPath,
						nextHop:  nh,
						looped:   nhDist.RecursionLoop,
					})
				}
				retained.Release()
				continue
			}
			if retained.GetBundle().HasOtherAttrs() {
				sid := entrySRv6SID(fam, storedPath{pfx: pfx, pathID: leak.pathID, addPath: leak.addPath, byPrefix: true}, retained)
				if sid.IsValid() {
					var sidDist igpcost.Distance
					if r.resolveSourceTableDistance != nil {
						sidDist = r.resolveSourceTableDistance(sourceTable, sid)
					} else {
						sidDist = igpcost.Distance{Resolved: true}
					}
					if !sidDist.Resolved {
						if recordSideEffects {
							r.incSRv6UnresolvableExclusions(fam)
							unresolvedSRv6 = append(unresolvedSRv6, unresolvedCandidate{
								owner:    owner,
								peerAddr: leak.peerAddr,
								pathID:   leak.pathID,
								addPath:  leak.addPath,
								nextHop:  sid,
								looped:   sidDist.RecursionLoop,
							})
						}
						retained.Release()
						continue
					}
				}
			}
		}
		accepted := scratch
		candidates = append(candidates, &accepted)
	}
	return candidates, unresolved, unresolvedSRv6, selfExcluded
}

func (r *RIBManager) lookupLeakedRetained(sourceTable uint32, fam family.Family, pfx netip.Prefix) (storage.RouteEntry, bool) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	return r.vrfLeaks.getRetainedLocked(sourceTable, fam, pfx)
}

func (r *RIBManager) selectsLeakedMemberLocked(sel *selector.Selector, owner uint64, peerAddr string) bool {
	if sel == nil {
		return true
	}
	switch sel.SelectorKind() {
	case selector.KindAll:
		return true
	case selector.KindName:
		return false
	case selector.KindASN:
		sourceTable := leakedSourceTable(owner)
		if r.vrfLeaks != nil {
			for k := range r.vrfLeaks.entries {
				if k.sourceTable == sourceTable && r.vrfLeaks.entries[k].peerAddr == peerAddr {
					peerASN := r.vrfLeaks.entries[k].peerASN
					return sel.MatchesPeerAS(peerASN, peerASN != 0)
				}
			}
		}
		return false
	case selector.KindAddr, selector.KindAddrs, selector.KindGlob:
		return sel.MatchesPeerKey(peerAddr)
	default:
		return sel.MatchesPeerKey(peerAddr)
	}
}

// resolveTableDistance resolves nextHop against the Loc-RIB (or remote metric
// cache) owned by tableID. Caller holds no RIBManager locks.
func (rp *ribPlugin) resolveTableDistance(tableID uint32, nextHop netip.Addr) igpcost.Distance {
	if !nextHop.IsValid() {
		return igpcost.Distance{Resolved: true}
	}
	rp.mu.RLock()
	inst, ok := rp.tableToInstance[tableID]
	var mgr *RIBManager
	if ok {
		mgr = rp.ribs[inst]
	} else if tableID == rpc.DefaultRouteTableID {
		mgr = rp.defaultRIB
	}
	rp.mu.RUnlock()
	if mgr == nil {
		return igpcost.Distance{Resolved: false}
	}
	return mgr.igpDistance(nextHop)
}

// projectLeakChange routes one source RIB's native best-path update or
// withdrawal to every target RIBManager whose instance import config reads from
// snap.sourceInstance.
func (rp *ribPlugin) projectLeakChange(snap leakSnapshot) {
	rp.mu.RLock()
	type targetRule struct {
		mgr  *RIBManager
		rule configredist.InstanceImportRule
	}
	var targets []targetRule
	rules := rp.importBySource[snap.sourceInstance]
	for i := range rules {
		r := rules[i]
		if targetMgr := rp.ribs[normalizeInstanceName(r.TargetInstance)]; targetMgr != nil {
			targets = append(targets, targetRule{mgr: targetMgr, rule: r})
		}
	}
	rp.mu.RUnlock()

	if len(targets) == 0 {
		snap.release()
		return
	}
	if !snap.present {
		for i := range targets {
			tr := &targets[i]
			tr.mgr.applyLeakToTarget(&tr.rule, snap)
		}
		return
	}

	// Each target owns an independent clone so mutating MED on one target
	// never mutates another target's or the source's Bundle handle.
	for i := range targets {
		tr := &targets[i]
		perTarget := snap
		if i < len(targets)-1 {
			cloned := snap.entry.Clone()
			if cloned == nil {
				continue
			}
			perTarget.entry = *cloned
		}
		tr.mgr.applyLeakToTarget(&tr.rule, perTarget)
	}
}

// withdrawAllLeaksFrom removes every leaked route originating from sourceTable
// across all remaining active RIBManagers before sourceMgr tears down.
func (rp *ribPlugin) withdrawAllLeaksFrom(sourceTable uint32) {
	rp.mu.RLock()
	mgrs := make([]*RIBManager, 0, len(rp.ribs))
	for _, mgr := range rp.ribs {
		mgrs = append(mgrs, mgr)
	}
	rp.mu.RUnlock()

	for _, mgr := range mgrs {
		if mgr == nil {
			continue
		}
		if mgr.vrfLeaks == nil {
			continue
		}
		var removed []vrfLeakPrefixKey
		mgr.peerMu.Lock()
		for k := range mgr.vrfLeaks.entries {
			if k.sourceTable != sourceTable {
				continue
			}
			if mgr.vrfLeaks.removeKeyUnorderedLocked(k) {
				removed = append(removed, vrfLeakPrefixKey{fam: k.fam, pfx: k.pfx})
			}
		}
		// A withdrawal of a route the target never held left only its number.
		maps.DeleteFunc(mgr.vrfLeaks.lastSeq, func(k vrfLeakKey, _ uint64) bool {
			return k.sourceTable == sourceTable
		})
		mgr.peerMu.Unlock()
		for _, pk := range removed {
			mgr.reselectLeakedPrefix(pk.fam, pk.pfx)
		}
	}
}

// reconcileImportRules updates active cross-VRF import rules after config
// install or live reload, reconciles all target leak tables against active
// source RIBManagers, and withdraws leaks whose rules or families were removed.
func (rp *ribPlugin) reconcileImportRules(rules []configredist.InstanceImportRule) {
	bySource := make(map[string][]configredist.InstanceImportRule)
	byTarget := make(map[string][]configredist.InstanceImportRule)
	for i := range rules {
		r := &rules[i]
		bySource[r.SourceInstance] = append(bySource[r.SourceInstance], *r)
		byTarget[normalizeInstanceName(r.TargetInstance)] = append(byTarget[normalizeInstanceName(r.TargetInstance)], *r)
	}

	rp.mu.Lock()
	rp.importBySource = bySource
	rp.importByTarget = byTarget
	mgrSnapshot := make(map[string]*RIBManager, len(rp.ribs))
	maps.Copy(mgrSnapshot, rp.ribs)
	for inst, mgr := range rp.ribs {
		srcName := ni.DefaultName
		if inst != "" {
			srcName = inst
		}
		mgr.hasImporters.Store(len(bySource[srcName]) > 0)
	}
	rp.mu.Unlock()

	// Pre-collect native bests once per active source instance that at least one
	// active target imports from.
	sourceSnaps := make(map[string][]leakSnapshot)
	for srcName := range bySource {
		srcMgr := mgrSnapshot[normalizeInstanceName(srcName)]
		if srcMgr != nil {
			sourceSnaps[srcName] = srcMgr.collectNativeBestLeaks()
		}
	}
	defer func() {
		for _, snaps := range sourceSnaps {
			for i := range snaps {
				snaps[i].release()
			}
		}
	}()

	// Reconcile every target RIBManager in deterministic order.
	targetNames := make([]string, 0, len(mgrSnapshot))
	for inst := range mgrSnapshot {
		targetNames = append(targetNames, inst)
	}
	slices.Sort(targetNames)

	for _, targetInst := range targetNames {
		targetMgr := mgrSnapshot[targetInst]
		targetRules := byTarget[targetInst]
		activeRulesByTable := make(map[uint32]configredist.InstanceImportRule, len(targetRules))
		for i := range targetRules {
			rule := &targetRules[i]
			if mgrSnapshot[normalizeInstanceName(rule.SourceInstance)] != nil {
				activeRulesByTable[rule.SourceTable] = *rule
			}
		}

		var reselect []vrfLeakPrefixKey
		// 1. Remove any previously leaked entries whose source table, rule,
		//    or family is no longer configured or active.
		targetMgr.peerMu.Lock()
		for k := range targetMgr.vrfLeaks.entries {
			rule, stillActive := activeRulesByTable[k.sourceTable]
			famEnabled := false
			if stillActive {
				switch k.fam.AFI {
				case family.AFIIPv4:
					famEnabled = rule.IPv4.Enabled
				case family.AFIIPv6:
					famEnabled = rule.IPv6.Enabled
				case family.AFIL2VPN, family.AFIBGPLS:
				}
			}
			if !stillActive || !famEnabled {
				if targetMgr.vrfLeaks.removeKeyUnorderedLocked(k) {
					reselect = append(reselect, vrfLeakPrefixKey{fam: k.fam, pfx: k.pfx})
				}
			}
		}
		targetMgr.peerMu.Unlock()
		for _, pk := range reselect {
			targetMgr.reselectLeakedPrefix(pk.fam, pk.pfx)
		}

		// 2. Track keys present before applying updated rules so any route now
		//    denied by a modified filter/final is withdrawn cleanly.
		for i := range targetRules {
			rule := &targetRules[i]
			snaps := sourceSnaps[rule.SourceInstance]
			desiredKeys := make(map[vrfLeakKey]struct{}, len(snaps))
			for j := range snaps {
				s := &snaps[j]
				desiredKeys[vrfLeakKey{sourceTable: s.sourceTable, fam: s.fam, pfx: s.pfx}] = struct{}{}
				cloned := s.entry.Clone()
				if cloned == nil {
					continue
				}
				perTarget := *s
				perTarget.entry = *cloned
				targetMgr.applyLeakToTarget(rule, perTarget)
			}

			var staleWithdraw []vrfLeakPrefixKey
			targetMgr.peerMu.Lock()
			for k := range targetMgr.vrfLeaks.entries {
				if k.sourceTable != rule.SourceTable {
					continue
				}
				if _, ok := desiredKeys[k]; !ok {
					if targetMgr.vrfLeaks.removeKeyUnorderedLocked(k) {
						staleWithdraw = append(staleWithdraw, vrfLeakPrefixKey{fam: k.fam, pfx: k.pfx})
					}
				}
			}
			targetMgr.peerMu.Unlock()
			for _, pk := range staleWithdraw {
				targetMgr.reselectLeakedPrefix(pk.fam, pk.pfx)
			}
		}
	}
}
