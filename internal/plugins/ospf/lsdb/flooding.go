// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- RFC 2328 Section 13 flooding.
// RFC: standards/rfc/short/rfc2328.md -- Section 13 flooding; standards/rfc/short/rfc5250.md -- opaque scope.
// RFC 2328 Section 13.3: flood out eligible interfaces and retransmit until acked.

package lsdb

import (
	"bytes"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// The network types and the area types this package reads are declared in
// internal/plugins/ospf/types (vocabulary.go), because the config resolver, iface,
// neighbor, lsdb and spf all act on the same words.
const (
	InterfaceStateDown   = "down"
	InterfaceStateDR     = "dr"
	InterfaceStateBackup = "backup"

	NeighborStateExchange = "exchange"
	NeighborStateLoading  = "loading"
	NeighborStateFull     = "full"

	MaxDelayedAcksPerIface = 4096
)

// MaxRetransmitPerNeighbor bounds one neighbor's retransmission list against a
// hostile flood of distinct keys. It is a var (not a const) so the capacity-rejection
// path -- which only fires at 16384 entries -- can be exercised via the public API in
// a test by lowering it; production never mutates it.
var MaxRetransmitPerNeighbor = 16384

// TxFunc sends a fully encoded OSPF packet payload on an interface.
type TxFunc func(interfaceName string, dst netip.Addr, payload []byte) error

// TopologyFunc returns a point-in-time value snapshot of OSPF interfaces and
// neighbors. LSDB does not retain pointers into interface or neighbor state.
type TopologyFunc func() []InterfaceInfo

// InterfaceInfo is the LSDB/flooding view of an OSPF interface.
type InterfaceInfo struct {
	Name        string
	AreaID      types.AreaID
	AreaType    string
	NetworkType string
	State       string
	Priority    uint8
	Passive     bool
	Address     [4]byte
	NetworkMask [4]byte
	// IPv4SecondaryPrefixes are the other live IPv4 addresses and prefix lengths.
	// They contribute stub reachability without changing the primary adjacency,
	// DR identity or numbered/unnumbered point-to-point decision. Host bits remain
	// available for loopback and point-to-multipoint host links.
	IPv4SecondaryPrefixes []netip.Prefix
	// IPv4InventoryUnavailable means the live IPv4 inventory could not be read.
	// Origination retains this area in ABR accounting, but preserves its previous
	// Router/Network-LSAs until a complete inventory can be read.
	IPv4InventoryUnavailable bool
	// InterfaceID is the OSPFv3 Interface ID (the OS ifindex) used for this interface's
	// links in the address-free Router-LSA (RFC 5340 sec 3.4.3); OSPFv2 origination
	// ignores it (OSPFv2 Router-LSA links carry IP addresses, not Interface IDs).
	InterfaceID        uint32
	Cost               uint16
	RouterID           types.RouterID
	Options            types.Options
	DR                 types.RouterID
	BDR                types.RouterID
	RetransmitInterval uint16
	TransmitDelay      uint16
	Neighbors          []NeighborInfo
	// IsV6 selects the OSPFv3 link-local multicast groups (ff02::5/ff02::6) for flooding
	// instead of the OSPFv2 groups (224.0.0.5/224.0.0.6); a raw IPv6 socket rejects an
	// IPv4 destination.
	IsV6          bool
	IPv6LinkLocal netip.Addr
	IPv6Prefixes  []netip.Prefix
	// IPv6Addresses are the interface's global unmasked IPv6 addresses. A
	// point-to-multipoint interface advertises each as a /128 LA-bit host route in its
	// Intra-Area-Prefix-LSA (RFC 5340 App A.4.10); other network types use the masked
	// IPv6Prefixes subnet.
	IPv6Addresses []netip.Addr
	// Unnumbered marks an OSPFv2 point-to-point interface with no subnet of its
	// own: it borrows another router address as a /32 (iface `ipv4 unnumbered`).
	// Its Router-LSA link carries IfIndex as Link Data and no stub link
	// (RFC 2328 Section 12.4.1.1). IfIndex is meaningful only when it is set.
	Unnumbered bool
	IfIndex    uint32
	// LDPSyncWithholdTransit, when set, suppresses this interface's transit (Link
	// Type 2) link in the Router-LSA: RFC 6138 §4 withholds the link-to-pseudonode
	// advertisement for a broadcast segment until LDP is synchronized with all peers,
	// unless the interface is a cut-edge. The stub link for the subnet is unaffected.
	// The engine sets this only for a non-cut-edge broadcast interface whose LDP-sync
	// state is not yet synchronized; P2P interfaces instead set LDPSyncMaxMetric.
	LDPSyncWithholdTransit bool
	// LDPSyncMaxMetric, when set, advertises this interface's point-to-point / transit
	// link at LSInfinity (RFC 5443 §2 cost-out while LDP is not yet synchronized),
	// mirroring the router-wide RFC 6987 max-metric path. Only the p2p/transit link is
	// raised; the connected-subnet stub link keeps the configured cost (unlike a blanket
	// InterfaceInfo.Cost override, which would also cost out the stub). The engine sets
	// this only for a P2P interface whose LDP-sync state is not yet synchronized.
	LDPSyncMaxMetric bool
	// VirtualTransitArea is the transit area a types.NetworkVirtual interface runs through (RFC
	// 2328 section 15). The virtual link's Type-4 record is emitted into the backbone
	// Router-LSA, but the Router-LSA V-bit is set in the TRANSIT area's Router-LSA (RFC
	// 2328 App A.4.2 / section 16.3 TransitCapability). Zero for non-virtual interfaces.
	VirtualTransitArea types.AreaID
}

// NeighborInfo is the flooding view of one neighbor.
type NeighborInfo struct {
	RouterID types.RouterID
	// Address is the neighbor's reachable source (IPv4 for OSPFv2, IPv6 link-local
	// for OSPFv3): the unicast retransmit destination and the SPF next-hop.
	Address netip.Addr
	State   string
	// InterfaceID is the neighbor's advertised OSPFv3 Interface ID (zero for OSPFv2),
	// used as the Neighbor Interface ID in the address-free Router-LSA p2p link.
	InterfaceID uint32
	// OpaqueCapable is true when the neighbor set the O-bit in its Database Description
	// packets (RFC 5250 §3.1). Opaque LSAs (types 9/10/11) are flooded ONLY to
	// opaque-capable neighbors; a non-opaque neighbor is never queued for one.
	OpaqueCapable bool
}

// NeighborKey identifies one retransmit list.
type NeighborKey struct {
	Interface string
	RouterID  types.RouterID
}

type retransmitEntry struct {
	area types.AreaID
	key  types.LSAKey
	lsa  packet.LSAHeader
	// held is the queued database copy, aging from the moment it was queued: its LS age at
	// any later time is the database copy's age at that time (both age one second per
	// second from the same value, and both stop at MaxAge), so a retransmission leaves with
	// the age the LSA reached while it sat on the list (RFC 2328 Section 14).
	held *Entry
	sent bool
	last time.Time
}

// ReceiveInput is one decoded LS Update from the packet dispatcher.
type ReceiveInput struct {
	Interface string
	AreaID    types.AreaID
	RouterID  types.RouterID
	Src       netip.Addr
	Update    packet.LSUpdate
}

// AckInput is one decoded LS Ack from the packet dispatcher.
type AckInput struct {
	Interface string
	AreaID    types.AreaID
	RouterID  types.RouterID
	Ack       packet.LSAck
}

// ReceiveUpdate runs the RFC 2328 Section 13 receive procedure for every LSA in
// an LS Update. Packet header authentication and area validation are upstream.
func (d *LSDB) ReceiveUpdate(in ReceiveInput) string {
	d.mUpdatesReceived.With(in.Interface, d.metricInstance()).Inc()
	iface, ok := d.interfaceByName(in.Interface)
	if !ok {
		return "interface"
	}
	d.mu.RLock()
	validate := d.receiveValidator
	d.mu.RUnlock()
	for _, lsa := range in.Update.LSAs {
		// RFC 2328 Section 13: "(1) Validate the LSA's LS checksum. If the checksum
		// turns out to be invalid, discard the LSA and get the next one from the Link
		// State Update packet."
		if !lsa.VerifyChecksum() {
			continue
		}
		// RFC 5250 Section 3: "Opaque LSAs consist of a standard LSA header followed
		// by a 32-bit aligned application-specific information field." A body of
		// another length is not an Opaque LSA: discard it like a checksum failure,
		// unstored, unacknowledged and unflooded, and go on with the next LSA.
		if lsa.Header.Type.IsOpaque() && len(lsa.Body)%4 != 0 {
			continue
		}
		// RFC 7684 Section 5: "Malformed LSAs MUST NOT be stored in the Link
		// State Database (LSDB), acknowledged, or reflooded."
		// Validate before every scope and before MaxAge or self-originated handling.
		if validate != nil {
			if err := validate(lsa.Header, lsa.Body); err != nil {
				continue
			}
		}
		if shouldDropByArea(iface.AreaType, lsa.Header.Type) {
			continue
		}
		if lsa.Header.Type.LinkLocal() {
			// RFC 2328 Section 13 (4), quoted below for the other scopes. Only the neighbors
			// on this link can have the LSA in a Database summary list.
			if lsa.Header.Age.IsMaxAge() && !hasExchangeOrLoadingNeighbor(&iface) {
				if _, exists := d.LookupLink(in.Interface, lsa.Header.Key()); !exists {
					d.sendAck(in.Interface, in.Src, in.AreaID, []packet.LSAHeader{lsa.Header})
					continue
				}
			}
			// RFC 2328 Section 13.4
			if d.handleSelfLinkReceived(in.Interface, lsa) {
				continue
			}
			res, ok := d.installLink(in.Interface, in.AreaID, lsa, false, true)
			if !ok {
				return "lsdb-reject"
			}
			d.applyReceived(in, lsa, res, receiveScopeLink, iface.TransmitDelay)
			continue
		}
		// RFC 2328 Section 13: "(4) Else if the LSA's LS age is equal to MaxAge, and there is
		// currently no instance of the LSA in the router's link state database, and none of
		// router's neighbors are in states Exchange or Loading, then take the following
		// actions: a) Acknowledge the receipt of the LSA by sending a Link State
		// Acknowledgment packet back to the sending neighbor (see Section 13.5), and b)
		// Discard the LSA and examine the next LSA (if any) listed in the Link State Update
		// packet." A late copy of this router's own flush ends here too, so the neighbor that
		// retransmits it gets its acknowledgment.
		if lsa.Header.Age.IsMaxAge() {
			if _, exists := d.Lookup(in.AreaID, lsa.Header.Key()); !exists && !hasExchangeOrLoadingForKey(d.topologySnapshot(), in.AreaID, lsa.Header.Key()) {
				d.sendAck(in.Interface, in.Src, in.AreaID, []packet.LSAHeader{lsa.Header})
				continue
			}
		}
		if d.handleSelfReceived(in.AreaID, lsa) {
			continue
		}
		res, ok := d.install(in.AreaID, lsa, false, true)
		if !ok {
			return "lsdb-reject"
		}
		d.applyReceived(in, lsa, res, receiveScopeArea, iface.TransmitDelay)
	}
	return ""
}

// receiveScope names the stores a received LSA was installed in. It decides the
// retransmission lists a newer instance leaves, the interfaces it is flooded out of and
// the store whose copy answers an older instance; every other step of RFC 2328 Section 13
// is the same for each scope.
type receiveScope uint8

const (
	receiveScopeUnspecified receiveScope = iota
	// receiveScopeLink is the link store of the receiving interface, whose only eligible
	// interface is that one (RFC 5340 Section 4.5.2, RFC 5250 Section 3.1 for Type 9).
	receiveScopeLink
	// receiveScopeArea is the area store, or the AS-wide store of an AS-scope LSA.
	receiveScopeArea
)

// applyReceived runs RFC 2328 Section 13 steps (5) to (8) for one received LSA, given what
// installing it in the stores of scope answered. transmitDelay is the receiving
// interface's InfTransDelay.
func (d *LSDB) applyReceived(in ReceiveInput, lsa packet.LSA, res installResult, scope receiveScope, transmitDelay uint16) {
	// RFC 2328 Section 13 step 5a: "If there is already a database copy, and if the
	// database copy was received via flooding and installed less than MinLSArrival
	// seconds ago, discard the new LSA (without acknowledging it)".
	if res.TooSoon {
		return
	}
	switch res.Freshness {
	case Newer:
		// RFC 2328 Section 13 (5)(c), (5)(b) and (5)(e); install, (5)(d), already ran.
		d.removeReplacedRetransmits(in, lsa.Header.Key(), scope)
		floodedBack := d.floodReceived(in, res.Entry, scope)
		d.ackForReceive(in, lsa.Header, false, false, floodedBack)
		d.notifyChange(in.AreaID)
		// OSPF Graceful Restart: surface a content change to the helper's
		// strict-LSA-checking exit (RFC 3623 Section 3.2).
		if d.contentChanged(res) {
			d.notifyContentChange(in.AreaID, lsa.Header.Type)
		}
		// RFC 5250 Section 3: deliver an opaque LSA (Type 9 from the link store, Type 10
		// or 11 from the area and AS stores) to its consumer on a newer install only; the
		// store and the flood above already ran for every LSA, consumer or not.
		d.deliverOpaqueOnNewer(in, lsa)
	case Equal:
		implied := d.clearRetransmit(NeighborKey{Interface: in.Interface, RouterID: in.RouterID}, in.AreaID, lsa.Header)
		d.ackForReceive(in, lsa.Header, true, implied, false)
	case Older:
		if res.Entry != nil {
			// RFC 2328 §13 (step 8): if the database copy has LS age MaxAge and LS sequence
			// number MaxSequenceNumber, the sequence is wrapping and the old instance must be
			// completely flushed before any new instance; discard the older received LSA
			// silently -- do not send the database copy back and do not acknowledge it.
			dbh := d.headerOf(res.Entry)
			if dbh.Age.IsMaxAge() && dbh.Sequence.IsMax() {
				return
			}
			// RFC 2328 Section 13 (8), quoted at sentTooRecently.
			if d.sentTooRecently(res.Entry) {
				return
			}
			d.sendBackDatabaseCopy(in, res.Entry, scope, transmitDelay)
		}
	default:
		panic("BUG: invalid OSPF LSA freshness")
	}
}

// removeReplacedRetransmits takes the instance a newer received LSA replaces off the
// retransmission lists of scope. A link-scope LSA leaves the lists of its own link only,
// because one neighbor's Type-9 LSAs on two links can share a key.
//
// RFC 2328 Section 13 (5): "(c) Remove the current database copy from all neighbors' Link
// state retransmission lists."
func (d *LSDB) removeReplacedRetransmits(in ReceiveInput, key types.LSAKey, scope receiveScope) {
	switch scope {
	case receiveScopeLink:
		d.removeFromLinkRetransmit(in.Interface, key)
	case receiveScopeArea:
		d.removeFromAllRetransmit(in.AreaID, key)
	case receiveScopeUnspecified:
		panic("BUG: OSPF received LSA has no scope")
	}
}

// floodReceived floods the newer received entry out of the eligible interfaces of scope and
// reports whether it went back out of the receiving one.
//
// RFC 2328 Section 13 (5): "(b) Otherwise immediately flood the new LSA out some subset of
// the router's interfaces (see Section 13.3)."
func (d *LSDB) floodReceived(in ReceiveInput, entry *Entry, scope receiveScope) bool {
	switch scope {
	case receiveScopeLink:
		return d.floodLink(in.Interface, in.RouterID, in.AreaID, entry)
	case receiveScopeArea:
		return d.floodEntry(in.Interface, in.RouterID, in.AreaID, entry)
	case receiveScopeUnspecified:
		panic("BUG: OSPF received LSA has no scope")
	}
	panic("BUG: invalid OSPF receive scope")
}

// sendBackDatabaseCopy sends the database copy of scope to the neighbor that sent an older
// instance.
//
// RFC 2328 Section 13 (8): "The Link State Update Packet should be sent directly to the
// neighbor."
func (d *LSDB) sendBackDatabaseCopy(in ReceiveInput, entry *Entry, scope receiveScope, transmitDelay uint16) {
	switch scope {
	case receiveScopeLink:
		d.sendDirectLinkLSUpdate(in.Interface, in.Src, in.AreaID, entry, transmitDelay)
	case receiveScopeArea:
		d.sendDirectLSUpdate(in.Interface, in.Src, in.AreaID, entry, transmitDelay)
	case receiveScopeUnspecified:
		panic("BUG: OSPF received LSA has no scope")
	}
}

// ReceiveAck removes acknowledged LSAs from a neighbor's retransmit list. A
// MaxAge purge is deleted only after every retransmit list has acknowledged it.
func (d *LSDB) ReceiveAck(in AckInput) string {
	for _, h := range in.Ack.Headers {
		d.clearRetransmit(NeighborKey{Interface: in.Interface, RouterID: in.RouterID}, in.AreaID, h)
		if h.Type.LinkLocal() {
			d.deletePurgedLinkIfAcked(d.topologySnapshot(), in.Interface, in.AreaID, h.Key())
			continue
		}
		d.deletePurgedIfAcked(in.AreaID, h.Key())
	}
	return ""
}

// isASWideType reports whether an LSA type floods AS-wide (no area match): a Type-5
// AS-External-LSA or a Type-11 (AS-scope) opaque LSA. RFC 5250 Section 3.1: Type-11's
// flooding scope equals Type-5, but Type-11 carries no scope bits, so ASExternal() is false
// for it and it must be named explicitly. Retransmit bookkeeping keyed by area treats these
// as "matches any area", since one AS-wide instance is flooded into every area at once.
func isASWideType(t types.LSType) bool {
	return t.ASWide() || t == types.LSTypeOpaqueAS
}

// shouldDropByArea is the RFC 2328 sec 3.6 / RFC 3101 receive-side area filter: a stub or
// NSSA area accepts neither AS-External nor ASBR-Summary / Inter-Area-Router LSAs, and an
// NSSA-LSA is valid ONLY inside an NSSA. The type classification is address-family-neutral
// (OSPFv2 Type 5/4/7 or the OSPFv3 scope-typed 0x4005/0x2004/0x2007), so the same filter
// applies to both families.
func shouldDropByArea(areaType string, typ types.LSType) bool {
	stubLike := areaType == types.AreaTypeStub || areaType == types.AreaTypeNSSA
	switch {
	// RFC 5250 Section 3.1: a Type-11 (AS-scope) opaque LSA MUST NOT be flooded into a
	// stub or NSSA area, and one received on such an interface MUST be discarded --
	// the same rule as a Type-5 AS-External LSA (isASWideType covers both).
	case isASWideType(typ) || typ.InterAreaRouter():
		return stubLike
	case typ.NSSA():
		return areaType != types.AreaTypeNSSA
	default:
		return false
	}
}

func (d *LSDB) interfaceByName(name string) (InterfaceInfo, bool) {
	iface := interfaceIn(d.topologySnapshot(), name)
	if iface == nil {
		return InterfaceInfo{}, false
	}
	return *iface, true
}

// interfaceIn returns the interface called name in topology, and nil when topology lists none.
func interfaceIn(topology []InterfaceInfo, name string) *InterfaceInfo {
	for idx := range topology {
		if topology[idx].Name == name {
			return &topology[idx]
		}
	}
	return nil
}

func (d *LSDB) topologySnapshot() []InterfaceInfo {
	d.mu.RLock()
	topology := d.topology
	d.mu.RUnlock()
	// refuse-by-default: guards floodEntry -- a database wired to no topology has no interface to flood out of
	if topology == nil {
		return nil
	}
	return topology()
}

// floodStored floods the database copy of key out of every eligible interface, as floodEntry
// does for an LSA that arrived on no interface from no neighbor, and floods nothing when there
// is none. A caller that installed an LSA at MaxAge MUST call floodEntry instead, because the
// copy can be gone by now. It reports nothing: floodEntry's result says whether the LSA went
// back out the interface it was received on, and a stored copy flooded from here was received
// on none, so there is no acknowledgment to suppress.
func (d *LSDB) floodStored(area types.AreaID, key types.LSAKey) {
	var entry *Entry
	d.mu.RLock()
	store := d.dbForReadLocked(area, key)
	if store != nil {
		entry = store.entries[key]
	}
	d.mu.RUnlock()
	if entry == nil {
		return
	}
	d.floodEntry("", types.RouterID{}, area, entry)
}

// keyOf returns the key of entry, an entry of this database. Entry.Key copies the whole header, and
// the aging tick writes the LS age of that header under d.mu. The caller MUST NOT hold d.mu.
func (d *LSDB) keyOf(entry *Entry) types.LSAKey {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return entry.Key()
}

// headerOf returns the header of entry, an entry of this database, at its age now. It takes the
// copy under d.mu for the reason keyOf gives. The caller MUST NOT hold d.mu.
func (d *LSDB) headerOf(entry *Entry) packet.LSAHeader {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return entry.Header(d.now())
}

// lsaOf returns a copy of the LSA of entry, an entry of this database, at its age now, and false
// when entry has no encoded bytes. It takes the copy under d.mu, because the aging tick writes the
// LS age in the encoded bytes too. The caller MUST NOT hold d.mu.
func (d *LSDB) lsaOf(entry *Entry) (packet.LSA, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return entry.LSA(d.now())
}

// storeOnLocked returns the store for the LSA key on iface, an interface of area, and nil when
// there is none. The caller MUST hold d.mu.
func (d *LSDB) storeOnLocked(iface string, area types.AreaID, key types.LSAKey) *areaDB {
	if key.Type.LinkLocal() {
		return d.linkForReadLocked(iface)
	}
	return d.dbForReadLocked(area, key)
}

// copyToFloodLocked returns the instance of entry to flood. The caller installed entry in store
// and released d.mu since, so store can have changed. When it holds another instance, that one is
// flooded: the retransmission lists take one instance per LSA, and the older one must not replace
// the newer. When it holds none, the aging tick or an acknowledgment removed the flushed LSA
// because no list held it yet, and entry is flooded: its neighbors still have to hear of the
// flush. The caller MUST hold d.mu.
//
// RFC 2328 Section 14.1: "An LSA can be flushed from the routing domain by setting its LS age to
// MaxAge, while leaving its LS sequence number alone, and then reflooding the LSA."
func (d *LSDB) copyToFloodLocked(store *areaDB, entry *Entry) (packet.LSA, bool) {
	if store != nil {
		if held := store.entries[entry.Key()]; held != nil {
			entry = held
		}
	}
	return entry.LSA(d.now())
}

// floodEntry floods entry, an LSA the caller installed, out every eligible interface.
// queueFlood chooses the instance on each of them. incoming is the interface the LSA was
// received on (empty for self-originated floods) and sender is the neighbor it was received
// from. The return value reports whether the LSA was flooded back out the receiving interface;
// RFC 2328 Table 19 uses that to suppress the ack.
//
// RFC 2328 Section 13 (5) (b): "Otherwise immediately flood the new LSA out some subset of the
// router's interfaces (see Section 13.3)."
func (d *LSDB) floodEntry(incoming string, sender types.RouterID, area types.AreaID, entry *Entry) bool {
	ifs := d.topologySnapshot()
	if len(ifs) == 0 {
		return false
	}
	key := d.keyOf(entry)
	floodedBack := false
	for idx := range ifs {
		iface := &ifs[idx]
		if !eligibleInterface(*iface, area, key.Type) {
			continue
		}
		received := incoming != "" && iface.Name == incoming
		if received {
			floodedBack = d.floodInterface(iface, iface.AreaID, entry, sender, true)
			continue
		}
		d.floodInterface(iface, iface.AreaID, entry, types.RouterID{}, false)
	}
	return floodedBack
}

// floodInterface runs the steps of RFC 2328 Section 13.3 for entry on the eligible interface
// iface, and reports whether it sent the LSA there. received says that the LSA arrived on iface,
// from the neighbor sender.
func (d *LSDB) floodInterface(iface *InterfaceInfo, area types.AreaID, entry *Entry, sender types.RouterID, received bool) bool {
	flood, ok := d.queueFlood(iface, area, entry, sender)
	if !ok {
		return false
	}
	// RFC 2328 Section 13.3 (2): "If in the previous step, the LSA was NOT added to any of the
	// Link state retransmission lists, there is no need to flood the LSA out the interface and
	// the next interface should be examined."
	if !flood.queued {
		return false
	}
	// The LSA stays on the lists queueFlood filled when it is not sent here.
	//
	// RFC 2328 Section 13.3: "However, in these cases the flooding procedure must be
	// absolutely sure that the neighbors eventually do receive the LSA, so the LSA is still
	// added to each adjacency's Link state retransmission list."
	if received && !floodsBack(iface, sender) {
		return false
	}
	d.sendFlood(iface, area, flood.lsa, flood.unicast)
	return true
}

// floodsBack reports whether this router floods an LSA out of iface again after it received the
// LSA there from sender: as the Designated Router when the sender is not the Backup, and always on
// a point-to-multipoint network.
//
// This departs from the two steps quoted below. By them, a router that is neither Designated
// Router nor Backup floods back an LSA from a sender that is neither. Ze does not. The reason is
// the point-to-point interface, which has neither role: the flood back would replace the Link
// State Acknowledgment of Section 13.5, which TestRFC2328NewerLSAAcknowledgedThroughReceiveUpdate
// requires there.
//
// RFC 2328 Section 13.3 (3): "If the new LSA was received on this interface, and it was
// received from either the Designated Router or the Backup Designated Router, chances are that
// all the neighbors have received the LSA already.  Therefore, examine the next interface."
// RFC 2328 Section 13.3 (4): "If the new LSA was received on this interface, and the interface
// state is Backup (i.e., the router itself is the Backup Designated Router), examine the next
// interface.  The Designated Router will do the flooding on this interface."
func floodsBack(iface *InterfaceInfo, sender types.RouterID) bool {
	if iface.NetworkType == types.NetworkPointToMultipoint {
		return true
	}
	if iface.State != InterfaceStateDR {
		return false
	}
	return sender != iface.BDR
}

// interfaceFlood is what step 1 of RFC 2328 Section 13.3 leaves for the next steps on one interface.
type interfaceFlood struct {
	lsa    packet.LSA // the instance to send
	queued bool       // a retransmission list took it
	// unicast holds the addresses step 5 sends lsa to on a non-broadcast network. The sender's
	// address is one of them: the copy it gets back is its acknowledgment (Table 19).
	unicast []netip.Addr
}

// queueFlood is step 1 of RFC 2328 Section 13.3 on iface: it puts the LSA of entry on the
// retransmission list of each neighbor that must receive it. copyToFloodLocked chooses the
// instance. sender is the neighbor the LSA was received from on iface, which goes on no list, or
// zero when it was not received there. It reports false, and queues nothing, when the instance
// has no encoded bytes to send.
//
// The choice and the lists are one step under d.mu. This router's own LSAs are installed by
// several workers, and a newer instance that one of them queued between the two would be
// overwritten by the older one.
//
// RFC 2328 Section 13.2: "This old instance must also be removed from all neighbors' Link state
// retransmission lists (see Section 10)."
func (d *LSDB) queueFlood(iface *InterfaceInfo, area types.AreaID, entry *Entry, sender types.RouterID) (interfaceFlood, bool) {
	nonBroadcast := isNonBroadcastNetwork(iface.NetworkType)
	d.mu.Lock()
	defer d.mu.Unlock()
	key := entry.Key()
	lsa, ok := d.copyToFloodLocked(d.storeOnLocked(iface.Name, area, key), entry)
	if !ok {
		return interfaceFlood{}, false
	}
	flood := interfaceFlood{lsa: lsa}
	// Every list shares one copy of the bytes. A list holds an LSA until its neighbor
	// acknowledges it, and a neighbor that never does would otherwise cost a copy of
	// each LSA of the area.
	shared := bytes.Clone(lsa.RawBytes)
	for _, nbr := range iface.Neighbors {
		if !isFloodEligibleNeighborState(nbr.State) || nbr.RouterID == (types.RouterID{}) {
			continue
		}
		// RFC 5250 Section 3.1: "Opaque LSAs MUST be placed on the link-state
		// retransmission lists of opaque-capable neighbors and MUST NOT be placed on the
		// link-state retransmission lists of non-opaque-capable neighbors."
		if key.Type.IsOpaque() && !nbr.OpaqueCapable {
			continue
		}
		if nonBroadcast && nbr.Address.IsValid() {
			flood.unicast = append(flood.unicast, nbr.Address)
		}
		// RFC 2328 Section 13.3 (1) (c): "If the new LSA was received from this neighbor,
		// examine the next neighbor."
		if nbr.RouterID == sender {
			continue
		}
		nbrKey := NeighborKey{Interface: iface.Name, RouterID: nbr.RouterID}
		if d.queueRetransmitLocked(area, nbrKey, lsa.Header, shared) {
			flood.queued = true
			if isGraceLSA(key) {
				d.recordSelfGraceQueuedLocked(nbrKey, key, lsa.Header)
			}
		}
	}
	return flood, true
}

// sendFlood is step 5 of RFC 2328 Section 13.3 on iface: one multicast, or on a non-broadcast
// network one copy to each address of unicast, which queueFlood returned.
func (d *LSDB) sendFlood(iface *InterfaceInfo, area types.AreaID, lsa packet.LSA, unicast []netip.Addr) {
	out := floodCopy(lsa, iface.TransmitDelay)
	if !isNonBroadcastNetwork(iface.NetworkType) {
		d.sendLSUpdate(iface.Name, floodDestination(*iface), area, []packet.LSA{out})
		return
	}
	// RFC 2328 Section 13.3 (5): "On non-broadcast networks, separate Link State Update
	// packets must be sent, as unicasts, to each adjacent neighbor (i.e., those in state
	// Exchange or greater)."
	for _, dst := range unicast {
		d.sendLSUpdate(iface.Name, dst, area, []packet.LSA{out})
	}
}

// eligibleInterface is the send-side counterpart of shouldDropByArea: an ABR must not flood
// AS-External / ASBR-Summary into a stub or NSSA area, and an NSSA-LSA is flooded only within
// its own NSSA. AS-External is AS-wide (no area match); all others are area-scoped. The type
// classification is address-family-neutral (OSPFv2 Type 5/4/7 or OSPFv3 0x4005/0x2004/0x2007).
func eligibleInterface(iface InterfaceInfo, area types.AreaID, typ types.LSType) bool {
	stubLike := iface.AreaType == types.AreaTypeStub || iface.AreaType == types.AreaTypeNSSA
	switch {
	// RFC 5250 Section 3.1: Type-11 opaque flooding scope equals Type-5 AS-External --
	// AS-wide, but never over virtual links or into stub/NSSA areas (RFC 2328 §13.3).
	// Type-10 opaque is area-scoped and Type-9 opaque is link-scoped (floodLink), so only the
	// AS-wide types take this branch; Type-10 falls to the area-scoped default below.
	case isASWideType(typ):
		return !stubLike && iface.NetworkType != types.NetworkVirtual
	case typ.InterAreaRouter():
		return iface.AreaID == area && !stubLike
	case typ.NSSA():
		return iface.AreaID == area && iface.AreaType == types.AreaTypeNSSA
	default:
		return iface.AreaID == area
	}
}

func firstNonZero(a, b uint16) uint16 {
	if a != 0 {
		return a
	}
	return b
}

// allSPFRoutersV6 / allDRoutersV6 are the OSPFv3 link-local multicast groups (RFC 5340
// sec 2.9), the IPv6 equivalents of OSPFv2's 224.0.0.5 / 224.0.0.6.
var (
	allSPFRoutersV6 = netip.MustParseAddr("ff02::5")
	allDRoutersV6   = netip.MustParseAddr("ff02::6")
)

func floodDestination(iface InterfaceInfo) netip.Addr {
	toDRouters := iface.NetworkType == types.NetworkBroadcast &&
		iface.State != InterfaceStateDR && iface.State != InterfaceStateBackup
	if iface.IsV6 {
		if toDRouters {
			return allDRoutersV6
		}
		return allSPFRoutersV6
	}
	if toDRouters {
		return transport.AllDRouters
	}
	return transport.AllSPFRouters
}

// queueRetransmit is queueRetransmitLocked for a caller that does not hold d.mu.
func (d *LSDB) queueRetransmit(area types.AreaID, nbr NeighborKey, h packet.LSAHeader, raw []byte) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.queueRetransmitLocked(area, nbr, h, bytes.Clone(raw))
}

// queueRetransmitLocked puts a copy of the LSA with header h and encoded bytes raw on the
// retransmission list of nbr, in place of any other instance of it there. It reports false when
// the list is full. The list keeps raw, so the caller MUST NOT change it afterward,
// and lists can share it: nothing writes to the bytes of an entry on a list. The
// caller MUST hold d.mu.
func (d *LSDB) queueRetransmitLocked(area types.AreaID, nbr NeighborKey, h packet.LSAHeader, raw []byte) bool {
	lst := d.retransmit[nbr]
	if lst == nil {
		lst = make(map[types.LSAKey]*retransmitEntry)
		d.retransmit[nbr] = lst
	}
	key := h.Key()
	if lst[key] == nil && len(lst) >= MaxRetransmitPerNeighbor {
		return false
	}
	now := d.now()
	// RFC 2328 §13.5: a flooded LSA is retransmitted every RxmtInterval until acknowledged;
	// the FIRST retransmission waits a full interval after the initial flood. Stamp the queue
	// time so RetransmitTick does not resend on its very next tick (last left zero would).
	lst[key] = &retransmitEntry{area: area, key: key, lsa: h, held: newEntry(h, raw, now, false), last: now}
	return true
}

// QueueDatabaseCopy puts the database copy of key on the retransmission list of the neighbor
// router on iface, whose area is area, and reports whether it did. The neighbor machine calls
// it for the MaxAge LSAs its Database summary list leaves out. It reads no topology, so the
// caller may hold the neighbor table's lock. Safe for concurrent use.
//
// RFC 2328 Section 14: "When creating a Database summary list for a newly forming adjacency,
// any MaxAge LSAs present in the link state database are added to the neighbor's Link state
// retransmission list instead of the neighbor's Database summary list."
func (d *LSDB) QueueDatabaseCopy(iface string, area types.AreaID, router types.RouterID, key types.LSAKey) bool {
	var lsa packet.LSA
	var ok bool
	if key.Type.LinkLocal() {
		lsa, ok = d.LookupLinkLSA(iface, key)
	} else {
		lsa, ok = d.LookupLSA(area, key)
	}
	if !ok {
		return false
	}
	return d.queueRetransmit(area, NeighborKey{Interface: iface, RouterID: router}, lsa.Header, lsa.RawBytes)
}

func (d *LSDB) clearRetransmit(nbr NeighborKey, area types.AreaID, h packet.LSAHeader) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	lst := d.retransmit[nbr]
	if lst == nil {
		return false
	}
	entry := lst[h.Key()]
	if entry == nil {
		return false
	}
	if entry.area != area {
		return false
	}
	if !SameInstance(h, entry.lsa) {
		return false
	}
	delete(lst, h.Key())
	if len(lst) == 0 {
		delete(d.retransmit, nbr)
	}
	return true
}

// RetransmitPending reports whether key is currently queued for retransmission to nbr.
// Safe for concurrent use. An interface teardown (ReleaseLink) or a newer received LSA
// (removeFromAllRetransmit, removeFromLinkRetransmit) also clears retransmit entries without
// an LSAck, so callers waiting for acknowledgement MUST pair this with a neighbor-liveness
// check.
func (d *LSDB) RetransmitPending(nbr NeighborKey, key types.LSAKey) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	lst := d.retransmit[nbr]
	if lst == nil {
		return false
	}
	return lst[key] != nil
}

// GraceQueued returns the last self-originated Grace-LSA header queued for nbr under
// key, and whether one was recorded. The record is not cleared by acknowledgement or
// ReleaseLink, so a caller can check whether a specific originated instance was queued
// even when an LSAck or interface teardown raced ahead of the check.
// Safe for concurrent use.
func (d *LSDB) GraceQueued(nbr NeighborKey, key types.LSAKey) (packet.LSAHeader, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	byKey := d.graceQueued[nbr]
	if byKey == nil {
		return packet.LSAHeader{}, false
	}
	h, ok := byKey[key]
	return h, ok
}

// SameInstance reports whether a and b identify the same LSA instance (key, sequence
// number, checksum, and length per RFC 2328 Section 13.1).
func SameInstance(a, b packet.LSAHeader) bool {
	return a.Key() == b.Key() && a.Sequence == b.Sequence && a.Checksum == b.Checksum && a.Length == b.Length
}

func (d *LSDB) removeFromAllRetransmit(area types.AreaID, key types.LSAKey) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for nbr, lst := range d.retransmit {
		if entry := lst[key]; entry != nil && (isASWideType(key.Type) || entry.area == area) {
			delete(lst, key)
		}
		if len(lst) == 0 {
			delete(d.retransmit, nbr)
		}
	}
}

// removeFromLinkRetransmit takes the link-scope LSA key off the retransmit lists of the
// neighbors on iface. Another link can hold another LSA under the same key (one neighbor sends
// its OSPFv2 Grace-LSA on each of its links, with one Link State ID), so its lists are kept.
func (d *LSDB) removeFromLinkRetransmit(iface string, key types.LSAKey) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for nbr, lst := range d.retransmit {
		if nbr.Interface != iface {
			continue
		}
		delete(lst, key)
		if len(lst) == 0 {
			delete(d.retransmit, nbr)
		}
	}
}

// RetransmitTick resends every LSA still on retransmit lists whose interval is
// due. Tests call this directly; the engine runs it from its timer loop.
func (d *LSDB) RetransmitTick(now time.Time) int {
	ifs := d.topologySnapshot()
	ifaceByName := make(map[string]*InterfaceInfo, len(ifs))
	for idx := range ifs {
		ifaceByName[ifs[idx].Name] = &ifs[idx]
	}
	type send struct {
		iface string
		dst   netip.Addr
		area  types.AreaID
		lsa   packet.LSA
	}
	var sends []send
	d.mu.Lock()
	for nbr, lst := range d.retransmit {
		iface, ok := ifaceByName[nbr.Interface]
		if !ok || !hasFloodEligibleNeighbor(*iface, nbr.RouterID) {
			delete(d.retransmit, nbr)
			continue
		}
		interval := time.Duration(firstNonZero(iface.RetransmitInterval, 5)) * time.Second
		for key, entry := range lst {
			if !entry.last.IsZero() && now.Sub(entry.last) < interval {
				continue
			}
			if len(entry.held.raw) < types.LSAHeaderLen {
				delete(lst, key)
				continue
			}
			// Re-stamp the LS age and resend the stored raw verbatim. Do NOT decode the
			// body: the retransmit list spans every LSA family including OSPFv3 Link-LSAs
			// (type 0x0008), and routing raw through the OSPFv2 codec (packet.DecodeLSA)
			// fails on any v6 LSA and would silently drop it from the list, breaking RFC
			// 2328 sec 13.5 reliable flooding. The neutral header was captured at queue time
			// (entry.lsa); the encoders re-emit RawBytes verbatim, so no body decode is
			// needed (mirrors Entry.LSA and the flood-send path).
			//
			// RFC 2328 Section 14: "An LSA's LS age field is incremented while it is
			// contained in a router's database." The copy on the list is the database copy
			// (Section 13 step 8), so it leaves with the age it reached while held, plus
			// InfTransDelay per Section 13.3 (5); Raw stops the sum at MaxAge.
			delay := firstNonZero(iface.TransmitDelay, 1)
			raw := entry.held.Raw(now, delay)
			hdr := entry.lsa
			hdr.Age = entry.held.age(now).Add(delay)
			lsa := packet.LSA{Header: hdr, Body: raw[types.LSAHeaderLen:], RawBytes: raw}
			entry.sent = true
			entry.last = now
			sends = append(sends, send{iface: nbr.Interface, dst: neighborAddr(*iface, nbr.RouterID), area: entry.area, lsa: lsa})
			d.mRetransmissions.With(areaLabel(entry.area), d.metricInstanceLocked()).Inc()
		}
	}
	d.mu.Unlock()
	for i := range sends {
		s := &sends[i]
		d.sendLSUpdate(s.iface, s.dst, s.area, []packet.LSA{s.lsa})
	}
	return len(sends)
}

func hasFloodEligibleNeighbor(iface InterfaceInfo, router types.RouterID) bool {
	for _, n := range iface.Neighbors {
		if n.RouterID == router && isFloodEligibleNeighborState(n.State) {
			return true
		}
	}
	return false
}

func isFloodEligibleNeighborState(state string) bool {
	switch state {
	case NeighborStateExchange, NeighborStateLoading, NeighborStateFull:
		return true
	default:
		return false
	}
}

// hasExchangeOrLoadingForKey reports whether topology lists a neighbor in state Exchange or Loading
// in the flooding scope of key, which is an LSA of area.
func hasExchangeOrLoadingForKey(topology []InterfaceInfo, area types.AreaID, key types.LSAKey) bool {
	for idx := range topology {
		iface := &topology[idx]
		if isASWideType(key.Type) {
			if !eligibleInterface(*iface, area, key.Type) {
				continue
			}
		} else if iface.AreaID != area {
			continue
		}
		if hasExchangeOrLoadingNeighbor(iface) {
			return true
		}
	}
	return false
}

// hasExchangeOrLoadingNeighbor reports whether a neighbor on iface is in state Exchange or
// Loading, the two states RFC 2328 Section 13 (4) and Section 14 name.
func hasExchangeOrLoadingNeighbor(iface *InterfaceInfo) bool {
	for _, n := range iface.Neighbors {
		if n.State == NeighborStateExchange || n.State == NeighborStateLoading {
			return true
		}
	}
	return false
}

func neighborAddr(iface InterfaceInfo, router types.RouterID) netip.Addr {
	for _, n := range iface.Neighbors {
		if n.RouterID == router && n.Address.IsValid() {
			return n.Address
		}
	}
	return floodDestination(iface)
}

// ackForReceive applies the RFC 2328 Table 19 acknowledgment decision. floodedBack is true
// when the LSA was flooded back out the receiving interface (§13.3) -- then no ack is sent.
// duplicate is true for a same-instance (Equal) LSA; impliedAck is true when that duplicate
// was on the receiving adjacency's retransmit list (step 7a, already cleared by the caller).
func (d *LSDB) ackForReceive(in ReceiveInput, h packet.LSAHeader, duplicate, impliedAck, floodedBack bool) {
	if floodedBack {
		return // Table 19: flooded back out the receiving interface -> no acknowledgment
	}
	iface, _ := d.interfaceByName(in.Interface)
	isBackup := iface.State == InterfaceStateBackup
	fromDR := in.RouterID == iface.DR
	switch {
	case duplicate && !impliedAck:
		// Duplicate not treated as an implied ack -> direct ack in every interface state.
		d.sendAck(in.Interface, in.Src, in.AreaID, []packet.LSAHeader{h})
	case duplicate:
		// Duplicate treated as an implied ack -> the Backup acks (delayed) only when the LSA
		// came from the DR; every other state sends no acknowledgment.
		if isBackup && fromDR {
			d.queueDelayedAck(in.Interface, h)
		}
	default:
		// More recent, not flooded back -> the Backup acks (delayed) only when from the DR;
		// every other state sends a delayed acknowledgment.
		if !isBackup || fromDR {
			d.queueDelayedAck(in.Interface, h)
		}
	}
}

func (d *LSDB) queueDelayedAck(iface string, h packet.LSAHeader) {
	d.mu.Lock()
	defer d.mu.Unlock()
	acks := d.delayedAck[iface]
	if acks == nil {
		acks = make(map[types.LSAKey]packet.LSAHeader)
		d.delayedAck[iface] = acks
	}
	if acks[h.Key()] == (packet.LSAHeader{}) && len(acks) >= MaxDelayedAcksPerIface {
		return
	}
	acks[h.Key()] = h
}

// FlushDelayedAcks sends coalesced delayed acknowledgements on interface.
func (d *LSDB) FlushDelayedAcks(ifaceName string) int {
	d.mu.Lock()
	acks := d.delayedAck[ifaceName]
	if len(acks) == 0 {
		d.mu.Unlock()
		return 0
	}
	headers := make([]packet.LSAHeader, 0, len(acks))
	for _, h := range acks {
		headers = append(headers, h)
	}
	delete(d.delayedAck, ifaceName)
	d.mu.Unlock()
	iface, ok := d.interfaceByName(ifaceName)
	if !ok {
		return 0
	}
	if isNonBroadcastNetwork(iface.NetworkType) {
		// NBMA / non-broadcast point-to-multipoint: acknowledge to each Flood-eligible
		// neighbor by unicast rather than to a multicast group (RFC 2328 §13.3).
		for _, nbr := range iface.Neighbors {
			if isFloodEligibleNeighborState(nbr.State) && nbr.Address.IsValid() {
				d.sendAck(ifaceName, nbr.Address, iface.AreaID, headers)
			}
		}
		return len(headers)
	}
	d.sendAck(ifaceName, floodDestination(iface), iface.AreaID, headers)
	return len(headers)
}

// isNonBroadcastNetwork reports whether an interface floods by per-neighbor unicast
// (NBMA and point-to-multipoint) rather than to a multicast group.
func isNonBroadcastNetwork(networkType string) bool {
	return networkType == types.NetworkNBMA || networkType == types.NetworkPointToMultipoint
}

// PacketEncoder encodes the LSDB's outgoing flooded LSUpdate and LSAck packets for the
// address family. The default (v4PacketEncoder) encodes OSPFv2 (ospf/packet); the engine
// injects an OSPFv3 encoder for the IPv6 family so flooded updates and acks go out as
// OSPFv3 -- a raw IPv6 socket rejects an OSPFv2 (version 2) packet.
type PacketEncoder interface {
	EncodeLSUpdate(routerID types.RouterID, areaID types.AreaID, u packet.LSUpdate) []byte
	EncodeLSAck(routerID types.RouterID, areaID types.AreaID, a packet.LSAck) []byte
}

// v4PacketEncoder is the OSPFv2 LSDB packet encoder (the default). instanceID is the
// engine's RFC 6549 OSPFv2 Instance ID, stamped into the flooded LSUpdate/LSAck common
// header (offset 14); 0 is the base instance and its bytes are identical to base OSPFv2.
type v4PacketEncoder struct {
	instanceID uint8
}

// NewV4PacketEncoder returns the OSPFv2 LSDB packet encoder for the given Instance ID
// (RFC 6549). The engine installs it via SetPacketEncoder for a non-base instance; the
// base instance uses the zero-value default.
func NewV4PacketEncoder(instanceID uint8) PacketEncoder {
	return v4PacketEncoder{instanceID: instanceID}
}

func (e v4PacketEncoder) EncodeLSUpdate(routerID types.RouterID, areaID types.AreaID, u packet.LSUpdate) []byte {
	p := packet.Packet{Header: packet.Header{RouterID: routerID, AreaID: areaID, InstanceID: e.instanceID}, LSUpdate: &u}
	buf := make([]byte, p.EncodedLen())
	p.WriteTo(buf, 0)
	return buf
}

func (e v4PacketEncoder) EncodeLSAck(routerID types.RouterID, areaID types.AreaID, a packet.LSAck) []byte {
	p := packet.Packet{Header: packet.Header{RouterID: routerID, AreaID: areaID, InstanceID: e.instanceID}, LSAck: &a}
	buf := make([]byte, p.EncodedLen())
	p.WriteTo(buf, 0)
	return buf
}

func (d *LSDB) packetEncoder() PacketEncoder {
	if d.encoder != nil {
		return d.encoder
	}
	return v4PacketEncoder{}
}

// floodCopy returns the copy of lsa that goes into an outgoing Link State Update on an
// interface whose InfTransDelay is transmitDelay. lsa itself is left untouched: it is the
// copy queued for retransmission, which ages while held and gets its own increment when
// RetransmitTick sends it, so the bump is counted once per transmission.
//
// RFC 2328 Section 13.3 (5): "The LSA's LS age must be incremented by InfTransDelay (which
// must be > 0) when it is copied into the outgoing Link State Update packet (until the LS
// age field reaches the maximum value of MaxAge)." LSAge.Add stops at MaxAge, and an unset
// delay counts as 1 so the increment is never 0 (the retransmit path uses the same floor).
func floodCopy(lsa packet.LSA, transmitDelay uint16) packet.LSA {
	raw := make([]byte, len(lsa.RawBytes))
	copy(raw, lsa.RawBytes)
	out := lsa
	out.Header.Age = lsa.Header.Age.Add(firstNonZero(transmitDelay, 1))
	out.Header.Age.WriteTo(raw, 0)
	out.Body = raw[types.LSAHeaderLen:]
	out.RawBytes = raw
	return out
}

func (d *LSDB) sendDirectLSUpdate(iface string, dst netip.Addr, area types.AreaID, entry *Entry, transmitDelay uint16) {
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

func (d *LSDB) sendLSUpdate(iface string, dst netip.Addr, area types.AreaID, lsas []packet.LSA) {
	if len(lsas) == 0 || !dst.IsValid() {
		return
	}
	d.mu.RLock()
	tx := d.tx
	routerID := d.selfRouter
	enc := d.packetEncoder()
	d.mu.RUnlock()
	if tx == nil {
		return
	}
	buf := enc.EncodeLSUpdate(routerID, area, packet.LSUpdate{LSAs: lsas})
	// RFC 2328 Section 8.1
	_ = tx(iface, d.linkDestination(iface, dst), buf)
	d.NoteUpdateSent(iface, area, lsas)
	d.mUpdatesSent.With(iface, d.metricInstance()).Inc()
}

// NoteUpdateSent records that lsas, copies of the LSAs of this database, left now in a Link State
// Update on iface, whose area is area. The database calls it for the updates it sends, and the
// neighbor machine for its answers to Link State Requests. An instance the database has replaced
// since is not recorded. The caller MUST NOT hold d.mu. Safe for concurrent use.
func (d *LSDB) NoteUpdateSent(iface string, area types.AreaID, lsas []packet.LSA) {
	now := d.now()
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range lsas {
		h := &lsas[i].Header
		key := h.Key()
		store := d.storeOnLocked(iface, area, key)
		if store == nil {
			continue
		}
		entry := store.entries[key]
		if entry == nil {
			continue
		}
		if entry.header.Sequence == h.Sequence {
			entry.sentAt = now
		}
	}
}

// sentTooRecently reports whether entry, the database copy of an LSA of which an older instance
// was received, left in a Link State Update less than MinLSArrival ago. It is then not sent back.
//
// RFC 2328 Section 13 (8): "Otherwise, as long as the database copy has not been sent in a Link
// State Update within the last MinLSArrival seconds, send the database copy back to the sending
// neighbor, encapsulated within a Link State Update Packet."
func (d *LSDB) sentTooRecently(entry *Entry) bool {
	now := d.now()
	d.mu.RLock()
	defer d.mu.RUnlock()
	if entry.sentAt.IsZero() {
		return false
	}
	return now.Sub(entry.sentAt) < d.timers.MinLSArrival
}

func (d *LSDB) sendAck(iface string, dst netip.Addr, area types.AreaID, headers []packet.LSAHeader) {
	if len(headers) == 0 || !dst.IsValid() {
		return
	}
	d.mu.RLock()
	tx := d.tx
	routerID := d.selfRouter
	enc := d.packetEncoder()
	d.mu.RUnlock()
	if tx == nil {
		return
	}
	buf := enc.EncodeLSAck(routerID, area, packet.LSAck{Headers: headers})
	// RFC 2328 Section 8.1
	_ = tx(iface, d.linkDestination(iface, dst), buf)
	d.mAcksSent.With(iface, d.metricInstance()).Inc()
}

// linkDestination is the IP destination of a Link State Update or a Link State
// Acknowledgment the database sends on iface toward dst, which is either a
// group already or the address of the one neighbor the packet answers (the
// source of the packet that prompted it, or the neighbor a retransmission is
// owed to). transport.PacketDestination carries the rule and its quote: on a
// point-to-point network that neighbor is reached through AllSPFRouters.
// A group is returned unchanged before the interface lookup, so a flood pays
// nothing for it. An interface the topology no longer lists keeps dst, the
// address the caller chose, because no network type is known to change it.
func (d *LSDB) linkDestination(iface string, dst netip.Addr) netip.Addr {
	if dst.IsMulticast() {
		return dst
	}
	info, ok := d.interfaceByName(iface)
	if !ok {
		return dst
	}
	return transport.PacketDestination(info.NetworkType, dst)
}

// deletePurgedIfAcked is deletePurged on the topology of this moment, for one LSA.
func (d *LSDB) deletePurgedIfAcked(area types.AreaID, key types.LSAKey) {
	d.deletePurged(d.topologySnapshot(), area, key)
}

// deletePurged removes the flushed area-scope or AS-scope LSA key once nothing retains it. The
// caller takes topology, so that one snapshot serves every LSA of an aging tick.
//
// RFC 2328 Section 14: "A MaxAge LSA must be removed immediately from the router's link state
// database as soon as both a) it is no longer contained on any neighbor Link state
// retransmission lists and b) none of the router's neighbors are in states Exchange or
// Loading."
func (d *LSDB) deletePurged(topology []InterfaceInfo, area types.AreaID, key types.LSAKey) {
	retainForLoading := hasExchangeOrLoadingForKey(topology, area, key)
	d.mu.Lock()
	store := d.dbForLocked(area, key)
	entry := store.entries[key]
	if entry == nil || !entry.purged {
		d.mu.Unlock()
		return
	}
	for _, lst := range d.retransmit {
		if entry := lst[key]; entry != nil && (isASWideType(key.Type) || entry.area == area) {
			d.mu.Unlock()
			return
		}
	}
	if retainForLoading {
		d.mu.Unlock()
		return
	}
	if entry.self {
		// Drop the own-sequence record once a self-LSA is purged AND removed (fully acked): the
		// instance is gone from the domain, so a later re-origination correctly restarts from
		// InitialSequenceNumber. This deletes the key rather than leaving a stale/zeroed entry,
		// matching the link-scope path's cleanup.
		delete(d.own[area], key)
	}
	delete(store.entries, key)
	d.endInjectionLocked(refInArea(area, key))
	store.rebuildSortedLocked()
	d.publishSizeMetricLocked(area, key.Type)
	d.mu.Unlock()
	d.notifyChange(area)
}
