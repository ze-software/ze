// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: earlier_config_health.go -- earlierConfigFindings, checkEarlierConfigHealth
// Related: local_ca_test.go -- newBootRecoveryFixture

package hub

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	zepki "github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// configurationRow answers the configuration row of the report that
// `show health` and `/health` serve, or nil when the report has none.
func configurationRow() *health.ComponentHealth {
	report := health.Check()
	for i := range report.Components {
		if report.Components[i].Name == "configuration" {
			return &report.Components[i]
		}
	}
	return nil
}

// requireEarlierConfigRow checks that the row and `ze doctor` say the same.
func requireEarlierConfigRow(t *testing.T, code string) {
	t.Helper()
	row := configurationRow()
	require.NotNil(t, row, "ze runs an earlier configuration")
	require.Equal(t, health.StatusDegraded, row.Status)
	findings := checkConfigRescue(diagnostic.DoctorCheckContext{})
	require.Len(t, findings, 1)
	require.Equal(t, code, findings[0].Code)
	require.Equal(t, findings[0].Message+" Run `ze show doctor` for the fix.", row.Reason)
}

func ordinaryStart(t *testing.T) {
	t.Helper()
	previous := ActiveRescue()
	SetActiveRescue(nil)
	clearDowngradeRecovery()
	t.Cleanup(func() {
		SetActiveRescue(previous)
		clearDowngradeRecovery()
	})
	require.Nil(t, configurationRow(), "an ordinary start has no configuration row")
}

// acceptEarlierConfigReload promotes a candidate as an accepted commit does.
func acceptEarlierConfigReload(t *testing.T, store storage.Storage, path string) {
	t.Helper()
	_, err := storage.WriteCandidateVersion(store, path, []byte("set system host accepted\n"), time.Now())
	require.NoError(t, err)
	require.NoError(t, promoteReloadCandidate(reloadSourceCommit, store, path))
}

// VALIDATES: a start that refused the configuration text has a degraded
// configuration row with the message of `ze doctor`. An ordinary start has
// none, and an accepted reload ends it.
// PREVENTS: `show health` saying nothing about a service that only the refused
// text holds.
// MUTATION: registering the row with health.Register turns the first and the
// last check red. Dropping activeRescue from runsEarlierConfig turns the middle
// one red, and dropping the endRescue call from endEarlierConfiguration the last.
func TestConfigurationHealthRowInRescue(t *testing.T) {
	ordinaryStart(t)
	running := []byte("set system host earlier\n")
	store, path := newBootRecoveryFixture(t, running)
	require.NoError(t, initializeConfigSource(store, path, running))

	SetActiveRescue(&RescueState{
		Mark:         RescueMark{ConfigPath: path, Reason: RescueReasonLoadConfig},
		RunningData:  running,
		RunningStamp: time.Now().Add(-time.Hour),
	})
	requireEarlierConfigRow(t, codeDoctorConfigRescue)

	acceptEarlierConfigReload(t, store, path)
	require.Nil(t, configurationRow(), "an accepted reload ends the earlier configuration")
}

// VALIDATES: a start that replaced the configuration of a newer release with a
// saved one has the same row, until a reload is accepted.
// PREVENTS: a downgrade that drops a service and reports nothing.
// MUTATION: dropping recordDowngradeRecovery from recoverBootConfig turns the
// middle check red, and dropping clearDowngradeRecovery from
// endEarlierConfiguration the last.
func TestConfigurationHealthRowAfterDowngrade(t *testing.T) {
	ordinaryStart(t)
	t.Chdir(t.TempDir())
	clearBootCAEnv(t)
	dir := privateBootCADir(t)
	early := createBootTestRoot(t, dir)
	future := bootCARollbackConfig(dir, "", true)
	store, path := newBootRecoveryFixture(t, future, bootCARollbackConfig(dir, "", false))

	_, err := recoverBootConfig(store, path, future, nil, early)
	require.NoError(t, err)
	requireEarlierConfigRow(t, codeDoctorConfigDowngraded)

	acceptEarlierConfigReload(t, store, path)
	require.Nil(t, configurationRow(), "an accepted reload ends the earlier configuration")
}

// publishingRestoreStage is the storage of a restore whose publication the test
// decides. It holds no filter input.
type publishingRestoreStage struct {
	*storage.LiveFilterRestore
	state storage.RestoreDurableState
	err   error
}

func (s *publishingRestoreStage) CheckCandidate() error { return nil }
func (s *publishingRestoreStage) Rebase() error         { return nil }
func (s *publishingRestoreStage) Settle() error         { return nil }
func (s *publishingRestoreStage) Publish() (storage.RestoreDurableState, error) {
	return s.state, s.err
}

const earlierConfigRestoreOwner = "earlier-config-restore-owner"

// startRestoreOwnerServer answers a running server with one plugin that owns
// filter inputs and accepts every restore of them.
func startRestoreOwnerServer(t *testing.T, running map[string]any) (*pluginserver.Server, *zeconfig.Provider) {
	t.Helper()
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	require.NoError(t, registry.Register(registry.Registration{
		Name: earlierConfigRestoreOwner, Description: "filter restore owner of a test",
		CLIHandler: func([]string) int { return 0 },
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(earlierConfigRestoreOwner, conn)
			defer func() { _ = p.Close() }() // Teardown: Run's result is what the fixture reports.
			p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
			p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
			p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
			p.OnConfigOperationApply(func(sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
				return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
			})
			p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
			p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error { return nil })
			p.OnConfigComplete(func(context.Context, sdk.ConfigCompleteInput) error { return nil })
			if err := p.Run(t.Context(), &sdk.Registration{
				WantsConfig: []string{earlierConfigRestoreOwner},
				ConfigOperations: []sdk.ConfigOperationDecl{{Root: earlierConfigRestoreOwner,
					Operations: []sdk.ConfigOperationType{transaction.OperationRestoreFilterInputs}}},
			}); err != nil {
				return 1
			}
			return 0
		},
	}))
	provider := zeconfig.NewProvider()
	applyLoadedTreeToProvider(provider, running)
	server, err := pluginserver.NewServer(&pluginserver.ServerConfig{
		Plugins: []plugin.PluginConfig{{Name: earlierConfigRestoreOwner, Internal: true}},
	}, &reloadTestReactor{tree: running})
	require.NoError(t, err)
	manager := pluginmgr.NewManager()
	require.NoError(t, manager.StartAll(t.Context(), server, provider))
	server.SetProcessSpawner(manager)
	t.Cleanup(func() { server.Stop(); require.NoError(t, manager.StopAll(context.Background())) })
	require.NoError(t, server.StartWithContext(t.Context()))
	require.NoError(t, server.WaitForStartupComplete(t.Context()))
	return server, provider
}

// VALIDATES: a live restore that carries filter inputs ends both states of an
// earlier configuration when Ze accepts it, and ends neither when Ze refuses it.
// PREVENTS: a router that a restore corrected still refusing ordinary changes
// and still reporting an earlier configuration.
// METHOD: runReloadContext with the restore in its context, as
// newLiveFilterRestoreFunc calls it. Such a restore publishes its own version,
// so promoteReloadCandidate does not run.
// MUTATION: dropping the endEarlierConfiguration call from acceptPublished
// turns both accepted cases red.
func TestFilterRestoreEndsTheEarlierConfiguration(t *testing.T) {
	refused := errors.New("the test refuses the publication")
	for _, state := range []struct {
		name, code string
		enter      func(path string, running []byte)
	}{
		{"refused start", codeDoctorConfigRescue, func(path string, running []byte) {
			SetActiveRescue(&RescueState{
				Mark:         RescueMark{ConfigPath: path, Reason: RescueReasonLoadConfig},
				RunningData:  running,
				RunningStamp: time.Now().Add(-time.Hour),
			})
		}},
		{"downgrade", codeDoctorConfigDowngraded, func(path string, _ []byte) { recordDowngradeRecovery(path) }},
	} {
		t.Run(state.name, func(t *testing.T) {
			ordinaryStart(t)
			resetAAABundleForTest(t)
			resetServicesNotStarted()
			clearAPIEnv(t)
			keepPublishedNameServers(t)
			require.NoError(t, zepki.Load(nil))
			t.Cleanup(func() { require.NoError(t, zepki.Load(nil)) })
			running := []byte("set system host earlier\n")
			store, path := newBootRecoveryFixture(t, running)
			require.NoError(t, initializeConfigSource(store, path, running))

			tree := nameServerTree(t.TempDir())
			server, provider := startRestoreOwnerServer(t, tree.ToRunningMap())
			publishAcceptedLocalIdentity(newAcceptedLocalIdentity(nil, nil,
				func() ([]aaa.UserCredential, error) { return nil, nil }, "accepted-token"))
			restoreWith := func(stage *publishingRestoreStage) error {
				// The lock and the look at retained are those of newLiveFilterRestoreFunc: a
				// restore whose owners answer late is settled by its worker, and by nobody else.
				var reloads sync.Mutex
				restore := &liveFilterRestore{stage: stage, config: &zeconfig.LoadConfigResult{Tree: tree}, recovery: t.Context(),
					owners: map[string]string{earlierConfigRestoreOwner: earlierConfigRestoreOwner}, reloads: &reloads}
				defer restore.workers.Wait()
				reloads.Lock()
				defer reloads.Unlock()
				err := runReloadContext(context.WithValue(t.Context(), liveFilterRestoreKey{}, restore),
					reloadSourceCommit, server, nil, provider, store, path, nil, nil)
				if err != nil && !restore.retained.Load() {
					err = errors.Join(err, restore.abort(t.Context(), err))
				}
				return err
			}
			state.enter(path, running)

			require.ErrorIs(t, restoreWith(&publishingRestoreStage{state: storage.RestoreDurablePrevious, err: refused}), refused)
			requireEarlierConfigRow(t, state.code)

			require.NoError(t, restoreWith(&publishingRestoreStage{state: storage.RestoreDurableCandidate}))
			require.Nil(t, configurationRow(), "an accepted restore ends the earlier configuration")
			require.Nil(t, ActiveRescue())
		})
	}
}
