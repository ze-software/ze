// Design: docs/architecture/core-design.md -- final-only export policy reconciliation
// Design: docs/architecture/forward-congestion-pool.md -- the replay fence
// RFC naming: untagged -- tests how the queue of a fenced client follows a policy change, not an RFC requirement of its own.
// Related: policy_reload.go -- reconcileExportFinalKinds, replayNonSelectedRoutes
// Related: session_ownership.go -- exportOvertaken, exportOvertakes
// Related: destination_constraint.go -- settleBeforeBatch
package reactor

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReceiptWithdrawalPassesTheFence withdraws a route by its sent receipt, as bgp-rib
// does for the retained routes of a lost neighbor. The client is behind its replay
// fence, with a live change in its queue.
//
// VALIDATES: the withdrawal is written while the fence is up, and the change that waits
// is written after it when the fence falls, also when it is a new version of the route.
// PREVENTS: a withdrawal that waits behind the change until its call runs out of time.
// bgp-rib does not send it again, so the client kept a dead route for its session.
func TestReceiptWithdrawalPassesTheFence(t *testing.T) {
	for _, tc := range []struct{ name, nlri, later string }{
		{name: "another route waits", nlri: "18c61208", later: "+198.18.8.0/24"},
		{name: "a new version of the route waits", nlri: "18c61207", later: "+198.18.7.0/24"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHandoverFixture(t, newBoundRelayWireFixture(t, false), 8, nil)
			client := f.target.peer
			require.NoError(t, f.relay(t, f.route))
			batch := adjOutBatch("198.18.7.0/24", "192.0.2.79")
			batch.Replay = bgptypes.ReplayRefresh
			for _, entry := range client.adjOut.routes {
				batch.SentOwnerMessage = entry.revision
			}
			require.NotZero(t, batch.SentOwnerMessage)
			f.raiseFence()
			require.NoError(t, handoverResult(t, runBoundForwardQueueRelay(t.Context(), f.boundRelayWireFixture, f.change(tc.nlri, 20))))
			requireOverflowOwed(t, client, 1)

			sender, err := plugin.OperatorSender().WithDestination(client.sourceOwner, client.currentSession().initialReplay.Load())
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			output, err := f.target.api.WithdrawNLRIBatchResult(ctx, selector.Addr(client.settings.Address), batch, sender)
			require.NoError(t, err)
			require.Equal(t, uint32(1), output.Withdrawn)
			require.True(t, client.forwardOrderHold(false), "the fence is still up")
			written := []string{"+198.18.7.0/24", "-198.18.7.0/24"}
			require.Equal(t, written, wireRoutes(t, f.target.conn))

			f.lowerFence()
			f.drain(t)
			require.Equal(t, append(written, tc.later), wireRoutes(t, f.target.conn))
		})
	}
}

// TestPolicyWithdrawalPassesTheQueueOfABoundDestination withdraws what a client holds
// for a rejecting export policy, on the bound request of a client that bgp-rib serves.
//
// VALIDATES: the route is withdrawn while a live change waits behind the fence.
// PREVENTS: a commit that fails because the withdrawal joins a queue that a hold keeps.
func TestPolicyWithdrawalPassesTheQueueOfABoundDestination(t *testing.T) {
	f := newBoundRelayWireFixture(t, false)
	boundWithdrawal(t, f) // The client has 198.18.7.0/24.
	client := f.target.peer
	f.raiseFence()
	parkChange(t, f)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	withdrawn, err := f.target.api.withdrawPeerAdvertised(withPolicyWithdrawal(ctx), client, family.Family{},
		plugin.OperatorSender(), client.currentSession())
	require.NoError(t, err)
	require.Equal(t, 1, withdrawn)
	require.True(t, client.forwardOrderHold(false), "the fence is still up")
	require.Equal(t, []string{"+198.18.7.0/24", "-198.18.7.0/24"}, wireRoutes(t, f.target.conn))
}

// TestExportRejectBehindTheFence rejects every route of a client whose fence is up and
// whose queue holds a withdrawal of the route it has, a new version of it, and another
// route. The fence then falls under the reject, or under a policy that accepts again.
//
// VALIDATES: the reject withdraws the route at once and waits for no fence. Nothing that
// the earlier policy judged is announced afterwards, and the queued withdrawal does not
// take back the version that the accepting policy sent.
// PREVENTS: a commit refused because of a fence, a route sent after the operator denied
// it, and a route that the client loses although the policy accepts it.
func TestExportRejectBehindTheFence(t *testing.T) {
	const announced, withdrawn = "+" + syncOrderPrefix, "-" + syncOrderPrefix
	for _, tc := range []struct {
		name    string
		accepts bool // The policy accepts again before the fence falls.
		replays bool // The route is then offered again.
		want    []string
	}{
		{name: "still rejecting", want: []string{announced, withdrawn}},
		{name: "accepting, no replay", accepts: true, want: []string{announced, withdrawn}},
		{name: "accepting, replayed", accepts: true, replays: true, want: []string{announced, withdrawn, announced}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, src, dst, conn, ctxID := newSyncOrderRail(t)
			dst.testInitialSync().sendingInitialRoutes.Store(0)
			dst.currentSession().egressFinalAccepts = func(kind filterapi.ExportKind) bool {
				return dst.forwardFacts().exportPolicy.CanAcceptExport(false, kind)
			}
			adapter := &reactorAPIAdapter{r: r}
			forward := func(update *ReceivedUpdate, id uint64, initial bool) {
				t.Helper()
				require.NoError(t, adapter.forwardUpdateCore(update, id, []*Peer{dst}, replayFenceSource(src, initial)))
			}
			settle := func() {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				defer cancel()
				require.NoError(t, r.fwdPool.settlePeerForKey(ctx, dst.fwdKey()))
			}
			setFinal := func(final routepolicy.Final) {
				t.Helper()
				dst.mu.Lock()
				dst.settings.ExportPolicy = mustPolicy(t, nil, final)
				dst.noteExportPolicyChangeLocked()
				dst.mu.Unlock()
				dst.refreshForwardFacts()
				reconciled := make(chan error, 1)
				go func() { reconciled <- dst.reconcileExportFinal() }()
				require.NoError(t, handoverResult(t, reconciled))
			}

			dst.initialUpdateOwed.Store(true)
			forward(syncOrderPublish(t, r, ctxID, 7701, syncOrderAnnounceBody), 7701, true)
			settle()
			require.Equal(t, []string{announced}, wireRoutes(t, conn))
			forward(syncOrderPublish(t, r, ctxID, 7702, syncOrderWithdrawBody), 7702, false)
			current := syncOrderPublish(t, r, ctxID, 7703, syncOrderAnnounceBody)
			forward(current, 7703, false)
			other := bytes.Clone(syncOrderAnnounceBody)
			copy(other[len(other)-3:], []byte{198, 51, 100})
			forward(syncOrderPublish(t, r, ctxID, 7704, other), 7704, false)
			requireOverflowOwed(t, dst, 3)

			setFinal(routepolicy.FinalReject)
			require.True(t, dst.forwardOrderHold(false), "the fence is still up")
			require.Equal(t, []string{announced, withdrawn}, wireRoutes(t, conn))

			if tc.accepts {
				setFinal(routepolicy.FinalAccept)
			}
			if tc.replays {
				forward(current, 7703, true)
				settle()
			}
			dst.initialUpdateOwed.Store(false)
			dst.wakeForwardOverflow()
			settle()
			require.Equal(t, tc.want, wireRoutes(t, conn))
		})
	}
}

// policyFence is a client behind its replay fence, whose export policy asks a filter
// about each prefix, with one live source and a receive store.
type policyFence struct {
	*endedReloadFixture
}

func newPolicyFence(t *testing.T) *policyFence {
	t.Helper()
	return &policyFence{newEndedReloadFixture(t, "", endedReloadFirst)}
}

// change forwards a live UPDATE of the source that announces or withdraws prefix, and
// answers the stored route of it.
func (f *policyFence) change(prefix string, withdraw bool) rpc.StoredRoute {
	f.t.Helper()
	route := f.route(f.live, prefix)
	settings := f.live.peer.settings
	octets, err := hex.DecodeString(route.NLRIHex)
	require.NoError(f.t, err)
	body := makeUpdateBody(nil, synthesizedNextHopAttrs(settings.Address, settings.PeerAS), octets)
	if withdraw {
		body = makeUpdateBody(octets, nil, nil)
	}
	route.MsgID = nextMsgID()
	wire := wireu.NewWireUpdate(body, f.live.session.recvCtxID)
	wire.SetMessageID(route.MsgID)
	update := &ReceivedUpdate{WireUpdate: wire, SourcePeerIP: settings.Address, ReceivedAt: time.Now()}
	fixtureForwardOrigin(f.t, update, f.live.peer, f.live.session)
	f.r.recentUpdates.Add(update)
	f.r.recentUpdates.Activate(route.MsgID, 1)
	adapter := &reactorAPIAdapter{r: f.r}
	require.NoError(f.t, adapter.forwardUpdateCore(update, route.MsgID, []*Peer{f.dst}, replayFenceSource(f.live.peer, false)))
	return route
}

// store sets the only page of the receive store, each route with its own message.
func (f *policyFence) store(routes ...rpc.StoredRoute) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pages = [][]rpc.StoredRoute{routes}
}

// replacePolicy publishes a policy that denies the prefixes given, with no reject
// between it and the one before.
func (f *policyFence) replacePolicy(denied ...string) {
	f.deny(denied...)
	f.dst.mu.Lock()
	f.dst.noteExportPolicyChangeLocked()
	f.dst.mu.Unlock()
	f.dst.refreshForwardFacts()
}

func (f *policyFence) settle() {
	f.t.Helper()
	require.NoError(f.t, f.r.fwdPool.settlePeerForKey(f.context(), f.dst.fwdKey()))
}

func (f *policyFence) raise() { f.dst.initialUpdateOwed.Store(true) }

func (f *policyFence) lower() {
	f.t.Helper()
	f.dst.initialUpdateOwed.Store(false)
	f.dst.wakeForwardOverflow()
	f.settle()
}

// TestParkedForwardsFollowADirectPolicyChange replaces the export policy of a client
// whose fence is up by another accepting one, with live changes in its queue, and runs
// the pass over the stored routes that follows such a commit. The fence then falls.
//
// VALIDATES: no announcement of the queue is written that only the earlier policy
// judged. The pass sends the routes that the new policy accepts. A queued withdrawal is
// written, unless the client holds what the new policy sent from the same UPDATE or a
// later one. A pass that failed drops nothing.
// PREVENTS: a route sent after the operator denied it, a withdrawn route that the client
// keeps, and a route that the client loses although the policy accepts it.
func TestParkedForwardsFollowADirectPolicyChange(t *testing.T) {
	const prefix = endedReloadLiveOne
	const announced, withdrawn = "+" + prefix, "-" + prefix
	for _, tc := range []struct {
		name   string
		run    func(f *policyFence) error // Up to the end of the pass.
		during []string                   // On the wire while the fence is up.
		after  []string                   // On the wire once it fell.
	}{
		{name: "the new policy denies the route", run: func(f *policyFence) error {
			f.raise()
			f.store(f.change(prefix, false))
			requireOverflowOwed(f.t, f.dst, 1)
			f.replacePolicy(prefix)
			return f.pass(f.context())
		}, during: []string{}, after: []string{}},
		{name: "the new policy accepts the route", run: func(f *policyFence) error {
			f.raise()
			f.store(f.change(prefix, false))
			requireOverflowOwed(f.t, f.dst, 1)
			f.replacePolicy()
			return f.pass(f.context())
		}, during: []string{announced}, after: []string{announced}},
		{name: "a withdrawal waits", run: func(f *policyFence) error {
			f.change(prefix, false)
			f.settle()
			f.raise()
			f.change(prefix, true)
			requireOverflowOwed(f.t, f.dst, 1)
			f.replacePolicy()
			return f.pass(f.context())
		}, during: []string{announced}, after: []string{announced, withdrawn}},
		{name: "a withdrawal and a new version wait", run: func(f *policyFence) error {
			f.change(prefix, false)
			f.settle()
			f.raise()
			f.change(prefix, true)
			f.store(f.change(prefix, false))
			requireOverflowOwed(f.t, f.dst, 2)
			f.replacePolicy()
			return f.pass(f.context())
		}, during: []string{announced, announced}, after: []string{announced, announced}},
		{name: "only the earlier policy denied the route", run: func(f *policyFence) error {
			f.deny(prefix)
			f.raise()
			f.store(f.change(prefix, false))
			requireOverflowOwed(f.t, f.dst, 1)
			f.replacePolicy()
			return f.pass(f.context())
		}, during: []string{announced}, after: []string{announced}},
		{name: "the pass failed", run: func(f *policyFence) error {
			f.raise()
			f.store(f.change(prefix, false))
			requireOverflowOwed(f.t, f.dst, 1)
			f.replacePolicy()
			ended, cancel := context.WithCancel(f.context())
			cancel()
			require.ErrorIs(f.t, f.pass(ended), context.Canceled)
			return nil
		}, during: []string{}, after: []string{announced}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFence(t)
			require.NoError(t, tc.run(f))
			require.True(t, f.dst.forwardOrderHold(false), "the fence is still up")
			require.Equal(t, tc.during, wireRoutes(t, f.conn))
			f.lower()
			require.Equal(t, tc.after, wireRoutes(t, f.conn))
		})
	}
}

// pass offers the stored routes again under the policy in force, as the worker does
// after a commit that changed it.
func (f *policyFence) pass(ctx context.Context) error {
	return f.dst.replayNonSelectedRoutes(ctx, f.session, false)
}

// redefine changes what the export filter of the client answers, as a filter plugin does
// in a commit: it tells the reactor at apply and at commit. It then runs the pass that the
// commit queued, as the worker does.
func (f *policyFence) redefine(denied ...string) {
	f.t.Helper()
	f.r.mu.Lock()
	f.r.publishPeersLocked() // The fixture fills the peer map by hand.
	f.r.mu.Unlock()
	f.deny(denied...)
	refs := []string{answerPlugin + ":" + exportLibraryFilter}
	f.r.onFilterDefinitionChanged(bgpevents.FilterDefinitionChanged{Refs: refs, Phase: bgpevents.FilterDefinitionPhaseApply})
	require.Zero(f.t, f.r.exportReconcile.pendingCount(), "an apply queues no pass")
	f.r.onFilterDefinitionChanged(bgpevents.FilterDefinitionChanged{Refs: refs, Phase: bgpevents.FilterDefinitionPhaseCommit})
	f.runQueuedPass()
}

// runQueuedPass runs the one pass that waits for the worker, which is the client's.
func (f *policyFence) runQueuedPass() {
	f.t.Helper()
	require.Equal(f.t, 1, f.r.exportReconcile.pendingCount())
	require.Same(f.t, f.dst, f.r.exportReconcile.takeNext())
	f.r.reconcilePeerExportPolicyWithContext(f.context(), f.dst)
}

// TestForwardsFollowADefinitionChange changes the definition of the client's export
// filter, not its policy, while its fence is up and a route that the new definition
// denies waits. The source then sends another route.
//
// VALIDATES: the route that waited is not sent, and the later route reaches the client.
// Nothing but the pass rebuilds the forwarding facts.
// PREVENTS: a client that gets no new route after such a commit until its session
// restarts, because the pass settled a generation that no forward carries.
func TestForwardsFollowADefinitionChange(t *testing.T) {
	f := newPolicyFence(t)
	f.raise()
	f.store(f.change(endedReloadLiveOne, false))
	requireOverflowOwed(t, f.dst, 1)
	f.redefine(endedReloadLiveOne)
	require.Empty(t, wireRoutes(t, f.conn))
	f.lower()
	require.Empty(t, wireRoutes(t, f.conn), "the new definition denies the route that waited")

	f.change(endedReloadLiveTwo, false)
	f.settle()
	require.Equal(t, []string{"+" + endedReloadLiveTwo}, wireRoutes(t, f.conn))
}

// TestRestoredExportDoesNotWaitForItsTransaction makes the export policy of a client
// accept again while the same transaction changes the import policy of a source, once
// when it applies the change and once when it undoes a reject.
//
// VALIDATES: the client is sent the routes of the other source at once. Its next pass is
// queued when the transaction ends, not before, and sends the source that was left out.
// PREVENTS: a commit that waits for its own end until it runs out of time, a rollback that
// closes the client's session for the same reason, and a client that stays without the
// routes that an abort gives back.
func TestRestoredExportDoesNotWaitForItsTransaction(t *testing.T) {
	const tx = "tx-restored"
	for _, tc := range []struct {
		name     string
		undo     bool
		accepted bool
	}{
		{name: "applied", accepted: true},
		{name: "undone", undo: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPolicyFence(t)
			require.False(t, f.dst.ordinarySelectedExport())
			adapter := &reactorAPIAdapter{r: f.r}
			accepting := f.dst.settingsSnapshot().ExportPolicy
			swap := func(policy filterapi.Policy, journal *rfc8212TxJournal) error {
				next := f.dst.settingsSnapshot()
				next.ExportPolicy = policy
				return adapter.swapPeerSettingsJournaled([]peerSettingsSwap{{key: f.dst.Settings().PeerKey(), next: next,
					apply: func(dst, src *PeerSettings) { dst.ExportPolicy = src.ExportPolicy }}}, journal)
			}
			reject := newExportReconcileTxJournal(tx)
			require.NoError(t, swap(mustPolicy(t, nil, routepolicy.FinalReject), reject))

			decided := f.route(f.live, endedReloadLiveOne)
			open := f.route(f.other, endedReloadOther)
			f.serve([]rpc.StoredRoute{decided})
			f.leaveOut(f.other.peer.addrString)
			restored := make(chan error, 1)
			go func() {
				if tc.undo {
					restored <- errors.Join(reject.Rollback()...)
					return
				}
				restored <- swap(accepting, newExportReconcileTxJournal(tx))
			}()
			require.NoError(t, handoverResult(t, restored))
			require.Same(t, f.session, f.dst.currentSession())
			require.Equal(t, []string{"+" + endedReloadLiveOne}, wireRoutes(t, f.conn))
			require.Zero(t, f.r.exportReconcile.pendingCount(), "the transaction is still open")

			f.serve([]rpc.StoredRoute{decided, open})
			f.leaveOut("")
			f.r.CompleteExportReconcileTx(tx, tc.accepted)
			f.runQueuedPass()
			require.Equal(t, []string{"+" + endedReloadLiveOne, "+" + endedReloadOther}, wireRoutes(t, f.conn))
			f.r.CompleteExportReconcileTx(tx, tc.accepted)
			require.Zero(t, f.r.exportReconcile.pendingCount(), "the pass is owed once")
		})
	}
}

// TestPolicyPassNamesASourceOutsideTheStore replaces the export policy while a route waits
// whose source does not send its UPDATEs to the receive store.
//
// VALIDATES: the route is not sent, and one warning names its source and the setting that
// gives the store its routes. A source that the store receives is not named.
// PREVENTS: a route that is lost without a message, and a warning at every commit of a
// router whose sources all reach the store.
func TestPolicyPassNamesASourceOutsideTheStore(t *testing.T) {
	for _, outside := range []bool{false, true} {
		t.Run(strconv.FormatBool(outside), func(t *testing.T) {
			f := newPolicyFence(t)
			if outside {
				setTestPeerBus(t, f.live.peer, testBusNone())
			}
			logs := captureReconcileReactorWarnings(t)
			f.raise()
			f.change(endedReloadLiveOne, false)
			requireOverflowOwed(t, f.dst, 1)
			f.replacePolicy()
			require.NoError(t, f.pass(f.context()))
			f.lower()
			require.Empty(t, wireRoutes(t, f.conn))
			if !outside {
				require.Empty(t, logs.String())
				return
			}
			require.Contains(t, logs.String(), `"source":"`+f.live.peer.addrString+`"`)
			require.Contains(t, logs.String(), codeDoctorBGPConfigNotInEffect)
			require.Contains(t, logs.String(), "send message bgp:update to "+plugin.EndpointPath(endedReloadStore))
			require.Equal(t, 1, strings.Count(logs.String(), "\n"))
		})
	}
}

// TestPolicyPassWaitsForAcceptedUpdates replaces the policy while an UPDATE that Ze
// forwarded has not reached the receive store.
//
// VALIDATES: the pass reads the store after that UPDATE reached the plugins, and the
// client is sent its route.
// PREVENTS: a route lost because the pass drops the queued announcement without having
// read the route that replaces it.
func TestPolicyPassWaitsForAcceptedUpdates(t *testing.T) {
	f := newPolicyFence(t)
	f.raise()
	route := f.change(endedReloadLiveOne, false)
	requireOverflowOwed(t, f.dst, 1)
	publication := f.live.peer.acceptedReceive(route.MsgID)
	f.replacePolicy()

	ctx := f.context()
	passed := make(chan error, 1)
	go func() { passed <- f.pass(ctx) }()
	select {
	case err := <-passed:
		t.Fatalf("the pass did not wait for the UPDATE: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	f.store(route)
	publication.complete(route.MsgID)
	require.NoError(t, handoverResult(t, passed))
	f.lower()
	require.Equal(t, []string{"+" + endedReloadLiveOne}, wireRoutes(t, f.conn))
}
