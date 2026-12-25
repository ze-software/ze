// Design: docs/architecture/ospf/ospf-7-lsdb-flooding.md -- per-area OSPFv2 LSDB store.
// RFC 2328 Section 12: LSA identity and area scoping.

package lsdb

import (
	"bytes"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// MaxLSAsPerArea bounds one area's LSDB against a hostile flood of distinct keys.
const MaxLSAsPerArea = 16384

// MaxASExternalLSAs bounds the AS-wide Type 5 store. It is a var (not a const) so the
// capacity-rejection path -- which only fires at 16384 entries, far too many to fill via
// the public API in a test -- can be exercised by lowering it; production never mutates it.
var MaxASExternalLSAs = 16384

// MaxOpaqueASLSAs bounds the AS-wide Type 11 opaque store against a hostile flood of
// distinct opaque keys (RFC 5250 §8 DoS bound). A var for the same test reason as
// MaxASExternalLSAs; production never mutates it.
var MaxOpaqueASLSAs = 16384

type areaDB struct {
	entries map[types.LSAKey]*Entry
	sorted  []types.LSAKey
}

func newAreaDB() *areaDB { return &areaDB{entries: make(map[types.LSAKey]*Entry)} }

func (d *areaDB) rebuildSortedLocked() {
	keys := make([]types.LSAKey, 0, len(d.entries))
	for k := range d.entries {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Less(keys[j]) })
	d.sorted = keys
}

// LSDB stores OSPF LSAs. Area-scoped LSAs live in their area DB, Type 5
// AS-External LSAs live once in the AS-wide DB, and OSPFv3 Link-LSAs live in a
// per-interface link-scope DB keyed by the local interface name.
type LSDB struct {
	mu sync.RWMutex

	areas      map[types.AreaID]*areaDB
	asExternal *areaDB
	// asOpaque is the AS-wide (Type 11) opaque-LSA store, parallel to asExternal.
	// RFC 5250 §3.1: Type-11 opaque LSAs flood AS-wide like Type-5 AS-External-LSAs, so
	// they live once in a single AS-wide store, not per-area.
	asOpaque  *areaDB
	links     map[string]*areaDB
	linkAreas map[string]types.AreaID
	areaTypes map[types.AreaID]string
	// nssaTranslator[area] is true when this router advertises the RFC 3101 Nt-bit for
	// that NSSA (it is an attached NSSA whose translate role is `always`); combined
	// with ABR status at origination time to set the Router-LSA Nt-bit.
	nssaTranslator map[types.AreaID]bool
	now            func() time.Time

	selfRouter types.RouterID
	timers     TimerConfig
	topology   TopologyFunc
	tx         TxFunc
	encoder    PacketEncoder
	onChange   func(types.AreaID)
	// selfFlushSuppress (OSPF Graceful Restart, RFC 3623 sec 2) suppresses the fight-back
	// flush of received self-LSAs while the restarting router is in-restart, so its
	// pre-restart LSAs are kept. contentChangeObserver notifies OSPF GR of each content-
	// changing install for the helper's sec 3.2 strict-LSA-checking exit. Both nil until the
	// engine wires them; the store/flood path never depends on them.
	selfFlushSuppress     func() bool
	contentChangeObserver func(types.AreaID, types.LSType)
	// opaqueDelivery is invoked (outside the lock) on every newer opaque-LSA install so
	// the engine can deliver it to the registered consumer (RFC 5250 §3). nil until the
	// engine wires it; the store/flood path never depends on it.
	opaqueDelivery func(OpaqueDelivery)
	// receiveValidator rejects malformed application bodies before any receive
	// side effect. It runs outside mu and is independent of opaque delivery.
	receiveValidator ReceiveValidator

	retransmit map[NeighborKey]map[types.LSAKey]*retransmitEntry
	// graceQueued records the last self-originated Grace-LSA header queued for
	// retransmission to each neighbor key. Guarded by mu. Replaced by a later flood
	// of the same key to that neighbor and NOT cleared by clearRetransmit,
	// removeFromAllRetransmit, or ReleaseLink so the restart-kind drain can verify
	// that this origination was queued even if an LSAck or teardown raced.
	graceQueued map[NeighborKey]map[types.LSAKey]packet.LSAHeader
	delayedAck  map[string]map[types.LSAKey]packet.LSAHeader
	own         map[types.AreaID]map[types.LSAKey]ownRecord
	linkOwn     map[string]map[types.LSAKey]ownRecord

	// injected records the LSAs an operator injected, which no origination pass may touch
	// (injected.go), and onInjected hears of each change to it. Both are guarded by mu.
	// injectMu serializes the injections and withdrawals themselves, and is taken before mu.
	injected   map[lsaRef]struct{}
	onInjected func(key types.LSAKey, delta float64)
	// injectClosed, guarded by injectMu, refuses every injection after EndInjections.
	injectMu     sync.Mutex
	injectClosed bool
	// retiredRouter is the Router ID this router gave up last (router_id.go). Nothing is
	// originated under it. Zero when there is none, and when the router took it back.
	retiredRouter types.RouterID

	mLSAs            metrics.GaugeVec
	mOriginations    metrics.CounterVec
	mRefreshes       metrics.CounterVec
	mPurges          metrics.CounterVec
	mUpdatesSent     metrics.CounterVec
	mUpdatesReceived metrics.CounterVec
	mAcksSent        metrics.CounterVec
	mRetransmissions metrics.CounterVec
	networkInstance  string
	seenMu           sync.Mutex
	seenLSAs         map[[2]string]struct{}
}

// TimerConfig carries the RFC fixed timers plus per-interface defaults. Tests can
// shorten these without sleeping.
type TimerConfig struct {
	MinLSArrival  time.Duration
	MinLSInterval time.Duration
}

// defaultTimers returns RFC 2328 default timer values for LSDB operations.
func defaultTimers() TimerConfig {
	return TimerConfig{
		MinLSArrival:  time.Second,
		MinLSInterval: 5 * time.Second,
	}
}

// New constructs an empty OSPFv2 LSDB. now may be nil, in which case time.Now is
// used. Metrics are no-ops until SetMetrics is called.
func New(now func() time.Time) *LSDB {
	if now == nil {
		now = time.Now
	}
	nop := metrics.NopRegistry{}
	return &LSDB{
		areas:            make(map[types.AreaID]*areaDB),
		asExternal:       newAreaDB(),
		asOpaque:         newAreaDB(),
		links:            make(map[string]*areaDB),
		linkAreas:        make(map[string]types.AreaID),
		areaTypes:        make(map[types.AreaID]string),
		nssaTranslator:   make(map[types.AreaID]bool),
		now:              now,
		timers:           defaultTimers(),
		retransmit:       make(map[NeighborKey]map[types.LSAKey]*retransmitEntry),
		graceQueued:      make(map[NeighborKey]map[types.LSAKey]packet.LSAHeader),
		delayedAck:       make(map[string]map[types.LSAKey]packet.LSAHeader),
		own:              make(map[types.AreaID]map[types.LSAKey]ownRecord),
		linkOwn:          make(map[string]map[types.LSAKey]ownRecord),
		injected:         make(map[lsaRef]struct{}),
		mLSAs:            nop.GaugeVec("", "", nil),
		mOriginations:    nop.CounterVec("", "", nil),
		mRefreshes:       nop.CounterVec("", "", nil),
		mPurges:          nop.CounterVec("", "", nil),
		mUpdatesSent:     nop.CounterVec("", "", nil),
		mUpdatesReceived: nop.CounterVec("", "", nil),
		mAcksSent:        nop.CounterVec("", "", nil),
		mRetransmissions: nop.CounterVec("", "", nil),
		seenLSAs:         make(map[[2]string]struct{}),
	}
}

// SetSelfRouterID records the local Router ID for self-originated LSA handling. A caller that
// replaces another Router ID MUST call RetireRouterID with that one first.
func (d *LSDB) SetSelfRouterID(id types.RouterID) {
	d.mu.Lock()
	d.selfRouter = id
	if d.retiredRouter == id {
		d.retiredRouter = types.RouterID{}
	}
	d.mu.Unlock()
}

// SetTimers replaces LSDB timers. Zero fields keep the current/default value.
func (d *LSDB) SetTimers(t TimerConfig) {
	d.mu.Lock()
	if t.MinLSArrival > 0 {
		d.timers.MinLSArrival = t.MinLSArrival
	}
	if t.MinLSInterval > 0 {
		d.timers.MinLSInterval = t.MinLSInterval
	}
	d.mu.Unlock()
}

// MinLSInterval returns the minimum time between two originations of one LSA. Safe for
// concurrent use.
func (d *LSDB) MinLSInterval() time.Duration {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.timers.MinLSInterval
}

// SetAreaTypes records config area kinds so AS-external LSAs stay hidden from
// stub and NSSA areas even when Type 5 LSAs exist in the AS-wide store.
func (d *LSDB) SetAreaTypes(areaTypes map[types.AreaID]string) {
	d.mu.Lock()
	d.areaTypes = make(map[types.AreaID]string, len(areaTypes))
	for area, kind := range areaTypes {
		if kind == "" {
			kind = types.AreaTypeNormal
		}
		d.areaTypes[area] = kind
	}
	d.mu.Unlock()
}

// SetNSSATranslatorAreas records the NSSA areas for which this router advertises the
// RFC 3101 Nt-bit (attached NSSAs whose translate role is `always`). At Router-LSA
// origination the bit is set only when this router is also an ABR for the area.
func (d *LSDB) SetNSSATranslatorAreas(areas map[types.AreaID]bool) {
	d.mu.Lock()
	d.nssaTranslator = make(map[types.AreaID]bool, len(areas))
	for area, on := range areas {
		if on {
			d.nssaTranslator[area] = true
		}
	}
	d.mu.Unlock()
}

// isNSSATranslatorArea reports whether this router advertises the Nt-bit for area.
func (d *LSDB) isNSSATranslatorArea(area types.AreaID) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.nssaTranslator[area]
}

// SetTopology wires a live topology snapshot provider used by origination and
// flooding. The LSDB stores only values returned by the function.
func (d *LSDB) SetTopology(fn TopologyFunc) {
	d.mu.Lock()
	d.topology = fn
	d.mu.Unlock()
}

// SetTx wires OSPF packet transmission. The transport owns raw sockets; LSDB only
// builds packet bytes and asks for a send.
func (d *LSDB) SetTx(tx TxFunc) {
	d.mu.Lock()
	d.tx = tx
	d.mu.Unlock()
}

// ReceiveValidator checks a decoded LSA's application body before receive-side
// storage, acknowledgements, self-originated handling or flooding. A nil validator
// leaves application bodies uninterpreted. The callback runs outside the LSDB lock.
type ReceiveValidator func(packet.LSAHeader, []byte) error

// SetReceiveValidator installs the application's receive validator.
// Safe for concurrent use; a received update uses one snapshot of the callback.
func (d *LSDB) SetReceiveValidator(validate ReceiveValidator) {
	d.mu.Lock()
	d.receiveValidator = validate
	d.mu.Unlock()
}

// SetPacketEncoder installs the address-family encoder for flooded LSUpdate / LSAck packets.
// The engine calls this for the OSPFv3 family; OSPFv2 uses the default (nil -> v4PacketEncoder).
func (d *LSDB) SetPacketEncoder(enc PacketEncoder) {
	d.mu.Lock()
	d.encoder = enc
	d.mu.Unlock()
}

// SetOnChange wires the SPF trigger. The callback runs after the LSDB lock is
// released and may re-enter the LSDB through the SPF Source interface.
func (d *LSDB) SetOnChange(fn func(types.AreaID)) {
	d.mu.Lock()
	d.onChange = fn
	d.mu.Unlock()
}

func (d *LSDB) notifyChange(area types.AreaID) {
	d.mu.RLock()
	fn := d.onChange
	d.mu.RUnlock()
	if fn != nil {
		fn(area)
	}
}

// SetSelfFlushSuppress wires the OSPF Graceful Restart self-flush suppression predicate
// (RFC 3623 sec 2): while it returns true, a received self-originated LSA the restarting
// router holds no local record of is NOT fight-back-flushed; it is accepted as valid so the
// router keeps its pre-restart LSAs across the restart.
func (d *LSDB) SetSelfFlushSuppress(fn func() bool) {
	d.mu.Lock()
	d.selfFlushSuppress = fn
	d.mu.Unlock()
}

// selfFlushSuppressed reports whether the GR self-flush suppression is active.
func (d *LSDB) selfFlushSuppressed() bool {
	d.mu.RLock()
	fn := d.selfFlushSuppress
	d.mu.RUnlock()
	return fn != nil && fn()
}

// SetContentChangeObserver wires an observer invoked (outside the lock) on every received
// LSA whose install changes the database contents (contentChanged), with the LSA's area and
// type. OSPF Graceful Restart uses it to drive the helper's RFC 3623 sec 3.2
// strict-LSA-checking exit.
func (d *LSDB) SetContentChangeObserver(fn func(types.AreaID, types.LSType)) {
	d.mu.Lock()
	d.contentChangeObserver = fn
	d.mu.Unlock()
}

func (d *LSDB) notifyContentChange(area types.AreaID, lsType types.LSType) {
	d.mu.RLock()
	fn := d.contentChangeObserver
	d.mu.RUnlock()
	if fn != nil {
		fn(area, lsType)
	}
}

// Metric label names for the OSPF LSDB and flooding series.
const (
	labelArea            = "area"
	labelInterface       = "interface"
	labelLSAType         = "type"
	labelNetworkInstance = "network_instance"
)

// SetNetworkInstance records the network_instance Prometheus label value for
// every metric emitted by this LSDB ("default" for the default instance, VRF
// name for a named instance).
func (d *LSDB) SetNetworkInstance(name string) {
	d.mu.Lock()
	d.networkInstance = name
	d.mu.Unlock()
}

func (d *LSDB) metricInstanceLocked() string {
	if d.networkInstance == "" {
		return ni.DefaultName
	}
	return d.networkInstance
}

func (d *LSDB) metricInstance() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.metricInstanceLocked()
}

// DeleteInstanceGauges removes every LSDB size gauge series published for this
// LSDB's network instance when a named VRF is removed.
func (d *LSDB) DeleteInstanceGauges() {
	if d == nil {
		return
	}
	d.mu.RLock()
	mLSAs := d.mLSAs
	inst := d.metricInstanceLocked()
	d.mu.RUnlock()

	d.seenMu.Lock()
	keys := make([][2]string, 0, len(d.seenLSAs))
	for k := range d.seenLSAs {
		keys = append(keys, k)
	}
	clear(d.seenLSAs)
	d.seenMu.Unlock()

	for _, k := range keys {
		mLSAs.Delete(k[0], k[1], inst)
	}
}

func (d *LSDB) setLSASize(areaStr, typStr, inst string, count float64) {
	d.seenMu.Lock()
	d.seenLSAs[[2]string{areaStr, typStr}] = struct{}{}
	d.seenMu.Unlock()
	d.mLSAs.With(areaStr, typStr, inst).Set(count)
}

// SetMetrics registers the OSPF LSDB/flooding series owned by spec ospf-7.
func (d *LSDB) SetMetrics(reg metrics.Registry) {
	if reg == nil {
		return
	}
	d.mu.Lock()
	d.mLSAs = reg.GaugeVec("ze_ospf_lsdb_lsas", "Current OSPF LSAs in the link-state database, by area, LSA type, and network instance.", []string{labelArea, labelLSAType, labelNetworkInstance})
	d.mOriginations = reg.CounterVec("ze_ospf_lsa_originations_total", "Total OSPF self-originated LSAs, by LSA type and network instance.", []string{labelLSAType, labelNetworkInstance})
	d.mRefreshes = reg.CounterVec("ze_ospf_lsa_refreshes_total", "Total OSPF self-originated LSA refreshes, by LSA type and network instance.", []string{labelLSAType, labelNetworkInstance})
	d.mPurges = reg.CounterVec("ze_ospf_lsa_purges_total", "Total OSPF LSAs purged at MaxAge, by LSA type and network instance.", []string{labelLSAType, labelNetworkInstance})
	d.mUpdatesSent = reg.CounterVec("ze_ospf_lsupdates_sent_total", "Total OSPF Link State Update packets sent by flooding, by interface and network instance.", []string{labelInterface, labelNetworkInstance})
	d.mUpdatesReceived = reg.CounterVec("ze_ospf_lsupdates_received_total", "Total OSPF Link State Update packets received by flooding, by interface and network instance.", []string{labelInterface, labelNetworkInstance})
	d.mAcksSent = reg.CounterVec("ze_ospf_lsacks_sent_total", "Total OSPF Link State Acknowledgment packets sent by flooding, by interface and network instance.", []string{labelInterface, labelNetworkInstance})
	d.mRetransmissions = reg.CounterVec("ze_ospf_retransmissions_total", "Total OSPF LSA retransmissions by area and network instance.", []string{labelArea, labelNetworkInstance})
	d.mu.Unlock()
	d.publishAllSizeMetrics()
}

// dbForLocked routes an LSA key to its store by flooding scope. RFC 5250 §3.1: a
// Type-11 opaque LSA is AS-wide (its own store, parallel to Type-5 AS-External); a
// Type-10 opaque LSA is area-scoped (the per-area store, the default branch); a Type-9
// opaque LSA is link-scoped and never reaches here -- it routes through installLink like
// the OSPFv3 Type-8 Link-LSA. Type-11 has no scope bits, so ASExternal() is false for it
// and the explicit opaque-AS branch must precede the default per-area routing.
func (d *LSDB) dbForLocked(area types.AreaID, key types.LSAKey) *areaDB {
	switch {
	case key.Type == types.LSTypeOpaqueAS:
		return d.asOpaque
	case key.Type.ASWide():
		return d.asExternal
	default:
		return d.areaForLocked(area)
	}
}

func (d *LSDB) dbForReadLocked(area types.AreaID, key types.LSAKey) *areaDB {
	switch {
	case key.Type == types.LSTypeOpaqueAS:
		return d.asOpaque
	case key.Type.ASWide():
		return d.asExternal
	default:
		return d.areas[area]
	}
}

func (d *LSDB) areaTypeLocked(area types.AreaID) string {
	kind := d.areaTypes[area]
	if kind == "" {
		return types.AreaTypeNormal
	}
	return kind
}

func (d *LSDB) areaForLocked(area types.AreaID) *areaDB {
	adb := d.areas[area]
	if adb == nil {
		adb = newAreaDB()
		d.areas[area] = adb
	}
	return adb
}

// Install validates and stores an LSA. It is idempotent for equal or older LSAs
// so the neighbor loading path can call it after the flooding path installed the
// same instance.
func (d *LSDB) Install(area types.AreaID, lsa packet.LSA) bool {
	if lsa.Header.Type.LinkLocal() {
		// Link-scoped LSAs (OSPFv3 Type 0x0008) live in the per-interface link store, not an
		// area DB; they must be installed via installLink. Reject here so a misrouted caller
		// cannot land a Link-LSA in dbForLocked's area store.
		return false
	}
	res, ok := d.install(area, lsa, false, false)
	if ok && res.Stored {
		d.notifyChange(area)
	}
	return ok
}

type installResult struct {
	Freshness Freshness
	Stored    bool
	Entry     *Entry
	Previous  *Entry
	// TooSoon is true when a newer instance arrived inside MinLSArrival of the last
	// flooded install and was discarded. RFC 2328 Section 13 step 5a: "discard the new
	// LSA (without acknowledging it)", so the receive path treats it as neither a
	// duplicate (no direct ack) nor a newer instance (no flood).
	TooSoon bool
}

// contentChanged reports whether the Newer install res changed the contents of the database.
// A periodic refresh differs from the instance it replaces in LS age, LS sequence number and
// LS checksum alone, and is no change.
//
// RFC 3623 Section 3.2: "the contents of the LSA have changed; this includes LSAs with no
// previous link-state database instance and the flushing of LSAs from the database, but
// excludes periodic LSA refreshes". RFC 2328 Section 13.2 lists the differences: "The LSA's
// Options field has changed.", "One of the LSA instances has LS age set to MaxAge, and the
// other does not.", "The length field in the LSA header has changed." and "The body of the LSA
// (i.e., anything outside the 20-byte LSA header) has changed."
func (d *LSDB) contentChanged(res installResult) bool {
	if res.Previous == nil {
		return true
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	now := d.now()
	before, after := res.Previous.Header(now), res.Entry.Header(now)
	if before.Options != after.Options {
		return true
	}
	if before.Age.IsMaxAge() != after.Age.IsMaxAge() {
		return true
	}
	return !bytes.Equal(res.Previous.raw[types.LSAHeaderLen:], res.Entry.raw[types.LSAHeaderLen:])
}

func (d *LSDB) install(area types.AreaID, lsa packet.LSA, self, enforceMinArrival bool) (installResult, bool) {
	raw, h, ok := normaliseLSA(lsa)
	if !ok {
		return installResult{Freshness: Older}, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.installLocked(area, raw, h, self, enforceMinArrival)
}

// installLocked is install with d.mu already held by the caller. It exists so a
// caller that must atomically install and then mutate the resulting *Entry (e.g.
// installOriginated marking a purge) can hold the lock across both steps; otherwise
// the Entry field write races readers such as SelfExternalCount / Tick that read the
// same fields under the lock.
func (d *LSDB) installLocked(area types.AreaID, raw []byte, h packet.LSAHeader, self, enforceMinArrival bool) (installResult, bool) {
	now := d.now()
	key := h.Key()
	store := d.dbForLocked(area, key)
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
	limit := MaxLSAsPerArea
	switch {
	case key.Type == types.LSTypeOpaqueAS:
		limit = MaxOpaqueASLSAs
	case key.Type.ASWide():
		limit = MaxASExternalLSAs
	}
	if len(store.entries) >= limit {
		return installResult{Freshness: Older}, false
	}
	entry := newEntry(h, raw, now, self)
	store.entries[key] = entry
	store.rebuildSortedLocked()
	d.publishSizeMetricLocked(area, key.Type)
	return installResult{Freshness: Newer, Stored: true, Entry: entry}, true
}

func normaliseLSA(lsa packet.LSA) ([]byte, packet.LSAHeader, bool) {
	if len(lsa.RawBytes) == 0 || lsa.Router != nil || lsa.Network != nil || lsa.Summary != nil || lsa.External != nil || lsa.Opaque != nil {
		buf := make([]byte, lsa.EncodedLen())
		lsa.WriteTo(buf, 0)
		decoded, err := packet.DecodeLSA(buf)
		if err != nil || !decoded.VerifyChecksum() {
			return nil, packet.LSAHeader{}, false
		}
		return buf, decoded.Header, true
	}
	raw := make([]byte, len(lsa.RawBytes))
	copy(raw, lsa.RawBytes)
	// A received LSA (no typed body) carries the header the codec already decoded.
	// Trust it and verify the Fletcher checksum on the raw bytes directly, rather
	// than re-decoding: this path is address-family-agnostic, whereas re-decoding via
	// the OSPFv2 packet.DecodeLSA would misparse an OSPFv3 LSA (its 16-bit scope-typed
	// LS Type sits where OSPFv2 has the Options + LS Type octets). The LSA Fletcher
	// checksum is byte-identical across OSPFv2 and OSPFv3 (RFC 5340 sec A.4.2.1).
	if !packet.VerifyLSAChecksum(raw) {
		return nil, packet.LSAHeader{}, false
	}
	return raw, lsa.Header, true
}

// arrivedTooSoonLocked reports whether held, the database copy of an LSA of which a newer instance
// is received at now, came in by flooding too recently to be replaced. The limit protects a copy
// the database holds. An LSA the database does not hold is installed whenever it comes in, also
// right after its flush was removed. The caller MUST hold d.mu.
//
// RFC 2328 Section 13 (5) (a): "If there is already a database copy, and if the database copy was
// received via flooding and installed less than MinLSArrival seconds ago, discard the new LSA
// (without acknowledging it) and examine the next LSA (if any) listed in the Link State Update
// packet."
func (d *LSDB) arrivedTooSoonLocked(held *Entry, now time.Time) bool {
	if held.self {
		return false
	}
	return now.Sub(held.installedAt) < d.timers.MinLSArrival
}

// Lookup returns the current header for key.
func (d *LSDB) Lookup(area types.AreaID, key types.LSAKey) (packet.LSAHeader, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if key.Type.ASWide() && shouldDropByArea(d.areaTypeLocked(area), key.Type) {
		return packet.LSAHeader{}, false
	}
	store := d.dbForReadLocked(area, key)
	if store == nil {
		return packet.LSAHeader{}, false
	}
	entry := store.entries[key]
	if entry == nil {
		return packet.LSAHeader{}, false
	}
	return entry.Header(d.now()), true
}

// LookupLSA returns a lazy LSA view backed by an owned raw-byte copy.
func (d *LSDB) LookupLSA(area types.AreaID, key types.LSAKey) (packet.LSA, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if key.Type.ASWide() && shouldDropByArea(d.areaTypeLocked(area), key.Type) {
		return packet.LSA{}, false
	}
	store := d.dbForReadLocked(area, key)
	if store == nil {
		return packet.LSA{}, false
	}
	entry := store.entries[key]
	if entry == nil {
		return packet.LSA{}, false
	}
	return entry.LSA(d.now())
}

// Summary returns sorted LSA headers visible to the given area. Type 5 AS-wide
// LSAs, then Type 11 AS-wide opaque LSAs, are appended after area-scoped entries.
// Type 10 opaque LSAs already live in the per-area store, so they appear in the
// area-scoped section; Type 9 opaque LSAs are link-scoped and summarized per interface.
func (d *LSDB) Summary(area types.AreaID) []packet.LSAHeader {
	d.mu.RLock()
	defer d.mu.RUnlock()
	now := d.now()
	areaDB := d.areas[area]
	includeExternal := !shouldDropByArea(d.areaTypeLocked(area), types.LSTypeASExternal)
	// RFC 5250 §3.1: Type-11 opaque LSAs share Type-5's AS-wide scope, so they are
	// excluded from a stub/NSSA area's database summary exactly as Type 5 is.
	includeOpaqueAS := !shouldDropByArea(d.areaTypeLocked(area), types.LSTypeOpaqueAS)
	capacity := 0
	if includeExternal {
		capacity += len(d.asExternal.entries)
	}
	if includeOpaqueAS {
		capacity += len(d.asOpaque.entries)
	}
	if areaDB != nil {
		capacity += len(areaDB.entries)
	}
	out := make([]packet.LSAHeader, 0, capacity)
	if areaDB != nil {
		for _, key := range areaDB.sorted {
			out = append(out, areaDB.entries[key].Header(now))
		}
	}
	if includeExternal {
		for _, key := range d.asExternal.sorted {
			out = append(out, d.asExternal.entries[key].Header(now))
		}
	}
	if includeOpaqueAS {
		for _, key := range d.asOpaque.sorted {
			out = append(out, d.asOpaque.entries[key].Header(now))
		}
	}
	return out
}

// Delete removes an LSA from the relevant store.
func (d *LSDB) Delete(area types.AreaID, key types.LSAKey) bool {
	d.mu.Lock()
	store := d.dbForLocked(area, key)
	if store.entries[key] == nil {
		d.mu.Unlock()
		return false
	}
	delete(store.entries, key)
	store.rebuildSortedLocked()
	d.publishSizeMetricLocked(area, key.Type)
	d.mu.Unlock()
	d.notifyChange(area)
	return true
}

// Snapshot returns a stable CLI/API view of all LSAs.
func (d *LSDB) Snapshot() Snapshot {
	d.mu.RLock()
	defer d.mu.RUnlock()
	now := d.now()
	areas := make([]AreaSnapshot, 0, len(d.areas))
	areaIDs := make([]types.AreaID, 0, len(d.areas))
	for area := range d.areas {
		areaIDs = append(areaIDs, area)
	}
	sort.Slice(areaIDs, func(i, j int) bool { return compareAreaID(areaIDs[i], areaIDs[j]) < 0 })
	for _, area := range areaIDs {
		areas = append(areas, AreaSnapshot{Area: area, LSAs: snapshotEntries(d.areas[area], now, "", false)})
	}
	linkNames := make([]string, 0, len(d.links))
	for name := range d.links {
		linkNames = append(linkNames, name)
	}
	slices.Sort(linkNames)
	links := make([]LinkSnapshot, 0, len(linkNames))
	for _, name := range linkNames {
		links = append(links, LinkSnapshot{Interface: name, LSAs: snapshotEntries(d.links[name], now, name, true)})
	}
	return Snapshot{
		Areas:      areas,
		ASExternal: snapshotEntries(d.asExternal, now, "", false),
		ASOpaque:   snapshotEntries(d.asOpaque, now, "", false),
		Links:      links,
	}
}

func snapshotEntries(store *areaDB, now time.Time, iface string, linkScope bool) []LSASnapshot {
	out := make([]LSASnapshot, 0, len(store.entries))
	for _, key := range store.sorted {
		entry := store.entries[key]
		h := entry.Header(now)
		row := LSASnapshot{
			Type:              h.Type.String(),
			LinkStateID:       h.LinkStateID.String(),
			AdvertisingRouter: h.AdvertisingRouter.String(),
			Sequence:          h.Sequence.String(),
			Age:               h.Age.Age(),
			Checksum:          h.Checksum,
			Length:            h.Length,
		}
		if linkScope {
			row.Interface = iface
			// Only the OSPFv3 Type-8 Link-LSA carries a link-local address at this
			// offset; a Type-9 opaque LSA shares the per-interface store but its body is
			// an opaque payload, so do not misread its bytes as an address.
			if h.Type == types.LSTypeLink {
				if ll, ok := linkLocalFromRaw(entry.raw); ok {
					row.LinkLocalAddress = ll.String()
				}
			}
		}
		out = append(out, row)
	}
	return out
}

// Snapshot is the show/API view consumed by later CLI work.
type Snapshot struct {
	Areas      []AreaSnapshot `json:"areas"`
	ASExternal []LSASnapshot  `json:"as-external"`
	// ASOpaque holds the AS-wide (Type 11) opaque LSAs (RFC 5250 §3.1).
	ASOpaque []LSASnapshot  `json:"as-opaque,omitempty"`
	Links    []LinkSnapshot `json:"links,omitempty"`
}

// AreaSnapshot is one area-scoped LSDB snapshot.
type AreaSnapshot struct {
	Area types.AreaID  `json:"area"`
	LSAs []LSASnapshot `json:"lsas"`
}

// LinkSnapshot is one interface-scoped OSPFv3 Link-LSA database snapshot.
type LinkSnapshot struct {
	Interface string        `json:"interface"`
	LSAs      []LSASnapshot `json:"lsas"`
}

// LSASnapshot is the thin metadata rendered by show ospf database.
type LSASnapshot struct {
	Type              string `json:"type"`
	LinkStateID       string `json:"link-state-id"`
	AdvertisingRouter string `json:"advertising-router"`
	Sequence          string `json:"sequence"`
	Age               uint16 `json:"age"`
	Checksum          uint16 `json:"checksum"`
	Length            uint16 `json:"length"`
	Interface         string `json:"interface,omitempty"`
	LinkLocalAddress  string `json:"link-local-address,omitempty"`
}

func (d *LSDB) publishAllSizeMetrics() {
	d.mu.RLock()
	areas := make(map[types.AreaID][]types.LSType, len(d.areas))
	for area, db := range d.areas {
		seen := make(map[types.LSType]struct{})
		for key := range db.entries {
			seen[key.Type] = struct{}{}
		}
		for typ := range seen {
			areas[area] = append(areas[area], typ)
		}
	}
	// The AS-wide store holds AS-External-LSAs (function code 5) and now also any other
	// AS-scope native LSA (the RFC 7770 Router Information LSA, function code 12), so count
	// only the true externals for the as-external gauge; RI has its own ze_ospf_ri_lsas series.
	asCount := 0
	for key := range d.asExternal.entries {
		if key.Type.ASExternal() {
			asCount++
		}
	}
	opaqueASCount := len(d.asOpaque.entries)
	inst := d.metricInstanceLocked()
	d.mu.RUnlock()
	for area, typesForArea := range areas {
		for _, typ := range typesForArea {
			d.publishSizeMetric(area, typ)
		}
	}
	if asCount > 0 {
		d.setLSASize("as", types.LSTypeASExternal.String(), inst, float64(asCount))
	}
	if opaqueASCount > 0 {
		d.setLSASize("as", types.LSTypeOpaqueAS.String(), inst, float64(opaqueASCount))
	}
}

func (d *LSDB) publishSizeMetricLocked(area types.AreaID, typ types.LSType) {
	areaLabel := area.String()
	count := 0
	switch typ {
	case types.LSTypeASExternal:
		areaLabel = "as"
		for key := range d.asExternal.entries {
			if key.Type == typ {
				count++
			}
		}
	case types.LSTypeOpaqueAS:
		// Type-11 opaque LSAs live in the AS-wide opaque store, counted under the "as" label.
		areaLabel = "as"
		for key := range d.asOpaque.entries {
			if key.Type == typ {
				count++
			}
		}
	case types.LSTypeRouter, types.LSTypeNetwork, types.LSTypeSummaryNetwork,
		types.LSTypeSummaryASBR, types.LSTypeNSSA, types.LSTypeLink,
		types.LSTypeOpaqueLink, types.LSTypeOpaqueArea, types.LSTypeGraceV6:
		for key := range d.areaForLocked(area).entries {
			if key.Type == typ {
				count++
			}
		}
	default:
		// The shared wire type set is open; other types retain the area metric path.
		for key := range d.areaForLocked(area).entries {
			if key.Type == typ {
				count++
			}
		}
	}
	d.setLSASize(areaLabel, typ.String(), d.metricInstanceLocked(), float64(count))
}

func (d *LSDB) publishSizeMetric(area types.AreaID, typ types.LSType) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	d.publishSizeMetricLocked(area, typ)
}

func areaLabel(area types.AreaID) string { return area.String() }
