// Design: docs/architecture/bgp/structural-forwarding.md -- source-owned forwarding.
// Related: forward_withdrawal_ownership_test.go -- actual writer and wire history.
package reactor

import (
	"encoding/binary"
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRSWithdrawalOwnershipSentReplay preserves forwarded ownership across an
// actual sent-route refresh: the original source can still withdraw afterward.
func TestRSWithdrawalOwnershipSentReplay(t *testing.T) {
	f := ownershipRailNew(t, nil)
	f.r.config = &Config{LocalAS: 65000}
	body := ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 11) // RFC 4271 Section 4.3.
	f.send(t, "cached", f.source, f.ctxID, body)
	f.await(t, 11, syncOrderPrefixWire)
	batch := ownershipReplayBatch(t, f, body)
	api := &reactorAPIAdapter{r: f.r}
	sel := selector.ParseDefault(f.destination.Settings().Address.String())
	if err := api.AnnounceNLRIBatch(t.Context(), sel, batch, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	f.marker(t, "cached", 80)
	f.assertHistory(t, []byte{11, 11}, 0)
	f.send(t, "cached", f.source, f.ctxID, syncOrderWithdrawBody)
	f.marker(t, "cached", 81)
	f.assertHistory(t, []byte{11, 11}, 1)
}

// TestRSWithdrawalOwnershipStaleSentWork sends old captured replay and cleanup
// after a fresh advertisement. It covers another source and a newer revision
// from the SAME source; neither automatic operation can overwrite the winner.
func TestRSWithdrawalOwnershipStaleSentWork(t *testing.T) {
	for _, replacement := range []string{"other-source", "same-source"} {
		t.Run(replacement, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			f.r.config = &Config{LocalAS: 65000}
			body := ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 21) // RFC 4271 Section 4.3.
			f.send(t, "cached", f.source, f.ctxID, body)
			f.await(t, 21, syncOrderPrefixWire)
			stale := ownershipReplayBatch(t, f, body)
			source := f.other
			if replacement == "same-source" {
				source = f.source
			}
			newBody := ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 22) // RFC 4271 Section 4.3.
			f.send(t, "cached", source, f.ctxID, newBody)
			f.await(t, 22, syncOrderPrefixWire)
			current := ownershipReplayBatch(t, f, newBody)
			api := &reactorAPIAdapter{r: f.r}
			sel := selector.ParseDefault(f.destination.Settings().Address.String())
			if err := api.AnnounceNLRIBatch(t.Context(), sel, stale, plugin.OperatorSender()); err != nil {
				t.Fatal(err)
			}
			if err := api.WithdrawNLRIBatch(t.Context(), sel, stale, plugin.OperatorSender()); err != nil {
				t.Fatal(err)
			}
			f.marker(t, "cached", 82)
			f.assertHistory(t, []byte{21, 22}, 0)
			if err := api.WithdrawNLRIBatch(t.Context(), sel, current, plugin.OperatorSender()); err != nil {
				t.Fatal(err)
			}
			f.marker(t, "cached", 83)
			f.assertHistory(t, []byte{21, 22}, 1)
		})
	}
}

// TestRSWithdrawalOwnershipStoredReplay reaches the public stored-route relay,
// then withdraws its retained source while another source owns the destination.
func TestRSWithdrawalOwnershipStoredReplay(t *testing.T) {
	f := ownershipRailNew(t, nil)
	f.r.clock = clock.RealClock{}
	f.source.recvCtxID = f.ctxID
	body := ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 31) // RFC 4271 Section 4.3.
	parsed, err := message.UnpackUpdate(body)
	if err != nil {
		t.Fatal(err)
	}
	_, _, nextHop, found := attribute.AttrFind(parsed.PathAttributes, attribute.AttrNextHop)
	if !found {
		t.Fatal("stored announcement has no next hop")
	}
	// AdjRIBInManager.buildReplayRoutes carries the retained next hop separately,
	// even when the immutable attributes also include legacy NEXT_HOP.
	stored := rpc.StoredRoute{SourcePeer: f.source.Settings().Address.String(), SourcePolicyEpoch: f.source.sourcePolicyEpoch.Load(), Family: family.IPv4Unicast.String(),
		AttrHex: hex.EncodeToString(parsed.PathAttributes), NLRIHex: hex.EncodeToString(syncOrderPrefixWire),
		NextHopHex: hex.EncodeToString(nextHop), MsgID: nextMsgID(), NLRIFraming: rpc.NLRIFramingPrefixOnly}
	api := &reactorAPIAdapter{r: f.r}
	if err := api.RelayStoredRoute(f.destination.Settings().Address, []rpc.StoredRoute{stored}, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	f.await(t, 31, syncOrderPrefixWire)
	f.send(t, "cached", f.other, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 32)) // RFC 4271 Section 4.3.
	f.await(t, 32, syncOrderPrefixWire)
	stored.Withdraw, stored.AttrHex = true, ""
	if err := api.RelayStoredRoute(f.destination.Settings().Address, []rpc.StoredRoute{stored}, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	f.marker(t, "cached", 84)
	f.assertHistory(t, []byte{31, 32}, 0)
	f.send(t, "cached", f.other, f.ctxID, syncOrderWithdrawBody)
	f.marker(t, "cached", 85)
	f.assertHistory(t, []byte{31, 32}, 1)
}

// TestRSWithdrawalOwnershipCollapsedMixed preserves individual ingress paths
// when two announcements in ONE body collapse into one slot. A mixed stale
// withdrawal and fresh sibling then survives normalization into separate UPDATEs.
func TestRSWithdrawalOwnershipCollapsedMixed(t *testing.T) {
	for _, rail := range []string{"cached", "direct", "pool-fallback"} {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
			ctxID, err := bgpctx.Registry.Register(ctx)
			if err != nil {
				t.Fatal(err)
			}
			// RFC 7911 Section 3: distinct received identifiers precede each NLRI.
			paths := append(pathsLimitNLRI(1, syncOrderPrefix), pathsLimitNLRI(2, syncOrderPrefix)...)
			body := ownershipRailBody(family.IPv4Unicast, false, paths, 41) // RFC 4271 Section 4.3.
			f.send(t, rail, f.source, ctxID, body)
			f.await(t, 41, syncOrderPrefixWire)
			sibling := []byte{24, 203, 0, 113}
			body = ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(3, "203.0.113.0/24"), 42) // RFC 7911 Section 3.
			mixed, err := message.UnpackUpdate(body)
			if err != nil {
				t.Fatal(err)
			}
			mixed.WithdrawnRoutes = pathsLimitNLRI(1, syncOrderPrefix)
			f.send(t, rail, f.source, ctxID, fwdPackUpdateBody(mixed)) // RFC 4271 Section 4.3.
			f.await(t, 42, sibling)
			f.assertHistory(t, []byte{41, 41}, 0)
			f.send(t, rail, f.source, ctxID, ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(2, syncOrderPrefix), 0)) // RFC 7911 Section 5.
			f.markerWithContext(t, rail, ctxID, 86)
			f.assertHistory(t, []byte{41, 41}, 1)
		})
	}
}

// ownershipReplayBatch carries the same immutable sent attributes and the
// actual writer receipt, without querying or seeding production ownership.
func ownershipReplayBatch(t *testing.T, f *ownershipRailFixture, body []byte) bgptypes.NLRIBatch {
	t.Helper()
	parsed, err := message.UnpackUpdate(body) // RFC 4271 Section 4.3.
	if err != nil {
		t.Fatal(err)
	}
	batch := adjOutBatch(syncOrderPrefix, "10.0.0.1")
	batch.Wire = attribute.NewAttributesWire(parsed.PathAttributes, f.ctxID)
	batch.Replay = bgptypes.ReplayRefresh
	session := f.destination.currentSession()
	session.writeMu.Lock()
	batch.SentOwnerMessage = session.sentReceipt.MessageID()
	session.writeMu.Unlock()
	if batch.SentOwnerMessage == 0 {
		t.Fatal("successful actual-wire announcement has no sent receipt")
	}
	// The epoch the sent event reported for this receipt, the owner's
	// original admission, which bgp-rib stores and re-sends with it
	// (sentOwnerCurrent).
	f.destination.adjOut.mu.Lock()
	for _, entry := range f.destination.adjOut.routes {
		if entry.revision == batch.SentOwnerMessage {
			batch.SourcePolicyEpoch = entry.owner.policyEpoch
		}
	}
	f.destination.adjOut.mu.Unlock()
	return batch
}

// TestRSWithdrawalOwnershipMixedSynthesizedIntent proves that denial of an
// announcement cannot turn an original received withdrawal into synthesis.
// Path 2 of 203.0.113.0/24 is first advertised to the destination, so the
// policy-denied replacement owes it exactly one synthesized withdrawal, while
// the received withdrawn sibling, a path the source never owned there, is not
// written (RFC 4271 Section 3.1).
func TestRSWithdrawalOwnershipMixedSynthesizedIntent(t *testing.T) {
	for _, rail := range []string{"cached", "direct", "pool-fallback"} {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			f.send(t, rail, f.other, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 51)) // RFC 4271 Section 4.3.
			f.await(t, 51, syncOrderPrefixWire)
			ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
			ctxID, err := bgpctx.Registry.Register(ctx)
			if err != nil {
				t.Fatal(err)
			}
			subject := []byte{24, 203, 0, 113}
			// RFC 4271 Section 3.1: only a previously advertised route is
			// withdrawn, so the destination is first advertised path 2.
			f.send(t, rail, f.source, ctxID, ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(2, "203.0.113.0/24"), 53)) // RFC 7911 Section 3.
			f.await(t, 53, subject)
			body := ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(2, "203.0.113.0/24"), 52) // RFC 7911 Section 3.
			mixed, err := message.UnpackUpdate(body)
			if err != nil {
				t.Fatal(err)
			}
			mixed.WithdrawnRoutes = pathsLimitNLRI(1, syncOrderPrefix)
			// For this one UPDATE the destination's export chain holds a
			// filter that answers withdraw, which both rails run; the
			// destination's own chain comes back after it.
			ownExport, ownSteps := f.destination.settings.ExportPolicy, f.r.orderedEgressSteps
			f.r.filterTransportSeam = &externalTransport{reads: []string{"prefix"}, reply: rpc.FilterUpdateOutput{Action: rpc.FilterWithdraw}}
			f.r.orderedEgressSteps = buildOrderedEgressSteps()
			f.destination.settings.ExportPolicy = probeExportChain(t)
			f.destination.refreshForwardFacts()
			f.send(t, rail, f.source, ctxID, fwdPackUpdateBody(mixed)) // RFC 4271 Section 4.3.
			f.destination.settings.ExportPolicy, f.r.orderedEgressSteps, f.r.filterTransportSeam = ownExport, ownSteps, nil
			f.destination.refreshForwardFacts()
			f.markerWithContext(t, rail, ctxID, 87)
			f.assertHistory(t, []byte{51}, 0)
			announcements, withdrawals := 0, 0
			for _, event := range ownershipRailRead(t, f.conn.written(), f.destination.sendCtx.Load()) { // RFC 4271 Section 4.3.
				if event.family != family.IPv4Unicast || event.key != string(subject) {
					continue
				}
				if !event.withdraw {
					if event.origin != 53 || withdrawals != 0 {
						t.Fatalf("policy-denied announcement escaped on the wire (origin %d)", event.origin)
					}
					announcements++
					continue
				}
				withdrawals++
			}
			if announcements != 1 {
				t.Fatalf("advertisements of the subject = %d, want exactly the first one", announcements)
			}
			if withdrawals != 1 {
				t.Fatalf("synthesized withdrawals = %d, want exactly one for the advertised path", withdrawals)
			}
		})
	}
}

// TestRSWithdrawalOwnershipUnknownPathIDsDoNotAllocate checks both observable
// refusal and bounded allocator state for unknown received ADD-PATH withdrawals.
func TestRSWithdrawalOwnershipUnknownPathIDsDoNotAllocate(t *testing.T) {
	// Registered IDs are reused by address and can overlap literal SourceIDs
	// in other fixtures. Isolate the allocator rather than deleting preexisting
	// mappings before the zero-state assertion. Restore it after every worker,
	// recipient slot and cache entry belonging to this fixture is released.
	saved := fwdPathIDs
	fwdPathIDs = newFwdPathIDTable()
	t.Cleanup(func() {
		fwdPathIDs.mu.RLock()
		remaining := len(fwdPathIDs.used)
		mappings := len(fwdPathIDs.bySource) + len(fwdPathIDs.byPath)
		fwdPathIDs.mu.RUnlock()
		fwdPathIDs = saved
		if remaining != 0 || mappings != 0 {
			t.Errorf("unknown-withdrawal fixture left %d identifier reservations and %d source mapping tables", remaining, mappings)
		}
	})
	source := NewPeer(&PeerSettings{
		Connection: ConnectionBoth,
		Address:    netip.MustParseAddr("198.18.0.88"),
		LocalAS:    65000,
		PeerAS:     65001,
		RouterID:   0x01020358,
	})
	t.Cleanup(func() {
		fwdPathIDs.releaseSource(fwdPathSource{sourceID: source.SourceID(), peerOwner: source.sourceOwner})
	})
	fwdPathIDs.mu.RLock()
	initial := len(fwdPathIDs.byPath[fwdPathSource{sourceID: source.SourceID(), peerOwner: source.sourceOwner}]) + len(fwdPathIDs.bySource[fwdPathSource{sourceID: source.SourceID(), peerOwner: source.sourceOwner}])
	fwdPathIDs.mu.RUnlock()
	if initial != 0 {
		t.Fatalf("isolated source starts with %d path-ID mappings", initial)
	}
	f := ownershipRailNew(t, nil)
	t.Cleanup(func() {
		f.r.fwdPool.Stop()
		f.destination.adjOut.reset()
		fwdPathIDs.releaseSource(fwdPathSource{sourceID: f.source.SourceID(), peerOwner: f.source.sourceOwner})
		fwdPathIDs.releaseSource(fwdPathSource{sourceID: f.other.SourceID(), peerOwner: f.other.sourceOwner})
	})
	ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
	ctxID, err := bgpctx.Registry.Register(ctx)
	if err != nil {
		t.Fatal(err)
	}
	source.state.Store(int32(PeerStateEstablished))
	source.negotiated.Store(f.source.negotiated.Load())
	source.recvCtxID = ctxID
	source.sendCtx.Store(f.source.sendCtx.Load())
	source.sendCtxID = f.ctxID
	source.session = source.newSession()
	source.session.setSendCtxID(f.ctxID)
	source.session.setRecvCtxID(ctxID)
	source.refreshForwardFacts()
	f.r.peers[source.Settings().PeerKey()] = source
	f.destination.sendCtx.Store(ctx)
	f.destination.sendCtxID = ctxID
	f.destination.session.setSendCtxID(ctxID)
	f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
	f.destination.refreshForwardFacts()
	for id := range uint32(32) {
		body := ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(id, syncOrderPrefix), 0) // RFC 7911 Sections 3 and 5.
		f.send(t, "cached", source, ctxID, body)
	}
	// Keep one full withdrawal batch alive beyond the writer fence. Allocation
	// followed by cache-eviction cleanup must not satisfy the zero-state check.
	var withdrawn []byte
	for id := range uint32(200) {
		// RFC 7911 Section 3.
		withdrawn = append(withdrawn, pathsLimitNLRI(1_000_000+id, syncOrderPrefix)...)
	}
	// RFC 4271 Section 4.3 and RFC 7911 Sections 3 and 5.
	body := ownershipRailBody(family.IPv4Unicast, true, withdrawn, 0)
	update := f.publish(t, source, ctxID, body)
	batchID := update.WireUpdate.MessageID()
	f.r.recentUpdates.retainN(batchID, 1)
	defer f.r.recentUpdates.Release(batchID)
	api := &reactorAPIAdapter{r: f.r}
	if err := api.ForwardUpdatesDirect([]uint64{batchID}, []netip.AddrPort{f.destination.Settings().PeerKey()}, "route-server", plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	// The existing source supplies the writer fence without legitimately
	// allocating an unframed identifier for the source under measurement.
	f.marker(t, "cached", 88)
	for _, event := range ownershipRailRead(t, f.conn.written(), ctx) { // RFC 4271 Section 4.3.
		if event.withdraw {
			t.Fatal("unknown received path withdrawal reached the wire")
		}
	}
	if !f.r.recentUpdates.Contains(batchID) {
		t.Fatal("the 200-ID UPDATE was evicted before the allocation assertion")
	}
	fwdPathIDs.mu.RLock()
	allocated := len(fwdPathIDs.byPath[fwdPathSource{sourceID: source.SourceID(), peerOwner: source.sourceOwner}]) + len(fwdPathIDs.bySource[fwdPathSource{sourceID: source.SourceID(), peerOwner: source.sourceOwner}])
	fwdPathIDs.mu.RUnlock()
	if allocated != 0 {
		t.Fatalf("unknown withdrawals retained %d path-ID mappings", allocated)
	}
}

// unknownWithdrawalRails are the two forward rails that reach the real Session
// writer: the cached API rail and the route-server fast rail.
var unknownWithdrawalRails = []string{"cached", "direct"}

// unknownWithdrawalSend forwards one source UPDATE on rail and returns the
// destination's whole decoded wire history.
func unknownWithdrawalSend(t *testing.T, f *ownershipRailFixture, rail string, body []byte) []ownershipRailEvent {
	t.Helper()
	f.send(t, rail, f.source, f.ctxID, body)
	return recipientIdentityDrain(t, f)
}

// unknownWithdrawalMixedBody builds one ADD-PATH IPv4 UPDATE that withdraws
// one path and announces another.
// RFC 4271 Section 4.3 body offsets: [0:2] withdrawn length, [2:2+W]
// withdrawn, then the announcement's attribute length, attributes and NLRI.
func unknownWithdrawalMixedBody(withdrawn, announced []byte, origin byte) []byte {
	announce := ownershipRailBody(family.IPv4Unicast, false, announced, origin)
	body := binary.BigEndian.AppendUint16(nil, uint16(len(withdrawn)))
	body = append(body, withdrawn...)
	return append(body, announce[2:]...)
}

// unknownWithdrawalSetNext moves the isolated allocator's counter.
func unknownWithdrawalSetNext(next uint32) {
	fwdPathIDs.mu.Lock()
	fwdPathIDs.next = next
	fwdPathIDs.mu.Unlock()
}

// TestRSWithdrawalOwnershipUnknownPairBesideAnnouncement forwards one UPDATE
// that withdraws a pair ze never mapped and reannounces another path of the
// same prefix, through the real Session writer on both rails.
//
// VALIDATES: the reannouncement leaves under its own identifier, the unknown
// withdrawal never reaches the wire, and the announced path's slot survives.
// PREVENTS: the unknown withdrawal taking the identifier 0 that the first mint
// also gave the announcement; the splitter then dropped it as the same pair,
// provenance kept it, and the shortfall guard refused the whole forward.
func TestRSWithdrawalOwnershipUnknownPairBesideAnnouncement(t *testing.T) {
	for _, rail := range unknownWithdrawalRails {
		t.Run(rail, func(t *testing.T) {
			f := recipientIdentityRail(t, nil)
			held := unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(8, syncOrderPrefix), 61))
			if len(held) != 1 || held[0].withdraw {
				t.Fatalf("initial advertisement = %+v", held)
			}
			mixed := unknownWithdrawalMixedBody(pathsLimitNLRI(7, syncOrderPrefix), pathsLimitNLRI(8, syncOrderPrefix), 62)
			events := unknownWithdrawalSend(t, f, rail, mixed)
			if len(events) != 2 || events[1].withdraw || events[1].path != held[0].path || events[1].origin != 62 {
				t.Fatalf("mixed UPDATE = %+v; want only the reannouncement under %d", events, held[0].path)
			}
			events = unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(8, syncOrderPrefix), 0))
			if len(events) != 3 || !events[2].withdraw || events[2].path != held[0].path {
				t.Fatalf("the announced path's slot did not survive the unknown withdrawal: %+v", events)
			}
		})
	}
}

// TestRSWithdrawalOwnershipEvictedPairBesideAnnouncement withdraws a path the
// recipient still holds after its source mapping was evicted, in the same
// UPDATE as a new path of the prefix, through the real Session writer.
//
// VALIDATES: the withdrawal leaves under the recipient's identifier, resolved
// from its ingress index, beside the announcement under a fresh identifier.
// PREVENTS: the allocator issuing the announcement the placeholder value an
// unknown withdrawal carries, so the splitter dropped the withdrawal and the
// recipient kept a stale path.
func TestRSWithdrawalOwnershipEvictedPairBesideAnnouncement(t *testing.T) {
	for _, rail := range unknownWithdrawalRails {
		t.Run(rail, func(t *testing.T) {
			f := recipientIdentityRail(t, nil)
			// The held path takes an identifier other than the first one issued,
			// so the counter can come back around to the placeholder value below.
			unknownWithdrawalSetNext(5)
			held := unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(7, syncOrderPrefix), 63))
			if len(held) != 1 || held[0].withdraw || held[0].path != 5 {
				t.Fatalf("initial advertisement = %+v", held)
			}
			recipientIdentityEvict(t, f, f.source, 7)
			unknownWithdrawalSetNext(fwdPathIDUnassigned)
			mixed := unknownWithdrawalMixedBody(pathsLimitNLRI(7, syncOrderPrefix), pathsLimitNLRI(8, syncOrderPrefix), 64)
			events := unknownWithdrawalSend(t, f, rail, mixed)
			if len(events) != 3 {
				t.Fatalf("mixed UPDATE = %+v; want the withdrawal and the announcement", events)
			}
			var withdrawn, announced []ownershipRailEvent
			for _, event := range events[1:] {
				if event.withdraw {
					withdrawn = append(withdrawn, event)
					continue
				}
				announced = append(announced, event)
			}
			if len(withdrawn) != 1 || withdrawn[0].path != held[0].path {
				t.Fatalf("evicted pair's withdrawal = %+v; want it under the recipient's %d", withdrawn, held[0].path)
			}
			if len(announced) != 1 || announced[0].origin != 64 {
				t.Fatalf("announcement = %+v; want the new path", announced)
			}
			if announced[0].path == held[0].path || announced[0].path == fwdPathIDUnassigned {
				t.Fatalf("announcement took identifier %d; want neither the held %d nor the placeholder", announced[0].path, held[0].path)
			}
		})
	}
}

// TestRSWithdrawalOwnershipUnknownWithdrawalOnly forwards a withdrawal-only
// UPDATE of a pair ze never mapped while the recipient holds another path of
// the same prefix.
//
// VALIDATES: nothing reaches the wire, and the held path stays withdrawable
// under its own identifier.
// PREVENTS: the placeholder identifier reaching the writer as a real slot.
func TestRSWithdrawalOwnershipUnknownWithdrawalOnly(t *testing.T) {
	for _, rail := range unknownWithdrawalRails {
		t.Run(rail, func(t *testing.T) {
			f := recipientIdentityRail(t, nil)
			held := unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(8, syncOrderPrefix), 65))
			if len(held) != 1 || held[0].withdraw {
				t.Fatalf("initial advertisement = %+v", held)
			}
			events := unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(7, syncOrderPrefix), 0))
			if len(events) != 1 {
				t.Fatalf("unknown withdrawal reached the wire: %+v", events)
			}
			events = unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(8, syncOrderPrefix), 0))
			if len(events) != 2 || !events[1].withdraw || events[1].path != held[0].path {
				t.Fatalf("the held path's slot did not survive the unknown withdrawal: %+v", events)
			}
		})
	}
}

// TestRSWithdrawalOwnershipUnknownWithdrawalSparesLocalZero holds a local path
// explicitly numbered 0, the value an unknown forwarded withdrawal carries
// before the writer.
//
// VALIDATES: the forwarded unknown withdrawal leaves the local path alone, and
// the local owner still withdraws its own identifier 0.
// PREVENTS: the writer guard for the placeholder refusing local or API id 0,
// or the placeholder removing the local path that shares its value.
func TestRSWithdrawalOwnershipUnknownWithdrawalSparesLocalZero(t *testing.T) {
	for _, rail := range unknownWithdrawalRails {
		t.Run(rail, func(t *testing.T) {
			f := recipientIdentityRail(t, nil)
			local := ownershipRailBody(family.IPv4Unicast, false, pathsLimitNLRI(0, syncOrderPrefix), 66)
			if err := f.destination.session.SendUpdate(ownershipWriterUpdate(t, local)); err != nil {
				t.Fatal(err)
			}
			events := recipientIdentityDrain(t, f)
			if len(events) != 1 || events[0].withdraw || events[0].path != 0 {
				t.Fatalf("local identifier-zero advertisement = %+v", events)
			}
			events = unknownWithdrawalSend(t, f, rail,
				ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(7, syncOrderPrefix), 0))
			if len(events) != 1 {
				t.Fatalf("unknown forwarded withdrawal reached the wire: %+v", events)
			}
			localWithdrawal := ownershipRailBody(family.IPv4Unicast, true, pathsLimitNLRI(0, syncOrderPrefix), 0)
			if err := f.destination.session.SendUpdate(ownershipWriterUpdate(t, localWithdrawal)); err != nil {
				t.Fatal(err)
			}
			events = recipientIdentityDrain(t, f)
			if len(events) != 2 || !events[1].withdraw || events[1].path != 0 {
				t.Fatalf("local identifier-zero withdrawal = %+v", events)
			}
		})
	}
}

// TestFwdPathIDMintSkipsUnassigned checks the allocator on a fresh table and
// across wrap.
//
// VALIDATES: mintLocked never issues fwdPathIDUnassigned; the first identifier
// is 1, and wrap skips 0 and the live 1.
// PREVENTS: a live outgoing identifier equal to an unknown withdrawal's
// placeholder.
func TestFwdPathIDMintSkipsUnassigned(t *testing.T) {
	table := newFwdPathIDTable()
	first := table.reserve()
	if first != 1 {
		t.Fatalf("fresh table issued %d; want 1", first)
	}
	unframed := table.generate(fwdPathOrigin{source: fwdPathSource{sourceID: 9, peerOwner: 10}, connectionID: 41, messageID: 1}, 0)
	if unframed == fwdPathIDUnassigned {
		t.Fatal("an unframed source was issued the reserved identifier")
	}
	table.mu.Lock()
	table.next = ^uint32(0)
	table.mu.Unlock()
	last := table.reserve()
	if last != ^uint32(0) {
		t.Fatalf("counter before wrap issued %d; want the maximum", last)
	}
	wrapped := table.reserve()
	if wrapped == fwdPathIDUnassigned || wrapped == first || wrapped == unframed {
		t.Fatalf("wrap issued %d; want neither the reserved 0 nor a live identifier (%d, %d)", wrapped, first, unframed)
	}
	for _, id := range []uint32{first, last, wrapped} {
		table.release(id)
	}
	table.releaseSource(fwdPathSource{sourceID: 9, peerOwner: 10})
	if len(table.used) != 0 {
		t.Fatalf("released identifiers left %d reservations", len(table.used))
	}
}

// TestFwdPathIDLookupReportsUnknown checks the withdrawal lookups the two
// rewriters read.
//
// VALIDATES: lookupPath and both memo answers report ok=false for a path with
// no source mapping, and answer the mapped identifier once one exists.
// PREVENTS: a lookup miss answering 0 as though it were an identifier.
func TestFwdPathIDLookupReportsUnknown(t *testing.T) {
	saved := fwdPathIDs
	fwdPathIDs = newFwdPathIDTable()
	t.Cleanup(func() { fwdPathIDs = saved })
	src := fwdPathSource{sourceID: 9, peerOwner: 10}
	origin := fwdPathOrigin{source: src, connectionID: 41, messageID: 1}
	raw := pathsLimitNLRI(7, syncOrderPrefix)[4:]
	var key fwdPathKey
	var scratch [64]byte
	if err := fwdPathKeyFor(&key, family.IPv4Unicast, 7, raw, false, scratch[:]); err != nil {
		t.Fatal(err)
	}
	if id, ok := fwdPathIDs.lookupPath(src, &key); ok {
		t.Fatalf("unmapped path answered identifier %d", id)
	}
	memo := fwdPathIDMemo{origin: origin}
	if id, ok, err := memo.framed(family.IPv4Unicast, 7, raw, true); err != nil || ok {
		t.Fatalf("framed unknown withdrawal = %d, %v, %v; want ok=false", id, ok, err)
	}
	if id, ok := memo.unframed(true); ok {
		t.Fatalf("unframed unknown withdrawal answered identifier %d", id)
	}
	minted := fwdPathIDs.generatePath(origin, &key)
	if id, ok := fwdPathIDs.lookupPath(src, &key); !ok || id != minted {
		t.Fatalf("mapped path = %d, %v; want %d", id, ok, minted)
	}
	generated, ok := memo.unframed(false)
	if !ok {
		t.Fatal("an unframed announcement must always answer")
	}
	again := fwdPathIDMemo{origin: origin}
	if id, ok := again.unframed(true); !ok || id != generated {
		t.Fatalf("mapped unframed withdrawal = %d, %v; want %d", id, ok, generated)
	}
	fwdPathIDs.releaseSource(src)
}

// TestRSWithdrawalOwnershipInitialExpiryOrdering restores actual sent history
// on a new Session while an already-captured expiry is waiting behind the
// initial fence. It must restore first, then withdraw, never resurrect afterward.
func TestRSWithdrawalOwnershipInitialExpiryOrdering(t *testing.T) {
	f := ownershipRailNew(t, nil)
	f.r.config = &Config{LocalAS: 65000}
	body := ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 61) // RFC 4271 Section 4.3.
	f.send(t, "cached", f.source, f.ctxID, body)
	f.await(t, 61, syncOrderPrefixWire)
	history := ownershipReplayBatch(t, f, body)
	// bgp-rib's replay names the received revision it restates
	// (initial-source-message): the forward installed it in the entry.
	forwarded, held := adjOutTestEntry(f.destination)
	if !held || forwarded.owner.message == 0 {
		t.Fatal("the forward installed no received message ID")
	}
	history.InitialSourceMessage = forwarded.owner.message
	old := f.destination.currentSession()
	if err := old.teardownAutomatic(message.NotifyCeaseOutOfResources, "test reconnect"); err != nil {
		t.Fatal(err)
	}
	next, conn := newSyncOrderDest(t, f.destination.sendCtx.Load(), f.destination.sendCtxID)
	f.destination.setState(PeerStateStopped)
	f.source.setState(PeerStateStopped) // The exact original source is GR-retained.
	f.destination.mu.Lock()
	f.destination.session = next.session
	f.destination.mu.Unlock()
	f.destination.setState(PeerStateEstablished)
	f.destination.testInitialSync().sendingInitialRoutes.Store(0)
	f.destination.testInitialSync().initialSyncEOROwed.Store(true)
	f.conn = conn
	f.destination.resetAPISync([]string{"rib-history"})
	raiseTestReplayFence(f.destination, "rib-history")
	api := &reactorAPIAdapter{r: f.r}
	sel := selector.ParseDefault(f.destination.Settings().Address.String())
	if err := api.WithdrawNLRIBatch(t.Context(), sel, history, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	if !f.destination.forwardOrderHold(false) {
		t.Fatal("captured expiry did not remain behind the initial replay fence")
	}
	if len(parseWireUpdates(t, conn.written())) != 0 {
		t.Fatal("expiry wrote before initial replay")
	}
	history.InitialReplay = next.session.initialReplay.Load()
	history.InitialSourcePeer = f.source.Settings().Address.String()
	history.InitialSourceID = uint32(f.source.SourceID())
	history.InitialSourceOwner = f.source.sourceOwner
	history.SourcePolicyEpoch = f.source.sourcePolicyEpoch.Load()
	if err := api.AnnounceNLRIBatch(t.Context(), sel, history, plugin.OperatorSender()); err != nil {
		t.Fatal(err)
	}
	if err := f.destination.SignalAPIReady(plugin.SenderOf(keytest.Default("rib-history")), history.InitialReplay); err != nil {
		t.Fatal(err)
	}
	if f.destination.forwardOrderHold(false) {
		t.Fatal("matching initial replay completion did not release queued expiry")
	}
	marker := []byte{24, 198, 51, 89}
	f.send(t, "cached", f.other, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, marker, 89))
	f.await(t, 89, marker)
	f.assertHistory(t, []byte{61}, 1)
	for _, update := range parseWireUpdates(t, conn.written()) {
		if update.endOfRIB {
			t.Fatal("ownership filtering emitted a phantom End-of-RIB")
		}
	}
}

// TestRecoveryRefusesFilteredCandidateWithdrawalAfterLookup proves a dropped
// withdrawal is never invisible to a pending decision. Method: A owns P at the
// destination through an ended session, and its departure owes P. While the
// worker's lookup runs, C, the candidate the RIB elects, withdraws P through
// the actual direct writer; C does not own P, so the writer drops the
// withdrawal and notes C as a mover of the owed key. The admission writes
// nothing for the dead candidate and leaves P owed; the next round asks with
// only A excluded (the mover, not C's cut, refused the write) and withdraws.
func TestRecoveryRefusesFilteredCandidateWithdrawalAfterLookup(t *testing.T) {
	f := ownershipRailNew(t, nil)
	f.r.clock = clock.RealClock{}
	f.source.recvCtxID = f.ctxID
	originalSource := captureRecoveryFixtureOrigin(t, f.source, f.source.currentSession(), f.ctxID)
	f.send(t, "cached", f.other, f.ctxID, ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 72))
	f.await(t, 72, syncOrderPrefixWire)
	f.other.advanceForwardGeneration() // A's session is no longer current.
	recoveryOwnerStart(t, f.r, f.destination)
	candidate, err := message.UnpackUpdate(ownershipRailBody(family.IPv4Unicast, false, syncOrderPrefixWire, 73))
	if err != nil {
		t.Fatal(err)
	}
	var lookups recoveryLookups
	withdrawn := make(chan struct{})
	lookup := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		if lookups.add(request) != 1 {
			return recoveryWithdrawAnswer(request), nil
		}
		// C's removal reaches the actual direct writer after selection, while
		// A still owns the destination. No withdrawal may reach the wire.
		f.send(t, "direct", f.source, f.ctxID, syncOrderWithdrawBody)
		close(withdrawn)
		return recoverySurvivorAnswer(request, syncOrderPrefixWire, ribevents.RecoveryRoute{Source: originalSource.address, SourceOwner: originalSource.owner, SourceReceipt: originalSource.receipt, SourcePolicyEpoch: f.source.sourcePolicyEpoch.Load(),
			NLRI: syncOrderPrefixWire, Attributes: candidate.PathAttributes, NextHop: []byte{10, 0, 0, 1}, MessageID: 81}), nil
	})
	t.Cleanup(lookup.Close)
	if err := recoveryDepart(t, f.r, f.destination, f.other.Settings().Address, f.other.sourceOwner, "192.0.2.0/24"); err != nil {
		t.Fatal(err)
	}
	<-withdrawn
	requests := lookups.all()
	if len(requests) != 2 {
		t.Fatalf("a dead candidate's decision must leave the key owed for one more round: %d lookups", len(requests))
	}
	if excluded := requests[1].Keys[0].Excluded; len(excluded) != 1 || excluded[0] != f.other.sourceOwner {
		t.Fatalf("the candidate's own withdrawal, not its cut, must refuse the write: excluded %v", excluded)
	}
	f.assertHistory(t, []byte{72}, 1)
}
