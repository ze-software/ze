// Design: docs/guide/graceful-restart.md -- a cleanup that a plugin refused is asked for again.
// Related: owed_removals.go -- the record of the refused cleanups and the worker that repeats them.
package gr

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// refusedCleanup is a bgp-gr whose engine can refuse a cleanup, as it does when a
// client of bgp-rs is too slow. The cleanup hook of the other tests cannot refuse.
type refusedCleanup struct {
	gp     *grPlugin
	issues *issuequeue.Queue
	pub    *grTestPublisher

	mu       sync.Mutex
	refuse   bool
	refusal  func(command string) error // how bgp-rib answers a command, nil for "done"
	applied  func()                     // runs while a cleanup that will succeed is being applied
	commands []string
	cleanups []retention.Cleanup
	asked    []time.Time // when each cleanup was asked for
}

func newRefusedCleanup(t *testing.T) *refusedCleanup {
	t.Helper()
	gp, pub, issues := newDoctorTestGRPlugin(t)
	gp.removalOwed = make(chan struct{}, 1)
	gp.emitHook = func(string) {}
	r := &refusedCleanup{gp: gp, pub: pub, issues: issues, refuse: true}
	bridge := rpc.NewDirectBridge()
	bridge.SetDispatchCommandArgs(func(_ context.Context, command string, args []string, _ string) (*rpc.DispatchCommandOutput, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.commands = append(r.commands, command+" "+strings.Join(args, " "))
		if r.refusal != nil {
			if err := r.refusal(command); err != nil {
				return nil, err
			}
		}
		return &rpc.DispatchCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"earlier-connections":[]}`)}, nil
	})
	bridge.SetDispatchRPC(func(_ context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
		if method != rpc.MethodEmitEvent {
			return nil, errors.New("unexpected method " + method)
		}
		var in rpc.EmitEventInput
		if err := json.Unmarshal(params, &in); err != nil {
			return nil, err
		}
		cleanup, err := retention.DecodeCleanup(rpc.EventEnvelope{Payload: json.RawMessage(in.Event)})
		if err != nil {
			return nil, err
		}
		r.mu.Lock()
		r.cleanups = append(r.cleanups, cleanup)
		r.asked = append(r.asked, time.Now())
		refuse, applied := r.refuse, r.applied
		r.mu.Unlock()
		if refuse {
			return nil, errors.New("bgp-rs still sends to a slow client")
		}
		if applied != nil {
			applied()
		}
		return json.Marshal(rpc.EmitEventOutput{Delivered: 1, Applied: true, DeadlineMS: in.DeadlineMS})
	})
	bridge.SetReady()
	engine, producer := net.Pipe()
	gp.sdk = sdk.NewWithConn("gr-refused-cleanup", rpc.NewBridgedConn(producer, bridge))
	t.Cleanup(func() {
		require.NoError(t, gp.sdk.Close())
		require.NoError(t, engine.Close())
	})
	return r
}

func (r *refusedCleanup) set(change func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change()
}

// sent answers the commands sent since the last call.
func (r *refusedCleanup) sent() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	commands := r.commands
	r.commands = nil
	return commands
}

func (r *refusedCleanup) cleaned() []retention.Cleanup {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.cleanups)
}

func (r *refusedCleanup) owed() int {
	r.gp.mu.Lock()
	defer r.gp.mu.Unlock()
	return len(r.gp.owedRemovals[701])
}

// open stores what the OPENs of connection negotiated, an ordinary Restart Time.
func (r *refusedCleanup) open(t *testing.T, connection uint64) grSource {
	t.Helper()
	source := grFixtureSource(t, testPeer, 701, connection)
	capability := testCap(120, famIPv4)
	capability.connectionID = connection
	r.gp.peerCaps[701] = capability
	r.gp.recordSentLLGR(source, nil)
	return source
}

// endOfRIBRefused loses connection 41, returns as 42 and sends End-of-RIB while the
// cleanup is refused, so the purge and the release of 41 are owed. It answers 42.
func (r *refusedCleanup) endOfRIBRefused(t *testing.T) grSource {
	t.Helper()
	r.gp.handleStructuredState(r.open(t, 41), rpc.SessionStateDown, rpc.ReasonTCPFailure)
	next := r.open(t, 42)
	r.gp.handleStructuredState(next, rpc.SessionStateUp, "")
	r.sent()
	r.gp.handleEOREvent(next, map[string]any{"eor": map[string]any{"family": "ipv4/unicast"}})
	require.Empty(t, r.sent(), "bgp-rib was told to purge although a plugin did not finish its cleanup")
	require.Equal(t, 2, r.owed(), "the purge of the family and the release of the cycle")
	return next
}

const (
	repeatedFamilyPurge = "request bgp rib source purge-stale owner 701 connection 41 family ipv4/unicast if-held"
	repeatedPurge       = "request bgp rib source purge-stale owner 701 connection 41 if-held"
)

// TestRefusedCleanupIsAskedAgain refuses the cleanup of an End-of-RIB purge, loses the
// next session as well, and then lets the cleanup succeed.
//
// VALIDATES: RFC 4724 Section 4.2, the stale routes go although the first cleanup was
// refused. Each owed removal is kept once and sent in its order when the cleanup
// succeeds. It names the lost connection alone, so the routes of the session that
// followed stay retained. The operator is told once, and is told that Ze asks again.
// PREVENTS: stale routes that stay until a timer of bgp-rib because one client was slow
// at the End-of-RIB, and a late purge that removes the routes of a newer session.
func TestRefusedCleanupIsAskedAgain(t *testing.T) {
	r := newRefusedCleanup(t)
	next := r.endOfRIBRefused(t)

	require.True(t, r.gp.repeatOwedRemovals(t.Context()))
	require.Empty(t, r.sent())
	require.Equal(t, 2, r.owed(), "a refused repeat is neither lost nor doubled")

	r.gp.handleStructuredState(next, rpc.SessionStateDown, rpc.ReasonTCPFailure)
	r.sent()
	r.set(func() { r.refuse = false })
	require.False(t, r.gp.repeatOwedRemovals(t.Context()), "nothing is owed any more")
	require.Equal(t, []string{repeatedFamilyPurge, repeatedPurge}, r.sent())
	require.True(t, r.gp.state.familyRetained(next, family.IPv4Unicast), "the later session lost its retention")
	for _, cleanup := range r.cleaned() {
		require.Equal(t, uint64(41), cleanup.Connection())
	}

	asked := len(r.cleaned())
	require.False(t, r.gp.repeatOwedRemovals(t.Context()))
	require.Len(t, r.cleaned(), asked, "a cleanup that succeeded is not asked for again")

	r.issues.Flush()
	issues := snapshotGRIssues(r.pub)
	require.Len(t, issues, 2, "one report for each refused command, none for a repeat")
	for _, issue := range issues {
		require.Equal(t, codeDoctorBGPGRRIBCommandFailed, issue.Code)
		require.Contains(t, issue.Message, "Ze keeps the cleanup and asks again")
		require.Contains(t, issue.Message, "slow client")
		require.True(t, strings.HasSuffix(issue.Message, "\nfix: ze request quiesce"), issue.Message)
	}
}

// TestRefusedNoLLGRCleanupIsAskedAgain refuses the cleanup at the start of the
// long-lived period.
//
// VALIDATES: RFC 9494 Section 4.2: "If any of the routes from the peer have been marked
// with the NO_LLGR community, either as sent by the peer or as the result of a
// configured policy, they MUST NOT be retained and MUST be removed as per the normal
// operation of [RFC4271]." The removal of those routes alone is repeated. When the
// family is purged first, the removal is owed no more.
// PREVENTS: NO_LLGR routes kept for the whole long-lived period, which no timer of
// bgp-rib ends early.
func TestRefusedNoLLGRCleanupIsAskedAgain(t *testing.T) {
	const removal = "request bgp rib source delete-with-community owner 701 connection 41 family ipv4/unicast community ffff0007"
	enter := func(t *testing.T) (*refusedCleanup, grSource) {
		t.Helper()
		r := newRefusedCleanup(t)
		source := grFixtureSource(t, testPeer, 701, 41)
		r.gp.peerCaps[701] = testCap(0, famIPv4)
		r.gp.peerLLGRCaps[701] = &llgrPeerCap{connectionID: 41,
			Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 600}}}
		declareLocalLLGR(r.gp, source, family.IPv4Unicast)
		r.gp.handleStructuredState(source, rpc.SessionStateDown, rpc.ReasonTCPFailure)
		require.True(t, r.gp.state.llgrFamilyActive(source, family.IPv4Unicast))
		require.NotContains(t, r.sent(), removal)
		require.Equal(t, 1, r.owed())
		return r, source
	}
	t.Run("repeated", func(t *testing.T) {
		r, _ := enter(t)
		r.set(func() { r.refuse = false })
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.Equal(t, []string{removal}, r.sent())
		cleanups := r.cleaned()
		require.True(t, cleanups[len(cleanups)-1].NoLLGROnly(), "the repeat removes more than the NO_LLGR routes")
	})
	t.Run("covered by an applied purge", func(t *testing.T) {
		r, source := enter(t)
		r.set(func() { r.refuse = false })
		r.gp.dispatchRetained(source, "request bgp rib source purge-stale", "family", "ipv4/unicast")
		r.sent()
		require.Zero(t, r.owed(), "the purge removed those routes too")
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.Empty(t, r.sent())
	})
}

// TestOwedRemovalEndsWithThePeer ends what an owed removal is for before it is repeated.
//
// VALIDATES: no command follows once the peer is removed from the configuration, also
// when it is removed while the cleanup runs, or once the engine ended the retention.
// The engine purges bgp-rib itself then, and the settlement still sends the owed
// cleanup, because the other plugins hold their rows.
// PREVENTS: a record that outlives its peer, and rows of a lost connection that
// bgp-adj-rib-in keeps because the cycle that named the connection was already gone.
func TestOwedRemovalEndsWithThePeer(t *testing.T) {
	t.Run("removed", func(t *testing.T) {
		r := newRefusedCleanup(t)
		next := r.endOfRIBRefused(t)
		r.gp.onPeerRemoved(next.grPeer)
		r.set(func() { r.refuse = false })
		asked := len(r.cleaned())
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.Len(t, r.cleaned(), asked)
		require.Empty(t, r.sent())
	})
	t.Run("removed while the cleanup runs", func(t *testing.T) {
		r := newRefusedCleanup(t)
		next := r.endOfRIBRefused(t)
		r.set(func() {
			r.refuse = false
			r.applied = func() { r.gp.onPeerRemoved(next.grPeer) }
		})
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.Empty(t, r.sent())
	})
	t.Run("retention ended by the engine", func(t *testing.T) {
		r := newRefusedCleanup(t)
		r.endOfRIBRefused(t)
		r.set(func() { r.refuse = false })
		asked := len(r.cleaned())
		require.NoError(t, r.gp.handleEvent(retentionEndedText(t, 701, testPeer)))
		require.Zero(t, r.owed())
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.NoError(t, r.gp.settleRetentionEnded(t.Context()))
		cleanups := r.cleaned()[asked:]
		require.Len(t, cleanups, 1, "one cleanup for the connection")
		require.Equal(t, uint64(41), cleanups[0].Connection())
		require.True(t, cleanups[0].MatchesFamily(family.IPv6Unicast), "the cleanup covers every family")
		require.Empty(t, r.sent(), "the engine purges bgp-rib itself")
	})
}

// TestCleanupOfARefusedRetentionIsAskedAgain drops the cycle of a retention that bgp-rib
// refused at the second loss, while the cleanup of the first connection is refused too.
//
// VALIDATES: the cleanup is repeated until it succeeds, and bgp-rib gets no command for
// it, as at the first try.
// PREVENTS: rows of the first connection that stay in bgp-adj-rib-in for good.
func TestCleanupOfARefusedRetentionIsAskedAgain(t *testing.T) {
	r := newRefusedCleanup(t)
	first := grFixtureSource(t, testPeer, 701, 41)
	r.gp.dropRefusedRetention(grFixtureSource(t, testPeer, 701, 42), []grSource{first})
	require.Equal(t, 1, r.owed())
	r.set(func() { r.refuse = false })
	require.False(t, r.gp.repeatOwedRemovals(t.Context()))
	require.Len(t, r.cleaned(), 2)
	require.Equal(t, uint64(41), r.cleaned()[1].Connection())
	require.Empty(t, r.sent())
	require.Zero(t, r.owed())
}

// TestPluginRepeatsARefusedCleanup runs the plugin itself, on both transports, and
// refuses the first cleanup of a peer whose Restart Time is zero.
//
// VALIDATES: the running plugin repeats the cleanup with no further event, and sends
// the purge to bgp-rib once it succeeds.
// PREVENTS: a worker that runGRPlugin never starts.
func TestPluginRepeatsARefusedCleanup(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			captureGRDoctorLogs(t)
			previous := egressState.Load()
			t.Cleanup(func() { egressState.Store(previous) })
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			var refused atomic.Bool
			removals := make(chan string, 8)
			engine := pluginengine.Start(t, transport, runGRPlugin)
			engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
				switch method {
				case rpc.MethodDispatchCommandArgs:
					var in rpc.DispatchCommandArgsInput
					if err := json.Unmarshal(params, &in); err != nil {
						return nil, err
					}
					switch in.Command {
					case cmdRIBSourcePurgeStale, cmdRIBSourceReleaseRoutes:
						removals <- in.Command + " " + strings.Join(in.Args, " ")
					}
					return &rpc.DispatchCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"earlier-connections":[]}`)}, nil
				case rpc.MethodEmitEvent:
					var in rpc.EmitEventInput
					if err := json.Unmarshal(params, &in); err != nil {
						return nil, err
					}
					if in.EventType == retention.CleanupEventType {
						if refused.CompareAndSwap(false, true) {
							return nil, errors.New("bgp-rs still sends to a slow client")
						}
					}
					return &rpc.EmitEventOutput{Delivered: 1, Applied: in.AwaitApplied, DeadlineMS: in.DeadlineMS}, nil
				case rpc.MethodReportIssue:
					return struct{}{}, nil
				default:
					return nil, pluginengine.ErrUnhandledRPC
				}
			})

			const address, owner, connection = "192.0.2.63", uint64(701), uint64(41)
			require.NoError(t, engine.Deliver(ctx, grJSONSentOpenEnvelope(t, address, owner, connection)))
			require.NoError(t, engine.Deliver(ctx, grJSONOpenEnvelope(t, address, owner, connection, "000000010180")))
			require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, address, owner, connection, "up", "")))
			require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, address, owner, connection, "down", rpc.ReasonTCPFailure)))
			require.True(t, refused.Load(), "control: the first cleanup was refused")
			select {
			case removal := <-removals:
				require.Equal(t, repeatedPurge, removal)
			case <-ctx.Done():
				t.Fatal("the plugin did not repeat the refused cleanup")
			}
		})
	}
}

// TestSteadyRefusalsDoNotPostponeTheRepeats refuses the cleanup of a new connection
// every half second, which is more often than the shortest pause.
//
// VALIDATES: child 2 invariant 15: the cleanup of the first connection is asked for
// again after 1 second, and then again, while new refusals keep coming.
// PREVENTS: a worker that each new refusal sends back to the start of its pause, so
// that no owed removal is repeated for as long as sessions are lost.
func TestSteadyRefusalsDoNotPostponeTheRepeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRefusedCleanup(t)
		stop := r.gp.startOwedRemovals()
		defer stop()
		begin := time.Now()
		for connection := uint64(41); connection < 61; connection++ {
			r.gp.dispatchRetained(grFixtureSource(t, testPeer, 701, connection), "request bgp rib source purge-stale")
			time.Sleep(500 * time.Millisecond)
		}
		synctest.Wait()
		var asked []time.Duration // for connection 41, counted from begin
		r.mu.Lock()
		for i, cleanup := range r.cleanups {
			if cleanup.Connection() == 41 {
				asked = append(asked, r.asked[i].Sub(begin))
			}
		}
		r.mu.Unlock()
		require.Greater(t, len(asked), 2, "the first refusal and at least two repeats within 10 seconds")
		require.Equal(t, time.Second, asked[1])
	})
}

// TestOwedRemovalPauses runs the worker against a plugin that refuses for a minute.
//
// VALIDATES: the pause between two tries doubles from 1 second to 30 and grows no
// more, the purge follows the first cleanup that succeeds, and an idle worker asks for
// nothing. The next refusal starts at 1 second again.
// PREVENTS: a tight loop against a plugin that cannot finish, and a repeat that comes
// minutes after the plugin finished.
func TestOwedRemovalPauses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRefusedCleanup(t)
		stop := r.gp.startOwedRemovals()
		defer stop()
		source := grFixtureSource(t, testPeer, 701, 41)
		begin := time.Now()
		// tries answers the second of each try, counted from begin.
		tries := func() []int {
			r.mu.Lock()
			defer r.mu.Unlock()
			var at []int
			for _, asked := range r.asked {
				at = append(at, int(asked.Sub(begin).Seconds()))
			}
			return at
		}
		r.gp.dispatchRetained(source, "request bgp rib source purge-stale")
		time.Sleep(62 * time.Second)
		synctest.Wait()
		require.Equal(t, []int{0, 1, 3, 7, 15, 31, 61}, tries())
		require.Empty(t, r.sent())

		r.set(func() { r.refuse = false })
		time.Sleep(time.Hour)
		synctest.Wait()
		require.Equal(t, []int{0, 1, 3, 7, 15, 31, 61, 91}, tries())
		require.Equal(t, []string{repeatedPurge}, r.sent())

		r.set(func() { r.refuse, r.asked = true, nil })
		begin = time.Now()
		r.gp.dispatchRetained(source, "request bgp rib source purge-stale")
		time.Sleep(4 * time.Second)
		synctest.Wait()
		require.Equal(t, []int{0, 1, 3}, tries())
	})
}
