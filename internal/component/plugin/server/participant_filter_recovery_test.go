// Design: docs/architecture/api/process-protocol.md -- recovery Configure and participant filters
// Related: startup_removal.go -- restoreRemovedPlugin after a refused Bye

package server

import (
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// A refused Bye leaves its SDK loop alive. Hold the recovery Configure beyond
// its caller's deadline, change the running state while it is pending, and
// prove that the same connection settles the original call and the new scope.
func TestParticipantFilterRecoveryConfigureAcceptsLateBridgeReceipt(t *testing.T) {
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })

	const name = "filter-recovery-owner"
	sends := []rpc.MessageSendDecl{{Message: "cli:send bgp"}}
	s, spawner := newLifecycleStartupServer(t)
	var starts, configures atomic.Int32
	client := make(chan *sdk.Plugin, 1)
	type boundConfig struct {
		tree map[string]any
		err  error
	}
	bound := make(chan boundConfig, 1)
	recovering := make(chan *rpc.BusParticipantFilter, 1)
	release := make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: name, Description: "participant filter recovery test", Sends: sends,
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			starts.Add(1)
			api := sdk.NewWithConn(name, conn)
			client <- api
			defer func() { _ = api.Close() }()
			api.OnConfigure(func([]sdk.ConfigSection) error {
				if configures.Add(1) == 2 {
					recovering <- api.ParticipantFilter()
					<-release
					tree, err := s.ConfigurationFor(conn)
					bound <- boundConfig{tree, err}
				}
				return nil
			})
			api.OnBye(func(string) error { return errors.New("removal refused with this bridge still live") })
			if err := api.Run(context.Background(), &sdk.Registration{Sends: sends, FailurePolicy: rpc.FailureFatal}); err != nil {
				return 1
			}
			return 0
		},
	}))
	t.Cleanup(s.stopParticipantFilterPushWorker)
	t.Cleanup(unblock)
	committed := map[string]any{"other-service": map[string]any{"value": "before"}}
	changed := map[string]any{"other-service": map[string]any{"value": "after"}}
	reactor := &removalRecoveryReactor{tree: committed}
	s.reactor = reactor
	var shutdown atomic.Bool
	s.SetShutdownFunc(func() { shutdown.Store(true) })
	s.config.Plugins = []plugin.PluginConfig{{Name: name, Internal: true, Encoder: plugin.EncodingJSON, StageTimeout: time.Second}}
	publishFilterPeer(t, s, name, "192.0.2.1", false)
	require.NoError(t, s.runPluginPhase(s.config.Plugins))
	api := <-client
	old := spawner.pm.Get(keytest.Default(name))
	require.NotNil(t, old)
	connection := old.Conn()
	require.True(t, connection.HasBridge())
	require.ErrorContains(t, s.notifyPluginRemoval(old, true), "removal refused with this bridge still live")
	select {
	case scope := <-recovering:
		requireConfiguredSendScope(t, scope, false)
	case <-time.After(failureWait):
		t.Fatal("the refused removal never entered recovery Configure")
	}

	// Recovery owns txLock when it enters Configure. Another transaction
	// must acquire it despite the held SDK callback. Write its running tree
	// through the reactor so a fallback to the current tree is observable.
	lockCtx, stopWait := context.WithTimeout(t.Context(), failureWait)
	defer stopWait()
	require.NoError(t, s.txLock.acquire(lockCtx), "the recovery caller never released transaction exclusion")
	func() {
		defer s.txLock.release()
		require.Same(t, old, spawner.pm.Get(keytest.Default(name)))
		require.Same(t, connection, old.Conn())
		reactor.SetConfigTree(changed)
		publishFilterPeer(t, s, name, "192.0.2.1", true)
	}()
	require.Equal(t, changed, reactor.GetConfigTree())
	unblock()
	select {
	case selected := <-bound:
		require.NoError(t, selected.err, "the in-flight Configure lost its private authority")
		require.Equal(t, committed, selected.tree)
	case <-time.After(failureWait):
		t.Fatal("the original recovery callback did not finish")
	}
	waitFatalRemovalState(t, func() bool {
		filter := api.ParticipantFilter()
		return filter != nil && filter.SendToNone
	}, "the original connection never installed the revoke after the late Configure response")
	requireConfiguredSendScope(t, api.ParticipantFilter(), true)

	// A retry under normal transaction exclusion consumes the retained
	// result. Issuing another physical Configure would replay user code.
	retryCtx, stopRetry := context.WithTimeout(t.Context(), failureWait)
	defer stopRetry()
	require.NoError(t, s.txLock.acquire(retryCtx))
	func() {
		defer s.txLock.release()
		require.NoError(t, s.retryRemovalRecovery(retryCtx))
	}()
	require.False(t, s.pluginRemovalPending(old))
	require.EqualValues(t, 2, configures.Load(), "expected boot and one recovery Configure")
	publishFilterPeer(t, s, name, "192.0.2.1", false)
	waitFatalRemovalState(t, func() bool {
		filter := api.ParticipantFilter()
		return filter != nil && !filter.SendToNone
	}, "the original connection never received the later concrete grant")
	requireConfiguredSendScope(t, api.ParticipantFilter(), false)
	require.Same(t, old, spawner.pm.Get(keytest.Default(name)))
	require.Same(t, connection, old.Conn())
	require.EqualValues(t, 1, starts.Load())
	require.False(t, shutdown.Load(), "a slow reply on a live bridge is not a fatal plugin crash")
}
