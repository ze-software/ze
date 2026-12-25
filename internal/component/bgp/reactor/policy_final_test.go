// Design: docs/architecture/core-design.md -- explicit terminal policy disposition.
package reactor

import (
	"bytes"
	"net/netip"
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestPolicyFinalNilAPIRails applies empty and inactive policies through ingress,
// forwarded export and originated export; no filter transport is installed.
func TestPolicyFinalNilAPIRails(t *testing.T) {
	body := policyChainAdvertisingBody()
	for _, refs := range [][]routepolicy.Ref{nil, {{Name: "test:off", Inactive: true}}} {
		for _, final := range []routepolicy.Final{routepolicy.FinalAccept, routepolicy.FinalReject} {
			policy := mustPolicy(t, refs, final)
			peer := peerWithExportPolicy(t, "192.0.2.1", policy)
			peer.settings.ImportPolicy = policy
			r := &Reactor{}
			want := final == routepolicy.FinalAccept
			in := r.runIngressPolicyChain(peer, peer.Settings().Address, nil, testWireUpdate(body), body)
			if in.accept != want {
				t.Fatalf("ingress final=%v accept=%v", final, in.accept)
			}
			out := r.runEgressPolicyChain(policy, "192.0.2.1", 65001, 65000, false, explicitExportTestSession(true), testWireUpdate(body))
			if out.accept != want || out.failed {
				t.Fatalf("forward final=%v result=%+v", final, out)
			}
			suppress, _, _ := r.exportFilterForBody(peer, body)
			if suppress == want {
				t.Fatalf("originated final=%v suppress=%v", final, suppress)
			}
		}
	}
}

// TestPolicyFinalIngressPreservesWithdrawals observes the RIB's delivery, not
// just a filter return: under final reject, ingress turns the additions into
// withdrawals while the export gate strips them, and both keep legacy and MP
// withdrawals, including an MP_REACH of a different family in a mixed UPDATE.
func TestPolicyFinalIngressPreservesWithdrawals(t *testing.T) {
	// ingress is what the consumer is handed: final reject turns the denied
	// announcements into withdrawals too (RFC 4271 Section 9: the denied
	// replacement implicitly withdrew the stored route), with the explicit
	// withdrawals in the same body; one MP family per withdrawal, so two MP
	// families give two. want is the export gate's answer, which keeps only
	// the explicit withdrawals. The old test held one column for both, and
	// its ingress half asserted the defect.
	cases := []struct {
		name, body string
		ingress    []string
		want       string
	}{
		{"legacy-pure", "000418c000020000", []string{"000418c000020000"}, "000418c000020000"},
		{"legacy-mixed", "000418c00002000018c00003", []string{"000818c0000218c000030000"}, "000418c000020000"},
		{"mp-pure", "0000000d800f0a0002013020010db80001", []string{"0000000d800f0a0002013020010db80001"}, "0000000d800f0a0002013020010db80001"},
		{"mp-and-legacy", "0000000d800f0a0002013020010db8000118c00003", []string{"000418c00003000d800f0a0002013020010db80001"}, "0000000d800f0a0002013020010db80001"},
		{"two-mp-families", "0000001d800f0a0002013020010db80001800e0d00010104010101010018c00003", []string{"0000000a800f0700010118c00003", "0000000d800f0a0002013020010db80001"}, "0000000d800f0a0002013020010db80001"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr := netip.MustParseAddr("203.0.113.9")
			source := NewPeer(&PeerSettings{Address: addr, LocalAS: 65000, PeerAS: 65001,
				ImportPolicy: mustPolicy(t, nil, routepolicy.FinalReject)})
			source.state.Store(int32(PeerStateEstablished))
			var delivered [][]byte
			r := &Reactor{clock: source.clock, config: &Config{LocalAS: 65000},
				peers:               map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source},
				recentUpdates:       newRecentUpdateCache(100),
				orderedIngressSteps: []orderedIngressStep{{name: policyChainStepName, policyChain: true}},
				messageReceiver: &testDeliveryReceiver{consumerCount: 1, onReceived: func(_ plugin.PeerInfo, msg bgptypes.RawMessage) {
					delivered = append(delivered, bytes.Clone(msg.RawBytes))
				}}}
			body := mustHex(t, tc.body)
			wu := wireu.NewWireUpdate(body, 0)
			wu.SetSourceID(source.SourceID())
			r.notifyMessageReceiver(addr, msgtype.TypeUPDATE, body, wu, 0, rpc.DirectionReceived, BufHandle{ID: noPoolBufID, Buf: body}, nil, "", 0)
			ingress := make([][]byte, 0, len(tc.ingress))
			for _, want := range tc.ingress {
				ingress = append(ingress, mustHex(t, want))
			}
			if !slices.EqualFunc(delivered, ingress, bytes.Equal) {
				t.Fatalf("consumer received %x, want %s", delivered, tc.ingress)
			}
			destination := peerWithExportPolicy(t, "203.0.113.10", mustPolicy(t, nil, routepolicy.FinalReject))
			suppress, withdrawals, _ := r.exportFilterForBody(destination, body)
			if suppress || !bytes.Equal(withdrawals, mustHex(t, tc.want)) {
				t.Fatalf("API withdrawal suppressed=%v body=%x want=%s", suppress, withdrawals, tc.want)
			}
		})
	}
}

// TestPolicyFinalReloadRetainedRoutes uses live sessions and the registered
// receive store. The source sends once; final transitions and rollback must
// withdraw and restore its route without another source UPDATE or a reconnect.
// Both sessions are EBGP, so removing the export policy is a reject
// (RFC 8212 Section 3): removal withdraws a held route and restores none, and
// the source needs an explicit import policy for its route to be eligible.
func TestPolicyFinalReloadRetainedRoutes(t *testing.T) {
	settings := []*PeerSettings{lowLiveSettings("192.0.2.1", 65000, 65002), lowLiveSettings("192.0.2.2", 65000, 65003)}
	for _, setting := range settings {
		setting.RSClient = true
	}
	settings[0].ImportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	settings[1].ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peers := rsLiveRouter(t, settings...)
	source, target := peers[0], peers[1]
	session := target.peer.currentSession()
	prefix := netip.MustParsePrefix("10.17.0.0/24")
	attrs := firstASAttrs(4, 65002)
	ownershipLiveSend(t, source, nil, attrs, prefix)
	ownershipLiveThrough(t, target, prefix, attrs)
	previous := target.peer.hotSwappableSnapshot(hotSwappableSettings)
	next := target.peer.settingsSnapshot()
	next.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
	mustApplyHotSwappableSettings(t, target.peer, next, hotSwappableSettings)
	lowEventually(t, func() bool { _, held := ownershipLiveRead(t, target).routes[prefix]; return !held }, "final reject withdraws prior advertisement")
	absent := target.peer.settingsSnapshot()
	absent.ExportPolicy = filterapi.Policy{}
	mustApplyHotSwappableSettings(t, target.peer, absent, hotSwappableSettings)
	if _, held := ownershipLiveRead(t, target).routes[prefix]; held {
		t.Fatal("removing a reject export policy on EBGP re-advertised the route")
	}
	mustApplyHotSwappableSettings(t, target.peer, previous, hotSwappableSettings)
	ownershipLiveThrough(t, target, prefix, attrs)
	mustApplyHotSwappableSettings(t, target.peer, absent, hotSwappableSettings)
	lowEventually(t, func() bool { _, held := ownershipLiveRead(t, target).routes[prefix]; return !held }, "export policy removal on EBGP withdraws")
	mustApplyHotSwappableSettings(t, target.peer, next, hotSwappableSettings)
	if _, held := ownershipLiveRead(t, target).routes[prefix]; held {
		t.Fatal("reject after removal re-advertised the route")
	}
	mustApplyHotSwappableSettings(t, target.peer, previous, hotSwappableSettings)
	ownershipLiveThrough(t, target, prefix, attrs)
	if target.peer.currentSession() != session {
		t.Fatal("final-only reload replaced the session")
	}
	ownershipLiveEstablished(t, peers)
}

// TestPolicyFinalReloadStaticRoutes observes the normal originated writer on
// one connection, including restoration of a configured route after denial.
// The session is EBGP, so an absent export policy withholds originated routes
// too (RFC 8212 Section 3), from a denied state and from an advertised one.
func TestPolicyFinalReloadStaticRoutes(t *testing.T) {
	peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
	negotiateForwardTestFamilies(peer, family.IPv4Unicast)
	peer.settings.LocalAddress = netip.MustParseAddr("10.9.9.9")
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.17.1.0/24", "10.9.9.9")}
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peer.reactor = &Reactor{clock: clock.RealClock{},
		peers: map[netip.AddrPort]*Peer{peer.Settings().PeerKey(): peer}}
	session := peer.currentSession()
	session.adjOut = &peer.adjOut
	session.egressFinalAccepts = func(kind filterapi.ExportKind) bool {
		return peer.ExportPolicy().AcceptsExportAtEnd(peer.IsEBGP(), kind)
	}
	peer.runInitialSyncNow()
	assertHeld := func(want bool) {
		t.Helper()
		held := make(map[netip.Prefix]bool)
		for _, update := range recoveryWrittenUpdates(t, conn.written()) {
			for _, prefix := range ownershipLivePrefixes(t, update.WithdrawnRoutes) {
				delete(held, prefix)
			}
			for _, prefix := range ownershipLivePrefixes(t, update.NLRI) {
				held[prefix] = true
			}
		}
		for _, prefix := range []netip.Prefix{netip.MustParsePrefix("10.17.1.0/24"), netip.MustParsePrefix("0.0.0.0/0")} {
			if held[prefix] != want {
				t.Fatalf("wire holds %s=%v, want %v: %x", prefix, held[prefix], want, conn.written())
			}
		}
	}
	assertHeld(true)
	next := peer.settingsSnapshot()
	next.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
	mustApplyHotSwappableSettings(t, peer, next, hotSwappableSettings)
	assertHeld(false)
	absent := peer.settingsSnapshot()
	absent.ExportPolicy = filterapi.Policy{}
	mustApplyHotSwappableSettings(t, peer, absent, hotSwappableSettings)
	assertHeld(false)
	accept := peer.settingsSnapshot()
	accept.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	mustApplyHotSwappableSettings(t, peer, accept, hotSwappableSettings)
	assertHeld(true)
	mustApplyHotSwappableSettings(t, peer, absent, hotSwappableSettings)
	assertHeld(false)
	mustApplyHotSwappableSettings(t, peer, accept, hotSwappableSettings)
	assertHeld(true)
	if peer.currentSession() != session {
		t.Fatal("static final reload replaced the session")
	}
}

// TestPolicyFinalRejectLeavesNativeRSForPolicy requires the fast path to hand
// empty and inactive rejecting policies to the ordered policy-aware rail.
func TestPolicyFinalRejectLeavesNativeRSForPolicy(t *testing.T) {
	for _, refs := range [][]routepolicy.Ref{nil, {{Name: "test:off", Inactive: true}}} {
		ctx := bgpctx.EncodingContextForASN4(true)
		ctxID, _ := bgpctx.Registry.Register(ctx)
		source := makeRSPeer(t, "10.0.0.1", 65001, ctx, ctxID)
		destination := makeRSPeer(t, "10.0.0.2", 65002, ctx, ctxID)
		destination.settings.ExportPolicy = mustPolicy(t, refs, routepolicy.FinalReject)
		destination.refreshForwardFacts()
		update := &ReceivedUpdate{WireUpdate: wireu.NewWireUpdate(policyChainAdvertisingBody(), ctxID), SourcePeerIP: source.Settings().Address}
		r := &Reactor{peers: map[netip.AddrPort]*Peer{source.Settings().PeerKey(): source, destination.Settings().PeerKey(): destination}}
		wantTarget := fixtureForwardTarget(t, destination)
		skipped, dispatched := reactorForwardRS(r, update, 51, source.Settings().Address, source)
		if dispatched != 0 || len(skipped) != 1 || skipped[0] != wantTarget {
			t.Fatalf("final reject skipped=%v dispatched=%d", skipped, dispatched)
		}
	}
}

// TestPolicyFinalOnlyDecisionDoesNotAllocate protects the no-RPC/no-text path.
func TestPolicyFinalOnlyDecisionDoesNotAllocate(t *testing.T) {
	body := policyChainAdvertisingBody()
	update := testWireUpdate(body)
	policy := mustPolicy(t, nil, routepolicy.FinalReject)
	peer := peerWithExportPolicy(t, "192.0.2.1", policy)
	peer.settings.ImportPolicy = policy
	r := &Reactor{}
	allocations := testing.AllocsPerRun(100, func() {
		in := r.runIngressPolicyChain(peer, peer.Settings().Address, nil, update, body)
		out := r.runEgressPolicyChain(policy, "192.0.2.1", 65001, 65000, false, explicitExportTestSession(true), update)
		suppressed, _, _ := r.exportFilterForBody(peer, body)
		if in.accept || out.accept || out.failed || !suppressed {
			panic("final reject failed")
		}
	})
	if allocations != 0 {
		t.Fatalf("final-only decisions allocated %g times", allocations)
	}
}

// TestPolicyFinalWriterRejectsOldPrefilteredAnnouncement closes the race where
// an already-evaluated announcement reaches the writer after a policy swap.
func TestPolicyFinalWriterRejectsOldPrefilteredAnnouncement(t *testing.T) {
	r, _, destination, conn, _ := newSyncOrderRail(t)
	r.clock = clock.RealClock{}
	destination.testInitialSync().sendingInitialRoutes.Store(0)
	session := destination.currentSession()
	session.egressFinalAccepts = func(kind filterapi.ExportKind) bool {
		return destination.ExportPolicy().AcceptsExportAtEnd(destination.IsEBGP(), kind)
	}
	update, err := message.UnpackUpdate(syncOrderAnnounceBody)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.writeUpdatePreFiltered(update); err != nil {
		t.Fatal(err)
	}
	if err := session.flushWrites(); err != nil {
		t.Fatal(err)
	}
	before := len(conn.written())
	destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
	if err := session.writeUpdatePreFiltered(update); err != nil {
		t.Fatal(err)
	}
	if len(conn.written()) != before {
		t.Fatal("stale prefiltered announcement escaped final reject")
	}
	destination.refreshForwardFacts()
	batch := recoveryDepartureBatch(netip.Addr{}, 0, "192.0.2.0/24")
	api := &reactorAPIAdapter{r: r}
	if err := api.WithdrawNLRIBatch(t.Context(), selector.ParseDefault(destination.Settings().Address.String()), batch, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	written := recoveryWrittenUpdates(t, conn.written()[before:])
	if len(written) != 1 || !bytes.Equal(written[0].WithdrawnRoutes, syncOrderPrefixWire) {
		t.Fatalf("writer swallowed API withdrawal: %+v", written)
	}
}

// TestPolicyFinalRecoveryWithdrawsAfterDeniedSurvivor observes the actual
// recovery writer: final rejection is a candidate rejection, not a failed guard
// that leaves the old source's advertisement in place.
func TestPolicyFinalRecoveryWithdrawsAfterDeniedSurvivor(t *testing.T) {
	cases := []struct {
		name string
		refs []routepolicy.Ref
	}{
		{name: "final-reject", refs: nil},
		{name: "inactive-ref-then-final-reject", refs: []routepolicy.Ref{{Name: "test:off", Inactive: true}}},
	}
	// Each pass runs as a subtest so the plugin server recoveryOwnerStart
	// starts is stopped by that subtest's cleanup before the next pass starts
	// its own: two live bgp-rs instances collide in the process-global pipe
	// filter registry.
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, source, destination, conn, ctxID := newSyncOrderRail(t)
			r.clock = clock.RealClock{}
			source.recvCtxID = ctxID
			originalSource := captureRecoveryFixtureOrigin(t, source, source.currentSession(), ctxID)
			destination.testInitialSync().sendingInitialRoutes.Store(0)
			destination.session.setSendCtxID(ctxID)
			destination.session.onMessageReceived = r.capturedMessageReceiver
			destination.settings.ExportPolicy = setExportNextHopUnchanged(destination.settings.ExportPolicy)
			destination.refreshForwardFacts()
			failed := recoveryAdvertiseFailed(t, r, destination, syncOrderAnnounceBody)
			before := len(conn.written())
			recoveryOwnerStart(t, r, destination)
			destination.settings.ExportPolicy = mustPolicy(t, tc.refs, routepolicy.FinalReject)
			destination.refreshForwardFacts()
			r.orderedEgressSteps = buildOrderedEgressSteps()
			stored := storedIPv4Route(source.Settings().Address.String())
			stored.SourcePolicyEpoch = source.sourcePolicyEpoch.Load()
			original := mustHex(t, stored.AttrHex)
			owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
				return recoverySurvivorAnswer(request, syncOrderPrefixWire, ribevents.RecoveryRoute{Source: originalSource.address, SourceOwner: originalSource.owner, SourceReceipt: originalSource.receipt, SourcePolicyEpoch: source.sourcePolicyEpoch.Load(),
					NLRI: syncOrderPrefixWire, Attributes: original, NextHop: []byte{1, 1, 1, 1}, MessageID: 81}), nil
			})
			t.Cleanup(owner.Close)
			if err := recoveryDepart(t, r, destination, failed.Settings().Address, failed.sourceOwner, "192.0.2.0/24"); err != nil {
				t.Fatal(err)
			}
			written := recoveryWrittenUpdates(t, conn.written()[before:])
			if len(written) != 1 || len(written[0].NLRI) != 0 || !bytes.Equal(written[0].WithdrawnRoutes, syncOrderPrefixWire) {
				t.Fatalf("final reject failed to retire old advertisement: %+v", written)
			}
			owner.Close()
			r.fwdPool.Stop()
		})
	}
}

// TestPolicyFinalReloadStoreSelfReplay preserves the receive store's existing
// per-peer fallback when no exclusive replay claimant is attached to that peer.
// Both sessions are EBGP, so the source carries an explicit import policy and
// the restoring transition is to an explicit accept: an absent export policy
// would reject (RFC 8212 Section 3) and replay nothing.
func TestPolicyFinalReloadStoreSelfReplay(t *testing.T) {
	settings := []*PeerSettings{lowLiveSettings("192.0.2.1", 65000, 65002), lowLiveSettings("192.0.2.2", 65000, 65003)}
	for _, setting := range settings {
		setting.RSClient = true
	}
	settings[0].ImportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	settings[1].ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	peers := rsLiveRouter(t, settings...)
	source, destination := peers[0], peers[1]
	prefix := netip.MustParsePrefix("10.17.2.0/24")
	attrs := firstASAttrs(4, 65002)
	ownershipLiveSend(t, source, nil, attrs, prefix)
	ownershipLiveThrough(t, destination, prefix, attrs)
	next := destination.peer.settingsSnapshot()
	next.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
	mustApplyHotSwappableSettings(t, destination.peer, next, hotSwappableSettings)
	lowEventually(t, func() bool { _, held := ownershipLiveRead(t, destination).routes[prefix]; return !held }, "self-replay setup withdrawal")
	next = destination.peer.settingsSnapshot()
	next.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
	bus := testBusBoth("bgp-adj-rib-in", []string{"update-received", "state"}, []string{"update"})
	next.Bus = bus
	// A bus filter with a receive (endpoint-send) grant is not hot-swappable. Install the intended
	// receive-store-only graph explicitly before exercising policy restoration.
	destination.peer.writeBus(destination.peer.reactor, bus)
	mustApplyHotSwappableSettings(t, destination.peer, next, hotSwappableSettings)
	ownershipLiveThrough(t, destination, prefix, attrs)
	if owner := destination.peer.policyReplayOwner(); owner != plugin.SenderOf(keytest.Default("bgp-adj-rib-in")) {
		t.Fatalf("self-replay used the wrong owner: %+v", owner)
	}
}
