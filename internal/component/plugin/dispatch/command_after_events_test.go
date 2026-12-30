// Design: docs/architecture/api/process-protocol.md -- a command that keeps its place behind queued events
// Related: command.go -- routeToProcessWithEvents and drainCommandEvents, the wait under test
// Related: plugin_command_failure_test.go -- failureContext, failureCommand and requireOneFix

package dispatch

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// queuedEventsPlugin is a plugin whose event queue the test holds. Its connection
// answers failureCommand at once, so nothing but the queue delays the command.
type queuedEventsPlugin struct {
	proc    *process.Process
	bridge  *rpc.DirectBridge
	ran     atomic.Bool              // the command reached the plugin
	gate    chan process.EventResult // a gate in the queue holds the worker until it is read
	gates   int                      // admitted gates
	release func()                   // reads every gate, so the worker goes on
}

// newQueuedEventsPlugin starts the plugin with nothing in its queue. The queue has
// the smallest size a plugin can configure.
func newQueuedEventsPlugin(t *testing.T) *queuedEventsPlugin {
	t.Helper()
	p := &queuedEventsPlugin{bridge: rpc.NewDirectBridge(), gate: make(chan process.EventResult)}
	engineSide, pluginSide := net.Pipe()
	conn := muxPluginConn(t, engineSide)
	p.bridge.SetExecuteCommand(func(string, string, []string, string, []rpc.PipeOperation) (*rpc.ExecuteCommandOutput, error) {
		p.ran.Store(true)
		return &rpc.ExecuteCommandOutput{Status: plugin.StatusDone, Data: []byte(`{}`)}, nil
	})
	p.bridge.SetReady()
	conn.SetBridge(p.bridge)
	served := make(chan struct{})
	// The worker stands in for the SDK's bridge loop. Closing the callbacks ends it.
	go func() {
		defer close(served)
		for request := range p.bridge.ExecuteCommandRequests() {
			out, err := p.bridge.RunExecuteCommand(request)
			request.Result <- rpc.ExecuteCommandResult{Output: out, Err: err}
		}
	}()

	p.proc = process.NewProcess(plugin.PluginConfig{Name: failureEndpoint, DeliveryQueueMax: plugin.MinDeliveryQueueMax})
	p.proc.SetConn(conn)
	p.proc.SetRunning(true)
	p.proc.StartDelivery(t.Context())
	p.release = sync.OnceFunc(func() {
		for range p.gates {
			<-p.gate
		}
	})
	t.Cleanup(func() {
		p.release() // MUST come before Wait: the worker may be held at a gate.
		p.proc.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(t, p.proc.Wait(ctx))
		p.bridge.CloseCallbacks()
		<-served
		_ = engineSide.Close()
		_ = pluginSide.Close()
	})
	return p
}

// hold puts one gate in the queue.
func (p *queuedEventsPlugin) hold(t *testing.T) {
	t.Helper()
	require.True(t, p.proc.Deliver(process.EventDelivery{Barrier: true, Result: p.gate}))
	p.gates++
}

// fill puts gates in the queue until it takes no more. The worker is held at the
// first one, so no place becomes free.
func (p *queuedEventsPlugin) fill(t *testing.T) {
	t.Helper()
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		admitted := p.proc.DeliverContext(ctx, process.EventDelivery{Barrier: true, Result: p.gate})
		cancel()
		if !admitted {
			require.GreaterOrEqual(t, p.gates, plugin.MinDeliveryQueueMax, "control: the queue refused a gate before it was full")
			return
		}
		p.gates++
	}
}

// failEvent has the plugin refuse one event. The queue keeps that failure for the
// life of the process.
func (p *queuedEventsPlugin) failEvent(t *testing.T) {
	t.Helper()
	failed := make(chan process.EventResult, 1)
	require.True(t, p.proc.Deliver(process.EventDelivery{Output: "event", Result: failed}))
	callback := <-p.bridge.CallbackCh()
	callback.Result <- rpc.BridgeCallbackResult{Err: errors.New("the plugin refused the event")}
	require.Error(t, (<-failed).Err, "control: the event was to fail")
	require.ErrorIs(t, p.proc.DrainEventsApplied(t.Context()), process.ErrEventApplicationFailed, "control: the queue keeps the failure")
}

// run sends failureCommand and answers its outcome on a channel. strict is the
// drain that "clear bgp rib out" asks for.
func (p *queuedEventsPlugin) run(declared, strict bool, limit time.Duration) <-chan error {
	cmd := failureRegistration(p.proc, limit)
	cmd.AfterQueuedEvents = declared
	d := NewDispatcher()
	d.registry.commands[cmd.LowerName] = cmd
	done := make(chan error, 1)
	go func() {
		resp, err := d.routeToProcessWithEvents(failureContext(failureEndpoint), cmd, nil, nil, "*", strict)
		if err == nil && resp.Status != plugin.StatusDone {
			err = errors.New(resp.Error)
		}
		done <- err
	}()
	return done
}

// waitOutcome answers the outcome of a command that nothing holds any more.
func waitOutcome(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("the command never ended")
		return nil
	}
}

// requireHeld fails when the command ran or ended although events wait before it.
// Only the test releases the queue, so the time given here cannot fail a correct
// command. It lets one that overtakes the queue do so.
func (p *queuedEventsPlugin) requireHeld(t *testing.T, done <-chan error) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("the command ended while events waited before it: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	require.False(t, p.ran.Load(), "the command overtook the events queued for its plugin")
}

// TestDeclaredCommandWaitsForQueuedEvents runs one command of a plugin whose event
// queue is held, with and without the declaration.
//
// VALIDATES: AC-31 (c) and (d) of the graceful restart defects. A command that declares
// AfterQueuedEvents runs after the queued events, also after an event that failed
// earlier, and waits for a place in a full queue. Its time limit and a stopped plugin
// refuse it, and it is then never sent. A command without the declaration runs at once,
// and a caller of the strict drain is still refused after a failed event.
// PREVENTS: purge-stale and retain-routes overtaking a neighbor's UPDATEs in bgp-rib.
func TestDeclaredCommandWaitsForQueuedEvents(t *testing.T) {
	const ample = 10 * time.Second
	t.Run("waits for the queue", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.hold(t)
		done := p.run(true, false, ample)
		p.requireHeld(t, done)
		p.release()
		require.NoError(t, waitOutcome(t, done))
		require.True(t, p.ran.Load())
	})
	t.Run("goes on after an earlier failed event", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.failEvent(t)
		p.hold(t)
		done := p.run(true, false, ample)
		p.requireHeld(t, done)
		p.release()
		require.NoError(t, waitOutcome(t, done))
		require.True(t, p.ran.Load())
	})
	t.Run("the strict drain refuses after an earlier failed event", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.failEvent(t)
		require.ErrorIs(t, waitOutcome(t, p.run(true, true, ample)), process.ErrEventApplicationFailed)
		require.False(t, p.ran.Load(), "the refused command was sent")
	})
	t.Run("waits for a place in a full queue", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.fill(t)
		done := p.run(true, false, ample)
		p.requireHeld(t, done)
		p.release()
		require.NoError(t, waitOutcome(t, done))
	})
	t.Run("the time limit refuses it", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.failEvent(t)
		p.hold(t)
		err := waitOutcome(t, p.run(true, false, 20*time.Millisecond))
		require.ErrorIs(t, err, context.DeadlineExceeded)
		requireOneFix(t, err.Error(), "Cannot run "+failureCommand+" on plugin "+failureEndpoint, "ze show errors")
		require.Contains(t, err.Error(), "did not handle them within 20ms")
		require.False(t, p.ran.Load(), "the refused command was sent")
	})
	t.Run("the time limit covers a full queue", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.fill(t)
		require.ErrorIs(t, waitOutcome(t, p.run(true, false, 20*time.Millisecond)), context.DeadlineExceeded)
		require.False(t, p.ran.Load(), "the refused command was sent")
	})
	t.Run("a stopped plugin refuses it", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.hold(t)
		done := p.run(true, false, ample)
		p.requireHeld(t, done)
		p.proc.Stop()
		require.Error(t, waitOutcome(t, done))
		require.False(t, p.ran.Load(), "the refused command was sent")
	})
	t.Run("without the declaration it runs at once", func(t *testing.T) {
		p := newQueuedEventsPlugin(t)
		p.hold(t)
		require.NoError(t, waitOutcome(t, p.run(false, false, ample)))
		require.True(t, p.ran.Load())
	})
}
