// Design: docs/architecture/plugin/rib-storage-design.md -- non-BGP VRF L3VPN parity (in-process Loc-RIB and forked route-change)
// Design: docs/architecture/rib/unified-locrib.md -- Loc-RIB TableSet subscription and routeinstall sink parity
// RFC: standards/rfc/short/rfc4364.md -- non-BGP PE VRF import/export and loop prevention
// Related: rib_l3vpn_pe.go -- l3vpnPEController lifecycle
// Related: rib_l3vpn_import.go -- selectBestFromVPNEntries and buildImportLocRIBPath
// Related: rib_l3vpn_export.go -- exportCustomerRoute and withdrawCustomerRoute

package rib

import (
	"encoding/binary"
	"encoding/json"
	"hash/fnv"
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/replay"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
)

type nonBGPLocEvent struct {
	tableID uint32
	fam     family.Family
	pfx     netip.Prefix
}

type l3vpnPeerUpEvent struct {
	instance string
	peer     netip.Addr
}

func isNonExportableL3VPNPrefix(pfx netip.Prefix) bool {
	if !pfx.IsValid() {
		return true
	}
	addr := pfx.Addr().Unmap()
	if addr.IsLoopback() {
		return true
	}
	if addr.IsLinkLocalUnicast() {
		return true
	}
	if addr.IsMulticast() {
		return true
	}
	return addr.Is4() && addr.As4()[0] == 0
}

type nonBGPForkEntry struct {
	proto      redistevents.ProtocolID
	protoName  string
	metric     uint32
	nextHop    netip.Addr
	distance   uint8
	hasDistOvr bool
	distOvr    uint8
	sourceInst uint32
}

type nonBGPVRFState struct {
	tableID      uint32
	vrfName      string
	unsub        func()
	imported     *vpnImportStore
	installed    map[vpnPrefixKey]locrib.Path
	protoEntries map[vpnPrefixKey]map[redistevents.ProtocolID]nonBGPForkEntry
}

func newNonBGPVRFState(vcfg *l3vpnVRFConfig) *nonBGPVRFState {
	return &nonBGPVRFState{
		tableID:      vcfg.tableID,
		vrfName:      vcfg.name,
		imported:     newVPNImportStore(),
		installed:    make(map[vpnPrefixKey]locrib.Path),
		protoEntries: make(map[vpnPrefixKey]map[redistevents.ProtocolID]nonBGPForkEntry),
	}
}

// nonBGPQueueState coalesces in-process locrib.OnChange callbacks without ever
// blocking under locrib's shard lock or dropping notifications during bursts.
type nonBGPQueue struct {
	mu                sync.Mutex
	pending           map[nonBGPLocEvent]struct{}
	order             []nonBGPLocEvent
	peerUps           []l3vpnPeerUpEvent
	reevaluateExports bool
	reevaluateImports bool
	wake              chan struct{}
}

var l3vpnNonBGPQueues sync.Map

func queueForController(ctrl *l3vpnPEController) *nonBGPQueue {
	if v, ok := l3vpnNonBGPQueues.Load(ctrl); ok {
		if q, ok := v.(*nonBGPQueue); ok {
			return q
		}
	}
	q := &nonBGPQueue{
		pending: make(map[nonBGPLocEvent]struct{}),
		wake:    make(chan struct{}, 1),
	}
	actual, _ := l3vpnNonBGPQueues.LoadOrStore(ctrl, q)
	if q, ok := actual.(*nonBGPQueue); ok {
		return q
	}
	return q
}

func deleteQueueForController(ctrl *l3vpnPEController) {
	l3vpnNonBGPQueues.Delete(ctrl)
}

func (ctrl *l3vpnPEController) enqueueNonBGPLocChange(tableID uint32, fam family.Family, pfx netip.Prefix) {
	if !isL3VPNUnicastFamily(fam) {
		return
	}
	if !pfx.IsValid() {
		return
	}
	q := queueForController(ctrl)
	ev := nonBGPLocEvent{tableID: tableID, fam: fam, pfx: pfx}
	q.mu.Lock()
	if _, dup := q.pending[ev]; !dup {
		q.pending[ev] = struct{}{}
		q.order = append(q.order, ev)
	}
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (ctrl *l3vpnPEController) enqueueExportReevaluation() {
	ctrl.mu.Lock()
	ctrl.startNonBGPWorkerLocked()
	ctrl.mu.Unlock()
	q := queueForController(ctrl)
	q.mu.Lock()
	q.reevaluateExports = true
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (ctrl *l3vpnPEController) enqueueDefaultTableImportReeval() {
	q := queueForController(ctrl)
	q.mu.Lock()
	q.reevaluateImports = true
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (ctrl *l3vpnPEController) enqueuePeerUpResync(instance string, peer netip.Addr) {
	ctrl.mu.Lock()
	ctrl.startNonBGPWorkerLocked()
	ctrl.mu.Unlock()
	q := queueForController(ctrl)
	q.mu.Lock()
	q.peerUps = append(q.peerUps, l3vpnPeerUpEvent{instance: instance, peer: peer})
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (ctrl *l3vpnPEController) runNonBGPWorker() {
	defer ctrl.wg.Done()
	defer deleteQueueForController(ctrl)
	q := queueForController(ctrl)

	for {
		for {
			q.mu.Lock()
			doExports := q.reevaluateExports
			doImports := q.reevaluateImports
			peerUps := q.peerUps
			q.reevaluateExports = false
			q.reevaluateImports = false
			q.peerUps = nil
			batch := q.order
			q.order = nil
			clear(q.pending)
			q.mu.Unlock()

			if !doExports && !doImports && len(batch) == 0 && len(peerUps) == 0 {
				break
			}

			for _, ev := range batch {
				if ctrl.ctx.Err() != nil {
					return
				}
				ctrl.processNonBGPLocChange(ev.tableID, ev.fam, ev.pfx)
			}
			for _, pu := range peerUps {
				if ctrl.ctx.Err() != nil {
					return
				}
				ctrl.handlePeerUpResync(pu.instance, pu.peer)
			}
			if doExports && ctrl.ctx.Err() == nil {
				ctrl.reevaluateLocalExports()
			}
			if doImports && ctrl.ctx.Err() == nil {
				ctrl.reevaluateDefaultTableBGPVRFImports()
			}
		}

		select {
		case <-ctrl.ctx.Done():
			return
		case <-q.wake:
		}
	}
}

func isL3VPNUnicastFamily(fam family.Family) bool {
	if fam == family.IPv4Unicast {
		return true
	}
	return fam == family.IPv6Unicast
}

func (ctrl *l3vpnPEController) ensureNonBGPVRF(vcfg *l3vpnVRFConfig) {
	ctrl.mu.Lock()
	st, ok := ctrl.nonBGP[vcfg.tableID]
	if ok {
		st.vrfName = vcfg.name
	} else {
		st = newNonBGPVRFState(vcfg)
		ctrl.nonBGP[vcfg.tableID] = st
	}
	ctrl.startNonBGPWorkerLocked()
	alreadySubscribed := st.unsub != nil
	forkFactory := ctrl.forkSinkFactory
	ctrl.mu.Unlock()

	if forkFactory != nil {
		return
	}
	if tables := locrib.DefaultTables(); tables != nil {
		tbl, err := tables.Table(vcfg.tableID)
		if err != nil {
			return
		}
		if tbl == nil {
			return
		}
		if !alreadySubscribed {
			tableID := vcfg.tableID
			unsub := tbl.OnChange(func(ch locrib.Change) {
				ctrl.enqueueNonBGPLocChange(tableID, ch.Family, ch.Prefix)
			})
			ctrl.mu.Lock()
			if cur, still := ctrl.nonBGP[vcfg.tableID]; still {
				if cur.unsub == nil {
					cur.unsub = unsub
					unsub = nil
				}
			}
			ctrl.mu.Unlock()
			if unsub != nil {
				unsub()
			}
		}
		// Snapshot any pre-existing connected/static/IGP routes already in table.
		ctrl.scanLocRIBTable(vcfg.tableID, tbl, family.IPv4Unicast)
		ctrl.scanLocRIBTable(vcfg.tableID, tbl, family.IPv6Unicast)
	}
}

func (ctrl *l3vpnPEController) scanLocRIBTable(tableID uint32, tbl *locrib.RIB, fam family.Family) {
	var pfxs []netip.Prefix
	tbl.Iterate(fam, func(pfx netip.Prefix, _ locrib.PathGroup) bool {
		pfxs = append(pfxs, pfx)
		return true
	})
	for _, pfx := range pfxs {
		ctrl.processNonBGPLocChange(tableID, fam, pfx)
	}
}

// teardownNonBGPVRF forgets a non-BGP VRF and withdraws the VPN routes it
// imported. The engine has the withdrawals when it returns, also while a batch is
// open: the RIB that takes the VRF over installs the same routes through a sink of
// its own, and nothing orders two sinks.
func (ctrl *l3vpnPEController) teardownNonBGPVRF(tableID uint32) {
	ctrl.mu.Lock()
	st, ok := ctrl.nonBGP[tableID]
	if ok {
		delete(ctrl.nonBGP, tableID)
	}
	sink := ctrl.forkSinks[tableID]
	delete(ctrl.forkSinks, tableID)
	ctrl.mu.Unlock()

	if !ok {
		return
	}
	if st.unsub != nil {
		st.unsub()
	}

	installedKeys := make([]vpnPrefixKey, 0, len(st.installed))
	for pk := range st.installed {
		installedKeys = append(installedKeys, pk)
	}
	entries := st.imported.clearLocked()
	for i := range entries {
		entries[i].entry.Release()
	}
	for _, pk := range installedKeys {
		ctrl.applyNonBGPLocInstall(tableID, sink, pk.fam, pk.pfx, locrib.Path{}, false)
	}
	if sink != nil {
		sink.Flush()
	}
}

func (ctrl *l3vpnPEController) processNonBGPLocChange(tableID uint32, fam family.Family, pfx netip.Prefix) {
	if !isL3VPNUnicastFamily(fam) {
		return
	}
	if isNonExportableL3VPNPrefix(pfx) {
		return
	}
	vcfg, ok := ctrl.lookupVRFByTable(tableID)
	if !ok {
		return
	}
	if vcfg.hasBGP {
		return
	}
	tables := locrib.DefaultTables()
	if tables == nil {
		return
	}
	tbl, err := tables.Table(tableID)
	if err != nil {
		return
	}
	if tbl == nil {
		return
	}

	best, hasBest := tbl.Best(fam, pfx)
	if !hasBest {
		ctrl.withdrawCustomerRoute(vcfg.name, fam, pfx)
		return
	}
	if isNonExportableLocRIBPath(best) {
		ctrl.withdrawCustomerRoute(vcfg.name, fam, pfx)
		return
	}

	entry, err := buildSyntheticLocalEntry(best.Metric, best.NextHop)
	if err != nil {
		// What is exported names the metric and the next hop of the older route.
		ctrl.withdrawCustomerRoute(vcfg.name, fam, pfx)
		ctrl.reportDerivedRefused(derivedVPN, vcfg.name, fam, pfx.String(), err)
		return
	}
	defer entry.Release()

	key := localCustomerKey{vrfName: vcfg.name, fam: fam, pfx: pfx}
	if cloned := entry.Clone(); cloned != nil {
		ctrl.recordLocalBest(key, *cloned, false)
	}
	ctrl.exportCustomerRoute(vcfg.name, fam, pfx, &entry, false)
}

func isNonExportableLocRIBPath(p locrib.Path) bool {
	if p.NextHopTableID != 0 {
		// Prevent multi-hop re-export of leaked or imported VPN routes.
		return true
	}
	if p.Instance == vpnLocRIBInstance {
		return true
	}
	if p.Source == bgpProtocolID {
		return true
	}
	if vrfLeakID, ok := redistevents.ProtocolIDOf(redistevents.VRFLeakProtocolName); ok {
		if p.Source == vrfLeakID {
			return true
		}
	}
	return false
}

func buildSyntheticLocalEntry(metric uint32, nh netip.Addr) (storage.RouteEntry, error) {
	// Each attribute is its flags, its type, a length of one octet and the value.
	var block [3 + 1 + 3 + 16 + 3 + 4]byte
	wire := append(block[:0], 0x40, byte(attribute.AttrOrigin), 1, byte(attribute.OriginIGP))
	if nh.IsValid() {
		if nh.Is4() {
			a := nh.As4()
			wire = append(wire, 0x40, byte(attribute.AttrNextHop), byte(len(a)))
			wire = append(wire, a[:]...)
		} else {
			a := nh.As16()
			wire = append(wire, 0x40, byte(attribute.AttrNextHop), byte(len(a)))
			wire = append(wire, a[:]...)
		}
	}
	if metric != 0 {
		wire = append(wire, 0x80, byte(attribute.AttrMED), 4)
		wire = binary.BigEndian.AppendUint32(wire, metric)
	}
	entry, err := storage.ParseAttributes(wire)
	if err != nil {
		return storage.RouteEntry{}, err
	}
	if wireBytes, err := entry.ToWireBytes(); err == nil {
		h := fnv.New64a()
		_, _ = h.Write(wireBytes)
		entry.AttrFingerprint = h.Sum64()
		entry.AttrLen = uint32(len(wireBytes))
	}
	return entry, nil
}

func (ctrl *l3vpnPEController) installNonBGPImportedRoute(vcfg *l3vpnVRFConfig, item vpnImportEntry) {
	pk := vpnPrefixKey{fam: item.key.fam, pfx: item.key.pfx}

	ctrl.mu.Lock()
	st, ok := ctrl.nonBGP[vcfg.tableID]
	if !ok {
		st = newNonBGPVRFState(vcfg)
		ctrl.nonBGP[vcfg.tableID] = st
	}
	oldEntry, stale := st.imported.upsertLocked(item)
	var items []vpnImportEntry
	if !stale {
		items = st.imported.holdPrefixLocked(pk)
	}
	ctrl.mu.Unlock()

	if oldEntry != nil {
		oldEntry.Release()
	}
	if stale {
		item.entry.Release()
		return
	}

	incL3VPNImported()
	ctrl.reconcileNonBGPImportedPrefix(vcfg.tableID, pk, items)
}

func (ctrl *l3vpnPEController) removeNonBGPImportedRoute(vcfg *l3vpnVRFConfig, key vpnImportKey) {
	pk := vpnPrefixKey{fam: key.fam, pfx: key.pfx}

	ctrl.mu.Lock()
	st, ok := ctrl.nonBGP[vcfg.tableID]
	if !ok {
		ctrl.mu.Unlock()
		return
	}
	oldEntry, removed := st.imported.deleteLocked(key)
	var items []vpnImportEntry
	if removed {
		items = st.imported.holdPrefixLocked(pk)
	}
	ctrl.mu.Unlock()

	if oldEntry != nil {
		oldEntry.Release()
	}
	if !removed {
		return
	}
	ctrl.reconcileNonBGPImportedPrefix(vcfg.tableID, pk, items)
}

// holdPrefixLocked returns the routes imported for pk, each with a reference of its
// own, so that they can be judged without the lock: another import can release the
// stored ones meanwhile. The caller MUST release each of them.
func (s *vpnImportStore) holdPrefixLocked(pk vpnPrefixKey) []vpnImportEntry {
	var items []vpnImportEntry
	for _, k := range s.byPrefix[pk] {
		item, exists := s.byKey[k]
		if !exists {
			continue
		}
		held := item.entry.Clone()
		if held == nil {
			continue // its attributes cannot be held, so they cannot be judged
		}
		item.entry = *held
		items = append(items, item)
	}
	return items
}

// reconcileNonBGPImportedPrefix installs the best of items for pk, or removes pk
// when there is none. It releases items, which holdPrefixLocked gave.
func (ctrl *l3vpnPEController) reconcileNonBGPImportedPrefix(tableID uint32, pk vpnPrefixKey, items []vpnImportEntry) {
	defer func() {
		for i := range items {
			items[i].entry.Release()
		}
	}()
	sink, _, _ := ctrl.ensureForkSink(tableID)

	if len(items) == 0 {
		ctrl.mu.Lock()
		if st, ok := ctrl.nonBGP[tableID]; ok {
			delete(st.installed, pk)
		}
		ctrl.mu.Unlock()
		ctrl.applyNonBGPLocInstall(tableID, sink, pk.fam, pk.pfx, locrib.Path{}, false)
		return
	}

	winner, ok := selectBestFromVPNEntries(items)
	if !ok {
		return
	}
	path := buildImportLocRIBPath(winner)

	ctrl.mu.Lock()
	if st, ok := ctrl.nonBGP[tableID]; ok {
		prev, existed := st.installed[pk]
		if existed && prev.Equal(path) {
			ctrl.mu.Unlock()
			return
		}
		st.installed[pk] = path
	}
	ctrl.mu.Unlock()

	ctrl.applyNonBGPLocInstall(tableID, sink, pk.fam, pk.pfx, path, true)
}

func (ctrl *l3vpnPEController) ensureForkSink(tableID uint32) (*routeinstall.Sink, bool, error) {
	ctrl.mu.Lock()
	factory := ctrl.forkSinkFactory
	if factory == nil && locrib.DefaultTables() != nil {
		ctrl.mu.Unlock()
		return nil, false, nil
	}
	if sink, ok := ctrl.forkSinks[tableID]; ok {
		ctrl.mu.Unlock()
		return sink, true, nil
	}
	var client routeinstall.Client
	if ctrl.rp != nil {
		if ctrl.rp.plugin != nil {
			client = &routeClient{ctx: ctrl.ctx, plugin: ctrl.rp.plugin, table: tableID, failure: &ctrl.rp.feedFailure}
		}
	}
	ctrl.mu.Unlock()

	var sink *routeinstall.Sink
	var err error
	if factory != nil {
		sink, err = factory(tableID)
		if err != nil {
			return nil, false, err
		}
	} else if client != nil {
		sink = routeinstall.NewForTable(ctrl.ctx, client, tableID)
	}
	if sink == nil {
		return nil, false, nil
	}

	ctrl.mu.Lock()
	if existing, ok := ctrl.forkSinks[tableID]; ok {
		ctrl.mu.Unlock()
		return existing, true, nil
	}
	ctrl.forkSinks[tableID] = sink
	ctrl.mu.Unlock()
	return sink, true, nil
}

func (ctrl *l3vpnPEController) applyNonBGPLocInstall(tableID uint32, sink *routeinstall.Sink, fam family.Family, pfx netip.Prefix, path locrib.Path, insert bool) {
	if sink != nil {
		if insert {
			sink.InsertForward(fam, pfx, path)
		} else {
			sink.Remove(fam, pfx, bgpProtocolID, vpnLocRIBInstance)
		}
		if ctrl.rp != nil && ctrl.rp.forkBatches.hold(forkedSinkSender{sink: sink}) {
			return // The batch that imports the route sends it with the others.
		}
		sink.Flush()
		return
	}
	if tables := locrib.DefaultTables(); tables != nil {
		tbl, err := tables.Table(tableID)
		if err != nil {
			return
		}
		if tbl == nil {
			return
		}
		if insert {
			tbl.InsertForward(fam, pfx, path, nil)
		} else {
			tbl.Remove(fam, pfx, bgpProtocolID, vpnLocRIBInstance)
		}
	}
}

// applyNonBGPRouteBatch consumes a forked `(proto, route-change)` batch for
// non-BGP customer VRFs, selecting the lowest-AD/metric native route and
// exporting it to VPNv4/VPNv6 and same-PE VRFs while ignoring leaked routes.
func (ctrl *l3vpnPEController) applyNonBGPRouteBatch(batch *redistevents.RouteChangeBatch) {
	if batch == nil {
		return
	}
	fam := family.Family{AFI: family.AFI(batch.AFI), SAFI: family.SAFI(batch.SAFI)}
	if !isL3VPNUnicastFamily(fam) {
		return
	}
	protoName := redistevents.ProtocolName(batch.Protocol)
	if protoName == "" {
		return
	}
	if batch.Protocol == bgpProtocolID {
		return
	}
	if protoName == redistevents.VRFLeakProtocolName {
		return
	}

	type changedKey struct {
		tableID uint32
		vrfName string
		pfx     netip.Prefix
	}
	var changed []changedKey
	changedSet := make(map[changedKey]struct{})

	for i := range batch.Entries {
		e := &batch.Entries[i]
		if e.Table == 0 {
			continue
		}
		if e.Table == ni.DefaultTableID {
			continue
		}
		if !e.Prefix.IsValid() {
			continue
		}
		if isNonExportableL3VPNPrefix(e.Prefix) {
			continue
		}
		vcfg, ok := ctrl.lookupVRFByTable(e.Table)
		if !ok {
			continue
		}
		if vcfg.hasBGP {
			continue
		}

		pk := vpnPrefixKey{fam: fam, pfx: e.Prefix}
		remove := e.Action == redistevents.ActionRemove
		if e.NextHopTableID != 0 {
			// Suppress multi-hop export of routes imported/leaked from another table.
			remove = true
		}

		ctrl.mu.Lock()
		st, ok := ctrl.nonBGP[e.Table]
		if !ok {
			st = newNonBGPVRFState(&vcfg)
			ctrl.nonBGP[e.Table] = st
		}
		byProto := st.protoEntries[pk]
		if remove {
			if byProto != nil {
				delete(byProto, batch.Protocol)
				if len(byProto) == 0 {
					delete(st.protoEntries, pk)
				}
			}
		} else {
			if byProto == nil {
				byProto = make(map[redistevents.ProtocolID]nonBGPForkEntry)
				st.protoEntries[pk] = byProto
			}
			byProto[batch.Protocol] = nonBGPForkEntry{
				proto:      batch.Protocol,
				protoName:  protoName,
				metric:     e.Metric,
				nextHop:    e.NextHop,
				distance:   ctrl.resolveAdminDistanceLocked(protoName, e.HasDistanceOverride, e.DistanceOverride),
				hasDistOvr: e.HasDistanceOverride,
				distOvr:    e.DistanceOverride,
				sourceInst: e.SourceInstance,
			}
		}
		ctrl.mu.Unlock()

		ck := changedKey{tableID: e.Table, vrfName: vcfg.name, pfx: e.Prefix}
		if _, seen := changedSet[ck]; !seen {
			changedSet[ck] = struct{}{}
			changed = append(changed, ck)
		}
	}

	for _, ck := range changed {
		ctrl.reconcileForkedNonBGPPrefix(ck.tableID, ck.vrfName, fam, ck.pfx)
	}
}

func (ctrl *l3vpnPEController) resolveAdminDistanceLocked(protoName string, hasOvr bool, ovr uint8) uint8 {
	if hasOvr {
		return ovr
	}
	if d, ok := ctrl.distances[protoName]; ok {
		return d
	}
	return 255
}

func (ctrl *l3vpnPEController) reconcileForkedNonBGPPrefix(tableID uint32, vrfName string, fam family.Family, pfx netip.Prefix) {
	pk := vpnPrefixKey{fam: fam, pfx: pfx}

	ctrl.mu.Lock()
	st, ok := ctrl.nonBGP[tableID]
	var winner nonBGPForkEntry
	haveWinner := false
	if ok {
		for _, cand := range st.protoEntries[pk] {
			if !haveWinner {
				winner = cand
				haveWinner = true
				continue
			}
			if cand.distance < winner.distance {
				winner = cand
				continue
			}
			if cand.distance == winner.distance && cand.metric < winner.metric {
				winner = cand
				continue
			}
			if cand.distance == winner.distance && cand.metric == winner.metric && cand.proto < winner.proto {
				winner = cand
			}
		}
	}
	ctrl.mu.Unlock()

	if !haveWinner {
		ctrl.withdrawCustomerRoute(vrfName, fam, pfx)
		return
	}

	entry, err := buildSyntheticLocalEntry(winner.metric, winner.nextHop)
	if err != nil {
		// What is exported names the metric and the next hop of the older route.
		ctrl.withdrawCustomerRoute(vrfName, fam, pfx)
		ctrl.reportDerivedRefused(derivedVPN, vrfName, fam, pfx.String(), err)
		return
	}
	defer entry.Release()

	key := localCustomerKey{vrfName: vrfName, fam: fam, pfx: pfx}
	if cloned := entry.Clone(); cloned != nil {
		ctrl.recordLocalBest(key, *cloned, false)
	}
	ctrl.exportCustomerRoute(vrfName, fam, pfx, &entry, false)
}

func (ctrl *l3vpnPEController) requestNonBGPRedistReplay() {
	if ctrl.rp == nil {
		return
	}
	if ctrl.rp.plugin == nil {
		return
	}
	req := replay.Request{ReplayID: replay.Broadcast}
	raw, err := json.Marshal(req)
	if err != nil {
		return
	}
	_, _ = ctrl.rp.plugin.EmitEvent(ctrl.ctx, redistevents.ReplayNamespace, redistevents.ReplayRequestEventType, "", "", string(raw))
}
