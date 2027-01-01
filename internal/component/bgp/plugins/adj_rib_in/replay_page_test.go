// Tests for the paged replay answer the replay owner relays itself. They drive
// the store through handleCommand and the owner's loop (ribevents.RelayReplay),
// so the property under test is the one a late destination sees: every stored
// route arrives exactly once, in frames the transport accepts, whatever the
// table's size.

package adj_rib_in

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/seqmap"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReplayRoutesWholeTableAcrossPages proves that a table larger than one
// page reaches the destination whole.
//
// Method: store 200 routes whose attributes are each 87 KB of base64, about
// 17 MB serialized, so the walk must cross at least two page boundaries. Answer
// the owner's reads from handleCommand, marshaled as the transport carries
// them, and collect what the owner relays.
//
// VALIDATES: every stored route is relayed exactly once, by the caller, in
// ascending store order; each answer and each relay frame stays under
// rpc.MaxMessageSize; the store relays nothing itself.
// PREVENTS: a replay that loses the routes past the first frame, or sends a
// page boundary route twice.
func TestReplayRoutesWholeTableAcrossPages(t *testing.T) {
	r := newTestManager(t)
	r.routeRelayer = func(string, []rpc.StoredRoute) error {
		t.Error("the store must answer the routes, never relay them itself")
		return nil
	}

	attrHex := strings.Repeat("ab", 65535)
	const routeCount = 200
	m := seqmap.New[compactRouteKey, *RawRoute]()
	for i := range routeCount {
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i / 256), byte(i % 256), 0}), 24)
		m.Put(routeKeyFromStrings(family.IPv4Unicast, prefix.String(), 0), uint64(i+1), &RawRoute{
			Family: family.IPv4Unicast, AttrHex: attrHex, NHopHex: "0a000001",
			NLRIHex: "18" + hex.EncodeToString(prefix.Addr().AsSlice()[:3]),
		})
	}
	r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.1")}] = m

	answers := 0
	dispatch := func(_ context.Context, command string, args ...string) (string, json.RawMessage, error) {
		status, data, err := r.handleCommand(command, args, "")
		if err != nil {
			return status, nil, err
		}
		encoded, err := json.Marshal(data)
		require.NoError(t, err)
		assert.Less(t, len(encoded), rpc.MaxMessageSize, "a page answer must fit one frame")
		answers++
		return status, encoded, nil
	}
	var relayed []string
	relay := func(_ context.Context, destination string, routes []rpc.StoredRoute) error {
		assert.Equal(t, "127.0.0.2", destination)
		frame, err := json.Marshal(rpc.RelayStoredRouteInput{Destination: destination, Routes: routes})
		require.NoError(t, err)
		assert.Less(t, len(frame), rpc.MaxMessageSize, "the owner's relay of one page must fit one frame")
		for i := range routes {
			relayed = append(relayed, hex.EncodeToString(routes[i].NLRI))
		}
		return nil
	}

	progress, err := ribevents.RelayReplay(t.Context(), dispatch, relay, "127.0.0.2", 0, "")
	require.NoError(t, err)

	require.Greater(t, answers, 2, "the fixture must cross a page boundary, or it proves nothing")
	assert.Equal(t, routeCount, progress.Replayed)
	assert.Equal(t, uint64(routeCount), progress.LastIndex)
	require.Len(t, relayed, routeCount)
	for i := range routeCount {
		prefix := netip.AddrFrom4([4]byte{10, byte(i / 256), byte(i % 256), 0})
		assert.Equal(t, "18"+hex.EncodeToString(prefix.AsSlice()[:3]), relayed[i], "route %d out of store order", i)
	}
}

// TestReplayRoutesRefusesMissingCursor pins the argument contract: the owner
// always names its cursor, so a call without one is a caller defect, not a
// request for the whole table.
//
// VALIDATES: replay routes with only a target answers statusError.
// PREVENTS: an owner that dropped its cursor silently restarting from 0 on
// every page and looping.
func TestReplayRoutesRefusesMissingCursor(t *testing.T) {
	r := newTestManager(t)
	status, _, err := r.handleCommand(ribevents.ReplayRoutesCommand, []string{"127.0.0.2"}, "")
	require.ErrorIs(t, err, errAdjRibInReplayRoutesArgs)
	assert.Equal(t, statusError, status)
}

// replayTestRoute is the stored route the page tests put at index i: a /24
// under 10/8 whose attributes are attrHex.
func replayTestRoute(i int, attrHex string) (compactRouteKey, *RawRoute) {
	prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{10, byte(i / 256), byte(i % 256), 0}), 24)
	return routeKeyFromStrings(family.IPv4Unicast, prefix.String(), 0), &RawRoute{
		Family: family.IPv4Unicast, AttrHex: attrHex, NHopHex: "0a000001",
		NLRIHex: "18" + hex.EncodeToString(prefix.Addr().AsSlice()[:3]),
	}
}

// TestReplayRoutesInterleavedSourcesAcrossPages proves that a page is the
// lowest store sequences across EVERY source, not one source's run, and that
// the store changing between pages neither loses nor repeats a route.
//
// Method: two sources hold 200 large routes whose sequences interleave (the
// even indexes on one, the odd on the other), so a page cut from one source's
// walk alone would skip the other's lower sequences when the next page resumes
// past it. After the first page the test deletes a route not yet relayed and
// puts a new one past every stored sequence, as live ingest does mid-replay.
//
// VALIDATES: every route stored when its page is read is relayed exactly once,
// in ascending store sequence across both sources; the deleted route is not
// relayed; the route put mid-replay is.
// PREVENTS: a page that sorts or bounds per source and so strands the other
// source's routes behind the cursor.
func TestReplayRoutesInterleavedSourcesAcrossPages(t *testing.T) {
	r := newTestManager(t)
	attrHex := strings.Repeat("ab", 65535)
	sources := [2]*seqmap.Map[compactRouteKey, *RawRoute]{
		seqmap.New[compactRouteKey, *RawRoute](), seqmap.New[compactRouteKey, *RawRoute](),
	}
	r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.1")}] = sources[0]
	r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.3")}] = sources[1]
	const routeCount = 200
	for i := range routeCount {
		key, route := replayTestRoute(i, attrHex)
		sources[i%2].Put(key, uint64(i+1), route)
	}
	const deleted, added = 197, routeCount // index 197 sits on sources[1], past the first page

	answers := 0
	dispatch := func(_ context.Context, command string, args ...string) (string, json.RawMessage, error) {
		status, data, err := r.handleCommand(command, args, "")
		if err != nil {
			return status, nil, err
		}
		answers++
		if answers == 1 {
			key, _ := replayTestRoute(deleted, attrHex)
			require.True(t, sources[deleted%2].Delete(key), "the fixture must delete a stored route")
			key, route := replayTestRoute(added, attrHex)
			sources[added%2].Put(key, uint64(added+1), route)
		}
		encoded, err := json.Marshal(data)
		require.NoError(t, err)
		return status, encoded, nil
	}
	var relayed []string
	relay := func(_ context.Context, _ string, routes []rpc.StoredRoute) error {
		for i := range routes {
			relayed = append(relayed, hex.EncodeToString(routes[i].NLRI))
		}
		return nil
	}

	progress, err := ribevents.RelayReplay(t.Context(), dispatch, relay, "127.0.0.2", 0, "")
	require.NoError(t, err)

	var want []string
	for i := range added + 1 {
		if i == deleted {
			continue
		}
		_, route := replayTestRoute(i, attrHex)
		want = append(want, route.NLRIHex)
	}
	assert.Equal(t, want, relayed, "every route once, in ascending store sequence across both sources")
	assert.Equal(t, len(want), progress.Replayed)
	assert.Equal(t, uint64(added+1), progress.LastIndex)
	assert.Greater(t, answers, 2, "the fixture must cross a page boundary, or it proves nothing")
}

// TestReplayPageAsymmetricSourcesAcrossPages proves that one page bound holds
// across every source when the sources differ in route size: a source of large
// routes fills its share of a page in a few routes while a source of small
// routes would fit far more, and the page must still not reach past a large
// route it left out.
//
// Method: source A holds every fourth sequence with a 1,500-character
// attribute block, one of them past the page budget on its own; source B holds
// the rest with an 8-byte block. buildReplayPage is read page by page at a
// 6,000-byte budget, resuming from LastIndex. After the first page the test
// deletes one unsent route from each source and puts one past every stored
// sequence on each, as live ingest does mid-replay. The walk runs 32 times,
// because the store visits sources in Go's random map order, and the bound
// must hold in every order.
//
// VALIDATES: every route stored when its page is read arrives exactly once, in
// ascending sequence across both sources; the deleted routes do not, the added
// ones do; each page stays inside the budget unless it is one route larger
// than the budget; the last page says More false.
// PREVENTS: a bound that lets the small source carry the page past a large
// route the large source's walk left out, so the next page resumes beyond it
// and the route is never sent.
func TestReplayPageAsymmetricSourcesAcrossPages(t *testing.T) {
	const (
		routeCount = 200
		budget     = 6000
		oversized  = 100 // On source A, larger than budget on its own.
	)
	large, small := strings.Repeat("ab", 750), strings.Repeat("ab", 8)
	attrFor := func(i int) string {
		if i == oversized {
			return strings.Repeat("ab", budget)
		}
		if i%4 == 0 {
			return large
		}
		return small
	}
	sourceFor := func(i int) int {
		if i%4 == 0 {
			return 0
		}
		return 1
	}
	deleted := [2]int{136, 137}                 // Unsent after page one, on A and on B.
	added := [2]int{routeCount, routeCount + 1} // Past every stored sequence, on A and on B.
	target := netip.MustParseAddr("127.0.0.2")

	for round := range 32 {
		r := newTestManager(t)
		sources := [2]*seqmap.Map[compactRouteKey, *RawRoute]{
			seqmap.New[compactRouteKey, *RawRoute](), seqmap.New[compactRouteKey, *RawRoute](),
		}
		r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.1")}] = sources[0]
		r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.3")}] = sources[1]
		for i := range routeCount {
			key, route := replayTestRoute(i, attrFor(i))
			sources[sourceFor(i)].Put(key, uint64(i+1), route)
		}

		var relayed []string
		var cursor uint64
		pages := 0
		for {
			page := r.buildReplayPage(target, cursor, unboundedReplay(), budget)
			pages++
			require.Less(t, pages, 1000, "round %d: the paging walk must end", round)
			octets := 0
			for i := range page.Routes {
				octets += relayRouteJSONMax(&page.Routes[i])
				relayed = append(relayed, hex.EncodeToString(page.Routes[i].NLRI))
			}
			if len(page.Routes) > 1 {
				assert.LessOrEqual(t, octets, budget, "round %d page %d: past the budget", round, pages)
			}
			if pages == 1 {
				for _, i := range deleted {
					key, _ := replayTestRoute(i, attrFor(i))
					require.True(t, sources[sourceFor(i)].Delete(key), "the fixture must delete a stored route")
				}
				for n, i := range added {
					key, route := replayTestRoute(i, attrFor(n*4+1))
					sources[n].Put(key, uint64(i+1), route)
				}
			}
			if !page.More {
				break
			}
			require.NotEmpty(t, page.Routes, "round %d page %d: More with no route", round, pages)
			cursor = page.LastIndex
		}

		var want []string
		for i := range routeCount + len(added) {
			if i == deleted[0] || i == deleted[1] {
				continue
			}
			_, route := replayTestRoute(i, small)
			want = append(want, route.NLRIHex)
		}
		require.Equal(t, want, relayed, "round %d: every route once, in ascending sequence across both sources", round)
		require.Greater(t, pages, 10, "the fixture must cross many page boundaries, or it proves nothing")
	}
}

// benchmarkReplayStore builds a store of routes routes spread over
// sourceCount sources with interleaved sequences, each with a typical 64-byte
// attribute block.
func benchmarkReplayStore(routes, sourceCount int) *AdjRIBInManager {
	r := &AdjRIBInManager{ribIn: make(map[receivedPeer]*seqmap.Map[compactRouteKey, *RawRoute])}
	sources := make([]*seqmap.Map[compactRouteKey, *RawRoute], sourceCount)
	for s := range sources {
		sources[s] = seqmap.New[compactRouteKey, *RawRoute]()
		r.ribIn[receivedPeer{address: netip.AddrFrom4([4]byte{10, 1, byte(s / 256), byte(s % 256)})}] = sources[s]
	}
	attrHex := strings.Repeat("ab", 64)
	for i := range routes {
		key, route := replayTestRoute(i, attrHex)
		sources[i%len(sources)].Put(key, uint64(i+1), route)
	}
	return r
}

// BenchmarkBuildReplayRoutes measures the operator replay's walk. Its
// allocations MUST NOT grow with the route count beyond the result slice's
// doublings: one allocation per route is the regression it guards.
func BenchmarkBuildReplayRoutes(b *testing.B) {
	r := benchmarkReplayStore(10000, 4)
	target := netip.MustParseAddr("127.0.0.2")
	b.ReportAllocs()
	for b.Loop() {
		routes, _ := r.buildReplayRoutes(target, 0, unboundedReplay())
		if len(routes) != 10000 {
			b.Fatalf("replayed %d routes, want 10000", len(routes))
		}
	}
}

// BenchmarkBuildReplayPage measures reading a whole table page by page, as the
// replay owner does. A page's work MUST stay bounded by the page, not by the
// table it is cut from.
func BenchmarkBuildReplayPage(b *testing.B) {
	r := benchmarkReplayStore(10000, 4)
	target := netip.MustParseAddr("127.0.0.2")
	const budget = 64 << 10
	b.ReportAllocs()
	for b.Loop() {
		var cursor uint64
		total := 0
		for {
			page := r.buildReplayPage(target, cursor, unboundedReplay(), budget)
			total += len(page.Routes)
			if !page.More {
				break
			}
			cursor = page.LastIndex
		}
		if total != 10000 {
			b.Fatalf("paged %d routes, want 10000", total)
		}
	}
}

// BenchmarkBuildReplayPageManySmallSources measures one page of a route
// server's table: 500 sources of 2,000 or 4,000 routes each, the shape of an
// IXP, read at the real page budget. No source alone fills a page, so a bound
// that ends a walk only once one source passes the budget walks and sorts the
// whole table for every page. One page's work MUST stay bounded by the page:
// doubling the routes above the page boundary MUST NOT double its cost.
func BenchmarkBuildReplayPageManySmallSources(b *testing.B) {
	const sourceCount = 500
	for _, perSource := range []int{2000, 4000} {
		b.Run(strconv.Itoa(perSource), func(b *testing.B) {
			r := benchmarkReplayStore(sourceCount*perSource, sourceCount)
			target := netip.MustParseAddr("127.0.0.2")
			b.ReportAllocs()
			for b.Loop() {
				page := r.buildReplayPage(target, 0, unboundedReplay(), ribevents.ReplayPageBudget)
				if !page.More {
					b.Fatal("the fixture must exceed one page, or it measures nothing")
				}
				if len(page.Routes) == 0 {
					b.Fatal("a page of a non-empty table must carry a route")
				}
			}
		})
	}
}

func mpReachIPv6Update(nlriBytes ...[]byte) []byte {
	var nlriPayload []byte
	for _, p := range nlriBytes {
		nlriPayload = append(nlriPayload, p...)
	}
	mpValLen := 2 + 1 + 1 + 16 + 1 + len(nlriPayload)
	totalAttrLen := 4 + 3 + 3 + mpValLen
	body := make([]byte, 0, 4+totalAttrLen)
	body = append(body,
		0x00, 0x00, // Withdrawn Routes Length = 0
		byte(totalAttrLen>>8), byte(totalAttrLen),
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x00, // AS_PATH = empty
		0x80, 0x0e, byte(mpValLen), // MP_REACH_NLRI
		0x00, 0x02, // AFI = IPv6
		0x01, // SAFI = unicast
		0x10, // Next-Hop length = 16
		0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x01,
		0x00, // Reserved
	)
	return append(body, nlriPayload...)
}

func adjTransportReceivedIPv6(t *testing.T, peer string, owner, connID, id uint64, nlriHex string, prefixes []string) string {
	t.Helper()
	prefJSON, err := json.Marshal(prefixes)
	require.NoError(t, err)
	return fmt.Sprintf(`{"type":"bgp","bgp":{"message":{"type":"update","id":%d,"direction":"received"},`+
		`"peer":{"address":%q,"remote":{"address":%q,"as":65001}},"connection-id":%q,"peer-owner":%d,"source-policy-epoch":5,`+
		`"raw":{"attributes":"40010100","nlri":{"ipv6/unicast":%q}},`+
		`"update":{"attr":{"origin":"igp"},"ipv6/unicast":[{"next-hop":"2001:db8::1","action":"add","nlri":%s}]}}}`,
		id, peer, peer, strconv.FormatUint(connID, 10), owner, nlriHex, string(prefJSON))
}

func ipv6TestRoute(index byte, attrHex string, msgID uint64) (compactRouteKey, *RawRoute) {
	prefix := fmt.Sprintf("2001:db8:%x::/48", index)
	nlriHex := fmt.Sprintf("3020010db800%02x", index)
	return routeKeyFromStrings(family.IPv6Unicast, prefix, 0), &RawRoute{
		Family:  family.IPv6Unicast,
		AttrHex: attrHex,
		NHopHex: "20010db8000000000000000000000001",
		NLRIHex: nlriHex,
		MsgID:   msgID,
	}
}

// TestAdjRIBInReplayRoutesFamilySelector covers the additive trailing
// "family <afi/safi>" selector on request bgp adj-rib-in replay routes and the
// ribevents.RelayReplayFamily walk across both DirectBridge and forked JSON
// transports.
//
// VALIDATES: all three legacy forms (2-arg sequence, 3-arg sequence+cut, 4-arg
// source-progress) remain unchanged; family filtering runs before page
// budgeting; multi-page tuple walks order strictly by (MsgID, store sequence)
// across interleaved sources, reversed sequence-vs-MsgID order, equal MsgIDs
// split across a page boundary, decreasing store sequences on resume, and an
// oversized single row; unknown families, malformed family/source-progress
// combinations, and eligible routes with MsgID == 0 fail closed naming the
// source; both DirectBridge structured ingest and forked MuxConn JSON ingest
// preserve real MsgIDs, acknowledge application before read, satisfy
// ReadReplaySourceProgress, and relay exact family-scoped pages.
// PREVENTS: legacy callers breaking, unrelated families leaking or consuming
// page budget, sequence-based early stops skipping higher-MsgID/lower-sequence
// routes, or routes with missing receive IDs silently corrupting causal order.
func TestAdjRIBInReplayRoutesFamilySelector(t *testing.T) {
	t.Run("legacy_forms_preserved", func(t *testing.T) {
		r := newTestManager(t)
		srcAddr := netip.MustParseAddr("10.0.0.1")
		src := receivedPeer{address: srcAddr, owner: 11}
		m := seqmap.New[compactRouteKey, *RawRoute]()
		k4, rt4 := replayTestRoute(1, "40010100")
		rt4.MsgID = 10
		k6, rt6 := ipv6TestRoute(1, "40010100", 20)
		m.Put(k4, 1, rt4)
		m.Put(k6, 2, rt6)
		r.ribIn[src] = m
		r.sourceLive = map[uint64]sourceLive{
			11: {address: srcAddr, connectionID: 41, processedMsgID: 20},
		}

		// Form 1: 2-arg legacy sequence page returns all families with LastIndex.
		status, data, err := r.handleCommand(ribevents.ReplayRoutesCommand, []string{"127.0.0.2", "0"}, "")
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		page, ok := data.(ribevents.ReplayPage)
		require.True(t, ok)
		assert.Len(t, page.Routes, 2)
		assert.Equal(t, uint64(2), page.LastIndex)
		assert.Empty(t, page.Family)
		assert.Empty(t, page.LastCursor)

		// Form 2: 3-arg legacy sequence page with max-msg-id cut.
		status, data, err = r.handleCommand(ribevents.ReplayRoutesCommand, []string{"127.0.0.2", "0", "15"}, "")
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		page, ok = data.(ribevents.ReplayPage)
		require.True(t, ok)
		require.Len(t, page.Routes, 1)
		assert.Equal(t, rt4.NLRIHex, hex.EncodeToString(page.Routes[0].NLRI))
		assert.Equal(t, uint64(1), page.LastIndex)
		assert.Empty(t, page.Family)
		assert.Empty(t, page.LastCursor)

		// Form 3: 4-arg source-progress projection remains independent.
		payload, err := json.Marshal([]ribevents.ReplaySource{{
			Address: srcAddr, PeerOwner: 11, ConnectionID: 41, MessageID: 20,
		}})
		require.NoError(t, err)
		status, data, err = r.handleCommand(ribevents.ReplayRoutesCommand, []string{"127.0.0.2", "0", ribevents.ReplaySourceProgressArgument, string(payload)}, "")
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		progress, ok := data.(ribevents.ReplaySourceProgress)
		require.True(t, ok)
		require.NotNil(t, progress.Covered)
		assert.True(t, *progress.Covered)
	})

	t.Run("bounded_multipage_tuple_order_filtering_and_oversized", func(t *testing.T) {
		const budget = 2200
		smallAttr := strings.Repeat("ab", 200)     // ~790 bytes with fixed overhead -> fits 2 per page
		hugeIPv4Attr := strings.Repeat("cd", 5000) // ~10 KB -> would blow budget if not filtered before budgeting
		oversizedAttr := strings.Repeat("ef", budget)

		target := netip.MustParseAddr("127.0.0.2")
		for round := range 16 {
			r := newTestManager(t)
			srcA := seqmap.New[compactRouteKey, *RawRoute]()
			srcB := seqmap.New[compactRouteKey, *RawRoute]()
			selfSrc := seqmap.New[compactRouteKey, *RawRoute]()
			r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.1")}] = srcA
			r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.3")}] = srcB
			r.ribIn[receivedPeer{address: target}] = selfSrc

			// Target's own route (even with MsgID 0) must be excluded.
			kSelf, rtSelf := ipv6TestRoute(99, smallAttr, 0)
			selfSrc.Put(kSelf, 1, rtSelf)

			// Ineligible and import-filtered IPv6 routes (even with MsgID 0) must be skipped without failing.
			kInelig, rtInelig := ipv6TestRoute(98, smallAttr, 0)
			rtInelig.Ineligible = true
			srcA.Put(kInelig, 90, rtInelig)
			kFilt, rtFilt := ipv6TestRoute(97, smallAttr, 0)
			rtFilt.ImportFiltered = true
			srcB.Put(kFilt, 91, rtFilt)

			// Interleaved huge IPv4 routes (even with MsgID 0) must be filtered BEFORE budgeting and never fail IPv6 walk.
			for i := range 6 {
				k4, rt4 := replayTestRoute(i, hugeIPv4Attr)
				srcA.Put(k4, uint64(100+i), rt4)
			}

			// Six eligible IPv6 routes with reversed seq-vs-MsgID, equal MsgIDs split across
			// a page boundary, decreasing seq on resume, and one oversized row:
			// Expected order by (MsgID, seq):
			//   1: (10, 50) idx 1 on srcA
			//   2: (10, 60) idx 2 on srcB  <- equal MsgID=10
			//   3: (10, 70) idx 3 on srcA  <- equal MsgID=10 split onto page 2!
			//   4: (20,  5) idx 4 on srcB  <- seq DECREASES from 70 to 5 while MsgID rises 10 -> 20!
			//   5: (25,  4) idx 5 on srcA  <- oversized (> budget), must still advance alone!
			//   6: (30,  2) idx 6 on srcB  <- seq DECREASES again after oversized row!
			type entry struct {
				src    *seqmap.Map[compactRouteKey, *RawRoute]
				idx    byte
				attr   string
				msgID  uint64
				seq    uint64
				nlri   string
				cursor string
			}
			specs := []entry{
				{src: srcA, idx: 1, attr: smallAttr, msgID: 10, seq: 50, cursor: "10:50"},
				{src: srcB, idx: 2, attr: smallAttr, msgID: 10, seq: 60, cursor: "10:60"},
				{src: srcA, idx: 3, attr: smallAttr, msgID: 10, seq: 70, cursor: "10:70"},
				{src: srcB, idx: 4, attr: smallAttr, msgID: 20, seq: 5, cursor: "20:5"},
				{src: srcA, idx: 5, attr: oversizedAttr, msgID: 25, seq: 4, cursor: "25:4"},
				{src: srcB, idx: 6, attr: smallAttr, msgID: 30, seq: 2, cursor: "30:2"},
			}
			wantNLRIs := make([]string, len(specs))
			for i := range specs {
				k, rt := ipv6TestRoute(specs[i].idx, specs[i].attr, specs[i].msgID)
				specs[i].src.Put(k, specs[i].seq, rt)
				specs[i].nlri = rt.NLRIHex
				wantNLRIs[i] = rt.NLRIHex
			}

			var relayed []string
			var cursors []ribevents.ReplayTupleCursor
			var cursor ribevents.ReplayTupleCursor
			pages := 0
			sawSeqDecrease := false
			sawOversizedSolo := false
			for {
				page, err := r.buildFamilyReplayPage(target, cursor, unboundedReplay(), family.IPv6Unicast, budget)
				require.NoError(t, err, "round %d", round)
				pages++
				require.Less(t, pages, 20, "round %d: walk must terminate", round)
				assert.Equal(t, family.IPv6Unicast.String(), page.Family)
				assert.Zero(t, page.LastIndex, "family pages must leave legacy LastIndex zero")
				require.NotEmpty(t, page.Routes, "round %d page %d", round, pages)

				nextCursor, err := ribevents.ParseReplayResumeCursor(page.LastCursor)
				require.NoError(t, err)
				assert.Greater(t, nextCursor.Compare(cursor), 0, "tuple cursor must strictly advance")
				if !cursor.IsZero() && nextCursor.Sequence < cursor.Sequence {
					sawSeqDecrease = true
				}
				octets := 0
				for i := range page.Routes {
					assert.Equal(t, family.IPv6Unicast.String(), page.Routes[i].Family)
					octets += relayRouteJSONMax(&page.Routes[i])
					relayed = append(relayed, hex.EncodeToString(page.Routes[i].NLRI))
				}
				if len(page.Routes) == 1 && octets > budget {
					sawOversizedSolo = true
				}
				if len(page.Routes) > 1 {
					assert.LessOrEqual(t, octets, budget, "multi-route page must stay inside budget")
				}
				cursors = append(cursors, nextCursor)
				cursor = nextCursor
				if !page.More {
					break
				}
			}

			require.Equal(t, wantNLRIs, relayed, "round %d: exact ascending (MsgID, seq) order with zero skips or duplicates", round)
			require.GreaterOrEqual(t, pages, 4, "round %d: must span multiple pages (splitting equal MsgID=10 and oversized row)", round)
			assert.True(t, sawSeqDecrease, "round %d: resume cursor must traverse decreasing store sequence as MsgID increases", round)
			assert.True(t, sawOversizedSolo, "round %d: oversized single route must advance in its own page", round)
			assert.Equal(t, ribevents.ReplayTupleCursor{MsgID: 30, Sequence: 2}, cursors[len(cursors)-1])

			// Bounded cut (max-msg-id=20) stops at (20, 5) and excludes MsgID 25 and 30.
			cutPage, err := r.buildFamilyReplayPage(target, ribevents.ReplayTupleCursor{}, replayUpTo(20), family.IPv6Unicast, ribevents.ReplayPageBudget)
			require.NoError(t, err)
			assert.False(t, cutPage.More)
			assert.Equal(t, family.IPv6Unicast.String(), cutPage.Family)
			assert.Equal(t, "20:5", cutPage.LastCursor)
			require.Len(t, cutPage.Routes, 4)

			// Empty family still echoes the requested family.
			emptyPage, err := r.buildFamilyReplayPage(target, ribevents.ReplayTupleCursor{}, unboundedReplay(), family.IPv6Multicast, ribevents.ReplayPageBudget)
			require.NoError(t, err)
			assert.Empty(t, emptyPage.Routes)
			assert.False(t, emptyPage.More)
			assert.Equal(t, family.IPv6Multicast.String(), emptyPage.Family)
			assert.Empty(t, emptyPage.LastCursor)
			assert.Zero(t, emptyPage.LastIndex)
		}
	})

	t.Run("error_paths_and_missing_receive_id", func(t *testing.T) {
		r := newTestManager(t)
		badCases := []struct {
			name string
			args []string
		}{
			{name: "unknown family without cut", args: []string{"127.0.0.2", "0", "family", "bogus/family"}},
			{name: "unknown family with cut", args: []string{"127.0.0.2", "0", "10", "family", "bogus/family"}},
			{name: "missing family value without cut", args: []string{"127.0.0.2", "0", "family"}},
			{name: "missing family value with cut", args: []string{"127.0.0.2", "0", "10", "family"}},
			{name: "trailing arg after family without cut", args: []string{"127.0.0.2", "0", "family", "ipv6/unicast", "extra"}},
			{name: "trailing arg after family with cut", args: []string{"127.0.0.2", "0", "10", "family", "ipv6/unicast", "extra"}},
			{name: "wrong keyword at position 2", args: []string{"127.0.0.2", "0", "bogus", "ipv6/unicast"}},
			{name: "wrong keyword at position 3", args: []string{"127.0.0.2", "0", "10", "bogus", "ipv6/unicast"}},
			{name: "source-progress combined with family", args: []string{"127.0.0.2", "0", "source-progress", "[]", "family", "ipv6/unicast"}},
			{name: "truncated source-progress", args: []string{"127.0.0.2", "0", "source-progress"}},
			{name: "bare nonzero integer cursor in family mode", args: []string{"127.0.0.2", "5", "family", "ipv6/unicast"}},
			{name: "zero msg-id tuple cursor", args: []string{"127.0.0.2", "0:5", "family", "ipv6/unicast"}},
			{name: "zero sequence tuple cursor", args: []string{"127.0.0.2", "5:0", "family", "ipv6/unicast"}},
			{name: "tuple cursor in legacy sequence mode", args: []string{"127.0.0.2", "1:2"}},
			{name: "invalid cut in family mode", args: []string{"127.0.0.2", "0", "badcut", "family", "ipv6/unicast"}},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				status, _, err := r.handleCommand(ribevents.ReplayRoutesCommand, tc.args, "")
				require.Error(t, err, "args %v must be rejected", tc.args)
				assert.Equal(t, statusError, status)
			})
		}

		// Eligible route missing MsgID fails the requested family's walk and names the source peer,
		// while another family whose eligible routes all have MsgIDs succeeds cleanly.
		srcGood := seqmap.New[compactRouteKey, *RawRoute]()
		k4, rt4 := replayTestRoute(1, "40010100")
		rt4.MsgID = 11
		srcGood.Put(k4, 1, rt4)
		r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.1")}] = srcGood

		srcMissing := seqmap.New[compactRouteKey, *RawRoute]()
		k6, rt6 := ipv6TestRoute(1, "40010100", 0) // MsgID == 0
		srcMissing.Put(k6, 2, rt6)
		r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.9")}] = srcMissing

		status, _, err := r.handleCommand(ribevents.ReplayRoutesCommand, []string{"127.0.0.2", "0", "family", "ipv6/unicast"}, "")
		require.Error(t, err)
		assert.Equal(t, statusError, status)
		assert.Contains(t, err.Error(), "10.0.0.9", "error must identify the source peer missing a receive ID")

		status, data, err := r.handleCommand(ribevents.ReplayRoutesCommand, []string{"127.0.0.2", "0", "family", "ipv4/unicast"}, "")
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)
		page, ok := data.(ribevents.ReplayPage)
		require.True(t, ok)
		require.Len(t, page.Routes, 1)
		assert.Equal(t, "ipv4/unicast", page.Family)
		assert.Equal(t, "11:1", page.LastCursor)
	})

	t.Run("both_transports_structured_and_json", func(t *testing.T) {
		for _, transport := range pluginengine.Transports() {
			t.Run(transport.String(), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
				defer cancel()
				engine := pluginengine.Start(t, transport, runAdjRIBInPlugin)

				// Deliver two sources with reversed arrival-vs-MsgID order and equal MsgIDs:
				//   - Source 1 (10.0.0.1, owner 1, conn 41):
				//       IPv4 MsgID=100 (10.1.0.0/24)
				//       IPv6 MsgID=105 (two prefixes in one UPDATE: 2001:db8:1::/48, 2001:db8:2::/48)
				//   - Source 2 (10.0.0.2, owner 2, conn 41):
				//       IPv6 MsgID=102 (2001:db8:3::/48) -- arrives AFTER MsgID=105, so higher seq, lower MsgID!
				//       IPv4 MsgID=108 (10.2.0.0/24)
				if transport == pluginengine.TransportBridge {
					ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
					require.NoError(t, err)

					deliverState := func(peer string, owner uint64) {
						require.NoError(t, engine.DeliverStructured([]any{&rpc.StructuredEvent{
							EventType: rpc.EventKindState, PeerAddress: peer,
							State: rpc.SessionStateUp, PeerOwner: owner, ConnectionID: 41,
						}}))
					}
					deliverUpdate := func(peer string, owner, id uint64, body []byte) {
						u := wireu.NewWireUpdate(body, ctxID)
						attrs, err := u.Attrs()
						require.NoError(t, err)
						require.NoError(t, engine.DeliverStructured([]any{&rpc.StructuredEvent{
							EventType: rpc.EventKindUpdate, PeerAddress: peer,
							PeerOwner: owner, ConnectionID: 41, SourcePolicyEpoch: 5,
							RawMessage: &bgptypes.RawMessage{
								Type: msgtype.TypeUPDATE, MessageID: id,
								WireUpdate: u, AttrsWire: attrs,
								SourceOwner: owner, SourcePolicyEpoch: 5,
							},
						}}))
					}

					deliverState(adjTransportSource, 1)
					deliverState(adjTransportOther, 2)
					deliverState(adjTransportTarget, 3)

					deliverUpdate(adjTransportSource, 1, 100, rfc4271Announce(1, 24, 10, 1, 0))
					deliverUpdate(adjTransportSource, 1, 105, mpReachIPv6Update(
						[]byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01},
						[]byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x02},
					))
					deliverUpdate(adjTransportOther, 2, 102, mpReachIPv6Update(
						[]byte{48, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x03},
					))
					deliverUpdate(adjTransportOther, 2, 108, rfc4271Announce(2, 24, 10, 2, 0))
				} else {
					for _, event := range []string{
						adjTransportStateUp(adjTransportSource, 1),
						adjTransportStateUp(adjTransportOther, 2),
						adjTransportStateUp(adjTransportTarget, 3),
						adjTransportReceived(adjTransportSource, 1, 100, "10.1.0.0/24", "180a0100"),
						adjTransportReceivedIPv6(t, adjTransportSource, 1, 41, 105, "3020010db800013020010db80002", []string{"2001:db8:1::/48", "2001:db8:2::/48"}),
						adjTransportReceivedIPv6(t, adjTransportOther, 2, 41, 102, "3020010db80003", []string{"2001:db8:3::/48"}),
						adjTransportReceived(adjTransportOther, 2, 108, "10.2.0.0/24", "180a0200"),
					} {
						require.NoError(t, engine.Deliver(ctx, event))
					}
				}

				dispatch := func(callCtx context.Context, command string, args ...string) (string, json.RawMessage, error) {
					doc, err := engine.Execute(callCtx, command, args)
					if err != nil {
						return statusError, nil, err
					}
					return statusDone, doc, nil
				}

				// Both transports acknowledge application before read and satisfy ReadReplaySourceProgress.
				covered, err := ribevents.ReadReplaySourceProgress(ctx, dispatch, adjTransportTarget, []ribevents.ReplaySource{
					{Address: netip.MustParseAddr(adjTransportSource), PeerOwner: 1, ConnectionID: 41, MessageID: 105},
					{Address: netip.MustParseAddr(adjTransportOther), PeerOwner: 2, ConnectionID: 41, MessageID: 108},
				})
				require.NoError(t, err)
				require.True(t, covered, "source progress must cover both live sources on %s", transport)

				// Family-scoped replay of ipv6/unicast must order MsgID 102 (higher seq) before MsgID 105 (both NLRIs).
				var relayedV6 []rpc.StoredRoute
				relayV6 := func(_ context.Context, dest string, routes []rpc.StoredRoute) error {
					assert.Equal(t, adjTransportTarget, dest)
					relayedV6 = append(relayedV6, routes...)
					return nil
				}
				progV6, err := ribevents.RelayReplayFamily(ctx, dispatch, relayV6, adjTransportTarget, family.IPv6Unicast, "")
				require.NoError(t, err)
				require.Equal(t, 3, progV6.Replayed)
				require.Len(t, relayedV6, 3)
				assert.Equal(t, uint64(102), relayedV6[0].MsgID)
				assert.Equal(t, []byte{0x30, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x03}, relayedV6[0].NLRI)
				assert.Equal(t, uint64(105), relayedV6[1].MsgID)
				assert.Equal(t, []byte{0x30, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01}, relayedV6[1].NLRI)
				assert.Equal(t, uint64(105), relayedV6[2].MsgID)
				assert.Equal(t, []byte{0x30, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x02}, relayedV6[2].NLRI)
				for i := range relayedV6 {
					assert.Equal(t, "ipv6/unicast", relayedV6[i].Family)
				}
				if transport == pluginengine.TransportWire {
					assert.Nil(t, progV6.IngestedMsgID, "forked store omits aggregate ingest watermark")
				} else {
					require.NotNil(t, progV6.IngestedMsgID)
					assert.Equal(t, uint64(108), *progV6.IngestedMsgID)
				}

				// Family-scoped replay of ipv4/unicast returns only the 2 IPv4 routes in MsgID order (100, 108).
				var relayedV4 []rpc.StoredRoute
				relayV4 := func(_ context.Context, _ string, routes []rpc.StoredRoute) error {
					relayedV4 = append(relayedV4, routes...)
					return nil
				}
				progV4, err := ribevents.RelayReplayFamily(ctx, dispatch, relayV4, adjTransportTarget, family.IPv4Unicast, "")
				require.NoError(t, err)
				require.Equal(t, 2, progV4.Replayed)
				require.Len(t, relayedV4, 2)
				assert.Equal(t, uint64(100), relayedV4[0].MsgID)
				assert.Equal(t, []byte{0x18, 0x0a, 0x01, 0x00}, relayedV4[0].NLRI)
				assert.Equal(t, uint64(108), relayedV4[1].MsgID)
				assert.Equal(t, []byte{0x18, 0x0a, 0x02, 0x00}, relayedV4[1].NLRI)
			})
		}
	})
}

func matchAdjReplayRoutesDecl(decl command.CommandFailure, err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	// Operator errors (r.terminal paths) check rendered Problem, Why, and Fix.
	if rendered, parseErr := opererr.FromRendered(text); parseErr == nil {
		return rendered.Problem() == decl.Message &&
			strings.HasPrefix(rendered.Why(), decl.Why+": ") &&
			rendered.Fix() == decl.Fix
	}
	if text == decl.Message {
		return true
	}
	switch decl.Message {
	case "request bgp adj-rib-in replay routes: invalid target peer address <target> (expected an IP address)":
		return strings.HasPrefix(text, "request bgp adj-rib-in replay routes: invalid target peer address ") &&
			strings.HasSuffix(text, " (expected an IP address)")
	case "request bgp adj-rib-in replay routes: invalid from-index <from-index> (expected a non-negative integer)":
		return strings.HasPrefix(text, "request bgp adj-rib-in replay routes: invalid from-index ") &&
			strings.HasSuffix(text, " (expected a non-negative integer)")
	case "request bgp adj-rib-in replay routes: invalid max-msg-id <max-msg-id> (expected a non-negative integer)":
		return strings.HasPrefix(text, "request bgp adj-rib-in replay routes: invalid max-msg-id ") &&
			strings.HasSuffix(text, " (expected a non-negative integer)")
	case "request bgp adj-rib-in replay routes: invalid family replay cursor <cursor> (expected 0 or <msg-id>:<store-sequence>)":
		return strings.HasPrefix(text, "request bgp adj-rib-in replay routes: invalid family replay cursor ")
	case "request bgp adj-rib-in replay routes: unknown family <afi/safi>":
		return strings.HasPrefix(text, "request bgp adj-rib-in replay routes: unknown family ")
	case "request bgp adj-rib-in replay routes: eligible <afi/safi> route from source <source> has no receive message ID":
		return strings.HasPrefix(text, "request bgp adj-rib-in replay routes: eligible ") &&
			strings.Contains(text, " route from source ") &&
			strings.HasSuffix(text, " has no receive message ID")
	case "decode adj-rib-in replay sources: invalid JSON payload":
		return strings.HasPrefix(text, "decode adj-rib-in replay sources: ")
	default:
		return false
	}
}

// TestAdjRIBInReplayRoutesFailureDeclarations proves AC-12 in both directions
// for request bgp adj-rib-in replay routes.
//
// VALIDATES: AC-12 — (a) every declared failure in the command registry is
// produced by driving replayRoutesCommand and matches its declared operator
// text and fix; (b) every error return of replayRoutesCommand,
// replaySequencePage, replayFamilyPage, buildFamilyReplayPage, and
// replaySourceProgressCommand matches at least one declared failure.
// PREVENTS: undeclared handler refusals, stale failure declarations, or
// terminal/source-progress refusals drifting from Stage 1 declarations.
func TestAdjRIBInReplayRoutesFailureDeclarations(t *testing.T) {
	// 1. Validate Stage 1 declarations and confirm registry parity.
	pluginDecls, err := command.PluginFailuresFromDecls(commandDecls())
	require.NoError(t, err)
	const testOwner = "bgp-adj-rib-in-ac12-test"
	require.NoError(t, command.RegisterPluginFailures(testOwner, pluginDecls))
	t.Cleanup(func() { command.UnregisterPluginFailures(testOwner) })

	decls := command.DeclaredForCommand(ribevents.ReplayRoutesCommand).Failures
	require.NotEmpty(t, decls)
	require.Equal(t, decls, command.FailuresForCommand(ribevents.ReplayRoutesCommand))
	for i, d := range decls {
		assert.NotEmpty(t, d.Message, "failure %d message", i)
		assert.NotEmpty(t, d.Fix, "failure %d fix", i)
	}

	mustJSON := func(v any) string {
		raw, marshalErr := json.Marshal(v)
		require.NoError(t, marshalErr)
		return string(raw)
	}

	validSource := ribevents.ReplaySource{
		Address:      netip.MustParseAddr("10.0.0.1"),
		PeerOwner:    11,
		ConnectionID: 41,
		MessageID:    20,
	}
	oversizedBatch := make([]ribevents.ReplaySource, ribevents.ReplaySourceBatchMax+1)
	for i := range oversizedBatch {
		oversizedBatch[i] = validSource
	}

	type failureCase struct {
		name  string
		setup func(r *AdjRIBInManager)
		args  []string
		check func(t *testing.T, err error)
	}
	cases := []failureCase{
		// Argument count and malformed combinations.
		{name: "no_args", args: nil},
		{name: "one_arg", args: []string{"127.0.0.2"}},
		{name: "four_args_wrong_keyword", args: []string{"127.0.0.2", "0", "bogus", "ipv6/unicast"}},
		{name: "five_args_wrong_keyword", args: []string{"127.0.0.2", "0", "10", "bogus", "ipv6/unicast"}},
		{name: "six_args_trailing", args: []string{"127.0.0.2", "0", "10", "family", "ipv6/unicast", "extra"}},
		// Target peer parsing.
		{name: "invalid_target_peer", args: []string{"not-an-ip", "0"}},
		// Source-progress arity and family collision.
		{name: "source_progress_truncated", args: []string{"127.0.0.2", "0", "source-progress"}},
		{name: "source_progress_combined_with_family", args: []string{"127.0.0.2", "0", "source-progress", "[]", "family", "ipv6/unicast"}},
		// from-index parsing (legacy sequence and source-progress).
		{name: "invalid_from_index_sequence", args: []string{"127.0.0.2", "badindex"}},
		{name: "tuple_cursor_in_sequence_mode", args: []string{"127.0.0.2", "1:2"}},
		{name: "invalid_from_index_source_progress", args: []string{"127.0.0.2", "badindex", "source-progress", "[]"}},
		// Missing family value.
		{name: "missing_family_without_cut", args: []string{"127.0.0.2", "0", "family"}},
		{name: "missing_family_with_cut", args: []string{"127.0.0.2", "0", "10", "family"}},
		// max-msg-id parsing (sequence and family).
		{name: "invalid_max_msg_id_sequence", args: []string{"127.0.0.2", "0", "badcut"}},
		{name: "invalid_max_msg_id_family", args: []string{"127.0.0.2", "0", "badcut", "family", "ipv6/unicast"}},
		// Family tuple cursor parsing.
		{name: "family_cursor_bare_nonzero", args: []string{"127.0.0.2", "5", "family", "ipv6/unicast"}},
		{name: "family_cursor_bad_msgid", args: []string{"127.0.0.2", "bad:5", "family", "ipv6/unicast"}},
		{name: "family_cursor_zero_msgid", args: []string{"127.0.0.2", "0:5", "family", "ipv6/unicast"}},
		{name: "family_cursor_bad_seq", args: []string{"127.0.0.2", "5:bad", "family", "ipv6/unicast"}},
		{name: "family_cursor_zero_seq", args: []string{"127.0.0.2", "5:0", "family", "ipv6/unicast"}},
		// Unknown family.
		{name: "unknown_family", args: []string{"127.0.0.2", "0", "family", "bogus/family"}},
		// Scoped family walk encountering eligible route with MsgID == 0.
		{
			name: "scoped_walk_missing_receive_id",
			setup: func(r *AdjRIBInManager) {
				src := seqmap.New[compactRouteKey, *RawRoute]()
				k6, rt6 := ipv6TestRoute(1, "40010100", 0)
				src.Put(k6, 2, rt6)
				r.ribIn[receivedPeer{address: netip.MustParseAddr("10.0.0.9")}] = src
			},
			args: []string{"127.0.0.2", "0", "family", "ipv6/unicast"},
			check: func(t *testing.T, err error) {
				assert.Contains(t, err.Error(), "10.0.0.9")
			},
		},
		// Source-progress refusals.
		{name: "source_progress_nonzero_cursor", args: []string{"127.0.0.2", "1", "source-progress", "[]"}},
		{name: "source_progress_invalid_json", args: []string{"127.0.0.2", "0", "source-progress", "{bad-json"}},
		{name: "source_progress_batch_over_limit", args: []string{"127.0.0.2", "0", "source-progress", mustJSON(oversizedBatch)}},
		{
			name: "source_progress_missing_address",
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{{PeerOwner: 11, ConnectionID: 41, MessageID: 20}})},
		},
		{
			name: "source_progress_missing_owner",
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{{Address: validSource.Address, ConnectionID: 41, MessageID: 20}})},
		},
		{
			name: "source_progress_missing_connection",
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{{Address: validSource.Address, PeerOwner: 11, MessageID: 20}})},
		},
		{
			name: "source_progress_missing_message_id",
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{{Address: validSource.Address, PeerOwner: 11, ConnectionID: 41}})},
		},
		{
			name: "source_progress_store_removed",
			setup: func(r *AdjRIBInManager) {
				r.terminal = errReceiveStoreRemoved
			},
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{validSource})},
			check: func(t *testing.T, err error) {
				require.ErrorIs(t, err, errReceiveStoreRemoved)
			},
		},
		{
			name: "source_progress_store_stopped",
			setup: func(r *AdjRIBInManager) {
				r.terminal = errReceiveStoreStopped
			},
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{validSource})},
			check: func(t *testing.T, err error) {
				require.ErrorIs(t, err, errReceiveStoreStopped)
			},
		},
		{
			name: "source_progress_store_terminal_fault",
			setup: func(r *AdjRIBInManager) {
				r.terminal = errors.New("validation owner publication failed")
			},
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{validSource})},
			check: func(t *testing.T, err error) {
				assert.Contains(t, err.Error(), "validation owner publication failed")
			},
		},
		{
			name: "source_progress_different_original_address",
			setup: func(r *AdjRIBInManager) {
				r.sourceLive = map[uint64]sourceLive{
					11: {address: netip.MustParseAddr("10.0.0.99"), connectionID: 41, processedMsgID: 20},
				}
			},
			args: []string{"127.0.0.2", "0", "source-progress", mustJSON([]ribevents.ReplaySource{validSource})},
		},
	}

	matched := make([]bool, len(decls))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestManager(t)
			if tc.setup != nil {
				tc.setup(r)
			}
			status, _, cmdErr := r.handleCommand(ribevents.ReplayRoutesCommand, tc.args, "")
			require.Error(t, cmdErr, "args %v must fail", tc.args)
			assert.Equal(t, statusError, status)
			if tc.check != nil {
				tc.check(t, cmdErr)
			}
			foundAny := false
			for i, decl := range decls {
				if matchAdjReplayRoutesDecl(decl, cmdErr) {
					matched[i] = true
					foundAny = true
				}
			}
			assert.True(t, foundAny, "reverse check failed: refusal %q matched no declared failure", cmdErr.Error())
		})
	}
	for i, decl := range decls {
		assert.True(t, matched[i], "forward check failed: declared failure %d (%q) was never produced", i, decl.Message)
	}
}
