// Design: docs/architecture/api/process-protocol.md -- bus config visibility and rollback across reload transactions.
// Related: reload.go -- reloadConfig installs candidate bus config before VerifyConfig and runTxCoordinator.
// Related: reload_compensation.go -- recordReloadCompensationWithBus preserves pre-reload bus config for deferred abort.
package server

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type verifyObservingReloadReactor struct {
	mockReloadReactor
	onVerify func()
}

func (r *verifyObservingReloadReactor) VerifyConfig(tree map[string]any) error {
	if r.onVerify != nil {
		r.onVerify()
	}
	return r.mockReloadReactor.VerifyConfig(tree)
}

func reloadBusTestTree(withPeer2 bool) map[string]any {
	participants := map[string]any{
		"/bgp/peer/peer1": map[string]any{
			"rib": map[string]any{"to": plugin.BusRIBDisable, "from": plugin.BusRIBEnable},
		},
	}
	routerID := "10.0.0.1"
	if withPeer2 {
		participants["/bgp/peer/peer2"] = map[string]any{
			"rib": map[string]any{"to": plugin.BusRIBDisable, "from": plugin.BusRIBEnable},
		}
		routerID = "10.0.0.2"
	}
	return map[string]any{
		"bus": map[string]any{"participant": participants},
		"bgp": map[string]any{"router-id": routerID},
	}
}

// TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure
// verifies that reloadConfig exposes the candidate BusConfig and busConfigTree
// during reactor.VerifyConfig and throughout runTxCoordinator (verify + apply),
// and restores the previous BusConfig and busConfigTree on transaction failure
// or deferred reload abort.
//
// VALIDATES: AC-24 / AC-15 -- BGP peer reconciliation during reload sees newly
// added `bus > participant ... > rib { to disable; }` rules before evaluating
// dissemination owners, and failed or aborted reloads restore the prior bus
// config atomically.
// PREVENTS: a reload adding a `rib to disable` peer from reconciling against
// stale BusConfig, misclassifying the peer as a RIB source, and tearing down
// existing peers; and prevents recordReloadCompensation from capturing the
// candidate BusConfig as beforeBusConfig.
func TestReloadInstallsCandidateBusConfigBeforeTxCoordinatorAndRestoresOnFailure(t *testing.T) {
	t.Run("candidate bus config is visible during reactor verify and plugin tx verify+apply", func(t *testing.T) {
		running := reloadBusTestTree(false)
		candidate := reloadBusTestTree(true)

		prevBusCfg, err := plugin.ExtractBusConfigFromMap(running)
		require.NoError(t, err)

		var sawInReactorVerify, sawInPluginVerify, sawInPluginApply bool
		var s *Server

		reactor := &verifyObservingReloadReactor{
			onVerify: func() {
				part, ok := s.BusConfig().Participants["/bgp/peer/peer2"]
				sawInReactorVerify = ok && part.Block.RIB.To == plugin.BusRIBDisable
			},
		}
		reactor.tree = running
		plugins := []pluginDef{{name: "bgp-test", roots: []string{"bgp"}}}
		s = newTestReloadServer(t, &reactor.mockReloadReactor, plugins)
		s.reactor = reactor
		s.SetBusConfig(prevBusCfg)
		s.SetBusConfigTree(running)

		plugins[0].responder.mu.Lock()
		plugins[0].responder.beforeVerifyRsp = func() {
			part, ok := s.BusConfig().Participants["/bgp/peer/peer2"]
			sawInPluginVerify = ok && part.Block.RIB.To == plugin.BusRIBDisable
		}
		plugins[0].responder.beforeApplyRsp = func() {
			part, ok := s.BusConfig().Participants["/bgp/peer/peer2"]
			sawInPluginApply = ok && part.Block.RIB.To == plugin.BusRIBDisable
		}
		plugins[0].responder.mu.Unlock()

		require.NoError(t, s.ReloadConfig(context.Background(), candidate))

		assert.True(t, sawInReactorVerify, "reactor.VerifyConfig must observe candidate bus config")
		assert.True(t, sawInPluginVerify, "plugin OnConfigVerify must observe candidate bus config")
		assert.True(t, sawInPluginApply, "plugin OnConfigApply must observe candidate bus config")

		part, ok := s.BusConfig().Participants["/bgp/peer/peer2"]
		require.True(t, ok, "committed bus config must retain candidate peer2 entry")
		assert.Equal(t, plugin.BusRIBDisable, part.Block.RIB.To)
		assert.Equal(t, candidate, s.currentBusConfigTree())
	})

	t.Run("failed transaction restores previous bus config and tree", func(t *testing.T) {
		cases := []struct {
			name       string
			verifyResp *rpc.ConfigVerifyOutput
			applyResp  *rpc.ConfigApplyOutput
		}{
			{
				name:       "verify refusal",
				verifyResp: &rpc.ConfigVerifyOutput{Status: plugin.StatusError, Error: "verify refused"},
			},
			{
				name:      "apply failure",
				applyResp: &rpc.ConfigApplyOutput{Status: plugin.StatusError, Error: "apply failed"},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				running := reloadBusTestTree(false)
				candidate := reloadBusTestTree(true)

				prevBusCfg, err := plugin.ExtractBusConfigFromMap(running)
				require.NoError(t, err)

				reactor := &mockReloadReactor{tree: running}
				plugins := []pluginDef{{
					name:       "bgp-test",
					roots:      []string{"bgp"},
					verifyResp: tc.verifyResp,
					applyResp:  tc.applyResp,
				}}
				s := newTestReloadServer(t, reactor, plugins)
				s.SetBusConfig(prevBusCfg)
				s.SetBusConfigTree(running)

				err = s.ReloadConfig(context.Background(), candidate)
				require.Error(t, err)

				restored := s.BusConfig()
				_, hasPeer2 := restored.Participants["/bgp/peer/peer2"]
				assert.False(t, hasPeer2, "failed reload must roll back candidate bus participant")
				_, hasPeer1 := restored.Participants["/bgp/peer/peer1"]
				assert.True(t, hasPeer1, "failed reload must preserve previous bus participant")
				assert.Equal(t, running, s.currentBusConfigTree())
			})
		}
	})

	t.Run("deferred reload abort restores pre-reload bus config and tree", func(t *testing.T) {
		running := reloadBusTestTree(false)
		candidate := reloadBusTestTree(true)

		prevBusCfg, err := plugin.ExtractBusConfigFromMap(running)
		require.NoError(t, err)

		reactor := &mockReloadReactor{tree: running}
		plugins := []pluginDef{{name: "bgp-test", roots: []string{"bgp"}}}
		s := newTestReloadServer(t, reactor, plugins)
		s.SetBusConfig(prevBusCfg)
		s.SetBusConfigTree(running)

		reloadCtx, accept := s.DeferReloadAcceptance(context.Background())
		require.NoError(t, s.ReloadConfig(reloadCtx, candidate))

		_, hasPeer2BeforeAbort := s.BusConfig().Participants["/bgp/peer/peer2"]
		require.True(t, hasPeer2BeforeAbort, "committed candidate bus config is active before outer abort")

		require.NoError(t, accept(false))

		restored := s.BusConfig()
		_, hasPeer2AfterAbort := restored.Participants["/bgp/peer/peer2"]
		assert.False(t, hasPeer2AfterAbort, "deferred abort must restore pre-reload bus config without peer2")
		_, hasPeer1AfterAbort := restored.Participants["/bgp/peer/peer1"]
		assert.True(t, hasPeer1AfterAbort, "deferred abort must keep original peer1 bus participant")
		assert.Equal(t, running, s.currentBusConfigTree())
	})
}
