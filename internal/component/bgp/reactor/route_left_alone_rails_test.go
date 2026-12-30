// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause 4 and 5
// Related: route_left_alone.go -- the two causes
// Related: route_left_alone_test.go -- the same causes on the plain rail and at the offer of a transaction
// Related: refresh_stale_rails_test.go -- staleRefreshTransport, requireUnansweredOffer

package reactor

import (
	"bytes"
	"context"
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestForwardReplayOfSupersededAdmissionNamesTheSource refreshes a received route
// that was sent under an import policy that the source no longer has. The request
// names the policy of now, so every check before the final writer accepts it.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27: on the forward rail too the
// final writer's refusal reaches bgp-rib as rpc.ErrRouteSourceEnded.
// PREVENTS: an EoRR for a route that nothing sent: the answer was a success.
// Break: drop the bound.sourceEnded check of replayForwardInput.
func TestForwardReplayOfSupersededAdmissionNamesTheSource(t *testing.T) {
	raw := []byte{24, 198, 51, 47}
	body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(47))
	f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
	records := recordSentPrePolicy(f.destination.session)
	forwardPrePolicyRail(t, f, "general", body, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)

	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(rsFixtureRelay), done, nil)
	require.NoError(t, err)
	addTestPeerBusGrant(f.source.settings, sourceLeaseGrant(rsFixtureRelay))
	addTestPeerBusGrant(f.destination.settings, testPeerEndpointGrant{Name: rsFixtureRelay, Send: []string{"update"}})
	publishTestBusGraph(t, f.r)
	f.destination.refreshForwardFacts()
	session := f.destination.session
	if session.initialReplay.Load() == 0 {
		session.initialReplay.Store(73)
	}
	f.destination.establishedSession.Store(session)
	sender, err := plugin.SenderOf(rsFixtureRelay).WithDestination(f.destination.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)

	replaced := f.source.sourcePolicyEpoch.Load() + 1
	f.source.sourcePolicyEpoch.Store(replaced)
	batch.SourcePolicyEpoch = replaced
	written := len(f.conn.written())

	var output rpc.UpdateRouteOutput
	err = (&reactorAPIAdapter{r: f.r}).announceNLRIBatch(plugin.WithOriginProducerContext(t.Context(), owner, nil),
		selector.Addr(f.destination.Settings().Address), batch, sender, &output)
	require.ErrorIs(t, err, errHeldRouteEnded, "the final writer is the one that refuses")
	require.ErrorIs(t, err, rpc.ErrRouteSourceEnded)
	require.NotErrorIs(t, err, rpc.ErrRouteUnsettled)
	require.Zero(t, output.Announced)
	f.flush(t)
	require.Len(t, f.conn.written(), written)
}

// TestRestoreUnderReplacedImportPolicyNamesTheSource commits the restore of a received
// route whose source got another import policy after the engine prepared it.
//
// VALIDATES: the commit answers rpc.ErrRouteSourceEnded, writes nothing and leaves the
// transaction canceled, whether the policy changed before the commit checks the
// source or between that check and the write.
// PREVENTS: a route that the current import policy did not admit reaching the client
// (RFC 8212 Section 3), and a refresh that ends because of it.
// Break: the first case, answer nil for replaySourceKindReceived in
// verifyReplaySourceLive, and the writer answers instead of the commit. The second,
// drop the sourceEnded line of the replayRestore branch of allow.
func TestRestoreUnderReplacedImportPolicyNamesTheSource(t *testing.T) {
	for _, tc := range []struct {
		name string
		// replace gives source another import policy, now or during the write.
		replace  func(source *Peer, session *Session)
		byWriter bool
	}{
		{"before the commit", func(source *Peer, _ *Session) { source.sourcePolicyEpoch.Store(2) }, false},
		{"during the write", func(source *Peer, session *Session) {
			session.egressFinalAccepts = func(filterapi.ExportKind) bool {
				source.sourcePolicyEpoch.Store(2)
				return true
			}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r *Reactor
			run := renewStale(t, false, 0, func(reactor *Reactor, _ *bgptypes.NLRIBatch) { r = reactor })
			require.NoError(t, run.err)
			prepared := requireValidReplayResult(t, run.peer, run.out, rpc.ReplayPhasePrepared)
			require.True(t, prepared.Restored)
			var source *Peer
			for _, peer := range r.peers {
				if peer != run.peer {
					source = peer
				}
			}
			require.NotNil(t, source)
			session := run.peer.currentSession()
			sent := captureReplaySentEvents(session)
			sender, err := plugin.OperatorSender().WithDestination(run.peer.sourceOwner, session.initialReplay.Load())
			require.NoError(t, err)
			api := &reactorAPIAdapter{r: r}

			tc.replace(source, session)
			output, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prepared.Cut,
					HasCut: true, Digest: prepared.Digest, Candidate: prepared.Candidate}}, sender)
			require.ErrorIs(t, err, rpc.ErrRouteSourceEnded)
			require.NotErrorIs(t, err, rpc.ErrRouteUnsettled)
			if tc.byWriter {
				require.ErrorIs(t, err, errReplayWriteWithheld)
			} else {
				require.ErrorIs(t, err, errReplaySourceRevoked)
			}
			require.Nil(t, output.ReplayResult)
			require.Empty(t, *sent)

			output, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
				ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 1}}, sender)
			require.NoError(t, err)
			requireValidReplayResult(t, run.peer, output, rpc.ReplayPhaseCancelled)
		})
	}
}

// TestCommitOverOccupiedKeyStaysPrepared renews a configured route that the client
// holds already, and commits the renewal.
//
// VALIDATES: the commit answers rpc.ErrRouteUnsettled and writes nothing. Its
// transaction stays prepared, so the next offer is refused until the caller cancels
// it, and is prepared after that.
// PREVENTS: a caller that takes this answer for a canceled transaction, and is then
// refused for every other route of the session.
// Break: define errReplayPreconditionChanged with errors.New.
func TestCommitOverOccupiedKeyStaysPrepared(t *testing.T) {
	peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
	sent := captureReplaySentEvents(peer.currentSession())
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("192.0.2.0/24", "192.0.2.1")}
	peer.configuredRecipeEpoch.Store(1)
	exportLibraryInputAnswer(t, api.r, func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}, peer)
	route := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
	held := singleRouteBatch(family.IPv4Unicast, route, "192.0.2.1")
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), held, plugin.OperatorSender()))
	require.Len(t, *sent, 1)
	control := func(request bgptypes.ReplayControl) (*rpc.UpdateRouteOutput, error) {
		return api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{ReplayControl: request}, sender)
	}
	offer := held
	offer.SentOwnerMessage = (*sent)[0].msgID
	offer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 2, ConfiguredKey: true}

	key, _ := replayKeyNLRIBytes(route, false)
	output, err := control(bgptypes.ReplayControl{Action: bgptypes.ReplayActionRenew, TxID: 1, ConfiguredKey: true,
		Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: key})
	require.NoError(t, err)
	prepared := requireValidReplayResult(t, peer, output, rpc.ReplayPhasePrepared)

	output, err = control(bgptypes.ReplayControl{Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prepared.Cut,
		HasCut: true, Digest: prepared.Digest, Candidate: prepared.Candidate})
	require.ErrorIs(t, err, errReplayPreconditionChanged)
	require.ErrorIs(t, err, rpc.ErrRouteUnsettled)
	require.NotErrorIs(t, err, errReplayWriteWithheld)
	require.Nil(t, output.ReplayResult)
	require.Len(t, *sent, 1)

	output, err = control(bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: 1})
	require.NoError(t, err)
	requireValidReplayResult(t, peer, output, rpc.ReplayPhasePrepared)
	_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer, sender)
	require.ErrorIs(t, err, errReplayTxConflict)

	for _, action := range []bgptypes.ReplayAction{bgptypes.ReplayActionCancel, bgptypes.ReplayActionAck} {
		output, err = control(bgptypes.ReplayControl{Action: action, TxID: 1})
		require.NoError(t, err)
		requireValidReplayResult(t, peer, output, rpc.ReplayPhaseCancelled)
	}
	output, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer, sender)
	require.NoError(t, err)
	requireValidReplayResult(t, peer, output, rpc.ReplayPhasePrepared)
}

// TestStaleResendNamesWhyTheSourceSendsNothing resends a stale received route with a
// plain command, with and without a filter that runs on the stale rail.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27: a source that got another
// import policy, or whose session is gone, answers rpc.ErrRouteSourceEnded.
// Provenance that names another peer is an ordinary refusal.
// PREVENTS: the warning that no peer negotiated the family, which bgp-rib took for a
// route that was sent.
// Break: drop the leftAlone check of isHardAnnounceError.
func TestStaleResendNamesWhyTheSourceSendsNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spoil func(source *Peer, receipt *liveSourceReceipt, batch *bgptypes.NLRIBatch)
		ended bool
	}{
		{"import policy replaced", func(source *Peer, _ *liveSourceReceipt, _ *bgptypes.NLRIBatch) {
			source.sourcePolicyEpoch.Store(2)
		}, true},
		{"session released", func(_ *Peer, receipt *liveSourceReceipt, _ *bgptypes.NLRIBatch) { receipt.close() }, true},
		{"another peer named", func(_ *Peer, _ *liveSourceReceipt, batch *bgptypes.NLRIBatch) {
			batch.ReplaySource.Peer = "10.0.0.99"
		}, false},
	} {
		for name, opted := range map[string]bool{"filter on the stale rail": true, "no filter on the stale rail": false} {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
				session := peer.currentSession()
				source, sourceSession, receipt := setupReplaySourcePeer(t, api, "10.0.0.25", 65025, 0x0a000019)
				sent := captureReplaySentEvents(session)
				builder := attribute.NewBuilder()
				builder.SetOrigin(uint8(attribute.OriginIGP))
				builder.SetASPath([]uint32{65025})
				builder.SetNextHopAddr(source.settings.Address)
				attrs := builder.Build()
				route := ipv4PrefixNLRI(t, "198.51.100.0/24", 0, false)
				key, _ := replayKeyNLRIBytes(route, false)
				owner := fwdItem{peer: peer, session: session, authority: adjOutForwarded,
					receivedPeer: source, receivedGeneration: source.forwardGeneration.Load(),
					sourcePolicyEpoch: 1, sourceReceipt: receipt.ID(), sourceMessageID: 66, sourcePeerStr: source.addrString}
				require.NoError(t, session.sendUpdateCounted(t.Context(), &message.Update{PathAttributes: attrs, NLRI: bytes.Clone(key)},
					nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdatePreFiltered))
				require.Len(t, *sent, 1)
				held := (*sent)[0].msgID

				transport := &staleRefreshTransport{opted: opted, electionFilterTransport: newElectionFilterTransport(rpc.OnErrorReject,
					func(int, rpc.FilterUpdateInput) error { return nil })}
				api.r.filterTransportSeam = transport
				peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
				peer.refreshForwardFacts()
				// The whole chain judges the route again, so the source is asked for.
				peer.raiseExportPolicyFrom(held + 1)
				batch := bgptypes.NLRIBatch{
					Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{route}, Attrs: builder,
					NextHop:          bgptypes.NewNextHopExplicit(source.settings.Address),
					SentOwnerMessage: held, SourcePolicyEpoch: 1, DestinationOwner: peer.sourceOwner,
					Stale: 1, Replay: bgptypes.ReplayRefresh,
					PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true, AttributesDistinct: true, Attributes: attrs},
					ReplaySource: bgptypes.ReplaySource{Peer: source.addrString, Owner: source.sourceOwner,
						ConnectionID: sourceSession.connectionID, Message: 66},
				}
				tc.spoil(source, receipt, &batch)

				output, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), batch, sender)
				if tc.ended {
					require.ErrorIs(t, err, rpc.ErrRouteSourceEnded)
				} else {
					require.ErrorIs(t, err, errRelayOriginalSource)
					require.False(t, leftAlone(err))
				}
				require.Zero(t, output.Announced)
				require.Len(t, *sent, 1, "nothing was sent or withdrawn")
				require.Zero(t, transport.calls())
			})
		}
	}
}

// originRenewal is a route that another process originated, which bgp-rib renews
// after export policy withdrew it from the client.
type originRenewal struct {
	*selectedOriginFixture
	value   *originBuildValue
	receipt uint64
	// answering runs while the exporting process answers, nil for nothing.
	answering func()
}

func newOriginRenewal(t *testing.T) *originRenewal {
	t.Helper()
	f := &originRenewal{selectedOriginFixture: newSelectedOriginFixture(t, false)}
	f.peer.establishedSession.Store(f.peer.session)
	origin, value := f.issue(t, selectedOriginBuildInput(), 1)
	f.value, f.receipt = value, origin.OriginReceipt
	offered := prePolicyRailBody(value.native, prePolicyRailOrigin, prePolicyRailPath,
		makeAttr(0x40, byte(attribute.AttrNextHop), []byte{192, 0, 2, 254}))
	attrs := receivedAttributes(t, offered)
	exporter, err := f.owner.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
		if f.answering != nil {
			f.answering()
		}
		return &rpc.CurrentExportOfferOutput{
			Destination: in.Destination, DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
			TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
			Status: rpc.CurrentExportOfferOffered, Revision: 1,
			Offer: &rpc.CurrentExportOfferPayload{OriginReceipt: f.receipt, Route: rpc.StoredRoute{
				Family: in.Family, NLRIHex: hex.EncodeToString(in.KeyNLRI), NLRIFraming: rpc.NLRIFramingPrefixOnly,
				AttrHex: hex.EncodeToString(attrs), NextHopHex: "c00002fe",
			}},
		}, nil
	})
	require.NoError(t, err)
	f.api.r.exportOfferOwnerSeam = func(*Peer, string) (plugin.SelectedOwner, error) { return exporter, nil }
	return f
}

func (f *originRenewal) renew(t *testing.T, filters *bgptypes.ReplayFilters) (*rpc.UpdateRouteOutput, error) {
	t.Helper()
	sender, err := plugin.OperatorSender().WithDestination(f.peer.sourceOwner, f.peer.session.initialReplay.Load())
	require.NoError(t, err)
	return f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{ReplayFilters: filters,
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionRenew, TxID: 1,
			Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: f.value.native}}, sender)
}

// TestRenewalOfOriginatedRouteNotesFilterThatHangs renews the route through an export
// filter that never answers.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (aa): this rail too reports
// the filter to bgp-rib, by the cause of its own and by filter-timed-out.
// PREVENTS: 5 seconds under the reactor's lock for each such route of a refresh.
// Break: pass nil for the allowance in the last evaluateOriginatedUpdatePlan call of
// handleReplayRenew.
func TestRenewalOfOriginatedRouteNotesFilterThatHangs(t *testing.T) {
	f := newOriginRenewal(t)
	transport := newHangingStaleFilter(false)
	f.api.r.filterTransportSeam = transport
	f.peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
	f.peer.refreshForwardFacts()
	filters := bgptypes.NewReplayFilters(false)
	_, err := f.renew(t, filters)
	requireUnansweredOffer(t, err, filters, transport)
}

// TestRenewalOfRetiredOriginRouteNamesTheSource renews the route while the process that
// originated it withdraws it, or announces another version.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27: the offer names a version
// that nobody can send any more, so the answer is rpc.ErrRouteSourceEnded.
// PREVENTS: a refresh that stops at this route, without its other routes and its EoRR.
// Break: answer a plain error for a missing record in isReceiptCurrent.
func TestRenewalOfRetiredOriginRouteNamesTheSource(t *testing.T) {
	for name, retire := range map[string]func(*testing.T, *originRenewal){
		"withdrawn": func(t *testing.T, f *originRenewal) {
			t.Helper()
			require.NoError(t, f.store.retireOriginReceipt(t.Context(), f.receipt))
		},
		"replaced": func(t *testing.T, f *originRenewal) {
			t.Helper()
			newer := selectedOriginBuildInput()
			newer.nextHop = bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.253"))
			route, _ := f.issue(t, newer, 2)
			require.NotEqual(t, f.receipt, route.OriginReceipt)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOriginRenewal(t)
			f.answering = func() { retire(t, f) }
			output, err := f.renew(t, nil)
			require.ErrorIs(t, err, rpc.ErrRouteSourceEnded)
			require.NotErrorIs(t, err, rpc.ErrRouteUnsettled)
			require.Nil(t, output.ReplayResult)
			require.Empty(t, f.conn.written())
		})
	}
}
