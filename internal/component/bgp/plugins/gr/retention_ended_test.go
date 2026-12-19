// Design: docs/guide/graceful-restart.md -- the engine ends a peer's retention.
// Related: retention_ended.go -- onRetentionEnded, settleRetentionEnded

package gr

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/pluginengine"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// retentionEndedText is the event as a subscriber with SetEnvelope receives it.
func retentionEndedText(t *testing.T, owner uint64, address string) string {
	t.Helper()
	payload, err := retention.EncodeEnded(owner, address)
	require.NoError(t, err)
	text, err := json.Marshal(rpc.EventEnvelope{
		Namespace: retention.Namespace, Event: retention.EndedEventType, Payload: json.RawMessage(payload),
	})
	require.NoError(t, err)
	return string(text)
}

// endedCycle is a plugin that records the RIB commands it sends and the
// connections whose cleanup it emits.
type endedCycle struct {
	gp       *grPlugin
	mu       sync.Mutex
	commands []string
	cleanups []uint64
}

func (c *endedCycle) sent() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.commands)
}

func (c *endedCycle) cleaned() []uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.cleanups)
}

// newEndedCycle takes the peer down on connection 41 with GR negotiated, so a
// cycle retains its routes. With longLived the cycle is in its LLGR period.
func newEndedCycle(t *testing.T, longLived bool) (*endedCycle, grSource) {
	t.Helper()
	gp := newGRPluginWithGRCap(t)
	gp.wireStateCallbacks()
	t.Cleanup(gp.state.stopAll)
	cycle := &endedCycle{gp: gp}
	gp.emitHook = func(string) {}
	gp.dispatchHook = func(command string, _ ...string) {
		cycle.mu.Lock()
		defer cycle.mu.Unlock()
		cycle.commands = append(cycle.commands, command)
	}
	gp.cleanupHook = func(payload string) {
		cleanup, err := retention.DecodeCleanup(rpc.EventEnvelope{Payload: json.RawMessage(payload)})
		if err != nil {
			t.Error(err)
			return
		}
		cycle.mu.Lock()
		defer cycle.mu.Unlock()
		cycle.cleanups = append(cycle.cleanups, cleanup.Connection())
	}
	ended := grFixtureSource(t, removalTestPeer, 701, 41)
	if longLived {
		gp.peerCaps[701].RestartTime = 0
		gp.peerLLGRCaps[701] = &llgrPeerCap{connectionID: 41,
			Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 600}}}
		gp.recordSentLLGR(ended, map[family.Family]bool{family.IPv4Unicast: true})
	}
	gp.handleStructuredState(ended, rpc.SessionStateDown, rpc.ReasonTCPFailure)
	require.True(t, gp.state.peerActive(ended))
	require.Equal(t, longLived, gp.state.llgrFamilyActive(ended, family.IPv4Unicast))
	return cycle, ended
}

// TestRetentionEndedDropsTheCycle ends a retained cycle once the OPEN of the next
// connection is stored.
//
// VALIDATES: RFC 4724 Section 4.2. The cleanup of every retained connection goes
// out once, in the order they ended, and the engine's purge is left to remove
// the RIB's paths. The new connection's capabilities stay, and its UP and
// End-of-RIB find no cycle.
// PREVENTS: the rows of the departed peer kept by bgp-adj-rib-in, bgp-rs, bgp-rr
// and bgp-rpki, and a purge of a connection bgp-rib no longer knows, which it
// refuses.
func TestRetentionEndedDropsTheCycle(t *testing.T) {
	for _, tc := range []struct {
		name      string
		longLived bool
		earlier   []uint64
		want      []uint64
	}{
		{"restart time, one connection", false, nil, []uint64{41}},
		{"restart time, several connections", false, []uint64{39, 40}, []uint64{39, 40, 41}},
		{"LLGR, one connection", true, nil, []uint64{41}},
		{"LLGR, several connections", true, []uint64{40}, []uint64{40, 41}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cycle, ended := newEndedCycle(t, tc.longLived)
			gp := cycle.gp
			if tc.earlier != nil {
				record := grEarlierRetained{current: ended.connectionID}
				for _, connection := range tc.earlier {
					record.sources = append(record.sources, grFixtureSource(t, removalTestPeer, 701, connection))
				}
				gp.earlierRetained = map[uint64]grEarlierRetained{701: record}
			}
			next := grFixtureSource(t, removalTestPeer, 701, 42)
			gp.recordSentLLGR(next, map[family.Family]bool{family.IPv4Unicast: true})
			gp.peerCaps[701] = &grPeerCap{connectionID: 42, RestartTime: 120,
				Families: []grCapFamily{{Family: family.IPv4Unicast, ForwardState: true}}}
			gp.peerLLGRCaps[701] = &llgrPeerCap{connectionID: 42,
				Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 600}}}
			before := cycle.sent()
			cleanedBefore := len(cycle.cleaned())

			require.NoError(t, gp.handleEvent(retentionEndedText(t, 701, removalTestPeer)))
			require.False(t, gp.state.peerActive(ended))
			require.NoError(t, gp.settleRetentionEnded(t.Context()))
			assert.Equal(t, tc.want, cycle.cleaned()[cleanedBefore:])
			require.NoError(t, gp.settleRetentionEnded(t.Context()))
			assert.Len(t, cycle.cleaned(), cleanedBefore+len(tc.want), "an applied cleanup is owed no more")

			require.NotNil(t, gp.peerCaps[701])
			assert.Equal(t, uint64(42), gp.peerCaps[701].connectionID)
			require.NotNil(t, gp.peerLLGRCaps[701])
			assert.Equal(t, uint64(42), gp.peerLLGRCaps[701].connectionID)
			assert.Equal(t, next, gp.sentLLGRFamilies[701].source)

			gp.handleStructuredState(next, rpc.SessionStateUp, "")
			gp.handleEOREvent(next, map[string]any{"eor": map[string]any{"family": "ipv4/unicast"}})
			assert.Equal(t, before, cycle.sent(), "the ended cycle sends no RIB command")
		})
	}
}

// TestRetentionEndedWithoutACycle ends the retention of a peer that retains
// nothing.
//
// VALIDATES: it is success, with no cleanup and no RIB command.
// PREVENTS: a listen-range address whose departed peer had no Graceful Restart
// refused to the peer that comes after it.
func TestRetentionEndedWithoutACycle(t *testing.T) {
	gp := newGRPluginWithGRCap(t)
	gp.dispatchHook = func(command string, _ ...string) { t.Errorf("sent %s", command) }
	gp.cleanupHook = func(payload string) { t.Errorf("emitted %s", payload) }
	require.NoError(t, gp.handleEvent(retentionEndedText(t, 701, removalTestPeer)))
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	assert.Empty(t, gp.endedRetention)
	assert.NotNil(t, gp.peerCaps[701], "the capability of the connection in hand")
}

// TestRetentionEndedRefusalNamesThePeers settles the end of several retentions
// while the timers of the first peers still send their commands.
//
// VALIDATES: one settlement serves every peer. The cleanup of the last peer, which
// has no such timer, goes out within the deadline. The refusal names each of the
// others, up to endedPeersNamedMax, then counts the rest and stays within its
// receipt.
// PREVENTS: one timer callback that never ends using the whole deadline, so that
// every later peer fails too, and a refusal that says how many peers are affected
// and not which.
func TestRetentionEndedRefusalNamesThePeers(t *testing.T) {
	// settle ends the retention of stuck peers, whose timers never end, and of one
	// peer after them in the order of the owners, which retains connection 41. That
	// cleanup ends the deadline.
	settle := func(t *testing.T, stuck int) (*grPlugin, string) {
		t.Helper()
		cycle, last := newEndedCycle(t, false)
		gp := cycle.gp
		for i := range stuck {
			owner := uint64(601 + i)
			require.Less(t, owner, last.owner)
			gp.state.mu.Lock()
			finish := gp.state.beginExpiryLocked(owner)
			gp.state.mu.Unlock()
			t.Cleanup(finish)
			require.NoError(t, gp.handleEvent(retentionEndedText(t, owner, "192.0.2."+strconv.Itoa(i+1))))
		}
		require.NoError(t, gp.handleEvent(retentionEndedText(t, last.owner, removalTestPeer)))

		deadline, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		record, inTime := gp.cleanupHook, false
		gp.cleanupHook = func(payload string) {
			inTime = deadline.Err() == nil
			record(payload)
			cancel()
		}
		err := gp.settleRetentionEnded(deadline)
		require.Error(t, err)
		require.True(t, strings.HasSuffix(err.Error(), "\nfix: ze request quiesce"), err.Error())
		assert.Equal(t, []uint64{last.connectionID}, cycle.cleaned())
		assert.True(t, inTime, "the stuck peers used the whole deadline before the cleanup")
		assert.NotContains(t, err.Error(), removalTestPeer)
		return gp, err.Error()
	}

	gp, few := settle(t, 2)
	assert.Contains(t, few, "not completed for 192.0.2.1, 192.0.2.2\n")
	assert.Len(t, gp.endedRetention, 2, "the last peer is settled")

	_, many := settle(t, endedPeersNamedMax+4)
	assert.Contains(t, many, "192.0.2."+strconv.Itoa(endedPeersNamedMax)+" and 4 more\n")
	assert.LessOrEqual(t, len(many), rpc.EventSettlementErrorBytesMax)
}

// TestRetentionEndedWaitsForARunningExpiry ends a retention whose restart timer
// already claimed the cycle and waits for bgp-rib.
//
// VALIDATES: the settlement answers only once the timer's release was answered,
// within its deadline, and the timer alone released the routes.
// PREVENTS: the engine's purge overtaking that release, which bgp-rib then
// refuses, and a success reported while the routes are still being removed.
func TestRetentionEndedWaitsForARunningExpiry(t *testing.T) {
	cycle, ended := newEndedCycle(t, false)
	gp := cycle.gp
	entered, release, expired := make(chan struct{}), make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	record := gp.dispatchHook
	gp.dispatchHook = func(command string, args ...string) {
		record(command, args...)
		if command == "request bgp rib source release-routes" {
			close(entered)
			<-release
		}
	}
	gp.state.mu.Lock()
	state := gp.state.peers[ended.owner]
	gp.state.mu.Unlock()
	go func() { defer close(expired); gp.state.handleTimerExpired(ended, state) }()
	t.Cleanup(func() { unblock(); <-expired })
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the expiry never released the routes")
	}

	require.NoError(t, gp.handleEvent(retentionEndedText(t, 701, removalTestPeer)))
	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	require.ErrorContains(t, gp.settleRetentionEnded(short), "still removing routes")
	unblock()
	require.NoError(t, gp.settleRetentionEnded(t.Context()))
	releases := 0
	for _, command := range cycle.sent() {
		if command == "request bgp rib source release-routes" {
			releases++
		}
	}
	assert.Equal(t, 1, releases)
	assert.Equal(t, []uint64{41}, cycle.cleaned())
}

// TestRetentionEndedCleanupIsRetried has a subscriber refuse the cleanup of one
// peer the first time, through the plugin's own entry point.
//
// VALIDATES: on both transports the event is applied, the refusal is the
// settlement's, and the next settlement sends the same cleanup again and
// succeeds. The event of another peer is applied in between.
// PREVENTS: one refused cleanup that refuses every later event of the process, a
// refusal answered as success, and a retry that finds nothing to send.
func TestRetentionEndedCleanupIsRetried(t *testing.T) {
	for _, transport := range pluginengine.Transports() {
		t.Run(transport.String(), func(t *testing.T) {
			captureGRDoctorLogs(t)
			previous := egressState.Load()
			t.Cleanup(func() { egressState.Store(previous) })
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			var mu sync.Mutex
			var cleanups []uint64
			var ended bool
			var afterEnd []string
			refuse := true
			engine := pluginengine.Start(t, transport, runGRPlugin)
			engine.SetRPCHandler(func(_ context.Context, method string, params json.RawMessage) (any, error) {
				mu.Lock()
				defer mu.Unlock()
				switch method {
				case rpc.MethodDispatchCommandArgs:
					var in rpc.DispatchCommandArgsInput
					if err := json.Unmarshal(params, &in); err != nil {
						return nil, err
					}
					if ended {
						afterEnd = append(afterEnd, in.Command)
					}
					return &rpc.DispatchCommandOutput{Status: rpc.StatusDone, Data: json.RawMessage(`{"earlier-connections":[]}`)}, nil
				case rpc.MethodEmitEvent:
					var in rpc.EmitEventInput
					if err := json.Unmarshal(params, &in); err != nil {
						return nil, err
					}
					if in.EventType == retention.CleanupEventType {
						cleanup, err := retention.DecodeCleanup(rpc.EventEnvelope{Payload: json.RawMessage(in.Event)})
						if err != nil {
							return nil, err
						}
						cleanups = append(cleanups, cleanup.Connection())
						if refuse {
							return nil, errors.New("the store refused the cleanup")
						}
					}
					return &rpc.EmitEventOutput{Delivered: 1, Applied: in.AwaitApplied, DeadlineMS: in.DeadlineMS}, nil
				case rpc.MethodReportIssue:
					return struct{}{}, nil
				default:
					return nil, pluginengine.ErrUnhandledRPC
				}
			})

			for _, peer := range []struct {
				address    string
				owner      uint64
				connection uint64
			}{{"192.0.2.61", 1761, 61}, {"192.0.2.62", 1762, 62}} {
				require.NoError(t, engine.Deliver(ctx, grJSONSentOpenEnvelope(t, peer.address, peer.owner, peer.connection)))
				require.NoError(t, engine.Deliver(ctx, grJSONOpenEnvelope(t, peer.address, peer.owner, peer.connection, "007800010180")))
				require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, peer.address, peer.owner, peer.connection, "up", "")))
				require.NoError(t, engine.Deliver(ctx, grJSONStateEnvelope(t, peer.address, peer.owner, peer.connection, "down", rpc.ReasonTCPFailure)))
			}
			mu.Lock()
			ended = true
			mu.Unlock()

			require.NoError(t, engine.Deliver(ctx, retentionEndedText(t, 1761, "192.0.2.61")))
			refused := engine.SettleEvents(ctx)
			require.Error(t, refused)
			assert.True(t, strings.HasSuffix(refused.Error(), "\nfix: ze request quiesce"), refused.Error())

			mu.Lock()
			refuse = false
			mu.Unlock()
			require.NoError(t, engine.Deliver(ctx, retentionEndedText(t, 1762, "192.0.2.62")))
			require.NoError(t, engine.SettleEvents(ctx))

			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, []uint64{61, 61, 62}, cleanups)
			assert.Empty(t, afterEnd, "the engine purges the RIB itself")
		})
	}
}
