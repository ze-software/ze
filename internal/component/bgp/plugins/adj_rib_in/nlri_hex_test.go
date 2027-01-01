package adj_rib_in

import (
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/component/bgp/format"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSplitRawNLRIHexSkipsPathIdentifiers verifies the raw-section split reads
// the prefix length from the right octet under an ADD-PATH source.
//
// VALIDATES: RFC 7911 Section 3 -- the NLRI encoding is extended by prepending a
// four-octet Path Identifier, so the length byte moves by four. The split
// returns the bare RFC 4271 prefix either way, which is what the structured
// ingest path stores too.
// PREVENTS: the defect this replaces. The split took no ADD-PATH argument, so it
// read the first octet of a Path Identifier as a prefix length; the route was
// keyed correctly from the parsed NLRI list and stored under the bytes of a
// different prefix. Those bytes reach an operator as `nlri-hex` under
// `show rib bgp | adj-rib-in`, and reach a peer through a replay.
func TestSplitRawNLRIHexSkipsPathIdentifiers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rawHex  string
		addPath bool
		want    []string
	}{
		{"no add-path, one prefix", "180a0000", false, []string{"180a0000"}},
		{"no add-path, two prefixes", "180a0000180b0000", false, []string{"180a0000", "180b0000"}},
		{"add-path identifier 1", "00000001180a0000", true, []string{"180a0000"}},
		// Identifier 0 is legal (RFC 7911 Section 3 reserves no value) and its
		// four octets are present on the wire like any other.
		{"add-path identifier 0", "00000000180a0000", true, []string{"180a0000"}},
		{"add-path, two paths for one prefix", "00000001180a000000000002180a0000", true, []string{"180a0000", "180a0000"}},
		{"add-path, truncated identifier", "000001", true, nil},
		{"add-path, identifier with no prefix", "00000001", true, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, entry := range splitRawNLRI(hexOctets(t, tc.rawHex), family.IPv4Unicast, tc.addPath) {
				got = append(got, hex.EncodeToString(entry))
			}
			assert.Equal(t, tc.want, got)
		})
	}

	assert.Nil(t, splitRawNLRI(hexOctets(t, "00000001180a0000"), ipv4VPN, true),
		"a complex family does not split into per-route prefixes")
}

// TestPrefixToWireHexWritesBarePrefix verifies the text-prefix fallback writes
// RFC 4271 NLRI and nothing else.
//
// VALIDATES: one storage framing. The Path Identifier travels in the route key,
// so the bytes carry it never.
// PREVENTS: the asymmetry this replaces -- four octets written only when the
// identifier was non-zero, which stored a legal identifier of 0 as a bare prefix
// and made the two indistinguishable.
func TestPrefixToWireHexWritesBarePrefix(t *testing.T) {
	assert.Equal(t, hexOctets(t, "180a0000"), prefixToWire(family.IPv4Unicast, "10.0.0.0/24"))
	assert.Equal(t, hexOctets(t, "20c1000201"), prefixToWire(family.IPv4Unicast, "193.0.2.1/32"))
	assert.Nil(t, prefixToWire(family.IPv4Unicast, "not-a-prefix"))
}

// TestHandleReceivedAddPathStoresIdentifier verifies the legacy JSON ingest path
// records the Path Identifier and the framing beside the bare prefix.
//
// VALIDATES: AC-1 storage half. A forked bgp-adj-rib-in gets its events as JSON
// (it has no bridge, so onMessageReceived sends a formatted payload), and this is
// the handler they land on.
// PREVENTS: a replay from that plugin announcing the wrong prefix, and a relay
// that cannot tell a stored identifier of 0 from a producer that recorded none.
func TestHandleReceivedAddPathStoresIdentifier(t *testing.T) {
	r := newTestManager(t)

	r.handleReceived(&bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 100},
		Peer:          testPeerJSON(t),
		RawAttributes: "40010100",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: "00000007180a0000"},
		AddPath:       map[family.Family]bool{family.IPv4Unicast: true},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {{
				NextHop: "10.0.0.1",
				Action:  routeaction.Add,
				NLRIs:   []any{map[string]any{"prefix": "10.0.0.0/24", "path-id": float64(7)}},
			}},
		},
	})

	route := onlyStoredRoute(t, r)
	assert.Equal(t, "180a0000", route.NLRIHex, "the four Path Identifier octets are not stored in the bytes")
	assert.Equal(t, uint32(7), route.PathID)
	// The store keeps one framing for every route, so a replay is where it shows.
	replayed, _ := r.buildReplayRoutes(netip.MustParseAddr("10.0.0.99"), 0, unboundedReplay())
	require.Len(t, replayed, 1)
	assert.Equal(t, rpc.NLRIFramingPrefixOnly, replayed[0].NLRIFraming)
}

// TestHandleReceivedStructuredAddPathStoresIdentifier verifies the in-process
// ingest path records the same pair.
//
// VALIDATES: AC-1 storage half on the bridge path, which is the one an internal
// bgp-adj-rib-in takes.
// PREVENTS: the identifier surviving only in compactRouteKey, which is where it
// stopped: two paths for one prefix were two stored entries whose payloads were
// identical, so the relay could not tell them apart.
func TestHandleReceivedStructuredAddPathStoresIdentifier(t *testing.T) {
	r := newTestManager(t)

	// ORIGIN igp, AS_PATH [65001], NEXT_HOP 10.0.0.1, then two paths for
	// 10.0.0.0/24 under identifiers 1 and 0.
	body, err := hex.DecodeString("00000014" +
		"40010100" + "40020602010000fde9" + "400304" + "0a000001" +
		"00000001180a0000" + "00000000180a0000")
	require.NoError(t, err)

	ctxID, regErr := bgpctx.Registry.Register(
		bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true}))
	require.NoError(t, regErr)
	wu := wireu.NewWireUpdate(body, ctxID)
	attrs, err := wu.Attrs()
	require.NoError(t, err)

	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType:   rpc.EventKindUpdate,
		PeerAddress: "10.0.0.1",
		RawMessage: &bgptypes.RawMessage{
			Type:       msgtype.TypeUPDATE,
			WireUpdate: wu,
			AttrsWire:  attrs,
		},
	})

	routes := storedFrom(t, r, receivedPeer{address: netip.MustParseAddr("10.0.0.1")})
	require.NotNil(t, routes, "should have peer entry")
	require.Equal(t, 2, routes.Len(), "two Path Identifiers for one prefix are two paths")

	byPathID := map[uint32]*hexRoute{}
	routes.Range(func(_ compactRouteKey, _ uint64, rt *hexRoute) bool {
		byPathID[rt.PathID] = rt
		return true
	})
	require.Len(t, byPathID, 2, "the two stored paths carry distinct identifiers")
	for pathID, rt := range byPathID {
		assert.Equal(t, "180a0000", rt.NLRIHex, "path %d stores the bare prefix", pathID)
	}
	// The store keeps one framing for every route, so a replay is where it shows.
	replayed, _ := r.buildReplayRoutes(netip.MustParseAddr("10.0.0.99"), 0, unboundedReplay())
	require.Len(t, replayed, 2)
	for i := range replayed {
		assert.Equal(t, rpc.NLRIFramingPrefixOnly, replayed[i].NLRIFraming)
	}
	assert.Contains(t, byPathID, uint32(0), "identifier 0 is a path, not an absence")
	assert.Contains(t, byPathID, uint32(1))
}

// TestBuildReplayRoutesCarriesFraming verifies the two fields reach the engine.
//
// VALIDATES: AC-1/AC-2 across the RPC. The identifier reached storage before this
// change and stopped at rpc.StoredRoute, which is why an ADD-PATH source could
// not be replayed at all.
// PREVENTS: the relay having to infer the framing from the bytes, where a bare
// prefix and an identifier-plus-prefix are both well formed.
func TestBuildReplayRoutesCarriesFraming(t *testing.T) {
	r := newTestManager(t)
	routesFrom(t, r, receivedPeer{address: netip.MustParseAddr("10.0.0.1")}).Put(
		routeKeyFromStrings(family.IPv4Unicast, "10.0.0.0/24", 0), 1, &hexRoute{
			Family:  family.IPv4Unicast,
			AttrHex: "40010100",
			NHopHex: "0a000001",
			NLRIHex: "180a0000",
			PathID:  0,
		})

	routes, _ := r.buildReplayRoutes(netip.MustParseAddr("10.0.0.99"), 0, unboundedReplay())
	require.Len(t, routes, 1)
	assert.Equal(t, rpc.StoredRoute{
		SourcePeer:  "10.0.0.1",
		Family:      "ipv4/unicast",
		Attr:        []byte{0x40, 0x01, 0x01, 0x00},
		NextHop:     []byte{0x0a, 0x00, 0x00, 0x01},
		NLRI:        []byte{0x18, 0x0a, 0x00, 0x00},
		PathID:      0,
		NLRIFraming: rpc.NLRIFramingPrefixOnly,
		// A replay is the destination's initial update.
		InitialUpdate: true,
	}, routes[0])
}

// onlyStoredRoute returns the single route stored for a peer, failing when the
// count is not one.
func onlyStoredRoute(t *testing.T, r *AdjRIBInManager) *hexRoute {
	t.Helper()
	// Every caller drives the one source peer testPeerJSON names, so the address
	// is a property of the fixture rather than an argument.
	const peer = "10.0.0.1"
	routes := storedFrom(t, r, receivedPeer{address: netip.MustParseAddr(peer)})
	require.NotNil(t, routes, "no entry for peer %s", peer)
	require.Equal(t, 1, routes.Len(), "expected exactly one stored route")
	var out *hexRoute
	routes.Range(func(_ compactRouteKey, _ uint64, rt *hexRoute) bool {
		out = rt
		return true
	})
	require.NotNil(t, out)
	return out
}

// rfc2545Attrs builds an attribute block whose MP_REACH_NLRI carries an IPv6
// next hop in RFC 2545 Section 3 form 2. The global address is 2001:db8::1 and
// the link-local address fe80::1 follows it, under a Length octet of 32. The
// NLRI is 2001:db8:1::/48.
func rfc2545Attrs() (attrHex, nextHopHex, nlriHex string) {
	nextHopHex = "20010db8000000000000000000000001" + "fe800000000000000000000000000001"
	nlriHex = "3020010db80001"
	// AFI 2, SAFI 1, Next Hop Length 32, the pair, Reserved, the NLRI.
	mpValue := "0002" + "01" + "20" + nextHopHex + "00" + nlriHex
	// 4 + 32 + 1 + 7 = 44 octets of value, so the header is 80 0e 2c.
	mpAttr := "800e2c" + mpValue
	attrHex = "40010100" + "40020602010000fde9" + mpAttr
	return attrHex, nextHopHex, nlriHex
}

// TestHandleReceivedStructuredStoresWholeRFC2545NextHop pins the structured
// ingest path against RFC 2545 Section 3.
//
// VALIDATES: the stored next hop is the WHOLE Network Address of Next Hop field,
// so a 32-octet global plus link-local pair survives into the store.
// PREVENTS: the truncation this replaces. MPReachWire.NextHop returns one
// netip.Addr and keeps the first 16 octets, so the store dropped the link-local
// half. RFC 2545's own pitfall list names the consequence: a speaker holding
// only the global address cannot rebuild form 2. The relay then emitted 16
// octets where the live forward rail relays the source's 32, and an on-link peer
// lost the next hop it resolves on its own link (RFC2545-3-1, RFC2545-3-2).
func TestHandleReceivedStructuredStoresWholeRFC2545NextHop(t *testing.T) {
	r := newTestManager(t)

	attrHex, nextHopHex, nlriHex := rfc2545Attrs()
	attrBytes, err := hex.DecodeString(attrHex)
	require.NoError(t, err)
	// Withdrawn Routes Length 0, then the attribute section, then no body NLRI:
	// an IPv6 route travels inside MP_REACH.
	body := append([]byte{0x00, 0x00, byte(len(attrBytes) >> 8), byte(len(attrBytes))}, attrBytes...)

	ctxID, regErr := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, regErr)
	wu := wireu.NewWireUpdate(body, ctxID)
	attrs, err := wu.Attrs()
	require.NoError(t, err)

	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType:   rpc.EventKindUpdate,
		PeerAddress: "10.0.0.1",
		RawMessage: &bgptypes.RawMessage{
			Type:       msgtype.TypeUPDATE,
			WireUpdate: wu,
			AttrsWire:  attrs,
		},
	})

	route := onlyStoredRoute(t, r)
	assert.Equal(t, nextHopHex, route.NHopHex,
		"both halves of the RFC 2545 pair must reach storage")
	assert.Len(t, route.NHopHex, 64, "32 octets, not 16")
	assert.Equal(t, nlriHex, route.NLRIHex)
}

// TestHandleReceivedStoresWholeRFC2545NextHop pins the SIBLING ingest path, the
// one a forked bgp-adj-rib-in takes.
//
// VALIDATES: the legacy JSON path reads the next hop out of the raw attribute
// block, which holds the field verbatim.
// PREVENTS: fixing only the in-process path. The event's own next-hop is an
// address STRING, so it can never express form 2, and a forked plugin would have
// gone on storing 16 octets while the in-process one stored 32
// (ai/rules/completion.md: the sibling path is in scope).
func TestHandleReceivedStoresWholeRFC2545NextHop(t *testing.T) {
	r := newTestManager(t)

	attrHex, nextHopHex, nlriHex := rfc2545Attrs()

	r.handleReceived(&bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 101},
		Peer:          testPeerJSON(t),
		RawAttributes: attrHex,
		RawNLRI:       map[family.Family]string{family.IPv6Unicast: nlriHex},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv6Unicast: {{
				// The string the event carries names the global address alone.
				// It is the value this path used to store.
				NextHop: "2001:db8::1",
				Action:  routeaction.Add,
				NLRIs:   []any{map[string]any{"prefix": "2001:db8:1::/48"}},
			}},
		},
	})

	route := onlyStoredRoute(t, r)
	assert.Equal(t, nextHopHex, route.NHopHex,
		"the raw MP_REACH field wins over the event's address string")
	assert.Len(t, route.NHopHex, 64, "32 octets, not 16")
}

// TestHandleReceivedKeepsEventNextHopWithoutMPReach bounds the change above.
//
// VALIDATES: a legacy IPv4 unicast announcement, which carries its next hop in
// the well-known NEXT_HOP attribute and no MP_REACH at all, still stores the
// event's address.
// PREVENTS: the MP_REACH read becoming the only source. One UPDATE can carry
// MP_REACH for one family and body NLRI for IPv4 unicast. So the field is used
// only for the family that attribute names.
func TestHandleReceivedKeepsEventNextHopWithoutMPReach(t *testing.T) {
	r := newTestManager(t)

	r.handleReceived(&bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 102},
		Peer:          testPeerJSON(t),
		RawAttributes: "40010100" + "40020602010000fde9" + "4003040a000001",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: "180a0000"},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {{
				NextHop: "10.0.0.1",
				Action:  routeaction.Add,
				NLRIs:   []any{map[string]any{"prefix": "10.0.0.0/24"}},
			}},
		},
	})

	route := onlyStoredRoute(t, r)
	assert.Equal(t, "0a000001", route.NHopHex)
}

// TestMPReachNextHopHexRefusesWhatItCannotRead covers the derivation's own edges.
//
// VALIDATES: mpReachNextHop reports nothing rather than something wrong when
// the block is absent, unparseable, or carries no MP_REACH.
// PREVENTS: a guard whose zero value looks like an answer. Nil is what routes the
// caller back to the event's address string, so each of these must produce it
// (ai/rules/evidence.md). Text that is no hex never gets here:
// TestHandleReceivedDropsAttributesThatAreNotHex.
func TestMPReachNextHopHexRefusesWhatItCannotRead(t *testing.T) {
	attrHex, nextHopHex, _ := rfc2545Attrs()

	got, fam := mpReachNextHop(hexOctets(t, attrHex))
	assert.Equal(t, nextHopHex, hex.EncodeToString(got))
	assert.Equal(t, family.IPv6Unicast, fam)

	for _, tc := range []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"odd-length", "400101"},
		{"no-mp-reach", "40010100" + "4003040a000001"},
		{"mp-reach-declares-more-than-it-holds", "800e050002012000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nextHop, famOut := mpReachNextHop(hexOctets(t, tc.in))
			assert.Empty(t, nextHop)
			assert.Equal(t, family.Family{}, famOut)
		})
	}
}

// TestHandleReceivedDropsAttributesThatAreNotHex feeds the JSON ingest path an
// event whose raw attributes are no hex text, which only a Ze defect produces.
//
// VALIDATES: nothing of the event is stored, and the defect is reported once, with
// the peer it came from.
// PREVENTS: a route stored with the next hop of the event's address string and no
// attributes, which no replay could ever relay, and a loss that nobody is told of.
func TestHandleReceivedDropsAttributesThatAreNotHex(t *testing.T) {
	r := newTestManager(t)
	published, queue := startDoctorIssueQueue(t, r)

	r.handleReceived(&bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 103},
		Peer:          testPeerJSON(t),
		RawAttributes: "zz",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: "180a0000"},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {{
				NextHop: "10.0.0.1",
				Action:  routeaction.Add,
				NLRIs:   []any{map[string]any{"prefix": "10.0.0.0/24"}},
			}},
		},
	})
	queue.Flush()

	assert.Zero(t, installedCount(r), "no route of the event is installed")
	assert.Empty(t, r.pending, "no route of the event waits for validation")
	issues := snapshotDoctorIssues(published)
	require.Len(t, issues, 1)
	assert.Equal(t, diagnostic.CodeDoctorInternalDefect, issues[0].Code)
	assert.Contains(t, issues[0].Subject, "10.0.0.1")
}

// TestMPReachNextHopHexFromUpdate verifies extracting the verbatim MP_REACH_NLRI
// next-hop field from a headerless BGP UPDATE body (raw.update), covering
// 32-octet RFC 2545 IPv6 pairs (with and without withdrawn routes), 48-octet
// RD-framed VPNv6 pairs, and malformed/truncated bodies.
//
// VALIDATES: mpReachNextHopFromUpdate parses the UPDATE body's path-attribute
// section safely and preserves the entire MP_REACH_NLRI next-hop field verbatim.
// PREVENTS: forked JSON bgp-adj-rib-in losing the link-local half of a 32-octet
// IPv6 next hop or RD bytes of VPN next hops because raw.attributes excludes
// MP_REACH_NLRI (14).
func TestMPReachNextHopHexFromUpdate(t *testing.T) {
	attrHex, nextHop32, _ := rfc2545Attrs()
	attrBytes, err := hex.DecodeString(attrHex)
	require.NoError(t, err)

	// 1. 32-octet IPv6 global + link-local pair with no withdrawn routes.
	bodyNoWd := append([]byte{0x00, 0x00, byte(len(attrBytes) >> 8), byte(len(attrBytes))}, attrBytes...)
	got, fam := mpReachNextHopFromUpdate(bodyNoWd)
	assert.Equal(t, nextHop32, hex.EncodeToString(got))
	assert.Len(t, got, 32)
	assert.Equal(t, family.IPv6Unicast, fam)

	// 2. Same attributes preceded by a 4-byte withdrawn route (10.0.0.0/24).
	wd := []byte{0x18, 0x0a, 0x00, 0x00}
	bodyWithWd := make([]byte, 0, 2+len(wd)+2+len(attrBytes))
	bodyWithWd = append(bodyWithWd, 0x00, byte(len(wd)))
	bodyWithWd = append(bodyWithWd, wd...)
	bodyWithWd = append(bodyWithWd, byte(len(attrBytes)>>8), byte(len(attrBytes)))
	bodyWithWd = append(bodyWithWd, attrBytes...)
	gotWd, famWd := mpReachNextHopFromUpdate(bodyWithWd)
	assert.Equal(t, nextHop32, hex.EncodeToString(gotWd))
	assert.Equal(t, family.IPv6Unicast, famWd)

	// 3. 48-octet RD-framed VPNv6 next-hop pair (RD+global + RD+link-local).
	const (
		rdZero    = "0000000000000000"
		nhGlobal  = "20010db8000000000000000000000001"
		nhLocal   = "fe800000000000000000000000000001"
		nextHop48 = rdZero + nhGlobal + rdZero + nhLocal
	)
	// AFI 2, SAFI 128 (0x80), NextHopLen 48 (0x30), 48-octet next hop, Reserved, 1B NLRI.
	vpnMPValue := "0002" + "80" + "30" + nextHop48 + "00" + "00"
	// 4 + 48 + 1 + 1 = 54 octets (0x36).
	vpnAttrs, err := hex.DecodeString("40010100" + "800e36" + vpnMPValue)
	require.NoError(t, err)
	vpnBody := append([]byte{0x00, 0x00, byte(len(vpnAttrs) >> 8), byte(len(vpnAttrs))}, vpnAttrs...)
	gotVPN, famVPN := mpReachNextHopFromUpdate(vpnBody)
	assert.Equal(t, nextHop48, hex.EncodeToString(gotVPN))
	assert.Len(t, gotVPN, 48, "both RD-framed next hops, whole")
	assert.Equal(t, family.Family{AFI: family.AFIIPv6, SAFI: family.SAFIVPN}, famVPN)

	// 4. Truncated, malformed, or non-MP UPDATE bodies return empty cleanly.
	noMPAttrs, err := hex.DecodeString("40010100" + "4003040a000001")
	require.NoError(t, err)
	noMPBody := append([]byte{0x00, 0x00, 0x00, byte(len(noMPAttrs))}, noMPAttrs...)
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"nil", nil},
		{"short-header", []byte{0x00, 0x00, 0x00}},
		{"empty-eor", []byte{0x00, 0x00, 0x00, 0x00}},
		{"withdrawn-past-end", []byte{0x00, 0x10, 0x00, 0x00}},
		{"attr-len-past-end", []byte{0x00, 0x00, 0x00, 0x20, 0x40, 0x01}},
		{"no-mp-reach", noMPBody},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nextHop, famOut := mpReachNextHopFromUpdate(tc.body)
			assert.Empty(t, nextHop)
			assert.Equal(t, family.Family{}, famOut)
		})
	}
}

// TestFullJSONRoundTripPreservesRFC2545NextHop proves the real producer-to-consumer
// format=full JSON path preserves all 32 octets of an RFC 2545 IPv6 next hop
// through storage and replayRoutesCommand.
//
// Method: encode a received IPv6 UPDATE carrying 2001:db8:5750::9 + fe80::9
// with format.AppendMessage(..., FormatFull), parse it with bgp.ParseEvent,
// ingest it into AdjRIBInManager.handleReceived, and read it back via
// replayRoutesCommand.
//
// VALIDATES: real format=full JSON strips MP_REACH_NLRI from raw.attributes and
// emits it inside raw.update; bgp.ParseEvent + handleReceived recover all 32
// octets from raw.update and replayRoutesCommand returns a NextHop of 32 octets.
// PREVENTS: a forked bgp-adj-rib-in truncating 32-octet IPv6 next hops to 16
// octets on live format=full JSON events while synthetic raw.attributes tests stay green.
func TestFullJSONRoundTripPreservesRFC2545NextHop(t *testing.T) {
	const (
		nhGlobal   = "20010db8575000000000000000000009" // 2001:db8:5750::9
		nhLocal    = "fe800000000000000000000000000009" // fe80::9
		nextHopHex = nhGlobal + nhLocal
		nlriHex    = "3020010db80001" // 2001:db8:1::/48
	)
	// AFI 2, SAFI 1, Next Hop Length 32, the 32-octet pair, Reserved, NLRI.
	mpValue := "0002" + "01" + "20" + nextHopHex + "00" + nlriHex
	// 4 + 32 + 1 + 7 = 44 octets (0x2c).
	attrBytes, err := hex.DecodeString("40010100" + "40020602010000fde9" + "800e2c" + mpValue)
	require.NoError(t, err)
	body := append([]byte{0x00, 0x00, byte(len(attrBytes) >> 8), byte(len(attrBytes))}, attrBytes...)

	ctxID, regErr := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, regErr)
	wu := wireu.NewWireUpdate(body, ctxID)
	attrsWire, err := wu.Attrs()
	require.NoError(t, err)

	peer := plugin.PeerInfo{
		Address:      netip.MustParseAddr("2001:db8:5750::9"),
		LocalAddress: netip.MustParseAddr("2001:db8:5750::1"),
		LocalAS:      65000,
		PeerAS:       rpc.RemoteASOf(65001),
	}
	msg := bgptypes.RawMessage{
		Type:       msgtype.TypeUPDATE,
		RawBytes:   body,
		AttrsWire:  attrsWire,
		WireUpdate: wu,
		MessageID:  201,
		Direction:  rpc.DirectionReceived,
	}
	rawJSON := format.AppendMessage(nil, &peer, &msg, bgptypes.ContentConfig{
		Encoding: plugin.EncodingJSON,
		Format:   plugin.FormatFull,
	})

	event, err := bgp.ParseEvent(rawJSON)
	require.NoError(t, err)
	require.NotEmpty(t, event.GetRawAttributesHex())
	require.Equal(t, body, event.GetRawUpdateBytes())

	// Prove raw.attributes itself does NOT carry MP_REACH_NLRI on real format=full output.
	attributes, err := event.GetRawAttributesBytes()
	require.NoError(t, err)
	attrOnlyNH, _ := mpReachNextHop(attributes)
	require.Empty(t, attrOnlyNH, "format=full strips MP_REACH_NLRI from raw.attributes")

	r := newTestManager(t)
	r.handleReceived(event)

	status, data, err := r.replayRoutesCommand([]string{"fe80::2%sp", "0"})
	require.NoError(t, err)
	assert.Equal(t, statusDone, status)

	page, ok := data.(ribevents.ReplayPage)
	require.True(t, ok, "replayRoutesCommand must return ribevents.ReplayPage")
	require.Len(t, page.Routes, 1)
	assert.Equal(t, "2001:db8:5750::9", page.Routes[0].SourcePeer)
	assert.Equal(t, "ipv6/unicast", page.Routes[0].Family)
	assert.Equal(t, nextHopHex, hex.EncodeToString(page.Routes[0].NextHop))
	assert.Len(t, page.Routes[0].NextHop, 32, "replayed NextHop must keep all 32 octets")
	assert.Equal(t, nlriHex, hex.EncodeToString(page.Routes[0].NLRI))
}
