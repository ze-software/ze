// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: peer_readiness.go -- awaitFilterData
// Related: peer_admin_test.go -- the administrative hold, and countingListener

package reactor

import (
	"context"
	"net"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	bgpserver "github.com/ze-software/ze/internal/component/bgp/server"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	testFilterWaitReason = "no prefix list is stored for AS65001"
	testFilterWaitFix    = "ze update test-list"
	testFilterWaitDetail = testFilterWaitReason + "; fix: " + testFilterWaitFix
)

// scriptedReadiness is a peerReadinessSource the test answers for. Safe for
// concurrent use.
type scriptedReadiness struct {
	mu         sync.Mutex
	verdict    bgpserver.PeerReadiness
	silent     bool // PeerReady answers only when its ctx ends
	peersWait  bool
	undeclared bool   // the plugins of a template declared no filter
	free       bool   // the filters of a compiled chain hold nobody back
	onDeclared func() // runs once, inside the next FilterPeersWait
	onAsked    func() // runs once, inside the next PeerReady and before its answer
	asked      []bgpserver.PeerReadyQuestion
}

func (s *scriptedReadiness) PeerReady(ctx context.Context, question *bgpserver.PeerReadyQuestion) bgpserver.PeerReadiness {
	s.mu.Lock()
	s.asked = append(s.asked, *question)
	run := s.onAsked
	s.onAsked = nil
	s.mu.Unlock()
	if run != nil {
		run()
	}
	s.mu.Lock()
	verdict, silent := s.verdict, s.silent
	s.mu.Unlock()
	if silent {
		<-ctx.Done()
	}
	return verdict
}

func (s *scriptedReadiness) PluginPeersWait(string) (peersWait, declared bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.peersWait, !s.undeclared
}

// declare sets what the plugins of a template said about their filters.
func (s *scriptedReadiness) declare(peersWait, declared bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peersWait, s.undeclared = peersWait, !declared
}

// FilterPeersWait says every filter of a compiled chain holds its peers back,
// unless free is set.
func (s *scriptedReadiness) FilterPeersWait(string, string) (peersWait, declared bool) {
	s.mu.Lock()
	peersWait, run := !s.free, s.onDeclared
	s.onDeclared = nil
	s.mu.Unlock()
	if run != nil {
		run()
	}
	return peersWait, true
}

// answer sets what the next questions get.
func (s *scriptedReadiness) answer(answer rpc.PeerReadyAnswer, silent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.silent = silent
	s.verdict = bgpserver.PeerReadiness{Answer: answer}
	if answer == rpc.PeerReadyWait {
		s.verdict.Plugin, s.verdict.Reason, s.verdict.Fix = "lists", testFilterWaitReason, testFilterWaitFix
	}
}

func (s *scriptedReadiness) questions() []bgpserver.PeerReadyQuestion {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

// waitingPeer returns a peer that dials a local listener, runs the external
// import filter lists:import, and is told to wait. Its reconnect delay is an
// hour, so a dial after a failed one can only come from a start that owes no
// backoff.
func waitingPeer(t *testing.T) (*Peer, *scriptedReadiness, func() int32) {
	t.Helper()
	port, conns := countingListener(t)
	settings := NewPeerSettings(mustParseAddr("127.0.0.1"), 65000, 65001, 0x01010101)
	settings.Name, settings.GroupName = "edge1", "transit"
	settings.Port = port
	settings.Connection = ConnectionActive
	settings.ImportPolicy = compiledPolicy(t, routepolicy.Ref{Name: "lists:import"})

	source := &scriptedReadiness{}
	source.answer(rpc.PeerReadyWait, false)
	r := New(&Config{})
	r.readiness = source
	peer := NewPeer(settings)
	peer.SetReactor(r)
	peer.setReconnectDelay(time.Hour, time.Hour)
	return peer, source, conns.Load
}

func awaitPeerState(t *testing.T, peer *Peer, want PeerState) {
	t.Helper()
	require.Eventually(t, func() bool { return peer.State() == want },
		5*time.Second, 5*time.Millisecond, "the peer reaches %s", want)
}

// TestPeerParkedBeforeDial runs a peer whose import filter has no data yet.
//
// VALIDATES: AC-1: the peer opens no TCP connection, reads idle-hold with the
// reason filter-data-wait and the plugin's reason and fix, and dials as soon as
// the plugin says ready, with no backoff.
// PREVENTS: a session whose first routes meet a filter that cannot judge them.
func TestPeerParkedBeforeDial(t *testing.T) {
	peer, source, dialed := waitingPeer(t)
	defer startAndStop(t, peer)()

	awaitPeerState(t, peer, PeerStateIdleHold)
	assert.Never(t, func() bool { return dialed() > 0 },
		300*time.Millisecond, 20*time.Millisecond, "a waiting peer must not dial")
	info := onlyPeerReason(t, peerReasonAdapter(peer))
	assert.Equal(t, plugin.PeerStateReasonFilterDataWait, info.StateReason)
	assert.Equal(t, testFilterWaitDetail, info.ReasonDetail)
	assert.True(t, info.NextRetry.IsZero(), "the peer waits for data, not for a retry")
	assert.Equal(t, bgpserver.PeerReadyQuestion{
		Peer: "edge1", Group: "transit", Address: mustParseAddr("127.0.0.1"), RemoteAS: 65001,
		Filters: []bgpserver.PeerFilter{{Plugin: "lists", Filter: "import"}},
	}, source.questions()[0])

	source.answer(rpc.PeerReadyStart, false)
	peer.wakeReadiness()
	require.Eventually(t, func() bool { return dialed() > 0 },
		5*time.Second, 5*time.Millisecond, "a ready peer dials at once")
	assert.NotEqual(t, plugin.PeerStateReasonFilterDataWait, onlyPeerReason(t, peerReasonAdapter(peer)).StateReason)
}

// TestPeerParkedAsksAgain reads what makes a waiting peer ask again.
//
// VALIDATES: a notice and filterDataAskInterval each lead to one more question,
// a connection that arrives is kept with no message on it and asks for itself,
// and each answer of wait keeps the peer from dialing.
// PREVENTS: a peer that stays down after its data arrived because a notice was
// lost, and a neighbor refused while Ze waits for a list.
func TestPeerParkedAsksAgain(t *testing.T) {
	peer, source, dialed := waitingPeer(t)
	peer.settings.Connection = ConnectionBoth
	clk := newBackoffClock()
	peer.SetClock(clk)
	defer startAndStop(t, peer)()

	require.Equal(t, filterDataAskInterval, clk.awaitWait(t))
	require.Len(t, source.questions(), 1)

	peer.wakeReadiness()
	require.Equal(t, filterDataAskInterval, clk.awaitWait(t), "the notice")
	require.Len(t, source.questions(), 2)

	clk.release()
	require.Equal(t, filterDataAskInterval, clk.awaitWait(t), "the interval")
	require.Len(t, source.questions(), 3)

	client, server := net.Pipe()
	defer client.Close() //nolint:errcheck // test cleanup
	peer.setInboundConnection(server)
	require.Equal(t, filterDataAskInterval, clk.awaitWait(t), "the connection asks for itself")
	require.Len(t, source.questions(), 4)
	delayOpenNoBytes(t, client)
	assert.Equal(t, plugin.PeerStateReasonFilterDataWait, onlyPeerReason(t, peerReasonAdapter(peer)).StateReason)
	assert.Zero(t, dialed())
}

// TestPeerParkedEndsAtOnce changes a waiting peer from outside, while it is
// parked and while its question is unanswered.
//
// VALIDATES: AC-9 and AC-10: a stop ends the peer, a disable turns the wait
// into the administrative hold, an enable asks again, and a commit that removes
// the filter starts the peer, each without waiting for the interval or for the
// plugin.
// PREVENTS: a commit or a stop that hangs behind a silent plugin.
func TestPeerParkedEndsAtOnce(t *testing.T) {
	for name, silent := range map[string]bool{"parked": false, "asking": true} {
		start := func(t *testing.T) (*Peer, *scriptedReadiness, func() int32) {
			t.Helper()
			peer, source, dialed := waitingPeer(t)
			source.answer(rpc.PeerReadyWait, silent)
			t.Cleanup(startAndStop(t, peer))
			require.Eventually(t, func() bool { return len(source.questions()) > 0 },
				5*time.Second, 5*time.Millisecond, "the peer asks")
			if !silent {
				awaitPeerState(t, peer, PeerStateIdleHold)
			}
			return peer, source, dialed
		}
		t.Run(name+"/stop", func(t *testing.T) {
			peer, _, dialed := start(t)
			peer.Stop()
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			require.NoError(t, peer.Wait(ctx))
			assert.Zero(t, dialed())
		})
		t.Run(name+"/disable and enable", func(t *testing.T) {
			peer, source, dialed := start(t)
			require.NoError(t, peer.Disable("maintenance"))
			awaitPeerState(t, peer, PeerStateIdleHold)
			assert.Equal(t, plugin.PeerStateReasonOperatorShutdown, onlyPeerReason(t, peerReasonAdapter(peer)).StateReason)
			source.answer(rpc.PeerReadyStart, false)
			assert.Never(t, func() bool { return dialed() > 0 },
				200*time.Millisecond, 20*time.Millisecond, "a disabled peer must not dial")
			peer.Enable()
			require.Eventually(t, func() bool { return dialed() > 0 }, 2*time.Second, 5*time.Millisecond)
		})
		t.Run(name+"/commit", func(t *testing.T) {
			peer, _, dialed := start(t)
			next := *peer.Settings()
			next.ImportPolicy = compiledPolicy(t)
			mustApplyHotSwappableSettings(t, peer, &next, func(dst, src *PeerSettings) { dst.ImportPolicy = src.ImportPolicy })
			require.Eventually(t, func() bool { return dialed() > 0 }, 2*time.Second, 5*time.Millisecond)
		})
	}
}

// TestPeerWithoutFiltersAsksNothing runs a peer whose import chain has no
// external filter.
//
// VALIDATES: AC-6: no question is asked and the peer dials.
// PREVENTS: a peer that uses no filter plugin depending on one.
func TestPeerWithoutFiltersAsksNothing(t *testing.T) {
	peer, source, dialed := waitingPeer(t)
	peer.settings.ImportPolicy = compiledPolicy(t)
	defer startAndStop(t, peer)()
	require.Eventually(t, func() bool { return dialed() > 0 }, 5*time.Second, 5*time.Millisecond)
	assert.Empty(t, source.questions())
}

// TestDynamicPeerReadinessNeedsAS asks about a listen-range peer, whose AS
// number only its OPEN gives.
//
// VALIDATES: a template that names a plugin holding its peers back answers
// needs-as with no plugin asked, one that names no such plugin may start, and a
// compiled group chain is asked about with no AS number, even after a session
// resolved one.
// PREVENTS: a listen-range peer that starts unfiltered, or one held by a filter
// that never asked for it.
func TestDynamicPeerReadinessNeedsAS(t *testing.T) {
	ask := func(t *testing.T, policy filterapi.Policy, peersWait bool) (bgpserver.PeerReadiness, *scriptedReadiness) {
		t.Helper()
		settings := NewPeerSettings(mustParseAddr("192.0.2.7"), 65000, 0, 0x01010101)
		settings.IsDynamic = true
		settings.ImportPolicy = policy
		source := &scriptedReadiness{peersWait: peersWait}
		source.answer(rpc.PeerReadyStart, false)
		r := New(&Config{})
		r.readiness = source
		peer := NewPeer(settings)
		peer.SetReactor(r)
		peer.ctx = t.Context()
		peer.settings.PeerAS = 65001
		verdict, answered := peer.askFilterData(peer.ctx, 0)
		require.True(t, answered)
		return verdict, source
	}
	template := mustPolicy(t, []routepolicy.Ref{{Name: "lists:AS$remote_as"}}, routepolicy.FinalAccept).
		WithTemplated(recordingTemplated{})

	verdict, source := ask(t, template, true)
	assert.Equal(t, rpc.PeerReadyNeedsAS, verdict.Answer)
	assert.Empty(t, source.questions())
	assert.Contains(t, filterWaitDetail(&verdict), "AS number")

	verdict, _ = ask(t, template, false)
	assert.Equal(t, rpc.PeerReadyStart, verdict.Answer)

	_, source = ask(t, compiledPolicy(t, routepolicy.Ref{Name: "lists:import"}), true)
	require.Len(t, source.questions(), 1)
	assert.Zero(t, source.questions()[0].RemoteAS)
}

// TestStateReasonFilterDataWait reads the reason a waiting peer reports.
//
// VALIDATES: the wait shows as filter-data-wait with its detail and no retry
// time, over an older dial failure, and the administrative hold wins over it.
// PREVENTS: an operator sent after a connection fault, or a plugin's data, that
// is not what keeps the peer down.
func TestStateReasonFilterDataWait(t *testing.T) {
	assert.Equal(t, "filter-data-wait", plugin.PeerStateReasonFilterDataWait.String())

	peer := NewPeer(NewPeerSettings(mustParseAddr("192.0.2.1"), 65000, 65001, 0x01010101))
	peer.dialFailure = peerDialFailure{reason: plugin.PeerStateReasonConnectRefused, detail: "refused", at: time.Now()}
	adapter := peerReasonAdapter(peer)

	assert.True(t, peer.setFilterWait(testFilterWaitDetail))
	assert.False(t, peer.setFilterWait(testFilterWaitDetail), "the same reason is no news")
	info := onlyPeerReason(t, adapter)
	assert.Equal(t, plugin.PeerStateReasonFilterDataWait, info.StateReason)
	assert.Equal(t, testFilterWaitDetail, info.ReasonDetail)
	assert.True(t, info.NextRetry.IsZero())

	require.NoError(t, peer.Disable("maintenance"))
	assert.Equal(t, plugin.PeerStateReasonOperatorShutdown, onlyPeerReason(t, adapter).StateReason)

	peer.Enable()
	peer.setFilterWait("")
	assert.Equal(t, plugin.PeerStateReasonNone, onlyPeerReason(t, adapter).StateReason)
}
