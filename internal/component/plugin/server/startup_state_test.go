// Design: docs/architecture/api/process-protocol.md -- state calls during initialization
// Related: startup_wire.go -- joinStartupInitialization

package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/ipc"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/statestore"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/zefs"
)

type startupReadGate struct {
	statestore.Storage
	entered     chan struct{}
	release     chan struct{}
	enteredOnce *sync.Once
}

func (gate startupReadGate) enter() {
	if gate.enteredOnce != nil {
		gate.enteredOnce.Do(func() { close(gate.entered) })
		return
	}
	close(gate.entered)
}

func (gate startupReadGate) ReadKey(string) ([]byte, error) {
	gate.enter()
	<-gate.release
	return []byte("held"), nil
}

func (gate startupReadGate) WriteKey(string, []byte) error {
	gate.enter()
	<-gate.release
	return nil
}

func (gate startupReadGate) RemoveKey(string) error {
	gate.enter()
	<-gate.release
	return nil
}

func (gate startupReadGate) ListKeys(string) ([]string, error) {
	gate.enter()
	<-gate.release
	return []string{zefs.KeyOSPFAuthBootCount.Key()}, nil
}

type noopWriteGuard struct {
	statestore.WriteGuard
}

func (noopWriteGuard) ReadFile(string) ([]byte, error)             { return nil, fs.ErrNotExist }
func (noopWriteGuard) WriteFile(string, []byte, fs.FileMode) error { return nil }
func (noopWriteGuard) Release() error                              { return nil }

func (gate startupReadGate) AcquireLock(string) (statestore.WriteGuard, error) {
	gate.enter()
	<-gate.release
	return noopWriteGuard{}, nil
}

// VALIDATES: an initializer can stop waiting for a slow state read and answer
// runtime-ready, later runtime requests are admitted without waiting on the
// blocked read, and the original read still delivers its answer cleanly.
// PREVENTS: the wire reader timing out a successful initialization or
// head-of-line blocking runtime requests behind a blocked startup state read.
func TestStartupReceiptDuringStateRead(t *testing.T) {
	const owner = "state-rpc-test"
	statestore.RegisterPluginKeys(owner, zefs.KeyOSPFAuthBootCount, zefs.KeyOSPFGRFact)
	prior := statestore.Store()
	defer statestore.SetStore(prior)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		gate := startupReadGate{entered: make(chan struct{}), release: make(chan struct{})}
		statestore.SetStore(gate)
		client, engine := net.Pipe()
		conn := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine)))
		peer := rpc.NewMuxConn(rpc.NewConn(client, client))
		defer func() { _ = conn.Close() }()
		defer func() { _ = peer.Close() }()
		host := &Server{ctx: ctx}
		proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true, StageTimeout: time.Second})
		proc.SetConn(conn)
		sink := &engineStartupSink{s: host, proc: proc, coord: plugin.NewStartupCoordinator(1)}
		initialized := make(chan error, 1)
		go func() { initialized <- joinStartupInitialization(ctx, sink, conn, 0) }()
		ready := <-peer.Requests()
		require.Equal(t, rpc.MethodRuntimeReady, ready.Method)
		readDone := make(chan error, 1)
		var answer rpc.StateOutput
		go func() {
			data, err := peer.CallRPC(ctx, rpc.MethodStateGet, rpc.StateInput{Key: zefs.KeyOSPFAuthBootCount.Key()})
			if err == nil {
				err = json.Unmarshal(data, &answer)
			}
			readDone <- err
		}()
		<-gate.entered
		require.NoError(t, peer.SendOK(ctx, ready.ID))
		synctest.Wait()
		select {
		case err := <-initialized:
			require.NoError(t, err)
		default:
			close(gate.release)
			require.NoError(t, <-initialized)
			t.Fatal("startup waited for storage after the plugin answered runtime-ready")
		}
		next := make(chan error, 1)
		go func() {
			_, err := peer.CallRPC(ctx, rpc.MethodStateList, nil)
			next <- err
		}()
		received := make(chan *rpc.Request, 1)
		go func() {
			req, err := conn.ReadRequest(ctx)
			if err != nil {
				t.Error(err)
			}
			received <- req
		}()
		synctest.Wait()
		select {
		case request := <-received:
			require.NotNil(t, request)
			require.Equal(t, rpc.MethodStateList, request.Method)
			require.NoError(t, conn.SendOK(ctx, request.ID))
			require.NoError(t, <-next)
		default:
			close(gate.release)
			t.Fatal("runtime ReadRequest blocked behind an in-flight startup state read")
		}
		close(gate.release)
		require.NoError(t, <-readDone)
		require.Equal(t, rpc.StateOK, answer.Status)
		require.Equal(t, []byte("held"), answer.Data)
		conn.WaitStartupWorkers()
		host.wg.Wait()
	})
}

// VALIDATES: a second nested RPC during OnStarted is read and served
// immediately while a first startup state-get is still blocked in storage.
// PREVENTS: connection-wide head-of-line blocking in SendRuntimeReadyServing
// breaking parity with DirectBridge during initialization.
func TestStartupNestedRPCDuringBlockedStateRead(t *testing.T) {
	const owner = "state-rpc-nested-test"
	statestore.RegisterPluginKeys(owner, zefs.KeyOSPFAuthBootCount)
	prior := statestore.Store()
	defer statestore.SetStore(prior)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		gate := startupReadGate{entered: make(chan struct{}), release: make(chan struct{})}
		statestore.SetStore(gate)
		client, engine := net.Pipe()
		conn := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine)))
		peer := rpc.NewMuxConn(rpc.NewConn(client, client))
		defer func() { _ = conn.Close() }()
		defer func() { _ = peer.Close() }()
		host := &Server{ctx: ctx}
		proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true, StageTimeout: time.Second})
		proc.SetConn(conn)
		sink := &engineStartupSink{s: host, proc: proc, coord: plugin.NewStartupCoordinator(1)}
		initialized := make(chan error, 1)
		go func() { initialized <- joinStartupInitialization(ctx, sink, conn, 0) }()
		ready := <-peer.Requests()
		require.Equal(t, rpc.MethodRuntimeReady, ready.Method)

		readDone := make(chan error, 1)
		go func() {
			_, err := peer.CallRPC(ctx, rpc.MethodStateGet, rpc.StateInput{Key: zefs.KeyOSPFAuthBootCount.Key()})
			readDone <- err
		}()
		<-gate.entered

		// A second nested RPC during OnStarted MUST be served immediately
		// while the first state-get is still blocked in storage.
		secondDone := make(chan error, 1)
		go func() {
			_, err := peer.CallRPC(ctx, "ze-plugin-engine:unknown-nested-probe", nil)
			secondDone <- err
		}()
		synctest.Wait()
		select {
		case err := <-secondDone:
			require.Error(t, err)
			require.Contains(t, err.Error(), "unknown method")
		default:
			close(gate.release)
			t.Fatal("second nested RPC during OnStarted blocked behind in-flight state-get")
		}

		require.NoError(t, peer.SendOK(ctx, ready.ID))
		require.NoError(t, <-initialized)
		close(gate.release)
		require.NoError(t, <-readDone)
		conn.WaitStartupWorkers()
	})
}

// VALIDATES: more than 16 runtime RPCs succeed immediately through
// serveRuntimeRequests while a startup state-get is still blocked in storage.
// PREVENTS: MuxConn.requestCh (16 slots) overflowing and silently dropping
// runtime RPCs when storage is slow at startup.
func TestStartupBlockedStateReadDoesNotBlockManyRuntimeRPCs(t *testing.T) {
	const owner = "state-rpc-burst-test"
	statestore.RegisterPluginKeys(owner, zefs.KeyOSPFAuthBootCount)
	prior := statestore.Store()
	defer statestore.SetStore(prior)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		gate := startupReadGate{entered: make(chan struct{}), release: make(chan struct{})}
		statestore.SetStore(gate)
		client, engine := net.Pipe()
		conn := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine)))
		peer := rpc.NewMuxConn(rpc.NewConn(client, client))
		defer func() { _ = conn.Close() }()
		defer func() { _ = peer.Close() }()
		host := &Server{ctx: ctx}
		proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true, StageTimeout: time.Second})
		proc.SetConn(conn)
		sink := &engineStartupSink{s: host, proc: proc, coord: plugin.NewStartupCoordinator(1)}
		initialized := make(chan error, 1)
		go func() { initialized <- joinStartupInitialization(ctx, sink, conn, 0) }()
		ready := <-peer.Requests()
		require.Equal(t, rpc.MethodRuntimeReady, ready.Method)

		readDone := make(chan error, 1)
		go func() {
			_, err := peer.CallRPC(ctx, rpc.MethodStateGet, rpc.StateInput{Key: zefs.KeyOSPFAuthBootCount.Key()})
			readDone <- err
		}()
		<-gate.entered
		require.NoError(t, peer.SendOK(ctx, ready.ID))
		require.NoError(t, <-initialized)

		runtimeDone := make(chan struct{})
		go func() {
			host.serveRuntimeRequests(proc, conn)
			close(runtimeDone)
		}()

		const burst = 24
		for range burst {
			_, err := peer.CallRPC(ctx, "ze-plugin-engine:unknown-runtime-probe", nil)
			require.Error(t, err)
			require.Contains(t, err.Error(), "unknown method")
		}

		close(gate.release)
		require.NoError(t, <-readDone)
		_ = peer.Close()
		_ = conn.Close()
		<-runtimeDone
	})
}

// VALIDATES: state-list, state-remove, and state-increment are all offloaded
// during Stage 5 initialization, and state-put admits its state write
// synchronously on the startup reader before enqueueing onto the worker.
// PREVENTS: state-list/remove/increment blocking runtime-ready or state-put
// racing stateWrites.freeze out of receive order.
func TestStartupAllStateOpsOffloadedAndWriteAdmittedInReceiveOrder(t *testing.T) {
	const owner = "state-rpc-all-ops-test"
	statestore.RegisterPluginKeys(owner, zefs.KeyOSPFAuthBootCount, zefs.KeyOSPFGRFact)
	prior := statestore.Store()
	defer statestore.SetStore(prior)

	for _, tc := range []struct {
		name   string
		method string
		input  rpc.StateInput
	}{
		{"list", rpc.MethodStateList, rpc.StateInput{Key: "meta/"}},
		{"remove", rpc.MethodStateRemove, rpc.StateInput{Key: zefs.KeyOSPFGRFact.Key("inst")}},
		{"increment", rpc.MethodStateIncrement, rpc.StateInput{Key: zefs.KeyOSPFAuthBootCount.Key()}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var once sync.Once
				gate := startupReadGate{entered: make(chan struct{}), release: make(chan struct{}), enteredOnce: &once}
				statestore.SetStore(gate)
				client, engine := net.Pipe()
				conn := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine)))
				peer := rpc.NewMuxConn(rpc.NewConn(client, client))
				defer func() { _ = conn.Close() }()
				defer func() { _ = peer.Close() }()
				host := &Server{ctx: ctx}
				proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true, StageTimeout: time.Second})
				proc.SetConn(conn)
				sink := &engineStartupSink{s: host, proc: proc, coord: plugin.NewStartupCoordinator(1)}
				initialized := make(chan error, 1)
				go func() { initialized <- joinStartupInitialization(ctx, sink, conn, 0) }()
				ready := <-peer.Requests()
				require.Equal(t, rpc.MethodRuntimeReady, ready.Method)

				opDone := make(chan error, 1)
				go func() {
					_, err := peer.CallRPC(ctx, tc.method, tc.input)
					opDone <- err
				}()
				<-gate.entered
				require.NoError(t, peer.SendOK(ctx, ready.ID))
				synctest.Wait()
				select {
				case err := <-initialized:
					require.NoError(t, err)
				default:
					close(gate.release)
					t.Fatalf("startup waited for %s after runtime-ready", tc.method)
				}
				close(gate.release)
				require.NoError(t, <-opDone)
				conn.WaitStartupWorkers()
			})
		})
	}

	t.Run("put_admitted_in_receive_order", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var once sync.Once
			gate := startupReadGate{entered: make(chan struct{}), release: make(chan struct{}), enteredOnce: &once}
			statestore.SetStore(gate)
			client, engine := net.Pipe()
			conn := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine)))
			peer := rpc.NewMuxConn(rpc.NewConn(client, client))
			defer func() { _ = conn.Close() }()
			defer func() { _ = peer.Close() }()
			host := &Server{ctx: ctx}
			proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true, StageTimeout: time.Second})
			proc.SetConn(conn)
			sink := &engineStartupSink{s: host, proc: proc, coord: plugin.NewStartupCoordinator(1)}
			initialized := make(chan error, 1)
			go func() { initialized <- joinStartupInitialization(ctx, sink, conn, 0) }()
			ready := <-peer.Requests()
			require.Equal(t, rpc.MethodRuntimeReady, ready.Method)

			// First state-get blocks the single startup worker in storage.
			getDone := make(chan error, 1)
			go func() {
				_, err := peer.CallRPC(ctx, rpc.MethodStateGet, rpc.StateInput{Key: zefs.KeyOSPFAuthBootCount.Key()})
				getDone <- err
			}()
			<-gate.entered

			// Second state-put is admitted synchronously on the reader BEFORE
			// being queued behind the blocked state-get.
			putDone := make(chan error, 1)
			go func() {
				_, err := peer.CallRPC(ctx, rpc.MethodStatePut, rpc.StateInput{Key: zefs.KeyOSPFGRFact.Key("inst"), Data: []byte("v")})
				putDone <- err
			}()
			synctest.Wait()
			require.NoError(t, peer.SendOK(ctx, ready.ID))
			require.NoError(t, <-initialized)

			// stateWrites.freeze MUST wait for the queued state-put even though
			// the worker has not yet dequeued it behind state-get.
			frozen := make(chan func(), 1)
			go func() {
				release, err := host.stateWrites.freeze(ctx, []string{owner})
				require.NoError(t, err)
				frozen <- release
			}()
			synctest.Wait()
			select {
			case release := <-frozen:
				release()
				close(gate.release)
				t.Fatal("stateWrites.freeze returned while queued startup state-put was still admitted")
			default:
			}

			close(gate.release)
			require.NoError(t, <-getDone)
			require.NoError(t, <-putDone)
			releaseFreeze := <-frozen
			releaseFreeze()
			conn.WaitStartupWorkers()
		})
	})
}

// VALIDATES: a runtime request carrying the same correlation ID as an
// in-flight startup state RPC is rejected as a request-ID collision.
// PREVENTS: non-blocking runtime dispatch from answering under a correlation
// ID that a startup state worker still owns.
func TestStartupInFlightStateIDCollisionAbortsRuntime(t *testing.T) {
	const owner = "state-rpc-collision-test"
	statestore.RegisterPluginKeys(owner, zefs.KeyOSPFAuthBootCount)
	prior := statestore.Store()
	defer statestore.SetStore(prior)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		gate := startupReadGate{entered: make(chan struct{}), release: make(chan struct{})}
		statestore.SetStore(gate)
		client, engine := net.Pipe()
		conn := ipc.NewMuxPluginConn(rpc.NewMuxConn(rpc.NewConn(engine, engine)))
		clientConn := rpc.NewConn(client, client)
		defer func() { _ = conn.Close() }()
		defer func() { _ = client.Close() }()
		host := &Server{ctx: ctx}
		proc := process.NewProcess(plugin.PluginConfig{Name: owner, CompiledPlugin: owner, Internal: true, StageTimeout: time.Second})
		proc.SetConn(conn)
		sink := &engineStartupSink{s: host, proc: proc, coord: plugin.NewStartupCoordinator(1)}
		initialized := make(chan error, 1)
		go func() { initialized <- joinStartupInitialization(ctx, sink, conn, 0) }()

		ready, err := clientConn.ReadRequest(ctx)
		require.NoError(t, err)
		require.Equal(t, rpc.MethodRuntimeReady, ready.Method)

		const occupiedID = uint64(42)
		params, err := json.Marshal(rpc.StateInput{Key: zefs.KeyOSPFAuthBootCount.Key()})
		require.NoError(t, err)
		frame := append(rpc.AppendRequest(nil, occupiedID, rpc.MethodStateGet, params), '\n')
		_, err = client.Write(frame)
		require.NoError(t, err)
		<-gate.entered
		require.NoError(t, clientConn.SendOK(ctx, ready.ID))
		require.NoError(t, <-initialized)
		require.True(t, conn.HasStartupRequest(occupiedID))

		runtimeDone := make(chan struct{})
		go func() {
			host.serveRuntimeRequests(proc, conn)
			close(runtimeDone)
		}()

		// Send a colliding runtime request reusing occupiedID while state-get is
		// still blocked in storage. serveRuntimeRequests MUST abort the stream
		// without sending a reply under occupiedID.
		dup := append(rpc.AppendRequest(nil, occupiedID, "ze-plugin-engine:unknown-collision-probe", nil), '\n')
		_, err = client.Write(dup)
		require.NoError(t, err)

		// The read on client MUST fail with connection close rather than a reply.
		readErr := make(chan error, 1)
		go func() {
			_, rerr := clientConn.ReadRequest(ctx)
			readErr <- rerr
		}()
		synctest.Wait()
		require.Error(t, <-readErr)

		// Unblock storage so serveRuntimeRequests' deferred WaitStartupWorkers joins cleanly.
		close(gate.release)
		<-runtimeDone
		require.False(t, conn.HasStartupRequest(occupiedID))
	})
}
