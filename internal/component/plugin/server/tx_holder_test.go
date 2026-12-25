// Design: docs/architecture/api/process-protocol.md -- a refusal names what holds the transaction lock
// Related: tx_holder.go -- restartBusyRefusal, txBusyError

package server

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestBusyRefusalNamesTheLockHolder takes the transaction lock for each kind of
// work and reads the refusals a restart and a reload get.
//
// VALIDATES: each refusal names the work that holds the lock and ends with the
// restart command alone; a reload refused by plugin work is still
// ErrReloadInProgress, so a SIGHUP queues behind it.
// PREVENTS: a refusal that blames a reload or commit nobody started.
func TestBusyRefusalNamesTheLockHolder(t *testing.T) {
	const target, other = "edge-plugin", "other-plugin"
	for _, test := range []struct {
		name   string
		holder txHolder
		want   string
		config bool
	}{
		{"config change", txHolder{work: txWorkConfigChange}, "a config transaction is in flight", true},
		{"restart", txHolder{work: txWorkPluginRestart, plugin: other}, "the restart of plugin other-plugin is still in progress", false},
		{"exit restart", txHolder{work: txWorkExitRestart, plugin: other}, "still starting plugin other-plugin again after it exited", false},
		{"exit retirement", txHolder{work: txWorkExitRetire, plugin: other}, "still cleaning up after plugin other-plugin exited", false},
		{"removal recovery", txHolder{work: txWorkRemovalRecovery, plugin: other}, "still finishing the removal of plugin other-plugin", false},
		{"peer rebuild", txHolder{work: txWorkPeerRebuild}, "still rebuilding the peers", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := &Server{ctx: t.Context()}
			_, acquired := s.txLock.tryAcquireFor(test.holder)
			require.True(t, acquired)
			held, acquired := s.txLock.tryAcquireFor(txHolder{work: txWorkPluginRestart, plugin: target})
			require.False(t, acquired)
			require.Equal(t, test.holder, held)

			refusal := restartBusyRefusal(target, held)
			require.Contains(t, refusal.Problem(), "plugin "+target+" was not restarted: ")
			require.Contains(t, refusal.Problem(), test.want)
			require.Equal(t, process.RestartCommand(target), refusal.Fix())
			reload := s.txLock.admissionError()
			require.ErrorIs(t, reload, ErrReloadInProgress)
			if test.config {
				require.Equal(t, ErrReloadInProgress, reload)
			} else {
				require.Contains(t, refusal.Why(), "no reload or commit is running")
				require.Contains(t, reload.Error(), test.want)
				require.NotContains(t, reload.Error(), ErrReloadInProgress.Error())
			}

			// A read of the applied configuration is refused with the same name.
			unsettled, named := errors.AsType[*UnsettledConfigError](s.ConfigUnsettled())
			require.True(t, named)
			require.ErrorIs(t, unsettled, ErrReloadInProgress)
			require.Contains(t, unsettled.Activity(), test.want)

			s.txLock.release()
			require.Equal(t, txHolder{}, s.txLock.holder)
			require.NoError(t, s.ConfigUnsettled())
		})
	}
}

// TestRestartDuringRetirementNamesTheRetirement ends a plugin whose policy does
// not restart it and holds its retirement inside the transaction lock, by
// reserving the restart controller that retirement waits for.
//
// VALIDATES: an operator's restart refused by ze's own retirement names the
// exited plugin, and succeeds once the stop is recorded and the lock is free.
// PREVENTS: "a config transaction is in flight" for a transaction that does
// not exist.
func TestRestartDuringRetirementNamesTheRetirement(t *testing.T) {
	const name = "restart-during-retirement"
	snapshot := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snapshot) })
	crash := make(chan struct{})
	registerCrashingPlugin(t, name, "show restart during retirement", rpc.FailureIgnore, crash)
	s, _ := newLifecycleStartupServer(t)
	require.NoError(t, s.runPluginPhase([]plugin.PluginConfig{{Name: name, Internal: true, Encoder: plugin.EncodingJSON}}))
	s.signalStartupComplete()

	controller, err := s.restartControllers.acquire(keytest.Default(name))
	require.NoError(t, err)
	release := sync.OnceFunc(controller.release)
	defer release()
	close(crash)
	require.Eventually(t, func() bool {
		s.txLock.mu.Lock()
		defer s.txLock.mu.Unlock()
		return s.txLock.holder == txHolder{work: txWorkExitRetire, plugin: name}
	}, failureWait, time.Millisecond, "the retirement must take the transaction lock")

	refused := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args(pluginRestartLeaf, name))
	require.NotEqual(t, plugin.StatusDone, refused.Status)
	require.Contains(t, refused.Error, "cleaning up after plugin "+name+" exited")
	require.NotContains(t, refused.Error, "config transaction")

	done := s.ConfigTransactionDone()
	require.NotNil(t, done)
	release()
	select {
	case <-done:
	case <-time.After(failureWait):
		t.Fatal("the retirement never released the transaction lock")
	}
	stop, down := s.ProcessManager().StopOf(keytest.Default(name))
	require.True(t, down)
	require.Equal(t, process.StopPolicyExit, stop.Cause)
	started := restartByCommand(t, &CommandContext{Server: s}, commandtest.Args(pluginRestartLeaf, name))
	require.Equal(t, plugin.StatusDone, started.Status, started.Error)
}
