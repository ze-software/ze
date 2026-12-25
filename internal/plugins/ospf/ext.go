// Design: docs/architecture/ospf/ospf-ext-4-extended-link-prefix.md -- shared state and metrics for the
// RFC 7684 Extended Prefix (Opaque Type 7) and Extended Link (Opaque Type 8) consumers.
// RFC: standards/rfc/short/rfc7684.md (Extended Prefix/Link Opaque LSAs), standards/rfc/short/rfc5250.md sec 5
// (Type-11 originator reachability, consumed from ext-1).
//
// The two consumers register with the ext-1 opaque carrier (registerExtConsumers), read the
// router's advertised prefixes/links from the LSDB self-LSAs to associate the correct Route
// Type / Link Type-ID-Data, and own the ze_ospf_ext_* metric series. This file holds the
// pieces both consumers share: the metric surface, the origination withdraw-tracking state
// (extOriginator), the received-attribute resolver (extReceiver), and the prefix/mask helpers.

package ospf

import (
	"net/netip"
	"sync"

	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// extMetrics is the RFC 7684 ze_ospf_ext_* series (spec-ospf-ext-4), owned by the Extended
// Prefix/Link consumers (distinct from the ext-1 ze_ospf_opaque_* carrier series).
type extMetrics struct {
	prefixLSAs   metrics.GaugeVec   // labels: scope (area/as), network_instance
	linkLSAs     metrics.GaugeVec   // labels: network_instance (always area scope)
	originations metrics.CounterVec // labels: opaque_type (7/8), network_instance
	malformed    metrics.CounterVec // labels: opaque_type (7/8), network_instance
	subtlvErrors metrics.CounterVec // labels: registry (prefix/link), network_instance
}

func nopExtMetrics() extMetrics {
	nop := metrics.NopRegistry{}
	return extMetrics{
		prefixLSAs:   nop.GaugeVec("", "", nil),
		linkLSAs:     nop.GaugeVec("", "", nil),
		originations: nop.CounterVec("", "", nil),
		malformed:    nop.CounterVec("", "", nil),
		subtlvErrors: nop.CounterVec("", "", nil),
	}
}

// setExtMetrics registers the five ze_ospf_ext_* series on the engine's metric registry.
func (e *engine) setExtMetrics(reg metrics.Registry) {
	e.ext = extMetrics{
		prefixLSAs:   reg.GaugeVec("ze_ospf_ext_prefix_lsas", "Current OSPF Extended Prefix Opaque LSAs (RFC 7684 Opaque Type 7), by flooding scope and network instance.", []string{labelScope, labelNetworkInstance}),
		linkLSAs:     reg.GaugeVec("ze_ospf_ext_link_lsas", "Current OSPF Extended Link Opaque LSAs (RFC 7684 Opaque Type 8), by network instance; always area-scoped.", []string{labelNetworkInstance}),
		originations: reg.CounterVec("ze_ospf_ext_originations_total", "Total OSPF Extended Prefix/Link Opaque LSAs originated, by opaque type and network instance.", []string{labelOpaqueType, labelNetworkInstance}),
		malformed:    reg.CounterVec("ze_ospf_ext_malformed_total", "Total malformed OSPF Extended Prefix/Link Opaque LSA bodies rejected on receipt (RFC 7684 sec 5), by opaque type and network instance.", []string{labelOpaqueType, labelNetworkInstance}),
		subtlvErrors: reg.CounterVec("ze_ospf_ext_subtlv_errors_total", "Total registered Extended Prefix/Link sub-TLV codec panics recovered, by registry and network instance.", []string{"registry", labelNetworkInstance}),
	}
	// Fresh tracker for the newly bound gauge so a drained scope label is zeroed on the real
	// series rather than inheriting a stale zeroing from the nop registry.
	e.extPrefixLSAsGauge = newGaugeVecTracker()
}

// sub-TLV error metric registry labels (ze_ospf_ext_subtlv_errors_total{registry=...}).
const (
	extRegistryPrefix = "prefix"
	extRegistryLink   = "link"
)

// registerExtConsumers registers the Extended Prefix (Opaque Type 7) and Extended Link (Opaque
// Type 8) opaque consumers for default-instance engines (spec-ospf-ext-4). Production calls it
// once; tests call it after resetOpaqueConsumers. Type 7 registers with the area scope as its
// default; a per-origination Type 11 (AS) override selects AS scope for an AS-external prefix
// (RFC 7684 sec 2). Type 8 is area-scope only (RFC 7684 sec 3).
func registerExtConsumers(_ *engine) error {
	// spec-ospf-ext-14: wire the Extended Prefix/Link body decoders into the debug detail
	// registry so `show ospf database | limit type opaque-area | recursive` renders them typed.
	registerOpaqueDetailDecoder(packet.ExtPrefixOpaqueType, "extended-prefix", func(b []byte) (any, error) {
		v, err := packet.DecodeExtPrefixLSA(b)
		return v, err
	})
	registerOpaqueDetailDecoder(packet.ExtLinkOpaqueType, "extended-link", func(b []byte) (any, error) {
		v, err := packet.DecodeExtLinkLSA(b)
		return v, err
	})
	if err := registerScopedOpaqueConsumer(packet.ExtPrefixOpaqueType, OpaqueScopeArea, opaqueInstanceDefaultOnly, (*engine).extPrefixOnOriginate, (*engine).extPrefixOnReceive); err != nil {
		return err
	}
	return registerScopedOpaqueConsumer(packet.ExtLinkOpaqueType, OpaqueScopeArea, opaqueInstanceDefaultOnly, (*engine).extLinkOnOriginate, (*engine).extLinkOnReceive)
}

// validateExtLSA checks understood opaque applications before the LSDB receive
// procedure can store, acknowledge or flood them. Origination flags do not gate it.
func (e *engine) validateExtLSA(h packet.LSAHeader, body []byte) error {
	if !h.Type.IsOpaque() {
		return nil
	}
	opaqueType := packet.OpaqueTypeOf(h.LinkStateID)
	if err := packet.ValidateExtLSABody(opaqueType, body); err != nil {
		e.ext.malformed.With(opaqueTypeLabel(opaqueType), e.metricInstance()).Inc()
		return err
	}
	return nil
}

// refreshExtMetrics recomputes the ze_ospf_ext_prefix_lsas (by scope) and ze_ospf_ext_link_lsas
// population gauges from the current LSDB. Cheap; called on each origination pass and receive.
func (e *engine) refreshExtMetrics() {
	if e.lsdb == nil {
		return
	}
	inst := e.metricInstance()
	counts := map[OpaqueScope]int{}
	for _, v := range e.lsdb.OpaqueLSAsByType(packet.ExtPrefixOpaqueType) {
		counts[OpaqueScope(v.Scope)]++
	}
	samples := make([]gaugeSample, 0, len(counts))
	for scope, n := range counts {
		samples = append(samples, gaugeSample{labels: []string{scope.String(), inst}, value: float64(n)})
	}
	e.extPrefixLSAsGauge.apply(e.ext.prefixLSAs, samples)
	e.ext.linkLSAs.With(inst).Set(float64(len(e.lsdb.OpaqueLSAsByType(packet.ExtLinkOpaqueType))))
}

// extPrefixScope returns the flooding scope for an Extended Prefix TLV of the given Route Type
// (RFC 7684 sec 2.1: the LSA scope MUST satisfy every prefix). Intra-area, inter-area and
// NSSA-external prefixes are area-scoped (LS Type 10); AS-external prefixes are AS-scoped
// (LS Type 11). An NSSA-external prefix is area-scoped because its Type-7 LSA floods only
// inside its NSSA, and a Type-11 LSA never enters an NSSA.
func extPrefixScope(routeType uint8) OpaqueScope {
	// RFC 7684 Section 2.1: "These route types correspond directly to the OSPFv2 LSAs types",
	// and RFC 5250 Section 3: type-11 Opaque LSAs are "not flooded into stub areas or
	// Not-So-Stubby Areas (NSSAs)". Only AS-external (Type 5) is AS-wide; an NSSA-external
	// (Type 7) route lives in its NSSA, so its prefix takes area scope with the others.
	if routeType == packet.ExtRouteTypeASExternal {
		return OpaqueScopeAS
	}
	return OpaqueScopeArea
}

// prefixKeyBytes packs an IPv4 prefix into a 5-byte key (4 address octets + prefix length) for
// stable Opaque-ID assignment and dedup.
func prefixKeyBytes(p netip.Prefix) [5]byte {
	addr := p.Addr().As4()
	return [5]byte{addr[0], addr[1], addr[2], addr[3], byte(p.Bits())}
}

// resolvedPrefixString renders a 5-byte prefix key (4 address octets + prefix length) as a
// CIDR string, for the resolved-attribute display.
func resolvedPrefixString(k [5]byte) string {
	return netip.PrefixFrom(netip.AddrFrom4([4]byte{k[0], k[1], k[2], k[3]}), int(k[4])).String()
}

// prefixFromNetMask reconstructs an IPv4 prefix from a network address and a contiguous
// dotted-quad mask (the RFC 2328 Router-LSA stub-link / Summary-LSA encoding). ok is false for
// a non-contiguous mask.
func prefixFromNetMask(network, mask [4]byte) (netip.Prefix, bool) {
	bits, ok := extMaskPrefixLen(mask)
	if !ok {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(netip.AddrFrom4(network), bits).Masked(), true
}

// extMaskPrefixLen counts the leading one-bits of a contiguous IPv4 mask (mirrors spf.maskPrefixLen,
// which is unexported in that package). A non-contiguous mask returns ok=false.
func extMaskPrefixLen(mask [4]byte) (int, bool) {
	bits := 0
	seenZero := false
	for _, b := range mask {
		for bit := 7; bit >= 0; bit-- {
			if b&(1<<uint(bit)) != 0 {
				if seenZero {
					return 0, false
				}
				bits++
				continue
			}
			seenZero = true
		}
	}
	return bits, true
}

// extPrefixKey identifies one originated Extended Prefix Opaque LSA for stable Opaque-ID
// assignment and withdraw diffing: its flooding scope, target area, Route Type, and prefix.
type extPrefixKey struct {
	scope     OpaqueScope
	area      types.AreaID
	routeType uint8
	prefix    [5]byte
}

// extLinkKey identifies one originated Extended Link Opaque LSA: its area and the Router-LSA
// link identity it mirrors.
type extLinkKey struct {
	area     types.AreaID
	linkType uint8
	linkID   [4]byte
	linkData [4]byte
}

// extOrig records an originated instance's Opaque ID + target for a later withdraw.
type extOrig struct {
	id    uint32
	area  types.AreaID
	scope OpaqueScope
}

// extOriginator holds the Extended Prefix/Link origination state: a stable prefix/link ->
// Opaque-ID mapping (so an advertisement keeps its Opaque ID across passes, RFC 7684 sec 2/3:
// the Opaque ID has no semantics) and the previously-originated sets for withdraw diffing
// (AC-13). Opaque Type 7 and Type 8 have independent Opaque-ID namespaces.
type extOriginator struct {
	mu           sync.Mutex
	prefixIDs    map[extPrefixKey]uint32
	linkIDs      map[extLinkKey]uint32
	nextPrefixID uint32
	nextLinkID   uint32
	prevPrefix   map[extPrefixKey]extOrig
	prevLink     map[extLinkKey]extOrig
}

func newExtOriginator() *extOriginator {
	return &extOriginator{
		prefixIDs:  map[extPrefixKey]uint32{},
		linkIDs:    map[extLinkKey]uint32{},
		prevPrefix: map[extPrefixKey]extOrig{},
		prevLink:   map[extLinkKey]extOrig{},
	}
}

// prefixIDFor returns the stable Opaque ID for a prefix advertisement, allocating a fresh
// ascending one on first use (RFC 7684 sec 2.1 RECOMMENDED ascending Opaque IDs).
func (o *extOriginator) prefixIDFor(key extPrefixKey) uint32 {
	if id, ok := o.prefixIDs[key]; ok {
		return id
	}
	o.nextPrefixID++
	o.prefixIDs[key] = o.nextPrefixID
	return o.nextPrefixID
}

// linkIDFor returns the stable Opaque ID for a link advertisement.
func (o *extOriginator) linkIDFor(key extLinkKey) uint32 {
	if id, ok := o.linkIDs[key]; ok {
		return id
	}
	o.nextLinkID++
	o.linkIDs[key] = o.nextLinkID
	return o.nextLinkID
}

// extRecvKey keys a received Extended Prefix attribute set by advertising router, source area
// and prefix, for the RFC 7684 sec 2 lowest-Opaque-ID cross-LSA dedup. An area-scope LSA lives
// in one area's database, so the same router's LSAs in two areas are two independent sets and
// the dedup runs within each. area is the source area of an area-scope (Type 10) or link-scope
// (Type 9) LSA; an AS-scope (Type 11) LSA belongs to no area and keys with the zero AreaID.
type extRecvKey struct {
	adv    types.RouterID
	area   types.AreaID
	prefix [5]byte
}

// extRecvEntry is the resolved attribute set for one (router, prefix): the winning Opaque ID,
// the normalized flags, and the flooding scope. It holds no usability: a Type-11 entry's RFC
// 5250 sec 5 usability follows its originator's reachability at the moment it is read
// (extPrefixUsable), so an entry delivered while the originator was reachable stops being
// usable once it is not, with no new LSA arriving.
type extRecvEntry struct {
	opaqueID  uint32
	routeType uint8
	flags     uint8
	scope     OpaqueScope
}

// extReceiver resolves received Extended Prefix attributes across LSAs from the same router
// (RFC 7684 sec 2: the lowest Opaque ID wins) and records each entry's flooding scope, from
// which extPrefixUsable derives the RFC 5250 sec 5 usability of a Type-11 entry when it is
// read. This spec applies no attribute (empty containers), so the resolved set is exposed for
// `show` and for a downstream consumer to read; it never feeds SPF or the route table.
type extReceiver struct {
	mu       sync.Mutex
	prefixes map[extRecvKey]extRecvEntry
}

func newExtReceiver() *extReceiver { return &extReceiver{prefixes: map[extRecvKey]extRecvEntry{}} }

// applyPrefix records the attributes for one received Extended Prefix TLV, keeping the entry
// from the lowest Opaque ID when the same (router, area, prefix) appears across LSAs (RFC 7684
// sec 2).
func (r *extReceiver) applyPrefix(adv types.RouterID, area types.AreaID, opaqueID uint32, routeType, flags uint8, prefix [5]byte, scope OpaqueScope) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := extRecvKey{adv: adv, area: area, prefix: prefix}
	if cur, ok := r.prefixes[key]; ok && cur.opaqueID < opaqueID {
		return // an existing strictly-lower Opaque ID wins (RFC 7684 sec 2)
	}
	// A strictly-lower ID returns above; an equal ID (a refresh of the SAME LSA at a higher
	// sequence, delivered only on a newer install) falls through and overwrites so updated
	// flags / route type are reflected; a lower incoming ID also overwrites.
	r.prefixes[key] = extRecvEntry{opaqueID: opaqueID, routeType: routeType, flags: flags, scope: scope}
}

// withdrawPrefixes removes every resolved entry contributed by the LSA (adv, area, opaqueID)
// when it is MaxAge-purged (RFC 2328 sec 14). An Opaque ID names an LSA within one area's
// database, so the same ID from the same router in another area is left alone.
func (r *extReceiver) withdrawPrefixes(adv types.RouterID, area types.AreaID, opaqueID uint32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, e := range r.prefixes {
		if k.adv == adv && k.area == area && e.opaqueID == opaqueID {
			delete(r.prefixes, k)
		}
	}
}

// lookupPrefix returns the resolved entry for (adv, area, prefix), for tests.
func (r *extReceiver) lookupPrefix(adv types.RouterID, area types.AreaID, prefix [5]byte) (extRecvEntry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.prefixes[extRecvKey{adv: adv, area: area, prefix: prefix}]
	return e, ok
}

// hostFlagOutside reports whether a received area-scope Extended Prefix entry for prefix, in
// an area other than target, carries the N-Flag. extPrefixOnReceive has already cleared an
// N-Flag set on a non-host prefix (extNormalizeFlags), so a true answer is always a host
// prefix. An ABR reads it when it originates the inter-area Extended Prefix TLV for a prefix
// it summarizes into target (RFC 7684 sec 2.1). An area-scope entry is always usable (RFC
// 5250 sec 5 restricts only Type 11), so no reachability is consulted.
func (r *extReceiver) hostFlagOutside(target types.AreaID, prefix [5]byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, e := range r.prefixes {
		if k.prefix != prefix {
			continue
		}
		if e.scope != OpaqueScopeArea {
			continue
		}
		if k.area == target {
			continue
		}
		if e.flags&packet.ExtPrefixFlagN != 0 {
			return true
		}
	}
	return false
}
