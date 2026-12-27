// Design: docs/architecture/hub-architecture.md -- SIGHUP config reload orchestration

package hub

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

type reloadTestReactor struct {
	tree    map[string]any
	setTree map[string]any
}

// The mock reaches the server as a plugin.ReactorLifecycle, and every other
// interface it claims is reached by a runtime type assertion. A method that
// drifts out of one of those still compiles, and the path under test then takes
// the silent "no reactor available" branch. These bind the claims at compile
// time instead: RelayStoredRoute and ForwardUpdatesDirect both gained a
// plugin.Sender when the send permission reached the last four rails, and this
// mock kept the old shape without a word from the compiler or from go vet.
var (
	_ plugin.ReactorLifecycle        = (*reloadTestReactor)(nil)
	_ plugin.ReactorCacheCoordinator = (*reloadTestReactor)(nil)
	_ plugin.ReactorRelayCoordinator = (*reloadTestReactor)(nil)
)

type failingReconfigurable struct {
	addrs []string
	err   error
}

func (f *failingReconfigurable) Addresses() endpointList { return defaultEndpoints(f.addrs) }
func (f *failingReconfigurable) Reconfigure(context.Context, endpointList) error {
	return f.err
}

func (r *reloadTestReactor) Peers() []plugin.PeerInfo { return nil }

func (r *reloadTestReactor) UpdateDelayStatus() plugin.UpdateDelayStatus {
	return plugin.UpdateDelayStatus{}
}

func (r *reloadTestReactor) Stats() plugin.ReactorStats {
	return plugin.ReactorStats{}
}
func (r *reloadTestReactor) Stop()                                               {}
func (r *reloadTestReactor) DisablePeer(netip.Addr, string) error                { return nil }
func (r *reloadTestReactor) EnablePeer(netip.Addr) error                         { return nil }
func (r *reloadTestReactor) TeardownPeer(netip.Addr, uint8, uint8, []byte) error { return nil }
func (r *reloadTestReactor) Reload() error                                       { return nil }
func (r *reloadTestReactor) DrainPeerSync(_ context.Context) error               { return nil }
func (r *reloadTestReactor) VerifyConfig(map[string]any) error                   { return nil }
func (r *reloadTestReactor) ApplyConfigDiff(map[string]any) error                { return nil }
func (r *reloadTestReactor) RemovePeer(netip.Addr) error                         { return nil }
func (r *reloadTestReactor) AddDynamicPeer(netip.Addr, map[string]any) error {
	return nil
}
func (r *reloadTestReactor) GetConfigTree() map[string]any { return r.tree }

// ReloadRunning answers the running config: the double keeps no runtime state across a reload.
func (r *reloadTestReactor) ReloadRunning(map[string]any) map[string]any { return r.tree }

// CreatedPeers answers none: the mock creates no peer at runtime.
func (r *reloadTestReactor) CreatedPeers() map[netip.Addr]string { return nil }

// RestoreCreatedPeers marks and rebuilds nothing: the mock creates no peer at
// runtime.
func (r *reloadTestReactor) RestoreCreatedPeers(map[string]any, map[netip.Addr]string) error {
	return nil
}
func (r *reloadTestReactor) SetConfigTree(tree map[string]any) {
	r.setTree = tree
	r.tree = tree
}
func (r *reloadTestReactor) SignalAPIReady()                    {}
func (r *reloadTestReactor) AddAPIProcessCount(int)             {}
func (r *reloadTestReactor) SignalPluginStartupComplete() error { return nil }
func (r *reloadTestReactor) SignalPeerAPIReady(context.Context, string, plugin.Sender, uint64) error {
	return nil
}
func (m *reloadTestReactor) SetPeerUpBarrier(_ string, _ int)                             {}
func (m *reloadTestReactor) SignalPeerUpBarrier(_ string)                                 {}
func (r *reloadTestReactor) PausePeer(_ context.Context, _ netip.Addr, _, _ uint64) error { return nil }
func (r *reloadTestReactor) ResumePeer(_ context.Context, _ netip.Addr, _, _ uint64) error {
	return nil
}
func (r *reloadTestReactor) RegisterCacheConsumer(string, bool) {}
func (r *reloadTestReactor) UnregisterCacheConsumer(string)     {}
func (r *reloadTestReactor) FlushForwardPool(context.Context) error {
	return nil
}
func (r *reloadTestReactor) FlushForwardPoolPeer(context.Context, string) error {
	return nil
}
func (r *reloadTestReactor) ForwardUpdatesDirect([]uint64, []netip.AddrPort, string, plugin.Sender) error {
	return nil
}

// RelayStoredRoute satisfies plugin.ReactorRelayCoordinator; this stub relays
// nothing because these tests exercise SIGHUP reload, not the forward rail.
func (r *reloadTestReactor) RelayStoredRoute(netip.Addr, []rpc.StoredRoute, plugin.Sender) error {
	return nil
}
func (r *reloadTestReactor) ReleaseUpdates([]uint64, string) error { return nil }

func TestDoReloadPromotesCandidateOnSuccess(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t, dir)
	configPath := filepath.Join(dir, "router.conf")
	reactor := &reloadTestReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.1.1.1"}}}
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	t.Cleanup(func() { server.Stop() })

	oldStamp := "20260524-090000.000"
	require.NoError(t, store.WriteFile(configPath, []byte("active-file"), 0o600))
	require.NoError(t, store.WriteVersion(configPath, []byte("active-version"), mustParseReloadStamp(t, oldStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigActive, oldStamp)
	newStamp, err := storage.WriteCandidateVersion(store, configPath, []byte("candidate-version"), mustParseReloadStamp(t, "20260524-100000.000"))
	require.NoError(t, err)

	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		data, _, ok, readErr := storage.ReadCandidateConfig(store, configPath)
		require.NoError(t, readErr)
		require.True(t, ok, "doReload should load the staged candidate")
		require.Equal(t, "candidate-version", string(data))
		return map[string]any{"bgp": map[string]any{"router-id": "2.2.2.2"}}, nil, nil, nil
	}

	// VALIDATES: AC-1 promotes candidate only after runtime reload succeeds.
	// PREVENTS: accepted candidate remaining transient after a successful commit.
	require.NoError(t, doReload(server, nil, store, configPath, load, nil))

	active, ok := configPointer(t, store, configPath, zefs.KeyConfigActive)
	require.True(t, ok)
	assert.Equal(t, newStamp, active)

	rollback, ok := configPointer(t, store, configPath, zefs.KeyConfigRollback)
	require.True(t, ok)
	assert.Equal(t, oldStamp, rollback)

	_, ok = configPointer(t, store, configPath, zefs.KeyConfigCandidate)
	assert.False(t, ok)
	assert.Equal(t, map[string]any{"bgp": map[string]any{"router-id": "2.2.2.2"}}, reactor.setTree)
}

func TestDoReloadClearsCandidateOnFailure(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t, dir)
	configPath := filepath.Join(dir, "router.conf")
	reactor := &reloadTestReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.1.1.1"}}}
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	t.Cleanup(func() { server.Stop() })

	activeStamp := "20260524-090000.000"
	candidateStamp := "20260524-100000.000"
	require.NoError(t, store.WriteVersion(configPath, []byte("active"), mustParseReloadStamp(t, activeStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigActive, activeStamp)
	require.NoError(t, store.WriteVersion(configPath, []byte("candidate"), mustParseReloadStamp(t, candidateStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigCandidate, candidateStamp)

	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return nil, nil, nil, fmt.Errorf("candidate parse failed")
	}

	// VALIDATES: AC-2 clears candidate after a failed reload and leaves active unchanged.
	// PREVENTS: failed candidate being applied by the next reload or boot.
	err = doReload(server, nil, store, configPath, load, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "candidate parse failed")

	active, ok := configPointer(t, store, configPath, zefs.KeyConfigActive)
	require.True(t, ok)
	assert.Equal(t, activeStamp, active)

	_, ok = configPointer(t, store, configPath, zefs.KeyConfigCandidate)
	assert.False(t, ok)
}

func TestDoReloadRollsBackOnListenerMigrationFailure(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t, dir)
	configPath := filepath.Join(dir, "router.conf")
	oldTree := map[string]any{"bgp": map[string]any{"router-id": "1.1.1.1"}}
	newTree := map[string]any{"bgp": map[string]any{"router-id": "2.2.2.2"}}
	reactor := &reloadTestReactor{tree: oldTree}
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	// The rejected reload compensates under the running server's context.
	require.NoError(t, server.Start())
	t.Cleanup(func() { server.Stop() })
	cp := zeconfig.NewProvider()
	cp.SetRoot("bgp", map[string]any{"router-id": "1.1.1.1"})

	oldStamp := "20260524-090000.000"
	newStamp := "20260524-100000.000"
	require.NoError(t, store.WriteVersion(configPath, []byte("old"), mustParseReloadStamp(t, oldStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigActive, oldStamp)
	require.NoError(t, store.WriteVersion(configPath, []byte("new"), mustParseReloadStamp(t, newStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigCandidate, newStamp)

	lm := newListenerMigrator()
	lm.web = &failingReconfigurable{addrs: []string{"127.0.0.1:3443"}, err: fmt.Errorf("listener refused")}
	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return newTree, reloadWebTree("127.0.0.1", "3444"), nil, nil
	}

	// VALIDATES: listener migration failure rolls runtime/provider back before rejecting the candidate.
	// PREVENTS: failed commits leaving plugin runtime or ConfigProvider on the rejected config.
	err = doReload(server, cp, store, configPath, load, lm)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "listener refused")

	active, ok := configPointer(t, store, configPath, zefs.KeyConfigActive)
	require.True(t, ok)
	assert.Equal(t, oldStamp, active)
	_, ok = configPointer(t, store, configPath, zefs.KeyConfigCandidate)
	assert.False(t, ok)
	assert.Equal(t, oldTree, reactor.tree)
	providerRoot, err := cp.Get("bgp")
	require.NoError(t, err)
	assert.Equal(t, "1.1.1.1", providerRoot["router-id"])
}

func reloadWebTree(ip, port string) *zeconfig.Tree {
	tree := zeconfig.NewTree()
	env := zeconfig.NewTree()
	web := zeconfig.NewTree()
	web.Set("enabled", "true")
	srv := zeconfig.NewTree()
	srv.Set("ip", ip)
	srv.Set("port", port)
	web.AddListEntry("server", "main", srv)
	env.SetContainer("web", web)
	tree.SetContainer("environment", env)
	return tree
}

// VALIDATES: AC-11 -- SIGHUP daemon reload emits an audit record with actor, surface, and action.
// PREVENTS: Signal-triggered lifecycle operations bypassing the unified audit trail.
func TestRecordDaemonReloadAudit(t *testing.T) {
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)

	recordDaemonReloadAudit(recorder, "system", "signal", audit.System, "SIGHUP")

	entries := recorder.Query(audit.Filter{Action: audit.ActionDaemonReload})
	require.Len(t, entries, 1)
	assert.Equal(t, "system", entries[0].Actor)
	assert.Equal(t, "signal", entries[0].RemoteAddr)
	assert.Equal(t, audit.System, entries[0].Surface)
	assert.Equal(t, audit.OutcomeSuccess, entries[0].Outcome)
	assert.Equal(t, "SIGHUP", entries[0].Detail)
}

func TestStageSIGHUPCandidateRejectsExistingCandidate(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t, dir)
	configPath := filepath.Join(dir, "router.conf")
	require.NoError(t, store.WriteFile(configPath, []byte("edited-file"), 0o600))
	_, err := storage.WriteCandidateVersion(store, configPath, []byte("in-flight"), mustParseReloadStamp(t, "20260524-100000.000"))
	require.NoError(t, err)

	// VALIDATES: AC-13 rejects a second staged commit instead of overwriting or reusing it.
	// PREVENTS: SIGHUP applying another entry point's already staged candidate.
	err = stageSIGHUPCandidate(store, configPath)
	require.Error(t, err)
	assert.True(t, errors.Is(err, storage.ErrCandidateExists))

	data, _, ok, readErr := storage.ReadCandidateConfig(store, configPath)
	require.NoError(t, readErr)
	require.True(t, ok)
	assert.Equal(t, "in-flight", string(data))
}

func TestClearStaleCandidateOnBoot(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t, dir)
	configPath := filepath.Join(dir, "router.conf")
	activeStamp := "20260524-090000.000"

	require.NoError(t, store.WriteVersion(configPath, []byte("active"), mustParseReloadStamp(t, activeStamp)))
	setConfigPointer(t, store, configPath, zefs.KeyConfigActive, activeStamp)
	_, err := storage.WriteCandidateVersion(store, configPath, []byte("stale"), mustParseReloadStamp(t, "20260524-100000.000"))
	require.NoError(t, err)

	// VALIDATES: AC-12 boot cleanup leaves active authoritative and clears stale candidate state.
	// PREVENTS: a crash-left candidate blocking the next transactional commit.
	require.NoError(t, clearStaleCandidateOnBoot(store, configPath))

	_, ok := configPointer(t, store, configPath, zefs.KeyConfigCandidate)
	assert.False(t, ok)

	data, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, "active", string(data))
}

func TestEnsureActivePointerProtectsFailedFirstSIGHUP(t *testing.T) {
	dir := t.TempDir()
	store := newTestStore(t, dir)
	configPath := filepath.Join(dir, "router.conf")
	reactor := &reloadTestReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.1.1.1"}}}
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	t.Cleanup(func() { server.Stop() })

	require.NoError(t, store.WriteFile(configPath, []byte("bad edited file"), 0o600))
	_, wrote, err := storage.EnsureActiveVersion(store, configPath, []byte("known good"), mustParseReloadStamp(t, "20260524-090000.000"))
	require.NoError(t, err)
	require.True(t, wrote)
	_, err = storage.WriteCandidateVersion(store, configPath, []byte("bad edited file"), mustParseReloadStamp(t, "20260524-100000.000"))
	require.NoError(t, err)

	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		return nil, nil, nil, fmt.Errorf("candidate parse failed")
	}

	// VALIDATES: AC-8 and AC-12 keep active pointer on the known-good version after failed SIGHUP.
	// PREVENTS: first failed SIGHUP making the next boot load the bad edited config file.
	err = doReload(server, nil, store, configPath, load, nil)
	require.Error(t, err)

	data, err := storage.ReadActiveConfig(store, configPath)
	require.NoError(t, err)
	assert.Equal(t, "known good", string(data))

	_, ok := configPointer(t, store, configPath, zefs.KeyConfigCandidate)
	assert.False(t, ok)
}

// PREVENTS: shutdown closing storage or plugin connections while a canceled
// reload still owns them.
func TestAwaitReloadWorker(t *testing.T) {
	t.Parallel()

	t.Run("completed worker needs no cancellation", func(t *testing.T) {
		t.Parallel()
		done := make(chan struct{})
		close(done)
		awaitReloadWorker(done, time.Hour, func() {
			t.Error("completed reload was canceled")
		})
	})

	t.Run("cancellation waits for cleanup", func(t *testing.T) {
		t.Parallel()
		done := make(chan struct{})
		canceled := make(chan struct{})
		returned := make(chan struct{})
		go func() {
			awaitReloadWorker(done, 0, func() { close(canceled) })
			close(returned)
		}()
		<-canceled
		select {
		case <-returned:
			t.Error("shutdown returned while reload still owned its resources")
		default:
		}
		close(done)
		select {
		case <-returned:
		case <-t.Context().Done():
			t.Fatal("shutdown did not return after reload cleanup")
		}
	})
}

// VALIDATES: SIGTERM ends the daemon's signal loop at once while a SIGHUP
// reload is running and failing, even when more SIGHUPs arrive meanwhile.
// PREVENTS: waitLoop parking on a full reloadCh, so the daemon reads no SIGTERM
// until the wedged reload returns (up to its 30s timeout per queued signal).
//
// Method: the real reload worker (handleSIGHUPReload) runs a reload whose
// config load blocks, then fails. With that reload in flight, three SIGHUPs and
// a SIGTERM arrive. waitLoop MUST return while the reload still blocks. The
// test then runs the daemon's shutdown order: close reloadCh, awaitReloadWorker.
func TestWaitLoopSIGTERMDuringFailedReload(t *testing.T) {
	t.Parallel()

	reactor := &reloadTestReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.1.1.1"}}}
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
	require.NoError(t, err)
	t.Cleanup(func() { server.Stop() })

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
		entered <- struct{}{}
		<-release
		return nil, nil, nil, errors.New("candidate verify failed")
	}

	stopCh := make(chan os.Signal, 1)
	hupCh := make(chan os.Signal, 4)
	reloadCh := make(chan os.Signal, 1)
	reloadDone := make(chan struct{})
	reloadCtx, reloadCancel := context.WithCancel(context.Background())
	defer reloadCancel()
	go handleSIGHUPReload(reloadCtx, reloadCh, reloadDone, &sync.Mutex{}, server, nil, nil, nil, "", load, nil, nil)

	loopDone := make(chan struct{})
	go func() {
		waitLoop(stopCh, hupCh, reloadCh, nil, func(os.Signal) {})
		close(loopDone)
	}()

	hupCh <- syscall.SIGHUP
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the reload worker did not start the first reload")
	}
	hupCh <- syscall.SIGHUP
	hupCh <- syscall.SIGHUP
	stopCh <- syscall.SIGTERM

	select {
	case <-loopDone:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("SIGTERM was not read while a reload was running: waitLoop blocked on reloadCh")
	}

	// Shutdown cancels the worker before the failing reload returns, as it
	// does when a reload outlives reloadShutdownGrace.
	close(reloadCh)
	canceled := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		awaitReloadWorker(reloadDone, 0, func() {
			reloadCancel()
			close(canceled)
		})
		close(shutdownDone)
	}()
	<-canceled
	close(release)
	select {
	case <-shutdownDone:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown did not finish after the failed reload returned")
	}
	select {
	case <-entered:
		t.Error("a queued SIGHUP started a reload after shutdown canceled the worker")
	default:
	}
}

// heldReloadReactor holds the config transaction lock for a reload whose
// VerifyConfig runs before release is closed, as a commit holds it while its
// plugins verify. Every later VerifyConfig returns at once.
type heldReloadReactor struct {
	*reloadTestReactor
	verifying chan struct{}
	release   chan struct{}
}

func (r *heldReloadReactor) VerifyConfig(map[string]any) error {
	select {
	case r.verifying <- struct{}{}:
	default:
	}
	<-r.release
	return nil
}

// startHeldTransaction runs a reload that holds the config transaction lock
// until reactor.release is closed, and returns the channel that reports its
// result. It returns once the reload holds the lock.
func startHeldTransaction(t *testing.T, server *pluginserver.Server, reactor *heldReloadReactor) <-chan error {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		result <- server.ReloadConfig(context.Background(), map[string]any{"bgp": map[string]any{"router-id": "2.2.2.2"}})
	}()
	select {
	case <-reactor.verifying:
	case <-time.After(5 * time.Second):
		close(reactor.release)
		t.Fatal("the holder's reload did not take the config transaction lock")
	}
	return result
}

// VALIDATES: a SIGHUP that arrives while another config transaction holds the
// lock runs once, as soon as that transaction ends, with no further SIGHUP.
// Two SIGHUPs, the second during the first reload, both reload.
// PREVENTS: the queued SIGHUP waiting for an unrelated SIGHUP to replay it, so
// the operator's edit is never applied and nothing reports it; and a queued
// reload starting after shutdown began.
//
// Method: the real reload worker (handleSIGHUPReload) and signal loop
// (waitLoop) run against a server whose lock is held by a reload blocked in
// VerifyConfig, as a commit holds it. A SIGHUP arrives, finds the lock held,
// and the holder is then released. The worker MUST load the config a second
// time and apply it, with no second SIGHUP sent.
func TestSIGHUPQueuedBehindTransactionRunsWhenItEnds(t *testing.T) {
	t.Parallel()

	newServer := func(t *testing.T) (*pluginserver.Server, *heldReloadReactor) {
		t.Helper()
		reactor := &heldReloadReactor{
			reloadTestReactor: &reloadTestReactor{tree: map[string]any{"bgp": map[string]any{"router-id": "1.1.1.1"}}},
			verifying:         make(chan struct{}, 1),
			release:           make(chan struct{}),
		}
		server, err := pluginserver.NewServer(&pluginserver.ServerConfig{}, reactor)
		require.NoError(t, err)
		t.Cleanup(func() { server.Stop() })
		return server, reactor
	}
	sighupTree := map[string]any{"bgp": map[string]any{"router-id": "3.3.3.3"}}

	t.Run("runs once when the holder ends", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		store := newTestStore(t, dir)
		configPath := filepath.Join(dir, "router.conf")
		activeStamp := "20260524-090000.000"
		require.NoError(t, store.WriteFile(configPath, []byte("edited-file"), 0o600))
		require.NoError(t, store.WriteVersion(configPath, []byte("active-version"), mustParseReloadStamp(t, activeStamp)))
		setConfigPointer(t, store, configPath, zefs.KeyConfigActive, activeStamp)

		server, reactor := newServer(t)
		loads := make(chan struct{}, 4)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			loads <- struct{}{}
			return sighupTree, nil, nil, nil
		}

		held := startHeldTransaction(t, server, reactor)

		stopCh := make(chan os.Signal, 1)
		hupCh := make(chan os.Signal, 4)
		reloadCh := make(chan os.Signal, 1)
		reloadDone := make(chan struct{})
		go handleSIGHUPReload(t.Context(), reloadCh, reloadDone, &sync.Mutex{}, server, nil, nil, store, configPath, load, nil, nil)
		loopDone := make(chan struct{})
		go func() {
			waitLoop(stopCh, hupCh, reloadCh, nil, func(os.Signal) {})
			close(loopDone)
		}()
		// The worker reads and writes store, so it MUST have exited before
		// newTestStore's cleanup closes it. Cleanups run last registered first,
		// so this one runs before that Close, when the subtest fails as well. A
		// worker left running there read the closed store and printed "file
		// already closed" over the real failure.
		var stopOnce sync.Once
		stopSignals := func() {
			stopOnce.Do(func() {
				stopCh <- syscall.SIGTERM
				<-loopDone
				close(reloadCh)
			})
		}
		t.Cleanup(func() {
			stopSignals()
			<-reloadDone
		})

		hupCh <- syscall.SIGHUP
		select {
		case <-loads:
		case <-time.After(storeWriteBound(t)):
			close(reactor.release)
			t.Fatal("the reload worker did not start the SIGHUP reload")
		}
		// The worker loads the config before it asks for the transaction lock,
		// so a load seen here does not yet mean the attempt was refused.
		// Releasing the holder now let a descheduled worker take the free lock
		// on its first attempt, and the queued path this test exists for never
		// ran (verify of 31f8aedb30, under full package load). The refused
		// attempt clears the candidate it staged, and while the holder runs
		// nothing else clears it, so its absence proves the refusal.
		candidateKey := zefs.KeyConfigCandidate.Key(filepath.Base(configPath))
		if !assert.Eventually(t, func() bool {
			_, err := store.ReadFile(candidateKey)
			return errors.Is(err, fs.ErrNotExist)
		}, storeWriteBound(t), 10*time.Millisecond) {
			close(reactor.release)
			t.Fatal("the SIGHUP reload was not refused while the holder held the lock")
		}

		close(reactor.release)
		require.NoError(t, <-held)
		select {
		case <-loads:
		case <-time.After(storeWriteBound(t)):
			t.Fatal("the queued SIGHUP did not reload when the holder's transaction ended")
		}

		stopSignals()
		awaitReloadWorker(reloadDone, storeWriteBound(t), func() { t.Error("the queued reload did not finish") })
		select {
		case <-loads:
			t.Error("the queued SIGHUP reloaded more than once")
		default:
		}
		assert.Equal(t, sighupTree, reactor.setTree, "the queued reload did not apply the edited config")
		_, ok := configPointer(t, store, configPath, zefs.KeyConfigCandidate)
		assert.False(t, ok, "the queued reload left its candidate staged")
	})

	t.Run("two SIGHUPs, the second during the first reload", func(t *testing.T) {
		t.Parallel()
		server, reactor := newServer(t)
		// No transaction is held here: the SIGHUP reloads verify at once.
		close(reactor.release)
		release := make(chan struct{})
		loads := make(chan struct{}, 4)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			loads <- struct{}{}
			<-release
			return sighupTree, nil, nil, nil
		}

		reloadCh := make(chan os.Signal, 1)
		reloadDone := make(chan struct{})
		go handleSIGHUPReload(t.Context(), reloadCh, reloadDone, &sync.Mutex{}, server, nil, nil, nil, "", load, nil, nil)

		reloadCh <- syscall.SIGHUP
		select {
		case <-loads:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("the reload worker did not start the first reload")
		}
		// The worker is inside the first reload, so this SIGHUP waits in reloadCh.
		reloadCh <- syscall.SIGHUP
		close(release)
		select {
		case <-loads:
		case <-time.After(5 * time.Second):
			t.Fatal("the second SIGHUP did not reload after the first reload ended")
		}

		close(reloadCh)
		awaitReloadWorker(reloadDone, 5*time.Second, func() { t.Error("the second reload did not finish") })
		select {
		case <-loads:
			t.Error("two SIGHUPs reloaded more than twice")
		default:
		}
	})

	t.Run("never runs after shutdown began", func(t *testing.T) {
		t.Parallel()
		server, reactor := newServer(t)
		loads := make(chan struct{}, 4)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
			loads <- struct{}{}
			return sighupTree, nil, nil, nil
		}

		held := startHeldTransaction(t, server, reactor)

		reloadCh := make(chan os.Signal, 1)
		reloadDone := make(chan struct{})
		go handleSIGHUPReload(t.Context(), reloadCh, reloadDone, &sync.Mutex{}, server, nil, nil, nil, "", load, nil, nil)
		reloadCh <- syscall.SIGHUP
		select {
		case <-loads:
		case <-time.After(5 * time.Second):
			close(reactor.release)
			t.Fatal("the reload worker did not start the SIGHUP reload")
		}

		// Shutdown begins while the SIGHUP is queued behind the holder.
		close(reloadCh)
		select {
		case <-reloadDone:
		case <-time.After(5 * time.Second):
			close(reactor.release)
			t.Fatal("the reload worker did not stop when shutdown began")
		}
		close(reactor.release)
		require.NoError(t, <-held)
		select {
		case <-loads:
			t.Error("the queued SIGHUP reloaded after shutdown began")
		default:
		}
	})
}

// storeWriteBound is how long a hang detector waits for a step that writes the
// store: until 30 seconds before the test binary's own -timeout, or 5 minutes
// when the binary has none. The store fsyncs every write, and on a disk shared
// with VM builds and other test binaries one fsync was measured at 4.6 seconds
// (0.7 on average), so a fixed bound of 5 or even 30 seconds failed the reload
// tests while nothing hung. Waiting up to the deadline still names the step
// that hung, where the -timeout panic would name only the test.
func storeWriteBound(t *testing.T) time.Duration {
	t.Helper()
	deadline, ok := t.Deadline()
	if !ok {
		return 5 * time.Minute
	}
	return max(time.Until(deadline)-30*time.Second, time.Second)
}

// mustParseReloadStamp parses a version stamp in the store's own layout,
// local time to the millisecond, which is what the store formats back.
func mustParseReloadStamp(t *testing.T, stamp string) time.Time {
	t.Helper()
	parsed, err := time.ParseInLocation("20060102-150405.000", stamp, time.Local)
	require.NoError(t, err)
	return parsed
}

// configPointer reads a named config pointer through the store's key layout
// and reports whether it is set. Only a test reads a pointer directly; the
// product reads one through ReadActiveConfig and ReadCandidateConfig.
func configPointer(t *testing.T, store storage.Storage, configPath string, pointer zefs.KeyEntry) (string, bool) {
	t.Helper()
	data, err := store.ReadFile(pointer.Key(filepath.Base(configPath)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", false
	}
	require.NoError(t, err)
	return strings.TrimSpace(string(data)), true
}

// setConfigPointer stores a stamp in a named config pointer, as the store's
// version writers do, so a test can seed an active version.
func setConfigPointer(t *testing.T, store storage.Storage, configPath string, pointer zefs.KeyEntry, stamp string) {
	t.Helper()
	require.NoError(t, store.WriteFile(pointer.Key(filepath.Base(configPath)), []byte(stamp+"\n"), 0o600))
}

// VALIDATES: a SIGTERM that arrives while a SIGHUP is still queued from startup
// ends the daemon's signal loop.
// PREVENTS: the stop being lost behind the reload. The daemon registers its
// signals before startup and reads them only once startup finishes, so both
// can be queued at once. os/signal drops a signal whose channel is full, and
// with one shared channel of depth 1 the queued SIGHUP made the SIGTERM the
// dropped one: the daemon reloaded and then ran on. Each kind now has its own
// channel, so both are queued here exactly as the registration queues them.
//
// Method: queue one SIGHUP and one SIGTERM, each on its own depth-1 channel,
// before waitLoop starts. waitLoop MUST return.
func TestWaitLoopStopQueuedBehindStartupSIGHUP(t *testing.T) {
	t.Parallel()

	stopCh := make(chan os.Signal, 1)
	hupCh := make(chan os.Signal, 1)
	reloadCh := make(chan os.Signal, 1)
	hupCh <- syscall.SIGHUP
	stopCh <- syscall.SIGTERM

	loopDone := make(chan struct{})
	go func() {
		waitLoop(stopCh, hupCh, reloadCh, nil, func(os.Signal) {})
		close(loopDone)
	}()

	select {
	case <-loopDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the SIGTERM queued behind a startup SIGHUP did not end waitLoop")
	}
}

// The runtime value is not encoded in the old config. Only the ORIGINAL
// operation journal can restore it after durable candidate publication fails.
func TestRunReloadOriginalUndoAndFinalizationFailure(t *testing.T) {
	for _, publicationFails := range []bool{true, false} {
		t.Run(fmt.Sprintf("publication-fails=%t", publicationFails), func(t *testing.T) {
			resetAAABundleForTest(t)
			snapshot := registry.Snapshot()
			t.Cleanup(func() { registry.Restore(snapshot) })
			const name = "hub-completion-owner"
			const operation sdk.ConfigOperationType = "hub-runtime-change"
			var value atomic.Int64
			value.Store(73)
			require.NoError(t, registry.Register(registry.Registration{
				Name: name, Description: "hub transaction completion probe",
				CLIHandler: func([]string) int { return 0 },
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(name, conn)
					journals := make(map[string]*sdk.Journal)
					p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
						return errors.New("completion fixture requires declared operations")
					})
					p.OnConfigOperationDecompose(func(sdk.ConfigOperationDecomposeInput) (*sdk.ConfigOperationDecomposeOutput, error) {
						return &sdk.ConfigOperationDecomposeOutput{Operations: []sdk.ConfigOperation{{
							ID: "runtime", Root: name, Owner: name, Type: operation, Verb: sdk.VerbModify,
							Target: sdk.ResourceRef{Kind: sdk.ResourceInterface, Name: "runtime"},
						}}}, nil
					})
					p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
					p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
						before := value.Load()
						j := sdk.NewJournal()
						if err := j.Record(func() error { value.Store(99); return nil }, func() error { value.Store(before); return nil }); err != nil {
							return nil, err
						}
						journals[input.TransactionID] = j
						return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
					})
					p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
					p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
						j := journals[input.TransactionID]
						if j == nil {
							return errors.New("lost original journal")
						}
						delete(journals, input.TransactionID)
						return errors.Join(j.Rollback()...)
					})
					p.OnConfigComplete(func(_ context.Context, input sdk.ConfigCompleteInput) error {
						if input.Accepted {
							return errors.New("owner cleanup failed")
						}
						if journals[input.TransactionID] != nil {
							return errors.New("original undo not restored")
						}
						return nil
					})
					defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
					if err := p.Run(t.Context(), &sdk.Registration{
						WantsConfig:      []string{name},
						ConfigOperations: []sdk.ConfigOperationDecl{{Root: name, Decompose: true, Operations: []sdk.ConfigOperationType{operation}}},
					}); err != nil {
						return 1
					}
					return 0
				},
			}))
			old := map[string]any{name: map[string]any{"revision": "old"}}
			candidate := map[string]any{name: map[string]any{"revision": "new"}}
			provider := zeconfig.NewProvider()
			applyLoadedTreeToProvider(provider, old)
			reactor := &reloadTestReactor{tree: old}
			server, err := pluginserver.NewServer(&pluginserver.ServerConfig{
				Plugins: []plugin.PluginConfig{{Name: name, Internal: true}},
			}, reactor)
			require.NoError(t, err)
			manager := pluginmgr.NewManager()
			require.NoError(t, manager.StartAll(t.Context(), server, provider))
			server.SetProcessSpawner(manager)
			t.Cleanup(func() { server.Stop(); require.NoError(t, manager.StopAll(context.Background())) })
			require.NoError(t, server.StartWithContext(t.Context()))
			require.NoError(t, server.WaitForStartupComplete(t.Context()))
			dir := t.TempDir()
			path := filepath.Join(dir, "completion.conf")
			base := newTestStore(t, dir)
			stamp, err := storage.WriteCandidateVersion(base, path, []byte("candidate"), mustParseReloadStamp(t, "20260817-100000.000"))
			require.NoError(t, err)
			store := base
			if publicationFails {
				store = failAcquireStorage{Storage: base}
			}
			load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candidate, nil, nil, nil }
			err = runReloadContext(t.Context(), reloadSourceCommit, server, nil, provider, store, path, load, nil)
			require.Error(t, err)
			if publicationFails {
				require.ErrorContains(t, err, "promote candidate")
				require.Equal(t, int64(73), value.Load())
				require.Equal(t, old, reactor.tree)
			} else {
				require.ErrorContains(t, err, "candidate is active")
				require.ErrorContains(t, err, "owner cleanup failed")
				require.Equal(t, int64(99), value.Load())
				require.Equal(t, candidate, reactor.tree)
				active, ok := configPointer(t, base, path, zefs.KeyConfigActive)
				require.True(t, ok)
				require.Equal(t, stamp, active)
			}
		})
	}
}

// TestReloadJudgesTheLoaderSelection verifies that diskConfigLoaders answers
// the exact candidate plugin selection LoadConfig judged beside the tree, and
// that both loadBoth (through doReload) and loadMap (through ReloadFromDisk)
// deliver that selection unchanged to Server.ReloadConfigWithSelection.
//
// VALIDATES: spec-fib-dummy A-9 -- diskConfigLoaders carries LoadConfig's
// judged CandidateSelection unchanged into Server reload writer judgement.
// PREVENTS: reload discarding the loader's judged selection and falling back
// to boot-time s.config.Plugins.
func TestReloadJudgesTheLoaderSelection(t *testing.T) {
	snap := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snap) })

	const (
		fibOne = "loader-sel-fib-one"
		fibTwo = "loader-sel-fib-two"
	)
	var startedOne, startedTwo atomic.Bool
	registerFixture := func(name string, flag *atomic.Bool) {
		require.NoError(t, registry.Register(registry.Registration{
			Name:        name,
			Description: "test FIB endpoint for loader selection",
			ProgramsFIB: true,
			RunEngine: func(conn net.Conn) int {
				flag.Store(true)
				p := sdk.NewWithConn(name, conn)
				if err := p.Run(context.Background(), &sdk.Registration{}); err != nil {
					return 1
				}
				return 0
			},
			CLIHandler: func([]string) int { return 0 },
		}))
	}
	registerFixture(fibOne, &startedOne)
	registerFixture(fibTwo, &startedTwo)

	dir := t.TempDir()
	configPath := filepath.Join(dir, "loader-selection.conf")
	store := newTestStore(t, dir)

	cfgOne := "bus { endpoint ep-one { internal " + fibOne + "; } }\n"
	require.NoError(t, store.WriteFile(configPath, []byte(cfgOne), 0o600))

	loadMap, loadBoth := diskConfigLoadersForTest(t, store, configPath, nil)

	treeMap, tree, selBoth, err := loadBoth()
	require.NoError(t, err)
	require.NotNil(t, tree)
	require.NotNil(t, treeMap)
	require.Len(t, selBoth, 1)
	assert.Equal(t, "ep-one", selBoth[0].Name)
	assert.Equal(t, fibOne, selBoth[0].CompiledIdentity())

	mapFromLoadMap, selMap, err := loadMap()
	require.NoError(t, err)
	require.NotNil(t, mapFromLoadMap)
	assert.Equal(t, selBoth, selMap, "loadMap and loadBoth must carry the same judged selection")

	// Start a server with empty initial selection and drive doReload through loadBoth.
	initial := map[string]any{}
	reactor := &reloadTestReactor{tree: initial}
	provider := zeconfig.NewProvider()
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		HasCandidateSelection: true,
	}, reactor)
	require.NoError(t, err)
	manager := pluginmgr.NewManager()
	require.NoError(t, manager.StartAll(t.Context(), server, provider))
	server.SetProcessSpawner(manager)
	t.Cleanup(func() { server.Stop(); require.NoError(t, manager.StopAll(context.Background())) })
	require.NoError(t, server.StartWithContext(t.Context()))
	require.NoError(t, server.WaitForStartupComplete(t.Context()))

	_, err = storage.WriteCandidateVersion(store, configPath, []byte(cfgOne), mustParseReloadStamp(t, "20260918-100000.000"))
	require.NoError(t, err)
	require.NoError(t, doReload(server, provider, store, configPath, loadBoth, nil))
	assert.True(t, startedOne.Load(), "selection from diskConfigLoaders loadBoth must reach Server and start ep-one")
	assert.NotNil(t, server.ProcessManager().Get("ep-one"))

	// Now drive ReloadFromDisk through loadMap with a replacement compiled-in FIB endpoint.
	cfgTwo := "bus { endpoint ep-two { internal " + fibTwo + "; } }\n"
	_, err = storage.WriteCandidateVersion(store, configPath, []byte(cfgTwo), mustParseReloadStamp(t, "20260918-100100.000"))
	require.NoError(t, err)
	server.SetConfigLoader(loadMap)
	require.NoError(t, server.ReloadFromDisk(t.Context()))
	assert.True(t, startedTwo.Load(), "selection from diskConfigLoaders loadMap must reach Server and start ep-two")
	assert.True(t, server.ProcessManager().Get("ep-two") != nil, "ep-two must be running")
	assert.True(t, server.ProcessManager().Get("ep-one") == nil, "displaced ep-one must be stopped when replaced")
}

// authReloadTestLG implements Reconfigurable, lgTransportUpdatable, and
// authReporter (returning false for open mode) so TestLGAndGNMIAuthReloadRefusal
// proves both that setLG does not classify LG into checkServiceExposure and
// that refused auth reloads never touch the listener.
type authReloadTestLG struct {
	addrs            []string
	reconfigureCalls [][]string
	tlsByAddr        map[string]bool
}

func (f *authReloadTestLG) Addresses() endpointList { return defaultEndpoints(f.addrs) }
func (f *authReloadTestLG) Reconfigure(_ context.Context, endpoints endpointList) error {
	cp := endpointTexts(endpoints)
	f.reconfigureCalls = append(f.reconfigureCalls, cp)
	f.addrs = cp
	return nil
}
func (f *authReloadTestLG) Authenticated() bool                       { return false }
func (f *authReloadTestLG) UpdateTLSCertificate([]byte, []byte) error { return nil }
func (f *authReloadTestLG) selfSignedSource() (selfcert.CertStore, string) {
	return nil, "127.0.0.1:8443"
}
func (f *authReloadTestLG) ListenerTLS() map[string]bool { return f.tlsByAddr }
func (f *authReloadTestLG) UpdateListenerTLS(m map[string]bool) error {
	f.tlsByAddr = m
	return nil
}

// VALIDATES: AC-12 -- changing a running looking glass's auth-mode or secret,
// or changing a running gNMI server's auth-mode, secret, tls.cert, tls.key, or
// config-driven enabled state, is refused in runReloadContext BEFORE candidate
// PKI installation and BEFORE ReloadConfigWithSelection: zero plugin
// verify/apply/complete callbacks run, the staged candidate is cleared without
// promoting, the installed PKI snapshot stays intact, and the refusal is an
// *opererr.Error naming the exact changed leaf and privilege.RestartRemedy().
// Meanwhile, unchanged auth settings allow control plugin edits, an unchanged
// open-mode looking glass can migrate to a non-loopback address, env overrides
// preserve boot precedence, and dormant (non-running) services do not block
// reloads.
// PREVENTS: reload silently accepting immutable gNMI/LG auth changes, mutating
// PKI or plugins before rejecting, leaking secret values, or blocking public
// open-mode LG address migration via checkServiceExposure.
func TestLGAndGNMIAuthReloadRefusal(t *testing.T) {
	resetAAABundleForTest(t)
	t.Cleanup(func() { _ = zepki.Load(nil) })

	clearLGAndGNMIEnv := func(t *testing.T) {
		t.Helper()
		for _, k := range []string{
			"ze.looking-glass.enabled",
			"ze.looking-glass.listen",
			"ze.looking-glass.auth-mode",
			"ze.looking-glass.secret",
			"ze.looking-glass.certificate",
			"ze.gnmi.enabled",
			"ze.gnmi.listen",
			"ze.gnmi.auth-mode",
			"ze.gnmi.secret",
			"ze.gnmi.tls.cert",
			"ze.gnmi.tls.key",
		} {
			prev := env.Get(k)
			require.NoError(t, env.Set(k, ""))
			t.Cleanup(func() { _ = env.Set(k, prev) })
		}
	}

	const probePlugin = "hub-auth-reload-probe"

	type reloadHarness struct {
		server        *pluginserver.Server
		provider      *zeconfig.Provider
		store         storage.Storage
		configPath    string
		activeStamp   string
		verifyCalls   *atomic.Int64
		applyCalls    *atomic.Int64
		completeCalls *atomic.Int64
	}

	newHarness := func(t *testing.T) reloadHarness {
		t.Helper()
		snap := registry.Snapshot()
		t.Cleanup(func() { registry.Restore(snap) })

		var verifyCalls, applyCalls, completeCalls atomic.Int64
		require.NoError(t, registry.Register(registry.Registration{
			Name:        probePlugin,
			Description: "counts config verify/apply/complete callbacks during AC-12 reload tests",
			CLIHandler:  func([]string) int { return 0 },
			RunEngine: func(conn net.Conn) int {
				p := sdk.NewWithConn(probePlugin, conn)
				p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
				p.OnConfigVerify(func([]sdk.ConfigSection) error {
					verifyCalls.Add(1)
					return nil
				})
				p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
					applyCalls.Add(1)
					return nil
				})
				p.OnConfigComplete(func(context.Context, sdk.ConfigCompleteInput) error {
					completeCalls.Add(1)
					return nil
				})
				defer func() { _ = p.Close() }()
				if err := p.Run(t.Context(), &sdk.Registration{WantsConfig: []string{probePlugin}}); err != nil {
					return 1
				}
				return 0
			},
		}))

		bootMap := map[string]any{probePlugin: map[string]any{"revision": "v1"}}
		provider := zeconfig.NewProvider()
		applyLoadedTreeToProvider(provider, bootMap)
		reactor := &reloadTestReactor{tree: bootMap}
		server, err := pluginserver.NewServer(&pluginserver.ServerConfig{
			Plugins: []plugin.PluginConfig{{Name: probePlugin, Internal: true}},
		}, reactor)
		require.NoError(t, err)
		manager := pluginmgr.NewManager()
		require.NoError(t, manager.StartAll(t.Context(), server, provider))
		server.SetProcessSpawner(manager)
		t.Cleanup(func() {
			server.Stop()
			require.NoError(t, manager.StopAll(context.Background()))
		})
		require.NoError(t, server.StartWithContext(t.Context()))
		require.NoError(t, server.WaitForStartupComplete(t.Context()))

		dir := t.TempDir()
		store := newTestStore(t, dir)
		configPath := filepath.Join(dir, "auth-reload.conf")
		activeStamp := "20261202-090000.000"
		require.NoError(t, store.WriteVersion(configPath, []byte("active-v1"), mustParseReloadStamp(t, activeStamp)))
		setConfigPointer(t, store, configPath, zefs.KeyConfigActive, activeStamp)

		return reloadHarness{
			server:        server,
			provider:      provider,
			store:         store,
			configPath:    configPath,
			activeStamp:   activeStamp,
			verifyCalls:   &verifyCalls,
			applyCalls:    &applyCalls,
			completeCalls: &completeCalls,
		}
	}

	stageCandidate := func(t *testing.T, h reloadHarness, stamp string) {
		t.Helper()
		_, err := storage.WriteCandidateVersion(h.store, h.configPath, []byte("candidate-"+stamp), mustParseReloadStamp(t, stamp))
		require.NoError(t, err)
	}

	bootCA, bootChain, bootCert, bootKey := chainB64(t, "boot-cert-cn", 1)
	bootPKITree, err := zeconfig.ParseTreeWithYANG(pkiChainConfig(bootCA, bootChain, bootCert, bootKey, "boot-cert"), nil)
	require.NoError(t, err)
	bootPKI, err := preparePKIConfig(bootPKITree)
	require.NoError(t, err)

	candCA, candChain, candCert, candKey := chainB64(t, "candidate-cert-cn", 2)
	candPKITree, err := zeconfig.ParseTreeWithYANG(pkiChainConfig(candCA, candChain, candCert, candKey, "candidate-cert"), nil)
	require.NoError(t, err)
	candPKISubtree := candPKITree.GetContainer("pki")
	require.NotNil(t, candPKISubtree)

	installBootPKI := func(t *testing.T) {
		t.Helper()
		require.NoError(t, zepki.Load(bootPKI))
	}

	buildCandidateTree := func(rev string, lgBlock, gnmiBlock *zeconfig.Tree, withCandidatePKI bool) (map[string]any, *zeconfig.Tree) {
		tree := zeconfig.NewTree()
		probe := zeconfig.NewTree()
		probe.Set("revision", rev)
		tree.SetContainer(probePlugin, probe)

		envBlock := zeconfig.NewTree()
		if lgBlock != nil {
			envBlock.SetContainer("looking-glass", lgBlock)
		}
		if gnmiBlock != nil {
			envBlock.SetContainer("gnmi", gnmiBlock)
		}
		tree.SetContainer("environment", envBlock)

		if withCandidatePKI {
			tree.SetContainer("pki", candPKISubtree.Clone())
		}
		runningMap := tree.ToRunningMap()
		return runningMap, tree
	}

	makeLGBlock := func(enabled, mode, secret, ip, port, tlsVal string) *zeconfig.Tree {
		lg := zeconfig.NewTree()
		if enabled != "" {
			lg.Set("enabled", enabled)
		}
		if mode != "" {
			lg.Set("auth-mode", mode)
		}
		if secret != "" {
			lg.Set("secret", secret)
		}
		srv := zeconfig.NewTree()
		srv.Set("ip", ip)
		srv.Set("port", port)
		if tlsVal != "" {
			srv.Set("tls", tlsVal)
		}
		lg.AddListEntry("server", "main", srv)
		return lg
	}

	makeGNMIBlock := func(enabled, mode, secret, cert, key string) *zeconfig.Tree {
		gnmi := zeconfig.NewTree()
		if enabled != "" {
			gnmi.Set("enabled", enabled)
		}
		if mode != "" {
			gnmi.Set("auth-mode", mode)
		}
		if secret != "" {
			gnmi.Set("secret", secret)
		}
		if cert != "" || key != "" {
			tlsBlock := zeconfig.NewTree()
			if cert != "" {
				tlsBlock.Set("cert", cert)
			}
			if key != "" {
				tlsBlock.Set("key", key)
			}
			gnmi.SetContainer("tls", tlsBlock)
		}
		srv := zeconfig.NewTree()
		srv.Set("ip", "127.0.0.1")
		srv.Set("port", "9339")
		gnmi.AddListEntry("server", "main", srv)
		return gnmi
	}

	assertRefusedBeforeApply := func(t *testing.T, h reloadHarness, err error, wantLeaves []string, forbidden ...string) {
		t.Helper()
		require.Error(t, err)
		var opErr *opererr.Error
		require.ErrorAs(t, err, &opErr, "reload refusal must carry an *opererr.Error")
		for _, leaf := range wantLeaves {
			assert.Contains(t, err.Error(), leaf)
		}
		assert.Contains(t, err.Error(), privilege.RestartRemedy())
		assert.NotContains(t, err.Error(), "ze signal restart")
		for _, secret := range forbidden {
			assert.NotContains(t, err.Error(), secret, "refusal must never leak secret values")
		}
		assert.Equal(t, int64(0), h.verifyCalls.Load(), "refusal must occur before plugin verify")
		assert.Equal(t, int64(0), h.applyCalls.Load(), "refusal must occur before plugin apply")
		assert.Equal(t, int64(0), h.completeCalls.Load(), "refusal must invoke zero plugin callbacks")

		active, ok := configPointer(t, h.store, h.configPath, zefs.KeyConfigActive)
		require.True(t, ok)
		assert.Equal(t, h.activeStamp, active, "active pointer must stay unchanged")
		_, hasCandidate := configPointer(t, h.store, h.configPath, zefs.KeyConfigCandidate)
		assert.False(t, hasCandidate, "refused reload must clear staged candidate")

		pkiSnap := zepki.Snapshot()
		require.NotNil(t, pkiSnap)
		_, hasBootCert := pkiSnap.Certificates["boot-cert"]
		_, hasCandCert := pkiSnap.Certificates["candidate-cert"]
		assert.True(t, hasBootCert, "installed boot PKI must remain intact")
		assert.False(t, hasCandCert, "candidate PKI must not be installed before auth refusal")
	}

	t.Run("LG auth-mode change refused before PKI and plugin apply", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		installBootPKI(t)
		h := newHarness(t)
		stageCandidate(t, h, "20261202-100000.000")

		lgSrv := &authReloadTestLG{addrs: []string{"127.0.0.1:8443"}, tlsByAddr: map[string]bool{"127.0.0.1:8443": false}}
		lm := newListenerMigrator()
		lm.setLG(lgSrv)
		lm.setLGTransport(lgSrv)
		lm.setLGAuthBase(zeconfig.LGAuthModeSecret, "boot-lg-secret")

		candMap, candTree := buildCandidateTree("v2", makeLGBlock("true", zeconfig.LGAuthModeOpen, "", "127.0.0.1", "8443", "false"), nil, true)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

		err := runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm)
		assertRefusedBeforeApply(t, h, err, []string{"environment looking-glass auth-mode"}, "boot-lg-secret")
		assert.Empty(t, lgSrv.reconfigureCalls, "running LG listener must remain untouched")
	})

	t.Run("LG secret change refused before PKI and plugin apply", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		installBootPKI(t)
		h := newHarness(t)
		stageCandidate(t, h, "20261202-100100.000")

		lgSrv := &authReloadTestLG{addrs: []string{"127.0.0.1:8443"}, tlsByAddr: map[string]bool{"127.0.0.1:8443": false}}
		lm := newListenerMigrator()
		lm.setLG(lgSrv)
		lm.setLGTransport(lgSrv)
		lm.setLGAuthBase(zeconfig.LGAuthModeSecret, "boot-lg-secret")

		candMap, candTree := buildCandidateTree("v2", makeLGBlock("true", zeconfig.LGAuthModeSecret, "rotated-lg-secret", "127.0.0.1", "8443", "false"), nil, true)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

		err := runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm)
		assertRefusedBeforeApply(t, h, err, []string{"environment looking-glass secret"}, "boot-lg-secret", "rotated-lg-secret")
		assert.Empty(t, lgSrv.reconfigureCalls, "running LG listener must remain untouched")
	})

	t.Run("LG unchanged open mode migrates to public address", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		installBootPKI(t)
		h := newHarness(t)
		stageCandidate(t, h, "20261202-100200.000")

		lgSrv := &authReloadTestLG{addrs: []string{"127.0.0.1:8443"}, tlsByAddr: map[string]bool{"127.0.0.1:8443": false}}
		lm := newListenerMigrator()
		lm.setLG(lgSrv)
		lm.setLGTransport(lgSrv)
		lm.setLGAuthBase(zeconfig.LGAuthModeOpen, "")

		candMap, candTree := buildCandidateTree("v2", makeLGBlock("true", zeconfig.LGAuthModeOpen, "", "0.0.0.0", "8444", "false"), nil, false)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

		require.NoError(t, runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm))
		assert.Equal(t, int64(1), h.verifyCalls.Load(), "control plugin edit must invoke verify")
		assert.Equal(t, int64(1), h.applyCalls.Load(), "control plugin edit must invoke apply")
		assert.Equal(t, []string{"0.0.0.0:8444"}, boundAddresses(lgSrv), "unchanged open-mode LG must migrate to non-loopback address")
	})

	gnmiCases := []struct {
		name       string
		gnmiBlock  *zeconfig.Tree
		wantLeaves []string
		forbidden  []string
	}{
		{
			name:       "auth-mode changed",
			gnmiBlock:  makeGNMIBlock("true", zeconfig.GNMIAuthModeUser, "", "/boot/gnmi.pem", "/boot/gnmi.key"),
			wantLeaves: []string{"environment gnmi auth-mode"},
			forbidden:  []string{"boot-gnmi-secret"},
		},
		{
			name:       "secret changed",
			gnmiBlock:  makeGNMIBlock("true", zeconfig.GNMIAuthModeSecret, "rotated-gnmi-secret", "/boot/gnmi.pem", "/boot/gnmi.key"),
			wantLeaves: []string{"environment gnmi secret"},
			forbidden:  []string{"boot-gnmi-secret", "rotated-gnmi-secret"},
		},
		{
			name:       "tls cert changed",
			gnmiBlock:  makeGNMIBlock("true", zeconfig.GNMIAuthModeSecret, "boot-gnmi-secret", "/new/gnmi.pem", "/boot/gnmi.key"),
			wantLeaves: []string{"environment gnmi tls cert"},
			forbidden:  []string{"boot-gnmi-secret"},
		},
		{
			name:       "tls key changed",
			gnmiBlock:  makeGNMIBlock("true", zeconfig.GNMIAuthModeSecret, "boot-gnmi-secret", "/boot/gnmi.pem", "/new/gnmi.key"),
			wantLeaves: []string{"environment gnmi tls key"},
			forbidden:  []string{"boot-gnmi-secret"},
		},
		{
			name:       "tls cert and key changed",
			gnmiBlock:  makeGNMIBlock("true", zeconfig.GNMIAuthModeSecret, "boot-gnmi-secret", "/new/gnmi.pem", "/new/gnmi.key"),
			wantLeaves: []string{"environment gnmi tls cert", "environment gnmi tls key"},
			forbidden:  []string{"boot-gnmi-secret"},
		},
	}

	for _, tc := range gnmiCases {
		t.Run("gNMI "+tc.name+" refused before PKI and plugin apply", func(t *testing.T) {
			clearLGAndGNMIEnv(t)
			installBootPKI(t)
			h := newHarness(t)
			stageCandidate(t, h, "20261202-100300.000")

			bootGNMI := zeconfig.GNMIListenConfig{
				AuthMode: zeconfig.GNMIAuthModeSecret,
				Secret:   "boot-gnmi-secret",
			}
			bootGNMI.TLS.Cert = "/boot/gnmi.pem"
			bootGNMI.TLS.Key = "/boot/gnmi.key"

			lm := newListenerMigrator()
			lm.setGNMIAuthBase(bootGNMI, true, true)

			candMap, candTree := buildCandidateTree("v2", nil, tc.gnmiBlock, true)
			load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

			err := runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm)
			assertRefusedBeforeApply(t, h, err, tc.wantLeaves, tc.forbidden...)
		})
	}

	t.Run("gNMI config-driven enabled false closes listeners live", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		installBootPKI(t)
		h := newHarness(t)
		stageCandidate(t, h, "20261202-100301.000")

		bootGNMI := zeconfig.GNMIListenConfig{
			AuthMode: zeconfig.GNMIAuthModeSecret,
			Secret:   "boot-gnmi-secret",
		}
		bootGNMI.TLS.Cert = "/boot/gnmi.pem"
		bootGNMI.TLS.Key = "/boot/gnmi.key"

		gnmiLive := &recordingReconfigurable{addrs: []string{"127.0.0.1:19339"}}
		lm := newListenerMigrator()
		lm.setGNMIReconfigurable(gnmiLive)
		lm.setGNMIAuthBase(bootGNMI, true, true)

		gnmiDisabled := makeGNMIBlock("false", zeconfig.GNMIAuthModeSecret, "boot-gnmi-secret", "/boot/gnmi.pem", "/boot/gnmi.key")
		candMap, candTree := buildCandidateTree("v2", nil, gnmiDisabled, true)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

		err := runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm)
		require.NoError(t, err)
		assert.Empty(t, gnmiLive.addrs)
	})

	t.Run("unchanged LG and gNMI auth settings pass and invoke control plugin edit", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		installBootPKI(t)
		h := newHarness(t)
		candStamp := "20261202-100400.000"
		stageCandidate(t, h, candStamp)

		lgSrv := &authReloadTestLG{addrs: []string{"127.0.0.1:8443"}, tlsByAddr: map[string]bool{"127.0.0.1:8443": false}}
		bootGNMI := zeconfig.GNMIListenConfig{
			AuthMode: zeconfig.GNMIAuthModeSecret,
			Secret:   "boot-gnmi-secret",
		}
		bootGNMI.TLS.Cert = "/boot/gnmi.pem"
		bootGNMI.TLS.Key = "/boot/gnmi.key"

		lm := newListenerMigrator()
		lm.setLG(lgSrv)
		lm.setLGTransport(lgSrv)
		lm.setLGAuthBase(zeconfig.LGAuthModeSecret, "boot-lg-secret")
		lm.setGNMIAuthBase(bootGNMI, true, true)

		candMap, candTree := buildCandidateTree(
			"v2",
			makeLGBlock("true", zeconfig.LGAuthModeSecret, "boot-lg-secret", "127.0.0.1", "8443", "false"),
			makeGNMIBlock("true", zeconfig.GNMIAuthModeSecret, "boot-gnmi-secret", "/boot/gnmi.pem", "/boot/gnmi.key"),
			false,
		)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

		require.NoError(t, runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm))
		assert.Equal(t, int64(1), h.verifyCalls.Load(), "unchanged auth settings must let plugin verify run")
		assert.Equal(t, int64(1), h.applyCalls.Load(), "unchanged auth settings must let plugin apply run")
		active, ok := configPointer(t, h.store, h.configPath, zefs.KeyConfigActive)
		require.True(t, ok)
		assert.Equal(t, candStamp, active)
	})

	t.Run("non-running LG and gNMI do not block editing dormant blocks", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		installBootPKI(t)
		h := newHarness(t)
		stageCandidate(t, h, "20261202-100500.000")

		lm := newListenerMigrator()
		candMap, candTree := buildCandidateTree(
			"v2",
			makeLGBlock("false", zeconfig.LGAuthModeOpen, "", "127.0.0.1", "8443", "false"),
			makeGNMIBlock("false", zeconfig.GNMIAuthModeUser, "", "/dormant/cert.pem", "/dormant/key.pem"),
			false,
		)
		load := func() (map[string]any, *zeconfig.Tree, reloadSelection, error) { return candMap, candTree, nil, nil }

		require.NoError(t, runReloadContext(t.Context(), reloadSourceCommit, h.server, nil, h.provider, h.store, h.configPath, load, lm))
		assert.Equal(t, int64(1), h.verifyCalls.Load())
		assert.Equal(t, int64(1), h.applyCalls.Load())
	})

	t.Run("env overrides preserve boot precedence over differing config leaves", func(t *testing.T) {
		clearLGAndGNMIEnv(t)
		require.NoError(t, env.Set("ze.looking-glass.secret", "env-lg-secret"))
		require.NoError(t, env.Set("ze.gnmi.secret", "env-gnmi-secret"))

		lm := newListenerMigrator()
		lm.setLGAuthBase(zeconfig.LGAuthModeSecret, "env-lg-secret")
		lm.setGNMIAuthBase(zeconfig.GNMIListenConfig{
			AuthMode: zeconfig.GNMIAuthModeSecret,
			Secret:   "env-gnmi-secret",
		}, true, true)

		_, candTree := buildCandidateTree(
			"v2",
			makeLGBlock("true", zeconfig.LGAuthModeSecret, "ignored-config-lg-secret", "127.0.0.1", "8443", "false"),
			makeGNMIBlock("true", zeconfig.GNMIAuthModeSecret, "ignored-config-gnmi-secret", "", ""),
			false,
		)
		require.NoError(t, lm.checkLGAuthReload(candTree))
		require.NoError(t, lm.checkGNMIAuthReload(candTree))
	})
}
