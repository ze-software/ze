// Design: docs/architecture/api/process-protocol.md -- state calls during initialization
// Related: startup_wire.go -- joinStartupInitialization

package server

import (
	"context"
	"encoding/json"
	"net"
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
	entered chan struct{}
	release chan struct{}
}

func (gate startupReadGate) ReadKey(string) ([]byte, error) {
	close(gate.entered)
	<-gate.release
	return []byte("held"), nil
}

// VALIDATES: an initializer can stop waiting for a slow state read and answer
// runtime-ready. The read still gets its answer, before another request enters.
// PREVENTS: the wire reader timing out a successful initialization because
// its own synchronous state read is blocked.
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
			<-initialized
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
		require.Empty(t, received, "a later request overtook the state reply")
		close(gate.release)
		require.NoError(t, <-readDone)
		require.Equal(t, rpc.StateOK, answer.Status)
		require.Equal(t, []byte("held"), answer.Data)
		request := <-received
		require.NotNil(t, request)
		require.Equal(t, rpc.MethodStateList, request.Method)
		require.NoError(t, conn.SendOK(ctx, request.ID))
		require.NoError(t, <-next)
		host.wg.Wait()
	})
}
