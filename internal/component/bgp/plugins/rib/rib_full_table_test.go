// Design: docs/architecture/plugin/rib-storage-design.md -- what bgp-rib does with a route that the attribute tables have no room for
// Related: rib_refused_routes.go -- received, injected and derived routes, under test
// Related: rib_sent_refused.go -- sent routes, under test
// Related: refused_route_metric.go -- the counter, under test

package rib

import (
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The tests of this file fill a table of the process, or change its metrics, so
// none of them runs in parallel with another one.

// sentAttrsForTest are the attributes of the sent rows below.
func sentAttrsForTest() []byte {
	return []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}
}

// communitiesAttr is an EXTENDED_COMMUNITIES attribute with targets Route Targets
// and others opaque values, each of them different.
func communitiesAttr(targets, others int) []byte {
	attr := binary.BigEndian.AppendUint16([]byte{0xD0, 16}, uint16(8*(targets+others)))
	for i := range targets {
		attr = binary.BigEndian.AppendUint32(append(attr, 0, 2, 0xFD, 0xE9), uint32(i))
	}
	for i := range others {
		attr = binary.BigEndian.AppendUint32(append(attr, 3, 0x0C, 0, 0), uint32(i))
	}
	return attr
}

// TestRefeedLeavesOutRouteWithoutAttributes refeeds two direct rows, one of which
// has no stored attributes.
//
// VALIDATES: AC-5: the row with attributes is sent, the other is not, and the
// answer says how many were left out.
// PREVENTS: an announcement with no attributes, and a rebuild that says it is whole.
//
// MUTATION: in collectDirectRefeedRowsLocked, remove the test of blocksRefused.
func TestRefeedLeavesOutRouteWithoutAttributes(t *testing.T) {
	r, first := ownerExcludedSingleAuxFixture(t)
	refused := testRibOutGet(&r.ribOut, 702, family.IPv4Unicast, first)
	refused.forgetBlocks() // the fixture's row keeps the reference
	refused.MsgID = 1703
	r.ribOut.Set(702, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.102.0/24")}, refused)
	var offered []any
	r.replaySendHook = func(_ context.Context, in rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		offered = append(offered, in.Meta[bgptypes.SentOwnerMessageMeta])
		return &rpc.UpdateRouteOutput{Announced: 1}, nil
	}

	_, answer, err := r.handleCommand(ribevents.RefeedLocalCommand, "", []string{
		"192.0.2.70", "owner", "702", "session", "42", "family", "ipv4/unicast",
	})
	require.NoError(t, err)
	require.Equal(t, []any{"1702"}, offered)
	result, ok := answer.(map[string]any)
	require.True(t, ok)
	require.Equal(t, 1, result["rebuilt"])
	require.Equal(t, 1, result["left-out"])
}

// TestDrainLeavesOutRouteWithoutAttributes replays two sent rows at a drain, one of
// which has no stored attributes.
//
// VALIDATES: AC-5: that row is not sent, and counts as refused.
// PREVENTS: the row leaving with the attributes that the cursor holds from the
// group before it.
//
// MUTATION: in collectGroupedRibOutRoutesForDrainLocked, remove the test of
// blocksRefused.
func TestDrainLeavesOutRouteWithoutAttributes(t *testing.T) {
	r := newTestRIBManager(t)
	r.peerUp[1] = true
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.10")}
	handle, err := pool.StoreSent(sentAttrsForTest())
	require.NoError(t, err)
	r.ribOut.Set(1, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.101.0/24")},
		ribOutEntry{MsgID: 1, AttrHandle: handle, LocalOrigin: true})
	r.ribOut.Set(1, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("198.51.102.0/24")},
		ribOutEntry{MsgID: 2, LocalOrigin: true, refused: true})
	t.Cleanup(func() {
		r.peerMu.Lock()
		r.ribOut.ReleaseAndDeletePeer(1)
		r.peerMu.Unlock()
	})
	sent := 0
	r.updateHook = func(command string, _ map[string]any) {
		if command != "update cursor done" {
			sent++
		}
	}

	_, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "0"})
	require.NoError(t, err)
	require.Equal(t, 1, sent, "the row without attributes must not leave")
	result, ok := answer.(map[string]any)
	require.True(t, ok)
	require.Equal(t, 1, result["resent"])
	require.Equal(t, 1, result["refused"])
}

// TestPolicyAbortReportsRouteWithoutAttributes aborts an applied import policy
// whose withdrawn copy has no stored attributes.
//
// VALIDATES: AC-5: nothing is announced, the abort fails and names the peer, and
// the Adj-RIB-Out does not say that the peer holds the route.
// PREVENTS: an abort that reports the routes restored while a peer lacks one.
//
// MUTATION: in restoreSentLocked, remove the test of blocksRefused.
func TestPolicyAbortReportsRouteWithoutAttributes(t *testing.T) {
	f := newSourcePolicyFixture(t)
	r := f.r
	key := ribOutKey{Prefix: netip.MustParsePrefix("10.1.0.0/24")}
	refused := testRibOutGet(&r.ribOut, sourcePolicyDestinationPeerOwner, family.IPv4Unicast, key)
	pool.ReleaseSent(refused.AttrHandle)
	refused.forgetBlocks()
	r.ribOut.Set(sourcePolicyDestinationPeerOwner, family.IPv4Unicast, key, refused)
	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyPrepare, "tx1", f.source, 5, 0))
	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyApply, "tx1", f.source, 5, 6))
	before := len(f.commands)

	err := runSourcePolicy(t, r, rpc.SourcePolicyAbort, "tx1", f.source, 5, 7)
	require.ErrorIs(t, err, errSentBlockRefused)
	require.Contains(t, err.Error(), "peer "+f.destination.String()+" lacks such a route")
	require.Empty(t, f.commands[before:])
	_, held := r.ribOut.Get(sourcePolicyDestinationPeerOwner, family.IPv4Unicast, key)
	require.False(t, held)
}

// TestFullTableOfSentRoutesIsReported stores the attributes of a sent UPDATE in a
// full table.
//
// VALIDATES: AC-5: the doctor names the peer and the command that resets it.
// PREVENTS: a peer whose refresh can never end, with no finding that says why.
//
// MUTATION: in runtimeHealthDoctorCheck, remove sentRefusedDiagnostics.
func TestFullTableOfSentRoutesIsReported(t *testing.T) {
	r := newTestRIBManager(t)
	defer pool.RibOut.FillForTest()()
	ref, stored := r.storeSentBlock("192.0.2.10", make([]byte, 3000))
	require.False(t, stored)
	require.True(t, ref.IsNone())

	findings := r.runtimeHealthDoctorCheck()
	require.Len(t, findings, 1)
	require.Equal(t, codeDoctorBGPRIBTableFull, findings[0].Code)
	require.Contains(t, findings[0].Message, "192.0.2.10")
	require.Contains(t, findings[0].Fix, "192.0.2.10 teardown 4")
}

// TestRouteSentWithAFullTableIsNotSentAgain records a sent UPDATE that the table has
// no room for, in each form in which the engine reports one, and then replays.
//
// VALIDATES: AC-5: the peer's route is in the Adj-RIB-Out, marked as one without
// attributes, and the replay leaves it out and counts it.
// PREVENTS: a route that a later replay announces with no attributes, or with those of
// the route before it, because the record looks like one that was sent with none.
//
// MUTATION: remove `refused: !sentStored` from one record in handleSentStructured or
// handleSent.
func TestRouteSentWithAFullTableIsNotSentAgain(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.10")
	// No other test stores a block of this size, so none left room for it in the table.
	attrs := slices.Concat([]byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe8, 0x40, 3, 4, 198, 51, 99, 77}, communitiesAttr(0, 400))
	prefix := []byte{24, 198, 51, 100}
	parsed := func(t *testing.T) *Event {
		event := nativeSentEvent(t, peer, 1, 101, family.IPv4Unicast, prefix, attrs, false, false)
		event.RawNLRI = nil
		event.FamilyOps[family.IPv4Unicast][0].NLRIs = []any{"198.51.100.0/24"}
		return event
	}
	for _, form := range []struct {
		name string
		sent func(t *testing.T, r *RIBManager)
	}{
		{"prefixes of the UPDATE body", func(t *testing.T, r *RIBManager) {
			encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
			require.NoError(t, err)
			update := wireu.NewWireUpdate(buildTestIPv4UpdateBody(nil, attrs, prefix), encoding)
			packed, err := update.Attrs()
			require.NoError(t, err)
			r.handleSentStructured(&rpc.StructuredEvent{PeerAddress: peer.String(), PeerOwner: 1,
				RawMessage: &bgptypes.RawMessage{WireUpdate: update, AttrsWire: packed}})
		}},
		{"prefixes of MP_REACH_NLRI", func(t *testing.T, r *RIBManager) {
			feedNativeSent(t, r, peer, 1, family.IPv6Unicast, []byte{32, 32, 1, 13, 184}, attrs, false, false)
		}},
		{"raw prefixes of a text event", func(t *testing.T, r *RIBManager) {
			r.handleSent(nativeSentEvent(t, peer, 1, 101, family.IPv4Unicast, prefix, attrs, false, false))
		}},
		{"parsed prefixes of a text event", func(t *testing.T, r *RIBManager) { r.handleSent(parsed(t)) }},
	} {
		t.Run(form.name, func(t *testing.T) {
			r := newTestRIBManager(t)
			r.peerUp[1] = true
			r.peerMeta[1] = &peerMetadata{Address: peer}
			empty := pool.RibOut.FillForTest()
			form.sent(t, r)
			empty()
			t.Cleanup(func() {
				r.peerMu.Lock()
				r.ribOut.ReleaseAndDeletePeer(1)
				r.peerMu.Unlock()
			})
			held := 0
			r.ribOut.RangePeer(1, func(_ family.Family, _ ribOutKey, entry ribOutEntry) bool {
				held++
				require.True(t, entry.blocksRefused(), "the record looks like a route sent with no attributes")
				return true
			})
			require.Equal(t, 1, held)

			var announced []string
			r.updateHook = func(command string, _ map[string]any) {
				if command != "update cursor done" {
					announced = append(announced, command)
				}
			}
			_, answer, err := r.handleCommand(cmdDrainReplay, "", []string{"generation", "0", "epoch", "1", "cut", "0"})
			require.NoError(t, err)
			require.Empty(t, announced)
			result, ok := answer.(map[string]any)
			require.True(t, ok)
			require.Equal(t, 0, result["resent"])
			require.Equal(t, 1, result["refused"])
		})
	}
}

// TestRefusedRouteOfMonitoredPeer refuses a route that BMP reports.
//
// VALIDATES: AC-5: its finding names the command that shows the tables.
// PREVENTS: an operator told to reset a session that Ze does not have.
//
// MUTATION: in refusedForRoom, remove the branch of an invalid PeerAddress.
func TestRefusedRouteOfMonitoredPeer(t *testing.T) {
	r := newTestRIBManager(t)
	require.True(t, r.refusedForRoom(storage.NewPeerRIB("192.0.2.1:65001:192.0.2.9"), family.IPv4Unicast, attrtable.ErrFull))

	findings := r.runtimeHealthDoctorCheck()
	require.Len(t, findings, 1)
	require.Equal(t, fixShowMetricsPool, findings[0].Fix)
	require.NotContains(t, findings[0].Message, "reset its session")
}

// scrapedRefusedRoutes reads the counter of the peer "edge" as Prometheus does.
func scrapedRefusedRoutes(t *testing.T) string {
	t.Helper()
	scraped := metrics.NewPrometheusRegistry()
	scraped.RegisterSubjects()
	answer := httptest.NewRecorder()
	scraped.Handler().ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody))
	require.Equal(t, http.StatusOK, answer.Code, answer.Body.String())
	const series = `ze_bgp_peer_routes_total{about="rib",bgp_peer="edge",direction="in",network_instance="default",result="refused"} `
	for line := range strings.Lines(answer.Body.String()) {
		if value, found := strings.CutPrefix(line, series); found {
			return strings.TrimSpace(value)
		}
	}
	return "absent"
}

// TestRefusedRoutesAreCountedFromConfiguration receives two routes with a full
// table, one of which replaces an older route.
//
// VALIDATES: AC-5: the counter is at 0 from the configuration, and counts both
// routes although one report covers them. The older route is gone. The UPDATE
// counts as applied for its source, so FlowSpec routes of that source are still
// judged.
// PREVENTS: a counter that appears with the first refusal or counts reports, and a
// source that stays unusable until its session resets.
//
// MUTATION: remove the call of countRefusedRoute, or move it behind `if report`;
// for the source, answer `err == nil && refused == 0` in insertPoolNLRIs and set
// valid to false on a refusal in handleReceivedStructured.
func TestRefusedRoutesAreCountedFromConfiguration(t *testing.T) {
	require.Equal(t, "absent", scrapedRefusedRoutes(t))
	extendMetricPeers(&ribPluginConfig{defaultCfg: ribConfig{metricPeers: []string{"edge"}}})
	t.Cleanup(func() { ribRoutesSubject.Reconcile(nil) })
	require.Equal(t, "0", scrapedRefusedRoutes(t))

	r := newTestRIBManager(t)
	peer := netip.MustParseAddr("192.0.2.1")
	received, err := storage.NewAddressPeerRIB(peer)
	require.NoError(t, err)
	received.NameInMetrics("edge")
	r.bgpPeers[1] = received
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	small := tableRouteAttrs(netip.MustParseAddr("10.0.0.1"), 1)
	feedReceived(r, 1, peer, encoding, buildTestIPv4UpdateBody(nil, small, []byte{24, 10, 6, 0}))
	require.Equal(t, 1, received.Len())

	large := slices.Concat(small, communitiesAttr(0, 150))
	empty := pool.ExtCommunities.FillForTest()
	feedReceived(r, 1, peer, encoding, buildTestIPv4UpdateBody(nil, large, []byte{24, 10, 6, 0, 24, 10, 7, 0}))
	empty()
	require.Zero(t, received.Len())
	require.Equal(t, "2", scrapedRefusedRoutes(t))
	require.NotNil(t, r.peerMeta[1])
	require.False(t, r.peerMeta[1].processingFailed)
}

// recordedUpdates is the engine side of the L3VPN controller below.
type recordedUpdates struct{ commands []string }

func (s *recordedUpdates) UpdateRoute(_ context.Context, input rpc.UpdateRouteInput) error {
	s.commands = append(s.commands, input.Command)
	return nil
}

// TestDerivedRouteThatCannotBeMadeIsWithdrawn changes a route of a VRF while the
// table of extended communities is full. What is made of it needs a new value there.
//
// VALIDATES: AC-5: the older VPN route and the older route to the customer peers
// are withdrawn.
// PREVENTS: other routers using attributes that the route no longer has.
//
// MUTATION: in exportCustomerRoute, return without refuseExport; in
// syncCEOrigination, return without refuse.
func TestDerivedRouteThatCannotBeMadeIsWithdrawn(t *testing.T) {
	entry, err := storage.ParseAttributes(append([]byte{0x40, 1, 1, 0, 0x40, 2, 0}, communitiesAttr(100, 60)...))
	require.NoError(t, err)
	defer entry.Release()
	fam, prefix := family.IPv4Unicast, netip.MustParsePrefix("10.6.0.0/24")
	sink := &recordedUpdates{}
	customer := localCustomerKey{vrfName: "red", fam: fam, pfx: prefix}
	toCustomer := originatedCEKey{vrfName: "red", fam: fam, pfx: prefix}
	vrf := l3vpnVRFConfig{name: "red", hasRD: true}
	vrf.routeTargets.ExportWire = []attribute.ExtendedCommunity{{0, 2, 0xFD, 0xE8, 0, 0, 0, 1}}
	ctrl := &l3vpnPEController{
		ctx: t.Context(), updateSink: sink, vrfs: map[string]l3vpnVRFConfig{"red": vrf},
		originatedVPN: map[localCustomerKey]originatedVPNState{
			customer: {fam: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}, nlri: []byte{1}},
		},
		originatedCE: map[originatedCEKey]originatedCEState{toCustomer: {fam: fam, nlri: []byte{24, 10, 6, 0}, sent: true}},
	}
	ctrl.ready.Store(true)
	defer pool.ExtCommunities.FillForTest()()

	ctrl.exportCustomerRoute("red", fam, prefix, &entry, true)
	require.Len(t, sink.commands, 1)
	require.Contains(t, sink.commands[0], " del ")
	require.NotContains(t, ctrl.originatedVPN, customer)

	ctrl.syncCEOrigination("red", fam, prefix, &entry, true)
	require.Len(t, sink.commands, 2)
	require.Contains(t, sink.commands[1], " del ")
	require.NotContains(t, ctrl.originatedCE, toCustomer)
}

// storedInMemoryOfItsOwn stores routes until the table of attribute lists makes new
// memory for one, and answers with that one. The table gives the memory back when
// the route is freed, because no other list is in it. The caller MUST release it.
func storedInMemoryOfItsOwn(t *testing.T) storage.RouteEntry {
	t.Helper()
	require.Zero(t, pool.DrainForTest()) // so that nothing is freed meanwhile
	free := tableFigures(t, "attribute-list").Free
	others := make([]storage.RouteEntry, 0, free)
	defer func() {
		for i := range others {
			others[i].Release()
		}
	}()
	// Each list takes one free position, or finds none in its section.
	for med := range uint32(free + 1) {
		entry, err := storage.ParseAttributes(binary.BigEndian.AppendUint32([]byte{0x40, 1, 1, 0, 0x80, 4, 4}, 0x7A000000+med))
		require.NoError(t, err)
		left := tableFigures(t, "attribute-list").Free
		if left > free {
			return entry
		}
		others = append(others, entry)
		require.Equal(t, free-1, left, "the list must be a new one")
		free = left
	}
	t.Fatal("the table made no new memory")
	return storage.RouteEntry{}
}

// TestUnreadableAttributesAreNotAbsent reads a route after its attributes were
// freed, which only a defect of Ze can do. A debug build keeps the memory of a
// freed list and scrambles it, so there the references in it name nothing, and
// the same answers come from the tables of the values.
//
// VALIDATES: RFC 9252 Section 7 as isSRv6Ineligible applies it: the route is
// excluded, and a reader of a value gets an error.
// PREVENTS: "cannot be read" taken for "carries none".
//
// MUTATION: in RouteEntry.Attributes, answer Attributes{} on the error.
func TestUnreadableAttributesAreNotAbsent(t *testing.T) {
	entry := storedInMemoryOfItsOwn(t)
	require.False(t, isSRv6Ineligible(family.IPv4Unicast, entry))
	require.False(t, entry.Attributes().HasCommunities())
	freed := entry
	entry.Release()
	require.Zero(t, pool.DrainForTest())

	require.True(t, attributesSRv6Ineligible(family.IPv4Unicast, freed.Attributes()))
	require.True(t, freed.Attributes().HasCommunities())
	_, err := freed.Attributes().Communities()
	require.Error(t, err)
	require.False(t, errors.Is(err, attrtable.ErrFull))
}

// TestEachAttributeMakesNoBuffer walks the attributes of one route again and again,
// as the MRT dump and an as-path-list filter do for a whole table.
//
// VALIDATES: a walk allocates nothing for each route.
// PREVENTS: one buffer of 256 octets for each route of a dump.
//
// MUTATION: in EachAttribute, make room with make([]byte, 0, ASPathRoom).
func TestEachAttributeMakesNoBuffer(t *testing.T) {
	entry, err := storage.ParseAttributes(tableRouteAttrs(netip.MustParseAddr("10.0.0.1"), 1))
	require.NoError(t, err)
	defer entry.Release()
	octets := 0
	count := func(_ attribute.AttributeCode, _ byte, value []byte) { octets += len(value) }
	allocated := testing.AllocsPerRun(200, func() {
		if err := entry.EachAttribute(count); err != nil {
			panic(err)
		}
	})
	require.Zero(t, allocated)
	require.NotZero(t, octets)
}
