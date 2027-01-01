// Design: docs/architecture/api/process-protocol.md -- what a plugin does with a queued callback whose caller is gone
// Related: sdk_dispatch.go -- bridgeEventLoop and handleBridgeCallback, the code under test

package sdk

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// abandonedWait bounds a wait for the callback loop. It is reached only when the
// awaited event never comes.
const abandonedWait = 10 * time.Second

// driftParams is the request of one drift check.
var driftParams = json.RawMessage(`{"subsystem":"probe"}`)

// startBridgeLoop runs the callback loop of p until the test ends.
func startBridgeLoop(t *testing.T, p *Plugin) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- p.bridgeEventLoop(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(abandonedWait):
			t.Error("the callback loop did not end")
		}
	})
}

// requireReceive waits for one value of ch.
func requireReceive[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(abandonedWait):
		t.Fatalf("no %s", what)
		var none T
		return none
	}
}

// TestBridgeDropsAbandonedDriftCheck queues callbacks behind one that runs, and
// ends the wait of their callers before their turn comes.
//
// VALIDATES: a queued drift-check whose caller is gone never reaches its handler,
// and the next one, whose caller waits, does. A config-apply whose caller is gone
// still runs, and so does a rollback.
// PREVENTS: one more read of the dataplane for each check that was given up, and a
// config change that is dropped without a word.
// Red when: handleBridgeCallback runs a method of onlyForCaller without a look at
// CallerGone, SendCallback leaves CallerGone unset, or the drop covers every method.
func TestBridgeDropsAbandonedDriftCheck(t *testing.T) {
	t.Parallel()
	p, _, bridge := newBridgedTestPair(t)
	running := make(chan struct{})
	release := make(chan struct{})
	var checks, applies, rollbacks atomic.Int32
	p.OnEvent(func(string) error {
		close(running)
		<-release
		return nil
	})
	p.OnDriftCheck(func(string) (rpc.DriftCheckOutput, error) {
		checks.Add(1)
		return rpc.DriftCheckOutput{Status: "clean"}, nil
	})
	p.OnConfigApply(func([]ConfigDiffSection) error {
		applies.Add(1)
		return nil
	})
	p.OnConfigRollback(func(string) error {
		rollbacks.Add(1)
		return nil
	})
	startBridgeLoop(t, p)

	first := make(chan error, 1)
	go func() {
		_, err := bridge.SendCallback(t.Context(), callbackDeliverEvent, json.RawMessage(`{"event":"x"}`))
		first <- err
	}()
	requireReceive(t, running, "start of the first callback")

	// Each caller gives up while the first callback runs, and only after its own is
	// in the queue.
	for index, call := range []struct {
		method string
		params json.RawMessage
	}{
		{callbackDriftCheck, driftParams},
		{callbackConfigApply, json.RawMessage(`{"sections":[]}`)},
		{callbackConfigRollback, json.RawMessage(`{"transaction-id":"t"}`)},
		{callbackDriftCheck, driftParams},
	} {
		ctx, giveUp := context.WithCancel(t.Context())
		gone := make(chan error, 1)
		go func() {
			_, err := bridge.SendCallback(ctx, call.method, call.params)
			gone <- err
		}()
		require.Eventually(t, func() bool { return len(bridge.CallbackCh()) == index+1 },
			abandonedWait, time.Millisecond, "%s was not queued", call.method)
		giveUp()
		require.ErrorIs(t, requireReceive(t, gone, "end of the wait"), context.Canceled)
	}
	close(release)
	require.NoError(t, requireReceive(t, first, "answer of the first callback"))

	// The loop serves the queue in order, so this answer comes after the four.
	raw, err := bridge.SendCallback(t.Context(), callbackDriftCheck, driftParams)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"status":"clean"`)
	require.Equal(t, int32(1), checks.Load(), "a check that nobody waits for ran")
	require.Equal(t, int32(1), applies.Load(), "a config apply was dropped")
	require.Equal(t, int32(1), rollbacks.Load(), "a config rollback was dropped")
}

// TestDriftChecksRunOneAtATime asks for a second drift check while the first
// reads, and both callers wait.
//
// VALIDATES: on the bridge and on the pipe, the second check starts only after the
// first one ended, and then it runs.
// PREVENTS: two reads of one dataplane at the same time. A plugin has no guard of
// its own against that.
// Red when: a loop hands drift-check to a goroutine or a worker.
func TestDriftChecksRunOneAtATime(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"bridge", "pipe"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			entered := make(chan struct{}, 2)
			release := make(chan struct{})
			var active, most atomic.Int32
			check := func(string) (rpc.DriftCheckOutput, error) {
				most.Store(max(most.Load(), active.Add(1)))
				defer active.Add(-1)
				entered <- struct{}{}
				<-release
				return rpc.DriftCheckOutput{Status: "clean"}, nil
			}

			var ask func() error
			if transport == "bridge" {
				p, _, bridge := newBridgedTestPair(t)
				p.OnDriftCheck(check)
				startBridgeLoop(t, p)
				ask = func() error {
					_, err := bridge.SendCallback(t.Context(), callbackDriftCheck, driftParams)
					return err
				}
			} else {
				p, engine := newTestPair(t)
				p.OnDriftCheck(check)
				go runPluginAsync(t.Context(), p, &Registration{}, make(chan error, 1))
				completeStartup(t, t.Context(), engine)
				ask = func() error {
					_, err := engine.mux.CallRPC(t.Context(), callbackDriftCheck, rpc.DriftCheckInput{Subsystem: "probe"})
					return err
				}
			}

			answers := make(chan error, 2)
			for range 2 {
				go func() { answers <- ask() }()
			}
			requireReceive(t, entered, "start of the first check")
			select {
			case <-entered:
				t.Fatal("a second check started while the first one ran")
			case <-time.After(100 * time.Millisecond):
			}
			close(release)
			for range 2 {
				require.NoError(t, requireReceive(t, answers, "answer of a check"))
			}
			requireReceive(t, entered, "start of the second check")
			require.Equal(t, int32(1), most.Load())
		})
	}
}
