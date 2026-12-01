package hub

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
)

const (
	testRestoreIncumbent     = "test-restore-incumbent"
	testRestoreIncumbentRoot = "test-restore-operation"
	testRestoreStateOnly     = "test-restore-state-only"
)

var (
	testRestoreIncumbentRegistration = transaction.RegisterFilterRestoreParticipant(testRestoreIncumbent, transaction.FilterRestoreParticipant{
		Root: testRestoreIncumbentRoot, EnrollOnRootChange: true, HoldBGPImports: true,
	})
	testRestoreStateRegistration = transaction.RegisterFilterRestoreConfigRoot(testRestoreStateOnly, testRestoreIncumbentRoot)
)

// A restore owner can join after its section was removed from the candidate,
// while a transport alias still identifies the actual import endpoint.
func TestLiveFilterRestoreUsesRegisteredIncumbentAndAdmission(t *testing.T) {
	require.NoError(t, testRestoreIncumbentRegistration)
	require.NoError(t, testRestoreStateRegistration)
	previous := map[string]any{testRestoreIncumbentRoot: map[string]any{"value": "previous"}}
	candidate := map[string]any{}
	running := map[string]bool{testRestoreIncumbent: true, testRestoreStateOnly: true}
	owners := addChangedRestoreIncumbents(nil, running, previous, candidate)
	require.Equal(t, []string{testRestoreIncumbent}, owners)
	require.Empty(t, addChangedRestoreIncumbents(nil, running, previous, previous))
	owners = append(owners, testRestoreStateOnly)
	roots, held, err := bindLiveRestoreOwners(&pluginserver.Server{}, owners, []zePlugin.PluginConfig{
		{Name: "incumbent-alias", CompiledPlugin: testRestoreIncumbent},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"incumbent-alias": testRestoreIncumbentRoot, testRestoreStateOnly: testRestoreIncumbentRoot,
	}, roots)
	require.Equal(t, []string{"incumbent-alias"}, held)
}

type timedRestorePublisher struct {
	*storage.LiveFilterRestore
	entered   chan struct{}
	release   chan struct{}
	released  atomic.Bool
	readEarly atomic.Bool
}

func (p *timedRestorePublisher) Publish() (storage.RestoreDurableState, error) {
	close(p.entered)
	<-p.release
	p.released.Store(true)
	return storage.RestoreDurablePrevious, nil
}

func (p *timedRestorePublisher) Resolve() (storage.RestoreDurableState, error) {
	if !p.released.Load() {
		p.readEarly.Store(true)
	}
	return storage.RestoreDurablePrevious, nil
}

// A request deadline may expire while the original writer still holds the
// candidate. Only after it stops may the old backing stamp authorize undo.
func TestFilterRestoreRecoveryWaitsForTimedOutPublisher(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	p := &timedRestorePublisher{entered: make(chan struct{}), release: make(chan struct{})}
	restore := &liveFilterRestore{stage: p}
	go func() {
		<-p.entered
		cancel()
	}()
	require.ErrorIs(t, restore.publish(ctx), context.Canceled)
	decision := make(chan string, 1)
	require.ErrorIs(t, restore.recoverSelection(t.Context(), context.Canceled,
		func() error { decision <- "accepted"; return nil },
		func() error { decision <- "rejected"; return nil },
	), storage.ErrRestoreRecoveryRequired)
	select {
	case <-decision:
		t.Fatal("recovery decided while the original publisher was still running")
	case <-time.After(10 * time.Millisecond):
	}
	close(p.release)
	select {
	case result := <-decision:
		require.Equal(t, "rejected", result)
	case <-time.After(time.Second):
		t.Fatal("recovery did not read back the previous selection")
	}
	require.False(t, p.readEarly.Load())
	restore.workers.Wait()
}
