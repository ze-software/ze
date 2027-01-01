// Design: docs/architecture/api/process-protocol.md -- a drift check beside the other callbacks
// Related: sdk_drift_check.go -- the worker under test
// Related: abandoned_callback_test.go -- the same properties of OnDriftCheck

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

// concurrentDriftPlugin is a plugin with a drift check that the test holds, and a
// way to call it over one transport.
type concurrentDriftPlugin struct {
	entered chan struct{} // one value for each check that starts
	release chan struct{} // closed by letGo
	letGo   func()
	checks  atomic.Int32
	most    atomic.Int32 // the most checks that ran together
	call    func(ctx context.Context, method string, params any) (json.RawMessage, error)
	queue   func() int // what waits for the event loop, on the bridge only
	stop    context.CancelFunc
	ended   chan error
}

// startConcurrentDriftPlugin runs a plugin whose OnConcurrentDriftCheck blocks
// until letGo or the end of the plugin. register adds other callbacks.
func startConcurrentDriftPlugin(t *testing.T, transport string, register func(p *Plugin)) *concurrentDriftPlugin {
	t.Helper()
	d := &concurrentDriftPlugin{
		entered: make(chan struct{}, 8), release: make(chan struct{}), ended: make(chan error, 1),
	}
	var released atomic.Bool
	d.letGo = func() {
		if released.CompareAndSwap(false, true) {
			close(d.release)
		}
	}
	var active atomic.Int32
	check := func(ctx context.Context, _ string) (rpc.DriftCheckOutput, error) {
		d.checks.Add(1)
		d.most.Store(max(d.most.Load(), active.Add(1)))
		defer active.Add(-1)
		d.entered <- struct{}{}
		select {
		case <-d.release:
		case <-ctx.Done():
		}
		return rpc.DriftCheckOutput{Status: "clean"}, nil
	}

	ctx, stop := context.WithCancel(context.Background())
	d.stop = stop
	if transport == "bridge" {
		p, _, bridge := newBridgedTestPair(t)
		p.OnConcurrentDriftCheck(check)
		register(p)
		go func() { d.ended <- p.bridgeEventLoop(ctx) }()
		d.call = func(ctx context.Context, method string, params any) (json.RawMessage, error) {
			raw, err := json.Marshal(params)
			if err != nil {
				return nil, err
			}
			return bridge.SendCallback(ctx, method, raw)
		}
		d.queue = func() int { return len(bridge.CallbackCh()) }
	} else {
		p, engine := newTestPair(t)
		p.OnConcurrentDriftCheck(check)
		register(p)
		go runPluginAsync(ctx, p, &Registration{}, d.ended)
		completeStartup(t, ctx, engine)
		d.call = engine.mux.CallRPC
	}
	t.Cleanup(func() {
		stop()
		select {
		case err := <-d.ended:
			t.Logf("the plugin ended with error %v", err)
		case <-time.After(abandonedWait):
			t.Error("the plugin did not end")
		}
	})
	return d
}

// ask starts one drift check and gives back its answer later.
func (d *concurrentDriftPlugin) ask(ctx context.Context) <-chan error {
	answer := make(chan error, 1)
	go func() {
		_, err := d.call(ctx, callbackDriftCheck, rpc.DriftCheckInput{Subsystem: "probe"})
		answer <- err
	}()
	return answer
}

// TestConcurrentDriftCheckHoldsNoConfigCallback runs the callbacks of a commit
// while a drift check is held inside its read.
//
// VALIDATES: config-verify, config-apply and a doctor check are answered while the
// check still runs, and a second check waits for the first one, on both transports.
// PREVENTS: a commit that is refused or rolled back because a check of a full table
// holds the callback loop for longer than the budget of the plugin.
// Red when: OnConcurrentDriftCheck registers on the event loop, as OnDriftCheck does,
// or the worker starts a goroutine for each request.
func TestConcurrentDriftCheckHoldsNoConfigCallback(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"bridge", "pipe"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			var applies atomic.Int32
			d := startConcurrentDriftPlugin(t, transport, func(p *Plugin) {
				p.OnConfigApply(func([]ConfigDiffSection) error {
					applies.Add(1)
					return nil
				})
			})
			first := d.ask(t.Context())
			requireReceive(t, d.entered, "start of the first check")
			second := d.ask(t.Context())

			ctx, cancel := context.WithTimeout(t.Context(), abandonedWait)
			defer cancel()
			_, err := d.call(ctx, callbackConfigVerify, rpc.ConfigVerifyInput{})
			require.NoError(t, err, "config-verify waited for the check")
			_, err = d.call(ctx, callbackConfigApply, rpc.ConfigApplyInput{})
			require.NoError(t, err, "config-apply waited for the check")
			require.Equal(t, int32(1), applies.Load())
			_, err = d.call(ctx, callbackDoctorCheck, rpc.DoctorCheckInput{Name: "probe"})
			require.NoError(t, err, "a doctor check waited for the drift check")

			select {
			case err := <-first:
				t.Fatalf("the held check answered: %v", err)
			case <-d.entered:
				t.Fatal("a second check started while the first one ran")
			case <-time.After(100 * time.Millisecond):
			}
			d.letGo()
			require.NoError(t, requireReceive(t, first, "answer of the first check"))
			require.NoError(t, requireReceive(t, second, "answer of the second check"))
			require.Equal(t, int32(2), d.checks.Load())
			require.Equal(t, int32(1), d.most.Load(), "two checks ran together")
		})
	}
}

// TestConcurrentDriftCheckDropsAbandoned gives up checks that wait for the worker.
//
// VALIDATES: on the bridge, a check that is queued on the worker when its caller
// stops waiting never reaches the handler, and the next one, whose caller waits, does.
// PREVENTS: one more read of the dataplane for each check that was given up.
// Red when: the worker does not look at callerGone just before the handler, or
// bridgeEventLoop does not hand CallerGone to admit.
func TestConcurrentDriftCheckDropsAbandoned(t *testing.T) {
	t.Parallel()
	loopHeld := make(chan struct{})
	freeLoop := make(chan struct{})
	d := startConcurrentDriftPlugin(t, "bridge", func(p *Plugin) {
		p.OnEvent(func(event string) error {
			if event == "hold" {
				close(loopHeld)
				<-freeLoop
			}
			return nil
		})
	})
	running := d.ask(t.Context())
	requireReceive(t, d.entered, "start of the running check")

	// With the loop held, the queue of the bridge shows that both checks are sent.
	held := make(chan error, 1)
	go func() {
		_, err := d.call(t.Context(), callbackDeliverEvent, map[string]string{"event": "hold"})
		held <- err
	}()
	requireReceive(t, loopHeld, "start of the event that holds the loop")
	gone, giveUp := context.WithCancel(t.Context())
	abandoned := []<-chan error{d.ask(gone), d.ask(gone)}
	require.Eventually(t, func() bool { return d.queue() == len(abandoned) },
		abandonedWait, time.Millisecond, "the checks were not queued")
	close(freeLoop)
	require.NoError(t, requireReceive(t, held, "answer of the event that held the loop"))
	// The loop serves in order, so after this answer both checks are on the worker.
	_, err := d.call(t.Context(), callbackDeliverEvent, map[string]string{"event": "next"})
	require.NoError(t, err)
	giveUp()
	for _, answer := range abandoned {
		require.ErrorIs(t, requireReceive(t, answer, "end of an abandoned wait"), context.Canceled)
	}

	d.letGo()
	require.NoError(t, requireReceive(t, running, "answer of the running check"))
	require.NoError(t, requireReceive(t, d.ask(t.Context()), "answer of the last check"))
	require.Equal(t, int32(2), d.checks.Load(), "a check that nobody waits for ran")
}

// TestConcurrentDriftCheckEndsWithThePlugin removes the plugin while a check runs
// and another one waits.
//
// VALIDATES: bye is answered at once, the context of the handler ends, the plugin
// ends after the handler returned, and no check that the stop cut short is answered
// as a result.
// PREVENTS: a removal that waits for a whole check, and drift reported from a
// dataplane that the plugin is leaving.
// Red when: the worker context is not canceled before the join, or serve answers
// what the handler returned after the context ended.
func TestConcurrentDriftCheckEndsWithThePlugin(t *testing.T) {
	t.Parallel()
	for _, transport := range []string{"bridge", "pipe"} {
		t.Run(transport, func(t *testing.T) {
			t.Parallel()
			d := startConcurrentDriftPlugin(t, transport, func(*Plugin) {})
			running := d.ask(t.Context())
			requireReceive(t, d.entered, "start of the running check")
			waiting := d.ask(t.Context())

			_, err := d.call(t.Context(), callbackBye, rpc.ByeInput{Reason: "removed"})
			require.NoError(t, err)
			require.NoError(t, requireReceive(t, d.ended, "end of the plugin"))
			d.ended <- nil // the cleanup reads it once more
			require.Error(t, requireReceive(t, running, "answer of the running check"))
			if transport == "pipe" {
				// Bye can overtake it on the wire. Then the connection ends its wait.
				return
			}
			require.Equal(t, int32(1), d.checks.Load(), "a check started during the stop")
			select {
			case err := <-waiting:
				require.Error(t, err)
			case <-time.After(100 * time.Millisecond):
				// The loop ended before it read the request, and nobody closed the bridge here.
			}
		})
	}
}

// TestConcurrentDriftCheckPanicEndsThePlugin panics inside a check.
//
// VALIDATES: the caller gets the panic as an error, and the loop ends with it, as it
// does for a callback on the loop.
// PREVENTS: a panic that ends the daemon, or a plugin that runs on without its check.
// Red when: the worker does not recover, or does not abort the loop.
func TestConcurrentDriftCheckPanicEndsThePlugin(t *testing.T) {
	eachSourcePolicyTransport(t, func(t *testing.T, bridged bool) {
		ctx, cancel := context.WithTimeout(t.Context(), abandonedWait)
		defer cancel()
		h := newSourcePolicyHarness(t, bridged)
		h.p.OnConcurrentDriftCheck(func(context.Context, string) (rpc.DriftCheckOutput, error) {
			panic("drift probe")
		})
		ended := make(chan error, 1)
		var err error
		if bridged {
			go func() { ended <- h.p.bridgeEventLoop(ctx) }()
			_, err = h.bridge.SendCallback(ctx, callbackDriftCheck, driftParams)
		} else {
			go runPluginAsync(ctx, h.p, &Registration{}, ended)
			completeStartup(t, ctx, h.engine)
			_, err = h.engine.mux.CallRPC(ctx, callbackDriftCheck, rpc.DriftCheckInput{Subsystem: "probe"})
		}
		require.Error(t, err)
		require.ErrorContains(t, requireReceive(t, ended, "end of the plugin"), "drift probe")
		require.NoError(t, ctx.Err())
	})
}

// TestDriftCheckLastRegistrationCounts registers one kind of check after the other.
//
// VALIDATES: OnDriftCheck replaces OnConcurrentDriftCheck and the reverse, and a nil
// handler of either leaves the default answer.
// PREVENTS: a worker that goes on answering for a handler that was replaced.
// Red when: one of the two does not remove the registration of the other.
func TestDriftCheckLastRegistrationCounts(t *testing.T) {
	t.Parallel()
	serial := func(string) (rpc.DriftCheckOutput, error) { return rpc.DriftCheckOutput{Status: "serial"}, nil }
	beside := func(context.Context, string) (rpc.DriftCheckOutput, error) {
		return rpc.DriftCheckOutput{Status: "beside"}, nil
	}
	for name, tc := range map[string]struct {
		register func(p *Plugin)
		want     string
	}{
		"serial last":     {func(p *Plugin) { p.OnConcurrentDriftCheck(beside); p.OnDriftCheck(serial) }, "serial"},
		"concurrent last": {func(p *Plugin) { p.OnDriftCheck(serial); p.OnConcurrentDriftCheck(beside) }, "beside"},
		"serial removed":  {func(p *Plugin) { p.OnConcurrentDriftCheck(beside); p.OnDriftCheck(nil) }, "unavailable"},
		"both removed":    {func(p *Plugin) { p.OnDriftCheck(serial); p.OnConcurrentDriftCheck(nil) }, "unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p, _, bridge := newBridgedTestPair(t)
			tc.register(p)
			startBridgeLoop(t, p)
			raw, err := bridge.SendCallback(t.Context(), callbackDriftCheck, driftParams)
			require.NoError(t, err)
			var out rpc.DriftCheckOutput
			require.NoError(t, json.Unmarshal(raw, &out))
			require.Equal(t, tc.want, out.Status)
			require.Equal(t, "probe", out.Subsystem)
			require.NotNil(t, out.Findings)
		})
	}
}
