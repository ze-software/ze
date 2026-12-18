// Design: docs/architecture/plugin/rib-storage-design.md -- route facts (selected, hidden, multipath, ADD-PATH)
// Design: docs/architecture/route-selection.md -- candidacy exclusions and deterministic multipath selection
// Related: rib_pipeline_bestfact.go -- markBestFacts, markHiddenFacts, lookupRecordedSelection
// Related: rib_pipeline_best.go -- newBestSource reading recorded selections and emitting unrecorded faults
// Related: rib_bestchange.go -- bestPrevStore multipath sibling set and departed-sibling purge

package rib

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// showFactsRows decodes the `routes` list from a showPipeline call.
func showFactsRows(t *testing.T, r *RIBManager, pipe ...string) []map[string]any {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, r.showPipeline("*", ribPipe(pipe...))), &doc))
	rawRows, ok := doc[showRowsEnvelopeKey].([]any)
	require.True(t, ok, "expected routes array for %v, got %v", pipe, doc)
	out := make([]map[string]any, 0, len(rawRows))
	for _, raw := range rawRows {
		row, isMap := raw.(map[string]any)
		require.True(t, isMap)
		out = append(out, row)
	}
	return out
}

// showFactsRowByPeerPrefix finds the one row matching peer and prefix (or fails).
func showFactsRowByPeerPrefix(t *testing.T, rows []map[string]any, peer, prefix string) map[string]any {
	t.Helper()
	for _, row := range rows {
		if row[rowKeyPrefix] != prefix {
			continue
		}
		attrs, _ := row[rowKeyAttributes].(map[string]any)
		if attrs[rowKeyPeer] == peer {
			return row
		}
	}
	t.Fatalf("no row for peer %s prefix %s in %v", peer, prefix, rows)
	return nil
}

// showRowAttrs extracts a route row's attributes map, failing the test if absent.
func showRowAttrs(t *testing.T, row map[string]any) map[string]any {
	t.Helper()
	attrs, ok := row[rowKeyAttributes].(map[string]any)
	require.True(t, ok, "row missing attributes map: %v", row)
	return attrs
}

// showRowPeer extracts attributes.peer from a route row as a string.
func showRowPeer(t *testing.T, row map[string]any) string {
	t.Helper()
	peer, ok := showRowAttrs(t, row)[rowKeyPeer].(string)
	require.True(t, ok, "row attributes missing peer string: %v", row)
	return peer
}

// makeIPv4UpdateWithMED builds an IPv4 unicast UPDATE carrying ORIGIN=IGP,
// AS_PATH=[65001], NEXT_HOP, LOCAL_PREF, and MED.
func makeIPv4UpdateWithMED(nextHop [4]byte, localPref, med uint32, nlriBytes []byte) []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9, // AS_PATH = [65001]
		0x40, 0x03, 0x04, nextHop[0], nextHop[1], nextHop[2], nextHop[3], // NEXT_HOP
		0x80, 0x04, 0x04, byte(med >> 24), byte(med >> 16), byte(med >> 8), byte(med), // MED
		0x40, 0x05, 0x04, byte(localPref >> 24), byte(localPref >> 16), byte(localPref >> 8), byte(localPref), // LOCAL_PREF
	}
	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs fit in 16 bits
	body = append(body, attrs...)
	return append(body, nlriBytes...)
}

// makeIPv4WithdrawBody builds an IPv4 unicast withdrawal UPDATE body.
func makeIPv4WithdrawBody(nlriBytes []byte) []byte {
	body := []byte{byte(len(nlriBytes) >> 8), byte(len(nlriBytes))} //nolint:gosec // test NLRI is short
	body = append(body, nlriBytes...)
	return append(body, 0x00, 0x00)
}

// makeMPReachWithMED builds an MP_REACH_NLRI UPDATE carrying ORIGIN=IGP,
// AS_PATH=[65001], MED, and LOCAL_PREF for any non-unicast family.
//
//nolint:unparam // localPref is kept as a parameter for readability alongside med in fixture calls
func makeMPReachWithMED(fam family.Family, nextHop []byte, localPref, med uint32, nlriBytes []byte) []byte {
	mpReach := []byte{
		byte(fam.AFI >> 8), byte(fam.AFI),
		byte(fam.SAFI),
		byte(len(nextHop)), //nolint:gosec // test next-hop is <= 24 bytes
	}
	mpReach = append(mpReach, nextHop...)
	mpReach = append(mpReach, 0x00)
	mpReach = append(mpReach, nlriBytes...)

	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9, // AS_PATH = [65001]
		0x80, 0x04, 0x04, byte(med >> 24), byte(med >> 16), byte(med >> 8), byte(med), // MED
		0x40, 0x05, 0x04, byte(localPref >> 24), byte(localPref >> 16), byte(localPref >> 8), byte(localPref), // LOCAL_PREF
	}
	attrs = append(attrs, 0x80, 0x0e, byte(len(mpReach))) //nolint:gosec // test MP_REACH is short
	attrs = append(attrs, mpReach...)

	body := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))} //nolint:gosec // test attrs fit in 16 bits
	return append(body, attrs...)
}

// makeLUTestNLRI encodes one IPv4 Labeled-Unicast NLRI (RFC 8277): 1 label + prefix.
func makeLUTestNLRI(label uint32, prefixBits uint8, prefixOctets []byte) []byte {
	totalBits := byte(24) + prefixBits
	low := byte(label<<4) | 0x01 // BoS = 1
	out := []byte{totalBits, byte(label >> 12), byte(label >> 4), low}
	return append(out, prefixOctets...)
}

// TestAdvertisedRowSelectedFromRecord verifies that `| advertised` rows derive
// `selected` directly from `ribOutEntry.Selected`, answering true on a selected
// advertised path and false on a direct/local row sent outside the election.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-4, C-3.
// PREVENTS: advertised rows hardcoding selected=true or false regardless of
// ribOutEntry.Selected.
func TestAdvertisedRowSelectedFromRecord(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	peerAddr := netip.MustParseAddr("192.0.2.10")
	r.peerMeta[10] = &peerMetadata{Address: peerAddr, PeerASN: 65002, LocalASN: 65000}

	pfxSelected := netip.MustParsePrefix("10.10.0.0/24")
	pfxDirect := netip.MustParsePrefix("10.11.0.0/24")
	setTestRibOutEntries(&r.ribOut, 10, fam, map[ribOutKey]ribOutEntry{
		{Prefix: pfxSelected}: {Selected: true},
		{Prefix: pfxDirect}:   {Selected: false},
	})

	rows := showFactsRows(t, r, "advertised")
	require.Len(t, rows, 2)

	selRow := showFactsRowByPeerPrefix(t, rows, peerAddr.String(), pfxSelected.String())
	assert.Equal(t, true, selRow[rowKeySelected], "selected advertised entry carries selected=true")
	assert.Equal(t, false, selRow[rowKeyHidden])
	assert.Nil(t, selRow[rowKeyHiddenReason])
	assert.Equal(t, rowTableDefault, selRow[rowKeyTable])

	dirRow := showFactsRowByPeerPrefix(t, rows, peerAddr.String(), pfxDirect.String())
	assert.Equal(t, false, dirRow[rowKeySelected], "direct advertised entry outside election carries selected=false")
	assert.Equal(t, false, dirRow[rowKeyHidden])
	assert.Nil(t, dirRow[rowKeyHiddenReason])
	assert.Equal(t, rowTableDefault, dirRow[rowKeyTable])
}

// TestHiddenReasonPerCandidacyExclusion verifies all six decision-process
// exclusions produce `hidden: true` and their exact `hidden-reason` keyword,
// admitted paths produce `hidden: false` and `hidden-reason: null`, and no
// retired ineligibility key remains on any BGP row.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-4, C-4.
// PREVENTS: hidden-reason diverging from the election's admission checks or
// retired keys (`next-hop-resolvable`, `srv6-sid-resolvable`,
// `ineligible-reason`) reappearing on rows.
func TestHiddenReasonPerCandidacyExclusion(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nhOK := netip.MustParseAddr("198.51.100.1")
	nhUnres := netip.MustParseAddr("198.51.100.99")
	nhSelf := netip.MustParseAddr("198.51.100.50")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.1/32"), igpRoute(10))
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.50/32"), igpRoute(10))

	// Register a validation gate that marks only 10.1.0.0/24 ineligible.
	pfxValInelig := netip.MustParsePrefix("10.1.0.0/24")
	ribevents.RegisterValidationLookup(
		func(route ribevents.ValidationRoute, _ uint64) bool {
			return route.Prefix != pfxValInelig
		},
		func(_ ribevents.ValidationRoute) bool { return true },
	)
	t.Cleanup(func() { ribevents.RegisterValidationLookup(nil, nil) })

	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65002, LocalASN: 65000}
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	// 1. validation-ineligible (10.1.0.0/24)
	feedReceived(r, 1, peer1, ctxID, makeIPv4UnicastUpdateBody(nhOK.As4(), []byte{24, 10, 1, 0}))

	// 2. import-policy-denied (10.2.0.0/24 on peer 2 whose source policy epoch is denied)
	feedReceived(r, 2, peer2, ctxID, makeIPv4UnicastUpdateBody(nhOK.As4(), []byte{24, 10, 2, 0}))
	r.bgpPeers[2].RestoreSourcePolicyDenial(100)
	r.reselectAIGPRoutes()

	// 3. next-hop-self (10.3.0.0/24)
	feedReceived(r, 1, peer1, ctxID, makeIPv4UnicastUpdateBody(nhSelf.As4(), []byte{24, 10, 3, 0}))

	// 4. next-hop-unresolvable (10.4.0.0/24)
	feedReceived(r, 1, peer1, ctxID, makeIPv4UnicastUpdateBody(nhUnres.As4(), []byte{24, 10, 4, 0}))

	// 5. srv6-sid-invalid (VPNv4 with invalid SID structure: LBL+LNL+FL+AL > 128)
	ipv4VPNFam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	invalidSIDBody, invalidSIDNLRI := vpnv4SRv6Update(uint32(srv6FunctionBits)<<4, srv6TransposLen)
	sound := []byte{1, 0, 6, 32, 16, srv6TransposLen, 0, srv6TransposLen, srv6TransposOffset}
	at := bytes.Index(invalidSIDBody, sound)
	require.GreaterOrEqual(t, at, 0, "fixture: SID Structure not found in UPDATE body")
	invalidSIDBody[at+4] = 152
	feedReceived(r, 1, peer1, ctxID, invalidSIDBody)
	invalidSIDPrefix := formatNLRIAsPrefix(ipv4VPNFam, invalidSIDNLRI, false)

	// 6. srv6-sid-unresolvable (valid SRv6 SID whose locator is absent from Loc-RIB)
	unresSID := netip.MustParseAddr("fc00:c0::1")
	r.bgpPeers[1].Insert(family.IPv4Unicast, ipv4SRv6Attrs(nhOK.As4(), 100, unresSID), []byte{24, 10, 6, 0})

	// 7. Admitted control path (10.7.0.0/24)
	feedReceived(r, 1, peer1, ctxID, makeIPv4UnicastUpdateBody(nhOK.As4(), []byte{24, 10, 7, 0}))
	// Record nhSelf as this speaker's session local address after feedReceived
	// (whose helper passes empty LocalAddress) and re-elect.
	r.peerMu.Lock()
	r.peerMeta[1].LocalAddress = nhSelf
	r.refreshSelfNextHopsLocked()
	r.peerMu.Unlock()
	r.reselectAIGPRoutes()

	rows := showFactsRows(t, r, "received")
	wantByPrefix := map[string]struct {
		hidden bool
		reason any
	}{
		"10.1.0.0/24":    {true, reasonValidationIneligible},
		"10.2.0.0/24":    {true, reasonImportPolicyDenied},
		"10.3.0.0/24":    {true, reasonNextHopSelf},
		"10.4.0.0/24":    {true, reasonNextHopUnresolvable},
		"10.6.0.0/24":    {true, reasonSRv6SIDUnresolvable},
		"10.7.0.0/24":    {false, nil},
		invalidSIDPrefix: {true, reasonSRv6SIDInvalid},
	}

	seen := make(map[string]bool, len(wantByPrefix))
	for _, row := range rows {
		pfx, _ := row[rowKeyPrefix].(string)
		attrs, _ := row[rowKeyAttributes].(map[string]any)
		// Retired keys must never appear anywhere on a BGP row.
		for _, retired := range []string{"next-hop-resolvable", "srv6-sid-resolvable", "ineligible-reason"} {
			assert.NotContains(t, row, retired, "prefix %s must not carry retired key %q", pfx, retired)
			assert.NotContains(t, attrs, retired, "prefix %s attributes must not carry retired key %q", pfx, retired)
		}
		if want, ok := wantByPrefix[pfx]; ok {
			seen[pfx] = true
			assert.Equal(t, want.hidden, row[rowKeyHidden], "prefix %s hidden", pfx)
			assert.Equal(t, want.reason, row[rowKeyHiddenReason], "prefix %s hidden-reason", pfx)
		}
	}
	assert.Len(t, seen, len(wantByPrefix), "every exclusion case and control row must be present (ipv4/vpn=%s)", ipv4VPNFam)
}

// TestMultipathMembersFlatRows verifies that `| best` emits one flat row per
// multipath member (winner + sibling) with `ecmp-paths` equal to the set size
// on each member, `null` on a single-path prefix, `attributes.best` true on
// the winner and false on the sibling, and no retired `best-peer` or
// `multipath-peers` keys.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3, C-7.
// PREVENTS: multipath siblings collapsing into a list field or omitting
// ecmp-paths / attributes.best.
func TestMultipathMembersFlatRows(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))
	r.maximumPaths.Store(2)

	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 1, DestinationSession: 11, PeerAddress: peer1.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 2, DestinationSession: 22, PeerAddress: peer2.String(), State: rpc.SessionStateUp})
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	// P1 (10.10.0.0/24): equal-cost on peer 1 and peer 2.
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, []byte{24, 10, 10, 0}))
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, []byte{24, 10, 10, 0}))
	// P2 (10.20.0.0/24): single path on peer 1.
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, []byte{24, 10, 20, 0}))

	rows := showFactsRows(t, r, pipeOpBest)
	require.Len(t, rows, 3, "two flat rows for P1 and one for P2")

	p1Winner := showFactsRowByPeerPrefix(t, rows, peer1.String(), "10.10.0.0/24")
	p1Sibling := showFactsRowByPeerPrefix(t, rows, peer2.String(), "10.10.0.0/24")
	p2Single := showFactsRowByPeerPrefix(t, rows, peer1.String(), "10.20.0.0/24")

	assert.Equal(t, true, p1Winner[rowKeySelected])
	assert.Equal(t, float64(2), p1Winner[rowKeyECMPPaths])
	assert.Equal(t, nh1.String(), p1Winner[rowKeyNextHop])
	assert.Equal(t, true, showRowAttrs(t, p1Winner)[rowKeyBest])

	assert.Equal(t, true, p1Sibling[rowKeySelected])
	assert.Equal(t, float64(2), p1Sibling[rowKeyECMPPaths])
	assert.Equal(t, nh2.String(), p1Sibling[rowKeyNextHop])
	assert.Equal(t, false, showRowAttrs(t, p1Sibling)[rowKeyBest])

	assert.Equal(t, true, p2Single[rowKeySelected])
	assert.Nil(t, p2Single[rowKeyECMPPaths])
	assert.Equal(t, true, showRowAttrs(t, p2Single)[rowKeyBest])

	for _, row := range rows {
		attrs := showRowAttrs(t, row)
		assert.NotContains(t, row, "best-peer")
		assert.NotContains(t, row, "multipath-peers")
		assert.NotContains(t, attrs, "best-peer")
		assert.NotContains(t, attrs, "multipath-peers")
	}
}

// TestInjectedRowTableNullSelectedFalse verifies that BMP-injected protocol
// RIB rows carry `protocol: "bmp"`, `table: null`, `selected: false`,
// `hidden: false`, `hidden-reason: null`, and `ecmp-paths: null`.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-4, C-3, E-3.
// PREVENTS: injected BMP rows claiming `table: "default"` or `selected: true`.
func TestInjectedRowTableNullSelectedFalse(t *testing.T) {
	r := newTestRIBManager(t)
	nh := [4]byte{198, 51, 100, 1}
	body := makeIPv4UnicastUpdateBody(nh, []byte{24, 10, 50, 0})
	require.NoError(t, r.handleInjectWireRoute("bmp", "rtr1:192.0.2.5", body))

	status, payload, err := r.showProtocolPipeline("bmp", nil)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var doc map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, payload), &doc))
	rawRows, ok := doc[showRowsEnvelopeKey].([]any)
	require.True(t, ok)
	require.Len(t, rawRows, 1)

	row, rowOK := rawRows[0].(map[string]any)
	require.True(t, rowOK)
	assert.Equal(t, "bmp", row[rowKeyProtocol])
	tableVal, hasTable := row[rowKeyTable]
	assert.True(t, hasTable, "injected row must carry the table key")
	assert.Nil(t, tableVal, "injected BMP row carries table=null")
	assert.Equal(t, false, row[rowKeySelected])
	assert.Equal(t, false, row[rowKeyHidden])
	assert.Nil(t, row[rowKeyHiddenReason])
	assert.Nil(t, row[rowKeyECMPPaths])
}

// TestADDPATHRowPrefixIsThePrefix verifies that two ADD-PATH paths of the same
// prefix share one bare `prefix` without `[pathID=N]`, carry `path-id` and
// `add-path` under `attributes` on BOTH received and `| best` rows (including
// pathID=0), and count as one distinct `(family, prefix)`.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3, AC-4.
// PREVENTS: `[pathID=N]` leaking into core `prefix` (splitting prefix counts)
// or `| best` dropping `attributes.path-id` / `attributes.add-path`.
func TestADDPATHRowPrefixIsThePrefix(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))
	r.maximumPaths.Store(2)

	peer1 := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true}))

	// Path ID 0 and Path ID 7 for 10.60.0.0/24 with equal cost.
	nlri0 := binary.BigEndian.AppendUint32(nil, 0)
	nlri0 = append(nlri0, 24, 10, 60, 0)
	nlri7 := binary.BigEndian.AppendUint32(nil, 7)
	nlri7 = append(nlri7, 24, 10, 60, 0)

	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, nlri0))
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, nlri7))

	for _, view := range []string{"received", pipeOpBest} {
		rows := showFactsRows(t, r, view)
		require.Len(t, rows, 2, "%s: both ADD-PATH paths present", view)
		distinctPrefixes := make(map[string]struct{})
		gotPathIDs := make([]float64, 0, 2)
		for _, row := range rows {
			pfx, _ := row[rowKeyPrefix].(string)
			assert.Equal(t, "10.60.0.0/24", pfx, "%s: core prefix must not contain [pathID=N]", view)
			distinctPrefixes[pfx] = struct{}{}
			attrs := showRowAttrs(t, row)
			assert.Equal(t, true, attrs["add-path"], "%s: attributes.add-path must be true", view)
			pid, hasPID := attrs["path-id"].(float64)
			require.True(t, hasPID, "%s: attributes.path-id must be present", view)
			gotPathIDs = append(gotPathIDs, pid)
		}
		assert.Len(t, distinctPrefixes, 1, "%s: two ADD-PATH paths share one prefix (prefixes-total=1)", view)
		assert.ElementsMatch(t, []float64{0, 7}, gotPathIDs, "%s: both path IDs preserved under attributes", view)
	}
}

// TestSelectedAnsweredForEveryFamily verifies `selected` and `attributes.best`
// on received, candidate, and `| best` rows across every family of AC-20:
// `ipv4/unicast`, `ipv4/mpls-label`, `ipv4/mpls-vpn` (two labels), `l2vpn/evpn`,
// `ipv4/flow`, plus ADD-PATH.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-20, C-13.
// PREVENTS: non-CIDR or FlowSpec winners answering selected=false or missing
// attributes.best on received/candidates/best rows.
func TestSelectedAnsweredForEveryFamily(t *testing.T) {
	t.Run("unicast_lu_vpn_evpn_and_addpath", func(t *testing.T) {
		r, loc := nextHopReachabilityRIB(t)
		nh1 := netip.MustParseAddr("198.51.100.1")
		nh2 := netip.MustParseAddr("198.51.100.2")
		loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))

		peerA := netip.MustParseAddr("192.0.2.1")
		peerB := netip.MustParseAddr("192.0.2.2")
		r.peerMeta[1] = &peerMetadata{Address: peerA, PeerASN: 65001, LocalASN: 65000}
		r.peerMeta[2] = &peerMetadata{Address: peerB, PeerASN: 65001, LocalASN: 65000}

		ipv4LU := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
		ipv4VPN := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
		l2EVPN := family.Family{AFI: family.AFIL2VPN, SAFI: family.SAFIEVPN}

		ctxPlain, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		ctxAP, _ := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{ipv4VPN: true}))

		// 1. ipv4/unicast: peer B wins (lower MED 50 vs 100).
		feedReceived(r, 1, peerA, ctxPlain, makeIPv4UpdateWithMED(nh1.As4(), 100, 100, []byte{24, 10, 1, 0}))
		feedReceived(r, 2, peerB, ctxPlain, makeIPv4UpdateWithMED(nh2.As4(), 100, 50, []byte{24, 10, 1, 0}))

		// 2. ipv4/mpls-label: peer B wins (MED 50 vs 100).
		luA := makeLUTestNLRI(1001, 24, []byte{10, 2, 0})
		luB := makeLUTestNLRI(2002, 24, []byte{10, 2, 0})
		feedReceived(r, 1, peerA, ctxPlain, makeMPReachWithMED(ipv4LU, nh1.AsSlice(), 100, 100, luA))
		feedReceived(r, 2, peerB, ctxPlain, makeMPReachWithMED(ipv4LU, nh2.AsSlice(), 100, 50, luB))

		// 3. ipv4/mpls-vpn under two different labels, with peer A on ADD-PATH (pathID=3).
		rd := [8]byte{0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x64} // 65001:100
		vpnNH1 := append(make([]byte, 8), nh1.AsSlice()...)
		vpnNH2 := append(make([]byte, 8), nh2.AsSlice()...)
		vpnA := append(binary.BigEndian.AppendUint32(nil, 3), makeVPNTestNLRI([]uint32{300}, rd, 24, []byte{10, 3, 0})...)
		vpnB := makeVPNTestNLRI([]uint32{400}, rd, 24, []byte{10, 3, 0})
		feedReceived(r, 1, peerA, ctxAP, makeMPReachWithMED(ipv4VPN, vpnNH1, 100, 100, vpnA))
		feedReceived(r, 2, peerB, ctxPlain, makeMPReachWithMED(ipv4VPN, vpnNH2, 100, 50, vpnB))

		// 4. l2vpn/evpn: peer B wins (MED 50 vs 100).
		evpnNLRI := nativeEVPNRoute()
		feedReceived(r, 1, peerA, ctxPlain, makeMPReachWithMED(l2EVPN, nh1.AsSlice(), 100, 100, evpnNLRI))
		feedReceived(r, 2, peerB, ctxPlain, makeMPReachWithMED(l2EVPN, nh2.AsSlice(), 100, 50, evpnNLRI))

		families := []string{"ipv4/unicast", "ipv4/mpls-label", "ipv4/mpls-vpn", "l2vpn/evpn"}
		for _, famName := range families {
			for _, scope := range []string{"received", "candidates"} {
				rows := showFactsRows(t, r, scope, "limit", "family", famName)
				require.Len(t, rows, 2, "%s %s: two paths stored", scope, famName)
				for _, row := range rows {
					attrs := showRowAttrs(t, row)
					if attrs[rowKeyPeer] == peerB.String() {
						assert.Equal(t, true, row[rowKeySelected], "%s %s winner selected", scope, famName)
						assert.Equal(t, true, attrs[rowKeyBest], "%s %s winner attributes.best", scope, famName)
					} else {
						assert.Equal(t, false, row[rowKeySelected], "%s %s loser selected", scope, famName)
						assert.Equal(t, false, attrs[rowKeyBest], "%s %s loser attributes.best", scope, famName)
					}
				}
			}
			bestRows := showFactsRows(t, r, pipeOpBest, "limit", "family", famName)
			require.Len(t, bestRows, 1, "| best %s: winner alone", famName)
			assert.Equal(t, peerB.String(), showRowPeer(t, bestRows[0]), "| best %s winner peer", famName)
			assert.Equal(t, true, bestRows[0][rowKeySelected])
			assert.Equal(t, true, showRowAttrs(t, bestRows[0])[rowKeyBest])
		}
	})

	t.Run("ipv4_flow", func(t *testing.T) {
		bus := newTestEventBus()
		SetEventBus(bus)
		r, calls := sourceLeaseTestRIBWithForwarding(t, true, false)
		calls.issued = map[uint64]uint64{1: 1, 2: 2}

		peerA := netip.MustParseAddr("192.0.2.1")
		peerB := netip.MustParseAddr("192.0.2.2")
		r.peerMeta[1] = &peerMetadata{Address: peerA, PeerASN: 65001, LocalASN: 65000}
		r.peerMeta[2] = &peerMetadata{Address: peerB, PeerASN: 65001, LocalASN: 65000}
		ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

		nlri := flowspecNLRI(24, 10, 0, 0)
		flowValidationReceive(t, r, 1, peerA, 65001, 1, family.IPv4Unicast, []byte{8, 10},
			flowValidationAttrs(flowValidationPath(2, 65001), netip.MustParseAddr("1.1.1.1"), 0, nil), false)
		flowValidationReceiveBody(t, r, 1, peerA, ctxID, flowspecAnnounceBody(200, nlri))
		flowValidationReceiveBody(t, r, 2, peerB, ctxID, flowspecAnnounceBody(100, nlri))

		for _, scope := range []string{"received", "candidates"} {
			rows := showFactsRows(t, r, scope, "limit", "family", "ipv4/flow")
			require.Len(t, rows, 2, "%s ipv4/flow: two FlowSpec paths", scope)
			for _, row := range rows {
				attrs := showRowAttrs(t, row)
				if attrs[rowKeyPeer] == peerB.String() {
					assert.Equal(t, true, row[rowKeySelected], "%s ipv4/flow winner selected", scope)
					assert.Equal(t, true, attrs[rowKeyBest], "%s ipv4/flow winner attributes.best", scope)
				} else {
					assert.Equal(t, false, row[rowKeySelected], "%s ipv4/flow loser selected", scope)
					assert.Equal(t, false, attrs[rowKeyBest], "%s ipv4/flow loser attributes.best", scope)
				}
			}
		}
		bestRows := showFactsRows(t, r, pipeOpBest, "limit", "family", "ipv4/flow")
		require.Len(t, bestRows, 1, "| best ipv4/flow: winner alone")
		assert.Equal(t, peerB.String(), showRowPeer(t, bestRows[0]))
		assert.Equal(t, true, bestRows[0][rowKeySelected])
		assert.Equal(t, true, showRowAttrs(t, bestRows[0])[rowKeyBest])
	})
}

// TestSelectedNullWhenElectionUnrecorded verifies that when the best-path
// interner table is full and an election cannot be recorded, received and
// candidate rows carry `selected: null`, `ecmp-paths: null`, and omit
// `attributes.best`, while `| best` emits a rejected row carrying
// `codeDoctorBGPBestChangeUntracked`; a later election that can be recorded
// clears the unrecorded mark.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-20, C-13.
// PREVENTS: an unrecorded election silently presenting `selected: false` or
// silently disappearing from `| best`.
func TestSelectedNullWhenElectionUnrecorded(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nh := netip.MustParseAddr("198.51.100.1")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))

	// Saturate the peer interner table so the election cannot be recorded.
	r.bestPathInterner.peersMu.Lock()
	r.bestPathInterner.peers = make([]string, internerCap)
	r.bestPathInterner.peerOwners = make([]uint64, internerCap)
	r.bestPathInterner.peerRefs = make([]uint64, internerCap)
	r.bestPathInterner.peersMu.Unlock()

	peer1 := netip.MustParseAddr("192.0.2.1")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	feedReceived(r, 1, peer1, ctxID, makeIPv4UnicastUpdateBody(nh.As4(), []byte{24, 10, 77, 0}))

	for _, scope := range []string{"received", "candidates"} {
		rows := showFactsRows(t, r, scope)
		require.Len(t, rows, 1, "%s: one stored row", scope)
		row := rows[0]
		selVal, hasSel := row[rowKeySelected]
		require.True(t, hasSel, "%s: selected key must be present", scope)
		assert.Nil(t, selVal, "%s: unrecorded route must write selected=null", scope)
		assert.Nil(t, row[rowKeyECMPPaths], "%s: unrecorded route must write ecmp-paths=null", scope)
		attrs := showRowAttrs(t, row)
		assert.NotContains(t, attrs, rowKeyBest, "%s: unrecorded route must omit attributes.best", scope)
	}

	// `| best` emits a rejected row naming the route and the doctor code.
	records, isWalk := r.bestPipeline("*", nil).(sdk.Records)
	require.True(t, isWalk)
	var itemCount int
	var faults []map[string]any
	for rec := range records.Rows {
		if rec.Item != nil {
			itemCount++
		}
		if rec.Fault != nil {
			raw := rec.Fault.AppendTo(nil)
			var f map[string]any
			require.NoError(t, json.Unmarshal(raw, &f))
			faults = append(faults, f)
		}
	}
	assert.Equal(t, 0, itemCount, "no best row emitted for unrecorded route")
	require.Len(t, faults, 1, "| best must emit one rejected row for the unrecorded route")
	assert.Equal(t, codeDoctorBGPBestChangeUntracked, faults[0]["code"])
	assert.Equal(t, "ipv4/unicast", faults[0]["family"])
	assert.Equal(t, "10.77.0.0/24", faults[0]["prefix"])

	// Free interner capacity and run a recorded election: unrecorded state ends.
	r.bestPathInterner.peersMu.Lock()
	r.bestPathInterner.peers = nil
	r.bestPathInterner.peerOwners = nil
	r.bestPathInterner.peerRefs = nil
	r.bestPathInterner.peersFree = nil
	r.bestPathInterner.peerIdx = make(map[bestPeer]uint16)
	r.bestPathInterner.peersMu.Unlock()

	r.reselectAIGPRoutes()

	rows := showFactsRows(t, r, "received")
	require.Len(t, rows, 1)
	assert.Equal(t, true, rows[0][rowKeySelected])
	assert.Equal(t, true, showRowAttrs(t, rows[0])[rowKeyBest])

	bestRows := showFactsRows(t, r, pipeOpBest)
	require.Len(t, bestRows, 1)
	assert.Equal(t, "10.77.0.0/24", bestRows[0][rowKeyPrefix])
}

// TestReceivedRowCarriesMultipathSet verifies that on `| received` and
// `| candidates`, a multipath sibling carries `selected: true`, `ecmp-paths: 2`,
// and `attributes.best: false`, while the winner carries `attributes.best: true`
// and a non-member loser carries `selected: false` and `ecmp-paths: null`.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-21, C-14.
// PREVENTS: received rows marking multipath siblings as unselected.
func TestReceivedRowCarriesMultipathSet(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	nh3 := netip.MustParseAddr("198.51.100.3")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))
	r.maximumPaths.Store(2)

	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	peer3 := netip.MustParseAddr("192.0.2.3")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[3] = &peerMetadata{Address: peer3, PeerASN: 65001, LocalASN: 65000}
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	// Peer 1 and Peer 2 tie at MED 10; Peer 3 loses with MED 50.
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, []byte{24, 10, 80, 0}))
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, []byte{24, 10, 80, 0}))
	feedReceived(r, 3, peer3, ctxID, makeIPv4UpdateWithMED(nh3.As4(), 100, 50, []byte{24, 10, 80, 0}))

	for _, scope := range []string{"received", "candidates"} {
		rows := showFactsRows(t, r, scope)
		require.Len(t, rows, 3, scope)

		w := showFactsRowByPeerPrefix(t, rows, peer1.String(), "10.80.0.0/24")
		s := showFactsRowByPeerPrefix(t, rows, peer2.String(), "10.80.0.0/24")
		l := showFactsRowByPeerPrefix(t, rows, peer3.String(), "10.80.0.0/24")

		assert.Equal(t, true, w[rowKeySelected], "%s winner selected", scope)
		assert.Equal(t, float64(2), w[rowKeyECMPPaths], "%s winner ecmp-paths", scope)
		assert.Equal(t, true, showRowAttrs(t, w)[rowKeyBest], "%s winner best", scope)

		assert.Equal(t, true, s[rowKeySelected], "%s sibling selected", scope)
		assert.Equal(t, float64(2), s[rowKeyECMPPaths], "%s sibling ecmp-paths", scope)
		assert.Equal(t, false, showRowAttrs(t, s)[rowKeyBest], "%s sibling best", scope)

		assert.Equal(t, false, l[rowKeySelected], "%s loser selected", scope)
		assert.Nil(t, l[rowKeyECMPPaths], "%s loser ecmp-paths", scope)
		assert.Equal(t, false, showRowAttrs(t, l)[rowKeyBest], "%s loser best", scope)
	}
}

// TestMultipathSetFollowsEveryChange exercises every transition of AC-21 in
// sequence and asserts that `| received`, `| candidates`, `| best`, and the
// Loc-RIB path agree on the exact member set after every single step.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-21, C-14.
// PREVENTS: stale multipath members surviving a withdraw, attribute change,
// better path, sibling session down, winner session down, or maximum-paths
// reload.
func TestMultipathSetFollowsEveryChange(t *testing.T) {
	r := newRIBManager(nil)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	nh3 := netip.MustParseAddr("198.51.100.3")
	nh4 := netip.MustParseAddr("198.51.100.4")
	loc := electionFixtureLocRIB(t, r, nh1, nh2, nh3, nh4)
	tx := r.newConfigTx(false)
	require.NoError(t, tx.Configure(ribSections(`"multipath":{"maximum-paths":2}`)))

	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	peer3 := netip.MustParseAddr("192.0.2.3")
	peer4 := netip.MustParseAddr("192.0.2.4")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[3] = &peerMetadata{Address: peer3, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[4] = &peerMetadata{Address: peer4, PeerASN: 65001, LocalASN: 65000}
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 1, DestinationSession: 11, PeerAddress: peer1.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 2, DestinationSession: 22, PeerAddress: peer2.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 3, DestinationSession: 33, PeerAddress: peer3.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 4, DestinationSession: 44, PeerAddress: peer4.String(), State: rpc.SessionStateUp})
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	pfx := []byte{24, 10, 90, 0} // 10.90.0.0/24
	probe := netip.MustParseAddr("10.90.0.1")

	assertSelection := func(step string, wantWinner string, wantSiblings []string, wantNextHops []netip.Addr) {
		t.Helper()
		wantMembers := append([]string{wantWinner}, wantSiblings...)
		var wantECMP any
		if len(wantMembers) >= 2 {
			wantECMP = float64(len(wantMembers))
		}
		memberSet := make(map[string]bool, len(wantMembers))
		for _, m := range wantMembers {
			memberSet[m] = true
		}

		for _, scope := range []string{"received", "candidates"} {
			rows := showFactsRows(t, r, scope)
			selectedPeers := make([]string, 0, len(wantMembers))
			for _, row := range rows {
				attrs := showRowAttrs(t, row)
				peer := showRowPeer(t, row)
				if memberSet[peer] {
					selectedPeers = append(selectedPeers, peer)
					assert.Equal(t, true, row[rowKeySelected], "%s (%s) member %s selected", step, scope, peer)
					assert.Equal(t, wantECMP, row[rowKeyECMPPaths], "%s (%s) member %s ecmp-paths", step, scope, peer)
					assert.Equal(t, peer == wantWinner, attrs[rowKeyBest], "%s (%s) member %s best", step, scope, peer)
					assert.Equal(t, false, row[rowKeyHidden], "%s (%s) member %s hidden", step, scope, peer)
				} else {
					assert.Equal(t, false, row[rowKeySelected], "%s (%s) non-member %s selected", step, scope, peer)
					assert.Nil(t, row[rowKeyECMPPaths], "%s (%s) non-member %s ecmp-paths", step, scope, peer)
					assert.Equal(t, false, attrs[rowKeyBest], "%s (%s) non-member %s best", step, scope, peer)
				}
			}
			assert.ElementsMatch(t, wantMembers, selectedPeers, "%s (%s) selected peers", step, scope)
		}

		bestRows := showFactsRows(t, r, pipeOpBest)
		gotBestPeers := make([]string, 0, len(bestRows))
		for _, row := range bestRows {
			attrs := showRowAttrs(t, row)
			peer := showRowPeer(t, row)
			gotBestPeers = append(gotBestPeers, peer)
			assert.Equal(t, true, row[rowKeySelected], "%s (| best) %s selected", step, peer)
			assert.Equal(t, wantECMP, row[rowKeyECMPPaths], "%s (| best) %s ecmp-paths", step, peer)
			assert.Equal(t, peer == wantWinner, attrs[rowKeyBest], "%s (| best) %s best", step, peer)
		}
		assert.Equal(t, wantMembers, gotBestPeers, "%s (| best) ordered members", step)

		path, _, found := loc.LPM(family.IPv4Unicast, probe)
		require.True(t, found, "%s: Loc-RIB must hold 10.90.0.0/24", step)
		gotHops := append([]netip.Addr{path.NextHop}, extractECMPAddrs(path.ECMP)...)
		assert.Equal(t, wantNextHops, gotHops, "%s: Loc-RIB next hops", step)
	}

	// Step 1: 3 peers tied with maximum-paths 2 -> peer 1 (winner) + peer 2 (sibling).
	feedReceived(r, 3, peer3, ctxID, makeIPv4UpdateWithMED(nh3.As4(), 100, 10, pfx))
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, pfx))
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, pfx))
	assertSelection("initial 3 tied max=2", peer1.String(), []string{peer2.String()}, []netip.Addr{nh1, nh2})

	// Repeated elections over unchanged routes keep the exact same two members.
	for range 5 {
		r.reselectAIGPRoutes()
		assertSelection("repeated election", peer1.String(), []string{peer2.String()}, []netip.Addr{nh1, nh2})
	}

	// Step 2: sibling (peer 2) withdraws -> peer 3 is promoted into the set.
	feedReceived(r, 2, peer2, ctxID, makeIPv4WithdrawBody(pfx))
	assertSelection("sibling withdrawn", peer1.String(), []string{peer3.String()}, []netip.Addr{nh1, nh3})

	// Restore peer 2 for subsequent steps.
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, pfx))
	assertSelection("peer 2 restored", peer1.String(), []string{peer2.String()}, []netip.Addr{nh1, nh2})

	// Step 3: a strictly better path arrives from peer 4 (LOCAL_PREF 200) -> single path, ecmp-paths null.
	feedReceived(r, 4, peer4, ctxID, makeIPv4UpdateWithMED(nh4.As4(), 200, 10, pfx))
	assertSelection("better path arrived", peer4.String(), nil, []netip.Addr{nh4})

	// Withdraw peer 4 -> back to peer 1 + peer 2.
	feedReceived(r, 4, peer4, ctxID, makeIPv4WithdrawBody(pfx))
	assertSelection("better path withdrawn", peer1.String(), []string{peer2.String()}, []netip.Addr{nh1, nh2})

	// Step 4: sibling (peer 2) attributes worsen (MED 10 -> 50) -> peer 3 replaces it.
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 50, pfx))
	assertSelection("sibling attributes changed", peer1.String(), []string{peer3.String()}, []netip.Addr{nh1, nh3})

	// Restore peer 2 to MED 10 -> back to peer 1 + peer 2.
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, pfx))
	assertSelection("peer 2 MED restored", peer1.String(), []string{peer2.String()}, []netip.Addr{nh1, nh2})

	// Step 5: sibling (peer 2) session down -> peer 3 promoted, nh2 gone from Loc-RIB.
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerOwner: 2, DestinationSession: 22, PeerAddress: peer2.String(), State: rpc.SessionStateDown,
	})
	assertSelection("sibling session down", peer1.String(), []string{peer3.String()}, []netip.Addr{nh1, nh3})

	// Re-add peer 2 and peer 4 (tied) so we have 4 peers for winner-down & reloads.
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 2, DestinationSession: 23, PeerAddress: peer2.String(), State: rpc.SessionStateUp})
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, pfx))
	feedReceived(r, 4, peer4, ctxID, makeIPv4UpdateWithMED(nh4.As4(), 100, 10, pfx))
	assertSelection("3+ peers before winner down", peer1.String(), []string{peer2.String()}, []netip.Addr{nh1, nh2})

	// Step 6: winner (peer 1) session down -> peer 2 becomes winner, peer 3 sibling.
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerOwner: 1, DestinationSession: 11, PeerAddress: peer1.String(), State: rpc.SessionStateDown,
	})
	assertSelection("winner session down", peer2.String(), []string{peer3.String()}, []netip.Addr{nh2, nh3})

	// Step 7: reload maximum-paths to 3 -> peer 2 + peer 3 + peer 4.
	require.NoError(t, tx.Verify(ribSections(`"multipath":{"maximum-paths":3}`)))
	require.NoError(t, tx.Apply())
	assertSelection("reload maximum-paths=3", peer2.String(), []string{peer3.String(), peer4.String()}, []netip.Addr{nh2, nh3, nh4})

	// Step 8: reload maximum-paths to 1 -> peer 2 alone, ecmp-paths null.
	require.NoError(t, tx.Verify(ribSections(`"multipath":{"maximum-paths":1}`)))
	require.NoError(t, tx.Apply())
	assertSelection("reload maximum-paths=1", peer2.String(), nil, []netip.Addr{nh2})
}

func extractECMPAddrs(hops []locrib.NextHop) []netip.Addr {
	out := make([]netip.Addr, 0, len(hops))
	for _, h := range hops {
		out = append(out, h.Addr)
	}
	return out
}

// TestDepartedSiblingElectsItsRoutesAgain proves that when a peer that won NO
// route — only acted as a multipath sibling — goes down, its routes are
// re-elected and its stale next hop leaves the Loc-RIB immediately.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-21 (departed-sibling repair).
// PREVENTS: purgeBestPrevSlot scanning only winners and leaving a dead
// sibling's next hop in the Loc-RIB ECMP set.
func TestDepartedSiblingElectsItsRoutesAgain(t *testing.T) {
	r := newRIBManager(nil)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	loc := electionFixtureLocRIB(t, r, nh1, nh2)
	r.maximumPaths.Store(2)

	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 1, DestinationSession: 11, PeerAddress: peer1.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 2, DestinationSession: 22, PeerAddress: peer2.String(), State: rpc.SessionStateUp})
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	// Peer 1 wins both prefixes; Peer 2 is ONLY a multipath sibling on 10.91.0.0/24
	// and holds no route where it is the winner.
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, []byte{24, 10, 91, 0}))
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, []byte{24, 10, 91, 0}))
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, []byte{24, 10, 92, 0}))

	path, _, found := loc.LPM(family.IPv4Unicast, netip.MustParseAddr("10.91.0.1"))
	require.True(t, found)
	require.Equal(t, []netip.Addr{nh2}, extractECMPAddrs(path.ECMP), "sibling next hop installed before down")

	// Peer 2 goes down.
	r.handleStructuredState(&rpc.StructuredEvent{
		PeerOwner: 2, DestinationSession: 22, PeerAddress: peer2.String(), State: rpc.SessionStateDown,
	})

	path, _, found = loc.LPM(family.IPv4Unicast, netip.MustParseAddr("10.91.0.1"))
	require.True(t, found, "winner route must remain in Loc-RIB")
	assert.Equal(t, nh1, path.NextHop)
	assert.Empty(t, path.ECMP, "departed sibling next hop must leave Loc-RIB immediately")

	bestRows := showFactsRows(t, r, pipeOpBest, "limit", "prefix", "10.91.0.0/24")
	require.Len(t, bestRows, 1)
	assert.Equal(t, peer1.String(), showRowPeer(t, bestRows[0]))
	assert.Nil(t, bestRows[0][rowKeyECMPPaths])
}

// TestMultipathSiblingsInDecisionOrder proves that when more equal-cost paths
// tie than `maximum-paths`, SelectMultipath picks siblings in deterministic
// decision-process order regardless of candidate slice order.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-21, C-14.
// PREVENTS: Go map iteration order deciding which tied paths enter the ECMP
// set across repeated elections.
func TestMultipathSiblingsInDecisionOrder(t *testing.T) {
	makeCandidate := func(peer string, routerID string) *Candidate {
		return &Candidate{
			PeerAddr:     peer,
			PeerIP:       netip.MustParseAddr(peer),
			PeerASN:      65001,
			LocalASN:     65000,
			LocalPref:    100,
			ASPathLen:    1,
			Origin:       0,
			MED:          10,
			IGPCost:      10,
			OriginatorIP: netip.MustParseAddr(routerID),
		}
	}

	c1 := makeCandidate("192.0.2.1", "1.1.1.1")
	c2 := makeCandidate("192.0.2.2", "2.2.2.2")
	c3 := makeCandidate("192.0.2.3", "3.3.3.3")
	c4 := makeCandidate("192.0.2.4", "4.4.4.4")
	c5 := makeCandidate("192.0.2.5", "5.5.5.5")

	orders := [][]*Candidate{
		{c1, c2, c3, c4, c5},
		{c5, c4, c3, c2, c1},
		{c3, c5, c1, c4, c2},
		{c4, c2, c5, c3, c1},
		{c2, c3, c4, c5, c1},
	}

	for idx, input := range orders {
		// Copy slice so SelectMultipath swaps do not mutate shared test fixtures.
		cands := append([]*Candidate(nil), input...)
		best, sibs := SelectMultipath(cands, 3, false)
		require.NotNil(t, best, "order %d", idx)
		assert.Equal(t, "192.0.2.1", best.PeerAddr, "order %d winner", idx)
		require.Len(t, sibs, 2, "order %d sibling count", idx)
		assert.Equal(t, "192.0.2.2", sibs[0].PeerAddr, "order %d first sibling in decision order", idx)
		assert.Equal(t, "192.0.2.3", sibs[1].PeerAddr, "order %d second sibling in decision order", idx)
	}
}

// TestSinglePathElectionStoresNoSet verifies R-13: at `maximum-paths 1` no
// sibling map is allocated in bestPrevStore, and an unchanged multipath
// election leaves `sh.store.revision` and the stored sibling slice backing
// untouched.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-21, R-13.
// PREVENTS: per-route sibling storage cost when multipath is off, or churn and
// extra allocations when an equal-cost election repeats unchanged.
func TestSinglePathElectionStoresNoSet(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))

	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 1, DestinationSession: 11, PeerAddress: peer1.String(), State: rpc.SessionStateUp})
	r.handleStructuredState(&rpc.StructuredEvent{PeerOwner: 2, DestinationSession: 22, PeerAddress: peer2.String(), State: rpc.SessionStateUp})
	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))

	pfx := netip.MustParsePrefix("10.95.0.0/24")
	wire := []byte{24, 10, 95, 0}

	// Single-path default (maximum-paths 1): no sibling map allocated.
	r.maximumPaths.Store(1)
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, wire))
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, wire))

	fs := r.bestPrev.familyShards(family.IPv4Unicast, false)
	require.NotNil(t, fs)
	sh := fs.shardFor(pfx)
	sh.mu.RLock()
	assert.Nil(t, sh.store.siblings, "maximum-paths 1 must allocate no sibling map")
	sh.mu.RUnlock()

	// Enable maximum-paths 2 and re-elect: sibling slice is stored once.
	r.maximumPaths.Store(2)
	r.checkBestPathChange(family.IPv4Unicast, wire, false, nil)

	sh.mu.RLock()
	revBefore := sh.store.revision
	sibsBefore := sh.store.cidrSiblings(pfx)
	require.Len(t, sibsBefore, 1)
	ptrBefore := unsafe.SliceData(sibsBefore)
	sh.mu.RUnlock()

	// Unchanged election must neither bump revision nor reallocate the sibling slice.
	r.checkBestPathChange(family.IPv4Unicast, wire, false, nil)

	sh.mu.RLock()
	revAfter := sh.store.revision
	sibsAfter := sh.store.cidrSiblings(pfx)
	require.Len(t, sibsAfter, 1)
	ptrAfter := unsafe.SliceData(sibsAfter)
	sh.mu.RUnlock()

	assert.Equal(t, revBefore, revAfter, "unchanged multipath election must not bump shard revision")
	assert.Equal(t, ptrBefore, ptrAfter, "unchanged multipath election must keep the existing sibling slice without writing")
}

// TestBestListsTheRecordedSelection proves that `| best` answers the exact set
// of received rows with `selected == true`, including under RFC 4724 selection
// deferral where both answer nothing selected until deferral releases.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-21, C-14.
// PREVENTS: `| best` re-running elections on the fly and showing a winner
// while selection deferral holds the family unselected.
func TestBestListsTheRecordedSelection(t *testing.T) {
	r, loc := nextHopReachabilityRIB(t)
	nh1 := netip.MustParseAddr("198.51.100.1")
	nh2 := netip.MustParseAddr("198.51.100.2")
	loc.Insert(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), igpRoute(10))
	r.maximumPaths.Store(2)

	clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
	peer1 := netip.MustParseAddr("192.0.2.1")
	peer2 := netip.MustParseAddr("192.0.2.2")
	r.peerMeta[1] = &peerMetadata{Address: peer1, PeerASN: 65001, LocalASN: 65000}
	r.peerMeta[2] = &peerMetadata{Address: peer2, PeerASN: 65001, LocalASN: 65000}

	// Arm selection deferral before routes arrive.
	require.True(t, r.selectionDefer.arm(clk, 30*time.Second, []netip.Addr{peer1}, r.reselectDeferredFamily, func() {}))
	t.Cleanup(r.selectionDefer.stop)

	ctxID, _ := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	feedReceived(r, 1, peer1, ctxID, makeIPv4UpdateWithMED(nh1.As4(), 100, 10, []byte{24, 10, 99, 0}))
	feedReceived(r, 2, peer2, ctxID, makeIPv4UpdateWithMED(nh2.As4(), 100, 10, []byte{24, 10, 99, 0}))

	// While deferred: no received row is selected and `| best` answers empty.
	receivedDeferred := showFactsRows(t, r, "received")
	require.Len(t, receivedDeferred, 2)
	for _, row := range receivedDeferred {
		assert.Equal(t, false, row[rowKeySelected], "under deferral received row must have selected=false")
	}
	bestDeferred := showFactsRows(t, r, pipeOpBest)
	assert.Empty(t, bestDeferred, "under deferral | best must answer no rows")

	// Expire Selection_Deferral_Timer -> elections run and both views agree.
	clk.Add(30 * time.Second)

	receivedAfter := showFactsRows(t, r, "received")
	selectedFromReceived := make([]string, 0, 2)
	for _, row := range receivedAfter {
		if row[rowKeySelected] == true {
			selectedFromReceived = append(selectedFromReceived, showRowPeer(t, row))
		}
	}
	bestAfter := showFactsRows(t, r, pipeOpBest)
	peersFromBest := make([]string, 0, len(bestAfter))
	for _, row := range bestAfter {
		peersFromBest = append(peersFromBest, showRowPeer(t, row))
	}
	require.Len(t, peersFromBest, 2)
	assert.ElementsMatch(t, selectedFromReceived, peersFromBest, "| best must equal received rows with selected=true")
}
