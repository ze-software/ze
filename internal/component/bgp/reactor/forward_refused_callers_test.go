// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn
// Related: forward_refused_outcome_test.go -- what each caller answers for a refused route
// Related: forward_refused_paths_test.go -- the same refusal across contexts and families

package reactor

import (
	"encoding/hex"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSelectedRefusedRouteWithdrawsHeldVersion selects a second version of a
// route that is too large for the peer.
//
// VALIDATES: RFC 8654 Section 4: the version the peer holds is withdrawn, and
// the selector is told that the new one was suppressed.
// PREVENTS: the peer keeping the first version after the selection moved on.
func TestSelectedRefusedRouteWithdrawsHeldVersion(t *testing.T) {
	f := newSelectedWriterFixture(t, false)
	first := f.route(t, 1, "192.0.2.79", 0, false)
	out, err := f.send(t, t.Context(), first)
	require.NoError(t, err)
	require.Len(t, out.Results, 1)
	require.Equal(t, rpc.SelectedWritten, out.Results[0].Outcome, "setup: the peer holds the first version")

	second := first
	second.Revision = 2
	stored := *first.Route
	stored.AttrHex += hex.EncodeToString(communitiesAttr(1100))
	second.Route = &stored
	out, err = f.send(t, t.Context(), second)
	require.NoError(t, err)
	require.Len(t, out.Results, 1)
	assert.Equal(t, rpc.SelectedSuppressed, out.Results[0].Outcome)

	bodies := updateBodies(t, f.conn.written())
	require.Len(t, bodies, 2, "the first version, then its withdrawal")
	assert.True(t, bodyIsReachable(bodies[0]))
	assert.False(t, bodyIsReachable(bodies[1]))
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("198.18.7.0/24")}, updatePrefixes(t, bodies[1], true))
	f.peer.adjOut.mu.Lock()
	held := len(f.peer.adjOut.routes)
	f.peer.adjOut.mu.Unlock()
	assert.Zero(t, held, "the route leaves the Adj-RIB-Out")
	assert.Equal(t, uint64(1), refusedPathCount(f.peer, forwardSizeExceeded))
}

// TestAIGPRefusedReadvertisementKeepsClaim changes the metric of a route whose
// new form cannot be built.
//
// VALIDATES: the held version, which carries the old metric, is withdrawn once,
// and the queued withdrawal owns the replay claim until the worker is done.
// PREVENTS: the claim going back while the withdrawal is queued, which lets a
// second pass queue the same replay again.
func TestAIGPRefusedReadvertisementKeepsClaim(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	open := sync.OnceFunc(func() { close(release) })
	f := newAIGPReplayFixture(t, func(items []fwdItem) {
		for i := range items {
			if items[i].aigpReplay != nil {
				select {
				case entered <- struct{}{}:
				default:
				}
				<-release
				return
			}
		}
	})
	t.Cleanup(open)
	f.metric(7)
	f.forward(t, f.receive(t, f.body(t, 100)))
	f.waitBatch(t)

	delete(f.r.attrModHandlers, uint8(attribute.AttrAIGP))
	f.metric(11)
	f.r.readvertiseAIGP()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the refused re-advertisement queued no withdrawal")
	}
	f.r.aigp.mu.Lock()
	claims := 0
	for _, ad := range f.r.aigp.advertised {
		if ad.queued.set {
			claims++
		}
	}
	f.r.aigp.mu.Unlock()
	assert.Equal(t, 1, claims, "the queued withdrawal holds the claim")
	// The worker is held, so another pass meets the same claim.
	f.r.readvertiseAIGP()

	open()
	f.waitBatch(t)
	bodies := aigpSocketBodies(t, f.conn)
	require.Len(t, bodies, 2, "the first version, then one withdrawal")
	assert.False(t, bodyIsReachable(bodies[1]))
	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.20.0.0/24")}, updatePrefixes(t, bodies[1], true))
	f.r.aigp.mu.Lock()
	assert.Empty(t, f.r.aigp.advertised, "the peer holds nothing to re-advertise")
	f.r.aigp.mu.Unlock()
}

// TestReplayPlanCapturesRefusal forwards into a replay plan, which stages the
// result for the caller and writes nothing.
//
// VALIDATES: a refused route is captured as its withdrawal and marks the plan
// denied, and a plan that captured nothing answers an error.
// PREVENTS: a replay whose filter failed being taken as completed.
func TestReplayPlanCapturesRefusal(t *testing.T) {
	fam := family.IPv4Unicast
	plan := func(t *testing.T, f *ownershipRailFixture, body []byte) (*replayForwardPlan, error) {
		t.Helper()
		update := f.publish(t, f.source, f.ctxID, body)
		info, err := originalCachedSource(update)
		require.NoError(t, err)
		staged := &replayForwardPlan{session: f.destination.session}
		info.replayPlan = staged
		return staged, (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
	}

	t.Run("too large", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		f.send(t, "cached", f.source, f.ctxID, ownershipRailBody(fam, false, refusedOutcomeA, 1))
		f.await(t, 1, refusedOutcomeA)

		before := len(f.conn.written())
		staged, err := plan(t, f, refusedUpdatePad(t, ownershipRailBody(fam, false, refusedOutcomeA, 2), 1100))
		require.ErrorIs(t, err, errForwardWithdrawn)
		require.Len(t, staged.bodies, 1)
		assert.False(t, bodyIsReachable(staged.bodies[0]), "the plan holds the withdrawal")
		assert.Len(t, updatePrefixes(t, staged.bodies[0], true), 1)
		assert.True(t, staged.denied)
		assert.Len(t, f.conn.written(), before, "a plan writes nothing")
	})

	t.Run("only a carried withdrawal is staged", func(t *testing.T) {
		f := ownershipRailNew(t, nil)
		failing := failingAnswerTransport(errors.New("the filter plugin is gone"))
		f.r.filterTransportSeam = failing
		f.r.orderedEgressSteps = buildOrderedEgressSteps()
		f.destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
		f.destination.refreshForwardFacts()

		staged, err := plan(t, f, refusedOutcomeMixed(t, refusedOutcomeA, ownershipRailBody(fam, false, refusedOutcomeB, 2)))
		require.NotZero(t, failing.calls(), "setup: the export filter was asked and failed")
		require.ErrorIs(t, err, errNoEstablishedPeersToForwardTo)
		assert.Empty(t, staged.bodies)
	})
}

// refuseNextProvenance makes the next path provenance of a forwarded UPDATE
// unavailable once, which is how prepareFwdPolicy fails on an announcement. No
// forward worker of the fixture may be running.
func refuseNextProvenance(t *testing.T, r *Reactor) {
	t.Helper()
	forwardSocketBarrier(t, r)
	build := fwdProvenancePool.New
	var once sync.Once
	fwdProvenancePool = sync.Pool{New: func() any {
		var entry any
		once.Do(func() { entry = "not a provenance" })
		if entry != nil {
			return entry
		}
		return build()
	}}
	t.Cleanup(func() {
		forwardSocketBarrier(t, r)
		fwdProvenancePool = sync.Pool{New: build}
	})
}

// TestForwardUnrecordedPathWithdraws forwards a route whose source path cannot
// be recorded for the writer, after its body was built.
//
// VALIDATES: RFC 4271 Section 9.1.3: the version the peer holds is withdrawn
// under the identifier it was announced with, on both rails.
// PREVENTS: the refusal leaving the earlier version with the peer.
func TestForwardUnrecordedPathWithdraws(t *testing.T) {
	fam := family.IPv4Unicast
	for _, rail := range refusedUpdateRails {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			// The fast rail forwards to every peer, in map order. The failure below
			// is injected once, so the peer under test is the only destination.
			f.r.mu.Lock()
			delete(f.r.peers, f.other.Settings().PeerKey())
			f.r.mu.Unlock()
			ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: true})
			ctxID, err := bgpctx.Registry.Register(ctx)
			require.NoError(t, err)
			refusedUpdateNegotiate(f.destination, ctx, ctxID, fam, false)
			raw := ownershipRailNative(fam, 7, 1, false, 0)
			f.send(t, rail, f.source, ctxID, ownershipRailBody(fam, false, raw, 1))
			f.await(t, 1, raw[4:])

			refuseNextProvenance(t, f.r)
			update := f.publish(t, f.source, ctxID, ownershipRailBody(fam, false, raw, 2))
			if rail == "cached" {
				info, infoErr := originalCachedSource(update)
				require.NoError(t, infoErr)
				got := (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info)
				require.ErrorIs(t, got, errForwardWithdrawn)
			} else {
				skipped, _ := reactorForwardRS(f.r, update, f.id, f.source.Settings().Address, f.source)
				require.Empty(t, skipped, "setup: the fast rail judges the UPDATE itself")
				f.flush(t)
			}
			f.markerWithContext(t, rail, ctxID, 90)

			got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
			require.Len(t, got, 2, "the first version, then its withdrawal: %+v", got)
			assert.True(t, got[1].withdraw)
			assert.Equal(t, got[0].key, got[1].key)
			assert.Equal(t, got[0].path, got[1].path, "under the identifier it was announced with")
			assert.Equal(t, uint64(1), refusedPathCount(f.destination, forwardRecoveryFailed))
		})
	}
}

// overwriteReturnedBuffers waits until gate holds the destination's worker,
// before anything is written, then overwrites every slot of pool that is not on
// loan. It returns the number of slots on loan.
func overwriteReturnedBuffers(t *testing.T, gate *ownershipRailGate, pool *peerPool) int {
	t.Helper()
	select {
	case <-gate.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("no message reached the held worker")
	}
	pool.mu.Lock()
	defer pool.mu.Unlock()
	onLoan := 0
	for i, lent := range pool.lent {
		if lent {
			onLoan++
			continue
		}
		slot := pool.backing[i*pool.bufSize : (i+1)*pool.bufSize]
		for j := range slot {
			slot[j] = 0xDB
		}
	}
	return onLoan
}

// TestForwardKeepsEditBufferUntilWritten holds the worker of a message whose
// body lives in a pooled edit buffer, and overwrites every buffer that is free.
//
// VALIDATES: the peer receives the edited route intact, so its buffer was still
// on loan while the message waited.
// PREVENTS: an edit buffer going back before its message is written, which puts
// another route's bytes on the wire.
func TestForwardKeepsEditBufferUntilWritten(t *testing.T) {
	fam := family.IPv4Unicast
	gate := ownershipRailNewGate()
	f := ownershipRailNew(t, gate)
	key := fwdKey{peerAddr: f.destination.Settings().PeerKey()}
	f.r.fwdPool.registerOutgoingPool(key, message.MaxMsgLen)
	f.destination.settings.LocalAddress = netip.MustParseAddr("10.0.0.254")
	f.destination.settings.ExportPolicy = setExportNextHopSelf(mustPolicy(t, nil, routepolicy.FinalAccept))
	f.destination.refreshForwardFacts()

	gate.armed.Store(true)
	update := f.publish(t, f.source, f.ctxID, ownershipRailBody(fam, false, refusedOutcomeA, 2))
	info, err := originalCachedSource(update)
	require.NoError(t, err)
	require.NoError(t, (&reactorAPIAdapter{r: f.r}).forwardUpdateCore(update, f.id, []*Peer{f.destination}, info))
	pool := f.r.fwdPool.outgoingPool(key)
	onLoan := overwriteReturnedBuffers(t, gate, pool)
	gate.release()
	f.marker(t, "cached", 90)

	events := refusedUpdateEvents(t, f.conn.written(), f.destination.sendCtx.Load(), fam, message.MaxMsgLen)
	require.Len(t, events, 1, "the edited route: %+v", events)
	assert.False(t, events[0].withdraw)
	assert.Equal(t, byte(2), events[0].origin)
	assert.Equal(t, 1, onLoan, "the edit is on loan until its message is written")
	require.Eventually(t, func() bool { return pool.available() == pool.size() },
		5*time.Second, 5*time.Millisecond, "every pooled buffer goes back")
}
