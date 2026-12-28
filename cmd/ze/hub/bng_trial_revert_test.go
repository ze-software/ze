// Design: docs/architecture/plugin/component-boundaries.md -- the revert of a trial and a subsystem that was down before it
// Design: docs/guide/config-editor.md -- "Commit Confirmed", the promise that an unconfirmed commit is reverted
// Related: main_reload.go -- runReloadContext, the reload these tests drive
// Related: confirm_window.go -- confirmRevertContext and withOpenWindow, which tell that reload it is a revert
// Related: bng_start_refused_test.go -- absentAccessPPPoEMap, the interface backend that refuses the access

//go:build ze_l2tp

package hub

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/engine"
	"github.com/ze-software/ze/internal/component/l2tp/pppoe"
	zepki "github.com/ze-software/ze/internal/component/pki"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/ze"
)

// noPluginManager starts and stops no plugin.
type noPluginManager struct{ ze.PluginManager }

func (noPluginManager) StartAll(context.Context, ze.EventBus, ze.ConfigProvider) error { return nil }
func (noPluginManager) StopAll(context.Context) error                                  { return nil }

// refusedPPPoEDaemon is what a daemon holds after its real PPPoE subsystem
// refused to start on boot.
type refusedPPPoEDaemon struct {
	provider *zeconfig.Provider
	// boot is the configuration PPPoE cannot start on. trial disables PPPoE,
	// which brings the subsystem up idle, on a host with no access interface.
	boot, trial *zeconfig.Tree
	// identityErr, when set, fails the next reload before it reaches the
	// subsystems.
	identityErr error
	reload      func(ctx context.Context, tree *zeconfig.Tree) error
}

// pppoeTree is a configuration with one access interface that no host has.
// dir holds the resolv.conf that a reload writes.
func pppoeTree(dir, enabled string) *zeconfig.Tree {
	tree := nameServerTree(dir)
	pppoe := tree.GetOrCreateContainer(bngBlockPPPoE)
	pppoe.Set("enabled", enabled)
	pppoe.AddListEntry("interface", "zeabsent0", zeconfig.NewTree())
	return tree
}

// startRefusedPPPoE starts an engine whose PPPoE subsystem refuses, and answers
// the daemon with its reload, which is runReloadContext.
func startRefusedPPPoE(t *testing.T) *refusedPPPoEDaemon {
	t.Helper()
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	clearAPIEnv(t)
	keepPublishedNameServers(t)
	absentAccessPPPoEMap(t)
	require.NoError(t, zepki.Load(nil))
	t.Cleanup(func() {
		resetServicesNotStarted()
		plugindispatch.SetSubsystemStartRefused(subjectPPPoE, false)
		require.NoError(t, zepki.Load(nil))
	})

	dir := t.TempDir()
	d := &refusedPPPoEDaemon{boot: pppoeTree(dir, "true"), trial: pppoeTree(dir, "false")}
	bootMap := d.boot.ToPluginMap()
	server, provider := reloadDriver(t, bootMap)
	d.provider = provider
	applyLoadedTreeToProvider(provider, bootMap)
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil,
		func() ([]aaa.UserCredential, error) { return nil, d.identityErr }, "accepted-token"))

	eng := engine.NewEngine(nil, provider, noPluginManager{})
	_, down := registerBNGSubsystems(zeconfig.NewTree(), zeconfig.ActiveConfigMap(bootMap), "", eng)
	require.Empty(t, down)
	require.NoError(t, eng.Start(t.Context()))
	t.Cleanup(func() { require.NoError(t, eng.Stop(context.Background())) })

	d.reload = func(ctx context.Context, tree *zeconfig.Tree) error {
		return runReloadContext(ctx, reloadSourceCommit, server, eng, provider, nil, "",
			func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
				pluginMap := tree.ToPluginMap()
				return pluginMap, tree, nil, nil
			}, nil)
	}
	d.requireDown(t)
	return d
}

// requireDown asserts that PPPoE is reported down once, with the fix that
// corrects the boot configuration.
func (d *refusedPPPoEDaemon) requireDown(t *testing.T) {
	t.Helper()
	require.True(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))
	down := servicesNotStartedSnapshot()
	require.Len(t, down, 1)
	require.Equal(t, serviceNamePPPoE, down[0].service)
	require.Contains(t, down[0].problem.Why(), "no such device")
	require.Equal(t, "delete pppoe interface zeabsent0", down[0].problem.Fix())
}

// requireEnabled asserts the value of `pppoe enabled` in force.
func (d *refusedPPPoEDaemon) requireEnabled(t *testing.T, want string) {
	t.Helper()
	root, err := d.provider.Get(bngBlockPPPoE)
	require.NoError(t, err)
	require.Equal(t, want, root["enabled"])
}

// VALIDATES: a `commit confirmed` that brought PPPoE up is taken back by `commit
// abort` and by its deadline, although PPPoE cannot start on the configuration
// that comes back. That configuration is in force again, and PPPoE is down and
// reported with its fix. An ordinary commit of the same configuration stays
// refused.
// PREVENTS: an unconfirmed change that cut the management access staying in
// force after its time ran out.
// METHOD: the real PPPoE subsystem, the real confirm window and
// runReloadContext, with the context the daemon gives a revert.
// MUTATION: beginning the attempt in runReloadContext with BeginReload, or
// dropping withOpenWindow there, turns this red.
func TestConfirmedCommitThatRaisedPPPoEIsReverted(t *testing.T) {
	cases := []struct {
		name    string
		seconds time.Duration
		abort   bool
	}{
		{name: "commit abort", seconds: time.Hour, abort: true},
		{name: "deadline", seconds: time.Millisecond},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := startRefusedPPPoE(t)
			previous := daemonConfirmWindow.Swap(nil)
			t.Cleanup(func() { daemonConfirmWindow.Store(previous) })
			// The first answer decides: the window retries a revert that failed.
			reverted := make(chan error, 1)
			window := confirm.NewWindow(func([]byte) error {
				err := d.reload(confirmRevertContext(), d.boot)
				select {
				case reverted <- err:
				default:
				}
				return err
			}, confirmNopRecorder{})
			t.Cleanup(window.Stop)
			daemonConfirmWindow.Store(window)

			raised := false
			require.NoError(t, window.Confirmed("admin", tc.seconds, false, confirm.Commit{
				Snapshot: func() ([]byte, error) { return []byte("boot"), nil },
				Apply: func() error {
					err := d.reload(context.Background(), d.trial)
					raised = !plugindispatch.SubsystemStartRefused(subjectPPPoE)
					return err
				},
			}))
			require.True(t, raised, "the trial must bring PPPoE up")

			if tc.abort {
				require.NoError(t, window.Abort("admin"))
			}
			select {
			case err := <-reverted:
				require.NoError(t, err)
			case <-time.After(30 * time.Second):
				t.Fatal("the window never reverted")
			}
			d.requireDown(t)
			d.requireEnabled(t, "true")

			require.Error(t, d.reload(t.Context(), d.boot), "an ordinary commit that PPPoE cannot serve")
			d.requireDown(t)
		})
	}
}

// VALIDATES: the finding of a pppoe block that validation refused at start goes
// when an accepted reload leaves PPPoE running, and only then: an accepted
// reload without PPPoE and a refused reload keep it. The findings of other
// services stay.
// PREVENTS: `ze doctor` reporting a PPPoE that runs as not started.
// METHOD: runReloadContext, with a published PPPoE service in place of one that
// serves an access interface, which no test host has.
// MUTATION: dropping the bngReloadAccepted call in runReloadContext turns the
// last check red, and dropping the LookupService check in clearStartedPPPoE the
// first.
func TestAcceptedReloadClearsFindingOfStartedPPPoE(t *testing.T) {
	resetAAABundleForTest(t)
	resetServicesNotStarted()
	clearAPIEnv(t)
	keepPublishedNameServers(t)
	require.NoError(t, zepki.Load(nil))
	t.Cleanup(func() {
		resetServicesNotStarted()
		pppoe.PublishService(nil)
		require.NoError(t, zepki.Load(nil))
	})
	log := slog.New(slog.DiscardHandler)
	reportServiceNotStarted(log, io.Discard,
		notStarted(serviceNameWeb, opererr.New("The web server is down.", "a test says so", "ze doctor")))
	reportServiceNotStarted(log, io.Discard, excludedBlockReport(zeconfig.ExcludedBlock{
		Path: bngBlockPPPoE, Service: serviceNamePPPoE, Cause: errors.New("a test refuses the block"),
	}, "ze.conf", hubFollowed{}))
	requireDown := func(want ...string) {
		t.Helper()
		var services []string
		for _, down := range servicesNotStartedSnapshot() {
			services = append(services, down.service)
		}
		require.Equal(t, want, services)
	}

	tree := nameServerTree(t.TempDir())
	config := tree.ToPluginMap()
	server, provider := reloadDriver(t, config)
	applyLoadedTreeToProvider(provider, config)
	var identityErr error
	publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil,
		func() ([]aaa.UserCredential, error) { return nil, identityErr }, "accepted-token"))
	reload := func() error {
		return runReloadContext(t.Context(), reloadSourceCommit, server, nil, provider, nil, "",
			func() (map[string]any, *zeconfig.Tree, reloadSelection, error) {
				pluginMap := tree.ToPluginMap()
				return pluginMap, tree, nil, nil
			}, nil)
	}

	require.NoError(t, reload())
	requireDown(serviceNameWeb, serviceNamePPPoE)

	pppoe.PublishService(pppoe.NewSubsystem(pppoe.Parameters{}))
	identityErr = errors.New("the login users cannot be read")
	require.ErrorIs(t, reload(), identityErr)
	requireDown(serviceNameWeb, serviceNamePPPoE)

	identityErr = nil
	require.NoError(t, reload())
	requireDown(serviceNameWeb)
}

// VALIDATES: a reload that fails before it reaches the subsystems leaves a
// PPPoE that an earlier commit brought up running, and its rollback is
// complete.
// PREVENTS: a commit refused for a login setting ending every PPPoE session.
// MUTATION: dropping the "Apply never ran" case of ReloadAttempt.Rollback turns
// this red.
func TestEarlyReloadFailureKeepsRaisedPPPoE(t *testing.T) {
	d := startRefusedPPPoE(t)
	require.NoError(t, d.reload(t.Context(), d.trial))
	require.False(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))

	d.identityErr = errors.New("the login users cannot be read")
	err := d.reload(t.Context(), d.boot)
	require.ErrorIs(t, err, d.identityErr)
	_, incomplete := errors.AsType[*transaction.IncompleteRollbackError](err)
	require.False(t, incomplete, "rollback: %v", err)

	require.False(t, plugindispatch.SubsystemStartRefused(subjectPPPoE))
	require.Empty(t, servicesNotStartedSnapshot())
	d.requireEnabled(t, "false")
}
