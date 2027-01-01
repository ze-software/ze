// Design: docs/architecture/pool-architecture.md -- Design decisions: one table for each path attribute, and a delayed free
// Design: docs/architecture/plugin/rib-storage-design.md -- received routes, and what reads them
// Related: rib_structured.go -- handleReceivedStructured, the way in
// Related: rib_refused_routes.go -- a route that a full table refuses
// Related: attribute_tables_fixture_test.go -- helpers

package rib

import (
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// shownRoute is what these tests read of one row of `show rib bgp`.
type shownRoute struct {
	Prefix     netip.Prefix `json:"prefix"`
	Attributes struct {
		Peer   string `json:"peer"`
		ASPath struct {
			Value []uint32 `json:"value"`
		} `json:"as-path"`
		Community struct {
			Value []string `json:"value"`
		} `json:"community"`
	} `json:"attributes"`
}

// shownRoutes runs `show rib bgp` with the pipe operators given.
func shownRoutes(r *RIBManager, pipe ...sdk.PipeOperation) ([]shownRoute, error) {
	_, payload, err := r.handleCommand(cmdShowRIB, "*", nil, pipe...)
	if err != nil {
		return nil, err
	}
	document, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var answer struct {
		Routes []shownRoute `json:"routes"`
	}
	err = json.Unmarshal(document, &answer)
	return answer.Routes, err
}

// TestRIBRouteThroughAttributeTables receives an UPDATE and reads what bgp-rib
// hands to the sending side for it.
//
// VALIDATES: wiring: an UPDATE goes through the tables, is elected, and leaves
// with the octets of each attribute as they arrived.
// PREVENTS: an attribute lost, changed or out of order between the two.
func TestRIBRouteThroughAttributeTables(t *testing.T) {
	r, peer := advertiseCaptureRIB(t)
	hop := peer.As4()
	attrs := concatBytes(
		[]byte{0x40, 1, 1, 0},
		[]byte{0x40, 2, 14, 2, 3, 0, 0, 0xFD, 0xE9, 0, 0, 0xFD, 0xEA, 0, 0, 0xFD, 0xEB},
		append([]byte{0x40, 3, 4}, hop[:]...),
		[]byte{0x80, 4, 4, 0, 0, 0, 0},
		[]byte{0x40, 6, 0},
		[]byte{0xC0, 7, 8, 0, 0, 0xFD, 0xE9, 192, 0, 2, 1},
		[]byte{0xC0, 8, 8, 0xFD, 0xE9, 0, 1, 0xFD, 0xE9, 0, 2},
		[]byte{0xC0, 16, 8, 0, 2, 0xFD, 0xE9, 0, 0, 0, 1},
		[]byte{0xC0, 32, 12, 0, 0, 0xFD, 0xE9, 0, 0, 0, 1, 0, 0, 0, 2},
		[]byte{0xC0, 99, 2, 0xAB, 0xCD},
	)
	nlri := ipv4Prefix(24, 198, 18, 71)
	body := buildTestIPv4UpdateBody(nil, attrs, nlri)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(body, encoding)
	update.SetSourceOwner(advertiseCaptureOwner)
	update.SetSourceReceipt(advertiseCaptureOwner)
	wire, err := update.Attrs()
	require.NoError(t, err)

	r.handleReceivedStructured(&rpc.StructuredEvent{
		EventType: rpc.EventKindUpdate, PeerOwner: advertiseCaptureOwner, ConnectionID: 41, PeerAddress: peer.String(),
		PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000, SourceReceipt: advertiseCaptureOwner,
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 71, SourceOwner: advertiseCaptureOwner, SourceReceipt: advertiseCaptureOwner,
			RawBytes: body, WireUpdate: update, AttrsWire: wire,
		},
	})

	selected, err := r.advertiseSnapshot()
	require.NoError(t, err)
	require.Len(t, selected, 1, "the received route must be selected for sending")
	require.Equal(t, nlri, selected[0].route.NLRI)
	require.Equal(t, attrs, selected[0].route.Attributes)
}

// TestStoredMPReachKeepsOnlyItsNextHop stores the attributes of two IPv6 UPDATEs
// that differ in their prefixes and in the form of the length of MP_REACH_NLRI.
//
// VALIDATES: A-8: both share one attribute list, and the readers of the next hop,
// of the MRT dump and of recovery answer the same for both.
// PREVENTS: IPv6 routes of which hardly two share their attributes, and a reader
// that needs the prefixes.
func TestStoredMPReachKeepsOnlyItsNextHop(t *testing.T) {
	hop := netip.MustParseAddr("2001:db8:77::1")
	reach := append([]byte{0, 2, 1, 16}, hop.AsSlice()...)
	reach = append(reach, 0) // Reserved
	first := append(append([]byte{0x80, 14, byte(len(reach) + 7)}, reach...), 48, 0x20, 1, 0x0D, 0xB8, 0, 1)
	first[2] = byte(len(first) - 3)
	second := append(append([]byte{0x90, 14, 0, 0}, reach...), 32, 0x20, 1, 0x0D, 0xB8, 40, 0x20, 1, 0x0D, 0xB8, 2)
	second[3] = byte(len(second) - 4)

	one, err := storage.ParseAttributes(concatBytes(testWireOriginIGP, first))
	require.NoError(t, err)
	defer one.Release()
	require.Equal(t, uint32(1), one.AttributeReferencesForTest())
	two, err := storage.ParseAttributes(concatBytes(testWireOriginIGP, second))
	require.NoError(t, err)
	defer two.Release()
	require.Equal(t, uint32(2), one.AttributeReferencesForTest(), "both routes must share one attribute list")

	want := concatBytes(testWireOriginIGP, []byte{0x80, 14, byte(len(reach))}, reach)
	for _, entry := range []*storage.RouteEntry{&one, &two} {
		require.Equal(t, hop, entryNextHopAddr(family.IPv6Unicast, *entry))
		recovered, err := entry.ToWireBytes()
		require.NoError(t, err)
		require.Equal(t, want, recovered)
		require.Equal(t, reconstructWireAttrs(one, nil), reconstructWireAttrs(*entry, nil))
	}
	require.Contains(t, string(reconstructWireAttrs(one, nil)), string(hop.AsSlice()))
}

// TestElectionAsksForNoDistanceUnderAMark elects routes, and frees a released
// value each time the election asks for the distance to a next hop. A forked
// bgp-rib asks the engine at that moment, and can wait for the answer.
//
// VALIDATES: AC-12: while the election waits for a distance the epoch moves, and
// released values are freed.
// PREVENTS: one mark over the whole election, so that an engine that does not
// answer keeps every free back.
func TestElectionAsksForNoDistanceUnderAMark(t *testing.T) {
	r := newTestRIBManager(t)
	hop := netip.MustParseAddr("10.0.0.1")
	loc := electionFixtureLocRIB(t, r, hop)
	var asked, kept atomic.Int64
	igpcost.Set(func(addr netip.Addr) igpcost.Distance {
		asked.Add(1)
		releaseLabelStacks(t, 1)
		kept.Add(int64(pool.DrainForTest()))
		return igpcost.Resolve(loc, addr)
	})
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	for owner := range uint64(2) {
		peer := netip.AddrFrom4([4]byte{192, 0, 2, byte(owner + 1)})
		feedReceived(r, owner+1, peer, encoding, buildTestIPv4UpdateBody(nil, tableRouteAttrs(hop, uint32(owner)), []byte{24, 10, 6, 0}))
	}

	require.GreaterOrEqual(t, asked.Load(), int64(3), "each election must ask for the distance of each candidate")
	require.Zero(t, kept.Load(), "a marked read kept released values while the election asked for a distance")
}

// tableRouteAttrs are the attributes of the variant of a route. The last AS
// number and the community both name the variant, so that a reader that mixes two
// of them shows.
func tableRouteAttrs(hop netip.Addr, variant uint32) []byte {
	next := hop.As4()
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 10, 2, 2, 0, 0, 0xFD, 0xE9}
	attrs = binary.BigEndian.AppendUint32(attrs, 70_000+variant)
	attrs = append(attrs, 0x40, 3, 4, next[0], next[1], next[2], next[3], 0xC0, 8, 4, 0xFD, 0xF2)
	return binary.BigEndian.AppendUint16(attrs, uint16(variant)) // the variants are below 65536
}

// TestReadersUnderAttributeReuse reads the routes of two neighbors while the
// routes of one change their attributes all the time. The other one holds its
// routes, so the memory that the two share is not given back, and freed
// positions in it take the values of the next variant.
//
// VALIDATES: AC-10: each route of `show rib bgp`, of `show rib bgp | best` and of
// the MRT dump, and each route selected for sending, has the attributes of one
// variant of that route.
// PREVENTS: a reader that uses octets after their reference is gone, and shows
// one route with the attributes of another.
func TestReadersUnderAttributeReuse(t *testing.T) {
	const (
		routes = 8
		rounds = 300
		stable = 60_000 // the first variant of the neighbor that does not change
		// With so many, nearly each of the 16 sections of a table holds a value of
		// the steady neighbor, which keeps its memory.
		steadyRoutes = 48
	)
	registerBuiltinCommands()
	r, _ := sourceLeaseTestRIB(t, true)
	hop := netip.MustParseAddr("10.0.0.1")
	electionFixtureLocRIB(t, r, hop)
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	// Only a route with the receipt of its session is selected for sending.
	changing := &reusePeer{owner: 1, receipt: 1, address: netip.MustParseAddr("192.0.2.1"), encoding: encoding}
	steady := &reusePeer{owner: 2, receipt: 2, address: netip.MustParseAddr("192.0.2.2"), encoding: encoding}
	for route := range byte(steadyRoutes) {
		r.handleReceivedStructured(steady.update(
			buildTestIPv4UpdateBody(nil, tableRouteAttrs(hop, stable+uint32(route)), []byte{24, 10, 8, route})))
	}

	// This route of the changing neighbor stays, so bgp-rib keeps the lease of its
	// session, which the fixture refuses to give while a reader has the lock.
	r.handleReceivedStructured(changing.update(
		buildTestIPv4UpdateBody(nil, tableRouteAttrs(hop, routes*1000), []byte{24, 10, 9, routes})))

	// judge says whether one variant of the route 10.<third>.<route>.0/24 has
	// both values. A route withdrawn meanwhile can have none of the two.
	const readerShow, readerBest, readerMRT, readerSent = "show rib bgp", "show rib bgp | best", "MRT dump", "selected routes"
	judged := map[string]*atomic.Int64{readerShow: {}, readerBest: {}, readerMRT: {}, readerSent: {}}
	judge := func(reader string, third, route byte, lastAS, community uint32) {
		judged[reader].Add(1)
		first := uint32(route) * 1000
		last := first + rounds
		if third == 8 {
			first = stable + uint32(route)
			last = first
		}
		variant := lastAS - 70_000
		if variant != community {
			t.Errorf("%s: route 10.%d.%d.0/24 has AS %d and community %d, which are of two variants", reader, third, route, lastAS, community)
			return
		}
		if variant < first {
			t.Errorf("%s: route 10.%d.%d.0/24 has variant %d of another route", reader, third, route, variant)
		}
		if variant > last {
			t.Errorf("%s: route 10.%d.%d.0/24 has variant %d of another route", reader, third, route, variant)
		}
	}
	judgeShown := func(reader string, pipe ...sdk.PipeOperation) {
		shown, err := shownRoutes(r, pipe...)
		if err != nil {
			t.Errorf("%s: %v", reader, err)
			return
		}
		for i := range shown {
			a := &shown[i].Attributes
			if len(a.ASPath.Value) == 0 && len(a.Community.Value) == 0 {
				continue
			}
			if len(a.ASPath.Value) != 2 || len(a.Community.Value) != 1 {
				t.Errorf("%s: %s has AS_PATH %v and communities %v", reader, shown[i].Prefix, a.ASPath.Value, a.Community.Value)
				continue
			}
			community, err := strconv.ParseUint(strings.TrimPrefix(a.Community.Value[0], "65010:"), 10, 32)
			if err != nil {
				t.Errorf("%s: %s has community %s", reader, shown[i].Prefix, a.Community.Value[0])
				continue
			}
			octets := shown[i].Prefix.Addr().As4()
			judge(reader, octets[1], octets[2], a.ASPath.Value[1], uint32(community))
		}
	}
	judgeWire := func(reader string, third, route byte, attrs []byte) {
		var lastAS, community uint32
		iter := attribute.NewAttrIterator(attrs)
		for code, _, value, ok := iter.Next(); ok; code, _, value, ok = iter.Next() {
			if code == attribute.AttrASPath && len(value) == 10 {
				lastAS = binary.BigEndian.Uint32(value[6:])
			}
			if code == attribute.AttrCommunity && len(value) == 4 {
				community = uint32(binary.BigEndian.Uint16(value[2:]))
			}
		}
		judge(reader, third, route, lastAS, community)
	}

	readers := []func(){
		func() { judgeShown(readerShow) },
		func() { judgeShown(readerBest, sdk.PipeOperation{Name: pipeOpBest}) },
		func() {
			r.dumpRIBForMRT(registry.RIBDumpVisitor{
				OnPeer: func(string, uint32, [4]byte, bool) uint16 { return 0 },
				OnRoute: func(_, _, _ uint16, _ uint8, prefix, attrs []byte) {
					judgeWire(readerMRT, prefix[1], prefix[2], attrs)
				},
			})
		},
		func() {
			selected, err := r.advertiseSnapshot()
			if err != nil {
				t.Errorf("%s: %v", readerSent, err)
				return
			}
			for i := range selected {
				nlri := selected[i].route.NLRI
				judgeWire(readerSent, nlri[2], nlri[3], selected[i].route.Attributes)
			}
		},
	}
	done := make(chan struct{})
	var reading sync.WaitGroup
	for _, read := range readers {
		reading.Go(func() {
			for {
				read()
				select {
				case <-done:
					return
				default:
				}
			}
		})
	}
	stop := sync.OnceFunc(func() { close(done); reading.Wait() })
	defer stop()

	for round := range uint32(rounds) {
		for route := range byte(routes) {
			nlri := []byte{24, 10, 9, route}
			if round%3 == 2 {
				r.handleReceivedStructured(changing.update(buildTestIPv4UpdateBody(nlri, nil, nil)))
			}
			r.handleReceivedStructured(changing.update(
				buildTestIPv4UpdateBody(nil, tableRouteAttrs(hop, uint32(route)*1000+round), nlri)))
		}
	}
	stop()
	for reader, seen := range judged {
		require.GreaterOrEqual(t, seen.Load(), int64(routes), "%s must have read routes", reader)
	}
	require.Zero(t, pool.DrainForTest(), "a reader left its mark")
}

// TestRIBRefusedReplacementRemovesTheOldRoute fills the table of communities, and
// then receives a replacement with communities of a size that it has no room for.
//
// VALIDATES: AC-5: in each form of storage the older route is gone, the route of
// the other neighbor is the best one, and the refusal is a finding of `ze doctor`
// and a report. Once the table has room, the same UPDATE is stored again.
// PREVENTS: a full table that keeps a route which its neighbor replaced.
//
// RFC 4271 Section 9: "the new route SHALL replace the older route in the
// Adj-RIB-In, thus implicitly withdrawing the older route from service."
func TestRIBRefusedReplacementRemovesTheOldRoute(t *testing.T) {
	hop := netip.MustParseAddr("10.0.0.1")
	nextHop := []byte{10, 0, 0, 1}
	label := []byte{0x00, 0x06, 0x41} // label 100, bottom of stack
	distinguisher := []byte{0, 0, 0xFD, 0xE9, 0, 0, 0, 1}
	labeled := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIMPLSLabel}
	vpn := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	for _, tc := range []struct {
		name    string
		fam     family.Family
		addPath bool
		hop     []byte
		nlri    []byte // as received
		stored  []byte // as the store has it
		// communities gives the values of each case cells of another size, so that
		// no case finds room that the one before it made.
		communities int
	}{
		{"prefix", family.IPv4Unicast, false, nil, []byte{24, 10, 7, 0}, []byte{24, 10, 7, 0}, 250},
		{"add-path", family.IPv4Unicast, true, nil, framedNLRI(3, 24, 10, 7, 0), framedNLRI(3, 24, 10, 7, 0), 500},
		{"labeled", labeled, false, nextHop, concatBytes([]byte{48}, label, []byte{10, 7, 0}), []byte{24, 10, 7, 0}, 1000},
		{
			"no prefix", vpn, false, append(make([]byte, 8), nextHop...),
			concatBytes([]byte{112}, label, distinguisher, []byte{10, 7, 0}),
			concatBytes([]byte{112}, label, distinguisher, []byte{10, 7, 0}),
			2000,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Zero(t, pool.DrainForTest())
			r := newTestRIBManager(t)
			t.Cleanup(r.shutdownReceivedSources)
			issues := attachTestIssues(t, r)
			electionFixtureLocRIB(t, r, hop)
			encoding, err := bgpctx.Registry.Register(
				bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{tc.fam: tc.addPath}))
			require.NoError(t, err)
			// receive announces the route of the neighbor, with an AS_PATH of ases
			// AS numbers and that many communities.
			receive := func(owner uint64, ases, communities int) {
				attrs := []byte{0x40, 1, 1, 0, 0x40, 2, byte(2 + 4*ases), 2, byte(ases)}
				for i := range ases {
					attrs = binary.BigEndian.AppendUint32(attrs, uint32(65001+i))
				}
				nlri := tc.nlri
				if tc.hop == nil {
					attrs = append(attrs, 0x40, 3, 4, 10, 0, 0, 1)
				} else {
					reach := concatBytes([]byte{0, byte(tc.fam.AFI), byte(tc.fam.SAFI), byte(len(tc.hop))}, tc.hop, []byte{0}, nlri)
					attrs = append(append(attrs, 0x80, 14, byte(len(reach))), reach...)
					nlri = nil
				}
				if communities > 0 {
					attrs = append(attrs, 0xD0, 8, byte(communities*4>>8), byte(communities*4))
					for i := range communities {
						attrs = append(attrs, 0xFD, 0xE9, byte(i>>8), byte(i))
					}
				}
				feedReceived(r, owner, netip.AddrFrom4([4]byte{192, 0, 2, byte(owner)}), encoding, buildTestIPv4UpdateBody(nil, attrs, nlri))
			}
			best := func() string {
				primary, _ := SelectMultipath(gatherCandidatesHeld(t, r, tc.fam, tc.stored, tc.addPath), 1, false)
				if primary == nil {
					return "none"
				}
				return primary.PeerAddr
			}
			holds := func(owner uint64) bool {
				r.peerMu.RLock()
				defer r.peerMu.RUnlock()
				_, stored := r.bgpPeers[owner].Lookup(tc.fam, tc.stored)
				return stored
			}
			receive(1, 1, 0)
			receive(2, 2, 0)
			require.True(t, holds(1))
			require.True(t, holds(2))
			require.Equal(t, "192.0.2.1", best())

			// No stored value is that long, so this one needs memory of its own.
			empty := sync.OnceFunc(pool.Communities.FillForTest())
			defer empty()
			receive(1, 1, tc.communities)

			require.False(t, holds(1), "the replaced route must be gone")
			require.True(t, holds(2), "the route of the other neighbor must stay")
			require.Equal(t, "192.0.2.2", best())
			if tc.fam == family.IPv4Unicast {
				shown, err := shownRoutes(r)
				require.NoError(t, err)
				require.Len(t, shown, 1)
				require.Equal(t, "192.0.2.2", shown[0].Attributes.Peer)
			}
			var findings []rpc.DoctorCheckDiagnostic
			for _, finding := range r.runtimeHealthDoctorCheck() {
				if finding.Code == codeDoctorBGPRIBTableFull {
					findings = append(findings, finding)
				}
			}
			require.Len(t, findings, 1)
			require.Contains(t, findings[0].Message, "192.0.2.1")
			require.Contains(t, findings[0].Message, "did not store 1 route ")
			require.Eventually(t, func() bool {
				for _, issue := range issues.issues() {
					if issue.Code == codeDoctorBGPRIBTableFull {
						return true
					}
				}
				return false
			}, 5*time.Second, 5*time.Millisecond, "the refusal must be reported")

			empty()
			receive(1, 1, tc.communities)
			require.True(t, holds(1), "the route must be stored once there is room")
			require.Equal(t, "192.0.2.1", best())
		})
	}
}
