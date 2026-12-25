// Design: docs/architecture/bgp/egress-attribute-rules.md -- non-transitive extended communities at the AS boundary
// RFC: standards/rfc/short/rfc4360.md, standards/rfc/short/rfc7947.md
// Related: session_non_transitive.go -- communityBoundary, settleReplayBoundary
// Related: replay_transition.go -- the offer and commit of a transactional replay
// Related: non_transitive_community_test.go -- the communities and the first-send tests

package reactor

import (
	"bytes"
	"context"
	"encoding/hex"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ntCommunities answers the EXTENDED_COMMUNITIES value of an attribute section,
// nil when it holds none.
func ntCommunities(attrs []byte) []byte {
	_, _, value, found := attribute.AttrFind(attrs, attribute.AttrExtCommunity)
	if !found {
		return nil
	}
	return value
}

// ntOfferAndCommit replays batch as a transaction and answers the candidate the
// offer built. The commit writes it.
func ntOfferAndCommit(ctx context.Context, t *testing.T, api *reactorAPIAdapter, destination *selector.Selector, batch *bgptypes.NLRIBatch, sender plugin.Sender) []byte {
	t.Helper()
	offer := *batch
	offer.Replay = bgptypes.ReplayNone
	offer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1}
	offered, err := api.AnnounceNLRIBatchResult(ctx, destination, offer, sender)
	require.NoError(t, err)
	require.NotNil(t, offered.ReplayResult)
	require.Equal(t, rpc.ReplayPhasePrepared, offered.ReplayResult.Phase)

	committed, err := api.AnnounceNLRIBatchResult(ctx, destination, bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: offered.ReplayResult.Cut, HasCut: true,
			Digest: offered.ReplayResult.Digest, Candidate: offered.ReplayResult.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	require.NotNil(t, committed.ReplayResult)
	require.Equal(t, rpc.ReplayPhaseCommitted, committed.ReplayResult.Phase)
	return offered.ReplayResult.Candidate
}

// TestHeldReceivedRouteIsSentAgainAsFirstSent sends a held route of a source
// whose session has ended again, through each entry bgp-rib uses.
//
// VALIDATES: a refresh, a stale re-advertisement and a transactional replay
// each send the communities of the first send. Between two route-server clients
// that is every one (RFC 7947 Section 2.2.4), though the source's forward facts
// ended with its session. To an ordinary external peer it is the community
// export policy adds, without the one the route carried.
// PREVENTS: the exemption reading a fact that a session end clears, the stale
// path losing the recorded input (fwdItem.judgedInput), the replay path losing
// the judgment of its candidate (replayForwardPlan.capture) or repeating it
// with no input (fwdItem.boundaryJudged).
func TestHeldReceivedRouteIsSentAgainAsFirstSent(t *testing.T) {
	raw := []byte{24, 198, 51, 41}
	received := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
		ntAttrs([][]byte{ntRouteTarget, ntLinkBandwidth}, nil))
	withPolicy := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
		ntAttrs([][]byte{ntRouteTarget, ntLinkBandwidth, ntInterfaceSet}, nil))

	for _, tc := range []struct {
		name    string
		clients bool
		policy  []byte
		want    [][]byte
	}{
		{name: "between route-server clients", clients: true, want: [][]byte{ntRouteTarget, ntLinkBandwidth}},
		{name: "policy adds one for an ordinary peer", policy: withPolicy, want: [][]byte{ntRouteTarget, ntInterfaceSet}},
	} {
		for _, entry := range []string{"refresh", "stale", "transaction"} {
			t.Run(tc.name+"/"+entry, func(t *testing.T) {
				transport := prePolicyRailAccepting()
				if tc.policy != nil {
					transport.answer = func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
						return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: tc.policy}
					}
				}
				f := newPrePolicyRailFixture(t, transport)
				f.source.settings.RSClient = tc.clients
				f.source.refreshForwardFacts()
				f.destination.settings.RSClient = tc.clients
				f.destination.settings.PeerAS = 65003
				if tc.policy == nil {
					// The helper compiles a chain of its own, without the filter.
					f.destination.settings.ExportPolicy = setExportNextHopUnchanged(f.destination.settings.ExportPolicy)
				}
				f.destination.session.negotiated = forwardFixtureNegotiation(f.destination)
				f.destination.refreshForwardFacts()

				records := recordSentPrePolicy(f.destination.session)
				forwardPrePolicyRail(t, f, "general", received, nil)
				first := awaitSentPrePolicy(t, records)
				f.flush(t)
				require.Equal(t, bytes.Join(tc.want, nil), ntCommunities(first.sentAttrs), "first send")
				batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
				batch.DestinationOwner = f.destination.sourceOwner

				// The relaying process keeps the route while the source is down.
				done := make(chan struct{})
				t.Cleanup(func() { close(done) })
				owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(rsFixtureRelay)), done, nil)
				require.NoError(t, err)
				original := f.source.currentSession()
				receipt := original.sourceReceiptID()
				require.NotZero(t, receipt)
				lease, err := sourceReceipts.acquire(receipt, owner)
				require.NoError(t, err)
				require.NoError(t, lease.retain())
				t.Cleanup(func() {
					require.NoError(t, sourceReceipts.releaseOwned(context.Background(), receipt, owner))
				})
				original.closeSourceReceipt()
				f.source.state.Store(int32(PeerStatePassive))
				f.source.fwdFacts.Store(nil)

				addTestPeerBusGrant(f.destination.settings, testPeerEndpointGrant{Name: rsFixtureRelay, Send: []string{"update"}})
				publishTestBusGraph(t, f.r)
				f.destination.refreshForwardFacts()
				session := f.destination.session
				if session.initialReplay.Load() == 0 {
					session.initialReplay.Store(71)
				}
				f.destination.establishedSession.Store(session)
				sender, err := plugin.SenderOf(keytest.Default(rsFixtureRelay)).WithDestination(f.destination.sourceOwner, session.initialReplay.Load())
				require.NoError(t, err)
				bound := plugin.WithOriginProducerContext(t.Context(), owner, nil)
				api := &reactorAPIAdapter{r: f.r}
				destination := selector.Addr(f.destination.Settings().Address)

				if entry == "transaction" {
					candidate := ntOfferAndCommit(bound, t, api, destination, &batch, sender)
					require.Equal(t, bytes.Join(tc.want, nil), ntCommunities(receivedAttributes(t, candidate)), "candidate")
				} else {
					if entry == "stale" {
						batch.Stale = 1
					}
					var output rpc.UpdateRouteOutput
					require.NoError(t, api.announceNLRIBatch(bound, destination, batch, sender, &output))
				}
				again := awaitSentPrePolicy(t, records)
				require.Equal(t, bytes.Join(tc.want, nil), ntCommunities(again.sentAttrs), "sent again")
			})
		}
	}
}

// ntPolicyAdds answers an export filter that adds community to the route it is
// sent, and changes nothing when the route already carries it. It judges the
// body it is given, as an operator's `extended-community-add` does.
func ntPolicyAdds(community []byte) func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
	return func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		sections, err := wire.ParseUpdateSections(input.Raw)
		if err != nil {
			return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
		}
		attrs := bytes.Clone(sections.Attrs(input.Raw))
		start, flags, held, found := attribute.AttrFind(attrs, attribute.AttrExtCommunity)
		if bytes.Contains(held, community) {
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}
		edited := ntAttrs([][]byte{held, community}, nil)
		if found {
			header := 3
			if flags&attribute.FlagExtLength != 0 {
				header = 4
			}
			attrs = slices.Delete(attrs, start, start+header+len(held))
		}
		return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: prePolicyRailBody(sections.NLRI(input.Raw), attrs, edited)}
	}
}

// TestPeerUpReplaySendsWhatTheFirstSendSent sends a received route to an
// external peer, then replays it to that peer's next session as bgp-rib does.
// The originate gate runs export policy again, over the attributes sent before.
//
// VALIDATES: the replay sends the communities of the first send. A
// non-transitive community export policy added is sent again, though the
// attributes sent before hold it. One the route was received with stays
// removed, though those attributes lack it and policy adds the same value.
// PREVENTS: boundaryExemptionHeld comparing the output with the attributes sent
// before (Session.prePolicy) in place of the received ones
// (fwdItem.judgedInput). A peer that reconnects then loses the community policy
// adds, and is sent the one the first announcement removed.
func TestPeerUpReplaySendsWhatTheFirstSendSent(t *testing.T) {
	raw := []byte{24, 198, 51, 43}
	received := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
		ntAttrs([][]byte{ntRouteTarget, ntLinkBandwidth}, nil))

	for _, tc := range []struct {
		name  string
		added []byte
		want  [][]byte
	}{
		{name: "policy adds one the route lacked", added: ntInterfaceSet, want: [][]byte{ntRouteTarget, ntInterfaceSet}},
		{name: "policy adds one the route carried", added: ntLinkBandwidth, want: [][]byte{ntRouteTarget}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := &answerTransport{reads: []string{rpc.FilterFieldRaw}, answer: ntPolicyAdds(tc.added)}
			f := newPrePolicyRailFixture(t, transport)
			f.r.config = &Config{LocalAS: 65000}
			peer, session := f.destination, f.destination.session
			peer.settings.PeerAS = 65003
			session.negotiated = forwardFixtureNegotiation(peer)
			session.egressRouteFilter = peer.egressGate(session)
			peer.refreshForwardFacts()

			records := recordSentPrePolicy(session)
			forwardPrePolicyRail(t, f, "general", received, nil)
			first := awaitSentPrePolicy(t, records)
			f.flush(t)
			require.Equal(t, bytes.Join(tc.want, nil), ntCommunities(first.sentAttrs), "first send")
			require.Equal(t, 1, transport.calls())

			batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
			batch.InitialReplay = 5
			batch.InitialSourcePeer = f.source.Settings().Address.String()
			batch.InitialSourceID = uint32(f.source.SourceID())
			batch.InitialSourceOwner = f.source.sourceOwner
			batch.InitialSourceMessage = f.id

			// The next session starts with an empty Adj-RIB-Out and an initial
			// routing update to send.
			peer.adjOut.reset()
			session.initialReplay.Store(batch.InitialReplay)
			peer.testInitialSync().initialSyncEOROwed.Store(true)

			api := &reactorAPIAdapter{r: f.r}
			require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.Addr(peer.Settings().Address), batch, plugin.OperatorSender()))
			again := awaitSentPrePolicy(t, records)
			require.Equal(t, 2, transport.calls(), "the originate gate must run export policy again")
			require.Equal(t, wireu.PrePolicyRailAnnounce, again.input.Rail, "the replay left through another producer than the announce rail")
			require.Equal(t, bytes.Join(tc.want, nil), ntCommunities(again.sentAttrs), "replayed")
		})
	}
}

// ntStaleTransport opts the filter named "stale" into the stale readvertise
// rail, as llgr-egress is, and no other filter.
type ntStaleTransport struct{ *answerTransport }

func (s *ntStaleTransport) FilterReadvertise(plugin, filter string) (readvertise, ok bool) {
	return filter == "stale", plugin == answerPlugin
}

// TestStaleReceivedReplayAfterPolicyChangeIsJudged replays a held received
// route at a stale level as a transaction, after its destination's export
// policy changed. The offer then runs the whole chain itself and captures no
// forward plan.
//
// VALIDATES: the candidate and the committed route carry the community export
// policy adds, and not the non-transitive one the route was received with.
// PREVENTS: handleReplayOffer returning a candidate no boundary judged, which
// the commit sends as it is because it is marked as judged.
func TestStaleReceivedReplayAfterPolicyChangeIsJudged(t *testing.T) {
	raw := []byte{24, 198, 51, 42}
	received := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
		ntAttrs([][]byte{ntRouteTarget, ntLinkBandwidth}, nil))
	withPolicy := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
		ntAttrs([][]byte{ntRouteTarget, ntLinkBandwidth, ntInterfaceSet}, nil))
	want := bytes.Join([][]byte{ntRouteTarget, ntInterfaceSet}, nil)

	transport := &answerTransport{reads: []string{rpc.FilterFieldRaw}, answer: func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		if input.Filter == "stale" {
			return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
		}
		return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Raw: withPolicy}
	}}
	f := newPrePolicyRailFixture(t, transport)
	f.r.filterTransportSeam = &ntStaleTransport{answerTransport: transport}
	peer, session := f.destination, f.destination.session
	peer.settings.PeerAS = 65003
	peer.settings.ExportPolicy = answerPolicyAt(t, libraryIntentExport, routepolicy.FinalAccept, "adds", "stale")
	session.negotiated = forwardFixtureNegotiation(peer)
	peer.refreshForwardFacts()

	records := recordSentPrePolicy(session)
	forwardPrePolicyRail(t, f, "general", received, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	require.Equal(t, want, ntCommunities(first.sentAttrs), "first send")
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
	batch.DestinationOwner = peer.sourceOwner
	batch.Stale = 1

	peer.mu.Lock()
	peer.noteExportPolicyChangeLocked()
	peer.mu.Unlock()
	peer.refreshForwardFacts()
	chain := staleChainFor(peer, batch.SentOwnerMessage)
	require.True(t, chain.judgeAll, "the route was sent before the policy changed")
	require.True(t, f.r.readvertises(chain), "a filter must opt into the stale rail")

	if session.initialReplay.Load() == 0 {
		session.initialReplay.Store(71)
	}
	peer.establishedSession.Store(session)
	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)
	candidate := ntOfferAndCommit(t.Context(), t, &reactorAPIAdapter{r: f.r}, selector.Addr(peer.Settings().Address), &batch, sender)
	require.Equal(t, want, ntCommunities(receivedAttributes(t, candidate)), "candidate")
	again := awaitSentPrePolicy(t, records)
	require.Equal(t, want, ntCommunities(again.sentAttrs), "sent again")
}

// TestRenewedOriginRouteKeepsItsNonTransitiveCommunity renews a route another
// process originated, from the offer that process answers, and commits it.
//
// VALIDATES: a renewal that names an origin receipt sends the non-transitive
// community the operator wrote to an external peer, in the candidate and on
// the wire.
// PREVENTS: handleReplayRenew judging the AS boundary for a route Ze
// originates, which removes the community when the peer gets the route back.
func TestRenewedOriginRouteKeepsItsNonTransitiveCommunity(t *testing.T) {
	f := newSelectedOriginFixture(t, false)
	session := f.peer.session
	require.True(t, session.sessionIsEBGP(), "the boundary applies to an external peer")
	f.peer.establishedSession.Store(session)

	input := selectedOriginBuildInput()
	input.attributes = append(input.attributes, ntAttrs([][]byte{ntLinkBandwidth}, nil)...)
	origin, value := f.issue(t, input, 1)
	offered := prePolicyRailBody(value.native, prePolicyRailOrigin, prePolicyRailPath,
		makeAttr(0x40, byte(attribute.AttrNextHop), []byte{192, 0, 2, 254}), ntAttrs([][]byte{ntLinkBandwidth}, nil))

	exporter, err := f.owner.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
		return &rpc.CurrentExportOfferOutput{
			Destination: in.Destination, DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
			TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
			Status: rpc.CurrentExportOfferOffered, Revision: 1,
			Offer: &rpc.CurrentExportOfferPayload{OriginReceipt: origin.OriginReceipt, Route: rpc.StoredRoute{
				Family: in.Family, NLRIHex: hex.EncodeToString(in.KeyNLRI), NLRIFraming: rpc.NLRIFramingPrefixOnly,
				AttrHex: hex.EncodeToString(receivedAttributes(t, offered)), NextHopHex: "c00002fe",
			}},
		}, nil
	})
	require.NoError(t, err)
	f.api.r.exportOfferOwnerSeam = func(*Peer, string) (plugin.SelectedOwner, error) { return exporter, nil }
	sender, err := plugin.OperatorSender().WithDestination(f.peer.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)

	renewed, err := f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionRenew, TxID: 1, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: value.native,
		},
	}, sender)
	require.NoError(t, err)
	require.NotNil(t, renewed.ReplayResult)
	require.Equal(t, rpc.ReplayPhasePrepared, renewed.ReplayResult.Phase)
	require.Equal(t, ntLinkBandwidth, ntCommunities(receivedAttributes(t, renewed.ReplayResult.Candidate)), "candidate")

	committed, err := f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: renewed.ReplayResult.Cut, HasCut: true,
			Digest: renewed.ReplayResult.Digest, Candidate: renewed.ReplayResult.Candidate,
		},
	}, sender)
	require.NoError(t, err)
	require.NotNil(t, committed.ReplayResult)
	require.Equal(t, rpc.ReplayPhaseCommitted, committed.ReplayResult.Phase)
	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 1)
	require.Equal(t, ntLinkBandwidth, ntCommunities(receivedAttributes(t, bodies[0])), "on the wire")
}

// TestOriginatedRouteIsSentAgainAsFirstSent announces a route through the API,
// then refreshes it and replays it as a transaction.
//
// VALIDATES: a non-transitive community the operator wrote on an API route
// reaches an external peer at the first send, a refresh and a transactional
// replay.
// PREVENTS: a route refresh from a peer removing what the first announcement
// carried.
func TestOriginatedRouteIsSentAgainAsFirstSent(t *testing.T) {
	for _, entry := range []string{"refresh", "transaction"} {
		t.Run(entry, func(t *testing.T) {
			peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
			require.True(t, peer.currentSession().sessionIsEBGP(), "the boundary applies to an external peer")
			sent := captureReplaySentEvents(peer.currentSession())
			exportLibraryAnswer(t, api.r, func(string) rpc.FilterUpdateOutput {
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
			}, peer)

			batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false), "192.0.2.1")
			batch.Attrs.AddExtendedCommunity(attribute.ExtendedCommunity(ntLinkBandwidth))
			require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), batch, plugin.OperatorSender()))
			require.Len(t, *sent, 1)
			firstAttrs := receivedAttributes(t, (*sent)[0].body)
			require.Equal(t, ntLinkBandwidth, ntCommunities(firstAttrs), "first send")

			again := batch
			again.SentOwnerMessage = (*sent)[0].msgID
			again.PrePolicy = wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true, AttributesDistinct: true, Attributes: firstAttrs}
			if entry == "refresh" {
				again.Replay = bgptypes.ReplayRefresh
				require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), again, plugin.OperatorSender()))
			} else {
				candidate := ntOfferAndCommit(t.Context(), t, api, selector.All(), &again, sender)
				require.Equal(t, ntLinkBandwidth, ntCommunities(receivedAttributes(t, candidate)), "candidate")
			}
			require.Len(t, *sent, 2)
			require.Equal(t, ntLinkBandwidth, ntCommunities(receivedAttributes(t, (*sent)[1].body)), "sent again")
		})
	}
}
