package hub

import (
	"bytes"
	"context"
	"errors"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginmgr "github.com/ze-software/ze/internal/component/plugin/manager"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

type preTeardownTestReconfigurable struct {
	mu       sync.Mutex
	addrs    []vrfnet.Endpoint
	onReconf func(addrs []vrfnet.Endpoint)
}

func (r *preTeardownTestReconfigurable) Addresses() []vrfnet.Endpoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.addrs)
}

func (r *preTeardownTestReconfigurable) Reconfigure(_ context.Context, endpoints []vrfnet.Endpoint) error {
	r.mu.Lock()
	r.addrs = slices.Clone(endpoints)
	hook := r.onReconf
	r.mu.Unlock()
	if hook != nil {
		hook(endpoints)
	}
	return nil
}

func mustEndpoint(t *testing.T, instanceName, addr string) vrfnet.Endpoint {
	t.Helper()
	scope := networkinstance.DefaultScope()
	if instanceName != "" {
		var err error
		scope, err = networkinstance.NamedScope(instanceName)
		require.NoError(t, err)
	}
	ep, err := vrfnet.NewEndpoint(scope, addr)
	require.NoError(t, err)
	return ep
}

func TestHubRemovedInstanceDrainBudget(t *testing.T) {
	t.Parallel()

	// VALIDATES: removedInstanceDrainBudget reads drain-on-shutdown from
	// removed instances and top-level bgp, ignores surviving instances, and
	// caps at rpc.DrainCeilingSeconds.
	// PREVENTS: Multi-second instance drains hitting the 30s base reload
	// timeout or leaking surviving instances' timers into removed budgets.
	running := map[string]any{
		"bgp": map[string]any{"drain-on-shutdown": "5"},
		"network": map[string]any{
			"instance": map[string]any{
				"blue": map[string]any{
					"table": "1001",
					"ospf":  map[string]any{"drain-on-shutdown": "40"},
				},
				"red": map[string]any{
					"table": "1002",
					"isis":  map[string]any{"drain-on-shutdown": "95"},
				},
			},
		},
	}

	blueBudget := removedInstanceDrainBudget(running, []networkinstance.Instance{{Name: "blue", TableID: 1001}})
	assert.Equal(t, 40*time.Second, blueBudget)

	cappedBudget := removedInstanceDrainBudget(running, []networkinstance.Instance{{Name: "red", TableID: 1002}})
	assert.Equal(t, time.Duration(rpc.DrainCeilingSeconds)*time.Second, cappedBudget)

	zeroBudget := removedInstanceDrainBudget(map[string]any{}, []networkinstance.Instance{{Name: "blue", TableID: 1001}})
	assert.Equal(t, time.Duration(0), zeroBudget)
}

func TestHubPreTeardownZone1IsolationOrderingAndRollback(t *testing.T) {
	type scenario struct {
		name            string
		verifyFails     bool
		promotionFails  bool
		preemptWithStop bool
	}
	cases := []scenario{
		{name: "Zone1VerifyRefusalSkipsDrainAndListenerClose", verifyFails: true},
		{name: "ValidatedDeleteDrainsAndClosesBeforeZone2"},
		{name: "PromotionFailureRollsBackAndRestoresClosedListeners", promotionFails: true},
		{name: "StopPreemptsInstanceDrainCleanly", preemptWithStop: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetAAABundleForTest(t)
			opSnapshot := transaction.SnapshotOperationRegistry()
			transaction.RestoreOperationRegistry(transaction.OperationRegistrySnapshot{})
			t.Cleanup(func() { transaction.RestoreOperationRegistry(opSnapshot) })
			snapshot := registry.Snapshot()
			registry.Reset()
			t.Cleanup(func() { registry.Restore(snapshot) })

			var mu sync.Mutex
			var events []string
			record := func(ev string) {
				mu.Lock()
				events = append(events, ev)
				mu.Unlock()
			}

			var server *pluginserver.Server
			const ospfName = "hub-pretd-ospf"
			const ifaceName = "hub-pretd-iface"
			drainStarted := make(chan struct{})
			var drainStartedOnce sync.Once

			require.NoError(t, registry.Register(registry.Registration{
				Name: ospfName, Description: "hub pre-teardown routing probe",
				CLIHandler: func([]string) int { return 0 },
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(ospfName, conn)
					p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigVerify(func([]sdk.ConfigSection) error {
						if tc.verifyFails {
							return errors.New("invalid ospf candidate")
						}
						return nil
					})
					p.OnConfigApply(func([]sdk.ConfigDiffSection) error {
						record("apply-" + ospfName)
						return nil
					})
					p.OnConfigRollback(func(string) error { return nil })
					p.OnDrain(func(ctx context.Context, input rpc.DrainInput) error {
						record("drain:" + strings.Join(input.NetworkInstances, ","))
						drainStartedOnce.Do(func() { close(drainStarted) })
						if tc.preemptWithStop {
							<-ctx.Done()
							return ctx.Err()
						}
						return nil
					})
					defer func() { _ = p.Close() }()
					if err := p.Run(t.Context(), &sdk.Registration{
						WantsConfig: []string{"network/instance/*/ospf", "ospf"},
						DrainBudget: 5,
					}); err != nil {
						return 1
					}
					return 0
				},
			}))

			require.NoError(t, registry.Register(registry.Registration{
				Name: ifaceName, Description: "hub pre-teardown zone2 probe",
				CLIHandler: func([]string) int { return 0 },
				RunEngine: func(conn net.Conn) int {
					p := sdk.NewWithConn(ifaceName, conn)
					p.OnConfigure(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigVerify(func([]sdk.ConfigSection) error { return nil })
					p.OnConfigApply(func([]sdk.ConfigDiffSection) error { return nil })
					p.OnConfigOperationDecompose(func(sdk.ConfigOperationDecomposeInput) (*sdk.ConfigOperationDecomposeOutput, error) {
						return &sdk.ConfigOperationDecomposeOutput{
							Operations: []sdk.ConfigOperation{{
								ID:     "place-interfaces",
								Root:   "interface",
								Owner:  ifaceName,
								Type:   "place-interfaces",
								Verb:   sdk.VerbModify,
								Target: sdk.ResourceRef{Kind: sdk.ResourceInterface, Name: "eth1"},
							}},
						}, nil
					})
					p.OnConfigOperationVerify(func(sdk.ConfigOperationVerifyInput) error { return nil })
					p.OnConfigOperationApply(func(sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
						record("zone2-place-interfaces")
						return &sdk.ConfigOperationApplyOutput{Status: rpc.StatusOK}, nil
					})
					p.OnConfigOperationCommit(func(sdk.ConfigOperationCommitInput) error { return nil })
					p.OnConfigOperationRollback(func(sdk.ConfigOperationRollbackInput) error {
						record("zone2-rollback")
						return nil
					})
					defer func() { _ = p.Close() }()
					if err := p.Run(t.Context(), &sdk.Registration{
						WantsConfig: []string{"interface"},
						ConfigOperations: []sdk.ConfigOperationDecl{{
							Root:       "interface",
							Decompose:  true,
							Operations: []sdk.ConfigOperationType{"place-interfaces"},
						}},
					}); err != nil {
						return 1
					}
					return 0
				},
			}))

			old := map[string]any{
				"network": map[string]any{
					"instance": map[string]any{
						"blue": map[string]any{
							"table": "1001",
							"ospf":  map[string]any{"area": "0"},
						},
						"red": map[string]any{
							"table": "1002",
							"ospf":  map[string]any{"area": "1"},
						},
					},
				},
				"interface": map[string]any{"eth1": map[string]any{"mtu": "1500"}},
				"ospf":      map[string]any{"router-id": "192.0.2.1"},
			}
			candidate := map[string]any{
				"network": map[string]any{
					"instance": map[string]any{
						"red": map[string]any{
							"table": "1002",
							"ospf":  map[string]any{"area": "1"},
						},
					},
				},
				"interface": map[string]any{"eth1": map[string]any{"mtu": "1400"}},
				"ospf":      map[string]any{"router-id": "192.0.2.2"},
			}

			provider := zeconfig.NewProvider()
			applyLoadedTreeToProvider(provider, old)
			reactor := &reloadTestReactor{tree: old}
			var err error
			server, err = pluginserver.NewServer(&pluginserver.ServerConfig{
				Plugins: []plugin.PluginConfig{
					{Name: ospfName, Internal: true},
					{Name: ifaceName, Internal: true},
				},
			}, reactor)
			require.NoError(t, err)

			manager := pluginmgr.NewManager()
			require.NoError(t, manager.StartAll(t.Context(), server, provider))
			server.SetProcessSpawner(manager)
			t.Cleanup(func() { server.Stop(); require.NoError(t, manager.StopAll(context.Background())) })
			require.NoError(t, server.StartWithContext(t.Context()))
			require.NoError(t, server.WaitForStartupComplete(t.Context()))

			epDefault := mustEndpoint(t, "", "127.0.0.1:8080")
			epBlue := mustEndpoint(t, "blue", "10.1.0.1:8080")
			epRed := mustEndpoint(t, "red", "10.2.0.1:8080")

			var notice bytes.Buffer
			web := &preTeardownTestReconfigurable{
				addrs: []vrfnet.Endpoint{epDefault, epBlue, epRed},
				onReconf: func(addrs []vrfnet.Endpoint) {
					hasBlue := slices.ContainsFunc(addrs, func(ep vrfnet.Endpoint) bool {
						return !ep.Scope().IsDefault() && ep.Scope().Name() == "blue"
					})
					if hasBlue {
						record("restore-web-blue")
					} else {
						record("close-web-blue")
					}
				},
			}
			lm := newListenerMigrator()
			lm.web = web
			lm.noticeOut = &notice

			dir := t.TempDir()
			path := filepath.Join(dir, "preteardown.conf")
			base := newTestStore(t, dir)
			_, err = storage.WriteCandidateVersion(base, path, []byte("candidate"), mustParseReloadStamp(t, "20260817-100000.000"))
			require.NoError(t, err)
			store := base
			if tc.promotionFails {
				store = failAcquireStorage{Storage: base}
			}

			if tc.preemptWithStop {
				go func() {
					<-drainStarted
					server.SignalShutdownRequested()
				}()
			}

			load := func() (map[string]any, *zeconfig.Tree, []plugin.PluginConfig, error) {
				return candidate, nil, nil, nil
			}
			err = runReloadContext(t.Context(), reloadSourceCommit, server, nil, provider, store, path, load, lm)

			switch {
			case tc.verifyFails:
				require.Error(t, err)
				mu.Lock()
				got := slices.Clone(events)
				mu.Unlock()
				assert.Empty(t, got)
				assert.Equal(t, []vrfnet.Endpoint{epDefault, epBlue, epRed}, web.Addresses())
			case tc.promotionFails:
				require.Error(t, err)
				require.ErrorContains(t, err, "promote candidate")
				assert.ElementsMatch(t, []vrfnet.Endpoint{epDefault, epBlue, epRed}, web.Addresses())
			case tc.preemptWithStop:
				require.Error(t, err)
				require.ErrorIs(t, err, transaction.ErrShutdown)
				mu.Lock()
				got := slices.Clone(events)
				mu.Unlock()
				assert.Equal(t, []string{"drain:blue"}, got)
				assert.Equal(t, []vrfnet.Endpoint{epDefault, epBlue, epRed}, web.Addresses())
			default:
				require.NoError(t, err)
				mu.Lock()
				got := slices.Clone(events)
				mu.Unlock()
				assert.Equal(t, []string{
					"drain:blue",
					"close-web-blue",
					"zone2-place-interfaces",
					"apply-" + ospfName,
				}, got)
				assert.Equal(t, []vrfnet.Endpoint{epDefault, epRed}, web.Addresses())
				assert.Contains(t, notice.String(), "closed web listener")
			}
		})
	}
}
