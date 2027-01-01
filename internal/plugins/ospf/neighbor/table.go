// Design: docs/architecture/ospf/ospf-6-neighbor-nsm.md -- per-interface OSPFv2 neighbor table
// The IS-IS adjacency table uses the same snapshot and bounded-table pattern.

package neighbor

import (
	"net/netip"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

type tableKey struct {
	iface  string
	router types.RouterID
}

type eventEmission struct {
	up   bool
	down bool
	snap Snapshot
}

type LSDB interface {
	Lookup(types.AreaID, types.LSAKey) (packet.LSAHeader, bool)
	LookupLSA(types.AreaID, types.LSAKey) (packet.LSA, bool)
	Install(types.AreaID, packet.LSA) bool
	Summary(types.AreaID) []packet.LSAHeader
}

type linkScopeLSDB interface {
	LookupLink(string, types.LSAKey) (packet.LSAHeader, bool)
	LookupLinkLSA(string, types.LSAKey) (packet.LSA, bool)
	LinkLSAs(string) []packet.LSA
}

// retransmitLSDB is the database that owns the neighbors' Link state retransmission lists, and
// that knows when each of its LSAs last left in a Link State Update.
type retransmitLSDB interface {
	QueueDatabaseCopy(string, types.AreaID, types.RouterID, types.LSAKey) bool
	NoteUpdateSent(string, types.AreaID, []packet.LSA)
}

type neighborGaugeKey struct {
	area  string
	iface string
	state string
}

type Table struct {
	mu        sync.RWMutex
	cfg       map[string]InterfaceConfig
	neighbors map[tableKey]*Neighbor
	metrics   Metrics
	seenNbrs  map[neighborGaugeKey]struct{}
	seenFull  map[string]struct{}
	sink      EventSink
	sender    Sender
	encoder   Encoder
	lsdb      LSDB
	helped    HelpedLookup
	now       func() time.Time
}

// HelpedNeighbor is what this router knew of a neighbor when it began to help it through a
// graceful restart (RFC 3623 Section 3): the address it is reached at and, for OSPFv3, its
// Interface ID, which the neighbor keeps across the restart (RFC 5187 Section 3.2).
type HelpedNeighbor struct {
	Address     netip.Addr
	InterfaceID uint32
}

// HelpedLookup returns the neighbor this router helps on an interface, and false when it
// helps none there with that Router ID. The table calls it while it holds its own lock, so
// the function MUST NOT call the table, nor wait for a lock a caller of the table holds.
type HelpedLookup func(interfaceName string, id types.RouterID) (HelpedNeighbor, bool)

func NewTable(m Metrics) *Table {
	if m.Neighbors == nil || m.AdjacenciesFull == nil || m.NSMEvents == nil {
		m = NopMetrics()
	}
	return &Table{
		cfg:       make(map[string]InterfaceConfig),
		neighbors: make(map[tableKey]*Neighbor),
		metrics:   m,
		seenNbrs:  make(map[neighborGaugeKey]struct{}),
		seenFull:  make(map[string]struct{}),
		encoder:   v4Encoder{},
		now:       time.Now,
	}
}

// SetEncoder installs the address-family packet encoder. The engine calls this for
// an OSPFv3 family; a table left untouched encodes OSPFv2 (the default).
func (t *Table) SetEncoder(e Encoder) {
	if e == nil {
		return
	}
	t.mu.Lock()
	t.encoder = e
	t.mu.Unlock()
}

func (t *Table) SetEventSink(s EventSink) {
	t.mu.Lock()
	t.sink = s
	t.mu.Unlock()
}

func (t *Table) SetSender(s Sender) {
	t.mu.Lock()
	t.sender = s
	t.mu.Unlock()
}

func (t *Table) SetLSDB(db LSDB) {
	t.mu.Lock()
	t.lsdb = db
	t.mu.Unlock()
}

// SetHelped installs the lookup of the neighbors this router helps restart. Without one, a
// neighbor that is not Full has a next hop on a broadcast or NBMA link only (NextHopOnLink).
func (t *Table) SetHelped(fn HelpedLookup) {
	t.mu.Lock()
	t.helped = fn
	t.mu.Unlock()
}

func (t *Table) ConfigureInterface(cfg InterfaceConfig) {
	t.mu.Lock()
	t.cfg[cfg.Name] = cfg
	t.mu.Unlock()
}

// HasInterface reports whether interfaceName is configured: ConfigureInterface named it and
// DeleteInterface has not removed it since.
func (t *Table) HasInterface(interfaceName string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.cfg[interfaceName]
	return ok
}

func (t *Table) DeleteInterface(name string) {
	t.mu.Lock()
	for k, n := range t.neighbors {
		if k.iface != name {
			continue
		}
		t.setStateLocked(n, stateDown)
		delete(t.neighbors, k)
	}
	delete(t.cfg, name)
	t.mu.Unlock()
}

func (t *Table) Hello(in HelloInput) string {
	emit, reason := t.hello(in)
	t.emit(emit)
	return reason
}

func (t *Table) hello(in HelloInput) (eventEmission, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	cfg := t.interfaceConfigLocked(in)
	if cfg.Name == "" {
		return eventEmission{}, reasonInterface
	}
	if in.NeighborID == cfg.RouterID {
		return eventEmission{}, "own-router-id"
	}
	t.recordEventLocked("hello-received")
	n, ok := t.lookupLocked(cfg.Name, in.NeighborID)
	if !ok {
		if t.countLocked(cfg.Name) >= maxNeighbors {
			t.reapDownLocked()
		}
		if t.countLocked(cfg.Name) >= maxNeighbors {
			return eventEmission{}, "neighbor-limit"
		}
		n = newNeighbor(cfg, in.NeighborID)
		t.neighbors[tableKey{iface: cfg.Name, router: in.NeighborID}] = n
	}
	n.AreaID = cfg.AreaID
	n.Address = in.Address
	n.Priority = in.Priority
	n.InterfaceID = in.InterfaceID
	n.DeclaredDR = in.DeclaredDR
	n.DeclaredBDR = in.DeclaredBDR
	n.LastSeen = in.Now
	if in.Now.IsZero() {
		n.LastSeen = t.now()
	}
	if cfg.DeadInterval > 0 {
		n.InactivityDeadline = n.LastSeen.Add(time.Duration(cfg.DeadInterval) * time.Second)
	}
	if n.State == stateDown {
		t.setStateLocked(n, stateInit)
	}
	if !in.TwoWay {
		t.recordNeighborEventLocked(n, "1-way-received")
		n.RequestList = nil
		n.hasLastDD = false
		return t.setStateLocked(n, stateInit), ""
	}
	return t.twoWayReceivedLocked(cfg, n), ""
}

// RFC 2328 Sections 10.3 and 10.6: a DD received in Init supplies the same
// 2-WayReceived event as a Hello that lists this router.
func (t *Table) twoWayReceivedLocked(cfg InterfaceConfig, n *Neighbor) eventEmission {
	t.recordNeighborEventLocked(n, "2-way-received")
	if n.State == stateInit {
		t.setStateLocked(n, stateTwoWay)
	}
	if shouldAdj(cfg, n) && n.State == stateTwoWay {
		t.startExchangeLocked(cfg, n)
		t.sendInitialDDLocked(cfg, n)
		return t.setStateLocked(n, stateExStart)
	}
	return eventEmission{}
}

func (t *Table) AdjOK(interfaceName string, dr, bdr types.RouterID) {
	emits := t.adjOK(interfaceName, dr, bdr)
	for i := range emits {
		t.emit(emits[i])
	}
}

func (t *Table) adjOK(interfaceName string, dr, bdr types.RouterID) []eventEmission {
	t.mu.Lock()
	defer t.mu.Unlock()
	cfg, ok := t.cfg[interfaceName]
	if !ok {
		return nil
	}
	cfg.LocalDR = dr
	cfg.LocalBDR = bdr
	t.cfg[interfaceName] = cfg
	emits := make([]eventEmission, 0, 1)
	for _, n := range t.neighbors {
		if n.InterfaceName != interfaceName || n.State < stateTwoWay {
			continue
		}
		t.recordNeighborEventLocked(n, "adj-ok")
		if shouldAdj(cfg, n) {
			if n.State == stateTwoWay {
				t.startExchangeLocked(cfg, n)
				t.sendInitialDDLocked(cfg, n)
				emits = append(emits, t.setStateLocked(n, stateExStart))
			}
			continue
		}
		if n.State > stateTwoWay {
			n.RequestList = nil
			n.hasLastDD = false
			emits = append(emits, t.setStateLocked(n, stateTwoWay))
		}
	}
	return emits
}

func (t *Table) NeighborDown(interfaceName string, id types.RouterID) {
	emit := t.neighborDown(interfaceName, id)
	t.emit(emit)
}

func (t *Table) neighborDown(interfaceName string, id types.RouterID) eventEmission {
	t.mu.Lock()
	defer t.mu.Unlock()
	n, ok := t.lookupLocked(interfaceName, id)
	if !ok {
		return eventEmission{}
	}
	t.recordNeighborEventLocked(n, "kill-nbr")
	n.RequestList = nil
	n.hasLastDD = false
	return t.setStateLocked(n, stateDown)
}

func (t *Table) InterfaceDown(interfaceName string) {
	emits := t.interfaceDown(interfaceName)
	for i := range emits {
		t.emit(emits[i])
	}
}

func (t *Table) interfaceDown(interfaceName string) []eventEmission {
	t.mu.Lock()
	defer t.mu.Unlock()
	emits := make([]eventEmission, 0)
	for _, n := range t.neighbors {
		if n.InterfaceName != interfaceName {
			continue
		}
		t.recordNeighborEventLocked(n, "ll-down")
		n.RequestList = nil
		n.hasLastDD = false
		emits = append(emits, t.setStateLocked(n, stateDown))
	}
	return emits
}

// ResetAll tears down every neighbor (clear ospf neighbor all / clear ospf process all): each drops to
// Down and re-forms from the next Hello. Mirrors Expire's lock discipline (collect
// emissions under the lock, emit outside it). Returns the number of neighbors reset.
func (t *Table) ResetAll() int {
	emits, n := t.resetAll()
	for i := range emits {
		t.emit(emits[i])
	}
	return n
}

func (t *Table) resetAll() ([]eventEmission, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	emits := make([]eventEmission, 0, len(t.neighbors))
	count := 0
	for _, n := range t.neighbors {
		if n.State == stateDown {
			continue
		}
		t.recordNeighborEventLocked(n, "kill-nbr")
		n.RequestList = nil
		n.hasLastDD = false
		emits = append(emits, t.setStateLocked(n, stateDown))
		count++
	}
	return emits, count
}

func (t *Table) Expire(now time.Time) int {
	emits, n := t.expire(now)
	for i := range emits {
		t.emit(emits[i])
	}
	return n
}

func (t *Table) expire(now time.Time) ([]eventEmission, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	emits := make([]eventEmission, 0)
	count := 0
	for _, n := range t.neighbors {
		if n.State == stateDown || n.InactivityDeadline.IsZero() || now.Before(n.InactivityDeadline) {
			continue
		}
		t.recordNeighborEventLocked(n, "inactivity-timer")
		n.RequestList = nil
		n.hasLastDD = false
		emits = append(emits, t.setStateLocked(n, stateDown))
		count++
	}
	return emits, count
}

// Selection restricts a snapshot before projecting and sorting the rows.
// A nil RouterID and an empty Interface match every neighbor.
type Selection struct {
	RouterID  *types.RouterID
	Interface string
}

func (s Selection) matches(k tableKey) bool {
	if s.RouterID != nil && *s.RouterID != k.router {
		return false
	}
	return s.Interface == "" || s.Interface == k.iface
}

func (t *Table) Snapshot() []Snapshot {
	return t.SelectedSnapshot(Selection{})
}

// SelectedSnapshot returns the matching neighbors in interface and ID order.
func (t *Table) SelectedSnapshot(selection Selection) []Snapshot {
	t.mu.RLock()
	defer t.mu.RUnlock()
	now := t.now()
	out := make([]Snapshot, 0, len(t.neighbors))
	for k, n := range t.neighbors {
		if !selection.matches(k) {
			continue
		}
		out = append(out, snapshotOf(n, now))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Interface != out[j].Interface {
			return out[i].Interface < out[j].Interface
		}
		return out[i].RouterID < out[j].RouterID
	})
	return out
}

// DetailSnapshot returns the full per-neighbor state (spec-ospf-ext-14 `... neighbor
// detail`). It is additive over Snapshot; the summary shape is unchanged.
func (t *Table) DetailSnapshot() []Detail {
	return t.SelectedDetail(Selection{})
}

// SelectedDetail expands only neighbors matching the selection.
func (t *Table) SelectedDetail(selection Selection) []Detail {
	t.mu.RLock()
	defer t.mu.RUnlock()
	now := t.now()
	out := make([]Detail, 0, len(t.neighbors))
	for k, n := range t.neighbors {
		if !selection.matches(k) {
			continue
		}
		out = append(out, detailOf(n, now))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Interface != out[j].Interface {
			return out[i].Interface < out[j].Interface
		}
		return out[i].RouterID < out[j].RouterID
	})
	return out
}

func (t *Table) Lookup(interfaceName string, id types.RouterID) (Snapshot, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	n, ok := t.neighbors[tableKey{iface: interfaceName, router: id}]
	if !ok {
		return Snapshot{}, false
	}
	return snapshotOf(n, t.now()), true
}

// nextHopLocked returns the address of neighbor id on interfaceName: that of the Full
// adjacency, else the one recorded when this router began to help id restart. The restarted
// neighbor leaves Full with its first Hello, while this router's Router-LSA still lists the
// link, so SPF computes paths over it and needs their next hop.
//
// RFC 3623 Section 3: "This means that Y's LSAs continue to list an adjacency to X over
// network segment S, regardless of the adjacency's current synchronization state."
func (t *Table) nextHopLocked(interfaceName string, id types.RouterID) (netip.Addr, bool) {
	n := t.neighbors[tableKey{iface: interfaceName, router: id}]
	if n != nil && n.State == stateFull && n.Address.IsValid() {
		return n.Address, true
	}
	h, ok := t.helpedLocked(interfaceName, id)
	if !ok {
		return netip.Addr{}, false
	}
	return h.Address, h.Address.IsValid()
}

func (t *Table) helpedLocked(interfaceName string, id types.RouterID) (HelpedNeighbor, bool) {
	if t.helped == nil {
		return HelpedNeighbor{}, false
	}
	return t.helped(interfaceName, id)
}

// NextHopOnLink resolves the adjacency (nextHopLocked) on the advertised local OSPFv3
// interface. Link-local addresses and Router IDs can both repeat across links.
//
// On a broadcast or NBMA link a neighbor in 2-Way or above answers too. Two routers that are
// neither Designated Router nor Backup stay 2-Way (RFC 2328 Section 10.4), and SPF reaches
// one from the other through the Designated Router's Network-LSA, which lists them both. On
// any other link type a 2-Way neighbor has no adjacency yet, and does not answer.
//
// RFC 5340 Section 4.8.2: "For other link types, the next-hop address may be determined via
// the IPv6 source address in the neighbor's Hello packet."
func (t *Table) NextHopOnLink(area types.AreaID, root types.RouterID, localID uint32, id types.RouterID) (netip.Addr, string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	for name, cfg := range t.cfg {
		if cfg.AreaID != area || cfg.RouterID != root || cfg.InterfaceID != localID {
			continue
		}
		if addr, ok := t.nextHopLocked(name, id); ok {
			return addr.WithZone(""), name, true
		}
		if cfg.NetworkType != types.NetworkBroadcast && cfg.NetworkType != types.NetworkNBMA {
			continue
		}
		n := t.neighbors[tableKey{iface: name, router: id}]
		if n != nil && n.State >= stateTwoWay && n.Address.IsValid() {
			return n.Address.WithZone(""), name, true
		}
	}
	return netip.Addr{}, "", false
}

// InterfaceOnLink returns the name of the interface that advertises OSPFv3 Interface ID
// localID in area, and false when none is configured. It needs no neighbor on the link.
func (t *Table) InterfaceOnLink(area types.AreaID, root types.RouterID, localID uint32) (string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	for name, cfg := range t.cfg {
		if cfg.AreaID == area && cfg.RouterID == root && cfg.InterfaceID == localID {
			return name, true
		}
	}
	return "", false
}

// NextHopFromAddress resolves the adjacency (nextHopLocked) on the OSPFv2 interface whose
// own IPv4 address is local, the Link Data of a numbered Router-LSA link (RFC 2328 Section
// 12.4.1.1). A virtual link's synthetic interface carries the address of its transit
// interface and is never the answer. When several interfaces borrow one address and
// each holds an adjacency with id, the lowest interface name answers, so the result is
// stable; the address alone cannot say which of them was meant.
func (t *Table) NextHopFromAddress(area types.AreaID, root types.RouterID, local [4]byte, id types.RouterID) (netip.Addr, string, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	var addr netip.Addr
	iface := ""
	for name, cfg := range t.cfg {
		if cfg.InterfaceAddress != local {
			continue
		}
		if cfg.AreaID != area {
			continue
		}
		if cfg.RouterID != root {
			continue
		}
		if cfg.NetworkType == types.NetworkVirtual {
			continue
		}
		if iface != "" && iface < name {
			continue
		}
		if found, ok := t.nextHopLocked(name, id); ok {
			addr, iface = found, name
		}
	}
	return addr, iface, iface != ""
}

// NeighborAddress returns the raw reachable source address of the neighbor identified by
// (interfaceName, id): the IPv4 address for OSPFv2, the IPv6 link-local for OSPFv3. It is
// the BFD session Peer. Unlike Snapshot.Address (a string), this returns the raw netip.Addr
// so an IPv6 zone is never lost to a parse round-trip (spec R-2). The second return is false
// when the neighbor is absent or has no valid address yet.
func (t *Table) NeighborAddress(interfaceName string, id types.RouterID) (netip.Addr, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	n, ok := t.neighbors[tableKey{iface: interfaceName, router: id}]
	if !ok || !n.Address.IsValid() {
		return netip.Addr{}, false
	}
	return n.Address, true
}

// NeighborInterfaceID returns the OSPFv3 Interface ID the neighbor identified by
// (interfaceName, id) advertised in its Hello, which names its Link-LSA on the link
// (RFC 5340 Section 4.4.3.8). While this router helps the neighbor restart and the
// adjacency is not Full, it is the ID recorded when the help began. The second return is
// false when the neighbor is neither in the table nor helped.
func (t *Table) NeighborInterfaceID(interfaceName string, id types.RouterID) (uint32, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	n, ok := t.neighbors[tableKey{iface: interfaceName, router: id}]
	if ok && n.State == stateFull {
		return n.InterfaceID, true
	}
	if h, helped := t.helpedLocked(interfaceName, id); helped {
		return h.InterfaceID, true
	}
	if !ok {
		return 0, false
	}
	return n.InterfaceID, true
}

// FloodNeighbors returns Exchange, Loading, and Full neighbors on interfaceName.
func (t *Table) FloodNeighbors(interfaceName string) []FloodNeighbor {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := make([]FloodNeighbor, 0, len(t.neighbors))
	for key, n := range t.neighbors {
		if key.iface != interfaceName || n.State < stateExchange {
			continue
		}
		out = append(out, FloodNeighbor{RouterID: n.RouterID, Address: n.Address, State: n.State.String(), InterfaceID: n.InterfaceID, OpaqueCapable: n.Options.Has(types.OptionO)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RouterID.String() < out[j].RouterID.String() })
	return out
}

// AcceptsFlooding returns an empty reason when a neighbor may send LS Update or
// LS Ack packets on interfaceName. OSPF flooding starts in Exchange.
func (t *Table) AcceptsFlooding(interfaceName string, id types.RouterID) string {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if _, ok := t.cfg[interfaceName]; !ok {
		return reasonInterface
	}
	n, ok := t.lookupLocked(interfaceName, id)
	if !ok {
		return reasonNeighbor
	}
	if n.State < stateExchange {
		return reasonState
	}
	return ""
}

func (t *Table) interfaceConfigLocked(in HelloInput) InterfaceConfig {
	cfg, ok := t.cfg[in.InterfaceName]
	if !ok {
		return InterfaceConfig{}
	}
	if in.AreaID != (types.AreaID{}) {
		cfg.AreaID = in.AreaID
	}
	if in.LocalRouterID != (types.RouterID{}) {
		cfg.RouterID = in.LocalRouterID
	}
	if in.NetworkType != "" {
		cfg.NetworkType = in.NetworkType
	}
	if in.DeadInterval != 0 {
		cfg.DeadInterval = in.DeadInterval
	}
	if in.InterfaceMTU != 0 {
		cfg.InterfaceMTU = in.InterfaceMTU
	}
	if in.MTUIgnore {
		cfg.MTUIgnore = true
	}
	if in.LocalDR != (types.RouterID{}) || in.LocalBDR != (types.RouterID{}) {
		cfg.LocalDR = in.LocalDR
		cfg.LocalBDR = in.LocalBDR
	}
	return cfg
}

func (t *Table) startExchangeLocked(cfg InterfaceConfig, n *Neighbor) {
	startExchange(cfg, n)
	if t.lsdb != nil {
		n.SummaryList = t.databaseSummaryLocked(cfg)
	}
}

// databaseSummaryLocked is the Database summary list for a neighbor on the interface of cfg.
//
// RFC 5250 Section 3.2: "Any advertisement whose age is equal to MaxAge MUST be omitted from
// the Database summary list."
func (t *Table) databaseSummaryLocked(cfg InterfaceConfig) []packet.LSAHeader {
	return slices.DeleteFunc(t.databaseHeadersLocked(cfg), func(h packet.LSAHeader) bool {
		return h.Age.IsMaxAge()
	})
}

// queueMaxAgeLocked puts the MaxAge LSAs that databaseSummaryLocked leaves out on the
// retransmission list of n, which then learns of the flush. An opaque LSA goes to an
// opaque-capable neighbor only (RFC 5250 Section 3.1).
//
// RFC 5250 Section 3.2: "It MUST instead be added to the neighbor's link-state retransmission
// list."
func (t *Table) queueMaxAgeLocked(cfg InterfaceConfig, n *Neighbor) {
	flooder, ok := t.lsdb.(retransmitLSDB)
	if !ok {
		return
	}
	for _, h := range t.databaseHeadersLocked(cfg) {
		if !h.Age.IsMaxAge() {
			continue
		}
		if h.Type.IsOpaque() && !n.Options.Has(types.OptionO) {
			continue
		}
		if !flooder.QueueDatabaseCopy(cfg.Name, cfg.AreaID, n.RouterID, h.Key()) {
			t.recordEventLocked("maxage-not-queued")
		}
	}
}

// databaseHeadersLocked lists every LSA of the database whose scope reaches the interface of
// cfg, the MaxAge ones included.
func (t *Table) databaseHeadersLocked(cfg InterfaceConfig) []packet.LSAHeader {
	out := t.lsdb.Summary(cfg.AreaID)
	// RFC 5250 Section 3.2: "AS External and type-11 Opaque LSAs MUST be
	// omitted from a virtual neighbor's Database summary list."
	if cfg.NetworkType == types.NetworkVirtual {
		out = slices.DeleteFunc(out, func(h packet.LSAHeader) bool {
			return h.Type.ASExternal() || h.Type == types.LSTypeOpaqueAS
		})
	}
	linkDB, ok := t.lsdb.(linkScopeLSDB)
	if !ok {
		return out
	}
	for _, lsa := range linkDB.LinkLSAs(cfg.Name) {
		out = append(out, lsa.Header)
	}
	return out
}

func (t *Table) restartExchangeLocked(cfg InterfaceConfig, n *Neighbor) {
	t.startExchangeLocked(cfg, n)
}

func (t *Table) armDDRetransmitLocked(cfg InterfaceConfig, n *Neighbor) {
	if cfg.RetransmitInterval == 0 {
		return
	}
	n.ddRetransmitDeadline = t.now().Add(time.Duration(cfg.RetransmitInterval) * time.Second)
}

func (t *Table) armLSReqRetransmitLocked(cfg InterfaceConfig, n *Neighbor) {
	if cfg.RetransmitInterval == 0 {
		return
	}
	n.lsReqRetransmitDeadline = t.now().Add(time.Duration(cfg.RetransmitInterval) * time.Second)
}

func (t *Table) Retransmit(now time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	sent := 0
	for _, n := range t.neighbors {
		cfg, ok := t.cfg[n.InterfaceName]
		if !ok {
			continue
		}
		if (n.State == stateExStart || n.State == stateExchange) && !n.ddRetransmitDeadline.IsZero() && !now.Before(n.ddRetransmitDeadline) {
			t.resendLastDDLocked(cfg, n)
			t.armDDRetransmitLocked(cfg, n)
			sent++
		}
		if n.State == stateLoading && !n.lsReqRetransmitDeadline.IsZero() && !now.Before(n.lsReqRetransmitDeadline) {
			t.resendLastLSReqLocked(cfg, n)
			t.armLSReqRetransmitLocked(cfg, n)
			sent++
		}
	}
	return sent
}

// countLocked answers how many neighbors interfaceName has. The caller holds t.mu.
func (t *Table) countLocked(interfaceName string) int {
	count := 0
	for key := range t.neighbors {
		if key.iface == interfaceName {
			count++
		}
	}
	return count
}

func (t *Table) reapDownLocked() {
	for k, n := range t.neighbors {
		if n.State == stateDown {
			delete(t.neighbors, k)
		}
	}
}

func (t *Table) lookupLocked(interfaceName string, id types.RouterID) (*Neighbor, bool) {
	n, ok := t.neighbors[tableKey{iface: interfaceName, router: id}]
	return n, ok
}

func (t *Table) setStateLocked(n *Neighbor, next state) eventEmission {
	prev := n.State
	if prev == next {
		return eventEmission{}
	}
	n.State = next
	switch next {
	case stateDown, stateTwoWay, stateFull:
		n.ddRetransmitDeadline = time.Time{}
		n.lsReqRetransmitDeadline = time.Time{}
		n.hasLastLSReq = false
		n.lastLSReqs = nil
	case stateLoading:
		n.ddRetransmitDeadline = time.Time{}
	case stateAttempt, stateInit, stateExStart, stateExchange:
		// These transitions retain both retransmission timers.
	default:
		panic("BUG: invalid OSPF neighbor state")
	}
	inst := t.metrics.instance()
	areaStr := n.AreaID.String()
	if prev != stateDown {
		prevStr := prev.String()
		t.seenNbrs[neighborGaugeKey{area: areaStr, iface: n.InterfaceName, state: prevStr}] = struct{}{}
		t.metrics.Neighbors.With(areaStr, n.InterfaceName, prevStr, inst).Set(float64(t.countStateLocked(n.AreaID, n.InterfaceName, prev)))
	}
	if next != stateDown {
		nextStr := next.String()
		t.seenNbrs[neighborGaugeKey{area: areaStr, iface: n.InterfaceName, state: nextStr}] = struct{}{}
		t.metrics.Neighbors.With(areaStr, n.InterfaceName, nextStr, inst).Set(float64(t.countStateLocked(n.AreaID, n.InterfaceName, next)))
	}
	snap := snapshotOf(n, t.now())
	switch {
	case prev != stateFull && next == stateFull:
		t.seenFull[areaStr] = struct{}{}
		t.metrics.AdjacenciesFull.With(areaStr, inst).Inc()
		return eventEmission{up: true, snap: snap}
	case prev == stateFull && next != stateFull:
		t.seenFull[areaStr] = struct{}{}
		t.metrics.AdjacenciesFull.With(areaStr, inst).Dec()
		return eventEmission{down: true, snap: snap}
	default:
		return eventEmission{}
	}
}

// DeleteInstanceGauges removes every neighbor and full-adjacency gauge series
// published for this table's network instance when a named VRF is removed.
func (t *Table) DeleteInstanceGauges() {
	if t == nil {
		return
	}
	t.mu.Lock()
	inst := t.metrics.instance()
	nbrs := make([]neighborGaugeKey, 0, len(t.seenNbrs))
	for k := range t.seenNbrs {
		nbrs = append(nbrs, k)
	}
	clear(t.seenNbrs)
	areas := make([]string, 0, len(t.seenFull))
	for a := range t.seenFull {
		areas = append(areas, a)
	}
	clear(t.seenFull)
	m := t.metrics
	t.mu.Unlock()
	for _, k := range nbrs {
		m.Neighbors.Delete(k.area, k.iface, k.state, inst)
	}
	for _, a := range areas {
		m.AdjacenciesFull.Delete(a, inst)
	}
}

func (t *Table) countStateLocked(area types.AreaID, interfaceName string, st state) int {
	count := 0
	for _, n := range t.neighbors {
		if n.AreaID == area && n.InterfaceName == interfaceName && n.State == st {
			count++
		}
	}
	return count
}

func (t *Table) recordEventLocked(event string) {
	t.metrics.NSMEvents.With(event, t.metrics.instance()).Inc()
}

// recordNeighborEventLocked records the last NSM event on the neighbor (for the ext-14
// `show ospf neighbor | recursive` last-event field) and the process-wide event counter.
func (t *Table) recordNeighborEventLocked(n *Neighbor, event string) {
	n.LastEvent = event
	t.recordEventLocked(event)
}

func (t *Table) emit(ev eventEmission) {
	if t == nil || t.sink == nil {
		return
	}
	if ev.up {
		t.sink.NeighborUp(ev.snap)
	}
	if ev.down {
		t.sink.NeighborDown(ev.snap)
	}
}
