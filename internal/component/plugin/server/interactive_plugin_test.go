// Design: docs/architecture/api/process-protocol.md -- interactive command session RPC messages
// Design: docs/architecture/api/commands.md -- a command that holds a session
// Related: interactive_plugin.go -- plugin-forwarded interactive session implementation
// Related: dispatch_registry.go -- engineOps entries for interactive-output and interactive-exit

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugipc "github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type recordingSessionIO struct {
	mu      sync.Mutex
	outputs []recordedOutput
	done    chan struct{}
}

type recordedOutput struct {
	stream InteractiveStream
	data   []byte
}

func newRecordingSessionIO() *recordingSessionIO {
	return &recordingSessionIO{done: make(chan struct{})}
}

func (r *recordingSessionIO) WriteOutput(stream InteractiveStream, data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	copied := append([]byte(nil), data...)
	r.outputs = append(r.outputs, recordedOutput{stream: stream, data: copied})
	return nil
}

func (r *recordingSessionIO) Done() <-chan struct{} { return r.done }

func (r *recordingSessionIO) EndReason() InteractiveEndReason { return InteractiveEndUnspecified }

func (r *recordingSessionIO) allStdout() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	var buf []byte
	for _, out := range r.outputs {
		if out.stream == InteractiveStreamStdout {
			buf = append(buf, out.data...)
		}
	}
	return buf
}

// TestPluginInteractiveRoundTripBridge exercises the engine-to-plugin and
// plugin-to-engine interactive session round trip over DirectBridge typed slots
// installed by engineOps.typedWire.
//
// VALIDATES: spec-container-5-shell Phase 3 DirectBridge interactive forwarding,
// chunk splitting (<= 16384 bytes), resize, signal, synchronous output delivery,
// and exit reporting.
// PREVENTS: bridge typed slots drifting from engineOps or dropping chunks/controls.
func TestPluginInteractiveRoundTripBridge(t *testing.T) {
	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(srv.cancel)
	t.Cleanup(srv.Stop)

	proc := process.NewProcess(plugin.PluginConfig{Name: "bridge-echo"})
	bridge := rpc.NewDirectBridge()
	for _, op := range allEngineOps() {
		if op.typedWire != nil {
			op.typedWire(srv, proc, bridge)
		}
	}

	var (
		mu          sync.Mutex
		inputChunks [][]byte
		eofSeen     bool
		resizes     [][2]int
		signals     []string
		closeReason string
	)
	ioSink := newRecordingSessionIO()
	handle := &pluginInteractiveHandle{
		manager:    srv.Sessions(),
		sessionID:  "bridge-1",
		pluginName: proc.Name(),
		proc:       proc,
		bridge:     bridge,
		ioSink:     ioSink,
		limits:     DefaultInteractiveLimits(),
		done:       make(chan struct{}),
	}
	require.NoError(t, srv.Sessions().registerActivePluginSession(handle))

	bridge.SetInteractiveInput(func(ctx context.Context, in rpc.InteractiveInputInput) error {
		raw, decErr := rpc.DecodeInteractiveChunk(in.Data, in.EOF)
		if decErr != nil {
			return decErr
		}
		mu.Lock()
		if len(raw) > 0 {
			inputChunks = append(inputChunks, raw)
		}
		if in.EOF {
			eofSeen = true
		}
		mu.Unlock()
		if len(raw) > 0 {
			encoded, encErr := rpc.EncodeInteractiveChunk(raw)
			if encErr != nil {
				return encErr
			}
			return bridge.InteractiveOutput(ctx, rpc.InteractiveOutputInput{
				SessionID: in.SessionID,
				Stream:    "stdout",
				Data:      encoded,
			})
		}
		return nil
	})
	bridge.SetInteractiveResize(func(_ context.Context, in rpc.InteractiveResizeInput) error {
		mu.Lock()
		resizes = append(resizes, [2]int{in.Cols, in.Rows})
		mu.Unlock()
		return nil
	})
	bridge.SetInteractiveSignal(func(_ context.Context, in rpc.InteractiveSignalInput) error {
		mu.Lock()
		signals = append(signals, in.Signal)
		mu.Unlock()
		return nil
	})
	bridge.SetInteractiveClose(func(_ context.Context, in rpc.InteractiveCloseInput) error {
		mu.Lock()
		closeReason = in.Reason
		mu.Unlock()
		return nil
	})
	bridge.SetReady()
	t.Cleanup(func() {
		bridge.StopDelivery()
		bridge.StopDispatch()
	})

	payload := bytes.Repeat([]byte("z"), rpc.InteractiveChunkMaxBytes+500)
	require.NoError(t, handle.WriteInput(payload))
	require.NoError(t, handle.CloseInput())
	require.NoError(t, handle.Resize(120, 40))
	require.NoError(t, handle.Signal(InteractiveSignalINT))
	require.NoError(t, handle.Close(InteractiveEndClientClosed))

	exitStatus := 7
	require.NoError(t, bridge.InteractiveExit(context.Background(), rpc.InteractiveExitInput{
		SessionID:  "bridge-1",
		ExitStatus: &exitStatus,
		Reason:     "exited",
	}))
	exit := handle.Wait()
	assert.Equal(t, InteractiveEndExited, exit.Reason)
	assert.Equal(t, 7, exit.ExitStatus)
	assert.Equal(t, InteractiveSignalUnspecified, exit.Signal)

	mu.Lock()
	require.Len(t, inputChunks, 2)
	assert.Len(t, inputChunks[0], rpc.InteractiveChunkMaxBytes)
	assert.Len(t, inputChunks[1], 500)
	assert.True(t, eofSeen)
	assert.Equal(t, [][2]int{{120, 40}}, resizes)
	assert.Equal(t, []string{"INT"}, signals)
	assert.Equal(t, "client-closed", closeReason)
	mu.Unlock()

	assert.Equal(t, payload, ioSink.allStdout())
}

// TestPluginInteractiveRoundTripSocket exercises openPluginInteractiveSession
// and the engineOps JSON RPC path over a real net.Pipe muxed connection.
//
// VALIDATES: spec-container-5-shell Phase 3 socket transport round-trip for all
// seven interactive session messages.
// PREVENTS: external plugin socket forwarding breaking on mux framing or JSON
// encoding/decoding.
func TestPluginInteractiveRoundTripSocket(t *testing.T) {
	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(srv.cancel)
	t.Cleanup(srv.Stop)

	pm := process.NewProcessManager(nil)
	srv.SetProcessManagerForTest(pm)

	engineSide, pluginSide := net.Pipe()
	engineMux := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	pluginMux := rpc.NewMuxConn(rpc.NewConn(pluginSide, pluginSide))
	engineConn := plugipc.NewMuxPluginConn(engineMux)
	t.Cleanup(func() {
		_ = engineConn.Close()
		_ = pluginMux.Close()
	})

	proc := process.NewProcess(plugin.PluginConfig{Name: "socket-echo"})
	proc.SetConn(engineConn)
	require.NoError(t, pm.AddProcess(proc.Name(), proc))

	const cmdPrefix = "request socket-echo run"
	require.NoError(t, srv.Sessions().RegisterDynamicPluginInteractive(proc.Name(), cmdPrefix, InteractiveOneShotBounded))
	t.Cleanup(func() { srv.Sessions().UnregisterDynamicPluginInteractive(proc.Name()) })

	// Engine-side reader dispatches plugin->engine interactive-output/exit ops.
	engineDone := make(chan struct{})
	go func() {
		defer close(engineDone)
		for {
			req, readErr := engineConn.ReadRequest(t.Context())
			if readErr != nil {
				return
			}
			srv.dispatchPluginRPCContext(t.Context(), proc, engineConn, req)
		}
	}()

	var (
		mu          sync.Mutex
		gotOpen     rpc.InteractiveOpenInput
		gotInput    []byte
		gotEOF      bool
		gotResize   rpc.InteractiveResizeInput
		gotSignal   rpc.InteractiveSignalInput
		gotClose    rpc.InteractiveCloseInput
		pluginReady = make(chan struct{})
	)
	pluginDone := make(chan struct{})
	go func() {
		defer close(pluginDone)
		close(pluginReady)
		for req := range pluginMux.Requests() {
			switch req.Method {
			case rpc.MethodInteractiveOpen:
				in, decErr := rpc.DecodeInteractiveMessage[rpc.InteractiveOpenInput](req.Params)
				if decErr != nil {
					_ = pluginMux.SendError(context.Background(), req.ID, decErr.Error())
					return
				}
				mu.Lock()
				gotOpen = in
				mu.Unlock()
				_ = pluginMux.SendResult(context.Background(), req.ID, rpc.InteractiveOpenOutput{
					IdleTimeoutSeconds:     60,
					AbsoluteTimeoutSeconds: 120,
				})
			case rpc.MethodInteractiveInput:
				in, decErr := rpc.DecodeInteractiveMessage[rpc.InteractiveInputInput](req.Params)
				if decErr != nil {
					_ = pluginMux.SendError(context.Background(), req.ID, decErr.Error())
					return
				}
				raw, _ := rpc.DecodeInteractiveChunk(in.Data, in.EOF)
				mu.Lock()
				gotInput = append(gotInput, raw...)
				if in.EOF {
					gotEOF = true
				}
				mu.Unlock()
				if len(raw) > 0 {
					enc, encErr := rpc.EncodeInteractiveChunk(append([]byte("echo:"), raw...))
					if encErr != nil {
						_ = pluginMux.SendError(context.Background(), req.ID, encErr.Error())
						return
					}
					if _, callErr := pluginMux.CallRPC(context.Background(), rpc.MethodInteractiveOutput, rpc.InteractiveOutputInput{
						SessionID: in.SessionID,
						Stream:    "stdout",
						Data:      enc,
					}); callErr != nil {
						_ = pluginMux.SendError(context.Background(), req.ID, callErr.Error())
						return
					}
				}
				_ = pluginMux.SendOK(context.Background(), req.ID)
				if in.EOF {
					status := 0
					_, _ = pluginMux.CallRPC(context.Background(), rpc.MethodInteractiveExit, rpc.InteractiveExitInput{
						SessionID:  in.SessionID,
						ExitStatus: &status,
						Reason:     "exited",
					})
				}
			case rpc.MethodInteractiveResize:
				in, _ := rpc.DecodeInteractiveMessage[rpc.InteractiveResizeInput](req.Params)
				mu.Lock()
				gotResize = in
				mu.Unlock()
				_ = pluginMux.SendOK(context.Background(), req.ID)
			case rpc.MethodInteractiveSignal:
				in, _ := rpc.DecodeInteractiveMessage[rpc.InteractiveSignalInput](req.Params)
				mu.Lock()
				gotSignal = in
				mu.Unlock()
				_ = pluginMux.SendOK(context.Background(), req.ID)
			case rpc.MethodInteractiveClose:
				in, _ := rpc.DecodeInteractiveMessage[rpc.InteractiveCloseInput](req.Params)
				mu.Lock()
				gotClose = in
				mu.Unlock()
				_ = pluginMux.SendOK(context.Background(), req.ID)
			default:
				_ = pluginMux.SendError(context.Background(), req.ID, "unexpected method: "+req.Method)
			}
		}
	}()
	<-pluginReady

	ioSink := newRecordingSessionIO()
	req := InteractiveRequest{
		SessionID: "sock-1",
		Command:   cmdPrefix,
		Args:      command.ValidatedArgs{},
		Username:  "admin",
		Surface:   "ssh",
		Terminal:  &InteractiveTerminal{Term: "xterm-256color", Cols: 80, Rows: 24},
	}
	handle, err := openPluginInteractiveSession(context.Background(), srv, proc.Name(), cmdPrefix, &req, ioSink)
	require.NoError(t, err)
	assert.Equal(t, InteractiveLimits{IdleTimeout: 60 * time.Second, AbsoluteTimeout: 120 * time.Second}, handle.Limits())

	require.NoError(t, handle.Resize(100, 30))
	require.NoError(t, handle.Signal(InteractiveSignalTERM))
	require.NoError(t, handle.WriteInput([]byte("hello")))
	require.NoError(t, handle.CloseInput())

	exit := handle.Wait()
	assert.Equal(t, InteractiveEndExited, exit.Reason)
	assert.Equal(t, 0, exit.ExitStatus)
	assert.Equal(t, []byte("echo:hello"), ioSink.allStdout())

	require.NoError(t, handle.Close(InteractiveEndClientClosed))

	mu.Lock()
	assert.Equal(t, "sock-1", gotOpen.SessionID)
	assert.Equal(t, cmdPrefix, gotOpen.Command)
	assert.Equal(t, "admin", gotOpen.Caller)
	assert.Equal(t, "ssh", gotOpen.Surface)
	require.NotNil(t, gotOpen.Terminal)
	assert.Equal(t, 80, gotOpen.Terminal.Cols)
	assert.Equal(t, 24, gotOpen.Terminal.Rows)
	assert.Equal(t, []byte("hello"), gotInput)
	assert.True(t, gotEOF)
	assert.Equal(t, 100, gotResize.Cols)
	assert.Equal(t, 30, gotResize.Rows)
	assert.Equal(t, "TERM", gotSignal.Signal)
	assert.Equal(t, "client-closed", gotClose.Reason)
	mu.Unlock()

	_ = engineConn.Close()
	_ = pluginMux.Close()
	<-engineDone
	<-pluginDone
}

// TestPluginInteractiveWrongOwnerRefused verifies that interactive-output and
// interactive-exit fail closed when sent by any process other than the exact
// *process.Process generation that opened the session.
//
// VALIDATES: fail-closed session-id ownership check across both different names
// and restarted same-name process instances.
// PREVENTS: a plugin injecting output into or closing another plugin's session.
func TestPluginInteractiveWrongOwnerRefused(t *testing.T) {
	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(srv.cancel)
	t.Cleanup(srv.Stop)

	owner := process.NewProcess(plugin.PluginConfig{Name: "echo"})
	other := process.NewProcess(plugin.PluginConfig{Name: "other"})
	replacement := process.NewProcess(plugin.PluginConfig{Name: "echo"})

	ioSink := newRecordingSessionIO()
	handle := &pluginInteractiveHandle{
		manager:    srv.Sessions(),
		sessionID:  "owned-1",
		pluginName: owner.Name(),
		proc:       owner,
		ioSink:     ioSink,
		limits:     DefaultInteractiveLimits(),
		done:       make(chan struct{}),
	}
	require.NoError(t, srv.Sessions().registerActivePluginSession(handle))

	enc, err := rpc.EncodeInteractiveChunk([]byte("spoofed"))
	require.NoError(t, err)
	outParams, err := json.Marshal(rpc.InteractiveOutputInput{
		SessionID: "owned-1",
		Stream:    "stdout",
		Data:      enc,
	})
	require.NoError(t, err)
	exitParams, err := json.Marshal(rpc.InteractiveExitInput{
		SessionID: "owned-1",
		Reason:    "exited",
	})
	require.NoError(t, err)

	for _, caller := range []*process.Process{other, replacement, nil} {
		_, outErr := srv.opInteractiveOutput(context.Background(), caller, outParams)
		require.Error(t, outErr)
		_, exitErr := srv.opInteractiveExit(context.Background(), caller, exitParams)
		require.Error(t, exitErr)
	}
	assert.Empty(t, ioSink.allStdout())

	// Owner can still deliver output and exit.
	_, err = srv.opInteractiveOutput(context.Background(), owner, outParams)
	require.NoError(t, err)
	assert.Equal(t, []byte("spoofed"), ioSink.allStdout())
	_, err = srv.opInteractiveExit(context.Background(), owner, exitParams)
	require.NoError(t, err)
	assert.Equal(t, InteractiveEndExited, handle.Wait().Reason)
}

// TestPluginInteractiveEndPluginSessions verifies that EndPluginSessions ends
// every active session owned by the stopped plugin with
// InteractiveEndPluginStopped and leaves other plugins' sessions running.
//
// VALIDATES: plugin-stopped teardown hook invoked by cleanupProcess.
// PREVENTS: Wait hanging forever when a plugin dies mid-session.
func TestPluginInteractiveEndPluginSessions(t *testing.T) {
	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(srv.cancel)
	t.Cleanup(srv.Stop)

	deadProc := process.NewProcess(plugin.PluginConfig{Name: "dying-plugin"})
	liveProc := process.NewProcess(plugin.PluginConfig{Name: "healthy-plugin"})

	deadHandle := &pluginInteractiveHandle{
		manager:    srv.Sessions(),
		sessionID:  "dead-1",
		pluginName: deadProc.Name(),
		proc:       deadProc,
		ioSink:     newRecordingSessionIO(),
		limits:     DefaultInteractiveLimits(),
		done:       make(chan struct{}),
	}
	liveHandle := &pluginInteractiveHandle{
		manager:    srv.Sessions(),
		sessionID:  "live-1",
		pluginName: liveProc.Name(),
		proc:       liveProc,
		ioSink:     newRecordingSessionIO(),
		limits:     DefaultInteractiveLimits(),
		done:       make(chan struct{}),
	}
	require.NoError(t, srv.Sessions().registerActivePluginSession(deadHandle))
	require.NoError(t, srv.Sessions().registerActivePluginSession(liveHandle))

	srv.Sessions().EndPluginSessions(deadProc.Name())

	deadExit := deadHandle.Wait()
	assert.Equal(t, InteractiveEndPluginStopped, deadExit.Reason)
	require.Error(t, deadExit.Err)
	assert.Contains(t, deadExit.Err.Error(), deadProc.Name())

	select {
	case <-liveHandle.done:
		t.Fatal("EndPluginSessions terminated unrelated plugin session")
	default:
	}
	liveHandle.deliverExit(InteractiveExit{Reason: InteractiveEndExited})
	assert.Equal(t, InteractiveEndExited, liveHandle.Wait().Reason)
}

// TestPluginInteractiveDynamicRegistration verifies Stage 1 dynamic interactive
// command registration, duplicate refusal, one-shot validation, and cleanup.
//
// VALIDATES: server-scoped RegisterDynamicPluginInteractive and
// UnregisterDynamicPluginInteractive lifecycle.
// PREVENTS: stale dynamic registrations outliving their plugin or registering
// without a one-shot form.
func TestPluginInteractiveDynamicRegistration(t *testing.T) {
	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	srv.ctx, srv.cancel = context.WithCancel(t.Context())
	t.Cleanup(srv.cancel)
	t.Cleanup(srv.Stop)

	sessions := srv.Sessions()
	const prefix = "request dyn-echo run"

	require.Error(t, sessions.RegisterDynamicPluginInteractive("", prefix, InteractiveOneShotBounded))
	require.Error(t, sessions.RegisterDynamicPluginInteractive("echo", "", InteractiveOneShotBounded))
	require.Error(t, sessions.RegisterDynamicPluginInteractive("echo", prefix, ""))
	require.Error(t, sessions.RegisterDynamicPluginInteractive("echo", prefix, "streaming"))

	require.NoError(t, sessions.RegisterDynamicPluginInteractive("echo", prefix, InteractiveOneShotBounded))
	require.Error(t, sessions.RegisterDynamicPluginInteractive("other", prefix, InteractiveOneShotBounded))

	reg, matched := sessions.lookupInteractive("", prefix+" input hi")
	assert.Equal(t, prefix, matched)
	assert.Equal(t, InteractiveOneShotBounded, reg.oneShot)
	assert.NotNil(t, reg.handler)

	sessions.UnregisterDynamicPluginInteractive("echo")
	_, matched = sessions.lookupInteractive("", prefix+" input hi")
	assert.Empty(t, matched)
}
