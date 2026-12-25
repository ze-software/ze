// Design: docs/architecture/core-design.md -- Ingress Filter Pipeline, a denial withdraws the replaced route
// RFC: standards/rfc/short/rfc4271.md -- Section 9, a new route replaces the older one in Adj-RIB-In
// Related: reactor_notify.go -- enqueueFilteredIngress, the one site every ingress denial passes through
// Related: filter_ordered.go -- ingressPolicyDenial, the import policy's denial
package reactor

import (
	"bytes"
	"cmp"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// deniedReplacementKey names one stored path in the running Adj-RIB-In.
type deniedReplacementKey struct {
	family string
	nlri   string
	pathID uint32
}

// TestRFC4271PolicyDeniedReplacementWithdrawsTheOlderPath seeds the actual
// running Adj-RIB-In of an ordinary (not rs-client) peer through the receive
// path, then turns its import filter to reject and sends replacements for two
// of the stored paths: a legacy IPv4 prefix, and one ADD-PATH path of an IPv6
// prefix carried in MP_REACH_NLRI whose sibling path stays announced. A
// rejected UPDATE for a prefix the peer never announced follows. Afterwards
// exactly the two untouched paths remain.
//
// VALIDATES: a rejected replacement withdraws the older route for the same
// peer, NLRI and path identifier, on the legacy and the MP rail, and a
// rejected UPDATE for a never-announced NLRI leaves no entry behind.
// PREVENTS: an import denial that only drops the UPDATE, leaving the earlier
// version stored and selectable (the bgp-addpath-best-path-pmacct step 14
// defect), and a withdrawal that ignores the path identifier and removes the
// sibling path.
//
// RFC requirement: RFC4271-9-2 positive -- an UPDATE whose NLRI is identical to a
// stored route replaces it, so when the import policy rejects that UPDATE the older
// route leaves Adj-RIB-In: the legacy prefix and ADD-PATH path 7 are gone while path
// 8 of the same prefix and an unrelated prefix stay.
// Producer: internal/component/bgp/reactor/reactor_notify.go::enqueueFilteredIngress.
//
// MUTATION: gating the withdrawal half of enqueueFilteredIngress on retain (as
// before the fix) leaves 203.0.113.0/24 and path 7 stored, and this test fails.
func TestRFC4271PolicyDeniedReplacementWithdrawsTheOlderPath(t *testing.T) {
	var rejecting atomic.Bool
	judge := func(rpc.FilterUpdateInput) (*rpc.FilterUpdateOutput, error) {
		if rejecting.Load() {
			return &rpc.FilterUpdateOutput{Action: rpc.FilterReject}, nil
		}
		return &rpc.FilterUpdateOutput{Action: rpc.FilterAccept}, nil
	}
	observer := &answerTransport{reads: []string{"local-preference"}}
	transport := &errorVerdictTransport{rawBoundaryTransport: &rawBoundaryTransport{answerTransport: observer, onError: rpc.OnErrorReject},
		conn: errorVerdictConnection(t, false, judge)}
	r := New(&Config{LocalAS: 65000, RecentUpdateMax: 32})
	r.filterTransportSeam = transport
	r.orderedIngressSteps = []orderedIngressStep{{name: policyChainStepName, policyChain: true}}
	address := netip.MustParseAddr("192.0.2.5")
	settings := NewPeerSettings(address, 65000, 65001, 0x01010101)
	settings.ImportPolicy = answerPolicy(t, routepolicy.FinalAccept, "conditional-reject")
	peer := NewPeer(settings)
	peer.state.Store(int32(PeerStateEstablished))
	r.peers[settings.PeerKey()] = peer
	server := policyFinalPluginServer(t, r, "bgp-rib", "bgp-adj-rib-in")
	store := server.ProcessManager().Get(keytest.Default("bgp-adj-rib-in"))
	require.NotNil(t, store)
	require.NotNil(t, store.Bridge())
	require.NotNil(t, store.Conn())
	lowEventually(t, store.Bridge().HasExecuteCommand, "Adj-RIB-In command callback installed")
	r.messageReceiver = &testDeliveryReceiver{consumerCount: 1, onReceived: func(info plugin.PeerInfo, msg bgptypes.RawMessage) {
		if err := store.Bridge().DeliverStructured([]any{&rpc.StructuredEvent{
			PeerAddress: info.Address.String(), PeerAS: info.PeerAS, EventType: rpc.EventKindUpdate,
			Direction: rpc.DirectionReceived, MessageID: msg.MessageID, RawMessage: &msg,
			SourceID: msg.SourceID, Meta: msg.Meta,
		}}); err != nil {
			t.Error(err)
		}
	}}
	// RFC 7911 Section 3: ADD-PATH is negotiated per family, here IPv6 unicast
	// only, so the legacy IPv4 NLRI carry no Path Identifier.
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv6Unicast: true}))
	require.NoError(t, err)
	receive := func(body []byte) {
		update := wireu.NewWireUpdate(body, ctxID)
		update.SetSourceID(peer.SourceID())
		r.notifyMessageReceiver(address, msgtype.TypeUPDATE, body, update, ctxID, rpc.DirectionReceived,
			BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
	}
	replaced := []byte{24, 203, 0, 113}   // 203.0.113.0/24, replaced by a rejected UPDATE
	unrelated := []byte{24, 198, 51, 100} // 198.51.100.0/24, never touched again
	unseen := []byte{24, 192, 0, 2}       // 192.0.2.0/24, never announced
	// ADD-PATH NLRI offsets: [0:4] Path Identifier, [4] length in bits, [5:] prefix.
	path7 := []byte{0, 0, 0, 7, 32, 0x20, 0x01, 0x0d, 0xb8} // 2001:db8::/32 path 7, replaced
	path8 := []byte{0, 0, 0, 8, 32, 0x20, 0x01, 0x0d, 0xb8} // 2001:db8::/32 path 8, stays
	receive(ownershipRailBody(family.IPv4Unicast, false, replaced, 0))
	receive(ownershipRailBody(family.IPv4Unicast, false, unrelated, 0))
	receive(ownershipRailBody(family.IPv6Unicast, false, path7, 0))
	receive(ownershipRailBody(family.IPv6Unicast, false, path8, 0))
	ipv4, ipv6 := family.IPv4Unicast.String(), family.IPv6Unicast.String()
	stored := func() []deniedReplacementKey {
		var keys []deniedReplacementKey
		for _, route := range followWithdrawalRoutes(t, store.Conn()) {
			keys = append(keys, deniedReplacementKey{family: route.Family, nlri: route.NLRIHex, pathID: route.PathID})
		}
		slices.SortFunc(keys, func(a, b deniedReplacementKey) int {
			return cmp.Or(strings.Compare(a.family, b.family), strings.Compare(a.nlri, b.nlri), cmp.Compare(a.pathID, b.pathID))
		})
		return keys
	}
	require.Equal(t, []deniedReplacementKey{
		{family: ipv4, nlri: "18c63364"},
		{family: ipv4, nlri: "18cb0071"},
		{family: ipv6, nlri: "2020010db8", pathID: 7},
		{family: ipv6, nlri: "2020010db8", pathID: 8},
	}, stored(), "precondition: the accepting filter stored all four paths")

	rejecting.Store(true)
	// The replacements differ from the stored routes only in MED: the same
	// NLRI and path identifier, a new route the filter now rejects.
	receive(ownershipRailBody(family.IPv4Unicast, false, replaced, 9))
	receive(ownershipRailBody(family.IPv6Unicast, false, path7, 9))
	receive(ownershipRailBody(family.IPv4Unicast, false, unseen, 9))

	require.Equal(t, []deniedReplacementKey{
		{family: ipv4, nlri: "18c63364"},
		{family: ipv6, nlri: "2020010db8", pathID: 8},
	}, stored(), "a rejected replacement must withdraw the older path it replaced, and nothing else")
}

// TestRFC4271LoopDeniedReplacementWithdrawsTheOlderRoute replaces a route an
// ordinary peer had announced and Ze accepted with a version whose AS_PATH
// holds Ze's own AS, through live sessions and the registered receive store.
// The loop step denies the replacement, and the earlier route must leave
// Adj-RIB-In while another peer's accepted route stays.
//
// VALIDATES: a loop-denied replacement withdraws the older route for the same
// peer and NLRI (RFC 4271 Section 9 and Section 9.1.2: a looped route is
// excluded from the Phase 2 decision function, and it replaced the older one).
// PREVENTS: the interop defect where FRR re-announced its prefix through Ze's
// AS and Ze kept FRR's earlier path as a candidate.
func TestRFC4271LoopDeniedReplacementWithdrawsTheOlderRoute(t *testing.T) {
	f := newFilteredReceivedLive(t, false, mustPolicy(t, nil, routepolicy.FinalAccept))
	prefix := netip.MustParsePrefix("203.0.114.0/24")
	accepted := firstASAttrs(4, 65002)
	f.send(t, f.source, &message.Update{PathAttributes: accepted,
		NLRI: ownershipLiveNLRI([]netip.Prefix{prefix})})
	f.requireRoute(t, f.source, prefix, accepted)
	looped := firstASAttrs(4, 65002, 65000) // 65000 is the local AS
	f.send(t, f.source, &message.Update{PathAttributes: looped,
		NLRI: ownershipLiveNLRI([]netip.Prefix{prefix})})
	f.requireAbsent(t, f.source, prefix)
	require.Empty(t, f.rows(t, f.source), "the loop-denied replacement must leave no route of the source behind")
	f.requireRoute(t, f.control, filteredReceivedControl(), firstASAttrs(4, 65003))
}

// deniedReplacementDelivered runs body through the receive path of an ordinary
// (not rs-client) EBGP peer whose import policy is policy, the ordered pass
// holding only the peer's chain, and answers every UPDATE body the consumer
// was handed, in order.
func deniedReplacementDelivered(t *testing.T, policy filterapi.Policy, body []byte, ctxID bgpctx.ContextID) [][]byte {
	t.Helper()
	family.RegisterTestFamilies()
	addr := netip.MustParseAddr("203.0.113.9")
	source := NewPeer(&PeerSettings{Address: addr, LocalAS: 65000, PeerAS: 65001, ImportPolicy: policy})
	source.state.Store(int32(PeerStateEstablished))
	var delivered [][]byte
	r := &Reactor{clock: source.clock, config: &Config{LocalAS: 65000},
		peers:               map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source},
		recentUpdates:       newRecentUpdateCache(100),
		attrModHandlers:     attrModHandlersWithDefaults(),
		orderedIngressSteps: []orderedIngressStep{{name: policyChainStepName, policyChain: true}},
		messageReceiver: &testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
			delivered = append(delivered, bytes.Clone(msg.RawBytes))
		}}}
	t.Cleanup(r.recentUpdates.Stop)
	update := wireu.NewWireUpdate(body, ctxID)
	update.SetSourceID(source.SourceID())
	r.notifyMessageReceiver(addr, msgtype.TypeUPDATE, body, update, ctxID, rpc.DirectionReceived,
		BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
	return delivered
}

// TestPartialImportDenialWithdrawsTheRefusedRoutes sends an ordinary peer's
// UPDATE announcing two IPv4 and two IPv6 prefixes through an import member
// that drops one of each. The consumer must be handed the accepted subset,
// then exactly one withdrawal naming the two dropped prefixes and nothing
// else.
//
// VALIDATES: a partial import denial withdraws the refused routes for an
// ordinary peer, legacy and MP_REACH_NLRI alike, because each replaced the
// version the peer sent earlier (RFC 4271 Section 9), while the accepted
// routes are announced and not withdrawn.
// PREVENTS: the refused subset of a partial accept being extracted only for a
// route-server client, so an ordinary peer's earlier version of a dropped
// prefix stays stored and selectable.
//
// MUTATION: setting extractDenied only for an rs-client source in
// runIngressPolicyChainMeta (as before the fix) delivers the accepted subset
// alone, and this test fails.
func TestPartialImportDenialWithdrawsTheRefusedRoutes(t *testing.T) {
	body := nlriHex(t, "0000 003a 40010100 40020602010000FDE9 40030401010101"+
		" 800E23 0002 01 10 20010db8000000000000000000000001 00 3020010db80001 3020010db80002"+
		" 180a0001 180a0009")
	libraryIntentEval = dropCIDRs(t, "3020010db80001", "180a0009") // 2001:db8:1::/48, 10.0.9.0/24
	policy := libraryPolicy(t, libraryIntentImport, libraryTypeIntents, routepolicy.FinalAccept)
	delivered := deniedReplacementDelivered(t, policy, body, bgpctx.APIContextID)
	require.Equal(t, [][]byte{
		// The accepted subset, as TestLibraryNLRIDropMatchesTextSubset states it.
		nlriHex(t, "0000 0033 800E1c 0002 01 10 20010db8000000000000000000000001 00 3020010db80002"+
			" 40010100 40020602010000FDE9 40030401010101 180a0001"),
		// RFC 4271 Section 4.3: Withdrawn Routes Length 4, 10.0.9.0/24, then
		// Total Path Attribute Length 13 for one MP_UNREACH_NLRI (RFC 4760
		// Section 4) of IPv6 unicast holding 2001:db8:1::/48.
		nlriHex(t, "0004 180a0009 000d 800f0a 000201 3020010db80001"),
	}, delivered, "a partial denial must withdraw exactly the refused routes, after the accepted subset")
}

// TestImportDenialWithAnUnconvertibleAnnouncementKeepsItsExplicitWithdrawals
// denies a mixed UPDATE whose MP_REACH_NLRI announces a labeled IPv4 route and
// whose MP_UNREACH_NLRI withdraws an IPv6 prefix, received under a context id
// that was never registered. Without a context the labeled announcement cannot
// be converted into a withdrawal (its ADD-PATH framing is unknown), and the
// consumer must still be handed the explicit IPv6 withdrawal, unchanged.
//
// VALIDATES: a denial whose announcements cannot be converted still publishes
// the withdrawals the UPDATE carries (RFC 4271 Section 9, enqueueExplicitWithdrawals).
// PREVENTS: a refused conversion dropping the whole denied UPDATE, explicit
// MP_UNREACH_NLRI with it, so a route the peer withdrew stays stored.
func TestImportDenialWithAnUnconvertibleAnnouncementKeepsItsExplicitWithdrawals(t *testing.T) {
	require.Nil(t, bgpctx.Registry.Get(0), "precondition: context id 0 is never registered")
	// MP_UNREACH_NLRI (RFC 4760 Section 4): AFI 2, SAFI 1, 2001:db8:1::/48.
	// MP_REACH_NLRI (RFC 4760 Section 3, RFC 8277 Section 2): AFI 1, SAFI 4,
	// next hop 1.1.1.1, one NLRI of 48 bits: label 100 with the bottom-of-stack
	// bit (000641), then 192.0.3.0/24.
	body := nlriHex(t, "0000 0020 800f0a 000201 3020010db80001"+
		" 800e10 000104 04 01010101 00 30 000641 c00003")
	delivered := deniedReplacementDelivered(t, mustPolicy(t, nil, routepolicy.FinalReject), body, 0)
	require.Equal(t, [][]byte{nlriHex(t, "0000 000d 800f0a 000201 3020010db80001")}, delivered,
		"the explicit MP_UNREACH_NLRI must survive a denial whose announcement cannot be withdrawn")
}
