// Design: docs/architecture/wire/ospf.md -- OSPF Segment Routing Adj-SID lifecycle.
// srAdjManager drives the Adjacency-SID lifecycle off the neighbor Full<->non-Full
// transition (the AF-neutral onFull/onLost seam, a subset of "2-Way or higher"): a
// label is allocated from the SRLB when a neighbor reaches Full, stored so the
// Extended Link LSA advertises the Adj-SID/LAN-Adj-SID sub-TLV, and a pop/forward
// mpls-fib entry is installed toward that neighbor; the label is freed and the entry
// withdrawn when the neighbor leaves Full (RFC 8665 §7.4.1 / RFC 8666 §8.4.1). A config
// reload that changes the SRLB withdraws and reallocates them (reconcileSRAdjacencies).
// RFC: standards/rfc/short/rfc8665.md (§6.1 Adj-SID, §7.4.1 withdraw); standards/rfc/short/rfc8666.md (§7, §8.4.1)

package ospf

import (
	"maps"
	"net/netip"
	"slices"
	"sync"

	ospfneighbor "github.com/ze-software/ze/internal/plugins/ospf/neighbor"
	"github.com/ze-software/ze/internal/plugins/ospf/sr"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// srAdjKey identifies one adjacency for Adj-SID tracking.
type srAdjKey struct {
	iface  string
	router types.RouterID
}

// srAdjRecord is the SRLB label + link data allocated for one adjacency (kept so the
// exact allocation can be freed and its store entry cleared on withdraw). adj is the
// full decoded Adj-SID (flags/weight/neighbor) the OSPFv3 E-Router-LSA advertises. nh is
// the next hop of its label entry.
type srAdjRecord struct {
	label    uint32
	linkData [4]byte
	adj      sr.AdjSID
	nh       netip.Addr
}

// srAdjManager owns the SRLB allocator, the Adj-SID store, and the mpls-fib pop
// entries for one address family. Its lock serializes neighbor lifecycle changes
// with maintenance-worker origination and SPF adjacency-label lookups.
type srAdjManager struct {
	mu    sync.RWMutex
	alloc *sr.LabelAllocator
	// srlb is the block alloc was seeded from, empty while there is none.
	srlb   []sr.LabelRange
	fib    *srFIB
	store  *srWireStore
	self   types.RouterID
	labels map[srAdjKey]srAdjRecord
}

// neighborFull allocates an Adj-SID for a neighbor that reached Full and installs its
// pop/forward entry. lan marks a broadcast/NBMA adjacency (a LAN-Adj-SID carrying the
// neighbor ID). It returns false when SR is disabled (nil allocator), the SRLB is
// exhausted, or the adjacency already has an Adj-SID (idempotent).
func (m *srAdjManager) neighborFull(iface string, router types.RouterID, linkData [4]byte, nh netip.Addr, lan bool, neighborID [4]byte) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.alloc == nil {
		return false
	}
	key := srAdjKey{iface: iface, router: router}
	if _, exists := m.labels[key]; exists {
		return false
	}
	label, ok := m.alloc.Allocate()
	if !ok {
		return false
	}
	adj := sr.AdjSID{
		Flags:      sr.AdjSIDFlags{V: true, L: true}, // local label form (V=1/L=1)
		Weight:     0,
		Label:      label,
		IsLabel:    true,
		IsLAN:      lan,
		NeighborID: neighborID,
	}
	// Complete the install emission before either origination reader can see
	// the label. The wire store has its own readers outside this manager's lock.
	m.fib.installAdjSID(label, nh)
	m.store.setAdj(m.self, linkData, adj)
	m.labels[key] = srAdjRecord{label: label, linkData: linkData, adj: adj, nh: nh}
	return true
}

// nextHops copies the next hop of the label entry each adjacency holds.
func (m *srAdjManager) nextHops() map[srAdjKey]netip.Addr {
	m.mu.RLock()
	defer m.mu.RUnlock()
	held := make(map[srAdjKey]netip.Addr, len(m.labels))
	for key, rec := range m.labels {
		held[key] = rec.nh
	}
	return held
}

// adjFor returns the Adj-SID allocated for one adjacency (interface + neighbor Router
// ID), for OSPFv3 E-Router-LSA origination on the maintenance worker.
func (m *srAdjManager) adjFor(iface string, router types.RouterID) (sr.AdjSID, bool) {
	if m == nil {
		return sr.AdjSID{}, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.labels[srAdjKey{iface: iface, router: router}]
	if !ok {
		return sr.AdjSID{}, false
	}
	return rec.adj, true
}

// neighborLost withdraws and frees the Adj-SID for a neighbor that left Full. It is a
// no-op when the adjacency has no Adj-SID.
func (m *srAdjManager) neighborLost(iface string, router types.RouterID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := srAdjKey{iface: iface, router: router}
	rec, ok := m.labels[key]
	if !ok {
		return false
	}
	delete(m.labels, key)
	m.store.clearAdj(m.self, rec.linkData)
	m.fib.withdrawAdjSID(rec.label)
	if m.alloc != nil {
		m.alloc.Free(rec.label)
	}
	return true
}

// inUse reports how many Adj-SID labels are currently allocated (metrics).
func (m *srAdjManager) inUse() int {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.labels)
}

// ensureAlloc seeds the SRLB allocator on first use (SR enabled with an SRLB range).
func (m *srAdjManager) ensureAlloc(self types.RouterID, srlb []sr.LabelRange) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.self = self
	if m.alloc == nil && len(srlb) > 0 {
		m.alloc = sr.NewLabelAllocator(srlb)
		m.srlb = slices.Clone(srlb)
	}
}

// retireBlock withdraws every Adj-SID and forgets the allocator when self or srlb is not
// the Router ID and block they were allocated under, so the next ensureAlloc seeds from
// the new block. An empty srlb retires them all. It reports whether a label was withdrawn.
func (m *srAdjManager) retireBlock(self types.RouterID, srlb []sr.LabelRange) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.self == self && slices.Equal(m.srlb, srlb) {
		return false
	}
	withdrawn := len(m.labels) > 0
	for key, rec := range m.labels {
		delete(m.labels, key)
		m.store.clearAdj(m.self, rec.linkData)
		m.fib.withdrawAdjSID(rec.label)
	}
	m.alloc = nil
	m.srlb = nil
	return withdrawn
}

// leaveInstalled takes every Adj-SID out of the store and keeps its label entry. The engine
// stops for a graceful restart: it advertises nothing more, and the store outlives it when
// the plugin alone restarts.
func (m *srAdjManager) leaveInstalled() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for key, rec := range m.labels {
		delete(m.labels, key)
		m.store.clearAdj(m.self, rec.linkData)
	}
}

// srAdjNeighborFull bridges a neighbor reaching Full to the Adj-SID lifecycle for both
// address families (RFC 8665 §7.4.1 IPv4, RFC 8666 §8.4.1 IPv6). It allocates an SRLB
// label, installs the pop/forward entry toward the neighbor, and re-originates the AF
// link carrier LSA (the OSPFv2 Extended Link LSA or the OSPFv3 E-Router-LSA) so the
// Adj-SID sub-TLV is advertised. The only per-AF difference is the link-data key: IPv4
// uses the interface address (the RFC 2328 Link Data), IPv6 the neighbor Router ID (the
// OSPFv3 Adj-SID is keyed by adjacency, read back through srAdj.adjFor at origination).
func (e *engine) srAdjNeighborFull(snap ospfneighbor.Snapshot) {
	router, err := types.ParseRouterID(snap.RouterID)
	if err != nil {
		return
	}
	e.srAllocateAdjSID(snap.Interface, router)
}

// srAllocateAdjSID gives the adjacency with router on iface its Adj-SID, when this router
// has an SRLB to take one from and the adjacency holds none yet.
func (e *engine) srAllocateAdjSID(iface string, router types.RouterID) {
	if e.srAdj == nil {
		return
	}
	// The network still uses the Adj-SIDs this router advertised before a graceful restart,
	// and their entries are still installed. Neighbors reach Full again in any order, so a
	// label allocated now could replace another neighbor's entry. endRestart allocates them.
	//
	// RFC 3623 Section 2: "the restarting router does *not* install OSPF routes into the
	// system's forwarding table(s) and relies on the forwarding entries that it installed
	// prior to the restart."
	if e.gr.inRestart() {
		return
	}
	e.mu.Lock()
	self := e.cfg.RouterID
	e.mu.Unlock()
	cfg, ok := srWire.get(self)
	if !ok || !cfg.Enabled || len(cfg.SRLB) == 0 {
		return
	}
	nh, ok := e.neighbors.NeighborAddress(iface, router)
	if !ok {
		return
	}
	linkData := interfaceIPv4Address(iface)
	if e.dispatch != nil && e.dispatch.codec.IsV6() {
		linkData = [4]byte(router)
	}
	nh = srScopedNextHop(nh, iface)
	e.srAdj.ensureAlloc(self, cfg.SRLB)
	if !e.srAdj.neighborFull(iface, router, linkData, nh, false, [4]byte(router)) {
		return
	}
	// The neighbor can leave Full after the caller read its state and before the allocation.
	// Its loss found no Adj-SID to withdraw then, so the new one is withdrawn here.
	//
	// RFC 8665 Section 7.4.1 / RFC 8666 Section 8.4.1: "If the adjacency transitions to a
	// state lower than 2-Way, then the Adj-SID Advertisement MUST be withdrawn from the
	// area."
	if !e.hasFullNeighbor(iface, router) {
		e.srAdj.neighborLost(iface, router)
	}
	srMetrics.Load().updateFromConfig(e.srAF(), cfg, e.srAdj.inUse())
	e.originateSelfLSAsDeferred()
}

// reconcileSRAdjacencies brings the Adj-SIDs in line with the Segment Routing config a
// reload installed: those of a removed or changed SRLB are withdrawn, and every neighbor
// already Full gets one from the current SRLB, as a neighbor reaching Full later does. The
// exit from a graceful restart calls it for the neighbors that reached Full during it.
func (e *engine) reconcileSRAdjacencies() {
	if e.srAdj == nil {
		return
	}
	if e.neighbors == nil {
		return
	}
	e.mu.Lock()
	self := e.cfg.RouterID
	names := slices.Collect(maps.Keys(e.running))
	e.mu.Unlock()
	// A router with no Segment Routing config has no SRLB, which retires every label.
	cfg, _ := srWire.get(self)
	if e.srAdj.retireBlock(self, cfg.SRLB) {
		srMetrics.Load().updateFromConfig(e.srAF(), cfg, e.srAdj.inUse())
	}
	for _, name := range names {
		for _, nbr := range e.neighbors.FloodNeighbors(name) {
			if nbr.State == neighborStateFull {
				e.srAllocateAdjSID(name, nbr.RouterID)
			}
		}
	}
}

// releaseSRLabels withdraws the label entries of a stopping engine: its transit and own
// Prefix-SIDs and its Adj-SIDs. shutdown calls it once every worker has returned; an SPF
// run an operator command started can still be in progress, and installs nothing after it. A
// graceful restart keeps the entries, as it keeps the IP routes: this function withdraws
// none, and srAdjNeighborLost has kept the Adj-SIDs of the neighbors the stop took down.
//
// RFC 3623 Section 2.1: "Router X must ensure that its forwarding table(s) is/are
// up-to-date and will remain in place across the restart."
func (e *engine) releaseSRLabels() {
	if e.gr.suppressInstall() {
		if e.srAdj != nil {
			e.srAdj.leaveInstalled()
		}
		return
	}
	if e.srInstaller != nil {
		e.srInstaller.release()
	}
	if e.srAdj == nil {
		return
	}
	e.srAdj.fib.release()
	e.mu.Lock()
	self := e.cfg.RouterID
	e.mu.Unlock()
	e.srAdj.retireBlock(self, nil)
}

// srWithdrawKeptAdjSIDs withdraws each Adj-SID srAdjNeighborLost kept for a graceful restart
// that did not take place, or is prepared again: its neighbor is no longer Full, or is Full
// again at an address the label entry does not name. grSettleAdjacencies calls it once losses
// withdraw again, so a loss is seen here or withdrawn there.
//
// RFC 8665 Section 7.4.1 / RFC 8666 Section 8.4.1: "If the adjacency transitions to a
// state lower than 2-Way, then the Adj-SID Advertisement MUST be withdrawn from the
// area."
func (e *engine) srWithdrawKeptAdjSIDs() {
	if e.srAdj == nil {
		return
	}
	if e.neighbors == nil {
		return
	}
	withdrawn := false
	for key, nh := range e.srAdj.nextHops() {
		if e.hasFullNeighbor(key.iface, key.router) {
			now, known := e.neighbors.NeighborAddress(key.iface, key.router)
			if known && srScopedNextHop(now, key.iface) == nh {
				continue
			}
		}
		if e.srAdj.neighborLost(key.iface, key.router) {
			withdrawn = true
		}
	}
	if withdrawn {
		e.srReportAdjSIDs()
	}
}

// srReportAdjSIDs brings the Adj-SID metrics in line after a withdrawal. It reads the Router
// ID from the manager, because its caller can hold e.mu.
func (e *engine) srReportAdjSIDs() {
	e.srAdj.mu.RLock()
	self := e.srAdj.self
	e.srAdj.mu.RUnlock()
	if cfg, ok := srWire.get(self); ok {
		srMetrics.Load().updateFromConfig(e.srAF(), cfg, e.srAdj.inUse())
	}
}

// srAdjNeighborLost withdraws the Adj-SID for a neighbor that left Full, except while the
// engine stops for a graceful restart, or has prepared one: srWithdrawKeptAdjSIDs withdraws it
// later when the restart does not take place.
func (e *engine) srAdjNeighborLost(snap ospfneighbor.Snapshot) {
	if e.srAdj == nil {
		return
	}
	// The stop closes every interface, which takes each neighbor out of Full. The neighbors
	// keep this router's LSAs across the restart, so labelled packets still arrive.
	//
	// RFC 3623 Section 2.1: "Router X must ensure that its forwarding table(s) is/are
	// up-to-date and will remain in place across the restart."
	if e.gr.stoppingGracefully() {
		return
	}
	router, err := types.ParseRouterID(snap.RouterID)
	if err != nil {
		return
	}
	if e.srAdj.neighborLost(snap.Interface, router) {
		// Interface-down can call this hook while holding e.mu.
		e.srReportAdjSIDs()
		e.originateSelfLSAsDeferred()
	}
}
