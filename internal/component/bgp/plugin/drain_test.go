// Design: docs/architecture/update-building.md — BGP stop-drain failure, refusal, and budget verification
// Related: drain.go — handleBGPDrain, verifyBGPDrainOnShutdown
// Related: ../reactor/drain.go — Reactor.RunStopDrain

package plugin_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// The dispatcher judges the reactor's drain-replay line against its node in
	// ze-rib-cmd.yang, which a daemon links through the plugin composition root.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib/yang"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type stubRIBHandlers struct {
	onDeliver func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request)
	onCommand func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request)
}

func startStubRIBDrainServer(t *testing.T, handlers stubRIBHandlers) (*reactor.Reactor, *process.Process) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })

	runnerName := "test-stub-bgp-rib-" + strings.ReplaceAll(t.Name(), "/", "-")
	exited := make(chan struct{})
	require.NoError(t, registry.Register(registry.Registration{
		Name:       runnerName,
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			defer close(exited)
			pluginMux := rpc.NewMuxConn(rpc.NewConn(conn, conn))
			defer func() { _ = pluginMux.Close() }()
			for req := range pluginMux.Requests() {
				switch req.Method {
				case "ze-plugin-callback:deliver-batch":
					if handlers.onDeliver != nil {
						handlers.onDeliver(t.Context(), pluginMux, req)
					} else {
						_ = pluginMux.SendOK(t.Context(), req.ID)
					}
				case "ze-plugin-callback:execute-command":
					if handlers.onCommand != nil {
						handlers.onCommand(t.Context(), pluginMux, req)
					} else {
						_ = pluginMux.SendResult(t.Context(), req.ID, map[string]any{"status": "done"})
					}
				default:
					_ = pluginMux.SendError(t.Context(), req.ID, "unexpected method "+req.Method)
				}
			}
			return 0
		},
	}))

	proc := process.NewProcess(plugin.PluginConfig{
		Name:     "bgp-rib",
		Run:      runnerName,
		Internal: true,
		Encoder:  plugin.EncodingJSON,
	})
	require.NoError(t, proc.StartWithContext(t.Context()))
	require.NoError(t, proc.InitConns())
	t.Cleanup(func() {
		proc.Stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = proc.Wait(waitCtx)
		select {
		case <-exited:
		case <-waitCtx.Done():
		}
	})

	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)
	results := srv.Dispatcher().Registry().Register(proc, []pluginserver.CommandDef{{
		Name:      "request bgp rib drain-replay",
		ShortHelp: "Replay Adj-RIB-Out during graceful-shutdown drain",
		Hidden:    true,
		Timeout:   5 * time.Second,
	}})
	require.Len(t, results, 1)
	require.True(t, results[0].OK, "drain-replay command must register: %s", results[0].Error)

	r := reactor.New(&reactor.Config{LocalAS: 65000, DrainOnShutdownSec: 1})
	r.SetPluginServer(srv)
	return r, proc
}

func recentReactorMessagesSince(before time.Time) []string {
	entries := slogutil.GlobalLogRing().Recent(0)
	var msgs []string
	for _, e := range entries {
		if e.Component == "bgp.reactor" && !e.Timestamp.Before(before) {
			msgs = append(msgs, e.Message)
		}
	}
	return msgs
}

// TestBGPStopDrainWalkFailureProceeds verifies AC-36: when DrainEventsApplied
// fails (deadline, retained earlier delivery failure, or stopped owner) or when
// request bgp rib drain-replay fails (refused older epoch or command error),
// RunStopDrain logs the failure with the returned error, skips or abandons the
// walk, reports "Adj-RIB-Out replay not completed:" on "bgp drain finished",
// proceeds through the wait without returning the replay error, and keeps the
// drain scope active so live writes until teardown stay tagged.
//
// VALIDATES: AC-36 (redesign round 1 I-3): walk and barrier failures never
// abort the daemon stop or clear the drain scope, and never log as a completed
// Adj-RIB-Out replay.
// PREVENTS: a wedged or failing bgp-rib blocking daemon shutdown or silently
// reporting a completed re-advertisement.
func TestBGPStopDrainWalkFailureProceeds(t *testing.T) {
	t.Run("DrainEventsApplied deadline", func(t *testing.T) {
		release := make(chan struct{})
		var cmdCalls atomic.Int32
		r, proc := startStubRIBDrainServer(t, stubRIBHandlers{
			onDeliver: func(_ context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				<-release
				_ = mux.SendOK(context.Background(), req.ID)
			},
			onCommand: func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				cmdCalls.Add(1)
				_ = mux.SendResult(ctx, req.ID, map[string]any{"status": "done"})
			},
		})
		t.Cleanup(func() { close(release) })

		// Queue one event so DrainEventsApplied blocks behind the held delivery.
		require.True(t, proc.Deliver(process.EventDelivery{Output: `{"event":"held"}`}))

		since := time.Now()
		deadline := time.Now().Add(60 * time.Millisecond)
		err := r.RunStopDrain(t.Context(), 0, 10*time.Millisecond, deadline)
		require.NoError(t, err, "stop drain must proceed when DrainEventsApplied hits deadline")
		assert.Zero(t, cmdCalls.Load(), "walk must not be dispatched when DrainEventsApplied fails")
		assert.True(t, r.DrainScope().Router, "drain scope must stay active for live writes")

		msgs := strings.Join(recentReactorMessagesSince(since), "\n")
		assert.Contains(t, msgs, "bgp drain: Adj-RIB-Out replay skipped:")
		assert.Contains(t, msgs, "bgp drain finished")
		assert.Contains(t, msgs, "Adj-RIB-Out replay not completed:")
	})

	t.Run("DrainEventsApplied retained delivery failure", func(t *testing.T) {
		failed := make(chan struct{})
		var cmdCalls atomic.Int32
		r, proc := startStubRIBDrainServer(t, stubRIBHandlers{
			onDeliver: func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				_ = mux.SendError(ctx, req.ID, "retained projection error")
			},
			onCommand: func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				cmdCalls.Add(1)
				_ = mux.SendResult(ctx, req.ID, map[string]any{"status": "done"})
			},
		})

		require.True(t, proc.Deliver(process.EventDelivery{
			Output:    `{"event":"bad"}`,
			OnFailure: func() { close(failed) },
		}))
		select {
		case <-failed:
		case <-time.After(5 * time.Second):
			t.Fatal("failed delivery did not settle")
		}

		since := time.Now()
		err := r.RunStopDrain(t.Context(), 0, 10*time.Millisecond, time.Now().Add(2*time.Second))
		require.NoError(t, err, "stop drain must proceed after retained delivery failure")
		assert.Zero(t, cmdCalls.Load(), "walk must not be dispatched after retained delivery failure")
		assert.True(t, r.DrainScope().Router, "drain scope must stay active for live writes")

		msgs := strings.Join(recentReactorMessagesSince(since), "\n")
		assert.Contains(t, msgs, "bgp drain: Adj-RIB-Out replay skipped:")
		assert.Contains(t, msgs, "retained projection error")
		assert.Contains(t, msgs, "Adj-RIB-Out replay not completed:")
	})

	t.Run("DrainEventsApplied stopped owner", func(t *testing.T) {
		entered := make(chan struct{})
		releaseDeliver := make(chan struct{})
		var cmdCalls atomic.Int32
		r, proc := startStubRIBDrainServer(t, stubRIBHandlers{
			onDeliver: func(_ context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				select {
				case <-entered:
				default:
					close(entered)
				}
				<-releaseDeliver
				_ = mux.SendOK(context.Background(), req.ID)
			},
			onCommand: func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				cmdCalls.Add(1)
				_ = mux.SendResult(ctx, req.ID, map[string]any{"status": "done"})
			},
		})
		t.Cleanup(func() { close(releaseDeliver) })

		require.True(t, proc.Deliver(process.EventDelivery{Output: `{"event":"hold-until-stop"}`}))
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("delivery handler did not enter")
		}

		// Stop the bgp-rib owner while RunStopDrain is blocked in DrainEventsApplied
		// (waiting for the held delivery). Waiting until DrainScope().Router flips
		// ensures RunStopDrain has passed the Running() pre-check before Stop runs.
		stopDone := make(chan struct{})
		go func() {
			defer close(stopDone)
			for !r.DrainScope().Router {
				time.Sleep(time.Millisecond)
			}
			time.Sleep(15 * time.Millisecond)
			proc.Stop()
		}()

		since := time.Now()
		err := r.RunStopDrain(t.Context(), 0, 10*time.Millisecond, time.Now().Add(2*time.Second))
		<-stopDone
		require.NoError(t, err, "stop drain must proceed when bgp-rib stops")
		assert.Zero(t, cmdCalls.Load(), "walk must not run against a stopped owner")
		assert.True(t, r.DrainScope().Router, "drain scope must stay active for live writes")

		msgs := strings.Join(recentReactorMessagesSince(since), "\n")
		assert.Contains(t, msgs, "bgp drain: Adj-RIB-Out replay skipped:")
		assert.Contains(t, msgs, "bgp drain finished")
		assert.Contains(t, msgs, "Adj-RIB-Out replay not completed:")
	})

	t.Run("drain-replay refused for older epoch", func(t *testing.T) {
		r, _ := startStubRIBDrainServer(t, stubRIBHandlers{
			onCommand: func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				var in rpc.ExecuteCommandInput
				_ = json.Unmarshal(req.Params, &in)
				_ = mux.SendError(ctx, req.ID, "request bgp rib drain-replay: epoch (0, 1) is older than active snapshot epoch (0, 2)")
			},
		})

		since := time.Now()
		err := r.RunStopDrain(t.Context(), 0, 10*time.Millisecond, time.Now().Add(2*time.Second))
		require.NoError(t, err, "stop drain must proceed when drain-replay refuses an older epoch")
		assert.True(t, r.DrainScope().Router, "drain scope must stay active for live writes")

		msgs := strings.Join(recentReactorMessagesSince(since), "\n")
		assert.Contains(t, msgs, "bgp drain: Adj-RIB-Out replay failed:")
		assert.Contains(t, msgs, "older than active snapshot epoch")
		assert.Contains(t, msgs, "Adj-RIB-Out replay not completed:")
	})

	t.Run("drain-replay returns command error", func(t *testing.T) {
		r, _ := startStubRIBDrainServer(t, stubRIBHandlers{
			onCommand: func(ctx context.Context, mux *rpc.MuxConn, req *rpc.Request) {
				_ = mux.SendError(ctx, req.ID, "rib walk error: simulated failure")
			},
		})

		since := time.Now()
		err := r.RunStopDrain(t.Context(), 0, 10*time.Millisecond, time.Now().Add(2*time.Second))
		require.NoError(t, err, "stop drain must proceed when drain-replay returns an error")
		assert.True(t, r.DrainScope().Router, "drain scope must stay active for live writes")

		msgs := strings.Join(recentReactorMessagesSince(since), "\n")
		assert.Contains(t, msgs, "bgp drain: Adj-RIB-Out replay failed:")
		assert.Contains(t, msgs, "simulated failure")
		assert.Contains(t, msgs, "Adj-RIB-Out replay not completed:")
	})
}

// TestBGPDrainRefusals verifies AC-26: when bgp-rib is not loaded (no owner
// registered for "request bgp rib drain-replay"), RunStopDrain logs the exact
// no-Adj-RIB-Out-replay warning, keeps the drain scope active for live writes,
// waits the bounded duration, logs "bgp drain finished" with the incomplete
// replay notice, and returns nil.
//
// VALIDATES: AC-26: BGP stop-drain degrades loudly without failing shutdown
// when bgp-rib is absent.
// PREVENTS: a silent no-op or panic when bgp-rib is not loaded during stop.
func TestBGPDrainRefusals(t *testing.T) {
	srv, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, nil)
	require.NoError(t, err)

	r := reactor.New(&reactor.Config{LocalAS: 65000, DrainOnShutdownSec: 1})
	r.SetPluginServer(srv)

	since := time.Now()
	err = r.RunStopDrain(t.Context(), 0, 15*time.Millisecond, time.Now().Add(2*time.Second))
	require.NoError(t, err, "missing bgp-rib must not return an error from RunStopDrain")
	assert.True(t, r.DrainScope().Router, "drain scope must remain active for live writes")
	assert.Equal(t, uint64(1), r.DrainScope().Epoch.Counter)

	msgs := strings.Join(recentReactorMessagesSince(since), "\n")
	assert.Contains(t, msgs, "bgp drain: no Adj-RIB-Out replay (bgp-rib is not loaded): routes already advertised keep their attributes; routes written during the drain carry GRACEFUL_SHUTDOWN")
	assert.Contains(t, msgs, "bgp drain finished")
	assert.Contains(t, msgs, "Adj-RIB-Out replay not completed:")
}

// TestBGPGracefulShutdownWaitOverBudgetRefused verifies AC-5: a configured
// `bgp drain-on-shutdown` above the BGP drain budget (rpc.DrainCeilingSeconds)
// is refused with an operator-facing error naming the leaf, value, budget, and
// fix, while 0 and rpc.DrainCeilingSeconds are accepted.
//
// VALIDATES: AC-5: commit verification and startup config parsing bound
// `bgp drain-on-shutdown` to the daemon drain budget.
// PREVENTS: committing a drain wait longer than the daemon allows, which the
// supervisor would kill mid-drain.
func TestBGPGracefulShutdownWaitOverBudgetRefused(t *testing.T) {
	over := rpc.DrainCeilingSeconds + 1
	_, err := reactor.GlobalsFromTree(map[string]any{
		"drain-on-shutdown": strconv.Itoa(over),
	})
	require.Error(t, err, "drain-on-shutdown above budget must be refused")

	var opErr *opererr.Error
	require.True(t, errors.As(err, &opErr), "refusal must be an opererr.Error, got %T: %v", err, err)
	assert.Contains(t, err.Error(), "bgp drain-on-shutdown")
	assert.Contains(t, err.Error(), strconv.Itoa(over))
	assert.Contains(t, err.Error(), strconv.Itoa(rpc.DrainCeilingSeconds))
	assert.Contains(t, opErr.Fix(), "set bgp drain-on-shutdown "+strconv.Itoa(rpc.DrainCeilingSeconds))

	for _, valid := range []uint32{0, uint32(rpc.DrainCeilingSeconds)} {
		globals, okErr := reactor.GlobalsFromTree(map[string]any{
			"drain-on-shutdown": strconv.FormatUint(uint64(valid), 10),
		})
		require.NoError(t, okErr, "value %d must be accepted", valid)
		assert.Equal(t, valid, globals.DrainOnShutdownSec)
	}
}
