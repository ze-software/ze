// Design: docs/architecture/api/process-protocol.md -- update-route failure-cause 4 and 5
// Related: route_left_alone.go -- the two causes
// Related: refresh_filter_unanswered_test.go -- refreshFilterFixture, a client that holds three routes

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func newLeftAloneFixture(t *testing.T) *refreshFilterFixture {
	t.Helper()
	return newRefreshFilterFixture(t, rpc.OnErrorReject, answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter))
}

// offerBound offers prefix again as bgp-rib does, bound to the client's session.
// Unlike offer it leaves the transaction open.
func (f *refreshFilterFixture) offerBound(way refreshOffer, prefix string, epoch uint64) (*rpc.UpdateRouteOutput, error) {
	f.t.Helper()
	batch := f.route(prefix)
	batch.SentOwnerMessage = f.held[prefix]
	batch.SourcePolicyEpoch = epoch
	if way.transaction {
		f.tx++
		batch.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: f.tx, ConfiguredKey: true}
	} else {
		batch.Replay = bgptypes.ReplayRefresh
	}
	return f.api.AnnounceNLRIBatchResult(f.t.Context(), selector.All(), batch, boundOperatorSender(f.t, f.peer))
}

func (f *refreshFilterFixture) key(prefix string) (adjOutKey, []byte) {
	f.t.Helper()
	raw, _ := replayKeyNLRIBytes(ipv4PrefixNLRI(f.t, prefix, 0, false), false)
	key, err := f.peer.currentSession().adjOutKeyFor(family.IPv4Unicast, raw, false, false)
	require.NoError(f.t, err)
	return key, raw
}

// owe records that an election owes prefix.
func (f *refreshFilterFixture) owe(prefix string) {
	f.t.Helper()
	key, raw := f.key(prefix)
	table := &f.peer.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	if table.owed == nil {
		table.owed = make(map[adjOutKey]*adjOutOwed)
	}
	table.owed[key] = &adjOutOwed{session: f.peer.currentSession(), family: family.IPv4Unicast, nlri: raw}
}

// TestOfferOfOwedRouteNamesTheElection offers a route that an election owes, on both
// rails, and commits one that became owed after its offer was accepted.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27: the answer is
// rpc.ErrRouteUnsettled, nothing is written and nothing is counted. The transaction
// rail asks no export filter. The withheld commit leaves the transaction cancelled.
// PREVENTS: an EoRR for a route that was not sent, and eight runs of the export
// chain each second for a route that no offer can settle.
// Break: drop `if matched && owed` in handleReplayOffer, the leftAlone.err() of
// announceNLRIBatch, or left.err() in handleReplayCommit.
func TestOfferOfOwedRouteNamesTheElection(t *testing.T) {
	for _, way := range refreshOffers {
		t.Run(way.name, func(t *testing.T) {
			f := newLeftAloneFixture(t)
			f.owe(refreshFilterFirst)
			before := len(*f.sent)
			output, err := f.offerBound(way, refreshFilterFirst, 0)
			require.ErrorIs(t, err, rpc.ErrRouteUnsettled)
			require.NotErrorIs(t, err, rpc.ErrRouteSourceEnded)
			require.Nil(t, output.ReplayResult)
			require.Zero(t, output.Announced)
			require.Empty(t, output.Warnings)
			require.Len(t, *f.sent, before)
			if way.transaction {
				require.Empty(t, f.transport.sent, "the export filter was asked for an owed route")
			}
		})
	}
	t.Run("commit", func(t *testing.T) {
		f := newLeftAloneFixture(t)
		output, err := f.offerBound(refreshOffer{transaction: true}, refreshFilterFirst, 0)
		require.NoError(t, err)
		prepared := output.ReplayResult
		require.Equal(t, rpc.ReplayPhasePrepared, prepared.Phase)
		f.owe(refreshFilterFirst)
		before := len(*f.sent)
		sender := boundOperatorSender(t, f.peer)
		output, err = f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCommit, TxID: f.tx, Cut: prepared.Cut,
				HasCut: true, Digest: prepared.Digest, Candidate: prepared.Candidate}}, sender)
		require.ErrorIs(t, err, errReplayWriteWithheld)
		require.ErrorIs(t, err, rpc.ErrRouteUnsettled)
		require.Nil(t, output.ReplayResult)
		require.Len(t, *f.sent, before)
		output, err = f.api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionStatus, TxID: f.tx}}, sender)
		require.NoError(t, err)
		require.Equal(t, rpc.ReplayPhaseCancelled, output.ReplayResult.Phase)
	})
}

// TestOfferOfOvertakenRouteIsUnsettled offers a route under a receipt that a newer
// announcement replaced.
//
// VALIDATES: the resend answers rpc.ErrRouteUnsettled and writes nothing. The offer
// of a transaction keeps its cancelled phase, which is typed already.
// PREVENTS: a refresh that counts the older version as sent.
// Break: drop the leftAlone.err() of announceNLRIBatch.
func TestOfferOfOvertakenRouteIsUnsettled(t *testing.T) {
	for _, way := range refreshOffers {
		t.Run(way.name, func(t *testing.T) {
			f := newLeftAloneFixture(t)
			// Not 10.0.0.2, the client's own address, which Ze refuses as a next hop.
			newer := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(t, refreshFilterFirst, 0, false), "10.0.0.3")
			before := len(*f.sent)
			require.NoError(t, f.api.AnnounceNLRIBatch(t.Context(), selector.All(), newer, plugin.OperatorSender()))
			require.Len(t, *f.sent, before+1)
			output, err := f.offerBound(way, refreshFilterFirst, 0)
			require.Len(t, *f.sent, before+1)
			if way.transaction {
				require.NoError(t, err)
				require.Equal(t, rpc.ReplayPhaseCancelled, output.ReplayResult.Phase)
				return
			}
			require.ErrorIs(t, err, rpc.ErrRouteUnsettled)
			require.Zero(t, output.Announced)
		})
	}
}

// TestResendOfEndedSourceNamesTheSource resends a received route after its source
// was removed, or after its import policy changed.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27: the final writer, which
// alone judges the source on this rail, answers rpc.ErrRouteSourceEnded.
// PREVENTS: an EoRR for a route that nothing sent: the answer was a success.
// Break: drop the sourceEnded line of the `!sentOwnerCurrent` branch of allow.
func TestResendOfEndedSourceNamesTheSource(t *testing.T) {
	for name, end := range map[string]func(*Peer){
		"import policy replaced": func(source *Peer) { source.sourcePolicyEpoch.Store(2) },
		"source removed":         func(source *Peer) { source.stopping.Store(true) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newLeftAloneFixture(t)
			source := NewPeer(NewPeerSettings(netip.MustParseAddr("10.0.0.9"), 65001, 65009, 0x0a000009))
			source.sourcePolicyEpoch.Store(1)
			key, _ := f.key(refreshFilterFirst)
			f.peer.adjOut.mu.Lock()
			entry := f.peer.adjOut.routes[key]
			entry.owner.source, entry.owner.policyEpoch = source, 1
			f.peer.adjOut.mu.Unlock()
			end(source)
			before := len(*f.sent)
			output, err := f.offerBound(refreshOffer{}, refreshFilterFirst, 1)
			require.ErrorIs(t, err, rpc.ErrRouteSourceEnded)
			require.NotErrorIs(t, err, rpc.ErrRouteUnsettled)
			require.Zero(t, output.Announced)
			require.Len(t, *f.sent, before)
		})
	}
}

// TestSourceReceiptTellsEndedFromMalformed asks the source receipts for a route of a
// session that can no longer send it, and for one with provenance that is wrong.
//
// VALIDATES: a revoked lease, a replaced import policy, a session that is down with
// no retention and a released receipt answer rpc.ErrRouteSourceEnded. A missing
// owner or connection and a wrong address stay an ordinary refusal.
// PREVENTS: a refresh that ends because one source ended, and one that offers a
// route with malformed provenance forever.
// Break: return errRelayOriginalSource for a receipt that is not held, or give
// errRelayOriginalSource the cause.
func TestSourceReceiptTellsEndedFromMalformed(t *testing.T) {
	_, api := setupReplayTestPeer(t, false, family.IPv4Unicast)
	source, session, receipt := setupReplaySourcePeer(t, api, "10.0.0.29", 65029, 0x0a00001d)
	lease := func(name string) *sourceReceiptLease {
		done := make(chan struct{})
		t.Cleanup(func() { close(done) })
		owner, err := plugin.NewSelectedOwner(plugin.SenderOf(name), done, nil)
		require.NoError(t, err)
		held, err := sourceReceipts.acquire(receipt.ID(), owner)
		require.NoError(t, err)
		return held
	}
	revoked, kept := lease("bgp-rib"), lease("bgp-rs")

	for name, lookup := range map[string]func() error{
		"no owner":      func() error { _, err := sourceReceipts.originalReceipt(0, session.connectionID); return err },
		"no connection": func() error { _, err := sourceReceipts.originalReceipt(source.sourceOwner, 0); return err },
		"wrong address": func() error {
			_, err := resolveStaleForwardSource(&bgptypes.NLRIBatch{SourcePolicyEpoch: 1, ReplaySource: bgptypes.ReplaySource{
				Peer: "10.0.0.99", Owner: source.sourceOwner, ConnectionID: session.connectionID, Message: 1}}, plugin.OperatorSender())
			return err
		},
	} {
		err := lookup()
		require.ErrorIs(t, err, errRelayOriginalSource, name)
		require.False(t, leftAlone(err), name)
	}

	require.NoError(t, revoked.revoke(t.Context()))
	_, err := revoked.begin(1)
	require.ErrorIs(t, err, rpc.ErrRouteSourceEnded, "lease revoked")
	_, err = kept.begin(2)
	require.ErrorIs(t, err, rpc.ErrRouteSourceEnded, "import policy replaced")
	source.state.Store(int32(PeerStateStopped))
	_, err = kept.begin(1)
	require.ErrorIs(t, err, rpc.ErrRouteSourceEnded, "session down, not retained")
	require.NoError(t, kept.revoke(t.Context()))
	receipt.close()
	_, err = sourceReceipts.originalReceipt(source.sourceOwner, session.connectionID)
	require.ErrorIs(t, err, rpc.ErrRouteSourceEnded, "receipt released")
}

// TestRefreshOfEndedSourceCountsNoRefusal refreshes a received route whose source is
// down, then one whose provenance names another peer.
//
// VALIDATES: the first answers rpc.ErrRouteSourceEnded and counts no refusal of the
// client in the doctor data. The second is an ordinary refusal and is counted.
// PREVENTS: a kept refresh that adds one refusal to `show doctor` each second.
// Break: return false from relayReplay.offersAgain.
func TestRefreshOfEndedSourceCountsNoRefusal(t *testing.T) {
	raw := []byte{24, 198, 51, 46}
	body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(46))
	f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
	records := recordSentPrePolicy(f.destination.session)
	forwardPrePolicyRail(t, f, "general", body, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
	written := len(f.conn.written())
	before := refusedPathCount(f.destination, forwardSourceMissing)

	malformed := batch
	malformed.ReplaySource.Peer = f.other.Settings().Address.String()
	err := replayForward(t, f, &malformed)
	require.ErrorIs(t, err, errRelayOriginalSource)
	require.False(t, leftAlone(err))
	require.Equal(t, before+1, refusedPathCount(f.destination, forwardSourceMissing))

	f.source.state.Store(int32(PeerStatePassive))
	require.ErrorIs(t, replayForward(t, f, &batch), rpc.ErrRouteSourceEnded)
	require.Equal(t, before+1, refusedPathCount(f.destination, forwardSourceMissing))
	f.flush(t)
	require.Len(t, f.conn.written(), written)
}
