package hub

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/firewall"
	zepki "github.com/ze-software/ze/internal/component/pki"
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

type recordingRestoreStorage struct {
	*storage.LiveFilterRestore
	settleCalls atomic.Int32
	onSettle    func() error
}

func (s *recordingRestoreStorage) Settle() error {
	s.settleCalls.Add(1)
	if s.onSettle != nil {
		return s.onSettle()
	}
	return nil
}

type testHubFirewallBackend struct {
	closeErr error
	plan     *testHubFirewallPlan
}

func (b *testHubFirewallBackend) Apply([]firewall.Table) error { return nil }

func (b *testHubFirewallBackend) ListTables() ([]firewall.Table, error) { return nil, nil }

func (b *testHubFirewallBackend) GetCounters(string) ([]firewall.ChainCounters, error) {
	return nil, nil
}

func (b *testHubFirewallBackend) Close() error { return b.closeErr }

func (b *testHubFirewallBackend) PrepareTableRestore(context.Context, []firewall.Table, []firewall.Table, string) (firewall.TableRestoreBackendPlan, error) {
	return b.plan, nil
}

type testHubFirewallPlan struct {
	outcome firewall.TableRestoreOutcome
	err     error
}

func (p *testHubFirewallPlan) Select(_ context.Context, candidate bool) (firewall.TableRestoreOutcome, error) {
	if p.err != nil {
		return p.outcome, p.err
	}
	if candidate {
		return firewall.TableRestoreCandidate, nil
	}
	return firewall.TableRestorePrevious, nil
}

// VALIDATES: Post-commit reload unwind failures (including listener rollback)
// carry *transaction.IncompleteRollbackError so liveFilterRestore.abort retains
// fail-closed instead of settling and reopening BGP admission on split-brain state.
// PREVENTS: Opening BGP admission and deleting KeyConfigRestoreIntent after a
// failed post-commit rollback.
func TestLiveFilterRestoreAbortRetainsFailClosedOnIncompleteRollback(t *testing.T) {
	stage := &recordingRestoreStorage{}
	restore := &liveFilterRestore{stage: stage}

	wrapped := wrapIncompleteRollback(errors.New("restore committed configuration: undo failed"))
	var incomplete *transaction.IncompleteRollbackError
	require.ErrorAs(t, wrapped, &incomplete)
	require.Same(t, incomplete, wrapIncompleteRollback(wrapped))

	abortErr := restore.abort(t.Context(), wrapped)
	require.ErrorIs(t, abortErr, storage.ErrRestoreRecoveryRequired)
	require.True(t, restore.retained.Load(), "incomplete rollback must retain fail-closed recovery")
	require.False(t, restore.settled, "incomplete rollback must not settle")
	require.Zero(t, stage.settleCalls.Load(), "KeyConfigRestoreIntent must be kept when rollback was incomplete")

	// Also prove runReloadContext attaches a post-migration restoreListeners
	// failure as *transaction.IncompleteRollbackError (not only logged).
	resetAAABundleForTest(t)
	clearAPIEnv(t)
	t.Cleanup(func() { _ = zepki.Load(nil) })
	require.NoError(t, zepki.Load(nil))

	treeValue := apiTokenTree("candidate-token")
	apiServer := treeValue.GetContainer("environment").GetContainer("api-server")
	require.NotNil(t, apiServer)
	restServer := zeconfig.NewTree()
	restServer.Set("ip", "127.0.0.1")
	restServer.Set("port", "8082")
	apiServer.GetContainer("rest").AddListEntry("server", "main", restServer)
	grpcServer := zeconfig.NewTree()
	grpcServer.Set("ip", "127.0.0.1")
	grpcServer.Set("port", "50052")
	apiServer.GetContainer("grpc").AddListEntry("server", "main", grpcServer)
	tree := treeValue.ToMap()
	srv, cp := reloadDriver(t, tree)

	rest := &retryRollbackFailReconfigurable{addrs: []string{"127.0.0.1:8081"}}
	grpc := &recordingAuthServer{addrs: []string{"127.0.0.1:50051"}, fail: assert.AnError, authenticated: true}
	lm := newListenerMigrator()
	lm.setREST(rest)
	lm.setGRPC(grpc)
	lm.markAuthenticated(svcREST)
	lm.markAuthenticated(svcGRPC)
	lm.setAuthReloader(svcREST, staticAuth(true, "candidate-token"))
	lm.setAuthReloader(svcGRPC, staticAuth(true, "candidate-token"))
	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return tree, treeValue, nil, nil
	}

	reloadErr := runReload(srv, cp, load, lm)
	require.Error(t, reloadErr)
	var reloadIncomplete *transaction.IncompleteRollbackError
	require.ErrorAs(t, reloadErr, &reloadIncomplete,
		"listener rollback failure in runReloadContext must wrap *transaction.IncompleteRollbackError")
}

// VALIDATES: liveFilterRestore.settle releases the firewall writer before
// retiring KeyConfigRestoreIntent so a firewall settlement error never leaves
// the daemon retained fail-closed with a deleted intent.
// PREVENTS: Wedging fail-closed with no doctor finding when releaseFirewall fails.
func TestLiveFilterRestoreSettleReleasesFirewallBeforeRetiringIntent(t *testing.T) {
	t.Run("unknown firewall outcome keeps intent intact", func(t *testing.T) {
		const backendName = "test-hub-restore-unknown"
		plan := &testHubFirewallPlan{outcome: firewall.TableRestoreUnknown, err: errors.New("netlink timeout")}
		require.NoError(t, firewall.RegisterBackend(backendName, func() (firewall.Backend, error) {
			return &testHubFirewallBackend{plan: plan}, nil
		}))
		t.Cleanup(func() {
			_ = firewall.CloseBackend()
			_ = firewall.UnregisterBackendForTest(backendName)
		})

		tables, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"target"}, backendName)
		require.NoError(t, err)
		t.Cleanup(func() {
			plan.err = nil
			plan.outcome = firewall.TableRestorePrevious
			_, _ = tables.Select(context.Background(), false)
			_ = tables.Settle()
		})
		require.NoError(t, tables.Prepare(t.Context(), map[string][]firewall.Table{"target": nil}, ""))
		outcome, selectErr := tables.Select(t.Context(), true)
		require.Error(t, selectErr)
		require.Equal(t, firewall.TableRestoreUnknown, outcome)

		stage := &recordingRestoreStorage{}
		restore := &liveFilterRestore{stage: stage, tables: tables}
		err = restore.settle()
		require.ErrorIs(t, err, storage.ErrRestoreRecoveryRequired)
		require.True(t, restore.retained.Load())
		require.False(t, restore.settled)
		require.Zero(t, stage.settleCalls.Load(), "KeyConfigRestoreIntent must not be retired when firewall outcome is unknown")
	})

	t.Run("private backend close error keeps intent intact", func(t *testing.T) {
		const backendName = "test-hub-restore-close-err"
		closeErr := errors.New("close private backend failed")
		plan := &testHubFirewallPlan{outcome: firewall.TableRestorePrevious}
		require.NoError(t, firewall.RegisterBackend(backendName, func() (firewall.Backend, error) {
			return &testHubFirewallBackend{closeErr: closeErr, plan: plan}, nil
		}))
		t.Cleanup(func() {
			_ = firewall.CloseBackend()
			_ = firewall.UnregisterBackendForTest(backendName)
		})
		require.NoError(t, firewall.CloseBackend())

		tables, err := firewall.StageTableRestoreForBackend(t.Context(), []string{"target"}, backendName)
		require.NoError(t, err)
		stage := &recordingRestoreStorage{}
		restore := &liveFilterRestore{stage: stage, tables: tables}

		err = restore.settle()
		require.ErrorIs(t, err, storage.ErrRestoreRecoveryRequired)
		require.ErrorIs(t, err, closeErr)
		require.True(t, restore.retained.Load())
		require.False(t, restore.settled)
		require.Zero(t, stage.settleCalls.Load(), "KeyConfigRestoreIntent must not be retired before releaseFirewall succeeds")
	})
}

// VALIDATES: Background settlement acquires the daemon's signalReloads mutex
// across firewall release, intent retirement, and admission release.
// PREVENTS: A concurrent request data restore staging in the window after intent
// deletion and colliding with restoreWriters or s.filterRestore.
func TestLiveFilterRestoreBackgroundSettleSerializesWithSignalReloads(t *testing.T) {
	var reloads sync.Mutex
	reloads.Lock()

	settled := make(chan struct{})
	stage := &recordingRestoreStorage{
		onSettle: func() error {
			close(settled)
			return nil
		},
	}
	restore := &liveFilterRestore{stage: stage, reloads: &reloads}
	done := make(chan error, 1)
	go func() {
		done <- restore.settleBackground()
	}()

	select {
	case <-settled:
		t.Fatal("background settle retired intent while signalReloads was held")
	case <-time.After(15 * time.Millisecond):
	}

	reloads.Unlock()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("background settle did not complete after signalReloads released")
	}
	require.True(t, restore.settled)
	require.Equal(t, int32(1), stage.settleCalls.Load())
}
